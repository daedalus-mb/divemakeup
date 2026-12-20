package gemini

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
	"github.com/web-casa/divemakeup/internal/media"
)

const testCanarySecret = "AIzaSy-CANARY-NEVER-LEAK-98765"
const testResumeSecret = "resume-HANDLE-CANARY-SECRET-43210"

func buildGeminiPolicy(t *testing.T, micAllowed bool) (config.SessionPolicy, *config.MemorySecretStore) {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderGemini
	cfg.Provider.GeminiModel = config.DefaultGeminiModel
	cfg.Audio.MicEnabled = micAllowed
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-gemini-test",
		Epoch:           1,
		PinnedDisplayID: "disp-main",
		MicAllowed:      micAllowed,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy failed: %v", err)
	}
	secrets := config.NewMemorySecretStore()
	if err := secrets.Set(config.SecretKeyGeminiAPIKey, []byte(testCanarySecret)); err != nil {
		t.Fatal("secrets.Set failed")
	}
	return pol, secrets
}

func wsURLForHTTPServer(srv *httptest.Server) string {
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

func makeValidJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 32, G: 64, B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 70}); err != nil {
		t.Fatalf("jpeg.Encode failed: %v", err)
	}
	return buf.Bytes()
}

func makePhysicalObs(t *testing.T, sid, obsID string, epoch uint64) domain.ObservationSnapshot {
	t.Helper()
	return domain.ObservationSnapshot{
		ObservationID:   obsID,
		SessionID:       sid,
		Epoch:           epoch,
		DisplayRevision: 1,
		TargetRevision:  1,
		CapturedAt:      time.Now(),
		Layout: domain.CompositionLayout{
			TopologyRevision: 1,
			EncodedSize:      domain.Size{Width: 640, Height: 360},
			Tiles: []domain.DisplayTransform{
				{
					DisplayID:          "disp-main",
					Authorized:         true,
					IsPrimaryActive:    true,
					TileRect:           domain.Rect{X: 0, Y: 0, Width: 640, Height: 360},
					UnrotatedPanelSize: domain.Size{Width: 1280, Height: 720},
					CropRect:           domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720},
					PhysicalBounds:     domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720},
					LogicalBounds:      domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720},
					ScaleFactor:        1.0,
				},
			},
		},
		EncodedJPEG: makeValidJPEG(t, 640, 360),
	}
}

func waitEvent(t *testing.T, ch <-chan realtime.Event, timeout time.Duration) (realtime.Event, bool) {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case ev, ok := <-ch:
		return ev, ok
	case <-timer.C:
		t.Fatal("timed out waiting for provider event")
		return realtime.Event{}, false
	}
}

func waitSignal(t *testing.T, ch <-chan struct{}, timeout time.Duration, label string) {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ch:
	case <-timer.C:
		t.Fatalf("timed out waiting for %s", label)
	}
}

// safeEventSummary formats ONLY non-secret metadata for test failure diagnostics (AGENTS.md §3.10, Codex P2-04).
func safeEventSummary(ev realtime.Event) string {
	return fmt.Sprintf("kind=%s epoch=%d turn=%s resp=%s code=%s", ev.Kind, ev.Epoch, ev.TurnID, ev.ResponseID, ev.ReasonCode)
}

type testExclusionOK struct{}

func (testExclusionOK) CanUpload() bool { return true }

type testOverlayCapture struct {
	mu      sync.Mutex
	geom    tutor.OverlayGeometry
	applied []dsl.AnnotationCommand
}

func (o *testOverlayCapture) CurrentRevisions() (uint64, uint64) { return 1, 1 }

func (o *testOverlayCapture) DisplayOverlayGeometry(id string) (tutor.OverlayGeometry, bool) {
	if id == o.geom.DisplayID {
		return o.geom, true
	}
	return tutor.OverlayGeometry{}, false
}

func (o *testOverlayCapture) ApplyBatch(_, _, _ uint64, items []tutor.OverlayBatchItem) error {
	o.mu.Lock()
	for _, it := range items {
		if it.Command.Op == dsl.AnnotClear {
			if it.Command.ID == "" {
				o.applied = nil
			} else {
				kept := o.applied[:0]
				for _, existing := range o.applied {
					if existing.ID != it.Command.ID {
						kept = append(kept, existing)
					}
				}
				o.applied = kept
			}
			continue
		}
		o.applied = append(o.applied, it.Command)
	}
	o.mu.Unlock()
	return nil
}

func (o *testOverlayCapture) ClearAll(uint64) {
	o.mu.Lock()
	o.applied = nil
	o.mu.Unlock()
}

func (o *testOverlayCapture) Items() []dsl.AnnotationCommand {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make([]dsl.AnnotationCommand, len(o.applied))
	copy(out, o.applied)
	return out
}

type realDecoderAudioSink struct {
	mu      sync.Mutex
	dec     *media.StreamingPCMDecoder
	bytesIn int
	pushErr error
}

func newRealDecoderAudioSink(t *testing.T, initialEpoch uint64) *realDecoderAudioSink {
	t.Helper()
	dec, err := media.NewStreamingPCMDecoder(24000, 1, 4*time.Second, initialEpoch)
	if err != nil {
		t.Fatalf("NewStreamingPCMDecoder failed: %v", err)
	}
	return &realDecoderAudioSink{dec: dec}
}

func (a *realDecoderAudioSink) BeginTurn(epoch uint64) error { return a.dec.BeginTurn(epoch, false) }

func (a *realDecoderAudioSink) PushPCM16(epoch uint64, pcm16 []byte) error {
	err := a.dec.PushPCM16(epoch, pcm16)
	a.mu.Lock()
	if err != nil && a.pushErr == nil {
		a.pushErr = err
	} else if err == nil {
		a.bytesIn += len(pcm16)
	}
	a.mu.Unlock()
	return err
}

func (a *realDecoderAudioSink) FinishTurn(epoch uint64)         { a.dec.FinishTurn(epoch) }
func (a *realDecoderAudioSink) Interrupt(newEpoch uint64) error { return a.dec.PrepareStop(newEpoch) }
func (a *realDecoderAudioSink) PlayedDuration() time.Duration   { return a.dec.PlayedDuration() }

func (a *realDecoderAudioSink) Stats() (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.bytesIn, a.pushErr
}

// =============================================================================
// 1. Endpoint, Auth Header, Protobuf Duration, Pricing (P2-01), Bounded Decode (P2-07)
// =============================================================================

func TestBuildOfficialDialURLAuthHeadersDurationAndPublishedPricing(t *testing.T) {
	pol, _ := buildGeminiPolicy(t, true)
	u, model, err := buildOfficialDialURL(pol)
	if err != nil {
		t.Fatalf("buildOfficialDialURL failed: %v", err)
	}
	if u != config.EndpointGeminiLive || strings.Contains(u, "?") {
		t.Fatal("official dial URL did not match exact query-free EndpointGeminiLive")
	}
	if model != "models/"+config.DefaultGeminiModel {
		t.Fatalf("unexpected normalized model: %q", model)
	}

	mockCfg := config.DefaultConfig()
	mockCfg.Provider.Active = config.ProviderMock
	mockPol, _ := config.BuildSessionPolicy(config.SessionPolicyInput{Config: mockCfg, SessionID: "s-m", Epoch: 1, PinnedDisplayID: "d1"})
	if _, _, err := buildOfficialDialURL(mockPol); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("expected ErrInvalidPolicy for mock policy, got %v", err)
	}
	for _, badModel := range []string{"", "models/", "../evil", "gemini/../../x", "bad model"} {
		if _, err := normalizeGeminiModelName(badModel); !errors.Is(err, ErrInvalidPolicy) {
			t.Fatalf("expected ErrInvalidPolicy for bad model case, got %v", err)
		}
	}

	// Auth header validation (redacted failure diagnostics - P2-04).
	h, err := buildAuthHeaders([]byte("  " + testCanarySecret + "  "))
	if err != nil || h.Get("x-goog-api-key") != testCanarySecret {
		t.Fatal("x-goog-api-key header did not match expected trimmed key")
	}
	for _, bad := range [][]byte{[]byte(""), []byte("  \t "), []byte("bad\r\nkey"), []byte("bad key")} {
		if _, err := buildAuthHeaders(bad); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("expected ErrInvalidCredentials for invalid header input, got %v", err)
		}
	}

	// Protobuf JSON Duration parser.
	for _, tc := range []struct {
		in   string
		want time.Duration
		ok   bool
	}{
		{"50s", 50 * time.Second, true},
		{"12.5s", 12500 * time.Millisecond, true},
		{"0.25s", 250 * time.Millisecond, true},
		{"0s", 0, true},
		{"-5s", 0, false},
		{"50", 0, false},
		{"NaNs", 0, false},
		{"999999s", 0, false},
	} {
		got, ok := parseProtobufDuration(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Fatalf("parseProtobufDuration(%q) = (%v,%v), want (%v,%v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}

	// P2-01: Assert published Gemini 4 Live rates independently per modality!
	for _, tc := range []struct {
		name     string
		usage    serverUsageMetadata
		wantCost float64
	}{
		{
			name: "text_input_$0.75_per_1M",
			usage: serverUsageMetadata{
				PromptTokenCount:    1_000_000,
				PromptTokensDetails: []serverModalityTokens{{Modality: "TEXT", TokenCount: 1_000_000}},
			},
			wantCost: 0.75,
		},
		{
			name: "image_input_$1.00_per_1M",
			usage: serverUsageMetadata{
				PromptTokenCount:    1_000_000,
				PromptTokensDetails: []serverModalityTokens{{Modality: "IMAGE", TokenCount: 1_000_000}},
			},
			wantCost: 1.00,
		},
		{
			name: "video_input_$1.00_per_1M",
			usage: serverUsageMetadata{
				PromptTokenCount:    1_000_000,
				PromptTokensDetails: []serverModalityTokens{{Modality: "VIDEO", TokenCount: 1_000_000}},
			},
			wantCost: 1.00,
		},
		{
			name: "audio_input_$3.00_per_1M",
			usage: serverUsageMetadata{
				PromptTokenCount:    1_000_000,
				PromptTokensDetails: []serverModalityTokens{{Modality: "AUDIO", TokenCount: 1_000_000}},
			},
			wantCost: 3.00,
		},
		{
			name: "text_output_$4.50_per_1M",
			usage: serverUsageMetadata{
				ResponseTokenCount:    1_000_000,
				ResponseTokensDetails: []serverModalityTokens{{Modality: "TEXT", TokenCount: 1_000_000}},
			},
			wantCost: 4.50,
		},
		{
			name: "audio_output_$12.00_per_1M",
			usage: serverUsageMetadata{
				ResponseTokenCount:    1_000_000,
				ResponseTokensDetails: []serverModalityTokens{{Modality: "AUDIO", TokenCount: 1_000_000}},
			},
			wantCost: 12.00,
		},
		{
			name: "thinking_output_$4.50_per_1M",
			usage: serverUsageMetadata{
				ThoughtsTokenCount: 1_000_000,
			},
			wantCost: 4.50,
		},
	} {
		_, _, got := estimateUsageCostUSD(&tc.usage)
		if math.Abs(got-tc.wantCost) > 1e-9 {
			t.Fatalf("pricing %s: got $%.6f want $%.6f", tc.name, got, tc.wantCost)
		}
	}

	// P2-06: Verify Gemini 4 Live documented 131,072-token input context limit in SessionBudget defaults.
	if lim := control.DefaultGeminiLiveLimits(); lim.MaxInputTokens != 131072 {
		t.Fatalf("expected Gemini MaxInputTokens=131072, got %d", lim.MaxInputTokens)
	}
}

func TestGeminiProviderRejectsHTTPRedirectWithoutContactingDestination(t *testing.T) {
	pol, secrets := buildGeminiPolicy(t, false)
	var destHits atomic.Int32
	destSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		destHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer destSrv.Close()

	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destSrv.URL+"/steal", http.StatusFound)
	}))
	defer redirSrv.Close()

	prov, err := NewProvider(Options{Secrets: secrets, DialTimeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("NewProvider failed: %v", err)
	}
	prov.testDialURL = wsURLForHTTPServer(redirSrv)
	prov.testHTTPClient = redirSrv.Client()
	defer func() { _ = prov.Close() }()

	if err := prov.Connect(context.Background(), pol); !errors.Is(err, ErrRedirectDisallowed) {
		t.Fatalf("expected ErrRedirectDisallowed, got %v", err)
	}
	if destHits.Load() != 0 {
		t.Fatalf("redirect destination was contacted %d time(s)!", destHits.Load())
	}
}

// P2-07: Bounded collection decode + case-folded duplicate key rejection + tool argument validation.
func TestBoundedDecodeAndCaseFoldedDuplicateToolValidation(t *testing.T) {
	tctx := turnAnnotationContext{
		SessionID:       "sess-g1",
		Epoch:           1,
		TurnID:          "turn-1",
		ObservationID:   "obs-g1",
		DisplayRevision: 1,
		TargetRevision:  1,
		DefaultTileID:   "disp-main",
	}

	validRaw := json.RawMessage(`{"observation_id":"obs-g1","space":"frame_px","annotations":[{"op":"circle","id":"c1","points":[{"x":120,"y":240}],"radius":32}]}`)
	env, cmds, err := parseAnnotateScreenToolCall(AnnotateScreenToolName, validRaw, tctx)
	if err != nil || env.ObservationID != "obs-g1" || len(cmds) != 1 {
		t.Fatalf("expected valid parse, got cmds=%d err=%v", len(cmds), err)
	}
	if _, _, err := parseAnnotateScreenToolCall("click_mouse", validRaw, tctx); !errors.Is(err, ErrDisallowedTool) {
		t.Fatalf("expected ErrDisallowedTool, got %v", err)
	}

	badCases := []struct {
		name string
		raw  string
	}{
		{"missing_y", `{"observation_id":"obs-g1","space":"frame_px","annotations":[{"op":"circle","points":[{"x":10}],"radius":20}]}`},
		{"null_x", `{"observation_id":"obs-g1","space":"frame_px","annotations":[{"op":"circle","points":[{"x":null,"y":10}],"radius":20}]}`},
		{"duplicate_top_key", `{"observation_id":"obs-wrong","observation_id":"obs-g1","space":"frame_px","annotations":[{"op":"clear"}]}`},
		{"case_folded_duplicate_x_X", `{"observation_id":"obs-g1","space":"frame_px","annotations":[{"op":"circle","points":[{"x":10,"X":20,"y":30}],"radius":15}]}`},
		{"case_folded_duplicate_op_Op", `{"observation_id":"obs-g1","space":"frame_px","annotations":[{"op":"clear","Op":"clear"}]}`},
		{"unknown_field", `{"observation_id":"obs-g1","space":"frame_px","evil":true,"annotations":[{"op":"clear"}]}`},
		{"wrong_obs_id", `{"observation_id":"obs-other","space":"frame_px","annotations":[{"op":"clear"}]}`},
		{"padded_obs_id", `{"observation_id":"` + strings.Repeat(" ", dsl.MaxEnvelopeFieldBytes) + `obs-g1","space":"frame_px","annotations":[{"op":"clear"}]}`},
		{"oversized_padded", strings.Repeat(" ", MaxToolArgsBytes+8) + `{"observation_id":"obs-g1","space":"frame_px","annotations":[{"op":"clear"}]}`},
	}
	for _, bc := range badCases {
		if _, _, err := parseAnnotateScreenToolCall(AnnotateScreenToolName, json.RawMessage(bc.raw), tctx); !errors.Is(err, ErrInvalidToolArgs) {
			t.Fatalf("case %s: expected ErrInvalidToolArgs, got %v", bc.name, err)
		}
	}

	// Streaming bounded JSON decode rejects oversized parts / functionCalls / ids DURING decode (Codex P2-07).
	hugeParts := `{"serverContent":{"modelTurn":{"parts":[` + strings.Repeat(`{},`, MaxModelPartsPerMessage) + `{}]}}}`
	var msg serverMessage
	if err := json.Unmarshal([]byte(hugeParts), &msg); !errors.Is(err, errBoundedCollectionExceeded) {
		t.Fatalf("expected errBoundedCollectionExceeded for oversized parts, got %v", err)
	}
	hugeCalls := `{"toolCall":{"functionCalls":[` + strings.Repeat(`{},`, MaxToolCallsPerMessage) + `{}]}}`
	if err := json.Unmarshal([]byte(hugeCalls), &msg); !errors.Is(err, errBoundedCollectionExceeded) {
		t.Fatalf("expected errBoundedCollectionExceeded for oversized functionCalls, got %v", err)
	}
	hugeIDs := `{"toolCallCancellation":{"ids":[` + strings.Repeat(`"a",`, MaxCancelIDsPerMessage) + `"b"]}}`
	if err := json.Unmarshal([]byte(hugeIDs), &msg); !errors.Is(err, errBoundedCollectionExceeded) {
		t.Fatalf("expected errBoundedCollectionExceeded for oversized cancel ids, got %v", err)
	}
}

// =============================================================================
// 2. Exact Golden Setup Contract, Thought-Only Filtering, Mixed-Modality Cost (P1-01)
// =============================================================================

func TestExactSetupGoldenWireContractThoughtOnlyFilterAndMixedModalityCost(t *testing.T) {
	pol, secrets := buildGeminiPolicy(t, true)

	var mu sync.Mutex
	var gotHeaderKey string
	var gotRawQuery string
	var gotSetup map[string]any
	var clientKinds []string
	var gotToolResp map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotHeaderKey = r.Header.Get("x-goog-api-key")
		gotRawQuery = r.URL.RawQuery
		mu.Unlock()

		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }()
		ctx := r.Context()
		send := func(v any) {
			b, _ := json.Marshal(v)
			_ = c.Write(ctx, websocket.MessageText, b)
		}

		_, raw, err := c.Read(ctx)
		if err != nil {
			return
		}
		var first map[string]any
		_ = json.Unmarshal(raw, &first)
		mu.Lock()
		if s, ok := first["setup"].(map[string]any); ok {
			gotSetup = s
		}
		mu.Unlock()
		send(map[string]any{"setupComplete": map[string]any{}})

		for {
			_, raw, err := c.Read(ctx)
			if err != nil {
				return
			}
			var msg map[string]any
			if err := json.Unmarshal(raw, &msg); err != nil {
				continue
			}
			if ri, ok := msg["realtimeInput"].(map[string]any); ok {
				mu.Lock()
				switch {
				case ri["video"] != nil:
					clientKinds = append(clientKinds, "video")
				case ri["activityStart"] != nil:
					clientKinds = append(clientKinds, "activityStart")
				case ri["text"] != nil:
					clientKinds = append(clientKinds, "text")
				case ri["audio"] != nil:
					clientKinds = append(clientKinds, "audio")
				case ri["activityEnd"] != nil:
					clientKinds = append(clientKinds, "activityEnd")
				}
				mu.Unlock()

				if ri["activityEnd"] != nil {
					// Frame 1 (NO outputTranscription!): verifies thought:true is suppressed INDEPENDENTLY of hasOutputTranscr!
					send(map[string]any{
						"serverContent": map[string]any{
							"modelTurn": map[string]any{
								"parts": []any{
									map[string]any{"text": "SECRET INTERNAL THOUGHT", "thought": true},
									map[string]any{"text": "Visible "},
								},
							},
						},
						// P1-01 exact mixed-modality example #1: 1,000 text in / 0 out = $0.000750 (partial!).
						"usageMetadata": map[string]any{
							"promptTokenCount":   1000,
							"responseTokenCount": 0,
							"promptTokensDetails": []any{
								map[string]any{"modality": "TEXT", "tokenCount": 1000},
							},
						},
					})
					pcm1 := bytes.Repeat([]byte{0x11, 0x22}, 240)
					send(map[string]any{
						"serverContent": map[string]any{
							"outputTranscription": map[string]any{"text": "guide."},
							"modelTurn": map[string]any{
								"parts": []any{
									map[string]any{"inlineData": map[string]any{"mimeType": "audio/pcm;rate=24000", "data": base64.StdEncoding.EncodeToString(pcm1)}},
								},
							},
						},
					})
					send(map[string]any{
						"toolCall": map[string]any{
							"functionCalls": []any{
								map[string]any{
									"id":   "call-g-1",
									"name": AnnotateScreenToolName,
									"args": map[string]any{
										"observation_id": "obs-g-full",
										"space":          "frame_px",
										"annotations": []any{
											map[string]any{"op": "circle", "id": "c1", "points": []any{map[string]any{"x": 200, "y": 150}}, "radius": 32},
											map[string]any{"op": "line", "id": "l1", "points": []any{map[string]any{"x": 100, "y": 100}, map[string]any{"x": 180, "y": 140}}},
										},
									},
								},
							},
						},
					})
					send(map[string]any{
						"serverContent": map[string]any{
							"turnComplete":      true,
							"interactionStatus": "IN_PROGRESS",
						},
					})
				}
			}
			if tr, ok := msg["toolResponse"].(map[string]any); ok {
				mu.Lock()
				gotToolResp = tr
				clientKinds = append(clientKinds, "toolResponse")
				mu.Unlock()

				pcm2 := bytes.Repeat([]byte{0x33, 0x44}, 480)
				send(map[string]any{
					"serverContent": map[string]any{
						"modelTurn": map[string]any{
							"parts": []any{
								map[string]any{"inlineData": map[string]any{"mimeType": "audio/pcm;rate=24000", "data": base64.StdEncoding.EncodeToString(pcm2)}},
							},
						},
						"turnComplete": true,
					},
					// P1-01 exact mixed-modality example #2: 1,000 text in + 1,000 audio out = $0.012750 EXACTLY!
					"usageMetadata": map[string]any{
						"promptTokenCount":   1000,
						"responseTokenCount": 1000,
						"promptTokensDetails": []any{
							map[string]any{"modality": "TEXT", "tokenCount": 1000},
						},
						"responseTokensDetails": []any{
							map[string]any{"modality": "AUDIO", "tokenCount": 1000},
						},
					},
				})
			}
		}
	}))
	defer srv.Close()

	prov, err := NewProvider(Options{Secrets: secrets})
	if err != nil {
		t.Fatalf("NewProvider failed: %v", err)
	}
	prov.testDialURL = wsURLForHTTPServer(srv)
	prov.testHTTPClient = srv.Client()
	prov.testMinVideoInterval = 5 * time.Millisecond

	ov := &testOverlayCapture{
		geom: tutor.OverlayGeometry{DisplayID: "disp-main", LogicalSize: domain.Size{Width: 1280, Height: 720}, GeometryRevision: 1},
	}
	aud := newRealDecoderAudioSink(t, 1)

	var trMu sync.Mutex
	var transcript string
	turnDoneCh := make(chan struct{}, 1)

	eng, err := tutor.NewTutorEngine(tutor.Options{
		Policy:          pol,
		Provider:        prov,
		Overlay:         ov,
		Audio:           aud,
		Revisions:       ov,
		ExclusionHealth: testExclusionOK{},
		Callbacks: tutor.Callbacks{
			OnTranscriptDelta: func(_ uint64, _, delta string) {
				trMu.Lock()
				transcript += delta
				trMu.Unlock()
			},
			OnTurnComplete: func(_ uint64, _ string) {
				select {
				case turnDoneCh <- struct{}{}:
				default:
				}
			},
		},
	})
	if err != nil {
		t.Fatalf("NewTutorEngine failed: %v", err)
	}
	defer func() { _ = eng.Close() }()

	if err := eng.Start(context.Background()); err != nil {
		t.Fatalf("eng.Start failed: %v", err)
	}

	obs := makePhysicalObs(t, pol.SessionID(), "obs-g-full", 1)
	if _, err := eng.SubmitTurn(context.Background(), tutor.TurnRequest{
		Text:              "Where should I look?",
		AudioFrames:       []tutor.AudioFrame{{SessionID: pol.SessionID(), Epoch: 1, PCM16: bytes.Repeat([]byte{0x01, 0x02}, 160)}},
		Observation:       &obs,
		ObservationSource: tutor.SourcePhysicalCapture,
	}); err != nil {
		t.Fatalf("SubmitTurn failed: %v", err)
	}

	waitSignal(t, turnDoneCh, 3*time.Second, "turn completion")

	mu.Lock()
	hk := gotHeaderKey
	rq := gotRawQuery
	setup := gotSetup
	kinds := append([]string(nil), clientKinds...)
	tResp := gotToolResp
	mu.Unlock()

	if hk != testCanarySecret {
		t.Fatal("missing or mismatched x-goog-api-key header")
	}
	if rq != "" {
		t.Fatal("URL query string must be empty")
	}
	if setup == nil {
		t.Fatal("server never received setup frame")
	}
	// Golden setup contract checks: every required field, enum, and JSON type!
	if setup["model"] != "models/"+config.DefaultGeminiModel {
		t.Fatalf("unexpected setup.model: %v", setup["model"])
	}
	genCfg, _ := setup["generationConfig"].(map[string]any)
	mods, _ := genCfg["responseModalities"].([]any)
	if len(mods) != 1 || mods[0] != "AUDIO" {
		t.Fatalf("unexpected responseModalities: %v", mods)
	}
	if maxOut, _ := genCfg["maxOutputTokens"].(float64); int(maxOut) != DefaultMaxOutputTokens {
		t.Fatalf("unexpected maxOutputTokens: %v", genCfg["maxOutputTokens"])
	}
	thinkCfg, _ := genCfg["thinkingConfig"].(map[string]any)
	if thinkCfg["thinkingLevel"] != DefaultThinkingLevel {
		t.Fatalf("unexpected thinkingLevel: %v", thinkCfg["thinkingLevel"])
	}
	speechCfg, _ := genCfg["speechConfig"].(map[string]any)
	voiceCfg, _ := speechCfg["voiceConfig"].(map[string]any)
	prebuilt, _ := voiceCfg["prebuiltVoiceConfig"].(map[string]any)
	if prebuilt["voiceName"] != DefaultVoice {
		t.Fatalf("unexpected voiceName: %v", prebuilt["voiceName"])
	}
	comp, _ := setup["contextWindowCompression"].(map[string]any)
	if comp["triggerTokens"] != fmt.Sprintf("%d", DefaultCompressionTriggerTokens) {
		t.Fatalf("expected string-encoded triggerTokens=%d, got %T %v", DefaultCompressionTriggerTokens, comp["triggerTokens"], comp["triggerTokens"])
	}
	sw, _ := comp["slidingWindow"].(map[string]any)
	if sw["targetTokens"] != fmt.Sprintf("%d", DefaultCompressionTargetTokens) {
		t.Fatalf("expected string-encoded targetTokens=%d, got %T %v", DefaultCompressionTargetTokens, sw["targetTokens"], sw["targetTokens"])
	}
	sr, _ := setup["sessionResumption"].(map[string]any)
	if sr == nil || len(sr) != 0 {
		t.Fatalf("expected initial empty sessionResumption={}, got len=%d", len(sr))
	}
	riCfg, _ := setup["realtimeInputConfig"].(map[string]any)
	aad, _ := riCfg["automaticActivityDetection"].(map[string]any)
	if aad["disabled"] != true || riCfg["activityHandling"] != "START_OF_ACTIVITY_INTERRUPTS" {
		t.Fatal("unexpected realtimeInputConfig")
	}
	toolsArr, _ := setup["tools"].([]any)
	decls, _ := toolsArr[0].(map[string]any)["functionDeclarations"].([]any)
	if len(decls) != 1 || decls[0].(map[string]any)["name"] != AnnotateScreenToolName || decls[0].(map[string]any)["behavior"] != "NON_BLOCKING" {
		t.Fatal("unexpected tool declaration")
	}

	wantKinds := []string{"video", "activityStart", "text", "audio", "activityEnd", "toolResponse"}
	if len(kinds) != len(wantKinds) {
		t.Fatalf("unexpected wire sequence: got %v want %v", kinds, wantKinds)
	}
	for i := range wantKinds {
		if kinds[i] != wantKinds[i] {
			t.Fatalf("wire sequence[%d]: got %q want %q", i, kinds[i], wantKinds[i])
		}
	}

	fResps, _ := tResp["functionResponses"].([]any)
	fr0, _ := fResps[0].(map[string]any)
	if fr0["id"] != "call-g-1" || fr0["name"] != AnnotateScreenToolName || fr0["scheduling"] != "SILENT" {
		t.Fatalf("unexpected functionResponse metadata: id=%v name=%v scheduling=%v", fr0["id"], fr0["name"], fr0["scheduling"])
	}
	respBody, _ := fr0["response"].(map[string]any)
	if respBody["status"] != "validated_and_queued" {
		t.Fatalf("expected honest validated_and_queued status, got %v", respBody["status"])
	}

	trMu.Lock()
	gotText := transcript
	trMu.Unlock()
	if strings.Contains(gotText, "SECRET INTERNAL THOUGHT") {
		t.Fatal("thought:true trace leaked into user transcript even without outputTranscription!")
	}
	if gotText != "Visible guide." {
		t.Fatalf("unexpected transcript: %q", gotText)
	}
	totalAudio, pushErr := aud.Stats()
	if pushErr != nil || totalAudio != 480+960 {
		t.Fatalf("real StreamingPCMDecoder failed: bytes=%d err=%v", totalAudio, pushErr)
	}
	if len(ov.Items()) != 2 {
		t.Fatalf("expected 2 projected annotations, got %d", len(ov.Items()))
	}

	// P1-01: Assert EXACT cumulative monetary settlement ($0.012750) within floating-point tolerance!
	usage := eng.BudgetSnapshot()
	if usage.InputTokens != 1000 || usage.OutputTokens != 1000 || usage.ReservedInputTokens != 0 {
		t.Fatalf("unexpected token totals/reservations: in=%d out=%d resIn=%d", usage.InputTokens, usage.OutputTokens, usage.ReservedInputTokens)
	}
	if math.Abs(usage.EstimatedCostUSD-0.012750) > 1e-9 {
		t.Fatalf("P1-01 mixed-modality cost mismatch: got $%.9f want $0.012750", usage.EstimatedCostUSD)
	}
}

// =============================================================================
// 3. P0-01: Synchronous Revocation Through Actual Wire Write
// =============================================================================

func TestSafetyStopAfterWriterValidationAndBeforeQueueDrain(t *testing.T) {
	t.Run("SafetyStopAfterWriterValidation", func(t *testing.T) {
		pol, secrets := buildGeminiPolicy(t, true)
		var sawVideo atomic.Int32
		var sawAudio atomic.Int32

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			ctx := r.Context()
			_, _, _ = c.Read(ctx)
			_ = c.Write(ctx, websocket.MessageText, []byte(`{"setupComplete":{}}`))
			for {
				_, raw, err := c.Read(ctx)
				if err != nil {
					return
				}
				var msg map[string]any
				_ = json.Unmarshal(raw, &msg)
				if ri, ok := msg["realtimeInput"].(map[string]any); ok {
					if ri["video"] != nil {
						sawVideo.Add(1)
					}
					if ri["audio"] != nil {
						sawAudio.Add(1)
					}
				}
			}
		}))
		defer srv.Close()

		gateEntered := make(chan struct{})
		gateRelease := make(chan struct{})
		var gateOnce sync.Once
		var releaseOnce sync.Once
		releaseGate := func() { releaseOnce.Do(func() { close(gateRelease) }) }
		t.Cleanup(releaseGate)

		prov, _ := NewProvider(Options{Secrets: secrets, SoftRotationInterval: time.Hour})
		prov.testDialURL = wsURLForHTTPServer(srv)
		prov.testHTTPClient = srv.Client()
		prov.testWriteGate = func(kind frameKind) {
			if kind == frameVideo {
				gateOnce.Do(func() {
					close(gateEntered)
					<-gateRelease
				})
			}
		}

		eng, err := tutor.NewTutorEngine(tutor.Options{
			Policy:          pol,
			Provider:        prov,
			ExclusionHealth: testExclusionOK{},
		})
		if err != nil {
			t.Fatalf("NewTutorEngine failed: %v", err)
		}
		defer func() { _ = eng.Close() }()
		if err := eng.Start(context.Background()); err != nil {
			t.Fatalf("Start failed: %v", err)
		}

		obs := makePhysicalObs(t, pol.SessionID(), "obs-p01", 1)
		if _, err := eng.SubmitTurn(context.Background(), tutor.TurnRequest{
			Text:              "check secret screen",
			AudioFrames:       []tutor.AudioFrame{{SessionID: pol.SessionID(), Epoch: 1, PCM16: make([]byte, 3200)}},
			Observation:       &obs,
			ObservationSource: tutor.SourcePhysicalCapture,
		}); err != nil {
			t.Fatalf("SubmitTurn failed: %v", err)
		}

		// Writer has ALREADY passed its pre-write epoch check for frameVideo and is paused right before conn.Write!
		waitSignal(t, gateEntered, 2*time.Second, "video write gate")

		// Synchronous SafetyStop revokes epoch & cancels sendCtx BEFORE returning!
		rep := eng.SafetyStop(control.StopSourceSensitiveWindow, "password manager detected")
		if rep.ResultPhase != control.SessionPhaseStoppedForSafety {
			t.Fatalf("expected StoppedForSafety, got %s", rep.ResultPhase)
		}
		releaseGate()

		time.Sleep(50 * time.Millisecond)
		if sawVideo.Load() != 0 || sawAudio.Load() != 0 {
			t.Fatalf("P0-01 violation: revoked media hit wire after SafetyStop! video=%d audio=%d", sawVideo.Load(), sawAudio.Load())
		}
	})
}

// =============================================================================
// 4. P0-02 & P1-02: Fast Barge-In Draining (interrupted -> turnComplete) & Late Usage Attribution
// =============================================================================

func TestBargeInDrainsInterruptedThenCompleteAndAttributesLateUsageCorrectly(t *testing.T) {
	pol, secrets := buildGeminiPolicy(t, true)

	releaseTurnAFlow := make(chan struct{})
	turnBEndReceived := make(chan struct{}, 1)
	var activityStarts atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }()
		ctx := r.Context()
		send := func(v any) {
			b, _ := json.Marshal(v)
			_ = c.Write(ctx, websocket.MessageText, b)
		}
		_, _, _ = c.Read(ctx)
		send(map[string]any{"setupComplete": map[string]any{}})

		endCount := 0
		for {
			_, raw, err := c.Read(ctx)
			if err != nil {
				return
			}
			var msg map[string]any
			_ = json.Unmarshal(raw, &msg)
			ri, ok := msg["realtimeInput"].(map[string]any)
			if !ok {
				continue
			}
			if ri["activityStart"] != nil {
				activityStarts.Add(1)
			}
			if ri["activityEnd"] != nil {
				endCount++
				switch endCount {
				case 1:
					// Turn A starts speaking.
					send(map[string]any{
						"serverContent": map[string]any{
							"outputTranscription": map[string]any{"text": "A-intro"},
						},
					})
				case 2:
					// Turn B's activityEnd arrived! NOW send Turn A's delayed audio, A's 120/40 usage,
					// A's interrupted:true, AND A's turnComplete:true — followed by Turn B's real reply + 80/30 usage!
					select {
					case turnBEndReceived <- struct{}{}:
					default:
					}
					<-releaseTurnAFlow
					pcmA := bytes.Repeat([]byte{0xAA, 0xBB}, 120)
					send(map[string]any{
						"serverContent": map[string]any{
							"outputTranscription": map[string]any{"text": "LEAKED-FROM-A"},
							"modelTurn": map[string]any{
								"parts": []any{
									map[string]any{"inlineData": map[string]any{"mimeType": "audio/pcm;rate=24000", "data": base64.StdEncoding.EncodeToString(pcmA)}},
								},
							},
						},
						"usageMetadata": map[string]any{
							"promptTokenCount":   120,
							"responseTokenCount": 40,
						},
					})
					// Documented Google sequence: interrupted followed by turnComplete!
					send(map[string]any{"serverContent": map[string]any{"interrupted": true}})
					send(map[string]any{"serverContent": map[string]any{"turnComplete": true}})

					// Now Turn B's genuine output + smaller usage (80/30) + completion!
					send(map[string]any{
						"serverContent": map[string]any{
							"outputTranscription": map[string]any{"text": "clean-B-only"},
							"turnComplete":        true,
						},
						"usageMetadata": map[string]any{
							"promptTokenCount":   80,
							"responseTokenCount": 30,
						},
					})
				}
			}
		}
	}))
	defer srv.Close()

	prov, _ := NewProvider(Options{Secrets: secrets, SoftRotationInterval: time.Hour})
	prov.testDialURL = wsURLForHTTPServer(srv)
	prov.testHTTPClient = srv.Client()

	var trMu sync.Mutex
	var gotBText string
	var bCompleteCount atomic.Int32
	var bErrCount atomic.Int32
	deltaACh := make(chan struct{}, 1)
	turnBDoneCh := make(chan struct{}, 2)

	eng, err := tutor.NewTutorEngine(tutor.Options{
		Policy:   pol,
		Provider: prov,
		Callbacks: tutor.Callbacks{
			OnTranscriptDelta: func(ep uint64, _, d string) {
				if d == "A-intro" {
					select {
					case deltaACh <- struct{}{}:
					default:
					}
					return
				}
				if ep == 2 {
					trMu.Lock()
					gotBText += d
					trMu.Unlock()
				}
			},
			OnError: func(error) {
				bErrCount.Add(1)
			},
			OnTurnComplete: func(ep uint64, _ string) {
				if ep == 2 {
					bCompleteCount.Add(1)
					select {
					case turnBDoneCh <- struct{}{}:
					default:
					}
				}
			},
		},
	})
	if err != nil {
		t.Fatalf("NewTutorEngine failed: %v", err)
	}
	defer func() { _ = eng.Close() }()
	if err := eng.Start(context.Background()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	if _, err := eng.SubmitTurn(context.Background(), tutor.TurnRequest{Text: "turn A"}); err != nil {
		t.Fatalf("SubmitTurn A failed: %v", err)
	}
	waitSignal(t, deltaACh, 2*time.Second, "Turn A delta")

	// Interrupt Turn A -> epoch 1 -> 2, and IMMEDIATELY barge in with Turn B BEFORE A finishes draining!
	rep := eng.InterruptReply(control.StopSourceDoubleEsc, "barge-in")
	if rep.NewEpoch != 2 {
		t.Fatalf("expected epoch 2, got %d", rep.NewEpoch)
	}
	if _, err := eng.SubmitTurn(context.Background(), tutor.TurnRequest{Text: "turn B"}); err != nil {
		t.Fatalf("SubmitTurn B failed: %v", err)
	}
	waitSignal(t, turnBEndReceived, 2*time.Second, "Turn B activityEnd on server")
	close(releaseTurnAFlow)

	waitSignal(t, turnBDoneCh, 2*time.Second, "Turn B completion")
	time.Sleep(30 * time.Millisecond)

	trMu.Lock()
	bText := gotBText
	trMu.Unlock()
	if strings.Contains(bText, "LEAKED-FROM-A") || bText != "clean-B-only" {
		t.Fatalf("P0-02 violation: Turn B transcript polluted: %q", bText)
	}
	if bCompleteCount.Load() != 1 || bErrCount.Load() != 0 {
		t.Fatalf("P0-02 violation: Turn B completions=%d errors=%d (want 1/0)", bCompleteCount.Load(), bErrCount.Load())
	}
	// P1-02: Both A (120/40) and smaller B (80/30) MUST settle to 200/70 with 0 stranded reservations!
	u := eng.BudgetSnapshot()
	if u.InputTokens != 200 || u.OutputTokens != 70 || u.ReservedInputTokens != 0 {
		t.Fatalf("P1-02 violation: expected 200/70 with 0 reserved, got in=%d out=%d resIn=%d", u.InputTokens, u.OutputTokens, u.ReservedInputTokens)
	}
	if got := activityStarts.Load(); got != 2 {
		t.Fatalf("expected Turn B to adopt interrupt activityStart (total=2), got %d", got)
	}
}

// =============================================================================
// 5. P0-03: Retained-Context Hard Budget Rejection & Partial Usage Reservation Preservation
// =============================================================================

func TestHardBudgetIncludesRetainedContextAndPartialUsagePreservesExposure(t *testing.T) {
	t.Run("HardBudgetIncludesRetainedContext", func(t *testing.T) {
		cfg := config.DefaultConfig()
		cfg.Provider.Active = config.ProviderGemini
		cfg.Provider.GeminiModel = config.DefaultGeminiModel
		cfg.Budget.SoftCostWarningUSD = 0.03
		cfg.Budget.HardCostLimitUSD = 0.045 // Enough for Turn 1 (~$0.035), NOT enough once 10,000 retained tokens accumulate!
		pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
			Config:          cfg,
			SessionID:       "sess-p03-ret",
			Epoch:           1,
			PinnedDisplayID: "disp-main",
		})
		if err != nil {
			t.Fatalf("BuildSessionPolicy failed: %v", err)
		}
		secrets := config.NewMemorySecretStore()
		_ = secrets.Set(config.SecretKeyGeminiAPIKey, []byte(testCanarySecret))

		var serverTurnCount atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			ctx := r.Context()
			send := func(v any) {
				b, _ := json.Marshal(v)
				_ = c.Write(ctx, websocket.MessageText, b)
			}
			_, _, _ = c.Read(ctx)
			send(map[string]any{"setupComplete": map[string]any{}})
			for {
				_, raw, err := c.Read(ctx)
				if err != nil {
					return
				}
				var msg map[string]any
				_ = json.Unmarshal(raw, &msg)
				if ri, ok := msg["realtimeInput"].(map[string]any); ok && ri["activityEnd"] != nil {
					serverTurnCount.Add(1)
					// Turn 1 reports 10,000 retained prompt tokens ($0.030 audio context) + small output ($0.005) = $0.035 spent; $0.010 remaining!
					send(map[string]any{
						"serverContent": map[string]any{"turnComplete": true},
						"usageMetadata": map[string]any{
							"promptTokenCount":   10000,
							"responseTokenCount": 400,
							"promptTokensDetails": []any{
								map[string]any{"modality": "AUDIO", "tokenCount": 10000},
							},
							"responseTokensDetails": []any{
								map[string]any{"modality": "AUDIO", "tokenCount": 400},
							},
						},
					})
				}
			}
		}))
		defer srv.Close()

		prov, _ := NewProvider(Options{Secrets: secrets, MaxOutputTokens: 512, SoftRotationInterval: time.Hour})
		prov.testDialURL = wsURLForHTTPServer(srv)
		prov.testHTTPClient = srv.Client()

		turn1Done := make(chan struct{}, 1)
		eng, err := tutor.NewTutorEngine(tutor.Options{
			Policy:   pol,
			Provider: prov,
			Callbacks: tutor.Callbacks{
				OnTurnComplete: func(uint64, string) {
					select {
					case turn1Done <- struct{}{}:
					default:
					}
				},
			},
		})
		if err != nil {
			t.Fatalf("NewTutorEngine failed: %v", err)
		}
		defer func() { _ = eng.Close() }()
		if err := eng.Start(context.Background()); err != nil {
			t.Fatalf("Start failed: %v", err)
		}

		if _, err := eng.SubmitTurn(context.Background(), tutor.TurnRequest{Text: "turn 1"}); err != nil {
			t.Fatalf("Turn 1 failed: %v", err)
		}
		waitSignal(t, turn1Done, 2*time.Second, "Turn 1 completion")

		// Turn 2 is just 2 chars ("hi"), yet retained 10,000-token context alone costs $0.030 >> $0.010 remaining!
		_, err = eng.SubmitTurn(context.Background(), tutor.TurnRequest{Text: "hi"})
		if !errors.Is(err, control.ErrBudgetExhausted) {
			t.Fatalf("P0-03 violation: expected ErrBudgetExhausted when retained context exceeds remaining budget, got %v", err)
		}
		if serverTurnCount.Load() != 1 {
			t.Fatalf("P0-03 violation: Turn 2 reached server despite budget exhaustion (count=%d)", serverTurnCount.Load())
		}
	})

	t.Run("PartialUsagePreservesOutstandingExposure", func(t *testing.T) {
		pol, secrets := buildGeminiPolicy(t, false)
		finishTurnCh := make(chan struct{})
		partialSentCh := make(chan struct{}, 1)

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			ctx := r.Context()
			send := func(v any) {
				b, _ := json.Marshal(v)
				_ = c.Write(ctx, websocket.MessageText, b)
			}
			_, _, _ = c.Read(ctx)
			send(map[string]any{"setupComplete": map[string]any{}})
			for {
				_, raw, err := c.Read(ctx)
				if err != nil {
					return
				}
				var msg map[string]any
				_ = json.Unmarshal(raw, &msg)
				if ri, ok := msg["realtimeInput"].(map[string]any); ok && ri["activityEnd"] != nil {
					// Partial mid-turn usage (turnComplete NOT set!).
					send(map[string]any{
						"serverContent": map[string]any{"outputTranscription": map[string]any{"text": "mid"}},
						"usageMetadata": map[string]any{
							"promptTokenCount":   100,
							"responseTokenCount": 50,
						},
					})
					select {
					case partialSentCh <- struct{}{}:
					default:
					}
					<-finishTurnCh
					send(map[string]any{
						"serverContent": map[string]any{"turnComplete": true},
						"usageMetadata": map[string]any{
							"promptTokenCount":   100,
							"responseTokenCount": 200,
						},
					})
				}
			}
		}))
		defer srv.Close()

		prov, _ := NewProvider(Options{Secrets: secrets, SoftRotationInterval: time.Hour})
		prov.testDialURL = wsURLForHTTPServer(srv)
		prov.testHTTPClient = srv.Client()

		turnDoneCh := make(chan struct{}, 1)
		eng, err := tutor.NewTutorEngine(tutor.Options{
			Policy:   pol,
			Provider: prov,
			Callbacks: tutor.Callbacks{
				OnTurnComplete: func(uint64, string) {
					select {
					case turnDoneCh <- struct{}{}:
					default:
					}
				},
			},
		})
		if err != nil {
			t.Fatalf("NewTutorEngine failed: %v", err)
		}
		defer func() { _ = eng.Close() }()
		if err := eng.Start(context.Background()); err != nil {
			t.Fatalf("Start failed: %v", err)
		}

		if _, err := eng.SubmitTurn(context.Background(), tutor.TurnRequest{Text: "partial test"}); err != nil {
			t.Fatalf("SubmitTurn failed: %v", err)
		}
		waitSignal(t, partialSentCh, 2*time.Second, "partial usage frame")
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) && eng.BudgetSnapshot().OutputTokens < 50 {
			time.Sleep(5 * time.Millisecond)
		}
		midSnap := eng.BudgetSnapshot()
		if midSnap.OutputTokens != 50 || midSnap.ReservedCostUSD <= 0 {
			t.Fatalf("P0-03 violation: partial usage wiped remaining reservation! out=%d resCost=%.6f", midSnap.OutputTokens, midSnap.ReservedCostUSD)
		}

		close(finishTurnCh)
		waitSignal(t, turnDoneCh, 2*time.Second, "final turn completion")
		endSnap := eng.BudgetSnapshot()
		if endSnap.OutputTokens != 200 || endSnap.ReservedCostUSD != 0 {
			t.Fatalf("expected final settlement with 0 residual hold, got out=%d resCost=%.6f", endSnap.OutputTokens, endSnap.ReservedCostUSD)
		}
	})
}

// =============================================================================
// 6. P1-03 & P1-10: Concurrent Connect/Close Safety & Saturated Event Stream EOF
// =============================================================================

func TestConcurrentCloseSafetyAndSaturatedEventsTerminalDisconnect(t *testing.T) {
	t.Run("CloseDuringReadyPublicationRepeated", func(t *testing.T) {
		pol, secrets := buildGeminiPolicy(t, false)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			_, _, _ = c.Read(r.Context())
			_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"setupComplete":{}}`))
			_, _, _ = c.Read(r.Context())
		}))
		defer srv.Close()

		for i := 0; i < 15; i++ {
			prov, _ := NewProvider(Options{Secrets: secrets, SoftRotationInterval: time.Hour})
			prov.testDialURL = wsURLForHTTPServer(srv)
			prov.testHTTPClient = srv.Client()

			done := make(chan struct{})
			go func() {
				_ = prov.Connect(context.Background(), pol)
				close(done)
			}()
			time.Sleep(time.Duration(i%4) * time.Millisecond)
			_ = prov.Close()
			waitSignal(t, done, 2*time.Second, "concurrent Connect exit")
		}
	})

	t.Run("SaturatedEventsGuaranteeTerminalDisconnect", func(t *testing.T) {
		pol, secrets := buildGeminiPolicy(t, false)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			ctx := r.Context()
			_, _, _ = c.Read(ctx)
			_ = c.Write(ctx, websocket.MessageText, []byte(`{"setupComplete":{}}`))
			for {
				_, raw, err := c.Read(ctx)
				if err != nil {
					return
				}
				var msg map[string]any
				_ = json.Unmarshal(raw, &msg)
				if ri, ok := msg["realtimeInput"].(map[string]any); ok && ri["activityEnd"] != nil {
					// Flood > eventChannelSize critical EventAudioDelta frames while consumer is stalled!
					pcm := base64.StdEncoding.EncodeToString(make([]byte, 64))
					for i := 0; i < eventChannelSize+30; i++ {
						_ = c.Write(ctx, websocket.MessageText, []byte(`{"serverContent":{"modelTurn":{"parts":[{"inlineData":{"mimeType":"audio/pcm;rate=24000","data":"`+pcm+`"}}]}}}`))
					}
					return
				}
			}
		}))
		defer srv.Close()

		prov, _ := NewProvider(Options{
			Secrets:              secrets,
			EmitTimeout:          60 * time.Millisecond,
			SoftRotationInterval: time.Hour,
		})
		prov.testDialURL = wsURLForHTTPServer(srv)
		prov.testHTTPClient = srv.Client()
		defer func() { _ = prov.Close() }()

		if err := prov.Connect(context.Background(), pol); err != nil {
			t.Fatalf("Connect failed: %v", err)
		}
		// Do NOT drain prov.Events() at all; submit a turn that saturates the 128-slot channel!
		if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{SessionID: pol.SessionID(), Epoch: 1, TurnID: "t-sat", Text: "flood"}); err != nil {
			t.Fatalf("SubmitTurn failed: %v", err)
		}

		// Wait > EmitTimeout so backpressure triggers authoritative stream termination, then drain -> MUST hit EOF!
		time.Sleep(180 * time.Millisecond)
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			select {
			case _, ok := <-prov.Events():
				if !ok {
					return // Authoritative EOF reached!
				}
			case <-time.After(200 * time.Millisecond):
			}
		}
		t.Fatal("P1-10 violation: provider left Events() permanently open after backpressure saturation!")
	})
}

// =============================================================================
// 7. P1-04, P1-05, P1-06, P1-07, P2-06: Single-Flight Rotation, Dirty Dominance,
//    GoAway Deadline, Dead Replacement Rejection & Budget Sync
// =============================================================================

func TestSingleFlightRotationDirtyDominanceGoAwayDeadlineDeadReplacementAndBudgetSync(t *testing.T) {
	t.Run("GoAwaySequentialResumptionUpdatesBudgetAndCoalesces", func(t *testing.T) {
		pol, secrets := buildGeminiPolicy(t, false)
		budget := control.NewSessionBudget(control.DefaultGeminiLiveLimits())

		var connSeq atomic.Int32
		var nonSequential atomic.Bool
		conn1Closed := make(chan struct{})
		var mu sync.Mutex
		var seenHandles []string

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := connSeq.Add(1)
			if n == 2 {
				// Prove client closed conn 1 before dialing conn 2 without racing conn 1's handler defer.
				// If client dialed conn 2 while conn 1 was still open, conn 1's Read blocks forever and this times out.
				select {
				case <-conn1Closed:
				case <-time.After(500 * time.Millisecond):
					nonSequential.Store(true)
				}
			}
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() {
				_ = c.CloseNow()
				if n == 1 {
					close(conn1Closed)
				}
			}()

			ctx := r.Context()
			send := func(v any) {
				b, _ := json.Marshal(v)
				_ = c.Write(ctx, websocket.MessageText, b)
			}
			_, raw, err := c.Read(ctx)
			if err != nil {
				return
			}
			var first map[string]any
			_ = json.Unmarshal(raw, &first)
			if s, ok := first["setup"].(map[string]any); ok {
				if sr, ok := s["sessionResumption"].(map[string]any); ok {
					h, _ := sr["handle"].(string)
					mu.Lock()
					seenHandles = append(seenHandles, h)
					mu.Unlock()
				}
			}
			send(map[string]any{"setupComplete": map[string]any{}})
			if n == 1 {
				send(map[string]any{"sessionResumptionUpdate": map[string]any{"resumable": true, "newHandle": testResumeSecret}})
				send(map[string]any{"goAway": map[string]any{"timeLeft": "0.10s"}})
			}
			_, _, _ = c.Read(ctx)
		}))
		defer srv.Close()

		t0 := time.Now()
		prov, _ := NewProvider(Options{
			Secrets:              secrets,
			Budget:               budget,
			GoAwaySafetyMargin:   40 * time.Millisecond,
			SoftRotationInterval: time.Hour,
		})
		prov.testDialURL = wsURLForHTTPServer(srv)
		prov.testHTTPClient = srv.Client()
		defer func() { _ = prov.Close() }()

		if err := prov.Connect(context.Background(), pol); err != nil {
			t.Fatalf("Connect failed: %v", err)
		}
		_, _ = waitEvent(t, prov.Events(), time.Second)

		ev, ok := waitEvent(t, prov.Events(), 2*time.Second)
		elapsed := time.Since(t0)
		if !ok || ev.Kind != realtime.EventWarning || ev.ReasonCode != "session_rotated" {
			t.Fatalf("expected session_rotated, got %s ok=%v", safeEventSummary(ev), ok)
		}
		if strings.Contains(ev.Text, testResumeSecret) {
			t.Fatal("secret resumption handle leaked into EventWarning!")
		}
		if elapsed < 45*time.Millisecond {
			t.Fatalf("expected GoAway delay honoring timeLeft-margin (~60ms), rotated too fast at %v", elapsed)
		}
		if nonSequential.Load() {
			t.Fatal("expected sequential cutover (conn 1 closed before conn 2), observed overlapping live connections")
		}
		// P2-06: Budget MUST record the connection rotation while preserving cumulative spend!
		if snap := budget.Snapshot(); snap.ConnectionRotations != 1 {
			t.Fatalf("P2-06 violation: expected SessionBudget ConnectionRotations=1, got %d", snap.ConnectionRotations)
		}
		mu.Lock()
		handlesCopy := append([]string(nil), seenHandles...)
		mu.Unlock()
		if len(handlesCopy) != 2 || handlesCopy[0] != "" || handlesCopy[1] != testResumeSecret {
			t.Fatal("resumption handle was not sequentially consumed once on replacement")
		}
	})

	t.Run("DirtyRotationDominatesGoAwayAndSoftTimer", func(t *testing.T) {
		pol, secrets := buildGeminiPolicy(t, true)
		var mu sync.Mutex
		var conn2Handle string
		var connSeq atomic.Int32

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			n := connSeq.Add(1)
			ctx := r.Context()
			send := func(v any) {
				b, _ := json.Marshal(v)
				_ = c.Write(ctx, websocket.MessageText, b)
			}
			_, raw, err := c.Read(ctx)
			if err != nil {
				return
			}
			var first map[string]any
			_ = json.Unmarshal(raw, &first)
			if n == 2 {
				if s, ok := first["setup"].(map[string]any); ok {
					if sr, ok := s["sessionResumption"].(map[string]any); ok {
						h, _ := sr["handle"].(string)
						mu.Lock()
						conn2Handle = h
						mu.Unlock()
					}
				}
			}
			send(map[string]any{"setupComplete": map[string]any{}})
			if n == 1 {
				send(map[string]any{"sessionResumptionUpdate": map[string]any{"resumable": true, "newHandle": testResumeSecret}})
			}
			for {
				if _, _, err := c.Read(ctx); err != nil {
					return
				}
			}
		}))
		defer srv.Close()

		prov, _ := NewProvider(Options{Secrets: secrets, SoftRotationInterval: time.Hour})
		prov.testDialURL = wsURLForHTTPServer(srv)
		prov.testHTTPClient = srv.Client()
		defer func() { _ = prov.Close() }()

		if err := prov.Connect(context.Background(), pol); err != nil {
			t.Fatalf("Connect failed: %v", err)
		}
		_, _ = waitEvent(t, prov.Events(), time.Second)

		// Wait until resumption handle is stored, then simulate colliding dirty reset + go_away!
		time.Sleep(20 * time.Millisecond)
		prov.mu.Lock()
		prov.markDirtyAndQueueRotationLocked("abandoned_audio_cancel", 1)
		prov.queueRotationLocked("go_away", 1, false) // Must NOT overwrite dirty reset dominance!
		prov.mu.Unlock()
		prov.wakeRotationCoordinator()

		ev, ok := waitEvent(t, prov.Events(), 2*time.Second)
		if !ok || ev.Kind != realtime.EventWarning || ev.ReasonCode != "context_reset" {
			t.Fatalf("P1-04 violation: dirty rotation should emit context_reset, got %s ok=%v", safeEventSummary(ev), ok)
		}
		mu.Lock()
		h2 := conn2Handle
		mu.Unlock()
		if h2 != "" {
			t.Fatal("P1-04 violation: dirty generation leaked resumption handle to replacement setup!")
		}
	})

	t.Run("Idle1008RecoveryWithSubmitWaitAndDeadReplacementRejection", func(t *testing.T) {
		pol, secrets := buildGeminiPolicy(t, false)
		var connSeq atomic.Int32
		dropConn1 := make(chan struct{})

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			n := connSeq.Add(1)
			ctx := r.Context()
			send := func(v any) {
				b, _ := json.Marshal(v)
				_ = c.Write(ctx, websocket.MessageText, b)
			}
			_, _, err = c.Read(ctx)
			if err != nil {
				return
			}
			send(map[string]any{"setupComplete": map[string]any{}})

			switch n {
			case 1:
				send(map[string]any{"sessionResumptionUpdate": map[string]any{"resumable": true, "newHandle": "h-conn-1"}})
				<-dropConn1
				_ = c.Close(websocket.StatusPolicyViolation, "120s idle "+testCanarySecret)
			case 2:
				// Healthy replacement after 1008 recovery; then trigger GoAway toward dead conn 3!
				for {
					_, raw, err := c.Read(ctx)
					if err != nil {
						return
					}
					var msg map[string]any
					_ = json.Unmarshal(raw, &msg)
					if ri, ok := msg["realtimeInput"].(map[string]any); ok && ri["activityEnd"] != nil {
						send(map[string]any{"serverContent": map[string]any{"turnComplete": true}})
						send(map[string]any{"goAway": map[string]any{"timeLeft": "0.01s"}})
					}
				}
			case 3:
				// P1-06: Replacement closes IMMEDIATELY after setupComplete -> must NOT publish dead conn!
				_ = c.Close(websocket.StatusInternalError, "dead immediately")
			}
		}))
		defer srv.Close()

		// SoftRotationInterval=time.Hour guarantees 1008 is the ONLY trigger (no soft-timer false positive!).
		prov, _ := NewProvider(Options{
			Secrets:              secrets,
			SoftRotationInterval: time.Hour,
			GoAwaySafetyMargin:   5 * time.Millisecond,
		})
		prov.testDialURL = wsURLForHTTPServer(srv)
		prov.testHTTPClient = srv.Client()
		defer func() { _ = prov.Close() }()

		if err := prov.Connect(context.Background(), pol); err != nil {
			t.Fatalf("Connect failed: %v", err)
		}
		_, _ = waitEvent(t, prov.Events(), time.Second)
		time.Sleep(20 * time.Millisecond)

		close(dropConn1)
		ev, ok := waitEvent(t, prov.Events(), 2*time.Second)
		if !ok || ev.Kind != realtime.EventWarning || ev.ReasonCode != "session_rotated" || !strings.Contains(ev.Text, "idle_1008_recovery") {
			t.Fatalf("expected idle_1008_recovery rotation, got %s ok=%v", safeEventSummary(ev), ok)
		}
		if strings.Contains(ev.Text, testCanarySecret) {
			t.Fatal("canary credential from 1008 close reason leaked into warning!")
		}

		// Submit turn on conn 2 -> succeeds, then conn 2 sends GoAway -> conn 3 dies right after setupComplete!
		if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{SessionID: pol.SessionID(), Epoch: 1, TurnID: "t-c2", Text: "ok"}); err != nil {
			t.Fatalf("SubmitTurn on recovered conn 2 failed: %v", err)
		}
		sawTurnComplete := false
		sawDisc := false
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) && (!sawTurnComplete || !sawDisc) {
			ev, ok := waitEvent(t, prov.Events(), time.Second)
			if !ok {
				sawDisc = true
				break
			}
			if ev.Kind == realtime.EventTurnComplete {
				sawTurnComplete = true
			}
			if ev.Kind == realtime.EventDisconnected {
				sawDisc = true
			}
		}
		if !sawTurnComplete || !sawDisc {
			t.Fatalf("P1-06 violation: expected turn complete then authoritative disconnect on dead replacement, got tc=%v disc=%v", sawTurnComplete, sawDisc)
		}
	})

	t.Run("GoAwayHardDeadlineAbortsLongRunningTurnAndRotates", func(t *testing.T) {
		pol, secrets := buildGeminiPolicy(t, false)
		var connSeq atomic.Int32

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			n := connSeq.Add(1)
			ctx := r.Context()
			send := func(v any) {
				b, _ := json.Marshal(v)
				_ = c.Write(ctx, websocket.MessageText, b)
			}
			_, _, _ = c.Read(ctx)
			send(map[string]any{"setupComplete": map[string]any{}})

			if n == 1 {
				for {
					_, raw, err := c.Read(ctx)
					if err != nil {
						return
					}
					var msg map[string]any
					_ = json.Unmarshal(raw, &msg)
					if ri, ok := msg["realtimeInput"].(map[string]any); ok && ri["activityEnd"] != nil {
						// Turn hangs forever while server sends GoAway 120ms deadline!
						send(map[string]any{"goAway": map[string]any{"timeLeft": "0.12s"}})
					}
				}
			}
			_, _, _ = c.Read(ctx)
		}))
		defer srv.Close()

		prov, _ := NewProvider(Options{
			Secrets:              secrets,
			GoAwaySafetyMargin:   60 * time.Millisecond,
			SoftRotationInterval: time.Hour,
		})
		prov.testDialURL = wsURLForHTTPServer(srv)
		prov.testHTTPClient = srv.Client()
		defer func() { _ = prov.Close() }()

		if err := prov.Connect(context.Background(), pol); err != nil {
			t.Fatalf("Connect failed: %v", err)
		}
		_, _ = waitEvent(t, prov.Events(), time.Second)

		if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{SessionID: pol.SessionID(), Epoch: 1, TurnID: "t-long", Text: "long turn"}); err != nil {
			t.Fatalf("SubmitTurn failed: %v", err)
		}

		sawDeadlineErr := false
		sawRotated := false
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) && (!sawDeadlineErr || !sawRotated) {
			ev, ok := waitEvent(t, prov.Events(), time.Second)
			if !ok {
				t.Fatal("events closed unexpectedly")
			}
			if ev.Kind == realtime.EventError && ev.ReasonCode == "go_away_deadline" {
				sawDeadlineErr = true
			}
			if ev.Kind == realtime.EventWarning && (ev.ReasonCode == "context_reset" || ev.ReasonCode == "session_rotated") {
				if !sawDeadlineErr {
					t.Fatal("rotation fired BEFORE active turn received go_away_deadline error!")
				}
				sawRotated = true
			}
		}
		if !sawDeadlineErr || !sawRotated {
			t.Fatalf("P1-07 violation: expected go_away_deadline followed by rotation, got err=%v rot=%v", sawDeadlineErr, sawRotated)
		}
	})
}

// =============================================================================
// 8. P1-08 & P1-09: Tool Cancellation (Selected Ack + Pending Overlay + Eviction) & Tool Flood Cleanup
// =============================================================================

func TestToolCancellationRevokesSelectedAckAndOverlayAndToolFloodCleansUp(t *testing.T) {
	pol, secrets := buildGeminiPolicy(t, false)

	var mu sync.Mutex
	var sentRespIDs []string
	cancelSentCh := make(chan struct{}, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }()
		ctx := r.Context()
		send := func(v any) {
			b, _ := json.Marshal(v)
			_ = c.Write(ctx, websocket.MessageText, b)
		}
		_, _, _ = c.Read(ctx)
		send(map[string]any{"setupComplete": map[string]any{}})

		turnIdx := 0
		for {
			_, raw, err := c.Read(ctx)
			if err != nil {
				return
			}
			var msg map[string]any
			_ = json.Unmarshal(raw, &msg)
			if tr, ok := msg["toolResponse"].(map[string]any); ok {
				if frs, ok := tr["functionResponses"].([]any); ok {
					mu.Lock()
					for _, f := range frs {
						if fm, ok := f.(map[string]any); ok {
							if id, ok := fm["id"].(string); ok {
								sentRespIDs = append(sentRespIDs, id)
							}
						}
					}
					mu.Unlock()
				}
			}
			if ri, ok := msg["realtimeInput"].(map[string]any); ok && ri["activityEnd"] != nil {
				turnIdx++
				if turnIdx == 1 {
					// Emit toolCall "call-revoke" drawing circle id="c-rev", THEN cancel it WHILE writer selected it!
					args := map[string]any{
						"observation_id": "obs-tc1",
						"space":          "frame_px",
						"annotations": []any{
							map[string]any{"op": "circle", "id": "c-rev", "points": []any{map[string]any{"x": 150, "y": 150}}, "radius": 24},
						},
					}
					send(map[string]any{
						"toolCall": map[string]any{
							"functionCalls": []any{
								map[string]any{"id": "call-revoke", "name": AnnotateScreenToolName, "args": args},
							},
						},
					})
					<-cancelSentCh
					// Send 140 unrelated cancellations FIRST to prove eviction NEVER evicts pending "call-revoke"!
					send(map[string]any{"toolCallCancellation": map[string]any{"ids": []string{"call-revoke"}}})
					for batch := 0; batch < 3; batch++ {
						flood := make([]string, 50)
						for i := range flood {
							flood[i] = fmt.Sprintf("noise-%d-%d", batch, i)
						}
						send(map[string]any{"toolCallCancellation": map[string]any{"ids": flood}})
					}
					send(map[string]any{"serverContent": map[string]any{"turnComplete": true}})
				} else {
					// Turn 2: tool flood > MaxToolCallsPerMessage fails closed AND cleans up turn so Turn 3 succeeds!
					calls := make([]any, 0, MaxToolCallsPerMessage+2)
					args := map[string]any{"observation_id": "obs-tc2", "space": "frame_px", "annotations": []any{map[string]any{"op": "clear"}}}
					for i := 0; i < MaxToolCallsPerMessage+2; i++ {
						calls = append(calls, map[string]any{"id": fmt.Sprintf("flood-%d", i), "name": AnnotateScreenToolName, "args": args})
					}
					send(map[string]any{"toolCall": map[string]any{"functionCalls": calls}})
				}
			}
		}
	}))
	defer srv.Close()

	gateEntered := make(chan struct{})
	gateRelease := make(chan struct{})
	var gateOnce sync.Once
	var relOnce sync.Once
	releaseGate := func() { relOnce.Do(func() { close(gateRelease) }) }
	t.Cleanup(releaseGate)

	prov, _ := NewProvider(Options{Secrets: secrets, SoftRotationInterval: time.Hour})
	prov.testDialURL = wsURLForHTTPServer(srv)
	prov.testHTTPClient = srv.Client()
	prov.testMinVideoInterval = time.Millisecond
	prov.testWriteGate = func(kind frameKind) {
		if kind == frameToolResponse {
			gateOnce.Do(func() {
				close(gateEntered)
				<-gateRelease
			})
		}
	}

	ov := &testOverlayCapture{
		geom: tutor.OverlayGeometry{DisplayID: "disp-main", LogicalSize: domain.Size{Width: 1280, Height: 720}, GeometryRevision: 1},
	}
	turnDoneCh := make(chan struct{}, 2)
	errCh := make(chan error, 2)

	eng, err := tutor.NewTutorEngine(tutor.Options{
		Policy:          pol,
		Provider:        prov,
		Overlay:         ov,
		Revisions:       ov,
		ExclusionHealth: testExclusionOK{},
		Callbacks: tutor.Callbacks{
			OnTurnComplete: func(uint64, string) {
				select {
				case turnDoneCh <- struct{}{}:
				default:
				}
			},
			OnError: func(e error) {
				select {
				case errCh <- e:
				default:
				}
			},
		},
	})
	if err != nil {
		t.Fatalf("NewTutorEngine failed: %v", err)
	}
	defer func() { _ = eng.Close() }()
	if err := eng.Start(context.Background()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	obs1 := makePhysicalObs(t, pol.SessionID(), "obs-tc1", 1)
	if _, err := eng.SubmitTurn(context.Background(), tutor.TurnRequest{
		Text:              "draw then cancel",
		Observation:       &obs1,
		ObservationSource: tutor.SourcePhysicalCapture,
	}); err != nil {
		t.Fatalf("SubmitTurn 1 failed: %v", err)
	}

	// Writer has ALREADY SELECTED call-revoke's toolResponse and is paused right before conn.Write!
	waitSignal(t, gateEntered, 2*time.Second, "toolResponse gate")
	close(cancelSentCh)
	// Wait until Turn 1 completes (which guarantees server's toolCallCancellation + 150-ID flood was processed!).
	waitSignal(t, turnDoneCh, 2*time.Second, "Turn 1 completion")
	releaseGate()
	time.Sleep(40 * time.Millisecond)

	mu.Lock()
	idsCopy := append([]string(nil), sentRespIDs...)
	mu.Unlock()
	for _, id := range idsCopy {
		if id == "call-revoke" {
			t.Fatal("P1-08 violation: writer-selected toolResponse call-revoke leaked onto wire after toolCallCancellation!")
		}
	}
	if len(ov.Items()) != 0 {
		t.Fatalf("P1-08 violation: cancelled tool call overlay survived in OverlaySink (count=%d)!", len(ov.Items()))
	}

	// Turn 2: tool flood fails closed via bounded decoder -> failTurnToolLimit releases turn cleanly!
	obs2 := makePhysicalObs(t, pol.SessionID(), "obs-tc2", 1)
	if _, err := eng.SubmitTurn(context.Background(), tutor.TurnRequest{
		Text:              "flood",
		Observation:       &obs2,
		ObservationSource: tutor.SourcePhysicalCapture,
	}); err != nil {
		t.Fatalf("SubmitTurn 2 failed: %v", err)
	}
	select {
	case <-errCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected tool_call_limit_exceeded OnError")
	}
}

// =============================================================================
// 9. P2-02 (1 FPS Production Floor), P2-03 (Context Cleanup), P2-04 (Secret Hygiene)
// =============================================================================

type leakyErrorSecretReader struct{}

func (leakyErrorSecretReader) Get(config.SecretKey) ([]byte, error) {
	return []byte(testCanarySecret), errors.New("keychain failure exposing " + testCanarySecret)
}

func (leakyErrorSecretReader) Has(config.SecretKey) (bool, error) { return true, nil }

func TestProduction1FPSFloorContextCleanupAndSecretHygiene(t *testing.T) {
	// P2-02: Public Options.MinVideoFrameInterval < 1s MUST clamp UP to 1s production floor!
	t.Run("ProductionVideoRateLimitFloor", func(t *testing.T) {
		_, secrets := buildGeminiPolicy(t, false)
		prov, err := NewProvider(Options{
			Secrets:               secrets,
			MinVideoFrameInterval: 10 * time.Millisecond, // Attempt to bypass 1 FPS via public Option!
		})
		if err != nil {
			t.Fatalf("NewProvider failed: %v", err)
		}
		if got := prov.effectiveMinVideoInterval(); got != DefaultMinVideoFrameInterval {
			t.Fatalf("P2-02 violation: public Option bypassed 1 FPS floor: got %v want %v", got, DefaultMinVideoFrameInterval)
		}
	})

	// P2-03: Completed turns MUST cancel both submitCtx and sendCtx (zero leaked contexts across many turns).
	t.Run("CompletedTurnContextCleanup", func(t *testing.T) {
		pol, secrets := buildGeminiPolicy(t, false)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			ctx := r.Context()
			_, _, _ = c.Read(ctx)
			_ = c.Write(ctx, websocket.MessageText, []byte(`{"setupComplete":{}}`))
			for {
				_, raw, err := c.Read(ctx)
				if err != nil {
					return
				}
				var msg map[string]any
				_ = json.Unmarshal(raw, &msg)
				if ri, ok := msg["realtimeInput"].(map[string]any); ok && ri["activityEnd"] != nil {
					_ = c.Write(ctx, websocket.MessageText, []byte(`{"serverContent":{"turnComplete":true}}`))
				}
			}
		}))
		defer srv.Close()

		prov, _ := NewProvider(Options{Secrets: secrets, SoftRotationInterval: time.Hour})
		prov.testDialURL = wsURLForHTTPServer(srv)
		prov.testHTTPClient = srv.Client()
		defer func() { _ = prov.Close() }()

		if err := prov.Connect(context.Background(), pol); err != nil {
			t.Fatalf("Connect failed: %v", err)
		}
		_, _ = waitEvent(t, prov.Events(), time.Second)

		for i := 0; i < 40; i++ {
			if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{
				SessionID: pol.SessionID(),
				Epoch:     1,
				TurnID:    fmt.Sprintf("turn-%d", i),
				Text:      "ping",
			}); err != nil {
				t.Fatalf("turn %d failed: %v", i, err)
			}
			prov.mu.Lock()
			var sendCtx context.Context
			if prov.activeTurn != nil {
				sendCtx = prov.activeTurn.sendCtx
			}
			prov.mu.Unlock()
			ev, ok := waitEvent(t, prov.Events(), time.Second)
			if !ok || ev.Kind != realtime.EventTurnComplete {
				t.Fatalf("turn %d expected TurnComplete, got %s", i, safeEventSummary(ev))
			}
			if sendCtx != nil {
				select {
				case <-sendCtx.Done():
				case <-time.After(200 * time.Millisecond):
					t.Fatalf("P2-03 violation: completed turn %d leaked uncancelled sendCtx!", i)
				}
			}
		}
	})

	// P2-04: SecretReader errors never leak credentials; late resumption handle after Close is rejected!
	t.Run("SecretReaderErrorAndLateHandleAfterClose", func(t *testing.T) {
		pol, secrets := buildGeminiPolicy(t, false)
		provBad, _ := NewProvider(Options{Secrets: leakyErrorSecretReader{}})
		err := provBad.Connect(context.Background(), pol)
		if err == nil {
			t.Fatal("expected Connect error with failing SecretReader")
		}
		if strings.Contains(err.Error(), testCanarySecret) {
			t.Fatal("P2-04 violation: SecretReader error leaked canary credential!")
		}

		prov2, _ := NewProvider(Options{Secrets: secrets})
		_ = prov2.Close()
		fakeInst := &connInstance{gen: 1}
		prov2.handleSessionResumptionUpdate(fakeInst, &serverSessionResumptionUpdate{
			Resumable: true,
			NewHandle: testResumeSecret,
		})
		prov2.mu.Lock()
		leakedLen := len(prov2.resumeHandle)
		prov2.mu.Unlock()
		if leakedLen != 0 {
			t.Fatal("P2-04 violation: late sessionResumptionUpdate repopulated resumeHandle after Close!")
		}
	})
}

func TestV071GeminiNullToolArgsAndMixedCaseMIMEType(t *testing.T) {
	t.Run("null_args_rejected_without_panic", func(t *testing.T) {
		var fc serverFunctionCall
		if err := json.Unmarshal([]byte(`{"id":"c1","name":"annotate_screen","args":null}`), &fc); err != nil {
			t.Fatalf("unmarshal null args functionCall: %v", err)
		}
		_, _, err := parseAnnotateScreenToolCall(fc.Name, fc.Args, turnAnnotationContext{
			SessionID:     "sess-1",
			Epoch:         1,
			TurnID:        "turn-1",
			ObservationID: "obs-1",
		})
		if !errors.Is(err, ErrInvalidToolArgs) {
			t.Fatalf("expected ErrInvalidToolArgs for null args, got %v", err)
		}
	})

	t.Run("mixed_case_spaced_audio_pcm_mime_decoded", func(t *testing.T) {
		pol, secrets := buildGeminiPolicy(t, false)
		pcmSample := []byte{0x01, 0x00, 0x02, 0x00, 0x03, 0x00, 0x04, 0x00}
		encodedPCM := base64.StdEncoding.EncodeToString(pcmSample)

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = c.Close(websocket.StatusNormalClosure, "done") }()
			ctx := r.Context()
			_, _, _ = c.Read(ctx) // setup
			_ = c.Write(ctx, websocket.MessageText, []byte(`{"setupComplete":{}}`))
			for {
				_, raw, err := c.Read(ctx)
				if err != nil {
					return
				}
				var msg map[string]any
				_ = json.Unmarshal(raw, &msg)
				if ri, ok := msg["realtimeInput"].(map[string]any); ok && ri["activityEnd"] != nil {
					payload := fmt.Sprintf(`{"serverContent":{"modelTurn":{"parts":[{"inlineData":{"mimeType":"Audio/PCM; rate=24000","data":"%s"}}]},"turnComplete":true}}`, encodedPCM)
					_ = c.Write(ctx, websocket.MessageText, []byte(payload))
				}
			}
		}))
		defer srv.Close()

		prov, _ := NewProvider(Options{Secrets: secrets, SoftRotationInterval: time.Hour})
		prov.testDialURL = wsURLForHTTPServer(srv)
		prov.testHTTPClient = srv.Client()
		defer func() { _ = prov.Close() }()

		if err := prov.Connect(context.Background(), pol); err != nil {
			t.Fatalf("Connect failed: %v", err)
		}
		_, _ = waitEvent(t, prov.Events(), time.Second)

		if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{
			SessionID: pol.SessionID(),
			Epoch:     1,
			TurnID:    "turn-mime",
			Text:      "hello",
		}); err != nil {
			t.Fatalf("SubmitTurn failed: %v", err)
		}

		sawAudio := false
		deadline := time.After(2 * time.Second)
		for !sawAudio {
			select {
			case ev := <-prov.Events():
				if ev.Kind == realtime.EventAudioDelta {
					if !bytes.Equal(ev.AudioPCM16, pcmSample) {
						t.Fatalf("unexpected decoded PCM bytes: got %x want %x", ev.AudioPCM16, pcmSample)
					}
					sawAudio = true
				}
			case <-deadline:
				t.Fatal("timed out waiting for EventAudioDelta with mixed-case spaced MIME type")
			}
		}
	})
}

func TestBuildSetupPayloadMediaResolution(t *testing.T) {
	rawEnabled, err := buildSetupPayload("models/gemini-2.5-flash", "Puck", "", "", 1024, 32000, 16000, true)
	if err != nil {
		t.Fatalf("buildSetupPayload enabled: %v", err)
	}
	if !strings.Contains(string(rawEnabled), `"mediaResolution":"MEDIA_RESOLUTION_HIGH"`) {
		t.Fatalf("expected mediaResolution MEDIA_RESOLUTION_HIGH when screen sharing enabled, got %s", rawEnabled)
	}

	rawDisabled, err := buildSetupPayload("models/gemini-2.5-flash", "Puck", "", "", 1024, 32000, 16000, false)
	if err != nil {
		t.Fatalf("buildSetupPayload disabled: %v", err)
	}
	if strings.Contains(string(rawDisabled), "mediaResolution") {
		t.Fatalf("expected mediaResolution omitted when screen sharing disabled, got %s", rawDisabled)
	}
}
