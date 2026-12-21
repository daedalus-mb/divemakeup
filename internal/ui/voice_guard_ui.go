package ui

import (
	"encoding/binary"
	"math"
	"sync/atomic"
	"time"

	"github.com/web-casa/divemakeup/internal/engine/tutor"
)

// duckingAudioSink wraps a tutor.AudioSink to apply lock-free atomic gain scaling
// (e.g. 0.15 during speech onset adjudication, 1.0 restored) without coupling
// internal/adapters/mygo to TutorEngine's voice guard.
type duckingAudioSink struct {
	inner tutor.AudioSink
	bits  atomic.Uint32 // math.Float32bits(gain)
}

func newDuckingAudioSink(inner tutor.AudioSink) *duckingAudioSink {
	if inner == nil {
		return nil
	}
	d := &duckingAudioSink{inner: inner}
	d.bits.Store(math.Float32bits(1.0))
	return d
}

// SetGain clamps and stores the playback multiplier atomically.
func (d *duckingAudioSink) SetGain(gain float32) {
	if d == nil {
		return
	}
	if math.IsNaN(float64(gain)) || math.IsInf(float64(gain), 0) {
		gain = 1.0
	}
	if gain < 0 {
		gain = 0
	}
	if gain > 1.0 {
		gain = 1.0
	}
	d.bits.Store(math.Float32bits(gain))
}

// Gain returns the currently active playback multiplier in [0, 1].
func (d *duckingAudioSink) Gain() float32 {
	if d == nil {
		return 1.0
	}
	return math.Float32frombits(d.bits.Load())
}

func (d *duckingAudioSink) BeginTurn(epoch uint64) error {
	if d == nil || d.inner == nil {
		return nil
	}
	return d.inner.BeginTurn(epoch)
}

func (d *duckingAudioSink) PushPCM16(epoch uint64, pcm16 []byte) error {
	if d == nil || d.inner == nil {
		return nil
	}
	g := d.Gain()
	if g >= 0.999 || len(pcm16) < 2 {
		return d.inner.PushPCM16(epoch, pcm16)
	}
	return d.inner.PushPCM16(epoch, scalePCM16LE(pcm16, g))
}

func (d *duckingAudioSink) FinishTurn(epoch uint64) {
	if d == nil || d.inner == nil {
		return
	}
	d.inner.FinishTurn(epoch)
}

func (d *duckingAudioSink) Interrupt(newEpoch uint64) error {
	if d == nil || d.inner == nil {
		return nil
	}
	// Restore full gain immediately after an interrupt so the next turn never starts muffled.
	d.SetGain(1.0)
	return d.inner.Interrupt(newEpoch)
}

func (d *duckingAudioSink) PlayedDuration() time.Duration {
	if d == nil || d.inner == nil {
		return 0
	}
	return d.inner.PlayedDuration()
}

func scalePCM16LE(pcm16 []byte, gain float32) []byte {
	aligned := len(pcm16) &^ 1
	out := make([]byte, aligned)
	for i := 0; i < aligned; i += 2 {
		sample := int16(binary.LittleEndian.Uint16(pcm16[i : i+2]))
		scaled := math.Round(float64(sample) * float64(gain))
		if scaled > math.MaxInt16 {
			scaled = math.MaxInt16
		} else if scaled < math.MinInt16 {
			scaled = math.MinInt16
		}
		binary.LittleEndian.PutUint16(out[i:i+2], uint16(int16(scaled)))
	}
	return out
}
