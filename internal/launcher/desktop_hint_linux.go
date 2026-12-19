//go:build linux

package launcher

import (
	"os"
	"path/filepath"
	"strings"
)

// resolveLinuxDesktopFileHint finds Dive Makeup's installed reverse-DNS .desktop file on Linux so
// Wayland xdg-desktop-portal GlobalShortcuts receives a valid application ID (com.webcasa.divemakeup)
// even when dive-launcher is invoked from a terminal (Issue #7).
func resolveLinuxDesktopFileHint(env []string) string {
	for _, entry := range env {
		if strings.HasPrefix(entry, "GIO_LAUNCHED_DESKTOP_FILE=") && strings.TrimSpace(strings.TrimPrefix(entry, "GIO_LAUNCHED_DESKTOP_FILE=")) != "" {
			return ""
		}
		if strings.HasPrefix(entry, "BAMF_DESKTOP_FILE_HINT=") && strings.TrimSpace(strings.TrimPrefix(entry, "BAMF_DESKTOP_FILE_HINT=")) != "" {
			return ""
		}
	}
	var dirs []string
	if xdgDataHome := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdgDataHome != "" {
		dirs = append(dirs, filepath.Join(xdgDataHome, "applications"))
	} else if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		dirs = append(dirs, filepath.Join(home, ".local", "share", "applications"))
	}
	if xdgDataDirs := strings.TrimSpace(os.Getenv("XDG_DATA_DIRS")); xdgDataDirs != "" {
		for _, d := range strings.Split(xdgDataDirs, ":") {
			if d = strings.TrimSpace(d); d != "" {
				dirs = append(dirs, filepath.Join(d, "applications"))
			}
		}
	}
	dirs = append(dirs, "/usr/local/share/applications", "/usr/share/applications")

	candidates := []string{"com.webcasa.divemakeup.desktop", "divemakeup.desktop"}
	for _, name := range candidates {
		for _, dir := range dirs {
			p := filepath.Join(dir, name)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	return ""
}
