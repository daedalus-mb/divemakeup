package broker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
)

type fakeExecutor struct {
	mu              sync.Mutex
	executed        []domain.Action
	releasedKeys    []string
	releasedButtons []string
	executeFn       func(ctx context.Context, act domain.Action) (domain.Outcome, error)
	releaseKeyFn    func(k string) error
	releaseBtnFn    func(b string) error
}

func (f *fakeExecutor) Execute(ctx context.Context, act domain.Action) (domain.Outcome, error) {
	if f.executeFn != nil {
		out, err := f.executeFn(ctx, act)
		f.mu.Lock()
		f.executed = append(f.executed, act)
		f.mu.Unlock()
		return out, err
	}
	f.mu.Lock()
	f.executed = append(f.executed, act)
	f.mu.Unlock()
	return domain.OutcomeVerified, nil
}

func (f *fakeExecutor) ReleaseKey(k string) error {
	if f.releaseKeyFn != nil {
		if err := f.releaseKeyFn(k); err != nil {
			return err
		}
	}
	f.mu.Lock()
	f.releasedKeys = append(f.releasedKeys, k)
	f.mu.Unlock()
	return nil
}

func (f *fakeExecutor) ReleaseButton(b string) error {
	if f.releaseBtnFn != nil {
		if err := f.releaseBtnFn(b); err != nil {
			return err
		}
	}
	f.mu.Lock()
	f.releasedButtons = append(f.releasedButtons, b)
	f.mu.Unlock()
	return nil
}

func (f *fakeExecutor) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.executed)
}

func (f *fakeExecutor) lastAction() domain.Action {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.executed[len(f.executed)-1]
}

func defaultVerifier(obs domain.ObservationSnapshot) TargetVerifier {
	return func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
		out := obs
		if out.ObservationID == "" {
			out.ObservationID = p.ObservationID
		}
		if out.SessionID == "" {
			out.SessionID = p.SessionID
		}
		if out.Epoch == 0 {
			out.Epoch = p.Epoch
		}
		if out.CapturedAt.IsZero() {
			out.CapturedAt = time.Now()
		}
		if out.ActiveWindow.WindowID == "" {
			out.ActiveWindow = domain.WindowIdentity{
				WindowID:             "win-1",
				PID:                  42,
				ProcessStartUnixNano: 1000,
				AppID:                "com.example.app",
				Title:                "Document",
				Integrity:            domain.IntegrityMedium,
			}
		}
		return out, nil
	}
}

func approverPrincipal() ipc.VerifiedPrincipal {
	return ipc.VerifiedPrincipal{
		PrincipalID: "approval-1",
		Role:        domain.RoleApproval,
		InstanceGen: 1,
	}
}

func newTestBroker(t *testing.T, exec *fakeExecutor, verifier TargetVerifier, sink func(ApprovalPrompt)) *SafetyBroker {
	t.Helper()
	if verifier == nil {
		verifier = defaultVerifier(domain.ObservationSnapshot{})
	}
	b, err := NewSafetyBroker(Config{
		SessionID:    "sess-1",
		Executor:     exec,
		Verifier:     verifier,
		ApprovalSink: sink,
		Quiet:        NewQuietPeriodGuard(QuietPeriodConfig{}),
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	return b
}

func TestRequireNonNilVerifierAndConservativeDefault(t *testing.T) {
	exec := &fakeExecutor{}
	if _, err := NewSafetyBroker(Config{SessionID: "sess-1", Executor: exec}); err == nil {
		t.Fatal("expected NewSafetyBroker without Verifier to fail closed")
	}

	b, err := NewSafetyBroker(Config{
		SessionID: "sess-1",
		Executor:  exec,
		Verifier:  defaultVerifier(domain.ObservationSnapshot{}),
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	if !b.conservativeMode.Load() {
		t.Fatal("expected conservativeMode to default to true")
	}
	if b.monitorHealthy.Load() {
		t.Fatal("expected monitorHealthy to default to false (fail-closed at startup)")
	}
}

func TestRequireHealthyMonitorAtStartup(t *testing.T) {
	exec := &fakeExecutor{}
	b, err := NewSafetyBroker(Config{
		SessionID: "sess-1",
		Executor:  exec,
		Verifier:  defaultVerifier(domain.ObservationSnapshot{}),
		Quiet:     NewQuietPeriodGuard(QuietPeriodConfig{}),
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}

	_, err = b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-startup",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action:        domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
	})
	if !errors.Is(err, ErrMonitorUnhealthy) {
		t.Fatalf("expected ErrMonitorUnhealthy before health confirmation, got %v", err)
	}
	if exec.count() != 0 {
		t.Fatal("executor must not run when monitor is unhealthy")
	}
}

func TestRejectEmptyPrincipalWithoutLease(t *testing.T) {
	exec := &fakeExecutor{}
	b := newTestBroker(t, exec, nil, nil)

	_, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-empty",
		PrincipalID:   "",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action:        domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
	})
	if !errors.Is(err, ErrNoWriteLease) {
		t.Fatalf("expected ErrNoWriteLease for empty principal without lease, got %v", err)
	}
	if exec.count() != 0 {
		t.Fatal("executor must not run for empty principal")
	}
}

func TestRejectCrossSessionProposal(t *testing.T) {
	exec := &fakeExecutor{}
	var prompts int
	b := newTestBroker(t, exec, nil, func(ApprovalPrompt) { prompts++ })
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}

	_, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "other-session",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-cross-sess",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL2Interactive},
	})
	if !errors.Is(err, ErrNoWriteLease) {
		t.Fatalf("expected ErrNoWriteLease for cross-session proposal, got %v", err)
	}
	if prompts != 0 || exec.count() != 0 {
		t.Fatal("cross-session proposal must not mint challenge or execute")
	}
}

func TestRejectUnknownWriterRoleAndMismatchedRole(t *testing.T) {
	exec := &fakeExecutor{}
	b := newTestBroker(t, exec, nil, nil)

	for _, bad := range []domain.PrincipalRole{"", "admin", domain.RoleApproval, domain.RoleSupervisor} {
		if err := b.AcquireWriteLease("p-1", bad); err == nil {
			t.Fatalf("expected role %q to be rejected for write lease", bad)
		}
	}
	if err := b.AcquireWriteLease("", domain.RoleRuntime); err == nil {
		t.Fatal("expected empty principalID to be rejected")
	}

	if err := b.AcquireWriteLease("mcp-1", domain.RoleMCP); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}
	// Second MCP client conflicts.
	if err := b.AcquireWriteLease("mcp-2", domain.RoleMCP); !errors.Is(err, ErrWriteLeaseConflict) {
		t.Fatalf("expected ErrWriteLeaseConflict, got %v", err)
	}
	// Same ID with mismatched role MUST be rejected.
	_, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-role-mismatch",
		PrincipalID:   "mcp-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action:        domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
	})
	if !errors.Is(err, ErrNoWriteLease) {
		t.Fatalf("expected ErrNoWriteLease on role mismatch, got %v", err)
	}
}

func TestServerAuthoritativeRiskFloorAndMoveHold(t *testing.T) {
	exec := &fakeExecutor{}
	var gotPrompt *ApprovalPrompt
	b := newTestBroker(t, exec, nil, func(p ApprovalPrompt) {
		cp := p
		gotPrompt = &cp
	})
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}

	// Client claims L1 for Move + Hold + ShiftLeft + MouseButton; server MUST elevate to L2 and require approval.
	res, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-hold-move",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action: domain.Action{
			Kind:        domain.ActionMove,
			BaseRisk:    domain.RiskL1LowImpact,
			Keys:        []string{"ShiftLeft"},
			MouseButton: "left",
			Hold:        true,
			Summary:     "Drag selection",
		},
	})
	if err != nil || !res.ApprovalRequired || gotPrompt == nil {
		t.Fatalf("expected hold-move to require approval, got res=%+v prompt=%v err=%v", res, gotPrompt, err)
	}
	if gotPrompt.EffectiveRisk < domain.RiskL2Interactive {
		t.Fatalf("expected server-computed risk >= L2, got %v", gotPrompt.EffectiveRisk)
	}
	if exec.count() != 0 {
		t.Fatal("hold-move must not execute before approval")
	}

	// Unknown action kind MUST fail closed.
	_, err = b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-unknown-kind",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-2",
		Action:        domain.Action{Kind: domain.ActionKind("shell_exec"), BaseRisk: domain.RiskL0ReadOnly},
	})
	if !errors.Is(err, ErrUnsupportedAction) {
		t.Fatalf("expected ErrUnsupportedAction, got %v", err)
	}
}

func TestApprovalIsolationAndReplayProtection(t *testing.T) {
	exec := &fakeExecutor{}
	var modalOccluding atomic.Bool
	var latestPrompt ApprovalPrompt

	b := newTestBroker(t, exec, func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
		var modal *domain.WindowIdentity
		if modalOccluding.Load() {
			modal = &domain.WindowIdentity{WindowID: "modal-1", IsModal: true}
		}
		return domain.ObservationSnapshot{
			ObservationID:      p.ObservationID,
			SessionID:          p.SessionID,
			Epoch:              p.Epoch,
			DisplayRevision:    1,
			TargetRevision:     10,
			TargetRegionDigest: "sha256:abc",
			CapturedAt:         time.Now(),
			ActiveWindow: domain.WindowIdentity{
				WindowID:             "win-1",
				PID:                  42,
				ProcessStartUnixNano: 1000,
				Integrity:            domain.IntegrityMedium,
			},
			TopModalWindow: modal,
		}, nil
	}, func(p ApprovalPrompt) {
		latestPrompt = p
	})

	if err := b.AcquireWriteLease("mcp-claude", domain.RoleMCP); err != nil {
		t.Fatalf("acquire lease: %v", err)
	}
	obsResp, err := b.Observe(context.Background(), ipc.VerifiedPrincipal{
		PrincipalID: "mcp-claude",
		Role:        domain.RoleMCP,
		InstanceGen: 1,
	}, ipc.BrokerObserveRequest{})
	if err != nil || obsResp.ObservationID == "" {
		t.Fatalf("broker observe failed: resp=%+v err=%v", obsResp, err)
	}

	prop := domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-iso-1",
		PrincipalID:   "mcp-claude",
		PrincipalRole: domain.RoleMCP,
		ObservationID: obsResp.ObservationID,
		Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL2Interactive, Summary: "Click Export"},
	}
	res, err := b.Propose(context.Background(), prop)
	if err != nil || !res.ApprovalRequired || res.ChallengeID == "" {
		t.Fatalf("expected approval required, got res=%+v err=%v", res, err)
	}
	if latestPrompt.ChallengeID != res.ChallengeID || latestPrompt.ChallengeNonce == "" {
		t.Fatalf("expected isolated sink to receive challenge with nonce")
	}

	// Non-approval principal attempting SubmitApproval MUST be rejected.
	if _, err := b.SubmitApproval(context.Background(), ipc.VerifiedPrincipal{
		PrincipalID: "ui-1",
		Role:        domain.RoleUI,
		InstanceGen: 1,
	}, ApprovalSubmission{
		ChallengeID:    latestPrompt.ChallengeID,
		ChallengeNonce: latestPrompt.ChallengeNonce,
		Epoch:          latestPrompt.Epoch,
		Approved:       true,
	}); !errors.Is(err, ErrApprovalRoleRequired) {
		t.Fatalf("expected ErrApprovalRoleRequired, got %v", err)
	}

	// Modal appearing before approval submission MUST reject post-approval execution AND consume challenge.
	modalOccluding.Store(true)
	if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    latestPrompt.ChallengeID,
		ChallengeNonce: latestPrompt.ChallengeNonce,
		Epoch:          latestPrompt.Epoch,
		Approved:       true,
	}); !errors.Is(err, ErrTargetVerification) {
		t.Fatalf("expected ErrTargetVerification when modal occludes, got %v", err)
	}

	// Replaying consumed challenge after modal clears MUST fail.
	modalOccluding.Store(false)
	if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    latestPrompt.ChallengeID,
		ChallengeNonce: latestPrompt.ChallengeNonce,
		Epoch:          latestPrompt.Epoch,
		Approved:       true,
	}); !errors.Is(err, ErrInvalidApproval) {
		t.Fatalf("replayed challenge must fail with ErrInvalidApproval, got %v", err)
	}
	if exec.count() != 0 {
		t.Fatal("executor must not have executed")
	}
}

func TestDuplicatePendingActionIDAndMissingActionID(t *testing.T) {
	exec := &fakeExecutor{}
	var promptCount int
	var firstPrompt ApprovalPrompt
	b := newTestBroker(t, exec, nil, func(p ApprovalPrompt) {
		promptCount++
		firstPrompt = p
	})
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}

	// Missing ActionID rejected.
	_, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action:        domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
	})
	if !errors.Is(err, ErrMissingActionID) {
		t.Fatalf("expected ErrMissingActionID, got %v", err)
	}

	prop := domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-dup",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL2Interactive, Summary: "Submit"},
	}
	if _, err := b.Propose(context.Background(), prop); err != nil {
		t.Fatalf("first Propose: %v", err)
	}
	// Second proposal with same ActionID while first is still pending MUST fail.
	if _, err := b.Propose(context.Background(), prop); !errors.Is(err, ErrDuplicateActionID) {
		t.Fatalf("expected ErrDuplicateActionID for duplicate pending action, got %v", err)
	}
	if promptCount != 1 {
		t.Fatalf("expected exactly 1 approval prompt, got %d", promptCount)
	}

	// Approve once -> executes once.
	res, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    firstPrompt.ChallengeID,
		ChallengeNonce: firstPrompt.ChallengeNonce,
		Epoch:          firstPrompt.Epoch,
		Approved:       true,
	})
	if err != nil || res.Outcome != domain.OutcomeVerified || exec.count() != 1 {
		t.Fatalf("expected single verified execution, got res=%+v count=%d err=%v", res, exec.count(), err)
	}
}

func TestApprovalTargetInstanceChanged(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*domain.ObservationSnapshot)
	}{
		{"window_id_changed", func(o *domain.ObservationSnapshot) { o.ActiveWindow.WindowID = "win-2" }},
		{"pid_changed", func(o *domain.ObservationSnapshot) { o.ActiveWindow.PID = 99 }},
		{"proc_start_changed", func(o *domain.ObservationSnapshot) { o.ActiveWindow.ProcessStartUnixNano = 2000 }},
		{"display_rev_changed", func(o *domain.ObservationSnapshot) { o.DisplayRevision = 2 }},
		{"target_rev_regressed", func(o *domain.ObservationSnapshot) { o.TargetRevision = 9 }},
		{"bounds_changed", func(o *domain.ObservationSnapshot) {
			o.ActiveWindow.Bounds = domain.Rect{X: 50, Y: 0, Width: 1000, Height: 800}
		}},
		{"region_digest_changed", func(o *domain.ObservationSnapshot) { o.TargetRegionDigest = "sha256:changed" }},
		{"integrity_unknown", func(o *domain.ObservationSnapshot) { o.ActiveWindow.Integrity = domain.IntegrityUnknown }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exec := &fakeExecutor{}
			var calls atomic.Int32
			var prompt ApprovalPrompt

			b := newTestBroker(t, exec, func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
				obs := domain.ObservationSnapshot{
					ObservationID:      p.ObservationID,
					SessionID:          p.SessionID,
					Epoch:              p.Epoch,
					DisplayRevision:    1,
					TargetRevision:     10,
					TargetRegionDigest: "sha256:orig",
					CapturedAt:         time.Now(),
					ActiveWindow: domain.WindowIdentity{
						WindowID:             "win-1",
						PID:                  42,
						ProcessStartUnixNano: 1000,
						Integrity:            domain.IntegrityMedium,
						Bounds:               domain.Rect{X: 0, Y: 0, Width: 1000, Height: 800},
					},
				}
				if calls.Add(1) > 1 {
					tc.mutate(&obs)
				}
				return obs, nil
			}, func(p ApprovalPrompt) { prompt = p })

			_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)
			_, err := b.Propose(context.Background(), domain.ActionProposal{
				SessionID:     "sess-1",
				Epoch:         b.CurrentEpoch(),
				ActionID:      "act-" + tc.name,
				PrincipalID:   "rt-1",
				PrincipalRole: domain.RoleRuntime,
				ObservationID: "obs-1",
				Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL2Interactive},
			})
			if err != nil {
				t.Fatalf("Propose: %v", err)
			}

			_, err = b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
				ChallengeID:    prompt.ChallengeID,
				ChallengeNonce: prompt.ChallengeNonce,
				Epoch:          prompt.Epoch,
				Approved:       true,
			})
			if !errors.Is(err, ErrTargetVerification) {
				t.Fatalf("%s: expected ErrTargetVerification, got %v", tc.name, err)
			}
			if exec.count() != 0 {
				t.Fatalf("%s: drifted target must not execute", tc.name)
			}
		})
	}
}

func TestApprovalAfterProposalDeadlineAndPolicyChange(t *testing.T) {
	now := time.Now()
	clock := func() time.Time { return now }

	exec := &fakeExecutor{}
	var prompt ApprovalPrompt
	clockVerifier := func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
		return domain.ObservationSnapshot{
			ObservationID: p.ObservationID,
			SessionID:     p.SessionID,
			Epoch:         p.Epoch,
			CapturedAt:    clock(),
			ActiveWindow: domain.WindowIdentity{
				WindowID:             "win-1",
				PID:                  42,
				ProcessStartUnixNano: 1000,
				Integrity:            domain.IntegrityMedium,
			},
		}, nil
	}
	b, err := NewSafetyBroker(Config{
		SessionID:    "sess-1",
		Executor:     exec,
		Verifier:     clockVerifier,
		ApprovalSink: func(p ApprovalPrompt) { prompt = p },
		Quiet:        NewQuietPeriodGuardWithClock(QuietPeriodConfig{Pointer: 500 * time.Millisecond}, clock),
		NowFn:        clock,
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

	// 1. Deadline expires during approval review -> MUST reject.
	_, err = b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-deadline",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Deadline:      now.Add(10 * time.Second),
		Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL2Interactive},
	})
	if err != nil {
		t.Fatalf("Propose deadline: %v", err)
	}
	now = now.Add(15 * time.Second)
	if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    prompt.ChallengeID,
		ChallengeNonce: prompt.ChallengeNonce,
		Epoch:          prompt.Epoch,
		Approved:       true,
	}); !errors.Is(err, ErrInvalidApproval) && !errors.Is(err, ErrDeadlineExpired) {
		t.Fatalf("expected deadline expiry rejection, got %v", err)
	}

	// 2. Policy revision changes during approval -> MUST invalidate old challenge.
	_, err = b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-pol",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-2",
		Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL2Interactive},
	})
	if err != nil {
		t.Fatalf("Propose policy: %v", err)
	}
	b.BumpPolicyRevision()
	if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    prompt.ChallengeID,
		ChallengeNonce: prompt.ChallengeNonce,
		Epoch:          prompt.Epoch,
		Approved:       true,
	}); !errors.Is(err, ErrInvalidApproval) {
		t.Fatalf("expected ErrInvalidApproval after policy change, got %v", err)
	}

	// 3. Quiet period activated during approval -> MUST reject.
	_, err = b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-quiet",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-3",
		Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL2Interactive},
	})
	if err != nil {
		t.Fatalf("Propose quiet: %v", err)
	}
	b.quiet.RecordPointer()
	if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    prompt.ChallengeID,
		ChallengeNonce: prompt.ChallengeNonce,
		Epoch:          prompt.Epoch,
		Approved:       true,
	}); !errors.Is(err, ErrQuietPeriodActive) {
		t.Fatalf("expected ErrQuietPeriodActive after human input during approval, got %v", err)
	}
	if exec.count() != 0 {
		t.Fatal("no action should have executed")
	}
}

func TestApprovalActionImmutable(t *testing.T) {
	exec := &fakeExecutor{}
	var prompt ApprovalPrompt
	b := newTestBroker(t, exec, nil, func(p ApprovalPrompt) { prompt = p })
	_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

	keys := []string{"ControlLeft", "c"}
	prop := domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-immut",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action: domain.Action{
			Kind:     domain.ActionHotkey,
			BaseRisk: domain.RiskL2Interactive,
			Keys:     keys,
			Summary:  "Copy selection",
		},
	}
	if _, err := b.Propose(context.Background(), prop); err != nil {
		t.Fatalf("Propose: %v", err)
	}

	// Mutate caller's slice and struct AFTER proposing.
	keys[1] = "q"
	prop.Action.Text = "malicious"

	if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    prompt.ChallengeID,
		ChallengeNonce: prompt.ChallengeNonce,
		Epoch:          prompt.Epoch,
		Approved:       true,
	}); err != nil {
		t.Fatalf("SubmitApproval: %v", err)
	}

	got := exec.lastAction()
	if !slices.Equal(got.Keys, []string{"ControlLeft", "c"}) {
		t.Fatalf("caller mutated pending approval keys! got %v", got.Keys)
	}
}

func TestTakeoverDuringVerification(t *testing.T) {
	exec := &fakeExecutor{}
	enteredVerifier := make(chan struct{})
	releaseVerifier := make(chan struct{})

	b := newTestBroker(t, exec, func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
		close(enteredVerifier)
		<-releaseVerifier
		return domain.ObservationSnapshot{
			ObservationID: p.ObservationID,
			SessionID:     p.SessionID,
			Epoch:         p.Epoch,
			CapturedAt:    time.Now(),
			ActiveWindow: domain.WindowIdentity{
				WindowID:             "win-1",
				PID:                  42,
				ProcessStartUnixNano: 1000,
				Integrity:            domain.IntegrityMedium,
			},
		}, nil
	}, nil)
	_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

	done := make(chan error, 1)
	go func() {
		_, err := b.Propose(context.Background(), domain.ActionProposal{
			SessionID:     "sess-1",
			Epoch:         b.CurrentEpoch(),
			ActionID:      "act-takeover-verify",
			PrincipalID:   "rt-1",
			PrincipalRole: domain.RoleRuntime,
			ObservationID: "obs-1",
			Action:        domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
		})
		done <- err
	}()

	<-enteredVerifier
	timing := b.HandleTakeover(domain.RevokeHumanTakeover, "physical mouse move during verify")
	if timing.NewEpoch <= timing.OldEpoch {
		t.Fatal("HandleTakeover must advance epoch")
	}
	close(releaseVerifier)

	err := <-done
	if !errors.Is(err, ErrStaleEpoch) && !errors.Is(err, ErrQuietPeriodActive) {
		t.Fatalf("expected stale epoch / quiet rejection after takeover during verify, got %v", err)
	}
	if exec.count() != 0 {
		t.Fatal("executor MUST NEVER run after takeover revoked epoch")
	}
}

func TestLedgerPersistenceFailureAndReleaseFailureRetainsOwnership(t *testing.T) {
	// 1. Persistence failure MUST block Hold action before OS execution.
	dirAsFile := t.TempDir() // snapshotPath points to existing directory -> persistLocked fails
	exec := &fakeExecutor{}
	var prompt ApprovalPrompt
	b, err := NewSafetyBroker(Config{
		SessionID:    "sess-1",
		Executor:     exec,
		Ledger:       NewInputLedger("sess-1", 1, dirAsFile),
		Verifier:     defaultVerifier(domain.ObservationSnapshot{}),
		ApprovalSink: func(p ApprovalPrompt) { prompt = p },
		Quiet:        NewQuietPeriodGuard(QuietPeriodConfig{}),
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

	_, err = b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-persist-fail",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action: domain.Action{
			Kind:        domain.ActionMove,
			Keys:        []string{"ShiftLeft"},
			MouseButton: "left",
			Hold:        true,
		},
	})
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	_, err = b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    prompt.ChallengeID,
		ChallengeNonce: prompt.ChallengeNonce,
		Epoch:          prompt.Epoch,
		Approved:       true,
	})
	if err == nil {
		t.Fatal("expected persistence failure to fail closed")
	}
	if exec.count() != 0 {
		t.Fatal("executor must not run when ledger persistence fails")
	}

	// 2. Release failure or nil releaser MUST retain ownership in ledger and persisted snapshot.
	snapPath := filepath.Join(t.TempDir(), "ledger.json")
	ledger := NewInputLedger("sess-1", 1, snapPath)
	if err := ledger.MarkKeyDown(1, "ShiftLeft"); err != nil {
		t.Fatalf("MarkKeyDown: %v", err)
	}
	if err := ledger.MarkButtonDown(1, "left"); err != nil {
		t.Fatalf("MarkButtonDown: %v", err)
	}

	// Nil releasers MUST fail and retain both entries.
	if err := ledger.ReleaseOwned(2, nil, nil); err == nil {
		t.Fatal("expected error when releasers are nil")
	}
	snap, err := ReadSnapshotForSession(snapPath, "sess-1")
	if err != nil {
		t.Fatalf("ReadSnapshotForSession: %v", err)
	}
	if !slices.Equal(snap.OwnedKeys, []string{"ShiftLeft"}) || !slices.Equal(snap.OwnedButtons, []string{"left"}) {
		t.Fatalf("expected entries retained on nil releaser, got keys=%v btns=%v", snap.OwnedKeys, snap.OwnedButtons)
	}

	// Partial failure: button succeeds, key fails -> button removed, key retained.
	releaseErr := errors.New("os release failed")
	err = ledger.ReleaseOwned(3, func(string) error { return releaseErr }, func(string) error { return nil })
	if !errors.Is(err, releaseErr) {
		t.Fatalf("expected joined release error, got %v", err)
	}
	snap, err = ReadSnapshotForSession(snapPath, "sess-1")
	if err != nil {
		t.Fatalf("ReadSnapshotForSession: %v", err)
	}
	if !slices.Equal(snap.OwnedKeys, []string{"ShiftLeft"}) || len(snap.OwnedButtons) != 0 {
		t.Fatalf("expected ShiftLeft retained and left cleared, got keys=%v btns=%v", snap.OwnedKeys, snap.OwnedButtons)
	}

	// Verify ReadSnapshot rejects oversized / invalid / wrong-session files.
	if _, err := ReadSnapshotForSession(snapPath, "wrong-session"); !errors.Is(err, ErrInvalidSnapshot) {
		t.Fatalf("expected ErrInvalidSnapshot on wrong session, got %v", err)
	}
	badPath := filepath.Join(t.TempDir(), "bad.json")
	_ = os.WriteFile(badPath, []byte(`{"version":1,"session_id":"sess-1","unknown_field":true}`), 0o600)
	if _, err := ReadSnapshot(badPath); !errors.Is(err, ErrInvalidSnapshot) {
		t.Fatalf("expected ErrInvalidSnapshot on unknown JSON field, got %v", err)
	}
}

func TestTakeoverDuringExecutionCancelsAndSerializesCleanup(t *testing.T) {
	inExecute := make(chan struct{})
	execCanceled := make(chan struct{})
	var activeOps atomic.Int32
	var overlapDetected atomic.Bool

	exec := &fakeExecutor{
		executeFn: func(ctx context.Context, _ domain.Action) (domain.Outcome, error) {
			if activeOps.Add(1) > 1 {
				overlapDetected.Store(true)
			}
			defer activeOps.Add(-1)
			close(inExecute)
			<-ctx.Done()
			close(execCanceled)
			return domain.OutcomeSubmitted, ctx.Err()
		},
		releaseKeyFn: func(_ string) error {
			if activeOps.Add(1) > 1 {
				overlapDetected.Store(true)
			}
			defer activeOps.Add(-1)
			return nil
		},
		releaseBtnFn: func(_ string) error {
			if activeOps.Add(1) > 1 {
				overlapDetected.Store(true)
			}
			defer activeOps.Add(-1)
			return nil
		},
	}

	var prompt ApprovalPrompt
	snapPath := filepath.Join(t.TempDir(), "ledger.json")
	b, err := NewSafetyBroker(Config{
		SessionID:    "sess-1",
		Executor:     exec,
		Ledger:       NewInputLedger("sess-1", 1, snapPath),
		Verifier:     defaultVerifier(domain.ObservationSnapshot{}),
		ApprovalSink: func(p ApprovalPrompt) { prompt = p },
		Quiet:        NewQuietPeriodGuard(QuietPeriodConfig{}),
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

	if _, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-hold-cancel",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action: domain.Action{
			Kind:        domain.ActionMove,
			Keys:        []string{"ShiftLeft"},
			MouseButton: "left",
			Hold:        true,
		},
	}); err != nil {
		t.Fatalf("Propose: %v", err)
	}

	done := make(chan struct{})
	go func() {
		_, _ = b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
			ChallengeID:    prompt.ChallengeID,
			ChallengeNonce: prompt.ChallengeNonce,
			Epoch:          prompt.Epoch,
			Approved:       true,
		})
		close(done)
	}()

	<-inExecute
	timing := b.HandleTakeover(domain.RevokeHumanTakeover, "esc pressed during drag")
	<-execCanceled
	<-done

	if timing.CleanupErr != nil {
		t.Fatalf("unexpected CleanupErr: %v", timing.CleanupErr)
	}
	if overlapDetected.Load() {
		t.Fatal("cleanup overlapped with OS Execute")
	}
	if !slices.Equal(exec.releasedKeys, []string{"ShiftLeft"}) || !slices.Equal(exec.releasedButtons, []string{"left"}) {
		t.Fatalf("expected app-owned ShiftLeft & left released, got keys=%v btns=%v", exec.releasedKeys, exec.releasedButtons)
	}
}

func TestConcurrentTakeoverAndDispatch(t *testing.T) {
	exec := &fakeExecutor{}
	b := newTestBroker(t, exec, nil, nil)
	_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_, _ = b.Propose(context.Background(), domain.ActionProposal{
					SessionID:     "sess-1",
					Epoch:         b.CurrentEpoch(),
					ActionID:      "act-race-" + string(rune('a'+worker)) + "-" + string(rune('a'+j)),
					PrincipalID:   "rt-1",
					PrincipalRole: domain.RoleRuntime,
					ObservationID: "obs",
					Action:        domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
				})
			}
		}(i)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			b.HandleTakeover(domain.RevokeHumanTakeover, "concurrent takeover")
		}
	}()
	wg.Wait()
}

func TestUnknownIrreversibleDeduplication(t *testing.T) {
	exec := &fakeExecutor{
		executeFn: func(_ context.Context, _ domain.Action) (domain.Outcome, error) {
			return domain.OutcomeUnknown, errors.New("timeout waiting for os ack")
		},
	}
	var prompt ApprovalPrompt
	b, err := NewSafetyBroker(Config{
		SessionID:         "sess-1",
		Executor:          exec,
		Verifier:          defaultVerifier(domain.ObservationSnapshot{}),
		ApprovalSink:      func(p ApprovalPrompt) { prompt = p },
		Quiet:             NewQuietPeriodGuard(QuietPeriodConfig{}),
		RelaxedApproval:   true,
		MaxTrackedActions: 2,
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

	// Submit an irreversible L2 action that returns OutcomeUnknown.
	res, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-irrev-unknown",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action: domain.Action{
			Kind:         domain.ActionClick,
			BaseRisk:     domain.RiskL2Interactive,
			Irreversible: true,
			Summary:      "Send message",
		},
	})
	// v0.3.2: Irreversible + "Send message" triggers the non-bypassable hard floor even under RelaxedApproval.
	if !res.ApprovalRequired || prompt.ChallengeID == "" || err != nil {
		t.Fatalf("expected hard-floor approval challenge for irreversible send action, got res=%+v err=%v", res, err)
	}
	res, err = b.SubmitApproval(context.Background(), ipc.VerifiedPrincipal{
		PrincipalID: "approval-ui-1",
		Role:        domain.RoleApproval,
	}, ApprovalSubmission{
		ChallengeID:    prompt.ChallengeID,
		ChallengeNonce: prompt.ChallengeNonce,
		Epoch:          prompt.Epoch,
		Approved:       true,
		SubmittedAt:    time.Now(),
	})
	if res.Outcome != domain.OutcomeUnknown || err == nil {
		t.Fatalf("expected OutcomeUnknown after approval dispatch, got res=%+v err=%v", res, err)
	}

	// Retrying the same ActionID MUST always be rejected.
	if _, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-irrev-unknown",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-2",
		Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL2Interactive, Irreversible: true},
	}); !errors.Is(err, ErrDuplicateActionID) {
		t.Fatalf("expected ErrDuplicateActionID for OutcomeUnknown irreversible action, got %v", err)
	}

	// Conservative mode hands irreversible L3 actions back to the human user.
	b.SetConservativeMode(true)
	if _, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-l3-irrev",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-3",
		Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL3HighRisk, Irreversible: true},
	}); !errors.Is(err, ErrHumanManualRequired) {
		t.Fatalf("expected ErrHumanManualRequired, got %v", err)
	}
}

func TestVerifiedPrincipalReconnectCannotInheritStaleLease(t *testing.T) {
	exec := &fakeExecutor{}
	b := newTestBroker(t, exec, nil, nil)

	p1 := ipc.VerifiedPrincipal{PrincipalID: "mcp-claude", Role: domain.RoleMCP, InstanceGen: 1}
	p2 := ipc.VerifiedPrincipal{PrincipalID: "mcp-claude", Role: domain.RoleMCP, InstanceGen: 2}

	if err := b.AcquireWriteLeaseForPrincipal(p1); err != nil {
		t.Fatalf("AcquireWriteLeaseForPrincipal p1: %v", err)
	}
	// Reconnected instance with same name but new InstanceGen MUST NOT inherit p1's lease.
	_, err := b.ProposeVerified(context.Background(), p2, domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-reconn",
		ObservationID: "obs-1",
		Action:        domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
	})
	if !errors.Is(err, ErrNoWriteLease) {
		t.Fatalf("expected ErrNoWriteLease for reconnected principal instance, got %v", err)
	}

	// Spoofed PrincipalID in proposal is overwritten by verified caller p1.
	obsResp, err := b.Observe(context.Background(), p1, ipc.BrokerObserveRequest{})
	if err != nil || obsResp.ObservationID == "" {
		t.Fatalf("Observe for p1 failed: resp=%+v err=%v", obsResp, err)
	}
	res, err := b.ProposeVerified(context.Background(), p1, domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-verified-ok",
		PrincipalID:   "spoofed-other",
		PrincipalRole: domain.RoleApproval,
		ObservationID: obsResp.ObservationID,
		Action:        domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
	})
	if err != nil || res.Outcome != domain.OutcomeVerified {
		t.Fatalf("expected ProposeVerified for p1 to succeed, got res=%+v err=%v", res, err)
	}
}

func TestV071RepeatClickGuardAuthoritativeAndConcurrent(t *testing.T) {
	newObs := func(epoch uint64, capturedAt time.Time, digest, displayID string) domain.ObservationSnapshot {
		return domain.ObservationSnapshot{
			ObservationID:      "obs-" + digest,
			SessionID:          "sess-1",
			Epoch:              epoch,
			DisplayRevision:    1,
			TargetRevision:     1,
			CapturedAt:         capturedAt,
			TargetRegionDigest: digest,
			Layout: domain.CompositionLayout{
				EncodedSize: domain.Size{Width: 800, Height: 600},
				Tiles: []domain.DisplayTransform{{
					DisplayID:      displayID,
					Authorized:     true,
					TileRect:       domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
					PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
				}},
			},
			ActiveWindow: domain.WindowIdentity{
				WindowID:             "win-shop",
				PID:                  100,
				ProcessStartUnixNano: 1000,
				AppID:                "com.example.shop",
				Title:                "Cart",
				Bounds:               domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
				Integrity:            domain.IntegrityMedium,
			},
		}
	}

	makeProp := func(epoch uint64, id string, kind domain.ActionKind, pt domain.Point, summary string) domain.ActionProposal {
		return domain.ActionProposal{
			SessionID:     "sess-1",
			Epoch:         epoch,
			PrincipalID:   "rt-1",
			PrincipalRole: domain.RoleRuntime,
			ActionID:      id,
			ObservationID: "obs-req",
			Action: domain.Action{
				Kind:           kind,
				TargetWindowID: "win-shop",
				TargetPoint:    pt,
				BaseRisk:       domain.RiskL2Interactive,
				Summary:        summary,
			},
		}
	}

	t.Run("button_morphed_same_coord_escalates_l3_and_releases_dispatch_lock", func(t *testing.T) {
		baseTime := time.Now()
		clockMu := sync.Mutex{}
		clock := baseTime
		nowFn := func() time.Time {
			clockMu.Lock()
			defer clockMu.Unlock()
			return clock
		}
		advance := func(d time.Duration) {
			clockMu.Lock()
			clock = clock.Add(d)
			clockMu.Unlock()
		}

		obsMu := sync.Mutex{}
		curDigest := "dig-add-one"
		curCaptured := baseTime
		verifier := func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			obsMu.Lock()
			d, c := curDigest, curCaptured
			obsMu.Unlock()
			return newObs(p.Epoch, c, d, "disp-1"), nil
		}

		var gotPrompt ApprovalPrompt
		var promptCount atomic.Int32
		exec := &fakeExecutor{}
		b, err := NewSafetyBroker(Config{
			SessionID:       "sess-1",
			Executor:        exec,
			Verifier:        verifier,
			ApprovalSink:    func(p ApprovalPrompt) { gotPrompt = p; promptCount.Add(1) },
			Quiet:           NewQuietPeriodGuard(QuietPeriodConfig{}),
			RelaxedApproval: true,
			NowFn:           nowFn,
		})
		if err != nil {
			t.Fatalf("NewSafetyBroker: %v", err)
		}
		b.SetTakeoverMonitorHealthy(true)
		_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

		// Click #1 succeeds at (100,100) with digest "dig-add-one".
		res1, err := b.Propose(context.Background(), makeProp(b.CurrentEpoch(), "c1", domain.ActionClick, domain.Point{X: 100, Y: 100}, "Add item"))
		if err != nil || res1.ApprovalRequired || res1.Outcome != domain.OutcomeVerified {
			t.Fatalf("click 1 expected direct verified, got res=%+v err=%v", res1, err)
		}

		// Button morphs in place (+ Add one -> Expedite +¥30) at (105,103) (dist ~5.8px <= 12px).
		advance(50 * time.Millisecond)
		obsMu.Lock()
		curDigest = "dig-expedite-morphed"
		curCaptured = nowFn()
		obsMu.Unlock()

		res2, err := b.Propose(context.Background(), makeProp(b.CurrentEpoch(), "c2", domain.ActionClick, domain.Point{X: 105, Y: 103}, "Add item"))
		if err != nil || !res2.ApprovalRequired || res2.Reason != repeatClickEscalateReason {
			t.Fatalf("click 2 expected L3 repeatClick escalation, got res=%+v err=%v", res2, err)
		}
		if gotPrompt.EffectiveRisk != domain.RiskL3HighRisk || !gotPrompt.NeedsHand || promptCount.Load() != 1 {
			t.Fatalf("expected L3 NeedsHand prompt, got %+v", gotPrompt)
		}
		if strings.Contains(res2.Reason, gotPrompt.ChallengeNonce) {
			t.Fatal("escalation leaked challenge nonce into ActionResult.Reason")
		}
		if exec.count() != 1 {
			t.Fatalf("expected morphed click 2 to NOT execute yet, got count=%d", exec.count())
		}

		// dispatchMu MUST NOT be held while waiting for approval — verify SubmitApproval completes cleanly.
		advance(20 * time.Millisecond)
		obsMu.Lock()
		curCaptured = nowFn()
		obsMu.Unlock()
		subRes, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
			ChallengeID:    gotPrompt.ChallengeID,
			ChallengeNonce: gotPrompt.ChallengeNonce,
			Epoch:          gotPrompt.Epoch,
			Approved:       true,
			Origin:         OriginPhysicalPointer,
		})
		if err != nil || subRes.Outcome != domain.OutcomeVerified {
			t.Fatalf("expected L3 approved click 2 to execute, got res=%+v err=%v", subRes, err)
		}
		if exec.count() != 2 {
			t.Fatalf("expected exec count=2 after approval, got %d", exec.count())
		}
	})

	t.Run("stale_frame_same_coord_escalates_l3_and_distinct_coord_passes", func(t *testing.T) {
		baseTime := time.Now()
		clock := baseTime
		nowFn := func() time.Time { return clock }
		curCaptured := baseTime
		verifier := func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			return newObs(p.Epoch, curCaptured, "dig-same", "disp-1"), nil
		}
		var promptCount atomic.Int32
		exec := &fakeExecutor{}
		b, err := NewSafetyBroker(Config{
			SessionID:       "sess-1",
			Executor:        exec,
			Verifier:        verifier,
			ApprovalSink:    func(ApprovalPrompt) { promptCount.Add(1) },
			Quiet:           NewQuietPeriodGuard(QuietPeriodConfig{}),
			RelaxedApproval: true,
			NowFn:           nowFn,
		})
		if err != nil {
			t.Fatalf("NewSafetyBroker: %v", err)
		}
		b.SetTakeoverMonitorHealthy(true)
		_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

		// Click #1 dispatched at baseTime.
		if _, err := b.Propose(context.Background(), makeProp(b.CurrentEpoch(), "s1", domain.ActionClick, domain.Point{X: 200, Y: 200}, "Btn A")); err != nil {
			t.Fatalf("s1 failed: %v", err)
		}
		// Stale observation (same timestamp <= DispatchedAt) at same coord -> escalates L3!
		clock = baseTime.Add(10 * time.Millisecond)
		resStale, err := b.Propose(context.Background(), makeProp(b.CurrentEpoch(), "s2", domain.ActionClick, domain.Point{X: 200, Y: 200}, "Btn A"))
		if err != nil || !resStale.ApprovalRequired || resStale.Reason != repeatClickEscalateReason {
			t.Fatalf("expected stale repeat click escalation, got res=%+v err=%v", resStale, err)
		}
		// Distinct coordinate (> 12px away) even with stale frame -> allowed!
		resFar, err := b.Propose(context.Background(), makeProp(b.CurrentEpoch(), "s3", domain.ActionClick, domain.Point{X: 220, Y: 200}, "Btn B"))
		if err != nil || resFar.ApprovalRequired || resFar.Outcome != domain.OutcomeVerified {
			t.Fatalf("expected distant click to pass directly, got res=%+v err=%v", resFar, err)
		}
	})

	t.Run("double_and_right_click_cannot_bypass_and_takeover_clears_history", func(t *testing.T) {
		baseTime := time.Now()
		curCaptured := baseTime
		curDigest := "dig-dc-1"
		verifier := func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			return newObs(p.Epoch, curCaptured, curDigest, "disp-1"), nil
		}
		var lastPrompt ApprovalPrompt
		exec := &fakeExecutor{}
		b, err := NewSafetyBroker(Config{
			SessionID:       "sess-1",
			Executor:        exec,
			Verifier:        verifier,
			ApprovalSink:    func(p ApprovalPrompt) { lastPrompt = p },
			Quiet:           NewQuietPeriodGuard(QuietPeriodConfig{}),
			RelaxedApproval: true,
			NowFn:           func() time.Time { return baseTime },
		})
		if err != nil {
			t.Fatalf("NewSafetyBroker: %v", err)
		}
		b.SetTakeoverMonitorHealthy(true)
		_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

		// ActionClick first at (300,300).
		if _, err := b.Propose(context.Background(), makeProp(b.CurrentEpoch(), "d1", domain.ActionClick, domain.Point{X: 300, Y: 300}, "Select")); err != nil {
			t.Fatalf("d1 failed: %v", err)
		}
		// ActionDoubleClick at exact same coord with morphed/stale frame MUST escalate L3!
		curDigest = "dig-dc-morphed"
		resDC, err := b.Propose(context.Background(), makeProp(b.CurrentEpoch(), "d2", domain.ActionDoubleClick, domain.Point{X: 300, Y: 300}, "Open file"))
		if err != nil || !resDC.ApprovalRequired || resDC.Reason != repeatClickEscalateReason {
			t.Fatalf("expected ActionDoubleClick to escalate L3, got res=%+v err=%v", resDC, err)
		}
		if !lastPrompt.HasTarget || lastPrompt.TargetX != 300 || lastPrompt.TargetY != 300 {
			t.Fatalf("expected ApprovalPrompt to carry target (300,300), got %+v", lastPrompt)
		}
		// Reject d2 so we can test ActionRightClick as well.
		if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
			ChallengeID:    lastPrompt.ChallengeID,
			ChallengeNonce: lastPrompt.ChallengeNonce,
			Epoch:          lastPrompt.Epoch,
			Approved:       false,
		}); err != nil {
			t.Fatalf("reject d2 failed: %v", err)
		}
		resRC, err := b.Propose(context.Background(), makeProp(b.CurrentEpoch(), "d2b", domain.ActionRightClick, domain.Point{X: 300, Y: 300}, "Context menu"))
		if err != nil || !resRC.ApprovalRequired || resRC.Reason != repeatClickEscalateReason {
			t.Fatalf("expected ActionRightClick to escalate L3, got res=%+v err=%v", resRC, err)
		}
		// L3 physical-pointer approval exempts the escalated ActionRightClick.
		curCaptured = baseTime.Add(10 * time.Millisecond)
		subRes, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
			ChallengeID:    lastPrompt.ChallengeID,
			ChallengeNonce: lastPrompt.ChallengeNonce,
			Epoch:          lastPrompt.Epoch,
			Approved:       true,
			Origin:         OriginPhysicalPointer,
		})
		if err != nil || subRes.Outcome != domain.OutcomeVerified {
			t.Fatalf("expected L3-approved right click to execute, got res=%+v err=%v", subRes, err)
		}
		// Takeover clears repeat-click history & bumps epoch.
		b.HandleTakeover(domain.RevokeEscPause, "reset")
		resAfter, err := b.Propose(context.Background(), makeProp(b.CurrentEpoch(), "d3", domain.ActionClick, domain.Point{X: 300, Y: 300}, "Select again"))
		if err != nil || resAfter.ApprovalRequired || resAfter.Outcome != domain.OutcomeVerified {
			t.Fatalf("expected click after takeover reset to pass directly, got res=%+v err=%v", resAfter, err)
		}
	})

	t.Run("interleaved_far_click_cannot_bypass_and_unchanged_fresh_and_ttl_no_false_positive", func(t *testing.T) {
		baseTime := time.Now()
		var clockMu sync.Mutex
		clock := baseTime
		nowFn := func() time.Time {
			clockMu.Lock()
			defer clockMu.Unlock()
			return clock
		}
		advance := func(d time.Duration) {
			clockMu.Lock()
			clock = clock.Add(d)
			clockMu.Unlock()
		}

		curDigest := "dig-btn-a"
		curCaptured := baseTime
		verifier := func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			return newObs(p.Epoch, curCaptured, curDigest, "disp-1"), nil
		}
		exec := &fakeExecutor{}
		b, err := NewSafetyBroker(Config{
			SessionID:       "sess-1",
			Executor:        exec,
			Verifier:        verifier,
			ApprovalSink:    func(ApprovalPrompt) {},
			Quiet:           NewQuietPeriodGuard(QuietPeriodConfig{}),
			RelaxedApproval: true,
			NowFn:           nowFn,
		})
		if err != nil {
			t.Fatalf("NewSafetyBroker: %v", err)
		}
		b.SetTakeoverMonitorHealthy(true)
		_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

		// A@(100,100) succeeds.
		resA1, err := b.Propose(context.Background(), makeProp(b.CurrentEpoch(), "m1", domain.ActionClick, domain.Point{X: 100, Y: 100}, "Btn A"))
		if err != nil || resA1.ApprovalRequired || resA1.Outcome != domain.OutcomeVerified {
			t.Fatalf("A1 failed: res=%+v err=%v", resA1, err)
		}
		// B@(300,300) interleaved far away with fresh frame.
		advance(100 * time.Millisecond)
		curCaptured = nowFn()
		curDigest = "dig-btn-b"
		resB, err := b.Propose(context.Background(), makeProp(b.CurrentEpoch(), "m2", domain.ActionClick, domain.Point{X: 300, Y: 300}, "Btn B"))
		if err != nil || resB.ApprovalRequired || resB.Outcome != domain.OutcomeVerified {
			t.Fatalf("B failed: res=%+v err=%v", resB, err)
		}
		// A'@(100,100) with morphed digest MUST STILL escalate (B must not evict A)!
		advance(100 * time.Millisecond)
		curCaptured = nowFn()
		curDigest = "dig-btn-a-morphed"
		resA2, err := b.Propose(context.Background(), makeProp(b.CurrentEpoch(), "m3", domain.ActionClick, domain.Point{X: 100, Y: 100}, "Btn A"))
		if err != nil || !resA2.ApprovalRequired || resA2.Reason != repeatClickEscalateReason {
			t.Fatalf("expected interleaved far click to NOT bypass repeat-click guard, got res=%+v err=%v", resA2, err)
		}
		// Repeating B@(300,300) with unchanged local digest and fresh sample MUST NOT false-escalate!
		advance(100 * time.Millisecond)
		curCaptured = nowFn()
		curDigest = "dig-btn-b"
		resB2, err := b.Propose(context.Background(), makeProp(b.CurrentEpoch(), "m4", domain.ActionClick, domain.Point{X: 300, Y: 300}, "Btn B"))
		if err != nil || resB2.ApprovalRequired || resB2.Outcome != domain.OutcomeVerified {
			t.Fatalf("unchanged fresh repeat click on B should pass directly, got res=%+v err=%v", resB2, err)
		}
		// Advancing past 15s TTL expires A's record so A' passes without stale false escalation.
		advance(repeatClickHistoryTTL + time.Second)
		curCaptured = nowFn()
		curDigest = "dig-btn-a-after-ttl"
		resA3, err := b.Propose(context.Background(), makeProp(b.CurrentEpoch(), "m5", domain.ActionClick, domain.Point{X: 100, Y: 100}, "Btn A"))
		if err != nil || resA3.ApprovalRequired || resA3.Outcome != domain.OutcomeVerified {
			t.Fatalf("expired >15s click should not falsely escalate, got res=%+v err=%v", resA3, err)
		}
	})

	t.Run("approval_prompt_target_coords_omitted_for_non_pointer_actions", func(t *testing.T) {
		baseTime := time.Now()
		verifier := func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			return newObs(p.Epoch, baseTime, "dig-txt", "disp-1"), nil
		}
		var gotPrompt ApprovalPrompt
		b, err := NewSafetyBroker(Config{
			SessionID:    "sess-1",
			Executor:     &fakeExecutor{},
			Verifier:     verifier,
			ApprovalSink: func(p ApprovalPrompt) { gotPrompt = p },
			Quiet:        NewQuietPeriodGuard(QuietPeriodConfig{}),
			NowFn:        func() time.Time { return baseTime },
		})
		if err != nil {
			t.Fatalf("NewSafetyBroker: %v", err)
		}
		b.SetTakeoverMonitorHealthy(true)
		_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

		prop := makeProp(b.CurrentEpoch(), "txt-1", domain.ActionText, domain.Point{X: 10, Y: 20}, "Type note")
		prop.Action.Text = "hello"
		res, err := b.Propose(context.Background(), prop)
		if err != nil || !res.ApprovalRequired {
			t.Fatalf("expected approval required for ActionText, got res=%+v err=%v", res, err)
		}
		if gotPrompt.HasTarget {
			t.Fatalf("expected HasTarget=false for ActionText, got %+v", gotPrompt)
		}
	})

	t.Run("concurrent_repeat_click_race", func(t *testing.T) {
		var seq atomic.Int64
		base := time.Now()
		verifier := func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			n := seq.Add(1)
			d := "dig-a"
			if n%3 == 0 {
				d = "dig-b"
			}
			return newObs(p.Epoch, base.Add(time.Duration(n)*time.Millisecond), d, "disp-1"), nil
		}
		exec := &fakeExecutor{}
		b, err := NewSafetyBroker(Config{
			SessionID:       "sess-1",
			Executor:        exec,
			Verifier:        verifier,
			ApprovalSink:    func(ApprovalPrompt) {},
			Quiet:           NewQuietPeriodGuard(QuietPeriodConfig{}),
			RelaxedApproval: true,
			NowFn:           func() time.Time { return base },
		})
		if err != nil {
			t.Fatalf("NewSafetyBroker: %v", err)
		}
		b.SetTakeoverMonitorHealthy(true)
		_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

		kinds := []domain.ActionKind{domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick}
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for j := 0; j < 10; j++ {
					_, _ = b.Propose(context.Background(), makeProp(
						b.CurrentEpoch(),
						fmt.Sprintf("rc-%d-%d", id, j),
						kinds[j%len(kinds)],
						domain.Point{X: 400, Y: 400},
						"Tap",
					))
					if j%5 == 0 {
						b.HandleTakeover(domain.RevokeEscPause, "race")
					}
				}
			}(i)
		}
		wg.Wait()
	})
}

func TestMixedDPIMultiDisplayRepeatClickAndApprovalDIP(t *testing.T) {
	// Mixed-DPI layout:
	//   disp-1 (2x): Physical [0,0,2560,1600], Logical [0,0,1280,800], Scale 2.0
	//   disp-2 (1x): Physical [2560,0,1920,1080], Logical [1280,0,1920,1080], Scale 1.0
	mixedLayout := domain.CompositionLayout{
		TopologyRevision: 1,
		EncodedSize:      domain.Size{Width: 1200, Height: 600},
		Tiles: []domain.DisplayTransform{
			{
				DisplayID:      "disp-1",
				Authorized:     true,
				TileRect:       domain.Rect{X: 0, Y: 0, Width: 600, Height: 600},
				CropRect:       domain.Rect{X: 0, Y: 0, Width: 2560, Height: 1600},
				PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 2560, Height: 1600},
				LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
				ScaleFactor:    2.0,
			},
			{
				DisplayID:      "disp-2",
				Authorized:     true,
				TileRect:       domain.Rect{X: 600, Y: 0, Width: 600, Height: 600},
				CropRect:       domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
				PhysicalBounds: domain.Rect{X: 2560, Y: 0, Width: 1920, Height: 1080},
				LogicalBounds:  domain.Rect{X: 1280, Y: 0, Width: 1920, Height: 1080},
				ScaleFactor:    1.0,
			},
		},
	}

	t.Run("macos_logical_space_no_bypass_and_mismatch_rejected", func(t *testing.T) {
		now := time.Now()
		curDigest := "dig-1"
		curCap := now
		verifier := func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			return domain.ObservationSnapshot{
				ObservationID:      "obs-" + curDigest,
				SessionID:          "sess-1",
				Epoch:              p.Epoch,
				DisplayRevision:    1,
				TargetRevision:     1,
				CapturedAt:         curCap,
				TargetRegionDigest: curDigest,
				Layout:             mixedLayout,
				ActiveWindow: domain.WindowIdentity{
					WindowID:             "win-ext",
					PID:                  101,
					ProcessStartUnixNano: 1001,
					AppID:                "com.example.app",
					Title:                "External",
					Bounds:               domain.Rect{X: 1280, Y: 0, Width: 1200, Height: 800},
					Integrity:            domain.IntegrityMedium,
				},
			}, nil
		}
		var gotPrompt ApprovalPrompt
		b, err := NewSafetyBroker(Config{
			SessionID:       "sess-1",
			Executor:        &fakeExecutor{},
			Verifier:        verifier,
			ApprovalSink:    func(p ApprovalPrompt) { gotPrompt = p },
			Quiet:           NewQuietPeriodGuard(QuietPeriodConfig{}),
			RelaxedApproval: true,
			NowFn:           func() time.Time { return now },
		})
		if err != nil {
			t.Fatalf("NewSafetyBroker: %v", err)
		}
		b.physicalCoords = false
		b.SetTakeoverMonitorHealthy(true)
		_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

		// Click (1400, 400) in logical space lies on disp-2 [1280..3200), even though disp-1.PhysicalBounds covers 0..2560!
		makeClick := func(id, displayID string) domain.ActionProposal {
			return domain.ActionProposal{
				SessionID:     "sess-1",
				Epoch:         b.CurrentEpoch(),
				PrincipalID:   "rt-1",
				PrincipalRole: domain.RoleRuntime,
				ActionID:      id,
				ObservationID: "obs-req",
				Action: domain.Action{
					Kind:           domain.ActionClick,
					DisplayID:      displayID,
					TargetWindowID: "win-ext",
					TargetPoint:    domain.Point{X: 1400, Y: 400},
					BaseRisk:       domain.RiskL2Interactive,
					Summary:        "Tap button",
				},
			}
		}

		// Mismatched explicit DisplayID ("disp-1") MUST be rejected.
		if _, err := b.Propose(context.Background(), makeClick("bad-disp", "disp-1")); !errors.Is(err, ErrTargetVerification) {
			t.Fatalf("expected ErrTargetVerification for mismatched explicit DisplayID, got %v", err)
		}
		// Empty DisplayID resolves to disp-2 and succeeds.
		if res, err := b.Propose(context.Background(), makeClick("c1", "")); err != nil || res.Outcome != domain.OutcomeVerified {
			t.Fatalf("click 1 (empty DisplayID) failed: res=%+v err=%v", res, err)
		}
		// Explicit DisplayID "disp-2" at same logical coord after visual morph MUST escalate (no bypass!).
		now = now.Add(50 * time.Millisecond)
		curCap = now
		curDigest = "dig-morphed"
		res2, err := b.Propose(context.Background(), makeClick("c2", "disp-2"))
		if err != nil || !res2.ApprovalRequired || res2.Reason != repeatClickEscalateReason {
			t.Fatalf("expected repeat-click escalation across empty/explicit DisplayID, got res=%+v err=%v", res2, err)
		}
		// macOS/Linux keeps logical target coords 1:1 on ApprovalPrompt.
		if !gotPrompt.HasTarget || gotPrompt.TargetX != 1400 || gotPrompt.TargetY != 400 {
			t.Fatalf("macOS ApprovalPrompt coords = (%v, %v, has=%v), want (1400, 400, true)", gotPrompt.TargetX, gotPrompt.TargetY, gotPrompt.HasTarget)
		}
	})

	t.Run("windows_physical_space_no_bypass_and_approval_dip_scaling", func(t *testing.T) {
		// Windows 200% primary (3840x2160 -> 1920x1080) + 150% secondary with non-proportional DIP origin.
		winLayout := domain.CompositionLayout{
			TopologyRevision: 1,
			EncodedSize:      domain.Size{Width: 1200, Height: 600},
			Tiles: []domain.DisplayTransform{
				{
					DisplayID:      "win-1",
					Authorized:     true,
					TileRect:       domain.Rect{X: 0, Y: 0, Width: 600, Height: 600},
					CropRect:       domain.Rect{X: 0, Y: 0, Width: 3840, Height: 2160},
					PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 3840, Height: 2160},
					LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
					ScaleFactor:    2.0,
				},
				{
					DisplayID:      "win-2",
					Authorized:     true,
					TileRect:       domain.Rect{X: 600, Y: 0, Width: 600, Height: 600},
					CropRect:       domain.Rect{X: 0, Y: 0, Width: 2560, Height: 1440},
					PhysicalBounds: domain.Rect{X: 3840, Y: 0, Width: 2560, Height: 1440},
					LogicalBounds:  domain.Rect{X: 1920, Y: 0, Width: 2560.0 / 1.5, Height: 1440.0 / 1.5},
					ScaleFactor:    1.5,
				},
			},
		}
		now := time.Now()
		curDigest := "w-dig-1"
		curCap := now
		verifier := func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			return domain.ObservationSnapshot{
				ObservationID:      "obs-" + curDigest,
				SessionID:          "sess-1",
				Epoch:              p.Epoch,
				DisplayRevision:    1,
				TargetRevision:     1,
				CapturedAt:         curCap,
				TargetRegionDigest: curDigest,
				Layout:             winLayout,
				ActiveWindow: domain.WindowIdentity{
					WindowID:             "win-hi",
					PID:                  202,
					ProcessStartUnixNano: 2002,
					AppID:                "example.exe",
					Title:                "Main",
					Bounds:               domain.Rect{X: 0, Y: 0, Width: 3840, Height: 2160},
					Integrity:            domain.IntegrityMedium,
				},
			}, nil
		}
		var gotPrompt ApprovalPrompt
		b, err := NewSafetyBroker(Config{
			SessionID:       "sess-1",
			Executor:        &fakeExecutor{},
			Verifier:        verifier,
			ApprovalSink:    func(p ApprovalPrompt) { gotPrompt = p },
			Quiet:           NewQuietPeriodGuard(QuietPeriodConfig{}),
			RelaxedApproval: true,
			NowFn:           func() time.Time { return now },
		})
		if err != nil {
			t.Fatalf("NewSafetyBroker: %v", err)
		}
		b.physicalCoords = true
		b.SetTakeoverMonitorHealthy(true)
		_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

		// Physical (2400, 1200) on 200% win-1 maps to logical DIP (1200, 600).
		makeWinClick := func(id, displayID string) domain.ActionProposal {
			return domain.ActionProposal{
				SessionID:     "sess-1",
				Epoch:         b.CurrentEpoch(),
				PrincipalID:   "rt-1",
				PrincipalRole: domain.RoleRuntime,
				ActionID:      id,
				ObservationID: "obs-req",
				Action: domain.Action{
					Kind:           domain.ActionClick,
					DisplayID:      displayID,
					TargetWindowID: "win-hi",
					TargetPoint:    domain.Point{X: 2400, Y: 1200},
					BaseRisk:       domain.RiskL2Interactive,
					Summary:        "Click button",
				},
			}
		}
		if _, err := b.Propose(context.Background(), makeWinClick("win-bad", "win-2")); !errors.Is(err, ErrTargetVerification) {
			t.Fatalf("expected ErrTargetVerification for mismatched Windows DisplayID, got %v", err)
		}
		if res, err := b.Propose(context.Background(), makeWinClick("win-1", "")); err != nil || res.Outcome != domain.OutcomeVerified {
			t.Fatalf("Windows click 1 failed: res=%+v err=%v", res, err)
		}
		now = now.Add(50 * time.Millisecond)
		curCap = now
		curDigest = "w-dig-morphed"
		res2, err := b.Propose(context.Background(), makeWinClick("win-2", "win-1"))
		if err != nil || !res2.ApprovalRequired || res2.Reason != repeatClickEscalateReason {
			t.Fatalf("expected Windows repeat-click escalation across empty/explicit DisplayID, got res=%+v err=%v", res2, err)
		}
		if !gotPrompt.HasTarget || gotPrompt.TargetX != 1200 || gotPrompt.TargetY != 600 {
			t.Fatalf("Windows 200%% ApprovalPrompt DIP coords = (%v, %v, has=%v), want (1200, 600, true)", gotPrompt.TargetX, gotPrompt.TargetY, gotPrompt.HasTarget)
		}
		// Secondary monitor physical point (3840+300, 150) converts via tile LogicalBounds to (2120, 100).
		lx, ly, ok := approvalPromptTargetPoint(domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 4140, Y: 150}}, winLayout, true)
		if !ok || lx != 2120 || ly != 100 {
			t.Fatalf("Windows secondary DIP coords = (%v, %v, ok=%v), want (2120, 100, true)", lx, ly, ok)
		}
	})
}

func TestEscalateRepeatClickRefreshesPatchSamplerBaseline(t *testing.T) {
	solidFrame := func(c color.RGBA) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 200, 200))
		for y := 0; y < 200; y++ {
			for x := 0; x < 200; x++ {
				img.SetRGBA(x, y, c)
			}
		}
		return img
	}
	frameV1 := solidFrame(color.RGBA{R: 20, G: 100, B: 220, A: 255})
	frameV2 := solidFrame(color.RGBA{R: 240, G: 140, B: 20, A: 255})
	frameV3 := solidFrame(color.RGBA{R: 40, G: 200, B: 90, A: 255})

	var mu sync.Mutex
	now := time.Now()
	curCap := now
	curDigest := "dig-v1"
	curFrame := frameV1
	var samplerCalls int
	var onSample func(call int) (*image.RGBA, error)

	verifier := func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
		mu.Lock()
		d, c := curDigest, curCap
		mu.Unlock()
		return domain.ObservationSnapshot{
			ObservationID:      "obs-" + d,
			SessionID:          "sess-1",
			Epoch:              p.Epoch,
			DisplayRevision:    1,
			TargetRevision:     1,
			CapturedAt:         c,
			TargetRegionDigest: d,
			ActiveWindow: domain.WindowIdentity{
				WindowID:             "win-patch",
				PID:                  303,
				ProcessStartUnixNano: 3003,
				AppID:                "com.example.shop",
				Title:                "Cart",
				Bounds:               domain.Rect{X: 0, Y: 0, Width: 200, Height: 200},
				Integrity:            domain.IntegrityMedium,
			},
		}, nil
	}
	sampler := func(_ context.Context, _ domain.ActionProposal) (*image.RGBA, error) {
		mu.Lock()
		samplerCalls++
		call := samplerCalls
		fn := onSample
		f := curFrame
		mu.Unlock()
		if fn != nil {
			return fn(call)
		}
		return f, nil
	}

	var gotPrompt ApprovalPrompt
	exec := &fakeExecutor{}
	b, err := NewSafetyBroker(Config{
		SessionID:       "sess-1",
		Executor:        exec,
		Verifier:        verifier,
		PatchSampler:    sampler,
		ApprovalSink:    func(p ApprovalPrompt) { gotPrompt = p },
		Quiet:           NewQuietPeriodGuard(QuietPeriodConfig{}),
		RelaxedApproval: true,
		NowFn:           func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

	click1 := domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ActionID:      "pc-1",
		ObservationID: "obs-1",
		Action: domain.Action{
			Kind:           domain.ActionClick,
			TargetWindowID: "win-patch",
			TargetPoint:    domain.Point{X: 100, Y: 100},
			BaseRisk:       domain.RiskL2Interactive,
			Summary:        "Add item",
		},
	}
	if res, err := b.Propose(context.Background(), click1); err != nil || res.Outcome != domain.OutcomeVerified {
		t.Fatalf("click1 failed: res=%+v err=%v", res, err)
	}

	// Propose click2 after button morphs: initial Propose sample returns frameV2, dispatch sees
	// changed RegionDigest and escalates; escalateRepeatClickChallenge MUST re-sample via PatchSampler
	// (getting settled frameV3) instead of keeping stale frameV2!
	mu.Lock()
	now = now.Add(50 * time.Millisecond)
	curCap = now
	curDigest = "dig-v2"
	samplerCalls = 0
	onSample = func(call int) (*image.RGBA, error) {
		if call == 1 {
			return frameV2, nil // initial Propose sample (mid-transition)
		}
		return frameV3, nil // fresh baseline at escalation time and during post-approval verify
	}
	mu.Unlock()
	click2 := click1
	click2.ActionID = "pc-2"
	click2.Epoch = b.CurrentEpoch()
	res2, err := b.Propose(context.Background(), click2)
	if err != nil || !res2.ApprovalRequired || res2.Reason != repeatClickEscalateReason {
		t.Fatalf("click2 expected repeat-click escalation, got res=%+v err=%v", res2, err)
	}
	if !gotPrompt.NeedsHand || gotPrompt.EffectiveRisk != domain.RiskL3HighRisk {
		t.Fatalf("expected escalated L3 NeedsHand prompt, got %+v", gotPrompt)
	}

	// Human physically confirms L3 against settled frameV3 -> MUST dispatch cleanly!
	mu.Lock()
	now = now.Add(20 * time.Millisecond)
	curCap = now
	mu.Unlock()
	subOK, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    gotPrompt.ChallengeID,
		ChallengeNonce: gotPrompt.ChallengeNonce,
		Epoch:          gotPrompt.Epoch,
		Approved:       true,
		Origin:         OriginPhysicalPointer,
	})
	if err != nil || subOK.Outcome != domain.OutcomeVerified || exec.count() != 2 {
		t.Fatalf("expected escalated L3 approval with refreshed PatchSampler baseline to execute, got res=%+v err=%v exec=%d", subOK, err, exec.count())
	}

	// PatchSampler error during escalation MUST fail closed.
	mu.Lock()
	now = now.Add(50 * time.Millisecond)
	curCap = now
	curDigest = "dig-v3"
	samplerCalls = 0
	onSample = func(call int) (*image.RGBA, error) {
		if call == 1 {
			return frameV3, nil
		}
		return nil, errors.New("escalation sampler boom")
	}
	mu.Unlock()
	click3 := click1
	click3.ActionID = "pc-3"
	click3.Epoch = b.CurrentEpoch()
	if _, err := b.Propose(context.Background(), click3); !errors.Is(err, ErrTargetVerification) {
		t.Fatalf("expected ErrTargetVerification when PatchSampler fails during escalation, got %v", err)
	}
}

func TestDaemonApprovalWindowBoundsValidationAndRoleEnforcement(t *testing.T) {
	selfPeer, err := ipc.CurrentPeerIdentity()
	if err != nil {
		t.Fatalf("CurrentPeerIdentity: %v", err)
	}
	dir, err := os.MkdirTemp("", "dv-b-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	if runtime.GOOS != "windows" && ipc.ValidateSocketPath(filepath.Join(dir, "b.sock")) != nil {
		_ = os.RemoveAll(dir)
		dir, err = os.MkdirTemp("/tmp", "dv-b-")
		if err != nil {
			t.Fatalf("MkdirTemp(/tmp): %v", err)
		}
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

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

	var gotBounds []domain.Rect
	var boundsMu sync.Mutex
	d, err := NewDaemon(DaemonConfig{
		SocketPath: filepath.Join(dir, "b.sock"),
		BrokerConfig: Config{
			SessionID: "sess-bounds",
			Executor:  &fakeExecutor{},
			Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
				return domain.ObservationSnapshot{
					ObservationID:      "obs-b",
					SessionID:          "sess-bounds",
					Epoch:              p.Epoch,
					DisplayRevision:    1,
					TargetRevision:     1,
					CapturedAt:         nowFn(),
					TargetRegionDigest: "dig-b",
					ActiveWindow: domain.WindowIdentity{
						WindowID:             "win-b",
						PID:                  101,
						ProcessStartUnixNano: 1001,
						AppID:                "com.example.app",
						Title:                "App",
						Bounds:               domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
						Integrity:            domain.IntegrityMedium,
					},
				}, nil
			},
			Quiet: NewQuietPeriodGuard(QuietPeriodConfig{}),
			NowFn: nowFn,
		},
		OnApprovalBounds: func(r domain.Rect) {
			boundsMu.Lock()
			gotBounds = append(gotBounds, r)
			boundsMu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	defer func() { _ = d.Close() }()

	d.Broker().SetTakeoverMonitorHealthy(true)
	rtSecret, err := d.Authenticator().RegisterPrincipal("rt-1", domain.RoleRuntime, selfPeer)
	if err != nil {
		t.Fatalf("register runtime: %v", err)
	}
	appSecret, err := d.Authenticator().RegisterPrincipal("app-1", domain.RoleApproval, selfPeer)
	if err != nil {
		t.Fatalf("register approval: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rtClient, err := ipc.Dial(ctx, d.Server().SocketPath(), "rt-1", rtSecret)
	if err != nil {
		t.Fatalf("dial runtime: %v", err)
	}
	defer func() { _ = rtClient.Close() }()
	appClient, err := ipc.Dial(ctx, d.Server().SocketPath(), "app-1", appSecret)
	if err != nil {
		t.Fatalf("dial approval: %v", err)
	}
	defer func() { _ = appClient.Close() }()
	if err := appClient.SubscribeApproval(ctx); err != nil {
		t.Fatalf("SubscribeApproval: %v", err)
	}

	if err := rtClient.Call(ctx, ipc.MsgLeaseAcquire, ipc.LeaseRequest{SessionID: "sess-bounds"}, nil); err != nil {
		t.Fatalf("MsgLeaseAcquire: %v", err)
	}
	var propResp ipc.ProposalResponse
	if err := rtClient.Call(ctx, ipc.MsgActionProposal, ipc.ProposalRequest{
		Proposal: domain.ActionProposal{
			SessionID:     "sess-bounds",
			Epoch:         d.Broker().CurrentEpoch(),
			ActionID:      "act-b-1",
			ObservationID: "obs-b",
			Action: domain.Action{
				Kind:           domain.ActionClick,
				TargetWindowID: "win-b",
				TargetPoint:    domain.Point{X: 200, Y: 200},
				BaseRisk:       domain.RiskL3HighRisk,
				Summary:        "Confirm purchase",
			},
		},
	}, &propResp); err != nil {
		t.Fatalf("MsgActionProposal: %v", err)
	}

	var ch ipc.ApprovalChallengePayload
	select {
	case ch = <-appClient.Challenges():
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for approval challenge")
	}
	if !d.Broker().HasPendingChallenge(ch.ChallengeID, ch.Epoch) {
		t.Fatalf("HasPendingChallenge returned false for active challenge %s (epoch %d)", ch.ChallengeID, ch.Epoch)
	}
	if d.Broker().HasPendingChallenge(ch.ChallengeID, ch.Epoch+1) || d.Broker().HasPendingChallenge("wrong-id", ch.Epoch) {
		t.Fatal("HasPendingChallenge must reject wrong challenge_id or wrong epoch")
	}

	validBounds := domain.Rect{X: 1436, Y: 776, Width: 460, Height: 308}

	// 1. Non-RoleApproval caller MUST be rejected with ErrForbiddenRole.
	if err := rtClient.Call(ctx, ipc.MsgApprovalWindowBounds, ipc.ApprovalWindowBoundsPayload{
		ChallengeID: ch.ChallengeID,
		Epoch:       ch.Epoch,
		Bounds:      validBounds,
	}, nil); err == nil || !strings.Contains(err.Error(), ipc.ErrForbiddenRole.Error()) {
		t.Fatalf("expected ErrForbiddenRole for RoleRuntime, got %v", err)
	}

	// 2. Direct handleIPC check for oversized/undersized/NaN/non-approval/wrong-challenge/expired cases.
	appVP := ipc.VerifiedPrincipal{PrincipalID: "app-1", Role: domain.RoleApproval, Peer: selfPeer, InstanceGen: 1}
	uiVP := ipc.VerifiedPrincipal{PrincipalID: "ui-1", Role: domain.RoleUI, Peer: selfPeer, InstanceGen: 2}
	mustFail := func(name string, vp ipc.VerifiedPrincipal, p ipc.ApprovalWindowBoundsPayload, wantSubstr string) {
		t.Helper()
		raw, mErr := json.Marshal(p)
		if mErr != nil {
			t.Fatalf("%s marshal: %v", name, mErr)
		}
		if _, hErr := d.handleIPC(ctx, vp, ipc.MsgApprovalWindowBounds, raw); hErr == nil || !strings.Contains(hErr.Error(), wantSubstr) {
			t.Fatalf("%s: expected error containing %q, got %v", name, wantSubstr, hErr)
		}
	}
	mustFail("ui_role", uiVP, ipc.ApprovalWindowBoundsPayload{ChallengeID: ch.ChallengeID, Epoch: ch.Epoch, Bounds: validBounds}, ipc.ErrForbiddenRole.Error())
	mustFail("oversized_w", appVP, ipc.ApprovalWindowBoundsPayload{ChallengeID: ch.ChallengeID, Epoch: ch.Epoch, Bounds: domain.Rect{X: 0, Y: 0, Width: 681, Height: 280}}, "exceed size limit")
	mustFail("oversized_h", appVP, ipc.ApprovalWindowBoundsPayload{ChallengeID: ch.ChallengeID, Epoch: ch.Epoch, Bounds: domain.Rect{X: 0, Y: 0, Width: 460, Height: 521}}, "exceed size limit")
	mustFail("undersized", appVP, ipc.ApprovalWindowBoundsPayload{ChallengeID: ch.ChallengeID, Epoch: ch.Epoch, Bounds: domain.Rect{X: 0, Y: 0, Width: 99, Height: 280}}, "exceed size limit")
	mustFail("far_coord", appVP, ipc.ApprovalWindowBoundsPayload{ChallengeID: ch.ChallengeID, Epoch: ch.Epoch, Bounds: domain.Rect{X: 2_000_000, Y: 0, Width: 460, Height: 280}}, "exceed size limit")
	mustFail("wrong_id", appVP, ipc.ApprovalWindowBoundsPayload{ChallengeID: "stale-id", Epoch: ch.Epoch, Bounds: validBounds}, ErrInvalidApproval.Error())
	mustFail("wrong_epoch", appVP, ipc.ApprovalWindowBoundsPayload{ChallengeID: ch.ChallengeID, Epoch: ch.Epoch + 1, Bounds: validBounds}, ErrInvalidApproval.Error())
	mustFail("zero_epoch", appVP, ipc.ApprovalWindowBoundsPayload{ChallengeID: ch.ChallengeID, Epoch: 0, Bounds: validBounds}, "positive epoch")
	if (domain.Rect{X: math.NaN(), Y: 0, Width: 460, Height: 280}).Valid() {
		t.Fatal("NaN rect must be invalid")
	}

	// 3. Valid bounds over real authenticated IPC succeed and invoke OnApprovalBounds.
	if err := appClient.Call(ctx, ipc.MsgApprovalWindowBounds, ipc.ApprovalWindowBoundsPayload{
		ChallengeID: ch.ChallengeID,
		Epoch:       ch.Epoch,
		Bounds:      validBounds,
	}, nil); err != nil {
		t.Fatalf("valid MsgApprovalWindowBounds failed: %v", err)
	}
	boundsMu.Lock()
	if len(gotBounds) != 1 || gotBounds[0] != validBounds {
		boundsMu.Unlock()
		t.Fatalf("OnApprovalBounds got %+v, want [%+v]", gotBounds, validBounds)
	}
	boundsMu.Unlock()

	// 4. Expired challenge fails HasPendingChallenge and rejects bounds updates.
	advance(defaultApprovalTTL + time.Second)
	if d.Broker().HasPendingChallenge(ch.ChallengeID, ch.Epoch) {
		t.Fatal("HasPendingChallenge must return false for expired challenge")
	}
	if err := appClient.Call(ctx, ipc.MsgApprovalWindowBounds, ipc.ApprovalWindowBoundsPayload{
		ChallengeID: ch.ChallengeID,
		Epoch:       ch.Epoch,
		Bounds:      validBounds,
	}, nil); err == nil || !strings.Contains(err.Error(), ErrInvalidApproval.Error()) {
		t.Fatalf("expected ErrInvalidApproval for expired challenge bounds, got %v", err)
	}
}
