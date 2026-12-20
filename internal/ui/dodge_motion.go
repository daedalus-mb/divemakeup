package ui

import (
	"math"
	"strings"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	liveBarEdgeMarginPx    = 14.0
	liveBarDarwinNotchPad  = 38.0
	liveBarSnapThresholdPx = 24.0
	liveBarSnapEdgeInsetPx = 8.0
	twoStageEscWindow      = time.Second
)

func isFiniteFloat64(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// ComputeLiveBarAnchor calculates the screen position for the floating LiveBar respecting
// WorkArea-first semantics (preserving menu bar & dock/taskbar exclusions), adding a conservative
// 38pt macOS notch/menu-bar inset ONLY when WorkArea is missing/invalid or coincides with full
// Bounds.Y, and clamping cleanly across negative multi-monitor coordinates and oversized panels.
func ComputeLiveBarAnchor(dock config.LiveBarDock, panelW, panelH float64, workArea, bounds domain.Rect, goos string) domain.Point {
	area := workArea
	workAreaValid := workArea.Valid()
	if !workAreaValid {
		if bounds.Valid() {
			area = bounds
		} else {
			area = domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720}
		}
	}
	if math.IsNaN(panelW) || math.IsInf(panelW, 0) || panelW <= 0 {
		panelW = float64(liveBarWindowWidth)
	}
	if math.IsNaN(panelH) || math.IsInf(panelH, 0) || panelH <= 0 {
		panelH = float64(liveBarCompactH)
	}

	topInset := liveBarEdgeMarginPx
	if strings.EqualFold(strings.TrimSpace(goos), "darwin") {
		if !workAreaValid || (bounds.Valid() && workArea.Y <= bounds.Y+1) {
			topInset = liveBarDarwinNotchPad
		}
	}

	var x, y float64
	switch config.LiveBarDock(strings.ToLower(strings.TrimSpace(string(dock)))) {
	case config.LiveBarDockBottomCenter:
		x = area.X + (area.Width-panelW)/2
		y = area.Y + area.Height - panelH - liveBarEdgeMarginPx
	case config.LiveBarDockTopRight:
		x = area.X + area.Width - panelW - liveBarEdgeMarginPx
		y = area.Y + topInset
	case config.LiveBarDockTopLeft:
		x = area.X + liveBarEdgeMarginPx
		y = area.Y + topInset
	default: // top_center
		x = area.X + (area.Width-panelW)/2
		y = area.Y + topInset
	}

	// Clamp within area (handles negative multi-monitor coordinates and oversized panels safely).
	maxX := area.X + area.Width - panelW
	if maxX < area.X {
		x = area.X
	} else {
		if x < area.X {
			x = area.X
		}
		if x > maxX {
			x = maxX
		}
	}
	maxY := area.Y + area.Height - panelH
	if maxY < area.Y {
		y = area.Y
	} else {
		if y < area.Y {
			y = area.Y
		}
		if y > maxY {
			y = maxY
		}
	}
	return domain.Point{X: math.Round(x), Y: math.Round(y)}
}

// ComputeDodgePosition moves a floating LiveBar panel away from clickTarget right before an OS
// action lands near it, staying strictly inside workArea with a safe margin.
func ComputeDodgePosition(panelRect domain.Rect, clickTarget domain.Point, workArea domain.Rect) domain.Point {
	const margin = 24.0
	if !panelRect.Valid() || !workArea.Valid() || !clickTarget.Valid() {
		return domain.Point{X: panelRect.X, Y: panelRect.Y}
	}
	expanded := domain.Rect{
		X:      panelRect.X - margin,
		Y:      panelRect.Y - margin,
		Width:  panelRect.Width + 2*margin,
		Height: panelRect.Height + 2*margin,
	}
	if !expanded.Contains(clickTarget) {
		return domain.Point{X: panelRect.X, Y: panelRect.Y}
	}

	// Prefer dodging vertically opposite the target (top <-> bottom of workArea).
	midY := workArea.Y + workArea.Height/2
	var newY float64
	if clickTarget.Y < midY {
		newY = workArea.Y + workArea.Height - panelRect.Height - margin
	} else {
		newY = workArea.Y + margin
	}
	newX := panelRect.X
	if newX+panelRect.Width > workArea.X+workArea.Width-margin {
		newX = workArea.X + workArea.Width - panelRect.Width - margin
	}
	if newX < workArea.X {
		newX = workArea.X
	}
	if newY+panelRect.Height > workArea.Y+workArea.Height {
		newY = workArea.Y + workArea.Height - panelRect.Height
	}
	if newY < workArea.Y {
		newY = workArea.Y
	}
	return domain.Point{X: newX, Y: newY}
}

// ComputeDodgePositionForAction is a visual guidance anti-occlusion helper (NOT a cross-process
// broker execution lock — Codex P2-16). It repositions the floating LiveBar away from an annotated
// target point, coordinate-less scroll center, or drag trajectory crossing the panel (using exact
// Liang-Barsky segment-rect intersection). If no strictly collision-free slot exists inside
// workArea, it returns the current panel position with dodged=false instead of jittering.
func ComputeDodgePositionForAction(panelRect domain.Rect, action domain.Action, activeWindowBounds domain.Rect, workArea domain.Rect) (domain.Point, bool) {
	return ComputeDodgePositionForActions(panelRect, []domain.Action{action}, activeWindowBounds, workArea)
}

// ComputeDodgePositionForActions extends ComputeDodgePositionForAction to avoid ALL target points,
// coordinate-less scroll centers, and drag/polyline segments in a batch simultaneously (Codex B P2-7, Pi B P1-1).
// Hit-avoidance expansion uses 120×54 pt (half-extents of broker/planning_watch.go's 240×108 target patch)
// so near-panel clicks cannot cause repeated verification stale retries while docking stays at a clean 24 pt edge inset.
func ComputeDodgePositionForActions(panelRect domain.Rect, actions []domain.Action, activeWindowBounds domain.Rect, workArea domain.Rect) (domain.Point, bool) {
	const (
		edgeMargin   = 24.0
		avoidMarginX = 120.0
		avoidMarginY = 54.0
	)
	cur := domain.Point{X: panelRect.X, Y: panelRect.Y}
	if !panelRect.Valid() || !workArea.Valid() || len(actions) == 0 {
		return cur, false
	}
	expand := func(r domain.Rect) domain.Rect {
		return domain.Rect{
			X:      r.X - avoidMarginX,
			Y:      r.Y - avoidMarginY,
			Width:  r.Width + 2*avoidMarginX,
			Height: r.Height + 2*avoidMarginY,
		}
	}

	checks := make([]func(domain.Rect) bool, 0, len(actions))
	for _, action := range actions {
		act := action
		switch act.Kind {
		case domain.ActionDrag:
			if !act.TargetPoint.Valid() || !act.EndPoint.Valid() {
				continue
			}
			p0, p1 := act.TargetPoint, act.EndPoint
			checks = append(checks, func(r domain.Rect) bool {
				return segmentIntersectsRect(p0, p1, expand(r))
			})
		case domain.ActionScroll:
			pt := act.TargetPoint
			if act.CoordinateLess || (pt.X == 0 && pt.Y == 0) {
				if !activeWindowBounds.Valid() {
					continue
				}
				pt = domain.Point{
					X: activeWindowBounds.X + activeWindowBounds.Width/2,
					Y: activeWindowBounds.Y + activeWindowBounds.Height/2,
				}
			}
			if !pt.Valid() {
				continue
			}
			targetPt := pt
			checks = append(checks, func(r domain.Rect) bool {
				return expand(r).Contains(targetPt)
			})
		case domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick, domain.ActionMove:
			if !act.TargetPoint.Valid() {
				continue
			}
			targetPt := act.TargetPoint
			checks = append(checks, func(r domain.Rect) bool {
				return expand(r).Contains(targetPt)
			})
		}
	}
	if len(checks) == 0 {
		return cur, false
	}

	collides := func(r domain.Rect) bool {
		for _, chk := range checks {
			if chk(r) {
				return true
			}
		}
		return false
	}

	if !collides(panelRect) {
		return cur, false
	}

	clampPos := func(x, y float64) domain.Point {
		maxX := workArea.X + workArea.Width - panelRect.Width
		if maxX < workArea.X {
			x = workArea.X
		} else {
			x = math.Max(workArea.X, math.Min(x, maxX))
		}
		maxY := workArea.Y + workArea.Height - panelRect.Height
		if maxY < workArea.Y {
			y = workArea.Y
		} else {
			y = math.Max(workArea.Y, math.Min(y, maxY))
		}
		return domain.Point{X: math.Round(x), Y: math.Round(y)}
	}

	topY := workArea.Y + edgeMargin
	botY := workArea.Y + workArea.Height - panelRect.Height - edgeMargin
	leftX := workArea.X + edgeMargin
	rightX := workArea.X + workArea.Width - panelRect.Width - edgeMargin
	centerX := workArea.X + (workArea.Width-panelRect.Width)/2
	midY := workArea.Y + (workArea.Height-panelRect.Height)/2

	candidates := []domain.Point{
		clampPos(panelRect.X, botY),
		clampPos(panelRect.X, topY),
		clampPos(centerX, botY),
		clampPos(centerX, topY),
		clampPos(leftX, botY),
		clampPos(rightX, botY),
		clampPos(leftX, topY),
		clampPos(rightX, topY),
		clampPos(leftX, midY),
		clampPos(rightX, midY),
	}

	found := false
	best := cur
	bestDist := math.Inf(1)
	for _, cand := range candidates {
		candRect := domain.Rect{X: cand.X, Y: cand.Y, Width: panelRect.Width, Height: panelRect.Height}
		if collides(candRect) {
			continue
		}
		d := math.Hypot(cand.X-cur.X, cand.Y-cur.Y)
		if !found || d < bestDist {
			found = true
			best = cand
			bestDist = d
		}
	}
	if !found {
		return cur, false
	}
	return best, true
}

// segmentIntersectsRect performs exact Liang-Barsky parametric clipping to test whether closed
// segment p0->p1 intersects closed rectangle r.
func segmentIntersectsRect(p0, p1 domain.Point, r domain.Rect) bool {
	if !p0.Valid() || !p1.Valid() || !r.Valid() {
		return false
	}
	dx := p1.X - p0.X
	dy := p1.Y - p0.Y
	t0, t1 := 0.0, 1.0
	clip := func(p, q float64) bool {
		if p == 0 {
			return q >= 0
		}
		t := q / p
		if p < 0 {
			if t > t1 {
				return false
			}
			if t > t0 {
				t0 = t
			}
		} else {
			if t < t0 {
				return false
			}
			if t < t1 {
				t1 = t
			}
		}
		return true
	}
	if !clip(-dx, p0.X-r.X) {
		return false
	}
	if !clip(dx, r.X+r.Width-p0.X) {
		return false
	}
	if !clip(-dy, p0.Y-r.Y) {
		return false
	}
	if !clip(dy, r.Y+r.Height-p0.Y) {
		return false
	}
	return t0 <= t1
}

// AvoidRegionKind classifies UI obstacles for smart reply-card placement (v0.5.1 Batch 2.4).
type AvoidRegionKind uint8

const (
	RegionInputField AvoidRegionKind = iota
	RegionModal
	RegionContainer
)

// AvoidRegion pairs a screen rectangle with its semantic obstacle class.
type AvoidRegion struct {
	Rect domain.Rect
	Kind AvoidRegionKind
}

func intersectRect(a, b domain.Rect) domain.Rect {
	if !a.Valid() || !b.Valid() {
		return domain.Rect{}
	}
	x1 := math.Max(a.X, b.X)
	y1 := math.Max(a.Y, b.Y)
	x2 := math.Min(a.X+a.Width, b.X+b.Width)
	y2 := math.Min(a.Y+a.Height, b.Y+b.Height)
	if x2 <= x1 || y2 <= y1 {
		return domain.Rect{}
	}
	return domain.Rect{X: x1, Y: y1, Width: x2 - x1, Height: y2 - y1}
}

// ComputeSmartCardPlacement positions a reply/tip card inside workArea while avoiding active
// inputs and modals. Regions are intersected with workArea first (safe for multi-monitor setups),
// and ONLY non-modal RegionContainer regions covering >=65% of workArea are ignored (Codex P1-14).
func ComputeSmartCardPlacement(cardSize domain.Size, preferred domain.Point, avoidRegions []AvoidRegion, workArea domain.Rect) domain.Point {
	const pad = 12.0
	if !workArea.Valid() || !cardSize.Valid() {
		return preferred
	}
	clampPt := func(pt domain.Point) domain.Point {
		x, y := pt.X, pt.Y
		if math.IsNaN(x) || math.IsInf(x, 0) {
			x = workArea.X
		}
		if math.IsNaN(y) || math.IsInf(y, 0) {
			y = workArea.Y
		}
		maxX := workArea.X + workArea.Width - cardSize.Width
		if maxX < workArea.X {
			x = workArea.X
		} else {
			x = math.Max(workArea.X, math.Min(x, maxX))
		}
		maxY := workArea.Y + workArea.Height - cardSize.Height
		if maxY < workArea.Y {
			y = workArea.Y
		} else {
			y = math.Max(workArea.Y, math.Min(y, maxY))
		}
		return domain.Point{X: math.Round(x), Y: math.Round(y)}
	}

	workAreaPx := workArea.Width * workArea.Height
	activeObstacles := make([]domain.Rect, 0, len(avoidRegions))
	for _, r := range avoidRegions {
		clipped := intersectRect(r.Rect, workArea)
		if !clipped.Valid() {
			continue
		}
		if r.Kind == RegionContainer && workAreaPx > 0 && (clipped.Width*clipped.Height)/workAreaPx >= 0.65 {
			continue
		}
		activeObstacles = append(activeObstacles, clipped)
	}

	base := clampPt(preferred)
	if len(activeObstacles) == 0 {
		return base
	}

	overlapArea := func(pt domain.Point) float64 {
		card := domain.Rect{X: pt.X, Y: pt.Y, Width: cardSize.Width, Height: cardSize.Height}
		total := 0.0
		for _, ob := range activeObstacles {
			inter := intersectRect(card, ob)
			if inter.Valid() {
				total += inter.Width * inter.Height
			}
		}
		return total
	}
	if overlapArea(base) == 0 {
		return base
	}

	candidates := []domain.Point{
		base,
		clampPt(domain.Point{X: workArea.X + pad, Y: workArea.Y + pad}),
		clampPt(domain.Point{X: workArea.X + workArea.Width - cardSize.Width - pad, Y: workArea.Y + pad}),
		clampPt(domain.Point{X: workArea.X + pad, Y: workArea.Y + workArea.Height - cardSize.Height - pad}),
		clampPt(domain.Point{X: workArea.X + workArea.Width - cardSize.Width - pad, Y: workArea.Y + workArea.Height - cardSize.Height - pad}),
		clampPt(domain.Point{X: workArea.X + (workArea.Width-cardSize.Width)/2, Y: workArea.Y + pad}),
		clampPt(domain.Point{X: workArea.X + (workArea.Width-cardSize.Width)/2, Y: workArea.Y + workArea.Height - cardSize.Height - pad}),
	}
	for _, ob := range activeObstacles {
		candidates = append(candidates,
			clampPt(domain.Point{X: ob.X, Y: ob.Y - cardSize.Height - pad}),
			clampPt(domain.Point{X: ob.X, Y: ob.Y + ob.Height + pad}),
			clampPt(domain.Point{X: ob.X - cardSize.Width - pad, Y: ob.Y}),
			clampPt(domain.Point{X: ob.X + ob.Width + pad, Y: ob.Y}),
		)
	}

	best := base
	bestOverlap := overlapArea(base)
	bestDist := 0.0
	for _, c := range candidates {
		ov := overlapArea(c)
		d := math.Hypot(c.X-base.X, c.Y-base.Y)
		if ov < bestOverlap-1e-6 || (math.Abs(ov-bestOverlap) <= 1e-6 && d < bestDist) {
			best = c
			bestOverlap = ov
			bestDist = d
		}
	}
	return best
}

// InterpolatePolylineProgress computes progressive 60fps ink stroke vertices for Tutor whiteboard
// animations (progress in [0,1]). Rejects non-finite input vertices fail-safe and respects reduceMotion.
func InterpolatePolylineProgress(points []domain.Point, progress float64, reduceMotion bool) []domain.Point {
	clean := make([]domain.Point, 0, len(points))
	for _, p := range points {
		if p.Valid() {
			clean = append(clean, p)
		}
	}
	points = clean
	if len(points) <= 1 || reduceMotion || progress >= 1.0 {
		return append([]domain.Point(nil), points...)
	}
	if progress <= 0 || math.IsNaN(progress) {
		return []domain.Point{points[0]}
	}
	segLens := make([]float64, len(points)-1)
	totalLen := 0.0
	for i := 0; i < len(points)-1; i++ {
		d := math.Hypot(points[i+1].X-points[i].X, points[i+1].Y-points[i].Y)
		segLens[i] = d
		totalLen += d
	}
	if totalLen <= 1e-6 {
		return append([]domain.Point(nil), points...)
	}

	targetDist := totalLen * progress
	out := []domain.Point{points[0]}
	acc := 0.0
	for i, seg := range segLens {
		if seg <= 1e-6 {
			acc += seg
			continue
		}
		if acc+seg < targetDist {
			out = append(out, points[i+1])
			acc += seg
			continue
		}
		t := (targetDist - acc) / seg
		if t < 0 {
			t = 0
		} else if t > 1 {
			t = 1
		}
		out = append(out, domain.Point{
			X: points[i].X + (points[i+1].X-points[i].X)*t,
			Y: points[i].Y + (points[i+1].Y-points[i].Y)*t,
		})
		return out
	}
	return append([]domain.Point(nil), points...)
}

// AccessibilityTokens holds WCAG-friendly contrast and transparency overrides.
type AccessibilityTokens struct {
	SurfaceHex    string
	BorderHex     string
	TextPrimary   string
	BorderWidthPx float32
	Opacity       float32
}

// ResolveAccessibilityTokens adapts UI surface tokens when HighContrast or ReduceTransparency is active.
func ResolveAccessibilityTokens(highContrast, reduceTransparency bool) AccessibilityTokens {
	tok := AccessibilityTokens{
		SurfaceHex:    "#F7F6F2",
		BorderHex:     "#E5E7EB",
		TextPrimary:   "#111827",
		BorderWidthPx: 1,
		Opacity:       0.92,
	}
	if reduceTransparency {
		tok.Opacity = 1.0
	}
	if highContrast {
		tok.SurfaceHex = "#FFFFFF"
		tok.BorderHex = "#111827"
		tok.TextPrimary = "#000000"
		tok.BorderWidthPx = 2
		tok.Opacity = 1.0
	}
	return tok
}

// FormatAnnounceThenReveal implements privacy-safe "announce before reveal" for spoken/visible
// summaries of potentially private desktop content.
func FormatAnnounceThenReveal(categoryLabel, detail string, revealed bool) string {
	cat := strings.TrimSpace(categoryLabel)
	if cat == "" {
		cat = "Private content"
	}
	if !revealed {
		return cat + " detected (hidden — click or say reveal to inspect)"
	}
	return strings.TrimSpace(detail)
}

// WindowGlideController is a pure-Go, lock-protected, cancellable ease-out cubic interpolator
// for smooth floating LiveBar dodge transitions. Non-finite coordinates fail closed.
type WindowGlideController struct {
	mu       sync.Mutex
	gen      uint64
	active   bool
	fromX    float64
	fromY    float64
	toX      float64
	toY      float64
	start    time.Time
	duration time.Duration
}

// Start begins a new glide from (fromX, fromY) to (toX, toY), cancelling any in-flight glide.
// Returns 0 without activating when any coordinate is NaN or Inf.
// When reduceMotion is true or duration <= 0, the target snaps immediately and Step reports active=false.
func (c *WindowGlideController) Start(fromX, fromY, toX, toY float64, duration time.Duration, reduceMotion bool, now time.Time) uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !isFiniteFloat64(fromX) || !isFiniteFloat64(fromY) || !isFiniteFloat64(toX) || !isFiniteFloat64(toY) {
		c.active = false
		c.gen++
		return 0
	}
	c.gen++
	c.fromX = fromX
	c.fromY = fromY
	c.toX = toX
	c.toY = toY
	c.start = now
	c.duration = duration
	if reduceMotion || duration <= 0 || (fromX == toX && fromY == toY) {
		c.active = false
		return c.gen
	}
	c.active = true
	return c.gen
}

// Cancel aborts any active glide immediately and invalidates its generation token.
func (c *WindowGlideController) Cancel() {
	c.mu.Lock()
	c.active = false
	c.gen++
	c.mu.Unlock()
}

// Step advances the glide to now using ease-out cubic interpolation.
// When inactive or finished, returns the settled target coordinates with active=false.
func (c *WindowGlideController) Step(now time.Time) (x, y float64, active bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.active {
		return c.toX, c.toY, false
	}
	elapsed := now.Sub(c.start)
	if elapsed <= 0 {
		return c.fromX, c.fromY, true
	}
	if elapsed >= c.duration {
		c.active = false
		return c.toX, c.toY, false
	}
	t := float64(elapsed) / float64(c.duration)
	inv := 1.0 - t
	eased := 1.0 - inv*inv*inv
	return c.fromX + (c.toX-c.fromX)*eased, c.fromY + (c.toY-c.fromY)*eased, true
}

// SnapAnchorToWorkArea validates finite coordinates (falling back to top-center of workArea on
// NaN/Inf), clamps strictly inside workArea (supporting rotated 0°/90°/180°/270° and negative
// multi-display bounds), and snaps to "top", "left", "right", or "bottom" when within 24 DIPs.
func SnapAnchorToWorkArea(x, y, winW, winH float64, workArea domain.Rect) (clampedX, clampedY float64, edge string) {
	area := workArea
	if !area.Valid() {
		area = domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720}
	}
	if !isFiniteFloat64(winW) || winW <= 0 {
		winW = float64(liveBarWindowWidth)
	}
	if !isFiniteFloat64(winH) || winH <= 0 {
		winH = float64(liveBarCompactH)
	}
	if !isFiniteFloat64(x) || !isFiniteFloat64(y) {
		x = area.X + (area.Width-winW)/2
		y = area.Y
	}

	maxX := area.X + area.Width - winW
	if maxX < area.X {
		clampedX = area.X
	} else {
		clampedX = math.Max(area.X, math.Min(x, maxX))
	}
	maxY := area.Y + area.Height - winH
	if maxY < area.Y {
		clampedY = area.Y
	} else {
		clampedY = math.Max(area.Y, math.Min(y, maxY))
	}

	bestDist := math.Inf(1)
	if maxY >= area.Y {
		if d := clampedY - area.Y; d <= liveBarSnapThresholdPx && d < bestDist {
			bestDist = d
			edge = "top"
		}
		if d := maxY - clampedY; d <= liveBarSnapThresholdPx && d < bestDist {
			bestDist = d
			edge = "bottom"
		}
	}
	if maxX >= area.X {
		if d := clampedX - area.X; d <= liveBarSnapThresholdPx && d < bestDist {
			bestDist = d
			edge = "left"
		}
		if d := maxX - clampedX; d <= liveBarSnapThresholdPx && d < bestDist {
			bestDist = d
			edge = "right"
		}
	}

	switch edge {
	case "top":
		clampedY = area.Y
	case "bottom":
		clampedY = maxY
	case "left":
		clampedX = area.X
	case "right":
		clampedX = maxX
	}
	return clampedX, clampedY, edge
}

// SnapLiveBarAnchorWithInset clamps (x, y) strictly inside workArea (matching the exact math bounds
// of SnapAnchorToWorkArea) and applies an optional breathing inset ONLY when snapping to an edge
// within liveBarSnapThresholdPx (24 DIPs). Negative/non-finite insets degrade to 0, and each axis
// degrades to 0 if the workArea cannot accommodate winSize + 2*inset. Center positions (distance > 24
// from all four edges) stay completely untouched with edge == "".
// NaN/Inf input coordinates fall back to top-center + effective top inset.
func SnapLiveBarAnchorWithInset(x, y, winW, winH float64, workArea domain.Rect, insetPx float64) (clampedX, clampedY float64, edge string) {
	area := workArea
	if !area.Valid() {
		area = domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720}
	}
	if !isFiniteFloat64(winW) || winW <= 0 {
		winW = float64(liveBarWindowWidth)
	}
	if !isFiniteFloat64(winH) || winH <= 0 {
		winH = float64(liveBarCompactH)
	}

	effInsetX, effInsetY := 0.0, 0.0
	if isFiniteFloat64(insetPx) && insetPx > 0 {
		if winW+2*insetPx <= area.Width {
			effInsetX = insetPx
		}
		if winH+2*insetPx <= area.Height {
			effInsetY = insetPx
		}
	}

	fallbackTop := !isFiniteFloat64(x) || !isFiniteFloat64(y)
	if fallbackTop {
		x = area.X + (area.Width-winW)/2
		y = area.Y
	}

	maxX := area.X + area.Width - winW
	if maxX < area.X {
		clampedX = area.X
	} else {
		clampedX = math.Max(area.X, math.Min(x, maxX))
	}
	maxY := area.Y + area.Height - winH
	if maxY < area.Y {
		clampedY = area.Y
	} else {
		clampedY = math.Max(area.Y, math.Min(y, maxY))
	}

	bestDist := math.Inf(1)
	if maxY >= area.Y {
		if d := clampedY - area.Y; d <= liveBarSnapThresholdPx && d < bestDist {
			bestDist = d
			edge = "top"
		}
		if d := maxY - clampedY; d <= liveBarSnapThresholdPx && d < bestDist {
			bestDist = d
			edge = "bottom"
		}
	}
	if maxX >= area.X {
		if d := clampedX - area.X; d <= liveBarSnapThresholdPx && d < bestDist {
			bestDist = d
			edge = "left"
		}
		if d := maxX - clampedX; d <= liveBarSnapThresholdPx && d < bestDist {
			bestDist = d
			edge = "right"
		}
	}

	switch edge {
	case "top":
		clampedY = area.Y + effInsetY
	case "bottom":
		clampedY = maxY - effInsetY
	case "left":
		clampedX = area.X + effInsetX
	case "right":
		clampedX = maxX - effInsetX
	}
	return clampedX, clampedY, edge
}

// EscAction identifies the action returned by TwoStageEscController.
type EscAction uint8

const (
	EscActionNone EscAction = iota
	EscActionEmergencyStop
	EscActionCloseDrawer
	EscActionHideBar
)

func (a EscAction) String() string {
	switch a {
	case EscActionEmergencyStop:
		return "emergency_stop"
	case EscActionCloseDrawer:
		return "close_drawer"
	case EscActionHideBar:
		return "hide_bar"
	default:
		return "none"
	}
}

// TwoStageEscController implements a monotonic-clock two-stage Escape state machine:
// busy -> EmergencyStop (arming a 1s secondary hide window); second Esc while idle within 1s -> HideBar;
// otherwise idle+drawerOpen -> CloseDrawer; idle -> HideBar.
type TwoStageEscController struct {
	mu      sync.Mutex
	nowFn   func() time.Time
	armed   bool
	armedAt time.Time
	window  time.Duration
}

// NewTwoStageEscController creates a TwoStageEscController using monotonic time.Now when nowFn is nil.
func NewTwoStageEscController(nowFn func() time.Time) *TwoStageEscController {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &TwoStageEscController{
		nowFn:  nowFn,
		window: twoStageEscWindow,
	}
}

// HandleEsc evaluates the next Esc action from current busy/drawerOpen state and monotonic clock.
func (c *TwoStageEscController) HandleEsc(busy bool, drawerOpen bool) EscAction {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if c.nowFn != nil {
		now = c.nowFn()
	}
	if busy {
		c.armed = true
		c.armedAt = now
		return EscActionEmergencyStop
	}
	if c.armed {
		elapsed := now.Sub(c.armedAt)
		c.armed = false
		c.armedAt = time.Time{}
		if elapsed >= 0 && elapsed <= c.window {
			return EscActionHideBar
		}
	}
	if drawerOpen {
		return EscActionCloseDrawer
	}
	return EscActionHideBar
}

// Reset clears any armed secondary hide window.
func (c *TwoStageEscController) Reset() {
	c.mu.Lock()
	c.armed = false
	c.armedAt = time.Time{}
	c.mu.Unlock()
}
