//go:build !qa_visible_for_blackbox

package ui

import (
	"runtime"

	"github.com/egoist/mygo"
)

// qaVisibleForBlackbox is strictly false in all default and release builds.
const qaVisibleForBlackbox = false

// applyNormalWindowProtection configures content protection for normal user-facing windows
// (Control Center, Onboarding, LiveBar, IslandSheet/QuickInput, Sandbox, Replay):
//   - On macOS, Dive Makeup's own ScreenCaptureKit SCContentFilter already excludes Dive PIDs
//     separately from NSWindowSharingNone, while NSWindowSharingNone breaks macOS screen-sharing
//     demos and user/QA screenshots (Cmd+Shift+4). Therefore normal macOS windows stay visible
//     to external screen shares/screenshots when hideFromScreenShare == false, and enforce
//     SetContentProtection(true) whenever the user enables Privacy.HideWindowsFromScreenShare
//     ("Stealth mode").
//   - On Windows, normal windows enable WDA_EXCLUDEFROMCAPTURE when Stealth mode is active OR
//     when live capture is running so DXGI never captures Dive UI.
func applyNormalWindowProtection(w *mygo.Window, hideFromScreenShare bool, liveCaptureActive bool) {
	if w == nil {
		return
	}
	if runtime.GOOS == "darwin" {
		w.SetContentProtection(hideFromScreenShare)
		return
	}
	w.SetContentProtection(hideFromScreenShare || liveCaptureActive)
}

// applyOverlayWindowProtection configures content protection for transparent overlay windows.
// On macOS, SCContentFilter already excludes Dive PIDs natively; on Windows, overlays always
// enforce WDA_EXCLUDEFROMCAPTURE so DXGI never self-captures Dive annotations.
func applyOverlayWindowProtection(w *mygo.Window, hideFromScreenShare bool) {
	if w == nil {
		return
	}
	if runtime.GOOS == "darwin" {
		w.SetContentProtection(hideFromScreenShare)
		return
	}
	w.SetContentProtection(true)
}
