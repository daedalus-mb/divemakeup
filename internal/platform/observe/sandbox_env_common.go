package observe

import "strings"

// syncDarwinSandboxEnvWith applies macOS App Sandbox container environment variables
// (APP_SANDBOX_CONTAINER_ID, HOME, TMPDIR) from a C-environ reader into a Go env writer.
// Returns true when an active App Sandbox container was detected and synchronized.
func syncDarwinSandboxEnvWith(getenv func(string) (string, bool), setenv func(string, string) error) bool {
	if getenv == nil || setenv == nil {
		return false
	}
	containerID, ok := getenv("APP_SANDBOX_CONTAINER_ID")
	if !ok || strings.TrimSpace(containerID) == "" {
		return false
	}
	_ = setenv("APP_SANDBOX_CONTAINER_ID", containerID)
	if home, ok := getenv("HOME"); ok && strings.TrimSpace(home) != "" {
		_ = setenv("HOME", home)
	}
	if tmpdir, ok := getenv("TMPDIR"); ok && strings.TrimSpace(tmpdir) != "" {
		_ = setenv("TMPDIR", tmpdir)
	}
	return true
}
