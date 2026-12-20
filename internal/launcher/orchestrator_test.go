package launcher

import (
	"context"
	"encoding/json"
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
	for time.Now().Before(deadline) {
		finalSt, err = lc1.ExecTaskStatus(ctx, runSt.JobID)
		if err != nil {
			t.Fatalf("ExecTaskStatus: %v", err)
		}
		if finalSt.State == "completed" {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if finalSt.State != "completed" || finalSt.StepCount != 2 || finalSt.Summary != "Done stub" {
		t.Fatalf("expected completed stub task, got %+v", finalSt)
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
