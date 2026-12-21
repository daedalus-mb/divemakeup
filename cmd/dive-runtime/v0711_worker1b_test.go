package main

import (
	"context"
	"errors"
	"image"
	"image/color"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/decision/grounding"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/classic"
)

func TestV0711CLIBridgePlannerParity(t *testing.T) {
	for _, must := range []string{"open_url", "open_app", "element_id", `"actions"`, `"text"`} {
		if !strings.Contains(cliBridgeClassicSystemPrompt, must) {
			t.Fatalf("cliBridgeClassicSystemPrompt missing %q", must)
		}
	}

	prompt := buildCLIBridgePlanPrompt(classic.PlanRequest{
		TaskID:  "t-cb",
		Prompt:  "search docs",
		StepSeq: 1,
		AXElements: []grounding.Element{
			{Role: "AXButton", Name: "Search", Bounds: domain.Rect{X: 100, Y: 50, Width: 80, Height: 30}, Enabled: true, Focused: true},
		},
	})
	if !strings.Contains(prompt, "Interactive Controls (use element_id or x,y):") ||
		!strings.Contains(prompt, `[1] role="AXButton" name="Search" center=(140,65) focused=true`) {
		t.Fatalf("CLI bridge prompt missing AX controls table:\n%s", prompt)
	}

	// Alias fields, element_id, actions micro-batch, and >MaxBatchActions recoverable schema error.
	dec, err := parseCLIBridgePlanDecision(`<think>plan</think>{"actions":[{"kind":"open_url","url":"https://example.com"},{"kind":"click","element_id":1},{"kind":"open_app","app_name":"Safari"},{"kind":"text","content":"hello"}]}`)
	if err != nil {
		t.Fatalf("parseCLIBridgePlanDecision batch: %v", err)
	}
	if len(dec.Actions) != 4 || dec.Actions[0].Text != "https://example.com" || dec.ActionElementIDs[1] != 1 || dec.Actions[2].Text != "Safari" || dec.Actions[3].Text != "hello" {
		t.Fatalf("unexpected decoded CLI bridge batch: %+v elemIDs=%v", dec.Actions, dec.ActionElementIDs)
	}
	if _, err := parseCLIBridgePlanDecision(`{"actions":[{"kind":"click"},{"kind":"click"},{"kind":"click"},{"kind":"click"},{"kind":"click"}]}`); !classic.IsRecoverableSchemaError(err) {
		t.Fatalf("expected recoverable schema error for >MaxBatchActions, got %v", err)
	}

	// OmitScreenshot MUST strip PNG attachment even when sendImage=true and EncodedJPEG is present.
	var sawPNG []byte
	var sawCert bool
	p := newCLIBridgeClassicPlanner("codex", "gpt-5-codex", false)
	p.sendImage = true
	p.executeWithImageFunc = func(_ context.Context, _, _, _ string, imagePNG []byte, _ string, privacyCertified, _ bool) (string, error) {
		sawPNG = imagePNG
		sawCert = privacyCertified
		return `{"done":true,"summary":"ok"}`, nil
	}
	obsJPEG := makeTestJPEG(t, 64, 48, color.RGBA{R: 10, G: 20, B: 30, A: 255}, 80)
	if _, err := p.Plan(context.Background(), classic.PlanRequest{
		TaskID:         "t-omit",
		Prompt:         "repair",
		StepSeq:        1,
		Observation:    domain.ObservationSnapshot{EncodedJPEG: obsJPEG},
		OmitScreenshot: true,
	}); err != nil {
		t.Fatalf("Plan with OmitScreenshot: %v", err)
	}
	if len(sawPNG) != 0 || sawCert {
		t.Fatalf("OmitScreenshot must suppress PNG attachment, got len=%d cert=%v", len(sawPNG), sawCert)
	}
}

func TestV0711RunClassicPostVerifierEx(t *testing.T) {
	baseFrame := makePostVerifyJPEG(t, 320, 240, nil)
	changedFrame := makePostVerifyJPEG(t, 320, 240, func(img *image.RGBA) {
		for y := 80; y < 140; y++ {
			for x := 80; x < 160; x++ {
				img.SetRGBA(x, y, color.RGBA{R: 20, G: 100, B: 220, A: 255})
			}
		}
	})
	before := basePostVerifyObs(baseFrame)
	sameAfter := basePostVerifyObs(baseFrame)
	changedAfter := basePostVerifyObs(changedFrame)
	clickAct := domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 120, Y: 110}, BaseRisk: domain.RiskL2Interactive}

	// 1. Click initially unchanged -> async re-sample shows change -> OK: true + LatestSnapshot!
	var captures atomic.Int32
	r1 := runClassicPostVerifierEx(
		context.Background(), before, sameAfter, clickAct,
		func() bool { return true },
		func() bool { return true },
		func(context.Context) (domain.ObservationSnapshot, error) {
			captures.Add(1)
			return changedAfter, nil
		},
		time.Millisecond, time.Millisecond,
	)
	if !r1.OK || r1.SoftUnchanged || r1.LatestSnapshot == nil || captures.Load() != 1 {
		t.Fatalf("expected async click recovery OK=true, got %+v captures=%d", r1, captures.Load())
	}

	// 2. Click initially unchanged -> re-sample still unchanged -> SoftUnchanged: true + LatestSnapshot!
	r2 := runClassicPostVerifierEx(
		context.Background(), before, sameAfter, clickAct,
		func() bool { return true },
		func() bool { return true },
		func(context.Context) (domain.ObservationSnapshot, error) { return sameAfter, nil },
		time.Millisecond, time.Millisecond,
	)
	if r2.OK || !r2.SoftUnchanged || r2.LatestSnapshot == nil {
		t.Fatalf("expected SoftUnchanged=true on still-static click, got %+v", r2)
	}

	// 3. Fail-closed on self-polluted, missing screenshot, unhealthy observer, revoked epoch, or capture error.
	polluted := basePostVerifyObs(baseFrame)
	polluted.SelfPolluted = true
	for name, fn := range map[string]classic.PostVerifyResult{
		"self_polluted_after": runClassicPostVerifierEx(context.Background(), before, polluted, clickAct, func() bool { return true }, func() bool { return true }, func(context.Context) (domain.ObservationSnapshot, error) {
			t.Fatal("must not resample polluted")
			return sameAfter, nil
		}, time.Millisecond, time.Millisecond),
		"missing_shot_after": runClassicPostVerifierEx(context.Background(), before, basePostVerifyObs(nil), clickAct, func() bool { return true }, func() bool { return true }, func(context.Context) (domain.ObservationSnapshot, error) {
			t.Fatal("must not resample missing")
			return sameAfter, nil
		}, time.Millisecond, time.Millisecond),
		"polled_polluted":     runClassicPostVerifierEx(context.Background(), before, sameAfter, clickAct, func() bool { return true }, func() bool { return true }, func(context.Context) (domain.ObservationSnapshot, error) { return polluted, nil }, time.Millisecond, time.Millisecond),
		"polled_missing_shot": runClassicPostVerifierEx(context.Background(), before, sameAfter, clickAct, func() bool { return true }, func() bool { return true }, func(context.Context) (domain.ObservationSnapshot, error) { return basePostVerifyObs(nil), nil }, time.Millisecond, time.Millisecond),
		"unhealthy_observer":  runClassicPostVerifierEx(context.Background(), before, sameAfter, clickAct, func() bool { return true }, func() bool { return false }, func(context.Context) (domain.ObservationSnapshot, error) { return sameAfter, nil }, time.Millisecond, time.Millisecond),
		"revoked_epoch":       runClassicPostVerifierEx(context.Background(), before, sameAfter, clickAct, func() bool { return false }, func() bool { return true }, func(context.Context) (domain.ObservationSnapshot, error) { return sameAfter, nil }, time.Millisecond, time.Millisecond),
		"capture_error": runClassicPostVerifierEx(context.Background(), before, sameAfter, clickAct, func() bool { return true }, func() bool { return true }, func(context.Context) (domain.ObservationSnapshot, error) {
			return domain.ObservationSnapshot{}, errors.New("boom")
		}, time.Millisecond, time.Millisecond),
	} {
		if fn.OK || fn.SoftUnchanged {
			t.Fatalf("%s MUST fail closed with SoftUnchanged=false, got %+v", name, fn)
		}
	}

	// 4. Scroll, Drag, Move, Irreversible, L3 click NEVER resample or return SoftUnchanged.
	for _, act := range []domain.Action{
		{Kind: domain.ActionScroll, DeltaY: -120},
		{Kind: domain.ActionDrag, TargetPoint: domain.Point{X: 1, Y: 1}, EndPoint: domain.Point{X: 20, Y: 20}},
		{Kind: domain.ActionMove, TargetPoint: domain.Point{X: 10, Y: 10}},
		{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 120, Y: 110}, Irreversible: true},
		{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 120, Y: 110}, BaseRisk: domain.RiskL3HighRisk},
	} {
		var called atomic.Int32
		r := runClassicPostVerifierEx(
			context.Background(), before, sameAfter, act,
			func() bool { return true },
			func() bool { return true },
			func(context.Context) (domain.ObservationSnapshot, error) { called.Add(1); return sameAfter, nil },
			time.Millisecond, time.Millisecond,
		)
		if r.SoftUnchanged || called.Load() != 0 {
			t.Fatalf("action %+v must NOT resample or return SoftUnchanged, got res=%+v calls=%d", act, r, called.Load())
		}
		if act.Kind != domain.ActionMove && r.OK {
			t.Fatalf("non-move action %+v expected OK=false, got %+v", act, r)
		}
	}

	// 5. OpenApp poll updates LatestSnapshot.
	var openPolls atomic.Int32
	openRes := runClassicPostVerifierEx(
		context.Background(), before, sameAfter, domain.Action{Kind: domain.ActionOpenApp, Text: "Safari"},
		func() bool { return true },
		func() bool { return true },
		func(context.Context) (domain.ObservationSnapshot, error) {
			if openPolls.Add(1) == 2 {
				return changedAfter, nil
			}
			return sameAfter, nil
		},
		time.Millisecond, time.Millisecond,
	)
	if !openRes.OK || openRes.LatestSnapshot == nil || openPolls.Load() != 2 {
		t.Fatalf("open_app poll expected updated LatestSnapshot after 2 polls, got res=%+v polls=%d", openRes, openPolls.Load())
	}

	// 6. Context cancel returns fail-closed without waiting.
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	cr := runClassicPostVerifierEx(
		cctx, before, sameAfter, clickAct,
		func() bool { return true },
		func() bool { return true },
		func(context.Context) (domain.ObservationSnapshot, error) { return sameAfter, nil },
		time.Millisecond, 5*time.Second,
	)
	if cr.OK || cr.SoftUnchanged {
		t.Fatalf("canceled context must fail closed, got %+v", cr)
	}

	// 7. Codex P1-8: pctx cancel and epoch revocation occurring DURING captureFn MUST fail closed
	// BEFORE checking obsHealthy() or accepting polled (both open_app/open_url loop and click re-sample).
	openAct := domain.Action{Kind: domain.ActionOpenApp, Text: "Safari"}
	t.Run("cancel_during_open_app_capture", func(t *testing.T) {
		ctx, cancelFn := context.WithCancel(context.Background())
		res := runClassicPostVerifierEx(
			ctx, before, sameAfter, openAct,
			func() bool { return true },
			func() bool { t.Fatal("obsHealthy must not run after cancel"); return false },
			func(context.Context) (domain.ObservationSnapshot, error) {
				cancelFn()
				return changedAfter, nil
			},
			time.Millisecond, time.Millisecond,
		)
		if res.OK || res.SoftUnchanged {
			t.Fatalf("cancel during open_app capture must fail closed, got %+v", res)
		}
	})
	t.Run("epoch_revoked_during_open_app_capture", func(t *testing.T) {
		var revoked atomic.Bool
		res := runClassicPostVerifierEx(
			context.Background(), before, sameAfter, openAct,
			func() bool { return !revoked.Load() },
			func() bool { t.Fatal("obsHealthy must not run after epoch revocation"); return false },
			func(context.Context) (domain.ObservationSnapshot, error) {
				revoked.Store(true)
				return changedAfter, nil
			},
			time.Millisecond, time.Millisecond,
		)
		if res.OK || res.SoftUnchanged || res.Detail != "execution epoch revoked during post-action verification" {
			t.Fatalf("epoch revoke during open_app capture must fail closed with exact reason, got %+v", res)
		}
	})
	t.Run("cancel_during_click_capture", func(t *testing.T) {
		ctx, cancelFn := context.WithCancel(context.Background())
		var captured atomic.Bool
		res := runClassicPostVerifierEx(
			ctx, before, sameAfter, clickAct,
			func() bool { return true },
			func() bool {
				if captured.Load() {
					t.Fatal("obsHealthy must not run after cancel during capture")
				}
				return true
			},
			func(context.Context) (domain.ObservationSnapshot, error) {
				captured.Store(true)
				cancelFn()
				return changedAfter, nil
			},
			time.Millisecond, time.Millisecond,
		)
		if res.OK || res.SoftUnchanged {
			t.Fatalf("cancel during click capture must fail closed, got %+v", res)
		}
	})
	t.Run("epoch_revoked_during_click_capture", func(t *testing.T) {
		var revoked atomic.Bool
		var captured atomic.Bool
		res := runClassicPostVerifierEx(
			context.Background(), before, sameAfter, clickAct,
			func() bool { return !revoked.Load() },
			func() bool {
				if captured.Load() {
					t.Fatal("obsHealthy must not run after epoch revocation during capture")
				}
				return true
			},
			func(context.Context) (domain.ObservationSnapshot, error) {
				captured.Store(true)
				revoked.Store(true)
				return changedAfter, nil
			},
			time.Millisecond, time.Millisecond,
		)
		if res.OK || res.SoftUnchanged || res.Detail != "execution epoch revoked during post-action verification" {
			t.Fatalf("epoch revoke during click capture must fail closed with exact reason, got %+v", res)
		}
	})
}
