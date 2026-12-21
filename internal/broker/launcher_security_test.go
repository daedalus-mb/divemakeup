package broker_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/broker"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
	"github.com/web-casa/divemakeup/internal/store"
)

type noopExec struct{}

func (noopExec) Execute(context.Context, domain.Action) (domain.Outcome, error) {
	return domain.OutcomeVerified, nil
}
func (noopExec) ReleaseKey(string) error    { return nil }
func (noopExec) ReleaseButton(string) error { return nil }

func fakeVerifier(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
	return domain.ObservationSnapshot{
		ObservationID: p.ObservationID,
		SessionID:     p.SessionID,
		Epoch:         p.Epoch,
		CapturedAt:    time.Now(),
		ActiveWindow: domain.WindowIdentity{
			WindowID:             "w1",
			PID:                  100,
			ProcessStartUnixNano: 1,
			AppID:                "com.example.app",
			Title:                "App",
			Integrity:            domain.IntegrityMedium,
			Bounds:               domain.Rect{X: 0, Y: 0, Width: 1000, Height: 800},
		},
	}, nil
}

func makeShortRunDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "dv-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	if runtime.GOOS != "windows" && ipc.ValidateSocketPath(filepath.Join(d, "b.sock")) != nil {
		_ = os.RemoveAll(d)
		d, err = os.MkdirTemp("/tmp", "dv-")
		if err != nil {
			t.Fatalf("MkdirTemp /tmp: %v", err)
		}
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return d
}

func touchSiblingBin(t *testing.T, dir, base string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		base += ".exe"
	}
	p := filepath.Join(dir, base)
	if err := os.WriteFile(p, []byte("stub"), 0o700); err != nil {
		t.Fatalf("write sibling bin %s: %v", base, err)
	}
	resolved, err := filepath.EvalSymlinks(p)
	if err == nil && resolved != "" {
		return resolved
	}
	return p
}

func TestADR0004LauncherBootstrapRoleUIReadOnlyAndLatchedDrain(t *testing.T) {
	runDir := makeShortRunDir(t)
	binDir := filepath.Join(runDir, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatalf("mkdir binDir: %v", err)
	}
	launcherBin := touchSiblingBin(t, binDir, "dive-launcher")
	diveBin := touchSiblingBin(t, binDir, "dive")
	approvalBin := touchSiblingBin(t, binDir, "dive-approval")
	mcpBin := touchSiblingBin(t, binDir, "dive-mcp")
	outsideDir := makeShortRunDir(t)
	evilBin := touchSiblingBin(t, outsideDir, "dive-approval")

	st, err := store.Open(filepath.Join(runDir, "st.db"), "")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	// Seed a task + step with both valid and invalid annotations & secret-looking summary to verify MsgTaskSteps redaction.
	ctx := context.Background()
	if _, err := st.CreateTask(ctx, "task_rep1", "Replay Demo", "demo", "rt-1"); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if _, err := st.RecordPendingStep(ctx, store.TaskStep{
		TaskID:          "task_rep1",
		Seq:             1,
		ActionID:        "act-rep-1",
		Epoch:           1,
		ActionKind:      "move",
		Summary:         "Bearer sk-secret-token-1234567890",
		AnnotationsJSON: `[{"Op":"circle","ID":"c1","Points":[{"X":100,"Y":100}],"Radius":20,"Color":"blue"}]`,
	}); err != nil {
		t.Fatalf("RecordPendingStep: %v", err)
	}

	// Reject >96-byte AF_UNIX socket paths fail-closed (Codex P1).
	longSock := filepath.Join(runDir, strings.Repeat("a", 100)+".sock")
	if err := ipc.ValidateSocketPath(longSock); !errors.Is(err, ipc.ErrSocketPathTooLong) {
		t.Fatalf("expected ErrSocketPathTooLong, got %v", err)
	}

	var curPeer atomic.Value
	curPeer.Store(ipc.PeerIdentity{PID: 5001, BinaryPath: launcherBin})

	var shutdownCalled atomic.Bool
	daemon, err := broker.NewDaemon(broker.DaemonConfig{
		SocketPath:    filepath.Join(runDir, "b.sock"),
		Store:         st,
		AllowedBinDir: binDir,
		TicketDir:     filepath.Join(runDir, "t"),
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) {
			return curPeer.Load().(ipc.PeerIdentity), nil
		},
		BrokerConfig: broker.Config{
			SessionID: "sess-adr4",
			Executor:  noopExec{},
			Verifier:  fakeVerifier,
		},
		OnShutdown: func() { shutdownCalled.Store(true) },
	})
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	defer func() { _ = daemon.Close() }()
	daemon.Broker().SetTakeoverMonitorHealthy(true)

	// Codex P0-03: RegisterLauncherBootstrap MUST reject sibling binaries that are not dive-launcher!
	sec := make([]byte, 32)
	_, _ = rand.Read(sec)
	if err := daemon.RegisterLauncherBootstrap(ipc.LauncherBootstrap{
		PrincipalID:    "bad-launcher",
		LauncherPID:    5001,
		LauncherBinary: diveBin,
		SecretHex:      hex.EncodeToString(sec),
		IssuedAtUnixMs: time.Now().UTC().UnixMilli(),
	}, sec); err == nil {
		t.Fatal("SECURITY FAILURE (Codex P0-03): non-launcher sibling binary accepted as RoleLauncher!")
	}

	// 1. Register sole RoleLauncher via inherited-pipe bootstrap secret (Codex P0-1).
	boot := ipc.LauncherBootstrap{
		PrincipalID:    "launcher-main",
		LauncherPID:    5001,
		LauncherBinary: launcherBin,
		SecretHex:      hex.EncodeToString(sec),
		IssuedAtUnixMs: time.Now().UTC().UnixMilli(),
	}
	if err := daemon.RegisterLauncherBootstrap(boot, sec); err != nil {
		t.Fatalf("RegisterLauncherBootstrap: %v", err)
	}
	// Duplicate launcher registration MUST fail closed.
	if err := daemon.RegisterLauncherBootstrap(boot, sec); err == nil {
		t.Fatal("expected duplicate launcher bootstrap rejection")
	}

	launcherClient, err := ipc.Dial(ctx, daemon.Server().SocketPath(), "launcher-main", sec)
	clear(sec)
	if err != nil {
		t.Fatalf("dial launcher: %v", err)
	}
	defer func() { _ = launcherClient.Close() }()

	// 2. Codex P0-2: MsgProvisionPeer MUST enforce exact role-to-executable mapping & block outside/escalation binaries.
	var badProv ipc.ProvisionPeerResponse
	// Wrong sibling binary for RoleApproval (dive instead of dive-approval).
	if err := launcherClient.Call(ctx, ipc.MsgProvisionPeer, ipc.ProvisionPeerRequest{
		Role: domain.RoleApproval, PID: 5002, BinaryPath: diveBin,
	}, &badProv); err == nil {
		t.Fatal("SECURITY FAILURE: dive binary provisioned as RoleApproval!")
	}
	// Binary outside AllowedBinDir.
	if err := launcherClient.Call(ctx, ipc.MsgProvisionPeer, ipc.ProvisionPeerRequest{
		Role: domain.RoleApproval, PID: 5002, BinaryPath: evilBin,
	}, &badProv); err == nil {
		t.Fatal("SECURITY FAILURE: external binary provisioned as RoleApproval!")
	}
	// Provisioning another RoleLauncher MUST be forbidden.
	if err := launcherClient.Call(ctx, ipc.MsgProvisionPeer, ipc.ProvisionPeerRequest{
		Role: domain.RoleLauncher, PID: 5002, BinaryPath: launcherBin,
	}, &badProv); err == nil {
		t.Fatal("SECURITY FAILURE: RoleLauncher provisioned via MsgProvisionPeer!")
	}
	// Exact matching sibling binaries SUCCEED.
	var uiProv ipc.ProvisionPeerResponse
	if err := launcherClient.Call(ctx, ipc.MsgProvisionPeer, ipc.ProvisionPeerRequest{
		Role: domain.RoleUI, PID: 5003, BinaryPath: diveBin,
	}, &uiProv); err != nil || uiProv.TicketPath == "" {
		t.Fatalf("provision RoleUI failed: resp=%+v err=%v", uiProv, err)
	}
	var appProv ipc.ProvisionPeerResponse
	if err := launcherClient.Call(ctx, ipc.MsgProvisionPeer, ipc.ProvisionPeerRequest{
		Role: domain.RoleApproval, PID: 5004, BinaryPath: approvalBin,
	}, &appProv); err != nil || appProv.TicketPath == "" {
		t.Fatalf("provision RoleApproval failed: resp=%+v err=%v", appProv, err)
	}
	// Verify mcp sibling binary works too.
	var mcpProv ipc.ProvisionPeerResponse
	if err := launcherClient.Call(ctx, ipc.MsgProvisionPeer, ipc.ProvisionPeerRequest{
		Role: domain.RoleMCP, PID: 5005, BinaryPath: mcpBin,
	}, &mcpProv); err != nil || mcpProv.TicketPath == "" {
		t.Fatalf("provision RoleMCP failed: resp=%+v err=%v", mcpProv, err)
	}

	// 3. Codex P0-3: Verify RoleUI has STRICTLY ZERO write authority on SafetyBroker, while read-only Replay works!
	uiTicket, uiSec, err := ipc.ConsumeTicketFile(uiProv.TicketPath)
	if err != nil {
		t.Fatalf("ConsumeTicketFile ui: %v", err)
	}
	curPeer.Store(ipc.PeerIdentity{PID: 5003, BinaryPath: diveBin})
	uiClient, err := ipc.Dial(ctx, uiTicket.SocketPath, uiTicket.PrincipalID, uiSec)
	clear(uiSec)
	if err != nil {
		t.Fatalf("dial RoleUI: %v", err)
	}
	defer func() { _ = uiClient.Close() }()

	// Every forbidden message for RoleUI MUST fail!
	forbiddenCalls := []struct {
		msg string
		req any
	}{
		{ipc.MsgLeaseAcquire, ipc.LeaseRequest{}},
		{ipc.MsgActionProposal, ipc.ProposalRequest{}},
		{ipc.MsgTaskCreate, ipc.TaskCreateRequest{ID: "task_ui_bad", Title: "Bad", Prompt: "x"}},
		{ipc.MsgTaskClaim, ipc.TaskClaimRequest{TaskID: "task_rep1"}},
		{ipc.MsgTaskUpdateStatus, ipc.TaskStatusUpdateRequest{TaskID: "task_rep1", ClaimGen: 1, Status: "completed"}},
		{ipc.MsgVFSPatch, ipc.VFSPatchRequest{Path: "memory.md", NewText: "hack"}},
		{ipc.MsgStepRecordPending, ipc.StepPendingRequest{TaskID: "task_rep1", ClaimGen: 1, Seq: 2, ActionID: "x"}},
		{ipc.MsgStepFinalize, ipc.StepFinalizeRequest{TaskID: "task_rep1", ClaimGen: 1, ActionID: "act-rep-1"}},
		{ipc.MsgProvisionPeer, ipc.ProvisionPeerRequest{Role: domain.RoleMCP, PID: 99, BinaryPath: mcpBin}},
		{ipc.MsgBrokerShutdown, ipc.BrokerShutdownRequest{Reason: "spoof"}},
		{ipc.MsgUserIntent, ipc.UserIntentRequest{Action: "enable_execution", ConsentAcknowledged: true}},
	}
	for _, tc := range forbiddenCalls {
		if err := uiClient.Call(ctx, tc.msg, tc.req, nil); err == nil {
			t.Fatalf("SECURITY FAILURE (Codex P0-3): RoleUI was allowed to call %s!", tc.msg)
		}
	}

	// Read-only RoleUI Replay queries SUCCEED and redact secret-like tokens in step summaries!
	// Codex P2-12: NEVER print raw step structs on failure diagnostics.
	var stepsResp ipc.TaskStepsResponse
	if err := uiClient.Call(ctx, ipc.MsgTaskSteps, ipc.TaskStepsRequest{TaskID: "task_rep1", Limit: 10}, &stepsResp); err != nil {
		t.Fatalf("RoleUI MsgTaskSteps failed: %v", err)
	}
	if len(stepsResp.Steps) != 1 || strings.Contains(stepsResp.Steps[0].Summary, "sk-secret-token") {
		t.Fatalf("Replay redaction check failed: count=%d field=Summary leaked=%v",
			len(stepsResp.Steps), len(stepsResp.Steps) > 0 && strings.Contains(stepsResp.Steps[0].Summary, "sk-secret-token"))
	}

	// 4. Codex P1: MsgBrokerShutdown latches permanent draining state, cleans ledger, and blocks new provisioning/leases!
	var shutResp ipc.BrokerShutdownResponse
	if err := launcherClient.Call(ctx, ipc.MsgBrokerShutdown, ipc.BrokerShutdownRequest{Reason: "user disabled execution"}, &shutResp); err != nil {
		t.Fatalf("MsgBrokerShutdown failed: %v", err)
	}
	if !shutResp.Cleaned || !daemon.Broker().IsDraining() {
		t.Fatalf("expected clean latched draining state, got resp=%+v draining=%v", shutResp, daemon.Broker().IsDraining())
	}
	if err := launcherClient.Call(ctx, ipc.MsgProvisionPeer, ipc.ProvisionPeerRequest{
		Role: domain.RoleMCP, PID: 5006, BinaryPath: mcpBin,
	}, &badProv); err == nil {
		t.Fatal("expected provisioning rejected while broker is draining")
	}
	if err := daemon.Broker().AcquireWriteLease("late-mcp", domain.RoleMCP); !errors.Is(err, broker.ErrBrokerDraining) {
		t.Fatalf("expected ErrBrokerDraining after shutdown drain, got %v", err)
	}
	deadline := time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) && !shutdownCalled.Load() {
		time.Sleep(10 * time.Millisecond)
	}
	if !shutdownCalled.Load() {
		t.Fatal("expected OnShutdown callback after MsgBrokerShutdown")
	}

	// 5. Codex P0-02: Two separate broker lifecycles sharing the same SQLite DB MUST generate
	// unpredictable 128-bit CSPRNG PrincipalIDs so a restarted MCP session NEVER inherits old task ownership!
	if !strings.HasPrefix(mcpProv.PrincipalID, "mcp-") || len(mcpProv.PrincipalID) < 36 {
		t.Fatalf("expected 128-bit CSPRNG MCP principal ID, got len=%d", len(mcpProv.PrincipalID))
	}
	if _, err := st.CreateTask(ctx, "task_mcp_prev", "Secret Old Task", "private", mcpProv.PrincipalID); err != nil {
		t.Fatalf("seed old MCP task: %v", err)
	}
	daemon2, err := broker.NewDaemon(broker.DaemonConfig{
		SocketPath:    filepath.Join(runDir, "b2.sock"),
		Store:         st,
		AllowedBinDir: binDir,
		TicketDir:     filepath.Join(runDir, "t2"),
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) {
			return curPeer.Load().(ipc.PeerIdentity), nil
		},
		BrokerConfig: broker.Config{
			SessionID: "sess-adr4-2",
			Executor:  noopExec{},
			Verifier:  fakeVerifier,
		},
	})
	if err != nil {
		t.Fatalf("NewDaemon 2: %v", err)
	}
	defer func() { _ = daemon2.Close() }()
	sec2 := make([]byte, 32)
	_, _ = rand.Read(sec2)
	curPeer.Store(ipc.PeerIdentity{PID: 6001, BinaryPath: launcherBin})
	if err := daemon2.RegisterLauncherBootstrap(ipc.LauncherBootstrap{
		PrincipalID:    "launcher-2",
		LauncherPID:    6001,
		LauncherBinary: launcherBin,
		SecretHex:      hex.EncodeToString(sec2),
		IssuedAtUnixMs: time.Now().UTC().UnixMilli(),
	}, sec2); err != nil {
		t.Fatalf("RegisterLauncherBootstrap 2: %v", err)
	}
	lc2, err := ipc.Dial(ctx, daemon2.Server().SocketPath(), "launcher-2", sec2)
	clear(sec2)
	if err != nil {
		t.Fatalf("dial launcher 2: %v", err)
	}
	defer func() { _ = lc2.Close() }()
	var mcpProv2 ipc.ProvisionPeerResponse
	if err := lc2.Call(ctx, ipc.MsgProvisionPeer, ipc.ProvisionPeerRequest{
		Role: domain.RoleMCP, PID: 6002, BinaryPath: mcpBin,
	}, &mcpProv2); err != nil {
		t.Fatalf("provision MCP 2: %v", err)
	}
	if mcpProv2.PrincipalID == mcpProv.PrincipalID {
		t.Fatal("SECURITY FAILURE (Codex P0-02): restarted broker reused previous MCP PrincipalID!")
	}
	t2, s2, err := ipc.ConsumeTicketFile(mcpProv2.TicketPath)
	if err != nil {
		t.Fatalf("consume MCP 2 ticket: %v", err)
	}
	curPeer.Store(ipc.PeerIdentity{PID: 6002, BinaryPath: mcpBin})
	mcp2Client, err := ipc.Dial(ctx, t2.SocketPath, t2.PrincipalID, s2)
	clear(s2)
	if err != nil {
		t.Fatalf("dial MCP 2: %v", err)
	}
	defer func() { _ = mcp2Client.Close() }()
	var list2 ipc.TaskListResponse
	if err := mcp2Client.Call(ctx, ipc.MsgTaskList, ipc.TaskListRequest{Limit: 20}, &list2); err != nil {
		t.Fatalf("MCP 2 list tasks: %v", err)
	}
	if len(list2.Tasks) != 0 {
		t.Fatalf("SECURITY FAILURE (Codex P0-02): new MCP session saw %d tasks from previous broker lifecycle!", len(list2.Tasks))
	}
}

type blockingReleaseExec struct {
	releaseStarted chan struct{}
	allowRelease   chan struct{}
}

func (e *blockingReleaseExec) Execute(context.Context, domain.Action) (domain.Outcome, error) {
	return domain.OutcomeVerified, nil
}
func (e *blockingReleaseExec) ReleaseKey(string) error {
	select {
	case e.releaseStarted <- struct{}{}:
	default:
	}
	<-e.allowRelease
	return nil
}
func (e *blockingReleaseExec) ReleaseButton(string) error { return nil }

// TestWriterDisconnectLinearizesTakeoverBeforeNextLease verifies the real-OS Windows 11 race fix:
// a new writer MUST NOT acquire the write lease while the previous writer's disconnect HandleTakeover
// cleanup is still executing, guaranteeing the next writer observes the post-takeover Epoch and never
// gets its freshly acquired lease or held inputs revoked by the prior writer's teardown.
func TestWriterDisconnectLinearizesTakeoverBeforeNextLease(t *testing.T) {
	exec := &blockingReleaseExec{
		releaseStarted: make(chan struct{}, 1),
		allowRelease:   make(chan struct{}),
	}
	ledger := broker.NewInputLedger("sess-lin", 1, "")
	sb, err := broker.NewSafetyBroker(broker.Config{
		SessionID:       "sess-lin",
		Ledger:          ledger,
		Executor:        exec,
		Verifier:        fakeVerifier,
		RelaxedApproval: true,
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	sb.SetTakeoverMonitorHealthy(true)

	rt := ipc.VerifiedPrincipal{PrincipalID: "rt-old", Role: domain.RoleRuntime, InstanceGen: 1}
	if err := sb.AcquireWriteLeaseForPrincipal(rt); err != nil {
		t.Fatalf("rt acquire lease: %v", err)
	}
	// Hold a key under rt so HandleTakeover blocks in ReleaseKey during disconnect teardown.
	if _, err := sb.ProposeVerified(context.Background(), rt, domain.ActionProposal{
		SessionID:     "sess-lin",
		Epoch:         sb.CurrentEpoch(),
		ActionID:      "act-hold-shift",
		ObservationID: "obs-1",
		Action:        domain.Action{Kind: domain.ActionPress, Keys: []string{"shift"}, Hold: true, BaseRisk: domain.RiskL1LowImpact},
	}); err != nil {
		t.Fatalf("hold shift: %v", err)
	}

	discDone := make(chan struct{})
	go func() {
		sb.OnPrincipalInstanceDisconnect(rt.PrincipalID, rt.InstanceGen)
		close(discDone)
	}()

	select {
	case <-exec.releaseStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for disconnect HandleTakeover to reach ReleaseKey")
	}

	// While rt's disconnect cleanup is still blocked in ReleaseKey, neither a new writer nor rt itself may acquire the lease!
	mcp := ipc.VerifiedPrincipal{PrincipalID: "mcp-new", Role: domain.RoleMCP, InstanceGen: 2}
	if err := sb.AcquireWriteLeaseForPrincipal(mcp); !errors.Is(err, broker.ErrWriteLeaseConflict) {
		t.Fatalf("expected ErrWriteLeaseConflict while old writer teardown is in flight, got %v", err)
	}
	if err := sb.AcquireWriteLeaseForPrincipal(rt); !errors.Is(err, broker.ErrWriteLeaseConflict) {
		t.Fatalf("expected disconnecting writer re-acquire rejected, got %v", err)
	}

	// Unblock ReleaseKey; once disconnect finishes, mcp acquires the lease at the post-takeover Epoch.
	close(exec.allowRelease)
	select {
	case <-discDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for disconnect cleanup completion")
	}

	if err := sb.AcquireWriteLeaseForPrincipal(mcp); err != nil {
		t.Fatalf("mcp acquire after linearized teardown: %v", err)
	}
	postEpoch := sb.CurrentEpoch()
	if postEpoch < 2 {
		t.Fatalf("expected post-takeover epoch >= 2, got %d", postEpoch)
	}
	obsResp, err := sb.Observe(context.Background(), mcp, ipc.BrokerObserveRequest{})
	if err != nil || obsResp.ObservationID == "" {
		t.Fatalf("observe by new writer failed: resp=%+v err=%v", obsResp, err)
	}
	if _, err := sb.ProposeVerified(context.Background(), mcp, domain.ActionProposal{
		SessionID:     "sess-lin",
		Epoch:         postEpoch,
		ActionID:      "act-after-handoff",
		ObservationID: obsResp.ObservationID,
		Action:        domain.Action{Kind: domain.ActionMove, TargetPoint: domain.Point{X: 200, Y: 200}, BaseRisk: domain.RiskL1LowImpact},
	}); err != nil {
		t.Fatalf("proposal by new writer at post-takeover epoch failed: %v", err)
	}
}

func TestSetApprovalTierRoleLauncherOnlyAndStatus(t *testing.T) {
	runDir := makeShortRunDir(t)
	binDir := filepath.Join(runDir, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatalf("mkdir binDir: %v", err)
	}
	launcherBin := touchSiblingBin(t, binDir, "dive-launcher")
	diveBin := touchSiblingBin(t, binDir, "dive")
	runtimeBin := touchSiblingBin(t, binDir, "dive-runtime")
	mcpBin := touchSiblingBin(t, binDir, "dive-mcp")

	var curPeer atomic.Value
	curPeer.Store(ipc.PeerIdentity{PID: 7001, BinaryPath: launcherBin})

	daemon, err := broker.NewDaemon(broker.DaemonConfig{
		SocketPath:    filepath.Join(runDir, "b.sock"),
		AllowedBinDir: binDir,
		TicketDir:     filepath.Join(runDir, "t"),
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) {
			return curPeer.Load().(ipc.PeerIdentity), nil
		},
		BrokerConfig: broker.Config{
			SessionID: "sess-tier",
			Executor:  noopExec{},
			Verifier:  fakeVerifier,
		},
	})
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	defer func() { _ = daemon.Close() }()

	if got := daemon.Broker().ApprovalTier(); got != broker.ApprovalTierStandard {
		t.Fatalf("initial ApprovalTier = %q, want %q", got, broker.ApprovalTierStandard)
	}

	ctx := context.Background()
	sec := make([]byte, 32)
	_, _ = rand.Read(sec)
	if err := daemon.RegisterLauncherBootstrap(ipc.LauncherBootstrap{
		PrincipalID:    "launcher-tier",
		LauncherPID:    7001,
		LauncherBinary: launcherBin,
		SecretHex:      hex.EncodeToString(sec),
		IssuedAtUnixMs: time.Now().UTC().UnixMilli(),
	}, sec); err != nil {
		t.Fatalf("RegisterLauncherBootstrap: %v", err)
	}
	launcherClient, err := ipc.Dial(ctx, daemon.Server().SocketPath(), "launcher-tier", sec)
	clear(sec)
	if err != nil {
		t.Fatalf("dial launcher: %v", err)
	}
	defer func() { _ = launcherClient.Close() }()

	// RoleLauncher switches cleanly across all 3 allowed tiers and status reflects each change.
	for _, wantTier := range []broker.ApprovalTier{
		broker.ApprovalTierRelaxedSafe,
		broker.ApprovalTierStandard,
		broker.ApprovalTierStrict,
		broker.ApprovalTierRelaxedSafe,
	} {
		var resp ipc.SetApprovalTierResponse
		if err := launcherClient.Call(ctx, ipc.MsgSetApprovalTier, ipc.SetApprovalTierRequest{
			Tier: string(wantTier),
		}, &resp); err != nil {
			t.Fatalf("MsgSetApprovalTier(%s) failed: %v", wantTier, err)
		}
		if resp.Tier != string(wantTier) || daemon.Broker().ApprovalTier() != wantTier {
			t.Fatalf("tier mismatch after set %s: resp=%q broker=%q", wantTier, resp.Tier, daemon.Broker().ApprovalTier())
		}
		var stResp ipc.BrokerStatusResponse
		if err := launcherClient.Call(ctx, ipc.MsgBrokerStatus, nil, &stResp); err != nil {
			t.Fatalf("MsgBrokerStatus failed: %v", err)
		}
		if stResp.ApprovalTier != string(wantTier) {
			t.Fatalf("BrokerStatusResponse.ApprovalTier = %q, want %q", stResp.ApprovalTier, wantTier)
		}
	}

	// Forbidden "never", empty, and unknown tiers fail closed without changing active tier.
	for _, badTier := range []string{"never", "", "bypass", "always"} {
		var resp ipc.SetApprovalTierResponse
		if err := launcherClient.Call(ctx, ipc.MsgSetApprovalTier, ipc.SetApprovalTierRequest{
			Tier: badTier,
		}, &resp); err == nil {
			t.Fatalf("SECURITY FAILURE: MsgSetApprovalTier accepted forbidden tier %q", badTier)
		}
		if daemon.Broker().ApprovalTier() != broker.ApprovalTierRelaxedSafe {
			t.Fatalf("rejected tier %q mutated active tier to %q", badTier, daemon.Broker().ApprovalTier())
		}
	}

	// Non-launcher roles (RoleRuntime, RoleMCP, RoleUI) MUST be denied MsgSetApprovalTier.
	deniedPeers := []struct {
		role domain.PrincipalRole
		pid  int
		bin  string
	}{
		{role: domain.RoleRuntime, pid: 7002, bin: runtimeBin},
		{role: domain.RoleMCP, pid: 7003, bin: mcpBin},
		{role: domain.RoleUI, pid: 7004, bin: diveBin},
	}
	for _, p := range deniedPeers {
		var prov ipc.ProvisionPeerResponse
		if err := launcherClient.Call(ctx, ipc.MsgProvisionPeer, ipc.ProvisionPeerRequest{
			Role: p.role, PID: p.pid, BinaryPath: p.bin,
		}, &prov); err != nil {
			t.Fatalf("provision %s failed: %v", p.role, err)
		}
		tk, s, err := ipc.ConsumeTicketFile(prov.TicketPath)
		if err != nil {
			t.Fatalf("consume ticket for %s: %v", p.role, err)
		}
		curPeer.Store(ipc.PeerIdentity{PID: p.pid, BinaryPath: p.bin})
		c, err := ipc.Dial(ctx, tk.SocketPath, tk.PrincipalID, s)
		clear(s)
		if err != nil {
			t.Fatalf("dial %s: %v", p.role, err)
		}
		var resp ipc.SetApprovalTierResponse
		callErr := c.Call(ctx, ipc.MsgSetApprovalTier, ipc.SetApprovalTierRequest{
			Tier: string(broker.ApprovalTierStrict),
		}, &resp)
		_ = c.Close()
		if callErr == nil {
			t.Fatalf("SECURITY FAILURE: role %s was allowed to call MsgSetApprovalTier!", p.role)
		}
		if daemon.Broker().ApprovalTier() != broker.ApprovalTierRelaxedSafe {
			t.Fatalf("denied call from %s mutated active tier to %q", p.role, daemon.Broker().ApprovalTier())
		}
	}

	// After shutdown drain latches, even RoleLauncher cannot change approval tier.
	curPeer.Store(ipc.PeerIdentity{PID: 7001, BinaryPath: launcherBin})
	var shutResp ipc.BrokerShutdownResponse
	if err := launcherClient.Call(ctx, ipc.MsgBrokerShutdown, ipc.BrokerShutdownRequest{Reason: "test drain"}, &shutResp); err != nil {
		t.Fatalf("MsgBrokerShutdown failed: %v", err)
	}
	var postDrainResp ipc.SetApprovalTierResponse
	if err := launcherClient.Call(ctx, ipc.MsgSetApprovalTier, ipc.SetApprovalTierRequest{
		Tier: string(broker.ApprovalTierStrict),
	}, &postDrainResp); err == nil {
		t.Fatal("expected MsgSetApprovalTier rejected while broker is draining")
	}
	if err := daemon.Broker().SetApprovalTier(broker.ApprovalTierStrict); !errors.Is(err, broker.ErrBrokerDraining) {
		t.Fatalf("expected direct SetApprovalTier while draining to return ErrBrokerDraining, got %v", err)
	}
	if daemon.Broker().ApprovalTier() != broker.ApprovalTierRelaxedSafe {
		t.Fatalf("draining SetApprovalTier mutated tier to %q", daemon.Broker().ApprovalTier())
	}
}

type countingExec struct {
	calls atomic.Int32
}

func (e *countingExec) Execute(context.Context, domain.Action) (domain.Outcome, error) {
	e.calls.Add(1)
	return domain.OutcomeVerified, nil
}
func (e *countingExec) ReleaseKey(string) error    { return nil }
func (e *countingExec) ReleaseButton(string) error { return nil }

func TestSetApprovalTierCancelsVerifyAndBlocksExecute(t *testing.T) {
	for _, tc := range []struct {
		name            string
		respectCtxDone  bool
		blockVerifierOn int32
	}{
		{name: "respects_ctx_cancel_in_dispatch", respectCtxDone: true, blockVerifierOn: 2},
		{name: "ignores_ctx_cancel_in_dispatch", respectCtxDone: false, blockVerifierOn: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exec := &countingExec{}
			var verifyCalls atomic.Int32
			entered := make(chan struct{}, 1)
			release := make(chan struct{})
			var verifyCtxCancelled atomic.Bool

			verifier := func(ctx context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
				if verifyCalls.Add(1) == tc.blockVerifierOn {
					select {
					case entered <- struct{}{}:
					default:
					}
					if tc.respectCtxDone {
						select {
						case <-release:
						case <-ctx.Done():
							verifyCtxCancelled.Store(true)
						}
					} else {
						<-release
					}
				}
				return domain.ObservationSnapshot{
					ObservationID: p.ObservationID,
					SessionID:     p.SessionID,
					Epoch:         p.Epoch,
					CapturedAt:    time.Now(),
					ActiveWindow: domain.WindowIdentity{
						WindowID:             "w1",
						PID:                  100,
						ProcessStartUnixNano: 1,
						AppID:                "com.example.app",
						Title:                "App",
						Integrity:            domain.IntegrityMedium,
						Bounds:               domain.Rect{X: 0, Y: 0, Width: 1000, Height: 800},
					},
				}, nil
			}

			sb, err := broker.NewSafetyBroker(broker.Config{
				SessionID:       "sess-policy-race",
				Executor:        exec,
				Verifier:        verifier,
				RelaxedApproval: true,
			})
			if err != nil {
				t.Fatalf("NewSafetyBroker: %v", err)
			}
			sb.SetTakeoverMonitorHealthy(true)

			rt := ipc.VerifiedPrincipal{PrincipalID: "rt-race", Role: domain.RoleRuntime, InstanceGen: 1}
			if err := sb.AcquireWriteLeaseForPrincipal(rt); err != nil {
				t.Fatalf("AcquireWriteLeaseForPrincipal: %v", err)
			}

			errCh := make(chan error, 1)
			go func() {
				_, pErr := sb.ProposeVerified(context.Background(), rt, domain.ActionProposal{
					SessionID:     "sess-policy-race",
					Epoch:         sb.CurrentEpoch(),
					ActionID:      "act-race-1",
					ObservationID: "obs-race-1",
					Action: domain.Action{
						Kind:        domain.ActionClick,
						TargetPoint: domain.Point{X: 100, Y: 100},
						BaseRisk:    domain.RiskL2Interactive,
						Summary:     "click toolbar button",
					},
				})
				errCh <- pErr
			}()

			select {
			case <-entered:
			case pErr := <-errCh:
				t.Fatalf("ProposeVerified returned before dispatch verify: %v", pErr)
			case <-time.After(2 * time.Second):
				t.Fatal("timed out waiting for verifier to block inside dispatch")
			}

			if err := sb.SetApprovalTier(broker.ApprovalTierStrict); err != nil {
				close(release)
				t.Fatalf("SetApprovalTier(strict): %v", err)
			}
			close(release)

			select {
			case pErr := <-errCh:
				if !errors.Is(pErr, broker.ErrInvalidApproval) {
					t.Fatalf("expected ErrInvalidApproval when policy changed during verification, got %v", pErr)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("timed out waiting for ProposeVerified to return")
			}
			if exec.calls.Load() != 0 {
				t.Fatalf("SECURITY FAILURE: executor called %d times after SetApprovalTier(strict)", exec.calls.Load())
			}
			if tc.respectCtxDone && !verifyCtxCancelled.Load() {
				t.Fatal("expected SetApprovalTier to cancel in-flight verify context")
			}
		})
	}
}
