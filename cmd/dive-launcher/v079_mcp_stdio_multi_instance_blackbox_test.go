package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/broker"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
	"github.com/web-casa/divemakeup/internal/platform/mock"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/store"
)

// TestConcurrentMCPStdioSubprocessesBlackBox verifies AGENTS.md §6.4 / Issue #16:
//  1. Part A spawns 3 concurrent `dive-launcher --mcp-stdio --accept-execution-consent`
//     real 7-binary installations sharing a single user HOME/data/config directory
//     (without --data-dir). Every instance must open its isolated `<runtimeDir>/state`
//     SQLite WAL store, bind its AF_UNIX socket, and authenticate RoleLauncher
//     concurrently with zero `SQLITE_BUSY` / `database is locked` collisions (and complete
//     full MCP JSON-RPC `initialize` + `tools/list` whenever OS input monitoring is available).
//  2. Part B unconditionally spawns 3 concurrent `dive-mcp` subprocesses over real AF_UNIX
//     IPC + one-shot 0600 tickets against 3 live `broker.NewDaemon` + SQLite stores,
//     verifying full concurrent MCP JSON-RPC `initialize` (`serverInfo.version == "0.7.12"`)
//     and `tools/list` even on headless CI runners without `/dev/input` or TCC grants.
func TestConcurrentMCPStdioSubprocessesBlackBox(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping multi-binary subprocess black-box test in -short mode")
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
		{name: "dive" + ext, pkg: "./cmd/dive"},
		{name: "dive-launcher" + ext, pkg: "./cmd/dive-launcher"},
		{name: "dive-broker" + ext, pkg: "./cmd/dive-broker"},
		{name: "dive-approval" + ext, pkg: "./cmd/dive-approval"},
		{name: "dive-supervisor" + ext, pkg: "./cmd/dive-supervisor"},
		{name: "dive-runtime" + ext, pkg: "./cmd/dive-runtime"},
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

	const instances = 3

	t.Run("PartA_ConcurrentLauncherMCPStdioStateIsolation", func(t *testing.T) {
		sharedHome := t.TempDir()
		sharedData := filepath.Join(sharedHome, "data")
		sharedCfg := filepath.Join(sharedHome, "config")
		sharedRuntimeBase := filepath.Join(sharedHome, "run")
		for _, d := range []string{sharedData, sharedCfg, sharedRuntimeBase} {
			if err := os.MkdirAll(d, 0o700); err != nil {
				t.Fatalf("mkdir %s: %v", d, err)
			}
		}

		launcherBin := filepath.Join(binDir, "dive-launcher"+ext)
		var startBarrier sync.WaitGroup
		startBarrier.Add(1)
		var wg sync.WaitGroup
		errs := make(chan error, instances)

		for idx := 0; idx < instances; idx++ {
			wg.Add(1)
			go func(instanceID int) {
				defer wg.Done()
				ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
				defer cancel()

				cmd := exec.CommandContext(ctx, launcherBin, "--mcp-stdio", "--accept-execution-consent")
				cmd.Dir = sharedHome
				cmd.Env = append(
					os.Environ(),
					"HOME="+sharedHome,
					"USERPROFILE="+sharedHome,
					"XDG_DATA_HOME="+sharedData,
					"XDG_CONFIG_HOME="+sharedCfg,
					"XDG_RUNTIME_DIR="+sharedRuntimeBase,
					"APPDATA="+sharedCfg,
					"LOCALAPPDATA="+sharedData,
				)
				stdin, err := cmd.StdinPipe()
				if err != nil {
					errs <- fmt.Errorf("instance %d stdin pipe: %w", instanceID, err)
					return
				}
				stdout, err := cmd.StdoutPipe()
				if err != nil {
					errs <- fmt.Errorf("instance %d stdout pipe: %w", instanceID, err)
					return
				}
				var stderr syncBuffer
				cmd.Stderr = &stderr

				startBarrier.Wait()
				if err := cmd.Start(); err != nil {
					errs <- fmt.Errorf("instance %d start: %w", instanceID, err)
					return
				}

				var waitOnce sync.Once
				waitCmd := func() {
					waitOnce.Do(func() {
						_ = stdin.Close()
						done := make(chan error, 1)
						go func() { done <- cmd.Wait() }()
						select {
						case <-done:
						case <-time.After(8 * time.Second):
							_ = cmd.Process.Kill()
							<-done
						}
					})
				}
				defer waitCmd()

				if err := verifyMCPStdioRoundTrip(stdin, stdout, instanceID); err != nil {
					// Wait for the subprocess and its stderr pipe drain to finish before inspecting stderr.
					waitCmd()
					errText := stderr.String()
					lowerErr := strings.ToLower(errText)
					if strings.Contains(lowerErr, "database is locked") || strings.Contains(lowerErr, "sqlite_busy") {
						errs <- fmt.Errorf("instance %d hit SQLite lock contention: %s", instanceID, errText)
						return
					}
					// On headless CI runners without `/dev/input` `input` group or macOS TCC Accessibility,
					// dive-broker must STILL get completely past SQLite store.Open + AF_UNIX bind +
					// RoleLauncher pipe bootstrap before failing closed exclusively on OS input permissions.
					isHeadlessInputGate := strings.Contains(errText, "linux_input_monitoring_required") ||
						strings.Contains(errText, "macos_accessibility_required") ||
						strings.Contains(errText, "SetWindowsHookEx")
					reachedPostSQLiteBootstrap := strings.Contains(errText, "registered sole verified RoleLauncher via inherited pipe")
					if isHeadlessInputGate && reachedPostSQLiteBootstrap {
						return
					}
					errs <- fmt.Errorf("instance %d failed: %w (stderr=%s)", instanceID, err, errText)
					return
				}
				lowerErr := strings.ToLower(stderr.String())
				if strings.Contains(lowerErr, "database is locked") || strings.Contains(lowerErr, "sqlite_busy") {
					errs <- fmt.Errorf("instance %d hit SQLite lock contention in stderr: %s", instanceID, stderr.String())
				}
			}(idx)
		}

		startBarrier.Done()
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Error(err)
			}
		}
	})

	t.Run("PartB_ConcurrentDiveMCPSubprocessesOverLiveBrokerIPC", func(t *testing.T) {
		mcpBin := filepath.Join(binDir, "dive-mcp"+ext)
		resolvedMCPBin := mcpBin
		if r, rErr := filepath.EvalSymlinks(mcpBin); rErr == nil && r != "" {
			resolvedMCPBin = filepath.Clean(r)
		}
		resolvedBinDir := filepath.Dir(resolvedMCPBin)

		var startBarrier sync.WaitGroup
		startBarrier.Add(1)
		var wg sync.WaitGroup
		errs := make(chan error, instances)

		for idx := 0; idx < instances; idx++ {
			wg.Add(1)
			go func(instanceID int) {
				defer wg.Done()
				rtDir, mkErr := os.MkdirTemp("", "dv-mcp-bb-")
				if mkErr != nil {
					errs <- fmt.Errorf("instance %d mktemp: %w", instanceID, mkErr)
					return
				}
				defer func() { _ = os.RemoveAll(rtDir) }()
				if runtime.GOOS != "windows" && ipc.ValidateSocketPath(filepath.Join(rtDir, "b.sock")) != nil {
					_ = os.RemoveAll(rtDir)
					var fbErr error
					rtDir, fbErr = os.MkdirTemp("/tmp", "dv-mcp-bb-")
					if fbErr != nil {
						errs <- fmt.Errorf("instance %d fallback mktemp: %w", instanceID, fbErr)
						return
					}
					defer func() { _ = os.RemoveAll(rtDir) }()
				}

				dbPath := filepath.Join(rtDir, "state", "divemakeup.db")
				st, stErr := store.Open(dbPath, "")
				if stErr != nil {
					errs <- fmt.Errorf("instance %d store.Open: %w", instanceID, stErr)
					return
				}
				defer func() { _ = st.Close() }()

				epochs := domain.NewEpochController()
				obs := mock.NewObserver(time.Now)
				sockPath := filepath.Join(rtDir, "b.sock")
				daemon, dErr := broker.NewDaemon(broker.DaemonConfig{
					SocketPath:    sockPath,
					Store:         st,
					AllowedBinDir: resolvedBinDir,
					TicketDir:     filepath.Join(rtDir, "t"),
					BrokerConfig: broker.Config{
						SessionID: fmt.Sprintf("bb-mcp-%d", instanceID),
						Epochs:    epochs,
						Ledger:    broker.NewInputLedger(fmt.Sprintf("bb-mcp-%d", instanceID), epochs.Current(), filepath.Join(rtDir, "state", "ledger.json")),
						Executor:  noopBrokerExecutor{},
						Verifier: func(ctx context.Context, _ domain.ActionProposal) (domain.ObservationSnapshot, error) {
							return obs.Capture(ctx, ports.CaptureRequest{
								SessionID: fmt.Sprintf("bb-mcp-%d", instanceID),
								Epoch:     epochs.Current(),
								ShareMode: domain.ShareFollowActive,
							})
						},
					},
				})
				if dErr != nil {
					errs <- fmt.Errorf("instance %d broker.NewDaemon: %w", instanceID, dErr)
					return
				}
				defer func() { _ = daemon.Close() }()
				daemon.Broker().SetTakeoverMonitorHealthy(true)

				ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
				defer cancel()
				ptrPath := filepath.Join(rtDir, fmt.Sprintf("mcp-ptr-%d.ptr", instanceID))
				cmd := exec.CommandContext(ctx, resolvedMCPBin, "-ticket-pointer", ptrPath)
				stdin, err := cmd.StdinPipe()
				if err != nil {
					errs <- fmt.Errorf("instance %d stdin pipe: %w", instanceID, err)
					return
				}
				stdout, err := cmd.StdoutPipe()
				if err != nil {
					errs <- fmt.Errorf("instance %d stdout pipe: %w", instanceID, err)
					return
				}
				var stderr syncBuffer
				cmd.Stderr = &stderr

				startBarrier.Wait()
				if err := cmd.Start(); err != nil {
					errs <- fmt.Errorf("instance %d start dive-mcp: %w", instanceID, err)
					return
				}
				defer func() {
					_ = stdin.Close()
					done := make(chan error, 1)
					go func() { done <- cmd.Wait() }()
					select {
					case <-done:
					case <-time.After(6 * time.Second):
						_ = cmd.Process.Kill()
					}
				}()

				principalID := fmt.Sprintf("mcp-bb-%d", instanceID)
				secret, regErr := daemon.Authenticator().RegisterPrincipalWithTTL(principalID, domain.RoleMCP, ipc.PeerIdentity{
					PID:        cmd.Process.Pid,
					BinaryPath: resolvedMCPBin,
				}, ipc.DefaultTicketTTL)
				if regErr != nil {
					errs <- fmt.Errorf("instance %d register MCP principal: %w", instanceID, regErr)
					return
				}
				ticketPath := filepath.Join(rtDir, fmt.Sprintf("mcp-%d.ticket", instanceID))
				if wErr := ipc.WriteTicketFileExclusive(ticketPath, ipc.Ticket{
					PrincipalID:     principalID,
					Role:            domain.RoleMCP,
					SocketPath:      sockPath,
					SecretHex:       hex.EncodeToString(secret),
					ExpiresAtUnixMs: time.Now().Add(ipc.DefaultTicketTTL).UTC().UnixMilli(),
				}); wErr != nil {
					clear(secret)
					errs <- fmt.Errorf("instance %d write ticket: %w", instanceID, wErr)
					return
				}
				clear(secret)
				if pErr := ipc.WriteTicketPointerExclusive(ptrPath, ticketPath); pErr != nil {
					errs <- fmt.Errorf("instance %d write pointer: %w", instanceID, pErr)
					return
				}

				if err := verifyMCPStdioRoundTrip(stdin, stdout, instanceID); err != nil {
					errs <- fmt.Errorf("instance %d MCP round-trip failed: %w (stderr=%s)", instanceID, err, stderr.String())
				}
			}(idx)
		}

		startBarrier.Done()
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Error(err)
			}
		}
	})
}

func verifyMCPStdioRoundTrip(stdin io.Writer, stdout io.Reader, instanceID int) error {
	reader := bufio.NewReaderSize(stdout, 256*1024)
	sendLine := func(msg string) error {
		_, wErr := io.WriteString(stdin, msg+"\n")
		return wErr
	}
	readJSONLine := func() (map[string]any, error) {
		for {
			line, rErr := reader.ReadBytes('\n')
			if len(bytes.TrimSpace(line)) > 0 {
				var obj map[string]any
				if jErr := json.Unmarshal(bytes.TrimSpace(line), &obj); jErr == nil {
					return obj, nil
				}
			}
			if rErr != nil {
				return nil, rErr
			}
		}
	}

	initReq := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"blackbox-pool","version":"1.0.0"}}}`
	if err := sendLine(initReq); err != nil {
		return fmt.Errorf("write initialize: %w", err)
	}
	initResp, err := readJSONLine()
	if err != nil {
		return fmt.Errorf("read initialize response: %w", err)
	}
	resObj, _ := initResp["result"].(map[string]any)
	srvInfo, _ := resObj["serverInfo"].(map[string]any)
	gotVer, _ := srvInfo["version"].(string)
	if gotVer != "0.7.12" {
		return fmt.Errorf("instance %d expected serverInfo.version=0.7.12, got %q (resp=%v)", instanceID, gotVer, initResp)
	}

	if err := sendLine(`{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}`); err != nil {
		return fmt.Errorf("write initialized: %w", err)
	}
	if err := sendLine(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`); err != nil {
		return fmt.Errorf("write tools/list: %w", err)
	}
	toolsResp, err := readJSONLine()
	if err != nil {
		return fmt.Errorf("read tools/list response: %w", err)
	}
	toolsRes, _ := toolsResp["result"].(map[string]any)
	toolsSlice, _ := toolsRes["tools"].([]any)
	if len(toolsSlice) == 0 {
		return fmt.Errorf("instance %d expected non-empty tools list, got %v", instanceID, toolsResp)
	}
	return nil
}

type noopBrokerExecutor struct{}

func (noopBrokerExecutor) Execute(_ context.Context, _ domain.Action) (domain.Outcome, error) {
	return domain.OutcomeSubmitted, nil
}

func (noopBrokerExecutor) ReleaseKey(_ string) error { return nil }

func (noopBrokerExecutor) ReleaseButton(_ string) error { return nil }

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}
