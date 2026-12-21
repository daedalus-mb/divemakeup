//go:build !mas && !msstore

package launcher

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/web-casa/divemakeup/internal/config"
)

type testTarEntry struct {
	Name     string
	Typeflag byte
	Body     []byte
	Linkname string
	Mode     int64
}

func makeTarBz2(t *testing.T, entries []testTarEntry) []byte {
	t.Helper()
	var tarBuf bytes.Buffer
	tw := tar.NewWriter(&tarBuf)
	for _, e := range entries {
		mode := e.Mode
		if mode == 0 {
			if e.Typeflag == tar.TypeDir {
				mode = 0o755
			} else {
				mode = 0o644
			}
		}
		tf := e.Typeflag
		if tf == 0 {
			tf = tar.TypeReg
		}
		hdr := &tar.Header{
			Name:     e.Name,
			Typeflag: tf,
			Mode:     mode,
			Size:     int64(len(e.Body)),
			Linkname: e.Linkname,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("WriteHeader(%s): %v", e.Name, err)
		}
		if len(e.Body) > 0 && tf == tar.TypeReg {
			if _, err := tw.Write(e.Body); err != nil {
				t.Fatalf("Write(%s): %v", e.Name, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar Close: %v", err)
	}

	if bz2Bin, err := exec.LookPath("bzip2"); err == nil {
		cmd := exec.Command(bz2Bin, "-c")
		cmd.Stdin = bytes.NewReader(tarBuf.Bytes())
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("bzip2 -c failed: %v", err)
		}
		return out
	}
	if pyBin, err := exec.LookPath("python3"); err == nil {
		cmd := exec.Command(pyBin, "-c", "import bz2, sys; sys.stdout.buffer.write(bz2.compress(sys.stdin.buffer.read()))")
		cmd.Stdin = bytes.NewReader(tarBuf.Bytes())
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("python3 bz2 compress failed: %v", err)
		}
		return out
	}
	t.Skip("neither bzip2 nor python3 available to build .tar.bz2 test fixture")
	return nil
}

func TestExtractTarBz2BoundedSecurity(t *testing.T) {
	// Valid extraction with nested directory and executable bit.
	valid := makeTarBz2(t, []testTarEntry{
		{Name: "pkg/", Typeflag: tar.TypeDir},
		{Name: "pkg/bin/sherpa-onnx-offline", Body: []byte("#!/bin/sh\n"), Mode: 0o755},
		{Name: "pkg/lib/libsherpa.so", Body: []byte("so-bytes"), Mode: 0o644},
	})
	dest := t.TempDir()
	if err := extractTarBz2Bounded(bytes.NewReader(valid), dest, 1<<20, 16); err != nil {
		t.Fatalf("valid extract failed: %v", err)
	}
	binPath := filepath.Join(dest, "pkg", "bin", "sherpa-onnx-offline")
	fi, err := os.Stat(binPath)
	if err != nil || fi.Size() == 0 {
		t.Fatalf("expected extracted binary at %s: err=%v", binPath, err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm()&0o100 == 0 {
		t.Fatalf("expected executable bit preserved, got %v", fi.Mode().Perm())
	}

	cases := []struct {
		name      string
		entries   []testTarEntry
		maxBytes  int64
		maxEnt    int
		wantError error
	}{
		{
			name:      "symlink rejected",
			entries:   []testTarEntry{{Name: "evil", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}},
			maxBytes:  1 << 20,
			maxEnt:    16,
			wantError: errLocalSTTSymlinkBlocked,
		},
		{
			name:      "hardlink rejected",
			entries:   []testTarEntry{{Name: "hard", Typeflag: tar.TypeLink, Linkname: "target"}},
			maxBytes:  1 << 20,
			maxEnt:    16,
			wantError: errLocalSTTSymlinkBlocked,
		},
		{
			name:      "posix traversal rejected",
			entries:   []testTarEntry{{Name: "pkg/../../escape.txt", Body: []byte("x")}},
			maxBytes:  1 << 20,
			maxEnt:    16,
			wantError: errLocalSTTArchiveInvalid,
		},
		{
			name:      "backslash traversal rejected",
			entries:   []testTarEntry{{Name: `pkg\..\..\escape.txt`, Body: []byte("x")}},
			maxBytes:  1 << 20,
			maxEnt:    16,
			wantError: errLocalSTTArchiveInvalid,
		},
		{
			name:      "absolute path rejected",
			entries:   []testTarEntry{{Name: "/tmp/escape.txt", Body: []byte("x")}},
			maxBytes:  1 << 20,
			maxEnt:    16,
			wantError: errLocalSTTArchiveInvalid,
		},
		{
			name:      "windows reserved CON rejected",
			entries:   []testTarEntry{{Name: "pkg/CON", Body: []byte("x")}},
			maxBytes:  1 << 20,
			maxEnt:    16,
			wantError: errLocalSTTArchiveInvalid,
		},
		{
			name:      "windows reserved nul.txt rejected",
			entries:   []testTarEntry{{Name: "pkg/nul.txt", Body: []byte("x")}},
			maxBytes:  1 << 20,
			maxEnt:    16,
			wantError: errLocalSTTArchiveInvalid,
		},
		{
			name:      "windows reserved LPT1.onnx rejected",
			entries:   []testTarEntry{{Name: "LPT1.onnx", Body: []byte("x")}},
			maxBytes:  1 << 20,
			maxEnt:    16,
			wantError: errLocalSTTArchiveInvalid,
		},
		{
			name:      "trailing dot segment rejected",
			entries:   []testTarEntry{{Name: "pkg/model.", Body: []byte("x")}},
			maxBytes:  1 << 20,
			maxEnt:    16,
			wantError: errLocalSTTArchiveInvalid,
		},
		{
			name:      "trailing space segment rejected",
			entries:   []testTarEntry{{Name: "pkg/model ", Body: []byte("x")}},
			maxBytes:  1 << 20,
			maxEnt:    16,
			wantError: errLocalSTTArchiveInvalid,
		},
		{
			name:      "ntfs alternate stream colon rejected",
			entries:   []testTarEntry{{Name: "pkg/model:ads", Body: []byte("x")}},
			maxBytes:  1 << 20,
			maxEnt:    16,
			wantError: errLocalSTTArchiveInvalid,
		},
		{
			name:      "byte bomb limit rejected",
			entries:   []testTarEntry{{Name: "big.bin", Body: bytes.Repeat([]byte("A"), 2048)}},
			maxBytes:  1024,
			maxEnt:    16,
			wantError: errLocalSTTBombLimit,
		},
		{
			name: "entry count bomb limit rejected",
			entries: []testTarEntry{
				{Name: "a", Body: []byte("1")},
				{Name: "b", Body: []byte("2")},
				{Name: "c", Body: []byte("3")},
			},
			maxBytes:  1 << 20,
			maxEnt:    2,
			wantError: errLocalSTTBombLimit,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := makeTarBz2(t, tc.entries)
			err := extractTarBz2Bounded(bytes.NewReader(raw), t.TempDir(), tc.maxBytes, tc.maxEnt)
			if !errors.Is(err, tc.wantError) {
				t.Fatalf("expected error %v, got %v", tc.wantError, err)
			}
		})
	}
}

func makeMultipartWAV(t *testing.T, fieldName, fileName string, data []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile(fieldName, fileName)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := fw.Write(data); err != nil {
		t.Fatalf("Write wav: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("multipart Close: %v", err)
	}
	return &buf, mw.FormDataContentType()
}

func TestLocalSTTLoopbackAuthOriginHostWAVAndRunner(t *testing.T) {
	cacheDir := t.TempDir()
	mgr := NewLocalSTTManager(cacheDir, nil, nil)
	defer func() { _ = mgr.Close(context.Background()) }()

	rtSpec, ok := config.LookupLocalSTTRuntime(runtime.GOOS, runtime.GOARCH)
	if !ok {
		t.Skipf("no pinned runtime for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	rtDir := filepath.Join(mgr.runtimeBaseDir(), "sherpa-test", "bin")
	if err := os.MkdirAll(rtDir, 0o700); err != nil {
		t.Fatalf("mkdir rtDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(rtDir, rtSpec.BinaryName), []byte("stub"), 0o700); err != nil {
		t.Fatalf("write stub rt: %v", err)
	}
	modelDir := filepath.Join(mgr.modelBaseDir(config.DefaultLocalSTTModelID), "sensevoice-test")
	if err := os.MkdirAll(modelDir, 0o700); err != nil {
		t.Fatalf("mkdir modelDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(modelDir, "model.int8.onnx"), []byte("model"), 0o600); err != nil {
		t.Fatalf("write stub model: %v", err)
	}
	if err := os.WriteFile(filepath.Join(modelDir, "tokens.txt"), []byte("tok"), 0o600); err != nil {
		t.Fatalf("write stub tokens: %v", err)
	}

	var capturedReq localSTTRunRequest
	var wavExistedDuringRun bool
	mgr.runner = func(_ context.Context, req localSTTRunRequest) (string, error) {
		capturedReq = req
		if fi, err := os.Stat(req.WAVPath); err == nil && fi.Mode().IsRegular() {
			wavExistedDuringRun = true
		}
		return "你好世界", nil
	}

	st, err := mgr.Start(context.Background(), config.DefaultLocalSTTModelID)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if !st.Supported || !st.RuntimeInstalled || !st.ModelInstalled || !st.Running {
		t.Fatalf("unexpected status after Start: %+v", st)
	}
	if !strings.HasPrefix(st.LoopbackBaseURL, "http://127.0.0.1:") || !strings.HasSuffix(st.LoopbackBaseURL, "/v1") {
		t.Fatalf("unexpected loopback URL: %q", st.LoopbackBaseURL)
	}
	if len(st.BearerToken) != 64 {
		t.Fatalf("expected 64-hex 256-bit bearer token, got length %d", len(st.BearerToken))
	}

	endpoint := st.LoopbackBaseURL + "/audio/transcriptions"
	validWAV := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), bytes.Repeat([]byte{0}, 32)...)

	doReq := func(token, hostOverride, origin, secFetchSite string, payload []byte) *http.Response {
		t.Helper()
		body, ctype := makeMultipartWAV(t, "file", "a.wav", payload)
		req, err := http.NewRequest(http.MethodPost, endpoint, body)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Content-Type", ctype)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if hostOverride != "" {
			req.Host = hostOverride
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if secFetchSite != "" {
			req.Header.Set("Sec-Fetch-Site", secFetchSite)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Do: %v", err)
		}
		return resp
	}

	// 1. Missing bearer token -> 401
	r := doReq("", "", "", "", validWAV)
	_ = r.Body.Close()
	if r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", r.StatusCode)
	}

	// 2. Wrong bearer token -> 401
	r = doReq(strings.Repeat("0", 64), "", "", "", validWAV)
	_ = r.Body.Close()
	if r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong token, got %d", r.StatusCode)
	}

	// 3. DNS rebinding Host mismatch -> 403
	r = doReq(st.BearerToken, "evil.example:80", "", "", validWAV)
	_ = r.Body.Close()
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for bad Host header, got %d", r.StatusCode)
	}

	// 4. Origin header -> 403
	r = doReq(st.BearerToken, "", "https://evil.example", "", validWAV)
	_ = r.Body.Close()
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for Origin header, got %d", r.StatusCode)
	}

	// 5. Sec-Fetch-Site header -> 403
	r = doReq(st.BearerToken, "", "", "cross-site", validWAV)
	_ = r.Body.Close()
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for Sec-Fetch-Site header, got %d", r.StatusCode)
	}

	// 6. Invalid WAV magic -> 400
	r = doReq(st.BearerToken, "", "", "", []byte("NOT_A_WAV_FILE_AT_ALL"))
	_ = r.Body.Close()
	if r.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid WAV, got %d", r.StatusCode)
	}

	// 7. Valid request -> 200 JSON {"text":"你好世界"} & temp WAV removed afterward
	r = doReq(st.BearerToken, "", "", "", validWAV)
	raw, _ := io.ReadAll(r.Body)
	_ = r.Body.Close()
	if r.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for valid request, got %d: %s", r.StatusCode, string(raw))
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("invalid response JSON %q: %v", string(raw), err)
	}
	if out.Text != "你好世界" {
		t.Fatalf("unexpected transcript: %q", out.Text)
	}
	if !wavExistedDuringRun {
		t.Fatal("expected temp WAV file to exist during runner invocation")
	}
	if _, err := os.Stat(capturedReq.WAVPath); !os.IsNotExist(err) {
		t.Fatalf("expected temp WAV file %q to be deleted after request", capturedReq.WAVPath)
	}
	if !strings.HasSuffix(capturedReq.ModelFile, "model.int8.onnx") || !strings.HasSuffix(capturedReq.TokensFile, "tokens.txt") {
		t.Fatalf("unexpected model/tokens passed to runner: %+v", capturedReq)
	}

	// 8. Stop clears token and stops server.
	if err := mgr.Stop(context.Background()); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	stopped := mgr.StatusPayload()
	if stopped.Running || stopped.BearerToken != "" || stopped.LoopbackBaseURL != "" {
		t.Fatalf("expected clean stopped status, got %+v", stopped)
	}
}

func TestParseSherpaOfflineTextAndRuntimeEnv(t *testing.T) {
	txt, err := parseSherpaOfflineText([]byte("{\"text\": \"hello\"}"))
	if err != nil || txt != "hello" {
		t.Fatalf("direct parse failed: %q err=%v", txt, err)
	}
	noisy := "loading model...\n----\n{\"text\":\"中文测试\",\"emotion\":\"<|NEUTRAL|>\"}\n"
	txt, err = parseSherpaOfflineText([]byte(noisy))
	if err != nil || txt != "中文测试" {
		t.Fatalf("multiline parse failed: %q err=%v", txt, err)
	}
	if _, err := parseSherpaOfflineText([]byte("no json here")); !errors.Is(err, errLocalSTTBadOutput) {
		t.Fatalf("expected errLocalSTTBadOutput, got %v", err)
	}

	root := t.TempDir()
	binDir := filepath.Join(root, "pkg", "bin")
	libDir := filepath.Join(root, "pkg", "lib")
	_ = os.MkdirAll(binDir, 0o700)
	_ = os.MkdirAll(libDir, 0o700)
	rtBin := filepath.Join(binDir, "sherpa-onnx-offline")

	baseEnv := []string{
		"PATH=/usr/bin",
		"HOME=/home/test",
		"LANG=en_US.UTF-8",
		"OPENAI_API_KEY=secret",
		"ANTHROPIC_TOKEN=tok",
		"MY_SECRET=topsecret",
		"FOO=bar",
	}
	linuxEnv := localSTTRuntimeEnv(baseEnv, "linux", rtBin, root)
	if !envHasValueContaining(linuxEnv, "LD_LIBRARY_PATH=", libDir) {
		t.Fatalf("expected LD_LIBRARY_PATH to contain %s, got %v", libDir, linuxEnv)
	}
	for _, forbidden := range []string{"OPENAI_API_KEY=", "ANTHROPIC_TOKEN=", "MY_SECRET=", "FOO="} {
		for _, kv := range linuxEnv {
			if strings.HasPrefix(kv, forbidden) {
				t.Fatalf("SECURITY FAILURE: forbidden env var %q leaked into STT runtime env: %v", kv, linuxEnv)
			}
		}
	}
	if !envHasValueContaining(linuxEnv, "PATH=", "/usr/bin") || !envHasValueContaining(linuxEnv, "HOME=", "/home/test") || !envHasValueContaining(linuxEnv, "LANG=", "en_US.UTF-8") {
		t.Fatalf("expected safe OS env keys preserved, got %v", linuxEnv)
	}
	emptyDirEnv := localSTTRuntimeEnv(baseEnv, "linux", filepath.Join(t.TempDir(), "none", "bin"), t.TempDir())
	for _, kv := range emptyDirEnv {
		if strings.HasPrefix(kv, "OPENAI_API_KEY=") || strings.HasPrefix(kv, "FOO=") {
			t.Fatalf("SECURITY FAILURE: secret leaked when libDirs empty: %v", emptyDirEnv)
		}
	}
	macEnv := localSTTRuntimeEnv(baseEnv, "darwin", rtBin, root)
	if !envHasValueContaining(macEnv, "DYLD_LIBRARY_PATH=", libDir) {
		t.Fatalf("expected DYLD_LIBRARY_PATH to contain %s, got %v", libDir, macEnv)
	}
	winEnv := localSTTRuntimeEnv([]string{"Path=C:\\Windows", "OPENAI_API_KEY=secret"}, "windows", rtBin, root)
	if !envHasValueContaining(winEnv, "PATH=", libDir) || !envHasValueContaining(winEnv, "PATH=", binDir) || !envHasValueContaining(winEnv, "PATH=", "C:\\Windows") {
		t.Fatalf("expected Windows PATH to prepend lib+bin dirs, got %v", winEnv)
	}
	for _, kv := range winEnv {
		if strings.HasPrefix(kv, "OPENAI_API_KEY=") {
			t.Fatalf("SECURITY FAILURE: secret leaked on Windows env: %v", winEnv)
		}
	}

	// Empty cacheDir fails closed without falling back to os.TempDir().
	emptyMgr := &LocalSTTManager{goos: runtime.GOOS, goarch: runtime.GOARCH}
	if err := emptyMgr.prepareCacheDir(); !errors.Is(err, errLocalSTTDiskIO) {
		t.Fatalf("expected empty cacheDir prepareCacheDir to fail closed, got %v", err)
	}

	// Intermediate symlink directory in archive root must be rejected.
	if runtime.GOOS != "windows" {
		symRoot := t.TempDir()
		realBinDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(realBinDir, "sherpa-onnx-offline"), []byte("x"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(realBinDir, filepath.Join(symRoot, "bin")); err != nil {
			t.Fatal(err)
		}
		if _, err := findFileWithinArchiveRoot(symRoot, "bin/sherpa-onnx-offline"); err == nil {
			t.Fatal("expected symlinked intermediate 'bin' directory to be rejected")
		}
	}
}

func TestLocalSTTStopCancelsInflightRunner(t *testing.T) {
	cacheDir := t.TempDir()
	mgr := NewLocalSTTManager(cacheDir, nil, nil)
	defer func() { _ = mgr.Close(context.Background()) }()

	rtSpec, ok := config.LookupLocalSTTRuntime(runtime.GOOS, runtime.GOARCH)
	if !ok {
		t.Skipf("no pinned runtime for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	rtDir := filepath.Join(mgr.runtimeBaseDir(), "sherpa-test", "bin")
	if err := os.MkdirAll(rtDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rtDir, rtSpec.BinaryName), []byte("stub"), 0o700); err != nil {
		t.Fatal(err)
	}
	modelDir := filepath.Join(mgr.modelBaseDir(config.DefaultLocalSTTModelID), "sensevoice-test")
	if err := os.MkdirAll(modelDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modelDir, "model.int8.onnx"), []byte("m"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modelDir, "tokens.txt"), []byte("t"), 0o600); err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{})
	canceled := make(chan struct{})
	mgr.runner = func(ctx context.Context, _ localSTTRunRequest) (string, error) {
		close(started)
		<-ctx.Done()
		close(canceled)
		return "", ctx.Err()
	}

	st, err := mgr.Start(context.Background(), config.DefaultLocalSTTModelID)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	validWAV := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), bytes.Repeat([]byte{0}, 32)...)
	body, ctype := makeMultipartWAV(t, "file", "a.wav", validWAV)
	req, err := http.NewRequest(http.MethodPost, st.LoopbackBaseURL+"/audio/transcriptions", body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", ctype)
	req.Header.Set("Authorization", "Bearer "+st.BearerToken)
	done := make(chan struct{})
	go func() {
		defer close(done)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
	}()
	<-started
	if err := mgr.Stop(context.Background()); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	<-canceled
	<-done
}

func envHasValueContaining(env []string, prefix, substr string) bool {
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) && strings.Contains(kv[len(prefix):], substr) {
			return true
		}
	}
	return false
}
