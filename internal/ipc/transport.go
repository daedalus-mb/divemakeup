package ipc

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

// RequestHandler handles one authenticated, replay-checked IPC request from a verified OS peer.
type RequestHandler func(ctx context.Context, principal VerifiedPrincipal, msgType string, payload []byte) (any, error)

const (
	maxConcurrentIPCConns = 32
	maxInflightPerConn    = 8
)

// ServerConfig configures the local AF_UNIX authenticated IPC server owned by dive-broker.
type ServerConfig struct {
	SocketPath           string
	Authenticator        *Authenticator
	Handler              RequestHandler
	PeerInspector        func(conn net.Conn) (PeerIdentity, error)
	OnDisconnect         func(principal VerifiedPrincipal)
	OnApprovalConnected  func(principal VerifiedPrincipal)
	OnApprovalDisconnect func(principal VerifiedPrincipal)
	OnPostResponse       func(principal VerifiedPrincipal, msgType string, ok bool)
	IODeadline           time.Duration
}

type connWriter struct {
	conn net.Conn
	mu   sync.Mutex
}

func (cw *connWriter) write(msg WireMessage, deadline time.Duration) error {
	cw.mu.Lock()
	defer cw.mu.Unlock()
	if deadline > 0 {
		_ = cw.conn.SetWriteDeadline(time.Now().Add(deadline))
	}
	return writeFrame(cw.conn, msg)
}

// Server serves length-prefixed, HMAC-authenticated, OS-peer-bound local IPC over AF_UNIX.
type Server struct {
	cfg      ServerConfig
	listener net.Listener
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup

	mu                sync.Mutex
	closed            bool
	conns             map[net.Conn]struct{}
	approvalConn      *connWriter
	approvalPrincipal VerifiedPrincipal
	hasApproval       bool
}

// NewServer creates and binds an owner-only AF_UNIX IPC server at cfg.SocketPath.
func NewServer(cfg ServerConfig) (*Server, error) {
	if err := ValidateSocketPath(cfg.SocketPath); err != nil {
		return nil, err
	}
	if cfg.Authenticator == nil {
		return nil, errors.New("ipc: authenticator is required")
	}
	if cfg.Handler == nil {
		return nil, errors.New("ipc: request handler is required")
	}
	if cfg.PeerInspector == nil {
		cfg.PeerInspector = InspectOSPeer
	}
	if cfg.IODeadline <= 0 {
		cfg.IODeadline = defaultIODeadline
	}

	dir := filepath.Clean(filepath.Dir(cfg.SocketPath))
	// Refuse to chmod/apply owner-only DACL to the shared OS TempDir root (Codex P1-05).
	if dir == filepath.Clean(os.TempDir()) {
		return nil, errors.New("ipc: socket must live in a dedicated private subdirectory, never OS TempDir root")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("ipc: mkdir socket dir: %w", err)
	}
	if fi, err := os.Lstat(dir); err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return nil, ErrSymlinkSocketDir
	}
	// Harden parent directory permissions BEFORE net.Listen so socket creation inherits strict
	// owner-only access on Unix and Windows (Pi P2-5, Issue #16).
	if err := hardenSocketDir(dir); err != nil {
		return nil, fmt.Errorf("ipc: harden socket permissions: %w", err)
	}
	if fi, err := os.Lstat(cfg.SocketPath); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return nil, ErrSymlinkSocketDir
		}
		// Never delete an ordinary regular file at the socket path (Codex P1-05); only remove stale sockets.
		if fi.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("ipc: refusing to overwrite non-socket file at %s", cfg.SocketPath)
		}
		if err := os.Remove(cfg.SocketPath); err != nil {
			return nil, fmt.Errorf("ipc: remove stale socket: %w", err)
		}
	}

	ln, err := net.Listen("unix", cfg.SocketPath)
	if err != nil {
		return nil, fmt.Errorf("ipc: listen unix %s: %w", cfg.SocketPath, err)
	}
	if err := hardenSocketPermissions(dir, cfg.SocketPath); err != nil {
		_ = ln.Close()
		_ = os.Remove(cfg.SocketPath)
		return nil, fmt.Errorf("ipc: harden socket permissions: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		cfg:      cfg,
		listener: ln,
		ctx:      ctx,
		cancel:   cancel,
		conns:    make(map[net.Conn]struct{}),
	}
	s.wg.Add(1)
	go s.acceptLoop()
	return s, nil
}

// SocketPath returns the bound local socket path.
func (s *Server) SocketPath() string {
	return s.cfg.SocketPath
}

// ApprovalConnected reports whether the sole isolated RoleApproval subscriber is live.
func (s *Server) ApprovalConnected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hasApproval && s.approvalConn != nil
}

// PushApprovalChallenge signs challenge with the authenticated RoleApproval principal's
// session secret and transmits it exclusively to the isolated approval connection.
func (s *Server) PushApprovalChallenge(challenge ApprovalChallengePayload) error {
	s.mu.Lock()
	cw := s.approvalConn
	has := s.hasApproval
	ap := s.approvalPrincipal
	s.mu.Unlock()

	if !has || cw == nil {
		return ErrApprovalUnavailable
	}
	rawPayload, err := json.Marshal(challenge)
	if err != nil {
		return err
	}
	defer clear(rawPayload)

	env, err := s.cfg.Authenticator.SignForPrincipal(ap.PrincipalID, MsgApprovalChallenge, rawPayload)
	if err != nil {
		return err
	}
	return cw.write(WireMessage{
		Kind:     "push",
		Envelope: env,
	}, s.cfg.IODeadline)
}

// Close shuts down the listener, closes active connections, waits for handlers, and unlinks the socket.
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	conns := make([]net.Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.approvalConn = nil
	s.hasApproval = false
	s.mu.Unlock()

	s.cancel()
	err := s.listener.Close()
	for _, c := range conns {
		_ = c.Close()
	}
	s.wg.Wait()
	_ = os.Remove(s.cfg.SocketPath)
	return err
}

func (s *Server) acceptLoop() {
	defer s.wg.Done()
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			select {
			case <-s.ctx.Done():
				return
			default:
				if ne, ok := err.(net.Error); ok && ne.Temporary() {
					time.Sleep(10 * time.Millisecond)
					continue
				}
				return
			}
		}
		s.mu.Lock()
		wasClosed := s.closed
		if wasClosed || len(s.conns) >= maxConcurrentIPCConns {
			s.mu.Unlock()
			_ = conn.Close()
			if wasClosed {
				return
			}
			continue
		}
		s.conns[conn] = struct{}{}
		s.mu.Unlock()

		s.wg.Add(1)
		go s.serveConn(conn)
	}
}

func (s *Server) writeSignedResponse(cw *connWriter, principalID, reqID, reqNonceHex, msgType string, ok bool, errMsg string, payload []byte) error {
	sig, err := s.cfg.Authenticator.SignResponse(principalID, reqID, reqNonceHex, msgType, ok, errMsg, payload)
	if err != nil {
		sig = ""
	}
	return cw.write(WireMessage{
		Kind:           "response",
		RequestID:      reqID,
		OK:             ok,
		Error:          errMsg,
		ResponseSigHex: sig,
		Payload:        payload,
	}, s.cfg.IODeadline)
}

func randomHex8() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (s *Server) serveConn(conn net.Conn) {
	defer s.wg.Done()
	cw := &connWriter{conn: conn}
	connID := "conn-" + randomHex8()

	var boundPrincipal VerifiedPrincipal
	var hasBound bool
	var isApprovalSub bool

	connCtx, connCancel := context.WithCancel(s.ctx)
	var connWg sync.WaitGroup
	var inFlight atomic.Int32
	inFlightSem := make(chan struct{}, maxInflightPerConn)
	prioritySem := make(chan struct{}, 2)
	statusSem := make(chan struct{}, 2)
	defer func() {
		// Codex P1-6: IMMEDIATELY revoke connection context, approval slot, write lease,
		// pending challenges, and principal credentials BEFORE waiting for in-flight handlers
		// to drain so a separate approval connection cannot race and execute a stale challenge!
		connCancel()
		s.mu.Lock()
		delete(s.conns, conn)
		clearedApproval := false
		if isApprovalSub && s.approvalConn == cw {
			s.approvalConn = nil
			s.hasApproval = false
			s.approvalPrincipal = VerifiedPrincipal{}
			clearedApproval = true
		}
		s.mu.Unlock()

		if clearedApproval && s.cfg.OnApprovalDisconnect != nil {
			s.cfg.OnApprovalDisconnect(boundPrincipal)
		}
		if hasBound && s.cfg.OnDisconnect != nil {
			s.cfg.OnDisconnect(boundPrincipal)
		}
		_ = conn.Close()
		connWg.Wait()
	}()

	// Authoritative OS peer inspection at accept time (never client-declared).
	actualPeer, err := s.cfg.PeerInspector(conn)
	if err != nil {
		return
	}

	for {
		// Enforce strict read deadline on unauthenticated & idle connections to block Slowloris;
		// exempt authenticated RoleApproval subscribers and extend while legitimate handlers are in-flight (Pi P1-2).
		switch {
		case isApprovalSub:
			_ = conn.SetReadDeadline(time.Time{})
		case hasBound && inFlight.Load() > 0:
			_ = conn.SetReadDeadline(time.Now().Add(4 * s.cfg.IODeadline))
		default:
			_ = conn.SetReadDeadline(time.Now().Add(s.cfg.IODeadline))
		}
		msg, err := readFrame(conn)
		if err != nil {
			return
		}
		if msg.Kind != "request" {
			_ = cw.write(WireMessage{
				Kind:      "response",
				RequestID: msg.RequestID,
				OK:        false,
				Error:     "ipc: unexpected wire message kind",
			}, s.cfg.IODeadline)
			return
		}

		if msg.Envelope.RequestID != "" && msg.Envelope.RequestID != msg.RequestID {
			_ = cw.write(WireMessage{
				Kind:      "response",
				RequestID: msg.RequestID,
				OK:        false,
				Error:     ErrInvalidSignature.Error(),
			}, s.cfg.IODeadline)
			return
		}
		vp, vErr := s.cfg.Authenticator.VerifyWithPeerAndConn(msg.Envelope, actualPeer, connID)
		if vErr != nil {
			// When HMAC + OS peer verified cleanly and ONLY role policy rejected the message type,
			// return a mutually authenticated ErrForbiddenRole response (Codex P1-04).
			if errors.Is(vErr, ErrForbiddenRole) {
				_ = s.writeSignedResponse(cw, msg.Envelope.PrincipalID, msg.RequestID, msg.Envelope.NonceHex, msg.Envelope.MessageType, false, vErr.Error(), nil)
			} else {
				_ = cw.write(WireMessage{
					Kind:      "response",
					RequestID: msg.RequestID,
					OK:        false,
					Error:     vErr.Error(),
				}, s.cfg.IODeadline)
			}
			continue
		}

		if !hasBound {
			boundPrincipal = vp
			hasBound = true
		} else if boundPrincipal.PrincipalID != vp.PrincipalID || boundPrincipal.InstanceGen != vp.InstanceGen {
			_ = cw.write(WireMessage{
				Kind:      "response",
				RequestID: msg.RequestID,
				OK:        false,
				Error:     ErrPrincipalSwitched.Error(),
			}, s.cfg.IODeadline)
			return
		}

		if msg.Envelope.MessageType == MsgApprovalSubscribe {
			if vp.Role != domain.RoleApproval {
				_ = s.writeSignedResponse(cw, vp.PrincipalID, msg.RequestID, msg.Envelope.NonceHex, msg.Envelope.MessageType, false, ErrForbiddenRole.Error(), nil)
				continue
			}
			s.mu.Lock()
			if s.hasApproval && s.approvalConn != cw {
				s.mu.Unlock()
				_ = s.writeSignedResponse(cw, vp.PrincipalID, msg.RequestID, msg.Envelope.NonceHex, msg.Envelope.MessageType, false, ErrApprovalAlreadyOpen.Error(), nil)
				continue
			}
			s.approvalConn = cw
			s.approvalPrincipal = vp
			s.hasApproval = true
			isApprovalSub = true
			s.mu.Unlock()

			if s.cfg.OnApprovalConnected != nil {
				s.cfg.OnApprovalConnected(vp)
			}
			if err := s.writeSignedResponse(cw, vp.PrincipalID, msg.RequestID, msg.Envelope.NonceHex, msg.Envelope.MessageType, true, "", nil); err != nil {
				return
			}
			continue
		}

		// Dispatch verified request asynchronously with dedicated priority lanes for cancellation/stop
		// AND a dedicated status lane for MsgBrokerStatus heartbeats (Codex P0-3 & P1-1, Pi P2-5).
		sem := inFlightSem
		switch msg.Envelope.MessageType {
		case MsgCancelAction, MsgEmergencyStop, MsgBrokerShutdown:
			sem = prioritySem
		case MsgBrokerStatus:
			sem = statusSem
		}
		select {
		case sem <- struct{}{}:
		default:
			_ = s.writeSignedResponse(cw, vp.PrincipalID, msg.RequestID, msg.Envelope.NonceHex, msg.Envelope.MessageType, false, "ipc: too many concurrent requests on connection", nil)
			continue
		}

		reqID := msg.RequestID
		reqNonce := msg.Envelope.NonceHex
		msgType := msg.Envelope.MessageType
		reqPayload := bytes.Clone(msg.Envelope.Payload)
		reqPrincipal := vp

		inFlight.Add(1)
		connWg.Add(1)
		go func() {
			defer connWg.Done()
			defer inFlight.Add(-1)
			defer func() { <-sem }()
			respObj, hErr := s.cfg.Handler(connCtx, reqPrincipal, msgType, reqPayload)
			clear(reqPayload)
			if hErr != nil {
				_ = s.writeSignedResponse(cw, reqPrincipal.PrincipalID, reqID, reqNonce, msgType, false, hErr.Error(), nil)
				if s.cfg.OnPostResponse != nil {
					s.cfg.OnPostResponse(reqPrincipal, msgType, false)
				}
				return
			}
			var respBytes []byte
			if respObj != nil {
				var mErr error
				respBytes, mErr = json.Marshal(respObj)
				if mErr != nil {
					_ = s.writeSignedResponse(cw, reqPrincipal.PrincipalID, reqID, reqNonce, msgType, false, "ipc: encode handler response failed", nil)
					if s.cfg.OnPostResponse != nil {
						s.cfg.OnPostResponse(reqPrincipal, msgType, false)
					}
					return
				}
			}
			if wErr := s.writeSignedResponse(cw, reqPrincipal.PrincipalID, reqID, reqNonce, msgType, true, "", respBytes); wErr != nil {
				_ = conn.Close()
				return
			}
			if s.cfg.OnPostResponse != nil {
				s.cfg.OnPostResponse(reqPrincipal, msgType, true)
			}
		}()
	}
}

type pendingCall struct {
	ch       chan WireMessage
	nonceHex string
	msgType  string
}

// Client is an authenticated AF_UNIX IPC client bound to one principal secret.
type Client struct {
	principalID string
	reqPrefix   string
	secret      []byte
	ioDeadline  time.Duration
	conn        net.Conn
	writeMu     sync.Mutex

	reqSeq    atomic.Uint64
	pendingMu sync.Mutex
	pending   map[string]pendingCall
	closed    bool

	pushReplayMu sync.Mutex
	pushNonces   map[string]time.Time
	challenges   chan ApprovalChallengePayload
	doneCh       chan struct{}
	closeOnce    sync.Once
}

// Dial connects to socketPath and prepares a replay-protected HMAC-authenticated IPC client.
// Secret is defensively cloned and zeroed on Close() or remote disconnect.
func Dial(ctx context.Context, socketPath, principalID string, secret []byte) (*Client, error) {
	if err := ValidateSocketPath(socketPath); err != nil {
		return nil, err
	}
	if principalID == "" || len(secret) < 32 {
		return nil, errors.New("ipc: principalID and >=32-byte secret required")
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("ipc: dial unix %s: %w", socketPath, err)
	}
	c := &Client{
		principalID: principalID,
		reqPrefix:   randomHex8(),
		secret:      bytes.Clone(secret),
		ioDeadline:  defaultIODeadline,
		conn:        conn,
		pending:     make(map[string]pendingCall),
		pushNonces:  make(map[string]time.Time),
		challenges:  make(chan ApprovalChallengePayload, 16),
		doneCh:      make(chan struct{}),
	}
	go c.readLoop()
	return c, nil
}

// Challenges returns the authenticated stream of broker-signed approval prompts (RoleApproval only).
func (c *Client) Challenges() <-chan ApprovalChallengePayload {
	return c.challenges
}

// Done closes when the underlying IPC connection terminates.
func (c *Client) Done() <-chan struct{} {
	return c.doneCh
}

// Call signs payload with this principal's session secret, sends a request, and decodes the response into out.
func (c *Client) Call(ctx context.Context, msgType string, reqObj any, out any) error {
	// Codex P2-4: reject already-cancelled context BEFORE signing or transmitting any frame.
	if err := ctx.Err(); err != nil {
		return err
	}
	var rawPayload []byte
	if reqObj != nil {
		var err error
		rawPayload, err = json.Marshal(reqObj)
		if err != nil {
			return err
		}
		defer clear(rawPayload)
	}

	c.pendingMu.Lock()
	if c.closed {
		c.pendingMu.Unlock()
		return errors.New("ipc: client closed")
	}
	secretCopy := bytes.Clone(c.secret)
	reqID := fmt.Sprintf("r-%s-%d", c.reqPrefix, c.reqSeq.Add(1))
	c.pendingMu.Unlock()
	defer clear(secretCopy)

	env, err := SignRequest(c.principalID, reqID, secretCopy, msgType, rawPayload, time.Now())
	if err != nil {
		return err
	}

	ch := make(chan WireMessage, 1)
	c.pendingMu.Lock()
	if c.closed {
		c.pendingMu.Unlock()
		return errors.New("ipc: client closed")
	}
	c.pending[reqID] = pendingCall{ch: ch, nonceHex: env.NonceHex, msgType: msgType}
	c.pendingMu.Unlock()

	c.writeMu.Lock()
	if err := ctx.Err(); err != nil {
		c.writeMu.Unlock()
		c.removePending(reqID)
		return err
	}
	writeDeadline := time.Time{}
	if c.ioDeadline > 0 {
		writeDeadline = time.Now().Add(c.ioDeadline)
	}
	if ctxDL, ok := ctx.Deadline(); ok && (writeDeadline.IsZero() || ctxDL.Before(writeDeadline)) {
		writeDeadline = ctxDL
	}
	if !writeDeadline.IsZero() {
		_ = c.conn.SetWriteDeadline(writeDeadline)
	}
	wErr := writeFrame(c.conn, WireMessage{
		Kind:      "request",
		RequestID: reqID,
		Envelope:  env,
	})
	c.writeMu.Unlock()
	if wErr != nil {
		c.removePending(reqID)
		return wErr
	}

	select {
	case <-ctx.Done():
		// Only send broker cancellation if the original proposal response was NOT already delivered (Pi P2-4).
		removed := c.removePendingIfPresent(reqID)
		if msgType == MsgActionProposal && removed {
			if !c.sendBestEffortCancel(reqObj) {
				return fmt.Errorf("%w: %w", ErrCancelUnconfirmed, ctx.Err())
			}
		}
		return ctx.Err()
	case <-c.doneCh:
		return io.EOF
	case resp, ok := <-ch:
		if !ok {
			return io.EOF
		}
		if !resp.OK {
			if resp.Error == "" {
				return errors.New("ipc: broker rejected request")
			}
			return errors.New(resp.Error)
		}
		if out != nil && len(resp.Payload) > 0 {
			if err := decodeStrictJSON(resp.Payload, out); err != nil {
				return fmt.Errorf("ipc: decode response: %w", err)
			}
		}
		return nil
	}
}

// StartHeartbeat periodically sends authenticated MsgBrokerStatus probes so long-lived
// proposer connections stay alive across idle read deadlines (Codex P1-1).
func (c *Client) StartHeartbeat(ctx context.Context, interval time.Duration) {
	if interval <= 0 || interval > 10*time.Second {
		interval = 5 * time.Second
	}
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-c.doneCh:
				return
			case <-t.C:
				hbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
				_ = c.Call(hbCtx, MsgBrokerStatus, nil, nil)
				cancel()
			}
		}
	}()
}

// sendBestEffortCancel sends a principal-bound MsgCancelAction and returns true ONLY when
// SafetyBroker explicitly confirms cancellation (Codex P0-3, Codex P2-4, Pi P2-4).
func (c *Client) sendBestEffortCancel(reqObj any) bool {
	var actionID string
	switch v := reqObj.(type) {
	case ProposalRequest:
		actionID = v.Proposal.ActionID
	case *ProposalRequest:
		if v != nil {
			actionID = v.Proposal.ActionID
		}
	}
	if actionID == "" {
		return false
	}
	c.pendingMu.Lock()
	if c.closed {
		c.pendingMu.Unlock()
		return false
	}
	secretCopy := bytes.Clone(c.secret)
	reqID := fmt.Sprintf("c-%s-%d", c.reqPrefix, c.reqSeq.Add(1))
	c.pendingMu.Unlock()
	defer clear(secretCopy)

	raw, err := json.Marshal(CancelActionRequest{ActionID: actionID})
	if err != nil {
		return false
	}
	env, err := SignRequest(c.principalID, reqID, secretCopy, MsgCancelAction, raw, time.Now())
	if err != nil {
		return false
	}
	ch := make(chan WireMessage, 1)
	c.pendingMu.Lock()
	if c.closed {
		c.pendingMu.Unlock()
		return false
	}
	c.pending[reqID] = pendingCall{ch: ch, nonceHex: env.NonceHex, msgType: MsgCancelAction}
	c.pendingMu.Unlock()
	c.writeMu.Lock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(1 * time.Second))
	wErr := writeFrame(c.conn, WireMessage{
		Kind:      "request",
		RequestID: reqID,
		Envelope:  env,
	})
	c.writeMu.Unlock()
	if wErr != nil {
		c.removePending(reqID)
		return false
	}
	timer := time.NewTimer(1 * time.Second)
	defer timer.Stop()
	select {
	case resp, ok := <-ch:
		if !ok || !resp.OK || len(resp.Payload) == 0 {
			return false
		}
		var out CancelActionResponse
		if err := decodeStrictJSON(resp.Payload, &out); err != nil {
			return false
		}
		return out.Confirmed
	case <-c.doneCh:
		return false
	case <-timer.C:
		c.removePending(reqID)
		return false
	}
}

// SubscribeApproval registers this RoleApproval client as the sole authenticated challenge receiver.
func (c *Client) SubscribeApproval(ctx context.Context) error {
	return c.Call(ctx, MsgApprovalSubscribe, nil, nil)
}

// Close closes the IPC connection and zeroes the in-memory session secret.
func (c *Client) Close() error {
	err := c.closeTransportOnly()
	<-c.doneCh
	return err
}

func (c *Client) closeTransportOnly() error {
	var err error
	c.closeOnce.Do(func() {
		c.pendingMu.Lock()
		c.closed = true
		clear(c.secret)
		for id, pc := range c.pending {
			close(pc.ch)
			delete(c.pending, id)
		}
		c.pendingMu.Unlock()
		err = c.conn.Close()
	})
	return err
}

func (c *Client) removePending(id string) {
	c.pendingMu.Lock()
	delete(c.pending, id)
	c.pendingMu.Unlock()
}

func (c *Client) removePendingIfPresent(id string) bool {
	c.pendingMu.Lock()
	_, ok := c.pending[id]
	if ok {
		delete(c.pending, id)
	}
	c.pendingMu.Unlock()
	return ok
}

func (c *Client) readLoop() {
	defer func() {
		// Codex P2-03: always wipe session secret and close underlying socket on remote disconnect too.
		_ = c.closeTransportOnly()
		close(c.challenges)
		close(c.doneCh)
	}()

	for {
		msg, err := readFrame(c.conn)
		if err != nil {
			return
		}
		switch msg.Kind {
		case "response":
			c.pendingMu.Lock()
			if c.closed {
				c.pendingMu.Unlock()
				return
			}
			secretCopy := bytes.Clone(c.secret)
			pc, ok := c.pending[msg.RequestID]
			if ok {
				delete(c.pending, msg.RequestID)
			}
			c.pendingMu.Unlock()
			// Mutual server authentication bound to (principalID, requestID, reqNonce, msgType, ok, error, payload) (Codex P1-04).
			vErr := VerifyResponseMAC(secretCopy, c.principalID, msg.RequestID, pc.nonceHex, pc.msgType, msg.OK, msg.Error, msg.Payload, msg.ResponseSigHex)
			clear(secretCopy)
			if vErr != nil {
				if msg.OK || msg.ResponseSigHex != "" {
					msg.OK = false
					msg.Payload = nil
					msg.Error = "ipc: server response authentication failed"
				} else {
					// Never trust unauthenticated peer-supplied error text into client logs/UI (Codex P1-04).
					msg.Error = "ipc: unauthenticated server rejection"
				}
			}
			if ok {
				pc.ch <- msg
			}
		case "push":
			if msg.Envelope.MessageType != MsgApprovalChallenge {
				continue
			}
			c.pendingMu.Lock()
			if c.closed {
				c.pendingMu.Unlock()
				return
			}
			secretCopy := bytes.Clone(c.secret)
			c.pendingMu.Unlock()

			vErr := VerifyEnvelopeWithSecret(secretCopy, msg.Envelope, time.Now(), defaultMaxSkew)
			clear(secretCopy)
			if vErr != nil || msg.Envelope.PrincipalID != c.principalID {
				continue
			}
			if !c.recordPushNonce(msg.Envelope.NonceHex) {
				continue
			}
			var prompt ApprovalChallengePayload
			if err := decodeStrictJSON(msg.Envelope.Payload, &prompt); err != nil {
				continue
			}
			select {
			case c.challenges <- prompt:
			default:
			}
		}
	}
}

func (c *Client) recordPushNonce(nonce string) bool {
	c.pushReplayMu.Lock()
	defer c.pushReplayMu.Unlock()
	now := time.Now()
	cutoff := now.Add(-2 * defaultMaxSkew)
	for k, seen := range c.pushNonces {
		if seen.Before(cutoff) {
			delete(c.pushNonces, k)
		}
	}
	if _, dup := c.pushNonces[nonce]; dup {
		return false
	}
	if len(c.pushNonces) >= defaultMaxNoncesPerPrincipal {
		return false
	}
	c.pushNonces[nonce] = now
	return true
}
