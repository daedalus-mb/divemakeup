//go:build !mas && !msstore

package launcher

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
	"github.com/web-casa/divemakeup/internal/uiclient"
)

func TestResolveAppRevealPath(t *testing.T) {
	got := filepath.ToSlash(resolveAppRevealPath("/Applications/Dive Makeup.app/Contents/MacOS/dive-launcher"))
	if got != "/Applications/Dive Makeup.app" {
		t.Fatalf("expected enclosing .app bundle, got %q", got)
	}
	plain := filepath.ToSlash(resolveAppRevealPath("/usr/local/bin/dive-launcher"))
	if plain != "/usr/local/bin/dive-launcher" {
		t.Fatalf("expected plain executable path when not in .app bundle, got %q", plain)
	}
}

func TestOrchestratorCLIBridgeGuardsRoleDenyAndReveal(t *testing.T) {
	binDir := t.TempDir()
	createStubBinaries(t, binDir)
	stateDir := t.TempDir()

	// Build real dive-runtime into binDir so lazy sidecar spawning works end-to-end.
	rtDst := filepath.Join(binDir, binName("dive-runtime"))
	_ = os.Remove(rtDst)
	buildCmd := exec.Command("go", "build", "-o", rtDst, "../../cmd/dive-runtime")
	if raw, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build dive-runtime for launcher test: %v\n%s", err, string(raw))
	}

	selfExe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	if resolved, rErr := filepath.EvalSymlinks(selfExe); rErr == nil && resolved != "" {
		selfExe = filepath.Clean(resolved)
	}
	uiBin := filepath.Join(binDir, binName("dive"))
	if resolved, err := filepath.EvalSymlinks(uiBin); err == nil {
		uiBin = filepath.Clean(resolved)
	}
	peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: uiBin}

	orch, err := New(Config{
		BinDir:         binDir,
		LauncherBinary: selfExe,
		StateDir:       stateDir,
		PeerInspector:  func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
	})
	if err != nil {
		t.Fatalf("New Orchestrator: %v", err)
	}
	defer func() { _ = orch.Close(context.Background()) }()

	// Direct role enforcement check: non-RoleUI MUST get ErrForbiddenRole on MsgCLIBridge.
	if _, err := orch.handleControlIPC(context.Background(), ipc.VerifiedPrincipal{Role: domain.RoleRuntime}, ipc.MsgCLIBridge, nil); !errors.Is(err, ipc.ErrForbiddenRole) {
		t.Fatalf("expected ErrForbiddenRole for RoleRuntime calling MsgCLIBridge, got %v", err)
	}

	// Re-validation fail-closed on oversized or uncertified images BEFORE spawning sidecar.
	badOversized, _ := json.Marshal(ipc.CLIBridgeRequest{Action: "turn", AgentID: "codex", Prompt: "hi", ImagePNG: make([]byte, ipc.MaxCLIBridgeImageBytes+1), PrivacyCertified: true})
	if _, err := orch.handleCLIBridge(context.Background(), badOversized); err == nil {
		t.Fatal("expected oversized image rejected fail-closed in launcher")
	}
	badPriv, _ := json.Marshal(ipc.CLIBridgeRequest{Action: "turn", AgentID: "codex", Prompt: "hi", ImagePNG: []byte("png"), PrivacyCertified: false})
	if _, err := orch.handleCLIBridge(context.Background(), badPriv); err == nil {
		t.Fatal("expected uncertified image rejected fail-closed in launcher")
	}

	// End-to-end RoleUI control IPC check.
	tPath, err := orch.ProvisionControlUITicket(os.Getpid(), uiBin)
	if err != nil {
		t.Fatalf("ProvisionControlUITicket: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	lc, err := uiclient.DialLauncherTicket(ctx, tPath)
	if err != nil {
		t.Fatalf("DialLauncherTicket: %v", err)
	}
	defer func() { _ = lc.Close() }()

	if runtime.GOOS != "darwin" {
		st, err := orch.handleRevealAppInFinder(ctx)
		if err != nil || !strings.Contains(st.Detail, "macOS") {
			t.Fatalf("expected non-darwin reveal_app_in_finder detail, got st=%+v err=%v", st, err)
		}
		if err := lc.RevealAppInFinder(ctx); err != nil {
			t.Fatalf("RevealAppInFinder IPC failed on non-darwin: %v", err)
		}
	}

	// Discover lazily spawns real dive-runtime -readonly-bridge and returns Tier-1 + Tier-2 agents.
	snap, err := lc.CLIBridgeDiscover(ctx, false)
	if err != nil {
		t.Fatalf("CLIBridgeDiscover via launcher failed: %v", err)
	}
	if !snap.SupportedOnBuild || len(snap.Agents) < 4 {
		t.Fatalf("unexpected CLI bridge snapshot: %+v", snap)
	}
}

func TestOrchestratorCLIBridgeCancelKillsHangingSubprocess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX process liveness check runs on Unix/Linux/macOS")
	}
	binDir := t.TempDir()
	createStubBinaries(t, binDir)
	stateDir := t.TempDir()
	mockBinDir := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "mock-pi.pid")

	// Build real dive-runtime into binDir.
	rtDst := filepath.Join(binDir, binName("dive-runtime"))
	_ = os.Remove(rtDst)
	buildCmd := exec.Command("go", "build", "-o", rtDst, "../../cmd/dive-runtime")
	if raw, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build dive-runtime: %v\n%s", err, string(raw))
	}

	// Place a hanging mock `pi` binary on PATH that satisfies mandatory tool-lock flags,
	// writes its PID to pidFile, and blocks until killed.
	mockPi := filepath.Join(mockBinDir, "pi")
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = \"--version\" ]; then echo 'mock-pi 1.0.0'; exit 0; fi\n" +
		"if [ \"$1\" = \"--help\" ]; then echo 'usage: pi --mode rpc --no-tools --no-extensions --no-mcp --no-session'; exit 0; fi\n" +
		"echo $$ > '" + pidFile + "'\n" +
		"exec sleep 30\n"
	if err := os.WriteFile(mockPi, []byte(script), 0o755); err != nil {
		t.Fatalf("write mock pi: %v", err)
	}
	t.Setenv("PATH", mockBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	selfExe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	if resolved, rErr := filepath.EvalSymlinks(selfExe); rErr == nil && resolved != "" {
		selfExe = filepath.Clean(resolved)
	}
	orch, err := New(Config{
		BinDir:         binDir,
		LauncherBinary: selfExe,
		StateDir:       stateDir,
	})
	if err != nil {
		t.Fatalf("New Orchestrator: %v", err)
	}
	defer func() { _ = orch.Close(context.Background()) }()

	payload, _ := json.Marshal(ipc.CLIBridgeRequest{
		Action:  "turn",
		AgentID: "pi",
		Prompt:  "hang until cancelled",
	})
	turnCtx, turnCancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		_, err := orch.handleCLIBridge(turnCtx, payload)
		errCh <- err
	}()

	var childPID int
	startWait := time.Now().Add(5 * time.Second)
	for time.Now().Before(startWait) {
		raw, rErr := os.ReadFile(pidFile)
		if rErr == nil {
			if p, pErr := strconv.Atoi(strings.TrimSpace(string(raw))); pErr == nil && p > 0 {
				childPID = p
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if childPID == 0 {
		turnCancel()
		t.Fatal("mock pi subprocess never started")
	}

	cancelAt := time.Now()
	turnCancel()
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled from handleCLIBridge, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("handleCLIBridge did not return promptly after caller cancellation")
	}

	// Verify the hanging mock pi subprocess is killed and reaped promptly.
	killDeadline := time.Now().Add(3 * time.Second)
	alive := true
	for time.Now().Before(killDeadline) {
		if err := exec.Command("kill", "-0", strconv.Itoa(childPID)).Run(); err != nil {
			alive = false
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if alive {
		t.Fatalf("hanging mock pi subprocess (pid=%d) still alive %v after caller cancel", childPID, time.Since(cancelAt))
	}
}
