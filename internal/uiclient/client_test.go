package uiclient

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"math"
	"net"
	"os"
	"path/filepath"
	"strings"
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

func TestBrokerReadClientActionVisualRoundTripAndSanitization(t *testing.T) {
	// Direct sanitization tests for NaN/Inf, invalid TargetRect, invisible runes, 24-rune cap, and deep-copy.
	if got := sanitizeActionVisualFeedback(&ipc.ActionVisualFeedback{
		Phase: "executing", ActionKind: "click", FromX: math.NaN(),
	}); got != nil {
		t.Fatalf("expected NaN FromX rejected, got %+v", got)
	}
	if got := sanitizeActionVisualFeedback(&ipc.ActionVisualFeedback{
		Phase: "executing", ActionKind: "click", TargetY: math.Inf(1),
	}); got != nil {
		t.Fatalf("expected Inf TargetY rejected, got %+v", got)
	}
	if got := sanitizeActionVisualFeedback(&ipc.ActionVisualFeedback{
		Phase: "unknown_phase", ActionKind: "click",
	}); got != nil {
		t.Fatalf("expected unknown phase rejected, got %+v", got)
	}
	if got := sanitizeActionVisualFeedback(&ipc.ActionVisualFeedback{
		Phase: "executing", ActionKind: "shell_exec",
	}); got != nil {
		t.Fatalf("expected unknown action kind rejected, got %+v", got)
	}

	// Zero-size or non-finite TargetRect is dropped while keeping valid feedback.
	for _, badRect := range []domain.Rect{
		{X: 1, Y: 2, Width: 0, Height: 10},
		{X: 1, Y: 2, Width: 10, Height: -5},
		{X: math.NaN(), Y: 2, Width: 10, Height: 10},
		{X: 1, Y: 2, Width: math.Inf(1), Height: 10},
		{X: math.MaxFloat64, Y: 0, Width: math.MaxFloat64, Height: 10},
		{X: 0, Y: math.MaxFloat64, Width: 10, Height: math.MaxFloat64},
	} {
		r := badRect
		got := sanitizeActionVisualFeedback(&ipc.ActionVisualFeedback{
			Seq: 1, Epoch: 1, Phase: "executing", ActionKind: "click",
			TargetX: 10, TargetY: 20, TargetRect: &r, BadgeText: "Click",
		})
		if got == nil || got.TargetRect != nil {
			t.Fatalf("expected bad TargetRect %+v dropped while keeping feedback, got %+v", badRect, got)
		}
	}

	// Invisible rune stripping (Cc/Cf/Zl/Zp + domain.IsInvisibleTextRune) and 24-rune cap.
	dirtyBadge := "\x00\x1b\u200B\u3164\u034F\u2800\u2028\u2029" + "ABCDEFGHIJKLMNOPQRSTUVWXYZ123456"
	dirtyDisplay := "disp\u200B-1\x07\u3164"
	srcRect := domain.Rect{X: 10, Y: 20, Width: 300, Height: 200}
	src := &ipc.ActionVisualFeedback{
		Seq:             9,
		Epoch:           4,
		Phase:           "executing",
		ActionKind:      "drag",
		DisplayID:       dirtyDisplay,
		FromX:           15,
		FromY:           25,
		TargetX:         115,
		TargetY:         225,
		TargetRect:      &srcRect,
		BadgeText:       dirtyBadge,
		UpdatedAtUnixMs: 1234567890,
	}
	sanitized := sanitizeActionVisualFeedback(src)
	if sanitized == nil {
		t.Fatal("expected sanitized feedback, got nil")
	}
	if got := len([]rune(sanitized.BadgeText)); got != 24 {
		t.Fatalf("expected 24-rune capped BadgeText, got %d (%q)", got, sanitized.BadgeText)
	}
	if sanitized.BadgeText != "ABCDEFGHIJKLMNOPQRSTUVWX" {
		t.Fatalf("unexpected BadgeText after strip+cap: %q", sanitized.BadgeText)
	}
	if sanitized.DisplayID != "disp-1" {
		t.Fatalf("unexpected DisplayID after strip: %q", sanitized.DisplayID)
	}
	// Deep-copy isolation: mutating src.TargetRect must not affect sanitized.TargetRect.
	src.TargetRect.X = 9999
	if sanitized.TargetRect == nil || sanitized.TargetRect.X != 10 {
		t.Fatalf("expected deep-copied TargetRect isolated from caller mutation, got %+v", sanitized.TargetRect)
	}

	// End-to-end Status() IPC round-trip reusing MsgBrokerStatus.
	dir, err := os.MkdirTemp("", "dv-uic-av-")
	if err != nil {
		t.Fatalf("mkdirtemp: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: "/test/dive"}
	auth := ipc.NewAuthenticator(30 * time.Second)
	secBroker, err := auth.RegisterPrincipal("ui-av-1", domain.RoleUI, peer)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	sock := filepath.Join(dir, "av.sock")
	srv, err := ipc.NewServer(ipc.ServerConfig{
		SocketPath:    sock,
		Authenticator: auth,
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
		Handler: func(_ context.Context, _ ipc.VerifiedPrincipal, msgType string, _ []byte) (any, error) {
			if msgType != ipc.MsgBrokerStatus {
				return nil, ipc.ErrForbiddenRole
			}
			r := domain.Rect{X: 100, Y: 100, Width: 800, Height: 600}
			return ipc.BrokerStatusResponse{
				SessionID:           "s-av",
				Epoch:               5,
				LockdownModeEnabled: true,
				ActionVisual: &ipc.ActionVisualFeedback{
					Seq:             12,
					Epoch:           5,
					Phase:           "executing",
					ActionKind:      "type",
					DisplayID:       "main\u200B",
					TargetRect:      &r,
					BadgeText:       "Typing\u3164\x00",
					UpdatedAtUnixMs: 1700000000000,
				},
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	defer func() { _ = srv.Close() }()

	ticket := filepath.Join(dir, "ui-av.ticket")
	if err := ipc.WriteTicketFileExclusive(ticket, ipc.Ticket{
		PrincipalID: "ui-av-1",
		Role:        domain.RoleUI,
		SocketPath:  sock,
		SecretHex:   hex.EncodeToString(secBroker),
	}); err != nil {
		t.Fatalf("write ticket: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	bc, err := DialBrokerTicket(ctx, ticket)
	if err != nil {
		t.Fatalf("DialBrokerTicket: %v", err)
	}
	defer func() { _ = bc.Close() }()

	st, err := bc.Status(ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if st.ActionVisual == nil {
		t.Fatal("expected ActionVisual in BrokerStatus")
	}
	if !st.LockdownModeEnabled {
		t.Fatal("expected LockdownModeEnabled=true to round-trip through BrokerReadClient.Status")
	}
	if st.ActionVisual.Seq != 12 || st.ActionVisual.Epoch != 5 || st.ActionVisual.Phase != "executing" || st.ActionVisual.ActionKind != "type" {
		t.Fatalf("unexpected ActionVisual: %+v", st.ActionVisual)
	}
	if st.ActionVisual.DisplayID != "main" || st.ActionVisual.BadgeText != "Typing" {
		t.Fatalf("expected sanitized DisplayID=main BadgeText=Typing, got %q %q", st.ActionVisual.DisplayID, st.ActionVisual.BadgeText)
	}
	if strings.ContainsRune(st.ActionVisual.BadgeText, '\u3164') {
		t.Fatal("invisible filler leaked through Status sanitization")
	}
	if st.ActionVisual.TargetRect == nil || st.ActionVisual.TargetRect.Width != 800 {
		t.Fatalf("unexpected TargetRect: %+v", st.ActionVisual.TargetRect)
	}
}

func TestLauncherClientExecTaskIntentsRoundTrip(t *testing.T) {
	dir, err := os.MkdirTemp("", "dv-uic-exec-")
	if err != nil {
		t.Fatalf("mkdirtemp: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: "/test/dive"}
	auth := ipc.NewAuthenticator(30 * time.Second)
	secLauncher, err := auth.RegisterPrincipal("ui-exec-1", domain.RoleUI, peer)
	if err != nil {
		t.Fatalf("register: %v", err)
	}

	var gotAction string
	var gotPrompt string
	var gotShareMode string
	var gotJobID string
	sock := filepath.Join(dir, "exec.sock")
	srv, err := ipc.NewServer(ipc.ServerConfig{
		SocketPath:    sock,
		Authenticator: auth,
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
		Handler: func(_ context.Context, _ ipc.VerifiedPrincipal, msgType string, payload []byte) (any, error) {
			if msgType != ipc.MsgUserIntent {
				return nil, ipc.ErrForbiddenRole
			}
			var req ipc.UserIntentRequest
			_ = json.Unmarshal(payload, &req)
			gotAction = req.Action
			switch req.Action {
			case "run_exec_task":
				gotPrompt = req.Prompt
				gotShareMode = req.ShareMode
				return ipc.UserIntentResponse{
					Mode:        "controlled_exec",
					BrokerReady: true,
					ExecTask: &ipc.ExecTaskStatusPayload{
						TaskID:          "task-1",
						JobID:           "job-1",
						State:           "running",
						MaxSteps:        req.MaxSteps,
						Summary:         "Starting\u200B task",
						Detail:          "Step 1\x00",
						UpdatedAtUnixMs: 1700000001000,
					},
				}, nil
			case "status":
				return ipc.UserIntentResponse{
					Mode:            "controlled_exec",
					LauncherExePath: "/opt/DiveMakeup/dive-launcher",
					BrokerReady:     true,
				}, nil
			case "exec_task_status":
				gotJobID = req.JobID
				return ipc.UserIntentResponse{
					Mode:        "controlled_exec",
					BrokerReady: true,
					ExecTask: &ipc.ExecTaskStatusPayload{
						TaskID:           "task-1",
						JobID:            req.JobID,
						State:            "awaiting_approval",
						StepCount:        1,
						MaxSteps:         8,
						Summary:          "Waiting approval",
						CostNanoUSD:      450000,
						CostTokens:       1234,
						CostPricedReqs:   3,
						CostUnpricedReqs: 1,
					},
				}, nil
			case "cancel_exec_task":
				gotJobID = req.JobID
				return ipc.UserIntentResponse{
					Mode:        "controlled_exec",
					BrokerReady: true,
					ExecTask: &ipc.ExecTaskStatusPayload{
						TaskID: "task-1",
						JobID:  req.JobID,
						State:  "cancelled",
					},
				}, nil
			default:
				return nil, ipc.ErrForbiddenRole
			}
		},
	})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	defer func() { _ = srv.Close() }()

	ticket := filepath.Join(dir, "ui-exec.ticket")
	if err := ipc.WriteTicketFileExclusive(ticket, ipc.Ticket{
		PrincipalID: "ui-exec-1",
		Role:        domain.RoleUI,
		SocketPath:  sock,
		SecretHex:   hex.EncodeToString(secLauncher),
	}); err != nil {
		t.Fatalf("write ticket: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	lc, err := DialLauncherTicket(ctx, ticket)
	if err != nil {
		t.Fatalf("DialLauncherTicket: %v", err)
	}
	defer func() { _ = lc.Close() }()

	if _, err := lc.RunExecTask(ctx, "   ", "follow_active", nil, 5); err == nil {
		t.Fatal("expected empty prompt rejected fail-closed")
	}
	runSt, err := lc.RunExecTask(ctx, "Open Notes", "follow_active", nil, 6)
	if err != nil || gotAction != "run_exec_task" || gotPrompt != "Open Notes" || gotShareMode != "follow_active" {
		t.Fatalf("RunExecTask unexpected: st=%+v action=%q err=%v", runSt, gotAction, err)
	}
	if runSt.JobID != "job-1" || runSt.Summary != "Starting task" || runSt.Detail != "Step 1" || runSt.MaxSteps != 6 {
		t.Fatalf("expected sanitized ExecTaskStatus, got %+v", runSt)
	}
	st, err := lc.Status(ctx)
	if err != nil || st.LauncherExePath != "/opt/DiveMakeup/dive-launcher" {
		t.Fatalf("expected LauncherExePath mirrored on LauncherState, got st=%+v err=%v", st, err)
	}
	pollSt, err := lc.ExecTaskStatus(ctx, "job-1")
	if err != nil || gotJobID != "job-1" || pollSt.State != "awaiting_approval" || pollSt.StepCount != 1 {
		t.Fatalf("ExecTaskStatus unexpected: st=%+v err=%v", pollSt, err)
	}
	if pollSt.CostNanoUSD != 450000 || pollSt.CostTokens != 1234 || pollSt.CostPricedReqs != 3 || pollSt.CostUnpricedReqs != 1 {
		t.Fatalf("expected Cost* fields mirrored on ExecTaskStatus, got %+v", pollSt)
	}
	canSt, err := lc.CancelExecTask(ctx, "job-1")
	if err != nil || canSt.State != "cancelled" {
		t.Fatalf("CancelExecTask unexpected: st=%+v err=%v", canSt, err)
	}
}

func TestLauncherClientWave1BApprovalTierSettingsAndTicket(t *testing.T) {
	dir, err := os.MkdirTemp("", "dv-uic-w1b-")
	if err != nil {
		t.Fatalf("mkdirtemp: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: "/test/dive"}
	auth := ipc.NewAuthenticator(30 * time.Second)
	secLauncher, err := auth.RegisterPrincipal("ui-w1b-1", domain.RoleUI, peer)
	if err != nil {
		t.Fatalf("register launcher: %v", err)
	}
	secBroker, err := auth.RegisterPrincipal("ui-w1b-b", domain.RoleUI, peer)
	if err != nil {
		t.Fatalf("register broker: %v", err)
	}

	var gotWantTicket bool
	var gotEnableTier string
	var gotSetTier string
	var gotSettingsTarget string
	sock := filepath.Join(dir, "w1b.sock")
	srv, err := ipc.NewServer(ipc.ServerConfig{
		SocketPath:    sock,
		Authenticator: auth,
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
		Handler: func(_ context.Context, _ ipc.VerifiedPrincipal, msgType string, payload []byte) (any, error) {
			switch msgType {
			case ipc.MsgBrokerStatus:
				return ipc.BrokerStatusResponse{
					SessionID:    "s-w1b",
					Epoch:        2,
					ApprovalTier: "strict",
				}, nil
			case ipc.MsgUserIntent:
				var req ipc.UserIntentRequest
				_ = json.Unmarshal(payload, &req)
				switch req.Action {
				case "status":
					gotWantTicket = req.WantBrokerTicket
					return ipc.UserIntentResponse{
						Mode:             "controlled_exec",
						BrokerReady:      true,
						BrokerTicketPath: "/tmp/ui-read.ticket",
						ApprovalTier:     "relaxed_safe",
						LastErrorCode:    "macos_accessibility_required",
					}, nil
				case "enable_execution":
					gotEnableTier = req.ApprovalTier
					return ipc.UserIntentResponse{
						Mode:         "controlled_exec",
						BrokerReady:  true,
						ApprovalTier: req.ApprovalTier,
					}, nil
				case "set_approval_tier":
					gotSetTier = req.ApprovalTier
					return ipc.UserIntentResponse{
						Mode:         "controlled_exec",
						BrokerReady:  true,
						ApprovalTier: req.ApprovalTier,
					}, nil
				case "open_os_execution_settings":
					gotSettingsTarget = req.Target
					return ipc.UserIntentResponse{Mode: "tutor", Detail: "ok"}, nil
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

	lTicket := filepath.Join(dir, "ui-w1b.ticket")
	if err := ipc.WriteTicketFileExclusive(lTicket, ipc.Ticket{
		PrincipalID: "ui-w1b-1",
		Role:        domain.RoleUI,
		SocketPath:  sock,
		SecretHex:   hex.EncodeToString(secLauncher),
	}); err != nil {
		t.Fatalf("write launcher ticket: %v", err)
	}
	bTicket := filepath.Join(dir, "ui-w1b-b.ticket")
	if err := ipc.WriteTicketFileExclusive(bTicket, ipc.Ticket{
		PrincipalID: "ui-w1b-b",
		Role:        domain.RoleUI,
		SocketPath:  sock,
		SecretHex:   hex.EncodeToString(secBroker),
	}); err != nil {
		t.Fatalf("write broker ticket: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	lc, err := DialLauncherTicket(ctx, lTicket)
	if err != nil {
		t.Fatalf("DialLauncherTicket: %v", err)
	}
	defer func() { _ = lc.Close() }()

	st, err := lc.StatusWithBrokerTicket(ctx)
	if err != nil || !gotWantTicket || st.BrokerTicketPath != "/tmp/ui-read.ticket" || st.ApprovalTier != "relaxed_safe" || st.LastErrorCode != "macos_accessibility_required" {
		t.Fatalf("StatusWithBrokerTicket unexpected: st=%+v wantTicket=%v err=%v", st, gotWantTicket, err)
	}

	if _, err := lc.EnableExecutionWithTier(ctx, false, "strict"); err == nil {
		t.Fatal("expected EnableExecutionWithTier(false) rejected")
	}
	en, err := lc.EnableExecutionWithTier(ctx, true, " strict ")
	if err != nil || gotEnableTier != "strict" || en.ApprovalTier != "strict" {
		t.Fatalf("EnableExecutionWithTier unexpected: en=%+v got=%q err=%v", en, gotEnableTier, err)
	}

	if _, err := lc.SetApprovalTier(ctx, "   "); err == nil {
		t.Fatal("expected empty SetApprovalTier rejected")
	}
	tierSt, err := lc.SetApprovalTier(ctx, "standard")
	if err != nil || gotSetTier != "standard" || tierSt.ApprovalTier != "standard" {
		t.Fatalf("SetApprovalTier unexpected: st=%+v got=%q err=%v", tierSt, gotSetTier, err)
	}

	for _, bad := range []string{"", "camera", "accessibility;whoami", "ACCESSIBILITY"} {
		if err := lc.OpenOSExecutionSettings(ctx, bad); err == nil {
			t.Fatalf("expected invalid target %q rejected", bad)
		}
	}
	if err := lc.OpenOSExecutionSettings(ctx, "accessibility"); err != nil || gotSettingsTarget != "accessibility" {
		t.Fatalf("OpenOSExecutionSettings(accessibility) unexpected: target=%q err=%v", gotSettingsTarget, err)
	}
	if err := lc.OpenOSExecutionSettings(ctx, "input_monitoring"); err != nil || gotSettingsTarget != "input_monitoring" {
		t.Fatalf("OpenOSExecutionSettings(input_monitoring) unexpected: target=%q err=%v", gotSettingsTarget, err)
	}

	bc, err := DialBrokerTicket(ctx, bTicket)
	if err != nil {
		t.Fatalf("DialBrokerTicket: %v", err)
	}
	defer func() { _ = bc.Close() }()
	bst, err := bc.Status(ctx)
	if err != nil || bst.ApprovalTier != "strict" {
		t.Fatalf("BrokerReadClient.Status ApprovalTier unexpected: bst=%+v err=%v", bst, err)
	}
}

func TestLauncherAndBrokerClientWindowLockAndLocalSTT(t *testing.T) {
	dir, err := os.MkdirTemp("", "dv-uic-w10-")
	if err != nil {
		t.Fatalf("mkdirtemp: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: "/test/dive"}
	auth := ipc.NewAuthenticator(30 * time.Second)
	secLauncher, err := auth.RegisterPrincipal("ui-w10-l", domain.RoleUI, peer)
	if err != nil {
		t.Fatalf("register launcher: %v", err)
	}
	secBroker, err := auth.RegisterPrincipal("ui-w10-b", domain.RoleUI, peer)
	if err != nil {
		t.Fatalf("register broker: %v", err)
	}

	var gotAction string
	var gotLock bool
	var gotModel string
	sock := filepath.Join(dir, "w10.sock")
	srv, err := ipc.NewServer(ipc.ServerConfig{
		SocketPath:    sock,
		Authenticator: auth,
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
		Handler: func(_ context.Context, _ ipc.VerifiedPrincipal, msgType string, payload []byte) (any, error) {
			switch msgType {
			case ipc.MsgBrokerStatus:
				return ipc.BrokerStatusResponse{
					SessionID:         "s-w10",
					Epoch:             9,
					WindowLockEnabled: true,
					LockedWindowID:    "win-42",
					LockedAppLabel:    "Notes\u200B",
				}, nil
			case ipc.MsgUserIntent:
				var req ipc.UserIntentRequest
				_ = json.Unmarshal(payload, &req)
				gotAction = req.Action
				switch req.Action {
				case "set_window_lock":
					gotLock = req.WindowLockEnabled
					return ipc.UserIntentResponse{
						Mode:              "controlled_exec",
						BrokerReady:       true,
						WindowLockEnabled: req.WindowLockEnabled,
						LockedWindowID:    "win-42",
						LockedAppLabel:    "Notes\u200B",
					}, nil
				case "local_stt_download":
					gotModel = req.STTModelID
					return ipc.UserIntentResponse{
						Mode: "tutor",
						LocalSTT: &ipc.LocalSTTStatusPayload{
							Supported:        true,
							RuntimeInstalled: true,
							DownloadingID:    req.STTModelID,
							DownloadPercent:  45,
							DownloadStatus:   "downloading",
						},
					}, nil
				case "local_stt_cancel_download":
					return ipc.UserIntentResponse{
						Mode: "tutor",
						LocalSTT: &ipc.LocalSTTStatusPayload{
							Supported:      true,
							DownloadStatus: "cancelled",
						},
					}, nil
				case "local_stt_start":
					gotModel = req.STTModelID
					return ipc.UserIntentResponse{
						Mode: "tutor",
						LocalSTT: &ipc.LocalSTTStatusPayload{
							Supported:        true,
							RuntimeInstalled: true,
							ModelInstalled:   true,
							Running:          true,
							LoopbackBaseURL:  "http://127.0.0.1:8179/v1",
							BearerToken:      "tok-placeholder-not-logged",
							ActiveModelID:    req.STTModelID,
							LicenseSummary:   "MIT",
						},
					}, nil
				case "local_stt_stop":
					return ipc.UserIntentResponse{
						Mode: "tutor",
						LocalSTT: &ipc.LocalSTTStatusPayload{
							Supported:        true,
							RuntimeInstalled: true,
							ModelInstalled:   true,
							Running:          false,
						},
					}, nil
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

	lTicket := filepath.Join(dir, "ui-w10-l.ticket")
	if err := ipc.WriteTicketFileExclusive(lTicket, ipc.Ticket{
		PrincipalID: "ui-w10-l",
		Role:        domain.RoleUI,
		SocketPath:  sock,
		SecretHex:   hex.EncodeToString(secLauncher),
	}); err != nil {
		t.Fatalf("write launcher ticket: %v", err)
	}
	bTicket := filepath.Join(dir, "ui-w10-b.ticket")
	if err := ipc.WriteTicketFileExclusive(bTicket, ipc.Ticket{
		PrincipalID: "ui-w10-b",
		Role:        domain.RoleUI,
		SocketPath:  sock,
		SecretHex:   hex.EncodeToString(secBroker),
	}); err != nil {
		t.Fatalf("write broker ticket: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	lc, err := DialLauncherTicket(ctx, lTicket)
	if err != nil {
		t.Fatalf("DialLauncherTicket: %v", err)
	}
	defer func() { _ = lc.Close() }()

	ls, err := lc.SetWindowLock(ctx, true)
	if err != nil || gotAction != "set_window_lock" || !gotLock || !ls.WindowLockEnabled || ls.LockedWindowID != "win-42" || ls.LockedAppLabel != "Notes" {
		t.Fatalf("SetWindowLock(true) unexpected: action=%q lock=%v state=%+v err=%v", gotAction, gotLock, ls, err)
	}

	dl, err := lc.LocalSTTDownload(ctx, " sensevoice-small ")
	if err != nil || gotAction != "local_stt_download" || gotModel != "sensevoice-small" || dl.LocalSTT == nil || dl.LocalSTT.DownloadPercent != 45 {
		t.Fatalf("LocalSTTDownload unexpected: action=%q model=%q err=%v", gotAction, gotModel, err)
	}

	cn, err := lc.LocalSTTCancelDownload(ctx)
	if err != nil || gotAction != "local_stt_cancel_download" || cn.LocalSTT == nil || cn.LocalSTT.DownloadStatus != "cancelled" {
		t.Fatalf("LocalSTTCancelDownload unexpected: action=%q err=%v", gotAction, err)
	}

	st, err := lc.LocalSTTStart(ctx, " sensevoice-small ")
	if err != nil || gotAction != "local_stt_start" || gotModel != "sensevoice-small" || st.LocalSTT == nil || !st.LocalSTT.Running || st.LocalSTT.LoopbackBaseURL != "http://127.0.0.1:8179/v1" || st.LocalSTT.BearerToken == "" || st.LocalSTT.LicenseSummary != "MIT" {
		t.Fatalf("LocalSTTStart unexpected: action=%q model=%q running=%v err=%v", gotAction, gotModel, st.LocalSTT != nil && st.LocalSTT.Running, err)
	}

	sp, err := lc.LocalSTTStop(ctx)
	if err != nil || gotAction != "local_stt_stop" || sp.LocalSTT == nil || sp.LocalSTT.Running {
		t.Fatalf("LocalSTTStop unexpected: action=%q err=%v", gotAction, err)
	}

	bc, err := DialBrokerTicket(ctx, bTicket)
	if err != nil {
		t.Fatalf("DialBrokerTicket: %v", err)
	}
	defer func() { _ = bc.Close() }()
	bst, err := bc.Status(ctx)
	if err != nil || !bst.WindowLockEnabled || bst.LockedWindowID != "win-42" || bst.LockedAppLabel != "Notes" {
		t.Fatalf("BrokerReadClient.Status window lock unexpected: bst=%+v err=%v", bst, err)
	}
}
