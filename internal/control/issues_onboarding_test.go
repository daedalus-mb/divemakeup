package control

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestIssueCatalogCompletenessAndZeroSecretLeakage(t *testing.T) {
	codes := AllIssueCodes()
	if len(codes) != 20 {
		t.Fatalf("expected 20 canonical M1 IssueCodes, got %d", len(codes))
	}

	seen := make(map[IssueCode]bool, len(codes))
	for _, code := range codes {
		if seen[code] {
			t.Fatalf("duplicate issue code %q", code)
		}
		seen[code] = true

		iss := NewIssue(code)
		if iss.Code != code {
			t.Fatalf("NewIssue(%q).Code = %q", code, iss.Code)
		}
		if strings.TrimSpace(iss.Title("zh")) == "" || strings.TrimSpace(iss.Title("en")) == "" {
			t.Fatalf("issue %q missing localized title", code)
		}
		if strings.TrimSpace(iss.Summary("zh")) == "" || strings.TrimSpace(iss.Summary("en")) == "" {
			t.Fatalf("issue %q missing localized summary", code)
		}
		if len(iss.Actions) == 0 {
			t.Fatalf("issue %q has no actionable recovery buttons", code)
		}
		for _, act := range iss.Actions {
			if strings.TrimSpace(act.Label("zh")) == "" || strings.TrimSpace(act.Label("en")) == "" {
				t.Fatalf("issue %q action %q missing bilingual label", code, act.Kind)
			}
		}
	}

	// Secret/raw-text redaction verification across canary tokens, URL queries, HTTP bodies, and WSS close reasons (Pi P2-9).
	canaries := []string{
		"sk-CANARY-SECRET-99887766",
		"AIzaSyCANARY_KEY_123456",
		"x-goog-api-key=LEAKED_QUERY_TOKEN",
		"RAW_UPSTREAM_JSON_BODY_SENSITIVE_DETAIL",
		"WSS_CLOSE_REASON_PRIVATE_TRACE_ID",
	}
	errInputs := []struct {
		err      error
		wantCode IssueCode
	}{
		{fmt.Errorf("401 unauthorized: bearer %s %s", canaries[0], canaries[3]), IssueAPIKeyRejected},
		{fmt.Errorf("dial wss://host?%s failed: %s", canaries[2], canaries[4]), IssueNetworkDisconnected},
		{fmt.Errorf("secret not found for %s", canaries[1]), IssueAPIKeyMissing},
		{fmt.Errorf("workspace_id invalid for %s", canaries[0]), IssueWorkspaceIDRequired},
		{fmt.Errorf("self-pollution detected on %s", canaries[3]), IssueSelfPollutionDetected},
		{fmt.Errorf("sensitive secure-input window %s", canaries[4]), IssueSensitiveWindowPaused},
		{fmt.Errorf("global hotkey failed %s", canaries[0]), IssueHotkeyUnavailable},
		{fmt.Errorf("wrapped: %w (%s)", ErrBudgetExhausted, canaries[1]), IssueBudgetHardLimitReached},
	}

	for _, tc := range errInputs {
		iss := ClassifyError(tc.err)
		if iss.Code != tc.wantCode {
			t.Fatalf("ClassifyError(%q) got %q want %q", tc.err, iss.Code, tc.wantCode)
		}
		rendered := strings.Join([]string{iss.TitleZH, iss.TitleEN, iss.SummaryZH, iss.SummaryEN}, " ")
		for _, canary := range canaries {
			if strings.Contains(rendered, canary) {
				t.Fatalf("LEAK: ClassifyError echoed canary %q into Issue %q", canary, iss.Code)
			}
		}
	}
	if got := ClassifyError(errors.New("unknown random failure")).Code; got != IssueNetworkDisconnected {
		t.Fatalf("unexpected fallback issue code: %q", got)
	}
}

func TestOnboardingStateMachineTCCRestartCapAndAuthIsolation(t *testing.T) {
	now := time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)
	nowFn := func() time.Time { return now }

	// 1. Standard Welcome -> Permissions (denied -> guided -> restart allowed once -> cap blocks 2nd restart).
	m := NewOnboardingMachine(DefaultOnboardingState(), nowFn)
	m.MarkShown()
	if step := m.AdvanceFromWelcome(); step != OnboardingStepPermissions {
		t.Fatalf("expected permissions step, got %q", step)
	}

	deniedPerms := PermissionSnapshot{ScreenRecording: "denied", Microphone: "denied"}
	ok, iss := m.AdvanceFromPermissions("darwin", deniedPerms, true, false)
	if ok || iss == nil || iss.Code != IssueScreenPermissionRestartNeeded {
		t.Fatalf("expected restart-needed issue on darwin after guiding to settings, got ok=%v iss=%+v", ok, iss)
	}

	allowed, iss := m.BeginTCCRestart("darwin")
	if !allowed || iss != nil {
		t.Fatalf("expected first TCC restart allowed, got allowed=%v iss=%+v", allowed, iss)
	}
	if st := m.State(); !st.PendingTCCRestart || st.TCCRestartCount != 1 {
		t.Fatalf("unexpected state after BeginTCCRestart: %+v", st)
	}

	// Second auto-restart MUST be blocked by MaxAutoTCCRestarts=1 cap (prevents infinite relaunch loop).
	allowed2, iss2 := m.BeginTCCRestart("darwin")
	if allowed2 || iss2 == nil || iss2.Code != IssueScreenPermissionRequired {
		t.Fatalf("expected second auto-restart blocked by cap, got allowed=%v iss=%+v", allowed2, iss2)
	}

	// 2. Security invariant (Pi P1-4): --after-tcc-restart flag MUST NEVER grant permission when CheckM1Permission says denied!
	resumed, resIss := m.ApplyStartupResume("darwin", true, deniedPerms)
	if !resumed || resIss == nil || resIss.Code != IssueScreenPermissionRequired {
		t.Fatalf("expected resumed with ScreenPermissionRequired when still denied, got resumed=%v iss=%+v", resumed, resIss)
	}
	if st := m.State(); st.Step != OnboardingStepPermissions || st.PendingTCCRestart {
		t.Fatalf("expected step=permissions and PendingTCCRestart consumed=false, got %+v", st)
	}

	// Idempotent second call with flag=false must be a clean no-op once PendingTCCRestart was consumed.
	if r2, i2 := m.ApplyStartupResume("darwin", false, deniedPerms); r2 || i2 != nil {
		t.Fatalf("expected consumed pending restart to be idempotent no-op, got resumed=%v iss=%+v", r2, i2)
	}

	// 3. Non-darwin strictly ignores --after-tcc-restart and never permits BeginTCCRestart.
	winMachine := NewOnboardingMachine(DefaultOnboardingState(), nowFn)
	if okWin, _ := winMachine.BeginTCCRestart("windows"); okWin {
		t.Fatal("BeginTCCRestart must return false on windows")
	}
	if rWin, iWin := winMachine.ApplyStartupResume("windows", true, deniedPerms); rWin || iWin != nil {
		t.Fatalf("windows must ignore --after-tcc-restart, got resumed=%v iss=%+v", rWin, iWin)
	}

	// 4. Granted Screen Recording + Denied Mic advances to ProviderSetup with advisory Mic issue (never blocks!).
	grantedScreenOnly := PermissionSnapshot{ScreenRecording: "granted", Microphone: "denied"}
	ok, adv := m.AdvanceFromPermissions("darwin", grantedScreenOnly, true, false)
	if !ok || adv == nil || adv.Code != IssueMicPermissionDenied {
		t.Fatalf("expected advance with advisory Mic issue, got ok=%v adv=%+v", ok, adv)
	}
	if m.State().Step != OnboardingStepProviderSetup {
		t.Fatalf("expected ProviderSetup step, got %q", m.State().Step)
	}

	// 5. Skip cloud BYOK -> Practice -> record all 3 sandboxes -> Finish.
	if step := m.AdvanceFromProviderSetup(true); step != OnboardingStepPractice {
		t.Fatalf("expected Practice step, got %q", step)
	}
	m.RecordSandboxResult("flyer_annotate", true)
	m.RecordSandboxResult("guide_finder", true)
	m.RecordSandboxResult("mock_form", false)
	m.RecordSandboxResult("mock_form", true)
	finalSt := m.Finish()
	if !finalSt.Completed || finalSt.Step != OnboardingStepComplete || len(finalSt.CompletedSandboxes) != 3 {
		t.Fatalf("unexpected final onboarding state: %+v", finalSt)
	}
	if finalSt.Funnel.SandboxAttempts != 4 || finalSt.Funnel.SandboxPasses != 3 {
		t.Fatalf("unexpected funnel counters: %+v", finalSt.Funnel)
	}
}
