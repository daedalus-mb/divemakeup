package custom

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

func TestV078_CustomOpenAIExtraContentPreservedMultiTurn(t *testing.T) {
	const thoughtSigRaw = `{"google":{"thought_signature":"sig_gemini3_abc123==","meta":{"step":1}}}`

	var mu sync.Mutex
	turnCount := 0
	var turn2Messages []openAIChatMessage

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Messages []openAIChatMessage `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		mu.Lock()
		turnCount++
		cur := turnCount
		if cur == 2 {
			turn2Messages = req.Messages
		}
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		if cur == 1 {
			_, _ = w.Write([]byte(`{
				"choices":[{
					"message":{
						"role":"assistant",
						"content":"Click Save.",
						"extra_content":` + thoughtSigRaw + `,
						"tool_calls":[{
							"id":"call_1",
							"type":"function",
							"function":{"name":"noop","arguments":"{}"},
							"extra_content":{"google":{"thought_signature":"sig_tc_xyz=="}}
						}]
					}
				}],
				"usage":{"prompt_tokens":10,"completion_tokens":5}
			}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"choices":[{"message":{"role":"assistant","content":"Done."}}],
			"usage":{"prompt_tokens":15,"completion_tokens":3}
		}`))
	}))
	defer srv.Close()

	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderCustom
	cfg.Provider.CustomProtocol = config.CustomProtocolOpenAI
	cfg.Provider.CustomBaseURL = srv.URL + "/v1"
	cfg.Provider.CustomModel = "gemini-3-pro-preview"

	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-extra-1",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}
	prov, err := NewProvider(Options{Secrets: config.NewMemorySecretStore()})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	defer func() { _ = prov.Close() }()

	if err := prov.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect: %v", err)
	}

	waitComplete := func() {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for {
			select {
			case ev := <-prov.Events():
				if ev.Kind == realtime.EventError {
					t.Fatalf("unexpected EventError: %v", ev.Err)
				}
				if ev.Kind == realtime.EventTurnComplete {
					return
				}
			case <-deadline:
				t.Fatal("timed out waiting for EventTurnComplete")
			}
		}
	}

	if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{SessionID: pol.SessionID(), Epoch: 1, TurnID: "t1", Text: "First"}); err != nil {
		t.Fatalf("SubmitTurn 1: %v", err)
	}
	waitComplete()

	if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{SessionID: pol.SessionID(), Epoch: 2, TurnID: "t2", Text: "Second"}); err != nil {
		t.Fatalf("SubmitTurn 2: %v", err)
	}
	waitComplete()

	mu.Lock()
	msgs := turn2Messages
	mu.Unlock()

	var sawAssistant bool
	for _, m := range msgs {
		if m.Role != "assistant" {
			continue
		}
		sawAssistant = true
		if got := string(bytes.TrimSpace(m.ExtraContent)); got != thoughtSigRaw {
			t.Fatalf("assistant extra_content mismatch:\n got: %s\nwant: %s", got, thoughtSigRaw)
		}
		if len(m.ToolCalls) != 0 {
			t.Fatalf("expected orphan tool_calls without role:tool messages not to be echoed into history, got %+v", m.ToolCalls)
		}
	}
	if !sawAssistant {
		t.Fatalf("expected assistant message in turn 2 history, got %+v", msgs)
	}
}

func TestV078_OpenAIChatMessageToolCallExtraContentRoundTrip(t *testing.T) {
	raw := `{"role":"assistant","tool_calls":[{"id":"call_9","type":"function","function":{"name":"annotate_screen","arguments":"{}"},"extra_content":{"google":{"thought_signature":"sig_tool_999=="}}}]}`
	var msg openAIChatMessage
	if err := json.Unmarshal([]byte(raw), &msg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(msg.ToolCalls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(msg.ToolCalls))
	}
	reencoded, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(reencoded) != raw {
		t.Fatalf("round-trip mismatch:\n got: %s\nwant: %s", string(reencoded), raw)
	}
}

func TestV078_HistoryExtraContentRespectsByteCeiling(t *testing.T) {
	oversized := json.RawMessage(`{"google":{"thought_signature":"` + string(bytes.Repeat([]byte("A"), maxHistoryBytes)) + `"}}`)
	hist := appendAndPruneHistoryWithExtra(nil, "hi", "hello", oversized)
	if len(hist) != 2 {
		t.Fatalf("expected 2 history items, got %d", len(hist))
	}
	if len(hist[1].ExtraContent) != 0 {
		t.Fatalf("expected oversized extra_content to be dropped, got len=%d", len(hist[1].ExtraContent))
	}
	small := json.RawMessage(`{"google":{"thought_signature":"ok"}}`)
	hist = appendAndPruneHistoryWithExtra(nil, "hi", "hello", small)
	if got := historyTotalBytes(hist); got != len("hi")+len("hello")+len(small) {
		t.Fatalf("historyTotalBytes = %d, want %d", got, len("hi")+len("hello")+len(small))
	}
}
