//go:build windows

package observe

import (
	"structs"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	winCursorShowing        = 0x00000001
	monitorDefaultToNearest = 0x00000002

	winIDCArrow       = 32512
	winIDCIBeam       = 32513
	winIDCWait        = 32514
	winIDCCross       = 32515
	winIDCSizeWE      = 32644
	winIDCSizeNS      = 32645
	winIDCHand        = 32649
	winIDCAppStarting = 32650
)

var (
	procGetCursorInfo   = modUser32.NewProc("GetCursorInfo")
	procLoadCursorW     = modUser32.NewProc("LoadCursorW")
	procWindowFromPoint = modUser32.NewProc("WindowFromPoint")

	stdCursorsOnce sync.Once
	stdCursors     systemCursorHandles
)

// winCursorInfo matches Windows SDK winuser.h CURSORINFO layout on 64-bit Windows (24 bytes).
type winCursorInfo struct {
	_           structs.HostLayout
	Size        uint32
	Flags       uint32
	HCursor     uintptr
	PtScreenPos winPoint
}

// Compile-time ABI layout checks for CURSORINFO on 64-bit Windows (amd64 / arm64).
var (
	_ [24 - unsafe.Sizeof(winCursorInfo{})]byte
	_ [unsafe.Sizeof(winCursorInfo{}) - 24]byte
	_ [8 - unsafe.Offsetof(winCursorInfo{}.HCursor)]byte
	_ [unsafe.Offsetof(winCursorInfo{}.HCursor) - 8]byte
	_ [16 - unsafe.Offsetof(winCursorInfo{}.PtScreenPos)]byte
	_ [unsafe.Offsetof(winCursorInfo{}.PtScreenPos) - 16]byte
)

func loadStandardSystemCursors() systemCursorHandles {
	stdCursorsOnce.Do(func() {
		load := func(id uintptr) uintptr {
			h, _, _ := procLoadCursorW.Call(0, id)
			return h
		}
		stdCursors = systemCursorHandles{
			arrow:       load(winIDCArrow),
			ibeam:       load(winIDCIBeam),
			wait:        load(winIDCWait),
			cross:       load(winIDCCross),
			sizeWE:      load(winIDCSizeWE),
			sizeNS:      load(winIDCSizeNS),
			hand:        load(winIDCHand),
			appStarting: load(winIDCAppStarting),
		}
	})
	return stdCursors
}

// packWinPoint packs a POINT{X, Y} by value for 64-bit little-endian Windows ABI (amd64 & arm64).
// Casting each int32 through uint32 prevents negative multi-monitor X values from sign-extending into Y.
func packWinPoint(pt winPoint) uintptr {
	return uintptr(uint32(pt.X)) | (uintptr(uint32(pt.Y)) << 32)
}

func readWindowClassName(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	var buf [128]uint16
	n, _, _ := procGetClassNameWPhase2.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || int(n) > len(buf) {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func isForegroundFullscreenOrHighBand() bool {
	fg, _, _ := procGetForegroundWindow.Call()
	if fg == 0 {
		return false
	}
	fgCls := readWindowClassName(fg)
	if isHighBandWindowsClass(fgCls) {
		return true
	}
	if isDesktopShellClass(fgCls) {
		return false
	}
	var winRC winRect
	if r, _, _ := procGetWindowRect.Call(fg, uintptr(unsafe.Pointer(&winRC))); r == 0 {
		return false
	}
	hMon, _, _ := procMonitorFromWindow.Call(fg, monitorDefaultToNearest)
	if hMon == 0 {
		return false
	}
	var mi monitorInfoExW
	mi.Size = uint32(unsafe.Sizeof(mi))
	if r, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return false
	}
	return isFullscreenCoveringMonitor(
		winRC.Left, winRC.Top, winRC.Right, winRC.Bottom,
		mi.Monitor.Left, mi.Monitor.Top, mi.Monitor.Right, mi.Monitor.Bottom,
		fgCls,
	)
}

func samplePlatformSystemCursor() (SystemCursorSample, bool) {
	var ci winCursorInfo
	ci.Size = uint32(unsafe.Sizeof(ci))
	r, _, _ := procGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci)))
	if r == 0 {
		// Fall back to GetCursorPos for position only and fail closed to native cursor rendering.
		var pt winPoint
		pr, _, _ := procGetCursorPosPhase2.Call(uintptr(unsafe.Pointer(&pt)))
		if pr == 0 {
			return SystemCursorSample{}, false
		}
		return SystemCursorSample{
			Position:      domain.Point{X: float64(pt.X), Y: float64(pt.Y)},
			Visible:       false,
			Shape:         "arrow",
			YieldToNative: true,
		}, true
	}

	pt := ci.PtScreenPos
	visible := (ci.Flags & winCursorShowing) != 0
	shape, yield := classifySystemCursorShape(ci.HCursor, visible, loadStandardSystemCursors())

	if !yield {
		hwndUnder, _, _ := procWindowFromPoint.Call(packWinPoint(pt))
		if hwndUnder != 0 && isHighBandWindowsClass(readWindowClassName(hwndUnder)) {
			yield = true
		}
	}
	if !yield && isForegroundFullscreenOrHighBand() {
		yield = true
	}

	return SystemCursorSample{
		Position:      domain.Point{X: float64(pt.X), Y: float64(pt.Y)},
		Visible:       visible,
		Shape:         shape,
		YieldToNative: yield,
	}, true
}
