package qwen

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/media"
)

const (
	defaultDialTimeout          = 15 * time.Second
	defaultHandshakeTimeout     = 10 * time.Second
	defaultWriteTimeout         = 10 * time.Second
	defaultCommitTimeout        = 10 * time.Second
	defaultEmitTimeout          = 5 * time.Second
	defaultOverlayAckTimeout    = 500 * time.Millisecond
	defaultMaxToolContinuations = 4
	maxRetiredResponses         = 64
	maxRespBillingEntries       = 64
	maxAudioItemBindings        = 64
	eventChannelSize            = 128
	ctrlQueueSize               = 32
	mediaQueueSize              = 64
)

var (
	// ErrProviderClosed reports an operation attempted on a closed or terminated single-use provider.
	ErrProviderClosed = errors.New("qwen: provider is closed")

	// ErrNotConnected reports a SubmitTurn before Connect() completed handshake.
	ErrNotConnected = errors.New("qwen: provider is not connected")

	// ErrAlreadyUsed reports a second Connect() attempt on a single-use Qwen provider (Codex P1-05).
	ErrAlreadyUsed = errors.New("qwen: provider is single-use; create a fresh instance to reconnect")

	// ErrEpochRevoked reports a SubmitTurn targeting an epoch already revoked by CancelTurn.
	ErrEpochRevoked = errors.New("qwen: turn epoch already revoked")

	// ErrTurnAlreadyActive reports a SubmitTurn while an earlier turn is still active.
	ErrTurnAlreadyActive = errors.New("qwen: another turn is already active")

	// ErrMissingSecretReader reports a Qwen provider constructed without a config.SecretReader.
	ErrMissingSecretReader = errors.New("qwen: SecretReader is required")

	// ErrCommitTimeout reports a manual-mode turn that did not receive input_audio_buffer.committed in time.
	ErrCommitTimeout = errors.New("qwen: timed out waiting for input_audio_buffer.committed")
)

// Compile-time assertion verifying Provider implements realtime.Provider.
var _ realtime.Provider = (*Provider)(nil)

// Options configures a single-use Qwen3.8-Omni-Flash-Realtime provider instance.
// Custom endpoints and custom HTTP transports are intentionally absent in production so
// redirects and unapproved hosts can never bypass the verified allowlist (Codex P0-01, P0-02).
type Options struct {
	Secrets              config.SecretReader
	Budget               *control.SessionBudget
	Voice                string
	Instructions         string
	LanguageDirective    string
	ReadLimitBytes       int64
	DialTimeout          time.Duration
	HandshakeTimeout     time.Duration
	WriteTimeout         time.Duration
	CommitTimeout        time.Duration
	EmitTimeout          time.Duration
	OverlayAckTimeout    time.Duration
	MaxToolContinuations int
}

type frameKind uint8

const (
	frameControl frameKind = iota
	frameTurnData
	frameAudioAppend
	frameAudioCommit
	frameAudioClear
	frameResponseCreate
	frameResponseCancel
)

type outboundFrame struct {
	connGen     uint64
	turnSeq     uint64
	epoch       uint64
	kind        frameKind
	forceCancel bool
	payload     []byte
}

type handshakePhase uint8

const (
	hsAwaitingCreated handshakePhase = iota
	hsAwaitingUpdated
	hsDone
)

type handshakeWaiter struct {
	mu              sync.Mutex
	phase           handshakePhase
	serverSessionID string
	toolsDropped    bool
	createdCh       chan struct{}
	updatedCh       chan struct{}
	errCh           chan error
}

func newHandshakeWaiter() *handshakeWaiter {
	return &handshakeWaiter{
		phase:     hsAwaitingCreated,
		createdCh: make(chan struct{}),
		updatedCh: make(chan struct{}),
		errCh:     make(chan error, 1),
	}
}

func (h *handshakeWaiter) onSessionCreated(sess *serverSessionObj) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.phase != hsAwaitingCreated {
		return
	}
	if sess != nil && sess.ID != "" {
		if id, ok := validBoundedServerID(sess.ID); ok {
			h.serverSessionID = id
		}
	}
	h.phase = hsAwaitingUpdated
	close(h.createdCh)
}

func (h *handshakeWaiter) onSessionUpdated(sess *serverSessionObj) {
	h.mu.Lock()
	defer h.mu.Unlock()
	// Ignore or fail unsolicited session.updated before session.created (Codex P2-02).
	if h.phase != hsAwaitingUpdated {
		h.failLocked(errors.New("qwen: unsolicited session.updated received before session.created"))
		return
	}
	if sess != nil {
		if sess.ID != "" && h.serverSessionID != "" && sess.ID != h.serverSessionID {
			h.failLocked(errors.New("qwen: session.updated session_id mismatch"))
			return
		}
		// Reject non-null turn_detection if server contradicted Manual mode (Codex P2-02).
		td := bytes.TrimSpace(sess.TurnDetection)
		if len(td) > 0 && !bytes.Equal(td, []byte("null")) {
			h.failLocked(errors.New("qwen: server rejected manual turn_detection: null"))
			return
		}
		// Inspect echoed tools array (when present and non-null) so silently dropped
		// annotate_screen declarations are immediately observable without failing servers that omit tools.
		rawTools := bytes.TrimSpace(sess.Tools)
		if len(rawTools) > 0 && !bytes.Equal(rawTools, []byte("null")) {
			if !sessionToolsContainsAnnotate(rawTools) {
				h.toolsDropped = true
			}
		}
	}
	h.phase = hsDone
	close(h.updatedCh)
}

func (h *handshakeWaiter) didDropTools() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.toolsDropped
}

func sessionToolsContainsAnnotate(raw []byte) bool {
	var entries []struct {
		Name     string `json:"name"`
		Function *struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if err := json.Unmarshal(raw, &entries); err != nil {
		return false
	}
	for _, e := range entries {
		if e.Name == AnnotateScreenToolName {
			return true
		}
		if e.Function != nil && e.Function.Name == AnnotateScreenToolName {
			return true
		}
	}
	return false
}

func (h *handshakeWaiter) fail(err error) {
	h.mu.Lock()
	h.failLocked(err)
	h.mu.Unlock()
}

func (h *handshakeWaiter) failLocked(err error) {
	select {
	case h.errCh <- err:
	default:
	}
}

type turnPhase uint8

const (
	phaseUploading turnPhase = iota
	phaseAwaitingCommit
	phaseAwaitingResponse
	phaseGenerating
	phaseCancelling
	phaseTerminal
)

type bufferedToolOutput struct {
	connGen uint64
	turnSeq uint64
	respID  string
	epoch   uint64
	callID  string
	ackCh   <-chan realtime.AnnotationApplyResult
	payload []byte
}

// qwenPendingCall buffers streaming function_call metadata and argument deltas bounded by
// MaxToolCallsPerResponse and MaxToolArgumentsBytes so truncated or missing .done events can
// be reconciled cleanly on output_item.done or response.done (v0.5.3 / Codex P1-8).
type qwenPendingCall struct {
	callID   string
	name     string
	buf      strings.Builder
	overflow bool
}

type qwenTurnState struct {
	seq                 uint64
	sessionID           string
	turnID              string
	epoch               uint64
	phase               turnPhase
	obsID               string
	displayRev          uint64
	targetRev           uint64
	defaultTileID       string
	frameScaleX         float64
	frameScaleY         float64
	commitSentOnWire    bool
	committedItemID     string
	committedOnce       sync.Once
	committedCh         chan struct{}
	commitErrCh         chan error
	activeResponseID    string
	responseHadTools    bool
	audioWasStreamed    bool
	callsInResponse     int
	callsInTurn         int
	toolContinuations   int
	contReservation     *control.Reservation
	seenCalls           map[string]struct{}
	argBuffers          map[string]*qwenPendingCall
	argBufferOrder      []string
	deferredRejects     map[string]string
	deferredRejectOrder []string
	pendingToolOutputs  []bufferedToolOutput
	ctx                 context.Context
	cancel              context.CancelFunc
}

func (t *qwenTurnState) clearResponseToolBuffersLocked() {
	t.argBuffers = nil
	t.argBufferOrder = nil
	t.deferredRejects = nil
	t.deferredRejectOrder = nil
}

func (t *qwenTurnState) markCommitted() {
	t.committedOnce.Do(func() { close(t.committedCh) })
}

func (t *qwenTurnState) failCommit(err error) {
	select {
	case t.commitErrCh <- err:
	default:
	}
}

type earlyCancelEntry struct {
	turnSeq uint64
	epoch   uint64
}

type respBillingInfo struct {
	sessionID string
	epoch     uint64
	turnID    string
	contRes   *control.Reservation
}

type qwenAudioItemMeta struct {
	sessionID string
	epoch     uint64
	turnID    string
	seq       uint64
	revoked   bool
}

// Provider implements realtime.Provider for Alibaba Cloud Qwen3.8-Omni-Flash-Realtime using
// a single-use connection lifecycle, strict single-writer + bounded-reader WebSocket architecture,
// explicit turn/response phase fencing, redirect rejection, and budget-admitted tool continuations.
type Provider struct {
	opts Options

	// Strictly unexported package-local test hooks (production callers NEVER bypass verified endpoints/TLS).
	testDialURL    string
	testHTTPClient *http.Client
	testWriteGate  func(kind frameKind)

	mu                        sync.Mutex
	used                      bool
	connected                 bool
	closed                    bool
	connGen                   uint64
	policy                    config.SessionPolicy
	budget                    *control.SessionBudget
	maxRevokedEpoch           uint64
	latestKnownEpoch          uint64
	nextTurnSeq               uint64
	invalidatedTurnSeq        uint64
	wireAudioDirtyTurnSeq     uint64             // Owned by runWriter/mu: exact turnSeq whose audio reached the wire.
	lastResponseCreateTurnSeq uint64             // Owned by runWriter/mu: exact turnSeq whose response.create reached the wire.
	pendingEarlyCancels       []earlyCancelEntry // FIFO queue of cancelled turns whose response.create hit the wire before response.created arrived.
	conn                      *websocket.Conn
	connCtx                   context.Context
	connCancel                context.CancelFunc
	handshake                 *handshakeWaiter
	activeTurn                *qwenTurnState

	retiredRespSet    map[string]struct{}
	retiredRespOrder  []string
	respBillingMap    map[string]respBillingInfo
	respBillingOrder  []string
	audioItemBindings map[string]qwenAudioItemMeta
	audioItemOrder    []string

	eventSeq  atomic.Uint64
	events    chan realtime.Event
	ctrlOut   chan outboundFrame
	mediaOut  chan outboundFrame
	closeCh   chan struct{}
	closeOnce sync.Once
	wg        sync.WaitGroup
}

// NewProvider validates required options and constructs a single-use Qwen provider.
func NewProvider(opts Options) (*Provider, error) {
	if opts.Secrets == nil {
		return nil, ErrMissingSecretReader
	}
	if opts.ReadLimitBytes <= 0 {
		opts.ReadLimitBytes = DefaultReadLimitBytes
	}
	if opts.DialTimeout <= 0 {
		opts.DialTimeout = defaultDialTimeout
	}
	if opts.HandshakeTimeout <= 0 {
		opts.HandshakeTimeout = defaultHandshakeTimeout
	}
	if opts.WriteTimeout <= 0 {
		opts.WriteTimeout = defaultWriteTimeout
	}
	if opts.CommitTimeout <= 0 {
		opts.CommitTimeout = defaultCommitTimeout
	}
	if opts.EmitTimeout <= 0 {
		opts.EmitTimeout = defaultEmitTimeout
	}
	if opts.OverlayAckTimeout <= 0 {
		opts.OverlayAckTimeout = defaultOverlayAckTimeout
	}
	if opts.MaxToolContinuations <= 0 {
		opts.MaxToolContinuations = defaultMaxToolContinuations
	}
	return &Provider{
		opts:              opts,
		budget:            opts.Budget,
		retiredRespSet:    make(map[string]struct{}, maxRetiredResponses),
		retiredRespOrder:  make([]string, 0, maxRetiredResponses),
		respBillingMap:    make(map[string]respBillingInfo, maxRespBillingEntries),
		respBillingOrder:  make([]string, 0, maxRespBillingEntries),
		audioItemBindings: make(map[string]qwenAudioItemMeta, maxAudioItemBindings),
		audioItemOrder:    make([]string, 0, maxAudioItemBindings),
		events:            make(chan realtime.Event, eventChannelSize),
		ctrlOut:           make(chan outboundFrame, ctrlQueueSize),
		mediaOut:          make(chan outboundFrame, mediaQueueSize),
		closeCh:           make(chan struct{}),
	}, nil
}

// SetBudget binds the session's authoritative SessionBudget so tool continuations are admitted
// and settled against the exact same hard spending ceiling (Codex P0-05).
func (p *Provider) SetBudget(b *control.SessionBudget) {
	p.mu.Lock()
	p.budget = b
	p.mu.Unlock()
}

func (p *Provider) Name() string {
	return string(config.ProviderQwen)
}

func (p *Provider) Capabilities() realtime.ProviderCapabilities {
	return realtime.ProviderCapabilities{
		SupportsOnDemandTurnImage:     true,
		SupportsContinuousVideo:       false,
		SupportsAudioInput:            true,
		SupportsAudioOutput:           true,
		SupportsStructuredAnnotations: true,
		SupportsSessionResumption:     false,
		SupportsResponseCancel:        true,
		SupportsAudioTruncate:         false, // conversation.item.truncate unverified on Qwen (Codex P0-11 B).
		SupportsTextTurn:              true,
		UserTranscriptCap:             realtime.UserTranscriptBatchFinal,
		MaxImageBase64Bytes:           MaxImageBase64Bytes,
		TargetMicSampleRate:           InputSampleRateHz,
		OutputSampleRate:              OutputSampleRateHz,
	}
}

func (p *Provider) nextEventID(prefix string) string {
	return fmt.Sprintf("dive-%s-%d", prefix, p.eventSeq.Add(1))
}

func (p *Provider) buildDialHTTPClient() *http.Client {
	rejectRedirect := func(_ *http.Request, _ []*http.Request) error {
		return ErrRedirectDisallowed
	}
	if p.testHTTPClient != nil {
		cp := *p.testHTTPClient
		cp.CheckRedirect = rejectRedirect
		return &cp
	}
	baseTransport := http.DefaultTransport.(*http.Transport).Clone()
	baseTransport.TLSClientConfig = &tls.Config{
		MinVersion: tls.VersionTLS12,
	}
	return &http.Client{
		Transport:     baseTransport,
		CheckRedirect: rejectRedirect,
	}
}

// Connect dials the official verified Qwen3.8 workspace-bound endpoint with unconditional HTTP
// redirect rejection, completes strict session.created -> session.update -> session.updated
// handshake, and emits EventSessionReady. Single-use: failed or disconnected instances cannot
// be reused (Codex P0-01, P0-02, P1-05).
func (p *Provider) Connect(ctx context.Context, policy config.SessionPolicy) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	officialURL, err := buildOfficialDialURL(policy)
	if err != nil {
		return err
	}

	keyBytes, err := p.opts.Secrets.Get(policy.SecretKey())
	if err != nil {
		return errors.New("qwen: failed to load API key from secret store")
	}
	headers, err := buildAuthHeaders(keyBytes, policy.WorkspaceID())
	// Erase mutable secret slice IMMEDIATELY after constructing handshake headers (Codex P2-01).
	config.ZeroBytes(keyBytes)
	if err != nil {
		return err
	}
	defer headers.Del("Authorization")

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return ErrProviderClosed
	}
	if p.used {
		p.mu.Unlock()
		return ErrAlreadyUsed
	}
	p.used = true
	p.connGen++
	gen := p.connGen
	p.policy = policy
	p.latestKnownEpoch = policy.Epoch()
	p.wg.Add(1)
	p.mu.Unlock()
	defer p.wg.Done()

	abortConnect := func() {
		p.mu.Lock()
		p.connected = false
		p.handshake = nil
		conn := p.conn
		cancel := p.connCancel
		p.conn = nil
		p.connCancel = nil
		p.connCtx = nil
		p.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		if conn != nil {
			_ = conn.CloseNow()
		}
	}

	targetURL := officialURL
	if p.testDialURL != "" {
		targetURL = p.testDialURL
	}

	dialCtx, dialCancel := context.WithTimeout(ctx, p.opts.DialTimeout)
	doneClose := make(chan struct{})
	go func() {
		select {
		case <-p.closeCh:
			dialCancel()
		case <-doneClose:
		}
	}()
	conn, resp, err := websocket.Dial(dialCtx, targetURL, &websocket.DialOptions{
		HTTPClient: p.buildDialHTTPClient(),
		HTTPHeader: headers,
	})
	close(doneClose)
	dialCancel()

	var statusCode int
	if resp != nil {
		statusCode = resp.StatusCode
		if resp.Body != nil {
			_ = resp.Body.Close()
		}
	}
	if err != nil {
		abortConnect()
		if errors.Is(err, ErrRedirectDisallowed) {
			return ErrRedirectDisallowed
		}
		if ctx.Err() != nil {
			return fmt.Errorf("qwen: websocket dial canceled: %w", ctx.Err())
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("qwen: websocket dial timed out: %w", context.DeadlineExceeded)
		}
		// Never forward raw peer headers/body from websocket.Dial errors (Codex P1-12).
		if statusCode > 0 {
			return fmt.Errorf("qwen: websocket handshake failed (http_status=%d)", statusCode)
		}
		return errors.New("qwen: websocket dial failed")
	}
	conn.SetReadLimit(p.opts.ReadLimitBytes)

	connCtx, connCancel := context.WithCancel(context.Background())
	hw := newHandshakeWaiter()

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		connCancel()
		_ = conn.CloseNow()
		return ErrProviderClosed
	}
	p.conn = conn
	p.connCtx = connCtx
	p.connCancel = connCancel
	p.handshake = hw
	p.wg.Add(2)
	p.mu.Unlock()

	go p.runWriter(gen, connCtx, conn)
	go p.runReader(gen, connCtx, conn)

	hsCtx, hsCancel := context.WithTimeout(ctx, p.opts.HandshakeTimeout)
	defer hsCancel()

	// Step 1: Wait for server session.created.
	select {
	case <-hw.createdCh:
	case hErr := <-hw.errCh:
		abortConnect()
		return hErr
	case <-hsCtx.Done():
		abortConnect()
		return fmt.Errorf("qwen: wait session.created: %w", hsCtx.Err())
	case <-connCtx.Done():
		abortConnect()
		return errors.New("qwen: connection closed before session.created")
	case <-p.closeCh:
		abortConnect()
		return ErrProviderClosed
	}

	// Step 2: Send session.update (Manual turn_detection: null, pcm format, Tina voice, read-only annotate_screen).
	updPayload, err := buildSessionUpdatePayload(p.nextEventID("su"), p.opts.Voice, effectiveBaseInstructionsWithLang(p.opts.Instructions, p.opts.LanguageDirective))
	if err != nil {
		abortConnect()
		return err
	}
	if err := p.enqueueControl(hsCtx, outboundFrame{connGen: gen, kind: frameControl, payload: updPayload}); err != nil {
		abortConnect()
		return err
	}

	// Step 3: Wait for validated session.updated.
	select {
	case <-hw.updatedCh:
	case hErr := <-hw.errCh:
		abortConnect()
		return hErr
	case <-hsCtx.Done():
		abortConnect()
		return fmt.Errorf("qwen: wait session.updated: %w", hsCtx.Err())
	case <-connCtx.Done():
		abortConnect()
		return errors.New("qwen: connection closed before session.updated")
	case <-p.closeCh:
		abortConnect()
		return ErrProviderClosed
	}

	p.mu.Lock()
	if p.closed {
		p.handshake = nil
		p.mu.Unlock()
		connCancel()
		_ = conn.CloseNow()
		return ErrProviderClosed
	}
	if connCtx.Err() != nil {
		p.handshake = nil
		p.mu.Unlock()
		_ = conn.CloseNow()
		return errors.New("qwen: connection closed immediately after session.updated")
	}
	p.connected = true
	p.handshake = nil
	p.mu.Unlock()

	if !p.emitCritical(hsCtx, realtime.Event{
		Kind:       realtime.EventSessionReady,
		SessionID:  policy.SessionID(),
		Epoch:      policy.Epoch(),
		ObservedAt: time.Now(),
	}) {
		abortConnect()
		return ErrProviderClosed
	}
	if hw.didDropTools() {
		p.emitWarning("session_tools_missing_annotate", "session.updated did not include annotate_screen tool")
	}
	return nil
}

// SubmitTurn executes Qwen's Manual-mode turn protocol with per-turn invalidation fencing and
// strict commit/response state transitions (Codex P0-04, P1-01, P1-02, P1-03).
func (p *Provider) SubmitTurn(ctx context.Context, in realtime.TurnInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(in.TurnID) == "" || in.Epoch == 0 {
		return errors.New("qwen: turn requires non-empty turn_id and epoch > 0")
	}
	trimmedText := strings.TrimSpace(in.Text)
	hasAudio := hasNonEmptyAudio(in.AudioPCM16)
	hasObs := in.Observation != nil
	if trimmedText == "" && !hasAudio {
		return errors.New("qwen: turn requires text or audio input")
	}

	var imgPayload []byte
	var obsID string
	var dispRev, targetRev uint64
	var defaultTileID string
	var obsW, obsH int
	var frameScaleX, frameScaleY float64
	if hasObs {
		obs := in.Observation
		if len(obs.EncodedJPEG) == 0 {
			return errors.New("qwen: observation JPEG is empty")
		}
		origW := int(obs.Layout.EncodedSize.Width)
		origH := int(obs.Layout.EncodedSize.Height)
		obsW, obsH = origW, origH
		jpegBytes := obs.EncodedJPEG
		if base64.StdEncoding.EncodedLen(len(jpegBytes)) > MaxImageBase64Bytes {
			fitted, sentW, sentH, fitErr := media.FitJPEGToBase64LimitWithSize(jpegBytes, MaxImageBase64Bytes)
			if fitErr != nil {
				return fmt.Errorf("qwen: observation JPEG base64 exceeds %d bytes: %w", MaxImageBase64Bytes, fitErr)
			}
			jpegBytes = fitted
			if sentW > 0 && sentH > 0 {
				obsW, obsH = sentW, sentH
				if origW > 0 && origH > 0 && (sentW != origW || sentH != origH) {
					frameScaleX = float64(origW) / float64(sentW)
					frameScaleY = float64(origH) / float64(sentH)
				}
			}
		}
		var err error
		imgPayload, err = buildImageAppendPayload(p.nextEventID("img"), jpegBytes)
		if err != nil {
			return err
		}
		obsID = obs.ObservationID
		dispRev = obs.DisplayRevision
		targetRev = obs.TargetRevision
		if len(obs.Layout.Tiles) == 1 {
			defaultTileID = obs.Layout.Tiles[0].DisplayID
		}
	}

	var supersededCancel context.CancelFunc
	var supersededContRes *control.Reservation
	var supersededBudget *control.SessionBudget
	var supersededTearDownConn *websocket.Conn
	var supersededTearDownCancel context.CancelFunc

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return ErrProviderClosed
	}
	if !p.connected || p.conn == nil || p.connCtx == nil {
		p.mu.Unlock()
		return ErrNotConnected
	}
	if in.SessionID != p.policy.SessionID() {
		p.mu.Unlock()
		return ErrInvalidPolicy
	}
	if in.Epoch <= p.maxRevokedEpoch {
		p.mu.Unlock()
		return ErrEpochRevoked
	}
	if p.activeTurn != nil {
		// Reject concurrent turns on the same or older epoch.
		if p.activeTurn.epoch >= in.Epoch {
			p.mu.Unlock()
			return ErrTurnAlreadyActive
		}
		// Fast barge-in: TutorEngine synchronously advanced epoch (e.g., InterruptReply) before
		// StopCoordinator's async CancelProvider goroutine acquired p.mu. Atomically supersede
		// the stale turn and enqueue its cleanup BEFORE registering or enqueueing the new turn.
		if in.Epoch-1 > p.maxRevokedEpoch {
			p.maxRevokedEpoch = in.Epoch - 1
		}
		var tearDown bool
		supersededCancel, supersededContRes, tearDown = p.retireActiveTurnLocked(p.activeTurn, in.Epoch-1)
		supersededBudget = p.budget
		if tearDown {
			supersededTearDownConn = p.conn
			supersededTearDownCancel = p.connCancel
			p.mu.Unlock()
			if supersededContRes != nil && supersededBudget != nil {
				supersededBudget.ReleaseReservation(*supersededContRes)
			}
			if supersededCancel != nil {
				supersededCancel()
			}
			if supersededTearDownCancel != nil {
				supersededTearDownCancel()
			}
			if supersededTearDownConn != nil {
				_ = supersededTearDownConn.CloseNow()
			}
			return ErrNotConnected
		}
	}
	if in.Epoch > p.latestKnownEpoch {
		p.latestKnownEpoch = in.Epoch
	}

	gen := p.connGen
	p.nextTurnSeq++
	tSeq := p.nextTurnSeq
	turnCtx, turnCancel := context.WithCancel(p.connCtx)
	turn := &qwenTurnState{
		seq:           tSeq,
		sessionID:     in.SessionID,
		turnID:        in.TurnID,
		epoch:         in.Epoch,
		phase:         phaseUploading,
		obsID:         obsID,
		displayRev:    dispRev,
		targetRev:     targetRev,
		defaultTileID: defaultTileID,
		frameScaleX:   frameScaleX,
		frameScaleY:   frameScaleY,
		committedCh:   make(chan struct{}),
		commitErrCh:   make(chan error, 1),
		seenCalls:     make(map[string]struct{}),
		ctx:           turnCtx,
		cancel:        turnCancel,
	}
	p.activeTurn = turn
	p.mu.Unlock()

	if supersededContRes != nil && supersededBudget != nil {
		supersededBudget.ReleaseReservation(*supersededContRes)
	}
	if supersededCancel != nil {
		supersededCancel()
	}

	stopCallerCancel := context.AfterFunc(ctx, turnCancel)
	defer stopCallerCancel()

	// abortTurn synchronously invalidates turn.seq so runWriter drops ALL still-queued frames for
	// this turn BEFORE they ever hit the wire (Codex P0-04). If commit already reached the wire
	// with ambiguous remote state, tear down the connection cleanly (Codex P1-02).
	abortTurn := func(ambiguousCommit bool) {
		var tearDownConn *websocket.Conn
		var tearDownCancel context.CancelFunc
		var needClear bool

		p.mu.Lock()
		if turn.seq > p.invalidatedTurnSeq {
			p.invalidatedTurnSeq = turn.seq
		}
		p.revokeAudioItemsLocked(p.maxRevokedEpoch, p.invalidatedTurnSeq)
		if p.activeTurn == turn {
			turn.pendingToolOutputs = nil
			turn.clearResponseToolBuffersLocked()
			turn.phase = phaseTerminal
			p.activeTurn = nil
		}
		if ambiguousCommit && turn.commitSentOnWire {
			tearDownConn = p.conn
			tearDownCancel = p.connCancel
		} else if p.wireAudioDirtyTurnSeq == turn.seq {
			needClear = true
		}
		p.mu.Unlock()

		turnCancel()
		if tearDownCancel != nil {
			tearDownCancel()
		}
		if tearDownConn != nil {
			_ = tearDownConn.CloseNow()
			return
		}
		if needClear {
			if clearPayload, err := buildSimpleClientEvent(p.nextEventID("aclr"), "input_audio_buffer.clear"); err == nil {
				// Enqueue on FIFO mediaOut AFTER invalidated frames are dropped; if saturated, tear down fail-closed (Codex P0-04).
				if !p.enqueueMediaNonBlocking(outboundFrame{
					connGen: gen,
					turnSeq: turn.seq,
					epoch:   in.Epoch,
					kind:    frameAudioClear,
					payload: clearPayload,
				}) {
					p.cancelConnectionOnBackpressure()
				}
			}
		}
	}

	// Preserve full read-only base instructions whenever supplying observation metadata (Codex P2-04).
	var respInstructions string
	if hasObs {
		base := effectiveBaseInstructionsWithLang(p.opts.Instructions, p.opts.LanguageDirective)
		if defaultTileID != "" {
			respInstructions = fmt.Sprintf("%s\n\nActive screen frame: observation_id=%s, tile_id=%s, size=%dx%d. Cite this exact observation_id in annotate_screen.", base, obsID, defaultTileID, obsW, obsH)
		} else {
			respInstructions = fmt.Sprintf("%s\n\nActive screen frame: observation_id=%s, size=%dx%d. Cite this exact observation_id in annotate_screen.", base, obsID, obsW, obsH)
		}
	}

	// Case A: Text-only turn (no audio, no image) -> conversation.item.create + response.create.
	if !hasAudio && !hasObs {
		itemPayload, err := buildUserTextItemPayload(p.nextEventID("txt"), trimmedText)
		if err != nil {
			abortTurn(false)
			return err
		}
		if err := p.enqueueMedia(turnCtx, outboundFrame{connGen: gen, turnSeq: tSeq, epoch: in.Epoch, kind: frameTurnData, payload: itemPayload}); err != nil {
			abortTurn(false)
			return err
		}
		p.mu.Lock()
		if p.activeTurn != turn || in.Epoch <= p.maxRevokedEpoch || tSeq <= p.invalidatedTurnSeq {
			p.mu.Unlock()
			abortTurn(false)
			return ErrEpochRevoked
		}
		turn.phase = phaseAwaitingResponse
		p.mu.Unlock()

		respPayload, err := buildResponseCreatePayload(p.nextEventID("rc"), "")
		if err != nil {
			abortTurn(false)
			return err
		}
		if err := p.enqueueMedia(turnCtx, outboundFrame{connGen: gen, turnSeq: tSeq, epoch: in.Epoch, kind: frameResponseCreate, payload: respPayload}); err != nil {
			abortTurn(false)
			return err
		}
		return nil
	}

	// Case B: Audio and/or Image turn -> optional text, audio.append, optional image.append,
	// audio.commit, wait(audio.committed with item_id), then response.create.
	if trimmedText != "" {
		itemPayload, err := buildUserTextItemPayload(p.nextEventID("txt"), trimmedText)
		if err != nil {
			abortTurn(false)
			return err
		}
		if err := p.enqueueMedia(turnCtx, outboundFrame{connGen: gen, turnSeq: tSeq, epoch: in.Epoch, kind: frameTurnData, payload: itemPayload}); err != nil {
			abortTurn(false)
			return err
		}
	}

	if hasAudio {
		for _, chunk := range in.AudioPCM16 {
			for offset := 0; offset < len(chunk); offset += MaxAudioChunkPCMBytes {
				end := offset + MaxAudioChunkPCMBytes
				if end > len(chunk) {
					end = len(chunk)
				}
				audioPayload, err := buildAudioAppendPayload(p.nextEventID("aud"), chunk[offset:end])
				if err != nil {
					abortTurn(false)
					return err
				}
				if err := p.enqueueMedia(turnCtx, outboundFrame{connGen: gen, turnSeq: tSeq, epoch: in.Epoch, kind: frameAudioAppend, payload: audioPayload}); err != nil {
					abortTurn(false)
					return err
				}
			}
		}
	} else {
		// Text+Image turn with no mic PCM: Qwen requires >=1 input_audio_buffer.append before image + commit.
		silent := make([]byte, SilentPreambleBytes)
		audioPayload, err := buildAudioAppendPayload(p.nextEventID("aud"), silent)
		if err != nil {
			abortTurn(false)
			return err
		}
		if err := p.enqueueMedia(turnCtx, outboundFrame{connGen: gen, turnSeq: tSeq, epoch: in.Epoch, kind: frameAudioAppend, payload: audioPayload}); err != nil {
			abortTurn(false)
			return err
		}
	}

	if hasObs {
		if err := p.enqueueMedia(turnCtx, outboundFrame{connGen: gen, turnSeq: tSeq, epoch: in.Epoch, kind: frameTurnData, payload: imgPayload}); err != nil {
			abortTurn(false)
			return err
		}
	}

	commitPayload, err := buildSimpleClientEvent(p.nextEventID("com"), "input_audio_buffer.commit")
	if err != nil {
		abortTurn(false)
		return err
	}

	p.mu.Lock()
	if p.activeTurn != turn || in.Epoch <= p.maxRevokedEpoch || tSeq <= p.invalidatedTurnSeq {
		p.mu.Unlock()
		abortTurn(false)
		return ErrEpochRevoked
	}
	turn.phase = phaseAwaitingCommit
	p.mu.Unlock()

	if err := p.enqueueMedia(turnCtx, outboundFrame{connGen: gen, turnSeq: tSeq, epoch: in.Epoch, kind: frameAudioCommit, payload: commitPayload}); err != nil {
		abortTurn(true)
		return err
	}

	// Wait strictly for THIS turn's input_audio_buffer.committed!
	commitTimer := time.NewTimer(p.opts.CommitTimeout)
	defer commitTimer.Stop()
	select {
	case <-turn.committedCh:
	case cErr := <-turn.commitErrCh:
		abortTurn(true)
		return cErr
	case <-commitTimer.C:
		abortTurn(true)
		return ErrCommitTimeout
	case <-turnCtx.Done():
		abortTurn(true)
		return turnCtx.Err()
	case <-p.closeCh:
		abortTurn(false)
		return ErrProviderClosed
	}

	p.mu.Lock()
	if in.Epoch <= p.maxRevokedEpoch || tSeq <= p.invalidatedTurnSeq || p.activeTurn != turn {
		p.mu.Unlock()
		abortTurn(false)
		return ErrEpochRevoked
	}
	turn.phase = phaseAwaitingResponse
	p.mu.Unlock()

	respPayload, err := buildResponseCreatePayload(p.nextEventID("rc"), respInstructions)
	if err != nil {
		abortTurn(false)
		return err
	}
	if err := p.enqueueMedia(turnCtx, outboundFrame{connGen: gen, turnSeq: tSeq, epoch: in.Epoch, kind: frameResponseCreate, payload: respPayload}); err != nil {
		abortTurn(false)
		return err
	}
	return nil
}

// RevokeEpochSync synchronously advances revoked/known epoch watermarks before Stop() returns
// so queued frames cannot start transmitting and concurrent disconnects cannot carry a stale epoch.
func (p *Provider) RevokeEpochSync(revokedEpoch, newEpoch uint64) {
	var turnCancel context.CancelFunc
	p.mu.Lock()
	if revokedEpoch > p.maxRevokedEpoch {
		p.maxRevokedEpoch = revokedEpoch
	}
	if newEpoch > p.latestKnownEpoch {
		p.latestKnownEpoch = newEpoch
	}
	if t := p.activeTurn; t != nil && t.epoch <= revokedEpoch {
		if t.seq > p.invalidatedTurnSeq {
			p.invalidatedTurnSeq = t.seq
		}
		turnCancel = t.cancel
	}
	p.revokeAudioItemsLocked(p.maxRevokedEpoch, p.invalidatedTurnSeq)
	p.mu.Unlock()
	if turnCancel != nil {
		turnCancel()
	}
}

// retireActiveTurnLocked atomically invalidates t, clears p.activeTurn, and enqueues any
// wire-level audio clear (FIFO mediaOut) or response.cancel (priority ctrlOut) UNDER p.mu
// via non-blocking sends so a subsequent turn can NEVER race ahead of the old turn's cleanup.
// If either bounded queue is saturated, tearDown=true instructs the caller to close fail-closed.
func (p *Provider) retireActiveTurnLocked(t *qwenTurnState, prevEpoch uint64) (turnCancel context.CancelFunc, contResToRelease *control.Reservation, tearDown bool) {
	if t == nil {
		return nil, nil, false
	}
	if t.seq > p.invalidatedTurnSeq {
		p.invalidatedTurnSeq = t.seq
	}
	p.revokeAudioItemsLocked(p.maxRevokedEpoch, p.invalidatedTurnSeq)
	turnCancel = t.cancel

	connected := p.connected && !p.closed && p.conn != nil
	gen := p.connGen

	needClear := connected && p.wireAudioDirtyTurnSeq == t.seq
	needImmediateRespCancel := connected && t.phase == phaseGenerating
	// Only queue a deferred early cancel if this turn's response.create ALREADY hit the wire;
	// if it was still queued in mediaOut, runWriter will drop it before writing so no response.created arrives.
	needDeferredEarlyCancel := connected && t.phase == phaseAwaitingResponse && p.lastResponseCreateTurnSeq == t.seq
	if needImmediateRespCancel || needDeferredEarlyCancel {
		t.phase = phaseCancelling
	} else {
		t.phase = phaseTerminal
	}
	if needDeferredEarlyCancel {
		p.pendingEarlyCancels = append(p.pendingEarlyCancels, earlyCancelEntry{
			turnSeq: t.seq,
			epoch:   prevEpoch,
		})
	}
	if t.activeResponseID != "" {
		p.retireResponseLocked(t.activeResponseID)
	}
	if t.contReservation != nil {
		contResToRelease = t.contReservation
		t.contReservation = nil
	}
	t.pendingToolOutputs = nil
	t.clearResponseToolBuffersLocked()
	p.activeTurn = nil

	if needClear {
		if clearPayload, err := buildSimpleClientEvent(p.nextEventID("aclr"), "input_audio_buffer.clear"); err == nil {
			select {
			case p.mediaOut <- outboundFrame{
				connGen: gen,
				turnSeq: t.seq,
				epoch:   prevEpoch,
				kind:    frameAudioClear,
				payload: clearPayload,
			}:
			default:
				tearDown = true
			}
		}
	}
	if needImmediateRespCancel && !tearDown {
		if cancelPayload, err := buildSimpleClientEvent(p.nextEventID("cancel"), "response.cancel"); err == nil {
			select {
			case p.ctrlOut <- outboundFrame{
				connGen: gen,
				turnSeq: t.seq,
				epoch:   prevEpoch,
				kind:    frameResponseCancel,
				payload: cancelPayload,
			}:
			default:
				tearDown = true
			}
		}
	}
	return turnCancel, contResToRelease, tearDown
}

// CancelTurn atomically persists prevEpoch as revoked, updates latestKnownEpoch, invalidates
// the active turn's sequence so queued media is dropped before hitting the wire, clears remote
// audio ONLY if that exact turn's audio reached the wire, and sends response.cancel ONLY when a
// server response was actually requested/generating (Codex P0-04, P1-03, P1-04, P1-09).
func (p *Provider) CancelTurn(_ context.Context, prevEpoch, newEpoch uint64) error {
	var turnCancel context.CancelFunc
	var contResToRelease *control.Reservation
	var tearDown bool
	var tearDownConn *websocket.Conn
	var tearDownCancel context.CancelFunc

	p.mu.Lock()
	if prevEpoch > p.maxRevokedEpoch {
		p.maxRevokedEpoch = prevEpoch
	}
	if newEpoch > p.latestKnownEpoch {
		p.latestKnownEpoch = newEpoch
	}

	// Only affect an active turn covered by prevEpoch — obsolete cancellations are complete NO-OPs for newer turns (Codex P1-03).
	if t := p.activeTurn; t != nil && t.epoch <= prevEpoch {
		turnCancel, contResToRelease, tearDown = p.retireActiveTurnLocked(t, prevEpoch)
		if tearDown {
			tearDownConn = p.conn
			tearDownCancel = p.connCancel
		}
	}
	p.revokeAudioItemsLocked(p.maxRevokedEpoch, p.invalidatedTurnSeq)
	budget := p.budget
	p.mu.Unlock()

	if contResToRelease != nil && budget != nil {
		budget.ReleaseReservation(*contResToRelease)
	}
	if turnCancel != nil {
		turnCancel()
	}
	if tearDown {
		if tearDownCancel != nil {
			tearDownCancel()
		}
		if tearDownConn != nil {
			_ = tearDownConn.CloseNow()
		}
	}
	return nil
}

func (p *Provider) Events() <-chan realtime.Event {
	return p.events
}

// Close shuts down the WebSocket connection, releases any remaining continuation reservations,
// waits for all producer goroutines to exit cleanly, and closes Events() exactly once.
func (p *Provider) Close() error {
	p.closeOnce.Do(func() {
		var turnCancel context.CancelFunc
		var conn *websocket.Conn
		var connCancel context.CancelFunc
		var reservations []control.Reservation

		p.mu.Lock()
		p.closed = true
		p.connected = false
		if p.activeTurn != nil {
			if p.activeTurn.seq > p.invalidatedTurnSeq {
				p.invalidatedTurnSeq = p.activeTurn.seq
			}
			turnCancel = p.activeTurn.cancel
			if p.activeTurn.contReservation != nil {
				reservations = append(reservations, *p.activeTurn.contReservation)
				p.activeTurn.contReservation = nil
			}
			p.activeTurn.pendingToolOutputs = nil
			p.activeTurn = nil
		}
		for k, info := range p.respBillingMap {
			if info.contRes != nil {
				reservations = append(reservations, *info.contRes)
				info.contRes = nil
				p.respBillingMap[k] = info
			}
		}
		budget := p.budget
		conn = p.conn
		connCancel = p.connCancel
		p.conn = nil
		p.connCancel = nil
		p.connCtx = nil
		p.mu.Unlock()

		if budget != nil {
			for _, r := range reservations {
				budget.ReleaseReservation(r)
			}
		}
		if turnCancel != nil {
			turnCancel()
		}
		close(p.closeCh)
		if connCancel != nil {
			connCancel()
		}
		if conn != nil {
			_ = conn.Close(websocket.StatusNormalClosure, "client closed")
		}
		p.wg.Wait()
		close(p.events)
	})
	return nil
}

func (p *Provider) enqueueControl(ctx context.Context, frame outboundFrame) error {
	select {
	case <-p.closeCh:
		return ErrProviderClosed
	case <-ctx.Done():
		return ctx.Err()
	case p.ctrlOut <- frame:
		return nil
	}
}

func (p *Provider) enqueueMedia(ctx context.Context, frame outboundFrame) error {
	select {
	case <-p.closeCh:
		return ErrProviderClosed
	case <-ctx.Done():
		return ctx.Err()
	case p.mediaOut <- frame:
		return nil
	}
}

func (p *Provider) enqueueMediaNonBlocking(frame outboundFrame) bool {
	select {
	case <-p.closeCh:
		return false
	case p.mediaOut <- frame:
		return true
	default:
		return false
	}
}

// emitCritical delivers essential events with a bounded backpressure deadline so a stalled
// consumer can NEVER permanently deadlock runReader or handshake (Codex P1-06).
func (p *Provider) emitCritical(ctx context.Context, ev realtime.Event) bool {
	if ev.ObservedAt.IsZero() {
		ev.ObservedAt = time.Now()
	}
	t := time.NewTimer(p.opts.EmitTimeout)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-p.closeCh:
		return false
	case p.events <- ev:
		return true
	case <-t.C:
		p.cancelConnectionOnBackpressure()
		return false
	}
}

// emitBestEffort delivers nonessential warnings/deltas non-blockingly so backpressure never stalls runReader.
func (p *Provider) emitBestEffort(ev realtime.Event) bool {
	if ev.ObservedAt.IsZero() {
		ev.ObservedAt = time.Now()
	}
	select {
	case <-p.closeCh:
		return false
	case p.events <- ev:
		return true
	default:
		return false
	}
}

func (p *Provider) cancelConnectionOnBackpressure() {
	p.mu.Lock()
	cancel := p.connCancel
	conn := p.conn
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if conn != nil {
		_ = conn.CloseNow()
	}
}

// runWriter is the SINGLE WebSocket writer goroutine bound to connection generation gen.
// It checks turn/epoch/generation validity IMMEDIATELY before writing each frame so aborted or
// cancelled turns NEVER leak private media or commits onto the wire (Codex P0-04, P1-03).
func (p *Provider) runWriter(gen uint64, connCtx context.Context, conn *websocket.Conn) {
	defer p.wg.Done()

	writeOne := func(frame outboundFrame) bool {
		if frame.connGen != gen {
			return true
		}

		p.mu.Lock()
		switch frame.kind {
		case frameAudioClear:
			// Execute buffer clear ONLY if this exact turn's audio actually hit the wire!
			if p.wireAudioDirtyTurnSeq != frame.turnSeq {
				p.mu.Unlock()
				return true
			}
			p.wireAudioDirtyTurnSeq = 0
		case frameResponseCancel:
			// Send response.cancel ONLY if this exact turn's response.create hit the wire and no newer turn has taken over,
			// OR when explicitly cancelling a just-arrived orphaned response.created from a superseded FIFO turn (Codex P1-1).
			if !frame.forceCancel {
				if p.lastResponseCreateTurnSeq != frame.turnSeq {
					p.mu.Unlock()
					return true
				}
				p.lastResponseCreateTurnSeq = 0
			} else if p.lastResponseCreateTurnSeq == frame.turnSeq {
				p.lastResponseCreateTurnSeq = 0
			}
		default:
			if frame.turnSeq > 0 {
				// Drop ANY invalidated turn frame (abort, timeout, or CancelTurn) before writing to wire!
				if frame.epoch <= p.maxRevokedEpoch || frame.turnSeq <= p.invalidatedTurnSeq {
					p.mu.Unlock()
					return true
				}
			}
			// Mark wire-level intent BEFORE conn.Write so loopback replies (e.g. input_audio_buffer.committed)
			// or concurrent CancelTurn calls racing with conn.Write ALWAYS observe consistent wire state!
			switch frame.kind {
			case frameAudioAppend:
				if frame.turnSeq > p.wireAudioDirtyTurnSeq {
					p.wireAudioDirtyTurnSeq = frame.turnSeq
				}
			case frameAudioCommit:
				if p.wireAudioDirtyTurnSeq == frame.turnSeq {
					p.wireAudioDirtyTurnSeq = 0
				}
				if p.activeTurn != nil && p.activeTurn.seq == frame.turnSeq {
					p.activeTurn.commitSentOnWire = true
				}
			case frameResponseCreate:
				p.lastResponseCreateTurnSeq = frame.turnSeq
			}
		}
		p.mu.Unlock()

		if p.testWriteGate != nil {
			p.testWriteGate(frame.kind)
		}

		wCtx, cancel := context.WithTimeout(connCtx, p.opts.WriteTimeout)
		err := conn.Write(wCtx, websocket.MessageText, frame.payload)
		cancel()
		if err != nil {
			p.mu.Lock()
			if p.connGen == gen && p.connCancel != nil {
				p.connCancel()
			}
			p.mu.Unlock()
			_ = conn.CloseNow()
			return false
		}

		// If a commit was invalidated WHILE conn.Write was in flight, remote state is ambiguous: tear down fail-closed.
		if frame.kind == frameAudioCommit {
			p.mu.Lock()
			ambiguous := frame.epoch <= p.maxRevokedEpoch || frame.turnSeq <= p.invalidatedTurnSeq
			if ambiguous && p.connGen == gen && p.connCancel != nil {
				p.connCancel()
			}
			p.mu.Unlock()
			if ambiguous {
				_ = conn.CloseNow()
				return false
			}
		}
		return true
	}

	for {
		select {
		case <-connCtx.Done():
			return
		case <-p.closeCh:
			return
		case frame := <-p.ctrlOut:
			if !writeOne(frame) {
				return
			}
			continue
		default:
		}

		select {
		case <-connCtx.Done():
			return
		case <-p.closeCh:
			return
		case frame := <-p.ctrlOut:
			if !writeOne(frame) {
				return
			}
		case frame := <-p.mediaOut:
			if !writeOne(frame) {
				return
			}
		}
	}
}

// runReader is the SINGLE bounded WebSocket reader goroutine bound to connection generation gen.
func (p *Provider) runReader(gen uint64, connCtx context.Context, conn *websocket.Conn) {
	defer p.wg.Done()

	for {
		msgType, raw, err := conn.Read(connCtx)
		if err != nil {
			p.handleReaderExit(gen, err)
			return
		}
		if msgType != websocket.MessageText {
			continue
		}
		ev, err := parseServerEvent(raw)
		if err != nil {
			// Never emit warnings onto event channel while handshake is still in progress (Codex P1-06).
			if p.isConnected() {
				p.emitWarning("malformed_server_event", "failed to decode server event")
			}
			continue
		}
		p.handleServerEvent(connCtx, ev)
	}
}

func (p *Provider) isConnected() bool {
	p.mu.Lock()
	ok := p.connected && p.handshake == nil
	p.mu.Unlock()
	return ok
}

func (p *Provider) handleReaderExit(gen uint64, readErr error) {
	var reason string
	if status := websocket.CloseStatus(readErr); status > 0 {
		reason = fmt.Sprintf("websocket_closed_%d", int(status))
	} else {
		reason = "websocket_closed"
	}

	p.mu.Lock()
	if p.connGen != gen {
		p.mu.Unlock()
		return
	}
	wasClosed := p.closed
	wasConnected := p.connected
	hw := p.handshake
	policy := p.policy
	var turnCancel context.CancelFunc
	var disconnectEpoch uint64
	if p.activeTurn != nil {
		disconnectEpoch = p.activeTurn.epoch
		turnCancel = p.activeTurn.cancel
		p.activeTurn.failCommit(errors.New("qwen: websocket closed before commit confirmation"))
		p.activeTurn = nil
	} else {
		// Use latestKnownEpoch (updated across CancelTurn) so idle disconnects after interruption
		// are NEVER dropped as stale by TutorEngine (Codex P1-09).
		disconnectEpoch = p.latestKnownEpoch
	}
	p.connected = false
	cCancel := p.connCancel
	p.mu.Unlock()

	if cCancel != nil {
		cCancel()
	}
	if turnCancel != nil {
		turnCancel()
	}
	if hw != nil {
		// Never forward raw peer close reasons that could contain sensitive data (Codex P1-12).
		hw.fail(fmt.Errorf("qwen: connection closed during handshake (%s)", reason))
	}
	if wasConnected && !wasClosed && policy.SessionID() != "" {
		// Emit connection-scoped Epoch=0 on permanent terminal disconnect so a concurrent
		// epoch bump can never cause TutorEngine to drop a dead single-use WebSocket as stale.
		_ = disconnectEpoch
		p.emitCritical(context.Background(), realtime.Event{
			Kind:       realtime.EventDisconnected,
			SessionID:  policy.SessionID(),
			Epoch:      0,
			ReasonCode: reason,
			ObservedAt: time.Now(),
		})
	}
}

func (p *Provider) handleServerEvent(connCtx context.Context, ev serverEvent) {
	// During handshake, handle ONLY session.created, session.updated, and error (Codex P1-06).
	p.mu.Lock()
	hw := p.handshake
	p.mu.Unlock()
	if hw != nil {
		switch ev.Type {
		case "session.created":
			hw.onSessionCreated(ev.Session)
		case "session.updated":
			hw.onSessionUpdated(ev.Session)
		case "error":
			_, safeMsg := mapSafeServerError(ev.Error)
			hw.fail(errors.New(safeMsg))
		}
		return
	}

	switch ev.Type {
	case "input_audio_buffer.committed":
		// Require non-empty bounded item_id AND active turn in phaseAwaitingCommit after commit hit wire (Codex P1-02).
		itemID, ok := validBoundedServerID(ev.ItemID)
		if !ok {
			p.emitWarning("invalid_commit_ack", "input_audio_buffer.committed missing valid item_id")
			return
		}
		p.mu.Lock()
		turn := p.activeTurn
		if turn != nil && turn.phase == phaseAwaitingCommit && turn.commitSentOnWire && turn.committedItemID == "" {
			turn.committedItemID = itemID
			p.recordAudioItemLocked(itemID, qwenAudioItemMeta{
				sessionID: turn.sessionID,
				epoch:     turn.epoch,
				turnID:    turn.turnID,
				seq:       turn.seq,
			})
			turn.markCommitted()
		} else if _, exists := p.audioItemBindings[itemID]; !exists {
			// Unmatched/late commit ack: install revoked tombstone so it can never borrow a future turn.
			p.recordAudioItemLocked(itemID, qwenAudioItemMeta{revoked: true})
		}
		p.mu.Unlock()

	case "conversation.item.created":
		if ev.Item == nil {
			return
		}
		itemID, ok := validBoundedServerID(ev.Item.ID)
		if !ok {
			return
		}
		if ev.Item.Role != "" && ev.Item.Role != "user" {
			return
		}
		if ev.Item.Type != "" && ev.Item.Type != "message" {
			return
		}
		p.mu.Lock()
		if _, exists := p.audioItemBindings[itemID]; !exists {
			t := p.activeTurn
			if t != nil && t.phase != phaseCancelling && t.phase != phaseTerminal &&
				t.epoch > p.maxRevokedEpoch && t.seq > p.invalidatedTurnSeq &&
				p.invalidatedTurnSeq == 0 && p.maxRevokedEpoch == 0 {
				p.recordAudioItemLocked(itemID, qwenAudioItemMeta{
					sessionID: t.sessionID,
					epoch:     t.epoch,
					turnID:    t.turnID,
					seq:       t.seq,
				})
			}
		}
		p.mu.Unlock()

	case "response.created":
		if ev.Response == nil {
			return
		}
		respID, ok := validBoundedServerID(ev.Response.ID)
		if !ok {
			p.emitWarning("invalid_response_id", "response.created missing bounded response id")
			return
		}
		p.mu.Lock()
		t := p.activeTurn
		var deferredCancelTearDown bool
		// Check FIFO pending early cancels FIRST so a cancelled turn's late response.created can
		// NEVER bind onto a newer turn that has already entered phaseAwaitingResponse (Codex P1-1).
		if len(p.pendingEarlyCancels) > 0 {
			pending := p.pendingEarlyCancels[0]
			p.pendingEarlyCancels = p.pendingEarlyCancels[1:]
			p.retireResponseLocked(respID)
			if p.connected && !p.closed && p.conn != nil {
				cancelGen := p.connGen
				if cancelPayload, err := buildSimpleClientEvent(p.nextEventID("cancel"), "response.cancel"); err == nil {
					select {
					case p.ctrlOut <- outboundFrame{
						connGen:     cancelGen,
						turnSeq:     pending.turnSeq,
						epoch:       pending.epoch,
						kind:        frameResponseCancel,
						forceCancel: true,
						payload:     cancelPayload,
					}:
					default:
						deferredCancelTearDown = true
					}
				}
			}
		} else if t != nil && t.phase == phaseAwaitingResponse && t.epoch > p.maxRevokedEpoch && !p.isRetiredResponseLocked(respID) {
			// Bind response ONLY while awaiting creation and NOT a retired response ID (Codex P1-01).
			t.activeResponseID = respID
			t.phase = phaseGenerating
			t.responseHadTools = false
			t.callsInResponse = 0
			t.clearResponseToolBuffersLocked()
			p.recordRespBillingLocked(respID, respBillingInfo{
				sessionID: t.sessionID,
				epoch:     t.epoch,
				turnID:    t.turnID,
				contRes:   t.contReservation,
			})
			t.contReservation = nil
		}
		p.mu.Unlock()
		if deferredCancelTearDown {
			p.cancelConnectionOnBackpressure()
		}

	case "conversation.item.input_audio_transcription.completed":
		if strings.TrimSpace(ev.Transcript) == "" {
			return
		}
		rawItemID := strings.TrimSpace(ev.ItemID)
		if rawItemID == "" && ev.Item != nil {
			rawItemID = strings.TrimSpace(ev.Item.ID)
		}
		p.mu.Lock()
		if rawItemID != "" {
			itemID, valid := validBoundedServerID(rawItemID)
			if !valid {
				p.mu.Unlock()
				return
			}
			if meta, found := p.audioItemBindings[itemID]; found {
				if meta.revoked || meta.epoch <= p.maxRevokedEpoch || meta.seq <= p.invalidatedTurnSeq {
					p.mu.Unlock()
					return
				}
				respID := ""
				if t := p.activeTurn; t != nil && t.seq == meta.seq {
					respID = t.activeResponseID
				}
				p.mu.Unlock()
				p.emitBestEffort(realtime.Event{
					Kind:       realtime.EventUserTranscript,
					SessionID:  meta.sessionID,
					Epoch:      meta.epoch,
					TurnID:     meta.turnID,
					ResponseID: respID,
					Text:       ev.Transcript,
				})
				return
			}
			t := p.activeTurn
			if t == nil || t.phase == phaseCancelling || t.phase == phaseTerminal ||
				t.epoch <= p.maxRevokedEpoch || t.seq <= p.invalidatedTurnSeq ||
				t.committedItemID != "" ||
				t.phase == phaseUploading || t.phase == phaseAwaitingCommit ||
				p.invalidatedTurnSeq > 0 || p.maxRevokedEpoch > 0 {
				p.mu.Unlock()
				return
			}
			sid, ep, tid, respID := t.sessionID, t.epoch, t.turnID, t.activeResponseID
			p.mu.Unlock()
			p.emitBestEffort(realtime.Event{
				Kind:       realtime.EventUserTranscript,
				SessionID:  sid,
				Epoch:      ep,
				TurnID:     tid,
				ResponseID: respID,
				Text:       ev.Transcript,
			})
			return
		}
		t := p.activeTurn
		if t == nil || t.phase == phaseCancelling || t.phase == phaseTerminal || t.epoch <= p.maxRevokedEpoch || t.seq <= p.invalidatedTurnSeq {
			p.mu.Unlock()
			return
		}
		sid, ep, tid, respID := t.sessionID, t.epoch, t.turnID, t.activeResponseID
		p.mu.Unlock()
		p.emitBestEffort(realtime.Event{
			Kind:       realtime.EventUserTranscript,
			SessionID:  sid,
			Epoch:      ep,
			TurnID:     tid,
			ResponseID: respID,
			Text:       ev.Transcript,
		})

	case "response.audio_transcript.delta", "response.text.delta":
		sid, ep, tid, respID, ok := p.matchGeneratingResponse(ev.ResponseID)
		if !ok || ev.Delta == "" {
			return
		}
		p.emitBestEffort(realtime.Event{
			Kind:       realtime.EventTranscriptDelta,
			SessionID:  sid,
			Epoch:      ep,
			TurnID:     tid,
			ResponseID: respID,
			Text:       ev.Delta,
		})

	case "response.audio_transcript.done", "response.text.done":
		sid, ep, tid, respID, ok := p.matchGeneratingResponse(ev.ResponseID)
		if !ok {
			return
		}
		full := ev.Transcript
		if full == "" {
			full = ev.Text
		}
		p.emitCritical(connCtx, realtime.Event{
			Kind:       realtime.EventTranscriptDone,
			SessionID:  sid,
			Epoch:      ep,
			TurnID:     tid,
			ResponseID: respID,
			Text:       full,
		})

	case "response.audio.delta":
		sid, ep, tid, respID, ok := p.matchGeneratingResponse(ev.ResponseID)
		if !ok || ev.Delta == "" {
			return
		}
		pcm, err := base64.StdEncoding.DecodeString(ev.Delta)
		if err != nil {
			p.emitWarning("audio_decode_failed", "invalid base64 audio delta")
			return
		}
		if len(pcm) > 0 {
			p.mu.Lock()
			if p.activeTurn != nil && p.activeTurn.activeResponseID == respID {
				p.activeTurn.audioWasStreamed = true
			}
			p.mu.Unlock()
			p.emitCritical(connCtx, realtime.Event{
				Kind:       realtime.EventAudioDelta,
				SessionID:  sid,
				Epoch:      ep,
				TurnID:     tid,
				ResponseID: respID,
				AudioPCM16: pcm,
			})
		}

	case "response.audio.done":
		// Do NOT emit EventAudioDone here because a tool continuation in the same logical turn may
		// still stream audio; EventAudioDone is emitted ONCE on final turn completion (Codex P1-11).
		_, _, _, respID, ok := p.matchGeneratingResponse(ev.ResponseID)
		if ok {
			p.mu.Lock()
			if p.activeTurn != nil && p.activeTurn.activeResponseID == respID {
				p.activeTurn.audioWasStreamed = true
			}
			p.mu.Unlock()
		}

	case "response.output_item.added":
		p.handleOutputItemAdded(ev)

	case "response.function_call_arguments.delta":
		// Buffer deltas strictly within per-response/per-call bounds for recovery; NEVER execute on partial JSON (Codex P0-11 D, P1-8).
		p.handleFunctionCallDelta(ev)

	case "response.function_call_arguments.done":
		p.handleFunctionCallDone(connCtx, ev)

	case "response.output_item.done":
		p.handleOutputItemDone(connCtx, ev)

	case "response.done":
		p.handleResponseDone(connCtx, ev)

	case "error":
		reasonCode, safeMsg := mapSafeServerError(ev.Error)
		safeErr := errors.New(safeMsg)

		p.mu.Lock()
		policy := p.policy
		t := p.activeTurn
		var tid string
		var ep uint64 = p.latestKnownEpoch
		var releaseTurn bool
		var contRes *control.Reservation
		if t != nil {
			ep = t.epoch
			tid = t.turnID
			if t.phase == phaseAwaitingCommit {
				t.failCommit(safeErr)
			}
			// Terminal server error on an active awaiting/generating turn MUST release activeTurn cleanly (Codex P1-07).
			if reasonCode != "cancel_not_active" && (t.phase == phaseAwaitingResponse || t.phase == phaseGenerating) {
				if t.activeResponseID != "" {
					p.retireResponseLocked(t.activeResponseID)
				}
				contRes = t.contReservation
				t.contReservation = nil
				t.phase = phaseTerminal
				p.activeTurn = nil
				releaseTurn = true
			}
		}
		budget := p.budget
		p.mu.Unlock()

		if contRes != nil && budget != nil {
			budget.ReleaseReservation(*contRes)
		}
		if reasonCode == "cancel_not_active" {
			p.emitWarning(reasonCode, safeMsg)
			return
		}
		evOut := realtime.Event{
			Kind:       realtime.EventError,
			SessionID:  policy.SessionID(),
			Epoch:      ep,
			ReasonCode: reasonCode,
			Err:        safeErr,
		}
		if releaseTurn {
			evOut.TurnID = tid
		}
		p.emitCritical(connCtx, evOut)
	}
}

// matchGeneratingResponse strictly requires phaseGenerating AND exact non-empty ResponseID match (Codex P1-01).
func (p *Provider) matchGeneratingResponse(respID string) (sessionID string, epoch uint64, turnID string, boundRespID string, ok bool) {
	if _, valid := validBoundedServerID(respID); !valid {
		return "", 0, "", "", false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	t := p.activeTurn
	if t == nil || t.phase != phaseGenerating || t.epoch <= p.maxRevokedEpoch || t.seq <= p.invalidatedTurnSeq {
		return "", 0, "", "", false
	}
	if t.activeResponseID == "" || respID != t.activeResponseID {
		return "", 0, "", "", false
	}
	return t.sessionID, t.epoch, t.turnID, t.activeResponseID, true
}

func (p *Provider) ensurePendingCallLocked(t *qwenTurnState, callID string) *qwenPendingCall {
	if t.argBuffers == nil {
		t.argBuffers = make(map[string]*qwenPendingCall, MaxToolCallsPerResponse)
	}
	if pc, ok := t.argBuffers[callID]; ok {
		return pc
	}
	if len(t.argBuffers) >= MaxToolCallsPerResponse {
		return nil
	}
	pc := &qwenPendingCall{callID: callID}
	t.argBuffers[callID] = pc
	t.argBufferOrder = append(t.argBufferOrder, callID)
	return pc
}

func (p *Provider) recordDeferredRejectLocked(t *qwenTurnState, callID, errCode string) (exceededCap bool) {
	if t.deferredRejects == nil {
		t.deferredRejects = make(map[string]string, MaxToolCallsPerResponse)
	}
	if _, exists := t.deferredRejects[callID]; exists {
		t.deferredRejects[callID] = errCode
		return false
	}
	if t.callsInResponse+len(t.deferredRejects) >= MaxToolCallsPerResponse ||
		t.callsInTurn+len(t.deferredRejects) >= MaxToolCallsPerTurn {
		return true
	}
	t.deferredRejects[callID] = errCode
	t.deferredRejectOrder = append(t.deferredRejectOrder, callID)
	return false
}

func (p *Provider) handleOutputItemAdded(ev serverEvent) {
	if ev.Item == nil || ev.Item.Type != "function_call" {
		return
	}
	respID, ok := validBoundedServerID(ev.ResponseID)
	if !ok {
		return
	}
	callID, ok := validBoundedServerID(ev.Item.CallID)
	if !ok {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	t := p.activeTurn
	if t == nil || t.phase != phaseGenerating || t.epoch <= p.maxRevokedEpoch || t.seq <= p.invalidatedTurnSeq {
		return
	}
	if t.activeResponseID == "" || respID != t.activeResponseID {
		return
	}
	if _, dup := t.seenCalls[callID]; dup {
		return
	}
	if pc := p.ensurePendingCallLocked(t, callID); pc != nil {
		itemName, _ := ev.Item.resolvedFunction()
		if name := strings.TrimSpace(itemName); name != "" && len(name) <= MaxServerIDBytes {
			pc.name = name
		}
	}
}

func (p *Provider) handleFunctionCallDelta(ev serverEvent) {
	if ev.Delta == "" {
		return
	}
	respID, ok := validBoundedServerID(ev.ResponseID)
	if !ok {
		return
	}
	callID, ok := validBoundedServerID(ev.CallID)
	if !ok {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	t := p.activeTurn
	if t == nil || t.phase != phaseGenerating || t.epoch <= p.maxRevokedEpoch || t.seq <= p.invalidatedTurnSeq {
		return
	}
	if t.activeResponseID == "" || respID != t.activeResponseID {
		return
	}
	if _, dup := t.seenCalls[callID]; dup {
		return
	}
	pc := p.ensurePendingCallLocked(t, callID)
	if pc == nil {
		return
	}
	if name := strings.TrimSpace(ev.Name); name != "" && len(name) <= MaxServerIDBytes && pc.name == "" {
		pc.name = name
	}
	if pc.overflow {
		return
	}
	if pc.buf.Len()+len(ev.Delta) > MaxToolArgumentsBytes {
		pc.overflow = true
		pc.buf.Reset()
		return
	}
	pc.buf.WriteString(ev.Delta)
}

func (p *Provider) handleFunctionCallDone(connCtx context.Context, ev serverEvent) {
	callID, ok := validBoundedServerID(ev.CallID)
	if !ok {
		p.emitWarning("tool_call_invalid_id", "function_call_arguments.done missing or oversized call_id")
		return
	}
	respID, ok := validBoundedServerID(ev.ResponseID)
	if !ok {
		p.emitWarning("tool_call_invalid_response_id", "function_call_arguments.done missing or oversized response_id")
		return
	}
	p.tryDispatchToolCall(connCtx, respID, callID, ev.Name, ev.Arguments)
}

func (p *Provider) handleOutputItemDone(connCtx context.Context, ev serverEvent) {
	if ev.Item == nil || ev.Item.Type != "function_call" {
		return
	}
	callID, ok := validBoundedServerID(ev.Item.CallID)
	if !ok {
		return
	}
	respID, ok := validBoundedServerID(ev.ResponseID)
	if !ok {
		return
	}
	itemName, itemArgs := ev.Item.resolvedFunction()
	p.tryDispatchToolCall(connCtx, respID, callID, itemName, itemArgs)
}

func (p *Provider) tryDispatchToolCall(connCtx context.Context, respID, callID, rawName, rawArgs string) {
	p.mu.Lock()
	gen := p.connGen
	t := p.activeTurn
	if t == nil || t.phase != phaseGenerating || t.epoch <= p.maxRevokedEpoch || t.seq <= p.invalidatedTurnSeq {
		p.mu.Unlock()
		return
	}
	if t.activeResponseID == "" || respID != t.activeResponseID {
		p.mu.Unlock()
		return
	}
	if _, dup := t.seenCalls[callID]; dup {
		p.mu.Unlock()
		return
	}
	// Resolve name & delta fallback snapshot before unlocking for CPU parse.
	effName := strings.TrimSpace(rawName)
	var fallbackArgs string
	var deltaOverflowed bool
	if pc := t.argBuffers[callID]; pc != nil {
		if effName == "" {
			effName = pc.name
		}
		deltaOverflowed = pc.overflow
		if !pc.overflow && pc.buf.Len() > 0 {
			fallbackArgs = pc.buf.String()
		}
	}
	tSeq := t.seq
	tctx := turnAnnotationContext{
		SessionID:       t.sessionID,
		Epoch:           t.epoch,
		TurnID:          t.turnID,
		ObservationID:   t.obsID,
		DisplayRevision: t.displayRev,
		TargetRevision:  t.targetRev,
		DefaultTileID:   t.defaultTileID,
		FrameScaleX:     t.frameScaleX,
		FrameScaleY:     t.frameScaleY,
	}
	p.mu.Unlock()

	// Codex B P1-4: Oversized authoritative terminal arguments (> MaxToolArgumentsBytes) or
	// overflowed delta buffers are TERMINAL rejections — NEVER replace an oversized terminal
	// payload with a smaller delta buffer. Restrict delta fallback strictly to empty or
	// truncated (<= MaxToolArgumentsBytes) payloads.
	rawOversized := len(rawArgs) > MaxToolArgumentsBytes
	env, cmds, err := parseAnnotateScreenToolCall(effName, rawArgs, tctx)
	if err != nil && !rawOversized && !deltaOverflowed && fallbackArgs != "" && fallbackArgs != rawArgs && effName == AnnotateScreenToolName {
		if fEnv, fCmds, fErr := parseAnnotateScreenToolCall(effName, fallbackArgs, tctx); fErr == nil {
			env, cmds, err = fEnv, fCmds, nil
		}
	}

	if err != nil {
		// Terminal rejection for disallowed tools or explicitly oversized terminal arguments (Codex B P1-4).
		isDefinitiveDisallowed := errors.Is(err, ErrDisallowedTool) && effName != ""
		isTerminalRejection := isDefinitiveDisallowed || rawOversized
		if !isTerminalRejection {
			p.mu.Lock()
			var capExceeded bool
			var sid, tid string
			var ep uint64
			if p.connGen == gen && p.activeTurn == t && t.phase == phaseGenerating &&
				t.activeResponseID == respID && t.epoch > p.maxRevokedEpoch && t.seq > p.invalidatedTurnSeq {
				if _, dup := t.seenCalls[callID]; !dup {
					if p.recordDeferredRejectLocked(t, callID, "invalid_arguments") {
						p.retireResponseLocked(respID)
						t.clearResponseToolBuffersLocked()
						t.pendingToolOutputs = nil
						t.phase = phaseTerminal
						p.activeTurn = nil
						sid, ep, tid = t.sessionID, t.epoch, t.turnID
						capExceeded = true
					}
				}
			}
			p.mu.Unlock()
			if capExceeded {
				p.emitCritical(connCtx, realtime.Event{
					Kind:       realtime.EventError,
					SessionID:  sid,
					Epoch:      ep,
					TurnID:     tid,
					ResponseID: respID,
					ReasonCode: "tool_call_limit_exceeded",
					Err:        errors.New("qwen: per-turn tool call limit exceeded"),
				})
			}
			return
		}

		// Definitive disallowed tool or oversized terminal payload: claim callID immediately under p.mu.
		errCode := "invalid_arguments"
		if isDefinitiveDisallowed {
			errCode = "disallowed_tool"
		}
		outPayload, mErr := buildFunctionCallOutputPayload(p.nextEventID("fco"), callID, false, "rejected", 0, errCode)
		p.mu.Lock()
		if p.connGen != gen || p.activeTurn != t || t.phase != phaseGenerating ||
			t.activeResponseID != respID || t.epoch <= p.maxRevokedEpoch || t.seq <= p.invalidatedTurnSeq {
			p.mu.Unlock()
			return
		}
		if _, dup := t.seenCalls[callID]; dup {
			p.mu.Unlock()
			return
		}
		if t.callsInResponse >= MaxToolCallsPerResponse || t.callsInTurn >= MaxToolCallsPerTurn {
			p.retireResponseLocked(respID)
			t.clearResponseToolBuffersLocked()
			t.pendingToolOutputs = nil
			t.phase = phaseTerminal
			p.activeTurn = nil
			sid, ep, tid := t.sessionID, t.epoch, t.turnID
			p.mu.Unlock()
			p.emitCritical(connCtx, realtime.Event{
				Kind:       realtime.EventError,
				SessionID:  sid,
				Epoch:      ep,
				TurnID:     tid,
				ResponseID: respID,
				ReasonCode: "tool_call_limit_exceeded",
				Err:        errors.New("qwen: per-turn tool call limit exceeded"),
			})
			return
		}
		t.seenCalls[callID] = struct{}{}
		delete(t.deferredRejects, callID)
		delete(t.argBuffers, callID)
		t.callsInResponse++
		t.callsInTurn++
		t.responseHadTools = true
		if mErr == nil && len(t.pendingToolOutputs) < MaxToolCallsPerResponse {
			t.pendingToolOutputs = append(t.pendingToolOutputs, bufferedToolOutput{
				connGen: gen,
				turnSeq: tSeq,
				respID:  respID,
				epoch:   tctx.Epoch,
				payload: outPayload,
			})
		}
		p.mu.Unlock()
		p.emitWarning(errCode, "rejected model tool call")
		return
	}

	// Valid parsed call: atomically claim seenCalls[callID], verify caps, and buffer pending ack under p.mu.
	ackCh := make(chan realtime.AnnotationApplyResult, 1)
	p.mu.Lock()
	if p.connGen != gen || p.activeTurn != t || t.phase != phaseGenerating ||
		t.activeResponseID != respID || t.epoch <= p.maxRevokedEpoch || t.seq <= p.invalidatedTurnSeq {
		p.mu.Unlock()
		return
	}
	if _, dup := t.seenCalls[callID]; dup {
		p.mu.Unlock()
		return
	}
	if t.callsInResponse >= MaxToolCallsPerResponse || t.callsInTurn >= MaxToolCallsPerTurn {
		p.retireResponseLocked(respID)
		t.clearResponseToolBuffersLocked()
		t.pendingToolOutputs = nil
		t.phase = phaseTerminal
		p.activeTurn = nil
		sid, ep, tid := t.sessionID, t.epoch, t.turnID
		p.mu.Unlock()
		p.emitCritical(connCtx, realtime.Event{
			Kind:       realtime.EventError,
			SessionID:  sid,
			Epoch:      ep,
			TurnID:     tid,
			ResponseID: respID,
			ReasonCode: "tool_call_limit_exceeded",
			Err:        errors.New("qwen: per-turn tool call limit exceeded"),
		})
		return
	}
	t.seenCalls[callID] = struct{}{}
	delete(t.deferredRejects, callID)
	delete(t.argBuffers, callID)
	t.callsInResponse++
	t.callsInTurn++
	t.responseHadTools = true
	if len(t.pendingToolOutputs) < MaxToolCallsPerResponse {
		t.pendingToolOutputs = append(t.pendingToolOutputs, bufferedToolOutput{
			connGen: gen,
			turnSeq: tSeq,
			respID:  respID,
			epoch:   tctx.Epoch,
			callID:  callID,
			ackCh:   ackCh,
		})
	}
	p.mu.Unlock()

	p.emitCritical(connCtx, realtime.Event{
		Kind:          realtime.EventAnnotationBatch,
		SessionID:     tctx.SessionID,
		Epoch:         tctx.Epoch,
		TurnID:        tctx.TurnID,
		ResponseID:    respID,
		ToolCallID:    callID,
		AnnotationEnv: env,
		Annotations:   cmds,
		ApplyResultCh: ackCh,
	})
}

type reconciledWarning struct {
	code   string
	detail string
}

// reconcileResponseToolsLocked runs inside handleResponseDone under p.mu BEFORE retiring respID,
// recovering any missed or truncated function_call items from response.output or accumulated delta
// buffers and flushing any unrecovered deferred rejections with strict at-most-once semantics (Codex P1-8).
func (p *Provider) reconcileResponseToolsLocked(gen uint64, t *qwenTurnState, respID string, outputs []serverOutputItem) (batches []realtime.Event, warnings []reconciledWarning, capExceeded bool) {
	tctx := turnAnnotationContext{
		SessionID:       t.sessionID,
		Epoch:           t.epoch,
		TurnID:          t.turnID,
		ObservationID:   t.obsID,
		DisplayRevision: t.displayRev,
		TargetRevision:  t.targetRev,
		DefaultTileID:   t.defaultTileID,
		FrameScaleX:     t.frameScaleX,
		FrameScaleY:     t.frameScaleY,
	}

	appendWarning := func(code, detail string) {
		if len(warnings) < MaxToolCallsPerResponse {
			warnings = append(warnings, reconciledWarning{code: code, detail: detail})
		}
	}

	admitOne := func(callID, rawName, rawArgs string) bool {
		if _, dup := t.seenCalls[callID]; dup {
			return true
		}
		if t.callsInResponse >= MaxToolCallsPerResponse || t.callsInTurn >= MaxToolCallsPerTurn {
			capExceeded = true
			return false
		}
		effName := strings.TrimSpace(rawName)
		var fallbackArgs string
		var deltaOverflowed bool
		if pc := t.argBuffers[callID]; pc != nil {
			if effName == "" {
				effName = pc.name
			}
			deltaOverflowed = pc.overflow
			if !pc.overflow && pc.buf.Len() > 0 {
				fallbackArgs = pc.buf.String()
			}
		}
		rawOversized := len(rawArgs) > MaxToolArgumentsBytes
		env, cmds, err := parseAnnotateScreenToolCall(effName, rawArgs, tctx)
		if err != nil && !rawOversized && !deltaOverflowed && fallbackArgs != "" && fallbackArgs != rawArgs && effName == AnnotateScreenToolName {
			if fEnv, fCmds, fErr := parseAnnotateScreenToolCall(effName, fallbackArgs, tctx); fErr == nil {
				env, cmds, err = fEnv, fCmds, nil
			}
		}
		t.seenCalls[callID] = struct{}{}
		delete(t.deferredRejects, callID)
		delete(t.argBuffers, callID)
		t.callsInResponse++
		t.callsInTurn++
		t.responseHadTools = true

		if err != nil {
			errCode := "invalid_arguments"
			if errors.Is(err, ErrDisallowedTool) {
				errCode = "disallowed_tool"
			}
			appendWarning(errCode, "rejected model tool call")
			if outPayload, mErr := buildFunctionCallOutputPayload(p.nextEventID("fco"), callID, false, "rejected", 0, errCode); mErr == nil && len(t.pendingToolOutputs) < MaxToolCallsPerResponse {
				t.pendingToolOutputs = append(t.pendingToolOutputs, bufferedToolOutput{
					connGen: gen,
					turnSeq: t.seq,
					respID:  respID,
					epoch:   tctx.Epoch,
					callID:  callID,
					payload: outPayload,
				})
			}
			return true
		}

		ackCh := make(chan realtime.AnnotationApplyResult, 1)
		batches = append(batches, realtime.Event{
			Kind:          realtime.EventAnnotationBatch,
			SessionID:     tctx.SessionID,
			Epoch:         tctx.Epoch,
			TurnID:        tctx.TurnID,
			ResponseID:    respID,
			ToolCallID:    callID,
			AnnotationEnv: env,
			Annotations:   cmds,
			ApplyResultCh: ackCh,
		})
		if len(t.pendingToolOutputs) < MaxToolCallsPerResponse {
			t.pendingToolOutputs = append(t.pendingToolOutputs, bufferedToolOutput{
				connGen: gen,
				turnSeq: t.seq,
				respID:  respID,
				epoch:   tctx.Epoch,
				callID:  callID,
				ackCh:   ackCh,
			})
		}
		return true
	}

	// 1. Authoritative response.output items first (bounded inspection to prevent warning flooding; Pi B P2-2).
	invalidIDCount := 0
	for _, item := range outputs {
		if item.Type != "function_call" {
			continue
		}
		callID, ok := validBoundedServerID(item.CallID)
		if !ok {
			invalidIDCount++
			appendWarning("tool_call_invalid_id", "response.done function_call missing or oversized call_id")
			if invalidIDCount >= MaxToolCallsPerResponse {
				break
			}
			continue
		}
		itemName, itemArgs := item.resolvedFunction()
		if !admitOne(callID, itemName, itemArgs) {
			return nil, nil, true
		}
	}

	// 2. Any call observed via output_item.added / deltas whose .done and response.output were both omitted.
	// Overflowed delta buffers emit bounded rejection + warning instead of silent drop (Pi B P2-1).
	for _, callID := range t.argBufferOrder {
		pc := t.argBuffers[callID]
		if pc == nil {
			continue
		}
		if _, dup := t.seenCalls[callID]; dup {
			continue
		}
		if pc.overflow {
			if t.callsInResponse >= MaxToolCallsPerResponse || t.callsInTurn >= MaxToolCallsPerTurn {
				return nil, nil, true
			}
			t.seenCalls[callID] = struct{}{}
			delete(t.deferredRejects, callID)
			delete(t.argBuffers, callID)
			t.callsInResponse++
			t.callsInTurn++
			t.responseHadTools = true
			appendWarning("invalid_arguments", "tool call arguments exceeded byte limit")
			if outPayload, mErr := buildFunctionCallOutputPayload(p.nextEventID("fco"), callID, false, "rejected", 0, "invalid_arguments"); mErr == nil && len(t.pendingToolOutputs) < MaxToolCallsPerResponse {
				t.pendingToolOutputs = append(t.pendingToolOutputs, bufferedToolOutput{
					connGen: gen,
					turnSeq: t.seq,
					respID:  respID,
					epoch:   tctx.Epoch,
					payload: outPayload,
				})
			}
			continue
		}
		if pc.buf.Len() == 0 {
			continue
		}
		if !admitOne(callID, pc.name, pc.buf.String()) {
			return nil, nil, true
		}
	}

	// 3. Flush any remaining unrecovered deferred rejections once (at-most-once function_call_output).
	for _, callID := range t.deferredRejectOrder {
		errCode, stillPending := t.deferredRejects[callID]
		if !stillPending {
			continue
		}
		if _, dup := t.seenCalls[callID]; dup {
			continue
		}
		if t.callsInResponse >= MaxToolCallsPerResponse || t.callsInTurn >= MaxToolCallsPerTurn {
			return nil, nil, true
		}
		t.seenCalls[callID] = struct{}{}
		t.callsInResponse++
		t.callsInTurn++
		t.responseHadTools = true
		appendWarning(errCode, "rejected model tool call")
		if outPayload, mErr := buildFunctionCallOutputPayload(p.nextEventID("fco"), callID, false, "rejected", 0, errCode); mErr == nil && len(t.pendingToolOutputs) < MaxToolCallsPerResponse {
			t.pendingToolOutputs = append(t.pendingToolOutputs, bufferedToolOutput{
				connGen: gen,
				turnSeq: t.seq,
				respID:  respID,
				epoch:   tctx.Epoch,
				callID:  callID,
				payload: outPayload,
			})
		}
	}
	return batches, warnings, false
}

func (p *Provider) handleResponseDone(connCtx context.Context, ev serverEvent) {
	var rawRespID, status string
	var usage *serverUsageObj
	var respOutputs []serverOutputItem
	if ev.Response != nil {
		rawRespID = ev.Response.ID
		status = strings.ToLower(strings.TrimSpace(ev.Response.Status))
		usage = ev.Response.Usage
		respOutputs = ev.Response.Output
	}
	if rawRespID == "" {
		rawRespID = ev.ResponseID
	}
	respID, validRespID := validBoundedServerID(rawRespID)
	if !validRespID {
		p.emitWarning("invalid_response_done", "response.done missing or oversized response_id")
		return
	}

	// Compute conservative non-zero cost estimate from modality usage (Codex P0-05).
	estCostUSD := estimateUsageCostUSD(usage)

	p.mu.Lock()
	gen := p.connGen
	budget := p.budget
	billing, hasBilling := p.popRespBillingLocked(respID)
	t := p.activeTurn

	matchesActive := t != nil && t.phase == phaseGenerating && t.activeResponseID == respID
	var sid, tid string
	var ep uint64
	var tSeq uint64
	var turnCtx context.Context
	var emitAudioDone bool
	var emitTurnComplete bool
	var emitTurnError bool
	var errReason string
	var wantContinue bool
	var hitContinuationCap bool
	var pendingOutputs []bufferedToolOutput
	var reconciledBatches []realtime.Event
	var reconciledWarnings []reconciledWarning

	if matchesActive {
		sid = t.sessionID
		tid = t.turnID
		ep = t.epoch
		tSeq = t.seq
		turnCtx = t.ctx

		// Single-transaction tool-call reconciliation BEFORE retiring respID (Codex P1-8).
		var reconcileCapExceeded bool
		if status == "completed" && t.epoch > p.maxRevokedEpoch && t.seq > p.invalidatedTurnSeq {
			reconciledBatches, reconciledWarnings, reconcileCapExceeded = p.reconcileResponseToolsLocked(gen, t, respID, respOutputs)
		}
		t.clearResponseToolBuffersLocked()
		p.retireResponseLocked(respID)
		pendingOutputs = t.pendingToolOutputs
		t.pendingToolOutputs = nil

		if reconcileCapExceeded {
			pendingOutputs = nil
			reconciledBatches = nil
			reconciledWarnings = nil
			t.phase = phaseTerminal
			p.activeTurn = nil
			emitTurnError = true
			errReason = "tool_call_limit_exceeded"
		} else {
			switch status {
			case "completed":
				if t.epoch <= p.maxRevokedEpoch || t.seq <= p.invalidatedTurnSeq {
					pendingOutputs = nil
					t.phase = phaseTerminal
					p.activeTurn = nil
				} else if t.responseHadTools {
					if t.toolContinuations < p.opts.MaxToolContinuations {
						t.toolContinuations++
						t.activeResponseID = ""
						t.responseHadTools = false
						t.callsInResponse = 0
						t.phase = phaseAwaitingResponse
						wantContinue = true
					} else {
						pendingOutputs = nil
						hitContinuationCap = true
						emitAudioDone = t.audioWasStreamed
						emitTurnComplete = true
						t.phase = phaseTerminal
						p.activeTurn = nil
					}
				} else {
					pendingOutputs = nil
					emitAudioDone = t.audioWasStreamed
					emitTurnComplete = true
					t.phase = phaseTerminal
					p.activeTurn = nil
				}

			case "cancelled":
				// Server-side or client-side cancellation releases activeTurn cleanly and discards buffered tool outputs (Codex P1-07/P1-8).
				pendingOutputs = nil
				t.phase = phaseTerminal
				p.activeTurn = nil
				emitTurnError = true
				errReason = "response_cancelled"

			case "failed", "incomplete":
				// Unsuccessful responses NEVER dispatch tool outputs or continuations and MUST release activeTurn (Codex P1-07/P1-8).
				pendingOutputs = nil
				t.phase = phaseTerminal
				p.activeTurn = nil
				emitAudioDone = t.audioWasStreamed
				emitTurnError = true
				errReason = "response_" + status

			default:
				pendingOutputs = nil
				t.phase = phaseTerminal
				p.activeTurn = nil
				emitTurnError = true
				errReason = "response_unknown_status"
			}
		}
	} else if hasBilling {
		// Delayed/cancelled response whose turn already moved on: preserve exact TurnID & Epoch for billing (Codex P1-08)!
		sid = billing.sessionID
		tid = billing.turnID
		ep = billing.epoch
		p.retireResponseLocked(respID)
	} else {
		// Unrelated/already-retired response.done -> drop cleanly (Codex P1-01).
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()

	for _, w := range reconciledWarnings {
		p.emitWarning(w.code, w.detail)
	}
	for _, bEv := range reconciledBatches {
		p.emitCritical(connCtx, bEv)
	}

	// Settle continuation reservation if one was held on this response, and ALWAYS emit EventUsage
	// BEFORE deciding whether to dispatch a continuation (Codex P0-05, P1-08).
	if budget != nil && usage != nil && (usage.InputTokens > 0 || usage.OutputTokens > 0) {
		if hasBilling && billing.contRes != nil {
			_, _ = budget.CommitReservationForResponse(*billing.contRes, respID, usage.InputTokens, usage.OutputTokens, estCostUSD)
		}
	} else if budget != nil && hasBilling && billing.contRes != nil {
		budget.ReleaseReservation(*billing.contRes)
	}

	if usage != nil && (usage.InputTokens > 0 || usage.OutputTokens > 0) {
		p.emitCritical(connCtx, realtime.Event{
			Kind:       realtime.EventUsage,
			SessionID:  sid,
			Epoch:      ep,
			TurnID:     tid,
			ResponseID: respID,
			Usage: &realtime.UsageDelta{
				ResponseID:       respID,
				InputTokens:      usage.InputTokens,
				OutputTokens:     usage.OutputTokens,
				ConfirmedCostUSD: estCostUSD,
				CostEstimated:    true,
			},
		})
	}

	if hitContinuationCap {
		p.emitWarning("tool_continuation_limit", "max tool continuations reached for turn")
	}

	// Admit continuation response against SessionBudget BEFORE sending response.create (Codex P0-05)!
	if wantContinue {
		var contRes *control.Reservation
		if budget != nil {
			// Record current response's cost first (idempotent by respID) so hard spending cap is evaluated
			// BEFORE reserving for the continuation!
			if usage != nil && (usage.InputTokens > 0 || usage.OutputTokens > 0) {
				if _, err := budget.RecordResponseUsage(respID, usage.InputTokens, usage.OutputTokens, estCostUSD); errors.Is(err, control.ErrBudgetExhausted) {
					p.terminateTurnAfterBudgetDenial(connCtx, t, sid, ep, tid, respID)
					return
				}
			}
			res, err := budget.Reserve(256, 512, 256*priceFallbackInputPer1M/1e6+512*priceFallbackOutputPer1M/1e6)
			if err != nil {
				p.terminateTurnAfterBudgetDenial(connCtx, t, sid, ep, tid, respID)
				return
			}
			contRes = &res
		}

		p.mu.Lock()
		stillValid := p.activeTurn == t && t.phase == phaseAwaitingResponse && ep > p.maxRevokedEpoch && tSeq > p.invalidatedTurnSeq
		if stillValid && contRes != nil {
			t.contReservation = contRes
		}
		p.mu.Unlock()

		if !stillValid {
			if contRes != nil && budget != nil {
				budget.ReleaseReservation(*contRes)
			}
			return
		}

		contPayload, err := buildResponseCreatePayload(p.nextEventID("rc"), "")
		if err != nil {
			p.abortContinuationTurn(connCtx, t, contRes, budget, sid, ep, tid, respID, "continuation_marshal_failed")
			return
		}
		// Wait boundedly for real overlay-commit acknowledgements WITHOUT holding p.mu, then
		// re-verify turn validity before flushing ALL buffered function_call_output frames strictly
		// in order BEFORE response.create (Codex P1).
		ackDeadline := time.Now().Add(p.opts.OverlayAckTimeout)
		var turnDoneCh <-chan struct{}
		if turnCtx != nil {
			turnDoneCh = turnCtx.Done()
		}
		builtPayloads := make([][]byte, 0, len(pendingOutputs))
		for _, item := range pendingOutputs {
			if item.connGen != gen || item.turnSeq != tSeq || item.respID != respID {
				continue
			}
			if item.payload != nil {
				builtPayloads = append(builtPayloads, item.payload)
				continue
			}
			if item.ackCh == nil {
				continue
			}
			var ok bool
			var status, errCode string
			var count int
			applyAck := func(ack realtime.AnnotationApplyResult) {
				if ack.Applied {
					ok = true
					status = "applied_to_overlay"
					count = ack.Count
				} else {
					status = "rejected"
					errCode = ack.ReasonCode
					if errCode == "" {
						errCode = "overlay_rejected"
					}
				}
			}
			// Always check for an already-delivered ack before consulting ackDeadline so an earlier
			// timed-out call never causes a completed subsequent overlay commit to be reported timed out.
			select {
			case ack := <-item.ackCh:
				applyAck(ack)
			default:
				rem := time.Until(ackDeadline)
				if rem <= 0 {
					status = "timeout"
					errCode = "overlay_ack_timeout"
				} else {
					timer := time.NewTimer(rem)
					select {
					case ack := <-item.ackCh:
						timer.Stop()
						applyAck(ack)
					case <-timer.C:
						status = "timeout"
						errCode = "overlay_ack_timeout"
					case <-turnDoneCh:
						timer.Stop()
						p.mu.Lock()
						if p.activeTurn == t && t.contReservation == contRes {
							t.contReservation = nil
						}
						p.mu.Unlock()
						if contRes != nil && budget != nil {
							budget.ReleaseReservation(*contRes)
						}
						return
					case <-connCtx.Done():
						timer.Stop()
						p.mu.Lock()
						if p.activeTurn == t && t.contReservation == contRes {
							t.contReservation = nil
						}
						p.mu.Unlock()
						if contRes != nil && budget != nil {
							budget.ReleaseReservation(*contRes)
						}
						return
					case <-p.closeCh:
						timer.Stop()
						p.mu.Lock()
						if p.activeTurn == t && t.contReservation == contRes {
							t.contReservation = nil
						}
						p.mu.Unlock()
						if contRes != nil && budget != nil {
							budget.ReleaseReservation(*contRes)
						}
						return
					}
				}
			}
			outPayload, mErr := buildFunctionCallOutputPayload(p.nextEventID("fco"), item.callID, ok, status, count, errCode)
			if mErr != nil {
				p.abortContinuationTurn(connCtx, t, contRes, budget, sid, ep, tid, respID, "tool_output_marshal_failed")
				return
			}
			builtPayloads = append(builtPayloads, outPayload)
		}

		p.mu.Lock()
		stillAfterAck := p.activeTurn == t && t.phase == phaseAwaitingResponse && ep > p.maxRevokedEpoch && tSeq > p.invalidatedTurnSeq
		if !stillAfterAck && contRes != nil && t.contReservation == contRes {
			t.contReservation = nil
		}
		p.mu.Unlock()
		if !stillAfterAck {
			if contRes != nil && budget != nil {
				budget.ReleaseReservation(*contRes)
			}
			return
		}

		for _, payload := range builtPayloads {
			if enqErr := p.enqueueMedia(connCtx, outboundFrame{
				connGen: gen,
				turnSeq: tSeq,
				epoch:   ep,
				kind:    frameTurnData,
				payload: payload,
			}); enqErr != nil {
				p.abortContinuationTurn(connCtx, t, contRes, budget, sid, ep, tid, respID, "tool_output_enqueue_failed")
				return
			}
		}
		if enqErr := p.enqueueMedia(connCtx, outboundFrame{
			connGen: gen,
			turnSeq: tSeq,
			epoch:   ep,
			kind:    frameResponseCreate,
			payload: contPayload,
		}); enqErr != nil {
			p.abortContinuationTurn(connCtx, t, contRes, budget, sid, ep, tid, respID, "continuation_enqueue_failed")
			return
		}
		return
	}

	if emitAudioDone {
		p.emitCritical(connCtx, realtime.Event{
			Kind:       realtime.EventAudioDone,
			SessionID:  sid,
			Epoch:      ep,
			TurnID:     tid,
			ResponseID: respID,
		})
	}

	if emitTurnError {
		p.emitCritical(connCtx, realtime.Event{
			Kind:       realtime.EventError,
			SessionID:  sid,
			Epoch:      ep,
			TurnID:     tid,
			ResponseID: respID,
			ReasonCode: errReason,
			Err:        fmt.Errorf("qwen: response ended with status %s", errReason),
		})
		return
	}

	if emitTurnComplete {
		p.emitCritical(connCtx, realtime.Event{
			Kind:       realtime.EventTurnComplete,
			SessionID:  sid,
			Epoch:      ep,
			TurnID:     tid,
			ResponseID: respID,
		})
	}
}

func (p *Provider) abortContinuationTurn(connCtx context.Context, t *qwenTurnState, contRes *control.Reservation, budget *control.SessionBudget, sid string, ep uint64, tid, respID, reasonCode string) {
	var emitAudioDone bool
	p.mu.Lock()
	if p.activeTurn == t {
		emitAudioDone = t.audioWasStreamed
		t.pendingToolOutputs = nil
		t.contReservation = nil
		t.phase = phaseTerminal
		p.activeTurn = nil
	}
	p.mu.Unlock()
	if contRes != nil && budget != nil {
		budget.ReleaseReservation(*contRes)
	}
	if emitAudioDone {
		p.emitCritical(connCtx, realtime.Event{
			Kind:       realtime.EventAudioDone,
			SessionID:  sid,
			Epoch:      ep,
			TurnID:     tid,
			ResponseID: respID,
		})
	}
	p.emitCritical(connCtx, realtime.Event{
		Kind:       realtime.EventError,
		SessionID:  sid,
		Epoch:      ep,
		TurnID:     tid,
		ResponseID: respID,
		ReasonCode: reasonCode,
		Err:        fmt.Errorf("qwen: tool continuation aborted (%s)", reasonCode),
	})
}

func (p *Provider) terminateTurnAfterBudgetDenial(connCtx context.Context, t *qwenTurnState, sid string, ep uint64, tid, respID string) {
	var emitAudioDone bool
	p.mu.Lock()
	if p.activeTurn == t {
		emitAudioDone = t.audioWasStreamed
		t.phase = phaseTerminal
		p.activeTurn = nil
	}
	p.mu.Unlock()

	p.emitWarning("budget_exhausted", "tool continuation blocked by session budget ceiling")
	if emitAudioDone {
		p.emitCritical(connCtx, realtime.Event{
			Kind:       realtime.EventAudioDone,
			SessionID:  sid,
			Epoch:      ep,
			TurnID:     tid,
			ResponseID: respID,
		})
	}
	p.emitCritical(connCtx, realtime.Event{
		Kind:       realtime.EventTurnComplete,
		SessionID:  sid,
		Epoch:      ep,
		TurnID:     tid,
		ResponseID: respID,
	})
}

func (p *Provider) retireResponseLocked(respID string) {
	if respID == "" {
		return
	}
	if _, exists := p.retiredRespSet[respID]; exists {
		return
	}
	if len(p.retiredRespOrder) >= maxRetiredResponses {
		evict := p.retiredRespOrder[0]
		p.retiredRespOrder[0] = ""
		p.retiredRespOrder = p.retiredRespOrder[1:]
		delete(p.retiredRespSet, evict)
	}
	p.retiredRespSet[respID] = struct{}{}
	p.retiredRespOrder = append(p.retiredRespOrder, respID)
}

func (p *Provider) isRetiredResponseLocked(respID string) bool {
	_, ok := p.retiredRespSet[respID]
	return ok
}

func (p *Provider) recordRespBillingLocked(respID string, info respBillingInfo) {
	if respID == "" {
		return
	}
	if _, exists := p.respBillingMap[respID]; !exists {
		if len(p.respBillingOrder) >= maxRespBillingEntries {
			evict := p.respBillingOrder[0]
			p.respBillingOrder[0] = ""
			p.respBillingOrder = p.respBillingOrder[1:]
			if old, ok := p.respBillingMap[evict]; ok && old.contRes != nil && p.budget != nil {
				p.budget.ReleaseReservation(*old.contRes)
			}
			delete(p.respBillingMap, evict)
		}
		p.respBillingOrder = append(p.respBillingOrder, respID)
	}
	p.respBillingMap[respID] = info
}

func (p *Provider) popRespBillingLocked(respID string) (respBillingInfo, bool) {
	info, ok := p.respBillingMap[respID]
	if !ok {
		return respBillingInfo{}, false
	}
	delete(p.respBillingMap, respID)
	return info, true
}

func (p *Provider) recordAudioItemLocked(itemID string, meta qwenAudioItemMeta) {
	if itemID == "" {
		return
	}
	if _, exists := p.audioItemBindings[itemID]; exists {
		return
	}
	if p.audioItemBindings == nil {
		p.audioItemBindings = make(map[string]qwenAudioItemMeta, maxAudioItemBindings)
	}
	for len(p.audioItemOrder) >= maxAudioItemBindings {
		evict := p.audioItemOrder[0]
		p.audioItemOrder[0] = ""
		p.audioItemOrder = p.audioItemOrder[1:]
		delete(p.audioItemBindings, evict)
	}
	p.audioItemBindings[itemID] = meta
	p.audioItemOrder = append(p.audioItemOrder, itemID)
}

func (p *Provider) revokeAudioItemsLocked(revokedEpoch, invalidatedSeq uint64) {
	for id, meta := range p.audioItemBindings {
		if !meta.revoked && (meta.epoch <= revokedEpoch || meta.seq <= invalidatedSeq) {
			meta.revoked = true
			p.audioItemBindings[id] = meta
		}
	}
}

func (p *Provider) emitWarning(code, detail string) {
	p.mu.Lock()
	sid := p.policy.SessionID()
	ep := p.latestKnownEpoch
	if p.activeTurn != nil {
		ep = p.activeTurn.epoch
	}
	p.mu.Unlock()
	if sid == "" {
		return
	}
	p.emitBestEffort(realtime.Event{
		Kind:       realtime.EventWarning,
		SessionID:  sid,
		Epoch:      ep,
		ReasonCode: code,
		Text:       detail,
	})
}

func hasNonEmptyAudio(chunks [][]byte) bool {
	for _, ch := range chunks {
		if len(ch) > 0 {
			return true
		}
	}
	return false
}
