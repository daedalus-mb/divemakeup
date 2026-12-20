package ui

import (
	"context"
	"errors"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
	"github.com/web-casa/divemakeup/internal/media"
)

func TestInterpolatePolylineProgressSkipsZeroLengthSegmentsWithoutTruncating(t *testing.T) {
	// Leading, middle, and tiny (<=1e-6) duplicate segments MUST NOT truncate remaining vertices.
	pts := []domain.Point{
		{X: 0, Y: 0},
		{X: 0, Y: 0},
		{X: 50, Y: 0},
		{X: 50, Y: 5e-7},
		{X: 100, Y: 0},
		{X: 100, Y: 100},
	}

	got75 := InterpolatePolylineProgress(pts, 0.75, false)
	last := got75[len(got75)-1]
	// Total length = 200; 75% = 150 -> (100, 50).
	if math.Abs(last.X-100) > 1e-3 || math.Abs(last.Y-50) > 1e-3 {
		t.Fatalf("expected progress 0.75 to reach (100,50) past duplicate/tiny segments, got %+v (last=%+v)", got75, last)
	}

	// Exact boundary right across duplicate point MUST NOT stop early before segment 2.
	dups := []domain.Point{
		{X: 0, Y: 0},
		{X: 50, Y: 0},
		{X: 50, Y: 0},
		{X: 150, Y: 0},
	}
	got60 := InterpolatePolylineProgress(dups, 0.60, false)
	last60 := got60[len(got60)-1]
	if math.Abs(last60.X-90) > 1e-3 || math.Abs(last60.Y) > 1e-3 {
		t.Fatalf("expected progress 0.60 across duplicate vertex to reach (90,0), got %+v", got60)
	}

	// Tiny segment directly at targetDist (50 + 2e-7 out of 100) used to hit old break and truncate at ~50.
	nearDup := []domain.Point{
		{X: 0, Y: 0},
		{X: 50, Y: 0},
		{X: 50, Y: 5e-7},
		{X: 100, Y: 0},
	}
	gotMid := InterpolatePolylineProgress(nearDup, 0.80, false)
	lastMid := gotMid[len(gotMid)-1]
	if math.Abs(lastMid.X-80) > 1e-3 {
		t.Fatalf("expected progress 0.80 past 5e-7 segment to reach x=80, got %+v", gotMid)
	}

	// Edge cases: reduceMotion, >=1, +Inf, <=0, -Inf, NaN.
	if full := InterpolatePolylineProgress(dups, 0.2, true); len(full) != len(dups) {
		t.Fatalf("reduceMotion must return full polyline, got %+v", full)
	}
	if full := InterpolatePolylineProgress(dups, 1.0, false); len(full) != len(dups) {
		t.Fatalf("progress=1.0 must return full polyline, got %+v", full)
	}
	if full := InterpolatePolylineProgress(dups, math.Inf(1), false); len(full) != len(dups) {
		t.Fatalf("progress=+Inf must return full polyline, got %+v", full)
	}
	for _, p := range []float64{0, -0.5, math.Inf(-1), math.NaN()} {
		res := InterpolatePolylineProgress(dups, p, false)
		if len(res) != 1 || res[0] != dups[0] {
			t.Fatalf("progress=%v must return only first point, got %+v", p, res)
		}
	}
}

func renderCanvasWithOptions(t *testing.T, w, h float32, bg *color.RGBA, items []dsl.AnnotationCommand, opts OverlayPaintOptions) *image.RGBA {
	t.Helper()
	mygoui.TakeTurn(t)
	tt := mygoui.NewTester(func() {
		ctx := mygoui.Current()
		applyTransparentRoot(ctx, false)
		mygoui.Box().Style(overlayRoot).Draw(func(p *mygoui.Painter, r mygoui.Rect) {
			if bg != nil {
				p.Fill(r, s.RGBA(bg.R, bg.G, bg.B, float32(bg.A)/255.0), 0)
			}
			PaintAnnotationsWithOptions(p, r, items, opts)
		})
	}, w, h)
	defer tt.Close()
	tt.Frame()
	return tt.Image()
}

func hasNonBgPixels(img *image.RGBA, bg color.RGBA, x0, y0, x1, y1 int) bool {
	b := img.Bounds()
	for y := max(y0, b.Min.Y); y < min(y1, b.Max.Y); y++ {
		for x := max(x0, b.Min.X); x < min(x1, b.Max.X); x++ {
			if img.RGBAAt(x, y) != bg {
				return true
			}
		}
	}
	return false
}

func countNonBgPixels(img *image.RGBA, bg color.RGBA, x0, y0, x1, y1 int) int {
	b := img.Bounds()
	n := 0
	for y := max(y0, b.Min.Y); y < min(y1, b.Max.Y); y++ {
		for x := max(x0, b.Min.X); x < min(x1, b.Max.X); x++ {
			if img.RGBAAt(x, y) != bg {
				n++
			}
		}
	}
	return n
}

func TestPaintAnnotationsWithOptionsSpotlightBadgesGhostCursorRipplesAndContrast(t *testing.T) {
	spot := mygoui.Rect{X: 200, Y: 160, W: 240, H: 140}
	items := []dsl.AnnotationCommand{
		// Mark inside spotlight cutout MUST remain visible (proves scrim paints BEFORE marks, never Painter.Hole!).
		{Op: dsl.AnnotCircle, ID: "in-spot", Points: []domain.Point{{X: 320, Y: 230}}, Radius: 24, Color: "#3B82F6"},
		// Label with [1] prefix triggers auto numbered badge.
		{Op: dsl.AnnotLabel, ID: "lbl-step", Points: []domain.Point{{X: 520, Y: 220}}, Text: "[1] Click continue", Color: "#2563EB"},
		// Polyline to test progressive interpolation.
		{Op: dsl.AnnotPolyline, ID: "poly-prog", Points: []domain.Point{{X: 100, Y: 420}, {X: 300, Y: 420}, {X: 500, Y: 420}}, Color: "#10B981"},
	}

	opts := OverlayPaintOptions{
		Progress:      0.5,
		SpotlightRect: &spot,
		Badges: []NumberedBadge{
			{Number: 2, X: 260, Y: 200, Color: "#EF4444"},
		},
		GhostCursor: &GhostCursorVisual{
			Waypoints: []domain.Point{{X: 600, Y: 380}, {X: 800, Y: 380}},
			Progress:  0.5,
			Color:     "#2563EB",
			Label:     "Move here",
		},
		ClickRipples: []ClickRippleVisual{
			{X: 700, Y: 180, Progress: 0.4, Color: "#06B6D4"},
		},
	}

	img := renderCanvasWithOptions(t, 960, 540, nil, items, opts)

	// 1. Click-through 4-rect inverse spotlight scrim: interior stays strictly Alpha==0!
	if c := img.RGBAAt(320, 230); c.A != 0 {
		t.Fatalf("spotlight cutout center (320,230) must remain strictly transparent A==0, got %+v", c)
	}
	// Exterior in all 4 bands (top, bottom, left, right) MUST be dimmed scrim (A > 0).
	for name, pt := range map[string][2]int{
		"top":    {320, 40},
		"bottom": {320, 480},
		"left":   {40, 230},
		"right":  {900, 230},
	} {
		if c := img.RGBAAt(pt[0], pt[1]); c.A == 0 {
			t.Fatalf("spotlight scrim %s band at %v must be dimmed (A>0), got %+v", name, pt, c)
		}
	}
	// Circle inside spotlight MUST be rendered on top (top perimeter at (320, 206)).
	if !hasNonBgPixels(img, color.RGBA{}, 316, 202, 324, 210) {
		t.Fatal("circle inside spotlight cutout was erased or not rendered")
	}

	// 2. Explicit badge #2 at (260, 200) must paint opaque red/white pixels on top of scrim.
	if c := img.RGBAAt(260, 200); c.A < 200 {
		t.Fatalf("explicit numbered badge #2 at (260,200) expected opaque fill, got %+v", c)
	}

	// 3. Progressive polyline at Progress=0.5 reaches (300,420) and NOT (460,420).
	scrimBg := img.RGBAAt(50, 480)
	if !hasNonBgPixels(img, scrimBg, 280, 412, 305, 428) {
		t.Fatal("progressive polyline at progress=0.5 failed to draw first half near (300,420)")
	}
	if hasNonBgPixels(img, scrimBg, 450, 412, 480, 428) {
		t.Fatal("progressive polyline at progress=0.5 should NOT have drawn past x=300 yet")
	}

	// 4. Ghost cursor at Progress=0.5 renders dart near midpoint (700, 380).
	if !hasNonBgPixels(img, scrimBg, 695, 375, 725, 405) {
		t.Fatal("ghost cursor at progress=0.5 did not render dart near midpoint (700,380)")
	}

	// 5. Click ripple at (700,180) with Progress=0.4 (outer radius ~20.4).
	if !hasNonBgPixels(img, scrimBg, 696, 155, 704, 164) {
		t.Fatal("click ripple outer ring at (700,160) did not render")
	}

	// 6. ReduceMotion=true renders FULL polyline (reaches x=470) and static single ripple + snaps ghost cursor to x=800.
	optsRM := opts
	optsRM.ReduceMotion = true
	imgRM := renderCanvasWithOptions(t, 960, 540, nil, items, optsRM)
	scrimBgRM := imgRM.RGBAAt(50, 480)
	if !hasNonBgPixels(imgRM, scrimBgRM, 450, 412, 480, 428) {
		t.Fatal("ReduceMotion=true must draw full polyline reaching x=460..480")
	}
	if !hasNonBgPixels(imgRM, scrimBgRM, 795, 375, 825, 405) {
		t.Fatal("ReduceMotion=true must snap ghost cursor dart to final waypoint (800,380)")
	}

	// 7. Dual-stroke legibility on BOTH pure white AND pure black backgrounds + HighContrast card surface.
	whiteBg := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	blackBg := color.RGBA{R: 0, G: 0, B: 0, A: 255}
	hcItems := []dsl.AnnotationCommand{
		{Op: dsl.AnnotCircle, ID: "hc-c", Points: []domain.Point{{X: 160, Y: 160}}, Radius: 32, Color: "#FFFFFF"},
		{Op: dsl.AnnotLabel, ID: "hc-l", Points: []domain.Point{{X: 300, Y: 200}}, Text: "Contrast card", Color: "#3B82F6"},
	}
	imgWhite := renderCanvasWithOptions(t, 640, 360, &whiteBg, hcItems, OverlayPaintOptions{HighContrast: true})
	imgBlack := renderCanvasWithOptions(t, 640, 360, &blackBg, hcItems, OverlayPaintOptions{HighContrast: true})
	// Even a pure #FFFFFF annotation MUST pop on pure white background via dark drop rim!
	if countNonBgPixels(imgWhite, whiteBg, 150, 120, 170, 138) == 0 {
		t.Fatal("dual-stroke white annotation is invisible on pure white background")
	}
	// And pop strongly on pure black background via white halo + foreground!
	if countNonBgPixels(imgBlack, blackBg, 150, 120, 170, 138) == 0 {
		t.Fatal("dual-stroke white annotation is invisible on pure black background")
	}
	// Under HighContrast, card surface MUST be #FFFFFF (opaque white) per ResolveAccessibilityTokens.
	cardSample := imgBlack.RGBAAt(306, 180)
	if cardSample.R < 240 || cardSample.G < 240 || cardSample.B < 240 || cardSample.A != 255 {
		t.Fatalf("expected HighContrast card fill to be solid white (#FFFFFF), got %+v", cardSample)
	}

	// Under ReducedTransparency (without HighContrast), card fill MUST be opaque (A==255).
	imgRT := renderCanvasWithOptions(t, 640, 360, nil, []dsl.AnnotationCommand{
		{Op: dsl.AnnotLabel, ID: "rt-l", Points: []domain.Point{{X: 200, Y: 200}}, Text: "Opaque card", Color: "#3B82F6"},
	}, OverlayPaintOptions{ReducedTransparency: true})
	rtSample := imgRT.RGBAAt(206, 180)
	if rtSample.A != 255 {
		t.Fatalf("expected ReducedTransparency card fill alpha==255, got %+v", rtSample)
	}
}

func TestSmartCardPlacementDodgesTargetShapesInsideBounds(t *testing.T) {
	bounds := mygoui.Rect{X: 0, Y: 0, W: 1280, H: 720}
	items := []dsl.AnnotationCommand{
		{Op: dsl.AnnotRect, ID: "r-ob", Points: []domain.Point{{X: 400, Y: 300}, {X: 560, Y: 380}}, Color: "#3B82F6"},
	}
	avoid := collectCardAvoidRegions(bounds, items, nil)
	card, _, _, _, _ := cardGeometryAvoiding(bounds, domain.Point{X: 420, Y: 360}, 120, 20, false, avoid)
	obstacle := domain.Rect{X: 400, Y: 300, Width: 160, Height: 80}
	placed := domain.Rect{X: float64(card.X), Y: float64(card.Y), Width: float64(card.W), Height: float64(card.H)}
	if inter := intersectRect(placed, obstacle); inter.Valid() {
		t.Fatalf("smart card placement overlapped obstacle %+v: card=%+v overlap=%+v", obstacle, placed, inter)
	}
	if card.X < 4 || card.Y < 4 || card.X+card.W > 1276 || card.Y+card.H > 716 {
		t.Fatalf("smart card placement escaped bounds: %+v", card)
	}
}

func TestOverlayManagerAutoClearWindowMoveSessionTurnAndAnnouncement(t *testing.T) {
	mgr := NewOverlayManager(1, false)
	store, err := mgr.BindDisplay("disp-1", domain.Size{Width: 1280, Height: 720}, domain.Point{X: 0, Y: 0}, 1)
	if err != nil {
		t.Fatalf("BindDisplay: %v", err)
	}

	// Verify ShouldShow activates for standalone visual cues and resets when cleared.
	spot := mygoui.Rect{X: 100, Y: 100, W: 120, H: 80}
	store.SetSpotlightRect(&spot)
	spot.X = 999 // Mutate caller copy to verify deep-clone isolation.
	if got := store.VisualOptions().SpotlightRect; got == nil || got.X != 100 {
		t.Fatalf("SpotlightRect was not deep-cloned: %+v", got)
	}
	if !store.ShouldShow() {
		t.Fatal("OverlayStore must report ShouldShow()==true when SpotlightRect is active")
	}
	store.SetNumberedBadges([]NumberedBadge{{Number: 1, X: 110, Y: 110}})
	store.SetGhostCursor(&GhostCursorVisual{Waypoints: []domain.Point{{X: 10, Y: 10}, {X: 120, Y: 120}}, Progress: 0.5})
	store.SetClickRipples([]ClickRippleVisual{{X: 120, Y: 120, Progress: 0.3}})

	if err := mgr.Apply("disp-1", 1, dsl.AnnotationCommand{
		Op: dsl.AnnotCircle, ID: "c1", Points: []domain.Point{{X: 160, Y: 140}}, Radius: 20,
	}); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	// 1. Privacy-safe announce-before-reveal default MUST hide raw summary!
	hiddenMsg := mgr.FormatOverlayAnnouncement("Account balance $999", true)
	if strings.Contains(hiddenMsg, "$999") || !strings.Contains(hiddenMsg, "hidden") {
		t.Fatalf("expected announce-before-reveal prompt hiding private detail, got %q", hiddenMsg)
	}
	if store.Announcement() != hiddenMsg || mgr.LastAnnouncement() != hiddenMsg {
		t.Fatalf("expected announcement synced to store/manager: store=%q mgr=%q", store.Announcement(), mgr.LastAnnouncement())
	}
	mgr.SetRevealDetails(true)
	revealedMsg := mgr.FormatOverlayAnnouncement("Click Continue", true)
	if revealedMsg != "Click Continue" {
		t.Fatalf("expected revealed announcement detail, got %q", revealedMsg)
	}

	// 2. Small window jitter <= 6 DIPs MUST preserve all marks and return false.
	prevWin := domain.Rect{X: 100, Y: 100, Width: 800, Height: 600}
	smallMove := domain.Rect{X: 106, Y: 94, Width: 806, Height: 594}
	if cleared := mgr.NotifyTargetWindowMoved(prevWin, smallMove); cleared {
		t.Fatal("<= 6 DIP target window jitter must NOT clear annotations")
	}
	if _, items, _ := mgr.SnapshotDisplay("disp-1"); len(items) != 1 {
		t.Fatalf("expected annotation preserved on <=6 DIP jitter, got %d", len(items))
	}

	// 3. Move > 6 DIPs MUST clear annotations + spotlight + badges + cursor + ripples and bump targetRevision.
	_, revBefore := mgr.CurrentRevisions()
	bigMove := domain.Rect{X: 107, Y: 100, Width: 800, Height: 600}
	if cleared := mgr.NotifyTargetWindowMoved(prevWin, bigMove); !cleared {
		t.Fatal("> 6 DIP target window move MUST clear overlay marks and return true")
	}
	_, revAfter := mgr.CurrentRevisions()
	if revAfter <= revBefore {
		t.Fatalf("expected targetRevision bump on window move: before=%d after=%d", revBefore, revAfter)
	}
	if _, items, _ := mgr.SnapshotDisplay("disp-1"); len(items) != 0 {
		t.Fatalf("expected 0 annotations after >6 DIP window move, got %d", len(items))
	}
	optsAfter := store.VisualOptions()
	if optsAfter.SpotlightRect != nil || len(optsAfter.Badges) != 0 || optsAfter.GhostCursor != nil || len(optsAfter.ClickRipples) != 0 {
		t.Fatalf("expected all visual overlays cleared on window move, got %+v", optsAfter)
	}
	if store.ShouldShow() {
		t.Fatal("expected idle cleared store ShouldShow()==false")
	}
	// Pre-move batch carrying stale targetRev must fail revision fence.
	if err := mgr.ApplyBatch(1, 1, revBefore, []tutor.OverlayBatchItem{
		{DisplayID: "disp-1", Command: dsl.AnnotationCommand{Op: dsl.AnnotCircle, ID: "stale", Points: []domain.Point{{X: 50, Y: 50}}, Radius: 10}},
	}); err == nil {
		t.Fatal("expected stale ApplyBatch after target move to fail revision fencing")
	}

	// 4. NotifyNewTurnStarted clears previous turn marks AND advances targetRevision (fencing stale batches).
	if err := mgr.Apply("disp-1", 1, dsl.AnnotationCommand{Op: dsl.AnnotCircle, ID: "t1", Points: []domain.Point{{X: 50, Y: 50}}, Radius: 10}); err != nil {
		t.Fatalf("Apply t1: %v", err)
	}
	store.SetSpotlightRect(&mygoui.Rect{X: 10, Y: 10, W: 50, H: 50})
	_, revBeforeTurn := mgr.CurrentRevisions()
	mgr.NotifyNewTurnStarted()
	_, revAfterTurn := mgr.CurrentRevisions()
	if revAfterTurn <= revBeforeTurn {
		t.Fatalf("expected targetRevision bump on NotifyNewTurnStarted: before=%d after=%d", revBeforeTurn, revAfterTurn)
	}
	if _, items, _ := mgr.SnapshotDisplay("disp-1"); len(items) != 0 || store.VisualOptions().SpotlightRect != nil {
		t.Fatal("NotifyNewTurnStarted must clear previous turn marks and spotlight")
	}
	if err := mgr.ApplyBatch(1, 1, revBeforeTurn, []tutor.OverlayBatchItem{
		{DisplayID: "disp-1", Command: dsl.AnnotationCommand{Op: dsl.AnnotCircle, ID: "stale-turn", Points: []domain.Point{{X: 50, Y: 50}}, Radius: 10}},
	}); err == nil {
		t.Fatal("expected stale ApplyBatch after NotifyNewTurnStarted to fail revision fencing")
	}

	// 5. NotifySessionStopped clears all marks AND advances targetRevision (fencing stale batches).
	if err := mgr.Apply("disp-1", 1, dsl.AnnotationCommand{Op: dsl.AnnotCircle, ID: "s1", Points: []domain.Point{{X: 60, Y: 60}}, Radius: 12}); err != nil {
		t.Fatalf("Apply s1: %v", err)
	}
	store.SetClickRipples([]ClickRippleVisual{{X: 60, Y: 60, Progress: 0.2}})
	_, revBeforeStop := mgr.CurrentRevisions()
	mgr.NotifySessionStopped()
	_, revAfterStop := mgr.CurrentRevisions()
	if revAfterStop <= revBeforeStop {
		t.Fatalf("expected targetRevision bump on NotifySessionStopped: before=%d after=%d", revBeforeStop, revAfterStop)
	}
	if _, items, _ := mgr.SnapshotDisplay("disp-1"); len(items) != 0 || len(store.VisualOptions().ClickRipples) != 0 {
		t.Fatal("NotifySessionStopped must clear all annotations and ripples")
	}
	if err := mgr.ApplyBatch(1, 1, revBeforeStop, []tutor.OverlayBatchItem{
		{DisplayID: "disp-1", Command: dsl.AnnotationCommand{Op: dsl.AnnotCircle, ID: "stale-stop", Points: []domain.Point{{X: 60, Y: 60}}, Radius: 12}},
	}); err == nil {
		t.Fatal("expected stale ApplyBatch after NotifySessionStopped to fail revision fencing")
	}
}

func TestWindowGlideControllerSmoothCancelReduceMotionAndNaN(t *testing.T) {
	var g WindowGlideController
	t0 := time.Now()

	// Normal ease-out cubic glide over 200ms.
	gen1 := g.Start(0, 100, 100, 300, 200*time.Millisecond, false, t0)
	if gen1 == 0 {
		t.Fatal("expected non-zero generation token")
	}
	x0, y0, act0 := g.Step(t0)
	if !act0 || x0 != 0 || y0 != 100 {
		t.Fatalf("at t=0 expected (0,100,true), got (%v,%v,%v)", x0, y0, act0)
	}
	// At t=0.5, ease-out cubic = 1 - 0.5^3 = 0.875.
	xm, ym, actm := g.Step(t0.Add(100 * time.Millisecond))
	if !actm || math.Abs(xm-87.5) > 0.01 || math.Abs(ym-275.0) > 0.01 {
		t.Fatalf("at t=0.5 expected ease-out (87.5,275,true), got (%v,%v,%v)", xm, ym, actm)
	}

	// Mid-glide Cancel stops interpolation immediately.
	g.Cancel()
	_, _, actAfterCancel := g.Step(t0.Add(120 * time.Millisecond))
	if actAfterCancel {
		t.Fatal("expected active=false immediately after Cancel()")
	}

	// Full completion reaches exact target and deactivates.
	g.Start(10, 20, 110, 220, 100*time.Millisecond, false, t0)
	xf, yf, actf := g.Step(t0.Add(150 * time.Millisecond))
	if actf || xf != 110 || yf != 220 {
		t.Fatalf("after duration expected (110,220,false), got (%v,%v,%v)", xf, yf, actf)
	}

	// ReduceMotion snaps instantly.
	g.Start(0, 0, 500, 400, 200*time.Millisecond, true, t0)
	xr, yr, actr := g.Step(t0)
	if actr || xr != 500 || yr != 400 {
		t.Fatalf("reduceMotion must snap instantly to (500,400,false), got (%v,%v,%v)", xr, yr, actr)
	}

	// Non-finite coords fail closed.
	g.Start(0, 0, 100, 100, 200*time.Millisecond, false, t0)
	if badGen := g.Start(math.NaN(), 0, 200, 200, 200*time.Millisecond, false, t0); badGen != 0 {
		t.Fatalf("expected gen=0 on NaN coordinate, got %d", badGen)
	}
	if _, _, actBad := g.Step(t0.Add(50 * time.Millisecond)); actBad {
		t.Fatal("expected active=false after NaN Start rejection")
	}
	if badGen := g.Start(0, 0, math.Inf(1), 200, 200*time.Millisecond, false, t0); badGen != 0 {
		t.Fatalf("expected gen=0 on +Inf coordinate, got %d", badGen)
	}
}

func TestSnapAnchorToWorkAreaStandardRotatedNegativeAndNaN(t *testing.T) {
	landscape := domain.Rect{X: 0, Y: 25, Width: 1440, Height: 875}

	// Near top edge (within 24 DIPs).
	x, y, edge := SnapAnchorToWorkArea(500, 40, 320, 48, landscape)
	if edge != "top" || x != 500 || y != 25 {
		t.Fatalf("expected top snap (500,25,top), got (%v,%v,%q)", x, y, edge)
	}
	// Near bottom edge.
	_, y, edge = SnapAnchorToWorkArea(500, 840, 320, 48, landscape)
	if edge != "bottom" || y != 852 {
		t.Fatalf("expected bottom snap y=852, got (%v,%q)", y, edge)
	}
	// Near left edge.
	x, y, edge = SnapAnchorToWorkArea(12, 400, 320, 48, landscape)
	if edge != "left" || x != 0 || y != 400 {
		t.Fatalf("expected left snap (0,400,left), got (%v,%v,%q)", x, y, edge)
	}
	// Near right edge.
	x, _, edge = SnapAnchorToWorkArea(1110, 400, 320, 48, landscape)
	if edge != "right" || x != 1120 {
		t.Fatalf("expected right snap x=1120, got (%v,%q)", x, edge)
	}
	// Interior stays unsnapped.
	x, y, edge = SnapAnchorToWorkArea(500, 400, 320, 48, landscape)
	if edge != "" || x != 500 || y != 400 {
		t.Fatalf("expected interior unsnapped (500,400,\"\"), got (%v,%v,%q)", x, y, edge)
	}

	// Rotated 90°/270° portrait secondary monitor with negative X offset.
	portraitNeg := domain.Rect{X: -1080, Y: -200, Width: 1080, Height: 1920}
	px, py, pEdge := SnapAnchorToWorkArea(-1500, 2000, 320, 48, portraitNeg)
	if px != -1080 || py != 1672 || pEdge == "" {
		t.Fatalf("expected clamped negative portrait snap (-1080,1672), got (%v,%v,%q)", px, py, pEdge)
	}
	// NaN/Inf fallback to top-center of workArea.
	nx, ny, nEdge := SnapAnchorToWorkArea(math.NaN(), math.Inf(-1), 320, 48, portraitNeg)
	wantNX := -1080.0 + (1080.0-320.0)/2
	if nx != wantNX || ny != -200 || nEdge != "top" {
		t.Fatalf("expected NaN/Inf fallback top-center (%v,-200,top), got (%v,%v,%q)", wantNX, nx, ny, nEdge)
	}
}

func TestSnapLiveBarAnchorWithInset(t *testing.T) {
	landscape := domain.Rect{X: 0, Y: 25, Width: 1440, Height: 875}

	// 1. 8px breathing inset on all 4 snapped edges (<= 24 DIPs).
	x, y, edge := SnapLiveBarAnchorWithInset(500, 40, 260, 44, landscape, liveBarSnapEdgeInsetPx)
	if edge != "top" || x != 500 || y != 33 {
		t.Fatalf("expected top snap with 8px inset (500,33,top), got (%v,%v,%q)", x, y, edge)
	}
	// Idempotent re-snap of persisted inset position.
	x2, y2, edge2 := SnapLiveBarAnchorWithInset(x, y, 260, 44, landscape, liveBarSnapEdgeInsetPx)
	if edge2 != "top" || x2 != x || y2 != y {
		t.Fatalf("expected idempotent top snap (500,33,top), got (%v,%v,%q)", x2, y2, edge2)
	}
	_, y, edge = SnapLiveBarAnchorWithInset(500, 845, 260, 44, landscape, liveBarSnapEdgeInsetPx)
	if edge != "bottom" || y != 848 {
		t.Fatalf("expected bottom snap with 8px inset y=848, got (%v,%q)", y, edge)
	}
	x, y, edge = SnapLiveBarAnchorWithInset(12, 400, 260, 44, landscape, liveBarSnapEdgeInsetPx)
	if edge != "left" || x != 8 || y != 400 {
		t.Fatalf("expected left snap with 8px inset (8,400,left), got (%v,%v,%q)", x, y, edge)
	}
	x, _, edge = SnapLiveBarAnchorWithInset(1170, 400, 260, 44, landscape, liveBarSnapEdgeInsetPx)
	if edge != "right" || x != 1172 {
		t.Fatalf("expected right snap with 8px inset x=1172, got (%v,%q)", x, edge)
	}

	// 2. Screen interior (> 24 DIPs from all 4 edges) floats freely with edge == "".
	x, y, edge = SnapLiveBarAnchorWithInset(500, 400, 260, 44, landscape, liveBarSnapEdgeInsetPx)
	if edge != "" || x != 500 || y != 400 {
		t.Fatalf("expected center free-float (500,400,\"\"), got (%v,%v,%q)", x, y, edge)
	}

	// 3. Negative inset degrades to 0.
	_, y, edge = SnapLiveBarAnchorWithInset(500, 30, 260, 44, landscape, -12)
	if edge != "top" || y != 25 {
		t.Fatalf("expected negative inset to degrade to 0 (y=25), got (%v,%q)", y, edge)
	}

	// 4. Tiny workArea degrades inset to 0 independently per axis when win + 2*inset > workArea.
	tiny := domain.Rect{X: 0, Y: 0, Width: 270, Height: 52}
	tx, ty, tEdge := SnapLiveBarAnchorWithInset(2, 2, 260, 44, tiny, liveBarSnapEdgeInsetPx)
	if tx != 2 || ty != 0 || tEdge != "top" {
		t.Fatalf("expected tiny workArea top inset=0 (2,0,top), got (%v,%v,%q)", tx, ty, tEdge)
	}
	// Tiny workArea clamped at right edge (x=20 -> maxX=10, distRight=0 < distTop=4 -> "right", insetX=0).
	tx, ty, tEdge = SnapLiveBarAnchorWithInset(20, 4, 260, 44, tiny, liveBarSnapEdgeInsetPx)
	if tx != 10 || ty != 4 || tEdge != "right" {
		t.Fatalf("expected tiny workArea clamped right edge with inset=0 (10,4,right), got (%v,%v,%q)", tx, ty, tEdge)
	}
	// Axis-independent degradation: width fits 260+16=276<=300, height does NOT fit 44+16=60>52.
	wideShort := domain.Rect{X: 0, Y: 0, Width: 300, Height: 52}
	wx, wy, wEdge := SnapLiveBarAnchorWithInset(0, 4, 260, 44, wideShort, liveBarSnapEdgeInsetPx)
	if wEdge != "left" || wx != 8 || wy != 4 {
		t.Fatalf("expected wideShort left inset=8 (8,4,left), got (%v,%v,%q)", wx, wy, wEdge)
	}
	_, wy, wEdge = SnapLiveBarAnchorWithInset(20, 0, 260, 44, wideShort, liveBarSnapEdgeInsetPx)
	if wEdge != "top" || wy != 0 {
		t.Fatalf("expected wideShort top inset=0 (y=0,top), got (%v,%q)", wy, wEdge)
	}

	// 5. Negative multi-monitor coordinates.
	portraitNeg := domain.Rect{X: -1080, Y: -200, Width: 1080, Height: 1920}
	px, py, pEdge := SnapLiveBarAnchorWithInset(-1500, 2000, 260, 44, portraitNeg, liveBarSnapEdgeInsetPx)
	if px != -1080 || py != 1668 || pEdge != "bottom" {
		t.Fatalf("expected negative portrait bottom snap with 8px inset (-1080,1668,bottom), got (%v,%v,%q)", px, py, pEdge)
	}

	// 6. NaN/Inf falls back to top-center + effective inset.
	nx, ny, nEdge := SnapLiveBarAnchorWithInset(math.NaN(), math.Inf(1), 260, 44, portraitNeg, liveBarSnapEdgeInsetPx)
	wantNX := -1080.0 + (1080.0-260.0)/2
	if nx != wantNX || ny != -192 || nEdge != "top" {
		t.Fatalf("expected NaN/Inf fallback top-center+inset (%v,-192,top), got (%v,%v,%q)", wantNX, nx, ny, nEdge)
	}
}

func TestTwoStageEscController(t *testing.T) {
	now := time.Now()
	ctrl := NewTwoStageEscController(func() time.Time { return now })

	// Case 1: busy -> EmergencyStop -> 2nd Esc within 1s while idle (even drawerOpen=true) -> HideBar.
	if got := ctrl.HandleEsc(true, true); got != EscActionEmergencyStop {
		t.Fatalf("expected EscActionEmergencyStop when busy, got %s", got)
	}
	now = now.Add(600 * time.Millisecond)
	if got := ctrl.HandleEsc(false, true); got != EscActionHideBar {
		t.Fatalf("expected EscActionHideBar on 2nd Esc within 1s, got %s", got)
	}
	// Subsequent idle+drawerOpen Esc must close drawer (armed window consumed).
	if got := ctrl.HandleEsc(false, true); got != EscActionCloseDrawer {
		t.Fatalf("expected EscActionCloseDrawer after armed window consumed, got %s", got)
	}

	// Case 2: busy -> EmergencyStop -> after > 1s -> idle+drawerOpen -> CloseDrawer -> HideBar.
	if got := ctrl.HandleEsc(true, false); got != EscActionEmergencyStop {
		t.Fatalf("expected EscActionEmergencyStop when busy, got %s", got)
	}
	now = now.Add(1500 * time.Millisecond)
	if got := ctrl.HandleEsc(false, true); got != EscActionCloseDrawer {
		t.Fatalf("expected EscActionCloseDrawer after 1s window expired, got %s", got)
	}
	if got := ctrl.HandleEsc(false, false); got != EscActionHideBar {
		t.Fatalf("expected EscActionHideBar when idle and drawer closed, got %s", got)
	}

	// Case 3: Reset() disarms pending window.
	if got := ctrl.HandleEsc(true, false); got != EscActionEmergencyStop {
		t.Fatalf("expected EscActionEmergencyStop, got %s", got)
	}
	ctrl.Reset()
	if got := ctrl.HandleEsc(false, true); got != EscActionCloseDrawer {
		t.Fatalf("expected EscActionCloseDrawer after Reset(), got %s", got)
	}
}

func TestBadgeContrastColorsWCAGAA(t *testing.T) {
	palette := []string{"#3B82F6", "#EF4444", "#8B5CF6", "#FFFFFF", "#FACC15", "#2563EB", "#0E1A33"}
	for _, hc := range []bool{false, true} {
		for _, hex := range palette {
			fill := s.Hex(hex)
			digit, _ := badgeContrastColors(fill, hc)
			cr := overlayContrastRatio(digit, fill)
			if cr < 4.5 {
				t.Fatalf("badgeContrastColors(%s, highContrast=%v) picked %+v with contrast %.2f:1 (< 4.5:1)", hex, hc, digit, cr)
			}
		}
	}
}

type failingHandsFreeMic struct {
	fakeHandsFreeMic
	failErr error
}

func (m *failingHandsFreeMic) StartHandsFreeStream(sessionID string, epoch uint64) (<-chan tutor.AudioFrame, error) {
	m.mu.Lock()
	m.streamStarts++
	err := m.failErr
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return m.fakeHandsFreeMic.StartHandsFreeStream(sessionID, epoch)
}

func TestStartLiveSessionHandsFreeAndAtomicLeaseOrder(t *testing.T) {
	t.Run("auto_starts_hands_free_without_transitioning_failure", func(t *testing.T) {
		cfgStore, err := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
		if err != nil {
			t.Fatalf("NewStore: %v", err)
		}
		cfg := config.DefaultConfig()
		cfg.Provider.Active = config.ProviderMock
		cfg.Share.DefaultShareMode = domain.ShareDisabled
		cfg.Audio.MicEnabled = true
		cfg.Audio.HandsFreeEnabled = true
		if err := cfgStore.Save(cfg); err != nil {
			t.Fatalf("Save config: %v", err)
		}

		mic := &fakeHandsFreeMic{}
		var issued []control.Issue
		var mu sync.Mutex
		core := NewSessionCore(SessionCoreOptions{
			ConfigStore: cfgStore,
			Mic:         mic,
			Permissions: fakeGrantedPerms{},
			Callbacks: SessionCoreCallbacks{
				OnIssue: func(iss control.Issue) {
					mu.Lock()
					issued = append(issued, iss)
					mu.Unlock()
				},
			},
		})
		defer core.Close()

		if err := core.StartLiveSession(context.Background()); err != nil {
			t.Fatalf("StartLiveSession: %v", err)
		}
		starts, aborts := mic.stats()
		if starts != 1 || aborts != 0 {
			t.Fatalf("expected 1 stream start and 0 aborts, got starts=%d aborts=%d", starts, aborts)
		}
		lease := core.PTTLeaseSnapshot()
		if !lease.Active || lease.Source != PTTSourceHandsFree {
			t.Fatalf("expected active PTTSourceHandsFree lease, got %+v", lease)
		}
		mu.Lock()
		gotIssues := len(issued)
		mu.Unlock()
		if gotIssues != 0 {
			t.Fatalf("expected zero startup issues, got %+v", issued)
		}

		// Atomic conflict check: calling StartHandsFreeAtomic while another lease is active MUST NOT abort mic.
		core.AbortPTT(PTTSourceHandsFree, 0, false)
		if _, err := core.BeginPTT(PTTSourceLiveBar); err != nil {
			t.Fatalf("BeginPTT: %v", err)
		}
		startsBefore, abortsBefore := mic.stats()
		if err := core.StartHandsFreeAtomic(); !errors.Is(err, ErrPTTLeaseConflict) {
			t.Fatalf("expected ErrPTTLeaseConflict when PTT owns lease, got %v", err)
		}
		startsAfter, abortsAfter := mic.stats()
		if startsAfter != startsBefore || abortsAfter != abortsBefore {
			t.Fatalf("StartHandsFreeAtomic must not open stream or abort mic on lease conflict; starts %d->%d aborts %d->%d", startsBefore, startsAfter, abortsBefore, abortsAfter)
		}
		if cur := core.PTTLeaseSnapshot(); !cur.Active || cur.Source != PTTSourceLiveBar {
			t.Fatalf("existing LiveBar lease must remain intact, got %+v", cur)
		}
	})

	t.Run("hands_free_stream_failure_rolls_back_lease_and_surfaces_issue", func(t *testing.T) {
		cfgStore, err := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
		if err != nil {
			t.Fatalf("NewStore: %v", err)
		}
		cfg := config.DefaultConfig()
		cfg.Provider.Active = config.ProviderMock
		cfg.Share.DefaultShareMode = domain.ShareDisabled
		cfg.Audio.MicEnabled = true
		cfg.Audio.HandsFreeEnabled = true
		if err := cfgStore.Save(cfg); err != nil {
			t.Fatalf("Save config: %v", err)
		}

		mic := &failingHandsFreeMic{failErr: errors.New("audio input device unavailable")}
		var issues []control.Issue
		var cleared int
		var mu sync.Mutex
		core := NewSessionCore(SessionCoreOptions{
			ConfigStore: cfgStore,
			Mic:         mic,
			Permissions: fakeGrantedPerms{},
			Callbacks: SessionCoreCallbacks{
				OnIssue: func(iss control.Issue) {
					mu.Lock()
					issues = append(issues, iss)
					mu.Unlock()
				},
				OnIssueCleared: func() {
					mu.Lock()
					cleared++
					mu.Unlock()
				},
			},
		})
		defer core.Close()

		if err := core.StartLiveSession(context.Background()); err != nil {
			t.Fatalf("StartLiveSession: %v", err)
		}
		if lease := core.PTTLeaseSnapshot(); lease.Active {
			t.Fatalf("expected Hands-Free lease rolled back on StartHandsFreeStream failure, got %+v", lease)
		}
		mu.Lock()
		nIssues, nCleared := len(issues), cleared
		mu.Unlock()
		if nIssues == 0 || nCleared != 0 {
			t.Fatalf("expected Hands-Free startup failure surfaced and not cleared; issues=%d cleared=%d", nIssues, nCleared)
		}
	})
}

type failingSecondSetSecretStore struct {
	mu       sync.Mutex
	base     *fakeSecretStore
	failSlot config.SecretKey
	failOnce atomic.Bool
}

func (f *failingSecondSetSecretStore) Get(k config.SecretKey) ([]byte, error) { return f.base.Get(k) }
func (f *failingSecondSetSecretStore) Has(k config.SecretKey) (bool, error)   { return f.base.Has(k) }
func (f *failingSecondSetSecretStore) Delete(k config.SecretKey) error        { return f.base.Delete(k) }
func (f *failingSecondSetSecretStore) Set(k config.SecretKey, v []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if k == f.failSlot && f.failOnce.CompareAndSwap(true, false) {
		return errors.New("injected keychain failure")
	}
	return f.base.Set(k, v)
}

func TestSaveConfigPatchCommitFromLatestAndResumePausedSession(t *testing.T) {
	t.Run("save_config_patch_uses_latest_and_updates_route", func(t *testing.T) {
		cfgStore, err := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
		if err != nil {
			t.Fatalf("NewStore: %v", err)
		}
		core := NewSessionCore(SessionCoreOptions{ConfigStore: cfgStore})
		defer core.Close()

		if err := core.SaveLanguage("zh-CN"); err != nil {
			t.Fatalf("SaveLanguage: %v", err)
		}
		if _, err := core.SaveConfigPatch(func(cfg *config.Config) {
			cfg.Audio.OutputRoute = config.AudioRouteHeadphones
		}); err != nil {
			t.Fatalf("SaveConfigPatch: %v", err)
		}
		got := core.Config()
		if got.UI.Language != "zh" || got.Audio.OutputRoute != config.AudioRouteHeadphones {
			t.Fatalf("SaveConfigPatch clobbered concurrent language or failed patch: %+v", got)
		}
		if core.EchoGate().Route() != media.AudioRouteHeadphones {
			t.Fatalf("expected EchoGate route updated to headphones, got %v", core.EchoGate().Route())
		}
	})

	t.Run("commit_platform_bundle_from_latest_preserves_consent_revocation_and_updates_route", func(t *testing.T) {
		cfgStore, err := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
		if err != nil {
			t.Fatalf("NewStore: %v", err)
		}
		cfg := config.DefaultConfig()
		cfg.Privacy.GrantAIProviderConsent("qwen")
		if err := cfgStore.Save(cfg); err != nil {
			t.Fatalf("Save config: %v", err)
		}
		secrets := newFakeSecretStore()
		core := NewSessionCore(SessionCoreOptions{
			ConfigStore: cfgStore,
			Secrets:     secrets,
		})
		defer core.Close()

		// Revoke consent before CommitPlatformBundleFromLatest runs; mutate reads latest.
		if _, err := core.RevokeAllThirdPartyAIConsents(); err != nil {
			t.Fatalf("RevokeAllThirdPartyAIConsents: %v", err)
		}
		if _, err := core.CommitPlatformBundleFromLatest(func(latest config.Config) (config.Config, error) {
			latest.Audio.OutputRoute = config.AudioRouteHeadphones
			return latest, nil
		}, map[config.SecretKey][]byte{config.SecretKeyQwenAPIKey: []byte("sk-test-dummy")}, nil); err != nil {
			t.Fatalf("CommitPlatformBundleFromLatest: %v", err)
		}
		if core.Config().Privacy.HasConsentedAIProvider("qwen") {
			t.Fatal("CommitPlatformBundleFromLatest resurrected revoked third-party AI consent")
		}
		if core.EchoGate().Route() != media.AudioRouteHeadphones {
			t.Fatalf("expected EchoGate route updated to headphones, got %v", core.EchoGate().Route())
		}
		loaded, err := cfgStore.Load()
		if err != nil {
			t.Fatalf("cfgStore.Load: %v", err)
		}
		if loaded.Config.Privacy.HasConsentedAIProvider("qwen") {
			t.Fatal("persisted config.json resurrected revoked third-party AI consent")
		}

		// Concurrent serialization: even if consent is granted and RevokeAllThirdPartyAIConsents starts
		// while CommitPlatformBundleFromLatest is inside mutate, final memory + disk state MUST stay revoked.
		if err := core.GrantThirdPartyAIConsents([]string{"qwen"}); err != nil {
			t.Fatalf("GrantThirdPartyAIConsents: %v", err)
		}
		inMutate := make(chan struct{})
		releaseMutate := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		var bundleErr, revokeErr error
		go func() {
			defer wg.Done()
			_, bundleErr = core.CommitPlatformBundleFromLatest(func(latest config.Config) (config.Config, error) {
				close(inMutate)
				<-releaseMutate
				latest.Audio.OutputRoute = config.AudioRouteSpeaker
				return latest, nil
			}, nil, nil)
		}()
		go func() {
			defer wg.Done()
			<-inMutate
			go func() { close(releaseMutate) }()
			_, revokeErr = core.RevokeAllThirdPartyAIConsents()
		}()
		wg.Wait()
		if bundleErr != nil || revokeErr != nil {
			t.Fatalf("concurrent bundle/revoke failed: bundleErr=%v revokeErr=%v", bundleErr, revokeErr)
		}
		if core.Config().Privacy.HasConsentedAIProvider("qwen") {
			t.Fatal("concurrent RevokeAllThirdPartyAIConsents lost in memory")
		}
		reloaded, err := cfgStore.Load()
		if err != nil {
			t.Fatalf("cfgStore.Load after concurrent test: %v", err)
		}
		if reloaded.Config.Privacy.HasConsentedAIProvider("qwen") {
			t.Fatal("concurrent RevokeAllThirdPartyAIConsents lost on disk")
		}
	})

	t.Run("commit_platform_bundle_nil_store_rolls_back_secrets_atomically", func(t *testing.T) {
		base := newFakeSecretStore()
		_ = base.Set(config.SecretKeyGeminiAPIKey, []byte("old-gemini"))
		faulty := &failingSecondSetSecretStore{base: base, failSlot: config.SecretKeyQwenAPIKey}
		faulty.failOnce.Store(true)

		core := NewSessionCore(SessionCoreOptions{Secrets: faulty})
		defer core.Close()

		_, err := core.CommitPlatformBundleFromLatest(func(latest config.Config) (config.Config, error) {
			return latest, nil
		}, map[config.SecretKey][]byte{
			config.SecretKeyGeminiAPIKey: []byte("new-gemini"),
			config.SecretKeyQwenAPIKey:   []byte("new-qwen"),
		}, nil)
		if err == nil {
			t.Fatal("expected injected failure from second secret Set")
		}
		got, gErr := base.Get(config.SecretKeyGeminiAPIKey)
		if gErr != nil || string(got) != "old-gemini" {
			t.Fatalf("expected SecretKeyGeminiAPIKey rolled back to old-gemini, got %q err=%v", string(got), gErr)
		}
	})

	t.Run("resume_paused_session_keeps_engine_and_epoch", func(t *testing.T) {
		var phases []control.SessionPhase
		var mu sync.Mutex
		core := NewSessionCore(SessionCoreOptions{
			Permissions: fakeGrantedPerms{},
			Callbacks: SessionCoreCallbacks{
				OnPhaseChanged: func(phase control.SessionPhase, _ uint64) {
					mu.Lock()
					phases = append(phases, phase)
					mu.Unlock()
				},
			},
		})
		defer core.Close()

		// No active engine -> (false, nil).
		if resumed, err := core.ResumePausedSession(); resumed || err != nil {
			t.Fatalf("expected (false, nil) with no engine, got (%v, %v)", resumed, err)
		}
		if err := core.StartSandboxSession(context.Background(), "flyer_annotate"); err != nil {
			t.Fatalf("StartSandboxSession: %v", err)
		}
		// Active (not paused) -> (false, nil).
		if resumed, err := core.ResumePausedSession(); resumed || err != nil {
			t.Fatalf("expected (false, nil) while active, got (%v, %v)", resumed, err)
		}
		rep := core.InterruptReply(control.StopSourceLiveBarButton, "pause")
		if rep.ResultPhase != control.SessionPhasePaused {
			t.Fatalf("expected SessionPhasePaused, got %v", rep.ResultPhase)
		}
		epBefore := core.epochs.Current()
		resumed, err := core.ResumePausedSession()
		if !resumed || err != nil {
			t.Fatalf("expected (true, nil) when resuming paused engine, got (%v, %v)", resumed, err)
		}
		if core.epochs.Current() != epBefore {
			t.Fatalf("ResumePausedSession must not revoke epoch: before=%d after=%d", epBefore, core.epochs.Current())
		}
		mu.Lock()
		lastPhase := phases[len(phases)-1]
		mu.Unlock()
		if lastPhase != control.SessionPhaseIdle {
			t.Fatalf("expected OnPhaseChanged(SessionPhaseIdle), got %v", lastPhase)
		}
		if _, err := core.SubmitTextTurn(context.Background(), "continue", domain.Point{}); err != nil {
			t.Fatalf("SubmitTextTurn after ResumePausedSession failed: %v", err)
		}
	})
}

func TestLiveBarPathsUseSnapLiveBarAnchorWithInset(t *testing.T) {
	data, err := os.ReadFile("app.go")
	if err != nil {
		t.Fatalf("read app.go: %v", err)
	}
	src := string(data)
	// All LiveBar repositioning & persistence closures must use SnapLiveBarAnchorWithInset(..., liveBarSnapEdgeInsetPx),
	// never bare SnapAnchorToWorkArea (which drops the 8px breathing inset).
	for _, fn := range []struct {
		name  string
		start string
		end   string
	}{
		{"reclampLiveBarAndIsland", "reclampLiveBarAndIsland := func()", "a.onLiveBarDockChangeFunc.Store"},
		{"onLiveBarDockChangeFunc", "a.onLiveBarDockChangeFunc.Store", "startLiveBarGlide := func"},
		{"closeIslandSheetWithMode", "closeIslandSheetWithMode := func(hideBar bool)", "closeIslandSheet := func()"},
	} {
		i := strings.Index(src, fn.start)
		j := strings.Index(src, fn.end)
		if i < 0 || j <= i {
			t.Fatalf("could not locate %s block in app.go", fn.name)
		}
		block := src[i:j]
		if strings.Contains(block, "SnapAnchorToWorkArea(") {
			t.Fatalf("%s must not call SnapAnchorToWorkArea; use SnapLiveBarAnchorWithInset with liveBarSnapEdgeInsetPx", fn.name)
		}
		if !strings.Contains(block, "SnapLiveBarAnchorWithInset(") || !strings.Contains(block, "liveBarSnapEdgeInsetPx") {
			t.Fatalf("%s must call SnapLiveBarAnchorWithInset(..., liveBarSnapEdgeInsetPx)", fn.name)
		}
	}
}
