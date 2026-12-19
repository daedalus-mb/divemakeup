//go:build !darwin

package observe

// SyncDarwinSandboxEnv is a no-op on non-Darwin platforms.
func SyncDarwinSandboxEnv() {}
