package custom

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
)

type stubSTT struct {
	text string
}

func (s stubSTT) Transcribe(_ context.Context, _ []byte, _ int) (string, error) {
	return s.text, nil
}

func TestV053EmptyNoiseSTTAndOptInShortUtteranceGuard(t *testing.T) {
	// Unit-check short utterance classifier & emergency-stop exemptions first.
	for _, noise := range []string{"", "   ", "...", "。。。", "[BLANK_AUDIO]", "(silence)", "[NOISE]", "?!"} {
		if !tutor.IsEmptyOrNoiseTranscript(noise) {
			t.Fatalf("IsEmptyOrNoiseTranscript(%q) = false, want true", noise)
		}
	}
	for _, stopWord := range []string{"stop", "STOP!", "cancel", "no", "wait", "quit", "exit", "esc", "escape", "停", "停下", "停止", "住手", "不要", "别", "取消", "暂停"} {
		if !tutor.IsEmergencyStopUtterance(stopWord) {
			t.Fatalf("IsEmergencyStopUtterance(%q) = false, want true", stopWord)
		}
		if tutor.IsShortAccidentalUtterance(stopWord) {
			t.Fatalf("emergency stop word %q must NEVER be intercepted as accidental short utterance", stopWord)
		}
	}
	for _, short := range []string{"嗯", "保存", "ok", "hi!"} {
		if !tutor.IsShortAccidentalUtterance(short) {
			t.Fatalf("IsShortAccidentalUtterance(%q) = false, want true", short)
		}
	}
	for _, normal := range []string{"帮我看屏幕", "open settings", "what is this button"} {
		if tutor.IsShortAccidentalUtterance(normal) {
			t.Fatalf("normal prompt %q must NOT be intercepted as accidental short utterance", normal)
		}
	}

	// Integration test against httptest LLM server verifying ZERO LLM HTTP calls on empty/noise & short-confirm.
	var llmCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		llmCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer srv.Close()

	runVoiceCase := func(name, sttOut string, confirmShort bool, wantReason string, wantLLMCalls int32) {
		t.Helper()
		llmCalls.Store(0)
		cfg := config.DefaultConfig()
		cfg.Share.DefaultShareMode = domain.ShareDisabled
		cfg.Provider.Active = config.ProviderCustom
		cfg.Provider.CustomProtocol = config.CustomProtocolOpenAI
		cfg.Provider.CustomBaseURL = srv.URL + "/v1"
		cfg.Provider.CustomModel = "local-vlm"
		pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
			SessionID: "sess-v053-stt-" + name,
			Epoch:     1,
			Config:    cfg,
		})
		if err != nil {
			t.Fatalf("BuildSessionPolicy: %v", err)
		}
		prov, err := NewProvider(Options{
			Secrets:               config.NewMemorySecretStore(),
			STT:                   stubSTT{text: sttOut},
			ConfirmShortUtterance: confirmShort,
		})
		if err != nil {
			t.Fatalf("NewProvider: %v", err)
		}
		defer func() { _ = prov.Close() }()
		if err := prov.Connect(context.Background(), pol); err != nil {
			t.Fatalf("Connect: %v", err)
		}
		<-prov.Events() // EventSessionReady

		if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{
			SessionID:  pol.SessionID(),
			Epoch:      1,
			TurnID:     "t-" + name,
			AudioPCM16: [][]byte{{1, 2, 3, 4}},
		}); err != nil {
			t.Fatalf("SubmitTurn: %v", err)
		}

		sawReason := ""
		done := false
		deadline := time.After(3 * time.Second)
		for !done {
			select {
			case ev := <-prov.Events():
				if ev.Kind == realtime.EventWarning && ev.ReasonCode != "" {
					sawReason = ev.ReasonCode
				}
				if ev.Kind == realtime.EventTurnComplete {
					done = true
				}
				if ev.Kind == realtime.EventError {
					t.Fatalf("%s: unexpected EventError: %v", name, ev.Err)
				}
			case <-deadline:
				t.Fatalf("%s: timed out waiting for EventTurnComplete", name)
			}
		}
		if sawReason != wantReason {
			t.Fatalf("%s: warning reason = %q, want %q", name, sawReason, wantReason)
		}
		if got := llmCalls.Load(); got != wantLLMCalls {
			t.Fatalf("%s: LLM HTTP calls = %d, want %d", name, got, wantLLMCalls)
		}
	}

	// 1. Empty / [BLANK_AUDIO] STT MUST NEVER inject synthetic prompt or call LLM!
	runVoiceCase("blank_audio", "[BLANK_AUDIO]", false, "stt_empty_or_noise", 0)
	runVoiceCase("empty", "   ...  ", false, "stt_empty_or_noise", 0)

	// 2. Opt-in ConfirmShortUtterance intercepts "嗯" before LLM call, while disabled lets it through.
	runVoiceCase("short_blocked", "嗯", true, "stt_short_confirm", 0)
	runVoiceCase("short_allowed_when_off", "保存", false, "", 1)

	// 3. Emergency stop word ALWAYS bypasses ConfirmShortUtterance!
	runVoiceCase("stop_exempt", "停止", true, "", 1)
}

func TestV053AtomicHistoryBlockPruningAndResponsesTypeMessage(t *testing.T) {
	// 1. Atomic block pruning preserves (user, assistant) pair integrity and enforces byte ceiling.
	var hist []chatHistoryItem
	for i := 0; i < 15; i++ {
		hist = appendAndPruneHistory(hist, "user-"+strings.Repeat("x", 10), "assistant-"+strings.Repeat("y", 10))
		if len(hist)%2 != 0 {
			t.Fatalf("history length became odd (%d) after turn %d", len(hist), i)
		}
		for j := 0; j < len(hist); j += 2 {
			if hist[j].Role != "user" || hist[j+1].Role != "assistant" {
				t.Fatalf("broken user/assistant alternation at index %d: %+v", j, hist)
			}
		}
	}
	// After 13 pairs (>12 cap), block-prune drops 6 pairs -> 7 pairs, then +2 more = 9 pairs (18 items).
	if len(hist) != 18 {
		t.Fatalf("expected block-pruned history len=18 (9 pairs), got %d", len(hist))
	}

	// Hard byte ceiling enforcement.
	big := strings.Repeat("a", 20*1024)
	hist = nil
	for i := 0; i < 6; i++ {
		hist = appendAndPruneHistory(hist, big, big)
	}
	if total := historyTotalBytes(hist); total > maxHistoryBytes {
		t.Fatalf("history total bytes %d exceeded ceiling %d", total, maxHistoryBytes)
	}
	if len(hist)%2 != 0 {
		t.Fatalf("byte-pruned history broke pair alternation: len=%d", len(hist))
	}

	// 2. /v1/responses contract: explicit "type":"message" on input items, zero prompt_cache_key on loopback.
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"hello"}]}]}`))
	}))
	defer srv.Close()

	cfg := config.DefaultConfig()
	cfg.Share.DefaultShareMode = domain.ShareDisabled
	cfg.Provider.Active = config.ProviderCustom
	cfg.Provider.CustomProtocol = config.CustomProtocolOpenAIResponses
	cfg.Provider.CustomBaseURL = srv.URL + "/v1"
	cfg.Provider.CustomModel = "gpt-6.2-sol"
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{SessionID: "sess-resp", Epoch: 1, Config: cfg})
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
	<-prov.Events()
	if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{SessionID: pol.SessionID(), Epoch: 1, TurnID: "tr1", Text: "hi"}); err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}
	for ev := range prov.Events() {
		if ev.Kind == realtime.EventTurnComplete {
			break
		}
		if ev.Kind == realtime.EventError {
			t.Fatalf("EventError: %v", ev.Err)
		}
	}
	if _, leaked := gotBody["prompt_cache_key"]; leaked {
		t.Fatalf("loopback /v1/responses must not send prompt_cache_key: %+v", gotBody)
	}
	items, _ := gotBody["input"].([]any)
	if len(items) != 1 {
		t.Fatalf("expected 1 input item, got %+v", gotBody["input"])
	}
	m0, _ := items[0].(map[string]any)
	if m0["type"] != "message" || m0["role"] != "user" {
		t.Fatalf("expected type:message role:user, got %+v", m0)
	}
}

type blockingSTT struct {
	started chan struct{}
	release chan struct{}
	text    string
}

func (b blockingSTT) Transcribe(_ context.Context, _ []byte, _ int) (string, error) {
	select {
	case b.started <- struct{}{}:
	default:
	}
	<-b.release
	return b.text, nil
}

func TestV053SupersededSTTTurnDropsStaleEvents(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"fresh reply"}}]}`))
	}))
	defer srv.Close()

	cfg := config.DefaultConfig()
	cfg.Share.DefaultShareMode = domain.ShareDisabled
	cfg.Provider.Active = config.ProviderCustom
	cfg.Provider.CustomBaseURL = srv.URL + "/v1"
	cfg.Provider.CustomModel = "local-vlm"
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{SessionID: "sess-sup", Epoch: 1, Config: cfg})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}

	stt := blockingSTT{
		started: make(chan struct{}, 1),
		release: make(chan struct{}),
		text:    "[BLANK_AUDIO]",
	}
	prov, err := NewProvider(Options{Secrets: config.NewMemorySecretStore(), STT: stt})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	defer func() { _ = prov.Close() }()
	if err := prov.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	<-prov.Events() // EventSessionReady

	// Turn 1: slow voice turn that will return [BLANK_AUDIO] AFTER turn 2 supersedes it (Codex B P2-6).
	if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: pol.SessionID(), Epoch: 1, TurnID: "stale-voice", AudioPCM16: [][]byte{{1, 2, 3, 4}},
	}); err != nil {
		t.Fatalf("SubmitTurn(1): %v", err)
	}
	<-stt.started

	// Turn 2 supersedes Turn 1 in the SAME epoch!
	if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: pol.SessionID(), Epoch: 1, TurnID: "fresh-text", Text: "hello world",
	}); err != nil {
		t.Fatalf("SubmitTurn(2): %v", err)
	}
	close(stt.release)

	done := false
	deadline := time.After(3 * time.Second)
	for !done {
		select {
		case ev := <-prov.Events():
			if ev.TurnID == "stale-voice" {
				t.Fatalf("superseded voice turn leaked stale event: %+v", ev)
			}
			if ev.Kind == realtime.EventTurnComplete && ev.TurnID == "fresh-text" {
				done = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for fresh-text TurnComplete")
		}
	}
}
