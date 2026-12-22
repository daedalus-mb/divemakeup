package broker

import (
	"context"
	"errors"
	"net"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
)

func hostBrowserAliasAndCanonical(t *testing.T) (alias, canonical, altCanonical string) {
	t.Helper()
	switch runtime.GOOS {
	case "darwin":
		return "com.apple.Safari", "Safari", "Google Chrome"
	case "windows":
		return "chrome", "chrome.exe", "msedge.exe"
	default:
		return "chrome", "google-chrome", "firefox"
	}
}

func TestV0712OpenURLWindowLockBlocksEvenOnLockedBrowserWindow(t *testing.T) {
	ctx := context.Background()
	_, canonical, _ := hostBrowserAliasAndCanonical(t)
	lockedWin := domain.WindowIdentity{
		WindowID:             "win-lock-1",
		PID:                  4242,
		ProcessStartUnixNano: 777,
		AppID:                canonical,
		BundleID:             canonical,
		Bounds:               domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
		Integrity:            domain.IntegrityMedium,
	}
	b, exec, _ := newDesktopTestBroker(t, ApprovalTierRelaxedSafe, func() domain.ObservationSnapshot {
		return desktopObs(1, 1, 1, lockedWin, nil)
	})
	if _, err := b.SetWindowLock(ctx, true); err != nil {
		t.Fatalf("SetWindowLock: %v", err)
	}
	_, err := b.Propose(ctx, domain.ActionProposal{
		SessionID:       "s-desktop",
		Epoch:           b.CurrentEpoch(),
		PrincipalID:     "rt-1",
		PrincipalRole:   domain.RoleRuntime,
		ActionID:        "lock-open-url-same-browser",
		DisplayRevision: 1,
		TargetRevision:  1,
		Action:          domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com", App: canonical},
	})
	if !errors.Is(err, ErrWindowLockActionOutsideScope) {
		t.Fatalf("expected ErrWindowLockActionOutsideScope even on locked browser window, got %v", err)
	}
	if len(exec.executed) != 0 {
		t.Fatalf("executor must not run when window lock is active, got %d", len(exec.executed))
	}
}

func TestV0712OpenURLAppValidationAndCanonicalization(t *testing.T) {
	ctx := context.Background()
	alias, canonical, _ := hostBrowserAliasAndCanonical(t)
	b, exec, _ := newOpenActionsTestBroker(t, ApprovalTierRelaxedSafe)

	// 1. Non-open_url actions MUST reject non-empty App fail-closed.
	for i, act := range []domain.Action{
		{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 10, Y: 10}, App: canonical},
		{Kind: domain.ActionOpenApp, Text: canonical, App: canonical},
		{Kind: domain.ActionText, Text: "hello", App: canonical},
	} {
		prop := v051Proposal(b.CurrentEpoch(), "app-non-url-"+string(rune('a'+i)), act)
		prop.SessionID = "sess-v078-open"
		if _, err := b.Propose(ctx, prop); !errors.Is(err, ErrUnsupportedAction) {
			t.Fatalf("%s: expected ErrUnsupportedAction for non-empty App, got %v", act.Kind, err)
		}
	}

	// 2. Disallowed/non-browser App MUST reject fail-closed.
	for i, badApp := range []string{"Terminal", "/usr/bin/chrome", "--remote-debugging-port=9222", "NotABrowserApp"} {
		prop := v051Proposal(b.CurrentEpoch(), "bad-browser-"+string(rune('a'+i)), domain.Action{
			Kind: domain.ActionOpenURL,
			Text: "https://example.com",
			App:  badApp,
		})
		prop.SessionID = "sess-v078-open"
		if _, err := b.Propose(ctx, prop); !errors.Is(err, ErrUnsupportedAction) {
			t.Fatalf("bad browser %q: expected ErrUnsupportedAction, got %v", badApp, err)
		}
	}

	// 3. Alias canonicalizes to host OS canonical browser target before execution.
	prop := v051Proposal(b.CurrentEpoch(), "canon-browser-ok", domain.Action{
		Kind: domain.ActionOpenURL,
		Text: "https://google.com",
		App:  alias,
	})
	prop.SessionID = "sess-v078-open"
	res, err := b.Propose(ctx, prop)
	if err != nil || res.Outcome != domain.OutcomeVerified {
		t.Fatalf("expected canonicalized open_url to succeed, got res=%+v err=%v", res, err)
	}
	exec.mu.Lock()
	defer exec.mu.Unlock()
	if len(exec.actions) != 1 || exec.actions[0].App != canonical {
		t.Fatalf("expected executed App=%q, got %+v", canonical, exec.actions)
	}
}

func TestV0712ForegroundBrowserInheritanceAndDriftGuard(t *testing.T) {
	ctx := context.Background()
	_, canonical, altCanonical := hostBrowserAliasAndCanonical(t)

	var mu sync.Mutex
	curApp := canonical
	callCount := 0
	exec := &hookExecutor{}
	var prompts []ApprovalPrompt
	b, err := NewSafetyBroker(Config{
		SessionID: "sess-v0712-fg",
		Executor:  exec,
		Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			mu.Lock()
			callCount++
			app := curApp
			mu.Unlock()
			o := v051ValidObs("sess-v0712-fg", 0)
			o.Epoch = p.Epoch
			o.CapturedAt = time.Now()
			o.ActiveWindow.AppID = "spoofed-wm-class"
			o.ActiveWindow.BundleID = app
			o.ActiveWindow.Bounds = domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800}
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
	if err := b.SetApprovalTier(ApprovalTierRelaxedSafe); err != nil {
		t.Fatalf("SetApprovalTier: %v", err)
	}
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}

	// 1. Omitting App inherits verified foreground BundleID browser even when AppID is spoofed.
	prop := v051Proposal(b.CurrentEpoch(), "fg-inherit-ok", domain.Action{
		Kind: domain.ActionOpenURL,
		Text: "https://example.com",
	})
	prop.SessionID = "sess-v0712-fg"
	res, err := b.Propose(ctx, prop)
	if err != nil || res.Outcome != domain.OutcomeVerified {
		t.Fatalf("expected foreground inheritance success, got res=%+v err=%v", res, err)
	}
	exec.mu.Lock()
	gotApp := exec.actions[0].App
	exec.mu.Unlock()
	if gotApp != canonical {
		t.Fatalf("expected inherited App=%q, got %q", canonical, gotApp)
	}

	// 2. If focus drifts to a DIFFERENT browser between propose and dispatch, fail closed!
	mu.Lock()
	callCount = 0
	curApp = canonical
	mu.Unlock()
	// Swap verifier briefly via a fresh broker whose second call switches browser.
	b2Exec := &hookExecutor{}
	var calls2 int
	b2, err := NewSafetyBroker(Config{
		SessionID: "sess-v0712-drift",
		Executor:  b2Exec,
		Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			mu.Lock()
			calls2++
			c := calls2
			mu.Unlock()
			o := v051ValidObs("sess-v0712-drift", 0)
			o.Epoch = p.Epoch
			o.CapturedAt = time.Now()
			if c == 1 {
				o.ActiveWindow.BundleID = canonical
			} else {
				o.ActiveWindow.BundleID = altCanonical
			}
			o.ActiveWindow.Bounds = domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800}
			return o, nil
		},
		Quiet: NewQuietPeriodGuard(QuietPeriodConfig{}),
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker b2: %v", err)
	}
	b2.SetTakeoverMonitorHealthy(true)
	_ = b2.SetApprovalTier(ApprovalTierRelaxedSafe)
	_ = b2.AcquireWriteLease("rt-1", domain.RoleRuntime)

	prop2 := v051Proposal(b2.CurrentEpoch(), "fg-drift-fail", domain.Action{
		Kind: domain.ActionOpenURL,
		Text: "https://example.com",
	})
	prop2.SessionID = "sess-v0712-drift"
	_, err = b2.Propose(ctx, prop2)
	if !errors.Is(err, ErrTargetVerification) || !strings.Contains(err.Error(), "target browser focus drifted before dispatch") {
		t.Fatalf("expected target browser focus drift rejection, got %v", err)
	}
	b2Exec.mu.Lock()
	defer b2Exec.mu.Unlock()
	if len(b2Exec.actions) != 0 {
		t.Fatalf("executor must not run after browser focus drift, got %d", len(b2Exec.actions))
	}
}

func TestV0712RiskPolicyAndApprovalFormatting(t *testing.T) {
	_, canonical, altCanonical := hostBrowserAliasAndCanonical(t)
	win := domain.WindowIdentity{
		WindowID:             "w1",
		PID:                  101,
		ProcessStartUnixNano: 555,
		AppID:                canonical,
		BundleID:             canonical,
		Integrity:            domain.IntegrityMedium,
	}

	// FullAuto rejects non-open_url App and invalid open_url browser target.
	if v := ClassifyActionFloor(domain.Action{Kind: domain.ActionClick, App: canonical}, win, ApprovalTierFullAuto, false); !v.RequireApproval || v.FloorCategory != "invalid_open_url" {
		t.Fatalf("FullAuto must reject non-open_url App, got %+v", v)
	}
	if v := ClassifyActionFloor(domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com", App: "Terminal"}, win, ApprovalTierFullAuto, false); !v.RequireApproval || v.FloorCategory != "invalid_open_url" {
		t.Fatalf("FullAuto must reject shell App on open_url, got %+v", v)
	}

	// Standard + webTainted escalates cross-browser open_url, but NOT same-browser open_url.
	cross := ClassifyActionFloor(domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com", App: altCanonical}, win, ApprovalTierStandard, true)
	if !cross.HardFloor || cross.FloorCategory != "web_tainted_escalation" {
		t.Fatalf("Standard+webTainted must escalate cross-browser open_url, got %+v", cross)
	}
	same := ClassifyActionFloor(domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com", App: canonical}, win, ApprovalTierStandard, true)
	if same.FloorCategory == "web_tainted_escalation" {
		t.Fatalf("Standard+webTainted must not treat same-browser open_url as cross-boundary, got %+v", same)
	}

	// RelaxedSafe keeps 0-popup parity for non-sensitive cross-browser open_url.
	rel := ClassifyActionFloor(domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com", App: altCanonical}, win, ApprovalTierRelaxedSafe, true)
	if rel.RequireApproval {
		t.Fatalf("RelaxedSafe should allow non-sensitive cross-browser open_url without popup, got %+v", rel)
	}

	// Approval target & summary include browser target while preserving path redaction.
	act := domain.Action{Kind: domain.ActionOpenURL, Text: "https://google.com/secret?token=abc", App: canonical}
	wantTarget := "https://google.com/* (" + canonical + ")"
	if got := formatApprovalActionTarget(act); got != wantTarget {
		t.Fatalf("formatApprovalActionTarget = %q, want %q", got, wantTarget)
	}
	wantSummary := `open_url https://google.com/* in "` + canonical + `"`
	if got := canonicalApprovalSummary(act, win); got != wantSummary {
		t.Fatalf("canonicalApprovalSummary = %q, want %q", got, wantSummary)
	}
}

func TestV0712DisableBrowserInheritanceAndUntrustedBundle(t *testing.T) {
	ctx := context.Background()
	_, canonical, _ := hostBrowserAliasAndCanonical(t)

	exec := &hookExecutor{}
	b, err := NewSafetyBroker(Config{
		SessionID: "sess-v0712-noinherit",
		Executor:  exec,
		Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			o := v051ValidObs("sess-v0712-noinherit", 0)
			o.Epoch = p.Epoch
			o.CapturedAt = time.Now()
			o.ActiveWindow.AppID = canonical
			o.ActiveWindow.BundleID = canonical
			o.ActiveWindow.Bounds = domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800}
			return o, nil
		},
		Quiet: NewQuietPeriodGuard(QuietPeriodConfig{}),
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	if err := b.SetApprovalTier(ApprovalTierRelaxedSafe); err != nil {
		t.Fatalf("SetApprovalTier: %v", err)
	}
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}

	// (a) Foreground browser active + DisableBrowserInheritance: true -> executes App == "" (no inheritance).
	prop := v051Proposal(b.CurrentEpoch(), "no-inherit-ok", domain.Action{
		Kind:                      domain.ActionOpenURL,
		Text:                      "https://example.com",
		DisableBrowserInheritance: true,
	})
	prop.SessionID = "sess-v0712-noinherit"
	res, err := b.Propose(ctx, prop)
	if err != nil || res.Outcome != domain.OutcomeVerified {
		t.Fatalf("expected DisableBrowserInheritance open_url success, got res=%+v err=%v", res, err)
	}
	exec.mu.Lock()
	if len(exec.actions) != 1 || exec.actions[0].App != "" {
		t.Fatalf("expected executed App=\"\", got %+v", exec.actions)
	}
	exec.mu.Unlock()

	// (b) DisableBrowserInheritance: true on non-open_url or alongside App != "" MUST reject fail-closed.
	badActions := []struct {
		name string
		act  domain.Action
	}{
		{"click", domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 10, Y: 10}, DisableBrowserInheritance: true}},
		{"open_url_with_app", domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com", App: canonical, DisableBrowserInheritance: true}},
	}
	for _, tc := range badActions {
		p := v051Proposal(b.CurrentEpoch(), "bad-noinherit-"+tc.name, tc.act)
		p.SessionID = "sess-v0712-noinherit"
		if _, err := b.Propose(ctx, p); !errors.Is(err, ErrUnsupportedAction) {
			t.Fatalf("%s: expected ErrUnsupportedAction, got %v", tc.name, err)
		}
		win := domain.WindowIdentity{WindowID: "w1", PID: 101, ProcessStartUnixNano: 555, AppID: canonical, BundleID: canonical, Integrity: domain.IntegrityMedium}
		for _, tier := range []ApprovalTier{ApprovalTierFullAuto, ApprovalTierStandard} {
			v := ClassifyActionFloor(tc.act, win, tier, false)
			if !v.RequireApproval || v.FloorCategory != "invalid_open_url" {
				t.Fatalf("%s (%s): expected invalid_open_url floor, got %+v", tc.name, tier, v)
			}
		}
	}

	// (c) Untrusted BundleID ("untrusted:firefox") + spoofed AppID ("firefox") MUST NOT match CanonicalBrowserForWindow
	// and MUST escalate web_tainted_escalation in Standard tainted mode.
	untrustedWin := domain.WindowIdentity{
		WindowID:             "w-untrusted",
		PID:                  999,
		ProcessStartUnixNano: 321,
		AppID:                "firefox",
		BundleID:             "untrusted:firefox",
		Integrity:            domain.IntegrityMedium,
	}
	if canon, ok := domain.CanonicalBrowserForWindow(untrustedWin, runtime.GOOS); ok || canon != "" {
		t.Fatalf("expected CanonicalBrowserForWindow false for untrusted BundleID, got (%q, %v)", canon, ok)
	}
	targetBrowser := "firefox"
	if runtime.GOOS == "darwin" {
		targetBrowser = "Firefox"
	} else if runtime.GOOS == "windows" {
		targetBrowser = "firefox.exe"
	}
	v := ClassifyActionFloor(domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com", App: targetBrowser}, untrustedWin, ApprovalTierStandard, true)
	if !v.HardFloor || v.FloorCategory != "web_tainted_escalation" {
		t.Fatalf("expected web_tainted_escalation for untrusted BundleID, got %+v", v)
	}
}

func TestV0712OpenURLIPCRoundTripAndWindowLock(t *testing.T) {
	ctx := context.Background()
	alias, canonical, _ := hostBrowserAliasAndCanonical(t)
	sock := shortActionVisualSockPath(t)
	exec := &hookExecutor{}
	peer := ipc.PeerIdentity{PID: 4242, BinaryPath: "/bin/dive-runtime"}
	win := domain.WindowIdentity{
		WindowID:             "win-ipc-browser",
		PID:                  5151,
		ProcessStartUnixNano: 999,
		AppID:                canonical,
		BundleID:             canonical,
		Bounds:               domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
		Integrity:            domain.IntegrityMedium,
	}
	d, err := NewDaemon(DaemonConfig{
		SocketPath:    sock,
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
		BrokerConfig: Config{
			SessionID: "sess-v0712-ipc",
			Executor:  exec,
			Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
				o := v051ValidObs("sess-v0712-ipc", 0)
				o.ObservationID = p.ObservationID
				o.Epoch = p.Epoch
				o.DisplayRevision = 1
				o.TargetRevision = 1
				o.CapturedAt = time.Now()
				o.ActiveWindow = win
				return o, nil
			},
			Quiet: NewQuietPeriodGuard(QuietPeriodConfig{}),
		},
	})
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	defer func() { _ = d.Close() }()
	d.Broker().SetTakeoverMonitorHealthy(true)
	if err := d.Broker().SetApprovalTier(ApprovalTierRelaxedSafe); err != nil {
		t.Fatalf("SetApprovalTier: %v", err)
	}

	rtSec, err := d.Authenticator().RegisterPrincipal("rt-ipc", domain.RoleRuntime, peer)
	if err != nil {
		t.Fatal(err)
	}
	launchSec, err := d.Authenticator().RegisterPrincipal("launch-ipc", domain.RoleLauncher, peer)
	if err != nil {
		t.Fatal(err)
	}
	rtCli, err := ipc.Dial(ctx, d.Server().SocketPath(), "rt-ipc", rtSec)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rtCli.Close() }()
	launchCli, err := ipc.Dial(ctx, d.Server().SocketPath(), "launch-ipc", launchSec)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = launchCli.Close() }()

	if err := rtCli.Call(ctx, ipc.MsgLeaseAcquire, ipc.LeaseRequest{SessionID: "sess-v0712-ipc"}, nil); err != nil {
		t.Fatalf("MsgLeaseAcquire: %v", err)
	}

	// 1. Explicit Action.App serializes across IPC and canonicalizes to OS target.
	var res1 ipc.ProposalResponse
	if err := rtCli.Call(ctx, ipc.MsgActionProposal, ipc.ProposalRequest{
		Proposal: domain.ActionProposal{
			SessionID:       "sess-v0712-ipc",
			Epoch:           d.Broker().CurrentEpoch(),
			ActionID:        "ipc-open-url-app",
			ObservationID:   "obs-1",
			DisplayRevision: 1,
			TargetRevision:  1,
			Action: domain.Action{
				Kind: domain.ActionOpenURL,
				Text: "https://example.com",
				App:  alias,
			},
		},
	}, &res1); err != nil {
		t.Fatalf("IPC open_url with App: %v", err)
	}
	if res1.Result.Outcome != domain.OutcomeVerified {
		t.Fatalf("expected OutcomeVerified, got %+v", res1)
	}

	// 2. Action.DisableBrowserInheritance serializes across IPC and suppresses foreground browser inheritance.
	var res2 ipc.ProposalResponse
	if err := rtCli.Call(ctx, ipc.MsgActionProposal, ipc.ProposalRequest{
		Proposal: domain.ActionProposal{
			SessionID:       "sess-v0712-ipc",
			Epoch:           d.Broker().CurrentEpoch(),
			ActionID:        "ipc-open-url-noinherit",
			ObservationID:   "obs-2",
			DisplayRevision: 1,
			TargetRevision:  1,
			Action: domain.Action{
				Kind:                      domain.ActionOpenURL,
				Text:                      "https://example.org",
				DisableBrowserInheritance: true,
			},
		},
	}, &res2); err != nil {
		t.Fatalf("IPC open_url with DisableBrowserInheritance: %v", err)
	}
	if res2.Result.Outcome != domain.OutcomeVerified {
		t.Fatalf("expected OutcomeVerified, got %+v", res2)
	}

	exec.mu.Lock()
	if len(exec.actions) != 2 || exec.actions[0].App != canonical || exec.actions[1].App != "" {
		exec.mu.Unlock()
		t.Fatalf("unexpected executed actions across IPC: %+v", exec.actions)
	}
	exec.mu.Unlock()

	// 3. Enabling single-window lock over IPC rejects open_url over IPC even on the locked browser window.
	var lockResp ipc.SetWindowLockResponse
	if err := launchCli.Call(ctx, ipc.MsgSetWindowLock, ipc.SetWindowLockRequest{Enabled: true}, &lockResp); err != nil {
		t.Fatalf("MsgSetWindowLock: %v", err)
	}
	if !lockResp.WindowLockEnabled {
		t.Fatalf("expected WindowLockEnabled=true, got %+v", lockResp)
	}
	var res3 ipc.ProposalResponse
	err = rtCli.Call(ctx, ipc.MsgActionProposal, ipc.ProposalRequest{
		Proposal: domain.ActionProposal{
			SessionID:       "sess-v0712-ipc",
			Epoch:           d.Broker().CurrentEpoch(),
			ActionID:        "ipc-open-url-locked",
			ObservationID:   "obs-3",
			DisplayRevision: 1,
			TargetRevision:  1,
			Action: domain.Action{
				Kind: domain.ActionOpenURL,
				Text: "https://example.net",
				App:  canonical,
			},
		},
	}, &res3)
	if err == nil || !strings.Contains(err.Error(), ErrWindowLockActionOutsideScope.Error()) {
		t.Fatalf("expected window lock rejection over IPC, got res=%+v err=%v", res3, err)
	}
	exec.mu.Lock()
	defer exec.mu.Unlock()
	if len(exec.actions) != 2 {
		t.Fatalf("executor must not run when window lock rejects open_url over IPC, got %d", len(exec.actions))
	}
}
