package main

import (
	"context"
	"runtime"
	"strings"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/classic"
	"github.com/web-casa/divemakeup/internal/platform/observe"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
)

func cliTestBrowser() (input, canonical string) {
	switch runtime.GOOS {
	case "darwin":
		return "Safari", "Safari"
	case "windows":
		return "Firefox", "firefox.exe"
	default:
		return "Firefox", "firefox"
	}
}

type stubCLIObserver struct {
	win domain.WindowIdentity
}

func (o *stubCLIObserver) Capture(_ context.Context, req ports.CaptureRequest) (domain.ObservationSnapshot, error) {
	return domain.ObservationSnapshot{
		ObservationID: "cli-obs-1",
		SessionID:     req.SessionID,
		Epoch:         req.Epoch,
		ActiveWindow:  o.win,
	}, nil
}
func (o *stubCLIObserver) Displays(context.Context) ([]domain.DisplayInfo, error) { return nil, nil }
func (o *stubCLIObserver) ActiveWindow(context.Context, int) (domain.WindowIdentity, error) {
	return o.win, nil
}
func (o *stubCLIObserver) TargetDigest(context.Context, domain.Point) (string, error) {
	return "d", nil
}

type stubCLIProposer struct {
	actions []domain.Action
}

func (p *stubCLIProposer) Propose(_ context.Context, prop domain.ActionProposal) (domain.ActionResult, error) {
	p.actions = append(p.actions, prop.Action)
	return domain.ActionResult{ActionID: prop.ActionID, Epoch: prop.Epoch, Outcome: domain.OutcomeVerified}, nil
}

func TestV0712CLIBridgePromptAndBrowserOpenURL(t *testing.T) {
	if !strings.Contains(cliBridgeClassicSystemPrompt, `"app":""`) {
		t.Fatal("cliBridgeClassicSystemPrompt must document optional \"app\" field")
	}
	if !strings.Contains(cliBridgeClassicSystemPrompt, `{"kind":"open_url","text":"https://www.google.com","app":"Safari"}`) {
		t.Fatal("cliBridgeClassicSystemPrompt must include 1-step open_url with app guidance")
	}

	bName, bCanon := cliTestBrowser()

	// Explicit "app" and "browser" alias decode cleanly.
	dec1, err := parseCLIBridgePlanDecision(`{"done":false,"summary":"open google","action":{"kind":"open_url","text":"https://www.google.com","app":"` + bName + `"}}`)
	if err != nil || dec1.Action == nil || dec1.Action.Kind != domain.ActionOpenURL || dec1.Action.App != bName {
		t.Fatalf("unexpected explicit app parse: dec=%+v err=%v", dec1, err)
	}
	dec2, err := parseCLIBridgePlanDecision(`{"done":false,"summary":"open google","action":{"kind":"open_url","text":"https://www.google.com","browser":"` + bName + `"}}`)
	if err != nil || dec2.Action == nil || dec2.Action.App != bName {
		t.Fatalf("unexpected browser alias parse: dec=%+v err=%v", dec2, err)
	}

	// Conflicting app + browser and non-string browser return recoverable schema errors.
	if _, err := parseCLIBridgePlanDecision(`{"done":false,"action":{"kind":"open_url","text":"https://www.google.com","app":"Firefox","browser":"Google Chrome"}}`); !classic.IsRecoverableSchemaError(err) {
		t.Fatalf("expected recoverable schema error on conflict, got %v", err)
	}
	if _, err := parseCLIBridgePlanDecision(`{"done":false,"action":{"kind":"open_url","text":"https://www.google.com","browser":42}}`); !classic.IsRecoverableSchemaError(err) {
		t.Fatalf("expected recoverable schema error on non-string browser, got %v", err)
	}

	// Drive real classic.Engine with cliBridgeClassicPlanner for a 1-step explicit open_url.
	calls := 0
	planner := &cliBridgeClassicPlanner{
		agentID: "codex",
		executeWithImageFunc: func(_ context.Context, _, _, prompt string, _ []byte, _ string, _, _ bool) (string, error) {
			calls++
			if !strings.Contains(prompt, `"app":""`) {
				t.Errorf("prompt missing app schema field")
			}
			if calls == 1 {
				return `{"done":false,"summary":"open google in browser","action":{"kind":"open_url","text":"https://www.google.com","app":"` + bName + `"}}`, nil
			}
			return `{"done":true,"summary":"done"}`, nil
		},
	}
	obs := &stubCLIObserver{
		win: domain.WindowIdentity{
			WindowID:             "w-files",
			PID:                  100,
			ProcessStartUnixNano: 1000,
			AppID:                "Files",
			Title:                "Files",
			Integrity:            domain.IntegrityMedium,
			Bounds:               domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
		},
	}
	prop := &stubCLIProposer{}
	eng, err := classic.NewEngine(classic.Config{
		SessionID: "sess-cli-v0712",
		ShareMode: domain.ShareFollowActive,
		Observer:  obs,
		Proposer:  prop,
		Planner:   planner,
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	res, err := eng.Run(context.Background(), "t-cli-1", "navigate to google with specified browser", 1)
	if err != nil || res.Status != classic.RunCompleted {
		t.Fatalf("expected completed, got res=%+v err=%v", res, err)
	}
	if len(prop.actions) != 1 || prop.actions[0].Kind != domain.ActionOpenURL || prop.actions[0].App != bCanon {
		t.Fatalf("expected 1 open_url with App=%q, got %+v", bCanon, prop.actions)
	}
}

func TestV0712ExclusionAwareObserverRecoversFromTransientSettleAndBlocksPollution(t *testing.T) {
	excl := privacy.NewExclusionHealthMachine(nil)
	step := 0
	obsWrap := &exclusionAwareObserver{
		excl: excl,
		captureFn: func(ctx context.Context, req ports.CaptureRequest) (observe.CaptureOutcome, error) {
			step++
			switch step {
			case 1:
				// Initial healthy capture before open_app.
				return observe.CaptureOutcome{
					DisplayRevision: 1,
					Exclusion:       privacy.ExclusionVerified,
					Snapshot: domain.ObservationSnapshot{
						ObservationID: "obs-1",
						SessionID:     req.SessionID,
						Epoch:         req.Epoch,
						ActiveWindow: domain.WindowIdentity{
							WindowID:             "w-1",
							PID:                  200,
							ProcessStartUnixNano: 1000,
							AppID:                "Finder",
							Integrity:            domain.IntegrityMedium,
							Bounds:               domain.Rect{X: 0, Y: 0, Width: 1200, Height: 800},
						},
					},
				}, nil
			case 2:
				// Simulate waitForNavigationSettle poll deadline expiry during open_app transition.
				return observe.CaptureOutcome{}, context.DeadlineExceeded
			case 3:
				return observe.CaptureOutcome{
					DisplayRevision: 2,
					Exclusion:       privacy.ExclusionVerified,
					Snapshot: domain.ObservationSnapshot{
						ObservationID: "obs-3",
						SessionID:     req.SessionID,
						Epoch:         req.Epoch,
						ActiveWindow: domain.WindowIdentity{
							WindowID:             "w-2",
							PID:                  201,
							ProcessStartUnixNano: 2000,
							AppID:                "Google Chrome",
							Integrity:            domain.IntegrityMedium,
							Bounds:               domain.Rect{X: 0, Y: 0, Width: 1200, Height: 800},
						},
					},
				}, nil
			default:
				// Simulate real self-pollution -> must transition to sticky HealthBlocked!
				return observe.CaptureOutcome{
					DisplayRevision: 2,
					Exclusion:       privacy.ExclusionFailed,
					SelfPollution:   privacy.SelfPollutionResult{Polluted: true},
				}, nil
			}
		},
	}

	req := ports.CaptureRequest{SessionID: "s1", Epoch: 1, ShareMode: domain.ShareFollowActive}
	if _, err := obsWrap.Capture(context.Background(), req); err != nil {
		t.Fatalf("step 1 capture failed: %v", err)
	}
	if !obsWrap.Healthy() {
		t.Fatal("expected Healthy() true after verified capture")
	}

	// Step 2: transient poll timeout must NOT wedge Healthy() into false.
	if _, err := obsWrap.Capture(context.Background(), req); err == nil {
		t.Fatal("expected deadline error on step 2")
	}
	if !obsWrap.Healthy() {
		t.Fatal("Healthy() must remain true (non-blocked) after transient poll deadline so Step 2 can re-verify")
	}

	// Also reset explicitly to HealthUnknown (as OnTopologyOrOverlayChanged does) and confirm re-verify succeeds.
	excl.OnTopologyOrOverlayChanged(2, "topology_changed")
	if !obsWrap.Healthy() {
		t.Fatal("Healthy() must allow Capture() to run BeginVerifying() when state is HealthUnknown")
	}
	if snap, err := obsWrap.Capture(context.Background(), req); err != nil || snap.ObservationID != "obs-3" {
		t.Fatalf("step 3 re-verification capture failed: snap=%+v err=%v", snap, err)
	}

	// Step 4: real self-pollution MUST transition to sticky HealthBlocked and block all further captures.
	if _, err := obsWrap.Capture(context.Background(), req); err == nil {
		t.Fatal("expected self-polluted capture to fail closed")
	}
	if obsWrap.Healthy() {
		t.Fatal("Healthy() must be false when state is HealthBlocked")
	}
	if _, err := obsWrap.Capture(context.Background(), req); err == nil {
		t.Fatal("subsequent Capture() must fail closed immediately while HealthBlocked")
	}
}
