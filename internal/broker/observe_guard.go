package broker

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
	"github.com/web-casa/divemakeup/internal/privacy"
	"github.com/web-casa/divemakeup/internal/telemetry"
)

const (
	// ObserveTokenTTL bounds single-use observe-before-act tokens to 30 seconds.
	ObserveTokenTTL = 30 * time.Second
	// MaxActiveObserveTokens caps active observation tokens inside SafetyBroker to prevent unbounded growth.
	MaxActiveObserveTokens = 1024
	// DefaultObserveMaxEdge is the upper bound for optional MaxEdge downscaling on MsgBrokerObserve.
	maxObserveEdgePx = 2560
	minObserveEdgePx = 64
	// maxObserveJPEGBytes keeps base64-encoded JPEGs comfortably below IPC's 1 MiB frame ceiling.
	maxObserveJPEGBytes = 640 * 1024
)

var (
	ErrObserveTokenUnknown  = errors.New("broker: unknown observation token (divemakeup_observe required)")
	ErrObserveTokenUsed     = errors.New("broker: observation token already consumed (fresh observation required)")
	ErrObserveTokenExpired  = errors.New("broker: observation token expired (>30s TTL)")
	ErrObserveTokenStale    = errors.New("broker: observation token stale (epoch or display/target revision changed)")
	ErrObserveTokenCapacity = errors.New("broker: active observation token capacity exceeded (fail-closed)")
	ErrObserveTokenRedacted = errors.New("broker: observation was redacted or blocked; cannot execute blind MCP action")
	ErrObserveForbidden     = errors.New("broker: caller role not permitted for broker observe")
)

type observeTokenEntry struct {
	id               string
	principalID      string
	role             domain.PrincipalRole
	sessionID        string
	epoch            uint64
	displayRev       uint64
	targetRev        uint64
	issuedAt         time.Time
	consumed         bool
	unusableRedacted bool
}

// ObserveTokenStore holds SafetyBroker-authoritative, single-use, 30s observation tokens
// bound to (Principal.PrincipalID, Principal.Role, SessionID, Epoch, DisplayRevision, TargetRevision).
type ObserveTokenStore struct {
	mu      sync.Mutex
	ttl     time.Duration
	maxSize int
	nowFn   func() time.Time
	tokens  map[string]*observeTokenEntry
}

// NewObserveTokenStore constructs a bounded single-use observation token store.
func NewObserveTokenStore(ttl time.Duration, maxSize int, nowFn func() time.Time) *ObserveTokenStore {
	if ttl <= 0 {
		ttl = ObserveTokenTTL
	}
	if maxSize <= 0 {
		maxSize = MaxActiveObserveTokens
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return &ObserveTokenStore{
		ttl:     ttl,
		maxSize: maxSize,
		nowFn:   nowFn,
		tokens:  make(map[string]*observeTokenEntry),
	}
}

// Issue mints a fresh CSPRNG obs-<hex> token bound to the authoritative observation envelope.
func (s *ObserveTokenStore) Issue(principalID string, role domain.PrincipalRole, sessionID string, epoch, displayRev, targetRev uint64) (string, error) {
	return s.issueEntry(principalID, role, sessionID, epoch, displayRev, targetRev, false)
}

// IssueRedacted mints a non-consumable status-only obs-<hex> token for redacted/blocked observations
// so observe callers receive a clean response while Peek/Consume always fail closed.
func (s *ObserveTokenStore) IssueRedacted(principalID string, role domain.PrincipalRole, sessionID string, epoch, displayRev, targetRev uint64) (string, error) {
	return s.issueEntry(principalID, role, sessionID, epoch, displayRev, targetRev, true)
}

func (s *ObserveTokenStore) issueEntry(principalID string, role domain.PrincipalRole, sessionID string, epoch, displayRev, targetRev uint64, unusableRedacted bool) (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("broker: mint observe token: %w", err)
	}
	id := "obs-" + hex.EncodeToString(raw[:])
	now := s.nowFn()

	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.tokens {
		if v.consumed || now.Sub(v.issuedAt) > s.ttl {
			delete(s.tokens, k)
		}
	}
	if len(s.tokens) >= s.maxSize {
		return "", ErrObserveTokenCapacity
	}
	s.tokens[id] = &observeTokenEntry{
		id:               id,
		principalID:      strings.TrimSpace(principalID),
		role:             role,
		sessionID:        sessionID,
		epoch:            epoch,
		displayRev:       displayRev,
		targetRev:        targetRev,
		issuedAt:         now,
		unusableRedacted: unusableRedacted,
	}
	return id, nil
}

// Peek performs a non-consuming pre-flight check before triggering a live verifier capture.
func (s *ObserveTokenStore) Peek(obsID, principalID string, role domain.PrincipalRole, sessionID string, epoch uint64) error {
	obsID = strings.TrimSpace(obsID)
	if obsID == "" {
		return ErrObserveTokenUnknown
	}
	now := s.nowFn()

	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.tokens[obsID]
	if !ok {
		return ErrObserveTokenUnknown
	}
	if rec.consumed {
		return ErrObserveTokenUsed
	}
	if now.Sub(rec.issuedAt) > s.ttl {
		rec.consumed = true
		return ErrObserveTokenExpired
	}
	if rec.principalID != strings.TrimSpace(principalID) || rec.role != role || rec.sessionID != sessionID || rec.epoch != epoch {
		return ErrObserveTokenStale
	}
	if rec.unusableRedacted {
		return ErrObserveTokenRedacted
	}
	return nil
}

// Consume atomically validates TTL, single-use status, principal identity, role, session, epoch,
// display revision, target revision, and non-redacted state, marking the token consumed even on mismatch/expiry.
func (s *ObserveTokenStore) Consume(obsID, principalID string, role domain.PrincipalRole, sessionID string, epoch, displayRev, targetRev uint64) error {
	obsID = strings.TrimSpace(obsID)
	if obsID == "" {
		return ErrObserveTokenUnknown
	}
	now := s.nowFn()

	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.tokens[obsID]
	if !ok {
		return ErrObserveTokenUnknown
	}
	if rec.consumed {
		return ErrObserveTokenUsed
	}
	if now.Sub(rec.issuedAt) > s.ttl {
		rec.consumed = true
		return ErrObserveTokenExpired
	}
	if rec.principalID != strings.TrimSpace(principalID) ||
		rec.role != role ||
		rec.sessionID != sessionID ||
		rec.epoch != epoch ||
		rec.displayRev != displayRev ||
		rec.targetRev != targetRev {
		rec.consumed = true
		return ErrObserveTokenStale
	}
	if rec.unusableRedacted {
		rec.consumed = true
		return ErrObserveTokenRedacted
	}
	rec.consumed = true
	return nil
}

// Observe captures a sanitized, privacy-redacted observation snapshot and mints a single-use
// 30s obs-<hex> token bound to the caller's role, session, epoch, display revision, and target revision.
// Sensitive-window, SecureInput, lockscreen, and self-pollution redaction are ALWAYS enforced
// independently of full_auto mode.
func (b *SafetyBroker) Observe(ctx context.Context, caller ipc.VerifiedPrincipal, req ipc.BrokerObserveRequest) (ipc.BrokerObserveResponse, error) {
	if caller.Role != domain.RoleMCP && caller.Role != domain.RoleRuntime {
		return ipc.BrokerObserveResponse{}, ErrObserveForbidden
	}
	if b.draining.Load() {
		return ipc.BrokerObserveResponse{}, ErrBrokerDraining
	}
	if err := ctx.Err(); err != nil {
		return ipc.BrokerObserveResponse{}, err
	}

	epoch := b.epochs.Current()
	var snap domain.ObservationSnapshot
	var err error
	if b.observerFn != nil {
		snap, err = b.observerFn(ctx, req.IncludeImage, req.MaxEdge)
	} else {
		probe := domain.ActionProposal{
			SessionID:     b.sessionID,
			Epoch:         epoch,
			PrincipalID:   caller.PrincipalID,
			PrincipalRole: caller.Role,
			ObservationID: fmt.Sprintf("obs-probe-%d", b.nowFn().UnixNano()),
			Action:        domain.Action{Kind: domain.ActionRelease},
		}
		snap, err = b.verifier(ctx, probe)
	}

	var redacted bool
	var redactionReason string
	if err != nil {
		switch {
		case errors.Is(err, privacy.ErrCaptureBlockedSensitive):
			redacted = true
			redactionReason = "sensitive_window"
		case errors.Is(err, privacy.ErrSelfPollutedCapture):
			redacted = true
			redactionReason = "self_polluted"
		default:
			return ipc.BrokerObserveResponse{}, err
		}
	}

	if snap.Epoch != 0 {
		epoch = snap.Epoch
	}
	if !redacted {
		redacted, redactionReason = classifyObserveRedaction(snap)
	}

	if b.draining.Load() {
		return ipc.BrokerObserveResponse{}, ErrBrokerDraining
	}
	unusableRedacted := err != nil || redacted || strings.TrimSpace(snap.ActiveWindow.WindowID) == ""
	var tokenID string
	if unusableRedacted {
		tokenID, err = b.observeTokens.IssueRedacted(caller.PrincipalID, caller.Role, b.sessionID, epoch, snap.DisplayRevision, snap.TargetRevision)
	} else {
		tokenID, err = b.observeTokens.Issue(caller.PrincipalID, caller.Role, b.sessionID, epoch, snap.DisplayRevision, snap.TargetRevision)
	}
	if err != nil {
		return ipc.BrokerObserveResponse{}, err
	}

	appLabel := sanitizeBadgeString(snap.ActiveWindow.AppID, 128)
	resp := ipc.BrokerObserveResponse{
		ObservationID:   tokenID,
		SessionID:       b.sessionID,
		Epoch:           epoch,
		DisplayRevision: snap.DisplayRevision,
		TargetRevision:  snap.TargetRevision,
		ActiveWindowID:  sanitizeBadgeString(snap.ActiveWindow.WindowID, 128),
		ActiveWindowApp: appLabel,
		Redacted:        redacted,
		RedactionReason: redactionReason,
	}

	if redacted {
		resp.ActiveWindowTitle = "[REDACTED]"
		resp.JPEGBase64 = ""
		return resp, nil
	}

	resp.ActiveWindowTitle = sanitizeBadgeString(telemetry.RedactString(snap.ActiveWindow.Title), 256)
	if req.IncludeImage && len(snap.EncodedJPEG) > 0 {
		imgBytes := encodeBoundedObserveJPEG(snap.EncodedJPEG, req.MaxEdge)
		if len(imgBytes) > 0 && len(imgBytes) <= maxObserveJPEGBytes {
			resp.JPEGBase64 = base64.StdEncoding.EncodeToString(imgBytes)
		}
	}
	return resp, nil
}

func classifyObserveRedaction(snap domain.ObservationSnapshot) (bool, string) {
	if snap.SelfPolluted {
		return true, "self_polluted"
	}
	if isLockscreenWindow(snap.ActiveWindow) || (snap.TopModalWindow != nil && isLockscreenWindow(*snap.TopModalWindow)) {
		return true, "lockscreen"
	}
	if snap.ActiveWindow.IsSecureInput || (snap.TopModalWindow != nil && snap.TopModalWindow.IsSecureInput) {
		return true, "secure_input"
	}
	pol := privacy.DefaultPolicy()
	if snap.ActiveWindow.SensitiveApp || pol.IsSensitiveWindow(snap.ActiveWindow) {
		return true, "sensitive_window"
	}
	if snap.TopModalWindow != nil && (snap.TopModalWindow.SensitiveApp || pol.IsSensitiveWindow(*snap.TopModalWindow)) {
		return true, "sensitive_modal"
	}
	return false, ""
}

func encodeBoundedObserveJPEG(raw []byte, maxEdge int) []byte {
	if len(raw) == 0 {
		return nil
	}
	if maxEdge <= 0 && len(raw) <= maxObserveJPEGBytes {
		return raw
	}
	if maxEdge > maxObserveEdgePx {
		maxEdge = maxObserveEdgePx
	}
	if maxEdge > 0 && maxEdge < minObserveEdgePx {
		maxEdge = minObserveEdgePx
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil || img == nil {
		if len(raw) <= maxObserveJPEGBytes {
			return raw
		}
		return nil
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	if maxEdge > 0 && max(w, h) > maxEdge {
		img = downscaleImageNearest(img, maxEdge)
	} else if len(raw) <= maxObserveJPEGBytes {
		return raw
	}

	for _, q := range []int{78, 60, 45} {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err == nil && buf.Len() <= maxObserveJPEGBytes {
			return buf.Bytes()
		}
	}
	return nil
}

func downscaleImageNearest(src image.Image, maxEdge int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	longEdge := max(w, h)
	if longEdge <= maxEdge || maxEdge <= 0 {
		return src
	}
	scale := float64(maxEdge) / float64(longEdge)
	nw := max(1, int(math.Round(float64(w)*scale)))
	nh := max(1, int(math.Round(float64(h)*scale)))
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		sy := b.Min.Y + (y*h)/nh
		for x := 0; x < nw; x++ {
			sx := b.Min.X + (x*w)/nw
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}
