//go:build windows

package executor

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func queryTokenElevation(tok windows.Token) (ElevationState, error) {
	var elevated uint32
	var retLen uint32
	err := windows.GetTokenInformation(
		tok,
		windows.TokenElevation,
		(*byte)(unsafe.Pointer(&elevated)),
		uint32(unsafe.Sizeof(elevated)),
		&retLen,
	)
	if err != nil {
		return ElevationUnknown, err
	}
	if elevated != 0 {
		return ElevationElevated, nil
	}
	return ElevationStandard, nil
}

func probeProcessElevation(pid uint32) (ElevationState, error) {
	if pid == 0 {
		return ElevationUnknown, nil
	}
	procHandle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ElevationUnknown, err
	}
	defer func() { _ = windows.CloseHandle(procHandle) }()

	var tok windows.Token
	if err := windows.OpenProcessToken(procHandle, windows.TOKEN_QUERY, &tok); err != nil {
		return ElevationUnknown, err
	}
	defer func() { _ = tok.Close() }()

	return queryTokenElevation(tok)
}

func probeSelfElevation() (ElevationState, error) {
	// GetCurrentProcessToken returns a pseudo-handle that must not be closed.
	return queryTokenElevation(windows.GetCurrentProcessToken())
}

func diagnoseWindowsElevation(targetPID uint32) ElevationDiagnosis {
	targetState, targetErr := probeProcessElevation(targetPID)
	selfState, selfErr := probeSelfElevation()
	diag := ElevationDiagnosis{
		Target:    targetState,
		Self:      selfState,
		TargetPID: targetPID,
	}
	if targetErr != nil {
		diag.ProbeErr = targetErr
	} else if selfErr != nil {
		diag.ProbeErr = selfErr
	}
	return diag
}
