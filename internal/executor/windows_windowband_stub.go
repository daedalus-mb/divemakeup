//go:build !windows || msstore

package executor

func checkWindowsProtectedBandOrDesktop() error {
	return nil
}
