package control

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestV073IssueCodesAndAllEightLocales(t *testing.T) {
	allCodes := AllIssueCodes()
	for _, want := range []IssueCode{IssueSessionNotStarted, IssueCaptureBackendUnavailable} {
		if !slices.Contains(allCodes, want) {
			t.Fatalf("expected AllIssueCodes() to contain %q, got %v", want, allCodes)
		}
	}

	langs := []string{"zh", "zh-TW", "en", "ja", "de", "ko", "es", "fr"}
	cases := []struct {
		code        IssueCode
		wantSev     IssueSeverity
		wantPrimary IssueActionKind
	}{
		{
			code:        IssueSessionNotStarted,
			wantSev:     IssueSeverityInfo,
			wantPrimary: ActionRetrySession,
		},
		{
			code:        IssueCaptureBackendUnavailable,
			wantSev:     IssueSeverityError,
			wantPrimary: ActionOpenSettings,
		},
	}

	for _, tc := range cases {
		iss := NewIssue(tc.code)
		if iss.Code != tc.code {
			t.Fatalf("NewIssue(%q).Code = %q", tc.code, iss.Code)
		}
		if iss.Severity != tc.wantSev {
			t.Fatalf("NewIssue(%q).Severity = %q, want %q", tc.code, iss.Severity, tc.wantSev)
		}
		if len(iss.Actions) == 0 || !iss.Actions[0].Primary || iss.Actions[0].Kind != tc.wantPrimary {
			t.Fatalf("NewIssue(%q) unexpected primary action: %+v", tc.code, iss.Actions)
		}

		enTitle := strings.TrimSpace(iss.Title("en"))
		enSummary := strings.TrimSpace(iss.Summary("en"))
		for _, lang := range langs {
			title := strings.TrimSpace(iss.Title(lang))
			summary := strings.TrimSpace(iss.Summary(lang))
			if title == "" {
				t.Fatalf("issue %q missing title for lang %q", tc.code, lang)
			}
			if summary == "" {
				t.Fatalf("issue %q missing summary for lang %q", tc.code, lang)
			}
			if lang != "en" {
				if title == enTitle {
					t.Fatalf("issue %q lang %q title fell back to English (%q)", tc.code, lang, title)
				}
				if summary == enSummary {
					t.Fatalf("issue %q lang %q summary fell back to English (%q)", tc.code, lang, summary)
				}
			}
			for _, act := range iss.Actions {
				if strings.TrimSpace(act.Label(lang)) == "" {
					t.Fatalf("issue %q action %q missing label for lang %q", tc.code, act.Kind, lang)
				}
			}
		}
	}
}

func TestV073ClassifyErrorCaptureAndSessionBranches(t *testing.T) {
	canaries := []string{
		"sk-V073-CANARY-TOKEN-9999",
		"DISPLAY=:secret99",
		"pipewire_node_id=PRIVATE_NODE",
	}
	tests := []struct {
		name string
		err  error
		want IssueCode
	}{
		{
			name: "portal screencast canceled",
			err:  fmt.Errorf("portal screencast canceled by user (%s)", canaries[0]),
			want: IssueScreenPermissionRequired,
		},
		{
			name: "screencast canceled",
			err:  errors.New("Wayland screencast canceled"),
			want: IssueScreenPermissionRequired,
		},
		{
			name: "screencast cancelled UK spelling",
			err:  errors.New("screencast cancelled in desktop dialog"),
			want: IssueScreenPermissionRequired,
		},
		{
			name: "portal permission denied",
			err:  errors.New("xdg-desktop-portal: portal permission denied"),
			want: IssueScreenPermissionRequired,
		},
		{
			name: "M0 native desktop capture not implemented",
			err:  errors.New("observe: native desktop capture not implemented on this OS in M0"),
			want: IssueCaptureBackendUnavailable,
		},
		{
			name: "headless native desktop capture unavailable",
			err:  fmt.Errorf("observe: native desktop capture unavailable on this OS or headless desktop session (%s)", canaries[1]),
			want: IssueCaptureBackendUnavailable,
		},
		{
			name: "capture backend unavailable",
			err:  errors.New("capture backend unavailable on current session"),
			want: IssueCaptureBackendUnavailable,
		},
		{
			name: "portal screencast generic failure",
			err:  errors.New("portal screencast Start failed with response code 2"),
			want: IssueCaptureBackendUnavailable,
		},
		{
			name: "pipewire failure",
			err:  fmt.Errorf("pipewire stream negotiation failed: %s", canaries[2]),
			want: IssueCaptureBackendUnavailable,
		},
		{
			name: "x11 capture failure",
			err:  errors.New("x11 capture failed to attach shm segment"),
			want: IssueCaptureBackendUnavailable,
		},
		{
			name: "headless linux session",
			err:  errors.New("cannot start capture in headless linux session"),
			want: IssueCaptureBackendUnavailable,
		},
		{
			name: "portal screencast wrapped deadline exceeded",
			err:  fmt.Errorf("portal screencast: timed out: %w", context.DeadlineExceeded),
			want: IssueCaptureBackendUnavailable,
		},
		{
			name: "portal screencast canceled wrapped deadline exceeded",
			err:  fmt.Errorf("portal screencast canceled: %w", context.DeadlineExceeded),
			want: IssueScreenPermissionRequired,
		},
		{
			name: "pipewire wrapped deadline exceeded",
			err:  fmt.Errorf("pipewire negotiation timed out: %w", context.DeadlineExceeded),
			want: IssueCaptureBackendUnavailable,
		},
		{
			name: "no active tutor session",
			err:  errors.New("session: no active tutor session"),
			want: IssueSessionNotStarted,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			iss := ClassifyError(tc.err)
			if iss.Code != tc.want {
				t.Fatalf("ClassifyError(%q).Code = %q, want %q", tc.err, iss.Code, tc.want)
			}
			rendered := strings.Join([]string{iss.TitleZH, iss.TitleEN, iss.SummaryZH, iss.SummaryEN}, " ")
			for _, canary := range canaries {
				if strings.Contains(rendered, canary) {
					t.Fatalf("LEAK: ClassifyError echoed canary %q into Issue %q", canary, iss.Code)
				}
			}
		})
	}

	reauthErr := errors.New("session: lifecycle transition or reauthorization in progress")
	reauthIss := ClassifyError(reauthErr)
	if reauthIss.Code == IssueNetworkDisconnected {
		t.Fatalf("ErrReauthInProgress must NOT classify as IssueNetworkDisconnected, got %+v", reauthIss)
	}
	if reauthIss.Severity != IssueSeverityInfo || reauthIss.Title("en") != "Previous Turn Still Running — Wait or Pause First" {
		t.Fatalf("unexpected ErrReauthInProgress classification: %+v", reauthIss)
	}

	netTimeoutIss := ClassifyError(fmt.Errorf("websocket dial failed: %w", context.DeadlineExceeded))
	if netTimeoutIss.Code != IssueNetworkDisconnected {
		t.Fatalf("expected non-capture DeadlineExceeded to classify as IssueNetworkDisconnected, got %+v", netTimeoutIss)
	}
}
