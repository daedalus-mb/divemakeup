package executor

import (
	"errors"
	"fmt"
)

// ErrTargetElevatedUIPI indicates that a target window runs at a higher privilege/elevation
// level than the current process, so Windows UIPI blocks focus changes or synthetic input.
var ErrTargetElevatedUIPI = errors.New("executor: target window is elevated (UIPI blocks focus/input from non-elevated process)")

// ElevationState reports the result of a conservative read-only TokenElevation inspection.
type ElevationState uint8

const (
	// ElevationUnknown indicates elevation could not be determined (access denied, protected
	// process, cross-user process, exited process, or non-Windows platform). Always treated conservatively.
	ElevationUnknown ElevationState = iota
	// ElevationStandard indicates the process token is NOT elevated.
	ElevationStandard
	// ElevationElevated indicates the process token IS elevated.
	ElevationElevated
)

func (s ElevationState) String() string {
	switch s {
	case ElevationStandard:
		return "standard"
	case ElevationElevated:
		return "elevated"
	default:
		return "unknown"
	}
}

// ElevationDiagnosis holds the read-only target vs self elevation probe results.
type ElevationDiagnosis struct {
	Target    ElevationState
	Self      ElevationState
	TargetPID uint32
	ProbeErr  error
}

// ClassifyFocusFailure converts a failed focus_window attempt plus conservative elevation
// diagnostics into a structured error. Wraps ErrTargetElevatedUIPI ONLY when the target is
// confirmed elevated and the current process is confirmed non-elevated.
func ClassifyFocusFailure(targetPID int, diag ElevationDiagnosis) error {
	if diag.Target == ElevationElevated && diag.Self == ElevationStandard {
		return fmt.Errorf("%w (target_pid=%d)", ErrTargetElevatedUIPI, targetPID)
	}
	if diag.ProbeErr != nil {
		return fmt.Errorf("windows focus: foreground verification failed for target pid %d (target_elevation=%s self_elevation=%s: %v)", targetPID, diag.Target, diag.Self, diag.ProbeErr)
	}
	return fmt.Errorf("windows focus: foreground verification failed for target pid %d (target_elevation=%s self_elevation=%s)", targetPID, diag.Target, diag.Self)
}

// ElevationDiagnostics inspects the elevation state of targetPID and the current process.
// On non-Windows platforms it conservatively returns ElevationUnknown.
func ElevationDiagnostics(targetPID uint32) ElevationDiagnosis {
	return diagnoseWindowsElevation(targetPID)
}
