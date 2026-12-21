package broker

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

func newOpenActionsTestBroker(t *testing.T, tier ApprovalTier) (*SafetyBroker, *hookExecutor, func() []ApprovalPrompt) {
	t.Helper()
	obs := v051ValidObs("sess-v078-open", 0)
	obs.ActiveWindow.Bounds = domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800}

	exec := &hookExecutor{}
	var mu sync.Mutex
	var prompts []ApprovalPrompt
	b, err := NewSafetyBroker(Config{
		SessionID: "sess-v078-open",
		Executor:  exec,
		Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			o := obs
			o.Epoch = p.Epoch
			o.CapturedAt = time.Now()
			return o, nil
		},
		ApprovalSink: func(p ApprovalPrompt) {
			mu.Lock()
			prompts = append(prompts, p)
			mu.Unlock()
		},
		Quiet: NewQuietPeriodGuard(QuietPeriodConfig{}),
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	if err := b.SetApprovalTier(tier); err != nil {
		t.Fatalf("SetApprovalTier(%q): %v", tier, err)
	}
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}
	getPrompts := func() []ApprovalPrompt {
		mu.Lock()
		defer mu.Unlock()
		cp := make([]ApprovalPrompt, len(prompts))
		copy(cp, prompts)
		return cp
	}
	return b, exec, getPrompts
}

func TestV078OpenURLAndOpenAppRelaxedSafeAutoExec(t *testing.T) {
	b, exec, getPrompts := newOpenActionsTestBroker(t, ApprovalTierRelaxedSafe)

	// Normal URLs auto-execute with zero approval popup.
	for i, rawURL := range []string{"  https://google.com  ", "https://github.com/web-casa/divemakeup"} {
		prop := v051Proposal(b.CurrentEpoch(), "act-url-ok-"+string(rune('0'+i)), domain.Action{
			Kind:    domain.ActionOpenURL,
			Text:    rawURL,
			Summary: "Open public website",
		})
		prop.SessionID = "sess-v078-open"
		res, err := b.Propose(context.Background(), prop)
		if err != nil {
			t.Fatalf("Propose(%q) error: %v", rawURL, err)
		}
		if res.ApprovalRequired || res.Outcome != domain.OutcomeVerified {
			t.Fatalf("Propose(%q) expected immediate OutcomeVerified without approval, got %+v", rawURL, res)
		}
		av := b.LastActionVisual()
		if av == nil || av.ActionKind != "open_url" || av.BadgeText != "Open URL" {
			t.Fatalf("unexpected open_url visual badge: %+v", av)
		}
	}

	// Ordinary apps auto-execute under ApprovalTierRelaxedSafe.
	for i, app := range []string{"Safari", "Google Chrome", "Visual Studio Code", "System Settings"} {
		prop := v051Proposal(b.CurrentEpoch(), "act-app-ok-"+string(rune('0'+i)), domain.Action{
			Kind:    domain.ActionOpenApp,
			Text:    "  " + app + "  ",
			Summary: "Open " + app,
		})
		prop.SessionID = "sess-v078-open"
		res, err := b.Propose(context.Background(), prop)
		if err != nil {
			t.Fatalf("Propose app %q error: %v", app, err)
		}
		if res.ApprovalRequired || res.Outcome != domain.OutcomeVerified {
			t.Fatalf("Propose app %q expected immediate OutcomeVerified, got %+v", app, res)
		}
		av := b.LastActionVisual()
		if av == nil || av.ActionKind != "open_app" || av.BadgeText != "Open App" {
			t.Fatalf("unexpected open_app visual badge: %+v", av)
		}
	}

	if gotPrompts := getPrompts(); len(gotPrompts) != 0 {
		t.Fatalf("expected 0 approval prompts for safe URLs/apps, got %d", len(gotPrompts))
	}
	exec.mu.Lock()
	gotCount := len(exec.actions)
	firstURL := exec.actions[0].Text
	firstApp := exec.actions[2].Text
	exec.mu.Unlock()
	if gotCount != 6 || firstURL != "https://google.com" || firstApp != "Safari" {
		t.Fatalf("unexpected executed actions: count=%d firstURL=%q firstApp=%q", gotCount, firstURL, firstApp)
	}
}

func TestV078OpenURLRejectionsAndSensitiveEscalation(t *testing.T) {
	b, exec, getPrompts := newOpenActionsTestBroker(t, ApprovalTierRelaxedSafe)

	// Disallowed schemes, metadata IP, and non-zero TargetPID MUST fail closed.
	badCases := []struct {
		name string
		act  domain.Action
	}{
		{"file_scheme", domain.Action{Kind: domain.ActionOpenURL, Text: "file:///etc/passwd"}},
		{"javascript_scheme", domain.Action{Kind: domain.ActionOpenURL, Text: "javascript:alert(1)"}},
		{"metadata_ip", domain.Action{Kind: domain.ActionOpenURL, Text: "http://169.254.169.254/latest/meta-data/"}},
		{"nonzero_target_pid", domain.Action{Kind: domain.ActionOpenURL, Text: "https://google.com", TargetPID: 42}},
		{"app_path_injection", domain.Action{Kind: domain.ActionOpenApp, Text: "/bin/sh"}},
		{"app_flag_injection", domain.Action{Kind: domain.ActionOpenApp, Text: "--command"}},
	}
	for i, tc := range badCases {
		prop := v051Proposal(b.CurrentEpoch(), "act-bad-"+string(rune('0'+i)), tc.act)
		prop.SessionID = "sess-v078-open"
		res, err := b.Propose(context.Background(), prop)
		if !errors.Is(err, ErrUnsupportedAction) || res.Outcome != domain.OutcomeRejected {
			t.Fatalf("%s: expected ErrUnsupportedAction + OutcomeRejected, got res=%+v err=%v", tc.name, res, err)
		}
	}

	exec.mu.Lock()
	execCount := len(exec.actions)
	exec.mu.Unlock()
	if execCount != 0 {
		t.Fatalf("rejected actions must never reach executor, got %d executions", execCount)
	}

	// Sensitive URLs escalate to L3 isolated approval and NEVER leak query tokens in summary/badge.
	const secretTok = "SUPER_SECRET_OAUTH_TOKEN_9988"
	sensitiveURLs := []string{
		"https://shop.example.com/checkout?token=" + secretTok,
		"https://app.example.com/billing?session=" + secretTok,
		"https://example.com/delete?id=42&secret=" + secretTok,
		"https://example.com/admin?key=" + secretTok,
		"https://accounts.example.com/oauth/authorize?client_secret=" + secretTok,
		"https://accounts.example.com/oauth/" + secretTok,
	}
	for i, u := range sensitiveURLs {
		prop := v051Proposal(b.CurrentEpoch(), "act-sens-url-"+string(rune('0'+i)), domain.Action{
			Kind:    domain.ActionOpenURL,
			Text:    u,
			Summary: "Open link",
		})
		prop.SessionID = "sess-v078-open"
		res, err := b.Propose(context.Background(), prop)
		if err != nil || !res.ApprovalRequired {
			t.Fatalf("sensitive URL %q expected ApprovalRequired, got res=%+v err=%v", u, res, err)
		}
		av := b.LastActionVisual()
		if av == nil || av.BadgeText == "" || strings.Contains(av.BadgeText, secretTok) || strings.Contains(av.BadgeText, "token") {
			t.Fatalf("visual badge leaked URL/query: %+v", av)
		}
		prompts := getPrompts()
		p := prompts[len(prompts)-1]
		if _, sErr := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
			ChallengeID:    p.ChallengeID,
			ChallengeNonce: p.ChallengeNonce,
			Epoch:          p.Epoch,
			Approved:       false,
		}); sErr != nil {
			t.Fatalf("deny pending sensitive URL prompt: %v", sErr)
		}
	}
	for _, p := range getPrompts() {
		if p.EffectiveRisk != domain.RiskL3HighRisk || !p.NeedsHand {
			t.Fatalf("sensitive URL prompt must be L3 + NeedsHand, got %+v", p)
		}
		if strings.Contains(p.Summary, secretTok) || strings.Contains(p.Summary, "?") || !strings.Contains(p.Summary, "/*") {
			t.Fatalf("approval summary leaked path/query tokens or missing /* redaction: %q", p.Summary)
		}
	}

	// Verify canonicalApprovalSummary omits /* on bare or root paths and redacts non-root paths.
	win := domain.WindowIdentity{AppID: "com.apple.Safari"}
	if got := canonicalApprovalSummary(domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com"}, win); got != "open_url https://example.com" {
		t.Fatalf("bare host summary = %q, want %q", got, "open_url https://example.com")
	}
	if got := canonicalApprovalSummary(domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com/"}, win); got != "open_url https://example.com" {
		t.Fatalf("root path summary = %q, want %q", got, "open_url https://example.com")
	}
	if got := canonicalApprovalSummary(domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com/reset-password/" + secretTok}, win); got != "open_url https://example.com/*" {
		t.Fatalf("secret path summary = %q, want %q", got, "open_url https://example.com/*")
	}
}

func TestV078OpenAppHighRiskShellEscalatesToL3Approval(t *testing.T) {
	b, exec, getPrompts := newOpenActionsTestBroker(t, ApprovalTierRelaxedSafe)

	highRiskApps := []string{"Terminal", "iTerm2", "PowerShell", "cmd.exe", "Keychain Access", "1Password", "regedit"}
	for i, app := range highRiskApps {
		prop := v051Proposal(b.CurrentEpoch(), "act-shell-app-"+string(rune('0'+i)), domain.Action{
			Kind:    domain.ActionOpenApp,
			Text:    app,
			Summary: "Launch " + app,
		})
		prop.SessionID = "sess-v078-open"
		res, err := b.Propose(context.Background(), prop)
		if err != nil || !res.ApprovalRequired {
			t.Fatalf("high-risk app %q expected L3 ApprovalRequired (not rejected or auto-exec), got res=%+v err=%v", app, res, err)
		}
		prompts := getPrompts()
		p := prompts[len(prompts)-1]
		if p.EffectiveRisk != domain.RiskL3HighRisk || !p.NeedsHand {
			t.Fatalf("high-risk app %q prompt must require L3 NeedsHand physical approval, got %+v", app, p)
		}
		switch i {
		case 0:
			// Voice approval MUST be forbidden for high-risk shell app (consumes challenge 0).
			if _, vErr := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
				ChallengeID:    p.ChallengeID,
				ChallengeNonce: p.ChallengeNonce,
				Epoch:          p.Epoch,
				Approved:       true,
				Origin:         OriginVoice,
			}); !errors.Is(vErr, ErrVoiceApprovalForbidden) {
				t.Fatalf("expected ErrVoiceApprovalForbidden for %q launch, got %v", app, vErr)
			}
		case 1:
			// Physical pointer approval succeeds for second high-risk app (consumes challenge 1).
			execRes, pErr := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
				ChallengeID:    p.ChallengeID,
				ChallengeNonce: p.ChallengeNonce,
				Epoch:          p.Epoch,
				Approved:       true,
				Origin:         OriginPhysicalPointer,
			})
			if pErr != nil || execRes.Outcome != domain.OutcomeVerified {
				t.Fatalf("expected physical approval to execute %q, got res=%+v err=%v", app, execRes, pErr)
			}
		default:
			if _, dErr := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
				ChallengeID:    p.ChallengeID,
				ChallengeNonce: p.ChallengeNonce,
				Epoch:          p.Epoch,
				Approved:       false,
			}); dErr != nil {
				t.Fatalf("deny pending %q prompt: %v", app, dErr)
			}
		}
	}

	if prompts := getPrompts(); len(prompts) != len(highRiskApps) {
		t.Fatalf("expected %d L3 approval prompts, got %d", len(highRiskApps), len(prompts))
	}
	exec.mu.Lock()
	execCount := len(exec.actions)
	exec.mu.Unlock()
	if execCount != 1 {
		t.Fatalf("expected exactly 1 executed app after 1 physical approval, got %d", execCount)
	}
}
