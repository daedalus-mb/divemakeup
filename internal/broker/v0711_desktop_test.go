package broker

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
)

func desktopPseudoWin() domain.WindowIdentity {
	return domain.WindowIdentity{
		WindowID:             "desktop",
		PID:                  0,
		ProcessStartUnixNano: 0,
		Integrity:            domain.IntegrityMedium,
	}
}

func newDesktopTestBroker(t *testing.T, tier ApprovalTier, obsFn func() domain.ObservationSnapshot) (*SafetyBroker, *fakeExecutor, chan ApprovalPrompt) {
	t.Helper()
	exec := &fakeExecutor{}
	prompts := make(chan ApprovalPrompt, 4)
	epochs := domain.NewEpochController()
	b, err := NewSafetyBroker(Config{
		SessionID:       "s-desktop",
		Epochs:          epochs,
		Executor:        exec,
		RelaxedApproval: tier == ApprovalTierRelaxedSafe || tier == ApprovalTierFullAuto,
		Verifier: func(_ context.Context, _ domain.ActionProposal) (domain.ObservationSnapshot, error) {
			return obsFn(), nil
		},
		ApprovalSink: func(p ApprovalPrompt) {
			prompts <- p
		},
		WindowLockObserver: func(_ context.Context) (domain.ObservationSnapshot, error) {
			return domain.ObservationSnapshot{
				SessionID:       "s-desktop",
				Epoch:           epochs.Current(),
				DisplayRevision: 1,
				TargetRevision:  1,
				CapturedAt:      time.Now(),
				ActiveWindow: domain.WindowIdentity{
					WindowID:             "win-lock-1",
					PID:                  4242,
					ProcessStartUnixNano: 777,
					AppID:                "com.apple.Safari",
					Integrity:            domain.IntegrityMedium,
				},
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	if err := b.SetApprovalTier(tier); err != nil {
		t.Fatalf("SetApprovalTier: %v", err)
	}
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}
	return b, exec, prompts
}

func desktopObs(epoch uint64, dispRev, targetRev uint64, win domain.WindowIdentity, modal *domain.WindowIdentity) domain.ObservationSnapshot {
	return domain.ObservationSnapshot{
		ObservationID:      "obs-desk",
		SessionID:          "s-desktop",
		Epoch:              epoch,
		DisplayRevision:    dispRev,
		TargetRevision:     targetRev,
		CapturedAt:         time.Now(),
		ActiveWindow:       win,
		TopModalWindow:     modal,
		TargetRegionDigest: "sha256:desktop-static",
	}
}

func TestBrokerDesktopAllowsOnlyDesktopLaunchingActions(t *testing.T) {
	ctx := context.Background()
	b, exec, _ := newDesktopTestBroker(t, ApprovalTierRelaxedSafe, func() domain.ObservationSnapshot {
		return desktopObs(1, 1, 1, desktopPseudoWin(), nil)
	})

	// 1. Allowed: open_app, open_url, hotkey (Cmd+Space) with TargetPID == 0.
	allowed := []domain.Action{
		{Kind: domain.ActionOpenApp, Text: "Safari"},
		{Kind: domain.ActionOpenURL, Text: "https://example.com"},
		{Kind: domain.ActionHotkey, Keys: []string{"cmd", "space"}},
	}
	for i, act := range allowed {
		res, err := b.Propose(ctx, domain.ActionProposal{
			SessionID:       "s-desktop",
			Epoch:           b.CurrentEpoch(),
			PrincipalID:     "rt-1",
			PrincipalRole:   domain.RoleRuntime,
			ActionID:        "allow-" + string(rune('a'+i)),
			DisplayRevision: 1,
			TargetRevision:  1,
			Action:          act,
		})
		if err != nil || (res.Outcome != domain.OutcomeSubmitted && res.Outcome != domain.OutcomeVerified) {
			t.Fatalf("action %q expected submitted/verified on desktop, got outcome=%v err=%v reason=%q", act.Kind, res.Outcome, err, res.Reason)
		}
	}
	if len(exec.executed) != 3 {
		t.Fatalf("expected 3 executed desktop actions, got %d", len(exec.executed))
	}
	for _, got := range exec.executed {
		if got.TargetPID != 0 {
			t.Fatalf("expected TargetPID=0 for desktop action %q, got %d", got.Kind, got.TargetPID)
		}
	}

	// 2. Denied: all pointer actions, text, press, focus_window, and non-launcher hotkeys.
	denied := []domain.Action{
		{Kind: domain.ActionMove, TargetPoint: domain.Point{X: 100, Y: 100}},
		{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 100, Y: 100}},
		{Kind: domain.ActionDoubleClick, TargetPoint: domain.Point{X: 100, Y: 100}},
		{Kind: domain.ActionRightClick, TargetPoint: domain.Point{X: 100, Y: 100}},
		{Kind: domain.ActionDrag, TargetPoint: domain.Point{X: 100, Y: 100}, EndPoint: domain.Point{X: 200, Y: 200}},
		{Kind: domain.ActionScroll, TargetPoint: domain.Point{X: 100, Y: 100}, DeltaY: 50},
		{Kind: domain.ActionText, Text: "hello"},
		{Kind: domain.ActionPress, Keys: []string{"enter"}},
		{Kind: domain.ActionFocusWindow, TargetWindowID: "desktop"},
		{Kind: domain.ActionHotkey, Keys: []string{"enter"}},
		{Kind: domain.ActionHotkey, Keys: []string{"command", "q"}},
		{Kind: domain.ActionHotkey, Keys: []string{"command", "w"}},
		{Kind: domain.ActionHotkey, Keys: []string{"cmd", "r"}},
		{Kind: domain.ActionHotkey, Keys: []string{"cmd", "s"}},
		{Kind: domain.ActionHotkey, Keys: []string{"cmd", "f2"}},
		{Kind: domain.ActionHotkey, Keys: []string{"cmd", "space"}, Hold: true},
		{Kind: domain.ActionHotkey, Keys: []string{}},
		{Kind: domain.ActionHotkey, Keys: []string{" ", "space"}},
		{Kind: domain.ActionHotkey, Keys: []string{"cmd", "cmd"}},
		{Kind: domain.ActionHotkey, Keys: []string{"cmd", "command", "space"}},
		{Kind: domain.ActionHotkey, Keys: []string{"cmd", "super"}},
		{Kind: domain.ActionHotkey, Keys: []string{"super"}},
	}
	for i, act := range denied {
		_, err := b.Propose(ctx, domain.ActionProposal{
			SessionID:       "s-desktop",
			Epoch:           b.CurrentEpoch(),
			PrincipalID:     "rt-1",
			PrincipalRole:   domain.RoleRuntime,
			ActionID:        "deny-" + string(rune('a'+i)),
			DisplayRevision: 1,
			TargetRevision:  1,
			Action:          act,
		})
		if err == nil {
			t.Fatalf("action %q keys=%v hold=%v expected rejection on desktop, got nil", act.Kind, act.Keys, act.Hold)
		}
		isMalformed := act.Kind == domain.ActionHotkey && len(act.Keys) == 2 && act.Keys[0] == " "
		wantErr := ErrTargetVerification
		if isMalformed {
			wantErr = ErrUnsupportedAction
		}
		if !errors.Is(err, wantErr) {
			t.Fatalf("action %q keys=%v hold=%v expected %v on desktop, got %v", act.Kind, act.Keys, act.Hold, wantErr, err)
		}
	}
	if len(exec.executed) != 3 {
		t.Fatalf("denied desktop actions must never execute, executed=%d", len(exec.executed))
	}

	// Also verify isDesktopAllowedAction rejects malformed/duplicate/held combos directly.
	directDenied := []domain.Action{
		{Kind: domain.ActionHotkey, Keys: nil},
		{Kind: domain.ActionHotkey, Keys: []string{" ", "space"}},
		{Kind: domain.ActionHotkey, Keys: []string{"cmd", "cmd"}},
		{Kind: domain.ActionHotkey, Keys: []string{"cmd", "command", "space"}},
		{Kind: domain.ActionHotkey, Keys: []string{"cmd", "space"}, Hold: true},
		{Kind: domain.ActionHotkey, Keys: []string{"enter"}},
		{Kind: domain.ActionHotkey, Keys: []string{"command", "q"}},
		{Kind: domain.ActionHotkey, Keys: []string{"command", "w"}},
		{Kind: domain.ActionHotkey, Keys: []string{"cmd", "r"}},
		{Kind: domain.ActionHotkey, Keys: []string{"cmd", "s"}},
		{Kind: domain.ActionHotkey, Keys: []string{"cmd", "super"}},
	}
	for _, act := range directDenied {
		if isDesktopAllowedAction(act) {
			t.Fatalf("isDesktopAllowedAction(%+v) = true, want false", act)
		}
	}

	// 3. Allowed canonical 2-key global launcher shortcuts.
	allowedHotkeys := [][]string{
		{"meta", "space"},
		{"ctrl", "space"},
		{"alt", "space"},
		{"option", "f2"},
		{"space", "Command"},
		{"windows", "space"},
	}
	if runtime.GOOS != "darwin" {
		allowedHotkeys = append(allowedHotkeys, []string{"Win", "r"}, []string{"super", "s"})
	}
	for i, keys := range allowedHotkeys {
		res, err := b.Propose(ctx, domain.ActionProposal{
			SessionID:       "s-desktop",
			Epoch:           b.CurrentEpoch(),
			PrincipalID:     "rt-1",
			PrincipalRole:   domain.RoleRuntime,
			ActionID:        "allow-hk-" + string(rune('a'+i)),
			DisplayRevision: 1,
			TargetRevision:  1,
			Action:          domain.Action{Kind: domain.ActionHotkey, Keys: keys},
		})
		if err != nil || (res.Outcome != domain.OutcomeSubmitted && res.Outcome != domain.OutcomeVerified) {
			t.Fatalf("launcher hotkey %v expected submitted/verified on desktop, got outcome=%v err=%v reason=%q", keys, res.Outcome, err, res.Reason)
		}
	}
	if len(exec.executed) != 3+len(allowedHotkeys) {
		t.Fatalf("expected %d executed desktop actions, got %d", 3+len(allowedHotkeys), len(exec.executed))
	}
}

func TestBrokerDesktopBlocksSecurityAndWindowLockStatesEvenInFullAuto(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		win  domain.WindowIdentity
		mod  *domain.WindowIdentity
		lock bool
	}{
		{
			name: "secure_input",
			win: domain.WindowIdentity{
				WindowID:      "desktop",
				PID:           0,
				Integrity:     domain.IntegrityMedium,
				IsSecureInput: true,
			},
		},
		{
			name: "sensitive_app",
			win: domain.WindowIdentity{
				WindowID:     "desktop",
				PID:          0,
				Integrity:    domain.IntegrityMedium,
				SensitiveApp: true,
			},
		},
		{
			name: "top_modal_present",
			win:  desktopPseudoWin(),
			mod: &domain.WindowIdentity{
				WindowID: "modal-1",
				PID:      900,
				IsModal:  true,
			},
		},
		{
			name: "non_medium_integrity",
			win: domain.WindowIdentity{
				WindowID:  "desktop",
				PID:       0,
				Integrity: domain.IntegrityHigh,
			},
		},
		{
			name: "window_lock_active_hotkey",
			win:  desktopPseudoWin(),
			lock: true,
		},
		{
			name: "window_lock_active_open_url",
			win:  desktopPseudoWin(),
			lock: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, exec, _ := newDesktopTestBroker(t, ApprovalTierFullAuto, func() domain.ObservationSnapshot {
				return desktopObs(1, 1, 1, tc.win, tc.mod)
			})
			if tc.lock {
				if _, err := b.SetWindowLock(ctx, true); err != nil {
					t.Fatalf("SetWindowLock: %v", err)
				}
			}
			act := domain.Action{Kind: domain.ActionHotkey, Keys: []string{"cmd", "space"}}
			if tc.name == "window_lock_active_open_url" {
				act = domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com"}
			}
			_, err := b.Propose(ctx, domain.ActionProposal{
				SessionID:       "s-desktop",
				Epoch:           b.CurrentEpoch(),
				PrincipalID:     "rt-1",
				PrincipalRole:   domain.RoleRuntime,
				ActionID:        "blk-" + tc.name,
				DisplayRevision: 1,
				TargetRevision:  1,
				Action:          act,
			})
			if err == nil {
				t.Fatalf("expected desktop action blocked for %s", tc.name)
			}
			if tc.name == "window_lock_active_hotkey" && !errors.Is(err, ErrWindowLockActionOutsideScope) {
				t.Fatalf("expected ErrWindowLockActionOutsideScope for hotkey under window lock, got %v", err)
			}
			if tc.name == "window_lock_active_open_url" && !errors.Is(err, ErrWindowLockFocusDrifted) {
				t.Fatalf("expected ErrWindowLockFocusDrifted for open_url under window lock, got %v", err)
			}
			if len(exec.executed) != 0 {
				t.Fatalf("executor must not run when %s", tc.name)
			}
		})
	}
}

func TestBrokerDesktopApprovalReVerification(t *testing.T) {
	ctx := context.Background()
	approver := approverPrincipal()

	t.Run("matching_desktop_passes_approval", func(t *testing.T) {
		b, exec, prompts := newDesktopTestBroker(t, ApprovalTierStrict, func() domain.ObservationSnapshot {
			return desktopObs(1, 1, 1, desktopPseudoWin(), nil)
		})
		res, err := b.Propose(ctx, domain.ActionProposal{
			SessionID:       "s-desktop",
			Epoch:           b.CurrentEpoch(),
			PrincipalID:     "rt-1",
			PrincipalRole:   domain.RoleRuntime,
			ActionID:        "desk-appr-ok",
			DisplayRevision: 1,
			TargetRevision:  1,
			Action:          domain.Action{Kind: domain.ActionHotkey, Keys: []string{"cmd", "space"}},
		})
		if err != nil || !res.ApprovalRequired {
			t.Fatalf("expected approval required in strict tier, got res=%+v err=%v", res, err)
		}
		prompt := <-prompts
		subRes, subErr := b.SubmitApproval(ctx, approver, ApprovalSubmission{
			ChallengeID:    prompt.ChallengeID,
			ChallengeNonce: prompt.ChallengeNonce,
			Epoch:          prompt.Epoch,
			Approved:       true,
		})
		if subErr != nil || (subRes.Outcome != domain.OutcomeSubmitted && subRes.Outcome != domain.OutcomeVerified) {
			t.Fatalf("expected desktop approval dispatch to succeed, got res=%+v err=%v", subRes, subErr)
		}
		if len(exec.executed) != 1 || exec.executed[0].TargetPID != 0 {
			t.Fatalf("expected 1 executed hotkey with TargetPID=0, got %+v", exec.executed)
		}
	})

	t.Run("display_revision_drift_fails_approval", func(t *testing.T) {
		var mu sync.Mutex
		dispRev := uint64(1)
		b, exec, prompts := newDesktopTestBroker(t, ApprovalTierStrict, func() domain.ObservationSnapshot {
			mu.Lock()
			r := dispRev
			mu.Unlock()
			return desktopObs(1, r, 1, desktopPseudoWin(), nil)
		})
		res, err := b.Propose(ctx, domain.ActionProposal{
			SessionID:       "s-desktop",
			Epoch:           b.CurrentEpoch(),
			PrincipalID:     "rt-1",
			PrincipalRole:   domain.RoleRuntime,
			ActionID:        "desk-appr-drift",
			DisplayRevision: 1,
			TargetRevision:  1,
			Action:          domain.Action{Kind: domain.ActionHotkey, Keys: []string{"cmd", "space"}},
		})
		if err != nil || !res.ApprovalRequired {
			t.Fatalf("expected approval required, got res=%+v err=%v", res, err)
		}
		prompt := <-prompts
		mu.Lock()
		dispRev = 2
		mu.Unlock()
		_, subErr := b.SubmitApproval(ctx, approver, ApprovalSubmission{
			ChallengeID:    prompt.ChallengeID,
			ChallengeNonce: prompt.ChallengeNonce,
			Epoch:          prompt.Epoch,
			Approved:       true,
		})
		if !errors.Is(subErr, ErrTargetVerification) {
			t.Fatalf("expected ErrTargetVerification on display revision drift, got %v", subErr)
		}
		if len(exec.executed) != 0 {
			t.Fatalf("executor must not run after drift, got %+v", exec.executed)
		}
	})
}

func TestBrokerStatusExposesLockdownModeFlag(t *testing.T) {
	dir := t.TempDir()
	d, err := NewDaemon(DaemonConfig{
		SocketPath: filepath.Join(dir, "ldm.sock"),
		BrokerConfig: Config{
			SessionID:           "s-ldm",
			Epochs:              domain.NewEpochController(),
			Executor:            &fakeExecutor{},
			LockdownModeEnabled: true,
			Verifier: func(_ context.Context, _ domain.ActionProposal) (domain.ObservationSnapshot, error) {
				return desktopObs(1, 1, 1, desktopPseudoWin(), nil), nil
			},
		},
	})
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	defer func() { _ = d.Close() }()

	respAny, err := d.handleIPC(context.Background(), ipc.VerifiedPrincipal{
		PrincipalID: "ui-1",
		Role:        domain.RoleUI,
		InstanceGen: 1,
	}, ipc.MsgBrokerStatus, nil)
	if err != nil {
		t.Fatalf("handleIPC MsgBrokerStatus: %v", err)
	}
	resp, ok := respAny.(ipc.BrokerStatusResponse)
	if !ok || !resp.LockdownModeEnabled {
		t.Fatalf("expected BrokerStatusResponse.LockdownModeEnabled=true, got %+v", respAny)
	}
}
