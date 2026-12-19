package ui

import (
	"image"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"

	mygoadapter "github.com/web-casa/divemakeup/internal/adapters/mygo"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
	"github.com/web-casa/divemakeup/internal/media"
)

func imageDiffPixels(a, b *image.RGBA) int {
	if a == nil || b == nil {
		return -1
	}
	ab := a.Bounds()
	bb := b.Bounds()
	if ab != bb {
		return -1
	}
	diff := 0
	for i := 0; i < len(a.Pix); i += 4 {
		if a.Pix[i] != b.Pix[i] || a.Pix[i+1] != b.Pix[i+1] || a.Pix[i+2] != b.Pix[i+2] || a.Pix[i+3] != b.Pix[i+3] {
			diff++
		}
	}
	return diff
}

func imageNonTransparentCount(img *image.RGBA) int {
	if img == nil {
		return 0
	}
	n := 0
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] > 0 {
			n++
		}
	}
	return n
}

func TestAtomicRMSMeterClampingAndNormalization(t *testing.T) {
	m := NewAtomicRMSMeter()

	cases := []struct {
		name string
		in   float64
		want float32
	}{
		{"nan", math.NaN(), 0},
		{"pos_inf", math.Inf(1), 0},
		{"neg_inf", math.Inf(-1), 0},
		{"negative", -0.5, 0},
		{"zero", 0, 0},
		{"huge", 4.0, 1},
	}
	for _, tc := range cases {
		m.Reset(1)
		got, notify := m.Observe(1, tc.in)
		if !notify {
			t.Fatalf("%s: expected first observation after Reset to notify", tc.name)
		}
		if got != tc.want {
			t.Fatalf("%s: got %v, want %v", tc.name, got, tc.want)
		}
		if lvl := m.LevelForEpoch(1); lvl != tc.want {
			t.Fatalf("%s: LevelForEpoch got %v, want %v", tc.name, lvl, tc.want)
		}
	}

	// Normal speech range 0.02..0.25 produces lively 0.25..0.90 bars.
	m.Reset(2)
	low, _ := m.Observe(2, 0.02)
	high, _ := m.Observe(2, 0.25)
	if low < 0.20 || low > 0.35 {
		t.Fatalf("expected lively low speech level around 0.25, got %v", low)
	}
	if high < 0.80 || high > 0.95 {
		t.Fatalf("expected lively high speech level around 0.90, got %v", high)
	}
	if high <= low {
		t.Fatalf("expected high (%v) > low (%v)", high, low)
	}
}

func TestAtomicRMSMeterRateCoalescing(t *testing.T) {
	m := NewAtomicRMSMeter()
	m.Reset(7)

	notified := 0
	for i := 0; i < 20; i++ {
		if _, ok := m.Observe(7, 0.1); ok {
			notified++
		}
	}
	if notified != 1 {
		t.Fatalf("expected tight burst to coalesce to 1 notify (<=30Hz), got %d", notified)
	}

	// After >33.4ms, the next observation should notify once more.
	time.Sleep(40 * time.Millisecond)
	if _, ok := m.Observe(7, 0.15); !ok {
		t.Fatalf("expected notification after 40ms interval")
	}
	if _, ok := m.Observe(7, 0.20); ok {
		t.Fatalf("expected immediate follow-up observation to be coalesced")
	}
}

func TestAtomicRMSMeterStaleEpochDiscardAndPostCoalesced(t *testing.T) {
	m := NewAtomicRMSMeter()
	m.Reset(10)
	_, _ = m.Observe(10, 0.2)

	if ep, lvl := m.Snapshot(); ep != 10 || lvl <= 0 {
		t.Fatalf("unexpected Snapshot: ep=%d lvl=%v", ep, lvl)
	}
	if lvl := m.LevelForEpoch(11); lvl != 0 {
		t.Fatalf("expected 0 for mismatched activeEpoch 11, got %v", lvl)
	}

	// Simulate queued UI callback from epoch 10 running after stop (curEpoch == 0).
	sig := mygoui.NewSignal[float32](0.5)
	var curEpoch atomic.Uint64
	curEpoch.Store(10)
	var queued []func()
	postFn := func(fn func()) { queued = append(queued, fn) }

	m.PostCoalesced(postFn, 10, curEpoch.Load, sig)
	if len(queued) != 1 {
		t.Fatalf("expected 1 queued callback, got %d", len(queued))
	}

	// Stop before the queued callback executes.
	m.Reset(0)
	curEpoch.Store(0)
	queued[0]()
	if got := sig.Get(); got != 0 {
		t.Fatalf("expected stopped PostCoalesced to reset signal to 0, got %v", got)
	}

	// Simulate epoch advance (10 -> 11) where epoch 11 already updated sig to 0.72.
	m.Reset(11)
	_, _ = m.Observe(11, 0.16)
	expected11 := m.LevelForEpoch(11)
	sig.Set(expected11)
	curEpoch.Store(11)

	queued = nil
	m.PostCoalesced(postFn, 10, curEpoch.Load, sig)
	queued[0]()
	if got := sig.Get(); got != expected11 {
		t.Fatalf("expected stale epoch 10 callback to be discarded without flickering epoch 11 (%v), got %v", expected11, got)
	}

	// Matching epoch updates normally.
	queued = nil
	m.PostCoalesced(postFn, 11, curEpoch.Load, sig)
	queued[0]()
	if got := sig.Get(); got != expected11 {
		t.Fatalf("expected matching epoch callback to apply %v, got %v", expected11, got)
	}
}

func TestAtomicRMSMeterConcurrentRaceSafety(t *testing.T) {
	m := NewAtomicRMSMeter()
	var wg sync.WaitGroup
	var notifyCount atomic.Int64

	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				ep := uint64((i/50)%4 + 1)
				if i%100 == 0 && id%4 == 0 {
					m.Reset(ep)
				}
				if _, ok := m.Observe(ep, float64(i%30)*0.01); ok {
					notifyCount.Add(1)
				}
				_, lvl := m.Snapshot()
				if math.IsNaN(float64(lvl)) || math.IsInf(float64(lvl), 0) || lvl < 0 || lvl > 1 {
					t.Errorf("invalid level from Snapshot: %v", lvl)
				}
				_ = m.LevelForEpoch(ep)
			}
		}(g)
	}
	wg.Wait()
	if notifyCount.Load() == 0 {
		t.Fatalf("expected at least one notification across concurrent observers")
	}
}

func TestMyGoMicAdapterRMSSideTapAndFlushOutsideMutex(t *testing.T) {
	adapter := newMyGoMicAdapter(nil)
	var calledUnderLock atomic.Bool
	var notifiedEpochs []uint64
	var notifyMu sync.Mutex
	adapter.onRMSNotify = func(ep uint64) {
		// Prove a.mu is NOT held when onRMSNotify fires (if it were held, TryLock fails).
		if !adapter.mu.TryLock() {
			calledUnderLock.Store(true)
			return
		}
		adapter.mu.Unlock()
		notifyMu.Lock()
		notifiedEpochs = append(notifiedEpochs, ep)
		notifyMu.Unlock()
	}

	// Simulate active session & normal appendFrameLocked path.
	adapter.mu.Lock()
	adapter.curSessionID = "sess-1"
	notify, fn, ep := adapter.appendFrameLocked(nil, mygoadapter.MicFrame{Epoch: 3, RMS: 0.16, PCM16: []byte{1, 2}})
	adapter.mu.Unlock()
	if notify && fn != nil {
		fn(ep)
	}
	if calledUnderLock.Load() {
		t.Fatalf("onRMSNotify must never be called while holding adapter mutex")
	}
	if lvl := adapter.RMSMeter().LevelForEpoch(3); lvl <= 0 {
		t.Fatalf("expected non-zero RMS after appendFrameLocked, got %v", lvl)
	}

	// Simulate Hands-Free streamSink path (resets rate coalescing via epoch switch first).
	sink := make(chan tutor.AudioFrame, 4)
	adapter.mu.Lock()
	adapter.curSessionID = "sess-hf"
	adapter.streamSink = sink
	adapter.ensureRMSMeterLocked().Reset(4)
	notify, fn, ep = adapter.appendFrameLocked(nil, mygoadapter.MicFrame{Epoch: 4, RMS: 0.20, PCM16: []byte{3, 4}})
	adapter.mu.Unlock()
	if notify && fn != nil {
		fn(ep)
	}
	select {
	case fr := <-sink:
		if fr.Epoch != 4 || fr.SessionID != "sess-hf" {
			t.Fatalf("unexpected forwarded stream frame: %+v", fr)
		}
	default:
		t.Fatalf("expected Hands-Free frame forwarded to streamSink")
	}
	if lvl := adapter.RMSMeter().LevelForEpoch(4); lvl <= 0 {
		t.Fatalf("expected non-zero RMS on Hands-Free streamSink path, got %v", lvl)
	}
	adapter.Abort()
	if calledUnderLock.Load() {
		t.Fatalf("Abort invoked onRMSNotify under mutex")
	}
	if epSnap, lvl := adapter.RMSMeter().Snapshot(); epSnap != 0 || lvl != 0 {
		t.Fatalf("expected Abort to reset RMS meter to (0, 0), got (%d, %v)", epSnap, lvl)
	}

	// Ensure StopAndCommit and Close also reset cleanly and notify outside lock.
	adapter.mu.Lock()
	adapter.curSessionID = "sess-2"
	adapter.ensureRMSMeterLocked().Observe(5, 0.25)
	adapter.mu.Unlock()
	if _, err := adapter.StopAndCommit(); err != nil {
		t.Fatalf("StopAndCommit: %v", err)
	}
	if epSnap, lvl := adapter.RMSMeter().Snapshot(); epSnap != 0 || lvl != 0 {
		t.Fatalf("expected StopAndCommit to reset RMS meter to (0, 0), got (%d, %v)", epSnap, lvl)
	}
	if err := adapter.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if calledUnderLock.Load() {
		t.Fatalf("Close invoked onRMSNotify under mutex")
	}
	notifyMu.Lock()
	gotLen := len(notifiedEpochs)
	notifyMu.Unlock()
	if gotLen < 4 {
		t.Fatalf("expected >= 4 RMS notifications (ptt, hf, abort, stop/close), got %d", gotLen)
	}
}

func TestRenderGlacierOrbAllNineStates(t *testing.T) {
	allStates := []OrbState{
		OrbIdle,
		OrbListening,
		OrbPaused,
		OrbExec,
		OrbSafetyStop,
		OrbStopped,
		OrbThinking,
		OrbSpeaking,
		OrbDone,
	}

	mygoui.TakeTurn(t)
	stateSig := mygoui.NewSignal(OrbIdle)
	reduceSig := mygoui.NewSignal(true)
	tt := mygoui.NewTester(func() {
		RenderGlacierOrb(40, stateSig.Get, reduceSig.Get)
	}, 48, 48)
	defer tt.Close()

	rendered := make(map[OrbState]*image.RGBA, len(allStates))
	for _, st := range allStates {
		stateSig.Set(st)
		tt.Frame()
		img := tt.Image()
		if imageNonTransparentCount(img) < 100 {
			t.Fatalf("OrbState %d rendered too few pixels", st)
		}
		// Copy buffer because tt.Image() may reuse backing memory across frames.
		cp := image.NewRGBA(img.Bounds())
		copy(cp.Pix, img.Pix)
		rendered[st] = cp
	}

	// Verify the 3 new states are visually distinct from OrbIdle and each other.
	for _, pair := range [][2]OrbState{
		{OrbThinking, OrbIdle},
		{OrbSpeaking, OrbIdle},
		{OrbDone, OrbIdle},
		{OrbThinking, OrbSpeaking},
		{OrbThinking, OrbDone},
		{OrbSpeaking, OrbDone},
	} {
		if diff := imageDiffPixels(rendered[pair[0]], rendered[pair[1]]); diff < 20 {
			t.Fatalf("expected OrbState %d and %d to render distinctly, diff=%d", pair[0], pair[1], diff)
		}
	}

	// Also exercise animated paths (reduceMotion=false) for the new animated states.
	reduceSig.Set(false)
	for _, st := range []OrbState{OrbThinking, OrbSpeaking, OrbDone} {
		stateSig.Set(st)
		tt.Frame()
		if imageNonTransparentCount(tt.Image()) < 100 {
			t.Fatalf("animated OrbState %d rendered too few pixels", st)
		}
	}
}

func TestRenderVoiceWaveWithRMSStatesAndReduceMotion(t *testing.T) {
	mygoui.TakeTurn(t)
	activeSig := mygoui.NewSignal(true)
	rmsSig := mygoui.NewSignal[float32](0)
	reduceSig := mygoui.NewSignal(true)

	tt := mygoui.NewTester(func() {
		applyGlacierTheme(mygoui.Current(), ThemeLight, true)
		RenderVoiceWaveWithRMS(activeSig.Get, rmsSig.Get, reduceSig.Get)
	}, 32, 24)
	defer tt.Close()

	// rms=0 shows living low baseline.
	tt.Frame()
	imgZero := image.NewRGBA(tt.Image().Bounds())
	copy(imgZero.Pix, tt.Image().Pix)
	nzZero := imageNonTransparentCount(imgZero)
	if nzZero == 0 {
		t.Fatalf("expected low baseline bars visible when active with rms=0")
	}

	// rms=0.6 grows the bars noticeably even with reduceMotion=true.
	rmsSig.Set(0.6)
	tt.Frame()
	imgLoud := image.NewRGBA(tt.Image().Bounds())
	copy(imgLoud.Pix, tt.Image().Pix)
	nzLoud := imageNonTransparentCount(imgLoud)
	if nzLoud <= nzZero {
		t.Fatalf("expected louder rms=0.6 (%d px) to render taller bars than rms=0 (%d px)", nzLoud, nzZero)
	}

	// Inactive clears the wave.
	activeSig.Set(false)
	tt.Frame()
	if nz := imageNonTransparentCount(tt.Image()); nz != 0 {
		t.Fatalf("expected 0 pixels when inactive, got %d", nz)
	}

	// Legacy RenderVoiceWave remains backward-compatible.
	activeSig.Set(true)
	legacy := mygoui.NewTester(func() {
		applyGlacierTheme(mygoui.Current(), ThemeLight, true)
		RenderVoiceWave(activeSig.Get, reduceSig.Get)
	}, 32, 24)
	defer legacy.Close()
	legacy.Frame()
	if nz := imageNonTransparentCount(legacy.Image()); nz == 0 {
		t.Fatalf("expected legacy RenderVoiceWave to render visible bars")
	}
}

func TestEarconSynthesisAndDisabledNoOp(t *testing.T) {
	for _, kind := range []EarconKind{EarconListening, EarconDone, EarconStop} {
		samples, rate, ok := EarconSamples(kind)
		if !ok {
			t.Fatalf("EarconSamples(%d) returned ok=false", kind)
		}
		if rate != EarconSampleRate {
			t.Fatalf("EarconSamples(%d) rate=%d, want %d", kind, rate, EarconSampleRate)
		}
		if len(samples) == 0 {
			t.Fatalf("EarconSamples(%d) returned empty buffer", kind)
		}
		var maxAbs float64
		for i, s := range samples {
			f := float64(s)
			if math.IsNaN(f) || math.IsInf(f, 0) {
				t.Fatalf("EarconSamples(%d) non-finite sample at %d", kind, i)
			}
			if a := math.Abs(f); a > maxAbs {
				maxAbs = a
			}
		}
		if maxAbs == 0 || maxAbs > 0.25 {
			t.Fatalf("EarconSamples(%d) peak amplitude %v out of expected (0, 0.25]", kind, maxAbs)
		}
		if math.Abs(float64(samples[0])) > 0.005 || math.Abs(float64(samples[len(samples)-1])) > 0.005 {
			t.Fatalf("EarconSamples(%d) endpoints not faded near zero: start=%v end=%v", kind, samples[0], samples[len(samples)-1])
		}
		// Ensure EarconSamples returns a defensive copy that does not mutate internal buffer.
		samples[0] = 0.99
		again, _, _ := EarconSamples(kind)
		if again[0] != 0 {
			t.Fatalf("EarconSamples(%d) leaked mutable internal buffer", kind)
		}
	}

	// Unknown earcon fails closed.
	if _, _, ok := EarconSamples(EarconKind(99)); ok {
		t.Fatalf("expected unknown EarconKind to return ok=false")
	}

	// Disabled or nil player is strictly a no-op.
	if err := PlayEarcon(nil, EarconListening, true); err != nil {
		t.Fatalf("expected nil error for nil player, got %v", err)
	}
	p, err := mygoadapter.NewStreamingPlayer(media.DefaultPlaybackSampleRate, 1, time.Second, 1)
	if err != nil {
		t.Fatalf("NewStreamingPlayer: %v", err)
	}
	defer p.Close()
	if err := PlayEarcon(p, EarconDone, false); err != nil {
		t.Fatalf("expected nil error when disabled, got %v", err)
	}
	if p.Clock().IsEchoSuppressed() {
		t.Fatalf("expected disabled PlayEarcon not to touch PlaybackClock")
	}
	if err := PlayEarcon(p, EarconListening, true); err != nil {
		t.Fatalf("PlayEarcon enabled failed: %v", err)
	}
	if !p.Clock().IsEchoSuppressed() {
		t.Fatalf("expected enabled PlayEarcon to update PlaybackClock echo suppression")
	}
}
