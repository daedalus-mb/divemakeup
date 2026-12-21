package tutor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

type fakeOverlaySink struct {
	mu        sync.Mutex
	epoch     uint64
	dispRev   uint64
	targetRev uint64
	geoms     map[string]OverlayGeometry
	applied   map[string][]dsl.AnnotationCommand
	clears    int
}

func newFakeOverlaySink(epoch, dispRev, targetRev uint64, geoms ...OverlayGeometry) *fakeOverlaySink {
	m := make(map[string]OverlayGeometry, len(geoms))
	for _, g := range geoms {
		if g.GeometryRevision == 0 {
			g.GeometryRevision = dispRev
		}
		m[g.DisplayID] = g
	}
	return &fakeOverlaySink{
		epoch:     epoch,
		dispRev:   dispRev,
		targetRev: targetRev,
		geoms:     m,
		applied:   make(map[string][]dsl.AnnotationCommand),
	}
}

func (s *fakeOverlaySink) CurrentRevisions() (uint64, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dispRev, s.targetRev
}

func (s *fakeOverlaySink) SetRevisions(dispRev, targetRev uint64) {
	s.mu.Lock()
	s.dispRev = dispRev
	s.targetRev = targetRev
	for id, g := range s.geoms {
		g.GeometryRevision = dispRev
		s.geoms[id] = g
	}
	s.mu.Unlock()
}

func (s *fakeOverlaySink) DisplayOverlayGeometry(displayID string) (OverlayGeometry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.geoms[displayID]
	return g, ok
}

func (s *fakeOverlaySink) ApplyBatch(epoch, expectedDisplayRev, expectedTargetRev uint64, items []OverlayBatchItem) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if epoch != s.epoch {
		return errors.New("stale overlay epoch")
	}
	if expectedDisplayRev != s.dispRev || expectedTargetRev != s.targetRev {
		return errors.New("stale overlay revisions")
	}
	for _, it := range items {
		if it.Command.Op == dsl.AnnotClear {
			s.applied[it.DisplayID] = nil
			continue
		}
		s.applied[it.DisplayID] = append(s.applied[it.DisplayID], it.Command)
	}
	return nil
}

func (s *fakeOverlaySink) ClearAll(newEpoch uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if newEpoch < s.epoch {
		return
	}
	if newEpoch > s.epoch {
		s.epoch = newEpoch
	}
	s.applied = make(map[string][]dsl.AnnotationCommand)
	s.clears++
}

func (s *fakeOverlaySink) Items(displayID string) []dsl.AnnotationCommand {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]dsl.AnnotationCommand, len(s.applied[displayID]))
	copy(out, s.applied[displayID])
	return out
}

type fakeAudioSink struct {
	mu          sync.Mutex
	epoch       uint64
	turnEnded   bool
	beginCalls  int
	chunks      int
	finished    int
	interrupts  int
	played      time.Duration
	stalePushes int
}

func (a *fakeAudioSink) BeginTurn(epoch uint64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if epoch != a.epoch {
		return errors.New("stale audio epoch")
	}
	a.turnEnded = false
	a.beginCalls++
	return nil
}

func (a *fakeAudioSink) PushPCM16(epoch uint64, pcm16 []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if epoch != a.epoch {
		a.stalePushes++
		return errors.New("stale audio epoch")
	}
	if a.turnEnded {
		return errors.New("turn already ended")
	}
	if len(pcm16) > 0 {
		a.chunks++
	}
	return nil
}

func (a *fakeAudioSink) FinishTurn(epoch uint64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if epoch == a.epoch {
		a.turnEnded = true
		a.finished++
	}
}

func (a *fakeAudioSink) Interrupt(newEpoch uint64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if newEpoch > a.epoch {
		a.epoch = newEpoch
	}
	a.turnEnded = false
	a.interrupts++
	return nil
}

func (a *fakeAudioSink) PlayedDuration() time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.played
}

func (a *fakeAudioSink) Stats() (chunks, finished, interrupts, stale int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.chunks, a.finished, a.interrupts, a.stalePushes
}

type fakeExclusionHealth struct {
	allowed atomic.Bool
}

func (f *fakeExclusionHealth) CanUpload() bool { return f.allowed.Load() }

type stubProvider struct {
	name      string
	events    chan realtime.Event
	onConnect func(ctx context.Context, pol config.SessionPolicy) error
	onSubmit  func(ctx context.Context, in realtime.TurnInput, emit func(realtime.Event)) error
	mu        sync.Mutex
	cancelled []uint64
	closed    bool
	closeOnce sync.Once
}

func newStubProvider(onSubmit func(ctx context.Context, in realtime.TurnInput, emit func(realtime.Event)) error) *stubProvider {
	return &stubProvider{
		name:     string(config.ProviderMock),
		events:   make(chan realtime.Event, 64),
		onSubmit: onSubmit,
	}
}

func (p *stubProvider) Name() string { return p.name }
func (p *stubProvider) Capabilities() realtime.ProviderCapabilities {
	return realtime.ProviderCapabilities{
		SupportsOnDemandTurnImage:     true,
		SupportsAudioInput:            true,
		SupportsAudioOutput:           true,
		SupportsStructuredAnnotations: true,
		MaxImageBase64Bytes:           256 * 1024,
		TargetMicSampleRate:           16000,
		OutputSampleRate:              24000,
	}
}
func (p *stubProvider) Connect(ctx context.Context, pol config.SessionPolicy) error {
	if p.onConnect != nil {
		return p.onConnect(ctx, pol)
	}
	return nil
}
func (p *stubProvider) SubmitTurn(ctx context.Context, in realtime.TurnInput) error {
	if p.onSubmit != nil {
		return p.onSubmit(ctx, in, func(ev realtime.Event) {
			p.mu.Lock()
			closed := p.closed
			p.mu.Unlock()
			if !closed {
				p.events <- ev
			}
		})
	}
	return nil
}
func (p *stubProvider) CancelTurn(_ context.Context, prevEpoch, _ uint64) error {
	p.mu.Lock()
	p.cancelled = append(p.cancelled, prevEpoch)
	p.mu.Unlock()
	return nil
}
func (p *stubProvider) Events() <-chan realtime.Event { return p.events }
func (p *stubProvider) Close() error {
	p.closeOnce.Do(func() {
		p.mu.Lock()
		p.closed = true
		p.mu.Unlock()
		close(p.events)
	})
	return nil
}

func testPolicy(t *testing.T, shareMode domain.ShareMode, pinnedDisplay string, micAllowed bool) config.SessionPolicy {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderMock
	cfg.Share.DefaultShareMode = shareMode
	cfg.Audio.MicEnabled = micAllowed
	if shareMode == domain.ShareExplicitDisplays && pinnedDisplay != "" {
		cfg.Share.AuthorizedDisplayIDs = []string{pinnedDisplay}
	}
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-tutor-test",
		Epoch:           1,
		PinnedDisplayID: pinnedDisplay,
		MicAllowed:      micAllowed,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy failed: %v", err)
	}
	return pol
}

func encodeSolidJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 120, G: 130, B: 140, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 70}); err != nil {
		t.Fatalf("encodeSolidJPEG failed: %v", err)
	}
	return buf.Bytes()
}

func TestTutorEngineProjectionAccuracyAcrossMacOSWorkAreaWindowsDPIAndRotations(t *testing.T) {
	// Scenario A: macOS Retina 2.0x + WorkArea inset Y=25 + downscaled 960x540 JPEG.
	pol := testPolicy(t, domain.SharePinnedDisplay, SandboxFlyerDisplayID, false)
	macInset := domain.Point{X: 0, Y: 25}
	obs, err := BuildFlyerSyntheticObservation(FlyerObservationOptions{
		ObservationID:   "obs-mac-retina",
		SessionID:       pol.SessionID(),
		Epoch:           1,
		DisplayRevision: 1,
		TargetRevision:  1,
		ScaleFactor:     2.0,
		OverlayInset:    macInset,
		EncodedWidth:    960,
		EncodedHeight:   540,
	})
	if err != nil {
		t.Fatalf("BuildFlyerSyntheticObservation failed: %v", err)
	}

	ov := newFakeOverlaySink(1, 1, 1, OverlayGeometry{
		DisplayID:        SandboxFlyerDisplayID,
		LogicalSize:      domain.Size{Width: SandboxFlyerWidth, Height: SandboxFlyerHeight},
		OverlayInset:     macInset,
		GeometryRevision: 1,
	})
	doneCh := make(chan struct{}, 1)

	prov := newStubProvider(func(_ context.Context, in realtime.TurnInput, emit func(realtime.Event)) error {
		emit(realtime.Event{
			Kind:      realtime.EventAnnotationBatch,
			SessionID: in.SessionID,
			Epoch:     in.Epoch,
			TurnID:    in.TurnID,
			AnnotationEnv: dsl.AnnotationEnvelope{
				SessionID:       in.SessionID,
				Epoch:           in.Epoch,
				TurnID:          in.TurnID,
				ObservationID:   in.Observation.ObservationID,
				DisplayRevision: 1,
				TargetRevision:  1,
				TileID:          SandboxFlyerDisplayID,
				Space:           dsl.SpaceFramePx,
			},
			Annotations: []dsl.AnnotationCommand{
				{Op: dsl.AnnotCircle, ID: "mac-frame-circle", Points: []domain.Point{{X: 480, Y: 270}}, Radius: 30, Color: "blue"},
			},
		})
		emit(realtime.Event{
			Kind:      realtime.EventAnnotationBatch,
			SessionID: in.SessionID,
			Epoch:     in.Epoch,
			TurnID:    in.TurnID,
			AnnotationEnv: dsl.AnnotationEnvelope{
				SessionID:       in.SessionID,
				Epoch:           in.Epoch,
				TurnID:          in.TurnID,
				ObservationID:   in.Observation.ObservationID,
				DisplayRevision: 1,
				TargetRevision:  1,
				TileID:          SandboxFlyerDisplayID,
				Space:           dsl.SpaceTileNorm,
			},
			Annotations: []dsl.AnnotationCommand{
				{Op: dsl.AnnotRect, ID: "mac-norm-rect", Points: []domain.Point{{X: 500, Y: 250}, {X: 1000, Y: 1000}}, Color: "green"},
			},
		})
		emit(realtime.Event{Kind: realtime.EventTurnComplete, SessionID: in.SessionID, Epoch: in.Epoch, TurnID: in.TurnID})
		return nil
	})

	eng, err := NewTutorEngine(Options{
		Policy:   pol,
		Provider: prov,
		Overlay:  ov,
		Callbacks: Callbacks{
			OnTurnComplete: func(_ uint64, _ string) { doneCh <- struct{}{} },
		},
	})
	if err != nil {
		t.Fatalf("NewTutorEngine failed: %v", err)
	}
	defer func() { _ = eng.Close() }()

	if err := eng.Start(context.Background()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if _, err := eng.SubmitTurn(context.Background(), TurnRequest{Text: "check macOS projection", Observation: &obs, ObservationSource: SourceOfflineSandbox}); err != nil {
		t.Fatalf("SubmitTurn failed: %v", err)
	}
	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for macOS TurnComplete")
	}

	items := ov.Items(SandboxFlyerDisplayID)
	if len(items) != 2 {
		t.Fatalf("expected 2 projected annotations, got %d", len(items))
	}
	if math.Abs(items[0].Points[0].X-640) > 0.01 || math.Abs(items[0].Points[0].Y-335) > 0.01 || math.Abs(items[0].Radius-40) > 0.01 {
		t.Fatalf("macOS WorkArea projection drift: got %+v", items[0])
	}
	if math.Abs(items[1].Points[0].X-640) > 0.01 || math.Abs(items[1].Points[0].Y-155) > 0.01 ||
		math.Abs(items[1].Points[1].X-1280) > 0.01 || math.Abs(items[1].Points[1].Y-695) > 0.01 {
		t.Fatalf("macOS SpaceTileNorm boundary projection drift: got %+v", items[1].Points)
	}

	// Scenario B: Windows 150% DPI + 90-degree rotation + Tile X=1920, W=1920 + nx=999.9999999999999 (Codex P2-04 & P2-10).
	winPol := testPolicy(t, domain.SharePinnedDisplay, "win-rot90", false)
	winOv := newFakeOverlaySink(1, 1, 1, OverlayGeometry{
		DisplayID:        "win-rot90",
		LogicalSize:      domain.Size{Width: 720, Height: 1280}, // 1080x1920 physical @ 1.5x DPI
		OverlayInset:     domain.Point{X: 0, Y: 0},
		GeometryRevision: 1,
	})
	winDone := make(chan struct{}, 1)
	winProv := newStubProvider(func(_ context.Context, in realtime.TurnInput, emit func(realtime.Event)) error {
		emit(realtime.Event{
			Kind:      realtime.EventAnnotationBatch,
			SessionID: in.SessionID,
			Epoch:     in.Epoch,
			TurnID:    in.TurnID,
			AnnotationEnv: dsl.AnnotationEnvelope{
				SessionID:       in.SessionID,
				Epoch:           in.Epoch,
				TurnID:          in.TurnID,
				ObservationID:   in.Observation.ObservationID,
				DisplayRevision: 1,
				TargetRevision:  1,
				TileID:          "win-rot90",
				Space:           dsl.SpaceTileNorm,
			},
			Annotations: []dsl.AnnotationCommand{
				// Near-1000 float64 edge case on offset tile X=1920, W=1920 (Codex P2-04).
				{Op: dsl.AnnotRect, ID: "win-edge", Points: []domain.Point{{X: 500, Y: 500}, {X: 999.9999999999999, Y: 999.9999999999999}}, Color: "cyan"},
			},
		})
		emit(realtime.Event{Kind: realtime.EventTurnComplete, SessionID: in.SessionID, Epoch: in.Epoch, TurnID: in.TurnID})
		return nil
	})
	winEng, err := NewTutorEngine(Options{
		Policy:   winPol,
		Provider: winProv,
		Overlay:  winOv,
		Callbacks: Callbacks{
			OnTurnComplete: func(_ uint64, _ string) { winDone <- struct{}{} },
		},
	})
	if err != nil {
		t.Fatalf("NewTutorEngine(win) failed: %v", err)
	}
	defer func() { _ = winEng.Close() }()
	_ = winEng.Start(context.Background())

	winObs := domain.ObservationSnapshot{
		ObservationID:   "obs-win-rot90",
		SessionID:       winPol.SessionID(),
		Epoch:           1,
		DisplayRevision: 1,
		TargetRevision:  1,
		CapturedAt:      time.Now(),
		Layout: domain.CompositionLayout{
			TopologyRevision: 1,
			EncodedSize:      domain.Size{Width: 3840, Height: 1280},
			Tiles: []domain.DisplayTransform{
				{
					DisplayID:          "win-rot90",
					Authorized:         true,
					IsPrimaryActive:    true,
					TileRect:           domain.Rect{X: 1920, Y: 0, Width: 1920, Height: 1280},
					UnrotatedPanelSize: domain.Size{Width: 1920, Height: 1080},
					CropRect:           domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
					PhysicalBounds:     domain.Rect{X: 2560, Y: 0, Width: 1080, Height: 1920},
					LogicalBounds:      domain.Rect{X: 1706.67, Y: 0, Width: 720, Height: 1280},
					ScaleFactor:        1.5,
					RotationDegrees:    90,
				},
			},
		},
		EncodedJPEG: encodeSolidJPEG(t, 3840, 1280),
	}
	if _, err := winEng.SubmitTurn(context.Background(), TurnRequest{Text: "check win 150% rot90", Observation: &winObs, ObservationSource: SourceOfflineSandbox}); err != nil {
		t.Fatalf("SubmitTurn(win) failed: %v", err)
	}
	select {
	case <-winDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Windows DPI TurnComplete")
	}
	winItems := winOv.Items("win-rot90")
	if len(winItems) != 1 {
		t.Fatalf("expected 1 projected Windows rot90 annotation, got %d", len(winItems))
	}
	if math.Abs(winItems[0].Points[0].X-360) > 0.01 || math.Abs(winItems[0].Points[0].Y-640) > 0.01 ||
		math.Abs(winItems[0].Points[1].X-720) > 0.01 || math.Abs(winItems[0].Points[1].Y-1280) > 0.01 {
		t.Fatalf("Windows 150%% DPI rot90 projection drift: got %+v", winItems[0].Points)
	}
}

// Regression for Codex P0-01 & P1-01: SafetyStop during Start()/Connect() MUST NEVER resurrect session or deadlock Close().
func TestTutorEngineStartCannotResurrectSafetyStoppedSession(t *testing.T) {
	pol := testPolicy(t, domain.SharePinnedDisplay, SandboxFlyerDisplayID, false)
	connectEntered := make(chan struct{})
	releaseConnect := make(chan struct{})

	prov := newStubProvider(nil)
	prov.onConnect = func(_ context.Context, _ config.SessionPolicy) error {
		close(connectEntered)
		<-releaseConnect
		return nil
	}

	eng, err := NewTutorEngine(Options{Policy: pol, Provider: prov})
	if err != nil {
		t.Fatalf("NewTutorEngine failed: %v", err)
	}
	defer func() { _ = eng.Close() }()

	startErrCh := make(chan error, 1)
	go func() {
		startErrCh <- eng.Start(context.Background())
	}()
	<-connectEntered

	// Trigger SafetyStop while Connect() is in flight!
	rep := eng.SafetyStop(control.StopSourceSensitiveWindow, "password manager focused during start")
	if rep.ResultPhase != control.SessionPhaseStoppedForSafety {
		t.Fatalf("expected StoppedForSafety, got %s", rep.ResultPhase)
	}
	close(releaseConnect)

	startErr := <-startErrCh
	if !errors.Is(startErr, ErrSessionRevokedDuringStart) {
		t.Fatalf("expected ErrSessionRevokedDuringStart, got %v", startErr)
	}
	if eng.Phase() != control.SessionPhaseStoppedForSafety {
		t.Fatalf("session was resurrected after SafetyStop! phase=%s", eng.Phase())
	}
	// Close() MUST finish immediately without deadlocking on unlaunched event pump (P1-01).
	if err := eng.Close(); err != nil {
		t.Fatalf("Close after failed Start failed: %v", err)
	}
}

// Regression for Codex P1-02: Close() called synchronously inside OnTurnComplete and OnStopReport MUST NOT self-deadlock.
func TestTutorEngineCloseInsideCallbacksNeverDeadlocks(t *testing.T) {
	pol := testPolicy(t, domain.SharePinnedDisplay, SandboxFlyerDisplayID, false)
	prov := newStubProvider(func(_ context.Context, in realtime.TurnInput, emit func(realtime.Event)) error {
		emit(realtime.Event{Kind: realtime.EventTurnComplete, SessionID: in.SessionID, Epoch: in.Epoch, TurnID: in.TurnID})
		return nil
	})

	var eng *TutorEngine
	var err error
	cbClosed := make(chan struct{}, 2)
	eng, err = NewTutorEngine(Options{
		Policy:   pol,
		Provider: prov,
		Callbacks: Callbacks{
			OnTurnComplete: func(_ uint64, _ string) {
				_ = eng.Close()
				cbClosed <- struct{}{}
			},
			OnStopReport: func(_ control.StopReport) {
				_ = eng.Close()
				select {
				case cbClosed <- struct{}{}:
				default:
				}
			},
		},
	})
	if err != nil {
		t.Fatalf("NewTutorEngine failed: %v", err)
	}
	if err := eng.Start(context.Background()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if _, err := eng.SubmitTurn(context.Background(), TurnRequest{Text: "close me"}); err != nil && !errors.Is(err, ErrStaleTurnEpoch) {
		t.Fatalf("SubmitTurn failed: %v", err)
	}

	select {
	case <-cbClosed:
	case <-time.After(2 * time.Second):
		t.Fatal("Close() invoked inside callback deadlocked")
	}
	_ = eng.Close()
}

// Regression for Codex P0-03, P0-04, P1-03, P1-04, P1-07, P1-14.
func TestTutorEngineProvenanceAuthorizationExternalRevokeAndProviderMismatch(t *testing.T) {
	// P1-14: Provider identity mismatch rejected at construction.
	pol := testPolicy(t, domain.SharePinnedDisplay, SandboxFlyerDisplayID, true)
	wrongProv := newStubProvider(nil)
	wrongProv.name = "qwen"
	if _, err := NewTutorEngine(Options{Policy: pol, Provider: wrongProv}); !errors.Is(err, ErrProviderMismatch) {
		t.Fatalf("expected ErrProviderMismatch, got %v", err)
	}

	// P0-03 & P0-04: Reject stale/zero AudioFrame, zero-epoch observation, sensitive foreground/modal, and unverified ExclusionHealth.
	health := &fakeExclusionHealth{}
	ov := newFakeOverlaySink(1, 1, 1, OverlayGeometry{DisplayID: SandboxFlyerDisplayID, LogicalSize: domain.Size{Width: SandboxFlyerWidth, Height: SandboxFlyerHeight}})
	prov := newStubProvider(nil)
	eng, err := NewTutorEngine(Options{
		Policy:          pol,
		Provider:        prov,
		Overlay:         ov,
		ExclusionHealth: health,
	})
	if err != nil {
		t.Fatalf("NewTutorEngine failed: %v", err)
	}
	defer func() { _ = eng.Close() }()
	_ = eng.Start(context.Background())

	// Zero-epoch AudioFrame rejected BEFORE changing phase.
	if _, err := eng.SubmitTurn(context.Background(), TurnRequest{
		AudioFrames: []AudioFrame{{SessionID: pol.SessionID(), Epoch: 0, PCM16: []byte{1, 2}}},
	}); !errors.Is(err, ErrStaleTurnEpoch) {
		t.Fatalf("expected ErrStaleTurnEpoch for zero-epoch AudioFrame, got %v", err)
	}

	// Physical capture with unverified ExclusionHealth fails closed (P0-04 C).
	obs, _ := BuildFlyerSyntheticObservation(FlyerObservationOptions{SessionID: pol.SessionID(), Epoch: 1, DisplayRevision: 1, TargetRevision: 1})
	if _, err := eng.SubmitTurn(context.Background(), TurnRequest{
		Text:              "physical unverified",
		Observation:       &obs,
		ObservationSource: SourcePhysicalCapture,
	}); !errors.Is(err, ErrExclusionUnverified) {
		t.Fatalf("expected ErrExclusionUnverified when exclusion health is false, got %v", err)
	}

	// Once ExclusionHealth passes, mismatched JPEG dimensions still rejected (P1-14).
	health.allowed.Store(true)
	badDimObs := obs
	badDimObs.EncodedJPEG = encodeSolidJPEG(t, 64, 64) // Layout expects 1280x720
	if _, err := eng.SubmitTurn(context.Background(), TurnRequest{
		Text:              "bad jpeg dims",
		Observation:       &badDimObs,
		ObservationSource: SourcePhysicalCapture,
	}); !errors.Is(err, ErrInvalidObservationPayload) {
		t.Fatalf("expected ErrInvalidObservationPayload for JPEG dimension mismatch, got %v", err)
	}

	// Sensitive foreground window triggers SafetyStop immediately (P0-04 B).
	sensObs := obs
	sensObs.ActiveWindow.IsSecureInput = true
	if _, err := eng.SubmitTurn(context.Background(), TurnRequest{
		Text:              "secure input",
		Observation:       &sensObs,
		ObservationSource: SourcePhysicalCapture,
	}); !errors.Is(err, ErrSensitiveObservation) {
		t.Fatalf("expected ErrSensitiveObservation, got %v", err)
	}
	if eng.Phase() != control.SessionPhaseStoppedForSafety {
		t.Fatalf("expected StoppedForSafety after SecureInput observation, got %s", eng.Phase())
	}

	// P1-03: External epochs.Revoke() synchronizes StopCoordinator & cleans engine state automatically.
	epochs2 := domain.NewEpochController()
	ov2 := newFakeOverlaySink(1, 1, 1, OverlayGeometry{DisplayID: SandboxFlyerDisplayID, LogicalSize: domain.Size{Width: SandboxFlyerWidth, Height: SandboxFlyerHeight}})
	extStopDone := make(chan control.StopReport, 1)
	eng2, err := NewTutorEngine(Options{
		Policy:   pol,
		Provider: newStubProvider(nil),
		Epochs:   epochs2,
		Overlay:  ov2,
		Callbacks: Callbacks{
			OnStopReport: func(rep control.StopReport) {
				select {
				case extStopDone <- rep:
				default:
				}
			},
		},
	})
	if err != nil {
		t.Fatalf("NewTutorEngine(eng2) failed: %v", err)
	}
	defer func() { _ = eng2.Close() }()
	_ = eng2.Start(context.Background())

	epochs2.Revoke(domain.RevokeSensitiveWindow, "external OS watcher")
	select {
	case rep := <-extStopDone:
		if rep.ResultPhase != control.SessionPhaseStoppedForSafety || rep.NewEpoch != 2 {
			t.Fatalf("unexpected external revocation report: %+v", rep)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for external epoch revocation sync")
	}
}

func TestTutorEngineStopInterruptTurnIsolationAndUnexpectedDisconnect(t *testing.T) {
	pol := testPolicy(t, domain.SharePinnedDisplay, SandboxFlyerDisplayID, false)
	obs, err := BuildFlyerSyntheticObservation(FlyerObservationOptions{
		ObservationID:   "obs-stop-1",
		SessionID:       pol.SessionID(),
		Epoch:           1,
		DisplayRevision: 1,
		TargetRevision:  1,
	})
	if err != nil {
		t.Fatalf("BuildFlyerSyntheticObservation failed: %v", err)
	}

	ov := newFakeOverlaySink(1, 1, 1, OverlayGeometry{
		DisplayID:        SandboxFlyerDisplayID,
		LogicalSize:      domain.Size{Width: SandboxFlyerWidth, Height: SandboxFlyerHeight},
		GeometryRevision: 1,
	})
	aud := &fakeAudioSink{epoch: 1, played: 120 * time.Millisecond}

	releaseLate := make(chan struct{})
	firstAudioProcessed := make(chan struct{})
	lateEmitted := make(chan struct{})

	prov := newStubProvider(func(_ context.Context, in realtime.TurnInput, emit func(realtime.Event)) error {
		if in.Epoch == 1 {
			emit(realtime.Event{Kind: realtime.EventAudioDelta, SessionID: in.SessionID, Epoch: 1, TurnID: in.TurnID, AudioPCM16: []byte{1, 2, 3, 4}})
			go func() {
				<-releaseLate
				// Stale epoch-1 audio + annotation emitted AFTER InterruptReply MUST be dropped cleanly.
				emit(realtime.Event{Kind: realtime.EventAudioDelta, SessionID: in.SessionID, Epoch: 1, TurnID: in.TurnID, AudioPCM16: []byte{5, 6, 7, 8}})
				emit(realtime.Event{
					Kind:      realtime.EventAnnotationBatch,
					SessionID: in.SessionID,
					Epoch:     1,
					TurnID:    in.TurnID,
					AnnotationEnv: dsl.AnnotationEnvelope{
						SessionID:       in.SessionID,
						Epoch:           1,
						TurnID:          in.TurnID,
						ObservationID:   in.Observation.ObservationID,
						DisplayRevision: 1,
						TargetRevision:  1,
						Space:           dsl.SpaceFramePx,
					},
					Annotations: []dsl.AnnotationCommand{
						{Op: dsl.AnnotCircle, ID: "stale-after-stop", Points: []domain.Point{{X: 100, Y: 100}}, Radius: 20},
					},
				})
				close(lateEmitted)
			}()
			return nil
		}
		// Epoch 2 fresh turn emits two audio chunks + completion.
		emit(realtime.Event{Kind: realtime.EventAudioDelta, SessionID: in.SessionID, Epoch: 2, TurnID: in.TurnID, AudioPCM16: []byte{9, 10, 11, 12}})
		emit(realtime.Event{Kind: realtime.EventAudioDone, SessionID: in.SessionID, Epoch: 2, TurnID: in.TurnID})
		emit(realtime.Event{Kind: realtime.EventTurnComplete, SessionID: in.SessionID, Epoch: 2, TurnID: in.TurnID})
		return nil
	})

	turn2Done := make(chan uint64, 1)
	eng, err := NewTutorEngine(Options{
		Policy:   pol,
		Provider: prov,
		Overlay:  ov,
		Audio:    aud,
		Callbacks: Callbacks{
			OnTurnComplete: func(ep uint64, _ string) { turn2Done <- ep },
		},
	})
	if err != nil {
		t.Fatalf("NewTutorEngine failed: %v", err)
	}
	defer func() { _ = eng.Close() }()

	if err := eng.Start(context.Background()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if _, err := eng.SubmitTurn(context.Background(), TurnRequest{Text: "turn 1", Observation: &obs, ObservationSource: SourceOfflineSandbox}); err != nil {
		t.Fatalf("SubmitTurn 1 failed: %v", err)
	}

	// Wait deterministically for first audio chunk to be processed (no fixed sleep).
	go func() {
		for eng.Metrics().AudioChunksPushed < 1 {
			time.Sleep(time.Millisecond)
		}
		close(firstAudioProcessed)
	}()
	select {
	case <-firstAudioProcessed:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for first audio chunk")
	}

	// Overlapping SubmitTurn while turn-1 is active MUST fail with ErrTurnInProgress (P1-04).
	if _, err := eng.SubmitTurn(context.Background(), TurnRequest{Text: "overlapping"}); !errors.Is(err, ErrTurnInProgress) {
		t.Fatalf("expected ErrTurnInProgress, got %v", err)
	}

	rep := eng.InterruptReply(control.StopSourceDoubleEsc, "single esc pause")
	if rep.ResultPhase != control.SessionPhasePaused || rep.NewEpoch != 2 || rep.PlayedBeforeStop != 120*time.Millisecond {
		t.Fatalf("unexpected interrupt report: %+v", rep)
	}

	close(releaseLate)
	<-lateEmitted

	// Submit turn 2 from Paused on epoch 2; waiting for turn2Done guarantees all earlier queued events were processed by the single pump!
	obs2, _ := BuildFlyerSyntheticObservation(FlyerObservationOptions{
		ObservationID:   "obs-stop-2",
		SessionID:       pol.SessionID(),
		Epoch:           2,
		DisplayRevision: 1,
		TargetRevision:  1,
	})
	if _, err := eng.SubmitTurn(context.Background(), TurnRequest{Text: "turn 2", Observation: &obs2, ObservationSource: SourceOfflineSandbox}); err != nil {
		t.Fatalf("SubmitTurn 2 failed: %v", err)
	}
	select {
	case ep := <-turn2Done:
		if ep != 2 {
			t.Fatalf("expected turn 2 on epoch 2, got %d", ep)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for turn 2 completion")
	}

	if len(ov.Items(SandboxFlyerDisplayID)) != 0 {
		t.Fatalf("stale epoch-1 annotation leaked into overlay: %+v", ov.Items(SandboxFlyerDisplayID))
	}
	chunks, _, _, stalePushes := aud.Stats()
	if chunks != 2 || stalePushes != 0 {
		t.Fatalf("expected exactly 2 valid audio chunks and 0 stale audio pushes, got chunks=%d stale=%d", chunks, stalePushes)
	}
	if eng.Metrics().StaleEventsDropped < 2 {
		t.Fatalf("expected >=2 dropped stale epoch-1 events, got %d", eng.Metrics().StaleEventsDropped)
	}

	// Unexpected provider channel close MUST trigger authoritative disconnect stop (Codex P1-07).
	_ = prov.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && eng.Phase() != control.SessionPhaseStopped {
		time.Sleep(5 * time.Millisecond)
	}
	if eng.Phase() != control.SessionPhaseStopped {
		t.Fatalf("expected Stopped after unexpected provider channel close, got %s", eng.Phase())
	}
}

func TestFlyerSandboxDeterministicGraderDefeatsCounterexamples(t *testing.T) {
	spec := FlyerSandboxSpec()
	inset := domain.Point{X: 0, Y: 25}

	// Codex P2-08 exact counterexample: single medium rectangle spanning all 3 targets MUST FAIL!
	codexRectCheat := []dsl.AnnotationCommand{
		{Op: dsl.AnnotRect, ID: "codex-cheat", Points: []domain.Point{{X: 410, Y: 230 - 25}, {X: 750, Y: 530 - 25}}, Color: "red"},
	}
	if res := VerifyFlyerAnnotations(codexRectCheat, inset); res.Passed {
		t.Fatalf("Codex single-rect anti-gaming counterexample unexpectedly passed: %+v", res)
	}

	// Codex P2-09: single polyline visiting all 3 targets MUST FAIL (1-to-1 target matching + bbox cap)!
	polyCheat := []dsl.AnnotationCommand{
		{Op: dsl.AnnotPolyline, ID: "poly-cheat", Points: []domain.Point{{X: 290, Y: 212 - 25}, {X: 880, Y: 344 - 25}, {X: 560, Y: 556 - 25}}, Color: "blue"},
	}
	if res := VerifyFlyerAnnotations(polyCheat, inset); res.Passed {
		t.Fatalf("single polyline spanning all targets unexpectedly passed: %+v", res)
	}

	// Codex P2-09: 3 zero-sweep arcs MUST FAIL!
	zeroSweepArcs := []dsl.AnnotationCommand{
		{Op: dsl.AnnotArc, ID: "a1", Points: []domain.Point{{X: 290, Y: 212 - 25}}, Radius: 32, StartAngle: 10, EndAngle: 10},
		{Op: dsl.AnnotArc, ID: "a2", Points: []domain.Point{{X: 880, Y: 344 - 25}}, Radius: 32, StartAngle: 10, EndAngle: 10},
		{Op: dsl.AnnotArc, ID: "a3", Points: []domain.Point{{X: 560, Y: 556 - 25}}, Radius: 32, StartAngle: 10, EndAngle: 10},
	}
	if res := VerifyFlyerAnnotations(zeroSweepArcs, inset); res.Passed {
		t.Fatalf("zero-sweep arcs unexpectedly passed: %+v", res)
	}

	// Codex P2-09: 3 giant offscreen-stroke circles MUST FAIL!
	giantCircles := []dsl.AnnotationCommand{
		{Op: dsl.AnnotCircle, ID: "g1", Points: []domain.Point{{X: 290, Y: 212 - 25}}, Radius: 5000},
		{Op: dsl.AnnotCircle, ID: "g2", Points: []domain.Point{{X: 880, Y: 344 - 25}}, Radius: 5000},
		{Op: dsl.AnnotCircle, ID: "g3", Points: []domain.Point{{X: 560, Y: 556 - 25}}, Radius: 5000},
	}
	if res := VerifyFlyerAnnotations(giantCircles, inset); res.Passed {
		t.Fatalf("giant offscreen circles unexpectedly passed: %+v", res)
	}

	// Codex P2-09: transparent colors MUST FAIL!
	invisibleCircles := []dsl.AnnotationCommand{
		{Op: dsl.AnnotCircle, ID: "i1", Points: []domain.Point{{X: 290, Y: 212 - 25}}, Radius: 32, Color: "#EF444400"},
		{Op: dsl.AnnotCircle, ID: "i2", Points: []domain.Point{{X: 880, Y: 344 - 25}}, Radius: 32, Color: "#EF444400"},
		{Op: dsl.AnnotCircle, ID: "i3", Points: []domain.Point{{X: 560, Y: 556 - 25}}, Radius: 32, Color: "#EF444400"},
	}
	if res := VerifyFlyerAnnotations(invisibleCircles, inset); res.Passed {
		t.Fatalf("invisible transparent circles unexpectedly passed: %+v", res)
	}

	// Valid distinct annotations (including a crossing line whose endpoints lie outside target) MUST PASS!
	valid := []dsl.AnnotationCommand{
		{Op: dsl.AnnotCircle, ID: "d", Points: []domain.Point{{X: 290, Y: 212 - 25}}, Radius: 32, Color: "red"},
		{Op: dsl.AnnotLine, ID: "t", Points: []domain.Point{{X: 700, Y: 344 - 25}, {X: 1060, Y: 344 - 25}}, Color: "amber"},
		{Op: dsl.AnnotRect, ID: "rsvp", Points: []domain.Point{
			{X: spec.Targets[2].LogicalRect.X, Y: spec.Targets[2].LogicalRect.Y - 25},
			{X: spec.Targets[2].LogicalRect.X + 360, Y: spec.Targets[2].LogicalRect.Y + 72 - 25},
		}, Color: "blue"},
	}
	resFull := VerifyFlyerAnnotations(valid, inset)
	if !resFull.Passed || len(resFull.MatchedTargets) != 3 {
		t.Fatalf("expected valid distinct annotations to pass, got %+v", resFull)
	}
}

// Regressions for Codex P0-04 A (ShareFollowActive secondary tile), P1-13 (Reserve + hard session expiry),
// and P2-05 (anisotropic circle radius rejection).
func TestTutorEngineShareFollowActiveBudgetReservationSessionExpiryAndAnisotropy(t *testing.T) {
	// 1. P0-04 A: ShareFollowActive with nil AuthorizedDisplayIDs + IncludeSecondaryTile=true MUST reject 2 tiles!
	cfgFollow := config.DefaultConfig()
	cfgFollow.Provider.Active = config.ProviderMock
	cfgFollow.Share.DefaultShareMode = domain.ShareFollowActive
	cfgFollow.Share.AuthorizedDisplayIDs = nil
	cfgFollow.Share.IncludeSecondaryTile = true
	polFollow, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:    cfgFollow,
		SessionID: "sess-follow",
		Epoch:     1,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy(follow) failed: %v", err)
	}
	engFollow, err := NewTutorEngine(Options{Policy: polFollow, Provider: newStubProvider(nil)})
	if err != nil {
		t.Fatalf("NewTutorEngine(follow) failed: %v", err)
	}
	defer func() { _ = engFollow.Close() }()
	_ = engFollow.Start(context.Background())

	twoTileObs := domain.ObservationSnapshot{
		ObservationID:   "obs-two-tiles",
		SessionID:       polFollow.SessionID(),
		Epoch:           1,
		DisplayRevision: 1,
		TargetRevision:  1,
		CapturedAt:      time.Now(),
		Layout: domain.CompositionLayout{
			TopologyRevision: 1,
			EncodedSize:      domain.Size{Width: 1280, Height: 720},
			Tiles: []domain.DisplayTransform{
				{
					DisplayID:          "d1",
					Authorized:         true,
					IsPrimaryActive:    true,
					TileRect:           domain.Rect{X: 0, Y: 0, Width: 640, Height: 720},
					UnrotatedPanelSize: domain.Size{Width: 640, Height: 720},
					CropRect:           domain.Rect{X: 0, Y: 0, Width: 640, Height: 720},
					PhysicalBounds:     domain.Rect{X: 0, Y: 0, Width: 640, Height: 720},
					LogicalBounds:      domain.Rect{X: 0, Y: 0, Width: 640, Height: 720},
					ScaleFactor:        1.0,
				},
				{
					DisplayID:          "d2",
					Authorized:         true,
					IsPrimaryActive:    false,
					TileRect:           domain.Rect{X: 640, Y: 0, Width: 640, Height: 720},
					UnrotatedPanelSize: domain.Size{Width: 640, Height: 720},
					CropRect:           domain.Rect{X: 0, Y: 0, Width: 640, Height: 720},
					PhysicalBounds:     domain.Rect{X: 640, Y: 0, Width: 640, Height: 720},
					LogicalBounds:      domain.Rect{X: 640, Y: 0, Width: 640, Height: 720},
					ScaleFactor:        1.0,
				},
			},
		},
		EncodedJPEG: encodeSolidJPEG(t, 1280, 720),
	}
	if _, err := engFollow.SubmitTurn(context.Background(), TurnRequest{
		Text:              "two tiles without explicit allowlist",
		Observation:       &twoTileObs,
		ObservationSource: SourceOfflineSandbox,
	}); !errors.Is(err, ErrUnauthorizedDisplay) {
		t.Fatalf("expected ErrUnauthorizedDisplay for 2 tiles under nil ShareFollowActive allowlist, got %v", err)
	}

	// 2. P2-05: Anisotropic 640x720 -> 1280x720 transform rejects circle projection with anisotropic_scale notice.
	polAniso := testPolicy(t, domain.SharePinnedDisplay, SandboxFlyerDisplayID, false)
	ovAniso := newFakeOverlaySink(1, 1, 1, OverlayGeometry{
		DisplayID:        SandboxFlyerDisplayID,
		LogicalSize:      domain.Size{Width: 1280, Height: 720},
		GeometryRevision: 1,
	})
	anisoNoticeCh := make(chan DegradedNotice, 1)
	provAniso := newStubProvider(func(_ context.Context, in realtime.TurnInput, emit func(realtime.Event)) error {
		emit(realtime.Event{
			Kind:      realtime.EventAnnotationBatch,
			SessionID: in.SessionID,
			Epoch:     in.Epoch,
			TurnID:    in.TurnID,
			AnnotationEnv: dsl.AnnotationEnvelope{
				SessionID:       in.SessionID,
				Epoch:           in.Epoch,
				TurnID:          in.TurnID,
				ObservationID:   in.Observation.ObservationID,
				DisplayRevision: 1,
				TargetRevision:  1,
				TileID:          SandboxFlyerDisplayID,
				Space:           dsl.SpaceFramePx,
			},
			Annotations: []dsl.AnnotationCommand{
				{Op: dsl.AnnotCircle, ID: "aniso-c", Points: []domain.Point{{X: 320, Y: 360}}, Radius: 36},
			},
		})
		emit(realtime.Event{Kind: realtime.EventTurnComplete, SessionID: in.SessionID, Epoch: in.Epoch, TurnID: in.TurnID})
		return nil
	})
	engAniso, err := NewTutorEngine(Options{
		Policy:   polAniso,
		Provider: provAniso,
		Overlay:  ovAniso,
		Callbacks: Callbacks{
			OnDegradedNotice: func(n DegradedNotice) { anisoNoticeCh <- n },
		},
	})
	if err != nil {
		t.Fatalf("NewTutorEngine(aniso) failed: %v", err)
	}
	defer func() { _ = engAniso.Close() }()
	_ = engAniso.Start(context.Background())

	anisoObs, _ := BuildFlyerSyntheticObservation(FlyerObservationOptions{
		ObservationID:   "obs-aniso",
		SessionID:       polAniso.SessionID(),
		Epoch:           1,
		DisplayRevision: 1,
		TargetRevision:  1,
		EncodedWidth:    640, // 2:1 horizontal distortion vs 1280x720!
		EncodedHeight:   720,
	})
	if _, err := engAniso.SubmitTurn(context.Background(), TurnRequest{Text: "aniso", Observation: &anisoObs, ObservationSource: SourceOfflineSandbox}); err != nil {
		t.Fatalf("SubmitTurn(aniso) failed: %v", err)
	}
	select {
	case n := <-anisoNoticeCh:
		if n.Code != "anisotropic_scale" {
			t.Fatalf("expected anisotropic_scale degraded notice, got %+v", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for anisotropic_scale notice")
	}
	if len(ovAniso.Items(SandboxFlyerDisplayID)) != 0 {
		t.Fatal("distorted anisotropic circle must not be drawn")
	}

	// 2b. Codex P1: ApplyResultCh receives real overlay-commit ack (Applied: true on commit, stale_geometry on revision mismatch).
	ackAppliedCh := make(chan realtime.AnnotationApplyResult, 1)
	ackStaleCh := make(chan realtime.AnnotationApplyResult, 1)
	polAck := testPolicy(t, domain.SharePinnedDisplay, SandboxFlyerDisplayID, false)
	ovAck := newFakeOverlaySink(1, 1, 1, OverlayGeometry{
		DisplayID:        SandboxFlyerDisplayID,
		LogicalSize:      domain.Size{Width: 1280, Height: 720},
		GeometryRevision: 1,
	})
	turnIdx := 0
	provAck := newStubProvider(func(_ context.Context, in realtime.TurnInput, emit func(realtime.Event)) error {
		turnIdx++
		ch := ackAppliedCh
		if turnIdx == 2 {
			ch = ackStaleCh
		}
		emit(realtime.Event{
			Kind:       realtime.EventAnnotationBatch,
			SessionID:  in.SessionID,
			Epoch:      in.Epoch,
			TurnID:     in.TurnID,
			ToolCallID: fmt.Sprintf("ack-call-%d", turnIdx),
			AnnotationEnv: dsl.AnnotationEnvelope{
				SessionID:       in.SessionID,
				Epoch:           in.Epoch,
				TurnID:          in.TurnID,
				ObservationID:   in.Observation.ObservationID,
				DisplayRevision: 1,
				TargetRevision:  1,
				TileID:          SandboxFlyerDisplayID,
				Space:           dsl.SpaceTileNorm,
			},
			Annotations: []dsl.AnnotationCommand{
				{Op: dsl.AnnotCircle, ID: "ack-c", Points: []domain.Point{{X: 500, Y: 500}}, Radius: 30},
			},
			ApplyResultCh: ch,
		})
		emit(realtime.Event{Kind: realtime.EventTurnComplete, SessionID: in.SessionID, Epoch: in.Epoch, TurnID: in.TurnID})
		return nil
	})
	turnDoneCh := make(chan struct{}, 2)
	engAck, err := NewTutorEngine(Options{
		Policy:   polAck,
		Provider: provAck,
		Overlay:  ovAck,
		Callbacks: Callbacks{
			OnTurnComplete: func(uint64, string) {
				turnDoneCh <- struct{}{}
			},
		},
	})
	if err != nil {
		t.Fatalf("NewTutorEngine(ack) failed: %v", err)
	}
	defer func() { _ = engAck.Close() }()
	if err := engAck.Start(context.Background()); err != nil {
		t.Fatalf("Start(ack) failed: %v", err)
	}
	ackObs1, _ := BuildFlyerSyntheticObservation(FlyerObservationOptions{
		ObservationID:   "obs-ack-1",
		SessionID:       polAck.SessionID(),
		Epoch:           1,
		DisplayRevision: 1,
		TargetRevision:  1,
		EncodedWidth:    1280,
		EncodedHeight:   720,
	})
	if _, err := engAck.SubmitTurn(context.Background(), TurnRequest{Text: "ack ok", Observation: &ackObs1, ObservationSource: SourceOfflineSandbox}); err != nil {
		t.Fatalf("SubmitTurn(ack ok) failed: %v", err)
	}
	select {
	case res := <-ackAppliedCh:
		if !res.Applied || res.Count != 1 || res.ReasonCode != "" {
			t.Fatalf("expected Applied=true Count=1, got %+v", res)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Applied ack")
	}
	select {
	case <-turnDoneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for turn 1 completion")
	}
	// Bump live display revision so next batch fails with stale_geometry.
	ovAck.mu.Lock()
	ovAck.dispRev = 2
	ovAck.mu.Unlock()
	ackObs2 := ackObs1
	ackObs2.ObservationID = "obs-ack-2"
	if _, err := engAck.SubmitTurn(context.Background(), TurnRequest{Text: "ack stale", Observation: &ackObs2, ObservationSource: SourceOfflineSandbox}); err != nil {
		t.Fatalf("SubmitTurn(ack stale) failed: %v", err)
	}
	select {
	case res := <-ackStaleCh:
		if res.Applied || res.ReasonCode != "stale_geometry" {
			t.Fatalf("expected Applied=false ReasonCode=stale_geometry, got %+v", res)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for stale_geometry ack")
	}

	// 3. P1-13: Hard session duration expiration fires independently without any new SubmitTurn!
	cfgExp := config.DefaultConfig()
	cfgExp.Provider.Active = config.ProviderMock
	cfgExp.Budget.MaxSessionMinutes = 1
	// Set CreatedAt 59.95 seconds in the past so the hard session expiry timer fires in ~50ms!
	polExp, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfgExp,
		SessionID:       "sess-expiry",
		Epoch:           1,
		PinnedDisplayID: SandboxFlyerDisplayID,
		CreatedAt:       time.Now().Add(-59950 * time.Millisecond),
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy(exp) failed: %v", err)
	}
	expStopCh := make(chan control.StopReport, 1)
	engExp, err := NewTutorEngine(Options{
		Policy:   polExp,
		Provider: newStubProvider(nil),
		Callbacks: Callbacks{
			OnStopReport: func(rep control.StopReport) {
				select {
				case expStopCh <- rep:
				default:
				}
			},
		},
	})
	if err != nil {
		t.Fatalf("NewTutorEngine(exp) failed: %v", err)
	}
	defer func() { _ = engExp.Close() }()
	_ = engExp.Start(context.Background())

	select {
	case rep := <-expStopCh:
		if rep.Source != control.StopSourceBudgetExhausted || rep.ResultPhase != control.SessionPhaseStopped {
			t.Fatalf("unexpected expiry stop report: %+v", rep)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("hard session duration expiry timer did not fire without new turns")
	}
}

func TestCloseAfterStopSessionDoesNotDoubleRevokeSharedEpochs(t *testing.T) {
	// Case 1: StopSession followed by Close MUST NOT increment shared epochs a second time.
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderMock
	epochs := domain.NewEpochController()
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-close-after-stop",
		Epoch:           epochs.Current(),
		PinnedDisplayID: SandboxFlyerDisplayID,
		CreatedAt:       time.Now(),
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy failed: %v", err)
	}
	eng, err := NewTutorEngine(Options{
		Policy:   pol,
		Provider: newStubProvider(nil),
		Epochs:   epochs,
	})
	if err != nil {
		t.Fatalf("NewTutorEngine failed: %v", err)
	}
	if err := eng.Start(context.Background()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	rep := eng.StopSession(control.StopSourceLiveBarButton, "user stopped")
	if rep.ResultPhase != control.SessionPhaseStopped {
		t.Fatalf("StopSession phase = %v, want stopped", rep.ResultPhase)
	}
	epochAfterStop := epochs.Current()
	if err := eng.Close(); err != nil {
		t.Fatalf("Close after StopSession failed: %v", err)
	}
	if got := epochs.Current(); got != epochAfterStop {
		t.Fatalf("Close after StopSession bumped shared epoch from %d to %d", epochAfterStop, got)
	}

	// Case 2: Close directly on an active engine MUST still revoke epochs and transition to stopped.
	epochs2 := domain.NewEpochController()
	pol2, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-close-active",
		Epoch:           epochs2.Current(),
		PinnedDisplayID: SandboxFlyerDisplayID,
		CreatedAt:       time.Now(),
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy(2) failed: %v", err)
	}
	eng2, err := NewTutorEngine(Options{
		Policy:   pol2,
		Provider: newStubProvider(nil),
		Epochs:   epochs2,
	})
	if err != nil {
		t.Fatalf("NewTutorEngine(2) failed: %v", err)
	}
	if err := eng2.Start(context.Background()); err != nil {
		t.Fatalf("Start(2) failed: %v", err)
	}
	epochBeforeClose := epochs2.Current()
	if err := eng2.Close(); err != nil {
		t.Fatalf("Close active failed: %v", err)
	}
	if got := epochs2.Current(); got <= epochBeforeClose {
		t.Fatalf("Close on active engine did not revoke epoch: before=%d after=%d", epochBeforeClose, got)
	}
	if got := eng2.stop.Phase(); got != control.SessionPhaseStopped {
		t.Fatalf("Close on active engine phase = %v, want stopped", got)
	}
}
