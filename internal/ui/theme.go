package ui

import (
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Baseline typography constants for readable UI text across platforms.
const (
	// MinBodyFontSize is the minimum acceptable body font size for readability.
	MinBodyFontSize float32 = 13
	// CaptionFontSize is the baseline font size for muted captions and status pills
	// across theme.go and v0.7.0 surfaces; legacy dense panels migrate incrementally
	// (and styleKeycap intentionally remains 12 as the micro-keycap exception).
	CaptionFontSize float32 = 13
)

// RadiusSpec defines platform-adaptive corner radii (in DIPs) for native OS visual fidelity.
type RadiusSpec struct {
	Window  float32
	Bar     float32
	Card    float32
	Pill    float32
	Button  float32
	Segment float32
	Input   float32
}

// RadiusSpecForOS returns platform-appropriate corner radii for macOS, Windows, or Linux/other.
func RadiusSpecForOS(goos string) RadiusSpec {
	switch goos {
	case "darwin":
		return RadiusSpec{
			Window:  24,
			Bar:     22,
			Card:    16,
			Pill:    999,
			Button:  999,
			Segment: 10,
			Input:   12,
		}
	case "windows":
		return RadiusSpec{
			Window:  8,
			Bar:     12,
			Card:    8,
			Pill:    6,
			Button:  6,
			Segment: 6,
			Input:   6,
		}
	default:
		return RadiusSpec{
			Window:  14,
			Bar:     16,
			Card:    12,
			Pill:    999,
			Button:  8,
			Segment: 8,
			Input:   10,
		}
	}
}

// ActiveRadiusSpec returns the RadiusSpec matching the running OS.
func ActiveRadiusSpec() RadiusSpec {
	return RadiusSpecForOS(runtime.GOOS)
}

// PlatformBarRadius returns the active platform's floating bar corner radius.
func PlatformBarRadius() float32 { return ActiveRadiusSpec().Bar }

// PlatformCardRadius returns the active platform's card container corner radius.
func PlatformCardRadius() float32 { return ActiveRadiusSpec().Card }

// PlatformButtonRadius returns the active platform's button corner radius.
func PlatformButtonRadius() float32 { return ActiveRadiusSpec().Button }

// PlatformWindowRadius returns the active platform's window corner radius.
func PlatformWindowRadius() float32 { return ActiveRadiusSpec().Window }

// PlatformVibrancyForOS returns the honest native MyGo Vibrancy backdrop supported on goos.
// On Windows, frameless transparent popover/capsule windows use VibrancyNone because MyGo's
// VibrancyAcrylic path disables plainTransparentFrame() and causes flat gray DWM slabs and
// ghosting on DisableFocus windows. On Linux (no OS compositor vibrancy backdrop), it returns
// mygo.VibrancyNone so callers fall back cleanly to Glacier Ceramic surfaces / plugins/glass shaders.
func PlatformVibrancyForOS(goos string, popover bool) mygo.Vibrancy {
	switch goos {
	case "darwin":
		if popover {
			return mygo.VibrancyPopover
		}
		return mygo.VibrancyGlass
	case "windows":
		if popover {
			return mygo.VibrancyNone
		}
		return mygo.VibrancyMica
	default:
		return mygo.VibrancyNone
	}
}

// PlatformFloatingCornerRadius returns the native window corner radius for frameless
// transparent floating capsule/sheet windows. Windows and Linux return 0 so Windows stays
// on the pure-alpha WS_POPUP path instead of WS_CAPTION + DWMWCP_ROUND.
func PlatformFloatingCornerRadius(goos string) int {
	if goos == "darwin" {
		return int(RadiusSpecForOS(goos).Bar)
	}
	return 0
}

// ThemeMode selects the Glacier Ceramic surface polarity.
type ThemeMode string

const (
	ThemeLight  ThemeMode = "light"
	ThemeDark   ThemeMode = "dark"
	ThemeSystem ThemeMode = "system"
)

// NormalizeThemeMode maps persisted or CLI strings cleanly to light (default), dark, or system.
func NormalizeThemeMode(raw string) ThemeMode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "dark":
		return ThemeDark
	case "system":
		return ThemeSystem
	default:
		return ThemeLight
	}
}

// GlacierLightTheme returns Dive Makeup's flagship luminous ceramic light theme.
func GlacierLightTheme() *ui.Theme {
	t := ui.LightTheme()
	t.Dark = false
	t.Background = s.Hex("#F5F8FC")
	t.Surface = s.Hex("#FFFFFF")
	t.SurfaceHover = s.Hex("#F2F6FC")
	t.SurfacePressed = s.Hex("#E7EEF8")
	t.Border = s.Hex("#E1E8F2")
	t.BorderStrong = s.Hex("#C3D2E5")
	t.Text = s.Hex("#0E1A33")
	t.TextMuted = s.Hex("#52627A")
	t.Accent = s.Hex("#2563EB")
	t.AccentHover = s.Hex("#1D4ED8")
	t.AccentPressed = s.Hex("#1E40AF")
	t.AccentText = s.Hex("#FFFFFF")
	t.InactiveAccent = s.Hex("#64748B")
	t.Danger = s.Hex("#B91C1C")
	t.Warning = s.Hex("#92400E")
	t.Success = s.Hex("#047857")
	t.Selection = s.RGBA(37, 99, 235, 0.18)
	t.Focus = s.Hex("#3B82F6")
	t.FocusRingWidth = 2
	t.FocusRingOffset = 2
	t.Scrollbar = s.RGBA(82, 98, 122, 0.30)
	t.ScrollbarWidth = 6
	t.Radius = 10
	t.FontSize = 14
	return t
}

// GlacierDarkTheme returns the optional deep glacier slate theme for users who opt into dark mode.
func GlacierDarkTheme() *ui.Theme {
	t := ui.DarkTheme()
	t.Dark = true
	t.Background = s.Hex("#0D1424")
	t.Surface = s.Hex("#152036")
	t.SurfaceHover = s.Hex("#1C2A45")
	t.SurfacePressed = s.Hex("#243556")
	t.Border = s.Hex("#22314C")
	t.BorderStrong = s.Hex("#34486B")
	t.Text = s.Hex("#F3F6FB")
	t.TextMuted = s.Hex("#9AA9C0")
	t.Accent = s.Hex("#60A5FA")
	t.AccentHover = s.Hex("#3B82F6")
	t.AccentPressed = s.Hex("#2563EB")
	t.AccentText = s.Hex("#0D1424")
	t.InactiveAccent = s.Hex("#64748B")
	t.Danger = s.Hex("#F87171")
	t.Warning = s.Hex("#FBBF24")
	t.Success = s.Hex("#34D399")
	t.Selection = s.RGBA(56, 189, 248, 0.28)
	t.Focus = s.Hex("#38BDF8")
	t.FocusRingWidth = 2
	t.FocusRingOffset = 1
	t.Scrollbar = s.RGBA(148, 163, 184, 0.32)
	t.ScrollbarWidth = 6
	t.Radius = 10
	t.FontSize = 14
	return t
}

// applyGlacierTheme installs the selected Glacier theme onto ctx, preserving a fully transparent
// root background for floating Liquid Glass windows (LiveBar / QuickInput) when transparent==true.
func applyGlacierTheme(ctx *ui.Context, mode ThemeMode, transparent bool) {
	if ctx == nil {
		return
	}
	light := GlacierLightTheme()
	dark := GlacierDarkTheme()
	if transparent {
		light.Background = s.Transparent
		dark.Background = s.Transparent
	}
	switch mode {
	case ThemeDark:
		ctx.SetTheme(dark)
	case ThemeSystem:
		ctx.SetThemes(light, dark)
	default:
		ctx.SetTheme(light)
	}
}

// Semantic adaptive colors resolved dynamically against active Light/Dark theme.
var (
	tokCanvas         = s.LightDark(s.Hex("#F5F8FC"), s.Hex("#0D1424"))
	tokSidebar        = s.LightDark(s.Hex("#EEF3FA"), s.Hex("#101A2D"))
	tokSurface        = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#152036"))
	tokSurfaceSubtle  = s.LightDark(s.Hex("#F3F6FB"), s.Hex("#1A263E"))
	tokSurfaceHover   = s.LightDark(s.Hex("#EAF0F9"), s.Hex("#22304C"))
	tokBorder         = s.LightDark(s.Hex("#E1E8F2"), s.Hex("#22314C"))
	tokBorderDivider  = s.LightDark(s.Hex("#EDF1F7"), s.Hex("#1C2943"))
	tokInkPrimary     = s.LightDark(s.Hex("#0E1A33"), s.Hex("#F3F6FB"))
	tokInkSecondary   = s.LightDark(s.Hex("#46566E"), s.Hex("#C5D0E0"))
	tokInkMuted       = s.LightDark(s.Hex("#52627A"), s.Hex("#9AA9C0"))
	tokAccent         = s.LightDark(s.Hex("#2563EB"), s.Hex("#60A5FA"))
	tokAccentStrong   = s.LightDark(s.Hex("#1D4ED8"), s.Hex("#93C5FD"))
	tokAccentSoft     = s.LightDark(s.Hex("#EAF1FE"), s.RGBA(96, 165, 250, 0.16))
	tokAccentInk      = s.LightDark(s.Hex("#1D4ED8"), s.Hex("#93C5FD"))
	tokStatusOKBg     = s.LightDark(s.Hex("#ECFDF5"), s.RGBA(16, 185, 129, 0.16))
	tokStatusOKFg     = s.LightDark(s.Hex("#047857"), s.Hex("#34D399"))
	tokStatusWarnBg   = s.LightDark(s.Hex("#FFFBEB"), s.RGBA(245, 158, 11, 0.16))
	tokStatusWarnFg   = s.LightDark(s.Hex("#92400E"), s.Hex("#FBBF24"))
	tokStatusDangerBg = s.LightDark(s.Hex("#FEF2F2"), s.RGBA(239, 68, 68, 0.16))
	tokStatusDangerFg = s.LightDark(s.Hex("#B91C1C"), s.Hex("#F87171"))
	tokGlassSurface   = s.LightDark(s.RGBA(252, 254, 255, 0.92), s.RGBA(17, 25, 40, 0.88))
	tokGlassTint      = s.LightDark(s.RGBA(255, 255, 255, 0.88), s.RGBA(15, 23, 42, 0.78))
	tokGlassRim       = s.LightDark(s.RGBA(255, 255, 255, 0.96), s.RGBA(148, 163, 184, 0.24))
	tokGlassOuterRim  = s.LightDark(s.RGBA(148, 163, 184, 0.28), s.RGBA(56, 189, 248, 0.28))
)

// Package-level gradients (created once per MyGo ui.Gradient identity recommendation).
var (
	gradPrimaryPill = &ui.LinearGradient{
		From:  s.Hex("#3B82F6"),
		To:    s.Hex("#2563EB"),
		Angle: 180,
		Oklab: true,
	}
	gradPrimaryPillHover = &ui.LinearGradient{
		From:  s.Hex("#2563EB"),
		To:    s.Hex("#1D4ED8"),
		Angle: 180,
		Oklab: true,
	}
	gradMonitorSelected = &ui.LinearGradient{
		From:  s.Hex("#E0F2FE"),
		To:    s.Hex("#BAE6FD"),
		Angle: 155,
		Oklab: true,
	}
	gradMonitorNeutral = &ui.LinearGradient{
		From:  s.Hex("#F1F5F9"),
		To:    s.Hex("#E2E8F0"),
		Angle: 155,
		Oklab: true,
	}
)

// Motion tokens: one calm 160ms ease-out for state feedback, and a gentle page entrance (fade + 6px rise)
// used when the Control Center switches tabs or Onboarding advances. Pose motion is dropped automatically
// by MyGo when the OS asks for reduced motion; opacity still cross-fades in place.
var (
	motionState = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut},
		Colors:    true,
		Shadow:    true,
		Pose:      true,
	})
	motionPageEnter = s.Of(
		ui.Animate(&ui.Transition{
			Animation: ui.Animation{Duration: 260 * time.Millisecond, Ease: ui.EaseOut},
			Opacity:   true,
			Pose:      true,
		}),
		s.Enter(s.Opacity(0), s.Y(6)),
	)
)

// Shared shadow elevation tokens. Resting cards declare elevation with a hairline border only;
// shadows are reserved for surfaces that genuinely float (popovers, LiveBar, selected tiles).
var (
	shadowCard = s.BoxShadow{
		X: 0, Y: 1, Blur: 3, Spread: 0,
		Color: s.LightDark(s.RGBA(14, 26, 51, 0.06), s.RGBA(0, 0, 0, 0.28)),
	}
	shadowFloating = s.BoxShadow{
		X: 0, Y: 12, Blur: 32, Spread: -6,
		Color: s.LightDark(s.RGBA(14, 26, 51, 0.16), s.RGBA(0, 0, 0, 0.50)),
	}
	shadowGlassRim = s.BoxShadow{
		X: 0, Y: 1, Blur: 0, Spread: 0,
		Color: tokGlassRim,
		Inset: true,
	}
	shadowPrimaryBtn = s.BoxShadow{
		X: 0, Y: 2, Blur: 6, Spread: -1,
		Color: s.RGBA(37, 99, 235, 0.30),
	}
	shadowSelected = s.BoxShadow{
		X: 0, Y: 6, Blur: 18, Spread: -6,
		Color: s.LightDark(s.RGBA(37, 99, 235, 0.22), s.RGBA(0, 0, 0, 0.45)),
	}
)

// Shared typography & structural styles. Four tiers only:
// Display 26 (page titles) · Title 16 (section & card titles) · Body 14 · Caption 13 (pills; keycaps 12).
var (
	stylePageTitle = s.Of(
		s.FontSize(26),
		s.FontWeight(s.Semibold),
		s.TextColor(tokInkPrimary),
		s.LetterSpacing(-0.6),
	)
	styleSectionTitle = s.Of(
		s.FontSize(16),
		s.FontWeight(s.Semibold),
		s.TextColor(tokInkPrimary),
		s.LetterSpacing(-0.2),
		s.Padding(s.Pad(10, 2, 0, 2)),
	)
	styleBodyLabel = s.Of(
		s.FontSize(14),
		s.FontWeight(s.Medium),
		s.TextColor(tokInkPrimary),
	)
	styleBodySub = s.Of(
		s.FontSize(14),
		s.TextColor(tokInkSecondary),
	)
	styleMutedCaption = s.Of(
		s.FontSize(CaptionFontSize),
		s.TextColor(tokInkMuted),
	)
	styleCard = s.Of(
		s.Width(s.Fill),
		s.Padding(s.Pad(20, 22)),
		s.Gap(16),
		s.Background(tokSurface),
		s.Radius(14),
		s.BorderWidth(1),
		s.BorderColor(tokBorder),
	)
	styleHairline = s.Of(
		s.Width(s.Fill),
		s.Height(1),
		s.Background(tokBorderDivider),
	)
	stylePrimaryPillBtn = s.Of(
		s.Padding(s.Pad(9, 20)),
		s.Gap(7),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(999),
		ui.GradientFill(gradPrimaryPill),
		s.TextColor(s.Hex("#FFFFFF")),
		s.FontSize(14),
		s.FontWeight(s.Semibold),
		s.Shadow(shadowPrimaryBtn),
		s.Cursor(s.CursorPointer),
		motionState,
		s.Hover(ui.GradientFill(gradPrimaryPillHover)),
		s.Pressed(s.Scale(0.97)),
	)
	styleGhostPillBtn = s.Of(
		s.Padding(s.Pad(8, 16)),
		s.Gap(7),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(999),
		s.Background(tokSurface),
		s.BorderWidth(1),
		s.BorderColor(tokBorder),
		s.TextColor(tokInkPrimary),
		s.FontSize(14),
		s.FontWeight(s.Medium),
		s.Cursor(s.CursorPointer),
		motionState,
		s.Hover(s.Background(tokSurfaceHover), s.BorderColor(s.LightDark(s.Hex("#C3D2E5"), s.Hex("#34486B")))),
		s.Pressed(s.Scale(0.97)),
	)
	styleDangerPillBtn = s.Of(
		s.Padding(s.Pad(8, 16)),
		s.Gap(7),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(999),
		s.Background(tokStatusDangerBg),
		s.BorderWidth(1),
		s.BorderColor(s.LightDark(s.Hex("#FECACA"), s.RGBA(248, 113, 113, 0.35))),
		s.TextColor(tokStatusDangerFg),
		s.FontSize(14),
		s.FontWeight(s.Semibold),
		s.Cursor(s.CursorPointer),
		motionState,
		s.Hover(s.BorderColor(tokStatusDangerFg)),
		s.Pressed(s.Scale(0.97)),
	)
	styleTextLinkBtn = s.Of(
		s.Padding(s.Pad(7, 10)),
		s.Radius(8),
		s.Background(s.Transparent),
		s.TextColor(tokInkMuted),
		s.FontSize(14),
		s.FontWeight(s.Medium),
		s.Cursor(s.CursorPointer),
		motionState,
		s.Hover(s.TextColor(tokInkPrimary), s.Background(tokSurfaceHover)),
	)
	styleIconCircleBtn = s.Of(
		s.Width(36),
		s.Height(36),
		s.Radius(999),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(s.LightDark(s.RGBA(255, 255, 255, 0.70), s.RGBA(30, 41, 59, 0.70))),
		s.BorderWidth(1),
		s.BorderColor(s.LightDark(s.RGBA(14, 26, 51, 0.08), s.RGBA(148, 163, 184, 0.18))),
		s.TextColor(tokInkSecondary),
		s.Cursor(s.CursorPointer),
		motionState,
		s.Hover(s.Background(tokSurface), s.TextColor(tokInkPrimary)),
		s.Pressed(s.Scale(0.94)),
	)
	styleKeycap = s.Of(
		s.Padding(s.Pad(4, 9)),
		s.Radius(7),
		s.Background(tokSurface),
		s.BorderWidth(1, 1, 2, 1),
		s.BorderColor(tokBorder),
		s.TextColor(tokInkSecondary),
		s.FontSize(12),
		s.FontWeight(s.Medium),
	)
)

// glacierGlassMaterial returns Dive Makeup's GPU Liquid Glass material with subtle interactive rim lighting.
func glacierGlassMaterial(interactive bool) glass.Glass {
	return glass.Glass{
		Style:       glass.Regular,
		Tint:        tokGlassTint,
		Interactive: interactive,
	}
}

// glacierIslandMaterial returns the Liquid Glass material for floating island shells (LiveBar / QuickInput).
// Prominent islands use the slightly denser ceramic surface tint with interactive hover/press rim lighting;
// secondary islands delegate to the standard calm glacierGlassMaterial.
func glacierIslandMaterial(prominent bool) glass.Glass {
	if !prominent {
		return glacierGlassMaterial(false)
	}
	return glass.Glass{
		Style:       glass.Regular,
		Tint:        tokGlassSurface,
		Interactive: true,
	}
}

// statusTone identifies semantic status pill coloring (always paired with text + dot, never color-only).
type statusTone int

const (
	toneNeutral statusTone = iota
	toneOK
	toneWarn
	toneDanger
	toneAccent
)

// renderStatusPill paints a crisp rounded pill with a 6px dot and localized text.
func renderStatusPill(textFn func() string, toneFn func() statusTone) {
	ui.Row().Style(
		s.Padding(s.Pad(3, 10)),
		s.Gap(6),
		s.Align(s.Center),
		s.Radius(999),
		s.Background(func() s.Color {
			switch toneFn() {
			case toneOK:
				return tokStatusOKBg
			case toneWarn:
				return tokStatusWarnBg
			case toneDanger:
				return tokStatusDangerBg
			case toneAccent:
				return tokAccentSoft
			default:
				return tokSurfaceSubtle
			}
		}),
	).Children(func() {
		ui.Box().Style(
			s.Width(6),
			s.Height(6),
			s.Radius(3),
			s.Background(func() s.Color {
				switch toneFn() {
				case toneOK:
					return tokStatusOKFg
				case toneWarn:
					return tokStatusWarnFg
				case toneDanger:
					return tokStatusDangerFg
				case toneAccent:
					return tokAccent
				default:
					return tokInkMuted
				}
			}),
		)
		ui.Text(textFn).Style(
			s.FontSize(CaptionFontSize),
			s.FontWeight(s.Medium),
			s.NoWrap(true),
			s.TextColor(func() s.Color {
				switch toneFn() {
				case toneOK:
					return tokStatusOKFg
				case toneWarn:
					return tokStatusWarnFg
				case toneDanger:
					return tokStatusDangerFg
				case toneAccent:
					return tokAccentInk
				default:
					return tokInkSecondary
				}
			}),
		)
	})
}

// renderIconTile draws a soft 36x36 tinted icon badge for Settings & Onboarding rows.
func renderIconTile(svg *ui.SVG, bg, fg s.Color) {
	ui.Box().Style(
		s.Width(40),
		s.Height(40),
		s.Radius(12),
		s.NoShrink(true),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(bg),
		s.TextColor(fg),
	).Children(func() {
		ui.Icon(svg).Style(s.Width(20), s.Height(20), s.TextColor(fg))
	})
}

// renderGlacierDivider inserts a crisp 1px subtle separator inside cards.
func renderGlacierDivider() {
	ui.Box().Style(styleHairline)
}

// renderCheckCircle draws a solid cobalt 20px circle with crisp white check mark on selected cards.
func renderCheckCircle(visible bool) {
	if !visible {
		return
	}
	ui.Box().Label("selected-check").AccessHidden(true).Style(
		s.Width(22),
		s.Height(22),
		s.Radius(11),
		s.NoShrink(true),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(tokAccent),
		s.TextColor(s.Hex("#FFFFFF")),
	).Children(func() {
		ui.Icon(iconCheck).Style(s.Width(12), s.Height(12), s.TextColor(s.Hex("#FFFFFF")))
	})
}

// renderFluentTile draws a Fluent color icon on a soft neutral tile, matching renderIconTile's footprint.
func renderFluentTile(name string) {
	ui.Box().Style(
		s.Width(40), s.Height(40), s.Radius(12), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(s.LightDark(s.Hex("#EEF4FD"), s.Hex("#1A263E"))),
	).Children(func() {
		renderNavIcon(name, 26)
	})
}

// bindReduceMotion applies the in-app Reduce Motion preference to the whole window (MyGo transitions,
// page entrances, scroll and list motion), on top of the desktop's own setting. Must run on the
// window's UI thread inside its View.
func bindReduceMotion(ctx *ui.Context, sig *ui.Signal[bool]) {
	if ctx == nil || sig == nil {
		return
	}
	apply := func(on bool) {
		if on {
			ctx.SetMotion(ui.MotionReduced)
		} else {
			ctx.SetMotion(ui.MotionSystem)
		}
	}
	apply(sig.Peek())
	ui.Watch(sig.Get, func(next, _ bool) { apply(next) })
}
