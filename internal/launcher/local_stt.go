//go:build !mas && !msstore

package launcher

import (
	"archive/tar"
	"bytes"
	"compress/bzip2"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/ipc"
)

const (
	localSTTMaxRedirects         = 10
	localSTTMaxExtractedBytes    = 600 << 20 // 600 MiB extracted cap per archive
	localSTTMaxArchiveEntries    = 512
	localSTTMaxUploadBytes       = 16 << 20 // 16 MiB multipart upload cap
	localSTTMaxConcurrentRuns    = 2
	localSTTTranscribeTimeout    = 20 * time.Second
	localSTTMaxStdoutBytes       = 1 << 20 // 1 MiB stdout cap
	localSTTMaxStderrBytes       = 256 << 10
	localSTTDefaultLicenseString = "sherpa-onnx v2.0.4 (Apache-2.0) / SenseVoice-Small int8 (FunASR Model License)"
)

var (
	errLocalSTTUnknownModel      = errors.New("local_stt: unknown model")
	errLocalSTTUnsupportedTarget = errors.New("local_stt: unsupported platform")
	errLocalSTTDisallowedHost    = errors.New("local_stt: disallowed download host")
	errLocalSTTTooManyRedirects  = errors.New("local_stt: too many redirects")
	errLocalSTTSHA256Mismatch    = errors.New("local_stt: sha256 mismatch")
	errLocalSTTSizeMismatch      = errors.New("local_stt: size mismatch")
	errLocalSTTArchiveInvalid    = errors.New("local_stt: invalid archive")
	errLocalSTTBombLimit         = errors.New("local_stt: archive exceeds safety limit")
	errLocalSTTSymlinkBlocked    = errors.New("local_stt: symlink blocked")
	errLocalSTTMissingAssets     = errors.New("local_stt: runtime or model missing")
	errLocalSTTDownloadActive    = errors.New("local_stt: download already active")
	errLocalSTTClosed            = errors.New("local_stt: manager closed")
	errLocalSTTDiskIO            = errors.New("local_stt: disk io error")
	errLocalSTTRunnerFailed      = errors.New("local_stt: runner failed")
	errLocalSTTBadOutput         = errors.New("local_stt: invalid transcription output")
)

type localSTTHTTPStatusError struct {
	Code int
}

func (e localSTTHTTPStatusError) Error() string {
	return fmt.Sprintf("local_stt: http %d", e.Code)
}

func classifyLocalSTTError(err error) string {
	if err == nil {
		return ""
	}
	var httpErr localSTTHTTPStatusError
	if errors.As(err, &httpErr) && httpErr.Code >= 100 && httpErr.Code <= 599 {
		return fmt.Sprintf("local_stt_err:http_status:%d", httpErr.Code)
	}
	switch {
	case errors.Is(err, context.Canceled):
		return "local_stt_err:canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "local_stt_err:timeout"
	case errors.Is(err, errLocalSTTUnknownModel):
		return "local_stt_err:unknown_model"
	case errors.Is(err, errLocalSTTUnsupportedTarget):
		return "local_stt_err:unsupported_platform"
	case errors.Is(err, errLocalSTTDisallowedHost):
		return "local_stt_err:disallowed_host"
	case errors.Is(err, errLocalSTTTooManyRedirects):
		return "local_stt_err:too_many_redirects"
	case errors.Is(err, errLocalSTTSHA256Mismatch):
		return "local_stt_err:sha256_mismatch"
	case errors.Is(err, errLocalSTTSizeMismatch):
		return "local_stt_err:size_mismatch"
	case errors.Is(err, errLocalSTTArchiveInvalid):
		return "local_stt_err:invalid_archive"
	case errors.Is(err, errLocalSTTBombLimit):
		return "local_stt_err:archive_bomb_limit"
	case errors.Is(err, errLocalSTTSymlinkBlocked):
		return "local_stt_err:symlink_blocked"
	case errors.Is(err, errLocalSTTMissingAssets):
		return "local_stt_err:assets_missing"
	case errors.Is(err, errLocalSTTDownloadActive):
		return "local_stt_err:download_in_progress"
	case errors.Is(err, errLocalSTTClosed):
		return "local_stt_err:manager_closed"
	case errors.Is(err, errLocalSTTDiskIO):
		return "local_stt_err:disk_io"
	case errors.Is(err, errLocalSTTRunnerFailed):
		return "local_stt_err:runner_failed"
	case errors.Is(err, errLocalSTTBadOutput):
		return "local_stt_err:invalid_output"
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		if netErr.Timeout() {
			return "local_stt_err:network_timeout"
		}
		return "local_stt_err:network_unreachable"
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		if urlErr.Timeout() {
			return "local_stt_err:network_timeout"
		}
		return "local_stt_err:network_unreachable"
	}
	return "local_stt_err:internal"
}

type localSTTRunRequest struct {
	RuntimeBinary string
	RuntimeRoot   string
	ModelFile     string
	TokensFile    string
	WAVPath       string
	Guard         *ChildGuard
}

type localSTTRunnerFunc func(ctx context.Context, req localSTTRunRequest) (string, error)

// LocalSTTManager manages an authenticated loopback-only HTTP /v1/audio/transcriptions facade
// backed by verified, SHA-256-pinned sherpa-onnx-offline + SenseVoice-Small int8 artifacts.
// It uses port 0 on 127.0.0.1 and a per-start 256-bit Bearer token (never logged).
type LocalSTTManager struct {
	cacheDir string
	guard    *ChildGuard
	logger   *slog.Logger
	httpCli  *http.Client
	runner   localSTTRunnerFunc
	goos     string
	goarch   string

	lifecycleMu sync.Mutex

	mu              sync.Mutex
	closed          bool
	server          *http.Server
	listener        net.Listener
	listenAddr      string
	bearerToken     string
	activeModelID   string
	runCtx          context.Context
	runCancel       context.CancelFunc
	sem             chan struct{}
	downloadingID   string
	downloadPercent int
	downloadStatus  string
	downloadCancel  context.CancelFunc
	downloadGen     uint64
	lastErr         string

	dlWG sync.WaitGroup
}

// NewLocalSTTManager constructs a LocalSTTManager storing verified runtime and model archives
// inside cacheDir. Fails closed (empty cacheDir) rather than falling back to world-writable os.TempDir().
func NewLocalSTTManager(cacheDir string, guard *ChildGuard, logger *slog.Logger) *LocalSTTManager {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	cleaned := strings.TrimSpace(cacheDir)
	if cleaned == "" {
		if base, err := os.UserCacheDir(); err == nil && strings.TrimSpace(base) != "" {
			cleaned = filepath.Join(base, "DiveMakeup", "local-stt")
		}
	}
	if cleaned != "" {
		cleaned = filepath.Clean(cleaned)
	}
	return &LocalSTTManager{
		cacheDir: cleaned,
		guard:    guard,
		logger:   logger,
		httpCli:  newLocalSTTHTTPClient(),
		runner:   defaultLocalSTTRunner,
		goos:     runtime.GOOS,
		goarch:   runtime.GOARCH,
		sem:      make(chan struct{}, localSTTMaxConcurrentRuns),
	}
}

func newLocalSTTHTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   10 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			IdleConnTimeout:       60 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= localSTTMaxRedirects {
				return errLocalSTTTooManyRedirects
			}
			if err := config.ValidateLocalSTTDownloadURL(req.URL.String()); err != nil {
				return fmt.Errorf("%w: %v", errLocalSTTDisallowedHost, err)
			}
			req.Header.Del("Authorization")
			return nil
		},
	}
}

func (m *LocalSTTManager) runtimeBaseDir() string {
	if m.cacheDir == "" {
		return ""
	}
	return filepath.Join(m.cacheDir, "runtime", m.goos+"-"+m.goarch)
}

func (m *LocalSTTManager) modelBaseDir(modelID string) string {
	if m.cacheDir == "" {
		return ""
	}
	return filepath.Join(m.cacheDir, "models", strings.ToLower(strings.TrimSpace(modelID)))
}

func (m *LocalSTTManager) tmpDir() string {
	if m.cacheDir == "" {
		return ""
	}
	return filepath.Join(m.cacheDir, "tmp")
}

func (m *LocalSTTManager) resolveRuntime() (binPath, rootDir string, spec config.LocalSTTRuntimeSpec, ok bool) {
	if m.cacheDir == "" {
		return "", "", config.LocalSTTRuntimeSpec{}, false
	}
	spec, found := config.LookupLocalSTTRuntime(m.goos, m.goarch)
	if !found {
		return "", "", config.LocalSTTRuntimeSpec{}, false
	}
	root := m.runtimeBaseDir()
	bin, err := findFileWithinArchiveRoot(root, filepath.Join("bin", spec.BinaryName), spec.BinaryName)
	if err != nil {
		return "", "", spec, false
	}
	return bin, root, spec, true
}

func (m *LocalSTTManager) resolveModel(modelID string) (modelFile, tokensFile string, spec config.LocalSTTModelSpec, ok bool) {
	if m.cacheDir == "" {
		return "", "", config.LocalSTTModelSpec{}, false
	}
	if strings.TrimSpace(modelID) == "" {
		modelID = config.DefaultLocalSTTModelID
	}
	spec, found := config.LookupLocalSTTModel(modelID)
	if !found {
		return "", "", config.LocalSTTModelSpec{}, false
	}
	root := m.modelBaseDir(spec.ID)
	mf, err := findFileWithinArchiveRoot(root, spec.ModelRelFile)
	if err != nil {
		return "", "", spec, false
	}
	tf, err := findFileWithinArchiveRoot(root, spec.TokensRelFile)
	if err != nil {
		return "", "", spec, false
	}
	return mf, tf, spec, true
}

func lstatNoSymlinkPath(rootClean, target string) (os.FileInfo, error) {
	rel, err := filepath.Rel(rootClean, filepath.Clean(target))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return nil, os.ErrNotExist
	}
	cur := rootClean
	parts := strings.Split(rel, string(filepath.Separator))
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			return nil, os.ErrNotExist
		}
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if err != nil {
			return nil, err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return nil, errLocalSTTSymlinkBlocked
		}
		if i < len(parts)-1 {
			if !fi.IsDir() {
				return nil, os.ErrNotExist
			}
			continue
		}
		if !fi.Mode().IsRegular() {
			return nil, os.ErrNotExist
		}
		return fi, nil
	}
	return nil, os.ErrNotExist
}

func verifyNoSymlinkDirsUnderRoot(rootClean, dirPath string) error {
	cleanDir := filepath.Clean(dirPath)
	if cleanDir == rootClean {
		fi, err := os.Lstat(rootClean)
		if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return errLocalSTTSymlinkBlocked
		}
		return nil
	}
	rel, err := filepath.Rel(rootClean, cleanDir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("%w: dir escapes destination", errLocalSTTArchiveInvalid)
	}
	cur := rootClean
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return errLocalSTTSymlinkBlocked
		}
	}
	return nil
}

func findFileWithinArchiveRoot(root string, relCandidates ...string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", os.ErrNotExist
	}
	rootClean := filepath.Clean(root)
	info, err := os.Lstat(rootClean)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", os.ErrNotExist
	}
	check := func(dir string) (string, bool) {
		for _, rel := range relCandidates {
			cand := filepath.Join(dir, filepath.FromSlash(rel))
			if !isPathWithinDir(rootClean, cand) {
				continue
			}
			if _, err := lstatNoSymlinkPath(rootClean, cand); err == nil {
				return cand, true
			}
		}
		return "", false
	}
	if p, ok := check(rootClean); ok {
		return p, nil
	}
	entries, err := os.ReadDir(rootClean)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 || !entry.IsDir() {
			continue
		}
		if p, ok := check(filepath.Join(rootClean, entry.Name())); ok {
			return p, nil
		}
	}
	return "", os.ErrNotExist
}

func isPathWithinDir(rootDir, targetPath string) bool {
	rel, err := filepath.Rel(filepath.Clean(rootDir), filepath.Clean(targetPath))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func buildLocalSTTLicenseSummary(modelSpec config.LocalSTTModelSpec, hasModel bool) string {
	rtPart := fmt.Sprintf("sherpa-onnx %s (%s)", config.PinnedSherpaOnnxTag, config.PinnedSherpaOnnxLicense)
	if hasModel && modelSpec.DisplayName != "" && modelSpec.License != "" {
		return fmt.Sprintf("%s / %s (%s)", rtPart, modelSpec.DisplayName, modelSpec.License)
	}
	return localSTTDefaultLicenseString
}

// StatusPayload returns the current status of the managed local STT runtime, model, download,
// and loopback endpoint. Callers must NEVER log BearerToken.
func (m *LocalSTTManager) StatusPayload() ipc.LocalSTTStatusPayload {
	_, _, _, rtOK := m.resolveRuntime()
	m.mu.Lock()
	activeID := m.activeModelID
	running := m.server != nil && m.listenAddr != ""
	addr := m.listenAddr
	token := m.bearerToken
	dlID := m.downloadingID
	dlPct := m.downloadPercent
	dlStatus := m.downloadStatus
	lastErr := m.lastErr
	m.mu.Unlock()

	modelLookupID := activeID
	if modelLookupID == "" {
		modelLookupID = config.DefaultLocalSTTModelID
	}
	_, _, modelSpec, modelOK := m.resolveModel(modelLookupID)

	baseURL := ""
	if running && addr != "" {
		baseURL = "http://" + addr + "/v1"
	}
	return ipc.LocalSTTStatusPayload{
		Supported:        true,
		RuntimeInstalled: rtOK,
		ModelInstalled:   modelOK,
		Running:          running,
		LoopbackBaseURL:  baseURL,
		BearerToken:      token,
		ActiveModelID:    activeID,
		LicenseSummary:   buildLocalSTTLicenseSummary(modelSpec, modelSpec.ID != ""),
		DownloadingID:    dlID,
		DownloadPercent:  dlPct,
		DownloadStatus:   dlStatus,
		ErrorText:        lastErr,
	}
}

// StartDownload validates the requested curated model ID and target platform, then starts
// a cancelable asynchronous SHA-256-verified .tar.bz2 download and extraction.
func (m *LocalSTTManager) StartDownload(modelID string) (ipc.LocalSTTStatusPayload, error) {
	if strings.TrimSpace(modelID) == "" {
		modelID = config.DefaultLocalSTTModelID
	}
	modelSpec, ok := config.LookupLocalSTTModel(modelID)
	if !ok {
		return m.StatusPayload(), errors.New(classifyLocalSTTError(errLocalSTTUnknownModel))
	}
	if err := config.ValidateLocalSTTModelSpec(modelSpec); err != nil {
		return m.StatusPayload(), errors.New(classifyLocalSTTError(errLocalSTTArchiveInvalid))
	}
	rtSpec, ok := config.LookupLocalSTTRuntime(m.goos, m.goarch)
	if !ok {
		return m.StatusPayload(), errors.New(classifyLocalSTTError(errLocalSTTUnsupportedTarget))
	}
	if err := config.ValidateLocalSTTRuntimeSpec(rtSpec); err != nil {
		return m.StatusPayload(), errors.New(classifyLocalSTTError(errLocalSTTArchiveInvalid))
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return m.StatusPayload(), errors.New(classifyLocalSTTError(errLocalSTTClosed))
	}
	if m.downloadingID != "" {
		m.mu.Unlock()
		return m.StatusPayload(), errors.New(classifyLocalSTTError(errLocalSTTDownloadActive))
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.downloadGen++
	gen := m.downloadGen
	m.downloadingID = modelSpec.ID
	m.downloadPercent = 0
	m.downloadStatus = "downloading"
	m.downloadCancel = cancel
	m.lastErr = ""
	m.dlWG.Add(1)
	m.mu.Unlock()

	go m.runDownload(ctx, gen, rtSpec, modelSpec)
	return m.StatusPayload(), nil
}

func (m *LocalSTTManager) runDownload(ctx context.Context, gen uint64, rtSpec config.LocalSTTRuntimeSpec, modelSpec config.LocalSTTModelSpec) {
	defer m.dlWG.Done()
	defer func() {
		m.mu.Lock()
		if m.downloadGen == gen {
			m.downloadCancel = nil
		}
		m.mu.Unlock()
	}()

	_, _, _, needRuntime := m.resolveRuntime()
	needRuntime = !needRuntime
	_, _, _, needModel := m.resolveModel(modelSpec.ID)
	needModel = !needModel

	if err := m.prepareCacheDir(); err != nil {
		m.finishDownload(gen, "failed", 0, classifyLocalSTTError(err))
		return
	}

	var err error
	if needRuntime {
		m.setDownloadStateIfGen(gen, "downloading_runtime", 0)
		err = m.downloadAndExtractArchive(
			ctx,
			rtSpec.DownloadURL,
			rtSpec.SHA256,
			rtSpec.SizeBytes,
			m.runtimeBaseDir(),
			func(frac float64) {
				if needModel {
					m.setDownloadPercentIfGen(gen, int(frac*25))
				} else {
					m.setDownloadPercentIfGen(gen, int(frac*100))
				}
			},
			func(stageDir string) error {
				_, findErr := findFileWithinArchiveRoot(stageDir, filepath.Join("bin", rtSpec.BinaryName), rtSpec.BinaryName)
				if findErr != nil {
					return fmt.Errorf("%w: runtime binary missing in archive", errLocalSTTArchiveInvalid)
				}
				return nil
			},
		)
		if err != nil {
			status := "failed"
			if errors.Is(err, context.Canceled) {
				status = "canceled"
			}
			m.finishDownload(gen, status, 0, classifyLocalSTTError(err))
			return
		}
	}

	if needModel {
		basePct := 0
		spanPct := 100
		if needRuntime {
			basePct = 25
			spanPct = 75
		}
		m.setDownloadStateIfGen(gen, "downloading_model", basePct)
		err = m.downloadAndExtractArchive(
			ctx,
			modelSpec.DownloadURL,
			modelSpec.SHA256,
			modelSpec.SizeBytes,
			m.modelBaseDir(modelSpec.ID),
			func(frac float64) {
				m.setDownloadPercentIfGen(gen, basePct+int(frac*float64(spanPct)))
			},
			func(stageDir string) error {
				if _, e1 := findFileWithinArchiveRoot(stageDir, modelSpec.ModelRelFile); e1 != nil {
					return fmt.Errorf("%w: model file missing in archive", errLocalSTTArchiveInvalid)
				}
				if _, e2 := findFileWithinArchiveRoot(stageDir, modelSpec.TokensRelFile); e2 != nil {
					return fmt.Errorf("%w: tokens file missing in archive", errLocalSTTArchiveInvalid)
				}
				return nil
			},
		)
		if err != nil {
			status := "failed"
			if errors.Is(err, context.Canceled) {
				status = "canceled"
			}
			m.finishDownload(gen, status, basePct, classifyLocalSTTError(err))
			return
		}
	}

	m.finishDownload(gen, "ready", 100, "")
}

func ensureSafePrivateDir(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("%w: cache directory unavailable", errLocalSTTDiskIO)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("%w: mkdir", errLocalSTTDiskIO)
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("%w: lstat dir", errLocalSTTDiskIO)
	}
	if err := verifyLocalSTTDirOwner(fi); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("%w: chmod dir", errLocalSTTDiskIO)
	}
	fi, err = os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("%w: re-lstat dir", errLocalSTTDiskIO)
	}
	return verifySafeLocalSTTDir(dir, fi)
}

func (m *LocalSTTManager) prepareCacheDir() error {
	if m.cacheDir == "" {
		return fmt.Errorf("%w: user cache directory unavailable", errLocalSTTDiskIO)
	}
	for _, sub := range []string{
		m.cacheDir,
		filepath.Join(m.cacheDir, "runtime"),
		filepath.Join(m.cacheDir, "models"),
		m.tmpDir(),
	} {
		if err := ensureSafePrivateDir(sub); err != nil {
			return err
		}
	}
	return nil
}

func (m *LocalSTTManager) setDownloadStateIfGen(gen uint64, status string, pct int) {
	m.mu.Lock()
	if m.downloadGen == gen {
		m.downloadStatus = status
		m.downloadPercent = clampPercent(pct)
	}
	m.mu.Unlock()
}

func (m *LocalSTTManager) setDownloadPercentIfGen(gen uint64, pct int) {
	m.mu.Lock()
	if m.downloadGen == gen {
		c := clampPercent(pct)
		if c > m.downloadPercent {
			m.downloadPercent = c
		}
	}
	m.mu.Unlock()
}

func (m *LocalSTTManager) finishDownload(gen uint64, status string, pct int, errCode string) {
	m.mu.Lock()
	if m.downloadGen == gen {
		m.downloadingID = ""
		m.downloadStatus = status
		m.downloadPercent = clampPercent(pct)
		m.lastErr = errCode
		m.downloadCancel = nil
	}
	m.mu.Unlock()
}

func clampPercent(p int) int {
	if p < 0 {
		return 0
	}
	if p > 100 {
		return 100
	}
	return p
}

// CancelDownload aborts any in-flight archive download.
func (m *LocalSTTManager) CancelDownload() ipc.LocalSTTStatusPayload {
	m.mu.Lock()
	cancel := m.downloadCancel
	if cancel != nil {
		m.downloadStatus = "canceling"
	}
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return m.StatusPayload()
}

func (m *LocalSTTManager) downloadAndExtractArchive(
	ctx context.Context,
	rawURL, wantSHA string,
	wantSize int64,
	destDir string,
	onProgress func(frac float64),
	verifyFn func(stageDir string) error,
) error {
	if err := config.ValidateLocalSTTDownloadURL(rawURL); err != nil {
		return fmt.Errorf("%w: %v", errLocalSTTDisallowedHost, err)
	}
	if !config.ValidateLocalSTTSHA256(wantSHA) {
		return errLocalSTTSHA256Mismatch
	}
	if wantSize <= 0 {
		return errLocalSTTSizeMismatch
	}

	parentDir := filepath.Dir(destDir)
	if err := ensureSafePrivateDir(parentDir); err != nil {
		return err
	}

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
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return localSTTHTTPStatusError{Code: resp.StatusCode}
	}

	tmpArchive, err := os.CreateTemp(parentDir, ".download-*.tar.bz2")
	if err != nil {
		return fmt.Errorf("%w: create temp archive", errLocalSTTDiskIO)
	}
	tmpArchivePath := tmpArchive.Name()
	defer func() {
		_ = os.Remove(tmpArchivePath)
	}()
	if err := tmpArchive.Chmod(0o600); err != nil {
		_ = tmpArchive.Close()
		return fmt.Errorf("%w: chmod temp archive", errLocalSTTDiskIO)
	}

	hasher := sha256.New()
	var written int64
	buf := make([]byte, 64*1024)
	limited := io.LimitReader(resp.Body, wantSize+1)
	for {
		if err := ctx.Err(); err != nil {
			_ = tmpArchive.Close()
			return err
		}
		n, rErr := limited.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > wantSize {
				_ = tmpArchive.Close()
				return errLocalSTTSizeMismatch
			}
			hasher.Write(buf[:n])
			if _, wErr := tmpArchive.Write(buf[:n]); wErr != nil {
				_ = tmpArchive.Close()
				return fmt.Errorf("%w: write temp archive", errLocalSTTDiskIO)
			}
			if onProgress != nil {
				onProgress(float64(written) / float64(wantSize))
			}
		}
		if rErr != nil {
			if errors.Is(rErr, io.EOF) {
				break
			}
			_ = tmpArchive.Close()
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			return rErr
		}
	}
	if err := tmpArchive.Close(); err != nil {
		return fmt.Errorf("%w: close temp archive", errLocalSTTDiskIO)
	}
	if written != wantSize {
		return errLocalSTTSizeMismatch
	}
	gotSHA := hex.EncodeToString(hasher.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(gotSHA), []byte(wantSHA)) != 1 {
		return errLocalSTTSHA256Mismatch
	}

	stageDir, err := os.MkdirTemp(parentDir, ".stage-*")
	if err != nil {
		return fmt.Errorf("%w: create stage dir", errLocalSTTDiskIO)
	}
	cleanupStage := true
	defer func() {
		if cleanupStage {
			_ = os.RemoveAll(stageDir)
		}
	}()
	if err := os.Chmod(stageDir, 0o700); err != nil {
		return fmt.Errorf("%w: chmod stage dir", errLocalSTTDiskIO)
	}

	f, err := os.Open(tmpArchivePath)
	if err != nil {
		return fmt.Errorf("%w: open verified archive", errLocalSTTDiskIO)
	}
	extractErr := extractTarBz2Bounded(f, stageDir, localSTTMaxExtractedBytes, localSTTMaxArchiveEntries)
	_ = f.Close()
	if extractErr != nil {
		return extractErr
	}
	if verifyFn != nil {
		if err := verifyFn(stageDir); err != nil {
			return err
		}
	}

	if err := replaceDirAtomic(stageDir, destDir); err != nil {
		return err
	}
	cleanupStage = false
	return nil
}

func replaceDirAtomic(stageDir, destDir string) error {
	cleanDest := filepath.Clean(destDir)
	if fi, err := os.Lstat(cleanDest); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return errLocalSTTSymlinkBlocked
		}
		backup := cleanDest + ".old-" + randHexSuffix(6)
		if err := os.Rename(cleanDest, backup); err != nil {
			return fmt.Errorf("%w: backup existing dir", errLocalSTTDiskIO)
		}
		if err := os.Rename(stageDir, cleanDest); err != nil {
			_ = os.Rename(backup, cleanDest)
			return fmt.Errorf("%w: install staged dir", errLocalSTTDiskIO)
		}
		_ = os.RemoveAll(backup)
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("%w: lstat destination", errLocalSTTDiskIO)
	}
	if err := os.Rename(stageDir, cleanDest); err != nil {
		return fmt.Errorf("%w: install staged dir", errLocalSTTDiskIO)
	}
	return nil
}

func randHexSuffix(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func isWindowsReservedDeviceName(seg string) bool {
	base := seg
	if dot := strings.IndexByte(seg, '.'); dot >= 0 {
		base = seg[:dot]
	}
	base = strings.ToUpper(strings.TrimRight(base, " ."))
	switch base {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	default:
		return false
	}
}

func validateArchiveEntryPath(rawName string, isDir bool) (string, error) {
	if rawName == "" || strings.ContainsRune(rawName, 0) {
		return "", fmt.Errorf("%w: empty or nul entry name", errLocalSTTArchiveInvalid)
	}
	norm := strings.ReplaceAll(rawName, "\\", "/")
	if strings.HasPrefix(norm, "/") {
		return "", fmt.Errorf("%w: absolute entry path", errLocalSTTArchiveInvalid)
	}
	if strings.ContainsRune(norm, ':') {
		return "", fmt.Errorf("%w: colon/drive/stream entry path", errLocalSTTArchiveInvalid)
	}
	for _, seg := range strings.Split(norm, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return "", fmt.Errorf("%w: path traversal segment", errLocalSTTArchiveInvalid)
		}
		if strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") {
			return "", fmt.Errorf("%w: invalid trailing dot or space in entry segment", errLocalSTTArchiveInvalid)
		}
		if isWindowsReservedDeviceName(seg) {
			return "", fmt.Errorf("%w: windows reserved device name in entry", errLocalSTTArchiveInvalid)
		}
	}
	clean := path.Clean(norm)
	if clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
		return "", fmt.Errorf("%w: escaped entry path", errLocalSTTArchiveInvalid)
	}
	if clean == "." {
		if isDir {
			return ".", nil
		}
		return "", fmt.Errorf("%w: invalid file entry '.'", errLocalSTTArchiveInvalid)
	}
	return clean, nil
}

// extractTarBz2Bounded unpacks a .tar.bz2 stream into destDir with strict anti-traversal,
// anti-symlink/hardlink, entry-count, and total-extracted-byte bomb limits.
func extractTarBz2Bounded(r io.Reader, destDir string, maxExtractedBytes int64, maxEntries int) error {
	if maxExtractedBytes <= 0 {
		maxExtractedBytes = localSTTMaxExtractedBytes
	}
	if maxEntries <= 0 {
		maxEntries = localSTTMaxArchiveEntries
	}
	destClean := filepath.Clean(destDir)
	tr := tar.NewReader(bzip2.NewReader(r))
	var (
		totalBytes int64
		entries    int
	)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("%w: read tar entry", errLocalSTTArchiveInvalid)
		}
		entries++
		if entries > maxEntries {
			return fmt.Errorf("%w: too many archive entries", errLocalSTTBombLimit)
		}
		switch hdr.Typeflag {
		case tar.TypeSymlink, tar.TypeLink:
			return fmt.Errorf("%w: symlink or hardlink entry rejected", errLocalSTTSymlinkBlocked)
		case tar.TypeDir:
			cleanRel, vErr := validateArchiveEntryPath(hdr.Name, true)
			if vErr != nil {
				return vErr
			}
			if cleanRel == "." {
				continue
			}
			target := filepath.Join(destClean, filepath.FromSlash(cleanRel))
			if !isPathWithinDir(destClean, target) {
				return fmt.Errorf("%w: dir escapes destination", errLocalSTTArchiveInvalid)
			}
			if err := os.MkdirAll(target, 0o700); err != nil {
				return fmt.Errorf("%w: mkdir extracted dir", errLocalSTTDiskIO)
			}
			if err := verifyNoSymlinkDirsUnderRoot(destClean, target); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			cleanRel, vErr := validateArchiveEntryPath(hdr.Name, false)
			if vErr != nil {
				return vErr
			}
			if hdr.Size < 0 || hdr.Size > maxExtractedBytes-totalBytes {
				return fmt.Errorf("%w: extracted byte limit exceeded", errLocalSTTBombLimit)
			}
			target := filepath.Join(destClean, filepath.FromSlash(cleanRel))
			if !isPathWithinDir(destClean, target) {
				return fmt.Errorf("%w: file escapes destination", errLocalSTTArchiveInvalid)
			}
			parent := filepath.Dir(target)
			if err := os.MkdirAll(parent, 0o700); err != nil {
				return fmt.Errorf("%w: mkdir extracted parent", errLocalSTTDiskIO)
			}
			if err := verifyNoSymlinkDirsUnderRoot(destClean, parent); err != nil {
				return err
			}
			if fi, lErr := os.Lstat(target); lErr == nil && (fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular()) {
				return errLocalSTTSymlinkBlocked
			}
			mode := os.FileMode(0o600)
			if hdr.Mode&0o111 != 0 {
				mode = 0o700
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
			if err != nil {
				return fmt.Errorf("%w: create extracted file", errLocalSTTDiskIO)
			}
			remaining := maxExtractedBytes - totalBytes
			n, copyErr := io.Copy(out, io.LimitReader(tr, remaining+1))
			closeErr := out.Close()
			if copyErr != nil {
				return fmt.Errorf("%w: extract file data", errLocalSTTArchiveInvalid)
			}
			if closeErr != nil {
				return fmt.Errorf("%w: close extracted file", errLocalSTTDiskIO)
			}
			if n > remaining {
				return fmt.Errorf("%w: extracted stream exceeded byte limit", errLocalSTTBombLimit)
			}
			totalBytes += n
		default:
			return fmt.Errorf("%w: unsupported tar entry type %d", errLocalSTTArchiveInvalid, hdr.Typeflag)
		}
	}
	return nil
}

// Start launches the authenticated 127.0.0.1:0 HTTP /v1/audio/transcriptions facade backed by
// verified sherpa-onnx-offline and the requested SenseVoice model.
func (m *LocalSTTManager) Start(_ context.Context, modelID string) (ipc.LocalSTTStatusPayload, error) {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	if strings.TrimSpace(modelID) == "" {
		modelID = config.DefaultLocalSTTModelID
	}
	spec, ok := config.LookupLocalSTTModel(modelID)
	if !ok {
		return m.StatusPayload(), errors.New(classifyLocalSTTError(errLocalSTTUnknownModel))
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return m.StatusPayload(), errors.New(classifyLocalSTTError(errLocalSTTClosed))
	}
	if m.server != nil && m.activeModelID == spec.ID {
		m.mu.Unlock()
		return m.StatusPayload(), nil
	}
	m.mu.Unlock()

	rtBin, rtRoot, _, rtOK := m.resolveRuntime()
	modelFile, tokensFile, _, modelOK := m.resolveModel(spec.ID)
	if !rtOK || !modelOK {
		return m.StatusPayload(), errors.New(classifyLocalSTTError(errLocalSTTMissingAssets))
	}
	if err := ensureSafePrivateDir(m.tmpDir()); err != nil {
		return m.StatusPayload(), errors.New(classifyLocalSTTError(err))
	}

	// Stop any previous listener cleanly before binding a new port and minting a fresh token.
	m.stopLocked()

	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return m.StatusPayload(), errors.New(classifyLocalSTTError(err))
	}
	bearerToken := hex.EncodeToString(tokenBytes)
	clear(tokenBytes)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return m.StatusPayload(), errors.New(classifyLocalSTTError(err))
	}
	listenAddr := ln.Addr().String()
	runCtx, runCancel := context.WithCancel(context.Background())

	handler := m.newTranscriptionHandler(runCtx, listenAddr, bearerToken, rtBin, rtRoot, modelFile, tokensFile)
	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	m.mu.Lock()
	m.server = srv
	m.listener = ln
	m.listenAddr = listenAddr
	m.bearerToken = bearerToken
	m.activeModelID = spec.ID
	m.runCtx = runCtx
	m.runCancel = runCancel
	m.lastErr = ""
	m.mu.Unlock()

	go func() {
		if serveErr := srv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			runCancel()
			m.mu.Lock()
			if m.server == srv {
				m.server = nil
				m.listener = nil
				m.listenAddr = ""
				m.bearerToken = ""
				m.activeModelID = ""
				m.runCtx = nil
				m.runCancel = nil
				m.lastErr = classifyLocalSTTError(serveErr)
			}
			m.mu.Unlock()
		}
	}()

	m.logger.Info("started local STT loopback facade", "model", spec.ID, "addr", listenAddr)
	return m.StatusPayload(), nil
}

func (m *LocalSTTManager) newTranscriptionHandler(baseCtx context.Context, expectedHost, expectedToken, rtBin, rtRoot, modelFile, tokensFile string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")

		// Block DNS rebinding by enforcing exact 127.0.0.1:<port> Host header.
		if r.Host != expectedHost {
			writeLocalSTTJSON(w, http.StatusForbidden, map[string]string{"error": "local_stt_err:invalid_host"})
			return
		}
		// Block browser CSRF/fetch requests carrying Origin or Sec-Fetch-Site headers.
		if strings.TrimSpace(r.Header.Get("Origin")) != "" || strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")) != "" {
			writeLocalSTTJSON(w, http.StatusForbidden, map[string]string{"error": "local_stt_err:origin_forbidden"})
			return
		}
		// Enforce per-start 256-bit Bearer token in constant time (never log token!).
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "Bearer ") {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeLocalSTTJSON(w, http.StatusUnauthorized, map[string]string{"error": "local_stt_err:unauthorized"})
			return
		}
		gotToken := strings.TrimPrefix(auth, "Bearer ")
		if len(gotToken) != len(expectedToken) || subtle.ConstantTimeCompare([]byte(gotToken), []byte(expectedToken)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeLocalSTTJSON(w, http.StatusUnauthorized, map[string]string{"error": "local_stt_err:unauthorized"})
			return
		}

		if r.URL.Path != "/v1/audio/transcriptions" {
			writeLocalSTTJSON(w, http.StatusNotFound, map[string]string{"error": "local_stt_err:not_found"})
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			writeLocalSTTJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "local_stt_err:method_not_allowed"})
			return
		}

		select {
		case m.sem <- struct{}{}:
			defer func() { <-m.sem }()
		default:
			writeLocalSTTJSON(w, http.StatusTooManyRequests, map[string]string{"error": "local_stt_err:busy"})
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, localSTTMaxUploadBytes)
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeLocalSTTJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "local_stt_err:payload_too_large"})
				return
			}
			writeLocalSTTJSON(w, http.StatusBadRequest, map[string]string{"error": "local_stt_err:invalid_multipart"})
			return
		}
		if r.MultipartForm != nil {
			defer func() { _ = r.MultipartForm.RemoveAll() }()
		}

		f, _, err := r.FormFile("file")
		if err != nil {
			writeLocalSTTJSON(w, http.StatusBadRequest, map[string]string{"error": "local_stt_err:missing_audio_file"})
			return
		}
		defer f.Close()

		var header [12]byte
		n, hErr := io.ReadFull(f, header[:])
		if hErr != nil || n < 12 || string(header[0:4]) != "RIFF" || string(header[8:12]) != "WAVE" {
			writeLocalSTTJSON(w, http.StatusBadRequest, map[string]string{"error": "local_stt_err:invalid_wav"})
			return
		}

		tmpDir := m.tmpDir()
		if err := ensureSafePrivateDir(tmpDir); err != nil {
			writeLocalSTTJSON(w, http.StatusInternalServerError, map[string]string{"error": classifyLocalSTTError(err)})
			return
		}
		wavFile, err := os.CreateTemp(tmpDir, "stt-*.wav")
		if err != nil {
			writeLocalSTTJSON(w, http.StatusInternalServerError, map[string]string{"error": "local_stt_err:disk_io"})
			return
		}
		wavPath := wavFile.Name()
		defer func() { _ = os.Remove(wavPath) }()
		if err := wavFile.Chmod(0o600); err != nil {
			_ = wavFile.Close()
			writeLocalSTTJSON(w, http.StatusInternalServerError, map[string]string{"error": "local_stt_err:disk_io"})
			return
		}

		if _, err := wavFile.Write(header[:]); err != nil {
			_ = wavFile.Close()
			writeLocalSTTJSON(w, http.StatusInternalServerError, map[string]string{"error": "local_stt_err:disk_io"})
			return
		}
		if _, err := io.Copy(wavFile, io.LimitReader(f, localSTTMaxUploadBytes)); err != nil {
			_ = wavFile.Close()
			writeLocalSTTJSON(w, http.StatusBadRequest, map[string]string{"error": "local_stt_err:invalid_audio_stream"})
			return
		}
		if err := wavFile.Close(); err != nil {
			writeLocalSTTJSON(w, http.StatusInternalServerError, map[string]string{"error": "local_stt_err:disk_io"})
			return
		}

		runCtx, cancel := context.WithTimeout(baseCtx, localSTTTranscribeTimeout)
		defer cancel()
		stopHTTP := context.AfterFunc(r.Context(), cancel)
		defer stopHTTP()

		text, runErr := m.runner(runCtx, localSTTRunRequest{
			RuntimeBinary: rtBin,
			RuntimeRoot:   rtRoot,
			ModelFile:     modelFile,
			TokensFile:    tokensFile,
			WAVPath:       wavPath,
			Guard:         m.guard,
		})
		if runErr != nil {
			writeLocalSTTJSON(w, http.StatusInternalServerError, map[string]string{"error": classifyLocalSTTError(runErr)})
			return
		}

		writeLocalSTTJSON(w, http.StatusOK, map[string]string{"text": text})
	})
}

func writeLocalSTTJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

var localSTTAllowedEnvKeys = map[string]struct{}{
	"PATH":        {},
	"HOME":        {},
	"USERPROFILE": {},
	"SYSTEMROOT":  {},
	"WINDIR":      {},
	"SYSTEMDRIVE": {},
	"TMPDIR":      {},
	"TEMP":        {},
	"TMP":         {},
	"LANG":        {},
	"LC_ALL":      {},
	"LC_CTYPE":    {},
}

func replaceEnvCaseInsensitive(env []string, key, val string) []string {
	upperKey := strings.ToUpper(key)
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, kv := range env {
		idx := strings.IndexByte(kv, '=')
		if idx > 0 && strings.ToUpper(kv[:idx]) == upperKey {
			if !replaced {
				out = append(out, key+"="+val)
				replaced = true
			}
			continue
		}
		out = append(out, kv)
	}
	if !replaced {
		out = append(out, key+"="+val)
	}
	return out
}

func localSTTRuntimeEnv(baseEnv []string, goos, rtBin, rtRoot string) []string {
	env := make([]string, 0, len(localSTTAllowedEnvKeys)+2)
	for _, kv := range baseEnv {
		idx := strings.IndexByte(kv, '=')
		if idx <= 0 {
			continue
		}
		if _, ok := localSTTAllowedEnvKeys[strings.ToUpper(kv[:idx])]; !ok {
			continue
		}
		env = append(env, kv)
	}

	var libDirs []string
	seen := make(map[string]struct{})
	addIfWithin := func(dir string) {
		clean := filepath.Clean(dir)
		if !isPathWithinDir(rtRoot, clean) {
			return
		}
		fi, err := os.Lstat(clean)
		if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return
		}
		if _, ok := seen[clean]; ok {
			return
		}
		seen[clean] = struct{}{}
		libDirs = append(libDirs, clean)
	}
	binDir := filepath.Dir(rtBin)
	addIfWithin(filepath.Join(filepath.Dir(binDir), "lib"))
	addIfWithin(filepath.Join(rtRoot, "lib"))
	addIfWithin(binDir)

	if len(libDirs) == 0 {
		return env
	}
	joined := strings.Join(libDirs, string(os.PathListSeparator))
	switch goos {
	case "linux":
		return replaceOrAppendEnv(env, "LD_LIBRARY_PATH", joined)
	case "darwin":
		return replaceOrAppendEnv(env, "DYLD_LIBRARY_PATH", joined)
	case "windows":
		existing := ""
		for _, kv := range env {
			if len(kv) > 5 && strings.EqualFold(kv[:5], "PATH=") {
				existing = kv[5:]
				break
			}
		}
		newPath := joined
		if existing != "" {
			newPath = joined + string(os.PathListSeparator) + existing
		}
		return replaceEnvCaseInsensitive(env, "PATH", newPath)
	default:
		return env
	}
}

func defaultLocalSTTRunner(ctx context.Context, req localSTTRunRequest) (string, error) {
	cmd := exec.CommandContext(ctx, req.RuntimeBinary,
		"--tokens="+req.TokensFile,
		"--sense-voice-model="+req.ModelFile,
		"--sense-voice-use-itn=1",
		"--num-threads=2",
		req.WAVPath,
	)
	configureLocalLLMCmd(cmd)
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = localSTTRuntimeEnv(os.Environ(), runtime.GOOS, req.RuntimeBinary, req.RuntimeRoot)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &limitedBuffer{buf: &stdout, max: localSTTMaxStdoutBytes}
	cmd.Stderr = &limitedBuffer{buf: &stderr, max: localSTTMaxStderrBytes}
	if err := cmd.Start(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		return "", errLocalSTTRunnerFailed
	}
	if req.Guard != nil && cmd.Process != nil {
		if err := req.Guard.Attach(cmd.Process.Pid); err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return "", errLocalSTTRunnerFailed
		}
	}
	if err := cmd.Wait(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		return "", errLocalSTTRunnerFailed
	}
	return parseSherpaOfflineText(stdout.Bytes())
}

type limitedBuffer struct {
	buf *bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if rem := l.max - l.buf.Len(); rem > 0 {
		if len(p) <= rem {
			l.buf.Write(p)
		} else {
			l.buf.Write(p[:rem])
		}
	}
	return len(p), nil
}

func parseSherpaOfflineText(raw []byte) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", errLocalSTTBadOutput
	}
	var direct struct {
		Text *string `json:"text"`
	}
	if json.Unmarshal(trimmed, &direct) == nil && direct.Text != nil {
		return *direct.Text, nil
	}
	lines := bytes.Split(trimmed, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		line := bytes.TrimSpace(lines[i])
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		var obj struct {
			Text *string `json:"text"`
		}
		if json.Unmarshal(line, &obj) == nil && obj.Text != nil {
			return *obj.Text, nil
		}
	}
	return "", errLocalSTTBadOutput
}

func (m *LocalSTTManager) stopLocked() {
	m.mu.Lock()
	srv := m.server
	runCancel := m.runCancel
	m.server = nil
	m.listener = nil
	m.listenAddr = ""
	m.bearerToken = ""
	m.activeModelID = ""
	m.runCtx = nil
	m.runCancel = nil
	m.mu.Unlock()
	if runCancel != nil {
		runCancel()
	}
	if srv != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = srv.Shutdown(shutdownCtx)
		cancel()
	}
}

// Stop shuts down the active loopback HTTP server, cancels in-flight transcriptions,
// and clears its ephemeral Bearer token.
func (m *LocalSTTManager) Stop(_ context.Context) error {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	m.stopLocked()
	return nil
}

// Close cancels any active download and in-flight transcriptions, waits for download workers,
// and stops the HTTP server.
func (m *LocalSTTManager) Close(_ context.Context) error {
	m.mu.Lock()
	m.closed = true
	cancel := m.downloadCancel
	runCancel := m.runCancel
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if runCancel != nil {
		runCancel()
	}
	m.dlWG.Wait()
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	m.stopLocked()
	return nil
}
