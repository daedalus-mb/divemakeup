package executor

import (
	"errors"
	"strings"
	"testing"
)

func TestElevationStateAndClassifyFocusFailure(t *testing.T) {
	if ElevationUnknown.String() != "unknown" || ElevationStandard.String() != "standard" || ElevationElevated.String() != "elevated" {
		t.Fatalf("unexpected ElevationState strings: %s %s %s", ElevationUnknown, ElevationStandard, ElevationElevated)
	}

	// Confirmed elevated target + confirmed standard self -> wraps ErrTargetElevatedUIPI.
	errElevated := ClassifyFocusFailure(1234, ElevationDiagnosis{
		Target:    ElevationElevated,
		Self:      ElevationStandard,
		TargetPID: 1234,
	})
	if !errors.Is(errElevated, ErrTargetElevatedUIPI) {
		t.Fatalf("expected ErrTargetElevatedUIPI, got %v", errElevated)
	}

	// Conservative cases: unknown/same elevation must NOT falsely report ErrTargetElevatedUIPI.
	for _, tc := range []struct {
		name string
		diag ElevationDiagnosis
	}{
		{"unknown_target", ElevationDiagnosis{Target: ElevationUnknown, Self: ElevationStandard, TargetPID: 100, ProbeErr: errors.New("access denied")}},
		{"unknown_self", ElevationDiagnosis{Target: ElevationElevated, Self: ElevationUnknown, TargetPID: 100}},
		{"both_elevated", ElevationDiagnosis{Target: ElevationElevated, Self: ElevationElevated, TargetPID: 100}},
		{"both_standard", ElevationDiagnosis{Target: ElevationStandard, Self: ElevationStandard, TargetPID: 100}},
		{"both_unknown", ElevationDiagnosis{Target: ElevationUnknown, Self: ElevationUnknown, TargetPID: 100}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ClassifyFocusFailure(int(tc.diag.TargetPID), tc.diag)
			if err == nil {
				t.Fatal("expected non-nil focus failure error")
			}
			if errors.Is(err, ErrTargetElevatedUIPI) {
				t.Fatalf("unexpected ErrTargetElevatedUIPI for %s: %v", tc.name, err)
			}
			if !strings.Contains(err.Error(), tc.diag.Target.String()) {
				t.Fatalf("expected diagnostic target state in error %q", err.Error())
			}
		})
	}
}

func TestElevationDiagnosticsCrossPlatform(t *testing.T) {
	// On non-Windows hosts this safely returns ElevationUnknown without panic.
	// On Windows hosts, PID 0 must conservatively return ElevationUnknown.
	diag := ElevationDiagnostics(0)
	if diag.Target != ElevationUnknown {
		t.Fatalf("expected ElevationUnknown for PID 0, got %s", diag.Target)
	}
}
