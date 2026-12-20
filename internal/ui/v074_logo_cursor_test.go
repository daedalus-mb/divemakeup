package ui

import (
	"image"
	"image/color"
	"math"
	"runtime"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
)

func renderPainterFn(t *testing.T, w, h float32, draw func(p *mygoui.Painter, r mygoui.Rect)) *image.RGBA {
	t.Helper()
	mygoui.TakeTurn(t)
	tt := mygoui.NewTester(func() {
		ctx := mygoui.Current()
		applyTransparentRoot(ctx, false)
		mygoui.Box().Style(overlayRoot).Draw(draw)
	}, w, h)
	defer tt.Close()
	tt.Frame()
	return tt.Image()
}

func hasPixelMatching(img *image.RGBA, x0, y0, x1, y1 int, match func(color.RGBA) bool) bool {
	b := img.Bounds()
	for y := max(y0, b.Min.Y); y < min(y1, b.Max.Y); y++ {
		for x := max(x0, b.Min.X); x < min(x1, b.Max.X); x++ {
			if match(img.RGBAAt(x, y)) {
				return true
			}
		}
	}
	return false
}

func TestLogoCursorDartTipAnchorPrecision(t *testing.T) {
	sizes := []float32{20, 22, 24, 26, 28}
	const tipX, tipY float32 = 312.5, 198.25

	for _, sz := range sizes {
		pts := BuildLogoCursorDartPoints(tipX, tipY, sz)
		if len(pts) < 16 {
			t.Fatalf("size=%v: expected rounded polygon points, got %d", sz, len(pts))
		}
		minDist := math.Inf(1)
		for _, pt := range pts {
			d := math.Hypot(float64(pt[0]-tipX), float64(pt[1]-tipY))
			if d < minDist {
				minDist = d
			}
		}
		if minDist >= 0.05 {
			t.Fatalf("size=%v: tip anchor error %.4f DIP >= 0.05 DIP", sz, minDist)
		}
		if BuildLogoCursorDartPath(tipX, tipY, sz) == nil {
			t.Fatalf("size=%v: BuildLogoCursorDartPath returned nil", sz)
		}
	}

	if pts := BuildLogoCursorDartPoints(0, 0, 0); pts != nil {
		t.Fatalf("expected nil points for zero sizeDIP, got %d", len(pts))
	}
	if pts := BuildLogoCursorDartPoints(float32(math.NaN()), 0, 22); pts != nil {
		t.Fatalf("expected nil points for NaN tipX, got %d", len(pts))
	}
}

func TestLogoGuidanceArc270DegOpenGapGeometry(t *testing.T) {
	const (
		cx, cy float32 = 200, 200
		radius float32 = 40
	)
	pts := BuildLogoGuidanceArcPoints(cx, cy, radius, 72)
	if len(pts) != 73 {
		t.Fatalf("expected 73 arc sample points, got %d", len(pts))
	}
	for i, pt := range pts {
		ang := math.Atan2(float64(pt[1]-cy), float64(pt[0]-cx)) * 180.0 / math.Pi
		if ang > 0.01 && ang < 89.99 {
			t.Fatalf("point %d at angle %.2f° leaked into bottom-right open gap (0°..90°)", i, ang)
		}
	}
	var totalSweep float64
	for i := 1; i < len(pts); i++ {
		a0 := math.Atan2(float64(pts[i-1][1]-cy), float64(pts[i-1][0]-cx)) * 180.0 / math.Pi
		a1 := math.Atan2(float64(pts[i][1]-cy), float64(pts[i][0]-cx)) * 180.0 / math.Pi
		delta := a1 - a0
		for delta > 180 {
			delta -= 360
		}
		for delta < -180 {
			delta += 360
		}
		totalSweep += delta
	}
	if math.Abs(totalSweep-270.0) > 0.1 {
		t.Fatalf("expected exact 270.0° arc sweep (±0.1°), got %.4f°", totalSweep)
	}

	// Rasterize canonical 270° arc and confirm pixels at 225° (top-left) and ZERO pixels inside 45° gap.
	img := renderPainterFn(t, 400, 400, func(p *mygoui.Painter, _ mygoui.Rect) {
		arc := BuildLogoGuidanceArcPath(cx, cy, radius, 64)
		p.StrokePath(arc, 4, s.Hex(LogoRingMidHex))
	})
	tlX := int(math.Round(float64(cx) + float64(radius)*math.Cos(225*math.Pi/180)))
	tlY := int(math.Round(float64(cy) + float64(radius)*math.Sin(225*math.Pi/180)))
	if !hasNonBgPixels(img, color.RGBA{}, tlX-3, tlY-3, tlX+4, tlY+4) {
		t.Fatalf("expected arc pixels at top-left 225° (%d,%d)", tlX, tlY)
	}
	gapX := int(math.Round(float64(cx) + float64(radius)*math.Cos(45*math.Pi/180)))
	gapY := int(math.Round(float64(cy) + float64(radius)*math.Sin(45*math.Pi/180)))
	if hasNonBgPixels(img, color.RGBA{}, gapX-6, gapY-6, gapX+7, gapY+7) {
		t.Fatalf("expected ZERO arc pixels inside bottom-right 45° gap (%d,%d)", gapX, gapY)
	}

	// Confirm paintClickRipple also keeps bottom-right 45° quadrant open!
	imgRipple := renderCanvasWithOptions(t, 400, 400, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionFull,
		ClickRipples:     []ClickRippleVisual{{X: 200, Y: 200, Progress: 0.6}}, // outerR = 25.6
	})
	const rOut = 25.6
	rTLX := int(math.Round(200 + rOut*math.Cos(225*math.Pi/180)))
	rTLY := int(math.Round(200 + rOut*math.Sin(225*math.Pi/180)))
	if !hasNonBgPixels(imgRipple, color.RGBA{}, rTLX-3, rTLY-3, rTLX+4, rTLY+4) {
		t.Fatalf("expected click ripple pixels at top-left 225° (%d,%d)", rTLX, rTLY)
	}
	rGapX := int(math.Round(200 + rOut*math.Cos(45*math.Pi/180)))
	rGapY := int(math.Round(200 + rOut*math.Sin(45*math.Pi/180)))
	if hasNonBgPixels(imgRipple, color.RGBA{}, rGapX-5, rGapY-5, rGapX+6, rGapY+6) {
		t.Fatalf("expected ZERO click ripple pixels inside bottom-right 45° gap (%d,%d)", rGapX, rGapY)
	}
}

func TestActionMotionModesFullSubtleOffAndFollowSystem(t *testing.T) {
	cases := []struct {
		mode   config.ActionMotionMode
		reduce bool
		want   string
	}{
		{config.ActionMotionFollowSystem, false, "full"},
		{config.ActionMotionFollowSystem, true, "subtle"},
		{"", false, "full"},
		{"", true, "subtle"},
		{config.ActionMotionFull, true, "full"},
		{config.ActionMotionSubtle, false, "subtle"},
		{config.ActionMotionOff, false, "off"},
		{config.ActionMotionOff, true, "off"},
	}
	for _, tc := range cases {
		if got := resolveEffectiveActionMotion(tc.mode, tc.reduce); got != tc.want {
			t.Fatalf("mode=%q reduce=%v: got %q want %q", tc.mode, tc.reduce, got, tc.want)
		}
	}

	items := []dsl.AnnotationCommand{
		{Op: dsl.AnnotCircle, ID: "static-c", Points: []domain.Point{{X: 120, Y: 120}}, Radius: 24, Color: "#3B82F6"},
	}
	gc := &GhostCursorVisual{
		Waypoints: []domain.Point{{X: 250, Y: 220}, {X: 450, Y: 220}},
		Progress:  0.8,
		Color:     LogoCursorMidHex,
		Label:     "Move",
	}
	ripples := []ClickRippleVisual{{X: 450, Y: 220, Progress: 0.4}}
	fb := &ActionFeedbackVisual{Phase: "pending_approval", ActionKind: "click", Target: domain.Point{X: 300, Y: 340}, BadgeText: "Pending"}

	// ActionMotionOff: static circle MUST render; ripple, ghost cursor, and action feedback MUST emit ZERO pixels.
	imgOff := renderCanvasWithOptions(t, 640, 480, nil, items, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionOff,
		GhostCursor:      gc,
		ClickRipples:     ripples,
		ActionFeedback:   fb,
	})
	if !hasNonBgPixels(imgOff, color.RGBA{}, 116, 92, 124, 100) {
		t.Fatal("static circle annotation must remain visible when ActionMotionMode is off")
	}
	if hasNonBgPixels(imgOff, color.RGBA{}, 240, 180, 520, 260) {
		t.Fatal("ActionMotionOff must render ZERO ghost cursor or click ripple pixels")
	}
	if hasNonBgPixels(imgOff, color.RGBA{}, 280, 320, 420, 390) {
		t.Fatal("ActionMotionOff must render ZERO action feedback pixels")
	}

	// ActionMotionFull renders ghost trail near midpoint (330, 220); ActionMotionSubtle suppresses trail.
	imgFull := renderCanvasWithOptions(t, 640, 480, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionFull,
		GhostCursor:      gc,
	})
	if !hasNonBgPixels(imgFull, color.RGBA{}, 325, 215, 335, 225) {
		t.Fatal("ActionMotionFull must render ghost cursor trail along path")
	}
	imgSubtle := renderCanvasWithOptions(t, 640, 480, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionSubtle,
		GhostCursor:      gc,
	})
	if hasNonBgPixels(imgSubtle, color.RGBA{}, 325, 215, 335, 225) {
		t.Fatal("ActionMotionSubtle must suppress ghost cursor trail")
	}
	if !hasNonBgPixels(imgSubtle, color.RGBA{}, 448, 218, 472, 242) {
		t.Fatal("ActionMotionSubtle must still snap and render the Dive Logo cursor dart at final waypoint")
	}
}

func TestActionFeedbackAllFivePhases(t *testing.T) {
	isAmber := func(c color.RGBA) bool { return c.A > 180 && c.R > 200 && c.G > 110 && c.B < 80 }
	isRed := func(c color.RGBA) bool { return c.A > 180 && c.R > 200 && c.G < 110 && c.B < 110 }
	isBlue := func(c color.RGBA) bool { return c.A > 120 && c.B > 180 && int(c.B) > int(c.R)+40 }

	// 1. pending_approval: amber Logo dart + optional TargetRect, NO click ripple!
	tr := domain.Rect{X: 160, Y: 140, Width: 80, Height: 60}
	imgPending := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionFull,
		ActionFeedback: &ActionFeedbackVisual{
			Phase:      "pending_approval",
			ActionKind: "click",
			Target:     domain.Point{X: 200, Y: 170},
			TargetRect: &tr,
			Progress:   0.5,
			BadgeText:  "Pending",
		},
	})
	if !hasPixelMatching(imgPending, 200, 170, 222, 192, isAmber) {
		t.Fatal("pending_approval must render amber Logo cursor dart at target")
	}
	if !hasPixelMatching(imgPending, 158, 138, 166, 146, isAmber) {
		t.Fatal("pending_approval must render amber TargetRect outline")
	}
	// TargetRect fill uses subtle A=0.10 (~26), whereas a click ripple stroke has high opacity (A>100).
	// Assert zero ripple-strength pixels inside the interior band AND zero pixels strictly outside darkRect top (y=140-4=136) at Progress=0.5 (outerR=23 -> y=147).
	if hasPixelMatching(imgPending, 195, 149, 205, 159, func(c color.RGBA) bool { return c.A > 80 }) {
		t.Fatal("pending_approval must NOT render click ripple pixels")
	}
	// Also test pending_approval with no TargetRect at Progress=0.6: strictly ZERO ripple pixels at 270° top (200,144).
	imgPendingNoRect := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionFull,
		ActionFeedback: &ActionFeedbackVisual{
			Phase:      "pending_approval",
			ActionKind: "click",
			Target:     domain.Point{X: 200, Y: 170},
			Progress:   0.6,
			BadgeText:  "Pending",
		},
	})
	if hasNonBgPixels(imgPendingNoRect, color.RGBA{}, 195, 140, 205, 155) {
		t.Fatal("pending_approval (no TargetRect) must NOT render click ripple arc above target")
	}

	// 2. executing (click): NO overlapping dart inside (tx+3..tx+9, ty+3..ty+9); 270° cobalt halo + ripple!
	imgExec := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionFull,
		ActionFeedback: &ActionFeedbackVisual{
			Phase:      "executing",
			ActionKind: "click",
			Target:     domain.Point{X: 200, Y: 170},
			Progress:   0.5,
			BadgeText:  "Clicking",
		},
	})
	if hasNonBgPixels(imgExec, color.RGBA{}, 203, 173, 207, 177) {
		t.Fatal("executing phase must NOT render an overlapping cursor dart inside the target center")
	}
	if !hasPixelMatching(imgExec, 182, 152, 196, 166, isBlue) {
		t.Fatal("executing phase must render 270° cobalt guidance halo at top-left 225°")
	}
	// Expanding ripple at Progress=0.5 has outerR=23 -> top at (200, 147).
	if !hasPixelMatching(imgExec, 196, 143, 204, 152, isBlue) {
		t.Fatal("executing click phase in full mode must render expanding 270° click ripple")
	}

	// 2b. executing (drag): draws high-contrast drag trajectory line from From to Target.
	imgDrag := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionFull,
		ActionFeedback: &ActionFeedbackVisual{
			Phase:      "executing",
			ActionKind: "drag",
			From:       domain.Point{X: 80, Y: 170},
			Target:     domain.Point{X: 280, Y: 170},
			Progress:   0.75,
			BadgeText:  "Dragging",
		},
	})
	if !hasPixelMatching(imgDrag, 140, 166, 160, 174, isBlue) {
		t.Fatal("executing drag phase must render drag trajectory line between From and Target")
	}

	// 3. completed: renders fading arc at Progress=0.3; suppressed in subtle when Progress=1.0.
	imgComp := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionFull,
		ActionFeedback: &ActionFeedbackVisual{
			Phase:    "completed",
			Target:   domain.Point{X: 200, Y: 170},
			Progress: 0.3,
		},
	})
	if !hasPixelMatching(imgComp, 182, 152, 205, 162, isBlue) {
		t.Fatal("completed phase at progress=0.3 must render fading 270° completion arc")
	}
	imgCompDone := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionSubtle,
		ActionFeedback: &ActionFeedbackVisual{
			Phase:    "completed",
			Target:   domain.Point{X: 200, Y: 170},
			Progress: 1.0,
		},
	})
	if hasNonBgPixels(imgCompDone, color.RGBA{}, 170, 140, 230, 200) {
		t.Fatal("completed phase in subtle mode at progress=1.0 should suppress arc")
	}

	// 4. denied: red TargetRect outline + pill, ZERO click ripple!
	imgDenied := renderCanvasWithOptions(t, 480, 360, nil, nil, OverlayPaintOptions{
		ActionMotionMode: config.ActionMotionFull,
		ActionFeedback: &ActionFeedbackVisual{
			Phase:      "denied",
			ActionKind: "click",
			Target:     domain.Point{X: 200, Y: 170},
			TargetRect: &tr,
			Progress:   0.5,
			BadgeText:  "Not approved",
		},
	})
	if !hasPixelMatching(imgDenied, 158, 138, 166, 146, isRed) {
		t.Fatal("denied phase must render red TargetRect outline")
	}
	if hasPixelMatching(imgDenied, 195, 149, 205, 159, func(c color.RGBA) bool { return c.A > 80 }) {
		t.Fatal("denied phase must NOT render click ripple pixels")
	}

	// 5. takeover: OverlayManager clears blue executing/ghost visuals and renders calm amber pill with ZERO blue halo!
	mgr := NewOverlayManager(1, false)
	defer mgr.Close()
	store, err := mgr.BindDisplay("main", domain.Size{Width: 480, Height: 360}, domain.Point{}, 1)
	if err != nil {
		t.Fatalf("BindDisplay: %v", err)
	}
	store.SetGhostCursor(&GhostCursorVisual{
		Waypoints: []domain.Point{{X: 100, Y: 100}, {X: 200, Y: 170}},
		Progress:  0.8,
	})
	store.SetClickRipples([]ClickRippleVisual{{X: 200, Y: 170, Progress: 0.4}})
	mgr.ApplyExecutionVisual(1, "main", &ActionFeedbackVisual{
		Phase:     "takeover",
		Target:    domain.Point{X: 200, Y: 170},
		BadgeText: "You took over",
	})
	vo := store.VisualOptions()
	if vo.GhostCursor != nil || len(vo.ClickRipples) != 0 {
		t.Fatalf("takeover must clear blue ghost cursor and click ripples, got %+v", vo)
	}
	imgTakeover := renderCanvasWithOptions(t, 480, 360, nil, nil, vo)
	if hasPixelMatching(imgTakeover, 0, 0, 480, 360, isBlue) {
		t.Fatal("takeover phase must render ZERO blue halo/trail pixels")
	}
	if !hasPixelMatching(imgTakeover, 208, 178, 340, 220, isAmber) {
		t.Fatal("takeover phase must render calm amber pill")
	}
}

func TestM1LocalArrivalGhostCursorEpochClearAndZeroLeakClose(t *testing.T) {
	mgr := NewOverlayManager(1, false)
	defer mgr.Close()

	store, err := mgr.BindDisplay("disp-1", domain.Size{Width: 1280, Height: 720}, domain.Point{}, 1)
	if err != nil {
		t.Fatalf("BindDisplay: %v", err)
	}
	mgr.SetActionMotionMode(config.ActionMotionFull)

	// First target at (500, 400): local arrival origin MUST be (528, 428), NEVER (0, 0).
	if err := mgr.Apply("disp-1", 1, dsl.AnnotationCommand{
		Op:     dsl.AnnotPointer,
		ID:     "p1",
		Points: []domain.Point{{X: 500, Y: 400}},
	}); err != nil {
		t.Fatalf("Apply p1: %v", err)
	}
	gc1 := store.VisualOptions().GhostCursor
	if gc1 == nil || len(gc1.Waypoints) != 2 {
		t.Fatalf("expected ghost cursor with 2 waypoints after Apply p1, got %+v", gc1)
	}
	if gc1.Waypoints[0] != (domain.Point{X: 528, Y: 428}) || gc1.Waypoints[1] != (domain.Point{X: 500, Y: 400}) {
		t.Fatalf("expected local arrival (528,428)->(500,400), got %+v", gc1.Waypoints)
	}

	// Near subsequent target at (620, 420) (dist <= 600): MUST glide from previous target (500, 400).
	if err := mgr.Apply("disp-1", 1, dsl.AnnotationCommand{
		Op:     dsl.AnnotPointer,
		ID:     "p2",
		Points: []domain.Point{{X: 620, Y: 420}},
	}); err != nil {
		t.Fatalf("Apply p2: %v", err)
	}
	gc2 := store.VisualOptions().GhostCursor
	if gc2 == nil || gc2.Waypoints[0] != (domain.Point{X: 500, Y: 400}) || gc2.Waypoints[1] != (domain.Point{X: 620, Y: 420}) {
		t.Fatalf("expected glide from previous target (500,400)->(620,420), got %+v", gc2)
	}

	// Far subsequent target at (1270, 710) (dist > 600): resets to clamped local offset, NOT (620,420) and NOT (0,0).
	if err := mgr.Apply("disp-1", 1, dsl.AnnotationCommand{
		Op:     dsl.AnnotPointer,
		ID:     "p3",
		Points: []domain.Point{{X: 1270, Y: 710}},
	}); err != nil {
		t.Fatalf("Apply p3: %v", err)
	}
	gc3 := store.VisualOptions().GhostCursor
	if gc3 == nil || gc3.Waypoints[0] != (domain.Point{X: 1279, Y: 719}) || gc3.Waypoints[1] != (domain.Point{X: 1270, Y: 710}) {
		t.Fatalf("expected clamped local offset (1279,719)->(1270,710), got %+v", gc3)
	}

	// Clear-only batch must NOT spawn a ghost cursor.
	if err := mgr.Apply("disp-1", 1, dsl.AnnotationCommand{Op: dsl.AnnotClear}); err != nil {
		t.Fatalf("Apply clear: %v", err)
	}
	if gcClear := store.VisualOptions().GhostCursor; gcClear != nil {
		t.Fatalf("clear-only batch must NOT spawn a ghost cursor, got %+v", gcClear)
	}
	// Label-only batch must NOT spawn a ghost cursor.
	if err := mgr.Apply("disp-1", 1, dsl.AnnotationCommand{
		Op:     dsl.AnnotLabel,
		ID:     "lbl-only",
		Points: []domain.Point{{X: 100, Y: 100}},
		Text:   "Info only",
	}); err != nil {
		t.Fatalf("Apply lbl-only: %v", err)
	}
	if gcLbl := store.VisualOptions().GhostCursor; gcLbl != nil {
		t.Fatalf("label-only batch must NOT spawn a ghost cursor, got %+v", gcLbl)
	}

	// Verify deep-clone isolation on ActionFeedback TargetRect.
	rect := domain.Rect{X: 10, Y: 20, Width: 30, Height: 40}
	tok1 := mgr.ApplyExecutionVisual(1, "disp-1", &ActionFeedbackVisual{
		Phase:      "pending_approval",
		Target:     domain.Point{X: 25, Y: 40},
		TargetRect: &rect,
		BadgeText:  "Pending",
	})
	if tok1 == 0 {
		t.Fatal("expected non-zero token from ApplyExecutionVisual")
	}
	rect.X = 999
	if got := store.VisualOptions().ActionFeedback; got == nil || got.TargetRect == nil || got.TargetRect.X != 10 {
		t.Fatalf("ActionFeedback.TargetRect was not deep-cloned: %+v", got)
	}

	// Stale broker epoch (0) MUST be rejected and NOT clear broker-epoch-1 feedback.
	if tokStale := mgr.ApplyExecutionVisual(0, "disp-1", nil); tokStale != 0 {
		t.Fatalf("expected stale brokerEpoch 0 to return token 0, got %d", tokStale)
	}
	if store.VisualOptions().ActionFeedback == nil {
		t.Fatal("stale ApplyExecutionVisual(0) cleared broker-epoch-1 ActionFeedback")
	}

	// Wrong token ClearExecutionVisualIfToken MUST NOT clear current event.
	if mgr.ClearExecutionVisualIfToken(tok1 + 99) {
		t.Fatal("mismatched token must not clear active ActionFeedback")
	}
	if store.VisualOptions().ActionFeedback == nil {
		t.Fatal("mismatched ClearExecutionVisualIfToken cleared active ActionFeedback")
	}

	// Unconditional ClearExecutionVisual clears ActionFeedback at 0ms while keeping M1 annotations.
	mgr.ClearExecutionVisual()
	if store.VisualOptions().ActionFeedback != nil {
		t.Fatal("ClearExecutionVisual must clear ActionFeedback immediately")
	}
	if _, items, _ := mgr.SnapshotDisplay("disp-1"); len(items) == 0 {
		t.Fatal("ClearExecutionVisual must preserve M1 read-only annotations")
	}

	// Epoch revocation clears everything immediately.
	mgr.ClearAll(2)
	vo := store.VisualOptions()
	if vo.GhostCursor != nil || len(vo.ClickRipples) != 0 || vo.ActionFeedback != nil {
		t.Fatalf("ClearAll(2) must clear all visual cues immediately, got %+v", vo)
	}

	// Zero-leak Close() test: launch an active animation with a 4s pill hold, then Close() must stop it immediately.
	baseG := runtime.NumGoroutine()
	if err := mgr.ApplyBatch(2, 1, 1, []tutor.OverlayBatchItem{
		{DisplayID: "disp-1", Command: dsl.AnnotationCommand{Op: dsl.AnnotPointer, ID: "leak-p", Points: []domain.Point{{X: 300, Y: 300}}}},
		{DisplayID: "disp-1", Command: dsl.AnnotationCommand{Op: dsl.AnnotLabel, ID: "leak-l", Points: []domain.Point{{X: 300, Y: 300}}, Text: "Hold pill"}},
	}); err != nil {
		t.Fatalf("ApplyBatch leak test: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	mgr.Close()
	if got := runtime.NumGoroutine(); got > baseG+1 {
		t.Fatalf("expected animation goroutine stopped cleanly on Close(): before=%d after=%d", baseG, got)
	}
}

func TestV074_OverlayManagerDecoupledEpochsUnboundClearMotionOffAndMoveClearsCache(t *testing.T) {
	mgr := NewOverlayManager(5, false)
	defer mgr.Close()
	st1, err := mgr.BindDisplay("disp-1", domain.Size{Width: 1280, Height: 720}, domain.Point{}, 1)
	if err != nil {
		t.Fatalf("BindDisplay disp-1: %v", err)
	}
	st2, err := mgr.BindDisplay("disp-2", domain.Size{Width: 1920, Height: 1080}, domain.Point{}, 1)
	if err != nil {
		t.Fatalf("BindDisplay disp-2: %v", err)
	}
	mgr.SetActionMotionMode(config.ActionMotionFull)

	// Place an M1 Tutor annotation on UI epoch 5.
	if err := mgr.Apply("disp-1", 5, dsl.AnnotationCommand{
		Op:     dsl.AnnotPointer,
		ID:     "tutor-5",
		Points: []domain.Point{{X: 400, Y: 300}},
	}); err != nil {
		t.Fatalf("Apply tutor-5: %v", err)
	}

	// UI epoch (5) > Broker epoch (1): MUST apply AND preserve M1 Tutor annotation on epoch 5!
	tok1 := mgr.ApplyExecutionVisual(1, "disp-1", &ActionFeedbackVisual{
		Phase:     "pending_approval",
		Target:    domain.Point{X: 100, Y: 100},
		BadgeText: "Pending",
	})
	if tok1 == 0 || st1.VisualOptions().ActionFeedback == nil {
		t.Fatalf("UI epoch 5 > Broker epoch 1 must still paint execution feedback (tok=%d)", tok1)
	}
	if ep, items, _ := mgr.SnapshotDisplay("disp-1"); ep != 5 || len(items) != 1 {
		t.Fatalf("M1 Tutor epoch/annotations poisoned: ep=%d len=%d", ep, len(items))
	}

	// Broker epoch (10) > UI epoch (5): MUST apply AND preserve M1 Tutor epoch 5 and annotations!
	tok2 := mgr.ApplyExecutionVisual(10, "disp-2", &ActionFeedbackVisual{
		Phase:     "executing",
		Target:    domain.Point{X: 200, Y: 200},
		BadgeText: "Clicking",
	})
	if tok2 == 0 || tok2 <= tok1 || st2.VisualOptions().ActionFeedback == nil || st1.VisualOptions().ActionFeedback != nil {
		t.Fatalf("Broker epoch 10 > UI epoch 5 failed or failed to clear disp-1: tok1=%d tok2=%d", tok1, tok2)
	}
	if ep, items, _ := mgr.SnapshotDisplay("disp-1"); ep != 5 || len(items) != 1 {
		t.Fatalf("Broker epoch 10 poisoned UI epoch 5: ep=%d len=%d", ep, len(items))
	}

	// Old token ClearExecutionVisualIfToken(tok1) MUST be a no-op against newer tok2.
	if mgr.ClearExecutionVisualIfToken(tok1) {
		t.Fatal("stale tok1 must not clear newer tok2")
	}
	if st2.VisualOptions().ActionFeedback == nil {
		t.Fatal("stale tok1 cleared disp-2 feedback")
	}

	// Unbound display event MUST clear active cue on disp-2!
	tok3 := mgr.ApplyExecutionVisual(10, "unplugged-display", &ActionFeedbackVisual{
		Phase:     "pending_approval",
		Target:    domain.Point{X: 50, Y: 50},
		BadgeText: "Pending",
	})
	if tok3 <= tok2 {
		t.Fatalf("expected unbound display replacement to advance token: tok2=%d tok3=%d", tok2, tok3)
	}
	if st1.VisualOptions().ActionFeedback != nil || st2.VisualOptions().ActionFeedback != nil {
		t.Fatal("unbound display event left stale active cue on bound display")
	}

	// SetActionMotionMode(Off) clears ghostCursor, clickRipples, and actionFeedback so Off -> Full shows nothing stale.
	st1.SetGhostCursor(&GhostCursorVisual{Waypoints: []domain.Point{{X: 10, Y: 10}, {X: 20, Y: 20}}, Progress: 1})
	st1.SetClickRipples([]ClickRippleVisual{{X: 20, Y: 20, Progress: 0.5}})
	mgr.ApplyExecutionVisual(11, "disp-1", &ActionFeedbackVisual{
		Phase:     "pending_approval",
		Target:    domain.Point{X: 120, Y: 120},
		BadgeText: "Pending",
	})
	mgr.SetActionMotionMode(config.ActionMotionOff)
	mgr.SetActionMotionMode(config.ActionMotionFull)
	vo1 := st1.VisualOptions()
	if vo1.GhostCursor != nil || len(vo1.ClickRipples) != 0 || vo1.ActionFeedback != nil {
		t.Fatalf("Off -> Full resurrected stale visuals: %+v", vo1)
	}

	// NotifyTargetWindowMoved clears lastTargetByDisp so subsequent pointer uses local offset, not pre-move position.
	if err := mgr.Apply("disp-1", 5, dsl.AnnotationCommand{
		Op:     dsl.AnnotPointer,
		ID:     "pre-move",
		Points: []domain.Point{{X: 500, Y: 400}},
	}); err != nil {
		t.Fatalf("Apply pre-move: %v", err)
	}
	if !mgr.NotifyTargetWindowMoved(domain.Rect{X: 0, Y: 0, Width: 800, Height: 600}, domain.Rect{X: 40, Y: 20, Width: 800, Height: 600}) {
		t.Fatal("expected NotifyTargetWindowMoved to trigger clear")
	}
	if err := mgr.Apply("disp-1", 5, dsl.AnnotationCommand{
		Op:     dsl.AnnotPointer,
		ID:     "post-move",
		Points: []domain.Point{{X: 520, Y: 410}},
	}); err != nil {
		t.Fatalf("Apply post-move: %v", err)
	}
	gcAfter := st1.VisualOptions().GhostCursor
	if gcAfter == nil || len(gcAfter.Waypoints) != 2 {
		t.Fatalf("expected ghost cursor after post-move pointer, got %+v", gcAfter)
	}
	wantOrigin := domain.Point{X: 520 + ghostLocalOffsetDIP, Y: 410 + ghostLocalOffsetDIP}
	if gcAfter.Waypoints[0] != wantOrigin {
		t.Fatalf("NotifyTargetWindowMoved did not clear lastTargetByDisp: got origin %+v, want %+v", gcAfter.Waypoints[0], wantOrigin)
	}
}

func TestV074_OverlayManagerSubscriberCloseNoDeadlock(t *testing.T) {
	// 1. ApplyBatch subscriber synchronously calls mgr.Close().
	mgr1 := NewOverlayManager(1, false)
	st1, err := mgr1.BindDisplay("main", domain.Size{Width: 1280, Height: 720}, domain.Point{}, 1)
	if err != nil {
		t.Fatalf("BindDisplay: %v", err)
	}
	mgr1.SetActionMotionMode(config.ActionMotionFull)
	closed1 := make(chan struct{})
	st1.Subscribe(func() {
		select {
		case <-closed1:
			return
		default:
			close(closed1)
			mgr1.Close()
		}
	})
	done1 := make(chan error, 1)
	go func() {
		done1 <- mgr1.Apply("main", 1, dsl.AnnotationCommand{
			Op:     dsl.AnnotPointer,
			ID:     "dl-p",
			Points: []domain.Point{{X: 200, Y: 200}},
		})
	}()
	select {
	case err := <-done1:
		if err != nil {
			t.Fatalf("Apply: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("deadlock: ApplyBatch subscriber calling mgr.Close() hung")
	}

	// 2. ApplyExecutionVisual subscriber synchronously calls mgr.Close().
	mgr2 := NewOverlayManager(1, false)
	st2, err := mgr2.BindDisplay("main", domain.Size{Width: 1280, Height: 720}, domain.Point{}, 1)
	if err != nil {
		t.Fatalf("BindDisplay: %v", err)
	}
	mgr2.SetActionMotionMode(config.ActionMotionFull)
	closed2 := make(chan struct{})
	st2.Subscribe(func() {
		select {
		case <-closed2:
			return
		default:
			close(closed2)
			mgr2.Close()
		}
	})
	done2 := make(chan struct{})
	go func() {
		defer close(done2)
		mgr2.ApplyExecutionVisual(1, "main", &ActionFeedbackVisual{
			Phase:     "executing",
			Target:    domain.Point{X: 200, Y: 200},
			BadgeText: "Clicking",
		})
	}()
	select {
	case <-done2:
	case <-time.After(2 * time.Second):
		t.Fatal("deadlock: ApplyExecutionVisual subscriber calling mgr.Close() hung")
	}
}

func TestV074_OverlayManagerReduceMotionSkipsSubtleTicker(t *testing.T) {
	mgr := NewOverlayManager(1, false)
	defer mgr.Close()
	st, err := mgr.BindDisplay("main", domain.Size{Width: 1280, Height: 720}, domain.Point{}, 1)
	if err != nil {
		t.Fatalf("BindDisplay: %v", err)
	}
	mgr.SetActionMotionMode(config.ActionMotionFollowSystem)
	mgr.SetReduceMotion(true)
	baseG := runtime.NumGoroutine()
	if err := mgr.ApplyBatch(1, 1, 1, []tutor.OverlayBatchItem{
		{DisplayID: "main", Command: dsl.AnnotationCommand{Op: dsl.AnnotPointer, ID: "rm-p", Points: []domain.Point{{X: 200, Y: 200}}}},
		{DisplayID: "main", Command: dsl.AnnotationCommand{Op: dsl.AnnotLabel, ID: "rm-l", Points: []domain.Point{{X: 200, Y: 200}}, Text: "Static pill"}},
	}); err != nil {
		t.Fatalf("ApplyBatch: %v", err)
	}
	gc := st.VisualOptions().GhostCursor
	if gc == nil || gc.Progress != 1.0 {
		t.Fatalf("expected snapped ghost cursor (Progress=1.0) under ReduceMotion, got %+v", gc)
	}
	if got := runtime.NumGoroutine(); got > baseG {
		t.Fatalf("follow_system + ReduceMotion must not spawn pill fade ticker goroutines: before=%d after=%d", baseG, got)
	}
}
