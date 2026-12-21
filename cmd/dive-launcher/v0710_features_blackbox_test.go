package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/broker"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
	"github.com/web-casa/divemakeup/internal/store"
)

// TestV0710FeaturesBlackBox verifies AGENTS.md §6.4 end-to-end across real OS process boundaries:
//  1. PrintMCPConfigAllHostsSubprocess exercises `dive-launcher --print-mcp-config` across default,
//     antigravity, agy, codex, opencode, and all hosts, verifying valid JSON/TOML, `divemakeup`
//     entries, and zero leaked secrets.
//  2. MCPSubprocessObserveFirstSingleUseAndWindowLockBlackBox runs a live `broker.NewDaemon` backed
//     by SQLite over an OS socket and spawns two real `dive-mcp` subprocesses over stdio JSON-RPC
//     to verify 9 tools including `divemakeup_observe`, fail-closed unverified action rejection,
//     sensitive-window title/image redaction, `observe: true` inline next_observation, cross-process
//     single-use token replay rejection, `RoleLauncher` `ipc.MsgSetWindowLock` reflected in
//     `divemakeup_status` (sanitized `locked_app_label` only), and fail-closed `open_app` / `Alt+Tab`
//     blocking while locked.
func TestV0710FeaturesBlackBox(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping v0.7.10 multi-binary subprocess black-box test in -short mode")
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	binDir := t.TempDir()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}

	buildTargets := []struct {
		name string
		pkg  string
	}{
		{name: "dive-launcher" + ext, pkg: "./cmd/dive-launcher"},
		{name: "dive-mcp" + ext, pkg: "./cmd/dive-mcp"},
	}
	for _, target := range buildTargets {
		outPath := filepath.Join(binDir, target.name)
		buildCtx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		cmd := exec.CommandContext(buildCtx, "go", "build", "-o", outPath, target.pkg)
		cmd.Dir = repoRoot
		cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
		out, bErr := cmd.CombinedOutput()
		cancel()
		if bErr != nil {
			t.Fatalf("build %s failed: %v\n%s", target.pkg, bErr, string(out))
		}
	}

	t.Run("PrintMCPConfigAllHostsSubprocess", func(t *testing.T) {
		launcherBin := filepath.Join(binDir, "dive-launcher"+ext)
		runCLI := func(args ...string) string {
			t.Helper()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			var stdout, stderr bytes.Buffer
			cmd := exec.CommandContext(ctx, launcherBin, args...)
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("dive-launcher %v failed: %v (stderr=%s)", args, err, stderr.String())
			}
			out := stdout.String()
			assertV0710NoSecretsLeaked(t, fmt.Sprintf("args=%v", args), out)
			return out
		}

		// Default flagless output must be valid JSON with mcpServers.divemakeup.
		defOut := runCLI("--print-mcp-config")
		var defObj map[string]any
		if err := json.Unmarshal([]byte(defOut), &defObj); err != nil {
			t.Fatalf("default --print-mcp-config invalid JSON: %v\n%s", err, defOut)
		}
		defServers, ok := defObj["mcpServers"].(map[string]any)
		if !ok || defServers["divemakeup"] == nil {
			t.Fatalf("default output missing mcpServers.divemakeup:\n%s", defOut)
		}

		// antigravity & agy JSON configs.
		for _, host := range []string{"antigravity", "agy"} {
			out := runCLI("--print-mcp-config", "--mcp-host", host)
			var obj map[string]any
			if err := json.Unmarshal([]byte(out), &obj); err != nil {
				t.Fatalf("--mcp-host %s invalid JSON: %v\n%s", host, err, out)
			}
			servers, ok := obj["mcpServers"].(map[string]any)
			if !ok || servers["divemakeup"] == nil {
				t.Fatalf("--mcp-host %s missing mcpServers.divemakeup:\n%s", host, out)
			}
		}

		// opencode JSON config.
		opencodeOut := runCLI("--print-mcp-config", "--mcp-host", "opencode")
		var opencodeObj map[string]any
		if err := json.Unmarshal([]byte(opencodeOut), &opencodeObj); err != nil {
			t.Fatalf("--mcp-host opencode invalid JSON: %v\n%s", err, opencodeOut)
		}
		mcpMap, ok := opencodeObj["mcp"].(map[string]any)
		if !ok || mcpMap["divemakeup"] == nil {
			t.Fatalf("--mcp-host opencode missing mcp.divemakeup:\n%s", opencodeOut)
		}

		// codex TOML config.
		codexOut := runCLI("--print-mcp-config", "--mcp-host", "codex")
		if !strings.Contains(codexOut, "[mcp_servers.divemakeup]") {
			t.Fatalf("--mcp-host codex missing [mcp_servers.divemakeup] section:\n%s", codexOut)
		}
		if !strings.Contains(codexOut, "command = ") || !strings.Contains(codexOut, "--mcp-stdio") {
			t.Fatalf("--mcp-host codex missing expected command/--mcp-stdio TOML fields:\n%s", codexOut)
		}

		// all combined JSON config.
		allOut := runCLI("--print-mcp-config", "--mcp-host", "all")
		var allObj map[string]any
		if err := json.Unmarshal([]byte(allOut), &allObj); err != nil {
			t.Fatalf("--mcp-host all invalid JSON: %v\n%s", err, allOut)
		}
		for _, k := range []string{"antigravity", "claude_desktop", "cursor", "codex_toml", "opencode"} {
			val, exists := allObj[k]
			if !exists || val == nil {
				t.Fatalf("--mcp-host all missing key %q:\n%s", k, allOut)
			}
		}
		if !strings.Contains(allOut, "divemakeup") {
			t.Fatalf("--mcp-host all missing divemakeup entries:\n%s", allOut)
		}
	})

	t.Run("MCPSubprocessObserveFirstSingleUseAndWindowLockBlackBox", func(t *testing.T) {
		mcpBin := filepath.Join(binDir, "dive-mcp"+ext)
		resolvedMCPBin := v0710CanonicalPath(t, mcpBin)
		resolvedBinDir := filepath.Dir(resolvedMCPBin)

		rtDir, mkErr := os.MkdirTemp("", "dv-v0710-bb-")
		if mkErr != nil {
			t.Fatalf("mktemp: %v", mkErr)
		}
		t.Cleanup(func() { _ = os.RemoveAll(rtDir) })
		if runtime.GOOS != "windows" && ipc.ValidateSocketPath(filepath.Join(rtDir, "b.sock")) != nil {
			_ = os.RemoveAll(rtDir)
			var fbErr error
			rtDir, fbErr = os.MkdirTemp("/tmp", "dv-v0710-bb-")
			if fbErr != nil {
				t.Fatalf("fallback mktemp: %v", fbErr)
			}
			t.Cleanup(func() { _ = os.RemoveAll(rtDir) })
		}

		dbPath := filepath.Join(rtDir, "state", "divemakeup.db")
		st, stErr := store.Open(dbPath, "")
		if stErr != nil {
			t.Fatalf("store.Open: %v", stErr)
		}
		t.Cleanup(func() { _ = st.Close() })

		const (
			sessionID    = "bb-v0710-sess"
			rawWinTitle  = "TOP-SECRET-SALARY-DOC"
			targetAppID  = "com.apple.Notes"
			targetWinID  = "win-notes-v0710"
			targetWinPID = 4100
			targetWinSeq = int64(987654)
		)

		sampleJPEG := makeV0710TestJPEG(t, 160, 120)
		var sensitiveMode atomic.Bool
		epochs := domain.NewEpochController()
		sockPath := filepath.Join(rtDir, "b.sock")

		daemon, dErr := broker.NewDaemon(broker.DaemonConfig{
			SocketPath:    sockPath,
			Store:         st,
			AllowedBinDir: resolvedBinDir,
			TicketDir:     filepath.Join(rtDir, "t"),
			BrokerConfig: broker.Config{
				SessionID: sessionID,
				Epochs:    epochs,
				Ledger:    broker.NewInputLedger(sessionID, epochs.Current(), filepath.Join(rtDir, "state", "ledger.json")),
				Executor:  v0710NoopExecutor{},
				Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
					return domain.ObservationSnapshot{
						ObservationID:   p.ObservationID,
						SessionID:       sessionID,
						Epoch:           epochs.Current(),
						DisplayRevision: 1,
						TargetRevision:  1,
						CapturedAt:      time.Now(),
						EncodedJPEG:     sampleJPEG,
						ActiveWindow: domain.WindowIdentity{
							WindowID:             targetWinID,
							PID:                  targetWinPID,
							ProcessStartUnixNano: targetWinSeq,
							AppID:                targetAppID,
							Title:                rawWinTitle,
							Integrity:            domain.IntegrityMedium,
							SensitiveApp:         sensitiveMode.Load(),
							Bounds:               domain.Rect{X: 0, Y: 0, Width: 1200, Height: 800},
						},
					}, nil
				},
			},
		})
		if dErr != nil {
			t.Fatalf("broker.NewDaemon: %v", dErr)
		}
		t.Cleanup(func() { _ = daemon.Close() })
		daemon.Broker().SetTakeoverMonitorHealthy(true)
		if err := daemon.Broker().SetApprovalTier(broker.ApprovalTierFullAuto); err != nil {
			t.Fatalf("SetApprovalTier(full_auto): %v", err)
		}

		// Spawn dive-mcp subprocess #1.
		mcp1, cleanup1 := spawnV0710MCPSubprocess(t, daemon, sockPath, rtDir, resolvedMCPBin, "mcp-v0710-1")
		defer cleanup1()

		// 1. Initialize & assert tools/list exposes divemakeup_observe + divemakeup_propose_action (9 tools total).
		tools := mcp1.initializeAndListTools(t)
		if len(tools) != 9 {
			t.Fatalf("expected exactly 9 MCP tools, got %d: %v", len(tools), tools)
		}
		toolSet := make(map[string]bool, len(tools))
		for _, name := range tools {
			toolSet[name] = true
		}
		for _, reqTool := range []string{"divemakeup_observe", "divemakeup_propose_action", "divemakeup_status", "divemakeup_acquire_lease"} {
			if !toolSet[reqTool] {
				t.Fatalf("tools/list missing required tool %q (got %v)", reqTool, tools)
			}
		}

		// Acquire lease on subprocess #1.
		leaseResp := mcp1.callToolOK(t, "divemakeup_acquire_lease", map[string]any{})
		var lease ipc.LeaseResponse
		unmarshalV0710Struct(t, leaseResp, &lease)
		if lease.SessionID == "" || lease.Epoch == 0 {
			t.Fatalf("unexpected lease response: %+v", lease)
		}

		// 2. Propose action WITHOUT a valid divemakeup_observe token MUST fail closed.
		for _, badObs := range []string{"", "obs-never-issued-v0710"} {
			isErr, errText := mcp1.callToolExpectError(t, "divemakeup_propose_action", map[string]any{
				"action_id":      "v0710-no-obs-" + badObs,
				"session_id":     lease.SessionID,
				"epoch":          lease.Epoch,
				"observation_id": badObs,
				"kind":           "move",
				"x":              50,
				"y":              50,
			})
			if !isErr {
				t.Fatalf("expected propose_action with observation_id=%q to fail closed", badObs)
			}
			if !strings.Contains(strings.ToLower(errText), "observation") && !strings.Contains(strings.ToLower(errText), "observe") {
				t.Fatalf("expected observation error for observation_id=%q, got %q", badObs, errText)
			}
		}

		// 3a. Sensitive-window observation MUST redact title & JPEG even under full_auto, while minting obs-... token.
		sensitiveMode.Store(true)
		sensRaw := mcp1.callToolOK(t, "divemakeup_observe", map[string]any{"include_image": true})
		var sensObs ipc.BrokerObserveResponse
		unmarshalV0710Struct(t, sensRaw, &sensObs)
		if !strings.HasPrefix(sensObs.ObservationID, "obs-") {
			t.Fatalf("expected obs-... token for sensitive observation, got %q", sensObs.ObservationID)
		}
		if !sensObs.Redacted || sensObs.ActiveWindowTitle != "[REDACTED]" || sensObs.JPEGBase64 != "" {
			t.Fatalf("SECURITY FAILURE: sensitive observe was not fully redacted: redacted=%v title=%q hasJPEG=%v",
				sensObs.Redacted, sensObs.ActiveWindowTitle, sensObs.JPEGBase64 != "")
		}
		if strings.Contains(sensObs.ActiveWindowTitle, rawWinTitle) {
			t.Fatalf("SECURITY FAILURE: raw window title leaked in sensitive observe: %q", sensObs.ActiveWindowTitle)
		}
		blindErr, blindMsg := mcp1.callToolExpectError(t, "divemakeup_propose_action", map[string]any{
			"action_id":      "v0710-blind-redacted-obs",
			"session_id":     lease.SessionID,
			"epoch":          lease.Epoch,
			"observation_id": sensObs.ObservationID,
			"kind":           "move",
			"x":              55,
			"y":              55,
		})
		if !blindErr {
			t.Fatal("SECURITY FAILURE: blind MCP action using redacted observation token MUST fail closed")
		}
		if !strings.Contains(strings.ToLower(blindMsg), "redacted") && !strings.Contains(strings.ToLower(blindMsg), "blocked") {
			t.Fatalf("expected redacted/blocked error message, got %q", blindMsg)
		}

		// 3b. Normal observation returns valid obs-... token and JPEG.
		sensitiveMode.Store(false)
		normRaw := mcp1.callToolOK(t, "divemakeup_observe", map[string]any{"include_image": true})
		var normObs ipc.BrokerObserveResponse
		unmarshalV0710Struct(t, normRaw, &normObs)
		if !strings.HasPrefix(normObs.ObservationID, "obs-") || normObs.Redacted || normObs.JPEGBase64 == "" {
			t.Fatalf("unexpected normal observe output: id=%q redacted=%v hasJPEG=%v",
				normObs.ObservationID, normObs.Redacted, normObs.JPEGBase64 != "")
		}

		// 3c. Propose action with observe:true returns verified/submitted AND inline next_observation.observation_id.
		propRaw := mcp1.callToolOK(t, "divemakeup_propose_action", map[string]any{
			"action_id":      "v0710-inline-obs-1",
			"session_id":     lease.SessionID,
			"epoch":          lease.Epoch,
			"observation_id": normObs.ObservationID,
			"kind":           "move",
			"x":              60,
			"y":              60,
			"observe":        true,
		})
		var propOut struct {
			ActionID        string                     `json:"action_id"`
			Outcome         string                     `json:"outcome"`
			NextObservation *ipc.BrokerObserveResponse `json:"next_observation"`
		}
		unmarshalV0710Struct(t, propRaw, &propOut)
		if propOut.Outcome != "verified" && propOut.Outcome != "submitted" {
			t.Fatalf("expected outcome verified or submitted, got %q (%v)", propOut.Outcome, propOut)
		}
		if propOut.NextObservation == nil || !strings.HasPrefix(propOut.NextObservation.ObservationID, "obs-") ||
			propOut.NextObservation.ObservationID == normObs.ObservationID {
			t.Fatalf("expected fresh inline next_observation.observation_id, got %+v", propOut.NextObservation)
		}

		// Release lease & stop subprocess #1 before spawning subprocess #2.
		_ = mcp1.callToolOK(t, "divemakeup_release_lease", map[string]any{})
		cleanup1()

		// 3d. Spawn dive-mcp subprocess #2 and verify replaying already-consumed first obs-... token fails closed!
		mcp2, cleanup2 := spawnV0710MCPSubprocess(t, daemon, sockPath, rtDir, resolvedMCPBin, "mcp-v0710-2")
		defer cleanup2()

		_ = mcp2.initializeAndListTools(t)
		leaseRaw2 := mcp2.callToolOK(t, "divemakeup_acquire_lease", map[string]any{})
		var lease2 ipc.LeaseResponse
		unmarshalV0710Struct(t, leaseRaw2, &lease2)

		replayedErr, replayMsg := mcp2.callToolExpectError(t, "divemakeup_propose_action", map[string]any{
			"action_id":      "v0710-replay-cross-proc",
			"session_id":     lease2.SessionID,
			"epoch":          lease2.Epoch,
			"observation_id": normObs.ObservationID,
			"kind":           "move",
			"x":              70,
			"y":              70,
		})
		if !replayedErr {
			t.Fatal("SECURITY FAILURE: replaying already-consumed obs token across second dive-mcp subprocess MUST fail closed")
		}
		if !strings.Contains(strings.ToLower(replayMsg), "consumed") && !strings.Contains(strings.ToLower(replayMsg), "observation") {
			t.Fatalf("unexpected replay rejection message: %q", replayMsg)
		}

		// 4. Exercise ipc.MsgSetWindowLock as real OS-verified RoleLauncher over IPC.
		selfExe, err := os.Executable()
		if err != nil {
			t.Fatalf("os.Executable: %v", err)
		}
		selfExe = v0710CanonicalPath(t, selfExe)
		launchPeer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: selfExe}
		launchSecret, err := daemon.Authenticator().RegisterPrincipal("launcher-v0710", domain.RoleLauncher, launchPeer)
		if err != nil {
			t.Fatalf("register RoleLauncher principal: %v", err)
		}
		ipcCtx, ipcCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer ipcCancel()
		launchCli, err := ipc.Dial(ipcCtx, daemon.Server().SocketPath(), "launcher-v0710", launchSecret)
		clear(launchSecret)
		if err != nil {
			t.Fatalf("dial broker as RoleLauncher: %v", err)
		}
		defer func() { _ = launchCli.Close() }()

		var lockResp ipc.SetWindowLockResponse
		if err := launchCli.Call(ipcCtx, ipc.MsgSetWindowLock, ipc.SetWindowLockRequest{Enabled: true}, &lockResp); err != nil {
			t.Fatalf("RoleLauncher MsgSetWindowLock(true) failed: %v", err)
		}
		if !lockResp.WindowLockEnabled || lockResp.LockedWindowID != targetWinID || lockResp.LockedAppLabel != targetAppID {
			t.Fatalf("unexpected SetWindowLockResponse: %+v", lockResp)
		}
		if strings.Contains(lockResp.LockedAppLabel, rawWinTitle) {
			t.Fatalf("SECURITY FAILURE: raw window title leaked in SetWindowLockResponse.LockedAppLabel")
		}

		// Verify divemakeup_status reflects window_lock_enabled: true and sanitized locked_app_label only.
		statusRaw := mcp2.callToolOK(t, "divemakeup_status", map[string]any{})
		var statusResp ipc.BrokerStatusResponse
		unmarshalV0710Struct(t, statusRaw, &statusResp)
		if !statusResp.WindowLockEnabled || statusResp.LockedAppLabel != targetAppID {
			t.Fatalf("unexpected divemakeup_status while locked: %+v", statusResp)
		}
		statusJSON, _ := json.Marshal(statusResp)
		if strings.Contains(string(statusJSON), rawWinTitle) {
			t.Fatalf("SECURITY FAILURE: raw window title leaked in divemakeup_status: %s", string(statusJSON))
		}

		// Mint fresh observe token and verify ActionOpenApp & Alt+Tab are rejected fail-closed while locked.
		for _, tc := range []struct {
			name string
			args map[string]any
		}{
			{
				name: "open_app",
				args: map[string]any{
					"action_id": "v0710-lock-open-app",
					"kind":      "open_app",
					"text":      "Safari",
				},
			},
			{
				name: "alt_tab",
				args: map[string]any{
					"action_id": "v0710-lock-alt-tab",
					"kind":      "hotkey",
					"keys":      []string{"alt", "tab"},
				},
			},
		} {
			freshRaw := mcp2.callToolOK(t, "divemakeup_observe", map[string]any{})
			var freshObs ipc.BrokerObserveResponse
			unmarshalV0710Struct(t, freshRaw, &freshObs)
			tc.args["session_id"] = lease2.SessionID
			tc.args["epoch"] = lease2.Epoch
			tc.args["observation_id"] = freshObs.ObservationID

			blocked, msg := mcp2.callToolExpectError(t, "divemakeup_propose_action", tc.args)
			if !blocked {
				t.Fatalf("SECURITY FAILURE: %s MUST be rejected fail-closed while window lock is enabled", tc.name)
			}
			if !strings.Contains(strings.ToLower(msg), "window_lock") && !strings.Contains(strings.ToLower(msg), "window lock") && !strings.Contains(strings.ToLower(msg), "outside") {
				t.Fatalf("expected window-lock rejection reason for %s, got %q", tc.name, msg)
			}
		}

		// Verify unlocking via RoleLauncher clears status cleanly.
		if err := launchCli.Call(ipcCtx, ipc.MsgSetWindowLock, ipc.SetWindowLockRequest{Enabled: false}, &lockResp); err != nil {
			t.Fatalf("RoleLauncher MsgSetWindowLock(false) failed: %v", err)
		}
		statusAfterRaw := mcp2.callToolOK(t, "divemakeup_status", map[string]any{})
		var statusAfter ipc.BrokerStatusResponse
		unmarshalV0710Struct(t, statusAfterRaw, &statusAfter)
		if statusAfter.WindowLockEnabled {
			t.Fatalf("expected window_lock_enabled=false after unlock, got %+v", statusAfter)
		}
		if errors.Is(context.DeadlineExceeded, ipcCtx.Err()) {
			t.Fatalf("IPC context unexpectedly expired")
		}
	})
}

type v0710MCPClient struct {
	stdin  io.WriteCloser
	reader *bufio.Reader
	stderr *v0710SyncBuffer
	nextID int
}

func spawnV0710MCPSubprocess(
	t *testing.T,
	daemon *broker.Daemon,
	sockPath, rtDir, resolvedMCPBin, principalID string,
) (*v0710MCPClient, func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	ptrPath := filepath.Join(rtDir, principalID+".ptr")
	cmd := exec.CommandContext(ctx, resolvedMCPBin, "-ticket-pointer", ptrPath)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		t.Fatalf("%s stdin pipe: %v", principalID, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		t.Fatalf("%s stdout pipe: %v", principalID, err)
	}
	stderr := &v0710SyncBuffer{}
	cmd.Stderr = stderr

	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("start %s: %v", principalID, err)
	}

	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			_ = stdin.Close()
			cancel()
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			select {
			case <-done:
			case <-time.After(6 * time.Second):
				_ = cmd.Process.Kill()
				<-done
			}
		})
	}

	secret, regErr := daemon.Authenticator().RegisterPrincipalWithTTL(principalID, domain.RoleMCP, ipc.PeerIdentity{
		PID:        cmd.Process.Pid,
		BinaryPath: resolvedMCPBin,
	}, ipc.DefaultTicketTTL)
	if regErr != nil {
		cleanup()
		t.Fatalf("register MCP principal %s: %v", principalID, regErr)
	}
	ticketPath := filepath.Join(rtDir, principalID+".ticket")
	if wErr := ipc.WriteTicketFileExclusive(ticketPath, ipc.Ticket{
		PrincipalID:     principalID,
		Role:            domain.RoleMCP,
		SocketPath:      sockPath,
		SecretHex:       hex.EncodeToString(secret),
		ExpiresAtUnixMs: time.Now().Add(ipc.DefaultTicketTTL).UTC().UnixMilli(),
	}); wErr != nil {
		clear(secret)
		cleanup()
		t.Fatalf("write ticket %s: %v", principalID, wErr)
	}
	clear(secret)
	if pErr := ipc.WriteTicketPointerExclusive(ptrPath, ticketPath); pErr != nil {
		cleanup()
		t.Fatalf("write ticket pointer %s: %v", principalID, pErr)
	}

	return &v0710MCPClient{
		stdin:  stdin,
		reader: bufio.NewReaderSize(stdout, 512*1024),
		stderr: stderr,
		nextID: 1,
	}, cleanup
}

func (c *v0710MCPClient) sendRPC(t *testing.T, method string, params any) map[string]any {
	t.Helper()
	id := c.nextID
	c.nextID++
	req := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal %s: %v", method, err)
	}
	if _, err := c.stdin.Write(append(raw, '\n')); err != nil {
		t.Fatalf("write %s: %v (stderr=%s)", method, err, c.stderr.String())
	}
	for {
		line, rErr := c.reader.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			var obj map[string]any
			if jErr := json.Unmarshal(trimmed, &obj); jErr == nil {
				if respID, ok := obj["id"].(float64); ok && int(respID) == id {
					return obj
				}
			}
		}
		if rErr != nil {
			t.Fatalf("read response for %s (id=%d): %v (stderr=%s)", method, id, rErr, c.stderr.String())
		}
	}
}

func (c *v0710MCPClient) initializeAndListTools(t *testing.T) []string {
	t.Helper()
	initResp := c.sendRPC(t, "initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "v0710-blackbox", "version": "1.0.0"},
	})
	if initResp["error"] != nil {
		t.Fatalf("initialize error: %v (stderr=%s)", initResp["error"], c.stderr.String())
	}
	if _, err := io.WriteString(c.stdin, `{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}`+"\n"); err != nil {
		t.Fatalf("write initialized notification: %v", err)
	}
	toolsResp := c.sendRPC(t, "tools/list", map[string]any{})
	if toolsResp["error"] != nil {
		t.Fatalf("tools/list error: %v (stderr=%s)", toolsResp["error"], c.stderr.String())
	}
	resObj, _ := toolsResp["result"].(map[string]any)
	rawTools, _ := resObj["tools"].([]any)
	names := make([]string, 0, len(rawTools))
	for _, entry := range rawTools {
		if m, ok := entry.(map[string]any); ok {
			if name, ok := m["name"].(string); ok {
				names = append(names, name)
			}
		}
	}
	return names
}

func (c *v0710MCPClient) callToolRaw(t *testing.T, name string, args map[string]any) (structured any, isErr bool, errText string) {
	t.Helper()
	resp := c.sendRPC(t, "tools/call", map[string]any{
		"name":      name,
		"arguments": args,
	})
	if rpcErr, ok := resp["error"]; ok && rpcErr != nil {
		b, _ := json.Marshal(rpcErr)
		return nil, true, string(b)
	}
	resObj, _ := resp["result"].(map[string]any)
	if resErr, ok := resObj["isError"].(bool); ok && resErr {
		isErr = true
	}
	if sc, ok := resObj["structuredContent"]; ok && sc != nil {
		structured = sc
	}
	if content, ok := resObj["content"].([]any); ok {
		var parts []string
		for _, item := range content {
			if m, ok := item.(map[string]any); ok {
				if txt, ok := m["text"].(string); ok && txt != "" {
					parts = append(parts, txt)
					if structured == nil && !isErr {
						var parsed any
						if json.Unmarshal([]byte(txt), &parsed) == nil {
							structured = parsed
						}
					}
				}
			}
		}
		errText = strings.Join(parts, "\n")
	}
	return structured, isErr, errText
}

func (c *v0710MCPClient) callToolOK(t *testing.T, name string, args map[string]any) any {
	t.Helper()
	sc, isErr, errText := c.callToolRaw(t, name, args)
	if isErr {
		t.Fatalf("tool %s unexpectedly failed: %s (stderr=%s)", name, errText, c.stderr.String())
	}
	return sc
}

func (c *v0710MCPClient) callToolExpectError(t *testing.T, name string, args map[string]any) (bool, string) {
	t.Helper()
	_, isErr, errText := c.callToolRaw(t, name, args)
	return isErr, errText
}

func unmarshalV0710Struct(t *testing.T, src any, dst any) {
	t.Helper()
	raw, err := json.Marshal(src)
	if err != nil {
		t.Fatalf("marshal tool payload: %v", err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		t.Fatalf("unmarshal tool payload %s: %v", string(raw), err)
	}
}

func v0710CanonicalPath(t *testing.T, p string) string {
	t.Helper()
	if r, err := filepath.EvalSymlinks(p); err == nil && r != "" {
		return filepath.Clean(r)
	}
	return filepath.Clean(p)
}

func assertV0710NoSecretsLeaked(t *testing.T, label, output string) {
	t.Helper()
	lower := strings.ToLower(output)
	for _, needle := range []string{"sk-", "secret_hex", "api_key", "apikey", "bearer ", "challenge_nonce"} {
		if strings.Contains(lower, needle) {
			t.Fatalf("SECURITY FAILURE (%s): suspicious secret marker %q in output:\n%s", label, needle, output)
		}
	}
}

func makeV0710TestJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 60, G: 120, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("encode test jpeg: %v", err)
	}
	return buf.Bytes()
}

type v0710NoopExecutor struct{}

func (v0710NoopExecutor) Execute(_ context.Context, _ domain.Action) (domain.Outcome, error) {
	return domain.OutcomeSubmitted, nil
}

func (v0710NoopExecutor) ReleaseKey(_ string) error { return nil }

func (v0710NoopExecutor) ReleaseButton(_ string) error { return nil }

type v0710SyncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *v0710SyncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *v0710SyncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}
