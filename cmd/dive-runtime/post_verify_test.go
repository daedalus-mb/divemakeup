package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"runtime"
	"strings"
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

func makeWave11ScrollJPEG(t *testing.T, shiftX, shiftY int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 360, 360))
	for y := 0; y < 360; y++ {
		for x := 0; x < 360; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 248, G: 248, B: 252, A: 255})
		}
	}
	bands := []struct {
		y, h int
		c    color.RGBA
	}{
		{y: 45, h: 14, c: color.RGBA{R: 20, G: 20, B: 40, A: 255}},
		{y: 90, h: 10, c: color.RGBA{R: 190, G: 30, B: 30, A: 255}},
		{y: 140, h: 20, c: color.RGBA{R: 30, G: 90, B: 210, A: 255}},
		{y: 200, h: 12, c: color.RGBA{R: 20, G: 130, B: 50, A: 255}},
		{y: 260, h: 18, c: color.RGBA{R: 110, G: 40, B: 170, A: 255}},
	}
	for _, b := range bands {
		for y := b.y + shiftY; y < b.y+b.h+shiftY; y++ {
			if y < 0 || y >= 360 {
				continue
			}
			for x := 40 + shiftX; x < 320+shiftX; x++ {
				if x < 0 || x >= 360 {
					continue
				}
				img.SetRGBA(x, y, b.c)
			}
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestWave11ScrollPostVerifyAndMultiTileRotationMapping(t *testing.T) {
	beforeFrame := makeWave11ScrollJPEG(t, 0, 0)
	afterDown := makeWave11ScrollJPEG(t, 0, -36)
	before := basePostVerifyObs(beforeFrame)

	// 1. Verified scroll down (DeltaY < 0, pixels shift UP -36).
	if ok, reason := verifyClassicPostActionWithPolicy(before, basePostVerifyObs(afterDown), domain.Action{
		Kind:   domain.ActionScroll,
		DeltaY: -360,
	}, true); !ok || !strings.Contains(reason, "9-line scroll direction verified") {
		t.Fatalf("expected verified 9-line scroll, got ok=%v reason=%q", ok, reason)
	}

	// 2. Reversed scroll MUST fail closed even though pixels/digest/window title changed!
	reversedAfter := basePostVerifyObs(afterDown)
	reversedAfter.ActiveWindow.Title = "Changed Title"
	reversedAfter.TargetRegionDigest = "new-digest"
	before.TargetRegionDigest = "old-digest"
	if ok, reason := verifyClassicPostActionWithPolicy(before, reversedAfter, domain.Action{
		Kind:   domain.ActionScroll,
		DeltaY: 360, // Requested UP, pixels moved UP (opposite!)
	}, true); ok || !strings.Contains(reason, "opposite") {
		t.Fatalf("reversed scroll MUST fail closed before window/digest checks, got ok=%v reason=%q", ok, reason)
	}

	// 3. Static scroll with window title/caret change MUST still fail closed!
	staticAfter := basePostVerifyObs(beforeFrame)
	staticAfter.ActiveWindow.Title = "Clock Tick"
	if ok, reason := verifyClassicPostActionWithPolicy(before, staticAfter, domain.Action{
		Kind:   domain.ActionScroll,
		DeltaY: -360,
	}, true); ok || !strings.Contains(reason, "no directional content displacement") {
		t.Fatalf("static scroll must fail closed even if window metadata changed, got ok=%v reason=%q", ok, reason)
	}

	// 4. Low-contrast blank surface fails closed when expectScreenshots=true.
	blank := makePostVerifyJPEG(t, 360, 360, nil)
	if ok, reason := verifyClassicPostActionWithPolicy(basePostVerifyObs(blank), basePostVerifyObs(blank), domain.Action{
		Kind:   domain.ActionScroll,
		DeltaY: -360,
	}, true); ok || reason != "scroll direction inconclusive on low-contrast surface" {
		t.Fatalf("low-contrast scroll unexpected: ok=%v reason=%q", ok, reason)
	}

	// 5. Multi-tile Retina 2x + 90-degree rotated CompositionLayout mapping.
	physical := domain.DesktopUsesPhysicalCoords(runtime.GOOS)
	obs := basePostVerifyObs(beforeFrame)
	obs.Layout = domain.CompositionLayout{
		TopologyRevision: 1,
		EncodedSize:      domain.Size{Width: 1600, Height: 600},
		Tiles: []domain.DisplayTransform{
			{
				DisplayID:          "d1",
				Authorized:         true,
				TileRect:           domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
				UnrotatedPanelSize: domain.Size{Width: 1600, Height: 1200},
				CropRect:           domain.Rect{X: 0, Y: 0, Width: 1600, Height: 1200},
				PhysicalBounds:     domain.Rect{X: 0, Y: 0, Width: 1600, Height: 1200},
				LogicalBounds:      domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
				ScaleFactor:        2.0,
				RotationDegrees:    0,
			},
			{
				DisplayID:          "d2",
				Authorized:         true,
				TileRect:           domain.Rect{X: 800, Y: 0, Width: 600, Height: 600},
				UnrotatedPanelSize: domain.Size{Width: 1200, Height: 1200},
				CropRect:           domain.Rect{X: 0, Y: 0, Width: 1200, Height: 1200},
				PhysicalBounds:     domain.Rect{X: 1600, Y: 0, Width: 1200, Height: 1200},
				LogicalBounds:      domain.Rect{X: 800, Y: 0, Width: 600, Height: 600},
				ScaleFactor:        2.0,
				RotationDegrees:    90,
			},
		},
	}
	var pt domain.Point
	if physical {
		pt = domain.Point{X: 2200, Y: 600} // Center of d2 physical
	} else {
		pt = domain.Point{X: 1100, Y: 300} // Center of d2 logical
	}
	px, py, ok := mapDesktopPointToFramePx(pt, obs, image.Rect(0, 0, 1600, 600))
	if !ok || px != 1100 || py != 300 {
		t.Fatalf("multi-tile rotated mapping got (%d,%d,ok=%v), want (1100,300,true)", px, py, ok)
	}
}

func TestWave11FallbackConsentAndServiceTierScoping(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderQwen
	cfg.Provider.OpenAIServiceTier = "priority"
	cfg.Fallback.Enabled = true
	cfg.Fallback.FallbackProvider = config.ProviderGemini
	cfg.Fallback.FallbackModel = "gemini-2.5-flash"
	cfg.Privacy.GrantAIProviderConsent("qwen:screen")

	sec := config.NewMemorySecretStore()
	_ = sec.Set(config.SecretKeyGeminiAPIKey, []byte("sk-gemini-fb"))
	primary := resolvedClassicPlanner{
		Protocol: config.CustomProtocolOpenAI,
		Endpoint: "https://dashscope.aliyuncs.com/compatible-mode/v1/chat/completions",
		Model:    "qwen3.5-plus",
		Source:   "vendor_fallback",
	}
	fb, ok := resolveClassicFallbackPlanner(cfg, primary, sec)
	if !ok || fb.Model != "gemini-2.5-flash" || fb.ServiceTier != "" {
		t.Fatalf("unexpected fallback resolution: ok=%v fb=%+v", ok, fb)
	}
	// Fallback Gemini MUST NOT inherit Qwen's qwen:screen consent!
	if shouldSendPlannerImages(cfg, fb, "vlm_only") {
		t.Fatal("fallback Gemini without gemini:screen MUST NOT upload screenshots")
	}
	cfg.Privacy.GrantAIProviderConsent("gemini:screen")
	if !shouldSendPlannerImages(cfg, fb, "vlm_only") {
		t.Fatal("fallback Gemini with gemini:screen MUST allow screenshots")
	}

	// OpenAIServiceTier applies strictly to official OpenAI endpoints.
	if got := openAIServiceTierForEndpoint(cfg, "https://api.openai.com/v1/responses", config.CustomProtocolOpenAIResponses); got != "priority" {
		t.Fatalf("official OpenAI endpoint tier = %q, want priority", got)
	}
	if got := openAIServiceTierForEndpoint(cfg, "https://api.deepseek.com/v1/chat/completions", config.CustomProtocolOpenAI); got != "" {
		t.Fatalf("non-OpenAI endpoint must not receive service_tier, got %q", got)
	}
}

func TestCrossReviewPart2FallbackMockKeyReuseProgressCostAndLargeJump(t *testing.T) {
	// 1. Default FallbackProvider=ProviderMock + FallbackModel enables same-endpoint secondary model fallback
	// and safely reuses primary's origin-matched API key on custom/CLI endpoints where VendorFallbackSecretKeyForURL is "".
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderCustom
	cfg.Provider.CustomBaseURL = "https://gateway.example.invalid/v1"
	cfg.Provider.CustomModel = "primary-model"
	cfg.Fallback.Enabled = true
	// Default FallbackProvider is ProviderMock.
	cfg.Fallback.FallbackProvider = config.ProviderMock
	cfg.Fallback.FallbackModel = "backup-model"
	primary := resolvedClassicPlanner{
		Protocol: config.CustomProtocolOpenAI,
		Endpoint: "https://gateway.example.invalid/v1/chat/completions",
		Model:    "primary-model",
		APIKey:   []byte("sk-origin-matched"),
		Source:   "cli",
	}
	fb, ok := resolveClassicFallbackPlanner(cfg, primary, nil)
	if !ok || fb.Endpoint != primary.Endpoint || fb.Model != "backup-model" || string(fb.APIKey) != "sk-origin-matched" {
		t.Fatalf("expected same-endpoint ProviderMock fallback reusing key, got ok=%v fb=%+v", ok, fb)
	}
	// Zeroing fallback key copy must NOT zero primary's slice.
	config.ZeroBytes(fb.APIKey)
	if string(primary.APIKey) != "sk-origin-matched" {
		t.Fatal("fallback APIKey aliased primary APIKey backing array")
	}

	// Empty FallbackModel with ProviderMock must stay disabled.
	cfg.Fallback.FallbackModel = ""
	if _, ok := resolveClassicFallbackPlanner(cfg, primary, nil); ok {
		t.Fatal("ProviderMock fallback with empty model must return false")
	}

	// 2. ProviderCustom matching active primary on custom URL reuses origin-matched key when secret store is empty.
	cfg.Fallback.FallbackProvider = config.ProviderCustom
	cfg.Fallback.FallbackModel = "custom-backup"
	fbCustom, ok := resolveClassicFallbackPlanner(cfg, primary, nil)
	if !ok || fbCustom.Model != "custom-backup" || string(fbCustom.APIKey) != "sk-origin-matched" {
		t.Fatalf("expected same-origin ProviderCustom fallback key reuse, got ok=%v fb=%+v", ok, fbCustom)
	}

	// 3. Large scroll jump (unmatched beyond maxLag with substantial frame change) verifies true.
	beforeJump := makeWave11ScrollJPEG(t, 0, 0)
	blankAfter := makePostVerifyJPEG(t, 360, 360, nil)
	if ok, reason := verifyClassicPostActionWithPolicy(basePostVerifyObs(beforeJump), basePostVerifyObs(blankAfter), domain.Action{
		Kind:   domain.ActionScroll,
		DeltaY: -720,
	}, true); !ok || reason != "post-action large scroll jump confirmed" {
		t.Fatalf("large scroll jump expected verified, got ok=%v reason=%q", ok, reason)
	}
}
