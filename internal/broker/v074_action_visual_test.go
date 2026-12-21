package broker

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
)

func shortActionVisualSockPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "dv-av-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	sock := filepath.Join(dir, "b.sock")
	if runtime.GOOS != "windows" && ipc.ValidateSocketPath(sock) != nil {
		_ = os.RemoveAll(dir)
		dir, err = os.MkdirTemp("/tmp", "dv-av-")
		if err != nil {
			t.Fatalf("MkdirTemp(/tmp): %v", err)
		}
		sock = filepath.Join(dir, "b.sock")
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return sock
}

type hookExecutor struct {
	mu      sync.Mutex
	onExec  func(ctx context.Context, act domain.Action) (domain.Outcome, error)
	actions []domain.Action
}

func (e *hookExecutor) Execute(ctx context.Context, act domain.Action) (domain.Outcome, error) {
	e.mu.Lock()
	e.actions = append(e.actions, act)
	fn := e.onExec
	e.mu.Unlock()
	if fn != nil {
		return fn(ctx, act)
	}
	return domain.OutcomeVerified, nil
}

func (e *hookExecutor) ReleaseKey(_ string) error    { return nil }
func (e *hookExecutor) ReleaseButton(_ string) error { return nil }

func TestActionVisualAllPhasesZeroSecretAndEpochFencing(t *testing.T) {
	obs := v051ValidObs("sess-1", 0)
	obs.ActiveWindow.Bounds = domain.Rect{X: 100, Y: 100, Width: 800, Height: 600}

	var execMu sync.Mutex
	execStarted := make(chan struct{}, 4)
	releaseExec := make(chan struct{})
	var blockExec bool

	exec := &hookExecutor{
		onExec: func(_ context.Context, _ domain.Action) (domain.Outcome, error) {
			execMu.Lock()
			block := blockExec
			execMu.Unlock()
			execStarted <- struct{}{}
			if block {
				<-releaseExec
			}
			return domain.OutcomeVerified, nil
		},
	}

	var promptMu sync.Mutex
	var lastPrompt ApprovalPrompt
	b, err := NewSafetyBroker(Config{
		SessionID: "sess-1",
		Executor:  exec,
		Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			o := obs
			o.Epoch = p.Epoch
			o.CapturedAt = time.Now()
			return o, nil
		},
		ApprovalSink: func(p ApprovalPrompt) {
			promptMu.Lock()
			lastPrompt = p
			promptMu.Unlock()
		},
		Quiet: NewQuietPeriodGuard(QuietPeriodConfig{}),
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)

	if b.LastActionVisual() != nil {
		t.Fatal("expected nil LastActionVisual before any action")
	}
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}

	// 1. ActionText with secret password canary -> pending_approval -> executing -> completed.
	const secretPassword = "SuperSecret!Pass#998877"
	propText := v051Proposal(b.CurrentEpoch(), "act-type-secret", domain.Action{
		Kind:           domain.ActionText,
		Text:           secretPassword,
		TargetWindowID: obs.ActiveWindow.WindowID,
		BaseRisk:       domain.RiskL3HighRisk,
	})
	res, err := b.Propose(context.Background(), propText)
	if err != nil || !res.ApprovalRequired {
		t.Fatalf("Propose text expected approval required, got res=%+v err=%v", res, err)
	}

	promptMu.Lock()
	p := lastPrompt
	promptMu.Unlock()

	avPending := b.LastActionVisual()
	if avPending == nil || avPending.Phase != "pending_approval" || avPending.ActionKind != "type" || avPending.BadgeText != "Pending" {
		t.Fatalf("unexpected pending_approval visual: %+v", avPending)
	}
	if avPending.TargetRect == nil || *avPending.TargetRect != obs.ActiveWindow.Bounds {
		t.Fatalf("unexpected pending TargetRect: %+v", avPending.TargetRect)
	}
	assertNoSecretLeak(t, avPending, secretPassword, p.ChallengeNonce, p.ChallengeID)
	prevSeq := avPending.Seq

	// Deep-copy isolation check.
	avPending.BadgeText = "MUTATED"
	avPending.TargetRect.X = 99999
	reCheck := b.LastActionVisual()
	if reCheck.BadgeText != "Pending" || reCheck.TargetRect.X != 100 {
		t.Fatalf("LastActionVisual leaked mutable pointer: %+v rect=%+v", reCheck, reCheck.TargetRect)
	}

	// Block executor mid-flight to verify "executing" phase is observable before "completed".
	execMu.Lock()
	blockExec = true
	execMu.Unlock()

	doneCh := make(chan struct{})
	go func() {
		defer close(doneCh)
		_, _ = b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
			ChallengeID:    p.ChallengeID,
			ChallengeNonce: p.ChallengeNonce,
			Epoch:          p.Epoch,
			Approved:       true,
		})
	}()

	select {
	case <-execStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for executor to start")
	}

	avExec := b.LastActionVisual()
	if avExec == nil || avExec.Phase != "executing" || avExec.ActionKind != "type" || avExec.BadgeText != "Typing" {
		t.Fatalf("unexpected executing visual: %+v", avExec)
	}
	if avExec.Seq <= prevSeq {
		t.Fatalf("expected monotonic Seq > %d, got %d", prevSeq, avExec.Seq)
	}
	assertNoSecretLeak(t, avExec, secretPassword, p.ChallengeNonce, p.ChallengeID)
	prevSeq = avExec.Seq

	close(releaseExec)
	<-doneCh

	avDone := b.LastActionVisual()
	if avDone == nil || avDone.Phase != "completed" || avDone.ActionKind != "type" || avDone.BadgeText != "Typing" {
		t.Fatalf("unexpected completed visual: %+v", avDone)
	}
	if avDone.Seq <= prevSeq {
		t.Fatalf("expected monotonic Seq > %d, got %d", prevSeq, avDone.Seq)
	}
	assertNoSecretLeak(t, avDone, secretPassword, p.ChallengeNonce, p.ChallengeID)
	prevSeq = avDone.Seq

	// 2. Denied path: drag action denied by user -> "denied" with badge "Not approved".
	propDrag := v051Proposal(b.CurrentEpoch(), "act-drag-deny", domain.Action{
		Kind:           domain.ActionDrag,
		DisplayID:      "disp-main",
		TargetPoint:    domain.Point{X: 150, Y: 180},
		EndPoint:       domain.Point{X: 450, Y: 380},
		TargetWindowID: obs.ActiveWindow.WindowID,
		BaseRisk:       domain.RiskL3HighRisk,
	})
	res, err = b.Propose(context.Background(), propDrag)
	if err != nil || !res.ApprovalRequired {
		t.Fatalf("Propose drag expected approval required, got res=%+v err=%v", res, err)
	}
	promptMu.Lock()
	p = lastPrompt
	promptMu.Unlock()

	avDragPend := b.LastActionVisual()
	if avDragPend == nil || avDragPend.ActionKind != "drag" ||
		avDragPend.FromX != 150 || avDragPend.FromY != 180 ||
		avDragPend.TargetX != 450 || avDragPend.TargetY != 380 {
		t.Fatalf("unexpected drag coordinates in visual: %+v", avDragPend)
	}
	prevSeq = avDragPend.Seq

	if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    p.ChallengeID,
		ChallengeNonce: p.ChallengeNonce,
		Epoch:          p.Epoch,
		Approved:       false,
	}); err != nil {
		t.Fatalf("SubmitApproval deny unexpected error: %v", err)
	}
	avDenied := b.LastActionVisual()
	if avDenied == nil || avDenied.Phase != "denied" || avDenied.BadgeText != "Not approved" {
		t.Fatalf("unexpected denied visual: %+v", avDenied)
	}
	if avDenied.Seq <= prevSeq {
		t.Fatalf("expected monotonic Seq > %d, got %d", prevSeq, avDenied.Seq)
	}
	assertNoSecretLeak(t, avDenied, secretPassword, p.ChallengeNonce, p.ChallengeID)
	prevSeq = avDenied.Seq

	// 3. Epoch fencing: takeover DURING executing must NOT be overwritten by late completed.
	releaseTakeoverExec := make(chan struct{})
	execMu.Lock()
	blockExec = false
	exec.onExec = func(_ context.Context, _ domain.Action) (domain.Outcome, error) {
		execStarted <- struct{}{}
		<-releaseTakeoverExec
		return domain.OutcomeVerified, nil
	}
	execMu.Unlock()

	propClick := v051Proposal(b.CurrentEpoch(), "act-click-takeover", domain.Action{
		Kind:           domain.ActionClick,
		DisplayID:      "disp-main",
		TargetPoint:    domain.Point{X: 250, Y: 260},
		TargetWindowID: obs.ActiveWindow.WindowID,
		BaseRisk:       domain.RiskL3HighRisk,
	})
	res, err = b.Propose(context.Background(), propClick)
	if err != nil || !res.ApprovalRequired {
		t.Fatalf("Propose click expected approval required, got res=%+v err=%v", res, err)
	}
	promptMu.Lock()
	p = lastPrompt
	promptMu.Unlock()

	doneClick := make(chan struct{})
	go func() {
		defer close(doneClick)
		_, _ = b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
			ChallengeID:    p.ChallengeID,
			ChallengeNonce: p.ChallengeNonce,
			Epoch:          p.Epoch,
			Approved:       true,
		})
	}()

	select {
	case <-execStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for click executor")
	}

	var timing StopTiming
	takeoverDone := make(chan struct{})
	go func() {
		defer close(takeoverDone)
		timing = b.HandleTakeover(domain.RevokeHumanTakeover, "user moved mouse")
	}()

	// Poll briefly until HandleTakeover records the calm takeover visual immediately
	// (even before executor.Execute finishes unwinding dispatchMu).
	deadline := time.Now().Add(2 * time.Second)
	var avTakeover *ipc.ActionVisualFeedback
	for time.Now().Before(deadline) {
		av := b.LastActionVisual()
		if av != nil && av.Phase == "takeover" {
			avTakeover = av
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if avTakeover == nil || avTakeover.Phase != "takeover" || avTakeover.BadgeText != "You took over" {
		t.Fatalf("unexpected takeover visual while exec unwinding: %+v", avTakeover)
	}
	if avTakeover.Seq <= prevSeq {
		t.Fatalf("expected monotonic Seq > %d, got %d", prevSeq, avTakeover.Seq)
	}

	// Let the old in-flight Execute finish; it must NOT overwrite takeover state.
	close(releaseTakeoverExec)
	<-doneClick
	<-takeoverDone

	if avTakeover.Epoch != timing.NewEpoch {
		t.Fatalf("takeover visual epoch mismatch: got %d want %d", avTakeover.Epoch, timing.NewEpoch)
	}
	avAfter := b.LastActionVisual()
	if avAfter == nil || avAfter.Phase != "takeover" || avAfter.Epoch != timing.NewEpoch || avAfter.Seq != avTakeover.Seq {
		t.Fatalf("late completion overwrote takeover visual: before=%+v after=%+v", avTakeover, avAfter)
	}
}

func TestSanitizeActionVisualBadgeAndConcurrentReads(t *testing.T) {
	cases := []struct {
		name string
		act  domain.Action
		want string
	}{
		{"click", domain.Action{Kind: domain.ActionClick}, "Click"},
		{"double", domain.Action{Kind: domain.ActionDoubleClick}, "Double"},
		{"right", domain.Action{Kind: domain.ActionRightClick}, "Right"},
		{"drag", domain.Action{Kind: domain.ActionDrag}, "Drag"},
		{"scroll", domain.Action{Kind: domain.ActionScroll}, "Scroll"},
		{"type_secret", domain.Action{Kind: domain.ActionText, Text: "hunter2-password"}, "Typing"},
		{"focus", domain.Action{Kind: domain.ActionFocusWindow}, "Focus"},
		{"hotkey_empty", domain.Action{Kind: domain.ActionHotkey}, "Hotkey"},
		{"hotkey_press_empty", domain.Action{Kind: domain.ActionPress}, "Key"},
		{"hotkey_unknown_secret", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"hunter2"}}, "Hotkey"},
		{"hotkey_mixed_unknown", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ctrl", "SomePassword123"}}, "Hotkey"},
		{"press_unknown_secret", domain.Action{Kind: domain.ActionPress, Keys: []string{"SomePassword123"}}, "Key"},
		{"hotkey_short", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ctrl", "shift", "p"}}, "ctrl+shift+p"},
		{"hotkey_f13_lower", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ctrl", "F13"}}, "ctrl+f13"},
		{"hotkey_cap16_boundary", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ctrl", "alt", "shift", "super", "backspace"}}, "cmd+ctrl+alt+…"},
		{"hotkey_long_tokens_boundary", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"bracketleft", "bracketright"}}, "bracketleft+…"},
		{"hotkey_f25_rejected", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ctrl", "f25"}}, "Hotkey"},
		{"hotkey_f01_rejected", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ctrl", "f01"}}, "Hotkey"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := sanitizeActionVisualBadge(domain.ActionProposal{Action: tc.act})
			if got != tc.want {
				t.Fatalf("sanitizeActionVisualBadge(%s) = %q, want %q", tc.name, got, tc.want)
			}
			if len([]rune(got)) > 24 {
				t.Fatalf("badge exceeds 24 runes: %q", got)
			}
		})
	}

	// Verify invisible/control rune stripping in sanitizeBadgeString.
	if got := sanitizeBadgeString("\x00\u200B\u3164\u034F\u2800ctrl+k\u2028\x1b", 16); got != "ctrl+k" {
		t.Fatalf("sanitizeBadgeString = %q, want ctrl+k", got)
	}

	// Verify IPC MsgBrokerStatus returns ActionVisual without race or secret leak.
	obs := v051ValidObs("sess-ipc-av", 0)
	sock := shortActionVisualSockPath(t)
	d, err := NewDaemon(DaemonConfig{
		SocketPath: sock,
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) {
			return ipc.PeerIdentity{PID: 1234, BinaryPath: "/test/dive"}, nil
		},
		BrokerConfig: Config{
			SessionID: "sess-ipc-av",
			Executor:  &fakeExecutor{},
			Verifier:  defaultVerifier(obs),
		},
	})
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	defer func() { _ = d.Close() }()

	d.broker.approvalSink = func(ApprovalPrompt) {}
	d.Broker().SetTakeoverMonitorHealthy(true)

	// Idle HandleTakeover must NOT emit a "takeover" visual toast.
	_ = d.Broker().HandleTakeover(domain.RevokeHumanTakeover, "idle mouse move")
	if av := d.Broker().LastActionVisual(); av != nil {
		t.Fatalf("expected nil ActionVisual after idle HandleTakeover, got %+v", av)
	}
	idleRespAny, err := d.handleIPC(context.Background(), ipc.VerifiedPrincipal{
		PrincipalID: "ui-1",
		Role:        domain.RoleUI,
		InstanceGen: 1,
	}, ipc.MsgBrokerStatus, nil)
	if err != nil {
		t.Fatalf("handleIPC MsgBrokerStatus (idle): %v", err)
	}
	if idleResp, ok := idleRespAny.(ipc.BrokerStatusResponse); !ok || idleResp.ActionVisual != nil {
		t.Fatalf("expected nil ActionVisual in idle BrokerStatusResponse, got %+v", idleRespAny)
	}

	// Active pending challenge / action -> HandleTakeover MUST emit "takeover" with "You took over".
	// Reset the quiet period recorded by the idle HandleTakeover above so we can propose an active action.
	d.broker.quiet = NewQuietPeriodGuard(QuietPeriodConfig{})
	if err := d.Broker().AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}
	prop := v051Proposal(d.Broker().CurrentEpoch(), "act-takeover-active", domain.Action{
		Kind:           domain.ActionHotkey,
		Keys:           []string{"ctrl", "p"},
		TargetWindowID: obs.ActiveWindow.WindowID,
		BaseRisk:       domain.RiskL3HighRisk,
	})
	prop.SessionID = "sess-ipc-av"
	if res, err := d.Broker().Propose(context.Background(), prop); err != nil || !res.ApprovalRequired {
		t.Fatalf("Propose active expected approval required, got res=%+v err=%v", res, err)
	}
	_ = d.Broker().HandleTakeover(domain.RevokeHumanTakeover, "test")

	respAny, err := d.handleIPC(context.Background(), ipc.VerifiedPrincipal{
		PrincipalID: "ui-1",
		Role:        domain.RoleUI,
		InstanceGen: 1,
	}, ipc.MsgBrokerStatus, nil)
	if err != nil {
		t.Fatalf("handleIPC MsgBrokerStatus: %v", err)
	}
	resp, ok := respAny.(ipc.BrokerStatusResponse)
	if !ok || resp.ActionVisual == nil || resp.ActionVisual.Phase != "takeover" || resp.ActionVisual.BadgeText != "You took over" {
		t.Fatalf("unexpected BrokerStatusResponse: %+v", respAny)
	}

	// Concurrent LastActionVisual reads alongside HandleTakeover under -race.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if av := d.Broker().LastActionVisual(); av != nil {
					av.BadgeText = "mutate"
				}
			}
		}()
	}
	for j := 0; j < 20; j++ {
		_ = d.Broker().HandleTakeover(domain.RevokeHumanTakeover, "stress")
	}
	wg.Wait()
}

func TestActionVisualUnknownHotkeyNeverEchoedOverBrokerStatus(t *testing.T) {
	obs := v051ValidObs("sess-hk-sec", 0)
	obs.ActiveWindow.Bounds = domain.Rect{X: 100, Y: 100, Width: 800, Height: 600}
	sock := shortActionVisualSockPath(t)
	d, err := NewDaemon(DaemonConfig{
		SocketPath: sock,
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) {
			return ipc.PeerIdentity{PID: 1234, BinaryPath: "/test/dive"}, nil
		},
		BrokerConfig: Config{
			SessionID: "sess-hk-sec",
			Executor:  &hookExecutor{},
			Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
				o := obs
				o.Epoch = p.Epoch
				o.CapturedAt = time.Now()
				return o, nil
			},
			Quiet: NewQuietPeriodGuard(QuietPeriodConfig{}),
		},
	})
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	defer func() { _ = d.Close() }()

	b := d.Broker()
	b.SetTakeoverMonitorHealthy(true)
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}

	// Drive direct execution (or approval) with secret-like key tokens.
	prop := v051Proposal(b.CurrentEpoch(), "act-hk-secret", domain.Action{
		Kind:           domain.ActionHotkey,
		Keys:           []string{"ctrl", "hunter2", "SomePassword123"},
		TargetWindowID: obs.ActiveWindow.WindowID,
		BaseRisk:       domain.RiskL2Interactive,
	})
	prop.SessionID = "sess-hk-sec"
	_, _ = b.Propose(context.Background(), prop)

	// Wait briefly if approval prompt pushed via daemon sink failed closed -> still denied, or check status.
	respAny, err := d.handleIPC(context.Background(), ipc.VerifiedPrincipal{
		PrincipalID: "ui-1",
		Role:        domain.RoleUI,
		InstanceGen: 1,
	}, ipc.MsgBrokerStatus, nil)
	if err != nil {
		t.Fatalf("handleIPC MsgBrokerStatus: %v", err)
	}
	resp := respAny.(ipc.BrokerStatusResponse)
	assertNoSecretLeak(t, resp.ActionVisual, "hunter2", "SomePassword123")

	// Also verify executing/completed visual with a fake-approval flow never leaks unknown tokens.
	var lastPrompt ApprovalPrompt
	var pMu sync.Mutex
	b2, err := NewSafetyBroker(Config{
		SessionID: "sess-hk-sec-2",
		Executor:  &hookExecutor{},
		Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			o := obs
			o.SessionID = "sess-hk-sec-2"
			o.Epoch = p.Epoch
			o.CapturedAt = time.Now()
			return o, nil
		},
		ApprovalSink: func(p ApprovalPrompt) {
			pMu.Lock()
			lastPrompt = p
			pMu.Unlock()
		},
		Quiet: NewQuietPeriodGuard(QuietPeriodConfig{}),
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b2.SetTakeoverMonitorHealthy(true)
	if err := b2.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}
	prop2 := v051Proposal(b2.CurrentEpoch(), "act-hk-secret-2", domain.Action{
		Kind:           domain.ActionHotkey,
		Keys:           []string{"ctrl", "SomePassword123"},
		TargetWindowID: obs.ActiveWindow.WindowID,
		BaseRisk:       domain.RiskL3HighRisk,
	})
	prop2.SessionID = "sess-hk-sec-2"
	res, err := b2.Propose(context.Background(), prop2)
	if err != nil || !res.ApprovalRequired {
		t.Fatalf("Propose hotkey expected approval required, got res=%+v err=%v", res, err)
	}
	pMu.Lock()
	p := lastPrompt
	pMu.Unlock()
	if _, err := b2.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    p.ChallengeID,
		ChallengeNonce: p.ChallengeNonce,
		Epoch:          p.Epoch,
		Approved:       true,
	}); err != nil {
		t.Fatalf("SubmitApproval: %v", err)
	}
	av := b2.LastActionVisual()
	if av == nil || av.Phase != "completed" || av.BadgeText != "Hotkey" {
		t.Fatalf("expected completed Hotkey badge without secret tokens, got %+v", av)
	}
	assertNoSecretLeak(t, av, "hunter2", "SomePassword123")
}

func TestActionVisualPostApprovalFailCancelAndExpiryTransitionToDenied(t *testing.T) {
	obs := v051ValidObs("sess-denied-paths", 0)
	obs.ActiveWindow.Bounds = domain.Rect{X: 100, Y: 100, Width: 800, Height: 600}

	var nowMu sync.Mutex
	curNow := time.Now()
	nowFn := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return curNow
	}

	var failVerify atomic.Bool
	var promptMu sync.Mutex
	var lastPrompt ApprovalPrompt

	b, err := NewSafetyBroker(Config{
		SessionID:   "sess-denied-paths",
		Executor:    &hookExecutor{},
		ApprovalTTL: 5 * time.Second,
		NowFn:       nowFn,
		Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			o := obs
			o.Epoch = p.Epoch
			o.CapturedAt = nowFn()
			if failVerify.Load() {
				o.ActiveWindow.WindowID = "different-window"
			}
			return o, nil
		},
		ApprovalSink: func(p ApprovalPrompt) {
			promptMu.Lock()
			lastPrompt = p
			promptMu.Unlock()
		},
		Quiet: NewQuietPeriodGuard(QuietPeriodConfig{}),
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	rtCaller := ipc.VerifiedPrincipal{PrincipalID: "rt-1", Role: domain.RoleRuntime, InstanceGen: 1}
	if err := b.AcquireWriteLeaseForPrincipal(rtCaller); err != nil {
		t.Fatalf("AcquireWriteLeaseForPrincipal: %v", err)
	}

	// 1. Post-approval failDispatch (target window drifts before dispatch) -> denied.
	prop1 := v051Proposal(b.CurrentEpoch(), "act-post-approve-fail", domain.Action{
		Kind:           domain.ActionText,
		Text:           "secret-text",
		TargetWindowID: obs.ActiveWindow.WindowID,
		BaseRisk:       domain.RiskL3HighRisk,
	})
	prop1.SessionID = "sess-denied-paths"
	res, err := b.ProposeVerified(context.Background(), rtCaller, prop1)
	if err != nil || !res.ApprovalRequired {
		t.Fatalf("ProposeVerified 1 unexpected: res=%+v err=%v", res, err)
	}
	if av := b.LastActionVisual(); av == nil || av.Phase != "pending_approval" {
		t.Fatalf("expected pending_approval, got %+v", av)
	}
	promptMu.Lock()
	p := lastPrompt
	promptMu.Unlock()

	failVerify.Store(true)
	if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    p.ChallengeID,
		ChallengeNonce: p.ChallengeNonce,
		Epoch:          p.Epoch,
		Approved:       true,
	}); err == nil {
		t.Fatal("expected SubmitApproval to fail when target window drifted")
	}
	failVerify.Store(false)
	if av := b.LastActionVisual(); av == nil || av.Phase != "denied" {
		t.Fatalf("expected post-approval failDispatch to transition visual to denied, got %+v", av)
	}

	// 2. CancelPrincipalAction on pending challenge -> denied (never stuck on pending_approval).
	prop2 := v051Proposal(b.CurrentEpoch(), "act-cancel-pending", domain.Action{
		Kind:           domain.ActionHotkey,
		Keys:           []string{"ctrl", "s"},
		TargetWindowID: obs.ActiveWindow.WindowID,
		BaseRisk:       domain.RiskL3HighRisk,
	})
	prop2.SessionID = "sess-denied-paths"
	res, err = b.ProposeVerified(context.Background(), rtCaller, prop2)
	if err != nil || !res.ApprovalRequired {
		t.Fatalf("ProposeVerified 2 unexpected: res=%+v err=%v", res, err)
	}
	if av := b.LastActionVisual(); av == nil || av.Phase != "pending_approval" {
		t.Fatalf("expected pending_approval before cancel, got %+v", av)
	}
	confirmed, _, err := b.CancelPrincipalAction(rtCaller, prop2.ActionID)
	if err != nil || !confirmed {
		t.Fatalf("CancelPrincipalAction unexpected: confirmed=%v err=%v", confirmed, err)
	}
	if av := b.LastActionVisual(); av == nil || av.Phase != "denied" {
		t.Fatalf("expected CancelPrincipalAction to transition visual to denied, got %+v", av)
	}

	// 3. Expired pending challenge pruned automatically on LastActionVisual() -> denied.
	prop3 := v051Proposal(b.CurrentEpoch(), "act-expire-pending", domain.Action{
		Kind:           domain.ActionHotkey,
		Keys:           []string{"ctrl", "o"},
		TargetWindowID: obs.ActiveWindow.WindowID,
		BaseRisk:       domain.RiskL3HighRisk,
	})
	prop3.SessionID = "sess-denied-paths"
	res, err = b.ProposeVerified(context.Background(), rtCaller, prop3)
	if err != nil || !res.ApprovalRequired {
		t.Fatalf("ProposeVerified 3 unexpected: res=%+v err=%v", res, err)
	}
	if av := b.LastActionVisual(); av == nil || av.Phase != "pending_approval" {
		t.Fatalf("expected pending_approval before expiry, got %+v", av)
	}
	nowMu.Lock()
	curNow = curNow.Add(6 * time.Second)
	nowMu.Unlock()
	if av := b.LastActionVisual(); av == nil || av.Phase != "denied" {
		t.Fatalf("expected LastActionVisual() to prune expired challenge and return denied, got %+v", av)
	}

	// 4. Verify MsgBrokerStatus IPC path also prunes expired pending challenge on poll.
	d, err := NewDaemon(DaemonConfig{
		SocketPath: shortActionVisualSockPath(t),
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) {
			return ipc.PeerIdentity{PID: 1234, BinaryPath: "/test/dive"}, nil
		},
		BrokerConfig: Config{
			SessionID:   "sess-ipc-exp",
			Executor:    &hookExecutor{},
			ApprovalTTL: 5 * time.Second,
			NowFn:       nowFn,
			Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
				o := obs
				o.SessionID = "sess-ipc-exp"
				o.Epoch = p.Epoch
				o.CapturedAt = nowFn()
				return o, nil
			},
			Quiet: NewQuietPeriodGuard(QuietPeriodConfig{}),
		},
	})
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	defer func() { _ = d.Close() }()
	d.broker.approvalSink = func(ApprovalPrompt) {}
	d.broker.SetTakeoverMonitorHealthy(true)
	if err := d.broker.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease daemon: %v", err)
	}
	propIPC := v051Proposal(d.broker.CurrentEpoch(), "act-ipc-exp", domain.Action{
		Kind:           domain.ActionHotkey,
		Keys:           []string{"ctrl", "n"},
		TargetWindowID: obs.ActiveWindow.WindowID,
		BaseRisk:       domain.RiskL3HighRisk,
	})
	propIPC.SessionID = "sess-ipc-exp"
	if resIPC, err := d.broker.Propose(context.Background(), propIPC); err != nil || !resIPC.ApprovalRequired {
		t.Fatalf("daemon Propose unexpected: res=%+v err=%v", resIPC, err)
	}
	if av := d.broker.LastActionVisual(); av == nil || av.Phase != "pending_approval" {
		t.Fatalf("expected daemon pending_approval before expiry, got %+v", av)
	}
	nowMu.Lock()
	curNow = curNow.Add(6 * time.Second)
	nowMu.Unlock()
	respAny, err := d.handleIPC(context.Background(), ipc.VerifiedPrincipal{
		PrincipalID: "ui-1",
		Role:        domain.RoleUI,
		InstanceGen: 1,
	}, ipc.MsgBrokerStatus, nil)
	if err != nil {
		t.Fatalf("handleIPC MsgBrokerStatus: %v", err)
	}
	resp := respAny.(ipc.BrokerStatusResponse)
	if resp.ActionVisual == nil || resp.ActionVisual.Phase != "denied" {
		t.Fatalf("expected MsgBrokerStatus to prune expired challenge and return denied, got %+v", resp.ActionVisual)
	}
}

func TestActionVisualExecutionFailureNotCompletedAndNonPointerCenterAndDisplayID(t *testing.T) {
	obs := v051ValidObs("sess-exec-fail", 0)
	obs.ActiveWindow.Bounds = domain.Rect{X: 2000, Y: 100, Width: 800, Height: 600}
	obs.Layout = domain.CompositionLayout{
		TopologyRevision: 1,
		EncodedSize:      domain.Size{Width: 3840, Height: 1080},
		Tiles: []domain.DisplayTransform{
			{
				DisplayID:      "disp-left",
				LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
				PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
				TileRect:       domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
				ScaleFactor:    1,
			},
			{
				DisplayID:      "disp-right",
				LogicalBounds:  domain.Rect{X: 1920, Y: 0, Width: 1920, Height: 1080},
				PhysicalBounds: domain.Rect{X: 1920, Y: 0, Width: 1920, Height: 1080},
				TileRect:       domain.Rect{X: 1920, Y: 0, Width: 1920, Height: 1080},
				ScaleFactor:    1,
			},
		},
	}

	var execOutcome domain.Outcome
	var execErr error
	exec := &hookExecutor{
		onExec: func(_ context.Context, _ domain.Action) (domain.Outcome, error) {
			return execOutcome, execErr
		},
	}
	var promptMu sync.Mutex
	var lastPrompt ApprovalPrompt
	b, err := NewSafetyBroker(Config{
		SessionID: "sess-exec-fail",
		Executor:  exec,
		Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			o := obs
			o.Epoch = p.Epoch
			o.CapturedAt = time.Now()
			return o, nil
		},
		ApprovalSink: func(p ApprovalPrompt) {
			promptMu.Lock()
			lastPrompt = p
			promptMu.Unlock()
		},
		Quiet: NewQuietPeriodGuard(QuietPeriodConfig{}),
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}

	cases := []struct {
		name    string
		id      string
		kind    domain.ActionKind
		keys    []string
		text    string
		outcome domain.Outcome
		err     error
		want    string
	}{
		{"not_started_with_err", "act-ns-err", domain.ActionText, nil, "pw", domain.OutcomeNotStarted, context.DeadlineExceeded, "denied"},
		{"failed", "act-failed", domain.ActionHotkey, []string{"ctrl", "p"}, "", domain.OutcomeFailed, nil, "denied"},
		{"rejected", "act-rej", domain.ActionText, nil, "pw", domain.OutcomeRejected, nil, "denied"},
		{"unknown", "act-unk", domain.ActionHotkey, []string{"ctrl", "k"}, "", domain.OutcomeUnknown, nil, "denied"},
		{"submitted", "act-sub", domain.ActionText, nil, "pw", domain.OutcomeSubmitted, nil, "completed"},
		{"verified", "act-ver", domain.ActionHotkey, []string{"ctrl", "c"}, "", domain.OutcomeVerified, nil, "completed"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			execOutcome = tc.outcome
			execErr = tc.err
			prop := v051Proposal(b.CurrentEpoch(), tc.id, domain.Action{
				Kind:           tc.kind,
				Keys:           tc.keys,
				Text:           tc.text,
				TargetWindowID: obs.ActiveWindow.WindowID,
				BaseRisk:       domain.RiskL3HighRisk,
			})
			prop.SessionID = "sess-exec-fail"
			res, err := b.Propose(context.Background(), prop)
			if err != nil || !res.ApprovalRequired {
				t.Fatalf("Propose unexpected: res=%+v err=%v", res, err)
			}
			// Verify pending visual populates window center and resolves DisplayID to disp-right (not disp-left or 0,0).
			avPend := b.LastActionVisual()
			if avPend == nil || avPend.TargetX != 2400 || avPend.TargetY != 400 {
				t.Fatalf("expected non-pointer target center (2400,400), got %+v", avPend)
			}
			if avPend.DisplayID != "disp-right" {
				t.Fatalf("expected normalized DisplayID=disp-right, got %q", avPend.DisplayID)
			}

			promptMu.Lock()
			p := lastPrompt
			promptMu.Unlock()
			_, _ = b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
				ChallengeID:    p.ChallengeID,
				ChallengeNonce: p.ChallengeNonce,
				Epoch:          p.Epoch,
				Approved:       true,
			})
			av := b.LastActionVisual()
			if av == nil || av.Phase != tc.want {
				t.Fatalf("case %s: got %+v, want phase %q", tc.name, av, tc.want)
			}
			if av.TargetX != 2400 || av.TargetY != 400 || av.DisplayID != "disp-right" {
				t.Fatalf("case %s: lost center/displayID after exec: %+v", tc.name, av)
			}
		})
	}
}

func assertNoSecretLeak(t *testing.T, av *ipc.ActionVisualFeedback, secrets ...string) {
	t.Helper()
	raw, err := json.Marshal(av)
	if err != nil {
		t.Fatalf("marshal ActionVisualFeedback: %v", err)
	}
	s := string(raw)
	for _, sec := range secrets {
		if sec != "" && strings.Contains(s, sec) {
			t.Fatalf("ActionVisualFeedback leaked forbidden secret substring (len=%d)", len(sec))
		}
	}
}
