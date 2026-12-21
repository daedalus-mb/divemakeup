package takeover

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
)

func TestV078ParseMouseModeAndStrictDefault(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want MouseMode
	}{
		{"", MouseModeCoexist},
		{"coexist", MouseModeCoexist},
		{" COEXIST ", MouseModeCoexist},
		{"unknown", MouseModeCoexist},
		{"strict", MouseModeStrict},
		{" STRICT ", MouseModeStrict},
	} {
		if got := ParseMouseMode(tc.raw); got != tc.want {
			t.Fatalf("ParseMouseMode(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}

	w := newWithRunner(&fakeRunner{}, Options{})
	if got := w.MouseMode(); got != MouseModeStrict {
		t.Fatalf("default Watcher.MouseMode() = %v, want MouseModeStrict (%v) for backward compatibility", got, MouseModeStrict)
	}
	w.SetMouseMode(MouseModeCoexist)
	if got := w.MouseMode(); got != MouseModeCoexist {
		t.Fatalf("after SetMouseMode(Coexist): got %v", got)
	}
	w.SetMouseMode(MouseModeStrict)
	if got := w.MouseMode(); got != MouseModeStrict {
		t.Fatalf("after SetMouseMode(Strict): got %v", got)
	}
}

func TestV078CoexistModeIgnoresPassiveMoveButArmsDeliberateInputsFast(t *testing.T) {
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
	w := newWithRunner(fr, Options{
		HeartbeatInterval: 20 * time.Millisecond,
		HeartbeatTimeout:  500 * time.Millisecond,
		DoubleEscWindow:   800 * time.Millisecond,
		NowFn:             clock,
	})
	w.SetMouseMode(MouseModeCoexist)

	sigCh := make(chan ports.TakeoverSignal, 16)
	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		w.Wait()
	}()
	if err := w.Start(ctx, func(sig ports.TakeoverSignal) { sigCh <- sig }); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// Passive pointer moves in Coexist MUST NOT abort active AI task.
	for i := 0; i < 20; i++ {
		fr.send(rawInputEvent{
			kind:     rawPointerMove,
			hasPoint: true,
			point:    domain.Point{X: float64(100 + i*25), Y: float64(200 + i*10)},
		})
	}
	select {
	case unexpected := <-sigCh:
		t.Fatalf("passive pointer move in MouseModeCoexist must NOT trigger takeover, got %+v", unexpected)
	case <-time.After(40 * time.Millisecond):
	}

	// Deliberate interventions MUST fire immediately (<30ms).
	deliberate := []struct {
		name string
		ev   rawInputEvent
		want domain.RevocationReason
		up   *rawInputEvent
	}{
		{"key", rawInputEvent{kind: rawKeyDown, detail: "key"}, domain.RevokeHumanTakeover, nil},
		{"click", rawInputEvent{kind: rawMouseClick, hasPoint: true, point: domain.Point{X: 300, Y: 300}}, domain.RevokeHumanTakeover, &rawInputEvent{kind: rawMouseButtonUp}},
		{"wheel", rawInputEvent{kind: rawMouseWheel}, domain.RevokeHumanTakeover, nil},
		{"drag", rawInputEvent{kind: rawMouseDrag, hasPoint: true, point: domain.Point{X: 320, Y: 320}}, domain.RevokeHumanTakeover, &rawInputEvent{kind: rawMouseButtonUp}},
		{"esc", rawInputEvent{kind: rawEscapeDown}, domain.RevokeEscPause, &rawInputEvent{kind: rawEscapeUp}},
	}
	for _, tc := range deliberate {
		start := time.Now()
		fr.send(tc.ev)
		select {
		case sig := <-sigCh:
			dur := time.Since(start)
			if sig.Reason != tc.want {
				t.Fatalf("%s: got reason %v, want %v", tc.name, sig.Reason, tc.want)
			}
			if dur > 30*time.Millisecond {
				t.Fatalf("%s: takeover latency %v exceeded 30ms SLA", tc.name, dur)
			}
		case <-time.After(100 * time.Millisecond):
			t.Fatalf("%s: timed out waiting for takeover signal", tc.name)
		}
		if tc.up != nil {
			fr.send(*tc.up)
		}
		advance(time.Second) // keep Esc single-press separate
	}

	// Double-Esc still terminates cleanly in Coexist mode.
	fr.send(rawInputEvent{kind: rawEscapeDown})
	fr.send(rawInputEvent{kind: rawEscapeUp})
	s1 := waitForSignals(t, sigCh, 1)[0]
	advance(200 * time.Millisecond)
	fr.send(rawInputEvent{kind: rawEscapeDown})
	fr.send(rawInputEvent{kind: rawEscapeUp})
	s2 := waitForSignals(t, sigCh, 1)[0]
	if s1.Reason != domain.RevokeEscPause || s2.Reason != domain.RevokeEscTerminate {
		t.Fatalf("unexpected double-Esc reasons in Coexist mode: %v, %v", s1.Reason, s2.Reason)
	}

	// Approval window still excludes clicks strictly inside bounds, while outside clicks abort.
	w.SetApprovalInProgress(5 * time.Second)
	w.SetApprovalWindowRect(domain.Rect{X: 100, Y: 100, Width: 200, Height: 120})
	if _, fired := w.processRawEvent(rawInputEvent{kind: rawMouseClick, hasPoint: true, point: domain.Point{X: 150, Y: 150}}); fired {
		t.Fatal("click inside approval window must not trigger takeover in Coexist mode")
	}
	if _, fired := w.processRawEvent(rawInputEvent{kind: rawMouseButtonUp}); fired {
		t.Fatal("mouse button up must never trigger takeover")
	}
	if sig, fired := w.processRawEvent(rawInputEvent{kind: rawMouseClick, hasPoint: true, point: domain.Point{X: 500, Y: 500}}); !fired || sig.Reason != domain.RevokeHumanTakeover {
		t.Fatalf("click outside approval window must trigger takeover, got fired=%v sig=%+v", fired, sig)
	}
}

func TestV078MouseButtonHeldTrackingTTLExpiryAndReset(t *testing.T) {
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

	w := newWithRunner(&fakeRunner{}, Options{
		NowFn:             clock,
		ExpectedSourceTag: 0xABCD,
	})
	w.SetMouseMode(MouseModeCoexist)

	if w.IsMouseButtonHeld() {
		t.Fatal("expected IsMouseButtonHeld()==false initially")
	}

	// Synthetic automation click MUST NOT mark physical mouse button held.
	w.SetAutomationActive(true)
	_, _ = w.processRawEvent(rawInputEvent{kind: rawMouseClick, sourceTag: 0xABCD})
	if w.IsMouseButtonHeld() {
		t.Fatal("synthetic automation click must not mark physical mouse button held")
	}
	w.SetAutomationActive(false)

	// Physical button press -> held=true; release -> held=false.
	_, _ = w.processRawEvent(rawInputEvent{kind: rawMouseClick, hasPoint: true, point: domain.Point{X: 10, Y: 10}})
	if !w.IsMouseButtonHeld() {
		t.Fatal("expected IsMouseButtonHeld()==true after physical click down")
	}
	// Pointer move while physical button is held acts as drag and fires takeover even in Coexist.
	if sig, fired := w.processRawEvent(rawInputEvent{kind: rawPointerMove, hasPoint: true, point: domain.Point{X: 40, Y: 40}}); !fired || sig.Reason != domain.RevokeHumanTakeover {
		t.Fatalf("pointer move while physical mouse button held must trigger takeover in Coexist, got fired=%v sig=%+v", fired, sig)
	}
	_, _ = w.processRawEvent(rawInputEvent{kind: rawMouseButtonUp})
	if w.IsMouseButtonHeld() {
		t.Fatal("expected IsMouseButtonHeld()==false after physical button up")
	}

	// Multi-button press/release reference counting.
	_, _ = w.processRawEvent(rawInputEvent{kind: rawMouseClick})
	_, _ = w.processRawEvent(rawInputEvent{kind: rawMouseClick})
	_, _ = w.processRawEvent(rawInputEvent{kind: rawMouseButtonUp})
	if !w.IsMouseButtonHeld() {
		t.Fatal("expected IsMouseButtonHeld()==true while second button remains pressed")
	}
	_, _ = w.processRawEvent(rawInputEvent{kind: rawMouseButtonUp})
	if w.IsMouseButtonHeld() {
		t.Fatal("expected IsMouseButtonHeld()==false after all buttons released")
	}

	// Swallowed mouse-up MUST auto-expire after 3s TTL.
	w.SetMouseButtonHeldForTest(true)
	if !w.IsMouseButtonHeld() {
		t.Fatal("SetMouseButtonHeldForTest(true) did not set held state")
	}
	advance(2900 * time.Millisecond)
	if !w.IsMouseButtonHeld() {
		t.Fatal("mouse button held state expired before 3s TTL")
	}
	advance(200 * time.Millisecond)
	if w.IsMouseButtonHeld() {
		t.Fatal("swallowed mouse-up must auto-expire after 3s TTL")
	}

	// ResetDeadZoneOnEpochChange clears held state immediately.
	w.SetMouseButtonHeldForTest(true)
	w.ResetDeadZoneOnEpochChange()
	if w.IsMouseButtonHeld() {
		t.Fatal("ResetDeadZoneOnEpochChange must clear mouseButtonHeld")
	}

	// Stopping Watcher clears held state immediately.
	fr := &fakeRunner{}
	w2 := newWithRunner(fr, Options{HeartbeatInterval: 20 * time.Millisecond, HeartbeatTimeout: 500 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	if err := w2.Start(ctx, func(ports.TakeoverSignal) {}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	w2.SetMouseButtonHeldForTest(true)
	cancel()
	w2.Wait()
	if w2.IsMouseButtonHeld() {
		t.Fatal("watcher stop must clear mouseButtonHeld")
	}
}
