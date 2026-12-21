package privacy

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
)

const (
	maxSingleFramePixels uint64 = 64_000_000  // ~256 MiB RGBA ceiling per display
	maxTotalFramePixels  uint64 = 100_000_000 // ~400 MiB total across composed displays
)

var (
	// ErrCaptureBlockedSensitive indicates the active target or an occluding modal is a password
	// manager, secure input field, or sensitive system dialog and outbound pixels MUST NOT be emitted.
	ErrCaptureBlockedSensitive = errors.New("privacy: outbound capture paused due to sensitive or secure-input window")

	// ErrShareDisabled indicates outbound screen sharing is disabled (zero-value ShareMode fail-closed).
	ErrShareDisabled = errors.New("privacy: screen sharing disabled (fail-closed)")

	// ErrNoAuthorizedDisplay indicates no display matched the active-display default or explicit opt-in list.
	ErrNoAuthorizedDisplay = errors.New("privacy: no authorized display available for capture")

	// ErrSelfPollutedCapture indicates own Overlay UI pixels leaked into the raw screen capture.
	ErrSelfPollutedCapture = errors.New("privacy: capture self-polluted by own overlay UI")

	// ErrSingleWindowUnsupported indicates strict single-window capture was requested before OS support is wired.
	ErrSingleWindowUnsupported = errors.New("privacy: strict single-window capture not yet implemented (fail-closed)")

	// ErrExclusionFailed indicates own-window capture exclusion could not be established or fallback-masked.
	ErrExclusionFailed = errors.New("privacy: own-window capture exclusion failed (fail-closed)")

	// ErrInvalidDisplayGeometry indicates OS display geometry was malformed or exceeded pixel budgets.
	ErrInvalidDisplayGeometry = errors.New("privacy: invalid display geometry or pixel budget exceeded")

	// ErrEncodedSizeExceeded indicates the composed JPEG still exceeds the configured byte budget
	// after adaptive quality reduction and synchronized resolution downscaling (fail-closed).
	ErrEncodedSizeExceeded = errors.New("privacy: encoded JPEG exceeds configured byte budget")
)

// ExclusionState explicitly models how own-window exclusion was handled for a captured frame.
type ExclusionState uint8

const (
	ExclusionUnknown ExclusionState = iota
	ExclusionConfigured
	ExclusionVerified
	ExclusionFallbackMasked
	ExclusionFailed
)

func (e ExclusionState) String() string {
	switch e {
	case ExclusionUnknown:
		return "unknown"
	case ExclusionConfigured:
		return "configured"
	case ExclusionVerified:
		return "verified"
	case ExclusionFallbackMasked:
		return "fallback_masked"
	case ExclusionFailed:
		return "failed"
	default:
		return "invalid"
	}
}

// RawDisplayFrame represents one raw captured display image prior to outbound privacy filtering
// and multi-tile composition.
type RawDisplayFrame struct {
	Display                domain.DisplayInfo
	Image                  image.Image
	SensitiveRegions       []image.Rectangle // Display-local pixel rectangles of sensitive windows to mask.
	OwnWindowRegions       []image.Rectangle // Own UI window rectangles for fallback masking when OS exclusion is unverified.
	IsActiveDisplay        bool
	WindowBoundsInPhysical bool // True on Windows (GetWindowRect physical px); false on macOS (Quartz logical pt).
	Exclusion              ExclusionState
}

// MarkerScanMode selects whether FilterAndCompose runs the visible #FF00FF connected-component
// marker scan in addition to OS-level exact-WindowID exclusion checks and OwnWindowRegions masking.
type MarkerScanMode uint8

const (
	// MarkerScanDefault runs the #FF00FF marker scan on every frame (default for M0/probe tests
	// and when --self-pollution-marker=true renders the overlay marker).
	MarkerScanDefault MarkerScanMode = iota

	// MarkerScanOSExclusionOnly skips the visible #FF00FF color scan when the app confirms the
	// debug marker is NOT rendered on Overlay, preventing false positives on normal magenta desktop
	// content while preserving strict OS exact-WindowID exclusion, OwnWindowRegions masking, and
	// ExclusionFailed fail-closed blocking (Pi P0-1).
	MarkerScanOSExclusionOnly
)

// Policy configures outbound capture filtering, self-pollution checks, and JPEG encoding budgets.
// Safe defaults are always enforced via MergeWithDefaults so partially specifying encoding knobs
// (such as JPEGQuality or MaxLongEdgePx) can NEVER silently disable privacy protections.
type Policy struct {
	SensitiveKeywords           []string // Extra custom blocked keywords layered on top of non-disableable hard floors.
	AllowTerminals              bool     // Opt-out for default terminal emulator protection (zero value keeps terminals PROTECTED).
	SelfPollution               SelfPollutionConfig
	MarkerScanMode              MarkerScanMode // MarkerScanDefault unless production runtime confirms debug marker is not rendered.
	DisableSelfPollutionForTest bool           // Strictly for unit tests; zero value keeps scanning ENABLED.
	DisableOwnMaskFallback      bool           // Strictly for unit tests; zero value keeps fallback masking ENABLED.
	MaxLongEdgePx               int
	MaxEncodedBytes             int // Optional ceiling on final JPEG bytes (0 = no adaptive cap unless CaptureRequest specifies one).
	JPEGQuality                 int
	Recipients                  []string // Disclosed outbound model/decision endpoints for UI transparency.
}

// DefaultPolicy returns conservative M0/M1 outbound privacy settings.
func DefaultPolicy() Policy {
	return Policy{
		AllowTerminals: false,
		SelfPollution:  DefaultSelfPollutionConfig(),
		MaxLongEdgePx:  1920,
		JPEGQuality:    80,
	}
}

// MergeWithDefaults layers optional caller overrides onto DefaultPolicy without ever allowing
// partial structs to disable hard-floor password managers, OS auth/lock, self-pollution detection,
// or fallback masking.
func MergeWithDefaults(override Policy) Policy {
	pol := DefaultPolicy()
	if len(override.SensitiveKeywords) > 0 {
		for _, kw := range override.SensitiveKeywords {
			kw = strings.TrimSpace(kw)
			if kw != "" && !slices.Contains(pol.SensitiveKeywords, kw) {
				pol.SensitiveKeywords = append(pol.SensitiveKeywords, kw)
			}
		}
	}
	pol.AllowTerminals = override.AllowTerminals
	if override.SelfPollution.MinClusterPixels > 0 || override.SelfPollution.MinRunWidth > 0 {
		pol.SelfPollution = override.SelfPollution
	}
	if override.MaxLongEdgePx > 0 {
		pol.MaxLongEdgePx = override.MaxLongEdgePx
	}
	if override.MaxEncodedBytes > 0 {
		pol.MaxEncodedBytes = override.MaxEncodedBytes
	}
	if override.JPEGQuality > 0 && override.JPEGQuality <= 100 {
		pol.JPEGQuality = override.JPEGQuality
	}
	if len(override.Recipients) > 0 {
		pol.Recipients = slices.Clone(override.Recipients)
	}
	pol.MarkerScanMode = override.MarkerScanMode
	pol.DisableSelfPollutionForTest = override.DisableSelfPollutionForTest
	pol.DisableOwnMaskFallback = override.DisableOwnMaskFallback
	return pol
}

// IsSensitiveWindow classifies whether win matches secure-input, hard-floor password managers,
// OS auth/lock screens, protected terminals, or custom sensitive keywords.
func (p Policy) IsSensitiveWindow(win domain.WindowIdentity) bool {
	return p.ClassifyWindow(win).Matched
}

// SelectAuthorizedDisplays is the single authoritative display-selection policy shared by
// internal/platform/observe and internal/privacy:
//   - Zero-value ShareMode (ShareDisabled) ALWAYS fails closed with ErrShareDisabled.
//   - ShareSingleWindow fails closed with ErrSingleWindowUnsupported until native support exists.
//   - SharePinnedDisplay requires exactly one valid display ID in AuthorizedDisplayIDs and NEVER
//     silently falls back to the active display or reverts to sharing when empty.
//   - ShareExplicitDisplays requires non-empty AuthorizedDisplayIDs (selecting active first if included,
//     followed by remaining authorized displays in deterministic ID order).
//   - ShareFollowActive requires a valid activeID; if AuthorizedDisplayIDs is non-nil, activeID MUST
//     belong to it (an explicit empty slice []string{} fails closed).
func SelectAuthorizedDisplays(req ports.CaptureRequest, displays []domain.DisplayInfo, activeID string) ([]domain.DisplayInfo, error) {
	if strings.TrimSpace(req.SingleWindowID) != "" || req.ShareMode == domain.ShareSingleWindow {
		return nil, ErrSingleWindowUnsupported
	}
	if req.ShareMode == domain.ShareDisabled {
		return nil, ErrShareDisabled
	}
	if len(displays) == 0 {
		return nil, ErrNoAuthorizedDisplay
	}

	byID := make(map[string]domain.DisplayInfo, len(displays))
	for _, d := range displays {
		if d.ID != "" {
			byID[d.ID] = d
		}
	}

	optIn := make(map[string]struct{}, len(req.AuthorizedDisplayIDs))
	for _, id := range req.AuthorizedDisplayIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			optIn[id] = struct{}{}
		}
	}

	switch req.ShareMode {
	case domain.SharePinnedDisplay:
		if len(optIn) != 1 {
			return nil, ErrNoAuthorizedDisplay
		}
		for id := range optIn {
			d, ok := byID[id]
			if !ok {
				return nil, ErrNoAuthorizedDisplay
			}
			return []domain.DisplayInfo{d}, nil
		}
		return nil, ErrNoAuthorizedDisplay

	case domain.ShareFollowActive:
		if strings.TrimSpace(activeID) == "" {
			return nil, ErrNoAuthorizedDisplay
		}
		activeDisp, hasActive := byID[activeID]
		if !hasActive {
			return nil, ErrNoAuthorizedDisplay
		}
		// Distinguish nil (unrestricted active follow) from explicit empty []string{} (revoked -> fail closed).
		if req.AuthorizedDisplayIDs != nil {
			if _, ok := optIn[activeID]; !ok {
				return nil, ErrNoAuthorizedDisplay
			}
		}
		if !req.IncludeSecondaryTile || len(optIn) <= 1 {
			return []domain.DisplayInfo{activeDisp}, nil
		}
		out := make([]domain.DisplayInfo, 0, len(optIn))
		out = append(out, activeDisp)
		var secondary []domain.DisplayInfo
		for id := range optIn {
			if id == activeID {
				continue
			}
			if d, ok := byID[id]; ok {
				secondary = append(secondary, d)
			}
		}
		slices.SortFunc(secondary, func(a, b domain.DisplayInfo) int {
			return strings.Compare(a.ID, b.ID)
		})
		return append(out, secondary...), nil

	case domain.ShareExplicitDisplays:
		if len(optIn) == 0 {
			return nil, ErrNoAuthorizedDisplay
		}
		out := make([]domain.DisplayInfo, 0, len(optIn))
		if activeID != "" {
			if _, activeAllowed := optIn[activeID]; activeAllowed {
				if activeDisp, ok := byID[activeID]; ok {
					out = append(out, activeDisp)
				}
			}
		}
		var rest []domain.DisplayInfo
		for id := range optIn {
			if id == activeID {
				continue
			}
			if d, ok := byID[id]; ok {
				rest = append(rest, d)
			}
		}
		slices.SortFunc(rest, func(a, b domain.DisplayInfo) int {
			return strings.Compare(a.ID, b.ID)
		})
		out = append(out, rest...)
		if len(out) == 0 {
			return nil, ErrNoAuthorizedDisplay
		}
		return out, nil

	default:
		return nil, ErrShareDisabled
	}
}

// FilterAndCompose enforces Dive Makeup's core outbound privacy contract:
//  1. Strict single-window requests fail closed until native window capture is implemented.
//  2. Sensitive active windows OR sensitive occluding modals block outbound pixels cleanly.
//  3. Active display is captured by default; secondary displays are PHYSICALLY EXCLUDED unless
//     explicitly listed in req.AuthorizedDisplayIDs AND req.IncludeSecondaryTile is true.
//  4. In MarkerScanDefault mode (--self-pollution-marker=true / M0 probe), every included tile runs
//     2D connected-component #FF00FF self-pollution detection before leaving; in MarkerScanOSExclusionOnly
//     mode (production when debug marker is not rendered), relies on OS exact-WindowID exclusion,
//     OwnWindowRegions fallback masking, and ExclusionFailed fail-closed blocking without false positives
//     on normal magenta desktop artwork.
//  5. Sensitive regions (and unverified own-window fallback regions) are masked before scaling/encoding.
//  6. Multi-tile floating-point CompositionLayout strictly respects MaxLongEdgePx and pixel budgets.
func (p Policy) FilterAndCompose(
	req ports.CaptureRequest,
	displayRevision uint64,
	targetRevision uint64,
	activeWindow domain.WindowIdentity,
	topModal *domain.WindowIdentity,
	rawFrames []RawDisplayFrame,
	capturedAt time.Time,
) (domain.ObservationSnapshot, SelfPollutionResult, error) {
	pol := MergeWithDefaults(p)

	if strings.TrimSpace(req.SingleWindowID) != "" || req.ShareMode == domain.ShareSingleWindow {
		return domain.ObservationSnapshot{}, SelfPollutionResult{}, ErrSingleWindowUnsupported
	}
	if req.ShareMode == domain.ShareDisabled {
		return domain.ObservationSnapshot{}, SelfPollutionResult{}, ErrShareDisabled
	}
	if capturedAt.IsZero() {
		capturedAt = time.Now()
	}

	activeWindow.SensitiveApp = activeWindow.SensitiveApp || pol.IsSensitiveWindow(activeWindow)
	if activeWindow.IsSecureInput || activeWindow.SensitiveApp {
		return domain.ObservationSnapshot{
			SessionID:       req.SessionID,
			Epoch:           req.Epoch,
			DisplayRevision: displayRevision,
			TargetRevision:  targetRevision,
			CapturedAt:      capturedAt,
			ActiveWindow:    activeWindow,
			TopModalWindow:  topModal,
		}, SelfPollutionResult{}, ErrCaptureBlockedSensitive
	}
	if topModal != nil {
		modalCopy := *topModal
		modalCopy.SensitiveApp = modalCopy.SensitiveApp || pol.IsSensitiveWindow(modalCopy)
		topModal = &modalCopy
		if modalCopy.IsSecureInput || modalCopy.SensitiveApp {
			return domain.ObservationSnapshot{
				SessionID:       req.SessionID,
				Epoch:           req.Epoch,
				DisplayRevision: displayRevision,
				TargetRevision:  targetRevision,
				CapturedAt:      capturedAt,
				ActiveWindow:    activeWindow,
				TopModalWindow:  topModal,
			}, SelfPollutionResult{}, ErrCaptureBlockedSensitive
		}
	}

	// Build display catalog & identify active display strictly from frames marked IsActiveDisplay.
	displays := make([]domain.DisplayInfo, 0, len(rawFrames))
	frameByID := make(map[string]RawDisplayFrame, len(rawFrames))
	activeID := ""
	for _, f := range rawFrames {
		if f.Display.ID == "" {
			continue
		}
		if _, dup := frameByID[f.Display.ID]; dup {
			return domain.ObservationSnapshot{}, SelfPollutionResult{}, ErrInvalidDisplayGeometry
		}
		frameByID[f.Display.ID] = f
		displays = append(displays, f.Display)
		if f.IsActiveDisplay && activeID == "" {
			activeID = f.Display.ID
		}
	}
	selectedDisplays, err := SelectAuthorizedDisplays(req, displays, activeID)
	if err != nil {
		return domain.ObservationSnapshot{}, SelfPollutionResult{}, err
	}

	selected := make([]RawDisplayFrame, 0, len(selectedDisplays))
	for _, d := range selectedDisplays {
		f, ok := frameByID[d.ID]
		if !ok || f.Image == nil {
			return domain.ObservationSnapshot{}, SelfPollutionResult{}, ErrNoAuthorizedDisplay
		}
		if f.Exclusion == ExclusionFailed {
			return domain.ObservationSnapshot{}, SelfPollutionResult{}, ErrExclusionFailed
		}
		selected = append(selected, f)
	}

	maxLongEdge := req.MaxLongEdgePx
	if maxLongEdge <= 0 {
		maxLongEdge = pol.MaxLongEdgePx
	}
	if maxLongEdge <= 0 {
		maxLongEdge = 1920
	}

	quality := pol.JPEGQuality
	if quality <= 0 || quality > 100 {
		quality = 80
	}

	// Step 1: Validate pixel budgets and run 2D self-pollution scan on raw frames BEFORE masking/encoding.
	var totalPixels uint64
	var worstPollution SelfPollutionResult
	for _, f := range selected {
		b := f.Image.Bounds()
		if b.Dx() <= 0 || b.Dy() <= 0 {
			return domain.ObservationSnapshot{}, worstPollution, ErrInvalidDisplayGeometry
		}
		px := uint64(b.Dx()) * uint64(b.Dy())
		if px > maxSingleFramePixels || totalPixels+px > maxTotalFramePixels {
			return domain.ObservationSnapshot{}, worstPollution, ErrInvalidDisplayGeometry
		}
		totalPixels += px

		if !pol.DisableSelfPollutionForTest && pol.MarkerScanMode != MarkerScanOSExclusionOnly {
			scan := DetectSelfPollutionMarker(f.Image, pol.SelfPollution)
			if scan.MatchedPixels > worstPollution.MatchedPixels {
				worstPollution = scan
			}
			if scan.Polluted {
				return domain.ObservationSnapshot{
					SessionID:       req.SessionID,
					Epoch:           req.Epoch,
					DisplayRevision: displayRevision,
					TargetRevision:  targetRevision,
					CapturedAt:      capturedAt,
					ActiveWindow:    activeWindow,
					TopModalWindow:  topModal,
					SelfPolluted:    true,
				}, scan, ErrSelfPollutedCapture
			}
		}
	}

	// Step 2: Copy & privacy-mask each authorized display image independently.
	prepared := make([]preparedTile, 0, len(selected))
	for _, f := range selected {
		if !f.Display.PhysicalBounds.Valid() || !f.Display.LogicalBounds.Valid() {
			return domain.ObservationSnapshot{}, worstPollution, ErrInvalidDisplayGeometry
		}
		if f.Display.ScaleFactor <= 0 || math.IsNaN(f.Display.ScaleFactor) || math.IsInf(f.Display.ScaleFactor, 0) {
			return domain.ObservationSnapshot{}, worstPollution, ErrInvalidDisplayGeometry
		}
		rgba := toRGBA(f.Image)
		for _, r := range f.SensitiveRegions {
			MaskRect(rgba, r)
		}
		// Apply own-window mask whenever OS-level exclusion is not explicitly verified.
		if !pol.DisableOwnMaskFallback && f.Exclusion != ExclusionVerified {
			for _, r := range f.OwnWindowRegions {
				MaskRect(rgba, r)
			}
		}
		b := rgba.Bounds()
		prepared = append(prepared, preparedTile{
			frame: f,
			rgba:  rgba,
			w:     b.Dx(),
			h:     b.Dy(),
		})
	}

	// Step 3: Compute strict tile scaling guaranteeing final canvasW <= maxLongEdge and canvasH <= maxLongEdge.
	const tileGap = 4
	gapTotal := tileGap * (len(prepared) - 1)
	if maxLongEdge <= gapTotal+len(prepared) {
		return domain.ObservationSnapshot{}, worstPollution, ErrInvalidDisplayGeometry
	}

	totalContentW := 0
	maxContentH := 0
	for _, pt := range prepared {
		totalContentW += pt.w
		if pt.h > maxContentH {
			maxContentH = pt.h
		}
	}

	maxEncodedBytes := pol.MaxEncodedBytes
	if req.MaxEncodedBytes > 0 {
		if maxEncodedBytes <= 0 || req.MaxEncodedBytes < maxEncodedBytes {
			maxEncodedBytes = req.MaxEncodedBytes
		}
	}

	var (
		layout  domain.CompositionLayout
		encoded []byte
	)
	const minAdaptiveLongEdge = 320
	curLongEdge := maxLongEdge
	maxScalePasses := 1
	if maxEncodedBytes > 0 {
		maxScalePasses = 8
	}
	var lastLayoutErr error
	for pass := 0; pass < maxScalePasses; pass++ {
		canvas, candLayout, cerr := composeCanvasAndLayout(prepared, displayRevision, curLongEdge, tileGap, totalContentW, maxContentH)
		if cerr != nil {
			lastLayoutErr = cerr
			break
		}
		qualities := adaptiveQualityLadder(quality, maxEncodedBytes > 0)
		var smallestCandLen int
		for _, q := range qualities {
			var buf bytes.Buffer
			if err := jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: q}); err != nil {
				return domain.ObservationSnapshot{}, worstPollution, fmt.Errorf("privacy: encode jpeg: %w", err)
			}
			candBytes := buf.Bytes()
			smallestCandLen = len(candBytes)
			if maxEncodedBytes <= 0 || len(candBytes) <= maxEncodedBytes {
				layout = candLayout
				encoded = candBytes
				break
			}
		}
		if len(encoded) > 0 {
			break
		}
		// Still above byte cap: estimate next long edge proportionally via sqrt(budget/bytes)
		// (capped at 0.80x per pass) down to minAdaptiveLongEdge, recomputing BOTH canvas AND
		// CompositionLayout together so EncodedSize and TileRect stay 100% synchronized.
		minEdge := max(minAdaptiveLongEdge, gapTotal+len(prepared))
		if curLongEdge <= minEdge {
			break
		}
		ratio := 0.75
		if smallestCandLen > maxEncodedBytes && maxEncodedBytes > 0 {
			est := math.Sqrt(float64(maxEncodedBytes)/float64(smallestCandLen)) * 0.90
			if est < 0.80 {
				ratio = est
			}
			if ratio < 0.35 {
				ratio = 0.35
			}
		}
		nextEdge := int(math.Floor(float64(curLongEdge) * ratio))
		if nextEdge >= curLongEdge {
			nextEdge = curLongEdge - 1
		}
		if nextEdge < minEdge {
			nextEdge = minEdge
		}
		curLongEdge = nextEdge
	}
	if lastLayoutErr != nil {
		return domain.ObservationSnapshot{}, worstPollution, lastLayoutErr
	}
	if len(encoded) == 0 {
		return domain.ObservationSnapshot{}, worstPollution, fmt.Errorf("%w: budget=%d", ErrEncodedSizeExceeded, maxEncodedBytes)
	}

	// Compute scoped visual digest around the active window's local center on its active display
	// (binding displayID, window instance, targetRevision, and exact patch geometry).
	var regionDigest string
	activeDisplayShared := false
	for _, pt := range prepared {
		if !pt.frame.IsActiveDisplay {
			continue
		}
		activeDisplayShared = true
		if centerPx, ok := windowCenterInFrame(activeWindow.Bounds, pt.frame.Display, pt.w, pt.h, pt.frame.WindowBoundsInPhysical); ok {
			regionDigest = ComputeScopedTargetDigest(pt.rgba, pt.frame.Display.ID, activeWindow, targetRevision, centerPx, 24)
		}
		break
	}

	// Never leak active window or modal metadata from an UNSHARED display into the outbound snapshot
	// (e.g. when SharePinnedDisplay shares Display B while the user works on Display A).
	outboundActiveWindow := activeWindow
	outboundTopModal := topModal
	if !activeDisplayShared {
		outboundActiveWindow = domain.WindowIdentity{
			WindowID:  "off-display",
			Integrity: domain.IntegrityUnknown,
		}
		outboundTopModal = nil
	}

	obsID := fmt.Sprintf("obs-%d-%d", req.Epoch, capturedAt.UTC().UnixNano())
	return domain.ObservationSnapshot{
		ObservationID:      obsID,
		SessionID:          req.SessionID,
		Epoch:              req.Epoch,
		DisplayRevision:    displayRevision,
		TargetRevision:     targetRevision,
		CapturedAt:         capturedAt,
		Layout:             layout,
		ActiveWindow:       outboundActiveWindow,
		TopModalWindow:     outboundTopModal,
		TargetRegionDigest: regionDigest,
		EncodedJPEG:        encoded,
		SelfPolluted:       false,
	}, worstPollution, nil
}

type preparedTile struct {
	frame RawDisplayFrame
	rgba  *image.RGBA
	w, h  int
}

// BuildMetadataLayout computes the exact deterministic CompositionLayout for authorized displays
// without allocating raw pixel canvases or JPEG buffers. Used by read-only metadata verification
// paths (non-pointer-patch broker target checks and image-free MCP observations).
func (p Policy) BuildMetadataLayout(
	req ports.CaptureRequest,
	displayRevision uint64,
	selectedDisplays []domain.DisplayInfo,
) (domain.CompositionLayout, error) {
	pol := MergeWithDefaults(p)
	if len(selectedDisplays) == 0 {
		return domain.CompositionLayout{}, ErrNoAuthorizedDisplay
	}
	maxLongEdge := req.MaxLongEdgePx
	if maxLongEdge <= 0 {
		maxLongEdge = pol.MaxLongEdgePx
	}
	if maxLongEdge <= 0 {
		maxLongEdge = 1920
	}

	const tileGap = 4
	gapTotal := tileGap * (len(selectedDisplays) - 1)
	if maxLongEdge <= gapTotal+len(selectedDisplays) {
		return domain.CompositionLayout{}, ErrInvalidDisplayGeometry
	}

	srcW := make([]int, len(selectedDisplays))
	srcH := make([]int, len(selectedDisplays))
	totalContentW := 0
	maxContentH := 0
	var totalPixels uint64
	for i, d := range selectedDisplays {
		if !d.PhysicalBounds.Valid() || !d.LogicalBounds.Valid() {
			return domain.CompositionLayout{}, ErrInvalidDisplayGeometry
		}
		if d.ScaleFactor <= 0 || math.IsNaN(d.ScaleFactor) || math.IsInf(d.ScaleFactor, 0) {
			return domain.CompositionLayout{}, ErrInvalidDisplayGeometry
		}
		w := int(math.Round(d.PhysicalBounds.Width))
		h := int(math.Round(d.PhysicalBounds.Height))
		if w <= 0 || h <= 0 {
			return domain.CompositionLayout{}, ErrInvalidDisplayGeometry
		}
		px := uint64(w) * uint64(h)
		if px > maxSingleFramePixels || totalPixels+px > maxTotalFramePixels {
			return domain.CompositionLayout{}, ErrInvalidDisplayGeometry
		}
		totalPixels += px
		srcW[i] = w
		srcH[i] = h
		totalContentW += w
		if h > maxContentH {
			maxContentH = h
		}
	}

	availW := maxLongEdge - gapTotal
	scaleW := 1.0
	if totalContentW > availW {
		scaleW = float64(availW) / float64(totalContentW)
	}
	scaleH := 1.0
	if maxContentH > maxLongEdge {
		scaleH = float64(maxLongEdge) / float64(maxContentH)
	}
	scale := min(scaleW, scaleH)

	scaledWidths := make([]int, len(selectedDisplays))
	scaledHeights := make([]int, len(selectedDisplays))
	canvasW := 0
	canvasH := 0
	cumSrcW := 0
	cumDstW := 0
	for i := range selectedDisplays {
		cumSrcW += srcW[i]
		nextDstW := int(math.Floor(float64(cumSrcW) * scale))
		sw := nextDstW - cumDstW
		if sw < 1 {
			sw = 1
		}
		cumDstW += sw
		sh := int(math.Floor(float64(srcH[i]) * scale))
		if sh < 1 {
			sh = 1
		}
		if sh > maxLongEdge {
			sh = maxLongEdge
		}
		scaledWidths[i] = sw
		scaledHeights[i] = sh
		if i > 0 {
			canvasW += tileGap
		}
		canvasW += sw
		if sh > canvasH {
			canvasH = sh
		}
	}
	if canvasW > maxLongEdge {
		over := canvasW - maxLongEdge
		for i := len(scaledWidths) - 1; i >= 0 && over > 0; i-- {
			reducible := scaledWidths[i] - 1
			if reducible > 0 {
				take := min(reducible, over)
				scaledWidths[i] -= take
				canvasW -= take
				over -= take
			}
		}
	}

	tiles := make([]domain.DisplayTransform, 0, len(selectedDisplays))
	cursorX := 0
	for i, disp := range selectedDisplays {
		sw := scaledWidths[i]
		sh := scaledHeights[i]
		rot := disp.RotationDegrees
		panelW, panelH := disp.PhysicalBounds.Width, disp.PhysicalBounds.Height
		if rot == 90 || rot == 270 {
			panelW, panelH = disp.PhysicalBounds.Height, disp.PhysicalBounds.Width
		}
		tiles = append(tiles, domain.DisplayTransform{
			DisplayID:          disp.ID,
			Authorized:         true,
			UnrotatedPanelSize: domain.Size{Width: panelW, Height: panelH},
			PhysicalBounds:     disp.PhysicalBounds,
			LogicalBounds:      disp.LogicalBounds,
			ScaleFactor:        disp.ScaleFactor,
			RotationDegrees:    rot,
			CropRect:           domain.Rect{X: 0, Y: 0, Width: panelW, Height: panelH},
			TileRect:           domain.Rect{X: float64(cursorX), Y: 0, Width: float64(sw), Height: float64(sh)},
			OverlayOrigin:      domain.Point{X: disp.LogicalBounds.X, Y: disp.LogicalBounds.Y},
		})
		cursorX += sw + tileGap
	}

	layout := domain.CompositionLayout{
		TopologyRevision: displayRevision,
		EncodedSize:      domain.Size{Width: float64(canvasW), Height: float64(canvasH)},
		Tiles:            tiles,
	}
	if err := layout.Validate(); err != nil {
		return domain.CompositionLayout{}, fmt.Errorf("privacy: invalid metadata layout: %w", err)
	}
	return layout, nil
}

func adaptiveQualityLadder(initial int, adaptive bool) []int {
	if !adaptive {
		return []int{initial}
	}
	ladder := []int{initial}
	for _, step := range []int{65, 50, 38} {
		if step < ladder[len(ladder)-1] {
			ladder = append(ladder, step)
		}
	}
	return ladder
}

func composeCanvasAndLayout(
	prepared []preparedTile,
	displayRevision uint64,
	maxLongEdge int,
	tileGap int,
	totalContentW int,
	maxContentH int,
) (*image.RGBA, domain.CompositionLayout, error) {
	gapTotal := tileGap * (len(prepared) - 1)
	availW := maxLongEdge - gapTotal
	if availW < len(prepared) {
		return nil, domain.CompositionLayout{}, fmt.Errorf("%w: maxLongEdge=%d too small for %d tiles", ErrInvalidDisplayGeometry, maxLongEdge, len(prepared))
	}

	scaleW := 1.0
	if totalContentW > availW {
		scaleW = float64(availW) / float64(totalContentW)
	}
	scaleH := 1.0
	if maxContentH > maxLongEdge {
		scaleH = float64(maxLongEdge) / float64(maxContentH)
	}
	scale := min(scaleW, scaleH)

	scaledWidths := make([]int, len(prepared))
	scaledHeights := make([]int, len(prepared))
	canvasW := 0
	canvasH := 0
	// Cumulative floor allocation guarantees sum(scaledWidths) + gapTotal <= maxLongEdge strictly.
	cumSrcW := 0
	cumDstW := 0
	for i, pt := range prepared {
		cumSrcW += pt.w
		nextDstW := int(math.Floor(float64(cumSrcW) * scale))
		sw := nextDstW - cumDstW
		if sw < 1 {
			sw = 1
		}
		cumDstW += sw
		sh := int(math.Floor(float64(pt.h) * scale))
		if sh < 1 {
			sh = 1
		}
		if sh > maxLongEdge {
			sh = maxLongEdge
		}
		scaledWidths[i] = sw
		scaledHeights[i] = sh
		if i > 0 {
			canvasW += tileGap
		}
		canvasW += sw
		if sh > canvasH {
			canvasH = sh
		}
	}
	if canvasW > maxLongEdge {
		over := canvasW - maxLongEdge
		for i := len(scaledWidths) - 1; i >= 0 && over > 0; i-- {
			reducible := scaledWidths[i] - 1
			if reducible > 0 {
				take := min(reducible, over)
				scaledWidths[i] -= take
				canvasW -= take
				over -= take
			}
		}
	}

	canvas := image.NewRGBA(image.Rect(0, 0, canvasW, canvasH))
	bg := color.RGBA{R: 12, G: 16, B: 24, A: 255}
	for y := 0; y < canvasH; y++ {
		off := canvas.PixOffset(0, y)
		for x := 0; x < canvasW; x++ {
			canvas.Pix[off] = bg.R
			canvas.Pix[off+1] = bg.G
			canvas.Pix[off+2] = bg.B
			canvas.Pix[off+3] = bg.A
			off += 4
		}
	}

	tiles := make([]domain.DisplayTransform, 0, len(prepared))
	cursorX := 0
	for i, pt := range prepared {
		sw := scaledWidths[i]
		sh := scaledHeights[i]
		dstRect := image.Rect(cursorX, 0, cursorX+sw, sh)
		blitScaleNearest(canvas, dstRect, pt.rgba)

		disp := pt.frame.Display
		rot := disp.RotationDegrees
		panelW, panelH := disp.PhysicalBounds.Width, disp.PhysicalBounds.Height
		if rot == 90 || rot == 270 {
			panelW, panelH = disp.PhysicalBounds.Height, disp.PhysicalBounds.Width
		}

		tiles = append(tiles, domain.DisplayTransform{
			DisplayID:          disp.ID,
			Authorized:         true,
			UnrotatedPanelSize: domain.Size{Width: panelW, Height: panelH},
			PhysicalBounds:     disp.PhysicalBounds,
			LogicalBounds:      disp.LogicalBounds,
			ScaleFactor:        disp.ScaleFactor,
			RotationDegrees:    rot,
			CropRect:           domain.Rect{X: 0, Y: 0, Width: panelW, Height: panelH},
			TileRect:           domain.Rect{X: float64(cursorX), Y: 0, Width: float64(sw), Height: float64(sh)},
			OverlayOrigin:      domain.Point{X: disp.LogicalBounds.X, Y: disp.LogicalBounds.Y},
		})
		cursorX += sw + tileGap
	}

	layout := domain.CompositionLayout{
		TopologyRevision: displayRevision,
		EncodedSize:      domain.Size{Width: float64(canvasW), Height: float64(canvasH)},
		Tiles:            tiles,
	}
	if err := layout.Validate(); err != nil {
		return nil, domain.CompositionLayout{}, fmt.Errorf("privacy: invalid composed layout: %w", err)
	}
	return canvas, layout, nil
}

// windowCenterInFrame projects activeWindow's center into display-local capture image pixels
// using the platform's explicit window coordinate space (physical on Windows, logical on macOS)
// so Windows high-DPI physical bounds never falsely hit Display.LogicalBounds.
func windowCenterInFrame(winBounds domain.Rect, disp domain.DisplayInfo, imgW, imgH int, physicalSpace bool) (domain.Point, bool) {
	if !winBounds.Valid() || imgW <= 0 || imgH <= 0 {
		return domain.Point{}, false
	}
	cx := winBounds.X + winBounds.Width/2.0
	cy := winBounds.Y + winBounds.Height/2.0
	c := domain.Point{X: cx, Y: cy}

	if physicalSpace {
		if disp.PhysicalBounds.Valid() && disp.PhysicalBounds.Contains(c) {
			u := (cx - disp.PhysicalBounds.X) / disp.PhysicalBounds.Width
			v := (cy - disp.PhysicalBounds.Y) / disp.PhysicalBounds.Height
			return domain.Point{X: u * float64(imgW), Y: v * float64(imgH)}, true
		}
		return domain.Point{}, false
	}
	if disp.LogicalBounds.Valid() && disp.LogicalBounds.Contains(c) {
		u := (cx - disp.LogicalBounds.X) / disp.LogicalBounds.Width
		v := (cy - disp.LogicalBounds.Y) / disp.LogicalBounds.Height
		return domain.Point{X: u * float64(imgW), Y: v * float64(imgH)}, true
	}
	return domain.Point{}, false
}

func toRGBA(src image.Image) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	switch s := src.(type) {
	case *image.RGBA:
		for y := 0; y < b.Dy(); y++ {
			sOff := s.PixOffset(b.Min.X, b.Min.Y+y)
			dOff := dst.PixOffset(0, y)
			copy(dst.Pix[dOff:dOff+b.Dx()*4], s.Pix[sOff:sOff+b.Dx()*4])
		}
	default:
		for y := 0; y < b.Dy(); y++ {
			for x := 0; x < b.Dx(); x++ {
				dst.Set(x, y, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
	}
	return dst
}

func blitScaleNearest(dst *image.RGBA, dstRect image.Rectangle, src *image.RGBA) {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dw, dh := dstRect.Dx(), dstRect.Dy()
	if sw <= 0 || sh <= 0 || dw <= 0 || dh <= 0 {
		return
	}
	for y := 0; y < dh; y++ {
		sy := (y * sh) / dh
		sRow := src.PixOffset(sb.Min.X, sb.Min.Y+sy)
		dRow := dst.PixOffset(dstRect.Min.X, dstRect.Min.Y+y)
		for x := 0; x < dw; x++ {
			sx := (x * sw) / dw
			si := sRow + sx*4
			di := dRow + x*4
			dst.Pix[di] = src.Pix[si]
			dst.Pix[di+1] = src.Pix[si+1]
			dst.Pix[di+2] = src.Pix[si+2]
			dst.Pix[di+3] = 255
		}
	}
}
