package media

import (
	"math"
	"time"
)

// ChimeKind identifies short original procedurally synthesized UI audio cues.
// Pure Go math synthesis guarantees 100% Apache-2.0 Clean-Room provenance with zero bundled assets.
type ChimeKind string

const (
	ChimeListeningStart ChimeKind = "listening_start"
	ChimeListeningStop  ChimeKind = "listening_stop"
	ChimeSafetyPause    ChimeKind = "safety_pause"
)

// SynthesizeChimeFloat32 generates a smooth, click-free mono float32 waveform in [-0.22, 0.22]
// and returns both samples and exact duration.
func SynthesizeChimeFloat32(kind ChimeKind, sampleRate int) ([]float32, time.Duration, error) {
	if sampleRate < 8000 || sampleRate > 192000 {
		return nil, 0, ErrInvalidAudioConfig
	}

	type toneSeg struct {
		freqHz  float64
		overHz  float64
		dur     time.Duration
		amp     float64
		decayHz float64
	}
	var segs []toneSeg
	switch kind {
	case ChimeListeningStart:
		// Crisp ascending major-third pair (A5 -> C#6), ~140ms total.
		segs = []toneSeg{
			{freqHz: 880.0, overHz: 1760.0, dur: 65 * time.Millisecond, amp: 0.16, decayHz: 18.0},
			{freqHz: 1108.73, overHz: 2217.46, dur: 75 * time.Millisecond, amp: 0.18, decayHz: 16.0},
		}
	case ChimeListeningStop:
		// Gentle descending fifth-to-root resolution (G5 -> C5), ~120ms total.
		segs = []toneSeg{
			{freqHz: 783.99, overHz: 1567.98, dur: 55 * time.Millisecond, amp: 0.14, decayHz: 20.0},
			{freqHz: 523.25, overHz: 1046.50, dur: 65 * time.Millisecond, amp: 0.15, decayHz: 18.0},
		}
	case ChimeSafetyPause:
		// Distinct muted low-mid double pulse (E4 -> C4), ~160ms total.
		segs = []toneSeg{
			{freqHz: 329.63, overHz: 659.26, dur: 75 * time.Millisecond, amp: 0.18, decayHz: 14.0},
			{freqHz: 261.63, overHz: 523.25, dur: 85 * time.Millisecond, amp: 0.16, decayHz: 14.0},
		}
	default:
		return nil, 0, ErrInvalidAudioConfig
	}

	var totalFrames int
	segFrames := make([]int, len(segs))
	for i, seg := range segs {
		n := int(int64(sampleRate) * int64(seg.dur) / int64(time.Second))
		if n < 1 {
			n = 1
		}
		segFrames[i] = n
		totalFrames += n
	}

	out := make([]float32, totalFrames)
	offset := 0
	for i, seg := range segs {
		n := segFrames[i]
		// Smooth 5ms attack & release fade to guarantee zero DC clicks.
		fade := max(1, min(n/4, sampleRate/200))
		for k := 0; k < n; k++ {
			t := float64(k) / float64(sampleRate)
			env := math.Exp(-seg.decayHz * t)
			if k < fade {
				env *= 0.5 * (1 - math.Cos(math.Pi*float64(k)/float64(fade)))
			}
			if rem := n - 1 - k; rem < fade {
				env *= 0.5 * (1 - math.Cos(math.Pi*float64(rem)/float64(fade)))
			}
			sample := seg.amp * env * (0.82*math.Sin(2*math.Pi*seg.freqHz*t) + 0.18*math.Sin(2*math.Pi*seg.overHz*t))
			out[offset+k] = float32(sample)
		}
		offset += n
	}
	dur := time.Duration(int64(totalFrames) * int64(time.Second) / int64(sampleRate))
	return out, dur, nil
}

// SynthesizeChimePCM16 generates the same original chime directly as signed 16-bit little-endian PCM.
func SynthesizeChimePCM16(kind ChimeKind, sampleRate int) ([]byte, time.Duration, error) {
	f32, dur, err := SynthesizeChimeFloat32(kind, sampleRate)
	if err != nil {
		return nil, 0, err
	}
	pcm := make([]byte, len(f32)*2)
	Float32ToPCM16LE(pcm, f32)
	return pcm, dur, nil
}
