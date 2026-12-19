package ui

import (
	"math"
	"slices"
	"sync"
	"time"

	mygoadapter "github.com/web-casa/divemakeup/internal/adapters/mygo"
	"github.com/web-casa/divemakeup/internal/media"
)

// EarconSampleRate is the fixed sample rate for pre-synthesized read-only UI earcons.
const EarconSampleRate = 48000

const earconMaxPeak = 0.18

// EarconKind identifies a short subtle musical UI feedback cue.
type EarconKind int

const (
	EarconListening EarconKind = iota
	EarconDone
	EarconStop
)

type earconSeg struct {
	freqHz  float64
	overHz  float64
	overMix float64
	dur     time.Duration
	amp     float64
	decayHz float64
}

var (
	earconInitOnce     sync.Once
	earconListeningBuf []float32
	earconDoneBuf      []float32
	earconStopBuf      []float32
)

func synthEarcon(segs []earconSeg) []float32 {
	counts := make([]int, len(segs))
	total := 0
	for i, seg := range segs {
		n := int(int64(EarconSampleRate) * int64(seg.dur) / int64(time.Second))
		if n < 2 {
			n = 2
		}
		counts[i] = n
		total += n
	}

	out := make([]float32, total)
	offset := 0
	var peak float64
	for i, seg := range segs {
		n := counts[i]
		for k := 0; k < n; k++ {
			t := float64(k) / float64(EarconSampleRate)
			// Smooth Hann window envelope guarantees exact 0 endpoints and zero click transients.
			hann := 0.5 * (1.0 - math.Cos(2.0*math.Pi*float64(k)/float64(n-1)))
			env := hann * math.Exp(-seg.decayHz*t)
			tone := (1.0-seg.overMix)*math.Sin(2.0*math.Pi*seg.freqHz*t) +
				seg.overMix*math.Sin(2.0*math.Pi*seg.overHz*t)
			v := seg.amp * env * tone
			if av := math.Abs(v); av > peak {
				peak = av
			}
			out[offset+k] = float32(v)
		}
		offset += n
	}
	if peak > earconMaxPeak {
		scale := earconMaxPeak / peak
		for i := range out {
			out[i] = float32(float64(out[i]) * scale)
		}
	}
	// Guarantee exact zero endpoints against float rounding.
	if len(out) > 0 {
		out[0] = 0
		out[len(out)-1] = 0
	}
	return out
}

func initEarcons() {
	earconInitOnce.Do(func() {
		// Soft rising two-note crystal tap (523Hz -> 659Hz, ~85ms).
		earconListeningBuf = synthEarcon([]earconSeg{
			{freqHz: 523.25, overHz: 1046.50, overMix: 0.14, dur: 40 * time.Millisecond, amp: 0.16, decayHz: 14.0},
			{freqHz: 659.25, overHz: 1318.51, overMix: 0.18, dur: 45 * time.Millisecond, amp: 0.18, decayHz: 12.0},
		})
		// Warm resolving harmonic chime (587Hz -> 880Hz, ~120ms).
		earconDoneBuf = synthEarcon([]earconSeg{
			{freqHz: 587.33, overHz: 1174.66, overMix: 0.16, dur: 55 * time.Millisecond, amp: 0.16, decayHz: 11.0},
			{freqHz: 880.00, overHz: 1760.00, overMix: 0.22, dur: 65 * time.Millisecond, amp: 0.18, decayHz: 10.0},
		})
		// Crisp gentle descending dampened tone (440Hz -> 311Hz, ~90ms).
		earconStopBuf = synthEarcon([]earconSeg{
			{freqHz: 440.00, overHz: 880.00, overMix: 0.10, dur: 42 * time.Millisecond, amp: 0.16, decayHz: 16.0},
			{freqHz: 311.13, overHz: 622.25, overMix: 0.08, dur: 48 * time.Millisecond, amp: 0.15, decayHz: 18.0},
		})
	})
}

func earconReadOnlySlice(kind EarconKind) ([]float32, bool) {
	initEarcons()
	switch kind {
	case EarconListening:
		return earconListeningBuf, true
	case EarconDone:
		return earconDoneBuf, true
	case EarconStop:
		return earconStopBuf, true
	default:
		return nil, false
	}
}

// EarconSamples returns a defensive copy of the pre-synthesized earcon waveform and its sample rate.
func EarconSamples(kind EarconKind) ([]float32, int, bool) {
	buf, ok := earconReadOnlySlice(kind)
	if !ok {
		return nil, 0, false
	}
	return slices.Clone(buf), EarconSampleRate, true
}

// PlayEarcon plays a pre-synthesized immutable earcon through player's echo-safe cue path.
// It is a zero-cost no-op returning nil when !enabled or player == nil.
func PlayEarcon(player *mygoadapter.StreamingPlayer, kind EarconKind, enabled bool) error {
	if !enabled || player == nil {
		return nil
	}
	buf, ok := earconReadOnlySlice(kind)
	if !ok {
		return media.ErrInvalidAudioConfig
	}
	return player.PlayCueFloat32(buf, EarconSampleRate)
}
