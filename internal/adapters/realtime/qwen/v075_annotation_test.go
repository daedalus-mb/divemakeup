package qwen

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/web-casa/divemakeup/internal/adapters/realtime/gemini"
	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

func TestV075SessionUpdateNestedToolSchemaAndDroppedToolsWarning(t *testing.T) {
	// 1. Exact nested wire JSON shape required by DashScope qwen3.8-omni-flash-realtime.
	raw, err := buildSessionUpdatePayload("evt-1", DefaultVoice, "")
	if err != nil {
		t.Fatalf("buildSessionUpdatePayload failed: %v", err)
	}
	var env map[string]any
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("unmarshal session.update failed: %v", err)
	}
	sess := env["session"].(map[string]any)
	tools := sess["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(tools))
	}
	tool := tools[0].(map[string]any)
	if tool["type"] != "function" {
		t.Fatalf("expected tool.type=function, got %#v", tool["type"])
	}
	// Top-level flat name/description/parameters MUST NOT appear on DashScope nested schema.
	for _, flatKey := range []string{"name", "description", "parameters"} {
		if _, exists := tool[flatKey]; exists {
			t.Fatalf("unexpected flat key %q at top level of tool definition: %#v", flatKey, tool)
		}
	}
	fn, ok := tool["function"].(map[string]any)
	if !ok {
		t.Fatalf("expected nested tool.function object, got %#v", tool["function"])
	}
	if fn["name"] != AnnotateScreenToolName {
		t.Fatalf("expected tool.function.name=%q, got %#v", AnnotateScreenToolName, fn["name"])
	}
	if desc, _ := fn["description"].(string); strings.TrimSpace(desc) == "" {
		t.Fatal("expected non-empty tool.function.description")
	}
	if _, ok := fn["parameters"].(map[string]any); !ok {
		t.Fatalf("expected tool.function.parameters object, got %#v", fn["parameters"])
	}

	// 2. session.updated echoing tools without annotate_screen emits a sanitized warning (without failing handshake).
	cases := []struct {
		name        string
		updatedSess map[string]any
		expectWarn  bool
	}{
		{
			name:        "omitted_tools_no_warning",
			updatedSess: map[string]any{"id": "s-tools", "turn_detection": nil},
			expectWarn:  false,
		},
		{
			name:        "null_tools_no_warning",
			updatedSess: map[string]any{"id": "s-tools", "turn_detection": nil, "tools": nil},
			expectWarn:  false,
		},
		{
			name:        "empty_tools_warns",
			updatedSess: map[string]any{"id": "s-tools", "turn_detection": nil, "tools": []any{}},
			expectWarn:  true,
		},
		{
			name: "other_tool_only_warns",
			updatedSess: map[string]any{
				"id":             "s-tools",
				"turn_detection": nil,
				"tools": []any{
					map[string]any{"type": "function", "function": map[string]any{"name": "unrelated_tool"}},
				},
			},
			expectWarn: true,
		},
		{
			name: "nested_annotate_screen_no_warning",
			updatedSess: map[string]any{
				"id":             "s-tools",
				"turn_detection": nil,
				"tools": []any{
					map[string]any{"type": "function", "function": map[string]any{"name": AnnotateScreenToolName}},
				},
			},
			expectWarn: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pol, secrets := buildQwenPolicy(t, config.QwenRegionCN, "ws-v075-tools", false)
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
				send(map[string]any{"type": "session.created", "session": map[string]any{"id": "s-tools"}})
				_, _, _ = c.Read(r.Context())
				send(map[string]any{"type": "session.updated", "session": tc.updatedSess})
				_, _, _ = c.Read(r.Context())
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
				t.Fatalf("Connect failed unexpectedly: %v", err)
			}
			ev, ok := waitEvent(t, p.Events(), time.Second)
			if !ok || ev.Kind != realtime.EventSessionReady {
				t.Fatalf("expected EventSessionReady first, got %+v ok=%v", ev, ok)
			}
			if tc.expectWarn {
				warnEv, ok := waitEvent(t, p.Events(), time.Second)
				if !ok || warnEv.Kind != realtime.EventWarning || warnEv.ReasonCode != "session_tools_missing_annotate" {
					t.Fatalf("expected session_tools_missing_annotate warning, got %+v ok=%v", warnEv, ok)
				}
			} else {
				select {
				case extra := <-p.Events():
					t.Fatalf("unexpected extra event: %+v", extra)
				case <-time.After(40 * time.Millisecond):
				}
			}
		})
	}
}

func TestV075ServerOutputItemFlatAndNestedFunctionParsing(t *testing.T) {
	flat := serverOutputItem{
		Type:      "function_call",
		CallID:    "c-flat",
		Name:      AnnotateScreenToolName,
		Arguments: `{"annotations":[{"op":"clear"}]}`,
	}
	if n, a := flat.resolvedFunction(); n != AnnotateScreenToolName || a != flat.Arguments {
		t.Fatalf("flat resolvedFunction mismatch: %q %q", n, a)
	}

	nested := serverOutputItem{
		Type:   "function_call",
		CallID: "c-nested",
		Function: &serverFunctionCall{
			Name:      AnnotateScreenToolName,
			Arguments: `{"annotations":[{"op":"clear"}]}`,
		},
	}
	if n, a := nested.resolvedFunction(); n != AnnotateScreenToolName || a != nested.Function.Arguments {
		t.Fatalf("nested resolvedFunction mismatch: %q %q", n, a)
	}

	// Verify live WebSocket dispatch handles nested function inside output_item.done and response.done.output.
	pol, secrets := buildQwenPolicy(t, config.QwenRegionCN, "ws-v075-nested", false)
	validArgs := `{"space":"tile_norm_1000","annotations":[{"op":"rect","x":100,"y":200,"width":300,"height":150}]}`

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
		send(map[string]any{"type": "session.created", "session": map[string]any{"id": "s-nest"}})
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
				send(map[string]any{"type": "session.updated", "session": map[string]any{"id": "s-nest", "turn_detection": nil}})
			case "input_audio_buffer.commit":
				send(map[string]any{"type": "input_audio_buffer.committed", "item_id": "i-nest"})
			case "response.create":
				rc++
				if rc == 1 {
					send(map[string]any{"type": "response.created", "response": map[string]any{"id": "resp-nest-1"}})
					send(map[string]any{
						"type":        "response.output_item.done",
						"response_id": "resp-nest-1",
						"item": map[string]any{
							"type":    "function_call",
							"call_id": "call-nested-1",
							"function": map[string]any{
								"name":      AnnotateScreenToolName,
								"arguments": validArgs,
							},
						},
					})
					send(map[string]any{
						"type": "response.done",
						"response": map[string]any{
							"id":     "resp-nest-1",
							"status": "completed",
							"output": []map[string]any{
								{
									"type":    "function_call",
									"call_id": "call-nested-2",
									"function": map[string]any{
										"name":      AnnotateScreenToolName,
										"arguments": validArgs,
									},
								},
							},
						},
					})
				} else {
					send(map[string]any{"type": "response.created", "response": map[string]any{"id": "resp-nest-2"}})
					send(map[string]any{"type": "response.text.done", "response_id": "resp-nest-2", "text": "done"})
					send(map[string]any{"type": "response.done", "response": map[string]any{"id": "resp-nest-2", "status": "completed"}})
				}
			}
		}
	}))
	defer srv.Close()

	p, err := NewProvider(Options{Secrets: secrets, OverlayAckTimeout: 120 * time.Millisecond})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	p.testDialURL = wsURLForHTTPServer(srv)
	p.testHTTPClient = srv.Client()
	defer func() { _ = p.Close() }()

	if err := p.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	_, _ = waitEvent(t, p.Events(), time.Second)

	obs := makePhysicalObs(t, pol.SessionID(), "obs-nest", 1)
	if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: pol.SessionID(), Epoch: 1, TurnID: "turn-nest", Text: "show box", Observation: &obs,
	}); err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}

	gotCalls := map[string]bool{}
	done := false
	deadline := time.After(3 * time.Second)
	for !done {
		select {
		case ev := <-p.Events():
			switch ev.Kind {
			case realtime.EventAnnotationBatch:
				gotCalls[ev.ToolCallID] = true
				if ev.ApplyResultCh != nil {
					ev.ApplyResultCh <- realtime.AnnotationApplyResult{Applied: true, Count: len(ev.Annotations)}
				}
			case realtime.EventTurnComplete:
				done = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for nested function turn complete")
		}
	}
	if !gotCalls["call-nested-1"] || !gotCalls["call-nested-2"] {
		t.Fatalf("expected both nested calls dispatched, got %+v", gotCalls)
	}
}

func TestV075RealOverlayCommitAckAppliedRejectedAndTimeout(t *testing.T) {
	cases := []struct {
		name       string
		sendAck    bool
		ack        realtime.AnnotationApplyResult
		wantOK     bool
		wantStatus string
		wantCount  int
		wantError  string
	}{
		{
			name:       "applied_to_overlay",
			sendAck:    true,
			ack:        realtime.AnnotationApplyResult{Applied: true, Count: 2},
			wantOK:     true,
			wantStatus: "applied_to_overlay",
			wantCount:  2,
		},
		{
			name:       "rejected_stale_geometry",
			sendAck:    true,
			ack:        realtime.AnnotationApplyResult{Applied: false, ReasonCode: "stale_geometry"},
			wantOK:     false,
			wantStatus: "rejected",
			wantError:  "stale_geometry",
		},
		{
			name:       "timeout",
			sendAck:    false,
			wantOK:     false,
			wantStatus: "timeout",
			wantError:  "overlay_ack_timeout",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pol, secrets := buildQwenPolicy(t, config.QwenRegionCN, "ws-v075-ack", false)
			var mu sync.Mutex
			var gotOut map[string]any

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
				send(map[string]any{"type": "session.created", "session": map[string]any{"id": "s-ack"}})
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
						send(map[string]any{"type": "session.updated", "session": map[string]any{"id": "s-ack", "turn_detection": nil}})
					case "input_audio_buffer.commit":
						send(map[string]any{"type": "input_audio_buffer.committed", "item_id": "i-ack"})
					case "conversation.item.create":
						if item, ok := ev["item"].(map[string]any); ok && item["type"] == "function_call_output" {
							var parsed map[string]any
							_ = json.Unmarshal([]byte(item["output"].(string)), &parsed)
							mu.Lock()
							gotOut = parsed
							mu.Unlock()
						}
					case "response.create":
						rc++
						if rc == 1 {
							send(map[string]any{"type": "response.created", "response": map[string]any{"id": "resp-ack-1"}})
							send(map[string]any{
								"type":        "response.function_call_arguments.done",
								"response_id": "resp-ack-1",
								"call_id":     "call-ack-1",
								"name":        AnnotateScreenToolName,
								"arguments":   `{"observation_id":"obs-ack","space":"frame_px","annotations":[{"op":"circle","points":[{"x":100,"y":100}],"radius":20}]}`,
							})
							send(map[string]any{"type": "response.done", "response": map[string]any{"id": "resp-ack-1", "status": "completed"}})
						} else {
							send(map[string]any{"type": "response.created", "response": map[string]any{"id": "resp-ack-2"}})
							send(map[string]any{"type": "response.text.done", "response_id": "resp-ack-2", "text": "ok"})
							send(map[string]any{"type": "response.done", "response": map[string]any{"id": "resp-ack-2", "status": "completed"}})
						}
					}
				}
			}))
			defer srv.Close()

			p, err := NewProvider(Options{Secrets: secrets, OverlayAckTimeout: 80 * time.Millisecond})
			if err != nil {
				t.Fatalf("NewProvider: %v", err)
			}
			p.testDialURL = wsURLForHTTPServer(srv)
			p.testHTTPClient = srv.Client()
			defer func() { _ = p.Close() }()

			if err := p.Connect(context.Background(), pol); err != nil {
				t.Fatalf("Connect: %v", err)
			}
			_, _ = waitEvent(t, p.Events(), time.Second)

			obs := makePhysicalObs(t, pol.SessionID(), "obs-ack", 1)
			if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
				SessionID: pol.SessionID(), Epoch: 1, TurnID: "turn-ack", Text: "circle", Observation: &obs,
			}); err != nil {
				t.Fatalf("SubmitTurn: %v", err)
			}

			done := false
			deadline := time.After(2 * time.Second)
			for !done {
				select {
				case ev := <-p.Events():
					if ev.Kind == realtime.EventAnnotationBatch {
						if ev.ApplyResultCh == nil {
							t.Fatal("expected non-nil ApplyResultCh on EventAnnotationBatch")
						}
						if tc.sendAck {
							ev.ApplyResultCh <- tc.ack
						}
					}
					if ev.Kind == realtime.EventTurnComplete {
						done = true
					}
				case <-deadline:
					t.Fatal("timed out waiting for turn complete")
				}
			}

			mu.Lock()
			out := gotOut
			mu.Unlock()
			if out == nil {
				t.Fatal("expected function_call_output sent to server")
			}
			if out["ok"] != tc.wantOK {
				t.Fatalf("ok=%v want %v (%+v)", out["ok"], tc.wantOK, out)
			}
			if out["status"] != tc.wantStatus {
				t.Fatalf("status=%v want %q (%+v)", out["status"], tc.wantStatus, out)
			}
			if tc.wantCount > 0 && int(out["count"].(float64)) != tc.wantCount {
				t.Fatalf("count=%v want %d (%+v)", out["count"], tc.wantCount, out)
			}
			if tc.wantError != "" && out["error"] != tc.wantError {
				t.Fatalf("error=%v want %q (%+v)", out["error"], tc.wantError, out)
			}
		})
	}
}

func TestV075HardenedTolerantParseAnnotateScreen(t *testing.T) {
	tctx := turnAnnotationContext{
		SessionID:       "sess-1",
		Epoch:           1,
		TurnID:          "turn-1",
		ObservationID:   "obs-active",
		DisplayRevision: 2,
		TargetRevision:  3,
		DefaultTileID:   "disp-main",
	}

	// 1. Omitted or empty observation_id binds cleanly to active turn observation; rect xywh + label alias + benign wrappers succeed.
	// With omitted space and omitted tile_id, space MUST default to frame_px (never silently guess tile_norm_1000).
	env, cmds, err := parseAnnotateScreenToolCall(
		AnnotateScreenToolName,
		`{"reason":"guide user","confidence":0.92,"id":"wrap-1","call_id":"call-w1","type":"function","note":"ok","annotations":[{"op":"rect","x":100,"y":120,"width":200,"height":80,"note":"top right"},{"op":"label","points":[{"x":150,"y":100}],"label":"Save"}]}`,
		tctx,
	)
	if err != nil {
		t.Fatalf("expected omitted obs_id + xywh + label + benign wrappers to succeed, got %v", err)
	}
	if env.ObservationID != "obs-active" || env.Space != dsl.SpaceFramePx || env.TileID != "" {
		t.Fatalf("unexpected defaulted envelope: %+v", env)
	}
	if len(cmds) != 2 || cmds[0].Op != dsl.AnnotRect || cmds[1].Op != dsl.AnnotLabel || cmds[1].Text != "Save" {
		t.Fatalf("unexpected normalized commands: %+v", cmds)
	}
	if cmds[0].Points[0] != (domain.Point{X: 100, Y: 120}) || cmds[0].Points[1] != (domain.Point{X: 300, Y: 200}) {
		t.Fatalf("unexpected xywh normalized points: %+v", cmds[0].Points)
	}

	// 1b. Regression (Pi P1-2): (500, 400) on a 1920x1080 frame with omitted space and omitted tile_id MUST resolve to frame_px.
	envPx, cmdsPx, err := parseAnnotateScreenToolCall(
		AnnotateScreenToolName,
		`{"annotations":[{"op":"circle","points":[{"x":500,"y":400}],"radius":24}]}`,
		tctx,
	)
	if err != nil {
		t.Fatalf("expected (500,400) with omitted space/tile_id to succeed, got %v", err)
	}
	if envPx.Space != dsl.SpaceFramePx {
		t.Fatalf("expected SpaceFramePx for (500,400) with omitted space and tile_id, got %q", envPx.Space)
	}
	if cmdsPx[0].Points[0] != (domain.Point{X: 500, Y: 400}) {
		t.Fatalf("unexpected circle point: %+v", cmdsPx[0].Points)
	}

	// 1c. Explicit tile_id with omitted space defaults to tile_norm_1000.
	envTile, _, err := parseAnnotateScreenToolCall(
		AnnotateScreenToolName,
		`{"tile_id":"disp-main","annotations":[{"op":"circle","points":[{"x":500,"y":400}],"radius":24}]}`,
		tctx,
	)
	if err != nil || envTile.Space != dsl.SpaceTileNorm || envTile.TileID != "disp-main" {
		t.Fatalf("expected SpaceTileNorm when tile_id explicitly provided, got env=%+v err=%v", envTile, err)
	}

	// 2. bbox shorthand + omitted space >1000 defaults to frame_px and rescales when FrameScaleX/Y > 0.
	scaledCtx := tctx
	scaledCtx.FrameScaleX = 2.0
	scaledCtx.FrameScaleY = 1.5
	envBBox, bboxCmds, err := parseAnnotateScreenToolCall(
		AnnotateScreenToolName,
		`{"annotations":[{"op":"rect","bbox":[200,100,1200,400],"color":"red"}]}`,
		scaledCtx,
	)
	if err != nil {
		t.Fatalf("expected bbox shorthand >1000 to default to frame_px, got %v", err)
	}
	if envBBox.Space != dsl.SpaceFramePx {
		t.Fatalf("expected frame_px default for coord > 1000, got %q", envBBox.Space)
	}
	if bboxCmds[0].Points[0] != (domain.Point{X: 400, Y: 150}) || bboxCmds[0].Points[1] != (domain.Point{X: 2400, Y: 600}) {
		t.Fatalf("unexpected scaled bbox points: %+v", bboxCmds[0].Points)
	}

	// 3. Multi-tile (no DefaultTileID) with omitted space defaults to frame_px.
	noTileCtx := tctx
	noTileCtx.DefaultTileID = ""
	envNT, _, err := parseAnnotateScreenToolCall(
		AnnotateScreenToolName,
		`{"annotations":[{"op":"rect","bbox":[10,20,110,120]}]}`,
		noTileCtx,
	)
	if err != nil || envNT.Space != dsl.SpaceFramePx {
		t.Fatalf("expected frame_px default when DefaultTileID empty, got space=%q err=%v", envNT.Space, err)
	}

	// 4. Rejections: wrong observation_id, conflicts, nulls, negative/zero size, inverted bbox, non-rect shorthand, dup keys, unknown oversized key.
	rejectCases := []struct {
		name string
		raw  string
	}{
		{"wrong_observation_id", `{"observation_id":"obs-other","annotations":[{"op":"clear"}]}`},
		{"mix_points_and_xywh", `{"annotations":[{"op":"rect","points":[{"x":1,"y":2},{"x":3,"y":4}],"x":1,"y":2,"width":5,"height":6}]}`},
		{"mix_points_and_bbox", `{"annotations":[{"op":"rect","points":[{"x":1,"y":2},{"x":3,"y":4}],"bbox":[1,2,3,4]}]}`},
		{"mix_xywh_and_bbox", `{"annotations":[{"op":"rect","x":1,"y":2,"width":5,"height":6,"bbox":[1,2,3,4]}]}`},
		{"partial_xywh", `{"annotations":[{"op":"rect","x":1,"y":2,"width":5}]}`},
		{"null_x", `{"annotations":[{"op":"rect","x":null,"y":2,"width":5,"height":6}]}`},
		{"null_bbox", `{"annotations":[{"op":"rect","bbox":null}]}`},
		{"null_bbox_elem", `{"annotations":[{"op":"rect","bbox":[1,null,3,4]}]}`},
		{"negative_width", `{"annotations":[{"op":"rect","x":10,"y":10,"width":-5,"height":20}]}`},
		{"zero_height", `{"annotations":[{"op":"rect","x":10,"y":10,"width":20,"height":0}]}`},
		{"inverted_bbox", `{"annotations":[{"op":"rect","bbox":[50,10,40,30]}]}`},
		{"equal_bbox_y", `{"annotations":[{"op":"rect","bbox":[10,30,50,30]}]}`},
		{"shorthand_on_circle", `{"annotations":[{"op":"circle","x":10,"y":10,"width":20,"height":20}]}`},
		{"conflicting_text_label", `{"annotations":[{"op":"label","points":[{"x":10,"y":10}],"text":"A","label":"B"}]}`},
		{"duplicate_key", `{"observation_id":"obs-active","observation_id":"obs-active","annotations":[{"op":"clear"}]}`},
		{"unknown_oversized_field", `{"` + strings.Repeat("k", 256) + `":1,"annotations":[{"op":"clear"}]}`},
	}
	for _, tc := range rejectCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := parseAnnotateScreenToolCall(AnnotateScreenToolName, tc.raw, tctx); !errors.Is(err, ErrInvalidToolArguments) {
				t.Fatalf("%s: expected ErrInvalidToolArguments, got %v", tc.name, err)
			}
		})
	}
}

func TestV075AntiHallucinationAndModeAwarePromptsAllAdapters(t *testing.T) {
	checkPrompt := func(name, text string) {
		t.Helper()
		lower := strings.ToLower(text)
		for _, must := range []string{
			"annotate_screen",
			"ok: true",
			"red box",
			"read-only tutor mode",
			"controlled execution mode",
			"•••",
			"bottom-left mode pill",
		} {
			if !strings.Contains(lower, must) {
				t.Fatalf("%s prompt missing required clause %q", name, must)
			}
		}
	}

	checkPrompt("qwen", defaultTutorInstructions)
	checkPrompt("gemini", gemini.DefaultSystemInstructions)

	for name, path := range map[string]string{
		"openai": "../openai/provider.go",
		"doubao": "../doubao/protocol.go",
	} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s failed: %v", path, err)
		}
		checkPrompt(name, string(data))
	}
}

func TestV075AckDrainSecondCallNotFalselyTimedOut(t *testing.T) {
	pol, secrets := buildQwenPolicy(t, config.QwenRegionCN, "ws-v075-ack2", false)
	var mu sync.Mutex
	gotOuts := make(map[string]map[string]any)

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
		send(map[string]any{"type": "session.created", "session": map[string]any{"id": "s-ack2"}})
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
				send(map[string]any{"type": "session.updated", "session": map[string]any{"id": "s-ack2", "turn_detection": nil}})
			case "input_audio_buffer.commit":
				send(map[string]any{"type": "input_audio_buffer.committed", "item_id": "i-ack2"})
			case "conversation.item.create":
				if item, ok := ev["item"].(map[string]any); ok && item["type"] == "function_call_output" {
					callID, _ := item["call_id"].(string)
					var parsed map[string]any
					_ = json.Unmarshal([]byte(item["output"].(string)), &parsed)
					mu.Lock()
					gotOuts[callID] = parsed
					mu.Unlock()
				}
			case "response.create":
				rc++
				if rc == 1 {
					send(map[string]any{"type": "response.created", "response": map[string]any{"id": "resp-ack2-1"}})
					send(map[string]any{
						"type":        "response.function_call_arguments.done",
						"response_id": "resp-ack2-1",
						"call_id":     "call-1-timeout",
						"name":        AnnotateScreenToolName,
						"arguments":   `{"observation_id":"obs-ack2","space":"frame_px","annotations":[{"op":"circle","points":[{"x":100,"y":100}],"radius":20}]}`,
					})
					send(map[string]any{
						"type":        "response.function_call_arguments.done",
						"response_id": "resp-ack2-1",
						"call_id":     "call-2-ready",
						"name":        AnnotateScreenToolName,
						"arguments":   `{"observation_id":"obs-ack2","space":"frame_px","annotations":[{"op":"circle","points":[{"x":200,"y":200}],"radius":20}]}`,
					})
					send(map[string]any{"type": "response.done", "response": map[string]any{"id": "resp-ack2-1", "status": "completed"}})
				} else {
					send(map[string]any{"type": "response.created", "response": map[string]any{"id": "resp-ack2-2"}})
					send(map[string]any{"type": "response.text.done", "response_id": "resp-ack2-2", "text": "ok"})
					send(map[string]any{"type": "response.done", "response": map[string]any{"id": "resp-ack2-2", "status": "completed"}})
				}
			}
		}
	}))
	defer srv.Close()

	p, err := NewProvider(Options{Secrets: secrets, OverlayAckTimeout: 80 * time.Millisecond})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	p.testDialURL = wsURLForHTTPServer(srv)
	p.testHTTPClient = srv.Client()
	defer func() { _ = p.Close() }()

	if err := p.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	_, _ = waitEvent(t, p.Events(), time.Second)

	obs := makePhysicalObs(t, pol.SessionID(), "obs-ack2", 1)
	if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: pol.SessionID(), Epoch: 1, TurnID: "turn-ack2", Text: "circles", Observation: &obs,
	}); err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}

	done := false
	deadline := time.After(2 * time.Second)
	for !done {
		select {
		case ev := <-p.Events():
			if ev.Kind == realtime.EventAnnotationBatch && ev.ToolCallID == "call-2-ready" {
				// Deliver ack immediately for call #2 while letting call #1 time out.
				ev.ApplyResultCh <- realtime.AnnotationApplyResult{Applied: true, Count: 1}
			}
			if ev.Kind == realtime.EventTurnComplete {
				done = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for turn complete")
		}
	}

	mu.Lock()
	out1 := gotOuts["call-1-timeout"]
	out2 := gotOuts["call-2-ready"]
	mu.Unlock()
	if out1 == nil || out1["ok"] != false || out1["status"] != "timeout" {
		t.Fatalf("expected call-1-timeout to time out, got %+v", out1)
	}
	if out2 == nil || out2["ok"] != true || out2["status"] != "applied_to_overlay" {
		t.Fatalf("expected call-2-ready to return applied_to_overlay even after call #1 timed out, got %+v", out2)
	}
}
