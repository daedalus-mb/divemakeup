package executor

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	darwinDiagAccessibility = "macos_accessibility_required: grant Accessibility permission to Dive Makeup in System Settings -> Privacy & Security -> Accessibility (if recently updated, toggle off and back on)"
	darwinDiagSecureInput   = "macos_secure_keyboard_entry_active: another app or password field has enabled Secure Keyboard Entry, blocking synthetic keystrokes"
	darwinDiagLockdownFocus = "macos_lockdown_mode_focus_blocked: macOS Lockdown Mode may be blocking background focus handoff; focus the target window manually (consider enabling Single-Window Lock) or adjust Lockdown Mode focus restrictions"
)

// DarwinInputPermissions reports read-only macOS input & accessibility permission diagnostics.
type DarwinInputPermissions struct {
	AccessibilityTrusted   bool
	InputMonitoringGranted bool
	SecureInputActive      bool
	LockdownModeEnabled    bool
	AXCheckAvailable       bool
	ListenCheckAvailable   bool
	SecureCheckAvailable   bool
	LockdownCheckAvailable bool
}

// String returns a concise diagnostic summary without exposing secrets.
func (p DarwinInputPermissions) String() string {
	ax := "unknown"
	if p.AXCheckAvailable {
		if p.AccessibilityTrusted {
			ax = "granted"
		} else {
			ax = "denied"
		}
	}
	im := "unknown"
	if p.ListenCheckAvailable {
		if p.InputMonitoringGranted {
			im = "granted"
		} else {
			im = "denied"
		}
	}
	sec := "unknown"
	if p.SecureCheckAvailable {
		if p.SecureInputActive {
			sec = "active"
		} else {
			sec = "inactive"
		}
	}
	ldm := "unknown"
	if p.LockdownCheckAvailable {
		if p.LockdownModeEnabled {
			ldm = "enabled"
		} else {
			ldm = "disabled"
		}
	}
	return fmt.Sprintf("accessibility=%s input_monitoring=%s secure_keyboard_entry=%s lockdown_mode=%s", ax, im, sec, ldm)
}

func formatDarwinActivationTimeoutErr(targetPID, frontmostPID int, lockdownMode bool) error {
	if lockdownMode {
		return fmt.Errorf("darwin executor: target pid %d activation timed out (frontmost=%d): %s", targetPID, frontmostPID, darwinDiagLockdownFocus)
	}
	return fmt.Errorf("darwin executor: target pid %d activation timed out (frontmost=%d)", targetPID, frontmostPID)
}

func formatDarwinInputBlockedErr(perms DarwinInputPermissions, isKeyboard bool) error {
	if perms.AXCheckAvailable && !perms.AccessibilityTrusted {
		return fmt.Errorf("%w: %s", ErrInputBlockedUIPI, darwinDiagAccessibility)
	}
	if isKeyboard && perms.SecureCheckAvailable && perms.SecureInputActive {
		return fmt.Errorf("%w: %s", ErrInputBlockedUIPI, darwinDiagSecureInput)
	}
	return fmt.Errorf("%w: macos_cgevent_create_failed (%s)", ErrInputBlockedUIPI, perms.String())
}

var darwinKeyMap = map[string]uint16{
	"a": 0x00, "s": 0x01, "d": 0x02, "f": 0x03, "h": 0x04, "g": 0x05, "z": 0x06, "x": 0x07,
	"c": 0x08, "v": 0x09, "b": 0x0B, "q": 0x0C, "w": 0x0D, "e": 0x0E, "r": 0x0F, "y": 0x10,
	"t": 0x11, "1": 0x12, "2": 0x13, "3": 0x14, "4": 0x15, "6": 0x16, "5": 0x17, "=": 0x18,
	"9": 0x19, "7": 0x1A, "-": 0x1B, "8": 0x1C, "0": 0x1D, "]": 0x1E, "o": 0x1F, "u": 0x20,
	"[": 0x21, "i": 0x22, "p": 0x23, "l": 0x25, "j": 0x26, "'": 0x27, "k": 0x28, ";": 0x29,
	"\\": 0x2A, ",": 0x2B, "/": 0x2C, "n": 0x2D, "m": 0x2E, ".": 0x2F, "`": 0x32,
	"enter": 0x24, "return": 0x24, "tab": 0x30, "space": 0x31, "backspace": 0x33, "escape": 0x35, "esc": 0x35,
	"cmd": 0x37, "command": 0x37, "meta": 0x37, "super": 0x37, "lcmd": 0x37, "rcmd": 0x36, "metaleft": 0x37, "metaright": 0x36,
	"shift": 0x38, "lshift": 0x38, "rshift": 0x3C, "shiftleft": 0x38, "shiftright": 0x3C,
	"capslock": 0x39,
	"alt":      0x3A, "option": 0x3A, "lalt": 0x3A, "ralt": 0x3D, "altleft": 0x3A, "altright": 0x3D,
	"ctrl": 0x3B, "control": 0x3B, "lctrl": 0x3B, "rctrl": 0x3E, "controlleft": 0x3B, "controlright": 0x3E,
	"delete": 0x75, "del": 0x75, "home": 0x73, "end": 0x77, "pageup": 0x74, "pagedown": 0x79,
	"left": 0x7B, "right": 0x7C, "down": 0x7D, "up": 0x7E,
	"f1": 0x7A, "f2": 0x78, "f3": 0x63, "f4": 0x76, "f5": 0x60, "f6": 0x61,
	"f7": 0x62, "f8": 0x64, "f9": 0x65, "f10": 0x6D, "f11": 0x67, "f12": 0x6F,
}

func darwinKeycode(token string) (uint16, bool) {
	kc, ok := darwinKeyMap[strings.ToLower(strings.TrimSpace(token))]
	return kc, ok
}

func isDarwinPrintableLayoutToken(norm string) (rune, bool) {
	if utf8.RuneCountInString(norm) != 1 {
		return 0, false
	}
	r, _ := utf8.DecodeRuneInString(norm)
	if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
		return r, true
	}
	switch r {
	case ';', '-', '=', '[', ']', '/', ',', '.', '\'', '\\', '`':
		return r, true
	default:
		return 0, false
	}
}

// matchKeycodeFromTranslatedTable resolves a single-character printable key token against a
// 128-entry virtual-keycode table produced by UCKeyTranslate (kUCKeyActionDisplay, modifiers=0).
// Non-character tokens (enter, tab, arrows, modifiers, f1..f12) remain on static physical keycodes.
// If the active table lacks the requested rune (e.g. unshifted number row on AZERTY or empty CJK IME),
// it falls back deterministically to the static ANSI US darwinKeyMap.
func matchKeycodeFromTranslatedTable(token string, layoutChars [128]rune) (uint16, bool) {
	norm := strings.ToLower(strings.TrimSpace(token))
	target, isPrintable := isDarwinPrintableLayoutToken(norm)
	if !isPrintable {
		return darwinKeycode(norm)
	}
	for vk := 0; vk < len(layoutChars); vk++ {
		ch := layoutChars[vk]
		if ch == 0 {
			continue
		}
		if unicode.ToLower(ch) == target {
			return uint16(vk), true
		}
	}
	return darwinKeycode(norm)
}

// darwinOpenURLArgs builds safe /usr/bin/open argument vectors for ActionOpenURL.
// When targetApp is non-empty, it strictly validates against the known-browser allowlist
// and pins known browsers to `-b <AuthoritativeBundleID>` without falling back to `-a`.
func darwinOpenURLArgs(cleanURL, targetApp string) ([]string, error) {
	if strings.TrimSpace(targetApp) == "" {
		return []string{cleanURL}, nil
	}
	cleanBrowser, err := domain.ValidateOpenURLBrowserTarget(targetApp, "darwin")
	if err != nil {
		return nil, err
	}
	bundleID, hasBundle := domain.DarwinBrowserBundleID(cleanBrowser)
	if !hasBundle || bundleID == "" {
		return nil, fmt.Errorf("%w: missing authoritative bundle identifier for %q", domain.ErrInvalidOpenURLBrowser, cleanBrowser)
	}
	return []string{"-b", bundleID, cleanURL}, nil
}

// darwinOpenAppArgs builds safe /usr/bin/open argument vectors without invoking any shell.
// Bundle identifiers (e.g. com.apple.Safari) try `-b <id>` first and fall back to `-a <name>`.
func darwinOpenAppArgs(cleanApp string) [][]string {
	if strings.Count(cleanApp, ".") >= 2 && !strings.Contains(cleanApp, " ") {
		return [][]string{
			{"-b", cleanApp},
			{"-a", cleanApp},
		}
	}
	return [][]string{
		{"-a", cleanApp},
	}
}
