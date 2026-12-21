package classic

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

	"github.com/web-casa/divemakeup/internal/decision/grounding"
	"github.com/web-casa/divemakeup/internal/domain"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testSafeObsV079() domain.ObservationSnapshot {
	return domain.ObservationSnapshot{
		ObservationID: "obs-v079",
		EncodedJPEG:   []byte{0xff, 0xd8, 0xff, 0xd9},
		ActiveWindow: domain.WindowIdentity{
			WindowID:  "win-v079",
			AppID:     "com.example.app",
			Title:     "Editor",
			Integrity: domain.IntegrityMedium,
			Bounds:    domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
		},
	}
}

func TestV079ClassicOpenCodeHeadersDefaultsAndThinkingControl(t *testing.T) {
	if defaultClassicHTTPTimeout != 45*time.Second {
		t.Fatalf("defaultClassicHTTPTimeout = %v, want 45s", defaultClassicHTTPTimeout)
	}

	endpoints := []string{
		"https://opencode.ai/inference/go/v1/chat/completions",
		"https://opencode.ai/inference/go/openai/v1/chat/completions",
		"https://opencode.ai/zen/go/v1/chat/completions",
	}
	for _, ep := range endpoints {
		t.Run("openai_"+ep, func(t *testing.T) {
			var gotHdr string
			var gotBody map[string]any
			cli := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				gotHdr = r.Header.Get("x-opencode-session")
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"{\"done\":true,\"summary\":\"ok\"}"}}]}`)),
				}, nil
			})}
			p, err := NewOpenAICompatPlanner(OpenAICompatConfig{
				Endpoint:   ep,
				Model:      "deepseek-v4.1-flash",
				APIKey:     "oc-key",
				HTTPClient: cli,
			})
			if err != nil {
				t.Fatalf("NewOpenAICompatPlanner: %v", err)
			}
			defer p.Close()
			if _, err := p.Plan(context.Background(), PlanRequest{TaskID: "task-42", Prompt: "done?", StepSeq: 1, Observation: testSafeObsV079()}); err != nil {
				t.Fatalf("Plan: %v", err)
			}
			if !strings.HasPrefix(gotHdr, "dive-") {
				t.Fatalf("expected x-opencode-session dive-..., got %q", gotHdr)
			}
			if mt, _ := gotBody["max_tokens"].(float64); mt != 2048 {
				t.Fatalf("expected max_tokens=2048, got %#v", gotBody["max_tokens"])
			}
			th, ok := gotBody["thinking"].(map[string]any)
			if !ok || th["type"] != "disabled" {
				t.Fatalf("expected thinking={type:disabled}, got %#v", gotBody["thinking"])
			}
			if _, exists := gotBody["think"]; exists {
				t.Fatalf("must NOT send think:false to OpenCode Go: %#v", gotBody)
			}
			if _, exists := gotBody["chat_template_kwargs"]; exists {
				t.Fatalf("must NOT send chat_template_kwargs to OpenCode Go: %#v", gotBody)
			}
		})
	}

	// Anthropic and OpenAI Responses planners also attach x-opencode-session on OpenCode Go,
	// and NONE of the three planners attach it on non-OpenCode endpoints.
	var antHdr, respHdr, nonOCHdr string
	antCli := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		antHdr = r.Header.Get("x-opencode-session")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if mt, _ := body["max_tokens"].(float64); mt != 2048 {
			t.Errorf("anthropic max_tokens = %#v, want 2048", body["max_tokens"])
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"content":[{"type":"tool_use","name":"finish_task","input":{"summary":"ok"}}]}`)),
		}, nil
	})}
	antP, err := NewAnthropicCompatPlanner(AnthropicCompatConfig{
		Endpoint:   "https://opencode.ai/inference/go/v1/messages",
		Model:      "deepseek-v4.1-flash",
		APIKey:     "oc-key",
		HTTPClient: antCli,
	})
	if err != nil {
		t.Fatalf("NewAnthropicCompatPlanner: %v", err)
	}
	if _, err := antP.Plan(context.Background(), PlanRequest{TaskID: "t-ant", Prompt: "ok", StepSeq: 1, Observation: testSafeObsV079()}); err != nil {
		t.Fatalf("Anthropic Plan: %v", err)
	}
	if !strings.HasPrefix(antHdr, "dive-") {
		t.Fatalf("expected Anthropic x-opencode-session dive-..., got %q", antHdr)
	}

	respCli := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		respHdr = r.Header.Get("x-opencode-session")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if mt, _ := body["max_output_tokens"].(float64); mt != 2048 {
			t.Errorf("responses max_output_tokens = %#v, want 2048", body["max_output_tokens"])
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"<think>check</think>{\"done\":true,\"summary\":\"ok\"}"}]}]}`)),
		}, nil
	})}
	respP, err := NewOpenAIResponsesPlanner(OpenAICompatConfig{
		Endpoint:   "https://opencode.ai/inference/go/openai/v1/responses",
		Model:      "deepseek-v4.1-flash",
		APIKey:     "oc-key",
		HTTPClient: respCli,
	})
	if err != nil {
		t.Fatalf("NewOpenAIResponsesPlanner: %v", err)
	}
	if _, err := respP.Plan(context.Background(), PlanRequest{TaskID: "t-resp", Prompt: "ok", StepSeq: 1, Observation: testSafeObsV079()}); err != nil {
		t.Fatalf("Responses Plan: %v", err)
	}
	if !strings.HasPrefix(respHdr, "dive-") {
		t.Fatalf("expected Responses x-opencode-session dive-..., got %q", respHdr)
	}

	// Non-OpenCode endpoint must NEVER receive x-opencode-session.
	nonOCCli := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		nonOCHdr = r.Header.Get("x-opencode-session")
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"{\"done\":true,\"summary\":\"ok\"}"}}]}`)),
		}, nil
	})}
	nonOCP, err := NewOpenAICompatPlanner(OpenAICompatConfig{
		Endpoint:   "https://api.openai.com/v1/chat/completions",
		Model:      "gpt-6.2-sol",
		APIKey:     "oa-key",
		HTTPClient: nonOCCli,
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatPlanner non-OC: %v", err)
	}
	if _, err := nonOCP.Plan(context.Background(), PlanRequest{TaskID: "t-oa", Prompt: "ok", StepSeq: 1, Observation: testSafeObsV079()}); err != nil {
		t.Fatalf("non-OC Plan: %v", err)
	}
	if nonOCHdr != "" {
		t.Fatalf("non-OpenCode endpoint must NOT receive x-opencode-session, got %q", nonOCHdr)
	}
}

func TestV079ClassicCompatRetriesThinkStrippingAndTruncation(t *testing.T) {
	// 1. Always-reasoning strict model on OpenCode Go rejects thinking + temperature with HTTP 422
	//    -> 1-shot retry strips thinking/temperature/response_format, sets reasoning_effort=low,
	//    and strips <think>...</think> + prose preamble around JSON.
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if n == 1 {
			if body["thinking"] == nil || body["temperature"] == nil {
				t.Errorf("attempt 1 expected thinking and temperature: %#v", body)
			}
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"error":"thinking cannot be disabled and temperature unsupported"}`))
			return
		}
		if _, has := body["thinking"]; has {
			t.Errorf("retry must strip thinking")
		}
		if _, has := body["temperature"]; has {
			t.Errorf("retry must strip temperature")
		}
		if _, has := body["response_format"]; has {
			t.Errorf("retry must strip response_format on OpenCode Go fallback")
		}
		if body["reasoning_effort"] != "low" {
			t.Errorf("expected reasoning_effort=low on OpenCode Go fallback, got %#v", body["reasoning_effort"])
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"content": "<THINK>let me inspect {not json}</THINK>\nHere is the plan:\n```json\n{\"done\":false,\"summary\":\"click OK\",\"action\":{\"kind\":\"click\",\"x\":10,\"y\":20}}\n```\nDone.",
				},
			}},
		})
	}))
	defer srv.Close()

	p, err := NewOpenAICompatPlanner(OpenAICompatConfig{
		Endpoint: srv.URL + "/inference/go/v1/chat/completions",
		Model:    "kimi-k3.1-pro",
		APIKey:   "oc-key",
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatPlanner: %v", err)
	}
	dec, err := p.Plan(context.Background(), PlanRequest{
		TaskID:      "t-reason",
		Prompt:      "click ok",
		StepSeq:     1,
		Observation: testSafeObsV079(),
	})
	if err != nil || dec.Action == nil || dec.Action.Kind != domain.ActionClick || dec.Action.TargetPoint.X != 10 {
		t.Fatalf("unexpected retry/think-strip result: dec=%+v err=%v", dec, err)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected 2 calls, got %d", calls.Load())
	}

	// 2. Text-only model rejecting image_url with HTTP 400 falls back to text + Top-40 AX controls.
	var imgCalls atomic.Int32
	imgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := imgCalls.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		msgs, _ := body["messages"].([]any)
		userMsg, _ := msgs[1].(map[string]any)
		if n == 1 {
			if _, isArr := userMsg["content"].([]any); !isArr {
				t.Errorf("attempt 1 expected multimodal content array")
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"image_url modality not supported"}`))
			return
		}
		txtContent, isStr := userMsg["content"].(string)
		if !isStr || !strings.Contains(txtContent, "SaveButton") {
			t.Errorf("retry expected plain text AX fallback containing SaveButton, got %#v", userMsg["content"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"done\":false,\"summary\":\"click save\",\"action\":{\"kind\":\"click\",\"element_id\":1}}"}}]}`))
	}))
	defer imgSrv.Close()

	pImg, err := NewOpenAICompatPlanner(OpenAICompatConfig{
		Endpoint:  imgSrv.URL + "/inference/go/v1/chat/completions",
		Model:     "custom-text-model",
		APIKey:    "oc-key",
		SendImage: true,
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatPlanner img: %v", err)
	}
	decImg, err := pImg.Plan(context.Background(), PlanRequest{
		TaskID:      "t-img-fb",
		Prompt:      "click save",
		StepSeq:     1,
		Observation: testSafeObsV079(),
		AXElements:  []grounding.Element{{ID: "b1", Role: "Button", Name: "SaveButton", Bounds: domain.Rect{X: 10, Y: 20, Width: 80, Height: 30}}},
	})
	if err != nil || decImg.TargetElementID != 1 || imgCalls.Load() != 2 {
		t.Fatalf("unexpected image fallback result: dec=%+v calls=%d err=%v", decImg, imgCalls.Load(), err)
	}

	// 3. Known text-only model skips image_url proactively on attempt 1.
	var knownTxtIsStr atomic.Bool
	knownSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		msgs, _ := body["messages"].([]any)
		userMsg, _ := msgs[1].(map[string]any)
		_, isStr := userMsg["content"].(string)
		knownTxtIsStr.Store(isStr)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"done\":true,\"summary\":\"ok\"}"}}]}`))
	}))
	defer knownSrv.Close()
	pKnown, _ := NewOpenAICompatPlanner(OpenAICompatConfig{
		Endpoint:  knownSrv.URL + "/inference/go/v1/chat/completions",
		Model:     "deepseek-v4-pro",
		SendImage: true,
	})
	if _, err := pKnown.Plan(context.Background(), PlanRequest{TaskID: "t-known", Prompt: "ok", StepSeq: 1, Observation: testSafeObsV079()}); err != nil {
		t.Fatalf("known text-only Plan: %v", err)
	}
	if !knownTxtIsStr.Load() {
		t.Fatal("known text-only model must not send image_url on attempt 1")
	}

	// 4. Empty content with finish_reason=length returns truncation error.
	truncSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"content":""}}]}`))
	}))
	defer truncSrv.Close()
	pTrunc, _ := NewOpenAICompatPlanner(OpenAICompatConfig{
		Endpoint: truncSrv.URL + "/v1/chat/completions",
		Model:    "deepseek-v4.1-flash",
	})
	if _, err := pTrunc.Plan(context.Background(), PlanRequest{TaskID: "t-len", Prompt: "ok", StepSeq: 1, Observation: testSafeObsV079()}); err == nil || !strings.Contains(err.Error(), "finish_reason=length") {
		t.Fatalf("expected finish_reason=length truncation error, got %v", err)
	}
}
