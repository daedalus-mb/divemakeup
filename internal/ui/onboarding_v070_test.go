package ui

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/buildflags"
	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
)

func TestOnboardingV070_WindowOptionsAndPlatformDefaults(t *testing.T) {
	langSig := mygoui.NewSignal(LangZH)
	st := NewOnboardingUIState(langSig, control.DefaultOnboardingState(), control.PermissionSnapshot{})
	opts := OnboardingWindowOptions(st)
	if opts.Width != 720 || opts.Height != 620 {
		t.Fatalf("expected Onboarding window 720x620, got %dx%d", opts.Width, opts.Height)
	}
	if opts.CornerRadius != 0 {
		t.Fatalf("expected standard titled window CornerRadius=0, got %d", opts.CornerRadius)
	}
	if opts.Vibrancy != mygo.VibrancyNone {
		t.Fatalf("expected standard titled window Vibrancy=VibrancyNone, got %v", opts.Vibrancy)
	}
	if st.ChooseAICard.Get() != "multi_platform" {
		t.Fatalf("expected default ChooseAICard='multi_platform', got %q", st.ChooseAICard.Get())
	}
	if st.SelectedPlatform.Get() != config.PlatformBailian {
		t.Fatalf("expected ZH default platform %q, got %q", config.PlatformBailian, st.SelectedPlatform.Get())
	}
	if st.SelectedModel.Get() != "qwen3.8-omni-flash-realtime" {
		t.Fatalf("expected ZH default model 'qwen3.8-omni-flash-realtime', got %q", st.SelectedModel.Get())
	}
	wantDefaultLocal := "embedded"
	if buildflags.DisableExternalRuntimeDownload || buildflags.IsStoreBuild() {
		wantDefaultLocal = "ollama"
	}
	if st.SelectedLocalBackend.Get() != wantDefaultLocal || st.SelectedLocalModel.Get() != "qwen3-vl:4b" {
		t.Fatalf("expected default local %s/qwen3-vl:4b, got %q/%q", wantDefaultLocal, st.SelectedLocalBackend.Get(), st.SelectedLocalModel.Get())
	}

	stTW := NewOnboardingUIState(mygoui.NewSignal(LangZHTW), control.DefaultOnboardingState(), control.PermissionSnapshot{})
	if stTW.SelectedPlatform.Get() != config.PlatformBailian {
		t.Fatalf("expected zh-TW default platform %q, got %q", config.PlatformBailian, stTW.SelectedPlatform.Get())
	}

	for _, lang := range []Language{LangEN, LangJA, LangDE, LangKO, LangES, LangFR} {
		stOther := NewOnboardingUIState(mygoui.NewSignal(lang), control.DefaultOnboardingState(), control.PermissionSnapshot{})
		if stOther.SelectedPlatform.Get() != config.PlatformOpenRouter {
			t.Fatalf("expected %s default multi-platform %q, got %q", lang, config.PlatformOpenRouter, stOther.SelectedPlatform.Get())
		}
		if stOther.SelectedModel.Get() != "openrouter/free" {
			t.Fatalf("expected %s default model 'openrouter/free', got %q", lang, stOther.SelectedModel.Get())
		}
	}
}

func TestOnboardingV070_Step1WelcomeSandboxAndPreviewCycle(t *testing.T) {
	mygoui.TakeTurn(t)
	langSig := mygoui.NewSignal(LangEN)
	st := NewOnboardingUIState(langSig, control.OnboardingState{Step: control.OnboardingStepWelcome}, control.PermissionSnapshot{})
	sandboxClicks := 0
	st.OnTrySandbox = func() { sandboxClicks++ }

	tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 620)
	defer tt.Close()
	tt.Frame()

	if !tt.HasText("Export 2x transparent PNG") {
		t.Fatalf("expected initial Welcome preview card, texts=%v", tt.Texts())
	}
	if err := tt.Click("Try 3s Offline Sandbox"); err != nil {
		t.Fatalf("click Try 3s Offline Sandbox: %v", err)
	}
	if sandboxClicks != 1 {
		t.Fatalf("expected OnTrySandbox called once, got %d", sandboxClicks)
	}

	// Auto-cycle advances after 3.2s when ReduceMotion is false.
	tt.Advance(3300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("Add noise suppression to OBS mic") {
		t.Fatalf("expected Welcome preview card to cycle to item 2, texts=%v", tt.Texts())
	}
	tt.Advance(3300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("Where is this sheet over budget?") {
		t.Fatalf("expected Welcome preview card to cycle to item 3, texts=%v", tt.Texts())
	}

	// Under ReduceMotion, card stays calmly on item 1.
	st.ReduceMotion.Set(true)
	tt.Frame()
	if !tt.HasText("Export 2x transparent PNG") {
		t.Fatalf("expected ReduceMotion to hold preview card on item 1, texts=%v", tt.Texts())
	}
	tt.Advance(4000 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("Export 2x transparent PNG") {
		t.Fatalf("expected ReduceMotion to prevent auto-cycling, texts=%v", tt.Texts())
	}
}

func TestOnboardingV070_Step2ChooseAI_2Plus2AndDynamicCTA(t *testing.T) {
	mygoui.TakeTurn(t)
	langSig := mygoui.NewSignal(LangZH)
	st := NewOnboardingUIState(langSig, control.OnboardingState{Step: control.OnboardingStepProviderSetup}, control.PermissionSnapshot{})
	storeOff := false
	st.storeModeForTest = &storeOff

	tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 620)
	defer tt.Close()
	tt.Frame()

	// ZH defaults to Multi-model AI platform (Bailian).
	if !tt.HasText("选择你的 AI") || !tt.HasText("多模型 AI 平台") || !tt.HasText("继续配置多模型平台") {
		t.Fatalf("expected ZH 2+2 Choose AI defaulting to multi_platform, texts=%v", tt.Texts())
	}
	// Verify symmetric 2+2 geometry.
	topL, ok1 := tt.Find("多模型 AI 平台")
	topR, ok2 := tt.Find("连接已有订阅 CLI")
	botL, ok3 := tt.Find("使用本地大模型")
	botR, ok4 := tt.Find("使用 API 密钥")
	if !ok1 || !ok2 || !ok3 || !ok4 {
		t.Fatalf("missing 2+2 cards: ok=(%v,%v,%v,%v) texts=%v", ok1, ok2, ok3, ok4, tt.Texts())
	}
	if math.Abs(float64(topL.W-topR.W)) > 1.5 || math.Abs(float64(topL.H-topR.H)) > 1.5 {
		t.Fatalf("top row cards not symmetric: left=%.1fx%.1f right=%.1fx%.1f", topL.W, topL.H, topR.W, topR.H)
	}
	if math.Abs(float64(botL.W-botR.W)) > 1.5 || math.Abs(float64(botL.H-botR.H)) > 1.5 {
		t.Fatalf("bottom row cards not symmetric: left=%.1fx%.1f right=%.1fx%.1f", botL.W, botL.H, botR.W, botR.H)
	}
	if !(topL.Y < botL.Y && topR.Y < botR.Y && topL.H > botL.H) {
		t.Fatalf("expected 2 tall top cards above 2 compact bottom cards: topL=%+v botL=%+v", topL, botL)
	}

	// Click each card and verify dynamic CTA label updates.
	cardCases := []struct {
		cardTitle string
		wantCard  string
		wantCTA   string
	}{
		{"使用本地大模型", "local", "继续配置本地模型"},
		{"使用 API 密钥", "apikey", "继续粘贴 API 密钥"},
		{"连接已有订阅 CLI", "cli", "继续连接 CLI"},
		{"多模型 AI 平台", "multi_platform", "继续配置多模型平台"},
	}
	for _, tc := range cardCases {
		if err := tt.Click(tc.cardTitle); err != nil {
			t.Fatalf("click card %q: %v", tc.cardTitle, err)
		}
		tt.Frame()
		if st.ChooseAICard.Get() != tc.wantCard {
			t.Fatalf("card click %q: got ChooseAICard=%q want %q", tc.cardTitle, st.ChooseAICard.Get(), tc.wantCard)
		}
		if !tt.HasText(tc.wantCTA) {
			t.Fatalf("card click %q: missing CTA %q, texts=%v", tc.cardTitle, tc.wantCTA, tt.Texts())
		}
	}

	// Verify CTA routing resets out-of-group platform & model draft cleanly.
	st.SelectedPlatform.Set(config.PlatformDoubao)
	st.SelectedModel.Set("1.3.0.0")
	st.CustomModelDraft.Set("custom-old")
	if err := tt.Click("继续配置多模型平台"); err != nil {
		t.Fatalf("click multi_platform CTA: %v", err)
	}
	tt.Frame()
	if st.ChooseAISubview.Get() != "multi_platform" || st.SelectedPlatform.Get() != config.PlatformBailian ||
		st.SelectedModel.Get() != "qwen3.8-omni-flash-realtime" || st.CustomModelDraft.Get() != "" {
		t.Fatalf("unexpected multi_platform routing state: sub=%q plat=%q model=%q custom=%q",
			st.ChooseAISubview.Get(), st.SelectedPlatform.Get(), st.SelectedModel.Get(), st.CustomModelDraft.Get())
	}

	// Return to grid and test apikey routing from out-of-group Bailian -> Gemini.
	st.ChooseAISubview.Set("")
	st.ChooseAICard.Set("apikey")
	st.SelectedPlatform.Set(config.PlatformBailian)
	st.CustomModelDraft.Set("stale")
	tt.Frame()
	if err := tt.Click("继续粘贴 API 密钥"); err != nil {
		t.Fatalf("click apikey CTA: %v", err)
	}
	tt.Frame()
	if st.ChooseAISubview.Get() != "apikey" || st.SelectedPlatform.Get() != config.PlatformGemini ||
		st.SelectedModel.Get() != "gemini-4-live" || st.CustomModelDraft.Get() != "" {
		t.Fatalf("unexpected apikey routing state: sub=%q plat=%q model=%q custom=%q",
			st.ChooseAISubview.Get(), st.SelectedPlatform.Get(), st.SelectedModel.Get(), st.CustomModelDraft.Get())
	}

	// CLI CTA enters cli subview and invokes OnDiscoverCLI.
	discoverCalls := 0
	st.OnDiscoverCLI = func(bool) { discoverCalls++ }
	st.ChooseAISubview.Set("")
	st.ChooseAICard.Set("cli")
	tt.Frame()
	if err := tt.Click("继续连接 CLI"); err != nil {
		t.Fatalf("click cli CTA: %v", err)
	}
	if st.ChooseAISubview.Get() != "cli" || discoverCalls != 1 {
		t.Fatalf("expected cli subview + OnDiscoverCLI once, got sub=%q calls=%d", st.ChooseAISubview.Get(), discoverCalls)
	}

	// Switch back to grid and change language ZH -> EN -> SelectedPlatform auto-syncs Bailian -> OpenRouter.
	st.ChooseAISubview.Set("")
	st.ChooseAICard.Set("multi_platform")
	st.SelectedPlatform.Set(config.PlatformBailian)
	tt.Frame()
	langSig.Set(LangEN)
	tt.Frame()
	if !tt.HasText("Choose your AI") || !tt.HasText("Multi-model AI platform") || !tt.HasText("Continue with multi-model platform") {
		t.Fatalf("expected EN 2+2 grid, texts=%v", tt.Texts())
	}
	if st.SelectedPlatform.Get() != config.PlatformOpenRouter || st.SelectedModel.Get() != "openrouter/free" {
		t.Fatalf("expected auto-sync to OpenRouter/openrouter/free on EN switch, got %q/%q", st.SelectedPlatform.Get(), st.SelectedModel.Get())
	}

	// Store mode hides CLI subprocesses and presents Cloud Direct / Custom Gateway instead.
	storeOn := true
	st.storeModeForTest = &storeOn
	st.ChooseAICard.Set("cli")
	tt.Frame()
	allText := strings.Join(tt.Texts(), " | ")
	if !strings.Contains(allText, "Cloud Direct / Custom Gateway") || !strings.Contains(allText, "Continue with cloud / gateway") {
		t.Fatalf("expected Store mode cloud card & CTA, got %s", allText)
	}
	for _, forbidden := range []string{"CLI", "Codex", "Claude Code", "AGY"} {
		if strings.Contains(allText, forbidden) {
			t.Fatalf("Store mode MUST NOT mention %q, got %s", forbidden, allText)
		}
	}
	if err := tt.Click("Continue with cloud / gateway"); err != nil {
		t.Fatalf("click Store cloud CTA: %v", err)
	}
	tt.Frame()
	if st.ChooseAISubview.Get() != "apikey" || st.SelectedPlatform.Get() != config.PlatformGemini {
		t.Fatalf("expected Store cloud CTA -> apikey/gemini, got sub=%q plat=%q", st.ChooseAISubview.Get(), st.SelectedPlatform.Get())
	}
}

func TestOnboardingV070_Step2APIKeySubview_All10PlatformsModelsAndPrefixHint(t *testing.T) {
	mygoui.TakeTurn(t)
	langSig := mygoui.NewSignal(LangEN)
	st := NewOnboardingUIState(langSig, control.OnboardingState{Step: control.OnboardingStepProviderSetup}, control.PermissionSnapshot{})
	st.ChooseAISubview.Set("multi_platform")
	st.SelectedPlatform.Set(config.PlatformBailian)
	st.SelectedModel.Set("qwen3.8-omni-flash-realtime")

	var gotPlatform config.PlatformID
	var gotPrimary, gotSecondary, gotRegion, gotWS, gotCustomURL, gotModel string
	verifyCalls := 0
	st.OnVerifyAndApplyPlatformWithModel = func(p config.PlatformID, k1, k2, reg, ws, url, model string) {
		verifyCalls++
		gotPlatform = p
		gotPrimary = k1
		gotSecondary = k2
		gotRegion = reg
		gotWS = ws
		gotCustomURL = url
		gotModel = model
	}

	tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 620)
	defer tt.Close()
	tt.Frame()

	// multi_platform initially displays 5 multi-model platforms and realtime role label for Bailian.
	if !tt.HasText("Primary realtime model") || !tt.HasText("qwen3.8-omni-flash-realtime") {
		t.Fatalf("expected Bailian realtime role & presets, texts=%v", tt.Texts())
	}
	for _, id := range config.MultiModelPlatformIDs() {
		if !tt.HasText(platformDisplayLabel(id, LangEN)) {
			t.Fatalf("missing multi-model platform pill %q", id)
		}
	}
	if tt.HasText(platformDisplayLabel(config.PlatformDoubao, LangEN)) {
		t.Fatalf("single-vendor platform Doubao should be hidden before expanding all 11")
	}

	// Clicking a model preset updates SelectedModel and clears CustomModelDraft.
	st.CustomModelDraft.Set("temp-custom")
	tt.Frame()
	if err := tt.Click("qwen3.5-omni-flash-realtime"); err != nil {
		r, ok := tt.Find("qwen3.5-omni-flash-realtime")
		cmR, cmOK := tt.Find(v070For(LangEN).OnbCustomModelLabel)
		t.Fatalf("click qwen preset (rect=%+v ok=%v customRect=%+v cmOK=%v): %v", r, ok, cmR, cmOK, err)
	}
	tt.Frame()
	if st.SelectedModel.Get() != "qwen3.5-omni-flash-realtime" || st.CustomModelDraft.Get() != "" {
		t.Fatalf("expected preset click to update SelectedModel and clear custom draft, got %q/%q", st.SelectedModel.Get(), st.CustomModelDraft.Get())
	}

	// Expand all 11 platforms from config.PlatformCatalog().
	if err := tt.Click("Show all 11 platforms"); err != nil {
		t.Fatalf("click Show all 11 platforms: %v", err)
	}
	tt.Frame()
	cat := config.PlatformCatalog()
	if len(cat) != 11 {
		t.Fatalf("expected 11 canonical platforms, got %d", len(cat))
	}
	for _, spec := range cat {
		lbl := platformDisplayLabel(spec.ID, LangEN)
		if !tt.HasText(lbl) {
			t.Fatalf("missing platform pill %q (%s), texts=%v", lbl, spec.ID, tt.Texts())
		}
	}

	// Soft advisory prefix hint works without blocking or leaking raw secret suffix.
	canary := "sk-sp-canarySECRET999"
	st.APIKeyDraft.Set(canary)
	tt.Frame()
	allText := strings.Join(tt.Texts(), " | ")
	if !strings.Contains(allText, "sk-sp-") {
		t.Fatalf("expected soft prefix hint for sk-sp-, texts=%s", allText)
	}
	if strings.Contains(allText, "canarySECRET999") {
		t.Fatalf("LEAK: raw secret suffix appeared in UI text: %s", allText)
	}

	// Switching platform to OpenRouter resets SelectedModel to openrouter/free, clears custom draft, and updates role label.
	st.CustomModelDraft.Set("qwen-custom-override")
	if err := tt.Click(platformDisplayLabel(config.PlatformOpenRouter, LangEN)); err != nil {
		t.Fatalf("select OpenRouter pill: %v", err)
	}
	tt.Frame()
	if st.SelectedModel.Get() != "openrouter/free" || st.CustomModelDraft.Get() != "" {
		t.Fatalf("expected switching platform to reset model & custom draft, got %q/%q", st.SelectedModel.Get(), st.CustomModelDraft.Get())
	}
	if !tt.HasText("Primary vision & planner model") {
		t.Fatalf("expected vision & planner role label for OpenRouter, texts=%v", tt.Texts())
	}

	// Select Volcengine Doubao -> honest 2-key split!
	if err := tt.Click(platformDisplayLabel(config.PlatformDoubao, LangEN)); err != nil {
		t.Fatalf("select Doubao pill: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Volcengine Voice Realtime Key") || !tt.HasText("Volcengine Ark API Key (optional, vision & planning)") {
		t.Fatalf("expected localized Doubao 2-key labels, texts=%v", tt.Texts())
	}

	st.APIKeyDraft.Set("voice-key-sample")
	st.SecondaryKeyDraft.Set("ark-key-sample")
	st.CustomModelDraft.Set("doubao-custom-v9")
	st.SetActivatedRoles([]string{"Realtime Tutor (WebSocket): 1.3.0.0"})
	st.ProbeStatusText.Set("Verified 1 role")
	tt.Frame()
	if !tt.HasText("Realtime Tutor (WebSocket): 1.3.0.0") {
		t.Fatalf("expected activated role checklist rendered, texts=%v", tt.Texts())
	}
	if err := tt.Click("Verify & Apply"); err != nil {
		t.Fatalf("click Verify & Apply: %v", err)
	}
	if verifyCalls != 1 || gotPlatform != config.PlatformDoubao || gotPrimary != "voice-key-sample" ||
		gotSecondary != "ark-key-sample" || gotModel != "doubao-custom-v9" {
		t.Fatalf("unexpected verify payload: calls=%d p=%q k1=%q k2=%q reg=%q ws=%q url=%q model=%q",
			verifyCalls, gotPlatform, gotPrimary, gotSecondary, gotRegion, gotWS, gotCustomURL, gotModel)
	}

	// Bailian shows region toggle & Workspace ID.
	if err := tt.Click(platformDisplayLabel(config.PlatformBailian, LangEN)); err != nil {
		t.Fatalf("select Bailian pill: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Mainland CN") || !tt.HasText("International") {
		t.Fatalf("expected Bailian cn/intl region pills, texts=%v", tt.Texts())
	}
	if err := tt.Click("International"); err != nil {
		t.Fatalf("click International region: %v", err)
	}
	if st.BailianRegion.Get() != "intl" {
		t.Fatalf("expected BailianRegion='intl', got %q", st.BailianRegion.Get())
	}

	// Legacy callback fallback works when OnVerifyAndApplyPlatformWithModel is nil.
	st.OnVerifyAndApplyPlatformWithModel = nil
	legacyCalls := 0
	var legacyPlatform config.PlatformID
	var legacyURL string
	st.OnVerifyAndApplyPlatform = func(p config.PlatformID, k1, k2, reg, ws, url string) {
		legacyCalls++
		legacyPlatform = p
		legacyURL = url
	}
	if err := tt.Click(platformDisplayLabel(config.PlatformCustomGateway, LangEN)); err != nil {
		t.Fatalf("select Custom Gateway pill: %v", err)
	}
	st.CustomBaseURLDraft.Set("https://example.com/v1")
	tt.Frame()
	if err := tt.Click("Verify & Apply"); err != nil {
		t.Fatalf("click Verify & Apply for custom gateway: %v", err)
	}
	if legacyCalls != 1 || legacyPlatform != config.PlatformCustomGateway || legacyURL != "https://example.com/v1" {
		t.Fatalf("expected legacy callback payload, got calls=%d p=%q url=%q", legacyCalls, legacyPlatform, legacyURL)
	}

	// Collapsing back hides out-of-group platforms again.
	if err := tt.Click("Current group only"); err != nil {
		t.Fatalf("click Current group only: %v", err)
	}
	tt.Frame()
	if st.ShowAllPlatforms.Get() {
		t.Fatalf("expected ShowAllPlatforms=false after collapse")
	}
}

func TestOnboardingV070_Step2Local5BackendsAndCLISubviews(t *testing.T) {
	mygoui.TakeTurn(t)
	langSig := mygoui.NewSignal(LangZH)
	st := NewOnboardingUIState(langSig, control.OnboardingState{Step: control.OnboardingStepProviderSetup}, control.PermissionSnapshot{})
	storeOff := false
	st.storeModeForTest = &storeOff

	// Local subview: 5 backends + embedded progress + custom model override.
	st.ChooseAISubview.Set("local")
	st.LocalDownloadBusy.Set(true)
	st.LocalDownloadPct.Set(42)
	bgClicks := 0
	var probeBackend, probeEP, probeKey string
	var applyBackend, applyEP, applyKey, applyModel string
	st.OnContinueLocalBackground = func() { bgClicks++ }
	st.OnProbeLocalBackend = func(b, ep, key string) {
		probeBackend, probeEP, probeKey = b, ep, key
	}
	st.OnApplyLocalBackend = func(b, ep, key, model string) {
		applyBackend, applyEP, applyKey, applyModel = b, ep, key, model
	}

	tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 620)
	defer tt.Close()
	tt.Frame()

	if buildflags.DisableExternalRuntimeDownload {
		if tt.HasText("内置本机模型") {
			t.Fatalf("MAS/disabled-download build must hide embedded backend pill, texts=%v", tt.Texts())
		}
		for _, lbl := range []string{"Ollama", "LM Studio", "Lemonade", "oMLX"} {
			if !tt.HasText(lbl) {
				t.Fatalf("missing local backend pill %q, texts=%v", lbl, tt.Texts())
			}
		}
		if !tt.HasText("后台下载并继续") {
			t.Fatalf("expected continue button while download busy flag set, texts=%v", tt.Texts())
		}
		if err := tt.Click("后台下载并继续"); err != nil {
			t.Fatalf("click continue while downloading: %v", err)
		}
		if bgClicks != 1 {
			t.Fatalf("expected OnContinueLocalBackground called once, got %d", bgClicks)
		}
	} else {
		for _, lbl := range []string{"内置本机模型", "Ollama", "LM Studio", "Lemonade", "oMLX"} {
			if !tt.HasText(lbl) {
				t.Fatalf("missing local backend pill %q, texts=%v", lbl, tt.Texts())
			}
		}
		if !tt.HasText("42%") || !tt.HasText("后台下载并继续") {
			t.Fatalf("expected local download progress & continue button, texts=%v", tt.Texts())
		}
		if err := tt.Click("后台下载并继续"); err != nil {
			t.Fatalf("click continue while downloading: %v", err)
		}
		if bgClicks != 1 {
			t.Fatalf("expected OnContinueLocalBackground called once, got %d", bgClicks)
		}

		// Embedded model chip + custom override -> Download & Enable.
		if err := tt.Click("gemma4:e4b"); err != nil {
			t.Fatalf("click gemma4:e4b: %v", err)
		}
		if st.SelectedLocalModel.Get() != "gemma4:e4b" {
			t.Fatalf("expected SelectedLocalModel='gemma4:e4b', got %q", st.SelectedLocalModel.Get())
		}
		st.CustomLocalModelDraft.Set("/models/custom.gguf")
		if err := tt.Click("下载并启用"); err != nil {
			t.Fatalf("click Download & Enable: %v", err)
		}
		if applyBackend != "embedded" || applyModel != "/models/custom.gguf" {
			t.Fatalf("expected embedded custom model apply, got %q/%q", applyBackend, applyModel)
		}
	}

	// Switch across the 4 external backends and verify default loopback endpoints.
	extCases := []struct {
		pill    string
		backend string
		wantEP  string
		hasKey  bool
	}{
		{"Ollama", "ollama", "http://127.0.0.1:11434/v1", false},
		{"LM Studio", "lmstudio", "http://127.0.0.1:1234/v1", false},
		{"Lemonade", "lemonade", config.DefaultLemonadeBaseURL, true},
		{"oMLX", "omlx", config.DefaultOMLXBaseURL, true},
	}
	for _, tc := range extCases {
		if err := tt.Click(tc.pill); err != nil {
			t.Fatalf("click backend %q: %v", tc.pill, err)
		}
		tt.Frame()
		if st.SelectedLocalBackend.Get() != tc.backend || st.LocalEndpointDraft.Get() != tc.wantEP {
			t.Fatalf("backend %q: got backend=%q ep=%q, want %q/%q", tc.pill, st.SelectedLocalBackend.Get(), st.LocalEndpointDraft.Get(), tc.backend, tc.wantEP)
		}
		_, gotKeyInput := tt.Find(v070For(LangZH).OnbLocalAPIKeyLabel)
		if gotKeyInput != tc.hasKey {
			t.Fatalf("backend %q: api key input visible=%v, want %v", tc.pill, gotKeyInput, tc.hasKey)
		}
	}

	// Probe & discovered models + custom model override on oMLX.
	st.LocalAPIKeyDraft.Set("tok-local")
	if err := tt.Click("检测本机模型"); err != nil {
		t.Fatalf("click probe local models: %v", err)
	}
	if probeBackend != "omlx" || probeEP != config.DefaultOMLXBaseURL || probeKey != "tok-local" {
		t.Fatalf("unexpected probe payload: %q %q %q", probeBackend, probeEP, probeKey)
	}
	st.LocalDiscoveredModels.Set([]string{"mlx-community/Qwen3-VL-8B-4bit"})
	tt.Frame()
	if err := tt.Click("mlx-community/Qwen3-VL-8B-4bit"); err != nil {
		t.Fatalf("click discovered model: %v", err)
	}
	if st.SelectedLocalModel.Get() != "mlx-community/Qwen3-VL-8B-4bit" {
		t.Fatalf("expected discovered model selected, got %q", st.SelectedLocalModel.Get())
	}
	st.CustomLocalModelDraft.Set("custom-omlx-model")
	if err := tt.Click("启用本地模型"); err != nil {
		t.Fatalf("click enable local model: %v", err)
	}
	if applyBackend != "omlx" || applyEP != config.DefaultOMLXBaseURL || applyKey != "tok-local" || applyModel != "custom-omlx-model" {
		t.Fatalf("unexpected apply payload: %q %q %q %q", applyBackend, applyEP, applyKey, applyModel)
	}

	// CLI subview: Tier-1 badges + Tier-2 opt-in (explicitly mentioning AGY) + CLI model selector.
	st.ChooseAISubview.Set("cli")
	st.SetCLIAgents([]OnboardingCLIAgent{
		{ID: "codex", DisplayName: "Codex", Tier: 1, Installed: true, ReadOnlyVerified: true},
		{ID: "opencode", DisplayName: "OpenCode", Tier: 1, Installed: true},
		{ID: "agy", DisplayName: "Antigravity agy", Tier: 2, Installed: true, ReadOnlyVerified: true},
	})
	var discoverTier2 []bool
	var selectedAgent, selectedModel string
	var selectedTier2 bool
	contCalls := 0
	st.OnDiscoverCLI = func(allow bool) { discoverTier2 = append(discoverTier2, allow) }
	st.OnSelectCLIWithModel = func(id string, allow bool, modelID string) {
		selectedAgent, selectedTier2, selectedModel = id, allow, modelID
	}
	st.OnContinueProvider = func() { contCalls++ }
	tt.Frame()

	for _, name := range []string{"Codex", "OpenCode", "Claude Code", "Pi"} {
		if !tt.HasText(name) {
			t.Fatalf("missing Tier-1 CLI %q, texts=%v", name, tt.Texts())
		}
	}
	if !tt.HasText("已验证只读") || !tt.HasText("回合制看屏引导，不含全双工实时语音。") || !strings.Contains(strings.Join(tt.Texts(), " "), "AGY") {
		t.Fatalf("expected verified badge, turn-based caveat, and AGY mention in Tier-2 toggle hint, texts=%v", tt.Texts())
	}
	// Tier-2 agent chips stay hidden until opt-in (note: Tier-2 toggle description mentions AGY/Kimi/Cursor).
	for _, t2 := range []string{"Antigravity agy", "Kimi Code", "Cursor", "Copilot", "Gemini", "Qoder", "CodeBuddy", "Qwen Code"} {
		if _, found := tt.Find(t2); found {
			t.Fatalf("Tier-2 agent chip %q must stay hidden before explicit opt-in", t2)
		}
	}

	if err := tt.Click("Codex"); err != nil {
		t.Fatalf("select Codex: %v", err)
	}
	tt.Frame()
	if selectedAgent != "codex" || selectedModel != "" {
		t.Fatalf("expected codex with empty default model, got %q/%q", selectedAgent, selectedModel)
	}
	if !tt.HasText("默认跟随 CLI") || !tt.HasText("gpt-5-codex") {
		t.Fatalf("expected CLI model presets for Codex, texts=%v", tt.Texts())
	}
	if err := tt.Click("gpt-5-codex"); err != nil {
		t.Fatalf("select codex model preset: %v", err)
	}
	if selectedModel != "gpt-5-codex" || st.SelectedCLIModel.Get() != "gpt-5-codex" {
		t.Fatalf("expected gpt-5-codex forwarded, got %q / %q", selectedModel, st.SelectedCLIModel.Get())
	}
	// Pi P1-5: Typing custom CLI model MUST NOT trigger probe/save per keystroke; explicit Apply submits once.
	selectCalls := 0
	st.OnSelectCLIWithModel = func(id string, allow bool, modelID string) {
		selectCalls++
		selectedAgent, selectedTier2, selectedModel = id, allow, modelID
	}
	st.CustomCLIModelDraft.Set("gpt-5.4-partial")
	tt.Frame()
	if selectCalls != 0 {
		t.Fatalf("typing CustomCLIModelDraft MUST NOT trigger OnSelectCLIWithModel per keystroke, got %d calls", selectCalls)
	}
	// Invalid model ID shows inline validation and blocks Apply / Next.
	st.CustomCLIModelDraft.Set("-invalid flag")
	tt.Frame()
	if !tt.HasText(v050Label(LangZH, "cli_bridge_model_invalid")) {
		t.Fatalf("expected invalid CLI model hint rendered, texts=%v", tt.Texts())
	}
	if err := tt.Click(copyFor(LangZH).OnbNextBtn); err != nil {
		t.Fatalf("click Next with invalid CLI model: %v", err)
	}
	if selectCalls != 0 || contCalls != 0 {
		t.Fatalf("invalid CLI model must block Next submission: selectCalls=%d contCalls=%d", selectCalls, contCalls)
	}
	// Valid custom CLI model applies explicitly via Apply button, and Next stays blocked
	// until AppliedCLIModel matches the draft and ProviderReady=true (Codex P2-4).
	st.ProviderReady.Set(true)
	st.CustomCLIModelDraft.Set("gpt-5.4-custom")
	tt.Frame()
	if !tt.HasText(v071Label(LangZH, "cli_bridge_apply_model_first")) {
		t.Fatalf("expected unapplied custom CLI model hint, texts=%v", tt.Texts())
	}
	if err := tt.Click(copyFor(LangZH).OnbNextBtn); err != nil {
		t.Fatalf("click Next with unapplied draft: %v", err)
	}
	if selectCalls != 0 || contCalls != 0 {
		t.Fatalf("unapplied custom CLI draft must block Next without invoking async callback: selectCalls=%d contCalls=%d", selectCalls, contCalls)
	}
	if err := tt.Click(v050Label(LangZH, "cli_bridge_apply_model")); err != nil {
		t.Fatalf("click Apply Model button: %v", err)
	}
	if selectCalls != 1 || selectedAgent != "codex" || selectedModel != "gpt-5.4-custom" {
		t.Fatalf("expected Apply Model to submit once with gpt-5.4-custom, got calls=%d agent=%q model=%q", selectCalls, selectedAgent, selectedModel)
	}
	// Still unapplied until verified commit updates AppliedCLIModel.
	if err := tt.Click(copyFor(LangZH).OnbNextBtn); err != nil {
		t.Fatalf("click Next before commit updates AppliedCLIModel: %v", err)
	}
	if contCalls != 0 {
		t.Fatalf("Next must stay blocked until commit updates AppliedCLIModel, got contCalls=%d", contCalls)
	}
	// Also blocked while probe is in flight.
	st.AppliedCLIModel.Set("gpt-5.4-custom")
	st.CLIProbing.Set(true)
	tt.Frame()
	if err := tt.Click(copyFor(LangZH).OnbNextBtn); err != nil {
		t.Fatalf("click Next while probing: %v", err)
	}
	if contCalls != 0 {
		t.Fatalf("Next must stay blocked while CLIProbing=true, got contCalls=%d", contCalls)
	}
	st.CLIProbing.Set(false)
	tt.Frame()
	if err := tt.Click(copyFor(LangZH).OnbNextBtn); err != nil {
		t.Fatalf("click Next on CLI subview after commit: %v", err)
	}
	if selectedAgent != "codex" || selectedModel != "gpt-5.4-custom" || contCalls != 1 || selectCalls != 1 {
		t.Fatalf("expected committed custom CLI model to advance without re-invoking select: agent=%q model=%q cont=%d select=%d", selectedAgent, selectedModel, contCalls, selectCalls)
	}

	// Switching CLI agent clears previous model draft and AppliedCLIModel.
	if err := tt.Click("OpenCode"); err != nil {
		t.Fatalf("switch to OpenCode: %v", err)
	}
	tt.Frame()
	if st.SelectedCLIModel.Get() != "" || st.AppliedCLIModel.Get() != "" || st.CustomCLIModelDraft.Get() != "" {
		t.Fatalf("expected switching CLI agent to clear model draft and applied model, got %q/%q/%q", st.SelectedCLIModel.Get(), st.AppliedCLIModel.Get(), st.CustomCLIModelDraft.Get())
	}

	// Legacy OnSelectCLI fallback works when OnSelectCLIWithModel is nil.
	st.OnSelectCLIWithModel = nil
	legacyCLI := ""
	st.OnSelectCLI = func(id string, allow bool) { legacyCLI = id }
	st.CLITier2OptIn.Set(true)
	tt.Frame()
	for _, t2 := range []string{"Antigravity agy", "Kimi Code", "Cursor", "Copilot", "Gemini", "Qoder", "CodeBuddy", "Qwen Code"} {
		if !tt.HasText(t2) {
			t.Fatalf("missing Tier-2 CLI %q after opt-in, texts=%v", t2, tt.Texts())
		}
	}
	if err := tt.Click("Antigravity agy"); err != nil {
		t.Fatalf("select AGY after Tier-2 opt-in: %v", err)
	}
	if legacyCLI != "agy" || selectedTier2 {
		t.Fatalf("expected legacy OnSelectCLI('agy'), got %q", legacyCLI)
	}

	// Verify Store mode never renders CLI subview even if ChooseAISubview == "cli".
	storeOn := true
	stStore := NewOnboardingUIState(mygoui.NewSignal(LangEN), control.OnboardingState{Step: control.OnboardingStepProviderSetup}, control.PermissionSnapshot{})
	stStore.storeModeForTest = &storeOn
	stStore.ChooseAISubview.Set("cli")
	ttStore := mygoui.NewTester(func() { RenderOnboarding(stStore) }, 720, 620)
	defer ttStore.Close()
	ttStore.Frame()
	allStoreCLI := strings.Join(ttStore.Texts(), " | ")
	if strings.Contains(allStoreCLI, "Antigravity agy") || strings.Contains(allStoreCLI, "Codex") || strings.Contains(allStoreCLI, "Claude Code") {
		t.Fatalf("Store mode must never render CLI discovery subview, got %s", allStoreCLI)
	}
	if !ttStore.HasText("Custom / Vercel") || !ttStore.HasText("Verify & Apply") {
		t.Fatalf("Store mode redirected cli subview should render Custom Server API key view, got %s", allStoreCLI)
	}
}

func TestOnboardingV070_Step3PermissionsFinderRevealAndTextOnly(t *testing.T) {
	mygoui.TakeTurn(t)
	langSig := mygoui.NewSignal(LangEN)
	st := NewOnboardingUIState(langSig, control.OnboardingState{Step: control.OnboardingStepPermissions}, control.PermissionSnapshot{
		ScreenRecording: "denied",
		Microphone:      "not_determined",
	})
	st.showFinderRevealForTest = true
	revealClicks := 0
	st.OnRevealAppInFinder = func() { revealClicks++ }

	tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 620)
	defer tt.Close()
	tt.Frame()

	if !tt.HasText("Reveal Dive Makeup.app in Finder") {
		t.Fatalf("expected Finder reveal helper button on denied macOS screen perm, texts=%v", tt.Texts())
	}
	if err := tt.Click("Reveal Dive Makeup.app in Finder"); err != nil {
		t.Fatalf("click Finder reveal button: %v", err)
	}
	if revealClicks != 1 {
		t.Fatalf("expected OnRevealAppInFinder called once, got %d", revealClicks)
	}

	// Text-only toggle switches copy from speak to type across steps 3 & 4.
	st.TextOnlyMode.Set(true)
	tt.Frame()
	if !tt.HasText("Text-only · type anytime") {
		t.Fatalf("expected Text-only mode status pill on Mic row, texts=%v", tt.Texts())
	}

	var gotTextOnly []bool
	st.OnTextOnlyModeChange = func(v bool) { gotTextOnly = append(gotTextOnly, v) }
	if err := tt.Click("Use text only for now"); err != nil {
		t.Fatalf("click text-only switch off: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Use text only for now"); err != nil {
		t.Fatalf("click text-only switch back on: %v", err)
	}
	tt.Frame()
	if len(gotTextOnly) != 2 || gotTextOnly[0] != false || gotTextOnly[1] != true {
		t.Fatalf("expected OnTextOnlyModeChange([false, true]), got %v", gotTextOnly)
	}

	st.Step.Set(control.OnboardingStepPractice)
	tt.Frame()
	allPractice := strings.Join(tt.Texts(), " | ")
	if !strings.Contains(allPractice, "type") || !strings.Contains(allPractice, "Type summon:") {
		t.Fatalf("expected Practice copy adapted to 'type' in TextOnlyMode, got %s", allPractice)
	}
}

func TestOnboardingV070_Step4ShortcutAndPracticeCoachTasks(t *testing.T) {
	mygoui.TakeTurn(t)
	langSig := mygoui.NewSignal(LangZH)
	st := NewOnboardingUIState(langSig, control.OnboardingState{Step: control.OnboardingStepPractice}, control.PermissionSnapshot{})
	var ranTasks []string
	st.OnRunCoachTask = func(id string) { ranTasks = append(ranTasks, id) }

	tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 620)
	defer tt.Close()
	tt.Frame()

	wantKeycap := formatShortcutDisplayLabel(config.DefaultTogglePTTHotkey)
	if wantKeycap == "⌥ Space" || wantKeycap == "⌃ Space" || wantKeycap == "Alt+Space" {
		t.Fatalf("unexpected legacy hardcoded shortcut label %q", wantKeycap)
	}
	if !tt.HasText(wantKeycap) || !tt.HasText("按一次验证") {
		t.Fatalf("expected shortcut keycap %q pending state, texts=%v", wantKeycap, tt.Texts())
	}

	st.ShortcutVerified.Set(true)
	st.CoachTaskCircleDone.Set(true)
	st.CoachTaskSkillDone.Set(true)
	tt.Frame()
	if !tt.HasText("已验证可用") {
		t.Fatalf("expected shortcut verified emerald state, texts=%v", tt.Texts())
	}
	for _, task := range []string{
		"试着让 Dive Makeup 圈出目标并跟随引导",
		"一键运行 1 个内置桌面技能",
		"预览只读安全边界与审批说明",
	} {
		if !tt.HasText(task) {
			t.Fatalf("missing coach task %q, texts=%v", task, tt.Texts())
		}
	}
	if err := tt.Click("开始体验"); err != nil {
		t.Fatalf("click first coach task button: %v", err)
	}
	if len(ranTasks) != 1 || ranTasks[0] != "circle" {
		t.Fatalf("expected OnRunCoachTask('circle'), got %v", ranTasks)
	}

	st.CoachTaskSafetyDone.Set(true)
	tt.Frame()
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatalf("reactivity warnings: untracked=%v static=%v", tt.Untracked(), tt.StaticEffects())
	}

	// ResetTransientForOnboarding must clear every transient draft/probe/model/local/CLI/coach field.
	st.ChooseAICard.Set("apikey")
	st.ChooseAISubview.Set("apikey")
	st.SelectedPlatform.Set(config.PlatformDoubao)
	st.SelectedModel.Set("custom-sel")
	st.CustomModelDraft.Set("custom-draft")
	st.ShowAllPlatforms.Set(true)
	st.APIKeyDraft.Set("sk-draft")
	st.SecondaryKeyDraft.Set("ark-draft")
	st.CustomBaseURLDraft.Set("https://example.com/v1")
	st.BailianRegion.Set(string(config.QwenRegionIntl))
	st.BailianWorkspaceDraft.Set("ws-123")
	st.PrefixHintText.Set("hint")
	st.SetProbeStatus("Verification failed: bad key", true)
	st.ProbeBusy.Set(true)
	st.LocalDownloadBusy.Set(true)
	st.LocalDownloadPct.Set(75)
	st.SelectedLocalBackend.Set("omlx")
	st.SelectedLocalModel.Set("mlx-custom")
	st.CustomLocalModelDraft.Set("local-custom")
	st.LocalEndpointDraft.Set("http://127.0.0.1:8000/v1")
	st.LocalAPIKeyDraft.Set("tok")
	st.LocalDiscoveredModels.Set([]string{"m1"})
	st.LocalStatusText.Set("ok")
	st.LocalStatusError.Set(true)
	st.SetActivatedRoles([]string{"role1"})
	st.SetCLIAgents([]OnboardingCLIAgent{{ID: "codex", DisplayName: "Codex", Tier: 1, Installed: true}})
	st.CLITier2OptIn.Set(true)
	st.SelectedCLIID.Set("codex")
	st.SelectedCLIModel.Set("gpt-5-codex")
	st.CustomCLIModelDraft.Set("gpt-custom")
	st.ResetTransientForOnboarding()
	wantResetLocal := "embedded"
	if !st.allowEmbeddedLocalBackend() {
		wantResetLocal = "ollama"
	}
	if st.ChooseAICard.Get() != "multi_platform" || st.ChooseAISubview.Get() != "" ||
		st.SelectedPlatform.Get() != config.PlatformBailian || st.SelectedModel.Get() != "qwen3.8-omni-flash-realtime" ||
		st.CustomModelDraft.Get() != "" || st.ShowAllPlatforms.Get() ||
		st.APIKeyDraft.Get() != "" || st.SecondaryKeyDraft.Get() != "" ||
		st.CustomBaseURLDraft.Get() != "" || st.BailianRegion.Get() != string(config.QwenRegionCN) || st.BailianWorkspaceDraft.Get() != "" ||
		st.PrefixHintText.Get() != "" || st.ProbeStatusText.Get() != "" || st.ProbeStatusError.Get() ||
		st.ProbeBusy.Get() || st.LocalDownloadBusy.Get() || st.LocalDownloadPct.Get() != 0 ||
		st.SelectedLocalBackend.Get() != wantResetLocal || st.SelectedLocalModel.Get() != "qwen3-vl:4b" ||
		st.CustomLocalModelDraft.Get() != "" || st.LocalEndpointDraft.Get() != "" || st.LocalAPIKeyDraft.Get() != "" ||
		len(st.LocalDiscoveredModels.Get()) != 0 || st.LocalStatusText.Get() != "" || st.LocalStatusError.Get() ||
		len(st.ActivatedRoles.Get()) != 0 || len(st.CLIAgents.Get()) != 0 ||
		st.CLITier2OptIn.Get() || st.SelectedCLIID.Get() != "" || st.SelectedCLIModel.Get() != "" || st.CustomCLIModelDraft.Get() != "" ||
		st.ShortcutVerified.Get() || st.CoachTaskCircleDone.Get() || st.CoachTaskSkillDone.Get() || st.CoachTaskSafetyDone.Get() {
		t.Fatal("ResetTransientForOnboarding left stale transient state behind")
	}
}

func TestOnboardingV070_ZeroScrollAt720x620AllSubviews(t *testing.T) {
	mygoui.TakeTurn(t)
	cases := []struct {
		name         string
		step         control.OnboardingStep
		subview      string
		plat         config.PlatformID
		localBackend string
		tier2        bool
		cliID        string
	}{
		{"welcome", control.OnboardingStepWelcome, "", config.PlatformBailian, "embedded", false, ""},
		{"choose_ai_grid", control.OnboardingStepProviderSetup, "", config.PlatformBailian, "embedded", false, ""},
		{"choose_ai_multi_bailian", control.OnboardingStepProviderSetup, "multi_platform", config.PlatformBailian, "embedded", false, ""},
		{"choose_ai_apikey_gemini", control.OnboardingStepProviderSetup, "apikey", config.PlatformGemini, "embedded", false, ""},
		{"choose_ai_apikey_doubao", control.OnboardingStepProviderSetup, "apikey", config.PlatformDoubao, "embedded", false, ""},
		{"choose_ai_apikey_custom", control.OnboardingStepProviderSetup, "apikey", config.PlatformCustomGateway, "embedded", false, ""},
		{"choose_ai_local_embedded", control.OnboardingStepProviderSetup, "local", config.PlatformBailian, "embedded", false, ""},
		{"choose_ai_local_lemonade", control.OnboardingStepProviderSetup, "local", config.PlatformBailian, "lemonade", false, ""},
		{"choose_ai_cli_t1", control.OnboardingStepProviderSetup, "cli", config.PlatformBailian, "embedded", false, "codex"},
		{"choose_ai_cli_t2", control.OnboardingStepProviderSetup, "cli", config.PlatformBailian, "embedded", true, "agy"},
		{"permissions_denied_finder", control.OnboardingStepPermissions, "", config.PlatformBailian, "embedded", false, ""},
		{"practice_coach", control.OnboardingStepPractice, "", config.PlatformBailian, "embedded", false, ""},
		{"complete", control.OnboardingStepComplete, "", config.PlatformBailian, "embedded", false, ""},
	}
	for _, tc := range cases {
		for _, lang := range []Language{LangZH, LangEN} {
			st := NewOnboardingUIState(mygoui.NewSignal(lang), control.OnboardingState{Step: tc.step}, control.PermissionSnapshot{
				ScreenRecording: "denied",
				Microphone:      "not_determined",
			})
			storeOff := false
			st.storeModeForTest = &storeOff
			st.showFinderRevealForTest = true
			st.ShowRestartButton.Set(true)
			st.ChooseAISubview.Set(tc.subview)
			setOnboardingPlatform(st, tc.plat)
			st.SelectedLocalBackend.Set(tc.localBackend)
			st.CLITier2OptIn.Set(tc.tier2)
			st.SelectedCLIID.Set(tc.cliID)
			st.LocalDownloadBusy.Set(true)
			st.LocalDownloadPct.Set(68)
			tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 620)
			tt.Frame()
			tt.Advance(300 * time.Millisecond)
			tt.Frame()
			if tt.SurfaceScrollsAt(mygoui.Point{X: 360, Y: 300}, -60) || tt.SurfaceScrollsAt(mygoui.Point{X: 360, Y: 300}, 60) {
				tt.Close()
				t.Fatalf("case=%s lang=%s: overflow scroll detected at 720x620", tc.name, lang)
			}
			if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
				tt.Close()
				t.Fatalf("case=%s lang=%s: reactivity warnings untracked=%v static=%v", tc.name, lang, tt.Untracked(), tt.StaticEffects())
			}
			tt.Close()
		}
	}
}

func TestOnboardingV070_All8LocalesRenderedAndClean(t *testing.T) {
	mygoui.TakeTurn(t)
	allLangs := []Language{LangEN, LangZH, LangZHTW, LangJA, LangDE, LangKO, LangES, LangFR}
	noHanLangs := map[Language]bool{LangEN: true, LangDE: true, LangKO: true, LangES: true, LangFR: true}
	hasHan := func(s string) bool {
		for _, r := range s {
			if unicode.Is(unicode.Han, r) {
				return true
			}
		}
		return false
	}

	en := v070For(LangEN)
	for _, lang := range allLangs {
		v := v070For(lang)
		checks := map[string]string{
			"OnbCardMultiTitle":        v.OnbCardMultiTitle,
			"OnbCardMultiSub":          v.OnbCardMultiSub,
			"OnbCardStoreCloudTitle":   v.OnbCardStoreCloudTitle,
			"OnbCardStoreCloudSub":     v.OnbCardStoreCloudSub,
			"OnbCLICardBadge":          v.OnbCLICardBadge,
			"OnbStoreCloudBadge":       v.OnbStoreCloudBadge,
			"OnbCTAMultiPlatform":      v.OnbCTAMultiPlatform,
			"OnbCTAStoreCloud":         v.OnbCTAStoreCloud,
			"OnbModelSectionTitle":     v.OnbModelSectionTitle,
			"OnbRoleRealtime":          v.OnbRoleRealtime,
			"OnbRoleVisionPlanner":     v.OnbRoleVisionPlanner,
			"OnbCustomModelPH":         v.OnbCustomModelPH,
			"OnbLocalBackendsSubtitle": v.OnbLocalBackendsSubtitle,
			"OnbLocalBackendEmbedded":  v.OnbLocalBackendEmbedded,
			"OnbLocalProbeBtn":         v.OnbLocalProbeBtn,
			"OnbLocalDownloadApplyBtn": v.OnbLocalDownloadApplyBtn,
			"OnbLocalEnableBtn":        v.OnbLocalEnableBtn,
			"OnbCLIModelSectionTitle":  v.OnbCLIModelSectionTitle,
			"OnbCLIModelDefault":       v.OnbCLIModelDefault,
			"OnbWorkspacePH":           v.OnbWorkspacePH,
			"OnbDoubaoVoiceLabel":      v.OnbDoubaoVoiceLabel,
			"QSSkillsCommunity":        v.QSSkillsCommunity,
		}
		for k, val := range checks {
			if strings.TrimSpace(val) == "" {
				t.Fatalf("lang=%s field %s is empty", lang, k)
			}
			if noHanLangs[lang] && hasHan(val) {
				t.Fatalf("lang=%s field %s contains Han characters: %q", lang, k, val)
			}
		}
		if lang != LangEN {
			if v.OnbCardMultiTitle == en.OnbCardMultiTitle || v.OnbModelSectionTitle == en.OnbModelSectionTitle ||
				v.OnbWorkspacePH == en.OnbWorkspacePH || v.QSSkillsCommunity == en.QSSkillsCommunity {
				t.Fatalf("lang=%s has untranslated English fallback in v070Catalog", lang)
			}
		}

		// Render grid + all 4 subviews in each of the 8 languages.
		st := NewOnboardingUIState(mygoui.NewSignal(lang), control.OnboardingState{Step: control.OnboardingStepProviderSetup}, control.PermissionSnapshot{})
		storeOff := false
		st.storeModeForTest = &storeOff
		tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 620)
		tt.Frame()
		if !tt.HasText(v.OnbCardMultiTitle) || !tt.HasText(v.OnbCTAMultiPlatform) {
			tt.Close()
			t.Fatalf("lang=%s grid missing localized multi-platform text; texts=%v", lang, tt.Texts())
		}
		st.ChooseAISubview.Set("multi_platform")
		tt.Frame()
		if !tt.HasText(v.OnbModelSectionTitle) {
			tt.Close()
			t.Fatalf("lang=%s multi_platform subview missing model section title", lang)
		}
		st.ChooseAISubview.Set("local")
		tt.Frame()
		if buildflags.DisableExternalRuntimeDownload {
			if tt.HasText(v.OnbLocalBackendEmbedded) || !tt.HasText(v071Label(lang, "onb_local_store_sub")) {
				tt.Close()
				t.Fatalf("lang=%s MAS local subview must hide embedded option and show store subtitle", lang)
			}
		} else if !tt.HasText(v.OnbLocalBackendEmbedded) || !tt.HasText(v.OnbLocalDownloadApplyBtn) {
			tt.Close()
			t.Fatalf("lang=%s local subview missing localized embedded controls", lang)
		}
		st.ChooseAISubview.Set("cli")
		st.SelectedCLIID.Set("codex")
		tt.Frame()
		if !tt.HasText(v.OnbCLIModelSectionTitle) || !tt.HasText(v.OnbCLIModelDefault) {
			tt.Close()
			t.Fatalf("lang=%s cli subview missing localized CLI model controls", lang)
		}
		tt.Close()
	}
}

func TestOnboardingV070_GaugeOrderFullHeightRailFooterPinAndVersion(t *testing.T) {
	mygoui.TakeTurn(t)
	if AppVersion != "0.7.12" {
		t.Fatalf("expected AppVersion='0.7.12', got %q", AppVersion)
	}

	// Gauge index order MUST match OnboardingMachine progression monotonically.
	steps := []control.OnboardingStep{
		control.OnboardingStepWelcome,
		control.OnboardingStepPermissions,
		control.OnboardingStepProviderSetup,
		control.OnboardingStepPractice,
		control.OnboardingStepComplete,
	}
	for i, step := range steps {
		if got := onboardingStageIndex(step); got != i {
			t.Fatalf("onboardingStageIndex(%s)=%d, want %d", step, got, i)
		}
	}

	// Left gauge rail spans full 620px height AND footer CTA stays bottom-anchored across every step.
	st := NewOnboardingUIState(mygoui.NewSignal(LangEN), control.OnboardingState{Step: control.OnboardingStepWelcome}, control.PermissionSnapshot{
		ScreenRecording: "denied",
		Microphone:      "not_determined",
	})
	st.showFinderRevealForTest = true
	tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 620)
	defer tt.Close()

	stepCTAs := []struct {
		step control.OnboardingStep
		cta  string
	}{
		{control.OnboardingStepWelcome, copyFor(LangEN).OnbStartBtn},
		{control.OnboardingStepPermissions, copyFor(LangEN).OnbNextBtn},
		{control.OnboardingStepProviderSetup, v070For(LangEN).OnbCTAMultiPlatform},
		{control.OnboardingStepPractice, copyFor(LangEN).OnbFinishBtn},
		{control.OnboardingStepComplete, copyFor(LangEN).OnbFinishBtn},
	}
	for _, tc := range stepCTAs {
		st.Step.Set(tc.step)
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		tt.Frame()

		rail, ok := tt.Find("Setup Gauge")
		if !ok {
			t.Fatalf("step=%s: missing Setup Gauge rail", tc.step)
		}
		if rail.Y != 0 || rail.H < 619 {
			t.Fatalf("step=%s: Setup Gauge rail must span full 620px height, got y=%.1f h=%.1f", tc.step, rail.Y, rail.H)
		}
		ctaRect, ok := tt.Find(tc.cta)
		if !ok {
			t.Fatalf("step=%s: missing footer CTA %q, texts=%v", tc.step, tc.cta, tt.Texts())
		}
		bottom := ctaRect.Y + ctaRect.H
		if bottom < 564 || bottom > 614 {
			t.Fatalf("step=%s: footer CTA %q should be pinned near bottom of 620px window, got y=%.1f h=%.1f bottom=%.1f",
				tc.step, tc.cta, ctaRect.Y, ctaRect.H, bottom)
		}
		if tc.step == control.OnboardingStepWelcome {
			wR, ok1 := tt.Find("Welcome")
			pR, ok2 := tt.Find("Permissions")
			cR, ok3 := tt.Find("Choose AI")
			prR, ok4 := tt.Find("Practice")
			if !ok1 || !ok2 || !ok3 || !ok4 {
				t.Fatalf("missing stage markers on gauge: %v %v %v %v", ok1, ok2, ok3, ok4)
			}
			if !(wR.Y < pR.Y && pR.Y < cR.Y && cR.Y < prR.Y) {
				t.Fatalf("gauge stage vertical order wrong: Welcome=%.1f Permissions=%.1f ChooseAI=%.1f Practice=%.1f",
					wR.Y, pR.Y, cR.Y, prR.Y)
			}
		}
	}

	// Tip banner fits concisely without truncation indicator.
	for _, lang := range []Language{LangZH, LangEN} {
		tip := v050Label(lang, "onb_beginner_free_tip")
		if strings.Contains(tip, "...") || strings.Contains(tip, "…") {
			t.Fatalf("lang=%s: tip string contains ellipsis: %q", lang, tip)
		}
	}
}

func TestOnboardingV070_FinalPiReviewShardCRegressions(t *testing.T) {
	mygoui.TakeTurn(t)

	// 1. Typing character-by-character into API Key & Custom Model inputs MUST keep focus and never drop chars.
	langSig := mygoui.NewSignal(LangEN)
	st := NewOnboardingUIState(langSig, control.OnboardingState{Step: control.OnboardingStepProviderSetup}, control.PermissionSnapshot{})
	st.ChooseAISubview.Set("multi_platform")
	setOnboardingPlatform(st, config.PlatformBailian)

	tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 620)
	defer tt.Close()
	tt.Frame()

	inputRect, ok := tt.Find(v070For(LangEN).OnbAPIKeyInputLabel)
	if !ok {
		t.Fatalf("missing API Key Input; texts=%v", tt.Texts())
	}
	tt.ClickAt(inputRect.Center())
	tt.Frame()
	wantKey := "sk-sp-testKey12345"
	tt.Type(wantKey)
	tt.Frame()
	if got := st.APIKeyDraft.Get(); got != wantKey {
		t.Fatalf("APIKeyDraft lost characters during typing: got %q, want %q", got, wantKey)
	}

	// Typing into CustomModelDraft keeps focus even as preset highlight updates.
	cmRect, ok := tt.Find(v070For(LangEN).OnbCustomModelLabel)
	if !ok {
		t.Fatalf("missing Custom model ID input; texts=%v", tt.Texts())
	}
	tt.ClickAt(cmRect.Center())
	tt.Frame()
	tt.Type("qwen3.9-omni")
	tt.Frame()
	if got := st.CustomModelDraft.Get(); got != "qwen3.9-omni" {
		t.Fatalf("CustomModelDraft lost characters during typing: got %q", got)
	}

	// Updating prefix hint / region / probe status preserves focus and workspace draft typing.
	wsRect, ok := tt.Find(v070For(LangEN).OnbWorkspaceLabel)
	if !ok {
		t.Fatalf("missing Bailian Workspace ID input; texts=%v", tt.Texts())
	}
	tt.ClickAt(wsRect.Center())
	tt.Frame()
	tt.Type("ws-abc")
	tt.Frame()
	if err := tt.Click("International"); err != nil {
		t.Fatalf("click International region: %v", err)
	}
	tt.Frame()
	if got := st.BailianWorkspaceDraft.Get(); got != "ws-abc" {
		t.Fatalf("BailianWorkspaceDraft lost on region toggle: got %q", got)
	}
	// Probe status updates while typing into API key input keep input intact.
	tt.ClickAt(inputRect.Center())
	tt.Frame()
	st.SetProbeStatus("Verification failed: invalid API key", true)
	tt.Frame()
	tt.Type("-Z")
	tt.Frame()
	if got := st.APIKeyDraft.Get(); got != wantKey+"-Z" {
		t.Fatalf("typing after SetProbeStatus lost focus/chars: got %q, want %q", got, wantKey+"-Z")
	}

	// 2. Probe error renders in Probe Error banner (and hides role checkmarks).
	st.SetActivatedRoles([]string{"Should Hide On Error"})
	tt.Frame()
	if _, ok := tt.Find(v070For(LangEN).OnbProbeErrorLabel); !ok {
		t.Fatalf("expected Probe Error banner when ProbeStatusError=true; texts=%v", tt.Texts())
	}
	if tt.HasText("Should Hide On Error") {
		t.Fatalf("role checkmarks must be hidden when ProbeStatusError=true")
	}
	st.SetActivatedRoles(nil)
	st.ProbeStatusError.Set(false)
	st.ProbeStatusText.Set("Verification failed (existing config unchanged): bad key")
	tt.Frame()
	if _, ok := tt.Find(v070For(LangEN).OnbProbeErrorLabel); !ok {
		t.Fatalf("expected heuristic Probe Error banner for direct ProbeStatusText failure")
	}

	// 3. CLI subview Next button is disabled until a ReadOnlyVerified agent is selected.
	storeOff := false
	st.storeModeForTest = &storeOff
	st.ChooseAISubview.Set("cli")
	st.SetCLIAgents([]OnboardingCLIAgent{
		{ID: "codex", DisplayName: "Codex", Tier: 1, Installed: true, ReadOnlyVerified: true},
		{ID: "opencode", DisplayName: "OpenCode", Tier: 1, Installed: true, ReadOnlyVerified: false},
	})
	st.SelectedCLIID.Set("opencode")
	contCalls := 0
	skipCalls := 0
	st.OnContinueProvider = func() { contCalls++ }
	st.OnSkipProvider = func() { skipCalls++ }
	tt.Frame()
	if err := tt.Click(copyFor(LangEN).OnbNextBtn); err != nil {
		t.Fatalf("click disabled Next button area: %v", err)
	}
	if contCalls != 0 {
		t.Fatalf("Next must stay disabled for unverified CLI agent, got contCalls=%d", contCalls)
	}
	if err := tt.Click(copyFor(LangEN).OnbSkipProviderBtn); err != nil {
		t.Fatalf("click Skip while Next disabled: %v", err)
	}
	if skipCalls != 1 {
		t.Fatalf("Skip must remain clickable, got skipCalls=%d", skipCalls)
	}
	if err := tt.Click("Codex"); err != nil {
		t.Fatalf("select verified Codex: %v", err)
	}
	tt.Frame()
	if err := tt.Click(copyFor(LangEN).OnbNextBtn); err != nil {
		t.Fatalf("click Next before ProviderReady: %v", err)
	}
	if contCalls != 0 {
		t.Fatalf("Next must stay disabled until ProviderReady=true commits, got contCalls=%d", contCalls)
	}
	st.ProviderReady.Set(true)
	tt.Frame()
	if err := tt.Click(copyFor(LangEN).OnbNextBtn); err != nil {
		t.Fatalf("click enabled Next button: %v", err)
	}
	if contCalls != 1 {
		t.Fatalf("Next must work once verified CLI agent is committed, got contCalls=%d", contCalls)
	}

	// 4. Local subview button accessibility label matches visible text.
	st.ChooseAISubview.Set("local")
	tt.Frame()
	if _, ok := tt.Find(v070For(LangEN).OnbLocalOpenSettingsBtn); !ok {
		t.Fatalf("expected local settings button label %q", v070For(LangEN).OnbLocalOpenSettingsBtn)
	}
	if _, ok := tt.Find(copyFor(LangEN).OnbConfigureBYOKBtn); ok {
		t.Fatalf("stale label %q should no longer appear on local subview", copyFor(LangEN).OnbConfigureBYOKBtn)
	}

	// 5. Store-channel CLI redirect hides unrelated platform pills.
	storeOn := true
	st.storeModeForTest = &storeOn
	st.ChooseAISubview.Set("cli")
	tt.Frame()
	if tt.HasText("Google Gemini") || tt.HasText("Alibaba Bailian") {
		t.Fatalf("store-channel forced custom gateway must hide unrelated platform pills; texts=%v", tt.Texts())
	}
}

func TestOnboardingV070_ReviewFixesRegressions(t *testing.T) {
	mygoui.TakeTurn(t)

	// 1. Pi P1-1: Store mode hides embedded local backend and defaults to Ollama on Reset.
	langSig := mygoui.NewSignal(LangZH)
	st := NewOnboardingUIState(langSig, control.OnboardingState{Step: control.OnboardingStepProviderSetup}, control.PermissionSnapshot{})
	storeOn := true
	st.storeModeForTest = &storeOn
	st.ResetTransientForOnboarding()
	if st.SelectedLocalBackend.Get() != string(config.LocalRuntimeOllama) {
		t.Fatalf("store mode ResetTransientForOnboarding expected ollama, got %q", st.SelectedLocalBackend.Get())
	}
	st.ChooseAISubview.Set("local")
	tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 620)
	tt.Frame()
	if tt.HasText(v070For(LangZH).OnbLocalBackendEmbedded) {
		texts := tt.Texts()
		tt.Close()
		t.Fatalf("store mode must hide embedded backend option and subtitle mention; texts=%v", texts)
	}
	if _, found := tt.Find(v070For(LangZH).OnbLocalBackendEmbedded); found {
		tt.Close()
		t.Fatal("store mode must not expose embedded backend button")
	}
	if !tt.HasText("Ollama") || !tt.HasText("LM Studio") {
		texts := tt.Texts()
		tt.Close()
		t.Fatalf("store mode must keep external loopback backends; texts=%v", texts)
	}

	// 2. Pi P2-3: Switching platform clears PrefixHintText.
	st.PrefixHintText.Set(v070For(LangZH).OnbHintBailianCodingPlan)
	setOnboardingPlatform(st, config.PlatformGemini)
	if got := st.PrefixHintText.Get(); got != "" {
		tt.Close()
		t.Fatalf("setOnboardingPlatform must clear stale PrefixHintText, got %q", got)
	}

	// 3. Pi P2-4: Local subview footer Next is disabled when !dlBusy && !ProviderReady;
	//    once ProviderReady=true, Next invokes OnContinueProvider (NOT OnContinueLocalBackground).
	storeOff := false
	st.storeModeForTest = &storeOff
	st.LocalDownloadBusy.Set(false)
	st.ProviderReady.Set(false)
	contCalls := 0
	bgCalls := 0
	skipCalls := 0
	st.OnContinueProvider = func() { contCalls++ }
	st.OnContinueLocalBackground = func() { bgCalls++ }
	st.OnSkipProvider = func() { skipCalls++ }
	tt.Frame()
	if err := tt.Click(copyFor(LangZH).OnbNextBtn); err != nil {
		tt.Close()
		t.Fatalf("click disabled local Next: %v", err)
	}
	if contCalls != 0 || bgCalls != 0 {
		tt.Close()
		t.Fatalf("local Next must be disabled when !dlBusy && !ProviderReady: cont=%d bg=%d", contCalls, bgCalls)
	}
	st.ProviderReady.Set(true)
	tt.Frame()
	if err := tt.Click(copyFor(LangZH).OnbNextBtn); err != nil {
		tt.Close()
		t.Fatalf("click enabled local Next: %v", err)
	}
	if contCalls != 1 || bgCalls != 0 {
		tt.Close()
		t.Fatalf("local Next with ProviderReady=true must call OnContinueProvider only: cont=%d bg=%d", contCalls, bgCalls)
	}
	tt.Close()

	// 4. Pi P1-1 / P1-2 / P2-1: Backend applyOnboardingLocalBackend safety checks.
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfgStore, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cloudCfg := config.DefaultConfig()
	cloudCfg.Provider.Active = config.ProviderOpenAI
	if err := cfgStore.Save(cloudCfg); err != nil {
		t.Fatalf("Save initial cloudCfg: %v", err)
	}
	core := NewSessionCore(SessionCoreOptions{ConfigStore: cfgStore, Secrets: newFakeSecretStore()})
	defer core.Close()
	disp := NewUIDispatcher()
	defer disp.Close()
	onb := NewOnboardingUIState(mygoui.NewSignal(LangEN), control.OnboardingState{Step: control.OnboardingStepProviderSetup}, control.PermissionSnapshot{})
	app := &DesktopApp{Core: core, Onboarding: onb, Dispatcher: disp}
	app.lastLang.Store(LangEN)

	waitForStatus := func(wantSub string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			flushUIDispatcher(disp, WindowRoleOnboarding)
			if strings.Contains(onb.LocalStatusText.Get(), wantSub) {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for LocalStatusText containing %q, got %q", wantSub, onb.LocalStatusText.Get())
	}

	// 4a. Embedded apply without launcher / in Store build MUST preserve existing OpenAI config.
	onb.LocalStatusText.Set("")
	app.applyOnboardingLocalBackend("embedded", "", "", "qwen3-vl:4b", nil, nil)
	if buildflags.DisableExternalRuntimeDownload || buildflags.IsStoreBuild() {
		waitForStatus(storeLabel(LangEN, "local_err_store_disabled"))
	} else {
		waitForStatus(v050Label(LangEN, "local_no_launcher"))
	}
	if core.Config().Provider.Active != config.ProviderOpenAI {
		t.Fatalf("embedded failure overwrote existing cloud provider: got %q", core.Config().Provider.Active)
	}
	if onb.ProviderReady.Get() {
		t.Fatal("embedded failure must not mark ProviderReady=true")
	}

	// 4b. Invalid loopback endpoint returns local_err_bad_endpoint (not download host allowlist error).
	onb.LocalStatusText.Set("")
	app.applyOnboardingLocalBackend("ollama", "https://example.com/v1", "", "qwen3-vl:4b", nil, nil)
	waitForStatus(v071Label(LangEN, "local_err_bad_endpoint"))

	// 4c. Unreachable loopback endpoint does NOT commit config or set ProviderReady=true.
	closedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := closedSrv.URL
	closedSrv.Close()
	onb.LocalStatusText.Set("")
	app.applyOnboardingLocalBackend("ollama", closedURL, "", "qwen3-vl:4b", nil, nil)
	waitForStatus(v050Label(LangEN, "local_offline_hint"))
	if core.Config().Provider.Active != config.ProviderOpenAI || onb.ProviderReady.Get() {
		t.Fatalf("unreachable ollama mutated config=%q or ready=%v", core.Config().Provider.Active, onb.ProviderReady.Get())
	}

	// 4d. Reachable custom-port Ollama preserves custom loopback port + /v1 in CustomBaseURL.
	ollamaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"models":[{"name":"qwen3-vl:4b"}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer ollamaSrv.Close()
	onb.LocalStatusText.Set("")
	app.applyOnboardingLocalBackend("ollama", ollamaSrv.URL, "", "qwen3-vl:4b", nil, nil)
	waitForStatus(v050Label(LangEN, "local_connected"))
	wantOllamaURL := strings.TrimRight(ollamaSrv.URL, "/") + "/v1"
	if got := core.Config().Provider.CustomBaseURL; got != wantOllamaURL {
		t.Fatalf("custom-port ollama CustomBaseURL = %q, want %q", got, wantOllamaURL)
	}
	if !onb.ProviderReady.Get() {
		t.Fatal("reachable ollama apply must set ProviderReady=true")
	}

	// 4e. validateOnboardingLoopbackEndpoint normalizes LM Studio custom port with /v1.
	if norm, err := validateOnboardingLoopbackEndpoint(config.LocalRuntimeLMStudio, "http://127.0.0.1:1235"); err != nil || norm != "http://127.0.0.1:1235/v1" {
		t.Fatalf("LM Studio normalize got (%q, %v), want (http://127.0.0.1:1235/v1, nil)", norm, err)
	}
	// 4f. SyncLocalEndpointsFromConfig restores custom Ollama & LM Studio ports when switching backends.
	onb.SyncLocalEndpointsFromConfig(config.LocalLLMConfig{
		OllamaBaseURL:   "http://127.0.0.1:11439/v1",
		LMStudioBaseURL: "http://127.0.0.1:1239/v1",
	})
	if got := onb.effectiveEndpointForLocalBackend(string(config.LocalRuntimeOllama)); got != "http://127.0.0.1:11439/v1" {
		t.Fatalf("expected hydrated custom Ollama URL, got %q", got)
	}
	if got := onb.effectiveEndpointForLocalBackend(string(config.LocalRuntimeLMStudio)); got != "http://127.0.0.1:1239/v1" {
		t.Fatalf("expected hydrated custom LM Studio URL, got %q", got)
	}
	// Directly verify shared loopback probe helper reaches the custom-port Ollama endpoint.
	if reachable, authReq, models, _ := app.runOnboardingLocalLoopbackProbe(context.Background(), config.LocalRuntimeOllama, wantOllamaURL, nil); !reachable || authReq || len(models) != 1 || models[0] != "qwen3-vl:4b" {
		t.Fatalf("runOnboardingLocalLoopbackProbe unexpected result: reachable=%v authReq=%v models=%v", reachable, authReq, models)
	}
}
