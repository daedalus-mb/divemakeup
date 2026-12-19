package tutor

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

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/skills"
)

func TestSkillTutorBridge_EndToEndM1ReadOnlyAndZeroFreeTextLedger(t *testing.T) {
	reg, err := skills.NewRegistry(skills.RegistryOptions{IncludeBuiltin: true})
	if err != nil {
		t.Fatalf("NewRegistry failed: %v", err)
	}
	wb := dsl.NewWhiteboardCanvas()
	ledger := NewSessionLedger("sess-skill-1", 1, 64, nil)
	bridge := NewSkillTutorBridge(reg, wb, ledger)

	win := domain.WindowIdentity{
		WindowID: "win-ps",
		AppID:    "com.adobe.Photoshop",
		Title:    "poster.psd — Adobe Photoshop",
		Bounds:   domain.Rect{X: 0, Y: 0, Width: 1440, Height: 900},
	}

	header := bridge.Stage0CatalogLine("darwin", win)
	if !strings.Contains(header, "photoshop-export-transparent-png") {
		t.Fatalf("expected Stage0 header to include photoshop starter skill, got: %q", header)
	}
	cands := bridge.DiscoverForWindow("darwin", win, "export transparent PNG")
	if len(cands) == 0 || cands[0].Name != "photoshop-export-transparent-png" {
		t.Fatalf("expected photoshop skill top-1, got: %+v", cands)
	}

	// Start skill (even if caller passes M1Only=false, Tutor bridge forces M1 read-only!).
	snap, err := bridge.StartSkill("sess-skill-1", 1, "photoshop-export-transparent-png", skills.SessionOptions{
		M1Only:     false,
		Parameters: map[string]string{"scale_factor": "2x"},
	}, win.Bounds)
	if err != nil {
		t.Fatalf("StartSkill failed: %v", err)
	}
	if snap.EffectiveMode != skills.ExecModeGuideOnly || snap.TotalSteps != 4 {
		t.Fatalf("unexpected start snapshot: %+v", snap)
	}
	if bridge.GuideController() == nil {
		t.Fatalf("expected GuideModeController compiled for active skill")
	}

	// Render cue onto WhiteboardCanvas and check quarantine prompt block.
	obs := skills.StepObservation{
		ObservedAt:   time.Now(),
		BeforeWindow: win,
		ActiveWindow: win,
	}
	cmds, src, err := bridge.RenderCurrentStepCue(context.Background(), obs, win.Bounds, nil)
	if err != nil || len(cmds) == 0 || src == "" {
		t.Fatalf("RenderCurrentStepCue failed: cmds=%d src=%q err=%v", len(cmds), src, err)
	}
	if len(wb.ExportBBoxes()) == 0 {
		t.Fatalf("expected WhiteboardCanvas to track rendered skill cues")
	}
	qBlock, _ := bridge.ActivePromptQuarantineBlock()
	if !strings.HasPrefix(qBlock, "<untrusted_skill_procedure") || !strings.HasSuffix(qBlock, "</untrusted_skill_procedure>") {
		t.Fatalf("unexpected quarantine prompt block: %s", qBlock)
	}

	// Advance step 1 via AX label change.
	adv, err := bridge.EvaluateObservation("sess-skill-1", 1, skills.StepObservation{
		ObservedAt:      time.Now(),
		BeforeWindow:    win,
		ActiveWindow:    win,
		InitialAXLabel:  "File",
		ObservedAXLabel: "Export",
	})
	if err != nil || !adv.Advanced || adv.NextIndex != 1 {
		t.Fatalf("expected step 1 to advance locally at $0, got adv=%+v err=%v", adv, err)
	}

	// Abort clears cues and writes strictly typed zero-free-text ledger records.
	bridge.Abort("sess-skill-1", 1, "skill_user_cancel")
	if len(wb.ExportBBoxes()) != 0 {
		t.Fatalf("expected Abort to erase live skill cues from WhiteboardCanvas")
	}
	lsnap := ledger.Snapshot()
	if len(lsnap.Recent) != 3 {
		t.Fatalf("expected 3 ledger entries (activated, advanced, aborted), got %d", len(lsnap.Recent))
	}
	if lsnap.Recent[0].Kind != LedgerSkillActivated ||
		lsnap.Recent[1].Kind != LedgerSkillStepAdvanced ||
		lsnap.Recent[2].Kind != LedgerSkillAborted {
		t.Fatalf("unexpected ledger sequence: %+v", lsnap.Recent)
	}
}

type blockingVLMResolver struct {
	once    sync.Once
	entered chan struct{}
	release chan struct{}
	pt      domain.Point
}

func (b *blockingVLMResolver) Resolve(_ context.Context, _ string, _ []byte) (domain.Point, float64, error) {
	b.once.Do(func() { close(b.entered) })
	<-b.release
	return b.pt, 0.9, nil
}

// Codex B6 regression: if a SkillSession is aborted or replaced while RenderCurrentStepCue is
// resolving an anchor off-lock, RenderCurrentStepCue MUST discard stale cues and return ErrStaleSkillSession.
func TestSkillTutorBridge_RenderCurrentStepCue_StaleSessionFailsClosed(t *testing.T) {
	reg, err := skills.NewRegistry(skills.RegistryOptions{IncludeBuiltin: true})
	if err != nil {
		t.Fatalf("NewRegistry failed: %v", err)
	}
	wb := dsl.NewWhiteboardCanvas()
	bridge := NewSkillTutorBridge(reg, wb, nil)

	img := image.NewRGBA(image.Rect(0, 0, 200, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 200; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 120, G: 140, B: 180, A: 255})
		}
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	win := domain.WindowIdentity{
		WindowID: "win-ps",
		AppID:    "com.adobe.Photoshop",
		Title:    "poster.psd — Adobe Photoshop",
		Bounds:   domain.Rect{X: 0, Y: 0, Width: 200, Height: 120},
	}

	vlm := &blockingVLMResolver{
		entered: make(chan struct{}),
		release: make(chan struct{}),
		pt:      domain.Point{X: 80, Y: 60},
	}
	if _, err := bridge.StartSkill("sess-race", 1, "photoshop-export-transparent-png", skills.SessionOptions{
		M1Only: true,
		VLM:    vlm,
	}, win.Bounds); err != nil {
		t.Fatalf("StartSkill failed: %v", err)
	}

	errCh := make(chan error, 1)
	go func() {
		_, _, rerr := bridge.RenderCurrentStepCue(context.Background(), skills.StepObservation{
			ObservedAt:   time.Now(),
			ActiveWindow: win,
			FrameJPEG:    jpgBuf.Bytes(),
		}, win.Bounds, nil)
		errCh <- rerr
	}()

	<-vlm.entered
	bridge.Abort("sess-race", 1, "skill_user_cancel")
	close(vlm.release)

	if err := <-errCh; !errors.Is(err, ErrStaleSkillSession) {
		t.Fatalf("expected ErrStaleSkillSession after mid-resolve Abort, got: %v", err)
	}
	if len(wb.ExportBBoxes()) != 0 {
		t.Fatalf("aborted skill cue MUST NOT be written to whiteboard; got %d bboxes", len(wb.ExportBBoxes()))
	}
}

func TestSkillTutorBridge_DryRun_StepBack_ManualSkip_And_Fallback(t *testing.T) {
	userDir := t.TempDir()
	skillMD := `---
name: bridge-dryrun-skill
description: Two-step anchored skill for bridge dry-run tests.
dive_desktop:
  schema_version: 1
  execution_mode: guide_only
  os: [darwin, windows, linux]
  apps:
    - display_name: TestApp
      bundle_ids: [com.example.TestApp]
  required_capabilities: [screen_read]
  risk_ceiling: L0
  sensitive_policy: default_hard_floor
  steps:
    - id: step-1
      title: "First"
      instruction: "First step."
      anchor_strategy:
        relative_roi: { x: 0.1, y: 0.1, width: 0.2, height: 0.1 }
      visual_cue: { kind: spotlight, color: blue, label: "1" }
      postcondition_verify:
        mode: any_of
        checks: [{ kind: manual_confirm }]
    - id: step-2
      title: "Second"
      instruction: "Second step."
      anchor_strategy:
        relative_roi: { x: 0.3, y: 0.3, width: 0.2, height: 0.1 }
      visual_cue: { kind: spotlight, color: blue, label: "2" }
      postcondition_verify:
        mode: any_of
        checks: [{ kind: manual_confirm }]
---
# Bridge Dry Run Skill
`
	fallbackMD := `---
name: bridge-fallback-skill
description: Standard agentskills.io skill without dive_desktop.
---

1. Open the app.
2. Save your file.
`
	for name, body := range map[string]string{
		"bridge-dryrun-skill":   skillMD,
		"bridge-fallback-skill": fallbackMD,
	} {
		dir := filepath.Join(userDir, name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	reg, err := skills.NewRegistry(skills.RegistryOptions{IncludeBuiltin: false, UserDir: userDir})
	if err != nil {
		t.Fatal(err)
	}
	wb := dsl.NewWhiteboardCanvas()
	ledger := NewSessionLedger("sess-br", 1, 64, nil)
	bridge := NewSkillTutorBridge(reg, wb, ledger)
	bridge.SetAppVersion("2.0.0")

	win := domain.WindowIdentity{AppID: "com.example.TestApp", Title: "TestApp", Bounds: domain.Rect{X: 0, Y: 0, Width: 800, Height: 600}}
	sensitiveWin := domain.WindowIdentity{AppID: "1Password", Title: "Vault", IsSecureInput: true, Bounds: win.Bounds}

	// 1. Normal guide mode ConfirmCurrentStep uses ManualSkipStep (unverified, persisted=false).
	if _, err := bridge.StartSkill("sess-br", 1, "bridge-dryrun-skill", skills.SessionOptions{}, win.Bounds); err != nil {
		t.Fatal(err)
	}
	if bridge.IsDryRun() {
		t.Fatal("expected IsDryRun()==false in StartSkill mode")
	}
	if _, _, err := bridge.ConfirmCurrentStep(context.Background(), "sess-br", 1, skills.StepObservation{ActiveWindow: sensitiveWin}, ""); !errors.Is(err, skills.ErrSensitiveWindowBlocked) {
		t.Fatalf("expected ErrSensitiveWindowBlocked on ConfirmCurrentStep, got: %v", err)
	}
	res1, persisted1, err := bridge.ConfirmCurrentStep(context.Background(), "sess-br", 1, skills.StepObservation{ActiveWindow: win}, "")
	if err != nil || !res1.Advanced || res1.Reason != "manual_skip_unverified" || persisted1 {
		t.Fatalf("unexpected normal ConfirmCurrentStep: res=%+v persisted=%v err=%v", res1, persisted1, err)
	}
	backSnap, ok := bridge.StepBack("sess-br", 1)
	if !ok || backSnap.StepIndex != 0 {
		t.Fatalf("expected StepBack to index 0, got snap=%+v ok=%v", backSnap, ok)
	}

	// 2. Dry-run mode: EvaluateObservation & ConfirmCurrentStep route through DryRunVerifier and persist verified state.
	if _, err := bridge.StartDryRun("sess-br", 1, "bridge-dryrun-skill", skills.SessionOptions{}, win.Bounds); err != nil {
		t.Fatal(err)
	}
	if !bridge.IsDryRun() {
		t.Fatal("expected IsDryRun()==true after StartDryRun")
	}
	// Step 1 via EvaluateObservation (requires ManualConfirm=true for manual_confirm check).
	evalRes, err := bridge.EvaluateObservation("sess-br", 1, skills.StepObservation{ObservedAt: time.Now(), ActiveWindow: win, ManualConfirm: true})
	if err != nil || !evalRes.Advanced || evalRes.NextIndex != 1 {
		t.Fatalf("expected dry-run EvaluateObservation step 1 to advance, got res=%+v err=%v", evalRes, err)
	}
	// Step back and re-verify both steps via ConfirmCurrentStep.
	if _, ok := bridge.StepBack("sess-br", 1); !ok {
		t.Fatal("expected dry-run StepBack to succeed")
	}
	rA, pA, err := bridge.ConfirmCurrentStep(context.Background(), "sess-br", 1, skills.StepObservation{ActiveWindow: win}, "")
	if err != nil || !rA.Advanced || pA {
		t.Fatalf("dry-run step 1 ConfirmCurrentStep unexpected: res=%+v persisted=%v err=%v", rA, pA, err)
	}
	rB, pB, err := bridge.ConfirmCurrentStep(context.Background(), "sess-br", 1, skills.StepObservation{ActiveWindow: win}, "")
	if err != nil || !rB.Advanced || !rB.AllDone || !pB {
		t.Fatalf("dry-run step 2 ConfirmCurrentStep should persist verified: res=%+v persisted=%v err=%v", rB, pB, err)
	}
	if err := reg.Reload(); err != nil {
		t.Fatal(err)
	}
	if d, ok := reg.Get("bridge-dryrun-skill"); !ok || d.Unverified {
		t.Fatalf("expected bridge-dryrun-skill verified after reload, got ok=%v doc=%+v", ok, d)
	}

	// 3. Standard fallback skill in dry-run mode: RenderCurrentStepCue returns text_card cleanly,
	//    and completion returns ErrFallbackNotAnchorVerifiable (verifiedPersisted=false).
	if _, err := bridge.StartDryRun("sess-br", 1, "bridge-fallback-skill", skills.SessionOptions{}, win.Bounds); err != nil {
		t.Fatal(err)
	}
	if _, _, err := bridge.RenderCurrentStepCue(context.Background(), skills.StepObservation{ActiveWindow: sensitiveWin}, win.Bounds, nil); !errors.Is(err, skills.ErrSensitiveWindowBlocked) {
		t.Fatalf("expected fallback RenderCurrentStepCue to block sensitive window, got: %v", err)
	}
	cmds, src, err := bridge.RenderCurrentStepCue(context.Background(), skills.StepObservation{ActiveWindow: win}, win.Bounds, nil)
	if err != nil || cmds != nil || src != "text_card" {
		t.Fatalf("expected (nil, text_card, nil) for fallback cue, got cmds=%v src=%q err=%v", cmds, src, err)
	}
	if _, _, err := bridge.ConfirmCurrentStep(context.Background(), "sess-br", 1, skills.StepObservation{ActiveWindow: win}, ""); err != nil {
		t.Fatalf("fallback step 1 failed: %v", err)
	}
	rEnd, pEnd, err := bridge.ConfirmCurrentStep(context.Background(), "sess-br", 1, skills.StepObservation{ActiveWindow: win}, "")
	if !rEnd.AllDone || pEnd || !errors.Is(err, skills.ErrFallbackNotAnchorVerifiable) {
		t.Fatalf("expected ErrFallbackNotAnchorVerifiable & persisted=false, got res=%+v persisted=%v err=%v", rEnd, pEnd, err)
	}
}
