package launcher

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/buildflags"
	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/ipc"
)

// Closed error sentinels for LocalLLMManager (Codex P1-6: never expose raw URLs, presigned query
// parameters, filesystem paths, or raw child stderr across IPC or UI status fields).
var (
	errLocalDisallowedHost              = errors.New("local_llm: disallowed download host")
	errLocalTooManyRedirects            = errors.New("local_llm: too many HTTP redirects")
	errLocalSHA256Required              = errors.New("local_llm: missing 64-hex SHA-256 digest")
	errLocalSHA256Mismatch              = errors.New("local_llm: SHA-256 mismatch")
	errLocalSymlinkBlocked              = errors.New("local_llm: symlink path blocked")
	errLocalUnsupportedPlatform         = errors.New("local_llm: unsupported platform for prebuilt runtime")
	errLocalRuntimeMissing              = errors.New("local_llm: runtime binary missing")
	errLocalUnknownModel                = errors.New("local_llm: unknown model")
	errLocalModelNotDownloaded          = errors.New("local_llm: model not downloaded")
	errLocalInvalidAccelerator          = errors.New("local_llm: invalid accelerator")
	errLocalInvalidGGUFPath             = errors.New("local_llm: invalid gguf path")
	errLocalPortUnavailable             = errors.New("local_llm: loopback port unavailable")
	errLocalProcessStartFailed          = errors.New("local_llm: process start failed")
	errLocalProcessExited               = errors.New("local_llm: process exited prematurely")
	errLocalHealthTimeout               = errors.New("local_llm: health check timed out")
	errLocalTokenPersistFailed          = errors.New("local_llm: token persist failed")
	errLocalManagerClosed               = errors.New("local_llm: manager closed")
	errLocalDownloadInProgress          = errors.New("local_llm: download already in progress")
	errLocalDiskIO                      = errors.New("local_llm: local file IO failed")
	errLocalStoreExternalBinaryDisabled = errors.New("local_llm: external runtime binary download disabled in store build")
)

type localHTTPStatusError struct {
	Code int
}

func (e localHTTPStatusError) Error() string {
	return fmt.Sprintf("local_llm: download HTTP %d", e.Code)
}

// classifyLocalLLMError maps any internal error to a closed, short, secret-free error code safe
// for IPC transmission and UI localization. Never includes raw URLs, query strings, paths, or stderr.
func classifyLocalLLMError(err error) string {
	if err == nil {
		return ""
	}
	var httpErr localHTTPStatusError
	if errors.As(err, &httpErr) && httpErr.Code >= 100 && httpErr.Code <= 599 {
		return fmt.Sprintf("local_llm_err:http_status:%d", httpErr.Code)
	}
	switch {
	case errors.Is(err, context.Canceled):
		return "local_llm_err:canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "local_llm_err:network_timeout"
	case errors.Is(err, errLocalDisallowedHost):
		return "local_llm_err:disallowed_host"
	case errors.Is(err, errLocalTooManyRedirects):
		return "local_llm_err:too_many_redirects"
	case errors.Is(err, errLocalSHA256Required):
		return "local_llm_err:sha256_required"
	case errors.Is(err, errLocalSHA256Mismatch):
		return "local_llm_err:sha256_mismatch"
	case errors.Is(err, errLocalSymlinkBlocked):
		return "local_llm_err:symlink_blocked"
	case errors.Is(err, errLocalUnsupportedPlatform):
		return "local_llm_err:unsupported_platform"
	case errors.Is(err, errLocalRuntimeMissing):
		return "local_llm_err:runtime_missing"
	case errors.Is(err, errLocalUnknownModel):
		return "local_llm_err:unknown_model"
	case errors.Is(err, errLocalModelNotDownloaded):
		return "local_llm_err:model_missing"
	case errors.Is(err, errLocalInvalidAccelerator):
		return "local_llm_err:invalid_accelerator"
	case errors.Is(err, errLocalInvalidGGUFPath):
		return "local_llm_err:invalid_gguf_path"
	case errors.Is(err, errLocalPortUnavailable):
		return "local_llm_err:port_unavailable"
	case errors.Is(err, errLocalProcessStartFailed):
		return "local_llm_err:process_start_failed"
	case errors.Is(err, errLocalProcessExited):
		return "local_llm_err:process_exited"
	case errors.Is(err, errLocalHealthTimeout):
		return "local_llm_err:health_timeout"
	case errors.Is(err, errLocalTokenPersistFailed):
		return "local_llm_err:token_persist_failed"
	case errors.Is(err, errLocalManagerClosed):
		return "local_llm_err:manager_closed"
	case errors.Is(err, errLocalDownloadInProgress):
		return "local_llm_err:download_in_progress"
	case errors.Is(err, errLocalDiskIO):
		return "local_llm_err:disk_io"
	case errors.Is(err, errLocalStoreExternalBinaryDisabled):
		return "local_llm_err:store_external_binary_disabled"
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		if netErr.Timeout() {
			return "local_llm_err:network_timeout"
		}
		return "local_llm_err:network_unreachable"
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		if urlErr.Timeout() {
			return "local_llm_err:network_timeout"
		}
		return "local_llm_err:network_unreachable"
	}
	return "local_llm_err:internal"
}

const (
	maxLocalLLMRedirects  = 10
	maxExtractedRuntimeMB = 256
)

// LocalLLMManager manages Dive Makeup's embedded loopback-only MIT llama-server process
// and curated GGUF + mmproj vision model storage strictly inside cmd/dive-launcher.
// Supports both packaging modes:
//   - "bundled": preloaded runtime + model shipped inside app resources (offline out-of-the-box)
//   - "thin": lightweight app package with on-demand SHA-256-verified HTTPS download into user cache
type LocalLLMManager struct {
	binDir      string
	cacheDir    string
	launcherBin string
	guard       *ChildGuard
	logger      *slog.Logger
	httpCli     *http.Client

	lifecycleMu sync.Mutex // serializes Start / Stop / Close so concurrent calls never orphan children

	mu               sync.Mutex
	closed           bool
	proc             *managedProc
	reaper           *parentDeathReaper
	apiToken         []byte
	runningPort      int
	loadedModelID    string
	servedAlias      string
	downloadingID    string
	downloadPercent  int
	downloadStatus   string
	downloadCancel   context.CancelFunc
	downloadGen      uint64
	downloadDone     chan struct{}
	activeWorkerDone chan struct{}
	lastErr          string

	dlWg sync.WaitGroup
}

// SetLauncherBinary records the verified dive-launcher executable path used for macOS/BSD
// pipe-EOF parent-death guardian spawning.
func (m *LocalLLMManager) SetLauncherBinary(path string) {
	m.mu.Lock()
	m.launcherBin = strings.TrimSpace(path)
	m.mu.Unlock()
}

// TokenFilePath returns the 0600 port-bound token file path for authenticating local clients
// against the managed llama-server instance.
func (m *LocalLLMManager) TokenFilePath() string {
	return filepath.Join(m.cacheDir, "runtime.token")
}

// NewLocalLLMManager creates a LocalLLMManager resolving bundled resources next to binDir
// (or ../Resources/local-llm on macOS .app bundles) and user-writable cache under cacheDir.
func NewLocalLLMManager(binDir, cacheDir string, guard *ChildGuard, logger *slog.Logger) *LocalLLMManager {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	if strings.TrimSpace(cacheDir) == "" {
		if base, err := os.UserCacheDir(); err == nil && base != "" {
			cacheDir = filepath.Join(base, "DiveMakeup", "local-llm")
		} else {
			cacheDir = filepath.Join(os.TempDir(), "DiveMakeup-local-llm")
		}
	}
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       60 * time.Second,
	}
	cli := &http.Client{
		Transport: tr,
		Timeout:   0, // Downloads use explicit request context cancellation
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxLocalLLMRedirects {
				return errLocalTooManyRedirects
			}
			return validateAllowedDownloadURL(req.URL.String())
		},
	}
	return &LocalLLMManager{
		binDir:   filepath.Clean(binDir),
		cacheDir: filepath.Clean(cacheDir),
		guard:    guard,
		logger:   logger,
		httpCli:  cli,
	}
}

func llamaServerBinaryName() string {
	if runtime.GOOS == "windows" {
		return "llama-server.exe"
	}
	return "llama-server"
}

func (m *LocalLLMManager) bundledRoots() []string {
	roots := []string{}
	if m.binDir != "" && m.binDir != "." {
		roots = append(roots, filepath.Join(m.binDir, "local-llm"))
		// macOS .app bundle: Contents/MacOS/dive-launcher -> Contents/Resources/local-llm
		roots = append(roots, filepath.Join(filepath.Dir(m.binDir), "Resources", "local-llm"))
	}
	return roots
}

func isRegularFile(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return false
	}
	return fi.Mode().IsRegular() && fi.Size() > 0
}

// resolveRuntimeBinary locates llama-server in bundled resources first, then user cache.
func (m *LocalLLMManager) resolveRuntimeBinary() (path string, isBundled bool) {
	name := llamaServerBinaryName()
	for _, root := range m.bundledRoots() {
		for _, cand := range []string{
			filepath.Join(root, "bin", name),
			filepath.Join(root, name),
		} {
			if isRegularFile(cand) {
				return cand, true
			}
		}
	}
	cached := filepath.Join(m.cacheDir, "bin", name)
	if isRegularFile(cached) {
		return cached, false
	}
	return "", false
}

// resolveModelFiles locates a curated model's GGUF (+ optional mmproj) in bundled resources or user cache.
func (m *LocalLLMManager) resolveModelFiles(spec config.LocalModelSpec) (ggufPath, mmprojPath string, isBundled bool, ok bool) {
	checkDir := func(modelsDir string) (string, string, bool) {
		g := filepath.Join(modelsDir, spec.GGUFFile)
		if !isRegularFile(g) {
			return "", "", false
		}
		mm := ""
		if spec.MMProjFile != "" {
			mmCand := filepath.Join(modelsDir, spec.MMProjFile)
			if !isRegularFile(mmCand) {
				return "", "", false
			}
			mm = mmCand
		}
		return g, mm, true
	}
	for _, root := range m.bundledRoots() {
		if g, mm, found := checkDir(filepath.Join(root, "models")); found {
			return g, mm, true, true
		}
	}
	if g, mm, found := checkDir(filepath.Join(m.cacheDir, "models")); found {
		return g, mm, false, true
	}
	return "", "", false, false
}

func detectLocalAcceleratorLabel() string {
	switch runtime.GOOS {
	case "darwin":
		if runtime.GOARCH == "arm64" {
			return "Apple Metal"
		}
		return "macOS CPU"
	case "windows":
		if _, err := exec.LookPath("nvidia-smi.exe"); err == nil {
			return "CUDA / Vulkan"
		}
		return "Vulkan / CPU"
	default:
		if _, err := exec.LookPath("nvidia-smi"); err == nil {
			return "CUDA / Vulkan"
		}
		return "Vulkan / CPU"
	}
}

// Status returns a sanitized snapshot of runtime flavor (thin vs bundled), running process,
// downloaded models, and active download progress.
func (m *LocalLLMManager) Status() ipc.LocalLLMStatusPayload {
	rtPath, rtBundled := m.resolveRuntimeBinary()
	hasBundledModel := false
	downloaded := make([]string, 0, 4)
	for _, spec := range config.CuratedLocalModels() {
		if _, _, bnd, ok := m.resolveModelFiles(spec); ok {
			downloaded = append(downloaded, spec.ID)
			if bnd {
				hasBundledModel = true
			}
		}
	}
	sort.Strings(downloaded)
	flavor := "thin"
	if rtBundled || hasBundledModel {
		flavor = "bundled"
	}

	m.mu.Lock()
	running := m.proc != nil && m.runningPort > 0
	if running {
		if exited, _ := m.proc.waitTimeout(1 * time.Millisecond); exited {
			m.proc = nil
			m.runningPort = 0
			m.loadedModelID = ""
			m.servedAlias = ""
			running = false
		}
	}
	port := m.runningPort
	loaded := m.loadedModelID
	alias := m.servedAlias
	dlID := m.downloadingID
	dlPct := m.downloadPercent
	dlStatus := m.downloadStatus
	lastErr := m.lastErr
	m.mu.Unlock()

	baseURL := ""
	if running && port > 0 {
		baseURL = fmt.Sprintf("http://127.0.0.1:%d/v1", port)
	}
	return ipc.LocalLLMStatusPayload{
		PackageFlavor:    flavor,
		RuntimeInstalled: rtPath != "",
		Running:          running,
		LoopbackBaseURL:  baseURL,
		LoadedModelID:    loaded,
		ServedAlias:      alias,
		AcceleratorLabel: detectLocalAcceleratorLabel(),
		DownloadedModels: downloaded,
		DownloadingID:    dlID,
		DownloadPercent:  dlPct,
		DownloadStatus:   dlStatus,
		ErrorText:        lastErr,
	}
}

func isValidHostnameSyntax(host string) bool {
	if host == "" || len(host) > 253 || strings.Contains(host, "..") {
		return false
	}
	if net.ParseIP(host) != nil {
		return false
	}
	for _, lbl := range strings.Split(host, ".") {
		if len(lbl) == 0 || len(lbl) > 63 || lbl[0] == '-' || lbl[len(lbl)-1] == '-' {
			return false
		}
		for i := 0; i < len(lbl); i++ {
			ch := lbl[i]
			if !((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-') {
				return false
			}
		}
	}
	return true
}

func isAllowedAssetHost(host string) bool {
	switch host {
	case "huggingface.co",
		"hf.co",
		"hf-mirror.com",
		"github.com",
		"objects.githubusercontent.com",
		"release-assets.githubusercontent.com",
		"github-releases.githubusercontent.com":
		return true
	}
	// Narrow controlled asset delivery subdomains for Hugging Face & hf-mirror.com ONLY
	// (e.g., us.aws.cdn.hf.co, eu.aws.cdn.hf.co, cas-bridge.xethub.hf.co, transfer.xethub.hf.co,
	// cdn-lfs.hf.co, cdn-lfs-us-1.hf.co, cdn-lfs.huggingface.co, cdn-lfs-us-1.hf-mirror.com).
	// Keep in sync with scripts/probe_local_downloads.sh.
	for _, root := range []string{"hf.co", "huggingface.co", "hf-mirror.com"} {
		if strings.HasSuffix(host, ".cdn."+root) || strings.HasSuffix(host, ".xethub."+root) {
			return true
		}
		if strings.HasSuffix(host, "."+root) {
			prefix := strings.TrimSuffix(host, "."+root)
			if !strings.Contains(prefix, ".") && strings.HasPrefix(prefix, "cdn-lfs") {
				return true
			}
		}
	}
	return false
}

// validateAllowedDownloadURL enforces HTTPS, no userinfo, default/443 port, RFC 1123 non-IP host,
// and strict asset-delivery host allowlist for both initial URLs and every redirect hop.
// Trust boundary note: download cache lives in the current user's 0700 cache directory; system
// proxy env vars follow http.ProxyFromEnvironment while SHA-256 verification remains mandatory.
func validateAllowedDownloadURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" {
		return fmt.Errorf("%w: must use https", errLocalDisallowedHost)
	}
	if u.User != nil {
		return fmt.Errorf("%w: userinfo forbidden", errLocalDisallowedHost)
	}
	if p := u.Port(); p != "" && p != "443" {
		return fmt.Errorf("%w: non-443 port forbidden", errLocalDisallowedHost)
	}
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(u.Hostname())), ".")
	if !isValidHostnameSyntax(host) || !isAllowedAssetHost(host) {
		return fmt.Errorf("%w: %q", errLocalDisallowedHost, host)
	}
	return nil
}

// StartDownload validates the curated model, starts an asynchronous SHA-256-verified background
// download (installing the pinned llama-server runtime automatically if missing on Thin installs),
// and returns immediately so IPC calls never block on multi-GB transfers.
func (m *LocalLLMManager) StartDownload(modelID string, useMirror bool) (ipc.LocalLLMStatusPayload, error) {
	st, _, err := m.startDownloadInternal(modelID, useMirror)
	return st, err
}

func (m *LocalLLMManager) startDownloadInternal(modelID string, useMirror bool) (ipc.LocalLLMStatusPayload, chan struct{}, error) {
	spec, ok := config.LookupLocalModel(modelID)
	if !ok {
		return m.Status(), nil, errors.New(classifyLocalLLMError(errLocalUnknownModel))
	}
	if !isValidSHA256Hex(spec.GGUFSHA256) || (spec.MMProjFile != "" && !isValidSHA256Hex(spec.MMProjSHA256)) {
		return m.Status(), nil, errors.New(classifyLocalLLMError(errLocalSHA256Required))
	}
	// Store Strategy A (Apple 2.4.5(iv)/2.5.2 & Microsoft Store 10.2.7):
	// When external runtime binary downloads are disabled and no statically bundled llama-server
	// binary is present, reject downloading/extracting external executables fail-closed.
	if buildflags.DisableExternalRuntimeDownload {
		if rtBin, _ := m.resolveRuntimeBinary(); rtBin == "" {
			return m.Status(), nil, errors.New(classifyLocalLLMError(errLocalStoreExternalBinaryDisabled))
		}
	}
	modelsDir := filepath.Join(m.cacheDir, "models")
	// Pi P2-4: reject symlink cacheDir/modelsDir BEFORE MkdirAll so we never create dirs through symlinks.
	if err := ensureNonSymlinkIfExists(m.cacheDir); err != nil {
		return m.Status(), nil, errors.New(classifyLocalLLMError(err))
	}
	if err := ensureNonSymlinkIfExists(modelsDir); err != nil {
		return m.Status(), nil, errors.New(classifyLocalLLMError(err))
	}
	if err := os.MkdirAll(modelsDir, 0o700); err != nil {
		return m.Status(), nil, errors.New(classifyLocalLLMError(errLocalDiskIO))
	}
	if err := ensureNonSymlinkDir(m.cacheDir); err != nil {
		return m.Status(), nil, errors.New(classifyLocalLLMError(err))
	}
	if err := ensureNonSymlinkDir(modelsDir); err != nil {
		return m.Status(), nil, errors.New(classifyLocalLLMError(err))
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return m.Status(), nil, errors.New(classifyLocalLLMError(errLocalManagerClosed))
	}
	if m.downloadingID != "" {
		m.mu.Unlock()
		return m.Status(), nil, errors.New(classifyLocalLLMError(errLocalDownloadInProgress))
	}
	prevDone := m.activeWorkerDone
	m.mu.Unlock()

	if prevDone != nil {
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-prevDone:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-timer.C:
			return m.Status(), nil, errors.New(classifyLocalLLMError(errLocalDownloadInProgress))
		}
	}

	dlCtx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		cancel()
		return m.Status(), nil, errors.New(classifyLocalLLMError(errLocalManagerClosed))
	}
	if m.downloadingID != "" || m.activeWorkerDone != nil {
		m.mu.Unlock()
		cancel()
		return m.Status(), nil, errors.New(classifyLocalLLMError(errLocalDownloadInProgress))
	}
	m.downloadGen++
	myGen := m.downloadGen
	doneCh := make(chan struct{})
	m.downloadingID = spec.ID
	m.downloadPercent = 0
	m.downloadStatus = "downloading"
	m.downloadCancel = cancel
	m.downloadDone = doneCh
	m.activeWorkerDone = doneCh
	m.lastErr = ""
	m.dlWg.Add(1)
	m.mu.Unlock()

	go func() {
		defer m.dlWg.Done()
		defer cancel()
		defer func() {
			m.mu.Lock()
			if m.activeWorkerDone == doneCh {
				m.activeWorkerDone = nil
			}
			if m.downloadDone == doneCh {
				m.downloadDone = nil
			}
			m.mu.Unlock()
			close(doneCh)
		}()
		err := m.runDownloadPipeline(dlCtx, myGen, spec, useMirror, modelsDir)
		m.mu.Lock()
		if m.downloadGen == myGen {
			m.downloadingID = ""
			m.downloadCancel = nil
			if err == nil {
				m.downloadPercent = 100
				m.downloadStatus = "ready"
				m.lastErr = ""
			} else if errors.Is(err, context.Canceled) {
				m.downloadPercent = 0
				m.downloadStatus = "cancelled"
				m.lastErr = ""
			} else {
				code := classifyLocalLLMError(err)
				m.downloadStatus = "error"
				m.lastErr = code
				m.logger.Warn("local_llm download failed", "model", spec.ID, "code", code)
			}
		}
		m.mu.Unlock()
	}()

	return m.Status(), doneCh, nil
}

// DownloadModel performs a synchronous curated model + runtime download (primarily for tests & CLI).
func (m *LocalLLMManager) DownloadModel(ctx context.Context, modelID string, useMirror bool) (ipc.LocalLLMStatusPayload, error) {
	_, doneCh, err := m.startDownloadInternal(modelID, useMirror)
	if err != nil {
		return m.Status(), err
	}
	select {
	case <-doneCh:
	case <-ctx.Done():
		m.CancelDownload()
		<-doneCh
		return m.Status(), ctx.Err()
	}
	st := m.Status()
	if st.ErrorText != "" {
		return st, errors.New(st.ErrorText)
	}
	if st.DownloadStatus == "cancelled" {
		return st, context.Canceled
	}
	return st, nil
}

type downloadJob struct {
	url       string
	dest      string
	sha256    string
	isArchive bool
	archive   string
	binDir    string
}

func (m *LocalLLMManager) setDownloadPercentIfGen(gen uint64, pct int) {
	if gen == 0 {
		return
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 99 {
		pct = 99
	}
	m.mu.Lock()
	if m.downloadGen == gen && pct >= m.downloadPercent {
		m.downloadPercent = pct
	}
	m.mu.Unlock()
}

func (m *LocalLLMManager) runDownloadPipeline(ctx context.Context, gen uint64, spec config.LocalModelSpec, useMirror bool, modelsDir string) error {
	jobs := make([]downloadJob, 0, 3)

	// 1. On Thin installs lacking a local llama-server binary, automatically fetch & verify pinned MIT runtime.
	if rtBin, _ := m.resolveRuntimeBinary(); rtBin == "" {
		if buildflags.DisableExternalRuntimeDownload {
			return errLocalStoreExternalBinaryDisabled
		}
		rtSpec, supported := config.CuratedLlamaRuntime(runtime.GOOS, runtime.GOARCH)
		if !supported {
			return errLocalUnsupportedPlatform
		}
		binDir := filepath.Join(m.cacheDir, "bin")
		if err := ensureNonSymlinkIfExists(binDir); err != nil {
			return err
		}
		if err := os.MkdirAll(binDir, 0o700); err != nil {
			return fmt.Errorf("%w: prepare bin dir", errLocalDiskIO)
		}
		if err := ensureNonSymlinkDir(binDir); err != nil {
			return err
		}
		jobs = append(jobs, downloadJob{
			url:       rtSpec.URL,
			dest:      filepath.Join(m.cacheDir, fmt.Sprintf("llama-%s-%s-%s.%s", rtSpec.Tag, rtSpec.OS, rtSpec.Arch, rtSpec.Archive)),
			sha256:    rtSpec.SHA256,
			isArchive: true,
			archive:   rtSpec.Archive,
			binDir:    binDir,
		})
	}

	// 2. Curated vision GGUF + mmproj files.
	ggufURL := spec.GGUFURL
	mmURL := spec.MMProjURL
	if useMirror {
		if spec.GGUFMirrorURL != "" {
			ggufURL = spec.GGUFMirrorURL
		}
		if spec.MMProjMirrorURL != "" {
			mmURL = spec.MMProjMirrorURL
		}
	}
	jobs = append(jobs, downloadJob{url: ggufURL, dest: filepath.Join(modelsDir, spec.GGUFFile), sha256: spec.GGUFSHA256})
	if spec.MMProjFile != "" && mmURL != "" {
		jobs = append(jobs, downloadJob{url: mmURL, dest: filepath.Join(modelsDir, spec.MMProjFile), sha256: spec.MMProjSHA256})
	}

	for idx, job := range jobs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !job.isArchive {
			// Codex P0-1: NEVER skip download without verifying the existing file is non-symlink
			// AND matches the pinned 64-hex SHA-256 digest!
			ok, verr := verifyRegularFileSHA256(job.dest, job.sha256)
			if verr != nil {
				return verr
			}
			if ok {
				donePct := ((idx + 1) * 100) / len(jobs)
				m.setDownloadPercentIfGen(gen, donePct)
				continue
			}
		}
		if err := validateAllowedDownloadURL(job.url); err != nil {
			return err
		}
		if err := m.downloadFileAtomicGen(ctx, gen, job.url, job.dest, job.sha256, idx, len(jobs)); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			if job.isArchive {
				_ = os.Remove(job.dest)
			}
			return err
		}
		if job.isArchive {
			err := extractLlamaRuntimeArchiveCtx(ctx, job.dest, job.archive, job.binDir)
			_ = os.Remove(job.dest)
			if err != nil {
				return err
			}
		}
		donePct := ((idx + 1) * 100) / len(jobs)
		m.setDownloadPercentIfGen(gen, donePct)
	}
	return nil
}

func isValidSHA256Hex(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func ensureNonSymlinkIfExists(dir string) error {
	clean := filepath.Clean(dir)
	fi, err := os.Lstat(clean)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("%w: lstat dir", errLocalDiskIO)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return errLocalSymlinkBlocked
	}
	if !fi.IsDir() {
		return fmt.Errorf("%w: not a directory", errLocalDiskIO)
	}
	return nil
}

func ensureNonSymlinkDir(dir string) error {
	clean := filepath.Clean(dir)
	fi, err := os.Lstat(clean)
	if err != nil {
		return fmt.Errorf("%w: stat dir", errLocalDiskIO)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return errLocalSymlinkBlocked
	}
	if !fi.IsDir() {
		return fmt.Errorf("%w: not a directory", errLocalDiskIO)
	}
	return nil
}

func rejectExistingSymlink(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("%w: lstat dest", errLocalDiskIO)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return errLocalSymlinkBlocked
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%w: dest not regular file", errLocalDiskIO)
	}
	return nil
}

func verifyRegularFileSHA256(path, wantSHA string) (bool, error) {
	wantSHA = strings.ToLower(strings.TrimSpace(wantSHA))
	if !isValidSHA256Hex(wantSHA) {
		return false, errLocalSHA256Required
	}
	lfi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("%w: lstat existing", errLocalDiskIO)
	}
	if lfi.Mode()&os.ModeSymlink != 0 {
		return false, errLocalSymlinkBlocked
	}
	if !lfi.Mode().IsRegular() {
		return false, fmt.Errorf("%w: existing non-regular", errLocalDiskIO)
	}
	f, err := os.Open(path)
	if err != nil {
		return false, fmt.Errorf("%w: open existing", errLocalDiskIO)
	}
	defer f.Close()
	// Codex P1-2: verify opened fd matches Lstat identity to catch Lstat->Open symlink swap.
	ffi, err := f.Stat()
	if err != nil || !ffi.Mode().IsRegular() || !os.SameFile(lfi, ffi) {
		return false, errLocalSymlinkBlocked
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, fmt.Errorf("%w: hash existing", errLocalDiskIO)
	}
	return hex.EncodeToString(h.Sum(nil)) == wantSHA, nil
}

func (m *LocalLLMManager) downloadFileAtomic(ctx context.Context, rawURL, destPath, wantSHA string, idx, total int) error {
	return m.downloadFileAtomicGen(ctx, 0, rawURL, destPath, wantSHA, idx, total)
}

func (m *LocalLLMManager) downloadFileAtomicGen(ctx context.Context, gen uint64, rawURL, destPath, wantSHA string, idx, total int) error {
	wantSHA = strings.ToLower(strings.TrimSpace(wantSHA))
	if !isValidSHA256Hex(wantSHA) {
		return errLocalSHA256Required
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	destDir := filepath.Dir(destPath)
	if err := ensureNonSymlinkDir(destDir); err != nil {
		return err
	}
	if err := rejectExistingSymlink(destPath); err != nil {
		return err
	}
	if total <= 0 {
		total = 1
	}
	basePct := (idx * 100) / total
	m.setDownloadPercentIfGen(gen, basePct)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "DiveMakeup/"+Version)
	resp, err := m.httpCli.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return err
	}
	stopClose := context.AfterFunc(ctx, func() { _ = resp.Body.Close() })
	defer stopClose()
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return localHTTPStatusError{Code: resp.StatusCode}
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	// Codex P0-1: Create an exclusive random temporary file via os.CreateTemp (O_CREATE|O_EXCL)
	// instead of opening a fixed .part path that could be pre-planted as a symlink.
	f, err := os.CreateTemp(destDir, ".dive-dl-*")
	if err != nil {
		return fmt.Errorf("%w: create temp", errLocalDiskIO)
	}
	tmpPath := f.Name()
	_ = f.Chmod(0o600)
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	h := sha256.New()
	w := io.MultiWriter(f, h)
	buf := make([]byte, 128*1024)
	var written int64
	contentLen := resp.ContentLength
	for {
		if err := ctx.Err(); err != nil {
			_ = f.Close()
			return err
		}
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if err := ctx.Err(); err != nil {
				_ = f.Close()
				return err
			}
			if _, werr := w.Write(buf[:n]); werr != nil {
				_ = f.Close()
				return fmt.Errorf("%w: write temp", errLocalDiskIO)
			}
			written += int64(n)
			if contentLen > 0 {
				pct := int((written * 100) / contentLen)
				overall := (idx*100 + pct) / total
				m.setDownloadPercentIfGen(gen, overall)
			} else {
				m.setDownloadPercentIfGen(gen, basePct)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = f.Close()
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			return rerr
		}
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("%w: sync temp", errLocalDiskIO)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("%w: close temp", errLocalDiskIO)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	gotSHA := hex.EncodeToString(h.Sum(nil))
	if gotSHA != wantSHA {
		return errLocalSHA256Mismatch
	}
	if err := ensureNonSymlinkDir(destDir); err != nil {
		return err
	}
	if err := rejectExistingSymlink(destPath); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return fmt.Errorf("%w: rename dest", errLocalDiskIO)
	}
	cleanup = false
	return nil
}

func isWantedRuntimeAsset(base string) bool {
	low := strings.ToLower(base)
	if low == "llama-server" || low == "llama-server.exe" || low == "license" || strings.HasPrefix(low, "license-") {
		return true
	}
	return strings.HasSuffix(low, ".dylib") || strings.HasSuffix(low, ".dll") || strings.Contains(low, ".so")
}

func safeRuntimeTargetName(entryName string) (string, bool) {
	cleaned := strings.ReplaceAll(entryName, "\\", "/")
	if strings.HasPrefix(cleaned, "/") || strings.Contains(cleaned, "..") {
		return "", false
	}
	base := filepath.Base(cleaned)
	if base == "" || base == "." || base == ".." || strings.ContainsAny(base, `/\`) {
		return "", false
	}
	if !isWantedRuntimeAsset(base) {
		return "", false
	}
	return base, true
}

func copyWithContext(ctx context.Context, dst io.Writer, src io.Reader) (int64, error) {
	buf := make([]byte, 64*1024)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, rerr := src.Read(buf)
		if n > 0 {
			if err := ctx.Err(); err != nil {
				return total, err
			}
			wn, werr := dst.Write(buf[:n])
			total += int64(wn)
			if werr != nil {
				return total, fmt.Errorf("%w: write extract temp", errLocalDiskIO)
			}
			if wn != n {
				return total, fmt.Errorf("%w: short write extract temp", errLocalDiskIO)
			}
		}
		if rerr == io.EOF {
			return total, nil
		}
		if rerr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return total, ctxErr
			}
			return total, fmt.Errorf("%w: read extract stream", errLocalDiskIO)
		}
	}
}

func extractLlamaRuntimeArchive(archivePath, kind, destBinDir string) error {
	return extractLlamaRuntimeArchiveCtx(context.Background(), archivePath, kind, destBinDir)
}

func extractLlamaRuntimeArchiveCtx(ctx context.Context, archivePath, kind, destBinDir string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ensureNonSymlinkIfExists(destBinDir); err != nil {
		return err
	}
	if err := os.MkdirAll(destBinDir, 0o700); err != nil {
		return fmt.Errorf("%w: mkdir bin", errLocalDiskIO)
	}
	if err := ensureNonSymlinkDir(destBinDir); err != nil {
		return err
	}
	var totalBytes int64
	const maxBytes = int64(maxExtractedRuntimeMB) * 1024 * 1024
	foundServer := false
	serverName := llamaServerBinaryName()

	writeFile := func(name string, r io.Reader, execPerm bool) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Codex P1-2 / Pi P2-3 / ZCode P2-1: NEVER open fixed destination with O_TRUNC (follows
		// pre-planted symlinks!). Write to exclusive random temp file, verify target non-symlink, then atomic rename.
		if err := ensureNonSymlinkDir(destBinDir); err != nil {
			return err
		}
		dst := filepath.Join(destBinDir, name)
		if err := rejectExistingSymlink(dst); err != nil {
			return err
		}
		perm := os.FileMode(0o600)
		if execPerm {
			perm = 0o700
		}
		out, err := os.CreateTemp(destBinDir, ".extract-*")
		if err != nil {
			return fmt.Errorf("%w: create extract temp", errLocalDiskIO)
		}
		tmpPath := out.Name()
		cleanup := true
		defer func() {
			if cleanup {
				_ = os.Remove(tmpPath)
			}
		}()
		if err := out.Chmod(perm); err != nil {
			_ = out.Close()
			return fmt.Errorf("%w: chmod extract temp", errLocalDiskIO)
		}
		lr := io.LimitReader(r, maxBytes-totalBytes+1)
		n, err := copyWithContext(ctx, out, lr)
		if err != nil {
			_ = out.Close()
			return err
		}
		totalBytes += n
		if totalBytes > maxBytes {
			_ = out.Close()
			return errors.New("local_llm: runtime archive exceeded safety size limit")
		}
		if err := out.Sync(); err != nil {
			_ = out.Close()
			return fmt.Errorf("%w: sync extract temp", errLocalDiskIO)
		}
		if err := out.Close(); err != nil {
			return fmt.Errorf("%w: close extract temp", errLocalDiskIO)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := ensureNonSymlinkDir(destBinDir); err != nil {
			return err
		}
		if err := rejectExistingSymlink(dst); err != nil {
			return err
		}
		if err := os.Rename(tmpPath, dst); err != nil {
			return fmt.Errorf("%w: rename extracted file", errLocalDiskIO)
		}
		cleanup = false
		if strings.EqualFold(name, serverName) {
			foundServer = true
		}
		return nil
	}

	switch kind {
	case "zip":
		zr, err := zip.OpenReader(archivePath)
		if err != nil {
			return fmt.Errorf("local_llm: open zip: %w", err)
		}
		defer zr.Close()
		for _, zf := range zr.File {
			if err := ctx.Err(); err != nil {
				return err
			}
			if zf.FileInfo().IsDir() || zf.Mode()&os.ModeSymlink != 0 {
				continue
			}
			base, ok := safeRuntimeTargetName(zf.Name)
			if !ok {
				continue
			}
			rc, err := zf.Open()
			if err != nil {
				return err
			}
			werr := writeFile(base, rc, strings.EqualFold(base, serverName))
			_ = rc.Close()
			if werr != nil {
				return werr
			}
		}
	case "tar.gz":
		f, err := os.Open(archivePath)
		if err != nil {
			return err
		}
		defer f.Close()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return fmt.Errorf("local_llm: open gzip: %w", err)
		}
		defer gz.Close()
		tr := tar.NewReader(gz)
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return fmt.Errorf("local_llm: read tar: %w", err)
			}
			if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
				continue
			}
			base, ok := safeRuntimeTargetName(hdr.Name)
			if !ok {
				continue
			}
			if err := writeFile(base, tr, strings.EqualFold(base, serverName) || (hdr.Mode&0o111 != 0)); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("local_llm: unsupported archive format %q", kind)
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	if !foundServer {
		return fmt.Errorf("local_llm: verified archive did not contain %s", serverName)
	}
	return nil
}

// CancelDownload aborts an active model download cleanly, clears UI progress immediately,
// and waits boundedly (up to 500ms) for the worker goroutine to exit.
func (m *LocalLLMManager) CancelDownload() ipc.LocalLLMStatusPayload {
	m.mu.Lock()
	if m.closed || (m.downloadCancel == nil && m.activeWorkerDone == nil) {
		m.mu.Unlock()
		return m.Status()
	}
	cancel := m.downloadCancel
	doneCh := m.downloadDone
	m.downloadGen++
	m.downloadingID = ""
	m.downloadPercent = 0
	m.downloadCancel = nil
	m.downloadDone = nil
	m.downloadStatus = "cancelled"
	m.lastErr = ""
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if doneCh != nil {
		timer := time.NewTimer(500 * time.Millisecond)
		select {
		case <-doneCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-timer.C:
		}
	}
	return m.Status()
}

func pickFreeLoopbackPort(preferred int) (int, error) {
	if preferred >= 1024 && preferred <= 65535 {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", preferred))
		if err == nil {
			_ = ln.Close()
			return preferred, nil
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port, nil
}

func validateUserGGUFPath(p string) (string, error) {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" || trimmed == "." {
		return "", errors.New("local_llm: GGUF path must not be empty")
	}
	clean := filepath.Clean(trimmed)
	if clean == "" || clean == "." {
		return "", errors.New("local_llm: GGUF path must be a regular .gguf file")
	}
	fi, err := os.Lstat(clean)
	if err != nil {
		return "", fmt.Errorf("local_llm: file unreadable: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return "", errors.New("local_llm: GGUF path must be a regular non-symlink file")
	}
	if !strings.HasSuffix(strings.ToLower(clean), ".gguf") {
		return "", errors.New("local_llm: file must have .gguf extension")
	}
	return clean, nil
}

func validateAccelerator(accel config.LocalAccelerator) (config.LocalAccelerator, error) {
	switch accel {
	case "", config.LocalAccelAuto:
		return config.LocalAccelAuto, nil
	case config.LocalAccelCPU, config.LocalAccelMetal, config.LocalAccelVulkan, config.LocalAccelCUDA:
		return accel, nil
	default:
		return "", fmt.Errorf("local_llm: unsupported accelerator %q", accel)
	}
}

// Start launches the managed loopback-only llama-server process bound strictly to 127.0.0.1
// and waits for /health readiness before returning. Serialized under lifecycleMu so concurrent
// Start/Stop/Close calls can never leak an orphaned server process.
func (m *LocalLLMManager) Start(ctx context.Context, modelID, customGGUF, customMMProj string, accel config.LocalAccelerator, preferredPort, contextSize int) (ipc.LocalLLMStatusPayload, error) {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	m.mu.Lock()
	isClosed := m.closed
	m.mu.Unlock()
	if isClosed {
		return m.Status(), errors.New(classifyLocalLLMError(errLocalManagerClosed))
	}

	normAccel, err := validateAccelerator(accel)
	if err != nil {
		code := classifyLocalLLMError(errLocalInvalidAccelerator)
		m.setLastError(code)
		return m.Status(), errors.New(code)
	}

	rtBin, _ := m.resolveRuntimeBinary()
	if rtBin == "" {
		code := classifyLocalLLMError(errLocalRuntimeMissing)
		m.setLastError(code)
		return m.Status(), errors.New(code)
	}

	var ggufPath, mmprojPath, servedAlias, resolvedID string
	if strings.TrimSpace(customGGUF) != "" {
		g, err := validateUserGGUFPath(customGGUF)
		if err != nil {
			code := classifyLocalLLMError(errLocalInvalidGGUFPath)
			m.setLastError(code)
			return m.Status(), errors.New(code)
		}
		ggufPath = g
		if strings.TrimSpace(customMMProj) != "" {
			mm, err := validateUserGGUFPath(customMMProj)
			if err != nil {
				code := classifyLocalLLMError(errLocalInvalidGGUFPath)
				m.setLastError(code)
				return m.Status(), errors.New(code)
			}
			mmprojPath = mm
		}
		servedAlias = strings.TrimSuffix(filepath.Base(ggufPath), filepath.Ext(ggufPath))
		resolvedID = servedAlias
	} else {
		lookupID := strings.TrimSpace(modelID)
		if lookupID == "" {
			lookupID = config.DefaultLocalModelID
		}
		spec, ok := config.LookupLocalModel(lookupID)
		if !ok {
			code := classifyLocalLLMError(errLocalUnknownModel)
			m.setLastError(code)
			return m.Status(), errors.New(code)
		}
		g, mm, _, found := m.resolveModelFiles(spec)
		if !found {
			code := classifyLocalLLMError(errLocalModelNotDownloaded)
			m.setLastError(code)
			return m.Status(), errors.New(code)
		}
		// Codex P1-1: verify curated model SHA-256 integrity on Start() before executing llama-server
		// so tampered/corrupt cached GGUF or mmproj files are rejected fail-closed!
		if okHash, herr := verifyRegularFileSHA256(g, spec.GGUFSHA256); herr != nil {
			code := classifyLocalLLMError(herr)
			m.setLastError(code)
			return m.Status(), errors.New(code)
		} else if !okHash {
			code := classifyLocalLLMError(errLocalSHA256Mismatch)
			m.setLastError(code)
			return m.Status(), errors.New(code)
		}
		if mm != "" && spec.MMProjSHA256 != "" {
			if okHash, herr := verifyRegularFileSHA256(mm, spec.MMProjSHA256); herr != nil {
				code := classifyLocalLLMError(herr)
				m.setLastError(code)
				return m.Status(), errors.New(code)
			} else if !okHash {
				code := classifyLocalLLMError(errLocalSHA256Mismatch)
				m.setLastError(code)
				return m.Status(), errors.New(code)
			}
		}
		ggufPath = g
		mmprojPath = mm
		servedAlias = spec.ServedModelName
		resolvedID = spec.ID
	}

	// Stop any prior managed server cleanly under lifecycleMu before starting the new model.
	m.stopLocked()

	if preferredPort < 1024 || preferredPort > 65535 {
		preferredPort = config.DefaultEmbeddedLocalPort
	}
	if contextSize < 1024 || contextSize > 131072 {
		contextSize = config.DefaultEmbeddedContextSize
	}

	port, err := pickFreeLoopbackPort(preferredPort)
	if err != nil {
		code := classifyLocalLLMError(errLocalPortUnavailable)
		m.setLastError(code)
		return m.Status(), errors.New(code)
	}

	// Mint a fresh per-launch 256-bit Bearer token passed via LLAMA_API_KEY env var
	// (never on CLI args, never logged, never exposed over IPC) so untrusted local
	// processes cannot call the loopback inference server unauthenticated.
	rawTok := make([]byte, 32)
	if _, err := rand.Read(rawTok); err != nil {
		code := classifyLocalLLMError(errLocalTokenPersistFailed)
		m.setLastError(code)
		return m.Status(), errors.New(code)
	}
	tokenStr := "dive-local-" + hex.EncodeToString(rawTok)
	config.ZeroBytes(rawTok)
	tokenBytes := []byte(tokenStr)

	cliGGUF := NormalizeWindowsVerbatimPathForLegacyConsumer(ggufPath)
	args := []string{
		"--host", "127.0.0.1",
		"--port", strconv.Itoa(port),
		"--model", cliGGUF,
		"--alias", servedAlias,
		"--ctx-size", strconv.Itoa(contextSize),
		"--no-webui",
	}
	if mmprojPath != "" {
		args = append(args, "--mmproj", NormalizeWindowsVerbatimPathForLegacyConsumer(mmprojPath))
	}
	if normAccel == config.LocalAccelCPU {
		args = append(args, "-ngl", "0")
	} else {
		args = append(args, "-ngl", "99")
	}

	cmd := exec.Command(rtBin, args...)
	cmd.Env = replaceOrAppendEnv(os.Environ(), "LLAMA_API_KEY", tokenStr)
	configureLocalLLMCmd(cmd)
	stderrCap := newBoundedStderrCapture(4096)
	cmd.Stderr = stderrCap
	mp, err := startManaged(cmd)
	if err != nil {
		config.ZeroBytes(tokenBytes)
		code := classifyLocalLLMError(errLocalProcessStartFailed)
		m.setLastError(code)
		m.logger.Warn("local_llm failed to start managed llama-server", "code", code, "port", port)
		return m.Status(), errors.New(code)
	}
	if m.guard != nil && mp.pid() > 0 {
		if err := m.guard.Attach(mp.pid()); err != nil {
			m.logger.Warn("local_llm: attach child guard failed", "err", err)
		}
	}
	var reaper *parentDeathReaper
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" && mp.pid() > 1 {
		m.mu.Lock()
		lBin := m.launcherBin
		m.mu.Unlock()
		if r, rErr := spawnParentDeathReaper(lBin, mp.pid()); rErr != nil {
			m.logger.Warn("local_llm: attach macOS parent-death reaper failed", "err", rErr)
		} else {
			reaper = r
		}
	}

	// Register pending child immediately BEFORE readiness wait so Close/Stop can never miss it.
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		mp.stopBounded(2 * time.Second)
		reaper.Disarm()
		config.ZeroBytes(tokenBytes)
		return m.Status(), errors.New("local_llm: manager closed during startup")
	}
	m.proc = mp
	m.reaper = reaper
	m.apiToken = tokenBytes
	m.runningPort = port
	m.loadedModelID = resolvedID
	m.servedAlias = servedAlias
	m.mu.Unlock()

	// Wait for loopback /health readiness (bounded to 20s or ctx deadline).
	healthURL := fmt.Sprintf("http://127.0.0.1:%d/health", port)
	hc := &http.Client{Timeout: 1 * time.Second}
	deadline := time.Now().Add(20 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			break
		}
		m.mu.Lock()
		closedNow := m.closed
		m.mu.Unlock()
		if closedNow {
			break
		}
		if exited, _ := mp.waitTimeout(50 * time.Millisecond); exited {
			m.clearProcIfMatch(mp)
			// Codex P1-6: never forward raw child stderr over IPC or into UI ErrorText.
			code := classifyLocalLLMError(errLocalProcessExited)
			m.setLastError(code)
			m.logger.Warn("local_llm llama-server exited prematurely", "code", code, "port", port, "stderr_bytes", len(stderrCap.String()))
			return m.Status(), errors.New(code)
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, healthURL, nil)
		req.Header.Set("Authorization", "Bearer "+tokenStr)
		resp, rerr := hc.Do(req)
		if rerr == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				ready = true
				break
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !ready {
		mp.stopBounded(2 * time.Second)
		m.clearProcIfMatch(mp)
		code := classifyLocalLLMError(errLocalHealthTimeout)
		if ctx.Err() != nil {
			code = classifyLocalLLMError(context.Canceled)
		}
		m.setLastError(code)
		return m.Status(), errors.New(code)
	}

	if err := config.WriteManagedLocalTokenFile(m.TokenFilePath(), port, tokenStr); err != nil {
		mp.stopBounded(2 * time.Second)
		m.clearProcIfMatch(mp)
		code := classifyLocalLLMError(errLocalTokenPersistFailed)
		m.setLastError(code)
		return m.Status(), errors.New(code)
	}

	m.mu.Lock()
	m.lastErr = ""
	m.mu.Unlock()
	m.logger.Info("managed local llama-server ready", "port", port, "model", resolvedID, "alias", servedAlias)
	return m.Status(), nil
}

func replaceOrAppendEnv(base []string, key, val string) []string {
	prefix := key + "="
	out := make([]string, 0, len(base)+1)
	for _, kv := range base {
		if strings.HasPrefix(kv, prefix) {
			continue
		}
		out = append(out, kv)
	}
	return append(out, prefix+val)
}

func (m *LocalLLMManager) clearProcIfMatch(mp *managedProc) {
	m.mu.Lock()
	var reaper *parentDeathReaper
	var tok []byte
	matched := m.proc == mp
	if matched {
		m.proc = nil
		reaper = m.reaper
		m.reaper = nil
		tok = m.apiToken
		m.apiToken = nil
		m.runningPort = 0
		m.loadedModelID = ""
		m.servedAlias = ""
	}
	m.mu.Unlock()
	if matched {
		config.RemoveManagedLocalTokenFile(m.TokenFilePath())
		config.ZeroBytes(tok)
		reaper.Disarm()
	}
}

func (m *LocalLLMManager) stopLocked() {
	m.mu.Lock()
	mp := m.proc
	reaper := m.reaper
	tok := m.apiToken
	m.proc = nil
	m.reaper = nil
	m.apiToken = nil
	m.runningPort = 0
	m.loadedModelID = ""
	m.servedAlias = ""
	m.mu.Unlock()
	config.RemoveManagedLocalTokenFile(m.TokenFilePath())
	config.ZeroBytes(tok)
	if mp != nil {
		mp.stopBounded(2 * time.Second)
	}
	reaper.Disarm()
}

// Stop gracefully terminates the managed llama-server child process (idempotent).
func (m *LocalLLMManager) Stop(_ context.Context) error {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	m.stopLocked()
	return nil
}

// Close marks the manager closed, cancels any active download, waits for download cleanup,
// and terminates any running or starting llama-server process cleanly.
func (m *LocalLLMManager) Close(_ context.Context) error {
	m.mu.Lock()
	m.closed = true
	cancel := m.downloadCancel
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	m.dlWg.Wait()

	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	m.stopLocked()
	return nil
}

func (m *LocalLLMManager) setLastError(msg string) {
	m.mu.Lock()
	m.lastErr = msg
	m.mu.Unlock()
}
