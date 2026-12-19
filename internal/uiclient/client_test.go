package uiclient

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/ipc"
)

func TestLauncherAndBrokerReadClientRoundTripAndConsentFailClosed(t *testing.T) {
	dir, err := os.MkdirTemp("", "dv-uic-")
	if err != nil {
		t.Fatalf("mkdirtemp: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: "/test/dive"}
	auth := ipc.NewAuthenticator(30 * time.Second)
	secLauncher, err := auth.RegisterPrincipal("ui-launch-1", domain.RoleUI, peer)
	if err != nil {
		t.Fatalf("register ui-launch: %v", err)
	}
	secBroker, err := auth.RegisterPrincipal("ui-broker-1", domain.RoleUI, peer)
	if err != nil {
		t.Fatalf("register ui-broker: %v", err)
	}

	sock := filepath.Join(dir, "c.sock")
	srv, err := ipc.NewServer(ipc.ServerConfig{
		SocketPath:    sock,
		Authenticator: auth,
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
		Handler: func(_ context.Context, _ ipc.VerifiedPrincipal, msgType string, payload []byte) (any, error) {
			switch msgType {
			case ipc.MsgUserIntent:
				var req ipc.UserIntentRequest
				_ = json.Unmarshal(payload, &req)
				if req.Action == "enable_execution" && req.ConsentAcknowledged {
					return ipc.UserIntentResponse{Mode: "controlled_exec", BrokerReady: true, ApprovalPID: 4242}, nil
				}
				return ipc.UserIntentResponse{Mode: "tutor", BrokerReady: false}, nil
			case ipc.MsgBrokerStatus:
				return ipc.BrokerStatusResponse{SessionID: "s1", Epoch: 3, MonitorHealthy: true, ApprovalReady: true}, nil
			case ipc.MsgTaskList:
				return ipc.TaskListResponse{Tasks: []ipc.TaskSummary{{ID: "t1", Title: "Demo", Status: "completed"}}}, nil
			case ipc.MsgTaskSteps:
				return ipc.TaskStepsResponse{
					TaskID: "t1",
					Steps: []ipc.TaskStepSummary{{
						Seq:             1,
						ActionID:        "a1",
						ActionKind:      "click",
						Summary:         "Click save",
						Outcome:         domain.OutcomeVerified,
						Verified:        true,
						AnnotationsJSON: `[{"op":"circle","points":[{"x":120,"y":80}],"radius":20,"color":"blue"}]`,
					}},
				}, nil
			case ipc.MsgEmergencyStop:
				return ipc.EmergencyStopResponse{OldEpoch: 3, NewEpoch: 4}, nil
			default:
				return nil, ipc.ErrForbiddenRole
			}
		},
	})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	defer func() { _ = srv.Close() }()

	// Write ticket for LauncherClient and verify consumption deletes file.
	lTicket := filepath.Join(dir, "ui-launch.ticket")
	if err := ipc.WriteTicketFileExclusive(lTicket, ipc.Ticket{
		PrincipalID: "ui-launch-1",
		Role:        domain.RoleUI,
		SocketPath:  sock,
		SecretHex:   hex.EncodeToString(secLauncher),
	}); err != nil {
		t.Fatalf("write launcher ticket: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	lc, err := DialLauncherTicket(ctx, lTicket)
	if err != nil {
		t.Fatalf("DialLauncherTicket: %v", err)
	}
	defer func() { _ = lc.Close() }()
	if _, err := os.Stat(lTicket); !os.IsNotExist(err) {
		t.Fatalf("expected ticket deleted after consume")
	}

	// Fail closed when consentAck == false.
	if _, err := lc.EnableExecution(ctx, false); err == nil {
		t.Fatalf("expected EnableExecution(false) to fail closed")
	}
	resp, err := lc.EnableExecution(ctx, true)
	if err != nil || resp.Mode != "controlled_exec" || resp.ApprovalPID != 4242 {
		t.Fatalf("EnableExecution(true) unexpected: resp=%+v err=%v", resp, err)
	}

	// Verify BrokerReadClient read-only calls + validated annotation decoding.
	bTicket := filepath.Join(dir, "ui-broker.ticket")
	if err := ipc.WriteTicketFileExclusive(bTicket, ipc.Ticket{
		PrincipalID: "ui-broker-1",
		Role:        domain.RoleUI,
		SocketPath:  sock,
		SecretHex:   hex.EncodeToString(secBroker),
	}); err != nil {
		t.Fatalf("write broker ticket: %v", err)
	}
	bc, err := DialBrokerTicket(ctx, bTicket)
	if err != nil {
		t.Fatalf("DialBrokerTicket: %v", err)
	}
	defer func() { _ = bc.Close() }()

	tasks, err := bc.ListTasks(ctx, 10)
	if err != nil || len(tasks) != 1 || tasks[0].ID != "t1" {
		t.Fatalf("ListTasks unexpected: %+v err=%v", tasks, err)
	}
	steps, err := bc.ListTaskSteps(ctx, "t1", 0, 10)
	if err != nil || len(steps.Steps) != 1 {
		t.Fatalf("ListTaskSteps unexpected: %+v err=%v", steps, err)
	}
	// Codex P2-10: Outcome MUST be human-readable string ("verified"), NEVER uint8 Unicode control char!
	if steps.Steps[0].Outcome != "verified" {
		t.Fatalf("expected Outcome=\"verified\", got %q", steps.Steps[0].Outcome)
	}
	annots := steps.Steps[0].Annotations
	if len(annots) != 1 || annots[0].Op != dsl.AnnotCircle {
		t.Fatalf("ListTaskSteps validated annotations unexpected: %+v", annots)
	}
	// Invalid/malformed annotations are dropped fail-closed.
	if bad := DecodeValidatedAnnotations(`[{"op":"circle","points":[{"x":1,"y":2}],"radius":-5}]`); len(bad) != 0 {
		t.Fatalf("expected invalid negative-radius annotation dropped, got %+v", bad)
	}
	stopResp, err := bc.EmergencyStop(ctx, domain.RevokeEscTerminate, "user stop")
	if err != nil || stopResp.NewEpoch != 4 {
		t.Fatalf("EmergencyStop unexpected: %+v err=%v", stopResp, err)
	}
}

func TestLauncherClientCLIBridgePrivacyAndRevealAppInFinder(t *testing.T) {
	dir, err := os.MkdirTemp("", "dv-uic-cb-")
	if err != nil {
		t.Fatalf("mkdirtemp: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: "/test/dive"}
	auth := ipc.NewAuthenticator(30 * time.Second)
	secLauncher, err := auth.RegisterPrincipal("ui-cb-1", domain.RoleUI, peer)
	if err != nil {
		t.Fatalf("register: %v", err)
	}

	var gotRevealAction string
	var gotTurnPrivacy bool
	var gotCancelledTag string
	var gotDiscoverTier2 bool
	sock := filepath.Join(dir, "cb.sock")
	srv, err := ipc.NewServer(ipc.ServerConfig{
		SocketPath:    sock,
		Authenticator: auth,
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
		Handler: func(_ context.Context, _ ipc.VerifiedPrincipal, msgType string, payload []byte) (any, error) {
			switch msgType {
			case ipc.MsgUserIntent:
				var req ipc.UserIntentRequest
				_ = json.Unmarshal(payload, &req)
				gotRevealAction = req.Action
				return ipc.UserIntentResponse{Mode: "tutor", Detail: "ok"}, nil
			case ipc.MsgCLIBridge:
				var req ipc.CLIBridgeRequest
				if err := json.Unmarshal(payload, &req); err != nil {
					return nil, err
				}
				switch req.Action {
				case "discover":
					gotDiscoverTier2 = req.AllowTier2OptIn
					return ipc.CLIBridgeResponse{
						SupportedOnBuild: true,
						Agents: []ipc.CLIBridgeAgentStatus{
							{ID: "codex", DisplayName: "Codex CLI", Tier: 1, Installed: true, SupportsVision: true, ReadOnlyVerified: true},
						},
					}, nil
				case "probe":
					return ipc.CLIBridgeResponse{
						SupportedOnBuild: true,
						Agents: []ipc.CLIBridgeAgentStatus{
							{ID: req.AgentID, DisplayName: "OpenCode", Tier: 1, Installed: true, SupportsVision: true, ReadOnlyVerified: true, AvailableModels: []string{"m1"}},
						},
					}, nil
				case "turn":
					gotTurnPrivacy = req.PrivacyCertified
					return ipc.CLIBridgeResponse{
						SupportedOnBuild: true,
						ReplyText:        "bridge reply ok",
						ModelUsed:        req.ModelID,
						RequestTag:       req.RequestTag,
					}, nil
				case "cancel":
					gotCancelledTag = req.RequestTag
					return ipc.CLIBridgeResponse{SupportedOnBuild: true, RequestTag: req.RequestTag}, nil
				default:
					return nil, ipc.ErrForbiddenRole
				}
			default:
				return nil, ipc.ErrForbiddenRole
			}
		},
	})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	defer func() { _ = srv.Close() }()

	lTicket := filepath.Join(dir, "ui-cb.ticket")
	if err := ipc.WriteTicketFileExclusive(lTicket, ipc.Ticket{
		PrincipalID: "ui-cb-1",
		Role:        domain.RoleUI,
		SocketPath:  sock,
		SecretHex:   hex.EncodeToString(secLauncher),
	}); err != nil {
		t.Fatalf("write ticket: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	lc, err := DialLauncherTicket(ctx, lTicket)
	if err != nil {
		t.Fatalf("DialLauncherTicket: %v", err)
	}
	defer func() { _ = lc.Close() }()

	// 1. Discover
	snap, err := lc.CLIBridgeDiscover(ctx, true)
	if err != nil || !snap.SupportedOnBuild || !gotDiscoverTier2 || len(snap.Agents) != 1 || snap.Agents[0].ID != "codex" {
		t.Fatalf("CLIBridgeDiscover unexpected: snap=%+v tier2=%v err=%v", snap, gotDiscoverTier2, err)
	}

	// 2. Probe
	info, err := lc.CLIBridgeProbe(ctx, "opencode", false)
	if err != nil || info.ID != "opencode" || !info.ReadOnlyVerified || len(info.AvailableModels) != 1 {
		t.Fatalf("CLIBridgeProbe unexpected: info=%+v err=%v", info, err)
	}

	// 3. Turn fail-closed guards BEFORE IPC call
	if _, err := lc.CLIBridgeTurn(ctx, CLIBridgeTurnRequest{AgentID: "codex", Prompt: "   "}); err == nil {
		t.Fatal("expected empty prompt rejected fail-closed")
	}
	oversized := make([]byte, ipc.MaxCLIBridgeImageBytes+1)
	if _, err := lc.CLIBridgeTurn(ctx, CLIBridgeTurnRequest{AgentID: "codex", Prompt: "hi", ImagePNG: oversized, PrivacyCertified: true}); err == nil {
		t.Fatal("expected oversized PNG (>512 KiB) rejected fail-closed")
	}
	if _, err := lc.CLIBridgeTurn(ctx, CLIBridgeTurnRequest{AgentID: "codex", Prompt: "hi", ImagePNG: []byte("png"), PrivacyCertified: false}); err == nil {
		t.Fatal("expected uncertified ImagePNG rejected fail-closed")
	}

	// 4. Valid certified image turn
	resp, err := lc.CLIBridgeTurn(ctx, CLIBridgeTurnRequest{
		AgentID:          "codex",
		ModelID:          "o4-mini",
		Prompt:           "describe window",
		ImagePNG:         []byte("fake-png-bytes"),
		ImageSHA256:      "abc",
		PrivacyCertified: true,
		Epoch:            7,
		RequestTag:       "tag-42",
	})
	if err != nil || !resp.SupportedOnBuild || resp.ReplyText != "bridge reply ok" || !gotTurnPrivacy || resp.RequestTag != "tag-42" {
		t.Fatalf("CLIBridgeTurn unexpected: resp=%+v privacy=%v err=%v", resp, gotTurnPrivacy, err)
	}

	// 5. Cancel
	if err := lc.CLIBridgeCancel(ctx, "tag-42"); err != nil || gotCancelledTag != "tag-42" {
		t.Fatalf("CLIBridgeCancel unexpected: tag=%q err=%v", gotCancelledTag, err)
	}

	// 6. RevealAppInFinder sends action without any path field
	if err := lc.RevealAppInFinder(ctx); err != nil || gotRevealAction != "reveal_app_in_finder" {
		t.Fatalf("RevealAppInFinder unexpected: action=%q err=%v", gotRevealAction, err)
	}
}

func TestCLIBridgeTurnAutoTagAndCancelPropagation(t *testing.T) {
	dir, err := os.MkdirTemp("", "dv-uic-can-")
	if err != nil {
		t.Fatalf("mkdirtemp: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: "/test/dive"}
	auth := ipc.NewAuthenticator(30 * time.Second)
	secLauncher, err := auth.RegisterPrincipal("ui-can-1", domain.RoleUI, peer)
	if err != nil {
		t.Fatalf("register: %v", err)
	}

	turnStarted := make(chan string, 1)
	cancelGot := make(chan string, 1)
	sock := filepath.Join(dir, "can.sock")
	srv, err := ipc.NewServer(ipc.ServerConfig{
		SocketPath:    sock,
		Authenticator: auth,
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
		Handler: func(ctx context.Context, _ ipc.VerifiedPrincipal, msgType string, payload []byte) (any, error) {
			if msgType != ipc.MsgCLIBridge {
				return nil, ipc.ErrForbiddenRole
			}
			var req ipc.CLIBridgeRequest
			if err := json.Unmarshal(payload, &req); err != nil {
				return nil, err
			}
			switch req.Action {
			case "turn":
				turnStarted <- req.RequestTag
				select {
				case <-ctx.Done():
				case <-time.After(5 * time.Second):
				}
				return ipc.CLIBridgeResponse{SupportedOnBuild: true, RequestTag: req.RequestTag, ErrorText: "cancelled"}, nil
			case "cancel":
				cancelGot <- req.RequestTag
				return ipc.CLIBridgeResponse{SupportedOnBuild: true, RequestTag: req.RequestTag}, nil
			default:
				return nil, ipc.ErrForbiddenRole
			}
		},
	})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	defer func() { _ = srv.Close() }()

	lTicket := filepath.Join(dir, "ui-can.ticket")
	if err := ipc.WriteTicketFileExclusive(lTicket, ipc.Ticket{
		PrincipalID: "ui-can-1",
		Role:        domain.RoleUI,
		SocketPath:  sock,
		SecretHex:   hex.EncodeToString(secLauncher),
	}); err != nil {
		t.Fatalf("write ticket: %v", err)
	}

	dialCtx, dialCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer dialCancel()
	lc, err := DialLauncherTicket(dialCtx, lTicket)
	if err != nil {
		t.Fatalf("DialLauncherTicket: %v", err)
	}
	defer func() { _ = lc.Close() }()

	turnCtx, turnCancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		_, err := lc.CLIBridgeTurn(turnCtx, CLIBridgeTurnRequest{
			AgentID: "pi",
			Prompt:  "hang forever",
		})
		errCh <- err
	}()

	var autoTag string
	select {
	case autoTag = <-turnStarted:
		if autoTag == "" {
			t.Fatal("expected CLIBridgeTurn to auto-generate non-empty RequestTag")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for turn request")
	}

	turnCancel()
	select {
	case err := <-errCh:
		if err != context.Canceled {
			t.Fatalf("expected context.Canceled from CLIBridgeTurn, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for cancelled CLIBridgeTurn to return")
	}
	select {
	case gotTag := <-cancelGot:
		if gotTag != autoTag {
			t.Fatalf("expected CLIBridgeCancel tag %q, got %q", autoTag, gotTag)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("expected CLIBridgeCancel to be sent after ctx cancellation")
	}
}
