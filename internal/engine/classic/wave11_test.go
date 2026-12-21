package classic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/telemetry"
)

type stubPlannerFunc struct {
	name string
	fn   func(ctx context.Context, req PlanRequest) (PlanDecision, error)
}

func (s stubPlannerFunc) Name() string { return s.name }
func (s stubPlannerFunc) Plan(ctx context.Context, r PlanRequest) (PlanDecision, error) {
	return s.fn(ctx, r)
}

type timeoutNetErr struct{}

func (timeoutNetErr) Error() string   { return "i/o timeout" }
func (timeoutNetErr) Timeout() bool   { return true }
func (timeoutNetErr) Temporary() bool { return true }

func TestCooldownRegistryExponentialBackoffAndReset(t *testing.T) {
	now := time.Now()
	reg := NewCooldownRegistry(30*time.Second, func() time.Time { return now })
	key := PlannerTargetKey{Endpoint: "HTTPS://API.OpenAI.com/v1/chat/completions/", Model: "gpt-4o"}

	want := []time.Duration{
		30 * time.Second,
		60 * time.Second,
		120 * time.Second,
		240 * time.Second,
		5 * time.Minute,
		5 * time.Minute,
	}
	for i, w := range want {
		got := reg.RecordFailure(key)
		if got != w {
			t.Fatalf("failure #%d cooldown = %v, want %v", i+1, got, w)
		}
		if cooling, rem := reg.InCooldown(PlannerTargetKey{Endpoint: "https://api.openai.com/v1/chat/completions", Model: "gpt-4o"}); !cooling || rem != w {
			t.Fatalf("normalized key InCooldown = (%v, %v), want (true, %v)", cooling, rem, w)
		}
	}

	now = now.Add(5 * time.Minute)
	if cooling, _ := reg.InCooldown(key); cooling {
		t.Fatal("expected cooldown expired after 5m")
	}

	// Success resets exponential streak back to base 30s.
	reg.RecordSuccess(key)
	if got := reg.RecordFailure(key); got != 30*time.Second {
		t.Fatalf("post-success failure cooldown = %v, want 30s", got)
	}
}

func TestCooldownRouterTransientOnlyNoAuthFallback(t *testing.T) {
	for _, code := range []int{429, 502, 503, 504, 529} {
		if !IsTransientPlannerError(&PlannerHTTPError{Provider: "openai", StatusCode: code}) {
			t.Errorf("HTTP %d must be classified transient", code)
		}
	}
	if !IsTransientPlannerError(timeoutNetErr{}) || !IsTransientPlannerError(context.DeadlineExceeded) {
		t.Fatal("timeout / DeadlineExceeded must be transient")
	}
	for _, code := range []int{400, 401, 403, 404, 422} {
		if IsTransientPlannerError(&PlannerHTTPError{Provider: "openai", StatusCode: code}) {
			t.Errorf("HTTP %d MUST NOT be classified transient", code)
		}
	}

	now := time.Now()
	var primCalls, fbCalls atomic.Int32
	var primErr error = &PlannerHTTPError{Provider: "openai", StatusCode: 429}
	router, err := NewCooldownRouter(CooldownRouterConfig{
		Primary: PlannerRoute{
			Key: PlannerTargetKey{Endpoint: "https://api.openai.com/v1/chat/completions", Model: "gpt-4o"},
			Planner: stubPlannerFunc{name: "primary", fn: func(context.Context, PlanRequest) (PlanDecision, error) {
				primCalls.Add(1)
				return PlanDecision{}, primErr
			}},
		},
		Fallbacks: []PlannerRoute{
			{
				Key: PlannerTargetKey{Endpoint: "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions", Model: "gemini-2.5-flash"},
				Planner: stubPlannerFunc{name: "fallback", fn: func(context.Context, PlanRequest) (PlanDecision, error) {
					fbCalls.Add(1)
					return PlanDecision{Done: true, Summary: "fallback-ok"}, nil
				}},
			},
		},
		Cooldown: 30 * time.Second,
		Now:      func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewCooldownRouter: %v", err)
	}

	// 1. Transient 429 falls back cleanly and puts primary in 30s cooldown.
	dec, err := router.Plan(context.Background(), PlanRequest{TaskID: "t1", Prompt: "go"})
	if err != nil || !dec.Done || dec.Summary != "fallback-ok" || primCalls.Load() != 1 || fbCalls.Load() != 1 {
		t.Fatalf("429 fallback unexpected: dec=%+v err=%v prim=%d fb=%d", dec, err, primCalls.Load(), fbCalls.Load())
	}

	// 2. While primary is in cooldown, router skips primary immediately.
	_, err = router.Plan(context.Background(), PlanRequest{TaskID: "t1", Prompt: "go"})
	if err != nil || primCalls.Load() != 1 || fbCalls.Load() != 2 {
		t.Fatalf("expected primary skipped during cooldown, prim=%d fb=%d err=%v", primCalls.Load(), fbCalls.Load(), err)
	}

	// 3. After cooldown expires, HTTP 401 auth error MUST NOT fall back!
	now = now.Add(31 * time.Second)
	primErr = &PlannerHTTPError{Provider: "openai", StatusCode: 401}
	_, err = router.Plan(context.Background(), PlanRequest{TaskID: "t1", Prompt: "go"})
	if err == nil || primCalls.Load() != 2 || fbCalls.Load() != 2 {
		t.Fatalf("401 MUST NOT trigger fallback: prim=%d fb=%d err=%v", primCalls.Load(), fbCalls.Load(), err)
	}

	// 4. All targets in cooldown fails cleanly.
	now = now.Add(31 * time.Second)
	primErr = &PlannerHTTPError{Provider: "openai", StatusCode: 503}
	allCoolReg := NewCooldownRegistry(30*time.Second, func() time.Time { return now })
	allCoolReg.RecordFailure(PlannerTargetKey{Endpoint: "https://a.example/v1", Model: "m1"})
	allCoolRouter, _ := NewCooldownRouter(CooldownRouterConfig{
		Primary: PlannerRoute{
			Key: PlannerTargetKey{Endpoint: "https://a.example/v1", Model: "m1"},
			Planner: stubPlannerFunc{name: "p", fn: func(context.Context, PlanRequest) (PlanDecision, error) {
				return PlanDecision{}, errors.New("should skip")
			}},
		},
		Registry: allCoolReg,
		Now:      func() time.Time { return now },
	})
	if _, err := allCoolRouter.Plan(context.Background(), PlanRequest{}); err == nil || !strings.Contains(err.Error(), "cooldown") {
		t.Fatalf("expected all-in-cooldown error, got %v", err)
	}
}

func TestServiceTierCompatibilityCacheAndUsageTracking(t *testing.T) {
	// Use unique synthetic endpoint per test to keep global incompatibility cache isolated.
	const chatEP = "http://127.0.0.1:49111/v1/chat/completions"
	var chatCalls atomic.Int32
	var seenTiers []string
	chatCli := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		tier, _ := body["service_tier"].(string)
		seenTiers = append(seenTiers, tier)
		n := chatCalls.Add(1)
		if n == 1 {
			return &http.Response{
				StatusCode: http.StatusBadRequest,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"Unknown parameter: service_tier"}}`)),
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"{\"done\":true,\"summary\":\"ok\"}"}}],"usage":{"prompt_tokens":1200,"completion_tokens":300,"prompt_tokens_details":{"cached_tokens":200}}}`)),
		}, nil
	})}

	tracker := telemetry.NewCostTracker()
	p, err := NewOpenAICompatPlanner(OpenAICompatConfig{
		Endpoint:    chatEP,
		Model:       "gpt-5-mini-st-test",
		APIKey:      "sk-test",
		ServiceTier: "priority",
		CostTracker: tracker,
		HTTPClient:  chatCli,
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatPlanner: %v", err)
	}
	defer p.Close()

	// 1st Plan sends priority -> gets 400 referencing service_tier -> strips & retries once.
	if _, err := p.Plan(context.Background(), PlanRequest{TaskID: "st-1", Prompt: "go", Observation: testSafeObsV079()}); err != nil {
		t.Fatalf("Plan #1 failed: %v", err)
	}
	// 2nd Plan skips service_tier immediately due to cached incompatibility.
	if _, err := p.Plan(context.Background(), PlanRequest{TaskID: "st-1", Prompt: "go", Observation: testSafeObsV079()}); err != nil {
		t.Fatalf("Plan #2 failed: %v", err)
	}
	if len(seenTiers) != 3 || seenTiers[0] != "priority" || seenTiers[1] != "" || seenTiers[2] != "" {
		t.Fatalf("unexpected service_tier retry/cache sequence: %v", seenTiers)
	}
	// Loopback endpoint must record tokens as unpriced "local" (never fabricate cloud dollar cost).
	snap := tracker.Snapshot()
	if snap.InputTokens != 2400 || snap.OutputTokens != 600 || snap.CachedInputTokens != 400 || snap.UnpricedRequests != 2 || snap.HasKnownCost() {
		t.Fatalf("loopback usage snapshot unexpected: %+v", snap)
	}

	// OpenAI Responses planner sends service_tier, retries on 422, caches incompatibility, and records cloud usage.
	const respEP = "https://st-resp-test.example.invalid/v1/responses"
	var respTiers []string
	var respCalls atomic.Int32
	respCli := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		tier, _ := body["service_tier"].(string)
		respTiers = append(respTiers, tier)
		if respCalls.Add(1) == 1 {
			return &http.Response{
				StatusCode: http.StatusUnprocessableEntity,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"unsupported field service_tier"}}`)),
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"{\"done\":true,\"summary\":\"ok\"}"}]}],"usage":{"input_tokens":1000,"output_tokens":500,"input_tokens_details":{"cached_tokens":100}}}`)),
		}, nil
	})}
	cloudTracker := telemetry.NewCostTracker()
	rp, err := NewOpenAIResponsesPlanner(OpenAICompatConfig{
		Endpoint:    respEP,
		Model:       "gpt-5-mini",
		APIKey:      "sk-test",
		ServiceTier: "priority",
		CostTracker: cloudTracker,
		HTTPClient:  respCli,
	})
	if err != nil {
		t.Fatalf("NewOpenAIResponsesPlanner: %v", err)
	}
	defer rp.Close()
	if _, err := rp.Plan(context.Background(), PlanRequest{TaskID: "r1", Prompt: "go", Observation: testSafeObsV079()}); err != nil {
		t.Fatalf("Responses Plan #1 failed: %v", err)
	}
	if _, err := rp.Plan(context.Background(), PlanRequest{TaskID: "r1", Prompt: "go", Observation: testSafeObsV079()}); err != nil {
		t.Fatalf("Responses Plan #2 failed: %v", err)
	}
	if len(respTiers) != 3 || respTiers[0] != "priority" || respTiers[1] != "" || respTiers[2] != "" {
		t.Fatalf("responses service_tier sequence unexpected: %v", respTiers)
	}
	cs := cloudTracker.Snapshot()
	if cs.InputTokens != 2000 || cs.OutputTokens != 1000 || cs.CachedInputTokens != 200 || cs.PricedRequests != 2 || !cs.HasKnownCost() {
		t.Fatalf("responses usage snapshot unexpected: %+v", cs)
	}

	// Anthropic Messages normalizes input_tokens + cache_read_input_tokens + cache_creation_input_tokens into total InputTokens.
	antTracker := telemetry.NewCostTracker()
	antCli := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"content":[{"type":"tool_use","name":"finish_task","input":{"summary":"done"}}],"usage":{"input_tokens":800,"output_tokens":200,"cache_read_input_tokens":400,"cache_creation_input_tokens":300}}`)),
		}, nil
	})}
	ap, err := NewAnthropicCompatPlanner(AnthropicCompatConfig{
		Endpoint:    "https://api.anthropic.com/v1/messages",
		Model:       "claude-sonnet-4-5",
		APIKey:      "sk-ant-test",
		CostTracker: antTracker,
		HTTPClient:  antCli,
	})
	if err != nil {
		t.Fatalf("NewAnthropicCompatPlanner: %v", err)
	}
	defer ap.Close()
	if _, err := ap.Plan(context.Background(), PlanRequest{TaskID: "a1", Prompt: "go", Observation: testSafeObsV079()}); err != nil {
		t.Fatalf("Anthropic Plan failed: %v", err)
	}
	as := antTracker.Snapshot()
	if as.InputTokens != 1500 || as.CachedInputTokens != 400 || as.OutputTokens != 200 || as.PricedRequests != 1 {
		t.Fatalf("anthropic usage snapshot unexpected: %+v", as)
	}
}

func makeWave11JPEG(t *testing.T, shade uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 128, 128))
	c := color.RGBA{R: shade, G: shade, B: shade, A: 255}
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

type wave11SeqObserver struct {
	mu    sync.Mutex
	snaps []domain.ObservationSnapshot
	idx   int
}

func (o *wave11SeqObserver) Displays(context.Context) ([]domain.DisplayInfo, error) { return nil, nil }
func (o *wave11SeqObserver) ActiveWindow(context.Context, int) (domain.WindowIdentity, error) {
	return domain.WindowIdentity{}, nil
}
func (o *wave11SeqObserver) Capture(context.Context, ports.CaptureRequest) (domain.ObservationSnapshot, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.snaps) == 0 {
		return domain.ObservationSnapshot{}, errors.New("no snaps")
	}
	if o.idx >= len(o.snaps) {
		return o.snaps[len(o.snaps)-1], nil
	}
	s := o.snaps[o.idx]
	o.idx++
	return s, nil
}
func (o *wave11SeqObserver) calls() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.idx
}

type wave11StubProposer struct {
	fn func(ctx context.Context, p domain.ActionProposal) (domain.ActionResult, error)
}

func (s wave11StubProposer) Propose(ctx context.Context, p domain.ActionProposal) (domain.ActionResult, error) {
	return s.fn(ctx, p)
}

func TestEnginePostScrollSettleGuardRejectsCachedFrameAndCapsAt120ms(t *testing.T) {
	t0 := time.Now()
	baseWin := domain.WindowIdentity{WindowID: "w1", PID: 10, ProcessStartUnixNano: 1, Integrity: domain.IntegrityMedium}
	frameA := makeWave11JPEG(t, 40)
	frameB := makeWave11JPEG(t, 200)
	obs := &wave11SeqObserver{
		snaps: []domain.ObservationSnapshot{
			{ObservationID: "f0", EncodedJPEG: frameA, CapturedAt: t0, ActiveWindow: baseWin},
			// Identical bytes + same timestamp (cached duplicate) -> MUST NOT early-exit!
			{ObservationID: "f1-cached", EncodedJPEG: frameA, CapturedAt: t0, ActiveWindow: baseWin},
			// Fresh frame B at t0+25ms
			{ObservationID: "f2-fresh", EncodedJPEG: frameB, CapturedAt: t0.Add(25 * time.Millisecond), ActiveWindow: baseWin},
			// Fresh frame B at t0+50ms (2nd consecutive fresh stable frame) -> early exit!
			{ObservationID: "f3-fresh-stable", EncodedJPEG: frameB, CapturedAt: t0.Add(50 * time.Millisecond), ActiveWindow: baseWin},
		},
	}
	eng, err := NewEngine(Config{
		SessionID: "s1",
		ShareMode: domain.ShareFollowActive,
		Observer:  obs,
		Proposer: wave11StubProposer{fn: func(context.Context, domain.ActionProposal) (domain.ActionResult, error) {
			return domain.ActionResult{Outcome: domain.OutcomeVerified}, nil
		}},
		Planner:               stubPlannerFunc{name: "p", fn: func(context.Context, PlanRequest) (PlanDecision, error) { return PlanDecision{Done: true}, nil }},
		PostScrollSettleDelay: 30 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	got, err := eng.capturePlannerObservation(context.Background(), 1, time.Now())
	if err != nil {
		t.Fatalf("capturePlannerObservation: %v", err)
	}
	if got.ObservationID != "f3-fresh-stable" || obs.calls() != 4 {
		t.Fatalf("expected guard to skip cached duplicate and stop on 2nd fresh stable frame, got id=%q calls=%d", got.ObservationID, obs.calls())
	}

	// Verify hard <=120ms deadline when frames keep changing every poll.
	changingObs := &wave11SeqObserver{}
	for i := 0; i < 12; i++ {
		shade := uint8(20 + (i%2)*200)
		changingObs.snaps = append(changingObs.snaps, domain.ObservationSnapshot{
			ObservationID: "m",
			EncodedJPEG:   makeWave11JPEG(t, shade),
			CapturedAt:    t0.Add(time.Duration(i*10) * time.Millisecond),
			ActiveWindow:  baseWin,
		})
	}
	eng.cfg.Observer = changingObs
	start := time.Now()
	_, err = eng.capturePlannerObservation(context.Background(), 1, time.Now())
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("capturePlannerObservation changing: %v", err)
	}
	if elapsed > 250*time.Millisecond {
		t.Fatalf("bounded 120ms settle guard ran too long: %v", elapsed)
	}
}

func TestEngineInterruptedTextPromptAndMidTaskSteer(t *testing.T) {
	baseWin := domain.WindowIdentity{WindowID: "w1", PID: 10, ProcessStartUnixNano: 1, Integrity: domain.IntegrityMedium}
	frame := makeWave11JPEG(t, 120)

	// 1. Interrupted ActionText injects exact guidance note into transcript & detail.
	obs1 := &wave11SeqObserver{snaps: []domain.ObservationSnapshot{{ObservationID: "o1", EncodedJPEG: frame, ActiveWindow: baseWin}}}
	eng1, err := NewEngine(Config{
		SessionID:             "s-txt",
		ShareMode:             domain.ShareFollowActive,
		Observer:              obs1,
		PostScrollSettleDelay: -1,
		InterStepSettleDelay:  -1,
		Proposer: wave11StubProposer{fn: func(_ context.Context, p domain.ActionProposal) (domain.ActionResult, error) {
			return domain.ActionResult{
				ActionID:            p.ActionID,
				Epoch:               p.Epoch,
				Outcome:             domain.OutcomeUnknown,
				DispatchedRunes:     7,
				ProgressUnconfirmed: true,
				Reason:              "user moved mouse",
			}, nil
		}},
		Planner: stubPlannerFunc{name: "p", fn: func(context.Context, PlanRequest) (PlanDecision, error) {
			return PlanDecision{
				Action: &domain.Action{Kind: domain.ActionText, Text: "hello world!", Summary: "type greeting"},
			}, nil
		}},
	})
	if err != nil {
		t.Fatalf("NewEngine txt: %v", err)
	}
	res1, _ := eng1.Run(context.Background(), "task-txt", "Type greeting", 1)
	wantNote := "text input interrupted after ~7 runes (unconfirmed); inspect target field on screen before typing remaining characters"
	if res1.Status != RunPausedUnknown || !strings.Contains(res1.Detail, wantNote) || len(res1.Transcript) != 1 || !strings.Contains(res1.Transcript[0].Summary, wantNote) {
		t.Fatalf("interrupted ActionText missing note: status=%s detail=%q transcript=%+v", res1.Status, res1.Detail, res1.Transcript)
	}

	// 2. Mid-task Steer updates active prompt while preserving already verified steps.
	var seenPrompts []string
	var seenAdvisories []string
	var eng2 *Engine
	step := 0
	obs2 := &wave11SeqObserver{snaps: []domain.ObservationSnapshot{
		{ObservationID: "o1", EncodedJPEG: frame, ActiveWindow: baseWin},
		{ObservationID: "o2", EncodedJPEG: makeWave11JPEG(t, 200), ActiveWindow: baseWin},
	}}
	eng2, err = NewEngine(Config{
		SessionID:             "s-steer",
		ShareMode:             domain.ShareFollowActive,
		Observer:              obs2,
		PostScrollSettleDelay: -1,
		InterStepSettleDelay:  -1,
		Proposer: wave11StubProposer{fn: func(_ context.Context, p domain.ActionProposal) (domain.ActionResult, error) {
			// User steers mid-flight right after step 1 succeeds!
			eng2.Steer("Save the document as PDF instead")
			return domain.ActionResult{ActionID: p.ActionID, Epoch: p.Epoch, Outcome: domain.OutcomeVerified}, nil
		}},
		Planner: stubPlannerFunc{name: "p", fn: func(_ context.Context, req PlanRequest) (PlanDecision, error) {
			step++
			seenPrompts = append(seenPrompts, req.Prompt)
			seenAdvisories = append(seenAdvisories, req.AdvisoryHint)
			if step == 1 {
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionOpenApp, Text: "Notes", Summary: "open Notes"}}, nil
			}
			return PlanDecision{Done: true, Summary: "saved as PDF"}, nil
		}},
	})
	if err != nil {
		t.Fatalf("NewEngine steer: %v", err)
	}
	res2, err := eng2.Run(context.Background(), "task-steer", "Open Notes and write draft", 1)
	if err != nil || res2.Status != RunCompleted {
		t.Fatalf("steer run unexpected: status=%s err=%v", res2.Status, err)
	}
	if len(seenPrompts) != 2 || seenPrompts[0] != "Open Notes and write draft" || seenPrompts[1] != "Save the document as PDF instead" {
		t.Fatalf("unexpected steered prompts: %v", seenPrompts)
	}
	if !strings.Contains(seenAdvisories[1], "revised") {
		t.Fatalf("expected steering advisory on turn 2, got %q", seenAdvisories[1])
	}
	completed := eng2.CompletedStepsSummary()
	if len(completed) != 1 || completed[0].Summary != "open Notes" || !completed[0].Verified {
		t.Fatalf("expected verified step preserved across Steer, got %+v", completed)
	}
	if res2.Checkpoint.Prompt != "Save the document as PDF instead" {
		t.Fatalf("checkpoint prompt not updated after Steer: %q", res2.Checkpoint.Prompt)
	}
}

func TestEngineEpochRevokedDuringPostScrollSettleReturnsRunStoppedEpoch(t *testing.T) {
	baseWin := domain.WindowIdentity{WindowID: "w1", PID: 10, ProcessStartUnixNano: 1, Integrity: domain.IntegrityMedium}
	t0 := time.Now()
	frameA := makeWave11JPEG(t, 20)
	frameB := makeWave11JPEG(t, 220)
	obs := &wave11SeqObserver{
		snaps: []domain.ObservationSnapshot{
			{ObservationID: "f0", EncodedJPEG: frameA, CapturedAt: t0, ActiveWindow: baseWin},
			{ObservationID: "f1", EncodedJPEG: frameB, CapturedAt: t0.Add(10 * time.Millisecond), ActiveWindow: baseWin},
			{ObservationID: "f2", EncodedJPEG: frameB, CapturedAt: t0.Add(20 * time.Millisecond), ActiveWindow: baseWin},
		},
	}
	// 1. Direct settle-guard revocation returns errEpochRevokedDuringCapture.
	var guardCalls int
	engGuard, err := NewEngine(Config{
		SessionID:             "s-epoch-guard",
		ShareMode:             domain.ShareFollowActive,
		Observer:              obs,
		PostScrollSettleDelay: 30 * time.Millisecond,
		EpochCheck: func(uint64) bool {
			guardCalls++
			return false
		},
		Proposer: wave11StubProposer{fn: func(_ context.Context, p domain.ActionProposal) (domain.ActionResult, error) {
			return domain.ActionResult{ActionID: p.ActionID, Epoch: p.Epoch, Outcome: domain.OutcomeVerified}, nil
		}},
		Planner: stubPlannerFunc{name: "p", fn: func(context.Context, PlanRequest) (PlanDecision, error) {
			return PlanDecision{Done: true}, nil
		}},
	})
	if err != nil {
		t.Fatalf("NewEngine guard: %v", err)
	}
	if _, gErr := engGuard.capturePlannerObservation(context.Background(), 1, time.Now()); !errors.Is(gErr, errEpochRevokedDuringCapture) || guardCalls == 0 {
		t.Fatalf("expected errEpochRevokedDuringCapture, got err=%v calls=%d", gErr, guardCalls)
	}

	// 2. Through eng.Run: calls 1..4 pass (obs1, propose1, post-step1, obs2), call 5 (inside settle guard) revokes -> RunStoppedEpoch.
	var epochCalls int
	obsRun := &wave11SeqObserver{
		snaps: []domain.ObservationSnapshot{
			{ObservationID: "r0", EncodedJPEG: frameA, CapturedAt: t0, ActiveWindow: baseWin},
			{ObservationID: "r1", EncodedJPEG: frameB, CapturedAt: t0.Add(10 * time.Millisecond), ActiveWindow: baseWin},
			{ObservationID: "r2", EncodedJPEG: frameB, CapturedAt: t0.Add(20 * time.Millisecond), ActiveWindow: baseWin},
		},
	}
	eng, err := NewEngine(Config{
		SessionID:             "s-epoch",
		ShareMode:             domain.ShareFollowActive,
		Observer:              obsRun,
		PostScrollSettleDelay: 30 * time.Millisecond,
		EpochCheck: func(uint64) bool {
			epochCalls++
			return epochCalls <= 4
		},
		Proposer: wave11StubProposer{fn: func(_ context.Context, p domain.ActionProposal) (domain.ActionResult, error) {
			return domain.ActionResult{ActionID: p.ActionID, Epoch: p.Epoch, Outcome: domain.OutcomeVerified}, nil
		}},
		Planner: stubPlannerFunc{name: "p", fn: func(context.Context, PlanRequest) (PlanDecision, error) {
			return PlanDecision{Action: &domain.Action{Kind: domain.ActionScroll, DeltaY: -360}}, nil
		}},
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	res, err := eng.Run(context.Background(), "task-epoch", "scroll the long article and inspect section two", 1)
	if !errors.Is(err, errEpochRevokedDuringCapture) || res.Status != RunStoppedEpoch {
		t.Fatalf("expected RunStoppedEpoch with errEpochRevokedDuringCapture, got status=%s err=%v detail=%q calls=%d", res.Status, err, res.Detail, epochCalls)
	}
}
