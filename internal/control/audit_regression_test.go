package control

import (
	"errors"
	"testing"
)

func TestClassifyErrorKeychainAndAudioHardware(t *testing.T) {
	for _, raw := range []string{
		"credential manager access denied",
		"macOS SecItemAdd failed: errSecAuthFailed (-25293)",
		"keychain locked",
	} {
		if got := ClassifyError(errors.New(raw)).Code; got != IssueSecretStoreUnavailable {
			t.Fatalf("ClassifyError(%q) = %s, want %s", raw, got, IssueSecretStoreUnavailable)
		}
	}
	for _, raw := range []string{
		"audiocapture: IAudioCaptureClient AUDCLNT_E_DEVICE_INVALIDATED",
		"no audio input device available",
	} {
		if got := ClassifyError(errors.New(raw)).Code; got != IssueMicPermissionDenied {
			t.Fatalf("ClassifyError(%q) = %s, want %s", raw, got, IssueMicPermissionDenied)
		}
	}
}

func TestNonBlockingIssuesIncludeDismissOrCloseAction(t *testing.T) {
	for _, code := range []IssueCode{
		IssueScreenPermissionRequired,
		IssueScreenPermissionRestartNeeded,
		IssueAPIKeyMissing,
		IssueAPIKeyRejected,
		IssueWorkspaceIDRequired,
		IssueSecretStoreUnavailable,
		IssueNoAuthorizedDisplay,
		IssueSensitiveWindowPaused,
		IssueSelfPollutionDetected,
		IssueExclusionDegraded,
		IssueNetworkDisconnected,
		IssueBudgetSoftWarning,
		IssueBudgetHardLimitReached,
		IssueHotkeyUnavailable,
		IssueTogglePTTTimeout,
		IssueReauthorizationRequired,
		IssueCaptureTransientBusy,
	} {
		iss := NewIssue(code)
		hasEscape := false
		for _, a := range iss.Actions {
			if a.Kind == ActionDismiss || a.Kind == ActionEndSession || a.Kind == ActionContinueTextOnly {
				hasEscape = true
				break
			}
		}
		if !hasEscape {
			t.Fatalf("issue %s has no Dismiss/EndSession/ContinueTextOnly action (Audit P0-8)", code)
		}
	}
}
