package qwen

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

func TestV054QwenOversizedJPEGAutoFitAndDeferredEarlyCancel(t *testing.T) {
	// 1. mapSafeServerError classifies DashScope's early response.cancel race without echoing raw text.
	rc, msg := mapSafeServerError(&serverErrorObj{
		Type:    "invalid_request_error",
		Code:    "invalid_request_error",
		Message: "Cannot cancel response before response.created: secret-canary",
	})
	if rc != "cancel_not_active" {
		t.Fatalf("expected cancel_not_active, got %q (%q)", rc, msg)
	}
	if strings.Contains(msg, "secret-canary") {
		t.Fatalf("mapSafeServerError leaked upstream text: %q", msg)
	}

	// 2. Live WebSocket mock verifying:
	//    (a) Oversized >256 KiB Base64 JPEG is automatically downscaled and accepted instead of failing SubmitTurn.
	//    (b) Cancelling during phaseAwaitingResponse defers response.cancel until response.created arrives.
	var sawImageWithinLimit atomic.Bool
	var sawPrematureCancel atomic.Bool
	var sawDeferredCancelAfterCreated atomic.Bool
	responseCreateReceived := make(chan struct{})
	releaseResponseCreated := make(chan struct{})
	responseCreatedSent := make(chan struct{})
	cancelReceived := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		c.SetReadLimit(1 << 20)
		defer func() { _ = c.CloseNow() }()
		ctx := r.Context()
		send := func(v any) {
			b, _ := json.Marshal(v)
			_ = c.Write(ctx, websocket.MessageText, b)
		}
		send(map[string]any{"type": "session.created", "session": map[string]any{"id": "s-v054"}})
		_, _, _ = c.Read(ctx) // session.update
		send(map[string]any{"type": "session.updated", "session": map[string]any{"id": "s-v054", "turn_detection": nil}})

		var created atomic.Bool
		for {
			_, raw, err := c.Read(ctx)
			if err != nil {
				return
			}
			var ev map[string]any
			_ = json.Unmarshal(raw, &ev)
			switch ev["type"] {
			case "input_image_buffer.append":
				if imgStr, ok := ev["image"].(string); ok && len(imgStr) > 0 && len(imgStr) <= MaxImageBase64Bytes {
					sawImageWithinLimit.Store(true)
				}
			case "input_audio_buffer.commit":
				send(map[string]any{"type": "input_audio_buffer.committed", "item_id": "item-1"})
			case "response.create":
				// Signal that response.create hit the wire, then wait until client cancels while
				// still in phaseAwaitingResponse before emitting response.created!
				close(responseCreateReceived)
				go func() {
					<-releaseResponseCreated
					// Give client a tiny window to catch any premature response.cancel if buggy.
					time.Sleep(50 * time.Millisecond)
					created.Store(true)
					send(map[string]any{"type": "response.created", "response": map[string]any{"id": "resp-late-1"}})
					close(responseCreatedSent)
				}()
			case "response.cancel":
				if !created.Load() {
					sawPrematureCancel.Store(true)
				} else {
					sawDeferredCancelAfterCreated.Store(true)
					select {
					case <-cancelReceived:
					default:
						close(cancelReceived)
					}
				}
			}
		}
	}))
	defer srv.Close()

	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderQwen
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		SessionID:       "sess-qwen-v054",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
		Config:          cfg,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}
	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyQwenAPIKey, []byte("sk-qwen-v054-test"))

	p, err := NewProvider(Options{
		Secrets: secrets,
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	p.testDialURL = "ws" + strings.TrimPrefix(srv.URL, "http")
	p.testHTTPClient = srv.Client()
	defer func() { _ = p.Close() }()

	if err := p.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	<-p.Events() // ready

	// Construct oversized dense JPEG (>256 KiB Base64).
	img := image.NewRGBA(image.Rect(0, 0, 1600, 900))
	for y := 0; y < 900; y++ {
		for x := 0; x < 1600; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(((x * 31) ^ (y * 73)) & 0xff),
				G: uint8((x*19 + y*41) & 0xff),
				B: uint8(((x * 59) ^ (y * 17)) & 0xff),
				A: 255,
			})
		}
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	if base64.StdEncoding.EncodedLen(jpgBuf.Len()) <= MaxImageBase64Bytes {
		t.Fatalf("test fixture not oversized: %d", base64.StdEncoding.EncodedLen(jpgBuf.Len()))
	}

	if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: "sess-qwen-v054",
		TurnID:    "turn-oversized",
		Epoch:     1,
		Text:      "What is on my screen?",
		Observation: &domain.ObservationSnapshot{
			ObservationID: "obs-1",
			EncodedJPEG:   jpgBuf.Bytes(),
			Layout: domain.CompositionLayout{
				EncodedSize: domain.Size{Width: 1600, Height: 900},
			},
		},
	}); err != nil {
		t.Fatalf("SubmitTurn with oversized JPEG failed instead of auto-downscaling: %v", err)
	}

	// Wait until response.create actually reached the server wire, then cancel while still awaiting response.created.
	select {
	case <-responseCreateReceived:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for response.create on server")
	}
	if err := p.CancelTurn(context.Background(), 1, 2); err != nil {
		t.Fatalf("CancelTurn: %v", err)
	}
	close(releaseResponseCreated)

	select {
	case <-responseCreatedSent:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for mock response.created")
	}
	select {
	case <-cancelReceived:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for deferred response.cancel after response.created")
	}

	if !sawImageWithinLimit.Load() {
		t.Fatal("server did not receive auto-downscaled image within 256 KiB Base64 ceiling")
	}
	if sawPrematureCancel.Load() {
		t.Fatal("client sent premature response.cancel before response.created")
	}
	if !sawDeferredCancelAfterCreated.Load() {
		t.Fatal("client did not emit deferred response.cancel after response.created")
	}
}

func TestV054QwenFramePxRescaleAndCrossTurnEarlyCancelIsolation(t *testing.T) {
	// 1. Codex P1-3: Downscaled JPEG frame_px coordinates map back accurately to original observation pixels.
	tctx := turnAnnotationContext{
		SessionID:       "sess-scale",
		Epoch:           1,
		TurnID:          "t-scale",
		ObservationID:   "obs-scale",
		DisplayRevision: 1,
		TargetRevision:  1,
		DefaultTileID:   "main",
		FrameScaleX:     2.0,
		FrameScaleY:     2.0,
	}
	_, cmds, err := parseAnnotateScreenToolCall(
		AnnotateScreenToolName,
		`{"observation_id":"obs-scale","space":"frame_px","annotations":[{"op":"circle","points":[{"x":150,"y":200}],"radius":25}]}`,
		tctx,
	)
	if err != nil {
		t.Fatalf("parseAnnotateScreenToolCall(frame_px scaled): %v", err)
	}
	if len(cmds) != 1 || cmds[0].Points[0].X != 300 || cmds[0].Points[0].Y != 400 || cmds[0].Radius != 50 {
		t.Fatalf("expected rescaled (300,400) r=50, got %+v", cmds)
	}
	// tile_norm_1000 is resolution-invariant and must NOT be rescaled.
	_, normCmds, err := parseAnnotateScreenToolCall(
		AnnotateScreenToolName,
		`{"observation_id":"obs-scale","space":"tile_norm_1000","annotations":[{"op":"circle","points":[{"x":500,"y":500}],"radius":30}]}`,
		tctx,
	)
	if err != nil {
		t.Fatalf("parseAnnotateScreenToolCall(tile_norm_1000): %v", err)
	}
	if len(normCmds) != 1 || normCmds[0].Points[0].X != 500 || normCmds[0].Radius != 30 {
		t.Fatalf("tile_norm_1000 must remain unchanged, got %+v", normCmds)
	}

	// 2. Codex P1-1: Cancelled Turn A's late response.created MUST NOT bind onto Turn B when Turn B is
	// already awaiting response.created; A is cancelled/retired and B receives its own response.created!
	rcCount := atomic.Int32{}
	turnACreateReceived := make(chan struct{})
	turnBCreateReceived := make(chan struct{})
	cancelSeen := make(chan struct{})
	var cancelOnce sync.Once

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		c.SetReadLimit(1 << 20)
		defer func() { _ = c.CloseNow() }()
		ctx := r.Context()
		send := func(v any) {
			b, _ := json.Marshal(v)
			_ = c.Write(ctx, websocket.MessageText, b)
		}
		send(map[string]any{"type": "session.created", "session": map[string]any{"id": "s-iso"}})
		_, _, _ = c.Read(ctx)
		send(map[string]any{"type": "session.updated", "session": map[string]any{"id": "s-iso", "turn_detection": nil}})

		for {
			_, raw, err := c.Read(ctx)
			if err != nil {
				return
			}
			var ev map[string]any
			_ = json.Unmarshal(raw, &ev)
			switch ev["type"] {
			case "response.create":
				n := rcCount.Add(1)
				if n == 1 {
					close(turnACreateReceived)
				} else if n == 2 {
					close(turnBCreateReceived)
					// Deliver stale Turn A response.created + delta FIRST, then Turn B response.created + delta!
					go func() {
						send(map[string]any{"type": "response.created", "response": map[string]any{"id": "resp-A-stale"}})
						send(map[string]any{"type": "response.text.delta", "response_id": "resp-A-stale", "delta": "STALE-A"})
						send(map[string]any{"type": "response.created", "response": map[string]any{"id": "resp-B-live"}})
						send(map[string]any{"type": "response.text.delta", "response_id": "resp-B-live", "delta": "LIVE-B"})
						send(map[string]any{"type": "response.text.done", "response_id": "resp-B-live", "text": "LIVE-B"})
						send(map[string]any{"type": "response.done", "response": map[string]any{"id": "resp-B-live", "status": "completed"}})
					}()
				}
			case "response.cancel":
				cancelOnce.Do(func() { close(cancelSeen) })
			}
		}
	}))
	defer srv.Close()

	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderQwen
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		SessionID:       "sess-iso",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
		Config:          cfg,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}
	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyQwenAPIKey, []byte("sk-qwen-iso"))
	p, err := NewProvider(Options{Secrets: secrets})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	p.testDialURL = "ws" + strings.TrimPrefix(srv.URL, "http")
	p.testHTTPClient = srv.Client()
	defer func() { _ = p.Close() }()

	if err := p.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	<-p.Events() // ready

	// Submit Turn A (text-only), wait for response.create on wire, then cancel Turn A and submit Turn B!
	if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: "sess-iso",
		TurnID:    "turn-A",
		Epoch:     1,
		Text:      "First question",
	}); err != nil {
		t.Fatalf("SubmitTurn A: %v", err)
	}
	<-turnACreateReceived
	if err := p.CancelTurn(context.Background(), 1, 2); err != nil {
		t.Fatalf("CancelTurn A: %v", err)
	}
	if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: "sess-iso",
		TurnID:    "turn-B",
		Epoch:     2,
		Text:      "Second question",
	}); err != nil {
		t.Fatalf("SubmitTurn B: %v", err)
	}
	<-turnBCreateReceived

	deadline := time.After(2 * time.Second)
	var gotLiveB bool
	for !gotLiveB {
		select {
		case ev := <-p.Events():
			if strings.Contains(ev.Text, "STALE-A") {
				t.Fatalf("stale Turn A text leaked onto Turn B: %+v", ev)
			}
			if ev.Kind == realtime.EventTranscriptDone && ev.TurnID == "turn-B" && ev.Epoch == 2 && ev.Text == "LIVE-B" {
				gotLiveB = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for Turn B transcript")
		}
	}
	select {
	case <-cancelSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("expected deferred response.cancel for superseded Turn A")
	}
}
