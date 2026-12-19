package ui

import (
	"math"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
)

// rmsNotifyIntervalNs enforces <= 30 Hz UI update coalescing (33.333ms minimum interval).
const rmsNotifyIntervalNs = int64(time.Second / 30)

// rmsEpochStart anchors monotonic relative timestamps so rate coalescing is immune to wall-clock jumps.
var rmsEpochStart = time.Now()

func rmsNowNs() int64 {
	// Add 1 so valid timestamps are always >= 1, reserving 0 for "never notified".
	return time.Since(rmsEpochStart).Nanoseconds() + 1
}

func packRMSState(epoch uint32, level float32) uint64 {
	return (uint64(epoch) << 32) | uint64(math.Float32bits(level))
}

func unpackRMSState(v uint64) (epoch uint32, level float32) {
	return uint32(v >> 32), math.Float32frombits(uint32(v))
}

func normalizeRMSLevel(rms float64) float32 {
	if math.IsNaN(rms) || math.IsInf(rms, 0) || rms <= 0 {
		return 0
	}
	// Perceptual boost so typical speech (0.02..0.25 linear RMS) yields lively 0.25..0.90 bars,
	// while silence (0) stays strictly 0.
	scaled := math.Sqrt(rms) * 1.8
	if scaled >= 1 {
		return 1
	}
	return float32(scaled)
}

// AtomicRMSMeter is a lock-free side-tap for microphone RMS levels.
// It packs (epoch uint32, level float32bits uint32) into a single atomic.Uint64 and coalesces
// UI notification signals to at most 30 Hz (~33ms) via CompareAndSwap.
type AtomicRMSMeter struct {
	state        atomic.Uint64
	lastNotifyNs atomic.Int64
}

// NewAtomicRMSMeter constructs a zeroed lock-free RMS meter.
func NewAtomicRMSMeter() *AtomicRMSMeter {
	return &AtomicRMSMeter{}
}

// Reset clears the stored level to 0, records the new epoch so any previously queued async UI
// callback carrying an older epoch is ignored, and resets the coalescing timer so the next
// observation can notify promptly.
func (m *AtomicRMSMeter) Reset(epoch uint64) {
	if m == nil {
		return
	}
	m.state.Store(packRMSState(uint32(epoch), 0))
	m.lastNotifyNs.Store(0)
}

// Observe clamps and normalizes linear rms into [0, 1], atomically stores (uint32(epoch), level),
// and returns shouldNotify=true at most once per ~33ms (<= 30 Hz).
func (m *AtomicRMSMeter) Observe(epoch uint64, rms float64) (level float32, shouldNotify bool) {
	if m == nil {
		return 0, false
	}
	level = normalizeRMSLevel(rms)
	m.state.Store(packRMSState(uint32(epoch), level))

	now := rmsNowNs()
	for {
		prev := m.lastNotifyNs.Load()
		if prev != 0 && now-prev < rmsNotifyIntervalNs {
			return level, false
		}
		if m.lastNotifyNs.CompareAndSwap(prev, now) {
			return level, true
		}
	}
}

// Snapshot atomically reads the most recently stored (epoch, level) pair.
func (m *AtomicRMSMeter) Snapshot() (epoch uint32, level float32) {
	if m == nil {
		return 0, 0
	}
	return unpackRMSState(m.state.Load())
}

// LevelForEpoch returns the stored normalized level only when it matches activeEpoch;
// otherwise it returns 0 so stale RMS values never leak after Stop or epoch switches.
func (m *AtomicRMSMeter) LevelForEpoch(activeEpoch uint64) float32 {
	if m == nil {
		return 0
	}
	ep, level := unpackRMSState(m.state.Load())
	if ep != uint32(activeEpoch) {
		return 0
	}
	return level
}

// PostCoalesced dispatches a UI-thread signal mutation via postFn (NEVER called while holding a mutex).
// On the UI thread it re-checks currentEpochFn() against expectedEpoch:
//   - matching epoch -> writes m.LevelForEpoch(expectedEpoch);
//   - stopped (currentEpoch == 0) -> resets sig to 0 immediately;
//   - superseded by a newer non-zero epoch -> discards the stale update to avoid flickering.
func (m *AtomicRMSMeter) PostCoalesced(postFn func(func()), expectedEpoch uint64, currentEpochFn func() uint64, sig *ui.Signal[float32]) {
	if m == nil || postFn == nil || sig == nil {
		return
	}
	postFn(func() {
		if currentEpochFn != nil {
			cur := currentEpochFn()
			if cur != expectedEpoch {
				if cur == 0 {
					sig.Set(0)
				}
				return
			}
		}
		sig.Set(m.LevelForEpoch(expectedEpoch))
	})
}
