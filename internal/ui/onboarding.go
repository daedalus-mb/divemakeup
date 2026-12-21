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

// High-contrast electric-blue gradient for the primary 2+2 Choose-AI hero card (white text >= 5.1:1 everywhere).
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

func defaultMultiPlatform(lang Language) config.PlatformID {
	switch lang {
	case LangZH, LangZHTW:
		return config.PlatformBailian
	default:
		return config.PlatformOpenRouter
	}
}

func defaultSingleAPIPlatform(lang Language) config.PlatformID {
	_ = lang
	return config.PlatformGemini
}

func firstPlatformPreset(id config.PlatformID) string {
	_, presets := config.PlatformPrimaryModelPresets(id)
	if len(presets) > 0 {
		return presets[0]
	}
	return ""
}

func setOnboardingPlatform(state *OnboardingUIState, id config.PlatformID) {
	if state == nil {
		return
	}
	if state.SelectedPlatform != nil {
		state.SelectedPlatform.Set(id)
	}
	if state.SelectedModel != nil {
		state.SelectedModel.Set(firstPlatformPreset(id))
	}
	if state.CustomModelDraft != nil {
		state.CustomModelDraft.Set("")
	}
	if state.PrefixHintText != nil {
		state.PrefixHintText.Set("")
	}
}

func effectiveModelDraftPeek(customSig, selectedSig *ui.Signal[string]) string {
	if customSig != nil {
		if c := strings.TrimSpace(customSig.Peek()); c != "" {
			return c
		}
	}
	if selectedSig != nil {
		return strings.TrimSpace(selectedSig.Peek())
	}
	return ""
}

func onboardingSubviewForPlatform(id config.PlatformID) string {
	if slices.Contains(config.MultiModelPlatformIDs(), id) {
		return "multi_platform"
	}
	return "apikey"
}

func hasUnappliedCLICustomDraft(st *OnboardingUIState) bool {
	if st == nil || st.CustomCLIModelDraft == nil {
		return false
	}
	draft := strings.TrimSpace(st.CustomCLIModelDraft.Get())
	if draft == "" {
		return false
	}
	applied := ""
	if st.AppliedCLIModel != nil {
		applied = strings.TrimSpace(st.AppliedCLIModel.Get())
	}
	return draft != applied
}

func defaultEndpointForLocalBackend(backend string) string {
	var mode config.LocalRuntimeMode
	switch strings.ToLower(strings.TrimSpace(backend)) {
	case string(config.LocalRuntimeOllama):
		mode = config.LocalRuntimeOllama
	case string(config.LocalRuntimeLMStudio):
		mode = config.LocalRuntimeLMStudio
	case string(config.LocalRuntimeLemonade):
		mode = config.LocalRuntimeLemonade
	case string(config.LocalRuntimeOMLX):
		mode = config.LocalRuntimeOMLX
	default:
		mode = config.LocalRuntimeEmbedded
	}
	return (config.LocalLLMConfig{}).LoopbackBaseURLForMode(mode)
}

func (st *OnboardingUIState) effectiveEndpointForLocalBackend(backend string) string {
	var local config.LocalLLMConfig
	if st != nil && st.SavedLocalLLM != nil {
		local = st.SavedLocalLLM.Peek()
	}
	switch strings.ToLower(strings.TrimSpace(backend)) {
	case string(config.LocalRuntimeOllama):
		return local.EffectiveOllamaBaseURL()
	case string(config.LocalRuntimeLMStudio):
		return local.EffectiveLMStudioBaseURL()
	case string(config.LocalRuntimeLemonade):
		return local.EffectiveLemonadeBaseURL()
	case string(config.LocalRuntimeOMLX):
		return local.EffectiveOMLXBaseURL()
	default:
		return local.LoopbackBaseURLForMode(config.LocalRuntimeEmbedded)
	}
}

// SyncLocalEndpointsFromConfig caches persisted local loopback URLs so Onboarding
// restores custom ports (Ollama, LM Studio, Lemonade, oMLX) instead of hardcoded defaults.
func (st *OnboardingUIState) SyncLocalEndpointsFromConfig(local config.LocalLLMConfig) {
	if st == nil {
		return
	}
	if st.SavedLocalLLM != nil {
		st.SavedLocalLLM.Set(local)
	}
	if st.LocalEndpointDraft != nil && strings.TrimSpace(st.LocalEndpointDraft.Peek()) == "" {
		backend := ""
		if st.SelectedLocalBackend != nil {
			backend = strings.ToLower(strings.TrimSpace(st.SelectedLocalBackend.Peek()))
		}
		if backend != "" && backend != string(config.LocalRuntimeEmbedded) {
			st.LocalEndpointDraft.Set(st.effectiveEndpointForLocalBackend(backend))
		}
	}
}

func localizedPrefixHint(lang Language, rawKey string) string {
	_, code := config.HintPlatformForKeyPrefixCode(rawKey)
	v := v070For(lang)
	switch code {
	case config.PrefixAdvisoryBailianCodingPlan:
		return v.OnbHintBailianCodingPlan
	case config.PrefixAdvisoryGemini:
		return v.OnbHintGemini
	case config.PrefixAdvisoryOpenRouter:
		return v.OnbHintOpenRouter
	case config.PrefixAdvisoryOpenAIProj:
		return v.OnbHintOpenAIProj
	case config.PrefixAdvisoryAnthropic:
		return v.OnbHintAnthropic
	case config.PrefixAdvisoryGroq:
		return v.OnbHintGroq
	case config.PrefixAdvisorySharedSK:
		return v.OnbHintSharedSK
	default:
		return ""
	}
}

func notifyOnboardingSelectCLI(state *OnboardingUIState, agentID string, allowTier2 bool, modelID string) {
	if state == nil {
		return
	}
	if state.OnSelectCLIWithModel != nil {
		state.OnSelectCLIWithModel(agentID, allowTier2, modelID)
	} else if state.OnSelectCLI != nil {
		state.OnSelectCLI(agentID, allowTier2)
	}
}

// localizedPermissionStatus translates normalized OS permission states into localized copy.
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

	// v0.7.1 2+2 Choose-AI, role-typed models, local 5-backend, CLI discovery, text-only & practice coach signals.
	ChooseAICard          *ui.Signal[string] // "multi_platform", "cli", "store_cloud", "local", "apikey"
	ChooseAISubview       *ui.Signal[string] // "", "multi_platform", "apikey", "local", "cli"
	SelectedPlatform      *ui.Signal[config.PlatformID]
	SelectedModel         *ui.Signal[string]
	CustomModelDraft      *ui.Signal[string]
	ShowAllPlatforms      *ui.Signal[bool]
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
	SelectedLocalBackend  *ui.Signal[string] // "embedded", "ollama", "lmstudio", "lemonade", "omlx"
	SelectedLocalModel    *ui.Signal[string]
	CustomLocalModelDraft *ui.Signal[string]
	LocalEndpointDraft    *ui.Signal[string]
	LocalAPIKeyDraft      *ui.Signal[string]
	LocalDiscoveredModels *ui.Signal[[]string]
	LocalStatusText       *ui.Signal[string]
	LocalStatusError      *ui.Signal[bool]
	SavedLocalLLM         *ui.Signal[config.LocalLLMConfig]
	CLIAgents             *ui.Signal[[]OnboardingCLIAgent]
	CLITier2OptIn         *ui.Signal[bool]
	SelectedCLIID         *ui.Signal[string]
	SelectedCLIModel      *ui.Signal[string]
	AppliedCLIModel       *ui.Signal[string]
	CustomCLIModelDraft   *ui.Signal[string]
	CLIProbing            *ui.Signal[bool]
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

	// v0.7.0/v0.7.1 optional callbacks (all nil-safe).
	OnTrySandbox                      func()
	OnVerifyAndApplyPlatform          func(platform config.PlatformID, primaryKey, secondaryKey, region, workspaceID, customURL string)
	OnVerifyAndApplyPlatformWithModel func(platform config.PlatformID, primaryKey, secondaryKey, region, workspaceID, customURL, selectedModel string)
	OnContinueLocalBackground         func()
	OnProbeLocalBackend               func(backend, endpoint, apiKey string)
	OnApplyLocalBackend               func(backend, endpoint, apiKey, modelID string)
	OnDiscoverCLI                     func(allowTier2 bool)
	OnSelectCLI                       func(agentID string, allowTier2 bool)
	OnSelectCLIWithModel              func(agentID string, allowTier2 bool, modelID string)
	OnRevealAppInFinder               func()
	OnPollPermissions                 func()
	OnRunCoachTask                    func(taskID string) // "circle", "skill", "safety"
	OnTextOnlyModeChange              func(textOnly bool)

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
	initPlatform := defaultMultiPlatform(langSig.Peek())
	initLocalBackend := string(config.LocalRuntimeEmbedded)
	if buildflags.DisableExternalRuntimeDownload || buildflags.IsStoreBuild() {
		initLocalBackend = string(config.LocalRuntimeOllama)
	}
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
		ChooseAICard:          ui.NewSignal("multi_platform"),
		ChooseAISubview:       ui.NewSignal(""),
		SelectedPlatform:      ui.NewSignal(initPlatform),
		SelectedModel:         ui.NewSignal(firstPlatformPreset(initPlatform)),
		CustomModelDraft:      ui.NewSignal(""),
		ShowAllPlatforms:      ui.NewSignal(false),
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
		SelectedLocalBackend:  ui.NewSignal(initLocalBackend),
		SelectedLocalModel:    ui.NewSignal(config.DefaultOllamaVisionModel),
		CustomLocalModelDraft: ui.NewSignal(""),
		LocalEndpointDraft:    ui.NewSignal(""),
		LocalAPIKeyDraft:      ui.NewSignal(""),
		LocalDiscoveredModels: ui.NewSignalFunc[[]string](nil, slices.Equal),
		LocalStatusText:       ui.NewSignal(""),
		LocalStatusError:      ui.NewSignal(false),
		SavedLocalLLM:         ui.NewSignal(config.LocalLLMConfig{}),
		CLIAgents:             ui.NewSignalFunc[[]OnboardingCLIAgent](nil, slices.Equal),
		CLITier2OptIn:         ui.NewSignal(false),
		SelectedCLIID:         ui.NewSignal(""),
		SelectedCLIModel:      ui.NewSignal(""),
		AppliedCLIModel:       ui.NewSignal(""),
		CustomCLIModelDraft:   ui.NewSignal(""),
		CLIProbing:            ui.NewSignal(false),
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
		st.ChooseAICard.Set("multi_platform")
	}
	if st.ChooseAISubview != nil {
		st.ChooseAISubview.Set("")
	}
	resetLang := LangEN
	if st.Lang != nil {
		resetLang = st.Lang.Peek()
	}
	setOnboardingPlatform(st, defaultMultiPlatform(resetLang))
	if st.ShowAllPlatforms != nil {
		st.ShowAllPlatforms.Set(false)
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
	defaultLocalBackend := string(config.LocalRuntimeEmbedded)
	if !st.allowEmbeddedLocalBackend() {
		defaultLocalBackend = string(config.LocalRuntimeOllama)
	}
	if st.SelectedLocalBackend != nil {
		st.SelectedLocalBackend.Set(defaultLocalBackend)
	}
	if st.SelectedLocalModel != nil {
		st.SelectedLocalModel.Set(config.DefaultOllamaVisionModel)
	}
	if st.CustomLocalModelDraft != nil {
		st.CustomLocalModelDraft.Set("")
	}
	if st.LocalEndpointDraft != nil {
		st.LocalEndpointDraft.Set("")
	}
	if st.LocalAPIKeyDraft != nil {
		st.LocalAPIKeyDraft.Set("")
	}
	if st.LocalDiscoveredModels != nil {
		st.LocalDiscoveredModels.Set(nil)
	}
	if st.LocalStatusText != nil {
		st.LocalStatusText.Set("")
	}
	if st.LocalStatusError != nil {
		st.LocalStatusError.Set(false)
	}
	st.SetActivatedRoles(nil)
	st.SetCLIAgents(nil)
	if st.CLITier2OptIn != nil {
		st.CLITier2OptIn.Set(false)
	}
	if st.SelectedCLIID != nil {
		st.SelectedCLIID.Set("")
	}
	if st.SelectedCLIModel != nil {
		st.SelectedCLIModel.Set("")
	}
	if st.AppliedCLIModel != nil {
		st.AppliedCLIModel.Set("")
	}
	if st.CustomCLIModelDraft != nil {
		st.CustomCLIModelDraft.Set("")
	}
	if st.CLIProbing != nil {
		st.CLIProbing.Set(false)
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

func (st *OnboardingUIState) allowEmbeddedLocalBackend() bool {
	return !buildflags.DisableExternalRuntimeDownload && !st.isStoreChannel()
}

func (st *OnboardingUIState) showFinderReveal() bool {
	return runtime.GOOS == "darwin" || (st != nil && st.showFinderRevealForTest)
}

// OnboardingWindowOptions configures the v0.7.1 Glacier Onboarding wizard window (720×620).
// Caller MUST apply win.SetContentProtection(true) immediately after creation.
func OnboardingWindowOptions(state *OnboardingUIState) mygo.WindowOptions {
	return mygo.WindowOptions{
		Title:          copyFor(state.Lang.Get()).OnbTitle,
		Width:          720,
		Height:         620,
		UseContentSize: true,
		Hidden:         true,
		DisableResize:  false,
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
	case "store_cloud":
		return v.OnbCTAStoreCloud
	case "cli":
		if isStore {
			return v.OnbCTAStoreCloud
		}
		return v.OnbCTACLI
	default:
		return v.OnbCTAMultiPlatform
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
	if activeCard == "" || activeCard == "primary" {
		activeCard = "multi_platform"
	}
	isStore := state.isStoreChannel()
	if isStore && activeCard == "cli" {
		activeCard = "store_cloud"
	}
	r := ActiveRadiusSpec()

	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(580), s.Gap(4), s.Align(s.Start)).Children(func() {
		ui.Text(v.OnbChooseAITitle).Style(
			s.FontSize(24), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.LetterSpacing(-0.5),
		)
		ui.Text(v.OnbChooseAISub).Style(s.FontSize(14), s.TextColor(tokInkSecondary))
	})

	// Symmetric 2+2 Grid: two equal primary cards on top (~184px), two compact cards below (~84px).
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(580), s.Gap(12)).Children(func() {
		// Top row: Multi-model AI platform (left) + CLI Subscription / Store Cloud (right).
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Stretch)).Children(func() {
			multiSelected := activeCard == "multi_platform"
			multiBorder := s.RGBA(255, 255, 255, 0.22)
			var multiBorderW float32 = 1
			if multiSelected {
				multiBorder = s.Hex("#7DD3FC")
				multiBorderW = 2.5
			}
			// Borderless flex wrappers guarantee exact 50/50 outer widths regardless of selected border thickness.
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Column().Style(
					s.Width(s.Fill),
					s.Height(184),
					s.Padding(s.Pad(16, 18)),
					s.Radius(r.Card),
					ui.GradientFill(gradOnbPrimaryCard),
					s.BorderWidth(multiBorderW),
					s.BorderColor(multiBorder),
					s.Shadow(shadowSelected),
					s.Cursor(s.CursorPointer),
					motionState,
					s.Hover(ui.GradientFill(gradOnbPrimaryCardHover)),
					s.Pressed(s.Scale(0.99)),
				).Label(v.OnbCardMultiTitle).OnClick(func() {
					state.ChooseAICard.Set("multi_platform")
					if !slices.Contains(config.MultiModelPlatformIDs(), state.SelectedPlatform.Peek()) {
						setOnboardingPlatform(state, defaultMultiPlatform(lang))
					}
				}).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
						ui.Box().Style(
							s.Width(34), s.Height(34), s.Radius(10),
							s.Align(s.Center), s.Justify(s.Center),
							s.Background(s.RGBA(14, 26, 51, 0.24)),
						).Children(func() {
							ui.Icon(iconSparkles).Style(s.Width(18), s.Height(18), s.TextColor(s.Hex("#FFFFFF")))
						})
						ui.Spacer()
						ui.Row().Style(
							s.Padding(s.Pad(3, 10)),
							s.Radius(999),
							s.Background(s.RGBA(14, 26, 51, 0.28)),
						).Children(func() {
							ui.Text(v.OnbHeroBadge).Style(
								s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true),
							)
						})
					})
					ui.Spacer()
					ui.Column().Style(s.Gap(5), s.Align(s.Start)).Children(func() {
						ui.Text(v.OnbCardMultiTitle).Style(
							s.FontSize(18), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.LetterSpacing(-0.3),
						)
						ui.Text(v.OnbCardMultiSub).Style(
							s.FontSize(MinBodyFontSize), s.LineHeight(1.36), s.TextColor(s.RGBA(255, 255, 255, 0.94)),
						)
					})
				})
			})

			rightID := "cli"
			rightTitle := v.OnbCardCLITitle
			rightSub := v.OnbCardCLISub
			rightBadge := v.OnbCLICardBadge
			rightIcon := iconOnbTerminal
			if isStore {
				rightID = "store_cloud"
				rightTitle = v.OnbCardStoreCloudTitle
				rightSub = v.OnbCardStoreCloudSub
				rightBadge = v.OnbStoreCloudBadge
				rightIcon = iconOnbServer
			}
			rightSelected := activeCard == rightID
			rightBorder := tokBorder
			var rightBorderW float32 = 1
			rightBg := tokSurface
			if rightSelected {
				rightBorder = s.LightDark(s.Hex("#0284C7"), s.Hex("#7DD3FC"))
				rightBorderW = 2.5
				rightBg = s.LightDark(s.Hex("#F0F9FF"), s.RGBA(56, 189, 248, 0.12))
			}
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Column().Style(
					s.Width(s.Fill),
					s.Height(184),
					s.Padding(s.Pad(16, 18)),
					s.Radius(r.Card),
					s.Background(rightBg),
					s.BorderWidth(rightBorderW),
					s.BorderColor(rightBorder),
					s.Cursor(s.CursorPointer),
					motionState,
					s.Hover(s.Background(tokSurfaceHover)),
					s.Pressed(s.Scale(0.99)),
				).Label(rightTitle).OnClick(func() {
					state.ChooseAICard.Set(rightID)
				}).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
						ui.Box().Style(
							s.Width(34), s.Height(34), s.Radius(10),
							s.Align(s.Center), s.Justify(s.Center),
							s.Background(tokAccentSoft),
						).Children(func() {
							ui.Icon(rightIcon).Style(s.Width(18), s.Height(18), s.TextColor(tokAccentInk))
						})
						ui.Spacer()
						ui.Row().Style(
							s.Padding(s.Pad(3, 10)),
							s.Radius(999),
							s.Background(tokSurfaceSubtle),
							s.BorderWidth(1),
							s.BorderColor(tokBorder),
						).Children(func() {
							ui.Text(rightBadge).Style(
								s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkSecondary), s.NoWrap(true),
							)
						})
					})
					ui.Spacer()
					ui.Column().Style(s.Gap(5), s.Align(s.Start)).Children(func() {
						ui.Text(rightTitle).Style(
							s.FontSize(18), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.LetterSpacing(-0.3),
						)
						ui.Text(rightSub).Style(
							s.FontSize(MinBodyFontSize), s.LineHeight(1.36), s.TextColor(tokInkSecondary),
						)
					})
				})
			})
		})

		// Bottom row: Local model (left) + Single-vendor / custom API key (right).
		type compactOption struct {
			ID    string
			Icon  *ui.SVG
			Title string
			Sub   string
		}
		bottomOpts := []compactOption{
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
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Stretch)).Children(func() {
			for _, opt := range bottomOpts {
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
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Row().Style(
						s.Width(s.Fill),
						s.Height(84),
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
	renderChooseAIAPIKeySubviewFor(state, lang, ctx, "", "apikey")
}

func renderChooseAIAPIKeySubviewFor(state *OnboardingUIState, lang Language, ctx *ui.Context, forcedPlatform config.PlatformID, group string) {
	v := v070For(lang)
	r := ActiveRadiusSpec()
	platform := forcedPlatform
	if platform == "" {
		platform = state.SelectedPlatform.Get()
	}
	spec, ok := config.LookupPlatform(platform)
	if !ok {
		if group == "multi_platform" {
			platform = defaultMultiPlatform(lang)
		} else {
			platform = defaultSingleAPIPlatform(lang)
		}
		spec, _ = config.LookupPlatform(platform)
	}
	modelRole, modelPresets := config.PlatformPrimaryModelPresets(platform)
	roleLabel := v.OnbRoleVisionPlanner
	if modelRole == config.PlatformModelRoleRealtime {
		roleLabel = v.OnbRoleRealtime
	}
	updatePrefixHint := func() {
		state.PrefixHintText.Set(localizedPrefixHint(lang, state.APIKeyDraft.Peek()))
	}

	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(580), s.Gap(3), s.Align(s.Center)).Children(func() {
		ui.Text(platformDisplayLabel(platform, lang)).Style(
			s.FontSize(21), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.LetterSpacing(-0.4),
		)
		sub := v.OnbAPIKeySub
		if spec.RequiresDualKey {
			sub = v.OnbDoubaoSub
		}
		ui.Text(sub).Style(s.FontSize(MinBodyFontSize), s.TextColor(tokInkSecondary), s.TextAlign(s.Center))
	})

	// Minimal centered masked input card.
	ui.Column().Style(onbCenteredCard, s.MaxWidth(580), s.Padding(s.Pad(12, 16)), s.Gap(8)).Children(func() {
		if spec.RequiresDualKey {
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				ui.Text(v.OnbDoubaoVoiceLabel).Style(
					s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary),
				)
				ui.TextInput(state.APIKeyDraft).
					Password(true).
					Placeholder(v.OnbDoubaoVoicePH).
					Style(ccInputStyle, s.Width(s.Fill), s.Radius(r.Input), s.FontSize(14)).
					Label(v.OnbDoubaoVoiceInputLabel).
					OnChange(updatePrefixHint)
			})
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				ui.Text(v.OnbDoubaoArkLabel).Style(
					s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkSecondary),
				)
				ui.TextInput(state.SecondaryKeyDraft).
					Password(true).
					Placeholder(v.OnbDoubaoArkPH).
					Style(ccInputStyle, s.Width(s.Fill), s.Radius(r.Input), s.FontSize(14)).
					Label(v.OnbDoubaoArkInputLabel)
			})
		} else {
			ui.TextInput(state.APIKeyDraft).
				Password(true).
				Placeholder(v.OnbAPIKeyPH).
				Style(ccInputStyle, s.Width(s.Fill), s.Radius(r.Input), s.FontSize(14), s.Padding(s.Pad(9, 13))).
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
					Label(v.OnbWorkspaceLabel)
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
					hintText = localizedPrefixHint(lang, raw)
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
			ui.Icon(iconLock).Style(s.Width(13), s.Height(13), s.TextColor(tokInkMuted), s.NoShrink(true))
			ui.Text(v.OnbKeychainNote).Style(s.FontSize(MinBodyFontSize), s.TextColor(tokInkMuted), s.Grow(1), s.MinWidth(0))
		})
	})

	// Role-typed model selector block: preset chips + custom model ID override input.
	// Preset pills live inside an isolated ui.Dynamic so typing into CustomModelDraft keeps focus.
	ui.Column().Style(onbCenteredCard, s.MaxWidth(580), s.Padding(s.Pad(10, 16)), s.Gap(7)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(v.OnbModelSectionTitle).Style(
				s.FontSize(MinBodyFontSize), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary),
			)
			ui.Row().Style(
				s.Padding(s.Pad(2, 8)), s.Radius(999),
				s.Background(tokAccentSoft), s.BorderWidth(1), s.BorderColor(tokBorder),
			).Children(func() {
				ui.Text(roleLabel).Style(
					s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokAccentInk), s.NoWrap(true),
				)
			})
		})
		ui.Dynamic(func() {
			curSel := ""
			if state.SelectedModel != nil {
				curSel = strings.TrimSpace(state.SelectedModel.Get())
			}
			if curSel == "" && len(modelPresets) > 0 {
				curSel = modelPresets[0]
			}
			hasCustom := state.CustomModelDraft != nil && strings.TrimSpace(state.CustomModelDraft.Get()) != ""
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
				for _, preset := range modelPresets {
					m := preset
					selected := !hasCustom && curSel == m
					bg := tokSurfaceSubtle
					fg := tokInkPrimary
					bc := tokBorder
					if selected {
						bg = tokAccentSoft
						fg = tokAccentInk
						bc = tokAccent
					}
					ui.Row().Style(
						s.Padding(s.Pad(4, 10)),
						s.Radius(999),
						s.Background(bg),
						s.BorderWidth(1),
						s.BorderColor(bc),
						s.Cursor(s.CursorPointer),
						motionState,
					).Label(m).OnClick(func() {
						if state.SelectedModel != nil {
							state.SelectedModel.Set(m)
						}
						if state.CustomModelDraft != nil {
							state.CustomModelDraft.Set("")
						}
					}).Children(func() {
						ui.Text(m).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(fg), s.NoWrap(true))
					})
				}
			})
		})
		if state.CustomModelDraft != nil {
			ui.TextInput(state.CustomModelDraft).
				Placeholder(v.OnbCustomModelPH).
				Style(ccInputStyle, s.Width(s.Fill), s.Radius(r.Input), s.FontSize(MinBodyFontSize)).
				Label(v.OnbCustomModelLabel)
		}
	})

	// Grouped selectable platform pills (5 multi-model or 6 single-vendor) with toggle to show all 11.
	// Hidden when forcedPlatform is set (e.g. Store-channel custom gateway redirect).
	if forcedPlatform == "" {
		ui.Dynamic(func() {
			showAll := state.ShowAllPlatforms != nil && state.ShowAllPlatforms.Get()
			var specs []config.PlatformSpec
			heading := v.OnbChoosePlatformLabel
			toggleLbl := v.OnbShowGroupOnlyBtn
			if showAll {
				specs = config.PlatformCatalog()
			} else {
				toggleLbl = v.OnbShowAllPlatformsBtn
				var ids []config.PlatformID
				if group == "multi_platform" {
					ids = config.MultiModelPlatformIDs()
					heading = v.OnbMultiPlatformLabel
				} else {
					ids = config.SingleAPIPlatformIDs()
					heading = v.OnbSingleAPIPlatformLabel
				}
				for _, id := range ids {
					if ps, ok := config.LookupPlatform(id); ok {
						specs = append(specs, ps)
					}
				}
			}

			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(580), s.Gap(5), s.Align(s.Start)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(heading).Style(
						s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkSecondary),
					)
					ui.Spacer()
					ui.Row().Style(s.Cursor(s.CursorPointer), s.Padding(s.Pad(2, 6))).Label(toggleLbl).OnClick(func() {
						if state.ShowAllPlatforms != nil {
							state.ShowAllPlatforms.Set(!showAll)
						}
					}).Children(func() {
						ui.Text(toggleLbl).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokAccentInk), s.NoWrap(true))
					})
					ui.Row().Style(s.Cursor(s.CursorPointer), s.Padding(s.Pad(2, 6))).Label(v050Label(lang, "free_guide_btn")).OnClick(func() {
						target := config.FreeTierGuideURL(string(lang))
						if state.OnOpenURL != nil {
							state.OnOpenURL(target)
						} else if ctx != nil {
							ctx.OpenURL(target)
						}
					}).Children(func() {
						ui.Text(v050Label(lang, "free_guide_btn")).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkSecondary), s.NoWrap(true))
					})
				})
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
					for _, ps := range specs {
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
							s.Padding(s.Pad(4, 10)),
							s.Gap(5),
							s.Align(s.Center),
							s.Radius(999),
							s.Background(bg),
							s.BorderWidth(1),
							s.BorderColor(bc),
							s.Cursor(s.CursorPointer),
							motionState,
						).Label(lbl).OnClick(func() {
							setOnboardingPlatform(state, p.ID)
						}).Children(func() {
							if p.FreeTierAvailable {
								ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(tokStatusOKFg), s.NoShrink(true)).Label(v.OnbFreeTierLabel)
							}
							ui.Text(lbl).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(fg), s.NoWrap(true))
						})
					}
				})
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
			).Label(v.OnbProbeErrorLabel).Children(func() {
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
	allowEmbedded := state.allowEmbeddedLocalBackend()
	defaultBackend := string(config.LocalRuntimeEmbedded)
	if !allowEmbedded {
		defaultBackend = string(config.LocalRuntimeOllama)
	}
	backend := defaultBackend
	if state.SelectedLocalBackend != nil {
		if b := strings.ToLower(strings.TrimSpace(state.SelectedLocalBackend.Get())); b != "" {
			backend = b
		}
	}
	if !allowEmbedded && backend == string(config.LocalRuntimeEmbedded) {
		backend = string(config.LocalRuntimeOllama)
	}
	isEmbedded := allowEmbedded && backend == string(config.LocalRuntimeEmbedded)
	needsAPIKey := backend == string(config.LocalRuntimeLemonade) || backend == string(config.LocalRuntimeOMLX)

	type localBackendOpt struct {
		ID    string
		Label string
	}
	backends := make([]localBackendOpt, 0, 5)
	if allowEmbedded {
		backends = append(backends, localBackendOpt{string(config.LocalRuntimeEmbedded), v.OnbLocalBackendEmbedded})
	}
	backends = append(backends,
		localBackendOpt{string(config.LocalRuntimeOllama), "Ollama"},
		localBackendOpt{string(config.LocalRuntimeLMStudio), "LM Studio"},
		localBackendOpt{string(config.LocalRuntimeLemonade), "Lemonade"},
		localBackendOpt{string(config.LocalRuntimeOMLX), "oMLX"},
	)

	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(580), s.Gap(4), s.Align(s.Center)).Children(func() {
		ui.Text(v.OnbCardLocalTitle).Style(
			s.FontSize(22), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.LetterSpacing(-0.4),
		)
		localSub := v.OnbLocalSub
		if !allowEmbedded {
			localSub = v071Label(lang, "onb_local_store_sub")
		}
		ui.Text(localSub).Style(s.FontSize(MinBodyFontSize), s.TextColor(tokInkSecondary), s.TextAlign(s.Center))
	})

	ui.Column().Style(onbCenteredCard, s.MaxWidth(580), s.Padding(s.Pad(12, 16)), s.Gap(10)).Children(func() {
		// Header row with localized backends summary.
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Box().Style(
				s.Width(36), s.Height(36), s.Radius(10), s.NoShrink(true),
				s.Align(s.Center), s.Justify(s.Center), s.Background(tokAccentSoft),
			).Children(func() {
				ui.Icon(iconCpu).Style(s.Width(18), s.Height(18), s.TextColor(tokAccentInk))
			})
			ui.Column().Style(s.Gap(1), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(v.OnbLocalEngineTitle).Style(styleBodyLabel)
				subtitle := v.OnbLocalBackendsSubtitle
				if !allowEmbedded {
					subtitle = "Ollama · LM Studio · Lemonade · oMLX"
				}
				ui.Text(subtitle).Style(s.FontSize(MinBodyFontSize), s.TextColor(tokInkSecondary))
			})
		})

		// 5-backend switch pills.
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
			for _, bo := range backends {
				opt := bo
				selected := backend == opt.ID
				bg := tokSurfaceSubtle
				fg := tokInkPrimary
				bc := tokBorder
				if selected {
					bg = tokAccentSoft
					fg = tokAccentInk
					bc = tokAccent
				}
				ui.Row().Style(
					s.Padding(s.Pad(5, 11)), s.Radius(999),
					s.Background(bg), s.BorderWidth(1), s.BorderColor(bc),
					s.Cursor(s.CursorPointer), motionState,
				).Label(opt.Label).OnClick(func() {
					if state.SelectedLocalBackend != nil {
						state.SelectedLocalBackend.Set(opt.ID)
					}
					if state.LocalDiscoveredModels != nil {
						state.LocalDiscoveredModels.Set(nil)
					}
					if state.LocalStatusText != nil {
						state.LocalStatusText.Set("")
					}
					if state.LocalStatusError != nil {
						state.LocalStatusError.Set(false)
					}
					if opt.ID == string(config.LocalRuntimeEmbedded) {
						if state.LocalEndpointDraft != nil {
							state.LocalEndpointDraft.Set("")
						}
						if state.SelectedLocalModel != nil {
							cur := strings.TrimSpace(state.SelectedLocalModel.Peek())
							if cur != "qwen3-vl:4b" && cur != "gemma4:e4b" && cur != "qwen3-vl:8b" {
								state.SelectedLocalModel.Set(config.DefaultOllamaVisionModel)
							}
						}
					} else {
						if state.LocalEndpointDraft != nil {
							state.LocalEndpointDraft.Set(state.effectiveEndpointForLocalBackend(opt.ID))
						}
					}
				}).Children(func() {
					ui.Text(opt.Label).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(fg), s.NoWrap(true))
				})
			}
		})

		renderGlacierDivider()

		if isEmbedded {
			// Built-in 3 curated GGUF models + custom model/path + progress bar + download & enable.
			curated := config.CuratedLocalModels()
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.Text(v.OnbLocalModelSectionTitle).Style(
					s.FontSize(MinBodyFontSize), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary),
				)
				ui.Dynamic(func() {
					curModel := config.DefaultOllamaVisionModel
					if state.SelectedLocalModel != nil {
						if m := strings.TrimSpace(state.SelectedLocalModel.Get()); m != "" {
							curModel = m
						}
					}
					hasCustom := state.CustomLocalModelDraft != nil && strings.TrimSpace(state.CustomLocalModelDraft.Get()) != ""
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
						for _, spec := range curated {
							modelID := spec.ServedModelName
							chipLbl := fmt.Sprintf("%s · %s", modelID, spec.SizeGB)
							selected := !hasCustom && curModel == modelID
							bg := tokSurfaceSubtle
							fg := tokInkPrimary
							bc := tokBorder
							if selected {
								bg = tokAccentSoft
								fg = tokAccentInk
								bc = tokAccent
							}
							ui.Row().Style(
								s.Padding(s.Pad(5, 11)), s.Radius(999),
								s.Background(bg), s.BorderWidth(1), s.BorderColor(bc),
								s.Cursor(s.CursorPointer), motionState,
							).Label(modelID).OnClick(func() {
								if state.SelectedLocalModel != nil {
									state.SelectedLocalModel.Set(modelID)
								}
								if state.CustomLocalModelDraft != nil {
									state.CustomLocalModelDraft.Set("")
								}
							}).Children(func() {
								ui.Text(chipLbl).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(fg), s.NoWrap(true))
							})
						}
					})
				})
				if state.CustomLocalModelDraft != nil {
					ui.TextInput(state.CustomLocalModelDraft).
						Placeholder(v.OnbLocalEmbeddedCustomPH).
						Style(ccInputStyle, s.Width(s.Fill), s.Radius(r.Input), s.FontSize(MinBodyFontSize)).
						Label(v.OnbLocalCustomModelLabel)
				}
			})

			ui.Dynamic(func() {
				dlBusy := state.LocalDownloadBusy != nil && state.LocalDownloadBusy.Get()
				if !dlBusy {
					return
				}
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
				ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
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
			})
		} else {
			// External loopback backends: Ollama / LM Studio / Lemonade / oMLX.
			defaultEP := state.effectiveEndpointForLocalBackend(backend)
			ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					if state.LocalEndpointDraft != nil {
						ui.TextInput(state.LocalEndpointDraft).
							Placeholder(defaultEP).
							Style(ccInputStyle, s.Grow(1), s.Radius(r.Input), s.FontSize(MinBodyFontSize)).
							Label(v.OnbLocalEndpointLabel)
					}
					ui.Row().Style(styleGhostPillBtn, s.Padding(s.Pad(6, 12)), s.Radius(r.Button), s.NoShrink(true)).Label(v.OnbLocalProbeBtn).OnClick(func() {
						ep := defaultEP
						if state.LocalEndpointDraft != nil {
							if d := strings.TrimSpace(state.LocalEndpointDraft.Peek()); d != "" {
								ep = d
							}
						}
						apiKey := ""
						if state.LocalAPIKeyDraft != nil {
							apiKey = state.LocalAPIKeyDraft.Peek()
						}
						if state.OnProbeLocalBackend != nil {
							state.OnProbeLocalBackend(backend, ep, apiKey)
						}
					}).Children(func() {
						ui.Icon(iconRefresh).Style(s.Width(13), s.Height(13), s.TextColor(tokInkSecondary))
						ui.Text(v.OnbLocalProbeBtn).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
					})
				})

				if needsAPIKey && state.LocalAPIKeyDraft != nil {
					ui.TextInput(state.LocalAPIKeyDraft).
						Password(true).
						Placeholder(v.OnbLocalAPIKeyPH).
						Style(ccInputStyle, s.Width(s.Fill), s.Radius(r.Input), s.FontSize(MinBodyFontSize)).
						Label(v.OnbLocalAPIKeyLabel)
				}

				ui.Text(v.OnbLocalModelSectionTitle).Style(
					s.FontSize(MinBodyFontSize), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary),
				)
				ui.Dynamic(func() {
					var models []string
					if state.LocalDiscoveredModels != nil {
						models = state.LocalDiscoveredModels.Get()
					}
					if len(models) == 0 {
						models = []string{"qwen3-vl:4b", "gemma4:e4b", "qwen3-vl:8b"}
					}
					curModel := config.DefaultOllamaVisionModel
					if state.SelectedLocalModel != nil {
						if m := strings.TrimSpace(state.SelectedLocalModel.Get()); m != "" {
							curModel = m
						}
					}
					hasCustom := state.CustomLocalModelDraft != nil && strings.TrimSpace(state.CustomLocalModelDraft.Get()) != ""
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
						for _, mID := range models {
							m := mID
							selected := !hasCustom && curModel == m
							bg := tokSurfaceSubtle
							fg := tokInkPrimary
							bc := tokBorder
							if selected {
								bg = tokAccentSoft
								fg = tokAccentInk
								bc = tokAccent
							}
							ui.Row().Style(
								s.Padding(s.Pad(4, 10)), s.Radius(999),
								s.Background(bg), s.BorderWidth(1), s.BorderColor(bc),
								s.Cursor(s.CursorPointer), motionState,
							).Label(m).OnClick(func() {
								if state.SelectedLocalModel != nil {
									state.SelectedLocalModel.Set(m)
								}
								if state.CustomLocalModelDraft != nil {
									state.CustomLocalModelDraft.Set("")
								}
							}).Children(func() {
								ui.Text(m).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(fg), s.NoWrap(true))
							})
						}
					})
				})

				if state.CustomLocalModelDraft != nil {
					ui.TextInput(state.CustomLocalModelDraft).
						Placeholder(v.OnbLocalCustomModelPH).
						Style(ccInputStyle, s.Width(s.Fill), s.Radius(r.Input), s.FontSize(MinBodyFontSize)).
						Label(v.OnbLocalCustomModelLabel)
				}
			})
		}

		// Local backend status banner (isolated ui.Dynamic).
		ui.Dynamic(func() {
			if state.LocalStatusText == nil {
				return
			}
			msg := strings.TrimSpace(state.LocalStatusText.Get())
			if msg == "" {
				return
			}
			isErr := state.LocalStatusError != nil && state.LocalStatusError.Get()
			bg := tokStatusOKBg
			fg := tokStatusOKFg
			bc := s.LightDark(s.Hex("#A7F3D0"), s.RGBA(16, 185, 129, 0.35))
			if isErr {
				bg = tokStatusDangerBg
				fg = tokStatusDangerFg
				bc = s.LightDark(s.Hex("#FECACA"), s.RGBA(248, 113, 113, 0.35))
			}
			ui.Row().Style(
				s.Width(s.Fill), s.Padding(s.Pad(6, 10)), s.Radius(10),
				s.Background(bg), s.BorderWidth(1), s.BorderColor(bc),
			).Children(func() {
				ui.Text(msg).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(fg))
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			actionLbl := v.OnbLocalEnableBtn
			if isEmbedded {
				actionLbl = v.OnbLocalDownloadApplyBtn
			}
			ui.Row().Style(stylePrimaryPillBtn, s.Padding(s.Pad(7, 16))).Label(actionLbl).OnClick(func() {
				effModel := effectiveModelDraftPeek(state.CustomLocalModelDraft, state.SelectedLocalModel)
				ep := ""
				apiKey := ""
				if !isEmbedded {
					ep = state.effectiveEndpointForLocalBackend(backend)
					if state.LocalEndpointDraft != nil {
						if d := strings.TrimSpace(state.LocalEndpointDraft.Peek()); d != "" {
							ep = d
						}
					}
					if state.LocalAPIKeyDraft != nil {
						apiKey = state.LocalAPIKeyDraft.Peek()
					}
				}
				if state.OnApplyLocalBackend != nil {
					state.OnApplyLocalBackend(backend, ep, apiKey, effModel)
				} else if isEmbedded && state.OnContinueLocalBackground != nil {
					state.OnContinueLocalBackground()
				}
			}).Children(func() {
				ui.Text(actionLbl).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
			})
			ui.Spacer()
			ui.Row().Style(styleGhostPillBtn, s.Padding(s.Pad(6, 12)), s.Radius(r.Button)).Label(v.OnbLocalOpenSettingsBtn).OnClick(func() {
				if state.OnOpenSettings != nil {
					state.OnOpenSettings()
				}
			}).Children(func() {
				ui.Text(v.OnbLocalOpenSettingsBtn).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
			})
		})
	})
}

func renderChooseAICLISubview(state *OnboardingUIState, lang Language) {
	v := v070For(lang)
	r := ActiveRadiusSpec()
	if state.isStoreChannel() {
		renderChooseAIAPIKeySubviewFor(state, lang, ui.Current(), config.PlatformCustomGateway, "apikey")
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
					modelToSend := ""
					if selectedID != agent.ID {
						if state.SelectedCLIModel != nil {
							state.SelectedCLIModel.Set("")
						}
						if state.AppliedCLIModel != nil {
							state.AppliedCLIModel.Set("")
						}
						if state.CustomCLIModelDraft != nil {
							state.CustomCLIModelDraft.Set("")
						}
					} else if state.AppliedCLIModel != nil {
						modelToSend = strings.TrimSpace(state.AppliedCLIModel.Peek())
					}
					state.SelectedCLIID.Set(agent.ID)
					notifyOnboardingSelectCLI(state, agent.ID, tier2, modelToSend)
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

		// Tier-2 opt-in toggle (explicitly mentions AGY, Kimi, Cursor).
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
						modelToSend := ""
						if selectedID != agent.ID {
							if state.SelectedCLIModel != nil {
								state.SelectedCLIModel.Set("")
							}
							if state.AppliedCLIModel != nil {
								state.AppliedCLIModel.Set("")
							}
							if state.CustomCLIModelDraft != nil {
								state.CustomCLIModelDraft.Set("")
							}
						} else if state.AppliedCLIModel != nil {
							modelToSend = strings.TrimSpace(state.AppliedCLIModel.Peek())
						}
						state.SelectedCLIID.Set(agent.ID)
						notifyOnboardingSelectCLI(state, agent.ID, true, modelToSend)
					}).Children(func() {
						if agent.Installed || agent.ReadOnlyVerified {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(tokStatusOKFg), s.NoShrink(true))
						}
						ui.Text(agent.DisplayName).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(fg), s.NoWrap(true))
					})
				}
			})
		}

		// Optional CLI model selector expanded whenever an agent is selected.
		if selectedID != "" {
			renderGlacierDivider()
			cliPresets := config.CLIBridgeModelPresets(config.CLIBridgeKind(selectedID))
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.Text(v.OnbCLIModelSectionTitle).Style(
					s.FontSize(MinBodyFontSize), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary),
				)
				ui.Dynamic(func() {
					curModel := ""
					if state.SelectedCLIModel != nil {
						curModel = strings.TrimSpace(state.SelectedCLIModel.Get())
					}
					hasCustom := state.CustomCLIModelDraft != nil && strings.TrimSpace(state.CustomCLIModelDraft.Get()) != ""
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
						defSelected := !hasCustom && curModel == ""
						defBg := tokSurfaceSubtle
						defFg := tokInkPrimary
						defBc := tokBorder
						if defSelected {
							defBg = tokAccentSoft
							defFg = tokAccentInk
							defBc = tokAccent
						}
						ui.Row().Style(
							s.Padding(s.Pad(4, 10)), s.Radius(999),
							s.Background(defBg), s.BorderWidth(1), s.BorderColor(defBc),
							s.Cursor(s.CursorPointer), motionState,
						).Label(v.OnbCLIModelDefault).OnClick(func() {
							if state.SelectedCLIModel != nil {
								state.SelectedCLIModel.Set("")
							}
							if state.CustomCLIModelDraft != nil {
								state.CustomCLIModelDraft.Set("")
							}
							notifyOnboardingSelectCLI(state, selectedID, tier2, "")
						}).Children(func() {
							ui.Text(v.OnbCLIModelDefault).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(defFg), s.NoWrap(true))
						})
						for _, preset := range cliPresets {
							m := preset
							selected := !hasCustom && curModel == m
							bg := tokSurfaceSubtle
							fg := tokInkPrimary
							bc := tokBorder
							if selected {
								bg = tokAccentSoft
								fg = tokAccentInk
								bc = tokAccent
							}
							ui.Row().Style(
								s.Padding(s.Pad(4, 10)), s.Radius(999),
								s.Background(bg), s.BorderWidth(1), s.BorderColor(bc),
								s.Cursor(s.CursorPointer), motionState,
							).Label(m).OnClick(func() {
								if state.SelectedCLIModel != nil {
									state.SelectedCLIModel.Set(m)
								}
								if state.CustomCLIModelDraft != nil {
									state.CustomCLIModelDraft.Set("")
								}
								notifyOnboardingSelectCLI(state, selectedID, tier2, m)
							}).Children(func() {
								ui.Text(m).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(fg), s.NoWrap(true))
							})
						}
					})
				})
				if state.CustomCLIModelDraft != nil {
					ui.Dynamic(func() {
						draft := strings.TrimSpace(state.CustomCLIModelDraft.Get())
						modelErr := config.ValidateCLIBridgeModelID(draft)
						unappliedDraft := hasUnappliedCLICustomDraft(state)
						ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.TextInput(state.CustomCLIModelDraft).
									Placeholder(v.OnbCLICustomModelPH).
									Style(ccInputStyle, s.Grow(1), s.Radius(r.Input), s.FontSize(MinBodyFontSize)).
									Label(v.OnbCLICustomModelLabel)
								applyLbl := v050Label(lang, "cli_bridge_apply_model")
								ui.Row().Style(styleGhostPillBtn, s.Padding(s.Pad(6, 12)), s.Radius(r.Button), s.NoShrink(true)).Label(applyLbl).Disabled(modelErr != nil).OnClick(func() {
									trimmed := strings.TrimSpace(state.CustomCLIModelDraft.Peek())
									if err := config.ValidateCLIBridgeModelID(trimmed); err != nil {
										if state.StatusMessage != nil {
											state.StatusMessage.Set(v050Label(lang, "cli_bridge_model_invalid"))
										}
										return
									}
									if state.StatusMessage != nil && state.StatusMessage.Peek() == v050Label(lang, "cli_bridge_model_invalid") {
										state.StatusMessage.Set("")
									}
									notifyOnboardingSelectCLI(state, selectedID, tier2, effectiveModelDraftPeek(state.CustomCLIModelDraft, state.SelectedCLIModel))
								}).Children(func() {
									ui.Text(applyLbl).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Semibold), s.TextColor(tokAccent), s.NoWrap(true))
								})
							})
							if modelErr != nil {
								ui.Text(v050Label(lang, "cli_bridge_model_invalid")).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokStatusDangerFg))
							} else if unappliedDraft {
								ui.Text(v071Label(lang, "cli_bridge_apply_model_first")).Style(s.FontSize(MinBodyFontSize), s.FontWeight(s.Medium), s.TextColor(tokStatusWarnFg))
							}
						})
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
		case "multi_platform", "apikey":
			renderChooseAIAPIKeyFooter(state, lang, "")
		case "local":
			dlBusy := state.LocalDownloadBusy != nil && state.LocalDownloadBusy.Get()
			localReady := state.ProviderReady != nil && state.ProviderReady.Get()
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
				} else if localReady {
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
		case "cli":
			tier2 := state.CLITier2OptIn != nil && state.CLITier2OptIn.Get()
			refreshLbl := v070For(lang).OnbCLIRescanBtn
			selectedID := ""
			if state.SelectedCLIID != nil {
				selectedID = state.SelectedCLIID.Get()
			}
			cliProbing := state.CLIProbing != nil && state.CLIProbing.Get()
			unappliedDraft := hasUnappliedCLICustomDraft(state)
			cliModelErr := false
			if state.CustomCLIModelDraft != nil {
				cliModelErr = config.ValidateCLIBridgeModelID(strings.TrimSpace(state.CustomCLIModelDraft.Get())) != nil
			}
			cliProviderReady := state.ProviderReady != nil && state.ProviderReady.Get()
			cliReady := false
			if selectedID != "" && !cliProbing && !unappliedDraft && !cliModelErr && cliProviderReady {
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
						if state.CLIProbing != nil && state.CLIProbing.Peek() {
							return
						}
						if state.ProviderReady == nil || !state.ProviderReady.Peek() {
							return
						}
						if state.CustomCLIModelDraft != nil {
							draft := strings.TrimSpace(state.CustomCLIModelDraft.Peek())
							if err := config.ValidateCLIBridgeModelID(draft); err != nil {
								if state.StatusMessage != nil {
									state.StatusMessage.Set(v050Label(lang, "cli_bridge_model_invalid"))
								}
								return
							}
							applied := ""
							if state.AppliedCLIModel != nil {
								applied = strings.TrimSpace(state.AppliedCLIModel.Peek())
							}
							if draft != "" && draft != applied {
								if state.StatusMessage != nil {
									state.StatusMessage.Set(v071Label(lang, "cli_bridge_apply_model_first"))
								}
								return
							}
						}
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
			if activeCard == "" || activeCard == "primary" {
				activeCard = "multi_platform"
			}
			if isStore && activeCard == "cli" {
				activeCard = "store_cloud"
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
						if state.LocalEndpointDraft != nil && strings.TrimSpace(state.LocalEndpointDraft.Peek()) == "" && state.SelectedLocalBackend != nil {
							curBackend := strings.ToLower(strings.TrimSpace(state.SelectedLocalBackend.Peek()))
							if curBackend != "" && curBackend != string(config.LocalRuntimeEmbedded) {
								state.LocalEndpointDraft.Set(state.effectiveEndpointForLocalBackend(curBackend))
							}
						}
						state.ChooseAISubview.Set("local")
					case "apikey":
						if !slices.Contains(config.SingleAPIPlatformIDs(), state.SelectedPlatform.Peek()) {
							setOnboardingPlatform(state, defaultSingleAPIPlatform(lang))
						}
						if state.ShowAllPlatforms != nil {
							state.ShowAllPlatforms.Set(false)
						}
						state.ChooseAISubview.Set("apikey")
					case "store_cloud":
						setOnboardingPlatform(state, config.PlatformGemini)
						if state.ShowAllPlatforms != nil {
							state.ShowAllPlatforms.Set(false)
						}
						state.ChooseAISubview.Set("apikey")
					case "cli":
						if isStore {
							setOnboardingPlatform(state, config.PlatformGemini)
							if state.ShowAllPlatforms != nil {
								state.ShowAllPlatforms.Set(false)
							}
							state.ChooseAISubview.Set("apikey")
							return
						}
						state.ChooseAISubview.Set("cli")
						if state.OnDiscoverCLI != nil {
							state.OnDiscoverCLI(state.CLITier2OptIn.Get())
						}
					default:
						if !slices.Contains(config.MultiModelPlatformIDs(), state.SelectedPlatform.Peek()) {
							setOnboardingPlatform(state, defaultMultiPlatform(lang))
						}
						if state.ShowAllPlatforms != nil {
							state.ShowAllPlatforms.Set(false)
						}
						state.ChooseAISubview.Set("multi_platform")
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
		if state.ChooseAISubview != nil && state.ChooseAISubview.Peek() == "multi_platform" {
			platform = defaultMultiPlatform(lang)
		} else {
			platform = defaultSingleAPIPlatform(lang)
		}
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
			effModel := effectiveModelDraftPeek(state.CustomModelDraft, state.SelectedModel)
			if state.OnVerifyAndApplyPlatformWithModel != nil {
				state.OnVerifyAndApplyPlatformWithModel(
					platform,
					state.APIKeyDraft.Peek(),
					state.SecondaryKeyDraft.Peek(),
					state.BailianRegion.Peek(),
					state.BailianWorkspaceDraft.Peek(),
					state.CustomBaseURLDraft.Peek(),
					effModel,
				)
			} else if state.OnVerifyAndApplyPlatform != nil {
				state.OnVerifyAndApplyPlatform(
					platform,
					state.APIKeyDraft.Peek(),
					state.SecondaryKeyDraft.Peek(),
					state.BailianRegion.Peek(),
					state.BailianWorkspaceDraft.Peek(),
					state.CustomBaseURLDraft.Peek(),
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

	// Keep default multi-model platform aligned with language changes until explicitly changed.
	if state.Lang != nil && state.SelectedPlatform != nil {
		ui.Watch(func() Language { return state.Lang.Get() }, func(next, prev Language) {
			if next == prev {
				return
			}
			if state.ChooseAISubview != nil && state.ChooseAISubview.Peek() != "" {
				return
			}
			if state.SelectedPlatform.Peek() == defaultMultiPlatform(prev) {
				setOnboardingPlatform(state, defaultMultiPlatform(next))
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
								case "multi_platform":
									renderChooseAIAPIKeySubviewFor(state, lang, ctx, "", "multi_platform")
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
