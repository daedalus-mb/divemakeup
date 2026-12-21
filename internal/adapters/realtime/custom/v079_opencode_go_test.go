package custom

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

type customRTFunc func(*http.Request) (*http.Response, error)

func (f customRTFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestV079CustomOpenCodeSessionHeadersFallbackKeyAndRetry(t *testing.T) {
	// 1. Standalone custom.Provider resolves SecretKeyOpenCodeGoAPIKey via VendorFallbackSecretKeyForURL
	//    and attaches x-opencode-session + thinking:{type:disabled} across OpenAI/Anthropic/Responses.
	secrets := config.NewMemorySecretStore()
	if err := secrets.Set(config.SecretKeyOpenCodeGoAPIKey, []byte("oc-go-vendor-key")); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name     string
		protocol config.CustomProtocol
		baseURL  string
		model    string
		reply    string
		wantHdr  bool
	}{
		{
			name:     "opencode_openai",
			protocol: config.CustomProtocolOpenAI,
			baseURL:  "https://opencode.ai/inference/go/v1",
			model:    "deepseek-v4.1-flash",
			reply:    `{"choices":[{"message":{"content":"hello"}}],"usage":{"prompt_tokens":5,"completion_tokens":3}}`,
			wantHdr:  true,
		},
		{
			name:     "opencode_anthropic",
			protocol: config.CustomProtocolAnthropic,
			baseURL:  "https://opencode.ai/inference/go/v1",
			model:    "deepseek-v4.1-flash",
			reply:    `{"content":[{"type":"text","text":"hello"}],"usage":{"input_tokens":5,"output_tokens":3}}`,
			wantHdr:  true,
		},
		{
			name:     "opencode_responses",
			protocol: config.CustomProtocolOpenAIResponses,
			baseURL:  "https://opencode.ai/inference/go/openai/v1",
			model:    "deepseek-v4.1-flash",
			reply:    `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"hello"}]}],"usage":{"input_tokens":5,"output_tokens":3}}`,
			wantHdr:  true,
		},
		{
			name:     "non_opencode_openai",
			protocol: config.CustomProtocolOpenAI,
			baseURL:  "https://api.openai.com/v1",
			model:    "gpt-6.2-sol",
			reply:    `{"choices":[{"message":{"content":"hello"}}],"usage":{"prompt_tokens":5,"completion_tokens":3}}`,
			wantHdr:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := secrets
			if !tc.wantHdr {
				store = config.NewMemorySecretStore()
				_ = store.Set(config.SecretKeyOpenAIAPIKey, []byte("oa-vendor-key"))
			}
			cfg := config.DefaultConfig()
			cfg.Provider.Active = config.ProviderCustom
			cfg.Provider.CustomProtocol = tc.protocol
			cfg.Provider.CustomBaseURL = tc.baseURL
			cfg.Provider.CustomModel = tc.model
			cfg.Provider.DisableThinking = true

			pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
				Config:          cfg,
				SessionID:       "sess-v079-" + tc.name,
				Epoch:           1,
				PinnedDisplayID: "disp-1",
			})
			if err != nil {
				t.Fatalf("BuildSessionPolicy: %v", err)
			}

			var gotSessHdr, gotAuth string
			var gotBody map[string]any
			p, err := NewProvider(Options{
				Secrets:         store,
				DisableThinking: true,
			})
			if err != nil {
				t.Fatalf("NewProvider: %v", err)
			}
			p.httpClient = &http.Client{Transport: customRTFunc(func(r *http.Request) (*http.Response, error) {
				gotSessHdr = r.Header.Get("x-opencode-session")
				gotAuth = r.Header.Get("Authorization")
				if gotAuth == "" {
					gotAuth = r.Header.Get("x-api-key")
				}
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(tc.reply)),
				}, nil
			})}
			defer func() { _ = p.Close() }()

			if err := p.Connect(context.Background(), pol); err != nil {
				t.Fatalf("Connect: %v", err)
			}
			<-p.Events()
			if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
				SessionID: pol.SessionID(),
				TurnID:    "t1",
				Epoch:     1,
				Text:      "hi",
			}); err != nil {
				t.Fatalf("SubmitTurn: %v", err)
			}
			waitCustomTurnDone(t, p.Events(), 3*time.Second)

			if tc.wantHdr {
				if !strings.HasPrefix(gotSessHdr, "dive-") {
					t.Fatalf("expected x-opencode-session dive-..., got %q", gotSessHdr)
				}
				if !strings.Contains(gotAuth, "oc-go-vendor-key") {
					t.Fatalf("expected OpenCode Go fallback credential to be used, got %q", gotAuth)
				}
				if tc.protocol == config.CustomProtocolOpenAI {
					th, ok := gotBody["thinking"].(map[string]any)
					if !ok || th["type"] != "disabled" || gotBody["think"] != nil {
						t.Fatalf("expected thinking={type:disabled} only, got %#v", gotBody)
					}
				}
			} else if gotSessHdr != "" {
				t.Fatalf("non-OpenCode endpoint must NOT receive x-opencode-session, got %q", gotSessHdr)
			}
		})
	}

	// 2. HTTP 422 compatibility retry strips thinking and temperature cleanly.
	var retryCalls atomic.Int32
	srv422 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := retryCalls.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if n == 1 {
			if body["thinking"] == nil {
				t.Errorf("attempt 1 expected thinking field")
			}
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"error":"unsupported field"}`))
			return
		}
		if _, has := body["thinking"]; has {
			t.Errorf("retry must strip thinking")
		}
		if _, has := body["temperature"]; has {
			t.Errorf("retry must strip temperature")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok after 422"}}],"usage":{"prompt_tokens":5,"completion_tokens":3}}`))
	}))
	defer srv422.Close()

	cfg422 := config.DefaultConfig()
	cfg422.Provider.Active = config.ProviderCustom
	cfg422.Provider.CustomProtocol = config.CustomProtocolOpenAI
	cfg422.Provider.CustomBaseURL = srv422.URL + "/inference/go/v1"
	cfg422.Provider.CustomModel = "minimax-m4"
	cfg422.Provider.DisableThinking = true
	pol422, _ := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg422,
		SessionID:       "sess-v079-422",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	p422, _ := NewProvider(Options{Secrets: config.NewMemorySecretStore(), DisableThinking: true})
	defer func() { _ = p422.Close() }()
	if err := p422.Connect(context.Background(), pol422); err != nil {
		t.Fatalf("Connect 422: %v", err)
	}
	<-p422.Events()
	if err := p422.SubmitTurn(context.Background(), realtime.TurnInput{SessionID: "sess-v079-422", TurnID: "t1", Epoch: 1, Text: "hi"}); err != nil {
		t.Fatalf("SubmitTurn 422: %v", err)
	}
	waitCustomTurnDone(t, p422.Events(), 3*time.Second)
	if retryCalls.Load() != 2 {
		t.Fatalf("expected 2 requests for 422 retry, got %d", retryCalls.Load())
	}

	// 3. ProbeConnectionWithPolicy sends x-opencode-session on BOTH /models and fallback POST,
	//    and uses max_tokens=16 on OpenCode Go fallback POST.
	var probeModelsHdr, probePostHdr string
	var probeMaxTok float64
	probeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			probeModelsHdr = r.Header.Get("x-opencode-session")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		probePostHdr = r.Header.Get("x-opencode-session")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		probeMaxTok, _ = body["max_tokens"].(float64)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer probeSrv.Close()

	if _, err := ProbeConnectionWithPolicy(context.Background(), config.CustomProtocolOpenAI, probeSrv.URL+"/inference/go/v1", "deepseek-v4.1-flash", nil, false); err != nil {
		t.Fatalf("ProbeConnectionWithPolicy(opencode): %v", err)
	}
	if !strings.HasPrefix(probeModelsHdr, "dive-") || !strings.HasPrefix(probePostHdr, "dive-") {
		t.Fatalf("expected dive- session header on probe requests, got models=%q post=%q", probeModelsHdr, probePostHdr)
	}
	if probeMaxTok != 16 {
		t.Fatalf("expected OpenCode Go probe max_tokens=16, got %v", probeMaxTok)
	}

	// 4. Text-only model (deepseek-v4-pro) must skip attaching image_url screenshot bytes in Tutor mode.
	var textOnlyBody map[string]any
	cfgTxt := config.DefaultConfig()
	cfgTxt.Provider.Active = config.ProviderCustom
	cfgTxt.Provider.CustomProtocol = config.CustomProtocolOpenAI
	cfgTxt.Provider.CustomBaseURL = "https://opencode.ai/inference/go/v1"
	cfgTxt.Provider.CustomModel = "deepseek-v4-pro"
	polTxt, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfgTxt,
		SessionID:       "sess-v079-textonly",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy text-only: %v", err)
	}
	pTxt, _ := NewProvider(Options{Secrets: secrets})
	pTxt.httpClient = &http.Client{Transport: customRTFunc(func(r *http.Request) (*http.Response, error) {
		_ = json.NewDecoder(r.Body).Decode(&textOnlyBody)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":5,"completion_tokens":3}}`)),
		}, nil
	})}
	defer func() { _ = pTxt.Close() }()
	if err := pTxt.Connect(context.Background(), polTxt); err != nil {
		t.Fatalf("Connect text-only: %v", err)
	}
	<-pTxt.Events()
	if err := pTxt.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: polTxt.SessionID(),
		TurnID:    "t1",
		Epoch:     1,
		Text:      "describe",
		Observation: &domain.ObservationSnapshot{
			ObservationID: "obs-1",
			Layout:        domain.CompositionLayout{EncodedSize: domain.Size{Width: 100, Height: 100}},
			EncodedJPEG:   []byte{0xff, 0xd8, 0xff, 0xd9},
		},
	}); err != nil {
		t.Fatalf("SubmitTurn text-only: %v", err)
	}
	waitCustomTurnDone(t, pTxt.Events(), 3*time.Second)
	rawBody, _ := json.Marshal(textOnlyBody)
	if strings.Contains(string(rawBody), "image_url") {
		t.Fatalf("text-only model must NOT receive image_url payload, got %s", string(rawBody))
	}
}
