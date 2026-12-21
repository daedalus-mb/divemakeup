package ui

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/platform/observe"
	"github.com/web-casa/divemakeup/internal/uiclient"
)

func TestV078Opensky_FocusablePromptOptionsAndPassiveLiveBar(t *testing.T) {
	qi := NewQuickInputState(LangZH)
	opts := QuickInputWindowOptions(qi)
	if opts.Panel || opts.DisableFocus {
		t.Fatalf("QuickInputWindowOptions must keep Panel:false, DisableFocus:false so macOS/Windows delivers keyboard & Return input reliably, got %+v", opts)
	}
	if !opts.AlwaysOnTop || !opts.Frameless || !opts.Transparent {
		t.Fatalf("unexpected window flags: %+v", opts)
	}
	if opts.Vibrancy != mygo.VibrancyNone || opts.CornerRadius != 0 {
		t.Fatalf("frameless transparent window must keep VibrancyNone & CornerRadius=0, got %v / %d", opts.Vibrancy, opts.CornerRadius)
	}
	islandOpts := IslandSheetWindowOptions(qi)
	if islandOpts.Panel || islandOpts.DisableFocus {
		t.Fatalf("IslandSheetWindowOptions must inherit Panel:false, DisableFocus:false; got %+v", islandOpts)
	}
	lbOpts := LiveBarWindowOptions(NewLiveBarState(LangZH, 1))
	if !lbOpts.Panel || !lbOpts.DisableFocus {
		t.Fatalf("LiveBarWindowOptions must remain non-activating Panel:true, DisableFocus:true; got %+v", lbOpts)
	}
}

func TestV078Opensky_TypingStopsListeningAndExecPlaceholder(t *testing.T) {
	qi := NewQuickInputState(LangZH)
	qi.ExecMode.Set(true)
	qi.LauncherConnected.Set(true)
	qi.OnToggleMic = func() {}
	var cancelMicCalls int
	qi.OnCancelMic = func() { cancelMicCalls++ }

	tt := mygoui.NewTester(func() { RenderQuickInput(qi) }, 404, 160)
	defer tt.Close()
	tt.Frame()

	// ExecMode placeholder must show concise action copy across all 8 locales.
	for _, lang := range all8GateLangs {
		ph := v078For(lang).QuickInputExecPlaceholder
		if strings.TrimSpace(ph) == "" {
			t.Fatalf("empty QuickInputExecPlaceholder for %s", lang)
		}
	}
	if _, ok := tt.Find(v078For(LangZH).QuickInputExecPlaceholder); !ok {
		t.Fatalf("expected AI auto placeholder %q when ExecMode=true; access=%+v", v078For(LangZH).QuickInputExecPlaceholder, tt.AccessAll())
	}

	// Listening with empty draft shows Stop in the exact same right-end slot.
	micRect, ok := tt.Find(copyFor(LangZH).PTTIdle)
	if !ok {
		t.Fatal("expected idle Mic button")
	}
	qi.Listening.Set(true)
	tt.Frame()
	stopRect, ok := tt.Find(copyFor(LangZH).Stop)
	if !ok {
		t.Fatal("expected Stop button while Listening=true")
	}
	if micRect != stopRect {
		t.Fatalf("right action slot moved between Mic and Stop while listening: mic=%+v stop=%+v", micRect, stopRect)
	}

	// Typing non-empty draft while listening automatically cancels mic.
	qi.Draft.Set("打开")
	tt.Frame()
	if cancelMicCalls != 1 {
		t.Fatalf("expected typing to call OnCancelMic once, got %d", cancelMicCalls)
	}
	if qi.Listening.Get() {
		t.Fatal("expected Listening=false after typing non-empty draft")
	}

	// Esc while listening (not busy) cancels mic without closing window.
	var closeCalls int
	qi.OnClose = func() { closeCalls++ }
	qi.Draft.Set("")
	qi.Listening.Set(true)
	tt.Frame()
	tt.Key(0, mygoui.KeyEscape)
	tt.Frame()
	if cancelMicCalls != 2 || qi.Listening.Get() || closeCalls != 0 {
		t.Fatalf("Esc while listening must cancel mic only: cancelMic=%d listening=%v close=%d", cancelMicCalls, qi.Listening.Get(), closeCalls)
	}
}

func TestV078Opensky_LastSubmittedTextAndCohesiveFallbackCard(t *testing.T) {
	qi := NewQuickInputState(LangZH)
	var submitted string
	qi.OnSubmit = func(text string) { submitted = text }

	tt := mygoui.NewTester(func() { RenderQuickInput(qi) }, 404, 220)
	defer tt.Close()
	tt.Frame()

	qi.Draft.Set("帮我打开 Safari")
	tt.Frame()
	if err := tt.Click(copyFor(LangZH).Submit); err != nil {
		t.Fatalf("click Submit: %v", err)
	}
	tt.Frame()
	if submitted != "帮我打开 Safari" {
		t.Fatalf("submitted=%q, want %q", submitted, "帮我打开 Safari")
	}
	if qi.Draft.Get() != "" {
		t.Fatalf("expected Draft cleared on submit, got %q", qi.Draft.Get())
	}
	if qi.LastSubmittedText.Get() != "帮我打开 Safari" {
		t.Fatalf("expected LastSubmittedText saved, got %q", qi.LastSubmittedText.Get())
	}

	// Cohesive voice fallback card renders both hint text and 1-click button cleanly.
	var actionClicked int
	qi.OnActionHint = func() { actionClicked++ }
	v := v078For(LangZH)
	qi.StatusHint.Set(v.LocalVoiceFallbackHint)
	qi.ActionHintLabel.Set(v.LocalVoiceFallbackBtn)
	tt.Frame()
	if !tt.HasText(v.LocalVoiceFallbackHint) || !tt.HasText(v.LocalVoiceFallbackBtn) {
		t.Fatalf("expected fallback card text and button; texts=%v", tt.Texts())
	}
	if err := tt.Click(v.LocalVoiceFallbackBtn); err != nil {
		t.Fatalf("click fallback btn: %v", err)
	}
	if actionClicked != 1 {
		t.Fatalf("expected OnActionHint called once, got %d", actionClicked)
	}
}

func TestV078Opensky_SilenceEndpointTracker(t *testing.T) {
	t0 := time.Now()
	var tr SilenceEndpointTracker
	tr.Start(t0)

	// 1. Click pop (<40ms) must NOT trigger speech onset.
	if act := tr.Observe(0.05, t0.Add(10*time.Millisecond)); act != EndpointActionNone {
		t.Fatalf("unexpected action during pop: %v", act)
	}
	if act := tr.Observe(0.05, t0.Add(35*time.Millisecond)); act != EndpointActionNone {
		t.Fatalf("unexpected action during pop end: %v", act)
	}
	if act := tr.Observe(0.004, t0.Add(50*time.Millisecond)); act != EndpointActionNone {
		t.Fatalf("unexpected action after pop: %v", act)
	}
	// Still no onset -> silence for 400ms must NOT commit!
	if act := tr.Observe(0.004, t0.Add(450*time.Millisecond)); act != EndpointActionNone {
		t.Fatalf("click pop must not commit on silence: %v", act)
	}

	// 2. Short micro-command (<=1150ms speech) commits after 340ms silence.
	sStart := t0.Add(500 * time.Millisecond)
	for ms := 0; ms <= 400; ms += 20 {
		if act := tr.Observe(0.04, sStart.Add(time.Duration(ms)*time.Millisecond)); act != EndpointActionNone {
			t.Fatalf("should not commit during speech at %dms: %v", ms, act)
		}
	}
	silStart := sStart.Add(420 * time.Millisecond)
	if act := tr.Observe(0.005, silStart); act != EndpointActionNone {
		t.Fatalf("should not commit immediately on silence start: %v", act)
	}
	if act := tr.Observe(0.005, silStart.Add(300*time.Millisecond)); act != EndpointActionNone {
		t.Fatalf("should not commit at 300ms silence (<340ms): %v", act)
	}
	if act := tr.Observe(0.005, silStart.Add(340*time.Millisecond)); act != EndpointActionCommit {
		t.Fatalf("expected short-command commit at 340ms silence, got %v", act)
	}
	if tr.IsActive() {
		t.Fatal("tracker must disarm after commit")
	}

	// 3. Longer sentence (>1150ms speech) waits 920ms silence before committing.
	tLong := t0.Add(2 * time.Second)
	tr.Start(tLong)
	for ms := 0; ms <= 1400; ms += 50 {
		if act := tr.Observe(0.035, tLong.Add(time.Duration(ms)*time.Millisecond)); act != EndpointActionNone {
			t.Fatalf("should not commit during long speech at %dms: %v", ms, act)
		}
	}
	longSil := tLong.Add(1450 * time.Millisecond)
	if act := tr.Observe(0.003, longSil); act != EndpointActionNone {
		t.Fatalf("unexpected commit at long silence start: %v", act)
	}
	if act := tr.Observe(0.003, longSil.Add(500*time.Millisecond)); act != EndpointActionNone {
		t.Fatalf("long sentence must NOT commit at 500ms (<920ms): %v", act)
	}
	if act := tr.Observe(0.003, longSil.Add(920*time.Millisecond)); act != EndpointActionCommit {
		t.Fatalf("expected long-sentence commit at 920ms, got %v", act)
	}

	// 4. Zero speech for 8s emits EndpointActionIdleTimeout.
	tIdle := t0.Add(10 * time.Second)
	tr.Start(tIdle)
	if act := tr.Observe(0.005, tIdle.Add(7900*time.Millisecond)); act != EndpointActionNone {
		t.Fatalf("must not timeout before 8s: %v", act)
	}
	if act := tr.Observe(0.005, tIdle.Add(8*time.Second)); act != EndpointActionIdleTimeout {
		t.Fatalf("expected EndpointActionIdleTimeout at 8s, got %v", act)
	}
}

func TestV078Opensky_NumberBadgesAndFastClickAndScrollFollowUp(t *testing.T) {
	// 1. Local command matching for show/hide numbers.
	for _, s := range []string{"显示编号", "显示数字", "标出编号", "按钮编号", "show numbers", "number buttons", "show labels"} {
		if cmd, ok := MatchLocalCommand(s); !ok || cmd != LocalCmdShowNumbers {
			t.Fatalf("MatchLocalCommand(%q) = (%v, %v), want LocalCmdShowNumbers", s, cmd, ok)
		}
	}
	for _, s := range []string{"隐藏编号", "关闭编号", "hide numbers"} {
		if cmd, ok := MatchLocalCommand(s); !ok || cmd != LocalCmdHideNumbers {
			t.Fatalf("MatchLocalCommand(%q) = (%v, %v), want LocalCmdHideNumbers", s, cmd, ok)
		}
	}

	// 2. ParseNumberClickCommand positive & negative cases.
	cases := []struct {
		raw      string
		wantIdx  int
		wantMode string
		wantOK   bool
	}{
		{"点击 2", 2, "single", true},
		{"点第 3 个", 3, "single", true},
		{"点二", 2, "single", true},
		{"双击 4", 4, "double", true},
		{"右键 5", 5, "right", true},
		{"click 2", 2, "single", true},
		{"click #12", 12, "single", true},
		{"double click 3", 3, "double", true},
		{"right-click 7", 7, "right", true},
		{"click 2 buttons and export", 0, "", false},
		{"how to double click 2 files", 0, "", false},
	}
	for _, tc := range cases {
		idx, mode, ok := ParseNumberClickCommand(tc.raw)
		if ok != tc.wantOK || idx != tc.wantIdx || mode != tc.wantMode {
			t.Fatalf("ParseNumberClickCommand(%q) = (%d, %q, %v), want (%d, %q, %v)", tc.raw, idx, mode, ok, tc.wantIdx, tc.wantMode, tc.wantOK)
		}
	}

	// 3. BuildNumberedTargets filters sensitive/disabled/degenerate & caps to 24.
	elems := []observe.UIElement{
		{Role: "AXButton", Name: "Export", Enabled: true, Bounds: domain.Rect{X: 100, Y: 100, Width: 80, Height: 30}},
		{Role: "AXButton", Name: "Secret", Enabled: true, Sensitive: true, Bounds: domain.Rect{X: 200, Y: 100, Width: 80, Height: 30}},
		{Role: "AXButton", Name: "Disabled", Enabled: false, Bounds: domain.Rect{X: 300, Y: 100, Width: 80, Height: 30}},
		{Role: "AXLink", Name: "Docs \"Main\"", Enabled: true, Bounds: domain.Rect{X: 400, Y: 120, Width: 100, Height: 24}},
	}
	targets, badges := BuildNumberedTargets(elems, domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720}, domain.Point{}, domain.Point{}, domain.Size{Width: 1280, Height: 720}, MaxNumberBadges)
	if len(targets) != 2 || len(badges) != 2 {
		t.Fatalf("expected 2 valid targets/badges, got %d/%d", len(targets), len(badges))
	}
	goal := FormatFastClickGoal(targets[1], "double")
	if !strings.HasPrefix(goal, "[DIVE_FAST_CLICK x=450 y=132 mode=double label=") {
		t.Fatalf("unexpected fast click goal: %q", goal)
	}
	if strings.Contains(goal, "\"Main\"") {
		t.Fatalf("expected quotes sanitized inside fast click label, got %q", goal)
	}

	// 4. DesktopApp resolves "点击 2" to fast click in ExecMode and clears badges.
	stub := &stubExecTaskClient{}
	app, _, ovMgr, ovStore := newV078SkydiveTestApp(t, stub)
	app.setExecMode(true, "")
	app.numberBadges.Set("disp-main", targets, time.Now())
	ovMgr.SetNumberedBadges("disp-main", badges)
	if len(ovStore.VisualOptions().Badges) != 2 {
		t.Fatalf("expected 2 rendered badges on overlay store, got %d", len(ovStore.VisualOptions().Badges))
	}
	resolved, handled, hint := app.resolveFollowUpOrBadgePrompt("点击 2")
	if handled || hint != "" {
		t.Fatalf("expected exec fast-click rewrite, got handled=%v hint=%q", handled, hint)
	}
	if !strings.HasPrefix(resolved, "[DIVE_FAST_CLICK x=450 y=132 mode=single ") {
		t.Fatalf("unexpected resolved fast-click prompt: %q", resolved)
	}
	if len(ovStore.VisualOptions().Badges) != 0 {
		t.Fatal("expected badges cleared after resolving click command")
	}

	// 5. 15s stateful scroll follow-up ("再滚一点" / "往回一点").
	t0 := time.Now()
	var sc ScrollFollowUpTracker
	if _, matched, hasDir := sc.ResolveFollowUp("再滚一点", t0); !matched || hasDir {
		t.Fatalf("expected matched=true hasDir=false before any scroll, got %v/%v", matched, hasDir)
	}
	sc.RecordFromCommand("向下滚动", t0)
	if got, matched, hasDir := sc.ResolveFollowUp("再滚一点", t0.Add(5*time.Second)); !matched || !hasDir || got != "向下滚动" {
		t.Fatalf("same follow-up got (%q, %v, %v), want (向下滚动, true, true)", got, matched, hasDir)
	}
	if got, matched, hasDir := sc.ResolveFollowUp("往回一点", t0.Add(10*time.Second)); !matched || !hasDir || got != "向上滚动" {
		t.Fatalf("back follow-up got (%q, %v, %v), want (向上滚动, true, true)", got, matched, hasDir)
	}
	if _, matched, hasDir := sc.ResolveFollowUp("再滚一点", t0.Add(16*time.Second)); !matched || hasDir {
		t.Fatalf("expected scroll follow-up expired after 15s, got %v/%v", matched, hasDir)
	}
}

func TestV078Opensky_ThinkingOffsetWhenIslandOpenAndBarDodgeGeometry(t *testing.T) {
	stub := &stubExecTaskClient{}
	app, _, ovMgr, ovStore := newV078SkydiveTestApp(t, stub)
	ovMgr.SetActionMotionMode(config.ActionMotionFull)
	app.islandHandoff.RecordAnchor(640, 20, domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720})
	app.islandHandoff.active.Store(true)
	app.QuickInput.StatusHint.Set("正在准备...")

	app.showPreExecutionThinkingVisual("open safari")
	fb := ovStore.VisualOptions().ActionFeedback
	if fb == nil || fb.Phase != "thinking" {
		t.Fatalf("expected thinking visual, got %+v", fb)
	}
	if fb.Target.Y < 148.0 {
		t.Fatalf("expected thinking ring pushed below expanded QuickInput (>=148px), got Y=%.1f", fb.Target.Y)
	}

	// Bar click auto-dodge geometry checks ±16px expanded margin.
	if !ShouldDodgeBarForPoint(400, 10, 410, 20, 368, 56, BarClickDodgeMarginPx) {
		t.Fatal("expected point within 16px margin to trigger bar dodge")
	}
	if ShouldDodgeBarForPoint(300, 200, 410, 20, 368, 56, BarClickDodgeMarginPx) {
		t.Fatal("expected distant point NOT to trigger bar dodge")
	}
}

func TestV078Opensky_DraftRestoredOnExecFailureAndClearedOnComplete(t *testing.T) {
	stub := &stubExecTaskClient{}
	app, disp, _, _ := newV078SkydiveTestApp(t, stub)
	app.setExecMode(true, "")
	app.execTaskGen = 1
	app.execTaskJobID = "job-fail"
	app.setLastSubmittedDraft("打开 Safari 查天气")
	app.QuickInput.LastSubmittedText.Set("打开 Safari 查天气")
	app.QuickInput.Draft.Set("")
	app.islandBusy.Store(true)

	// Failure restores draft and sets ErrorText.
	app.applyExecTaskStatusForGen(1, uiclient.ExecTaskStatus{
		JobID:  "job-fail",
		State:  "failed",
		Detail: "network error",
	})
	flushUIDispatcher(disp, WindowRoleQuickInput)
	if app.QuickInput.Draft.Get() != "打开 Safari 查天气" {
		t.Fatalf("expected failed exec task to restore draft, got %q", app.QuickInput.Draft.Get())
	}
	if !strings.Contains(app.QuickInput.ErrorText.Get(), "network error") {
		t.Fatalf("expected ErrorText populated on failure, got %q", app.QuickInput.ErrorText.Get())
	}
	if app.shouldKeepIslandOpenOnBlur() {
		t.Fatal("expected shouldKeepIslandOpenOnBlur=false after terminal failure")
	}

	// Completion clears LastSubmittedText and sets concise TaskDoneShort hint.
	app.execTaskGen = 2
	app.execTaskJobID = "job-ok"
	app.setLastSubmittedDraft("滚动页面")
	app.QuickInput.LastSubmittedText.Set("滚动页面")
	app.QuickInput.Draft.Set("")
	app.islandBusy.Store(true)
	if !app.shouldKeepIslandOpenOnBlur() {
		t.Fatal("expected shouldKeepIslandOpenOnBlur=true while task is busy")
	}
	var collapsed int
	app.onCollapseIslandSheetFunc.Store(func() { collapsed++ })
	app.applyExecTaskStatusForGen(2, uiclient.ExecTaskStatus{
		JobID:   "job-ok",
		State:   "completed",
		Summary: "ok",
	})
	flushUIDispatcher(disp, WindowRoleQuickInput)
	if app.QuickInput.LastSubmittedText.Get() != "" {
		t.Fatalf("expected LastSubmittedText cleared on complete, got %q", app.QuickInput.LastSubmittedText.Get())
	}
	if app.QuickInput.StatusHint.Get() != v078For(LangEN).TaskDoneShort {
		t.Fatalf("expected StatusHint=%q, got %q", v078For(LangEN).TaskDoneShort, app.QuickInput.StatusHint.Get())
	}
	app.cancelIslandDoneTimer()
	_ = collapsed
	_ = context.Background()
}

func TestV078Opensky_UnifiedSummonOpensPromptAndCommitsOnSecondPress(t *testing.T) {
	secrets := newFakeSecretStore()
	if err := secrets.Set(config.SecretKeyQwenAPIKey, []byte("sk-test-unified-summon")); err != nil {
		t.Fatalf("Set secret: %v", err)
	}
	core, app, _ := newV073TestEnv(t, config.ProviderQwen, &fakeHealthyObserver{}, secrets, nil, SessionCoreCallbacks{})
	var liveShown, promptOpened int
	app.handleTogglePTTHotkey(func() { liveShown++ }, func() { promptOpened++ })
	if promptOpened != 1 {
		t.Fatalf("expected unified summon to open QuickInput prompt, got %d", promptOpened)
	}
	if liveShown != 0 {
		t.Fatalf("expected unified summon NOT to flash LiveBar when openPrompt is supplied, got %d", liveShown)
	}
	waitForCondition(t, 2*time.Second, "unified summon acquires GlobalToggle PTT lease", func() bool {
		lease := core.PTTLeaseSnapshot()
		return core.HasActiveSession() && lease.Active && lease.Source == PTTSourceGlobalToggle
	})

	// Second press commits active voice utterance immediately.
	app.handleTogglePTTHotkey(func() { liveShown++ }, func() { promptOpened++ })
	waitForCondition(t, 2*time.Second, "second press releases PTT lease", func() bool {
		return !core.PTTLeaseSnapshot().Active
	})
}

func TestV078Opensky_SettingsMouseTakeoverToggle(t *testing.T) {
	langSig := mygoui.NewSignal(LangZH)
	st := NewSettingsState(langSig, config.DefaultConfig(), false, nil)
	if st.MouseTakeoverMode.Get() != "coexist" {
		t.Fatalf("expected default MouseTakeoverMode=coexist, got %q", st.MouseTakeoverMode.Get())
	}
	var got string
	st.OnMouseTakeoverModeChange = func(mode string) { got = mode }

	tt := mygoui.NewTester(func() { renderExecutionSafetyCard(st) }, 640, 420)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText(v078For(LangZH).SettingsMouseTakeoverTitle) {
		t.Fatalf("expected Mouse Takeover toggle rendered; texts=%v", tt.Texts())
	}
	if err := tt.Click(v078For(LangZH).MouseTakeoverStrict); err != nil {
		t.Fatalf("click Strict mode: %v", err)
	}
	tt.Frame()
	if got != "strict" || st.MouseTakeoverMode.Get() != "strict" {
		t.Fatalf("expected strict selected, got cb=%q sig=%q", got, st.MouseTakeoverMode.Get())
	}
}

type fakeActiveWindowObserver struct {
	fakeHealthyObserver
	mu      sync.Mutex
	win     domain.WindowIdentity
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (f *fakeActiveWindowObserver) ActiveWindow(ctx context.Context, _ int) (domain.WindowIdentity, error) {
	f.once.Do(func() {
		if f.entered != nil {
			close(f.entered)
		}
	})
	if f.release != nil {
		select {
		case <-f.release:
		case <-ctx.Done():
			return domain.WindowIdentity{}, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.win, nil
}

func TestV078Opensky_CancelUnifiedMicCancelsPendingRealtimeVoiceExec(t *testing.T) {
	stub := &stubExecTaskClient{}
	app, _, _, _ := newV078SkydiveTestApp(t, stub)
	app.setExecMode(true, "")
	app.execVoiceSettleDelay = 50 * time.Millisecond

	app.queueRealtimeVoiceExecTranscript(1, "turn-1", "open calculator")
	if !app.hasPendingRealtimeVoiceExec() {
		t.Fatal("expected pending realtime voice execution queued")
	}
	app.handleCancelUnifiedMic()
	if app.hasPendingRealtimeVoiceExec() {
		t.Fatal("expected handleCancelUnifiedMic to cancel pending realtime voice execution")
	}
	time.Sleep(110 * time.Millisecond)
	stub.mu.Lock()
	runs := len(stub.runPrompts)
	stub.mu.Unlock()
	if runs != 0 {
		t.Fatalf("expected 0 RunExecTask calls after handleCancelUnifiedMic, got %d", runs)
	}
}

func TestV078Opensky_DraftNotResurrectedAcrossCancelOrVoiceTask(t *testing.T) {
	stub := &stubExecTaskClient{}
	app, disp, _, _ := newV078SkydiveTestApp(t, stub)
	app.setExecMode(true, "")

	// 1. Typed QuickInput draft cancelled via cancelControlledExecTask must clear store & UI signal.
	app.execTaskMu.Lock()
	app.execTaskGen = 1
	app.execTaskJobID = "job-typed-1"
	app.execTaskMu.Unlock()
	app.setLastSubmittedDraft("typed secret draft")
	app.QuickInput.LastSubmittedText.Set("typed secret draft")
	app.QuickInput.Draft.Set("")
	app.cancelControlledExecTask()
	flushUIDispatcher(disp, WindowRoleQuickInput)
	if app.QuickInput.LastSubmittedText.Get() != "" {
		t.Fatalf("expected LastSubmittedText cleared on cancel, got %q", app.QuickInput.LastSubmittedText.Get())
	}

	// 2. Even if stale LastSubmittedText lingered in UI signal, a subsequent voice task failure
	// (different gen / non-QuickInput origin) MUST NOT resurrect it into QuickInput.Draft.
	app.QuickInput.LastSubmittedText.Set("stale typed draft")
	app.execTaskMu.Lock()
	app.execTaskGen = 2
	app.execTaskJobID = "job-voice-2"
	app.execTaskMu.Unlock()
	app.applyExecTaskStatusForGen(2, uiclient.ExecTaskStatus{
		JobID:  "job-voice-2",
		State:  "failed",
		Detail: "voice boom",
	})
	flushUIDispatcher(disp, WindowRoleQuickInput)
	if app.QuickInput.Draft.Get() != "" {
		t.Fatalf("voice task failure must not resurrect stale QuickInput draft, got %q", app.QuickInput.Draft.Get())
	}
	if app.QuickInput.LastSubmittedText.Get() != "" {
		t.Fatalf("expected LastSubmittedText cleared on failure, got %q", app.QuickInput.LastSubmittedText.Get())
	}

	// 3. Mismatched lastSubmittedDraftGen (gen 1 draft) MUST NOT restore when gen 2 fails.
	app.execTaskMu.Lock()
	app.execTaskGen = 1
	app.lastSubmittedDraft = "old gen 1 draft"
	app.lastSubmittedDraftGen = 1
	app.execTaskGen = 2
	app.execTaskJobID = "job-gen-2"
	app.execTaskMu.Unlock()
	app.applyExecTaskStatusForGen(2, uiclient.ExecTaskStatus{
		JobID:  "job-gen-2",
		State:  "failed",
		Detail: "boom",
	})
	flushUIDispatcher(disp, WindowRoleQuickInput)
	if app.QuickInput.Draft.Get() != "" {
		t.Fatalf("gen 1 draft must not restore on gen 2 failure, got %q", app.QuickInput.Draft.Get())
	}
}

func TestV078Opensky_NumberBadgesAsyncFailClosedAndWindowBinding(t *testing.T) {
	if NumberBadgeTTL != 30*time.Second {
		t.Fatalf("NumberBadgeTTL = %v, want 30s", NumberBadgeTTL)
	}
	// QuickInputWindowOptions(nil) must not panic.
	nilOpts := QuickInputWindowOptions(nil)
	if nilOpts.Panel || nilOpts.DisableFocus {
		t.Fatalf("expected Panel:false, DisableFocus:false for QuickInputWindowOptions(nil), got %+v", nilOpts)
	}

	obs := &fakeActiveWindowObserver{
		win:     domain.WindowIdentity{WindowID: "win-1", PID: 101, Bounds: domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720}},
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	dir := t.TempDir()
	cfgStore, err := config.NewStore(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.Share.DefaultShareMode = domain.SharePinnedDisplay
	cfg.Share.AuthorizedDisplayIDs = []string{"disp-sec"}
	if err := cfgStore.Save(cfg); err != nil {
		t.Fatalf("cfgStore.Save: %v", err)
	}
	epochs := domain.NewEpochController()
	ovMgr := NewOverlayManager(1, false)
	t.Cleanup(ovMgr.Close)
	ovStore, err := ovMgr.BindDisplay("disp-sec", domain.Size{Width: 1280, Height: 720}, domain.Point{}, 1)
	if err != nil {
		t.Fatalf("BindDisplay: %v", err)
	}
	core := NewSessionCore(SessionCoreOptions{
		ConfigStore: cfgStore,
		Secrets:     newFakeSecretStore(),
		Epochs:      epochs,
		Observer:    obs,
	})
	disp := NewUIDispatcher()
	langSig := mygoui.NewSignal(LangEN)
	app := &DesktopApp{
		Core:             core,
		Dispatcher:       disp,
		LiveBar:          NewCompactLiveBarStateWithLang(langSig, 1),
		QuickInput:       NewQuickInputStateWithLang(langSig),
		Settings:         NewSettingsState(langSig, cfg, false, nil),
		OverlayManager:   ovMgr,
		Overlay:          ovStore,
		Epochs:           epochs,
		primaryDisplayID: "disp-sec",
		displayMetas: map[string]overlayDisplayMeta{
			"disp-sec": {Origin: domain.Point{X: 1280, Y: 0}, Size: domain.Size{Width: 1280, Height: 720}, Scale: 1},
		},
		done:      make(chan struct{}),
		closeDone: make(chan struct{}),
	}
	close(app.closeDone)
	app.lastLang.Store(LangEN)
	t.Cleanup(app.Close)

	// 1. Fail-closed: empty/expired badges MUST NOT leak "click 2" to cloud LLM.
	if resolved, handled, hint := app.resolveFollowUpOrBadgePrompt("点击 2"); !handled || resolved != "" || hint != v078For(LangEN).NumberBadgesExpiredOrEmptyHint {
		t.Fatalf("expected fail-closed empty badge handling, got (%q, %v, %q)", resolved, handled, hint)
	}

	// 2. Async off-UI-thread scan returns immediately while ActiveWindow blocks.
	done := make(chan bool, 1)
	go func() {
		done <- app.handleShowNumberBadges()
	}()
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("expected handleShowNumberBadges to return true immediately")
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("handleShowNumberBadges blocked on ActiveWindow scan")
	}
	if app.QuickInput.StatusHint.Get() != v078For(LangEN).NumberBadgesScanningHint {
		t.Fatalf("expected scanning hint, got %q", app.QuickInput.StatusHint.Get())
	}
	<-obs.entered
	close(obs.release)

	// 3. ClearIfGen only clears matching generation.
	targets := []NumberedTarget{
		{Index: 1, Label: "Save", Role: "AXButton", Bounds: domain.Rect{X: 1400, Y: 100, Width: 80, Height: 30}, Center: domain.Point{X: 1440, Y: 115}},
	}
	gen := app.numberBadges.SetForWindow("disp-sec", "win-1", 101, targets, time.Now())
	if app.numberBadges.ClearIfGen(gen + 1) {
		t.Fatal("ClearIfGen must not clear mismatched generation")
	}

	// 4. Window switch invalidates badges and returns localized window-changed hint.
	obs.mu.Lock()
	obs.win = domain.WindowIdentity{WindowID: "win-2", PID: 202}
	obs.mu.Unlock()
	if resolved, handled, hint := app.resolveFollowUpOrBadgePrompt("click 1"); !handled || resolved != "" || hint != v078For(LangEN).NumberBadgesWindowChangedHint {
		t.Fatalf("expected window-changed rejection, got (%q, %v, %q)", resolved, handled, hint)
	}

	// 5. Fallback display origin lookup applies secondary monitor Origin {1280, 0}.
	app.numberBadges.SetForWindow("disp-sec", "win-2", 202, []NumberedTarget{
		{Index: 1, Label: "Out", Role: "AXButton", Bounds: domain.Rect{X: 1400, Y: 100, Width: 80, Height: 30}, Center: domain.Point{X: 5000, Y: 115}},
	}, time.Now())
	if resolved, handled, hint := app.resolveFollowUpOrBadgePrompt("click 1"); !handled || resolved != "" || hint != "" {
		t.Fatalf("expected read-only highlight handled locally, got (%q, %v, %q)", resolved, handled, hint)
	}
	_, items, _ := ovStore.Snapshot()
	if len(items) == 0 || items[0].Points[0].X != 120 {
		t.Fatalf("expected fallback secondary-display origin subtraction (1400-1280=120), got items=%+v", items)
	}
}

func TestV078Opensky_LocalCommandRejectedConsumedAndNeverForwarded(t *testing.T) {
	qi := NewQuickInputState(LangZH)
	var submitted atomic.Int32
	qi.OnLocalCommand = func(LocalCommandAction) bool { return false }
	qi.OnSubmit = func(string) { submitted.Add(1) }

	tt := mygoui.NewTester(func() { RenderQuickInput(qi) }, 404, 180)
	defer tt.Close()
	tt.Frame()

	qi.Draft.Set("切换屏幕")
	tt.Frame()
	if err := tt.Click(copyFor(LangZH).Submit); err != nil {
		t.Fatalf("click Submit: %v", err)
	}
	tt.Frame()
	if submitted.Load() != 0 {
		t.Fatalf("rejected local command must NEVER forward to OnSubmit, got %d", submitted.Load())
	}
	if qi.Draft.Get() != "" {
		t.Fatalf("expected Draft cleared for rejected local command, got %q", qi.Draft.Get())
	}
	if qi.StatusHint.Get() != v078For(LangZH).LocalCommandUnavailableHint {
		t.Fatalf("expected fallback StatusHint=%q, got %q", v078For(LangZH).LocalCommandUnavailableHint, qi.StatusHint.Get())
	}
}

func TestV078Opensky_SilenceVADMaxListenTimeout(t *testing.T) {
	t0 := time.Now()
	var tr SilenceEndpointTracker
	tr.Start(t0)
	// Confirm speech onset with continuous noise above SilenceVADOnsetRMS.
	for ms := 0; ms < 25000; ms += 100 {
		act := tr.Observe(0.04, t0.Add(time.Duration(ms)*time.Millisecond))
		if act != EndpointActionNone {
			t.Fatalf("unexpected early action at %dms: %v", ms, act)
		}
	}
	if act := tr.Observe(0.04, t0.Add(SilenceVADMaxListenTimeout)); act != EndpointActionCommit {
		t.Fatalf("expected EndpointActionCommit at 25s max listen timeout, got %v", act)
	}
	if tr.IsActive() {
		t.Fatal("tracker must disarm after 25s max listen timeout")
	}
}

func TestV078Opensky_IslandDoneTimerAbortedAfterReopen(t *testing.T) {
	stub := &stubExecTaskClient{}
	app, _, _, _ := newV078SkydiveTestApp(t, stub)
	var collapsed atomic.Int32
	app.onCollapseIslandSheetFunc.Store(func() { collapsed.Add(1) })
	app.scheduleIslandDoneAutoCollapse(0)
	app.islandOpenGen.Add(1)
	app.cancelIslandDoneTimer()
	if app.islandDoneTimer != nil {
		t.Fatal("expected islandDoneTimer cleared by cancelIslandDoneTimer")
	}
	if collapsed.Load() != 0 {
		t.Fatalf("expected 0 collapses after reopen/cancel, got %d", collapsed.Load())
	}
}
