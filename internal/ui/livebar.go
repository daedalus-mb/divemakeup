package ui

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/buildflags"
	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
)

const (
	liveBarCompactWidth     = 260
	liveBarCompactExecWidth = 328
	liveBarSingleWinExtraW  = 86
	liveBarCompactHeight    = 44
	liveBarMiniSize         = 44
	liveBarWindowWidth      = 520
	liveBarCompactH         = 66 // 6px soft shadow breathing + 54px crisp single-row Liquid Glass capsule + 6px
	liveBarBannerExtraH     = 78
	liveBarConsentH         = 160 // Fits Consent title + 2-line warning + 2 action buttons + card padding & shadow
	liveBarPermBannerH      = 196 // Fits macOS permission banner title + 2-line desc + up to 2 wrapped button rows + shadow
	liveBarAIConsentH       = 264 // Fits Third-Party AI Consent title + provider + data list + body + privacy link + Agree/Cancel at >=13px
	liveBarTranscriptH      = 54
	liveBarSkillGuideH      = 52 // 44px compact active skill strip + 8px container gap
	liveBarDragThresholdDIP = 4.0
)

// pointerWindowDragSession implements thresholded manual window dragging for clickable
// LiveBar / MiniOrb surfaces using absolute screen cursor coordinates (since MyGo forbids
// combining .DragWindow() with .OnClick()/.OnPointer() on the same element).
type pointerWindowDragSession struct {
	mu          sync.Mutex
	dragGen     uint64
	pressed     bool
	dragging    bool
	canDrag     bool
	pressScreen mygo.Point
	pressWinX   int
	pressWinY   int
	lastTargetX int
	lastTargetY int
	state       *LiveBarState
}

func newPointerWindowDragSession(state *LiveBarState) *pointerWindowDragSession {
	return &pointerWindowDragSession{state: state}
}

func (s *pointerWindowDragSession) HandlePointer(ev ui.PointerEvent, onClick func()) {
	if s == nil || ev.Button != 0 {
		return
	}
	switch ev.Kind {
	case ui.PointerPress:
		st := s.state
		canDrag := st != nil && !st.DisableManualPointerDrag &&
			st.OnGetCursorScreenPoint != nil && st.OnGetWindowPos != nil && st.OnMoveWindow != nil
		var pressScreen mygo.Point
		var pressWinX, pressWinY int
		if canDrag {
			pressScreen = st.OnGetCursorScreenPoint()
			pressWinX, pressWinY = st.OnGetWindowPos()
		}
		s.mu.Lock()
		s.dragGen++
		s.pressed = true
		s.dragging = false
		s.canDrag = canDrag
		s.pressScreen = pressScreen
		s.pressWinX = pressWinX
		s.pressWinY = pressWinY
		s.lastTargetX = pressWinX
		s.lastTargetY = pressWinY
		s.mu.Unlock()

	case ui.PointerMove:
		s.mu.Lock()
		if !s.pressed || !s.canDrag {
			s.mu.Unlock()
			return
		}
		gen := s.dragGen
		pressScreen := s.pressScreen
		pressWinX, pressWinY := s.pressWinX, s.pressWinY
		dragging := s.dragging
		st := s.state
		s.mu.Unlock()

		if st == nil || st.OnGetCursorScreenPoint == nil {
			return
		}
		cur := st.OnGetCursorScreenPoint()
		dx := cur.X - pressScreen.X
		dy := cur.Y - pressScreen.Y
		if !dragging && float64(dx*dx+dy*dy) >= liveBarDragThresholdDIP*liveBarDragThresholdDIP {
			dragging = true
		}
		if !dragging {
			return
		}
		tx := pressWinX + dx
		ty := pressWinY + dy

		s.mu.Lock()
		if !s.pressed || s.dragGen != gen {
			s.mu.Unlock()
			return
		}
		s.dragging = true
		s.lastTargetX = tx
		s.lastTargetY = ty
		moveFn := st.OnMoveWindow
		s.mu.Unlock()
		if moveFn != nil {
			moveFn(tx, ty)
		}

	case ui.PointerRelease:
		s.mu.Lock()
		if !s.pressed {
			s.mu.Unlock()
			return
		}
		gen := s.dragGen
		canDrag := s.canDrag
		wasDragging := s.dragging
		pressScreen := s.pressScreen
		pressWinX, pressWinY := s.pressWinX, s.pressWinY
		lastX, lastY := s.lastTargetX, s.lastTargetY
		st := s.state
		s.mu.Unlock()

		if canDrag && st != nil && st.OnGetCursorScreenPoint != nil {
			cur := st.OnGetCursorScreenPoint()
			dx := cur.X - pressScreen.X
			dy := cur.Y - pressScreen.Y
			if float64(dx*dx+dy*dy) >= liveBarDragThresholdDIP*liveBarDragThresholdDIP {
				wasDragging = true
				lastX = pressWinX + dx
				lastY = pressWinY + dy
			}
		}

		s.mu.Lock()
		if !s.pressed || s.dragGen != gen {
			s.mu.Unlock()
			return
		}
		s.pressed = false
		s.dragging = false
		s.canDrag = false
		s.lastTargetX = lastX
		s.lastTargetY = lastY
		s.mu.Unlock()

		if wasDragging {
			if st != nil && st.OnCommitWindowDrag != nil {
				st.OnCommitWindowDrag(lastX, lastY)
			}
			return
		}
		if onClick != nil {
			onClick()
		}

	case ui.PointerCancel:
		s.mu.Lock()
		if !s.pressed {
			s.mu.Unlock()
			return
		}
		wasDragging := s.dragging
		lastX, lastY := s.lastTargetX, s.lastTargetY
		st := s.state
		s.pressed = false
		s.dragging = false
		s.canDrag = false
		s.dragGen++
		s.mu.Unlock()
		if wasDragging && st != nil && st.OnCommitWindowDrag != nil {
			st.OnCommitWindowDrag(lastX, lastY)
		}
	}
}

func (s *pointerWindowDragSession) Cancel() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.dragGen++
	s.pressed = false
	s.dragging = false
	s.canDrag = false
	s.mu.Unlock()
}

func (s *pointerWindowDragSession) IsDragging() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	v := s.dragging
	s.mu.Unlock()
	return v
}

// LiveBarState holds reactive Signals for Dive Makeup's single-row Liquid Glass floating capsule.
// All Signal mutations MUST occur on the LiveBar UI thread (marshal background events via UIDispatcher).
type LiveBarState struct {
	Lang                     *ui.Signal[Language]
	Theme                    *ui.Signal[ThemeMode]
	ReduceMotion             *ui.Signal[bool]
	CompactIsland            *ui.Signal[bool]
	CollapsedMini            *ui.Signal[bool]
	Busy                     *ui.Signal[bool]
	Speaking                 *ui.Signal[bool]
	OrbOverride              *ui.Signal[OrbState]
	MicRMS                   *ui.Signal[float32]
	Hovered                  *ui.Signal[bool]
	Listening                *ui.Signal[bool]
	VoiceConnecting          *ui.Signal[bool]
	VoiceTranscribing        *ui.Signal[bool]
	SingleWin                *ui.Signal[bool]
	LockedAppLabel           *ui.Signal[string]
	MenuOpen                 *ui.Signal[bool]
	StatusText               *ui.Signal[string]
	Phase                    *ui.Signal[control.SessionPhase]
	Epoch                    *ui.Signal[uint64]
	ActiveIssue              *ui.Signal[*control.Issue]
	LauncherConnected        *ui.Signal[bool]
	ExecMode                 *ui.Signal[bool]
	ApprovalTier             *ui.Signal[string]
	ExecPermNeeded           *ui.Signal[string]
	ExecStarting             *ui.Signal[bool]
	ExecTaskActive           *ui.Signal[bool]
	ExecTaskStage            *ui.Signal[string]
	ConsentPending           *ui.Signal[bool]
	AIConsentPending         *ui.Signal[*[]ThirdPartyAIProviderInfo]
	ExecStatusHint           *ui.Signal[string]
	TranscriptText           *ui.Signal[string]
	ActiveSkill              *ui.Signal[*SkillRunStatus]
	OnSkillNextStep          func()
	OnSkillStop              func()
	OnTogglePTT              func(listening bool)
	OnLatchPTT               func()
	OnAbortPTT               func()
	OnOpenInput              func()
	OnOpenIslandSheet        func(initialMode IslandSheetMode)
	OnStartLive              func()
	OnOpenSetting            func()
	OnOpenPermissions        func()
	OnOpenGuide              func()
	OnOpenReplay             func()
	OnHide                   func()
	OnQuit                   func()
	OnDesiredHeight          func(height int)
	OnDesiredSize            func(w, h int)
	OnQuickToggleExec        func()
	OnOpenExecPermSettings   func(target string)
	OnRetryEnableExec        func()
	OnDismissExecPerm        func()
	OnConfirmEnableExec      func()
	OnRequestEnableExec      func()
	OnCancelExecTask         func()
	OnDisableExec            func()
	OnAgreeAIConsent         func(providerIDs []string)
	OnCancelAIConsent        func()
	OnOpenURL                func(url string)
	OnLangChange             func(lang Language)
	OnInterrupt              func()
	OnStop                   func()
	OnIssueAction            func(action control.IssueActionKind)
	OnContext                func(ctx *ui.Context)
	OnGetCursorScreenPoint   func() mygo.Point
	OnGetWindowPos           func() (int, int)
	OnMoveWindow             func(x, y int)
	OnCommitWindowDrag       func(x, y int)
	DisableManualPointerDrag bool
	dragSession              *pointerWindowDragSession
}

func (st *LiveBarState) ensureDragSession() *pointerWindowDragSession {
	if st == nil {
		return nil
	}
	if st.dragSession == nil {
		st.dragSession = newPointerWindowDragSession(st)
	}
	return st.dragSession
}

// CancelActiveDrag clears any in-flight manual pointer drag so hiding, blurring, or handing
// off to IslandSheet never commits stale coordinates or triggers a stray click.
func (st *LiveBarState) CancelActiveDrag() {
	if st == nil || st.dragSession == nil {
		return
	}
	st.dragSession.Cancel()
}

// IsManualDragging reports whether a thresholded pointer drag is currently moving the window.
func (st *LiveBarState) IsManualDragging() bool {
	if st == nil || st.dragSession == nil {
		return false
	}
	return st.dragSession.IsDragging()
}

// NewLiveBarState constructs initial LiveBar state in conservative read-only Tutor mode.
// CompactIsland defaults to false here to preserve backward compatibility with legacy layout callers;
// use NewCompactLiveBarStateWithLang for the v0.7.0 260×44 compact floating island.
func NewLiveBarState(lang Language, initialEpoch uint64) *LiveBarState {
	return NewLiveBarStateWithLang(ui.NewSignal(lang), initialEpoch)
}

// NewLiveBarStateWithLang creates a LiveBarState sharing an externally owned language Signal.
func NewLiveBarStateWithLang(langSig *ui.Signal[Language], initialEpoch uint64) *LiveBarState {
	if langSig == nil {
		langSig = ui.NewSignal(LangZH)
	}
	c := copyFor(langSig.Get())
	st := &LiveBarState{
		Lang:              langSig,
		Theme:             ui.NewSignal(ThemeLight),
		ReduceMotion:      ui.NewSignal(false),
		CompactIsland:     ui.NewSignal(false),
		CollapsedMini:     ui.NewSignal(false),
		Busy:              ui.NewSignal(false),
		Speaking:          ui.NewSignal(false),
		OrbOverride:       ui.NewSignal(OrbIdle),
		MicRMS:            ui.NewSignal(float32(0)),
		Hovered:           ui.NewSignal(false),
		Listening:         ui.NewSignal(false),
		VoiceConnecting:   ui.NewSignal(false),
		VoiceTranscribing: ui.NewSignal(false),
		SingleWin:         ui.NewSignal(false),
		LockedAppLabel:    ui.NewSignal(""),
		MenuOpen:          ui.NewSignal(false),
		StatusText:        ui.NewSignal(c.ModeTutor),
		Phase:             ui.NewSignal(control.SessionPhaseActive),
		Epoch:             ui.NewSignal(initialEpoch),
		ActiveIssue:       ui.NewSignal[*control.Issue](nil),
		LauncherConnected: ui.NewSignal(false),
		ExecMode:          ui.NewSignal(false),
		ApprovalTier:      ui.NewSignal("relaxed_safe"),
		ExecPermNeeded:    ui.NewSignal(""),
		ExecStarting:      ui.NewSignal(false),
		ExecTaskActive:    ui.NewSignal(false),
		ExecTaskStage:     ui.NewSignal(""),
		ConsentPending:    ui.NewSignal(false),
		AIConsentPending:  ui.NewSignal[*[]ThirdPartyAIProviderInfo](nil),
		ExecStatusHint:    ui.NewSignal(""),
		TranscriptText:    ui.NewSignal(""),
		ActiveSkill:       ui.NewSignal[*SkillRunStatus](nil),
	}
	st.dragSession = newPointerWindowDragSession(st)
	return st
}

// NewCompactLiveBarState creates a v0.7.0 compact 260×44 floating island LiveBarState.
func NewCompactLiveBarState(lang Language, initialEpoch uint64) *LiveBarState {
	return NewCompactLiveBarStateWithLang(ui.NewSignal(lang), initialEpoch)
}

// NewCompactLiveBarStateWithLang creates a v0.7.0 compact 260×44 floating island LiveBarState
// sharing an externally owned language Signal.
func NewCompactLiveBarStateWithLang(langSig *ui.Signal[Language], initialEpoch uint64) *LiveBarState {
	st := NewLiveBarStateWithLang(langSig, initialEpoch)
	st.CompactIsland.Set(true)
	return st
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
	if (st.Listening != nil && st.Listening.Get()) || (st.VoiceConnecting != nil && st.VoiceConnecting.Get()) {
		return OrbListening
	}
	if st.VoiceTranscribing != nil && st.VoiceTranscribing.Get() {
		return OrbThinking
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
	if st.OrbOverride != nil {
		if ov := st.OrbOverride.Get(); ov == OrbThinking || ov == OrbSpeaking || ov == OrbDone {
			return ov
		}
	}
	if st.Speaking != nil && st.Speaking.Get() {
		return OrbSpeaking
	}
	if st.Busy != nil && st.Busy.Get() {
		return OrbThinking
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

func (st *LiveBarState) showExecModeBadge() bool {
	return !buildflags.DisableControlledExecution && st != nil && st.LauncherConnected != nil && st.LauncherConnected.Get()
}

func (st *LiveBarState) hasExecPermNeeded() bool {
	return !buildflags.DisableControlledExecution && st != nil && st.ExecPermNeeded != nil && strings.TrimSpace(st.ExecPermNeeded.Get()) != ""
}

type execModeBadgeVisualSpec struct {
	label  string
	bg     s.Color
	fg     s.Color
	border s.Color
}

func execModeBadgeLabel(lang Language, execMode bool, tier string) string {
	return execModeBadgeVisual(lang, execMode, tier).label
}

func execModeBadgeVisual(lang Language, execMode bool, tier string) execModeBadgeVisualSpec {
	v := v076For(lang)
	normTier := strings.ToLower(strings.TrimSpace(tier))
	if execMode && normTier == string(config.ApprovalPolicyFullAuto) {
		return execModeBadgeVisualSpec{
			label:  v078For(lang).ModeBadgeFullAuto,
			bg:     s.LightDark(s.Hex("#F5F3FF"), s.RGBA(124, 58, 237, 0.26)),
			fg:     s.LightDark(s.Hex("#7C3AED"), s.Hex("#F5D0FE")),
			border: s.LightDark(s.Hex("#F43F5E"), s.RGBA(244, 63, 94, 0.62)),
		}
	}
	if execMode && normTier != "standard" && normTier != "strict" {
		return execModeBadgeVisualSpec{
			label:  v.ModeBadgeAuto,
			bg:     s.LightDark(s.Hex("#EEF2FF"), s.RGBA(99, 102, 241, 0.22)),
			fg:     s.LightDark(s.Hex("#3730A3"), s.Hex("#A5B4FC")),
			border: s.LightDark(s.Hex("#C7D2FE"), s.RGBA(129, 140, 248, 0.38)),
		}
	}
	if execMode {
		return execModeBadgeVisualSpec{
			label:  v.ModeBadgeApproval,
			bg:     tokStatusWarnBg,
			fg:     tokStatusWarnFg,
			border: s.LightDark(s.Hex("#FDE68A"), s.RGBA(245, 158, 11, 0.38)),
		}
	}
	return execModeBadgeVisualSpec{
		label:  v.ModeBadgeReadOnly,
		bg:     tokStatusOKBg,
		fg:     tokStatusOKFg,
		border: s.LightDark(s.Hex("#A7F3D0"), s.RGBA(16, 185, 129, 0.38)),
	}
}

func renderWindowLockPillBadge(langSig *ui.Signal[Language], labelSig *ui.Signal[string], onClick func()) {
	textFn := func() string {
		lang := LangZH
		if langSig != nil {
			lang = langSig.Get()
		}
		appLabel := ""
		if labelSig != nil {
			appLabel = strings.TrimSpace(labelSig.Get())
		}
		if appLabel != "" {
			runes := []rune(appLabel)
			if len(runes) > 8 {
				appLabel = string(runes[:7]) + "…"
			}
			return fmt.Sprintf(v0710Label(lang, "win_lock_active_badge_fmt"), appLabel)
		}
		return v0710Label(lang, "win_lock_active_badge")
	}
	ui.Box().Style(
		s.Padding(s.Pad(3, 7)),
		s.Radius(999),
		s.NoShrink(true),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(tokAccentSoft),
		s.BorderWidth(1),
		s.BorderColor(tokAccent),
		s.Cursor(s.CursorPointer),
	).Label(textFn).OnClick(func() {
		if onClick != nil {
			onClick()
		}
	}).Children(func() {
		ui.Text(textFn).Style(
			s.FontSize(11),
			s.FontWeight(s.Semibold),
			s.TextColor(tokAccentInk),
			s.NoWrap(true),
		)
	})
}

func renderExecModePillBadge(langSig *ui.Signal[Language], execModeSig *ui.Signal[bool], tierSig *ui.Signal[string], onClick func()) {
	specFn := func() execModeBadgeVisualSpec {
		lang := LangZH
		if langSig != nil {
			lang = langSig.Get()
		}
		execMode := execModeSig != nil && execModeSig.Get()
		tier := ""
		if tierSig != nil {
			tier = tierSig.Get()
		}
		return execModeBadgeVisual(lang, execMode, tier)
	}
	ui.Box().Style(
		s.Padding(s.Pad(3, 8)),
		s.Radius(999),
		s.NoShrink(true),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(func() s.Color { return specFn().bg }),
		s.BorderWidth(1),
		s.BorderColor(func() s.Color { return specFn().border }),
		s.Cursor(s.CursorPointer),
		s.Pressed(s.Scale(0.95)),
	).Label(func() string { return specFn().label }).OnClick(func() {
		if onClick != nil {
			onClick()
		}
	}).Children(func() {
		ui.Text(func() string { return specFn().label }).Style(
			s.FontSize(12),
			s.FontWeight(s.Semibold),
			s.TextColor(func() s.Color { return specFn().fg }),
			s.NoWrap(true),
		)
	})
}

func normalizeExecPermTarget(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return ""
	case "accessibility":
		return "accessibility"
	case "input_monitoring":
		return "input_monitoring"
	default:
		return "both"
	}
}

func execPermNeededDesc(lang Language, target string) string {
	v := v076For(lang)
	switch target {
	case "accessibility":
		return v.PermNeededAccessibilityDesc
	case "input_monitoring":
		return v.PermNeededInputMonDesc
	default:
		return v.PermNeededBothDesc
	}
}

func renderExecPermButtons(lang Language, target string, rad RadiusSpec, compact bool, onOpen func(target string), onRetry func()) {
	v := v076For(lang)
	pad := s.Pad(6, 12)
	fontSize := CaptionFontSize
	if compact {
		pad = s.Pad(5, 10)
		fontSize = 12
	}
	if target == "accessibility" || target == "both" {
		ui.Row().Style(stylePrimaryPillBtn, s.Padding(pad), s.Radius(rad.Button), s.NoShrink(true)).Label(v.OpenAccessibilityBtn).OnClick(func() {
			if onOpen != nil {
				onOpen("accessibility")
			}
		}).Children(func() {
			ui.Text(v.OpenAccessibilityBtn).Style(s.FontSize(fontSize), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
		})
	}
	if target == "input_monitoring" || target == "both" {
		ui.Row().Style(stylePrimaryPillBtn, s.Padding(pad), s.Radius(rad.Button), s.NoShrink(true)).Label(v.OpenInputMonBtn).OnClick(func() {
			if onOpen != nil {
				onOpen("input_monitoring")
			}
		}).Children(func() {
			ui.Text(v.OpenInputMonBtn).Style(s.FontSize(fontSize), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
		})
	}
	ui.Row().Style(styleGhostPillBtn, s.Padding(pad), s.Radius(rad.Button), s.NoShrink(true)).Label(v.RetryExecBtn).OnClick(func() {
		if onRetry != nil {
			onRetry()
		}
	}).Children(func() {
		ui.Text(v.RetryExecBtn).Style(s.FontSize(fontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
	})
}

func (st *LiveBarState) extraLayersHeight() int {
	h := 0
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
	} else if !buildflags.DisableControlledExecution && !st.hasExecPermNeeded() && strings.TrimSpace(st.ExecStatusHint.Get()) != "" {
		h += liveBarBannerExtraH
	}
	if st.hasExecPermNeeded() {
		h += liveBarPermBannerH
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

// DesiredSize returns the exact tight (width, height) for the LiveBar window across
// compact 260×44 island, 44×44 mini-orb, legacy 520×66 bar, and expanded banner states.
func (st *LiveBarState) DesiredSize() (int, int) {
	if st == nil {
		return liveBarWindowWidth, liveBarCompactH
	}
	extra := st.extraLayersHeight()
	if st.CompactIsland != nil && st.CompactIsland.Get() {
		if extra > 0 {
			return liveBarWindowWidth, liveBarCompactHeight + extra + 8
		}
		if st.CollapsedMini != nil && st.CollapsedMini.Get() {
			return liveBarMiniSize, liveBarMiniSize
		}
		w := liveBarCompactWidth
		if st.showExecModeBadge() {
			w = liveBarCompactExecWidth
		}
		if st.SingleWin != nil && st.SingleWin.Get() {
			w += liveBarSingleWinExtraW
		}
		return w, liveBarCompactHeight
	}
	return liveBarWindowWidth, liveBarCompactH + extra
}

// DesiredHeight computes the exact tight window height for visible LiveBar layers so transparent
// areas below the capsule NEVER create an invisible click-intercepting hole (Audit P0-10).
func (st *LiveBarState) DesiredHeight() int {
	_, h := st.DesiredSize()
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
		// Summary uses s.MaxLines(2) at 13px CaptionFontSize; reserve 48px for 2 crisp lines.
		h += 48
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
		// Estimate pill width conservatively at 13px (CJK ~14px/rune, ASCII ~9px/rune + 36px horizontal padding).
		pillW := 36
		for _, r := range lbl {
			if r > 0x7F {
				pillW += 14
			} else {
				pillW += 9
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
		h += rows*42 + (rows-1)*8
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

// AbortListening cancels active or connecting PTT capture without triggering OnTogglePTT(false) turn commit.
func (st *LiveBarState) AbortListening() {
	wasListening := st.Listening != nil && st.Listening.Get()
	wasConnecting := st.VoiceConnecting != nil && st.VoiceConnecting.Get()
	if st.VoiceTranscribing != nil && st.VoiceTranscribing.Get() {
		st.VoiceTranscribing.Set(false)
	}
	if !wasListening && !wasConnecting {
		return
	}
	if wasConnecting {
		st.VoiceConnecting.Set(false)
	}
	if wasListening {
		st.Listening.Set(false)
	}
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

// LiveBarWindowOptions returns upstream MyGo v1.0.0-beta.14 options for the floating
// Liquid Glass capsule sized tightly to its active content.
func LiveBarWindowOptions(state *LiveBarState) mygo.WindowOptions {
	initW, initH := liveBarWindowWidth, liveBarCompactH
	if state != nil {
		initW, initH = state.DesiredSize()
	}
	return mygo.WindowOptions{
		Title:          "Dive Makeup LiveBar",
		Width:          initW,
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
		Vibrancy:       mygo.VibrancyNone,
		CornerRadius:   0,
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

	type liveBarSizePair struct{ w, h int }
	ui.Watch(func() liveBarSizePair {
		w, h := state.DesiredSize()
		return liveBarSizePair{w: w, h: h}
	}, func(next, _ liveBarSizePair) {
		if state.OnDesiredSize != nil {
			state.OnDesiredSize(next.w, next.h)
		} else if state.OnDesiredHeight != nil {
			state.OnDesiredHeight(next.h)
		}
	})

	reduceFn := func() bool {
		return state.ReduceMotion != nil && state.ReduceMotion.Get()
	}
	micRMSFn := func() float32 {
		if state.MicRMS == nil {
			return 0
		}
		return state.MicRMS.Get()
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
	barRadius := PlatformBarRadius()
	compactModeFn := func() bool {
		return state.CompactIsland != nil && state.CompactIsland.Get()
	}
	openSheet := func(initialMode IslandSheetMode) {
		if state.MenuOpen != nil {
			state.MenuOpen.Set(false)
		}
		if state.OnOpenIslandSheet != nil {
			state.OnOpenIslandSheet(initialMode)
			return
		}
		if initialMode == IslandModeSettings {
			if state.OnOpenSetting != nil {
				state.OnOpenSetting()
			}
			return
		}
		if state.OnOpenInput != nil {
			state.OnOpenInput()
		}
	}
	voiceConnectingFn := func() bool {
		return state.VoiceConnecting != nil && state.VoiceConnecting.Get()
	}
	voiceTranscribingFn := func() bool {
		return state.VoiceTranscribing != nil && state.VoiceTranscribing.Get()
	}
	voiceActiveFn := func() bool {
		return voiceConnectingFn() || (state.Listening != nil && state.Listening.Get())
	}
	compactBusyFn := func() bool {
		if voiceActiveFn() {
			return false
		}
		if voiceTranscribingFn() {
			return true
		}
		if state.ExecTaskActive != nil && state.ExecTaskActive.Get() {
			return true
		}
		if state.Busy != nil && state.Busy.Get() {
			return true
		}
		if state.Speaking != nil && state.Speaking.Get() {
			return true
		}
		return false
	}

	rootStyle := liveBarContainer
	if state.CompactIsland != nil && state.CompactIsland.Peek() {
		rootStyle = s.Of(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Gap(6),
			s.Background(s.Transparent),
		)
	}

	ui.Column().Style(rootStyle).Children(func() {
		// 1. Primary Floating Capsule (260×44 compact island / 44×44 mini-orb, or legacy 520×54 pill).
		ui.Dynamic(func() {
			if compactModeFn() {
				mini := state.CollapsedMini != nil && state.CollapsedMini.Get()
				if mini {
					expandLbl := func() string {
						return v071Label(state.Lang.Get(), "expand_livebar")
					}
					if state.DisableManualPointerDrag {
						dragLbl := func() string {
							return v071Label(state.Lang.Get(), "drag_floating_bar")
						}
						// Wayland: outer 44×44 ring provides pure native .DragWindow() (zero click/pointer);
						// inner 30×30 orb hit target provides pure .OnClick() expand (AST-separated nodes).
						ui.Box().Style(
							s.Width(liveBarMiniSize),
							s.Height(liveBarMiniSize),
							s.Radius(999),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.Background(tokGlassSurface),
							s.BorderWidth(1),
							s.BorderColor(tokGlassOuterRim),
							s.Shadow(shadowFloating, shadowGlassRim),
							s.Cursor(s.CursorGrab),
						).Material(glacierIslandMaterial(true)).Label(dragLbl).DragWindow().Children(func() {
							ui.Box().Style(
								s.Width(30),
								s.Height(30),
								s.Radius(999),
								s.Align(s.Center),
								s.Justify(s.Center),
								s.Cursor(s.CursorPointer),
							).Label(expandLbl).OnClick(func() {
								if state.CollapsedMini != nil {
									state.CollapsedMini.Set(false)
								}
							}).Children(func() {
								RenderGlacierOrb(26, state.currentOrbState, reduceFn)
							})
						})
						return
					}
					ui.Box().Style(
						s.Width(liveBarMiniSize),
						s.Height(liveBarMiniSize),
						s.Radius(999),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Background(tokGlassSurface),
						s.BorderWidth(1),
						s.BorderColor(tokGlassOuterRim),
						s.Shadow(shadowFloating, shadowGlassRim),
						s.Cursor(s.CursorPointer),
					).Material(glacierIslandMaterial(true)).Label(expandLbl).OnPointer(func(ev ui.PointerEvent) {
						state.ensureDragSession().HandlePointer(ev, func() {
							if state.CollapsedMini != nil {
								state.CollapsedMini.Set(false)
							}
						})
					}).Children(func() {
						RenderGlacierOrb(32, state.currentOrbState, reduceFn)
					})
					return
				}

				gearFocused := ui.NewSignal(false)
				collapseLbl := func() string {
					return v071Label(state.Lang.Get(), "collapse_mini_orb")
				}
				promptLbl := func() string {
					return v071Label(state.Lang.Get(), "ask_placeholder")
				}
				promptTextFn := func() string {
					lang := state.Lang.Get()
					if voiceConnectingFn() {
						return v0711Label(lang, "voice_preparing")
					}
					if state.Listening != nil && state.Listening.Get() {
						return copyFor(lang).PTTListening
					}
					if voiceTranscribingFn() {
						return v0711Label(lang, "voice_transcribing")
					}
					if state.ExecTaskActive != nil && state.ExecTaskActive.Get() {
						if state.ExecTaskStage != nil {
							if stage := strings.TrimSpace(state.ExecTaskStage.Get()); stage != "" {
								return stage
							}
						}
					}
					phase := state.Phase.Get()
					if phase == control.SessionPhasePaused || phase == control.SessionPhaseStopped || phase == control.SessionPhaseStoppedForSafety {
						return state.StatusText.Get()
					}
					if state.ExecMode != nil && state.ExecMode.Get() {
						return state.StatusText.Get()
					}
					return promptLbl()
				}
				gearLbl := func() string {
					return v071Label(state.Lang.Get(), "quick_settings_btn")
				}

				dragLbl := func() string {
					return v071Label(state.Lang.Get(), "drag_floating_bar")
				}
				showBadge := state.showExecModeBadge()
				singleWinOn := state.SingleWin != nil && state.SingleWin.Get()
				compactW := liveBarCompactWidth
				if showBadge {
					compactW = liveBarCompactExecWidth
				}
				if singleWinOn {
					compactW += liveBarSingleWinExtraW
				}
				ui.Row().DragWindow().Style(
					s.Width(compactW),
					s.Height(liveBarCompactHeight),
					s.Padding(s.Pad(0, 6, 0, 6)),
					s.Gap(5),
					s.Align(s.Center),
					s.Radius(barRadius),
					s.Background(tokGlassSurface),
					s.BorderWidth(1),
					s.BorderColor(tokGlassOuterRim),
					s.Shadow(shadowFloating, shadowGlassRim),
				).Material(glacierIslandMaterial(true)).OnHover(func(in bool) {
					if state.Hovered != nil {
						state.Hovered.Set(in)
					}
				}).Children(func() {
					// Subtle 6-dot native window drag handle (pure .DragWindow(), zero click/pointer).
					ui.Box().Style(
						s.Width(12),
						s.Height(28),
						s.NoShrink(true),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Cursor(s.CursorGrab),
					).Label(dragLbl).DragWindow().Draw(func(p *ui.Painter, r ui.Rect) {
						if p == nil || r.Empty() {
							return
						}
						dotColor := s.RGBA(100, 116, 139, 0.45)
						if state.Theme != nil && state.Theme.Get() == ThemeDark {
							dotColor = s.RGBA(203, 213, 225, 0.42)
						}
						cx := r.X + r.W*0.5
						cy := r.Y + r.H*0.5
						for _, ox := range []float32{-3, 1} {
							for _, oy := range []float32{-6, -1, 4} {
								p.Fill(ui.Rect{X: cx + ox, Y: cy + oy, W: 2, H: 2}, dotColor, 1)
							}
						}
					})

					// Left Mascot Orb: toggles 260×44 <-> 44×44 mini-orb.
					ui.Box().Style(
						s.Width(30),
						s.Height(30),
						s.Radius(999),
						s.NoShrink(true),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Cursor(s.CursorPointer),
					).Label(collapseLbl).OnClick(func() {
						if state.CollapsedMini != nil {
							state.CollapsedMini.Set(true)
						}
					}).Children(func() {
						RenderGlacierOrb(26, state.currentOrbState, reduceFn)
					})

					if showBadge {
						renderExecModePillBadge(state.Lang, state.ExecMode, state.ApprovalTier, state.OnQuickToggleExec)
					}
					if singleWinOn {
						renderWindowLockPillBadge(state.Lang, state.LockedAppLabel, func() {
							openSheet(IslandModeSettings)
						})
					}

					// Center prompt trigger (thresholded manual drag >= 4 DIP; short tap opens IslandSheet).
					ui.Row().Style(
						s.Grow(1),
						s.MinWidth(0),
						s.Height(32),
						s.Gap(6),
						s.Align(s.Center),
						s.Cursor(s.CursorPointer),
					).Label(promptLbl).OnPointer(func(ev ui.PointerEvent) {
						state.ensureDragSession().HandlePointer(ev, func() {
							openSheet(IslandModePrompt)
						})
					}).Children(func() {
						ui.Show(func() bool {
							return state.Listening != nil && state.Listening.Get() && !voiceConnectingFn()
						}, func() {
							RenderVoiceWaveWithRMS(func() bool { return state.Listening.Get() && !voiceConnectingFn() }, micRMSFn, reduceFn)
						})
						ui.Text(promptTextFn).Style(
							s.FontSize(CaptionFontSize),
							s.FontWeight(s.Medium),
							s.TextColor(tokInkSecondary),
							s.NoWrap(true),
							s.MaxLines(1),
						)
						ui.Spacer()
					})

					// Subtle gear button (visible on hover or keyboard Tab focus; always keyboard-accessible).
					ui.Box().Style(
						s.Width(24),
						s.Height(24),
						s.Radius(999),
						s.NoShrink(true),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Opacity(func() float32 {
							if (state.Hovered != nil && state.Hovered.Get()) || gearFocused.Get() {
								return 1
							}
							return 0
						}),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(tokSurfaceHover)),
					).Label(gearLbl).OnFocus(func(focused bool) {
						gearFocused.Set(focused)
					}).OnClick(func() {
						openSheet(IslandModeSettings)
					}).Children(func() {
						ui.Icon(qsGearIconSVG).Style(s.Width(14), s.Height(14), s.TextColor(tokInkSecondary))
					})

					// Fixed right-hand 32×32 circular action slot with 3 distinct states:
					// Idle -> Blue Mic; Voice Active (connecting/listening) -> Teal tap-to-send;
					// Busy (transcribing/thinking/speaking/exec task) -> White Stop ■.
					var pressAt time.Time
					startedThisPress := false
					voiceStopPressed := false
					busyPressed := false
					actionStateFn := func() uint8 {
						switch {
						case voiceActiveFn():
							return 2
						case compactBusyFn():
							return 1
						default:
							return 0
						}
					}
					actionLblFn := func() string {
						lang := state.Lang.Get()
						if voiceActiveFn() {
							return v0711Label(lang, "voice_tap_to_send")
						}
						c := copyFor(lang)
						if compactBusyFn() {
							return c.Stop
						}
						return c.PTTIdle
					}
					var actionEl ui.Element
					actionEl = ui.Box().Style(
						s.Width(32),
						s.Height(32),
						s.Radius(999),
						s.NoShrink(true),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Shadow(shadowPrimaryBtn),
						s.Cursor(s.CursorPointer),
						s.Pressed(s.Scale(0.95)),
					).Draw(func(p *ui.Painter, r ui.Rect) {
						if p == nil || r.Empty() {
							return
						}
						radC := r.H * 0.5
						if voiceActiveFn() {
							p.Fill(r, s.Hex("#E6FAF7"), radC)
							p.Border(r, s.Hex("#14B8A6"), 1.5, radC)
							return
						}
						if compactBusyFn() {
							p.Fill(r, s.Hex("#FFFFFF"), radC)
							p.Border(r, s.RGBA(14, 26, 51, 0.14), 1, radC)
							return
						}
						p.FillGradient(r, *gradPrimaryPill, radC)
						p.Border(r, s.RGBA(255, 255, 255, 0.25), 1, radC)
					}).Label(actionLblFn).OnPointer(func(ev ui.PointerEvent) {
						switch ev.Kind {
						case ui.PointerPress:
							if ev.Button != 0 {
								return
							}
							if voiceActiveFn() {
								voiceStopPressed = true
								startedThisPress = false
								busyPressed = false
								if state.MenuOpen != nil {
									state.MenuOpen.Set(false)
								}
								if voiceConnectingFn() {
									state.AbortListening()
								} else {
									state.SetListening(false)
								}
								return
							}
							if compactBusyFn() {
								busyPressed = true
								startedThisPress = false
								voiceStopPressed = false
								if state.MenuOpen != nil {
									state.MenuOpen.Set(false)
								}
								if state.VoiceTranscribing != nil && state.VoiceTranscribing.Get() {
									state.VoiceTranscribing.Set(false)
								}
								if state.ExecTaskActive != nil && state.ExecTaskActive.Get() && state.OnCancelExecTask != nil {
									state.OnCancelExecTask()
									return
								}
								if state.OnInterrupt != nil {
									state.OnInterrupt()
									return
								}
								if state.OnStop != nil {
									state.OnStop()
								}
								return
							}
							voiceStopPressed = false
							busyPressed = false
							pressAt = time.Now()
							startedThisPress = true
							state.SetListening(true)
						case ui.PointerRelease:
							if ev.Button != 0 {
								return
							}
							if voiceStopPressed || busyPressed {
								voiceStopPressed = false
								busyPressed = false
								return
							}
							if startedThisPress {
								startedThisPress = false
								b := actionEl.Bounds()
								if b.W > 0 && b.H > 0 && (ev.X < -8 || ev.Y < -8 || ev.X > b.W+8 || ev.Y > b.H+8) {
									state.AbortListening()
								} else if time.Since(pressAt) < 300*time.Millisecond || voiceConnectingFn() {
									// Tap-to-toggle latch: keep listening until next tap, VAD silence, or 45s timeout.
									if state.OnLatchPTT != nil {
										state.OnLatchPTT()
									}
								} else {
									// Hold-to-talk release: commit and send immediately.
									state.SetListening(false)
								}
							}
						case ui.PointerCancel:
							startedThisPress = false
							voiceStopPressed = false
							busyPressed = false
							state.AbortListening()
						}
					}).Children(func() {
						ui.Dynamic(func() {
							if voiceActiveFn() {
								if voiceConnectingFn() {
									ui.Icon(iconStop).Style(s.Width(10), s.Height(10), s.TextColor(s.Hex("#0F766E")))
									return
								}
								ui.Icon(iconIslandArrowUp).Style(s.Width(14), s.Height(14), s.TextColor(s.Hex("#0F766E")))
								return
							}
							if compactBusyFn() {
								ui.Icon(iconStop).Style(s.Width(11), s.Height(11), s.TextColor(s.Hex("#0E1A33")))
								return
							}
							ui.Icon(iconMic).Style(s.Width(14), s.Height(14), s.TextColor(s.Hex("#FFFFFF")))
						})
					})
					ui.Watch(actionStateFn, func(_, _ uint8) {
						actionEl.Repaint()
					})
				})
				return
			}

			// Legacy 520×54 single-row Liquid Glass Capsule (keeps full 999 pill radius so floating shadow stays clear of corner pixel (1,1)).
			ui.Row().Style(liveBarPillShell).Material(glacierIslandMaterial(true)).Children(func() {
				// Draggable brand handle: Living Glacier Orb + optional voice wave + concise status.
				ui.Row().DragWindow().Style(s.Of(s.Grow(1), s.Gap(10), s.Align(s.Center))).Children(func() {
					RenderGlacierOrb(32, state.currentOrbState, reduceFn)
					ui.Show(func() bool {
						return state.Listening != nil && state.Listening.Get() && !voiceConnectingFn()
					}, func() {
						RenderVoiceWaveWithRMS(func() bool { return state.Listening.Get() && !voiceConnectingFn() }, micRMSFn, reduceFn)
					})
					ui.Text(state.StatusText).Style(liveBarStatusLabel)
					if state.SingleWin != nil && state.SingleWin.Get() {
						renderWindowLockPillBadge(state.Lang, state.LockedAppLabel, func() {
							openSheet(IslandModeSettings)
						})
					}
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
								s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true),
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
					var legacyPressAt time.Time
					legacyStarted := false
					legacyStopPressed := false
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
						if voiceActiveFn() {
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
								if voiceActiveFn() {
									legacyStopPressed = true
									legacyStarted = false
									if voiceConnectingFn() {
										state.AbortListening()
									} else {
										state.SetListening(false)
									}
								} else {
									legacyStopPressed = false
									legacyPressAt = time.Now()
									legacyStarted = true
									state.SetListening(true)
								}
							}
						case ui.PointerRelease:
							if ev.Button != 0 {
								return
							}
							if legacyStopPressed {
								legacyStopPressed = false
								return
							}
							if legacyStarted {
								legacyStarted = false
								b := pttEl.Bounds()
								if b.W > 0 && b.H > 0 && (ev.X < -8 || ev.Y < -8 || ev.X > b.W+8 || ev.Y > b.H+8) {
									state.AbortListening()
								} else if time.Since(legacyPressAt) < 300*time.Millisecond || voiceConnectingFn() {
									if state.OnLatchPTT != nil {
										state.OnLatchPTT()
									}
								} else {
									state.SetListening(false)
								}
							}
						case ui.PointerCancel:
							legacyStarted = false
							legacyStopPressed = false
							state.AbortListening()
						}
					}).Children(func() {
						ui.Icon(iconMic).Style(s.Width(14), s.Height(14), s.TextColor(pttFgFn))
						ui.Text(pttLabelFn).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(pttFgFn), s.NoWrap(true))
					})
					ui.Watch(voiceActiveFn, func(_, _ bool) {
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
						if state.ExecTaskActive != nil && state.ExecTaskActive.Get() && state.OnCancelExecTask != nil {
							state.OnCancelExecTask()
						}
						if state.OnStop != nil {
							state.OnStop()
						}
					}).Children(func() {
						ui.Icon(iconStop).Style(s.Width(11), s.Height(11), s.TextColor(tokStatusDangerFg))
						ui.Text(c.Stop).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(tokStatusDangerFg), s.NoWrap(true))
					})
				})

				// Circular Quick Ask icon button.
				ui.Box().Style(styleIconCircleBtn).Label(func() string {
					return copyFor(state.Lang.Get()).OpenInput
				}).OnClick(func() {
					openSheet(IslandModePrompt)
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
					s.FontSize(CaptionFontSize),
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
					ui.Text(nextLbl).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
				})
				ui.Row().Style(styleDangerPillBtn, s.Padding(s.Pad(5, 10)), s.NoShrink(true)).Label(stopAriaLbl).OnClick(func() {
					if state.OnSkillStop != nil {
						state.OnSkillStop()
						return
					}
					state.SetActiveSkill(nil)
				}).Children(func() {
					ui.Text(stopLbl).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(tokStatusDangerFg), s.NoWrap(true))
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
					ui.Text(c.TranscriptPrefix).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(tokAccentInk))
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
				ui.Text(provLine).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(tokAccentInk))
				ui.Text(dataLine).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary))
				ui.Text(storeLabel(lang, "ai_consent_body")).Style(s.FontSize(CaptionFontSize), s.TextColor(tokInkSecondary))
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Row().Style(styleTextLinkBtn).Label(storeLabel(lang, "about_privacy_btn")).OnClick(func() {
						openURL(PrivacyPolicyURL)
					}).Children(func() {
						ui.Icon(iconExternalLink).Style(s.Width(12), s.Height(12), s.TextColor(tokAccentInk))
						ui.Text(storeLabel(lang, "about_privacy_btn")).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Medium), s.TextColor(tokAccentInk))
					})
					ui.Spacer()
					ui.Row().Style(styleGhostPillBtn).Label(storeLabel(lang, "ai_consent_cancel")).OnClick(func() {
						state.SetAIConsentPending(nil)
						if state.OnCancelAIConsent != nil {
							state.OnCancelAIConsent()
						}
					}).Children(func() {
						ui.Text(storeLabel(lang, "ai_consent_cancel")).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary))
					})
					ui.Row().Style(stylePrimaryPillBtn).Label(storeLabel(lang, "ai_consent_agree")).OnClick(func() {
						tokens := RequiredConsentTokensForProviders(pending)
						state.SetAIConsentPending(nil)
						if state.OnAgreeAIConsent != nil {
							state.OnAgreeAIConsent(tokens)
						}
					}).Children(func() {
						ui.Text(storeLabel(lang, "ai_consent_agree")).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")))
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
							ui.Text(c.ExecConsentCancel).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary))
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
								ui.Text(c.ExecConsentConfirm).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")))
							})
						}
					})
				})
				return
			}
			if state.hasExecPermNeeded() {
				return
			}
			if hint := strings.TrimSpace(state.ExecStatusHint.Get()); hint != "" {
				ui.Row().Style(liveBarSubtitlePill).Material(glacierGlassMaterial(false)).Children(func() {
					ui.Text(hint).Style(s.FontSize(CaptionFontSize), s.TextColor(tokStatusWarnFg), s.Grow(1), s.MaxLines(2))
					ui.Box().Style(s.Width(22), s.Height(22), s.Radius(11), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Label(c.Cancel).OnClick(func() {
						state.ExecStatusHint.Set("")
					}).Children(func() {
						ui.Icon(iconX).Style(s.Width(12), s.Height(12), s.TextColor(tokInkMuted))
					})
				})
			}
		})

		// 3b. Actionable macOS Execution Permission Banner (hidden on MAS store builds).
		ui.Dynamic(func() {
			if !state.hasExecPermNeeded() {
				return
			}
			target := normalizeExecPermTarget(state.ExecPermNeeded.Get())
			lang := state.Lang.Get()
			v := v076For(lang)
			rad := ActiveRadiusSpec()
			ui.Column().Style(liveBarFloatingCard).Material(glacierGlassMaterial(false)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Icon(iconShield).Style(s.Width(15), s.Height(15), s.TextColor(tokStatusWarnFg), s.NoShrink(true))
					ui.Text(v.PermNeededBannerTitle).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(tokStatusWarnFg), s.Grow(1), s.MinWidth(0))
					ui.Box().Style(s.Width(22), s.Height(22), s.Radius(11), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(tokSurfaceHover))).Label(v.PermNeededBannerTitle + " · " + copyFor(lang).Cancel).OnClick(func() {
						if state.OnDismissExecPerm != nil {
							state.OnDismissExecPerm()
							return
						}
						state.ExecPermNeeded.Set("")
					}).Children(func() {
						ui.Icon(iconX).Style(s.Width(12), s.Height(12), s.TextColor(tokInkMuted))
					})
				})
				ui.Text(execPermNeededDesc(lang, target)).Style(s.FontSize(CaptionFontSize), s.TextColor(tokInkSecondary), s.MaxLines(2))
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
					renderExecPermButtons(lang, target, rad, false, state.OnOpenExecPermSettings, state.OnRetryEnableExec)
				})
			})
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
					ui.Text(summary).Style(s.FontSize(CaptionFontSize), s.TextColor(tokInkSecondary), s.MaxLines(2))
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
								ui.Text(lbl).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")))
							})
						} else {
							ui.Row().Style(styleGhostPillBtn).Label(lbl).OnClick(func() {
								if state.OnIssueAction != nil {
									state.OnIssueAction(a.Kind)
								}
							}).Children(func() {
								ui.Text(lbl).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary))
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
								if state.OnRequestEnableExec != nil {
									state.OnRequestEnableExec()
									return
								}
								state.ConsentPending.Set(true)
							})
						}
					}
					renderGlacierDivider()
					curLang := state.Lang.Get()
					nextLang := nextLiveBarLanguage(curLang)
					langSwitchLabel := fmt.Sprintf("%s → %s", liveBarLangNativeLabel(curLang), liveBarLangNativeLabel(nextLang))
					ui.Row().Style(liveBarMenuRow).Label(c.MenuSwitchLang).OnClick(func() {
						closeMenu()
						state.Lang.Set(nextLang)
						state.StatusText.Set(state.effectiveStatusText(nextLang, state.Phase.Get()))
						if state.OnLangChange != nil {
							state.OnLangChange(nextLang)
						}
					}).Children(func() {
						ui.Icon(iconSparkles).Style(s.Width(15), s.Height(15), s.TextColor(tokInkSecondary))
						ui.Text(langSwitchLabel).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary))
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

func nextLiveBarLanguage(cur Language) Language {
	langs := AllConcreteLanguages()
	if len(langs) == 0 {
		return LangEN
	}
	norm := NormalizeLanguage(string(cur))
	for i, l := range langs {
		if l == norm {
			return langs[(i+1)%len(langs)]
		}
	}
	return langs[0]
}

func liveBarLangNativeLabel(lang Language) string {
	switch NormalizeLanguage(string(lang)) {
	case LangZH:
		return "简体中文"
	case LangZHTW:
		return "繁體中文"
	case LangEN:
		return "English"
	case LangJA:
		return "日本語"
	case LangKO:
		return "한국어"
	case LangDE:
		return "Deutsch"
	case LangES:
		return "Español"
	case LangFR:
		return "Français"
	default:
		return "English"
	}
}
