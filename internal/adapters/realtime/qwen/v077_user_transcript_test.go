package qwen

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

func TestV077_QwenUserInputAudioTranscriptionCompleted(t *testing.T) {
	pol, secrets := buildQwenPolicy(t, config.QwenRegionCN, "ws-v077-ut", false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }()
		send := func(v any) {
			b, _ := json.Marshal(v)
			_ = c.Write(r.Context(), websocket.MessageText, b)
		}
		send(map[string]any{"type": "session.created", "session": map[string]any{"id": "s-ut"}})
		_, _, _ = c.Read(r.Context())
		send(map[string]any{"type": "session.updated", "session": map[string]any{"id": "s-ut", "turn_detection": nil}})

		for {
			_, data, err := c.Read(r.Context())
			if err != nil {
				return
			}
			var msg map[string]any
			if json.Unmarshal(data, &msg) != nil {
				continue
			}
			switch msg["type"] {
			case "response.create":
				// 1. Empty and whitespace transcripts MUST be ignored.
				send(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "transcript": ""})
				send(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "transcript": "   "})
				// 2. Arriving BEFORE response.created (while phaseAwaitingResponse).
				send(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "transcript": "打开浏览器"})
				// 3. Arriving DURING phaseGenerating.
				send(map[string]any{"type": "response.created", "response": map[string]any{"id": "resp-ut-1"}})
				send(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "transcript": "打开设置"})
				send(map[string]any{"type": "response.done", "response": map[string]any{"id": "resp-ut-1", "status": "completed"}})
			}
		}
	}))
	defer srv.Close()

	p, err := NewProvider(Options{Secrets: secrets, HandshakeTimeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	p.testDialURL = wsURLForHTTPServer(srv)
	p.testHTTPClient = srv.Client()
	defer func() { _ = p.Close() }()

	if err := p.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	ev, ok := waitEvent(t, p.Events(), time.Second)
	if !ok || ev.Kind != realtime.EventSessionReady {
		t.Fatalf("expected EventSessionReady, got %+v ok=%v", ev, ok)
	}
	if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: pol.SessionID(),
		Epoch:     1,
		TurnID:    "turn-ut-1",
		Text:      "hi",
	}); err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}

	var got []realtime.Event
	deadline := time.After(2 * time.Second)
	for {
		select {
		case e := <-p.Events():
			if e.Kind == realtime.EventUserTranscript {
				got = append(got, e)
			}
			if e.Kind == realtime.EventTurnComplete {
				if len(got) != 2 {
					t.Fatalf("expected 2 EventUserTranscript events, got %d: %+v", len(got), got)
				}
				if got[0].Text != "打开浏览器" || got[0].Epoch != 1 || got[0].TurnID != "turn-ut-1" || got[0].ResponseID != "" {
					t.Fatalf("unexpected first EventUserTranscript (pre-response.created): %+v", got[0])
				}
				if got[1].Text != "打开设置" || got[1].Epoch != 1 || got[1].TurnID != "turn-ut-1" || got[1].ResponseID != "resp-ut-1" {
					t.Fatalf("unexpected second EventUserTranscript (during generating): %+v", got[1])
				}
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for turn complete; got=%+v", got)
		}
	}
}

func TestV077_QwenUserTranscriptIgnoredWhenNoLiveTurn(t *testing.T) {
	pol, secrets := buildQwenPolicy(t, config.QwenRegionCN, "ws-v077-ut-stale", false)
	p, err := NewProvider(Options{Secrets: secrets})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	defer func() { _ = p.Close() }()
	p.policy = pol
	p.maxRevokedEpoch = 1
	p.activeTurn = &qwenTurnState{
		seq:       1,
		sessionID: pol.SessionID(),
		turnID:    "turn-revoked",
		epoch:     1,
		phase:     phaseGenerating,
	}
	p.handleServerEvent(context.Background(), serverEvent{
		Type:       "conversation.item.input_audio_transcription.completed",
		Transcript: "stale command",
	})
	select {
	case ev := <-p.Events():
		t.Fatalf("expected stale transcript to be dropped, got %+v", ev)
	default:
	}
}

func TestV077_QwenSessionUpdateTranscriptionAndItemIDCancelIsolation(t *testing.T) {
	gotSessionUpdate := make(chan map[string]any, 1)
	turn1Created := make(chan struct{}, 1)
	turn2Done := make(chan struct{}, 1)

	pol, secrets := buildQwenPolicy(t, config.QwenRegionCN, "ws-v077-ut-item", false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }()
		send := func(v any) {
			b, _ := json.Marshal(v)
			_ = c.Write(r.Context(), websocket.MessageText, b)
		}
		send(map[string]any{"type": "session.created", "session": map[string]any{"id": "s-ut-item"}})
		_, suData, err := c.Read(r.Context())
		if err != nil {
			return
		}
		var su map[string]any
		_ = json.Unmarshal(suData, &su)
		gotSessionUpdate <- su
		send(map[string]any{"type": "session.updated", "session": map[string]any{"id": "s-ut-item", "turn_detection": nil}})

		commitCount := 0
		respCount := 0
		for {
			_, data, err := c.Read(r.Context())
			if err != nil {
				return
			}
			var msg map[string]any
			if json.Unmarshal(data, &msg) != nil {
				continue
			}
			switch msg["type"] {
			case "input_audio_buffer.commit":
				commitCount++
				if commitCount == 1 {
					send(map[string]any{"type": "input_audio_buffer.committed", "item_id": "item-qwen-1"})
				} else if commitCount == 2 {
					send(map[string]any{"type": "input_audio_buffer.committed", "item_id": "item-qwen-2"})
				}
			case "response.create":
				respCount++
				if respCount == 1 {
					send(map[string]any{"type": "response.created", "response": map[string]any{"id": "resp-q-1"}})
					select {
					case turn1Created <- struct{}{}:
					default:
					}
				} else if respCount == 2 {
					send(map[string]any{"type": "response.created", "response": map[string]any{"id": "resp-q-2"}})
					// Delayed transcript from cancelled Turn 1 MUST be dropped.
					send(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": "item-qwen-1", "transcript": "旧回合语音"})
					// Unknown item_id after cancellation MUST be dropped.
					send(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": "item-unknown-cancelled", "transcript": "未知旧语音"})
					// Turn 2's committed item_id MUST be delivered under Turn 2's exact epoch/turnID.
					send(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": "item-qwen-2", "transcript": "打开终端"})
					send(map[string]any{"type": "response.done", "response": map[string]any{"id": "resp-q-2", "status": "completed"}})
					select {
					case turn2Done <- struct{}{}:
					default:
					}
				}
			}
		}
	}))
	defer srv.Close()

	p, err := NewProvider(Options{Secrets: secrets, HandshakeTimeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	if got := p.Capabilities().UserTranscriptCap; got != realtime.UserTranscriptBatchFinal {
		t.Fatalf("expected UserTranscriptBatchFinal capability, got %v", got)
	}
	p.testDialURL = wsURLForHTTPServer(srv)
	p.testHTTPClient = srv.Client()
	defer func() { _ = p.Close() }()

	if err := p.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect: %v", err)
	}

	select {
	case su := <-gotSessionUpdate:
		sess := su["session"].(map[string]any)
		tx, ok := sess["input_audio_transcription"].(map[string]any)
		if !ok || tx["model"] != "gummy-realtime-v1" {
			t.Fatalf("expected session.input_audio_transcription.model=gummy-realtime-v1, got %#v", sess["input_audio_transcription"])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for session.update")
	}

	ev, ok := waitEvent(t, p.Events(), time.Second)
	if !ok || ev.Kind != realtime.EventSessionReady {
		t.Fatalf("expected EventSessionReady, got %+v ok=%v", ev, ok)
	}

	pcm := [][]byte{make([]byte, 320)}
	if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID:  pol.SessionID(),
		Epoch:      1,
		TurnID:     "turn-cancel-1",
		AudioPCM16: pcm,
	}); err != nil {
		t.Fatalf("SubmitTurn turn 1: %v", err)
	}
	<-turn1Created

	if err := p.CancelTurn(context.Background(), 1, 2); err != nil {
		t.Fatalf("CancelTurn: %v", err)
	}
	if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID:  pol.SessionID(),
		Epoch:      2,
		TurnID:     "turn-live-2",
		AudioPCM16: pcm,
	}); err != nil {
		t.Fatalf("SubmitTurn turn 2: %v", err)
	}
	<-turn2Done

	var got []realtime.Event
	deadline := time.After(2 * time.Second)
	for {
		select {
		case e := <-p.Events():
			if e.Kind == realtime.EventUserTranscript {
				got = append(got, e)
			}
			if e.Kind == realtime.EventTurnComplete {
				if len(got) != 1 {
					t.Fatalf("expected 1 EventUserTranscript (turn 2 only), got %d: %+v", len(got), got)
				}
				if got[0].Text != "打开终端" || got[0].Epoch != 2 || got[0].TurnID != "turn-live-2" {
					t.Fatalf("unexpected EventUserTranscript: %+v", got[0])
				}
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for turn 2 complete; got=%+v", got)
		}
	}
}

func TestV077_QwenCompletedTurnItemAttributedToOriginalTurnAndPreCommitDropped(t *testing.T) {
	pol, secrets := buildQwenPolicy(t, config.QwenRegionCN, "ws-v077-ut-orig", false)
	p, err := NewProvider(Options{Secrets: secrets})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	defer func() { _ = p.Close() }()
	p.policy = pol

	// Item 1 bound to completed (unrevoked) Turn 1; Turn 2 is now uploading (not committed yet).
	p.recordAudioItemLocked("item-t1", qwenAudioItemMeta{
		sessionID: pol.SessionID(),
		epoch:     1,
		turnID:    "turn-1",
		seq:       1,
	})
	p.activeTurn = &qwenTurnState{
		seq:       2,
		sessionID: pol.SessionID(),
		turnID:    "turn-2",
		epoch:     2,
		phase:     phaseUploading,
	}

	// Unknown item_id while Turn 2 is pre-commit MUST be dropped.
	p.handleServerEvent(context.Background(), serverEvent{
		Type:       "conversation.item.input_audio_transcription.completed",
		ItemID:     "item-precommit-unknown",
		Transcript: "should drop",
	})
	select {
	case ev := <-p.Events():
		t.Fatalf("expected unknown item_id during pre-commit to be dropped, got %+v", ev)
	default:
	}

	// Known unrevoked item-t1 MUST emit with Turn 1's exact provenance, never Turn 2's.
	p.handleServerEvent(context.Background(), serverEvent{
		Type:       "conversation.item.input_audio_transcription.completed",
		ItemID:     "item-t1",
		Transcript: "turn one speech",
	})
	ev, ok := waitEvent(t, p.Events(), time.Second)
	if !ok || ev.Kind != realtime.EventUserTranscript || ev.Epoch != 1 || ev.TurnID != "turn-1" || ev.ResponseID != "" || ev.Text != "turn one speech" {
		t.Fatalf("unexpected transcript event for item-t1: %+v ok=%v", ev, ok)
	}
}
