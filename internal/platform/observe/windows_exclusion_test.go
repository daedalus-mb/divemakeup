package observe

import (
	"testing"

	"github.com/web-casa/divemakeup/internal/privacy"
)

func TestWindowsCaptureExclusionState(t *testing.T) {
	if got := windowsCaptureExclusionState(0); got != privacy.ExclusionConfigured {
		t.Fatalf("windowsCaptureExclusionState(0) = %q, want %q", got, privacy.ExclusionConfigured)
	}
	if got := windowsCaptureExclusionState(1); got != privacy.ExclusionFallbackMasked {
		t.Fatalf("windowsCaptureExclusionState(1) = %q, want %q", got, privacy.ExclusionFallbackMasked)
	}
	if got := windowsCaptureExclusionState(3); got != privacy.ExclusionFallbackMasked {
		t.Fatalf("windowsCaptureExclusionState(3) = %q, want %q", got, privacy.ExclusionFallbackMasked)
	}
}
