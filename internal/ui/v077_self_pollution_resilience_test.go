package ui

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
	"github.com/web-casa/divemakeup/internal/platform/observe"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
)

type v077ResilienceObserver struct {
	mu      sync.Mutex
	calls   int
	dispRev uint64
	fn      func(call int, req ports.CaptureRequest) (observe.CaptureOutcome, error)
}

func (o *v077ResilienceObserver) CaptureDetailed(_ context.Context, req ports.CaptureRequest) (observe.CaptureOutcome, error) {
	o.mu.Lock()
	o.calls++
	call := o.calls
	fn := o.fn
	o.mu.Unlock()
	return fn(call, req)
}

func (o *v077ResilienceObserver) DisplayRevision() uint64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.dispRev == 0 {
		return 1
	}
	return o.dispRev
}

func (o *v077ResilienceObserver) Close() error { return nil }

func (o *v077ResilienceObserver) CallCount() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.calls
}

func v077ValidOutcome(req ports.CaptureRequest, dispRev uint64, excl privacy.ExclusionState, polluted bool) observe.CaptureOutcome {
	obs, _ := tutor.BuildSandboxObservation(tutor.SandboxFlyerAnnotateID, tutor.FlyerObservationOptions{
		SessionID:       req.SessionID,
		Epoch:           req.Epoch,
		DisplayRevision: dispRev,
		TargetRevision:  1,
	})
	if len(req.AuthorizedDisplayIDs) > 0 && len(obs.Layout.Tiles) > 0 {
		obs.Layout.Tiles[0].DisplayID = req.AuthorizedDisplayIDs[0]
	}
	return observe.CaptureOutcome{
		Snapshot:        obs,
		Exclusion:       excl,
		SelfPollution:   privacy.SelfPollutionResult{Polluted: polluted},
		DisplayRevision: dispRev,
	}
}

type v077StubProvider struct{}

func (p *v077StubProvider) Name() string { return string(config.ProviderMock) }
func (p *v077StubProvider) Capabilities() realtime.ProviderCapabilities {
	return realtime.ProviderCapabilities{SupportsOnDemandTurnImage: true}
}
func (p *v077StubProvider) Connect(context.Context, config.SessionPolicy) error  { return nil }
func (p *v077StubProvider) Events() <-chan realtime.Event                        { return nil }
func (p *v077StubProvider) SubmitTurn(context.Context, realtime.TurnInput) error { return nil }
func (p *v077StubProvider) CancelTurn(context.Context, uint64, uint64) error     { return nil }
func (p *v077StubProvider) Close() error                                         { return nil }

func newV077TestHarness(t *testing.T, obs *v077ResilienceObserver) (*SessionCore, *privacy.ExclusionHealthMachine, *OverlayManager, config.SessionPolicy, *tutor.TutorEngine, *[]control.Issue, *sync.Mutex) {
	t.Helper()
	mgr := NewOverlayManager(1, false)
	t.Cleanup(mgr.Close)
	if _, err := mgr.BindDisplay("disp-1", domain.Size{Width: 1280, Height: 720}, domain.Point{}, 1); err != nil {
		t.Fatalf("BindDisplay: %v", err)
	}
	excl := privacy.NewExclusionHealthMachine(time.Now)
	var issMu sync.Mutex
	var issues []control.Issue
	core := NewSessionCore(SessionCoreOptions{
		Observer:        obs,
		OverlayManager:  mgr,
		ExclusionHealth: excl,
		Callbacks: SessionCoreCallbacks{
			OnIssue: func(iss control.Issue) {
				issMu.Lock()
				issues = append(issues, iss)
				issMu.Unlock()
			},
		},
	})
	t.Cleanup(core.Close)

	cfg := config.DefaultConfig()
	cfg.Share.AuthorizedDisplayIDs = []string{"disp-1"}
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-v077",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
		CreatedAt:       time.Now(),
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}
	eng, err := tutor.NewTutorEngine(tutor.Options{
		Policy:          pol,
		Provider:        &v077StubProvider{},
		Epochs:          core.epochs,
		State:           core.state,
		Overlay:         mgr,
		Revisions:       mgr,
		ExclusionHealth: excl,
	})
	if err != nil {
		t.Fatalf("NewTutorEngine: %v", err)
	}
	t.Cleanup(func() { _ = eng.Close() })
	return core, excl, mgr, pol, eng, &issues, &issMu
}

func hasIssueCode(issues []control.Issue, mu *sync.Mutex, code control.IssueCode) bool {
	mu.Lock()
	defer mu.Unlock()
	for _, iss := range issues {
		if iss.Code == code {
			return true
		}
	}
	return false
}

func TestV077_TransientTimeoutRecoversWithoutStickyBlock(t *testing.T) {
	obs := &v077ResilienceObserver{dispRev: 1}
	obs.fn = func(call int, req ports.CaptureRequest) (observe.CaptureOutcome, error) {
		if call == 1 {
			return observe.CaptureOutcome{
				Exclusion:       privacy.ExclusionUnknown,
				DisplayRevision: 1,
			}, observe.ErrCaptureTimeout
		}
		return v077ValidOutcome(req, 1, privacy.ExclusionConfigured, false), nil
	}

	core, excl, _, pol, _, issues, issMu := newV077TestHarness(t, obs)

	err := core.verifyExclusionHealth(context.Background(), pol, true)
	if !errors.Is(err, observe.ErrCaptureTimeout) {
		t.Fatalf("expected ErrCaptureTimeout on transient failure, got %v", err)
	}
	if st := excl.Snapshot().State; st != privacy.HealthUnknown {
		t.Fatalf("expected non-sticky HealthUnknown after timeout, got %s", st)
	}
	if excl.CanUpload() {
		t.Fatal("HealthUnknown must remain fail-closed (CanUpload == false)")
	}
	if hasIssueCode(*issues, issMu, control.IssueSelfPollutionDetected) {
		t.Fatal("transient capture timeout must not emit IssueSelfPollutionDetected")
	}

	// Next verification call recovers cleanly without explicit recovery from HealthBlocked.
	if err := core.verifyExclusionHealth(context.Background(), pol, false); err != nil {
		t.Fatalf("expected next verifyExclusionHealth to recover cleanly, got %v", err)
	}
	if st := excl.Snapshot().State; st != privacy.HealthHealthy || !excl.CanUpload() {
		t.Fatalf("expected HealthHealthy after recovery, got %s (canUpload=%v)", st, excl.CanUpload())
	}
}

func TestV077_TopologyBumpMidProbeRetriesOnceAndSucceeds(t *testing.T) {
	t.Run("verifyExclusionHealth", func(t *testing.T) {
		var excl *privacy.ExclusionHealthMachine
		obs := &v077ResilienceObserver{dispRev: 1}
		obs.fn = func(call int, req ports.CaptureRequest) (observe.CaptureOutcome, error) {
			if call == 1 {
				// Simulate concurrent display/overlay topology bump invalidating the in-flight probe.
				obs.mu.Lock()
				obs.dispRev = 2
				obs.mu.Unlock()
				excl.OnTopologyOrOverlayChanged(2, "overlay_rebuilt")
				return v077ValidOutcome(req, 1, privacy.ExclusionConfigured, false), nil
			}
			return v077ValidOutcome(req, 2, privacy.ExclusionConfigured, false), nil
		}

		core, h, _, pol, _, issues, issMu := newV077TestHarness(t, obs)
		excl = h

		if err := core.verifyExclusionHealth(context.Background(), pol, false); err != nil {
			t.Fatalf("expected single auto-retry to succeed after topology bump, got %v", err)
		}
		if obs.CallCount() != 2 {
			t.Fatalf("expected 2 capture calls (1 stale + 1 retry), got %d", obs.CallCount())
		}
		if h.Snapshot().State != privacy.HealthHealthy {
			t.Fatalf("expected HealthHealthy, got %s", h.Snapshot().State)
		}
		if hasIssueCode(*issues, issMu, control.IssueSelfPollutionDetected) {
			t.Fatal("stale topology probe that succeeded on retry must not emit IssueSelfPollutionDetected")
		}
	})

	t.Run("capturePhysicalForTurn", func(t *testing.T) {
		var excl *privacy.ExclusionHealthMachine
		obs := &v077ResilienceObserver{dispRev: 1}
		obs.fn = func(call int, req ports.CaptureRequest) (observe.CaptureOutcome, error) {
			if call == 2 {
				// Call 1 was initial verifyExclusionHealth; call 2 is first turn capture -> bump topology mid-flight.
				obs.mu.Lock()
				obs.dispRev = 2
				obs.mu.Unlock()
				excl.OnTopologyOrOverlayChanged(2, "display_changed")
				return v077ValidOutcome(req, 1, privacy.ExclusionConfigured, false), nil
			}
			dispRev := obs.DisplayRevision()
			return v077ValidOutcome(req, dispRev, privacy.ExclusionConfigured, false), nil
		}

		core, h, _, pol, eng, issues, issMu := newV077TestHarness(t, obs)
		excl = h

		if err := core.verifyExclusionHealth(context.Background(), pol, true); err != nil {
			t.Fatalf("initial verifyExclusionHealth: %v", err)
		}
		if _, err := core.capturePhysicalForTurn(context.Background(), pol, eng); err != nil {
			t.Fatalf("expected capturePhysicalForTurn retry to succeed after topology bump, got %v", err)
		}
		if h.Snapshot().State != privacy.HealthHealthy {
			t.Fatalf("expected HealthHealthy after retry, got %s", h.Snapshot().State)
		}
		if hasIssueCode(*issues, issMu, control.IssueSelfPollutionDetected) {
			t.Fatal("mid-turn topology bump that recovered on retry must not emit IssueSelfPollutionDetected")
		}
	})
}

func TestV077_RealSelfPollutionAndExclusionFailedStayStickyBlocked(t *testing.T) {
	for _, tc := range []struct {
		name      string
		exclusion privacy.ExclusionState
		polluted  bool
		capErr    error
	}{
		{"polluted", privacy.ExclusionConfigured, true, nil},
		{"exclusion_failed", privacy.ExclusionFailed, false, privacy.ErrExclusionFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			obs := &v077ResilienceObserver{dispRev: 1}
			obs.fn = func(_ int, req ports.CaptureRequest) (observe.CaptureOutcome, error) {
				out := v077ValidOutcome(req, 1, tc.exclusion, tc.polluted)
				return out, tc.capErr
			}

			core, excl, _, pol, _, issues, issMu := newV077TestHarness(t, obs)
			err := core.verifyExclusionHealth(context.Background(), pol, true)
			if err == nil {
				t.Fatal("expected verifyExclusionHealth to fail closed")
			}
			if excl.Snapshot().State != privacy.HealthBlocked || excl.CanUpload() {
				t.Fatalf("expected sticky HealthBlocked, got %s (canUpload=%v)", excl.Snapshot().State, excl.CanUpload())
			}
			if obs.CallCount() != 1 {
				t.Fatalf("real %s must NOT retry, got %d calls", tc.name, obs.CallCount())
			}
			if !hasIssueCode(*issues, issMu, control.IssueSelfPollutionDetected) {
				t.Fatalf("expected IssueSelfPollutionDetected for %s", tc.name)
			}
		})
	}
}
