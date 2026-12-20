package ui

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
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

// TestSkillsCatalogI18n_AllOfficialSkillsAndZHSearch verifies:
//  1. All 6 starter + 7 catalog official SKILL.md slugs are registered with non-empty 8-language Title/Description.
//  2. Non-Han locales (en, de, ko, es, fr) leak zero Han characters.
//  3. Chinese Skills UI displays localized Chinese titles/descriptions (no raw English long sentences)
//     and supports searching by Chinese title, English title, and slug.
func TestSkillsCatalogI18n_AllOfficialSkillsAndZHSearch(t *testing.T) {
	mygoui.TakeTurn(t)
	allLangs := AllConcreteLanguages()
	nonHanLangs := []Language{LangEN, LangDE, LangKO, LangES, LangFR}

	var diskSlugs []string
	for _, root := range []string{
		filepath.Join("..", "skills", "starter"),
		filepath.Join("..", "..", "catalog", "skills"),
	} {
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatalf("ReadDir(%s): %v", root, err)
		}
		for _, ent := range entries {
			if !ent.IsDir() {
				continue
			}
			if _, err := os.Stat(filepath.Join(root, ent.Name(), "SKILL.md")); err == nil {
				diskSlugs = append(diskSlugs, ent.Name())
			}
		}
	}
	if len(diskSlugs) != 13 {
		t.Fatalf("expected 13 official skills (6 starter + 7 catalog), found %d: %v", len(diskSlugs), diskSlugs)
	}
	for _, slug := range diskSlugs {
		entry, ok := officialSkillsCatalogI18n[slug]
		if !ok {
			t.Errorf("official skill %q missing from officialSkillsCatalogI18n", slug)
			continue
		}
		for _, lang := range allLangs {
			if strings.TrimSpace(entry.Title.pick(lang)) == "" {
				t.Errorf("officialSkillsCatalogI18n[%q].Title[%s] is empty", slug, lang)
			}
			if strings.TrimSpace(entry.Description.pick(lang)) == "" {
				t.Errorf("officialSkillsCatalogI18n[%q].Description[%s] is empty", slug, lang)
			}
		}
		for _, lang := range nonHanLangs {
			if containsHan(entry.Title.pick(lang)) {
				t.Errorf("officialSkillsCatalogI18n[%q].Title[%s] leaked Han: %q", slug, lang, entry.Title.pick(lang))
			}
			if containsHan(entry.Description.pick(lang)) {
				t.Errorf("officialSkillsCatalogI18n[%q].Description[%s] leaked Han: %q", slug, lang, entry.Description.pick(lang))
			}
		}
	}

	// Render installed starter skills in ZH: localized titles/descriptions, zero raw 4+ English word sentences.
	reg, err := skills.NewRegistry(skills.RegistryOptions{IncludeBuiltin: true})
	if err != nil {
		t.Fatalf("NewRegistry failed: %v", err)
	}
	st := NewSkillsPanelState(mygoui.NewSignal(LangZH), reg)
	tt := mygoui.NewTester(func() { RenderSkillsPanel(st) }, 920, 760)
	tt.Frame()
	texts := tt.Texts()
	tt.Close()

	joined := strings.Join(texts, "\n")
	if !strings.Contains(joined, "桌面技能") || strings.Contains(joined, "（Desktop Skills）") {
		t.Fatalf("expected clean ZH heading '桌面技能' without parenthetical English; got:\n%s", joined)
	}
	if !strings.Contains(joined, "Photoshop 导出透明 PNG") {
		t.Fatalf("expected localized ZH title for photoshop skill; got:\n%s", joined)
	}
	englishSentenceRe := regexp.MustCompile(`[A-Za-z]{2,}(\s+[A-Za-z]{2,}){3,}`)
	for _, txt := range texts {
		// Allow official app display name metadata ("Proxmox VE Web UI") while banning raw English prose.
		scrubbed := strings.ReplaceAll(txt, "Proxmox VE Web UI", "")
		if m := englishSentenceRe.FindString(scrubbed); m != "" {
			t.Errorf("RenderSkillsPanel(zh) leaked raw English sentence %q inside %q", m, txt)
		}
	}

	// Search must match Chinese localized title, English canonical title, and slug.
	for _, q := range []string{"导出透明", "Export Transparent", "photoshop-export-transparent-png"} {
		st.Query.Set(q)
		hits := st.FilteredItems()
		if len(hits) != 1 || hits[0].Name != "photoshop-export-transparent-png" {
			t.Errorf("search %q expected [photoshop-export-transparent-png], got %+v", q, hits)
		}
	}
	st.Query.Set("")
	// Unregistered custom skill falls back cleanly.
	title, desc, loc := localizedSkillDisplay(LangZH, "my-custom-workflow", "my-custom-workflow", "Custom workflow desc")
	if loc || title != "my-custom-workflow" || desc != "Custom workflow desc" {
		t.Fatalf("unexpected fallback for custom skill: title=%q desc=%q loc=%v", title, desc, loc)
	}

	// Verify Discover view also renders localized ZH copy for catalog skills.
	st.ActiveView.Set(SkillViewDiscover)
	st.CatalogItems.Set(&RemoteCatalogSnapshot{
		ReleaseSeq: 1,
		Items: []RemoteSkillItem{
			{
				Entry: skills.RegistrySkillEntry{
					Name:          "figma-auto-layout-export",
					Version:       "1.0.1",
					Description:   "Guides the user step-by-step in Figma to apply Auto Layout.",
					Author:        "divemakeup-official",
					OS:            []string{"darwin"},
					Apps:          []string{"Figma"},
					ExecutionMode: skills.ExecModeGuideOnly,
					RiskCeiling:   skills.RiskL0,
				},
			},
		},
	})
	ttDisc := mygoui.NewTester(func() { RenderSkillsPanel(st) }, 920, 760)
	ttDisc.Frame()
	discJoined := strings.Join(ttDisc.Texts(), "\n")
	ttDisc.Close()
	if !strings.Contains(discJoined, "Figma 自动布局与切图导出") {
		t.Fatalf("expected localized ZH title in Discover view; got:\n%s", discJoined)
	}
	if strings.Contains(discJoined, "Guides the user step-by-step") {
		t.Fatalf("Discover view (zh) leaked raw English catalog description; got:\n%s", discJoined)
	}

	// Non-official remote skill sharing an official slug MUST NOT receive official localized copy or search hits.
	spoofDesc := "Third-party community skill using the same slug."
	st.CatalogItems.Set(&RemoteCatalogSnapshot{
		ReleaseSeq: 2,
		Items: []RemoteSkillItem{
			{
				Entry: skills.RegistrySkillEntry{
					Name:          "figma-auto-layout-export",
					Version:       "1.0.0",
					Description:   spoofDesc,
					Author:        "community-author",
					OS:            []string{"darwin"},
					Apps:          []string{"Figma"},
					ExecutionMode: skills.ExecModeGuideOnly,
					RiskCeiling:   skills.RiskL0,
				},
			},
		},
	})
	st.Query.Set("自动布局")
	if hits := st.FilteredRemoteItems(); len(hits) != 0 {
		t.Fatalf("non-official remote skill must NOT match official localized search query, got %+v", hits)
	}
	st.Query.Set("Third-party community")
	if hits := st.FilteredRemoteItems(); len(hits) != 1 {
		t.Fatalf("non-official remote skill should match its raw description, got %+v", hits)
	}
	st.Query.Set("")
	ttSpoof := mygoui.NewTester(func() { RenderSkillsPanel(st) }, 920, 760)
	ttSpoof.Frame()
	spoofJoined := strings.Join(ttSpoof.Texts(), "\n")
	ttSpoof.Close()
	if strings.Contains(spoofJoined, "Figma 自动布局与切图导出") {
		t.Fatalf("non-official remote skill must NOT display official localized title; got:\n%s", spoofJoined)
	}
	if !strings.Contains(spoofJoined, spoofDesc) || !strings.Contains(spoofJoined, "figma-auto-layout-export") {
		t.Fatalf("expected raw non-official slug & description rendered; got:\n%s", spoofJoined)
	}
}

func TestSkillsPanel_UserOverrideSameSlugNotShadowedByOfficialDict(t *testing.T) {
	mygoui.TakeTurn(t)
	slug := "photoshop-export-transparent-png"
	customDesc := "My custom user workflow overriding the same slug."
	st := NewSkillsPanelState(mygoui.NewSignal(LangZH), nil)
	st.Items.Set(&SkillListSnapshot{
		Items: []SkillListItem{
			{
				Name:          slug,
				Description:   customDesc,
				ExecutionMode: skills.ExecModeGuideOnly,
				RiskCeiling:   skills.RiskL0,
				Trust:         skills.TrustUserLocal,
				Verified:      false,
				AppsSummary:   "Custom App",
				StepCount:     2,
			},
		},
	})
	st.SetActiveSession(&skills.StepSnapshot{
		SkillName:  slug,
		StepIndex:  0,
		TotalSteps: 2,
		Title:      "Step One",
	})

	// Search by official Chinese localized title must NOT match user override when raw fields differ.
	st.Query.Set("导出透明")
	if hits := st.FilteredItems(); len(hits) != 0 {
		t.Fatalf("expected user skill NOT matched by official Chinese dict query, got %+v", hits)
	}
	// Search by user's own description/slug MUST match.
	st.Query.Set("custom user workflow")
	if hits := st.FilteredItems(); len(hits) != 1 || hits[0].Name != slug {
		t.Fatalf("expected user skill matched by its own description, got %+v", hits)
	}
	st.Query.Set("")

	tt := mygoui.NewTester(func() { RenderSkillsPanel(st) }, 920, 760)
	defer tt.Close()
	tt.Frame()
	joined := strings.Join(tt.Texts(), "\n")
	if strings.Contains(joined, "Photoshop 导出透明 PNG") {
		t.Fatalf("TrustUserLocal skill with same slug MUST NOT be shadowed by official localized title; got:\n%s", joined)
	}
	if !strings.Contains(joined, slug) || !strings.Contains(joined, customDesc) {
		t.Fatalf("expected raw user slug and description rendered; got:\n%s", joined)
	}
}

// TestWave3A_NoChineseBinaryAndV071Dicts verifies zero isChinese* calls in Wave 3A files,
// complete 8-language coverage in v071I18nDict / sandboxTargetI18nDict / activatedRoleI18nDict,
// NavPracticeReplay consistency, and supplemental control.NewLocalizedIssue 8-language output.
func TestWave3A_NoChineseBinaryAndV071Dicts(t *testing.T) {
	allLangs := AllConcreteLanguages()
	nonHanLangs := []Language{LangEN, LangDE, LangKO, LangES, LangFR}

	fset := token.NewFileSet()
	for _, fname := range []string{"livebar.go", "quick_settings.go", "sandbox_window.go", "skills_panel.go"} {
		file, err := parser.ParseFile(fset, fname, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", fname, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if id, ok := call.Fun.(*ast.Ident); ok && strings.HasPrefix(id.Name, "isChinese") {
					t.Errorf("%s:%d still calls %s", fname, fset.Position(id.Pos()).Line, id.Name)
				}
			}
			if fname == "sandbox_window.go" || fname == "quick_settings.go" || fname == "livebar.go" {
				if bin, ok := n.(*ast.BinaryExpr); ok && (bin.Op == token.EQL || bin.Op == token.NEQ) {
					for _, side := range []ast.Expr{bin.X, bin.Y} {
						if id, ok := side.(*ast.Ident); ok && (id.Name == "LangZH" || id.Name == "LangZHTW") {
							t.Errorf("%s:%d has direct %s comparison", fname, fset.Position(id.Pos()).Line, id.Name)
						}
					}
				}
			}
			return true
		})
	}

	checkDict := func(name string, dict map[string]locale8) {
		for k, entry := range dict {
			for _, lang := range allLangs {
				val := entry.pick(lang)
				if strings.TrimSpace(val) == "" {
					t.Errorf("%s[%q][%s] is empty", name, k, lang)
				}
			}
			for _, lang := range nonHanLangs {
				val := entry.pick(lang)
				if containsHan(val) {
					t.Errorf("%s[%q][%s] leaked Han: %q", name, k, lang, val)
				}
			}
		}
	}
	checkDict("v071I18nDict", v071I18nDict)
	checkDict("sandboxTargetI18nDict", sandboxTargetI18nDict)

	for role, entry := range activatedRoleI18nDict {
		for _, lang := range allLangs {
			val := entry.pick(lang)
			if strings.TrimSpace(val) == "" {
				t.Errorf("activatedRoleI18nDict[%q][%s] is empty", role, lang)
			}
		}
		for _, lang := range nonHanLangs {
			if containsHan(entry.pick(lang)) {
				t.Errorf("activatedRoleI18nDict[%q][%s] leaked Han: %q", role, lang, entry.pick(lang))
			}
		}
	}

	for _, lang := range allLangs {
		if copyFor(lang).NavPracticeReplay == "" {
			t.Errorf("NavPracticeReplay empty for %s", lang)
		}
		if localizedBudgetSummary(lang, config.BudgetConfig{MaxSessionMinutes: 15, HardCostLimitUSD: 1.5}) == "" {
			t.Errorf("localizedBudgetSummary(cap) empty for %s", lang)
		}
		if localizedBudgetSummary(lang, config.BudgetConfig{MaxSessionMinutes: 15}) == "" {
			t.Errorf("localizedBudgetSummary(local) empty for %s", lang)
		}
		if localizedOnboardingVerifyStatus(lang, "connected", "OpenRouter", "", 120) == "" {
			t.Errorf("localizedOnboardingVerifyStatus(connected) empty for %s", lang)
		}
		if localizedElevationUIPIHint(lang) == "" {
			t.Errorf("localizedElevationUIPIHint empty for %s", lang)
		}
		if localizedPrefixAdvisory(lang, config.PrefixAdvisoryBailianCodingPlan) == "" {
			t.Errorf("localizedPrefixAdvisory empty for %s", lang)
		}
		if localizedActivatedRole(lang, config.RoleCodeRealtimeVoiceScreen) == "" {
			t.Errorf("localizedActivatedRole empty for %s", lang)
		}
		for _, code := range []control.IssueCode{control.IssueOfflineSandboxTextOnly, control.IssueCustomHTTPTextOnly} {
			iss := control.NewLocalizedIssue(code, time.Now())
			if strings.TrimSpace(iss.Title(string(lang))) == "" || strings.TrimSpace(iss.Summary(string(lang))) == "" {
				t.Errorf("NewLocalizedIssue(%s) empty for %s", code, lang)
			}
		}
	}
}
