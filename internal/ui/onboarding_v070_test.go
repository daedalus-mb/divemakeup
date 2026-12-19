package ui

import (
	"runtime"
	"strings"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
)

func TestOnboardingV070_WindowOptionsAndPlatformDefaults(t *testing.T) {
	langSig := mygoui.NewSignal(LangZH)
	st := NewOnboardingUIState(langSig, control.DefaultOnboardingState(), control.PermissionSnapshot{})
	opts := OnboardingWindowOptions(st)
	if opts.Width != 720 || opts.Height != 596 {
		t.Fatalf("expected Onboarding window 720x596, got %dx%d", opts.Width, opts.Height)
	}
	if opts.CornerRadius != int(ActiveRadiusSpec().Window) {
		t.Fatalf("expected CornerRadius=%d, got %d", int(ActiveRadiusSpec().Window), opts.CornerRadius)
	}
	if opts.Vibrancy != PlatformVibrancyForOS(runtime.GOOS, false) {
		t.Fatalf("expected Vibrancy=%v, got %v", PlatformVibrancyForOS(runtime.GOOS, false), opts.Vibrancy)
	}
	if st.SelectedPlatform.Get() != config.PlatformBailian {
		t.Fatalf("expected ZH default platform %q, got %q", config.PlatformBailian, st.SelectedPlatform.Get())
	}

	stEN := NewOnboardingUIState(mygoui.NewSignal(LangEN), control.DefaultOnboardingState(), control.PermissionSnapshot{})
	if stEN.SelectedPlatform.Get() != config.PlatformGemini {
		t.Fatalf("expected EN default platform %q, got %q", config.PlatformGemini, stEN.SelectedPlatform.Get())
	}
}

func TestOnboardingV070_Step1WelcomeSandboxAndPreviewCycle(t *testing.T) {
	mygoui.TakeTurn(t)
	langSig := mygoui.NewSignal(LangEN)
	st := NewOnboardingUIState(langSig, control.OnboardingState{Step: control.OnboardingStepWelcome}, control.PermissionSnapshot{})
	sandboxClicks := 0
	st.OnTrySandbox = func() { sandboxClicks++ }

	tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 596)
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

func TestOnboardingV070_Step2ChooseAI_1Plus3AndDynamicCTA(t *testing.T) {
	mygoui.TakeTurn(t)
	langSig := mygoui.NewSignal(LangZH)
	st := NewOnboardingUIState(langSig, control.OnboardingState{Step: control.OnboardingStepProviderSetup}, control.PermissionSnapshot{})
	storeOff := false
	st.storeModeForTest = &storeOff

	tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 596)
	defer tt.Close()
	tt.Frame()

	// ZH defaults to Alibaba Bailian.
	if !tt.HasText("选择你的 AI") || !tt.HasText("阿里云百炼") || !tt.HasText("继续使用阿里云百炼") {
		t.Fatalf("expected ZH 1+3 Choose AI defaulting to Bailian, texts=%v", tt.Texts())
	}
	if !tt.HasText("适合大多数人") {
		t.Fatalf("expected primary badge text, texts=%v", tt.Texts())
	}

	// Click each right-column card and verify dynamic CTA label updates.
	cardCases := []struct {
		cardTitle string
		wantCard  string
		wantCTA   string
	}{
		{"保留在这台电脑上", "local", "继续保留在本机"},
		{"使用 API 密钥", "apikey", "继续粘贴 API 密钥"},
		{"连接已有订阅 CLI", "cli", "继续连接 CLI"},
		{"阿里云百炼", "primary", "继续使用阿里云百炼"},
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

	// Switch to EN -> primary card switches cleanly to Google Gemini.
	langSig.Set(LangEN)
	tt.Frame()
	if !tt.HasText("Choose your AI") || !tt.HasText("Google Gemini") || !tt.HasText("Continue with Google Gemini") {
		t.Fatalf("expected EN primary card Google Gemini, texts=%v", tt.Texts())
	}
	if st.SelectedPlatform.Get() != config.PlatformGemini {
		t.Fatalf("expected SelectedPlatform auto-synced to Gemini on EN switch, got %q", st.SelectedPlatform.Get())
	}

	// Store mode hides CLI subprocesses and presents Custom Server instead.
	storeOn := true
	st.storeModeForTest = &storeOn
	st.ChooseAICard.Set("cli")
	tt.Frame()
	allText := strings.Join(tt.Texts(), " | ")
	if !strings.Contains(allText, "Connect Custom Server") || !strings.Contains(allText, "Continue with server") {
		t.Fatalf("expected Store mode custom server card & CTA, got %s", allText)
	}
	if strings.Contains(allText, "CLI") || strings.Contains(allText, "Codex") || strings.Contains(allText, "Claude Code") {
		t.Fatalf("Store mode MUST NOT mention CLI subprocesses, got %s", allText)
	}
}

func TestOnboardingV070_Step2APIKeySubview_All10PlatformsDoubaoAndPrefixHint(t *testing.T) {
	mygoui.TakeTurn(t)
	langSig := mygoui.NewSignal(LangEN)
	st := NewOnboardingUIState(langSig, control.OnboardingState{Step: control.OnboardingStepProviderSetup}, control.PermissionSnapshot{})
	st.ChooseAISubview.Set("apikey")

	var gotPlatform config.PlatformID
	var gotPrimary, gotSecondary, gotRegion, gotWS, gotCustomURL string
	verifyCalls := 0
	st.OnVerifyAndApplyPlatform = func(p config.PlatformID, k1, k2, reg, ws, url string) {
		verifyCalls++
		gotPlatform = p
		gotPrimary = k1
		gotSecondary = k2
		gotRegion = reg
		gotWS = ws
		gotCustomURL = url
	}

	tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 596)
	defer tt.Close()
	tt.Frame()

	// All 10 canonical platforms from config.PlatformCatalog() MUST appear as selectable pills.
	cat := config.PlatformCatalog()
	if len(cat) != 10 {
		t.Fatalf("expected 10 canonical platforms, got %d", len(cat))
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

	// Select Volcengine Doubao -> shows honest 2-key split!
	if err := tt.Click(platformDisplayLabel(config.PlatformDoubao, LangEN)); err != nil {
		t.Fatalf("select Doubao pill: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Volcengine Voice Realtime Key (openspeech.bytedance.com)") {
		t.Fatalf("expected primary Doubao Voice key label, texts=%v", tt.Texts())
	}
	if !tt.HasText("Volcengine Ark API Key (optional, L2/L3 Vision/Planner)") {
		t.Fatalf("expected secondary Ark key label for Doubao 2-key split, texts=%v", tt.Texts())
	}

	st.APIKeyDraft.Set("voice-key-sample")
	st.SecondaryKeyDraft.Set("ark-key-sample")
	st.SetActivatedRoles([]string{"Realtime Tutor (WebSocket): 1.3.0.0"})
	st.ProbeStatusText.Set("Verified 1 role")
	tt.Frame()
	if !tt.HasText("Realtime Tutor (WebSocket): 1.3.0.0") {
		t.Fatalf("expected activated role checklist rendered, texts=%v", tt.Texts())
	}
	if err := tt.Click("Verify & Apply"); err != nil {
		t.Fatalf("click Verify & Apply: %v", err)
	}
	if verifyCalls != 1 || gotPlatform != config.PlatformDoubao || gotPrimary != "voice-key-sample" || gotSecondary != "ark-key-sample" {
		t.Fatalf("unexpected verify payload: calls=%d p=%q k1=%q k2=%q reg=%q ws=%q url=%q",
			verifyCalls, gotPlatform, gotPrimary, gotSecondary, gotRegion, gotWS, gotCustomURL)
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

	// Custom Gateway shows Base URL input.
	if err := tt.Click(platformDisplayLabel(config.PlatformCustomGateway, LangEN)); err != nil {
		t.Fatalf("select Custom Gateway pill: %v", err)
	}
	st.CustomBaseURLDraft.Set("https://example.com/v1")
	tt.Frame()
	if err := tt.Click("Verify & Apply"); err != nil {
		t.Fatalf("click Verify & Apply for custom gateway: %v", err)
	}
	if gotPlatform != config.PlatformCustomGateway || gotCustomURL != "https://example.com/v1" {
		t.Fatalf("expected custom gateway callback payload, got p=%q url=%q", gotPlatform, gotCustomURL)
	}
}

func TestOnboardingV070_Step2LocalAndCLISubviews(t *testing.T) {
	mygoui.TakeTurn(t)
	langSig := mygoui.NewSignal(LangZH)
	st := NewOnboardingUIState(langSig, control.OnboardingState{Step: control.OnboardingStepProviderSetup}, control.PermissionSnapshot{})
	storeOff := false
	st.storeModeForTest = &storeOff

	// Local subview: Continue while downloading.
	st.ChooseAISubview.Set("local")
	st.LocalDownloadBusy.Set(true)
	st.LocalDownloadPct.Set(42)
	bgClicks := 0
	st.OnContinueLocalBackground = func() { bgClicks++ }

	tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 596)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("42%") || !tt.HasText("后台下载，先继续") {
		t.Fatalf("expected local download progress & continue button, texts=%v", tt.Texts())
	}
	if err := tt.Click("后台下载，先继续"); err != nil {
		t.Fatalf("click continue while downloading: %v", err)
	}
	if bgClicks != 1 {
		t.Fatalf("expected OnContinueLocalBackground called once, got %d", bgClicks)
	}

	// CLI subview: Tier-1 badges + Tier-2 opt-in toggle.
	st.ChooseAISubview.Set("cli")
	st.SetCLIAgents([]OnboardingCLIAgent{
		{ID: "codex", DisplayName: "Codex", Tier: 1, Installed: true, ReadOnlyVerified: true},
		{ID: "opencode", DisplayName: "OpenCode", Tier: 1, Installed: true},
		{ID: "agy", DisplayName: "Antigravity agy", Tier: 2, Installed: true},
	})
	var discoverTier2 []bool
	var selectedAgent string
	st.OnDiscoverCLI = func(allow bool) { discoverTier2 = append(discoverTier2, allow) }
	st.OnSelectCLI = func(id string, allow bool) { selectedAgent = id }
	tt.Frame()

	for _, name := range []string{"Codex", "OpenCode", "Claude Code", "Pi"} {
		if !tt.HasText(name) {
			t.Fatalf("missing Tier-1 CLI %q, texts=%v", name, tt.Texts())
		}
	}
	if !tt.HasText("已验证只读") || !tt.HasText("回合制看屏引导，不含全双工实时语音。") {
		t.Fatalf("expected verified badge & honest turn-based caveat, texts=%v", tt.Texts())
	}
	// Tier-2 agents hidden until opt-in.
	for _, t2 := range []string{"Antigravity agy", "Kimi Code", "Cursor", "Copilot", "Gemini", "Qoder", "CodeBuddy", "Qwen Code"} {
		if tt.HasText(t2) {
			t.Fatalf("Tier-2 agent %q must stay hidden before explicit opt-in", t2)
		}
	}

	if err := tt.Click("Codex"); err != nil {
		t.Fatalf("select Codex: %v", err)
	}
	if selectedAgent != "codex" {
		t.Fatalf("expected selectedAgent='codex', got %q", selectedAgent)
	}

	st.CLITier2OptIn.Set(true)
	tt.Frame()
	for _, t2 := range []string{"Antigravity agy", "Kimi Code", "Cursor", "Copilot", "Gemini", "Qoder", "CodeBuddy", "Qwen Code"} {
		if !tt.HasText(t2) {
			t.Fatalf("missing Tier-2 CLI %q after opt-in, texts=%v", t2, tt.Texts())
		}
	}
	// Verify Store mode never renders CLI subview even if ChooseAISubview == "cli".
	storeOn := true
	stStore := NewOnboardingUIState(mygoui.NewSignal(LangEN), control.OnboardingState{Step: control.OnboardingStepProviderSetup}, control.PermissionSnapshot{})
	stStore.storeModeForTest = &storeOn
	stStore.ChooseAISubview.Set("cli")
	ttStore := mygoui.NewTester(func() { RenderOnboarding(stStore) }, 720, 596)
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

	tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 596)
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

	tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 596)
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
		"一键运行 1 个内置 Desktop Skill",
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

	// ResetTransientForOnboarding must clear every transient draft/probe/CLI/coach field.
	st.ChooseAICard.Set("apikey")
	st.ChooseAISubview.Set("apikey")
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
	st.SetActivatedRoles([]string{"role1"})
	st.SetCLIAgents([]OnboardingCLIAgent{{ID: "codex", DisplayName: "Codex", Tier: 1, Installed: true}})
	st.CLITier2OptIn.Set(true)
	st.SelectedCLIID.Set("codex")
	st.ResetTransientForOnboarding()
	if st.ChooseAICard.Get() != "primary" || st.ChooseAISubview.Get() != "" || st.APIKeyDraft.Get() != "" || st.SecondaryKeyDraft.Get() != "" ||
		st.CustomBaseURLDraft.Get() != "" || st.BailianRegion.Get() != string(config.QwenRegionCN) || st.BailianWorkspaceDraft.Get() != "" ||
		st.PrefixHintText.Get() != "" || st.ProbeStatusText.Get() != "" || st.ProbeStatusError.Get() ||
		st.ProbeBusy.Get() || st.LocalDownloadBusy.Get() || st.LocalDownloadPct.Get() != 0 ||
		len(st.ActivatedRoles.Get()) != 0 || len(st.CLIAgents.Get()) != 0 ||
		st.CLITier2OptIn.Get() || st.SelectedCLIID.Get() != "" || st.ShortcutVerified.Get() ||
		st.CoachTaskCircleDone.Get() || st.CoachTaskSkillDone.Get() || st.CoachTaskSafetyDone.Get() {
		t.Fatal("ResetTransientForOnboarding left stale transient state behind")
	}
}

func TestOnboardingV070_ZeroScrollAt720x596AllSubviews(t *testing.T) {
	mygoui.TakeTurn(t)
	cases := []struct {
		name    string
		step    control.OnboardingStep
		subview string
		plat    config.PlatformID
		tier2   bool
	}{
		{"welcome", control.OnboardingStepWelcome, "", config.PlatformBailian, false},
		{"choose_ai_grid", control.OnboardingStepProviderSetup, "", config.PlatformBailian, false},
		{"choose_ai_apikey_bailian", control.OnboardingStepProviderSetup, "apikey", config.PlatformBailian, false},
		{"choose_ai_apikey_doubao", control.OnboardingStepProviderSetup, "apikey", config.PlatformDoubao, false},
		{"choose_ai_apikey_custom", control.OnboardingStepProviderSetup, "apikey", config.PlatformCustomGateway, false},
		{"choose_ai_local", control.OnboardingStepProviderSetup, "local", config.PlatformBailian, false},
		{"choose_ai_cli_t1", control.OnboardingStepProviderSetup, "cli", config.PlatformBailian, false},
		{"choose_ai_cli_t2", control.OnboardingStepProviderSetup, "cli", config.PlatformBailian, true},
		{"permissions_denied_finder", control.OnboardingStepPermissions, "", config.PlatformBailian, false},
		{"practice_coach", control.OnboardingStepPractice, "", config.PlatformBailian, false},
		{"complete", control.OnboardingStepComplete, "", config.PlatformBailian, false},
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
			st.SelectedPlatform.Set(tc.plat)
			st.CLITier2OptIn.Set(tc.tier2)
			st.LocalDownloadBusy.Set(true)
			st.LocalDownloadPct.Set(68)
			tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 596)
			tt.Frame()
			tt.Advance(300 * time.Millisecond)
			tt.Frame()
			if tt.SurfaceScrollsAt(mygoui.Point{X: 360, Y: 300}, -60) || tt.SurfaceScrollsAt(mygoui.Point{X: 360, Y: 300}, 60) {
				tt.Close()
				t.Fatalf("case=%s lang=%s: overflow scroll detected at 720x596", tc.name, lang)
			}
			if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
				tt.Close()
				t.Fatalf("case=%s lang=%s: reactivity warnings untracked=%v static=%v", tc.name, lang, tt.Untracked(), tt.StaticEffects())
			}
			tt.Close()
		}
	}
}

func TestOnboardingV070_GaugeOrderFullHeightRailFooterPinAndVersion(t *testing.T) {
	mygoui.TakeTurn(t)
	if AppVersion != "0.7.0" {
		t.Fatalf("expected AppVersion='0.7.0', got %q", AppVersion)
	}

	// W3: Gauge index order MUST match OnboardingMachine progression monotonically.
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

	// W6: Left gauge rail spans full 596px height AND footer CTA stays bottom-anchored across every step.
	st := NewOnboardingUIState(mygoui.NewSignal(LangEN), control.OnboardingState{Step: control.OnboardingStepWelcome}, control.PermissionSnapshot{
		ScreenRecording: "denied",
		Microphone:      "not_determined",
	})
	st.showFinderRevealForTest = true
	tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 596)
	defer tt.Close()

	stepCTAs := []struct {
		step control.OnboardingStep
		cta  string
	}{
		{control.OnboardingStepWelcome, copyFor(LangEN).OnbStartBtn},
		{control.OnboardingStepPermissions, copyFor(LangEN).OnbNextBtn},
		{control.OnboardingStepProviderSetup, "Continue with Google Gemini"},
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
		if rail.Y != 0 || rail.H < 595 {
			t.Fatalf("step=%s: Setup Gauge rail must span full 596px height, got y=%.1f h=%.1f", tc.step, rail.Y, rail.H)
		}
		ctaRect, ok := tt.Find(tc.cta)
		if !ok {
			t.Fatalf("step=%s: missing footer CTA %q, texts=%v", tc.step, tc.cta, tt.Texts())
		}
		bottom := ctaRect.Y + ctaRect.H
		if bottom < 540 || bottom > 590 {
			t.Fatalf("step=%s: footer CTA %q should be pinned near bottom of 596px window, got y=%.1f h=%.1f bottom=%.1f",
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

	// W7: Tip banner fits concisely without truncation indicator at 720px and 680px.
	for _, lang := range []Language{LangZH, LangEN} {
		tip := v050Label(lang, "onb_beginner_free_tip")
		if strings.Contains(tip, "...") || strings.Contains(tip, "…") {
			t.Fatalf("lang=%s: tip string contains ellipsis: %q", lang, tip)
		}
	}
}

func TestOnboardingV070_FinalPiReviewShardCRegressions(t *testing.T) {
	mygoui.TakeTurn(t)

	// 1. P0-1: Typing character-by-character into API Key input MUST keep focus and never drop chars.
	langSig := mygoui.NewSignal(LangEN)
	st := NewOnboardingUIState(langSig, control.OnboardingState{Step: control.OnboardingStepProviderSetup}, control.PermissionSnapshot{})
	st.ChooseAISubview.Set("apikey")
	st.SelectedPlatform.Set(config.PlatformBailian)

	tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 596)
	defer tt.Close()
	tt.Frame()

	inputRect, ok := tt.Find("API Key Input")
	if !ok {
		t.Fatalf("missing API Key Input; texts=%v", tt.Texts())
	}
	tt.ClickAt(inputRect.Center())
	tt.Frame()
	wantKey := "sk-sp-testKey12345"
	tt.Type(wantKey)
	tt.Frame()
	if got := st.APIKeyDraft.Get(); got != wantKey {
		t.Fatalf("P0-1: APIKeyDraft lost characters during typing: got %q, want %q", got, wantKey)
	}
	// Updating prefix hint / region / probe status must preserve focus and workspace draft typing.
	wsRect, ok := tt.Find("Bailian Workspace ID")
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
		t.Fatalf("P0-1: BailianWorkspaceDraft lost on region toggle: got %q", got)
	}
	// Probe status updates while typing into API key input keep input intact.
	tt.ClickAt(inputRect.Center())
	tt.Frame()
	st.SetProbeStatus("Verification failed: invalid API key", true)
	tt.Frame()
	tt.Type("-Z")
	tt.Frame()
	if got := st.APIKeyDraft.Get(); got != wantKey+"-Z" {
		t.Fatalf("P0-1: typing after SetProbeStatus lost focus/chars: got %q, want %q", got, wantKey+"-Z")
	}

	// 2. P2-4: Probe error renders in Probe Error banner (and hides role checkmarks).
	st.SetActivatedRoles([]string{"Should Hide On Error"})
	tt.Frame()
	if _, ok := tt.Find("Probe Error"); !ok {
		t.Fatalf("P2-4: expected Probe Error banner when ProbeStatusError=true; texts=%v", tt.Texts())
	}
	if tt.HasText("Should Hide On Error") {
		t.Fatalf("P2-4: role checkmarks must be hidden when ProbeStatusError=true")
	}
	// Even direct ProbeStatusText failure wording with empty roles triggers red error banner.
	st.SetActivatedRoles(nil)
	st.ProbeStatusError.Set(false)
	st.ProbeStatusText.Set("Verification failed (existing config unchanged): bad key")
	tt.Frame()
	if _, ok := tt.Find("Probe Error"); !ok {
		t.Fatalf("P2-4: expected heuristic Probe Error banner for direct ProbeStatusText failure")
	}

	// 3. P2-6: CLI subview Next button is disabled until a ReadOnlyVerified agent is selected.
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
		t.Fatalf("P2-6: Next must stay disabled for unverified CLI agent, got contCalls=%d", contCalls)
	}
	if err := tt.Click(copyFor(LangEN).OnbSkipProviderBtn); err != nil {
		t.Fatalf("click Skip while Next disabled: %v", err)
	}
	if skipCalls != 1 {
		t.Fatalf("P2-6: Skip must remain clickable, got skipCalls=%d", skipCalls)
	}
	if err := tt.Click("Codex"); err != nil {
		t.Fatalf("select verified Codex: %v", err)
	}
	tt.Frame()
	if err := tt.Click(copyFor(LangEN).OnbNextBtn); err != nil {
		t.Fatalf("click enabled Next button: %v", err)
	}
	if contCalls != 1 {
		t.Fatalf("P2-6: Next must work once verified CLI agent is selected, got contCalls=%d", contCalls)
	}

	// 4. P2-10: Local subview button accessibility label matches visible text.
	st.ChooseAISubview.Set("local")
	tt.Frame()
	if _, ok := tt.Find(v070For(LangEN).OnbLocalOpenSettingsBtn); !ok {
		t.Fatalf("P2-10: expected local settings button label %q", v070For(LangEN).OnbLocalOpenSettingsBtn)
	}
	if _, ok := tt.Find(copyFor(LangEN).OnbConfigureBYOKBtn); ok {
		t.Fatalf("P2-10: stale label %q should no longer appear on local subview", copyFor(LangEN).OnbConfigureBYOKBtn)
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
