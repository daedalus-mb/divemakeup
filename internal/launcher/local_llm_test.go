package launcher

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
)

func TestLocalLLMManagerFlavorDetectionThinAndBundled(t *testing.T) {
	// 1. Thin mode: empty binDir & cacheDir
	thinBin := t.TempDir()
	thinCache := t.TempDir()
	mgrThin := NewLocalLLMManager(thinBin, thinCache, nil, nil)
	stThin := mgrThin.Status()
	if stThin.PackageFlavor != "thin" || stThin.RuntimeInstalled || stThin.Running {
		t.Fatalf("expected thin flavor without runtime, got %+v", stThin)
	}

	// 2. Bundled mode (Windows/Linux sibling local-llm/bin + local-llm/models)
	bundledBin := t.TempDir()
	bundledCache := t.TempDir()
	rtDir := filepath.Join(bundledBin, "local-llm", "bin")
	modDir := filepath.Join(bundledBin, "local-llm", "models")
	if err := os.MkdirAll(rtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(modDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rtDir, llamaServerBinaryName()), []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	spec, ok := config.LookupLocalModel(config.DefaultLocalModelID)
	if !ok {
		t.Fatalf("default local model %q missing from catalog", config.DefaultLocalModelID)
	}
	if err := os.WriteFile(filepath.Join(modDir, spec.GGUFFile), []byte("gguf-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modDir, spec.MMProjFile), []byte("mmproj-data"), 0o644); err != nil {
		t.Fatal(err)
	}

	mgrBundled := NewLocalLLMManager(bundledBin, bundledCache, nil, nil)
	stBundled := mgrBundled.Status()
	if stBundled.PackageFlavor != "bundled" || !stBundled.RuntimeInstalled {
		t.Fatalf("expected bundled flavor with runtime installed, got %+v", stBundled)
	}
	if len(stBundled.DownloadedModels) != 1 || stBundled.DownloadedModels[0] != spec.ID {
		t.Fatalf("expected bundled model %q discovered, got %+v", spec.ID, stBundled.DownloadedModels)
	}

	// 3. macOS .app Contents/Resources/local-llm layout
	appRoot := t.TempDir()
	macOSBin := filepath.Join(appRoot, "Contents", "MacOS")
	resModels := filepath.Join(appRoot, "Contents", "Resources", "local-llm", "models")
	if err := os.MkdirAll(macOSBin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(resModels, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resModels, spec.GGUFFile), []byte("gguf-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resModels, spec.MMProjFile), []byte("mmproj-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	mgrMac := NewLocalLLMManager(macOSBin, t.TempDir(), nil, nil)
	if got := mgrMac.Status().PackageFlavor; got != "bundled" {
		t.Fatalf("expected macOS Contents/Resources/local-llm detected as bundled, got %q", got)
	}
}

func TestLocalLLMManagerSecurityInvariantsAndFailClosedChecks(t *testing.T) {
	if err := validateAllowedDownloadURL("https://huggingface.co/Qwen/model.gguf"); err != nil {
		t.Fatalf("huggingface.co should be allowed: %v", err)
	}
	if err := validateAllowedDownloadURL("https://hf-mirror.com/Qwen/model.gguf"); err != nil {
		t.Fatalf("hf-mirror.com should be allowed: %v", err)
	}
	if err := validateAllowedDownloadURL("https://objects.githubusercontent.com/release.tar.gz"); err != nil {
		t.Fatalf("objects.githubusercontent.com should be allowed: %v", err)
	}
	for _, bad := range []string{
		"http://huggingface.co/model.gguf",
		"https://evil.example/model.gguf",
		"https://user:pass@huggingface.co/model.gguf",
		"file:///etc/passwd",
	} {
		if err := validateAllowedDownloadURL(bad); err == nil {
			t.Fatalf("expected disallowed URL %q rejected", bad)
		}
	}

	// Archive traversal checks.
	for _, bad := range []string{"../llama-server", "/usr/bin/llama-server", "a/../../llama-server", "evil.sh"} {
		if _, ok := safeRuntimeTargetName(bad); ok {
			t.Fatalf("expected archive entry %q rejected", bad)
		}
	}
	if base, ok := safeRuntimeTargetName("build/bin/llama-server"); !ok || base != "llama-server" {
		t.Fatalf("expected build/bin/llama-server accepted as llama-server, got %q ok=%v", base, ok)
	}

	// GGUF path validation: empty, ".", symlink, and non-.gguf must all fail closed.
	for _, badPath := range []string{"", " ", ".", " . "} {
		if _, err := validateUserGGUFPath(badPath); err == nil {
			t.Fatalf("expected invalid GGUF path %q rejected", badPath)
		}
	}
	tmp := t.TempDir()
	target := filepath.Join(tmp, "real.gguf")
	_ = os.WriteFile(target, []byte("gguf"), 0o644)
	link := filepath.Join(tmp, "link.gguf")
	if err := os.Symlink(target, link); err == nil {
		if _, err := validateUserGGUFPath(link); err == nil {
			t.Fatal("expected symlink GGUF path rejected fail-closed")
		}
	}
	if _, err := validateUserGGUFPath(filepath.Join(tmp, "bad.txt")); err == nil {
		t.Fatal("expected non-.gguf file rejected")
	}

	// Every curated model MUST have non-empty 64-hex pinned SHA-256 digests.
	for _, sp := range config.CuratedLocalModels() {
		if len(sp.GGUFSHA256) != 64 {
			t.Errorf("model %s missing 64-hex GGUFSHA256", sp.ID)
		}
		if sp.MMProjFile != "" && len(sp.MMProjSHA256) != 64 {
			t.Errorf("model %s missing 64-hex MMProjSHA256", sp.ID)
		}
	}

	mgr := NewLocalLLMManager(t.TempDir(), t.TempDir(), nil, nil)
	if _, err := mgr.DownloadModel(context.Background(), "nonexistent-model", false); err == nil {
		t.Fatal("expected unknown model ID rejected")
	}

	// downloadFileAtomic MUST fail closed on empty SHA-256, mismatch, and disallowed redirect.
	body := []byte("synthetic-gguf-payload")
	sum := sha256.Sum256(body)
	goodHex := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect-evil" {
			http.Redirect(w, r, "https://evil.example/payload", http.StatusFound)
			return
		}
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	dst := filepath.Join(t.TempDir(), "test.gguf")
	if err := mgr.downloadFileAtomic(context.Background(), srv.URL+"/ok", dst, "", 0, 1); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("expected fail-closed error on empty SHA-256, got %v", err)
	}
	if err := mgr.downloadFileAtomic(context.Background(), srv.URL+"/ok", dst, strings.Repeat("0", 64), 0, 1); err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Fatalf("expected SHA-256 mismatch error, got %v", err)
	}
	if err := mgr.downloadFileAtomic(context.Background(), srv.URL+"/redirect-evil", dst, goodHex, 0, 1); err == nil || !strings.Contains(err.Error(), "disallowed download host") {
		t.Fatalf("expected redirect allowlist rejection, got %v", err)
	}
	if err := mgr.downloadFileAtomic(context.Background(), srv.URL+"/ok", dst, goodHex, 0, 1); err != nil {
		t.Fatalf("expected valid SHA-256 download to succeed, got %v", err)
	}

	// Start must reject unknown model, invalid accelerator, and calls after Close.
	rtBinDir := filepath.Join(mgr.cacheDir, "bin")
	_ = os.MkdirAll(rtBinDir, 0o755)
	_ = os.WriteFile(filepath.Join(rtBinDir, llamaServerBinaryName()), []byte("stub"), 0o755)
	if _, err := mgr.Start(context.Background(), "unknown-model", "", "", config.LocalAccelAuto, 0, 0); err == nil {
		t.Fatal("expected Start to reject unknown model ID")
	}
	if _, err := mgr.Start(context.Background(), config.DefaultLocalModelID, "", "", config.LocalAccelerator("bogus"), 0, 0); err == nil {
		t.Fatal("expected Start to reject invalid accelerator")
	}
	if err := mgr.Close(context.Background()); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if _, err := mgr.Start(context.Background(), config.DefaultLocalModelID, "", "", config.LocalAccelAuto, 0, 0); err == nil {
		t.Fatal("expected Start after Close to fail closed")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

type blockingCancelReadCloser struct {
	started chan struct{}
	closed  atomic.Bool
	unblock chan struct{}
}

func (b *blockingCancelReadCloser) Read(p []byte) (int, error) {
	select {
	case <-b.started:
	default:
		close(b.started)
	}
	<-b.unblock
	return 0, io.ErrUnexpectedEOF
}

func (b *blockingCancelReadCloser) Close() error {
	if b.closed.CompareAndSwap(false, true) {
		close(b.unblock)
	}
	return nil
}

func TestLocalLLMManagerCancelDuringStalledBodyReadReturnsPromptly(t *testing.T) {
	cacheDir := t.TempDir()
	binDir := filepath.Join(cacheDir, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, llamaServerBinaryName()), []byte("stub"), 0o700); err != nil {
		t.Fatal(err)
	}

	mgr := NewLocalLLMManager(t.TempDir(), cacheDir, nil, nil)
	defer func() { _ = mgr.Close(context.Background()) }()

	body := &blockingCancelReadCloser{
		started: make(chan struct{}),
		unblock: make(chan struct{}),
	}
	mgr.httpCli = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode:    http.StatusOK,
				ContentLength: 10 * 1024 * 1024,
				Header:        make(http.Header),
				Body:          body,
			}, nil
		}),
	}

	st, err := mgr.StartDownload(config.DefaultLocalModelID, false)
	if err != nil {
		t.Fatalf("StartDownload failed: %v", err)
	}
	if st.DownloadingID != config.DefaultLocalModelID {
		t.Fatalf("expected DownloadingID=%q, got %+v", config.DefaultLocalModelID, st)
	}

	select {
	case <-body.started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for stalled HTTP body Read to start")
	}

	start := time.Now()
	after := mgr.CancelDownload()
	elapsed := time.Since(start)
	if elapsed > 500*time.Millisecond {
		t.Fatalf("CancelDownload took %v, want <= 500ms", elapsed)
	}
	if !body.closed.Load() {
		t.Fatal("expected CancelDownload to close stalled HTTP response body immediately")
	}
	if after.DownloadingID != "" || after.DownloadPercent != 0 || after.DownloadStatus != "cancelled" || after.ErrorText != "" {
		t.Fatalf("unexpected status after CancelDownload: %+v", after)
	}

	// Ensure tmp files are cleaned up.
	entries, _ := os.ReadDir(filepath.Join(cacheDir, "models"))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".dive-dl-") {
			t.Fatalf("leaked temp download file after cancel: %s", e.Name())
		}
	}
}

func TestLocalLLMManagerCancelAndImmediateRestartNoConcurrentOverlap(t *testing.T) {
	cacheDir := t.TempDir()
	binDir := filepath.Join(cacheDir, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, llamaServerBinaryName()), []byte("stub"), 0o700); err != nil {
		t.Fatal(err)
	}

	spec, ok := config.LookupLocalModel(config.DefaultLocalModelID)
	if !ok {
		t.Fatal("default model missing")
	}
	_ = spec

	mgr := NewLocalLLMManager(t.TempDir(), cacheDir, nil, nil)
	defer func() { _ = mgr.Close(context.Background()) }()

	var active atomic.Int32
	var maxActive atomic.Int32
	var reqNum atomic.Int32
	firstStarted := make(chan struct{}, 1)
	secondStarted := make(chan struct{}, 1)

	mgr.httpCli = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			cur := active.Add(1)
			for {
				prev := maxActive.Load()
				if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
					break
				}
			}
			n := reqNum.Add(1)
			if n == 1 {
				select {
				case firstStarted <- struct{}{}:
				default:
				}
				return &http.Response{
					StatusCode:    http.StatusOK,
					ContentLength: -1, // exercise chunked / unknown ContentLength baseline progress path
					Header:        make(http.Header),
					Body: &callbackReadCloser{
						readFn: func(p []byte) (int, error) {
							<-req.Context().Done()
							return 0, req.Context().Err()
						},
						closeFn: func() error {
							active.Add(-1)
							return nil
						},
					},
				}, nil
			}
			select {
			case secondStarted <- struct{}{}:
			default:
			}
			return &http.Response{
				StatusCode:    http.StatusOK,
				ContentLength: 1024,
				Header:        make(http.Header),
				Body: &callbackReadCloser{
					readFn: func(p []byte) (int, error) {
						time.Sleep(15 * time.Millisecond)
						<-req.Context().Done()
						return 0, req.Context().Err()
					},
					closeFn: func() error {
						active.Add(-1)
						return nil
					},
				},
			}, nil
		}),
	}

	if _, err := mgr.StartDownload(config.DefaultLocalModelID, false); err != nil {
		t.Fatalf("first StartDownload failed: %v", err)
	}
	select {
	case <-firstStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("first download never started")
	}

	stCancel := mgr.CancelDownload()
	if stCancel.DownloadStatus != "cancelled" || stCancel.DownloadingID != "" || stCancel.DownloadPercent != 0 {
		t.Fatalf("unexpected cancel status: %+v", stCancel)
	}

	// Immediately restart; activeWorkerDone guarantees the old worker exits before the new one begins.
	if _, err := mgr.StartDownload(config.DefaultLocalModelID, false); err != nil {
		t.Fatalf("second StartDownload after cancel failed: %v", err)
	}
	select {
	case <-secondStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("second download never started")
	}
	if gotMax := maxActive.Load(); gotMax != 1 {
		t.Fatalf("expected zero concurrent download overlap (maxActive=1), got %d", gotMax)
	}

	// Also verify DownloadModel returns context.Canceled cleanly when ctx is cancelled.
	mgr.CancelDownload()
	dlCtx, dlCancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer dlCancel()
	if _, err := mgr.DownloadModel(dlCtx, config.DefaultLocalModelID, false); !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		t.Fatalf("expected DownloadModel cancellation error, got %v", err)
	}
}

type callbackReadCloser struct {
	readFn  func([]byte) (int, error)
	closeFn func() error
	once    atomic.Bool
}

func (c *callbackReadCloser) Read(p []byte) (int, error) { return c.readFn(p) }
func (c *callbackReadCloser) Close() error {
	if c.once.CompareAndSwap(false, true) && c.closeFn != nil {
		return c.closeFn()
	}
	return nil
}

func TestLocalLLMManagerExtractArchiveHonorsContextCancel(t *testing.T) {
	// 1. zip cancellation
	zipPath := filepath.Join(t.TempDir(), "rt.zip")
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, err := zw.Create("build/bin/" + llamaServerBinaryName())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(bytes.Repeat([]byte("A"), 256*1024))
	_ = zw.Close()
	_ = zf.Close()

	zipOut := filepath.Join(t.TempDir(), "bin-zip")
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := extractLlamaRuntimeArchiveCtx(canceledCtx, zipPath, "zip", zipOut); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from zip extraction, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(zipOut, llamaServerBinaryName())); !os.IsNotExist(err) {
		t.Fatalf("cancelled zip extraction must not commit %s", llamaServerBinaryName())
	}

	// 2. tar.gz cancellation
	tarPath := filepath.Join(t.TempDir(), "rt.tar.gz")
	tf, err := os.Create(tarPath)
	if err != nil {
		t.Fatal(err)
	}
	gzw := gzip.NewWriter(tf)
	tw := tar.NewWriter(gzw)
	payload := bytes.Repeat([]byte("B"), 256*1024)
	if err := tw.WriteHeader(&tar.Header{
		Name:     "build/bin/" + llamaServerBinaryName(),
		Mode:     0o755,
		Size:     int64(len(payload)),
		Typeflag: tar.TypeReg,
	}); err != nil {
		t.Fatal(err)
	}
	_, _ = tw.Write(payload)
	_ = tw.Close()
	_ = gzw.Close()
	_ = tf.Close()

	tarOut := filepath.Join(t.TempDir(), "bin-tar")
	if err := extractLlamaRuntimeArchiveCtx(canceledCtx, tarPath, "tar.gz", tarOut); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from tar.gz extraction, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(tarOut, llamaServerBinaryName())); !os.IsNotExist(err) {
		t.Fatalf("cancelled tar.gz extraction must not commit %s", llamaServerBinaryName())
	}
}

func TestLocalLLMManagerCancelDownloadIdlePreservesReadyAndErrorState(t *testing.T) {
	mgr := NewLocalLLMManager(t.TempDir(), t.TempDir(), nil, nil)

	// Ready state must be preserved when no download or worker is active.
	mgr.mu.Lock()
	mgr.downloadStatus = "ready"
	mgr.downloadPercent = 100
	mgr.lastErr = ""
	mgr.mu.Unlock()

	st := mgr.CancelDownload()
	if st.DownloadStatus != "ready" || st.DownloadPercent != 100 || st.ErrorText != "" {
		t.Fatalf("CancelDownload must preserve ready state, got %+v", st)
	}

	// Error state must also be preserved when no download or worker is active.
	mgr.mu.Lock()
	mgr.downloadStatus = "error"
	mgr.downloadPercent = 42
	mgr.lastErr = "local_llm_err:network_timeout"
	mgr.mu.Unlock()

	st = mgr.CancelDownload()
	if st.DownloadStatus != "error" || st.DownloadPercent != 42 || st.ErrorText != "local_llm_err:network_timeout" {
		t.Fatalf("CancelDownload must preserve error state, got %+v", st)
	}
}
