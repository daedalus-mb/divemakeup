package takeover

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
)

type fakeRunner struct {
	mu       sync.Mutex
	emitFn   func(rawInputEvent)
	reportFn func(monitorStatus)
	runFn    func(ctx context.Context, emit func(rawInputEvent), report func(monitorStatus)) error
}

func (f *fakeRunner) Run(ctx context.Context, emit func(rawInputEvent), report func(monitorStatus)) error {
	f.mu.Lock()
	f.emitFn = emit
	f.reportFn = report
	custom := f.runFn
	f.mu.Unlock()
	if custom != nil {
		return custom(ctx, emit, report)
	}
	report(monitorStatus{LoopAlive: true, KeyboardMonitorValid: true, PointerMonitorValid: true})
	<-ctx.Done()
	return ctx.Err()
}

func (f *fakeRunner) send(ev rawInputEvent) {
	f.mu.Lock()
	fn := f.emitFn
	f.mu.Unlock()
	if fn != nil {
		fn(ev)
	}
}

func (f *fakeRunner) report(st monitorStatus) {
	f.mu.Lock()
	fn := f.reportFn
	f.mu.Unlock()
	if fn != nil {
		fn(st)
	}
}

func waitForSignals(t *testing.T, ch <-chan ports.TakeoverSignal, want int) []ports.TakeoverSignal {
	t.Helper()
	out := make([]ports.TakeoverSignal, 0, want)
	deadline := time.After(2 * time.Second)
	for len(out) < want {
		select {
		case s := <-ch:
			out = append(out, s)
		case <-deadline:
			t.Fatalf("timed out waiting for %d signals (got %d: %+v)", want, len(out), out)
		}
	}
	return out
}

func TestWatcherEscAutoRepeatEdgeDetectionTagScopingAndApprovalTTL(t *testing.T) {
	var clockMu sync.Mutex
	now := time.Now()
	clock := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		now = now.Add(d)
		clockMu.Unlock()
	}

	fr := &fakeRunner{}
	var w *Watcher
	w = newWithRunner(fr, Options{
		HeartbeatInterval: 20 * time.Millisecond,
		HeartbeatTimeout:  500 * time.Millisecond,
		DoubleEscWindow:   800 * time.Millisecond,
		ExpectedSourceTag: 0xD1BE,
		NowFn:             clock,
	})

	sigCh := make(chan ports.TakeoverSignal, 16)
	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		w.Wait()
	}()

	if err := w.Start(ctx, func(sig ports.TakeoverSignal) { sigCh <- sig }); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// 1. Holding Esc down (10 auto-repeats before release) MUST emit ONLY ONE RevokeEscPause!
	fr.send(rawInputEvent{kind: rawEscapeDown, sourceTag: 0xD1BE})
	sig1 := waitForSignals(t, sigCh, 1)
	for i := 0; i < 10; i++ {
		advance(50 * time.Millisecond)
		fr.send(rawInputEvent{kind: rawEscapeDown, isRepeat: true, sourceTag: 0xD1BE})
	}
	// Release Esc, wait 100ms (total 600ms <= 800ms), press fresh second Esc -> MUST emit RevokeEscTerminate!
	fr.send(rawInputEvent{kind: rawEscapeUp})
	advance(100 * time.Millisecond)
	fr.send(rawInputEvent{kind: rawEscapeDown})
	fr.send(rawInputEvent{kind: rawEscapeUp})
	sig2 := waitForSignals(t, sigCh, 1)

	// Wait 801ms (> DoubleEscWindow) and press Esc -> MUST emit RevokeEscPause again!
	advance(801 * time.Millisecond)
	fr.send(rawInputEvent{kind: rawEscapeDown})
	fr.send(rawInputEvent{kind: rawEscapeUp})
	sig3 := waitForSignals(t, sigCh, 1)

	got := append(append(sig1, sig2...), sig3...)
	if got[0].Reason != domain.RevokeEscPause || got[1].Reason != domain.RevokeEscTerminate || got[2].Reason != domain.RevokeEscPause {
		t.Fatalf("unexpected Esc sequence: %+v", got)
	}

	// 2. ExpectedSourceTag is IGNORED when automation is NOT active (prevents spoofing when idle).
	w.SetAutomationActive(false)
	fr.send(rawInputEvent{kind: rawPointerMove, sourceTag: 0xD1BE})
	gotTag := waitForSignals(t, sigCh, 1)
	if gotTag[0].Reason != domain.RevokeHumanTakeover {
		t.Fatalf("expected tagged move during idle to trigger takeover, got %+v", gotTag[0])
	}

	// While automation IS active, tagged non-Esc pointer move is filtered, while wheel/untagged still triggers.
	w.SetAutomationActive(true)
	fr.send(rawInputEvent{kind: rawPointerMove, sourceTag: 0xD1BE})
	fr.send(rawInputEvent{kind: rawMouseWheel})
	gotWheel := waitForSignals(t, sigCh, 1)
	if gotWheel[0].Reason != domain.RevokeHumanTakeover {
		t.Fatalf("expected scroll wheel takeover, got %+v", gotWheel[0])
	}
	w.SetAutomationActive(false)

	// 3. Approval TTL expires automatically so pointer-move monitoring can never be muted permanently.
	w.SetApprovalInProgress(200 * time.Millisecond)
	fr.send(rawInputEvent{kind: rawPointerMove}) // muted during approval TTL
	fr.send(rawInputEvent{kind: rawKeyDown})     // keyboard ALWAYS active during approval
	gotKey := waitForSignals(t, sigCh, 1)
	if gotKey[0].Reason != domain.RevokeHumanTakeover {
		t.Fatalf("expected key takeover during approval, got %+v", gotKey[0])
	}
	advance(250 * time.Millisecond)              // approval TTL expired
	fr.send(rawInputEvent{kind: rawPointerMove}) // now active again!
	gotAfterTTL := waitForSignals(t, sigCh, 1)
	if gotAfterTTL[0].Reason != domain.RevokeHumanTakeover {
		t.Fatalf("expected pointer move after approval TTL expiry to trigger takeover, got %+v", gotAfterTTL[0])
	}
}

func TestWatcherFaultLatchingOrderedHealthAndRestartableLifecycle(t *testing.T) {
	var healthMu sync.Mutex
	var healthSeq []bool

	fr := &fakeRunner{}
	var w *Watcher
	w = newWithRunner(fr, Options{
		HeartbeatInterval: 20 * time.Millisecond,
		HeartbeatTimeout:  200 * time.Millisecond,
		OnHealthChange: func(h bool) {
			// Verify reentrant Healthy() call inside OnHealthChange does not deadlock!
			_ = w.Healthy()
			healthMu.Lock()
			healthSeq = append(healthSeq, h)
			healthMu.Unlock()
		},
	})

	// Reject nil handler and pre-cancelled context.
	if err := w.Start(context.Background(), nil); !errors.Is(err, ErrNilSignalHandler) {
		t.Fatalf("expected ErrNilSignalHandler, got %v", err)
	}
	cctx, ccancel := context.WithCancel(context.Background())
	ccancel()
	if err := w.Start(cctx, func(ports.TakeoverSignal) {}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	// Run 1: native keyboard monitor becomes invalid while timer still ticks -> fault LATCHES unhealthy,
	// and subsequent ordinary heartbeats MUST NOT restore Healthy()!
	ctx1, cancel1 := context.WithCancel(context.Background())
	if err := w.Start(ctx1, func(ports.TakeoverSignal) {}); err != nil {
		t.Fatalf("Start run 1: %v", err)
	}
	if !w.Healthy() {
		t.Fatal("expected Healthy()==true after start")
	}
	fr.report(monitorStatus{LoopAlive: true, KeyboardMonitorValid: false, PointerMonitorValid: true})
	if w.Healthy() {
		t.Fatal("keyboard monitor loss MUST immediately make Healthy()==false")
	}
	// Subsequent healthy heartbeat MUST NOT clear latched fault automatically!
	fr.report(monitorStatus{LoopAlive: true, KeyboardMonitorValid: true, PointerMonitorValid: true})
	if w.Healthy() {
		t.Fatal("ordinary heartbeat MUST NOT automatically clear a latched monitor fault")
	}

	cancel1()
	w.Wait()

	healthMu.Lock()
	if len(healthSeq) == 0 || healthSeq[len(healthSeq)-1] != false {
		healthMu.Unlock()
		t.Fatalf("last published health state after cancel must be false, got %v", healthSeq)
	}
	healthMu.Unlock()

	// Run 2: Watcher cleanly restarts after full Wait()!
	ctx2, cancel2 := context.WithCancel(context.Background())
	if err := w.Start(ctx2, func(ports.TakeoverSignal) {}); err != nil {
		t.Fatalf("restart Start run 2 failed: %v", err)
	}
	if !w.Healthy() {
		t.Fatal("expected restarted watcher to be healthy")
	}
	cancel2()
	w.Wait()
}

func TestWatcherNonBlockingHookWithBlockingAndPanickingUserCallback(t *testing.T) {
	fr := &fakeRunner{}
	var w *Watcher
	w = newWithRunner(fr, Options{
		HeartbeatInterval: 20 * time.Millisecond,
		HeartbeatTimeout:  500 * time.Millisecond,
	})

	blockCh := make(chan struct{})
	var entered atomic.Bool
	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		w.Wait()
	}()

	if err := w.Start(ctx, func(_ ports.TakeoverSignal) {
		if entered.CompareAndSwap(false, true) {
			<-blockCh
			panic("simulated consumer panic")
		}
	}); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// Native emit returns immediately even when user onSignal blocks!
	doneEmit := make(chan struct{})
	go func() {
		fr.send(rawInputEvent{kind: rawMouseClick})
		close(doneEmit)
	}()
	select {
	case <-doneEmit:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("native hook emit blocked on user onSignal callback!")
	}

	// Unblock callback so it panics -> panic MUST be recovered and latch monitor unhealthy!
	close(blockCh)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if !w.Healthy() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("expected panic inside user onSignal to latch watcher unhealthy")
}

func TestApprovalWindowClickExclusionDoesNotSelfDestructAndOutsideClickTriggersTakeover(t *testing.T) {
	fr := &fakeRunner{}
	w := newWithRunner(fr, Options{
		HeartbeatInterval: 20 * time.Millisecond,
		HeartbeatTimeout:  500 * time.Millisecond,
	})
	w.SetApprovalInProgress(5 * time.Second)
	w.SetApprovalWindowRect(domain.Rect{X: 80, Y: 80, Width: 440, Height: 240})

	// Click strictly inside approval window bounds MUST NOT trigger takeover (ZCode H).
	if _, fired := w.processRawEvent(rawInputEvent{
		kind:     rawMouseClick,
		hasPoint: true,
		point:    domain.Point{X: 400, Y: 280},
	}); fired {
		t.Fatal("click inside isolated approval window should not self-destruct approval challenge")
	}

	// Click outside approval window bounds MUST still trigger human takeover immediately!
	if sig, fired := w.processRawEvent(rawInputEvent{
		kind:     rawMouseClick,
		hasPoint: true,
		point:    domain.Point{X: 700, Y: 500},
	}); !fired || sig.Reason != domain.RevokeHumanTakeover {
		t.Fatalf("click outside approval window must trigger takeover, got fired=%v sig=%+v", fired, sig)
	}

	// Keyboard input during approval MUST still trigger takeover immediately!
	if sig, fired := w.processRawEvent(rawInputEvent{kind: rawKeyDown}); !fired || sig.Reason != domain.RevokeHumanTakeover {
		t.Fatalf("keyboard input during approval must trigger takeover, got fired=%v sig=%+v", fired, sig)
	}
}

func TestApprovalWindowBottomRightSyncAndClearResetsRect(t *testing.T) {
	fr := &fakeRunner{}
	w := newWithRunner(fr, Options{
		HeartbeatInterval: 20 * time.Millisecond,
		HeartbeatTimeout:  500 * time.Millisecond,
	})
	// Fail-closed start: zero rect rejects clicks everywhere even while approval is in progress.
	w.SetApprovalWindowRect(domain.Rect{})
	w.SetApprovalInProgress(5 * time.Second)
	if sig, fired := w.processRawEvent(rawInputEvent{
		kind:     rawMouseClick,
		hasPoint: true,
		point:    domain.Point{X: 1600, Y: 900},
	}); !fired || sig.Reason != domain.RevokeHumanTakeover {
		t.Fatalf("zero rect must fail closed on click, got fired=%v sig=%+v", fired, sig)
	}

	// Sync dynamic bottom-right approval bounds (460x280 at 1436,776 on 1920x1080).
	brRect := domain.Rect{X: 1426, Y: 736, Width: 480, Height: 332}
	w.SetApprovalWindowRect(brRect)

	// Click inside synced bottom-right Approve button MUST NOT revoke!
	if _, fired := w.processRawEvent(rawInputEvent{
		kind:     rawMouseClick,
		hasPoint: true,
		point:    domain.Point{X: 1840, Y: 1030},
	}); fired {
		t.Fatal("click inside synced bottom-right approval window must not trigger takeover")
	}

	// Click outside (including old hardcoded top-left 80,80..520,320!) MUST trigger takeover.
	if sig, fired := w.processRawEvent(rawInputEvent{
		kind:     rawMouseClick,
		hasPoint: true,
		point:    domain.Point{X: 200, Y: 200},
	}); !fired || sig.Reason != domain.RevokeHumanTakeover {
		t.Fatalf("click outside synced bottom-right rect (at stale top-left) must trigger takeover, got fired=%v sig=%+v", fired, sig)
	}

	// ClearApprovalInProgress MUST clear both approvalUntil and approvalWindowRect.
	w.ClearApprovalInProgress()
	w.approvalMu.RLock()
	clearedUntil := w.approvalUntil
	clearedRect := w.approvalWindowRect
	w.approvalMu.RUnlock()
	if !clearedUntil.IsZero() || clearedRect != (domain.Rect{}) {
		t.Fatalf("ClearApprovalInProgress left stale state: until=%v rect=%+v", clearedUntil, clearedRect)
	}
	w.SetApprovalInProgress(5 * time.Second)
	if sig, fired := w.processRawEvent(rawInputEvent{
		kind:     rawMouseClick,
		hasPoint: true,
		point:    domain.Point{X: 1840, Y: 1030},
	}); !fired || sig.Reason != domain.RevokeHumanTakeover {
		t.Fatalf("after ClearApprovalInProgress, old bottom-right rect must no longer exclude clicks, got fired=%v sig=%+v", fired, sig)
	}
}

func TestApprovalWindowMicroDragInsideExcludedAndOutsideFailsClosed(t *testing.T) {
	var clockMu sync.Mutex
	now := time.Now()
	w := newWithRunner(&fakeRunner{}, Options{
		HeartbeatInterval: 20 * time.Millisecond,
		HeartbeatTimeout:  500 * time.Millisecond,
		NowFn: func() time.Time {
			clockMu.Lock()
			defer clockMu.Unlock()
			return now
		},
	})
	rect := domain.Rect{X: 100, Y: 100, Width: 460, Height: 280}
	w.SetApprovalInProgress(5 * time.Second)
	w.SetApprovalWindowRect(rect)

	// 1. Trackpad/mouse micro-drag strictly inside approvalWindowRect: click -> 1..5px drag -> up MUST NOT revoke.
	if _, fired := w.processRawEvent(rawInputEvent{
		kind:     rawMouseClick,
		hasPoint: true,
		point:    domain.Point{X: 480, Y: 330},
	}); fired {
		t.Fatal("press inside approvalWindowRect must not trigger takeover")
	}
	for _, pt := range []domain.Point{{X: 481, Y: 331}, {X: 483, Y: 332}, {X: 485, Y: 334}} {
		if _, fired := w.processRawEvent(rawInputEvent{
			kind:     rawMouseDrag,
			hasPoint: true,
			point:    pt,
		}); fired {
			t.Fatalf("micro-drag inside approvalWindowRect at %+v must not trigger takeover", pt)
		}
	}
	if _, fired := w.processRawEvent(rawInputEvent{kind: rawMouseButtonUp}); fired {
		t.Fatal("button up after micro-drag inside approvalWindowRect must not trigger takeover")
	}

	// 2. After button up, stray rawMouseDrag inside approvalWindowRect (no active inside press) MUST trigger takeover.
	if sig, fired := w.processRawEvent(rawInputEvent{
		kind:     rawMouseDrag,
		hasPoint: true,
		point:    domain.Point{X: 485, Y: 334},
	}); !fired || sig.Reason != domain.RevokeHumanTakeover {
		t.Fatalf("drag without prior inside press must trigger takeover, got fired=%v sig=%+v", fired, sig)
	}

	// 3. Press inside -> drag outside MUST trigger takeover immediately, and dragging BACK inside stays revoked (fail-closed).
	if _, fired := w.processRawEvent(rawInputEvent{
		kind:     rawMouseClick,
		hasPoint: true,
		point:    domain.Point{X: 200, Y: 200},
	}); fired {
		t.Fatal("press inside approvalWindowRect must not trigger takeover")
	}
	if sig, fired := w.processRawEvent(rawInputEvent{
		kind:     rawMouseDrag,
		hasPoint: true,
		point:    domain.Point{X: 600, Y: 200},
	}); !fired || sig.Reason != domain.RevokeHumanTakeover {
		t.Fatalf("drag leaving approvalWindowRect must trigger takeover, got fired=%v sig=%+v", fired, sig)
	}
	if sig, fired := w.processRawEvent(rawInputEvent{
		kind:     rawMouseDrag,
		hasPoint: true,
		point:    domain.Point{X: 220, Y: 220},
	}); !fired || sig.Reason != domain.RevokeHumanTakeover {
		t.Fatalf("drag re-entering approvalWindowRect after leaving must stay fail-closed, got fired=%v sig=%+v", fired, sig)
	}
	_, _ = w.processRawEvent(rawInputEvent{kind: rawMouseButtonUp})

	// 4. Press outside -> drag inside approvalWindowRect MUST trigger takeover.
	if sig, fired := w.processRawEvent(rawInputEvent{
		kind:     rawMouseClick,
		hasPoint: true,
		point:    domain.Point{X: 20, Y: 20},
	}); !fired || sig.Reason != domain.RevokeHumanTakeover {
		t.Fatalf("press outside approvalWindowRect must trigger takeover, got fired=%v sig=%+v", fired, sig)
	}
	if sig, fired := w.processRawEvent(rawInputEvent{
		kind:     rawMouseDrag,
		hasPoint: true,
		point:    domain.Point{X: 200, Y: 200},
	}); !fired || sig.Reason != domain.RevokeHumanTakeover {
		t.Fatalf("drag originating outside approvalWindowRect must trigger takeover even inside rect, got fired=%v sig=%+v", fired, sig)
	}
	_, _ = w.processRawEvent(rawInputEvent{kind: rawMouseButtonUp})

	// 5. Empty SetApprovalWindowRect clears approvalPressInside cleanly.
	_, _ = w.processRawEvent(rawInputEvent{kind: rawMouseClick, hasPoint: true, point: domain.Point{X: 200, Y: 200}})
	w.SetApprovalWindowRect(domain.Rect{})
	w.SetApprovalWindowRect(rect)
	if sig, fired := w.processRawEvent(rawInputEvent{kind: rawMouseDrag, hasPoint: true, point: domain.Point{X: 201, Y: 201}}); !fired || sig.Reason != domain.RevokeHumanTakeover {
		t.Fatalf("empty SetApprovalWindowRect must clear approvalPressInside, got fired=%v sig=%+v", fired, sig)
	}
	_, _ = w.processRawEvent(rawInputEvent{kind: rawMouseButtonUp})

	// 6. SetApprovalInProgress resets approvalPressInside cleanly.
	_, _ = w.processRawEvent(rawInputEvent{kind: rawMouseClick, hasPoint: true, point: domain.Point{X: 200, Y: 200}})
	w.SetApprovalInProgress(5 * time.Second)
	if sig, fired := w.processRawEvent(rawInputEvent{kind: rawMouseDrag, hasPoint: true, point: domain.Point{X: 201, Y: 201}}); !fired || sig.Reason != domain.RevokeHumanTakeover {
		t.Fatalf("SetApprovalInProgress must clear approvalPressInside, got fired=%v sig=%+v", fired, sig)
	}
	_, _ = w.processRawEvent(rawInputEvent{kind: rawMouseButtonUp})

	// 7. ClearApprovalInProgress resets approvalPressInside cleanly.
	_, _ = w.processRawEvent(rawInputEvent{kind: rawMouseClick, hasPoint: true, point: domain.Point{X: 200, Y: 200}})
	w.ClearApprovalInProgress()
	w.SetApprovalInProgress(5 * time.Second)
	w.SetApprovalWindowRect(rect)
	if sig, fired := w.processRawEvent(rawInputEvent{kind: rawMouseDrag, hasPoint: true, point: domain.Point{X: 201, Y: 201}}); !fired || sig.Reason != domain.RevokeHumanTakeover {
		t.Fatalf("ClearApprovalInProgress must clear approvalPressInside, got fired=%v sig=%+v", fired, sig)
	}
	_, _ = w.processRawEvent(rawInputEvent{kind: rawMouseButtonUp})

	// 8. TTL expiry clears approvalPressInside fail-closed.
	_, _ = w.processRawEvent(rawInputEvent{kind: rawMouseClick, hasPoint: true, point: domain.Point{X: 200, Y: 200}})
	clockMu.Lock()
	now = now.Add(6 * time.Second)
	clockMu.Unlock()
	if sig, fired := w.processRawEvent(rawInputEvent{kind: rawMouseDrag, hasPoint: true, point: domain.Point{X: 201, Y: 201}}); !fired || sig.Reason != domain.RevokeHumanTakeover {
		t.Fatalf("expired approval TTL must clear approvalPressInside and trigger takeover, got fired=%v sig=%+v", fired, sig)
	}
}
