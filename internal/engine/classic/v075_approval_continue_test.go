package classic

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
)

type stubObserver struct {
	snaps []domain.ObservationSnapshot
	idx   int
}

func (o *stubObserver) Displays(context.Context) ([]domain.DisplayInfo, error) { return nil, nil }
func (o *stubObserver) ActiveWindow(context.Context, int) (domain.WindowIdentity, error) {
	return o.snaps[0].ActiveWindow, nil
}
func (o *stubObserver) Capture(_ context.Context, req ports.CaptureRequest) (domain.ObservationSnapshot, error) {
	i := o.idx
	if i >= len(o.snaps) {
		i = len(o.snaps) - 1
	}
	o.idx++
	s := o.snaps[i]
	s.SessionID = req.SessionID
	s.Epoch = req.Epoch
	if s.CapturedAt.IsZero() {
		s.CapturedAt = time.Now()
	}
	return s, nil
}

type v075SeqPlanner struct {
	decisions []PlanDecision
	idx       int
}

func (p *v075SeqPlanner) Name() string { return "v075-seq" }
func (p *v075SeqPlanner) Plan(context.Context, PlanRequest) (PlanDecision, error) {
	if p.idx >= len(p.decisions) {
		return PlanDecision{Done: true, Summary: "done"}, nil
	}
	d := p.decisions[p.idx]
	p.idx++
	return d, nil
}

type seqProposer struct {
	proposed []string
	fn       func(domain.ActionProposal) (domain.ActionResult, error)
}

func (p *seqProposer) Propose(_ context.Context, prop domain.ActionProposal) (domain.ActionResult, error) {
	p.proposed = append(p.proposed, prop.ActionID)
	return p.fn(prop)
}

type recPersistence struct {
	pending   []string
	finalized []struct {
		actionID string
		outcome  domain.Outcome
		verified bool
	}
	finalizeErr error
}

func (r *recPersistence) RecordPendingStep(_ context.Context, intent PendingStepIntent) error {
	r.pending = append(r.pending, intent.ActionID)
	return nil
}
func (r *recPersistence) FinalizeStep(_ context.Context, _, actionID string, outcome domain.Outcome, verified bool, _ float64) error {
	if r.finalizeErr != nil {
		return r.finalizeErr
	}
	r.finalized = append(r.finalized, struct {
		actionID string
		outcome  domain.Outcome
		verified bool
	}{actionID: actionID, outcome: outcome, verified: verified})
	return nil
}

func baseSnap(id, digest string) domain.ObservationSnapshot {
	return domain.ObservationSnapshot{
		ObservationID:      id,
		TargetRegionDigest: digest,
		ActiveWindow: domain.WindowIdentity{
			WindowID:             "w1",
			AppID:                "com.example.app",
			Title:                "App",
			PID:                  42,
			ProcessStartUnixNano: 1,
			Integrity:            domain.IntegrityMedium,
		},
	}
}

func TestClassicApprovalContinuationVerifiedDoesNotRepropose(t *testing.T) {
	obs := &stubObserver{snaps: []domain.ObservationSnapshot{baseSnap("obs-1", "d1"), baseSnap("obs-2", "d2")}}
	planner := &v075SeqPlanner{decisions: []PlanDecision{
		{Summary: "Click Open", Action: &domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 10, Y: 20}, Summary: "Click Open"}},
		{Done: true, Summary: "Opened"},
	}}
	prop := &seqProposer{fn: func(ap domain.ActionProposal) (domain.ActionResult, error) {
		return domain.ActionResult{ActionID: ap.ActionID, Epoch: ap.Epoch, Outcome: domain.OutcomeNotStarted, ApprovalRequired: true, ChallengeID: "ch-1", Reason: "needs confirm"}, nil
	}}
	persist := &recPersistence{}
	var stages []string
	var pendingAtWait int

	eng, err := NewEngine(Config{
		SessionID: "s1",
		ShareMode: domain.ShareFollowActive,
		MaxSteps:  4,
		Observer:  obs,
		Proposer:  prop,
		Planner:   planner,
		Steps:     persist,
		OnProgress: func(stage string, _ int, _ string) {
			stages = append(stages, stage)
		},
		WaitApproval: func(_ context.Context, actionID string, expectedEpoch uint64) (domain.ActionResult, error) {
			pendingAtWait = len(persist.finalized)
			return domain.ActionResult{ActionID: actionID, Epoch: expectedEpoch, Outcome: domain.OutcomeVerified}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	res, err := eng.Run(context.Background(), "t1", "Open app", 1)
	if err != nil || res.Status != RunCompleted {
		t.Fatalf("expected RunCompleted after approval continuation, got res=%+v err=%v", res, err)
	}
	if pendingAtWait != 0 {
		t.Fatalf("step MUST remain pending while awaiting approval; finalized count=%d", pendingAtWait)
	}
	if len(prop.proposed) != 1 || prop.proposed[0] != "t1-s001" {
		t.Fatalf("actionID must NEVER be re-proposed; got %v", prop.proposed)
	}
	if len(persist.finalized) != 1 || persist.finalized[0].outcome != domain.OutcomeVerified || !persist.finalized[0].verified {
		t.Fatalf("unexpected finalized steps: %+v", persist.finalized)
	}
	wantStages := "planning,executing,awaiting_approval,planning"
	if got := strings.Join(stages, ","); got != wantStages {
		t.Fatalf("expected progress stages %q, got %q", wantStages, got)
	}
}

func TestClassicApprovalContinuationSubmittedRunsPostVerifierAndEpochCheck(t *testing.T) {
	obs := &stubObserver{snaps: []domain.ObservationSnapshot{baseSnap("obs-1", "d1"), baseSnap("obs-after", "d2"), baseSnap("obs-3", "d2")}}
	planner := &v075SeqPlanner{decisions: []PlanDecision{
		{Summary: "Click Save", Action: &domain.Action{Kind: domain.ActionClick, Summary: "Click Save"}},
		{Done: true, Summary: "Saved"},
	}}
	prop := &seqProposer{fn: func(ap domain.ActionProposal) (domain.ActionResult, error) {
		return domain.ActionResult{ActionID: ap.ActionID, Epoch: ap.Epoch, ApprovalRequired: true, ChallengeID: "ch-2"}, nil
	}}
	persist := &recPersistence{}
	postCalled := false
	eng, err := NewEngine(Config{
		SessionID: "s1",
		ShareMode: domain.ShareFollowActive,
		Observer:  obs,
		Proposer:  prop,
		Planner:   planner,
		Steps:     persist,
		PostVerifier: func(_ context.Context, before, after domain.ObservationSnapshot, _ domain.Action) (bool, string) {
			postCalled = true
			return before.TargetRegionDigest != after.TargetRegionDigest, "changed"
		},
		EpochCheck: func(expected uint64) bool { return expected == 1 },
		WaitApproval: func(_ context.Context, actionID string, expectedEpoch uint64) (domain.ActionResult, error) {
			return domain.ActionResult{ActionID: actionID, Epoch: expectedEpoch, Outcome: domain.OutcomeSubmitted}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	res, err := eng.Run(context.Background(), "t2", "Save file", 1)
	if err != nil || res.Status != RunCompleted || !postCalled {
		t.Fatalf("expected RunCompleted with PostVerifier called, got res=%+v postCalled=%v err=%v", res, postCalled, err)
	}
	if len(persist.finalized) != 1 || persist.finalized[0].outcome != domain.OutcomeSubmitted || !persist.finalized[0].verified {
		t.Fatalf("unexpected finalized step: %+v", persist.finalized)
	}
}

func TestClassicApprovalContinuationRejectedUnknownAndLegacyNil(t *testing.T) {
	// 1. Legacy WaitApproval == nil preserves RunPausedApproval.
	obs1 := &stubObserver{snaps: []domain.ObservationSnapshot{baseSnap("obs-1", "d1")}}
	p1 := &v075SeqPlanner{decisions: []PlanDecision{{Summary: "Click", Action: &domain.Action{Kind: domain.ActionClick}}}}
	pr1 := &seqProposer{fn: func(ap domain.ActionProposal) (domain.ActionResult, error) {
		return domain.ActionResult{ActionID: ap.ActionID, Epoch: ap.Epoch, ApprovalRequired: true, ChallengeID: "ch-leg"}, nil
	}}
	per1 := &recPersistence{}
	eng1, _ := NewEngine(Config{SessionID: "s1", ShareMode: domain.ShareFollowActive, Observer: obs1, Proposer: pr1, Planner: p1, Steps: per1})
	res1, err := eng1.Run(context.Background(), "t-leg", "do", 1)
	if err != nil || res1.Status != RunPausedApproval || res1.ChallengeID != "ch-leg" {
		t.Fatalf("expected legacy RunPausedApproval, got res=%+v err=%v", res1, err)
	}

	// 2. Rejected outcome pauses cleanly.
	obs2 := &stubObserver{snaps: []domain.ObservationSnapshot{baseSnap("obs-1", "d1")}}
	p2 := &v075SeqPlanner{decisions: []PlanDecision{{Summary: "Click", Action: &domain.Action{Kind: domain.ActionClick}}}}
	pr2 := &seqProposer{fn: func(ap domain.ActionProposal) (domain.ActionResult, error) {
		return domain.ActionResult{ActionID: ap.ActionID, Epoch: ap.Epoch, ApprovalRequired: true, ChallengeID: "ch-rej"}, nil
	}}
	per2 := &recPersistence{}
	eng2, _ := NewEngine(Config{
		SessionID: "s1", ShareMode: domain.ShareFollowActive, Observer: obs2, Proposer: pr2, Planner: p2, Steps: per2,
		WaitApproval: func(_ context.Context, actionID string, expectedEpoch uint64) (domain.ActionResult, error) {
			return domain.ActionResult{ActionID: actionID, Epoch: expectedEpoch, Outcome: domain.OutcomeRejected, Reason: "denied"}, nil
		},
	})
	res2, err := eng2.Run(context.Background(), "t-rej", "do", 1)
	if err != nil || res2.Status != RunPausedRejected || res2.Detail != "denied" {
		t.Fatalf("expected RunPausedRejected, got res=%+v err=%v", res2, err)
	}

	// 3. Timeout/disconnect error -> RunPausedUnknown, non-retryable, SafeToResume=false.
	obs3 := &stubObserver{snaps: []domain.ObservationSnapshot{baseSnap("obs-1", "d1")}}
	p3 := &v075SeqPlanner{decisions: []PlanDecision{{Summary: "Click", Action: &domain.Action{Kind: domain.ActionClick}}}}
	pr3 := &seqProposer{fn: func(ap domain.ActionProposal) (domain.ActionResult, error) {
		return domain.ActionResult{ActionID: ap.ActionID, Epoch: ap.Epoch, ApprovalRequired: true, ChallengeID: "ch-err"}, nil
	}}
	per3 := &recPersistence{}
	eng3, _ := NewEngine(Config{
		SessionID: "s1", ShareMode: domain.ShareFollowActive, Observer: obs3, Proposer: pr3, Planner: p3, Steps: per3,
		WaitApproval: func(context.Context, string, uint64) (domain.ActionResult, error) {
			return domain.ActionResult{}, errors.New("ipc disconnected")
		},
	})
	res3, err := eng3.Run(context.Background(), "t-err", "do", 1)
	if err == nil || res3.Status != RunPausedUnknown || res3.Checkpoint.SafeToResume || !res3.Checkpoint.HasAmbiguousPending {
		t.Fatalf("expected RunPausedUnknown non-resumable on wait error, got res=%+v err=%v", res3, err)
	}

	// 4. Finalize persistence error -> RunPausedUnknown, SafeToResume=false.
	obs4 := &stubObserver{snaps: []domain.ObservationSnapshot{baseSnap("obs-1", "d1")}}
	p4 := &v075SeqPlanner{decisions: []PlanDecision{{Summary: "Click", Action: &domain.Action{Kind: domain.ActionClick}}}}
	pr4 := &seqProposer{fn: func(ap domain.ActionProposal) (domain.ActionResult, error) {
		return domain.ActionResult{ActionID: ap.ActionID, Epoch: ap.Epoch, ApprovalRequired: true, ChallengeID: "ch-pe"}, nil
	}}
	per4 := &recPersistence{finalizeErr: errors.New("disk full")}
	eng4, _ := NewEngine(Config{
		SessionID: "s1", ShareMode: domain.ShareFollowActive, Observer: obs4, Proposer: pr4, Planner: p4, Steps: per4,
		WaitApproval: func(_ context.Context, actionID string, expectedEpoch uint64) (domain.ActionResult, error) {
			return domain.ActionResult{ActionID: actionID, Epoch: expectedEpoch, Outcome: domain.OutcomeVerified}, nil
		},
	})
	res4, err := eng4.Run(context.Background(), "t-pe", "do", 1)
	if err == nil || res4.Status != RunPausedUnknown || res4.Checkpoint.SafeToResume {
		t.Fatalf("expected RunPausedUnknown on persistence error, got res=%+v err=%v", res4, err)
	}

	// 5. System prompt includes macOS Spotlight, Windows Start, and language-matching guidance.
	for _, want := range []string{`["command","space"]`, `["win"]`, `["return"]`, "same language"} {
		if !strings.Contains(classicSystemPrompt, want) {
			t.Fatalf("classicSystemPrompt missing %q", want)
		}
	}
}
