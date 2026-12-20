package config

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const maxPortalRestoreTokenBytes = 4096

// ErrInvalidPortalTokenPath fails closed on symlinked, oversized, or empty XDG portal restore_token paths.
var ErrInvalidPortalTokenPath = errors.New("config: invalid, oversized, or symlinked portal restore_token path")

func checkNoSymlinkPath(path string) error {
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return ErrInvalidPortalTokenPath
	}
	dir := filepath.Dir(path)
	if dfi, err := os.Lstat(dir); err == nil && dfi.Mode()&os.ModeSymlink != 0 {
		return ErrInvalidPortalTokenPath
	}
	return nil
}

// DefaultPortalRestoreTokenPath returns the default XDG state path for the Linux Wayland
// Desktop Portal ScreenCast restore token ($XDG_STATE_HOME/dive-makeup/portal_screencast_token
// or ~/.local/state/dive-makeup/portal_screencast_token).
func DefaultPortalRestoreTokenPath() (string, error) {
	if stateHome := strings.TrimSpace(os.Getenv("XDG_STATE_HOME")); stateHome != "" {
		return filepath.Join(stateHome, "dive-makeup", "portal_screencast_token"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(home) == "" {
		return "", ErrInvalidPortalTokenPath
	}
	return filepath.Join(home, ".local", "state", "dive-makeup", "portal_screencast_token"), nil
}

// RemovePortalRestoreToken deletes a persisted XDG Portal restore_token while rejecting symlink
// targets or symlink parent directories. Returns nil when the file does not exist.
func RemovePortalRestoreToken(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return ErrInvalidPortalTokenPath
	}
	if err := checkNoSymlinkPath(path); err != nil {
		return err
	}
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// SavePortalRestoreToken atomically persists a Linux XDG Portal restore_token with 0600 permissions
// inside internal/config (keeping internal/platform/observe 100% read-only; Pi P1-1 & P1-3).
func SavePortalRestoreToken(path, token string) error {
	path = strings.TrimSpace(path)
	token = strings.TrimSpace(token)
	if path == "" || token == "" || len(token) > maxPortalRestoreTokenBytes {
		return ErrInvalidPortalTokenPath
	}
	if err := checkNoSymlinkPath(path); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := checkNoSymlinkPath(path); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".portal-token-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if _, err := tmp.WriteString(token); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return err
	}
	if df, err := os.Open(dir); err == nil {
		_ = df.Sync()
		_ = df.Close()
	}
	return nil
}

// LoadPortalRestoreToken reads a bounded (<=4096B) XDG Portal restore_token while rejecting symlinks.
func LoadPortalRestoreToken(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", ErrInvalidPortalTokenPath
	}
	if err := checkNoSymlinkPath(path); err != nil {
		return "", err
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return "", ErrInvalidPortalTokenPath
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxPortalRestoreTokenBytes+1))
	if err != nil {
		return "", err
	}
	if len(raw) > maxPortalRestoreTokenBytes {
		return "", ErrInvalidPortalTokenPath
	}
	return strings.TrimSpace(string(raw)), nil
}
