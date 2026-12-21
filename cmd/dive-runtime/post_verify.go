package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"runtime"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/classic"
	"github.com/web-casa/divemakeup/internal/media"
)

const (
	postVerifyPatchRadiusPx    = 64
	postVerifyLumaThreshold    = 12
	postVerifyMinCaretSpan     = 4
	postVerifyMinPatchPx       = 16
	postVerifyTileCols         = 8
	postVerifyTileRows         = 8
	postVerifyTileDelta        = 4
	postVerifyGlobalPxDelta    = 16
	postVerifyGlobalPxFrac     = 0.005
	postVerifyNoChangeDetail   = "no observable UI state change after submitted pointer action"
	postVerifyClickResampleDur = 220 * time.Millisecond
	postVerifyLaunchPollDur    = 180 * time.Millisecond
)

func isDiscretePointerClickKind(kind domain.ActionKind) bool {
	return kind == domain.ActionClick || kind == domain.ActionDoubleClick || kind == domain.ActionRightClick
}

// runClassicPostVerifierEx runs multi-signal post-action verification with:
//   - bounded 2 x 180ms polling for ActionOpenApp / ActionOpenURL (returning LatestSnapshot when updated);
//   - a single 220ms async re-sample ONLY for non-high-risk, non-irreversible discrete pointer clicks
//     (ActionClick / ActionDoubleClick / ActionRightClick) when the initial failure is strictly lack of
//     observable UI change (never scroll, drag, move, self-polluted, or missing screenshot).
func runClassicPostVerifierEx(
	pctx context.Context,
	before, after domain.ObservationSnapshot,
	act domain.Action,
	epochCheck func() bool,
	obsHealthy func() bool,
	captureFn func(context.Context) (domain.ObservationSnapshot, error),
	launchPollWait time.Duration,
	clickResampleWait time.Duration,
) classic.PostVerifyResult {
	expectShot := len(before.EncodedJPEG) > 0
	ok, detail := verifyClassicPostActionWithPolicy(before, after, act, expectShot)
	if ok {
		if act.Kind == domain.ActionOpenApp || act.Kind == domain.ActionOpenURL {
			latest := after
			updated := false
			for attempt := 0; attempt < 2 && !hasObservablePostActionChange(before, latest, act); attempt++ {
				t := time.NewTimer(launchPollWait)
				select {
				case <-pctx.Done():
					t.Stop()
					if updated {
						return classic.PostVerifyResult{OK: ok, Detail: detail, LatestSnapshot: &latest}
					}
					return classic.PostVerifyResult{OK: ok, Detail: detail}
				case <-t.C:
				}
				if epochCheck != nil && !epochCheck() {
					return classic.PostVerifyResult{OK: false, Detail: "execution epoch revoked during post-launch verification"}
				}
				polled, capErr := captureFn(pctx)
				if pctx.Err() != nil {
					return classic.PostVerifyResult{OK: false, SoftUnchanged: false, Detail: "post-action verification canceled"}
				}
				if epochCheck != nil && !epochCheck() {
					return classic.PostVerifyResult{OK: false, SoftUnchanged: false, Detail: "execution epoch revoked during post-action verification"}
				}
				if obsHealthy != nil && !obsHealthy() {
					return classic.PostVerifyResult{OK: false, Detail: "capture self-exclusion degraded during post-launch verification"}
				}
				if capErr != nil {
					continue
				}
				if polled.SelfPolluted {
					return classic.PostVerifyResult{OK: false, Detail: "post-action frame self-polluted"}
				}
				if expectShot && len(polled.EncodedJPEG) == 0 {
					return classic.PostVerifyResult{OK: false, Detail: "post-action screenshot missing"}
				}
				latest = polled
				updated = true
				if hasObservablePostActionChange(before, latest, act) {
					ok2, detail2 := verifyClassicPostActionWithPolicy(before, latest, act, expectShot)
					return classic.PostVerifyResult{OK: ok2, Detail: detail2, LatestSnapshot: &latest}
				}
			}
			if updated {
				return classic.PostVerifyResult{OK: ok, Detail: detail, LatestSnapshot: &latest}
			}
		}
		return classic.PostVerifyResult{OK: true, Detail: detail}
	}

	// Only discrete non-L3, non-irreversible pointer clicks failing purely on lack of visual change
	// may perform the single 220ms async re-sample and soft-unchanged fallback.
	if !isDiscretePointerClickKind(act.Kind) ||
		detail != postVerifyNoChangeDetail ||
		act.Irreversible ||
		act.BaseRisk >= domain.RiskL3HighRisk {
		return classic.PostVerifyResult{OK: false, Detail: detail}
	}
	if obsHealthy != nil && !obsHealthy() {
		return classic.PostVerifyResult{OK: false, Detail: "capture self-exclusion degraded before post-click verification"}
	}
	if epochCheck != nil && !epochCheck() {
		return classic.PostVerifyResult{OK: false, Detail: "execution epoch revoked before post-click verification"}
	}

	t := time.NewTimer(clickResampleWait)
	select {
	case <-pctx.Done():
		t.Stop()
		return classic.PostVerifyResult{OK: false, Detail: "post-click verification canceled"}
	case <-t.C:
	}
	if epochCheck != nil && !epochCheck() {
		return classic.PostVerifyResult{OK: false, Detail: "execution epoch revoked during post-click verification"}
	}
	polled, capErr := captureFn(pctx)
	if pctx.Err() != nil {
		return classic.PostVerifyResult{OK: false, SoftUnchanged: false, Detail: "post-action verification canceled"}
	}
	if epochCheck != nil && !epochCheck() {
		return classic.PostVerifyResult{OK: false, SoftUnchanged: false, Detail: "execution epoch revoked during post-action verification"}
	}
	if obsHealthy != nil && !obsHealthy() {
		return classic.PostVerifyResult{OK: false, Detail: "capture self-exclusion degraded during post-click verification"}
	}
	if capErr != nil {
		return classic.PostVerifyResult{OK: false, Detail: fmt.Sprintf("post-click resample capture failed: %v", capErr)}
	}
	if polled.SelfPolluted {
		return classic.PostVerifyResult{OK: false, Detail: "post-action frame self-polluted"}
	}
	if expectShot && len(polled.EncodedJPEG) == 0 {
		return classic.PostVerifyResult{OK: false, Detail: "post-action screenshot missing"}
	}
	ok2, detail2 := verifyClassicPostActionWithPolicy(before, polled, act, expectShot)
	if ok2 {
		return classic.PostVerifyResult{OK: true, Detail: detail2, LatestSnapshot: &polled}
	}
	if detail2 == postVerifyNoChangeDetail {
		return classic.PostVerifyResult{OK: false, SoftUnchanged: true, Detail: detail2, LatestSnapshot: &polled}
	}
	return classic.PostVerifyResult{OK: false, Detail: detail2}
}

// verifyClassicPostAction evaluates multi-signal post-action progress using len(before.EncodedJPEG) > 0
// to determine whether a post-action screenshot is strictly required.
func verifyClassicPostAction(before, after domain.ObservationSnapshot, act domain.Action) (bool, string) {
	return verifyClassicPostActionWithPolicy(before, after, act, len(before.EncodedJPEG) > 0)
}

// verifyClassicPostActionWithPolicy evaluates multi-signal post-action progress fail-closed:
//   - Rejects self-polluted frames unconditionally.
//   - When expectScreenshots is true, rejects missing after.EncodedJPEG fail-closed.
//   - Requires observable window/revision/digest/local-patch/global-frame change for pointer actions
//     when screenshots are present, while permitting subtle/non-visual preparatory actions so the
//     subsequent planner observation and unchanged-screen circuit breaker enforce progress safely.
func verifyClassicPostActionWithPolicy(before, after domain.ObservationSnapshot, act domain.Action, expectScreenshots bool) (bool, string) {
	if after.SelfPolluted {
		return false, "post-action frame self-polluted"
	}
	if expectScreenshots && len(after.EncodedJPEG) == 0 {
		return false, "post-action screenshot missing"
	}

	ok, reason := classifyObservablePostActionChange(before, after, act)
	if ok {
		return true, reason
	}

	// Scroll actions with screenshots present MUST pass directional 9-line verification and
	// never fall through to generic subtle/non-visual acceptance.
	if act.Kind == domain.ActionScroll && len(before.EncodedJPEG) > 0 && len(after.EncodedJPEG) > 0 {
		if reason != "" {
			return false, reason
		}
		return false, "post-action scroll produced no directional content displacement (boundary or static region)"
	}

	if isSubtleOrNonVisualAction(act.Kind) || (!expectScreenshots && (len(before.EncodedJPEG) == 0 || len(after.EncodedJPEG) == 0)) {
		return true, "submitted action accepted; subsequent planner observation + unchanged-screen circuit breaker enforces progress"
	}
	return false, postVerifyNoChangeDetail
}

func hasObservablePostActionChange(before, after domain.ObservationSnapshot, act domain.Action) bool {
	ok, _ := classifyObservablePostActionChange(before, after, act)
	return ok
}

func classifyObservablePostActionChange(before, after domain.ObservationSnapshot, act domain.Action) (bool, string) {
	// Directional 9-line pixel scroll verification MUST run BEFORE generic window/digest/patch
	// checks so a caret blink, clock tick, or reversed bounce cannot falsely verify a scroll.
	if act.Kind == domain.ActionScroll && len(before.EncodedJPEG) > 0 && len(after.EncodedJPEG) > 0 {
		beforeImg, bErr := jpeg.Decode(bytes.NewReader(before.EncodedJPEG))
		afterImg, aErr := jpeg.Decode(bytes.NewReader(after.EncodedJPEG))
		if bErr != nil || aErr != nil || beforeImg == nil || afterImg == nil ||
			beforeImg.Bounds().Empty() || afterImg.Bounds().Empty() {
			return false, "post-action scroll screenshot decode failed"
		}
		b := beforeImg.Bounds()
		cx := b.Min.X + b.Dx()/2
		cy := b.Min.Y + b.Dy()/2
		if act.TargetPoint.Valid() && !act.CoordinateLess && (act.TargetPoint.X != 0 || act.TargetPoint.Y != 0) {
			if px, py, ok := mapDesktopPointForDisplay(act.TargetPoint, act.DisplayID, before, b); ok {
				cx, cy = px, py
			}
		}
		sx, sy := media.ExpectedContentShiftForScroll(act)
		sv := media.VerifyScrollDirection(beforeImg, afterImg, cx, cy, sx, sy)
		switch sv.Status {
		case media.ScrollVerified:
			return true, "post-action 9-line scroll direction verified"
		case media.ScrollLargeJumpUnmatched:
			if hasGlobalFrameChange(beforeImg, afterImg) {
				return true, "post-action large scroll jump confirmed"
			}
			return false, "post-action scroll produced no directional content displacement (boundary or static region)"
		case media.ScrollReversed:
			return false, "post-action scroll moved opposite to requested direction"
		case media.ScrollNoDirectionalShift:
			return false, "post-action scroll produced no directional content displacement (boundary or static region)"
		case media.ScrollInconclusiveLowContrast:
			return false, "scroll direction inconclusive on low-contrast surface"
		default:
			return false, "scroll direction inconclusive on low-contrast surface"
		}
	}

	windowChanged := after.ActiveWindow.WindowID != before.ActiveWindow.WindowID ||
		after.ActiveWindow.Title != before.ActiveWindow.Title ||
		after.ActiveWindow.Bounds != before.ActiveWindow.Bounds ||
		after.TargetRevision != before.TargetRevision ||
		after.DisplayRevision != before.DisplayRevision
	if windowChanged {
		return true, "post-action observation confirmed window/revision change"
	}

	digestChanged := before.TargetRegionDigest != "" &&
		after.TargetRegionDigest != "" &&
		after.TargetRegionDigest != before.TargetRegionDigest
	if digestChanged {
		return true, "post-action observation confirmed target region digest change"
	}

	if len(before.EncodedJPEG) > 0 && len(after.EncodedJPEG) > 0 {
		beforeImg, bErr := jpeg.Decode(bytes.NewReader(before.EncodedJPEG))
		afterImg, aErr := jpeg.Decode(bytes.NewReader(after.EncodedJPEG))
		if bErr == nil && aErr == nil && beforeImg != nil && afterImg != nil &&
			!beforeImg.Bounds().Empty() && !afterImg.Bounds().Empty() {
			if act.TargetPoint.Valid() && isPointerPostVerifyAction(act.Kind) {
				if px, py, ok := mapDesktopPointForDisplay(act.TargetPoint, act.DisplayID, before, beforeImg.Bounds()); ok {
					if hasLocalPatchChange(beforeImg, afterImg, px, py) {
						return true, "post-action observation confirmed local target visual change"
					}
				}
			}
			if hasGlobalFrameChange(beforeImg, afterImg) {
				return true, "post-action observation confirmed visual frame change"
			}
		}
	}
	return false, ""
}

func isPointerPostVerifyAction(kind domain.ActionKind) bool {
	switch kind {
	case domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick, domain.ActionDrag, domain.ActionScroll:
		return true
	default:
		return false
	}
}

func isSubtleOrNonVisualAction(kind domain.ActionKind) bool {
	switch kind {
	case domain.ActionHotkey, domain.ActionFocusWindow, domain.ActionMove, domain.ActionRelease,
		domain.ActionOpenURL, domain.ActionOpenApp, domain.ActionText, domain.ActionPress:
		return true
	default:
		return false
	}
}

func mapDesktopPointToFramePx(pt domain.Point, obs domain.ObservationSnapshot, imgBounds image.Rectangle) (int, int, bool) {
	return mapDesktopPointForDisplay(pt, "", obs, imgBounds)
}

func mapDesktopPointForDisplay(pt domain.Point, displayID string, obs domain.ObservationSnapshot, imgBounds image.Rectangle) (int, int, bool) {
	if !pt.Valid() || imgBounds.Empty() {
		return 0, 0, false
	}
	physicalSpace := domain.DesktopUsesPhysicalCoords(runtime.GOOS)

	// Full multi-tile, rotation-aware, Retina-scaled mapping via domain.CompositionLayout.
	if len(obs.Layout.Tiles) > 0 && obs.Layout.Validate() == nil {
		targetDisplay := displayID
		if targetDisplay == "" {
			for _, tile := range obs.Layout.Tiles {
				if tile.ContainsDesktopPoint(pt, physicalSpace) {
					targetDisplay = tile.DisplayID
					break
				}
			}
		}
		if targetDisplay != "" {
			if mp, err := obs.Layout.MapDesktopPointToModel(targetDisplay, pt, physicalSpace); err == nil {
				sx := float64(imgBounds.Dx()) / obs.Layout.EncodedSize.Width
				sy := float64(imgBounds.Dy()) / obs.Layout.EncodedSize.Height
				fx := int(math.Round(mp.X * sx))
				fy := int(math.Round(mp.Y * sy))
				return imgBounds.Min.X + fx, imgBounds.Min.Y + fy, true
			}
		}
	}

	// Minimal fixture fallback for incomplete single-tile layouts (e.g. Authorized/EncodedSize unset).
	if len(obs.Layout.Tiles) == 1 {
		tile := obs.Layout.Tiles[0]
		content := tile.ContentTileRect()
		if !content.Valid() {
			content = tile.TileRect
		}
		bounds := tile.LogicalBounds
		if physicalSpace && tile.PhysicalBounds.Valid() {
			bounds = tile.PhysicalBounds
		}
		if !bounds.Valid() {
			bounds = tile.PhysicalBounds
		}
		if content.Valid() && bounds.Valid() {
			lx := (pt.X - bounds.X) / bounds.Width
			ly := (pt.Y - bounds.Y) / bounds.Height
			fx := int(math.Round(content.X + lx*content.Width))
			fy := int(math.Round(content.Y + ly*content.Height))
			return imgBounds.Min.X + fx, imgBounds.Min.Y + fy, true
		}
	}
	return imgBounds.Min.X + int(math.Round(pt.X)), imgBounds.Min.Y + int(math.Round(pt.Y)), true
}

func pixelLumaDiff(a, b image.Image, x, y int) int {
	ar, ag, ab, _ := a.At(x, y).RGBA()
	br, bg, bb, _ := b.At(x, y).RGBA()
	la := int((uint64(ar>>8)*77 + uint64(ag>>8)*150 + uint64(ab>>8)*29) >> 8)
	lb := int((uint64(br>>8)*77 + uint64(bg>>8)*150 + uint64(bb>>8)*29) >> 8)
	if la > lb {
		return la - lb
	}
	return lb - la
}

// hasLocalPatchChange inspects ±64px around (cx, cy), ignoring tiny <=4px single-caret blinks.
func hasLocalPatchChange(before, after image.Image, cx, cy int) bool {
	if before.Bounds().Size() != after.Bounds().Size() {
		return true
	}
	b := before.Bounds()
	x0 := max(b.Min.X, cx-postVerifyPatchRadiusPx)
	y0 := max(b.Min.Y, cy-postVerifyPatchRadiusPx)
	x1 := min(b.Max.X, cx+postVerifyPatchRadiusPx)
	y1 := min(b.Max.Y, cy+postVerifyPatchRadiusPx)
	if x0 >= x1 || y0 >= y1 {
		return false
	}
	changed := 0
	minX, maxX := x1, x0
	minY, maxY := y1, y0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if pixelLumaDiff(before, after, x, y) >= postVerifyLumaThreshold {
				changed++
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}
	if changed <= postVerifyMinPatchPx {
		return false
	}
	// Ignore narrow vertical blinking text carets (<=4px wide).
	width := maxX - minX + 1
	height := maxY - minY + 1
	if width <= postVerifyMinCaretSpan && height <= 32 {
		return false
	}
	return true
}

// hasGlobalFrameChange compares an 8x8 tile luma grid and strided pixel fraction across the interior frame.
func hasGlobalFrameChange(before, after image.Image) bool {
	if before.Bounds().Size() != after.Bounds().Size() {
		return true
	}
	b := before.Bounds()
	mx := int(float64(b.Dx()) * 0.04)
	my := int(float64(b.Dy()) * 0.04)
	inner := image.Rect(b.Min.X+mx, b.Min.Y+my, b.Max.X-mx, b.Max.Y-my)
	if inner.Empty() {
		inner = b
	}
	stepX := max(inner.Dx()/64, 1)
	stepY := max(inner.Dy()/64, 1)

	var tileBefore [postVerifyTileRows * postVerifyTileCols]uint64
	var tileAfter [postVerifyTileRows * postVerifyTileCols]uint64
	var tileCount [postVerifyTileRows * postVerifyTileCols]uint64

	totalPx := 0
	diffPx := 0
	innerW := max(inner.Dx(), 1)
	innerH := max(inner.Dy(), 1)

	for y := inner.Min.Y; y < inner.Max.Y; y += stepY {
		row := min(((y-inner.Min.Y)*postVerifyTileRows)/innerH, postVerifyTileRows-1)
		for x := inner.Min.X; x < inner.Max.X; x += stepX {
			col := min(((x-inner.Min.X)*postVerifyTileCols)/innerW, postVerifyTileCols-1)
			idx := row*postVerifyTileCols + col
			ar, ag, ab, _ := before.At(x, y).RGBA()
			br, bg, bb, _ := after.At(x, y).RGBA()
			la := int((uint64(ar>>8)*77 + uint64(ag>>8)*150 + uint64(ab>>8)*29) >> 8)
			lb := int((uint64(br>>8)*77 + uint64(bg>>8)*150 + uint64(bb>>8)*29) >> 8)
			tileBefore[idx] += uint64(la)
			tileAfter[idx] += uint64(lb)
			tileCount[idx]++
			totalPx++
			delta := la - lb
			if delta < 0 {
				delta = -delta
			}
			if delta >= postVerifyGlobalPxDelta {
				diffPx++
			}
		}
	}
	if totalPx > 0 && float64(diffPx)/float64(totalPx) >= postVerifyGlobalPxFrac {
		return true
	}
	for i := range tileCount {
		if tileCount[i] == 0 {
			continue
		}
		avgA := int(tileBefore[i] / tileCount[i])
		avgB := int(tileAfter[i] / tileCount[i])
		delta := avgA - avgB
		if delta < 0 {
			delta = -delta
		}
		if delta >= postVerifyTileDelta {
			return true
		}
	}
	return false
}
