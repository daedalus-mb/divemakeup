package ipc

import (
	"bytes"
	"errors"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestAuthenticatorRoleSeparationAndAntiReplay(t *testing.T) {
	auth := NewAuthenticator(30 * time.Second)

	uiPeer := PeerIdentity{BinaryPath: "/Applications/Dive.app/Contents/MacOS/dive", CodeSignID: "TEAM.dive", PID: 100}
	appPeer := PeerIdentity{BinaryPath: "/Applications/Dive.app/Contents/MacOS/dive-approval", CodeSignID: "TEAM.approval", PID: 101}

	uiSecret, err := auth.RegisterPrincipal("ui-1", domain.RoleUI, uiPeer)
	if err != nil {
		t.Fatalf("register ui: %v", err)
	}
	appSecret, err := auth.RegisterPrincipal("approval-1", domain.RoleApproval, appPeer)
	if err != nil {
		t.Fatalf("register approval: %v", err)
	}

	now := time.Now().UTC()

	// 1. UI process attempting to forge an approval decision MUST be rejected.
	forgedApprove, err := Sign("ui-1", uiSecret, MsgApprovalDecision, []byte(`{"approved":true}`), now)
	if err != nil {
		t.Fatalf("sign forged: %v", err)
	}
	if _, err := auth.VerifyWithPeer(forgedApprove, uiPeer); !errors.Is(err, ErrForbiddenRole) {
		t.Fatalf("UI must not submit ApprovalDecision; got err=%v", err)
	}

	// 2. Approval process attempting to submit an ActionProposal MUST be rejected.
	forgedProposal, err := Sign("approval-1", appSecret, MsgActionProposal, []byte(`{"action":"click"}`), now)
	if err != nil {
		t.Fatalf("sign forged proposal: %v", err)
	}
	if _, err := auth.VerifyWithPeer(forgedProposal, appPeer); !errors.Is(err, ErrForbiddenRole) {
		t.Fatalf("Approval process must not submit ActionProposal; got err=%v", err)
	}

	// 3. Valid ApprovalDecision passes once, and replay MUST be rejected.
	validApprove, err := Sign("approval-1", appSecret, MsgApprovalDecision, []byte(`{"challenge":"c1","approved":true}`), now)
	if err != nil {
		t.Fatalf("sign valid: %v", err)
	}
	vp, err := auth.VerifyWithPeer(validApprove, appPeer)
	if err != nil || vp.Role != domain.RoleApproval {
		t.Fatalf("valid approval failed: id=%q role=%q err=%v", vp.PrincipalID, vp.Role, err)
	}
	if _, err := auth.VerifyWithPeer(validApprove, appPeer); !errors.Is(err, ErrReplayDetected) {
		t.Fatalf("replayed approval must be rejected; got err=%v", err)
	}

	// 4. Peer identity mismatch MUST be rejected.
	wrongPeer := appPeer
	wrongPeer.PID = 999
	validApprove2, _ := Sign("approval-1", appSecret, MsgApprovalDecision, []byte(`{"challenge":"c2","approved":true}`), now)
	if _, err := auth.VerifyWithPeer(validApprove2, wrongPeer); !errors.Is(err, ErrPeerMismatch) {
		t.Fatalf("mismatched OS peer must be rejected; got err=%v", err)
	}

	// 5. Revoked principal MUST be rejected, and re-registration gets a new InstanceGen.
	auth.RevokePrincipal("approval-1")
	afterRevoke, _ := Sign("approval-1", appSecret, MsgApprovalDecision, []byte(`{"challenge":"c3"}`), now)
	if _, err := auth.Verify(afterRevoke); !errors.Is(err, ErrUnknownPrincipal) {
		t.Fatalf("revoked principal must be rejected; got err=%v", err)
	}
}

func TestAuthenticatorRegistrationLifecycleAndPayloadImmutability(t *testing.T) {
	auth := NewAuthenticator(30 * time.Second)
	peer := PeerIdentity{BinaryPath: "/usr/local/bin/dive-runtime", PID: 200}

	// Reject invalid role / missing peer metadata.
	if _, err := auth.RegisterPrincipal("bad-role", domain.PrincipalRole("admin"), peer); err == nil {
		t.Fatal("expected unknown role to be rejected")
	}
	if _, err := auth.RegisterPrincipal("bad-peer", domain.RoleRuntime, PeerIdentity{}); !errors.Is(err, ErrInvalidPeer) {
		t.Fatalf("expected ErrInvalidPeer, got %v", err)
	}

	secret1, err := auth.RegisterPrincipal("rt-1", domain.RoleRuntime, peer)
	if err != nil {
		t.Fatalf("register rt-1: %v", err)
	}
	// Duplicate active principal registration MUST fail.
	if _, err := auth.RegisterPrincipal("rt-1", domain.RoleRuntime, peer); !errors.Is(err, ErrPrincipalAlreadyActive) {
		t.Fatalf("expected ErrPrincipalAlreadyActive, got %v", err)
	}

	// Mutating caller payload slice after Sign MUST NOT alter signed envelope.
	payload := []byte(`{"action":"click"}`)
	env, err := Sign("rt-1", secret1, MsgActionProposal, payload, time.Now().UTC())
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	payload[0] = 'X'
	if !bytes.Equal(env.Payload, []byte(`{"action":"click"}`)) {
		t.Fatal("Sign did not clone payload slice")
	}
	vp1, err := auth.Verify(env)
	if err != nil {
		t.Fatalf("verify cloned envelope failed: %v", err)
	}

	// Revoke and re-register MUST advance InstanceGen.
	auth.RevokePrincipal("rt-1")
	secret2, err := auth.RegisterPrincipal("rt-1", domain.RoleRuntime, PeerIdentity{BinaryPath: peer.BinaryPath, PID: 201})
	if err != nil {
		t.Fatalf("re-register rt-1: %v", err)
	}
	env2, _ := Sign("rt-1", secret2, MsgActionProposal, []byte(`{"action":"move"}`), time.Now().UTC())
	vp2, err := auth.Verify(env2)
	if err != nil {
		t.Fatalf("verify re-registered: %v", err)
	}
	if vp2.InstanceGen <= vp1.InstanceGen {
		t.Fatalf("expected InstanceGen to increase on re-registration: %d -> %d", vp1.InstanceGen, vp2.InstanceGen)
	}
}

func TestAuthenticatorTimestampOverflowSkewAndFieldTampering(t *testing.T) {
	baseNow := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	auth := NewAuthenticator(10 * time.Hour) // clamped to 5m
	if auth.maxSkew != maxAllowedSkew {
		t.Fatalf("expected maxSkew clamped to %v, got %v", maxAllowedSkew, auth.maxSkew)
	}
	auth.nowFn = func() time.Time { return baseNow }

	peer := PeerIdentity{BinaryPath: "/usr/local/bin/dive-mcp", PID: 300}
	secret, err := auth.RegisterPrincipal("mcp-1", domain.RoleMCP, peer)
	if err != nil {
		t.Fatalf("register: %v", err)
	}

	// Extreme past and future timestamps that saturate time.Duration subtraction MUST fail.
	for _, ts := range []int64{math.MinInt64 / 1000, math.MaxInt64 / 1000, baseNow.Add(6 * time.Minute).UnixMilli(), baseNow.Add(-6 * time.Minute).UnixMilli()} {
		env, err := Sign("mcp-1", secret, MsgActionProposal, []byte(`{}`), time.UnixMilli(ts))
		if err != nil {
			t.Fatalf("Sign: %v", err)
		}
		if _, err := auth.Verify(env); !errors.Is(err, ErrTimestampOutOfSkew) {
			t.Fatalf("expected ErrTimestampOutOfSkew for ts=%d, got %v", ts, err)
		}
	}

	// Independent tampering of each signed field MUST fail signature verification.
	good, err := Sign("mcp-1", secret, MsgActionProposal, []byte(`{"k":"v"}`), baseNow)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}

	tamperCases := []struct {
		name string
		mod  func(e Envelope) Envelope
	}{
		{"nonce_flip", func(e Envelope) Envelope {
			if e.NonceHex[0] == 'a' {
				e.NonceHex = "b" + e.NonceHex[1:]
			} else {
				e.NonceHex = "a" + e.NonceHex[1:]
			}
			return e
		}},
		{"nonce_len", func(e Envelope) Envelope { e.NonceHex = "deadbeef"; return e }},
		{"sig_len", func(e Envelope) Envelope { e.SignatureHex = "abcd"; return e }},
		{"ts_shift", func(e Envelope) Envelope { e.TimestampUnixMs += 1; return e }},
		{"msg_type", func(e Envelope) Envelope { e.MessageType = MsgUserIntent; return e }},
		{"payload", func(e Envelope) Envelope { e.Payload = []byte(`{"k":"x"}`); return e }},
		{"oversized_payload", func(e Envelope) Envelope { e.Payload = []byte(strings.Repeat("a", maxPayloadBytes+1)); return e }},
	}
	for _, tc := range tamperCases {
		if _, err := auth.Verify(tc.mod(good)); !errors.Is(err, ErrInvalidSignature) {
			t.Fatalf("tamper %s: expected ErrInvalidSignature, got %v", tc.name, err)
		}
	}
}

func TestAuthenticatorBoundedReplayCacheExpiryAndConcurrency(t *testing.T) {
	var curNow atomic.Value
	curNow.Store(time.Now())

	auth := NewAuthenticator(10 * time.Second)
	auth.maxNoncesPerPrincipal = 3
	auth.nowFn = func() time.Time { return curNow.Load().(time.Time) }

	peer := PeerIdentity{BinaryPath: "/usr/local/bin/dive-mcp", PID: 400}
	secret, err := auth.RegisterPrincipal("mcp-cap", domain.RoleMCP, peer)
	if err != nil {
		t.Fatalf("register: %v", err)
	}

	// Fill capacity to 3.
	for i := 0; i < 3; i++ {
		env, _ := Sign("mcp-cap", secret, MsgActionProposal, []byte(`{}`), curNow.Load().(time.Time))
		if _, err := auth.Verify(env); err != nil {
			t.Fatalf("message %d failed: %v", i, err)
		}
	}
	// 4th message within window MUST fail closed with ErrReplayCapacityExceeded.
	env4, _ := Sign("mcp-cap", secret, MsgActionProposal, []byte(`{}`), curNow.Load().(time.Time))
	if _, err := auth.Verify(env4); !errors.Is(err, ErrReplayCapacityExceeded) {
		t.Fatalf("expected ErrReplayCapacityExceeded, got %v", err)
	}

	// Advance clock past 2*maxSkew -> old entries expire and new messages succeed.
	curNow.Store(curNow.Load().(time.Time).Add(25 * time.Second))
	env5, _ := Sign("mcp-cap", secret, MsgActionProposal, []byte(`{}`), curNow.Load().(time.Time))
	if _, err := auth.Verify(env5); err != nil {
		t.Fatalf("expected message after nonce expiry to succeed, got %v", err)
	}

	// Concurrent replay of the exact same envelope MUST succeed at most once.
	dupEnv, _ := Sign("mcp-cap", secret, MsgActionProposal, []byte(`{"race":1}`), curNow.Load().(time.Time))
	var okCount atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := auth.Verify(dupEnv); err == nil {
				okCount.Add(1)
			}
		}()
	}
	wg.Wait()
	if okCount.Load() != 1 {
		t.Fatalf("expected exactly 1 verification to pass under concurrent replay, got %d", okCount.Load())
	}
}

func TestAuthenticatorCLIBridgeRoleUIDenyMatrix(t *testing.T) {
	if MaxCLIBridgeImageBytes != 512*1024 {
		t.Fatalf("expected MaxCLIBridgeImageBytes=524288, got %d", MaxCLIBridgeImageBytes)
	}
	auth := NewAuthenticator(30 * time.Second)
	now := time.Now().UTC()

	type roleCase struct {
		id      string
		role    domain.PrincipalRole
		allowed bool
	}
	cases := []roleCase{
		{id: "ui-cli", role: domain.RoleUI, allowed: true},
		{id: "rt-cli", role: domain.RoleRuntime, allowed: false},
		{id: "mcp-cli", role: domain.RoleMCP, allowed: false},
		{id: "app-cli", role: domain.RoleApproval, allowed: false},
		{id: "sup-cli", role: domain.RoleSupervisor, allowed: false},
		{id: "lnch-cli", role: domain.RoleLauncher, allowed: false},
	}

	for i, tc := range cases {
		peer := PeerIdentity{BinaryPath: "/bin/" + tc.id, PID: 1000 + i}
		secret, err := auth.RegisterPrincipal(tc.id, tc.role, peer)
		if err != nil {
			t.Fatalf("register %s (%s): %v", tc.id, tc.role, err)
		}
		env, err := Sign(tc.id, secret, MsgCLIBridge, []byte(`{"action":"discover"}`), now)
		if err != nil {
			t.Fatalf("sign %s: %v", tc.id, err)
		}
		vp, err := auth.VerifyWithPeer(env, peer)
		if tc.allowed {
			if err != nil || vp.Role != domain.RoleUI {
				t.Fatalf("expected RoleUI allowed for MsgCLIBridge, got vp=%+v err=%v", vp, err)
			}
		} else {
			if !errors.Is(err, ErrForbiddenRole) {
				t.Fatalf("role %s MUST be denied MsgCLIBridge with ErrForbiddenRole, got %v", tc.role, err)
			}
			// Denied role check must not mutate replay cache.
			auth.mu.Lock()
			rec := auth.principals[tc.id]
			nonces := len(rec.nonces)
			auth.mu.Unlock()
			if nonces != 0 {
				t.Fatalf("role %s denial polluted replay cache with %d nonces", tc.role, nonces)
			}
		}
	}

	// Unknown roles cannot even pass roleAllowsMessage directly.
	for _, unknown := range []domain.PrincipalRole{"", "broker", "admin", "unknown"} {
		if roleAllowsMessage(unknown, MsgCLIBridge) {
			t.Fatalf("unknown role %q MUST NOT be allowed MsgCLIBridge", unknown)
		}
	}
}

func TestAuthenticatorApprovalWindowBoundsRoleDenyMatrix(t *testing.T) {
	auth := NewAuthenticator(30 * time.Second)
	now := time.Now().UTC()

	cases := []struct {
		id      string
		role    domain.PrincipalRole
		allowed bool
	}{
		{id: "app-b", role: domain.RoleApproval, allowed: true},
		{id: "ui-b", role: domain.RoleUI, allowed: false},
		{id: "rt-b", role: domain.RoleRuntime, allowed: false},
		{id: "mcp-b", role: domain.RoleMCP, allowed: false},
		{id: "sup-b", role: domain.RoleSupervisor, allowed: false},
		{id: "lnch-b", role: domain.RoleLauncher, allowed: false},
	}

	payload := []byte(`{"challenge_id":"c1","epoch":1,"bounds":{"X":1436,"Y":776,"Width":460,"Height":308}}`)
	for i, tc := range cases {
		peer := PeerIdentity{BinaryPath: "/bin/" + tc.id, PID: 2000 + i}
		secret, err := auth.RegisterPrincipal(tc.id, tc.role, peer)
		if err != nil {
			t.Fatalf("register %s (%s): %v", tc.id, tc.role, err)
		}
		env, err := Sign(tc.id, secret, MsgApprovalWindowBounds, payload, now)
		if err != nil {
			t.Fatalf("sign %s: %v", tc.id, err)
		}
		vp, err := auth.VerifyWithPeer(env, peer)
		if tc.allowed {
			if err != nil || vp.Role != domain.RoleApproval {
				t.Fatalf("expected RoleApproval allowed for MsgApprovalWindowBounds, got vp=%+v err=%v", vp, err)
			}
		} else {
			if !errors.Is(err, ErrForbiddenRole) {
				t.Fatalf("role %s MUST be denied MsgApprovalWindowBounds with ErrForbiddenRole, got %v", tc.role, err)
			}
			auth.mu.Lock()
			nonces := len(auth.principals[tc.id].nonces)
			auth.mu.Unlock()
			if nonces != 0 {
				t.Fatalf("role %s denial polluted replay cache with %d nonces", tc.role, nonces)
			}
		}
	}

	for _, unknown := range []domain.PrincipalRole{"", "broker", "admin", "unknown"} {
		if roleAllowsMessage(unknown, MsgApprovalWindowBounds) {
			t.Fatalf("unknown role %q MUST NOT be allowed MsgApprovalWindowBounds", unknown)
		}
	}
}

func TestAuthenticatorActionResultRoleDenyMatrix(t *testing.T) {
	auth := NewAuthenticator(30 * time.Second)
	now := time.Now().UTC()

	cases := []struct {
		id      string
		role    domain.PrincipalRole
		allowed bool
	}{
		{id: "rt-ar", role: domain.RoleRuntime, allowed: true},
		{id: "mcp-ar", role: domain.RoleMCP, allowed: true},
		{id: "ui-ar", role: domain.RoleUI, allowed: false},
		{id: "app-ar", role: domain.RoleApproval, allowed: false},
		{id: "sup-ar", role: domain.RoleSupervisor, allowed: false},
		{id: "lnch-ar", role: domain.RoleLauncher, allowed: false},
	}

	payload := []byte(`{"action_id":"task-1-s001"}`)
	for i, tc := range cases {
		peer := PeerIdentity{BinaryPath: "/bin/" + tc.id, PID: 3000 + i}
		secret, err := auth.RegisterPrincipal(tc.id, tc.role, peer)
		if err != nil {
			t.Fatalf("register %s (%s): %v", tc.id, tc.role, err)
		}
		env, err := Sign(tc.id, secret, MsgActionResult, payload, now)
		if err != nil {
			t.Fatalf("sign %s: %v", tc.id, err)
		}
		vp, err := auth.VerifyWithPeer(env, peer)
		if tc.allowed {
			if err != nil || vp.Role != tc.role {
				t.Fatalf("role %s should be allowed MsgActionResult, got vp=%+v err=%v", tc.role, vp, err)
			}
		} else {
			if !errors.Is(err, ErrForbiddenRole) {
				t.Fatalf("role %s MUST be denied MsgActionResult with ErrForbiddenRole, got %v", tc.role, err)
			}
			auth.mu.Lock()
			nonces := len(auth.principals[tc.id].nonces)
			auth.mu.Unlock()
			if nonces != 0 {
				t.Fatalf("role %s denial polluted replay cache with %d nonces", tc.role, nonces)
			}
		}
	}

	for _, unknown := range []domain.PrincipalRole{"", "broker", "admin", "unknown"} {
		if roleAllowsMessage(unknown, MsgActionResult) {
			t.Fatalf("unknown role %q MUST NOT be allowed MsgActionResult", unknown)
		}
	}
}

func TestAuthenticatorSetApprovalTierRoleLauncherOnlyMatrix(t *testing.T) {
	auth := NewAuthenticator(30 * time.Second)
	now := time.Now().UTC()

	cases := []struct {
		id      string
		role    domain.PrincipalRole
		allowed bool
	}{
		{id: "lnch-tier", role: domain.RoleLauncher, allowed: true},
		{id: "ui-tier", role: domain.RoleUI, allowed: false},
		{id: "rt-tier", role: domain.RoleRuntime, allowed: false},
		{id: "mcp-tier", role: domain.RoleMCP, allowed: false},
		{id: "app-tier", role: domain.RoleApproval, allowed: false},
		{id: "sup-tier", role: domain.RoleSupervisor, allowed: false},
	}

	payload := []byte(`{"tier":"standard"}`)
	for i, tc := range cases {
		peer := PeerIdentity{BinaryPath: "/bin/" + tc.id, PID: 4000 + i}
		secret, err := auth.RegisterPrincipal(tc.id, tc.role, peer)
		if err != nil {
			t.Fatalf("register %s (%s): %v", tc.id, tc.role, err)
		}
		env, err := Sign(tc.id, secret, MsgSetApprovalTier, payload, now)
		if err != nil {
			t.Fatalf("sign %s: %v", tc.id, err)
		}
		vp, err := auth.VerifyWithPeer(env, peer)
		if tc.allowed {
			if err != nil || vp.Role != domain.RoleLauncher {
				t.Fatalf("expected RoleLauncher allowed for MsgSetApprovalTier, got vp=%+v err=%v", vp, err)
			}
		} else {
			if !errors.Is(err, ErrForbiddenRole) {
				t.Fatalf("role %s MUST be denied MsgSetApprovalTier with ErrForbiddenRole, got %v", tc.role, err)
			}
			auth.mu.Lock()
			nonces := len(auth.principals[tc.id].nonces)
			auth.mu.Unlock()
			if nonces != 0 {
				t.Fatalf("role %s denial polluted replay cache with %d nonces", tc.role, nonces)
			}
		}
	}

	for _, unknown := range []domain.PrincipalRole{"", "broker", "admin", "unknown"} {
		if roleAllowsMessage(unknown, MsgSetApprovalTier) {
			t.Fatalf("unknown role %q MUST NOT be allowed MsgSetApprovalTier", unknown)
		}
	}
}

func TestAuthenticatorSetWindowLockRoleLauncherOnlyMatrix(t *testing.T) {
	auth := NewAuthenticator(30 * time.Second)
	now := time.Now().UTC()

	cases := []struct {
		id      string
		role    domain.PrincipalRole
		allowed bool
	}{
		{id: "lnch-wlock", role: domain.RoleLauncher, allowed: true},
		{id: "ui-wlock", role: domain.RoleUI, allowed: false},
		{id: "rt-wlock", role: domain.RoleRuntime, allowed: false},
		{id: "mcp-wlock", role: domain.RoleMCP, allowed: false},
		{id: "app-wlock", role: domain.RoleApproval, allowed: false},
		{id: "sup-wlock", role: domain.RoleSupervisor, allowed: false},
	}

	payload := []byte(`{"enabled":true}`)
	for i, tc := range cases {
		peer := PeerIdentity{BinaryPath: "/bin/" + tc.id, PID: 5000 + i}
		secret, err := auth.RegisterPrincipal(tc.id, tc.role, peer)
		if err != nil {
			t.Fatalf("register %s (%s): %v", tc.id, tc.role, err)
		}
		env, err := Sign(tc.id, secret, MsgSetWindowLock, payload, now)
		if err != nil {
			t.Fatalf("sign %s: %v", tc.id, err)
		}
		vp, err := auth.VerifyWithPeer(env, peer)
		if tc.allowed {
			if err != nil || vp.Role != domain.RoleLauncher {
				t.Fatalf("expected RoleLauncher allowed for MsgSetWindowLock, got vp=%+v err=%v", vp, err)
			}
		} else {
			if !errors.Is(err, ErrForbiddenRole) {
				t.Fatalf("role %s MUST be denied MsgSetWindowLock with ErrForbiddenRole, got %v", tc.role, err)
			}
			auth.mu.Lock()
			nonces := len(auth.principals[tc.id].nonces)
			auth.mu.Unlock()
			if nonces != 0 {
				t.Fatalf("role %s denial polluted replay cache with %d nonces", tc.role, nonces)
			}
		}
	}

	for _, unknown := range []domain.PrincipalRole{"", "broker", "admin", "unknown"} {
		if roleAllowsMessage(unknown, MsgSetWindowLock) {
			t.Fatalf("unknown role %q MUST NOT be allowed MsgSetWindowLock", unknown)
		}
	}
}

func TestAuthenticatorBrokerObserveRoleMCPRuntimeOnlyMatrix(t *testing.T) {
	auth := NewAuthenticator(30 * time.Second)
	now := time.Now().UTC()

	cases := []struct {
		id      string
		role    domain.PrincipalRole
		allowed bool
	}{
		{id: "mcp-obs", role: domain.RoleMCP, allowed: true},
		{id: "rt-obs", role: domain.RoleRuntime, allowed: true},
		{id: "ui-obs", role: domain.RoleUI, allowed: false},
		{id: "app-obs", role: domain.RoleApproval, allowed: false},
		{id: "sup-obs", role: domain.RoleSupervisor, allowed: false},
		{id: "lnch-obs", role: domain.RoleLauncher, allowed: false},
	}

	payload := []byte(`{"include_image":true,"max_edge":1280}`)
	for i, tc := range cases {
		peer := PeerIdentity{BinaryPath: "/bin/" + tc.id, PID: 6000 + i}
		secret, err := auth.RegisterPrincipal(tc.id, tc.role, peer)
		if err != nil {
			t.Fatalf("register %s (%s): %v", tc.id, tc.role, err)
		}
		env, err := Sign(tc.id, secret, MsgBrokerObserve, payload, now)
		if err != nil {
			t.Fatalf("sign %s: %v", tc.id, err)
		}
		vp, err := auth.VerifyWithPeer(env, peer)
		if tc.allowed {
			if err != nil || vp.Role != tc.role {
				t.Fatalf("role %s should be allowed MsgBrokerObserve, got vp=%+v err=%v", tc.role, vp, err)
			}
		} else {
			if !errors.Is(err, ErrForbiddenRole) {
				t.Fatalf("role %s MUST be denied MsgBrokerObserve with ErrForbiddenRole, got %v", tc.role, err)
			}
			auth.mu.Lock()
			nonces := len(auth.principals[tc.id].nonces)
			auth.mu.Unlock()
			if nonces != 0 {
				t.Fatalf("role %s denial polluted replay cache with %d nonces", tc.role, nonces)
			}
		}
	}

	for _, unknown := range []domain.PrincipalRole{"", "broker", "admin", "unknown"} {
		if roleAllowsMessage(unknown, MsgBrokerObserve) {
			t.Fatalf("unknown role %q MUST NOT be allowed MsgBrokerObserve", unknown)
		}
	}
}
