package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
)

func makePostVerifyJPEG(t *testing.T, w, h int, mutate func(img *image.RGBA)) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 235, G: 235, B: 240, A: 255})
		}
	}
	if mutate != nil {
		mutate(img)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func basePostVerifyObs(frame []byte) domain.ObservationSnapshot {
	return domain.ObservationSnapshot{
		ObservationID: "obs",
		EncodedJPEG:   frame,
		ActiveWindow: domain.WindowIdentity{
			WindowID:             "win-browser",
			PID:                  100,
			ProcessStartUnixNano: 1000,
			AppID:                "com.apple.Safari",
			Title:                "Start Page",
			Bounds:               domain.Rect{X: 0, Y: 0, Width: 320, Height: 240},
		},
	}
}

func TestV078VerifyClassicPostAction(t *testing.T) {
	baseFrame := makePostVerifyJPEG(t, 320, 240, nil)
	before := basePostVerifyObs(baseFrame)

	// (a) Self-polluted after frame MUST fail closed.
	polluted := basePostVerifyObs(baseFrame)
	polluted.SelfPolluted = true
	if ok, _ := verifyClassicPostAction(before, polluted, domain.Action{Kind: domain.ActionOpenURL, Text: "https://google.com"}); ok {
		t.Fatal("self-polluted after frame must return false")
	}

	// (b) Intra-window Cmd+L -> text "https://google.com" -> press "return" verifies cleanly without aborting Step 1.
	sameAfter := basePostVerifyObs(baseFrame)
	for _, act := range []domain.Action{
		{Kind: domain.ActionHotkey, Keys: []string{"command", "l"}},
		{Kind: domain.ActionText, Text: "https://google.com"},
		{Kind: domain.ActionPress, Keys: []string{"return"}},
	} {
		if ok, reason := verifyClassicPostAction(before, sameAfter, act); !ok {
			t.Fatalf("intra-window action %+v falsely aborted: %s", act, reason)
		}
	}

	// (c) Pointer click changing local button state verifies true.
	clickedFrame := makePostVerifyJPEG(t, 320, 240, func(img *image.RGBA) {
		for y := 100; y < 124; y++ {
			for x := 120; x < 180; x++ {
				img.SetRGBA(x, y, color.RGBA{R: 37, G: 99, B: 235, A: 255})
			}
		}
	})
	if ok, reason := verifyClassicPostAction(before, basePostVerifyObs(clickedFrame), domain.Action{
		Kind:        domain.ActionClick,
		TargetPoint: domain.Point{X: 150, Y: 112},
	}); !ok {
		t.Fatalf("local button visual change must verify true, got reason=%s", reason)
	}

	// Pointer click with only tiny <=4px caret blink noise & no global change returns false.
	caretFrame := makePostVerifyJPEG(t, 320, 240, func(img *image.RGBA) {
		for y := 100; y < 118; y++ {
			for x := 150; x < 152; x++ {
				img.SetRGBA(x, y, color.RGBA{R: 10, G: 10, B: 10, A: 255})
			}
		}
	})
	if ok, _ := verifyClassicPostAction(before, basePostVerifyObs(caretFrame), domain.Action{
		Kind:        domain.ActionClick,
		TargetPoint: domain.Point{X: 150, Y: 112},
	}); ok {
		t.Fatal("tiny 2px caret blink alone should not verify a pointer click")
	}

	// (d) open_url and open_app verify true.
	for _, act := range []domain.Action{
		{Kind: domain.ActionOpenURL, Text: "https://google.com"},
		{Kind: domain.ActionOpenApp, Text: "Safari"},
	} {
		if ok, reason := verifyClassicPostAction(before, sameAfter, act); !ok {
			t.Fatalf("action %s must verify true, got reason=%s", act.Kind, reason)
		}
	}

	// Window bounds change alone verifies true.
	resized := basePostVerifyObs(baseFrame)
	resized.ActiveWindow.Bounds.Width = 640
	if ok, _ := verifyClassicPostAction(before, resized, domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 10, Y: 10}}); !ok {
		t.Fatal("window bounds change must verify true")
	}

	// Missing after.EncodedJPEG when before.EncodedJPEG was present MUST fail closed.
	missingAfter := basePostVerifyObs(nil)
	if ok, reason := verifyClassicPostAction(before, missingAfter, domain.Action{Kind: domain.ActionOpenURL, Text: "https://google.com"}); ok || reason != "post-action screenshot missing" {
		t.Fatalf("missing after screenshot must fail closed, got ok=%v reason=%q", ok, reason)
	}

	// Missing screenshots in both before & after (ax_only / budget-capped) verify true.
	noImgBefore := basePostVerifyObs(nil)
	noImgAfter := basePostVerifyObs(nil)
	if ok, _ := verifyClassicPostAction(noImgBefore, noImgAfter, domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 10, Y: 10}}); !ok {
		t.Fatal("omitted screenshots should accept submitted action and rely on subsequent observation")
	}
}

func TestV078ConfigPlannerRemoteAndOpenRouterUpstreamConsent(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Planner.Enabled = true
	cfg.Planner.SendImage = true

	// Remote Gemini config.planner requires gemini:screen consent.
	gemRes := resolvedClassicPlanner{Source: "config.planner", Endpoint: "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions", Model: "gemini-3.5-flash-lite"}
	if shouldSendPlannerImages(cfg, gemRes, "vlm_only") {
		t.Fatal("remote config.planner Gemini without gemini:screen MUST stay blocked")
	}
	cfg.Privacy.GrantAIProviderConsent("gemini:screen")
	if !shouldSendPlannerImages(cfg, gemRes, "vlm_only") {
		t.Fatal("remote config.planner Gemini with gemini:screen MUST allow screenshots")
	}

	// OpenRouter config.planner with google/gemini-2.5-flash requires BOTH openrouter:screen AND google:screen.
	orCfg := config.DefaultConfig()
	orCfg.Planner.Enabled = true
	orCfg.Planner.SendImage = true
	orRes := resolvedClassicPlanner{Source: "config.planner", Endpoint: "https://openrouter.ai/api/v1/chat/completions", Model: "google/gemini-2.5-flash"}
	orCfg.Privacy.GrantAIProviderConsent("openrouter:screen")
	if shouldSendPlannerImages(orCfg, orRes, "vlm_only") {
		t.Fatal("OpenRouter google/gemini-2.5-flash without google:screen MUST stay blocked")
	}
	orCfg.Privacy.GrantAIProviderConsent("google:screen")
	if !shouldSendPlannerImages(orCfg, orRes, "vlm_only") {
		t.Fatal("OpenRouter google/gemini-2.5-flash with both openrouter:screen and google:screen MUST allow screenshots")
	}

	// OpenRouter meta-router openrouter/free requires BOTH openrouter:screen AND openrouter-auto:screen.
	autoCfg := config.DefaultConfig()
	autoCfg.Planner.Enabled = true
	autoCfg.Planner.SendImage = true
	autoRes := resolvedClassicPlanner{Source: "config.planner", Endpoint: "https://openrouter.ai/api/v1/chat/completions", Model: "openrouter/free"}
	autoCfg.Privacy.GrantAIProviderConsent("openrouter:screen")
	if shouldSendPlannerImages(autoCfg, autoRes, "vlm_only") {
		t.Fatal("OpenRouter openrouter/free without openrouter-auto:screen MUST stay blocked")
	}
	autoCfg.Privacy.GrantAIProviderConsent("openrouter-auto:screen")
	if !shouldSendPlannerImages(autoCfg, autoRes, "vlm_only") {
		t.Fatal("OpenRouter openrouter/free with both openrouter:screen and openrouter-auto:screen MUST allow screenshots")
	}

	// OpenRouter mistralai/pixtral-large requires BOTH openrouter:screen AND mistralai:screen.
	misCfg := config.DefaultConfig()
	misCfg.Planner.Enabled = true
	misCfg.Planner.SendImage = true
	misRes := resolvedClassicPlanner{Source: "config.planner", Endpoint: "https://openrouter.ai/api/v1/chat/completions", Model: "mistralai/pixtral-large"}
	misCfg.Privacy.GrantAIProviderConsent("openrouter:screen")
	if shouldSendPlannerImages(misCfg, misRes, "vlm_only") {
		t.Fatal("OpenRouter mistralai/pixtral-large without mistralai:screen MUST stay blocked")
	}
	misCfg.Privacy.GrantAIProviderConsent("mistralai:screen")
	if !shouldSendPlannerImages(misCfg, misRes, "vlm_only") {
		t.Fatal("OpenRouter mistralai/pixtral-large with both openrouter:screen and mistralai:screen MUST allow screenshots")
	}
}
