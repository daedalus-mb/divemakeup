package tutor

import (
	"context"
	"strings"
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
	cands := bridge.DiscoverForWindow("darwin", win, "透明 PNG 导出")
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
