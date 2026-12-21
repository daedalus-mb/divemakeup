package classic

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/decision/grounding"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/telemetry"
)

func TestV0711WireAliasNormalizationAndRawSecurityPreservation(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
		kind domain.ActionKind
	}{
		{"open_url_text_wins", `{"action":{"kind":"open_url","text":"https://text.example","url":"https://url.example"}}`, "https://text.example", domain.ActionOpenURL},
		{"open_url_whitespace_text_uses_url", `{"action":{"kind":"open_url","text":"   ","url":"https://url.example","href":"https://href.example"}}`, "https://url.example", domain.ActionOpenURL},
		{"open_url_nonstring_text_and_url_uses_href", `{"action":{"kind":"open_url","text":123,"url":456,"href":"https://href.example","target":"https://target.example"}}`, "https://href.example", domain.ActionOpenURL},
		{"open_url_uses_target_then_value", `{"action":{"kind":"open_url","url":null,"href":true,"target":"https://target.example","value":"https://val.example"}}`, "https://target.example", domain.ActionOpenURL},
		{"open_url_uses_value", `{"action":{"kind":"open_url","target":[],"value":"https://val.example"}}`, "https://val.example", domain.ActionOpenURL},
		{"open_app_precedence_app", `{"action":{"kind":"open_app","app":"Safari","app_name":"Chrome"}}`, "Safari", domain.ActionOpenApp},
		{"open_app_app_name", `{"action":{"kind":"open_app","app":99,"app_name":"Notes","application":"Mail"}}`, "Notes", domain.ActionOpenApp},
		{"open_app_application", `{"action":{"kind":"open_app","application":"Finder","name":"Preview"}}`, "Finder", domain.ActionOpenApp},
		{"open_app_name", `{"action":{"kind":"open_app","name":"Calculator","target":"TextEdit"}}`, "Calculator", domain.ActionOpenApp},
		{"open_app_target", `{"action":{"kind":"open_app","target":"TextEdit","value":"Music"}}`, "TextEdit", domain.ActionOpenApp},
		{"open_app_value", `{"action":{"kind":"open_app","value":"Calendar"}}`, "Calendar", domain.ActionOpenApp},
		{"text_value_wins_over_content", `{"action":{"kind":"text","value":"from-val","content":"from-content"}}`, "from-val", domain.ActionText},
		{"text_content_fallback", `{"action":{"kind":"text","value":{"bad":1},"content":"from-content"}}`, "from-content", domain.ActionText},
		{"text_preserves_deliberate_space", `{"action":{"kind":"text","text":" "}}`, " ", domain.ActionText},
		{"click_ignores_value_alias", `{"action":{"kind":"click","x":10,"y":20,"value":"should-ignore"}}`, "", domain.ActionClick},
		{"raw_javascript_not_overridden_by_safe_url", `{"action":{"kind":"open_url","text":"javascript:alert(1)","url":"https://safe.example"}}`, "javascript:alert(1)", domain.ActionOpenURL},
		{"raw_control_char_preserved_in_alias", `{"action":{"kind":"open_url","url":"https://evil.example/\u0000path"}}`, "https://evil.example/\x00path", domain.ActionOpenURL},
		{"raw_path_traversal_preserved_in_app", `{"action":{"kind":"open_app","app":"../bin/sh"}}`, "../bin/sh", domain.ActionOpenApp},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dec, err := ParsePlanJSON(tc.raw)
			if err != nil {
				t.Fatalf("ParsePlanJSON(%s) unexpected err: %v", tc.raw, err)
			}
			if dec.Action == nil || dec.Action.Kind != tc.kind || dec.Action.Text != tc.want {
				t.Fatalf("got action=%+v, want kind=%q text=%q", dec.Action, tc.kind, tc.want)
			}
		})
	}

	// Verify all three HTTP planners share exact parity and schema descriptions.
	if !strings.Contains(classicSystemPrompt, `kind="open_url"`) || !strings.Contains(classicSystemPrompt, `kind="open_app"`) || !strings.Contains(classicSystemPrompt, `"text"`) {
		t.Fatal("classicSystemPrompt must document open_url/open_app text payload requirements")
	}

	// OpenAICompatPlanner
	openAICli := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"{\"action\":{\"kind\":\"open_url\",\"url\":\"https://openai-alias.example\"}}"}}]}`)),
		}, nil
	})}
	op, err := NewOpenAICompatPlanner(OpenAICompatConfig{Endpoint: "http://127.0.0.1:49201/v1/chat/completions", Model: "m", HTTPClient: openAICli})
	if err != nil {
		t.Fatalf("NewOpenAICompatPlanner: %v", err)
	}
	defer op.Close()
	if dec, err := op.Plan(context.Background(), PlanRequest{TaskID: "t1", Prompt: "go"}); err != nil || dec.Action.Text != "https://openai-alias.example" {
		t.Fatalf("OpenAICompatPlanner alias failed: dec=%+v err=%v", dec, err)
	}

	// OpenAIResponsesPlanner
	respCli := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"{\"action\":{\"kind\":\"open_app\",\"app_name\":\"Safari\"}}"}]}]}`)),
		}, nil
	})}
	rp, err := NewOpenAIResponsesPlanner(OpenAICompatConfig{Endpoint: "http://127.0.0.1:49202/v1/responses", Model: "m", HTTPClient: respCli})
	if err != nil {
		t.Fatalf("NewOpenAIResponsesPlanner: %v", err)
	}
	defer rp.Close()
	if dec, err := rp.Plan(context.Background(), PlanRequest{TaskID: "t1", Prompt: "go"}); err != nil || dec.Action.Text != "Safari" {
		t.Fatalf("OpenAIResponsesPlanner alias failed: dec=%+v err=%v", dec, err)
	}

	// AnthropicCompatPlanner (also inspect input_schema descriptions)
	var sawAnthropicSchema string
	antCli := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		sawAnthropicSchema = string(raw)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"content":[{"type":"tool_use","name":"desktop_action","input":{"kind":"open_url","url":"https://anthropic-alias.example"}}]}`)),
		}, nil
	})}
	ap, err := NewAnthropicCompatPlanner(AnthropicCompatConfig{Endpoint: "http://127.0.0.1:49203/v1/messages", Model: "m", HTTPClient: antCli})
	if err != nil {
		t.Fatalf("NewAnthropicCompatPlanner: %v", err)
	}
	defer ap.Close()
	if dec, err := ap.Plan(context.Background(), PlanRequest{TaskID: "t1", Prompt: "go"}); err != nil || dec.Action.Text != "https://anthropic-alias.example" {
		t.Fatalf("AnthropicCompatPlanner alias failed: dec=%+v err=%v", dec, err)
	}
	if !strings.Contains(sawAnthropicSchema, `open_url`) || !strings.Contains(sawAnthropicSchema, `open_app`) || !strings.Contains(sawAnthropicSchema, `https://...`) {
		t.Fatalf("Anthropic desktop_action schema missing explicit open_url/open_app descriptions: %s", sawAnthropicSchema)
	}
}

type v0711StepPersist struct {
	mu        sync.Mutex
	pending   []PendingStepIntent
	finalized []struct {
		actionID string
		outcome  domain.Outcome
		verified bool
	}
}

func (p *v0711StepPersist) RecordPendingStep(_ context.Context, intent PendingStepIntent) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pending = append(p.pending, intent)
	return nil
}

func (p *v0711StepPersist) FinalizeStep(_ context.Context, _, actionID string, outcome domain.Outcome, verified bool, _ float64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.finalized = append(p.finalized, struct {
		actionID string
		outcome  domain.Outcome
		verified bool
	}{actionID: actionID, outcome: outcome, verified: verified})
	return nil
}

func TestV0711AtomicPreBatchValidationAndZeroImageInlineRepair(t *testing.T) {
	frame := makeWave11JPEG(t, 120)
	baseWin := domain.WindowIdentity{WindowID: "w1", PID: 100, ProcessStartUnixNano: 1, Integrity: domain.IntegrityMedium, Bounds: domain.Rect{X: 0, Y: 0, Width: 800, Height: 600}}

	// 1. Atomic pre-batch validation: action[0] valid, action[1] invalid -> zero Broker calls, zero pending steps;
	// retry #1 strips screenshot completely, carries repair advisory, succeeds with StepsRun=2 & seq intact!
	var seenReqs []PlanRequest
	prop := &v078Proposer{}
	persist := &v0711StepPersist{}
	tracker := telemetry.NewCostTracker()
	callIdx := 0
	planner := stubPlannerFunc{name: "repair-ok", fn: func(_ context.Context, req PlanRequest) (PlanDecision, error) {
		seenReqs = append(seenReqs, req)
		callIdx++
		switch callIdx {
		case 1:
			// Batch has valid click at [0] and unsafe javascript: open_url at [1].
			return PlanDecision{
				Actions: []domain.Action{
					{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 10, Y: 10}},
					{Kind: domain.ActionOpenURL, Text: "javascript:alert(1)"},
				},
				ActionElementIDs: []int{0, 0},
			}, nil
		case 2:
			// Record repair retry text token usage honestly.
			tracker.Record(telemetry.UsageRecord{Provider: "openai", Model: "gpt-5-mini", InputTokens: 200, OutputTokens: 50})
			return PlanDecision{
				Actions: []domain.Action{
					{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 10, Y: 10}},
					{Kind: domain.ActionOpenURL, Text: "https://safe.example"},
				},
				ActionElementIDs: []int{0, 0},
			}, nil
		default:
			return PlanDecision{Done: true, Summary: "ok"}, nil
		}
	}}
	eng, err := NewEngine(Config{
		SessionID:             "sess-repair",
		ShareMode:             domain.ShareFollowActive,
		MaxImagesPerTask:      1,
		Observer:              &wave11SeqObserver{snaps: []domain.ObservationSnapshot{{ObservationID: "o1", EncodedJPEG: frame, ActiveWindow: baseWin}}},
		Proposer:              prop,
		Steps:                 persist,
		Planner:               planner,
		InterStepSettleDelay:  -1,
		PostScrollSettleDelay: -1,
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	res, err := eng.Run(context.Background(), "t-repair", "open safe site", 1)
	if err != nil || res.Status != RunCompleted || res.StepsRun != 2 {
		t.Fatalf("expected repaired 2-step completion, got res=%+v err=%v", res, err)
	}
	if len(seenReqs) != 3 {
		t.Fatalf("expected 3 planner calls (bad, repair, done), got %d", len(seenReqs))
	}
	if !seenReqs[1].OmitScreenshot || len(seenReqs[1].Observation.EncodedJPEG) != 0 || len(seenReqs[1].InspectJPEG) != 0 || seenReqs[1].InspectTransform != nil {
		t.Fatalf("repair retry MUST strip screenshot and set OmitScreenshot=true: %+v", seenReqs[1])
	}
	if !strings.Contains(seenReqs[1].AdvisoryHint, "Schema repair required") || !strings.Contains(seenReqs[1].AdvisoryHint, "open_url") {
		t.Fatalf("repair retry missing specific field advisory: %q", seenReqs[1].AdvisoryHint)
	}
	if seenReqs[1].StepSeq != 1 {
		t.Fatalf("repair retry must NOT increment StepSeq, got %d", seenReqs[1].StepSeq)
	}
	if len(persist.pending) != 2 || len(prop.actions) != 2 || prop.actions[1].Text != "https://safe.example" {
		t.Fatalf("expected atomic execution only after repair, pending=%d actions=%+v", len(persist.pending), prop.actions)
	}
	if tracker.Snapshot().InputTokens != 200 || tracker.Snapshot().OutputTokens != 50 {
		t.Fatalf("expected repair text token usage recorded, got %+v", tracker.Snapshot())
	}

	// 2. Exhausting 2 repair retries fails closed with RunPausedRejected (3 total calls, 0 broker proposals, 0 pending steps).
	invalidCases := []struct {
		name string
		err  error
		dec  PlanDecision
	}{
		{"over_max_batch", &SchemaValidationError{Reason: "actions batch has 5 items"}, PlanDecision{}},
		{"empty_open_url", nil, PlanDecision{Action: &domain.Action{Kind: domain.ActionOpenURL, Text: "   "}}},
		{"file_scheme_url", nil, PlanDecision{Action: &domain.Action{Kind: domain.ActionOpenURL, Text: "file:///etc/passwd"}}},
		{"path_traversal_app", nil, PlanDecision{Action: &domain.Action{Kind: domain.ActionOpenApp, Text: "../evil"}}},
		{"empty_text", nil, PlanDecision{Action: &domain.Action{Kind: domain.ActionText, Text: ""}}},
		{"empty_hotkey", nil, PlanDecision{Action: &domain.Action{Kind: domain.ActionHotkey, Keys: nil}}},
		{"empty_focus_window", nil, PlanDecision{Action: &domain.Action{Kind: domain.ActionFocusWindow, TargetWindowID: " "}}},
		{"nan_click", nil, PlanDecision{Action: &domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: math.NaN(), Y: 10}}}},
		{"inf_drag_end", nil, PlanDecision{Action: &domain.Action{Kind: domain.ActionDrag, TargetPoint: domain.Point{X: 1, Y: 1}, EndPoint: domain.Point{X: math.Inf(1), Y: 2}}}},
		{"zero_scroll", nil, PlanDecision{Action: &domain.Action{Kind: domain.ActionScroll, TargetPoint: domain.Point{X: 10, Y: 10}, DeltaX: 0, DeltaY: 0}}},
		{"bad_element_id", nil, PlanDecision{Action: &domain.Action{Kind: domain.ActionClick}, TargetElementID: 5}},
	}
	for _, tc := range invalidCases {
		t.Run("exhaust_"+tc.name, func(t *testing.T) {
			var attempts atomic.Int32
			p := &v078Proposer{}
			st := &v0711StepPersist{}
			e, err := NewEngine(Config{
				SessionID:             "s-ex",
				ShareMode:             domain.ShareFollowActive,
				Observer:              &wave11SeqObserver{snaps: []domain.ObservationSnapshot{{ObservationID: "o1", EncodedJPEG: frame, ActiveWindow: baseWin}}},
				Proposer:              p,
				Steps:                 st,
				InterStepSettleDelay:  -1,
				PostScrollSettleDelay: -1,
				Planner: stubPlannerFunc{name: "bad", fn: func(_ context.Context, req PlanRequest) (PlanDecision, error) {
					n := attempts.Add(1)
					if n > 1 && (!req.OmitScreenshot || len(req.Observation.EncodedJPEG) != 0) {
						t.Errorf("retry %d did not strip screenshot", n-1)
					}
					return tc.dec, tc.err
				}},
			})
			if err != nil {
				t.Fatalf("NewEngine: %v", err)
			}
			r, rErr := e.Run(context.Background(), "t-ex", "test", 1)
			if rErr == nil || r.Status != RunPausedRejected || attempts.Load() != 3 {
				t.Fatalf("expected RunPausedRejected after 3 attempts (1+2 retries), got status=%s attempts=%d err=%v", r.Status, attempts.Load(), rErr)
			}
			if len(p.actions) != 0 || len(st.pending) != 0 || !r.Checkpoint.SafeToResume {
				t.Fatalf("expected zero side effects and resumable checkpoint, actions=%d pending=%d cp=%+v", len(p.actions), len(st.pending), r.Checkpoint)
			}
		})
	}

	// 3. highRiskShellOrAdmin open_app ("Terminal") is NOT treated as schema error and reaches SafetyBroker.
	propTerm := &v078Proposer{onCall: func(_ int, p domain.ActionProposal) (domain.ActionResult, error) {
		return domain.ActionResult{ActionID: p.ActionID, Epoch: p.Epoch, ApprovalRequired: true, ChallengeID: "ch-term", Reason: "shell escalation"}, nil
	}}
	engTerm, _ := NewEngine(Config{
		SessionID:             "s-term",
		ShareMode:             domain.ShareFollowActive,
		Observer:              &wave11SeqObserver{snaps: []domain.ObservationSnapshot{{ObservationID: "o1", EncodedJPEG: frame, ActiveWindow: baseWin}}},
		Proposer:              propTerm,
		InterStepSettleDelay:  -1,
		PostScrollSettleDelay: -1,
		Planner: stubPlannerFunc{name: "term", fn: func(context.Context, PlanRequest) (PlanDecision, error) {
			return PlanDecision{Action: &domain.Action{Kind: domain.ActionOpenApp, Text: "Terminal"}}, nil
		}},
	})
	termRes, termErr := engTerm.Run(context.Background(), "t-term", "inspect diagnostics inside Terminal utility", 1)
	if termErr != nil || termRes.Status != RunPausedApproval || len(propTerm.actions) != 1 || propTerm.actions[0].Text != "Terminal" {
		t.Fatalf("high-risk Terminal MUST route to approval, got status=%s actions=%+v err=%v", termRes.Status, propTerm.actions, termErr)
	}

	// 4. Epoch revocation during repair retry stops cleanly with RunStoppedEpoch.
	var epCalls atomic.Int32
	engEp, _ := NewEngine(Config{
		SessionID:             "s-ep",
		ShareMode:             domain.ShareFollowActive,
		Observer:              &wave11SeqObserver{snaps: []domain.ObservationSnapshot{{ObservationID: "o1", EncodedJPEG: frame, ActiveWindow: baseWin}}},
		Proposer:              &v078Proposer{},
		InterStepSettleDelay:  -1,
		PostScrollSettleDelay: -1,
		EpochCheck: func(uint64) bool {
			return epCalls.Add(1) <= 1 // Valid for obs; revoked before repair retry #1.
		},
		Planner: stubPlannerFunc{name: "bad-ep", fn: func(context.Context, PlanRequest) (PlanDecision, error) {
			return PlanDecision{}, &SchemaValidationError{Reason: "missing text"}
		}},
	})
	epRes, _ := engEp.Run(context.Background(), "t-ep", "test", 1)
	if epRes.Status != RunStoppedEpoch {
		t.Fatalf("expected RunStoppedEpoch when epoch revoked before retry, got %+v", epRes)
	}
}

type v0711NavObserver struct {
	mu    sync.Mutex
	steps []struct {
		snap domain.ObservationSnapshot
		err  error
	}
	idx int
}

func (o *v0711NavObserver) Displays(context.Context) ([]domain.DisplayInfo, error) { return nil, nil }
func (o *v0711NavObserver) ActiveWindow(context.Context, int) (domain.WindowIdentity, error) {
	return domain.WindowIdentity{}, nil
}
func (o *v0711NavObserver) Capture(context.Context, ports.CaptureRequest) (domain.ObservationSnapshot, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.idx >= len(o.steps) {
		last := o.steps[len(o.steps)-1]
		return last.snap, last.err
	}
	st := o.steps[o.idx]
	o.idx++
	return st.snap, st.err
}
func (o *v0711NavObserver) calls() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.idx
}

func TestV0711WaitForNavigationSettleBoundsAndTransientErrors(t *testing.T) {
	desktopWin := domain.WindowIdentity{WindowID: "desktop", PID: 0, Integrity: domain.IntegrityMedium}
	before := domain.ObservationSnapshot{ObservationID: "before", ActiveWindow: desktopWin}
	obsChangedErr := errors.New("observe: target or display topology changed during capture (retry required)")

	// 1. Transient observation-changed + desktop + bouncing bounds -> settles ONLY after 2 consecutive real samples within ±1.0 pt!
	obs := &v0711NavObserver{
		steps: []struct {
			snap domain.ObservationSnapshot
			err  error
		}{
			{err: obsChangedErr},
			{snap: domain.ObservationSnapshot{ObservationID: "desk", ActiveWindow: desktopWin}},
			{snap: domain.ObservationSnapshot{ObservationID: "anim1", ActiveWindow: domain.WindowIdentity{WindowID: "safari-1", PID: 42, Integrity: domain.IntegrityMedium, Bounds: domain.Rect{X: 100, Y: 100, Width: 800, Height: 600}}}},
			{snap: domain.ObservationSnapshot{ObservationID: "anim2", ActiveWindow: domain.WindowIdentity{WindowID: "safari-1", PID: 42, Integrity: domain.IntegrityMedium, Bounds: domain.Rect{X: 105, Y: 100, Width: 800, Height: 600}}}}, // dX=5 > 1.0 resets streak
			{snap: domain.ObservationSnapshot{ObservationID: "settled", ActiveWindow: domain.WindowIdentity{WindowID: "safari-1", PID: 42, Integrity: domain.IntegrityMedium, Bounds: domain.Rect{X: 106, Y: 100.5, Width: 800.5, Height: 599.5}}}},
		},
	}
	eng, err := NewEngine(Config{
		SessionID:            "s-nav",
		ShareMode:            domain.ShareFollowActive,
		Observer:             obs,
		Proposer:             &v078Proposer{},
		Planner:              stubPlannerFunc{name: "p", fn: func(context.Context, PlanRequest) (PlanDecision, error) { return PlanDecision{Done: true}, nil }},
		InterStepSettleDelay: 80 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	got, err := eng.waitForNavigationSettle(context.Background(), 1, before)
	if err != nil {
		t.Fatalf("waitForNavigationSettle unexpected err: %v", err)
	}
	if got.ObservationID != "settled" || obs.calls() != 5 {
		t.Fatalf("expected settled after 5 polls (transient + desktop + drift + 2 stable), got id=%q calls=%d", got.ObservationID, obs.calls())
	}

	// 2. Privacy/sensitive error MUST immediately fail closed (1 capture only).
	privErr := errors.New("observe: capture blocked sensitive app")
	privObs := &v0711NavObserver{
		steps: []struct {
			snap domain.ObservationSnapshot
			err  error
		}{
			{err: privErr},
			{snap: domain.ObservationSnapshot{ObservationID: "unreachable", ActiveWindow: desktopWin}},
		},
	}
	eng.cfg.Observer = privObs
	if _, err := eng.waitForNavigationSettle(context.Background(), 1, before); !errors.Is(err, privErr) || privObs.calls() != 1 {
		t.Fatalf("privacy error MUST fail closed immediately on call 1, got err=%v calls=%d", err, privObs.calls())
	}
}

func TestV0711CheckpointAndSoftUnchangedRecovery(t *testing.T) {
	// 1. ValidateForResume invariants.
	okCP := CheckpointState{
		TaskID:                 "t1",
		Prompt:                 "go",
		NextSeq:                2,
		SafeToResume:           true,
		ConsecutiveUnchanged:   1,
		SameActionUnchanged:    1,
		LastUnchangedActionKey: "click:12,17::",
		AntiRepeatAdvisory:     "do not repeat",
		Transcript:             []StepTranscript{{Seq: 1, ActionID: "t1-s001", ActionKind: "click", Outcome: outcomeSubmittedNoVisualDelta, Verified: false}},
	}
	if err := okCP.ValidateForResume(); err != nil {
		t.Fatalf("submitted_no_visual_delta with Verified=false must be resumable, got %v", err)
	}
	badForgedCP := okCP
	badForgedCP.Transcript = []StepTranscript{{Seq: 1, ActionID: "t1-s001", ActionKind: "click", Outcome: outcomeSubmittedNoVisualDelta, Verified: true}}
	if !errors.Is(badForgedCP.ValidateForResume(), ErrCheckpointAmbiguousPending) {
		t.Fatal("submitted_no_visual_delta with Verified=true MUST fail closed")
	}
	for _, badKind := range []string{"", "scroll", "drag", "move", "hotkey", "text"} {
		badKindCP := okCP
		badKindCP.Transcript = []StepTranscript{{Seq: 1, ActionID: "t1-s001", ActionKind: badKind, Outcome: outcomeSubmittedNoVisualDelta, Verified: false}}
		if !errors.Is(badKindCP.ValidateForResume(), ErrCheckpointAmbiguousPending) {
			t.Fatalf("submitted_no_visual_delta with ActionKind=%q MUST fail closed", badKind)
		}
	}
	badNoCountCP := okCP
	badNoCountCP.ConsecutiveUnchanged = 0
	if !errors.Is(badNoCountCP.ValidateForResume(), ErrCheckpointAmbiguousPending) {
		t.Fatal("submitted_no_visual_delta tail with ConsecutiveUnchanged=0 MUST fail closed")
	}
	badNoKeyCP := okCP
	badNoKeyCP.LastUnchangedActionKey = "  "
	if !errors.Is(badNoKeyCP.ValidateForResume(), ErrCheckpointAmbiguousPending) {
		t.Fatal("submitted_no_visual_delta tail with empty LastUnchangedActionKey MUST fail closed")
	}
	badNegCP := okCP
	badNegCP.SameActionUnchanged = -1
	if !errors.Is(badNegCP.ValidateForResume(), ErrCheckpointAmbiguousPending) {
		t.Fatal("negative SameActionUnchanged MUST fail closed")
	}
	badSubmittedCP := okCP
	badSubmittedCP.Transcript = []StepTranscript{{Seq: 1, ActionID: "t1-s001", ActionKind: "click", Outcome: "submitted", Verified: false}}
	if !errors.Is(badSubmittedCP.ValidateForResume(), ErrCheckpointAmbiguousPending) {
		t.Fatal("submitted with Verified=false MUST remain rejected fail-closed")
	}

	frameA := makeWave11JPEG(t, 40)
	frameB := makeWave11JPEG(t, 200)
	baseWin := domain.WindowIdentity{WindowID: "w1", PID: 10, ProcessStartUnixNano: 1, Integrity: domain.IntegrityMedium, Bounds: domain.Rect{X: 0, Y: 0, Width: 800, Height: 600}}

	// 2. Single soft-unchanged click grants 1 re-plan turn with anti-repeat advisory and freshest LatestSnapshot, then succeeds!
	var hints []string
	turn := 0
	persist := &v0711StepPersist{}
	engOK, _ := NewEngine(Config{
		SessionID:             "s-soft-ok",
		ShareMode:             domain.ShareFollowActive,
		Observer:              &wave11SeqObserver{snaps: []domain.ObservationSnapshot{{ObservationID: "o1", EncodedJPEG: frameA, ActiveWindow: baseWin}, {ObservationID: "o2", EncodedJPEG: frameA, ActiveWindow: baseWin}, {ObservationID: "o3", EncodedJPEG: frameA, ActiveWindow: baseWin}, {ObservationID: "o4", EncodedJPEG: frameB, ActiveWindow: baseWin}}},
		Proposer:              &outcomeProposer{outcome: domain.OutcomeSubmitted},
		Steps:                 persist,
		InterStepSettleDelay:  -1,
		PostScrollSettleDelay: -1,
		Planner: stubPlannerFunc{name: "p", fn: func(_ context.Context, req PlanRequest) (PlanDecision, error) {
			turn++
			hints = append(hints, req.AdvisoryHint)
			switch turn {
			case 1:
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 300, Y: 400}}}, nil
			case 2:
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 500, Y: 200}}}, nil
			default:
				return PlanDecision{Done: true, Summary: "clicked real button"}, nil
			}
		}},
		PostVerifierEx: func(_ context.Context, _, _ domain.ObservationSnapshot, act domain.Action) PostVerifyResult {
			if act.TargetPoint.X == 300 {
				return PostVerifyResult{OK: false, SoftUnchanged: true, Detail: "no change", LatestSnapshot: &domain.ObservationSnapshot{ObservationID: "polled", EncodedJPEG: frameA, ActiveWindow: baseWin}}
			}
			return PostVerifyResult{OK: true, Detail: "changed", LatestSnapshot: &domain.ObservationSnapshot{ObservationID: "after-real", EncodedJPEG: frameB, ActiveWindow: baseWin}}
		},
	})
	resOK, err := engOK.Run(context.Background(), "t-soft-ok", "click button", 1)
	if err != nil || resOK.Status != RunCompleted || resOK.StepsRun != 2 {
		t.Fatalf("expected soft-unchanged recovery to succeed on turn 2, got res=%+v err=%v", resOK, err)
	}
	if resOK.Transcript[0].Outcome != outcomeSubmittedNoVisualDelta || resOK.Transcript[0].Verified {
		t.Fatalf("expected transcript[0]=submitted_no_visual_delta unverified, got %+v", resOK.Transcript[0])
	}
	if persist.finalized[0].outcome != domain.OutcomeSubmitted || persist.finalized[0].verified {
		t.Fatalf("expected store finalize(OutcomeSubmitted, false), got %+v", persist.finalized[0])
	}
	if len(hints) < 2 || !strings.Contains(hints[1], "300, 400") || !strings.Contains(hints[1], "do NOT click the exact same coordinates again") {
		t.Fatalf("expected anti-repeat advisory on turn 2, got hints=%v", hints)
	}
	if err := resOK.Checkpoint.ValidateForResume(); err != nil {
		t.Fatalf("expected resumable checkpoint, got %v", err)
	}

	// 3. Second consecutive soft-unchanged click immediately pauses with RunPausedUnchangedScreen and valid checkpoint.
	turn = 0
	engPause, _ := NewEngine(Config{
		SessionID:             "s-soft-pause",
		ShareMode:             domain.ShareFollowActive,
		Observer:              &wave11SeqObserver{snaps: []domain.ObservationSnapshot{{ObservationID: "o1", EncodedJPEG: frameA, ActiveWindow: baseWin}}},
		Proposer:              &outcomeProposer{outcome: domain.OutcomeSubmitted},
		InterStepSettleDelay:  -1,
		PostScrollSettleDelay: -1,
		Planner: stubPlannerFunc{name: "p", fn: func(context.Context, PlanRequest) (PlanDecision, error) {
			turn++
			return PlanDecision{Action: &domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 300 + float64(turn*100), Y: 400}}}, nil
		}},
		PostVerifierEx: func(_ context.Context, _, after domain.ObservationSnapshot, _ domain.Action) PostVerifyResult {
			return PostVerifyResult{OK: false, SoftUnchanged: true, Detail: "no change", LatestSnapshot: &after}
		},
	})
	resPause, err := engPause.Run(context.Background(), "t-soft-pause", "click", 1)
	if err != nil || resPause.Status != RunPausedUnchangedScreen || resPause.StepsRun != 2 {
		t.Fatalf("expected RunPausedUnchangedScreen on 2nd soft-unchanged click, got res=%+v err=%v", resPause, err)
	}
	if err := resPause.Checkpoint.ValidateForResume(); err != nil {
		t.Fatalf("paused soft-unchanged checkpoint must remain resumable, got %v", err)
	}

	// 4. Non-click (scroll/drag/move), Irreversible, L3, or multi-action batch MUST NOT take soft-unchanged recovery.
	nonSoftCases := []struct {
		name    string
		actions []domain.Action
	}{
		{"scroll", []domain.Action{{Kind: domain.ActionScroll, DeltaY: -120}}},
		{"drag", []domain.Action{{Kind: domain.ActionDrag, TargetPoint: domain.Point{X: 1, Y: 1}, EndPoint: domain.Point{X: 20, Y: 20}}}},
		{"move", []domain.Action{{Kind: domain.ActionMove, TargetPoint: domain.Point{X: 5, Y: 5}}}},
		{"irreversible_click", []domain.Action{{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 5, Y: 5}, Irreversible: true}}},
		{"l3_click", []domain.Action{{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 5, Y: 5}, BaseRisk: domain.RiskL3HighRisk}}},
		{"multi_action_batch", []domain.Action{{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 5, Y: 5}}, {Kind: domain.ActionPress, Keys: []string{"return"}}}},
	}
	for _, tc := range nonSoftCases {
		t.Run("no_soft_"+tc.name, func(t *testing.T) {
			e, _ := NewEngine(Config{
				SessionID:             "s-nosoft",
				ShareMode:             domain.ShareFollowActive,
				Observer:              &wave11SeqObserver{snaps: []domain.ObservationSnapshot{{ObservationID: "o1", EncodedJPEG: frameA, ActiveWindow: baseWin}}},
				Proposer:              &outcomeProposer{outcome: domain.OutcomeSubmitted},
				InterStepSettleDelay:  -1,
				PostScrollSettleDelay: -1,
				Planner: stubPlannerFunc{name: "p", fn: func(context.Context, PlanRequest) (PlanDecision, error) {
					return PlanDecision{Actions: tc.actions}, nil
				}},
				PostVerifierEx: func(_ context.Context, _, after domain.ObservationSnapshot, _ domain.Action) PostVerifyResult {
					return PostVerifyResult{OK: false, SoftUnchanged: true, Detail: "no change", LatestSnapshot: &after}
				},
			})
			r, _ := e.Run(context.Background(), "t-nosoft", "test", 1)
			if r.Status != RunPausedUnverified {
				t.Fatalf("%s MUST pause unverified instead of soft-unchanged, got status=%s", tc.name, r.Status)
			}
		})
	}
}

func TestV0711FixBSoftUnchangedApprovalGuardAntiRepeatAndResume(t *testing.T) {
	frameA := makeWave11JPEG(t, 40)
	frameB := makeWave11JPEG(t, 200)
	baseWin := domain.WindowIdentity{WindowID: "w1", PID: 10, ProcessStartUnixNano: 1, Integrity: domain.IntegrityMedium, Bounds: domain.Rect{X: 0, Y: 0, Width: 800, Height: 600}}

	// 1. Human-approved click MUST NOT soft-continue unverified (both ApprovalRequired+WaitApproval and ChallengeID).
	for _, tc := range []struct {
		name string
		prop ports.ActionProposer
		wait func(context.Context, string, uint64) (domain.ActionResult, error)
	}{
		{
			name: "approval_required_waited",
			prop: &v078Proposer{onCall: func(_ int, p domain.ActionProposal) (domain.ActionResult, error) {
				return domain.ActionResult{ActionID: p.ActionID, Epoch: p.Epoch, ApprovalRequired: true, ChallengeID: "ch-1"}, nil
			}},
			wait: func(_ context.Context, actionID string, epoch uint64) (domain.ActionResult, error) {
				return domain.ActionResult{ActionID: actionID, Epoch: epoch, Outcome: domain.OutcomeSubmitted}, nil
			},
		},
		{
			name: "challenge_id_present",
			prop: &v078Proposer{onCall: func(_ int, p domain.ActionProposal) (domain.ActionResult, error) {
				return domain.ActionResult{ActionID: p.ActionID, Epoch: p.Epoch, Outcome: domain.OutcomeSubmitted, ChallengeID: "ch-2"}, nil
			}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eng, _ := NewEngine(Config{
				SessionID:             "s-appr-soft",
				ShareMode:             domain.ShareFollowActive,
				Observer:              &wave11SeqObserver{snaps: []domain.ObservationSnapshot{{ObservationID: "o1", EncodedJPEG: frameA, ActiveWindow: baseWin}}},
				Proposer:              tc.prop,
				WaitApproval:          tc.wait,
				InterStepSettleDelay:  -1,
				PostScrollSettleDelay: -1,
				Planner: stubPlannerFunc{name: "p", fn: func(context.Context, PlanRequest) (PlanDecision, error) {
					return PlanDecision{Action: &domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 120, Y: 120}}}, nil
				}},
				PostVerifierEx: func(_ context.Context, _, after domain.ObservationSnapshot, _ domain.Action) PostVerifyResult {
					return PostVerifyResult{OK: false, SoftUnchanged: true, Detail: "no change", LatestSnapshot: &after}
				},
			})
			res, err := eng.Run(context.Background(), "t-appr", "click gated button", 1)
			if err != nil || res.Status != RunPausedUnverified || !res.Checkpoint.HasAmbiguousPending || res.Checkpoint.SafeToResume {
				t.Fatalf("approved click MUST pause unverified instead of soft-unchanged, got res=%+v err=%v", res, err)
			}
		})
	}

	// 2. Pre-dispatch hard anti-repeat block: triggers 1 zero-screenshot repair retry; succeeds when planner picks new target.
	var seenReqs []PlanRequest
	propRetryOK := &v078Proposer{onCall: func(_ int, p domain.ActionProposal) (domain.ActionResult, error) {
		return domain.ActionResult{ActionID: p.ActionID, Epoch: p.Epoch, Outcome: domain.OutcomeSubmitted}, nil
	}}
	persistRetryOK := &v0711StepPersist{}
	call := 0
	engRetryOK, _ := NewEngine(Config{
		SessionID:             "s-ar-ok",
		ShareMode:             domain.ShareFollowActive,
		Observer:              &wave11SeqObserver{snaps: []domain.ObservationSnapshot{{ObservationID: "o1", EncodedJPEG: frameA, ActiveWindow: baseWin}}},
		Proposer:              propRetryOK,
		Steps:                 persistRetryOK,
		InterStepSettleDelay:  -1,
		PostScrollSettleDelay: -1,
		Planner: stubPlannerFunc{name: "p", fn: func(_ context.Context, req PlanRequest) (PlanDecision, error) {
			seenReqs = append(seenReqs, req)
			call++
			switch call {
			case 1:
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 300, Y: 400}}}, nil
			case 2:
				// Repeat exact same coordinate -> MUST be hard-intercepted BEFORE RecordPendingStep / Propose.
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 300, Y: 400}}}, nil
			case 3:
				// Inline zero-screenshot repair retry picks a different target.
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 520, Y: 220}}}, nil
			default:
				return PlanDecision{Done: true, Summary: "recovered"}, nil
			}
		}},
		PostVerifierEx: func(_ context.Context, _, _ domain.ObservationSnapshot, act domain.Action) PostVerifyResult {
			if act.TargetPoint.X == 300 {
				return PostVerifyResult{OK: false, SoftUnchanged: true, Detail: "no change", LatestSnapshot: &domain.ObservationSnapshot{ObservationID: "p1", EncodedJPEG: frameA, ActiveWindow: baseWin}}
			}
			return PostVerifyResult{OK: true, Detail: "changed", LatestSnapshot: &domain.ObservationSnapshot{ObservationID: "p2", EncodedJPEG: frameB, ActiveWindow: baseWin}}
		},
	})
	resRetryOK, err := engRetryOK.Run(context.Background(), "t-ar-ok", "click button", 1)
	if err != nil || resRetryOK.Status != RunCompleted || resRetryOK.StepsRun != 2 {
		t.Fatalf("expected inline anti-repeat retry recovery, got res=%+v err=%v", resRetryOK, err)
	}
	if len(persistRetryOK.pending) != 2 || len(propRetryOK.actions) != 2 {
		t.Fatalf("blocked repeat click MUST NOT hit RecordPendingStep or Propose: pending=%d actions=%+v", len(persistRetryOK.pending), propRetryOK.actions)
	}
	if len(seenReqs) < 3 || !seenReqs[2].OmitScreenshot || len(seenReqs[2].Observation.EncodedJPEG) != 0 ||
		!strings.Contains(seenReqs[2].AdvisoryHint, "Coordinate (300,400) is blocked because the previous click there produced no UI change") {
		t.Fatalf("anti-repeat retry must be zero-screenshot with explicit blocked-coord hint, got req=%+v", seenReqs[2])
	}

	// 3. If retry STILL targets lastUnchangedActionKey (even slightly shifted within 24px bucket), pause immediately WITHOUT dispatching a 2nd click.
	propPause := &v078Proposer{onCall: func(_ int, p domain.ActionProposal) (domain.ActionResult, error) {
		return domain.ActionResult{ActionID: p.ActionID, Epoch: p.Epoch, Outcome: domain.OutcomeSubmitted}, nil
	}}
	persistPause := &v0711StepPersist{}
	call = 0
	engPause, _ := NewEngine(Config{
		SessionID:             "s-ar-pause",
		ShareMode:             domain.ShareFollowActive,
		Observer:              &wave11SeqObserver{snaps: []domain.ObservationSnapshot{{ObservationID: "o1", EncodedJPEG: frameA, ActiveWindow: baseWin}}},
		Proposer:              propPause,
		Steps:                 persistPause,
		InterStepSettleDelay:  -1,
		PostScrollSettleDelay: -1,
		Planner: stubPlannerFunc{name: "p", fn: func(context.Context, PlanRequest) (PlanDecision, error) {
			call++
			if call == 1 {
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 300, Y: 400}}}, nil
			}
			// Both turn 2 and inline retry target the same 24px bucket.
			return PlanDecision{Action: &domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 301, Y: 399}}}, nil
		}},
		PostVerifierEx: func(_ context.Context, _, after domain.ObservationSnapshot, _ domain.Action) PostVerifyResult {
			return PostVerifyResult{OK: false, SoftUnchanged: true, Detail: "no change", LatestSnapshot: &after}
		},
	})
	resPause, err := engPause.Run(context.Background(), "t-ar-pause", "click button", 1)
	if err != nil || resPause.Status != RunPausedUnchangedScreen || resPause.StepsRun != 1 {
		t.Fatalf("expected immediate RunPausedUnchangedScreen with 1 step run, got res=%+v err=%v", resPause, err)
	}
	if len(propPause.actions) != 1 || len(persistPause.pending) != 1 || call != 3 {
		t.Fatalf("expected 1 OS click and 1 inline retry (3 planner calls), got actions=%d pending=%d calls=%d", len(propPause.actions), len(persistPause.pending), call)
	}

	// 4. Checkpoint persists anti-repeat state across JSON round-trip & resume still hard-blocks repeated click.
	if resPause.Checkpoint.ConsecutiveUnchanged < 1 || resPause.Checkpoint.SameActionUnchanged < 1 ||
		resPause.Checkpoint.LastUnchangedActionKey == "" || resPause.Checkpoint.AntiRepeatAdvisory == "" {
		t.Fatalf("checkpoint missing anti-repeat state: %+v", resPause.Checkpoint)
	}
	rawCP, err := json.Marshal(resPause.Checkpoint)
	if err != nil {
		t.Fatalf("marshal checkpoint: %v", err)
	}
	var roundTripped CheckpointState
	if err := json.Unmarshal(rawCP, &roundTripped); err != nil {
		t.Fatalf("unmarshal checkpoint: %v", err)
	}
	if err := roundTripped.ValidateForResume(); err != nil {
		t.Fatalf("round-tripped checkpoint ValidateForResume: %v", err)
	}
	propResume := &v078Proposer{}
	persistResume := &v0711StepPersist{}
	var resumeReqs []PlanRequest
	engResume, _ := NewEngine(Config{
		SessionID:             "s-ar-resume",
		ShareMode:             domain.ShareFollowActive,
		Observer:              &wave11SeqObserver{snaps: []domain.ObservationSnapshot{{ObservationID: "o2", EncodedJPEG: frameA, ActiveWindow: baseWin}}},
		Proposer:              propResume,
		Steps:                 persistResume,
		InterStepSettleDelay:  -1,
		PostScrollSettleDelay: -1,
		Planner: stubPlannerFunc{name: "p", fn: func(_ context.Context, req PlanRequest) (PlanDecision, error) {
			resumeReqs = append(resumeReqs, req)
			return PlanDecision{Action: &domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 300, Y: 400}}}, nil
		}},
	})
	resResume, err := engResume.ResumeFromCheckpoint(context.Background(), roundTripped, 2)
	if err != nil || resResume.Status != RunPausedUnchangedScreen || len(propResume.actions) != 0 || len(persistResume.pending) != 0 {
		t.Fatalf("resumed engine MUST hard-block repeated click with 0 OS actions, got res=%+v actions=%d pending=%d err=%v", resResume, len(propResume.actions), len(persistResume.pending), err)
	}
	if len(resumeReqs) != 2 || !strings.Contains(resumeReqs[0].AdvisoryHint, "300, 400") || !resumeReqs[1].OmitScreenshot {
		t.Fatalf("expected restored advisory on resume call 0 and zero-screenshot retry on call 1, got reqs=%+v", resumeReqs)
	}
}

func TestV0711FixBWireCoordsScrollElementIDAndAnthropicWrap(t *testing.T) {
	// 1. Wire-decoded pointer/drag/scroll coordinate presence checks.
	badJSON := []string{
		`{"action":{"kind":"move"}}`,
		`{"action":{"kind":"move","x":10}}`,
		`{"action":{"kind":"click"}}`,
		`{"action":{"kind":"click","y":20}}`,
		`{"action":{"kind":"click","x":null,"y":20}}`,
		`{"action":{"kind":"click","element_id":0}}`,
		`{"action":{"kind":"click","element_id":-1,"x":10}}`,
		`{"action":{"kind":"double_click","x":10}}`,
		`{"action":{"kind":"right_click","y":10}}`,
		`{"action":{"kind":"drag","end_x":50,"end_y":60}}`,
		`{"action":{"kind":"drag","x":10,"y":20}}`,
		`{"action":{"kind":"drag","x":10,"y":20,"to_x":50}}`,
		`{"action":{"kind":"drag","element_id":1}}`,
		`{"action":{"kind":"scroll","delta_y":-120}}`,
		`{"action":{"kind":"scroll","x":10,"delta_y":-120}}`,
		`{"action":{"kind":"scroll","x":10,"y":20}}`,
		`{"action":{"kind":"scroll","x":10,"y":20,"delta_x":0,"delta_y":0}}`,
		`{"action":{"kind":"scroll","element_id":3}}`,
		`{"action":{"kind":"scroll","element_id":3,"delta_x":0,"delta_y":0}}`,
		`{"action":{"kind":"click","x":"bad","y":10}}`,
	}
	for _, raw := range badJSON {
		if _, err := ParsePlanJSON(raw); !IsRecoverableSchemaError(err) {
			t.Fatalf("ParsePlanJSON(%s) expected *SchemaValidationError, got %v", raw, err)
		}
	}

	// Explicit 0,0, element_id, and to_x/to_y aliases are allowed.
	okJSON := []struct {
		raw  string
		kind domain.ActionKind
		pt   domain.Point
		end  domain.Point
	}{
		{`{"action":{"kind":"click","x":0,"y":0}}`, domain.ActionClick, domain.Point{X: 0, Y: 0}, domain.Point{}},
		{`{"action":{"kind":"click","element_id":1}}`, domain.ActionClick, domain.Point{}, domain.Point{}},
		{`{"action":{"kind":"drag","x":10,"y":20,"to_x":100,"to_y":200}}`, domain.ActionDrag, domain.Point{X: 10, Y: 20}, domain.Point{X: 100, Y: 200}},
		{`{"action":{"kind":"drag","x":0,"y":0,"end_x":0,"end_y":0}}`, domain.ActionDrag, domain.Point{X: 0, Y: 0}, domain.Point{X: 0, Y: 0}},
		{`{"action":{"kind":"scroll","x":0,"y":0,"delta_y":-120}}`, domain.ActionScroll, domain.Point{X: 0, Y: 0}, domain.Point{}},
		{`{"action":{"kind":"scroll","element_id":3,"delta_y":-360}}`, domain.ActionScroll, domain.Point{}, domain.Point{}},
	}
	for _, tc := range okJSON {
		dec, err := ParsePlanJSON(tc.raw)
		if err != nil || dec.Action == nil || dec.Action.Kind != tc.kind || dec.Action.TargetPoint != tc.pt || dec.Action.EndPoint != tc.end {
			t.Fatalf("ParsePlanJSON(%s) got dec=%+v err=%v", tc.raw, dec, err)
		}
	}

	// 2. Engine resolves element_id center coordinates for ActionScroll.
	baseWin := domain.WindowIdentity{WindowID: "w1", PID: 100, Integrity: domain.IntegrityMedium, Bounds: domain.Rect{X: 0, Y: 0, Width: 1000, Height: 800}}
	scrollProp := &v078Proposer{}
	turn := 0
	engScroll, _ := NewEngine(Config{
		SessionID:             "s-scroll-el",
		ShareMode:             domain.ShareFollowActive,
		Observer:              &wave11SeqObserver{snaps: []domain.ObservationSnapshot{{ObservationID: "o1", ActiveWindow: baseWin}}},
		Proposer:              scrollProp,
		InterStepSettleDelay:  -1,
		PostScrollSettleDelay: -1,
		AXSnapshotFn: func(context.Context, int) ([]grounding.Element, bool) {
			return []grounding.Element{
				{ID: "e1", Role: "AXButton", Name: "One", Bounds: domain.Rect{X: 10, Y: 10, Width: 20, Height: 20}, Enabled: true, Focused: true},
				{ID: "e2", Role: "AXButton", Name: "Two", Bounds: domain.Rect{X: 50, Y: 10, Width: 20, Height: 20}, Enabled: true},
				{ID: "e3", Role: "AXGroup", Name: "Feed", Bounds: domain.Rect{X: 100, Y: 200, Width: 400, Height: 300}, Enabled: true},
			}, false
		},
		Planner: stubPlannerFunc{name: "p", fn: func(context.Context, PlanRequest) (PlanDecision, error) {
			turn++
			if turn == 1 {
				return ParsePlanJSON(`{"action":{"kind":"scroll","element_id":3,"delta_y":-360}}`)
			}
			return PlanDecision{Done: true, Summary: "scrolled"}, nil
		}},
	})
	sRes, sErr := engScroll.Run(context.Background(), "t-scroll-el", "scroll feed", 1)
	if sErr != nil || sRes.Status != RunCompleted || len(scrollProp.actions) != 1 ||
		scrollProp.actions[0].TargetPoint != (domain.Point{X: 300, Y: 350}) || scrollProp.actions[0].DeltaY != -360 {
		t.Fatalf("expected scroll resolved to element #3 center (300,350), got res=%+v actions=%+v err=%v", sRes, scrollProp.actions, sErr)
	}

	// 3. AnthropicCompatPlanner wraps inspect_region, finish_task, and desktop_action decode errors in *SchemaValidationError.
	for _, body := range []string{
		`{"content":[{"type":"tool_use","name":"inspect_region","input":{"x":"oops"}}]}`,
		`{"content":[{"type":"tool_use","name":"finish_task","input":{"summary":123}}]}`,
		`{"content":[{"type":"tool_use","name":"desktop_action","input":{"kind":"click"}}]}`,
	} {
		antCli := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		})}
		ap, err := NewAnthropicCompatPlanner(AnthropicCompatConfig{Endpoint: "http://127.0.0.1:49209/v1/messages", Model: "m", HTTPClient: antCli})
		if err != nil {
			t.Fatalf("NewAnthropicCompatPlanner: %v", err)
		}
		_, pErr := ap.Plan(context.Background(), PlanRequest{TaskID: "t1", Prompt: "go"})
		ap.Close()
		if !IsRecoverableSchemaError(pErr) {
			t.Fatalf("body=%s expected recoverable *SchemaValidationError, got %v", body, pErr)
		}
	}
}

func TestV0711FixBWaitForNavigationSettleDeadlineDesktopAndTransient(t *testing.T) {
	desktopWin := domain.WindowIdentity{WindowID: "desktop", PID: 0, Integrity: domain.IntegrityMedium}
	realApp := domain.WindowIdentity{WindowID: "app-1", PID: 100, Integrity: domain.IntegrityMedium, Bounds: domain.Rect{X: 0, Y: 0, Width: 800, Height: 600}}
	realOther := domain.WindowIdentity{WindowID: "app-2", PID: 200, Integrity: domain.IntegrityMedium, Bounds: domain.Rect{X: 10, Y: 10, Width: 800, Height: 600}}
	obsChangedErr := errors.New("observe: target or display topology changed during capture (retry required)")

	makeEng := func(obs ports.Observer) *Engine {
		e, err := NewEngine(Config{
			SessionID:            "s-nav-fixb",
			ShareMode:            domain.ShareFollowActive,
			Observer:             obs,
			Proposer:             &v078Proposer{},
			Planner:              stubPlannerFunc{name: "p", fn: func(context.Context, PlanRequest) (PlanDecision, error) { return PlanDecision{Done: true}, nil }},
			InterStepSettleDelay: 80 * time.Millisecond,
		})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		return e
	}

	// 1. Trailing transient ErrObservationChanged after earlier real sample MUST return error (not stale frame).
	obsTrailing := &v0711NavObserver{
		steps: []struct {
			snap domain.ObservationSnapshot
			err  error
		}{
			{snap: domain.ObservationSnapshot{ObservationID: "real1", ActiveWindow: realOther}},
			{err: obsChangedErr},
			{snap: domain.ObservationSnapshot{ObservationID: "desk", ActiveWindow: desktopWin}}, // must NOT clear trailingTransientErr
			{err: obsChangedErr},
		},
	}
	if _, err := makeEng(obsTrailing).waitForNavigationSettleWithLimits(context.Background(), 1, domain.ObservationSnapshot{ObservationID: "before", ActiveWindow: realApp}, 10*time.Millisecond, 70*time.Millisecond); err == nil || !strings.Contains(err.Error(), "changed during capture") {
		t.Fatalf("expected trailing transient ErrObservationChanged, got %v", err)
	}

	// 2. Real foreground window -> only "desktop" samples MUST fail closed with explicit error.
	obsDesk := &v0711NavObserver{
		steps: []struct {
			snap domain.ObservationSnapshot
			err  error
		}{
			{snap: domain.ObservationSnapshot{ObservationID: "desk", ActiveWindow: desktopWin}},
		},
	}
	if _, err := makeEng(obsDesk).waitForNavigationSettleWithLimits(context.Background(), 1, domain.ObservationSnapshot{ObservationID: "before", ActiveWindow: realApp}, 10*time.Millisecond, 50*time.Millisecond); err == nil || !strings.Contains(err.Error(), "disappeared to desktop") {
		t.Fatalf("expected disappeared-to-desktop error, got %v", err)
	}

	// 3. Desktop -> only "desktop" samples returns before (desktop -> desktop, zero false window change).
	beforeDesk := domain.ObservationSnapshot{ObservationID: "before-desk", ActiveWindow: desktopWin}
	gotDesk, err := makeEng(obsDesk).waitForNavigationSettleWithLimits(context.Background(), 1, beforeDesk, 10*time.Millisecond, 50*time.Millisecond)
	if err != nil || gotDesk.ObservationID != "before-desk" {
		t.Fatalf("expected before-desk preserved, got snap=%+v err=%v", gotDesk, err)
	}

	// 4. Slow capture near deadline is bounded by pollCtx remaining time.
	var sawDeadline bool
	slowObs := &slowNavObserver{fn: func(ctx context.Context) (domain.ObservationSnapshot, error) {
		if _, ok := ctx.Deadline(); ok {
			sawDeadline = true
		}
		<-ctx.Done()
		return domain.ObservationSnapshot{}, ctx.Err()
	}}
	start := time.Now()
	gotSlow, slowErr := makeEng(slowObs).waitForNavigationSettleWithLimits(context.Background(), 1, beforeDesk, 10*time.Millisecond, 80*time.Millisecond)
	if slowErr != nil || gotSlow.ObservationID != "before-desk" || !sawDeadline || time.Since(start) > 400*time.Millisecond {
		t.Fatalf("expected bounded slow capture returning before-desk, sawDeadline=%v elapsed=%v snap=%+v err=%v", sawDeadline, time.Since(start), gotSlow, slowErr)
	}
}

type slowNavObserver struct {
	fn func(context.Context) (domain.ObservationSnapshot, error)
}

func (o *slowNavObserver) Displays(context.Context) ([]domain.DisplayInfo, error) { return nil, nil }
func (o *slowNavObserver) ActiveWindow(context.Context, int) (domain.WindowIdentity, error) {
	return domain.WindowIdentity{}, nil
}
func (o *slowNavObserver) Capture(ctx context.Context, _ ports.CaptureRequest) (domain.ObservationSnapshot, error) {
	return o.fn(ctx)
}

func TestV0711NavigationSettleTrailingSCShareableContentTimeoutReturnsLastReal(t *testing.T) {
	var calls int
	obs := &slowNavObserver{
		fn: func(ctx context.Context) (domain.ObservationSnapshot, error) {
			calls++
			if calls == 1 {
				return domain.ObservationSnapshot{
					ObservationID: "obs-safari-1",
					SessionID:     "sess-nav",
					Epoch:         1,
					ActiveWindow: domain.WindowIdentity{
						WindowID:             "200",
						PID:                  900,
						ProcessStartUnixNano: 12345,
						AppID:                "Safari",
						Title:                "Home",
						Bounds:               domain.Rect{X: 40, Y: 30, Width: 1100, Height: 720},
						Integrity:            domain.IntegrityMedium,
					},
				}, nil
			}
			<-ctx.Done()
			// Simulate pre-fix / external string-formatted ScreenCaptureKit timeout error when pollCtx expires.
			return domain.ObservationSnapshot{}, errors.New("observe: screen capture timed out: SCShareableContent: context deadline exceeded")
		},
	}
	eng, err := NewEngine(Config{
		SessionID:            "sess-nav",
		ShareMode:            domain.ShareFollowActive,
		Observer:             obs,
		Proposer:             &v078Proposer{},
		Planner:              stubPlannerFunc{name: "p", fn: func(context.Context, PlanRequest) (PlanDecision, error) { return PlanDecision{Done: true}, nil }},
		InterStepSettleDelay: 80 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	before := domain.ObservationSnapshot{
		ObservationID: "obs-desktop",
		SessionID:     "sess-nav",
		Epoch:         1,
		ActiveWindow: domain.WindowIdentity{
			WindowID:  "desktop",
			PID:       0,
			Integrity: domain.IntegrityMedium,
		},
	}
	got, err := eng.waitForNavigationSettleWithLimits(context.Background(), 1, before, 20*time.Millisecond, 110*time.Millisecond)
	if err != nil {
		t.Fatalf("expected trailing pollCtx timeout to return lastReal cleanly, got err=%v", err)
	}
	if got.ActiveWindow.WindowID != "200" || got.ActiveWindow.AppID != "Safari" {
		t.Fatalf("expected settled Safari snapshot, got %+v", got.ActiveWindow)
	}
}
