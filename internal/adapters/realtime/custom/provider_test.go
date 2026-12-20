package custom

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

func TestCustomOpenAICompatLoopbackVisionAndAnnotations(t *testing.T) {
	var sawImage bool
	var sawAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		if r.URL.Path == "/v1/models" && r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"qwen2.5vl:7b"}]}`))
			return
		}
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		rawBody, _ := json.Marshal(body)
		if strings.Contains(string(rawBody), "data:image/jpeg;base64,") {
			sawImage = true
		}
		reply := "Look at the top-left export button.\n```dive-annotations\n{\"observation_id\":\"obs-c1\",\"space\":\"frame_px\",\"annotations\":[{\"op\":\"rect\",\"points\":[{\"x\":10,\"y\":20},{\"x\":120,\"y\":70}],\"color\":\"#3566F0\"}]}\n```"
		resp := map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"role": "assistant", "content": reply}},
			},
			"usage": map[string]any{"prompt_tokens": 210, "completion_tokens": 55},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	baseURL := srv.URL + "/v1"

	// Loopback Ollama/LM Studio allows empty API key!
	lat, err := ProbeConnection(context.Background(), config.CustomProtocolOpenAI, baseURL, "qwen2.5vl:7b", nil)
	if err != nil {
		t.Fatalf("ProbeConnection loopback empty key failed: %v", err)
	}
	if lat < 0 {
		t.Fatalf("invalid latency %v", lat)
	}

	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderCustom
	cfg.Provider.CustomProtocol = config.CustomProtocolOpenAI
	cfg.Provider.CustomBaseURL = baseURL
	cfg.Provider.CustomModel = "qwen2.5vl:7b"

	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-custom-1",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}
	if !pol.CustomAPIKeyOptional() {
		t.Fatal("expected CustomAPIKeyOptional=true for loopback endpoint")
	}

	prov, err := NewProvider(Options{Secrets: config.NewMemorySecretStore()})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	defer func() { _ = prov.Close() }()

	caps := prov.Capabilities()
	if caps.SupportsAudioOutput || caps.SupportsContinuousVideo || !caps.SupportsOnDemandTurnImage || !caps.SupportsStructuredAnnotations {
		t.Fatalf("unexpected custom capabilities (must be honest): %+v", caps)
	}

	if err := prov.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect loopback without key: %v", err)
	}

	obs := &domain.ObservationSnapshot{
		ObservationID:   "obs-c1",
		DisplayRevision: 1,
		TargetRevision:  1,
		Layout: domain.CompositionLayout{
			EncodedSize: domain.Size{Width: 1280, Height: 720},
			Tiles:       []domain.DisplayTransform{{DisplayID: "disp-1"}},
		},
		EncodedJPEG: []byte{0xff, 0xd8, 0xff, 0xd9},
	}
	if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID:   pol.SessionID(),
		Epoch:       1,
		TurnID:      "turn-1",
		Text:        "Where is export?",
		Observation: obs,
	}); err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}

	var gotCleanText, gotAnnot, gotComplete bool
	deadline := time.After(3 * time.Second)
	for !gotComplete {
		select {
		case ev := <-prov.Events():
			switch ev.Kind {
			case realtime.EventTranscriptDone:
				if strings.Contains(ev.Text, "export button") && !strings.Contains(ev.Text, "dive-annotations") {
					gotCleanText = true
				}
			case realtime.EventAnnotationBatch:
				if len(ev.Annotations) == 1 && ev.Annotations[0].Op == dsl.AnnotRect {
					gotAnnot = true
				}
			case realtime.EventTurnComplete:
				gotComplete = true
			case realtime.EventError:
				t.Fatalf("unexpected EventError: %v", ev.Err)
			}
		case <-deadline:
			t.Fatalf("timed out waiting for custom turn events")
		}
	}
	if !sawImage || sawAuth != "" || !gotCleanText || !gotAnnot {
		t.Fatalf("unexpected results: sawImage=%v sawAuth=%q cleanText=%v annot=%v", sawImage, sawAuth, gotCleanText, gotAnnot)
	}
}

func TestCustomAnthropicCompatAndProbeFallback(t *testing.T) {
	var sawAPIKey, sawVersion string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAPIKey = r.Header.Get("x-api-key")
		sawVersion = r.Header.Get("anthropic-version")
		if r.URL.Path == "/v1/models" {
			http.NotFound(w, r) // Force fallback to POST /v1/messages!
			return
		}
		if r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"Click Save on the right."}],"usage":{"input_tokens":80,"output_tokens":12}}`))
	}))
	defer srv.Close()

	baseURL := srv.URL + "/v1"
	if _, err := ProbeConnection(context.Background(), config.CustomProtocolAnthropic, baseURL, "claude-sonnet-4-6", []byte("sk-ant-test")); err != nil {
		t.Fatalf("Anthropic fallback probe failed: %v", err)
	}
	if sawAPIKey != "sk-ant-test" || sawVersion != anthropicAPIVersion {
		t.Fatalf("unexpected anthropic headers: key=%q ver=%q", sawAPIKey, sawVersion)
	}

	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyCustomAPIKey, []byte("sk-ant-test"))

	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderCustom
	cfg.Provider.CustomProtocol = config.CustomProtocolAnthropic
	cfg.Provider.CustomBaseURL = baseURL
	cfg.Provider.CustomModel = "claude-sonnet-4-6"
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-ant-1",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}

	prov, _ := NewProvider(Options{Secrets: secrets})
	defer func() { _ = prov.Close() }()
	if err := prov.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect anthropic: %v", err)
	}
	if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{Epoch: 1, TurnID: "t1", Text: "Help"}); err != nil {
		t.Fatalf("SubmitTurn anthropic: %v", err)
	}

	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-prov.Events():
			if ev.Kind == realtime.EventTranscriptDone && strings.Contains(ev.Text, "Click Save") {
				return
			}
			if ev.Kind == realtime.EventError {
				t.Fatalf("unexpected error: %v", ev.Err)
			}
		case <-deadline:
			t.Fatal("timed out waiting for anthropic reply")
		}
	}
}

func TestCustomEndpointSecurityGuards(t *testing.T) {
	// Plain HTTP to remote host MUST be rejected fail-closed.
	if _, err := ProbeConnection(context.Background(), config.CustomProtocolOpenAI, "http://api.example.com/v1", "m1", []byte("sk-1")); !errors.Is(err, config.ErrDisallowedEndpoint) {
		t.Fatalf("expected ErrDisallowedEndpoint for remote http://, got %v", err)
	}
	// Remote HTTPS without API key MUST fail closed with ErrSecretNotFound.
	if _, err := ProbeConnection(context.Background(), config.CustomProtocolOpenAI, "https://api.example.com/v1", "m1", nil); !errors.Is(err, config.ErrSecretNotFound) {
		t.Fatalf("expected ErrSecretNotFound for remote https without key, got %v", err)
	}
}

// TestCustomTurnTimeoutEmitsTerminalErrorAndRejectsAudioInput verifies Astra R03 & R07:
//  1. Capabilities().SupportsAudioInput is false and audio-only turns fail closed with ErrAudioInputNotSupported.
//  2. When a custom HTTP server hangs past TurnTimeout on a valid epoch, Custom emits a terminal
//     EventError (ReasonCode="turn_timeout") so TutorEngine clears activeTurnID and subsequent turns work.
func TestCustomTurnTimeoutEmitsTerminalErrorAndRejectsAudioInput(t *testing.T) {
	var reqNum atomic.Int32
	releaseHang := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if reqNum.Add(1) == 1 {
			select {
			case <-releaseHang:
			case <-r.Context().Done():
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"Recovered cleanly."}}]}`))
	}))
	defer srv.Close()
	defer close(releaseHang) // LIFO: unblock hanging handler BEFORE srv.Close() drains active conns.

	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderCustom
	cfg.Provider.CustomProtocol = config.CustomProtocolOpenAI
	cfg.Provider.CustomBaseURL = srv.URL + "/v1"
	cfg.Provider.CustomModel = "test-model"
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-timeout",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}

	prov, err := NewProvider(Options{
		Secrets:     config.NewMemorySecretStore(),
		TurnTimeout: 80 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	defer func() { _ = prov.Close() }()

	if prov.Capabilities().SupportsAudioInput {
		t.Fatal("R07: custom HTTP provider must declare SupportsAudioInput=false")
	}
	if err := prov.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect: %v", err)
	}

	// R07: Audio-only turn MUST be rejected explicitly instead of silently dropping speech.
	if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID:  pol.SessionID(),
		Epoch:      1,
		TurnID:     "audio-only",
		AudioPCM16: [][]byte{{1, 2, 3, 4}},
	}); !errors.Is(err, ErrAudioInputNotSupported) {
		t.Fatalf("R07: expected ErrAudioInputNotSupported, got %v", err)
	}

	// R03: Hanging request past TurnTimeout MUST emit terminal EventError (not swallow silently).
	if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: pol.SessionID(),
		Epoch:     1,
		TurnID:    "turn-hang",
		Text:      "Will time out",
	}); err != nil {
		t.Fatalf("SubmitTurn hang: %v", err)
	}

	gotTimeoutErr := false
	deadline := time.After(2 * time.Second)
	for !gotTimeoutErr {
		select {
		case ev := <-prov.Events():
			if ev.Kind == realtime.EventSessionReady {
				continue
			}
			if ev.Kind == realtime.EventError && ev.TurnID == "turn-hang" && ev.ReasonCode == "turn_timeout" {
				gotTimeoutErr = true
			}
		case <-deadline:
			t.Fatal("R03 REGRESSION: hanging Custom turn failed to emit terminal EventError after TurnTimeout")
		}
	}

	// Next turn immediately succeeds!
	if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: pol.SessionID(),
		Epoch:     1,
		TurnID:    "turn-recover",
		Text:      "Second question",
	}); err != nil {
		t.Fatalf("SubmitTurn recover: %v", err)
	}
	gotRecover := false
	deadline2 := time.After(2 * time.Second)
	for !gotRecover {
		select {
		case ev := <-prov.Events():
			if ev.Kind == realtime.EventTurnComplete && ev.TurnID == "turn-recover" {
				gotRecover = true
			}
		case <-deadline2:
			t.Fatal("timed out waiting for recovery turn completion")
		}
	}
}

func TestCustomLANPlaintextKeylessPolicyAndConnect(t *testing.T) {
	// With allowLANPlaintext=false, LAN RFC1918 HTTP must be rejected by ProbeConnectionWithPolicy.
	lanURL := "http://192.168.1.50:11434/v1"
	if _, err := ProbeConnectionWithPolicy(context.Background(), config.CustomProtocolOpenAI, lanURL, "qwen2.5vl:7b", nil, false); !errors.Is(err, config.ErrDisallowedEndpoint) {
		t.Fatalf("expected ErrDisallowedEndpoint with allowLAN=false, got %v", err)
	}
	// Public IP and AWS IPv6 IMDS with empty key MUST fail closed even when allowLAN=true.
	if _, err := ProbeConnectionWithPolicy(context.Background(), config.CustomProtocolOpenAI, "http://8.8.8.8:8080/v1", "m", nil, true); !errors.Is(err, config.ErrDisallowedEndpoint) {
		t.Fatalf("expected ErrDisallowedEndpoint for public HTTP, got %v", err)
	}
	if _, err := ProbeConnectionWithPolicy(context.Background(), config.CustomProtocolOpenAI, "http://[fd00:ec2::254]:80/latest", "m", nil, true); !errors.Is(err, config.ErrDisallowedEndpoint) {
		t.Fatalf("expected ErrDisallowedEndpoint for IMDS IPv6, got %v", err)
	}
	// Remote HTTPS with empty key must still return ErrSecretNotFound even when allowLAN=true.
	if _, err := ProbeConnectionWithPolicy(context.Background(), config.CustomProtocolOpenAI, "https://api.openai.com/v1", "gpt-4o-mini", nil, true); !errors.Is(err, config.ErrSecretNotFound) {
		t.Fatalf("expected ErrSecretNotFound for keyless remote HTTPS, got %v", err)
	}

	// Build a valid opted-in LAN policy and verify Provider.Connect succeeds with an empty secret store
	// (no fake API key needed) and ProbeConnectionWithPolicy passes validation without returning ErrSecretNotFound.
	cfg := config.DefaultConfig()
	cfg.Privacy.AllowLANPlaintextHTTP = true
	cfg.Provider.Active = config.ProviderCustom
	cfg.Provider.CustomProtocol = config.CustomProtocolOpenAI
	cfg.Provider.CustomBaseURL = lanURL
	cfg.Provider.CustomModel = "qwen2.5vl:7b"
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-lan-keyless",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}
	if !pol.CustomAPIKeyOptional() {
		t.Fatal("expected CustomAPIKeyOptional=true for opted-in LAN RFC1918 HTTP endpoint")
	}

	prov, err := NewProvider(Options{Secrets: config.NewMemorySecretStore()})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	defer func() { _ = prov.Close() }()
	if err := prov.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect for keyless opted-in LAN HTTP failed: %v", err)
	}

	// ProbeConnectionWithPolicy with a canceled context passes the key/policy gate (never ErrSecretNotFound / ErrDisallowedEndpoint).
	probeCtx, cancel := context.WithCancel(context.Background())
	cancel()
	_, probeErr := ProbeConnectionWithPolicy(probeCtx, config.CustomProtocolOpenAI, lanURL, "qwen2.5vl:7b", nil, true)
	if errors.Is(probeErr, config.ErrSecretNotFound) || errors.Is(probeErr, config.ErrDisallowedEndpoint) {
		t.Fatalf("expected opted-in LAN probe to pass key/policy gate, got %v", probeErr)
	}
}

func TestNewHardenedHTTPClientProxyBypassesLoopbackAndPrivateLAN(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://proxy.example.com:8080")
	t.Setenv("HTTPS_PROXY", "http://proxy.example.com:8080")
	t.Setenv("NO_PROXY", "")
	t.Setenv("http_proxy", "http://proxy.example.com:8080")
	t.Setenv("https_proxy", "http://proxy.example.com:8080")
	t.Setenv("no_proxy", "")

	client := newHardenedHTTPClient()
	tr, ok := client.Transport.(*http.Transport)
	if !ok || tr == nil {
		t.Fatalf("expected *http.Transport, got %T", client.Transport)
	}
	if tr.Proxy == nil {
		t.Fatal("expected non-nil Proxy function on custom HTTP transport")
	}

	bypassURLs := []string{
		"http://localhost:11434/v1/chat/completions",
		"http://127.0.0.1:11434/v1/chat/completions",
		"http://[::1]:11434/v1/chat/completions",
		"http://192.168.1.50:11434/v1/chat/completions",
		"http://10.0.0.5:11434/v1/chat/completions",
		"http://172.16.0.10:11434/v1/chat/completions",
		"http://[fd00::1]:11434/v1/chat/completions",
		"http://169.254.1.1:8080/v1/chat/completions",
		"http://[::ffff:192.168.1.50]:11434/v1/chat/completions",
	}
	for _, raw := range bypassURLs {
		req, err := http.NewRequest(http.MethodPost, raw, nil)
		if err != nil {
			t.Fatalf("NewRequest(%q): %v", raw, err)
		}
		got, err := tr.Proxy(req)
		if err != nil || got != nil {
			t.Fatalf("expected direct connection (nil proxy) for %q, got (%v, %v)", raw, got, err)
		}
	}

	pubReq, err := http.NewRequest(http.MethodPost, "https://api.openai.com/v1/chat/completions", nil)
	if err != nil {
		t.Fatalf("NewRequest(public): %v", err)
	}
	gotPub, err := tr.Proxy(pubReq)
	if err != nil || gotPub == nil || gotPub.String() != "http://proxy.example.com:8080" {
		t.Fatalf("expected public host to delegate to http.ProxyFromEnvironment, got (%v, %v)", gotPub, err)
	}
}
