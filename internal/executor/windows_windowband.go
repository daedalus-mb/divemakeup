//go:build windows && !msstore

package executor

import (
	"fmt"
	"unicode/utf16"
	"unsafe"
)

const (
	desktopReadObjects uintptr = 0x0001
	uoiName            uintptr = 2
)

var (
	procOpenInputDesktop        = modUser32.NewProc("OpenInputDesktop")
	procCloseDesktop            = modUser32.NewProc("CloseDesktop")
	procGetUserObjectInfoW      = modUser32.NewProc("GetUserObjectInformationW")
	procGetWindowBand           = modUser32.NewProc("GetWindowBand")
	procBandGetForegroundWindow = modUser32.NewProc("GetForegroundWindow")
)

// checkWindowsProtectedBandOrDesktop yields fail-closed whenever the active input desktop is not
// "Default" (e.g. UAC/Winlogon secure desktop) or the foreground window resides in a protected
// elevated/system band (band >= 2). Missing GetWindowBand (e.g. stripped Wine) is gracefully
// skipped while OpenInputDesktop remains strictly enforced.
func checkWindowsProtectedBandOrDesktop() error {
	hDesk, _, err := procOpenInputDesktop.Call(0, 0, desktopReadObjects)
	if hDesk == 0 {
		return fmt.Errorf("%w: OpenInputDesktop failed: %v", ErrWindowsProtectedBandOrDesktop, err)
	}
	defer procCloseDesktop.Call(hDesk)

	var nameBuf [256]uint16
	var needed uint32
	ok, _, infoErr := procGetUserObjectInfoW.Call(
		hDesk,
		uoiName,
		uintptr(unsafe.Pointer(&nameBuf[0])),
		uintptr(len(nameBuf)*2),
		uintptr(unsafe.Pointer(&needed)),
	)
	if ok == 0 {
		return fmt.Errorf("%w: GetUserObjectInformationW failed: %v", ErrWindowsProtectedBandOrDesktop, infoErr)
	}
	n := len(nameBuf)
	for i, u := range nameBuf {
		if u == 0 {
			n = i
			break
		}
	}
	deskName := string(utf16.Decode(nameBuf[:n]))
	if !isAllowedInputDesktopName(deskName) {
		return fmt.Errorf("%w: input desktop=%q", ErrWindowsProtectedBandOrDesktop, deskName)
	}

	if procGetWindowBand.Find() == nil {
		hwnd, _, _ := procBandGetForegroundWindow.Call()
		if hwnd != 0 {
			var band uint32
			r, _, bandErr := procGetWindowBand.Call(hwnd, uintptr(unsafe.Pointer(&band)))
			if r == 0 {
				return fmt.Errorf("%w: GetWindowBand failed: %v", ErrWindowsProtectedBandOrDesktop, bandErr)
			}
			if isProtectedWindowBand(band) {
				return fmt.Errorf("%w: foreground band=%d", ErrWindowsProtectedBandOrDesktop, band)
			}
		}
	}
	return nil
}
