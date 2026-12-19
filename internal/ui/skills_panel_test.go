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
				t.Errorf("RenderSkillsPanel(%s, installed) rendered leaked CJK/Han text: %q", lang, txt)
			}
		}

		// Also verify Discover view + active session + recording indicator + draft review in every non-Han locale.
		st.ActiveView.Set(SkillViewDiscover)
		st.CatalogItems.Set(&RemoteCatalogSnapshot{
			ReleaseSeq: 7,
			Items: []RemoteSkillItem{
				{
					Entry: skills.RegistrySkillEntry{
						Name:          "sample-remote-guide",
						Version:       "1.0.0",
						Description:   "Sample verified guide description",
						Author:        "Dive Team",
						OS:            []string{"darwin", "linux"},
						Apps:          []string{"Sample App"},
						ExecutionMode: skills.ExecModeGuideOnly,
						RiskCeiling:   skills.RiskL0,
					},
				},
			},
		})
		st.SetActiveSessionStatus(&SkillRunStatus{
			SkillName:             "sample-skill",
			StepIndex:             1,
			TotalSteps:            3,
			StepTitle:             "Open panel",
			Instruction:           "Click the button",
			DryRun:                true,
			DowngradedToGuideOnly: true,
			CanGoBack:             true,
			StandardFallback:      true,
			LastAnchorSource:      "ax",
		})
		st.Recording.Set(true)
		tt.Frame()
		for _, txt := range tt.Texts() {
			if containsHan(txt) {
				t.Errorf("RenderSkillsPanel(%s, discover) rendered leaked CJK/Han text: %q", lang, txt)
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
		sp.OnStopRecord == nil || sp.OnSaveDraft == nil || sp.OnDryRunVerify == nil ||
		sp.OnPrevStep == nil || sp.OnNextStep == nil || sp.OnRedrawCue == nil ||
		sp.OnMarkRecordStep == nil || sp.OnSaveApprovedDraft == nil ||
		sp.OnRefreshCatalog == nil || sp.OnInstallRemoteSkill == nil {
		t.Fatalf("expected all SkillsPanel callbacks wired in DesktopApp")
	}
	if app.LiveBar == nil || app.LiveBar.ActiveSkill == nil ||
		app.LiveBar.OnSkillNextStep == nil || app.LiveBar.OnSkillStop == nil {
		t.Fatalf("expected LiveBar active skill strip signal & callbacks wired in DesktopApp")
	}
	if len(sp.FilteredItems()) < 6 {
		t.Fatalf("expected >= 6 embedded starter skills populated in DesktopApp, got %d", len(sp.FilteredItems()))
	}
}

func TestLiveBar_ActiveSkillStripHeightAndRendering(t *testing.T) {
	mygoui.TakeTurn(t)
	lb := NewLiveBarState(LangEN, 1)
	if h := lb.DesiredHeight(); h != liveBarCompactH {
		t.Fatalf("expected idle DesiredHeight=%d, got %d", liveBarCompactH, h)
	}

	orig := SkillRunStatus{
		SkillName:  "photoshop-export-transparent-png",
		StepIndex:  1,
		TotalSteps: 4,
		StepTitle:  "Choose Export As from File menu with a very long title to test single line clamping",
		CanGoBack:  true,
	}
	lb.SetActiveSkill(&orig)
	orig.StepTitle = "MUTATED"
	if got := lb.ActiveSkill.Get().StepTitle; got == "MUTATED" {
		t.Fatal("SetActiveSkill MUST defensively copy SkillRunStatus")
	}

	wantH := liveBarCompactH + liveBarSkillGuideH
	if h := lb.DesiredHeight(); h != wantH {
		t.Fatalf("expected DesiredHeight=%d with ActiveSkill, got %d", wantH, h)
	}

	lb.SetTranscript("Hold on, click Export As.")
	wantBoth := liveBarCompactH + liveBarSkillGuideH + liveBarTranscriptH
	if h := lb.DesiredHeight(); h != wantBoth {
		t.Fatalf("expected DesiredHeight=%d with ActiveSkill+Transcript, got %d", wantBoth, h)
	}

	nextClicked := false
	stopClicked := false
	lb.OnSkillNextStep = func() { nextClicked = true }
	lb.OnSkillStop = func() { stopClicked = true }

	tt := mygoui.NewTester(func() { RenderLiveBar(lb) }, float32(liveBarWindowWidth), float32(wantBoth))
	defer tt.Close()
	tt.Frame()
	if err := tt.Click(skillsLabel(LangEN, "livebar_next_btn")); err != nil {
		t.Fatalf("failed to click LiveBar Next button: %v", err)
	}
	if err := tt.Click(skillsLabel(LangEN, "stop_guide_btn")); err != nil {
		t.Fatalf("failed to click LiveBar Stop Guide button: %v", err)
	}
	if !nextClicked || !stopClicked {
		t.Fatalf("expected LiveBar skill callbacks invoked: next=%v stop=%v", nextClicked, stopClicked)
	}

	// Clearing transcript and active skill MUST collapse DesiredHeight cleanly.
	lb.SetTranscript("")
	lb.SetActiveSkill(nil)
	if h := lb.DesiredHeight(); h != liveBarCompactH {
		t.Fatalf("expected collapsed DesiredHeight=%d, got %d", liveBarCompactH, h)
	}
}

func TestSkillsPanel_HashBoundDraftApprovalAndOverwriteConflict(t *testing.T) {
	mygoui.TakeTurn(t)
	st := NewSkillsPanelState(mygoui.NewSignal(LangEN), nil)
	draft := skills.RecordedSkillDraft{
		Name:        "hash-bound-draft",
		Description: "Initial description.",
		OS:          []string{"darwin", "windows", "linux"},
		TargetApp: skills.AppMatchRule{
			DisplayName:   "Sample App",
			TitlePatterns: []string{"Sample App"},
		},
		Steps: []skills.RecordedStepDraft{
			{
				ID:            "step-1",
				Title:         "Open Menu",
				Instruction:   "Click menu.",
				RelativeROI:   skills.RelativeROI{X: 0.1, Y: 0.1, Width: 0.2, Height: 0.1},
				VisualCueKind: skills.CueSpotlight,
				MinDeltaRatio: 0.02,
			},
			{
				ID:            "step-2",
				Title:         "Save Output",
				Instruction:   "Click save.",
				RelativeROI:   skills.RelativeROI{X: 0.3, Y: 0.2, Width: 0.2, Height: 0.1},
				VisualCueKind: skills.CueGhostCursor,
				MinDeltaRatio: 0.02,
			},
		},
		Unverified: true,
	}
	if err := st.FinishRecording(draft); err != nil {
		t.Fatalf("FinishRecording failed: %v", err)
	}
	initSnap := st.DraftSnapshot.Get()
	if initSnap == nil || st.DraftApproved.Get() || st.DraftApprovedHash.Get() != "" {
		t.Fatalf("expected initial snapshot with unchecked approval")
	}

	// Bind approval to initial snapshot hash.
	st.DraftApproved.Set(true)
	st.DraftApprovedHash.Set(initSnap.MarkdownSHA256)

	// Editing DraftName MUST immediately invalidate approval & rebuild snapshot hash.
	if err := st.SetDraftName("renamed-hash-draft"); err != nil {
		t.Fatalf("SetDraftName failed: %v", err)
	}
	if st.DraftApproved.Get() || st.DraftApprovedHash.Get() != "" {
		t.Fatal("editing DraftName MUST immediately clear DraftApproved and DraftApprovedHash")
	}
	renamedSnap := st.DraftSnapshot.Get()
	if renamedSnap == nil || renamedSnap.MarkdownSHA256 == initSnap.MarkdownSHA256 {
		t.Fatal("expected updated snapshot hash after rename")
	}

	// Mismatched hash MUST fail closed.
	st.DraftApproved.Set(true)
	st.DraftApprovedHash.Set(initSnap.MarkdownSHA256)
	tmpDir := t.TempDir()
	if _, err := st.ConfirmAndSaveApprovedDraft(tmpDir, false); !errors.Is(err, skills.ErrDraftApprovalMismatch) {
		t.Fatalf("expected ErrDraftApprovalMismatch for stale hash, got: %v", err)
	}

	// Re-approve, then toggle step 2 off -> MUST immediately reset approval and rebuild markdown.
	st.DraftApproved.Set(true)
	st.DraftApprovedHash.Set(renamedSnap.MarkdownSHA256)
	if err := st.SetDraftStepEnabled(1, false); err != nil {
		t.Fatalf("SetDraftStepEnabled(1, false) failed: %v", err)
	}
	if st.DraftApproved.Get() || st.DraftApprovedHash.Get() != "" {
		t.Fatal("toggling step checkbox MUST immediately clear approval")
	}
	if strings.Contains(st.DraftMarkdown.Get(), "Save Output") {
		t.Fatal("expected disabled step 2 excluded from rendered SKILL.md")
	}

	// Disabling the last remaining step MUST fail cleanly and clear snapshot/approval.
	if err := st.SetDraftStepEnabled(0, false); err == nil {
		t.Fatal("expected error when disabling all steps")
	}
	if st.DraftSnapshot.Get() != nil || st.DraftApproved.Get() {
		t.Fatal("expected nil DraftSnapshot and false approval when zero steps remain")
	}

	// Re-enable step 1, approve, save once (succeeds), then verify overwrite conflict flow.
	if err := st.SetDraftStepEnabled(0, true); err != nil {
		t.Fatalf("SetDraftStepEnabled(0, true) failed: %v", err)
	}
	finalSnap := st.DraftSnapshot.Get()
	st.DraftApproved.Set(true)
	st.DraftApprovedHash.Set(finalSnap.MarkdownSHA256)
	if _, err := st.ConfirmAndSaveApprovedDraft(tmpDir, false); err != nil {
		t.Fatalf("first save failed: %v", err)
	}

	// Second save without overwrite MUST return ErrSkillAlreadyExists and show Confirm Overwrite.
	if _, err := st.ConfirmAndSaveApprovedDraft(tmpDir, false); !errors.Is(err, skills.ErrSkillAlreadyExists) {
		t.Fatalf("expected ErrSkillAlreadyExists on second save, got: %v", err)
	}
	if !st.DraftNeedsOverwrite.Get() {
		t.Fatal("expected DraftNeedsOverwrite=true after ErrSkillAlreadyExists")
	}

	// Explicit overwrite MUST succeed and clear DraftNeedsOverwrite.
	if _, err := st.ConfirmAndSaveApprovedDraft(tmpDir, true); err != nil {
		t.Fatalf("explicit overwrite save failed: %v", err)
	}
	if st.DraftNeedsOverwrite.Get() {
		t.Fatal("expected DraftNeedsOverwrite=false after confirmed overwrite")
	}

	// Codex P2-5 regression: full rendered SKILL.md (even >900 bytes) MUST be rendered untruncated for review.
	longDraft := draft
	longDraft.Steps = append(longDraft.Steps,
		skills.RecordedStepDraft{ID: "step-3", Title: "Third Review Step", Instruction: strings.Repeat("Review every detail carefully. ", 12), RelativeROI: skills.RelativeROI{X: 0.1, Y: 0.2, Width: 0.2, Height: 0.1}, VisualCueKind: skills.CueSpotlight, MinDeltaRatio: 0.02},
		skills.RecordedStepDraft{ID: "step-4", Title: "Final Tail Sentinel", Instruction: "Confirm TAIL_SENTINEL_VISIBLE_TO_REVIEWER before saving.", RelativeROI: skills.RelativeROI{X: 0.2, Y: 0.3, Width: 0.2, Height: 0.1}, VisualCueKind: skills.CueStepCard, MinDeltaRatio: 0.02},
	)
	if err := st.FinishRecording(longDraft); err != nil {
		t.Fatalf("FinishRecording(longDraft) failed: %v", err)
	}
	if len(st.DraftMarkdown.Get()) <= 900 {
		t.Fatalf("expected longDraft markdown > 900 bytes, got %d", len(st.DraftMarkdown.Get()))
	}
	ttLong := mygoui.NewTester(func() { RenderSkillsPanel(st) }, 920, 760)
	ttLong.Frame()
	renderedLong := strings.Join(ttLong.Texts(), "\n")
	ttLong.Close()
	if !strings.Contains(renderedLong, "TAIL_SENTINEL_VISIBLE_TO_REVIEWER") {
		t.Fatalf("full SKILL.md tail MUST be visible in scrollable review preview (must not truncate at 900 bytes)")
	}
}

func TestSkillsPanel_DiscoverViewAndRemoteCallbacks(t *testing.T) {
	mygoui.TakeTurn(t)
	st := NewSkillsPanelState(mygoui.NewSignal(LangEN), nil)
	st.ActiveView.Set(SkillViewDiscover)

	refreshed := false
	var installedName string
	var installedOverwrite bool
	st.OnRefreshCatalog = func() { refreshed = true }
	st.OnInstallRemoteSkill = func(_ *skills.VerifiedCatalog, entry skills.RegistrySkillEntry, overwrite bool) {
		installedName = entry.Name
		installedOverwrite = overwrite
	}

	st.CatalogItems.Set(&RemoteCatalogSnapshot{
		ReleaseSeq: 12,
		Catalog:    &skills.VerifiedCatalog{},
		Items: []RemoteSkillItem{
			{
				Entry: skills.RegistrySkillEntry{
					Name:          "remote-alpha",
					Version:       "1.2.0",
					Description:   "Installable guide.",
					Author:        "Community",
					OS:            []string{"darwin"},
					Apps:          []string{"Figma"},
					ExecutionMode: skills.ExecModeGuideOnly,
					RiskCeiling:   skills.RiskL0,
				},
			},
			{
				Entry: skills.RegistrySkillEntry{
					Name:          "remote-beta",
					Version:       "2.0.0",
					Description:   "Updatable guide.",
					Author:        "Community",
					ExecutionMode: skills.ExecModeGuideOnly,
					RiskCeiling:   skills.RiskL0,
				},
				Installed:        true,
				InstalledVersion: "1.0.0",
				UpdateAvailable:  true,
			},
			{
				Entry: skills.RegistrySkillEntry{
					Name:        "remote-revoked",
					Version:     "0.9.0",
					Description: "Revoked skill.",
					Author:      "Community",
				},
				Revoked: true,
			},
		},
	})

	tt := mygoui.NewTester(func() { RenderSkillsPanel(st) }, 920, 760)
	defer tt.Close()
	tt.Frame()
	rendered := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(rendered, skillsLabel(LangEN, "discover_privacy_note")) {
		t.Fatal("expected transparent network privacy notice on Discover view")
	}
	if !strings.Contains(rendered, skillsLabel(LangEN, "discover_revoked_badge")) {
		t.Fatal("expected Revoked badge rendered on revoked catalog item")
	}

	if err := tt.Click(skillsLabel(LangEN, "discover_refresh_btn")); err != nil {
		t.Fatalf("failed to click Refresh Catalog: %v", err)
	}
	if !refreshed {
		t.Fatal("expected OnRefreshCatalog callback invoked")
	}
	if err := tt.Click(skillsLabel(LangEN, "discover_update_btn")); err != nil {
		t.Fatalf("failed to click Update button: %v", err)
	}
	if installedName != "remote-beta" || !installedOverwrite {
		t.Fatalf("expected Update on remote-beta with overwrite=true, got name=%q overwrite=%v", installedName, installedOverwrite)
	}
}
