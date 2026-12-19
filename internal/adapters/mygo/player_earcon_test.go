package mygoadapter

import (
	"math"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/media"
)

func TestStreamingPlayerPlayCueFloat32EchoSafety(t *testing.T) {
	p, err := NewStreamingPlayer(media.DefaultPlaybackSampleRate, 1, time.Second, 1)
	if err != nil {
		t.Fatalf("NewStreamingPlayer: %v", err)
	}
	defer p.Close()

	// Reject empty/invalid/out-of-range inputs cleanly before touching clock or reference.
	if err := p.PlayCueFloat32(nil, 48000); err != media.ErrInvalidAudioConfig {
		t.Fatalf("expected ErrInvalidAudioConfig for empty samples, got %v", err)
	}
	if err := p.PlayCueFloat32([]float32{0.1, 0.0}, 0); err != media.ErrInvalidAudioConfig {
		t.Fatalf("expected ErrInvalidAudioConfig for zero sampleRate, got %v", err)
	}
	for _, badRate := range []int{-48000, 7999, 192001} {
		if err := p.PlayCueFloat32([]float32{0.1, 0.0}, badRate); err != media.ErrInvalidAudioConfig {
			t.Fatalf("expected ErrInvalidAudioConfig for out-of-range sampleRate %d, got %v", badRate, err)
		}
	}
	if err := p.PlayCueFloat32(make([]float32, 8000*5+1), 8000); err != media.ErrInvalidAudioConfig {
		t.Fatalf("expected ErrInvalidAudioConfig for samples exceeding 5s cap, got %v", err)
	}

	// Build an immutable 80ms 523Hz mono float32 cue at 48 kHz with zero endpoints.
	const rate = 48000
	n := rate * 80 / 1000
	cue := make([]float32, n)
	for i := 0; i < n; i++ {
		hann := 0.5 * (1 - math.Cos(2*math.Pi*float64(i)/float64(n-1)))
		cue[i] = float32(0.15 * hann * math.Sin(2*math.Pi*523.25*float64(i)/float64(rate)))
	}
	origCopy := append([]float32(nil), cue...)

	if p.Clock().IsEchoSuppressed() {
		t.Fatalf("expected clock not echo-suppressed before PlayCueFloat32")
	}
	if err := p.PlayCueFloat32(cue, rate); err != nil {
		t.Fatalf("PlayCueFloat32: %v", err)
	}

	// Verify PlaybackClock echo-suppression window was extended.
	snap := p.Clock().Snapshot()
	if !snap.EchoSuppressed {
		t.Fatalf("expected EchoSuppressed==true immediately after PlayCueFloat32")
	}
	if !snap.Audible {
		t.Fatalf("expected Audible==true immediately after PlayCueFloat32")
	}
	if snap.TailSuppressionUntil.IsZero() {
		t.Fatalf("expected non-zero TailSuppressionUntil after PlayCueFloat32")
	}

	// Verify PlaybackReference received non-zero cue samples.
	refSnap, discont := p.PlaybackReference().SnapshotInto(nil, 4096)
	if discont {
		t.Fatalf("unexpected PlaybackReference discontinuity after PlayCueFloat32")
	}
	if len(refSnap) == 0 {
		t.Fatalf("expected non-empty PlaybackReference after PlayCueFloat32")
	}
	var maxAbs float32
	for _, s := range refSnap {
		if a := float32(math.Abs(float64(s))); a > maxAbs {
			maxAbs = a
		}
	}
	if maxAbs <= 0.01 {
		t.Fatalf("expected audible non-zero energy in PlaybackReference, got maxAbs=%f", maxAbs)
	}

	// Verify caller's immutable buffer was never mutated.
	for i := range cue {
		if cue[i] != origCopy[i] {
			t.Fatalf("PlayCueFloat32 mutated caller sample at index %d", i)
		}
	}

	// Verify closed player fails closed with ErrDecoderClosed.
	if err := p.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := p.PlayCueFloat32(cue, rate); err != media.ErrDecoderClosed {
		t.Fatalf("expected ErrDecoderClosed after Close, got %v", err)
	}
}

func TestStreamingPlayerPlayCueFloat32ConcurrentCloseRace(t *testing.T) {
	cue := make([]float32, 480)
	for i := range cue {
		cue[i] = 0.05
	}
	for iter := 0; iter < 20; iter++ {
		p, err := NewStreamingPlayer(media.DefaultPlaybackSampleRate, 1, time.Second, 1)
		if err != nil {
			t.Fatalf("NewStreamingPlayer: %v", err)
		}
		var wg sync.WaitGroup
		for g := 0; g < 4; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < 20; i++ {
					err := p.PlayCueFloat32(cue, 48000)
					if err != nil && err != media.ErrDecoderClosed {
						t.Errorf("unexpected PlayCueFloat32 error during concurrent Close: %v", err)
						return
					}
				}
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = p.Close()
		}()
		wg.Wait()
	}
}
