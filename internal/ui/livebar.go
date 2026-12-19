package ui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/buildflags"
	"github.com/web-casa/divemakeup/internal/control"
)

const (
	liveBarWindowWidth  = 520
	liveBarCompactH     = 66 // 6px soft shadow breathing + 54px crisp single-row Liquid Glass capsule + 6px
	liveBarBannerExtraH = 78
	liveBarConsentH     = 160 // Fits Consent title + 2-line warning + 2 action buttons + card padding & shadow
	liveBarAIConsentH   = 236 // Fits Third-Party AI Consent title + provider + data list + body + privacy link + Agree/Cancel
	liveBarTranscriptH  = 54
	liveBarSkillGuideH  = 52 // 44px compact active skill strip + 8px container gap
)

// LiveBarState holds reactive Signals for Dive Makeup's single-row Liquid Glass floating capsule.
// All Signal mutations MUST occur on the LiveBar UI thread (marshal background events via UIDispatcher).
type LiveBarState struct {
	Lang                *ui.Signal[Language]
	Theme               *ui.Signal[ThemeMode]
	ReduceMotion        *ui.Signal[bool]
	Listening           *ui.Signal[bool]
	SingleWin           *ui.Signal[bool]
	MenuOpen            *ui.Signal[bool]
	StatusText          *ui.Signal[string]
	Phase               *ui.Signal[control.SessionPhase]
	Epoch               *ui.Signal[uint64]
	ActiveIssue         *ui.Signal[*control.Issue]
	LauncherConnected   *ui.Signal[bool]
	ExecMode            *ui.Signal[bool]
	ExecStarting        *ui.Signal[bool]
	ConsentPending      *ui.Signal[bool]
	AIConsentPending    *ui.Signal[*[]ThirdPartyAIProviderInfo]
	ExecStatusHint      *ui.Signal[string]
	TranscriptText      *ui.Signal[string]
	ActiveSkill         *ui.Signal[*SkillRunStatus]
	OnSkillNextStep     func()
	OnSkillStop         func()
	OnTogglePTT         func(listening bool)
	OnAbortPTT          func()
	OnOpenInput         func()
	OnStartLive         func()
	OnOpenSetting       func()
	OnOpenPermissions   func()
	OnOpenGuide         func()
	OnOpenReplay        func()
	OnHide              func()
	OnQuit              func()
	OnDesiredHeight     func(height int)
	OnConfirmEnableExec func()
	OnDisableExec       func()
	OnAgreeAIConsent    func(providerIDs []string)
	OnCancelAIConsent   func()
	OnOpenURL           func(url string)
	OnLangChange        func(lang Language)
	OnInterrupt         func()
	OnStop              func()
	OnIssueAction       func(action control.IssueActionKind)
	OnContext           func(ctx *ui.Context)
}

// NewLiveBarState constructs initial LiveBar state in conservative read-only Tutor mode.
func NewLiveBarState(lang Language, initialEpoch uint64) *LiveBarState {
	return NewLiveBarStateWithLang(ui.NewSignal(lang), initialEpoch)
}

// NewLiveBarStateWithLang creates a LiveBarState sharing an externally owned language Signal.
func NewLiveBarStateWithLang(langSig *ui.Signal[Language], initialEpoch uint64) *LiveBarState {
	if langSig == nil {
		langSig = ui.NewSignal(LangZH)
	}
	c := copyFor(langSig.Get())
	return &LiveBarState{
		Lang:              langSig,
		Theme:             ui.NewSignal(ThemeLight),
		ReduceMotion:      ui.NewSignal(false),
		Listening:         ui.NewSignal(false),
		SingleWin:         ui.NewSignal(false),
		MenuOpen:          ui.NewSignal(false),
		StatusText:        ui.NewSignal(c.ModeTutor),
		Phase:             ui.NewSignal(control.SessionPhaseActive),
		Epoch:             ui.NewSignal(initialEpoch),
		ActiveIssue:       ui.NewSignal[*control.Issue](nil),
		LauncherConnected: ui.NewSignal(false),
		ExecMode:          ui.NewSignal(false),
		ExecStarting:      ui.NewSignal(false),
		ConsentPending:    ui.NewSignal(false),
		AIConsentPending:  ui.NewSignal[*[]ThirdPartyAIProviderInfo](nil),
		ExecStatusHint:    ui.NewSignal(""),
		TranscriptText:    ui.NewSignal(""),
		ActiveSkill:       ui.NewSignal[*SkillRunStatus](nil),
	}
}

// PhaseStatusText computes the concise localized LiveBar status text for phase.
func PhaseStatusText(lang Language, phase control.SessionPhase) string {
	c := copyFor(lang)
	switch phase {
	case control.SessionPhasePaused:
		return c.ModePaused
	case control.SessionPhaseStoppedForSafety:
		return c.ModeSafetyStop
	case control.SessionPhaseStopped:
		return c.ModeStopped
	default:
		return c.ModeTutor
	}
}

// SetPhase updates Phase and StatusText together on the UI thread.
func (st *LiveBarState) SetPhase(phase control.SessionPhase) {
	st.Phase.Set(phase)
	st.StatusText.Set(st.effectiveStatusText(st.Lang.Get(), phase))
}

func (st *LiveBarState) effectiveStatusText(lang Language, phase control.SessionPhase) string {
	if st.ExecMode != nil && st.ExecMode.Get() && phase != control.SessionPhaseStoppedForSafety {
		return copyFor(lang).ModeExec
	}
	return PhaseStatusText(lang, phase)
}

func (st *LiveBarState) currentOrbState() OrbState {
	if st.Listening != nil && st.Listening.Get() {
		return OrbListening
	}
	if iss := st.ActiveIssue.Get(); iss != nil && iss.Severity == control.IssueSeverityCritical {
		return OrbSafetyStop
	}
	switch st.Phase.Get() {
	case control.SessionPhaseStoppedForSafety:
		return OrbSafetyStop
	case control.SessionPhaseStopped:
		return OrbStopped
	case control.SessionPhasePaused:
		return OrbPaused
	}
	if st.ExecMode != nil && st.ExecMode.Get() {
		return OrbExec
	}
	return OrbIdle
}

// SetExecMode updates ExecMode and refreshes StatusText cleanly on the UI thread.
func (st *LiveBarState) SetExecMode(enabled bool, hint string) {
	st.ExecMode.Set(enabled)
	if st.ExecStarting != nil {
		st.ExecStarting.Set(false)
	}
	st.ConsentPending.Set(false)
	st.ExecStatusHint.Set(hint)
	st.StatusText.Set(st.effectiveStatusText(st.Lang.Get(), st.Phase.Get()))
}

// SetTranscript updates the live AI reply subtitle shown below the capsule.
func (st *LiveBarState) SetTranscript(text string) {
	if st.TranscriptText == nil {
		return
	}
	clean := strings.TrimSpace(strings.ReplaceAll(text, "\n", " "))
	runes := []rune(clean)
	if len(runes) > 140 {
		clean = string(runes[:137]) + "…"
	}
	st.TranscriptText.Set(clean)
}

// SetAIConsentPending updates the pending third-party AI data-sharing consent providers on the UI thread.
func (st *LiveBarState) SetAIConsentPending(providers []ThirdPartyAIProviderInfo) {
	if st == nil || st.AIConsentPending == nil {
		return
	}
	if len(providers) == 0 {
		st.AIConsentPending.Set(nil)
		return
	}
	cp := append([]ThirdPartyAIProviderInfo(nil), providers...)
	st.AIConsentPending.Set(&cp)
}

// SetActiveSkill updates the compact active Desktop Skill guide strip on the LiveBar UI thread
// using a defensive struct copy so signals never share mutable pointers across windows.
func (st *LiveBarState) SetActiveSkill(run *SkillRunStatus) {
	if st == nil || st.ActiveSkill == nil {
		return
	}
	if run == nil {
		st.ActiveSkill.Set(nil)
		return
	}
	cp := *run
	st.ActiveSkill.Set(&cp)
}

// DesiredHeight computes the exact tight window height for visible LiveBar layers so transparent
// areas below the capsule NEVER create an invisible click-intercepting hole (Audit P0-10).
func (st *LiveBarState) DesiredHeight() int {
	h := liveBarCompactH
	if st.ActiveSkill != nil && st.ActiveSkill.Get() != nil {
		h += liveBarSkillGuideH
	}
	if st.TranscriptText != nil && strings.TrimSpace(st.TranscriptText.Get()) != "" {
		h += liveBarTranscriptH
	}
	if st.AIConsentPending != nil {
		if ptr := st.AIConsentPending.Get(); ptr != nil && len(*ptr) > 0 {
			h += liveBarAIConsentH
		}
	}
	if !buildflags.DisableControlledExecution && st.ConsentPending.Get() && !st.ExecMode.Get() {
		h += liveBarConsentH
	} else if !buildflags.DisableControlledExecution && strings.TrimSpace(st.ExecStatusHint.Get()) != "" {
		h += liveBarBannerExtraH
	}
	if iss := st.ActiveIssue.Get(); iss != nil {
		h += issueCardDesiredHeight(iss, st.Lang.Get())
	}
	if st.MenuOpen != nil && st.MenuOpen.Get() {
		// Dynamically size the popover from its exact visible row + divider count so lower items
		// never clip when Active Interrupt and LauncherControlled Exec entries are present (Codex P2-1).
		rows := 6
		dividers := 1
		if st.Phase.Get() == control.SessionPhaseActive {
			rows++
		}
		if !buildflags.DisableControlledExecution && st.LauncherConnected != nil && st.LauncherConnected.Get() {
			rows++
			dividers++
		}
		if st.OnQuit != nil {
			rows++
		}
		h += rows*36 + dividers*7 + 32
	}
	return h
}

// issueCardDesiredHeight estimates the tight non-clipping height of a floating Issue Card
// (title + optional wrapped summary + wrapping primary/secondary action pills + shadow breathing)
// so action buttons NEVER clip at the bottom of the LiveBar window on macOS or Windows DPI.
func issueCardDesiredHeight(iss *control.Issue, lang Language) int {
	if iss == nil {
		return 0
	}
	langStr := string(lang)
	// Base: outer gap (8) + card vertical padding (24) + title row (22) + inner gaps (16) + shadow breathing (16).
	h := 86
	if summary := strings.TrimSpace(iss.Summary(langStr)); summary != "" {
		// Summary uses s.MaxLines(2) at 12px font; reserve 42px for 2 crisp lines.
		h += 42
	}
	const maxRowW = 472 // 520 window - 16 outer pad - 32 card pad
	visActions := 0
	rowW := 0
	rows := 0
	for i, act := range iss.Actions {
		if i >= 3 {
			break
		}
		if act.Kind == control.ActionDismiss && !act.Primary {
			continue
		}
		lbl := act.Label(langStr)
		// Estimate pill width conservatively (CJK ~13px/rune, ASCII ~8px/rune + 34px horizontal padding).
		pillW := 34
		for _, r := range lbl {
			if r > 0x7F {
				pillW += 13
			} else {
				pillW += 8
			}
		}
		if rows == 0 {
			rows = 1
			rowW = pillW
		} else if rowW+8+pillW > maxRowW {
			rows++
			rowW = pillW
		} else {
			rowW += 8 + pillW
		}
		visActions++
	}
	if visActions > 0 {
		h += rows*40 + (rows-1)*8
	}
	return h
}

// SetListening updates PTT listening state on normal press/release and notifies OnTogglePTT.
func (st *LiveBarState) SetListening(listening bool) {
	if st.Listening.Get() == listening {
		return
	}
	st.Listening.Set(listening)
	st.StatusText.Set(st.effectiveStatusText(st.Lang.Get(), st.Phase.Get()))
	if st.OnTogglePTT != nil {
		st.OnTogglePTT(listening)
	}
}

// AbortListening cancels active PTT capture without triggering OnTogglePTT(false) turn commit.
func (st *LiveBarState) AbortListening() {
	if !st.Listening.Get() {
		return
	}
	st.Listening.Set(false)
	st.StatusText.Set(st.effectiveStatusText(st.Lang.Get(), st.Phase.Get()))
	if st.OnAbortPTT != nil {
		st.OnAbortPTT()
	}
}

// SetIssue updates the active structured Issue banner on the UI thread.
func (st *LiveBarState) SetIssue(iss *control.Issue) {
	if iss == nil {
		st.ActiveIssue.Set(nil)
		return
	}
	cp := *iss
	st.ActiveIssue.Set(&cp)
}

// LiveBarWindowOptions returns upstream MyGo v1.0.0-beta.13 options for the single-row floating
// Liquid Glass capsule sized tightly to its active content.
func LiveBarWindowOptions(state *LiveBarState) mygo.WindowOptions {
	initH := liveBarCompactH
	if state != nil {
		initH = state.DesiredHeight()
	}
	return mygo.WindowOptions{
		Title:          "Dive Makeup LiveBar",
		Width:          liveBarWindowWidth,
		Height:         initH,
		UseContentSize: true,
		Frameless:      true,
		Transparent:    true,
		DisableShadow:  true,
		AlwaysOnTop:    true,
		SkipTaskbar:    true,
		DisableResize:  true,
		DisableFocus:   true,
		Panel:          true,
		Content:        ui.View(func() { RenderLiveBar(state) }),
	}
}

var (
	liveBarContainer = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(s.Pad(6, 8)),
		s.Gap(8),
		s.Background(s.Transparent),
	)
	liveBarPillShell = s.Of(
		s.Width(s.Fill),
		s.Height(54),
		s.Padding(s.Pad(0, 12)),
		s.Gap(10),
		s.Align(s.Center),
		s.Radius(999),
		s.Background(tokGlassSurface),
		s.BorderWidth(1),
		s.BorderColor(tokGlassOuterRim),
		s.Shadow(shadowFloating, shadowGlassRim),
	)
	liveBarStatusLabel = s.Of(
		s.FontSize(14),
		s.FontWeight(s.Semibold),
		s.TextColor(tokInkPrimary),
		s.NoWrap(true),
	)
	liveBarSubtitlePill = s.Of(
		s.Width(s.Fill),
		s.Padding(s.Pad(10, 14)),
		s.Gap(10),
		s.Align(s.Center),
		s.Radius(16),
		s.Background(tokGlassSurface),
		s.BorderWidth(1),
		s.BorderColor(tokBorder),
		s.Shadow(shadowCard, shadowGlassRim),
	)
	liveBarSkillStrip = s.Of(
		s.Width(s.Fill),
		s.Height(44),
		s.Padding(s.Pad(0, 12)),
		s.Gap(8),
		s.Align(s.Center),
		s.Radius(14),
		s.Background(tokGlassSurface),
		s.BorderWidth(1),
		s.BorderColor(tokBorder),
		s.Shadow(shadowCard, shadowGlassRim),
	)
	liveBarFloatingCard = s.Of(
		s.Width(s.Fill),
		s.Padding(s.Pad(12, 16)),
		s.Gap(8),
		s.Radius(16),
		s.Background(tokGlassSurface),
		s.BorderWidth(1),
		s.BorderColor(tokBorder),
		s.Shadow(shadowFloating, shadowGlassRim),
	)
	liveBarMenuCard = s.Of(
		s.Width(216),
		s.Padding(6),
		s.Gap(2),
		s.Radius(14),
		s.Background(tokGlassSurface),
		s.BorderWidth(1),
		s.BorderColor(tokBorder),
		s.Shadow(shadowFloating, shadowGlassRim),
	)
	liveBarMenuRow = s.Of(
		s.Width(s.Fill),
		s.Padding(s.Pad(8, 10)),
		s.Gap(10),
		s.Align(s.Center),
		s.Radius(9),
		s.Background(s.Transparent),
		s.TextColor(tokInkPrimary),
		s.FontSize(13),
		s.FontWeight(s.Medium),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(tokSurfaceHover)),
	)
)

// RenderLiveBar paints Dive Makeup's single-row Liquid Glass dynamic capsule with living Glacier Orb,
// single primary CTA, icon quick-ask, crisp Stop button, expandable AI subtitle pill, and ••• menu.
func RenderLiveBar(state *LiveBarState) {
	ctx := ui.Current()
	mode := ThemeLight
	if state.Theme != nil {
		mode = state.Theme.Peek()
	}
	applyGlacierTheme(ctx, mode, true)
	if state.Theme != nil {
		ui.Watch(func() ThemeMode { return state.Theme.Get() }, func(next, _ ThemeMode) {
			applyGlacierTheme(ctx, next, true)
		})
	}
	if state.OnContext != nil {
		state.OnContext(ctx)
	}
	bindReduceMotion(ctx, state.ReduceMotion)

	ui.Watch(state.DesiredHeight, func(nextH, _ int) {
		if state.OnDesiredHeight != nil {
			state.OnDesiredHeight(nextH)
		}
	})

	reduceFn := func() bool {
		return state.ReduceMotion != nil && state.ReduceMotion.Get()
	}
	openURL := func(target string) {
		if state.OnOpenURL != nil {
			state.OnOpenURL(target)
			return
		}
		if ctx != nil {
			ctx.OpenURL(target)
		}
	}

	ui.Column().Style(liveBarContainer).Children(func() {
		// 1. Primary Single-Row Liquid Glass Capsule (54px tall, full pill).
		ui.Row().Style(liveBarPillShell).Material(glacierGlassMaterial(true)).Children(func() {
			// Draggable brand handle: Living Glacier Orb + optional voice wave + concise status.
			ui.Row().DragWindow().Style(s.Of(s.Grow(1), s.Gap(10), s.Align(s.Center))).Children(func() {
				RenderGlacierOrb(32, state.currentOrbState, reduceFn)
				ui.Show(state.Listening, func() {
					RenderVoiceWave(func() bool { return state.Listening.Get() }, reduceFn)
				})
				ui.Text(state.StatusText).Style(liveBarStatusLabel)
				ui.Spacer()
			})

			// Primary CTA: Start Live when stopped; persistent Hold-to-Talk cobalt pill when active/paused
			// (NEVER tear down pttEl when Listening changes so hold-to-talk pointer capture stays intact!).
			ui.Dynamic(func() {
				phase := state.Phase.Get()
				isStopped := phase == control.SessionPhaseStopped || phase == control.SessionPhaseStoppedForSafety
				if isStopped {
					ui.Row().Style(stylePrimaryPillBtn).Label(func() string {
						return copyFor(state.Lang.Get()).StartLive
					}).OnClick(func() {
						if state.MenuOpen != nil {
							state.MenuOpen.Set(false)
						}
						if state.OnStartLive != nil {
							state.OnStartLive()
						}
					}).Children(func() {
						ui.Icon(iconPlay).Style(s.Width(14), s.Height(14), s.TextColor(s.Hex("#FFFFFF")))
						ui.Text(func() string { return copyFor(state.Lang.Get()).StartLive }).Style(
							s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true),
						)
					})
					return
				}

				pttLabelFn := func() string {
					c := copyFor(state.Lang.Get())
					if state.Listening.Get() {
						return c.PTTListening
					}
					return c.PTTIdle
				}
				pttFgFn := func() s.Color {
					if state.Listening.Get() {
						return s.Hex("#0F766E") // on the always-light listening fill: 5.05:1 in both themes
					}
					return s.Hex("#FFFFFF")
				}
				var pttEl ui.Element
				pttEl = ui.Row().Style(
					s.Padding(s.Pad(8, 16)),
					s.Gap(6),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Radius(999),
					s.NoShrink(true),
					s.Shadow(shadowPrimaryBtn),
					s.Cursor(s.CursorPointer),
					s.Pressed(s.Scale(0.97)),
				).Draw(func(p *ui.Painter, r ui.Rect) {
					if p == nil || r.Empty() {
						return
					}
					rad := r.H * 0.5
					if state.Listening.Get() {
						p.Fill(r, s.Hex("#E6FAF7"), rad)
						p.Border(r, s.Hex("#14B8A6"), 1.25, rad)
						return
					}
					p.FillGradient(r, *gradPrimaryPill, rad)
					p.Border(r, s.RGBA(255, 255, 255, 0.25), 1, rad)
				}).Label(pttLabelFn).OnPointer(func(ev ui.PointerEvent) {
					switch ev.Kind {
					case ui.PointerPress:
						if ev.Button == 0 {
							if state.Listening.Get() {
								state.SetListening(false)
							} else {
								state.SetListening(true)
							}
						}
					case ui.PointerRelease:
						if ev.Button == 0 && state.Listening.Get() {
							b := pttEl.Bounds()
							if b.W > 0 && b.H > 0 && (ev.X < -8 || ev.Y < -8 || ev.X > b.W+8 || ev.Y > b.H+8) {
								state.AbortListening()
							} else {
								state.SetListening(false)
							}
						}
					case ui.PointerCancel:
						state.AbortListening()
					}
				}).Children(func() {
					ui.Icon(iconMic).Style(s.Width(14), s.Height(14), s.TextColor(pttFgFn))
					ui.Text(pttLabelFn).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(pttFgFn), s.NoWrap(true))
				})
				ui.Watch(state.Listening.Get, func(_, _ bool) {
					pttEl.Repaint()
				})
			})

			// Direct 1-click Stop button (always accessible while active/listening — shortest safety stop path).
			ui.Dynamic(func() {
				phase := state.Phase.Get()
				if phase == control.SessionPhaseStopped && !state.Listening.Get() {
					return
				}
				c := copyFor(state.Lang.Get())
				ui.Row().Style(styleDangerPillBtn).Label(c.Stop).OnClick(func() {
					if state.MenuOpen != nil {
						state.MenuOpen.Set(false)
					}
					state.AbortListening()
					if state.OnStop != nil {
						state.OnStop()
					}
				}).Children(func() {
					ui.Icon(iconStop).Style(s.Width(11), s.Height(11), s.TextColor(tokStatusDangerFg))
					ui.Text(c.Stop).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(tokStatusDangerFg), s.NoWrap(true))
				})
			})

			// Circular Quick Ask icon button.
			ui.Box().Style(styleIconCircleBtn).Label(func() string {
				return copyFor(state.Lang.Get()).OpenInput
			}).OnClick(func() {
				if state.MenuOpen != nil {
					state.MenuOpen.Set(false)
				}
				if state.OnOpenInput != nil {
					state.OnOpenInput()
				}
			}).Children(func() {
				ui.Icon(iconMessage).Style(s.Width(16), s.Height(16), s.TextColor(tokInkSecondary))
			})

			// Circular ••• More menu toggle button.
			ui.Box().Style(styleIconCircleBtn).Label(func() string {
				return copyFor(state.Lang.Get()).MoreMenu
			}).OnClick(func() {
				if state.MenuOpen != nil {
					state.MenuOpen.Set(!state.MenuOpen.Get())
				}
			}).Children(func() {
				ui.Icon(iconMore).Style(s.Width(16), s.Height(16), s.TextColor(tokInkSecondary))
			})
		})

		// 1b. Compact Active Desktop Skill Guide Strip (44px + 8px gap == liveBarSkillGuideH).
		ui.Dynamic(func() {
			if state.ActiveSkill == nil {
				return
			}
			run := state.ActiveSkill.Get()
			if run == nil {
				return
			}
			lang := state.Lang.Get()
			stepNum := run.StepIndex + 1
			if run.TotalSteps > 0 && stepNum > run.TotalSteps {
				stepNum = run.TotalSteps
			}
			title := strings.TrimSpace(run.StepTitle)
			if title == "" {
				title = run.SkillName
			}
			stepLine := fmt.Sprintf(skillsLabel(lang, "livebar_step_fmt"), stepNum, run.TotalSteps, title)
			nextLbl := skillsLabel(lang, "livebar_next_btn")
			stopLbl := skillsLabel(lang, "livebar_stop_btn")
			stopAriaLbl := skillsLabel(lang, "stop_guide_btn")
			ui.Row().Style(liveBarSkillStrip).Material(glacierGlassMaterial(false)).Children(func() {
				ui.Icon(iconLayers).Style(s.Width(14), s.Height(14), s.TextColor(tokAccent), s.NoShrink(true))
				ui.Text(stepLine).Style(
					s.FontSize(12.5),
					s.FontWeight(s.Medium),
					s.TextColor(tokInkPrimary),
					s.Grow(1),
					s.MinWidth(0),
					s.MaxLines(1),
				)
				ui.Row().Style(stylePrimaryPillBtn, s.Padding(s.Pad(5, 11)), s.NoShrink(true)).Label(nextLbl).OnClick(func() {
					if state.OnSkillNextStep != nil {
						state.OnSkillNextStep()
					}
				}).Children(func() {
					ui.Text(nextLbl).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
				})
				ui.Row().Style(styleDangerPillBtn, s.Padding(s.Pad(5, 10)), s.NoShrink(true)).Label(stopAriaLbl).OnClick(func() {
					if state.OnSkillStop != nil {
						state.OnSkillStop()
						return
					}
					state.SetActiveSkill(nil)
				}).Children(func() {
					ui.Text(stopLbl).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(tokStatusDangerFg), s.NoWrap(true))
				})
			})
		})

		// 2. Frosted AI Live Subtitle Pill (appears cleanly only while AI is speaking/replying).
		ui.Dynamic(func() {
			if state.TranscriptText == nil {
				return
			}
			txt := strings.TrimSpace(state.TranscriptText.Get())
			if txt == "" {
				return
			}
			c := copyFor(state.Lang.Get())
			ui.Row().Style(liveBarSubtitlePill).Material(glacierGlassMaterial(false)).Children(func() {
				ui.Box().Style(
					s.Padding(s.Pad(2, 7)),
					s.Radius(6),
					s.Background(tokAccentSoft),
				).Children(func() {
					ui.Text(c.TranscriptPrefix).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(tokAccentInk))
				})
				ui.Text(txt).Style(s.FontSize(13), s.TextColor(tokInkPrimary), s.Grow(1), s.MaxLines(2))
				ui.Box().Style(s.Width(22), s.Height(22), s.Radius(11), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(tokSurfaceHover))).Label(c.Cancel).OnClick(func() {
					state.SetTranscript("")
				}).Children(func() {
					ui.Icon(iconX).Style(s.Width(12), s.Height(12), s.TextColor(tokInkMuted))
				})
			})
		})

		// 2b. Per-Provider Third-Party AI Data Sharing Consent Card (Apple 5.1.2(i) & MS Store 10.5).
		ui.Dynamic(func() {
			if state.AIConsentPending == nil {
				return
			}
			ptr := state.AIConsentPending.Get()
			if ptr == nil || len(*ptr) == 0 {
				return
			}
			pending := append([]ThirdPartyAIProviderInfo(nil), (*ptr)...)
			lang := state.Lang.Get()
			provLine := storeLabel(lang, "ai_consent_provider_prefix") + FormatConsentProviderNames(pending)
			dataLine := storeLabel(lang, "ai_consent_data_prefix") + FormatConsentDataSummary(lang, pending)
			ui.Column().Style(liveBarFloatingCard).Material(glacierGlassMaterial(false)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Icon(iconShield).Style(s.Width(15), s.Height(15), s.TextColor(tokAccent))
					ui.Text(storeLabel(lang, "ai_consent_title")).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.Grow(1))
				})
				ui.Text(provLine).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(tokAccentInk))
				ui.Text(dataLine).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary))
				ui.Text(storeLabel(lang, "ai_consent_body")).Style(s.FontSize(11.5), s.TextColor(tokInkSecondary))
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Row().Style(styleTextLinkBtn).Label(storeLabel(lang, "about_privacy_btn")).OnClick(func() {
						openURL(PrivacyPolicyURL)
					}).Children(func() {
						ui.Icon(iconExternalLink).Style(s.Width(12), s.Height(12), s.TextColor(tokAccentInk))
						ui.Text(storeLabel(lang, "about_privacy_btn")).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokAccentInk))
					})
					ui.Spacer()
					ui.Row().Style(styleGhostPillBtn).Label(storeLabel(lang, "ai_consent_cancel")).OnClick(func() {
						state.SetAIConsentPending(nil)
						if state.OnCancelAIConsent != nil {
							state.OnCancelAIConsent()
						}
					}).Children(func() {
						ui.Text(storeLabel(lang, "ai_consent_cancel")).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary))
					})
					ui.Row().Style(stylePrimaryPillBtn).Label(storeLabel(lang, "ai_consent_agree")).OnClick(func() {
						tokens := RequiredConsentTokensForProviders(pending)
						state.SetAIConsentPending(nil)
						if state.OnAgreeAIConsent != nil {
							state.OnAgreeAIConsent(tokens)
						}
					}).Children(func() {
						ui.Text(storeLabel(lang, "ai_consent_agree")).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")))
					})
				})
			})
		})

		// 3. Two-Step Controlled Execution Consent / Status Hint Card (hidden on MAS store builds).
		ui.Dynamic(func() {
			if buildflags.DisableControlledExecution {
				return
			}
			c := copyFor(state.Lang.Get())
			if state.ConsentPending.Get() && !state.ExecMode.Get() {
				ui.Column().Style(liveBarFloatingCard).Material(glacierGlassMaterial(false)).Children(func() {
					ui.Text(c.ExecConsentPrompt).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary))
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Spacer()
						ui.Row().Style(styleGhostPillBtn).Label(c.ExecConsentCancel).OnClick(func() {
							state.ConsentPending.Set(false)
						}).Children(func() {
							ui.Text(c.ExecConsentCancel).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary))
						})
						if state.ExecStarting == nil || !state.ExecStarting.Get() {
							ui.Row().Style(stylePrimaryPillBtn).Label(c.ExecConsentConfirm).OnClick(func() {
								state.ConsentPending.Set(false)
								if state.ExecStarting != nil {
									state.ExecStarting.Set(true)
								}
								if state.OnConfirmEnableExec != nil {
									state.OnConfirmEnableExec()
								}
							}).Children(func() {
								ui.Text(c.ExecConsentConfirm).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")))
							})
						}
					})
				})
				return
			}
			if hint := strings.TrimSpace(state.ExecStatusHint.Get()); hint != "" {
				ui.Row().Style(liveBarSubtitlePill).Material(glacierGlassMaterial(false)).Children(func() {
					ui.Text(hint).Style(s.FontSize(12), s.TextColor(tokStatusWarnFg), s.Grow(1), s.MaxLines(2))
					ui.Box().Style(s.Width(22), s.Height(22), s.Radius(11), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Label(c.Cancel).OnClick(func() {
						state.ExecStatusHint.Set("")
					}).Children(func() {
						ui.Icon(iconX).Style(s.Width(12), s.Height(12), s.TextColor(tokInkMuted))
					})
				})
			}
		})

		// 4. Clean Actionable Issue Card.
		ui.Dynamic(func() {
			iss := state.ActiveIssue.Get()
			if iss == nil {
				return
			}
			langStr := string(state.Lang.Get())
			accentFg := tokStatusWarnFg
			if iss.Severity == control.IssueSeverityCritical {
				accentFg = tokStatusDangerFg
			}
			ui.Column().Style(liveBarFloatingCard).Material(glacierGlassMaterial(false)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(iss.Title(langStr)).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(accentFg), s.Grow(1))
					ui.Box().Style(s.Width(22), s.Height(22), s.Radius(11), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Label(copyFor(state.Lang.Get()).Cancel).OnClick(func() {
						state.SetIssue(nil)
					}).Children(func() {
						ui.Icon(iconX).Style(s.Width(12), s.Height(12), s.TextColor(tokInkMuted))
					})
				})
				if summary := strings.TrimSpace(iss.Summary(langStr)); summary != "" {
					ui.Text(summary).Style(s.FontSize(12), s.TextColor(tokInkSecondary), s.MaxLines(2))
				}
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
					for i, act := range iss.Actions {
						if i >= 3 {
							break
						}
						a := act
						if a.Kind == control.ActionDismiss && !a.Primary {
							continue
						}
						lbl := a.Label(langStr)
						if a.Kind == control.ActionRestartAfterTCC && buildflags.DisableSelfRelaunch {
							lbl = tccRestartButtonLabel(state.Lang.Get(), true)
						}
						if a.Primary {
							ui.Row().Style(stylePrimaryPillBtn).Label(lbl).OnClick(func() {
								if state.OnIssueAction != nil {
									state.OnIssueAction(a.Kind)
								}
							}).Children(func() {
								ui.Text(lbl).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")))
							})
						} else {
							ui.Row().Style(styleGhostPillBtn).Label(lbl).OnClick(func() {
								if state.OnIssueAction != nil {
									state.OnIssueAction(a.Kind)
								}
							}).Children(func() {
								ui.Text(lbl).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary))
							})
						}
					}
				})
			})
		})

		// 5. Sleek Right-Aligned ••• Liquid Glass Popover Menu (only rendered when MenuOpen==true).
		ui.Dynamic(func() {
			if state.MenuOpen == nil || !state.MenuOpen.Get() {
				return
			}
			c := copyFor(state.Lang.Get())
			closeMenu := func() { state.MenuOpen.Set(false) }

			menuItem := func(svg *ui.SVG, label string, accent s.Color, fn func()) {
				ui.Row().Style(liveBarMenuRow).Label(label).OnClick(func() {
					closeMenu()
					if fn != nil {
						fn()
					}
				}).Children(func() {
					ui.Icon(svg).Style(s.Width(15), s.Height(15), s.TextColor(accent))
					ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary))
				})
			}

			ui.Row().Style(s.Width(s.Fill)).Children(func() {
				ui.Spacer()
				ui.Column().Style(liveBarMenuCard).Material(glacierGlassMaterial(false)).Children(func() {
					menuItem(iconSliders, c.MenuControlCenter, tokAccent, state.OnOpenSetting)
					menuItem(iconShield, c.MenuPermissions, tokAccent, func() {
						if state.OnOpenPermissions != nil {
							state.OnOpenPermissions()
						} else if state.OnOpenSetting != nil {
							state.OnOpenSetting()
						}
					})
					menuItem(iconLayers, c.MenuSandboxes, tokInkSecondary, state.OnOpenGuide)
					menuItem(iconPlay, c.MenuReplay, tokInkSecondary, state.OnOpenReplay)
					if state.Phase.Get() == control.SessionPhaseActive {
						menuItem(iconPause, c.Interrupt, tokInkSecondary, state.OnInterrupt)
					}
					if !buildflags.DisableControlledExecution && state.LauncherConnected.Get() {
						renderGlacierDivider()
						if state.ExecMode.Get() {
							menuItem(iconZap, c.SwitchToTutor, tokStatusWarnFg, state.OnDisableExec)
						} else if state.ExecStarting != nil && state.ExecStarting.Get() {
							menuItem(iconZap, c.ExecStarting, tokInkMuted, nil)
						} else {
							menuItem(iconZap, c.SwitchToExec, tokStatusWarnFg, func() {
								state.ConsentPending.Set(true)
							})
						}
					}
					renderGlacierDivider()
					menuItem(iconSparkles, c.MenuSwitchLang, tokInkSecondary, func() {
						next := LangEN
						if state.Lang.Get() == LangEN {
							next = LangZH
						}
						state.Lang.Set(next)
						state.StatusText.Set(state.effectiveStatusText(next, state.Phase.Get()))
						if state.OnLangChange != nil {
							state.OnLangChange(next)
						}
					})
					menuItem(iconEyeOff, c.MenuHide, tokInkMuted, state.OnHide)
					if state.OnQuit != nil {
						menuItem(iconPower, c.TrayQuit, tokStatusDangerFg, state.OnQuit)
					}
				})
			})
		})
	})
}
