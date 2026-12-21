package broker

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/ipc"
	"github.com/web-casa/divemakeup/internal/store"
	"github.com/web-casa/divemakeup/internal/telemetry"
)

const (
	maxReplayStepsResponseBytes = 256 * 1024 // Strict payload byte budget below 1 MiB IPC frame limit (Codex P2-11).
	minApprovalWindowDim        = 100.0
	maxApprovalWindowWidth      = 680.0
	maxApprovalWindowHeight     = 520.0
)

// DaemonConfig binds a SafetyBroker to an authenticated local AF_UNIX IPC server.
type DaemonConfig struct {
	SocketPath           string
	BrokerConfig         Config
	Store                *store.Store // Optional authoritative single-writer SQLite WAL store owned by broker.
	AllowedBinDir        string       // Canonical directory of trusted Dive Makeup sibling binaries for MsgProvisionPeer (Codex P0-2).
	TicketDir            string       // Broker-owned 0700 directory for exclusive one-shot peer tickets.
	MaxSkew              time.Duration
	PeerInspector        func(conn net.Conn) (ipc.PeerIdentity, error)
	OnApprovalStart      func(ttl time.Duration)
	OnApprovalBounds     func(logicalBounds domain.Rect)
	OnApprovalEnd        func()
	OnApprovalConnected  func(pid int)
	OnApprovalDisconnect func(pid int)
	OnUIPIDUpdated       func(pid int)
	OnShutdown           func() // Invoked strictly AFTER MsgBrokerShutdown response writes or on RoleLauncher disconnect.
}

// Daemon hosts the sole trusted SafetyBroker alongside its authenticated local IPC server.
type Daemon struct {
	broker        *SafetyBroker
	auth          *ipc.Authenticator
	server        *ipc.Server
	store         *store.Store
	allowedBinDir string
	ticketDir     string

	mu                   sync.Mutex
	launcherRegistered   bool
	launcherPrincipalID  string
	approvalPrincipalID  string
	supervisorConnected  atomic.Bool
	launcherConnected    atomic.Bool
	onApprovalStart      func(time.Duration)
	onApprovalBounds     func(domain.Rect)
	onApprovalEnd        func()
	onApprovalConnected  func(int)
	onApprovalDisconnect func(int)
	onUIPIDUpdated       func(int)
	onShutdown           func()
}

// NewDaemon initializes SafetyBroker + ipc.Authenticator + ipc.Server with strict role enforcement,
// exclusive broker-signed approval challenge delivery, and automatic lease/challenge cleanup on disconnect.
func NewDaemon(cfg DaemonConfig) (*Daemon, error) {
	if cfg.SocketPath == "" {
		return nil, errors.New("broker: daemon socket path is required")
	}
	auth := ipc.NewAuthenticator(cfg.MaxSkew)

	allowedDir := strings.TrimSpace(cfg.AllowedBinDir)
	if allowedDir != "" {
		if resolved, err := filepath.EvalSymlinks(allowedDir); err == nil && resolved != "" {
			allowedDir = resolved
		}
		allowedDir = filepath.Clean(allowedDir)
	}
	ticketDir := strings.TrimSpace(cfg.TicketDir)
	if ticketDir == "" {
		ticketDir = filepath.Join(filepath.Dir(cfg.SocketPath), "t")
	}

	d := &Daemon{
		auth:                 auth,
		store:                cfg.Store,
		allowedBinDir:        allowedDir,
		ticketDir:            ticketDir,
		onApprovalStart:      cfg.OnApprovalStart,
		onApprovalBounds:     cfg.OnApprovalBounds,
		onApprovalEnd:        cfg.OnApprovalEnd,
		onApprovalConnected:  cfg.OnApprovalConnected,
		onApprovalDisconnect: cfg.OnApprovalDisconnect,
		onUIPIDUpdated:       cfg.OnUIPIDUpdated,
		onShutdown:           cfg.OnShutdown,
	}

	bcfg := cfg.BrokerConfig
	bcfg.OnChallengesEmpty = func() {
		if d.onApprovalEnd != nil {
			d.onApprovalEnd()
		}
	}
	// Wire broker's isolated approvalSink strictly to the authenticated RoleApproval IPC channel.
	bcfg.ApprovalSink = func(prompt ApprovalPrompt) {
		if d.server == nil {
			d.broker.FailPendingChallenges("ipc server unavailable")
			return
		}
		if d.onApprovalStart != nil {
			ttl := time.Until(prompt.ExpiresAt)
			if ttl <= 0 {
				ttl = defaultApprovalTTL
			}
			d.onApprovalStart(ttl)
		}
		payload := ipc.ApprovalChallengePayload{
			ChallengeID:          prompt.ChallengeID,
			ChallengeNonce:       prompt.ChallengeNonce,
			SessionID:            prompt.SessionID,
			Epoch:                prompt.Epoch,
			PrincipalID:          prompt.PrincipalID,
			PrincipalRole:        prompt.PrincipalRole,
			ActionID:             prompt.ActionID,
			ActionDigest:         prompt.ActionDigest,
			ActionKind:           prompt.ActionKind,
			ActionTarget:         prompt.ActionTarget,
			ProposerNote:         prompt.ProposerNote,
			TargetWindowID:       prompt.TargetWindowID,
			TargetAppID:          prompt.TargetAppID,
			TargetTitle:          prompt.TargetTitle,
			TargetX:              prompt.TargetX,
			TargetY:              prompt.TargetY,
			HasTarget:            prompt.HasTarget,
			PolicyRevision:       prompt.PolicyRevision,
			EffectiveRisk:        prompt.EffectiveRisk,
			NeedsHand:            prompt.NeedsHand,
			TypedEcho:            prompt.TypedEcho,
			SensitiveRedacted:    prompt.SensitiveRedacted,
			RequireScrollConfirm: prompt.RequireScrollConfirm,
			Summary:              prompt.Summary,
			Lang:                 prompt.Lang,
			CurrentSafetyMode:    prompt.CurrentSafetyMode,
			ExpiresAtUnix:        prompt.ExpiresAt.UTC().UnixMilli(),
		}
		if err := d.server.PushApprovalChallenge(payload); err != nil {
			// Fail closed immediately if approval push could not be delivered.
			if d.onApprovalEnd != nil {
				d.onApprovalEnd()
			}
			d.broker.FailPendingChallenges("approval push delivery failed")
		}
	}

	sb, err := NewSafetyBroker(bcfg)
	if err != nil {
		return nil, err
	}
	d.broker = sb

	srv, err := ipc.NewServer(ipc.ServerConfig{
		SocketPath:    cfg.SocketPath,
		Authenticator: auth,
		PeerInspector: cfg.PeerInspector,
		Handler:       d.handleIPC,
		OnDisconnect: func(vp ipc.VerifiedPrincipal) {
			d.broker.OnPrincipalInstanceDisconnect(vp.PrincipalID, vp.InstanceGen)
			d.auth.RevokePrincipal(vp.PrincipalID)
			if vp.Role == domain.RoleApproval {
				d.mu.Lock()
				if d.approvalPrincipalID == vp.PrincipalID {
					d.approvalPrincipalID = ""
				}
				d.mu.Unlock()
			}
			if vp.Role == domain.RoleSupervisor {
				d.supervisorConnected.Store(false)
				// Fail closed if watchdog supervisor disconnects while broker is still active (Codex P1-10).
				if !d.broker.IsDraining() {
					_ = d.broker.HandleTakeover(domain.RevokeHealthUnhealthy, "supervisor watchdog disconnected")
				}
			}
			// Codex P1: If the sole parent RoleLauncher disconnects or crashes, immediately latch
			// draining, release InputLedger, and trigger broker shutdown (never leave unmanaged writes!).
			if vp.Role == domain.RoleLauncher {
				d.broker.BeginDrainAndShutdown(domain.RevokeAppShutdownUpdate, "launcher disconnected")
				if d.onShutdown != nil {
					go d.onShutdown()
				}
			}
		},
		OnApprovalConnected: func(vp ipc.VerifiedPrincipal) {
			if d.onApprovalConnected != nil {
				d.onApprovalConnected(vp.Peer.PID)
			}
		},
		OnApprovalDisconnect: func(vp ipc.VerifiedPrincipal) {
			if d.onApprovalEnd != nil {
				d.onApprovalEnd()
			}
			if d.onApprovalDisconnect != nil {
				d.onApprovalDisconnect(vp.Peer.PID)
			}
			d.broker.FailPendingChallenges("approval subscriber disconnected")
		},
		OnPostResponse: func(vp ipc.VerifiedPrincipal, msgType string, ok bool) {
			// Codex P1-13: trigger process shutdown strictly AFTER MsgBrokerShutdown response finishes flushing!
			if vp.Role == domain.RoleLauncher && msgType == ipc.MsgBrokerShutdown && ok && d.onShutdown != nil {
				go d.onShutdown()
			}
		},
	})
	if err != nil {
		return nil, err
	}
	d.server = srv
	return d, nil
}

// Broker returns the underlying SafetyBroker instance.
func (d *Daemon) Broker() *SafetyBroker { return d.broker }

// Authenticator returns the IPC authenticator for registering verified child/peer processes.
func (d *Daemon) Authenticator() *ipc.Authenticator { return d.auth }

// Server returns the underlying AF_UNIX IPC server.
func (d *Daemon) Server() *ipc.Server { return d.server }

// LauncherConnected reports whether the bootstrapped RoleLauncher has authenticated at least once (Codex P1-16).
func (d *Daemon) LauncherConnected() bool { return d.launcherConnected.Load() }

func sameOSDir(a, b string) bool {
	ca := filepath.Clean(a)
	cb := filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

// RegisterLauncherBootstrap registers the sole verified parent launcher using an out-of-band
// inherited-pipe secret (zero disk bootstrap ticket — Codex P0-1 & P0-03 exact basename check).
func (d *Daemon) RegisterLauncherBootstrap(boot ipc.LauncherBootstrap, secret []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.launcherRegistered {
		return errors.New("broker: sole launcher principal already registered")
	}
	canonBin, err := canonicalExecutablePath(boot.LauncherBinary)
	if err != nil {
		return fmt.Errorf("broker: invalid launcher binary: %w", err)
	}
	if d.allowedBinDir != "" && !sameOSDir(filepath.Dir(canonBin), d.allowedBinDir) {
		return errors.New("broker: launcher binary outside trusted directory")
	}
	// Codex P0-03: enforce exact launcher executable basename so sibling binaries cannot impersonate RoleLauncher.
	actualBase := filepath.Base(canonBin)
	if runtime.GOOS == "windows" {
		if !strings.EqualFold(actualBase, "dive-launcher.exe") {
			return fmt.Errorf("broker: executable %q is not dive-launcher.exe", actualBase)
		}
	} else {
		if actualBase != "dive-launcher" {
			return fmt.Errorf("broker: executable %q is not dive-launcher", actualBase)
		}
	}
	if err := d.auth.RegisterPrincipalWithSecret(boot.PrincipalID, domain.RoleLauncher, ipc.PeerIdentity{
		PID:        boot.LauncherPID,
		BinaryPath: canonBin,
	}, secret); err != nil {
		return err
	}
	d.launcherRegistered = true
	d.launcherPrincipalID = boot.PrincipalID
	return nil
}

// ProvisionTicket registers a verified OS peer and writes an atomic 0600 one-shot ticket file.
func (d *Daemon) ProvisionTicket(principalID string, role domain.PrincipalRole, peer ipc.PeerIdentity, ticketPath string) error {
	secret, err := d.auth.RegisterPrincipal(principalID, role, peer)
	if err != nil {
		return err
	}
	defer clear(secret)

	if err := ipc.WriteTicketFileExclusive(ticketPath, ipc.Ticket{
		PrincipalID:     principalID,
		Role:            role,
		SocketPath:      d.server.SocketPath(),
		SecretHex:       hex.EncodeToString(secret),
		ExpiresAtUnixMs: time.Now().Add(ipc.DefaultTicketTTL).UTC().UnixMilli(),
	}); err != nil {
		d.auth.RevokePrincipal(principalID)
		return err
	}
	return nil
}

// Close shuts down the IPC server and fails closed any pending challenges.
func (d *Daemon) Close() error {
	d.broker.FailPendingChallenges("daemon shutting down")
	if d.server != nil {
		return d.server.Close()
	}
	return nil
}

func decodeStrictPayload(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return errors.New("broker: unexpected trailing JSON data")
	}
	return nil
}

func (d *Daemon) handleIPC(ctx context.Context, vp ipc.VerifiedPrincipal, msgType string, payload []byte) (any, error) {
	if vp.Role == domain.RoleLauncher {
		d.launcherConnected.Store(true)
	}
	switch msgType {
	case ipc.MsgLeaseAcquire:
		var req ipc.LeaseRequest
		if len(payload) > 0 {
			if err := decodeStrictPayload(payload, &req); err != nil {
				return nil, fmt.Errorf("broker: decode lease request: %w", err)
			}
		}
		if req.SessionID != "" && req.SessionID != d.broker.sessionID {
			return nil, errors.New("broker: session ID mismatch")
		}
		if err := d.broker.AcquireWriteLeaseForPrincipal(vp); err != nil {
			return nil, err
		}
		return ipc.LeaseResponse{
			SessionID: d.broker.sessionID,
			Acquired:  true,
			Epoch:     d.broker.epochs.Current(),
		}, nil

	case ipc.MsgLeaseRelease:
		d.broker.OnPrincipalInstanceDisconnect(vp.PrincipalID, vp.InstanceGen)
		return ipc.LeaseResponse{
			SessionID: d.broker.sessionID,
			Acquired:  false,
			Epoch:     d.broker.epochs.Current(),
		}, nil

	case ipc.MsgActionProposal:
		var req ipc.ProposalRequest
		if err := decodeStrictPayload(payload, &req); err != nil {
			return nil, fmt.Errorf("broker: decode proposal request: %w", err)
		}
		res, err := d.broker.ProposeVerified(ctx, vp, req.Proposal)
		if err != nil {
			return nil, err
		}
		return ipc.ProposalResponse{Result: res}, nil

	case ipc.MsgActionResult:
		var req ipc.ActionResultRequest
		if err := decodeStrictPayload(payload, &req); err != nil {
			return nil, fmt.Errorf("broker: decode action result request: %w", err)
		}
		return d.broker.QueryActionResult(vp, req.ActionID)

	case ipc.MsgCancelAction:
		var req ipc.CancelActionRequest
		if len(payload) > 0 {
			if err := decodeStrictPayload(payload, &req); err != nil {
				return nil, fmt.Errorf("broker: decode cancel request: %w", err)
			}
		}
		confirmed, newEpoch, err := d.broker.CancelPrincipalAction(vp, req.ActionID)
		if err != nil {
			return nil, err
		}
		return ipc.CancelActionResponse{
			Confirmed: confirmed,
			NewEpoch:  newEpoch,
		}, nil

	case ipc.MsgTaskList:
		if d.store == nil {
			return nil, errors.New("broker: durable task store not configured")
		}
		var req ipc.TaskListRequest
		if len(payload) > 0 {
			if err := decodeStrictPayload(payload, &req); err != nil {
				return nil, fmt.Errorf("broker: decode task list request: %w", err)
			}
		}
		filterOwner := vp.PrincipalID
		if vp.Role == domain.RoleUI {
			filterOwner = ""
		}
		tasks, err := d.store.ListTasks(ctx, filterOwner, req.Limit)
		if err != nil {
			return nil, sanitizeStoreError(err)
		}
		out := make([]ipc.TaskSummary, 0, len(tasks))
		for _, t := range tasks {
			out = append(out, ipc.TaskSummary{
				ID:            t.ID,
				Title:         telemetry.RedactString(t.Title),
				Status:        string(t.Status),
				SpokenSummary: telemetry.RedactString(t.SpokenSummary),
				ResumeNote:    telemetry.RedactString(t.ResumeNote),
				UpdatedAtMs:   t.UpdatedAtUnixMs,
			})
		}
		return ipc.TaskListResponse{Tasks: out}, nil

	case ipc.MsgTaskCreate:
		if vp.Role == domain.RoleUI {
			return nil, ipc.ErrForbiddenRole
		}
		if d.store == nil {
			return nil, errors.New("broker: durable task store not configured")
		}
		var req ipc.TaskCreateRequest
		if err := decodeStrictPayload(payload, &req); err != nil {
			return nil, fmt.Errorf("broker: decode task create request: %w", err)
		}
		// Authoritative task owner is ALWAYS derived from ipc.VerifiedPrincipal (Codex P0-1).
		t, err := d.store.CreateTask(ctx, req.ID, req.Title, req.Prompt, vp.PrincipalID)
		if err != nil {
			return nil, sanitizeStoreError(err)
		}
		return ipc.TaskSummary{
			ID:            t.ID,
			Title:         t.Title,
			Status:        string(t.Status),
			SpokenSummary: t.SpokenSummary,
			ResumeNote:    t.ResumeNote,
			UpdatedAtMs:   t.UpdatedAtUnixMs,
		}, nil

	case ipc.MsgTaskSteps:
		if d.store == nil {
			return nil, errors.New("broker: durable task store not configured")
		}
		var req ipc.TaskStepsRequest
		if err := decodeStrictPayload(payload, &req); err != nil {
			return nil, fmt.Errorf("broker: decode task steps request: %w", err)
		}
		t, err := d.store.GetTask(ctx, req.TaskID)
		if err != nil {
			return nil, sanitizeStoreError(err)
		}
		if vp.Role != domain.RoleUI && t.OwnerPrincipalID != vp.PrincipalID {
			return nil, errors.New("broker: task access denied")
		}
		limit := req.Limit
		if limit <= 0 || limit > 50 {
			limit = 50
		}
		offset := req.Offset
		if offset < 0 {
			offset = 0
		}
		// SQL-level LIMIT/OFFSET pagination + strict 256 KiB response budget (Codex P2-11).
		pageSteps, hasMore, err := d.store.ListStepsPage(ctx, req.TaskID, offset, limit)
		if err != nil {
			return nil, sanitizeStoreError(err)
		}
		out := make([]ipc.TaskStepSummary, 0, len(pageSteps))
		usedBytes := 0
		for _, st := range pageSteps {
			item := ipc.TaskStepSummary{
				Seq:             st.Seq,
				ActionID:        st.ActionID,
				ActionKind:      st.ActionKind,
				Summary:         telemetry.RedactString(st.Summary),
				Outcome:         st.Outcome,
				Verified:        st.Verified,
				LatencyMS:       st.LatencyMS,
				AnnotationsJSON: sanitizeAnnotationsJSON(st.AnnotationsJSON),
			}
			estSize := len(item.ActionID) + len(item.ActionKind) + len(item.Summary) + len(item.AnnotationsJSON) + 128
			if len(out) > 0 && usedBytes+estSize > maxReplayStepsResponseBytes {
				hasMore = true
				break
			}
			usedBytes += estSize
			out = append(out, item)
		}
		return ipc.TaskStepsResponse{
			TaskID:  req.TaskID,
			Steps:   out,
			HasMore: hasMore,
		}, nil

	case ipc.MsgTaskClaim:
		if vp.Role == domain.RoleUI {
			return nil, ipc.ErrForbiddenRole
		}
		if d.store == nil {
			return nil, errors.New("broker: durable task store not configured")
		}
		var req ipc.TaskClaimRequest
		if err := decodeStrictPayload(payload, &req); err != nil {
			return nil, fmt.Errorf("broker: decode task claim request: %w", err)
		}
		t, err := d.store.ClaimTask(ctx, req.TaskID, vp.PrincipalID)
		if err != nil {
			return nil, sanitizeStoreError(err)
		}
		return ipc.TaskClaimResponse{
			TaskID:   t.ID,
			ClaimGen: t.ClaimGen,
			Status:   string(t.Status),
		}, nil

	case ipc.MsgTaskUpdateStatus:
		if vp.Role == domain.RoleUI {
			return nil, ipc.ErrForbiddenRole
		}
		if d.store == nil {
			return nil, errors.New("broker: durable task store not configured")
		}
		var req ipc.TaskStatusUpdateRequest
		if err := decodeStrictPayload(payload, &req); err != nil {
			return nil, fmt.Errorf("broker: decode task status update: %w", err)
		}
		st, ok := parseTaskStatus(req.Status)
		if !ok {
			return nil, errors.New("broker: invalid task status")
		}
		t, err := d.store.GetTask(ctx, req.TaskID)
		if err != nil {
			return nil, sanitizeStoreError(err)
		}
		if t.OwnerPrincipalID != vp.PrincipalID {
			return nil, errors.New("broker: task access denied")
		}
		if req.ClaimGen <= 0 {
			return nil, errors.New("broker: positive claim_gen required")
		}
		if err := d.store.UpdateTaskStatus(ctx, req.TaskID, req.ClaimGen, st, req.SpokenSummary, req.ResumeNote); err != nil {
			return nil, sanitizeStoreError(err)
		}
		return nil, nil

	case ipc.MsgStepRecordPending:
		if d.store == nil {
			return nil, errors.New("broker: durable task store not configured")
		}
		var req ipc.StepPendingRequest
		if err := decodeStrictPayload(payload, &req); err != nil {
			return nil, fmt.Errorf("broker: decode step pending request: %w", err)
		}
		if req.ClaimGen <= 0 {
			return nil, errors.New("broker: fenced claim_gen is required to record execution steps")
		}
		stepID, err := d.store.RecordPendingStepFenced(ctx, req.ClaimGen, vp.PrincipalID, store.TaskStep{
			TaskID:          req.TaskID,
			Seq:             req.Seq,
			ActionID:        req.ActionID,
			Epoch:           req.Epoch,
			ActionKind:      req.ActionKind,
			Summary:         req.Summary,
			AnnotationsJSON: req.AnnotationsJSON,
		})
		if err != nil {
			return nil, sanitizeStoreError(err)
		}
		return ipc.StepPendingResponse{StepID: stepID}, nil

	case ipc.MsgStepFinalize:
		if d.store == nil {
			return nil, errors.New("broker: durable task store not configured")
		}
		var req ipc.StepFinalizeRequest
		if err := decodeStrictPayload(payload, &req); err != nil {
			return nil, fmt.Errorf("broker: decode step finalize request: %w", err)
		}
		if !validDomainOutcome(req.Outcome) {
			return nil, errors.New("broker: invalid outcome enum")
		}
		if req.ClaimGen <= 0 {
			return nil, errors.New("broker: fenced claim_gen is required to finalize execution steps")
		}
		t, err := d.store.GetTask(ctx, req.TaskID)
		if err != nil {
			return nil, sanitizeStoreError(err)
		}
		if t.OwnerPrincipalID != vp.PrincipalID {
			return nil, errors.New("broker: task access denied")
		}
		// Pi P1-4: Broker-authoritative outcome & verified ceiling — untrusted proposers can NEVER
		// forge OutcomeVerified or verified=true for an action SafetyBroker rejected/failed/never ran!
		authOutcome := req.Outcome
		authVerified := req.Verified
		if brokerOut, exists := d.broker.ActionStatusForPrincipal(vp.PrincipalID, req.ActionID); exists {
			authOutcome = brokerOut
			if brokerOut != domain.OutcomeVerified && brokerOut != domain.OutcomeSubmitted {
				authVerified = false
			}
		} else {
			if req.Outcome == domain.OutcomeVerified || req.Outcome == domain.OutcomeSubmitted || req.Verified {
				return nil, errors.New("broker: cannot finalize unexecuted action as submitted or verified")
			}
		}
		if err := d.store.FinalizeStepForTask(ctx, req.TaskID, req.ClaimGen, req.ActionID, authOutcome, authVerified, req.LatencyMS, req.AnnotationsJSON); err != nil {
			return nil, sanitizeStoreError(err)
		}
		return nil, nil

	case ipc.MsgVFSRead:
		if d.store == nil {
			return nil, errors.New("broker: durable task store not configured")
		}
		var req ipc.VFSReadRequest
		if err := decodeStrictPayload(payload, &req); err != nil {
			return nil, fmt.Errorf("broker: decode vfs read request: %w", err)
		}
		access := store.VFSAccess{
			PrincipalID:               vp.PrincipalID,
			Role:                      vp.Role,
			AllowPermanentMemoryWrite: false,
		}
		f, err := d.store.ReadVFS(ctx, access, req.Path)
		if err != nil {
			return nil, sanitizeStoreError(err)
		}
		return ipc.VFSFileResponse{
			Path:     f.Path,
			Scope:    string(f.Scope),
			Content:  f.Content,
			Revision: f.Revision,
		}, nil

	case ipc.MsgVFSPatch:
		if vp.Role == domain.RoleUI {
			return nil, ipc.ErrForbiddenRole
		}
		if d.store == nil {
			return nil, errors.New("broker: durable task store not configured")
		}
		var req ipc.VFSPatchRequest
		if err := decodeStrictPayload(payload, &req); err != nil {
			return nil, fmt.Errorf("broker: decode vfs patch request: %w", err)
		}
		// Codex P0-1 & P0-3: Permanent/shared memory writes are NEVER permitted over IPC by any role.
		access := store.VFSAccess{
			PrincipalID:               vp.PrincipalID,
			Role:                      vp.Role,
			AllowPermanentMemoryWrite: false,
		}
		f, err := d.store.PatchVFS(ctx, access, req.Path, req.OldText, req.NewText, req.ExpectedRev)
		if err != nil {
			return nil, sanitizeStoreError(err)
		}
		return ipc.VFSFileResponse{
			Path:     f.Path,
			Scope:    string(f.Scope),
			Content:  f.Content,
			Revision: f.Revision,
		}, nil

	case ipc.MsgDataClear:
		if vp.Role != domain.RoleUI {
			return nil, ipc.ErrForbiddenRole
		}
		if d.store == nil {
			return nil, errors.New("broker: durable task store not configured")
		}
		var req ipc.DataClearRequest
		if err := decodeStrictPayload(payload, &req); err != nil {
			return nil, fmt.Errorf("broker: decode data clear request: %w", err)
		}
		if !req.UserConfirmed {
			return nil, errors.New("broker: data clear requires explicit user confirmation")
		}
		scope := store.ClearScope(strings.TrimSpace(req.Scope))
		switch scope {
		case store.ScopeSharedMemory, store.ScopePermanentMemory, store.ScopeTaskNotes, store.ScopeSessionHistory, store.ScopeLogs:
		default:
			return nil, errors.New("broker: invalid data clear scope")
		}
		deleted, err := d.store.ClearScope(ctx, scope)
		if err != nil {
			return nil, sanitizeStoreError(err)
		}
		return ipc.DataClearResponse{
			Scope:        string(scope),
			DeletedCount: deleted,
		}, nil

	case ipc.MsgProvisionPeer:
		if vp.Role != domain.RoleLauncher {
			return nil, ipc.ErrForbiddenRole
		}
		if d.broker.IsDraining() {
			return nil, ErrBrokerDraining
		}
		var req ipc.ProvisionPeerRequest
		if err := decodeStrictPayload(payload, &req); err != nil {
			return nil, fmt.Errorf("broker: decode provision peer request: %w", err)
		}
		return d.handleProvisionPeer(req)

	case ipc.MsgSetApprovalTier:
		if vp.Role != domain.RoleLauncher {
			return nil, ipc.ErrForbiddenRole
		}
		if d.broker.IsDraining() {
			return nil, ErrBrokerDraining
		}
		var req ipc.SetApprovalTierRequest
		if err := decodeStrictPayload(payload, &req); err != nil {
			return nil, fmt.Errorf("broker: decode set approval tier request: %w", err)
		}
		if req.UIPID < 0 {
			return nil, errors.New("broker: invalid ui_pid")
		}
		if err := d.broker.SetApprovalTier(ApprovalTier(strings.TrimSpace(req.Tier))); err != nil {
			return nil, err
		}
		if req.UIPID > 0 && d.onUIPIDUpdated != nil {
			d.onUIPIDUpdated(req.UIPID)
		}
		return ipc.SetApprovalTierResponse{
			Tier: string(d.broker.ApprovalTier()),
		}, nil

	case ipc.MsgSetWindowLock:
		if vp.Role != domain.RoleLauncher {
			return nil, ipc.ErrForbiddenRole
		}
		if d.broker.IsDraining() {
			return nil, ErrBrokerDraining
		}
		var req ipc.SetWindowLockRequest
		if len(payload) > 0 {
			if err := decodeStrictPayload(payload, &req); err != nil {
				return nil, fmt.Errorf("broker: decode set window lock request: %w", err)
			}
		}
		return d.broker.SetWindowLock(ctx, req.Enabled)

	case ipc.MsgBrokerObserve:
		if vp.Role != domain.RoleMCP && vp.Role != domain.RoleRuntime {
			return nil, ipc.ErrForbiddenRole
		}
		var req ipc.BrokerObserveRequest
		if len(payload) > 0 {
			if err := decodeStrictPayload(payload, &req); err != nil {
				return nil, fmt.Errorf("broker: decode broker observe request: %w", err)
			}
		}
		return d.broker.Observe(ctx, vp, req)

	case ipc.MsgBrokerShutdown:
		if vp.Role != domain.RoleLauncher {
			return nil, ipc.ErrForbiddenRole
		}
		var req ipc.BrokerShutdownRequest
		if len(payload) > 0 {
			if err := decodeStrictPayload(payload, &req); err != nil {
				return nil, fmt.Errorf("broker: decode shutdown request: %w", err)
			}
		}
		detail := strings.TrimSpace(req.Reason)
		if detail == "" {
			detail = "launcher graceful shutdown"
		}
		timing := d.broker.BeginDrainAndShutdown(domain.RevokeAppShutdownUpdate, detail)
		resp := ipc.BrokerShutdownResponse{
			FinalEpoch: timing.NewEpoch,
			Cleaned:    timing.CleanupErr == nil && !d.broker.ledger.HasOwned(),
		}
		if timing.CleanupErr != nil {
			resp.CleanupErr = timing.CleanupErr.Error()
		}
		// Actual server shutdown fires in OnPostResponse strictly AFTER resp flushes to the socket (Codex P1-13).
		return resp, nil

	case ipc.MsgApprovalWindowBounds:
		if vp.Role != domain.RoleApproval {
			return nil, ipc.ErrForbiddenRole
		}
		var req ipc.ApprovalWindowBoundsPayload
		if err := decodeStrictPayload(payload, &req); err != nil {
			return nil, fmt.Errorf("broker: decode approval window bounds: %w", err)
		}
		if strings.TrimSpace(req.ChallengeID) == "" || req.Epoch == 0 {
			return nil, errors.New("broker: challenge_id and positive epoch required")
		}
		if !req.Bounds.Valid() ||
			math.Abs(req.Bounds.X) > maxCoordAbs || math.Abs(req.Bounds.Y) > maxCoordAbs ||
			req.Bounds.Width < minApprovalWindowDim || req.Bounds.Width > maxApprovalWindowWidth ||
			req.Bounds.Height < minApprovalWindowDim || req.Bounds.Height > maxApprovalWindowHeight {
			return nil, errors.New("broker: approval window bounds invalid or exceed size limit")
		}
		if !d.broker.HasPendingChallenge(req.ChallengeID, req.Epoch) {
			return nil, ErrInvalidApproval
		}
		if d.onApprovalBounds != nil {
			d.onApprovalBounds(req.Bounds)
		}
		return nil, nil

	case ipc.MsgApprovalDecision:
		var req ipc.ApprovalDecisionPayload
		if err := decodeStrictPayload(payload, &req); err != nil {
			return nil, fmt.Errorf("broker: decode approval decision: %w", err)
		}
		if d.onApprovalEnd != nil {
			d.onApprovalEnd()
		}
		res, err := d.broker.SubmitApproval(ctx, vp, ApprovalSubmission{
			ChallengeID:    req.ChallengeID,
			ChallengeNonce: req.ChallengeNonce,
			Epoch:          req.Epoch,
			Approved:       req.Approved,
			SetSafetyMode:  req.SetSafetyMode,
			SubmittedAt:    time.UnixMilli(req.SubmittedAtUnix).UTC(),
		})
		if err != nil {
			return nil, err
		}
		return ipc.ProposalResponse{Result: res}, nil

	case ipc.MsgEmergencyStop:
		var req ipc.EmergencyStopPayload
		if len(payload) > 0 {
			if err := decodeStrictPayload(payload, &req); err != nil {
				return nil, fmt.Errorf("broker: decode emergency stop: %w", err)
			}
		}
		// Authoritative server-side reason allowlist prevents QuietPeriod bypass via spoofed reasons (Pi P2-4).
		reason := domain.RevokeEscTerminate
		if req.Reason == domain.RevokeHumanTakeover || req.Reason == domain.RevokeEscPause {
			reason = req.Reason
		}
		d.broker.ClearWindowLock()
		timing := d.broker.HandleTakeover(reason, req.Detail)
		resp := ipc.EmergencyStopResponse{
			OldEpoch: timing.OldEpoch,
			NewEpoch: timing.NewEpoch,
		}
		if timing.CleanupErr != nil {
			resp.CleanupErr = timing.CleanupErr.Error()
		}
		return resp, nil

	case ipc.MsgSupervisorPing:
		d.supervisorConnected.Store(true)
		return ipc.SupervisorPingResponse{
			SessionID:      d.broker.sessionID,
			Epoch:          d.broker.epochs.Current(),
			PID:            os.Getpid(),
			MonitorHealthy: d.broker.monitorHealthy.Load(),
			LedgerHasOwned: d.broker.ledger.HasOwned(),
		}, nil

	case ipc.MsgBrokerStatus:
		actionVisual := d.broker.LastActionVisual()
		winLock := d.broker.WindowLock()
		d.broker.mu.Lock()
		owner := d.broker.writeOwnerID
		d.broker.mu.Unlock()
		return ipc.BrokerStatusResponse{
			SessionID:           d.broker.sessionID,
			Epoch:               d.broker.epochs.Current(),
			MonitorHealthy:      d.broker.monitorHealthy.Load(),
			ApprovalReady:       d.server.ApprovalConnected(),
			SupervisorReady:     d.supervisorConnected.Load(),
			Draining:            d.broker.IsDraining(),
			WriteOwnerID:        owner,
			LedgerHasOwned:      d.broker.ledger.HasOwned(),
			ApprovalTier:        string(d.broker.ApprovalTier()),
			WindowLockEnabled:   winLock.Enabled,
			LockedWindowID:      winLock.WindowID,
			LockedAppLabel:      winLock.AppLabel,
			LockdownModeEnabled: d.broker.LockdownModeEnabled(),
			ActionVisual:        actionVisual,
		}, nil

	default:
		return nil, ipc.ErrForbiddenRole
	}
}

// handleProvisionPeer enforces exact role-to-sibling-executable mapping, broker-assigned
// PrincipalIDs, singleton RoleApproval, and exclusive ticket files inside broker's private dir (Codex P0-2).
func (d *Daemon) handleProvisionPeer(req ipc.ProvisionPeerRequest) (ipc.ProvisionPeerResponse, error) {
	if req.PID <= 0 {
		return ipc.ProvisionPeerResponse{}, errors.New("broker: valid peer PID required")
	}
	expectedBase, ok := expectedExecutableForRole(req.Role)
	if !ok {
		return ipc.ProvisionPeerResponse{}, ipc.ErrForbiddenRole
	}
	if d.allowedBinDir == "" {
		return ipc.ProvisionPeerResponse{}, errors.New("broker: allowed binary directory not configured (fail-closed)")
	}
	canonBin, err := canonicalExecutablePath(req.BinaryPath)
	if err != nil {
		return ipc.ProvisionPeerResponse{}, fmt.Errorf("broker: reject untrusted peer binary: %w", err)
	}
	if !sameOSDir(filepath.Dir(canonBin), d.allowedBinDir) {
		return ipc.ProvisionPeerResponse{}, errors.New("broker: peer binary outside trusted sibling directory")
	}
	actualBase := filepath.Base(canonBin)
	if runtime.GOOS == "windows" {
		if !strings.EqualFold(actualBase, expectedBase+".exe") {
			return ipc.ProvisionPeerResponse{}, fmt.Errorf("broker: executable %q not allowed for role %s", actualBase, req.Role)
		}
	} else {
		if actualBase != expectedBase {
			return ipc.ProvisionPeerResponse{}, fmt.Errorf("broker: executable %q not allowed for role %s", actualBase, req.Role)
		}
	}

	var randID [16]byte
	if _, err := rand.Read(randID[:]); err != nil {
		return ipc.ProvisionPeerResponse{}, fmt.Errorf("broker: CSPRNG unavailable for peer identity: %w", err)
	}
	// Codex P0-02: 128-bit unpredictable PrincipalID prevents cross-restart SQLite/VFS ownership collisions!
	principalID := fmt.Sprintf("%s-%s", req.Role, hex.EncodeToString(randID[:]))
	expiresAt := time.Now().Add(ipc.DefaultTicketTTL).UTC().UnixMilli()

	// Codex P1-11 & P1-12: Re-check draining + singleton RoleApproval + principal registration atomically under d.mu.
	d.mu.Lock()
	if d.broker.IsDraining() {
		d.mu.Unlock()
		return ipc.ProvisionPeerResponse{}, ErrBrokerDraining
	}
	if req.Role == domain.RoleApproval {
		if d.server.ApprovalConnected() {
			d.mu.Unlock()
			return ipc.ProvisionPeerResponse{}, ipc.ErrApprovalAlreadyOpen
		}
		if d.approvalPrincipalID != "" {
			d.auth.RevokePrincipal(d.approvalPrincipalID)
			d.approvalPrincipalID = ""
		}
	}
	secret, err := d.auth.RegisterPrincipalWithTTL(principalID, req.Role, ipc.PeerIdentity{
		PID:        req.PID,
		BinaryPath: canonBin,
	}, ipc.DefaultTicketTTL)
	if err != nil {
		d.mu.Unlock()
		return ipc.ProvisionPeerResponse{}, err
	}
	if req.Role == domain.RoleApproval {
		d.approvalPrincipalID = principalID
	}
	d.mu.Unlock()
	defer clear(secret)

	ticketPath := filepath.Join(d.ticketDir, principalID+".ticket")
	if err := ipc.WriteTicketFileExclusive(ticketPath, ipc.Ticket{
		PrincipalID:     principalID,
		Role:            req.Role,
		SocketPath:      d.server.SocketPath(),
		SecretHex:       hex.EncodeToString(secret),
		ExpiresAtUnixMs: expiresAt,
	}); err != nil {
		d.mu.Lock()
		d.auth.RevokePrincipal(principalID)
		if req.Role == domain.RoleApproval && d.approvalPrincipalID == principalID {
			d.approvalPrincipalID = ""
		}
		d.mu.Unlock()
		return ipc.ProvisionPeerResponse{}, err
	}
	return ipc.ProvisionPeerResponse{
		PrincipalID:     principalID,
		TicketPath:      ticketPath,
		ExpiresAtUnixMs: expiresAt,
	}, nil
}

func expectedExecutableForRole(role domain.PrincipalRole) (string, bool) {
	switch role {
	case domain.RoleApproval:
		return "dive-approval", true
	case domain.RoleSupervisor:
		return "dive-supervisor", true
	case domain.RoleUI:
		return "dive", true
	case domain.RoleRuntime:
		return "dive-runtime", true
	case domain.RoleMCP:
		return "dive-mcp", true
	default:
		// RoleLauncher and unknown roles can NEVER be provisioned via MsgProvisionPeer.
		return "", false
	}
}

func canonicalExecutablePath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("empty executable path")
	}
	fi, err := os.Lstat(raw)
	if err != nil {
		return "", err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return "", errors.New("executable must be a regular non-symlink file")
	}
	resolved, err := filepath.EvalSymlinks(raw)
	if err != nil || resolved == "" {
		return "", errors.New("cannot resolve canonical executable path")
	}
	return filepath.Clean(resolved), nil
}

// sanitizeAnnotationsJSON validates Replay annotations strictly through dsl.ValidateAnnotation (Codex P2).
func sanitizeAnnotationsJSON(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 32*1024 {
		return ""
	}
	var cmds []dsl.AnnotationCommand
	if err := json.Unmarshal([]byte(raw), &cmds); err != nil || len(cmds) == 0 {
		return ""
	}
	valid := make([]dsl.AnnotationCommand, 0, len(cmds))
	for _, c := range cmds {
		if vc, err := dsl.ValidateAnnotation(c); err == nil {
			// Codex P2-12: redact free-text label content inside Replay annotations too.
			if vc.Text != "" {
				vc.Text = telemetry.RedactString(vc.Text)
			}
			valid = append(valid, vc)
		}
		if len(valid) >= 32 {
			break
		}
	}
	if len(valid) == 0 {
		return ""
	}
	b, err := json.Marshal(valid)
	if err != nil {
		return ""
	}
	return string(b)
}

func parseTaskStatus(s string) (store.TaskStatus, bool) {
	switch store.TaskStatus(s) {
	case store.TaskQueued, store.TaskActive, store.TaskPaused, store.TaskCompleted, store.TaskCancelled, store.TaskFailed:
		return store.TaskStatus(s), true
	default:
		return "", false
	}
}

func validDomainOutcome(o domain.Outcome) bool {
	switch o {
	case domain.OutcomeNotStarted, domain.OutcomeSubmitted, domain.OutcomeVerified,
		domain.OutcomeRejected, domain.OutcomeFailed, domain.OutcomeUnknown:
		return true
	default:
		return false
	}
}

// sanitizeStoreError maps internal SQLite/store errors into stable non-leaky IPC messages (Pi P2-6).
func sanitizeStoreError(err error) error {
	switch {
	case errors.Is(err, store.ErrAccessDenied):
		return errors.New("broker: access denied")
	case errors.Is(err, store.ErrTaskNotFound), errors.Is(err, store.ErrVFSNotFound):
		return errors.New("broker: resource not found")
	case errors.Is(err, store.ErrDuplicateActionID):
		return errors.New("broker: duplicate step action or sequence")
	case errors.Is(err, store.ErrClaimConflict):
		return errors.New("broker: task claim conflict")
	case errors.Is(err, store.ErrInvalidTaskID):
		return errors.New("broker: invalid task ID")
	case errors.Is(err, store.ErrInvalidVFSPath):
		return errors.New("broker: invalid VFS path")
	case errors.Is(err, store.ErrVFSFileTooLarge):
		return errors.New("broker: VFS content exceeds limit")
	case errors.Is(err, store.ErrVFSRevConflict):
		return errors.New("broker: VFS revision conflict")
	case errors.Is(err, store.ErrVFSPatchNoMatch):
		return errors.New("broker: VFS patch did not uniquely match")
	case errors.Is(err, store.ErrStoreClosed):
		return errors.New("broker: store closed")
	default:
		return errors.New("broker: storage operation rejected")
	}
}

// ComputeFrameDigest computes a deterministic SHA-256 hex digest of an observation's encoded pixels
// for pre-dispatch TOCTOU visual verification.
func ComputeFrameDigest(jpegBytes []byte) string {
	if len(jpegBytes) == 0 {
		return ""
	}
	sum := sha256.Sum256(jpegBytes)
	return "sha256:" + hex.EncodeToString(sum[:])
}
