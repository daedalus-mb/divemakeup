package grounding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
)

func encodeTestJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 255) / max(w, 1)),
				G: uint8((y * 255) / max(h, 1)),
				B: 120,
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestV053CropAndZoomJPEGAndPrivacyGuard(t *testing.T) {
	frame := encodeTestJPEG(t, 800, 600)

	// 1. Standard 2x zoom crop + exact MapCropToFull round-trip.
	roi := domain.Rect{X: 100, Y: 50, Width: 200, Height: 150}
	zoomed, zt, err := CropAndZoomJPEG(frame, roi, nil, 2.0)
	if err != nil {
		t.Fatalf("CropAndZoomJPEG: %v", err)
	}
	if zt.OutputWidth != 400 || zt.OutputHeight != 300 {
		t.Fatalf("unexpected zoomed output size %dx%d, want 400x300", zt.OutputWidth, zt.OutputHeight)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(zoomed))
	if err != nil || cfg.Width != 400 || cfg.Height != 300 {
		t.Fatalf("decoded zoomed JPEG = %dx%d err=%v, want 400x300", cfg.Width, cfg.Height, err)
	}
	fullPt, err := zt.MapCropToFull(domain.Point{X: 200, Y: 150}) // exact center of 400x300 crop
	if err != nil {
		t.Fatalf("MapCropToFull: %v", err)
	}
	if math.Abs(fullPt.X-200) > 0.5 || math.Abs(fullPt.Y-125) > 0.5 {
		t.Fatalf("MapCropToFull center = %+v, want (200, 125)", fullPt)
	}

	// 2. Output dimension strictly capped at MaxZoomOutputDimension (1280px) preserving aspect ratio.
	bigFrame := encodeTestJPEG(t, 1600, 1000)
	_, ztCap, err := CropAndZoomJPEG(bigFrame, domain.Rect{X: 0, Y: 0, Width: 1000, Height: 500}, nil, 2.0)
	if err != nil {
		t.Fatalf("CropAndZoomJPEG capped: %v", err)
	}
	if ztCap.OutputWidth != 1280 || ztCap.OutputHeight != 640 {
		t.Fatalf("capped zoomed size = %dx%d, want 1280x640", ztCap.OutputWidth, ztCap.OutputHeight)
	}

	// 3. Fail-closed privacy guard: ROI intersecting SensitiveRects MUST return ErrInspectSensitiveROI.
	sensitive := []domain.Rect{{X: 250, Y: 120, Width: 100, Height: 40}}
	if _, _, err := CropAndZoomJPEG(frame, roi, sensitive, 2.0); !errors.Is(err, ErrInspectSensitiveROI) {
		t.Fatalf("expected ErrInspectSensitiveROI when ROI overlaps sensitive rect, got %v", err)
	}

	// 4. ResolveZoomed maps VLM crop coordinate (500, 500 in 0..1000 norm) cleanly back to full frame (200, 125).
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"found\":true,\"x\":500,\"y\":500,\"confidence\":0.94}"}}]}`))
	}))
	defer srv.Close()

	vlm, err := NewOpenAICompatVLMResolver(OpenAICompatVLMOptions{
		Endpoint: srv.URL + "/v1",
		Model:    "qwen3-vl:4b",
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatVLMResolver: %v", err)
	}
	pt, conf, err := vlm.ResolveZoomed(context.Background(), "Save button", frame, roi, nil, 2.0)
	if err != nil {
		t.Fatalf("ResolveZoomed: %v", err)
	}
	if math.Abs(pt.X-200) > 1.0 || math.Abs(pt.Y-125) > 1.0 || conf < 0.9 {
		t.Fatalf("ResolveZoomed = (%+v, %.2f), want (~200, ~125, >=0.9)", pt, conf)
	}

	// 5. Synthetic oversized JPEG SOF0 header (9000x9000) MUST fail closed BEFORE pixel decode (Codex B P1-3).
	// Patch the SOF0 height/width fields inside a real 1x1 JPEG so DecodeConfig reports 9000x9000 with ~0 memory!
	hugeHeaderJPEG := append([]byte(nil), encodeTestJPEG(t, 1, 1)...)
	sofIdx := bytes.Index(hugeHeaderJPEG, []byte{0xFF, 0xC0})
	if sofIdx < 0 || sofIdx+9 >= len(hugeHeaderJPEG) {
		t.Fatal("failed to locate SOF0 marker in test JPEG")
	}
	hugeHeaderJPEG[sofIdx+5] = 0x23 // height = 9000 (0x2328)
	hugeHeaderJPEG[sofIdx+6] = 0x28
	hugeHeaderJPEG[sofIdx+7] = 0x23 // width = 9000 (0x2328)
	hugeHeaderJPEG[sofIdx+8] = 0x28
	if _, _, err := CropAndZoomJPEG(hugeHeaderJPEG, roi, nil, 2.0); err == nil || !strings.Contains(err.Error(), "exceed") {
		t.Fatalf("expected oversized source dimension error before pixel decode, got %v", err)
	}
}

func TestV053OpenAIResponsesGroundingProtocolSupportAndFailClosed(t *testing.T) {
	frame := encodeTestJPEG(t, 400, 300)

	// 1. Unsupported protocol (Anthropic) or mismatched endpoint suffix MUST fail closed (Codex A P2-4, Pi A P1-2).
	if _, err := NewOpenAICompatVLMResolver(OpenAICompatVLMOptions{
		Endpoint: "http://127.0.0.1:11434/v1",
		Protocol: config.CustomProtocolAnthropic,
		Model:    "claude-sonnet-4-6",
	}); err == nil {
		t.Fatal("expected unsupported Anthropic protocol to fail closed in OpenAICompatVLMResolver")
	}
	if _, err := NewOpenAICompatVLMResolver(OpenAICompatVLMOptions{
		Endpoint: "http://127.0.0.1:11434/v1/chat/completions",
		Protocol: config.CustomProtocolOpenAIResponses,
		Model:    "gpt-6.2-sol",
	}); err == nil {
		t.Fatal("expected mismatched /chat/completions suffix with openai_responses protocol to fail closed")
	}

	// 2. Valid openai_responses protocol posts to /v1/responses with store:false & type:message and parses output_text.
	var gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"{\"found\":true,\"x\":500,\"y\":500,\"confidence\":0.92}"}]}]}`))
	}))
	defer srv.Close()

	vlm, err := NewOpenAICompatVLMResolver(OpenAICompatVLMOptions{
		Endpoint: srv.URL + "/v1",
		Protocol: config.CustomProtocolOpenAIResponses,
		Model:    "gpt-6.2-sol",
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatVLMResolver(responses): %v", err)
	}
	pt, conf, err := vlm.Resolve(context.Background(), "Submit button", frame)
	if err != nil {
		t.Fatalf("Resolve(responses): %v", err)
	}
	if gotPath != "/v1/responses" {
		t.Fatalf("expected request to /v1/responses, got %q", gotPath)
	}
	if store, ok := gotBody["store"].(bool); !ok || store {
		t.Fatalf("expected store:false in /v1/responses grounding payload, got %+v", gotBody["store"])
	}
	if math.Abs(pt.X-200) > 1.0 || math.Abs(pt.Y-150) > 1.0 || conf < 0.9 {
		t.Fatalf("Resolve(responses) = (%+v, %.2f), want (~200, ~150, >=0.9)", pt, conf)
	}
}
