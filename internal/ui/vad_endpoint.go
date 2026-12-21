package ui

import (
	"math"
	"sync"
	"time"
)

// Smart silence auto-endpointing thresholds tuned for unified one-bar PTT speech.
const (
	SilenceVADOnsetRMS          = 0.022
	SilenceVADOnsetMinDur       = 110 * time.Millisecond
	SilenceVADClickPopMaxDur    = 40 * time.Millisecond
	SilenceVADSilenceRMS        = 0.012
	SilenceVADShortUtteranceMax = 1150 * time.Millisecond
	SilenceVADShortTail         = 340 * time.Millisecond
	SilenceVADLongTail          = 920 * time.Millisecond
	SilenceVADNoSpeechTimeout   = 8 * time.Second
	SilenceVADMaxListenTimeout  = 25 * time.Second
)

// EndpointAction represents the automatic decision emitted by SilenceEndpointTracker.
type EndpointAction uint8

const (
	EndpointActionNone EndpointAction = iota
	EndpointActionCommit
	EndpointActionIdleTimeout
)

// SilenceEndpointTracker performs pure-Go, lock-protected adaptive silence auto-endpointing
// for non-server-VAD unified-bar/toggle PTT voice sessions.
//
// Rules:
//   - Speech onset requires >= SilenceVADOnsetMinDur (110ms) of speech frames (rms >= 0.022),
//     discarding isolated click pops shorter than SilenceVADClickPopMaxDur (40ms).
//   - Once speech onset is confirmed, short micro-commands (speech <= 1150ms) auto-commit after
//     340ms of continuous silence (rms < 0.012); longer utterances wait 920ms.
//   - If no speech onset occurs within 8s after summon, emits EndpointActionIdleTimeout so the
//     bar gently returns to idle prompt without submitting empty audio or showing an error.
type SilenceEndpointTracker struct {
	mu             sync.Mutex
	active         bool
	startedAt      time.Time
	onsetConfirmed bool
	inOnsetBurst   bool
	burstStartAt   time.Time
	burstLastAt    time.Time
	firstSpeechAt  time.Time
	speechAccum    time.Duration
	speechStartAt  time.Time
	lastSpeechAt   time.Time
	silenceStartAt time.Time
}

// Start arms the tracker for a fresh listening gesture anchored at monotonic timestamp now.
func (t *SilenceEndpointTracker) Start(now time.Time) {
	if t == nil {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	t.mu.Lock()
	t.active = true
	t.startedAt = now
	t.onsetConfirmed = false
	t.inOnsetBurst = false
	t.burstStartAt = time.Time{}
	t.burstLastAt = time.Time{}
	t.firstSpeechAt = time.Time{}
	t.speechAccum = 0
	t.speechStartAt = time.Time{}
	t.lastSpeechAt = time.Time{}
	t.silenceStartAt = time.Time{}
	t.mu.Unlock()
}

// Reset disarms the tracker immediately and clears all timing state.
func (t *SilenceEndpointTracker) Reset() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.active = false
	t.startedAt = time.Time{}
	t.onsetConfirmed = false
	t.inOnsetBurst = false
	t.burstStartAt = time.Time{}
	t.burstLastAt = time.Time{}
	t.firstSpeechAt = time.Time{}
	t.speechAccum = 0
	t.speechStartAt = time.Time{}
	t.lastSpeechAt = time.Time{}
	t.silenceStartAt = time.Time{}
	t.mu.Unlock()
}

// IsActive reports whether the tracker is currently armed and waiting for commit or timeout.
func (t *SilenceEndpointTracker) IsActive() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	ok := t.active
	t.mu.Unlock()
	return ok
}

// Observe evaluates one linear RMS sample at monotonic timestamp now and returns whether
// to keep listening, auto-commit the utterance, or idle-stop back to prompt.
func (t *SilenceEndpointTracker) Observe(rms float64, now time.Time) EndpointAction {
	if t == nil {
		return EndpointActionNone
	}
	if now.IsZero() {
		now = time.Now()
	}
	if math.IsNaN(rms) || math.IsInf(rms, 0) || rms < 0 {
		rms = 0
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.active {
		return EndpointActionNone
	}
	if t.startedAt.IsZero() {
		t.startedAt = now
	}
	if now.Before(t.startedAt) {
		// Guard against non-monotonic caller clocks in tests.
		return EndpointActionNone
	}
	if now.Sub(t.startedAt) >= SilenceVADMaxListenTimeout {
		t.active = false
		if t.onsetConfirmed {
			return EndpointActionCommit
		}
		return EndpointActionIdleTimeout
	}

	if !t.onsetConfirmed {
		if rms >= SilenceVADOnsetRMS {
			if !t.inOnsetBurst {
				t.inOnsetBurst = true
				t.burstStartAt = now
				t.burstLastAt = now
				if t.firstSpeechAt.IsZero() {
					t.firstSpeechAt = now
				}
			} else if !now.Before(t.burstLastAt) {
				t.burstLastAt = now
			}
			burstDur := t.burstLastAt.Sub(t.burstStartAt)
			if t.speechAccum+burstDur >= SilenceVADOnsetMinDur {
				t.onsetConfirmed = true
				t.inOnsetBurst = false
				t.speechStartAt = t.firstSpeechAt
				if t.speechStartAt.IsZero() {
					t.speechStartAt = t.burstStartAt
				}
				t.lastSpeechAt = now
				t.silenceStartAt = time.Time{}
			}
			return EndpointActionNone
		}

		// Below onset threshold before speech onset was confirmed.
		if t.inOnsetBurst {
			burstDur := t.burstLastAt.Sub(t.burstStartAt)
			if burstDur >= SilenceVADClickPopMaxDur {
				t.speechAccum += burstDur
			} else if t.speechAccum == 0 {
				// Isolated click pop (<40ms): discard cleanly so it never seeds speechStartAt.
				t.firstSpeechAt = time.Time{}
			}
			t.inOnsetBurst = false
			t.burstStartAt = time.Time{}
			t.burstLastAt = time.Time{}
		}
		if now.Sub(t.startedAt) >= SilenceVADNoSpeechTimeout {
			t.active = false
			return EndpointActionIdleTimeout
		}
		return EndpointActionNone
	}

	// Speech onset confirmed: track trailing silence with hysteresis.
	if rms >= SilenceVADSilenceRMS {
		if !now.Before(t.lastSpeechAt) {
			t.lastSpeechAt = now
		}
		t.silenceStartAt = time.Time{}
		return EndpointActionNone
	}

	if t.silenceStartAt.IsZero() {
		t.silenceStartAt = now
		return EndpointActionNone
	}
	speechDur := t.lastSpeechAt.Sub(t.speechStartAt)
	if speechDur < 0 {
		speechDur = 0
	}
	tail := SilenceVADLongTail
	if speechDur <= SilenceVADShortUtteranceMax {
		tail = SilenceVADShortTail
	}
	if now.Sub(t.silenceStartAt) >= tail {
		t.active = false
		return EndpointActionCommit
	}
	return EndpointActionNone
}
