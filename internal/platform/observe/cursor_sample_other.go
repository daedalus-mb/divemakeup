//go:build !windows

package observe

func samplePlatformSystemCursor() (SystemCursorSample, bool) {
	return SystemCursorSample{}, false
}
