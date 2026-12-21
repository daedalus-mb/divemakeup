package openai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

func TestV077_OpenAIUserInputAudioTranscriptionCompleted(t *testing.T) {
	turnACreated := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"session.created","session":{"id":"sess_ut"}}`))

		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var ev map[string]any
			if json.Unmarshal(data, &ev) != nil {
				continue
			}
			switch ev["type"] {
			case "session.update":
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"session.updated","session":{"id":"sess_ut"}}`))
			case "response.create":
				turnHint := ""
				if respObj, ok := ev["response"].(map[string]any); ok {
					if meta, ok := respObj["metadata"].(map[string]any); ok {
						if tid, ok := meta["dive_turn_id"].(string); ok {
							turnHint = tid
						}
					}
				}
				if turnHint == "turn-ut-1" {
					// Empty & whitespace transcripts MUST be ignored.
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"conversation.item.input_audio_transcription.completed","transcript":""}`))
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"conversation.item.input_audio_transcription.completed","transcript":"   "}`))
					// Arriving BEFORE response.created.
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"conversation.item.input_audio_transcription.completed","transcript":"open google.com"}`))
					// Arriving DURING response generation.
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.created","response":{"id":"resp_ut_1","metadata":{"dive_turn_id":"turn-ut-1"}}}`))
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"conversation.item.input_audio_transcription.completed","transcript":"open settings"}`))
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.done","response":{"id":"resp_ut_1","status":"completed"}}`))
					select {
					case turnACreated <- struct{}{}:
					default:
					}
				}
			}
		}
	}))
	defer srv.Close()

	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyOpenAIAPIKey, []byte("sk-test"))
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderOpenAI
	pol, _ := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-ut",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	prov, _ := NewProvider(Options{
		Secrets:     secrets,
		testDialURL: "ws" + strings.TrimPrefix(srv.URL, "http"),
	})
	defer func() { _ = prov.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := prov.Connect(ctx, pol); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := prov.SubmitTurn(ctx, realtime.TurnInput{SessionID: pol.SessionID(), Epoch: 1, TurnID: "turn-ut-1", Text: "hi"}); err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}
	<-turnACreated

	var got []realtime.Event
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-prov.Events():
			if ev.Kind == realtime.EventUserTranscript {
				got = append(got, ev)
			}
			if ev.Kind == realtime.EventTurnComplete {
				if len(got) != 2 {
					t.Fatalf("expected 2 EventUserTranscript events, got %d: %+v", len(got), got)
				}
				if got[0].Text != "open google.com" || got[0].Epoch != 1 || got[0].TurnID != "turn-ut-1" || got[0].ResponseID != "" {
					t.Fatalf("unexpected first EventUserTranscript: %+v", got[0])
				}
				if got[1].Text != "open settings" || got[1].Epoch != 1 || got[1].TurnID != "turn-ut-1" || got[1].ResponseID != "resp_ut_1" {
					t.Fatalf("unexpected second EventUserTranscript: %+v", got[1])
				}
				// Verify CancelTurn(1, 2) clears activeTurnID and blocks stale transcripts.
				if err := prov.CancelTurn(ctx, 1, 2); err != nil {
					t.Fatalf("CancelTurn: %v", err)
				}
				prov.handleServerFrame(ctx, []byte(`{"type":"conversation.item.input_audio_transcription.completed","transcript":"stale after cancel"}`))
				select {
				case extra := <-prov.Events():
					t.Fatalf("expected stale transcript after CancelTurn to be dropped, got %+v", extra)
				default:
				}
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for turn complete; got=%+v", got)
		}
	}
}

func TestV077_OpenAISessionUpdateTranscriptionAndItemIDCancelIsolation(t *testing.T) {
	gotSessionUpdate := make(chan map[string]any, 1)
	turn1Committed := make(chan struct{}, 1)
	turn2Proceed := make(chan struct{}, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"session.created","session":{"id":"sess_ut2"}}`))

		commitCount := 0
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var ev map[string]any
			if json.Unmarshal(data, &ev) != nil {
				continue
			}
			switch ev["type"] {
			case "session.update":
				gotSessionUpdate <- ev
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"session.updated","session":{"id":"sess_ut2"}}`))
			case "input_audio_buffer.commit":
				commitCount++
				if commitCount == 1 {
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"input_audio_buffer.committed","item_id":"item_turn1"}`))
				} else if commitCount == 2 {
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"input_audio_buffer.committed","item_id":"item_turn2"}`))
				}
			case "response.create":
				turnHint := ""
				if respObj, ok := ev["response"].(map[string]any); ok {
					if meta, ok := respObj["metadata"].(map[string]any); ok {
						if tid, ok := meta["dive_turn_id"].(string); ok {
							turnHint = tid
						}
					}
				}
				switch turnHint {
				case "turn-cancel-1":
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.created","response":{"id":"resp_cancel_1","metadata":{"dive_turn_id":"turn-cancel-1"}}}`))
					select {
					case turn1Committed <- struct{}{}:
					default:
					}
				case "turn-live-2":
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.created","response":{"id":"resp_live_2","metadata":{"dive_turn_id":"turn-live-2"}}}`))
					// Delayed transcript bearing Turn 1's cancelled item_id MUST be dropped (even with resp_live_2).
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"conversation.item.input_audio_transcription.completed","item_id":"item_turn1","transcript":"stale cancelled speech"}`))
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"conversation.item.input_audio_transcription.completed","item_id":"item_turn1","response_id":"resp_live_2","transcript":"spoofed resp_id stale speech"}`))
					// Unknown item_id after a cancellation MUST also be dropped.
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"conversation.item.input_audio_transcription.completed","item_id":"item_orphan_after_cancel","transcript":"orphan speech"}`))
					// Turn 2's own committed item_id MUST be emitted under Turn 2's exact provenance.
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"conversation.item.input_audio_transcription.completed","item_id":"item_turn2","transcript":"open browser"}`))
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.done","response":{"id":"resp_live_2","status":"completed"}}`))
					select {
					case turn2Proceed <- struct{}{}:
					default:
					}
				}
			}
		}
	}))
	defer srv.Close()

	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyOpenAIAPIKey, []byte("sk-test"))
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderOpenAI
	pol, _ := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-ut2",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	prov, _ := NewProvider(Options{
		Secrets:     secrets,
		testDialURL: "ws" + strings.TrimPrefix(srv.URL, "http"),
	})
	defer func() { _ = prov.Close() }()

	if got := prov.Capabilities().UserTranscriptCap; got != realtime.UserTranscriptBatchFinal {
		t.Fatalf("expected UserTranscriptBatchFinal capability, got %v", got)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := prov.Connect(ctx, pol); err != nil {
		t.Fatalf("Connect: %v", err)
	}

	select {
	case su := <-gotSessionUpdate:
		sess := su["session"].(map[string]any)
		audioObj := sess["audio"].(map[string]any)
		inAudio := audioObj["input"].(map[string]any)
		tx, ok := inAudio["transcription"].(map[string]any)
		if !ok || tx["model"] != "gpt-4o-mini-transcribe" {
			t.Fatalf("expected audio.input.transcription.model=gpt-4o-mini-transcribe, got %#v", inAudio["transcription"])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for session.update")
	}

	pcm := [][]byte{make([]byte, 320)}
	if err := prov.SubmitTurn(ctx, realtime.TurnInput{SessionID: pol.SessionID(), Epoch: 1, TurnID: "turn-cancel-1", AudioPCM16: pcm}); err != nil {
		t.Fatalf("SubmitTurn turn 1: %v", err)
	}
	<-turn1Committed

	// Wait briefly until readLoop records item_turn1 before testing CancelTurn revocation.
	bindDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(bindDeadline) {
		prov.mu.Lock()
		_, bound := prov.audioItemBindings["item_turn1"]
		prov.mu.Unlock()
		if bound {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if err := prov.CancelTurn(ctx, 1, 2); err != nil {
		t.Fatalf("CancelTurn: %v", err)
	}
	if err := prov.SubmitTurn(ctx, realtime.TurnInput{SessionID: pol.SessionID(), Epoch: 2, TurnID: "turn-live-2", AudioPCM16: pcm}); err != nil {
		t.Fatalf("SubmitTurn turn 2: %v", err)
	}
	<-turn2Proceed

	var got []realtime.Event
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-prov.Events():
			if ev.Kind == realtime.EventUserTranscript {
				got = append(got, ev)
			}
			if ev.Kind == realtime.EventTurnComplete {
				if len(got) != 1 {
					t.Fatalf("expected exactly 1 EventUserTranscript (turn 2 only), got %d: %+v", len(got), got)
				}
				if got[0].Text != "open browser" || got[0].Epoch != 2 || got[0].TurnID != "turn-live-2" {
					t.Fatalf("unexpected EventUserTranscript: %+v", got[0])
				}
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for turn 2 complete; got=%+v", got)
		}
	}
}

func TestV077_OpenAILateCommitAckAfterCancelBecomesRevokedTombstone(t *testing.T) {
	pol, _ := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config: func() config.Config {
			c := config.DefaultConfig()
			c.Provider.Active = config.ProviderOpenAI
			return c
		}(),
		SessionID:       "sess-late-commit",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyOpenAIAPIKey, []byte("sk-test"))
	prov, err := NewProvider(Options{Secrets: secrets})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	defer func() { _ = prov.Close() }()

	prov.mu.Lock()
	prov.policy = pol
	prov.connected = true
	b1 := &turnBinding{Epoch: 1, TurnID: "t1"}
	prov.pendingAudioCommits = append(prov.pendingAudioCommits, b1)
	prov.mu.Unlock()

	if err := prov.CancelTurn(context.Background(), 1, 2); err != nil {
		t.Fatalf("CancelTurn: %v", err)
	}
	// Turn 2 becomes active while Turn 1's commit ack arrives late.
	prov.mu.Lock()
	prov.activeEpoch = 2
	prov.activeTurnID = "t2"
	prov.mu.Unlock()

	prov.handleServerFrame(context.Background(), []byte(`{"type":"input_audio_buffer.committed","item_id":"item_late_1"}`))
	prov.handleServerFrame(context.Background(), []byte(`{"type":"conversation.item.input_audio_transcription.completed","item_id":"item_late_1","transcript":"delayed turn 1"}`))

	select {
	case ev := <-prov.Events():
		t.Fatalf("expected late commit transcript from revoked turn to be dropped, got %+v", ev)
	default:
	}
}
