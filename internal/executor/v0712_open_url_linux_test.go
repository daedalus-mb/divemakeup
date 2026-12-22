//go:build linux

package executor

import (
	"os"
	"path/filepath"
	"testing"
)

func TestV0712ResolveTrustedLinuxBrowserPath(t *testing.T) {
	tmp := t.TempDir()
	trustedDir := filepath.Join(tmp, "usr", "bin")
	trustedLibDir := filepath.Join(tmp, "usr", "lib", "brave")
	untrustedDir := filepath.Join(tmp, "tmp", "evil")
	if err := os.MkdirAll(trustedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(trustedLibDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(untrustedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	trustedPrefix := filepath.Join(tmp, "usr") + string(filepath.Separator)

	// Valid executable inside trusted directory returns canonical resolved path.
	chromeBin := filepath.Join(trustedDir, "google-chrome")
	if err := os.WriteFile(chromeBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := resolveTrustedLinuxBrowserPath("google-chrome", []string{trustedDir}, []string{trustedPrefix})
	if err != nil || got != chromeBin {
		t.Fatalf("trusted chrome = (%q, %v), want (%q, nil)", got, err, chromeBin)
	}

	// Symlink staying inside trusted prefix returns the canonical resolved target path (not candPath).
	realBrave := filepath.Join(trustedLibDir, "brave-bin")
	if err := os.WriteFile(realBrave, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	symBrave := filepath.Join(trustedDir, "brave-browser")
	if err := os.Symlink(realBrave, symBrave); err != nil {
		t.Fatal(err)
	}
	gotBrave, err := resolveTrustedLinuxBrowserPath("brave-browser", []string{trustedDir}, []string{trustedPrefix})
	if err != nil || gotBrave != realBrave {
		t.Fatalf("trusted symlink brave = (%q, %v), want canonical target (%q, nil)", gotBrave, err, realBrave)
	}

	// Symlink escaping trusted prefix to untrusted dir MUST be rejected.
	evilBin := filepath.Join(untrustedDir, "firefox")
	if err := os.WriteFile(evilBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(evilBin, filepath.Join(trustedDir, "firefox")); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveTrustedLinuxBrowserPath("firefox", []string{trustedDir}, []string{trustedPrefix}); err == nil {
		t.Fatal("symlink escaping trusted prefix must be rejected")
	}

	// Non-executable file inside trusted directory MUST be rejected.
	nonExec := filepath.Join(trustedDir, "chromium")
	if err := os.WriteFile(nonExec, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveTrustedLinuxBrowserPath("chromium", []string{trustedDir}, []string{trustedPrefix}); err == nil {
		t.Fatal("non-executable browser binary must be rejected")
	}

	// World-writable target binary inside trusted directory MUST be rejected.
	wwBin := filepath.Join(trustedDir, "opera")
	if err := os.WriteFile(wwBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(wwBin, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveTrustedLinuxBrowserPath("opera", []string{trustedDir}, []string{trustedPrefix}); err == nil {
		t.Fatal("world-writable browser binary must be rejected")
	}

	// World-writable parent directory inside trusted prefix MUST be rejected.
	wwParent := filepath.Join(tmp, "usr", "wwbin")
	if err := os.MkdirAll(wwParent, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(wwParent, 0o777); err != nil {
		t.Fatal(err)
	}
	vivaldiBin := filepath.Join(wwParent, "vivaldi")
	if err := os.WriteFile(vivaldiBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveTrustedLinuxBrowserPath("vivaldi", []string{wwParent}, []string{trustedPrefix}); err == nil {
		t.Fatal("browser binary inside world-writable parent dir must be rejected")
	}
}
