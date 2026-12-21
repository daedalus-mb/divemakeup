package ui

import (
	"image"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
)

func TestLiveBarCompactIslandMiniOrbRMSAndDesiredSize(t *testing.T) {
	lb := NewCompactLiveBarState(LangZH, 1)
	if !lb.CompactIsland.Get() {
		t.Fatal("NewCompactLiveBarState must default CompactIsland=true")
	}
	if w, h := lb.DesiredSize(); w != 260 || h != 44 {
		t.Fatalf("expected compact resting size 260x44, got %dx%d", w, h)
	}
	opts := LiveBarWindowOptions(lb)
	if opts.Width != 260 || opts.Height != 44 || !opts.DisableFocus || !opts.Panel || !opts.AlwaysOnTop {
		t.Fatalf("unexpected compact LiveBarWindowOptions: %+v", opts)
	}
	if opts.Vibrancy != mygo.VibrancyNone || opts.CornerRadius != 0 {
		t.Fatalf("LiveBarWindowOptions must use VibrancyNone and CornerRadius=0 to avoid grey backdrop, got vibrancy=%v radius=%d", opts.Vibrancy, opts.CornerRadius)
	}

	// Verify 8-locale LiveBar switch cycle visits all 8 distinct concrete languages.
	seenLangs := make(map[Language]bool)
	cur := LangZH
	for i := 0; i < 8; i++ {
		if seenLangs[cur] {
			t.Fatalf("nextLiveBarLanguage cycled early at step %d: %v", i, cur)
		}
		seenLangs[cur] = true
		cur = nextLiveBarLanguage(cur)
	}
	if cur != LangZH || len(seenLangs) != 8 {
		t.Fatalf("expected full 8-locale cycle returning to LangZH, got cur=%v count=%d", cur, len(seenLangs))
	}

	// Verify ExecTaskActive / ExecTaskStage / OnCancelExecTask wiring.
	var execCancelled int
	lbExec := NewCompactLiveBarState(LangZH, 1)
	lbExec.OnCancelExecTask = func() { execCancelled++ }
	ttExec := mygoui.NewTester(func() { RenderLiveBar(lbExec) }, 260, 44)
	defer ttExec.Close()
	lbExec.ExecTaskActive.Set(true)
	lbExec.ExecTaskStage.Set("正在执行")
	ttExec.Frame()
	if !ttExec.HasText("正在执行") {
		t.Fatalf("expected ExecTaskStage displayed on compact bar; texts=%v", ttExec.Texts())
	}
	if err := ttExec.Click(copyFor(LangZH).Stop); err != nil {
		t.Fatalf("click Stop during ExecTaskActive: %v", err)
	}
	if execCancelled != 1 {
		t.Fatalf("expected OnCancelExecTask called once, got %d", execCancelled)
	}

	var sizes [][2]int
	lb.OnDesiredSize = func(w, h int) { sizes = append(sizes, [2]int{w, h}) }
	var openedModes []IslandSheetMode
	lb.OnOpenIslandSheet = func(m IslandSheetMode) { openedModes = append(openedModes, m) }
	var stopCalls, abortCalls int
	var pttStates []bool
	lb.OnStop = func() { stopCalls++ }
	lb.OnAbortPTT = func() { abortCalls++ }
	lb.OnTogglePTT = func(v bool) { pttStates = append(pttStates, v) }
	lb.ReduceMotion.Set(true)

	tt := mygoui.NewTester(func() { RenderLiveBar(lb) }, 260, 44)
	defer tt.Close()
	tt.Frame()

	// Record resting right-hand action slot coordinates (Blue Mic).
	micRect, ok := tt.Find(copyFor(LangZH).PTTIdle)
	if !ok {
		t.Fatalf("expected idle Mic button on compact LiveBar; texts=%v", tt.Texts())
	}

	// Switch to Listening -> Teal tap-to-send button must occupy the EXACT same pixel coordinate.
	lb.Listening.Set(true)
	lb.MicRMS.Set(0.0)
	tt.Frame()
	imgLow := tt.Image()
	sendRect, ok := tt.Find(v0711Label(LangZH, "voice_tap_to_send"))
	if !ok {
		t.Fatalf("expected tap-to-send button while listening on compact LiveBar; texts=%v", tt.Texts())
	}
	if micRect != sendRect {
		t.Fatalf("right action slot jumped! micRect=%+v sendRect=%+v", micRect, sendRect)
	}

	// Raising real MicRMS must visibly change the rendered wave bars.
	lb.MicRMS.Set(0.92)
	tt.Frame()
	imgHigh := tt.Image()
	if diff := pixelDiffRatio(imgLow, imgHigh, image.Rectangle{}, 6); diff <= 0.0001 {
		t.Fatalf("expected MicRMS 0.0 -> 0.92 to visibly change wave bars, diff=%.6f", diff)
	}

	// Clicking the active voice button MUST commit via OnTogglePTT(false) WITHOUT calling OnAbortPTT or OnStop.
	tt.Press(sendRect.Center(), 0)
	tt.Release(sendRect.Center())
	tt.Frame()
	if stopCalls != 0 || abortCalls != 0 || len(pttStates) != 1 || pttStates[0] || lb.Listening.Get() {
		t.Fatalf("unexpected voice-send semantics: stop=%d abort=%d ptt=%v listening=%v", stopCalls, abortCalls, pttStates, lb.Listening.Get())
	}

	// Prompt & hover Gear clicks route cleanly to OnOpenIslandSheet.
	if err := tt.Click("问我..."); err != nil {
		t.Fatalf("click compact prompt area: %v", err)
	}
	lb.Hovered.Set(true)
	tt.Frame()
	if err := tt.Click("快捷设置"); err != nil {
		t.Fatalf("click compact gear icon: %v", err)
	}
	if len(openedModes) != 2 || openedModes[0] != IslandModePrompt || openedModes[1] != IslandModeSettings {
		t.Fatalf("unexpected OnOpenIslandSheet modes: %v", openedModes)
	}

	// Clicking left Mascot Orb collapses 260x44 -> 44x44 mini-orb, and clicking again restores 260x44.
	if err := tt.Click("收起为悬浮球"); err != nil {
		t.Fatalf("collapse to mini-orb: %v", err)
	}
	tt.Frame()
	if w, h := lb.DesiredSize(); w != 44 || h != 44 {
		t.Fatalf("expected mini-orb size 44x44, got %dx%d", w, h)
	}
	if err := tt.Click("展开 Dive Makeup"); err != nil {
		t.Fatalf("expand from mini-orb: %v", err)
	}
	tt.Frame()
	if w, h := lb.DesiredSize(); w != 260 || h != 44 {
		t.Fatalf("expected expanded compact size 260x44, got %dx%d", w, h)
	}
	if len(sizes) < 2 {
		t.Fatalf("expected OnDesiredSize notifications across collapse/expand, got %v", sizes)
	}

	// Urgent issue banner expands compact bar width to 520 so buttons never clip.
	iss := control.NewIssue(control.IssueNetworkDisconnected)
	lb.SetIssue(&iss)
	if w, h := lb.DesiredSize(); w != liveBarWindowWidth || h <= 44 {
		t.Fatalf("expected issue expansion width=%d height>44, got %dx%d", liveBarWindowWidth, w, h)
	}
	lb.SetIssue(nil)

	// OnDesiredHeight fallback when OnDesiredSize is nil.
	var fallbackHeights []int
	lbFallback := NewCompactLiveBarState(LangEN, 1)
	lbFallback.OnDesiredHeight = func(h int) { fallbackHeights = append(fallbackHeights, h) }
	ttFB := mygoui.NewTester(func() { RenderLiveBar(lbFallback) }, 260, 44)
	defer ttFB.Close()
	ttFB.Frame()
	lbFallback.SetTranscript("Look at the export button.")
	ttFB.Frame()
	if len(fallbackHeights) == 0 || fallbackHeights[len(fallbackHeights)-1] <= 44 {
		t.Fatalf("expected OnDesiredHeight fallback updates, got %v", fallbackHeights)
	}

	// Legacy constructor must remain 520x66 with CompactIsland=false.
	legacy := NewLiveBarState(LangEN, 1)
	if legacy.CompactIsland.Get() {
		t.Fatal("legacy NewLiveBarState must keep CompactIsland=false")
	}
	if w, h := legacy.DesiredSize(); w != liveBarWindowWidth || h != liveBarCompactH {
		t.Fatalf("expected legacy size %dx%d, got %dx%d", liveBarWindowWidth, liveBarCompactH, w, h)
	}
}

func TestIslandSheetStreamingDiffDraftPreservedActionSlotLocalCmdAndTwoStageEsc(t *testing.T) {
	now := time.Now()
	escCtrl := NewTwoStageEscController(func() time.Time { return now })

	qi := NewQuickInputState(LangZH)
	qi.EscCtrl = escCtrl

	var submitted []string
	var localCmds []LocalCommandAction
	var stopCalls, micCalls, closeCalls int
	qi.OnSubmit = func(s string) { submitted = append(submitted, s) }
	qi.OnLocalCommand = func(cmd LocalCommandAction) bool {
		localCmds = append(localCmds, cmd)
		return true
	}
	qi.OnStop = func() { stopCalls++ }
	qi.OnToggleMic = func() { micCalls++ }
	qi.OnClose = func() { closeCalls++ }

	tt := mygoui.NewTester(func() { RenderQuickInput(qi) }, 368, 560)
	defer tt.Close()
	tt.Frame()

	// 0. Prompt width matches Settings & Reply (368px, zero horizontal jump) while legacy QuickInputWindowOptions stays 540x108.
	if w, h := qi.DesiredSize(); w != 368 || h != 56 {
		t.Fatalf("expected IslandSheet prompt size 368x56, got %dx%d", w, h)
	}
	if opts := IslandSheetWindowOptions(qi); opts.Width != 368 || opts.Height != 56 {
		t.Fatalf("expected IslandSheetWindowOptions 368x56, got %dx%d", opts.Width, opts.Height)
	}
	if legacyOpts := QuickInputWindowOptions(NewQuickInputState(LangEN)); legacyOpts.Width != 540 || legacyOpts.Height != 108 {
		t.Fatalf("legacy QuickInputWindowOptions must stay 540x108, got %dx%d", legacyOpts.Width, legacyOpts.Height)
	}
	if tt.HasText("Esc") {
		t.Fatalf("IslandSheet top bar must use compact × close button instead of wide Esc pill; texts=%v", tt.Texts())
	}
	if _, ok := tt.Find(copyFor(LangZH).Cancel); !ok {
		t.Fatalf("IslandSheet close button must preserve Cancel accessibility label")
	}

	// 1. Empty draft + OnToggleMic != nil -> Blue Mic button.
	micRect, ok := tt.Find(copyFor(LangZH).PTTIdle)
	if !ok {
		t.Fatalf("expected Blue Mic button when draft is empty and OnToggleMic is set")
	}
	if err := tt.Click(copyFor(LangZH).PTTIdle); err != nil {
		t.Fatalf("click Mic button: %v", err)
	}
	if micCalls != 1 {
		t.Fatalf("expected OnToggleMic called once, got %d", micCalls)
	}

	// 2. Non-empty draft -> White Send ↑ at exact same coordinate.
	qi.Draft.Set("保留草稿测试")
	tt.Frame()
	sendRect, ok := tt.Find(copyFor(LangZH).Submit)
	if !ok {
		t.Fatalf("expected Send button when draft is non-empty")
	}
	if micRect != sendRect {
		t.Fatalf("action slot moved between Mic and Send: mic=%+v send=%+v", micRect, sendRect)
	}

	// 3. Toggle into IslandModeSettings and back -> Draft MUST stay untouched!
	if err := tt.Click("快捷设置"); err != nil {
		t.Fatalf("open Quick Settings drawer: %v", err)
	}
	tt.Frame()
	if qi.Mode.Get() != IslandModeSettings {
		t.Fatalf("expected IslandModeSettings, got %v", qi.Mode.Get())
	}
	if w, _ := qi.DesiredSize(); w != 368 {
		t.Fatalf("expected expanded width 368 in IslandModeSettings, got %d", w)
	}
	if qi.Draft.Get() != "保留草稿测试" {
		t.Fatalf("opening settings altered draft: %q", qi.Draft.Get())
	}
	if err := tt.Click("快捷设置"); err != nil {
		t.Fatalf("close Quick Settings drawer: %v", err)
	}
	tt.Frame()
	if qi.Draft.Get() != "保留草稿测试" {
		t.Fatalf("closing settings altered draft: %q", qi.Draft.Get())
	}

	// 4. Streaming reply paragraph diff stability + dynamic follow-up placeholder.
	qi.UpdateStreamingReply("第一段保持不变。\n\n第二段正在生成…")
	tt.Frame()
	if qi.Mode.Get() != IslandModeReply {
		t.Fatalf("expected IslandModeReply after streaming reply, got %v", qi.Mode.Get())
	}
	if w, _ := qi.DesiredSize(); w != 368 {
		t.Fatalf("expected expanded width 368 in IslandModeReply, got %d", w)
	}
	p1Before := qi.ReplyParagraphs.Peek()[0]
	qi.UpdateStreamingReply("第一段保持不变。\n\n第二段已经完成。\n\n第三段新增内容。")
	tt.Frame()
	paras := qi.ReplyParagraphs.Peek()
	if len(paras) != 3 || paras[0] != p1Before || paras[1] != "第二段已经完成。" || paras[2] != "第三段新增内容。" {
		t.Fatalf("unexpected streaming reply paragraphs: %+v", paras)
	}
	if !tt.HasText("第一段保持不变。") || !tt.HasText("第三段新增内容。") {
		t.Fatalf("expected rendered reply paragraphs in UI tree; texts=%v", tt.Texts())
	}
	// Follow-up placeholder appears when ReplyParagraphs is non-empty (verify via Find / AccessAll in EN too).
	qi.Draft.Set("")
	qi.Lang.Set(LangEN)
	tt.Frame()
	if _, ok := tt.Find("Ask a follow-up..."); !ok {
		t.Fatalf("expected follow-up placeholder when reply exists; access=%+v texts=%v", tt.AccessAll(), tt.Texts())
	}
	qi.Lang.Set(LangZH)
	tt.Frame()

	// 5. Busy -> White Stop ■ at exact same coordinate.
	qi.Busy.Set(true)
	tt.Frame()
	stopRect, ok := tt.Find(copyFor(LangZH).Stop)
	if !ok {
		t.Fatalf("expected Stop button when Busy=true")
	}
	if micRect != stopRect {
		t.Fatalf("action slot moved between Mic and Stop: mic=%+v stop=%+v", micRect, stopRect)
	}

	// 6. Two-stage Esc: Busy -> EmergencyStop (arms 1s), second Esc within 1s -> Hide!
	tt.Key(0, mygoui.KeyEscape)
	tt.Frame()
	if stopCalls != 1 || closeCalls != 0 {
		t.Fatalf("first Esc while busy must stop without closing: stop=%d close=%d", stopCalls, closeCalls)
	}
	if !strings.Contains(qi.StatusHint.Get(), "Esc") {
		t.Fatalf("expected two-stage Esc hint, got %q", qi.StatusHint.Get())
	}
	qi.Busy.Set(false)
	now = now.Add(500 * time.Millisecond)
	tt.Key(0, mygoui.KeyEscape)
	tt.Frame()
	if closeCalls != 1 {
		t.Fatalf("second Esc within 1s must hide IslandSheet, got closeCalls=%d", closeCalls)
	}

	// Idle + drawerOpen (not armed) -> Esc closes drawer to IslandModePrompt without hiding.
	qi.Mode.Set(IslandModeSettings)
	tt.Frame()
	tt.Key(0, mygoui.KeyEscape)
	tt.Frame()
	if qi.Mode.Get() != IslandModePrompt || closeCalls != 1 {
		t.Fatalf("Esc with open drawer must close drawer only: mode=%v close=%d", qi.Mode.Get(), closeCalls)
	}

	// Verify dynamic tight IslandModeReply height (W2).
	qi.StatusHint.Set("")
	qi.ErrorText.Set("")
	qi.Mode.Set(IslandModeReply)
	qi.ReplyParagraphs.Set(nil)
	if w, h := qi.DesiredSize(); w != 368 || h != 128 {
		t.Fatalf("empty reply height=%dx%d, want 368x128", w, h)
	}
	qi.ReplyParagraphs.Set([]string{"Click the blue Export button in the top-right corner, choose PNG at 2x scale, and save your file to finish."})
	if w, h := qi.DesiredSize(); w != 368 || h < 150 || h > 175 {
		t.Fatalf("3-line EN reply expected 368x[150..175], got %dx%d", w, h)
	}
	qi.ReplyParagraphs.Set([]string{"点击右上角蓝色的导出按钮，选择 PNG 二倍图透明背景格式，最后点击保存即可完成当前作品的高清无损导出。"})
	if w, h := qi.DesiredSize(); w != 368 || h < 150 || h > 175 {
		t.Fatalf("3-line ZH reply expected 368x[150..175], got %dx%d", w, h)
	}
	qi.ReplyParagraphs.Set([]string{strings.Repeat("Long paragraph sentence for scrolling verification. ", 30)})
	if w, h := qi.DesiredSize(); w != 368 || h != 340 {
		t.Fatalf("long reply must clamp to 368x340, got %dx%d", w, h)
	}
	qi.ReplyParagraphs.Set(nil)
	qi.Mode.Set(IslandModePrompt)
	tt.Frame()

	// Verify OnHideBar routes EscActionHideBar separately when provided.
	var hideBarCalls int
	qi.OnHideBar = func() { hideBarCalls++ }
	tt.Key(0, mygoui.KeyEscape)
	tt.Frame()
	if hideBarCalls != 1 || closeCalls != 1 {
		t.Fatalf("EscActionHideBar must call OnHideBar when set: hideBar=%d close=%d", hideBarCalls, closeCalls)
	}
	qi.OnHideBar = nil

	// 7. 0ms local command interception bypasses OnSubmit.
	qi.Draft.Set("清除标注")
	tt.Frame()
	if err := tt.Click(copyFor(LangZH).Submit); err != nil {
		t.Fatalf("submit local command: %v", err)
	}
	tt.Frame()
	if len(localCmds) != 1 || localCmds[0] != LocalCmdClearMarks || len(submitted) != 0 || qi.Draft.Get() != "" {
		t.Fatalf("local command must intercept without calling OnSubmit: local=%v submitted=%v draft=%q", localCmds, submitted, qi.Draft.Get())
	}
	if qi.StatusHint.Get() == "" {
		t.Fatal("expected StatusHint confirmation after local command")
	}

	// Normal question goes through OnSubmit untouched.
	qi.Draft.Set("为什么导出按钮是灰色的？")
	tt.Frame()
	if err := tt.Click(copyFor(LangZH).Submit); err != nil {
		t.Fatalf("submit normal question: %v", err)
	}
	if len(submitted) != 1 || submitted[0] != "为什么导出按钮是灰色的？" || len(localCmds) != 1 {
		t.Fatalf("normal question must call OnSubmit: submitted=%v local=%v", submitted, localCmds)
	}

	// Rejected local command with explicit ErrorText must NOT forward raw text to cloud AI or fake success.
	qi.OnLocalCommand = func(cmd LocalCommandAction) bool {
		qi.ErrorText.Set("No active desktop skill")
		return false
	}
	qi.StatusHint.Set("")
	qi.Draft.Set("下一步")
	tt.Frame()
	if err := tt.Click(copyFor(LangZH).Submit); err != nil {
		t.Fatalf("submit rejected local command: %v", err)
	}
	tt.Frame()
	if len(submitted) != 1 || qi.Draft.Get() != "" || qi.StatusHint.Get() != "" || qi.ErrorText.Get() != "No active desktop skill" {
		t.Fatalf("rejected local command mishandled: submitted=%v draft=%q hint=%q err=%q",
			submitted, qi.Draft.Get(), qi.StatusHint.Get(), qi.ErrorText.Get())
	}
}

func TestQuickSettingsEightRowsAndAllSevenSubpages(t *testing.T) {
	qs := NewQuickSettingsState(LangZH)
	qs.Skills.Set([]QuickSettingsSkillItem{
		{ID: "builtin-export", Name: "Export PNG", Description: "Built-in guide"},
		{ID: "comm-figma", Name: "Figma Auto Layout", Description: "Community pack", Community: true},
	})
	qs.CloudConsentActive.Set(true)
	qs.CloudConsentSummary.Set("Alibaba Cloud Bailian")

	var (
		switchedModel  string
		presetPicked   string
		aiSetupOpened  int
		runSkillID     string
		recStarted     int
		mgrOpened      int
		earconVals     []bool
		showInVals     []QuickSettingsShowIn
		loginVals      []bool
		revoked        int
		osTarget       string
		finderRevealed int
		refreshed      int
		shortcutEdited int
		instructions   string
		fullOpened     int
		updChecked     int
		onbRerun       int
	)
	qs.OnSwitchAIModel = func(id string) { switchedModel = id }
	qs.OnRoutingPresetChange = func(p string) { presetPicked = p }
	qs.OnOpenAISetup = func() { aiSetupOpened++ }
	qs.OnRunSkill = func(id string) { runSkillID = id }
	qs.OnStartSkillRecorder = func() { recStarted++ }
	qs.OnOpenSkillsManager = func() { mgrOpened++ }
	qs.OnEarconsChange = func(v bool) { earconVals = append(earconVals, v) }
	qs.OnShowInChange = func(m QuickSettingsShowIn) { showInVals = append(showInVals, m) }
	qs.OnOpenAtLoginChange = func(v bool) { loginVals = append(loginVals, v) }
	qs.OnRevokeAIConsent = func() { revoked++ }
	qs.OnOpenOSSettings = func(tgt string) { osTarget = tgt }
	qs.OnRevealAppInFinder = func() { finderRevealed++ }
	qs.OnRefreshPermissions = func() { refreshed++ }
	qs.OnOpenShortcutEditor = func() { shortcutEdited++ }
	qs.OnCustomInstructionsChange = func(txt string) { instructions = txt }
	qs.OnOpenFullSettings = func() { fullOpened++ }
	qs.OnCheckUpdates = func() { updChecked++ }
	qs.OnRerunOnboarding = func() { onbRerun++ }

	tt := mygoui.NewTester(func() { RenderQuickSettings(qs) }, QuickSettingsDrawerWidth, 560)
	defer tt.Close()
	tt.Frame()

	// Root 8 rows check (ZH) + honest amber unconfigured & missing-permission labels + zero Save button.
	for _, want := range []string{"你的 AI", "尚未配置", "桌面技能", "语音与音效", "操作安全", "权限", "有项目未打开", "快捷键", "显示在", "登录时打开", "更多", "v0.7.11"} {
		if !tt.HasText(want) {
			t.Fatalf("root ZH missing %q; texts=%v", want, tt.Texts())
		}
	}
	if tt.HasText("保存") || tt.HasText("Save") {
		t.Fatal("Quick Settings must apply instantly with zero Save button")
	}

	// OS-specific Show in labels helper check.
	mMac, dMac, bMac := showInLabelsForOS(LangZH, "darwin")
	if mMac != "菜单栏" || dMac != "程序坞" || bMac != "两者" {
		t.Fatalf("unexpected darwin ZH ShowIn labels: %s %s %s", mMac, dMac, bMac)
	}
	mWin, dWin, bWin := showInLabelsForOS(LangZH, "windows")
	if mWin != "托盘" || dWin != "任务栏" || bWin != "两者" {
		t.Fatalf("unexpected windows ZH ShowIn labels: %s %s %s", mWin, dWin, bWin)
	}

	// Instant-apply Row 7 segment & Open at login toggle.
	if err := tt.Click(mWin); err != nil {
		// On darwin host click darwin label.
		if err2 := tt.Click("菜单栏"); err2 != nil {
			t.Fatalf("click ShowIn segment: %v / %v", err, err2)
		}
	}
	if err := tt.Click("登录时打开"); err != nil {
		t.Fatalf("click Open at login switch: %v", err)
	}
	if len(showInVals) != 1 || showInVals[0] != ShowInMenuBar || len(loginVals) != 1 || !loginVals[0] {
		t.Fatalf("expected instant-apply Row 7 callbacks: showIn=%v login=%v", showInVals, loginVals)
	}

	// All permissions granted -> "已全部开启".
	qs.ScreenPermissionOK.Set(true)
	qs.MicPermissionOK.Set(true)
	tt.Frame()
	if !tt.HasText("已全部开启") {
		t.Fatalf("expected emerald all-set permission label; texts=%v", tt.Texts())
	}

	// Subpage 1: Your AI
	if err := tt.Click("你的 AI"); err != nil {
		t.Fatalf("open Your AI: %v", err)
	}
	tt.Frame()
	if !tt.HasText("推荐") || !tt.HasText("旧 AI 会保持可用") {
		t.Fatalf("Your AI missing suggested badge or atomic switch notice; texts=%v", tt.Texts())
	}
	if !tt.HasText("Google · Gemini 4 Live") || tt.HasText("Google AI Studio · Gemini 4 Live") {
		t.Fatalf("Your AI should show concise single-line Google model title; texts=%v", tt.Texts())
	}
	if gotH := QuickSettingsDesiredHeight(QSYourAI); gotH != 418 {
		t.Fatalf("QuickSettingsDesiredHeight(QSYourAI)=%d, want 418", gotH)
	}
	_ = tt.Click("极速")
	_ = tt.Click("阿里云百炼 · Qwen3.8")
	_ = tt.Click("配置 API 密钥…")
	if presetPicked != "fast" || switchedModel != "bailian_qwen38" || aiSetupOpened != 1 {
		t.Fatalf("Your AI callbacks failed: preset=%q model=%q setup=%d", presetPicked, switchedModel, aiSetupOpened)
	}
	_ = tt.Click("返回")
	tt.Frame()

	// Subpage 2: Desktop Skills
	_ = tt.Click("桌面技能")
	tt.Frame()
	if !tt.HasText("社区") {
		t.Fatalf("Skills subpage missing community badge; texts=%v", tt.Texts())
	}
	_ = tt.Click("Figma Auto Layout")
	_ = tt.Click("录制新技能")
	_ = tt.Click("打开技能管理")
	if runSkillID != "comm-figma" || recStarted != 1 || mgrOpened != 1 {
		t.Fatalf("Skills callbacks failed: run=%q rec=%d mgr=%d", runSkillID, recStarted, mgrOpened)
	}
	_ = tt.Click("返回")
	tt.Frame()

	// Subpage 3: Voice & Sound
	_ = tt.Click("语音与音效")
	tt.Frame()
	_ = tt.Click("轻柔提示音")
	if len(earconVals) != 1 || earconVals[0] != false {
		t.Fatalf("expected Earcons toggle false instant-apply, got %v", earconVals)
	}
	_ = tt.Click("返回")
	tt.Frame()

	// Subpage 4: Safety
	_ = tt.Click("操作安全")
	tt.Frame()
	if !tt.HasText("M1 只读安全底线") {
		t.Fatalf("Safety subpage missing M1 floor summary")
	}
	_ = tt.Click("撤回第三方 AI 数据授权")
	if revoked != 1 || !qs.CloudConsentActive.Get() {
		t.Fatalf("Safety revoke must wait for backend persistence before clearing CloudConsentActive: revoked=%d active=%v", revoked, qs.CloudConsentActive.Get())
	}
	// Simulate backend completing persistence cleanly.
	qs.CloudConsentActive.Set(false)
	tt.Frame()
	_ = tt.Click("返回")
	tt.Frame()

	// Subpage 5: Access
	_ = tt.Click("权限")
	tt.Frame()
	_ = tt.Click("打开系统设置 屏幕录制")
	_ = tt.Click("在 Finder 中定位 Dive Makeup.app")
	_ = tt.Click("刷新状态")
	if osTarget != "screen" || finderRevealed != 1 || refreshed != 1 {
		t.Fatalf("Access callbacks failed: target=%q finder=%d refresh=%d", osTarget, finderRevealed, refreshed)
	}
	_ = tt.Click("返回")
	tt.Frame()

	// Subpage 6: Shortcut
	_ = tt.Click("快捷键")
	tt.Frame()
	_ = tt.Click("修改快捷键…")
	if shortcutEdited != 1 {
		t.Fatalf("Shortcut edit callback failed: %d", shortcutEdited)
	}
	_ = tt.Click("返回")
	tt.Frame()

	// Subpage 7: More (What you can say + Custom Instructions + actions)
	_ = tt.Click("更多")
	tt.Frame()
	if !tt.HasText("常用口令速查") || !tt.HasText("清除标注") || !tt.HasText("个人引导偏好") {
		t.Fatalf("More subpage missing cheat sheet or Custom Instructions; texts=%v", tt.Texts())
	}
	qs.CustomInstructions.Set(strings.Repeat("字", MaxCustomInstructionsRunes+50))
	qs.applyCustomInstructions()
	if got := len([]rune(qs.CustomInstructions.Get())); got != MaxCustomInstructionsRunes || len([]rune(instructions)) != MaxCustomInstructionsRunes {
		t.Fatalf("Custom Instructions must clamp to %d runes, got signal=%d cb=%d", MaxCustomInstructionsRunes, got, len([]rune(instructions)))
	}
	// Because OnCustomInstructionsChange did not mark applied yet, retrying applies again cleanly.
	instructions = ""
	qs.applyCustomInstructions()
	if len([]rune(instructions)) != MaxCustomInstructionsRunes {
		t.Fatalf("expected unacknowledged custom instructions to retry on apply, got len=%d", len([]rune(instructions)))
	}
	qs.MarkCustomInstructionsApplied(instructions)
	instructions = ""
	qs.applyCustomInstructions()
	if instructions != "" {
		t.Fatalf("expected already-applied custom instructions not to re-fire callback, got len=%d", len([]rune(instructions)))
	}
	if err := tt.Click("打开完整高级控制中心"); err != nil {
		t.Fatalf("click full control center: %v", err)
	}
	if err := tt.Click("检查更新"); err != nil {
		t.Fatalf("click check updates: %v", err)
	}
	if err := tt.Click("重新运行新手引导"); err != nil {
		t.Fatalf("click rerun onboarding: %v", err)
	}
	if fullOpened != 1 || updChecked != 1 || onbRerun != 1 {
		t.Fatalf("More callbacks failed: full=%d upd=%d onb=%d", fullOpened, updChecked, onbRerun)
	}

	// Verify EN root rendering too.
	qs.Page.Set(QSRoot)
	qs.Lang.Set(LangEN)
	tt.Frame()
	for _, want := range []string{"Your AI", "Not set up yet", "Desktop Skills", "Voice & Sound", "Safety", "Access", "Shortcut", "Show in", "Open at login", "More"} {
		if !tt.HasText(want) {
			t.Fatalf("root EN missing %q; texts=%v", want, tt.Texts())
		}
	}
}

func TestMatchLocalCommandAll13ENAndZHAndNoFalsePositives(t *testing.T) {
	cases := []struct {
		raw  string
		want LocalCommandAction
	}{
		{"next step", LocalCmdNextStep},
		{"  NEXT! ", LocalCmdNextStep},
		{"下一步。", LocalCmdNextStep},
		{"previous step", LocalCmdPrevStep},
		{"上一步", LocalCmdPrevStep},
		{"replay marks", LocalCmdReplayMarks},
		{"重放标注", LocalCmdReplayMarks},
		{"/clear", LocalCmdClearMarks},
		{"清除标注", LocalCmdClearMarks},
		{"pause", LocalCmdPause},
		{"暂停！", LocalCmdPause},
		{"resume", LocalCmdResume},
		{"继续", LocalCmdResume},
		{"mute mic", LocalCmdMute},
		{"静音", LocalCmdMute},
		{"unmute", LocalCmdUnmute},
		{"取消静音", LocalCmdUnmute},
		{"open skills", LocalCmdOpenSkills},
		{"打开技能", LocalCmdOpenSkills},
		{"open settings", LocalCmdOpenSettings},
		{"打开设置", LocalCmdOpenSettings},
		{"switch display", LocalCmdSwitchDisplay},
		{"切换屏幕", LocalCmdSwitchDisplay},
		{"open sandbox", LocalCmdOpenSandbox},
		{"打开沙盒", LocalCmdOpenSandbox},
		{"emergency stop", LocalCmdStop},
		{"停止！", LocalCmdStop},
		{"show numbers", LocalCmdShowNumbers},
		{"显示编号", LocalCmdShowNumbers},
		{"hide numbers", LocalCmdHideNumbers},
		{"隐藏编号", LocalCmdHideNumbers},
	}

	seen := make(map[LocalCommandAction]bool)
	for _, tc := range cases {
		got, ok := MatchLocalCommand(tc.raw)
		if !ok || got != tc.want {
			t.Fatalf("MatchLocalCommand(%q) = (%v, %v), want (%v, true)", tc.raw, got, ok, tc.want)
		}
		seen[got] = true
	}
	if len(seen) != 15 {
		t.Fatalf("expected all 15 local commands tested, got %d", len(seen))
	}

	// Normal AI questions must NOT be intercepted.
	nonMatches := []string{
		"",
		"   ",
		"why did the next step fail in Figma?",
		"how do I stop a Docker container?",
		"can you explain clear marks and layers?",
		"下一步该点哪个导出格式？",
		"为什么麦克风在 Zoom 里被静音了",
	}
	for _, raw := range nonMatches {
		if got, ok := MatchLocalCommand(raw); ok {
			t.Fatalf("MatchLocalCommand(%q) falsely matched %v", raw, got)
		}
	}

	for _, lang := range []Language{LangZH, LangEN} {
		sheet := LocalCommandCheatSheet(lang)
		if len(sheet) != 17 {
			t.Fatalf("LocalCommandCheatSheet(%s) returned %d items, want 17", lang, len(sheet))
		}
		for _, item := range sheet {
			if item.Action == LocalCmdNone || item.Phrase == "" || item.Description == "" {
				t.Fatalf("invalid cheat sheet item for %s: %+v", lang, item)
			}
			if matched, ok := MatchLocalCommand(item.Phrase); !ok || matched != item.Action {
				t.Fatalf("cheat sheet phrase %q (%s) failed round-trip: got (%v, %v) want %v", item.Phrase, lang, matched, ok, item.Action)
			}
		}
	}
}

func TestHonestDynamicTray(t *testing.T) {
	// 1. Unconfigured AI: NEVER says "Ready", warns honestly, promotes setup to top.
	wantShortcut := formatShortcutDisplayLabel(config.DefaultTogglePTTHotkey)
	var setupCalls, fixCalls, stopCalls int
	for _, tc := range []struct {
		lang       Language
		badTokens  []string
		wantSubstr string
	}{
		{LangEN, []string{"Ready", "就绪"}, "AI not set up yet — Set up..."},
		{LangZH, []string{"Ready", "就绪"}, "尚未配置 AI — 点击设置"},
	} {
		menu := BuildTrayMenuWithState(TrayState{
			Lang:          tc.lang,
			AIConfigured:  false,
			ShortcutLabel: wantShortcut,
			OnOpenSetup:   func() { setupCalls++ },
		}, TrayCallbacks{})
		status := menu.ItemByID("status_summary")
		setup := menu.ItemByID("setup_ai")
		show := menu.ItemByID("show_livebar")
		hide := menu.ItemByID("hide_livebar")
		if status == nil || show == nil || hide == nil {
			t.Fatalf("lang=%s missing required tray items", tc.lang)
		}
		if setup != nil {
			t.Fatalf("lang=%s unconfigured tray must merge setup_ai into status_summary", tc.lang)
		}
		if status.Disabled {
			t.Fatalf("lang=%s unconfigured status_summary must be clickable", tc.lang)
		}
		if !strings.Contains(status.Label, tc.wantSubstr) {
			t.Fatalf("lang=%s status=%q, want substring %q", tc.lang, status.Label, tc.wantSubstr)
		}
		for _, bad := range tc.badTokens {
			if strings.Contains(status.Label, bad) {
				t.Fatalf("lang=%s unconfigured tray status must NEVER contain %q: %q", tc.lang, bad, status.Label)
			}
		}
		if show.Badge != wantShortcut {
			t.Fatalf("lang=%s show_livebar.Badge=%q, want unified shortcut %q", tc.lang, show.Badge, wantShortcut)
		}
		status.Click(status, nil)
	}
	if setupCalls != 2 {
		t.Fatalf("expected setup callback fired twice, got %d", setupCalls)
	}

	// 1b. Optional LiveBarVisible toggles strictly one item with unified shortcut badge.
	visTrue, visFalse := true, false
	shownMenu := BuildTrayMenuWithState(TrayState{
		Lang:           LangEN,
		AIConfigured:   true,
		LiveBarVisible: &visTrue,
		ShortcutLabel:  wantShortcut,
	}, TrayCallbacks{})
	if shownMenu.ItemByID("show_livebar") != nil {
		t.Fatal("LiveBarVisible=true must omit show_livebar")
	}
	if hideItem := shownMenu.ItemByID("hide_livebar"); hideItem == nil || hideItem.Badge != wantShortcut {
		t.Fatalf("LiveBarVisible=true must show hide_livebar with shortcut badge %q, got %+v", wantShortcut, hideItem)
	}
	hiddenMenu := BuildTrayMenuWithState(TrayState{
		Lang:           LangEN,
		AIConfigured:   true,
		LiveBarVisible: &visFalse,
		ShortcutLabel:  wantShortcut,
	}, TrayCallbacks{})
	if hiddenMenu.ItemByID("hide_livebar") != nil {
		t.Fatal("LiveBarVisible=false must omit hide_livebar")
	}
	if showItem := hiddenMenu.ItemByID("show_livebar"); showItem == nil || showItem.Badge != wantShortcut {
		t.Fatalf("LiveBarVisible=false must show show_livebar with shortcut badge %q, got %+v", wantShortcut, showItem)
	}

	// 2. Busy state promotes Stop to top: prefers OnInterrupt when set, falls back to OnStopSession.
	interruptCalls := 0
	busyMenu := BuildTrayMenuWithState(TrayState{
		Lang:          LangZH,
		AIConfigured:  true,
		AISummary:     "阿里云百炼 · Qwen3.8",
		Busy:          true,
		ShortcutLabel: wantShortcut,
	}, TrayCallbacks{
		OnInterrupt:   func() { interruptCalls++ },
		OnStopSession: func() { stopCalls++ },
	})
	stopTop := busyMenu.ItemByID("busy_stop")
	if stopTop == nil || !strings.Contains(stopTop.Label, "停止") {
		t.Fatalf("expected promoted busy_stop item, got %+v", stopTop)
	}
	stopTop.Click(stopTop, nil)
	if interruptCalls != 1 || stopCalls != 0 {
		t.Fatalf("expected busy_stop to prefer OnInterrupt over OnStopSession: interrupt=%d stop=%d", interruptCalls, stopCalls)
	}
	busyFallback := BuildTrayMenuWithState(TrayState{
		Lang:          LangZH,
		AIConfigured:  true,
		Busy:          true,
		ShortcutLabel: wantShortcut,
	}, TrayCallbacks{
		OnStopSession: func() { stopCalls++ },
	})
	stopFB := busyFallback.ItemByID("busy_stop")
	stopFB.Click(stopFB, nil)
	if stopCalls != 1 {
		t.Fatalf("expected busy_stop to fall back to OnStopSession when OnInterrupt is nil, got %d", stopCalls)
	}

	// 3. NeedsPermissionAction promotes fix_permissions to top.
	permMenu := BuildTrayMenuWithState(TrayState{
		Lang:                  LangEN,
		AIConfigured:          true,
		NeedsPermissionAction: true,
		ShortcutLabel:         "Ctrl Shift Space",
		OnFixPermissions:      func() { fixCalls++ },
	}, TrayCallbacks{})
	fixItem := permMenu.ItemByID("fix_permissions")
	if fixItem == nil || !strings.Contains(fixItem.Label, "Permissions") {
		t.Fatalf("expected promoted fix_permissions item, got %+v", fixItem)
	}
	fixItem.Click(fixItem, nil)
	if fixCalls != 1 {
		t.Fatalf("expected fix_permissions to invoke OnFixPermissions, got %d", fixCalls)
	}

	// 4. Configured healthy state reports AI summary honestly.
	okMenu := BuildTrayMenuWithState(TrayState{
		Lang:          LangZH,
		AIConfigured:  true,
		AISummary:     "阿里云百炼 · Qwen3.8",
		ShortcutLabel: wantShortcut,
	}, TrayCallbacks{})
	okStatus := okMenu.ItemByID("status_summary")
	if okStatus == nil || okStatus.Label != "● 阿里云百炼 · Qwen3.8" {
		t.Fatalf("unexpected healthy status item: %+v", okStatus)
	}
	if okMenu.ItemByID("setup_ai") != nil || okMenu.ItemByID("busy_stop") != nil || okMenu.ItemByID("fix_permissions") != nil {
		t.Fatal("healthy tray must not show warning/stop promotions")
	}
}

func TestUnifiedDefaultShortcutAndLiveBarOrbStates(t *testing.T) {
	want := formatShortcutDisplayLabel(config.DefaultTogglePTTHotkey)
	qs := NewQuickSettingsState(LangEN)
	if qs.ShortcutLabel.Get() != want {
		t.Fatalf("QuickSettings default shortcut=%q, want %q", qs.ShortcutLabel.Get(), want)
	}
	onb := NewOnboardingUIState(mygoui.NewSignal(LangEN), control.DefaultOnboardingState(), control.PermissionSnapshot{})
	if onb.ShortcutLabel.Get() != want {
		t.Fatalf("Onboarding default shortcut=%q, want %q", onb.ShortcutLabel.Get(), want)
	}
	if mac := formatShortcutDisplayLabelForOS(config.DefaultTogglePTTHotkey, "darwin"); mac != "⌘ ⇧ Space" {
		t.Fatalf("mac shortcut label=%q, want %q", mac, "⌘ ⇧ Space")
	}
	if lin := formatShortcutDisplayLabelForOS(config.DefaultTogglePTTHotkey, "linux"); lin != "Ctrl Shift Space" {
		t.Fatalf("linux shortcut label=%q, want %q", lin, "Ctrl Shift Space")
	}

	lb := NewCompactLiveBarState(LangEN, 1)
	if lb.currentOrbState() != OrbIdle {
		t.Fatalf("expected OrbIdle initially, got %v", lb.currentOrbState())
	}
	lb.Busy.Set(true)
	if lb.currentOrbState() != OrbThinking {
		t.Fatalf("expected OrbThinking when Busy=true, got %v", lb.currentOrbState())
	}
	lb.Speaking.Set(true)
	if lb.currentOrbState() != OrbSpeaking {
		t.Fatalf("expected OrbSpeaking when Speaking=true, got %v", lb.currentOrbState())
	}
	lb.Busy.Set(false)
	lb.Speaking.Set(false)
	lb.OrbOverride.Set(OrbDone)
	if lb.currentOrbState() != OrbDone {
		t.Fatalf("expected OrbDone override, got %v", lb.currentOrbState())
	}
	lb.OrbOverride.Set(OrbIdle)
	if lb.currentOrbState() != OrbIdle {
		t.Fatalf("expected OrbIdle after clear, got %v", lb.currentOrbState())
	}
}

func TestFinalPiReviewShardC_QuickInputAndQuickSettingsRegressions(t *testing.T) {
	// P1-1 & P2-3: StatusHint clears on submit/error/close/hideBar; UpdateStreamingReply("") returns to Prompt.
	now := time.Now()
	qi := NewQuickInputState(LangEN)
	qi.EscCtrl = NewTwoStageEscController(func() time.Time { return now })
	var submitted []string
	qi.OnSubmit = func(s string) { submitted = append(submitted, s) }
	qi.OnLocalCommand = func(cmd LocalCommandAction) bool {
		if cmd == LocalCmdNextStep {
			qi.ErrorText.Set("no active skill")
			return false
		}
		return true
	}
	tt := mygoui.NewTester(func() { RenderQuickInput(qi) }, 368, 560)
	defer tt.Close()
	tt.Frame()

	// Seed a StatusHint via local command, then submit normal question -> StatusHint clears.
	qi.Draft.Set("clear marks")
	tt.Frame()
	if err := tt.Click(copyFor(LangEN).Submit); err != nil {
		t.Fatalf("submit clear marks: %v", err)
	}
	if qi.StatusHint.Get() == "" {
		t.Fatal("expected StatusHint after local command")
	}
	qi.Draft.Set("normal question")
	tt.Frame()
	if err := tt.Click(copyFor(LangEN).Submit); err != nil {
		t.Fatalf("submit normal question: %v", err)
	}
	if qi.StatusHint.Get() != "" || len(submitted) != 1 {
		t.Fatalf("P1-1: StatusHint must clear on normal submit: hint=%q submitted=%v", qi.StatusHint.Get(), submitted)
	}

	// Rejected local command with ErrorText must clear stale StatusHint.
	qi.StatusHint.Set("stale hint")
	qi.Draft.Set("next step")
	tt.Frame()
	if err := tt.Click(copyFor(LangEN).Submit); err != nil {
		t.Fatalf("submit rejected local command: %v", err)
	}
	if qi.StatusHint.Get() != "" || qi.ErrorText.Get() != "no active skill" {
		t.Fatalf("P1-1: rejected local command must clear stale StatusHint: hint=%q err=%q", qi.StatusHint.Get(), qi.ErrorText.Get())
	}

	// Close clears StatusHint.
	qi.StatusHint.Set("stale close hint")
	if err := tt.Click(copyFor(LangEN).Cancel); err != nil {
		t.Fatalf("click close: %v", err)
	}
	if qi.StatusHint.Get() != "" {
		t.Fatalf("P1-1: closeWin must clear StatusHint, got %q", qi.StatusHint.Get())
	}

	// EscActionHideBar clears StatusHint.
	qi.StatusHint.Set("stale esc hint")
	qi.OnHideBar = func() {}
	tt.Key(0, mygoui.KeyEscape)
	tt.Frame()
	if qi.StatusHint.Get() != "" {
		t.Fatalf("P1-1: EscActionHideBar must clear StatusHint, got %q", qi.StatusHint.Get())
	}

	// P2-3: UpdateStreamingReply("") exits IslandModeReply -> IslandModePrompt without touching IslandModeSettings.
	qi.UpdateStreamingReply("Hello reply")
	if qi.Mode.Peek() != IslandModeReply {
		t.Fatalf("expected IslandModeReply, got %v", qi.Mode.Peek())
	}
	qi.UpdateStreamingReply("")
	if qi.Mode.Peek() != IslandModePrompt {
		t.Fatalf("P2-3: UpdateStreamingReply(\"\") must switch back to IslandModePrompt, got %v", qi.Mode.Peek())
	}
	qi.Mode.Set(IslandModeSettings)
	qi.UpdateStreamingReply("")
	if qi.Mode.Peek() != IslandModeSettings {
		t.Fatalf("P2-3: UpdateStreamingReply(\"\") must not leave IslandModeSettings, got %v", qi.Mode.Peek())
	}

	// P2-8: DesiredSizePeek matches DesiredSize without tracking reactive reads.
	w1, h1 := qi.DesiredSize()
	w2, h2 := qi.DesiredSizePeek()
	if w1 != w2 || h1 != h2 {
		t.Fatalf("P2-8: DesiredSizePeek=%dx%d != DesiredSize=%dx%d", w2, h2, w1, h1)
	}

	// P1-2: CustomInstructions revert inside debounce window MUST still call OnCustomInstructionsChange.
	qs := NewQuickSettingsState(LangEN)
	var calls []string
	qs.OnCustomInstructionsChange = func(text string) {
		calls = append(calls, text)
	}
	qs.MarkCustomInstructionsApplied("saved")
	qs.CustomInstructions.Set("temporary edit")
	qs.applyCustomInstructions()
	qs.CustomInstructions.Set("saved")
	qs.applyCustomInstructions()
	if len(calls) != 2 || calls[0] != "temporary edit" || calls[1] != "saved" {
		t.Fatalf("P1-2: reverting inside debounce must still invoke callback, got %v", calls)
	}
	// Mark applied while edit is still pending with a different draft must keep customInstrPending=true.
	qs.CustomInstructions.Set("newer")
	qs.MarkCustomInstructionsApplied("saved")
	if !qs.customInstrPending {
		t.Fatal("P1-2: MarkCustomInstructionsApplied with stale text must not clear customInstrPending")
	}
	qs.CustomInstructions.Set("saved")
	qs.MarkCustomInstructionsApplied("saved")
	if qs.customInstrPending {
		t.Fatal("P1-2: MarkCustomInstructionsApplied matching current draft must clear customInstrPending")
	}

	// P2-7: Text-only mode Access row shows All set when Screen is granted and Mic is not.
	qs.VoiceEnabled.Set(false)
	qs.ScreenPermissionOK.Set(true)
	qs.MicPermissionOK.Set(false)
	qs.Page.Set(QSRoot)
	ttQS := mygoui.NewTester(func() { RenderQuickSettings(qs) }, QuickSettingsDrawerWidth, 560)
	defer ttQS.Close()
	ttQS.Frame()
	if !ttQS.HasText(v070For(LangEN).QSAccessAllSet) {
		t.Fatalf("P2-7: expected All set in text-only mode when screen granted; texts=%v", ttQS.Texts())
	}
	qs.Page.Set(QSAccess)
	ttQS.Frame()
	if !ttQS.HasText(v070For(LangEN).QSAccessNotRequired) {
		t.Fatalf("P2-7: expected calm Not required text on Mic row; texts=%v", ttQS.Texts())
	}
	if ttQS.HasText(v070For(LangEN).QSAccessNotEnabled) {
		t.Fatalf("P2-7: text-only Mic row must not show Not enabled warning; texts=%v", ttQS.Texts())
	}
}

func TestLiveBarNativeDragHandleThresholdPointerDragAndWayland(t *testing.T) {
	// 1. Native .DragWindow() 6-dot grab handle on 260x44 LiveBar MUST trigger WindowDrags() >= 1.
	lb := NewCompactLiveBarState(LangZH, 1)
	lb.ReduceMotion.Set(true)
	cursor := mygo.Point{X: 100, Y: 100}
	winX, winY := 200, 120
	var moves [][2]int
	var commits [][2]int
	var opened []IslandSheetMode
	lb.OnGetCursorScreenPoint = func() mygo.Point { return cursor }
	lb.OnGetWindowPos = func() (int, int) { return winX, winY }
	lb.OnMoveWindow = func(x, y int) {
		moves = append(moves, [2]int{x, y})
		winX, winY = x, y
	}
	lb.OnCommitWindowDrag = func(x, y int) {
		commits = append(commits, [2]int{x, y})
	}
	lb.OnOpenIslandSheet = func(m IslandSheetMode) {
		opened = append(opened, m)
	}

	tt := mygoui.NewTester(func() { RenderLiveBar(lb) }, 260, 44)
	defer tt.Close()
	tt.Frame()

	dragRect, ok := tt.Find("拖动悬浮条")
	if !ok {
		t.Fatalf("expected 6-dot native drag handle on compact LiveBar; texts=%v", tt.Texts())
	}
	tt.Press(dragRect.Center(), 0)
	tt.Release(dragRect.Center())
	tt.Frame()
	if tt.WindowDrags() < 1 {
		t.Fatalf("expected tt.WindowDrags() >= 1 when pressing 6-dot grab handle, got %d", tt.WindowDrags())
	}
	if len(opened) != 0 || len(moves) != 0 || len(commits) != 0 {
		t.Fatalf("pure drag handle must not trigger click or manual drag callbacks: opened=%v moves=%v commits=%v", opened, moves, commits)
	}

	// 2. Center prompt area: short tap (< 4 DIPs) opens IslandSheet without moving or committing.
	promptRect, ok := tt.Find("问我...")
	if !ok {
		t.Fatalf("expected prompt trigger on compact LiveBar; texts=%v", tt.Texts())
	}
	cursor = mygo.Point{X: 100, Y: 100}
	tt.Press(promptRect.Center(), 0)
	cursor = mygo.Point{X: 102, Y: 102} // sqrt(8) < 4 DIP
	tt.MoveTo(mygoui.Point{X: promptRect.Center().X + 2, Y: promptRect.Center().Y + 2})
	tt.Release(promptRect.Center())
	tt.Frame()
	if len(opened) != 1 || opened[0] != IslandModePrompt || len(moves) != 0 || len(commits) != 0 {
		t.Fatalf("short tap <4px must open prompt without dragging: opened=%v moves=%v commits=%v", opened, moves, commits)
	}

	// 3. Center prompt area: drag >= 4 DIPs calls OnMoveWindow continuously, commits once on release, never clicks.
	cursor = mygo.Point{X: 100, Y: 100}
	winX, winY = 200, 120
	tt.Press(promptRect.Center(), 0)
	cursor = mygo.Point{X: 120, Y: 135}
	tt.MoveTo(mygoui.Point{X: promptRect.Center().X + 20, Y: promptRect.Center().Y + 35})
	if !lb.IsManualDragging() {
		t.Fatal("expected IsManualDragging()==true while dragging >=4px")
	}
	cursor = mygo.Point{X: 145, Y: 160} // Simulate final position read on release (coalesced move).
	tt.Release(promptRect.Center())
	tt.Frame()
	if lb.IsManualDragging() {
		t.Fatal("expected IsManualDragging()==false after release")
	}
	if len(opened) != 1 {
		t.Fatalf("dragging >=4px must NOT fire click: opened=%v", opened)
	}
	if len(moves) < 1 || moves[0] != [2]int{220, 155} || moves[len(moves)-1] != [2]int{245, 180} {
		t.Fatalf("expected OnMoveWindow to start at (220,155) and end at (245,180), got %v", moves)
	}
	if len(commits) != 1 || commits[0] != [2]int{245, 180} {
		t.Fatalf("expected release to recompute coalesced final pos OnCommitWindowDrag(245,180), got %v", commits)
	}

	// 3b. Direct coalesced release (no intermediate PointerMove) still detects >=4px and commits final pos without click.
	moves = nil
	commits = nil
	cursor = mygo.Point{X: 100, Y: 100}
	winX, winY = 245, 180
	lb.ensureDragSession().HandlePointer(mygoui.PointerEvent{Kind: mygoui.PointerPress, Button: 0}, func() {
		opened = append(opened, IslandModePrompt)
	})
	cursor = mygo.Point{X: 105, Y: 100} // dx=5 >= 4 DIP with zero PointerMove
	lb.ensureDragSession().HandlePointer(mygoui.PointerEvent{Kind: mygoui.PointerRelease, Button: 0}, func() {
		opened = append(opened, IslandModePrompt)
	})
	if len(opened) != 1 || len(moves) != 0 || len(commits) != 1 || commits[0] != [2]int{250, 180} {
		t.Fatalf("coalesced release >=4px must commit without clicking: opened=%v moves=%v commits=%v", opened, moves, commits)
	}

	// 4. PointerCancel while dragging commits last target and NEVER clicks.
	moves = nil
	commits = nil
	cursor = mygo.Point{X: 100, Y: 100}
	winX, winY = 245, 180
	tt.Press(promptRect.Center(), 0)
	cursor = mygo.Point{X: 130, Y: 190}
	tt.MoveTo(mygoui.Point{X: promptRect.Center().X + 30, Y: promptRect.Center().Y + 90})
	tt.CancelPress()
	tt.Frame()
	if len(opened) != 1 || len(commits) != 1 || commits[0] != [2]int{275, 270} || lb.IsManualDragging() {
		t.Fatalf("PointerCancel must commit last pos without clicking: opened=%v commits=%v dragging=%v", opened, commits, lb.IsManualDragging())
	}

	// 5. CancelActiveDrag() (OnHide/OnBlur/BeginOpen) aborts drag cleanly and prevents click/commit on release.
	moves = nil
	commits = nil
	cursor = mygo.Point{X: 100, Y: 100}
	winX, winY = 275, 190
	tt.Press(promptRect.Center(), 0)
	cursor = mygo.Point{X: 150, Y: 250}
	tt.MoveTo(mygoui.Point{X: promptRect.Center().X + 50, Y: promptRect.Center().Y + 60})
	lb.CancelActiveDrag()
	tt.Release(promptRect.Center())
	tt.Frame()
	if len(opened) != 1 || len(commits) != 0 || lb.IsManualDragging() {
		t.Fatalf("CancelActiveDrag must drop stale commit and click: opened=%v commits=%v dragging=%v", opened, commits, lb.IsManualDragging())
	}

	// 6. MiniOrb 44x44: drag >=4px moves without expanding; short tap <4px expands.
	lb.CollapsedMini.Set(true)
	tt.Resize(44, 44)
	tt.Frame()
	miniRect, ok := tt.Find("展开 Dive Makeup")
	if !ok {
		t.Fatalf("expected mini-orb expand target; texts=%v", tt.Texts())
	}
	moves = nil
	commits = nil
	cursor = mygo.Point{X: 300, Y: 300}
	winX, winY = 50, 60
	tt.Press(miniRect.Center(), 0)
	cursor = mygo.Point{X: 330, Y: 340}
	tt.MoveTo(mygoui.Point{X: miniRect.Center().X + 30, Y: miniRect.Center().Y + 40})
	tt.Release(miniRect.Center())
	tt.Frame()
	if !lb.CollapsedMini.Get() || len(moves) < 1 || moves[len(moves)-1] != [2]int{80, 100} || len(commits) != 1 || commits[0] != [2]int{80, 100} {
		t.Fatalf("mini-orb drag >=4px must move without expanding: collapsed=%v moves=%v commits=%v", lb.CollapsedMini.Get(), moves, commits)
	}
	cursor = mygo.Point{X: 330, Y: 340}
	tt.Press(miniRect.Center(), 0)
	tt.Release(miniRect.Center())
	tt.Frame()
	if lb.CollapsedMini.Get() {
		t.Fatal("mini-orb short tap must expand LiveBar")
	}

	// 7. Wayland mode (DisableManualPointerDrag=true): short tap works, movement never calls OnMoveWindow/OnCommitWindowDrag.
	lb.DisableManualPointerDrag = true
	tt.Resize(260, 44)
	tt.Frame()
	moves = nil
	commits = nil
	promptRect, ok = tt.Find("问我...")
	if !ok {
		t.Fatalf("expected prompt trigger in Wayland mode")
	}
	cursor = mygo.Point{X: 100, Y: 100}
	tt.Press(promptRect.Center(), 0)
	cursor = mygo.Point{X: 200, Y: 200}
	tt.MoveTo(mygoui.Point{X: promptRect.Center().X + 100, Y: promptRect.Center().Y + 100})
	tt.Release(promptRect.Center())
	tt.Frame()
	if len(moves) != 0 || len(commits) != 0 || len(opened) != 2 || opened[1] != IslandModePrompt {
		t.Fatalf("Wayland mode must skip manual drag and keep click: moves=%v commits=%v opened=%v", moves, commits, opened)
	}

	// 8. Wayland mini-orb 44x44 (Codex #3): outer ring triggers native WindowDrags() >= 1, center orb clicks to expand.
	dragsBefore := tt.WindowDrags()
	lb.CollapsedMini.Set(true)
	tt.Resize(44, 44)
	tt.Frame()
	dragRingRect, ok := tt.Find("拖动悬浮条")
	if !ok {
		t.Fatalf("expected Wayland mini-orb outer native drag ring; texts=%v", tt.Texts())
	}
	expandOrbRect, ok := tt.Find("展开 Dive Makeup")
	if !ok {
		t.Fatalf("expected Wayland mini-orb inner expand target; texts=%v", tt.Texts())
	}
	ringEdge := mygoui.Point{X: dragRingRect.X + 2, Y: dragRingRect.Center().Y}
	tt.Press(ringEdge, 0)
	tt.Release(ringEdge)
	tt.Frame()
	if tt.WindowDrags() < dragsBefore+1 {
		t.Fatalf("expected Wayland mini-orb outer ring to trigger WindowDrags() >= %d, got %d", dragsBefore+1, tt.WindowDrags())
	}
	if !lb.CollapsedMini.Get() || len(moves) != 0 || len(commits) != 0 {
		t.Fatalf("Wayland mini-orb drag ring must not expand or call manual drag: collapsed=%v moves=%v commits=%v", lb.CollapsedMini.Get(), moves, commits)
	}
	tt.ClickAt(expandOrbRect.Center())
	tt.Frame()
	if lb.CollapsedMini.Get() {
		t.Fatal("Wayland mini-orb inner orb click must expand LiveBar")
	}
}

func TestShouldShowTrayForShowInModeCrossPlatform(t *testing.T) {
	cases := []struct {
		goos string
		mode QuickSettingsShowIn
		want bool
	}{
		{"darwin", ShowInMenuBar, true},
		{"darwin", ShowInDock, false},
		{"darwin", ShowInBoth, true},
		{"windows", ShowInMenuBar, true},
		{"windows", ShowInDock, true},
		{"windows", ShowInBoth, true},
		{"linux", ShowInMenuBar, true},
		{"linux", ShowInDock, true},
		{"linux", ShowInBoth, true},
	}
	for _, tc := range cases {
		if got := shouldShowTrayForShowInMode(tc.goos, tc.mode); got != tc.want {
			t.Errorf("shouldShowTrayForShowInMode(%q, %q) = %v, want %v", tc.goos, tc.mode, got, tc.want)
		}
	}
}

func TestSetupTrayWithStateAndAppMenuSingleVisibilityItem(t *testing.T) {
	visTrue, visFalse := true, false
	optsShown := buildTrayOptionsWithState(TrayState{
		Lang:           LangZH,
		AIConfigured:   true,
		LiveBarVisible: &visTrue,
		ShortcutLabel:  formatShortcutDisplayLabel(config.DefaultTogglePTTHotkey),
	}, []byte("png"), TrayCallbacks{})
	if optsShown.Menu.ItemByID("show_livebar") != nil || optsShown.Menu.ItemByID("hide_livebar") == nil {
		t.Fatal("buildTrayOptionsWithState(visible=true) must expose only hide_livebar on first frame")
	}

	optsHidden := buildTrayOptionsWithState(TrayState{
		Lang:           LangEN,
		AIConfigured:   false,
		LiveBarVisible: &visFalse,
		ShortcutLabel:  formatShortcutDisplayLabel(config.DefaultTogglePTTHotkey),
	}, []byte("png"), TrayCallbacks{})
	if optsHidden.Menu.ItemByID("hide_livebar") != nil || optsHidden.Menu.ItemByID("show_livebar") == nil {
		t.Fatal("buildTrayOptionsWithState(visible=false) must expose only show_livebar on first frame")
	}
	if optsHidden.ToolTip != v070For(LangEN).TrayTooltipAINotSetUp {
		t.Fatalf("expected honest unconfigured tooltip, got %q", optsHidden.ToolTip)
	}

	// BuildAppMenuWithVisibility mirrors single Show/Hide toggle cleanly while legacy BuildAppMenu keeps both.
	appShown := BuildAppMenuWithVisibility(LangEN, &visTrue, TrayCallbacks{})
	if appShown.ItemByID("win_show_livebar") != nil || appShown.ItemByID("win_hide_livebar") == nil {
		t.Fatal("BuildAppMenuWithVisibility(visible=true) must expose only win_hide_livebar")
	}
	if hi := appShown.ItemByID("win_hide_livebar"); hi.Accelerator != "CmdOrCtrl+Shift+L" {
		t.Fatalf("expected accelerator CmdOrCtrl+Shift+L on win_hide_livebar, got %q", hi.Accelerator)
	}
	appHidden := BuildAppMenuWithVisibility(LangEN, &visFalse, TrayCallbacks{})
	if appHidden.ItemByID("win_hide_livebar") != nil || appHidden.ItemByID("win_show_livebar") == nil {
		t.Fatal("BuildAppMenuWithVisibility(visible=false) must expose only win_show_livebar")
	}
}
