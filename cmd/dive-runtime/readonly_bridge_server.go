//go:build !mas && !msstore

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
)

type readOnlyBridgeServerOpts struct {
	SocketPath    string
	TicketFile    string
	PeerPID       int
	PeerBin       string
	PeerInspector func(conn net.Conn) (ipc.PeerIdentity, error)
	Manager       *BridgeManager
	Logger        *slog.Logger
}

// RunReadOnlyBridgeServer runs dive-runtime in strictly isolated read-only CLI bridge mode:
//   - Accepts ONLY ipc.MsgCLIBridge from the launcher-provisioned RoleUI principal (verified via OS peer + HMAC).
//   - NEVER acquires a write lease, NEVER calls MsgTaskCreate/MsgActionProposal, NEVER links internal/broker.
//   - Shuts down cleanly and cancels all active CLI subprocess groups on disconnect or ctx cancel.
func RunReadOnlyBridgeServer(ctx context.Context, socketPath, ticketFile string, peerPID int, peerBin string, logger *slog.Logger) error {
	return runReadOnlyBridgeServerWithOpts(ctx, readOnlyBridgeServerOpts{
		SocketPath: socketPath,
		TicketFile: ticketFile,
		PeerPID:    peerPID,
		PeerBin:    peerBin,
		Logger:     logger,
	})
}

func defaultSiblingLauncherBin() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil && resolved != "" {
		exe = resolved
	}
	name := "dive-launcher"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Clean(filepath.Join(filepath.Dir(exe), name))
}

func runReadOnlyBridgeServerWithOpts(ctx context.Context, opts readOnlyBridgeServerOpts) error {
	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	if strings.TrimSpace(opts.TicketFile) == "" {
		return errors.New("readonly-bridge: -bridge-ticket is required")
	}
	ticket, secret, err := ipc.ConsumeTicketFile(opts.TicketFile)
	if err != nil {
		return fmt.Errorf("readonly-bridge: consume ticket: %w", err)
	}
	defer clear(secret)
	if ticket.Role != domain.RoleUI {
		return fmt.Errorf("readonly-bridge: ticket role %q is not ui", ticket.Role)
	}

	sock := strings.TrimSpace(opts.SocketPath)
	if sock == "" {
		sock = ticket.SocketPath
	}
	if err := ipc.ValidateSocketPath(sock); err != nil {
		return err
	}
	if filepath.Clean(sock) != filepath.Clean(ticket.SocketPath) {
		return errors.New("readonly-bridge: -bridge-socket does not match ticket socket path")
	}

	peerPID := opts.PeerPID
	if peerPID <= 0 {
		peerPID = os.Getppid()
	}
	peerBin := strings.TrimSpace(opts.PeerBin)
	if peerBin == "" {
		peerBin = defaultSiblingLauncherBin()
	}
	if resolved, rErr := filepath.EvalSymlinks(peerBin); rErr == nil && resolved != "" {
		peerBin = filepath.Clean(resolved)
	}
	if peerPID <= 0 || peerBin == "" {
		return ipc.ErrInvalidPeer
	}

	auth := ipc.NewAuthenticator(30 * time.Second)
	if err := auth.RegisterPrincipalWithSecret(ticket.PrincipalID, domain.RoleUI, ipc.PeerIdentity{
		PID:        peerPID,
		BinaryPath: peerBin,
	}, secret); err != nil {
		return fmt.Errorf("readonly-bridge: register principal: %w", err)
	}
	clear(secret)

	mgr := opts.Manager
	ownMgr := false
	if mgr == nil {
		mgr = NewBridgeManager()
		ownMgr = true
	}
	if ownMgr {
		defer mgr.Close()
	}

	disconnectCh := make(chan struct{})
	var closeOnce sync.Once
	srv, err := ipc.NewServer(ipc.ServerConfig{
		SocketPath:    sock,
		Authenticator: auth,
		PeerInspector: opts.PeerInspector,
		IODeadline:    60 * time.Second,
		Handler: func(reqCtx context.Context, vp ipc.VerifiedPrincipal, msgType string, payload []byte) (any, error) {
			if vp.Role != domain.RoleUI || msgType != ipc.MsgCLIBridge {
				return nil, ipc.ErrForbiddenRole
			}
			var req ipc.CLIBridgeRequest
			if len(payload) > 0 {
				if err := json.Unmarshal(payload, &req); err != nil {
					return nil, fmt.Errorf("readonly-bridge: decode request: %w", err)
				}
			}
			return mgr.Handle(reqCtx, req), nil
		},
		OnDisconnect: func(_ ipc.VerifiedPrincipal) {
			mgr.Close()
			closeOnce.Do(func() { close(disconnectCh) })
		},
	})
	if err != nil {
		return fmt.Errorf("readonly-bridge: start IPC server: %w", err)
	}
	defer func() { _ = srv.Close() }()

	logger.Info("readonly CLI bridge server listening", "socket", sock, "peer_pid", peerPID)
	select {
	case <-ctx.Done():
	case <-disconnectCh:
	}
	return nil
}
