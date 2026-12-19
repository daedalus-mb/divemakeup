//go:build linux

package launcher

import (
	"os"
	"path/filepath"
	"testing"
)

func TestV054ResolveLinuxDesktopFileHint(t *testing.T) {
	tmp := t.TempDir()
	appsDir := filepath.Join(tmp, "applications")
	if err := os.MkdirAll(appsDir, 0o755); err != nil {
		t.Fatalf("mkdir applications: %v", err)
	}
	want := filepath.Join(appsDir, "com.webcasa.divemakeup.desktop")
	if err := os.WriteFile(want, []byte("[Desktop Entry]\nName=Dive Makeup\n"), 0o644); err != nil {
		t.Fatalf("write desktop file: %v", err)
	}

	t.Setenv("XDG_DATA_HOME", tmp)
	t.Setenv("XDG_DATA_DIRS", "")

	// 1. Resolves reverse-DNS desktop entry when no hint is present in env.
	if got := resolveLinuxDesktopFileHint([]string{"PATH=/usr/bin"}); got != want {
		t.Fatalf("resolveLinuxDesktopFileHint = %q, want %q", got, want)
	}
	// 2. Respects existing GIO_LAUNCHED_DESKTOP_FILE or BAMF_DESKTOP_FILE_HINT without overriding.
	if got := resolveLinuxDesktopFileHint([]string{"GIO_LAUNCHED_DESKTOP_FILE=/custom.desktop"}); got != "" {
		t.Fatalf("expected empty override when GIO_LAUNCHED_DESKTOP_FILE is set, got %q", got)
	}
	if got := resolveLinuxDesktopFileHint([]string{"BAMF_DESKTOP_FILE_HINT=/custom.desktop"}); got != "" {
		t.Fatalf("expected empty override when BAMF_DESKTOP_FILE_HINT is set, got %q", got)
	}
}
