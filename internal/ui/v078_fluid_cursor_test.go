package ui

import (
	"image/color"
	"math"
	"runtime"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
)

func isIceBluePixel(c color.RGBA) bool {
	return c.A > 40 && c.B > 140 && int(c.B) > int(c.R)+25
}

func isNonZeroAlpha(c color.RGBA) bool {
	return c.A > 0
}

func TestV078_FluidThinkingArcRotationAndRendering(t *testing.T) {
	if !isActiveActionPhase("thinking") {
		t.Fatal("expected thinking to be an active action phase")
	}

	// Verify BuildLogoGuidanceArcPathRotated shifts the 90° open gap cleanly.
	pts0 := BuildLogoGuidanceArcPoints(200, 200, 40, 48)
	ptsRot := BuildLogoGuidanceArcPointsRotated(200, 200, 40, 0, 48)
	if len(pts0) != len(ptsRot) {
		t.Fatalf("expected identical arc point count, got %d vs %d", len(pts0), len(ptsRot))
	}
	for i := range pts0 {
		if math.Abs(float64(pts0[i][0]-ptsRot[i][0])) > 1e-4 || math.Abs(float64(pts0[i][1]-ptsRot[i][1])) > 1e-4 {
			t.Fatalf("offsetDeg=0 mismatch at %d: %v vs %v", i, pts0[i], ptsRot[i])
		}
	}
	pts90 := BuildLogoGuidanceArcPointsRotated(200, 200, 40, 90, 72)
	for i, pt := range pts90 {
		ang := math.Atan2(float64(pt[1]-200), float64(pt[0]-200)) * 180.0 / math.Pi
		if ang > 90.01 && ang < 179.99 {
			t.Fatalf("rotated 90° arc leaked point %d at angle %.2f° into gap (90°..180°)", i, ang)
		}
	}
	if BuildLogoGuidanceArcPointsRotated(200, 200, 40, float32(math.NaN()), 48) != nil {
		t.Fatal("expected nil arc points for NaN offsetDeg")
	}

	// Rasterize "thinking" in full mode at spin=0 and spin=180; open gap must move!
	imgSpin0 := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionFull,
		ActionFeedback: &ActionFeedbackVisual{
			Phase:        "thinking",
			Target:       domain.Point{X: 200, Y: 160},
			Progress:     0.25, // radius = 15.0
			SpinAngleDeg: 0,
			BadgeText:    "Thinking...",
		},
	})
	if !hasPixelMatching(imgSpin0, 180, 140, 200, 160, isIceBluePixel) {
		t.Fatal("thinking spin=0 must render ice-blue scan ring at top-left")
	}
	// Badge pill sits centered below ring around y=182..212.
	if !hasPixelMatching(imgSpin0, 160, 180, 240, 216, isNonZeroAlpha) {
		t.Fatal("thinking phase must render centered badge pill below scan ring")
	}
	// Bottom-right gap (45°) should be open at spin=0.
	brX, brY := int(math.Round(200+15*math.Cos(45*math.Pi/180))), int(math.Round(160+15*math.Sin(45*math.Pi/180)))
	if hasPixelMatching(imgSpin0, brX-2, brY-2, brX+3, brY+3, isIceBluePixel) {
		t.Fatalf("thinking spin=0 should leave 45° gap open at (%d,%d)", brX, brY)
	}

	imgSpin180 := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionFull,
		ActionFeedback: &ActionFeedbackVisual{
			Phase:        "thinking",
			Target:       domain.Point{X: 200, Y: 160},
			Progress:     0.25,
			SpinAngleDeg: 180,
			BadgeText:    "Thinking...",
		},
	})
	// At spin=180, the bottom-right 45° angle is now covered by the ice-blue arc!
	if !hasPixelMatching(imgSpin180, brX-3, brY-3, brX+4, brY+4, isIceBluePixel) {
		t.Fatalf("thinking spin=180 must rotate scan arc over 45° at (%d,%d)", brX, brY)
	}

	// Off mode suppresses thinking completely.
	imgOff := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionOff,
		ActionFeedback: &ActionFeedbackVisual{
			Phase:        "thinking",
			Target:       domain.Point{X: 200, Y: 160},
			SpinAngleDeg: 45,
			BadgeText:    "Thinking...",
		},
	})
	if hasPixelMatching(imgOff, 0, 0, 480, 360, isNonZeroAlpha) {
		t.Fatal("ActionMotionOff must suppress thinking scan ring and badge pill")
	}

	// Subtle mode renders calm ring without panicking.
	imgSubtle := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionSubtle,
		ActionFeedback: &ActionFeedbackVisual{
			Phase:        "thinking",
			Target:       domain.Point{X: 200, Y: 160},
			SpinAngleDeg: 90,
			BadgeText:    "Thinking...",
		},
	})
	if !hasPixelMatching(imgSubtle, 180, 140, 220, 180, isIceBluePixel) {
		t.Fatal("thinking in subtle mode must still render calm ice-blue ring")
	}
}

func TestV078_FluidThinkingSpinAndCometGlideTransition(t *testing.T) {
	mgr := NewOverlayManager(1, false)
	defer mgr.Close()
	st, err := mgr.BindDisplay("main", domain.Size{Width: 1280, Height: 720}, domain.Point{}, 1)
	if err != nil {
		t.Fatalf("BindDisplay: %v", err)
	}
	mgr.SetActionMotionMode(config.ActionMotionFull)

	baseG := runtime.NumGoroutine()
	tokThink := mgr.ApplyExecutionVisual(1, "main", &ActionFeedbackVisual{
		Phase:     "thinking",
		Target:    domain.Point{X: 100, Y: 100},
		BadgeText: "Thinking...",
	})
	if tokThink == 0 {
		t.Fatal("expected non-zero token for thinking")
	}

	// Wait for thinking spin animation to advance SpinAngleDeg.
	deadline := time.Now().Add(400 * time.Millisecond)
	var spun float64
	for time.Now().Before(deadline) {
		fb := st.VisualOptions().ActionFeedback
		if fb != nil && fb.SpinAngleDeg > 10 {
			spun = fb.SpinAngleDeg
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if spun <= 10 {
		t.Fatalf("expected thinking SpinAngleDeg to advance > 10°, got %.2f°", spun)
	}

	// Deep-copy isolation check on GlideOrigin.
	origPt := domain.Point{X: 100, Y: 100}
	fbDirect := &ActionFeedbackVisual{
		Phase:       "executing",
		ActionKind:  "click",
		Target:      domain.Point{X: 300, Y: 220},
		GlideOrigin: &origPt,
	}
	cp := cloneActionFeedback(fbDirect)
	origPt.X = 999
	if cp.GlideOrigin == nil || cp.GlideOrigin.X != 100 {
		t.Fatalf("GlideOrigin was not deep-cloned: %+v", cp.GlideOrigin)
	}

	// Transition thinking (100,100) -> executing (340,240) (dist > 28px): must attach GlideOrigin and comet-glide!
	tokExec := mgr.ApplyExecutionVisual(1, "main", &ActionFeedbackVisual{
		Phase:      "executing",
		ActionKind: "click",
		Target:     domain.Point{X: 340, Y: 240},
		BadgeText:  "Click",
	})
	if tokExec <= tokThink {
		t.Fatalf("expected token to advance: think=%d exec=%d", tokThink, tokExec)
	}
	initFB := st.VisualOptions().ActionFeedback
	if initFB == nil || initFB.GlideOrigin == nil || *initFB.GlideOrigin != (domain.Point{X: 100, Y: 100}) {
		t.Fatalf("expected GlideOrigin=(100,100) on >=28px move, got %+v", initFB)
	}

	sawMidGlide := false
	sawSettled := false
	endDeadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(endDeadline) {
		fb := st.VisualOptions().ActionFeedback
		if fb == nil {
			t.Fatal("executing feedback unexpectedly cleared")
		}
		if fb.GlideProgress > 0 && fb.GlideProgress < 1.0 && fb.MorphFactor > 0 {
			sawMidGlide = true
		}
		if fb.GlideProgress >= 1.0 && fb.MorphFactor == 0 && fb.Progress >= 1.0 {
			sawSettled = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !sawMidGlide {
		t.Fatal("expected to observe in-flight comet glide with 0 < GlideProgress < 1 and MorphFactor > 0")
	}
	if !sawSettled {
		t.Fatalf("expected glide to settle at GlideProgress=1.0 MorphFactor=0 Progress=1.0, got %+v", st.VisualOptions().ActionFeedback)
	}

	// Small move (< 28px) must NOT attach GlideOrigin.
	mgr.ApplyExecutionVisual(1, "main", &ActionFeedbackVisual{
		Phase:      "executing",
		ActionKind: "click",
		Target:     domain.Point{X: 350, Y: 248}, // dist ~12.8px
		BadgeText:  "Click",
	})
	if smallFB := st.VisualOptions().ActionFeedback; smallFB == nil || smallFB.GlideOrigin != nil {
		t.Fatalf("move < 28px must not attach GlideOrigin, got %+v", smallFB)
	}

	// Drag action must NOT attach GlideOrigin.
	mgr.ApplyExecutionVisual(1, "main", &ActionFeedbackVisual{
		Phase:      "executing",
		ActionKind: "drag",
		From:       domain.Point{X: 50, Y: 50},
		Target:     domain.Point{X: 500, Y: 400},
		BadgeText:  "Drag",
	})
	if dragFB := st.VisualOptions().ActionFeedback; dragFB == nil || dragFB.GlideOrigin != nil {
		t.Fatalf("drag action must not attach GlideOrigin, got %+v", dragFB)
	}

	// Takeover and ClearExecutionVisual must reset lastExecPos so subsequent executing has no stale GlideOrigin.
	mgr.ApplyExecutionVisual(1, "main", &ActionFeedbackVisual{
		Phase:     "takeover",
		Target:    domain.Point{X: 500, Y: 400},
		BadgeText: "Took over",
	})
	mgr.ApplyExecutionVisual(1, "main", &ActionFeedbackVisual{
		Phase:      "executing",
		ActionKind: "click",
		Target:     domain.Point{X: 120, Y: 120},
		BadgeText:  "Click",
	})
	if afterTO := st.VisualOptions().ActionFeedback; afterTO == nil || afterTO.GlideOrigin != nil {
		t.Fatalf("post-takeover executing must not glide from stale position, got %+v", afterTO)
	}
	mgr.ClearExecutionVisual()
	mgr.ApplyExecutionVisual(1, "main", &ActionFeedbackVisual{
		Phase:      "executing",
		ActionKind: "click",
		Target:     domain.Point{X: 600, Y: 400},
		BadgeText:  "Click",
	})
	if afterClear := st.VisualOptions().ActionFeedback; afterClear == nil || afterClear.GlideOrigin != nil {
		t.Fatalf("post-clear executing must not glide from stale position, got %+v", afterClear)
	}

	// Zero goroutine leak after Close().
	mgr.ApplyExecutionVisual(1, "main", &ActionFeedbackVisual{
		Phase:     "thinking",
		Target:    domain.Point{X: 200, Y: 200},
		BadgeText: "Thinking...",
	})
	time.Sleep(25 * time.Millisecond)
	mgr.Close()
	if got := runtime.NumGoroutine(); got > baseG+1 {
		t.Fatalf("possible goroutine leak after Close(): before=%d after=%d", baseG, got)
	}
}

func TestV078_FluidCometGlideAndSemanticShapes(t *testing.T) {
	// 1. In-flight comet glide renders tapered ice-blue ribbon between GlideOrigin and Target.
	origin := domain.Point{X: 80, Y: 200}
	imgGlide := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionFull,
		ActionFeedback: &ActionFeedbackVisual{
			Phase:         "executing",
			ActionKind:    "click",
			Target:        domain.Point{X: 320, Y: 200},
			GlideOrigin:   &origin,
			GlideProgress: 0.65,
			MorphFactor:   0.92,
			BadgeText:     "Click",
		},
	})
	if !hasPixelMatching(imgGlide, 100, 150, 260, 230, isIceBluePixel) {
		t.Fatal("in-flight FluidCursor glide must render tapered ice-blue comet trail pixels")
	}

	// 2. Arrived GlideProgress=1.0 still respects V074 zero-overlap for click.
	imgArrived := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionFull,
		ActionFeedback: &ActionFeedbackVisual{
			Phase:         "executing",
			ActionKind:    "click",
			Target:        domain.Point{X: 200, Y: 170},
			GlideOrigin:   &origin,
			GlideProgress: 1.0,
			MorphFactor:   0,
			Progress:      0.5,
			BadgeText:     "Click",
		},
	})
	if hasNonBgPixels(imgArrived, color.RGBA{}, 203, 173, 207, 177) {
		t.Fatal("arrived executing click must NOT render overlapping dart inside center")
	}

	// 3. Semantic shapes: type (I-Beam), scroll (chevrons), open_url, open_app across Full/Subtle/Off.
	modes := []config.ActionMotionMode{config.ActionMotionFull, config.ActionMotionSubtle, config.ActionMotionOff}
	for _, kind := range []string{"type", "scroll", "open_url", "open_app"} {
		for _, mode := range modes {
			img := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
				ActionMotionMode: mode,
				ActionFeedback: &ActionFeedbackVisual{
					Phase:      "executing",
					ActionKind: kind,
					Target:     domain.Point{X: 200, Y: 170},
					Progress:   0.35,
					BadgeText:  kind,
				},
			})
			if mode == config.ActionMotionOff {
				if hasPixelMatching(img, 0, 0, 480, 360, isNonZeroAlpha) {
					t.Fatalf("kind=%s mode=off must emit zero pixels", kind)
				}
				continue
			}
			switch kind {
			case "type":
				// Center I-Beam vertical bar passes through (200, 170).
				if !hasPixelMatching(img, 198, 165, 203, 176, isIceBluePixel) {
					t.Fatalf("kind=type mode=%s must render I-Beam caret inside guidance ring", mode)
				}
			case "scroll":
				// Scroll chevrons sit above and below center at (200, 164..167) and (200, 173..176).
				if !hasPixelMatching(img, 195, 160, 206, 169, isIceBluePixel) || !hasPixelMatching(img, 195, 172, 206, 181, isIceBluePixel) {
					t.Fatalf("kind=scroll mode=%s must render up/down scroll chevrons inside guidance ring", mode)
				}
			case "open_url", "open_app":
				// Outer launch arc radius in Full at prog=0.35 is 17.5, in Subtle is 19.0 -> top around y=150..153.
				if !hasPixelMatching(img, 195, 148, 205, 155, isIceBluePixel) {
					t.Fatalf("kind=%s mode=%s must render outer concentric launch arc pulse", kind, mode)
				}
			}
		}
	}

	// 4. Degenerate 0x0 bounds and NaN/Inf inputs must never panic.
	nanPt := domain.Point{X: math.NaN(), Y: math.Inf(1)}
	_ = renderPainterFn(t, 120, 120, func(p *mygoui.Painter, _ mygoui.Rect) {
		PaintAnnotationsWithOptions(p, mygoui.Rect{}, nil, OverlayPaintOptions{
			ActionMotionMode: config.ActionMotionFull,
			ActionFeedback: &ActionFeedbackVisual{
				Phase:         "thinking",
				Target:        nanPt,
				GlideOrigin:   &nanPt,
				GlideProgress: math.NaN(),
				MorphFactor:   math.Inf(-1),
				SpinAngleDeg:  math.NaN(),
			},
		})
		PaintAnnotationsWithOptions(p, mygoui.Rect{X: float32(math.NaN()), Y: 0, W: 100, H: 100}, nil, OverlayPaintOptions{
			ActionMotionMode: config.ActionMotionFull,
			SystemFluidCursor: &SystemFluidCursorVisual{
				Position:   nanPt,
				SpeedPxSec: math.NaN(),
				ClickPulse: math.Inf(1),
			},
		})
	})
}

func TestV078_FluidSystemCursorSpeedMorphShapesAndYield(t *testing.T) {
	trail := []domain.Point{
		{X: 80, Y: 180},
		{X: 120, Y: 175},
		{X: 165, Y: 168},
		{X: 210, Y: 160},
	}

	// 1. Stationary (0 px/s): crisp shape rendered, strictly ZERO trail pixels behind cursor!
	imgSlow := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionFull,
		SystemFluidCursor: &SystemFluidCursorVisual{
			Position:   domain.Point{X: 250, Y: 155},
			Trail:      trail,
			SpeedPxSec: 0,
			Shape:      "arrow",
			Preset:     "skydive",
		},
	})
	if !hasPixelMatching(imgSlow, 248, 153, 276, 180, isNonZeroAlpha) {
		t.Fatal("stationary SystemFluidCursor arrow must render crisp shape at Position")
	}
	if hasPixelMatching(imgSlow, 75, 155, 220, 195, isNonZeroAlpha) {
		t.Fatal("stationary SystemFluidCursor (SpeedPxSec=0) must draw ZERO trail pixels")
	}

	// 2. Fast (1100 px/s): full comet trail under Full mode; suppressed under Subtle and Off.
	imgFast := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionFull,
		SystemFluidCursor: &SystemFluidCursorVisual{
			Position:   domain.Point{X: 250, Y: 155},
			Trail:      trail,
			SpeedPxSec: 1100,
			Shape:      "arrow",
			Preset:     "skydive",
		},
	})
	if !hasPixelMatching(imgFast, 90, 160, 220, 190, isIceBluePixel) {
		t.Fatal("fast SystemFluidCursor (1100 px/s) must render ice-blue comet trail pixels")
	}

	imgFastSubtle := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionSubtle,
		SystemFluidCursor: &SystemFluidCursorVisual{
			Position:   domain.Point{X: 250, Y: 155},
			Trail:      trail,
			SpeedPxSec: 1100,
			Shape:      "arrow",
		},
	})
	if hasPixelMatching(imgFastSubtle, 75, 155, 220, 195, isNonZeroAlpha) {
		t.Fatal("subtle mode must suppress SystemFluidCursor comet trail")
	}

	// 3. All shapes, presets, and click pulse render cleanly.
	shapes := []string{"arrow", "ibeam", "hand", "crosshair", "resize_ew", "resize_ns"}
	presets := []string{"skydive", "mist", "obsidian"}
	for _, sh := range shapes {
		for _, preset := range presets {
			img := renderCanvasWithOptions(t, 240, 240, nil, nil, OverlayPaintOptions{
				ActionMotionMode: config.ActionMotionFull,
				SystemFluidCursor: &SystemFluidCursorVisual{
					Position:   domain.Point{X: 120, Y: 120},
					SpeedPxSec: 0,
					Shape:      sh,
					Preset:     preset,
					ClickPulse: 0.45,
				},
			})
			if !hasPixelMatching(img, 90, 90, 155, 155, isNonZeroAlpha) {
				t.Fatalf("shape=%s preset=%s rendered no pixels", sh, preset)
			}
		}
	}

	// 4. Automatic yield: SystemFluidCursor MUST emit ZERO pixels when ActionFeedback or GhostCursor is active!
	imgYieldFB := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionFull,
		ActionFeedback: &ActionFeedbackVisual{
			Phase:     "thinking",
			Target:    domain.Point{X: 60, Y: 60},
			BadgeText: "Thinking...",
		},
		SystemFluidCursor: &SystemFluidCursorVisual{
			Position:   domain.Point{X: 380, Y: 280},
			Trail:      []domain.Point{{X: 320, Y: 280}},
			SpeedPxSec: 1100,
			Shape:      "arrow",
		},
	})
	if hasPixelMatching(imgYieldFB, 300, 250, 420, 320, isNonZeroAlpha) {
		t.Fatal("SystemFluidCursor must yield completely when ActionFeedback is active")
	}

	imgYieldGC := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionFull,
		GhostCursor: &GhostCursorVisual{
			Waypoints: []domain.Point{{X: 40, Y: 40}, {X: 80, Y: 60}},
			Progress:  1.0,
		},
		SystemFluidCursor: &SystemFluidCursorVisual{
			Position:   domain.Point{X: 380, Y: 280},
			Trail:      []domain.Point{{X: 320, Y: 280}},
			SpeedPxSec: 1100,
			Shape:      "arrow",
		},
	})
	if hasPixelMatching(imgYieldGC, 300, 250, 420, 320, isNonZeroAlpha) {
		t.Fatal("SystemFluidCursor must yield completely when GhostCursor is active")
	}

	// 5. OverlayManager.SetSystemFluidCursor updates ONLY target display, clears others, deep-clones Trail,
	//    and preserves Annotations + ActionFeedback.
	mgr := NewOverlayManager(1, false)
	defer mgr.Close()
	st1, err := mgr.BindDisplay("disp-1", domain.Size{Width: 1280, Height: 720}, domain.Point{}, 1)
	if err != nil {
		t.Fatalf("BindDisplay disp-1: %v", err)
	}
	st2, err := mgr.BindDisplay("disp-2", domain.Size{Width: 1920, Height: 1080}, domain.Point{}, 1)
	if err != nil {
		t.Fatalf("BindDisplay disp-2: %v", err)
	}
	if err := mgr.Apply("disp-1", 1, dsl.AnnotationCommand{
		Op:     dsl.AnnotCircle,
		ID:     "keep-c",
		Points: []domain.Point{{X: 200, Y: 200}},
		Radius: 20,
	}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	mgr.ApplyExecutionVisual(1, "disp-1", &ActionFeedbackVisual{
		Phase:     "pending_approval",
		Target:    domain.Point{X: 150, Y: 150},
		BadgeText: "Pending",
	})

	inputTrail := []domain.Point{{X: 10, Y: 20}, {X: 30, Y: 40}}
	mgr.SetSystemFluidCursor("disp-1", &SystemFluidCursorVisual{
		Position:   domain.Point{X: 50, Y: 60},
		Trail:      inputTrail,
		SpeedPxSec: 800,
		Shape:      "ibeam",
		Preset:     "obsidian",
	})
	inputTrail[0].X = 999
	got1 := st1.VisualOptions().SystemFluidCursor
	if got1 == nil || len(got1.Trail) != 2 || got1.Trail[0].X != 10 {
		t.Fatalf("Trail was not deep-cloned on disp-1: %+v", got1)
	}
	if _, items, _ := mgr.SnapshotDisplay("disp-1"); len(items) != 1 {
		t.Fatalf("SetSystemFluidCursor disturbed annotations: len=%d", len(items))
	}
	if st1.VisualOptions().ActionFeedback == nil {
		t.Fatal("SetSystemFluidCursor disturbed ActionFeedback")
	}

	// Switching cursor to disp-2 must clear disp-1 while leaving annotations/feedback intact.
	mgr.SetSystemFluidCursor("disp-2", &SystemFluidCursorVisual{
		Position:   domain.Point{X: 400, Y: 300},
		SpeedPxSec: 400,
		Shape:      "hand",
	})
	if st1.VisualOptions().SystemFluidCursor != nil {
		t.Fatal("expected disp-1 SystemFluidCursor cleared when cursor moved to disp-2")
	}
	if st2.VisualOptions().SystemFluidCursor == nil || st2.VisualOptions().SystemFluidCursor.Shape != "hand" {
		t.Fatalf("expected disp-2 SystemFluidCursor set to hand, got %+v", st2.VisualOptions().SystemFluidCursor)
	}

	// Off mode clears SystemFluidCursor so Off -> Full does not resurrect stale pointer trail.
	mgr.SetActionMotionMode(config.ActionMotionOff)
	mgr.SetActionMotionMode(config.ActionMotionFull)
	if st2.VisualOptions().SystemFluidCursor != nil {
		t.Fatal("Off -> Full resurrected stale SystemFluidCursor")
	}

	// Nil clears everything cleanly.
	mgr.SetSystemFluidCursor("disp-2", &SystemFluidCursorVisual{Position: domain.Point{X: 10, Y: 10}})
	mgr.SetSystemFluidCursor("", nil)
	if st2.VisualOptions().SystemFluidCursor != nil {
		t.Fatal("nil SetSystemFluidCursor did not clear disp-2")
	}
}
