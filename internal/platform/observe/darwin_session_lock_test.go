//go:build darwin

package observe

import "testing"

// TestDarwinSessionLockKeyLive verifies against the real macOS CoreGraphics session dictionary
// that Apple's macro-expanded key "kCGSSessionOnConsoleKey" (double 'S', Issue #8) is recognized
// with a valid boolean/integer value type and never causes active GUI sessions to fail closed as
// LockStateUnknown. Headless SSH environments without a GUI session gracefully verify fail-closed
// behavior when CGSessionCopyCurrentDictionary returns NULL.
func TestDarwinSessionLockKeyLive(t *testing.T) {
	if err := globalDarwinSyms.init(); err != nil {
		t.Skipf("darwin CoreGraphics/ScreenCaptureKit symbols unavailable: %v", err)
	}
	dict := globalDarwinSyms.cgSessionCopyCurrentDict()
	if dict == 0 {
		if st := globalDarwinSyms.sessionLockState(); st != LockStateUnknown {
			t.Fatalf("NULL CGSessionCopyCurrentDictionary returned %s, want LockStateUnknown (fail-closed)", st)
		}
		t.Skip("no GUI WindowServer session attached (CGSessionCopyCurrentDictionary == NULL)")
	}
	defer globalDarwinSyms.cfRelease(dict)

	_, hasOnConsole, typeOK := globalDarwinSyms.cfDictLookupBool(dict, "kCGSSessionOnConsoleKey")
	if !hasOnConsole || !typeOK {
		t.Fatalf("live CGSessionCopyCurrentDictionary missing or malformed kCGSSessionOnConsoleKey: present=%v typeOK=%v", hasOnConsole, typeOK)
	}
	if _, hasOldTypo, _ := globalDarwinSyms.cfDictLookupBool(dict, "kCGSessionOnConsoleKey"); hasOldTypo {
		t.Fatalf("unexpected single-S key kCGSessionOnConsoleKey present in live session dict")
	}
	if st := globalDarwinSyms.sessionLockState(); st == LockStateUnknown {
		t.Fatalf("sessionLockState() returned LockStateUnknown on live GUI session dict; expected unlocked or locked")
	}
}
