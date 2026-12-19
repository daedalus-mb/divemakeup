package custom

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

func TestV054CustomDisableThinkingOMLXAnd400FallbackRetry(t *testing.T) {
	// 1. Custom-port Apple oMLX receives chat_template_kwargs.enable_thinking=false (NOT Ollama "think": false).
	var sawOMLXChatTemplateKwargs atomic.Bool
	var sawOMLXThinkKey atomic.Bool
	var sawOMLXAuth atomic.Value

	omlxSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawOMLXAuth.Store(r.Header.Get("Authorization"))
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if ctk, ok := body["chat_template_kwargs"].(map[string]any); ok && ctk["enable_thinking"] == false {
			sawOMLXChatTemplateKwargs.Store(true)
		}
		if _, exists := body["think"]; exists {
			sawOMLXThinkKey.Store(true)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"oMLX concise reply."}}],"usage":{"prompt_tokens":12,"completion_tokens":5}}`))
	}))
	defer omlxSrv.Close()

	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderCustom
	cfg.Provider.CustomProtocol = config.CustomProtocolOpenAI
	cfg.Provider.CustomBaseURL = omlxSrv.URL + "/v1"
	cfg.Provider.CustomModel = "Qwen4-35B-A3B"
	cfg.Provider.DisableThinking = true
	cfg.LocalLLM.RuntimeMode = config.LocalRuntimeOMLX
	cfg.LocalLLM.OMLXBaseURL = omlxSrv.URL + "/v1"

	policy, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-v054-omlx",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy(oMLX): %v", err)
	}
	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyLocalOMLXAPIKey, []byte("omlx-secret-token"))

	p, err := NewProvider(Options{
		Secrets:         secrets,
		LocalLLM:        cfg.LocalLLM,
		DisableThinking: true,
	})
	if err != nil {
		t.Fatalf("NewProvider(oMLX): %v", err)
	}
	defer func() { _ = p.Close() }()

	if err := p.Connect(context.Background(), policy); err != nil {
		t.Fatalf("Connect(oMLX): %v", err)
	}
	<-p.Events() // ready

	if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: "sess-v054-omlx",
		TurnID:    "t1",
		Epoch:     1,
		Text:      "Explain this button",
	}); err != nil {
		t.Fatalf("SubmitTurn(oMLX): %v", err)
	}
	waitCustomTurnDone(t, p.Events(), 3*time.Second)

	if !sawOMLXChatTemplateKwargs.Load() {
		t.Fatal("expected oMLX request to include chat_template_kwargs.enable_thinking=false")
	}
	if sawOMLXThinkKey.Load() {
		t.Fatal("oMLX request must not send Ollama-only think:false key")
	}
	if gotAuth, _ := sawOMLXAuth.Load().(string); gotAuth != "Bearer omlx-secret-token" {
		t.Fatalf("expected isolated oMLX token header, got %q", gotAuth)
	}

	// 2. Strict third-party OpenAI-compat server rejecting unknown fields with HTTP 400 -> 1-shot retry succeeds.
	var strictCalls atomic.Int32
	strictSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := strictCalls.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if n == 1 {
			if body["chat_template_kwargs"] == nil || body["think"] != false {
				t.Errorf("expected generic third-party first attempt to include both thinking params, got %#v", body)
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"unknown field"}`))
			return
		}
		if _, hasThink := body["think"]; hasThink {
			t.Errorf("retry must strip think")
		}
		if _, hasCTK := body["chat_template_kwargs"]; hasCTK {
			t.Errorf("retry must strip chat_template_kwargs")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Retry succeeded."}}],"usage":{"prompt_tokens":8,"completion_tokens":4}}`))
	}))
	defer strictSrv.Close()

	cfg2 := config.DefaultConfig()
	cfg2.Provider.Active = config.ProviderCustom
	cfg2.Provider.CustomProtocol = config.CustomProtocolOpenAI
	cfg2.Provider.CustomBaseURL = strictSrv.URL + "/v1"
	cfg2.Provider.CustomModel = "third-party-model"
	cfg2.Provider.DisableThinking = true

	pol2, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg2,
		SessionID:       "sess-v054-retry",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy(strict): %v", err)
	}
	p2, err := NewProvider(Options{
		Secrets:         config.NewMemorySecretStore(),
		DisableThinking: true,
	})
	if err != nil {
		t.Fatalf("NewProvider(strict): %v", err)
	}
	defer func() { _ = p2.Close() }()

	if err := p2.Connect(context.Background(), pol2); err != nil {
		t.Fatalf("Connect(strict): %v", err)
	}
	<-p2.Events()
	if err := p2.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: "sess-v054-retry",
		TurnID:    "t2",
		Epoch:     1,
		Text:      "Test retry",
	}); err != nil {
		t.Fatalf("SubmitTurn(strict): %v", err)
	}
	waitCustomTurnDone(t, p2.Events(), 3*time.Second)
	if strictCalls.Load() != 2 {
		t.Fatalf("expected exactly 2 requests (initial + 1 bounded 400 retry), got %d", strictCalls.Load())
	}
}

func waitCustomTurnDone(t *testing.T, ch <-chan realtime.Event, timeout time.Duration) {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case ev := <-ch:
			if ev.Kind == realtime.EventTranscriptDone {
				return
			}
			if ev.Kind == realtime.EventError {
				t.Fatalf("unexpected provider error event: %+v", ev)
			}
		case <-timer.C:
			t.Fatal("timed out waiting for EventTurnDone")
		}
	}
}
