package classic

import (
	"context"
	"encoding/json"
	"image/color"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/decision/grounding"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
)

type v078Obs struct {
	frames [][]byte
	idx    int
}

func (o *v078Obs) Displays(context.Context) ([]domain.DisplayInfo, error) { return nil, nil }
func (o *v078Obs) ActiveWindow(context.Context, int) (domain.WindowIdentity, error) {
	return domain.WindowIdentity{}, nil
}
func (o *v078Obs) Capture(_ context.Context, req ports.CaptureRequest) (domain.ObservationSnapshot, error) {
	var frame []byte
	if len(o.frames) > 0 {
		i := o.idx
		if i >= len(o.frames) {
			i = len(o.frames) - 1
		}
		frame = o.frames[i]
		o.idx++
	}
	return domain.ObservationSnapshot{
		ObservationID: "obs-v078",
		SessionID:     req.SessionID,
		Epoch:         req.Epoch,
		CapturedAt:    time.Now(),
		EncodedJPEG:   frame,
		ActiveWindow: domain.WindowIdentity{
			WindowID:             "win-browser",
			PID:                  777,
			ProcessStartUnixNano: 1000,
			AppID:                "com.apple.Safari",
			Title:                "Start Page",
			Integrity:            domain.IntegrityMedium,
			Bounds:               domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
		},
	}, nil
}

type v078Proposer struct {
	actions []domain.Action
	onCall  func(idx int, prop domain.ActionProposal) (domain.ActionResult, error)
}

func (p *v078Proposer) Propose(_ context.Context, prop domain.ActionProposal) (domain.ActionResult, error) {
	p.actions = append(p.actions, prop.Action)
	if p.onCall != nil {
		return p.onCall(len(p.actions)-1, prop)
	}
	return domain.ActionResult{ActionID: prop.ActionID, Epoch: prop.Epoch, Outcome: domain.OutcomeVerified}, nil
}

func TestV078OneTurnOpenURLCompletion(t *testing.T) {
	calls := 0
	planner := funcPlanner{fn: func(_ context.Context, _ PlanRequest) (PlanDecision, error) {
		calls++
		if calls == 1 {
			wire := jsonPlanWire{
				Summary: "Open Google",
				Action:  &jsonActionWire{Kind: "open_url", Text: "https://google.com", Summary: "Open Google"},
			}
			return wire.toDecision()
		}
		return PlanDecision{Done: true, Summary: "Opened Google"}, nil
	}}
	prop := &v078Proposer{}
	eng, err := NewEngine(Config{
		SessionID:             "sess-open-url",
		ShareMode:             domain.ShareFollowActive,
		Observer:              &v078Obs{},
		Proposer:              prop,
		Planner:               planner,
		InterStepSettleDelay:  time.Millisecond,
		PostScrollSettleDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	res, err := eng.Run(context.Background(), "t-url", "Open google.com", 1)
	if err != nil || res.Status != RunCompleted || res.StepsRun != 1 {
		t.Fatalf("expected 1-step open_url completion, got res=%+v err=%v", res, err)
	}
	if len(prop.actions) != 1 || prop.actions[0].Kind != domain.ActionOpenURL || prop.actions[0].Text != "https://google.com" {
		t.Fatalf("unexpected proposed actions: %+v", prop.actions)
	}
}

func TestV078MicroBatchWithAXElementIDAndPromptRendering(t *testing.T) {
	axCalls := 0
	turn1AXCalls := 0
	var sawPrompt string
	var turn int
	vlmCalled := false
	planner := funcPlanner{fn: func(_ context.Context, req PlanRequest) (PlanDecision, error) {
		turn++
		if turn == 1 {
			turn1AXCalls = axCalls
			sawPrompt = buildUserPromptText(req)
			if len(req.AXElements) != 2 {
				t.Fatalf("expected 2 filtered AX elements (sensitive/disabled/offscreen dropped), got %+v", req.AXElements)
			}
			// Verify focused interactive control ranked first (#1).
			if req.AXElements[0].Name != "Address and Search" {
				t.Fatalf("expected focused AXTextField ranked first, got %+v", req.AXElements[0])
			}
			// 3-action micro-batch using element_id=1.
			wire := jsonPlanWire{
				Summary: "Search Dive Makeup",
				Actions: []jsonActionWire{
					{Kind: "click", ElementID: 1, Summary: "Focus search"},
					{Kind: "text", Text: "Dive Makeup"},
					{Kind: "press", Keys: []string{"return"}},
				},
			}
			return wire.toDecision()
		}
		return PlanDecision{Done: true, Summary: "Searched"}, nil
	}}
	prop := &v078Proposer{}
	eng, err := NewEngine(Config{
		SessionID:     "sess-batch",
		ShareMode:     domain.ShareFollowActive,
		GroundingMode: grounding.ModeAXThenVLM,
		VLMGrounder: stubVLMFunc(func(context.Context, string, []byte) (domain.Point, float64, error) {
			vlmCalled = true
			return domain.Point{}, 0, nil
		}),
		AXSnapshotFn: func(context.Context, int) ([]grounding.Element, bool) {
			axCalls++
			return []grounding.Element{
				{ID: "pwd", Role: "AXTextField", Name: "Password", Bounds: domain.Rect{X: 10, Y: 10, Width: 100, Height: 30}, Enabled: true, Sensitive: true},
				{ID: "off", Role: "AXButton", Name: "Offscreen", Bounds: domain.Rect{X: 2000, Y: 10, Width: 80, Height: 30}, Enabled: true},
				{ID: "dis", Role: "AXButton", Name: "Disabled", Bounds: domain.Rect{X: 20, Y: 20, Width: 80, Height: 30}, Enabled: false},
				{ID: "btn", Role: "AXButton", Name: "Reload", Bounds: domain.Rect{X: 40, Y: 40, Width: 30, Height: 30}, Enabled: true},
				{ID: "addr", Role: "AXTextField", Name: "Address and Search", Bounds: domain.Rect{X: 540, Y: 36, Width: 200, Height: 32}, Enabled: true, Focused: true},
			}, false
		},
		Observer:              &v078Obs{},
		Proposer:              prop,
		Planner:               planner,
		InterStepSettleDelay:  time.Millisecond,
		PostScrollSettleDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	res, err := eng.Run(context.Background(), "t-batch", "Search Dive Makeup", 1)
	if err != nil || res.Status != RunCompleted || res.StepsRun != 3 {
		t.Fatalf("expected 3-action micro-batch completion in 1 plan turn, got res=%+v err=%v", res, err)
	}
	if turn1AXCalls != 1 || axCalls != turn {
		t.Fatalf("expected AXSnapshotFn called ONCE per turn, got turn1=%d total=%d turns=%d", turn1AXCalls, axCalls, turn)
	}
	if vlmCalled {
		t.Fatal("element_id exact AX hit must skip redundant VLM grounding")
	}
	if !strings.Contains(sawPrompt, "Interactive Controls (use element_id or x,y):") ||
		!strings.Contains(sawPrompt, `[1] role="AXTextField" name="Address and Search" center=(640,52) focused=true`) {
		t.Fatalf("prompt missing rendered AX control table:\n%s", sawPrompt)
	}
	if len(prop.actions) != 3 || prop.actions[0].TargetPoint.X != 640 || prop.actions[0].TargetPoint.Y != 52 {
		t.Fatalf("expected element_id=1 resolved to exact center (640,52), got %+v", prop.actions)
	}

	// Verify mid-batch abort when epoch is revoked right after sub-action 1.
	epochs := domain.NewEpochController()
	startEpoch := epochs.Current()
	turn = 0
	propAbort := &v078Proposer{
		onCall: func(idx int, p domain.ActionProposal) (domain.ActionResult, error) {
			if idx == 0 {
				epochs.Revoke(domain.RevokeHumanTakeover, "user grabbed mouse")
			}
			return domain.ActionResult{ActionID: p.ActionID, Epoch: p.Epoch, Outcome: domain.OutcomeVerified}, nil
		},
	}
	engAbort, _ := NewEngine(Config{
		SessionID:             "sess-batch-abort",
		ShareMode:             domain.ShareFollowActive,
		Epochs:                epochs,
		Observer:              &v078Obs{},
		Proposer:              propAbort,
		InterStepSettleDelay:  time.Millisecond,
		PostScrollSettleDelay: time.Millisecond,
		Planner: funcPlanner{fn: func(_ context.Context, _ PlanRequest) (PlanDecision, error) {
			wire := jsonPlanWire{
				Summary: "Batch",
				Actions: []jsonActionWire{
					{Kind: "click", X: 100, Y: 100, Summary: "step 1"},
					{Kind: "text", Text: "should not execute"},
					{Kind: "press", Keys: []string{"return"}},
				},
			}
			return wire.toDecision()
		}},
	})
	abortRes, err := engAbort.Run(context.Background(), "t-abort", "Abort mid-batch", startEpoch)
	if err != nil || abortRes.Status != RunStoppedEpoch || len(propAbort.actions) != 1 {
		t.Fatalf("expected immediate mid-batch RunStoppedEpoch after sub-action 1, got res=%+v actions=%d err=%v", abortRes, len(propAbort.actions), err)
	}
}

type stubVLMFunc func(context.Context, string, []byte) (domain.Point, float64, error)

func (f stubVLMFunc) Resolve(ctx context.Context, target string, frameJPEG []byte) (domain.Point, float64, error) {
	return f(ctx, target, frameJPEG)
}

func TestV078PerActionNoChangeLoopCircuitBreaker(t *testing.T) {
	sameFrame := encodeTestJPEG(200, 160, color.RGBA{R: 235, G: 235, B: 240, A: 255}, color.RGBA{R: 20, G: 20, B: 20, A: 255}, false)
	sameClick := &domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 100, Y: 80}, Summary: "Click Stuck"}
	planner := &seqPlanner{
		decisions: []PlanDecision{
			{Action: sameClick, Summary: "Try 1"},
			{Action: sameClick, Summary: "Try 2"},
			{Action: sameClick, Summary: "Try 3"},
			{Action: sameClick, Summary: "Try 4"},
		},
	}
	eng, err := NewEngine(Config{
		SessionID:             "sess-loop",
		ShareMode:             domain.ShareFollowActive,
		UnchangedScreenLimit:  5, // Higher global limit so per-action breaker trips first!
		Observer:              &seqObserver{frames: [][]byte{sameFrame, sameFrame, sameFrame, sameFrame}},
		Proposer:              &outcomeProposer{outcome: domain.OutcomeVerified},
		Planner:               planner,
		InterStepSettleDelay:  time.Millisecond,
		PostScrollSettleDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	res, err := eng.Run(context.Background(), "t-loop", "Click button", 1)
	if err != nil || res.Status != RunPausedUnchangedScreen || res.StepsRun != 3 {
		t.Fatalf("expected per-action breaker to pause on 2nd repeat (3 steps run), got res=%+v err=%v", res, err)
	}
	if len(planner.seenHints) < 3 || !strings.Contains(planner.seenHints[2], "DO NOT repeat the same click/scroll/key") {
		t.Fatalf("expected strong repeat advisory on 1st repeat turn, got hints=%v", planner.seenHints)
	}
}

func TestV078ProxyAndExtraContentThoughtSignaturePreservation(t *testing.T) {
	// 1. newHardenedHTTPClient MUST configure Proxy: http.ProxyFromEnvironment.
	cli := newHardenedHTTPClient(5 * time.Second)
	tr, ok := cli.Transport.(*http.Transport)
	if !ok || tr.Proxy == nil {
		t.Fatalf("expected *http.Transport with Proxy=http.ProxyFromEnvironment, got %#v", cli.Transport)
	}

	// 2. Round-trip preservation of extra_content.google.thought_signature on OpenAIToolCallWire & OpenAICompatPlanner.
	rawMsg := `{"role":"assistant","tool_calls":[{"id":"call_1","type":"function","function":{"name":"desktop_action","arguments":"{\"done\":false,\"summary\":\"open\",\"action\":{\"kind\":\"open_url\",\"text\":\"https://google.com\"}}"},"extra_content":{"google":{"thought_signature":"sig_abc_12345"}}}]}`
	var decoded OpenAIMessageWire
	if err := json.Unmarshal([]byte(rawMsg), &decoded); err != nil {
		t.Fatalf("unmarshal OpenAIMessageWire: %v", err)
	}
	reEncoded, err := json.Marshal(decoded)
	if err != nil {
		t.Fatalf("marshal OpenAIMessageWire: %v", err)
	}
	if !strings.Contains(string(reEncoded), `"thought_signature":"sig_abc_12345"`) {
		t.Fatalf("extra_content.google.thought_signature lost on round-trip: %s", string(reEncoded))
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":` + rawMsg + `}]}`))
	}))
	defer srv.Close()

	op, err := NewOpenAICompatPlanner(OpenAICompatConfig{
		Endpoint: srv.URL + "/v1/chat/completions",
		Model:    "gemini-2.5-flash",
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatPlanner: %v", err)
	}
	defer op.Close()
	dec, err := op.Plan(context.Background(), PlanRequest{TaskID: "t-sig", Prompt: "open google", StepSeq: 1})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if dec.Action == nil || dec.Action.Kind != domain.ActionOpenURL || !strings.Contains(string(dec.ExtraContent), `"thought_signature":"sig_abc_12345"`) {
		t.Fatalf("expected preserved thought_signature and open_url action, got dec=%+v extra=%s", dec, string(dec.ExtraContent))
	}

	// 3. Exceeding MaxBatchActions (4) in jsonPlanWire.toDecision() returns a recoverable schema error (no silent truncation).
	wire5 := jsonPlanWire{
		Actions: []jsonActionWire{
			{Kind: "click", X: 1, Y: 1},
			{Kind: "click", X: 2, Y: 2},
			{Kind: "click", X: 3, Y: 3},
			{Kind: "click", X: 4, Y: 4},
			{Kind: "click", X: 5, Y: 5},
		},
	}
	if _, err := wire5.toDecision(); !IsRecoverableSchemaError(err) {
		t.Fatalf("expected recoverable SchemaValidationError when batch exceeds %d, got err=%v", MaxBatchActions, err)
	}
}

func TestV078NavigationActionEndsMicroBatchBeforeTyping(t *testing.T) {
	turn := 0
	planner := funcPlanner{fn: func(_ context.Context, _ PlanRequest) (PlanDecision, error) {
		turn++
		switch turn {
		case 1:
			wire := jsonPlanWire{
				Summary: "Open Safari and type URL",
				Actions: []jsonActionWire{
					{Kind: "open_app", Text: "Safari", Summary: "Launch Safari"},
					{Kind: "text", Text: "should-wait-for-fresh-obs"},
				},
			}
			return wire.toDecision()
		case 2:
			wire := jsonPlanWire{
				Summary: "Type in fresh Safari observation",
				Action:  &jsonActionWire{Kind: "text", Text: "https://google.com"},
			}
			return wire.toDecision()
		default:
			return PlanDecision{Done: true, Summary: "Done"}, nil
		}
	}}
	prop := &v078Proposer{}
	frame1 := encodeTestJPEG(160, 120, color.RGBA{R: 230, G: 230, B: 235, A: 255}, color.RGBA{R: 20, G: 20, B: 20, A: 255}, false)
	frame2 := encodeTestJPEG(160, 120, color.RGBA{R: 210, G: 225, B: 245, A: 255}, color.RGBA{R: 20, G: 60, B: 180, A: 255}, true)
	obs := &v078Obs{frames: [][]byte{frame1, frame2}}
	eng, err := NewEngine(Config{
		SessionID:             "sess-nav-boundary",
		ShareMode:             domain.ShareFollowActive,
		Observer:              obs,
		Proposer:              prop,
		Planner:               planner,
		InterStepSettleDelay:  time.Millisecond,
		PostScrollSettleDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	res, err := eng.Run(context.Background(), "t-nav", "Open Safari and type URL", 1)
	if err != nil || res.Status != RunCompleted || res.StepsRun != 2 {
		t.Fatalf("expected navigation batch break and 2 total steps, got res=%+v err=%v", res, err)
	}
	if obs.idx < 2 || len(prop.actions) != 2 || prop.actions[0].Kind != domain.ActionOpenApp || prop.actions[1].Text != "https://google.com" {
		t.Fatalf("expected fresh capture after open_app before typing, got obs.idx=%d actions=%+v", obs.idx, prop.actions)
	}
}

func TestV078MicroBatchBreaksWhenElementIDShiftsOver20Px(t *testing.T) {
	axCall := 0
	turn := 0
	planner := funcPlanner{fn: func(_ context.Context, _ PlanRequest) (PlanDecision, error) {
		turn++
		if turn == 1 {
			wire := jsonPlanWire{
				Summary: "Click menu then shifted item",
				Actions: []jsonActionWire{
					{Kind: "click", ElementID: 1, Summary: "Open menu"},
					{Kind: "click", ElementID: 2, Summary: "Click item"},
				},
			}
			return wire.toDecision()
		}
		return PlanDecision{Done: true, Summary: "Replanned cleanly"}, nil
	}}
	prop := &v078Proposer{}
	eng, err := NewEngine(Config{
		SessionID: "sess-ax-drift",
		ShareMode: domain.ShareFollowActive,
		AXSnapshotFn: func(context.Context, int) ([]grounding.Element, bool) {
			axCall++
			itemX := 200.0
			if axCall >= 2 {
				// Shift item #2 by 45px (>20px threshold) after sub-action 1.
				itemX = 245.0
			}
			return []grounding.Element{
				{ID: "menu", Role: "AXButton", Name: "Menu", Bounds: domain.Rect{X: 10, Y: 10, Width: 80, Height: 30}, Enabled: true},
				{ID: "item", Role: "AXButton", Name: "Confirm", Bounds: domain.Rect{X: itemX, Y: 100, Width: 80, Height: 30}, Enabled: true},
			}, false
		},
		Observer:              &v078Obs{},
		Proposer:              prop,
		Planner:               planner,
		InterStepSettleDelay:  time.Millisecond,
		PostScrollSettleDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	res, err := eng.Run(context.Background(), "t-drift", "Click menu then confirm", 1)
	if err != nil || res.Status != RunCompleted || res.StepsRun != 1 {
		t.Fatalf("expected clean break after step 1 when element_id shifted >20px, got res=%+v err=%v", res, err)
	}
	if len(prop.actions) != 1 || prop.actions[0].Summary != "Open menu" {
		t.Fatalf("expected only step 1 executed before clean break, got %+v", prop.actions)
	}
	if axCall < 2 {
		t.Fatalf("expected fresh AXSnapshotFn re-check before sub-action 2, got axCall=%d", axCall)
	}
}
