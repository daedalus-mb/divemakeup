package ui

import (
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
)

// SkillListItem is an immutable UI view model for one Desktop Skill card.
type SkillListItem struct {
	Name          string
	Description   string
	ExecutionMode skills.ExecutionMode
	RiskCeiling   skills.RiskCeiling
	Trust         skills.TrustTier
	Verified      bool
	AppMatched    bool
	AppsSummary   string
	StepCount     int
	HasScriptsDir bool
}

// SkillListSnapshot is an immutable pointer-comparable snapshot of discovered skills for MyGo Signals.
type SkillListSnapshot struct {
	Items []SkillListItem
}

// SkillRunStatus displays live progress for an active guided SkillSession.
type SkillRunStatus struct {
	SkillName             string
	StepIndex             int
	TotalSteps            int
	StepTitle             string
	Instruction           string
	DowngradedToGuideOnly bool
	Completed             bool
}

// SkillsPanelState holds reactive MyGo 1.0 Signals state for the standalone Desktop Skills
// & Record a Skill panel (self-contained so Control Center can mount it cleanly in any tab).
// All Signal writes MUST happen on the owning UI thread via ui.Context.Post(...).
type SkillsPanelState struct {
	Lang          *ui.Signal[Language]
	Query         *ui.Signal[string]
	FilterMode    *ui.Signal[string]
	ActiveAppName *ui.Signal[string]
	Items         *ui.Signal[*SkillListSnapshot]
	SelectedName  *ui.Signal[string]
	ActiveSession *ui.Signal[*SkillRunStatus]

	// M1 Zero-Hook Record a Skill workflow signals.
	Recording     *ui.Signal[bool]
	RecordedSteps *ui.Signal[int]
	PrivacyGaps   *ui.Signal[int]
	Draft         *ui.Signal[*skills.RecordedSkillDraft]
	DraftMarkdown *ui.Signal[string]
	DraftApproved *ui.Signal[bool]

	StatusText *ui.Signal[string]
	StatusTone *ui.Signal[statusTone]

	OnStartSkill   func(skillName string)
	OnStopSkill    func()
	OnStartRecord  func()
	OnStopRecord   func()
	OnSaveDraft    func(draft skills.RecordedSkillDraft, approved bool) error
	OnDryRunVerify func(skillName string)
}

// NewSkillsPanelState constructs reactive state pre-populated from reg (if non-nil).
func NewSkillsPanelState(langSig *ui.Signal[Language], reg *skills.Registry) *SkillsPanelState {
	if langSig == nil {
		langSig = ui.NewSignal(LangEN)
	}
	st := &SkillsPanelState{
		Lang:          langSig,
		Query:         ui.NewSignal(""),
		FilterMode:    ui.NewSignal(SkillFilterAll),
		ActiveAppName: ui.NewSignal(""),
		Items:         ui.NewSignal(&SkillListSnapshot{}),
		SelectedName:  ui.NewSignal(""),
		ActiveSession: ui.NewSignal[*SkillRunStatus](nil),
		Recording:     ui.NewSignal(false),
		RecordedSteps: ui.NewSignal(0),
		PrivacyGaps:   ui.NewSignal(0),
		Draft:         ui.NewSignal[*skills.RecordedSkillDraft](nil),
		DraftMarkdown: ui.NewSignal(""),
		DraftApproved: ui.NewSignal(false),
		StatusText:    ui.NewSignal(""),
		StatusTone:    ui.NewSignal(toneNeutral),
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
		items = append(items, SkillListItem{
			Name:          doc.Name,
			Description:   doc.Description,
			ExecutionMode: doc.Desktop.ExecutionMode,
			RiskCeiling:   doc.Desktop.RiskCeiling,
			Trust:         doc.Trust,
			Verified:      !doc.Unverified,
			AppMatched:    matched,
			AppsSummary:   strings.Join(appNames, ", "),
			StepCount:     len(doc.Desktop.Steps),
			HasScriptsDir: doc.HasScriptsDir,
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
	q := strings.ToLower(strings.TrimSpace(st.Query.Get()))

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
			hay := strings.ToLower(item.Name + " " + item.Description + " " + item.AppsSummary)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, item)
	}
	return out
}

// BeginRecording transitions the panel into live M1 read-only recording state.
func (st *SkillsPanelState) BeginRecording() {
	if st == nil {
		return
	}
	st.Draft.Set(nil)
	st.DraftMarkdown.Set("")
	st.DraftApproved.Set(false)
	st.RecordedSteps.Set(0)
	st.PrivacyGaps.Set(0)
	st.Recording.Set(true)
	st.StatusText.Set("")
	st.StatusTone.Set(toneAccent)
}

// FinishRecording loads the coalesced, scrubbed recorded draft into the human-review diff card.
func (st *SkillsPanelState) FinishRecording(draft skills.RecordedSkillDraft) error {
	if st == nil {
		return nil
	}
	st.Recording.Set(false)
	st.RecordedSteps.Set(len(draft.Steps))
	st.PrivacyGaps.Set(draft.PrivacyReport.DroppedSensitiveFrames)
	md, err := skills.RenderSkillMarkdown(draft)
	if err != nil {
		st.StatusTone.Set(toneDanger)
		st.StatusText.Set(err.Error())
		return err
	}
	cp := draft
	st.Draft.Set(&cp)
	st.DraftMarkdown.Set(md)
	st.DraftApproved.Set(false) // Human review checkbox ALWAYS starts unchecked (fail-closed)!
	return nil
}

// ConfirmAndSaveDraft enforces explicit human review before persisting a recorded skill draft.
func (st *SkillsPanelState) ConfirmAndSaveDraft(skillsRootDir string) (string, error) {
	if st == nil {
		return "", skills.ErrHumanApprovalRequired
	}
	lang := st.Lang.Get()
	approved := st.DraftApproved.Get()
	if !approved {
		st.StatusTone.Set(toneWarn)
		st.StatusText.Set(skillsLabel(lang, "err_approval_required"))
		return "", skills.ErrHumanApprovalRequired
	}
	draft := st.Draft.Get()
	if draft == nil {
		return "", skills.ErrInvalidSkill
	}
	if st.OnSaveDraft != nil {
		if err := st.OnSaveDraft(*draft, approved); err != nil {
			st.StatusTone.Set(toneDanger)
			st.StatusText.Set(err.Error())
			return "", err
		}
		st.StatusTone.Set(toneOK)
		st.StatusText.Set(skillsLabel(lang, "status_saved"))
		return "", nil
	}
	savedPath, err := skills.SaveRecordedSkill(skillsRootDir, *draft, approved)
	if err != nil {
		st.StatusTone.Set(toneDanger)
		st.StatusText.Set(err.Error())
		return "", err
	}
	st.StatusTone.Set(toneOK)
	st.StatusText.Set(skillsLabel(lang, "status_saved"))
	return savedPath, nil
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
	st.ActiveSession.Set(&SkillRunStatus{
		SkillName:             snap.SkillName,
		StepIndex:             snap.StepIndex,
		TotalSteps:            snap.TotalSteps,
		StepTitle:             snap.Title,
		Instruction:           snap.Instruction,
		DowngradedToGuideOnly: snap.DowngradedToGuideOnly,
		Completed:             snap.Completed,
	})
}

// RenderSkillsPanel renders Dive Makeup's standalone Glacier Ceramic Desktop Skills & Record a Skill view.
func RenderSkillsPanel(st *SkillsPanelState) {
	if st == nil {
		return
	}
	langFn := func() Language { return st.Lang.Get() }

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
				}).Style(stylePageTitle)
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

		// 2. Live status message banner (if any).
		ui.Dynamic(func() {
			msg := strings.TrimSpace(st.StatusText.Get())
			if msg == "" {
				return
			}
			tone := st.StatusTone.Get()
			renderStatusPill(func() string { return msg }, func() statusTone { return tone })
		})

		// 3. Active guided SkillSession banner (shown only while running).
		ui.Dynamic(func() {
			run := st.ActiveSession.Get()
			if run == nil {
				return
			}
			lang := langFn()
			ui.Column().Style(styleCard).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Text(fmt.Sprintf(skillsLabel(lang, "active_session_fmt"), run.SkillName, run.StepIndex+1, run.TotalSteps)).Style(styleBodyLabel, s.Grow(1))
					stopLbl := skillsLabel(lang, "stop_guide_btn")
					ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(stopLbl).OnClick(func() {
						st.ActiveSession.Set(nil)
						if st.OnStopSkill != nil {
							st.OnStopSkill()
						}
					}).Children(func() {
						ui.Text(stopLbl).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
					})
				})
				if run.DowngradedToGuideOnly {
					renderStatusPill(func() string { return skillsLabel(lang, "badge_downgraded") }, func() statusTone { return toneWarn })
				}
				if run.StepTitle != "" {
					ui.Text(run.StepTitle).Style(styleBodyLabel)
				}
				if run.Instruction != "" {
					ui.Text(run.Instruction).Style(styleBodySub)
				}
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
				renderStatusPill(func() string { return skillsLabel(lang, "recording_live_badge") }, func() statusTone { return toneAccent })
				ui.Text(fmt.Sprintf(skillsLabel(lang, "recording_privacy_stats"), steps, gaps)).Style(styleBodySub)
			})
		})

		// 5. Recorded Draft Human-Review & Diff Preview card.
		ui.Dynamic(func() {
			draft := st.Draft.Get()
			if draft == nil {
				return
			}
			lang := langFn()
			md := st.DraftMarkdown.Get()
			approved := st.DraftApproved.Get()
			ui.Column().Style(styleCard).Children(func() {
				ui.Text(skillsLabel(lang, "draft_review_title")).Style(styleSectionTitle)
				ui.Text(fmt.Sprintf(skillsLabel(lang, "recording_privacy_stats"), len(draft.Steps), draft.PrivacyReport.DroppedSensitiveFrames)).Style(styleMutedCaption)

				// Bounded read-only SKILL.md preview excerpt.
				preview := md
				if len(preview) > 900 {
					preview = preview[:900] + "\n..."
				}
				ui.Box().Style(
					s.Width(s.Fill),
					s.Padding(s.Pad(12, 14)),
					s.Radius(10),
					s.Background(tokSurfaceSubtle),
					s.BorderWidth(1),
					s.BorderColor(tokBorder),
				).Children(func() {
					ui.Text(preview).Style(s.FontSize(12), s.TextColor(tokInkSecondary))
				})

				// Explicit human review confirmation toggle.
				approveLbl := skillsLabel(lang, "draft_approve_toggle")
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Cursor(s.CursorPointer)).Label(approveLbl).OnClick(func() {
					st.DraftApproved.Set(!st.DraftApproved.Get())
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

				// Save / Dry-Run / Discard actions.
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
					saveLbl := skillsLabel(lang, "draft_save_btn")
					btnStyle := stylePrimaryPillBtn
					if !approved {
						btnStyle = styleGhostPillBtn
					}
					ui.Row().Style(btnStyle).Label(saveLbl).OnClick(func() {
						_, _ = st.ConfirmAndSaveDraft("")
					}).Children(func() {
						col := s.Hex("#FFFFFF")
						if !approved {
							col = tokInkMuted
						}
						ui.Text(saveLbl).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(col), s.NoWrap(true))
					})

					dryLbl := skillsLabel(lang, "draft_dryrun_btn")
					ui.Row().Style(styleGhostPillBtn).Label(dryLbl).OnClick(func() {
						if st.OnDryRunVerify == nil {
							st.StatusTone.Set(toneWarn)
							st.StatusText.Set(skillsLabel(lang, "err_skill_unavailable"))
							return
						}
						st.OnDryRunVerify(draft.Name)
					}).Children(func() {
						ui.Text(dryLbl).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
					})

					discLbl := skillsLabel(lang, "draft_discard_btn")
					ui.Row().Style(styleTextLinkBtn).Label(discLbl).OnClick(func() {
						st.Draft.Set(nil)
						st.DraftMarkdown.Set("")
						st.DraftApproved.Set(false)
					}).Children(func() {
						ui.Text(discLbl).Style(s.FontSize(13), s.TextColor(tokInkMuted), s.NoWrap(true))
					})
				})
			})
		})

		// 6. Search + Filter pills bar.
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

		// 7. Skill cards list.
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
	})
}

func renderSkillCard(st *SkillsPanelState, lang Language, it SkillListItem) {
	ui.Column().Style(styleCard).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
				ui.Text(it.Name).Style(styleBodyLabel)
				if it.AppsSummary != "" {
					ui.Text(it.AppsSummary).Style(styleMutedCaption)
				}
			})

			modeKey := "mode_guide_only"
			modeTone := toneOK
			if it.ExecutionMode == skills.ExecModeAssistedConfirm {
				modeKey = "mode_assisted"
				modeTone = toneWarn
			}
			renderStatusPill(func() string { return skillsLabel(lang, modeKey) }, func() statusTone { return modeTone })

			verKey := "badge_unverified"
			verTone := toneNeutral
			if it.Verified {
				verKey = "badge_verified"
				verTone = toneAccent
			}
			renderStatusPill(func() string { return skillsLabel(lang, verKey) }, func() statusTone { return verTone })
		})

		ui.Text(it.Description).Style(styleBodySub)

		if it.HasScriptsDir {
			renderStatusPill(func() string { return skillsLabel(lang, "badge_scripts_warn") }, func() statusTone { return toneDanger })
		}

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(fmt.Sprintf(skillsLabel(lang, "steps_count_fmt"), it.StepCount)).Style(styleMutedCaption, s.Grow(1))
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
