//go:build linux

package takeover

import (
	"context"
	"encoding/binary"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
)

func encodeEvdevEvent(evType, code uint16, value int32) []byte {
	var b [evdevEventSize]byte
	binary.LittleEndian.PutUint16(b[16:18], evType)
	binary.LittleEndian.PutUint16(b[18:20], code)
	binary.LittleEndian.PutUint32(b[20:24], uint32(value))
	return b[:]
}

func TestParseEvdevEventsAndWatcherSignals(t *testing.T) {
	now := time.Now()
	w := newWithRunner(stubTestRunner{}, Options{
		NowFn: func() time.Time { return now },
	})

	// 1. Esc press -> RevokeEscPause
	ev, ok := parseEvdevEvent(encodeEvdevEvent(evKey, keyEsc, 1))
	if !ok || ev.kind != rawEscapeDown || ev.isRepeat {
		t.Fatalf("expected Esc down, got %+v ok=%v", ev, ok)
	}
	sig, triggered := w.processRawEvent(ev)
	if !triggered || sig.Reason != domain.RevokeEscPause {
		t.Fatalf("expected RevokeEscPause, got %+v triggered=%v", sig, triggered)
	}

	// 2. Esc auto-repeat ignored
	evRep, ok := parseEvdevEvent(encodeEvdevEvent(evKey, keyEsc, 2))
	if !ok || evRep.kind != rawEscapeDown || !evRep.isRepeat {
		t.Fatalf("expected Esc repeat, got %+v ok=%v", evRep, ok)
	}
	if _, triggered := w.processRawEvent(evRep); triggered {
		t.Fatal("Esc repeat must not trigger double-Esc terminate")
	}

	// 3. Esc up + 2nd Esc down -> RevokeEscTerminate
	evUp, ok := parseEvdevEvent(encodeEvdevEvent(evKey, keyEsc, 0))
	if !ok || evUp.kind != rawEscapeUp {
		t.Fatalf("expected Esc up, got %+v ok=%v", evUp, ok)
	}
	_, _ = w.processRawEvent(evUp)

	now = now.Add(200 * time.Millisecond)
	sig2, triggered := w.processRawEvent(ev)
	if !triggered || sig2.Reason != domain.RevokeEscTerminate {
		t.Fatalf("expected RevokeEscTerminate, got %+v triggered=%v", sig2, triggered)
	}

	// 4. Relative mouse move -> RevokeHumanTakeover
	evMove, ok := parseEvdevEvent(encodeEvdevEvent(evRel, relX, 5))
	if !ok || evMove.kind != rawPointerMove {
		t.Fatalf("expected rawPointerMove, got %+v ok=%v", evMove, ok)
	}
	sigMove, triggered := w.processRawEvent(evMove)
	if !triggered || sigMove.Reason != domain.RevokeHumanTakeover {
		t.Fatalf("expected RevokeHumanTakeover, got %+v triggered=%v", sigMove, triggered)
	}

	// 5. Mouse click & wheel -> RevokeHumanTakeover
	evBtn, ok := parseEvdevEvent(encodeEvdevEvent(evKey, btnMouseMin, 1))
	if !ok || evBtn.kind != rawMouseClick {
		t.Fatalf("expected rawMouseClick, got %+v ok=%v", evBtn, ok)
	}
	evWheel, ok := parseEvdevEvent(encodeEvdevEvent(evRel, relWheel, -1))
	if !ok || evWheel.kind != rawMouseWheel {
		t.Fatalf("expected rawMouseWheel, got %+v ok=%v", evWheel, ok)
	}

	// 6. EV_SYN (SYN_REPORT) ignored; SYN_DROPPED detected.
	if _, ok := parseEvdevEvent(encodeEvdevEvent(evSyn, 0, 0)); ok {
		t.Fatal("EV_SYN must be ignored")
	}
	if !isEvdevSynDropped(encodeEvdevEvent(evSyn, synDropped, 0)) {
		t.Fatal("expected SYN_DROPPED detection")
	}
	if isEvdevSynDropped(encodeEvdevEvent(evSyn, 0, 0)) {
		t.Fatal("SYN_REPORT must not trigger SYN_DROPPED")
	}
}

func TestClassifyEvdevCapabilities(t *testing.T) {
	setBit := func(bits []byte, bit int) {
		bits[bit/8] |= 1 << uint(bit%8)
	}

	// Gaming mouse exposing EV_KEY (BTN_LEFT/BTN_RIGHT) + EV_REL (REL_X/REL_Y) must NEVER set hasKeyboard=true.
	var evBits, keyBits, relBits [96]byte
	setBit(evBits[:], int(evKey))
	setBit(evBits[:], int(evRel))
	setBit(keyBits[:], int(btnMouseMin))
	setBit(keyBits[:], int(btnMouseMin)+1)
	setBit(relBits[:], int(relX))
	setBit(relBits[:], int(relY))
	if kb, ptr := classifyEvdevCapabilities(evBits[:8], keyBits[:], relBits[:8], true, true); kb || !ptr {
		t.Fatalf("mouse with EV_KEY+EV_REL got kb=%v ptr=%v, want false, true", kb, ptr)
	}

	// Pure keyboard exposing EV_KEY (KEY_ESC, KEY_A=30) -> kb=true, ptr=false.
	evBits, keyBits, relBits = [96]byte{}, [96]byte{}, [96]byte{}
	setBit(evBits[:], int(evKey))
	setBit(keyBits[:], int(keyEsc))
	setBit(keyBits[:], 30)
	if kb, ptr := classifyEvdevCapabilities(evBits[:8], keyBits[:], relBits[:8], true, false); !kb || ptr {
		t.Fatalf("keyboard got kb=%v ptr=%v, want true, false", kb, ptr)
	}

	// Combo receiver exposing KEY_ESC + REL_X/REL_Y + BTN_LEFT -> kb=true, ptr=true.
	setBit(evBits[:], int(evRel))
	setBit(keyBits[:], int(btnMouseMin))
	setBit(relBits[:], int(relX))
	if kb, ptr := classifyEvdevCapabilities(evBits[:8], keyBits[:], relBits[:8], true, true); !kb || !ptr {
		t.Fatalf("combo device got kb=%v ptr=%v, want true, true", kb, ptr)
	}
}

func TestLinuxEvdevSynDroppedFailsClosed(t *testing.T) {
	var kbPipe, ptrPipe [2]int
	if err := unix.Pipe2(kbPipe[:], unix.O_NONBLOCK|unix.O_CLOEXEC); err != nil {
		t.Fatalf("Pipe2 kb: %v", err)
	}
	if err := unix.Pipe2(ptrPipe[:], unix.O_NONBLOCK|unix.O_CLOEXEC); err != nil {
		_ = unix.Close(kbPipe[0])
		_ = unix.Close(kbPipe[1])
		t.Fatalf("Pipe2 ptr: %v", err)
	}
	defer unix.Close(kbPipe[0])
	defer unix.Close(kbPipe[1])
	defer unix.Close(ptrPipe[0])
	defer unix.Close(ptrPipe[1])

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	var mu sync.Mutex
	var last monitorStatus
	healthyCh := make(chan struct{}, 1)
	r := &linuxRunner{}
	devs := []evdevDevice{
		{fd: kbPipe[0], hasKeyboard: true},
		{fd: ptrPipe[0], hasPointer: true},
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.runEvdevLoop(ctx, devs, func(rawInputEvent) {}, func(st monitorStatus) {
			mu.Lock()
			last = st
			mu.Unlock()
			if st.LoopAlive && st.KeyboardMonitorValid && st.PointerMonitorValid {
				select {
				case healthyCh <- struct{}{}:
				default:
				}
			}
		})
	}()

	select {
	case <-healthyCh:
	case <-ctx.Done():
		t.Fatal("timed out waiting for initial healthy status")
	}

	if _, err := unix.Write(kbPipe[1], encodeEvdevEvent(evSyn, synDropped, 0)); err != nil {
		t.Fatalf("write SYN_DROPPED: %v", err)
	}
	select {
	case err := <-errCh:
		if err == nil || !strings.Contains(err.Error(), "SYN_DROPPED") {
			t.Fatalf("expected SYN_DROPPED error, got %v", err)
		}
	case <-ctx.Done():
		t.Fatal("runEvdevLoop did not exit on SYN_DROPPED")
	}
	mu.Lock()
	defer mu.Unlock()
	if last.LoopAlive || last.KeyboardMonitorValid || last.PointerMonitorValid || !strings.Contains(last.FaultReason, "SYN_DROPPED") {
		t.Fatalf("unexpected final status after SYN_DROPPED: %+v", last)
	}
}

func TestLinuxRunnerFailsClosedWithoutEvdevEvenWithCompositorEnv(t *testing.T) {
	t.Setenv("HYPRLAND_INSTANCE_SIGNATURE", "fake-hypr-sig")
	t.Setenv("NIRI_SOCKET", "/tmp/nonexistent-niri.sock")

	runner := &linuxRunner{devInputDir: t.TempDir()}
	w := newWithRunner(runner, Options{HeartbeatTimeout: 500 * time.Millisecond})

	err := w.Start(context.Background(), func(ports.TakeoverSignal) {})
	if !errors.Is(err, ErrTakeoverUnsupported) {
		t.Fatalf("expected ErrTakeoverUnsupported fail-closed, got %v", err)
	}
	if !strings.Contains(err.Error(), "linux_input_monitoring_required") {
		t.Fatalf("expected linux_input_monitoring_required error, got %v", err)
	}
	if w.Healthy() {
		t.Fatal("watcher must remain unhealthy without evdev keyboard+pointer devices")
	}
}

func TestLinuxEvdevPartialDisconnectTransitionsUnhealthy(t *testing.T) {
	for _, tc := range []struct {
		name        string
		dropKB      bool
		wantKBValid bool
		wantPtrVal  bool
		wantSubstr  string
	}{
		{name: "keyboard_lost_pointer_open", dropKB: true, wantKBValid: false, wantPtrVal: true, wantSubstr: "keyboard monitoring lost"},
		{name: "pointer_lost_keyboard_open", dropKB: false, wantKBValid: true, wantPtrVal: false, wantSubstr: "pointer monitoring lost"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var kbPipe, ptrPipe [2]int
			if err := unix.Pipe2(kbPipe[:], unix.O_NONBLOCK|unix.O_CLOEXEC); err != nil {
				t.Fatalf("Pipe2 kb: %v", err)
			}
			if err := unix.Pipe2(ptrPipe[:], unix.O_NONBLOCK|unix.O_CLOEXEC); err != nil {
				_ = unix.Close(kbPipe[0])
				_ = unix.Close(kbPipe[1])
				t.Fatalf("Pipe2 ptr: %v", err)
			}
			defer unix.Close(kbPipe[0])
			defer unix.Close(ptrPipe[0])
			kbWriteClosed := false
			ptrWriteClosed := false
			defer func() {
				if !kbWriteClosed {
					_ = unix.Close(kbPipe[1])
				}
				if !ptrWriteClosed {
					_ = unix.Close(ptrPipe[1])
				}
			}()

			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()

			var mu sync.Mutex
			var statuses []monitorStatus
			healthyCh := make(chan struct{}, 1)
			report := func(st monitorStatus) {
				mu.Lock()
				statuses = append(statuses, st)
				mu.Unlock()
				if st.LoopAlive && st.KeyboardMonitorValid && st.PointerMonitorValid {
					select {
					case healthyCh <- struct{}{}:
					default:
					}
				}
			}

			r := &linuxRunner{}
			devs := []evdevDevice{
				{fd: kbPipe[0], hasKeyboard: true},
				{fd: ptrPipe[0], hasPointer: true},
			}
			errCh := make(chan error, 1)
			go func() {
				errCh <- r.runEvdevLoop(ctx, devs, func(rawInputEvent) {}, report)
			}()

			select {
			case <-healthyCh:
			case <-ctx.Done():
				t.Fatal("timed out waiting for initial healthy evdev status")
			}

			if tc.dropKB {
				_ = unix.Close(kbPipe[1])
				kbWriteClosed = true
			} else {
				_ = unix.Close(ptrPipe[1])
				ptrWriteClosed = true
			}

			select {
			case err := <-errCh:
				if err == nil || !strings.Contains(err.Error(), tc.wantSubstr) {
					t.Fatalf("expected error containing %q, got %v", tc.wantSubstr, err)
				}
			case <-ctx.Done():
				t.Fatal("runEvdevLoop did not exit after partial device disconnect")
			}

			mu.Lock()
			last := statuses[len(statuses)-1]
			mu.Unlock()
			if last.LoopAlive || last.KeyboardMonitorValid != tc.wantKBValid || last.PointerMonitorValid != tc.wantPtrVal {
				t.Fatalf("unexpected final status %+v (want LoopAlive=false KB=%v Ptr=%v)", last, tc.wantKBValid, tc.wantPtrVal)
			}
		})
	}
}

type stubTestRunner struct{}

func (stubTestRunner) Run(context.Context, func(rawInputEvent), func(monitorStatus)) error {
	return ErrTakeoverUnsupported
}
