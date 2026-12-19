package classic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/decision/grounding"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
)

func makeClassicTestJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 60, G: 120, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

type funcPlanner struct {
	fn func(ctx context.Context, req PlanRequest) (PlanDecision, error)
}

func (f funcPlanner) Name() string { return "func_planner" }
func (f funcPlanner) Plan(ctx context.Context, req PlanRequest) (PlanDecision, error) {
	return f.fn(ctx, req)
}

type staticObserver struct {
	snap domain.ObservationSnapshot
}

func (o staticObserver) Capture(_ context.Context, req ports.CaptureRequest) (domain.ObservationSnapshot, error) {
	s := o.snap
	s.SessionID = req.SessionID
	s.Epoch = req.Epoch
	return s, nil
}
func (o staticObserver) ActiveWindow(_ context.Context, _ int) (domain.WindowIdentity, error) {
	return o.snap.ActiveWindow, nil
}
func (o staticObserver) Displays(_ context.Context) ([]domain.DisplayInfo, error) {
	return nil, nil
}

type countingProposer struct {
	count int
	last  domain.ActionProposal
}

func (p *countingProposer) Propose(_ context.Context, prop domain.ActionProposal) (domain.ActionResult, error) {
	p.count++
	p.last = prop
	return domain.ActionResult{ActionID: prop.ActionID, Epoch: prop.Epoch, Outcome: domain.OutcomeVerified}, nil
}

type sequenceObserver struct {
	snaps []domain.ObservationSnapshot
	idx   int
}

func (o *sequenceObserver) Capture(_ context.Context, req ports.CaptureRequest) (domain.ObservationSnapshot, error) {
	i := o.idx
	if i >= len(o.snaps) {
		i = len(o.snaps) - 1
	} else {
		o.idx++
	}
	s := o.snaps[i]
	s.SessionID = req.SessionID
	s.Epoch = req.Epoch
	return s, nil
}
func (o *sequenceObserver) ActiveWindow(_ context.Context, _ int) (domain.WindowIdentity, error) {
	i := o.idx - 1
	if i < 0 {
		i = 0
	}
	if i >= len(o.snaps) {
		i = len(o.snaps) - 1
	}
	return o.snaps[i].ActiveWindow, nil
}
func (o *sequenceObserver) Displays(_ context.Context) ([]domain.DisplayInfo, error) {
	return nil, nil
}

func TestV053ClassicReadOnlyInspectStepAndPrivacyGuard(t *testing.T) {
	frame := makeClassicTestJPEG(t, 400, 300)
	obs := domain.ObservationSnapshot{
		ObservationID: "obs-inspect-1",
		EncodedJPEG:   frame,
		ActiveWindow: domain.WindowIdentity{
			WindowID:  "win-1",
			AppID:     "com.example.app",
			Title:     "Editor",
			Integrity: domain.IntegrityMedium,
			Bounds:    domain.Rect{X: 0, Y: 0, Width: 400, Height: 300},
		},
	}

	t.Run("zero_side_effect_inspect_delivers_2x_crop_on_next_turn", func(t *testing.T) {
		prop := &countingProposer{}
		turn := 0
		var sawInspectJPEG bool
		var sawTransform *grounding.ZoomTransform
		eng, err := NewEngine(Config{
			SessionID: "sess-insp",
			ShareMode: domain.ShareFollowActive,
			MaxSteps:  4,
			Observer:  staticObserver{snap: obs},
			Proposer:  prop,
			Planner: funcPlanner{fn: func(_ context.Context, req PlanRequest) (PlanDecision, error) {
				turn++
				if turn == 1 {
					return PlanDecision{
						Summary:    "inspect toolbar icon",
						InspectROI: &domain.Rect{X: 40, Y: 40, Width: 100, Height: 80},
					}, nil
				}
				sawInspectJPEG = len(req.InspectJPEG) > 0
				sawTransform = req.InspectTransform
				return PlanDecision{Done: true, Summary: "inspected"}, nil
			}},
		})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		res, err := eng.Run(context.Background(), "task-insp", "inspect icon", 1)
		if err != nil || res.Status != RunCompleted {
			t.Fatalf("Run = (%+v, %v), want completed", res, err)
		}
		if prop.count != 0 {
			t.Fatalf("inspect step must issue 0 OS proposals, got %d", prop.count)
		}
		if res.StepsRun != 1 || !sawInspectJPEG || sawTransform == nil || sawTransform.OutputWidth != 200 {
			t.Fatalf("expected 1 inspect step and 2x zoomed 200x160 crop, got steps=%d sawImg=%v zt=%+v", res.StepsRun, sawInspectJPEG, sawTransform)
		}
	})

	t.Run("sensitive_roi_fails_closed", func(t *testing.T) {
		sensObs := obs
		sensObs.SensitiveRects = []domain.Rect{{X: 50, Y: 50, Width: 60, Height: 30}}
		prop := &countingProposer{}
		eng, err := NewEngine(Config{
			SessionID: "sess-insp-sens",
			ShareMode: domain.ShareFollowActive,
			MaxSteps:  4,
			Observer:  staticObserver{snap: sensObs},
			Proposer:  prop,
			Planner: funcPlanner{fn: func(_ context.Context, _ PlanRequest) (PlanDecision, error) {
				return PlanDecision{InspectROI: &domain.Rect{X: 40, Y: 40, Width: 100, Height: 80}}, nil
			}},
		})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		res, err := eng.Run(context.Background(), "task-sens", "inspect secret", 1)
		if !errors.Is(err, grounding.ErrInspectSensitiveROI) || res.Status != RunPausedPrivacy {
			t.Fatalf("expected fail-closed RunPausedPrivacy + ErrInspectSensitiveROI, got status=%s err=%v", res.Status, err)
		}
		if prop.count != 0 {
			t.Fatalf("expected 0 OS proposals, got %d", prop.count)
		}
	})

	t.Run("crop_action_unprojected_to_full_frame_deterministically", func(t *testing.T) {
		prop := &countingProposer{}
		turn := 0
		eng, err := NewEngine(Config{
			SessionID: "sess-insp-map",
			ShareMode: domain.ShareFollowActive,
			MaxSteps:  4,
			Observer:  staticObserver{snap: obs},
			Proposer:  prop,
			Planner: funcPlanner{fn: func(_ context.Context, req PlanRequest) (PlanDecision, error) {
				turn++
				switch turn {
				case 1:
					// Inspect (40,40 100x80) -> 2x zoomed 200x160 crop.
					return PlanDecision{InspectROI: &domain.Rect{X: 40, Y: 40, Width: 100, Height: 80}}, nil
				case 2:
					if req.InspectTransform == nil {
						t.Fatal("expected InspectTransform on turn 2")
					}
					// Model clicks exact center of 200x160 crop (100, 80) -> MUST map to full-frame (90, 80)!
					return PlanDecision{
						Action: &domain.Action{
							Kind:        domain.ActionClick,
							TargetPoint: domain.Point{X: 100, Y: 80},
						},
					}, nil
				default:
					return PlanDecision{Done: true, Summary: "clicked"}, nil
				}
			}},
		})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		res, err := eng.Run(context.Background(), "task-map", "click zoomed center", 1)
		if err != nil || res.Status != RunCompleted {
			t.Fatalf("Run = (%+v, %v), want completed", res, err)
		}
		if prop.count != 1 {
			t.Fatalf("expected 1 proposal, got %d", prop.count)
		}
		gotPt := prop.last.Action.TargetPoint
		if gotPt.X != 90 || gotPt.Y != 80 {
			t.Fatalf("expected deterministic full-frame unprojection (90,80), got %+v", gotPt)
		}
	})

	t.Run("stale_inspect_discarded_when_window_changes", func(t *testing.T) {
		obs2 := obs
		obs2.ActiveWindow.WindowID = "win-changed"
		seqObs := &sequenceObserver{snaps: []domain.ObservationSnapshot{obs, obs2}}
		prop := &countingProposer{}
		turn := 0
		var sawInspectOnTurn2 bool
		eng, err := NewEngine(Config{
			SessionID: "sess-insp-stale",
			ShareMode: domain.ShareFollowActive,
			MaxSteps:  4,
			Observer:  seqObs,
			Proposer:  prop,
			Planner: funcPlanner{fn: func(_ context.Context, req PlanRequest) (PlanDecision, error) {
				turn++
				if turn == 1 {
					return PlanDecision{InspectROI: &domain.Rect{X: 40, Y: 40, Width: 100, Height: 80}}, nil
				}
				sawInspectOnTurn2 = len(req.InspectJPEG) > 0 || req.InspectTransform != nil
				return PlanDecision{Done: true, Summary: "screen changed"}, nil
			}},
		})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		if _, err := eng.Run(context.Background(), "task-stale", "stale check", 1); err != nil {
			t.Fatalf("Run: %v", err)
		}
		if sawInspectOnTurn2 {
			t.Fatal("stale inspect crop MUST be discarded when active window changes between inspect and next turn")
		}
	})

	t.Run("multi_tile_sensitive_frame_fails_closed", func(t *testing.T) {
		mtObs := obs
		mtObs.SensitiveRects = []domain.Rect{{X: 10, Y: 10, Width: 20, Height: 20}}
		mtObs.Layout.Tiles = []domain.DisplayTransform{
			{DisplayID: "d1", TileRect: domain.Rect{X: 0, Y: 0, Width: 200, Height: 300}},
			{DisplayID: "d2", TileRect: domain.Rect{X: 200, Y: 0, Width: 200, Height: 300}},
		}
		if _, err := sensitiveRectsInFramePx(mtObs); !errors.Is(err, grounding.ErrInspectSensitiveROI) {
			t.Fatalf("expected ErrInspectSensitiveROI on multi-tile sensitive frame, got %v", err)
		}
	})

	t.Run("anthropic_inspect_region_tool_use_supported", func(t *testing.T) {
		var sawInspectTool bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Tools []struct {
					Name string `json:"name"`
				} `json:"tools"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			for _, tl := range body.Tools {
				if tl.Name == "inspect_region" {
					sawInspectTool = true
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"content":[{"type":"tool_use","name":"inspect_region","input":{"x":12,"y":24,"width":80,"height":60,"summary":"zoom menu"}}]}`))
		}))
		defer srv.Close()

		ap, err := NewAnthropicCompatPlanner(AnthropicCompatConfig{
			Endpoint: srv.URL + "/v1/messages",
			Model:    "claude-sonnet-4-6",
		})
		if err != nil {
			t.Fatalf("NewAnthropicCompatPlanner: %v", err)
		}
		defer ap.Close()
		dec, err := ap.Plan(context.Background(), PlanRequest{TaskID: "t-ant", Prompt: "inspect", StepSeq: 1})
		if err != nil {
			t.Fatalf("Plan: %v", err)
		}
		if !sawInspectTool {
			t.Fatal("AnthropicCompatPlanner must advertise inspect_region tool")
		}
		if dec.InspectROI == nil || dec.InspectROI.X != 12 || dec.InspectROI.Y != 24 || dec.InspectROI.Width != 80 || dec.InspectROI.Height != 60 {
			t.Fatalf("unexpected Anthropic inspect_region decision: %+v", dec.InspectROI)
		}
	})
}

func TestV053ClassicPromptCacheOrderingAndResponsesContract(t *testing.T) {
	// 1. Static Task ID + Goal MUST precede volatile Step in buildUserPromptText.
	txt := buildUserPromptText(PlanRequest{
		TaskID:  "task-cache-1",
		Prompt:  "Export quarterly report",
		StepSeq: 4,
	})
	idxGoal := strings.Index(txt, "Goal: Export quarterly report")
	idxStep := strings.Index(txt, "Step: 4")
	if idxGoal < 0 || idxStep < 0 || idxGoal > idxStep {
		t.Fatalf("Goal must precede volatile Step for KV-cache reuse; got:\n%s", txt)
	}

	// 2. OpenAI /v1/responses MUST include explicit "type":"message", "store":false, and MUST NOT
	// send prompt_cache_key to non-official loopback hosts (Codex P1-10).
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"{\"done\":true,\"summary\":\"ok\"}"}]}]}`))
	}))
	defer srv.Close()

	rp, err := NewOpenAIResponsesPlanner(OpenAICompatConfig{
		Endpoint: srv.URL + "/v1/responses",
		Model:    "gpt-6.2-sol",
	})
	if err != nil {
		t.Fatalf("NewOpenAIResponsesPlanner: %v", err)
	}
	defer rp.Close()
	if _, err := rp.Plan(context.Background(), PlanRequest{TaskID: "t-resp-1", Prompt: "check", StepSeq: 1}); err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if _, leaked := gotBody["prompt_cache_key"]; leaked {
		t.Fatalf("must NOT send prompt_cache_key to non-official loopback endpoint: %+v", gotBody)
	}
	if storeVal, ok := gotBody["store"].(bool); !ok || storeVal {
		t.Fatalf("expected store:false, got %+v", gotBody["store"])
	}
	inputs, _ := gotBody["input"].([]any)
	if len(inputs) != 1 {
		t.Fatalf("expected 1 input message, got %+v", gotBody["input"])
	}
	firstItem, _ := inputs[0].(map[string]any)
	if firstItem["type"] != "message" || firstItem["role"] != "user" {
		t.Fatalf("expected explicit type:message role:user on /v1/responses input, got %+v", firstItem)
	}

	// 3. Official-host gate helpers allow ONLY official HTTPS hosts.
	if !config.IsOfficialAnthropicEndpoint("https://api.anthropic.com/v1/messages") {
		t.Fatal("expected official api.anthropic.com match")
	}
	if config.IsOfficialAnthropicEndpoint("http://127.0.0.1:11434/v1/messages") || config.IsOfficialAnthropicEndpoint("https://proxy.example.com/v1/messages") {
		t.Fatal("third-party/loopback endpoint must NOT match official Anthropic host")
	}
	if !config.IsOfficialOpenAIEndpoint("https://api.openai.com/v1/responses") {
		t.Fatal("expected official api.openai.com match")
	}
	if config.IsOfficialOpenAIEndpoint("https://api.deepseek.com/v1/chat/completions") {
		t.Fatal("DeepSeek must NOT match official OpenAI host")
	}
}

func TestV053ClassicPlannerImageBudgetCeiling(t *testing.T) {
	frame := makeClassicTestJPEG(t, 200, 150)
	obs := domain.ObservationSnapshot{
		ObservationID: "obs-budget",
		EncodedJPEG:   frame,
		ActiveWindow: domain.WindowIdentity{
			WindowID:  "win-b",
			Integrity: domain.IntegrityMedium,
			Bounds:    domain.Rect{X: 0, Y: 0, Width: 200, Height: 150},
		},
	}
	turn := 0
	var imgCounts []int
	var sawBudgetAdvisory bool
	eng, err := NewEngine(Config{
		SessionID:        "sess-img-budget",
		ShareMode:        domain.ShareFollowActive,
		MaxSteps:         4,
		MaxImagesPerTask: 1,
		Observer:         staticObserver{snap: obs},
		Proposer:         &countingProposer{},
		Planner: funcPlanner{fn: func(_ context.Context, req PlanRequest) (PlanDecision, error) {
			turn++
			imgCounts = append(imgCounts, len(req.Observation.EncodedJPEG))
			if strings.Contains(req.AdvisoryHint, "screenshot budget reached") {
				sawBudgetAdvisory = true
			}
			if turn == 1 {
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionMove, TargetPoint: domain.Point{X: 10, Y: 10}}}, nil
			}
			return PlanDecision{Done: true, Summary: "done"}, nil
		}},
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	if _, err := eng.Run(context.Background(), "task-bud", "test budget", 1); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(imgCounts) != 2 || imgCounts[0] == 0 || imgCounts[1] != 0 || !sawBudgetAdvisory {
		t.Fatalf("expected 1st step to carry image and 2nd step stripped with budget advisory; imgCounts=%v advisory=%v", imgCounts, sawBudgetAdvisory)
	}
}
