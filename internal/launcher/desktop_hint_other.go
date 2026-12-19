//go:build !linux

package launcher

func resolveLinuxDesktopFileHint([]string) string {
	return ""
}
