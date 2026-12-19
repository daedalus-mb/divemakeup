package ui

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/buildflags"
	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
)

// Clean-room 1.5px stroke linear SVG icons scoped to the v0.7.0 Onboarding wizard.
var (
	iconOnbKey          = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="8.5" cy="14.5" r="4.5"/><path d="M11.8 11.2L20 3"/><path d="M17 6l2.5 2.5"/><path d="M14.5 8.5L17 11"/></svg>`))
	iconOnbTerminal     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="18" height="16" rx="3"/><polyline points="7.5 9.5 10.5 12 7.5 14.5"/><line x1="12.5" y1="14.5" x2="16.5" y2="14.5"/></svg>`))
	iconOnbServer       = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3.5" y="4" width="17" height="6.5" rx="2"/><rect x="3.5" y="13.5" width="17" height="6.5" rx="2"/><circle cx="7.5" cy="7.25" r="0.9" fill="currentColor" stroke="none"/><circle cx="7.5" cy="16.75" r="0.9" fill="currentColor" stroke="none"/></svg>`))
	iconOnbFolder       = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M3.5 7.5a2 2 0 0 1 2-2h4.2l1.8 2h7a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2v-10Z"/></svg>`))
	iconOnbChevronLeft  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="15 18 9 12 15 6"/></svg>`))
	iconOnbChevronRight = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="9 18 15 12 9 6"/></svg>`))
	iconOnbSpinnerDot   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round"><path d="M12 3a9 9 0 0 1 9 9"/></svg>`))
)

// High-contrast electric-blue gradient for the primary 1+3 Choose-AI hero card (white text >= 5.1:1 everywhere).
var (
	gradOnbPrimaryCard = &ui.LinearGradient{
		From:  s.Hex("#2563EB"),
		To:    s.Hex("#1E3A8A"),
		Angle: 145,
		Oklab: true,
	}
	gradOnbPrimaryCardHover = &ui.LinearGradient{
		From:  s.Hex("#1D4ED8"),
		To:    s.Hex("#1E3A8A"),
		Angle: 145,
		Oklab: true,
	}
)

// OnboardingCLIAgent represents discovery/probe metadata for one read-only CLI subscription agent.
// Kept pure inside internal/ui so internal/ui never imports internal/ipc.
type OnboardingCLIAgent struct {
	ID               string
	DisplayName      string
	Tier             int // 1 or 2
	Installed        bool
	Version          string
	SupportsVision   bool
	ReadOnlyVerified bool
	AuthHint         string
}

func isChineseOnbLang(lang Language) bool {
	return lang == LangZH || lang == LangZHTW
}

func defaultPrimaryPlatform(lang Language) config.PlatformID {
	if isChineseOnbLang(lang) {
		return config.PlatformBailian
	}
	return config.PlatformGemini
}

// localizedPermissionStatus translates normalized OS permission states into localized ZH/EN copy.
func localizedPermissionStatus(lang Language, raw string) string {
	c := copyFor(lang)
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "granted":
		return c.PermGranted
	case "denied":
		return c.PermDenied
	case "not_determined":
		return c.PermNotDetermined
	case "not_required":
		return c.PermNotRequired
	default:
		return c.PermUnknown
	}
}

// OnboardingUIState holds reactive Signals for the v0.7.0 OpenSky-grade Onboarding wizard.
// M1 strictly requests Screen Recording + optional Microphone ONLY.
type OnboardingUIState struct {
	Lang               *ui.Signal[Language]
	Theme              *ui.Signal[ThemeMode]
	ReduceMotion       *ui.Signal[bool]
	Step               *ui.Signal[control.OnboardingStep]
	ScreenPermStatus   *ui.Signal[string]
	MicPermStatus      *ui.Signal[string]
	ShowRestartButton  *ui.Signal[bool]
	ProviderReady      *ui.Signal[bool]
	CompletedSandboxes *ui.Signal[*[]string]
	StatusMessage      *ui.Signal[string]

	// v0.7.0 1+3 Choose-AI, API key, local background, CLI discovery, text-only & practice coach signals.
	ChooseAICard          *ui.Signal[string] // "primary", "local", "apikey", "cli"
	ChooseAISubview       *ui.Signal[string] // "", "apikey", "local", "cli"
	SelectedPlatform      *ui.Signal[config.PlatformID]
	APIKeyDraft           *ui.Signal[string]
	SecondaryKeyDraft     *ui.Signal[string]
	CustomBaseURLDraft    *ui.Signal[string]
	BailianRegion         *ui.Signal[string] // "cn" or "intl"
	BailianWorkspaceDraft *ui.Signal[string]
	PrefixHintText        *ui.Signal[string]
	ProbeStatusText       *ui.Signal[string]
	ProbeStatusError      *ui.Signal[bool]
	ActivatedRoles        *ui.Signal[[]string]
	ProbeBusy             *ui.Signal[bool]
	LocalDownloadBusy     *ui.Signal[bool]
	LocalDownloadPct      *ui.Signal[int]
	CLIAgents             *ui.Signal[[]OnboardingCLIAgent]
	CLITier2OptIn         *ui.Signal[bool]
	SelectedCLIID         *ui.Signal[string]
	TextOnlyMode          *ui.Signal[bool]
	ShortcutLabel         *ui.Signal[string]
	ShortcutVerified      *ui.Signal[bool]
	CoachTaskCircleDone   *ui.Signal[bool]
	CoachTaskSkillDone    *ui.Signal[bool]
	CoachTaskSafetyDone   *ui.Signal[bool]

	// Existing callbacks preserved for full backward compatibility.
	OnStart             func()
	OnBack              func()
	OnOpenScreenSetting func()
	OnOpenMicSetting    func()
	OnRecheckPerms      func()
	OnRestartAfterTCC   func()
	OnSkipOffline       func()
	OnContinuePerms     func()
	OnOpenSettings      func()
	OnOpenURL           func(rawURL string)
	OnContinueProvider  func()
	OnSkipProvider      func()
	OnRunSandbox        func(sandboxID string)
	OnResetGuide        func()
	OnFinish            func()
	OnContext           func(ctx *ui.Context)

	// v0.7.0 optional callbacks (all nil-safe).
	OnTrySandbox              func()
	OnVerifyAndApplyPlatform  func(platform config.PlatformID, primaryKey, secondaryKey, region, workspaceID, customURL string)
	OnContinueLocalBackground func()
	OnDiscoverCLI             func(allowTier2 bool)
	OnSelectCLI               func(agentID string, allowTier2 bool)
	OnRevealAppInFinder       func()
	OnPollPermissions         func()
	OnRunCoachTask            func(taskID string) // "circle", "skill", "safety"
	OnTextOnlyModeChange      func(textOnly bool)

	// Unexported UI animation & test-only layout hooks.
	previewCycleIdx         *ui.Signal[int]
	showFinderRevealForTest bool
	storeModeForTest        *bool
}

// NewOnboardingUIState constructs OnboardingUIState synchronized with initial state.
func NewOnboardingUIState(langSig *ui.Signal[Language], initial control.OnboardingState, perms control.PermissionSnapshot) *OnboardingUIState {
	if langSig == nil {
		langSig = ui.NewSignal(LangZH)
	}
	sbCopy := slices.Clone(initial.CompletedSandboxes)
	return &OnboardingUIState{
		Lang:                  langSig,
		Theme:                 ui.NewSignal(ThemeLight),
		ReduceMotion:          ui.NewSignal(false),
		Step:                  ui.NewSignal(initial.Step),
		ScreenPermStatus:      ui.NewSignal(perms.ScreenRecording),
		MicPermStatus:         ui.NewSignal(perms.Microphone),
		ShowRestartButton:     ui.NewSignal(false),
		ProviderReady:         ui.NewSignal(false),
		CompletedSandboxes:    ui.NewSignal(&sbCopy),
		StatusMessage:         ui.NewSignal(""),
		ChooseAICard:          ui.NewSignal("primary"),
		ChooseAISubview:       ui.NewSignal(""),
		SelectedPlatform:      ui.NewSignal(defaultPrimaryPlatform(langSig.Peek())),
		APIKeyDraft:           ui.NewSignal(""),
		SecondaryKeyDraft:     ui.NewSignal(""),
		CustomBaseURLDraft:    ui.NewSignal(""),
		BailianRegion:         ui.NewSignal(string(config.QwenRegionCN)),
		BailianWorkspaceDraft: ui.NewSignal(""),
		PrefixHintText:        ui.NewSignal(""),
		ProbeStatusText:       ui.NewSignal(""),
		ProbeStatusError:      ui.NewSignal(false),
		ActivatedRoles:        ui.NewSignalFunc[[]string](nil, slices.Equal),
		ProbeBusy:             ui.NewSignal(false),
		LocalDownloadBusy:     ui.NewSignal(false),
		LocalDownloadPct:      ui.NewSignal(0),
		CLIAgents:             ui.NewSignalFunc[[]OnboardingCLIAgent](nil, slices.Equal),
		CLITier2OptIn:         ui.NewSignal(false),
		SelectedCLIID:         ui.NewSignal(""),
		TextOnlyMode:          ui.NewSignal(false),
		ShortcutLabel:         ui.NewSignal(defaultShortcutForOS(runtime.GOOS)),
		ShortcutVerified:      ui.NewSignal(false),
		CoachTaskCircleDone:   ui.NewSignal(false),
		CoachTaskSkillDone:    ui.NewSignal(false),
		CoachTaskSafetyDone:   ui.NewSignal(false),
		previewCycleIdx:       ui.NewSignal(0),
	}
}

// SetCompletedSandboxes safely updates the completed-sandboxes pointer Signal on the UI thread.
func (st *OnboardingUIState) SetCompletedSandboxes(ids []string) {
	cp := slices.Clone(ids)
	st.CompletedSandboxes.Set(&cp)
}

// SetActivatedRoles clones and publishes honestly activated model roles on the UI thread.
func (st *OnboardingUIState) SetActivatedRoles(roles []string) {
	if st == nil || st.ActivatedRoles == nil {
		return
	}
	st.ActivatedRoles.Set(slices.Clone(roles))
}

// SetCLIAgents clones and publishes discovered read-only CLI agents on the UI thread.
func (st *OnboardingUIState) SetCLIAgents(agents []OnboardingCLIAgent) {
	if st == nil || st.CLIAgents == nil {
		return
	}
	st.CLIAgents.Set(slices.Clone(agents))
}

// SetProbeStatus updates both ProbeStatusText and ProbeStatusError atomically on the UI thread.
func (st *OnboardingUIState) SetProbeStatus(msg string, isErr bool) {
	if st == nil {
		return
	}
	if st.ProbeStatusError != nil {
		st.ProbeStatusError.Set(isErr)
	}
	if st.ProbeStatusText != nil {
		st.ProbeStatusText.Set(msg)
	}
}

// looksLikeProbeFailureText detects failure phrasing when callers update ProbeStatusText directly
// without setting ProbeStatusError so error messages never render inside a green success banner.
func looksLikeProbeFailureText(msg string) bool {
	lower := strings.ToLower(strings.TrimSpace(msg))
	if lower == "" {
		return false
	}
	for _, needle := range []string{
		"verification failed",
		"save failed",
		"unknown platform",
		"api key is required",
		"failed",
		"error",
		"invalid",
		"unauthorized",
		"forbidden",
		"timeout",
		"timed out",
		"失败",
		"错误",
		"錯誤",
		"失敗",
		"エラー",
		"fehler",
		"fehlgeschlagen",
		"오류",
		"실패",
		"erreur",
		"échec",
		"falló",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

// ResetTransientForOnboarding clears wizard drafts, probe status, CLI selection,
// shortcut verification, and coach-task checkmarks so re-running or resetting Onboarding starts clean.
func (st *OnboardingUIState) ResetTransientForOnboarding() {
	if st == nil {
		return
	}
	if st.ChooseAICard != nil {
		st.ChooseAICard.Set("primary")
	}
	if st.ChooseAISubview != nil {
		st.ChooseAISubview.Set("")
	}
	if st.APIKeyDraft != nil {
		st.APIKeyDraft.Set("")
	}
	if st.SecondaryKeyDraft != nil {
		st.SecondaryKeyDraft.Set("")
	}
	if st.CustomBaseURLDraft != nil {
		st.CustomBaseURLDraft.Set("")
	}
	if st.BailianRegion != nil {
		st.BailianRegion.Set(string(config.QwenRegionCN))
	}
	if st.BailianWorkspaceDraft != nil {
		st.BailianWorkspaceDraft.Set("")
	}
	if st.PrefixHintText != nil {
		st.PrefixHintText.Set("")
	}
	if st.ProbeStatusText != nil {
		st.ProbeStatusText.Set("")
	}
	if st.ProbeStatusError != nil {
		st.ProbeStatusError.Set(false)
	}
	if st.ProbeBusy != nil {
		st.ProbeBusy.Set(false)
	}
	if st.LocalDownloadBusy != nil {
		st.LocalDownloadBusy.Set(false)
	}
	if st.LocalDownloadPct != nil {
		st.LocalDownloadPct.Set(0)
	}
	st.SetActivatedRoles(nil)
	st.SetCLIAgents(nil)
	if st.CLITier2OptIn != nil {
		st.CLITier2OptIn.Set(false)
	}
	if st.SelectedCLIID != nil {
		st.SelectedCLIID.Set("")
	}
	if st.ShortcutVerified != nil {
		st.ShortcutVerified.Set(false)
	}
	if st.CoachTaskCircleDone != nil {
		st.CoachTaskCircleDone.Set(false)
	}
	if st.CoachTaskSkillDone != nil {
		st.CoachTaskSkillDone.Set(false)
	}
	if st.CoachTaskSafetyDone != nil {
		st.CoachTaskSafetyDone.Set(false)
	}
	if st.StatusMessage != nil {
		st.StatusMessage.Set("")
	}
}

func (st *OnboardingUIState) isStoreChannel() bool {
	if st != nil && st.storeModeForTest != nil {
		return *st.storeModeForTest
	}
	return buildflags.IsStoreBuild()
}

func (st *OnboardingUIState) showFinderReveal() bool {
	return runtime.GOOS == "darwin" || (st != nil && st.showFinderRevealForTest)
}

// OnboardingWindowOptions configures the v0.7.0 Glacier Onboarding wizard window (720×596).
// Caller MUST apply win.SetContentProtection(true) immediately after creation.
func OnboardingWindowOptions(state *OnboardingUIState) mygo.WindowOptions {
	r := ActiveRadiusSpec()
	return mygo.WindowOptions{
		Title:          copyFor(state.Lang.Get()).OnbTitle,
		Width:          720,
		Height:         596,
		UseContentSize: true,
		Hidden:         true,
		DisableResize:  false,
		Vibrancy:       PlatformVibrancyForOS(runtime.GOOS, false),
		CornerRadius:   int(r.Window),
		Content:        ui.View(func() { RenderOnboarding(state) }),
	}
}

var (
	onbShellRow = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Align(s.Stretch),
		s.Background(tokCanvas),
	)
	onbGaugeRail = s.Of(
		s.Width(58),
		s.Height(s.Fill),
		s.NoShrink(true),
		s.Padding(s.Pad(28, 8, 28, 12)),
		s.Align(s.Start),
		s.Justify(s.Center),
		s.Background(s.LightDark(s.Hex("#EDF3FA"), s.Hex("#0F182A"))),
		s.BorderWidth(0, 1, 0, 0),
		s.BorderColor(tokBorderDivider),
	)
	onbMainColumn = s.Of(
		s.Grow(1),
		s.Height(s.Fill),
		s.MinWidth(0),
		s.Padding(s.Pad(16, 26, 18, 26)),
		s.Gap(12),
		s.Align(s.Center),
	)
	onbStepScroll = s.Of(
		s.Width(s.Fill),
		s.Grow(1),
		s.MinHeight(0),
	)
	onbStepBody = s.Of(
		s.Width(s.Fill),
		s.Gap(12),
		s.Align(s.Center),
		motionPageEnter,
	)
	onbHeroHeading = s.Of(
		s.FontSize(24),
		s.FontWeight(s.Semibold),
		s.TextColor(tokInkPrimary),
		s.LetterSpacing(-0.5),
		s.TextAlign(s.Center),
	)
	onbHeroSub = s.Of(
		s.FontSize(14),
		s.LineHeight(1.45),
		s.TextColor(tokInkSecondary),
		s.TextAlign(s.Center),
		s.MaxWidth(520),
	)
	onbCenteredCard = s.Of(
		styleCard,
		s.Padding(s.Pad(14, 18)),
		s.Gap(10),
		s.MaxWidth(560),
	)
	onbFooterRow = s.Of(
		s.Width(s.Fill),
		s.MaxWidth(580),
		s.Gap(8),
		s.Align(s.Center),
	)
	onbBackCircleBtn = s.Of(
		s.Width(36),
		s.Height(36),
		s.NoShrink(true),
		s.Radius(999),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(tokSurface),
		s.BorderWidth(1),
		s.BorderColor(tokBorder),
		s.TextColor(tokInkSecondary),
		s.Cursor(s.CursorPointer),
		motionState,
		s.Hover(s.Background(tokSurfaceHover), s.TextColor(tokInkPrimary)),
		s.Pressed(s.Scale(0.95)),
	)
)

// onboardingStageIndex maps control.OnboardingStep onto the 4-stage Deep-Dive Gauge
// in OnboardingMachine's exact linear progression order:
// 0 = Welcome, 1 = Permissions, 2 = Choose AI, 3 = Practice, 4 = Complete (all 4 checkmarks done).
func onboardingStageIndex(step control.OnboardingStep) int {
	switch step {
	case control.OnboardingStepWelcome:
		return 0
	case control.OnboardingStepPermissions:
		return 1
	case control.OnboardingStepProviderSetup:
		return 2
	case control.OnboardingStepPractice:
		return 3
	default:
		return 4
	}
}

func renderDeepDiveGauge(step control.OnboardingStep, lang Language) {
	v := v070For(lang)
	activeIdx := onboardingStageIndex(step)
	stageLabels := [4]string{
		v.OnbStageWelcome,
		v.OnbStagePerms,
		v.OnbStageChooseAI,
		v.OnbStagePractice,
	}
	tickNormal := s.LightDark(s.RGBA(82, 98, 122, 0.28), s.RGBA(203, 213, 225, 0.28))
	tickDone := tokStatusOKFg
	tickActive := tokAccent

	ui.Column().Style(onbGaugeRail).Label(v.OnbGaugeLabel).Children(func() {
		ui.Column().Style(s.Gap(11), s.Align(s.Start), s.Width(s.Fill)).Children(func() {
			for stage := 0; stage < 4; stage++ {
				done := stage < activeIdx
				active := stage == activeIdx

				// Major stage marker row: crisp gauge bar + checkmark when completed or active dot.
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Height(18)).Label(stageLabels[stage]).Children(func() {
					barW := float32(14)
					barH := float32(2)
					barCol := tickNormal
					if done {
						barW = 16
						barCol = tickDone
					}
					if active {
						barW = 22
						barH = 3
						barCol = tickActive
					}
					ui.Box().Style(s.Width(barW), s.Height(barH), s.Radius(2), s.Background(barCol), motionState)
					if done {
						ui.Box().Style(
							s.Width(16), s.Height(16), s.Radius(8), s.NoShrink(true),
							s.Align(s.Center), s.Justify(s.Center),
							s.Background(tokStatusOKBg),
						).Children(func() {
							ui.Icon(iconCheck).Style(s.Width(10), s.Height(10), s.TextColor(tokStatusOKFg))
						})
					} else if active {
						ui.Box().Style(
							s.Width(10), s.Height(10), s.Radius(5), s.NoShrink(true),
							s.Background(tokAccent),
						)
					} else {
						ui.Box().Style(
							s.Width(6), s.Height(6), s.Radius(3), s.NoShrink(true),
							s.Background(tickNormal),
						)
					}
				})

				// Subtle ruler minor ticks between stages (matching ~/jietu/001.png depth gauge aesthetic).
				if stage < 3 {
					for m := 0; m < 3; m++ {
						minorCol := tickNormal
						if stage < activeIdx {
							minorCol = s.LightDark(s.RGBA(4, 120, 87, 0.35), s.RGBA(52, 211, 153, 0.35))
						}
						minorW := float32(7)
						if m == 1 {
							minorW = 10
						}
						ui.Box().Style(s.Width(minorW), s.Height(1.5), s.Radius(1), s.Background(minorCol))
					}
				}
			}
		})
	})
}

func renderOnboardingHeroCompact(step control.OnboardingStep, title, subtitle string) {
	artH := float32(84)
	switch step {
	case control.OnboardingStepWelcome:
		artH = 92
	case control.OnboardingStepComplete:
		artH = 112
	case control.OnboardingStepPermissions:
		artH = 72
	case control.OnboardingStepPractice:
		artH = 56
	}
	artName := artOnbWelcome
	switch step {
	case control.OnboardingStepPermissions:
		artName = artOnbPermissions
	case control.OnboardingStepProviderSetup:
		artName = artOnbProvider
	case control.OnboardingStepPractice:
		artName = artOnbPractice
	case control.OnboardingStepComplete:
		artName = artOnbComplete
	}
	ui.Column().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		renderArt(artName, artH*720/440, artH)
		ui.Text(title).Style(onbHeroHeading)
		ui.Text(subtitle).Style(onbHeroSub)
	})
}

func renderBackCircleButton(label string, onClick func()) {
	ui.Row().Style(onbBackCircleBtn).Label(label).OnClick(func() {
		if onClick != nil {
			onClick()
		}
	}).Children(func() {
		ui.Icon(iconOnbChevronLeft).Style(s.Width(16), s.Height(16), s.TextColor(tokInkSecondary))
	})
}

type welcomePreviewItem struct {
	Prompt string
	Phase  string
	Result string
}

func welcomePreviewItems(lang Language) [3]welcomePreviewItem {
	v := v070For(lang)
	return [3]welcomePreviewItem{
		{
			Prompt: v.OnbPreview1Ask,
			Phase:  v.OnbPreview1Phase,
			Result: v.OnbPreview1Done,
		},
		{
			Prompt: v.OnbPreview2Ask,
			Phase:  v.OnbPreview2Phase,
			Result: v.OnbPreview2Done,
		},
		{
			Prompt: v.OnbPreview3Ask,
			Phase:  v.OnbPreview3Phase,
			Result: v.OnbPreview3Done,
		},
	}
}

func platformDisplayLabel(id config.PlatformID, lang Language) string {
	return v070PlatformLabel(id, lang)
}

func defaultOnboardingCLICatalog() []OnboardingCLIAgent {
	return []OnboardingCLIAgent{
		{ID: "codex", DisplayName: "Codex", Tier: 1},
		{ID: "opencode", DisplayName: "OpenCode", Tier: 1},
		{ID: "claude", DisplayName: "Claude Code", Tier: 1},
		{ID: "pi", DisplayName: "Pi", Tier: 1},
		{ID: "agy", DisplayName: "Antigravity agy", Tier: 2},
		{ID: "kimi", DisplayName: "Kimi Code", Tier: 2},
		{ID: "cursor", DisplayName: "Cursor", Tier: 2},
		{ID: "copilot", DisplayName: "Copilot", Tier: 2},
		{ID: "gemini", DisplayName: "Gemini", Tier: 2},
		{ID: "qoder", DisplayName: "Qoder", Tier: 2},
		{ID: "codebuddy", DisplayName: "CodeBuddy", Tier: 2},
		{ID: "qwen-code", DisplayName: "Qwen Code", Tier: 2},
	}
}

func mergeOnboardingCLIAgents(discovered []OnboardingCLIAgent) []OnboardingCLIAgent {
	if len(discovered) == 0 {
		return defaultOnboardingCLICatalog()
	}
	byID := make(map[string]OnboardingCLIAgent, len(discovered))
	for _, a := range discovered {
		byID[strings.ToLower(strings.TrimSpace(a.ID))] = a
	}
	base := defaultOnboardingCLICatalog()
	for i := range base {
		if got, ok := byID[strings.ToLower(base[i].ID)]; ok {
			if strings.TrimSpace(got.DisplayName) != "" {
				base[i].DisplayName = got.DisplayName
			}
			base[i].Installed = got.Installed
			base[i].Version = got.Version
			base[i].SupportsVision = got.SupportsVision
			base[i].ReadOnlyVerified = got.ReadOnlyVerified
			base[i].AuthHint = got.AuthHint
			if got.Tier == 1 || got.Tier == 2 {
				base[i].Tier = got.Tier
			}
			delete(byID, strings.ToLower(base[i].ID))
		}
	}
	for _, extra := range discovered {
		if _, remaining := byID[strings.ToLower(strings.TrimSpace(extra.ID))]; remaining {
			base = append(base, extra)
		}
	}
	return base
}

func chooseAICtaLabel(lang Language, activeCard string, isStore bool) string {
	v := v070For(lang)
	switch activeCard {
	case "local":
		return v.OnbCTALocal
	case "apikey":
		return v.OnbCTAAPIKey
	case "cli":
		if isStore {
			return v.OnbCTAServer
		}
		return v.OnbCTACLI
	default:
		if isChineseOnbLang(lang) {
			return v.OnbCTABailian
		}
		return v.OnbCTAGemini
	}
}

func platformShortcutKeycaps() []string {
	return []string{formatShortcutDisplayLabel(config.DefaultTogglePTTHotkey)}
}

func onboardingShortcutKeycaps(state *OnboardingUIState) []string {
	if state != nil && state.ShortcutLabel != nil {
		if label := strings.TrimSpace(state.ShortcutLabel.Get()); label != "" {
			return []string{label}
		}
	}
	return platformShortcutKeycaps()
}

func renderWelcomePreviewBar(state *OnboardingUIState, lang Language, reduce bool) {
	items := welcomePreviewItems(lang)
	idx := 0
	if !reduce && state.previewCycleIdx != nil {
		idx = state.previewCycleIdx.Get() % len(items)
		if idx < 0 {
			idx = 0
		}
	}
	item := items[idx]
	r := ActiveRadiusSpec()

	ui.Column().Style(
		s.Width(s.Fill),
		s.MaxWidth(520),
		s.Padding(s.Pad(14, 18)),
		s.Gap(10),
		s.Radius(r.Bar),
		s.Background(tokGlassSurface),
		s.BorderWidth(1),
		s.BorderColor(s.LightDark(s.Hex("#CBD5E1"), s.RGBA(148, 163, 184, 0.28))),
		s.Shadow(shadowFloating),
	).Label(v070For(lang).OnbPreviewLabel).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Icon(iconBrandMark).Style(s.Width(22), s.Height(22), s.NoShrink(true))
			ui.Text(item.Prompt).Style(
				s.FontSize(14),
				s.FontWeight(s.Semibold),
				s.TextColor(tokInkPrimary),
				s.Grow(1),
				s.MinWidth(0),
				s.SingleLine(true),
				s.Ellipsis("…"),
			)
			ui.Row().Style(
				s.Padding(s.Pad(4, 10)),
				s.Gap(6),
				s.Align(s.Center),
				s.Radius(999),
				s.NoShrink(true),
				s.Background(tokStatusOKBg),
			).Children(func() {
				ui.Icon(iconCheck).Style(s.Width(13), s.Height(13), s.TextColor(tokStatusOKFg))
				ui.Text(item.Result).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokStatusOKFg), s.NoWrap(true))
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(iconOnbSpinnerDot).Style(s.Width(13), s.Height(13), s.TextColor(tokAccent), s.NoShrink(true))
			ui.Text(item.Phase).Style(s.FontSize(MinBodyFontSize), s.TextColor(tokInkSecondary), s.Grow(1), s.MinWidth(0))
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				for i := 0; i < len(items); i++ {
					dotIdx := i
					active := i == idx
					w := float32(6)
					col := s.LightDark(s.Hex("#CBD5E1"), s.Hex("#334155"))
					if active {
						w = 18
						col = tokAccent
					}
					ui.Box().Style(
						s.Width(w), s.Height(6), s.Radius(3),
						s.Background(col), s.Cursor(s.CursorPointer), motionState,
					).Label(fmt.Sprintf("preview-%d", i+1)).OnClick(func() {
						if state.previewCycleIdx != nil {
							state.previewCycleIdx.Set(dotIdx)
						}
					})
				}
			})
		})
	})
}

func renderChooseAIMainGrid(state *OnboardingUIState, lang Language, ctx *ui.Context) {
	v := v070For(lang)
	activeCard := state.ChooseAICard.Get()
	if activeCard == "" {
		activeCard = "primary"
	}
	isStore := state.isStoreChannel()
	r := ActiveRadiusSpec()
	isZH := isChineseOnbLang(lang)

	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(580), s.Gap(4), s.Align(s.Start)).Children(func() {
		ui.Text(v.OnbChooseAITitle).Style(
			s.FontSize(24), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.LetterSpacing(-0.5),
		)
		ui.Text(v.OnbChooseAISub).Style(s.FontSize(14), s.TextColor(tokInkSecondary))
	})

	// Asymmetric 1+3 Grid faithful to ~/jietu/001.png.
	ui.Row().Style(s.Width(s.Fill), s.MaxWidth(580), s.Gap(12), s.Align(s.Stretch)).Children(func() {
		// Left tall electric-blue primary card.
		primaryBorder := s.RGBA(255, 255, 255, 0.22)
		var primaryBorderW float32 = 1
		if activeCard == "primary" {
			primaryBorder = s.Hex("#7DD3FC")
			primaryBorderW = 2.5
		}
		primaryTitle := "Google Gemini"
		primaryDesc := v.OnbPrimaryGeminiDesc
		if isZH {
			primaryTitle = v.OnbPrimaryBailianTitle
			primaryDesc = v.OnbPrimaryBailianDesc
		}

		ui.Column().Style(
			s.Grow(1.06),
			s.MinWidth(0),
			s.Height(296),
			s.Padding(s.Pad(18, 20)),
			s.Radius(r.Card),
			ui.GradientFill(gradOnbPrimaryCard),
			s.BorderWidth(primaryBorderW),
			s.BorderColor(primaryBorder),
			s.Shadow(shadowSelected),
			s.Cursor(s.CursorPointer),
			motionState,
			s.Hover(ui.GradientFill(gradOnbPrimaryCardHover)),
			s.Pressed(s.Scale(0.99)),
		).Label(primaryTitle).OnClick(func() {
			state.ChooseAICard.Set("primary")
			state.SelectedPlatform.Set(defaultPrimaryPlatform(lang))
		}).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.Box().Style(
					s.Width(38), s.Height(38), s.Radius(11),
					s.Align(s.Center), s.Justify(s.Center),
					s.Background(s.RGBA(14, 26, 51, 0.24)),
				).Children(func() {
					ui.Icon(iconSparkles).Style(s.Width(20), s.Height(20), s.TextColor(s.Hex("#FFFFFF")))
				})
				ui.Spacer()
				ui.Row().Style(
					s.Padding(s.Pad(4, 11)),
					s.Radius(999),
					s.Background(s.RGBA(14, 26, 51, 0.28)),
				).Children(func() {
					ui.Text(v.OnbHeroBadge).Style(
						s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true),
					)
				})
			})
			ui.Spacer()
			ui.Column().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
				ui.Text(primaryTitle).Style(
					s.FontSize(22), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.LetterSpacing(-0.4),
				)
				ui.Text(primaryDesc).Style(
					s.FontSize(MinBodyFontSize), s.LineHeight(1.42), s.TextColor(s.RGBA(255, 255, 255, 0.94)),
				)
			})
		})

		// Right 3 stacked equal-height compact glass cards.
		type rightOption struct {
			ID    string
			Icon  *ui.SVG
			Title string
			Sub   string
		}
		thirdTitle := v.OnbCardCLITitle
		thirdSub := v.OnbCardCLISub
		thirdIcon := iconOnbTerminal
		if isStore {
			thirdTitle = v.OnbCardServerTitle
			thirdSub = v.OnbCardServerSub
			thirdIcon = iconOnbServer
		}
		opts := []rightOption{
			{
				ID:    "local",
				Icon:  iconCpu,
				Title: v.OnbCardLocalTitle,
				Sub:   v.OnbCardLocalSub,
			},
			{
				ID:    "apikey",
				Icon:  iconOnbKey,
				Title: v.OnbCardAPIKeyTitle,
				Sub:   v.OnbCardAPIKeySub,
			},
			{
				ID:    "cli",
				Icon:  thirdIcon,
				Title: thirdTitle,
				Sub:   thirdSub,
			},
		}

		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(10), s.Height(296)).Children(func() {
			for _, opt := range opts {
				o := opt
				selected := activeCard == o.ID
				borderCol := tokBorder
				var borderW float32 = 1
				bgCol := tokSurface
				if selected {
					borderCol = s.LightDark(s.Hex("#0284C7"), s.Hex("#7DD3FC"))
					borderW = 2
					bgCol = s.LightDark(s.Hex("#F0F9FF"), s.RGBA(56, 189, 248, 0.12))
				}
				ui.Row().Style(
					s.Grow(1),
					s.Width(s.Fill),
					s.Padding(s.Pad(10, 14)),
					s.Gap(11),
					s.Align(s.Center),
					s.Radius(r.Card),
					s.Background(bgCol),
					s.BorderWidth(borderW),
					s.BorderColor(borderCol),
					s.Cursor(s.CursorPointer),
					motionState,
					s.Hover(s.Background(tokSurfaceHover)),
				).Label(o.Title).OnClick(func() {
					state.ChooseAICard.Set(o.ID)
				}).Children(func() {
					ui.Box().Style(
						s.Width(34), s.Height(34), s.Radius(10), s.NoShrink(true),
						s.Align(s.Center), s.Justify(s.Center),
						s.Background(tokAccentSoft),
					).Children(func() {
						ui.Icon(o.Icon).Style(s.Width(18), s.Height(18), s.TextColor(tokAccentInk))
					})
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0), s.Align(s.Start)).Children(func() {
						ui.Text(o.Title).Style(
							s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.SingleLine(true), s.Ellipsis("…"),
						)
						ui.Text(o.Sub).Style(
							s.FontSize(MinBodyFontSize), s.LineHeight(1.3), s.TextColor(tokInkSecondary),
						)
					})
				})
			}
		})
	})

	// Compact beginner free-models tip strip (preserves v0.5.0 walkthrough compatibility & 13px baseline).
	ui.Row().Style(
		s.Width(s.Fill), s.MaxWidth(580),
		s.Padding(s.Pad(7, 12)), s.Radius(r.Card),
		s.Background(tokStatusOKBg),
		s.BorderWidth(1), s.BorderColor(s.LightDark(s.Hex("#A7F3D0"), s.RGBA(16, 185, 129, 0.35))),
		s.Align(s.Center), s.Gap(8),
	).Children(func() {
		ui.Text(v050Label(lang, "onb_beginner_free_tip")).Style(
			s.FontSize(MinBodyFontSize), s.TextColor(tokStatusOKFg), s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"),
		)
		ui.Row().Style(
			s.Padding(s.Pad(4, 10)), s.Radius(999),
			s.Background(tokSurface), s.BorderWidth(1),
			s.BorderColor(s.LightDark(s.Hex("#A7F3D0"), s.RGBA(16, 185, 129, 0.45))),
			s.NoShrink(true), s.Cursor(s.CursorPointer),
		).Label(v050Label(lang, "free_guide_btn")).OnClick(func() {
			target := config.FreeTierGuideURL(string(lang))
			if state.OnOpenURL != nil {
				state.OnOpenURL(target)
			} else if ctx != nil {
				ctx.OpenURL(target)
			}
		}).Children(func() {
			ui.Text(v050Label(lang, "free_guide_btn")).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Semibold), s.TextColor(tokStatusOKFg), s.NoWrap(true))
		})
	})
}

func renderChooseAIAPIKeySubview(state *OnboardingUIState, lang Language, ctx *ui.Context) {
	renderChooseAIAPIKeySubviewFor(state, lang, ctx, "")
}

func renderChooseAIAPIKeySubviewFor(state *OnboardingUIState, lang Language, ctx *ui.Context, forcedPlatform config.PlatformID) {
	v := v070For(lang)
	r := ActiveRadiusSpec()
	platform := forcedPlatform
	if platform == "" {
		platform = state.SelectedPlatform.Get()
	}
	spec, ok := config.LookupPlatform(platform)
	if !ok {
		platform = defaultPrimaryPlatform(lang)
		spec, _ = config.LookupPlatform(platform)
	}
	updatePrefixHint := func() {
		_, hint := config.HintPlatformForKeyPrefix(state.APIKeyDraft.Peek())
		state.PrefixHintText.Set(hint)
	}

	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(580), s.Gap(4), s.Align(s.Center)).Children(func() {
		ui.Text(platformDisplayLabel(platform, lang)).Style(
			s.FontSize(22), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.LetterSpacing(-0.4),
		)
		sub := v.OnbAPIKeySub
		if spec.RequiresDualKey {
			sub = v.OnbDoubaoSub
		}
		ui.Text(sub).Style(s.FontSize(MinBodyFontSize), s.TextColor(tokInkSecondary), s.TextAlign(s.Center))
	})

	// Minimal centered masked input card (macos_03_api_key.png style).
	ui.Column().Style(onbCenteredCard, s.MaxWidth(560), s.Padding(s.Pad(14, 18)), s.Gap(10)).Children(func() {
		if spec.RequiresDualKey {
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				ui.Text(v.OnbDoubaoVoiceLabel).Style(
					s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary),
				)
				ui.TextInput(state.APIKeyDraft).
					Password(true).
					Placeholder(v.OnbDoubaoVoicePH).
					Style(ccInputStyle, s.Width(s.Fill), s.Radius(r.Input), s.FontSize(14)).
					Label("Doubao Voice API Key").
					OnChange(updatePrefixHint)
			})
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				ui.Text(v.OnbDoubaoArkLabel).Style(
					s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkSecondary),
				)
				ui.TextInput(state.SecondaryKeyDraft).
					Password(true).
					Placeholder("ARK_API_KEY").
					Style(ccInputStyle, s.Width(s.Fill), s.Radius(r.Input), s.FontSize(14)).
					Label("Volcengine Ark API Key")
			})
		} else {
			ui.TextInput(state.APIKeyDraft).
				Password(true).
				Placeholder(v.OnbAPIKeyPH).
				Style(ccInputStyle, s.Width(s.Fill), s.Radius(r.Input), s.FontSize(14), s.Padding(s.Pad(10, 14))).
				Label(v.OnbAPIKeyInputLabel).
				OnChange(updatePrefixHint)
		}

		// Conditional Bailian Region + optional Workspace ID row.
		// Isolate BailianRegion.Get() inside its own nested ui.Dynamic so toggling CN/Intl
		// never rebuilds BailianWorkspaceDraft or sibling API key TextInput nodes.
		if platform == config.PlatformBailian {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Dynamic(func() {
					curRegion := state.BailianRegion.Get()
					if curRegion != string(config.QwenRegionIntl) {
						curRegion = string(config.QwenRegionCN)
					}
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						for _, reg := range []struct{ Code, Label string }{
							{string(config.QwenRegionCN), v.OnbRegionCN},
							{string(config.QwenRegionIntl), v.OnbRegionIntl},
						} {
							rc := reg
							active := curRegion == rc.Code
							bg := tokSurfaceSubtle
							fg := tokInkSecondary
							bc := tokBorder
							if active {
								bg = tokAccentSoft
								fg = tokAccentInk
								bc = tokAccent
							}
							ui.Row().Style(
								s.Padding(s.Pad(5, 11)), s.Radius(999), s.NoShrink(true),
								s.Background(bg), s.BorderWidth(1), s.BorderColor(bc), s.Cursor(s.CursorPointer),
							).Label(rc.Label).OnClick(func() {
								state.BailianRegion.Set(rc.Code)
							}).Children(func() {
								ui.Text(rc.Label).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(fg), s.NoWrap(true))
							})
						}
					})
				})
				ui.TextInput(state.BailianWorkspaceDraft).
					Placeholder(v.OnbWorkspacePH).
					Style(ccInputStyle, s.Grow(1), s.Radius(r.Input), s.FontSize(MinBodyFontSize)).
					Label("Bailian Workspace ID")
			})
		}

		// Conditional Custom Gateway / Vercel Base URL input.
		if platform == config.PlatformCustomGateway {
			ui.TextInput(state.CustomBaseURLDraft).
				Placeholder(spec.DefaultBaseURL).
				Style(ccInputStyle, s.Width(s.Fill), s.Radius(r.Input), s.FontSize(MinBodyFontSize)).
				Label(v.OnbCustomBaseURLLabel)
		}

		// Soft prefix advisory isolated in its own nested ui.Dynamic so typing into any
		// TextInput never destroys or drops focus from the active input node.
		ui.Dynamic(func() {
			hintText := strings.TrimSpace(state.PrefixHintText.Get())
			if hintText == "" {
				if raw := state.APIKeyDraft.Get(); raw != "" {
					_, hintText = config.HintPlatformForKeyPrefix(raw)
				}
			}
			if hintText != "" {
				ui.Row().Style(
					s.Width(s.Fill), s.Padding(s.Pad(6, 10)), s.Radius(10),
					s.Background(tokStatusWarnBg), s.BorderWidth(1),
					s.BorderColor(s.LightDark(s.Hex("#FCD34D"), s.RGBA(251, 191, 36, 0.35))),
				).Children(func() {
					ui.Text(hintText).Style(s.FontSize(MinBodyFontSize), s.TextColor(tokStatusWarnFg))
				})
			}
		})

		// Lock-icon OS Keychain local destination statement.
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Icon(iconLock).Style(s.Width(14), s.Height(14), s.TextColor(tokInkMuted), s.NoShrink(true))
			ui.Text(v.OnbKeychainNote).Style(s.FontSize(MinBodyFontSize), s.TextColor(tokInkMuted), s.Grow(1), s.MinWidth(0))
		})
	})

	// Compact selectable pills for ALL 10 platforms from config.PlatformCatalog().
	// Hidden when forcedPlatform is set (e.g. Store-channel custom server redirect).
	if forcedPlatform == "" {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(580), s.Gap(6), s.Align(s.Start)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.Text(v.OnbChoosePlatformLabel).Style(
					s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkSecondary),
				)
				ui.Spacer()
				ui.Row().Style(s.Cursor(s.CursorPointer), s.Padding(s.Pad(2, 6))).Label(v050Label(lang, "free_guide_btn")).OnClick(func() {
					target := config.FreeTierGuideURL(string(lang))
					if state.OnOpenURL != nil {
						state.OnOpenURL(target)
					} else if ctx != nil {
						ctx.OpenURL(target)
					}
				}).Children(func() {
					ui.Text(v050Label(lang, "free_guide_btn")).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokAccentInk), s.NoWrap(true))
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
				for _, ps := range config.PlatformCatalog() {
					p := ps
					selected := platform == p.ID
					lbl := platformDisplayLabel(p.ID, lang)
					bg := tokSurface
					fg := tokInkPrimary
					bc := tokBorder
					if selected {
						bg = tokAccentSoft
						fg = tokAccentInk
						bc = tokAccent
					}
					ui.Row().Style(
						s.Padding(s.Pad(5, 10)),
						s.Gap(5),
						s.Align(s.Center),
						s.Radius(999),
						s.Background(bg),
						s.BorderWidth(1),
						s.BorderColor(bc),
						s.Cursor(s.CursorPointer),
						motionState,
					).Label(lbl).OnClick(func() {
						state.SelectedPlatform.Set(p.ID)
					}).Children(func() {
						if p.FreeTierAvailable {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(tokStatusOKFg), s.NoShrink(true)).Label(v.OnbFreeTierLabel)
						}
						ui.Text(lbl).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(fg), s.NoWrap(true))
					})
				}
			})
		})
	}

	// Honest probe status + activated role checklist isolated in its own nested ui.Dynamic
	// so probe status updates never recreate TextInput nodes above.
	ui.Dynamic(func() {
		probeMsg := strings.TrimSpace(state.ProbeStatusText.Get())
		roles := state.ActivatedRoles.Get()
		isErr := (state.ProbeStatusError != nil && state.ProbeStatusError.Get()) ||
			(len(roles) == 0 && looksLikeProbeFailureText(probeMsg))
		if probeMsg == "" && len(roles) == 0 {
			return
		}
		if isErr {
			ui.Column().Style(
				s.Width(s.Fill), s.MaxWidth(580), s.Padding(s.Pad(8, 12)), s.Gap(4), s.Radius(12),
				s.Background(tokStatusDangerBg), s.BorderWidth(1),
				s.BorderColor(s.LightDark(s.Hex("#FECACA"), s.RGBA(248, 113, 113, 0.35))),
			).Label("Probe Error").Children(func() {
				if probeMsg != "" {
					ui.Text(probeMsg).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Semibold), s.TextColor(tokStatusDangerFg))
				}
			})
			return
		}
		ui.Column().Style(
			s.Width(s.Fill), s.MaxWidth(580), s.Padding(s.Pad(8, 12)), s.Gap(4), s.Radius(12),
			s.Background(tokStatusOKBg), s.BorderWidth(1),
			s.BorderColor(s.LightDark(s.Hex("#A7F3D0"), s.RGBA(16, 185, 129, 0.35))),
		).Children(func() {
			if probeMsg != "" {
				ui.Text(probeMsg).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Semibold), s.TextColor(tokStatusOKFg))
			}
			for _, role := range roles {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Icon(iconCheck).Style(s.Width(13), s.Height(13), s.TextColor(tokStatusOKFg), s.NoShrink(true))
					ui.Text(role).Style(s.FontSize(MinBodyFontSize), s.TextColor(tokStatusOKFg))
				})
			}
		})
	})
}

func renderChooseAILocalSubview(state *OnboardingUIState, lang Language) {
	v := v070For(lang)
	r := ActiveRadiusSpec()
	dlBusy := state.LocalDownloadBusy != nil && state.LocalDownloadBusy.Get()
	pct := 0
	if state.LocalDownloadPct != nil {
		pct = state.LocalDownloadPct.Get()
		if pct < 0 {
			pct = 0
		}
		if pct > 100 {
			pct = 100
		}
	}

	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(560), s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Text(v.OnbCardLocalTitle).Style(onbHeroHeading)
		ui.Text(v.OnbLocalSub).Style(onbHeroSub)
	})

	ui.Column().Style(onbCenteredCard, s.Gap(12)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Box().Style(
				s.Width(40), s.Height(40), s.Radius(12), s.NoShrink(true),
				s.Align(s.Center), s.Justify(s.Center), s.Background(tokAccentSoft),
			).Children(func() {
				ui.Icon(iconCpu).Style(s.Width(20), s.Height(20), s.TextColor(tokAccentInk))
			})
			ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(v.OnbLocalEngineTitle).Style(styleBodyLabel)
				ui.Text("Built-in Local · Ollama · LM Studio · Lemonade · oMLX").Style(s.FontSize(MinBodyFontSize), s.TextColor(tokInkSecondary))
			})
		})

		if dlBusy {
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					ui.Text(v.OnbLocalDownloading).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokAccentInk))
					ui.Spacer()
					ui.Text(fmt.Sprintf("%d%%", pct)).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary))
				})
				ui.Box().Style(s.Width(s.Fill), s.Height(8), s.Radius(4), s.Background(tokSurfaceSubtle)).Children(func() {
					barW := float32(pct) / 100.0
					if barW < 0.04 {
						barW = 0.04
					}
					ui.Box().Style(s.Width(s.Percent(barW*100)), s.Height(8), s.Radius(4), s.Background(tokAccent))
				})
			})
		}

		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Row().Style(styleGhostPillBtn, s.Radius(r.Button)).Label(v.OnbLocalOpenSettingsBtn).OnClick(func() {
				if state.OnOpenSettings != nil {
					state.OnOpenSettings()
				}
			}).Children(func() {
				ui.Text(v.OnbLocalOpenSettingsBtn).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
			})
		})
	})
}

func renderChooseAICLISubview(state *OnboardingUIState, lang Language) {
	v := v070For(lang)
	if state.isStoreChannel() {
		renderChooseAIAPIKeySubviewFor(state, lang, ui.Current(), config.PlatformCustomGateway)
		return
	}
	tier2 := state.CLITier2OptIn != nil && state.CLITier2OptIn.Get()
	selectedID := ""
	if state.SelectedCLIID != nil {
		selectedID = state.SelectedCLIID.Get()
	}
	agents := mergeOnboardingCLIAgents(state.CLIAgents.Get())

	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(580), s.Gap(4), s.Align(s.Start)).Children(func() {
		ui.Text(v.OnbCardCLITitle).Style(
			s.FontSize(22), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.LetterSpacing(-0.4),
		)
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(s.Pad(6, 10)), s.Radius(10),
			s.Background(tokStatusWarnBg), s.BorderWidth(1),
			s.BorderColor(s.LightDark(s.Hex("#FCD34D"), s.RGBA(251, 191, 36, 0.35))),
			s.Gap(6), s.Align(s.Center),
		).Children(func() {
			ui.Icon(iconInfo).Style(s.Width(14), s.Height(14), s.TextColor(tokStatusWarnFg), s.NoShrink(true))
			ui.Text(v.OnbCLITurnBasedWarn).Style(s.FontSize(MinBodyFontSize), s.TextColor(tokStatusWarnFg))
		})
	})

	ui.Column().Style(onbCenteredCard, s.MaxWidth(580), s.Padding(s.Pad(12, 14)), s.Gap(8)).Children(func() {
		// Tier-1 primary row grid (2x2)
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8)).Children(func() {
			for _, ag := range agents {
				if ag.Tier != 1 {
					continue
				}
				agent := ag
				isSelected := selectedID == agent.ID
				bg := tokSurfaceSubtle
				bc := tokBorder
				if isSelected {
					bg = tokAccentSoft
					bc = tokAccent
				}
				ui.Row().Style(
					s.Width(262),
					s.Padding(s.Pad(8, 12)),
					s.Gap(8),
					s.Align(s.Center),
					s.Radius(10),
					s.Background(bg),
					s.BorderWidth(1),
					s.BorderColor(bc),
					s.Cursor(s.CursorPointer),
				).Label(agent.DisplayName).OnClick(func() {
					state.SelectedCLIID.Set(agent.ID)
					if state.OnSelectCLI != nil {
						state.OnSelectCLI(agent.ID, tier2)
					}
				}).Children(func() {
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.Text(agent.DisplayName).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.SingleLine(true))
						statusLbl := v.OnbCLINotDetected
						statusCol := tokInkMuted
						if agent.ReadOnlyVerified {
							statusLbl = v.OnbCLIVerifiedRO
							statusCol = tokStatusOKFg
						} else if agent.Installed {
							statusLbl = v.OnbCLIInstalled
							statusCol = tokAccentInk
						}
						ui.Text(statusLbl).Style(s.FontSize(MinBodyFontSize), s.TextColor(statusCol), s.SingleLine(true))
					})
					if isSelected {
						ui.Icon(iconCheck).Style(s.Width(16), s.Height(16), s.TextColor(tokAccentInk), s.NoShrink(true))
					}
				})
			}
		})

		renderGlacierDivider()

		// Tier-2 opt-in toggle.
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(v.OnbCLITier2Desc).Style(s.FontSize(MinBodyFontSize), s.TextColor(tokInkSecondary), s.Grow(1), s.MinWidth(0))
			ui.Switch(state.CLITier2OptIn, "").Label(v.OnbCLITier2SwitchLabel).OnChange(func() {
				if state.OnDiscoverCLI != nil {
					state.OnDiscoverCLI(state.CLITier2OptIn.Get())
				}
			})
		})

		if tier2 {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
				for _, ag := range agents {
					if ag.Tier != 2 {
						continue
					}
					agent := ag
					isSelected := selectedID == agent.ID
					bg := tokSurface
					bc := tokBorder
					fg := tokInkPrimary
					if isSelected {
						bg = tokAccentSoft
						bc = tokAccent
						fg = tokAccentInk
					}
					ui.Row().Style(
						s.Padding(s.Pad(4, 10)),
						s.Gap(5),
						s.Align(s.Center),
						s.Radius(999),
						s.Background(bg),
						s.BorderWidth(1),
						s.BorderColor(bc),
						s.Cursor(s.CursorPointer),
					).Label(agent.DisplayName).OnClick(func() {
						state.SelectedCLIID.Set(agent.ID)
						if state.OnSelectCLI != nil {
							state.OnSelectCLI(agent.ID, true)
						}
					}).Children(func() {
						if agent.Installed || agent.ReadOnlyVerified {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(tokStatusOKFg), s.NoShrink(true))
						}
						ui.Text(agent.DisplayName).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(fg), s.NoWrap(true))
					})
				}
			})
		}
	})
}

func renderOnboardingFooter(state *OnboardingUIState, lang Language, step control.OnboardingStep) {
	c := copyFor(lang)
	switch step {
	case control.OnboardingStepWelcome:
		sandboxLbl := v070For(lang).OnbTrySandboxBtn
		ui.Row().Style(onbFooterRow, s.Justify(s.Center), s.Gap(12)).Children(func() {
			ui.Row().Style(styleGhostPillBtn, s.Padding(s.Pad(10, 18))).Label(sandboxLbl).OnClick(func() {
				if state.OnTrySandbox != nil {
					state.OnTrySandbox()
				}
			}).Children(func() {
				ui.Icon(iconPlay).Style(s.Width(15), s.Height(15), s.TextColor(tokAccentInk))
				ui.Text(sandboxLbl).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
			})
			ui.Row().Style(stylePrimaryPillBtn, s.Padding(s.Pad(11, 32))).Label(c.OnbStartBtn).OnClick(func() {
				if state.OnStart != nil {
					state.OnStart()
				} else {
					state.Step.Set(control.OnboardingStepPermissions)
				}
			}).Children(func() {
				ui.Text(c.OnbStartBtn).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
				ui.Icon(iconArrowRight).Style(s.Width(16), s.Height(16), s.TextColor(s.Hex("#FFFFFF")))
			})
		})

	case control.OnboardingStepProviderSetup:
		subview := ""
		if state.ChooseAISubview != nil {
			subview = state.ChooseAISubview.Get()
		}
		isStore := state.isStoreChannel()
		if subview == "cli" && isStore {
			renderChooseAIAPIKeyFooter(state, lang, config.PlatformCustomGateway)
			return
		}
		switch subview {
		case "apikey":
			renderChooseAIAPIKeyFooter(state, lang, "")
		case "local":
			dlBusy := state.LocalDownloadBusy != nil && state.LocalDownloadBusy.Get()
			contBgLbl := v070For(lang).OnbLocalContinueDlBtn
			ui.Row().Style(onbFooterRow).Children(func() {
				renderBackCircleButton(c.OnbBackBtn, func() {
					state.ChooseAISubview.Set("")
				})
				ui.Row().Style(styleTextLinkBtn).Label(c.OnbSkipProviderBtn).OnClick(func() {
					if state.OnSkipProvider != nil {
						state.OnSkipProvider()
					}
				}).Children(func() {
					ui.Text(c.OnbSkipProviderBtn).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkMuted), s.NoWrap(true))
				})
				ui.Spacer()
				if dlBusy {
					ui.Row().Style(stylePrimaryPillBtn).Label(contBgLbl).OnClick(func() {
						if state.OnContinueLocalBackground != nil {
							state.OnContinueLocalBackground()
						} else if state.OnContinueProvider != nil {
							state.OnContinueProvider()
						}
					}).Children(func() {
						ui.Text(contBgLbl).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
					})
				} else {
					ui.Row().Style(stylePrimaryPillBtn).Label(c.OnbNextBtn).OnClick(func() {
						if state.OnContinueLocalBackground != nil {
							state.OnContinueLocalBackground()
						} else if state.OnContinueProvider != nil {
							state.OnContinueProvider()
						} else if state.OnSkipProvider != nil {
							state.OnSkipProvider()
						}
					}).Children(func() {
						ui.Text(c.OnbNextBtn).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
					})
				}
			})
		case "cli":
			tier2 := state.CLITier2OptIn != nil && state.CLITier2OptIn.Get()
			refreshLbl := v070For(lang).OnbCLIRescanBtn
			selectedID := ""
			if state.SelectedCLIID != nil {
				selectedID = state.SelectedCLIID.Get()
			}
			cliReady := false
			if selectedID != "" {
				for _, ag := range mergeOnboardingCLIAgents(state.CLIAgents.Get()) {
					if ag.ID == selectedID && ag.ReadOnlyVerified {
						cliReady = true
						break
					}
				}
			}
			ui.Row().Style(onbFooterRow).Children(func() {
				renderBackCircleButton(c.OnbBackBtn, func() {
					state.ChooseAISubview.Set("")
				})
				ui.Row().Style(styleGhostPillBtn).Label(refreshLbl).OnClick(func() {
					if state.OnDiscoverCLI != nil {
						state.OnDiscoverCLI(tier2)
					}
				}).Children(func() {
					ui.Icon(iconRefresh).Style(s.Width(13), s.Height(13), s.TextColor(tokInkSecondary))
					ui.Text(refreshLbl).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
				})
				ui.Spacer()
				ui.Row().Style(styleTextLinkBtn).Label(c.OnbSkipProviderBtn).OnClick(func() {
					if state.OnSkipProvider != nil {
						state.OnSkipProvider()
					}
				}).Children(func() {
					ui.Text(c.OnbSkipProviderBtn).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkMuted), s.NoWrap(true))
				})
				if cliReady {
					ui.Row().Style(stylePrimaryPillBtn).Label(c.OnbNextBtn).OnClick(func() {
						if state.OnContinueProvider != nil {
							state.OnContinueProvider()
						}
					}).Children(func() {
						ui.Text(c.OnbNextBtn).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
					})
				} else {
					ui.Row().Style(
						s.Padding(s.Pad(9, 20)),
						s.Radius(999),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Background(tokSurfaceSubtle),
						s.BorderWidth(1),
						s.BorderColor(tokBorder),
						s.Opacity(0.55),
					).Label(c.OnbNextBtn).Children(func() {
						ui.Text(c.OnbNextBtn).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(tokInkMuted), s.NoWrap(true))
					})
				}
			})
		default:
			activeCard := state.ChooseAICard.Get()
			if activeCard == "" {
				activeCard = "primary"
			}
			ctaLabel := chooseAICtaLabel(lang, activeCard, isStore)
			ui.Row().Style(onbFooterRow).Children(func() {
				renderBackCircleButton(c.OnbBackBtn, state.OnBack)
				ui.Row().Style(styleTextLinkBtn).Label(c.OnbSkipProviderBtn).OnClick(func() {
					if state.OnSkipProvider != nil {
						state.OnSkipProvider()
					}
				}).Children(func() {
					ui.Text(c.OnbSkipProviderBtn).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkMuted), s.NoWrap(true))
				})
				ui.Spacer()
				ui.Row().Style(stylePrimaryPillBtn, s.Padding(s.Pad(10, 22))).Label(ctaLabel).OnClick(func() {
					switch activeCard {
					case "local":
						state.ChooseAISubview.Set("local")
					case "apikey":
						state.ChooseAISubview.Set("apikey")
					case "cli":
						if isStore {
							state.SelectedPlatform.Set(config.PlatformCustomGateway)
							state.ChooseAISubview.Set("apikey")
							return
						}
						state.ChooseAISubview.Set("cli")
						if state.OnDiscoverCLI != nil {
							state.OnDiscoverCLI(state.CLITier2OptIn.Get())
						}
					default:
						state.SelectedPlatform.Set(defaultPrimaryPlatform(lang))
						if state.ProviderReady != nil && state.ProviderReady.Get() && state.OnContinueProvider != nil {
							state.OnContinueProvider()
							return
						}
						state.ChooseAISubview.Set("apikey")
					}
				}).Children(func() {
					ui.Text(ctaLabel).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
					ui.Icon(iconArrowRight).Style(s.Width(15), s.Height(15), s.TextColor(s.Hex("#FFFFFF")))
				})
			})
		}

	case control.OnboardingStepPermissions:
		srRaw := state.ScreenPermStatus.Get()
		srNotRequired := strings.EqualFold(strings.TrimSpace(srRaw), "not_required")
		srGranted := strings.EqualFold(strings.TrimSpace(srRaw), "granted") || srNotRequired
		showRestart := !srGranted && (state.ShowRestartButton.Get() || runtime.GOOS == "darwin")
		ui.Row().Style(onbFooterRow).Children(func() {
			renderBackCircleButton(c.OnbBackBtn, state.OnBack)
			ui.Row().Style(styleTextLinkBtn, s.Padding(s.Pad(6, 8))).Label(c.OnbSkipOfflineBtn).OnClick(func() {
				if state.OnSkipOffline != nil {
					state.OnSkipOffline()
				}
			}).Children(func() {
				ui.Text(c.OnbSkipOfflineBtn).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkMuted), s.NoWrap(true))
			})
			ui.Spacer()
			ui.Row().Style(styleGhostPillBtn, s.Padding(s.Pad(7, 13))).Label(c.OnbRecheckBtn).OnClick(func() {
				if state.OnRecheckPerms != nil {
					state.OnRecheckPerms()
				}
				if state.OnPollPermissions != nil {
					state.OnPollPermissions()
				}
			}).Children(func() {
				ui.Icon(iconRefresh).Style(s.Width(13), s.Height(13), s.TextColor(tokInkSecondary))
				ui.Text(c.OnbRecheckBtn).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
			})
			if showRestart {
				restartLbl := tccRestartButtonLabel(lang, buildflags.DisableSelfRelaunch)
				ui.Row().Style(stylePrimaryPillBtn, s.Padding(s.Pad(8, 16))).Label(restartLbl).OnClick(func() {
					if state.OnRestartAfterTCC != nil {
						state.OnRestartAfterTCC()
					}
				}).Children(func() {
					ui.Text(restartLbl).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
				})
				ui.Row().Style(styleTextLinkBtn, s.Padding(s.Pad(6, 8))).Label(c.OnbNextBtn).OnClick(func() {
					if state.OnContinuePerms != nil {
						state.OnContinuePerms()
					}
				}).Children(func() {
					ui.Text(c.OnbNextBtn).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkSecondary), s.NoWrap(true))
				})
			} else {
				ui.Row().Style(stylePrimaryPillBtn).Label(c.OnbNextBtn).OnClick(func() {
					if state.OnContinuePerms != nil {
						state.OnContinuePerms()
					}
				}).Children(func() {
					ui.Text(c.OnbNextBtn).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
				})
			}
		})

	case control.OnboardingStepPractice:
		ui.Row().Style(onbFooterRow).Children(func() {
			renderBackCircleButton(c.OnbBackBtn, state.OnBack)
			ui.Spacer()
			ui.Row().Style(stylePrimaryPillBtn).Label(c.OnbFinishBtn).OnClick(func() {
				if state.OnFinish != nil {
					state.OnFinish()
				} else {
					state.Step.Set(control.OnboardingStepComplete)
				}
			}).Children(func() {
				ui.Text(c.OnbFinishBtn).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
			})
		})

	default: // OnboardingStepComplete
		ui.Row().Style(onbFooterRow).Children(func() {
			ui.Row().Style(styleTextLinkBtn).Label(c.OnbResetGuideBtn).OnClick(func() {
				if state.OnResetGuide != nil {
					state.OnResetGuide()
				} else {
					state.Step.Set(control.OnboardingStepPermissions)
				}
			}).Children(func() {
				ui.Text(c.OnbResetGuideBtn).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkMuted), s.NoWrap(true))
			})
			ui.Spacer()
			ui.Row().Style(stylePrimaryPillBtn).Label(c.OnbFinishBtn).OnClick(func() {
				if state.OnFinish != nil {
					state.OnFinish()
				}
			}).Children(func() {
				ui.Text(c.OnbFinishBtn).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
			})
		})
	}
}

func renderChooseAIAPIKeyFooter(state *OnboardingUIState, lang Language, forcedPlatform config.PlatformID) {
	c := copyFor(lang)
	platform := forcedPlatform
	if platform == "" {
		platform = state.SelectedPlatform.Get()
	}
	if _, ok := config.LookupPlatform(platform); !ok {
		platform = defaultPrimaryPlatform(lang)
	}
	v := v070For(lang)
	busy := state.ProbeBusy != nil && state.ProbeBusy.Get()
	verifyLbl := v.OnbVerifyAndApplyBtn
	if busy {
		verifyLbl = v.OnbVerifyingBtn
	}
	ui.Row().Style(onbFooterRow).Children(func() {
		renderBackCircleButton(c.OnbBackBtn, func() {
			state.ChooseAISubview.Set("")
		})
		ui.Row().Style(styleTextLinkBtn).Label(c.OnbSkipProviderBtn).OnClick(func() {
			if state.OnSkipProvider != nil {
				state.OnSkipProvider()
			}
		}).Children(func() {
			ui.Text(c.OnbSkipProviderBtn).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkMuted), s.NoWrap(true))
		})
		ui.Spacer()
		if state.ProviderReady != nil && state.ProviderReady.Get() {
			ui.Row().Style(styleGhostPillBtn).Label(c.OnbNextBtn).OnClick(func() {
				if state.OnContinueProvider != nil {
					state.OnContinueProvider()
				}
			}).Children(func() {
				ui.Text(c.OnbNextBtn).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
			})
		}
		ui.Row().Style(stylePrimaryPillBtn).Label(verifyLbl).OnClick(func() {
			if busy {
				return
			}
			if state.OnVerifyAndApplyPlatform != nil {
				state.OnVerifyAndApplyPlatform(
					platform,
					state.APIKeyDraft.Get(),
					state.SecondaryKeyDraft.Get(),
					state.BailianRegion.Get(),
					state.BailianWorkspaceDraft.Get(),
					state.CustomBaseURLDraft.Get(),
				)
			}
		}).Children(func() {
			ui.Text(verifyLbl).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
		})
	})
}

func renderPracticeCoachTaskRow(done bool, title, btnLabel string, onRun func()) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
		circleBg := tokSurfaceSubtle
		circleBorder := tokBorder
		if done {
			circleBg = tokStatusOKBg
			circleBorder = tokStatusOKFg
		}
		ui.Box().Style(
			s.Width(26), s.Height(26), s.Radius(13), s.NoShrink(true),
			s.Align(s.Center), s.Justify(s.Center),
			s.Background(circleBg), s.BorderWidth(1), s.BorderColor(circleBorder),
		).Children(func() {
			if done {
				ui.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(tokStatusOKFg))
			} else {
				ui.Icon(iconOnbChevronRight).Style(s.Width(13), s.Height(13), s.TextColor(tokInkMuted))
			}
		})
		ui.Text(title).Style(
			styleBodyLabel,
			s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"),
		)
		if done {
			renderStatusPill(func() string { return "✓" }, func() statusTone { return toneOK })
		}
		ui.Row().Style(styleGhostPillBtn, s.Padding(s.Pad(6, 14))).Label(btnLabel).OnClick(func() {
			if onRun != nil {
				onRun()
			}
		}).Children(func() {
			ui.Text(btnLabel).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokAccentInk), s.NoWrap(true))
		})
	})
}

// RenderOnboarding builds the v0.7.0 OpenSky-grade Glacier Ceramic Onboarding wizard.
func RenderOnboarding(state *OnboardingUIState) {
	ctx := ui.Current()
	mode := ThemeLight
	if state.Theme != nil {
		mode = state.Theme.Peek()
	}
	applyGlacierTheme(ctx, mode, false)
	if state.Theme != nil {
		ui.Watch(func() ThemeMode { return state.Theme.Get() }, func(next, _ ThemeMode) {
			applyGlacierTheme(ctx, next, false)
		})
	}
	if state.OnContext != nil {
		state.OnContext(ctx)
	}
	bindReduceMotion(ctx, state.ReduceMotion)

	// Keep default primary platform aligned with language changes until explicitly changed.
	if state.Lang != nil && state.SelectedPlatform != nil {
		ui.Watch(func() Language { return state.Lang.Get() }, func(next, prev Language) {
			if next == prev {
				return
			}
			if state.ChooseAISubview != nil && state.ChooseAISubview.Peek() != "" {
				return
			}
			if state.SelectedPlatform.Peek() == defaultPrimaryPlatform(prev) {
				state.SelectedPlatform.Set(defaultPrimaryPlatform(next))
			}
		})
	}

	// Auto-cycle the Welcome simulated floating LiveBar preview card smoothly when not reduced-motion.
	var previewCancel func()
	stopPreviewTimer := func() {
		if previewCancel != nil {
			previewCancel()
			previewCancel = nil
		}
	}
	schedulePreviewCycle := func() {
		stopPreviewTimer()
		if ctx == nil || state.Step.Peek() != control.OnboardingStepWelcome {
			return
		}
		if state.ReduceMotion != nil && state.ReduceMotion.Peek() {
			return
		}
		previewCancel = ctx.After(3200*time.Millisecond, func() {
			previewCancel = nil
			if state.Step.Peek() != control.OnboardingStepWelcome {
				return
			}
			if state.ReduceMotion != nil && state.ReduceMotion.Peek() {
				return
			}
			state.previewCycleIdx.Set((state.previewCycleIdx.Peek() + 1) % 3)
		})
	}
	ui.Watch(func() int {
		if state.Step.Get() != control.OnboardingStepWelcome {
			return -1
		}
		if state.ReduceMotion != nil && state.ReduceMotion.Get() {
			return -2
		}
		return state.previewCycleIdx.Get()
	}, func(next, _ int) {
		if next >= 0 {
			schedulePreviewCycle()
		} else {
			stopPreviewTimer()
		}
	})
	ui.OnCleanup(stopPreviewTimer)
	if state.Step.Peek() == control.OnboardingStepWelcome && (state.ReduceMotion == nil || !state.ReduceMotion.Peek()) {
		schedulePreviewCycle()
	}

	reduceFn := func() bool {
		return state.ReduceMotion != nil && state.ReduceMotion.Get()
	}

	ui.Row().Style(onbShellRow).Children(func() {
		// Left slender vertical 「Deep-Dive Gauge」 step rail spanning 100% height top-to-bottom.
		ui.Dynamic(func() {
			renderDeepDiveGauge(state.Step.Get(), state.Lang.Get())
		})

		ui.Column().Style(onbMainColumn).Children(func() {
			ui.ScrollView().Style(onbStepScroll).Children(func() {
				ui.DynamicOn(func() control.OnboardingStep { return state.Step.Get() }, func(control.OnboardingStep) {
					ui.Column().Style(onbStepBody).Children(func() {
						ui.Dynamic(func() {
							lang := state.Lang.Get()
							c := copyFor(lang)
							step := state.Step.Get()
							textOnly := state.TextOnlyMode != nil && state.TextOnlyMode.Get()

							switch step {
							case control.OnboardingStepWelcome:
								renderOnboardingHeroCompact(step, c.OnbWelcomeHeading, c.OnbWelcomeBody)

								// Center auto-cycling simulated floating LiveBar preview card.
								renderWelcomePreviewBar(state, lang, reduceFn())

								// Three calm promises (zero boxed clutter).
								ui.Row().Style(s.Width(s.Fill), s.MaxWidth(540), s.Justify(s.Center), s.Gap(24), s.Padding(s.Pad(2, 0, 2, 0))).Children(func() {
									pills := []struct {
										Icon string
										Text string
									}{
										{icoValReadOnly, c.OnbValueReadOnly},
										{icoValSandbox, c.OnbValueOffline},
										{icoValStop, c.OnbValueInstantStop},
									}
									for _, p := range pills {
										ui.Column().Style(s.Gap(6), s.Align(s.Center), s.Width(136)).Children(func() {
											renderNavIcon(p.Icon, 28)
											ui.Text(p.Text).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.TextAlign(s.Center))
										})
									}
								})

							case control.OnboardingStepProviderSetup:
								subview := ""
								if state.ChooseAISubview != nil {
									subview = state.ChooseAISubview.Get()
								}
								switch subview {
								case "apikey":
									renderChooseAIAPIKeySubview(state, lang, ctx)
								case "local":
									renderChooseAILocalSubview(state, lang)
								case "cli":
									renderChooseAICLISubview(state, lang)
								default:
									renderChooseAIMainGrid(state, lang, ctx)
								}

							case control.OnboardingStepPermissions:
								v := v070For(lang)
								permSub := c.OnbPermBody
								if textOnly {
									permSub = v.OnbPermTextOnlyBody
								}
								renderOnboardingHeroCompact(step, c.OnbPermHeading, permSub)

								srRaw := state.ScreenPermStatus.Get()
								micRaw := state.MicPermStatus.Get()
								srNotRequired := strings.EqualFold(strings.TrimSpace(srRaw), "not_required")
								srGranted := strings.EqualFold(strings.TrimSpace(srRaw), "granted") || srNotRequired
								micGranted := strings.EqualFold(strings.TrimSpace(micRaw), "granted") || strings.EqualFold(strings.TrimSpace(micRaw), "not_required")
								showRestart := !srGranted && (state.ShowRestartButton.Get() || runtime.GOOS == "darwin")
								srPillText := localizedPermissionStatus(lang, srRaw)
								if showRestart {
									srPillText = c.PermNeedsRestart
								}

								ui.Column().Style(onbCenteredCard).Children(func() {
									// Screen Recording row.
									ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
										renderFluentTile(icoNavScreen)
										ui.Column().Style(s.Gap(3), s.Align(s.Start), s.Grow(1), s.MinWidth(0)).Children(func() {
											ui.Text(c.OnbScreenStatus).Style(styleBodyLabel)
											renderStatusPill(func() string { return srPillText }, func() statusTone {
												if showRestart {
													return toneWarn
												}
												return permStatusTone(srRaw)
											})
										})
										if !srNotRequired {
											ui.Row().Style(styleGhostPillBtn, s.Padding(s.Pad(6, 14))).Label(c.OnbOpenScreenBtn).OnClick(func() {
												if state.OnOpenScreenSetting != nil {
													state.OnOpenScreenSetting()
												}
											}).Children(func() {
												ui.Text(c.OnbOpenScreenBtn).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokAccentInk), s.NoWrap(true))
											})
										}
									})

									// Inline recovery guidance & macOS Finder reveal helper when denied/pending.
									if !srGranted {
										ui.Column().Style(
											s.Width(s.Fill), s.Padding(s.Pad(7, 10)), s.Gap(6), s.Radius(10),
											s.Background(tokStatusWarnBg),
										).Children(func() {
											ui.Text(v.OnbPermFinderHelp).Style(s.FontSize(MinBodyFontSize), s.TextColor(tokStatusWarnFg))
											if state.showFinderReveal() {
												revealLbl := v.OnbPermRevealFinder
												ui.Row().Style(
													s.Padding(s.Pad(4, 10)), s.Gap(6), s.Radius(8), s.Align(s.Center),
													s.Background(tokSurface), s.BorderWidth(1), s.BorderColor(tokBorder),
													s.Cursor(s.CursorPointer),
												).Label(revealLbl).OnClick(func() {
													if state.OnRevealAppInFinder != nil {
														state.OnRevealAppInFinder()
													}
												}).Children(func() {
													ui.Icon(iconOnbFolder).Style(s.Width(14), s.Height(14), s.TextColor(tokAccentInk), s.NoShrink(true))
													ui.Text(revealLbl).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokAccentInk), s.NoWrap(true))
												})
											}
										})
									}

									renderGlacierDivider()

									// Microphone row (adapts to TextOnlyMode).
									ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
										renderFluentTile(icoNavVoice)
										ui.Column().Style(s.Gap(3), s.Align(s.Start), s.Grow(1), s.MinWidth(0)).Children(func() {
											ui.Text(c.OnbMicStatus).Style(styleBodyLabel)
											if textOnly {
												renderStatusPill(func() string {
													return v.OnbMicTextOnlyPill
												}, func() statusTone { return toneAccent })
											} else {
												renderStatusPill(func() string { return localizedPermissionStatus(lang, micRaw) }, func() statusTone {
													return permStatusTone(micRaw)
												})
											}
										})
										if micGranted && !textOnly {
											ui.Box().Style(s.Width(28), s.Height(28), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), s.Background(tokStatusOKBg)).Children(func() {
												ui.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(tokStatusOKFg))
											})
										} else if !textOnly {
											ui.Row().Style(styleGhostPillBtn, s.Padding(s.Pad(6, 14))).Label(c.OnbOpenMicBtn).OnClick(func() {
												if state.OnOpenMicSetting != nil {
													state.OnOpenMicSetting()
												}
											}).Children(func() {
												ui.Text(c.OnbOpenMicBtn).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
											})
										}
									})

									renderGlacierDivider()

									// Text-only toggle row.
									textOnlyLbl := v.OnbUseTextOnlyToggle
									ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
										ui.Text(textOnlyLbl).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.Grow(1), s.MinWidth(0))
										ui.Switch(state.TextOnlyMode, "").Label(textOnlyLbl).OnChange(func() {
											if state.OnTextOnlyModeChange != nil {
												state.OnTextOnlyModeChange(state.TextOnlyMode.Get())
											}
										})
									})
								})

							case control.OnboardingStepPractice:
								v := v070For(lang)
								pracSub := c.OnbPracticeBody
								if textOnly {
									pracSub = v.OnbPracticeTextOnlyBody
								}
								renderOnboardingHeroCompact(step, c.OnbPracticeHeading, pracSub)

								// Tactile shortcut confirmation strip (turns emerald green when verified).
								scVerified := state.ShortcutVerified != nil && state.ShortcutVerified.Get()
								scBg := tokSurface
								scBorder := tokBorder
								scText := v.OnbQuickSummonLabel
								if textOnly {
									scText = v.OnbTypeSummonLabel
								}
								scStatus := v.OnbPressOnceConfirm
								if scVerified {
									scBg = tokStatusOKBg
									scBorder = tokStatusOKFg
									scStatus = v.OnbShortcutVerified
								}
								ui.Row().Style(
									s.Width(s.Fill), s.MaxWidth(560),
									s.Padding(s.Pad(9, 16)), s.Radius(12),
									s.Background(scBg), s.BorderWidth(1), s.BorderColor(scBorder),
									s.Align(s.Center), s.Gap(10),
								).Label(v.OnbShortcutConfirmARIA).Children(func() {
									ui.Text(scText).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary))
									for _, k := range onboardingShortcutKeycaps(state) {
										kcStyle := styleKeycap
										if scVerified {
											kcStyle = s.Of(styleKeycap, s.Background(tokStatusOKBg), s.BorderColor(tokStatusOKFg), s.TextColor(tokStatusOKFg))
										}
										ui.Text(k).Style(kcStyle)
									}
									ui.Spacer()
									if scVerified {
										ui.Icon(iconCheck).Style(s.Width(15), s.Height(15), s.TextColor(tokStatusOKFg), s.NoShrink(true))
									}
									scStatusCol := tokInkSecondary
									if scVerified {
										scStatusCol = tokStatusOKFg
									}
									ui.Text(scStatus).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Semibold), s.TextColor(scStatusCol))
								})

								// 3-Task Floating Practice Coach Card (also honors legacy CompletedSandboxes).
								var completed []string
								if ptr := state.CompletedSandboxes.Get(); ptr != nil {
									completed = *ptr
								}
								circleDone := (state.CoachTaskCircleDone != nil && state.CoachTaskCircleDone.Get()) || slices.Contains(completed, tutor.SandboxFlyerAnnotateID)
								skillDone := (state.CoachTaskSkillDone != nil && state.CoachTaskSkillDone.Get()) || slices.Contains(completed, tutor.SandboxGuideFinderID)
								safetyDone := (state.CoachTaskSafetyDone != nil && state.CoachTaskSafetyDone.Get()) || slices.Contains(completed, tutor.SandboxMockFormID)

								ui.Column().Style(onbCenteredCard, s.Padding(s.Pad(12, 16)), s.Gap(10)).Children(func() {
									runLbl := v.OnbCoachTryNow
									runTask := func(taskID, legacySandboxID string) {
										if state.OnRunCoachTask != nil {
											state.OnRunCoachTask(taskID)
											return
										}
										if state.OnRunSandbox != nil {
											state.OnRunSandbox(legacySandboxID)
										}
									}
									renderPracticeCoachTaskRow(
										circleDone,
										v.OnbCoachTaskCircle,
										runLbl,
										func() { runTask("circle", tutor.SandboxFlyerAnnotateID) },
									)
									renderGlacierDivider()
									renderPracticeCoachTaskRow(
										skillDone,
										v.OnbCoachTaskSkill,
										runLbl,
										func() { runTask("skill", tutor.SandboxGuideFinderID) },
									)
									renderGlacierDivider()
									renderPracticeCoachTaskRow(
										safetyDone,
										v.OnbCoachTaskSafety,
										runLbl,
										func() { runTask("safety", tutor.SandboxMockFormID) },
									)
								})

							default: // OnboardingStepComplete
								v := v070For(lang)
								doneSub := c.OnbFinishBody
								if textOnly {
									doneSub = v.OnbCompleteTextOnlyBody
								}
								renderOnboardingHeroCompact(step, c.OnbFinishHeading, doneSub)

								ui.Column().Style(onbCenteredCard).Children(func() {
									scLabel := c.ShortcutVoiceLabel
									if textOnly {
										scLabel = v.OnbOpenTextPromptLabel
									}
									renderShortcutRow(scLabel, onboardingShortcutKeycaps(state))
									renderGlacierDivider()
									renderShortcutRow(c.ShortcutStopLabel, []string{"Cmd / Ctrl", "Alt", "Shift", "E"})
								})
							}
						})
					})
				})
			})

			ui.Dynamic(func() {
				if msg := strings.TrimSpace(state.StatusMessage.Get()); msg != "" {
					ui.Row().Style(s.MaxWidth(560), s.Padding(s.Pad(6, 14)), s.Radius(10), s.Background(tokAccentSoft)).Children(func() {
						ui.Text(msg).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokAccentInk))
					})
				}
			})

			ui.Dynamic(func() {
				renderOnboardingFooter(state, state.Lang.Get(), state.Step.Get())
			})
		})
	})
}
