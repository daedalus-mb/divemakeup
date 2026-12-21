package observe

import (
	"strings"

	"github.com/web-casa/divemakeup/internal/domain"
)

// SystemCursorSample carries a read-only snapshot of the OS physical pointer position,
// standard cursor shape classification, and high-band/fullscreen yield state (v0.7.8 Option 2B).
type SystemCursorSample struct {
	Position      domain.Point
	Visible       bool
	Shape         string // "arrow", "ibeam", "hand", "crosshair", "resize_ew", "resize_ns"
	YieldToNative bool   // true on busy/wait cursors, custom app cursors, taskbar/menus/IME, or fullscreen apps
}

// SampleSystemCursor returns a read-only snapshot of the OS physical cursor when supported.
func (o *Observer) SampleSystemCursor() (SystemCursorSample, bool) {
	if o == nil {
		return SystemCursorSample{}, false
	}
	return samplePlatformSystemCursor()
}

type systemCursorHandles struct {
	arrow       uintptr
	ibeam       uintptr
	wait        uintptr
	cross       uintptr
	sizeWE      uintptr
	sizeNS      uintptr
	hand        uintptr
	appStarting uintptr
}

// classifySystemCursorShape classifies a live OS cursor handle against standard system handles.
// Hidden cursors, wait/busy cursors, and unknown custom app cursors yield back to native rendering.
func classifySystemCursorShape(hCursor uintptr, visible bool, std systemCursorHandles) (shape string, yield bool) {
	if !visible || hCursor == 0 {
		return "arrow", true
	}
	switch hCursor {
	case std.arrow:
		return "arrow", false
	case std.ibeam:
		return "ibeam", false
	case std.hand:
		return "hand", false
	case std.cross:
		return "crosshair", false
	case std.sizeWE:
		return "resize_ew", false
	case std.sizeNS:
		return "resize_ns", false
	case std.wait, std.appStarting:
		return "arrow", true
	default:
		// Unrecognized custom application cursor (e.g. Photoshop brush or game reticle).
		return "arrow", true
	}
}

// isHighBandWindowsClass reports whether className belongs to a high-band Windows shell,
// native popup menu, or IME candidate/input overlay where the native OS cursor should take precedence.
func isHighBandWindowsClass(className string) bool {
	cls := strings.ToLower(strings.TrimSpace(className))
	if cls == "" {
		return false
	}
	switch cls {
	case "shell_traywnd",
		"shell_secondarytraywnd",
		"#32768",
		"xamlexplorerhostislandwindow",
		"windows.ui.core.corewindow",
		"notifyiconoverflowwindow",
		"tasklistthumbnailwnd",
		"multitaskingviewframe",
		"ime",
		"msctfime ui",
		"candidatewindow":
		return true
	}
	if strings.HasPrefix(cls, "microsoft.ime.") || strings.HasPrefix(cls, "windows.ui.input.") {
		return true
	}
	if strings.Contains(cls, "inputexperience") || strings.Contains(cls, "imecand") || strings.Contains(cls, "sogou_ime") || strings.Contains(cls, "chscand") {
		return true
	}
	if strings.Contains(cls, "candidate") && (strings.Contains(cls, "ime") || strings.Contains(cls, "input")) {
		return true
	}
	return false
}

func isDesktopShellClass(className string) bool {
	switch strings.ToLower(strings.TrimSpace(className)) {
	case "progman", "workerw", "shell_traywnd", "shell_secondarytraywnd":
		return true
	default:
		return false
	}
}

// isFullscreenCoveringMonitor reports whether a non-desktop foreground window covers the entire
// monitor bounds (e.g. borderless/exclusive fullscreen game or video playback).
func isFullscreenCoveringMonitor(winLeft, winTop, winRight, winBottom, monLeft, monTop, monRight, monBottom int32, className string) bool {
	if isDesktopShellClass(className) {
		return false
	}
	if monRight <= monLeft || monBottom <= monTop {
		return false
	}
	if winRight <= winLeft || winBottom <= winTop {
		return false
	}
	return winLeft <= monLeft && winTop <= monTop && winRight >= monRight && winBottom >= monBottom
}
