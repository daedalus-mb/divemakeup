package ui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/skills"
)

// TestSkillsI18nNoCJKLeakInNonZHLocales guarantees full 8-language coverage in skillsI18nDict
// and ZERO leaked Han/CJK characters across non-Chinese locales (en, de, ko, es, fr), both
// statically in the dictionary and dynamically in live-rendered MyGo views.
func TestSkillsI18nNoCJKLeakInNonZHLocales(t *testing.T) {
	mygoui.TakeTurn(t)
	allLangs := AllConcreteLanguages()
	nonHanLangs := []Language{LangEN, LangDE, LangKO, LangES, LangFR}

	// 1. Audit every key in skillsI18nDict for all 8 languages.
	for k, entry := range skillsI18nDict {
		for _, lang := range allLangs {
			val := entry.pick(lang)
			if strings.TrimSpace(val) == "" {
				t.Errorf("skillsI18nDict[%q][%s] is empty", k, lang)
			}
		}
		for _, lang := range nonHanLangs {
			val := entry.pick(lang)
			if containsHan(val) {
				t.Errorf("skillsI18nDict[%q][%s] leaked CJK/Han text: %q", k, lang, val)
			}
		}
	}

	// 2. Live-render RenderSkillsPanel in every non-Han language and verify zero Han leakage.
	reg, err := skills.NewRegistry(skills.RegistryOptions{IncludeBuiltin: true})
	if err != nil {
		t.Fatalf("NewRegistry failed: %v", err)
	}
	for _, lang := range nonHanLangs {
		st := NewSkillsPanelState(mygoui.NewSignal(lang), reg)
		tt := mygoui.NewTester(func() { RenderSkillsPanel(st) }, 920, 680)
		tt.Frame()
		for _, txt := range tt.Texts() {
			if containsHan(txt) {
				t.Errorf("RenderSkillsPanel(%s) rendered leaked CJK/Han text: %q", lang, txt)
			}
		}
		tt.Close()
	}
}

func TestSkillsPanel_SignalsTransitionsAndHumanApprovalGate(t *testing.T) {
	mygoui.TakeTurn(t)
	reg, err := skills.NewRegistry(skills.RegistryOptions{IncludeBuiltin: true})
	if err != nil {
		t.Fatalf("NewRegistry failed: %v", err)
	}
	st := NewSkillsPanelState(mygoui.NewSignal(LangEN), reg)
	if len(st.FilteredItems()) != 6 {
		t.Fatalf("expected 6 starter skills initially, got %d", len(st.FilteredItems()))
	}

	// Filter by active app (Adobe Photoshop on macOS).
	st.RefreshFromRegistry(reg, "darwin", domain.WindowIdentity{
		AppID: "com.adobe.Photoshop",
		Title: "banner.psd — Adobe Photoshop",
	})
	st.FilterMode.Set(SkillFilterActiveApp)
	activeItems := st.FilteredItems()
	if len(activeItems) != 1 || activeItems[0].Name != "photoshop-export-transparent-png" {
		t.Fatalf("expected photoshop skill matched under active_app filter, got %+v", activeItems)
	}

	// Search query filtering.
	st.FilterMode.Set(SkillFilterAll)
	st.Query.Set("proxmox")
	qItems := st.FilteredItems()
	if len(qItems) != 1 || qItems[0].Name != "proxmox-ve-vm-snapshot" {
		t.Fatalf("expected proxmox skill on search query, got %+v", qItems)
	}

	// Active session banner updates cleanly.
	st.SetActiveSession(&skills.StepSnapshot{
		SkillName:             "photoshop-export-transparent-png",
		StepIndex:             0,
		TotalSteps:            4,
		Title:                 "Open File Menu",
		Instruction:           "Click File",
		DowngradedToGuideOnly: true,
	})
	if st.ActiveSession.Get() == nil || !st.ActiveSession.Get().DowngradedToGuideOnly {
		t.Fatalf("expected active session banner with downgraded flag")
	}

	// Record a Skill -> FinishRecording -> refuses save until DraftApproved == true!
	st.BeginRecording()
	if !st.Recording.Get() {
		t.Fatalf("expected Recording=true")
	}
	draft := skills.RecordedSkillDraft{
		Name:        "ui-recorded-test-skill",
		Description: "Recorded from UI panel test.",
		OS:          []string{"darwin", "windows", "linux"},
		TargetApp: skills.AppMatchRule{
			DisplayName:   "Sample App",
			TitlePatterns: []string{"Sample App"},
		},
		Steps: []skills.RecordedStepDraft{
			{
				ID:            "step-1",
				Title:         "Click Export",
				Instruction:   "Click the Export button.",
				RelativeROI:   skills.RelativeROI{X: 0.1, Y: 0.1, Width: 0.2, Height: 0.1},
				VisualCueKind: skills.CueSpotlight,
				MinDeltaRatio: 0.02,
			},
		},
		Unverified: true,
	}
	if err := st.FinishRecording(draft); err != nil {
		t.Fatalf("FinishRecording failed: %v", err)
	}
	if st.Recording.Get() || st.DraftApproved.Get() || !strings.Contains(st.DraftMarkdown.Get(), "ui-recorded-test-skill") {
		t.Fatalf("unexpected draft review state after FinishRecording")
	}

	tmpDir := t.TempDir()
	if _, err := st.ConfirmAndSaveDraft(tmpDir); !errors.Is(err, skills.ErrHumanApprovalRequired) {
		t.Fatalf("expected ErrHumanApprovalRequired before checkbox approval, got: %v", err)
	}

	st.DraftApproved.Set(true)
	savedPath, err := st.ConfirmAndSaveDraft(tmpDir)
	if err != nil {
		t.Fatalf("ConfirmAndSaveDraft(approved=true) failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "ui-recorded-test-skill", "SKILL.md")); err != nil {
		t.Fatalf("expected saved SKILL.md at %s: %v", savedPath, err)
	}

	// Live-render with active session + draft review card visible!
	tt := mygoui.NewTester(func() { RenderSkillsPanel(st) }, 920, 760)
	defer tt.Close()
	tt.Frame()
	rendered := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(rendered, "Desktop Skills") || !strings.Contains(rendered, "Review Recorded Draft") {
		t.Fatalf("expected Desktop Skills header & Draft Review card rendered; got:\n%s", rendered)
	}
}

// Codex B3 regression:
//  1. Clicking Record a Skill when OnStartRecord == nil MUST NOT fake Recording=true.
//  2. Production DesktopApp MUST wire all 6 SkillsPanelState callbacks to live Registry/Bridge/Recorder.
func TestSkillsPanel_UnwiredGuardAndDesktopAppProductionWiring(t *testing.T) {
	mygoui.TakeTurn(t)

	reg, err := skills.NewRegistry(skills.RegistryOptions{IncludeBuiltin: true})
	if err != nil {
		t.Fatalf("NewRegistry failed: %v", err)
	}
	unwired := NewSkillsPanelState(mygoui.NewSignal(LangEN), reg)
	tt := mygoui.NewTester(func() { RenderSkillsPanel(unwired) }, 920, 680)
	tt.Frame()
	if unwired.OnStartRecord != nil {
		tt.Close()
		t.Fatal("expected nil OnStartRecord in standalone preview state")
	}
	if err := tt.Click(skillsLabel(LangEN, "record_start_btn")); err != nil {
		tt.Close()
		t.Fatalf("failed to click Record a Skill button: %v", err)
	}
	tt.Frame()
	if unwired.Recording.Get() {
		tt.Close()
		t.Fatal("unwired SkillsPanelState MUST NOT flip Recording=true when OnStartRecord == nil")
	}
	if unwired.StatusText.Get() != skillsLabel(LangEN, "err_record_unavailable") {
		tt.Close()
		t.Fatalf("expected localized unavailable notice, got %q", unwired.StatusText.Get())
	}
	tt.Close()

	app := NewDesktopAppWithOptions(DesktopAppOptions{
		Lang:      LangEN,
		SmokeExit: true,
	})
	defer app.Close()

	if app.Settings == nil || app.Settings.Skills == nil {
		t.Fatal("expected DesktopApp.Settings.Skills initialized")
	}
	sp := app.Settings.Skills
	if sp.OnStartSkill == nil || sp.OnStopSkill == nil || sp.OnStartRecord == nil ||
		sp.OnStopRecord == nil || sp.OnSaveDraft == nil || sp.OnDryRunVerify == nil {
		t.Fatalf("expected all 6 SkillsPanel callbacks wired in DesktopApp: start=%v stop=%v recStart=%v recStop=%v save=%v dry=%v",
			sp.OnStartSkill != nil, sp.OnStopSkill != nil, sp.OnStartRecord != nil,
			sp.OnStopRecord != nil, sp.OnSaveDraft != nil, sp.OnDryRunVerify != nil)
	}
	if len(sp.FilteredItems()) < 6 {
		t.Fatalf("expected >= 6 embedded starter skills populated in DesktopApp, got %d", len(sp.FilteredItems()))
	}
}
