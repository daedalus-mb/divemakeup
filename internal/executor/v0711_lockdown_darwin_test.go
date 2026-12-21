//go:build darwin

package executor

import "testing"

func TestDetectLockdownModeStateMissingAnyApplicationSymbol(t *testing.T) {
	called := false
	syms := &darwinExecSyms{
		cfPreferencesCopyAppValue: func(key uintptr, appID uintptr) uintptr {
			called = true
			return 0
		},
		cfStringCreateWithCString: func(alloc uintptr, cStr *byte, enc uint32) uintptr {
			return 1
		},
		cfGetTypeID:        func(cf uintptr) uintptr { return 1 },
		cfRelease:          func(cf uintptr) {},
		cfBooleanGetTypeID: func() uintptr { return 1 },
		cfBooleanGetValue:  func(b uintptr) bool { return false },
		// kCFPrefsAnyApplication intentionally 0 (missing symbol).
	}

	enabled, avail := syms.detectLockdownModeState()
	if enabled || avail {
		t.Fatalf("expected (false, false) when kCFPrefsAnyApplication is 0, got (%v, %v)", enabled, avail)
	}
	if called {
		t.Fatal("cfPreferencesCopyAppValue must not be called with a fabricated kCFPreferencesAnyApplication string")
	}

	// Sanity check: when symbol is present, nil preference value reports (false, true).
	syms.kCFPrefsAnyApplication = 42
	enabled, avail = syms.detectLockdownModeState()
	if enabled || !avail || !called {
		t.Fatalf("expected (false, true) with cfPreferencesCopyAppValue called when symbol present, got enabled=%v avail=%v called=%v", enabled, avail, called)
	}
}
