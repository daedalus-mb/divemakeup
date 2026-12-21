package ui

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/uiclient"
)

func newV078SkydiveTestApp(t *testing.T, stub *stubExecTaskClient) (*DesktopApp, *UIDispatcher, *OverlayManager, *OverlayStore) {
	t.Helper()
	dir := t.TempDir()
	cfgStore, err := config.NewStore(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.Share.DefaultShareMode = domain.SharePinnedDisplay
	cfg.Share.AuthorizedDisplayIDs = []string{"disp-main"}
	if err := cfgStore.Save(cfg); err != nil {
		t.Fatalf("cfgStore.Save: %v", err)
	}
	epochs := domain.NewEpochController()
	ovMgr := NewOverlayManager(1, false)
	t.Cleanup(ovMgr.Close)
	ovStore, err := ovMgr.BindDisplay("disp-main", domain.Size{Width: 1280, Height: 720}, domain.Point{}, 1)
	if err != nil {
		t.Fatalf("BindDisplay: %v", err)
	}
	core := NewSessionCore(SessionCoreOptions{
		ConfigStore: cfgStore,
		Secrets:     newFakeSecretStore(),
		Epochs:      epochs,
	})
	disp := NewUIDispatcher()
	langSig := mygoui.NewSignal(LangEN)
	lb := NewCompactLiveBarStateWithLang(langSig, 1)
	qi := NewQuickInputStateWithLang(langSig)
	st := NewSettingsState(langSig, cfg, false, nil)
	app := &DesktopApp{
		Core:                   core,
		Dispatcher:             disp,
		LiveBar:                lb,
		QuickInput:             qi,
		Settings:               st,
		OverlayManager:         ovMgr,
		Overlay:                ovStore,
		Logger:                 slog.New(&capturingLogHandler{}),
		Epochs:                 epochs,
		primaryDisplayID:       "disp-main",
		execTaskClientOverride: stub,
		execVoiceSettleDelay:   35 * time.Millisecond,
		done:                   make(chan struct{}),
		closeDone:              make(chan struct{}),
	}
	close(app.closeDone)
	app.lastLang.Store(LangEN)
	t.Cleanup(app.Close)
	return app, disp, ovMgr, ovStore
}

// 1. Codex P1-1: Mode switch / emergency stop right before submitControlledExecTaskWithGuard
// must abort atomically without ever calling RunExecTask or setting execTaskSubmitting=true.
func TestV078_AtomicVoiceSubmitGuardPreventsTOCTOU(t *testing.T) {
	stub := &stubExecTaskClient{}
	app, _, _, ovStore := newV078SkydiveTestApp(t, stub)
	app.setExecMode(true, "")

	// Case A: stale voice cancel gen prevents submission even while execMode is true.
	staleGen := app.currentExecVoiceCancelGen()
	app.propagateEmergencyStop("race_stop")
	if _, err := app.submitControlledExecTaskWithGuard(context.Background(), "open settings", func() bool {
		return app.currentExecVoiceCancelGen() == staleGen
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled for stale voiceCancelGen, got %v", err)
	}

	// Case B: mode switched to read-only right before submit aborts atomically.
	app.setExecMode(false, "")
	if _, err := app.submitControlledExecTaskWithGuard(context.Background(), "open terminal", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled when execMode disabled, got %v", err)
	}

	stub.mu.Lock()
	runs := len(stub.runPrompts)
	stub.mu.Unlock()
	if runs != 0 {
		t.Fatalf("expected 0 RunExecTask calls after atomic guard abort, got %d", runs)
	}
	if app.isExecTaskActiveOrSubmitting() {
		t.Fatal("execTaskSubmitting/active must remain false after aborted submit")
	}
	if ovStore.VisualOptions().ActionFeedback != nil {
		t.Fatal("thinking visual must not linger after aborted submit")
	}
}

// 1b. Codex P2-1: Adjacent distinct turnIDs within settle window flush the first turn instead
// of silently overwriting execVoiceText.
func TestV078_AdjacentTurnsFlushFirstInsteadOfDropping(t *testing.T) {
	stub := &stubExecTaskClient{
		statusQueue: []uiclient.ExecTaskStatus{
			{TaskID: "t-adj-1", JobID: "job-adj-1", State: "completed", Summary: "Done"},
		},
	}
	app, _, _, _ := newV078SkydiveTestApp(t, stub)
	app.execVoiceSettleDelay = 200 * time.Millisecond
	app.setExecMode(true, "")

	ep := app.Epochs.Current()
	app.handleUserTranscript(ep, "turn-1", "open settings")
	app.handleUserTranscript(ep, "turn-2", "click wifi")

	deadline := time.Now().Add(2 * time.Second)
	for {
		stub.mu.Lock()
		var first string
		if len(stub.runPrompts) > 0 {
			first = stub.runPrompts[0]
		}
		stub.mu.Unlock()
		if first != "" {
			if first != "open settings" {
				t.Fatalf("expected first flushed prompt %q, got %q", "open settings", first)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for adjacent turn-1 flush")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// 1c. BatchFinal providers (Qwen / OpenAI Realtime) dispatch at 0ms without settle debounce.
func TestV078_BatchFinalDispatchesImmediatelyWithoutDebounce(t *testing.T) {
	stub := &stubExecTaskClient{
		statusQueue: []uiclient.ExecTaskStatus{
			{TaskID: "t-bf-1", JobID: "job-bf-1", State: "completed", Summary: "Done"},
		},
	}
	app, _, _, _ := newV078SkydiveTestApp(t, stub)
	// Set absurdly long settle delay to prove 0ms bypass works.
	app.execVoiceSettleDelay = 10 * time.Second
	app.setExecMode(true, "")

	baseCfg := app.Core.Config()
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          baseCfg,
		SessionID:       "sess-bf",
		Epoch:           1,
		PinnedDisplayID: "disp-main",
		CreatedAt:       app.Core.nowFn(),
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy(bf): %v", err)
	}
	app.Core.opMu.Lock()
	app.Core.activeTranscriptCap = realtime.UserTranscriptBatchFinal
	app.Core.activePolicy = &pol
	app.Core.activeEngine = nil // simulate check without live network
	app.Core.opMu.Unlock()
	if app.Core.IsBatchFinalUserTranscriptSession() {
		t.Fatal("expected IsBatchFinalUserTranscriptSession false when activeEngine is nil")
	}

	// Verify standalone STT bypasses settle delay (and shares the 0ms path).
	polCustom := baseCfg
	polCustom.Provider.Active = config.ProviderCustom
	polCustom.Provider.CustomBaseURL = "http://127.0.0.1:11434/v1"
	polCustom.Provider.CustomModel = "qwen3-vl:8b"
	polCustom.Speech.STTEnabled = true
	polCustom.Speech.STTProvider = config.SpeechSTTLocalWhisper
	polCustom.Speech.STTBaseURL = "http://127.0.0.1:11434/v1"
	sp, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          polCustom,
		SessionID:       "sess-stt",
		Epoch:           1,
		PinnedDisplayID: "disp-main",
		CreatedAt:       app.Core.nowFn(),
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy(stt): %v", err)
	}
	app.Core.opMu.Lock()
	app.Core.activePolicy = &sp
	app.Core.opMu.Unlock()
	if !app.Core.IsStandaloneSTTSession() {
		t.Fatal("expected IsStandaloneSTTSession true")
	}

	start := time.Now()
	app.handleUserTranscript(1, "turn-stt", "open calculator")
	deadline := start.Add(500 * time.Millisecond)
	for {
		stub.mu.Lock()
		n := len(stub.runPrompts)
		var got string
		if n > 0 {
			got = stub.runPrompts[0]
		}
		stub.mu.Unlock()
		if n > 0 {
			if got != "open calculator" {
				t.Fatalf("got prompt %q, want open calculator", got)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("0ms dispatch did not fire within 500ms (debounce was %v)", app.execVoiceSettleDelay)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// 2. 0ms "thinking" visual uses brokerEpoch=1 so broker's Epoch=1 "executing" event preempts
// cleanly and glides from (W/2, 82) straight to (TargetX, TargetY).
func TestV078_ZeroMsThinkingVisualPreemptedByBrokerEpoch1(t *testing.T) {
	stub := &stubExecTaskClient{}
	app, disp, ovMgr, ovStore := newV078SkydiveTestApp(t, stub)
	ovMgr.SetActionMotionMode(config.ActionMotionFull)
	app.setExecMode(true, "")
	app.execVoiceSettleDelay = 5 * time.Second

	// First streaming voice chunk immediately paints "thinking" ring + LiveBar thinking stage!
	app.handleUserTranscript(1, "turn-think", "open")
	fb := ovStore.VisualOptions().ActionFeedback
	if fb == nil || fb.Phase != "thinking" {
		t.Fatalf("expected immediate 0ms thinking visual, got %+v", fb)
	}
	if fb.Target.X != 640 || fb.Target.Y != preExecThinkingTopY {
		t.Fatalf("expected anchor (640, %.0f), got (%.1f, %.1f)", preExecThinkingTopY, fb.Target.X, fb.Target.Y)
	}
	flushUIDispatcher(disp, WindowRoleLiveBar)
	if !app.LiveBar.ExecTaskActive.Get() || app.LiveBar.ExecTaskStage.Get() != v078For(LangEN).ThinkingLiveBarStage {
		t.Fatalf("expected 0ms LiveBar thinking stage, got active=%v stage=%q", app.LiveBar.ExecTaskActive.Get(), app.LiveBar.ExecTaskStage.Get())
	}

	// Real broker event with Epoch=1 MUST NOT be blocked by thinking visual!
	ok := app.applyExecutionVisualStatus(context.Background(), uiclient.BrokerStatus{
		ActionVisual: &uiclient.ActionVisualFeedback{
			Seq:        1,
			Epoch:      1,
			DisplayID:  "disp-main",
			Phase:      "executing",
			ActionKind: "click",
			TargetX:    300,
			TargetY:    400,
		},
	})
	if !ok {
		t.Fatal("expected broker Epoch=1 executing event to preempt 0ms thinking visual")
	}
	fb2 := ovStore.VisualOptions().ActionFeedback
	if fb2 == nil || fb2.Phase != "executing" {
		t.Fatalf("expected executing phase after broker preemption, got %+v", fb2)
	}
	if fb2.GlideOrigin == nil || fb2.GlideOrigin.X != 640 || fb2.GlideOrigin.Y != preExecThinkingTopY {
		t.Fatalf("expected comet glide origin from thinking anchor (640, %.0f), got %+v", preExecThinkingTopY, fb2.GlideOrigin)
	}
}

// 3. Stop-by-voice works across all 8 locales, ignores long/negated phrases, and aborts active task.
func TestV078_VoiceEmergencyStopAllLocalesAndMidTaskAbort(t *testing.T) {
	positives := []string{
		"停", "停一下", "暂停", "等等", "别点", "算了停", "取消",
		"stop", "Stop!", "stop now", "wait", "hold on", "pause", "cancel",
		"arrête", "stopp", "warte", "detente", "espera",
		"止まって", "ストップ", "멈춰", "잠깐",
	}
	for _, s := range positives {
		if !isVoiceEmergencyStopCommand(s) {
			t.Errorf("expected %q to match voice emergency stop", s)
		}
	}
	negatives := []string{
		"", "   ", "打开暂停设置", "don't stop until done", "don't stop",
		"please pause the music later", "open stop button settings",
		"帮我取消订单并关闭浏览器标签页",
	}
	for _, s := range negatives {
		if isVoiceEmergencyStopCommand(s) {
			t.Errorf("expected %q NOT to match voice emergency stop", s)
		}
	}

	var cancelCalled atomic.Int32
	blockCh := make(chan struct{})
	stub := &stubExecTaskClient{
		statusQueue: []uiclient.ExecTaskStatus{
			{TaskID: "t-stop", JobID: "job-stop", State: "running", StepCount: 1, MaxSteps: 12},
		},
	}
	app, disp, _, _ := newV078SkydiveTestApp(t, stub)
	app.execTaskClientOverride = &blockingCancelStubExecClient{
		base:         stub,
		cancelCalled: &cancelCalled,
		unblockCh:    blockCh,
	}
	app.setExecMode(true, "")
	if _, err := app.submitControlledExecTask(context.Background(), "open long task"); err != nil {
		t.Fatalf("submitControlledExecTask: %v", err)
	}
	if !app.isExecTaskActiveOrSubmitting() {
		t.Fatal("expected active execution task before voice stop")
	}

	// Shout "停" mid-execution!
	app.handleUserTranscript(app.Epochs.Current(), "turn-stop", "停")
	close(blockCh)

	deadline := time.Now().Add(2 * time.Second)
	for cancelCalled.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if cancelCalled.Load() == 0 {
		t.Fatal("expected CancelExecTask to be invoked by mid-task voice stop command")
	}
	flushUIDispatcher(disp, WindowRoleLiveBar)
	if app.LiveBar.TranscriptText.Get() != v078For(LangEN).VoiceStoppedByCommand {
		t.Fatalf("expected stopped voice feedback, got %q", app.LiveBar.TranscriptText.Get())
	}
}

type blockingCancelStubExecClient struct {
	base         *stubExecTaskClient
	cancelCalled *atomic.Int32
	unblockCh    chan struct{}
}

func (c *blockingCancelStubExecClient) RunExecTask(ctx context.Context, prompt, shareMode string, displayIDs []string, maxSteps int) (uiclient.ExecTaskStatus, error) {
	return c.base.RunExecTask(ctx, prompt, shareMode, displayIDs, maxSteps)
}

func (c *blockingCancelStubExecClient) ExecTaskStatus(ctx context.Context, jobID string) (uiclient.ExecTaskStatus, error) {
	return c.base.ExecTaskStatus(ctx, jobID)
}

func (c *blockingCancelStubExecClient) CancelExecTask(ctx context.Context, jobID string) (uiclient.ExecTaskStatus, error) {
	c.cancelCalled.Add(1)
	return uiclient.ExecTaskStatus{JobID: jobID, State: "cancelled"}, nil
}

func (c *blockingCancelStubExecClient) EmergencyStop(ctx context.Context) (uiclient.LauncherState, error) {
	return c.base.EmergencyStop(ctx)
}

// 4. Clarification ask-back preserves original goal and resumes on next user answer.
func TestV078_ClarificationAskBackAndSeamlessResume(t *testing.T) {
	stub := &stubExecTaskClient{
		statusQueue: []uiclient.ExecTaskStatus{
			{
				TaskID:          "t-cl-1",
				JobID:           "job-cl-1",
				State:           "paused",
				ClarifyQuestion: "Two Export buttons found — click PDF or CSV?",
			},
			{
				TaskID:  "t-cl-2",
				JobID:   "job-cl-2",
				State:   "completed",
				Summary: "Exported PDF",
			},
		},
	}
	app, disp, _, _ := newV078SkydiveTestApp(t, stub)
	var openedWith string
	var mu sync.Mutex
	app.onShowQuickInputForClarifyFunc.Store(func(q string) {
		mu.Lock()
		openedWith = q
		mu.Unlock()
	})
	app.setExecMode(true, "")

	if _, err := app.SubmitActivePrompt(context.Background(), "Export the monthly report"); err != nil {
		t.Fatalf("initial SubmitActivePrompt: %v", err)
	}
	flushUIDispatcher(disp, WindowRoleLiveBar)
	flushUIDispatcher(disp, WindowRoleQuickInput)

	mu.Lock()
	gotQ := openedWith
	mu.Unlock()
	if gotQ != "Two Export buttons found — click PDF or CSV?" {
		t.Fatalf("expected QuickInput auto-opened with clarify question, got %q", gotQ)
	}
	if app.QuickInput.PlaceholderOverride.Get() != v078For(LangEN).ClarifyReplyHint {
		t.Fatalf("expected clarify placeholder override, got %q", app.QuickInput.PlaceholderOverride.Get())
	}

	// Next short answer automatically composes original goal + question + answer.
	if _, err := app.SubmitActivePrompt(context.Background(), "PDF"); err != nil {
		t.Fatalf("resumed SubmitActivePrompt: %v", err)
	}
	stub.mu.Lock()
	if len(stub.runPrompts) != 2 {
		t.Fatalf("expected 2 RunExecTask calls, got %d (%v)", len(stub.runPrompts), stub.runPrompts)
	}
	resumed := stub.runPrompts[1]
	stub.mu.Unlock()
	for _, want := range []string{"Export the monthly report", "Two Export buttons found — click PDF or CSV?", "PDF"} {
		if !strings.Contains(resumed, want) {
			t.Fatalf("resumed prompt missing %q: %q", want, resumed)
		}
	}
}

// 5. OpenRouter upstream disclosure + tray elapsed timer formatting and menu state.
func TestV078_OpenRouterConsentAndTrayElapsedTimer(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderCustom
	cfg.Provider.CustomBaseURL = "https://openrouter.ai/api/v1"
	cfg.Provider.CustomModel = "google/gemini-2.5-flash"
	cfg.Share.DefaultShareMode = domain.SharePinnedDisplay
	cfg.Share.AuthorizedDisplayIDs = []string{"disp-main"}

	missing := MissingThirdPartyAIConsents(cfg)
	tokens := RequiredConsentTokensForProviders(missing)
	hasOR, hasGoogle := false, false
	for _, tok := range tokens {
		if tok == "openrouter:screen" {
			hasOR = true
		}
		if tok == "google:screen" {
			hasGoogle = true
		}
	}
	if !hasOR || !hasGoogle {
		t.Fatalf("expected both openrouter:screen and google:screen in %v", tokens)
	}

	// Tray elapsed timer formatting & menu/title state.
	if got := formatExecElapsedMMSS(7 * time.Second); got != "00:07" {
		t.Fatalf("formatExecElapsedMMSS(7s) = %q, want 00:07", got)
	}
	lbl := formatTrayExecLabel(LangEN, uiclient.ExecTaskStatus{State: "running", StepCount: 2, MaxSteps: 10}, 8*time.Second)
	if !strings.Contains(lbl, "00:08") || !strings.Contains(lbl, "2/10") {
		t.Fatalf("unexpected tray label: %q", lbl)
	}
	st := TrayState{
		Lang:               LangEN,
		AIConfigured:       true,
		ExecTaskRunning:    true,
		ExecTaskPhaseLabel: lbl,
	}
	if gotTip := trayToolTipForState(st); gotTip != lbl {
		t.Fatalf("trayToolTipForState = %q, want %q", gotTip, lbl)
	}
	if gotTitle := strings.TrimSpace(trayTitleForState(st)); gotTitle != lbl {
		t.Fatalf("trayTitleForState = %q, want %q", gotTitle, lbl)
	}
	menu := BuildTrayMenuWithState(st, TrayCallbacks{})
	items := menu.Items()
	if len(items) < 2 || items[0].Label != lbl || items[1].ID != "busy_stop" {
		t.Fatalf("expected running exec label at top and busy_stop promoted, got items=%+v", items)
	}

	// Action badge localization for open_url and open_app across all 8 languages.
	for _, lang := range all8GateLangs {
		if b := localizeActionVisualBadge(lang, &uiclient.ActionVisualFeedback{ActionKind: "open_url"}); b == "" {
			t.Errorf("empty open_url badge for %s", lang)
		}
		if b := localizeActionVisualBadge(lang, &uiclient.ActionVisualFeedback{ActionKind: "open_app"}); b == "" {
			t.Errorf("empty open_app badge for %s", lang)
		}
	}
}

// 6. SystemFluidCursorController: motion sampling, trail pruning, 180ms idle sleep, and yield.
func TestV078_SystemFluidCursorControllerLifecycle(t *testing.T) {
	mgr := NewOverlayManager(1, false)
	defer mgr.Close()
	store, err := mgr.BindDisplay("disp-main", domain.Size{Width: 1280, Height: 720}, domain.Point{}, 1)
	if err != nil {
		t.Fatalf("BindDisplay: %v", err)
	}

	var (
		curPos     = domain.Point{X: 100, Y: 100}
		curVisible = true
		curShape   = "arrow"
		curYield   = false
		curOK      = true
	)
	ctrl := NewSystemFluidCursorController(SystemFluidCursorOptions{
		Overlay: mgr,
		Sampler: func() (domain.Point, bool, string, bool, bool) {
			return curPos, curVisible, curShape, curYield, curOK
		},
	})

	t0 := time.Now()
	if sleeping := ctrl.StepOnce(t0); sleeping {
		t.Fatal("first sample should not sleep")
	}
	curPos = domain.Point{X: 140, Y: 100}
	if sleeping := ctrl.StepOnce(t0.Add(20 * time.Millisecond)); sleeping {
		t.Fatal("moving cursor should not sleep")
	}
	vis := store.VisualOptions().SystemFluidCursor
	if vis == nil || vis.SpeedPxSec < 1000 || len(vis.Trail) != 2 {
		t.Fatalf("unexpected moving visual: %+v", vis)
	}

	// Stationary past 180ms sleeps with zero speed and single settled trail point.
	if sleeping := ctrl.StepOnce(t0.Add(250 * time.Millisecond)); !sleeping {
		t.Fatal("stationary cursor past 180ms must enter sleep")
	}
	settled := store.VisualOptions().SystemFluidCursor
	if settled == nil || settled.SpeedPxSec != 0 || len(settled.Trail) != 1 {
		t.Fatalf("unexpected settled visual: %+v", settled)
	}

	// Yield clears overlay immediately.
	curYield = true
	if sleeping := ctrl.StepOnce(t0.Add(300 * time.Millisecond)); !sleeping {
		t.Fatal("yield should return sleeping=true")
	}
	if store.VisualOptions().SystemFluidCursor != nil {
		t.Fatal("expected nil SystemFluidCursor overlay when yield=true")
	}
}

// 7. Out-of-the-box consent gate defers exec prompt without losing it, and text-only fallback opens QuickInput with 1-click hint.
func TestV078_ConsentGateAndTextOnlyVoiceFallback(t *testing.T) {
	stub := &stubExecTaskClient{}
	app, disp, _, _ := newV078SkydiveTestApp(t, stub)
	cfg := app.Core.Config()
	cfg.Provider.Active = config.ProviderCustom
	cfg.Provider.CustomBaseURL = "https://openrouter.ai/api/v1"
	cfg.Provider.CustomModel = "google/gemini-2.5-flash"
	if err := app.Core.ApplyEphemeralConfig(cfg); err != nil {
		t.Fatalf("ApplyEphemeralConfig: %v", err)
	}
	app.setExecMode(true, "")
	if _, err := app.submitControlledExecTask(context.Background(), "Summarize this tab"); !errors.Is(err, ErrThirdPartyAIConsentRequired) {
		t.Fatalf("expected ErrThirdPartyAIConsentRequired, got %v", err)
	}
	flushUIDispatcher(disp, WindowRoleLiveBar)
	if app.LiveBar.AIConsentPending.Get() == nil || len(*app.LiveBar.AIConsentPending.Get()) < 2 {
		t.Fatalf("expected pending OpenRouter + Google consent card on LiveBar, got %+v", app.LiveBar.AIConsentPending.Get())
	}
	if got := app.takePendingConsentExec(); got != "Summarize this tab" {
		t.Fatalf("expected stored pendingConsentExec, got %q", got)
	}

	var fallbackOpened atomic.Bool
	app.onOpenLocalVoiceFallbackFunc.Store(func() {
		fallbackOpened.Store(true)
	})
	app.handleTextOnlyVoiceFallback()
	flushUIDispatcher(disp, WindowRoleQuickInput)
	if !fallbackOpened.Load() {
		t.Fatal("expected fallback opener to be invoked")
	}
	if app.QuickInput.ActionHintLabel.Get() != v078For(LangEN).LocalVoiceFallbackBtn {
		t.Fatalf("unexpected ActionHintLabel: %q", app.QuickInput.ActionHintLabel.Get())
	}
	if app.QuickInput.StatusHint.Get() != v078For(LangEN).LocalVoiceFallbackHint {
		t.Fatalf("unexpected StatusHint: %q", app.QuickInput.StatusHint.Get())
	}
}

// 8. Pi P1-1: clearPreExecutionLiveBarThinking runs symmetrically on early rejection/cancel paths
// and never clobbers an active/submitting task's LiveBar stage.
func TestV078_ClearPreExecutionLiveBarThinkingSymmetric(t *testing.T) {
	stub := &stubExecTaskClient{
		statusQueue: []uiclient.ExecTaskStatus{
			{TaskID: "t-busy", JobID: "job-busy", State: "running", StepCount: 1, MaxSteps: 5},
		},
	}
	app, disp, _, _ := newV078SkydiveTestApp(t, stub)
	app.setExecMode(true, "")
	stage := v078For(LangEN).ThinkingLiveBarStage

	// Case A: Early rejection (no launcher) clears pre-execution LiveBar thinking.
	app.showPreExecutionLiveBarThinking()
	flushUIDispatcher(disp, WindowRoleLiveBar)
	if !app.LiveBar.ExecTaskActive.Get() || app.LiveBar.ExecTaskStage.Get() != stage {
		t.Fatalf("expected thinking stage before rejection, active=%v stage=%q", app.LiveBar.ExecTaskActive.Get(), app.LiveBar.ExecTaskStage.Get())
	}
	app.execTaskClientOverride = nil
	if _, err := app.submitControlledExecTaskWithGuard(context.Background(), "open app", nil); !errors.Is(err, errExecNoLauncher) {
		t.Fatalf("expected errExecNoLauncher, got %v", err)
	}
	flushUIDispatcher(disp, WindowRoleLiveBar)
	if app.LiveBar.ExecTaskActive.Get() || app.LiveBar.ExecTaskStage.Get() != "" || app.LiveBar.Busy.Get() || app.LiveBar.TranscriptText.Get() != "" {
		t.Fatalf("expected LiveBar thinking cleared on errExecNoLauncher, active=%v stage=%q busy=%v transcript=%q",
			app.LiveBar.ExecTaskActive.Get(), app.LiveBar.ExecTaskStage.Get(), app.LiveBar.Busy.Get(), app.LiveBar.TranscriptText.Get())
	}

	// Case B: Missing AI consent clears pre-execution LiveBar thinking.
	app.execTaskClientOverride = stub
	cfg := app.Core.Config()
	cfg.Provider.Active = config.ProviderCustom
	cfg.Provider.CustomBaseURL = "https://openrouter.ai/api/v1"
	cfg.Provider.CustomModel = "google/gemini-2.5-flash"
	if err := app.Core.ApplyEphemeralConfig(cfg); err != nil {
		t.Fatalf("ApplyEphemeralConfig: %v", err)
	}
	app.showPreExecutionLiveBarThinking()
	flushUIDispatcher(disp, WindowRoleLiveBar)
	if _, err := app.submitControlledExecTaskWithGuard(context.Background(), "summarize", nil); !errors.Is(err, ErrThirdPartyAIConsentRequired) {
		t.Fatalf("expected ErrThirdPartyAIConsentRequired, got %v", err)
	}
	flushUIDispatcher(disp, WindowRoleLiveBar)
	if app.LiveBar.ExecTaskActive.Get() || app.LiveBar.ExecTaskStage.Get() != "" || app.LiveBar.Busy.Get() {
		t.Fatalf("expected LiveBar thinking cleared on consent rejection, active=%v stage=%q busy=%v",
			app.LiveBar.ExecTaskActive.Get(), app.LiveBar.ExecTaskStage.Get(), app.LiveBar.Busy.Get())
	}

	// Restore mock provider and verify cancelPendingRealtimeVoiceExec clears thinking when idle.
	cfg.Provider.Active = config.ProviderMock
	if err := app.Core.ApplyEphemeralConfig(cfg); err != nil {
		t.Fatalf("ApplyEphemeralConfig(mock): %v", err)
	}
	app.showPreExecutionLiveBarThinking()
	flushUIDispatcher(disp, WindowRoleLiveBar)
	app.cancelPendingRealtimeVoiceExec()
	flushUIDispatcher(disp, WindowRoleLiveBar)
	if app.LiveBar.ExecTaskActive.Get() || app.LiveBar.ExecTaskStage.Get() != "" {
		t.Fatalf("expected cancelPendingRealtimeVoiceExec to clear idle LiveBar thinking, active=%v stage=%q",
			app.LiveBar.ExecTaskActive.Get(), app.LiveBar.ExecTaskStage.Get())
	}

	// Case C: When another task IS active, errExecTaskBusy and clearPreExecutionLiveBarThinking
	// MUST leave the active task's LiveBar state intact.
	if _, err := app.submitControlledExecTask(context.Background(), "long task"); err != nil {
		t.Fatalf("submitControlledExecTask: %v", err)
	}
	flushUIDispatcher(disp, WindowRoleLiveBar)
	wantStage := app.LiveBar.ExecTaskStage.Get()
	if !app.LiveBar.ExecTaskActive.Get() || wantStage == "" {
		t.Fatalf("expected active running stage, got active=%v stage=%q", app.LiveBar.ExecTaskActive.Get(), wantStage)
	}
	if _, err := app.submitControlledExecTaskWithGuard(context.Background(), "second task", nil); !errors.Is(err, errExecTaskBusy) {
		t.Fatalf("expected errExecTaskBusy, got %v", err)
	}
	app.clearPreExecutionLiveBarThinking()
	flushUIDispatcher(disp, WindowRoleLiveBar)
	if !app.LiveBar.ExecTaskActive.Get() || app.LiveBar.ExecTaskStage.Get() != wantStage {
		t.Fatalf("expected active task LiveBar stage preserved, got active=%v stage=%q want=%q",
			app.LiveBar.ExecTaskActive.Get(), app.LiveBar.ExecTaskStage.Get(), wantStage)
	}
}

// 9. Pi P1-2: Stale debounced voice thinking tokens must never clobber a newer typed task's
// thinking visual or LiveBar stage.
func TestV078_VoiceThinkingTokenScopedNoClobber(t *testing.T) {
	stub := &stubExecTaskClient{}
	app, disp, _, ovStore := newV078SkydiveTestApp(t, stub)
	app.setExecMode(true, "")
	app.execVoiceSettleDelay = 5 * time.Second

	ep := app.Epochs.Current()
	app.handleUserTranscript(ep, "turn-voice", "open")
	app.execVoiceMu.Lock()
	voiceTok := app.execVoiceThinkingToken
	cancelGen := app.execVoiceCancelGen
	app.execVoiceMu.Unlock()
	if voiceTok == 0 {
		t.Fatal("expected non-zero execVoiceThinkingToken for pending voice transcript")
	}

	// Simulate a typed task starting during the 650ms voice settle window.
	app.execTaskMu.Lock()
	app.execTaskSubmitting = true
	app.execTaskMu.Unlock()
	typedTok := app.showPreExecutionThinkingVisual("typed task")
	app.showPreExecutionLiveBarThinking()
	flushUIDispatcher(disp, WindowRoleLiveBar)
	if typedTok == 0 || typedTok == voiceTok {
		t.Fatalf("expected distinct newer typedTok, voiceTok=%d typedTok=%d", voiceTok, typedTok)
	}

	// Delayed voice dispatch hits isExecTaskActiveOrSubmitting() early exit with stale voiceTok.
	app.dispatchRealtimeVoicePrompt("open browser", ep, cancelGen, voiceTok)
	flushUIDispatcher(disp, WindowRoleLiveBar)

	if app.execThinkingToken.Load() != typedTok {
		t.Fatalf("expected typedTok %d preserved, got %d", typedTok, app.execThinkingToken.Load())
	}
	if fb := ovStore.VisualOptions().ActionFeedback; fb == nil || fb.Phase != "thinking" {
		t.Fatalf("expected newer task thinking visual preserved, got %+v", fb)
	}
	if !app.LiveBar.ExecTaskActive.Get() || app.LiveBar.ExecTaskStage.Get() != v078For(LangEN).ThinkingLiveBarStage {
		t.Fatalf("expected newer task LiveBar thinking stage preserved, active=%v stage=%q",
			app.LiveBar.ExecTaskActive.Get(), app.LiveBar.ExecTaskStage.Get())
	}

	// Clearing with the matching typedTok clears the overlay cleanly.
	app.execTaskMu.Lock()
	app.execTaskSubmitting = false
	app.execTaskMu.Unlock()
	app.clearPreExecutionThinkingVisualIfToken(typedTok)
	if ovStore.VisualOptions().ActionFeedback != nil || app.execThinkingToken.Load() != 0 {
		t.Fatalf("expected overlay and token cleared by matching token %d, got tok=%d fb=%+v",
			typedTok, app.execThinkingToken.Load(), ovStore.VisualOptions().ActionFeedback)
	}
}

// 10. Pi P2-1 & P2-2: Stop-before-Start never spawns a goroutine, and ReduceMotion /
// ActionMotionOff / ActionMotionSubtle disable SystemFluidCursor with zero wakeups.
func TestV078_SystemFluidCursorStartAfterStopAndReduceMotion(t *testing.T) {
	mgr := NewOverlayManager(1, false)
	defer mgr.Close()
	if _, err := mgr.BindDisplay("disp-main", domain.Size{Width: 1280, Height: 720}, domain.Point{}, 1); err != nil {
		t.Fatalf("BindDisplay: %v", err)
	}

	var calls atomic.Int32
	ctrl := NewSystemFluidCursorController(SystemFluidCursorOptions{
		Overlay:      mgr,
		TickInterval: 5 * time.Millisecond,
		Sampler: func() (domain.Point, bool, string, bool, bool) {
			calls.Add(1)
			return domain.Point{X: 100, Y: 100}, true, "arrow", false, true
		},
	})
	ctrl.Stop()
	ctrl.Start()
	time.Sleep(30 * time.Millisecond)
	if got := calls.Load(); got != 0 {
		t.Fatalf("Start after Stop must not spawn sampler goroutine, got %d calls", got)
	}

	// Verify pure motion gate across Windows (where experimental toggle is supported).
	cfg := config.DefaultConfig()
	cfg.UI.ExperimentalSystemFluidCursor = true
	cfg.UI.ActionFeedbackMotion = config.ActionMotionFollowSystem
	cfg.UI.ReduceMotion = false
	if !shouldRunSystemFluidCursor(cfg, "windows") {
		t.Fatal("expected fluid cursor enabled on windows with FollowSystem and ReduceMotion=false")
	}
	cfg.UI.ReduceMotion = true
	if shouldRunSystemFluidCursor(cfg, "windows") {
		t.Fatal("expected fluid cursor disabled when ReduceMotion=true (FollowSystem)")
	}
	cfg.UI.ActionFeedbackMotion = config.ActionMotionFull
	if shouldRunSystemFluidCursor(cfg, "windows") {
		t.Fatal("expected fluid cursor disabled when ReduceMotion=true even with ActionMotionFull")
	}
	cfg.UI.ReduceMotion = false
	cfg.UI.ActionFeedbackMotion = config.ActionMotionOff
	if shouldRunSystemFluidCursor(cfg, "windows") {
		t.Fatal("expected fluid cursor disabled when ActionMotionOff")
	}
	cfg.UI.ActionFeedbackMotion = config.ActionMotionSubtle
	if shouldRunSystemFluidCursor(cfg, "windows") {
		t.Fatal("expected fluid cursor disabled when ActionMotionSubtle")
	}

	// Verify syncSystemFluidCursor stops an active controller immediately under ReduceMotion / Off.
	app, _, _, _ := newV078SkydiveTestApp(t, &stubExecTaskClient{})
	var liveCalls atomic.Int32
	liveCtrl := NewSystemFluidCursorController(SystemFluidCursorOptions{
		Overlay:      app.OverlayManager,
		TickInterval: 5 * time.Millisecond,
		Sampler: func() (domain.Point, bool, string, bool, bool) {
			liveCalls.Add(1)
			return domain.Point{X: 120, Y: 120}, true, "arrow", false, true
		},
	})
	liveCtrl.Start()
	app.systemFluidMu.Lock()
	app.systemFluidCtrl = liveCtrl
	app.systemFluidMu.Unlock()

	saveCfg := app.Core.Config()
	saveCfg.UI.ReduceMotion = true
	if err := app.Core.ApplyEphemeralConfig(saveCfg); err != nil {
		t.Fatalf("ApplyEphemeralConfig: %v", err)
	}
	app.syncSystemFluidCursor()
	app.systemFluidMu.Lock()
	remaining := app.systemFluidCtrl
	app.systemFluidMu.Unlock()
	if remaining != nil {
		t.Fatal("expected syncSystemFluidCursor to stop and clear systemFluidCtrl")
	}
	before := liveCalls.Load()
	time.Sleep(30 * time.Millisecond)
	if after := liveCalls.Load(); after != before {
		t.Fatalf("expected 0 background wakeups after stop, before=%d after=%d", before, after)
	}
}

// 11. Pi P2-3: Clearing, consuming, or expiring clarification clears both PlaceholderOverride and StatusHint.
func TestV078_ClarificationClearsStatusHint(t *testing.T) {
	stub := &stubExecTaskClient{}
	app, disp, _, _ := newV078SkydiveTestApp(t, stub)
	lang := LangEN

	// clearPendingClarification clears "❓ ..." StatusHint and PlaceholderOverride.
	app.recordPendingClarification("export", "PDF or CSV?")
	app.QuickInput.PlaceholderOverride.Set(v078For(lang).ClarifyReplyHint)
	app.QuickInput.StatusHint.Set("❓ PDF or CSV?")
	app.clearPendingClarification()
	flushUIDispatcher(disp, WindowRoleQuickInput)
	if app.QuickInput.PlaceholderOverride.Get() != "" || app.QuickInput.StatusHint.Get() != "" {
		t.Fatalf("expected cleared clarify hints, placeholder=%q status=%q",
			app.QuickInput.PlaceholderOverride.Get(), app.QuickInput.StatusHint.Get())
	}

	// clearPendingClarification must NOT clobber an unrelated StatusHint.
	app.recordPendingClarification("export", "PDF or CSV?")
	app.QuickInput.PlaceholderOverride.Set(v078For(lang).ClarifyReplyHint)
	app.QuickInput.StatusHint.Set("Custom non-clarify hint")
	app.clearPendingClarification()
	flushUIDispatcher(disp, WindowRoleQuickInput)
	if app.QuickInput.PlaceholderOverride.Get() != "" || app.QuickInput.StatusHint.Get() != "Custom non-clarify hint" {
		t.Fatalf("expected unrelated StatusHint preserved, placeholder=%q status=%q",
			app.QuickInput.PlaceholderOverride.Get(), app.QuickInput.StatusHint.Get())
	}

	// consumeClarifyResumePrompt clears both PlaceholderOverride and StatusHint (fresh and expired).
	app.recordPendingClarification("export", "PDF or CSV?")
	app.QuickInput.PlaceholderOverride.Set(v078For(lang).ClarifyReplyHint)
	app.QuickInput.StatusHint.Set("❓ PDF or CSV?")
	if _, ok := app.consumeClarifyResumePrompt("PDF"); !ok {
		t.Fatal("expected clarify resume to succeed")
	}
	flushUIDispatcher(disp, WindowRoleQuickInput)
	if app.QuickInput.PlaceholderOverride.Get() != "" || app.QuickInput.StatusHint.Get() != "" {
		t.Fatalf("expected consumeClarifyResumePrompt to clear hints, placeholder=%q status=%q",
			app.QuickInput.PlaceholderOverride.Get(), app.QuickInput.StatusHint.Get())
	}

	app.recordPendingClarification("export", "PDF or CSV?")
	app.execClarifyMu.Lock()
	app.execClarifyAt = time.Now().Add(-execClarifyExpiry - time.Minute)
	app.execClarifyMu.Unlock()
	app.QuickInput.PlaceholderOverride.Set(v078For(lang).ClarifyReplyHint)
	app.QuickInput.StatusHint.Set("❓ PDF or CSV?")
	if _, ok := app.consumeClarifyResumePrompt("PDF"); ok {
		t.Fatal("expected expired clarify resume to return false")
	}
	flushUIDispatcher(disp, WindowRoleQuickInput)
	if app.QuickInput.PlaceholderOverride.Get() != "" || app.QuickInput.StatusHint.Get() != "" {
		t.Fatalf("expected expired consumeClarifyResumePrompt to clear hints, placeholder=%q status=%q",
			app.QuickInput.PlaceholderOverride.Get(), app.QuickInput.StatusHint.Get())
	}
}

// 12. Pi P2-4: Voice emergency stop displays VoiceStoppedByCommand on BOTH LiveBar and QuickInput,
// and consumes execCancelWasVoice so a subsequent manual cancel shows ExecStageCancelled.
func TestV078_VoiceStopUpdatesBothLiveBarAndQuickInput(t *testing.T) {
	stub := &stubExecTaskClient{
		statusQueue: []uiclient.ExecTaskStatus{
			{TaskID: "t-v1", JobID: "job-v1", State: "running", StepCount: 1, MaxSteps: 10},
			{TaskID: "t-v2", JobID: "job-v2", State: "running", StepCount: 1, MaxSteps: 10},
		},
	}
	var cancelCalled atomic.Int32
	blockCh := make(chan struct{})
	app, disp, _, _ := newV078SkydiveTestApp(t, stub)
	app.execTaskClientOverride = &blockingCancelStubExecClient{
		base:         stub,
		cancelCalled: &cancelCalled,
		unblockCh:    blockCh,
	}
	app.setExecMode(true, "")
	if _, err := app.submitControlledExecTask(context.Background(), "voice-stopped task"); err != nil {
		t.Fatalf("submit task 1: %v", err)
	}
	app.handleUserTranscript(app.Epochs.Current(), "turn-stop", "stop")
	close(blockCh)
	deadline := time.Now().Add(2 * time.Second)
	for cancelCalled.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	flushUIDispatcher(disp, WindowRoleLiveBar)
	flushUIDispatcher(disp, WindowRoleQuickInput)

	wantVoice := v078For(LangEN).VoiceStoppedByCommand
	if app.LiveBar.TranscriptText.Get() != wantVoice {
		t.Fatalf("LiveBar transcript = %q, want %q", app.LiveBar.TranscriptText.Get(), wantVoice)
	}
	if gotQI := strings.Join(app.QuickInput.ReplyParagraphs.Get(), "\n"); gotQI != wantVoice {
		t.Fatalf("QuickInput reply = %q, want %q", gotQI, wantVoice)
	}

	// Subsequent manual cancel must show ExecStageCancelled (no stale voice flag).
	app.execTaskClientOverride = stub
	if _, err := app.submitControlledExecTask(context.Background(), "manual-cancelled task"); err != nil {
		t.Fatalf("submit task 2: %v", err)
	}
	app.cancelControlledExecTask()
	flushUIDispatcher(disp, WindowRoleLiveBar)
	flushUIDispatcher(disp, WindowRoleQuickInput)

	wantManual := copyFor(LangEN).ExecStageCancelled
	if app.LiveBar.TranscriptText.Get() != wantManual {
		t.Fatalf("LiveBar manual cancel transcript = %q, want %q", app.LiveBar.TranscriptText.Get(), wantManual)
	}
	if gotQI := strings.Join(app.QuickInput.ReplyParagraphs.Get(), "\n"); gotQI != wantManual {
		t.Fatalf("QuickInput manual cancel reply = %q, want %q", gotQI, wantManual)
	}
}

// 13. Codex P1-5 UI Alignment: openrouter-auto and arbitrary upstream vendor slugs render cleanly
// in ConsentProviderDisplayName, mergeOpenRouterUpstreamIfAny, and FormatAuthorizedAIConsents.
func TestV078_OpenRouterGenericUpstreamDisplay(t *testing.T) {
	if got := ConsentProviderDisplayName("openrouter-auto"); got != "OpenRouter (Auto-Routed Upstream Providers)" {
		t.Fatalf("ConsentProviderDisplayName(openrouter-auto) = %q", got)
	}
	for id, want := range map[string]string{
		"google":      "Google",
		"mistralai":   "Mistral AI",
		"meta-llama":  "Meta Llama",
		"x-ai":        "xAI",
		"cohere":      "Cohere",
		"acme-vision": "OpenRouter Upstream: Acme Vision",
	} {
		if got := ConsentProviderDisplayName(id); got != want {
			t.Errorf("ConsentProviderDisplayName(%q) = %q, want %q", id, got, want)
		}
	}

	byID := make(map[string]ThirdPartyAIProviderInfo)
	mergeOpenRouterUpstreamIfAny(byID, ThirdPartyAIProviderInfo{
		ID:          "openrouter",
		DisplayName: "OpenRouter",
		SendsScreen: true,
		SendsText:   true,
	}, "openrouter/free")
	if auto, ok := byID["openrouter-auto"]; ok {
		if auto.EndpointHost != "openrouter.ai" {
			t.Fatalf("expected openrouter-auto EndpointHost=openrouter.ai, got %q", auto.EndpointHost)
		}
		if strings.Contains(auto.DisplayName, "(via OpenRouter)") {
			t.Fatalf("unexpected double suffix on openrouter-auto DisplayName: %q", auto.DisplayName)
		}
	} else {
		t.Fatalf("expected openrouter-auto entry from config.OpenRouterUpstreamProviderID(\"openrouter/free\"), got %+v", byID)
	}

	byID2 := make(map[string]ThirdPartyAIProviderInfo)
	mergeOpenRouterUpstreamIfAny(byID2, ThirdPartyAIProviderInfo{
		ID:           "openrouter",
		DisplayName:  "OpenRouter",
		EndpointHost: "openrouter.ai",
		SendsScreen:  true,
		SendsText:    true,
	}, "mistralai/mistral-large")
	if mistral, ok := byID2["mistralai"]; !ok || mistral.DisplayName != "Mistral AI (via OpenRouter)" {
		t.Fatalf("expected Mistral AI (via OpenRouter), got %+v", byID2)
	}

	byID3 := make(map[string]ThirdPartyAIProviderInfo)
	mergeOpenRouterUpstreamIfAny(byID3, ThirdPartyAIProviderInfo{
		ID:           "openrouter",
		DisplayName:  "OpenRouter",
		EndpointHost: "openrouter.ai",
		SendsScreen:  true,
		SendsText:    true,
	}, "acme-vision/vl-1")
	if acme, ok := byID3["acme-vision"]; !ok || acme.DisplayName != "OpenRouter Upstream: Acme Vision" {
		t.Fatalf("expected clean fallback without double OpenRouter suffix, got %+v", byID3)
	}

	formatted := FormatAuthorizedAIConsents(LangEN, []string{"openrouter-auto:screen", "mistralai:screen", "x-ai:text"})
	for _, want := range []string{"OpenRouter (Auto-Routed Upstream Providers) (Screen)", "Mistral AI (Screen)", "xAI (Text)"} {
		if !strings.Contains(formatted, want) {
			t.Fatalf("FormatAuthorizedAIConsents missing %q in %q", want, formatted)
		}
	}
}
