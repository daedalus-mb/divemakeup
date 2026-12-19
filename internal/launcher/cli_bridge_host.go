//go:build !mas && !msstore

package launcher

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
)

const cliBridgeDialTimeout = 5 * time.Second

type cliBridgeHostState struct {
	bridgeOpMu   sync.Mutex
	bridgeProc   *managedProc
	bridgeClient *ipc.Client
	bridgeSock   string
	bridgeTicket string
}

func (o *Orchestrator) ensureCLIBridgeClient(ctx context.Context) (*ipc.Client, error) {
	o.bridgeOpMu.Lock()
	defer o.bridgeOpMu.Unlock()

	o.mu.Lock()
	closed := o.closed
	o.mu.Unlock()
	if closed {
		return nil, errors.New("launcher: orchestrator closed")
	}

	if o.bridgeClient != nil {
		select {
		case <-o.bridgeClient.Done():
			o.teardownCLIBridgeLocked()
		default:
			return o.bridgeClient, nil
		}
	}

	bins, err := DiscoverSiblingBinaries(o.bins.Dir)
	if err != nil {
		return nil, err
	}

	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("launcher: mint CLI bridge secret: %w", err)
	}
	defer clear(secret)

	seq := o.ticketSeq.Add(1)
	sockPath := filepath.Join(o.runtimeDir, "c.sock")
	if err := ipc.ValidateSocketPath(sockPath); err != nil {
		return nil, fmt.Errorf("launcher: CLI bridge socket path invalid: %w", err)
	}
	_ = os.Remove(sockPath)
	ticketPath := filepath.Join(o.runtimeDir, fmt.Sprintf("c-%d.ticket", seq))
	principalID := fmt.Sprintf("ui-bridge-%d", seq)
	if err := ipc.WriteTicketFileExclusive(ticketPath, ipc.Ticket{
		PrincipalID:     principalID,
		Role:            domain.RoleUI,
		SocketPath:      sockPath,
		SecretHex:       hex.EncodeToString(secret),
		ExpiresAtUnixMs: time.Now().Add(ipc.DefaultTicketTTL).UTC().UnixMilli(),
	}); err != nil {
		return nil, fmt.Errorf("launcher: write CLI bridge ticket: %w", err)
	}

	cmd := exec.Command(bins.Runtime,
		"-readonly-bridge",
		"-bridge-socket", sockPath,
		"-bridge-ticket", ticketPath,
		"-bridge-peer-pid", fmt.Sprintf("%d", os.Getpid()),
		"-bridge-peer-bin", o.launcherBin,
	)
	configureBackgroundCmd(cmd)
	cmd.Stderr = os.Stderr
	mp, err := startManaged(cmd)
	if err != nil {
		_ = os.Remove(ticketPath)
		return nil, fmt.Errorf("launcher: spawn dive-runtime -readonly-bridge: %w", err)
	}
	if err := o.guard.Attach(mp.pid()); err != nil {
		mp.stopBounded(2 * time.Second)
		_ = os.Remove(ticketPath)
		_ = os.Remove(sockPath)
		return nil, fmt.Errorf("launcher: attach readonly bridge to process guard: %w", err)
	}

	dialCtx, cancel := context.WithTimeout(ctx, cliBridgeDialTimeout)
	defer cancel()
	var lastErr error
	for {
		c, dErr := ipc.Dial(dialCtx, sockPath, principalID, secret)
		if dErr == nil {
			o.bridgeProc = mp
			o.bridgeClient = c
			o.bridgeSock = sockPath
			o.bridgeTicket = ticketPath
			o.logger.Info("started isolated readonly CLI bridge sidecar", "pid", mp.pid())
			return c, nil
		}
		lastErr = dErr
		select {
		case exitErr := <-mp.done:
			_ = os.Remove(ticketPath)
			_ = os.Remove(sockPath)
			return nil, fmt.Errorf("launcher: readonly CLI bridge exited during startup: %v (dial err: %v)", exitErr, lastErr)
		case <-dialCtx.Done():
			mp.stopBounded(2 * time.Second)
			_ = os.Remove(ticketPath)
			_ = os.Remove(sockPath)
			return nil, fmt.Errorf("launcher: timed out connecting to readonly CLI bridge: %w (last err: %v)", dialCtx.Err(), lastErr)
		case <-time.After(30 * time.Millisecond):
		}
	}
}

func (o *Orchestrator) teardownCLIBridgeLocked() {
	c := o.bridgeClient
	mp := o.bridgeProc
	sock := o.bridgeSock
	ticket := o.bridgeTicket
	o.bridgeClient = nil
	o.bridgeProc = nil
	o.bridgeSock = ""
	o.bridgeTicket = ""
	if c != nil {
		_ = c.Close()
	}
	if mp != nil {
		mp.stopBounded(2 * time.Second)
	}
	if sock != "" {
		_ = os.Remove(sock)
	}
	if ticket != "" {
		_ = os.Remove(ticket)
	}
}

func (o *Orchestrator) closeCLIBridge() {
	o.bridgeOpMu.Lock()
	defer o.bridgeOpMu.Unlock()
	o.teardownCLIBridgeLocked()
}

func (o *Orchestrator) handleCLIBridge(ctx context.Context, payload []byte) (any, error) {
	var req ipc.CLIBridgeRequest
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			return nil, fmt.Errorf("launcher: decode cli bridge request: %w", err)
		}
	}
	if len(req.ImagePNG) > ipc.MaxCLIBridgeImageBytes {
		return nil, fmt.Errorf("launcher: cli bridge image exceeds %d bytes", ipc.MaxCLIBridgeImageBytes)
	}
	if len(req.ImagePNG) > 0 && !req.PrivacyCertified {
		return nil, errors.New("launcher: cli bridge image attachment requires privacy exclusion certification")
	}

	action := strings.ToLower(strings.TrimSpace(req.Action))
	// Avoid spawning a sidecar just to cancel when none is active.
	if action == "cancel" {
		o.bridgeOpMu.Lock()
		c := o.bridgeClient
		o.bridgeOpMu.Unlock()
		if c == nil {
			return ipc.CLIBridgeResponse{SupportedOnBuild: true, RequestTag: req.RequestTag}, nil
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	client, err := o.ensureCLIBridgeClient(ctx)
	if err != nil {
		return nil, err
	}
	var resp ipc.CLIBridgeResponse
	if action == "turn" {
		tag := strings.TrimSpace(req.RequestTag)
		if tag == "" {
			var b [8]byte
			if _, rErr := rand.Read(b[:]); rErr == nil {
				tag = "cb-" + hex.EncodeToString(b[:])
			} else {
				tag = fmt.Sprintf("cb-%d", time.Now().UnixNano())
			}
			req.RequestTag = tag
		}
		callDone := make(chan struct{})
		watchDone := make(chan struct{})
		var cancelSent sync.Once
		sendCancel := func() {
			cancelSent.Do(func() {
				cancelCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				var cancelResp ipc.CLIBridgeResponse
				_ = client.Call(cancelCtx, ipc.MsgCLIBridge, ipc.CLIBridgeRequest{
					Action:     "cancel",
					RequestTag: tag,
				}, &cancelResp)
			})
		}
		go func() {
			defer close(watchDone)
			select {
			case <-ctx.Done():
				sendCancel()
			case <-callDone:
			}
		}()
		callErr := client.Call(ctx, ipc.MsgCLIBridge, req, &resp)
		close(callDone)
		if callErr != nil && ctx.Err() != nil {
			sendCancel()
		}
		<-watchDone
		if callErr != nil {
			return nil, callErr
		}
		return resp, nil
	}
	if err := client.Call(ctx, ipc.MsgCLIBridge, req, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}
