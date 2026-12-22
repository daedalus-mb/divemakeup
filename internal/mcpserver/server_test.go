package mcpserver_test

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/web-casa/divemakeup/internal/broker"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
	"github.com/web-casa/divemakeup/internal/mcpserver"
	"github.com/web-casa/divemakeup/internal/store"
)

func TestMCPServerVersionAndOpenURLAppField(t *testing.T) {
	if mcpserver.ServerVersion != "0.7.12" {
		t.Fatalf("expected ServerVersion 0.7.12, got %q", mcpserver.ServerVersion)
	}

	var mu sync.Mutex
	var gotProps []domain.ActionProposal
	stub := &recordingMCPBackend{
		onPropose: func(p domain.ActionProposal) (domain.ActionResult, error) {
			mu.Lock()
			gotProps = append(gotProps, p)
			mu.Unlock()
			return domain.ActionResult{ActionID: p.ActionID, Epoch: p.Epoch, Outcome: domain.OutcomeVerified}, nil
		},
	}
	srv, err := mcpserver.NewServer(stub)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ctx := context.Background()
	stT, clT := mcp.NewInMemoryTransports()
	srvCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- srv.Run(srvCtx, stT) }()

	cli := mcp.NewClient(&mcp.Implementation{Name: "test-host", Version: "1.0.0"}, nil)
	session, err := cli.Connect(ctx, clT, nil)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() {
		_ = session.Close()
		cancel()
		<-done
	}()

	// 1. open_url passes trimmed app field to backend.
	res1, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "divemakeup_propose_action",
		Arguments: map[string]any{
			"action_id":      "mcp-open-url-1",
			"session_id":     "sess-1",
			"epoch":          1,
			"observation_id": "obs-1",
			"kind":           "open_url",
			"text":           "https://www.google.com",
			"app":            "  Safari  ",
		},
	})
	if err != nil || res1.IsError {
		t.Fatalf("open_url propose failed: res=%+v err=%v", res1, err)
	}

	// 2. Non-open_url passes app through so SafetyBroker enforces fail-closed rejection.
	res2, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "divemakeup_propose_action",
		Arguments: map[string]any{
			"action_id":      "mcp-click-app-1",
			"session_id":     "sess-1",
			"epoch":          1,
			"observation_id": "obs-2",
			"kind":           "click",
			"x":              10,
			"y":              20,
			"app":            "Safari",
		},
	})
	if err != nil || res2.IsError {
		t.Fatalf("click with app propose failed unexpectedly at stub: res=%+v err=%v", res2, err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(gotProps) != 2 {
		t.Fatalf("expected 2 proposals, got %d", len(gotProps))
	}
	if gotProps[0].Action.Kind != domain.ActionOpenURL || gotProps[0].Action.Text != "https://www.google.com" || gotProps[0].Action.App != "Safari" {
		t.Fatalf("unexpected open_url proposal: %+v", gotProps[0].Action)
	}
	if gotProps[1].Action.Kind != domain.ActionClick || gotProps[1].Action.App != "Safari" {
		t.Fatalf("expected click proposal to pass app through for broker rejection, got %+v", gotProps[1].Action)
	}
}

type recordingMCPBackend struct {
	onPropose func(domain.ActionProposal) (domain.ActionResult, error)
}

func (b *recordingMCPBackend) Status(context.Context) (ipc.BrokerStatusResponse, error) {
	return ipc.BrokerStatusResponse{}, nil
}
func (b *recordingMCPBackend) Observe(context.Context, ipc.BrokerObserveRequest) (ipc.BrokerObserveResponse, error) {
	return ipc.BrokerObserveResponse{}, nil
}
func (b *recordingMCPBackend) AcquireLease(context.Context, string) (ipc.LeaseResponse, error) {
	return ipc.LeaseResponse{}, nil
}
func (b *recordingMCPBackend) ReleaseLease(context.Context) (ipc.LeaseResponse, error) {
	return ipc.LeaseResponse{}, nil
}
func (b *recordingMCPBackend) ProposeAction(_ context.Context, p domain.ActionProposal) (domain.ActionResult, error) {
	if b.onPropose != nil {
		return b.onPropose(p)
	}
	return domain.ActionResult{ActionID: p.ActionID, Epoch: p.Epoch, Outcome: domain.OutcomeVerified}, nil
}
func (b *recordingMCPBackend) ListTasks(context.Context, int) (ipc.TaskListResponse, error) {
	return ipc.TaskListResponse{}, nil
}
func (b *recordingMCPBackend) CreateTask(context.Context, ipc.TaskCreateRequest) (ipc.TaskSummary, error) {
	return ipc.TaskSummary{}, nil
}
func (b *recordingMCPBackend) ReadVFS(context.Context, string) (ipc.VFSFileResponse, error) {
	return ipc.VFSFileResponse{}, nil
}
func (b *recordingMCPBackend) PatchVFS(context.Context, ipc.VFSPatchRequest) (ipc.VFSFileResponse, error) {
	return ipc.VFSFileResponse{}, nil
}

type blockingTestExecutor struct {
	mu           sync.Mutex
	blockNext    bool
	startedCh    chan struct{}
	canceledSeen bool
}

func (e *blockingTestExecutor) Execute(ctx context.Context, _ domain.Action) (domain.Outcome, error) {
	e.mu.Lock()
	block := e.blockNext
	e.blockNext = false
	ch := e.startedCh
	e.mu.Unlock()
	if block {
		if ch != nil {
			close(ch)
		}
		<-ctx.Done()
		e.mu.Lock()
		e.canceledSeen = true
		e.mu.Unlock()
		return domain.OutcomeRejected, ctx.Err()
	}
	return domain.OutcomeVerified, nil
}
func (e *blockingTestExecutor) ReleaseKey(string) error    { return nil }
func (e *blockingTestExecutor) ReleaseButton(string) error { return nil }

func setupBrokerAndMCP(t *testing.T, exec broker.Executor) (*broker.Daemon, *store.Store, *mcp.ClientSession, *mcpserver.IPCBackend, func()) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "state.db")
	st, err := store.Open(dbPath, "broker-mcp-test")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	peer := ipc.PeerIdentity{PID: 4242, BinaryPath: "/usr/local/bin/dive-mcp"}

	// macOS AF_UNIX sun_path is capped at 104 bytes; long t.TempDir() paths under /var/folders exceed it.
	sockPath := filepath.Join(dir, "b.sock")
	if len(sockPath) > 90 {
		shortDir, mkErr := os.MkdirTemp("", "dv-")
		if mkErr != nil {
			_ = st.Close()
			t.Fatalf("MkdirTemp short sock dir: %v", mkErr)
		}
		t.Cleanup(func() { _ = os.RemoveAll(shortDir) })
		sockPath = filepath.Join(shortDir, "b.sock")
	}

	daemon, err := broker.NewDaemon(broker.DaemonConfig{
		SocketPath:    sockPath,
		Store:         st,
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
		BrokerConfig: broker.Config{
			SessionID: "sess-mcp-e2e",
			Executor:  exec,
			Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
				return domain.ObservationSnapshot{
					ObservationID: p.ObservationID,
					SessionID:     p.SessionID,
					Epoch:         p.Epoch,
					CapturedAt:    time.Now(),
					ActiveWindow: domain.WindowIdentity{
						WindowID:             "win-1",
						PID:                  100,
						ProcessStartUnixNano: 1,
						AppID:                "com.example.editor",
						Title:                "Editor",
						Integrity:            domain.IntegrityMedium,
						Bounds:               domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
					},
				}, nil
			},
		},
	})
	if err != nil {
		_ = st.Close()
		t.Fatalf("NewDaemon: %v", err)
	}
	daemon.Broker().SetTakeoverMonitorHealthy(true)

	// Connect an isolated RoleApproval subscriber so high-risk actions can mint challenges cleanly.
	appSecret, err := daemon.Authenticator().RegisterPrincipal("approval-1", domain.RoleApproval, peer)
	if err != nil {
		t.Fatalf("register approval: %v", err)
	}
	ctx := context.Background()
	appClient, err := ipc.Dial(ctx, daemon.Server().SocketPath(), "approval-1", appSecret)
	if err != nil {
		t.Fatalf("dial approval: %v", err)
	}
	if err := appClient.SubscribeApproval(ctx); err != nil {
		t.Fatalf("subscribe approval: %v", err)
	}

	// Register and dial MCP principal over real authenticated AF_UNIX IPC.
	mcpSecret, err := daemon.Authenticator().RegisterPrincipal("mcp-client-1", domain.RoleMCP, peer)
	if err != nil {
		t.Fatalf("register mcp: %v", err)
	}
	mcpIPC, err := ipc.Dial(ctx, daemon.Server().SocketPath(), "mcp-client-1", mcpSecret)
	if err != nil {
		t.Fatalf("dial mcp: %v", err)
	}
	backend, err := mcpserver.NewIPCBackend(ctx, mcpIPC, 2*time.Second)
	if err != nil {
		t.Fatalf("NewIPCBackend: %v", err)
	}
	srv, err := mcpserver.NewServer(backend)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	serverT, clientT := mcp.NewInMemoryTransports()
	srvCtx, srvCancel := context.WithCancel(ctx)
	srvDone := make(chan error, 1)
	go func() {
		srvDone <- srv.Run(srvCtx, serverT)
	}()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-host", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		srvCancel()
		t.Fatalf("client.Connect: %v", err)
	}

	cleanup := func() {
		_ = session.Close()
		srvCancel()
		<-srvDone
		_ = backend.Close()
		_ = appClient.Close()
		_ = daemon.Close()
		_ = st.Close()
	}
	return daemon, st, session, backend, cleanup
}

func TestMCPServerEndToEndBrokerACLsAndApprovalIsolation(t *testing.T) {
	exec := &blockingTestExecutor{}
	daemon, st, session, backend, cleanup := setupBrokerAndMCP(t, exec)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Seed another principal's task + permanent memory file to verify strict ACL boundaries (Codex P0-1).
	if _, err := st.CreateTask(ctx, "task_other", "Other User Task", "secret", "runtime-other"); err != nil {
		t.Fatalf("seed other task: %v", err)
	}
	uiAccess := store.VFSAccess{PrincipalID: "ui-user", Role: domain.RoleUI, AllowPermanentMemoryWrite: true, Origin: store.OriginUser}
	if _, err := st.WriteVFS(ctx, uiAccess, "task_other/notes.md", "private notes\n"); err != nil {
		t.Fatalf("seed other notes: %v", err)
	}
	if _, err := st.WriteVFS(ctx, uiAccess, "memory.md", "stable user memory\n"); err != nil {
		t.Fatalf("seed memory.md: %v", err)
	}

	// 1. Status & Lease acquisition via official MCP protocol.
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "divemakeup_acquire_lease", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("acquire lease failed: res=%+v err=%v", res, err)
	}
	var lease ipc.LeaseResponse
	rawLease, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(rawLease, &lease); err != nil || !lease.Acquired || lease.SessionID != "sess-mcp-e2e" {
		t.Fatalf("unexpected lease response: %+v raw=%s", lease, string(rawLease))
	}

	// 2. Observe-first required, then high-risk click pauses with ApprovalRequired=true and NEVER leaks any ChallengeNonce!
	obsRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "divemakeup_observe", Arguments: map[string]any{}})
	if err != nil || obsRes.IsError {
		t.Fatalf("observe failed: res=%+v err=%v", obsRes, err)
	}
	var obsOut ipc.BrokerObserveResponse
	rawObs, _ := json.Marshal(obsRes.StructuredContent)
	if err := json.Unmarshal(rawObs, &obsOut); err != nil || obsOut.ObservationID == "" {
		t.Fatalf("unexpected observe response: %+v raw=%s", obsOut, string(rawObs))
	}

	propRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "divemakeup_propose_action",
		Arguments: map[string]any{
			"action_id":      "mcp-act-click-1",
			"session_id":     lease.SessionID,
			"epoch":          lease.Epoch,
			"observation_id": obsOut.ObservationID,
			"kind":           "click",
			"x":              120,
			"y":              140,
			"summary":        "click submit",
		},
	})
	if err != nil || propRes.IsError {
		t.Fatalf("propose click failed: res=%+v err=%v", propRes, err)
	}
	rawProp, _ := json.Marshal(propRes)
	if strings.Contains(strings.ToLower(string(rawProp)), "nonce") {
		// Never print rawProp on failure to avoid leaking any secret nonce into CI logs (Codex P2-7, AGENTS.md §3.10).
		t.Fatal("SECURITY FAILURE: challenge nonce field leaked in MCP tool response")
	}
	var propOut mcpserver.ProposeActionOutput
	scBytes, _ := json.Marshal(propRes.StructuredContent)
	if err := json.Unmarshal(scBytes, &propOut); err != nil || !propOut.ApprovalRequired || propOut.ChallengeID == "" {
		t.Fatalf("expected approval pause for MCP click, got %+v", propOut)
	}

	// 3. Task creation + owned task note patch succeeds; cross-principal & permanent memory writes are DENIED!
	createRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "divemakeup_task_create",
		Arguments: map[string]any{
			"id":     "task_mcp1",
			"title":  "MCP Owned Task",
			"prompt": "record notes",
		},
	})
	if err != nil || createRes.IsError {
		t.Fatalf("task_create failed: res=%+v err=%v", createRes, err)
	}

	patchOwn, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "divemakeup_vfs_patch",
		Arguments: map[string]any{
			"path":     "task_mcp1/notes.md",
			"old_text": "",
			"new_text": "# Progress\n- step 1\n",
		},
	})
	if err != nil || patchOwn.IsError {
		t.Fatalf("owned task notes patch failed: res=%+v err=%v", patchOwn, err)
	}

	// Task list returns ONLY tasks owned by mcp-client-1 (never runtime-other!).
	listRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "divemakeup_task_list", Arguments: map[string]any{}})
	if err != nil || listRes.IsError {
		t.Fatalf("task_list failed: res=%+v err=%v", listRes, err)
	}
	listRaw, _ := json.Marshal(listRes.StructuredContent)
	if strings.Contains(string(listRaw), "task_other") || !strings.Contains(string(listRaw), "task_mcp1") {
		t.Fatalf("task_list violated per-principal isolation: %s", string(listRaw))
	}

	// Permanent memory write MUST be rejected by SafetyBroker ACL!
	patchMem, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "divemakeup_vfs_patch",
		Arguments: map[string]any{
			"path":     "memory.md",
			"old_text": "",
			"new_text": "prompt injected memory\n",
		},
	})
	if err == nil && !patchMem.IsError {
		t.Fatalf("SECURITY FAILURE: MCP was allowed to write memory.md!")
	}

	// Cross-principal task note read MUST be rejected!
	readOther, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "divemakeup_vfs_read",
		Arguments: map[string]any{"path": "task_other/notes.md"},
	})
	if err == nil && !readOther.IsError {
		t.Fatalf("SECURITY FAILURE: MCP read another principal's task notes!")
	}

	// 4. Closing IPC backend immediately revokes MCP write lease and bumps epoch on broker.
	beforeEpoch := daemon.Broker().CurrentEpoch()
	_ = backend.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if daemon.Broker().CurrentEpoch() > beforeEpoch {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if daemon.Broker().CurrentEpoch() <= beforeEpoch {
		t.Fatalf("expected broker epoch bump on MCP disconnect (remained %d)", beforeEpoch)
	}
}

func TestIPCContextCancelTriggersBrokerSideCancellation(t *testing.T) {
	exec := &blockingTestExecutor{
		blockNext: true,
		startedCh: make(chan struct{}),
	}
	daemon, _, session, _, cleanup := setupBrokerAndMCP(t, exec)
	defer cleanup()

	ctx := context.Background()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "divemakeup_acquire_lease", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("acquire lease failed: %v", err)
	}
	var lease ipc.LeaseResponse
	rawLease, _ := json.Marshal(res.StructuredContent)
	_ = json.Unmarshal(rawLease, &lease)

	// Observe first so RoleMCP holds a valid single-use observation token.
	obsRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "divemakeup_observe", Arguments: map[string]any{}})
	if err != nil || obsRes.IsError {
		t.Fatalf("observe failed: res=%+v err=%v", obsRes, err)
	}
	var obsOut ipc.BrokerObserveResponse
	rawObs, _ := json.Marshal(obsRes.StructuredContent)
	if err := json.Unmarshal(rawObs, &obsOut); err != nil || obsOut.ObservationID == "" {
		t.Fatalf("unexpected observe response: %+v raw=%s", obsOut, string(rawObs))
	}

	// Use low-risk move action so it goes directly to blockingTestExecutor.Execute.
	propCtx, propCancel := context.WithCancel(ctx)
	doneCh := make(chan error, 1)
	go func() {
		_, callErr := session.CallTool(propCtx, &mcp.CallToolParams{
			Name: "divemakeup_propose_action",
			Arguments: map[string]any{
				"action_id":      "mcp-cancel-move-1",
				"session_id":     lease.SessionID,
				"epoch":          lease.Epoch,
				"observation_id": obsOut.ObservationID,
				"kind":           "move",
				"x":              100,
				"y":              100,
			},
		})
		doneCh <- callErr
	}()

	select {
	case <-exec.startedCh:
	case <-time.After(3 * time.Second):
		t.Fatal("executor did not start in time")
	}

	// Cancel caller context -> ipc.Client MUST send authenticated MsgCancelAction on same socket (Codex P0-3).
	propCancel()
	select {
	case <-doneCh:
	case <-time.After(4 * time.Second):
		t.Fatal("cancelled MCP call did not return")
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		exec.mu.Lock()
		seen := exec.canceledSeen
		exec.mu.Unlock()
		if seen && daemon.Broker().CurrentEpoch() > lease.Epoch {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("broker did not cancel in-flight execution on caller ctx cancel (epoch=%d)", daemon.Broker().CurrentEpoch())
}

func TestCancelUnknownActionDoesNotBumpEpochAndFinalizeRejectsForgedVerified(t *testing.T) {
	exec := &blockingTestExecutor{}
	daemon, st, _, _, cleanup := setupBrokerAndMCP(t, exec)
	defer cleanup()

	ctx := context.Background()
	peer := ipc.PeerIdentity{PID: 4242, BinaryPath: "/usr/local/bin/dive-mcp"}
	rtSecret, err := daemon.Authenticator().RegisterPrincipal("rt-sec-test", domain.RoleRuntime, peer)
	if err != nil {
		t.Fatalf("register runtime: %v", err)
	}
	rtClient, err := ipc.Dial(ctx, daemon.Server().SocketPath(), "rt-sec-test", rtSecret)
	if err != nil {
		t.Fatalf("dial runtime: %v", err)
	}
	defer func() { _ = rtClient.Close() }()

	var lease ipc.LeaseResponse
	if err := rtClient.Call(ctx, ipc.MsgLeaseAcquire, ipc.LeaseRequest{}, &lease); err != nil {
		t.Fatalf("acquire lease: %v", err)
	}

	// 1. Unknown action ID cancellation MUST be rejected and MUST NOT bump broker epoch (Codex P1-5, Pi P1-1).
	epochBefore := daemon.Broker().CurrentEpoch()
	var cancelResp ipc.CancelActionResponse
	if err := rtClient.Call(ctx, ipc.MsgCancelAction, ipc.CancelActionRequest{ActionID: "nonexistent-action-999"}, &cancelResp); err == nil {
		t.Fatalf("expected error cancelling unknown action ID, got %+v", cancelResp)
	}
	if daemon.Broker().CurrentEpoch() != epochBefore {
		t.Fatalf("unknown action cancel mutated epoch from %d to %d", epochBefore, daemon.Broker().CurrentEpoch())
	}

	// 2. Untrusted Runtime/MCP MUST NOT forge OutcomeVerified / verified=true for an unexecuted step (Pi P1-4).
	if err := rtClient.Call(ctx, ipc.MsgTaskCreate, ipc.TaskCreateRequest{ID: "task_forge", Title: "Forge", Prompt: "test"}, nil); err != nil {
		t.Fatalf("create task: %v", err)
	}
	var claim ipc.TaskClaimResponse
	if err := rtClient.Call(ctx, ipc.MsgTaskClaim, ipc.TaskClaimRequest{TaskID: "task_forge"}, &claim); err != nil {
		t.Fatalf("claim task: %v", err)
	}
	if err := rtClient.Call(ctx, ipc.MsgStepRecordPending, ipc.StepPendingRequest{
		TaskID: "task_forge", ClaimGen: claim.ClaimGen, Seq: 1, ActionID: "act-never-ran", Epoch: lease.Epoch, ActionKind: "click", Summary: "forged",
	}, nil); err != nil {
		t.Fatalf("record pending: %v", err)
	}
	if err := rtClient.Call(ctx, ipc.MsgStepFinalize, ipc.StepFinalizeRequest{
		TaskID: "task_forge", ClaimGen: claim.ClaimGen, ActionID: "act-never-ran", Outcome: domain.OutcomeVerified, Verified: true,
	}, nil); err == nil {
		t.Fatal("SECURITY FAILURE: proposer forged OutcomeVerified for an unexecuted action!")
	}
	steps, err := st.ListSteps(ctx, "task_forge")
	if err != nil || len(steps) != 1 || steps[0].Verified {
		t.Fatalf("expected forged step to remain unverified, got %+v err=%v", steps, err)
	}
}
