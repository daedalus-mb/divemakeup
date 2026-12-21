package executor

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/web-casa/divemakeup/internal/broker"
	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	mouseHeldPollInterval = 25 * time.Millisecond
	mouseHeldMaxWait      = 1500 * time.Millisecond
)

var (
	// ErrExecutorUnsupported indicates native OS input injection is unavailable on this OS.
	ErrExecutorUnsupported = errors.New("executor: native OS input executor unsupported on this platform")

	// ErrInputBlockedUIPI indicates the OS rejected synthetic input (e.g. elevated UIPI target or Accessibility denied).
	ErrInputBlockedUIPI = errors.New("executor: OS rejected synthetic input (UIPI elevation or permission denied)")

	// ErrReleaseOnly indicates a supervisor release-only executor was asked to perform general Execute.
	ErrReleaseOnly = errors.New("executor: release-only recovery executor forbids Execute")

	// ErrUserMouseHeld indicates a physical mouse button stayed held past the deferral deadline.
	ErrUserMouseHeld = errors.New("executor: user mouse button is actively held; deferring pointer action")
)

// Options configures the broker-exclusive OS input executor.
type Options struct {
	// SourceTag is the per-process CSPRNG correlation tag shared strictly with takeover.Watcher.
	SourceTag uint64
	// OnAutomationState toggles takeover.Watcher.SetAutomationActive around OS event submission.
	OnAutomationState func(active bool)
	// IsUserMouseButtonHeld optionally reports whether a physical mouse button is currently held
	// so pointer injection politely waits for release before borrowing the cursor.
	IsUserMouseButtonHeld func() bool
	// StepIntervalOverride allows deterministic tests to customize movement step intervals.
	StepIntervalOverride time.Duration
}

// New constructs the host-platform OS input executor (strictly owned by cmd/dive-broker).
func New(opts Options) broker.Executor {
	return newNativeExecutor(opts)
}

// NewReleaseOnly returns a restricted executor for cmd/dive-supervisor crash recovery that
// ONLY allows ReleaseKey and ReleaseButton, failing closed on any Execute call.
func NewReleaseOnly(sourceTag uint64) broker.Executor {
	return &releaseOnlyExecutor{inner: newNativeExecutor(Options{SourceTag: sourceTag})}
}

type releaseOnlyExecutor struct {
	inner broker.Executor
}

func (r *releaseOnlyExecutor) Execute(_ context.Context, _ domain.Action) (domain.Outcome, error) {
	return domain.OutcomeRejected, ErrReleaseOnly
}

func (r *releaseOnlyExecutor) ReleaseKey(key string) error {
	return r.inner.ReleaseKey(key)
}

func (r *releaseOnlyExecutor) ReleaseButton(button string) error {
	return r.inner.ReleaseButton(button)
}

// InterpolatePath generates a smooth, logarithmic-paced pointer path from `from` to `to`
// (deliberate / balanced / fast) so pointer movement is natural and cancellable mid-flight.
func InterpolatePath(from, to domain.Point, preset domain.SpeedPreset) ([]domain.Point, time.Duration) {
	dx := to.X - from.X
	dy := to.Y - from.Y
	dist := math.Hypot(dx, dy)
	if !isFinite(dist) || dist < 1.0 {
		return []domain.Point{to}, 0
	}

	// Logarithmic duration scaling: base + scale * ln(1 + dist).
	var totalMS float64
	var minSteps, maxSteps int
	switch preset {
	case domain.SpeedDeliberate:
		totalMS = 65 + 42*math.Log1p(dist)
		minSteps, maxSteps = 8, 28
	case domain.SpeedFast:
		totalMS = 18 + 14*math.Log1p(dist)
		minSteps, maxSteps = 3, 12
	default: // SpeedBalanced
		totalMS = 35 + 26*math.Log1p(dist)
		minSteps, maxSteps = 5, 20
	}

	steps := int(math.Round(totalMS / 12.0))
	if steps < minSteps {
		steps = minSteps
	}
	if steps > maxSteps {
		steps = maxSteps
	}

	pts := make([]domain.Point, 0, steps)
	for i := 1; i <= steps; i++ {
		t := float64(i) / float64(steps)
		// Smoothstep ease-in-out curve for natural pointer deceleration on target.
		eased := t * t * (3 - 2*t)
		pts = append(pts, domain.Point{
			X: from.X + dx*eased,
			Y: from.Y + dy*eased,
		})
	}
	pts[len(pts)-1] = to
	stepDelay := time.Duration(totalMS/float64(steps)) * time.Millisecond
	if stepDelay < time.Millisecond {
		stepDelay = time.Millisecond
	}
	return pts, stepDelay
}

// PeriodSubstitutionSegments splits text on consecutive spaces ("  ") so macOS double-space
// auto-period substitution is cleanly broken via explicit boundary pauses WITHOUT mutating
// global persistent user preferences (safe across process crashes — ADR-0003).
func PeriodSubstitutionSegments(text string) []string {
	if text == "" {
		return nil
	}
	var segs []string
	var cur strings.Builder
	prevSpace := false
	for _, r := range text {
		if r == ' ' && prevSpace {
			if cur.Len() > 0 {
				segs = append(segs, cur.String())
				cur.Reset()
			}
			cur.WriteRune(r)
			prevSpace = true
			continue
		}
		cur.WriteRune(r)
		prevSpace = (r == ' ')
	}
	if cur.Len() > 0 {
		segs = append(segs, cur.String())
	}
	return segs
}

// NormalizeVirtualDesktopCoords maps physical virtual-desktop pixel coordinates (supporting
// multi-monitor negative X/Y origins) into Windows SendInput absolute [0..65535] coordinates.
func NormalizeVirtualDesktopCoords(pt domain.Point, vx, vy, vw, vh int) (int32, int32, error) {
	if !isFinite(pt.X) || !isFinite(pt.Y) {
		return 0, 0, errors.New("executor: non-finite target coordinates")
	}
	if vw <= 1 || vh <= 1 {
		return 0, 0, errors.New("executor: invalid virtual desktop bounds")
	}
	nx := math.Round(((pt.X - float64(vx)) * 65535.0) / float64(vw-1))
	ny := math.Round(((pt.Y - float64(vy)) * 65535.0) / float64(vh-1))
	if nx < 0 {
		nx = 0
	} else if nx > 65535 {
		nx = 65535
	}
	if ny < 0 {
		ny = 0
	} else if ny > 65535 {
		ny = 65535
	}
	return int32(nx), int32(ny), nil
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func waitForUserMouseRelease(ctx context.Context, isHeld func() bool) error {
	return waitForUserMouseReleaseWithTimeout(ctx, isHeld, mouseHeldMaxWait)
}

func waitForUserMouseReleaseWithTimeout(ctx context.Context, isHeld func() bool, maxWait time.Duration) error {
	if isHeld == nil || !isHeld() {
		return ctx.Err()
	}
	deadline := time.Now().Add(maxWait)
	for isHeld() {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !time.Now().Before(deadline) {
			return ErrUserMouseHeld
		}
		if err := sleepContext(ctx, mouseHeldPollInterval); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// chunkUTF16PreserveSurrogates encodes text into UTF-16 slices of at most maxUnits code units
// without ever splitting a surrogate pair across adjacent chunks.
func chunkUTF16PreserveSurrogates(text string, maxUnits int) [][]uint16 {
	if text == "" || maxUnits < 2 {
		return nil
	}
	var chunks [][]uint16
	var cur []uint16
	for _, r := range text {
		rLen := utf16.RuneLen(r)
		if rLen <= 0 {
			r = unicode.ReplacementChar
			rLen = 1
		}
		if len(cur)+rLen > maxUnits && len(cur) > 0 {
			chunks = append(chunks, cur)
			cur = nil
		}
		if rLen == 2 {
			r1, r2 := utf16.EncodeRune(r)
			cur = append(cur, uint16(r1), uint16(r2))
		} else {
			cur = append(cur, uint16(r))
		}
	}
	if len(cur) > 0 {
		chunks = append(chunks, cur)
	}
	return chunks
}

func actionMovesPointer(act domain.Action) bool {
	switch act.Kind {
	case domain.ActionMove, domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick, domain.ActionDrag:
		return true
	case domain.ActionScroll:
		return act.TargetPoint.X != 0 || act.TargetPoint.Y != 0
	default:
		return false
	}
}

func shouldUseClipboardFastPaste(text string) bool {
	if text == "" || strings.ContainsRune(text, 0) {
		return false
	}
	if strings.Contains(text, "://") {
		return true
	}
	if utf8.RuneCountInString(text) > 10 {
		return true
	}
	for _, r := range text {
		if r > 127 {
			return true
		}
	}
	return false
}

// shouldUseClipboardFastPasteForChunkedTyping limits clipboard fast-paste to URLs and short
// strings (<= 16 runes) so multi-chunk typing always flows through the 16-UTF-16-unit
// interruptible loop where physical-key takeover (ctx.Err()) is checked before every chunk.
func shouldUseClipboardFastPasteForChunkedTyping(text string) bool {
	if text == "" || strings.ContainsRune(text, 0) {
		return false
	}
	if strings.Contains(text, "://") {
		return true
	}
	if utf8.RuneCountInString(text) > 16 {
		return false
	}
	return shouldUseClipboardFastPaste(text)
}

// countCompleteUTF16Runes conservatively counts complete Unicode runes represented in units.
// An unpaired trailing high surrogate is not counted as a completed rune.
func countCompleteUTF16Runes(units []uint16) int {
	count := 0
	for i := 0; i < len(units); i++ {
		if utf16.IsSurrogate(rune(units[i])) {
			if i+1 < len(units) && utf16.DecodeRune(rune(units[i]), rune(units[i+1])) != unicode.ReplacementChar {
				count++
				i++
				continue
			}
			continue
		}
		count++
	}
	return count
}

// typeUTF16Chunks sends text in surrogate-safe 16 UTF-16 code-unit chunks, checking ctx.Err()
// before every single chunk (and before inter-segment pauses when usePeriodSegments is true).
// When interrupted or partially delivered, it returns a conservative dispatchedRunes count and
// unconfirmed=true.
func typeUTF16Chunks(
	ctx context.Context,
	text string,
	usePeriodSegments bool,
	sendChunk func(chunk []uint16) (unitsAttempted int, err error),
	sleepSeg func(context.Context, time.Duration) error,
) (dispatchedRunes int, unconfirmed bool, err error) {
	if text == "" {
		return 0, false, nil
	}
	var segs []string
	if usePeriodSegments {
		segs = PeriodSubstitutionSegments(text)
	} else {
		segs = []string{text}
	}
	for idx, seg := range segs {
		if err := ctx.Err(); err != nil {
			return dispatchedRunes, true, err
		}
		for _, chunk := range chunkUTF16PreserveSurrogates(seg, 16) {
			if err := ctx.Err(); err != nil {
				return dispatchedRunes, true, err
			}
			attemptedUnits, sErr := sendChunk(chunk)
			if sErr != nil {
				if attemptedUnits > 0 {
					if attemptedUnits > len(chunk) {
						attemptedUnits = len(chunk)
					}
					dispatchedRunes += countCompleteUTF16Runes(chunk[:attemptedUnits])
				}
				return dispatchedRunes, true, sErr
			}
			dispatchedRunes += countCompleteUTF16Runes(chunk)
		}
		if usePeriodSegments && idx < len(segs)-1 {
			if sleepSeg == nil {
				sleepSeg = sleepContext
			}
			if err := sleepSeg(ctx, 120*time.Millisecond); err != nil {
				return dispatchedRunes, true, err
			}
		}
	}
	return dispatchedRunes, false, nil
}

func isDiscretePressableAXRole(role string) bool {
	switch strings.TrimSpace(role) {
	case "AXButton", "AXLink", "AXMenuItem", "AXCheckBox", "AXRadioButton", "AXPopUpButton", "AXTab":
		return true
	default:
		return false
	}
}

func isEditableOrContainerStopAXRole(role string) bool {
	switch strings.TrimSpace(role) {
	case "AXTextField", "AXTextArea", "AXSecureTextField", "AXComboBox", "AXWindow", "AXWebArea":
		return true
	default:
		return false
	}
}

func axRectContainsWithMargin(r domain.Rect, x, y, margin float64) bool {
	if !r.Valid() || !isFinite(x) || !isFinite(y) || !isFinite(margin) || margin < 0 {
		return false
	}
	return x >= r.X-margin && x <= r.X+r.Width+margin &&
		y >= r.Y-margin && y <= r.Y+r.Height+margin
}

func isPlainTextPasteboardType(ut string) bool {
	switch strings.TrimSpace(ut) {
	case "public.utf8-plain-text", "NSStringPboardType":
		return true
	default:
		return false
	}
}

const (
	kAXErrorCannotComplete       int32 = -25204
	kAXErrorAttributeUnsupported int32 = -25205
	kAXErrorActionUnsupported    int32 = -25206
	kAXErrorAPIDisabled          int32 = -25211
	kAXErrorNoValue              int32 = -25212
)

func isFallbackSafeAXPressError(code int32) bool {
	switch code {
	case kAXErrorActionUnsupported, kAXErrorAttributeUnsupported,
		kAXErrorAPIDisabled, kAXErrorNoValue, kAXErrorCannotComplete:
		return true
	default:
		return false
	}
}

func isAllowedWinPlainTextClipboardFormat(fmtID uint32) bool {
	switch fmtID {
	case 1, 7, 13, 16: // CF_TEXT, CF_OEMTEXT, CF_UNICODETEXT, CF_LOCALE
		return true
	default:
		return false
	}
}

// normalizeDarwinScrollAxis normalizes planner/MCP scroll deltas into coherent macOS CoreGraphics
// line units (kCGScrollWheelEventDeltaAxis*) and continuous pixel units (kCGScrollWheelEventPointDelta*).
// Small magnitudes (|delta| <= 24) are treated as wheel notches/lines (~36pt per notch), while larger
// magnitudes (|delta| > 24) are treated as pixel deltas (clamped to ±960pt) so pixel-scale deltas never
// get misinterpreted as hundreds of lines.
func normalizeDarwinScrollAxis(delta float64) (lineDelta int64, pointDelta int64) {
	if math.IsNaN(delta) || math.IsInf(delta, 0) || delta == 0 {
		return 0, 0
	}
	const (
		pxPerWheelLine = 36.0
		maxPointDelta  = 960
	)
	if math.Abs(delta) <= 24.0 {
		lineDelta = int64(math.Round(delta))
		if lineDelta == 0 {
			if delta > 0 {
				lineDelta = 1
			} else {
				lineDelta = -1
			}
		}
		pointDelta = int64(math.Round(delta * pxPerWheelLine))
		if pointDelta == 0 {
			pointDelta = lineDelta
		}
		return lineDelta, pointDelta
	}
	pointDelta = int64(math.Round(delta))
	if pointDelta > maxPointDelta {
		pointDelta = maxPointDelta
	} else if pointDelta < -maxPointDelta {
		pointDelta = -maxPointDelta
	}
	lineDelta = int64(math.Round(float64(pointDelta) / pxPerWheelLine))
	if lineDelta == 0 {
		if pointDelta > 0 {
			lineDelta = 1
		} else {
			lineDelta = -1
		}
	}
	return lineDelta, pointDelta
}
