package ui

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
	"github.com/web-casa/divemakeup/internal/uiclient"
)

func TestV074_LocalizeActionVisualBadgeAll8LocalesAndZeroPlaintext(t *testing.T) {
	langs := AllConcreteLanguages()
	if len(langs) != 8 {
		t.Fatalf("expected 8 concrete locales, got %d", len(langs))
	}
	secret := "hunter2-secret-password"
	for _, lang := range langs {
		c := copyFor(lang)
		// Ensure all v0.7.4 settings/motion/badge strings are populated.
		for name, val := range map[string]string{
			"SettingsActionMotion":     c.SettingsActionMotion,
			"ActionMotionFollowSystem": c.ActionMotionFollowSystem,
			"ActionMotionFull":         c.ActionMotionFull,
			"ActionMotionSubtle":       c.ActionMotionSubtle,
			"ActionMotionOff":          c.ActionMotionOff,
			"ActionBadgePending":       c.ActionBadgePending,
			"ActionBadgeNotApproved":   c.ActionBadgeNotApproved,
			"ActionBadgeTookOver":      c.ActionBadgeTookOver,
			"ActionBadgeTyping":        c.ActionBadgeTyping,
			"ActionBadgeClick":         c.ActionBadgeClick,
			"ActionBadgeDoubleClick":   c.ActionBadgeDoubleClick,
			"ActionBadgeRightClick":    c.ActionBadgeRightClick,
			"ActionBadgeDrag":          c.ActionBadgeDrag,
			"ActionBadgeScroll":        c.ActionBadgeScroll,
			"ActionBadgeFocus":         c.ActionBadgeFocus,
		} {
			if strings.TrimSpace(val) == "" {
				t.Fatalf("lang=%s field %s is empty", lang, name)
			}
		}

		// State overrides take precedence.
		if got := localizeActionVisualBadge(lang, &uiclient.ActionVisualFeedback{Phase: "pending_approval", ActionKind: "type", BadgeText: secret}); got != c.ActionBadgePending {
			t.Fatalf("lang=%s pending_approval got %q, want %q", lang, got, c.ActionBadgePending)
		}
		if got := localizeActionVisualBadge(lang, &uiclient.ActionVisualFeedback{Phase: "denied", ActionKind: "click", BadgeText: secret}); got != c.ActionBadgeNotApproved {
			t.Fatalf("lang=%s denied got %q, want %q", lang, got, c.ActionBadgeNotApproved)
		}
		if got := localizeActionVisualBadge(lang, &uiclient.ActionVisualFeedback{Phase: "takeover", ActionKind: "drag", BadgeText: secret}); got != c.ActionBadgeTookOver {
			t.Fatalf("lang=%s takeover got %q, want %q", lang, got, c.ActionBadgeTookOver)
		}

		// Zero-plaintext typing guarantee: NEVER echo BadgeText for ActionKind=="type".
		if got := localizeActionVisualBadge(lang, &uiclient.ActionVisualFeedback{Phase: "executing", ActionKind: "type", BadgeText: secret}); got != c.ActionBadgeTyping || strings.Contains(got, "hunter2") {
			t.Fatalf("lang=%s type action leaked or wrong badge: got %q, want %q", lang, got, c.ActionBadgeTyping)
		}

		// Fixed localized verbs.
		cases := []struct {
			kind string
			want string
		}{
			{"click", c.ActionBadgeClick},
			{"double_click", c.ActionBadgeDoubleClick},
			{"right_click", c.ActionBadgeRightClick},
			{"drag", c.ActionBadgeDrag},
			{"scroll", c.ActionBadgeScroll},
			{"focus_window", c.ActionBadgeFocus},
		}
		for _, tc := range cases {
			if got := localizeActionVisualBadge(lang, &uiclient.ActionVisualFeedback{Phase: "executing", ActionKind: tc.kind, BadgeText: secret}); got != tc.want {
				t.Fatalf("lang=%s kind=%s got %q, want %q", lang, tc.kind, got, tc.want)
			}
		}

		// Safe hotkey badges pass through; unsafe or arbitrary words are dropped.
		if got := localizeActionVisualBadge(lang, &uiclient.ActionVisualFeedback{Phase: "executing", ActionKind: "hotkey", BadgeText: "⌘K"}); got != "⌘K" {
			t.Fatalf("lang=%s safe hotkey ⌘K got %q", lang, got)
		}
		if got := localizeActionVisualBadge(lang, &uiclient.ActionVisualFeedback{Phase: "executing", ActionKind: "hotkey", BadgeText: "Ctrl+Shift+P"}); got != "Ctrl+Shift+P" {
			t.Fatalf("lang=%s safe hotkey Ctrl+Shift+P got %q", lang, got)
		}
		for _, bad := range []string{"hunter2", "SomePassword123", "⌘hunter2", "https://evil.example", "secret\npass", "⌘\u202eK", "a+b+c+d+e+f+g", "this is way too long to be a hotkey"} {
			if got := localizeActionVisualBadge(lang, &uiclient.ActionVisualFeedback{Phase: "executing", ActionKind: "hotkey", BadgeText: bad}); got != "" {
				t.Fatalf("lang=%s unsafe hotkey %q was NOT dropped (got %q)", lang, bad, got)
			}
		}
	}
}

func TestV074_QuickSettingsActionMotionCycleAndApplyRuntimePrefs(t *testing.T) {
	mygoui.TakeTurn(t)
	qs := NewQuickSettingsState(LangZH)
	var seen []config.ActionMotionMode
	qs.OnSetActionMotionMode = func(mode config.ActionMotionMode) {
		seen = append(seen, mode)
	}

	tt := mygoui.NewTester(func() { RenderQuickSettings(qs) }, QuickSettingsDrawerWidth, 560)
	defer tt.Close()
	tt.Frame()

	c := copyFor(LangZH)
	if !tt.HasText(c.SettingsActionMotion) || !tt.HasText(c.ActionMotionFollowSystem) {
		t.Fatalf("QuickSettings missing motion row/default label; texts=%v", tt.Texts())
	}

	// Cycle follow_system -> full -> subtle -> off -> follow_system
	wantSeq := []config.ActionMotionMode{
		config.ActionMotionFull,
		config.ActionMotionSubtle,
		config.ActionMotionOff,
		config.ActionMotionFollowSystem,
	}
	wantLabels := []string{
		c.ActionMotionFollowSystem,
		c.ActionMotionFull,
		c.ActionMotionSubtle,
		c.ActionMotionOff,
	}
	for i, lbl := range wantLabels {
		if err := tt.Click(lbl); err != nil {
			t.Fatalf("step %d click %q failed: %v", i, lbl, err)
		}
		tt.Frame()
		if got := qs.ActionMotionMode.Get(); got != wantSeq[i] {
			t.Fatalf("step %d got mode=%q, want %q", i, got, wantSeq[i])
		}
	}
	if len(seen) != 4 {
		t.Fatalf("expected 4 callbacks, got %v", seen)
	}

	// Verify SessionCore.applyRuntimePreferences propagates ActionFeedbackMotion to OverlayManager.
	mgr := NewOverlayManager(1, false)
	defer mgr.Close()
	st, err := mgr.BindDisplay("main", domain.Size{Width: 1280, Height: 720}, domain.Point{}, 1)
	if err != nil {
		t.Fatalf("BindDisplay: %v", err)
	}
	core := &SessionCore{overlays: mgr}
	cfg := config.DefaultConfig()
	cfg.UI.ActionFeedbackMotion = config.ActionMotionSubtle
	core.applyRuntimePreferences(cfg)
	if got := st.VisualOptions().ActionMotionMode; got != config.ActionMotionSubtle {
		t.Fatalf("expected OverlayStore ActionMotionMode=subtle, got %q", got)
	}
	cfg.UI.ActionFeedbackMotion = config.ActionMotionOff
	core.applyRuntimePreferences(cfg)
	if got := st.VisualOptions().ActionMotionMode; got != config.ActionMotionOff {
		t.Fatalf("expected OverlayStore ActionMotionMode=off, got %q", got)
	}
}

func TestV074_SettingsActionMotionRoundTripAnd8Locales(t *testing.T) {
	mygoui.TakeTurn(t)
	cfg := config.DefaultConfig()
	cfg.UI.ActionFeedbackMotion = config.ActionMotionSubtle
	st := NewSettingsState(mygoui.NewSignal(LangEN), cfg, false, nil)
	if st.ActionFeedbackMotion.Get() != config.ActionMotionSubtle {
		t.Fatalf("expected initial ActionFeedbackMotion=subtle, got %q", st.ActionFeedbackMotion.Get())
	}

	st.ActionFeedbackMotion.Set(config.ActionMotionFull)
	built, err := st.BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig: %v", err)
	}
	if built.UI.ActionFeedbackMotion != config.ActionMotionFull {
		t.Fatalf("expected built ActionFeedbackMotion=full, got %q", built.UI.ActionFeedbackMotion)
	}

	built.UI.ActionFeedbackMotion = config.ActionMotionOff
	st.SyncFromConfig(built, false)
	if st.ActionFeedbackMotion.Get() != config.ActionMotionOff {
		t.Fatalf("expected synced ActionFeedbackMotion=off, got %q", st.ActionFeedbackMotion.Get())
	}

	// Render General tab across all 8 locales verifying zero missing labels.
	st.ActiveTab.Set(TabGeneral)
	for _, lang := range AllConcreteLanguages() {
		st.Lang.Set(lang)
		c := copyFor(lang)
		tt := mygoui.NewTester(func() { RenderSettings(st) }, 920, 640)
		tt.Frame()
		for _, want := range []string{c.SettingsActionMotion, c.ActionMotionFollowSystem, c.ActionMotionFull, c.ActionMotionSubtle, c.ActionMotionOff} {
			if !tt.HasText(want) {
				tt.Close()
				t.Fatalf("lang=%s Settings General tab missing %q", lang, want)
			}
		}
		tt.Close()
	}
}

func TestV074_ExecutionVisualPollerDedupeEpochTTLCancelAndNoLeak(t *testing.T) {
	mgr := NewOverlayManager(5, false)
	defer mgr.Close()
	st, err := mgr.BindDisplay("main", domain.Size{Width: 1280, Height: 720}, domain.Point{}, 1)
	if err != nil {
		t.Fatalf("BindDisplay: %v", err)
	}
	epochs := domain.NewEpochController()
	for epochs.Current() < 5 {
		epochs.Revoke(domain.RevokeEscPause, "advance")
	}
	app := &DesktopApp{
		OverlayManager: mgr,
		Epochs:         epochs,
	}
	app.lastLang.Store(LangEN)
	defer app.stopExecutionVisualPoller()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 1. UI epoch (5) > Broker epoch (4): MUST still apply cleanly in the decoupled broker domain!
	if !app.applyExecutionVisualStatus(ctx, uiclient.BrokerStatus{
		ActionVisual: &uiclient.ActionVisualFeedback{
			Seq: 1, Epoch: 4, Phase: "executing", ActionKind: "click", DisplayID: "main", TargetX: 100, TargetY: 200,
		},
	}) {
		t.Fatal("broker epoch 4 must NOT be rejected against UI epoch 5")
	}
	if st.VisualOptions().ActionFeedback == nil {
		t.Fatal("broker epoch 4 should paint ActionFeedback")
	}

	// 1b. Stale broker epoch (3 < broker epoch 4) is rejected.
	if app.applyExecutionVisualStatus(ctx, uiclient.BrokerStatus{
		ActionVisual: &uiclient.ActionVisualFeedback{
			Seq: 99, Epoch: 3, Phase: "executing", ActionKind: "click", DisplayID: "main", TargetX: 50, TargetY: 50,
		},
	}) {
		t.Fatal("stale broker epoch 3 (< 4) must be rejected")
	}

	// 2. Higher broker epoch 5, seq 10 applies cleanly (and never leaks typed secret).
	if !app.applyExecutionVisualStatus(ctx, uiclient.BrokerStatus{
		ActionVisual: &uiclient.ActionVisualFeedback{
			Seq: 10, Epoch: 5, Phase: "executing", ActionKind: "type", DisplayID: "main", TargetX: 120, TargetY: 240, BadgeText: "my-secret-pw",
		},
	}) {
		t.Fatal("fresh epoch 5 seq 10 should apply")
	}
	fb := st.VisualOptions().ActionFeedback
	if fb == nil || fb.BadgeText != copyFor(LangEN).ActionBadgeTyping || strings.Contains(fb.BadgeText, "secret") {
		t.Fatalf("unexpected ActionFeedback badge: %+v", fb)
	}

	// 3. Duplicate/older seq on same epoch is ignored.
	if app.applyExecutionVisualStatus(ctx, uiclient.BrokerStatus{
		ActionVisual: &uiclient.ActionVisualFeedback{
			Seq: 10, Epoch: 5, Phase: "executing", ActionKind: "click", DisplayID: "main", TargetX: 300, TargetY: 400,
		},
	}) {
		t.Fatal("duplicate seq 10 must be ignored")
	}
	if app.applyExecutionVisualStatus(ctx, uiclient.BrokerStatus{
		ActionVisual: &uiclient.ActionVisualFeedback{
			Seq: 9, Epoch: 5, Phase: "executing", ActionKind: "click", DisplayID: "main", TargetX: 300, TargetY: 400,
		},
	}) {
		t.Fatal("older seq 9 must be ignored")
	}

	// 4. Higher epoch resets seq tracking (seq=1 accepted).
	if !app.applyExecutionVisualStatus(ctx, uiclient.BrokerStatus{
		ActionVisual: &uiclient.ActionVisualFeedback{
			Seq: 1, Epoch: 6, Phase: "completed", ActionKind: "click", DisplayID: "main", TargetX: 200, TargetY: 300,
		},
	}) {
		t.Fatal("higher epoch 6 seq 1 must be accepted")
	}
	// Completed TTL (650ms) auto-clears.
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if st.VisualOptions().ActionFeedback == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if st.VisualOptions().ActionFeedback != nil {
		t.Fatalf("expected completed feedback to auto-clear after TTL, still %+v", st.VisualOptions().ActionFeedback)
	}

	// 5. Newer seq cancels pending TTL clear.
	app.applyExecutionVisualStatus(ctx, uiclient.BrokerStatus{
		ActionVisual: &uiclient.ActionVisualFeedback{
			Seq: 2, Epoch: 6, Phase: "completed", ActionKind: "click", DisplayID: "main", TargetX: 220, TargetY: 320,
		},
	})
	app.applyExecutionVisualStatus(ctx, uiclient.BrokerStatus{
		ActionVisual: &uiclient.ActionVisualFeedback{
			Seq: 3, Epoch: 6, Phase: "executing", ActionKind: "drag", DisplayID: "main", FromX: 10, FromY: 10, TargetX: 240, TargetY: 340,
		},
	})
	time.Sleep(800 * time.Millisecond)
	if got := st.VisualOptions().ActionFeedback; got == nil || got.Phase != "executing" {
		t.Fatalf("newer executing seq 3 should have canceled completed TTL clear, got %+v", got)
	}

	// 5b. Denied TTL >= 800ms hold + 250ms fade in OverlayManager (1150ms).
	if ttl := executionVisualTerminalTTL("denied"); ttl < deniedHoldDuration+deniedFadeDuration {
		t.Fatalf("denied TTL %v < hold+fade %v", ttl, deniedHoldDuration+deniedFadeDuration)
	}
	if ttl := executionVisualTerminalTTL("pending_approval"); ttl != 60*time.Second {
		t.Fatalf("pending_approval TTL = %v, want 60s", ttl)
	}
	if ttl := executionVisualTerminalTTL("executing"); ttl != 15*time.Second {
		t.Fatalf("executing TTL = %v, want 15s", ttl)
	}

	// 6. Background poller starts, polls, survives propagateEmergencyStop (0ms clear!), and clears after 5 consecutive fetch errors.
	beforeG := runtime.NumGoroutine()
	var polls atomic.Int64
	var failMode atomic.Bool
	doneCh := make(chan struct{})
	app.startExecutionVisualPollerWithFetch(doneCh, func(c context.Context) (uiclient.BrokerStatus, error) {
		n := polls.Add(1)
		if failMode.Load() {
			return uiclient.BrokerStatus{}, errors.New("status unavailable")
		}
		return uiclient.BrokerStatus{
			ActionVisual: &uiclient.ActionVisualFeedback{
				Seq: uint64(100 + n), Epoch: 6, Phase: "executing", ActionKind: "scroll", DisplayID: "main", TargetX: 400, TargetY: 500,
			},
		}, nil
	})
	pollDeadline := time.Now().Add(1 * time.Second)
	for time.Now().Before(pollDeadline) && st.VisualOptions().ActionFeedback == nil {
		time.Sleep(20 * time.Millisecond)
	}
	if st.VisualOptions().ActionFeedback == nil {
		t.Fatal("expected poller goroutine to paint ActionFeedback")
	}

	// propagateEmergencyStop clears immediately (0ms) WITHOUT permanently killing the poller.
	app.propagateEmergencyStop("test stop")
	if st.VisualOptions().ActionFeedback != nil {
		t.Fatal("propagateEmergencyStop must clear ActionFeedback at 0ms")
	}
	countAfterStop := polls.Load()
	rePaintDeadline := time.Now().Add(1 * time.Second)
	for time.Now().Before(rePaintDeadline) && (polls.Load() <= countAfterStop || st.VisualOptions().ActionFeedback == nil) {
		time.Sleep(20 * time.Millisecond)
	}
	if polls.Load() <= countAfterStop || st.VisualOptions().ActionFeedback == nil {
		t.Fatalf("poller must stay alive after propagateEmergencyStop: before=%d after=%d fb=%+v", countAfterStop, polls.Load(), st.VisualOptions().ActionFeedback)
	}

	// 5 consecutive fetch errors auto-clear stale active visual.
	failMode.Store(true)
	errDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(errDeadline) && st.VisualOptions().ActionFeedback != nil {
		time.Sleep(25 * time.Millisecond)
	}
	if st.VisualOptions().ActionFeedback != nil {
		t.Fatalf("expected 5 consecutive fetch errors to auto-clear stale visual, still %+v", st.VisualOptions().ActionFeedback)
	}

	app.stopExecutionVisualPoller()
	close(doneCh)
	// Allow runtime scheduler to reclaim finished goroutine.
	time.Sleep(50 * time.Millisecond)
	afterG := runtime.NumGoroutine()
	if afterG > beforeG+1 {
		t.Fatalf("possible goroutine leak after stopExecutionVisualPoller: before=%d after=%d", beforeG, afterG)
	}
	_ = control.StopSourceLiveBarButton
}

func TestV074_ExecutionVisualCoordinateProjectionAndConcurrentLifecycle(t *testing.T) {
	mgr := NewOverlayManager(1, false)
	defer mgr.Close()
	stMain, err := mgr.BindDisplay("main", domain.Size{Width: 1440, Height: 900}, domain.Point{X: 0, Y: 25}, 1)
	if err != nil {
		t.Fatalf("BindDisplay main: %v", err)
	}
	stSec, err := mgr.BindDisplay("sec", domain.Size{Width: 1920, Height: 1080}, domain.Point{X: 0, Y: 0}, 1)
	if err != nil {
		t.Fatalf("BindDisplay sec: %v", err)
	}
	app := &DesktopApp{
		OverlayManager:   mgr,
		Epochs:           domain.NewEpochController(),
		primaryDisplayID: "main",
		displayMetas: map[string]overlayDisplayMeta{
			"main": {Origin: domain.Point{X: 0, Y: 0}, Size: domain.Size{Width: 1440, Height: 900}, Scale: 1.0, Inset: domain.Point{X: 0, Y: 25}},
			"sec":  {Origin: domain.Point{X: 1440, Y: 0}, Size: domain.Size{Width: 1920, Height: 1080}, Scale: 1.0, Inset: domain.Point{X: 0, Y: 0}},
		},
	}
	app.lastLang.Store(LangEN)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Empty DisplayID matching secondary monitor desktop point (1640, 300) projects to local (200, 300); non-drag From omitted!
	if !app.applyExecutionVisualStatus(ctx, uiclient.BrokerStatus{
		ActionVisual: &uiclient.ActionVisualFeedback{
			Seq: 1, Epoch: 1, Phase: "executing", ActionKind: "click", DisplayID: "", TargetX: 1640, TargetY: 300,
			TargetRect: &domain.Rect{X: 1540, Y: 200, Width: 200, Height: 160},
		},
	}) {
		t.Fatal("expected secondary display event to apply")
	}
	fbSec := stSec.VisualOptions().ActionFeedback
	if fbSec == nil || fbSec.Target != (domain.Point{X: 200, Y: 300}) || fbSec.From != (domain.Point{}) {
		t.Fatalf("unexpected projected secondary feedback: %+v", fbSec)
	}
	if fbSec.TargetRect == nil || *fbSec.TargetRect != (domain.Rect{X: 100, Y: 200, Width: 200, Height: 160}) {
		t.Fatalf("unexpected projected TargetRect: %+v", fbSec.TargetRect)
	}

	// Main display with OverlayInset (0, 25) shifts Y by -25.
	if !app.applyExecutionVisualStatus(ctx, uiclient.BrokerStatus{
		ActionVisual: &uiclient.ActionVisualFeedback{
			Seq: 2, Epoch: 1, Phase: "executing", ActionKind: "click", DisplayID: "main", TargetX: 300, TargetY: 225,
		},
	}) {
		t.Fatal("expected main display event to apply")
	}
	fbMain := stMain.VisualOptions().ActionFeedback
	if fbMain == nil || fbMain.Target != (domain.Point{X: 300, Y: 200}) {
		t.Fatalf("expected OverlayInset projection (300,200), got %+v", fbMain)
	}

	// Windows DPI scale projection helper check.
	winMeta := overlayDisplayMeta{Origin: domain.Point{X: 0, Y: 0}, Size: domain.Size{Width: 1920, Height: 1080}, Scale: 2.0}
	winGeom := tutor.OverlayGeometry{DisplayID: "win", LogicalSize: domain.Size{Width: 1920, Height: 1080}, OverlayInset: domain.Point{X: 0, Y: 20}}
	if got := projectDesktopPointToOverlay(domain.Point{X: 1000, Y: 640}, winGeom, winMeta, "windows"); got != (domain.Point{X: 500, Y: 300}) {
		t.Fatalf("windows DPI projection got %+v, want (500,300)", got)
	}

	// Takeover with empty DisplayID and (0,0) target anchors centered near top below LiveBar (720, 76), never vertically centered.
	if !app.applyExecutionVisualStatus(ctx, uiclient.BrokerStatus{
		ActionVisual: &uiclient.ActionVisualFeedback{
			Seq: 3, Epoch: 1, Phase: "takeover", DisplayID: "", TargetX: 0, TargetY: 0,
		},
	}) {
		t.Fatal("expected takeover event to apply")
	}
	fbTO := stMain.VisualOptions().ActionFeedback
	if fbTO == nil || fbTO.Target != (domain.Point{X: 720, Y: 76}) {
		t.Fatalf("expected takeover anchored at (720,76), got %+v", fbTO)
	}
	if fbTO.Target.Y >= 900.0/4.0 {
		t.Fatalf("expected takeover pill near top (< %.1f), got Y=%.1f", 900.0/4.0, fbTO.Target.Y)
	}

	// Concurrent start/stop/close under -race; start after close must be rejected cleanly.
	doneCh := make(chan struct{})
	defer close(doneCh)
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if j%2 == 0 {
					app.startExecutionVisualPollerWithFetch(doneCh, func(c context.Context) (uiclient.BrokerStatus, error) {
						return uiclient.BrokerStatus{}, nil
					})
				} else {
					app.stopExecutionVisualPoller()
				}
			}
		}()
	}
	time.Sleep(15 * time.Millisecond)
	app.closeExecutionVisualPoller()
	wg.Wait()
	app.startExecutionVisualPollerWithFetch(doneCh, func(c context.Context) (uiclient.BrokerStatus, error) {
		return uiclient.BrokerStatus{}, nil
	})
	app.execVisualMu.Lock()
	cancelAfterClose := app.execVisualCancel
	app.execVisualMu.Unlock()
	if cancelAfterClose != nil {
		t.Fatal("startExecutionVisualPoller must not start after closeExecutionVisualPoller")
	}
}

func TestV074_QuickSettingsRootScrollReachableAt560(t *testing.T) {
	mygoui.TakeTurn(t)
	qs := NewQuickSettingsState(LangZH)
	tt := mygoui.NewTester(func() { RenderQuickSettings(qs) }, QuickSettingsDrawerWidth, 560)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("更多") || !tt.HasText(defaultQuickSettingsVer) {
		t.Fatalf("Row 8 More/version missing at 560 height; texts=%v", tt.Texts())
	}
	if err := tt.Click("更多"); err != nil {
		t.Fatalf("Row 8 More must be reachable at 560 height: %v", err)
	}
	tt.Frame()
	if qs.Page.Get() != QSMore {
		t.Fatalf("expected clicking More to navigate to QSMore, got %v", qs.Page.Get())
	}
}
