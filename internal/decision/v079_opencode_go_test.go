package decision

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestV079StructuredAndOpenAIDecisionsOpenCodeGoSupport(t *testing.T) {
	// 1. OpenCode Go endpoint gets dive- session header, max_tokens=1024, thinking={type:disabled},
	//    422 fallback retry (strips thinking & temperature), and <think> stripping.
	var calls atomic.Int32
	var gotHdr string
	ocSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHdr = r.Header.Get("x-opencode-session")
		n := calls.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if n == 1 {
			if mt, _ := body["max_tokens"].(float64); mt != 1024 {
				t.Errorf("expected max_tokens=1024, got %#v", body["max_tokens"])
			}
			th, ok := body["thinking"].(map[string]any)
			if !ok || th["type"] != "disabled" || body["think"] != nil {
				t.Errorf("expected thinking={type:disabled} only, got %#v", body)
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
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"content": `<think>reasoning {"ignored":1}</think>` + "\n" + `{"answers":{"risk":{"probability":0.15,"confidence":0.92}}}`,
				},
			}},
		})
	}))
	defer ocSrv.Close()

	eng, err := NewStructuredDecisionEngine(StructuredDecisionOptions{
		Secret:     StaticSecret([]byte("oc-key")),
		Endpoint:   ocSrv.URL + "/inference/go/v1/chat/completions",
		Model:      "deepseek-v4.1-flash",
		HTTPClient: ocSrv.Client(),
	})
	if err != nil {
		t.Fatalf("NewStructuredDecisionEngine: %v", err)
	}
	ans, err := eng.Decide(context.Background(), sampleSafeObs(1, "obs-oc"), []Question{
		{Name: "risk", Kind: KindPredicate, Instructions: "Is it risky?"},
	})
	if err != nil || *ans["risk"].Probability != 0.15 {
		t.Fatalf("unexpected structured answer: ans=%+v err=%v", ans, err)
	}
	if !strings.HasPrefix(gotHdr, "dive-") || calls.Load() != 2 {
		t.Fatalf("expected dive- header and 2 calls, got hdr=%q calls=%d", gotHdr, calls.Load())
	}

	// 2. Non-OpenCode endpoint with empty SessionID must NEVER send x-opencode-session.
	var nonOCHdr string
	nonOCSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nonOCHdr = r.Header.Get("x-opencode-session")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"content": `{"answers":{"risk":{"probability":0.05,"confidence":0.95}}}`,
				},
			}},
		})
	}))
	defer nonOCSrv.Close()
	nonOCEng, err := NewStructuredDecisionEngine(StructuredDecisionOptions{
		Secret:     StaticSecret([]byte("k")),
		Endpoint:   nonOCSrv.URL + "/v1/chat/completions",
		Model:      "local-model",
		HTTPClient: nonOCSrv.Client(),
	})
	if err != nil {
		t.Fatalf("NewStructuredDecisionEngine non-OC: %v", err)
	}
	if _, err := nonOCEng.Decide(context.Background(), sampleSafeObs(1, "obs-non"), []Question{
		{Name: "risk", Kind: KindPredicate, Instructions: "Is it risky?"},
	}); err != nil {
		t.Fatalf("Decide non-OC: %v", err)
	}
	if nonOCHdr != "" {
		t.Fatalf("non-OpenCode StructuredDecisionEngine must NOT send x-opencode-session, got %q", nonOCHdr)
	}

	// 3. OpenAIDecisionEngine sends x-opencode-session on OpenCode Go and NOT otherwise.
	var oaOCHdr, oaNonOCHdr string
	oaOCSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		oaOCHdr = r.Header.Get("x-opencode-session")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"answers": map[string]any{"risk": map[string]any{"value": false, "confidence": 0.9}},
		})
	}))
	defer oaOCSrv.Close()
	oaOCEng, err := NewOpenAIDecisionEngine(OpenAIDecisionOptions{
		BaseURL:    oaOCSrv.URL + "/zen/go/v1",
		Model:      "deepseek-v4.1-flash",
		SecretFunc: StaticSecret([]byte("k")),
		HTTPClient: oaOCSrv.Client(),
	})
	if err != nil {
		t.Fatalf("NewOpenAIDecisionEngine oc: %v", err)
	}
	if _, err := oaOCEng.Decide(context.Background(), sampleSafeObs(1, "obs-oa-oc"), []Question{
		{Name: "risk", Kind: KindPredicate, Instructions: "Is it risky?"},
	}); err != nil {
		t.Fatalf("Decide oa-oc: %v", err)
	}
	if !strings.HasPrefix(oaOCHdr, "dive-") {
		t.Fatalf("expected OpenAIDecisionEngine x-opencode-session dive-..., got %q", oaOCHdr)
	}

	oaNonOCSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		oaNonOCHdr = r.Header.Get("x-opencode-session")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"answers": map[string]any{"risk": map[string]any{"value": false, "confidence": 0.9}},
		})
	}))
	defer oaNonOCSrv.Close()
	oaNonOCEng, err := NewOpenAIDecisionEngine(OpenAIDecisionOptions{
		BaseURL:    oaNonOCSrv.URL + "/v1",
		Model:      "gpt-6-luna",
		SecretFunc: StaticSecret([]byte("k")),
		HTTPClient: oaNonOCSrv.Client(),
	})
	if err != nil {
		t.Fatalf("NewOpenAIDecisionEngine non-oc: %v", err)
	}
	if _, err := oaNonOCEng.Decide(context.Background(), sampleSafeObs(1, "obs-oa-non"), []Question{
		{Name: "risk", Kind: KindPredicate, Instructions: "Is it risky?"},
	}); err != nil {
		t.Fatalf("Decide oa-non: %v", err)
	}
	if oaNonOCHdr != "" {
		t.Fatalf("non-OpenCode OpenAIDecisionEngine must NOT send x-opencode-session, got %q", oaNonOCHdr)
	}
}
