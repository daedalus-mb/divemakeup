package qwen

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

func TestV053QwenSingleTransactionToolCallReconciliation(t *testing.T) {
	pol, secrets := buildQwenPolicy(t, config.QwenRegionCN, "ws-v053-rec", false)

	validArgs1 := `{"observation_id":"obs-rec","space":"frame_px","annotations":[{"op":"circle","points":[{"x":120,"y":140}],"radius":24,"color":"#3566F0"}]}`
	validArgs2 := `{"observation_id":"obs-rec","space":"frame_px","annotations":[{"op":"pointer","points":[{"x":300,"y":200}]}]}`

	var mu sync.Mutex
	var fcoByCallID = map[string]int{}
	var fcoOKByCallID = map[string]bool{}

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
		send(map[string]any{"type": "session.created", "session": map[string]any{"id": "sess-s1"}})

		rcCount := 0
		for {
			_, raw, err := c.Read(r.Context())
			if err != nil {
				return
			}
			var ev map[string]any
			_ = json.Unmarshal(raw, &ev)
			switch ev["type"] {
			case "session.update":
				send(map[string]any{"type": "session.updated", "session": map[string]any{"id": "sess-s1", "turn_detection": nil}})
			case "input_audio_buffer.commit":
				send(map[string]any{"type": "input_audio_buffer.committed", "item_id": "item-rec"})
			case "conversation.item.create":
				if item, ok := ev["item"].(map[string]any); ok && item["type"] == "function_call_output" {
					cid, _ := item["call_id"].(string)
					outStr, _ := item["output"].(string)
					var outObj struct {
						OK bool `json:"ok"`
					}
					_ = json.Unmarshal([]byte(outStr), &outObj)
					mu.Lock()
					fcoByCallID[cid]++
					fcoOKByCallID[cid] = outObj.OK
					mu.Unlock()
				}
			case "response.create":
				rcCount++
				switch rcCount {
				case 1:
					send(map[string]any{"type": "response.created", "response": map[string]any{"id": "resp-rec-1"}})
					// call-1: truncated/malformed .done -> MUST NOT occupy seenCalls permanently; recovers from response.done.output!
					send(map[string]any{
						"type":        "response.function_call_arguments.done",
						"response_id": "resp-rec-1",
						"call_id":     "call-1",
						"name":        AnnotateScreenToolName,
						"arguments":   `{"observation_id":"obs-rec","space":"frame_px","annotations":[`,
					})
					// call-2: normal valid .done -> MUST NOT duplicate when also repeated in output_item.done & response.done.output!
					send(map[string]any{
						"type":        "response.function_call_arguments.done",
						"response_id": "resp-rec-1",
						"call_id":     "call-2",
						"name":        AnnotateScreenToolName,
						"arguments":   validArgs2,
					})
					send(map[string]any{
						"type":        "response.output_item.done",
						"response_id": "resp-rec-1",
						"item": map[string]any{
							"type":      "function_call",
							"call_id":   "call-2",
							"name":      AnnotateScreenToolName,
							"arguments": validArgs2,
						},
					})
					// call-3: only sent via output_item.added + deltas (NO .done event, NO output item) -> recovers from delta buffer!
					send(map[string]any{
						"type":        "response.output_item.added",
						"response_id": "resp-rec-1",
						"item": map[string]any{
							"type":    "function_call",
							"call_id": "call-3",
							"name":    AnnotateScreenToolName,
						},
					})
					send(map[string]any{
						"type":        "response.function_call_arguments.delta",
						"response_id": "resp-rec-1",
						"call_id":     "call-3",
						"delta":       validArgs2[:20],
					})
					send(map[string]any{
						"type":        "response.function_call_arguments.delta",
						"response_id": "resp-rec-1",
						"call_id":     "call-3",
						"delta":       validArgs2[20:],
					})
					// call-4: malformed .done with NO recovery anywhere -> single rejected function_call_output at response.done!
					send(map[string]any{
						"type":        "response.function_call_arguments.done",
						"response_id": "resp-rec-1",
						"call_id":     "call-4",
						"name":        AnnotateScreenToolName,
						"arguments":   `{broken`,
					})
					// Final response.done with authoritative output containing call-1 (repaired) and call-2 (already dispatched).
					send(map[string]any{
						"type": "response.done",
						"response": map[string]any{
							"id":     "resp-rec-1",
							"status": "completed",
							"output": []map[string]any{
								{"type": "function_call", "call_id": "call-1", "name": AnnotateScreenToolName, "arguments": validArgs1},
								{"type": "function_call", "call_id": "call-2", "name": AnnotateScreenToolName, "arguments": validArgs2},
							},
						},
					})
				case 2:
					send(map[string]any{"type": "response.created", "response": map[string]any{"id": "resp-rec-2"}})
					send(map[string]any{"type": "response.text.done", "response_id": "resp-rec-2", "text": "Highlighted cleanly."})
					send(map[string]any{"type": "response.done", "response": map[string]any{"id": "resp-rec-2", "status": "completed"}})
				}
			}
		}
	}))
	defer srv.Close()

	prov, err := NewProvider(Options{Secrets: secrets})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	prov.testDialURL = wsURLForHTTPServer(srv)
	prov.testHTTPClient = srv.Client()
	defer func() { _ = prov.Close() }()

	if err := prov.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	_, _ = waitEvent(t, prov.Events(), time.Second) // EventSessionReady

	obs := makePhysicalObs(t, pol.SessionID(), "obs-rec", 1)
	if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID:   pol.SessionID(),
		Epoch:       1,
		TurnID:      "turn-rec",
		Text:        "reconcile test",
		Observation: &obs,
	}); err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}

	batchCount := 0
	turnDone := false
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) && !turnDone {
		ev, ok := waitEvent(t, prov.Events(), time.Second)
		if !ok {
			t.Fatal("events closed prematurely")
		}
		switch ev.Kind {
		case realtime.EventAnnotationBatch:
			batchCount++
			if ev.ApplyResultCh != nil {
				ev.ApplyResultCh <- realtime.AnnotationApplyResult{Applied: true, Count: len(ev.Annotations)}
			}
		case realtime.EventTurnComplete:
			turnDone = true
		case realtime.EventError:
			t.Fatalf("unexpected EventError: %v (%s)", ev.Err, ev.ReasonCode)
		}
	}
	if !turnDone {
		t.Fatal("timed out waiting for EventTurnComplete")
	}
	// Exactly 3 valid calls: call-1 (recovered from response.done.output), call-2 (once), call-3 (recovered from deltas).
	if batchCount != 3 {
		t.Fatalf("expected exactly 3 EventAnnotationBatch events (at-most-once each), got %d", batchCount)
	}

	mu.Lock()
	defer mu.Unlock()
	for _, cid := range []string{"call-1", "call-2", "call-3", "call-4"} {
		if fcoByCallID[cid] != 1 {
			t.Fatalf("call_id=%s sent %d function_call_output frames, want exactly 1", cid, fcoByCallID[cid])
		}
	}
	if !fcoOKByCallID["call-1"] || !fcoOKByCallID["call-2"] || !fcoOKByCallID["call-3"] {
		t.Fatalf("expected call-1..3 ok=true, got %+v", fcoOKByCallID)
	}
	if fcoOKByCallID["call-4"] {
		t.Fatal("expected unrecovered malformed call-4 to send ok=false")
	}
}

func TestV053QwenOversizedAndOverflowedToolArgsFailClosed(t *testing.T) {
	pol, secrets := buildQwenPolicy(t, config.QwenRegionCN, "ws-v053-ovf", false)
	validArgs := `{"observation_id":"obs-ovf","space":"frame_px","annotations":[{"op":"pointer","points":[{"x":100,"y":100}]}]}`
	oversizedArgs := `{"observation_id":"obs-ovf","pad":"` + strings.Repeat("A", MaxToolArgumentsBytes+128) + `"}`

	var mu sync.Mutex
	fcoOK := map[string]bool{}
	fcoCount := map[string]int{}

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
		send(map[string]any{"type": "session.created", "session": map[string]any{"id": "sess-ovf"}})
		rc := 0
		for {
			_, raw, err := c.Read(r.Context())
			if err != nil {
				return
			}
			var ev map[string]any
			_ = json.Unmarshal(raw, &ev)
			switch ev["type"] {
			case "session.update":
				send(map[string]any{"type": "session.updated", "session": map[string]any{"id": "sess-ovf", "turn_detection": nil}})
			case "input_audio_buffer.commit":
				send(map[string]any{"type": "input_audio_buffer.committed", "item_id": "item-ovf"})
			case "conversation.item.create":
				if item, ok := ev["item"].(map[string]any); ok && item["type"] == "function_call_output" {
					cid, _ := item["call_id"].(string)
					outStr, _ := item["output"].(string)
					var o struct {
						OK bool `json:"ok"`
					}
					_ = json.Unmarshal([]byte(outStr), &o)
					mu.Lock()
					fcoCount[cid]++
					fcoOK[cid] = o.OK
					mu.Unlock()
				}
			case "response.create":
				rc++
				if rc == 1 {
					send(map[string]any{"type": "response.created", "response": map[string]any{"id": "resp-ovf-1"}})
					// call-big: valid delta buffer BUT oversized terminal .done MUST NOT rescue via delta fallback (Codex B P1-4)!
					send(map[string]any{"type": "response.output_item.added", "response_id": "resp-ovf-1", "item": map[string]any{"type": "function_call", "call_id": "call-big", "name": AnnotateScreenToolName}})
					send(map[string]any{"type": "response.function_call_arguments.delta", "response_id": "resp-ovf-1", "call_id": "call-big", "delta": validArgs})
					send(map[string]any{"type": "response.function_call_arguments.done", "response_id": "resp-ovf-1", "call_id": "call-big", "name": AnnotateScreenToolName, "arguments": oversizedArgs})

					// call-delta-ovf: only deltas that overflow MaxToolArgumentsBytes -> must flush ok=false at response.done (Pi B P2-1)!
					send(map[string]any{"type": "response.output_item.added", "response_id": "resp-ovf-1", "item": map[string]any{"type": "function_call", "call_id": "call-delta-ovf", "name": AnnotateScreenToolName}})
					send(map[string]any{"type": "response.function_call_arguments.delta", "response_id": "resp-ovf-1", "call_id": "call-delta-ovf", "delta": oversizedArgs})

					send(map[string]any{"type": "response.done", "response": map[string]any{"id": "resp-ovf-1", "status": "completed"}})
				} else {
					send(map[string]any{"type": "response.created", "response": map[string]any{"id": "resp-ovf-2"}})
					send(map[string]any{"type": "response.text.done", "response_id": "resp-ovf-2", "text": "done"})
					send(map[string]any{"type": "response.done", "response": map[string]any{"id": "resp-ovf-2", "status": "completed"}})
				}
			}
		}
	}))
	defer srv.Close()

	prov, err := NewProvider(Options{Secrets: secrets})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	prov.testDialURL = wsURLForHTTPServer(srv)
	prov.testHTTPClient = srv.Client()
	defer func() { _ = prov.Close() }()
	if err := prov.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	_, _ = waitEvent(t, prov.Events(), time.Second)

	obs := makePhysicalObs(t, pol.SessionID(), "obs-ovf", 1)
	if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: pol.SessionID(), Epoch: 1, TurnID: "turn-ovf", Text: "check", Observation: &obs,
	}); err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}

	batchCount := 0
	for {
		ev, ok := waitEvent(t, prov.Events(), 3*time.Second)
		if !ok {
			t.Fatal("events closed early")
		}
		if ev.Kind == realtime.EventAnnotationBatch {
			batchCount++
		}
		if ev.Kind == realtime.EventTurnComplete {
			break
		}
	}
	if batchCount != 0 {
		t.Fatalf("oversized/overflowed calls must produce 0 annotation batches, got %d", batchCount)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, cid := range []string{"call-big", "call-delta-ovf"} {
		if fcoCount[cid] != 1 || fcoOK[cid] {
			t.Fatalf("call %s: count=%d ok=%v, want count=1 ok=false", cid, fcoCount[cid], fcoOK[cid])
		}
	}
}
