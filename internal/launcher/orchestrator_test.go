package launcher

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/buildflags"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
	"github.com/web-casa/divemakeup/internal/uiclient"
)

func createStubBinaries(t *testing.T, dir string) {
	t.Helper()
	for _, name := range []string{"dive", "dive-broker", "dive-approval", "dive-supervisor", "dive-runtime", "dive-mcp"} {
		p := filepath.Join(dir, binName(name))
		if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatalf("write stub %s: %v", name, err)
		}
	}
}

func TestDiscoverSiblingBinariesRejectsMissingAndSymlinks(t *testing.T) {
	dir := t.TempDir()
	if _, err := DiscoverSiblingBinaries(dir); err == nil {
		t.Fatalf("expected error when sibling binaries are missing")
	}

	createStubBinaries(t, dir)
	bins, err := DiscoverSiblingBinaries(dir)
	if err != nil {
		t.Fatalf("DiscoverSiblingBinaries valid dir: %v", err)
	}
	if bins.Dive == "" || bins.Broker == "" || bins.Approval == "" || bins.Supervisor == "" || bins.MCP == "" {
		t.Fatalf("unexpected empty sibling paths: %+v", bins)
	}

	if runtime.GOOS != "windows" {
		// Replacing a sibling binary with a symlink MUST fail closed (Codex P0-2).
		realTarget := filepath.Join(t.TempDir(), "evil-broker")
		if err := os.WriteFile(realTarget, []byte("evil"), 0o755); err != nil {
			t.Fatalf("write evil target: %v", err)
		}
		brokerPath := filepath.Join(dir, binName("dive-broker"))
		_ = os.Remove(brokerPath)
		if err := os.Symlink(realTarget, brokerPath); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		if _, err := DiscoverSiblingBinaries(dir); err == nil {
			t.Fatalf("expected symlinked sibling binary to be rejected fail-closed")
		}
	}
}

func TestOrchestratorControlIPCDefaultTutorModeAndConsentFailClosed(t *testing.T) {
	binDir := t.TempDir()
	createStubBinaries(t, binDir)
	stateDir := t.TempDir()

	launcherBin := filepath.Join(binDir, binName("dive-launcher"))
	if err := os.WriteFile(launcherBin, []byte("launcher"), 0o755); err != nil {
		t.Fatalf("write launcher stub: %v", err)
	}
	uiBin := filepath.Join(binDir, binName("dive"))
	if resolved, err := filepath.EvalSymlinks(uiBin); err == nil {
		uiBin = filepath.Clean(resolved)
	}
	peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: uiBin}

	orch, err := New(Config{
		BinDir:         binDir,
		LauncherBinary: launcherBin,
		StateDir:       stateDir,
		PeerInspector:  func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
	})
	if err != nil {
		t.Fatalf("New Orchestrator: %v", err)
	}
	defer func() { _ = orch.Close(context.Background()) }()

	// Verify short AF_UNIX socket path enforcement (<= 96 bytes for Darwin/Windows).
	if err := ipc.ValidateSocketPath(orch.ControlSocketPath()); err != nil {
		t.Fatalf("control socket path invalid: %v", err)
	}
	if err := ipc.ValidateSocketPath(orch.BrokerSocketPath()); err != nil {
		t.Fatalf("broker socket path invalid: %v", err)
	}
	if orch.Mode() != "tutor" {
		t.Fatalf("default mode must be read-only tutor, got %q", orch.Mode())
	}

	// Provision RoleUI control ticket and verify uiclient.LauncherClient round-trip.
	tPath, err := orch.ProvisionControlUITicket(os.Getpid(), uiBin)
	if err != nil {
		t.Fatalf("ProvisionControlUITicket: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	lc, err := uiclient.DialLauncherTicket(ctx, tPath)
	if err != nil {
		t.Fatalf("DialLauncherTicket: %v", err)
	}
	defer func() { _ = lc.Close() }()

	st, err := lc.Status(ctx)
	if err != nil || st.Mode != "tutor" || st.BrokerReady {
		t.Fatalf("unexpected initial status: %+v err=%v", st, err)
	}

	// Unacknowledged execution enablement MUST fail closed both locally, via MCP stdio, and on launcher server (Codex P0-01)!
	if _, err := orch.EnableExecution(ctx, false); err == nil {
		t.Fatalf("EnableExecution(false) must fail closed")
	}
	if err := orch.RunMCPStdio(ctx, false); err == nil {
		t.Fatalf("RunMCPStdio(false) must fail closed without explicit execution consent")
	}
	if _, err := lc.EnableExecution(ctx, false); err == nil {
		t.Fatalf("uiclient EnableExecution(false) must fail closed")
	}

	// DisableExecution is idempotent in tutor mode.
	dis, err := lc.DisableExecution(ctx)
	if err != nil || dis.Mode != "tutor" || dis.BrokerReady {
		t.Fatalf("DisableExecution unexpected: %+v err=%v", dis, err)
	}

	// Verify MCP config generator produces valid zero-secret JSON invoking --mcp-stdio WITHOUT auto-consenting in args!
	snippet, err := MCPConfigJSON(launcherBin)
	if err != nil {
		t.Fatalf("MCPConfigJSON: %v", err)
	}
	var parsed struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(snippet), &parsed); err != nil {
		t.Fatalf("invalid MCP config JSON: %v", err)
	}
	srvCfg := parsed.MCPServers["divemakeup"]
	if len(srvCfg.Args) != 1 || srvCfg.Args[0] != "--mcp-stdio" {
		t.Fatalf("MCP config args must not silently auto-consent; got %v", srvCfg.Args)
	}
	if strings.Contains(snippet, "ticket") || strings.Contains(snippet, "secret") {
		t.Fatalf("unexpected secret/ticket in MCP config snippet")
	}
}

func TestOrchestratorRejectsOverlongRuntimeSocketPath(t *testing.T) {
	binDir := t.TempDir()
	createStubBinaries(t, binDir)
	longDir := filepath.Join(t.TempDir(), strings.Repeat("a", 95))
	if _, err := New(Config{
		BinDir:     binDir,
		RuntimeDir: longDir,
		StateDir:   t.TempDir(),
	}); err == nil {
		t.Fatalf("expected runtime dir producing >96-byte socket path to fail closed")
	}
}

func TestOrchestratorExecTaskLifecycleCancelEmergencyStopAndGenGuard(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell stub for dive-runtime")
	}
	binDir := t.TempDir()
	createStubBinaries(t, binDir)

	// Stub dive-runtime reads one JSON line from stdin, emits DIVE_PROGRESS: lines,
	// optionally sleeps when prompt contains "SLOW", and prints RunResult JSON to stdout.
	rtStub := filepath.Join(binDir, binName("dive-runtime"))
	stubScript := `#!/bin/sh
read line
echo 'DIVE_PROGRESS:{"stage":"planning","step":1,"detail":"step 1"}' >&2
echo 'DIVE_PROGRESS:{"stage":"awaiting_approval","step":1,"detail":"waiting"}' >&2
case "$line" in
  *SLOW*) exec sleep 10 ;;
esac
echo '{"TaskID":"task-stub","Status":"completed","StepsRun":2,"Summary":"Done stub","Detail":"all good"}'
`
	if err := os.WriteFile(rtStub, []byte(stubScript), 0o755); err != nil {
		t.Fatalf("write dive-runtime stub: %v", err)
	}

	launcherBin := filepath.Join(binDir, binName("dive-launcher"))
	_ = os.WriteFile(launcherBin, []byte("launcher"), 0o755)
	uiBin := filepath.Join(binDir, binName("dive"))
	if resolved, err := filepath.EvalSymlinks(uiBin); err == nil {
		uiBin = filepath.Clean(resolved)
	}
	peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: uiBin}

	// Stand up a mock broker IPC server so handleControlIPC can provision RoleRuntime tickets & relay emergency_stop.
	rtDir, err := os.MkdirTemp("", "dv-orch-t-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer func() { _ = os.RemoveAll(rtDir) }()
	brokerSock := filepath.Join(rtDir, "b.sock")
	brokerAuth := ipc.NewAuthenticator(30 * time.Second)
	lSec, err := brokerAuth.RegisterPrincipal("launcher-1", domain.RoleLauncher, peer)
	if err != nil {
		t.Fatalf("register launcher: %v", err)
	}
	var stopCalls atomic.Int32
	brokerSrv, err := ipc.NewServer(ipc.ServerConfig{
		SocketPath:    brokerSock,
		Authenticator: brokerAuth,
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
		Handler: func(_ context.Context, _ ipc.VerifiedPrincipal, msgType string, _ []byte) (any, error) {
			switch msgType {
			case ipc.MsgProvisionPeer:
				tPath := filepath.Join(rtDir, "rt.ticket")
				_ = os.WriteFile(tPath, []byte("{}"), 0o600)
				return ipc.ProvisionPeerResponse{PrincipalID: "rt-1", TicketPath: tPath}, nil
			case ipc.MsgEmergencyStop:
				stopCalls.Add(1)
				return ipc.EmergencyStopResponse{OldEpoch: 1, NewEpoch: 2}, nil
			default:
				return nil, ipc.ErrForbiddenRole
			}
		},
	})
	if err != nil {
		t.Fatalf("NewServer broker: %v", err)
	}
	defer func() { _ = brokerSrv.Close() }()

	orch, err := New(Config{
		BinDir:         binDir,
		LauncherBinary: launcherBin,
		RuntimeDir:     rtDir,
		StateDir:       t.TempDir(),
		PeerInspector:  func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
	})
	if err != nil {
		t.Fatalf("New Orchestrator: %v", err)
	}
	defer func() { _ = orch.Close(context.Background()) }()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. run_exec_task MUST fail closed in tutor mode.
	tPath1, err := orch.ProvisionControlUITicket(os.Getpid(), uiBin)
	if err != nil {
		t.Fatalf("ProvisionControlUITicket 1: %v", err)
	}
	lc1, err := uiclient.DialLauncherTicket(ctx, tPath1)
	if err != nil {
		t.Fatalf("DialLauncherTicket 1: %v", err)
	}
	defer func() { _ = lc1.Close() }()

	if _, err := lc1.RunExecTask(ctx, "Open Notes", "follow_active", nil, 5); err == nil {
		t.Fatal("expected run_exec_task rejected in tutor mode")
	}

	// Activate controlled_exec mode with mock broker client.
	bc, err := ipc.Dial(ctx, brokerSock, "launcher-1", lSec)
	if err != nil {
		t.Fatalf("dial mock broker: %v", err)
	}
	orch.mu.Lock()
	orch.mode = "controlled_exec"
	orch.brokerClient = bc
	orch.transitionGen = 5
	orch.uiPID = 111
	orch.mu.Unlock()

	// 2. TOCTOU guard: disableExecutionIfGen with stale gen MUST NOT tear down gen 5.
	if err := orch.disableExecutionIfGen(ctx, 4, "stale watcher"); err != nil {
		t.Fatalf("stale disableExecutionIfGen: %v", err)
	}
	if orch.Mode() != "controlled_exec" {
		t.Fatalf("stale watcher tore down newer generation! mode=%q", orch.Mode())
	}

	// 3. On builds with DisableControlledExecution (e.g. -tags=mas), both EnableExecution and RunExecTask MUST fail closed.
	if buildflags.DisableControlledExecution {
		if _, err := orch.EnableExecution(ctx, true); err == nil || !strings.Contains(err.Error(), "disabled on this build") {
			t.Fatalf("expected EnableExecution disabled on mas build, got %v", err)
		}
		if _, err := lc1.RunExecTask(ctx, "FAST Open Notes", "follow_active", nil, 5); err == nil || !strings.Contains(err.Error(), "disabled on this build") {
			t.Fatalf("expected RunExecTask disabled on mas build, got %v", err)
		}
		return
	}

	// 3. Full fast run_exec_task -> completed.
	runSt, err := lc1.RunExecTask(ctx, "FAST Open Notes", "follow_active", nil, 5)
	if err != nil || runSt.State != "running" || runSt.JobID == "" {
		t.Fatalf("RunExecTask fast failed: st=%+v err=%v", runSt, err)
	}
	deadline := time.Now().Add(4 * time.Second)
	var finalSt uiclient.ExecTaskStatus
	fastIdle := false
	for time.Now().Before(deadline) {
		finalSt, err = lc1.ExecTaskStatus(ctx, runSt.JobID)
		if err != nil {
			t.Fatalf("ExecTaskStatus: %v", err)
		}
		if finalSt.State == "completed" {
			// runExecTaskAsync updates lastExecTask.state before its defer clears activeExecJob;
			// wait for process reap and active slot release before launching the next task.
			orch.mu.Lock()
			fastIdle = orch.activeExecJob == nil
			orch.mu.Unlock()
			if fastIdle {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if finalSt.State != "completed" || finalSt.StepCount != 2 || finalSt.Summary != "Done stub" || !fastIdle {
		t.Fatalf("expected completed & idle stub task, got st=%+v idle=%v", finalSt, fastIdle)
	}

	// 4. Slow task: single-active-job rejection, cross-principal cancel denied, emergency_stop calls broker immediately.
	slowSt, err := lc1.RunExecTask(ctx, "SLOW task", "follow_active", nil, 5)
	if err != nil || slowSt.State != "running" {
		t.Fatalf("RunExecTask slow failed: st=%+v err=%v", slowSt, err)
	}
	if _, err := lc1.RunExecTask(ctx, "second", "follow_active", nil, 5); err == nil {
		t.Fatal("expected second concurrent run_exec_task rejected")
	}

	tPath2, err := orch.ProvisionControlUITicket(os.Getpid(), uiBin)
	if err != nil {
		t.Fatalf("ProvisionControlUITicket 2: %v", err)
	}
	lc2, err := uiclient.DialLauncherTicket(ctx, tPath2)
	if err != nil {
		t.Fatalf("DialLauncherTicket 2: %v", err)
	}
	defer func() { _ = lc2.Close() }()
	if _, err := lc2.CancelExecTask(ctx, slowSt.JobID); err == nil {
		t.Fatal("expected cross-principal cancel_exec_task rejected")
	}

	stopStart := time.Now()
	stopSt, err := lc1.EmergencyStop(ctx)
	if err != nil || stopCalls.Load() != 1 || !strings.Contains(stopSt.Detail, "1 -> 2") {
		t.Fatalf("EmergencyStop unexpected: st=%+v calls=%d err=%v", stopSt, stopCalls.Load(), err)
	}
	if elapsed := time.Since(stopStart); elapsed > 1500*time.Millisecond {
		t.Fatalf("EmergencyStop waited too long (%v); broker stop must fire immediately", elapsed)
	}

	// Wait for cancelled slow job to finish cleanly.
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		st, err := lc1.ExecTaskStatus(ctx, slowSt.JobID)
		if err == nil && st.State == "cancelled" {
			orch.mu.Lock()
			idle := orch.activeExecJob == nil
			orch.mu.Unlock()
			if idle {
				return
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("slow task did not reach cancelled/idle cleanly after EmergencyStop")
}

func TestSanitizeLauncherTextRedactsSecretsBeforeTruncating(t *testing.T) {
	raw := "auth failed: Authorization: Bearer sk-secret-token-1234567890abcdef extra trailing text"
	got := sanitizeLauncherText(raw, 48)
	if strings.Contains(got, "sk-secret-token-1234567890abcdef") {
		t.Fatalf("sanitizeLauncherText leaked secret token: %q", got)
	}
	if len(got) > 48 {
		t.Fatalf("sanitizeLauncherText exceeded maxBytes: len=%d got=%q", len(got), got)
	}
}

func TestOrchestratorClarifyQuestionAndOversizedStdoutDrain(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell stub for dive-runtime")
	}
	if buildflags.DisableControlledExecution {
		t.Skip("controlled execution disabled on this build")
	}
	binDir := t.TempDir()
	createStubBinaries(t, binDir)
	rtStub := filepath.Join(binDir, binName("dive-runtime"))
	stubScript := `#!/bin/sh
read line
case "$line" in
  *BIGOUT*)
    # Emit >300 KiB to stdout (exceeds 256 KiB cap) to verify draining prevents pipe deadlock.
    i=0
    while [ "$i" -lt 320 ]; do
      printf '%01024d' 0
      i=$((i+1))
    done
    exit 0
    ;;
  *CLARIFY*)
    echo '{"TaskID":"task-cq","Status":"paused_clarification","StepsRun":1,"Summary":"","ClarifyQuestion":"Which file should I open?","Detail":"planner requested user clarification before acting"}'
    exit 0
    ;;
esac
echo '{"TaskID":"task-ok","Status":"completed","StepsRun":1,"Summary":"OK"}'
`
	if err := os.WriteFile(rtStub, []byte(stubScript), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}
	launcherBin := filepath.Join(binDir, binName("dive-launcher"))
	_ = os.WriteFile(launcherBin, []byte("launcher"), 0o755)
	uiBin := filepath.Join(binDir, binName("dive"))
	if resolved, err := filepath.EvalSymlinks(uiBin); err == nil {
		uiBin = filepath.Clean(resolved)
	}
	peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: uiBin}

	rtDir, err := os.MkdirTemp("", "dv-orch-cq-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer func() { _ = os.RemoveAll(rtDir) }()
	brokerSock := filepath.Join(rtDir, "b.sock")
	brokerAuth := ipc.NewAuthenticator(30 * time.Second)
	lSec, err := brokerAuth.RegisterPrincipal("launcher-cq", domain.RoleLauncher, peer)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	brokerSrv, err := ipc.NewServer(ipc.ServerConfig{
		SocketPath:    brokerSock,
		Authenticator: brokerAuth,
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
		Handler: func(_ context.Context, _ ipc.VerifiedPrincipal, msgType string, _ []byte) (any, error) {
			if msgType == ipc.MsgProvisionPeer {
				tPath := filepath.Join(rtDir, "rt-cq.ticket")
				_ = os.WriteFile(tPath, []byte("{}"), 0o600)
				return ipc.ProvisionPeerResponse{PrincipalID: "rt-cq", TicketPath: tPath}, nil
			}
			return nil, ipc.ErrForbiddenRole
		},
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer func() { _ = brokerSrv.Close() }()

	orch, err := New(Config{
		BinDir:         binDir,
		LauncherBinary: launcherBin,
		RuntimeDir:     rtDir,
		StateDir:       t.TempDir(),
		PeerInspector:  func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = orch.Close(context.Background()) }()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	bc, err := ipc.Dial(ctx, brokerSock, "launcher-cq", lSec)
	if err != nil {
		t.Fatalf("dial broker: %v", err)
	}
	orch.mu.Lock()
	orch.mode = "controlled_exec"
	orch.brokerClient = bc
	orch.transitionGen = 1
	orch.mu.Unlock()

	tPath, err := orch.ProvisionControlUITicket(os.Getpid(), uiBin)
	if err != nil {
		t.Fatalf("ProvisionControlUITicket: %v", err)
	}
	lc, err := uiclient.DialLauncherTicket(ctx, tPath)
	if err != nil {
		t.Fatalf("DialLauncherTicket: %v", err)
	}
	defer func() { _ = lc.Close() }()

	waitJob := func(jobID string) uiclient.ExecTaskStatus {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			st, err := lc.ExecTaskStatus(ctx, jobID)
			if err != nil {
				t.Fatalf("ExecTaskStatus: %v", err)
			}
			if st.State != "running" && st.State != "awaiting_approval" {
				return st
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("job %s did not finish in time", jobID)
		return uiclient.ExecTaskStatus{}
	}

	// 1. ClarifyQuestion preserved in both ClarifyQuestion and Detail (overwriting generic placeholder).
	stRun, err := lc.RunExecTask(ctx, "CLARIFY test", "follow_active", nil, 3)
	if err != nil {
		t.Fatalf("RunExecTask clarify: %v", err)
	}
	stCQ := waitJob(stRun.JobID)
	if stCQ.State != "paused" || stCQ.ClarifyQuestion != "Which file should I open?" || stCQ.Detail != "Which file should I open?" {
		t.Fatalf("unexpected clarify status: %+v", stCQ)
	}

	// 2. Oversized stdout drains cleanly without deadlock and reports truncation failure.
	stBigRun, err := lc.RunExecTask(ctx, "BIGOUT test", "follow_active", nil, 3)
	if err != nil {
		t.Fatalf("RunExecTask bigout: %v", err)
	}
	stBig := waitJob(stBigRun.JobID)
	if stBig.State != "failed" || !strings.Contains(stBig.Summary, "truncated") {
		t.Fatalf("expected failed truncated status for oversized stdout, got %+v", stBig)
	}
}

func TestNormalizeExecApprovalTier(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"full_auto", "full_auto"},
		{"  FULL_AUTO ", "full_auto"},
		{"relaxed_safe", "relaxed_safe"},
		{"  RELAXED_SAFE ", "relaxed_safe"},
		{"standard", "standard"},
		{"Standard", "standard"},
		{"strict", "strict"},
		{" STRICT\t", "strict"},
	} {
		got, err := normalizeExecApprovalTier(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("normalizeExecApprovalTier(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", " ", "never", "NEVER", "off", "auto", "bypass", "relaxed"} {
		if got, err := normalizeExecApprovalTier(bad); err == nil {
			t.Fatalf("normalizeExecApprovalTier(%q) succeeded with %q, want error", bad, got)
		}
	}
}

func TestOrchestratorApprovalTierOpenSettingsAndStatusTicket(t *testing.T) {
	binDir := t.TempDir()
	createStubBinaries(t, binDir)
	launcherBin := filepath.Join(binDir, binName("dive-launcher"))
	_ = os.WriteFile(launcherBin, []byte("launcher"), 0o755)
	uiBin := filepath.Join(binDir, binName("dive"))
	if resolved, err := filepath.EvalSymlinks(uiBin); err == nil {
		uiBin = filepath.Clean(resolved)
	}
	peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: uiBin}

	rtDir, err := os.MkdirTemp("", "dv-orch-tier-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer func() { _ = os.RemoveAll(rtDir) }()

	brokerSock := filepath.Join(rtDir, "b.sock")
	brokerAuth := ipc.NewAuthenticator(30 * time.Second)
	lSec, err := brokerAuth.RegisterPrincipal("launcher-tier", domain.RoleLauncher, peer)
	if err != nil {
		t.Fatalf("register launcher: %v", err)
	}
	var lastBrokerTier atomic.Value
	var brokerActualTier atomic.Value
	brokerActualTier.Store("standard")
	var rejectNextTier atomic.Bool
	var applyBeforeReject atomic.Bool
	var returnBadTier atomic.Bool
	var provisionCalls atomic.Int32
	brokerSrv, err := ipc.NewServer(ipc.ServerConfig{
		SocketPath:    brokerSock,
		Authenticator: brokerAuth,
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
		Handler: func(_ context.Context, _ ipc.VerifiedPrincipal, msgType string, payload []byte) (any, error) {
			switch msgType {
			case ipc.MsgSetApprovalTier:
				var req ipc.SetApprovalTierRequest
				if err := json.Unmarshal(payload, &req); err != nil {
					return nil, err
				}
				if rejectNextTier.Swap(false) {
					if applyBeforeReject.Swap(false) {
						brokerActualTier.Store(req.Tier)
					}
					return nil, ipc.ErrForbiddenRole
				}
				if returnBadTier.Swap(false) {
					brokerActualTier.Store("strict")
					return ipc.SetApprovalTierResponse{Tier: "never"}, nil
				}
				lastBrokerTier.Store(req.Tier)
				brokerActualTier.Store(req.Tier)
				return ipc.SetApprovalTierResponse{Tier: req.Tier}, nil
			case ipc.MsgBrokerStatus:
				tier, _ := brokerActualTier.Load().(string)
				return ipc.BrokerStatusResponse{ApprovalTier: tier}, nil
			case ipc.MsgProvisionPeer:
				provisionCalls.Add(1)
				tPath := filepath.Join(rtDir, "ui-read.ticket")
				_ = os.WriteFile(tPath, []byte("{}"), 0o600)
				return ipc.ProvisionPeerResponse{PrincipalID: "ui-read-1", TicketPath: tPath}, nil
			default:
				return nil, ipc.ErrForbiddenRole
			}
		},
	})
	if err != nil {
		t.Fatalf("NewServer broker: %v", err)
	}
	defer func() { _ = brokerSrv.Close() }()

	orch, err := New(Config{
		BinDir:         binDir,
		LauncherBinary: launcherBin,
		RuntimeDir:     rtDir,
		StateDir:       t.TempDir(),
		PeerInspector:  func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = orch.Close(context.Background()) }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	tPath, err := orch.ProvisionControlUITicket(os.Getpid(), uiBin)
	if err != nil {
		t.Fatalf("ProvisionControlUITicket: %v", err)
	}
	lc, err := uiclient.DialLauncherTicket(ctx, tPath)
	if err != nil {
		t.Fatalf("DialLauncherTicket: %v", err)
	}
	defer func() { _ = lc.Close() }()

	// Initial status reports safe default "standard" and preserves lastErrCode.
	orch.mu.Lock()
	orch.lastErrCode = "macos_accessibility_required"
	orch.mu.Unlock()
	st, err := lc.Status(ctx)
	if err != nil || st.Mode != "tutor" || st.ApprovalTier != "standard" || st.LastErrorCode != "macos_accessibility_required" {
		t.Fatalf("unexpected status: %+v err=%v", st, err)
	}

	if buildflags.DisableControlledExecution {
		if _, err := lc.SetApprovalTier(ctx, "strict"); err == nil || !strings.Contains(err.Error(), "disabled on this build") {
			t.Fatalf("expected set_approval_tier disabled on mas build, got %v", err)
		}
		if err := lc.OpenOSExecutionSettings(ctx, "accessibility"); err == nil || !strings.Contains(err.Error(), "disabled on this build") {
			t.Fatalf("expected open_os_execution_settings disabled on mas build, got %v", err)
		}
		return
	}

	// Reject forbidden "never" and unknown tiers fail-closed.
	for _, bad := range []string{"never", "bypass", "auto"} {
		if _, err := lc.SetApprovalTier(ctx, bad); err == nil {
			t.Fatalf("expected set_approval_tier(%q) rejected", bad)
		}
	}
	if _, err := orch.EnableExecutionWithTier(ctx, true, "never"); err == nil {
		t.Fatal("expected EnableExecutionWithTier(never) rejected")
	}

	// Valid switch in tutor mode updates launcher state without needing a broker.
	st, err = lc.SetApprovalTier(ctx, "STRICT")
	if err != nil || st.ApprovalTier != "strict" || st.BrokerReady {
		t.Fatalf("set_approval_tier(STRICT) in tutor unexpected: %+v err=%v", st, err)
	}

	// Attach mock broker in controlled_exec mode: set_approval_tier hot-switches broker,
	// failed live switch restores previous tier, and StatusWithBrokerTicket provisions RoleUI ticket.
	bc, err := ipc.Dial(ctx, brokerSock, "launcher-tier", lSec)
	if err != nil {
		t.Fatalf("dial mock broker: %v", err)
	}
	orch.mu.Lock()
	orch.mode = "controlled_exec"
	orch.brokerClient = bc
	orch.mu.Unlock()

	st, err = lc.SetApprovalTier(ctx, "standard")
	if err != nil || st.ApprovalTier != "standard" || !st.BrokerReady {
		t.Fatalf("live set_approval_tier(standard) unexpected: %+v err=%v", st, err)
	}
	if got, _ := lastBrokerTier.Load().(string); got != "standard" {
		t.Fatalf("broker received tier %q, want standard", got)
	}

	rejectNextTier.Store(true)
	if _, err := lc.SetApprovalTier(ctx, "relaxed_safe"); err == nil {
		t.Fatal("expected live set_approval_tier to propagate broker error")
	}
	st, err = lc.StatusWithBrokerTicket(ctx)
	if err != nil || st.ApprovalTier != "standard" || st.BrokerTicketPath == "" || provisionCalls.Load() != 1 {
		t.Fatalf("StatusWithBrokerTicket unexpected: st=%+v prov=%d err=%v", st, provisionCalls.Load(), err)
	}

	// Transport/error uncertainty after broker actually switched reconciles via MsgBrokerStatus.
	rejectNextTier.Store(true)
	applyBeforeReject.Store(true)
	if _, err := lc.SetApprovalTier(ctx, "relaxed_safe"); err == nil {
		t.Fatal("expected error when broker RPC fails after apply")
	}
	st, err = lc.Status(ctx)
	if err != nil || st.ApprovalTier != "relaxed_safe" {
		t.Fatalf("expected reconciled tier relaxed_safe from MsgBrokerStatus, got %+v err=%v", st, err)
	}

	// Invalid broker confirmation tier fails closed and reconciles from MsgBrokerStatus.
	returnBadTier.Store(true)
	if _, err := lc.SetApprovalTier(ctx, "standard"); err == nil {
		t.Fatal("expected error when broker returns forbidden confirmation tier")
	}
	st, err = lc.Status(ctx)
	if err != nil || st.ApprovalTier != "strict" {
		t.Fatalf("expected reconciled tier strict after bad confirmation, got %+v err=%v", st, err)
	}

	// EnableExecutionWithTier when already controlled_exec ALWAYS pushes/confirms tier against
	// broker even when cached o.approvalTier already equals normTier (e.g. external dive-approval switch).
	lastBrokerTier.Store("full_auto")
	orch.mu.Lock()
	orch.approvalTier = "standard"
	orch.mu.Unlock()
	execSt, err := orch.EnableExecutionWithTier(ctx, true, "standard")
	if err != nil || execSt.ApprovalTier != "standard" {
		t.Fatalf("EnableExecutionWithTier hot-switch unexpected: %+v err=%v", execSt, err)
	}
	if got, _ := lastBrokerTier.Load().(string); got != "standard" {
		t.Fatalf("hot-switch broker tier = %q, want standard", got)
	}

	// While mode=="starting", set_approval_tier queues pendingTier and Status reports it.
	orch.mu.Lock()
	orch.mode = "starting"
	orch.mu.Unlock()
	st, err = lc.SetApprovalTier(ctx, "strict")
	if err != nil || st.Mode != "starting" || st.ApprovalTier != "strict" {
		t.Fatalf("starting set_approval_tier unexpected: %+v err=%v", st, err)
	}
	st, err = lc.Status(ctx)
	if err != nil || st.Mode != "starting" || st.ApprovalTier != "strict" {
		t.Fatalf("starting Status unexpected: %+v err=%v", st, err)
	}
	orch.mu.Lock()
	gotPending := orch.pendingTier
	orch.mode = "controlled_exec"
	orch.pendingTier = ""
	orch.mu.Unlock()
	if gotPending != "strict" {
		t.Fatalf("expected pendingTier=strict while starting, got %q", gotPending)
	}

	// RunMCPStdioWithTier rejects forbidden tier fail-closed.
	if err := orch.RunMCPStdioWithTier(ctx, true, "never"); err == nil {
		t.Fatal("expected RunMCPStdioWithTier(never) rejected")
	}

	// open_os_execution_settings strict allowlist & non-darwin benign detail.
	if err := lc.OpenOSExecutionSettings(ctx, "camera"); err == nil {
		t.Fatal("expected camera target rejected")
	}
	if runtime.GOOS != "darwin" {
		if err := lc.OpenOSExecutionSettings(ctx, "accessibility"); err != nil {
			t.Fatalf("open_os_execution_settings(accessibility) on non-darwin unexpected err: %v", err)
		}
		if err := lc.OpenOSExecutionSettings(ctx, "input_monitoring"); err != nil {
			t.Fatalf("open_os_execution_settings(input_monitoring) on non-darwin unexpected err: %v", err)
		}
	}
}

func TestOrchestratorRunUIWithOptionsAsyncAndLastErrCode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell stubs")
	}
	binDir := t.TempDir()
	createStubBinaries(t, binDir)
	// Keep stub dive alive until RunUIWithOptions context cancels it.
	if err := os.WriteFile(filepath.Join(binDir, binName("dive")), []byte("#!/bin/sh\nexec sleep 10\n"), 0o755); err != nil {
		t.Fatalf("write dive stub: %v", err)
	}
	// Stub dive-broker exits immediately reporting macos_accessibility_required on stderr.
	if err := os.WriteFile(filepath.Join(binDir, binName("dive-broker")), []byte("#!/bin/sh\necho 'macos_accessibility_required' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatalf("write broker stub: %v", err)
	}
	launcherBin := filepath.Join(binDir, binName("dive-launcher"))
	_ = os.WriteFile(launcherBin, []byte("launcher"), 0o755)
	uiBin := filepath.Join(binDir, binName("dive"))
	if resolved, err := filepath.EvalSymlinks(uiBin); err == nil {
		uiBin = filepath.Clean(resolved)
	}
	peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: uiBin}

	orch, err := New(Config{
		BinDir:         binDir,
		LauncherBinary: launcherBin,
		StateDir:       t.TempDir(),
		PeerInspector:  func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- orch.RunUIWithOptions(ctx, nil, true, "strict")
	}()

	if !buildflags.DisableControlledExecution {
		tPath, err := orch.ProvisionControlUITicket(os.Getpid(), uiBin)
		if err != nil {
			cancel()
			<-done
			t.Fatalf("ProvisionControlUITicket: %v", err)
		}
		lc, err := uiclient.DialLauncherTicket(context.Background(), tPath)
		if err != nil {
			cancel()
			<-done
			t.Fatalf("DialLauncherTicket: %v", err)
		}
		deadline := time.Now().Add(4 * time.Second)
		var last uiclient.LauncherState
		for time.Now().Before(deadline) {
			st, sErr := lc.Status(context.Background())
			if sErr == nil {
				last = st
				if st.Mode == "tutor" && st.LastErrorCode == "macos_accessibility_required" {
					break
				}
			}
			time.Sleep(30 * time.Millisecond)
		}
		_ = lc.Close()
		if last.Mode != "tutor" || last.LastErrorCode != "macos_accessibility_required" || last.ApprovalTier != "strict" {
			cancel()
			<-done
			t.Fatalf("expected tutor fallback with macos_accessibility_required and tier strict, got %+v", last)
		}
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RunUIWithOptions returned error on clean cancel: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunUIWithOptions did not exit cleanly after cancel")
	}
}

func TestOrchestratorRunUIWithOptionsReadOnlyPreservesTierAndAutoStartSetsStartingEarly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell stubs")
	}
	binDir := t.TempDir()
	createStubBinaries(t, binDir)
	markerFile := filepath.Join(t.TempDir(), "started")
	if err := os.WriteFile(filepath.Join(binDir, binName("dive")), []byte("#!/bin/sh\necho ok > "+markerFile+"\nexec sleep 10\n"), 0o755); err != nil {
		t.Fatalf("write dive stub: %v", err)
	}
	launcherBin := filepath.Join(binDir, binName("dive-launcher"))
	_ = os.WriteFile(launcherBin, []byte("launcher"), 0o755)
	uiBin := filepath.Join(binDir, binName("dive"))
	if resolved, err := filepath.EvalSymlinks(uiBin); err == nil {
		uiBin = filepath.Clean(resolved)
	}
	peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: uiBin}

	// 1. initialConsent=false MUST still store validated initialTier ("strict").
	orch1, err := New(Config{
		BinDir:         binDir,
		LauncherBinary: launcherBin,
		StateDir:       t.TempDir(),
		PeerInspector:  func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
	})
	if err != nil {
		t.Fatalf("New orch1: %v", err)
	}
	ctx1, cancel1 := context.WithCancel(context.Background())
	done1 := make(chan error, 1)
	go func() {
		done1 <- orch1.RunUIWithOptions(ctx1, nil, false, "strict")
	}()
	// Wait until RunUIWithOptions has entered StartTutorUI (strictly after publishing initialTier).
	waitDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(waitDeadline) {
		orch1.mu.Lock()
		started := orch1.uiPID != 0
		orch1.mu.Unlock()
		if started {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	tPath1, err := orch1.ProvisionControlUITicket(os.Getpid(), uiBin)
	if err != nil {
		cancel1()
		<-done1
		t.Fatalf("ProvisionControlUITicket: %v", err)
	}
	lc1, err := uiclient.DialLauncherTicket(context.Background(), tPath1)
	if err != nil {
		cancel1()
		<-done1
		t.Fatalf("DialLauncherTicket: %v", err)
	}
	st1, err := lc1.Status(context.Background())
	_ = lc1.Close()
	cancel1()
	<-done1
	if err != nil || st1.Mode != "tutor" || st1.ApprovalTier != "strict" {
		t.Fatalf("expected tutor with preserved tier strict, got %+v err=%v", st1, err)
	}

	// 2. Invalid initialTier with initialConsent=false falls back to safe "standard".
	orch2, err := New(Config{
		BinDir:         binDir,
		LauncherBinary: launcherBin,
		StateDir:       t.TempDir(),
		PeerInspector:  func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
	})
	if err != nil {
		t.Fatalf("New orch2: %v", err)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	done2 := make(chan error, 1)
	go func() {
		done2 <- orch2.RunUIWithOptions(ctx2, nil, false, "never")
	}()
	tPath2, err := orch2.ProvisionControlUITicket(os.Getpid(), uiBin)
	if err != nil {
		cancel2()
		<-done2
		t.Fatalf("ProvisionControlUITicket 2: %v", err)
	}
	lc2, err := uiclient.DialLauncherTicket(context.Background(), tPath2)
	if err != nil {
		cancel2()
		<-done2
		t.Fatalf("DialLauncherTicket 2: %v", err)
	}
	st2, err := lc2.Status(context.Background())
	_ = lc2.Close()
	cancel2()
	<-done2
	if err != nil || st2.Mode != "tutor" || st2.ApprovalTier != "standard" {
		t.Fatalf("expected tutor with safe fallback tier standard, got %+v err=%v", st2, err)
	}
}

func TestOrchestratorEnableAndWaitForExecutionReadyPreserveBrokerCauseToken(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell stubs and AF_UNIX sockets")
	}
	if buildflags.DisableControlledExecution {
		t.Skip("controlled execution disabled on this build")
	}

	cases := []struct {
		name  string
		token string
	}{
		{name: "input_monitoring", token: "macos_input_monitoring_required"},
		{name: "accessibility", token: "macos_accessibility_required"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// 1. Direct waitForExecutionReady test when dive-broker exits after dial before ready.
			sockDir, err := os.MkdirTemp("/tmp", "dv-lr-")
			if err != nil {
				t.Fatalf("MkdirTemp: %v", err)
			}
			defer func() { _ = os.RemoveAll(sockDir) }()
			sockPath := filepath.Join(sockDir, "b.sock")

			peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: "/test/dive-launcher"}
			auth := ipc.NewAuthenticator(30 * time.Second)
			secret, err := auth.RegisterPrincipal("launcher-1", domain.RoleLauncher, peer)
			if err != nil {
				t.Fatalf("RegisterPrincipal: %v", err)
			}
			srv, err := ipc.NewServer(ipc.ServerConfig{
				SocketPath:    sockPath,
				Authenticator: auth,
				PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
				Handler: func(_ context.Context, _ ipc.VerifiedPrincipal, msgType string, _ []byte) (any, error) {
					if msgType == ipc.MsgBrokerStatus {
						return ipc.BrokerStatusResponse{ApprovalReady: false, SupervisorReady: false}, nil
					}
					return nil, errors.New("unexpected msg")
				},
			})
			if err != nil {
				t.Fatalf("NewServer: %v", err)
			}
			defer func() { _ = srv.Close() }()

			bc, err := ipc.Dial(context.Background(), sockPath, "launcher-1", secret)
			if err != nil {
				t.Fatalf("ipc.Dial: %v", err)
			}
			defer func() { _ = bc.Close() }()

			brokerDone := make(chan error, 1)
			brokerDone <- errors.New("exit status 1")
			brokerMP := &managedProc{done: brokerDone}
			appMP := &managedProc{done: make(chan error)}
			supMP := &managedProc{done: make(chan error)}
			stderrBuf := newBoundedStderrCapture(4096)
			_, _ = stderrBuf.Write([]byte("startup failed: " + tc.token + "\n"))

			orchHelper := &Orchestrator{}
			_, waitErr := orchHelper.waitForExecutionReady(context.Background(), bc, brokerMP, appMP, supMP, stderrBuf)
			if waitErr == nil || !strings.Contains(waitErr.Error(), tc.token) {
				t.Fatalf("waitForExecutionReady err = %v, want substring %q", waitErr, tc.token)
			}

			// 2. End-to-end EnableExecution with stub dive-broker exiting before ready.
			binDir := t.TempDir()
			createStubBinaries(t, binDir)
			brokerScript := "#!/bin/sh\necho '" + tc.token + "' >&2\nexit 1\n"
			if err := os.WriteFile(filepath.Join(binDir, binName("dive-broker")), []byte(brokerScript), 0o755); err != nil {
				t.Fatalf("write broker stub: %v", err)
			}
			launcherBin := filepath.Join(binDir, binName("dive-launcher"))
			uiBin := filepath.Join(binDir, binName("dive"))
			if resolved, rErr := filepath.EvalSymlinks(uiBin); rErr == nil {
				uiBin = filepath.Clean(resolved)
			}
			orch, err := New(Config{
				BinDir:         binDir,
				LauncherBinary: launcherBin,
				StateDir:       t.TempDir(),
				PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) {
					return ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: uiBin}, nil
				},
			})
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			defer func() { _ = orch.Close(context.Background()) }()

			execSt, execErr := orch.EnableExecution(context.Background(), true)
			if execSt.Mode != "tutor" {
				t.Fatalf("expected tutor fallback mode, got %+v", execSt)
			}
			if execErr == nil || !strings.Contains(execErr.Error(), tc.token) {
				t.Fatalf("EnableExecution err = %v, want substring %q", execErr, tc.token)
			}
			orch.mu.Lock()
			gotErrCode := orch.lastErrCode
			orch.mu.Unlock()
			if gotErrCode != tc.token {
				t.Fatalf("orchestrator lastErrCode = %q, want %q", gotErrCode, tc.token)
			}
		})
	}
}

func TestIssue16ConcurrentIsolatedMCPStdioStateDirs(t *testing.T) {
	binDir := t.TempDir()
	createStubBinaries(t, binDir)
	launcherBin := filepath.Join(binDir, binName("dive-launcher"))

	type initRes struct {
		orch *Orchestrator
		err  error
	}
	ch := make(chan initRes, 2)
	for i := 0; i < 2; i++ {
		go func() {
			o, err := New(Config{
				BinDir:                   binDir,
				LauncherBinary:           launcherBin,
				IsolateStateInRuntimeDir: true,
			})
			ch <- initRes{orch: o, err: err}
		}()
	}
	r1, r2 := <-ch, <-ch
	if r1.err != nil || r2.err != nil {
		t.Fatalf("concurrent isolated New failed: err1=%v err2=%v", r1.err, r2.err)
	}
	defer func() {
		_ = r1.orch.Close(context.Background())
		_ = r2.orch.Close(context.Background())
	}()

	wantState1 := filepath.Join(r1.orch.runtimeDir, "state")
	wantState2 := filepath.Join(r2.orch.runtimeDir, "state")
	if r1.orch.stateDir != wantState1 || r2.orch.stateDir != wantState2 {
		t.Fatalf("expected stateDir inside runtimeDir: got (%q, %q), want (%q, %q)", r1.orch.stateDir, r2.orch.stateDir, wantState1, wantState2)
	}
	if r1.orch.dbPath == r2.orch.dbPath {
		t.Fatalf("concurrent isolated orchestrators collided on dbPath %q", r1.orch.dbPath)
	}
}
