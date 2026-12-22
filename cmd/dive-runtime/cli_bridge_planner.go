package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"strings"

	"github.com/web-casa/divemakeup/internal/engine/classic"
	"github.com/web-casa/divemakeup/internal/ipc"
)

const (
	cliBridgeClassicSystemPrompt = `You are Dive Makeup's bounded desktop planning model running over an isolated read-only CLI bridge.
Given the user's goal, active window metadata, interactive AX controls, and recent step transcript, choose the next desktop action (or a short deterministic micro-batch of 1 to 4 actions), request a read-only 2x zoom inspection of a dense UI region, ask a brief clarification question when blocked by ambiguity, or finish the task.
Return ONLY valid JSON matching:
{"done":false,"summary":"short step summary","thought":"brief reasoning","clarify_question":"","inspect_roi":null,"action":{"kind":"open_url|open_app|move|click|double_click|right_click|drag|scroll|text|press|hotkey|release|focus_window","element_id":0,"x":0,"y":0,"end_x":0,"end_y":0,"delta_x":0,"delta_y":0,"text":"","app":"","keys":[],"mouse_button":"","target_window_id":"","summary":""}}
Or return a bounded single-turn sequence of 1..4 actions inside the current view via "actions":[ ... ] (preferred for deterministic chains like [click search input, text "query", press "return"] or [hotkey ["command","l"], text "https://google.com", press "return"]).
Required fields: kind="open_url" MUST put the full http:// or https:// URL in "text" (and optional target browser name ONLY for kind="open_url" in "app", e.g. "Safari", "Google Chrome", "Brave Browser", "Firefox", "Microsoft Edge"; omit "app" when no specific browser is requested); kind="open_app" MUST put the application name in "text"; kind="text" requires non-empty "text"; kind="press" or "hotkey" requires non-empty "keys"; kind="focus_window" requires "target_window_id".
Prefer {"kind":"open_url","text":"https://..."} to open any HTTP/HTTPS URL directly in 1 step instead of multiple Spotlight/hotkey steps.
When the user asks to open a website in a specific browser (including "open Safari and open Google" / "打开 Safari 然后打开 Google"), do it in 1 step with {"kind":"open_url","text":"https://www.google.com","app":"Safari"} instead of emitting open_app before open_url.
Prefer {"kind":"open_app","text":"App Name"} to launch or switch to an application directly in 1 step.
When "Interactive Controls" are listed, prefer setting 1-based "element_id" on pointer actions (click, double_click, right_click, move) to hit the exact control center.
To zoom into a small/dense area without performing any OS action, set "inspect_roi":{"x":0,"y":0,"width":200,"height":150} and omit "action"/"actions".
If user clarification is needed, set "clarify_question" and omit "action"/"actions". If the goal is complete, set "done":true and omit "action"/"actions". Never fabricate verification of an unconfirmed action.`
)

// cliBridgeClassicPlanner adapts ExecutePlannerCLIBridgeWithImage to classic.Planner so CLI bridge
// tasks execute through the full real Classic Engine loop (observer, resume checkpoint,
// structured proposal parsing, SafetyBroker, and cmd/dive-approval) with zero HTTP/TLS calls.
type cliBridgeClassicPlanner struct {
	agentID              string
	modelID              string
	allowTier2           bool
	sendImage            bool
	executeFunc          func(ctx context.Context, agentID, modelID, prompt string, allowTier2 bool) (string, error)
	executeWithImageFunc func(ctx context.Context, agentID, modelID, prompt string, imagePNG []byte, imageSHA256 string, privacyCertified, allowTier2 bool) (string, error)
}

var _ classic.Planner = (*cliBridgeClassicPlanner)(nil)

var cliBridgePNGMagic = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}

func cliBridgeMaySupportVision(agentID string) bool {
	switch strings.ToLower(strings.TrimSpace(agentID)) {
	case "", "claude", "pi":
		return false
	default:
		return true
	}
}

func selectCLIBridgeSourceImage(req classic.PlanRequest) []byte {
	if req.OmitScreenshot || req.Observation.SelfPolluted {
		return nil
	}
	if len(req.InspectJPEG) > 0 {
		return req.InspectJPEG
	}
	return req.Observation.EncodedJPEG
}

func downscaleImageNearest(src image.Image, dstW, dstH int) *image.RGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		sy := sb.Min.Y + (y*sh)/dstH
		for x := 0; x < dstW; x++ {
			sx := sb.Min.X + (x*sw)/dstW
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}

func prepareCLIBridgeImagePNG(raw []byte) (pngBytes []byte, sha256Hex string, note string) {
	if len(raw) == 0 {
		return nil, "", ""
	}
	if bytes.HasPrefix(raw, cliBridgePNGMagic) && len(raw) <= ipc.MaxCLIBridgeImageBytes {
		sum := sha256.Sum256(raw)
		return raw, hex.EncodeToString(sum[:]), ""
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8192 || cfg.Height > 8192 || int64(cfg.Width)*int64(cfg.Height) > 32*1024*1024 {
		return nil, "", "Screenshot omitted: image could not be safely decoded for CLI bridge PNG conversion."
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", "Screenshot omitted: image decode failed for CLI bridge PNG conversion."
	}
	enc := &png.Encoder{CompressionLevel: png.BestCompression}
	encode := func(im image.Image) ([]byte, error) {
		var buf bytes.Buffer
		if err := enc.Encode(&buf, im); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}
	out, err := encode(img)
	if err != nil {
		return nil, "", "Screenshot omitted: PNG encoding failed for CLI bridge attachment."
	}
	cur := img
	for attempt := 0; len(out) > ipc.MaxCLIBridgeImageBytes && attempt < 8; attempt++ {
		b := cur.Bounds()
		nw := (b.Dx() * 3) / 4
		nh := (b.Dy() * 3) / 4
		if nw < 64 || nh < 64 {
			break
		}
		cur = downscaleImageNearest(cur, nw, nh)
		nextOut, eErr := encode(cur)
		if eErr != nil {
			return nil, "", "Screenshot omitted: downscaled PNG encoding failed for CLI bridge attachment."
		}
		out = nextOut
	}
	if len(out) > ipc.MaxCLIBridgeImageBytes {
		return nil, "", "Screenshot omitted: converted PNG exceeded 512 KiB CLI bridge limit."
	}
	sum := sha256.Sum256(out)
	return out, hex.EncodeToString(sum[:]), ""
}

func newCLIBridgeClassicPlanner(agentID, modelID string, allowTier2 bool) *cliBridgeClassicPlanner {
	return &cliBridgeClassicPlanner{
		agentID:    strings.ToLower(strings.TrimSpace(agentID)),
		modelID:    strings.TrimSpace(modelID),
		allowTier2: allowTier2,
	}
}

func (p *cliBridgeClassicPlanner) Name() string {
	if p.modelID != "" {
		return "cli_bridge:" + p.agentID + ":" + p.modelID
	}
	return "cli_bridge:" + p.agentID
}

func (p *cliBridgeClassicPlanner) Plan(ctx context.Context, req classic.PlanRequest) (classic.PlanDecision, error) {
	var imagePNG []byte
	var imageSHA256 string
	var privacyCertified bool
	var imageNote string

	rawImg := selectCLIBridgeSourceImage(req)
	if len(rawImg) > 0 {
		if !cliBridgeMaySupportVision(p.agentID) {
			imageNote = fmt.Sprintf("Screenshot omitted: CLI bridge %q is text-only.", p.agentID)
		} else if p.sendImage {
			imagePNG, imageSHA256, imageNote = prepareCLIBridgeImagePNG(rawImg)
			if len(imagePNG) > 0 {
				// classic.Engine verifies screen exclusion and redaction before invoking Planner.Plan.
				privacyCertified = true
			}
		}
	}

	prompt := buildCLIBridgePlanPrompt(req)
	if imageNote != "" {
		prompt += imageNote + "\n"
	}

	var reply string
	var err error
	switch {
	case p.executeWithImageFunc != nil:
		reply, err = p.executeWithImageFunc(ctx, p.agentID, p.modelID, prompt, imagePNG, imageSHA256, privacyCertified, p.allowTier2)
	case p.executeFunc != nil:
		reply, err = p.executeFunc(ctx, p.agentID, p.modelID, prompt, p.allowTier2)
	default:
		reply, err = ExecutePlannerCLIBridgeWithImage(ctx, p.agentID, p.modelID, prompt, imagePNG, imageSHA256, privacyCertified, p.allowTier2)
	}
	if err != nil {
		return classic.PlanDecision{}, err
	}
	return parseCLIBridgePlanDecision(reply)
}

func buildCLIBridgePlanPrompt(req classic.PlanRequest) string {
	var b strings.Builder
	b.WriteString(cliBridgeClassicSystemPrompt)
	b.WriteString("\n\n")
	fmt.Fprintf(&b, "Task ID: %s\nGoal: %s\n", req.TaskID, strings.TrimSpace(req.Prompt))
	fmt.Fprintf(&b, "Step: %d\n", req.StepSeq)
	w := req.Observation.ActiveWindow
	fmt.Fprintf(&b, "Active Window: id=%q app=%q title=%q bounds=(%.0f,%.0f %.0fx%.0f)\n",
		w.WindowID, w.AppID, w.Title, w.Bounds.X, w.Bounds.Y, w.Bounds.Width, w.Bounds.Height)
	if tbl := classic.FormatAXElementsTable(req.AXElements); tbl != "" {
		b.WriteString(tbl)
	}
	if len(req.History) > 0 {
		b.WriteString("Recent Steps:\n")
		start := 0
		if len(req.History) > 8 {
			start = len(req.History) - 8
		}
		for _, h := range req.History[start:] {
			fmt.Fprintf(&b, "- #%d action=%s kind=%s outcome=%s verified=%t summary=%q\n",
				h.Seq, h.ActionID, h.ActionKind, h.Outcome, h.Verified, h.Summary)
		}
	}
	if req.InspectTransform != nil {
		zt := req.InspectTransform
		fmt.Fprintf(&b, "Inspect Zoom Active: crop=(%.0f,%.0f %.0fx%.0f) upscaled=%dx%d within full=%dx%d; return x,y,end_x,end_y in zoomed crop pixel space (0..%d, 0..%d)\n",
			zt.CropRect.X, zt.CropRect.Y, zt.CropRect.Width, zt.CropRect.Height,
			zt.OutputWidth, zt.OutputHeight, zt.FullWidth, zt.FullHeight,
			zt.OutputWidth, zt.OutputHeight)
	}
	if strings.TrimSpace(req.AdvisoryHint) != "" {
		fmt.Fprintf(&b, "Harness Advisory: %s\n", strings.TrimSpace(req.AdvisoryHint))
	}
	return b.String()
}

type (
	cliBridgePlanActionWire = classic.ActionWire
	cliBridgePlanROIWire    = classic.InspectROIWire
	cliBridgePlanWire       = classic.PlanWire
)

func parseCLIBridgePlanDecision(raw string) (classic.PlanDecision, error) {
	if strings.TrimSpace(raw) == "" {
		return classic.PlanDecision{}, fmt.Errorf("cli-bridge planner: %w", &classic.SchemaValidationError{Reason: "empty reply"})
	}
	dec, err := classic.ParsePlanJSON(raw)
	if err != nil {
		return classic.PlanDecision{}, fmt.Errorf("cli-bridge planner: %w", err)
	}
	return dec, nil
}
