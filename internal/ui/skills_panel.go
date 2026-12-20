package ui

import (
	"errors"
	"fmt"
	"runtime"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/skills"
)

const (
	SkillFilterAll       = "all"
	SkillFilterActiveApp = "active_app"
	SkillFilterBuiltin   = "builtin"
	SkillFilterUser      = "user"

	SkillViewInstalled = "installed"
	SkillViewDiscover  = "discover"
)

// SkillListItem is an immutable UI view model for one Desktop Skill card.
type SkillListItem struct {
	Name                  string
	Description           string
	ExecutionMode         skills.ExecutionMode
	RiskCeiling           skills.RiskCeiling
	Trust                 skills.TrustTier
	Verified              bool
	AppMatched            bool
	AppsSummary           string
	StepCount             int
	HasScriptsDir         bool
	StandardFallback      bool
	OriginRegistryVersion string
	OriginSkillSHA256     string
}

// SkillListSnapshot is an immutable pointer-comparable snapshot of discovered skills for MyGo Signals.
type SkillListSnapshot struct {
	Items []SkillListItem
}

// RemoteSkillItem is an immutable UI view model for one verified community catalog skill.
type RemoteSkillItem struct {
	Entry            skills.RegistrySkillEntry
	Installed        bool
	InstalledVersion string
	UpdateAvailable  bool
	Revoked          bool
}

// RemoteCatalogSnapshot is an immutable snapshot of a verified community catalog fetch for MyGo Signals.
type RemoteCatalogSnapshot struct {
	ReleaseSeq     uint64
	GeneratedAtUTC string
	Catalog        *skills.VerifiedCatalog
	Items          []RemoteSkillItem
}

// SkillRunStatus displays live progress for an active guided SkillSession.
type SkillRunStatus struct {
	SkillName             string
	Trust                 skills.TrustTier
	Verified              bool
	StepIndex             int
	TotalSteps            int
	StepTitle             string
	Instruction           string
	DowngradedToGuideOnly bool
	Completed             bool
	DryRun                bool
	CanGoBack             bool
	StandardFallback      bool
	LastAnchorSource      string
}

func isOfficialSkillTrust(trust skills.TrustTier, verified bool) bool {
	return trust == skills.TrustBuiltinVerified || (trust == skills.TrustRegistrySigned && verified)
}

func skillMatchesSearchPlain(slug, rawDesc, appsSummary, query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	hay := strings.ToLower(strings.Join([]string{slug, rawDesc, appsSummary}, " "))
	return strings.Contains(hay, q)
}

// SkillsPanelState holds reactive MyGo 1.0 Signals state for the standalone Desktop Skills,
// Record a Skill, and Community Catalog Discover panel.
// All Signal writes MUST happen on the owning UI thread via ui.Context.Post(...).
type SkillsPanelState struct {
	Lang          *ui.Signal[Language]
	ActiveView    *ui.Signal[string]
	Query         *ui.Signal[string]
	FilterMode    *ui.Signal[string]
	ActiveAppName *ui.Signal[string]
	Items         *ui.Signal[*SkillListSnapshot]
	SelectedName  *ui.Signal[string]
	ActiveSession *ui.Signal[*SkillRunStatus]

	// M1 Zero-Hook Record a Skill workflow signals with hash-bound immutable draft approval.
	Recording           *ui.Signal[bool]
	RecordedSteps       *ui.Signal[int]
	PrivacyGaps         *ui.Signal[int]
	Draft               *ui.Signal[*skills.RecordedSkillDraft]
	DraftSnapshot       *ui.Signal[*skills.ApprovedDraftSnapshot]
	DraftName           *ui.Signal[string]
	DraftDescription    *ui.Signal[string]
	DraftStepFlags      *ui.Signal[*[]bool]
	DraftMarkdown       *ui.Signal[string]
	DraftApproved       *ui.Signal[bool]
	DraftApprovedHash   *ui.Signal[string]
	DraftNeedsOverwrite *ui.Signal[bool]

	// Signed Community Catalog Discover view signals.
	CatalogLoading *ui.Signal[bool]
	CatalogError   *ui.Signal[string]
	CatalogItems   *ui.Signal[*RemoteCatalogSnapshot]
	InstallingName *ui.Signal[string]
	CatalogNotice  *ui.Signal[string]

	StatusText *ui.Signal[string]
	StatusTone *ui.Signal[statusTone]

	OnStartSkill         func(skillName string)
	OnStopSkill          func()
	OnPrevStep           func()
	OnNextStep           func()
	OnRedrawCue          func()
	OnStartRecord        func()
	OnMarkRecordStep     func()
	OnStopRecord         func()
	OnSaveDraft          func(draft skills.RecordedSkillDraft, approved bool) error
	OnSaveApprovedDraft  func(snap skills.ApprovedDraftSnapshot, approvedHash string, allowOverwrite bool) error
	OnDryRunVerify       func(skillName string)
	OnRefreshCatalog     func()
	OnInstallRemoteSkill func(catalog *skills.VerifiedCatalog, entry skills.RegistrySkillEntry, overwrite bool)
}

// NewSkillsPanelState constructs reactive state pre-populated from reg (if non-nil).
func NewSkillsPanelState(langSig *ui.Signal[Language], reg *skills.Registry) *SkillsPanelState {
	if langSig == nil {
		langSig = ui.NewSignal(LangEN)
	}
	st := &SkillsPanelState{
		Lang:                langSig,
		ActiveView:          ui.NewSignal(SkillViewInstalled),
		Query:               ui.NewSignal(""),
		FilterMode:          ui.NewSignal(SkillFilterAll),
		ActiveAppName:       ui.NewSignal(""),
		Items:               ui.NewSignal(&SkillListSnapshot{}),
		SelectedName:        ui.NewSignal(""),
		ActiveSession:       ui.NewSignal[*SkillRunStatus](nil),
		Recording:           ui.NewSignal(false),
		RecordedSteps:       ui.NewSignal(0),
		PrivacyGaps:         ui.NewSignal(0),
		Draft:               ui.NewSignal[*skills.RecordedSkillDraft](nil),
		DraftSnapshot:       ui.NewSignal[*skills.ApprovedDraftSnapshot](nil),
		DraftName:           ui.NewSignal(""),
		DraftDescription:    ui.NewSignal(""),
		DraftStepFlags:      ui.NewSignal[*[]bool](nil),
		DraftMarkdown:       ui.NewSignal(""),
		DraftApproved:       ui.NewSignal(false),
		DraftApprovedHash:   ui.NewSignal(""),
		DraftNeedsOverwrite: ui.NewSignal(false),
		CatalogLoading:      ui.NewSignal(false),
		CatalogError:        ui.NewSignal(""),
		CatalogItems:        ui.NewSignal[*RemoteCatalogSnapshot](nil),
		InstallingName:      ui.NewSignal(""),
		CatalogNotice:       ui.NewSignal(""),
		StatusText:          ui.NewSignal(""),
		StatusTone:          ui.NewSignal(toneNeutral),
	}
	if reg != nil {
		st.RefreshFromRegistry(reg, runtime.GOOS, domain.WindowIdentity{})
	}
	return st
}

// RefreshFromRegistry updates the UI item list from reg against the active window context.
func (st *SkillsPanelState) RefreshFromRegistry(reg *skills.Registry, goos string, activeWin domain.WindowIdentity) {
	if st == nil || reg == nil {
		return
	}
	docs := reg.List()
	items := make([]SkillListItem, 0, len(docs))
	hasWin := strings.TrimSpace(activeWin.AppID) != "" || strings.TrimSpace(activeWin.Title) != ""
	for _, doc := range docs {
		var appNames []string
		for _, a := range doc.Desktop.Apps {
			appNames = append(appNames, a.DisplayName)
		}
		matched := hasWin && skills.MatchesOS(doc, goos) && skills.MatchesAnyApp(doc.Desktop.Apps, activeWin)
		localSt, _ := reg.LocalVerificationState(doc.Name)
		items = append(items, SkillListItem{
			Name:                  doc.Name,
			Description:           doc.Description,
			ExecutionMode:         doc.Desktop.ExecutionMode,
			RiskCeiling:           doc.Desktop.RiskCeiling,
			Trust:                 doc.Trust,
			Verified:              !doc.Unverified,
			AppMatched:            matched,
			AppsSummary:           strings.Join(appNames, ", "),
			StepCount:             len(doc.Desktop.Steps),
			HasScriptsDir:         doc.HasScriptsDir,
			StandardFallback:      doc.IsStandardFallback(),
			OriginRegistryVersion: localSt.OriginRegistryVersion,
			OriginSkillSHA256:     localSt.OriginSkillSHA256,
		})
	}
	st.ActiveAppName.Set(strings.TrimSpace(activeWin.AppID))
	st.Items.Set(&SkillListSnapshot{Items: items})
}

// FilteredItems applies the active FilterMode and search Query deterministically.
func (st *SkillsPanelState) FilteredItems() []SkillListItem {
	if st == nil {
		return nil
	}
	snap := st.Items.Get()
	if snap == nil {
		return nil
	}
	all := snap.Items
	mode := st.FilterMode.Get()
	q := strings.TrimSpace(st.Query.Get())
	lang := LangEN
	if st.Lang != nil {
		lang = st.Lang.Get()
	}

	out := make([]SkillListItem, 0, len(all))
	for _, item := range all {
		switch mode {
		case SkillFilterActiveApp:
			if !item.AppMatched {
				continue
			}
		case SkillFilterBuiltin:
			if item.Trust != skills.TrustBuiltinVerified {
				continue
			}
		case SkillFilterUser:
			if item.Trust != skills.TrustUserLocal {
				continue
			}
		}
		if q != "" {
			if isOfficialSkillTrust(item.Trust, item.Verified) {
				if !skillMatchesSearch(lang, item.Name, item.Description, item.AppsSummary, q) {
					continue
				}
			} else if !skillMatchesSearchPlain(item.Name, item.Description, item.AppsSummary, q) {
				continue
			}
		}
		out = append(out, item)
	}
	return out
}

// FilteredRemoteItems applies the shared search Query to the verified Community Catalog snapshot.
func (st *SkillsPanelState) FilteredRemoteItems() []RemoteSkillItem {
	if st == nil || st.CatalogItems == nil {
		return nil
	}
	snap := st.CatalogItems.Get()
	if snap == nil {
		return nil
	}
	q := strings.TrimSpace(st.Query.Get())
	lang := LangEN
	if st.Lang != nil {
		lang = st.Lang.Get()
	}
	out := make([]RemoteSkillItem, 0, len(snap.Items))
	for _, it := range snap.Items {
		if q != "" {
			meta := it.Entry.Author + " " + strings.Join(it.Entry.Apps, " ")
			if isOfficialRemoteSkillAuthor(it.Entry.Author) {
				if !skillMatchesSearch(lang, it.Entry.Name, it.Entry.Description, meta, q) {
					continue
				}
			} else if !skillMatchesSearchPlain(it.Entry.Name, it.Entry.Description, meta, q) {
				continue
			}
		}
		out = append(out, it)
	}
	return out
}

func (st *SkillsPanelState) clearDraftState() {
	st.Draft.Set(nil)
	st.DraftSnapshot.Set(nil)
	st.DraftName.Set("")
	st.DraftDescription.Set("")
	st.DraftStepFlags.Set(nil)
	st.DraftMarkdown.Set("")
	st.DraftApproved.Set(false)
	st.DraftApprovedHash.Set("")
	st.DraftNeedsOverwrite.Set(false)
}

func (st *SkillsPanelState) resetDraftApproval() {
	st.DraftApproved.Set(false)
	st.DraftApprovedHash.Set("")
	st.DraftNeedsOverwrite.Set(false)
}

// BeginRecording transitions the panel into live M1 read-only recording state.
func (st *SkillsPanelState) BeginRecording() {
	if st == nil {
		return
	}
	st.clearDraftState()
	st.RecordedSteps.Set(0)
	st.PrivacyGaps.Set(0)
	st.Recording.Set(true)
	st.StatusText.Set("")
	st.StatusTone.Set(toneAccent)
}

// FinishRecording loads the coalesced, scrubbed recorded draft into the human-review diff card
// and computes its initial immutable hash-bound snapshot with approval unchecked.
func (st *SkillsPanelState) FinishRecording(draft skills.RecordedSkillDraft) error {
	if st == nil {
		return nil
	}
	st.Recording.Set(false)
	st.RecordedSteps.Set(len(draft.Steps))
	st.PrivacyGaps.Set(draft.PrivacyReport.DroppedSensitiveFrames)
	snap, err := skills.BuildApprovedDraftSnapshot(draft)
	if err != nil {
		st.StatusTone.Set(toneDanger)
		st.StatusText.Set(err.Error())
		return err
	}
	cp := draft
	cp.Steps = append([]skills.RecordedStepDraft(nil), draft.Steps...)
	flags := make([]bool, len(cp.Steps))
	for i, step := range cp.Steps {
		flags[i] = !step.CollapsedDetour
	}
	// Reset Draft before syncing fields so mounted Watchers never double-rebuild during load.
	st.Draft.Set(nil)
	st.DraftSnapshot.Set(&snap)
	st.DraftName.Set(snap.Draft.Name)
	st.DraftDescription.Set(snap.Draft.Description)
	st.DraftStepFlags.Set(&flags)
	st.DraftMarkdown.Set(string(snap.MarkdownBytes))
	st.resetDraftApproval() // Human review checkbox ALWAYS starts unchecked (fail-closed)!
	st.Draft.Set(&cp)
	return nil
}

// SetDraftName updates DraftName and immediately rebuilds the snapshot, invalidating prior approval.
func (st *SkillsPanelState) SetDraftName(name string) error {
	if st == nil {
		return nil
	}
	st.DraftName.Set(name)
	return st.RebuildDraftSnapshot()
}

// SetDraftDescription updates DraftDescription and immediately rebuilds the snapshot, invalidating prior approval.
func (st *SkillsPanelState) SetDraftDescription(desc string) error {
	if st == nil {
		return nil
	}
	st.DraftDescription.Set(desc)
	return st.RebuildDraftSnapshot()
}

// SetDraftStepEnabled toggles a recorded step and immediately rebuilds the snapshot, invalidating prior approval.
func (st *SkillsPanelState) SetDraftStepEnabled(idx int, enabled bool) error {
	if st == nil {
		return nil
	}
	base := st.Draft.Get()
	if base == nil || idx < 0 || idx >= len(base.Steps) {
		return nil
	}
	var next []bool
	if cur := st.DraftStepFlags.Get(); cur != nil && len(*cur) == len(base.Steps) {
		next = append([]bool(nil), (*cur)...)
	} else {
		next = make([]bool, len(base.Steps))
		for i, step := range base.Steps {
			next[i] = !step.CollapsedDetour
		}
	}
	next[idx] = enabled
	st.DraftStepFlags.Set(&next)
	return st.RebuildDraftSnapshot()
}

// RebuildDraftSnapshot rebuilds the immutable ApprovedDraftSnapshot from the edited DraftName,
// DraftDescription, and DraftStepFlags, and UNCONDITIONALLY resets any prior approval (Codex #12).
func (st *SkillsPanelState) RebuildDraftSnapshot() error {
	if st == nil {
		return nil
	}
	// Fail-closed: ANY edit unconditionally invalidates previous human approval & overwrite confirmation.
	st.resetDraftApproval()

	base := st.Draft.Get()
	if base == nil {
		st.DraftSnapshot.Set(nil)
		st.DraftMarkdown.Set("")
		return nil
	}

	edited := *base
	edited.OS = append([]string(nil), base.OS...)
	edited.TargetApp.BundleIDs = append([]string(nil), base.TargetApp.BundleIDs...)
	edited.TargetApp.Executables = append([]string(nil), base.TargetApp.Executables...)
	edited.TargetApp.WMClasses = append([]string(nil), base.TargetApp.WMClasses...)
	edited.TargetApp.TitlePatterns = append([]string(nil), base.TargetApp.TitlePatterns...)
	edited.Steps = append([]skills.RecordedStepDraft(nil), base.Steps...)

	edited.Name = strings.TrimSpace(st.DraftName.Get())
	edited.Description = strings.TrimSpace(st.DraftDescription.Get())

	activeCount := 0
	flagsPtr := st.DraftStepFlags.Get()
	for i := range edited.Steps {
		enabled := !edited.Steps[i].CollapsedDetour
		if flagsPtr != nil && i < len(*flagsPtr) {
			enabled = (*flagsPtr)[i]
		}
		edited.Steps[i].CollapsedDetour = !enabled
		if enabled {
			activeCount++
		}
	}
	lang := st.Lang.Get()
	if activeCount == 0 {
		st.DraftSnapshot.Set(nil)
		st.DraftMarkdown.Set("")
		st.StatusTone.Set(toneWarn)
		st.StatusText.Set(skillsLabel(lang, "err_draft_no_steps"))
		return fmt.Errorf("%w: zero active steps", skills.ErrInvalidSkill)
	}

	snap, err := skills.BuildApprovedDraftSnapshot(edited)
	if err != nil {
		st.DraftSnapshot.Set(nil)
		st.DraftMarkdown.Set("")
		st.StatusTone.Set(toneWarn)
		st.StatusText.Set(err.Error())
		return err
	}
	st.DraftSnapshot.Set(&snap)
	st.DraftMarkdown.Set(string(snap.MarkdownBytes))
	st.StatusText.Set("")
	return nil
}

// ConfirmAndSaveApprovedDraft enforces hash-bound human review approval before persisting the
// immutable ApprovedDraftSnapshot bytes. Returns skills.ErrSkillAlreadyExists and sets
// DraftNeedsOverwrite=true when a skill with the same name already exists and allowOverwrite==false.
func (st *SkillsPanelState) ConfirmAndSaveApprovedDraft(skillsRootDir string, allowOverwrite bool) (string, error) {
	if st == nil {
		return "", skills.ErrHumanApprovalRequired
	}
	lang := st.Lang.Get()
	if !st.DraftApproved.Get() {
		st.StatusTone.Set(toneWarn)
		st.StatusText.Set(skillsLabel(lang, "err_approval_required"))
		return "", skills.ErrHumanApprovalRequired
	}
	snap := st.DraftSnapshot.Get()
	if snap == nil {
		st.resetDraftApproval()
		st.StatusTone.Set(toneWarn)
		st.StatusText.Set(skillsLabel(lang, "err_draft_mismatch"))
		return "", skills.ErrDraftApprovalMismatch
	}
	// Detect un-rebuilt edits made directly to DraftName/DraftDescription signals in headless callers.
	if strings.TrimSpace(st.DraftName.Get()) != snap.Draft.Name ||
		strings.TrimSpace(st.DraftDescription.Get()) != snap.Draft.Description {
		_ = st.RebuildDraftSnapshot()
		st.StatusTone.Set(toneWarn)
		st.StatusText.Set(skillsLabel(lang, "err_draft_mismatch"))
		return "", skills.ErrDraftApprovalMismatch
	}
	approvedHash := strings.TrimSpace(st.DraftApprovedHash.Get())
	if approvedHash == "" || !strings.EqualFold(approvedHash, snap.MarkdownSHA256) {
		st.resetDraftApproval()
		st.StatusTone.Set(toneWarn)
		st.StatusText.Set(skillsLabel(lang, "err_draft_mismatch"))
		return "", skills.ErrDraftApprovalMismatch
	}

	var savedPath string
	var err error
	if st.OnSaveApprovedDraft != nil {
		err = st.OnSaveApprovedDraft(*snap, approvedHash, allowOverwrite)
	} else if st.OnSaveDraft != nil {
		err = st.OnSaveDraft(snap.Draft, true)
	} else {
		savedPath, err = skills.SaveApprovedRecordedSkill(skillsRootDir, *snap, approvedHash, allowOverwrite)
	}
	if err != nil {
		if errors.Is(err, skills.ErrSkillAlreadyExists) {
			st.DraftNeedsOverwrite.Set(true)
			st.StatusTone.Set(toneWarn)
			st.StatusText.Set(skillsLabel(lang, "err_draft_exists"))
			return "", err
		}
		if errors.Is(err, skills.ErrDraftApprovalMismatch) {
			st.resetDraftApproval()
			st.StatusTone.Set(toneWarn)
			st.StatusText.Set(skillsLabel(lang, "err_draft_mismatch"))
			return "", err
		}
		st.StatusTone.Set(toneDanger)
		st.StatusText.Set(err.Error())
		return "", err
	}
	st.DraftNeedsOverwrite.Set(false)
	st.StatusTone.Set(toneOK)
	st.StatusText.Set(skillsLabel(lang, "status_saved"))
	return savedPath, nil
}

// ConfirmAndSaveDraft preserves backward compatibility with existing callers and tests while
// routing through ConfirmAndSaveApprovedDraft.
func (st *SkillsPanelState) ConfirmAndSaveDraft(skillsRootDir string) (string, error) {
	if st == nil {
		return "", skills.ErrHumanApprovalRequired
	}
	if !st.DraftApproved.Get() {
		lang := st.Lang.Get()
		st.StatusTone.Set(toneWarn)
		st.StatusText.Set(skillsLabel(lang, "err_approval_required"))
		return "", skills.ErrHumanApprovalRequired
	}
	if snap := st.DraftSnapshot.Get(); snap != nil && strings.TrimSpace(st.DraftApprovedHash.Get()) == "" {
		// Legacy programmatic tests set DraftApproved=true directly without clicking the UI checkbox.
		if strings.TrimSpace(st.DraftName.Get()) == snap.Draft.Name &&
			strings.TrimSpace(st.DraftDescription.Get()) == snap.Draft.Description {
			st.DraftApprovedHash.Set(snap.MarkdownSHA256)
		}
	}
	return st.ConfirmAndSaveApprovedDraft(skillsRootDir, false)
}

// SetActiveSession updates the live guided walkthrough banner from a SkillSession snapshot.
func (st *SkillsPanelState) SetActiveSession(snap *skills.StepSnapshot) {
	if st == nil {
		return
	}
	if snap == nil || snap.Aborted {
		st.ActiveSession.Set(nil)
		return
	}
	var trust skills.TrustTier
	var verified bool
	if st.Items != nil {
		if listSnap := st.Items.Peek(); listSnap != nil {
			for _, it := range listSnap.Items {
				if it.Name == snap.SkillName {
					trust = it.Trust
					verified = it.Verified
					break
				}
			}
		}
	}
	st.ActiveSession.Set(&SkillRunStatus{
		SkillName:             snap.SkillName,
		Trust:                 trust,
		Verified:              verified,
		StepIndex:             snap.StepIndex,
		TotalSteps:            snap.TotalSteps,
		StepTitle:             snap.Title,
		Instruction:           snap.Instruction,
		DowngradedToGuideOnly: snap.DowngradedToGuideOnly,
		Completed:             snap.Completed,
		CanGoBack:             snap.CanGoBack,
		StandardFallback:      snap.StandardFallback,
	})
}

// SetActiveSessionStatus sets a defensively copied SkillRunStatus on the Settings Skills panel.
func (st *SkillsPanelState) SetActiveSessionStatus(run *SkillRunStatus) {
	if st == nil {
		return
	}
	if run == nil {
		st.ActiveSession.Set(nil)
		return
	}
	cp := *run
	st.ActiveSession.Set(&cp)
}

var styleSkillsSectionHeading = s.Of(
	s.FontSize(18),
	s.FontWeight(s.Semibold),
	s.TextColor(tokInkPrimary),
	s.LetterSpacing(-0.3),
)

// RenderSkillsPanel renders Dive Makeup's standalone Glacier Ceramic Desktop Skills, Record a Skill,
// and Community Catalog Discover view.
func RenderSkillsPanel(st *SkillsPanelState) {
	if st == nil {
		return
	}
	langFn := func() Language { return st.Lang.Get() }

	// Watch draft text edits once per panel mount so ANY edit to DraftName or DraftDescription
	// immediately rebuilds the immutable snapshot and invalidates prior approval (Codex #12).
	ui.Watch(st.DraftName.Get, func(next, prev string) {
		if st.Draft.Get() == nil || next == prev {
			return
		}
		if snap := st.DraftSnapshot.Get(); snap != nil && strings.TrimSpace(next) == snap.Draft.Name {
			return
		}
		_ = st.RebuildDraftSnapshot()
	})
	ui.Watch(st.DraftDescription.Get, func(next, prev string) {
		if st.Draft.Get() == nil || next == prev {
			return
		}
		if snap := st.DraftSnapshot.Get(); snap != nil && strings.TrimSpace(next) == snap.Draft.Description {
			return
		}
		_ = st.RebuildDraftSnapshot()
	})

	ui.Column().Style(
		s.Width(s.Fill),
		s.Gap(16),
		s.Padding(s.Pad(4, 2)),
	).Children(func() {
		// 1. Header row with title + Record a Skill CTA.
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
				ui.Text(func() string {
					return skillsLabel(langFn(), "page_title")
				}).Style(styleSkillsSectionHeading)
				ui.Text(func() string {
					return skillsLabel(langFn(), "page_subtitle")
				}).Style(styleBodySub)
			})

			ui.Dynamic(func() {
				rec := st.Recording.Get()
				lang := langFn()
				if rec {
					lbl := skillsLabel(lang, "record_stop_btn")
					ui.Row().Style(styleDangerPillBtn, s.NoShrink(true)).Label(lbl).OnClick(func() {
						st.Recording.Set(false)
						if st.OnStopRecord != nil {
							st.OnStopRecord()
						}
					}).Children(func() {
						ui.Text(lbl).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(tokStatusDangerFg), s.NoWrap(true))
					})
				} else {
					lbl := skillsLabel(lang, "record_start_btn")
					ui.Row().Style(stylePrimaryPillBtn, s.NoShrink(true)).Label(lbl).OnClick(func() {
						if st.OnStartRecord == nil {
							st.StatusTone.Set(toneWarn)
							st.StatusText.Set(skillsLabel(lang, "err_record_unavailable"))
							return
						}
						st.BeginRecording()
						st.OnStartRecord()
					}).Children(func() {
						ui.Text(lbl).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
					})
				}
			})
		})

		// 1b. Top dual-view switch: Installed | Community Catalog.
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			views := []struct {
				id  string
				key string
			}{
				{SkillViewInstalled, "view_installed"},
				{SkillViewDiscover, "view_discover"},
			}
			for _, v := range views {
				vID := v.id
				vKey := v.key
				ui.Dynamic(func() {
					active := st.ActiveView.Get() == vID
					lbl := skillsLabel(langFn(), vKey)
					btnSt := styleGhostPillBtn
					txtCol := tokInkSecondary
					if active {
						btnSt = stylePrimaryPillBtn
						txtCol = s.Hex("#FFFFFF")
					}
					ui.Row().Style(btnSt, s.NoShrink(true)).Label(lbl).OnClick(func() {
						st.ActiveView.Set(vID)
					}).Children(func() {
						ui.Text(lbl).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(txtCol), s.NoWrap(true))
					})
				})
			}
		})

		// 2. Live status message banner (if any).
		ui.Dynamic(func() {
			msg := strings.TrimSpace(st.StatusText.Get())
			if msg == "" {
				return
			}
			tone := st.StatusTone.Get()
			renderStatusPill(func() string { return msg }, func() statusTone { return tone })
		})

		// 3. Active guided SkillSession banner (shown whenever a guide or dry-run is running).
		ui.Dynamic(func() {
			run := st.ActiveSession.Get()
			if run == nil {
				return
			}
			lang := langFn()
			stepNum := run.StepIndex + 1
			if run.TotalSteps > 0 && stepNum > run.TotalSteps {
				stepNum = run.TotalSteps
			}
			ui.Column().Style(styleCard).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
					activeTitle := run.SkillName
					trust, verified := run.Trust, run.Verified
					if trust == "" && st.Items != nil {
						if listSnap := st.Items.Peek(); listSnap != nil {
							for _, it := range listSnap.Items {
								if it.Name == run.SkillName {
									trust = it.Trust
									verified = it.Verified
									break
								}
							}
						}
					}
					if isOfficialSkillTrust(trust, verified) {
						activeTitle, _, _ = localizedSkillDisplay(lang, run.SkillName, run.SkillName, "")
					}
					ui.Text(fmt.Sprintf(skillsLabel(lang, "active_session_fmt"), activeTitle, stepNum, run.TotalSteps)).Style(styleBodyLabel, s.Grow(1))
					if run.LastAnchorSource != "" {
						ui.Text(fmt.Sprintf(skillsLabel(lang, "anchor_source_fmt"), run.LastAnchorSource)).Style(styleMutedCaption, s.NoShrink(true))
					}
				})

				if run.DryRun || run.DowngradedToGuideOnly || run.StandardFallback {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
						if run.DryRun {
							renderStatusPill(func() string { return skillsLabel(lang, "badge_dryrun") }, func() statusTone { return toneAccent })
						}
						if run.DowngradedToGuideOnly {
							renderStatusPill(func() string { return skillsLabel(lang, "badge_downgraded") }, func() statusTone { return toneWarn })
						}
						if run.StandardFallback {
							renderStatusPill(func() string { return skillsLabel(lang, "badge_standard_fallback") }, func() statusTone { return toneNeutral })
						}
					})
				}

				if run.StepTitle != "" {
					ui.Text(run.StepTitle).Style(styleBodyLabel)
				}
				if run.Instruction != "" {
					ui.Text(run.Instruction).Style(styleBodySub)
				}

				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
					if run.CanGoBack {
						prevLbl := skillsLabel(lang, "prev_step_btn")
						ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(prevLbl).OnClick(func() {
							if st.OnPrevStep != nil {
								st.OnPrevStep()
							}
						}).Children(func() {
							ui.Text(prevLbl).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
						})
					}

					if !run.StandardFallback {
						redrawLbl := skillsLabel(lang, "redraw_cue_btn")
						ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(redrawLbl).OnClick(func() {
							if st.OnRedrawCue != nil {
								st.OnRedrawCue()
							}
						}).Children(func() {
							ui.Text(redrawLbl).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
						})
					}

					nextLbl := skillsLabel(lang, "next_step_btn")
					ui.Row().Style(stylePrimaryPillBtn, s.NoShrink(true)).Label(nextLbl).OnClick(func() {
						if st.OnNextStep != nil {
							st.OnNextStep()
						}
					}).Children(func() {
						ui.Text(nextLbl).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
					})

					ui.Spacer()

					stopLbl := skillsLabel(lang, "stop_guide_btn")
					ui.Row().Style(styleDangerPillBtn, s.NoShrink(true)).Label(stopLbl).OnClick(func() {
						st.ActiveSession.Set(nil)
						if st.OnStopSkill != nil {
							st.OnStopSkill()
						}
					}).Children(func() {
						ui.Text(stopLbl).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(tokStatusDangerFg), s.NoWrap(true))
					})
				})
			})
		})

		// 4. Live M1 Zero-Hook Recording indicator card.
		ui.Dynamic(func() {
			if !st.Recording.Get() {
				return
			}
			lang := langFn()
			steps := st.RecordedSteps.Get()
			gaps := st.PrivacyGaps.Get()
			ui.Column().Style(styleCard).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
					renderStatusPill(func() string { return skillsLabel(lang, "recording_live_badge") }, func() statusTone { return toneAccent })
					ui.Spacer()
					markLbl := skillsLabel(lang, "record_mark_step_btn")
					ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(markLbl).OnClick(func() {
						if st.OnMarkRecordStep != nil {
							st.OnMarkRecordStep()
						}
					}).Children(func() {
						ui.Text(markLbl).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
					})
				})
				ui.Text(fmt.Sprintf(skillsLabel(lang, "recording_privacy_stats"), steps, gaps)).Style(styleBodySub)
			})
		})

		// 5. Recorded Draft Human-Review & Hash-Bound Diff Preview card.
		ui.Dynamic(func() {
			draft := st.Draft.Get()
			if draft == nil {
				return
			}
			lang := langFn()
			md := st.DraftMarkdown.Get()
			approved := st.DraftApproved.Get()
			needsOverwrite := st.DraftNeedsOverwrite.Get()
			flagsPtr := st.DraftStepFlags.Get()
			ui.Column().Style(styleCard).Children(func() {
				ui.Text(skillsLabel(lang, "draft_review_title")).Style(styleSectionTitle)
				ui.Text(fmt.Sprintf(skillsLabel(lang, "recording_privacy_stats"), len(draft.Steps), draft.PrivacyReport.DroppedSensitiveFrames)).Style(styleMutedCaption)

				// Editable skill slug & description (any change resets approval via Watch -> RebuildDraftSnapshot).
				ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
						ui.Text(skillsLabel(lang, "draft_name_label")).Style(styleMutedCaption)
						ui.Box().Style(
							s.Width(s.Fill),
							s.Padding(s.Pad(6, 10)),
							s.Radius(8),
							s.Background(tokSurface),
							s.BorderWidth(1),
							s.BorderColor(tokBorder),
						).Children(func() {
							ui.TextInput(st.DraftName).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(tokInkPrimary))
						})
					})
					ui.Column().Style(s.Grow(2), s.Gap(4)).Children(func() {
						ui.Text(skillsLabel(lang, "draft_desc_label")).Style(styleMutedCaption)
						ui.Box().Style(
							s.Width(s.Fill),
							s.Padding(s.Pad(6, 10)),
							s.Radius(8),
							s.Background(tokSurface),
							s.BorderWidth(1),
							s.BorderColor(tokBorder),
						).Children(func() {
							ui.TextInput(st.DraftDescription).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(tokInkPrimary))
						})
					})
				})

				// Step inclusion checkboxes (toggling any step resets approval immediately).
				if len(draft.Steps) > 0 {
					ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
						ui.Text(skillsLabel(lang, "draft_steps_label")).Style(styleMutedCaption)
						for i, step := range draft.Steps {
							idx := i
							stepTitle := step.Title
							enabled := !step.CollapsedDetour
							if flagsPtr != nil && idx < len(*flagsPtr) {
								enabled = (*flagsPtr)[idx]
							}
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Cursor(s.CursorPointer)).Label(stepTitle).OnClick(func() {
								_ = st.SetDraftStepEnabled(idx, !enabled)
							}).Children(func() {
								bCol := tokBorder
								bgCol := tokSurface
								if enabled {
									bCol = tokAccent
									bgCol = tokAccent
								}
								ui.Box().Style(
									s.Width(16), s.Height(16), s.Radius(4),
									s.BorderWidth(1),
									s.BorderColor(bCol),
									s.Background(bgCol),
								)
								ui.Text(fmt.Sprintf("%d. %s", idx+1, stepTitle)).Style(s.FontSize(12), s.TextColor(tokInkSecondary), s.Grow(1), s.MaxLines(1))
							})
						}
					})
				}

				// Full read-only SKILL.md preview inside a bounded scrollable viewport so the reviewer
				// can inspect 100% of the exact bytes bound by DraftApprovedHash (Codex P2-5).
				ui.ScrollView().Style(
					s.Width(s.Fill),
					s.MaxHeight(260),
					s.Padding(s.Pad(12, 14)),
					s.Radius(10),
					s.Background(tokSurfaceSubtle),
					s.BorderWidth(1),
					s.BorderColor(tokBorder),
				).Children(func() {
					ui.Text(md).Style(s.FontSize(12), s.TextColor(tokInkSecondary))
				})

				// Explicit hash-bound human review confirmation toggle.
				approveLbl := skillsLabel(lang, "draft_approve_toggle")
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Cursor(s.CursorPointer)).Label(approveLbl).OnClick(func() {
					snap := st.DraftSnapshot.Get()
					if snap == nil {
						st.resetDraftApproval()
						st.StatusTone.Set(toneWarn)
						st.StatusText.Set(skillsLabel(lang, "err_draft_no_steps"))
						return
					}
					next := !st.DraftApproved.Get()
					if next {
						st.DraftApproved.Set(true)
						st.DraftApprovedHash.Set(snap.MarkdownSHA256)
					} else {
						st.resetDraftApproval()
					}
				}).Children(func() {
					ui.Box().Style(
						s.Width(18), s.Height(18), s.Radius(5),
						s.BorderWidth(1),
						s.BorderColor(func() s.Color {
							if st.DraftApproved.Get() {
								return tokAccent
							}
							return tokBorder
						}),
						s.Background(func() s.Color {
							if st.DraftApproved.Get() {
								return tokAccent
							}
							return tokSurface
						}),
					)
					ui.Text(approveLbl).Style(styleBodyLabel)
				})

				// Save / Confirm Overwrite / Dry-Run / Discard actions.
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
					saveLbl := skillsLabel(lang, "draft_save_btn")
					btnStyle := stylePrimaryPillBtn
					if !approved {
						btnStyle = styleGhostPillBtn
					}
					ui.Row().Style(btnStyle).Label(saveLbl).OnClick(func() {
						_, _ = st.ConfirmAndSaveApprovedDraft("", false)
					}).Children(func() {
						col := s.Hex("#FFFFFF")
						if !approved {
							col = tokInkMuted
						}
						ui.Text(saveLbl).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(col), s.NoWrap(true))
					})

					if needsOverwrite {
						owLbl := skillsLabel(lang, "draft_overwrite_btn")
						ui.Row().Style(styleDangerPillBtn).Label(owLbl).OnClick(func() {
							_, _ = st.ConfirmAndSaveApprovedDraft("", true)
						}).Children(func() {
							ui.Text(owLbl).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(tokStatusDangerFg), s.NoWrap(true))
						})
					}

					dryLbl := skillsLabel(lang, "draft_dryrun_btn")
					ui.Row().Style(styleGhostPillBtn).Label(dryLbl).OnClick(func() {
						if st.OnDryRunVerify == nil {
							st.StatusTone.Set(toneWarn)
							st.StatusText.Set(skillsLabel(lang, "err_skill_unavailable"))
							return
						}
						targetName := strings.TrimSpace(st.DraftName.Get())
						if targetName == "" {
							targetName = draft.Name
						}
						st.OnDryRunVerify(targetName)
					}).Children(func() {
						ui.Text(dryLbl).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
					})

					discLbl := skillsLabel(lang, "draft_discard_btn")
					ui.Row().Style(styleTextLinkBtn).Label(discLbl).OnClick(func() {
						st.clearDraftState()
					}).Children(func() {
						ui.Text(discLbl).Style(s.FontSize(13), s.TextColor(tokInkMuted), s.NoWrap(true))
					})
				})
			})
		})

		// 6. Main content view: Installed skills OR Community Catalog (dive.makeup/skills).
		ui.Dynamic(func() {
			if st.ActiveView.Get() == SkillViewDiscover {
				renderDiscoverView(st, langFn)
				return
			}
			renderInstalledView(st, langFn)
		})
	})
}

func renderInstalledView(st *SkillsPanelState, langFn func() Language) {
	// Search + Filter pills bar.
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Wrap(true)).Children(func() {
		ui.Box().Style(
			s.Grow(1),
			s.MinWidth(180),
			s.Padding(s.Pad(8, 12)),
			s.Radius(10),
			s.Background(tokSurface),
			s.BorderWidth(1),
			s.BorderColor(tokBorder),
		).Children(func() {
			ui.TextInput(st.Query).Placeholder(func() string {
				return skillsLabel(langFn(), "search_placeholder")
			}).Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(tokInkPrimary), s.PlaceholderColor(tokInkMuted))
		})

		filters := []struct {
			mode string
			key  string
		}{
			{SkillFilterAll, "filter_all"},
			{SkillFilterActiveApp, "filter_active_app"},
			{SkillFilterBuiltin, "filter_builtin"},
			{SkillFilterUser, "filter_user"},
		}
		for _, f := range filters {
			fMode := f.mode
			fKey := f.key
			ui.Dynamic(func() {
				active := st.FilterMode.Get() == fMode
				lbl := skillsLabel(langFn(), fKey)
				stBtn := styleGhostPillBtn
				txtCol := tokInkSecondary
				if active {
					stBtn = stylePrimaryPillBtn
					txtCol = s.Hex("#FFFFFF")
				}
				ui.Row().Style(stBtn, s.NoShrink(true)).Label(lbl).OnClick(func() {
					st.FilterMode.Set(fMode)
				}).Children(func() {
					ui.Text(lbl).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(txtCol), s.NoWrap(true))
				})
			})
		}
	})

	// Skill cards list.
	ui.Dynamic(func() {
		items := st.FilteredItems()
		lang := langFn()
		if len(items) == 0 {
			ui.Column().Style(styleCard).Children(func() {
				ui.Text(skillsLabel(lang, "empty_list")).Style(styleBodySub)
			})
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			for _, item := range items {
				it := item
				renderSkillCard(st, lang, it)
			}
		})
	})
}

func renderDiscoverView(st *SkillsPanelState, langFn func() Language) {
	lang := langFn()
	// Transparent 1-line network privacy notice (Codex #9).
	ui.Box().Style(
		s.Width(s.Fill),
		s.Padding(s.Pad(10, 14)),
		s.Radius(10),
		s.Background(tokSurfaceSubtle),
		s.BorderWidth(1),
		s.BorderColor(tokBorder),
	).Children(func() {
		ui.Text(skillsLabel(lang, "discover_privacy_note")).Style(s.FontSize(12), s.TextColor(tokInkSecondary))
	})

	// Search + Refresh Catalog row.
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Box().Style(
			s.Grow(1),
			s.Padding(s.Pad(8, 12)),
			s.Radius(10),
			s.Background(tokSurface),
			s.BorderWidth(1),
			s.BorderColor(tokBorder),
		).Children(func() {
			ui.TextInput(st.Query).Placeholder(func() string {
				return skillsLabel(langFn(), "search_placeholder")
			}).Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(tokInkPrimary), s.PlaceholderColor(tokInkMuted))
		})

		refreshLbl := skillsLabel(lang, "discover_refresh_btn")
		ui.Row().Style(stylePrimaryPillBtn, s.NoShrink(true)).Label(refreshLbl).OnClick(func() {
			if st.OnRefreshCatalog == nil {
				st.CatalogError.Set(skillsLabel(lang, "err_catalog_unavailable"))
				return
			}
			st.OnRefreshCatalog()
		}).Children(func() {
			ui.Text(refreshLbl).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
		})
	})

	// Catalog loading/notice/error banners + verified skill cards.
	ui.Dynamic(func() {
		curLang := langFn()
		if st.CatalogLoading.Get() {
			renderStatusPill(func() string { return skillsLabel(curLang, "discover_loading") }, func() statusTone { return toneAccent })
		}
		if errTxt := strings.TrimSpace(st.CatalogError.Get()); errTxt != "" {
			renderStatusPill(func() string { return errTxt }, func() statusTone { return toneDanger })
		}
		if notice := strings.TrimSpace(st.CatalogNotice.Get()); notice != "" {
			renderStatusPill(func() string { return notice }, func() statusTone { return toneOK })
		}

		snap := st.CatalogItems.Get()
		if snap == nil {
			ui.Column().Style(styleCard).Children(func() {
				ui.Text(skillsLabel(curLang, "discover_empty")).Style(styleBodySub)
			})
			return
		}
		ui.Text(fmt.Sprintf(skillsLabel(curLang, "discover_release_fmt"), snap.ReleaseSeq, len(snap.Items))).Style(styleMutedCaption)

		items := st.FilteredRemoteItems()
		if len(items) == 0 {
			ui.Column().Style(styleCard).Children(func() {
				ui.Text(skillsLabel(curLang, "empty_list")).Style(styleBodySub)
			})
			return
		}
		installing := st.InstallingName.Get()
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			for _, item := range items {
				it := item
				renderRemoteSkillCard(st, curLang, snap.Catalog, it, installing == it.Entry.Name)
			}
		})
	})
}

func renderRemoteSkillCard(st *SkillsPanelState, lang Language, cat *skills.VerifiedCatalog, it RemoteSkillItem, isInstalling bool) {
	e := it.Entry
	title, desc := e.Name, e.Description
	localized := false
	if isOfficialRemoteSkillAuthor(e.Author) {
		title, desc, localized = localizedSkillDisplay(lang, e.Name, e.Name, e.Description)
	}
	ui.Column().Style(styleCard).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
				ui.Text(fmt.Sprintf("%s · v%s", title, e.Version)).Style(styleBodyLabel)
				metaParts := make([]string, 0, 3)
				if len(e.Apps) > 0 {
					metaParts = append(metaParts, strings.Join(e.Apps, ", "))
				}
				if len(e.OS) > 0 {
					metaParts = append(metaParts, strings.Join(e.OS, "/"))
				}
				if localized {
					metaParts = append(metaParts, e.Name)
				}
				if len(metaParts) > 0 {
					ui.Text(strings.Join(metaParts, " · ")).Style(styleMutedCaption)
				}
			})

			modeKey := "mode_guide_only"
			modeTone := toneOK
			if e.ExecutionMode == skills.ExecModeAssistedConfirm {
				modeKey = "mode_assisted"
				modeTone = toneWarn
			}
			renderStatusPill(func() string { return skillsLabel(lang, modeKey) }, func() statusTone { return modeTone })

			if e.RiskCeiling == skills.RiskL0 || e.RiskCeiling == "" {
				renderStatusPill(func() string { return skillsLabel(lang, "risk_l0_badge") }, func() statusTone { return toneNeutral })
			}
			if it.Revoked {
				renderStatusPill(func() string { return skillsLabel(lang, "discover_revoked_badge") }, func() statusTone { return toneDanger })
			} else if it.Installed && !it.UpdateAvailable {
				renderStatusPill(func() string { return skillsLabel(lang, "discover_installed_badge") }, func() statusTone { return toneAccent })
			}
		})

		ui.Text(desc).Style(styleBodySub)

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(e.Author).Style(styleMutedCaption, s.Grow(1))
			if it.Revoked {
				return
			}
			if isInstalling {
				lbl := skillsLabel(lang, "discover_installing")
				ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(lbl).Children(func() {
					ui.Text(lbl).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkMuted), s.NoWrap(true))
				})
				return
			}
			if it.Installed && !it.UpdateAvailable {
				lbl := skillsLabel(lang, "discover_installed_badge")
				ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(lbl).Children(func() {
					ui.Text(lbl).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkMuted), s.NoWrap(true))
				})
				return
			}
			btnKey := "discover_install_btn"
			overwrite := false
			if it.UpdateAvailable {
				btnKey = "discover_update_btn"
				overwrite = true
			}
			lbl := skillsLabel(lang, btnKey)
			ui.Row().Style(stylePrimaryPillBtn, s.NoShrink(true)).Label(lbl).OnClick(func() {
				if st.OnInstallRemoteSkill == nil || cat == nil {
					st.CatalogError.Set(skillsLabel(lang, "err_catalog_unavailable"))
					return
				}
				st.OnInstallRemoteSkill(cat, e, overwrite)
			}).Children(func() {
				ui.Text(lbl).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
			})
		})
	})
}

func renderSkillCard(st *SkillsPanelState, lang Language, it SkillListItem) {
	title, desc := it.Name, it.Description
	localized := false
	if isOfficialSkillTrust(it.Trust, it.Verified) {
		title, desc, localized = localizedSkillDisplay(lang, it.Name, it.Name, it.Description)
	}
	ui.Column().Style(styleCard).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
				ui.Text(title).Style(styleBodyLabel)
				metaParts := make([]string, 0, 2)
				if it.AppsSummary != "" {
					metaParts = append(metaParts, it.AppsSummary)
				}
				if localized {
					metaParts = append(metaParts, it.Name)
				}
				if len(metaParts) > 0 {
					ui.Text(strings.Join(metaParts, " · ")).Style(styleMutedCaption)
				}
			})

			modeKey := "mode_guide_only"
			modeTone := toneOK
			if it.ExecutionMode == skills.ExecModeAssistedConfirm {
				modeKey = "mode_assisted"
				modeTone = toneWarn
			}
			renderStatusPill(func() string { return skillsLabel(lang, modeKey) }, func() statusTone { return modeTone })

			if it.StandardFallback {
				renderStatusPill(func() string { return skillsLabel(lang, "badge_standard_fallback") }, func() statusTone { return toneNeutral })
			}

			verKey := "badge_unverified"
			verTone := toneNeutral
			if it.Verified {
				verKey = "badge_verified"
				verTone = toneAccent
			}
			renderStatusPill(func() string { return skillsLabel(lang, verKey) }, func() statusTone { return verTone })
		})

		ui.Text(desc).Style(styleBodySub)

		if it.HasScriptsDir {
			renderStatusPill(func() string { return skillsLabel(lang, "badge_scripts_warn") }, func() statusTone { return toneDanger })
		}

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(fmt.Sprintf(skillsLabel(lang, "steps_count_fmt"), it.StepCount)).Style(styleMutedCaption, s.Grow(1))
			if !it.Verified && it.Trust == skills.TrustUserLocal {
				dryLbl := skillsLabel(lang, "draft_dryrun_btn")
				ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(dryLbl).OnClick(func() {
					st.SelectedName.Set(it.Name)
					if st.OnDryRunVerify == nil {
						st.StatusTone.Set(toneWarn)
						st.StatusText.Set(skillsLabel(lang, "err_skill_unavailable"))
						return
					}
					st.OnDryRunVerify(it.Name)
				}).Children(func() {
					ui.Text(dryLbl).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
				})
			}
			startLbl := skillsLabel(lang, "start_guide_btn")
			ui.Row().Style(stylePrimaryPillBtn, s.NoShrink(true)).Label(startLbl).OnClick(func() {
				st.SelectedName.Set(it.Name)
				if st.OnStartSkill == nil {
					st.StatusTone.Set(toneWarn)
					st.StatusText.Set(skillsLabel(lang, "err_skill_unavailable"))
					return
				}
				st.OnStartSkill(it.Name)
			}).Children(func() {
				ui.Text(startLbl).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
			})
		})
	})
}
