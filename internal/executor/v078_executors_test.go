package executor

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestDarwinLayoutMatchAZERTY(t *testing.T) {
	var azerty [128]rune
	// French AZERTY swaps a<->q and z<->w relative to ANSI US.
	azerty[0x0C] = 'a'
	azerty[0x00] = 'q'
	azerty[0x0D] = 'z'
	azerty[0x06] = 'w'
	azerty[0x29] = 'm'
	azerty[0x2B] = ';'

	cases := []struct {
		token string
		want  uint16
	}{
		{"a", 0x0C},
		{"A", 0x0C},
		{"q", 0x00},
		{"z", 0x0D},
		{"w", 0x06},
		{"m", 0x29},
		{";", 0x2B},
		// Non-character keys stay on static physical virtual keycodes.
		{"return", 0x24},
		{"tab", 0x30},
		{"space", 0x31},
		{"escape", 0x35},
		{"cmd", 0x37},
		{"left", 0x7B},
		{"f5", 0x60},
		// Missing printable rune (e.g. unshifted AZERTY digit row) falls back to static ANSI keymap.
		{"1", 0x12},
	}
	for _, tc := range cases {
		got, ok := matchKeycodeFromTranslatedTable(tc.token, azerty)
		if !ok || got != tc.want {
			t.Fatalf("AZERTY token %q: want (0x%02X, true), got (0x%02X, %v)", tc.token, tc.want, got, ok)
		}
	}
}

func TestDarwinLayoutMatchQWERTZAndDvorak(t *testing.T) {
	var qwertz [128]rune
	qwertz[0x10] = 'z'
	qwertz[0x06] = 'y'
	qwertz[0x00] = 'a'

	if got, ok := matchKeycodeFromTranslatedTable("z", qwertz); !ok || got != 0x10 {
		t.Fatalf("QWERTZ 'z': want 0x10, got 0x%02X (%v)", got, ok)
	}
	if got, ok := matchKeycodeFromTranslatedTable("y", qwertz); !ok || got != 0x06 {
		t.Fatalf("QWERTZ 'y': want 0x06, got 0x%02X (%v)", got, ok)
	}

	var dvorak [128]rune
	dvorak[0x01] = 'o'
	dvorak[0x02] = 'e'
	dvorak[0x03] = 'u'
	if got, ok := matchKeycodeFromTranslatedTable("o", dvorak); !ok || got != 0x01 {
		t.Fatalf("Dvorak 'o': want 0x01, got 0x%02X (%v)", got, ok)
	}
	if got, ok := matchKeycodeFromTranslatedTable("e", dvorak); !ok || got != 0x02 {
		t.Fatalf("Dvorak 'e': want 0x02, got 0x%02X (%v)", got, ok)
	}

	// Empty table (e.g. CJK IME with no ASCII fallback) must fall back to static ANSI keymap.
	var empty [128]rune
	if got, ok := matchKeycodeFromTranslatedTable("a", empty); !ok || got != 0x00 {
		t.Fatalf("empty/fallback 'a': want 0x00, got 0x%02X (%v)", got, ok)
	}
	if got, ok := matchKeycodeFromTranslatedTable("z", empty); !ok || got != 0x06 {
		t.Fatalf("empty/fallback 'z': want 0x06, got 0x%02X (%v)", got, ok)
	}
}

func TestDarwinInputPermissionDiagnostics(t *testing.T) {
	axErr := formatDarwinInputBlockedErr(DarwinInputPermissions{
		AXCheckAvailable:     true,
		AccessibilityTrusted: false,
	}, false)
	if !errors.Is(axErr, ErrInputBlockedUIPI) || !strings.Contains(axErr.Error(), "macos_accessibility_required") {
		t.Fatalf("unexpected AX error: %v", axErr)
	}

	secErr := formatDarwinInputBlockedErr(DarwinInputPermissions{
		AXCheckAvailable:     true,
		AccessibilityTrusted: true,
		SecureCheckAvailable: true,
		SecureInputActive:    true,
	}, true)
	if !errors.Is(secErr, ErrInputBlockedUIPI) || !strings.Contains(secErr.Error(), "macos_secure_keyboard_entry_active") {
		t.Fatalf("unexpected secure input error: %v", secErr)
	}

	// Mouse actions are NOT misclassified as Secure Keyboard Entry blocks.
	mouseErr := formatDarwinInputBlockedErr(DarwinInputPermissions{
		AXCheckAvailable:     true,
		AccessibilityTrusted: true,
		SecureCheckAvailable: true,
		SecureInputActive:    true,
	}, false)
	if !errors.Is(mouseErr, ErrInputBlockedUIPI) || strings.Contains(mouseErr.Error(), "macos_secure_keyboard_entry_active") {
		t.Fatalf("unexpected mouse error: %v", mouseErr)
	}
}

func TestDarwinOpenAppArgs(t *testing.T) {
	if got := darwinOpenAppArgs("com.apple.Safari"); !reflect.DeepEqual(got, [][]string{
		{"-b", "com.apple.Safari"},
		{"-a", "com.apple.Safari"},
	}) {
		t.Fatalf("unexpected bundle args: %#v", got)
	}
	if got := darwinOpenAppArgs("Visual Studio Code"); !reflect.DeepEqual(got, [][]string{
		{"-a", "Visual Studio Code"},
	}) {
		t.Fatalf("unexpected app name args: %#v", got)
	}
}
