package tutor

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/media/speech"
)

type recordingAudioSink struct {
	mu             sync.Mutex
	epoch          uint64
	beginCalls     int
	finishCalls    int
	interruptCalls int
	frames         [][]byte
	firstPushAt    time.Time
	firstIntAt     time.Time
	pushCh         chan []byte
	interruptCh    chan uint64
}

func newRecordingAudioSink(epoch uint64) *recordingAudioSink {
	return &recordingAudioSink{
		epoch:       epoch,
		pushCh:      make(chan []byte, 256),
		interruptCh: make(chan uint64, 16),
	}
}

func (a *recordingAudioSink) BeginTurn(epoch uint64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if epoch != a.epoch {
		return ErrStaleTurnEpoch
	}
	a.beginCalls++
	return nil
}

func (a *recordingAudioSink) PushPCM16(epoch uint64, pcm16 []byte) error {
	a.mu.Lock()
	if epoch != a.epoch {
		a.mu.Unlock()
		return ErrStaleTurnEpoch
	}
	cp := append([]byte(nil), pcm16...)
	a.frames = append(a.frames, cp)
	if a.firstPushAt.IsZero() {
		a.firstPushAt = time.Now()
	}
	a.mu.Unlock()
	select {
	case a.pushCh <- cp:
	default:
	}
	return nil
}

func (a *recordingAudioSink) FinishTurn(epoch uint64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if epoch == a.epoch {
		a.finishCalls++
	}
}

func (a *recordingAudioSink) Interrupt(newEpoch uint64) error {
	a.mu.Lock()
	if newEpoch > a.epoch {
		a.epoch = newEpoch
	}
	a.interruptCalls++
	if a.firstIntAt.IsZero() {
		a.firstIntAt = time.Now()
	}
	a.mu.Unlock()
	select {
	case a.interruptCh <- newEpoch:
	default:
	}
	return nil
}

func (a *recordingAudioSink) PlayedDuration() time.Duration { return 0 }

func (a *recordingAudioSink) Snapshot() (frames [][]byte, begins, finishes, interrupts int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cp := make([][]byte, len(a.frames))
	for i, f := range a.frames {
		cp[i] = append([]byte(nil), f...)
	}
	return cp, a.beginCalls, a.finishCalls, a.interruptCalls
}

func TestVoiceGuardPureChatZeroLatencyPassThrough(t *testing.T) {
	pol := testPolicy(t, domain.SharePinnedDisplay, SandboxFlyerDisplayID, false)
	audio := newRecordingAudioSink(1)

	deltaCh := make(chan string, 4)
	releaseTurn := make(chan struct{})
	turnEmitted := make(chan struct{})
	prov := newStubProvider(func(_ context.Context, in realtime.TurnInput, emit func(realtime.Event)) error {
		emit(realtime.Event{Kind: realtime.EventTranscriptDelta, SessionID: in.SessionID, Epoch: in.Epoch, TurnID: in.TurnID, Text: "Hello!"})
		emit(realtime.Event{Kind: realtime.EventAudioDelta, SessionID: in.SessionID, Epoch: in.Epoch, TurnID: in.TurnID, AudioPCM16: make([]byte, 640)})
		go func() {
			defer close(turnEmitted)
			<-releaseTurn
			emit(realtime.Event{Kind: realtime.EventTurnComplete, SessionID: in.SessionID, Epoch: in.Epoch, TurnID: in.TurnID})
		}()
		return nil
	})

	var cb EngineCallbacks = Callbacks{
		OnTranscriptDelta: func(_ uint64, _, delta string) { deltaCh <- delta },
	}
	eng, err := NewTutorEngine(Options{
		Policy:    pol,
		Provider:  prov,
		Audio:     audio,
		Callbacks: cb,
	})
	if err != nil {
		t.Fatalf("NewTutorEngine: %v", err)
	}
	defer func() { _ = eng.Close() }()

	if err := eng.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, err := eng.SubmitTurn(context.Background(), TurnRequest{Text: "hi"}); err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}

	// Both transcript and audio MUST arrive immediately while turn is still open (0ms buffering).
	select {
	case d := <-deltaCh:
		if d != "Hello!" {
			t.Fatalf("unexpected delta %q", d)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("pure-chat transcript delta did not pass through immediately")
	}
	select {
	case f := <-audio.pushCh:
		if len(f) != 640 {
			t.Fatalf("unexpected PCM length %d", len(f))
		}
	case <-time.After(1 * time.Second):
		t.Fatal("pure-chat audio delta did not pass through immediately")
	}
	close(releaseTurn)
	<-turnEmitted
}

func TestVoiceGuardSpeculativeGateBlocksFalseClaimOnRejectFailUnknown(t *testing.T) {
	outcomes := []domain.Outcome{
		domain.OutcomeRejected,
		domain.OutcomeFailed,
		domain.OutcomeUnknown,
	}
	for _, out := range outcomes {
		t.Run(out.String(), func(t *testing.T) {
			pol := testPolicy(t, domain.SharePinnedDisplay, SandboxFlyerDisplayID, false)
			audio := newRecordingAudioSink(1)
			var mu sync.Mutex
			var deltas []string
			var doneTexts []string
			var notices []string
			turnDoneCh := make(chan string, 2)
			noticeCh := make(chan string, 4)

			var emitFn func(realtime.Event)
			var lastIn realtime.TurnInput
			readyCh := make(chan struct{}, 1)
			prov := newStubProvider(func(_ context.Context, in realtime.TurnInput, emit func(realtime.Event)) error {
				emitFn = emit
				lastIn = in
				readyCh <- struct{}{}
				return nil
			})

			eng, err := NewTutorEngine(Options{
				Policy:   pol,
				Provider: prov,
				Audio:    audio,
				Callbacks: Callbacks{
					OnTranscriptDelta: func(_ uint64, _, d string) {
						mu.Lock()
						deltas = append(deltas, d)
						mu.Unlock()
					},
					OnTranscriptDone: func(_ uint64, _, full string) {
						mu.Lock()
						doneTexts = append(doneTexts, full)
						mu.Unlock()
					},
					OnHonestActionNotice: func(txt string) {
						mu.Lock()
						notices = append(notices, txt)
						mu.Unlock()
						noticeCh <- txt
					},
					OnTurnComplete: func(_ uint64, tid string) { turnDoneCh <- tid },
				},
			})
			if err != nil {
				t.Fatalf("NewTutorEngine: %v", err)
			}
			defer func() { _ = eng.Close() }()

			if err := eng.Start(context.Background()); err != nil {
				t.Fatalf("Start: %v", err)
			}
			tid, err := eng.SubmitTurn(context.Background(), TurnRequest{Text: "delete item"})
			if err != nil {
				t.Fatalf("SubmitTurn: %v", err)
			}
			<-readyCh

			// Begin two pending actions so speculative "done!" output MUST be held.
			eng.BeginPendingAction(pol.SessionID(), 1, "act-1")
			eng.BeginPendingAction(pol.SessionID(), 1, "act-2")

			emitFn(realtime.Event{Kind: realtime.EventTranscriptDelta, SessionID: lastIn.SessionID, Epoch: 1, TurnID: tid, Text: "All done!"})
			emitFn(realtime.Event{Kind: realtime.EventAudioDelta, SessionID: lastIn.SessionID, Epoch: 1, TurnID: tid, AudioPCM16: make([]byte, 640)})
			emitFn(realtime.Event{Kind: realtime.EventTranscriptDone, SessionID: lastIn.SessionID, Epoch: 1, TurnID: tid, Text: "All done!"})
			emitFn(realtime.Event{Kind: realtime.EventAudioDone, SessionID: lastIn.SessionID, Epoch: 1, TurnID: tid})
			emitFn(realtime.Event{Kind: realtime.EventTurnComplete, SessionID: lastIn.SessionID, Epoch: 1, TurnID: tid})

			// Wait briefly for event pump to ingest & buffer all speculative events.
			deadline := time.Now().Add(500 * time.Millisecond)
			for time.Now().Before(deadline) {
				frames, _, _ := eng.SpeculativeBufferStats()
				if frames == 1 {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			if frames, _, _ := eng.SpeculativeBufferStats(); frames != 1 {
				t.Fatalf("expected 1 buffered speculative frame before resolution, got %d", frames)
			}

			// First action fails/rejects/unknown -> discard immediately, emit notice once, mark awaiting fresh input.
			eng.ResolvePendingAction(pol.SessionID(), 1, domain.ActionResult{
				ActionID: "act-1", Epoch: 1, Outcome: out,
			}, "Action could not be completed.")

			// Second action also fails and later speculative text arrives -> MUST NOT emit a second notice or leak text!
			eng.ResolvePendingAction(pol.SessionID(), 1, domain.ActionResult{
				ActionID: "act-2", Epoch: 1, Outcome: domain.OutcomeFailed,
			}, "Second failure should be suppressed.")
			emitFn(realtime.Event{Kind: realtime.EventTranscriptDelta, SessionID: lastIn.SessionID, Epoch: 1, TurnID: tid, Text: "Definitely done!"})

			select {
			case <-turnDoneCh:
			case <-time.After(1 * time.Second):
				t.Fatal("timed out waiting for failed turn completion")
			}
			select {
			case n := <-noticeCh:
				if n != "Action could not be completed." {
					t.Fatalf("unexpected honest notice %q", n)
				}
			case <-time.After(1 * time.Second):
				t.Fatal("timed out waiting for honest failure notice")
			}
			// Allow callback worker to drain any accidental extra callbacks.
			time.Sleep(30 * time.Millisecond)

			if !eng.AwaitingFreshUserInput() {
				t.Fatal("expected AwaitingFreshUserInput() == true after failed action")
			}
			mu.Lock()
			if len(deltas) != 0 || len(doneTexts) != 0 {
				t.Fatalf("speculative false-claim leaked! deltas=%v doneTexts=%v", deltas, doneTexts)
			}
			if len(notices) != 1 {
				t.Fatalf("expected exactly 1 honest failure notice, got %v", notices)
			}
			mu.Unlock()
			if frames, _, _, _ := audio.Snapshot(); len(frames) != 0 {
				t.Fatalf("speculative audio leaked! frames=%d", len(frames))
			}

			// A fresh user utterance clears AwaitingFreshUserInput.
			if _, err := eng.SubmitTurn(context.Background(), TurnRequest{Text: "try something else"}); err != nil {
				t.Fatalf("fresh SubmitTurn failed: %v", err)
			}
			if eng.AwaitingFreshUserInput() {
				t.Fatal("fresh user turn must clear AwaitingFreshUserInput")
			}
		})
	}
}

func TestVoiceGuardSpeculativeGateFlushesOnVerifiedAndOverflowSafe(t *testing.T) {
	pol := testPolicy(t, domain.SharePinnedDisplay, SandboxFlyerDisplayID, false)
	audio := newRecordingAudioSink(1)

	var mu sync.Mutex
	var gotDeltas []string
	var gotDone string
	turnDoneCh := make(chan struct{}, 2)

	var emitFn func(realtime.Event)
	readyCh := make(chan struct{}, 1)
	prov := newStubProvider(func(_ context.Context, in realtime.TurnInput, emit func(realtime.Event)) error {
		emitFn = emit
		readyCh <- struct{}{}
		return nil
	})

	eng, err := NewTutorEngine(Options{
		Policy:   pol,
		Provider: prov,
		Audio:    audio,
		Callbacks: Callbacks{
			OnTranscriptDelta: func(_ uint64, _, d string) {
				mu.Lock()
				gotDeltas = append(gotDeltas, d)
				mu.Unlock()
			},
			OnTranscriptDone: func(_ uint64, _, full string) {
				mu.Lock()
				gotDone = full
				mu.Unlock()
			},
			OnTurnComplete: func(uint64, string) { turnDoneCh <- struct{}{} },
		},
	})
	if err != nil {
		t.Fatalf("NewTutorEngine: %v", err)
	}
	defer func() { _ = eng.Close() }()

	if err := eng.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	tid, err := eng.SubmitTurn(context.Background(), TurnRequest{Text: "run approval action"})
	if err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}
	<-readyCh

	eng.BeginPendingAction(pol.SessionID(), 1, "act-a")
	eng.BeginPendingAction(pol.SessionID(), 1, "act-b")

	emitFn(realtime.Event{Kind: realtime.EventTranscriptDelta, SessionID: pol.SessionID(), Epoch: 1, TurnID: tid, Text: "Step "})
	emitFn(realtime.Event{Kind: realtime.EventTranscriptDelta, SessionID: pol.SessionID(), Epoch: 1, TurnID: tid, Text: "complete."})
	// Simulate long approval dialog (>2.5s): push 140 frames of 640 bytes each.
	for i := 0; i < 140; i++ {
		frame := make([]byte, 640)
		frame[0] = byte(i)
		frame[1] = 0x11
		emitFn(realtime.Event{Kind: realtime.EventAudioDelta, SessionID: pol.SessionID(), Epoch: 1, TurnID: tid, AudioPCM16: frame})
	}
	emitFn(realtime.Event{Kind: realtime.EventTranscriptDone, SessionID: pol.SessionID(), Epoch: 1, TurnID: tid, Text: "Step complete."})
	emitFn(realtime.Event{Kind: realtime.EventAudioDone, SessionID: pol.SessionID(), Epoch: 1, TurnID: tid})
	emitFn(realtime.Event{Kind: realtime.EventTurnComplete, SessionID: pol.SessionID(), Epoch: 1, TurnID: tid})

	deadline := time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) {
		frames, _, ovf := eng.SpeculativeBufferStats()
		if frames == MaxSpeculativeAudioFrames && ovf {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	frames, totalBytes, ovf := eng.SpeculativeBufferStats()
	if frames != MaxSpeculativeAudioFrames || totalBytes > MaxSpeculativeAudioBytes || !ovf {
		t.Fatalf("expected capped overflowed buffer (frames=%d bytes=%d ovf=%v)", frames, totalBytes, ovf)
	}

	// Resolving only act-a must NOT flush yet while act-b is pending.
	eng.ResolvePendingAction(pol.SessionID(), 1, domain.ActionResult{ActionID: "act-a", Epoch: 1, Outcome: domain.OutcomeSubmitted}, "")
	time.Sleep(25 * time.Millisecond)
	if gotFrames, _, _, _ := audio.Snapshot(); len(gotFrames) != 0 {
		t.Fatalf("must not flush before all pending actions resolve, got %d frames", len(gotFrames))
	}

	// Resolving act-b flushes deltas + intact frame-aligned PCM + done + turnComplete in order!
	eng.ResolvePendingAction(pol.SessionID(), 1, domain.ActionResult{ActionID: "act-b", Epoch: 1, Outcome: domain.OutcomeVerified}, "")
	select {
	case <-turnDoneCh:
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for flushed TurnComplete")
	}

	mu.Lock()
	if strings.Join(gotDeltas, "") != "Step complete." || gotDone != "Step complete." {
		t.Fatalf("unexpected flushed transcript: deltas=%v done=%q", gotDeltas, gotDone)
	}
	mu.Unlock()
	flushedFrames, begins, finishes, _ := audio.Snapshot()
	if len(flushedFrames) != MaxSpeculativeAudioFrames || begins != 1 || finishes != 1 {
		t.Fatalf("unexpected flushed audio stats: len=%d begins=%d finishes=%d", len(flushedFrames), begins, finishes)
	}
	for i, f := range flushedFrames {
		if len(f) != 640 || f[0] != byte(i) || f[1] != 0x11 {
			t.Fatalf("frame %d corrupted or split: len=%d head=%v", i, len(f), f[:2])
		}
	}

	// Also verify byte-cap (256 KiB) with large chunks (32 KiB x 10 = 320 KiB -> capped at 8 chunks = 256 KiB).
	tid2, err := eng.SubmitTurn(context.Background(), TurnRequest{Text: "byte cap test"})
	if err != nil {
		t.Fatalf("SubmitTurn(2): %v", err)
	}
	eng.BeginPendingAction(pol.SessionID(), 1, "act-big")
	for i := 0; i < 10; i++ {
		big := make([]byte, 32*1024)
		emitFn(realtime.Event{Kind: realtime.EventAudioDelta, SessionID: pol.SessionID(), Epoch: 1, TurnID: tid2, AudioPCM16: big})
	}
	deadline = time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) {
		_, b, ovf2 := eng.SpeculativeBufferStats()
		if b == MaxSpeculativeAudioBytes && ovf2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	f2, b2, ovf2 := eng.SpeculativeBufferStats()
	if f2 != 8 || b2 != MaxSpeculativeAudioBytes || !ovf2 {
		t.Fatalf("expected 8x32KiB byte cap pause, got frames=%d bytes=%d ovf=%v", f2, b2, ovf2)
	}
	// TurnComplete with zero pending actions must flush cleanly without deadlocking.
	eng.ResolvePendingAction(pol.SessionID(), 1, domain.ActionResult{ActionID: "act-big", Epoch: 1, Outcome: domain.OutcomeVerified}, "")
	emitFn(realtime.Event{Kind: realtime.EventTurnComplete, SessionID: pol.SessionID(), Epoch: 1, TurnID: tid2})
	select {
	case <-turnDoneCh:
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for byte-cap TurnComplete")
	}
}

func TestVoiceGuardAnnotationFailureAndToolCancelDiscardSpeculativeOutput(t *testing.T) {
	pol := testPolicy(t, domain.SharePinnedDisplay, SandboxFlyerDisplayID, false)
	audio := newRecordingAudioSink(1)
	noticeCh := make(chan string, 4)
	var mu sync.Mutex
	var leaked []string

	var emitFn func(realtime.Event)
	readyCh := make(chan struct{}, 1)
	prov := newStubProvider(func(_ context.Context, in realtime.TurnInput, emit func(realtime.Event)) error {
		emitFn = emit
		readyCh <- struct{}{}
		return nil
	})

	eng, err := NewTutorEngine(Options{
		Policy:   pol,
		Provider: prov,
		Audio:    audio,
		Callbacks: Callbacks{
			OnTranscriptDelta: func(_ uint64, _, d string) {
				mu.Lock()
				leaked = append(leaked, d)
				mu.Unlock()
			},
			OnHonestActionNotice: func(txt string) { noticeCh <- txt },
		},
	})
	if err != nil {
		t.Fatalf("NewTutorEngine: %v", err)
	}
	defer func() { _ = eng.Close() }()

	if err := eng.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	tid, err := eng.SubmitTurn(context.Background(), TurnRequest{Text: "draw box"})
	if err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}
	<-readyCh

	eng.BeginPendingAnnotation(pol.SessionID(), 1, "ann-call-1")
	emitFn(realtime.Event{Kind: realtime.EventTranscriptDelta, SessionID: pol.SessionID(), Epoch: 1, TurnID: tid, Text: "Circled it!"})
	emitFn(realtime.Event{Kind: realtime.EventAudioDelta, SessionID: pol.SessionID(), Epoch: 1, TurnID: tid, AudioPCM16: make([]byte, 640)})
	// Annotation fails (no overlay registered -> overlay_unavailable).
	emitFn(realtime.Event{
		Kind:       realtime.EventAnnotationBatch,
		SessionID:  pol.SessionID(),
		Epoch:      1,
		TurnID:     tid,
		ToolCallID: "ann-call-1",
		AnnotationEnv: dsl.AnnotationEnvelope{
			SessionID: pol.SessionID(), Epoch: 1, TurnID: tid,
			ObservationID: "obs-1", DisplayRevision: 1, TargetRevision: 1,
			TileID: SandboxFlyerDisplayID, Space: dsl.SpaceTileNorm,
		},
		Annotations: []dsl.AnnotationCommand{
			{Op: dsl.AnnotCircle, ID: "c1", Points: []domain.Point{{X: 500, Y: 500}}, Radius: 30},
		},
	})

	select {
	case n := <-noticeCh:
		if !strings.Contains(n, "overlay_unavailable") {
			t.Fatalf("unexpected annotation failure notice %q", n)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for annotation failure honest notice")
	}
	if !eng.AwaitingFreshUserInput() {
		t.Fatal("expected AwaitingFreshUserInput() == true after annotation failure")
	}
	mu.Lock()
	if len(leaked) != 0 {
		t.Fatalf("speculative transcript leaked on annotation failure: %v", leaked)
	}
	mu.Unlock()
	if frames, _, _, _ := audio.Snapshot(); len(frames) != 0 {
		t.Fatalf("speculative audio leaked on annotation failure: %d", len(frames))
	}
}

func TestVoiceGuardBackchannelDuckResumeStopUnderLockContentionAndCJKRevisionSteering(t *testing.T) {
	pol := testPolicy(t, domain.SharePinnedDisplay, SandboxFlyerDisplayID, false)
	audio := newRecordingAudioSink(1)

	type duckEvt struct {
		ducked bool
		gain   float32
	}
	duckCh := make(chan duckEvt, 16)
	readyCh := make(chan struct{}, 1)
	prov := newStubProvider(func(_ context.Context, in realtime.TurnInput, emit func(realtime.Event)) error {
		readyCh <- struct{}{}
		return nil
	})

	eng, err := NewTutorEngine(Options{
		Policy:   pol,
		Provider: prov,
		Audio:    audio,
		Callbacks: Callbacks{
			OnAudioDuck: func(ducked bool, gain float32) {
				duckCh <- duckEvt{ducked: ducked, gain: gain}
			},
		},
	})
	if err != nil {
		t.Fatalf("NewTutorEngine: %v", err)
	}
	defer func() { _ = eng.Close() }()

	if err := eng.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, err := eng.SubmitTurn(context.Background(), TurnRequest{Text: "explain export"}); err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}
	<-readyCh

	// Engage pending action so HandleSpeechOnset ducks to 0.15 without cancelling.
	eng.BeginPendingAction(pol.SessionID(), 1, "act-keep")
	tok := eng.HandleSpeechOnset()
	if tok == 0 {
		t.Fatal("expected non-zero onset token while action is pending")
	}
	select {
	case d := <-duckCh:
		if !d.ducked || d.gain != AudioDuckGain {
			t.Fatalf("expected duck(true, 0.15), got %+v", d)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for duck callback")
	}

	// Short backchannel "嗯" / "好的" MUST release onset, restore gain 1.0, and NOT cancel reply or task!
	decBC := eng.EvaluateUserUtterance("嗯", true, MomentBothSpeaking)
	if decBC.Action != TurnIgnoreBackchannel {
		t.Fatalf("expected TurnIgnoreBackchannel for 嗯, got %+v", decBC)
	}
	select {
	case d := <-duckCh:
		if d.ducked || d.gain != AudioFullGain {
			t.Fatalf("expected restore(false, 1.0), got %+v", d)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for duck restore callback")
	}
	if !eng.HasPendingActions() || eng.Phase() != control.SessionPhaseActive {
		t.Fatalf("backchannel must not interrupt pending task or active session: pending=%v phase=%v", eng.HasPendingActions(), eng.Phase())
	}

	// Negated stop phrase "不要停止" MUST NOT stop session!
	decNeg := eng.EvaluateUserUtterance("不要停止", true, MomentBothSpeaking)
	if decNeg.ReasonCode == "standalone_stop" || eng.Phase() != control.SessionPhaseActive {
		t.Fatalf("negated phrase must not trigger standalone stop: dec=%+v phase=%v", decNeg, eng.Phase())
	}

	// CJK revision cue partial -> hold; final -> enqueue structured steering note preserving URL!
	rawRev := "不对，改成打开 https://dive.makeup/docs"
	decPartial := eng.EvaluateUserUtterance(rawRev, false, MomentBothSpeaking)
	if decPartial.Action != TurnHoldForContinuation || !decPartial.HasRevisionCue {
		t.Fatalf("expected hold with revision cue on partial, got %+v", decPartial)
	}
	decFinal := eng.EvaluateUserUtterance(rawRev, true, MomentBothSpeaking)
	if !decFinal.HasRevisionCue || !decFinal.SteeringQueued || decFinal.RevisedInstruction != "改成打开 https://dive.makeup/docs" {
		t.Fatalf("expected revision steering queued, got %+v", decFinal)
	}
	notes := eng.DrainSteering()
	if len(notes) != 1 || notes[0].RawText != rawRev || !notes[0].PreserveCompleted || !strings.Contains(notes[0].Text, "https://dive.makeup/docs") {
		t.Fatalf("unexpected steering note: %+v", notes)
	}

	// Standalone stop "停止" MUST execute atomic wait-free mute/abort in <15ms even while eng.mu is locked!
	_ = eng.HandleSpeechOnset()
	eng.mu.Lock()
	start := time.Now()
	decStop := eng.EvaluateUserUtterance("停止", true, MomentBothSpeaking)
	elapsed := time.Since(start)
	if elapsed >= 15*time.Millisecond {
		eng.mu.Unlock()
		t.Fatalf("standalone stop exceeded 15ms under lock contention: %v", elapsed)
	}
	if decStop.Action != TurnInterruptAssistant || decStop.ReasonCode != "standalone_stop" {
		eng.mu.Unlock()
		t.Fatalf("unexpected stop decision: %+v", decStop)
	}
	select {
	case <-audio.interruptCh:
	default:
		eng.mu.Unlock()
		t.Fatal("expected immediate audio.Interrupt BEFORE mutex unlock")
	}
	if eng.onsetGuard.IsLocked() {
		eng.mu.Unlock()
		t.Fatal("expected OnsetGuard cleared immediately BEFORE mutex unlock")
	}
	// Hold lock slightly longer, then unlock and confirm async InterruptReply completes cleanly.
	time.Sleep(25 * time.Millisecond)
	eng.mu.Unlock()

	deadline := time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) {
		if eng.Phase() == control.SessionPhasePaused {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("expected session phase to reach Paused after contended standalone stop, got %v", eng.Phase())
}

func TestVoiceGuardWatchdogDuckRestoreEchoStackAndStopRestore(t *testing.T) {
	pol := testPolicy(t, domain.SharePinnedDisplay, SandboxFlyerDisplayID, false)
	audio := newRecordingAudioSink(1)

	type duckEvt struct {
		ducked bool
		gain   float32
	}
	duckCh := make(chan duckEvt, 16)
	readyCh := make(chan struct{}, 1)
	prov := newStubProvider(func(_ context.Context, in realtime.TurnInput, emit func(realtime.Event)) error {
		readyCh <- struct{}{}
		return nil
	})

	eng, err := NewTutorEngine(Options{
		Policy:   pol,
		Provider: prov,
		Audio:    audio,
		Callbacks: Callbacks{
			OnAudioDuck: func(ducked bool, gain float32) {
				duckCh <- duckEvt{ducked: ducked, gain: gain}
			},
		},
	})
	if err != nil {
		t.Fatalf("NewTutorEngine: %v", err)
	}
	defer func() { _ = eng.Close() }()

	// Use short watchdog for deterministic timer auto-restore test.
	eng.onsetGuard = speech.NewOnsetGuard(80 * time.Millisecond)

	if err := eng.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, err := eng.SubmitTurn(context.Background(), TurnRequest{Text: "watch"}); err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}
	<-readyCh

	eng.BeginPendingAction(pol.SessionID(), 1, "act-wd")

	// 1. Watchdog auto-restores audio ducking when no transcript/release arrives.
	tok1 := eng.HandleSpeechOnset()
	if tok1 == 0 || !eng.IsOnsetLocked() {
		t.Fatalf("expected active onset lock after HandleSpeechOnset, tok=%d locked=%v", tok1, eng.IsOnsetLocked())
	}
	if d := <-duckCh; !d.ducked || d.gain != AudioDuckGain {
		t.Fatalf("expected duck(true, 0.15), got %+v", d)
	}
	select {
	case d := <-duckCh:
		if d.ducked || d.gain != AudioFullGain {
			t.Fatalf("expected watchdog restore(false, 1.0), got %+v", d)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for watchdog auto-restore")
	}
	if eng.IsOnsetLocked() || eng.activeOnsetToken.Load() != 0 {
		t.Fatalf("expected onset unlocked after watchdog fire, locked=%v tok=%d", eng.IsOnsetLocked(), eng.activeOnsetToken.Load())
	}

	// 2. Stacked echo discard updates activeOnsetToken to remaining prior token, then restores on final discard.
	tokA := eng.HandleSpeechOnset()
	tokB := eng.HandleSpeechOnset()
	if d := <-duckCh; !d.ducked || d.gain != AudioDuckGain {
		t.Fatalf("expected duck(true, 0.15) for stacked onset, got %+v", d)
	}
	if !eng.DiscardEchoOnset(tokB) {
		t.Fatal("expected DiscardEchoOnset(tokB) to succeed")
	}
	if eng.activeOnsetToken.Load() != tokA || !eng.IsOnsetLocked() {
		t.Fatalf("expected activeOnsetToken restored to %d, got %d (locked=%v)", tokA, eng.activeOnsetToken.Load(), eng.IsOnsetLocked())
	}
	if !eng.DiscardEchoOnset(tokA) {
		t.Fatal("expected DiscardEchoOnset(tokA) to succeed")
	}
	select {
	case d := <-duckCh:
		if d.ducked || d.gain != AudioFullGain {
			t.Fatalf("expected restore(false, 1.0) after discarding last token, got %+v", d)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for duck restore after discarding tokA")
	}

	// 3. InterruptReply while ducked MUST emit OnAudioDuck(false, AudioFullGain).
	eng.BeginPendingAction(pol.SessionID(), 1, "act-stop")
	if tok := eng.HandleSpeechOnset(); tok == 0 {
		t.Fatal("expected onset token before InterruptReply")
	}
	if d := <-duckCh; !d.ducked || d.gain != AudioDuckGain {
		t.Fatalf("expected duck(true, 0.15) before InterruptReply, got %+v", d)
	}
	eng.InterruptReply(control.StopSourceDoubleEsc, "esc")
	select {
	case d := <-duckCh:
		if d.ducked || d.gain != AudioFullGain {
			t.Fatalf("expected restore(false, 1.0) on InterruptReply, got %+v", d)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for duck restore on InterruptReply")
	}
}
