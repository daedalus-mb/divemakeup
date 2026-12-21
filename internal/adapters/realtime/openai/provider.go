// Package openai implements Dive Makeup's pure-Go, zero-MyGo real-time multimodal Tutor adapter
// for the official OpenAI Realtime WebSocket API (wss://api.openai.com/v1/realtime).
// It is strictly read-only: only the visual overlay annotate_screen tool is ever exposed.
package openai

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

const (
	AnnotateScreenToolName = "annotate_screen"
	DefaultVoice           = "alloy"
	InputSampleRateHz      = 24000
	OutputSampleRateHz     = 24000
	MaxImageBase64Bytes    = 512 * 1024
	DefaultReadLimitBytes  = int64(4 * 1024 * 1024)
	defaultDialTimeout     = 15 * time.Second
	defaultHandshakeTime   = 10 * time.Second
	defaultWriteTimeout    = 10 * time.Second
	maxAudioChunkBytes     = 9600 // 200ms @ 24kHz mono PCM16LE
	eventChannelSize       = 128
	maxResponseBindings    = 256
	maxAudioItemBindings   = 64
)

const defaultTutorInstructions = `You are Dive Makeup, a read-only real-time visual desktop tutor.
You see privacy-filtered screenshots and hear or read the user's question, and may ONLY guide with clear speech/text and visual screen overlays via the annotate_screen tool.
Never claim to click, type, press shortcuts, open apps, or execute system actions. If the user asks you to directly click, type, press shortcuts, open apps, or operate the computer while in Read-Only Tutor Mode, clearly explain that Read-Only Tutor Mode is active and guide them to switch to Controlled Execution Mode via the floating bar ••• menu (or the Control Center bottom-left mode pill).
Never claim that a red box, circle, arrow, or highlight is shown on screen unless you called annotate_screen in the current turn AND it returned ok: true.
When highlighting locations on screen, call annotate_screen using the exact observation_id provided in the user turn context and coordinates in frame_px or tile_norm_1000.
Keep explanations concise, calm, and direct.`

var (
	ErrProviderClosed      = errors.New("openai: provider is closed")
	ErrNotConnected        = errors.New("openai: provider is not connected")
	ErrAlreadyUsed         = errors.New("openai: provider is single-use; create a fresh instance to reconnect")
	ErrInvalidPolicy       = errors.New("openai: invalid or non-openai session policy")
	ErrDisallowedEndpoint  = errors.New("openai: endpoint is not an official verified OpenAI wss:// URL")
	ErrRedirectDisallowed  = errors.New("openai: HTTP redirects are forbidden on official WebSocket endpoints")
	ErrMissingSecretReader = errors.New("openai: SecretReader is required")
	ErrEpochRevoked        = errors.New("openai: turn epoch already revoked")
)

var _ realtime.Provider = (*Provider)(nil)

// Options configures a single-use OpenAI Realtime WebSocket Tutor provider.
type Options struct {
	Secrets           config.SecretReader
	Budget            *control.SessionBudget
	Voice             string
	Instructions      string
	LanguageDirective string
	ReadLimitBytes    int64
	DialTimeout       time.Duration
	HandshakeTimeout  time.Duration
	WriteTimeout      time.Duration
	// testDialURL is strictly for in-package httptest unit tests (never exported).
	testDialURL string
}

// turnBinding captures the immutable epoch, turn, and observation provenance for one submitted
// Realtime response so late frames after CancelTurn can NEVER be relabeled onto a newer turn (Astra R02).
type turnBinding struct {
	Epoch     uint64
	TurnID    string
	ObsID     string
	DispRv    uint64
	TgtRv     uint64
	TileID    string
	Revoked   bool
	Completed bool
}

// clientEventBinding correlates an outbound client event_id with its immutable turn provenance
// so late upstream error events (including cancel races) can NEVER terminate a newer turn (Astra R02/P1-2).
type clientEventBinding struct {
	Binding  *turnBinding
	IsCancel bool
}

// Provider implements realtime.Provider over OpenAI's GA Realtime WebSocket API.
type Provider struct {
	opts     Options
	budget   *control.SessionBudget
	events   chan realtime.Event
	eventsMu sync.Mutex
	closedEv bool

	mu                  sync.Mutex
	used                bool
	closed              bool
	connected           bool
	policy              config.SessionPolicy
	httpClient          *http.Client
	conn                *websocket.Conn
	connCancel          context.CancelFunc
	writeMu             sync.Mutex
	eventSeq            atomic.Uint64
	activeEpoch         uint64
	revokedEpoch        uint64
	activeTurnID        string
	pendingTurns        []*turnBinding
	pendingAudioCommits []*turnBinding
	audioItemBindings   map[string]*turnBinding
	audioItemOrder      []string
	respBindings        map[string]*turnBinding
	respOrder           []string
	clientEvents        map[string]clientEventBinding
	clientEventOrder    []string
	wg                  sync.WaitGroup
}

// NewProvider creates a single-use OpenAI Realtime WebSocket provider.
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
		opts.HandshakeTimeout = defaultHandshakeTime
	}
	if opts.WriteTimeout <= 0 {
		opts.WriteTimeout = defaultWriteTimeout
	}
	return &Provider{
		opts:              opts,
		budget:            opts.Budget,
		events:            make(chan realtime.Event, eventChannelSize),
		audioItemBindings: make(map[string]*turnBinding, maxAudioItemBindings),
		respBindings:      make(map[string]*turnBinding, 16),
		clientEvents:      make(map[string]clientEventBinding, 32),
	}, nil
}

func (p *Provider) SetBudget(b *control.SessionBudget) {
	p.mu.Lock()
	p.budget = b
	p.mu.Unlock()
}

func (p *Provider) Name() string { return "openai" }

func (p *Provider) Capabilities() realtime.ProviderCapabilities {
	return realtime.ProviderCapabilities{
		SupportsOnDemandTurnImage:     true,
		SupportsContinuousVideo:       false,
		SupportsAudioInput:            true,
		SupportsAudioOutput:           true,
		SupportsStructuredAnnotations: true,
		SupportsSessionResumption:     false,
		SupportsResponseCancel:        true,
		SupportsAudioTruncate:         false,
		SupportsTextTurn:              true,
		UserTranscriptCap:             realtime.UserTranscriptBatchFinal,
		MaxImageBase64Bytes:           MaxImageBase64Bytes,
		TargetMicSampleRate:           InputSampleRateHz,
		OutputSampleRate:              OutputSampleRateHz,
	}
}

func (p *Provider) Events() <-chan realtime.Event { return p.events }

func buildOfficialDialURL(policy config.SessionPolicy) (string, error) {
	if policy.Provider() != config.ProviderOpenAI {
		return "", fmt.Errorf("%w: provider mismatch", ErrInvalidPolicy)
	}
	model := strings.TrimSpace(policy.Model())
	if model == "" {
		return "", fmt.Errorf("%w: model is required", ErrInvalidPolicy)
	}
	ep := strings.TrimSpace(policy.Endpoint())
	if ep != config.EndpointOpenAIRealtime {
		return "", ErrDisallowedEndpoint
	}
	if err := config.VerifyOfficialWSSEndpoint(ep); err != nil {
		return "", fmt.Errorf("%w: %v", ErrDisallowedEndpoint, err)
	}
	u, err := url.Parse(ep)
	if err != nil {
		return "", ErrDisallowedEndpoint
	}
	q := u.Query()
	q.Set("model", model)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func buildAuthHeaders(apiKey []byte) (http.Header, error) {
	trimmed := bytes.TrimSpace(apiKey)
	if len(trimmed) == 0 {
		return nil, errors.New("openai: empty API key")
	}
	if bytes.ContainsAny(trimmed, "\r\n") {
		return nil, errors.New("openai: API key contains invalid header characters")
	}
	// OpenAI Realtime GA authenticates strictly via Bearer token without the deprecated OpenAI-Beta header (Astra R01).
	h := make(http.Header, 1)
	h.Set("Authorization", "Bearer "+string(trimmed))
	return h, nil
}

// Connect dials OpenAI Realtime, authenticates using SecretKeyOpenAIAPIKey (zeroed immediately),
// and completes the session.created -> session.update handshake.
func newHardenedHTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:           http.ProxyFromEnvironment,
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
			IdleConnTimeout: 30 * time.Second,
			MaxIdleConns:    2,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return ErrRedirectDisallowed
		},
	}
}

func (p *Provider) Connect(ctx context.Context, policy config.SessionPolicy) error {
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
	p.policy = policy
	p.activeEpoch = policy.Epoch()
	p.mu.Unlock()

	dialURL := p.opts.testDialURL
	if dialURL == "" {
		var err error
		dialURL, err = buildOfficialDialURL(policy)
		if err != nil {
			p.closeEvents()
			return err
		}
	}

	rawKey, err := p.opts.Secrets.Get(config.SecretKeyOpenAIAPIKey)
	if err != nil {
		p.closeEvents()
		return err
	}
	headers, hErr := buildAuthHeaders(rawKey)
	config.ZeroBytes(rawKey)
	if hErr != nil {
		p.closeEvents()
		return hErr
	}

	httpClient := newHardenedHTTPClient()

	dialCtx, dialCancel := context.WithTimeout(ctx, p.opts.DialTimeout)
	defer dialCancel()

	conn, resp, err := websocket.Dial(dialCtx, dialURL, &websocket.DialOptions{
		HTTPClient: httpClient,
		HTTPHeader: headers,
	})
	if err != nil {
		httpClient.CloseIdleConnections()
		p.closeEvents()
		if resp != nil {
			if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
				return fmt.Errorf("openai: provider unauthorized (%d)", resp.StatusCode)
			}
			return fmt.Errorf("openai: handshake rejected (%d)", resp.StatusCode)
		}
		return errors.New("openai: realtime websocket dial failed")
	}
	conn.SetReadLimit(p.opts.ReadLimitBytes)

	runCtx, runCancel := context.WithCancel(context.Background())
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		runCancel()
		_ = conn.CloseNow()
		httpClient.CloseIdleConnections()
		p.closeEvents()
		return ErrProviderClosed
	}
	p.httpClient = httpClient
	p.conn = conn
	p.connCancel = runCancel
	p.mu.Unlock()

	// Complete GA session.created -> session.update -> session.updated handshake before declaring connected (Astra R01).
	hsCtx, hsCancel := context.WithTimeout(ctx, p.opts.HandshakeTimeout)
	defer hsCancel()

	if err := p.waitForHandshakeEvent(hsCtx, conn, "session.created"); err != nil {
		runCancel()
		_ = conn.CloseNow()
		httpClient.CloseIdleConnections()
		p.closeEvents()
		return err
	}
	if err := p.sendSessionUpdate(hsCtx, policy.Model()); err != nil {
		runCancel()
		_ = conn.CloseNow()
		httpClient.CloseIdleConnections()
		p.closeEvents()
		return err
	}
	if err := p.waitForHandshakeEvent(hsCtx, conn, "session.updated"); err != nil {
		runCancel()
		_ = conn.CloseNow()
		httpClient.CloseIdleConnections()
		p.closeEvents()
		return err
	}

	p.mu.Lock()
	p.connected = true
	p.mu.Unlock()

	p.emit(realtime.Event{
		Kind:       realtime.EventSessionReady,
		SessionID:  policy.SessionID(),
		Epoch:      policy.Epoch(),
		ObservedAt: time.Now(),
	})

	p.wg.Add(1)
	go p.readLoop(runCtx, conn)
	return nil
}

func (p *Provider) waitForHandshakeEvent(ctx context.Context, conn *websocket.Conn, expectedType string) error {
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return fmt.Errorf("openai: closed before %s", expectedType)
		}
		var env struct {
			Type  string `json:"type"`
			Error *struct {
				Code string `json:"code"`
				Type string `json:"type"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &env) != nil {
			continue
		}
		switch env.Type {
		case expectedType:
			return nil
		case "error":
			if env.Error != nil && (strings.Contains(strings.ToLower(env.Error.Code), "auth") || strings.Contains(strings.ToLower(env.Error.Type), "auth")) {
				return errors.New("openai: provider unauthorized")
			}
			return fmt.Errorf("openai: server rejected %s", expectedType)
		}
	}
}

func (p *Provider) nextEventID() string {
	return fmt.Sprintf("evt_%d", p.eventSeq.Add(1))
}

func (p *Provider) trackClientEvent(eventID string, b *turnBinding, isCancel bool) {
	if eventID == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.clientEvents == nil {
		p.clientEvents = make(map[string]clientEventBinding, 32)
	}
	p.clientEvents[eventID] = clientEventBinding{Binding: b, IsCancel: isCancel}
	p.clientEventOrder = append(p.clientEventOrder, eventID)
	for len(p.clientEventOrder) > maxResponseBindings {
		evict := p.clientEventOrder[0]
		p.clientEventOrder = p.clientEventOrder[1:]
		delete(p.clientEvents, evict)
	}
}

func (p *Provider) sendJSON(ctx context.Context, v any) error {
	payload, err := json.Marshal(v)
	if err != nil {
		return err
	}
	p.mu.Lock()
	conn := p.conn
	closed := p.closed
	p.mu.Unlock()
	if closed || conn == nil {
		return ErrProviderClosed
	}
	wCtx, cancel := context.WithTimeout(ctx, p.opts.WriteTimeout)
	defer cancel()
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	return conn.Write(wCtx, websocket.MessageText, payload)
}

func (p *Provider) sendSessionUpdate(ctx context.Context, model string) error {
	voice := strings.TrimSpace(p.opts.Voice)
	if voice == "" {
		voice = DefaultVoice
	}
	inst := strings.TrimSpace(p.opts.Instructions)
	if inst == "" {
		inst = defaultTutorInstructions
	}
	if dir := strings.TrimSpace(p.opts.LanguageDirective); dir != "" {
		inst = inst + "\n\n" + dir
	}
	// OpenAI Realtime GA session.update schema (Astra R01):
	// type="realtime", output_modalities=["audio"] (streams both output_audio and output_audio_transcript),
	// nested audio.input/output format objects with 24kHz audio/pcm and turn_detection=null (PTT).
	sessionObj := map[string]any{
		"type":              "realtime",
		"output_modalities": []string{"audio"},
		"instructions":      inst,
		"audio": map[string]any{
			"input": map[string]any{
				"format": map[string]any{
					"type": "audio/pcm",
					"rate": InputSampleRateHz,
				},
				"transcription": map[string]any{
					"model": "gpt-4o-mini-transcribe",
				},
				"turn_detection": nil,
			},
			"output": map[string]any{
				"format": map[string]any{
					"type": "audio/pcm",
					"rate": OutputSampleRateHz,
				},
				"voice": voice,
			},
		},
		"tool_choice": "auto",
		"tools": []map[string]any{
			{
				"type":        "function",
				"name":        AnnotateScreenToolName,
				"description": "Draw read-only visual highlights (circle, rect, line, polyline, arc, label, platter, pointer, clear) on the user's screen overlay.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"observation_id": map[string]any{"type": "string"},
						"space":          map[string]any{"type": "string", "enum": []string{string(dsl.SpaceFramePx), string(dsl.SpaceTileNorm)}},
						"tile_id":        map[string]any{"type": "string"},
						"annotations": map[string]any{
							"type": "array",
							"items": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"op":          map[string]any{"type": "string", "enum": []string{"circle", "rect", "line", "polyline", "arc", "label", "platter", "pointer", "clear"}},
									"id":          map[string]any{"type": "string"},
									"points":      map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "number"}, "y": map[string]any{"type": "number"}}, "required": []string{"x", "y"}}},
									"radius":      map[string]any{"type": "number"},
									"start_angle": map[string]any{"type": "number"},
									"end_angle":   map[string]any{"type": "number"},
									"color":       map[string]any{"type": "string"},
									"text":        map[string]any{"type": "string"},
								},
								"required": []string{"op"},
							},
						},
					},
					"required": []string{"observation_id", "space", "annotations"},
				},
			},
		},
	}
	if m := strings.TrimSpace(model); m != "" {
		sessionObj["model"] = m
	}
	req := map[string]any{
		"event_id": p.nextEventID(),
		"type":     "session.update",
		"session":  sessionObj,
	}
	return p.sendJSON(ctx, req)
}

// SubmitTurn transmits optional screenshot + text and/or PCM16 audio and requests a model response.
func (p *Provider) SubmitTurn(ctx context.Context, in realtime.TurnInput) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return ErrProviderClosed
	}
	if !p.connected {
		p.mu.Unlock()
		return ErrNotConnected
	}
	if in.Epoch <= p.revokedEpoch {
		p.mu.Unlock()
		return ErrEpochRevoked
	}
	binding := &turnBinding{
		Epoch:  in.Epoch,
		TurnID: in.TurnID,
	}
	if in.Observation != nil {
		binding.ObsID = in.Observation.ObservationID
		binding.DispRv = in.Observation.DisplayRevision
		binding.TgtRv = in.Observation.TargetRevision
		if len(in.Observation.Layout.Tiles) > 0 {
			binding.TileID = in.Observation.Layout.Tiles[0].DisplayID
		}
	}
	p.activeEpoch = in.Epoch
	p.activeTurnID = in.TurnID
	p.mu.Unlock()

	var contentParts []map[string]any
	promptText := strings.TrimSpace(in.Text)
	if in.Observation != nil {
		meta := fmt.Sprintf("[Screen observation_id=%s size=%.0fx%.0f", in.Observation.ObservationID, in.Observation.Layout.EncodedSize.Width, in.Observation.Layout.EncodedSize.Height)
		if len(in.Observation.Layout.Tiles) > 0 {
			meta += fmt.Sprintf(" tile_id=%s", in.Observation.Layout.Tiles[0].DisplayID)
		}
		meta += "]"
		if promptText != "" {
			promptText = meta + "\n" + promptText
		} else {
			promptText = meta
		}
	}
	if promptText != "" {
		contentParts = append(contentParts, map[string]any{
			"type": "input_text",
			"text": promptText,
		})
	}
	if in.Observation != nil && len(in.Observation.EncodedJPEG) > 0 {
		b64 := base64.StdEncoding.EncodeToString(in.Observation.EncodedJPEG)
		if len(b64) <= MaxImageBase64Bytes {
			contentParts = append(contentParts, map[string]any{
				"type":      "input_image",
				"image_url": "data:image/jpeg;base64," + b64,
			})
		}
	}
	if len(contentParts) > 0 {
		evtID := p.nextEventID()
		p.trackClientEvent(evtID, binding, false)
		if err := p.sendJSON(ctx, map[string]any{
			"event_id": evtID,
			"type":     "conversation.item.create",
			"item": map[string]any{
				"type":    "message",
				"role":    "user",
				"content": contentParts,
			},
		}); err != nil {
			return err
		}
	}

	hasAudio := false
	for _, chunk := range in.AudioPCM16 {
		if len(chunk) == 0 {
			continue
		}
		hasAudio = true
		for off := 0; off < len(chunk); off += maxAudioChunkBytes {
			end := off + maxAudioChunkBytes
			if end > len(chunk) {
				end = len(chunk)
			}
			evtID := p.nextEventID()
			p.trackClientEvent(evtID, binding, false)
			if err := p.sendJSON(ctx, map[string]any{
				"event_id": evtID,
				"type":     "input_audio_buffer.append",
				"audio":    base64.StdEncoding.EncodeToString(chunk[off:end]),
			}); err != nil {
				return err
			}
		}
	}
	if hasAudio {
		p.mu.Lock()
		if p.closed {
			p.mu.Unlock()
			return ErrProviderClosed
		}
		if in.Epoch <= p.revokedEpoch {
			p.mu.Unlock()
			return ErrEpochRevoked
		}
		p.pendingAudioCommits = append(p.pendingAudioCommits, binding)
		p.mu.Unlock()

		evtID := p.nextEventID()
		p.trackClientEvent(evtID, binding, false)
		if err := p.sendJSON(ctx, map[string]any{
			"event_id": evtID,
			"type":     "input_audio_buffer.commit",
		}); err != nil {
			p.mu.Lock()
			for i, pending := range p.pendingAudioCommits {
				if pending == binding {
					p.pendingAudioCommits = append(p.pendingAudioCommits[:i], p.pendingAudioCommits[i+1:]...)
					break
				}
			}
			p.mu.Unlock()
			return err
		}
	}

	// Register immutable turn binding BEFORE sending response.create so response.created can match it
	// deterministically (by echoed metadata.dive_turn_id or FIFO), rolling back on write failure (Astra R02).
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return ErrProviderClosed
	}
	if in.Epoch <= p.revokedEpoch {
		p.mu.Unlock()
		return ErrEpochRevoked
	}
	p.pendingTurns = append(p.pendingTurns, binding)
	p.mu.Unlock()

	respEvtID := p.nextEventID()
	p.trackClientEvent(respEvtID, binding, false)
	err := p.sendJSON(ctx, map[string]any{
		"event_id": respEvtID,
		"type":     "response.create",
		"response": map[string]any{
			"output_modalities": []string{"audio"},
			"metadata": map[string]any{
				"dive_turn_id": in.TurnID,
			},
		},
	})
	if err != nil {
		p.mu.Lock()
		for i, pending := range p.pendingTurns {
			if pending == binding {
				p.pendingTurns = append(p.pendingTurns[:i], p.pendingTurns[i+1:]...)
				break
			}
		}
		p.mu.Unlock()
		return err
	}
	return nil
}

// CancelTurn advances the revoked epoch fence, permanently revokes all pending/bound responses
// at or below prevEpoch, and requests upstream response cancellation (Astra R02).
func (p *Provider) CancelTurn(ctx context.Context, prevEpoch, newEpoch uint64) error {
	p.mu.Lock()
	if prevEpoch > p.revokedEpoch {
		p.revokedEpoch = prevEpoch
	}
	if p.activeEpoch <= p.revokedEpoch {
		p.activeTurnID = ""
	}
	if newEpoch > p.activeEpoch {
		p.activeEpoch = newEpoch
	}
	for _, pending := range p.pendingTurns {
		if pending.Epoch <= p.revokedEpoch {
			pending.Revoked = true
		}
	}
	for _, pending := range p.pendingAudioCommits {
		if pending.Epoch <= p.revokedEpoch {
			pending.Revoked = true
		}
	}
	for _, id := range p.audioItemOrder {
		if b := p.audioItemBindings[id]; b != nil && b.Epoch <= p.revokedEpoch {
			b.Revoked = true
		}
	}
	var cancelRespID string
	for _, id := range p.respOrder {
		b := p.respBindings[id]
		if b != nil && b.Epoch <= p.revokedEpoch {
			if !b.Revoked && !b.Completed {
				cancelRespID = id
			}
			b.Revoked = true
		}
	}
	connected := p.connected && !p.closed
	p.mu.Unlock()
	if !connected {
		return nil
	}
	cancelEvtID := p.nextEventID()
	p.trackClientEvent(cancelEvtID, nil, true)
	cancelPayload := map[string]any{
		"event_id": cancelEvtID,
		"type":     "response.cancel",
	}
	if cancelRespID != "" {
		cancelPayload["response_id"] = cancelRespID
	}
	_ = p.sendJSON(ctx, cancelPayload)
	clearEvtID := p.nextEventID()
	p.trackClientEvent(clearEvtID, nil, true)
	_ = p.sendJSON(ctx, map[string]any{
		"event_id": clearEvtID,
		"type":     "input_audio_buffer.clear",
	})
	return nil
}

// Close shuts down the WebSocket connection cleanly and waits for the read goroutine to exit.
func (p *Provider) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.connected = false
	cancel := p.connCancel
	conn := p.conn
	httpClient := p.httpClient
	p.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if conn != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "bye")
	}
	if httpClient != nil {
		httpClient.CloseIdleConnections()
	}
	p.wg.Wait()
	p.closeEvents()
	return nil
}

func (p *Provider) readLoop(ctx context.Context, conn *websocket.Conn) {
	defer p.wg.Done()
	defer p.closeEvents()

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			p.mu.Lock()
			closed := p.closed
			sid := p.policy.SessionID()
			ep := p.activeEpoch
			p.mu.Unlock()
			if !closed {
				p.emit(realtime.Event{
					Kind:       realtime.EventDisconnected,
					SessionID:  sid,
					Epoch:      ep,
					ObservedAt: time.Now(),
					Err:        errors.New("openai: realtime connection closed"),
				})
			}
			return
		}
		p.handleServerFrame(ctx, data)
	}
}

type serverMessage struct {
	Type       string `json:"type"`
	ItemID     string `json:"item_id"`
	ResponseID string `json:"response_id"`
	Delta      string `json:"delta"`
	Text       string `json:"text"`
	Transcript string `json:"transcript"`
	Name       string `json:"name"`
	CallID     string `json:"call_id"`
	Arguments  string `json:"arguments"`
	Item       *struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Role string `json:"role"`
	} `json:"item"`
	Response *struct {
		ID            string            `json:"id"`
		Status        string            `json:"status"`
		Metadata      map[string]string `json:"metadata"`
		StatusDetails *struct {
			Type   string `json:"type"`
			Reason string `json:"reason"`
			Error  *struct {
				Type string `json:"type"`
				Code string `json:"code"`
			} `json:"error"`
		} `json:"status_details"`
		Usage *struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
	} `json:"response"`
	Error *struct {
		Code    string `json:"code"`
		Type    string `json:"type"`
		EventID string `json:"event_id"`
	} `json:"error"`
}

func (p *Provider) bindResponseCreated(respID string, meta map[string]string) {
	respID = strings.TrimSpace(respID)
	if respID == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.respBindings[respID]; exists {
		return
	}
	var chosen *turnBinding
	if turnHint := strings.TrimSpace(meta["dive_turn_id"]); turnHint != "" {
		for i, pending := range p.pendingTurns {
			if pending.TurnID == turnHint {
				chosen = pending
				p.pendingTurns = append(p.pendingTurns[:i], p.pendingTurns[i+1:]...)
				break
			}
		}
	}
	if chosen == nil && len(p.pendingTurns) > 0 {
		chosen = p.pendingTurns[0]
		p.pendingTurns = p.pendingTurns[1:]
	}
	if chosen == nil {
		// Unsolicited or orphan response_id: install permanent revoked tombstone so it can NEVER
		// borrow a future turn's epoch or TurnID (Astra R02).
		chosen = &turnBinding{Revoked: true}
	} else if chosen.Epoch <= p.revokedEpoch {
		chosen.Revoked = true
	}
	p.respBindings[respID] = chosen
	p.respOrder = append(p.respOrder, respID)
	for len(p.respOrder) > maxResponseBindings {
		evict := p.respOrder[0]
		p.respOrder = p.respOrder[1:]
		delete(p.respBindings, evict)
	}
}

// lookupBindingForDone settles response.done exactly once per response_id, returning BOTH
// the immutable original binding (even if revoked, so billed Usage settles idempotently; Astra P2-1)
// and live==true strictly when the turn is still active & non-revoked.
func (p *Provider) lookupBindingForDone(respID string) (binding turnBinding, sid string, found bool, live bool) {
	respID = strings.TrimSpace(respID)
	if respID == "" {
		return turnBinding{}, "", false, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	b, ok := p.respBindings[respID]
	if !ok || b == nil || b.Completed || b.Epoch == 0 {
		return turnBinding{}, "", false, false
	}
	snap := *b
	b.Completed = true
	isLive := !snap.Revoked && snap.Epoch > p.revokedEpoch
	return snap, p.policy.SessionID(), true, isLive
}

// resolveErrorBinding maps an upstream error event to its exact originating turn via error.event_id
// (ignoring cancel races and stale/revoked turns so late errors NEVER kill a newer turn; Astra R02/P1-2).
func (p *Provider) resolveErrorBinding(clientEventID string) (turnBinding, string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	sid := p.policy.SessionID()
	if clientEventID != "" {
		cb, ok := p.clientEvents[clientEventID]
		if !ok || cb.IsCancel || cb.Binding == nil {
			return turnBinding{}, "", false
		}
		b := cb.Binding
		if b.Revoked || b.Completed || b.Epoch == 0 || b.Epoch <= p.revokedEpoch {
			return turnBinding{}, "", false
		}
		return *b, sid, true
	}
	for i := len(p.respOrder) - 1; i >= 0; i-- {
		b := p.respBindings[p.respOrder[i]]
		if b != nil && !b.Revoked && !b.Completed && b.Epoch > p.revokedEpoch {
			return *b, sid, true
		}
	}
	for i := len(p.pendingTurns) - 1; i >= 0; i-- {
		b := p.pendingTurns[i]
		if b != nil && !b.Revoked && !b.Completed && b.Epoch > p.revokedEpoch {
			return *b, sid, true
		}
	}
	return turnBinding{}, "", false
}

// lookupResponseBinding resolves the immutable provenance bound to respID.
// Returns (binding, sid, true) strictly if respID was bound to a live, non-revoked, non-completed turn.
// NEVER falls back to current activeEpoch/activeTurnID (Astra R02).
func (p *Provider) lookupResponseBinding(respID string, markComplete bool) (turnBinding, string, bool) {
	respID = strings.TrimSpace(respID)
	if respID == "" {
		return turnBinding{}, "", false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	b, ok := p.respBindings[respID]
	if !ok || b == nil {
		return turnBinding{}, "", false
	}
	if b.Revoked || b.Completed || b.Epoch == 0 || b.Epoch <= p.revokedEpoch {
		return turnBinding{}, "", false
	}
	snap := *b
	if markComplete {
		b.Completed = true
	}
	return snap, p.policy.SessionID(), true
}

func (p *Provider) recordAudioItemLocked(itemID string, b *turnBinding) {
	if p.audioItemBindings == nil {
		p.audioItemBindings = make(map[string]*turnBinding, maxAudioItemBindings)
	}
	p.audioItemBindings[itemID] = b
	p.audioItemOrder = append(p.audioItemOrder, itemID)
	for len(p.audioItemOrder) > maxAudioItemBindings {
		evict := p.audioItemOrder[0]
		p.audioItemOrder[0] = ""
		p.audioItemOrder = p.audioItemOrder[1:]
		delete(p.audioItemBindings, evict)
	}
}

func (p *Provider) bindAudioItemCommitted(itemID string) {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.audioItemBindings[itemID]; exists {
		return
	}
	var chosen *turnBinding
	if len(p.pendingAudioCommits) > 0 {
		chosen = p.pendingAudioCommits[0]
		p.pendingAudioCommits = p.pendingAudioCommits[1:]
		if chosen.Epoch <= p.revokedEpoch {
			chosen.Revoked = true
		}
	} else {
		// Unsolicited or orphan commit: install permanent revoked tombstone so it can never borrow a future turn.
		chosen = &turnBinding{Revoked: true}
	}
	p.recordAudioItemLocked(itemID, chosen)
}

func (p *Provider) bindConversationItemCreated(itemID, role, itemType string) {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return
	}
	if role != "" && role != "user" {
		return
	}
	if itemType != "" && itemType != "message" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.audioItemBindings[itemID]; exists {
		return
	}
	// After any cancellation, rely strictly on input_audio_buffer.committed FIFO correlation
	// so a late conversation.item.created from a cancelled turn cannot bind onto a newer turn.
	if p.revokedEpoch > 0 || !p.connected || p.closed {
		return
	}
	var chosen *turnBinding
	for i := len(p.pendingTurns) - 1; i >= 0; i-- {
		b := p.pendingTurns[i]
		if b != nil && !b.Revoked && !b.Completed && b.Epoch > p.revokedEpoch {
			chosen = b
			break
		}
	}
	if chosen == nil {
		for i := len(p.respOrder) - 1; i >= 0; i-- {
			b := p.respBindings[p.respOrder[i]]
			if b != nil && !b.Revoked && !b.Completed && b.Epoch > p.revokedEpoch {
				chosen = b
				break
			}
		}
	}
	if chosen == nil && p.activeTurnID != "" && p.activeEpoch > p.revokedEpoch {
		chosen = &turnBinding{Epoch: p.activeEpoch, TurnID: p.activeTurnID}
	}
	if chosen != nil {
		p.recordAudioItemLocked(itemID, chosen)
	}
}

func (p *Provider) lookupAudioItemBinding(itemID string) (binding turnBinding, sid string, found bool, allowed bool) {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return turnBinding{}, "", false, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	b, ok := p.audioItemBindings[itemID]
	if !ok || b == nil {
		return turnBinding{}, "", false, false
	}
	if !p.connected || p.closed || b.Revoked || b.Epoch == 0 || b.Epoch <= p.revokedEpoch {
		return turnBinding{}, "", true, false
	}
	return *b, p.policy.SessionID(), true, true
}

func (p *Provider) hasRevokedEpoch() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.revokedEpoch > 0
}

func (p *Provider) lookupUserTranscriptBinding() (turnBinding, string, string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.connected || p.closed {
		return turnBinding{}, "", "", false
	}
	sid := p.policy.SessionID()
	for i := len(p.pendingTurns) - 1; i >= 0; i-- {
		b := p.pendingTurns[i]
		if b != nil && !b.Revoked && !b.Completed && b.Epoch > p.revokedEpoch {
			return *b, "", sid, true
		}
	}
	for i := len(p.respOrder) - 1; i >= 0; i-- {
		id := p.respOrder[i]
		b := p.respBindings[id]
		if b != nil && !b.Revoked && !b.Completed && b.Epoch > p.revokedEpoch {
			return *b, id, sid, true
		}
	}
	if p.activeTurnID != "" && p.activeEpoch > p.revokedEpoch {
		for _, b := range p.pendingTurns {
			if b != nil && b.Revoked && b.TurnID == p.activeTurnID {
				return turnBinding{}, "", "", false
			}
		}
		for _, b := range p.respBindings {
			if b != nil && b.Revoked && b.TurnID == p.activeTurnID {
				return turnBinding{}, "", "", false
			}
		}
		return turnBinding{Epoch: p.activeEpoch, TurnID: p.activeTurnID}, "", sid, true
	}
	return turnBinding{}, "", "", false
}

func (p *Provider) handleServerFrame(ctx context.Context, data []byte) {
	var msg serverMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		return
	}

	if msg.Type == "response.created" {
		if msg.Response != nil {
			p.bindResponseCreated(msg.Response.ID, msg.Response.Metadata)
		}
		return
	}

	respID := strings.TrimSpace(msg.ResponseID)
	if respID == "" && msg.Response != nil {
		respID = strings.TrimSpace(msg.Response.ID)
	}

	switch msg.Type {
	case "input_audio_buffer.committed":
		itemID := strings.TrimSpace(msg.ItemID)
		if itemID == "" && msg.Item != nil {
			itemID = strings.TrimSpace(msg.Item.ID)
		}
		p.bindAudioItemCommitted(itemID)
	case "conversation.item.created":
		if msg.Item != nil {
			p.bindConversationItemCreated(msg.Item.ID, strings.TrimSpace(msg.Item.Role), strings.TrimSpace(msg.Item.Type))
		}
	// OpenAI Realtime GA output audio & transcript events (Astra R01).
	case "conversation.item.input_audio_transcription.completed":
		if strings.TrimSpace(msg.Transcript) == "" {
			return
		}
		itemID := strings.TrimSpace(msg.ItemID)
		if itemID == "" && msg.Item != nil {
			itemID = strings.TrimSpace(msg.Item.ID)
		}
		var (
			b   turnBinding
			rid string
			sid string
			ok  bool
		)
		if itemID != "" {
			var found bool
			b, sid, found, ok = p.lookupAudioItemBinding(itemID)
			if found {
				if !ok {
					return
				}
				rid = respID
			} else if respID != "" {
				b, sid, ok = p.lookupResponseBinding(respID, false)
				rid = respID
			} else if p.hasRevokedEpoch() {
				// Unknown item_id after a turn cancellation cannot be safely attributed to the active turn.
				return
			} else {
				b, rid, sid, ok = p.lookupUserTranscriptBinding()
			}
		} else if respID != "" {
			b, sid, ok = p.lookupResponseBinding(respID, false)
			rid = respID
		} else {
			b, rid, sid, ok = p.lookupUserTranscriptBinding()
		}
		if !ok {
			return
		}
		p.emit(realtime.Event{
			Kind:       realtime.EventUserTranscript,
			SessionID:  sid,
			Epoch:      b.Epoch,
			TurnID:     b.TurnID,
			ResponseID: rid,
			ObservedAt: time.Now(),
			Text:       msg.Transcript,
		})
	case "response.output_audio.delta":
		b, sid, ok := p.lookupResponseBinding(respID, false)
		if !ok || msg.Delta == "" {
			return
		}
		pcm, err := base64.StdEncoding.DecodeString(msg.Delta)
		if err != nil || len(pcm) == 0 {
			return
		}
		p.emit(realtime.Event{
			Kind:       realtime.EventAudioDelta,
			SessionID:  sid,
			Epoch:      b.Epoch,
			TurnID:     b.TurnID,
			ResponseID: respID,
			ObservedAt: time.Now(),
			AudioPCM16: pcm,
		})
	case "response.output_audio.done":
		b, sid, ok := p.lookupResponseBinding(respID, false)
		if !ok {
			return
		}
		p.emit(realtime.Event{
			Kind:       realtime.EventAudioDone,
			SessionID:  sid,
			Epoch:      b.Epoch,
			TurnID:     b.TurnID,
			ResponseID: respID,
			ObservedAt: time.Now(),
		})
	case "response.output_audio_transcript.delta", "response.output_text.delta":
		b, sid, ok := p.lookupResponseBinding(respID, false)
		if !ok || msg.Delta == "" {
			return
		}
		p.emit(realtime.Event{
			Kind:       realtime.EventTranscriptDelta,
			SessionID:  sid,
			Epoch:      b.Epoch,
			TurnID:     b.TurnID,
			ResponseID: respID,
			ObservedAt: time.Now(),
			Text:       msg.Delta,
		})
	case "response.output_audio_transcript.done", "response.output_text.done":
		b, sid, ok := p.lookupResponseBinding(respID, false)
		if !ok {
			return
		}
		txt := msg.Transcript
		if txt == "" {
			txt = msg.Text
		}
		p.emit(realtime.Event{
			Kind:       realtime.EventTranscriptDone,
			SessionID:  sid,
			Epoch:      b.Epoch,
			TurnID:     b.TurnID,
			ResponseID: respID,
			ObservedAt: time.Now(),
			Text:       txt,
		})
	case "response.function_call_arguments.done":
		b, sid, ok := p.lookupResponseBinding(respID, false)
		if !ok || msg.Name != AnnotateScreenToolName {
			return
		}
		env, cmds, err := parseAnnotateToolArgs(msg.Arguments, sid, b.Epoch, b.TurnID, b.ObsID, b.DispRv, b.TgtRv, b.TileID)
		output := `{"ok":true}`
		if err != nil {
			output = `{"ok":false,"error":"invalid_annotations"}`
		} else if len(cmds) > 0 {
			p.emit(realtime.Event{
				Kind:          realtime.EventAnnotationBatch,
				SessionID:     sid,
				Epoch:         b.Epoch,
				TurnID:        b.TurnID,
				ResponseID:    respID,
				ToolCallID:    msg.CallID,
				ObservedAt:    time.Now(),
				AnnotationEnv: env,
				Annotations:   cmds,
			})
		}
		if msg.CallID != "" {
			_ = p.sendJSON(ctx, map[string]any{
				"event_id": p.nextEventID(),
				"type":     "conversation.item.create",
				"item": map[string]any{
					"type":    "function_call_output",
					"call_id": msg.CallID,
					"output":  output,
				},
			})
		}
	case "response.done":
		b, sid, found, live := p.lookupBindingForDone(respID)
		if !found {
			return
		}
		// Always emit idempotent Usage settlement under original (b.Epoch, b.TurnID, respID)
		// even for cancelled responses so billed tokens are never dropped (Astra P2-1).
		if msg.Response != nil && msg.Response.Usage != nil && (msg.Response.Usage.InputTokens > 0 || msg.Response.Usage.OutputTokens > 0) {
			inTok := msg.Response.Usage.InputTokens
			outTok := msg.Response.Usage.OutputTokens
			estUSD := float64(inTok)*0.000005 + float64(outTok)*0.000020
			p.emit(realtime.Event{
				Kind:       realtime.EventUsage,
				SessionID:  sid,
				Epoch:      b.Epoch,
				TurnID:     b.TurnID,
				ResponseID: respID,
				ObservedAt: time.Now(),
				Usage: &realtime.UsageDelta{
					ResponseID:       respID,
					InputTokens:      inTok,
					OutputTokens:     outTok,
					ConfirmedCostUSD: estUSD,
					CostEstimated:    true,
				},
			})
		}
		// Isolate revoked/stale turns from terminating or altering the active turn.
		if !live {
			return
		}
		// Inspect GA response.status & status_details so failed/incomplete responses surface cleanly (Astra R01/P2-2).
		status := ""
		if msg.Response != nil {
			status = strings.ToLower(strings.TrimSpace(msg.Response.Status))
		}
		switch status {
		case "failed":
			reason := "response_failed"
			if msg.Response != nil && msg.Response.StatusDetails != nil {
				if msg.Response.StatusDetails.Error != nil && msg.Response.StatusDetails.Error.Code != "" {
					reason = msg.Response.StatusDetails.Error.Code
				} else if msg.Response.StatusDetails.Reason != "" {
					reason = msg.Response.StatusDetails.Reason
				}
			}
			errMsg := errors.New("openai: realtime response failed")
			if strings.Contains(strings.ToLower(reason), "auth") || strings.Contains(strings.ToLower(reason), "key") {
				errMsg = errors.New("openai: provider unauthorized")
			} else if strings.Contains(strings.ToLower(reason), "rate") || strings.Contains(strings.ToLower(reason), "quota") {
				errMsg = errors.New("openai: upstream rate limited (429)")
			}
			p.emit(realtime.Event{
				Kind:       realtime.EventError,
				SessionID:  sid,
				Epoch:      b.Epoch,
				TurnID:     b.TurnID,
				ResponseID: respID,
				ObservedAt: time.Now(),
				ReasonCode: reason,
				Err:        errMsg,
			})
			return
		case "cancelled":
			return
		case "incomplete":
			reason := "incomplete"
			if msg.Response != nil && msg.Response.StatusDetails != nil && msg.Response.StatusDetails.Reason != "" {
				reason = msg.Response.StatusDetails.Reason
			}
			p.emit(realtime.Event{
				Kind:       realtime.EventWarning,
				SessionID:  sid,
				Epoch:      b.Epoch,
				TurnID:     b.TurnID,
				ResponseID: respID,
				ObservedAt: time.Now(),
				ReasonCode: "response_incomplete:" + reason,
			})
		}
		p.emit(realtime.Event{
			Kind:       realtime.EventTurnComplete,
			SessionID:  sid,
			Epoch:      b.Epoch,
			TurnID:     b.TurnID,
			ResponseID: respID,
			ObservedAt: time.Now(),
		})
	case "error":
		reason := "upstream_error"
		clientEvtID := ""
		if msg.Error != nil {
			if msg.Error.Code != "" {
				reason = msg.Error.Code
			}
			clientEvtID = strings.TrimSpace(msg.Error.EventID)
		}
		// Benign cancel races (e.g. response.cancel arriving after server finished) must not fail active turns.
		lowerReason := strings.ToLower(reason)
		if lowerReason == "response_cancel_not_active" || lowerReason == "invalid_response_cancel" {
			return
		}
		b, sid, ok := p.resolveErrorBinding(clientEvtID)
		if !ok {
			return
		}
		errMsg := errors.New("openai: realtime upstream error")
		if strings.Contains(lowerReason, "auth") || strings.Contains(lowerReason, "key") {
			errMsg = errors.New("openai: provider unauthorized")
		} else if strings.Contains(lowerReason, "rate") || strings.Contains(lowerReason, "429") {
			errMsg = errors.New("openai: upstream rate limited (429)")
		}
		p.emit(realtime.Event{
			Kind:       realtime.EventError,
			SessionID:  sid,
			Epoch:      b.Epoch,
			TurnID:     b.TurnID,
			ObservedAt: time.Now(),
			ReasonCode: reason,
			Err:        errMsg,
		})
	}
}

type rawAnnotateArgs struct {
	ObservationID string `json:"observation_id"`
	Space         string `json:"space"`
	TileID        string `json:"tile_id"`
	Annotations   []struct {
		Op         string         `json:"op"`
		ID         string         `json:"id"`
		Points     []domain.Point `json:"points"`
		Radius     float64        `json:"radius"`
		StartAngle float64        `json:"start_angle"`
		EndAngle   float64        `json:"end_angle"`
		Color      string         `json:"color"`
		Text       string         `json:"text"`
	} `json:"annotations"`
}

func parseAnnotateToolArgs(rawJSON, sid string, ep uint64, turnID, fallbackObsID string, dispRv, tgtRv uint64, fallbackTileID string) (dsl.AnnotationEnvelope, []dsl.AnnotationCommand, error) {
	if len(rawJSON) > 64*1024 {
		return dsl.AnnotationEnvelope{}, nil, errors.New("openai: annotation arguments too large")
	}
	var parsed rawAnnotateArgs
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		return dsl.AnnotationEnvelope{}, nil, err
	}
	obsID := strings.TrimSpace(parsed.ObservationID)
	if obsID == "" {
		obsID = fallbackObsID
	}
	space := dsl.CoordSpace(strings.TrimSpace(parsed.Space))
	if space == "" {
		space = dsl.SpaceFramePx
	}
	tileID := strings.TrimSpace(parsed.TileID)
	if tileID == "" {
		tileID = fallbackTileID
	}
	env := dsl.AnnotationEnvelope{
		SessionID:       sid,
		Epoch:           ep,
		TurnID:          turnID,
		ObservationID:   obsID,
		DisplayRevision: dispRv,
		TargetRevision:  tgtRv,
		TileID:          tileID,
		Space:           space,
	}
	if err := env.Validate(); err != nil {
		return dsl.AnnotationEnvelope{}, nil, err
	}
	cmds := make([]dsl.AnnotationCommand, 0, len(parsed.Annotations))
	for _, a := range parsed.Annotations {
		cmd := dsl.AnnotationCommand{
			Op:         dsl.AnnotationOp(strings.ToLower(strings.TrimSpace(a.Op))),
			ID:         a.ID,
			Points:     a.Points,
			Radius:     a.Radius,
			StartAngle: a.StartAngle,
			EndAngle:   a.EndAngle,
			Color:      a.Color,
			Text:       a.Text,
		}
		valid, err := dsl.ValidateAnnotation(cmd)
		if err != nil {
			continue
		}
		cmds = append(cmds, valid)
		if len(cmds) >= dsl.MaxBatchAnnotations {
			break
		}
	}
	return env, cmds, nil
}

func (p *Provider) emit(ev realtime.Event) {
	p.eventsMu.Lock()
	defer p.eventsMu.Unlock()
	if p.closedEv {
		return
	}
	select {
	case p.events <- ev:
	default:
	}
}

func (p *Provider) closeEvents() {
	p.eventsMu.Lock()
	defer p.eventsMu.Unlock()
	if !p.closedEv {
		p.closedEv = true
		close(p.events)
	}
}
