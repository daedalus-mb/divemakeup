package control

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestV0711CaptureTransientBusyAndEightLocales(t *testing.T) {
	if !slices.Contains(AllIssueCodes(), IssueCaptureTransientBusy) {
		t.Fatalf("expected AllIssueCodes() to contain %q", IssueCaptureTransientBusy)
	}

	iss := NewIssue(IssueCaptureTransientBusy)
	if iss.Code != IssueCaptureTransientBusy {
		t.Fatalf("NewIssue code = %q, want %q", iss.Code, IssueCaptureTransientBusy)
	}
	if iss.Severity != IssueSeverityWarning {
		t.Fatalf("Severity = %q, want %q", iss.Severity, IssueSeverityWarning)
	}
	if len(iss.Actions) != 2 || !iss.Actions[0].Primary || iss.Actions[0].Kind != ActionRetrySession || iss.Actions[1].Kind != ActionDismiss {
		t.Fatalf("unexpected actions for IssueCaptureTransientBusy: %+v", iss.Actions)
	}

	enTitle := strings.TrimSpace(iss.Title("en"))
	enSummary := strings.TrimSpace(iss.Summary("en"))
	langs := []string{"zh", "zh-TW", "en", "ja", "de", "ko", "es", "fr"}
	for _, lang := range langs {
		title := strings.TrimSpace(iss.Title(lang))
		summary := strings.TrimSpace(iss.Summary(lang))
		if title == "" {
			t.Fatalf("IssueCaptureTransientBusy missing title for lang %q", lang)
		}
		if summary == "" {
			t.Fatalf("IssueCaptureTransientBusy missing summary for lang %q", lang)
		}
		if lang != "en" {
			if title == enTitle {
				t.Fatalf("IssueCaptureTransientBusy lang %q title fell back to English (%q)", lang, title)
			}
			if summary == enSummary {
				t.Fatalf("IssueCaptureTransientBusy lang %q summary fell back to English (%q)", lang, summary)
			}
		}
		for _, act := range iss.Actions {
			if strings.TrimSpace(act.Label(lang)) == "" {
				t.Fatalf("IssueCaptureTransientBusy action %q missing label for lang %q", act.Kind, lang)
			}
		}
	}
}

func TestV0711ClassifyNonNetworkErrorsAndRedaction(t *testing.T) {
	canaries := []string{
		"sk-V0711-CANARY-TOKEN-7788",
		"window_title=PRIVATE_DOC_TITLE",
		"wss://secret.example?token=LEAKED",
	}

	cases := []struct {
		name string
		err  error
		want IssueCode
	}{
		{
			name: "observe.ErrObservationChanged exact text",
			err:  fmt.Errorf("observe: target or display topology changed during capture (retry required) [%s]", canaries[1]),
			want: IssueCaptureTransientBusy,
		},
		{
			name: "topology or active window changed",
			err:  fmt.Errorf("capture aborted: topology or active window changed (%s)", canaries[0]),
			want: IssueCaptureTransientBusy,
		},
		{
			name: "display topology changed",
			err:  errors.New("display topology changed while sampling"),
			want: IssueCaptureTransientBusy,
		},
		{
			name: "changed during capture",
			err:  errors.New("frame changed during capture"),
			want: IssueCaptureTransientBusy,
		},
		{
			name: "session: not active",
			err:  fmt.Errorf("session: not active (%s)", canaries[2]),
			want: IssueSessionNotStarted,
		},
		{
			name: "session not active",
			err:  errors.New("session not active"),
			want: IssueSessionNotStarted,
		},
		{
			name: "session is not active",
			err:  errors.New("tutor: session is not active"),
			want: IssueSessionNotStarted,
		},
		{
			name: "provider is closed",
			err:  fmt.Errorf("qwen: provider is closed (%s)", canaries[0]),
			want: IssueSessionNotStarted,
		},
		{
			name: "provider is not connected",
			err:  errors.New("qwen: provider is not connected"),
			want: IssueSessionNotStarted,
		},
		{
			name: "provider is single-use",
			err:  errors.New("qwen: provider is single-use; create a fresh instance to reconnect"),
			want: IssueSessionNotStarted,
		},
		{
			name: "unknown random error still falls back to IssueNetworkDisconnected",
			err:  errors.New("unknown random failure"),
			want: IssueNetworkDisconnected,
		},
		{
			name: "sensitive window error wins over transient wording",
			err:  errors.New("sensitive window changed during capture"),
			want: IssueSensitiveWindowPaused,
		},
		{
			name: "self-pollution wins over transient wording",
			err:  errors.New("self-pollution detected: frame changed during capture"),
			want: IssueSelfPollutionDetected,
		},
		{
			name: "ErrPTTBlockedSafety exact message with budget keyword maps to IssueSessionNotStarted",
			err:  errors.New("session: push-to-talk blocked by safety, timeout, permission, or budget gate"),
			want: IssueSessionNotStarted,
		},
		{
			name: "ptt blocked message maps to IssueSessionNotStarted",
			err:  errors.New("session: PTT blocked by safety, permission, or session state"),
			want: IssueSessionNotStarted,
		},
		{
			name: "ptt blocked mentioning budget maps to IssueSessionNotStarted",
			err:  errors.New("ptt blocked by budget gate"),
			want: IssueSessionNotStarted,
		},
		{
			name: "sensitive window precedes ptt blocked",
			err:  errors.New("sensitive window: ptt blocked"),
			want: IssueSensitiveWindowPaused,
		},
		{
			name: "self-pollution precedes ptt blocked",
			err:  errors.New("self-pollution detected: ptt blocked"),
			want: IssueSelfPollutionDetected,
		},
		{
			name: "microphone precedes ptt blocked",
			err:  errors.New("microphone denied: ptt blocked"),
			want: IssueMicPermissionDenied,
		},
		{
			name: "screen recording precedes ptt blocked",
			err:  errors.New("screen recording denied: ptt blocked"),
			want: IssueScreenPermissionRequired,
		},
		{
			name: "real budget error still maps to IssueBudgetHardLimitReached",
			err:  errors.New("session budget exceeded"),
			want: IssueBudgetHardLimitReached,
		},
	}

	for _, tc := range cases {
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
}
