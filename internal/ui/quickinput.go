package ui

import (
	"math"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/buildflags"
)

const (
	islandSheetCompactWidth   = 368
	islandSheetExecBadgeWidth = 436
	islandSheetExpandedWidth  = 368
	islandSheetBarHeight      = 44
	islandSheetPadV           = 12
	islandSheetPermStripH     = 136
	islandSheetReplyMinH      = 128
	islandSheetReplyMaxH      = 340
	islandSheetOuterGap       = 6
	islandSheetReplyChromeH   = islandSheetBarHeight + islandSheetPadV + islandSheetOuterGap
	islandSheetReplyMaxDrawH  = islandSheetReplyMaxH - islandSheetReplyChromeH
)

// IslandSheetMode selects the active drawer panel beneath the pixel-flush IslandSheet prompt bar.
type IslandSheetMode int

const (
	IslandModePrompt IslandSheetMode = iota
	IslandModeReply
	IslandModeSettings
)

type replyParagraphItem struct {
	Index int
	Text  string
}

type islandSizePair struct {
	w, h int
}

var iconIslandArrowUp = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><line x1="12" y1="19" x2="12" y2="5"/><polyline points="6 11 12 5 18 11"/></svg>`))

// QuickInputState holds reactive state for the Spotlight-style floating QuickInput / IslandSheet bar.
type QuickInputState struct {
	Lang                   *ui.Signal[Language]
	Theme                  *ui.Signal[ThemeMode]
	Draft                  *ui.Signal[string]
	ErrorText              *ui.Signal[string]
	Mode                   *ui.Signal[IslandSheetMode]
	Busy                   *ui.Signal[bool]
	Listening              *ui.Signal[bool]
	VoiceConnecting        *ui.Signal[bool]
	VoiceTranscribing      *ui.Signal[bool]
	MicRMS                 *ui.Signal[float32]
	StatusHint             *ui.Signal[string]
	ActionHintLabel        *ui.Signal[string]
	OnActionHint           func()
	PlaceholderOverride    *ui.Signal[string]
	ReplyParagraphs        *ui.Signal[[]string]
	LastSubmittedText      *ui.Signal[string]
	ExecMode               *ui.Signal[bool]
	ApprovalTier           *ui.Signal[string]
	LauncherConnected      *ui.Signal[bool]
	ExecPermNeeded         *ui.Signal[string]
	QuickSettings          *QuickSettingsState
	EscCtrl                *TwoStageEscController
	OnSubmit               func(text string)
	OnDraftNonEmpty        func()
	OnStop                 func()
	OnToggleMic            func()
	OnCancelMic            func()
	OnQuickToggleExec      func()
	OnOpenExecPermSettings func(target string)
	OnRetryEnableExec      func()
	OnDismissExecPerm      func()
	OnLocalCommand         func(LocalCommandAction) bool
	OnDesiredSize          func(w, h int)
	OnClose                func()
	OnHideBar              func() // Optional: triggered only on EscActionHideBar so host keeps LiveBar hidden too.
	OnContext              func(ctx *ui.Context)
	focusInputFn           func()
	lastNonSettings        IslandSheetMode
}

// FocusInput explicitly restores keyboard element focus to the QuickInput text field on its UI thread.
func (st *QuickInputState) FocusInput() {
	if st != nil && st.focusInputFn != nil {
		st.focusInputFn()
	}
}

// NewQuickInputState initializes QuickInputState with its own language signal.
func NewQuickInputState(lang Language) *QuickInputState {
	return NewQuickInputStateWithLang(ui.NewSignal(lang))
}

// NewQuickInputStateWithLang creates QuickInputState sharing the application language Signal.
func NewQuickInputStateWithLang(langSig *ui.Signal[Language]) *QuickInputState {
	if langSig == nil {
		langSig = ui.NewSignal(LangZH)
	}
	return &QuickInputState{
		Lang:                langSig,
		Theme:               ui.NewSignal(ThemeLight),
		Draft:               ui.NewSignal(""),
		ErrorText:           ui.NewSignal(""),
		Mode:                ui.NewSignal(IslandModePrompt),
		Busy:                ui.NewSignal(false),
		Listening:           ui.NewSignal(false),
		VoiceConnecting:     ui.NewSignal(false),
		VoiceTranscribing:   ui.NewSignal(false),
		MicRMS:              ui.NewSignal(float32(0)),
		StatusHint:          ui.NewSignal(""),
		ActionHintLabel:     ui.NewSignal(""),
		PlaceholderOverride: ui.NewSignal(""),
		ReplyParagraphs:     ui.NewSignalFunc[[]string](nil, slices.Equal),
		LastSubmittedText:   ui.NewSignal(""),
		ExecMode:            ui.NewSignal(false),
		ApprovalTier:        ui.NewSignal("relaxed_safe"),
		LauncherConnected:   ui.NewSignal(false),
		ExecPermNeeded:      ui.NewSignal(""),
		QuickSettings:       NewQuickSettingsStateWithLang(langSig),
		EscCtrl:             NewTwoStageEscController(nil),
		lastNonSettings:     IslandModePrompt,
	}
}

func splitReplyParagraphs(fullText string) []string {
	norm := strings.ReplaceAll(fullText, "\r\n", "\n")
	norm = strings.TrimSpace(norm)
	if norm == "" {
		return nil
	}
	rawParts := strings.Split(norm, "\n\n")
	out := make([]string, 0, len(rawParts))
	for _, part := range rawParts {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// UpdateStreamingReply updates ReplyParagraphs from a streaming full reply string, preserving
// unchanged leading paragraph strings verbatim so keyed ui.For rendering keeps earlier paragraphs
// stable during scroll and text selection. It never yanks the user out of IslandModeSettings.
func (st *QuickInputState) UpdateStreamingReply(fullText string) {
	if st == nil || st.ReplyParagraphs == nil {
		return
	}
	next := splitReplyParagraphs(fullText)
	existing := st.ReplyParagraphs.Peek()
	if !slices.Equal(existing, next) {
		var merged []string
		if len(next) > 0 {
			merged = make([]string, len(next))
			for i, p := range next {
				if i < len(existing) && existing[i] == p {
					merged[i] = existing[i]
				} else {
					merged[i] = p
				}
			}
		}
		st.ReplyParagraphs.Set(merged)
	}
	if len(next) > 0 && st.Mode != nil && st.Mode.Peek() == IslandModePrompt {
		st.lastNonSettings = IslandModeReply
		st.Mode.Set(IslandModeReply)
	} else if len(next) == 0 && st.Mode != nil && st.Mode.Peek() == IslandModeReply {
		st.lastNonSettings = IslandModePrompt
		st.Mode.Set(IslandModePrompt)
	}
}

func isWideCJKOrFullwidth(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hangul, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		(r >= 0x3000 && r <= 0x303F) ||
		(r >= 0xFF00 && r <= 0xFFEF)
}

func estimateIslandReplyDrawerHeight(paras []string) int {
	const (
		drawerPadH   = 22 // 10px top + 10px bottom + 2px border
		safetyPadH   = 8  // Avoid spurious scrollbar from minor glyph width variance
		lineHeightPx = 20
		paraGapPx    = 8
		latinUnits   = 44.0 // ~44 Latin chars or ~22 CJK runes per line at 14px
	)
	minDrawerH := islandSheetReplyMinH - islandSheetReplyChromeH
	maxDrawerH := islandSheetReplyMaxDrawH
	if len(paras) == 0 {
		return minDrawerH
	}
	totalLines := 0
	for _, p := range paras {
		for _, seg := range strings.Split(p, "\n") {
			seg = strings.TrimSpace(seg)
			if seg == "" {
				totalLines++
				continue
			}
			units := 0.0
			for _, r := range seg {
				if isWideCJKOrFullwidth(r) {
					units += 2.0
				} else {
					units += 1.0
				}
			}
			lines := int(math.Ceil(units / latinUnits))
			if lines < 1 {
				lines = 1
			}
			totalLines += lines
		}
	}
	gapH := (len(paras) - 1) * paraGapPx
	drawerH := drawerPadH + safetyPadH + totalLines*lineHeightPx + gapH
	if drawerH < minDrawerH {
		return minDrawerH
	}
	if drawerH > maxDrawerH {
		return maxDrawerH
	}
	return drawerH
}

// DesiredSize computes the tight non-clipping IslandSheet size anchored top-center flush with LiveBar.
// Reads signals reactively so ui.Watch tracks mode, reply, hint, error, and settings page changes.
func (st *QuickInputState) DesiredSize() (int, int) {
	return st.desiredSize(true)
}

// DesiredSizePeek computes the same tight IslandSheet size using Peek() so non-reactive
// window-sizing callers never emit untracked-signal diagnostics.
func (st *QuickInputState) DesiredSizePeek() (int, int) {
	return st.desiredSize(false)
}

func (st *QuickInputState) showExecModeBadge(reactive bool) bool {
	if buildflags.DisableControlledExecution || st == nil || st.LauncherConnected == nil {
		return false
	}
	if reactive {
		return st.LauncherConnected.Get()
	}
	return st.LauncherConnected.Peek()
}

func (st *QuickInputState) hasExecPermNeeded(reactive bool) bool {
	if buildflags.DisableControlledExecution || st == nil || st.ExecPermNeeded == nil {
		return false
	}
	if reactive {
		return strings.TrimSpace(st.ExecPermNeeded.Get()) != ""
	}
	return strings.TrimSpace(st.ExecPermNeeded.Peek()) != ""
}

func (st *QuickInputState) desiredSize(reactive bool) (int, int) {
	if st == nil {
		return islandSheetCompactWidth, islandSheetBarHeight + islandSheetPadV
	}
	mode := IslandModePrompt
	if st.Mode != nil {
		if reactive {
			mode = st.Mode.Get()
		} else {
			mode = st.Mode.Peek()
		}
	}
	var paras []string
	if st.ReplyParagraphs != nil {
		if reactive {
			paras = st.ReplyParagraphs.Get()
		} else {
			paras = st.ReplyParagraphs.Peek()
		}
	}
	hasReply := len(paras) > 0
	hasHint := false
	if st.StatusHint != nil {
		if reactive {
			hasHint = strings.TrimSpace(st.StatusHint.Get()) != ""
		} else {
			hasHint = strings.TrimSpace(st.StatusHint.Peek()) != ""
		}
	}
	hasActionHint := false
	if st.ActionHintLabel != nil {
		if reactive {
			hasActionHint = strings.TrimSpace(st.ActionHintLabel.Get()) != ""
		} else {
			hasActionHint = strings.TrimSpace(st.ActionHintLabel.Peek()) != ""
		}
	}
	hasErr := false
	if st.ErrorText != nil {
		if reactive {
			hasErr = strings.TrimSpace(st.ErrorText.Get()) != ""
		} else {
			hasErr = strings.TrimSpace(st.ErrorText.Peek()) != ""
		}
	}
	showBadge := st.showExecModeBadge(reactive)
	hasPermNeeded := st.hasExecPermNeeded(reactive)
	showTopPermStrip := hasPermNeeded && mode != IslandModeSettings

	w := islandSheetCompactWidth
	if showBadge {
		w = islandSheetExecBadgeWidth
	}
	h := islandSheetBarHeight + islandSheetPadV

	switch mode {
	case IslandModeSettings:
		if w < islandSheetExpandedWidth {
			w = islandSheetExpandedWidth
		}
		qsPage := QSRoot
		showExecPermRows := runtime.GOOS == "darwin"
		qsHasPermNeeded := false
		qsConfirmingFullAuto := false
		if st.QuickSettings != nil {
			showExecPermRows = st.QuickSettings.ShowExecPermRows
			if st.QuickSettings.Page != nil {
				if reactive {
					qsPage = st.QuickSettings.Page.Get()
				} else {
					qsPage = st.QuickSettings.Page.Peek()
				}
			}
			if !buildflags.DisableControlledExecution && st.QuickSettings.ExecPermNeeded != nil {
				var raw string
				if reactive {
					raw = st.QuickSettings.ExecPermNeeded.Get()
				} else {
					raw = st.QuickSettings.ExecPermNeeded.Peek()
				}
				qsHasPermNeeded = strings.TrimSpace(raw) != ""
			}
			if !buildflags.DisableControlledExecution && st.QuickSettings.ConfirmingFullAuto != nil {
				if reactive {
					qsConfirmingFullAuto = st.QuickSettings.ConfirmingFullAuto.Get()
				} else {
					qsConfirmingFullAuto = st.QuickSettings.ConfirmingFullAuto.Peek()
				}
			}
		}
		h += islandSheetOuterGap + QuickSettingsDesiredHeightWithConfirm(qsPage, buildflags.DisableControlledExecution, showExecPermRows, qsHasPermNeeded, qsConfirmingFullAuto)
	case IslandModeReply:
		if w < islandSheetExpandedWidth {
			w = islandSheetExpandedWidth
		}
		h += islandSheetOuterGap + estimateIslandReplyDrawerHeight(paras)
	default:
		if hasReply && w < islandSheetExpandedWidth {
			w = islandSheetExpandedWidth
		}
	}
	if showTopPermStrip {
		h += islandSheetPermStripH
	}
	if hasHint || hasActionHint {
		h += 38
		if hasHint && hasActionHint {
			h += 30
		}
	}
	if hasErr {
		h += 34
	}
	return w, h
}

// QuickInputWindowOptions configures the frameless Spotlight-style Liquid Glass QuickInput / IslandSheet bar.
// Note: Panel is false and DisableFocus is false so macOS/Windows delivers physical keyboard typing,
// CJK IME composition, Cmd/Ctrl+V, and Return directly into QuickInput when summoned over another app;
// OnSubmit yields focus immediately back to the target window (via non-focusable LiveBar) before acting.
// Callers MUST apply applyNormalWindowProtection(win, hideFromShare, false) immediately after creation.
func QuickInputWindowOptions(state *QuickInputState) mygo.WindowOptions {
	lang := LangZH
	if state != nil && state.Lang != nil {
		lang = state.Lang.Get()
	}
	title := copyFor(lang).InputTitle
	w, h := 540, 108
	if state != nil && (state.OnToggleMic != nil || (state.Mode != nil && state.Mode.Peek() != IslandModePrompt)) {
		w, h = state.DesiredSizePeek()
	}
	return mygo.WindowOptions{
		Title:          title,
		Width:          w,
		Height:         h,
		UseContentSize: true,
		Frameless:      true,
		Transparent:    true,
		DisableShadow:  true,
		AlwaysOnTop:    true,
		Panel:          false,
		SkipTaskbar:    true,
		Hidden:         true,
		DisableResize:  true,
		Vibrancy:       mygo.VibrancyNone,
		CornerRadius:   0,
		Content:        ui.View(func() { RenderQuickInput(state) }),
	}
}

// IslandSheetWindowOptions configures the compact, pixel-flush focusable IslandSheet window.
func IslandSheetWindowOptions(state *QuickInputState) mygo.WindowOptions {
	opts := QuickInputWindowOptions(state)
	if state != nil {
		w, h := state.DesiredSizePeek()
		opts.Width = w
		opts.Height = h
	}
	return opts
}

var (
	quickInputOuter = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(s.Pad(6, 8)),
		s.Gap(6),
		s.Background(s.Transparent),
	)
	quickInputGlassBar = s.Of(
		s.Width(s.Fill),
		s.Height(islandSheetBarHeight),
		s.Padding(s.Pad(0, 6, 0, 12)),
		s.Gap(8),
		s.Align(s.Center),
		s.Background(tokGlassSurface),
		s.BorderWidth(1),
		s.BorderColor(tokGlassOuterRim),
		s.Shadow(shadowFloating, shadowGlassRim),
	)
	quickInputFieldStyle = s.Of(
		s.Grow(1),
		s.MinWidth(0),
		s.Padding(s.Pad(4, 4)),
		s.Background(s.Transparent),
		s.BorderWidth(0),
		s.FontSize(14),
		s.TextColor(tokInkPrimary),
		s.PlaceholderColor(tokInkMuted),
	)
	quickInputDrawerShell = s.Of(
		s.Width(s.Fill),
		s.Background(tokGlassSurface),
		s.BorderWidth(1),
		s.BorderColor(tokGlassOuterRim),
		s.Shadow(shadowFloating, shadowGlassRim),
	)
	quickInputErrPill = s.Of(
		s.Padding(s.Pad(5, 12)),
		s.Radius(10),
		s.Background(tokStatusDangerBg),
		s.BorderWidth(1),
		s.BorderColor(s.LightDark(s.Hex("#FECACA"), s.RGBA(248, 113, 113, 0.35))),
		s.FontSize(CaptionFontSize),
		s.FontWeight(s.Medium),
		s.TextColor(tokStatusDangerFg),
	)
)

// RenderQuickInput builds the luminous pixel-flush Liquid Glass IslandSheet (prompt bar,
// streaming reply drawer with stable keyed paragraphs, and inline 8-row Quick Settings drawer).
func RenderQuickInput(state *QuickInputState) {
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

	ui.Watch(func() islandSizePair {
		w, h := state.DesiredSize()
		return islandSizePair{w: w, h: h}
	}, func(next, _ islandSizePair) {
		if state.OnDesiredSize != nil {
			state.OnDesiredSize(next.w, next.h)
		}
	})

	// Typing in the unified bar immediately yields active voice listening and pending timers with zero extra clicks.
	ui.Watch(func() string {
		if state.Draft == nil {
			return ""
		}
		return state.Draft.Get()
	}, func(next, prev string) {
		if strings.TrimSpace(next) != "" && next != prev {
			if state.OnDraftNonEmpty != nil {
				state.OnDraftNonEmpty()
			}
			listeningNow := state.Listening != nil && state.Listening.Peek()
			connectingNow := state.VoiceConnecting != nil && state.VoiceConnecting.Peek()
			if listeningNow || connectingNow {
				if state.Listening != nil {
					state.Listening.Set(false)
				}
				if state.VoiceConnecting != nil {
					state.VoiceConnecting.Set(false)
				}
				if state.OnCancelMic != nil {
					state.OnCancelMic()
				}
			}
		}
	})

	rad := ActiveRadiusSpec()
	barRadius := PlatformBarRadius()

	submit := func() {
		raw := strings.TrimSpace(state.Draft.Get())
		if raw == "" {
			return
		}
		if state.ErrorText != nil {
			state.ErrorText.Set("")
		}
		// 0ms deterministic M1-safe local command check before touching any cloud AI path.
		if cmd, ok := MatchLocalCommand(raw); ok && state.OnLocalCommand != nil {
			if state.OnLocalCommand(cmd) {
				state.Draft.Set("")
				if state.LastSubmittedText != nil {
					state.LastSubmittedText.Set("")
				}
				if state.StatusHint != nil && cmd != LocalCmdShowNumbers {
					state.StatusHint.Set(LocalCommandConfirmation(cmd, state.Lang.Get()))
				}
				return
			}
			// Always consume matched local commands locally so rejected commands (e.g. "切换屏幕")
			// are NEVER forwarded as raw prompts to the cloud AI.
			hasErr := state.ErrorText != nil && strings.TrimSpace(state.ErrorText.Peek()) != ""
			hasHint := state.StatusHint != nil && strings.TrimSpace(state.StatusHint.Peek()) != ""
			if hasErr && state.StatusHint != nil {
				state.StatusHint.Set("")
			} else if !hasErr && !hasHint && state.StatusHint != nil {
				lang := LangZH
				if state.Lang != nil {
					lang = state.Lang.Get()
				}
				state.StatusHint.Set(v078For(lang).LocalCommandUnavailableHint)
			}
			if state.LastSubmittedText != nil {
				state.LastSubmittedText.Set("")
			}
			state.Draft.Set("")
			return
		}
		if state.StatusHint != nil {
			state.StatusHint.Set("")
		}
		if state.ActionHintLabel != nil {
			state.ActionHintLabel.Set("")
		}
		if state.PlaceholderOverride != nil {
			state.PlaceholderOverride.Set("")
		}
		if state.LastSubmittedText != nil {
			state.LastSubmittedText.Set(raw)
		}
		state.Draft.Set("")
		if state.OnSubmit != nil {
			state.OnSubmit(raw)
		}
	}
	closeWin := func() {
		if state.StatusHint != nil {
			state.StatusHint.Set("")
		}
		if state.ActionHintLabel != nil {
			state.ActionHintLabel.Set("")
		}
		if state.ErrorText != nil {
			state.ErrorText.Set("")
		}
		if state.OnClose != nil {
			state.OnClose()
		}
	}
	handleEscape := func() {
		busy := state.Busy != nil && state.Busy.Get()
		listening := (state.Listening != nil && state.Listening.Peek()) || (state.VoiceConnecting != nil && state.VoiceConnecting.Peek())
		if listening && !busy {
			if state.Listening != nil {
				state.Listening.Set(false)
			}
			if state.VoiceConnecting != nil {
				state.VoiceConnecting.Set(false)
			}
			if state.OnCancelMic != nil {
				state.OnCancelMic()
			}
			if state.MicRMS != nil {
				state.MicRMS.Set(0)
			}
			return
		}
		drawerOpen := state.Mode != nil && state.Mode.Get() != IslandModePrompt
		if state.EscCtrl == nil {
			closeWin()
			return
		}
		switch state.EscCtrl.HandleEsc(busy, drawerOpen) {
		case EscActionEmergencyStop:
			if state.LastSubmittedText != nil {
				state.LastSubmittedText.Set("")
			}
			if state.OnStop != nil {
				state.OnStop()
			}
			if state.StatusHint != nil {
				state.StatusHint.Set(v070For(state.Lang.Get()).IslandEscStoppedHint)
			}
		case EscActionCloseDrawer:
			if state.QuickSettings != nil && state.QuickSettings.ConfirmingFullAuto != nil && state.QuickSettings.ConfirmingFullAuto.Peek() {
				state.QuickSettings.ConfirmingFullAuto.Set(false)
				state.QuickSettings.fullAutoGesture.reset()
				return
			}
			if state.Mode != nil {
				state.Mode.Set(IslandModePrompt)
			}
		case EscActionHideBar:
			if state.StatusHint != nil {
				state.StatusHint.Set("")
			}
			if state.OnHideBar != nil {
				if state.ErrorText != nil {
					state.ErrorText.Set("")
				}
				state.OnHideBar()
				return
			}
			closeWin()
		}
	}
	toggleSettings := func() {
		if state.Mode == nil {
			return
		}
		cur := state.Mode.Get()
		if cur == IslandModeSettings {
			next := state.lastNonSettings
			if next == IslandModeSettings {
				next = IslandModePrompt
			}
			if next == IslandModePrompt && state.ReplyParagraphs != nil && len(state.ReplyParagraphs.Peek()) > 0 {
				next = IslandModeReply
			}
			state.Mode.Set(next)
			return
		}
		state.lastNonSettings = cur
		if state.QuickSettings != nil && state.QuickSettings.Page != nil {
			state.QuickSettings.Page.Set(QSRoot)
		}
		state.Mode.Set(IslandModeSettings)
	}

	isBusyFn := func() bool {
		return state.Busy != nil && state.Busy.Get()
	}
	isVoiceConnectingFn := func() bool {
		return state.VoiceConnecting != nil && state.VoiceConnecting.Get()
	}
	isVoiceTranscribingFn := func() bool {
		return state.VoiceTranscribing != nil && state.VoiceTranscribing.Get()
	}
	isListeningFn := func() bool {
		return (state.Listening != nil && state.Listening.Get()) || isVoiceConnectingFn()
	}
	hasDraftFn := func() bool {
		return strings.TrimSpace(state.Draft.Get()) != ""
	}
	actionSlotLabelFn := func() string {
		c := copyFor(state.Lang.Get())
		switch {
		case isBusyFn():
			return c.Stop
		case hasDraftFn():
			return c.Submit
		case isListeningFn():
			return c.Stop
		case state.OnToggleMic != nil:
			return c.PTTIdle
		default:
			return c.Submit
		}
	}
	actionSlotClick := func() {
		switch {
		case isBusyFn():
			if state.LastSubmittedText != nil {
				state.LastSubmittedText.Set("")
			}
			if state.OnStop != nil {
				state.OnStop()
			}
		case hasDraftFn():
			submit()
		case isVoiceConnectingFn() && state.OnCancelMic != nil:
			state.OnCancelMic()
			if state.VoiceConnecting != nil {
				state.VoiceConnecting.Set(false)
			}
		case isListeningFn() && state.OnToggleMic != nil:
			state.OnToggleMic()
		case state.OnToggleMic != nil:
			state.OnToggleMic()
		default:
			submit()
		}
	}
	placeholderFn := func() string {
		if state.PlaceholderOverride != nil {
			if override := strings.TrimSpace(state.PlaceholderOverride.Get()); override != "" {
				return override
			}
		}
		lang := state.Lang.Get()
		if isVoiceConnectingFn() {
			return v0711Label(lang, "voice_preparing")
		}
		if isVoiceTranscribingFn() {
			return v0711Label(lang, "voice_transcribing")
		}
		if state.ReplyParagraphs != nil && len(state.ReplyParagraphs.Get()) > 0 {
			return v070For(lang).IslandFollowUpPH
		}
		if state.ExecMode != nil && state.ExecMode.Get() {
			return v078For(lang).QuickInputExecPlaceholder
		}
		return copyFor(lang).InputHint
	}
	gearLabelFn := func() string {
		return v070For(state.Lang.Get()).IslandGearLabel
	}
	replyItemsFn := func() []replyParagraphItem {
		if state.ReplyParagraphs == nil {
			return nil
		}
		paras := state.ReplyParagraphs.Get()
		if len(paras) == 0 {
			return nil
		}
		out := make([]replyParagraphItem, len(paras))
		for i, p := range paras {
			out[i] = replyParagraphItem{Index: i, Text: p}
		}
		return out
	}

	// Register window-wide Escape and prompt-mode Enter handling so two-stage Esc and Return submission
	// work reliably on non-activating Panel windows even after clicking icons or reopening the sheet.
	promptEnterSubmit := func() {
		if state.Mode == nil || state.Mode.Peek() == IslandModePrompt {
			submit()
		}
	}
	ui.Shortcut(0, ui.KeyEscape, handleEscape)
	ui.Shortcut(0, ui.KeyEnter, promptEnterSubmit)
	ui.Shortcut(ui.Cmd, ui.KeyEnter, promptEnterSubmit)
	ui.Shortcut(ui.Ctrl, ui.KeyEnter, promptEnterSubmit)

	ui.Column().Style(quickInputOuter).Children(func() {
		// Top bar: persistent across mode changes so Draft and CJK IME state stay untouched.
		ui.Row().Style(quickInputGlassBar, s.Radius(barRadius)).Material(glacierIslandMaterial(true)).Children(func() {
			ui.Icon(iconSparkles).Style(s.Width(16), s.Height(16), s.TextColor(tokAccent), s.NoShrink(true))
			ui.Show(func() bool { return state.showExecModeBadge(true) }, func() {
				renderExecModePillBadge(state.Lang, state.ExecMode, state.ApprovalTier, state.OnQuickToggleExec)
			})
			ui.Show(func() bool {
				return state.Listening != nil && state.Listening.Get() && !isVoiceConnectingFn()
			}, func() {
				RenderVoiceWaveWithRMS(
					func() bool { return state.Listening != nil && state.Listening.Get() && !isVoiceConnectingFn() },
					func() float32 {
						if state.MicRMS == nil {
							return 0
						}
						return state.MicRMS.Get()
					},
					nil,
				)
			})
			promptIn := ui.TextInput(state.Draft).Placeholder(placeholderFn).OnSubmit(submit).Style(quickInputFieldStyle).AutoFocus()
			state.focusInputFn = func() {
				promptIn.Focus()
			}

			// Inline Quick Settings gear button.
			ui.Box().Style(
				s.Width(28),
				s.Height(28),
				s.Radius(999),
				s.NoShrink(true),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Background(func() s.Color {
					if state.Mode != nil && state.Mode.Get() == IslandModeSettings {
						return tokAccentSoft
					}
					return s.Transparent
				}),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(tokSurfaceHover)),
			).Label(gearLabelFn).OnClick(toggleSettings).Children(func() {
				ui.Icon(qsGearIconSVG).Style(
					s.Width(15),
					s.Height(15),
					s.TextColor(func() s.Color {
						if state.Mode != nil && state.Mode.Get() == IslandModeSettings {
							return tokAccent
						}
						return tokInkSecondary
					}),
				)
			})

			// Fixed right-hand 32×32 circular action slot:
			// Busy -> White Stop ■; non-empty Draft -> White Send ↑;
			// empty + OnToggleMic != nil -> Blue Mic; empty + legacy -> Submit (no-op).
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
				radCircle := r.H * 0.5
				busyPeek := state.Busy != nil && state.Busy.Peek()
				listenPeek := (state.Listening != nil && state.Listening.Peek()) || (state.VoiceConnecting != nil && state.VoiceConnecting.Peek())
				draftPeek := strings.TrimSpace(state.Draft.Peek()) != ""
				if busyPeek || draftPeek {
					p.Fill(r, s.Hex("#FFFFFF"), radCircle)
					p.Border(r, s.RGBA(14, 26, 51, 0.14), 1, radCircle)
					return
				}
				if listenPeek {
					p.Fill(r, s.Hex("#FFFFFF"), radCircle)
					p.Border(r, tokAccent, 1.5, radCircle)
					return
				}
				p.FillGradient(r, *gradPrimaryPill, radCircle)
				p.Border(r, s.RGBA(255, 255, 255, 0.25), 1, radCircle)
			}).Label(actionSlotLabelFn).OnClick(actionSlotClick).Children(func() {
				ui.Dynamic(func() {
					switch {
					case isBusyFn():
						ui.Icon(iconStop).Style(s.Width(11), s.Height(11), s.TextColor(s.Hex("#0E1A33")))
					case hasDraftFn():
						ui.Icon(iconIslandArrowUp).Style(s.Width(15), s.Height(15), s.TextColor(s.Hex("#0E1A33")))
					case isListeningFn():
						ui.Icon(iconStop).Style(s.Width(11), s.Height(11), s.TextColor(tokAccent))
					case state.OnToggleMic != nil:
						ui.Icon(iconMic).Style(s.Width(14), s.Height(14), s.TextColor(s.Hex("#FFFFFF")))
					default:
						ui.Icon(iconCornerEnter).Style(s.Width(14), s.Height(14), s.TextColor(s.Hex("#FFFFFF")))
					}
				})
			})
			ui.Watch(func() uint8 {
				switch {
				case isBusyFn():
					return 3
				case hasDraftFn():
					return 2
				case isListeningFn():
					return 1
				default:
					return 0
				}
			}, func(_, _ uint8) {
				actionEl.Repaint()
			})

			ui.Box().Style(
				s.Width(28),
				s.Height(28),
				s.Radius(999),
				s.NoShrink(true),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Background(s.Transparent),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(tokSurfaceHover)),
				s.Pressed(s.Scale(0.95)),
			).Label(func() string {
				return copyFor(state.Lang.Get()).Cancel
			}).OnClick(closeWin).Children(func() {
				ui.Icon(iconX).Style(s.Width(13), s.Height(13), s.TextColor(tokInkSecondary))
			})
		})

		// Compact actionable macOS execution permission strip below prompt bar (hidden on MAS builds
		// and suppressed while IslandModeSettings is open because QSSafety renders it inside the drawer).
		ui.Dynamic(func() {
			if !state.hasExecPermNeeded(true) {
				return
			}
			if state.Mode != nil && state.Mode.Get() == IslandModeSettings {
				return
			}
			target := normalizeExecPermTarget(state.ExecPermNeeded.Get())
			lang := state.Lang.Get()
			ui.Column().Style(
				quickInputDrawerShell,
				s.Radius(rad.Card),
				s.Padding(s.Pad(8, 10)),
				s.Gap(6),
			).Material(glacierGlassMaterial(false)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Icon(iconShield).Style(s.Width(13), s.Height(13), s.TextColor(tokStatusWarnFg), s.NoShrink(true))
					ui.Text(execPermNeededDesc(lang, target)).Style(
						s.FontSize(CaptionFontSize),
						s.TextColor(tokInkPrimary),
						s.Grow(1),
						s.MinWidth(0),
						s.MaxLines(2),
					)
					ui.Box().Style(s.Width(22), s.Height(22), s.Radius(11), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(tokSurfaceHover))).Label(v076For(lang).PermNeededBannerTitle + " · " + copyFor(lang).Cancel).OnClick(func() {
						if state.OnDismissExecPerm != nil {
							state.OnDismissExecPerm()
							return
						}
						if state.ExecPermNeeded != nil {
							state.ExecPermNeeded.Set("")
						}
					}).Children(func() {
						ui.Icon(iconX).Style(s.Width(12), s.Height(12), s.TextColor(tokInkMuted))
					})
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
					renderExecPermButtons(lang, target, rad, true, state.OnOpenExecPermSettings, state.OnRetryEnableExec)
				})
			})
		})

		// Cohesive frosted status hint card (e.g. local command confirmation, two-stage Esc prompt,
		// task completion notice, or 1-click inline local voice fallback).
		ui.Dynamic(func() {
			var hint, actLbl string
			if state.StatusHint != nil {
				hint = strings.TrimSpace(state.StatusHint.Get())
			}
			if state.ActionHintLabel != nil {
				actLbl = strings.TrimSpace(state.ActionHintLabel.Get())
			}
			if hint == "" && actLbl == "" {
				return
			}
			ui.Row().Style(
				quickInputDrawerShell,
				s.Radius(rad.Card),
				s.Padding(s.Pad(8, 10)),
				s.Gap(8),
				s.Align(s.Center),
				s.Wrap(true),
			).Material(glacierGlassMaterial(false)).Children(func() {
				if hint != "" {
					ui.Text(hint).Style(
						s.FontSize(CaptionFontSize),
						s.FontWeight(s.Medium),
						s.TextColor(tokInkPrimary),
						s.Grow(1),
						s.MinWidth(0),
					)
				}
				if actLbl != "" {
					ui.Row().Style(stylePrimaryPillBtn, s.Padding(s.Pad(5, 10)), s.NoShrink(true)).Label(actLbl).OnClick(func() {
						if state.OnActionHint != nil {
							state.OnActionHint()
						}
					}).Children(func() {
						ui.Text(actLbl).Style(s.FontSize(CaptionFontSize), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
					})
				}
			})
		})

		// Inline error feedback pill.
		ui.Dynamic(func() {
			if state.ErrorText == nil {
				return
			}
			if msg := strings.TrimSpace(state.ErrorText.Get()); msg != "" {
				ui.Row().Style(s.Width(s.Fill), s.Padding(s.Pad(0, 4))).Children(func() {
					ui.Text(msg).Style(quickInputErrPill)
				})
			}
		})

		// Expandable drawer below prompt bar (Reply OR 8-row Quick Settings).
		ui.Dynamic(func() {
			if state.Mode == nil {
				return
			}
			switch state.Mode.Get() {
			case IslandModeReply:
				ui.Column().Style(
					quickInputDrawerShell,
					s.Radius(rad.Card),
					s.Padding(s.Pad(10, 12)),
					s.MaxHeight(islandSheetReplyMaxDrawH),
				).Material(glacierGlassMaterial(false)).Children(func() {
					ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(islandSheetReplyMaxDrawH-22)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
							ui.For(replyItemsFn, func(it replyParagraphItem) int {
								return it.Index
							}, func(it replyParagraphItem) {
								ui.Text(it.Text).Style(
									s.Width(s.Fill),
									s.FontSize(14),
									s.TextColor(tokInkPrimary),
								)
							})
						})
					})
				})
			case IslandModeSettings:
				if state.QuickSettings == nil {
					return
				}
				ui.Column().Style(
					quickInputDrawerShell,
					s.Radius(rad.Card),
					s.Padding(s.Pad(6, 4)),
					s.Grow(1),
					s.MinHeight(0),
					s.Overflow(s.Clip),
				).Material(glacierGlassMaterial(false)).Children(func() {
					RenderQuickSettings(state.QuickSettings)
				})
			}
		})
	})
}
