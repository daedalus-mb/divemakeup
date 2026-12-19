package broker

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
)

func TestV053DarwinPrimaryTabAndAppSwitcherRiskPolicy(t *testing.T) {
	// 1. On macOS, primary+tab MUST expand to ctrl+tab (NOT cmd+tab app switcher!).
	got, err := domain.CanonicalizeActionKeysStrict([]string{"primary", "tab"}, "darwin")
	if err != nil {
		t.Fatalf("CanonicalizeActionKeysStrict(darwin, primary+tab): %v", err)
	}
	if !slices.Equal(got, []string{"ctrl", "tab"}) {
		t.Fatalf("darwin primary+tab = %v, want [ctrl tab]", got)
	}
	gotShift, err := domain.CanonicalizeActionKeysStrict([]string{"cmdorctrl", "shift", "tab"}, "darwin")
	if err != nil {
		t.Fatalf("CanonicalizeActionKeysStrict(darwin, cmdorctrl+shift+tab): %v", err)
	}
	if !slices.Equal(gotShift, []string{"ctrl", "shift", "tab"}) {
		t.Fatalf("darwin primary+shift+tab = %v, want [ctrl shift tab]", gotShift)
	}
	// Primary+C still expands to cmd+c on macOS!
	gotCopy, err := domain.CanonicalizeActionKeysStrict([]string{"primary", "c"}, "darwin")
	if err != nil || !slices.Equal(gotCopy, []string{"cmd", "c"}) {
		t.Fatalf("darwin primary+c = %v err=%v, want [cmd c]", gotCopy, err)
	}

	// 2. Explicit cmd+tab / alt+tab MUST be elevated to RiskL3HighRisk (HardFloor + RequireApproval).
	for _, keys := range [][]string{
		{"cmd", "tab"},
		{"alt", "tab"},
		{"cmd", "shift", "tab"},
		{"alt", "shift", "tab"},
	} {
		dec := ClassifyActionFloor(domain.Action{Kind: domain.ActionHotkey, Keys: keys}, domain.WindowIdentity{
			WindowID:  "w1",
			Integrity: domain.IntegrityMedium,
		}, ApprovalTierStandard, false)
		if dec.EffectiveRisk != domain.RiskL3HighRisk || !dec.HardFloor || !dec.RequireApproval || !dec.NeedsHand {
			t.Fatalf("keys=%v risk decision = %+v, want RiskL3HighRisk HardFloor=true RequireApproval=true NeedsHand=true", keys, dec)
		}
	}
}

func TestV053CoordinateLessScrollAuthoritativeResolutionBeforeApproval(t *testing.T) {
	exec := &fakeExecutor{}
	var prompt ApprovalPrompt
	obs := v051ValidObs("sess-1", 0)
	obs.CapturedAt = time.Time{} // fresh timestamp on each verify
	obs.ActiveWindow.Bounds = domain.Rect{X: 100, Y: 200, Width: 800, Height: 600}

	b := newTestBroker(t, exec, defaultVerifier(obs), func(p ApprovalPrompt) {
		prompt = p
	})
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}

	// 1. CoordinateLess on non-scroll action MUST fail closed.
	if _, err := b.Propose(context.Background(), v051Proposal(b.CurrentEpoch(), "act-bad-cl-click", domain.Action{
		Kind:           domain.ActionClick,
		CoordinateLess: true,
	})); !errors.Is(err, ErrUnsupportedAction) {
		t.Fatalf("expected ErrUnsupportedAction for CoordinateLess click, got %v", err)
	}

	// 2. CoordinateLess scroll with non-zero TargetPoint MUST fail closed.
	if _, err := b.Propose(context.Background(), v051Proposal(b.CurrentEpoch(), "act-bad-cl-pt", domain.Action{
		Kind:           domain.ActionScroll,
		CoordinateLess: true,
		TargetPoint:    domain.Point{X: 10, Y: 20},
		DeltaY:         -3,
	})); !errors.Is(err, ErrUnsupportedAction) {
		t.Fatalf("expected ErrUnsupportedAction for CoordinateLess scroll with TargetPoint, got %v", err)
	}

	// 3. Valid CoordinateLess scroll resolves ONCE in Propose to Bounds center (500, 500) before approval & dispatch.
	prop := v051Proposal(b.CurrentEpoch(), "act-cl-scroll", domain.Action{
		Kind:           domain.ActionScroll,
		CoordinateLess: true,
		DeltaY:         -5,
		Summary:        "scroll workspace",
	})
	res, err := b.Propose(context.Background(), prop)
	if err != nil {
		t.Fatalf("Propose CoordinateLess scroll failed: %v", err)
	}
	if res.ApprovalRequired {
		subRes, sErr := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
			ChallengeID:    prompt.ChallengeID,
			ChallengeNonce: prompt.ChallengeNonce,
			Epoch:          prompt.Epoch,
			Approved:       true,
		})
		if sErr != nil || (subRes.Outcome != domain.OutcomeSubmitted && subRes.Outcome != domain.OutcomeVerified) {
			t.Fatalf("SubmitApproval failed: res=%+v err=%v", subRes, sErr)
		}
	}
	if exec.count() != 1 {
		t.Fatalf("expected 1 executed action, got %d", exec.count())
	}
	gotAct := exec.lastAction()
	if gotAct.CoordinateLess {
		t.Fatal("broker must clear CoordinateLess after resolving authoritative TargetPoint")
	}
	if gotAct.TargetPoint.X != 500 || gotAct.TargetPoint.Y != 500 {
		t.Fatalf("expected resolved TargetPoint (500,500), got %+v", gotAct.TargetPoint)
	}
}

func TestV053PostApprovalStrictFreshnessAndNonPointerCancel(t *testing.T) {
	t.Run("stale_pre_approval_observation_rejected", func(t *testing.T) {
		exec := &fakeExecutor{}
		now := time.Now()
		var prompt ApprovalPrompt
		var calls atomic.Int32
		verifier := func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			n := calls.Add(1)
			snap := v051ValidObs("sess-1", p.Epoch)
			if n == 1 {
				snap.CapturedAt = now
			} else {
				// 1ms BEFORE approval acceptance — even though well within 2s maxObservationAge, MUST FAIL CLOSED!
				snap.CapturedAt = now.Add(99 * time.Millisecond)
			}
			return snap, nil
		}
		clock := now
		b, err := NewSafetyBroker(Config{
			SessionID:    "sess-1",
			Executor:     exec,
			Verifier:     verifier,
			ApprovalSink: func(p ApprovalPrompt) { prompt = p },
			Quiet:        NewQuietPeriodGuard(QuietPeriodConfig{}),
			NowFn:        func() time.Time { return clock },
		})
		if err != nil {
			t.Fatalf("NewSafetyBroker: %v", err)
		}
		b.SetTakeoverMonitorHealthy(true)
		_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

		if _, err := b.Propose(context.Background(), v051Proposal(b.CurrentEpoch(), "act-stale-post", domain.Action{
			Kind:        domain.ActionClick,
			TargetPoint: domain.Point{X: 120, Y: 140},
		})); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		clock = now.Add(100 * time.Millisecond) // approval accepted at +100ms
		subRes, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
			ChallengeID:    prompt.ChallengeID,
			ChallengeNonce: prompt.ChallengeNonce,
			Epoch:          prompt.Epoch,
			Approved:       true,
		})
		if !errors.Is(err, ErrTargetVerification) || subRes.Outcome != domain.OutcomeRejected {
			t.Fatalf("expected fail-closed ErrTargetVerification on pre-approval frame, got res=%+v err=%v", subRes, err)
		}
		if exec.count() != 0 {
			t.Fatalf("expected 0 executions on stale post-approval observation, got %d", exec.count())
		}
	})

	t.Run("takeover_cancels_slow_non_pointer_verifier", func(t *testing.T) {
		exec := &fakeExecutor{}
		enteredVerify := make(chan struct{}, 2)
		var callCount atomic.Int32
		var prompt ApprovalPrompt
		verifier := func(ctx context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			n := callCount.Add(1)
			if n == 2 {
				enteredVerify <- struct{}{}
				<-ctx.Done()
				return domain.ObservationSnapshot{}, ctx.Err()
			}
			return v051ValidObs("sess-1", p.Epoch), nil
		}
		b := newTestBroker(t, exec, verifier, func(p ApprovalPrompt) { prompt = p })
		_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

		propRes, err := b.Propose(context.Background(), v051Proposal(b.CurrentEpoch(), "act-slow-text", domain.Action{
			Kind:     domain.ActionText,
			Text:     "hello",
			BaseRisk: domain.RiskL1LowImpact,
		}))
		if err != nil || !propRes.ApprovalRequired {
			t.Fatalf("expected ActionText to require approval first, res=%+v err=%v", propRes, err)
		}

		done := make(chan error, 1)
		go func() {
			_, sErr := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
				ChallengeID:    prompt.ChallengeID,
				ChallengeNonce: prompt.ChallengeNonce,
				Epoch:          prompt.Epoch,
				Approved:       true,
			})
			done <- sErr
		}()
		select {
		case <-enteredVerify:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for non-pointer dispatch verifier")
		}
		b.HandleTakeover(domain.RevokeHumanTakeover, "user keyboard takeover during non-pointer verify")
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("expected error when takeover canceled slow non-pointer verifier")
			}
		case <-time.After(1 * time.Second):
			t.Fatal("takeover did not cancel in-flight non-pointer verifier within 1s")
		}
		if exec.count() != 0 {
			t.Fatalf("expected 0 executions after takeover cancel, got %d", exec.count())
		}
	})

	t.Run("verifier_ignoring_context_cancel_still_fails_closed", func(t *testing.T) {
		exec := &fakeExecutor{}
		enteredVerify := make(chan struct{}, 2)
		releaseVerify := make(chan struct{})
		var callCount atomic.Int32
		var prompt ApprovalPrompt
		verifier := func(ctx context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			n := callCount.Add(1)
			if n == 2 {
				enteredVerify <- struct{}{}
				<-ctx.Done()
				<-releaseVerify
				// Simulate a buggy/slow verifier that returns (validSnap, nil) even after ctx was cancelled!
				return v051ValidObs("sess-1", p.Epoch), nil
			}
			return v051ValidObs("sess-1", p.Epoch), nil
		}
		b := newTestBroker(t, exec, verifier, func(p ApprovalPrompt) { prompt = p })
		rtCaller := ipc.VerifiedPrincipal{PrincipalID: "rt-1", Role: domain.RoleRuntime, InstanceGen: 1}
		if err := b.AcquireWriteLeaseForPrincipal(rtCaller); err != nil {
			t.Fatalf("AcquireWriteLeaseForPrincipal: %v", err)
		}

		if _, err := b.ProposeVerified(context.Background(), rtCaller, v051Proposal(b.CurrentEpoch(), "act-late-verify", domain.Action{
			Kind:        domain.ActionClick,
			TargetPoint: domain.Point{X: 120, Y: 140},
		})); err != nil {
			t.Fatalf("ProposeVerified: %v", err)
		}
		done := make(chan error, 1)
		go func() {
			_, sErr := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
				ChallengeID:    prompt.ChallengeID,
				ChallengeNonce: prompt.ChallengeNonce,
				Epoch:          prompt.Epoch,
				Approved:       true,
			})
			done <- sErr
		}()
		select {
		case <-enteredVerify:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for post-approval verify")
		}
		// Cancel the in-flight action during post-approval verify, then let verifier return valid snap!
		cancelDone := make(chan error, 1)
		go func() {
			_, _, cErr := b.CancelPrincipalAction(rtCaller, "act-late-verify")
			cancelDone <- cErr
		}()
		close(releaseVerify)
		if cErr := <-cancelDone; cErr != nil {
			t.Fatalf("CancelPrincipalAction: %v", cErr)
		}
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("expected fail-closed error when verifyCtx was cancelled even if verifier returned nil err")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("SubmitApproval did not return after releaseVerify")
		}
		if exec.count() != 0 {
			t.Fatalf("expected 0 executions after CancelAction during verify, got %d", exec.count())
		}
	})
	_ = ipc.VerifiedPrincipal{}
}
