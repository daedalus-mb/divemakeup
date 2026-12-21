package broker

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
)

type progressStubExec struct {
	mu      sync.Mutex
	fn      func(ctx context.Context, act domain.Action) (domain.Outcome, ExecProgress, error)
	calls   int
	actions []domain.Action
}

func (e *progressStubExec) Execute(ctx context.Context, act domain.Action) (domain.Outcome, error) {
	out, _, err := e.ExecuteWithProgress(ctx, act)
	return out, err
}

func (e *progressStubExec) ExecuteWithProgress(ctx context.Context, act domain.Action) (domain.Outcome, ExecProgress, error) {
	e.mu.Lock()
	e.calls++
	e.actions = append(e.actions, act)
	fn := e.fn
	e.mu.Unlock()
	if fn != nil {
		return fn(ctx, act)
	}
	return domain.OutcomeSubmitted, ExecProgress{}, nil
}

func (e *progressStubExec) ReleaseKey(string) error    { return nil }
func (e *progressStubExec) ReleaseButton(string) error { return nil }

func makeTestJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 80, G: 140, B: 210, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func TestWave11WindowLockScopeHotkeysChildAndApprovalRecovery(t *testing.T) {
	var curMu sync.Mutex
	now := time.Now()
	var useWallClock atomic.Bool
	nowFn := func() time.Time {
		if useWallClock.Load() {
			return time.Now()
		}
		curMu.Lock()
		defer curMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		curMu.Lock()
		now = now.Add(d)
		curMu.Unlock()
	}

	targetWin := domain.WindowIdentity{
		WindowID:             "win-notes",
		PID:                  4100,
		ProcessStartUnixNano: 123456,
		AppID:                "com.apple.Notes",
		Title:                "SECRET-SALARY-DOC",
		Integrity:            domain.IntegrityMedium,
		Bounds:               domain.Rect{X: 0, Y: 0, Width: 1000, Height: 700},
	}
	var obsWin domain.WindowIdentity = targetWin
	var focusTarget *domain.WindowIdentity
	var driftOnceUntil time.Time
	var mu sync.Mutex

	exec := &progressStubExec{}
	var latestPrompt ApprovalPrompt
	b, err := NewSafetyBroker(Config{
		SessionID:             "sess-lock",
		Executor:              exec,
		RelaxedApproval:       true,
		PostApprovalFocusWait: 200 * time.Millisecond,
		NowFn:                 nowFn,
		Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			mu.Lock()
			w := obsWin
			ft := focusTarget
			if !driftOnceUntil.IsZero() && time.Now().Before(driftOnceUntil) {
				w = domain.WindowIdentity{
					WindowID:             "win-foreign-transient",
					PID:                  9999,
					ProcessStartUnixNano: 777,
					AppID:                "com.apple.Finder",
					Title:                "Finder",
					Integrity:            domain.IntegrityMedium,
					Bounds:               domain.Rect{X: 0, Y: 0, Width: 1000, Height: 700},
				}
			}
			mu.Unlock()
			return domain.ObservationSnapshot{
				ObservationID:     p.ObservationID,
				SessionID:         p.SessionID,
				Epoch:             p.Epoch,
				DisplayRevision:   1,
				TargetRevision:    1,
				CapturedAt:        nowFn(),
				ActiveWindow:      w,
				FocusTargetWindow: ft,
			}, nil
		},
		ApprovalSink: func(p ApprovalPrompt) {
			latestPrompt = p
		},
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	b.SetSelfPIDs([]int{5555})

	// Fail closed when active window belongs to Dive Makeup's own PID.
	mu.Lock()
	obsWin = domain.WindowIdentity{WindowID: "win-self", PID: 5555, ProcessStartUnixNano: 1, AppID: "com.webcasa.divemakeup", Integrity: domain.IntegrityMedium}
	mu.Unlock()
	if _, err := b.SetWindowLock(context.Background(), true); !errors.Is(err, ErrWindowLockActionOutsideScope) {
		t.Fatalf("expected self-PID lock rejection, got %v", err)
	}

	// Lock onto targetWin; AppLabel must contain AppID only, NEVER raw Title.
	mu.Lock()
	obsWin = targetWin
	mu.Unlock()
	resp, err := b.SetWindowLock(context.Background(), true)
	if err != nil {
		t.Fatalf("SetWindowLock(true): %v", err)
	}
	if !resp.WindowLockEnabled || resp.LockedWindowID != "win-notes" || resp.LockedAppLabel != "com.apple.Notes" {
		t.Fatalf("unexpected lock response: %+v", resp)
	}
	if strings.Contains(resp.LockedAppLabel, "SECRET") {
		t.Fatalf("SECURITY FAILURE: raw window title leaked in LockedAppLabel")
	}

	// Enforce across full_auto as well.
	if err := b.SetApprovalTier(ApprovalTierFullAuto); err != nil {
		t.Fatalf("SetApprovalTier full_auto: %v", err)
	}
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}

	blockedActions := []struct {
		name string
		act  domain.Action
	}{
		{"open_app", domain.Action{Kind: domain.ActionOpenApp, Text: "Safari"}},
		{"cross_focus", domain.Action{Kind: domain.ActionFocusWindow, TargetWindowID: "win-other"}},
		{"mismatched_target_wid", domain.Action{Kind: domain.ActionClick, TargetWindowID: "win-other", TargetPoint: domain.Point{X: 10, Y: 10}}},
		{"cmd_tab", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"cmd", "tab"}}},
		{"alt_tab", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"alt", "tab"}}},
		{"win_tab", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"win", "tab"}}},
		{"super_tab", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"super", "tab"}}},
		{"cmd_space", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"cmd", "space"}}},
		{"cmd_h", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"cmd", "h"}}},
		{"alt_esc", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"alt", "esc"}}},
		{"alt_f4", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"alt", "f4"}}},
		{"bare_win", domain.Action{Kind: domain.ActionPress, Keys: []string{"win"}}},
		{"bare_lwin", domain.Action{Kind: domain.ActionPress, Keys: []string{"lwin"}}},
		{"bare_rwin", domain.Action{Kind: domain.ActionPress, Keys: []string{"rwin"}}},
		{"bare_super", domain.Action{Kind: domain.ActionPress, Keys: []string{"super"}}},
		{"bare_meta", domain.Action{Kind: domain.ActionPress, Keys: []string{"meta"}}},
		{"bare_cmd", domain.Action{Kind: domain.ActionPress, Keys: []string{"cmd"}}},
		{"bare_win_hotkey", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"win"}}},
		{"ctrl_escape", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ctrl", "escape"}}},
		{"ctrl_esc", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ctrl", "esc"}}},
		{"alt_space", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"alt", "space"}}},
		{"f3", domain.Action{Kind: domain.ActionPress, Keys: []string{"f3"}}},
		{"f11", domain.Action{Kind: domain.ActionPress, Keys: []string{"f11"}}},
		{"hold_cmd", domain.Action{Kind: domain.ActionPress, Keys: []string{"cmd"}, Hold: true}},
		{"hold_alt", domain.Action{Kind: domain.ActionPress, Keys: []string{"alt"}, Hold: true}},
		{"hold_meta", domain.Action{Kind: domain.ActionPress, Keys: []string{"meta"}, Hold: true}},
		{"hold_super", domain.Action{Kind: domain.ActionPress, Keys: []string{"super"}, Hold: true}},
	}
	for _, tc := range blockedActions {
		_, err := b.Propose(context.Background(), domain.ActionProposal{
			SessionID:     "sess-lock",
			Epoch:         b.CurrentEpoch(),
			ActionID:      "blk-" + tc.name,
			PrincipalID:   "rt-1",
			PrincipalRole: domain.RoleRuntime,
			ObservationID: "obs-1",
			Action:        tc.act,
		})
		if !errors.Is(err, ErrWindowLockActionOutsideScope) {
			t.Fatalf("full_auto %s MUST be blocked with window_lock_action_outside_scope, got %v", tc.name, err)
		}
	}

	// Different non-empty WindowID inside the same PID MUST be rejected (prevents second browser window bypass).
	mu.Lock()
	obsWin = domain.WindowIdentity{
		WindowID:             "win-notes-popup",
		PID:                  4100,
		ProcessStartUnixNano: 123456,
		AppID:                "com.apple.Notes",
		Title:                "Second Window",
		Integrity:            domain.IntegrityMedium,
		Bounds:               domain.Rect{X: 0, Y: 0, Width: 1000, Height: 700},
	}
	mu.Unlock()
	if _, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-lock",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "deny-same-pid-diff-wid",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-child",
		Action:        domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ctrl", "tab"}},
	}); !errors.Is(err, ErrWindowLockFocusDrifted) {
		t.Fatalf("expected different non-empty WindowID in same PID to fail closed with ErrWindowLockFocusDrifted, got %v", err)
	}
	// Un-ID'd transient popup/menu (WindowID=="") in same PID IS permitted by isWindowLockTargetAllowed.
	if err := isWindowLockTargetAllowed(b.WindowLock(), domain.Action{Kind: domain.ActionClick}, domain.ObservationSnapshot{
		ActiveWindow: domain.WindowIdentity{WindowID: "", PID: 4100, ProcessStartUnixNano: 123456},
	}); err != nil {
		t.Fatalf("expected un-ID'd transient popup in same PID to be allowed by target check, got %v", err)
	}
	// Exact locked WindowID with ctrl+tab succeeds.
	mu.Lock()
	obsWin = targetWin
	mu.Unlock()
	if _, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-lock",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "ok-locked-ctrl-tab",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-locked",
		Action:        domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ctrl", "tab"}},
	}); err != nil {
		t.Fatalf("locked window + ctrl+tab should succeed, got %v", err)
	}

	// Foreign window focus drift fails closed even in full_auto.
	mu.Lock()
	obsWin = domain.WindowIdentity{
		WindowID:             "win-chrome",
		PID:                  8888,
		ProcessStartUnixNano: 999,
		AppID:                "com.google.Chrome",
		Title:                "Other",
		Integrity:            domain.IntegrityMedium,
		Bounds:               domain.Rect{X: 0, Y: 0, Width: 1000, Height: 700},
	}
	mu.Unlock()
	if _, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-lock",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "drift-foreign",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-drift",
		Action:        domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 20, Y: 20}},
	}); !errors.Is(err, ErrWindowLockFocusDrifted) {
		t.Fatalf("expected ErrWindowLockFocusDrifted, got %v", err)
	}

	// ActionFocusWindow targeting the locked window itself is allowed to recover focus.
	mu.Lock()
	tw := targetWin
	focusTarget = &tw
	mu.Unlock()
	if _, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-lock",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "recover-locked-focus",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-rec",
		Action:        domain.Action{Kind: domain.ActionFocusWindow, TargetWindowID: "win-notes"},
	}); err != nil {
		t.Fatalf("focus_window back to locked window should succeed, got %v", err)
	}

	// Post-approval focus recovery window tolerates brief drift (<=400ms) after dive-approval closes.
	if err := b.SetApprovalTier(ApprovalTierStandard); err != nil {
		t.Fatalf("SetApprovalTier standard: %v", err)
	}
	mu.Lock()
	obsWin = targetWin
	focusTarget = nil
	mu.Unlock()
	res, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-lock",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "approve-focus-recovery",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-app-rec",
		Action:        domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 50, Y: 50}, Summary: "Click OK"},
	})
	if err != nil || !res.ApprovalRequired {
		t.Fatalf("expected approval required, got res=%+v err=%v", res, err)
	}
	mu.Lock()
	driftOnceUntil = time.Now().Add(60 * time.Millisecond)
	mu.Unlock()
	// Use wall clock for post-approval wait so the goroutine timer advances cleanly (race-free).
	useWallClock.Store(true)
	advance(0)
	if res, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    latestPrompt.ChallengeID,
		ChallengeNonce: latestPrompt.ChallengeNonce,
		Epoch:          latestPrompt.Epoch,
		Approved:       true,
	}); err != nil || res.Outcome != domain.OutcomeSubmitted {
		t.Fatalf("expected post-approval focus recovery to succeed, got res=%+v err=%v", res, err)
	}

	// Clear window lock before testing SetWindowLock(true) bumping PolicyRevision and blocking pre-approved open_app.
	revBeforeClear := b.PolicyRevision()
	b.ClearWindowLock()
	if b.PolicyRevision() <= revBeforeClear {
		t.Fatalf("expected ClearWindowLock() to bump PolicyRevision (%d -> %d)", revBeforeClear, b.PolicyRevision())
	}
	revBeforeLock := b.PolicyRevision()
	resOpen, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-lock",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "pending-open-app-before-lock",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-pre-lock",
		Action:        domain.Action{Kind: domain.ActionOpenApp, Text: "Safari", Summary: "Open Safari"},
	})
	if err != nil || !resOpen.ApprovalRequired {
		t.Fatalf("expected approval required for open_app before lock, got res=%+v err=%v", resOpen, err)
	}
	if _, err := b.SetWindowLock(context.Background(), true); err != nil {
		t.Fatalf("SetWindowLock(true) while approval pending: %v", err)
	}
	if b.PolicyRevision() <= revBeforeLock {
		t.Fatalf("expected SetWindowLock(true) to bump PolicyRevision (%d -> %d)", revBeforeLock, b.PolicyRevision())
	}
	if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    latestPrompt.ChallengeID,
		ChallengeNonce: latestPrompt.ChallengeNonce,
		Epoch:          latestPrompt.Epoch,
		Approved:       true,
	}); !errors.Is(err, ErrInvalidApproval) && !errors.Is(err, ErrWindowLockActionOutsideScope) {
		t.Fatalf("expected pre-approved open_app to be rejected after SetWindowLock, got %v", err)
	}

	// Emergency stop / RevokeEscTerminate clears the lock.
	b.HandleTakeover(domain.RevokeEscTerminate, "emergency stop")
	if b.WindowLock().Enabled {
		t.Fatal("expected RevokeEscTerminate to clear WindowLock")
	}
	// ResetWebTaint also clears the lock.
	if _, err := b.SetWindowLock(context.Background(), true); err != nil {
		t.Fatalf("re-lock: %v", err)
	}
	b.ResetWebTaint()
	if b.WindowLock().Enabled {
		t.Fatal("expected ResetWebTaint to clear WindowLock")
	}
}

func TestWave11WindowLockIPCStatusAndRoleEnforcement(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "b.sock")
	if len(sock) > 90 {
		shortDir, err := os.MkdirTemp("", "dv-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(shortDir) })
		sock = filepath.Join(shortDir, "b.sock")
	}
	peer := ipc.PeerIdentity{PID: 2020, BinaryPath: "/bin/dive-launcher"}
	d, err := NewDaemon(DaemonConfig{
		SocketPath:    sock,
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
		BrokerConfig: Config{
			SessionID: "sess-ipc-lock",
			Executor:  &progressStubExec{},
			Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
				return domain.ObservationSnapshot{
					ObservationID:   p.ObservationID,
					SessionID:       p.SessionID,
					Epoch:           p.Epoch,
					DisplayRevision: 1,
					TargetRevision:  1,
					CapturedAt:      time.Now(),
					EncodedJPEG:     makeTestJPEG(t, 320, 200),
					ActiveWindow: domain.WindowIdentity{
						WindowID:             "win-ed",
						PID:                  300,
						ProcessStartUnixNano: 500,
						AppID:                "com.example.Editor",
						Title:                "TOP-SECRET-FILE.key",
						Integrity:            domain.IntegrityMedium,
					},
				}, nil
			},
		},
	})
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	defer func() { _ = d.Close() }()
	d.Broker().SetTakeoverMonitorHealthy(true)

	ctx := context.Background()
	launchSec, err := d.Authenticator().RegisterPrincipal("launcher-1", domain.RoleLauncher, peer)
	if err != nil {
		t.Fatal(err)
	}
	launchCli, err := ipc.Dial(ctx, d.Server().SocketPath(), "launcher-1", launchSec)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = launchCli.Close() }()

	uiSec, err := d.Authenticator().RegisterPrincipal("ui-1", domain.RoleUI, peer)
	if err != nil {
		t.Fatal(err)
	}
	uiCli, err := ipc.Dial(ctx, d.Server().SocketPath(), "ui-1", uiSec)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = uiCli.Close() }()

	mcpSec, err := d.Authenticator().RegisterPrincipal("mcp-1", domain.RoleMCP, peer)
	if err != nil {
		t.Fatal(err)
	}
	mcpCli, err := ipc.Dial(ctx, d.Server().SocketPath(), "mcp-1", mcpSec)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = mcpCli.Close() }()

	// RoleUI must NOT toggle window lock or call MsgBrokerObserve.
	var lockResp ipc.SetWindowLockResponse
	if err := uiCli.Call(ctx, ipc.MsgSetWindowLock, ipc.SetWindowLockRequest{Enabled: true}, &lockResp); err == nil {
		t.Fatal("RoleUI must be forbidden from MsgSetWindowLock")
	}
	var obsResp ipc.BrokerObserveResponse
	if err := uiCli.Call(ctx, ipc.MsgBrokerObserve, ipc.BrokerObserveRequest{IncludeImage: true}, &obsResp); err == nil {
		t.Fatal("RoleUI must be forbidden from MsgBrokerObserve")
	}

	// RoleLauncher enables window lock; BrokerStatusResponse exposes AppLabel only, NEVER Title.
	if err := launchCli.Call(ctx, ipc.MsgSetWindowLock, ipc.SetWindowLockRequest{Enabled: true}, &lockResp); err != nil {
		t.Fatalf("RoleLauncher MsgSetWindowLock failed: %v", err)
	}
	if !lockResp.WindowLockEnabled || lockResp.LockedWindowID != "win-ed" || lockResp.LockedAppLabel != "com.example.Editor" {
		t.Fatalf("unexpected lockResp: %+v", lockResp)
	}
	var st ipc.BrokerStatusResponse
	if err := uiCli.Call(ctx, ipc.MsgBrokerStatus, nil, &st); err != nil {
		t.Fatalf("MsgBrokerStatus: %v", err)
	}
	if !st.WindowLockEnabled || st.LockedWindowID != "win-ed" || st.LockedAppLabel != "com.example.Editor" {
		t.Fatalf("unexpected broker status lock fields: %+v", st)
	}

	// RoleMCP calls MsgBrokerObserve with MaxEdge downscaling.
	if err := mcpCli.Call(ctx, ipc.MsgBrokerObserve, ipc.BrokerObserveRequest{IncludeImage: true, MaxEdge: 128}, &obsResp); err != nil {
		t.Fatalf("RoleMCP MsgBrokerObserve failed: %v", err)
	}
	if !strings.HasPrefix(obsResp.ObservationID, "obs-") || obsResp.Redacted || obsResp.JPEGBase64 == "" {
		t.Fatalf("unexpected observe response: id=%q redacted=%v hasImg=%v", obsResp.ObservationID, obsResp.Redacted, obsResp.JPEGBase64 != "")
	}
	rawImg, err := base64.StdEncoding.DecodeString(obsResp.JPEGBase64)
	if err != nil {
		t.Fatalf("decode observe jpeg: %v", err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(rawImg))
	if err != nil || max(cfg.Width, cfg.Height) > 128 {
		t.Fatalf("expected downscaled <=128 jpeg, got %dx%d err=%v", cfg.Width, cfg.Height, err)
	}

	// Emergency stop clears window lock.
	var stopResp ipc.EmergencyStopResponse
	if err := uiCli.Call(ctx, ipc.MsgEmergencyStop, ipc.EmergencyStopPayload{Reason: domain.RevokeEscPause}, &stopResp); err != nil {
		t.Fatalf("MsgEmergencyStop: %v", err)
	}
	var stAfter ipc.BrokerStatusResponse
	if err := uiCli.Call(ctx, ipc.MsgBrokerStatus, nil, &stAfter); err != nil {
		t.Fatalf("MsgBrokerStatus after stop: %v", err)
	}
	if stAfter.WindowLockEnabled {
		t.Fatal("expected MsgEmergencyStop to clear WindowLock")
	}
}

func TestWave11ChunkedProgressAndSemanticAntiReplay(t *testing.T) {
	var clockMu sync.Mutex
	curTime := time.Now()
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return curTime
	}

	var targetRev atomic.Uint64
	targetRev.Store(1)
	var obsID atomic.Value
	obsID.Store("obs-a")
	var obsCapTime atomic.Int64
	obsCapTime.Store(curTime.UnixNano())

	exec := &progressStubExec{
		fn: func(_ context.Context, act domain.Action) (domain.Outcome, ExecProgress, error) {
			if act.Text == "hello world long interrupted string" {
				return domain.OutcomeUnknown, ExecProgress{DispatchedRunes: 16, ProgressUnconfirmed: true}, context.Canceled
			}
			return domain.OutcomeSubmitted, ExecProgress{DispatchedRunes: len([]rune(act.Text))}, nil
		},
	}

	b, err := NewSafetyBroker(Config{
		SessionID:       "sess-anti-replay",
		Executor:        exec,
		RelaxedApproval: true,
		NowFn:           nowFn,
		Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			return domain.ObservationSnapshot{
				ObservationID:   obsID.Load().(string),
				SessionID:       p.SessionID,
				Epoch:           p.Epoch,
				DisplayRevision: 1,
				TargetRevision:  targetRev.Load(),
				CapturedAt:      time.Unix(0, obsCapTime.Load()),
				ActiveWindow: domain.WindowIdentity{
					WindowID:             "win-text",
					PID:                  500,
					ProcessStartUnixNano: 200,
					AppID:                "com.example.Editor",
					Integrity:            domain.IntegrityMedium,
				},
			}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	b.SetTakeoverMonitorHealthy(true)
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatal(err)
	}

	res, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-anti-replay",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "txt-1",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-a",
		Action:        domain.Action{Kind: domain.ActionText, Text: "hello world long interrupted string", Summary: "Type"},
	})
	if err == nil || res.Outcome != domain.OutcomeUnknown || res.DispatchedRunes != 16 || !res.ProgressUnconfirmed {
		t.Fatalf("expected OutcomeUnknown DispatchedRunes=16 ProgressUnconfirmed=true, got res=%+v err=%v", res, err)
	}

	// Same ActionID retry rejected as duplicate while tracked, AND rejected by CheckRetryAllowed even after eviction.
	if _, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-anti-replay",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "txt-1",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-a",
		Action:        domain.Action{Kind: domain.ActionText, Text: "hello world long interrupted string", Summary: "Retry"},
	}); !errors.Is(err, ErrDuplicateActionID) {
		t.Fatalf("expected ErrDuplicateActionID for tracked same ActionID, got %v", err)
	}
	b.mu.Lock()
	delete(b.actions, "txt-1")
	b.mu.Unlock()
	if _, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-anti-replay",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "txt-1",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-a",
		Action:        domain.Action{Kind: domain.ActionText, Text: "hello world long interrupted string", Summary: "Retry after eviction"},
	}); !errors.Is(err, ErrDispatchedNoAutoRetry) {
		t.Fatalf("expected ErrDispatchedNoAutoRetry for evicted same ActionID, got %v", err)
	}

	// Blind full-string retry with FRESH ActionID & unchanged TargetRevision/stale observation rejected!
	if _, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-anti-replay",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "txt-2",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-a",
		Action:        domain.Action{Kind: domain.ActionText, Text: "hello world long interrupted string", Summary: "Blind Retry"},
	}); !errors.Is(err, ErrDispatchedNoAutoRetry) {
		t.Fatalf("expected ErrDispatchedNoAutoRetry for blind full-string retry, got %v", err)
	}

	// Fresh observation timestamp + new obsID at SAME TargetRevision MUST remain blocked!
	clockMu.Lock()
	curTime = curTime.Add(200 * time.Millisecond)
	obsCapTime.Store(curTime.UnixNano())
	clockMu.Unlock()
	obsID.Store("obs-verified-fresh")
	exec.mu.Lock()
	exec.fn = func(_ context.Context, act domain.Action) (domain.Outcome, ExecProgress, error) {
		return domain.OutcomeSubmitted, ExecProgress{DispatchedRunes: len([]rune(act.Text))}, nil
	}
	exec.mu.Unlock()
	if _, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-anti-replay",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "txt-3",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-prop-new",
		Action:        domain.Action{Kind: domain.ActionText, Text: "hello world long interrupted string", Summary: "Fresh Timestamp Same Rev"},
	}); !errors.Is(err, ErrDispatchedNoAutoRetry) {
		t.Fatalf("expected blind retry with fresh timestamp at SAME TargetRevision to stay blocked, got %v", err)
	}

	// Advancing TargetRevision strictly unblocks retry.
	targetRev.Store(2)
	if res, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-anti-replay",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "txt-4",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-prop-rev2",
		Action:        domain.Action{Kind: domain.ActionText, Text: "hello world long interrupted string", Summary: "Retry After TargetRev Advance"},
	}); err != nil || res.Outcome != domain.OutcomeSubmitted {
		t.Fatalf("expected retry after TargetRevision advance to succeed, got res=%+v err=%v", res, err)
	}

	// Verify MarkTextInterrupted stores verifiedObs.ObservationID rather than proposal.ObservationID.
	b.retryGuard.mu.Lock()
	// Check directly via a fresh interrupted text action.
	b.retryGuard.mu.Unlock()
	exec.mu.Lock()
	exec.fn = func(_ context.Context, act domain.Action) (domain.Outcome, ExecProgress, error) {
		return domain.OutcomeUnknown, ExecProgress{DispatchedRunes: 5, ProgressUnconfirmed: true}, context.Canceled
	}
	exec.mu.Unlock()
	obsID.Store("obs-verified-tag")
	_, _ = b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-anti-replay",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "txt-5",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-proposal-tag",
		Action:        domain.Action{Kind: domain.ActionText, Text: "unique interrupted text", Summary: "Interrupt"},
	})
	key := textInterruptKey{
		targetWindowID: "win-text",
		textHashPrefix: textHashPrefix16("unique interrupted text"),
		epoch:          b.CurrentEpoch(),
	}
	b.retryGuard.mu.Lock()
	entry := b.retryGuard.textInterrupts[key]
	b.retryGuard.mu.Unlock()
	if entry.observationID != "obs-verified-tag" || entry.targetRev != 2 {
		t.Fatalf("expected MarkTextInterrupted to store verifiedObs.ObservationID='obs-verified-tag' targetRev=2, got %+v", entry)
	}

	// Also verify direct DispatchedNoRetryGuard never lifts on fresh timestamp alone.
	guard := NewDispatchedNoRetryGuard()
	t0 := time.Now()
	guard.MarkTextInterrupted("win-x", "secret payload", 1, 5, "obs-1", t0)
	if err := guard.CheckTextRetryAllowed("win-x", "secret payload", 1, 5, "obs-2", t0.Add(10*time.Second)); !errors.Is(err, ErrDispatchedNoAutoRetry) {
		t.Fatalf("expected stale rev with newer timestamp blocked, got %v", err)
	}
	if err := guard.CheckTextRetryAllowed("win-x", "secret payload", 1, 6, "obs-1", t0); err != nil {
		t.Fatalf("expected newer TargetRevision to unblock, got %v", err)
	}
}

func TestWave11ObserveTokenStoreRedactionAndConcurrentDoubleSpend(t *testing.T) {
	var clockMu sync.Mutex
	now := time.Now()
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		now = now.Add(d)
		clockMu.Unlock()
	}

	var dispRev atomic.Uint64
	dispRev.Store(1)
	var tgtRev atomic.Uint64
	tgtRev.Store(1)
	var sensitiveMode atomic.Bool
	var selfPolluted atomic.Bool
	var secureInput atomic.Bool
	sampleJPEG := makeTestJPEG(t, 160, 120)

	var emptyWinID atomic.Bool
	b, err := NewSafetyBroker(Config{
		SessionID:       "sess-obs",
		Executor:        &progressStubExec{},
		RelaxedApproval: true,
		NowFn:           nowFn,
		Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			wid := "win-1"
			if emptyWinID.Load() {
				wid = ""
			}
			return domain.ObservationSnapshot{
				ObservationID:   p.ObservationID,
				SessionID:       p.SessionID,
				Epoch:           p.Epoch,
				DisplayRevision: dispRev.Load(),
				TargetRevision:  tgtRev.Load(),
				CapturedAt:      nowFn(),
				SelfPolluted:    selfPolluted.Load(),
				EncodedJPEG:     sampleJPEG,
				ActiveWindow: domain.WindowIdentity{
					WindowID:             wid,
					PID:                  700,
					ProcessStartUnixNano: 10,
					AppID:                "com.1password.1password",
					Title:                "My Bank Password",
					Integrity:            domain.IntegrityMedium,
					SensitiveApp:         sensitiveMode.Load(),
					IsSecureInput:        secureInput.Load(),
				},
			}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	b.SetTakeoverMonitorHealthy(true)
	// Even in full_auto, MCP observations MUST redact sensitive, secure-input, and self-polluted snapshots!
	if err := b.SetApprovalTier(ApprovalTierFullAuto); err != nil {
		t.Fatal(err)
	}
	mcpCaller := ipc.VerifiedPrincipal{PrincipalID: "mcp-1", Role: domain.RoleMCP, InstanceGen: 1}
	sensitiveMode.Store(true)
	obsResp, err := b.Observe(context.Background(), mcpCaller, ipc.BrokerObserveRequest{IncludeImage: true})
	if err != nil {
		t.Fatalf("Observe sensitive: %v", err)
	}
	if !obsResp.Redacted || obsResp.JPEGBase64 != "" || obsResp.ActiveWindowTitle != "[REDACTED]" || obsResp.RedactionReason == "" {
		t.Fatalf("expected full redaction on sensitive window in full_auto, got %+v", obsResp)
	}
	redactedTok := obsResp.ObservationID
	if err := b.observeTokens.Peek(redactedTok, "mcp-1", domain.RoleMCP, "sess-obs", b.CurrentEpoch()); !errors.Is(err, ErrObserveTokenRedacted) {
		t.Fatalf("expected Peek on redacted token to fail with ErrObserveTokenRedacted, got %v", err)
	}

	sensitiveMode.Store(false)
	secureInput.Store(true)
	obsResp, err = b.Observe(context.Background(), mcpCaller, ipc.BrokerObserveRequest{IncludeImage: true})
	if err != nil || !obsResp.Redacted || obsResp.JPEGBase64 != "" || obsResp.ActiveWindowTitle != "[REDACTED]" {
		t.Fatalf("expected redaction on SecureInput, got %+v err=%v", obsResp, err)
	}

	secureInput.Store(false)
	selfPolluted.Store(true)
	obsResp, err = b.Observe(context.Background(), mcpCaller, ipc.BrokerObserveRequest{IncludeImage: true})
	if err != nil || !obsResp.Redacted || obsResp.JPEGBase64 != "" || obsResp.ActiveWindowTitle != "[REDACTED]" || obsResp.RedactionReason != "self_polluted" {
		t.Fatalf("expected redaction on self_polluted, got %+v err=%v", obsResp, err)
	}

	selfPolluted.Store(false)
	emptyWinID.Store(true)
	obsResp, err = b.Observe(context.Background(), mcpCaller, ipc.BrokerObserveRequest{IncludeImage: true})
	if err != nil {
		t.Fatalf("Observe empty WindowID: %v", err)
	}
	if err := b.observeTokens.Consume(obsResp.ObservationID, "mcp-1", domain.RoleMCP, "sess-obs", b.CurrentEpoch(), dispRev.Load(), tgtRev.Load()); !errors.Is(err, ErrObserveTokenRedacted) {
		t.Fatalf("expected empty WindowID observation token to fail with ErrObserveTokenRedacted, got %v", err)
	}
	emptyWinID.Store(false)

	// Token store single-use, PrincipalID binding, TTL, stale envelope, and capacity checks.
	store := NewObserveTokenStore(30*time.Second, 2, nowFn)
	t1, err := store.Issue("mcp-1", domain.RoleMCP, "sess-obs", 1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	t2, err := store.Issue("mcp-1", domain.RoleMCP, "sess-obs", 1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Issue("mcp-1", domain.RoleMCP, "sess-obs", 1, 1, 1); !errors.Is(err, ErrObserveTokenCapacity) {
		t.Fatalf("expected capacity error, got %v", err)
	}
	// Cross-principal consumption MUST be rejected!
	if err := store.Peek(t1, "mcp-2", domain.RoleMCP, "sess-obs", 1); !errors.Is(err, ErrObserveTokenStale) {
		t.Fatalf("expected cross-principal Peek rejection, got %v", err)
	}
	// Concurrent double-spend: exactly one goroutine succeeds.
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := store.Consume(t1, "mcp-1", domain.RoleMCP, "sess-obs", 1, 1, 1); err == nil {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("expected strictly 1 winner on concurrent token consume, got %d", wins.Load())
	}
	// Stale revision rejected and consumed.
	if err := store.Consume(t2, "mcp-1", domain.RoleMCP, "sess-obs", 1, 2, 1); !errors.Is(err, ErrObserveTokenStale) {
		t.Fatalf("expected ErrObserveTokenStale, got %v", err)
	}
	// Expiry > 30s rejected.
	t3, err := store.Issue("mcp-1", domain.RoleMCP, "sess-obs", 1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	advance(31 * time.Second)
	if err := store.Consume(t3, "mcp-1", domain.RoleMCP, "sess-obs", 1, 1, 1); !errors.Is(err, ErrObserveTokenExpired) {
		t.Fatalf("expected ErrObserveTokenExpired, got %v", err)
	}

	// Verify RoleMCP rejects unknown ObservationID and redacted token in SafetyBroker admission.
	if err := b.AcquireWriteLease("mcp-1", domain.RoleMCP); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-obs",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "mcp-bogus-obs",
		PrincipalID:   "mcp-1",
		PrincipalRole: domain.RoleMCP,
		ObservationID: "obs-fake-unknown",
		Action:        domain.Action{Kind: domain.ActionMove, TargetPoint: domain.Point{X: 10, Y: 10}},
	}); !errors.Is(err, ErrObserveTokenUnknown) {
		t.Fatalf("expected RoleMCP unknown obs rejection, got %v", err)
	}
	// Mint a fresh redacted token right before Propose check (redactedTok was issued before advance(31s)).
	sensitiveMode.Store(true)
	freshRedactedResp, err := b.Observe(context.Background(), mcpCaller, ipc.BrokerObserveRequest{IncludeImage: true})
	if err != nil || !freshRedactedResp.Redacted {
		t.Fatalf("expected fresh redacted observe, got %+v err=%v", freshRedactedResp, err)
	}
	if _, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-obs",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "mcp-redacted-obs",
		PrincipalID:   "mcp-1",
		PrincipalRole: domain.RoleMCP,
		ObservationID: freshRedactedResp.ObservationID,
		Action:        domain.Action{Kind: domain.ActionMove, TargetPoint: domain.Point{X: 10, Y: 10}},
	}); !errors.Is(err, ErrObserveTokenRedacted) {
		t.Fatalf("expected RoleMCP redacted obs rejection, got %v", err)
	}
}
