package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPortalRestoreTokenAtomic0600SymlinkAndSizeCap(t *testing.T) {
	dir := t.TempDir()
	tokPath := filepath.Join(dir, "portal_restore_token")
	if err := SavePortalRestoreToken(tokPath, "tok-abc-123"); err != nil {
		t.Fatalf("SavePortalRestoreToken: %v", err)
	}
	gotTok, err := LoadPortalRestoreToken(tokPath)
	if err != nil || gotTok != "tok-abc-123" {
		t.Fatalf("LoadPortalRestoreToken mismatch: %q err=%v", gotTok, err)
	}

	// Oversized file MUST fail closed on Load.
	bigPath := filepath.Join(dir, "big_token")
	_ = os.WriteFile(bigPath, []byte(strings.Repeat("x", 5000)), 0o600)
	if _, err := LoadPortalRestoreToken(bigPath); !errors.Is(err, ErrInvalidPortalTokenPath) {
		t.Fatalf("oversized restore_token must fail closed, got %v", err)
	}

	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "sym_token")
		_ = os.Symlink(tokPath, link)
		if err := SavePortalRestoreToken(link, "evil"); !errors.Is(err, ErrInvalidPortalTokenPath) {
			t.Fatalf("symlink restore_token save must be rejected, got %v", err)
		}
		if _, err := LoadPortalRestoreToken(link); !errors.Is(err, ErrInvalidPortalTokenPath) {
			t.Fatalf("symlink restore_token load must be rejected, got %v", err)
		}
		if err := RemovePortalRestoreToken(link); !errors.Is(err, ErrInvalidPortalTokenPath) {
			t.Fatalf("symlink restore_token remove must be rejected, got %v", err)
		}
		symDir := filepath.Join(dir, "sym_dir")
		realDir := filepath.Join(dir, "real_dir")
		_ = os.MkdirAll(realDir, 0o700)
		_ = os.Symlink(realDir, symDir)
		if err := RemovePortalRestoreToken(filepath.Join(symDir, "tok")); !errors.Is(err, ErrInvalidPortalTokenPath) {
			t.Fatalf("symlink parent dir restore_token remove must be rejected, got %v", err)
		}
	}

	if err := RemovePortalRestoreToken(""); !errors.Is(err, ErrInvalidPortalTokenPath) {
		t.Fatalf("empty restore_token remove path must be rejected, got %v", err)
	}
	if err := RemovePortalRestoreToken(tokPath); err != nil {
		t.Fatalf("RemovePortalRestoreToken existing file failed: %v", err)
	}
	if err := RemovePortalRestoreToken(tokPath); err != nil {
		t.Fatalf("RemovePortalRestoreToken must be idempotent on missing file, got %v", err)
	}
	if _, err := os.Stat(tokPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected token file removed, stat err=%v", err)
	}
}

func TestDefaultPortalRestoreTokenPath(t *testing.T) {
	xdgDir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", xdgDir)
	got, err := DefaultPortalRestoreTokenPath()
	if err != nil {
		t.Fatalf("DefaultPortalRestoreTokenPath(XDG_STATE_HOME): %v", err)
	}
	want := filepath.Join(xdgDir, "dive-makeup", "portal_screencast_token")
	if got != want {
		t.Fatalf("DefaultPortalRestoreTokenPath = %q, want %q", got, want)
	}

	homeDir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	got, err = DefaultPortalRestoreTokenPath()
	if err != nil {
		t.Fatalf("DefaultPortalRestoreTokenPath(HOME): %v", err)
	}
	want = filepath.Join(homeDir, ".local", "state", "dive-makeup", "portal_screencast_token")
	if got != want {
		t.Fatalf("DefaultPortalRestoreTokenPath fallback = %q, want %q", got, want)
	}
}
