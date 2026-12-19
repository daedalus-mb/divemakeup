package observe

// ScreenLockState represents the fail-closed three-state OS screen-lock / screensaver posture.
// Only LockStateUnlocked permits desktop capture; both LockStateLocked and LockStateUnknown
// fail closed and block capture (Codex P1-7).
type ScreenLockState uint8

const (
	LockStateUnknown  ScreenLockState = iota // API unavailable, returned NULL, or ambiguous -> MUST block capture
	LockStateLocked                          // Session screen locked, off-console, secure desktop, or screensaver active -> MUST block
	LockStateUnlocked                        // Confirmed active unlocked user console session -> capture permitted
)

// BlocksCapture reports whether capture MUST be blocked for this lock state.
func (s ScreenLockState) BlocksCapture() bool {
	return s != LockStateUnlocked
}

// String returns a concise diagnostic label.
func (s ScreenLockState) String() string {
	switch s {
	case LockStateUnlocked:
		return "unlocked"
	case LockStateLocked:
		return "locked"
	default:
		return "unknown"
	}
}

// EvaluateDarwinSessionDictFlags converts parsed CoreGraphics session dictionary booleans into
// a strict fail-closed ScreenLockState (Codex P1-7 & Codex Shard A P1-1):
//   - Missing/NULL dictionary -> LockStateUnknown (blocks capture)
//   - Missing/non-boolean kCGSSessionOnConsoleKey (macro kCGSessionOnConsoleKey) -> LockStateUnknown (blocks capture)
//   - kCGSSessionOnConsoleKey == false (fast user switched away / headless console) -> LockStateLocked
//   - CGSSessionScreenIsLocked present with unexpected non-boolean/non-0-1-integer type -> LockStateUnknown (blocks capture)
//   - CGSSessionScreenIsLocked == true -> LockStateLocked
//   - Otherwise (explicitly on-console and screen lock key absent or false) -> LockStateUnlocked
//     (Note: macOS omits CGSSessionScreenIsLocked until a session has been locked at least once.)
func EvaluateDarwinSessionDictFlags(dictPresent, hasOnConsole, onConsoleVal, hasScreenLocked, screenLockedVal bool) ScreenLockState {
	return EvaluateDarwinSessionDictFlagsTyped(dictPresent, hasOnConsole, true, onConsoleVal, hasScreenLocked, true, screenLockedVal)
}

// EvaluateDarwinSessionDictFlagsTyped distinguishes missing keys from present keys with malformed
// CoreFoundation value types so malformed CGSSessionScreenIsLocked values always fail closed.
func EvaluateDarwinSessionDictFlagsTyped(dictPresent, hasOnConsole, onConsoleTypeOK, onConsoleVal, hasScreenLocked, screenLockedTypeOK, screenLockedVal bool) ScreenLockState {
	if !dictPresent {
		return LockStateUnknown
	}
	if !hasOnConsole || !onConsoleTypeOK {
		return LockStateUnknown
	}
	if !onConsoleVal {
		return LockStateLocked
	}
	if hasScreenLocked {
		if !screenLockedTypeOK {
			return LockStateUnknown
		}
		if screenLockedVal {
			return LockStateLocked
		}
	}
	return LockStateUnlocked
}

// EvaluateWindowsScreensaverCall converts a Win32 SystemParametersInfoW(SPI_GETSCREENSAVERRUNNING)
// call outcome into a strict fail-closed ScreenLockState (Codex P1-7).
func EvaluateWindowsScreensaverCall(callSucceeded, screensaverRunning bool) ScreenLockState {
	if !callSucceeded {
		return LockStateUnknown
	}
	if screensaverRunning {
		return LockStateLocked
	}
	return LockStateUnlocked
}
