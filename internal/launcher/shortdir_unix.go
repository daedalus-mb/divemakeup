//go:build !windows

package launcher

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/web-casa/divemakeup/internal/ipc"
)

func createShortRuntimeDir() (string, error) {
	if strings.TrimSpace(os.Getenv("APP_SANDBOX_CONTAINER_ID")) != "" {
		// Inside macOS App Sandbox (MAS-01), stay strictly inside the sandbox container's
		// temp directory with a compact prefix and NEVER fall back to /tmp (which fails with EPERM).
		rtDir, err := os.MkdirTemp("", "d-")
		if err != nil {
			return "", fmt.Errorf("launcher: create sandbox short runtime dir: %w", err)
		}
		if err := ipc.ValidateSocketPath(filepath.Join(rtDir, "b.sock")); err != nil {
			_ = os.RemoveAll(rtDir)
			return "", fmt.Errorf("launcher: sandbox runtime socket path exceeds limit: %w", err)
		}
		return rtDir, nil
	}
	rtDir, err := os.MkdirTemp("", "dv-")
	if err != nil {
		return "", fmt.Errorf("launcher: create short runtime dir: %w", err)
	}
	if ipc.ValidateSocketPath(filepath.Join(rtDir, "b.sock")) == nil {
		return rtDir, nil
	}
	_ = os.RemoveAll(rtDir)
	rtDir, err = os.MkdirTemp("/tmp", "dv-")
	if err != nil {
		return "", fmt.Errorf("launcher: create fallback /tmp runtime dir: %w", err)
	}
	return rtDir, nil
}
