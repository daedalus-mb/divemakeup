//go:build !darwin

package executor

// DetectDarwinLockdownMode reports false on non-macOS platforms.
func DetectDarwinLockdownMode() bool {
	return false
}
