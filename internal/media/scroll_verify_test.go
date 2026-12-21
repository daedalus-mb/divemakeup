package media

import (
	"image"
	"image/color"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

func buildTextPageImage(w, h, shiftX, shiftY int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := color.RGBA{R: 250, G: 250, B: 252, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, bg)
		}
	}
	// Draw distinct, non-periodic high-contrast rows (varied heights, colors, and X spans)
	// so every displacement produces a unique correlation peak.
	type band struct {
		y, h   int
		x0, x1 int
		c      color.RGBA
	}
	bands := []band{
		{y: 40, h: 14, x0: 40, x1: 300, c: color.RGBA{R: 20, G: 25, B: 40, A: 255}},
		{y: 78, h: 10, x0: 40, x1: 260, c: color.RGBA{R: 200, G: 40, B: 40, A: 255}},
		{y: 120, h: 22, x0: 50, x1: 340, c: color.RGBA{R: 30, G: 90, B: 200, A: 255}},
		{y: 185, h: 8, x0: 40, x1: 320, c: color.RGBA{R: 15, G: 120, B: 50, A: 255}},
		{y: 230, h: 16, x0: 45, x1: 290, c: color.RGBA{R: 110, G: 40, B: 170, A: 255}},
		{y: 295, h: 12, x0: 40, x1: 330, c: color.RGBA{R: 25, G: 25, B: 25, A: 255}},
		{y: 345, h: 26, x0: 55, x1: 310, c: color.RGBA{R: 210, G: 110, B: 20, A: 255}},
	}
	for _, b := range bands {
		for y := b.y + shiftY; y < b.y+b.h+shiftY; y++ {
			if y < 0 || y >= h {
				continue
			}
			for x := b.x0 + shiftX; x < b.x1+shiftX; x++ {
				if x < 0 || x >= w {
					continue
				}
				// Add distinct vertical striping inside each block so horizontal scroll also has strong anchors.
				if ((x-shiftX)/17)%2 == 0 {
					img.SetRGBA(x, y, b.c)
				} else {
					img.SetRGBA(x, y, color.RGBA{R: 40, G: 40, B: 45, A: 255})
				}
			}
		}
	}
	// Make horizontal transitions ultra-sharp by placing contrasting vertical bars at varied spacing.
	bars := []struct {
		x, w int
		c    color.RGBA
	}{
		{x: 70, w: 8, c: color.RGBA{R: 10, G: 10, B: 10, A: 255}},
		{x: 118, w: 12, c: color.RGBA{R: 180, G: 30, B: 90, A: 255}},
		{x: 195, w: 6, c: color.RGBA{R: 15, G: 140, B: 160, A: 255}},
		{x: 250, w: 14, c: color.RGBA{R: 40, G: 40, B: 180, A: 255}},
	}
	for _, bar := range bars {
		for y := 60 + shiftY; y < 320+shiftY; y++ {
			if y < 0 || y >= h {
				continue
			}
			for x := bar.x + shiftX; x < bar.x+bar.w+shiftX; x++ {
				if x < 0 || x >= w {
					continue
				}
				img.SetRGBA(x, y, bar.c)
			}
		}
	}
	return img
}

func TestExpectedContentShiftForScroll(t *testing.T) {
	// DeltaY < 0 (scroll down) shifts content UP (-1).
	sx, sy := ExpectedContentShiftForScroll(domain.Action{Kind: domain.ActionScroll, DeltaY: -360})
	if sx != 0 || sy != -1 {
		t.Fatalf("scroll down DeltaY=-360 => (%d,%d), want (0,-1)", sx, sy)
	}
	// DeltaY > 0 (scroll up) shifts content DOWN (+1).
	sx, sy = ExpectedContentShiftForScroll(domain.Action{Kind: domain.ActionScroll, DeltaY: 360})
	if sx != 0 || sy != 1 {
		t.Fatalf("scroll up DeltaY=+360 => (%d,%d), want (0,+1)", sx, sy)
	}
	// DeltaX > 0 (scroll right) shifts content LEFT (-1).
	sx, sy = ExpectedContentShiftForScroll(domain.Action{Kind: domain.ActionScroll, DeltaX: 120})
	if sx != -1 || sy != 0 {
		t.Fatalf("scroll right DeltaX=+120 => (%d,%d), want (-1,0)", sx, sy)
	}
	// DeltaX < 0 (scroll left) shifts content RIGHT (+1).
	sx, sy = ExpectedContentShiftForScroll(domain.Action{Kind: domain.ActionScroll, DeltaX: -120})
	if sx != 1 || sy != 0 {
		t.Fatalf("scroll left DeltaX=-120 => (%d,%d), want (+1,0)", sx, sy)
	}
}

func TestVerifyScrollDirectionVerticalAndHorizontal(t *testing.T) {
	before := buildTextPageImage(400, 420, 0, 0)

	// Scroll down (DeltaY < 0): expected content shift UP (0, -1), actual content shift (0, -36).
	afterDown := buildTextPageImage(400, 420, 0, -36)
	res := VerifyScrollDirection(before, afterDown, 200, 210, 0, -1)
	if res.Status != ScrollVerified || res.Axis != "vertical" || res.BestLagPx >= 0 || res.AnchorCount < scrollMinAnchors {
		t.Fatalf("expected ScrollVerified with negative lag, got %+v", res)
	}

	// Scroll up (DeltaY > 0): expected content shift DOWN (0, +1), actual content shift (0, +32).
	afterUp := buildTextPageImage(400, 420, 0, 32)
	res = VerifyScrollDirection(before, afterUp, 200, 210, 0, 1)
	if res.Status != ScrollVerified || res.BestLagPx <= 0 {
		t.Fatalf("expected ScrollVerified with positive lag, got %+v", res)
	}

	// Reversed: requested UP (0, +1) but pixels moved UP (-36).
	res = VerifyScrollDirection(before, afterDown, 200, 210, 0, 1)
	if res.Status != ScrollReversed || res.BestLagPx >= 0 {
		t.Fatalf("expected ScrollReversed, got %+v", res)
	}

	// Horizontal scroll right (DeltaX > 0): expected content shift LEFT (-1, 0), actual (-28, 0).
	afterLeft := buildTextPageImage(400, 420, -28, 0)
	res = VerifyScrollDirection(before, afterLeft, 200, 210, -1, 0)
	if res.Status != ScrollVerified || res.Axis != "horizontal" || res.BestLagPx >= 0 {
		t.Fatalf("expected horizontal ScrollVerified with negative lag, got %+v", res)
	}

	// Horizontal reversed: expected RIGHT (+1, 0) but pixels moved LEFT (-28, 0).
	res = VerifyScrollDirection(before, afterLeft, 200, 210, 1, 0)
	if res.Status != ScrollReversed {
		t.Fatalf("expected horizontal ScrollReversed, got %+v", res)
	}
}

func TestVerifyScrollDirectionStaticCaretEdgeAndLowContrast(t *testing.T) {
	before := buildTextPageImage(400, 420, 0, 0)

	// 1. Static page (boundary hit) -> ScrollNoDirectionalShift.
	res := VerifyScrollDirection(before, before, 200, 210, 0, -1)
	if res.Status != ScrollNoDirectionalShift {
		t.Fatalf("static page must return ScrollNoDirectionalShift, got %+v", res)
	}

	// 2. Static page + blinking caret + scrollbar move inside outer 6% edge -> ScrollNoDirectionalShift.
	afterNoise := buildTextPageImage(400, 420, 0, 0)
	for y := 200; y < 218; y++ {
		for x := 199; x < 201; x++ {
			afterNoise.SetRGBA(x, y, color.RGBA{R: 5, G: 5, B: 5, A: 255})
		}
	}
	// Mutate outer right 5% (scrollbar area) dramatically.
	for y := 50; y < 380; y++ {
		for x := 385; x < 398; x++ {
			afterNoise.SetRGBA(x, y, color.RGBA{R: 0, G: 0, B: 0, A: 255})
		}
	}
	res = VerifyScrollDirection(before, afterNoise, 200, 210, 0, -1)
	if res.Status != ScrollNoDirectionalShift {
		t.Fatalf("caret/scrollbar-only change must return ScrollNoDirectionalShift, got %+v", res)
	}

	// 3. Blank solid white / dark canvas -> ScrollInconclusiveLowContrast.
	blank := image.NewRGBA(image.Rect(0, 0, 400, 420))
	for y := 0; y < 420; y++ {
		for x := 0; x < 400; x++ {
			blank.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	res = VerifyScrollDirection(blank, blank, 200, 210, 0, -1)
	if res.Status != ScrollInconclusiveLowContrast || res.AnchorCount >= scrollMinAnchors {
		t.Fatalf("blank canvas must return ScrollInconclusiveLowContrast, got %+v", res)
	}

	// 4. Symmetric periodic stripes (ambiguous expected vs opposite correlation) -> fail-closed ScrollNoDirectionalShift.
	periodicBefore := image.NewRGBA(image.Rect(0, 0, 360, 360))
	periodicAfter := image.NewRGBA(image.Rect(0, 0, 360, 360))
	for y := 0; y < 360; y++ {
		cB := color.RGBA{R: 255, G: 255, B: 255, A: 255}
		if y%30 < 6 {
			cB = color.RGBA{R: 20, G: 20, B: 20, A: 255}
		}
		cA := color.RGBA{R: 255, G: 255, B: 255, A: 255}
		if (y+15)%30 < 6 {
			cA = color.RGBA{R: 20, G: 20, B: 20, A: 255}
		}
		for x := 0; x < 360; x++ {
			periodicBefore.SetRGBA(x, y, cB)
			periodicAfter.SetRGBA(x, y, cA)
		}
	}
	res = VerifyScrollDirection(periodicBefore, periodicAfter, 180, 180, 0, -1)
	if res.Status != ScrollNoDirectionalShift {
		t.Fatalf("ambiguous periodic stripes must fail closed as ScrollNoDirectionalShift, got %+v", res)
	}

	// 5. Nil, empty, mismatched bounds, and zero expected direction.
	if r := VerifyScrollDirection(nil, before, 0, 0, 0, -1); r.Status != ScrollInconclusiveLowContrast {
		t.Fatalf("nil before should be inconclusive, got %+v", r)
	}
	if r := VerifyScrollDirection(before, buildTextPageImage(200, 200, 0, 0), 0, 0, 0, -1); r.Status != ScrollInconclusiveLowContrast {
		t.Fatalf("mismatched size should be inconclusive, got %+v", r)
	}
	if r := VerifyScrollDirection(before, before, 0, 0, 0, 0); r.Status != ScrollNoDirectionalShift {
		t.Fatalf("zero expected shift should return ScrollNoDirectionalShift, got %+v", r)
	}
}

func buildTallVariedPage(w, h, panelX0, panelX1, shiftY int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := color.RGBA{R: 248, G: 249, B: 252, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, bg)
		}
	}
	// Static high-contrast sidebars outside [panelX0, panelX1) to simulate narrow scrollable panes.
	for y := 30; y < h-30; y += 29 {
		for x := 10; x < panelX0-8; x++ {
			if y%2 == 0 || (y/29)%3 == 0 {
				img.SetRGBA(x, y, color.RGBA{R: 45, G: 55, B: 72, A: 255})
			}
		}
		for x := panelX1 + 8; x < w-10; x++ {
			if y%2 == 0 || (y/29)%2 == 0 {
				img.SetRGBA(x, y, color.RGBA{R: 60, G: 70, B: 90, A: 255})
			}
		}
	}
	// Non-periodic bands across full vertical span (beyond 600px) inside [panelX0, panelX1).
	palette := []color.RGBA{
		{R: 20, G: 30, B: 50, A: 255},
		{R: 200, G: 45, B: 45, A: 255},
		{R: 25, G: 95, B: 210, A: 255},
		{R: 15, G: 135, B: 60, A: 255},
		{R: 120, G: 45, B: 175, A: 255},
		{R: 215, G: 115, B: 20, A: 255},
		{R: 20, G: 145, B: 165, A: 255},
		{R: 90, G: 30, B: 60, A: 255},
	}
	y := -320
	for i := 0; y < h+360; i++ {
		bh := 7 + (i*11)%19
		gap := 18 + (i*17)%37
		c := palette[i%len(palette)]
		for yy := y + shiftY; yy < y+bh+shiftY; yy++ {
			if yy < 0 || yy >= h {
				continue
			}
			for xx := panelX0; xx < panelX1; xx++ {
				img.SetRGBA(xx, yy, c)
			}
		}
		y += bh + gap
	}
	return img
}

func TestVerifyScrollDirectionLargeDeltasNarrowPanelAndLargeJump(t *testing.T) {
	// 1. 180px & 300px vertical scroll on tall 640px page.
	tallBefore := buildTallVariedPage(500, 640, 20, 480, 0)
	tallDown180 := buildTallVariedPage(500, 640, 20, 480, -180)
	res180 := VerifyScrollDirection(tallBefore, tallDown180, 250, 320, 0, -1)
	if res180.Status != ScrollVerified || res180.BestLagPx > -175 || res180.BestLagPx < -185 {
		t.Fatalf("180px scroll down failed: %+v", res180)
	}

	tallDown300 := buildTallVariedPage(500, 640, 20, 480, -300)
	res300 := VerifyScrollDirection(tallBefore, tallDown300, 250, 320, 0, -1)
	if res300.Status != ScrollVerified || res300.BestLagPx > -295 || res300.BestLagPx < -305 {
		t.Fatalf("300px scroll down failed: %+v", res300)
	}

	// Reversed 300px scroll MUST return ScrollReversed.
	resRev300 := VerifyScrollDirection(tallBefore, tallDown300, 250, 320, 0, 1)
	if resRev300.Status != ScrollReversed || resRev300.BestLagPx >= 0 {
		t.Fatalf("reversed 300px scroll must fail closed as ScrollReversed, got %+v", resRev300)
	}

	// 2. Narrow scrollable panel (160px wide) surrounded by busy static sidebars.
	narrowBefore := buildTallVariedPage(600, 640, 220, 380, 0)
	narrowDown180 := buildTallVariedPage(600, 640, 220, 380, -180)
	resNarrow := VerifyScrollDirection(narrowBefore, narrowDown180, 300, 320, 0, -1)
	if resNarrow.Status != ScrollVerified || resNarrow.BestLagPx > -175 || resNarrow.BestLagPx < -185 {
		t.Fatalf("narrow-panel 180px scroll down failed: %+v", resNarrow)
	}

	// Reversed narrow-panel scroll MUST return ScrollReversed.
	resNarrowRev := VerifyScrollDirection(narrowBefore, narrowDown180, 300, 320, 0, 1)
	if resNarrowRev.Status != ScrollReversed || resNarrowRev.BestLagPx >= 0 {
		t.Fatalf("narrow-panel reversed scroll failed: %+v", resNarrowRev)
	}

	// Boundary zero-shift on narrow panel MUST return ScrollNoDirectionalShift.
	resNarrowStatic := VerifyScrollDirection(narrowBefore, narrowBefore, 300, 320, 0, -1)
	if resNarrowStatic.Status != ScrollNoDirectionalShift {
		t.Fatalf("narrow-panel static boundary must return ScrollNoDirectionalShift, got %+v", resNarrowStatic)
	}

	// 3. Full-page jump replacing content entirely (unmatched beyond maxLag) -> ScrollLargeJumpUnmatched.
	jumpAfter := image.NewRGBA(image.Rect(0, 0, 500, 640))
	for y := 0; y < 640; y++ {
		for x := 0; x < 500; x++ {
			jumpAfter.SetRGBA(x, y, color.RGBA{R: 252, G: 252, B: 255, A: 255})
		}
	}
	resJump := VerifyScrollDirection(tallBefore, jumpAfter, 250, 320, 0, -1)
	if resJump.Status != ScrollLargeJumpUnmatched {
		t.Fatalf("full-page unmatched jump expected ScrollLargeJumpUnmatched, got %+v", resJump)
	}
}
