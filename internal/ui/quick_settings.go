package ui

import (
	"runtime"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/buildflags"
	"github.com/web-casa/divemakeup/internal/config"
)

const (
	// QuickSettingsDrawerWidth matches the compact floating IslandSheet drawer width.
	QuickSettingsDrawerWidth = 368
	// MaxCustomInstructionsRunes caps user-entered guidance instructions safely.
	MaxCustomInstructionsRunes = 2000
	defaultQuickSettingsVer    = "v0.7.11"
)

// QuickSettingsPage identifies the active page inside the inline Quick Settings drawer.
type QuickSettingsPage int

const (
	QSRoot QuickSettingsPage = iota
	QSYourAI
	QSSkills
	QSVoice
	QSSafety
	QSAccess
	QSShortcut
	QSMore
)

// QuickSettingsShowIn selects where Dive Makeup stays accessible in the OS chrome.
type QuickSettingsShowIn string

const (
	ShowInMenuBar QuickSettingsShowIn = "menubar"
	ShowInDock    QuickSettingsShowIn = "dock"
	ShowInBoth    QuickSettingsShowIn = "both"
)

// QuickSettingsAIModelCard describes a plain-language selectable AI model preset.
type QuickSettingsAIModelCard struct {
	ID          string
	Title       string
	Provider    string
	Subtitle    string
	Recommended bool
	Active      bool
	Configured  bool
}

// QuickSettingsSkillItem describes a built-in or installed community Desktop Skill for quick launch.
type QuickSettingsSkillItem struct {
	ID          string
	Name        string
	Description string
	Community   bool
}

// QuickSettingsState holds reactive signals and instant-apply callbacks for the 8-row Quick Settings drawer.
// Every control applies immediately on interaction — there is intentionally ZERO "Save" button.
type QuickSettingsState struct {
	Lang            *ui.Signal[Language]
	Theme           *ui.Signal[ThemeMode]
	Page            *ui.Signal[QuickSettingsPage]
	AppVersionLabel *ui.Signal[string]

	// Row 1: Your AI
	AIConfigured          *ui.Signal[bool]
	AISummary             *ui.Signal[string]
	RoutingPreset         *ui.Signal[string]
	ModelCards            *ui.Signal[[]QuickSettingsAIModelCard]
	ActiveSwitchNotice    *ui.Signal[string]
	OnSwitchAIModel       func(cardID string)
	OnRoutingPresetChange func(preset string)
	OnOpenAISetup         func()

	// Row 2: Desktop Skills
	AvailableSkillCount  *ui.Signal[int]
	ActiveSkillName      *ui.Signal[string]
	Skills               *ui.Signal[[]QuickSettingsSkillItem]
	OnRunSkill           func(skillID string)
	OnStartSkillRecorder func()
	OnOpenSkillsManager  func()

	// Row 3: Voice & Sound
	VoiceEnabled         *ui.Signal[bool]
	MicPermissionOK      *ui.Signal[bool]
	AutoListen           *ui.Signal[bool]
	EarconsEnabled       *ui.Signal[bool]
	OnVoiceEnabledChange func(enabled bool)
	OnAutoListenChange   func(enabled bool)
	OnEarconsChange      func(enabled bool)
	OnLangChange         func(lang Language)

	// Row 4: Safety
	ExecMode               *ui.Signal[bool]
	ApprovalTier           *ui.Signal[string]
	ConfirmingFullAuto     *ui.Signal[bool]
	LauncherConnected      *ui.Signal[bool]
	ExecPermNeeded         *ui.Signal[string]
	CloudConsentActive     *ui.Signal[bool]
	CloudConsentSummary    *ui.Signal[string]
	SessionBudgetSummary   *ui.Signal[string]
	WindowLockEnabled      *ui.Signal[bool]
	LockedAppLabel         *ui.Signal[string]
	OnToggleWindowLock     func(enabled bool)
	OnSelectExecPreset     func(mode config.ExecutionStartupMode, tier config.ApprovalPolicyTier)
	OnOpenExecPermSettings func(target string)
	OnRetryEnableExec      func()
	OnRevokeAIConsent      func()
	fullAutoGesture        fullAutoConfirmGesture

	// Row 5: Access
	ShowExecPermRows     bool
	ScreenPermissionOK   *ui.Signal[bool]
	SelfCheckReport      *ui.Signal[*SelfCheckReport]
	SelfCheckRunning     *ui.Signal[bool]
	OnRunSelfCheck       func()
	OnOpenOSSettings     func(target string) // "screen" or "mic"
	OnRevealAppInFinder  func()
	OnRefreshPermissions func()

	// Row 6: Shortcut
	ShortcutLabel        *ui.Signal[string]
	OnOpenShortcutEditor func()

	// Row 7: Show in + Open at login + AI Cursor & Motion
	ShowIn                *ui.Signal[QuickSettingsShowIn]
	OpenAtLogin           *ui.Signal[bool]
	ActionMotionMode      *ui.Signal[config.ActionMotionMode]
	OnShowInChange        func(mode QuickSettingsShowIn)
	OnOpenAtLoginChange   func(enabled bool)
	OnSetActionMotionMode func(mode config.ActionMotionMode)

	// Row 8: More
	CustomInstructions         *ui.Signal[string]
	OnCustomInstructionsChange func(text string)
	OnOpenFullSettings         func()
	OnCheckUpdates             func()
	OnRerunOnboarding          func()

	OnPageChange func(page QuickSettingsPage)

	lastAppliedInstructions string
	customInstrPending      bool
}

// NewQuickSettingsState initializes QuickSettingsState with its own language signal.
func NewQuickSettingsState(lang Language) *QuickSettingsState {
	return NewQuickSettingsStateWithLang(ui.NewSignal(lang))
}

// NewQuickSettingsStateWithLang initializes QuickSettingsState sharing an externally owned language signal.
func NewQuickSettingsStateWithLang(langSig *ui.Signal[Language]) *QuickSettingsState {
	if langSig == nil {
		langSig = ui.NewSignal(LangZH)
	}
	return &QuickSettingsState{
		Lang:                 langSig,
		Theme:                ui.NewSignal(ThemeLight),
		Page:                 ui.NewSignal(QSRoot),
		AppVersionLabel:      ui.NewSignal(defaultQuickSettingsVer),
		AIConfigured:         ui.NewSignal(false),
		AISummary:            ui.NewSignal(""),
		RoutingPreset:        ui.NewSignal("balanced"),
		ModelCards:           ui.NewSignalFunc[[]QuickSettingsAIModelCard](nil, slices.Equal),
		ActiveSwitchNotice:   ui.NewSignal(""),
		AvailableSkillCount:  ui.NewSignal(13),
		ActiveSkillName:      ui.NewSignal(""),
		Skills:               ui.NewSignalFunc[[]QuickSettingsSkillItem](nil, slices.Equal),
		VoiceEnabled:         ui.NewSignal(true),
		MicPermissionOK:      ui.NewSignal(false),
		AutoListen:           ui.NewSignal(false),
		EarconsEnabled:       ui.NewSignal(true),
		ExecMode:             ui.NewSignal(false),
		ApprovalTier:         ui.NewSignal("relaxed_safe"),
		ConfirmingFullAuto:   ui.NewSignal(false),
		LauncherConnected:    ui.NewSignal(false),
		ExecPermNeeded:       ui.NewSignal(""),
		CloudConsentActive:   ui.NewSignal(false),
		CloudConsentSummary:  ui.NewSignal(""),
		SessionBudgetSummary: ui.NewSignal(""),
		WindowLockEnabled:    ui.NewSignal(false),
		LockedAppLabel:       ui.NewSignal(""),
		ShowExecPermRows:     runtime.GOOS == "darwin",
		ScreenPermissionOK:   ui.NewSignal(false),
		SelfCheckReport:      ui.NewSignal[*SelfCheckReport](nil),
		SelfCheckRunning:     ui.NewSignal(false),
		ShortcutLabel:        ui.NewSignal(defaultShortcutForOS(runtime.GOOS)),
		ShowIn:               ui.NewSignal(ShowInBoth),
		OpenAtLogin:          ui.NewSignal(false),
		ActionMotionMode:     ui.NewSignal(config.ActionMotionFollowSystem),
		CustomInstructions:   ui.NewSignal(""),
	}
}

func defaultShortcutForOS(goos string) string {
	return formatShortcutDisplayLabelForOS(config.DefaultTogglePTTHotkey, goos)
}

func showInLabelsForOS(lang Language, goos string) (menuBar, dock, both string) {
	v := v070For(lang)
	if goos == "darwin" {
		return v.QSShowInMenuBar, v.QSShowInDock, v.QSShowInBoth
	}
	return v.QSShowInTray, v.QSShowInTaskbar, v.QSShowInBoth
}

func clampRunes(text string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes])
}

func defaultQuickSettingsAIModelCards(lang Language) []QuickSettingsAIModelCard {
	v := v070For(lang)
	bailianCard := QuickSettingsAIModelCard{
		ID:       "bailian_qwen38",
		Title:    v.OnbPlatformBailian + " · Qwen3.8",
		Provider: v071Label(lang, "provider_bailian_name"),
		Subtitle: v.QSCardBailianSub,
	}
	geminiCard := QuickSettingsAIModelCard{
		ID:       "gemini_4_live",
		Title:    "Google · Gemini 4 Live",
		Provider: "Google",
		Subtitle: v.QSCardGeminiSub,
	}
	openaiCard := QuickSettingsAIModelCard{
		ID:       "openai_realtime",
		Title:    "OpenAI · Realtime 2.1",
		Provider: "OpenAI",
		Subtitle: v.QSCardOpenAISub,
	}
	if defaultMultiPlatform(lang) == config.PlatformBailian {
		bailianCard.Recommended = true
		return []QuickSettingsAIModelCard{bailianCard, geminiCard, openaiCard}
	}
	geminiCard.Recommended = true
	return []QuickSettingsAIModelCard{geminiCard, bailianCard, openaiCard}
}

func (st *QuickSettingsState) effectiveLang() Language {
	if st == nil || st.Lang == nil {
		return LangZH
	}
	return st.Lang.Get()
}

func (st *QuickSettingsState) effectiveVersion() string {
	if st != nil && st.AppVersionLabel != nil {
		if v := strings.TrimSpace(st.AppVersionLabel.Get()); v != "" {
			return v
		}
	}
	return defaultQuickSettingsVer
}

func (st *QuickSettingsState) effectiveShortcut() string {
	if st != nil && st.ShortcutLabel != nil {
		if v := strings.TrimSpace(st.ShortcutLabel.Get()); v != "" {
			return v
		}
	}
	return defaultShortcutForOS(runtime.GOOS)
}

func (st *QuickSettingsState) goPage(p QuickSettingsPage) {
	if st == nil || st.Page == nil {
		return
	}
	if st.ConfirmingFullAuto != nil && st.ConfirmingFullAuto.Peek() {
		st.ConfirmingFullAuto.Set(false)
	}
	st.fullAutoGesture.reset()
	st.Page.Set(p)
	if st.OnPageChange != nil {
		st.OnPageChange(p)
	}
}

// MarkCustomInstructionsApplied records the last successfully persisted custom instructions text
// so failed or debounced saves can retry honestly on subsequent edits or blur.
func (st *QuickSettingsState) MarkCustomInstructionsApplied(text string) {
	if st == nil {
		return
	}
	st.lastAppliedInstructions = clampRunes(text, MaxCustomInstructionsRunes)
	if st.CustomInstructions == nil || clampRunes(st.CustomInstructions.Peek(), MaxCustomInstructionsRunes) == st.lastAppliedInstructions {
		st.customInstrPending = false
	}
}

func (st *QuickSettingsState) applyCustomInstructions() {
	if st == nil || st.CustomInstructions == nil {
		return
	}
	raw := st.CustomInstructions.Peek()
	clamped := clampRunes(raw, MaxCustomInstructionsRunes)
	if clamped != raw {
		st.CustomInstructions.Set(clamped)
	}
	if clamped == st.lastAppliedInstructions && !st.customInstrPending {
		return
	}
	if st.OnCustomInstructionsChange != nil {
		st.customInstrPending = true
		st.OnCustomInstructionsChange(clamped)
		return
	}
	st.lastAppliedInstructions = clamped
	st.customInstrPending = false
}

// QuickSettingsDesiredHeightWithConfirm returns the tight non-clipping height for a Quick Settings
// page given build/platform capabilities, permission banner visibility, and whether the inline
// Full Auto confirmation banner is expanded.
func QuickSettingsDesiredHeightWithConfirm(page QuickSettingsPage, masReadOnly bool, showExecPermRows bool, hasPermNeeded bool, confirmingFullAuto bool) int {
	switch page {
	case QSYourAI:
		return 418
	case QSSkills:
		return 370
	case QSVoice:
		return 310
	case QSSafety:
		if masReadOnly {
			return 190
		}
		h := 396
		if hasPermNeeded {
			h += 56
		}
		if confirmingFullAuto {
			h += 108
		}
		return h
	case QSAccess:
		if !masReadOnly && showExecPermRows {
			return 556
		}
		return 488
	case QSShortcut:
		return 230
	case QSMore:
		return 440
	default:
		if masReadOnly {
			return 524 // 8 crisp rows matching ~/jietu/002.png + compact motion cycle control with >= 13px typography.
		}
		h := 648 // Inline 4-mode Operation Safety selector + One window only toggle on QSRoot.
		if confirmingFullAuto {
			h += 108
		}
		return h
	}
}

// QuickSettingsDesiredHeightFor returns the tight non-clipping height for a Quick Settings page
// given build/platform capabilities and whether an execution permission banner is currently visible.
func QuickSettingsDesiredHeightFor(page QuickSettingsPage, masReadOnly bool, showExecPermRows bool, hasPermNeeded bool) int {
	return QuickSettingsDesiredHeightWithConfirm(page, masReadOnly, showExecPermRows, hasPermNeeded, false)
}

// QuickSettingsDesiredHeight returns the tight non-clipping height for each drawer page.
func QuickSettingsDesiredHeight(page QuickSettingsPage) int {
	return QuickSettingsDesiredHeightFor(page, buildflags.DisableControlledExecution, runtime.GOOS == "darwin", true)
}

func nextActionMotionMode(mode config.ActionMotionMode) config.ActionMotionMode {
	switch mode {
	case config.ActionMotionFollowSystem:
		return config.ActionMotionFull
	case config.ActionMotionFull:
		return config.ActionMotionSubtle
	case config.ActionMotionSubtle:
		return config.ActionMotionOff
	case config.ActionMotionOff:
		return config.ActionMotionFollowSystem
	default:
		return config.ActionMotionFull
	}
}

func actionMotionModeLabel(lang Language, mode config.ActionMotionMode) string {
	c := copyFor(lang)
	switch mode {
	case config.ActionMotionFull:
		return c.ActionMotionFull
	case config.ActionMotionSubtle:
		return c.ActionMotionSubtle
	case config.ActionMotionOff:
		return c.ActionMotionOff
	default:
		return c.ActionMotionFollowSystem
	}
}

var (
	qsGearIconSVG  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1Z"/></svg>`))
	qsChevronRight = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="9 6 15 12 9 18"/></svg>`))
	qsChevronLeft  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="15 6 9 12 15 18"/></svg>`))
)

// RenderQuickSettings renders the inline 8-row instant-apply Quick Settings drawer
// modeled on ~/jietu/002.png using Glacier Ceramic tokens and platform-adaptive radii.
func RenderQuickSettings(state *QuickSettingsState) {
	if state == nil {
		return
	}
	rad := ActiveRadiusSpec()
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(
			s.Width(s.Fill),
			s.Padding(s.Pad(4, 6, 8, 6)),
			s.Gap(2),
			s.Radius(rad.Card),
		).Children(func() {
			ui.Dynamic(func() {
				page := QSRoot
				if state.Page != nil {
					page = state.Page.Get()
				}
				switch page {
				case QSYourAI:
					renderQSYourAI(state, rad)
				case QSSkills:
					renderQSSkills(state, rad)
				case QSVoice:
					renderQSVoice(state, rad)
				case QSSafety:
					renderQSSafety(state, rad)
				case QSAccess:
					renderQSAccess(state, rad)
				case QSShortcut:
					renderQSShortcut(state, rad)
				case QSMore:
					renderQSMore(state, rad)
				default:
					renderQSRoot(state, rad)
				}
			})
		})
	})
}

func renderQSRow(title, subtitle string, subColor s.Color, trailingText string, rad RadiusSpec, onClick func()) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(s.Pad(6, 12)),
		s.Gap(8),
		s.Align(s.Center),
		s.Radius(rad.Input),
		s.Background(s.Transparent),
		s.Cursor(s.CursorPointer),
		motionState,
		s.Hover(s.Background(tokSurfaceHover)),
	).Label(title).OnClick(onClick).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(
				s.FontSize(14),
				s.FontWeight(s.Medium),
				s.TextColor(tokInkPrimary),
				s.NoWrap(true),
			)
			if strings.TrimSpace(subtitle) != "" {
				ui.Text(subtitle).Style(
					s.FontSize(CaptionFontSize),
					s.TextColor(subColor),
					s.MaxLines(1),
				)
			}
		})
		if trailingText != "" {
			ui.Text(trailingText).Style(
				s.FontSize(CaptionFontSize),
				s.TextColor(tokInkMuted),
				s.NoWrap(true),
			)
		}
		ui.Icon(qsChevronRight).Style(s.Width(14), s.Height(14), s.TextColor(tokInkMuted), s.NoShrink(true))
	})
}

func renderQSSubHeader(state *QuickSettingsState, title string, rad RadiusSpec) {
	backLbl := v070For(state.effectiveLang()).QSBack
	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(s.Pad(4, 6, 8, 4)),
		s.Gap(6),
		s.Align(s.Center),
	).Children(func() {
		ui.Row().Style(
			s.Padding(s.Pad(5, 8)),
			s.Gap(4),
			s.Align(s.Center),
			s.Radius(rad.Button),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(tokSurfaceHover)),
		).Label(backLbl).OnClick(func() {
			state.goPage(QSRoot)
		}).Children(func() {
			ui.Icon(qsChevronLeft).Style(s.Width(15), s.Height(15), s.TextColor(tokInkSecondary))
			ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary))
		})
	})
	renderGlacierDivider()
}

func renderQSRoot(state *QuickSettingsState, rad RadiusSpec) {
	lang := state.effectiveLang()
	v := v070For(lang)

	// Row 1: Your AI
	aiTitle, aiSub, aiColor := v.QSYourAI, v.QSAINotSetUp, tokStatusWarnFg
	if state.AIConfigured != nil && state.AIConfigured.Get() {
		aiColor = tokInkMuted
		summary := ""
		if state.AISummary != nil {
			summary = strings.TrimSpace(state.AISummary.Get())
		}
		if summary != "" {
			aiSub = summary
		} else {
			aiSub = v.QSAIConnected
		}
	}
	renderQSRow(aiTitle, aiSub, aiColor, "", rad, func() { state.goPage(QSYourAI) })
	renderGlacierDivider()

	// Row 2: Desktop Skills
	skillsTitle := v.QSDesktopSkills
	activeSkill := ""
	if state.ActiveSkillName != nil {
		activeSkill = strings.TrimSpace(state.ActiveSkillName.Get())
	}
	skillsSub := activeSkill
	if skillsSub == "" {
		cnt := 0
		if state.AvailableSkillCount != nil {
			cnt = state.AvailableSkillCount.Get()
		}
		skillsSub = formatQSSkillsAvail(lang, cnt)
	}
	renderQSRow(skillsTitle, skillsSub, tokInkMuted, "", rad, func() { state.goPage(QSSkills) })
	renderGlacierDivider()

	// Row 3: Voice & Sound
	voiceTitle, voiceSub := v.QSVoiceSound, v.QSVoiceTextOnly
	if state.VoiceEnabled != nil && state.VoiceEnabled.Get() {
		voiceSub = v.QSVoiceEnabled
	}
	renderQSRow(voiceTitle, voiceSub, tokInkMuted, "", rad, func() { state.goPage(QSVoice) })
	renderGlacierDivider()

	// Row 4: Safety (inline 4-mode selector on direct builds; compact read-only row on MAS builds)
	if buildflags.DisableControlledExecution {
		safetyTitle, safetySub, safetyColor := v.QSSafety, v.QSSafetyRO, tokInkMuted
		if state.CloudConsentActive != nil && state.CloudConsentActive.Get() {
			safetySub = v.QSSafetyROCloud
		}
		renderQSRow(safetyTitle, safetySub, safetyColor, "", rad, func() { state.goPage(QSSafety) })
	} else {
		renderSafetyModeSelector(state, rad, lang, true)
		renderWindowLockToggleRow(state, lang, s.Pad(2, 12, 4, 12))
	}
	renderGlacierDivider()

	// Row 5: Access
	accessTitle := v.QSAccess
	screenOK := state.ScreenPermissionOK != nil && state.ScreenPermissionOK.Get()
	micOK := state.MicPermissionOK != nil && state.MicPermissionOK.Get()
	voiceOff := state.VoiceEnabled != nil && !state.VoiceEnabled.Get()
	accessSub, accessColor := v.QSAccessNeedsAttention, tokStatusWarnFg
	if screenOK && (micOK || voiceOff) {
		accessColor = tokStatusOKFg
		accessSub = v.QSAccessAllSet
	}
	renderQSRow(accessTitle, accessSub, accessColor, "", rad, func() { state.goPage(QSAccess) })
	renderGlacierDivider()

	// Row 6: Shortcut
	shortcutTitle := v.QSShortcut
	renderQSRow(shortcutTitle, state.effectiveShortcut(), tokInkMuted, "", rad, func() { state.goPage(QSShortcut) })
	renderGlacierDivider()

	// Row 7: Inline "Show in" segmented control + "Open at login" toggle (instant-apply, zero Save).
	showTitle := v.QSShowIn
	loginTitle := v.QSOpenAtLogin
	lblMenu, lblDock, lblBoth := showInLabelsForOS(lang, runtime.GOOS)
	curShow := ShowInBoth
	if state.ShowIn != nil {
		curShow = state.ShowIn.Get()
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(s.Pad(5, 12)), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(showTitle).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
			ui.Spacer()
			ui.Row().Style(
				s.Padding(2),
				s.Gap(2),
				s.Radius(rad.Segment),
				s.Background(tokSurfaceSubtle),
				s.BorderWidth(1),
				s.BorderColor(tokBorder),
			).Children(func() {
				seg := func(val QuickSettingsShowIn, lbl string) {
					selected := curShow == val
					bg := s.Transparent
					fg := tokInkSecondary
					fw := s.Medium
					if selected {
						bg = tokSurface
						fg = tokInkPrimary
						fw = s.Semibold
					}
					ui.Box().Style(
						s.Padding(s.Pad(4, 9)),
						s.Radius(max(rad.Segment-2, 4)),
						s.Background(bg),
						s.Cursor(s.CursorPointer),
						motionState,
					).Label(lbl).OnClick(func() {
						if state.ShowIn != nil {
							state.ShowIn.Set(val)
						}
						if state.OnShowInChange != nil {
							state.OnShowInChange(val)
						}
					}).Children(func() {
						ui.Text(lbl).Style(s.FontSize(CaptionFontSize), s.FontWeight(fw), s.TextColor(fg), s.NoWrap(true))
					})
				}
				seg(ShowInMenuBar, lblMenu)
				seg(ShowInDock, lblDock)
				seg(ShowInBoth, lblBoth)
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(loginTitle).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.Grow(1))
			if state.OpenAtLogin != nil {
				ui.Switch(state.OpenAtLogin, "").Label(loginTitle).OnChange(func() {
					if state.OnOpenAtLoginChange != nil {
						state.OnOpenAtLoginChange(state.OpenAtLogin.Get())
					}
				})
			}
		})
		if state.ActionMotionMode != nil {
			motionCopy := copyFor(lang)
			curMode := state.ActionMotionMode.Get()
			curModeLbl := actionMotionModeLabel(lang, curMode)
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(motionCopy.SettingsActionMotion).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.Grow(1))
				ui.Row().Style(styleGhostPillBtn, s.Padding(s.Pad(4, 10)), s.Radius(rad.Button)).Label(motionCopy.SettingsActionMotion + ": " + curModeLbl).OnClick(func() {
					next := nextActionMotionMode(state.ActionMotionMode.Get())
					state.ActionMotionMode.Set(next)
					if state.OnSetActionMotionMode != nil {
						state.OnSetActionMotionMode(next)
					}
				}).Children(func() {
					ui.Text(curModeLbl).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
				})
			})
		}
	})
	renderGlacierDivider()

	// Row 8: More (version >)
	moreTitle := v.QSMore
	renderQSRow(moreTitle, "", tokInkMuted, state.effectiveVersion(), rad, func() { state.goPage(QSMore) })
}

func renderQSYourAI(state *QuickSettingsState, rad RadiusSpec) {
	lang := state.effectiveLang()
	v := v070For(lang)
	title := v.QSYourAI
	note := v.QSAISwitchNote
	setupBtn := v.QSAIConfigureKeyBtn
	recLabel := v.QSAISuggested
	renderQSSubHeader(state, title, rad)

	ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(358)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(s.Pad(8, 6)), s.Gap(8)).Children(func() {
			// Speed / routing preset row.
			presetLbl := v.QSResponseStyle
			pFast, pBal, pSmart := v.QSStyleFast, v.QSStyleBalanced, v.QSStyleThorough
			curPreset := "balanced"
			if state.RoutingPreset != nil && state.RoutingPreset.Get() != "" {
				curPreset = state.RoutingPreset.Get()
			}
			ui.Row().Style(s.Width(s.Fill), s.Padding(s.Pad(2, 4)), s.Align(s.Center)).Children(func() {
				ui.Text(presetLbl).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkSecondary))
				ui.Spacer()
				ui.Row().Style(s.Padding(2), s.Gap(2), s.Radius(rad.Segment), s.Background(tokSurfaceSubtle), s.BorderWidth(1), s.BorderColor(tokBorder)).Children(func() {
					chip := func(id, lbl string) {
						active := curPreset == id
						bg := s.Transparent
						fg := tokInkSecondary
						if active {
							bg = tokSurface
							fg = tokInkPrimary
						}
						ui.Box().Style(s.Padding(s.Pad(3, 8)), s.Radius(max(rad.Segment-2, 4)), s.Background(bg), s.Cursor(s.CursorPointer)).Label(lbl).OnClick(func() {
							if state.RoutingPreset != nil {
								state.RoutingPreset.Set(id)
							}
							if state.OnRoutingPresetChange != nil {
								state.OnRoutingPresetChange(id)
							}
						}).Children(func() {
							ui.Text(lbl).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Medium), s.TextColor(fg), s.NoWrap(true))
						})
					}
					chip("fast", pFast)
					chip("balanced", pBal)
					chip("smart", pSmart)
				})
			})

			// Plain-language model cards.
			var cards []QuickSettingsAIModelCard
			if state.ModelCards != nil {
				cards = state.ModelCards.Get()
			}
			if len(cards) == 0 {
				cards = defaultQuickSettingsAIModelCards(lang)
			}
			for _, card := range cards {
				c := card
				borderCol := tokBorder
				bg := tokSurface
				if c.Active {
					borderCol = tokAccent
					bg = tokAccentSoft
				}
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(s.Pad(10, 12)),
					s.Gap(8),
					s.Align(s.Center),
					s.Radius(rad.Input),
					s.Background(bg),
					s.BorderWidth(1),
					s.BorderColor(borderCol),
					s.Cursor(s.CursorPointer),
					s.Hover(s.BorderColor(tokAccent)),
				).Label(c.Title).OnClick(func() {
					if state.OnSwitchAIModel != nil {
						state.OnSwitchAIModel(c.ID)
					}
				}).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Text(c.Title).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary))
							if c.Recommended {
								ui.Box().Style(s.Padding(s.Pad(2, 6)), s.Radius(6), s.Background(tokAccentSoft)).Children(func() {
									ui.Text(recLabel).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(tokAccentInk), s.NoWrap(true))
								})
							}
						})
						if c.Subtitle != "" {
							ui.Text(c.Subtitle).Style(s.FontSize(CaptionFontSize), s.TextColor(tokInkMuted), s.MaxLines(2))
						}
					})
					renderCheckCircle(c.Active)
				})
			}

			notice := note
			if state.ActiveSwitchNotice != nil {
				if custom := strings.TrimSpace(state.ActiveSwitchNotice.Get()); custom != "" {
					notice = custom
				}
			}
			ui.Text(notice).Style(s.FontSize(CaptionFontSize), s.TextColor(tokInkMuted))

			ui.Row().Style(stylePrimaryPillBtn, s.Width(s.Fill), s.Radius(rad.Button)).Label(setupBtn).OnClick(func() {
				if state.OnOpenAISetup != nil {
					state.OnOpenAISetup()
				}
			}).Children(func() {
				ui.Text(setupBtn).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")))
			})
		})
	})
}

func renderQSSkills(state *QuickSettingsState, rad RadiusSpec) {
	lang := state.effectiveLang()
	v := v070For(lang)
	title, recBtn, mgrBtn, emptyTxt, commBadge := v.QSDesktopSkills, v.QSSkillsRecordBtn, v.QSSkillsManagerBtn, v.QSSkillsEmpty, v.QSSkillsCommunity
	renderQSSubHeader(state, title, rad)

	ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(310)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(s.Pad(8, 6)), s.Gap(8)).Children(func() {
			var items []QuickSettingsSkillItem
			if state.Skills != nil {
				items = state.Skills.Get()
			}
			if len(items) == 0 {
				ui.Text(emptyTxt).Style(s.FontSize(CaptionFontSize), s.TextColor(tokInkMuted))
			} else {
				for _, it := range items {
					sk := it
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(s.Pad(9, 12)),
						s.Gap(8),
						s.Align(s.Center),
						s.Radius(rad.Input),
						s.Background(tokSurface),
						s.BorderWidth(1),
						s.BorderColor(tokBorder),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(tokSurfaceHover)),
					).Label(sk.Name).OnClick(func() {
						if state.OnRunSkill != nil {
							state.OnRunSkill(sk.ID)
						}
					}).Children(func() {
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
								ui.Text(sk.Name).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.MaxLines(1))
								if sk.Community {
									ui.Box().Style(s.Padding(s.Pad(1, 6)), s.Radius(6), s.Background(tokSurfaceSubtle)).Children(func() {
										ui.Text(commBadge).Style(s.FontSize(CaptionFontSize), s.TextColor(tokInkSecondary), s.NoWrap(true))
									})
								}
							})
							if sk.Description != "" {
								ui.Text(sk.Description).Style(s.FontSize(CaptionFontSize), s.TextColor(tokInkMuted), s.MaxLines(1))
							}
						})
						ui.Icon(iconPlay).Style(s.Width(14), s.Height(14), s.TextColor(tokAccent), s.NoShrink(true))
					})
				}
			}

			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Row().Style(styleGhostPillBtn, s.Grow(1), s.Radius(rad.Button)).Label(recBtn).OnClick(func() {
					if state.OnStartSkillRecorder != nil {
						state.OnStartSkillRecorder()
					}
				}).Children(func() {
					ui.Text(recBtn).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
				})
				ui.Row().Style(stylePrimaryPillBtn, s.Grow(1), s.Radius(rad.Button)).Label(mgrBtn).OnClick(func() {
					if state.OnOpenSkillsManager != nil {
						state.OnOpenSkillsManager()
					}
				}).Children(func() {
					ui.Text(mgrBtn).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
				})
			})
		})
	})
}

func renderQSVoice(state *QuickSettingsState, rad RadiusSpec) {
	lang := state.effectiveLang()
	v := v070For(lang)
	title := v.QSVoiceSound
	voiceLbl := v.QSVoiceModeLabel
	langLbl := v.QSLangLabel
	micLbl := v.QSMicLabel
	micStatus := v.QSMicNotAllowed
	autoLbl := v.QSAutoListenLabel
	earconLbl := v.QSEarconsLabel
	micColor := tokStatusWarnFg
	if state.MicPermissionOK != nil && state.MicPermissionOK.Get() {
		micColor = tokStatusOKFg
		micStatus = v.QSMicReady
	}
	renderQSSubHeader(state, title, rad)

	ui.Column().Style(s.Width(s.Fill), s.Padding(s.Pad(10, 12)), s.Gap(12)).Children(func() {
		// Language switcher (cycles cleanly through all 8 supported concrete languages).
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(langLbl).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.Grow(1))
			nextLang, _ := nextConcreteLanguage(lang)
			curLbl := nativeLanguageLabel(lang)
			ui.Row().Style(styleGhostPillBtn, s.Padding(s.Pad(5, 12)), s.Radius(rad.Button)).Label(curLbl).OnClick(func() {
				if state.Lang != nil {
					state.Lang.Set(nextLang)
				}
				if state.OnLangChange != nil {
					state.OnLangChange(nextLang)
				}
			}).Children(func() {
				ui.Text(curLbl).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
			})
		})
		// Mic status
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(micLbl).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.Grow(1))
			ui.Text(micStatus).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(micColor))
		})
		// Voice enabled toggle
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(voiceLbl).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.Grow(1))
			if state.VoiceEnabled != nil {
				ui.Switch(state.VoiceEnabled, "").Label(voiceLbl).OnChange(func() {
					if state.OnVoiceEnabledChange != nil {
						state.OnVoiceEnabledChange(state.VoiceEnabled.Get())
					}
				})
			}
		})
		// Auto-listen toggle
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(autoLbl).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.Grow(1))
			if state.AutoListen != nil {
				ui.Switch(state.AutoListen, "").Label(autoLbl).OnChange(func() {
					if state.OnAutoListenChange != nil {
						state.OnAutoListenChange(state.AutoListen.Get())
					}
				})
			}
		})
		// Earcons sound cues toggle
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(earconLbl).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.Grow(1))
			if state.EarconsEnabled != nil {
				ui.Switch(state.EarconsEnabled, "").Label(earconLbl).OnChange(func() {
					if state.OnEarconsChange != nil {
						state.OnEarconsChange(state.EarconsEnabled.Get())
					}
				})
			}
		})
	})
}

type fullAutoConfirmGesture struct {
	pressed       bool
	releasedReady bool
	releasedAt    time.Time
}

func (g *fullAutoConfirmGesture) reset() {
	if g == nil {
		return
	}
	g.pressed = false
	g.releasedReady = false
	g.releasedAt = time.Time{}
}

func (g *fullAutoConfirmGesture) handlePointer(ev ui.PointerEvent) {
	if g == nil {
		return
	}
	switch ev.Kind {
	case ui.PointerPress:
		if ev.Button == 0 {
			g.pressed = true
			g.releasedReady = false
			g.releasedAt = time.Time{}
		} else {
			g.reset()
		}
	case ui.PointerRelease:
		if ev.Button == 0 && g.pressed {
			g.pressed = false
			g.releasedReady = true
			g.releasedAt = time.Now()
		} else {
			g.reset()
		}
	case ui.PointerCancel:
		g.reset()
	}
}

func (g *fullAutoConfirmGesture) consumeClick() bool {
	if g == nil || !g.releasedReady {
		g.reset()
		return false
	}
	elapsed := time.Since(g.releasedAt)
	g.reset()
	return elapsed >= 0 && elapsed <= 250*time.Millisecond
}

func renderFullAutoConfirmBanner(lang Language, rad RadiusSpec, gesture *fullAutoConfirmGesture, onCancel, onConfirm func()) {
	v78 := v078For(lang)
	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(s.Pad(8, 10)),
		s.Gap(8),
		s.Radius(rad.Input),
		s.Background(tokStatusWarnBg),
		s.BorderWidth(1),
		s.BorderColor(s.LightDark(s.Hex("#FDE68A"), s.RGBA(245, 158, 11, 0.38))),
	).Children(func() {
		ui.Text(v78.FullAutoConfirmBody).Style(
			s.FontSize(12),
			s.TextColor(tokStatusWarnFg),
		)
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Justify(s.End)).Children(func() {
			ui.Row().Style(
				styleGhostPillBtn,
				s.Padding(s.Pad(5, 10)),
				s.Radius(rad.Button),
				s.NoShrink(true),
			).Label(v78.FullAutoConfirmCancel).OnClick(func() {
				if gesture != nil {
					gesture.reset()
				}
				if onCancel != nil {
					onCancel()
				}
			}).Children(func() {
				ui.Text(v78.FullAutoConfirmCancel).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
			})
			ui.Row().Style(
				s.Padding(s.Pad(5, 12)),
				s.Radius(rad.Button),
				s.NoShrink(true),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Background(s.Hex("#7C3AED")),
				s.BorderWidth(1),
				s.BorderColor(s.Hex("#F43F5E")),
				s.Cursor(s.CursorPointer),
				s.Pressed(s.Scale(0.97)),
			).Label(v78.FullAutoConfirmBtn).OnKey(func(k ui.KeyEvent) bool {
				if k.Key == ui.KeyEnter || k.Key == ui.KeySpace {
					if gesture != nil {
						gesture.reset()
					}
					return true
				}
				return false
			}).OnKeyUp(func(k ui.KeyEvent) bool {
				if k.Key == ui.KeyEnter || k.Key == ui.KeySpace {
					if gesture != nil {
						gesture.reset()
					}
					return true
				}
				return false
			}).OnFocus(func(focused bool) {
				if !focused && gesture != nil {
					gesture.reset()
				}
			}).OnPointer(func(ev ui.PointerEvent) {
				if gesture != nil {
					gesture.handlePointer(ev)
				}
			}).OnClick(func() {
				if gesture != nil && !gesture.consumeClick() {
					return
				}
				if onConfirm != nil {
					onConfirm()
				}
			}).Children(func() {
				ui.Text(v78.FullAutoConfirmBtn).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
			})
		})
	})
}

func renderSafetyModeSelector(state *QuickSettingsState, rad RadiusSpec, lang Language, showHeader bool) {
	v := v070For(lang)
	v76 := v076For(lang)
	v78 := v078For(lang)

	execOn := state.ExecMode != nil && state.ExecMode.Get()
	rawTier := ""
	if state.ApprovalTier != nil {
		rawTier = strings.ToLower(strings.TrimSpace(state.ApprovalTier.Get()))
	}
	curTier := config.ApprovalPolicyTier(normalizeKnownApprovalTier(rawTier))
	isFullAuto := execOn && curTier == config.ApprovalPolicyFullAuto
	isAuto := execOn && (rawTier == "" || rawTier == string(config.ApprovalPolicyRelaxedSafe))
	isApproval := execOn && !isFullAuto && !isAuto
	isReadOnly := !execOn

	approvalTier := curTier
	if approvalTier != config.ApprovalPolicyStandard && approvalTier != config.ApprovalPolicyStrict {
		approvalTier = config.ApprovalPolicyStandard
	}

	var activeSummary string
	switch {
	case isFullAuto:
		activeSummary = v78.SafetySummaryFullAuto
	case isAuto:
		activeSummary = v78.SafetySummaryAuto
	case isApproval:
		activeSummary = v78.SafetySummaryApproval
	default:
		activeSummary = v78.SafetySummaryReadOnly
	}

	confirming := state.ConfirmingFullAuto != nil && state.ConfirmingFullAuto.Get()

	outerPad := s.Pad(0)
	if showHeader {
		outerPad = s.Pad(5, 12)
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(outerPad), s.Gap(4)).Children(func() {
		if showHeader {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Gap(6),
				s.Align(s.Center),
				s.Radius(rad.Input),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(tokSurfaceHover)),
			).Label(v.QSSafety).OnClick(func() {
				state.goPage(QSSafety)
			}).Children(func() {
				ui.Text(v.QSSafety).Style(
					s.FontSize(14),
					s.FontWeight(s.Medium),
					s.TextColor(tokInkPrimary),
					s.NoWrap(true),
				)
				ui.Spacer()
				ui.Icon(qsChevronRight).Style(s.Width(14), s.Height(14), s.TextColor(tokInkMuted), s.NoShrink(true))
			})
		}

		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(2),
			s.Gap(2),
			s.Radius(rad.Segment),
			s.Background(tokSurfaceSubtle),
			s.BorderWidth(1),
			s.BorderColor(tokBorder),
		).Children(func() {
			seg := func(label string, active bool, spec execModeBadgeVisualSpec, onTap func()) {
				bg := s.Transparent
				fg := tokInkSecondary
				border := s.Transparent
				fw := s.Medium
				if active {
					bg = spec.bg
					fg = spec.fg
					border = spec.border
					fw = s.Semibold
				}
				ui.Box().Style(
					s.Grow(1),
					s.Padding(s.Pad(5, 4)),
					s.Radius(max(rad.Segment-2, 4)),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Background(bg),
					s.BorderWidth(1),
					s.BorderColor(border),
					s.Cursor(s.CursorPointer),
					motionState,
				).Label(label).OnClick(onTap).Children(func() {
					ui.Text(label).Style(s.FontSize(12), s.FontWeight(fw), s.TextColor(fg), s.NoWrap(true))
				})
			}
			applyDirect := func(mode config.ExecutionStartupMode, nextTier config.ApprovalPolicyTier) {
				if state.ConfirmingFullAuto != nil {
					state.ConfirmingFullAuto.Set(false)
				}
				state.fullAutoGesture.reset()
				if state.OnSelectExecPreset != nil {
					state.OnSelectExecPreset(mode, nextTier)
				}
			}
			seg(v78.ModeBadgeFullAuto, isFullAuto, execModeBadgeVisual(lang, true, string(config.ApprovalPolicyFullAuto)), func() {
				if isFullAuto {
					return
				}
				state.fullAutoGesture.reset()
				if state.ConfirmingFullAuto != nil {
					state.ConfirmingFullAuto.Set(true)
				}
			})
			seg(v76.ModeBadgeAuto, isAuto, execModeBadgeVisual(lang, true, string(config.ApprovalPolicyRelaxedSafe)), func() {
				applyDirect(config.ExecutionModeAuto, config.ApprovalPolicyRelaxedSafe)
			})
			seg(v76.ModeBadgeApproval, isApproval, execModeBadgeVisual(lang, true, string(approvalTier)), func() {
				applyDirect(config.ExecutionModeApproval, approvalTier)
			})
			seg(v76.ModeBadgeReadOnly, isReadOnly, execModeBadgeVisual(lang, false, string(curTier)), func() {
				applyDirect(config.ExecutionModeReadOnly, curTier)
			})
		})

		ui.Text(activeSummary).Style(
			s.FontSize(12),
			s.TextColor(tokInkMuted),
			s.MaxLines(2),
		)

		if confirming {
			renderFullAutoConfirmBanner(lang, rad, &state.fullAutoGesture, func() {
				if state.ConfirmingFullAuto != nil {
					state.ConfirmingFullAuto.Set(false)
				}
			}, func() {
				if state.ConfirmingFullAuto != nil {
					state.ConfirmingFullAuto.Set(false)
				}
				if state.OnSelectExecPreset != nil {
					state.OnSelectExecPreset(config.ExecutionModeAuto, config.ApprovalPolicyFullAuto)
				}
			})
		}
	})
}

func renderWindowLockToggleRow(state *QuickSettingsState, lang Language, pad s.Edges) {
	if state == nil || state.WindowLockEnabled == nil || buildflags.DisableControlledExecution {
		return
	}
	lbl := v0710Label(lang, "win_lock_toggle")
	ui.Row().Style(s.Width(s.Fill), s.Padding(pad), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text(lbl).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
			if state.WindowLockEnabled.Get() && state.LockedAppLabel != nil {
				if appName := strings.TrimSpace(state.LockedAppLabel.Get()); appName != "" {
					ui.Text(appName).Style(s.FontSize(11.5), s.TextColor(tokAccentInk), s.MaxLines(1))
				}
			}
		})
		ui.Switch(state.WindowLockEnabled, "").Label(lbl).OnChange(func() {
			if state.OnToggleWindowLock != nil {
				state.OnToggleWindowLock(state.WindowLockEnabled.Get())
			}
		})
	})
}

func renderQSSafety(state *QuickSettingsState, rad RadiusSpec) {
	lang := state.effectiveLang()
	v := v070For(lang)
	v76 := v076For(lang)
	title := v.QSSafety
	floorTitle := v.QSSafetyFloorTitle
	floorBody := v.QSSafetyFloorBody
	revokeBtn := v.QSSafetyRevokeBtn
	budgetTitle := v.QSSafetyBudgetTitle
	budgetDef := v.QSSafetyBudgetDef
	consentOff := v.QSSafetyConsentOff
	renderQSSubHeader(state, title, rad)

	ui.Column().Style(s.Width(s.Fill), s.Padding(s.Pad(10, 12)), s.Gap(10)).Children(func() {
		if buildflags.DisableControlledExecution {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(s.Pad(8, 10)),
				s.Radius(rad.Input),
				s.Background(tokSurfaceSubtle),
				s.BorderWidth(1),
				s.BorderColor(tokBorder),
			).Children(func() {
				ui.Text(v76.ExecMASReadOnlyNote).Style(s.FontSize(CaptionFontSize), s.TextColor(tokInkSecondary))
			})
		} else {
			renderSafetyModeSelector(state, rad, lang, false)
			renderWindowLockToggleRow(state, lang, s.Pad(2, 0))

			if state.ExecPermNeeded != nil {
				if target := normalizeExecPermTarget(state.ExecPermNeeded.Get()); target != "" {
					ui.Column().Style(
						s.Width(s.Fill),
						s.Padding(s.Pad(8, 10)),
						s.Gap(6),
						s.Radius(rad.Input),
						s.Background(tokStatusWarnBg),
						s.BorderWidth(1),
						s.BorderColor(s.LightDark(s.Hex("#FDE68A"), s.RGBA(245, 158, 11, 0.38))),
					).Children(func() {
						ui.Text(execPermNeededDesc(lang, target)).Style(s.FontSize(CaptionFontSize), s.TextColor(tokStatusWarnFg))
						ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
							renderExecPermButtons(lang, target, rad, true, state.OnOpenExecPermSettings, state.OnRetryEnableExec)
						})
					})
				}
			}
		}

		ui.Column().Style(
			s.Width(s.Fill),
			s.Padding(s.Pad(10, 12)),
			s.Gap(4),
			s.Radius(rad.Input),
			s.Background(tokStatusOKBg),
		).Children(func() {
			ui.Text(floorTitle).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(tokStatusOKFg))
			ui.Text(floorBody).Style(s.FontSize(CaptionFontSize), s.TextColor(tokInkSecondary))
		})

		budgetTxt := budgetDef
		if state.SessionBudgetSummary != nil {
			if custom := strings.TrimSpace(state.SessionBudgetSummary.Get()); custom != "" {
				budgetTxt = custom
			}
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(budgetTitle).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary))
			ui.Spacer()
			ui.Text(budgetTxt).Style(s.FontSize(CaptionFontSize), s.TextColor(tokInkMuted))
		})

		consentActive := state.CloudConsentActive != nil && state.CloudConsentActive.Get()
		if consentActive {
			if state.CloudConsentSummary != nil {
				if sum := strings.TrimSpace(state.CloudConsentSummary.Get()); sum != "" {
					ui.Text(sum).Style(s.FontSize(CaptionFontSize), s.TextColor(tokInkSecondary))
				}
			}
			ui.Row().Style(styleDangerPillBtn, s.Width(s.Fill), s.Radius(rad.Button)).Label(revokeBtn).OnClick(func() {
				if state.OnRevokeAIConsent != nil {
					state.OnRevokeAIConsent()
				}
			}).Children(func() {
				ui.Text(revokeBtn).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(tokStatusDangerFg))
			})
		} else {
			ui.Text(consentOff).Style(s.FontSize(CaptionFontSize), s.TextColor(tokInkMuted))
		}
	})
}

func renderQSAccess(state *QuickSettingsState, rad RadiusSpec) {
	lang := state.effectiveLang()
	v := v070For(lang)
	title := v.QSAccess
	screenLbl := v.QSAccessScreenLabel
	micLbl := v.QSAccessMicLabel
	openBtn := v.QSAccessOpenBtn
	finderBtn := v.QSAccessFinderBtn
	refreshBtn := v.QSAccessRefreshBtn
	onTxt, offTxt, notReqTxt := v.QSAccessAllowed, v.QSAccessNotEnabled, v.QSAccessNotRequired
	screenOK := state.ScreenPermissionOK != nil && state.ScreenPermissionOK.Get()
	micOK := state.MicPermissionOK != nil && state.MicPermissionOK.Get()
	voiceOff := state.VoiceEnabled != nil && !state.VoiceEnabled.Get()

	renderQSSubHeader(state, title, rad)

	permRow := func(label string, ok bool, notRequired bool, target string) {
		statusTxt, col := offTxt, tokStatusWarnFg
		if ok {
			statusTxt, col = onTxt, tokStatusOKFg
		} else if notRequired {
			statusTxt, col = notReqTxt, tokInkMuted
		}
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(s.Pad(10, 12)),
			s.Gap(8),
			s.Align(s.Center),
			s.Radius(rad.Input),
			s.Background(tokSurface),
			s.BorderWidth(1),
			s.BorderColor(tokBorder),
		).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
				ui.Text(label).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary))
				ui.Text(statusTxt).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(col))
			})
			ui.Row().Style(styleGhostPillBtn, s.Padding(s.Pad(5, 10)), s.Radius(rad.Button)).Label(openBtn + " " + label).OnClick(func() {
				if state.OnOpenOSSettings != nil {
					state.OnOpenOSSettings(target)
				}
			}).Children(func() {
				ui.Text(openBtn).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
			})
		})
	}

	ui.Column().Style(s.Width(s.Fill), s.Padding(s.Pad(8, 10)), s.Gap(6)).Children(func() {
		permRow(screenLbl, screenOK, false, "screen")
		permRow(micLbl, micOK, voiceOff, "mic")
		if !buildflags.DisableControlledExecution && state.ShowExecPermRows {
			v76 := v076For(lang)
			execPermRow := func(label, target string) {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(s.Pad(6, 10)),
					s.Gap(8),
					s.Align(s.Center),
					s.Radius(rad.Input),
					s.Background(tokSurface),
					s.BorderWidth(1),
					s.BorderColor(tokBorder),
				).Children(func() {
					ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
						ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary))
						ui.Text(v76.AccessExecPermSub).Style(s.FontSize(11.5), s.TextColor(tokInkMuted))
					})
					ui.Row().Style(styleGhostPillBtn, s.Padding(s.Pad(4, 9)), s.Radius(rad.Button)).Label(openBtn + " " + label).OnClick(func() {
						if state.OnOpenExecPermSettings != nil {
							state.OnOpenExecPermSettings(target)
						}
					}).Children(func() {
						ui.Text(openBtn).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
					})
				})
			}
			execPermRow(v76.AccessAccessibilityLabel, "accessibility")
			execPermRow(v76.AccessInputMonLabel, "input_monitoring")
		}
		renderSelfCheckCard(lang, state.SelfCheckReport, state.SelfCheckRunning, rad, true, state.OnRunSelfCheck)
		if runtime.GOOS == "darwin" || state.OnRevealAppInFinder != nil {
			ui.Row().Style(styleGhostPillBtn, s.Width(s.Fill), s.Radius(rad.Button)).Label(finderBtn).OnClick(func() {
				if state.OnRevealAppInFinder != nil {
					state.OnRevealAppInFinder()
				}
			}).Children(func() {
				ui.Text(finderBtn).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary))
			})
		}
		ui.Row().Style(stylePrimaryPillBtn, s.Width(s.Fill), s.Radius(rad.Button)).Label(refreshBtn).OnClick(func() {
			if state.OnRefreshPermissions != nil {
				state.OnRefreshPermissions()
			}
		}).Children(func() {
			ui.Text(refreshBtn).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")))
		})
	})
}

func renderQSShortcut(state *QuickSettingsState, rad RadiusSpec) {
	lang := state.effectiveLang()
	v := v070For(lang)
	title := v.QSShortcut
	hint := v.QSShortcutHint
	editBtn := v.QSShortcutEditBtn
	renderQSSubHeader(state, title, rad)

	shortcut := state.effectiveShortcut()
	keys := strings.Fields(shortcut)
	if len(keys) == 0 {
		keys = []string{shortcut}
	}

	ui.Column().Style(s.Width(s.Fill), s.Padding(s.Pad(14, 12)), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			for _, k := range keys {
				ui.Box().Style(styleKeycap, s.Padding(s.Pad(7, 14))).Children(func() {
					ui.Text(k).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary))
				})
			}
		})
		ui.Text(hint).Style(s.FontSize(CaptionFontSize), s.TextColor(tokInkMuted))
		ui.Row().Style(stylePrimaryPillBtn, s.Width(s.Fill), s.Radius(rad.Button)).Label(editBtn).OnClick(func() {
			if state.OnOpenShortcutEditor != nil {
				state.OnOpenShortcutEditor()
			}
		}).Children(func() {
			ui.Text(editBtn).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")))
		})
	})
}

func renderQSMore(state *QuickSettingsState, rad RadiusSpec) {
	lang := state.effectiveLang()
	v := v070For(lang)
	title := v.QSMore
	cheatTitle := v.QSMoreCheatTitle
	instrTitle := v.QSMoreInstrTitle
	instrHint := v.QSMoreInstrHint
	fullBtn := v.QSMoreFullCCBtn
	updBtn := v.QSMoreCheckUpdates
	onbBtn := v.QSMoreRerunOnb
	renderQSSubHeader(state, title, rad)

	ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(380)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(s.Pad(10, 16, 10, 8)), s.Gap(12)).Children(func() {
			// Primary actions placed at top so Control Center / Updates / Onboarding are immediately reachable.
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.Row().Style(stylePrimaryPillBtn, s.Width(s.Fill), s.Radius(rad.Button)).Label(fullBtn).OnClick(func() {
					if state.OnOpenFullSettings != nil {
						state.OnOpenFullSettings()
					}
				}).Children(func() {
					ui.Text(fullBtn).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")))
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Row().Style(styleGhostPillBtn, s.Grow(1), s.Radius(rad.Button)).Label(updBtn).OnClick(func() {
						if state.OnCheckUpdates != nil {
							state.OnCheckUpdates()
						}
					}).Children(func() {
						ui.Text(updBtn).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
					})
					ui.Row().Style(styleGhostPillBtn, s.Grow(1), s.Radius(rad.Button)).Label(onbBtn).OnClick(func() {
						if state.OnRerunOnboarding != nil {
							state.OnRerunOnboarding()
						}
					}).Children(func() {
						ui.Text(onbBtn).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
					})
				})
			})

			// Bounded multiline Custom Instructions (instant-apply on change / blur, max 2000 runes).
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.Text(instrTitle).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary))
				if state.CustomInstructions != nil {
					ta := ui.TextArea(state.CustomInstructions).
						Placeholder(instrHint).
						Lines(3, 5).
						MaxLength(MaxCustomInstructionsRunes).
						OnChange(func() {
							state.applyCustomInstructions()
						})
					ta.Style(
						s.Width(s.Fill),
						s.Padding(s.Pad(8, 10)),
						s.Radius(rad.Input),
						s.Background(tokSurface),
						s.BorderWidth(1),
						s.BorderColor(tokBorder),
						s.FontSize(CaptionFontSize),
						s.TextColor(tokInkPrimary),
						s.PlaceholderColor(tokInkMuted),
					).OnFocusLeave(func() {
						state.applyCustomInstructions()
					})
				}
			})

			// What you can say (all 13 deterministic 0ms local commands).
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.Text(cheatTitle).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary))
				for _, item := range LocalCommandCheatSheet(lang) {
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(s.Pad(5, 8)),
						s.Gap(8),
						s.Align(s.Center),
						s.Radius(rad.Input),
						s.Background(tokSurfaceSubtle),
					).Children(func() {
						ui.Box().Style(styleKeycap, s.Padding(s.Pad(2, 7)), s.NoShrink(true)).Children(func() {
							ui.Text(item.Phrase).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary))
						})
						ui.Text(item.Description).Style(s.FontSize(CaptionFontSize), s.TextColor(tokInkSecondary), s.Grow(1))
					})
				}
			})
		})
	})
}
