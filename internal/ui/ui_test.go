package ui

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
)

func TestLiveBarHoldToTalkSharedLanguageAndStopNotification(t *testing.T) {
	sharedLang := mygoui.NewSignal(LangZH)
	lb := NewLiveBarStateWithLang(sharedLang, 1)
	qi := NewQuickInputStateWithLang(sharedLang)

	var stopCalled bool
	var abortCount int
	var pttStates []bool
	lb.OnStop = func() { stopCalled = true }
	lb.OnAbortPTT = func() { abortCount++ }
	lb.OnTogglePTT = func(v bool) { pttStates = append(pttStates, v) }

	tester := mygoui.NewTester(func() { RenderLiveBar(lb) }, liveBarWindowWidth, 340)
	defer tester.Close()

	// Dead permanently-disabled "Window (Soon)" placeholder is removed; Hide lives cleanly inside ••• More popover.
	if _, ok := tester.Find("单窗(敬请期待)"); ok {
		t.Fatal("dead single-window placeholder button must not clutter LiveBar")
	}
	if err := tester.Click("更多"); err != nil {
		t.Fatalf("open More menu in ZH: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("隐藏悬浮条"); !ok {
		t.Fatal("expected Hide LiveBar item in ZH More menu")
	}
	// Close menu before testing PTT press/release.
	if err := tester.Click("更多"); err != nil {
		t.Fatalf("close More menu: %v", err)
	}
	tester.Frame()

	// True hold-to-talk via Press / Release.
	pttRect, ok := tester.Find("按住说话")
	if !ok {
		t.Fatal("PTT button not found")
	}
	tester.Press(pttRect.Center(), 0)
	if !lb.Listening.Get() || len(pttStates) != 1 || !pttStates[0] {
		t.Fatalf("expected listening=true while PTT pressed, got listening=%v states=%v", lb.Listening.Get(), pttStates)
	}
	time.Sleep(330 * time.Millisecond)
	tester.Release(pttRect.Center())
	if lb.Listening.Get() || len(pttStates) != 2 || pttStates[1] {
		t.Fatalf("expected listening=false after PTT released, got listening=%v states=%v", lb.Listening.Get(), pttStates)
	}

	// Pointer cancellation (e.g. window blur / drag cancel) MUST abort via OnAbortPTT and NEVER
	// trigger OnTogglePTT(false) normal release commit.
	tester.Press(pttRect.Center(), 0)
	if !lb.Listening.Get() || len(pttStates) != 3 || !pttStates[2] {
		t.Fatalf("expected listening=true before cancel, got listening=%v states=%v", lb.Listening.Get(), pttStates)
	}
	tester.CancelPress()
	if lb.Listening.Get() || abortCount != 1 || len(pttStates) != 3 {
		t.Fatalf("expected CancelPress to call OnAbortPTT without OnTogglePTT(false), got listening=%v abort=%d states=%v",
			lb.Listening.Get(), abortCount, pttStates)
	}

	// Switch language ZH -> EN via More menu and verify QuickInput shares the exact same Signal.
	if err := tester.Click("更多"); err != nil {
		t.Fatalf("open More menu to switch lang: %v", err)
	}
	tester.Frame()
	if err := tester.Click("Switch to English"); err != nil {
		t.Fatalf("click EN switch: %v", err)
	}
	tester.Frame()
	if lb.Lang.Get() != LangEN || qi.Lang.Get() != LangEN {
		t.Fatalf("expected shared LangEN, got lb=%s qi=%s", lb.Lang.Get(), qi.Lang.Get())
	}
	if _, ok := tester.Find("Window (Soon)"); ok {
		t.Fatal("dead single-window placeholder button must not clutter LiveBar in EN")
	}
	if err := tester.Click("More"); err != nil {
		t.Fatalf("open More menu in EN: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("Hide LiveBar"); !ok {
		t.Fatal("expected Hide LiveBar item in EN More menu")
	}
	if err := tester.Click("More"); err != nil {
		t.Fatalf("close More menu in EN: %v", err)
	}
	tester.Frame()

	// Activate listening again, then click Stop -> MUST invoke OnAbortPTT + OnStop
	// and MUST NOT invoke OnTogglePTT(false) (which would commit a paid PTT turn!).
	lb.SetListening(true)
	pttBeforeStop := len(pttStates)
	if err := tester.Click("Stop"); err != nil {
		t.Fatalf("click Stop: %v", err)
	}
	if !stopCalled || lb.Listening.Get() || abortCount != 2 || len(pttStates) != pttBeforeStop {
		t.Fatalf("expected Stop to call OnAbortPTT and OnStop without OnTogglePTT(false), got stop=%v listening=%v abort=%d states=%v",
			stopCalled, lb.Listening.Get(), abortCount, pttStates)
	}
}

func TestOverlayStoreDeepCopyBudgetsNamespacingAndMainThreadPosting(t *testing.T) {
	store := NewOverlayStore(1, true)
	tester := mygoui.NewTester(func() { RenderOverlay(store) }, 640, 360)
	defer tester.Close()

	// Insert and update same annotation ID in place, and verify deep copy of Points.
	pts := []domain.Point{{X: 100, Y: 100}}
	if err := store.Apply(1, dsl.AnnotationCommand{Op: dsl.AnnotCircle, ID: "btn1", Points: pts, Radius: 24}); err != nil {
		t.Fatalf("apply 1 failed: %v", err)
	}
	pts[0].X = 999 // Mutate caller slice after Apply.

	_, items, _ := store.Snapshot()
	if items[0].Points[0].X != 100 {
		t.Fatalf("Apply did not clone Points slice: got %+v", items[0].Points)
	}
	items[0].Points[0].X = 888 // Mutate Snapshot slice.
	_, items2, _ := store.Snapshot()
	if items2[0].Points[0].X != 100 {
		t.Fatalf("Snapshot did not clone Points slice: got %+v", items2[0].Points)
	}

	// Update in place from a background goroutine (must marshal onto UI thread via ctx.Post without race).
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = store.Apply(1, dsl.AnnotationCommand{Op: dsl.AnnotCircle, ID: "btn1", Points: []domain.Point{{X: 140, Y: 160}}, Radius: 30})
	}()
	wg.Wait()
	tester.Frame()

	if _, ok := tester.AccessNamed("[btn1] circle(140,160 r=30)"); !ok {
		t.Fatalf("expected updated annotation text after UI Frame, got %+v", tester.AccessAll())
	}

	// User-provided "auto-1" MUST NOT collide with internal auto-generated IDs.
	if err := store.Apply(1, dsl.AnnotationCommand{Op: dsl.AnnotLabel, ID: "auto-1", Points: []domain.Point{{X: 10, Y: 10}}, Text: "user"}); err != nil {
		t.Fatalf("apply user auto-1: %v", err)
	}
	if err := store.Apply(1, dsl.AnnotationCommand{Op: dsl.AnnotLabel, ID: "", Points: []domain.Point{{X: 20, Y: 20}}, Text: "generated"}); err != nil {
		t.Fatalf("apply generated: %v", err)
	}
	_, items, _ = store.Snapshot()
	if len(items) != 3 {
		t.Fatalf("expected user 'auto-1' and auto-generated item not to collide, got %d items", len(items))
	}

	// Stale epoch update MUST return ErrStaleOverlayEpoch.
	if err := store.Apply(99, dsl.AnnotationCommand{Op: dsl.AnnotLabel, ID: "stale", Points: []domain.Point{{X: 10, Y: 10}}, Text: "bad"}); !errors.Is(err, ErrStaleOverlayEpoch) {
		t.Fatalf("expected ErrStaleOverlayEpoch, got %v", err)
	}

	// Oversized label / points and disallowed write ops MUST return ErrInvalidAnnotation.
	if err := store.Apply(1, dsl.AnnotationCommand{Op: dsl.AnnotLabel, ID: "big", Points: []domain.Point{{X: 10, Y: 10}}, Text: string(make([]byte, maxLabelBytes+1))}); !errors.Is(err, ErrInvalidAnnotation) {
		t.Fatalf("expected ErrInvalidAnnotation for oversized label, got %v", err)
	}
	if err := store.Apply(1, dsl.AnnotationCommand{Op: dsl.AnnotationOp("click"), ID: "evil", Points: []domain.Point{{X: 10, Y: 10}}}); !errors.Is(err, ErrInvalidAnnotation) {
		t.Fatalf("expected ErrInvalidAnnotation for disallowed write op on direct store Apply, got %v", err)
	}

	// Epoch revocation MUST immediately clear all prior annotations.
	store.OnEpochRevoked(2)
	tester.Frame()
	epoch, items, _ := store.Snapshot()
	if epoch != 2 || len(items) != 0 {
		t.Fatalf("expected epoch=2 and 0 items after revoke, got epoch=%d items=%+v", epoch, items)
	}
	if _, ok := tester.AccessNamed("[btn1] circle(140,160 r=30)"); ok {
		t.Fatal("revoked annotation must disappear from rendered accessibility tree")
	}

	// Capacity bound MUST return ErrOverlayCapacityExceeded instead of unbounded growth.
	for i := 0; i < maxAnnotations; i++ {
		if err := store.Apply(2, dsl.AnnotationCommand{Op: dsl.AnnotLabel, ID: fmt.Sprintf("k-%d", i), Points: []domain.Point{{X: 10, Y: 10}}, Text: "ok"}); err != nil {
			t.Fatalf("apply %d failed: %v", i, err)
		}
	}
	if err := store.Apply(2, dsl.AnnotationCommand{Op: dsl.AnnotLabel, ID: "overflow", Points: []domain.Point{{X: 10, Y: 10}}, Text: "no"}); !errors.Is(err, ErrOverlayCapacityExceeded) {
		t.Fatalf("expected ErrOverlayCapacityExceeded at cap+1, got %v", err)
	}
}

func TestDesktopAppEpochRevocationMarshalsToUIThread(t *testing.T) {
	app := NewDesktopApp(LangEN, false, nil)
	defer app.Close()

	tester := mygoui.NewTester(func() { RenderLiveBar(app.LiveBar) }, 560, 80)
	defer tester.Close()

	app.LiveBar.SetListening(true)
	// Revoke from a background goroutine (simulating OS takeover watcher).
	app.Epochs.Revoke(domain.RevokeHumanTakeover, "physical mouse move")

	// Pump frames briefly until posted UI update runs.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if app.LiveBar.Epoch.Get() == 2 && !app.LiveBar.Listening.Get() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("expected background revoke to update LiveBar on UI thread; epoch=%d listening=%v",
		app.LiveBar.Epoch.Get(), app.LiveBar.Listening.Get())
}

func TestQuickInputHeadlessSubmit(t *testing.T) {
	qi := NewQuickInputState(LangEN)
	var submitted string
	qi.OnSubmit = func(s string) { submitted = s }

	tester := mygoui.NewTester(func() { RenderQuickInput(qi) }, 480, 120)
	defer tester.Close()

	qi.Draft.Set("Highlight the export button")
	if err := tester.Click("Send"); err != nil {
		t.Fatalf("click Send: %v", err)
	}
	if submitted != "Highlight the export button" {
		t.Fatalf("unexpected submitted text: %q", submitted)
	}
	if qi.Draft.Get() != "" {
		t.Fatalf("draft should clear after submit, got %q", qi.Draft.Get())
	}
}

func TestSelectOverlayBoundsPrefersWorkAreaOverFullDisplay(t *testing.T) {
	d := mygo.Display{
		Bounds:   mygo.Rectangle{X: 0, Y: 0, Width: 1280, Height: 800},
		WorkArea: mygo.Rectangle{X: 0, Y: 25, Width: 1280, Height: 708},
	}
	got := selectOverlayBounds(d)
	if got != d.WorkArea {
		t.Fatalf("expected WorkArea %+v, got %+v", d.WorkArea, got)
	}

	dNoWork := mygo.Display{
		Bounds: mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080},
	}
	if got := selectOverlayBounds(dNoWork); got != dNoWork.Bounds {
		t.Fatalf("expected fallback Bounds %+v, got %+v", dNoWork.Bounds, got)
	}
}
