package executor

import (
	"runtime"
	"strings"
	"testing"
)

func TestDarwinLockdownDiagnosticsFormatting(t *testing.T) {
	sEnabled := DarwinInputPermissions{
		AXCheckAvailable:       true,
		AccessibilityTrusted:   true,
		LockdownCheckAvailable: true,
		LockdownModeEnabled:    true,
	}.String()
	if !strings.Contains(sEnabled, "lockdown_mode=enabled") {
		t.Fatalf("expected lockdown_mode=enabled in %q", sEnabled)
	}

	sDisabled := DarwinInputPermissions{
		LockdownCheckAvailable: true,
		LockdownModeEnabled:    false,
	}.String()
	if !strings.Contains(sDisabled, "lockdown_mode=disabled") {
		t.Fatalf("expected lockdown_mode=disabled in %q", sDisabled)
	}

	sUnknown := DarwinInputPermissions{}.String()
	if !strings.Contains(sUnknown, "lockdown_mode=unknown") {
		t.Fatalf("expected lockdown_mode=unknown in %q", sUnknown)
	}

	errLDM := formatDarwinActivationTimeoutErr(4321, 100, true)
	if !strings.Contains(errLDM.Error(), "Lockdown Mode") || !strings.Contains(errLDM.Error(), "Single-Window Lock") {
		t.Fatalf("expected actionable Lockdown Mode diagnostic in timeout error, got %v", errLDM)
	}
	errNorm := formatDarwinActivationTimeoutErr(4321, 100, false)
	if strings.Contains(errNorm.Error(), "Lockdown Mode") {
		t.Fatalf("unexpected Lockdown Mode hint when disabled: %v", errNorm)
	}
	if runtime.GOOS != "darwin" && DetectDarwinLockdownMode() {
		t.Fatal("expected DetectDarwinLockdownMode()=false on non-darwin host")
	}
}
