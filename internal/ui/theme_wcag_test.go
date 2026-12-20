package ui

import (
	"math"
	"runtime"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
)

func resolveColorPolarity(c s.Color, dark bool) s.Color {
	light, dk, ok := c.Pair()
	if !ok {
		return c
	}
	scale := float64(c.A) / 255.0
	chosen := light
	if dark {
		chosen = dk
	}
	chosen.A = uint8(math.Round(float64(chosen.A) * scale))
	return chosen
}

// alphaCompositeOver performs straight-alpha source-over compositing of fg over bg.
func alphaCompositeOver(fg, bg s.Color) s.Color {
	fa := float64(fg.A) / 255.0
	ba := float64(bg.A) / 255.0
	outA := fa + ba*(1.0-fa)
	if outA <= 0 {
		return s.Transparent
	}
	blend := func(fc, bc uint8) uint8 {
		v := (float64(fc)*fa + float64(bc)*ba*(1.0-fa)) / outA
		return uint8(math.Round(v))
	}
	return s.Color{
		R: blend(fg.R, bg.R),
		G: blend(fg.G, bg.G),
		B: blend(fg.B, bg.B),
		A: uint8(math.Round(outA * 255.0)),
	}
}

// srgbToLinear converts an 8-bit sRGB channel value to linear-light intensity per WCAG 2.1.
func srgbToLinear(c uint8) float64 {
	v := float64(c) / 255.0
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

// relativeLuminance computes WCAG 2.1 relative luminance for an opaque sRGB color.
func relativeLuminance(c s.Color) float64 {
	return 0.2126*srgbToLinear(c.R) + 0.7152*srgbToLinear(c.G) + 0.0722*srgbToLinear(c.B)
}

// wcagContrastRatio computes the WCAG 2.1 contrast ratio between fg and bg (compositing translucent fg over bg).
func wcagContrastRatio(fg, bg s.Color) float64 {
	if fg.A < 255 {
		fg = alphaCompositeOver(fg, bg)
	}
	l1 := relativeLuminance(fg)
	l2 := relativeLuminance(bg)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func TestDesignTokensWCAGContrastAndMinFontSize(t *testing.T) {
	const minAA = 4.5
	worstWhite := s.Hex("#FFFFFF")
	worstDark := s.Hex("#0D1424")

	lightTheme := GlacierLightTheme()
	darkTheme := GlacierDarkTheme()

	assertContrast := func(label string, fg, bg s.Color) {
		t.Helper()
		ratio := wcagContrastRatio(fg, bg)
		t.Logf("%s: %.2f:1 (fg=#%02X%02X%02X a=%d, bg=#%02X%02X%02X a=%d)",
			label, ratio, fg.R, fg.G, fg.B, fg.A, bg.R, bg.G, bg.B, bg.A)
		if ratio < minAA {
			t.Errorf("WCAG AA failure for %s: got %.2f:1, want >= %.2f:1", label, ratio, minAA)
		}
	}

	modes := []struct {
		name string
		dark bool
		th   struct {
			text       s.Color
			textMuted  s.Color
			accent     s.Color
			accentText s.Color
			success    s.Color
			warning    s.Color
			danger     s.Color
			background s.Color
			surface    s.Color
			fontSize   float32
		}
	}{
		{
			name: "light",
			dark: false,
			th: struct {
				text       s.Color
				textMuted  s.Color
				accent     s.Color
				accentText s.Color
				success    s.Color
				warning    s.Color
				danger     s.Color
				background s.Color
				surface    s.Color
				fontSize   float32
			}{
				text:       lightTheme.Text,
				textMuted:  lightTheme.TextMuted,
				accent:     lightTheme.Accent,
				accentText: lightTheme.AccentText,
				success:    lightTheme.Success,
				warning:    lightTheme.Warning,
				danger:     lightTheme.Danger,
				background: lightTheme.Background,
				surface:    lightTheme.Surface,
				fontSize:   lightTheme.FontSize,
			},
		},
		{
			name: "dark",
			dark: true,
			th: struct {
				text       s.Color
				textMuted  s.Color
				accent     s.Color
				accentText s.Color
				success    s.Color
				warning    s.Color
				danger     s.Color
				background s.Color
				surface    s.Color
				fontSize   float32
			}{
				text:       darkTheme.Text,
				textMuted:  darkTheme.TextMuted,
				accent:     darkTheme.Accent,
				accentText: darkTheme.AccentText,
				success:    darkTheme.Success,
				warning:    darkTheme.Warning,
				danger:     darkTheme.Danger,
				background: darkTheme.Background,
				surface:    darkTheme.Surface,
				fontSize:   darkTheme.FontSize,
			},
		},
	}

	for _, m := range modes {
		t.Run(m.name, func(t *testing.T) {
			canvas := resolveColorPolarity(tokCanvas, m.dark)
			sidebar := resolveColorPolarity(tokSidebar, m.dark)
			surface := resolveColorPolarity(tokSurface, m.dark)
			subtle := resolveColorPolarity(tokSurfaceSubtle, m.dark)

			inkPrimary := resolveColorPolarity(tokInkPrimary, m.dark)
			inkSecondary := resolveColorPolarity(tokInkSecondary, m.dark)
			inkMuted := resolveColorPolarity(tokInkMuted, m.dark)

			accentSoft := alphaCompositeOver(resolveColorPolarity(tokAccentSoft, m.dark), surface)
			accentInk := resolveColorPolarity(tokAccentInk, m.dark)

			okBg := alphaCompositeOver(resolveColorPolarity(tokStatusOKBg, m.dark), surface)
			okFg := resolveColorPolarity(tokStatusOKFg, m.dark)

			warnBg := alphaCompositeOver(resolveColorPolarity(tokStatusWarnBg, m.dark), surface)
			warnFg := resolveColorPolarity(tokStatusWarnFg, m.dark)

			dangerBg := alphaCompositeOver(resolveColorPolarity(tokStatusDangerBg, m.dark), surface)
			dangerFg := resolveColorPolarity(tokStatusDangerFg, m.dark)

			glassSurface := resolveColorPolarity(tokGlassSurface, m.dark)
			glassTint := resolveColorPolarity(tokGlassTint, m.dark)

			surfaces := []struct {
				name string
				col  s.Color
			}{
				{"tokCanvas", canvas},
				{"tokSidebar", sidebar},
				{"tokSurface", surface},
				{"tokSurfaceSubtle", subtle},
			}
			inks := []struct {
				name string
				col  s.Color
			}{
				{"tokInkPrimary", inkPrimary},
				{"tokInkSecondary", inkSecondary},
				{"tokInkMuted", inkMuted},
			}
			for _, ink := range inks {
				for _, sf := range surfaces {
					assertContrast(ink.name+" on "+sf.name, ink.col, sf.col)
				}
			}

			// Accent & semantic status pills
			assertContrast("tokAccentInk on tokAccentSoft@tokSurface", accentInk, accentSoft)
			assertContrast("Theme.AccentText on Theme.Accent", m.th.accentText, m.th.accent)
			assertContrast("tokStatusOKFg on tokStatusOKBg@tokSurface", okFg, okBg)
			assertContrast("tokStatusWarnFg on tokStatusWarnBg@tokSurface", warnFg, warnBg)
			assertContrast("tokStatusDangerFg on tokStatusDangerBg@tokSurface", dangerFg, dangerBg)

			// Ensure theme struct status fields also match >= 4.5:1 on surface, canvas, and status pills.
			assertContrast("Theme.Text on Theme.Background", m.th.text, m.th.background)
			assertContrast("Theme.TextMuted on Theme.Background", m.th.textMuted, m.th.background)
			assertContrast("Theme.TextMuted on Theme.Surface", m.th.textMuted, m.th.surface)
			assertContrast("Theme.Success on tokStatusOKBg@tokSurface", m.th.success, okBg)
			assertContrast("Theme.Success on Theme.Surface", m.th.success, m.th.surface)
			assertContrast("Theme.Warning on tokStatusWarnBg@tokSurface", m.th.warning, warnBg)
			assertContrast("Theme.Warning on Theme.Surface", m.th.warning, m.th.surface)
			assertContrast("Theme.Danger on tokStatusDangerBg@tokSurface", m.th.danger, dangerBg)
			assertContrast("Theme.Danger on Theme.Surface", m.th.danger, m.th.surface)

			// Translucent glass surfaces composited over worst-case white and dark desktop wallpapers.
			wallpapers := []struct {
				name string
				col  s.Color
			}{
				{"white(#FFFFFF)", worstWhite},
				{"dark(#0D1424)", worstDark},
			}
			glasses := []struct {
				name string
				col  s.Color
			}{
				{"tokGlassSurface", glassSurface},
				{"tokGlassTint", glassTint},
			}
			for _, g := range glasses {
				for _, wp := range wallpapers {
					comp := alphaCompositeOver(g.col, wp.col)
					assertContrast("tokInkPrimary on "+g.name+" over "+wp.name, inkPrimary, comp)
					assertContrast("tokInkSecondary on "+g.name+" over "+wp.name, inkSecondary, comp)
				}
			}

			// Minimum readable font size assertions.
			if m.th.fontSize < 13 {
				t.Errorf("%s theme FontSize=%.1f, want >= 13", m.name, m.th.fontSize)
			}
		})
	}

	if MinBodyFontSize < 13 {
		t.Errorf("MinBodyFontSize=%.1f, want >= 13", MinBodyFontSize)
	}
	if CaptionFontSize < 13 {
		t.Errorf("CaptionFontSize=%.1f, want >= 13", CaptionFontSize)
	}

	// Verify platform-adaptive radii specs are distinct and valid.
	mac := RadiusSpecForOS("darwin")
	win := RadiusSpecForOS("windows")
	lin := RadiusSpecForOS("linux")

	if mac == win || win == lin || mac == lin {
		t.Fatalf("platform RadiusSpecs must be distinct: darwin=%+v windows=%+v linux=%+v", mac, win, lin)
	}
	wantMac := RadiusSpec{Window: 24, Bar: 22, Card: 16, Pill: 999, Button: 999, Segment: 10, Input: 12}
	wantWin := RadiusSpec{Window: 8, Bar: 12, Card: 8, Pill: 6, Button: 6, Segment: 6, Input: 6}
	wantLin := RadiusSpec{Window: 14, Bar: 16, Card: 12, Pill: 999, Button: 8, Segment: 8, Input: 10}
	if mac != wantMac {
		t.Errorf("darwin RadiusSpec=%+v, want %+v", mac, wantMac)
	}
	if win != wantWin {
		t.Errorf("windows RadiusSpec=%+v, want %+v", win, wantWin)
	}
	if lin != wantLin {
		t.Errorf("linux RadiusSpec=%+v, want %+v", lin, wantLin)
	}

	active := RadiusSpecForOS(runtime.GOOS)
	if ActiveRadiusSpec() != active ||
		PlatformBarRadius() != active.Bar ||
		PlatformCardRadius() != active.Card ||
		PlatformButtonRadius() != active.Button ||
		PlatformWindowRadius() != active.Window {
		t.Errorf("ActiveRadiusSpec / Platform*Radius helpers inconsistent with RadiusSpecForOS(%q)", runtime.GOOS)
	}

	// Verify honest platform-adaptive vibrancy mapping.
	if got := PlatformVibrancyForOS("darwin", false); got != mygo.VibrancyGlass {
		t.Errorf("darwin non-popover vibrancy=%q, want %q", got, mygo.VibrancyGlass)
	}
	if got := PlatformVibrancyForOS("darwin", true); got != mygo.VibrancyPopover {
		t.Errorf("darwin popover vibrancy=%q, want %q", got, mygo.VibrancyPopover)
	}
	if got := PlatformVibrancyForOS("windows", false); got != mygo.VibrancyMica {
		t.Errorf("windows non-popover vibrancy=%q, want %q", got, mygo.VibrancyMica)
	}
	if got := PlatformVibrancyForOS("windows", true); got != mygo.VibrancyNone {
		t.Errorf("windows popover vibrancy=%q, want %q", got, mygo.VibrancyNone)
	}
	if got := PlatformFloatingCornerRadius("darwin"); got != int(RadiusSpecForOS("darwin").Bar) {
		t.Errorf("darwin floating corner radius=%d, want %d", got, int(RadiusSpecForOS("darwin").Bar))
	}
	if got := PlatformFloatingCornerRadius("windows"); got != 0 {
		t.Errorf("windows floating corner radius=%d, want 0", got)
	}
	if got := PlatformFloatingCornerRadius("linux"); got != 0 {
		t.Errorf("linux floating corner radius=%d, want 0", got)
	}
	if got := PlatformVibrancyForOS("linux", false); got != mygo.VibrancyNone {
		t.Errorf("linux non-popover vibrancy=%q, want %q", got, mygo.VibrancyNone)
	}
	if got := PlatformVibrancyForOS("linux", true); got != mygo.VibrancyNone {
		t.Errorf("linux popover vibrancy=%q, want %q", got, mygo.VibrancyNone)
	}

	// Verify glacierIslandMaterial configuration.
	prom := glacierIslandMaterial(true)
	if prom.Style != glass.Regular || !prom.Interactive {
		t.Errorf("glacierIslandMaterial(true)=%+v, want Regular & Interactive=true", prom)
	}
	std := glacierIslandMaterial(false)
	if std != glacierGlassMaterial(false) {
		t.Errorf("glacierIslandMaterial(false)=%+v, want %+v", std, glacierGlassMaterial(false))
	}
}
