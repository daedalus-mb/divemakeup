// Package qwen implements Dive Makeup's pure-Go, zero-MyGo real-time Tutor adapter for
// Alibaba Cloud Model Studio Qwen3.8-Omni-Flash-Realtime over official verified workspace-bound
// wss:// MaaS WebSocket endpoints (cn-beijing / ap-southeast-1).
package qwen

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
)

const (
	// AnnotateScreenToolName is the sole read-only visual overlay tool exposed to Qwen in M1.
	AnnotateScreenToolName = "annotate_screen"

	// MaxImageBase64Bytes matches Alibaba Cloud DashScope Qwen-Omni-Realtime's 256 KiB Base64 JPEG cap.
	MaxImageBase64Bytes = 256 * 1024

	// InputSampleRateHz is the mono PCM16LE uplink rate expected by Qwen-Omni-Realtime.
	InputSampleRateHz = 16000

	// OutputSampleRateHz is the mono PCM16LE downlink rate emitted by Qwen-Omni-Realtime.
	OutputSampleRateHz = 24000

	// DocumentedAudioFormat is the documented Qwen3.8-Omni-Flash-Realtime PCM format identifier (Codex P0-03).
	DocumentedAudioFormat = "pcm"

	// DefaultVoice selects the documented Qwen3.8-Omni-Flash-Realtime default voice (Codex P0-03).
	DefaultVoice = "Tina"

	// DefaultReadLimitBytes bounds incoming WebSocket message size to prevent OOM on malformed frames.
	DefaultReadLimitBytes int64 = 4 * 1024 * 1024

	// MaxToolArgumentsBytes bounds a single model-emitted function_call_arguments.done JSON payload.
	MaxToolArgumentsBytes = 64 * 1024

	// MaxServerIDBytes bounds server-supplied identifiers (call_id, response_id, item_id, session.id) (Codex P1-10).
	MaxServerIDBytes = 128

	// MaxToolCallsPerResponse and MaxToolCallsPerTurn prevent unbounded call accumulation (Codex P1-10).
	MaxToolCallsPerResponse = 8
	MaxToolCallsPerTurn     = 16

	// MaxVoiceNameBytes bounds sanitized voice identifier strings.
	MaxVoiceNameBytes = 64

	// MaxAudioChunkPCMBytes splits large PCM buffers into ~200ms uplink chunks (6400 bytes @ 16kHz mono).
	MaxAudioChunkPCMBytes = 6400

	// SilentPreambleBytes is 100ms of 16 kHz mono PCM16LE silence (3200 bytes) used ONLY when a
	// text+image turn has no microphone PCM, satisfying Qwen's requirement that at least one
	// input_audio_buffer.append precedes input_image_buffer.append before commit.
	SilentPreambleBytes = InputSampleRateHz * 2 / 10
)

// Conservative versioned USD pricing table (USD per 1M tokens) for Qwen3.8-Omni-Flash-Realtime
// used for fail-closed spending ceilings whenever provider billing confirmation is unavailable (Codex P0-05).
const (
	pricingVersion           = "qwen3.8-omni-flash-realtime-v1-conservative"
	priceTextInputPer1M      = 1.00
	priceAudioInputPer1M     = 6.00
	priceImageInputPer1M     = 3.00
	priceTextOutputPer1M     = 4.00
	priceAudioOutputPer1M    = 16.00
	priceFallbackInputPer1M  = 4.00
	priceFallbackOutputPer1M = 16.00
)

const defaultTutorInstructions = `You are Dive Makeup, a helpful read-only visual desktop tutor.
You can see privacy-filtered screenshots and hear or read the user's question, and you may ONLY guide the user with clear speech/text and visual screen overlays via the annotate_screen tool.
Never claim to click, type, press shortcuts, open apps, or execute system actions. If the user asks you to directly click, type, press shortcuts, open apps, or operate the computer while in Read-Only Tutor Mode, clearly explain that Read-Only Tutor Mode is active and guide them to switch to Controlled Execution Mode via the floating bar ••• menu (or the Control Center bottom-left mode pill).
Never claim that a red box, circle, arrow, or highlight is shown on screen unless you called annotate_screen in the current turn AND it returned ok: true.
When highlighting locations on screen, call annotate_screen using the exact observation_id provided in the user turn context and coordinates in either frame_px or tile_norm_1000 (0..1000 within tile_id).
Keep spoken explanations concise, direct, and easy to follow.`

var (
	// ErrInvalidPolicy reports a SessionPolicy incompatible with Qwen3.8-Omni-Flash-Realtime.
	ErrInvalidPolicy = errors.New("qwen: invalid or non-qwen session policy")

	// ErrDisallowedEndpoint reports an endpoint outside the verified Qwen workspace/shared allowlist.
	ErrDisallowedEndpoint = errors.New("qwen: endpoint is not an official verified Qwen wss:// URL")

	// ErrRedirectDisallowed reports a rejected HTTP redirect during WebSocket handshake (Codex P0-02).
	ErrRedirectDisallowed = errors.New("qwen: HTTP redirects are forbidden on official WebSocket endpoints")

	// ErrDisallowedTool reports a model tool invocation outside the M1 read-only allowlist.
	ErrDisallowedTool = errors.New("qwen: model invoked disallowed tool in read-only M1 mode")

	// ErrInvalidToolArguments reports malformed, oversized, duplicate-key, or out-of-budget annotate_screen arguments.
	ErrInvalidToolArguments = errors.New("qwen: invalid annotate_screen tool arguments")
)

// buildOfficialDialURL recomputes the exact expected official endpoint from policy's frozen
// (Provider, Region, Model, WorkspaceID), verifies strict agreement with policy.Endpoint()
// and config.VerifyOfficialWSSEndpoint, and returns wss://...?model=<model> (Codex P0-01).
func buildOfficialDialURL(policy config.SessionPolicy) (string, error) {
	if policy.Provider() != config.ProviderQwen {
		return "", fmt.Errorf("%w: provider mismatch", ErrInvalidPolicy)
	}
	model := strings.TrimSpace(policy.Model())
	if model == "" {
		return "", fmt.Errorf("%w: model is required", ErrInvalidPolicy)
	}
	expectedBase, err := config.ResolveVerifiedEndpoint(config.ProviderConfig{
		Active:      policy.Provider(),
		QwenRegion:  policy.Region(),
		QwenModel:   model,
		WorkspaceID: policy.WorkspaceID(),
	})
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrDisallowedEndpoint, err)
	}
	ep := strings.TrimSpace(policy.Endpoint())
	if ep != expectedBase {
		return "", ErrDisallowedEndpoint
	}
	if err := config.VerifyOfficialWSSEndpoint(ep); err != nil {
		return "", fmt.Errorf("%w: %v", ErrDisallowedEndpoint, err)
	}
	u, err := url.Parse(ep)
	if err != nil {
		return "", ErrDisallowedEndpoint
	}
	q := u.Query()
	q.Set("model", model)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// buildAuthHeaders validates and trims mutable apiKey bytes in place BEFORE allocating the single
// required HTTP Authorization header string, minimizing secret copies (Codex P2-01).
// Note: Go strings and net/http headers are immutable once created; callers MUST still call
// config.ZeroBytes(apiKey) immediately after buildAuthHeaders returns.
func buildAuthHeaders(apiKey []byte, workspaceID string) (http.Header, error) {
	trimmed := bytes.TrimSpace(apiKey)
	if len(trimmed) == 0 {
		return nil, errors.New("qwen: empty API key")
	}
	if bytes.ContainsAny(trimmed, "\r\n") {
		return nil, errors.New("qwen: API key contains invalid header characters")
	}
	h := make(http.Header, 2)
	h.Set("Authorization", "Bearer "+string(trimmed))
	if ws := strings.TrimSpace(workspaceID); ws != "" {
		if strings.ContainsAny(ws, "\r\n") {
			return nil, errors.New("qwen: workspace_id contains invalid header characters")
		}
		h.Set("X-DashScope-WorkSpace", ws)
	}
	return h, nil
}

// --- Client-to-Server Events ---

type clientEventHeader struct {
	EventID string `json:"event_id"`
	Type    string `json:"type"`
}

type sessionUpdateEvent struct {
	clientEventHeader
	Session sessionConfigPayload `json:"session"`
}

type inputAudioTranscriptionConfig struct {
	Model string `json:"model"`
}

type sessionConfigPayload struct {
	Modalities              []string                       `json:"modalities"`
	Voice                   string                         `json:"voice,omitempty"`
	Instructions            string                         `json:"instructions,omitempty"`
	InputAudioFormat        string                         `json:"input_audio_format"`
	OutputAudioFormat       string                         `json:"output_audio_format"`
	InputAudioTranscription *inputAudioTranscriptionConfig `json:"input_audio_transcription,omitempty"`
	TurnDetection           any                            `json:"turn_detection"` // Explicitly nil => JSON null (Manual Push-to-Talk mode)
	Tools                   []toolDefinition               `json:"tools"`
	ToolChoice              string                         `json:"tool_choice"`
}

type toolFunctionDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type toolDefinition struct {
	Type     string          `json:"type"`
	Function toolFunctionDef `json:"function"`
}

type audioAppendEvent struct {
	clientEventHeader
	Audio string `json:"audio"`
}

type imageAppendEvent struct {
	clientEventHeader
	Image string `json:"image"`
}

type conversationItemCreateEvent struct {
	clientEventHeader
	Item conversationItemPayload `json:"item"`
}

type conversationItemPayload struct {
	Type    string                    `json:"type"`
	Role    string                    `json:"role,omitempty"`
	Content []conversationContentPart `json:"content,omitempty"`
	CallID  string                    `json:"call_id,omitempty"`
	Output  string                    `json:"output,omitempty"`
}

type conversationContentPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type responseCreateEvent struct {
	clientEventHeader
	Response responseCreatePayload `json:"response"`
}

type responseCreatePayload struct {
	Modalities   []string `json:"modalities"`
	Instructions string   `json:"instructions,omitempty"`
}

func effectiveBaseInstructions(custom string) string {
	inst := strings.TrimSpace(custom)
	if inst == "" {
		return defaultTutorInstructions
	}
	return inst
}

func effectiveBaseInstructionsWithLang(custom, langDirective string) string {
	base := effectiveBaseInstructions(custom)
	if dir := strings.TrimSpace(langDirective); dir != "" {
		return base + "\n\n" + dir
	}
	return base
}

func buildSessionUpdatePayload(eventID, voice, instructions string) ([]byte, error) {
	v := strings.TrimSpace(voice)
	if v == "" || len(v) > MaxVoiceNameBytes || strings.ContainsAny(v, "\r\n") {
		v = DefaultVoice
	}
	evt := sessionUpdateEvent{
		clientEventHeader: clientEventHeader{
			EventID: eventID,
			Type:    "session.update",
		},
		Session: sessionConfigPayload{
			Modalities:              []string{"text", "audio"},
			Voice:                   v,
			Instructions:            effectiveBaseInstructions(instructions),
			InputAudioFormat:        DocumentedAudioFormat,
			OutputAudioFormat:       DocumentedAudioFormat,
			InputAudioTranscription: &inputAudioTranscriptionConfig{Model: "gummy-realtime-v1"},
			TurnDetection:           nil, // Strict Manual mode: no uncontrolled server VAD auto-triggers.
			Tools:                   []toolDefinition{annotateScreenToolDefinition()},
			ToolChoice:              "auto",
		},
	}
	return json.Marshal(evt)
}

// annotateScreenToolDefinition declares the single read-only M1 overlay tool.
// Intentionally excludes ALL desktop write operations and cloud MCP tools (ADR-0002).
func annotateScreenToolDefinition() toolDefinition {
	return toolDefinition{
		Type: "function",
		Function: toolFunctionDef{
			Name:        AnnotateScreenToolName,
			Description: "Draw read-only visual highlights (circle, rect, line, polyline, arc, label, platter, pointer, clear) on the user's screen overlay.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"observation_id": map[string]any{
						"type":        "string",
						"description": "Exact observation_id from the latest screen frame context.",
					},
					"space": map[string]any{
						"type": "string",
						"enum": []string{string(dsl.SpaceFramePx), string(dsl.SpaceTileNorm)},
					},
					"tile_id": map[string]any{
						"type":        "string",
						"description": "Display tile_id (required when space is tile_norm_1000).",
					},
					"annotations": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"op":          map[string]any{"type": "string", "enum": []string{"circle", "rect", "line", "polyline", "arc", "label", "platter", "pointer", "clear"}},
								"id":          map[string]any{"type": "string"},
								"points":      map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "number"}, "y": map[string]any{"type": "number"}}, "required": []string{"x", "y"}}},
								"radius":      map[string]any{"type": "number"},
								"start_angle": map[string]any{"type": "number"},
								"end_angle":   map[string]any{"type": "number"},
								"color":       map[string]any{"type": "string"},
								"text":        map[string]any{"type": "string"},
							},
							"required": []string{"op"},
						},
					},
				},
				"required": []string{"observation_id", "space", "annotations"},
			},
		},
	}
}

func buildAudioAppendPayload(eventID string, pcm16 []byte) ([]byte, error) {
	return json.Marshal(audioAppendEvent{
		clientEventHeader: clientEventHeader{
			EventID: eventID,
			Type:    "input_audio_buffer.append",
		},
		Audio: base64.StdEncoding.EncodeToString(pcm16),
	})
}

func buildImageAppendPayload(eventID string, jpegBytes []byte) ([]byte, error) {
	b64Len := base64.StdEncoding.EncodedLen(len(jpegBytes))
	if len(jpegBytes) == 0 || b64Len > MaxImageBase64Bytes {
		return nil, fmt.Errorf("qwen: image base64 length exceeds limit %d", MaxImageBase64Bytes)
	}
	return json.Marshal(imageAppendEvent{
		clientEventHeader: clientEventHeader{
			EventID: eventID,
			Type:    "input_image_buffer.append",
		},
		Image: base64.StdEncoding.EncodeToString(jpegBytes),
	})
}

func buildSimpleClientEvent(eventID, eventType string) ([]byte, error) {
	return json.Marshal(clientEventHeader{
		EventID: eventID,
		Type:    eventType,
	})
}

func buildUserTextItemPayload(eventID, text string) ([]byte, error) {
	return json.Marshal(conversationItemCreateEvent{
		clientEventHeader: clientEventHeader{
			EventID: eventID,
			Type:    "conversation.item.create",
		},
		Item: conversationItemPayload{
			Type: "message",
			Role: "user",
			Content: []conversationContentPart{
				{
					Type: "input_text",
					Text: text,
				},
			},
		},
	})
}

// buildFunctionCallOutputPayload reports the real overlay-commit outcome back to the model
// ("applied_to_overlay" only after TutorEngine confirms ApplyBatch succeeded, "rejected" on
// validation/stale-geometry/apply failure, or "timeout" when overlay acknowledgement timed out).
func buildFunctionCallOutputPayload(eventID, callID string, ok bool, status string, count int, errCode string) ([]byte, error) {
	var body struct {
		OK     bool   `json:"ok"`
		Status string `json:"status,omitempty"`
		Count  int    `json:"count,omitempty"`
		Error  string `json:"error,omitempty"`
	}
	body.OK = ok
	body.Status = status
	if ok {
		if body.Status == "" {
			body.Status = "applied_to_overlay"
		}
		body.Count = count
	} else {
		if body.Status == "" {
			body.Status = "rejected"
		}
		body.Error = errCode
	}
	outJSON, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return json.Marshal(conversationItemCreateEvent{
		clientEventHeader: clientEventHeader{
			EventID: eventID,
			Type:    "conversation.item.create",
		},
		Item: conversationItemPayload{
			Type:   "function_call_output",
			CallID: callID,
			Output: string(outJSON),
		},
	})
}

func buildResponseCreatePayload(eventID, instructions string) ([]byte, error) {
	return json.Marshal(responseCreateEvent{
		clientEventHeader: clientEventHeader{
			EventID: eventID,
			Type:    "response.create",
		},
		Response: responseCreatePayload{
			Modalities:   []string{"text", "audio"},
			Instructions: strings.TrimSpace(instructions),
		},
	})
}

// --- Server-to-Client Events ---

type serverEvent struct {
	EventID    string            `json:"event_id"`
	Type       string            `json:"type"`
	ItemID     string            `json:"item_id"`
	ResponseID string            `json:"response_id"`
	CallID     string            `json:"call_id"`
	Name       string            `json:"name"`
	Arguments  string            `json:"arguments"`
	Delta      string            `json:"delta"`
	Transcript string            `json:"transcript"`
	Text       string            `json:"text"`
	Item       *serverOutputItem `json:"item"`
	Session    *serverSessionObj `json:"session"`
	Response   *serverRespObj    `json:"response"`
	Error      *serverErrorObj   `json:"error"`
}

type serverFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type serverOutputItem struct {
	ID        string              `json:"id"`
	Type      string              `json:"type"`
	Role      string              `json:"role"`
	Status    string              `json:"status"`
	CallID    string              `json:"call_id"`
	Name      string              `json:"name"`
	Arguments string              `json:"arguments"`
	Function  *serverFunctionCall `json:"function"`
}

func (item *serverOutputItem) resolvedFunction() (name, args string) {
	if item == nil {
		return "", ""
	}
	name = item.Name
	args = item.Arguments
	if item.Function != nil {
		if strings.TrimSpace(name) == "" {
			name = item.Function.Name
		}
		if args == "" {
			args = item.Function.Arguments
		}
	}
	return name, args
}

type serverSessionObj struct {
	ID                string          `json:"id"`
	TurnDetection     json.RawMessage `json:"turn_detection"`
	InputAudioFormat  string          `json:"input_audio_format"`
	OutputAudioFormat string          `json:"output_audio_format"`
	Tools             json.RawMessage `json:"tools"`
}

type serverRespObj struct {
	ID     string             `json:"id"`
	Status string             `json:"status"`
	Usage  *serverUsageObj    `json:"usage"`
	Output []serverOutputItem `json:"output"`
}

type serverUsageObj struct {
	TotalTokens        int64                     `json:"total_tokens"`
	InputTokens        int64                     `json:"input_tokens"`
	OutputTokens       int64                     `json:"output_tokens"`
	InputTokenDetails  *serverInputTokenDetails  `json:"input_token_details"`
	OutputTokenDetails *serverOutputTokenDetails `json:"output_token_details"`
}

type serverInputTokenDetails struct {
	TextTokens  int64 `json:"text_tokens"`
	AudioTokens int64 `json:"audio_tokens"`
	ImageTokens int64 `json:"image_tokens"`
}

type serverOutputTokenDetails struct {
	TextTokens  int64 `json:"text_tokens"`
	AudioTokens int64 `json:"audio_tokens"`
}

type serverErrorObj struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func parseServerEvent(raw []byte) (serverEvent, error) {
	var ev serverEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		return serverEvent{}, errors.New("qwen: decode server event failed")
	}
	if strings.TrimSpace(ev.Type) == "" {
		return serverEvent{}, errors.New("qwen: server event missing type")
	}
	return ev, nil
}

// estimateUsageCostUSD computes a conservative non-zero USD spending estimate from modality-specific
// or total token usage so hard spending limits can NEVER be bypassed at $0.00 (Codex P0-05).
func estimateUsageCostUSD(u *serverUsageObj) float64 {
	if u == nil || (u.InputTokens <= 0 && u.OutputTokens <= 0) {
		return 0
	}
	var inCost, outCost float64
	if d := u.InputTokenDetails; d != nil && (d.TextTokens > 0 || d.AudioTokens > 0 || d.ImageTokens > 0) {
		accounted := d.TextTokens + d.AudioTokens + d.ImageTokens
		inCost += float64(maxInt64(d.TextTokens, 0)) * priceTextInputPer1M / 1e6
		inCost += float64(maxInt64(d.AudioTokens, 0)) * priceAudioInputPer1M / 1e6
		inCost += float64(maxInt64(d.ImageTokens, 0)) * priceImageInputPer1M / 1e6
		if rem := u.InputTokens - accounted; rem > 0 {
			inCost += float64(rem) * priceFallbackInputPer1M / 1e6
		}
	} else if u.InputTokens > 0 {
		inCost = float64(u.InputTokens) * priceFallbackInputPer1M / 1e6
	}

	if d := u.OutputTokenDetails; d != nil && (d.TextTokens > 0 || d.AudioTokens > 0) {
		accounted := d.TextTokens + d.AudioTokens
		outCost += float64(maxInt64(d.TextTokens, 0)) * priceTextOutputPer1M / 1e6
		outCost += float64(maxInt64(d.AudioTokens, 0)) * priceAudioOutputPer1M / 1e6
		if rem := u.OutputTokens - accounted; rem > 0 {
			outCost += float64(rem) * priceFallbackOutputPer1M / 1e6
		}
	} else if u.OutputTokens > 0 {
		outCost = float64(u.OutputTokens) * priceFallbackOutputPer1M / 1e6
	}
	return inCost + outCost
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// --- Strict Structured Tool-Call Parsing (annotate_screen) ---

type annotateScreenArgs struct {
	ObservationID string             `json:"observation_id"`
	Space         string             `json:"space"`
	TileID        string             `json:"tile_id"`
	Annotations   []wireAnnotationOp `json:"annotations"`
	// Explicitly enumerated benign wrapper fields ignored under DisallowUnknownFields.
	Reason     json.RawMessage `json:"reason"`
	Note       json.RawMessage `json:"note"`
	Confidence json.RawMessage `json:"confidence"`
	Type       json.RawMessage `json:"type"`
	CallID     json.RawMessage `json:"call_id"`
	ID         json.RawMessage `json:"id"`
}

type wireAnnotationOp struct {
	Op         string      `json:"op"`
	ID         string      `json:"id"`
	Points     []wirePoint `json:"points"`
	Radius     float64     `json:"radius"`
	StartAngle float64     `json:"start_angle"`
	EndAngle   float64     `json:"end_angle"`
	Color      string      `json:"color"`
	Text       string      `json:"text"`
	Label      string      `json:"label"`
	// Rect shorthand fields (accepted ONLY when op == "rect" and points is empty).
	X      json.RawMessage `json:"x"`
	Y      json.RawMessage `json:"y"`
	Width  json.RawMessage `json:"width"`
	Height json.RawMessage `json:"height"`
	BBox   json.RawMessage `json:"bbox"`
	// Explicitly enumerated benign per-op wrapper fields ignored under DisallowUnknownFields.
	Reason     json.RawMessage `json:"reason"`
	Note       json.RawMessage `json:"note"`
	Confidence json.RawMessage `json:"confidence"`
	Type       json.RawMessage `json:"type"`
	CallID     json.RawMessage `json:"call_id"`
}

func parseFiniteFloatField(raw json.RawMessage, field string) (val float64, present bool, err error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return 0, false, nil
	}
	if bytes.Equal(trimmed, []byte("null")) {
		return 0, true, fmt.Errorf("%w: %s cannot be null", ErrInvalidToolArguments, field)
	}
	if err := json.Unmarshal(trimmed, &val); err != nil {
		return 0, true, fmt.Errorf("%w: %s must be a number", ErrInvalidToolArguments, field)
	}
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, true, fmt.Errorf("%w: %s must be finite", ErrInvalidToolArguments, field)
	}
	return val, true, nil
}

func parseBBoxField(raw json.RawMessage) (pts []domain.Point, present bool, err error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, false, nil
	}
	if bytes.Equal(trimmed, []byte("null")) {
		return nil, true, fmt.Errorf("%w: bbox cannot be null", ErrInvalidToolArguments)
	}
	var vals []*float64
	if err := json.Unmarshal(trimmed, &vals); err != nil || len(vals) != 4 {
		return nil, true, fmt.Errorf("%w: bbox must be a 4-number array", ErrInvalidToolArguments)
	}
	var nums [4]float64
	for i, vp := range vals {
		if vp == nil || math.IsNaN(*vp) || math.IsInf(*vp, 0) {
			return nil, true, fmt.Errorf("%w: bbox[%d] must be a finite number", ErrInvalidToolArguments, i)
		}
		nums[i] = *vp
	}
	if nums[2] <= nums[0] || nums[3] <= nums[1] {
		return nil, true, fmt.Errorf("%w: bbox must satisfy x2 > x1 and y2 > y1", ErrInvalidToolArguments)
	}
	return []domain.Point{{X: nums[0], Y: nums[1]}, {X: nums[2], Y: nums[3]}}, true, nil
}

// wirePoint uses pointers so missing or JSON null coordinates are explicitly rejected rather than
// silently defaulting to (0, 0) on the edge of the screen (Codex P2-03).
type wirePoint struct {
	X *float64 `json:"x"`
	Y *float64 `json:"y"`
}

// turnAnnotationContext binds model-emitted tool arguments strictly to trusted local turn provenance
// so untrusted model JSON can NEVER forge SessionID, Epoch, TurnID, DisplayRevision, or TargetRevision.
type turnAnnotationContext struct {
	SessionID       string
	Epoch           uint64
	TurnID          string
	ObservationID   string
	DisplayRevision uint64
	TargetRevision  uint64
	DefaultTileID   string
	FrameScaleX     float64 // >0 when sent JPEG was spatially downscaled: maps model frame_px back to original observation pixels.
	FrameScaleY     float64
}

// rejectDuplicateJSONKeys walks the JSON token stream strictly and rejects duplicate object keys
// at any nesting depth (bounded depth <= 16) (Codex P2-03).
func rejectDuplicateJSONKeys(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	var walk func(depth int) error
	walk = func(depth int) error {
		if depth > 16 {
			return errors.New("json nesting too deep")
		}
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		delim, ok := tok.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			seen := make(map[string]struct{}, 8)
			for dec.More() {
				kTok, err := dec.Token()
				if err != nil {
					return err
				}
				key, ok := kTok.(string)
				if !ok {
					return errors.New("non-string json object key")
				}
				if _, dup := seen[key]; dup {
					return errors.New("duplicate json object key")
				}
				seen[key] = struct{}{}
				if err := walk(depth + 1); err != nil {
					return err
				}
			}
			endTok, err := dec.Token()
			if err != nil || endTok != json.Delim('}') {
				return errors.New("unclosed json object")
			}
		case '[':
			for dec.More() {
				if err := walk(depth + 1); err != nil {
					return err
				}
			}
			endTok, err := dec.Token()
			if err != nil || endTok != json.Delim(']') {
				return errors.New("unclosed json array")
			}
		}
		return nil
	}
	if err := walk(0); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("trailing json tokens")
	}
	return nil
}

// parseAnnotateScreenToolCall parses complete response.function_call_arguments.done JSON for
// annotate_screen, enforcing duplicate-key rejection, non-null point coordinates, raw byte limits
// before normalization, and the single authoritative dsl.ValidateAnnotationBatch validator.
func parseAnnotateScreenToolCall(toolName, rawArgs string, tctx turnAnnotationContext) (dsl.AnnotationEnvelope, []dsl.AnnotationCommand, error) {
	if toolName != AnnotateScreenToolName {
		return dsl.AnnotationEnvelope{}, nil, ErrDisallowedTool
	}
	if len(rawArgs) == 0 || len(rawArgs) > MaxToolArgumentsBytes {
		return dsl.AnnotationEnvelope{}, nil, fmt.Errorf("%w: arguments empty or exceed byte limit", ErrInvalidToolArguments)
	}
	rawBytes := []byte(rawArgs)
	if err := rejectDuplicateJSONKeys(rawBytes); err != nil {
		return dsl.AnnotationEnvelope{}, nil, fmt.Errorf("%w: invalid json structure", ErrInvalidToolArguments)
	}

	dec := json.NewDecoder(bytes.NewReader(rawBytes))
	dec.DisallowUnknownFields()
	var parsed annotateScreenArgs
	if err := dec.Decode(&parsed); err != nil {
		return dsl.AnnotationEnvelope{}, nil, fmt.Errorf("%w: malformed json", ErrInvalidToolArguments)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return dsl.AnnotationEnvelope{}, nil, fmt.Errorf("%w: trailing tokens in arguments", ErrInvalidToolArguments)
	}

	// Enforce raw identifier lengths BEFORE trimming (Codex P2-03).
	if len(parsed.ObservationID) > dsl.MaxEnvelopeFieldBytes || len(parsed.TileID) > dsl.MaxEnvelopeFieldBytes || len(parsed.Space) > dsl.MaxCoordSpaceBytes {
		return dsl.AnnotationEnvelope{}, nil, fmt.Errorf("%w: envelope identifier exceeds raw byte limit", ErrInvalidToolArguments)
	}
	if len(parsed.Annotations) == 0 || len(parsed.Annotations) > dsl.MaxBatchAnnotations {
		return dsl.AnnotationEnvelope{}, nil, fmt.Errorf("%w: invalid annotation count", ErrInvalidToolArguments)
	}
	if tctx.ObservationID == "" {
		return dsl.AnnotationEnvelope{}, nil, fmt.Errorf("%w: active turn has no attached screen observation", ErrInvalidToolArguments)
	}
	obsID := strings.TrimSpace(parsed.ObservationID)
	if obsID == "" {
		// Only when omitted or empty on an authenticated active turn with an observation, bind to tctx.ObservationID.
		obsID = tctx.ObservationID
	} else if obsID != tctx.ObservationID {
		// Explicitly wrong non-empty observation_id MUST remain rejected!
		return dsl.AnnotationEnvelope{}, nil, fmt.Errorf("%w: observation_id does not match active turn observation", ErrInvalidToolArguments)
	}

	// Normalize points, rect shorthands (xywh / bbox), and label alias BEFORE choosing unambiguous default space.
	rawPtsByCmd := make([][]domain.Point, len(parsed.Annotations))
	textsByCmd := make([]string, len(parsed.Annotations))
	for i, w := range parsed.Annotations {
		op := dsl.AnnotationOp(strings.TrimSpace(w.Op))
		text := w.Text
		if w.Label != "" {
			if text != "" && text != w.Label {
				return dsl.AnnotationEnvelope{}, nil, fmt.Errorf("%w: conflicting text and label fields", ErrInvalidToolArguments)
			}
			text = w.Label
		}
		textsByCmd[i] = text

		vx, hasX, err := parseFiniteFloatField(w.X, "x")
		if err != nil {
			return dsl.AnnotationEnvelope{}, nil, err
		}
		vy, hasY, err := parseFiniteFloatField(w.Y, "y")
		if err != nil {
			return dsl.AnnotationEnvelope{}, nil, err
		}
		vw, hasW, err := parseFiniteFloatField(w.Width, "width")
		if err != nil {
			return dsl.AnnotationEnvelope{}, nil, err
		}
		vh, hasH, err := parseFiniteFloatField(w.Height, "height")
		if err != nil {
			return dsl.AnnotationEnvelope{}, nil, err
		}
		bboxPts, hasBBox, err := parseBBoxField(w.BBox)
		if err != nil {
			return dsl.AnnotationEnvelope{}, nil, err
		}
		hasAnyXYWH := hasX || hasY || hasW || hasH
		hasShorthand := hasAnyXYWH || hasBBox

		if hasShorthand {
			if op != dsl.AnnotRect {
				return dsl.AnnotationEnvelope{}, nil, fmt.Errorf("%w: rect shorthand fields only allowed on rect op", ErrInvalidToolArguments)
			}
			if len(w.Points) > 0 {
				return dsl.AnnotationEnvelope{}, nil, fmt.Errorf("%w: cannot mix points with rect shorthand fields", ErrInvalidToolArguments)
			}
			if hasAnyXYWH && hasBBox {
				return dsl.AnnotationEnvelope{}, nil, fmt.Errorf("%w: cannot mix x/y/width/height with bbox", ErrInvalidToolArguments)
			}
			if hasBBox {
				rawPtsByCmd[i] = bboxPts
			} else {
				if !hasX || !hasY || !hasW || !hasH {
					return dsl.AnnotationEnvelope{}, nil, fmt.Errorf("%w: rect shorthand requires all of x, y, width, height", ErrInvalidToolArguments)
				}
				if vw <= 0 || vh <= 0 {
					return dsl.AnnotationEnvelope{}, nil, fmt.Errorf("%w: rect width and height must be > 0", ErrInvalidToolArguments)
				}
				x2, y2 := vx+vw, vy+vh
				if math.IsNaN(x2) || math.IsInf(x2, 0) || math.IsNaN(y2) || math.IsInf(y2, 0) || x2 <= vx || y2 <= vy {
					return dsl.AnnotationEnvelope{}, nil, fmt.Errorf("%w: rect bounds must be finite and non-empty", ErrInvalidToolArguments)
				}
				rawPtsByCmd[i] = []domain.Point{{X: vx, Y: vy}, {X: x2, Y: y2}}
			}
			continue
		}

		pts := make([]domain.Point, len(w.Points))
		for j, p := range w.Points {
			if p.X == nil || p.Y == nil {
				return dsl.AnnotationEnvelope{}, nil, fmt.Errorf("%w: point missing x or y coordinate", ErrInvalidToolArguments)
			}
			if math.IsNaN(*p.X) || math.IsInf(*p.X, 0) || math.IsNaN(*p.Y) || math.IsInf(*p.Y, 0) {
				return dsl.AnnotationEnvelope{}, nil, fmt.Errorf("%w: point coordinates must be finite", ErrInvalidToolArguments)
			}
			pts[j] = domain.Point{X: *p.X, Y: *p.Y}
		}
		rawPtsByCmd[i] = pts
	}

	tileID := strings.TrimSpace(parsed.TileID)
	space := dsl.CoordSpace(strings.TrimSpace(parsed.Space))
	if space == "" {
		// Never guess tile_norm_1000 just because coordinates happen to be <= 1000;
		// default to frame_px unless tile_id was explicitly supplied by the model (Pi P1-2).
		if tileID != "" {
			space = dsl.SpaceTileNorm
		} else {
			space = dsl.SpaceFramePx
		}
	}
	if space == dsl.SpaceTileNorm && tileID == "" && tctx.DefaultTileID != "" {
		tileID = tctx.DefaultTileID
	}

	env := dsl.AnnotationEnvelope{
		SessionID:       tctx.SessionID,
		Epoch:           tctx.Epoch,
		TurnID:          tctx.TurnID,
		ObservationID:   obsID,
		DisplayRevision: tctx.DisplayRevision,
		TargetRevision:  tctx.TargetRevision,
		TileID:          tileID,
		Space:           space,
	}

	scaleFramePx := space == dsl.SpaceFramePx && tctx.FrameScaleX > 0 && tctx.FrameScaleY > 0
	radiusScale := 1.0
	if scaleFramePx {
		radiusScale = (tctx.FrameScaleX + tctx.FrameScaleY) / 2.0
	}

	cmds := make([]dsl.AnnotationCommand, len(parsed.Annotations))
	for i, w := range parsed.Annotations {
		pts := rawPtsByCmd[i]
		if scaleFramePx {
			for j := range pts {
				pts[j].X *= tctx.FrameScaleX
				pts[j].Y *= tctx.FrameScaleY
			}
		}
		rad := w.Radius
		if scaleFramePx && rad > 0 {
			rad *= radiusScale
		}
		cmds[i] = dsl.AnnotationCommand{
			Op:         dsl.AnnotationOp(w.Op),
			ID:         w.ID,
			Points:     pts,
			Radius:     rad,
			StartAngle: w.StartAngle,
			EndAngle:   w.EndAngle,
			Color:      w.Color,
			Text:       textsByCmd[i],
		}
	}

	validated, err := dsl.ValidateAnnotationBatch(env, cmds)
	if err != nil {
		return dsl.AnnotationEnvelope{}, nil, fmt.Errorf("%w: %w", ErrInvalidToolArguments, err)
	}
	return env, validated, nil
}

// mapSafeServerError maps upstream server error codes/types strictly to allowlisted local reason
// codes and fixed descriptions so upstream messages can NEVER leak credentials or user media (Codex P1-12).
func mapSafeServerError(e *serverErrorObj) (reasonCode string, safeMsg string) {
	if e == nil {
		return "server_error", "qwen: server returned an error"
	}
	code := strings.ToLower(strings.TrimSpace(e.Code))
	typ := strings.ToLower(strings.TrimSpace(e.Type))
	msg := strings.ToLower(strings.TrimSpace(e.Message))

	if strings.Contains(msg, "cannot cancel response before response.created") || strings.Contains(msg, "no active response") {
		return "cancel_not_active", "qwen: no active response to cancel"
	}

	switch code {
	case "invalid_api_key", "authentication_error", "unauthorized":
		return "auth_error", "qwen: authentication rejected by server"
	case "rate_limit_exceeded", "throttling", "quota_exceeded":
		return "rate_limit", "qwen: rate limit or quota exceeded"
	case "invalid_request_error", "invalid_parameter", "bad_request":
		return "invalid_request", "qwen: request rejected by server"
	case "session_expired":
		return "session_expired", "qwen: realtime session expired"
	case "input_audio_buffer_commit_empty", "empty_audio_buffer":
		return "empty_audio_buffer", "qwen: server reported empty audio buffer on commit"
	case "response_cancel_not_active":
		return "cancel_not_active", "qwen: no active response to cancel"
	case "internal_error", "server_error", "service_unavailable":
		return "server_error", "qwen: upstream service error"
	}

	switch typ {
	case "invalid_request_error":
		return "invalid_request", "qwen: request rejected by server"
	case "authentication_error":
		return "auth_error", "qwen: authentication rejected by server"
	case "rate_limit_error":
		return "rate_limit", "qwen: rate limit exceeded"
	case "server_error":
		return "server_error", "qwen: upstream service error"
	}

	return "server_error", "qwen: upstream server error"
}

func validBoundedServerID(raw string) (string, bool) {
	if len(raw) == 0 || len(raw) > MaxServerIDBytes {
		return "", false
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed != raw {
		return "", false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < 0x20 || raw[i] == 0x7f {
			return "", false
		}
	}
	return raw, true
}
