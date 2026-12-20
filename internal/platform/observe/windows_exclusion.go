package observe

import "github.com/web-casa/divemakeup/internal/privacy"

// windowsCaptureExclusionState reports ExclusionConfigured when every visible own window
// passed WDA_EXCLUDEFROMCAPTURE verification, and ExclusionFallbackMasked only when one or
// more own windows remain unprotected and require pixel masking. On Windows 10 2004+ /
// Windows 11, both DXGI Desktop Duplication and GDI BitBlt honor WDA_EXCLUDEFROMCAPTURE.
func windowsCaptureExclusionState(unprotectedOwnCount int) privacy.ExclusionState {
	if unprotectedOwnCount > 0 {
		return privacy.ExclusionFallbackMasked
	}
	return privacy.ExclusionConfigured
}
