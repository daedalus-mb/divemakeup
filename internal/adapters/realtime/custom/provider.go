// Package custom implements Dive Makeup's pure-Go, zero-MyGo multimodal Tutor adapter for
// user-defined OpenAI-compatible (/chat/completions) and Anthropic-compatible (/messages)
// endpoints (including OpenAI, Claude, DeepSeek, OpenRouter, and local Ollama / LM Studio).
// It declares honest screenshot+text capabilities (never faking realtime audio) and enforces
// HTTPS for remote hosts (plain HTTP allowed strictly on loopback 127.0.0.1/localhost/::1).
package custom

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
	"github.com/web-casa/divemakeup/internal/media/speech"
)

const (
	MaxImageBase64Bytes    = 1024 * 1024
	maxResponseBodyBytes   = 2 * 1024 * 1024
	defaultTurnTimeout     = 45 * time.Second
	defaultProbeTimeout    = 10 * time.Second
	maxHistoryTurns        = 12
	historyPruneBatchTurns = 6
	maxHistoryBytes        = 64 * 1024
	eventChannelSize       = 64
	anthropicAPIVersion    = "2023-06-01"
	annotationFenceOpen    = "```dive-annotations"
	annotationFenceClose   = "```"
	defaultMaxReplyTokens  = 1024
)

const defaultTutorSystemPrompt = `You are Dive Makeup, a read-only visual desktop tutor.
You see privacy-filtered screenshots and answer the user's question concisely and clearly.
Never claim to click, type, or perform OS actions yourself.
When you want to highlight elements on screen, append a fenced JSON block using the exact observation_id from the prompt:
` + "```dive-annotations" + `
{"observation_id":"<id>","space":"frame_px","annotations":[{"op":"circle","points":[{"x":320,"y":180}],"radius":28,"color":"#3566F0"}]}
` + "```" + `
Valid ops: circle, rect, line, polyline, arc, label, platter, pointer, clear.`

var (
	ErrProviderClosed         = errors.New("custom: provider is closed")
	ErrNotConnected           = errors.New("custom: provider is not connected")
	ErrAlreadyUsed            = errors.New("custom: provider is single-use; create a fresh instance to reconnect")
	ErrInvalidPolicy          = errors.New("custom: invalid or non-custom session policy")
	ErrRedirectDisallowed     = errors.New("custom: HTTP redirects are forbidden for API requests")
	ErrMissingSecretReader    = errors.New("custom: SecretReader is required")
	ErrEpochRevoked           = errors.New("custom: turn epoch already revoked")
	ErrAudioInputNotSupported = errors.New("custom: audio input is not supported; use text input instead")
)

var _ realtime.Provider = (*Provider)(nil)

// Options configures a single-use custom HTTP multimodal Tutor provider.
type Options struct {
	Secrets               config.SecretReader
	Budget                *control.SessionBudget
	Instructions          string
	LanguageDirective     string
	TurnTimeout           time.Duration
	DisableThinking       bool                  // Passes think:false for Ollama/Qwen3/DeepSeek reasoning suppression (v0.3.0).
	ReasoningEffort       string                // Optional reasoning_effort ("none","low","medium","high").
	LocalLLM              config.LocalLLMConfig // Optional local runtime config for port-bound / isolated local token lookup.
	STT                   speech.Transcriber    // Optional standalone STT unlocking voice PTT/Hands-Free for Custom models.
	TTS                   *speech.TTSClient     // Optional standalone TTS unlocking spoken playback for Custom models.
	ConfirmShortUtterance bool                  // Opt-in guard: route <=2 CJK / 1-word STT transcripts to QuickInput draft before LLM call (v0.5.3).
}

type openAIToolCall struct {
	ID           string          `json:"id,omitempty"`
	Type         string          `json:"type,omitempty"`
	Function     json.RawMessage `json:"function,omitempty"`
	ExtraContent json.RawMessage `json:"extra_content,omitempty"`
}

type openAIChatMessage struct {
	Role         string           `json:"role"`
	Content      any              `json:"content,omitempty"`
	ExtraContent json.RawMessage  `json:"extra_content,omitempty"`
	ToolCalls    []openAIToolCall `json:"tool_calls,omitempty"`
}

type chatHistoryItem struct {
	Role         string
	Text         string
	ExtraContent json.RawMessage
}

// Provider implements realtime.Provider over OpenAI-compat or Anthropic-compat multimodal HTTP APIs.
type Provider struct {
	opts     Options
	budget   *control.SessionBudget
	events   chan realtime.Event
	eventsMu sync.Mutex
	closedEv bool

	mu           sync.Mutex
	used         bool
	closed       bool
	connected    bool
	policy       config.SessionPolicy
	baseURL      string
	protocol     config.CustomProtocol
	model        string
	activeEpoch  uint64
	revokedEpoch uint64
	turnSeq      uint64
	turnCancel   context.CancelFunc
	history      []chatHistoryItem
	httpClient   *http.Client
	wg           sync.WaitGroup
}

// NewProvider creates a single-use custom multimodal HTTP provider.
func NewProvider(opts Options) (*Provider, error) {
	if opts.Secrets == nil {
		return nil, ErrMissingSecretReader
	}
	if opts.TurnTimeout <= 0 {
		opts.TurnTimeout = defaultTurnTimeout
	}
	return &Provider{
		opts:       opts,
		budget:     opts.Budget,
		events:     make(chan realtime.Event, eventChannelSize),
		httpClient: newHardenedHTTPClient(),
	}, nil
}

func proxyFromEnvironmentExceptLocalLAN(req *http.Request) (*url.URL, error) {
	if req != nil && req.URL != nil {
		host := strings.TrimSpace(req.URL.Hostname())
		lowerHost := strings.ToLower(host)
		if lowerHost == "localhost" || strings.HasSuffix(lowerHost, ".localhost") {
			return nil, nil
		}
		if addr, err := netip.ParseAddr(host); err == nil {
			addr = addr.Unmap()
			if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() {
				return nil, nil
			}
		}
	}
	return http.ProxyFromEnvironment(req)
}

func newHardenedHTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:               proxyFromEnvironmentExceptLocalLAN,
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
			IdleConnTimeout:     30 * time.Second,
			MaxIdleConns:        4,
			MaxIdleConnsPerHost: 2,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return ErrRedirectDisallowed
		},
	}
}

func (p *Provider) SetBudget(b *control.SessionBudget) {
	p.mu.Lock()
	p.budget = b
	p.mu.Unlock()
}

func (p *Provider) Name() string { return "custom" }

func (p *Provider) Capabilities() realtime.ProviderCapabilities {
	userCap := realtime.UserTranscriptNone
	if p.opts.STT != nil {
		userCap = realtime.UserTranscriptBatchFinal
	}
	return realtime.ProviderCapabilities{
		SupportsOnDemandTurnImage:     true,
		SupportsContinuousVideo:       false,
		SupportsAudioInput:            p.opts.STT != nil,
		SupportsAudioOutput:           p.opts.TTS != nil,
		SupportsStructuredAnnotations: true,
		SupportsSessionResumption:     false,
		SupportsResponseCancel:        true,
		SupportsAudioTruncate:         false,
		SupportsTextTurn:              true,
		UserTranscriptCap:             userCap,
		MaxImageBase64Bytes:           MaxImageBase64Bytes,
		TargetMicSampleRate:           16000,
		OutputSampleRate:              24000,
	}
}

func (p *Provider) Events() <-chan realtime.Event { return p.events }

// Connect validates the frozen custom endpoint, protocol, model, and credential availability.
// Remote HTTPS endpoints require a stored API key; loopback endpoints (Ollama/LM Studio) allow an empty key.
func (p *Provider) Connect(_ context.Context, policy config.SessionPolicy) error {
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
	p.mu.Unlock()

	if policy.Provider() != config.ProviderCustom {
		p.closeEvents()
		return ErrInvalidPolicy
	}
	baseURL, err := config.VerifyCustomHTTPEndpointWithPolicy(policy.Endpoint(), policy.AllowLANPlaintextHTTP())
	if err != nil {
		p.closeEvents()
		return err
	}
	model := strings.TrimSpace(policy.Model())
	if model == "" {
		p.closeEvents()
		return fmt.Errorf("%w: model is required", ErrInvalidPolicy)
	}
	if !config.IsKeylessLocalEndpoint(baseURL, policy.AllowLANPlaintextHTTP()) {
		has, _, err := config.HasSecretWithFallback(
			p.opts.Secrets,
			config.SecretKeyCustomAPIKey,
			config.VendorFallbackSecretKeyForURL(baseURL),
		)
		if err != nil {
			p.closeEvents()
			return err
		}
		if !has {
			p.closeEvents()
			return config.ErrSecretNotFound
		}
	}

	p.mu.Lock()
	p.policy = policy
	p.baseURL = baseURL
	p.protocol = policy.CustomProtocol()
	switch p.protocol {
	case config.CustomProtocolAnthropic, config.CustomProtocolOpenAIResponses:
	default:
		p.protocol = config.CustomProtocolOpenAI
	}
	p.model = model
	p.activeEpoch = policy.Epoch()
	p.connected = true
	p.mu.Unlock()

	p.emit(realtime.Event{
		Kind:       realtime.EventSessionReady,
		SessionID:  policy.SessionID(),
		Epoch:      policy.Epoch(),
		ObservedAt: time.Now(),
	})
	return nil
}

// SubmitTurn sends the current screenshot + prompt (or STT-transcribed audio) to the configured OpenAI- or Anthropic-compatible API.
func (p *Provider) SubmitTurn(ctx context.Context, in realtime.TurnInput) error {
	if len(in.AudioPCM16) > 0 && strings.TrimSpace(in.Text) == "" && p.opts.STT == nil {
		return ErrAudioInputNotSupported
	}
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
	if p.turnCancel != nil {
		p.turnCancel()
	}
	turnCtx, cancel := context.WithTimeout(ctx, p.opts.TurnTimeout)
	p.turnCancel = cancel
	p.activeEpoch = in.Epoch
	p.turnSeq++
	myTurnSeq := p.turnSeq
	historySnap := append([]chatHistoryItem(nil), p.history...)
	baseURL := p.baseURL
	protocol := p.protocol
	model := p.model
	sid := p.policy.SessionID()
	p.wg.Add(1)
	p.mu.Unlock()

	go func() {
		defer p.wg.Done()
		defer cancel()
		p.runTurn(turnCtx, ctx, sid, myTurnSeq, baseURL, protocol, model, historySnap, in)
	}()
	return nil
}

func (p *Provider) isEpochRevokedOrClosed(epoch uint64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed || epoch <= p.revokedEpoch
}

func (p *Provider) isTurnSuperseded(turnSeq, epoch uint64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed || epoch <= p.revokedEpoch || turnSeq != p.turnSeq
}

func (p *Provider) runTurn(turnCtx, parentCtx context.Context, sid string, turnSeq uint64, baseURL string, protocol config.CustomProtocol, model string, history []chatHistoryItem, in realtime.TurnInput) {
	var apiKey []byte
	var err error
	if config.IsLoopbackEndpoint(baseURL) {
		// Strict loopback isolation: Loopback targets may ONLY use the port-bound managed llama-server
		// token or an isolated local Keychain slot (Lemonade / oMLX). NEVER send cloud API keys to loopback.
		var getFn func(config.SecretKey) ([]byte, error)
		if p.opts.Secrets != nil {
			getFn = p.opts.Secrets.Get
		}
		localTok, lErr := config.ResolveLocalTokenForURL(p.opts.LocalLLM, "", baseURL, getFn)
		if lErr != nil {
			if !p.isTurnSuperseded(turnSeq, in.Epoch) {
				p.emitIfEpochValid(in.Epoch, realtime.Event{
					Kind:       realtime.EventError,
					SessionID:  sid,
					Epoch:      in.Epoch,
					TurnID:     in.TurnID,
					ObservedAt: time.Now(),
					Err:        lErr,
				})
			}
			return
		}
		apiKey = localTok
	} else {
		apiKey, _, err = config.ResolveSecretWithFallback(
			p.opts.Secrets,
			config.SecretKeyCustomAPIKey,
			config.VendorFallbackSecretKeyForURL(baseURL),
		)
		if err != nil {
			if !p.isTurnSuperseded(turnSeq, in.Epoch) {
				p.emitIfEpochValid(in.Epoch, realtime.Event{
					Kind:       realtime.EventError,
					SessionID:  sid,
					Epoch:      in.Epoch,
					TurnID:     in.TurnID,
					ObservedAt: time.Now(),
					Err:        err,
				})
			}
			return
		}
	}
	defer config.ZeroBytes(apiKey)

	rawUserText := strings.TrimSpace(in.Text)
	wasVoiceTurn := rawUserText == "" && len(in.AudioPCM16) > 0 && p.opts.STT != nil
	if wasVoiceTurn {
		var flat bytes.Buffer
		for _, ch := range in.AudioPCM16 {
			_, _ = flat.Write(ch)
		}
		if flat.Len() > 0 {
			transcribed, sttErr := p.opts.STT.Transcribe(turnCtx, flat.Bytes(), 16000)
			if sttErr != nil {
				if p.isTurnSuperseded(turnSeq, in.Epoch) || errors.Is(parentCtx.Err(), context.Canceled) {
					return
				}
				p.emitIfEpochValid(in.Epoch, realtime.Event{
					Kind:       realtime.EventError,
					SessionID:  sid,
					Epoch:      in.Epoch,
					TurnID:     in.TurnID,
					ObservedAt: time.Now(),
					ReasonCode: "stt_failed",
					Err:        sttErr,
				})
				return
			}
			rawUserText = strings.TrimSpace(transcribed)
		}
		// Drop superseded/cancelled turns immediately after STT before emitting any turn events (Codex B P2-6).
		if p.isTurnSuperseded(turnSeq, in.Epoch) || errors.Is(parentCtx.Err(), context.Canceled) || turnCtx.Err() != nil {
			return
		}
		// v0.5.3 / Codex P1-12: NEVER inject synthetic prompts on empty/noise STT output.
		if tutor.IsEmptyOrNoiseTranscript(rawUserText) {
			p.emitIfEpochValid(in.Epoch, realtime.Event{
				Kind:       realtime.EventWarning,
				SessionID:  sid,
				Epoch:      in.Epoch,
				TurnID:     in.TurnID,
				ObservedAt: time.Now(),
				ReasonCode: "stt_empty_or_noise",
				Text:       rawUserText,
			})
			p.emitIfEpochValid(in.Epoch, realtime.Event{
				Kind:       realtime.EventTurnComplete,
				SessionID:  sid,
				Epoch:      in.Epoch,
				TurnID:     in.TurnID,
				ObservedAt: time.Now(),
			})
			return
		}
		// Opt-in short-utterance guard (strictly exempts emergency stop words): route to QuickInput
		// draft confirmation BEFORE invoking the LLM so accidental coughs/clicks waste 0 tokens.
		if p.opts.ConfirmShortUtterance && tutor.IsShortAccidentalUtterance(rawUserText) {
			p.emitIfEpochValid(in.Epoch, realtime.Event{
				Kind:       realtime.EventWarning,
				SessionID:  sid,
				Epoch:      in.Epoch,
				TurnID:     in.TurnID,
				ObservedAt: time.Now(),
				ReasonCode: "stt_short_confirm",
				Text:       rawUserText,
			})
			p.emitIfEpochValid(in.Epoch, realtime.Event{
				Kind:       realtime.EventTurnComplete,
				SessionID:  sid,
				Epoch:      in.Epoch,
				TurnID:     in.TurnID,
				ObservedAt: time.Now(),
			})
			return
		}
		p.emitIfEpochValid(in.Epoch, realtime.Event{
			Kind:       realtime.EventUserTranscript,
			SessionID:  sid,
			Epoch:      in.Epoch,
			TurnID:     in.TurnID,
			ObservedAt: time.Now(),
			Text:       rawUserText,
		})
	}
	userText := rawUserText
	if userText == "" {
		userText = "Please look at my screen and guide me."
	}
	var obsID, tileID string
	var dispRv, tgtRv uint64
	var jpegB64 string
	if in.Observation != nil {
		obsID = in.Observation.ObservationID
		dispRv = in.Observation.DisplayRevision
		tgtRv = in.Observation.TargetRevision
		if len(in.Observation.Layout.Tiles) > 0 {
			tileID = in.Observation.Layout.Tiles[0].DisplayID
		}
		textOnlyOmitted := false
		if len(in.Observation.EncodedJPEG) > 0 {
			if config.IsKnownTextOnlyModel(model) {
				textOnlyOmitted = true
			} else {
				encoded := base64.StdEncoding.EncodeToString(in.Observation.EncodedJPEG)
				if len(encoded) <= MaxImageBase64Bytes {
					jpegB64 = encoded
				}
			}
		}
		meta := fmt.Sprintf("[Screen observation_id=%s size=%.0fx%.0f", obsID, in.Observation.Layout.EncodedSize.Width, in.Observation.Layout.EncodedSize.Height)
		if tileID != "" {
			meta += fmt.Sprintf(" tile_id=%s", tileID)
		}
		if textOnlyOmitted {
			meta += " screenshot=omitted_text_only_model"
		}
		meta += "]"
		userText = meta + "\n" + userText
	}

	sysPrompt := strings.TrimSpace(p.opts.Instructions)
	if sysPrompt == "" {
		sysPrompt = defaultTutorSystemPrompt
	}
	if dir := strings.TrimSpace(p.opts.LanguageDirective); dir != "" {
		sysPrompt = sysPrompt + "\n\n" + dir
	}

	var replyText string
	var assistantExtra json.RawMessage
	var inTok, outTok int64
	switch protocol {
	case config.CustomProtocolAnthropic:
		replyText, inTok, outTok, err = p.callAnthropic(turnCtx, sid, baseURL, model, apiKey, sysPrompt, history, userText, jpegB64)
	case config.CustomProtocolOpenAIResponses:
		replyText, inTok, outTok, err = p.callOpenAIResponses(turnCtx, sid, baseURL, model, apiKey, sysPrompt, history, userText, jpegB64)
	default:
		replyText, assistantExtra, inTok, outTok, err = p.callOpenAI(turnCtx, sid, baseURL, model, apiKey, sysPrompt, history, userText, jpegB64)
	}
	if err != nil {
		// Distinguish explicit cancellation/revocation from adapter turn timeout (Astra R03):
		// a live turn hitting TurnTimeout MUST emit a terminal EventError so TutorEngine clears
		// activeTurnID and releases its budget reservation.
		if p.isTurnSuperseded(turnSeq, in.Epoch) || errors.Is(parentCtx.Err(), context.Canceled) {
			return
		}
		if errors.Is(turnCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			p.emitIfEpochValid(in.Epoch, realtime.Event{
				Kind:       realtime.EventError,
				SessionID:  sid,
				Epoch:      in.Epoch,
				TurnID:     in.TurnID,
				ObservedAt: time.Now(),
				ReasonCode: "turn_timeout",
				Err:        errors.New("custom: request timed out"),
			})
			return
		}
		if turnCtx.Err() != nil {
			return
		}
		p.emitIfEpochValid(in.Epoch, realtime.Event{
			Kind:       realtime.EventError,
			SessionID:  sid,
			Epoch:      in.Epoch,
			TurnID:     in.TurnID,
			ObservedAt: time.Now(),
			Err:        err,
		})
		return
	}

	if p.isTurnSuperseded(turnSeq, in.Epoch) {
		return
	}

	cleanText, env, cmds := extractAnnotations(replyText, sid, in.Epoch, in.TurnID, obsID, dispRv, tgtRv, tileID)

	p.mu.Lock()
	if in.Epoch > p.revokedEpoch && !p.closed && turnSeq == p.turnSeq {
		p.history = appendAndPruneHistoryWithExtra(p.history, rawUserText, cleanText, assistantExtra)
	}
	p.mu.Unlock()

	if len(cmds) > 0 {
		p.emitIfEpochValid(in.Epoch, realtime.Event{
			Kind:          realtime.EventAnnotationBatch,
			SessionID:     sid,
			Epoch:         in.Epoch,
			TurnID:        in.TurnID,
			ObservedAt:    time.Now(),
			AnnotationEnv: env,
			Annotations:   cmds,
		})
	}
	if cleanText != "" {
		p.emitIfEpochValid(in.Epoch, realtime.Event{
			Kind:       realtime.EventTranscriptDelta,
			SessionID:  sid,
			Epoch:      in.Epoch,
			TurnID:     in.TurnID,
			ObservedAt: time.Now(),
			Text:       cleanText,
		})
		p.emitIfEpochValid(in.Epoch, realtime.Event{
			Kind:       realtime.EventTranscriptDone,
			SessionID:  sid,
			Epoch:      in.Epoch,
			TurnID:     in.TurnID,
			ObservedAt: time.Now(),
			Text:       cleanText,
		})
		if p.opts.TTS != nil && !p.isEpochRevokedOrClosed(in.Epoch) {
			if pcm, ttsErr := p.opts.TTS.SynthesizePCM24k(turnCtx, cleanText); ttsErr == nil && len(pcm) > 0 {
				p.emitIfEpochValid(in.Epoch, realtime.Event{
					Kind:       realtime.EventAudioDelta,
					SessionID:  sid,
					Epoch:      in.Epoch,
					TurnID:     in.TurnID,
					ObservedAt: time.Now(),
					AudioPCM16: pcm,
				})
			}
		}
	}
	if inTok > 0 || outTok > 0 {
		estUSD := float64(inTok)*0.000003 + float64(outTok)*0.000012
		if config.IsLoopbackEndpoint(baseURL) {
			estUSD = 0
		}
		p.emitIfEpochValid(in.Epoch, realtime.Event{
			Kind:       realtime.EventUsage,
			SessionID:  sid,
			Epoch:      in.Epoch,
			TurnID:     in.TurnID,
			ObservedAt: time.Now(),
			Usage: &realtime.UsageDelta{
				ResponseID:       "custom_" + in.TurnID,
				InputTokens:      inTok,
				OutputTokens:     outTok,
				ConfirmedCostUSD: estUSD,
				CostEstimated:    true,
			},
		})
	}
	p.emitIfEpochValid(in.Epoch, realtime.Event{
		Kind:       realtime.EventTurnComplete,
		SessionID:  sid,
		Epoch:      in.Epoch,
		TurnID:     in.TurnID,
		ObservedAt: time.Now(),
	})
}

// appendAndPruneHistory appends an atomic (user, assistant) pair, prunes in whole multi-turn
// blocks to maximize provider prompt-cache prefix reuse across consecutive turns, and enforces
// a hard total byte ceiling without breaking role alternation (v0.5.3 / Codex P1-10).
func appendAndPruneHistory(history []chatHistoryItem, userText, assistantText string) []chatHistoryItem {
	return appendAndPruneHistoryWithExtra(history, userText, assistantText, nil)
}

func appendAndPruneHistoryWithExtra(history []chatHistoryItem, userText, assistantText string, assistantExtra json.RawMessage) []chatHistoryItem {
	// Cap individual message length to half the total ceiling so a single pair can never blow maxHistoryBytes.
	halfCap := maxHistoryBytes / 2
	userText = truncateUTF8Bytes(userText, halfCap)
	assistantText = truncateUTF8Bytes(assistantText, halfCap)
	var extra json.RawMessage
	if trimmed := bytes.TrimSpace(assistantExtra); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if avail := maxHistoryBytes - len(userText) - len(assistantText); avail > 0 && len(trimmed) <= avail {
			extra = append(json.RawMessage(nil), trimmed...)
		}
	}
	history = append(history,
		chatHistoryItem{Role: "user", Text: userText},
		chatHistoryItem{Role: "assistant", Text: assistantText, ExtraContent: extra},
	)
	// Block-prune oldest historyPruneBatchTurns pairs when exceeding maxHistoryTurns pairs.
	if len(history) > maxHistoryTurns*2 {
		drop := historyPruneBatchTurns * 2
		if drop >= len(history) {
			drop = len(history) - 2
		}
		if drop%2 != 0 {
			drop++
		}
		history = append([]chatHistoryItem(nil), history[drop:]...)
	}
	// Hard byte ceiling: drop oldest complete (user, assistant) pairs until within maxHistoryBytes.
	for len(history) > 2 && historyTotalBytes(history) > maxHistoryBytes {
		history = append([]chatHistoryItem(nil), history[2:]...)
	}
	return history
}

func historyTotalBytes(history []chatHistoryItem) int {
	total := 0
	for _, item := range history {
		total += len(item.Text) + len(item.ExtraContent)
	}
	return total
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	n := maxBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func (p *Provider) callOpenAI(ctx context.Context, sessionID, baseURL, model string, apiKey []byte, sysPrompt string, history []chatHistoryItem, userText, jpegB64 string) (string, json.RawMessage, int64, int64, error) {
	messages := make([]openAIChatMessage, 0, len(history)+2)
	messages = append(messages, openAIChatMessage{Role: "system", Content: sysPrompt})
	for _, h := range history {
		if strings.TrimSpace(h.Text) == "" && len(h.ExtraContent) == 0 {
			continue
		}
		msg := openAIChatMessage{Role: h.Role, Content: h.Text}
		if h.Role == "assistant" && len(h.ExtraContent) > 0 {
			msg.ExtraContent = h.ExtraContent
		}
		messages = append(messages, msg)
	}
	if jpegB64 != "" {
		messages = append(messages, openAIChatMessage{
			Role: "user",
			Content: []map[string]any{
				{"type": "text", "text": userText},
				{"type": "image_url", "image_url": map[string]string{"url": "data:image/jpeg;base64," + jpegB64}},
			},
		})
	} else {
		messages = append(messages, openAIChatMessage{Role: "user", Content: userText})
	}

	endpoint := buildEndpointPath(baseURL, "/chat/completions")
	payloadObj := map[string]any{
		"model":      model,
		"messages":   messages,
		"max_tokens": defaultMaxReplyTokens,
	}
	if config.IsOfficialOpenAIEndpoint(endpoint) {
		if key := config.StableAnonymousCacheKey("tutor", sessionID); key != "" {
			payloadObj["prompt_cache_key"] = key
		}
	}
	thinkingInjected := false
	if p.opts.DisableThinking {
		thinkingInjected = config.ApplyDisableThinkingForModel(payloadObj, endpoint, model, p.opts.LocalLLM)
	}
	if eff := strings.ToLower(strings.TrimSpace(p.opts.ReasoningEffort)); eff != "" {
		payloadObj["reasoning_effort"] = eff
	}

	doRequest := func(obj map[string]any) (int, []byte, error) {
		bodyBytes, mErr := json.Marshal(obj)
		if mErr != nil {
			return 0, nil, mErr
		}
		req, rErr := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
		if rErr != nil {
			return 0, nil, rErr
		}
		req.Header.Set("Content-Type", "application/json")
		if trimmed := bytes.TrimSpace(apiKey); len(trimmed) > 0 {
			if bytes.ContainsAny(trimmed, "\r\n") {
				return 0, nil, errors.New("custom: API key contains invalid header characters")
			}
			req.Header.Set("Authorization", "Bearer "+string(trimmed))
		}
		if hk, hv, ok := config.OpenCodeSessionHeader(endpoint, "tutor", sessionID); ok {
			req.Header.Set(hk, hv)
		}
		resp, dErr := p.httpClient.Do(req)
		if dErr != nil {
			return 0, nil, errors.New("custom: network request failed")
		}
		defer resp.Body.Close()
		rawBody, ioErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
		if ioErr != nil {
			return resp.StatusCode, nil, errors.New("custom: failed to read upstream response")
		}
		return resp.StatusCode, rawBody, nil
	}

	statusCode, raw, err := doRequest(payloadObj)
	if err != nil {
		return "", nil, 0, 0, err
	}
	// At most ONE bounded compatibility retry without non-standard thinking fields or temperature
	// if a strict third-party OpenAI-compatible gateway rejects them with HTTP 400/422 (Issue #10, #17).
	if (statusCode == http.StatusBadRequest || statusCode == http.StatusUnprocessableEntity) && thinkingInjected && ctx.Err() == nil {
		config.StripDisableThinkingPayload(payloadObj)
		delete(payloadObj, "temperature")
		if config.IsOpenCodeEndpoint(endpoint) {
			if _, has := payloadObj["reasoning_effort"]; !has {
				payloadObj["reasoning_effort"] = "low"
			}
		}
		statusCode, raw, err = doRequest(payloadObj)
		if err != nil {
			return "", nil, 0, 0, err
		}
	}
	if err := classifyHTTPStatus(statusCode); err != nil {
		return "", nil, 0, 0, err
	}

	var parsed struct {
		Choices []struct {
			Message openAIChatMessage `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", nil, 0, 0, errors.New("custom: malformed upstream JSON response")
	}
	if len(parsed.Choices) == 0 {
		return "", nil, parsed.Usage.PromptTokens, parsed.Usage.CompletionTokens, nil
	}
	// Preserve assistant-level extra_content (e.g. Gemini 3.x extra_content.google.thought_signature)
	// verbatim across multi-turn /chat/completions round-trips. Dive's custom adapter does not send
	// tools or execute role:"tool" replies, so orphan tool_calls are intentionally not echoed into history.
	var extraCopy json.RawMessage
	if trimmed := bytes.TrimSpace(parsed.Choices[0].Message.ExtraContent); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		extraCopy = append(json.RawMessage(nil), trimmed...)
	}
	return flattenOpenAIContent(parsed.Choices[0].Message.Content), extraCopy, parsed.Usage.PromptTokens, parsed.Usage.CompletionTokens, nil
}

func flattenOpenAIContent(v any) string {
	switch c := v.(type) {
	case string:
		return c
	case []any:
		var b strings.Builder
		for _, item := range c {
			if m, ok := item.(map[string]any); ok {
				if txt, ok := m["text"].(string); ok {
					b.WriteString(txt)
				}
			}
		}
		return b.String()
	default:
		return ""
	}
}

func (p *Provider) callAnthropic(ctx context.Context, sessionID, baseURL, model string, apiKey []byte, sysPrompt string, history []chatHistoryItem, userText, jpegB64 string) (string, int64, int64, error) {
	messages := make([]map[string]any, 0, len(history)+1)
	for _, h := range history {
		if strings.TrimSpace(h.Text) != "" {
			messages = append(messages, map[string]any{"role": h.Role, "content": h.Text})
		}
	}
	var userBlocks []map[string]any
	if jpegB64 != "" {
		userBlocks = append(userBlocks, map[string]any{
			"type": "image",
			"source": map[string]string{
				"type":       "base64",
				"media_type": "image/jpeg",
				"data":       jpegB64,
			},
		})
	}
	userBlocks = append(userBlocks, map[string]any{"type": "text", "text": userText})
	messages = append(messages, map[string]any{"role": "user", "content": userBlocks})

	var systemField any = sysPrompt
	if config.IsOfficialAnthropicEndpoint(baseURL) {
		systemField = []map[string]any{
			{
				"type":          "text",
				"text":          sysPrompt,
				"cache_control": map[string]string{"type": "ephemeral"},
			},
		}
	}
	bodyBytes, err := json.Marshal(map[string]any{
		"model":      model,
		"max_tokens": defaultMaxReplyTokens,
		"system":     systemField,
		"messages":   messages,
	})
	if err != nil {
		return "", 0, 0, err
	}

	endpoint := buildEndpointPath(baseURL, "/messages")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", 0, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("anthropic-version", anthropicAPIVersion)
	if trimmed := bytes.TrimSpace(apiKey); len(trimmed) > 0 {
		if bytes.ContainsAny(trimmed, "\r\n") {
			return "", 0, 0, errors.New("custom: API key contains invalid header characters")
		}
		req.Header.Set("x-api-key", string(trimmed))
	}
	if hk, hv, ok := config.OpenCodeSessionHeader(endpoint, "tutor", sessionID); ok {
		req.Header.Set(hk, hv)
	}

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return "", 0, 0, errors.New("custom: network request failed")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if err != nil {
		return "", 0, 0, errors.New("custom: failed to read upstream response")
	}
	if err := classifyHTTPStatus(resp.StatusCode); err != nil {
		return "", 0, 0, err
	}

	var parsed struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Usage struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", 0, 0, errors.New("custom: malformed upstream JSON response")
	}
	var out strings.Builder
	for _, blk := range parsed.Content {
		if blk.Type == "text" {
			out.WriteString(blk.Text)
		}
	}
	return out.String(), parsed.Usage.InputTokens, parsed.Usage.OutputTokens, nil
}

// callOpenAIResponses invokes OpenAI's /v1/responses protocol with mandatory "store": false,
// typed input_text/input_image items, and strict fail-closed handling of failed/incomplete/refusal
// responses (v0.5.1 Batch 3.3).
func (p *Provider) callOpenAIResponses(ctx context.Context, sessionID, baseURL, model string, apiKey []byte, sysPrompt string, history []chatHistoryItem, userText, jpegB64 string) (string, int64, int64, error) {
	inputItems := make([]map[string]any, 0, len(history)+1)
	for _, h := range history {
		if strings.TrimSpace(h.Text) == "" {
			continue
		}
		partType := "input_text"
		if h.Role == "assistant" {
			partType = "output_text"
		}
		inputItems = append(inputItems, map[string]any{
			"type": "message",
			"role": h.Role,
			"content": []map[string]any{
				{"type": partType, "text": h.Text},
			},
		})
	}
	userParts := []map[string]any{
		{"type": "input_text", "text": userText},
	}
	if jpegB64 != "" {
		userParts = append(userParts, map[string]any{
			"type":      "input_image",
			"image_url": "data:image/jpeg;base64," + jpegB64,
		})
	}
	inputItems = append(inputItems, map[string]any{
		"type":    "message",
		"role":    "user",
		"content": userParts,
	})

	payloadObj := map[string]any{
		"model":             model,
		"store":             false,
		"max_output_tokens": defaultMaxReplyTokens,
		"instructions":      sysPrompt,
		"input":             inputItems,
	}
	if config.IsOfficialOpenAIEndpoint(baseURL) {
		if key := config.StableAnonymousCacheKey("tutor", sessionID); key != "" {
			payloadObj["prompt_cache_key"] = key
		}
	}
	bodyBytes, err := json.Marshal(payloadObj)
	if err != nil {
		return "", 0, 0, err
	}

	endpoint := buildEndpointPath(baseURL, "/responses")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", 0, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if trimmed := bytes.TrimSpace(apiKey); len(trimmed) > 0 {
		if bytes.ContainsAny(trimmed, "\r\n") {
			return "", 0, 0, errors.New("custom: API key contains invalid header characters")
		}
		req.Header.Set("Authorization", "Bearer "+string(trimmed))
	}
	if hk, hv, ok := config.OpenCodeSessionHeader(endpoint, "tutor", sessionID); ok {
		req.Header.Set(hk, hv)
	}

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return "", 0, 0, errors.New("custom: network request failed")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if err != nil {
		return "", 0, 0, errors.New("custom: failed to read upstream response")
	}
	if err := classifyHTTPStatus(resp.StatusCode); err != nil {
		return "", 0, 0, err
	}

	var parsed struct {
		Status string `json:"status"`
		Error  *struct {
			Code string `json:"code"`
		} `json:"error"`
		Output []struct {
			Type    string `json:"type"`
			Status  string `json:"status"`
			Content []struct {
				Type    string `json:"type"`
				Text    string `json:"text"`
				Refusal string `json:"refusal"`
			} `json:"content"`
		} `json:"output"`
		Usage struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", 0, 0, errors.New("custom: malformed upstream JSON response")
	}
	if parsed.Error != nil {
		return "", parsed.Usage.InputTokens, parsed.Usage.OutputTokens, errors.New("custom: responses API returned upstream error")
	}
	switch strings.ToLower(strings.TrimSpace(parsed.Status)) {
	case "", "completed":
	case "incomplete":
		return "", parsed.Usage.InputTokens, parsed.Usage.OutputTokens, errors.New("custom: responses API returned incomplete status")
	case "failed", "cancelled":
		return "", parsed.Usage.InputTokens, parsed.Usage.OutputTokens, fmt.Errorf("custom: responses API status %s", parsed.Status)
	default:
		return "", parsed.Usage.InputTokens, parsed.Usage.OutputTokens, fmt.Errorf("custom: responses API unexpected status %q", parsed.Status)
	}
	var out strings.Builder
	for _, item := range parsed.Output {
		for _, part := range item.Content {
			switch part.Type {
			case "refusal":
				return "", parsed.Usage.InputTokens, parsed.Usage.OutputTokens, errors.New("custom: responses API model refused request")
			case "output_text":
				out.WriteString(part.Text)
			}
		}
	}
	return out.String(), parsed.Usage.InputTokens, parsed.Usage.OutputTokens, nil
}

func buildEndpointPath(baseURL, suffix string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(b, suffix) {
		return b
	}
	return b + suffix
}

func classifyHTTPStatus(code int) error {
	switch {
	case code >= 200 && code < 300:
		return nil
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return fmt.Errorf("custom: provider unauthorized (%d)", code)
	case code == http.StatusNotFound:
		return errors.New("custom: endpoint or model not found (404)")
	case code == http.StatusTooManyRequests:
		return errors.New("custom: rate limited (429)")
	default:
		return fmt.Errorf("custom: upstream error (%d)", code)
	}
}

// CancelTurn aborts any in-flight HTTP request and advances the epoch fence.
func (p *Provider) CancelTurn(_ context.Context, prevEpoch, newEpoch uint64) error {
	p.mu.Lock()
	if prevEpoch > p.revokedEpoch {
		p.revokedEpoch = prevEpoch
	}
	if newEpoch > p.activeEpoch {
		p.activeEpoch = newEpoch
	}
	cancel := p.turnCancel
	p.turnCancel = nil
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

// Close cancels active turns and waits for goroutines to drain cleanly.
func (p *Provider) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.connected = false
	cancel := p.turnCancel
	p.turnCancel = nil
	p.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	p.wg.Wait()
	if p.opts.STT != nil {
		if closer, ok := p.opts.STT.(interface{ Close() }); ok {
			closer.Close()
		}
	}
	if p.opts.TTS != nil {
		p.opts.TTS.Close()
	}
	if p.httpClient != nil {
		p.httpClient.CloseIdleConnections()
	}
	p.closeEvents()
	return nil
}

// ProbeConnection performs a zero-secret read-only reachability & auth check against a custom endpoint.
// It tries GET <baseURL>/models first (zero token cost) and falls back to a minimal 1-token request
// only if /models returns 404/405.
func ProbeConnection(ctx context.Context, protocol config.CustomProtocol, rawBaseURL, model string, apiKey []byte) (time.Duration, error) {
	return ProbeConnectionWithPolicy(ctx, protocol, rawBaseURL, model, apiKey, false)
}

// ProbeConnectionWithPolicy performs ProbeConnection honoring allowLANPlaintext for explicit RFC1918/ULA HTTP opt-in.
func ProbeConnectionWithPolicy(ctx context.Context, protocol config.CustomProtocol, rawBaseURL, model string, apiKey []byte, allowLANPlaintext bool) (time.Duration, error) {
	baseURL, err := config.VerifyCustomHTTPEndpointWithPolicy(rawBaseURL, allowLANPlaintext)
	if err != nil {
		return 0, err
	}
	trimmedKey := bytes.TrimSpace(apiKey)
	if len(trimmedKey) == 0 && !config.IsKeylessLocalEndpoint(baseURL, allowLANPlaintext) {
		return 0, config.ErrSecretNotFound
	}
	if bytes.ContainsAny(trimmedKey, "\r\n") {
		return 0, errors.New("custom: API key contains invalid header characters")
	}

	probeCtx, cancel := context.WithTimeout(ctx, defaultProbeTimeout)
	defer cancel()

	client := newHardenedHTTPClient()
	defer client.CloseIdleConnections()
	start := time.Now()

	modelsURL := buildEndpointPath(baseURL, "/models")
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, modelsURL, nil)
	if err != nil {
		return 0, err
	}
	if protocol == config.CustomProtocolAnthropic {
		req.Header.Set("anthropic-version", anthropicAPIVersion)
		if len(trimmedKey) > 0 {
			req.Header.Set("x-api-key", string(trimmedKey))
		}
	} else if len(trimmedKey) > 0 {
		req.Header.Set("Authorization", "Bearer "+string(trimmedKey))
	}
	if hk, hv, ok := config.OpenCodeSessionHeader(modelsURL, "probe", ""); ok {
		req.Header.Set(hk, hv)
	}

	resp, err := client.Do(req)
	if err != nil {
		return time.Since(start), errors.New("custom: network unreachable or TLS failed")
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return time.Since(start), nil
	}
	if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMethodNotAllowed {
		return time.Since(start), classifyHTTPStatus(resp.StatusCode)
	}

	// Fallback for gateways that don't expose GET /models: send a minimal 1-token probe.
	m := strings.TrimSpace(model)
	if m == "" {
		return time.Since(start), errors.New("custom: model id is required")
	}
	var fallbackURL string
	var body []byte
	switch protocol {
	case config.CustomProtocolAnthropic:
		fallbackURL = buildEndpointPath(baseURL, "/messages")
		body, _ = json.Marshal(map[string]any{
			"model":      m,
			"max_tokens": 1,
			"messages":   []map[string]string{{"role": "user", "content": "hi"}},
		})
	case config.CustomProtocolOpenAIResponses:
		fallbackURL = buildEndpointPath(baseURL, "/responses")
		body, _ = json.Marshal(map[string]any{
			"model":             m,
			"store":             false,
			"max_output_tokens": 16,
			"input":             "hi",
		})
	default:
		fallbackURL = buildEndpointPath(baseURL, "/chat/completions")
		probeMaxTok := 1
		if config.IsOpenCodeEndpoint(baseURL) {
			probeMaxTok = 16
		}
		body, _ = json.Marshal(map[string]any{
			"model":      m,
			"max_tokens": probeMaxTok,
			"messages":   []map[string]string{{"role": "user", "content": "hi"}},
		})
	}
	req2, err := http.NewRequestWithContext(probeCtx, http.MethodPost, fallbackURL, bytes.NewReader(body))
	if err != nil {
		return time.Since(start), err
	}
	req2.Header.Set("Content-Type", "application/json")
	if protocol == config.CustomProtocolAnthropic {
		req2.Header.Set("anthropic-version", anthropicAPIVersion)
		if len(trimmedKey) > 0 {
			req2.Header.Set("x-api-key", string(trimmedKey))
		}
	} else if len(trimmedKey) > 0 {
		req2.Header.Set("Authorization", "Bearer "+string(trimmedKey))
	}
	if hk, hv, ok := config.OpenCodeSessionHeader(fallbackURL, "probe", ""); ok {
		req2.Header.Set(hk, hv)
	}
	resp2, err := client.Do(req2)
	if err != nil {
		return time.Since(start), errors.New("custom: network request failed")
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp2.Body, 4096))
	_ = resp2.Body.Close()
	return time.Since(start), classifyHTTPStatus(resp2.StatusCode)
}

type fencedAnnotationPayload struct {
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

func extractAnnotations(raw, sid string, ep uint64, turnID, fallbackObsID string, dispRv, tgtRv uint64, fallbackTileID string) (string, dsl.AnnotationEnvelope, []dsl.AnnotationCommand) {
	startIdx := strings.Index(raw, annotationFenceOpen)
	if startIdx < 0 {
		return strings.TrimSpace(raw), dsl.AnnotationEnvelope{}, nil
	}
	afterOpen := raw[startIdx+len(annotationFenceOpen):]
	endRel := strings.Index(afterOpen, annotationFenceClose)
	if endRel < 0 {
		return strings.TrimSpace(raw), dsl.AnnotationEnvelope{}, nil
	}
	jsonBlock := strings.TrimSpace(afterOpen[:endRel])
	cleanText := strings.TrimSpace(raw[:startIdx] + "\n" + afterOpen[endRel+len(annotationFenceClose):])

	var payload fencedAnnotationPayload
	if err := json.Unmarshal([]byte(jsonBlock), &payload); err != nil {
		return cleanText, dsl.AnnotationEnvelope{}, nil
	}
	obsID := strings.TrimSpace(payload.ObservationID)
	if obsID == "" {
		obsID = fallbackObsID
	}
	space := dsl.CoordSpace(strings.TrimSpace(payload.Space))
	if space == "" {
		space = dsl.SpaceFramePx
	}
	tileID := strings.TrimSpace(payload.TileID)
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
		return cleanText, dsl.AnnotationEnvelope{}, nil
	}
	cmds := make([]dsl.AnnotationCommand, 0, len(payload.Annotations))
	for _, a := range payload.Annotations {
		valid, err := dsl.ValidateAnnotation(dsl.AnnotationCommand{
			Op:         dsl.AnnotationOp(strings.ToLower(strings.TrimSpace(a.Op))),
			ID:         a.ID,
			Points:     a.Points,
			Radius:     a.Radius,
			StartAngle: a.StartAngle,
			EndAngle:   a.EndAngle,
			Color:      a.Color,
			Text:       a.Text,
		})
		if err != nil {
			continue
		}
		cmds = append(cmds, valid)
		if len(cmds) >= dsl.MaxBatchAnnotations {
			break
		}
	}
	return cleanText, env, cmds
}

func (p *Provider) emitIfEpochValid(ep uint64, ev realtime.Event) {
	p.mu.Lock()
	valid := !p.closed && ep > p.revokedEpoch
	p.mu.Unlock()
	if !valid {
		return
	}
	p.emit(ev)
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
