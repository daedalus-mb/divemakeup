package ipc

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	maxAllowedSkew               = 5 * time.Minute
	defaultMaxSkew               = 30 * time.Second
	maxPrincipalIDBytes          = 128
	maxMessageTypeBytes          = 64
	maxPayloadBytes              = 1 << 20 // 1 MiB
	defaultMaxNoncesPerPrincipal = 4096
	defaultMaxTotalNonces        = 65536
)

var (
	ErrUnknownPrincipal       = errors.New("ipc: unknown principal")
	ErrPrincipalAlreadyActive = errors.New("ipc: principal ID already active (must revoke before re-registering)")
	ErrInvalidPeer            = errors.New("ipc: invalid peer identity metadata")
	ErrPeerMismatch           = errors.New("ipc: verified OS peer does not match registered principal")
	ErrInvalidSignature       = errors.New("ipc: invalid message HMAC signature or envelope bounds")
	ErrReplayDetected         = errors.New("ipc: replayed nonce detected")
	ErrReplayCapacityExceeded = errors.New("ipc: replay cache capacity exceeded")
	ErrTimestampOutOfSkew     = errors.New("ipc: message timestamp outside allowed skew window")
	ErrForbiddenRole          = errors.New("ipc: principal role not permitted for this message type")
)

const (
	MsgActionProposal       = "action.proposal"
	MsgActionResult         = "action.result"
	MsgCancelAction         = "action.cancel"
	MsgApprovalDecision     = "approval.decision"
	MsgApprovalChallenge    = "approval.challenge"
	MsgApprovalSubscribe    = "approval.subscribe"
	MsgApprovalWindowBounds = "approval.window_bounds"
	MsgLeaseAcquire         = "lease.acquire"
	MsgLeaseRelease         = "lease.release"
	MsgEmergencyStop        = "emergency.stop"
	MsgBrokerStatus         = "broker.status"
	MsgBrokerShutdown       = "broker.shutdown"
	MsgBrokerObserve        = "broker.observe"
	MsgSetApprovalTier      = "broker.set_approval_tier"
	MsgSetWindowLock        = "broker.set_window_lock"
	MsgProvisionPeer        = "peer.provision"
	MsgTaskList             = "task.list"
	MsgTaskSteps            = "task.steps"
	MsgTaskCreate           = "task.create"
	MsgTaskClaim            = "task.claim"
	MsgTaskUpdateStatus     = "task.update_status"
	MsgStepRecordPending    = "step.record_pending"
	MsgStepFinalize         = "step.finalize"
	MsgVFSRead              = "vfs.read"
	MsgVFSPatch             = "vfs.patch"
	MsgDataClear            = "data.clear"
	MsgUserIntent           = "user.intent"
	MsgCLIBridge            = "cli.bridge"
	MsgSupervisorPing       = "supervisor.ping"
)

// PeerIdentity describes OS-verified binary metadata recorded by the broker when minting a session key.
type PeerIdentity struct {
	BinaryPath string
	CodeSignID string // macOS TeamID/CDHash or Windows MSIX PackageFamilyName / thumbprint
	PID        int
}

// VerifiedPrincipal is the sanitized authoritative identity returned after successful IPC authentication.
// It intentionally NEVER exposes session secret material.
type VerifiedPrincipal struct {
	PrincipalID string
	Role        domain.PrincipalRole
	Peer        PeerIdentity
	InstanceGen uint64
	IssuedAt    time.Time
}

type nonceEntry struct {
	nonce  [16]byte
	seenAt time.Time
}

type principalRecord struct {
	id                string
	role              domain.PrincipalRole
	peer              PeerIdentity
	secret            []byte
	instanceGen       uint64
	issuedAt          time.Time
	firstAuthDeadline time.Time
	boundConnID       string
	nonces            map[[16]byte]time.Time
	queue             []nonceEntry
}

// Envelope is a strongly authenticated, replay-protected local IPC message.
type Envelope struct {
	PrincipalID     string
	RequestID       string `json:"request_id,omitempty"`
	NonceHex        string
	TimestampUnixMs int64
	MessageType     string
	Payload         []byte
	SignatureHex    string
}

// Authenticator enforces per-instance secrets, HMAC-SHA256 integrity, bounded per-principal
// anti-replay windows, peer binding, and strict role separation.
type Authenticator struct {
	mu                    sync.Mutex
	principals            map[string]*principalRecord
	nextInstanceGen       uint64
	totalNonces           int
	maxSkew               time.Duration
	maxNoncesPerPrincipal int
	maxTotalNonces        int
	nowFn                 func() time.Time
}

// NewAuthenticator creates an IPC authenticator with bounded anti-replay protection.
// maxSkew is clamped to (0, 5m] to prevent duration overflow in retention window calculations.
func NewAuthenticator(maxSkew time.Duration) *Authenticator {
	if maxSkew <= 0 {
		maxSkew = defaultMaxSkew
	}
	if maxSkew > maxAllowedSkew {
		maxSkew = maxAllowedSkew
	}
	return &Authenticator{
		principals:            make(map[string]*principalRecord),
		maxSkew:               maxSkew,
		maxNoncesPerPrincipal: defaultMaxNoncesPerPrincipal,
		maxTotalNonces:        defaultMaxTotalNonces,
		nowFn:                 time.Now,
	}
}

// RegisterPrincipal mints a fresh 32-byte random session secret for one verified process instance.
// Re-registering an already active principalID is rejected to prevent silent lease/session takeover.
func (a *Authenticator) RegisterPrincipal(principalID string, role domain.PrincipalRole, peer PeerIdentity) ([]byte, error) {
	return a.RegisterPrincipalWithTTL(principalID, role, peer, 0)
}

// RegisterPrincipalWithTTL mints a fresh 32-byte random session secret with a server-enforced
// first-authentication deadline so expired unconsumed tickets are automatically revoked (Codex P1-03).
func (a *Authenticator) RegisterPrincipalWithTTL(principalID string, role domain.PrincipalRole, peer PeerIdentity, firstAuthTTL time.Duration) ([]byte, error) {
	if principalID == "" || len(principalID) > maxPrincipalIDBytes {
		return nil, errors.New("ipc: valid principalID required")
	}
	if !validPrincipalRole(role) {
		return nil, fmt.Errorf("ipc: invalid principal role %q", role)
	}
	if peer.PID <= 0 || peer.BinaryPath == "" {
		return nil, ErrInvalidPeer
	}

	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("ipc: generate secret: %w", err)
	}

	now := a.nowFn()
	var deadline time.Time
	if firstAuthTTL > 0 {
		deadline = now.Add(firstAuthTTL)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if _, exists := a.principals[principalID]; exists {
		clear(secret)
		return nil, ErrPrincipalAlreadyActive
	}
	a.nextInstanceGen++
	a.principals[principalID] = &principalRecord{
		id:                principalID,
		role:              role,
		peer:              peer,
		secret:            secret,
		instanceGen:       a.nextInstanceGen,
		issuedAt:          now.UTC(),
		firstAuthDeadline: deadline,
		nonces:            make(map[[16]byte]time.Time),
	}

	return bytes.Clone(secret), nil
}

// RegisterPrincipalWithSecret registers one verified process instance using an out-of-band
// CSPRNG secret (e.g. inherited anonymous bootstrap pipe from dive-launcher — Codex P0-1).
func (a *Authenticator) RegisterPrincipalWithSecret(principalID string, role domain.PrincipalRole, peer PeerIdentity, secret []byte) error {
	if principalID == "" || len(principalID) > maxPrincipalIDBytes {
		return errors.New("ipc: valid principalID required")
	}
	if !validPrincipalRole(role) {
		return fmt.Errorf("ipc: invalid principal role %q", role)
	}
	if peer.PID <= 0 || peer.BinaryPath == "" {
		return ErrInvalidPeer
	}
	if len(secret) < 32 {
		return errors.New("ipc: >=32-byte secret required")
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if _, exists := a.principals[principalID]; exists {
		return ErrPrincipalAlreadyActive
	}
	a.nextInstanceGen++
	a.principals[principalID] = &principalRecord{
		id:          principalID,
		role:        role,
		peer:        peer,
		secret:      bytes.Clone(secret),
		instanceGen: a.nextInstanceGen,
		issuedAt:    a.nowFn().UTC(),
		nonces:      make(map[[16]byte]time.Time),
	}
	return nil
}

// RevokePrincipal immediately invalidates a disconnected or replaced process instance
// and releases its replay tracking memory.
func (a *Authenticator) RevokePrincipal(principalID string) {
	a.mu.Lock()
	if rec, ok := a.principals[principalID]; ok {
		a.totalNonces -= len(rec.nonces)
		if a.totalNonces < 0 {
			a.totalNonces = 0
		}
		clear(rec.secret)
		delete(a.principals, principalID)
	}
	a.mu.Unlock()
}

// Sign constructs a replay-protected signed Envelope using the peer's session secret.
// The payload slice is defensively cloned so caller mutations cannot tamper with the envelope.
func Sign(principalID string, secret []byte, msgType string, payload []byte, now time.Time) (Envelope, error) {
	return SignRequest(principalID, "", secret, msgType, payload, now)
}

// SignRequest constructs a replay-protected signed Envelope cryptographically binding RequestID (Codex P1-04).
func SignRequest(principalID, requestID string, secret []byte, msgType string, payload []byte, now time.Time) (Envelope, error) {
	if principalID == "" || len(principalID) > maxPrincipalIDBytes || len(secret) < 32 {
		return Envelope{}, errors.New("ipc: invalid signing credentials")
	}
	if len(requestID) > maxPrincipalIDBytes {
		return Envelope{}, errors.New("ipc: invalid request ID")
	}
	if msgType == "" || len(msgType) > maxMessageTypeBytes {
		return Envelope{}, errors.New("ipc: invalid message type")
	}
	if len(payload) > maxPayloadBytes {
		return Envelope{}, errors.New("ipc: payload exceeds maximum size")
	}
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return Envelope{}, fmt.Errorf("ipc: generate nonce: %w", err)
	}
	env := Envelope{
		PrincipalID:     principalID,
		RequestID:       requestID,
		NonceHex:        hex.EncodeToString(nonce),
		TimestampUnixMs: now.UTC().UnixMilli(),
		MessageType:     msgType,
		Payload:         bytes.Clone(payload),
	}
	env.SignatureHex = hex.EncodeToString(computeMAC(secret, env))
	return env, nil
}

// Verify checks envelope bounds, principal registration, timestamp skew, HMAC integrity,
// role authorization, and bounded per-principal nonce uniqueness.
func (a *Authenticator) Verify(env Envelope) (VerifiedPrincipal, error) {
	return a.verifyInternal(env, nil, "")
}

// VerifyWithPeer performs all Verify checks AND confirms that the OS-verified transport peer
// matches the registered principal instance (PID, binary path, code-sign identity).
func (a *Authenticator) VerifyWithPeer(env Envelope, actualPeer PeerIdentity) (VerifiedPrincipal, error) {
	return a.verifyInternal(env, &actualPeer, "")
}

// VerifyWithPeerAndConn performs all VerifyWithPeer checks AND enforces server-side one-shot
// first-authentication TTL plus single-connection binding per registered principal (Codex P1-03).
func (a *Authenticator) VerifyWithPeerAndConn(env Envelope, actualPeer PeerIdentity, connID string) (VerifiedPrincipal, error) {
	return a.verifyInternal(env, &actualPeer, connID)
}

func (a *Authenticator) verifyInternal(env Envelope, actualPeer *PeerIdentity, connID string) (VerifiedPrincipal, error) {
	// Fast fail on envelope field bounds before touching locks or HMAC.
	if env.PrincipalID == "" || len(env.PrincipalID) > maxPrincipalIDBytes ||
		len(env.RequestID) > maxPrincipalIDBytes ||
		env.MessageType == "" || len(env.MessageType) > maxMessageTypeBytes ||
		len(env.NonceHex) != 32 || len(env.SignatureHex) != 64 ||
		len(env.Payload) > maxPayloadBytes {
		return VerifiedPrincipal{}, ErrInvalidSignature
	}

	var nonce [16]byte
	if n, err := hex.Decode(nonce[:], []byte(env.NonceHex)); err != nil || n != 16 {
		return VerifiedPrincipal{}, ErrInvalidSignature
	}
	sigBytes, err := hex.DecodeString(env.SignatureHex)
	if err != nil || len(sigBytes) != sha256.Size {
		return VerifiedPrincipal{}, ErrInvalidSignature
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	rec, ok := a.principals[env.PrincipalID]
	if !ok {
		return VerifiedPrincipal{}, ErrUnknownPrincipal
	}
	now := a.nowFn()
	// Server-enforced first-auth ticket TTL (Codex P1-03): revoke and wipe unused expired credentials.
	if rec.boundConnID == "" && !rec.firstAuthDeadline.IsZero() && now.After(rec.firstAuthDeadline) {
		a.totalNonces -= len(rec.nonces)
		if a.totalNonces < 0 {
			a.totalNonces = 0
		}
		clear(rec.secret)
		delete(a.principals, env.PrincipalID)
		return VerifiedPrincipal{}, ErrTicketExpired
	}
	// Single-connection binding per one-shot principal (Codex P1-03).
	if connID != "" && rec.boundConnID != "" && rec.boundConnID != connID {
		return VerifiedPrincipal{}, ErrPrincipalAlreadyActive
	}
	if actualPeer != nil && !peersMatch(rec.peer, *actualPeer) {
		return VerifiedPrincipal{}, ErrPeerMismatch
	}

	nowUTC := now.UTC()
	msgTime := time.UnixMilli(env.TimestampUnixMs).UTC()
	if nowUTC.Sub(msgTime).Abs() > a.maxSkew {
		return VerifiedPrincipal{}, ErrTimestampOutOfSkew
	}

	expected := computeMAC(rec.secret, env)
	if !hmac.Equal(sigBytes, expected) {
		return VerifiedPrincipal{}, ErrInvalidSignature
	}

	// Verify role permission BEFORE mutating replay state so unauthorized message types
	// cannot pollute the replay cache.
	if !roleAllowsMessage(rec.role, env.MessageType) {
		return VerifiedPrincipal{}, fmt.Errorf("%w: role %s cannot send %s", ErrForbiddenRole, rec.role, env.MessageType)
	}

	// Amortized O(1) eviction of expired nonces for this principal using monotonic timestamps.
	cutoff := now.Add(-2 * a.maxSkew)
	a.prunePrincipalLocked(rec, cutoff)

	if _, dup := rec.nonces[nonce]; dup {
		return VerifiedPrincipal{}, ErrReplayDetected
	}
	if len(rec.nonces) >= a.maxNoncesPerPrincipal || a.totalNonces >= a.maxTotalNonces {
		return VerifiedPrincipal{}, ErrReplayCapacityExceeded
	}
	rec.nonces[nonce] = now
	rec.queue = append(rec.queue, nonceEntry{nonce: nonce, seenAt: now})
	a.totalNonces++
	if connID != "" && rec.boundConnID == "" {
		rec.boundConnID = connID
	}

	return VerifiedPrincipal{
		PrincipalID: rec.id,
		Role:        rec.role,
		Peer:        rec.peer,
		InstanceGen: rec.instanceGen,
		IssuedAt:    rec.issuedAt,
	}, nil
}

func (a *Authenticator) prunePrincipalLocked(rec *principalRecord, cutoff time.Time) {
	drop := 0
	for drop < len(rec.queue) && rec.queue[drop].seenAt.Before(cutoff) {
		entry := rec.queue[drop]
		if cur, ok := rec.nonces[entry.nonce]; ok && cur.Equal(entry.seenAt) {
			delete(rec.nonces, entry.nonce)
			a.totalNonces--
			if a.totalNonces < 0 {
				a.totalNonces = 0
			}
		}
		drop++
	}
	if drop > 0 {
		remaining := copy(rec.queue, rec.queue[drop:])
		clear(rec.queue[remaining:])
		rec.queue = rec.queue[:remaining]
	}
}

func samePeerPath(a, b string) bool {
	ca := filepath.Clean(a)
	cb := filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func peersMatch(registered, actual PeerIdentity) bool {
	if registered.PID != actual.PID || !samePeerPath(registered.BinaryPath, actual.BinaryPath) {
		return false
	}
	if registered.CodeSignID != "" && registered.CodeSignID != actual.CodeSignID {
		return false
	}
	return true
}

func validPrincipalRole(role domain.PrincipalRole) bool {
	switch role {
	case domain.RoleUI, domain.RoleRuntime, domain.RoleMCP, domain.RoleApproval, domain.RoleSupervisor, domain.RoleLauncher:
		return true
	default:
		return false
	}
}

// SignResponse authenticates a server response bound to (principalID, requestID, reqNonceHex, msgType, ok, errMsg, payload)
// so local peers cannot replay, swap, or spoof readiness, ticket paths, or shutdown acks (Codex P1-04).
func (a *Authenticator) SignResponse(principalID, requestID, reqNonceHex, msgType string, ok bool, errMsg string, payload []byte) (string, error) {
	a.mu.Lock()
	rec, exists := a.principals[principalID]
	if !exists {
		a.mu.Unlock()
		return "", ErrUnknownPrincipal
	}
	secretCopy := bytes.Clone(rec.secret)
	a.mu.Unlock()
	defer clear(secretCopy)
	return hex.EncodeToString(computeResponseMAC(secretCopy, principalID, requestID, reqNonceHex, msgType, ok, errMsg, payload)), nil
}

// VerifyResponseMAC verifies a server-signed response frame against the client's session secret
// and exact originating request context (requestID, reqNonceHex, msgType).
func VerifyResponseMAC(secret []byte, principalID, requestID, reqNonceHex, msgType string, ok bool, errMsg string, payload []byte, sigHex string) error {
	if len(secret) < 32 || principalID == "" || requestID == "" || len(sigHex) != 64 {
		return ErrInvalidSignature
	}
	sigBytes, err := hex.DecodeString(sigHex)
	if err != nil || len(sigBytes) != sha256.Size {
		return ErrInvalidSignature
	}
	expected := computeResponseMAC(secret, principalID, requestID, reqNonceHex, msgType, ok, errMsg, payload)
	if !hmac.Equal(sigBytes, expected) {
		return ErrInvalidSignature
	}
	return nil
}

func computeResponseMAC(secret []byte, principalID, requestID, reqNonceHex, msgType string, ok bool, errMsg string, payload []byte) []byte {
	mac := hmac.New(sha256.New, secret)
	writeField(mac, []byte("divemakeup-ipc-resp-v2"))
	writeField(mac, []byte(principalID))
	writeField(mac, []byte(requestID))
	writeField(mac, []byte(reqNonceHex))
	writeField(mac, []byte(msgType))
	if ok {
		writeField(mac, []byte{1})
	} else {
		writeField(mac, []byte{0})
	}
	writeField(mac, []byte(errMsg))
	writeField(mac, payload)
	return mac.Sum(nil)
}

// SignForPrincipal signs a server-to-client message using the registered principal's session secret
// so isolated clients (such as cmd/dive-approval) can cryptographically authenticate broker pushes.
func (a *Authenticator) SignForPrincipal(principalID, msgType string, payload []byte) (Envelope, error) {
	a.mu.Lock()
	rec, ok := a.principals[principalID]
	if !ok {
		a.mu.Unlock()
		return Envelope{}, ErrUnknownPrincipal
	}
	secretCopy := bytes.Clone(rec.secret)
	now := a.nowFn()
	a.mu.Unlock()
	defer clear(secretCopy)
	return Sign(principalID, secretCopy, msgType, payload, now)
}

// VerifyEnvelopeWithSecret verifies a single broker-to-client envelope using the client's local session secret.
func VerifyEnvelopeWithSecret(secret []byte, env Envelope, now time.Time, maxSkew time.Duration) error {
	if len(secret) < 32 || env.PrincipalID == "" || len(env.PrincipalID) > maxPrincipalIDBytes ||
		env.MessageType == "" || len(env.MessageType) > maxMessageTypeBytes ||
		len(env.NonceHex) != 32 || len(env.SignatureHex) != 64 || len(env.Payload) > maxPayloadBytes {
		return ErrInvalidSignature
	}
	if maxSkew <= 0 || maxSkew > maxAllowedSkew {
		maxSkew = defaultMaxSkew
	}
	sigBytes, err := hex.DecodeString(env.SignatureHex)
	if err != nil || len(sigBytes) != sha256.Size {
		return ErrInvalidSignature
	}
	msgTime := time.UnixMilli(env.TimestampUnixMs).UTC()
	if now.UTC().Sub(msgTime).Abs() > maxSkew {
		return ErrTimestampOutOfSkew
	}
	expected := computeMAC(secret, env)
	if !hmac.Equal(sigBytes, expected) {
		return ErrInvalidSignature
	}
	return nil
}

func roleAllowsMessage(role domain.PrincipalRole, msgType string) bool {
	switch msgType {
	case MsgApprovalDecision, MsgApprovalSubscribe, MsgApprovalWindowBounds:
		// ONLY the isolated minimal approval process may subscribe to challenges, report its window bounds, or submit approval decisions.
		return role == domain.RoleApproval
	case MsgProvisionPeer, MsgBrokerShutdown, MsgSetApprovalTier, MsgSetWindowLock:
		// ONLY the verified parent launcher orchestrator may provision sibling peers, request graceful drain, switch approval tier, or toggle window lock.
		return role == domain.RoleLauncher
	case MsgBrokerObserve:
		// Read-only broker observation is permitted strictly for RoleMCP and RoleRuntime (never RoleUI, RoleApproval, or RoleSupervisor).
		return role == domain.RoleMCP || role == domain.RoleRuntime
	case MsgActionProposal, MsgActionResult, MsgCancelAction, MsgLeaseAcquire, MsgLeaseRelease:
		// Strict ADR-0003/0004 separation: ONLY RoleRuntime and RoleMCP may hold write leases, propose, poll action results, or cancel.
		return role == domain.RoleRuntime || role == domain.RoleMCP
	case MsgTaskList, MsgTaskSteps, MsgVFSRead:
		// Read-only task & VFS inspection permitted for RoleUI (Replay), RoleRuntime, and RoleMCP (with server ACLs).
		return role == domain.RoleRuntime || role == domain.RoleMCP || role == domain.RoleUI
	case MsgTaskCreate, MsgTaskClaim, MsgTaskUpdateStatus, MsgVFSPatch, MsgStepRecordPending, MsgStepFinalize:
		// Codex P0-3: RoleUI NEVER holds durable task or VFS write authority!
		return role == domain.RoleRuntime || role == domain.RoleMCP
	case MsgUserIntent:
		// Accepted exclusively by dive-launcher's local control server; SafetyBroker rejects MsgUserIntent.
		return role == domain.RoleUI
	case MsgDataClear:
		// User-confirmed scoped data cleanup (ADR-0004 v0.3.2): exclusively RoleUI, never automated proposers.
		return role == domain.RoleUI
	case MsgCLIBridge:
		// Read-only official CLI subscription bridge discovery/probe/turn/cancel (v0.7.0): exclusively RoleUI.
		return role == domain.RoleUI
	case MsgSupervisorPing:
		return role == domain.RoleSupervisor
	case MsgEmergencyStop:
		// Restrict broker-wide emergency stop strictly to human/watchdog/launcher control roles.
		return role == domain.RoleUI || role == domain.RoleApproval || role == domain.RoleSupervisor || role == domain.RoleLauncher
	case MsgBrokerStatus:
		return validPrincipalRole(role)
	default:
		return false
	}
}

func computeMAC(secret []byte, env Envelope) []byte {
	mac := hmac.New(sha256.New, secret)
	writeField(mac, []byte(env.PrincipalID))
	if env.RequestID != "" {
		writeField(mac, []byte(env.RequestID))
	}
	writeField(mac, []byte(env.NonceHex))
	var ts [8]byte
	binary.BigEndian.PutUint64(ts[:], uint64(env.TimestampUnixMs))
	writeField(mac, ts[:])
	writeField(mac, []byte(env.MessageType))
	writeField(mac, env.Payload)
	return mac.Sum(nil)
}

func writeField(h interface{ Write([]byte) (int, error) }, b []byte) {
	var ln [4]byte
	binary.BigEndian.PutUint32(ln[:], uint32(len(b)))
	_, _ = h.Write(ln[:])
	_, _ = h.Write(b)
}
