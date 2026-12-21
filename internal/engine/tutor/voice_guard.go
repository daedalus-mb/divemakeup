package tutor

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/media/speech"
)

const (
	// MaxSpeculativeAudioFrames bounds gated PCM chunks (~20ms/frame -> ~2.5s max).
	MaxSpeculativeAudioFrames = 125
	// MaxSpeculativeAudioBytes bounds total gated PCM bytes (256 KiB).
	MaxSpeculativeAudioBytes = 256 * 1024
	// MaxSpeculativeTranscriptChunks bounds gated transcript delta chunks.
	MaxSpeculativeTranscriptChunks = 512
	// MaxSpeculativeTranscriptBytes bounds total gated transcript bytes (64 KiB).
	MaxSpeculativeTranscriptBytes = 64 * 1024

	// AudioDuckGain is the temporary gain applied on speech onset while adjudicating backchannels.
	AudioDuckGain = float32(0.15)
	// AudioFullGain restores normal playback volume after a backchannel or echo discard.
	AudioFullGain = float32(1.0)

	defaultHonestActionFailureNotice = "Action did not complete; waiting for your next instruction."
)

// speculativeGate holds bounded, frame-aligned speculative assistant audio/transcript events
// while >= 1 action or pending annotation is in-flight for the active (SessionID, Epoch, TurnID).
// Guarded strictly by TutorEngine.mu.
type speculativeGate struct {
	sessionID string
	epoch     uint64
	turnID    string

	pendingActions     map[string]struct{}
	pendingAnnotations map[string]struct{}

	transcriptDeltas     []string
	transcriptBytes      int
	transcriptOverflowed bool

	audioFrames         [][]byte
	audioBytes          int
	audioOverflowed     bool
	audioOverflowWarned bool

	hasTranscriptDone  bool
	transcriptDoneText string
	hasAudioDone       bool
	hasTurnComplete    bool

	failed               bool
	failureNoticeEmitted bool
	flushing             bool
}

type speculativeFlushBatch struct {
	epoch              uint64
	turnID             string
	deltas             []string
	audioFrames        [][]byte
	hasTranscriptDone  bool
	transcriptDoneText string
	hasAudioDone       bool
	hasTurnComplete    bool
}

func (g *speculativeGate) hasPendingLocked() bool {
	return len(g.pendingActions) > 0 || len(g.pendingAnnotations) > 0
}

func (g *speculativeGate) hasBufferedLocked() bool {
	return len(g.transcriptDeltas) > 0 || len(g.audioFrames) > 0 ||
		g.hasTranscriptDone || g.hasAudioDone || g.hasTurnComplete
}

func (g *speculativeGate) clearBuffersLocked() {
	g.transcriptDeltas = nil
	g.transcriptBytes = 0
	g.transcriptOverflowed = false
	g.audioFrames = nil
	g.audioBytes = 0
	g.audioOverflowed = false
	g.audioOverflowWarned = false
	g.hasTranscriptDone = false
	g.transcriptDoneText = ""
	g.hasAudioDone = false
	g.hasTurnComplete = false
}

func (g *speculativeGate) resetLocked() {
	g.sessionID = ""
	g.epoch = 0
	g.turnID = ""
	clear(g.pendingActions)
	clear(g.pendingAnnotations)
	g.clearBuffersLocked()
	g.failed = false
	g.failureNoticeEmitted = false
	g.flushing = false
}

func (g *speculativeGate) bindTurnLocked(sessionID string, epoch uint64, turnID string) {
	if g.sessionID == "" {
		g.sessionID = sessionID
	}
	if g.epoch == 0 {
		g.epoch = epoch
	}
	if g.turnID == "" && turnID != "" {
		g.turnID = turnID
	}
}

func (g *speculativeGate) matchesTurnLocked(epoch uint64, turnID string) bool {
	if g.epoch == 0 {
		return false
	}
	if g.epoch != epoch {
		return false
	}
	if g.turnID != "" && turnID != "" && g.turnID != turnID {
		return false
	}
	return true
}

func (g *speculativeGate) takeFlushBatchLocked() (speculativeFlushBatch, bool) {
	if g.failed || g.hasPendingLocked() || !g.hasBufferedLocked() {
		return speculativeFlushBatch{}, false
	}
	batch := speculativeFlushBatch{
		epoch:              g.epoch,
		turnID:             g.turnID,
		deltas:             g.transcriptDeltas,
		audioFrames:        g.audioFrames,
		hasTranscriptDone:  g.hasTranscriptDone,
		transcriptDoneText: g.transcriptDoneText,
		hasAudioDone:       g.hasAudioDone,
		hasTurnComplete:    g.hasTurnComplete,
	}
	g.clearBuffersLocked()
	return batch, true
}

func (g *speculativeGate) bufferTranscriptDeltaLocked(delta string) {
	if g.transcriptOverflowed {
		return
	}
	if len(g.transcriptDeltas) >= MaxSpeculativeTranscriptChunks ||
		g.transcriptBytes+len(delta) > MaxSpeculativeTranscriptBytes {
		g.transcriptOverflowed = true
		return
	}
	g.transcriptDeltas = append(g.transcriptDeltas, delta)
	g.transcriptBytes += len(delta)
}

// bufferAudioFrameLocked stores whole, sample-aligned PCM16LE chunks without ever splitting
// a 16-bit sample or pushing early. Once frame count or byte cap is reached, queuing pauses
// cleanly to avoid splice artifacts during long approval dialogs (>2.5s).
func (g *speculativeGate) bufferAudioFrameLocked(pcm16 []byte) (emitOverflowWarning bool) {
	if g.audioOverflowed || len(pcm16) == 0 {
		return false
	}
	aligned := len(pcm16) &^ 1
	if aligned == 0 {
		return false
	}
	if len(g.audioFrames) >= MaxSpeculativeAudioFrames || g.audioBytes+aligned > MaxSpeculativeAudioBytes {
		g.audioOverflowed = true
		if !g.audioOverflowWarned {
			g.audioOverflowWarned = true
			return true
		}
		return false
	}
	g.audioFrames = append(g.audioFrames, slices.Clone(pcm16[:aligned]))
	g.audioBytes += aligned
	return false
}

// BeginPendingAction registers an in-flight action for (sessionID, epoch) so speculative
// assistant completion audio and transcript deltas are gated until every pending action
// resolves. Zero actions and annotations keep the 0ms direct pass-through fast path.
func (e *TutorEngine) BeginPendingAction(sessionID string, epoch uint64, actionID string) {
	id := strings.TrimSpace(actionID)
	if id == "" || sessionID != e.policy.SessionID() || epoch == 0 || !e.epochs.IsValid(epoch) {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.lifecycle == lifecycleClosed || e.closing.Load() {
		return
	}
	if epoch != e.epochs.Current() {
		return
	}
	if e.specGate.epoch != 0 && e.specGate.epoch != epoch {
		e.specGate.resetLocked()
	}
	turnID := ""
	if e.activeTurnEpoch == epoch {
		turnID = e.activeTurnID
	}
	e.specGate.bindTurnLocked(sessionID, epoch, turnID)
	if e.specGate.pendingActions == nil {
		e.specGate.pendingActions = make(map[string]struct{})
	}
	e.specGate.pendingActions[id] = struct{}{}
}

// BeginPendingAnnotation registers an in-flight annotation apply operation for (sessionID, epoch)
// under the same speculative completion audio/transcript gate as pending actions.
func (e *TutorEngine) BeginPendingAnnotation(sessionID string, epoch uint64, annotationID string) {
	id := strings.TrimSpace(annotationID)
	if id == "" || sessionID != e.policy.SessionID() || epoch == 0 || !e.epochs.IsValid(epoch) {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.lifecycle == lifecycleClosed || e.closing.Load() {
		return
	}
	if epoch != e.epochs.Current() {
		return
	}
	if e.specGate.epoch != 0 && e.specGate.epoch != epoch {
		e.specGate.resetLocked()
	}
	turnID := ""
	if e.activeTurnEpoch == epoch {
		turnID = e.activeTurnID
	}
	e.specGate.bindTurnLocked(sessionID, epoch, turnID)
	if e.specGate.pendingAnnotations == nil {
		e.specGate.pendingAnnotations = make(map[string]struct{})
	}
	e.specGate.pendingAnnotations[id] = struct{}{}
}

// ResolvePendingAction resolves a previously registered pending action.
// When all pending actions and annotations resolve to OutcomeVerified or OutcomeSubmitted,
// buffered transcript deltas and PCM frames flush in order. On OutcomeRejected, OutcomeFailed,
// or OutcomeUnknown, all buffered speculative completion audio/transcript is discarded immediately,
// localizedFailureNotice is emitted at most once for the turn, and AwaitingFreshUserInput is set.
func (e *TutorEngine) ResolvePendingAction(
	sessionID string,
	epoch uint64,
	res domain.ActionResult,
	localizedFailureNotice string,
) {
	id := strings.TrimSpace(res.ActionID)
	if id == "" || sessionID != e.policy.SessionID() || epoch == 0 || !e.epochs.IsValid(epoch) {
		return
	}
	if res.Epoch != 0 && res.Epoch != epoch {
		return
	}
	e.mu.Lock()
	if e.lifecycle == lifecycleClosed || e.closing.Load() || epoch != e.epochs.Current() {
		e.mu.Unlock()
		return
	}
	if e.specGate.epoch != epoch {
		e.mu.Unlock()
		return
	}
	if _, existed := e.specGate.pendingActions[id]; !existed {
		e.mu.Unlock()
		return
	}
	delete(e.specGate.pendingActions, id)

	if res.Outcome == domain.OutcomeVerified || res.Outcome == domain.OutcomeSubmitted {
		shouldFlush := !e.specGate.failed && !e.specGate.hasPendingLocked() && !e.specGate.flushing
		var batch speculativeFlushBatch
		var ok bool
		if shouldFlush {
			batch, ok = e.specGate.takeFlushBatchLocked()
			if ok {
				e.specGate.flushing = true
			}
		}
		e.mu.Unlock()
		if ok {
			e.drainSpeculativeFlush(batch)
		}
		return
	}

	// Failure / rejection / unknown: fail closed, discard speculative output, emit notice once.
	notice, hadTurnComplete, turnID, ep := e.failSpeculativeGateLocked(localizedFailureNotice)
	e.mu.Unlock()
	e.finishFailedSpeculativeGate(notice, hadTurnComplete, turnID, ep)
}

// ResolvePendingAnnotation resolves a previously registered pending annotation under the
// speculative completion gate.
func (e *TutorEngine) ResolvePendingAnnotation(
	sessionID string,
	epoch uint64,
	annotationID string,
	applied bool,
	localizedFailureNotice string,
) {
	id := strings.TrimSpace(annotationID)
	if id == "" || sessionID != e.policy.SessionID() || epoch == 0 || !e.epochs.IsValid(epoch) {
		return
	}
	e.mu.Lock()
	if e.lifecycle == lifecycleClosed || e.closing.Load() || epoch != e.epochs.Current() || e.specGate.epoch != epoch {
		e.mu.Unlock()
		return
	}
	if _, existed := e.specGate.pendingAnnotations[id]; !existed {
		e.mu.Unlock()
		return
	}
	delete(e.specGate.pendingAnnotations, id)

	if applied {
		shouldFlush := !e.specGate.failed && !e.specGate.hasPendingLocked() && !e.specGate.flushing
		var batch speculativeFlushBatch
		var ok bool
		if shouldFlush {
			batch, ok = e.specGate.takeFlushBatchLocked()
			if ok {
				e.specGate.flushing = true
			}
		}
		e.mu.Unlock()
		if ok {
			e.drainSpeculativeFlush(batch)
		}
		return
	}

	notice, hadTurnComplete, turnID, ep := e.failSpeculativeGateLocked(localizedFailureNotice)
	e.mu.Unlock()
	e.finishFailedSpeculativeGate(notice, hadTurnComplete, turnID, ep)
}

// AwaitingFreshUserInput reports whether the current turn suffered a failed/rejected/unknown
// action or annotation and must wait for a fresh user utterance before retrying.
func (e *TutorEngine) AwaitingFreshUserInput() bool {
	return e.awaitingFreshUserInput.Load()
}

// HasPendingActions reports whether any action or annotation is currently pending in the gate.
func (e *TutorEngine) HasPendingActions() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.specGate.hasPendingLocked()
}

// SpeculativeBufferStats returns non-PII counters describing the currently buffered speculative audio.
func (e *TutorEngine) SpeculativeBufferStats() (frames int, bytes int, overflowed bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.specGate.audioFrames), e.specGate.audioBytes, e.specGate.audioOverflowed
}

func (e *TutorEngine) failSpeculativeGateLocked(localizedFailureNotice string) (notice string, hadTurnComplete bool, turnID string, epoch uint64) {
	e.specGate.failed = true
	e.awaitingFreshUserInput.Store(true)
	hadTurnComplete = e.specGate.hasTurnComplete
	turnID = e.specGate.turnID
	epoch = e.specGate.epoch
	e.specGate.clearBuffersLocked()
	e.specGate.flushing = false

	if !e.specGate.failureNoticeEmitted {
		e.specGate.failureNoticeEmitted = true
		notice = strings.TrimSpace(localizedFailureNotice)
		if notice == "" {
			notice = defaultHonestActionFailureNotice
		}
	}
	return notice, hadTurnComplete, turnID, epoch
}

func (e *TutorEngine) finishFailedSpeculativeGate(notice string, hadTurnComplete bool, turnID string, epoch uint64) {
	if notice != "" {
		if e.callbacks.OnHonestActionNotice != nil {
			cb := e.callbacks.OnHonestActionNotice
			e.enqueueCallback(func() { cb(notice) })
		} else {
			e.emitWarning("honest_action_failure", notice)
		}
	}
	if hadTurnComplete && turnID != "" {
		if e.finishAudioIfStarted(epoch, turnID) && e.audio != nil {
			e.audio.FinishTurn(epoch)
		}
		e.completeActiveTurn(turnID)
		if epoch != 0 {
			e.state.SetMediaForEpoch(epoch, control.MediaMuted)
		}
		if e.callbacks.OnTurnComplete != nil {
			cb := e.callbacks.OnTurnComplete
			e.enqueueCallback(func() { cb(epoch, turnID) })
		}
	}
}

func (e *TutorEngine) drainSpeculativeFlush(initial speculativeFlushBatch) {
	batch := initial
	for {
		e.emitSpeculativeBatch(batch)

		e.mu.Lock()
		if e.specGate.failed || e.specGate.hasPendingLocked() || !e.specGate.flushing ||
			e.specGate.epoch != batch.epoch || (batch.turnID != "" && e.specGate.turnID != batch.turnID) {
			e.specGate.flushing = false
			e.mu.Unlock()
			return
		}
		next, ok := e.specGate.takeFlushBatchLocked()
		if !ok {
			e.specGate.flushing = false
			e.mu.Unlock()
			return
		}
		batch = next
		e.mu.Unlock()
	}
}

func (e *TutorEngine) emitSpeculativeBatch(batch speculativeFlushBatch) {
	if batch.epoch == 0 {
		return
	}
	if e.fastMuted.Load() && e.fastStopEpoch.Load() == batch.epoch {
		return
	}
	// Verify epoch/turn freshness before flushing any buffered media/text.
	if batch.turnID != "" && !e.isTurnEventFresh(batch.epoch, batch.turnID) {
		return
	}
	if batch.turnID == "" && (!e.epochs.IsValid(batch.epoch) || e.stop.Phase() != control.SessionPhaseActive) {
		return
	}

	if e.callbacks.OnTranscriptDelta != nil {
		for _, delta := range batch.deltas {
			cb := e.callbacks.OnTranscriptDelta
			ep, tid, txt := batch.epoch, batch.turnID, delta
			e.enqueueCallback(func() { cb(ep, tid, txt) })
		}
	}

	if e.audio != nil && len(batch.audioFrames) > 0 {
		for _, pcm := range batch.audioFrames {
			if e.fastMuted.Load() && e.fastStopEpoch.Load() == batch.epoch {
				break
			}
			if batch.turnID != "" && !e.isTurnEventFresh(batch.epoch, batch.turnID) {
				return
			}
			if err := e.ensureTurnAudioBegun(batch.epoch, batch.turnID); err != nil {
				e.emitWarning("audio_begin_failed", err.Error())
				break
			}
			if err := e.audio.PushPCM16(batch.epoch, pcm); err != nil {
				if batch.turnID == "" || e.isTurnEventFresh(batch.epoch, batch.turnID) {
					e.emitWarning("audio_push_failed", err.Error())
				}
				break
			}
			e.audioChunksPushed.Add(1)
			e.state.SetMediaForEpoch(batch.epoch, control.MediaSpeaking)
		}
	}

	if batch.hasTranscriptDone && e.callbacks.OnTranscriptDone != nil {
		cb := e.callbacks.OnTranscriptDone
		ep, tid, txt := batch.epoch, batch.turnID, batch.transcriptDoneText
		e.enqueueCallback(func() { cb(ep, tid, txt) })
	}

	if batch.hasAudioDone {
		if e.finishAudioIfStarted(batch.epoch, batch.turnID) && e.audio != nil {
			e.audio.FinishTurn(batch.epoch)
		}
		e.state.SetMediaForEpoch(batch.epoch, control.MediaMuted)
	}

	if batch.hasTurnComplete {
		if e.finishAudioIfStarted(batch.epoch, batch.turnID) && e.audio != nil {
			e.audio.FinishTurn(batch.epoch)
		}
		if batch.turnID != "" {
			e.completeActiveTurn(batch.turnID)
		}
		e.state.SetMediaForEpoch(batch.epoch, control.MediaMuted)
		if e.callbacks.OnTurnComplete != nil {
			cb := e.callbacks.OnTurnComplete
			ep, tid := batch.epoch, batch.turnID
			e.enqueueCallback(func() { cb(ep, tid) })
		}
	}
}

func (e *TutorEngine) handleGatedTranscriptDelta(ev realtime.Event) {
	e.mu.Lock()
	if e.specGate.matchesTurnLocked(ev.Epoch, ev.TurnID) {
		if e.specGate.failed {
			e.mu.Unlock()
			return
		}
		if e.specGate.hasPendingLocked() || e.specGate.flushing || e.specGate.hasBufferedLocked() {
			e.specGate.bufferTranscriptDeltaLocked(ev.Text)
			e.mu.Unlock()
			return
		}
	}
	e.mu.Unlock()

	// Zero-latency pure conversation fast path (0ms buffering).
	if e.callbacks.OnTranscriptDelta != nil {
		cb := e.callbacks.OnTranscriptDelta
		ep, tid, txt := ev.Epoch, ev.TurnID, ev.Text
		e.enqueueCallback(func() { cb(ep, tid, txt) })
	}
}

func (e *TutorEngine) handleGatedTranscriptDone(ev realtime.Event) {
	e.mu.Lock()
	if e.specGate.matchesTurnLocked(ev.Epoch, ev.TurnID) {
		if e.specGate.failed {
			e.mu.Unlock()
			return
		}
		if e.specGate.hasPendingLocked() || e.specGate.flushing || e.specGate.hasBufferedLocked() {
			e.specGate.hasTranscriptDone = true
			e.specGate.transcriptDoneText = ev.Text
			e.mu.Unlock()
			return
		}
	}
	e.mu.Unlock()

	if e.callbacks.OnTranscriptDone != nil {
		cb := e.callbacks.OnTranscriptDone
		ep, tid, txt := ev.Epoch, ev.TurnID, ev.Text
		e.enqueueCallback(func() { cb(ep, tid, txt) })
	}
}

func (e *TutorEngine) handleGatedAudioDelta(ev realtime.Event) {
	if e.fastMuted.Load() && e.fastStopEpoch.Load() == ev.Epoch {
		return
	}
	if e.audio == nil || len(ev.AudioPCM16) == 0 {
		return
	}

	e.mu.Lock()
	if e.specGate.matchesTurnLocked(ev.Epoch, ev.TurnID) {
		if e.specGate.failed {
			e.mu.Unlock()
			return
		}
		if e.specGate.hasPendingLocked() || e.specGate.flushing || e.specGate.hasBufferedLocked() {
			warn := e.specGate.bufferAudioFrameLocked(ev.AudioPCM16)
			e.mu.Unlock()
			if warn {
				e.emitWarning("speculative_audio_buffer_paused", "pending action exceeded 2.5s speculative audio buffer cap; queuing paused")
			}
			return
		}
	}
	e.mu.Unlock()

	// Zero-latency pure conversation fast path (0ms buffering).
	if err := e.ensureTurnAudioBegun(ev.Epoch, ev.TurnID); err != nil {
		e.emitWarning("audio_begin_failed", err.Error())
		return
	}
	if err := e.audio.PushPCM16(ev.Epoch, ev.AudioPCM16); err != nil {
		if e.isTurnEventFresh(ev.Epoch, ev.TurnID) {
			e.emitWarning("audio_push_failed", err.Error())
		}
		return
	}
	e.audioChunksPushed.Add(1)
	e.state.SetMediaForEpoch(ev.Epoch, control.MediaSpeaking)
}

func (e *TutorEngine) handleGatedAudioDone(ev realtime.Event) {
	e.mu.Lock()
	if e.specGate.matchesTurnLocked(ev.Epoch, ev.TurnID) {
		if e.specGate.failed {
			e.mu.Unlock()
			return
		}
		if e.specGate.hasPendingLocked() || e.specGate.flushing || e.specGate.hasBufferedLocked() {
			e.specGate.hasAudioDone = true
			e.mu.Unlock()
			return
		}
	}
	e.mu.Unlock()

	if e.finishAudioIfStarted(ev.Epoch, ev.TurnID) && e.audio != nil {
		e.audio.FinishTurn(ev.Epoch)
	}
	e.state.SetMediaForEpoch(ev.Epoch, control.MediaMuted)
}

func (e *TutorEngine) handleGatedTurnComplete(ev realtime.Event) {
	var flushBatch speculativeFlushBatch
	var shouldFlush bool

	e.mu.Lock()
	if e.specGate.matchesTurnLocked(ev.Epoch, ev.TurnID) {
		if e.specGate.hasPendingLocked() {
			if !e.specGate.failed {
				e.specGate.hasTurnComplete = true
				e.mu.Unlock()
				return
			}
			// Already failed: fall through to release activeTurn cleanly without flushing speculative content.
		} else if e.specGate.flushing {
			e.specGate.hasTurnComplete = true
			e.mu.Unlock()
			return
		} else if !e.specGate.failed && e.specGate.hasBufferedLocked() {
			// Zero pending actions: flush immediately so TurnComplete can never deadlock.
			e.specGate.hasTurnComplete = true
			flushBatch, shouldFlush = e.specGate.takeFlushBatchLocked()
			if shouldFlush {
				e.specGate.flushing = true
			}
		}
	}
	e.mu.Unlock()

	if shouldFlush {
		e.drainSpeculativeFlush(flushBatch)
		return
	}

	if e.finishAudioIfStarted(ev.Epoch, ev.TurnID) && e.audio != nil {
		e.audio.FinishTurn(ev.Epoch)
	}
	e.completeActiveTurn(ev.TurnID)
	e.state.SetMediaForEpoch(ev.Epoch, control.MediaMuted)
	if e.callbacks.OnTurnComplete != nil {
		cb := e.callbacks.OnTurnComplete
		ep, tid := ev.Epoch, ev.TurnID
		e.enqueueCallback(func() { cb(ep, tid) })
	}
}

func (e *TutorEngine) onAnnotationBatchOutcome(ev realtime.Event, applied bool, reasonCode string) {
	e.mu.Lock()
	matched := false
	if ev.ToolCallID != "" && e.specGate.matchesTurnLocked(ev.Epoch, ev.TurnID) {
		if _, ok := e.specGate.pendingAnnotations[ev.ToolCallID]; ok {
			delete(e.specGate.pendingAnnotations, ev.ToolCallID)
			matched = true
		}
		if _, ok := e.specGate.pendingActions[ev.ToolCallID]; ok {
			delete(e.specGate.pendingActions, ev.ToolCallID)
			matched = true
		}
	}
	if !applied {
		activeGate := e.specGate.matchesTurnLocked(ev.Epoch, ev.TurnID) &&
			(matched || e.specGate.hasPendingLocked() || e.specGate.hasBufferedLocked())
		if !activeGate {
			e.mu.Unlock()
			return
		}
		notice, hadTurnComplete, turnID, ep := e.failSpeculativeGateLocked(
			fmt.Sprintf("Annotation could not be applied (%s); waiting for your next instruction.", reasonCode),
		)
		e.mu.Unlock()
		e.finishFailedSpeculativeGate(notice, hadTurnComplete, turnID, ep)
		return
	}

	var batch speculativeFlushBatch
	var shouldFlush bool
	if matched && !e.specGate.failed && !e.specGate.hasPendingLocked() && !e.specGate.flushing {
		batch, shouldFlush = e.specGate.takeFlushBatchLocked()
		if shouldFlush {
			e.specGate.flushing = true
		}
	}
	e.mu.Unlock()
	if shouldFlush {
		e.drainSpeculativeFlush(batch)
	}
}

// IsOnsetLocked reports whether the acoustic onset pre-lock is currently active and unexpired.
func (e *TutorEngine) IsOnsetLocked() bool {
	if e == nil || e.onsetGuard == nil {
		return false
	}
	return e.onsetGuard.IsLocked()
}

// HandleSpeechOnset engages OnsetGuard and ducks assistant audio to 0.15 without cancelling the
// active reply when the assistant is speaking or a turn action/annotation is pending.
func (e *TutorEngine) HandleSpeechOnset() uint64 {
	e.mu.Lock()
	speakingOrPending := e.activeTurnAudioStarted ||
		e.specGate.hasPendingLocked() ||
		e.state.Snapshot().Media == control.MediaSpeaking
	e.mu.Unlock()
	if !speakingOrPending {
		return 0
	}
	tok := e.onsetGuard.AcquireOnset()
	if tok == 0 {
		return 0
	}
	if e.onsetGuard.ActiveToken() == 0 {
		return 0
	}
	e.activeOnsetToken.Store(tok)
	if e.audioDucked.CompareAndSwap(false, true) && e.callbacks.OnAudioDuck != nil {
		cb := e.callbacks.OnAudioDuck
		e.enqueueCallback(func() { cb(true, AudioDuckGain) })
	}
	e.armOnsetDuckWatchdog(tok)
	return tok
}

func (e *TutorEngine) stopOnsetDuckTimer() {
	e.onsetDuckMu.Lock()
	if e.onsetDuckTimer != nil {
		e.onsetDuckTimer.Stop()
		e.onsetDuckTimer = nil
	}
	e.onsetDuckMu.Unlock()
}

func (e *TutorEngine) armOnsetDuckWatchdog(tok uint64) {
	wait := speech.DefaultOnsetWatchdog + 25*time.Millisecond
	if e.onsetGuard != nil {
		if wd := e.onsetGuard.Watchdog(); wd > 0 {
			wait = wd + 25*time.Millisecond
		}
	}
	e.rearmOnsetDuckWatchdog(tok, wait)
}

func (e *TutorEngine) rearmOnsetDuckWatchdog(tok uint64, wait time.Duration) {
	if wait < 25*time.Millisecond {
		wait = 25 * time.Millisecond
	}
	e.onsetDuckMu.Lock()
	if e.onsetDuckTimer != nil {
		e.onsetDuckTimer.Stop()
		e.onsetDuckTimer = nil
	}
	if e.closing.Load() {
		e.onsetDuckMu.Unlock()
		return
	}
	var t *time.Timer
	t = time.AfterFunc(wait, func() {
		e.onsetDuckMu.Lock()
		if e.onsetDuckTimer == t {
			e.onsetDuckTimer = nil
		}
		e.onsetDuckMu.Unlock()
		if e.closing.Load() {
			return
		}
		remaining := e.onsetGuard.ActiveToken()
		if remaining == 0 {
			e.activeOnsetToken.CompareAndSwap(tok, 0)
			e.restoreAudioDuckIfNeeded()
			return
		}
		if dl, ok := e.onsetGuard.ActiveDeadline(); ok {
			e.activeOnsetToken.Store(remaining)
			e.rearmOnsetDuckWatchdog(remaining, time.Until(dl)+25*time.Millisecond)
		} else {
			e.activeOnsetToken.Store(0)
			e.restoreAudioDuckIfNeeded()
		}
	})
	e.onsetDuckTimer = t
	e.onsetDuckMu.Unlock()
}

// DiscardEchoOnset discards a TTS echo / click-pop onset token, restoring any prior unexpired
// watchdog deadline and restoring full audio gain iff no active onset remains locked.
func (e *TutorEngine) DiscardEchoOnset(token uint64) bool {
	if !e.onsetGuard.DiscardEchoOnset(token) {
		return false
	}
	remaining := e.onsetGuard.ActiveToken()
	if remaining == 0 {
		e.activeOnsetToken.Store(0)
		e.stopOnsetDuckTimer()
		e.restoreAudioDuckIfNeeded()
		return true
	}
	e.activeOnsetToken.Store(remaining)
	if dl, ok := e.onsetGuard.ActiveDeadline(); ok {
		e.rearmOnsetDuckWatchdog(remaining, time.Until(dl)+25*time.Millisecond)
	}
	return true
}

func (e *TutorEngine) releaseOnsetAndRestoreDuck() {
	if tok := e.activeOnsetToken.Swap(0); tok != 0 {
		e.onsetGuard.Release(tok)
	}
	if remaining := e.onsetGuard.ActiveToken(); remaining != 0 {
		e.activeOnsetToken.Store(remaining)
		return
	}
	e.stopOnsetDuckTimer()
	e.restoreAudioDuckIfNeeded()
}

func (e *TutorEngine) restoreAudioDuckIfNeeded() {
	if e.audioDucked.CompareAndSwap(true, false) && e.callbacks.OnAudioDuck != nil {
		cb := e.callbacks.OnAudioDuck
		e.enqueueCallback(func() { cb(false, AudioFullGain) })
	}
}

// EvaluateUserUtterance adjudicates user speech/text non-destructively across three guards:
//  1. Standalone stop commands trigger an atomic wait-free audio mute/abort hook BEFORE acquiring
//     heavy mutexes, guaranteeing <15ms stop preemption even under lock contention.
//  2. Short backchannels ("嗯/好的/ok") release OnsetGuard and restore audio gain to 1.0 so the
//     reply and pending task continue uninterrupted.
//  3. Mid-flight revision cues while a task is active enqueue a structured steering note into
//     LiveSteeringQueue without mutating raw URLs/paths/identifiers and return steering metadata.
func (e *TutorEngine) EvaluateUserUtterance(text string, isFinal bool, moment TurnMoment) TurnDecision {
	start := e.nowFn()
	analysis := speech.AnalyzeVoiceUtterance(text)

	// 1. Wait-free <15ms standalone stop fast path (executes BEFORE waiting on e.mu).
	if analysis.IsStandaloneStop {
		curEp := e.epochs.Current()
		e.fastMuted.Store(true)
		e.fastStopEpoch.Store(curEp)
		e.fastMutedNextEpoch.Store(curEp + 1)
		e.onsetGuard.ClearAll()
		e.activeOnsetToken.Store(0)
		e.stopOnsetDuckTimer()
		e.restoreAudioDuckIfNeeded()
		if cp := e.fastCancel.Swap(nil); cp != nil && *cp != nil {
			(*cp)()
		}
		if revoker, ok := e.provider.(syncEpochRevoker); ok {
			revoker.RevokeEpochSync(curEp, curEp+1)
		}
		if e.audio != nil {
			_ = e.audio.Interrupt(curEp + 1)
		}

		if e.mu.TryLock() {
			cancel, wasDucked := e.closeAdmissionGateLocked()
			e.mu.Unlock()
			if wasDucked && e.callbacks.OnAudioDuck != nil {
				cb := e.callbacks.OnAudioDuck
				e.enqueueCallback(func() { cb(false, AudioFullGain) })
			}
			if cancel != nil {
				cancel()
			}
			rep := e.stop.Stop(control.StopRequest{
				Source: control.StopSourceNewPTT,
				Mode:   control.StopModeInterruptReply,
				Detail: "voice standalone stop",
			})
			if e.callbacks.OnStopReport != nil {
				cb := e.callbacks.OnStopReport
				e.enqueueCallback(func() { cb(rep) })
			}
		} else {
			go func() {
				if e.closing.Load() {
					return
				}
				e.InterruptReply(control.StopSourceNewPTT, "voice standalone stop")
			}()
		}

		return TurnDecision{
			Action:     TurnInterruptAssistant,
			Confidence: 1.0,
			ReasonCode: "standalone_stop",
			Source:     "guard",
			LatencyMS:  float64(e.nowFn().Sub(start).Microseconds()) / 1000.0,
		}
	}

	if moment == MomentPausedPrivacy {
		return TurnDecision{
			Action:     TurnDropStaleOrPaused,
			Confidence: 1.0,
			ReasonCode: "privacy_paused",
			Source:     "guard",
			LatencyMS:  float64(e.nowFn().Sub(start).Microseconds()) / 1000.0,
		}
	}
	if moment == MomentSleeping {
		return TurnDecision{
			Action:     TurnDropStaleOrPaused,
			Confidence: 1.0,
			ReasonCode: "voice_sleeping",
			Source:     "guard",
			LatencyMS:  float64(e.nowFn().Sub(start).Microseconds()) / 1000.0,
		}
	}

	e.mu.Lock()
	hasActiveTask := e.activeTurnID != "" || e.specGate.hasPendingLocked() ||
		(e.stop.Phase() == control.SessionPhaseActive && (moment == MomentBothSpeaking || moment == MomentAssistantSpeaking || moment == MomentSubmitting))
	isDucked := e.audioDucked.Load()
	curEp := e.epochs.Current()
	e.mu.Unlock()

	// 2. Short backchannel duck-and-resume (keeps reply & pending task running uninterrupted).
	if analysis.IsShortBackchannel &&
		(moment == MomentBothSpeaking || moment == MomentAssistantSpeaking || moment == MomentPlaybackTail || isDucked || hasActiveTask) {
		e.releaseOnsetAndRestoreDuck()
		return TurnDecision{
			Action:     TurnIgnoreBackchannel,
			Confidence: 0.96,
			ReasonCode: "backchannel_duck_resume",
			Source:     "heuristic",
			LatencyMS:  float64(e.nowFn().Sub(start).Microseconds()) / 1000.0,
		}
	}

	// 3. Mid-flight revision cue -> hold on partial, enqueue structured steering note on final.
	if analysis.HasRevisionCue && hasActiveTask {
		revised := analysis.RevisedInstruction
		if !isFinal {
			return TurnDecision{
				Action:             TurnHoldForContinuation,
				Confidence:         0.90,
				ReasonCode:         "revision_cue_hold",
				Source:             "heuristic",
				HoldMillis:         750,
				HasRevisionCue:     true,
				RevisedInstruction: revised,
				LatencyMS:          float64(e.nowFn().Sub(start).Microseconds()) / 1000.0,
			}
		}
		steerText := revised
		if steerText == "" {
			steerText = strings.TrimSpace(text)
		}
		queued := false
		if e.steering != nil && curEp > 0 && steerText != "" {
			queued = e.steering.PushNote(SteeringNote{
				Epoch:             curEp,
				Text:              steerText,
				RawText:           text,
				HasRevisionCue:    true,
				PreserveCompleted: true,
				CreatedAt:         start,
			})
		}
		e.releaseOnsetAndRestoreDuck()
		act := TurnCommitUserTurn
		if moment == MomentBothSpeaking || moment == MomentAssistantSpeaking || moment == MomentPlaybackTail {
			act = TurnInterruptAssistant
		}
		return TurnDecision{
			Action:             act,
			Confidence:         0.94,
			ReasonCode:         "revision_steering_queued",
			Source:             "heuristic",
			HasRevisionCue:     true,
			SteeringQueued:     queued,
			RevisedInstruction: revised,
			LatencyMS:          float64(e.nowFn().Sub(start).Microseconds()) / 1000.0,
		}
	}

	// 4. Default heuristic turn-taking evaluation.
	silenceMS := 100
	if isFinal {
		silenceMS = 600
	}
	tc := TurnContext{
		SessionID:         e.policy.SessionID(),
		Epoch:             curEp,
		Moment:            moment,
		TranscriptCap:     realtime.UserTranscriptStreamingPartial,
		UserText:          text,
		SilenceDurationMS: silenceMS,
	}
	dec := (HeuristicTurnJudge{}).Evaluate(tc)
	if dec.Action == TurnIgnoreBackchannel {
		e.releaseOnsetAndRestoreDuck()
	}
	dec.LatencyMS = float64(e.nowFn().Sub(start).Microseconds()) / 1000.0
	return dec
}
