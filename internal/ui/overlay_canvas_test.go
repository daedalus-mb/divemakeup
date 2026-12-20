package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"

	mockprov "github.com/web-casa/divemakeup/internal/adapters/realtime/mock"
	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
	"github.com/web-casa/divemakeup/internal/media"
)

func regionHasPaintedPixels(img *image.RGBA, x0, y0, x1, y1 int) bool {
	bg := img.RGBAAt(10, 10)
	b := img.Bounds()
	if x0 < b.Min.X {
		x0 = b.Min.X
	}
	if y0 < b.Min.Y {
		y0 = b.Min.Y
	}
	if x1 > b.Max.X {
		x1 = b.Max.X
	}
	if y1 > b.Max.Y {
		y1 = b.Max.Y
	}
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if img.RGBAAt(x, y) != bg {
				return true
			}
		}
	}
	return false
}

func countPaintedPixels(img *image.RGBA, x0, y0, x1, y1 int) int {
	bg := img.RGBAAt(10, 10)
	b := img.Bounds()
	if x0 < b.Min.X {
		x0 = b.Min.X
	}
	if y0 < b.Min.Y {
		y0 = b.Min.Y
	}
	if x1 > b.Max.X {
		x1 = b.Max.X
	}
	if y1 > b.Max.Y {
		y1 = b.Max.Y
	}
	n := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if img.RGBAAt(x, y) != bg {
				n++
			}
		}
	}
	return n
}

func TestOverlayCanvasRendersAllSevenPrimitivesDiagonalArrowPixelsAndReduceMotion(t *testing.T) {
	store := NewOverlayStore(1, false)
	tester := mygoui.NewTester(func() { RenderOverlay(store) }, 1280, 720)
	defer tester.Close()

	cmds := []dsl.AnnotationCommand{
		{Op: dsl.AnnotCircle, ID: "c1", Points: []domain.Point{{X: 200, Y: 200}}, Radius: 36, Color: "#3B82F6"},
		{Op: dsl.AnnotRect, ID: "r1", Points: []domain.Point{{X: 300, Y: 140}, {X: 520, Y: 220}}, Color: "#EF4444"},
		{Op: dsl.AnnotLine, ID: "l1", Points: []domain.Point{{X: 600, Y: 160}, {X: 720, Y: 260}}, Color: "#10B981"},
		{Op: dsl.AnnotPolyline, ID: "p1", Points: []domain.Point{{X: 800, Y: 120}, {X: 860, Y: 180}, {X: 940, Y: 150}}, Color: "#06B6D4"},
		{Op: dsl.AnnotArc, ID: "a1", Points: []domain.Point{{X: 400, Y: 420}}, Radius: 44, StartAngle: -30, EndAngle: 150, Color: "#F59E0B"},
		{Op: dsl.AnnotLabel, ID: "lbl1", Points: []domain.Point{{X: 1270, Y: 5}}, Text: "Clamped corner label", Color: "#8B5CF6"},
		{Op: dsl.AnnotPlatter, ID: "plt1", Points: []domain.Point{{X: 120, Y: 520}}, Text: "Detailed platter guidance card", Color: "#3B82F6"},
	}

	if err := store.ApplyBatch(1, cmds); err != nil {
		t.Fatalf("ApplyBatch failed: %v", err)
	}

	// Render with ReduceMotion=false and inspect actual rasterized pixels via Tester.Image() (Codex P1-15 & P2-10).
	tester.SetReduceMotion(false)
	tester.Frame()
	imgNormal := tester.Image()

	// Diagonal arrow shaft midpoint is (660, 210); MUST have painted pixels (regresses P1-15 Painter.Line bug!).
	if !regionHasPaintedPixels(imgNormal, 655, 205, 665, 215) {
		t.Fatal("diagonal arrow shaft midpoint (660,210) has NO rendered pixels — P1-15 regression!")
	}
	// Verify NO detached horizontal shaft at (700, 160) where buggy Painter.Line used to paint!
	if regionHasPaintedPixels(imgNormal, 695, 155, 705, 165) {
		t.Fatal("unexpected horizontal shaft pixels at (700,160) — diagonal line did not render diagonally")
	}
	// Circle top perimeter (200, 164) MUST have painted pixels.
	if !regionHasPaintedPixels(imgNormal, 196, 160, 204, 168) {
		t.Fatal("circle perimeter (200,164) has no rendered pixels")
	}
	// Rect top-left border (300, 140).
	if !regionHasPaintedPixels(imgNormal, 298, 138, 306, 146) {
		t.Fatal("rect border has no rendered pixels")
	}
	// Arc bottom point (90 deg -> (400, 464)).
	if !regionHasPaintedPixels(imgNormal, 396, 460, 404, 468) {
		t.Fatal("arc perimeter has no rendered pixels")
	}
	// Clamped corner label MUST be inside visible right edge and have accessible bounds inside [0..1280] (Codex P2-07).
	lblInfo, ok := tester.AccessNamed("[lbl1] Clamped corner label")
	if !ok {
		t.Fatalf("expected accessible corner label, got %+v", tester.AccessAll())
	}
	if lblInfo.Bounds.X+lblInfo.Bounds.W > 1280 || lblInfo.Bounds.X < 0 || lblInfo.Bounds.Y < 0 {
		t.Fatalf("clamped corner label accessible bounds escaped overlay window: %+v", lblInfo.Bounds)
	}

	// Toggle ReduceMotion=true and verify the inner accent circle (r-8=28 -> y=172) is suppressed!
	normalInnerCount := countPaintedPixels(imgNormal, 170, 170, 230, 230)
	tester.SetReduceMotion(true)
	tester.Frame()
	imgReduced := tester.Image()
	reducedInnerCount := countPaintedPixels(imgReduced, 170, 170, 230, 230)
	if reducedInnerCount >= normalInnerCount {
		t.Fatalf("expected ReduceMotion=true to suppress inner accent ring pixels: normal=%d reduced=%d", normalInnerCount, reducedInnerCount)
	}

	// Clear and verify every annotation disappears cleanly from accessibility tree and pixels.
	store.OnEpochRevoked(2)
	tester.Frame()
	if _, ok := tester.AccessNamed("[c1] circle(200,200 r=36)"); ok {
		t.Fatal("expected cleared annotation to disappear after epoch revocation")
	}
	imgCleared := tester.Image()
	if regionHasPaintedPixels(imgCleared, 655, 205, 665, 215) {
		t.Fatal("diagonal arrow pixels remained after epoch revocation")
	}
}

func TestOverlayManagerTransactionalBatchRevisionFenceAndStaleClearGuards(t *testing.T) {
	mgr := NewOverlayManager(1, false)
	if _, err := mgr.BindDisplay("disp-1", domain.Size{Width: 1280, Height: 720}, domain.Point{X: 0, Y: 25}, 1); err != nil {
		t.Fatalf("BindDisplay failed: %v", err)
	}

	// Reject disallowed write op at OverlayManager boundary.
	if err := mgr.Apply("disp-1", 1, dsl.AnnotationCommand{Op: dsl.AnnotationOp("click"), Points: []domain.Point{{X: 10, Y: 10}}}); !errors.Is(err, dsl.ErrInvalidAnnotationCommand) {
		t.Fatalf("expected ErrInvalidAnnotationCommand for write op, got %v", err)
	}

	// P1-10 transactional atomicity: populate 255 items, then submit a 2-item batch -> MUST fail atomically with ZERO partial draws!
	for i := 0; i < maxAnnotations-1; i++ {
		if err := mgr.Apply("disp-1", 1, dsl.AnnotationCommand{
			Op:     dsl.AnnotCircle,
			ID:     fmt.Sprintf("fill-%d", i),
			Points: []domain.Point{{X: 50, Y: 50}},
			Radius: 10,
		}); err != nil {
			t.Fatalf("fill %d failed: %v", i, err)
		}
	}
	dispRev, targetRev := mgr.CurrentRevisions()
	if err := mgr.ApplyBatch(1, dispRev, targetRev, []tutor.OverlayBatchItem{
		{DisplayID: "disp-1", Command: dsl.AnnotationCommand{Op: dsl.AnnotCircle, ID: "atomic-1", Points: []domain.Point{{X: 100, Y: 100}}, Radius: 20}},
		{DisplayID: "disp-1", Command: dsl.AnnotationCommand{Op: dsl.AnnotCircle, ID: "atomic-2", Points: []domain.Point{{X: 120, Y: 120}}, Radius: 20}},
	}); !errors.Is(err, ErrOverlayCapacityExceeded) {
		t.Fatalf("expected ErrOverlayCapacityExceeded on 255+2 batch, got %v", err)
	}
	_, itemsAfterFail, _ := mgr.SnapshotDisplay("disp-1")
	if len(itemsAfterFail) != maxAnnotations-1 {
		t.Fatalf("non-atomic partial batch leaked into store: got %d items want %d", len(itemsAfterFail), maxAnnotations-1)
	}

	// Clear store cleanly via epoch 2, then apply one item.
	mgr.ClearAll(2)
	if err := mgr.Apply("disp-1", 2, dsl.AnnotationCommand{Op: dsl.AnnotCircle, ID: "ep2", Points: []domain.Point{{X: 100, Y: 100}}, Radius: 24}); err != nil {
		t.Fatalf("Apply epoch 2 failed: %v", err)
	}

	// P1-12: Stale ClearAll(1) MUST be a NO-OP and NEVER wipe epoch-2 annotations!
	mgr.ClearAll(1)
	if _, items, _ := mgr.SnapshotDisplay("disp-1"); len(items) != 1 {
		t.Fatalf("stale ClearAll(1) wiped epoch-2 annotations! len=%d", len(items))
	}

	// P1-11: SetTargetRevision MUST clear existing annotations and reject stale-revision ApplyBatch!
	mgr.SetTargetRevision(2)
	if _, items, _ := mgr.SnapshotDisplay("disp-1"); len(items) != 0 {
		t.Fatalf("SetTargetRevision must clear stale target annotations, got %d", len(items))
	}
	if err := mgr.ApplyBatch(2, 1, 1, []tutor.OverlayBatchItem{
		{DisplayID: "disp-1", Command: dsl.AnnotationCommand{Op: dsl.AnnotCircle, ID: "stale-target", Points: []domain.Point{{X: 100, Y: 100}}, Radius: 20}},
	}); !errors.Is(err, ErrStaleGeometryRevision) {
		t.Fatalf("expected ErrStaleGeometryRevision for outdated targetRev=1, got %v", err)
	}

	// Unchanged UpdateDisplays with same epoch MUST NOT clear annotations or bump revision.
	if err := mgr.Apply("disp-1", 2, dsl.AnnotationCommand{Op: dsl.AnnotCircle, ID: "keep", Points: []domain.Point{{X: 100, Y: 100}}, Radius: 24}); err != nil {
		t.Fatalf("Apply keep failed: %v", err)
	}
	rev1 := mgr.UpdateDisplays([]tutor.OverlayGeometry{
		{DisplayID: "disp-1", LogicalSize: domain.Size{Width: 1280, Height: 720}, OverlayInset: domain.Point{X: 0, Y: 25}},
	}, 2)
	if rev1 != 1 {
		t.Fatalf("unchanged topology should keep rev=1, got %d", rev1)
	}
	if _, items, _ := mgr.SnapshotDisplay("disp-1"); len(items) != 1 {
		t.Fatalf("unchanged topology should preserve annotation, got %d", len(items))
	}

	// Changing WorkArea inset MUST bump DisplayRevision and clear stale annotations immediately.
	rev2 := mgr.UpdateDisplays([]tutor.OverlayGeometry{
		{DisplayID: "disp-1", LogicalSize: domain.Size{Width: 1280, Height: 720}, OverlayInset: domain.Point{X: 0, Y: 38}},
	}, 2)
	if rev2 != 2 {
		t.Fatalf("changed WorkArea inset should bump rev to 2, got %d", rev2)
	}
	if _, items, _ := mgr.SnapshotDisplay("disp-1"); len(items) != 0 {
		t.Fatalf("changed WorkArea inset must clear stale annotations, got %+v", items)
	}

	// Explicitly stale BindDisplay revision MUST be rejected (P1-12).
	if _, err := mgr.BindDisplay("disp-1", domain.Size{Width: 1280, Height: 720}, domain.Point{X: 0, Y: 25}, 1); !errors.Is(err, ErrStaleGeometryRevision) {
		t.Fatalf("expected ErrStaleGeometryRevision on stale BindDisplay, got %v", err)
	}
}

type decoderAudioSink struct {
	mu      sync.Mutex
	decoder *media.StreamingPCMDecoder
	clock   *media.PlaybackClock
	bytesIn int
}

func newDecoderAudioSink(t *testing.T, initialEpoch uint64) *decoderAudioSink {
	t.Helper()
	dec, err := media.NewStreamingPCMDecoder(24000, 1, 2*time.Second, initialEpoch)
	if err != nil {
		t.Fatalf("NewStreamingPCMDecoder failed: %v", err)
	}
	return &decoderAudioSink{
		decoder: dec,
		clock:   media.NewPlaybackClock(initialEpoch, 0, 0, nil),
	}
}

func (a *decoderAudioSink) BeginTurn(epoch uint64) error {
	return a.decoder.BeginTurn(epoch, false)
}

func (a *decoderAudioSink) PushPCM16(epoch uint64, pcm16 []byte) error {
	if err := a.decoder.PushPCM16(epoch, pcm16); err != nil {
		return err
	}
	a.mu.Lock()
	a.bytesIn += len(pcm16)
	a.mu.Unlock()
	a.clock.OnAudioQueued(epoch, len(pcm16)/2, 24000)
	return nil
}

func (a *decoderAudioSink) FinishTurn(epoch uint64) {
	a.decoder.FinishTurn(epoch)
}

func (a *decoderAudioSink) Interrupt(newEpoch uint64) error {
	a.clock.OnStop(newEpoch, media.PositionUnavailable)
	return a.decoder.PrepareStop(newEpoch)
}

func (a *decoderAudioSink) PlayedDuration() time.Duration {
	return a.clock.LastPlayedBeforeStop()
}

func (a *decoderAudioSink) TotalBytesIn() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.bytesIn
}

// TestVerticalSliceFlyerSandboxTwoConsecutiveTurnsAndDesktopWiring verifies the complete M1 Step 3
// offline read-only Tutor vertical slice across TWO consecutive normal turns on the real
// StreamingPCMDecoder (Codex P1-05), exact macOS WorkArea GPU rendering, and DesktopApp wiring (Codex P1-16).
func TestVerticalSliceFlyerSandboxTwoConsecutiveTurnsAndDesktopWiring(t *testing.T) {
	macWorkAreaInset := domain.Point{X: 0, Y: 25}
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderMock
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-vertical-slice",
		Epoch:           1,
		PinnedDisplayID: tutor.SandboxFlyerDisplayID,
		MicAllowed:      false,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy failed: %v", err)
	}

	mgr := NewOverlayManager(1, false)
	store, err := mgr.BindDisplay(
		tutor.SandboxFlyerDisplayID,
		domain.Size{Width: tutor.SandboxFlyerWidth, Height: tutor.SandboxFlyerHeight},
		macWorkAreaInset,
		1,
	)
	if err != nil {
		t.Fatalf("BindDisplay failed: %v", err)
	}

	tester := mygoui.NewTester(func() { RenderOverlay(store) }, tutor.SandboxFlyerWidth, tutor.SandboxFlyerHeight-25)
	defer tester.Close()

	aud := newDecoderAudioSink(t, 1)
	prov := mockprov.NewProvider(mockprov.Options{})

	var mu sync.Mutex
	var transcript string
	var degraded []tutor.DegradedNotice
	var warnings []string
	doneCh := make(chan string, 4)

	eng, err := tutor.NewTutorEngine(tutor.Options{
		Policy:    pol,
		Provider:  prov,
		Overlay:   mgr,
		Audio:     aud,
		Revisions: mgr,
		Callbacks: tutor.Callbacks{
			OnTranscriptDone: func(_ uint64, _, full string) {
				mu.Lock()
				transcript = full
				mu.Unlock()
			},
			OnDegradedNotice: func(n tutor.DegradedNotice) {
				mu.Lock()
				degraded = append(degraded, n)
				mu.Unlock()
			},
			OnWarning: func(code, detail string) {
				mu.Lock()
				warnings = append(warnings, code+":"+detail)
				mu.Unlock()
			},
			OnTurnComplete: func(_ uint64, turnID string) {
				doneCh <- turnID
			},
		},
	})
	if err != nil {
		t.Fatalf("NewTutorEngine failed: %v", err)
	}
	defer func() { _ = eng.Close() }()

	if err := eng.Start(context.Background()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	spec := tutor.FlyerSandboxSpec()
	for turnNum := 1; turnNum <= 2; turnNum++ {
		obs, err := tutor.BuildFlyerSyntheticObservation(tutor.FlyerObservationOptions{
			SessionID:       pol.SessionID(),
			Epoch:           1,
			DisplayRevision: 1,
			TargetRevision:  1,
			ScaleFactor:     2.0,
			OverlayInset:    macWorkAreaInset,
			EncodedWidth:    960,
			EncodedHeight:   540,
		})
		if err != nil {
			t.Fatalf("BuildFlyerSyntheticObservation turn %d failed: %v", turnNum, err)
		}
		if _, err := eng.SubmitTurn(context.Background(), tutor.TurnRequest{
			Text:              spec.PromptEN,
			Observation:       &obs,
			ObservationSource: tutor.SourceOfflineSandbox,
		}); err != nil {
			t.Fatalf("SubmitTurn %d failed: %v", turnNum, err)
		}
		select {
		case <-doneCh:
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for vertical slice TurnComplete %d", turnNum)
		}
	}

	tester.Frame()
	img := tester.Image()

	mu.Lock()
	gotTranscript := transcript
	gotDegraded := append([]tutor.DegradedNotice(nil), degraded...)
	gotWarnings := append([]string(nil), warnings...)
	mu.Unlock()

	if len(gotDegraded) != 0 || len(gotWarnings) != 0 {
		t.Fatalf("unexpected degraded=%+v warnings=%+v", gotDegraded, gotWarnings)
	}
	if gotTranscript == "" {
		t.Fatal("expected non-empty completed transcript")
	}
	// P1-05 regression check: BOTH consecutive turns MUST deliver 3x960 bytes = 5760 bytes total with ZERO ErrTurnEnded!
	if aud.TotalBytesIn() != 2*3*960 {
		t.Fatalf("expected 2 consecutive turns x 2880 bytes = 5760 bytes of PCM16 audio, got %d", aud.TotalBytesIn())
	}

	_, rendered, ok := mgr.SnapshotDisplay(tutor.SandboxFlyerDisplayID)
	if !ok || len(rendered) != 6 {
		t.Fatalf("expected 6 GPU-projected annotations, got ok=%v len=%d", ok, len(rendered))
	}

	// Verify exact WorkArea-adjusted coordinates AND actual rasterized pixels on the rendered GPU frame!
	byID := make(map[string]dsl.AnnotationCommand, len(rendered))
	for _, item := range rendered {
		byID[item.ID] = item
	}
	dateBox := byID["flyer-date-box"]
	if math.Abs(dateBox.Points[0].X-160) > 0.01 || math.Abs(dateBox.Points[0].Y-(180-25)) > 0.01 {
		t.Fatalf("flyer-date-box WorkArea projection inaccurate: %+v", dateBox.Points)
	}
	if !regionHasPaintedPixels(img, 158, 153, 170, 165) {
		t.Fatal("flyer-date-box top-left border has no rasterized pixels in headless Tester.Image()")
	}

	sandboxRes := tutor.VerifyFlyerAnnotations(rendered, macWorkAreaInset)
	if !sandboxRes.Passed || len(sandboxRes.MatchedTargets) != 3 {
		t.Fatalf("FlyerAnnotate deterministic grader failed: %+v", sandboxRes)
	}

	// StopSession MUST clear both OverlayManager and the rendered GPU overlay scene immediately.
	rep := eng.StopSession(control.StopSourceLiveBarButton, "vertical slice done")
	if rep.ResultPhase != control.SessionPhaseStopped {
		t.Fatalf("expected Stopped phase, got %s", rep.ResultPhase)
	}
	tester.Frame()
	if _, afterStop, _ := mgr.SnapshotDisplay(tutor.SandboxFlyerDisplayID); len(afterStop) != 0 {
		t.Fatalf("expected 0 annotations after StopSession, got %d", len(afterStop))
	}

	// P1-16 regression check: verify real DesktopApp assembly wires SubmitSandboxPrompt -> Overlay -> LiveBar Stop!
	app := NewDesktopApp(LangEN, false, nil)
	defer app.Close()
	if _, err := app.SubmitSandboxPrompt(context.Background(), spec.PromptEN); err != nil {
		t.Fatalf("DesktopApp.SubmitSandboxPrompt failed: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_, items, _ := app.Overlay.Snapshot()
		if len(items) == 6 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	_, desktopItems, _ := app.Overlay.Snapshot()
	if len(desktopItems) != 6 {
		t.Fatalf("expected DesktopApp offline vertical slice to populate 6 overlay annotations, got %d", len(desktopItems))
	}
	app.LiveBar.OnStop()
	stopDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(stopDeadline) {
		if _, afterDesktopStop, _ := app.Overlay.Snapshot(); len(afterDesktopStop) == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, afterDesktopStop, _ := app.Overlay.Snapshot(); len(afterDesktopStop) != 0 {
		t.Fatalf("expected DesktopApp LiveBar Stop to clear overlay immediately, got %d", len(afterDesktopStop))
	}
}

// TestTransparentWindowsEmitTrueZeroAlphaAndIdleOverlayHidden regresses the macOS/cross-platform
// full-screen opaque white overlay bug where MyGo's default light Theme.Background painted #FFFFFF
// over Transparent windows. It directly inspects raw RGBA pixel alpha from Tester.Image() without
// any synthetic matting workaround, and asserts idle Overlay windows start Hidden.
func TestTransparentWindowsEmitTrueZeroAlphaAndIdleOverlayHidden(t *testing.T) {
	// 1. Idle Overlay starts Hidden and paints 100% Alpha==0 across the entire window.
	idleStore := NewOverlayStore(1, false)
	if idleStore.ShouldShow() {
		t.Fatal("idle OverlayStore must report ShouldShow()==false")
	}
	idleOpts := OverlayWindowOptions("main", mygo.Rectangle{X: 0, Y: 0, Width: 640, Height: 360}, idleStore)
	if !idleOpts.Hidden || !idleOpts.Transparent || !idleOpts.IgnoreMouseEvents || !idleOpts.DisableFocus {
		t.Fatalf("idle OverlayWindowOptions must be Hidden+Transparent+ClickThrough+DisableFocus: %+v", idleOpts)
	}

	mygoui.TakeTurn(t)
	ovTT := mygoui.NewTester(func() { RenderOverlay(idleStore) }, 640, 360)
	defer ovTT.Close()
	ovTT.Frame()
	idleImg := ovTT.Image()
	for _, pt := range [][2]int{{0, 0}, {320, 180}, {100, 100}, {639, 359}} {
		c := idleImg.RGBAAt(pt[0], pt[1])
		if c.A != 0 {
			t.Fatalf("idle Overlay pixel (%d,%d) is opaque (%+v); expected A==0 transparent!", pt[0], pt[1], c)
		}
	}

	// 2. Active sharing + annotation shows Overlay while keeping interior background strictly Alpha==0.
	idleStore.SetSharingActive(true)
	if !idleStore.ShouldShow() {
		t.Fatal("active sharing OverlayStore must report ShouldShow()==true")
	}
	activeOpts := OverlayWindowOptions("main", mygo.Rectangle{X: 0, Y: 0, Width: 640, Height: 360}, idleStore)
	if activeOpts.Hidden {
		t.Fatal("active sharing OverlayWindowOptions must NOT be Hidden")
	}
	if err := idleStore.Apply(1, dsl.AnnotationCommand{
		Op: dsl.AnnotCircle, ID: "c-alpha", Points: []domain.Point{{X: 140, Y: 140}}, Radius: 36, Color: "#38BDF8",
	}); err != nil {
		t.Fatalf("Apply circle: %v", err)
	}
	ovTT.Frame()
	actImg := ovTT.Image()
	if c := actImg.RGBAAt(320, 180); c.A != 0 {
		t.Fatalf("annotated Overlay interior (320,180) is NOT transparent (%+v); expected A==0!", c)
	}
	if !regionHasPaintedPixels(actImg, 136, 100, 144, 108) {
		t.Fatal("annotated Overlay circle perimeter failed to render")
	}

	// 3. Clearing & ending sharing restores ShouldShow()==false so Overlay hides cleanly.
	idleStore.SetSharingActive(false)
	idleStore.OnEpochRevoked(2)
	if idleStore.ShouldShow() {
		t.Fatal("cleared idle OverlayStore must report ShouldShow()==false")
	}
	idleStore.SetSelfPollutionMarker(true)
	if !idleStore.ShouldShow() {
		t.Fatal("self-pollution marker OverlayStore must report ShouldShow()==true")
	}
	idleStore.SetSelfPollutionMarker(false)
	if idleStore.ShouldShow() {
		t.Fatal("marker-disabled idle OverlayStore must report ShouldShow()==false")
	}

	// 4. LiveBar floating capsule MUST have Alpha==0 outside rounded pills (no white rectangle backdrop!).
	lb := NewLiveBarState(LangZH, 1)
	lbTT := mygoui.NewTester(func() { RenderLiveBar(lb) }, 700, 176)
	defer lbTT.Close()
	lbTT.Frame()
	lbImg := lbTT.Image()
	for _, pt := range [][2]int{{1, 1}, {698, 1}, {350, 165}, {10, 165}} {
		c := lbImg.RGBAAt(pt[0], pt[1])
		if c.A != 0 {
			t.Fatalf("LiveBar outside-capsule pixel (%d,%d) is NOT transparent (%+v); expected A==0!", pt[0], pt[1], c)
		}
	}
	if c := lbImg.RGBAAt(200, 23); c.A < 180 {
		t.Fatalf("LiveBar capsule interior (200,23) should be visible dark pill, got %+v", c)
	}

	// 5. Fresh DesktopApp startup (default ProviderMock pre-starting offline sandbox) MUST NOT
	// force OS Overlay windows visible until annotations or live desktop sharing are active.
	freshApp := NewDesktopApp(LangZH, false, nil)
	defer freshApp.Close()
	if freshApp.Overlay != nil && freshApp.Overlay.ShouldShow() {
		t.Fatal("fresh DesktopApp idle startup must keep Overlay ShouldShow()==false so no full-screen overlay window shows over user apps")
	}
}
