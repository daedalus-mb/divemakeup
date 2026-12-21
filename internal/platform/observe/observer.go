package observe

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image/jpeg"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
)

var (
	// ErrUnsupportedPlatform indicates native desktop capture is unavailable on this OS or headless desktop session.
	ErrUnsupportedPlatform = errors.New("observe: native desktop capture unavailable on this OS or headless desktop session")

	// ErrCaptureTimeout indicates the OS screen capture backend failed to produce a frame before deadline.
	ErrCaptureTimeout = errors.New("observe: screen capture timed out")

	// ErrObservationChanged indicates foreground target, modal state, or display topology changed mid-capture.
	ErrObservationChanged = errors.New("observe: target or display topology changed during capture (retry required)")
)

// PortalTokenStore persists Linux XDG Portal ScreenCast restore tokens outside the read-only
// observe package (backed by internal/config/portal_token.go).
type PortalTokenStore struct {
	Load  func() (string, error)
	Save  func(token string) error
	Clear func() error
}

// Options configures the platform read-only observer.
type Options struct {
	ExcludePIDs      []int
	ExcludeWindowIDs []uint64
	Privacy          privacy.Policy
	CaptureTimeout   time.Duration
	PortalTokenStore *PortalTokenStore
}

// RedactedWindowSummary strips raw window titles so diagnostic probe reports NEVER leak
// sensitive tab names, document names, or password vault item titles into logs.
type RedactedWindowSummary struct {
	WindowID      string                `json:"window_id"`
	PID           int                   `json:"pid"`
	HasStartTime  bool                  `json:"has_start_time"`
	AppID         string                `json:"app_id"`
	HasTitle      bool                  `json:"has_title"`
	TitleLen      int                   `json:"title_len"`
	Integrity     domain.IntegrityLevel `json:"integrity"`
	IsModal       bool                  `json:"is_modal"`
	IsSecureInput bool                  `json:"is_secure_input"`
	SensitiveApp  bool                  `json:"sensitive_app"`
}

// ProbeReport captures redacted M0/M1 platform diagnostics for hardware & VM verification.
type ProbeReport struct {
	OS                 string                      `json:"os"`
	Arch               string                      `json:"arch"`
	Backend            string                      `json:"backend"`
	Displays           []domain.DisplayInfo        `json:"displays"`
	ActiveWindow       RedactedWindowSummary       `json:"active_window"`
	ExcludedPIDs       []int                       `json:"excluded_pids"`
	ExclusionState     string                      `json:"exclusion_state"`
	ExclusionVerified  bool                        `json:"exclusion_verified"`
	CaptureDuration    time.Duration               `json:"capture_duration"`
	BackendCaptureMS   float64                     `json:"backend_capture_ms"`
	PrivacyComposeMS   float64                     `json:"privacy_compose_ms"`
	EncodedBytes       int                         `json:"encoded_bytes"`
	NonBlackPixelRatio float64                     `json:"non_black_pixel_ratio"`
	SelfPollution      privacy.SelfPollutionResult `json:"self_pollution"`
	Err                string                      `json:"err,omitempty"`
}

// SensitiveClassifier allows OS backends to mask visible background sensitive windows per display
// before pixels leave the capture layer.
type SensitiveClassifier func(domain.WindowIdentity) bool

// platformBackend is the OS-specific read-only observation implementation.
// It intentionally exposes ZERO write, focus, or input-injection capability.
type platformBackend interface {
	Name() string
	Displays(ctx context.Context) ([]domain.DisplayInfo, error)
	ActiveWindow(ctx context.Context, excludePIDs []int) (domain.WindowIdentity, *domain.WindowIdentity, error)
	// ActiveDisplayID resolves which display owns win using the OS-native coordinate space
	// (logical points on macOS; MonitorFromWindow / physical pixels on Windows) without mixing spaces.
	ActiveDisplayID(ctx context.Context, displays []domain.DisplayInfo, win domain.WindowIdentity) string
	CaptureDisplays(
		ctx context.Context,
		displays []domain.DisplayInfo,
		excludePIDs []int,
		excludeWindowIDs []uint64,
		isSensitive SensitiveClassifier,
	) ([]privacy.RawDisplayFrame, error)
	Close() error
}

type windowLookupBackend interface {
	LookupWindow(ctx context.Context, windowID string, excludePIDs []int) (domain.WindowIdentity, error)
}

type capturePreparer interface {
	PrepareCapture(ctx context.Context) error
}

// Observer implements ports.Observer by combining OS-native read-only capture with
// transactional consistency checks, monotonic topology/target revisions, and the privacy pipeline.
type Observer struct {
	backend          platformBackend
	privacy          privacy.Policy
	captureTimeout   time.Duration
	baseExcludePIDs  []int
	extraExcludePIDs []int
	excludeWindowIDs []uint64

	// Serializes consistency-checked captures so Revision snapshots and pixel buffers match atomically.
	capMu sync.Mutex

	closing   atomic.Bool
	closeOnce sync.Once
	closeCh   chan struct{}

	mu                    sync.Mutex
	lastTopoHash          string
	displayRev            atomic.Uint64
	lastTargetHash        string
	targetRev             atomic.Uint64
	excludeRev            atomic.Uint64
	warmCaptureDone       atomic.Bool
	coldRetryUsed         atomic.Bool
	allowSensitiveCapture atomic.Bool
}

// SetAllowSensitiveCapture toggles capturing sensitive/secure-input windows (e.g. UAC, password
// dialogs, setup wizards, Terminal) in unattended full_auto VM mode. Actual OS lockscreens
// ("lockscreen", "winlogon") remain blocked fail-closed.
func (o *Observer) SetAllowSensitiveCapture(allow bool) {
	if o == nil {
		return
	}
	o.allowSensitiveCapture.Store(allow)
}

// AllowSensitiveCapture reports whether sensitive/secure-input window capture is enabled.
func (o *Observer) AllowSensitiveCapture() bool {
	if o == nil {
		return false
	}
	return o.allowSensitiveCapture.Load()
}

func isLockscreenWindow(win domain.WindowIdentity) bool {
	return domain.IsOSLockscreenWindow(win)
}

var _ ports.Observer = (*Observer)(nil)

// New creates the host-platform read-only Observer with conservative privacy defaults.
func New(opts Options) *Observer {
	return newWithBackend(newPlatformBackendWithOptions(opts), opts)
}

func newWithBackend(backend platformBackend, opts Options) *Observer {
	pol := privacy.MergeWithDefaults(opts.Privacy)
	timeout := opts.CaptureTimeout
	if timeout <= 0 {
		timeout = 4500 * time.Millisecond
	}
	pids := slices.Clone(opts.ExcludePIDs)
	selfPID := os.Getpid()
	if !slices.Contains(pids, selfPID) {
		pids = append(pids, selfPID)
	}
	o := &Observer{
		backend:          backend,
		privacy:          pol,
		captureTimeout:   timeout,
		baseExcludePIDs:  pids,
		excludeWindowIDs: slices.Clone(opts.ExcludeWindowIDs),
		closeCh:          make(chan struct{}),
	}
	o.displayRev.Store(1)
	o.targetRev.Store(1)
	return o
}

// SetExtraExcludePIDs dynamically updates auxiliary Dive Makeup helper PIDs (e.g. isolated
// cmd/dive-approval when controlled execution is active) to exclude from capture-side windows
// so approval dialogs never cause self-pollution (ADR-0004).
func (o *Observer) SetExtraExcludePIDs(pids []int) {
	cleaned := make([]int, 0, len(pids))
	for _, pid := range pids {
		if pid > 0 && !slices.Contains(cleaned, pid) {
			cleaned = append(cleaned, pid)
		}
	}
	o.mu.Lock()
	o.extraExcludePIDs = cleaned
	o.excludeRev.Add(1)
	o.mu.Unlock()
}

// SetPrivacyPreferences dynamically updates user-adjustable privacy preferences
// (terminal protection & extra blocked keywords) while preserving hard floors
// (password managers, OS auth/lock, SecureInput, and self-pollution scan mode) (Audit P1-3).
func (o *Observer) SetPrivacyPreferences(protectTerminals bool, extraKeywords []string) {
	o.mu.Lock()
	pol := o.privacy
	pol.AllowTerminals = !protectTerminals
	pol.SensitiveKeywords = slices.Clone(extraKeywords)
	o.privacy = privacy.MergeWithDefaults(pol)
	o.mu.Unlock()
}

func (o *Observer) privacySnapshot() privacy.Policy {
	o.mu.Lock()
	pol := o.privacy
	o.mu.Unlock()
	return pol
}

func (o *Observer) currentExcludePIDs() []int {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make([]int, 0, len(o.baseExcludePIDs)+len(o.extraExcludePIDs))
	out = append(out, o.baseExcludePIDs...)
	for _, pid := range o.extraExcludePIDs {
		if !slices.Contains(out, pid) {
			out = append(out, pid)
		}
	}
	return out
}

// LookupWindow resolves a specific OS window by its platform WindowID (e.g. macOS CGWindowID or
// Windows HWND) using strictly read-only OS metadata APIs (AST Gate 2b compliant) and applies
// Dive Makeup's privacy sensitive-app classification (v0.5.1 Codex P1 — ActionFocusWindow verifier).
func (o *Observer) LookupWindow(ctx context.Context, windowID string) (domain.WindowIdentity, error) {
	if o == nil || o.backend == nil {
		return domain.WindowIdentity{}, ErrUnsupportedPlatform
	}
	id := strings.TrimSpace(windowID)
	if id == "" {
		return domain.WindowIdentity{}, errors.New("observe: empty target window id")
	}
	lb, ok := o.backend.(windowLookupBackend)
	if !ok {
		return domain.WindowIdentity{}, ErrUnsupportedPlatform
	}
	excludePIDs := o.currentExcludePIDs()
	win, err := lb.LookupWindow(ctx, id, excludePIDs)
	if err != nil {
		return domain.WindowIdentity{}, err
	}
	if o.privacySnapshot().IsSensitiveWindow(win) {
		win.SensitiveApp = true
	}
	return win, nil
}

// Close releases OS capture resources (such as DXGI Desktop Duplication sessions) idempotently.
// It marks closing and unblocks any in-flight retry backoff sleeps BEFORE acquiring capMu.
func (o *Observer) Close() error {
	if o == nil {
		return nil
	}
	o.closing.Store(true)
	o.closeOnce.Do(func() {
		if o.closeCh != nil {
			close(o.closeCh)
		}
	})
	o.capMu.Lock()
	defer o.capMu.Unlock()
	if o.backend == nil {
		return nil
	}
	return o.backend.Close()
}

// PrepareCapture initializes any interactive OS capture session (such as Linux Wayland XDG Desktop
// Portal ScreenCast consent) without holding capMu so concurrent cancel/close cannot deadlock.
func (o *Observer) PrepareCapture(ctx context.Context) error {
	if o == nil || o.backend == nil {
		return nil
	}
	if p, ok := o.backend.(capturePreparer); ok {
		return p.PrepareCapture(ctx)
	}
	return nil
}

// BackendName identifies the active OS capture backend (e.g. darwin-screencapturekit, windows-dxgi-duplication).
func (o *Observer) BackendName() string {
	return o.backend.Name()
}

// DisplayRevision returns the monotonic display topology revision counter.
func (o *Observer) DisplayRevision() uint64 {
	return o.displayRev.Load()
}

// TargetRevision returns the monotonic foreground window target revision counter.
func (o *Observer) TargetRevision() uint64 {
	return o.targetRev.Load()
}

// Displays enumerates connected physical displays and advances DisplayRevision whenever
// display count, bounds, scale factor, or rotation changes (order-independent).
func (o *Observer) Displays(ctx context.Context) ([]domain.DisplayInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	displays, err := o.backend.Displays(ctx)
	if err != nil {
		return nil, err
	}
	o.updateTopologyRevision(displays)
	return displays, nil
}

// ActiveWindow queries the active target window while skipping excluded Dive Makeup PIDs,
// and advances TargetRevision whenever window identity, bounds, or modal state changes.
func (o *Observer) ActiveWindow(ctx context.Context, excludePID int) (domain.WindowIdentity, error) {
	if err := ctx.Err(); err != nil {
		return domain.WindowIdentity{}, err
	}
	pids := o.mergedExcludePIDs(excludePID)
	win, modal, err := o.backend.ActiveWindow(ctx, pids)
	if err != nil {
		return domain.WindowIdentity{}, err
	}
	pol := o.privacySnapshot()
	win.SensitiveApp = win.SensitiveApp || pol.IsSensitiveWindow(win)
	o.updateTargetRevision(win, modal)
	return win, nil
}

// CaptureOutcome carries both the privacy-filtered ObservationSnapshot and OS exclusion /
// self-pollution diagnostics so callers can drive privacy.ExclusionHealthMachine accurately
// across both production (MarkerScanOSExclusionOnly) and marker-probe modes (Pi P0-1).
type CaptureOutcome struct {
	Snapshot        domain.ObservationSnapshot
	Exclusion       privacy.ExclusionState
	SelfPollution   privacy.SelfPollutionResult
	DisplayRevision uint64
	BackendCapture  time.Duration
	PrivacyCompose  time.Duration
}

// Capture performs one consistency-checked, privacy-filtered, self-pollution-scanned observation snapshot.
func (o *Observer) Capture(ctx context.Context, req ports.CaptureRequest) (domain.ObservationSnapshot, error) {
	snap, _, _, _, err := o.captureInternal(ctx, req)
	return snap, err
}

// CaptureMetadata performs an authoritative, privacy-enforced window/topology/display-authorization
// snapshot WITHOUT invoking OS screen pixel capture (ScreenCaptureKit / DXGI / X11 Shm).
// It enforces the exact same ShareMode, AuthorizedDisplayIDs, sensitive/secure-input/lockscreen
// fail-closed rules, off-display redaction, and monotonic DisplayRevision/TargetRevision tracking
// as Capture in <2ms for structural target verification and image-free observations.
func (o *Observer) CaptureMetadata(ctx context.Context, req ports.CaptureRequest) (domain.ObservationSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return domain.ObservationSnapshot{}, err
	}
	if strings.TrimSpace(req.SingleWindowID) != "" || req.ShareMode == domain.ShareSingleWindow {
		return domain.ObservationSnapshot{}, privacy.ErrSingleWindowUnsupported
	}
	if req.ShareMode == domain.ShareDisabled {
		return domain.ObservationSnapshot{}, privacy.ErrShareDisabled
	}
	if o.closing.Load() {
		return domain.ObservationSnapshot{}, errObserverClosed()
	}

	o.capMu.Lock()
	defer o.capMu.Unlock()
	if o.closing.Load() {
		return domain.ObservationSnapshot{}, errObserverClosed()
	}

	capCtx, cancel := context.WithTimeout(ctx, o.captureTimeout)
	defer cancel()

	captureStartedAt := time.Now()
	displays, err := o.backend.Displays(capCtx)
	if err != nil {
		return domain.ObservationSnapshot{}, err
	}
	if len(displays) == 0 {
		return domain.ObservationSnapshot{}, privacy.ErrNoAuthorizedDisplay
	}
	dispRev := o.updateTopologyRevision(displays)

	excludePIDs := o.currentExcludePIDs()
	win, modal, err := o.backend.ActiveWindow(capCtx, excludePIDs)
	if err != nil {
		return domain.ObservationSnapshot{}, err
	}
	pol := o.privacySnapshot()
	win.SensitiveApp = win.SensitiveApp || pol.IsSensitiveWindow(win)
	if modal != nil {
		mc := *modal
		mc.SensitiveApp = mc.SensitiveApp || pol.IsSensitiveWindow(mc)
		modal = &mc
	}
	targetRev := o.updateTargetRevision(win, modal)
	allowSensitive := o.allowSensitiveCapture.Load()

	blocked := win.IsSecureInput || win.SensitiveApp ||
		(modal != nil && (modal.IsSecureInput || modal.SensitiveApp))
	if allowSensitive {
		blocked = isLockscreenWindow(win) || (modal != nil && isLockscreenWindow(*modal))
	}
	if blocked {
		return domain.ObservationSnapshot{
			SessionID:       req.SessionID,
			Epoch:           req.Epoch,
			DisplayRevision: dispRev,
			TargetRevision:  targetRev,
			CapturedAt:      captureStartedAt,
			ActiveWindow:    win,
			TopModalWindow:  modal,
		}, privacy.ErrCaptureBlockedSensitive
	}

	activeDispID := o.backend.ActiveDisplayID(capCtx, displays, win)
	targetDisplays, err := privacy.SelectAuthorizedDisplays(req, displays, activeDispID)
	if err != nil {
		return domain.ObservationSnapshot{}, err
	}
	layout, err := pol.BuildMetadataLayout(req, dispRev, targetDisplays)
	if err != nil {
		return domain.ObservationSnapshot{}, err
	}

	activeDisplayShared := false
	for _, td := range targetDisplays {
		if td.ID == activeDispID {
			activeDisplayShared = true
			break
		}
	}
	outboundWin := win
	outboundModal := modal
	if !activeDisplayShared {
		outboundWin = domain.WindowIdentity{
			WindowID:  "off-display",
			Integrity: domain.IntegrityUnknown,
		}
		outboundModal = nil
	}

	return domain.ObservationSnapshot{
		ObservationID:   fmt.Sprintf("obs-%d-%d", req.Epoch, captureStartedAt.UTC().UnixNano()),
		SessionID:       req.SessionID,
		Epoch:           req.Epoch,
		DisplayRevision: dispRev,
		TargetRevision:  targetRev,
		CapturedAt:      captureStartedAt,
		Layout:          layout,
		ActiveWindow:    outboundWin,
		TopModalWindow:  outboundModal,
		SelfPolluted:    false,
	}, nil
}

// CaptureDetailed performs one consistency-checked observation and returns the OS exclusion state,
// self-pollution scan outcome, and stage timings alongside the snapshot.
func (o *Observer) CaptureDetailed(ctx context.Context, req ports.CaptureRequest) (CaptureOutcome, error) {
	snap, scan, excl, timings, err := o.captureInternal(ctx, req)
	dispRev := snap.DisplayRevision
	if dispRev == 0 {
		dispRev = o.DisplayRevision()
	}
	return CaptureOutcome{
		Snapshot:        snap,
		Exclusion:       excl,
		SelfPollution:   scan,
		DisplayRevision: dispRev,
		BackendCapture:  timings.backendCapture,
		PrivacyCompose:  timings.privacyCompose,
	}, err
}

type captureStageTimings struct {
	backendCapture time.Duration
	privacyCompose time.Duration
}

// Probe executes a full M0/M1 diagnostic cycle (displays + active window + capture + self-pollution scan)
// and returns a redacted report safe for CI logs.
func (o *Observer) Probe(ctx context.Context, sessionID string, epoch uint64) ProbeReport {
	rep := ProbeReport{
		OS:             hostOS(),
		Arch:           hostArch(),
		Backend:        o.backend.Name(),
		ExcludedPIDs:   o.currentExcludePIDs(),
		ExclusionState: privacy.ExclusionUnknown.String(),
	}

	displays, err := o.Displays(ctx)
	if err != nil {
		rep.Err = err.Error()
		return rep
	}
	rep.Displays = displays

	start := time.Now()
	snap, scan, exclState, timings, err := o.captureInternal(ctx, ports.CaptureRequest{
		SessionID: sessionID,
		Epoch:     epoch,
		ShareMode: domain.ShareFollowActive,
	})
	rep.CaptureDuration = time.Since(start)
	rep.BackendCaptureMS = float64(timings.backendCapture.Microseconds()) / 1000.0
	rep.PrivacyComposeMS = float64(timings.privacyCompose.Microseconds()) / 1000.0
	rep.ActiveWindow = redactWindowSummary(snap.ActiveWindow)
	rep.SelfPollution = scan
	rep.EncodedBytes = len(snap.EncodedJPEG)
	if len(snap.EncodedJPEG) > 0 {
		rep.NonBlackPixelRatio = computeJPEGNonBlackRatio(snap.EncodedJPEG)
	}
	rep.ExclusionState = exclState.String()
	// ExclusionVerified is ONLY true when backend explicitly proved exclusion AND no pollution occurred.
	rep.ExclusionVerified = err == nil && !snap.SelfPolluted && exclState == privacy.ExclusionVerified
	if err != nil {
		rep.Err = err.Error()
	}
	return rep
}

func computeJPEGNonBlackRatio(encoded []byte) float64 {
	img, err := jpeg.Decode(bytes.NewReader(encoded))
	if err != nil || img == nil {
		return 0
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return 0
	}
	// Strided sample (every 4px) keeps probe diagnostic cost < 1ms while accurately detecting blackouts.
	var total, nonBlack int
	for y := b.Min.Y; y < b.Max.Y; y += 4 {
		for x := b.Min.X; x < b.Max.X; x += 4 {
			r, g, bl, _ := img.At(x, y).RGBA()
			total++
			if (r>>8) > 12 || (g>>8) > 12 || (bl>>8) > 12 {
				nonBlack++
			}
		}
	}
	if total == 0 {
		return 0
	}
	return float64(nonBlack) / float64(total)
}

var observationChangedBackoffs = [3]time.Duration{
	60 * time.Millisecond,
	110 * time.Millisecond,
	160 * time.Millisecond,
}

func errObserverClosed() error {
	return fmt.Errorf("observe: observer closed: %w", context.Canceled)
}

func isNonRetryableObserveError(err error) bool {
	return errors.Is(err, privacy.ErrCaptureBlockedSensitive) ||
		errors.Is(err, privacy.ErrSelfPollutedCapture) ||
		errors.Is(err, privacy.ErrExclusionFailed) ||
		errors.Is(err, privacy.ErrNoAuthorizedDisplay) ||
		errors.Is(err, privacy.ErrShareDisabled) ||
		errors.Is(err, privacy.ErrSingleWindowUnsupported)
}

func (o *Observer) captureInternal(ctx context.Context, req ports.CaptureRequest) (domain.ObservationSnapshot, privacy.SelfPollutionResult, privacy.ExclusionState, captureStageTimings, error) {
	var timings captureStageTimings
	if err := ctx.Err(); err != nil {
		return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, timings, err
	}
	if o.closing.Load() {
		return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, timings, errObserverClosed()
	}
	if strings.TrimSpace(req.SingleWindowID) != "" || req.ShareMode == domain.ShareSingleWindow {
		return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, timings, privacy.ErrSingleWindowUnsupported
	}
	if req.ShareMode == domain.ShareDisabled {
		return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, timings, privacy.ErrShareDisabled
	}

	obsBudgetDeadline := time.Now().Add(o.captureTimeout)
	obsRetries := 0
	var (
		lastSnap    domain.ObservationSnapshot
		lastScan    privacy.SelfPollutionResult
		lastExcl    = privacy.ExclusionUnknown
		lastTimings captureStageTimings
		lastErr     error
	)

	for {
		if err := ctx.Err(); err != nil {
			return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, lastTimings, err
		}
		if o.closing.Load() {
			return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, lastTimings, errObserverClosed()
		}

		o.capMu.Lock()
		if err := ctx.Err(); err != nil {
			o.capMu.Unlock()
			return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, lastTimings, err
		}
		if o.closing.Load() {
			o.capMu.Unlock()
			return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, lastTimings, errObserverClosed()
		}
		// Recompute remaining budget after acquiring capMu so mutex wait never starts an attempt with a stale timeout.
		attemptTimeout := time.Until(obsBudgetDeadline)
		if attemptTimeout <= 0 {
			o.capMu.Unlock()
			if lastErr != nil {
				return lastSnap, lastScan, lastExcl, lastTimings, lastErr
			}
			return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, lastTimings, ErrCaptureTimeout
		}
		snap, scan, excl, attemptTimings, capTimedOut, err := o.captureAttemptWithTimeout(ctx, req, attemptTimeout)
		o.capMu.Unlock()

		if err == nil {
			o.warmCaptureDone.Store(true)
			return snap, scan, excl, attemptTimings, nil
		}
		if isNonRetryableObserveError(err) {
			return snap, scan, excl, attemptTimings, err
		}
		if errors.Is(err, ErrObservationChanged) {
			if cErr := ctx.Err(); cErr != nil {
				return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, attemptTimings, cErr
			}
			if o.closing.Load() {
				return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, attemptTimings, errObserverClosed()
			}
			if obsRetries >= len(observationChangedBackoffs) {
				return snap, scan, excl, attemptTimings, err
			}
			delay := observationChangedBackoffs[obsRetries]
			if time.Until(obsBudgetDeadline) <= delay {
				return snap, scan, excl, attemptTimings, err
			}
			if d, ok := ctx.Deadline(); ok && time.Until(d) <= delay {
				return snap, scan, excl, attemptTimings, err
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, attemptTimings, ctx.Err()
			case <-o.closeCh:
				timer.Stop()
				return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, attemptTimings, errObserverClosed()
			case <-timer.C:
			}
			obsRetries++
			lastSnap, lastScan, lastExcl, lastTimings, lastErr = snap, scan, excl, attemptTimings, err
			continue
		}

		isColdTimeout := errors.Is(err, context.DeadlineExceeded) || (errors.Is(err, ErrCaptureTimeout) && capTimedOut)
		if obsRetries == 0 && !o.warmCaptureDone.Load() && ctx.Err() == nil && !o.closing.Load() && isColdTimeout && o.coldRetryUsed.CompareAndSwap(false, true) {
			// Reset the per-capture deadline strictly for the single cold-start timeout retry.
			obsBudgetDeadline = time.Now().Add(o.captureTimeout)
			lastSnap, lastScan, lastExcl, lastTimings, lastErr = snap, scan, excl, attemptTimings, err
			continue
		}
		return snap, scan, excl, attemptTimings, err
	}
}

func (o *Observer) captureAttemptWithTimeout(ctx context.Context, req ports.CaptureRequest, timeout time.Duration) (domain.ObservationSnapshot, privacy.SelfPollutionResult, privacy.ExclusionState, captureStageTimings, bool, error) {
	var timings captureStageTimings
	capCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Record capture timestamp at the START of observation so freshness is never overestimated.
	captureStartedAt := time.Now()

	displaysBefore, err := o.backend.Displays(capCtx)
	if err != nil {
		return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, timings, errors.Is(capCtx.Err(), context.DeadlineExceeded), err
	}
	if len(displaysBefore) == 0 {
		return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, timings, false, privacy.ErrNoAuthorizedDisplay
	}
	dispRevBefore := o.updateTopologyRevision(displaysBefore)

	exclRevBefore := o.excludeRev.Load()
	excludePIDs := o.currentExcludePIDs()
	winBefore, modalBefore, err := o.backend.ActiveWindow(capCtx, excludePIDs)
	if err != nil {
		return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, timings, errors.Is(capCtx.Err(), context.DeadlineExceeded), err
	}
	pol := o.privacySnapshot()
	winBefore.SensitiveApp = winBefore.SensitiveApp || pol.IsSensitiveWindow(winBefore)
	if modalBefore != nil {
		mc := *modalBefore
		mc.SensitiveApp = mc.SensitiveApp || pol.IsSensitiveWindow(mc)
		modalBefore = &mc
	}
	targetRevBefore := o.updateTargetRevision(winBefore, modalBefore)
	allowSensitive := o.allowSensitiveCapture.Load()

	// Short-circuit BEFORE touching raw screen pixels if foreground or modal target is sensitive
	// (or, in full_auto VM mode, strictly on OS lockscreens).
	blockedBefore := winBefore.IsSecureInput || winBefore.SensitiveApp ||
		(modalBefore != nil && (modalBefore.IsSecureInput || modalBefore.SensitiveApp))
	if allowSensitive {
		blockedBefore = isLockscreenWindow(winBefore) || (modalBefore != nil && isLockscreenWindow(*modalBefore))
	}
	if blockedBefore {
		return domain.ObservationSnapshot{
			SessionID:       req.SessionID,
			Epoch:           req.Epoch,
			DisplayRevision: dispRevBefore,
			TargetRevision:  targetRevBefore,
			CapturedAt:      captureStartedAt,
			ActiveWindow:    winBefore,
			TopModalWindow:  modalBefore,
		}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, timings, false, privacy.ErrCaptureBlockedSensitive
	}

	activeDispID := o.backend.ActiveDisplayID(capCtx, displaysBefore, winBefore)
	targetDisplays, err := privacy.SelectAuthorizedDisplays(req, displaysBefore, activeDispID)
	if err != nil {
		return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, timings, false, err
	}

	sensitiveClassifier := pol.IsSensitiveWindow
	if allowSensitive {
		sensitiveClassifier = func(domain.WindowIdentity) bool { return false }
	}
	tCap := time.Now()
	rawFrames, err := o.backend.CaptureDisplays(capCtx, targetDisplays, excludePIDs, o.excludeWindowIDs, sensitiveClassifier)
	timings.backendCapture = time.Since(tCap)
	if err != nil {
		excl := privacy.ExclusionUnknown
		if errors.Is(err, privacy.ErrExclusionFailed) || errors.Is(err, privacy.ErrSelfPollutedCapture) {
			excl = privacy.ExclusionFailed
		}
		return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, excl, timings, errors.Is(capCtx.Err(), context.DeadlineExceeded), err
	}

	// Post-capture consistency re-verification (eliminates TOCTOU if foreground switched to a
	// sensitive window or display topology changed while pixels were being captured).
	displaysAfter, err := o.backend.Displays(capCtx)
	if err != nil {
		return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, timings, errors.Is(capCtx.Err(), context.DeadlineExceeded), err
	}
	if o.updateTopologyRevision(displaysAfter) != dispRevBefore {
		return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, timings, false, ErrObservationChanged
	}
	winAfter, modalAfter, err := o.backend.ActiveWindow(capCtx, excludePIDs)
	if err != nil {
		return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, timings, errors.Is(capCtx.Err(), context.DeadlineExceeded), err
	}
	winAfter.SensitiveApp = winAfter.SensitiveApp || pol.IsSensitiveWindow(winAfter)
	if modalAfter != nil {
		mc := *modalAfter
		mc.SensitiveApp = mc.SensitiveApp || pol.IsSensitiveWindow(mc)
		modalAfter = &mc
	}
	blockedAfter := winAfter.IsSecureInput || winAfter.SensitiveApp ||
		(modalAfter != nil && (modalAfter.IsSecureInput || modalAfter.SensitiveApp))
	if allowSensitive {
		blockedAfter = isLockscreenWindow(winAfter) || (modalAfter != nil && isLockscreenWindow(*modalAfter))
	}
	if blockedAfter {
		o.updateTargetRevision(winAfter, modalAfter)
		return domain.ObservationSnapshot{
			SessionID:       req.SessionID,
			Epoch:           req.Epoch,
			DisplayRevision: dispRevBefore,
			TargetRevision:  o.targetRev.Load(),
			CapturedAt:      captureStartedAt,
			ActiveWindow:    winAfter,
			TopModalWindow:  modalAfter,
		}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, timings, false, privacy.ErrCaptureBlockedSensitive
	}
	if o.excludeRev.Load() != exclRevBefore {
		return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, timings, false, ErrObservationChanged
	}
	if o.updateTargetRevision(winAfter, modalAfter) != targetRevBefore {
		return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionUnknown, timings, false, ErrObservationChanged
	}

	// Verify backend returned ONLY requested displays (prevent unauthorized extra frames) and track worst exclusion state.
	reqIDs := make(map[string]struct{}, len(targetDisplays))
	for _, td := range targetDisplays {
		reqIDs[td.ID] = struct{}{}
	}
	aggExclusion := privacy.ExclusionUnknown
	for i := range rawFrames {
		if _, allowed := reqIDs[rawFrames[i].Display.ID]; !allowed {
			return domain.ObservationSnapshot{}, privacy.SelfPollutionResult{}, privacy.ExclusionFailed, timings, false, privacy.ErrNoAuthorizedDisplay
		}
		if rawFrames[i].Display.ID == activeDispID {
			rawFrames[i].IsActiveDisplay = true
		}
		if allowSensitive {
			rawFrames[i].SensitiveRegions = nil
		}
		aggExclusion = combineExclusionState(aggExclusion, rawFrames[i].Exclusion)
	}

	composeWin := winBefore
	composeModal := modalBefore
	if allowSensitive {
		// Neutralize sensitive classification solely for privacy.FilterAndCompose so password/UAC/admin
		// dialogs are neither blocked nor black-masked inside full_auto VMs, while preserving real metadata.
		composeWin.AppID = "vm.full_auto.capture"
		composeWin.Title = ""
		composeWin.SensitiveApp = false
		composeWin.IsSecureInput = false
		if modalBefore != nil {
			mc := *modalBefore
			mc.AppID = "vm.full_auto.capture"
			mc.Title = ""
			mc.SensitiveApp = false
			mc.IsSecureInput = false
			composeModal = &mc
		}
	}

	tPriv := time.Now()
	snap, scan, err := pol.FilterAndCompose(
		req,
		dispRevBefore,
		targetRevBefore,
		composeWin,
		composeModal,
		rawFrames,
		captureStartedAt,
	)
	timings.privacyCompose = time.Since(tPriv)
	if err == nil && allowSensitive && snap.ActiveWindow.WindowID != "off-display" {
		snap.ActiveWindow = winBefore
		snap.TopModalWindow = modalBefore
	}
	if err != nil {
		return snap, scan, aggExclusion, timings, false, err
	}
	return snap, scan, aggExclusion, timings, false, nil
}

func combineExclusionState(cur, next privacy.ExclusionState) privacy.ExclusionState {
	if cur == privacy.ExclusionFailed || next == privacy.ExclusionFailed {
		return privacy.ExclusionFailed
	}
	if cur == privacy.ExclusionUnknown {
		return next
	}
	if next == privacy.ExclusionFallbackMasked || cur == privacy.ExclusionFallbackMasked {
		return privacy.ExclusionFallbackMasked
	}
	if next == privacy.ExclusionConfigured || cur == privacy.ExclusionConfigured {
		return privacy.ExclusionConfigured
	}
	if next == privacy.ExclusionVerified && cur == privacy.ExclusionVerified {
		return privacy.ExclusionVerified
	}
	return privacy.ExclusionUnknown
}

func redactWindowSummary(w domain.WindowIdentity) RedactedWindowSummary {
	return RedactedWindowSummary{
		WindowID:      w.WindowID,
		PID:           w.PID,
		HasStartTime:  w.ProcessStartUnixNano > 0,
		AppID:         w.AppID,
		HasTitle:      w.Title != "",
		TitleLen:      len(w.Title),
		Integrity:     w.Integrity,
		IsModal:       w.IsModal,
		IsSecureInput: w.IsSecureInput,
		SensitiveApp:  w.SensitiveApp,
	}
}

func (o *Observer) mergedExcludePIDs(extra int) []int {
	cur := o.currentExcludePIDs()
	if extra <= 0 || slices.Contains(cur, extra) {
		return cur
	}
	return append(cur, extra)
}

func (o *Observer) updateTopologyRevision(displays []domain.DisplayInfo) uint64 {
	// Sort a copy by DisplayID so OS enumeration order changes do not spuriously bump DisplayRevision.
	sorted := slices.Clone(displays)
	slices.SortFunc(sorted, func(a, b domain.DisplayInfo) int {
		return strings.Compare(a.ID, b.ID)
	})

	h := sha256.New()
	for _, d := range sorted {
		fmt.Fprintf(h, "%s|%t|%.2f,%.2f,%.2f,%.2f|%.2f,%.2f,%.2f,%.2f|%.4f|%d;",
			d.ID, d.IsPrimary,
			d.PhysicalBounds.X, d.PhysicalBounds.Y, d.PhysicalBounds.Width, d.PhysicalBounds.Height,
			d.LogicalBounds.X, d.LogicalBounds.Y, d.LogicalBounds.Width, d.LogicalBounds.Height,
			d.ScaleFactor, d.RotationDegrees)
	}
	sum := hex.EncodeToString(h.Sum(nil))
	o.mu.Lock()
	if o.lastTopoHash != "" && o.lastTopoHash != sum {
		o.displayRev.Add(1)
	}
	o.lastTopoHash = sum
	rev := o.displayRev.Load()
	o.mu.Unlock()
	return rev
}

func (o *Observer) updateTargetRevision(win domain.WindowIdentity, modal *domain.WindowIdentity) uint64 {
	modalKey := "none"
	if modal != nil {
		modalKey = fmt.Sprintf("%s|%d|%d|%t|%t",
			modal.WindowID, modal.PID, modal.ProcessStartUnixNano, modal.IsModal, modal.SensitiveApp)
	}
	sum := fmt.Sprintf("%s|%d|%d|%s|%.1f,%.1f,%.1f,%.1f|%t|%t|%d|%s",
		win.WindowID, win.PID, win.ProcessStartUnixNano, win.AppID,
		win.Bounds.X, win.Bounds.Y, win.Bounds.Width, win.Bounds.Height,
		win.IsSecureInput, win.SensitiveApp, win.Integrity, modalKey)
	o.mu.Lock()
	if o.lastTargetHash != "" && o.lastTargetHash != sum {
		o.targetRev.Add(1)
	}
	o.lastTargetHash = sum
	rev := o.targetRev.Load()
	o.mu.Unlock()
	return rev
}

// resolveDesktopActiveDisplayID resolves a fallback display when the OS reports only the desktop
// (no foreground non-excluded application window) and input is neither secure nor sensitive.
// Caller authorization checks in privacy.SelectAuthorizedDisplays still enforce AuthorizedDisplayIDs strictly.
func resolveDesktopActiveDisplayID(displays []domain.DisplayInfo, win domain.WindowIdentity) string {
	if win.WindowID != "desktop" || win.IsSecureInput || win.SensitiveApp || len(displays) == 0 {
		return ""
	}
	for _, d := range displays {
		if d.IsPrimary {
			return d.ID
		}
	}
	return displays[0].ID
}

// matchDisplayByLogicalBounds resolves display ownership strictly in logical coordinate space
// without mixing logical and physical rectangles (preventing Retina + external display overlap bugs).
func matchDisplayByLogicalBounds(displays []domain.DisplayInfo, win domain.WindowIdentity) string {
	if !win.Bounds.Valid() {
		return ""
	}
	center := domain.Point{
		X: win.Bounds.X + win.Bounds.Width/2.0,
		Y: win.Bounds.Y + win.Bounds.Height/2.0,
	}
	for _, d := range displays {
		if d.LogicalBounds.Valid() && d.LogicalBounds.Contains(center) {
			return d.ID
		}
	}
	// If window center falls in a layout dead-zone between displays, choose display with largest intersection area.
	return largestIntersectionDisplay(displays, win.Bounds, true)
}

func matchDisplayByPhysicalBounds(displays []domain.DisplayInfo, win domain.WindowIdentity) string {
	if !win.Bounds.Valid() {
		return ""
	}
	center := domain.Point{
		X: win.Bounds.X + win.Bounds.Width/2.0,
		Y: win.Bounds.Y + win.Bounds.Height/2.0,
	}
	for _, d := range displays {
		if d.PhysicalBounds.Valid() && d.PhysicalBounds.Contains(center) {
			return d.ID
		}
	}
	return largestIntersectionDisplay(displays, win.Bounds, false)
}

func largestIntersectionDisplay(displays []domain.DisplayInfo, winBounds domain.Rect, useLogical bool) string {
	bestID := ""
	bestArea := 0.0
	for _, d := range displays {
		r := d.PhysicalBounds
		if useLogical {
			r = d.LogicalBounds
		}
		if !r.Valid() {
			continue
		}
		x0 := max(winBounds.X, r.X)
		y0 := max(winBounds.Y, r.Y)
		x1 := min(winBounds.X+winBounds.Width, r.X+r.Width)
		y1 := min(winBounds.Y+winBounds.Height, r.Y+r.Height)
		if x1 > x0 && y1 > y0 {
			area := (x1 - x0) * (y1 - y0)
			if area > bestArea {
				bestArea = area
				bestID = d.ID
			}
		}
	}
	return bestID
}
