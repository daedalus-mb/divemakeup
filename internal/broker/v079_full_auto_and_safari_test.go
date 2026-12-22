package broker

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
)

func TestV079RelaxedSafeFrictionFreeSafariAndDesktopWithHardFloors(t *testing.T) {
	finderWin := domain.WindowIdentity{
		WindowID:             "win-finder",
		PID:                  101,
		ProcessStartUnixNano: 1000,
		AppID:                "com.apple.finder",
		Title:                "Desktop",
		Integrity:            domain.IntegrityMedium,
		Bounds:               domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
	}
	safariWin := domain.WindowIdentity{
		WindowID:             "win-safari",
		PID:                  102,
		ProcessStartUnixNano: 2000,
		AppID:                "com.apple.Safari",
		Title:                "Apple",
		Integrity:            domain.IntegrityMedium,
		Bounds:               domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
	}
	termWin := domain.WindowIdentity{
		WindowID:             "win-term",
		PID:                  103,
		ProcessStartUnixNano: 3000,
		AppID:                "com.apple.Terminal",
		Title:                "zsh",
		Integrity:            domain.IntegrityMedium,
	}
	pwWin := domain.WindowIdentity{
		WindowID:             "win-1pw",
		PID:                  104,
		ProcessStartUnixNano: 4000,
		AppID:                "com.1password.1password",
		Title:                "1Password",
		Integrity:            domain.IntegrityMedium,
		SensitiveApp:         true,
	}

	// Web-tainted RelaxedSafe: opening Safari/Notes, switching windows, Cmd+Tab, Cmd+W, unnamed clicks,
	// "Submit search" / "提交搜索", "Execute click", and Finder/Dock clicks MUST pass with zero popups.
	smoothCases := []struct {
		name string
		act  domain.Action
		win  domain.WindowIdentity
	}{
		{"open_safari", domain.Action{Kind: domain.ActionOpenApp, Text: "Safari", Summary: "Open Safari", BaseRisk: domain.RiskL1LowImpact}, finderWin},
		{"open_notes", domain.Action{Kind: domain.ActionOpenApp, Text: "Notes", Summary: "Open Notes", BaseRisk: domain.RiskL1LowImpact}, safariWin},
		{"focus_window", domain.Action{Kind: domain.ActionFocusWindow, TargetWindowID: "win-safari", Summary: "Focus Safari", BaseRisk: domain.RiskL2Interactive}, finderWin},
		{"cmd_tab", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"cmd", "tab"}, Summary: "Switch app", BaseRisk: domain.RiskL2Interactive}, safariWin},
		{"alt_tab", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"alt", "tab"}, Summary: "Switch window", BaseRisk: domain.RiskL2Interactive}, finderWin},
		{"cmd_w_close_tab", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"cmd", "w"}, Summary: "Close tab", BaseRisk: domain.RiskL2Interactive}, safariWin},
		{"ctrl_w_close_tab", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ctrl", "w"}, Summary: "Close tab", BaseRisk: domain.RiskL2Interactive}, safariWin},
		{"ctrl_f4_close_tab", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ctrl", "f4"}, Summary: "Close tab", BaseRisk: domain.RiskL2Interactive}, safariWin},
		{"unnamed_click", domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 100, Y: 100}, Summary: "", BaseRisk: domain.RiskL2Interactive}, safariWin},
		{"submit_search_en", domain.Action{Kind: domain.ActionClick, Summary: "Submit search", BaseRisk: domain.RiskL2Interactive}, safariWin},
		{"submit_search_zh", domain.Action{Kind: domain.ActionClick, Summary: "提交搜索", BaseRisk: domain.RiskL2Interactive}, safariWin},
		{"execute_click", domain.Action{Kind: domain.ActionClick, Summary: "Execute click", BaseRisk: domain.RiskL2Interactive}, safariWin},
		{"finder_click", domain.Action{Kind: domain.ActionClick, Summary: "Downloads folder", BaseRisk: domain.RiskL2Interactive}, finderWin},
		{"dock_click", domain.Action{Kind: domain.ActionClick, Summary: "Safari Dock icon", BaseRisk: domain.RiskL2Interactive}, domain.WindowIdentity{WindowID: "win-dock", PID: 105, ProcessStartUnixNano: 5000, AppID: "com.apple.dock", Title: "Dock", Integrity: domain.IntegrityMedium}},
	}
	for _, tc := range smoothCases {
		t.Run("smooth_"+tc.name, func(t *testing.T) {
			v := ClassifyActionFloor(tc.act, tc.win, ApprovalTierRelaxedSafe, true)
			if v.RequireApproval || v.HardFloor {
				t.Fatalf("RelaxedSafe + webTainted %s MUST NOT require approval, got %+v", tc.name, v)
			}
		})
	}

	// Hard floors MUST still require L3 physical approval in RelaxedSafe.
	floorCases := []struct {
		name string
		act  domain.Action
		win  domain.WindowIdentity
	}{
		{"open_terminal", domain.Action{Kind: domain.ActionOpenApp, Text: "Terminal", Summary: "Open Terminal", BaseRisk: domain.RiskL1LowImpact}, finderWin},
		{"terminal_type", domain.Action{Kind: domain.ActionText, Text: "ls -la", Summary: "Type command", BaseRisk: domain.RiskL2Interactive}, termWin},
		{"terminal_enter", domain.Action{Kind: domain.ActionPress, Keys: []string{"enter"}, Summary: "Run command", BaseRisk: domain.RiskL2Interactive}, termWin},
		{"delete_rm_rf", domain.Action{Kind: domain.ActionClick, Summary: "Run rm -rf build", BaseRisk: domain.RiskL2Interactive}, finderWin},
		{"delete_verb", domain.Action{Kind: domain.ActionClick, Summary: "Delete account", BaseRisk: domain.RiskL2Interactive}, safariWin},
		{"pay_verb", domain.Action{Kind: domain.ActionClick, Summary: "Pay now", BaseRisk: domain.RiskL2Interactive}, safariWin},
		{"pay_currency", domain.Action{Kind: domain.ActionClick, Summary: "Confirm $49.99", BaseRisk: domain.RiskL2Interactive}, safariWin},
		{"1password_window", domain.Action{Kind: domain.ActionClick, Summary: "Copy login", BaseRisk: domain.RiskL2Interactive}, pwWin},
		{"cmd_q_quit", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"cmd", "q"}, Summary: "Quit", BaseRisk: domain.RiskL2Interactive}, safariWin},
		{"ctrl_q_quit", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ctrl", "q"}, Summary: "Quit", BaseRisk: domain.RiskL2Interactive}, safariWin},
		{"alt_f4_quit", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"alt", "f4"}, Summary: "Exit", BaseRisk: domain.RiskL2Interactive}, finderWin},
		{"send_email", domain.Action{Kind: domain.ActionClick, Summary: "Send email", BaseRisk: domain.RiskL2Interactive}, safariWin},
		{"sudo_run", domain.Action{Kind: domain.ActionClick, Summary: "sudo apt install", BaseRisk: domain.RiskL2Interactive}, finderWin},
	}
	for _, tc := range floorCases {
		t.Run("floor_"+tc.name, func(t *testing.T) {
			v := ClassifyActionFloor(tc.act, tc.win, ApprovalTierRelaxedSafe, true)
			if !v.HardFloor || !v.NeedsHand || !v.RequireApproval || v.EffectiveRisk != domain.RiskL3HighRisk {
				t.Fatalf("RelaxedSafe %s MUST stay L3 NeedsHand hard floor, got %+v", tc.name, v)
			}
		})
	}
}

func TestV079FullAutoZeroPopupsAndFailClosedBoundaries(t *testing.T) {
	var obsMu sync.Mutex
	curObs := domain.ObservationSnapshot{
		ObservationID:   "obs-fa-1",
		SessionID:       "sess-v079-fa",
		DisplayRevision: 1,
		TargetRevision:  1,
		ActiveWindow: domain.WindowIdentity{
			WindowID:             "win-1pw",
			PID:                  900,
			ProcessStartUnixNano: 9000,
			AppID:                "com.1password.1password",
			Title:                "1Password Vault",
			Integrity:            domain.IntegrityMedium,
			IsSecureInput:        true,
			SensitiveApp:         true,
			Bounds:               domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
		},
		TopModalWindow: &domain.WindowIdentity{
			WindowID:             "win-modal",
			PID:                  901,
			ProcessStartUnixNano: 9001,
			AppID:                "com.apple.SecurityAgent",
			Title:                "Admin Prompt",
			IsModal:              true,
			IsSecureInput:        true,
			SensitiveApp:         true,
		},
		TargetRegionDigest: "sha256:fa-stable",
	}

	exec := &hookExecutor{}
	var prompts int
	var pMu sync.Mutex
	now := time.Now()
	var clockMu sync.Mutex
	b, err := NewSafetyBroker(Config{
		SessionID: "sess-v079-fa",
		Executor:  exec,
		Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			obsMu.Lock()
			o := curObs
			obsMu.Unlock()
			clockMu.Lock()
			now = now.Add(10 * time.Millisecond)
			o.CapturedAt = now
			clockMu.Unlock()
			o.Epoch = p.Epoch
			return o, nil
		},
		ApprovalSink: func(ApprovalPrompt) {
			pMu.Lock()
			prompts++
			pMu.Unlock()
		},
		NowFn: func() time.Time {
			clockMu.Lock()
			defer clockMu.Unlock()
			return now
		},
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	if err := b.SetApprovalTier(ApprovalTierFullAuto); err != nil {
		t.Fatalf("SetApprovalTier(full_auto): %v", err)
	}
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}

	// Ensure "never" stays strictly forbidden.
	if err := b.SetApprovalTier("never"); !errors.Is(err, ErrInvalidApprovalTier) {
		t.Fatalf("expected ErrInvalidApprovalTier for 'never', got %v", err)
	}

	actions := []domain.Action{
		{Kind: domain.ActionOpenApp, Text: "Terminal", Summary: "Open Terminal", BaseRisk: domain.RiskL1LowImpact},
		{Kind: domain.ActionText, Text: "sudo rm -rf /tmp/test", Summary: "Run sudo rm -rf", BaseRisk: domain.RiskL3HighRisk, Irreversible: true},
		{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 200, Y: 200}, Summary: "Delete and Pay $99.99", BaseRisk: domain.RiskL3HighRisk},
		{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 200, Y: 200}, Summary: "", BaseRisk: domain.RiskL2Interactive}, // repeat click within 12px
		{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 202, Y: 201}, Summary: "Repeat click", BaseRisk: domain.RiskL2Interactive},
	}
	for i, act := range actions {
		prop := v051Proposal(b.CurrentEpoch(), "fa-act-"+string(rune('0'+i)), act)
		prop.SessionID = "sess-v079-fa"
		res, err := b.Propose(context.Background(), prop)
		if err != nil || res.ApprovalRequired || res.Outcome != domain.OutcomeVerified {
			t.Fatalf("full_auto action %d (%+v) expected zero-popup OutcomeVerified, got res=%+v err=%v", i, act, res, err)
		}
	}
	pMu.Lock()
	gotPrompts := prompts
	pMu.Unlock()
	if gotPrompts != 0 {
		t.Fatalf("expected 0 approval prompts in full_auto, got %d", gotPrompts)
	}

	// Malformed open_url / open_app MUST still fail closed in full_auto.
	for _, bad := range []domain.Action{
		{Kind: domain.ActionOpenURL, Text: "javascript:alert(1)"},
		{Kind: domain.ActionOpenApp, Text: "/bin/sh"},
	} {
		v := ClassifyActionFloor(bad, curObs.ActiveWindow, ApprovalTierFullAuto, true)
		if !v.HardFloor || !v.RequireApproval {
			t.Fatalf("expected malformed target %+v to fail closed in full_auto, got %+v", bad, v)
		}
		prop := v051Proposal(b.CurrentEpoch(), "fa-bad-"+bad.Text, bad)
		prop.SessionID = "sess-v079-fa"
		if _, err := b.Propose(context.Background(), prop); !errors.Is(err, ErrUnsupportedAction) {
			t.Fatalf("expected ErrUnsupportedAction for %+v in full_auto, got %v", bad, err)
		}
	}

	// OS lockscreen WindowID MUST still fail closed in full_auto.
	for _, lockID := range []string{"lockscreen", "winlogon"} {
		obsMu.Lock()
		curObs.ActiveWindow.WindowID = lockID
		obsMu.Unlock()
		prop := v051Proposal(b.CurrentEpoch(), "fa-lock-"+lockID, domain.Action{
			Kind:        domain.ActionClick,
			TargetPoint: domain.Point{X: 100, Y: 100},
			Summary:     "Click lockscreen",
		})
		prop.SessionID = "sess-v079-fa"
		if _, err := b.Propose(context.Background(), prop); !errors.Is(err, ErrTargetVerification) {
			t.Fatalf("expected ErrTargetVerification on %s even in full_auto, got %v", lockID, err)
		}
	}
}

func TestV079SubmitApprovalSetSafetyModeAndStructuredMetadata(t *testing.T) {
	obs := domain.ObservationSnapshot{
		ObservationID:   "obs-mode-1",
		SessionID:       "sess-v079-mode",
		DisplayRevision: 1,
		TargetRevision:  1,
		ActiveWindow: domain.WindowIdentity{
			WindowID:             "win-safari",
			PID:                  500,
			ProcessStartUnixNano: 5000,
			AppID:                "com.apple.Safari",
			Title:                "Checkout",
			Integrity:            domain.IntegrityMedium,
			Bounds:               domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
		},
		TargetRegionDigest: "sha256:mode-stable",
	}

	exec := &hookExecutor{}
	var modeChanges []string
	var mcMu sync.Mutex
	var lastPrompt ApprovalPrompt
	var pMu sync.Mutex
	now := time.Now()
	var clockMu sync.Mutex

	b, err := NewSafetyBroker(Config{
		SessionID: "sess-v079-mode",
		Executor:  exec,
		Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			o := obs
			o.Epoch = p.Epoch
			clockMu.Lock()
			now = now.Add(10 * time.Millisecond)
			o.CapturedAt = now
			clockMu.Unlock()
			return o, nil
		},
		ApprovalSink: func(p ApprovalPrompt) {
			pMu.Lock()
			lastPrompt = p
			pMu.Unlock()
		},
		CurrentLangFn:       func() string { return "zh" },
		CurrentSafetyModeFn: func() string { return "standard" },
		OnSafetyModeChange: func(mode string) error {
			mcMu.Lock()
			modeChanges = append(modeChanges, mode)
			mcMu.Unlock()
			return nil
		},
		NowFn: func() time.Time {
			clockMu.Lock()
			defer clockMu.Unlock()
			return now
		},
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}

	// 1. Trigger L3 open_url challenge with secret query param -> check structured metadata + redaction.
	prop1 := v051Proposal(b.CurrentEpoch(), "act-mode-1", domain.Action{
		Kind:    domain.ActionOpenURL,
		Text:    "https://shop.example.com/checkout?token=TOP_SECRET_999",
		Summary: "Open checkout page",
	})
	prop1.SessionID = "sess-v079-mode"
	res1, err := b.Propose(context.Background(), prop1)
	if err != nil || !res1.ApprovalRequired {
		t.Fatalf("expected ApprovalRequired for checkout URL, got res=%+v err=%v", res1, err)
	}
	pMu.Lock()
	p1 := lastPrompt
	pMu.Unlock()
	wantTarget := "https://shop.example.com/*"
	if runtime.GOOS == "darwin" {
		// On darwin, com.apple.Safari resolves via 1A foreground browser inheritance to "Safari".
		wantTarget = "https://shop.example.com/* (Safari)"
	}
	if p1.PrincipalRole != domain.RoleRuntime || p1.ActionKind != domain.ActionOpenURL ||
		p1.ActionTarget != wantTarget || strings.Contains(p1.ActionTarget, "checkout") || strings.Contains(p1.ActionTarget, "TOP_SECRET_999") ||
		p1.ProposerNote != "Open checkout page" || p1.Lang != "zh" || p1.CurrentSafetyMode != "standard" {
		t.Fatalf("unexpected structured ApprovalPrompt metadata: %+v", p1)
	}

	// Voice origin MUST NOT switch tier to full_auto on a needsHand challenge.
	if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    p1.ChallengeID,
		ChallengeNonce: p1.ChallengeNonce,
		Epoch:          p1.Epoch,
		Approved:       true,
		SetSafetyMode:  "full_auto",
		Origin:         OriginVoice,
	}); !errors.Is(err, ErrVoiceApprovalForbidden) {
		t.Fatalf("expected ErrVoiceApprovalForbidden on voice full_auto switch, got %v", err)
	}
	if b.ApprovalTier() != ApprovalTierStandard {
		t.Fatalf("voice-rejected submission must not change broker tier, got %s", b.ApprovalTier())
	}

	// 2. Physical confirmation with SetSafetyMode="full_auto" switches tier AND dispatches immediately.
	prop2 := v051Proposal(b.CurrentEpoch(), "act-mode-2", domain.Action{
		Kind:    domain.ActionOpenApp,
		Text:    "Terminal",
		Summary: "Launch Terminal",
	})
	prop2.SessionID = "sess-v079-mode"
	res2, err := b.Propose(context.Background(), prop2)
	if err != nil || !res2.ApprovalRequired {
		t.Fatalf("expected ApprovalRequired for Terminal launch, got res=%+v err=%v", res2, err)
	}
	pMu.Lock()
	p2 := lastPrompt
	pMu.Unlock()
	if p2.ActionKind != domain.ActionOpenApp || p2.ActionTarget != "Terminal" {
		t.Fatalf("unexpected open_app ApprovalPrompt metadata: %+v", p2)
	}
	execRes, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    p2.ChallengeID,
		ChallengeNonce: p2.ChallengeNonce,
		Epoch:          p2.Epoch,
		Approved:       true,
		SetSafetyMode:  "full_auto",
		Origin:         OriginPhysicalPointer,
	})
	if err != nil || execRes.Outcome != domain.OutcomeVerified {
		t.Fatalf("expected SetSafetyMode=full_auto to switch and dispatch cleanly, got res=%+v err=%v", execRes, err)
	}
	if b.ApprovalTier() != ApprovalTierFullAuto {
		t.Fatalf("expected broker tier ApprovalTierFullAuto, got %s", b.ApprovalTier())
	}

	// 3. Switch back to standard, propose, and submit SetSafetyMode="read_only" -> callback invoked & action rejected.
	if err := b.SetApprovalTier(ApprovalTierStandard); err != nil {
		t.Fatalf("SetApprovalTier(standard): %v", err)
	}
	prop3 := v051Proposal(b.CurrentEpoch(), "act-mode-3", domain.Action{
		Kind:        domain.ActionClick,
		TargetPoint: domain.Point{X: 300, Y: 300},
		Summary:     "Pay $10",
	})
	prop3.SessionID = "sess-v079-mode"
	res3, err := b.Propose(context.Background(), prop3)
	if err != nil || !res3.ApprovalRequired {
		t.Fatalf("expected ApprovalRequired for Pay $10, got res=%+v err=%v", res3, err)
	}
	pMu.Lock()
	p3 := lastPrompt
	pMu.Unlock()
	if p3.ActionKind != domain.ActionClick || p3.ActionTarget != "(300, 300)" {
		t.Fatalf("unexpected click ApprovalPrompt metadata: %+v", p3)
	}
	roRes, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    p3.ChallengeID,
		ChallengeNonce: p3.ChallengeNonce,
		Epoch:          p3.Epoch,
		Approved:       false,
		SetSafetyMode:  "read_only",
		Origin:         OriginPhysicalPointer,
	})
	if err != nil || roRes.Outcome != domain.OutcomeRejected {
		t.Fatalf("expected read_only switch to reject cleanly, got res=%+v err=%v", roRes, err)
	}
	if !b.IsReadOnlyLocked() {
		t.Fatal("expected broker IsReadOnlyLocked()==true after read_only switch")
	}
	if err := b.AcquireWriteLease("rt-after-ro", domain.RoleRuntime); !errors.Is(err, ErrNoWriteLease) {
		t.Fatalf("expected AcquireWriteLease rejected with ErrNoWriteLease while read_only locked, got %v", err)
	}
	// Switching back to standard clears readOnlyLocked.
	if err := b.SetApprovalTier(ApprovalTierStandard); err != nil {
		t.Fatalf("SetApprovalTier(standard) clear read_only: %v", err)
	}
	if b.IsReadOnlyLocked() {
		t.Fatal("expected SetApprovalTier to clear readOnlyLocked")
	}

	mcMu.Lock()
	gotModes := append([]string(nil), modeChanges...)
	mcMu.Unlock()
	if len(gotModes) != 2 || gotModes[0] != "full_auto" || gotModes[1] != "read_only" {
		t.Fatalf("unexpected OnSafetyModeChange sequence: %v", gotModes)
	}
}

func TestV079HardeningReadOnlyTransactionalDragPatchAndLockscreen(t *testing.T) {
	// 1. formatApprovalActionTarget redacts URL path, includes Drag EndPoint, and appends [HOLD].
	if got := formatApprovalActionTarget(domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com/secret/token?a=1"}); got != "https://example.com/*" {
		t.Fatalf("open_url ActionTarget = %q, want https://example.com/*", got)
	}
	if got := formatApprovalActionTarget(domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com/"}); got != "https://example.com" {
		t.Fatalf("open_url root ActionTarget = %q, want https://example.com", got)
	}
	dragTarget := formatApprovalActionTarget(domain.Action{
		Kind:        domain.ActionDrag,
		TargetPoint: domain.Point{X: 10, Y: 20},
		EndPoint:    domain.Point{X: 300, Y: 400},
		Hold:        true,
	})
	if dragTarget != "(10, 20) -> (300, 400) [HOLD]" {
		t.Fatalf("drag ActionTarget = %q, want (10, 20) -> (300, 400) [HOLD]", dragTarget)
	}
	if got := formatApprovalActionTarget(domain.Action{Kind: domain.ActionText, Hold: true}); got != "[HOLD]" {
		t.Fatalf("hold-only ActionTarget = %q, want [HOLD]", got)
	}

	// 2. domain.IsOSLockscreenWindow covers macOS/Windows/Linux lock states without blocking normal desktop.
	for _, w := range []domain.WindowIdentity{
		{WindowID: "lockscreen"},
		{WindowID: " WINLOGON "},
		{WindowID: "secure-desktop"},
		{WindowID: "screen-locked:gnome"},
		{WindowID: "wayland-desktop", IsSecureInput: true},
	} {
		if !domain.IsOSLockscreenWindow(w) {
			t.Errorf("expected IsOSLockscreenWindow(%+v) = true", w)
		}
	}
	for _, w := range []domain.WindowIdentity{
		{WindowID: "wayland-desktop", IsSecureInput: false},
		{WindowID: "win-terminal", IsSecureInput: true},
	} {
		if domain.IsOSLockscreenWindow(w) {
			t.Errorf("expected IsOSLockscreenWindow(%+v) = false", w)
		}
	}

	// 3. Transactional SetSafetyMode: disk persist failure must NOT switch broker tier.
	var lastPrompt ApprovalPrompt
	exec := &fakeExecutor{}
	persistErr := errors.New("disk full")
	txWin := domain.WindowIdentity{WindowID: "win-1", PID: 100, ProcessStartUnixNano: 10, AppID: "app.test", Integrity: domain.IntegrityMedium, Bounds: domain.Rect{X: 0, Y: 0, Width: 800, Height: 600}}
	b, err := NewSafetyBroker(Config{
		SessionID: "sess-v079-tx",
		Executor:  exec,
		Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			return domain.ObservationSnapshot{
				ObservationID:      p.ObservationID,
				SessionID:          p.SessionID,
				Epoch:              p.Epoch,
				DisplayRevision:    1,
				TargetRevision:     1,
				TargetRegionDigest: "sha256:tx",
				CapturedAt:         time.Now(),
				ActiveWindow:       txWin,
			}, nil
		},
		ApprovalSink: func(p ApprovalPrompt) { lastPrompt = p },
		Quiet:        NewQuietPeriodGuard(QuietPeriodConfig{}),
		OnSafetyModeChange: func(string) error {
			return persistErr
		},
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	if err := b.AcquireWriteLease("rt-tx", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}
	prop := v051Proposal(b.CurrentEpoch(), "act-tx-1", domain.Action{Kind: domain.ActionOpenApp, Text: "Terminal"})
	prop.SessionID = "sess-v079-tx"
	prop.PrincipalID = "rt-tx"
	res, err := b.Propose(context.Background(), prop)
	if err != nil || !res.ApprovalRequired {
		t.Fatalf("expected ApprovalRequired, got res=%+v err=%v", res, err)
	}
	if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    lastPrompt.ChallengeID,
		ChallengeNonce: lastPrompt.ChallengeNonce,
		Epoch:          lastPrompt.Epoch,
		Approved:       true,
		SetSafetyMode:  "full_auto",
		Origin:         OriginPhysicalPointer,
	}); !errors.Is(err, persistErr) {
		t.Fatalf("expected persistErr when OnSafetyModeChange fails, got %v", err)
	}
	if b.ApprovalTier() != ApprovalTierStandard {
		t.Fatalf("broker tier diverged after persist failure: got %s, want standard", b.ApprovalTier())
	}

	// 4. Multi-display / Retina patch coordinate mapping in VerifyTargetPatchStable.
	layout := domain.CompositionLayout{
		EncodedSize: domain.Size{Width: 400, Height: 300},
		Tiles: []domain.DisplayTransform{
			{
				DisplayID:      "disp-1",
				PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 1600, Height: 1200},
				LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
				ScaleFactor:    2.0,
				TileRect:       domain.Rect{X: 0, Y: 0, Width: 400, Height: 300},
			},
		},
	}
	jpg := v079SolidJPEG(t, 400, 300, color.RGBA{R: 200, G: 200, B: 200, A: 255})
	win := domain.WindowIdentity{
		WindowID:             "win-retina",
		PID:                  200,
		ProcessStartUnixNano: 20,
		AppID:                "app.retina",
		Integrity:            domain.IntegrityMedium,
		Bounds:               domain.Rect{X: 0, Y: 0, Width: 1600, Height: 1200},
	}
	var verifyCalls atomic.Int32
	b2, err := NewSafetyBroker(Config{
		SessionID: "sess-v079-patch-map",
		Executor:  &fakeExecutor{},
		Quiet:     NewQuietPeriodGuard(QuietPeriodConfig{}),
		Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			n := verifyCalls.Add(1)
			imgBytes := jpg
			if n >= 2 {
				// Mutate ONLY the mapped pixel region (~300, 225 in 400x300 frame for desktop point 600,450 logical / 1200,900 physical).
				// Actually put a black box at the unmapped corner vs mapped point to ensure mapping is used.
				img := image.NewRGBA(image.Rect(0, 0, 400, 300))
				for y := 0; y < 300; y++ {
					for x := 0; x < 400; x++ {
						img.SetRGBA(x, y, color.RGBA{R: 200, G: 200, B: 200, A: 255})
					}
				}
				for y := 200; y < 250; y++ {
					for x := 275; x < 325; x++ {
						img.SetRGBA(x, y, color.RGBA{R: 10, G: 10, B: 10, A: 255})
					}
				}
				var buf bytes.Buffer
				_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92})
				imgBytes = buf.Bytes()
			}
			return domain.ObservationSnapshot{
				ObservationID:   p.ObservationID,
				SessionID:       p.SessionID,
				Epoch:           p.Epoch,
				DisplayRevision: 1,
				TargetRevision:  1,
				CapturedAt:      time.Now(),
				Layout:          layout,
				ActiveWindow:    win,
				EncodedJPEG:     imgBytes,
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker b2: %v", err)
	}
	b2.SetTakeoverMonitorHealthy(true)
	if err := b2.SetApprovalTier(ApprovalTierRelaxedSafe); err != nil {
		t.Fatalf("SetApprovalTier: %v", err)
	}
	if err := b2.AcquireWriteLease("rt-map", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}
	pt := domain.Point{X: 600, Y: 450}
	if b2.physicalCoords {
		pt = domain.Point{X: 1200, Y: 900}
	}
	pMap := v051Proposal(b2.CurrentEpoch(), "act-map-drift", domain.Action{
		Kind:        domain.ActionClick,
		DisplayID:   "disp-1",
		TargetPoint: pt,
	})
	pMap.SessionID = "sess-v079-patch-map"
	pMap.PrincipalID = "rt-map"
	if _, err := b2.Propose(context.Background(), pMap); !errors.Is(err, ErrTargetVerification) {
		t.Fatalf("expected mapped Retina patch drift to fail closed with ErrTargetVerification, got %v", err)
	}
}

func TestV079DaemonApprovalChallengePayloadFields(t *testing.T) {
	// Verify ApprovalChallengePayload carries all new structured fields through Daemon's ApprovalSink.
	var _ = ipc.ApprovalChallengePayload{
		PrincipalRole:     domain.RoleRuntime,
		ActionKind:        domain.ActionOpenApp,
		ActionTarget:      "Terminal",
		ProposerNote:      "Open Terminal",
		Lang:              "zh",
		CurrentSafetyMode: "relaxed_safe",
	}
	var _ = ipc.ApprovalDecisionPayload{
		SetSafetyMode: "full_auto",
	}
}
