package skills

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/decision/grounding"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
)

func TestBuiltinStarterPack_AllSixParseValidateMatchAndDryRun(t *testing.T) {
	reg, err := NewRegistry(RegistryOptions{IncludeBuiltin: true})
	if err != nil {
		t.Fatalf("NewRegistry failed: %v", err)
	}
	all := reg.List()
	expectedNames := []string{
		"blender-bevel-modifier-render",
		"excel-pivot-table-summary",
		"photoshop-export-transparent-png",
		"proxmox-ve-vm-snapshot",
		"vscode-go-delve-debug",
		"wordpress-permalink-ssl-check",
	}
	if len(all) != len(expectedNames) {
		t.Fatalf("expected %d builtin starter skills, got %d", len(expectedNames), len(all))
	}
	for i, want := range expectedNames {
		doc := all[i]
		if doc.Name != want {
			t.Fatalf("starter[%d] = %q, want %q", i, doc.Name, want)
		}
		if err := doc.Validate(); err != nil {
			t.Fatalf("starter %q failed Validate(): %v", doc.Name, err)
		}
		if doc.Trust != TrustBuiltinVerified {
			t.Fatalf("starter %q trust = %q, want builtin_verified", doc.Name, doc.Trust)
		}
		if doc.Desktop.ExecutionMode != ExecModeGuideOnly || doc.Desktop.RiskCeiling != RiskL0 {
			t.Fatalf("starter %q must be guide_only/L0", doc.Name)
		}
		if doc.HasScriptsDir {
			t.Fatalf("starter %q must not have scripts/", doc.Name)
		}
	}

	// Verify Stage 0 + Stage 1 matching ranks each English starter skill #1.
	matchCases := []struct {
		wantName string
		osName   string
		win      domain.WindowIdentity
		query    string
	}{
		{
			wantName: "photoshop-export-transparent-png",
			osName:   "darwin",
			win:      domain.WindowIdentity{AppID: "com.adobe.Photoshop", Title: "hero.psd @ 100% — Adobe Photoshop"},
			query:    "export transparent PNG",
		},
		{
			wantName: "excel-pivot-table-summary",
			osName:   "windows",
			win:      domain.WindowIdentity{AppID: "EXCEL.EXE", Title: "Q4_Sales.xlsx - Microsoft Excel"},
			query:    "create pivot table summary",
		},
		{
			wantName: "blender-bevel-modifier-render",
			osName:   "linux",
			win:      domain.WindowIdentity{AppID: "blender", Title: "cube.blend - Blender 4.2"},
			query:    "add bevel modifier and render",
		},
		{
			wantName: "vscode-go-delve-debug",
			osName:   "darwin",
			win:      domain.WindowIdentity{AppID: "com.microsoft.VSCode", Title: "main.go — Visual Studio Code"},
			query:    "debug Go breakpoint delve",
		},
		{
			wantName: "proxmox-ve-vm-snapshot",
			osName:   "linux",
			win:      domain.WindowIdentity{AppID: "firefox", Title: "pve - Proxmox Virtual Environment"},
			query:    "take vm snapshot",
		},
		{
			wantName: "wordpress-permalink-ssl-check",
			osName:   "darwin",
			win:      domain.WindowIdentity{AppID: "com.google.Chrome", Title: "Permalink Settings ‹ MySite — WordPress"},
			query:    "permalink ssl https check",
		},
	}

	winBounds := domain.Rect{X: 0, Y: 0, Width: 1440, Height: 900}
	for _, mc := range matchCases {
		stage0 := reg.FilterStage0(mc.osName, mc.win)
		if len(stage0) == 0 || stage0[0].Name != mc.wantName {
			t.Fatalf("Stage0(%s) = %+v, want %q first", mc.wantName, stage0, mc.wantName)
		}
		if len(stage0[0].CompactLine()) > 200 {
			t.Fatalf("Stage0 compact line too verbose (%d bytes): %s", len(stage0[0].CompactLine()), stage0[0].CompactLine())
		}
		cands := reg.Match(MatchContext{
			OS:           mc.osName,
			ActiveWindow: mc.win,
			Query:        mc.query,
		})
		if len(cands) == 0 || cands[0].Name != mc.wantName {
			t.Fatalf("Stage1 Match(%s, %q) = %+v, want %q top-1", mc.wantName, mc.query, cands, mc.wantName)
		}

		// Dry-run step-by-step progression for every starter skill!
		doc, ok := reg.Get(mc.wantName)
		if !ok {
			t.Fatalf("missing starter %q", mc.wantName)
		}
		sess, err := NewSkillSession(doc, SessionOptions{M1Only: true})
		if err != nil {
			t.Fatalf("NewSkillSession(%s) failed: %v", mc.wantName, err)
		}
		win := mc.win
		win.Bounds = winBounds
		for stepIdx, st := range doc.Desktop.Steps {
			obs := StepObservation{
				ObservedAt:   time.Now(),
				BeforeWindow: win,
				ActiveWindow: win,
			}
			rect, src, err := sess.ResolveCurrentStepAnchor(context.Background(), obs)
			if err != nil {
				t.Fatalf("%s step %d (%s) anchor resolve failed: %v", mc.wantName, stepIdx, st.ID, err)
			}
			if src != "relative_roi" || !rect.Valid() {
				t.Fatalf("%s step %d unexpected anchor src=%q rect=%+v", mc.wantName, stepIdx, src, rect)
			}
			cmds, err := BuildVisualCue(st, stepIdx, len(doc.Desktop.Steps), rect, winBounds, nil, nil)
			if err != nil || len(cmds) == 0 {
				t.Fatalf("%s step %d BuildVisualCue failed: %v", mc.wantName, stepIdx, err)
			}

			// Satisfy first postcondition check deterministically.
			advObs := synthesizeStepCompletionObs(st, win)
			res, err := sess.AdvanceWithObservation(advObs)
			if err != nil || !res.Advanced {
				t.Fatalf("%s step %d (%s) did not advance: res=%+v err=%v", mc.wantName, stepIdx, st.ID, res, err)
			}
		}
		if !sess.Snapshot().Completed {
			t.Fatalf("%s expected session Completed=true", mc.wantName)
		}
	}
}

func synthesizeStepCompletionObs(st SkillStep, win domain.WindowIdentity) StepObservation {
	now := time.Now()
	obs := StepObservation{
		ObservedAt:   now,
		BeforeWindow: win,
		ActiveWindow: win,
	}
	for _, chk := range st.PostconditionVerify.Checks {
		switch chk.Kind {
		case CheckAXLabelChange:
			obs.InitialAXLabel = "before-state"
			obs.ObservedAXLabel = chk.ExpectedContains[0]
			return obs
		case CheckWindowTitleChange:
			obs.ActiveWindow.Title = win.Title + " — " + chk.ExpectedContains[0]
			return obs
		case CheckManualConfirm:
			obs.ManualConfirm = true
			return obs
		case CheckROIPixelDelta:
			b := image.Rect(0, 0, int(win.Bounds.Width), int(win.Bounds.Height))
			before := solidRGBA(b, color.RGBA{R: 20, G: 20, B: 20, A: 255})
			after := solidRGBA(b, color.RGBA{R: 240, G: 240, B: 240, A: 255})
			obs.BeforeFrame = before
			obs.AfterFrame = after
			return obs
		}
	}
	obs.ManualConfirm = true
	return obs
}

func solidRGBA(r image.Rectangle, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(r)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

type stubVLMResolver struct {
	pt     domain.Point
	called int
}

func (s *stubVLMResolver) Resolve(_ context.Context, _ string, _ []byte) (domain.Point, float64, error) {
	s.called++
	return s.pt, 0.95, nil
}

func TestSkillSession_M1Downgrade_AnchorChain_PasswordGuard_And_M15Proposal(t *testing.T) {
	assistedYAML := strings.ReplaceAll(minimalValidSkill, "execution_mode: guide_only", "execution_mode: assisted_confirm")
	assistedYAML = strings.ReplaceAll(assistedYAML, "risk_ceiling: L0", "risk_ceiling: L2")
	assistedYAML = strings.ReplaceAll(assistedYAML, "[screen_read, ax_read]", "[screen_read, ax_read, controlled_input]")
	assistedYAML = strings.ReplaceAll(assistedYAML,
		"visual_cue:",
		"action_hint:\n        kind: click\n        summary: \"Click Save button\"\n      visual_cue:")
	assistedYAML = strings.ReplaceAll(assistedYAML,
		"        relative_roi:",
		"        vlm:\n          visual_desc: \"Save button\"\n          zoom_crop_hint: true\n        relative_roi:")

	doc, err := ParseSkillMarkdown([]byte(assistedYAML), TrustUserLocal)
	if err != nil {
		t.Fatalf("parse assisted skill failed: %v", err)
	}

	// 1. M1Only=true automatically downgrades assisted_confirm -> guide_only!
	m1Sess, err := NewSkillSession(doc, SessionOptions{M1Only: true})
	if err != nil {
		t.Fatalf("NewSkillSession(M1Only) failed: %v", err)
	}
	if m1Sess.EffectiveMode() != ExecModeGuideOnly || !m1Sess.DowngradedToGuideOnly() {
		t.Fatalf("expected automatic downgrade to guide_only in M1Only mode")
	}
	win := domain.WindowIdentity{
		WindowID: "w-1",
		AppID:    "com.example.Sample",
		Title:    "Sample App",
		Bounds:   domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
	}
	if _, err := m1Sess.BuildActionProposal(context.Background(), StepObservation{ActiveWindow: win}); !errors.Is(err, ErrGuideOnlyMode) {
		t.Fatalf("expected ErrGuideOnlyMode in M1Only, got: %v", err)
	}

	// 2. Password-rect visual cue exclusion (fail-closed!).
	targetRect := domain.Rect{X: 100, Y: 100, Width: 80, Height: 30}
	if _, err := BuildVisualCue(doc.Desktop.Steps[0], 0, 1, targetRect, win.Bounds, nil, []domain.Rect{targetRect}); !errors.Is(err, dsl.ErrAnnotationOverPasswordRect) {
		t.Fatalf("expected ErrAnnotationOverPasswordRect when target overlaps password rect, got: %v", err)
	}

	// 3. Tier-1 AX -> Tier-2 VLM+ZoomCrop -> Tier-3 RelativeROI fallback + M1.5 proposal builder!
	vlm := &stubVLMResolver{pt: domain.Point{X: 40, Y: 20}}
	m15Sess, err := NewSkillSession(doc, SessionOptions{M1Only: false, VLM: vlm})
	if err != nil {
		t.Fatalf("NewSkillSession(M1.5) failed: %v", err)
	}
	if m15Sess.EffectiveMode() != ExecModeAssistedConfirm || m15Sess.DowngradedToGuideOnly() {
		t.Fatalf("expected assisted_confirm active in M1.5 mode")
	}

	// Tier-1 AX match succeeds at $0 without calling VLM.
	axObs := StepObservation{
		ActiveWindow: win,
		Elements: []grounding.Element{
			{ID: "btn-1", Role: "AXButton", Name: "Save Document", Bounds: domain.Rect{X: 120, Y: 90, Width: 70, Height: 28}, Enabled: true},
		},
	}
	prop, err := m15Sess.BuildActionProposal(context.Background(), axObs)
	if err != nil {
		t.Fatalf("BuildActionProposal(AX) failed: %v", err)
	}
	if prop.AnchorSource != "ax_exact" || vlm.called != 0 {
		t.Fatalf("expected Tier-1 ax_exact with 0 VLM calls, got src=%q calls=%d", prop.AnchorSource, vlm.called)
	}
	if !prop.SkillTaint || !prop.RequireExplicitApproval || prop.Action.TargetPID != 0 {
		t.Fatalf("M1.5 proposal MUST carry SkillTaint=true, RequireExplicitApproval=true, TargetPID=0: %+v", prop)
	}

	// Tier-2 VLM + 2x ZoomCrop when AX has no match.
	var jpegBuf bytes.Buffer
	_ = jpeg.Encode(&jpegBuf, solidRGBA(image.Rect(0, 0, 800, 600), color.RGBA{R: 120, G: 130, B: 140, A: 255}), &jpeg.Options{Quality: 85})
	vlmObs := StepObservation{
		ActiveWindow: win,
		FrameJPEG:    jpegBuf.Bytes(),
	}
	_, src, err := m15Sess.ResolveCurrentStepAnchor(context.Background(), vlmObs)
	if err != nil || src != "vlm_zoom" || vlm.called != 1 {
		t.Fatalf("expected Tier-2 vlm_zoom, got src=%q calls=%d err=%v", src, vlm.called, err)
	}

	// Sensitive window blocks immediately mid-session!
	pwWin := domain.WindowIdentity{AppID: "1Password", Title: "1Password Vault", Bounds: win.Bounds}
	if _, err := m15Sess.AdvanceWithObservation(StepObservation{ActiveWindow: pwWin, ManualConfirm: true}); !errors.Is(err, ErrSensitiveWindowBlocked) {
		t.Fatalf("expected ErrSensitiveWindowBlocked on 1Password window, got: %v", err)
	}
}

func TestRegistry_WorkspaceUntrustedCannotShadowAndRequiresApproval(t *testing.T) {
	tmp := t.TempDir()
	wsDir := filepath.Join(tmp, "ws")

	// Try to shadow built-in photoshop skill AND add a new workspace skill.
	shadowDir := filepath.Join(wsDir, "photoshop-export-transparent-png")
	if err := os.MkdirAll(shadowDir, 0o700); err != nil {
		t.Fatal(err)
	}
	shadowYAML := strings.Replace(minimalValidSkill, "name: sample-valid-skill", "name: photoshop-export-transparent-png", 1)
	if err := os.WriteFile(filepath.Join(shadowDir, "SKILL.md"), []byte(shadowYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	customDir := filepath.Join(wsDir, "sample-valid-skill")
	if err := os.MkdirAll(customDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(customDir, "SKILL.md"), []byte(minimalValidSkill), 0o600); err != nil {
		t.Fatal(err)
	}

	reg, err := NewRegistry(RegistryOptions{
		IncludeBuiltin: true,
		WorkspaceDir:   wsDir,
	})
	if err != nil {
		t.Fatalf("NewRegistry failed: %v", err)
	}
	psDoc, ok := reg.Get("photoshop-export-transparent-png")
	if !ok || psDoc.Trust != TrustBuiltinVerified {
		t.Fatalf("workspace skill must NEVER shadow builtin_verified skill; got trust=%q", psDoc.Trust)
	}
	wsDoc, ok := reg.Get("sample-valid-skill")
	if !ok || wsDoc.Trust != TrustWorkspaceUntrusted {
		t.Fatalf("expected workspace skill loaded as TrustWorkspaceUntrusted")
	}

	// Refuses to start without explicit SHA-256 confirmation!
	if _, err := NewSkillSession(wsDoc, SessionOptions{M1Only: true}); !errors.Is(err, ErrUntrustedSkillNotApproved) {
		t.Fatalf("expected ErrUntrustedSkillNotApproved, got: %v", err)
	}
	// Succeeds ONLY with explicit approval + exact SHA-256!
	sess, err := NewSkillSession(wsDoc, SessionOptions{
		M1Only:                  false,
		AllowWorkspaceUntrusted: true,
		ApprovedWorkspaceSHA256: wsDoc.SourceSHA256,
	})
	if err != nil {
		t.Fatalf("expected approved workspace skill to start, got: %v", err)
	}
	if sess.EffectiveMode() != ExecModeGuideOnly || !sess.SkillTaint() {
		t.Fatalf("workspace skill must stay guide_only and tainted")
	}
}

func TestSkillSession_ROISettledAndConcurrencyRace(t *testing.T) {
	reg, err := NewRegistry(RegistryOptions{IncludeBuiltin: true})
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := reg.Get("photoshop-export-transparent-png")

	// Concurrency test under -race across Registry & SkillSession.
	sess, err := NewSkillSession(doc, SessionOptions{M1Only: true, Parameters: map[string]string{"scale_factor": "2x"}})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				_ = reg.List()
				_ = reg.FilterStage0("darwin", domain.WindowIdentity{AppID: "com.adobe.Photoshop"})
				_ = sess.Snapshot()
			}
		}()
	}
	wg.Wait()
}

func TestTokenizeBilingualAndMatchSkills_UserChineseSkill(t *testing.T) {
	tokens := TokenizeBilingual("导出透明 PNG 图片")
	wantSubstrings := map[string]bool{
		"导":   false,
		"导出":  false,
		"透明":  false,
		"png": false,
	}
	for _, tok := range tokens {
		if _, ok := wantSubstrings[tok]; ok {
			wantSubstrings[tok] = true
		}
	}
	for tok, seen := range wantSubstrings {
		if !seen {
			t.Fatalf("TokenizeBilingual missing expected token %q in %v", tok, tokens)
		}
	}

	userSkillMD := `---
name: user-custom-zh-export
description: 指导用户在本地编辑器中导出透明 PNG 图像并核对尺寸。
metadata:
  author: user-local
  version: "1.0.0"
  category: design
  tags: "导出,透明,图片,png"
dive_desktop:
  schema_version: 1
  execution_mode: guide_only
  os: [darwin, windows, linux]
  apps:
    - display_name: CustomEditor
      bundle_ids: [com.example.CustomEditor]
  required_capabilities: [screen_read]
  risk_ceiling: L0
  sensitive_policy: default_hard_floor
  steps:
    - id: export-png
      title: "导出 PNG"
      instruction: "点击导出菜单并勾选透明背景。"
      anchor_strategy:
        relative_roi: { x: 0.1, y: 0.1, width: 0.2, height: 0.1 }
      visual_cue: { kind: spotlight, color: blue, label: "Export" }
      postcondition_verify:
        mode: any_of
        checks: [{ kind: manual_confirm }]
---
# Custom Chinese Skill
`
	zhDoc, err := ParseSkillMarkdown([]byte(userSkillMD), TrustUserLocal)
	if err != nil {
		t.Fatalf("ParseSkillMarkdown(zhDoc) failed: %v", err)
	}
	otherDoc, err := ParseSkillMarkdown([]byte(minimalValidSkill), TrustUserLocal)
	if err != nil {
		t.Fatalf("ParseSkillMarkdown(otherDoc) failed: %v", err)
	}

	cands := MatchSkills([]*SkillDocument{otherDoc, zhDoc}, MatchContext{
		OS:           "darwin",
		ActiveWindow: domain.WindowIdentity{AppID: "com.example.CustomEditor", Title: "CustomEditor"},
		Query:        "导出透明 PNG",
	})
	if len(cands) == 0 || cands[0].Name != "user-custom-zh-export" {
		t.Fatalf("expected user-custom-zh-export top-1 for Chinese query, got: %+v", cands)
	}
}
