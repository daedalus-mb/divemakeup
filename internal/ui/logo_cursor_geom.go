package ui

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// Brand and M1.5 action-feedback palette constants matching packaging/assets/logo.svg
// and scripts/gen_icons.go.
const (
	LogoRingStartHex       = "#58C1F8"
	LogoRingMidHex         = "#3C83F6"
	LogoRingEndHex         = "#3052DF"
	LogoCursorStartHex     = "#4CA9F6"
	LogoCursorMidHex       = "#3771EF"
	LogoCursorEndHex       = "#2E50DC"
	ActionPendingAmberHex  = "#F59E0B"
	ActionDeniedRedHex     = "#EF4444"
	ActionTakeoverAmberHex = "#D97706"
)

const (
	logoCursorOriginX = 244.0
	logoCursorOriginY = 244.0
	logoCursorNormDen = 160.0
	logoCursorSteps   = 24
	logoArcStartDeg   = 90.0
	logoArcEndDeg     = 360.0 // exact 270.0° sweep; leaves bottom-right 0°..90° quadrant open for the cursor dart
	defaultLogoArcPts = 48
)

var canonicalLogoCursorNorm = initCanonicalLogoCursorNorm()

// buildLogoRoundedPolygon samples a closed polygon with exact circular-arc corner fillets
// (both convex and concave), matching scripts/gen_icons.go and packaging/assets/logo.svg.
func buildLogoRoundedPolygon(verts [][2]float64, radii []float64, arcSteps int) [][2]float64 {
	n := len(verts)
	if n < 3 || len(radii) != n || arcSteps < 1 {
		return nil
	}
	out := make([][2]float64, 0, n*(arcSteps+1))
	for i := 0; i < n; i++ {
		prev := verts[(i-1+n)%n]
		curr := verts[i]
		next := verts[(i+1)%n]
		rad := radii[i]

		v1x, v1y := prev[0]-curr[0], prev[1]-curr[1]
		v2x, v2y := next[0]-curr[0], next[1]-curr[1]
		l1 := math.Hypot(v1x, v1y)
		l2 := math.Hypot(v2x, v2y)
		if l1 <= 1e-9 || l2 <= 1e-9 {
			out = append(out, curr)
			continue
		}
		u1x, u1y := v1x/l1, v1y/l1
		u2x, u2y := v2x/l2, v2y/l2

		dot := math.Max(-1.0, math.Min(1.0, u1x*u2x+u1y*u2y))
		theta := math.Acos(dot)
		halfTheta := theta / 2.0
		if halfTheta <= 1e-6 || math.Abs(math.Pi/2.0-halfTheta) <= 1e-6 || rad <= 0 {
			out = append(out, curr)
			continue
		}

		tanHalf := math.Tan(halfTheta)
		sinHalf := math.Sin(halfTheta)
		d := rad / tanHalf
		maxD := math.Min(l1, l2) * 0.42
		if d > maxD {
			d = maxD
		}
		actualR := d * tanHalf

		ax, ay := curr[0]+u1x*d, curr[1]+u1y*d
		bx, by := curr[0]+u2x*d, curr[1]+u2y*d

		// Bisector direction from vertex toward the fillet circle center.
		bsx, bsy := u1x+u2x, u1y+u2y
		bsl := math.Hypot(bsx, bsy)
		if bsl <= 1e-9 {
			out = append(out, curr)
			continue
		}
		bsx, bsy = bsx/bsl, bsy/bsl
		centerDist := actualR / sinHalf
		cx := curr[0] + bsx*centerDist
		cy := curr[1] + bsy*centerDist

		angA := math.Atan2(ay-cy, ax-cx)
		angB := math.Atan2(by-cy, bx-cx)
		diff := angB - angA
		for diff > math.Pi {
			diff -= 2 * math.Pi
		}
		for diff < -math.Pi {
			diff += 2 * math.Pi
		}
		for s := 0; s <= arcSteps; s++ {
			t := float64(s) / float64(arcSteps)
			ang := angA + diff*t
			out = append(out, [2]float64{
				cx + actualR*math.Cos(ang),
				cy + actualR*math.Sin(ang),
			})
		}
	}
	return out
}

func initCanonicalLogoCursorNorm() [][2]float64 {
	raw := buildLogoRoundedPolygon(
		[][2]float64{
			{244.0, 244.0},
			{302.0, 404.0},
			{338.0, 338.0},
			{404.0, 302.0},
		},
		[]float64{11.5, 11.5, 14.0, 11.5},
		logoCursorSteps,
	)
	if len(raw) == 0 {
		return nil
	}

	norm := make([][2]float64, len(raw))
	tipIdx := 0
	minSum := math.Inf(1)
	for i, pt := range raw {
		nx := (pt[0] - logoCursorOriginX) / logoCursorNormDen
		ny := (pt[1] - logoCursorOriginY) / logoCursorNormDen
		norm[i] = [2]float64{nx, ny}
		if sum := nx + ny; sum < minSum {
			minSum = sum
			tipIdx = i
		}
	}

	// Shift so the rounded tip apex on the top-left boundary sits strictly at (0, 0)
	// (0.000 DIP anchor error rather than the 0.71 DIP bounding-box corner offset).
	shiftX, shiftY := norm[tipIdx][0], norm[tipIdx][1]
	for i := range norm {
		norm[i][0] -= shiftX
		norm[i][1] -= shiftY
	}
	return norm
}

// BuildLogoCursorDartPoints returns a fresh copy of the canonical rounded Dive Makeup cursor
// polygon scaled to sizeDIP and anchored with its rounded tip apex at (tipX, tipY).
func BuildLogoCursorDartPoints(tipX, tipY, sizeDIP float32) [][2]float32 {
	if !isFiniteFloat64(float64(tipX)) || !isFiniteFloat64(float64(tipY)) ||
		!isFiniteFloat64(float64(sizeDIP)) || sizeDIP <= 0 || len(canonicalLogoCursorNorm) == 0 {
		return nil
	}
	pts := make([][2]float32, len(canonicalLogoCursorNorm))
	scale := float64(sizeDIP)
	tx := float64(tipX)
	ty := float64(tipY)
	for i, pt := range canonicalLogoCursorNorm {
		pts[i] = [2]float32{
			float32(tx + pt[0]*scale),
			float32(ty + pt[1]*scale),
		}
	}
	return pts
}

// BuildLogoCursorDartPath returns a closed MyGo vector path for the canonical rounded Dive Makeup
// cursor dart anchored at (tipX, tipY).
func BuildLogoCursorDartPath(tipX, tipY, sizeDIP float32) *ui.Path {
	pts := BuildLogoCursorDartPoints(tipX, tipY, sizeDIP)
	if len(pts) < 3 {
		return nil
	}
	path := (&ui.Path{}).Cap(ui.RoundCap).Join(ui.RoundJoin).MoveTo(pts[0][0], pts[0][1])
	for _, pt := range pts[1:] {
		path.LineTo(pt[0], pt[1])
	}
	return path.Close()
}

// BuildLogoGuidanceArcPointsRotated samples a 270-degree open guidance arc centered at (cx, cy),
// rotated clockwise by offsetDeg degrees from the canonical start angle (90°..360°).
func BuildLogoGuidanceArcPointsRotated(cx, cy, radius, offsetDeg float32, steps int) [][2]float32 {
	if !isFiniteFloat64(float64(cx)) || !isFiniteFloat64(float64(cy)) ||
		!isFiniteFloat64(float64(radius)) || !isFiniteFloat64(float64(offsetDeg)) || radius <= 0 {
		return nil
	}
	if steps <= 0 {
		steps = defaultLogoArcPts
	} else if steps < 8 {
		steps = 8
	}
	pts := make([][2]float32, steps+1)
	fcx := float64(cx)
	fcy := float64(cy)
	fr := float64(radius)
	startDeg := logoArcStartDeg + float64(offsetDeg)
	sweep := logoArcEndDeg - logoArcStartDeg
	for i := 0; i <= steps; i++ {
		deg := startDeg + sweep*(float64(i)/float64(steps))
		rad := deg * math.Pi / 180.0
		pts[i] = [2]float32{
			float32(fcx + fr*math.Cos(rad)),
			float32(fcy + fr*math.Sin(rad)),
		}
	}
	return pts
}

// BuildLogoGuidanceArcPoints samples the canonical 270-degree open guidance arc centered at
// (cx, cy), sweeping clockwise from 90° through 180°/270° to 360° (0°), leaving the bottom-right
// 0°..90° quadrant (centered at 45°) open for the cursor dart.
func BuildLogoGuidanceArcPoints(cx, cy, radius float32, steps int) [][2]float32 {
	return BuildLogoGuidanceArcPointsRotated(cx, cy, radius, 0, steps)
}

// BuildLogoGuidanceArcPathRotated returns an open, round-capped MyGo vector path for a 270-degree
// guidance arc centered at (cx, cy) rotated by offsetDeg degrees.
func BuildLogoGuidanceArcPathRotated(cx, cy, radius, offsetDeg float32, steps int) *ui.Path {
	pts := BuildLogoGuidanceArcPointsRotated(cx, cy, radius, offsetDeg, steps)
	if len(pts) < 2 {
		return nil
	}
	path := (&ui.Path{}).Cap(ui.RoundCap).Join(ui.RoundJoin).MoveTo(pts[0][0], pts[0][1])
	for _, pt := range pts[1:] {
		path.LineTo(pt[0], pt[1])
	}
	return path
}

// BuildLogoGuidanceArcPath returns an open, round-capped MyGo vector path for the canonical
// 270-degree open guidance arc centered at (cx, cy).
func BuildLogoGuidanceArcPath(cx, cy, radius float32, steps int) *ui.Path {
	return BuildLogoGuidanceArcPathRotated(cx, cy, radius, 0, steps)
}
