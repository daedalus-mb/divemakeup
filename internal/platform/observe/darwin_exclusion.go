package observe

// canUseDarwinAppExclusion reports whether ScreenCaptureKit app-level exclusion
// (initWithDisplay:excludingApplications:exceptingWindows:) covers every visible own window.
//
// Headless helper processes (such as dive-launcher, dive-runtime, or dive-broker) and hidden
// helpers with zero visible on-screen windows do not appear in SCShareableContent.applications
// and contribute zero screen pixels. App-level exclusion is therefore preferred whenever
// excludeWindowIDs is empty, excludedAppPIDs is non-empty, isPIDAlive is provided, and every
// PID that actually owns a visible on-screen window (ownVisiblePIDs) is in excludedAppPIDs.
// Post-capture window re-enumeration in darwin_observe.go additionally catches any own window
// that opens mid-capture outside excludedAppPIDs fail-closed.
func canUseDarwinAppExclusion(
	excludePIDs []int,
	excludeWindowIDs []uint64,
	excludedAppPIDs map[int]struct{},
	ownVisiblePIDs []int,
	isPIDAlive func(int) bool,
) bool {
	if len(excludeWindowIDs) != 0 || len(excludedAppPIDs) == 0 {
		return false
	}
	for _, pid := range ownVisiblePIDs {
		if _, ok := excludedAppPIDs[pid]; !ok {
			return false
		}
	}
	if isPIDAlive == nil {
		for _, pid := range excludePIDs {
			if pid <= 0 {
				continue
			}
			if _, ok := excludedAppPIDs[pid]; !ok {
				return false
			}
		}
	}
	return true
}
