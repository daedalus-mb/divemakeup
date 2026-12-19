package launcher

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/web-casa/divemakeup/internal/buildflags"
	"github.com/web-casa/divemakeup/internal/config"
)

func TestLocalLLMStoreExternalBinaryDownloadPolicy(t *testing.T) {
	if code := classifyLocalLLMError(errLocalStoreExternalBinaryDisabled); code != "local_llm_err:store_external_binary_disabled" {
		t.Fatalf("unexpected closed error code: %q", code)
	}

	if !buildflags.DisableExternalRuntimeDownload {
		return
	}

	mgr := NewLocalLLMManager(t.TempDir(), t.TempDir(), nil, nil)
	defer func() { _ = mgr.Close(context.Background()) }()

	models := config.CuratedLocalModels()
	if len(models) == 0 {
		t.Fatal("expected curated local models")
	}
	_, err := mgr.StartDownload(models[0].ID, false)
	if err == nil || err.Error() != "local_llm_err:store_external_binary_disabled" {
		t.Fatalf("expected local_llm_err:store_external_binary_disabled on store build without bundled runtime, got %v", err)
	}
}

func TestShortRuntimeDirInDarwinSandboxNeverFallsBackToTmp(t *testing.T) {
	if runtime.GOOS == "windows" {
		return
	}
	t.Setenv("APP_SANDBOX_CONTAINER_ID", "com.webcasa.divemakeup")
	shortTmp := t.TempDir()
	t.Setenv("TMPDIR", shortTmp)

	dir, err := createShortRuntimeDir()
	if err != nil {
		t.Fatalf("createShortRuntimeDir in short sandbox TMPDIR failed: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if !strings.HasPrefix(filepath.Base(dir), "d-") {
		t.Fatalf("expected compact d- prefix inside App Sandbox, got %q", dir)
	}
	if !strings.HasPrefix(dir, shortTmp) {
		t.Fatalf("expected sandbox runtime dir inside container TMPDIR %q, got %q", shortTmp, dir)
	}

	// Oversized container TMPDIR MUST fail cleanly instead of silently escaping to /tmp.
	deep := filepath.Join(shortTmp, strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 20))
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	t.Setenv("TMPDIR", deep)
	if escaped, err := createShortRuntimeDir(); err == nil {
		_ = os.RemoveAll(escaped)
		t.Fatalf("expected oversized sandbox TMPDIR to fail closed instead of falling back to /tmp, got %q", escaped)
	}
}
