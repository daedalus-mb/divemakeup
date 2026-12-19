// Package speech implements pure-Go, zero-MyGo, zero-exec HTTP STT/TTS adapters,
// speculative mid-silence transcription, anti-CSRF secret-path local loopback proxying,
// Ollama/OpenAI model discovery with vision & remote-forward checks, and acoustic onset gating.
package speech

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
)

var (
	ErrRedirectDisallowed = errors.New("speech: HTTP redirects are disallowed")
	ErrEmptyAudio         = errors.New("speech: audio buffer is empty")
	ErrResponseTooLarge   = errors.New("speech: response payload exceeds safety limit")
)

const (
	maxSTTResponseBytes = 256 * 1024
	maxTTSResponseBytes = 16 * 1024 * 1024
	defaultHTTPTimeout  = 20 * time.Second
)

func newHardenedHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   8 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:          4,
		MaxIdleConnsPerHost:   2,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   8 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return ErrRedirectDisallowed
		},
	}
}

// EncodePCM16WAV wraps raw mono 16-bit little-endian PCM into a valid RIFF/WAVE payload.
func EncodePCM16WAV(pcm16 []byte, sampleRate int) []byte {
	if sampleRate <= 0 {
		sampleRate = 16000
	}
	dataLen := uint32(len(pcm16))
	buf := make([]byte, 44+len(pcm16))
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], 36+dataLen)
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16) // PCM chunk size
	binary.LittleEndian.PutUint16(buf[20:22], 1)  // PCM format
	binary.LittleEndian.PutUint16(buf[22:24], 1)  // Mono
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(sampleRate*2)) // Byte rate
	binary.LittleEndian.PutUint16(buf[32:34], 2)                    // Block align
	binary.LittleEndian.PutUint16(buf[34:36], 16)                   // Bits per sample
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], dataLen)
	copy(buf[44:], pcm16)
	return buf
}

// STTConfig configures the standalone pure-Go HTTP STT adapter.
type STTConfig struct {
	BaseURL               string
	AllowLANPlaintextHTTP bool
	Model                 string
	Language              string
	Timeout               time.Duration
	APIKeyFunc            func() ([]byte, error)
}

// STTClient sends WAV-encoded audio to an OpenAI-compatible /audio/transcriptions or local whisper-server endpoint.
type STTClient struct {
	cfg    STTConfig
	client *http.Client
}

// NewSTTClient validates BaseURL and returns a hardened HTTP STT client.
func NewSTTClient(cfg STTConfig) (*STTClient, error) {
	u, err := config.VerifyCustomHTTPEndpointWithPolicy(cfg.BaseURL, cfg.AllowLANPlaintextHTTP)
	if err != nil {
		return nil, fmt.Errorf("speech stt: %w", err)
	}
	cfg.BaseURL = strings.TrimRight(u, "/")
	if strings.TrimSpace(cfg.Model) == "" {
		cfg.Model = config.DefaultSTTModel
	}
	return &STTClient{
		cfg:    cfg,
		client: newHardenedHTTPClient(cfg.Timeout),
	}, nil
}

// Close releases idle HTTP connections.
func (c *STTClient) Close() {
	if c != nil && c.client != nil {
		c.client.CloseIdleConnections()
	}
}

// Transcribe converts 16kHz mono PCM16 into text without logging or retaining API keys.
func (c *STTClient) Transcribe(ctx context.Context, pcm16 []byte, sampleRate int) (string, error) {
	if len(pcm16) == 0 {
		return "", ErrEmptyAudio
	}
	wav := EncodePCM16WAV(pcm16, sampleRate)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "audio.wav")
	if err != nil {
		return "", err
	}
	if _, err := fw.Write(wav); err != nil {
		return "", err
	}
	_ = mw.WriteField("model", c.cfg.Model)
	if lang := strings.TrimSpace(c.cfg.Language); lang != "" && lang != "system" {
		_ = mw.WriteField("language", lang)
	}
	_ = mw.WriteField("response_format", "json")
	if err := mw.Close(); err != nil {
		return "", err
	}

	endpoint := c.cfg.BaseURL
	if !strings.HasSuffix(endpoint, "/audio/transcriptions") && !strings.HasSuffix(endpoint, "/inference") {
		endpoint += "/audio/transcriptions"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if c.cfg.APIKeyFunc != nil {
		key, kerr := c.cfg.APIKeyFunc()
		if kerr != nil {
			if !config.IsSecretMissing(kerr) || !config.IsLoopbackEndpoint(c.cfg.BaseURL) {
				return "", fmt.Errorf("speech stt: credential error: %w", kerr)
			}
		} else if len(bytes.TrimSpace(key)) > 0 {
			defer config.ZeroBytes(key)
			req.Header.Set("Authorization", "Bearer "+string(bytes.TrimSpace(key)))
		}
	} else if !config.IsLoopbackEndpoint(c.cfg.BaseURL) {
		return "", config.ErrSecretNotFound
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxSTTResponseBytes+1))
	if err != nil {
		return "", err
	}
	if len(raw) > maxSTTResponseBytes {
		return "", ErrResponseTooLarge
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("speech stt: upstream returned HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", fmt.Errorf("speech stt: invalid JSON response")
	}
	return strings.TrimSpace(parsed.Text), nil
}

// Transcriber abstracts STTClient for deterministic speculative pre-start testing.
type Transcriber interface {
	Transcribe(ctx context.Context, pcm16 []byte, sampleRate int) (string, error)
}

type specAttempt struct {
	done chan struct{}
	text string
	err  error
}

// SpeculativeSTT implements mid-silence speculative transcription (inspired by opensky 120ms pre-start):
//   - Prestart() launches a cancellable transcription snapshot once silence crosses PrestartMS (e.g. 120ms).
//   - Abort() immediately cancels the speculative request if the user resumes speaking.
//   - Commit() reuses the speculative result when the audio length matches, or runs a fresh call otherwise.
type SpeculativeSTT struct {
	tr         Transcriber
	sampleRate int

	mu         sync.Mutex
	inFlight   bool
	snapBytes  int
	cancel     context.CancelFunc
	attempt    *specAttempt
	reusedCnt  int
	abortedCnt int
}

// NewSpeculativeSTT creates a speculative pre-start wrapper over tr.
func NewSpeculativeSTT(tr Transcriber, sampleRate int) *SpeculativeSTT {
	if sampleRate <= 0 {
		sampleRate = 16000
	}
	return &SpeculativeSTT{tr: tr, sampleRate: sampleRate}
}

// Prestart begins a speculative transcription of pcmSnapshot if none is running for this size.
func (s *SpeculativeSTT) Prestart(parent context.Context, pcmSnapshot []byte) {
	if s == nil || s.tr == nil || len(pcmSnapshot) == 0 {
		return
	}
	cp := bytes.Clone(pcmSnapshot)
	s.mu.Lock()
	if s.inFlight && s.snapBytes == len(cp) {
		s.mu.Unlock()
		return
	}
	if s.cancel != nil {
		s.cancel()
		s.abortedCnt++
	}
	ctx, cancel := context.WithCancel(parent)
	att := &specAttempt{done: make(chan struct{})}
	s.inFlight = true
	s.snapBytes = len(cp)
	s.cancel = cancel
	s.attempt = att
	s.mu.Unlock()

	go func() {
		defer close(att.done)
		att.text, att.err = s.tr.Transcribe(ctx, cp, s.sampleRate)
	}()
}

// Abort cancels any in-flight speculative transcription because the user resumed speaking.
func (s *SpeculativeSTT) Abort() {
	if s == nil {
		return
	}
	s.mu.Lock()
	cancel := s.cancel
	if cancel != nil {
		s.abortedCnt++
	}
	s.inFlight = false
	s.snapBytes = 0
	s.cancel = nil
	s.attempt = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Commit returns the final transcript, reusing an existing speculative call when the final audio
// did not grow significantly beyond the speculative snapshot (<= 450ms trailing silence).
func (s *SpeculativeSTT) Commit(ctx context.Context, finalPCM []byte) (string, error) {
	if s == nil || s.tr == nil {
		return "", errors.New("speech: transcriber unavailable")
	}
	maxTrailingSilenceBytes := (s.sampleRate * 2 * 450) / 1000
	s.mu.Lock()
	att := s.attempt
	canReuse := s.inFlight && att != nil && len(finalPCM) >= s.snapBytes && (len(finalPCM)-s.snapBytes) <= maxTrailingSilenceBytes
	cancel := s.cancel
	s.inFlight = false
	s.snapBytes = 0
	s.cancel = nil
	s.attempt = nil
	if canReuse {
		s.reusedCnt++
	}
	s.mu.Unlock()

	if canReuse {
		defer func() {
			if cancel != nil {
				cancel()
			}
		}()
		select {
		case <-att.done:
			if att.err == nil {
				return att.text, nil
			}
		case <-ctx.Done():
			return "", ctx.Err()
		}
	} else if cancel != nil {
		cancel()
	}
	return s.tr.Transcribe(ctx, finalPCM, s.sampleRate)
}

// Stats returns counts of reused and aborted speculative transcriptions for telemetry/tests.
func (s *SpeculativeSTT) Stats() (reused, aborted int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reusedCnt, s.abortedCnt
}

// TTSConfig configures the standalone pure-Go HTTP TTS adapter (OpenAI /audio/speech or local Kokoro/Piper HTTP).
type TTSConfig struct {
	BaseURL               string
	AllowLANPlaintextHTTP bool
	Model                 string
	Voice                 string
	Speed                 float64
	Timeout               time.Duration
	APIKeyFunc            func() ([]byte, error)
}

// TTSClient synthesizes short spoken replies as 24kHz PCM16LE bytes for PlaybackClock.
type TTSClient struct {
	cfg    TTSConfig
	client *http.Client
}

// NewTTSClient validates BaseURL and returns a hardened HTTP TTS client.
func NewTTSClient(cfg TTSConfig) (*TTSClient, error) {
	u, err := config.VerifyCustomHTTPEndpointWithPolicy(cfg.BaseURL, cfg.AllowLANPlaintextHTTP)
	if err != nil {
		return nil, fmt.Errorf("speech tts: %w", err)
	}
	cfg.BaseURL = strings.TrimRight(u, "/")
	if strings.TrimSpace(cfg.Model) == "" {
		cfg.Model = config.DefaultTTSModel
	}
	if strings.TrimSpace(cfg.Voice) == "" {
		cfg.Voice = config.DefaultTTSVoice
	}
	if cfg.Speed <= 0 {
		cfg.Speed = 1.0
	}
	return &TTSClient{
		cfg:    cfg,
		client: newHardenedHTTPClient(cfg.Timeout),
	}, nil
}

// Close releases idle HTTP connections.
func (c *TTSClient) Close() {
	if c != nil && c.client != nil {
		c.client.CloseIdleConnections()
	}
}

// SynthesizePCM24k requests raw 24kHz PCM16 audio (stripping a WAV header automatically if returned).
func (c *TTSClient) SynthesizePCM24k(ctx context.Context, text string) ([]byte, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil, nil
	}
	payload, err := json.Marshal(map[string]any{
		"model":           c.cfg.Model,
		"voice":           c.cfg.Voice,
		"input":           trimmed,
		"speed":           c.cfg.Speed,
		"response_format": "pcm",
	})
	if err != nil {
		return nil, err
	}
	endpoint := c.cfg.BaseURL
	if !strings.HasSuffix(endpoint, "/audio/speech") {
		endpoint += "/audio/speech"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.cfg.APIKeyFunc != nil {
		key, kerr := c.cfg.APIKeyFunc()
		if kerr != nil {
			if !config.IsSecretMissing(kerr) || !config.IsLoopbackEndpoint(c.cfg.BaseURL) {
				return nil, fmt.Errorf("speech tts: credential error: %w", kerr)
			}
		} else if len(bytes.TrimSpace(key)) > 0 {
			defer config.ZeroBytes(key)
			req.Header.Set("Authorization", "Bearer "+string(bytes.TrimSpace(key)))
		}
	} else if !config.IsLoopbackEndpoint(c.cfg.BaseURL) {
		return nil, config.ErrSecretNotFound
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxTTSResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxTTSResponseBytes {
		return nil, ErrResponseTooLarge
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("speech tts: upstream returned HTTP %d", resp.StatusCode)
	}
	// If a local server ignores response_format=pcm and returns RIFF/WAVE, strip the 44-byte header safely.
	if len(raw) > 44 && string(raw[0:4]) == "RIFF" && string(raw[8:12]) == "WAVE" {
		return raw[44:], nil
	}
	return raw, nil
}
