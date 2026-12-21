package executor

import (
	"errors"
	"strings"
)

// ErrWindowsProtectedBandOrDesktop indicates input injection yielded because the Windows
// foreground window resides in an elevated/system Z-band (band >= 2) or the input desktop
// is not "Default" (e.g., UAC Winlogon secure desktop).
var ErrWindowsProtectedBandOrDesktop = errors.New("windows_protected_band_or_secure_desktop")

const (
	// ZBID_DEFAULT (0) and ZBID_DESKTOP (1) are standard non-protected desktop bands.
	// Bands >= 2 (e.g. ZBID_UIACCESS=2, ZBID_SYSTEM_TOOLS=16, ZBID_LOCK=17) are protected.
	minProtectedWindowBand uint32 = 2
)

func isProtectedWindowBand(band uint32) bool {
	return band >= minProtectedWindowBand
}

func isAllowedInputDesktopName(name string) bool {
	return strings.EqualFold(strings.TrimSpace(name), "Default")
}
