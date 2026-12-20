//go:build !windows

package executor

func diagnoseWindowsElevation(targetPID uint32) ElevationDiagnosis {
	return ElevationDiagnosis{
		Target:    ElevationUnknown,
		Self:      ElevationUnknown,
		TargetPID: targetPID,
	}
}
