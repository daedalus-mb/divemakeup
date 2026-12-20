package openai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

func TestOpenAIRealtimeGAConnectTurnAnnotationsAndCancel(t *testing.T) {
	var gotAuth, gotBeta string
	gotSessionUpdate := make(chan map[string]any, 1)
	gotFuncOutput := make(chan string, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotBeta = r.Header.Get("OpenAI-Beta")
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()

		ctx := r.Context()
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"session.created","session":{"id":"sess_ga_1"}}`))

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
				select {
				case gotSessionUpdate <- ev:
				default:
				}
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"session.updated","session":{"id":"sess_ga_1","type":"realtime"}}`))
			case "conversation.item.create":
				if item, ok := ev["item"].(map[string]any); ok && item["type"] == "function_call_output" {
					if out, ok := item["output"].(string); ok {
						select {
						case gotFuncOutput <- out:
						default:
						}
					}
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
				created, _ := json.Marshal(map[string]any{
					"type": "response.created",
					"response": map[string]any{
						"id":       "resp_ga_1",
						"metadata": map[string]any{"dive_turn_id": turnHint},
					},
				})
				_ = conn.Write(ctx, websocket.MessageText, created)
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.output_audio_transcript.delta","response_id":"resp_ga_1","delta":"Click the blue button."}`))
				pcmB64 := base64.StdEncoding.EncodeToString([]byte{1, 2, 3, 4})
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.output_audio.delta","response_id":"resp_ga_1","delta":"`+pcmB64+`"}`))
				args := `{"observation_id":"obs-1","space":"frame_px","annotations":[{"op":"circle","points":[{"x":120,"y":240}],"radius":24,"color":"#3566F0"}]}`
				fnMsg, _ := json.Marshal(map[string]any{
					"type":        "response.function_call_arguments.done",
					"response_id": "resp_ga_1",
					"name":        AnnotateScreenToolName,
					"call_id":     "call_1",
					"arguments":   args,
				})
				_ = conn.Write(ctx, websocket.MessageText, fnMsg)
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.done","response":{"id":"resp_ga_1","usage":{"input_tokens":120,"output_tokens":45}}}`))
			}
		}
	}))
	defer srv.Close()

	secrets := config.NewMemorySecretStore()
	if err := secrets.Set(config.SecretKeyOpenAIAPIKey, []byte("sk-openai-test-canary")); err != nil {
		t.Fatalf("Set secret: %v", err)
	}

	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderOpenAI
	cfg.Provider.OpenAIModel = "gpt-realtime"
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-oai-1",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	prov, err := NewProvider(Options{
		Secrets:     secrets,
		testDialURL: wsURL,
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	defer func() { _ = prov.Close() }()

	caps := prov.Capabilities()
	if !caps.SupportsAudioInput || !caps.SupportsAudioOutput || !caps.SupportsStructuredAnnotations {
		t.Fatalf("unexpected capabilities: %+v", caps)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := prov.Connect(ctx, pol); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	// R01: OpenAI Realtime GA MUST NOT send deprecated OpenAI-Beta header.
	if gotAuth != "Bearer sk-openai-test-canary" {
		t.Fatalf("unexpected Authorization header: %q", gotAuth)
	}
	if gotBeta != "" {
		t.Fatalf("R01 REGRESSION: deprecated OpenAI-Beta header must not be sent, got %q", gotBeta)
	}

	select {
	case su := <-gotSessionUpdate:
		sess := su["session"].(map[string]any)
		if sess["type"] != "realtime" {
			t.Fatalf("R01: expected session.type=realtime, got %v", sess["type"])
		}
		if _, hasBetaModalities := sess["modalities"]; hasBetaModalities {
			t.Fatalf("R01: deprecated beta session.modalities must not be present")
		}
		om, ok := sess["output_modalities"].([]any)
		if !ok || len(om) != 1 || om[0] != "audio" {
			t.Fatalf("R01: expected GA output_modalities=[\"audio\"], got %v", sess["output_modalities"])
		}
		audioCfg, ok := sess["audio"].(map[string]any)
		if !ok {
			t.Fatalf("R01: expected nested GA session.audio object, got %v", sess["audio"])
		}
		inAudio := audioCfg["input"].(map[string]any)
		if inAudio["turn_detection"] != nil {
			t.Fatalf("expected manual turn_detection: null, got %v", inAudio["turn_detection"])
		}
		inFmt := inAudio["format"].(map[string]any)
		if inFmt["type"] != "audio/pcm" {
			t.Fatalf("expected GA input audio format type=audio/pcm, got %v", inFmt)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for session.update")
	}

	obs := &domain.ObservationSnapshot{
		ObservationID:   "obs-1",
		DisplayRevision: 1,
		TargetRevision:  1,
		Layout: domain.CompositionLayout{
			EncodedSize: domain.Size{Width: 1280, Height: 720},
			Tiles:       []domain.DisplayTransform{{DisplayID: "disp-1"}},
		},
		EncodedJPEG: []byte{0xff, 0xd8, 0xff, 0xd9},
	}
	if err := prov.SubmitTurn(ctx, realtime.TurnInput{
		SessionID:   pol.SessionID(),
		Epoch:       1,
		TurnID:      "turn-1",
		Text:        "Where do I click?",
		Observation: obs,
	}); err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}

	var gotText, gotAudio, gotAnnot, gotDone bool
	deadline := time.After(3 * time.Second)
	for !gotDone {
		select {
		case ev, ok := <-prov.Events():
			if !ok {
				t.Fatal("event channel closed prematurely")
			}
			switch ev.Kind {
			case realtime.EventTranscriptDelta:
				if strings.Contains(ev.Text, "blue button") && ev.TurnID == "turn-1" && ev.Epoch == 1 {
					gotText = true
				}
			case realtime.EventAudioDelta:
				if len(ev.AudioPCM16) == 4 && ev.TurnID == "turn-1" && ev.Epoch == 1 {
					gotAudio = true
				}
			case realtime.EventAnnotationBatch:
				if len(ev.Annotations) == 1 && ev.Annotations[0].Op == dsl.AnnotCircle && ev.AnnotationEnv.TurnID == "turn-1" {
					gotAnnot = true
				}
			case realtime.EventTurnComplete:
				gotDone = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for events: text=%v audio=%v annot=%v done=%v", gotText, gotAudio, gotAnnot, gotDone)
		}
	}
	if !gotText || !gotAudio || !gotAnnot {
		t.Fatalf("missing expected realtime events: text=%v audio=%v annot=%v", gotText, gotAudio, gotAnnot)
	}

	select {
	case out := <-gotFuncOutput:
		if !strings.Contains(out, `"ok":true`) {
			t.Fatalf("expected ok function_call_output, got %s", out)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected function_call_output acknowledgment")
	}

	// CancelTurn advances revoked epoch so stale SubmitTurn is rejected.
	if err := prov.CancelTurn(ctx, 1, 2); err != nil {
		t.Fatalf("CancelTurn: %v", err)
	}
	if err := prov.SubmitTurn(ctx, realtime.TurnInput{Epoch: 1, TurnID: "stale"}); err != ErrEpochRevoked {
		t.Fatalf("expected ErrEpochRevoked for epoch 1, got %v", err)
	}
}

// TestOpenAIRealtimeSessionUpdateRejectionFailsConnect verifies R01: Connect MUST wait for
// session.updated and fail closed if the server rejects session.update with an error event.
func TestOpenAIRealtimeSessionUpdateRejectionFailsConnect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"session.created","session":{"id":"sess_rej"}}`))
		_, _, err = conn.Read(ctx)
		if err != nil {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"error","error":{"type":"invalid_request_error","code":"invalid_parameter"}}`))
	}))
	defer srv.Close()

	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyOpenAIAPIKey, []byte("sk-test"))
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderOpenAI
	pol, _ := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-rej",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	prov, _ := NewProvider(Options{
		Secrets:     secrets,
		testDialURL: "ws" + strings.TrimPrefix(srv.URL, "http"),
	})
	defer func() { _ = prov.Close() }()

	if err := prov.Connect(context.Background(), pol); err == nil {
		t.Fatal("R01: Connect must fail when server rejects session.update")
	}
}

// TestOpenAIRealtimeCancelResponseIsolation verifies R02:
// Submit turn A (epoch 1) -> CancelTurn(1,2) -> Submit turn B (epoch 2) -> interleaved late
// audio, transcript, and response.done frames belonging to resp_A (plus an unknown resp_orphan)
// MUST be dropped completely and NEVER relabeled onto turn B / epoch 2!
func TestOpenAIRealtimeCancelResponseIsolation(t *testing.T) {
	turnACreated := make(chan struct{}, 1)
	turnBReceived := make(chan struct{}, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"session.created","session":{"id":"sess_iso"}}`))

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
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"session.updated","session":{"id":"sess_iso"}}`))
			case "response.create":
				turnHint := ""
				if respObj, ok := ev["response"].(map[string]any); ok {
					if meta, ok := respObj["metadata"].(map[string]any); ok {
						if tid, ok := meta["dive_turn_id"].(string); ok {
							turnHint = tid
						}
					}
				}
				if turnHint == "turn-A" {
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.created","response":{"id":"resp_A","metadata":{"dive_turn_id":"turn-A"}}}`))
					select {
					case turnACreated <- struct{}{}:
					default:
					}
				} else if turnHint == "turn-B" {
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.created","response":{"id":"resp_B","metadata":{"dive_turn_id":"turn-B"}}}`))
					// Interleave LATE revoked resp_A frames + unknown resp_orphan frames BEFORE resp_B finishes!
					stalePCM := base64.StdEncoding.EncodeToString([]byte{9, 9, 9, 9})
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.output_audio.delta","response_id":"resp_A","delta":"`+stalePCM+`"}`))
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.output_audio_transcript.delta","response_id":"resp_A","delta":"STALE_TURN_A_TEXT"}`))
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.done","response":{"id":"resp_A"}}`))
					// Unknown/unbound response_id MUST also be dropped (never fallback to active turn B).
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.output_text.delta","response_id":"resp_orphan","delta":"ORPHAN_TEXT"}`))
					// Now send genuine resp_B frames!
					freshPCM := base64.StdEncoding.EncodeToString([]byte{7, 7})
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.output_audio.delta","response_id":"resp_B","delta":"`+freshPCM+`"}`))
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.output_audio_transcript.delta","response_id":"resp_B","delta":"FRESH_TURN_B_TEXT"}`))
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.done","response":{"id":"resp_B"}}`))
					select {
					case turnBReceived <- struct{}{}:
					default:
					}
				}
			}
		}
	}))
	defer srv.Close()

	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyOpenAIAPIKey, []byte("sk-iso"))
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderOpenAI
	pol, _ := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-iso",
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

	// 1. Submit Turn A (epoch 1) and wait until server emits response.created for resp_A.
	if err := prov.SubmitTurn(ctx, realtime.TurnInput{SessionID: pol.SessionID(), Epoch: 1, TurnID: "turn-A", Text: "Question A"}); err != nil {
		t.Fatalf("SubmitTurn A: %v", err)
	}
	<-turnACreated
	// Brief yield so readLoop processes response.created for resp_A before cancel.
	time.Sleep(30 * time.Millisecond)

	// 2. Cancel epoch 1 -> advance to epoch 2, then submit Turn B (epoch 2).
	if err := prov.CancelTurn(ctx, 1, 2); err != nil {
		t.Fatalf("CancelTurn: %v", err)
	}
	if err := prov.SubmitTurn(ctx, realtime.TurnInput{SessionID: pol.SessionID(), Epoch: 2, TurnID: "turn-B", Text: "Question B"}); err != nil {
		t.Fatalf("SubmitTurn B: %v", err)
	}

	// 3. Collect all emitted events until turn B completes; assert ZERO stale/orphan frames leaked!
	var sawFreshText, sawFreshAudio, sawFreshDone bool
	deadline := time.After(3 * time.Second)
	for !sawFreshDone {
		select {
		case ev := <-prov.Events():
			if ev.Kind == realtime.EventSessionReady {
				continue
			}
			if ev.ResponseID == "resp_A" || ev.ResponseID == "resp_orphan" {
				t.Fatalf("R02 REGRESSION: stale/orphan response %q leaked as %+v", ev.ResponseID, ev)
			}
			if strings.Contains(ev.Text, "STALE_TURN_A") || strings.Contains(ev.Text, "ORPHAN_TEXT") {
				t.Fatalf("R02 REGRESSION: stale text leaked onto turn B: %+v", ev)
			}
			if ev.Epoch != 2 || ev.TurnID != "turn-B" {
				t.Fatalf("R02 REGRESSION: event had wrong epoch/turn (%d/%s): %+v", ev.Epoch, ev.TurnID, ev)
			}
			switch ev.Kind {
			case realtime.EventTranscriptDelta:
				if ev.Text == "FRESH_TURN_B_TEXT" {
					sawFreshText = true
				}
			case realtime.EventAudioDelta:
				if len(ev.AudioPCM16) == 2 && ev.AudioPCM16[0] == 7 {
					sawFreshAudio = true
				}
			case realtime.EventTurnComplete:
				sawFreshDone = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for turn B completion: text=%v audio=%v done=%v", sawFreshText, sawFreshAudio, sawFreshDone)
		}
	}
	if !sawFreshText || !sawFreshAudio {
		t.Fatalf("missing turn B events: text=%v audio=%v", sawFreshText, sawFreshAudio)
	}
}

func TestOpenAIRealtimeAuthFailureRedactsSecret(t *testing.T) {
	const canary = "sk-secret-never-leak-9911"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "invalid api key "+canary, http.StatusUnauthorized)
	}))
	defer srv.Close()

	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyOpenAIAPIKey, []byte(canary))

	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderOpenAI
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-401",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}

	prov, err := NewProvider(Options{
		Secrets:     secrets,
		testDialURL: "ws" + strings.TrimPrefix(srv.URL, "http"),
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	defer func() { _ = prov.Close() }()

	err = prov.Connect(context.Background(), pol)
	if err == nil || !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("expected unauthorized error, got %v", err)
	}
	if strings.Contains(err.Error(), canary) {
		t.Fatal("error leaked secret canary")
	}
}

// TestOpenAIRealtimeErrorCorrelationFailedStatusAndCancelledUsage verifies Astra P1-2, P2-1, and P2-2:
//  1. Cancelled Turn A's late error (referencing Turn A's client event_id) and response_cancel_not_active
//     MUST NOT kill active Turn B.
//  2. Cancelled Turn A's late response.done with usage MUST still emit EventUsage under Turn A's
//     original Epoch/TurnID while dropping content & TurnComplete.
//  3. Live response.done with status="failed" MUST emit EventError instead of EventTurnComplete.
func TestOpenAIRealtimeErrorCorrelationFailedStatusAndCancelledUsage(t *testing.T) {
	turnACreated := make(chan struct{}, 1)
	var turnAEvtID string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"session.created","session":{"id":"sess_err"}}`))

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
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"session.updated","session":{"id":"sess_err"}}`))
			case "response.create":
				evtID, _ := ev["event_id"].(string)
				turnHint := ""
				if respObj, ok := ev["response"].(map[string]any); ok {
					if meta, ok := respObj["metadata"].(map[string]any); ok {
						turnHint, _ = meta["dive_turn_id"].(string)
					}
				}
				switch turnHint {
				case "turn-A":
					turnAEvtID = evtID
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.created","response":{"id":"resp_A","metadata":{"dive_turn_id":"turn-A"}}}`))
					turnACreated <- struct{}{}
				case "turn-B":
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.created","response":{"id":"resp_B","metadata":{"dive_turn_id":"turn-B"}}}`))
					// 1. Benign cancel race + late error bound to Turn A's event_id -> MUST be dropped!
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"error","error":{"code":"response_cancel_not_active","type":"invalid_request_error"}}`))
					lateErr, _ := json.Marshal(map[string]any{
						"type": "error",
						"error": map[string]any{
							"code":     "server_error",
							"type":     "server_error",
							"event_id": turnAEvtID,
						},
					})
					_ = conn.Write(ctx, websocket.MessageText, lateErr)
					// 2. Cancelled Turn A settles billed usage -> MUST emit EventUsage(epoch=1, turn=turn-A), NOT TurnComplete!
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.done","response":{"id":"resp_A","status":"cancelled","usage":{"input_tokens":50,"output_tokens":10}}}`))
					// 3. Live Turn B fails -> MUST emit EventError(epoch=2, turn=turn-B), NOT EventTurnComplete!
					_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.done","response":{"id":"resp_B","status":"failed","status_details":{"type":"failed","error":{"type":"server_error","code":"rate_limit_exceeded"}}}}`))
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
		SessionID:       "sess-err",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	prov, _ := NewProvider(Options{Secrets: secrets, testDialURL: "ws" + strings.TrimPrefix(srv.URL, "http")})
	defer func() { _ = prov.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := prov.Connect(ctx, pol); err != nil {
		t.Fatalf("Connect: %v", err)
	}

	if err := prov.SubmitTurn(ctx, realtime.TurnInput{SessionID: pol.SessionID(), Epoch: 1, TurnID: "turn-A", Text: "A"}); err != nil {
		t.Fatalf("SubmitTurn A: %v", err)
	}
	<-turnACreated
	time.Sleep(25 * time.Millisecond)

	if err := prov.CancelTurn(ctx, 1, 2); err != nil {
		t.Fatalf("CancelTurn: %v", err)
	}
	if err := prov.SubmitTurn(ctx, realtime.TurnInput{SessionID: pol.SessionID(), Epoch: 2, TurnID: "turn-B", Text: "B"}); err != nil {
		t.Fatalf("SubmitTurn B: %v", err)
	}

	var sawCancelledUsage, sawTurnBFailedErr bool
	deadline := time.After(3 * time.Second)
	for !(sawCancelledUsage && sawTurnBFailedErr) {
		select {
		case ev := <-prov.Events():
			switch ev.Kind {
			case realtime.EventSessionReady:
				continue
			case realtime.EventUsage:
				if ev.ResponseID == "resp_A" && ev.Epoch == 1 && ev.TurnID == "turn-A" && ev.Usage != nil && ev.Usage.InputTokens == 50 {
					sawCancelledUsage = true
				}
			case realtime.EventTurnComplete:
				t.Fatalf("P2-1/P2-2 REGRESSION: unexpected EventTurnComplete for cancelled/failed responses: %+v", ev)
			case realtime.EventError:
				if ev.TurnID == "turn-A" || ev.ReasonCode == "response_cancel_not_active" || ev.ReasonCode == "server_error" {
					t.Fatalf("P1-2 REGRESSION: stale/cancel error leaked onto live stream: %+v", ev)
				}
				if ev.TurnID == "turn-B" && ev.Epoch == 2 && ev.ReasonCode == "rate_limit_exceeded" {
					sawTurnBFailedErr = true
				}
			}
		case <-deadline:
			t.Fatalf("timed out: sawCancelledUsage=%v sawTurnBFailedErr=%v", sawCancelledUsage, sawTurnBFailedErr)
		}
	}
}

func TestNewHardenedHTTPClientUsesProxyFromEnvironment(t *testing.T) {
	client := newHardenedHTTPClient()
	tr, ok := client.Transport.(*http.Transport)
	if !ok || tr == nil {
		t.Fatalf("expected *http.Transport, got %T", client.Transport)
	}
	if tr.Proxy == nil {
		t.Fatal("expected non-nil Proxy function on openai HTTP transport")
	}
	if reflect.ValueOf(tr.Proxy).Pointer() != reflect.ValueOf(http.ProxyFromEnvironment).Pointer() {
		t.Fatal("expected openai HTTP transport Proxy to be http.ProxyFromEnvironment")
	}
}
