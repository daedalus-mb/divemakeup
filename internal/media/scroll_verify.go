package media

import (
	"fmt"
	"image"
	"math"
	"slices"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	scrollScanlineCount        = 9
	scrollEdgeMarginFrac       = 0.06
	scrollContrastThreshold    = 105
	scrollMinAnchors           = 12
	scrollMaxAnchorsPerLine    = 32
	scrollMinLineAnchors       = 4
	scrollMaxLagPxCap          = 384
	scrollCoarseStride         = 3
	scrollMinZeroImprove       = 20.0
	scrollMaxMatchErr          = 75.0
	scrollDirectionMargin      = 15.0
	scrollMovingLineZeroErr    = 25.0
	scrollConsensusLagTolPx    = 12
	scrollLargeJumpZeroErrMin  = 100.0
	scrollChangedAnchorErrMin  = 45.0
	scrollLargeJumpChangedFrac = 0.45
	scrollGlobalTopCoarseK     = 6
	scrollPerLineTopCoarseK    = 3
)

// ScrollVerifyStatus classifies the pixel-level directional verification result for a scroll action.
type ScrollVerifyStatus string

const (
	ScrollVerified                ScrollVerifyStatus = "verified"
	ScrollReversed                ScrollVerifyStatus = "reversed"
	ScrollNoDirectionalShift      ScrollVerifyStatus = "no_directional_shift"
	ScrollLargeJumpUnmatched      ScrollVerifyStatus = "large_jump_unmatched"
	ScrollInconclusiveLowContrast ScrollVerifyStatus = "inconclusive_low_contrast"
)

// ScrollVerifyResult reports the dominant measured pixel displacement and directional verdict
// from 9-line parallel scanline correlation.
type ScrollVerifyResult struct {
	Status        ScrollVerifyStatus
	BestLagPx     int
	Axis          string
	AnchorCount   int
	BestError     float64
	ZeroError     float64
	ExpectedError float64
	OppositeError float64
	Confidence    float64
	Detail        string
}

// ExpectedContentShiftForScroll translates a domain.Action scroll delta into the expected
// image-space pixel displacement sign matching Dive Makeup's cross-platform executor convention:
//   - DeltaY < 0 (scroll down) shifts page content UP   (expectedContentShiftY = -1).
//   - DeltaY > 0 (scroll up)   shifts page content DOWN (expectedContentShiftY = +1).
//   - DeltaX > 0 (scroll right) shifts page content LEFT  (expectedContentShiftX = -1).
//   - DeltaX < 0 (scroll left)  shifts page content RIGHT (expectedContentShiftX = +1).
func ExpectedContentShiftForScroll(act domain.Action) (shiftX, shiftY int) {
	return ExpectedContentShiftForScrollDeltas(act.DeltaX, act.DeltaY)
}

// ExpectedContentShiftForScrollDeltas translates raw scroll deltas into expected image-space
// pixel displacement signs (-1, 0, or +1).
func ExpectedContentShiftForScrollDeltas(deltaX, deltaY float64) (shiftX, shiftY int) {
	if deltaY > 0 {
		shiftY = 1
	} else if deltaY < 0 {
		shiftY = -1
	}
	if deltaX > 0 {
		shiftX = -1
	} else if deltaX < 0 {
		shiftX = 1
	}
	return shiftX, shiftY
}

type rgb8 struct {
	r, g, b int
}

func sampleRGB8(img image.Image, x, y int) rgb8 {
	r, g, b, _ := img.At(x, y).RGBA()
	return rgb8{r: int(r >> 8), g: int(g >> 8), b: int(b >> 8)}
}

func rgbL1(a, b rgb8) int {
	dr := a.r - b.r
	if dr < 0 {
		dr = -dr
	}
	dg := a.g - b.g
	if dg < 0 {
		dg = -dg
	}
	db := a.b - b.b
	if db < 0 {
		db = -db
	}
	return dr + dg + db
}

func clampInt(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func scanlinePositions(center, span, minPos, maxExclusive, count int) []int {
	if maxExclusive <= minPos {
		return nil
	}
	avail := maxExclusive - minPos
	if count > avail {
		count = avail
	}
	if count <= 1 {
		return []int{clampInt(center, minPos, maxExclusive-1)}
	}
	if span < count-1 {
		span = count - 1
	}
	if span > avail-1 {
		span = avail - 1
	}
	start := center - span/2
	if start < minPos {
		start = minPos
	}
	if start+span >= maxExclusive {
		start = maxExclusive - 1 - span
	}
	positions := make([]int, 0, count)
	last := minPos - 1
	for i := 0; i < count; i++ {
		p := start + (span*i)/(count-1)
		if p <= last {
			p = last + 1
		}
		if p >= maxExclusive {
			break
		}
		positions = append(positions, p)
		last = p
	}
	return positions
}

type lagCandidate struct {
	lag int
	err float64
}

func pushTopCandidate(cands []lagCandidate, cand lagCandidate, limit int) []lagCandidate {
	if limit <= 0 || math.IsInf(cand.err, 1) {
		return cands
	}
	if len(cands) == limit && cand.err >= cands[len(cands)-1].err {
		return cands
	}
	cands = append(cands, cand)
	for i := len(cands) - 1; i > 0 && cands[i].err < cands[i-1].err; i-- {
		cands[i], cands[i-1] = cands[i-1], cands[i]
	}
	if len(cands) > limit {
		cands = cands[:limit]
	}
	return cands
}

func consensusCluster(votes []int) (count int, medianLag int) {
	if len(votes) == 0 {
		return 0, 0
	}
	sorted := slices.Clone(votes)
	slices.Sort(sorted)
	maxSpan := 2 * scrollConsensusLagTolPx
	bestStart, bestLen := 0, 1
	left := 0
	for right := 0; right < len(sorted); right++ {
		for sorted[right]-sorted[left] > maxSpan {
			left++
		}
		if curLen := right - left + 1; curLen > bestLen {
			bestLen = curLen
			bestStart = left
		}
	}
	return bestLen, sorted[bestStart+bestLen/2]
}

// VerifyScrollDirection verifies that page pixels actually shifted in the expected direction
// using 9 parallel scanlines centered near (cx, cy), clipped away from the outer 6% frame margin
// to exclude scrollbars, sticky headers/footers, and system chrome.
func VerifyScrollDirection(before, after image.Image, cx, cy int, expectedContentShiftX, expectedContentShiftY int) ScrollVerifyResult {
	if before == nil || after == nil {
		return ScrollVerifyResult{
			Status: ScrollInconclusiveLowContrast,
			Detail: "missing before or after image for scroll verification",
		}
	}
	bBefore := before.Bounds()
	bAfter := after.Bounds()
	if bBefore.Empty() || bAfter.Empty() {
		return ScrollVerifyResult{
			Status: ScrollInconclusiveLowContrast,
			Detail: "empty image bounds for scroll verification",
		}
	}
	if bBefore.Size() != bAfter.Size() {
		return ScrollVerifyResult{
			Status: ScrollInconclusiveLowContrast,
			Detail: fmt.Sprintf("frame size changed during scroll (%dx%d -> %dx%d)", bBefore.Dx(), bBefore.Dy(), bAfter.Dx(), bAfter.Dy()),
		}
	}

	absX := expectedContentShiftX
	if absX < 0 {
		absX = -absX
	}
	absY := expectedContentShiftY
	if absY < 0 {
		absY = -absY
	}
	vertical := false
	expectedSign := 0
	axis := ""
	switch {
	case absY > 0 && absY >= absX:
		vertical = true
		axis = "vertical"
		if expectedContentShiftY > 0 {
			expectedSign = 1
		} else {
			expectedSign = -1
		}
	case absX > 0:
		vertical = false
		axis = "horizontal"
		if expectedContentShiftX > 0 {
			expectedSign = 1
		} else {
			expectedSign = -1
		}
	default:
		return ScrollVerifyResult{
			Status: ScrollNoDirectionalShift,
			Detail: "expected scroll direction is zero",
		}
	}

	mx := int(math.Round(float64(bBefore.Dx()) * scrollEdgeMarginFrac))
	my := int(math.Round(float64(bBefore.Dy()) * scrollEdgeMarginFrac))
	inner := image.Rect(bBefore.Min.X+mx, bBefore.Min.Y+my, bBefore.Max.X-mx, bBefore.Max.Y-my)
	if inner.Dx() < 16 || inner.Dy() < 16 {
		inner = bBefore
	}

	// Support images with non-zero Bounds().Min offsets cleanly by translating after lookups.
	dxOff := bAfter.Min.X - bBefore.Min.X
	dyOff := bAfter.Min.Y - bBefore.Min.Y

	var lineCoords []int
	var lineLen int
	var axisOrigin int
	if vertical {
		if cx == 0 && cy == 0 {
			cx = inner.Min.X + inner.Dx()/2
		}
		cx = clampInt(cx, inner.Min.X, inner.Max.X-1)
		span := int(float64(inner.Dx()) * 0.60)
		if span < 72 {
			span = min(72, max(inner.Dx()-1, 0))
		}
		lineCoords = scanlinePositions(cx, span, inner.Min.X, inner.Max.X, scrollScanlineCount)
		lineLen = inner.Dy()
		axisOrigin = inner.Min.Y
	} else {
		if cx == 0 && cy == 0 {
			cy = inner.Min.Y + inner.Dy()/2
		}
		cy = clampInt(cy, inner.Min.Y, inner.Max.Y-1)
		span := int(float64(inner.Dy()) * 0.60)
		if span < 72 {
			span = min(72, max(inner.Dy()-1, 0))
		}
		lineCoords = scanlinePositions(cy, span, inner.Min.Y, inner.Max.Y, scrollScanlineCount)
		lineLen = inner.Dx()
		axisOrigin = inner.Min.X
	}

	if len(lineCoords) == 0 || lineLen < 4 {
		return ScrollVerifyResult{
			Status: ScrollInconclusiveLowContrast,
			Axis:   axis,
			Detail: "insufficient interior scanline length for scroll verification",
		}
	}

	nLines := len(lineCoords)
	beforeLines := make([][]rgb8, nLines)
	afterLines := make([][]rgb8, nLines)
	lineAnchors := make([][]int, nLines)
	totalAnchors := 0
	sampledTotal := 0

	for li, coord := range lineCoords {
		bl := make([]rgb8, lineLen)
		al := make([]rgb8, lineLen)
		if vertical {
			for i := 0; i < lineLen; i++ {
				y := axisOrigin + i
				bl[i] = sampleRGB8(before, coord, y)
				al[i] = sampleRGB8(after, coord+dxOff, y+dyOff)
			}
		} else {
			for i := 0; i < lineLen; i++ {
				x := axisOrigin + i
				bl[i] = sampleRGB8(before, x, coord)
				al[i] = sampleRGB8(after, x+dxOff, coord+dyOff)
			}
		}
		beforeLines[li] = bl
		afterLines[li] = al
		// Reserve 1-pixel neighborhood margin for 3-tap stencil correlation.
		var rawPos []int
		for i := 1; i < lineLen-1; i++ {
			if rgbL1(bl[i], bl[i-1]) > scrollContrastThreshold {
				rawPos = append(rawPos, i)
			}
		}
		totalAnchors += len(rawPos)
		// Cap anchors independently per scanline so a busy static sidebar can never starve
		// a narrow scrollable panel of anchor coverage.
		if len(rawPos) > scrollMaxAnchorsPerLine {
			capped := make([]int, 0, scrollMaxAnchorsPerLine)
			for i := 0; i < scrollMaxAnchorsPerLine; i++ {
				idx := (i * len(rawPos)) / scrollMaxAnchorsPerLine
				capped = append(capped, rawPos[idx])
			}
			lineAnchors[li] = capped
		} else {
			lineAnchors[li] = rawPos
		}
		sampledTotal += len(lineAnchors[li])
	}

	if totalAnchors < scrollMinAnchors {
		return ScrollVerifyResult{
			Status:      ScrollInconclusiveLowContrast,
			Axis:        axis,
			AnchorCount: totalAnchors,
			Detail:      fmt.Sprintf("only %d high-contrast anchor points found across %d scanlines (need >= %d)", totalAnchors, nLines, scrollMinAnchors),
		}
	}

	maxLag := min(scrollMaxLagPxCap, (lineLen*3)/4, lineLen-3)
	if maxLag < 1 {
		return ScrollVerifyResult{
			Status:      ScrollInconclusiveLowContrast,
			Axis:        axis,
			AnchorCount: totalAnchors,
			Detail:      "insufficient interior scanline span for lag measurement",
		}
	}

	minGlobalOverlap := max(8, min(sampledTotal/2, scrollMinAnchors))
	lineMinOverlap := make([]int, nLines)
	for li := range lineAnchors {
		n := len(lineAnchors[li])
		if n >= scrollMinLineAnchors {
			lineMinOverlap[li] = max(scrollMinLineAnchors, min(n/3, 8))
		}
	}

	// Exact lag-0 baseline across all scanlines and per scanline.
	lineZeroErr := make([]float64, nLines)
	lineZeroValid := make([]bool, nLines)
	lineChangedFrac := make([]float64, nLines)
	var globalZeroSum float64
	globalZeroCnt := 0
	globalChangedCnt := 0
	maxLineZeroErr := 0.0
	movingLines := 0
	highDiffLines := 0

	for li := 0; li < nLines; li++ {
		bl := beforeLines[li]
		al := afterLines[li]
		var sum float64
		cnt := 0
		changed := 0
		for _, pos := range lineAnchors[li] {
			e := float64(rgbL1(bl[pos-1], al[pos-1])+rgbL1(bl[pos], al[pos])+rgbL1(bl[pos+1], al[pos+1])) / 3.0
			sum += e
			cnt++
			if e >= scrollChangedAnchorErrMin {
				changed++
			}
		}
		globalZeroSum += sum
		globalZeroCnt += cnt
		globalChangedCnt += changed
		if cnt > 0 && cnt >= lineMinOverlap[li] && len(lineAnchors[li]) >= scrollMinLineAnchors {
			z := sum / float64(cnt)
			lineZeroErr[li] = z
			lineZeroValid[li] = true
			lineChangedFrac[li] = float64(changed) / float64(cnt)
			if z > maxLineZeroErr {
				maxLineZeroErr = z
			}
			if z >= scrollMovingLineZeroErr {
				movingLines++
			}
			if z >= scrollLargeJumpZeroErrMin && lineChangedFrac[li] >= scrollLargeJumpChangedFrac {
				highDiffLines++
			}
		}
	}

	if globalZeroCnt < minGlobalOverlap {
		return ScrollVerifyResult{
			Status:      ScrollInconclusiveLowContrast,
			Axis:        axis,
			AnchorCount: totalAnchors,
			Detail:      "insufficient interior anchor overlap at zero lag",
		}
	}
	zeroErr := globalZeroSum / float64(globalZeroCnt)
	globalChangedFrac := float64(globalChangedCnt) / float64(globalZeroCnt)

	// Fast exact exit when every scanline still closely matches at zero lag.
	if zeroErr < scrollMinZeroImprove && maxLineZeroErr < scrollMovingLineZeroErr {
		return ScrollVerifyResult{
			Status:      ScrollNoDirectionalShift,
			Axis:        axis,
			AnchorCount: totalAnchors,
			BestLagPx:   0,
			BestError:   zeroErr,
			ZeroError:   zeroErr,
			Detail:      fmt.Sprintf("no directional %s displacement (zeroErr=%.1f maxLineZero=%.1f)", axis, zeroErr, maxLineZeroErr),
		}
	}

	// Stage 1: coarse stride-3 search across [-maxLag, +maxLag] using +-1px tolerance so
	// even 1px sharp text hairlines cannot slip between coarse grid points.
	var globalExpCoarse, globalOppCoarse []lagCandidate
	lineExpCoarse := make([][]lagCandidate, nLines)
	lineOppCoarse := make([][]lagCandidate, nLines)

	for lag := -maxLag; lag <= maxLag; lag += scrollCoarseStride {
		if lag == 0 {
			continue
		}
		var gSum float64
		gCnt := 0
		isExp := lag*expectedSign > 0
		for li := 0; li < nLines; li++ {
			anchors := lineAnchors[li]
			if len(anchors) == 0 {
				continue
			}
			bl := beforeLines[li]
			al := afterLines[li]
			var lSum float64
			lCnt := 0
			for _, pos := range anchors {
				p := pos + lag
				if p < 0 || p >= lineLen {
					continue
				}
				bestTap := rgbL1(bl[pos], al[p])
				if p > 0 {
					if d := rgbL1(bl[pos], al[p-1]); d < bestTap {
						bestTap = d
					}
				}
				if p+1 < lineLen {
					if d := rgbL1(bl[pos], al[p+1]); d < bestTap {
						bestTap = d
					}
				}
				lSum += float64(bestTap)
				lCnt++
			}
			gSum += lSum
			gCnt += lCnt
			if lineZeroValid[li] && lineZeroErr[li] >= scrollMovingLineZeroErr && lCnt >= lineMinOverlap[li] {
				cand := lagCandidate{lag: lag, err: lSum / float64(lCnt)}
				if isExp {
					lineExpCoarse[li] = pushTopCandidate(lineExpCoarse[li], cand, scrollPerLineTopCoarseK)
				} else {
					lineOppCoarse[li] = pushTopCandidate(lineOppCoarse[li], cand, scrollPerLineTopCoarseK)
				}
			}
		}
		if gCnt >= minGlobalOverlap {
			cand := lagCandidate{lag: lag, err: gSum / float64(gCnt)}
			if isExp {
				globalExpCoarse = pushTopCandidate(globalExpCoarse, cand, scrollGlobalTopCoarseK)
			} else {
				globalOppCoarse = pushTopCandidate(globalOppCoarse, cand, scrollGlobalTopCoarseK)
			}
		}
	}

	// Stage 2: exact 1px 3-tap stencil refinement around top coarse candidates and boundaries.
	mark := make([]bool, 2*maxLag+1)
	markRange := func(lo, hi int) {
		if lo < -maxLag {
			lo = -maxLag
		}
		if hi > maxLag {
			hi = maxLag
		}
		for l := lo; l <= hi; l++ {
			if l != 0 {
				mark[l+maxLag] = true
			}
		}
	}
	markRange(-2, 2)
	markRange(-maxLag, -maxLag+1)
	markRange(maxLag-1, maxLag)
	for _, c := range globalExpCoarse {
		markRange(c.lag-2, c.lag+2)
	}
	for _, c := range globalOppCoarse {
		markRange(c.lag-2, c.lag+2)
	}
	for li := 0; li < nLines; li++ {
		for _, c := range lineExpCoarse[li] {
			markRange(c.lag-2, c.lag+2)
		}
		for _, c := range lineOppCoarse[li] {
			markRange(c.lag-2, c.lag+2)
		}
	}

	bestLag := 0
	bestErr := math.Inf(1)
	bestExpLag := 0
	bestExpErr := math.Inf(1)
	bestOppErr := math.Inf(1)

	lBestLag := make([]int, nLines)
	lBestErr := make([]float64, nLines)
	lBestExpErr := make([]float64, nLines)
	lBestOppErr := make([]float64, nLines)
	for li := 0; li < nLines; li++ {
		lBestErr[li] = math.Inf(1)
		lBestExpErr[li] = math.Inf(1)
		lBestOppErr[li] = math.Inf(1)
	}

	for idx, shouldEval := range mark {
		if !shouldEval {
			continue
		}
		lag := idx - maxLag
		isExp := lag*expectedSign > 0
		var gSum float64
		gCnt := 0
		for li := 0; li < nLines; li++ {
			anchors := lineAnchors[li]
			if len(anchors) == 0 {
				continue
			}
			bl := beforeLines[li]
			al := afterLines[li]
			var lSum float64
			lCnt := 0
			for _, pos := range anchors {
				pAfter := pos + lag
				if pAfter < 1 || pAfter >= lineLen-1 {
					continue
				}
				errSum := rgbL1(bl[pos-1], al[pAfter-1]) +
					rgbL1(bl[pos], al[pAfter]) +
					rgbL1(bl[pos+1], al[pAfter+1])
				lSum += float64(errSum) / 3.0
				lCnt++
			}
			gSum += lSum
			gCnt += lCnt
			if lineZeroValid[li] && lineZeroErr[li] >= scrollMovingLineZeroErr && lCnt >= lineMinOverlap[li] {
				score := lSum / float64(lCnt)
				if score < lBestErr[li] {
					lBestErr[li] = score
					lBestLag[li] = lag
				}
				if isExp {
					if score < lBestExpErr[li] {
						lBestExpErr[li] = score
					}
				} else {
					if score < lBestOppErr[li] {
						lBestOppErr[li] = score
					}
				}
			}
		}
		if gCnt >= minGlobalOverlap {
			score := gSum / float64(gCnt)
			if score < bestErr {
				bestErr = score
				bestLag = lag
			}
			if isExp {
				if score < bestExpErr {
					bestExpErr = score
					bestExpLag = lag
				}
			} else {
				if score < bestOppErr {
					bestOppErr = score
				}
			}
		}
	}

	res := ScrollVerifyResult{
		Axis:          axis,
		AnchorCount:   totalAnchors,
		ZeroError:     zeroErr,
		ExpectedError: bestExpErr,
		OppositeError: bestOppErr,
	}

	// 1. Check global directional correlation first.
	if !math.IsInf(bestErr, 1) && bestErr <= scrollMaxMatchErr && zeroErr-bestErr >= scrollMinZeroImprove {
		res.BestLagPx = bestLag
		res.BestError = bestErr
		if zeroErr > 0 {
			conf := (zeroErr - bestErr) / zeroErr
			if conf < 0 {
				conf = 0
			} else if conf > 1 {
				conf = 1
			}
			res.Confidence = conf
		}
		// Reject ambiguous periodic patterns where expected and opposite lags score nearly identically.
		if !math.IsInf(bestExpErr, 1) && !math.IsInf(bestOppErr, 1) {
			if math.Abs(bestExpErr-bestOppErr) < scrollDirectionMargin {
				res.Status = ScrollNoDirectionalShift
				res.BestLagPx = 0
				res.Detail = fmt.Sprintf("ambiguous %s scroll correlation (exp=%.1f opp=%.1f)", axis, bestExpErr, bestOppErr)
				return res
			}
		}
		if bestLag*expectedSign > 0 {
			res.Status = ScrollVerified
			res.Detail = fmt.Sprintf("verified %s scroll displacement lag=%+dpx (zeroErr=%.1f bestErr=%.1f)", axis, bestLag, zeroErr, bestErr)
			return res
		}
		res.Status = ScrollReversed
		res.Detail = fmt.Sprintf("reversed %s scroll displacement lag=%+dpx (expected sign %+d, bestExpLag=%+dpx zeroErr=%.1f bestErr=%.1f)",
			axis, bestLag, expectedSign, bestExpLag, zeroErr, bestErr)
		return res
	}

	// 2. Narrow-panel fallback: aggregate across active moving scanlines so static sidebars/margins
	// cannot drown out a genuine scrollable panel (>= 2 moving scanlines in lag consensus).
	var expVotes, oppVotes []int
	var expErrSum, expZeroSum, oppErrSum, oppZeroSum float64
	ambigLines := 0
	for li := 0; li < nLines; li++ {
		if !lineZeroValid[li] || lineZeroErr[li] < scrollMovingLineZeroErr {
			continue
		}
		if math.IsInf(lBestErr[li], 1) || lBestErr[li] > scrollMaxMatchErr || lineZeroErr[li]-lBestErr[li] < scrollMinZeroImprove {
			continue
		}
		if !math.IsInf(lBestExpErr[li], 1) && !math.IsInf(lBestOppErr[li], 1) &&
			math.Abs(lBestExpErr[li]-lBestOppErr[li]) < scrollDirectionMargin {
			ambigLines++
			continue
		}
		if lBestLag[li]*expectedSign > 0 {
			expVotes = append(expVotes, lBestLag[li])
			expErrSum += lBestErr[li]
			expZeroSum += lineZeroErr[li]
		} else {
			oppVotes = append(oppVotes, lBestLag[li])
			oppErrSum += lBestErr[li]
			oppZeroSum += lineZeroErr[li]
		}
	}

	expCount, expMedian := consensusCluster(expVotes)
	oppCount, oppMedian := consensusCluster(oppVotes)

	if expCount >= 2 && len(oppVotes) == 0 {
		avgErr := expErrSum / float64(len(expVotes))
		avgZero := expZeroSum / float64(len(expVotes))
		res.Status = ScrollVerified
		res.BestLagPx = expMedian
		res.BestError = avgErr
		res.ZeroError = avgZero
		if avgZero > 0 {
			res.Confidence = math.Max(0, math.Min(1, (avgZero-avgErr)/avgZero))
		}
		res.Detail = fmt.Sprintf("verified narrow-panel %s scroll across %d/%d active scanlines lag=%+dpx (zeroErr=%.1f bestErr=%.1f)",
			axis, expCount, movingLines, expMedian, avgZero, avgErr)
		return res
	}
	if oppCount >= 2 && len(expVotes) == 0 {
		avgErr := oppErrSum / float64(len(oppVotes))
		avgZero := oppZeroSum / float64(len(oppVotes))
		res.Status = ScrollReversed
		res.BestLagPx = oppMedian
		res.BestError = avgErr
		res.ZeroError = avgZero
		if avgZero > 0 {
			res.Confidence = math.Max(0, math.Min(1, (avgZero-avgErr)/avgZero))
		}
		res.Detail = fmt.Sprintf("reversed narrow-panel %s scroll across %d/%d active scanlines lag=%+dpx (zeroErr=%.1f bestErr=%.1f)",
			axis, oppCount, movingLines, oppMedian, avgZero, avgErr)
		return res
	}
	if (expCount >= 2 && oppCount >= 2) || ambigLines > 0 {
		res.Status = ScrollNoDirectionalShift
		res.BestLagPx = 0
		res.BestError = zeroErr
		res.Detail = fmt.Sprintf("ambiguous or conflicting %s scanlines (exp=%d opp=%d ambig=%d)", axis, len(expVotes), len(oppVotes), ambigLines)
		return res
	}

	// 3. Distinguish genuine full-page jumps exceeding maxLag from static / boundary zero-shifts.
	largeJumpGlobal := zeroErr >= scrollLargeJumpZeroErrMin && globalChangedFrac >= scrollLargeJumpChangedFrac && highDiffLines >= 2
	largeJumpNarrow := highDiffLines >= 2 && movingLines > 0 && highDiffLines*2 >= movingLines
	if len(expVotes) == 0 && len(oppVotes) == 0 && ambigLines == 0 && (largeJumpGlobal || largeJumpNarrow) {
		res.Status = ScrollLargeJumpUnmatched
		res.BestLagPx = 0
		res.BestError = zeroErr
		res.Detail = fmt.Sprintf("large %s scroll jump exceeded measurable lag=%dpx (zeroErr=%.1f changed=%.0f%% highDiffLines=%d/%d)",
			axis, maxLag, zeroErr, globalChangedFrac*100, highDiffLines, movingLines)
		return res
	}

	res.Status = ScrollNoDirectionalShift
	res.BestLagPx = 0
	res.BestError = zeroErr
	res.Detail = fmt.Sprintf("no directional %s displacement (zeroErr=%.1f bestNonZeroErr=%.1f)", axis, zeroErr, bestErr)
	return res
}
