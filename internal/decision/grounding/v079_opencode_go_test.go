package grounding

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestV079VLMGrounderOpenCodeGoHeadersRetryAndThinkStrip(t *testing.T) {
	frame := makeTestJPEG(t, 1000, 500)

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
					"content": `<think>checking coords [0,0]</think>` + "\n" + `{"found":true,"x":500,"y":500,"confidence":0.93}`,
				},
			}},
		})
	}))
	defer ocSrv.Close()

	res, err := NewOpenAICompatVLMResolver(OpenAICompatVLMOptions{
		Endpoint: ocSrv.URL + "/inference/go/v1",
		Model:    "deepseek-v4.1-flash",
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatVLMResolver: %v", err)
	}
	pt, conf, err := res.Resolve(context.Background(), "OK button", frame)
	if err != nil || pt.X != 500 || pt.Y != 250 || conf != 0.93 {
		t.Fatalf("unexpected Resolve result: pt=%+v conf=%.2f err=%v", pt, conf, err)
	}
	if !strings.HasPrefix(gotHdr, "dive-") || calls.Load() != 2 {
		t.Fatalf("expected dive- header and 2 calls, got hdr=%q calls=%d", gotHdr, calls.Load())
	}

	// Non-OpenCode endpoint must NEVER receive x-opencode-session.
	var nonOCHdr string
	nonOCSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nonOCHdr = r.Header.Get("x-opencode-session")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{"content": `{"found":true,"x":250,"y":250,"confidence":0.9}`},
			}},
		})
	}))
	defer nonOCSrv.Close()
	nonOCRes, err := NewOpenAICompatVLMResolver(OpenAICompatVLMOptions{
		Endpoint: nonOCSrv.URL + "/v1",
		Model:    "local-vlm",
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatVLMResolver non-OC: %v", err)
	}
	if _, _, err := nonOCRes.Resolve(context.Background(), "OK", frame); err != nil {
		t.Fatalf("Resolve non-OC: %v", err)
	}
	if nonOCHdr != "" {
		t.Fatalf("non-OpenCode VLM grounder must NOT send x-opencode-session, got %q", nonOCHdr)
	}

	// Supplied HTTPClient with nil CheckRedirect must be shallow-copied with redirect blocking.
	callerCli := &http.Client{}
	resCli, err := NewOpenAICompatVLMResolver(OpenAICompatVLMOptions{
		Endpoint:   nonOCSrv.URL + "/v1",
		Model:      "local-vlm",
		HTTPClient: callerCli,
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatVLMResolver callerCli: %v", err)
	}
	if callerCli.CheckRedirect != nil {
		t.Fatal("must not mutate caller HTTPClient")
	}
	if resCli.client.CheckRedirect == nil {
		t.Fatal("expected shallow-copied HTTPClient to install non-redirecting CheckRedirect")
	}
}
