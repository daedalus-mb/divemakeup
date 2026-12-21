package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"

	"github.com/egoist/mygo"
)

// TrayState describes honest live application status rendered at the top of the native tray menu.
type TrayState struct {
	Lang                  Language
	AIConfigured          bool
	AISummary             string
	NeedsPermissionAction bool
	Busy                  bool
	ExecTaskRunning       bool
	ExecTaskPhaseLabel    string
	SessionCostSummary    string
	LiveBarVisible        *bool // Optional: nil preserves legacy dual Show/Hide items; non-nil shows only the active toggle.
	ShortcutLabel         string
	OnOpenSetup           func()
	OnFixPermissions      func()
	OnOpenQuickSettings   func()
}

// TrayCallbacks wires localized system-tray menu choices back to the UI main thread.
type TrayCallbacks struct {
	OnShowLiveBar    func()
	OnHideLiveBar    func()
	OnStartLive      func()
	OnTogglePTT      func()
	OnInterrupt      func()
	OnStopSession    func()
	OnOpenSettings   func()
	OnOpenOnboarding func()
	OnOpenReplay     func()
	OnOpenAbout      func()
	OnQuit           func()
}

type trayPt struct{ x, y float64 }

// trayCursorPoly samples the circular-arc-filleted Dive Makeup cursor dart in 512x512 glyph space
// (matching packaging/assets/logo-monochrome.svg) for crisp 4x4 supersampled Retina rendering.
var trayCursorPoly = buildTrayRoundedPoly(
	[]trayPt{
		{237.5, 237.5},
		{326.8, 483.9},
		{382.3, 382.3},
		{483.9, 326.8},
	},
	[]float64{17.7, 17.7, 21.6, 17.7},
	16,
)

func buildTrayRoundedPoly(verts []trayPt, radii []float64, steps int) []trayPt {
	n := len(verts)
	out := make([]trayPt, 0, n*(steps+2))
	for i := 0; i < n; i++ {
		prev := verts[(i-1+n)%n]
		curr := verts[i]
		next := verts[(i+1)%n]
		rad := radii[i]

		v1x, v1y := prev.x-curr.x, prev.y-curr.y
		v2x, v2y := next.x-curr.x, next.y-curr.y
		l1, l2 := math.Hypot(v1x, v1y), math.Hypot(v2x, v2y)
		u1x, u1y := v1x/l1, v1y/l1
		u2x, u2y := v2x/l2, v2y/l2

		dot := math.Max(-1.0, math.Min(1.0, u1x*u2x+u1y*u2y))
		theta := math.Acos(dot)
		d := rad / math.Tan(theta/2.0)
		if maxD := math.Min(l1, l2) * 0.42; d > maxD {
			d = maxD
		}
		actualR := d * math.Tan(theta/2.0)
		ax, ay := curr.x+u1x*d, curr.y+u1y*d
		bx, by := curr.x+u2x*d, curr.y+u2y*d

		bsx, bsy := u1x+u2x, u1y+u2y
		bsl := math.Hypot(bsx, bsy)
		bsx, bsy = bsx/bsl, bsy/bsl
		cDist := actualR / math.Sin(theta/2.0)
		cx, cy := curr.x+bsx*cDist, curr.y+bsy*cDist

		angA := math.Atan2(ay-cy, ax-cx)
		angB := math.Atan2(by-cy, bx-cx)
		diff := angB - angA
		for diff > math.Pi {
			diff -= 2 * math.Pi
		}
		for diff < -math.Pi {
			diff += 2 * math.Pi
		}
		for s := 0; s <= steps; s++ {
			ang := angA + diff*float64(s)/float64(steps)
			out = append(out, trayPt{cx + actualR*math.Cos(ang), cy + actualR*math.Sin(ang)})
		}
	}
	return out
}

func traySDPolygon(px, py float64, poly []trayPt) float64 {
	n := len(poly)
	minD2 := math.MaxFloat64
	inside := false
	j := n - 1
	for i := 0; i < n; i++ {
		ai, aj := poly[i], poly[j]
		ex, ey := aj.x-ai.x, aj.y-ai.y
		wx, wy := px-ai.x, py-ai.y
		e2 := ex*ex + ey*ey
		t := 0.0
		if e2 > 0 {
			t = clamp01((wx*ex + wy*ey) / e2)
		}
		dx, dy := wx-ex*t, wy-ey*t
		if d2 := dx*dx + dy*dy; d2 < minD2 {
			minD2 = d2
		}
		if ((ai.y > py) != (aj.y > py)) &&
			(px < (aj.x-ai.x)*(py-ai.y)/(aj.y-ai.y)+ai.x) {
			inside = !inside
		}
		j = i
	}
	d := math.Sqrt(minD2)
	if inside {
		return -d
	}
	return d
}

// GenerateTrayIconPNG procedurally draws Dive Makeup's Clean-Room 32x32 Retina (16x16pt @2x)
// monochrome template PNG icon (270-degree open guidance ring + rounded aerodynamic cursor dart,
// matching packaging/assets/logo-monochrome.svg) suitable for MyGo TrayOptions{IconIsTemplate: true}
// on macOS light/dark menu bars and Windows taskbars.
func GenerateTrayIconPNG() ([]byte, error) {
	const (
		size     = 32
		ss       = 4
		arcCX    = 237.5
		arcCY    = 237.5
		arcR     = 175.6
		arcHalfW = 26.0
		startRad = 86.0 * math.Pi / 180.0
		endRad   = 4.0 * math.Pi / 180.0
	)
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	pxScale := 512.0 / float64(size)
	invSS := 1.0 / float64(ss)
	s1x, s1y := arcCX+arcR*math.Cos(startRad), arcCY+arcR*math.Sin(startRad)
	s2x, s2y := arcCX+arcR*math.Cos(endRad), arcCY+arcR*math.Sin(endRad)

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			cov := 0.0
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					u := (float64(x) + (float64(sx)+0.5)*invSS) * pxScale
					v := (float64(y) + (float64(sy)+0.5)*invSS) * pxScale

					// Open 270-degree arc with true round caps
					ang := math.Atan2(v-arcCY, u-arcCX)
					var dArc float64
					if ang > endRad && ang < startRad {
						dArc = math.Min(math.Hypot(u-s1x, v-s1y), math.Hypot(u-s2x, v-s2y)) - arcHalfW
					} else {
						dArc = math.Abs(math.Hypot(u-arcCX, v-arcCY)-arcR) - arcHalfW
					}

					// Circular-arc-filleted cursor dart
					dCur := traySDPolygon(u, v, trayCursorPoly)
					if math.Min(dArc, dCur) <= 0 {
						cov += 1.0
					}
				}
			}
			alpha := cov / float64(ss*ss)
			if alpha > 0 {
				img.SetNRGBA(x, y, color.NRGBA{
					R: 0,
					G: 0,
					B: 0,
					A: uint8(math.Round(alpha * 255)),
				})
			}
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// BuildTrayMenuWithState builds an honest, state-aware native tray menu:
//   - Never claims "Ready" when AIConfigured is false (surfaces amber warning + setup action at top).
//   - Promotes Stop to top when Busy is true.
//   - Promotes Fix Permissions to top when NeedsPermissionAction is true.
//   - Displays the exact unified ShortcutLabel matching Quick Settings.
func BuildTrayMenuWithState(st TrayState, cb TrayCallbacks) *mygo.Menu {
	c := copyFor(st.Lang)
	v := v070For(st.Lang)
	summary := strings.TrimSpace(st.AISummary)
	shortcut := strings.TrimSpace(st.ShortcutLabel)

	openSetup := func() {
		switch {
		case st.OnOpenSetup != nil:
			st.OnOpenSetup()
		case cb.OnOpenOnboarding != nil:
			cb.OnOpenOnboarding()
		case cb.OnOpenSettings != nil:
			cb.OnOpenSettings()
		}
	}
	fixPerms := func() {
		if st.OnFixPermissions != nil {
			st.OnFixPermissions()
			return
		}
		if cb.OnOpenSettings != nil {
			cb.OnOpenSettings()
		}
	}

	items := make([]*mygo.MenuItem, 0, 20)

	// 1. Honest top status readout (never lies "Ready" when AI is unconfigured).
	execPhase := strings.TrimSpace(st.ExecTaskPhaseLabel)
	switch {
	case execPhase != "":
		items = append(items, &mygo.MenuItem{
			ID:       "status_summary",
			Label:    execPhase,
			Disabled: true,
		})
	case !st.AIConfigured:
		items = append(items, &mygo.MenuItem{
			ID:    "status_summary",
			Label: v.TrayStatusAINotSetUp,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) { openSetup() },
		})
	case st.Busy:
		lbl := v.TrayStatusWorking
		if summary != "" {
			lbl += " · " + summary
		}
		items = append(items, &mygo.MenuItem{
			ID:       "status_summary",
			Label:    lbl,
			Disabled: true,
		})
	case st.NeedsPermissionAction:
		items = append(items, &mygo.MenuItem{
			ID:    "status_summary",
			Label: v.TrayStatusPermsNeeded,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) { fixPerms() },
		})
	default:
		lbl := v.TrayStatusReady
		if summary != "" {
			lbl = "● " + summary
		}
		items = append(items, &mygo.MenuItem{
			ID:       "status_summary",
			Label:    lbl,
			Disabled: true,
		})
	}
	if costSum := strings.TrimSpace(st.SessionCostSummary); costSum != "" {
		items = append(items, &mygo.MenuItem{
			ID:       "session_cost",
			Label:    v0710Label(st.Lang, "cost_tray_prefix") + ": " + costSum,
			Disabled: true,
		})
	}

	// 2. Context-promoted top action items.
	if st.Busy || st.ExecTaskRunning {
		items = append(items, &mygo.MenuItem{
			ID:    "busy_stop",
			Label: v.TrayStopCurrentTask,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnInterrupt != nil {
					cb.OnInterrupt()
					return
				}
				if cb.OnStopSession != nil {
					cb.OnStopSession()
				}
			},
		})
	}
	if st.NeedsPermissionAction {
		items = append(items, &mygo.MenuItem{
			ID:    "fix_permissions",
			Label: v.TrayFixPerms,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) { fixPerms() },
		})
	}

	items = append(items, &mygo.MenuItem{Type: mygo.MenuItemSeparator})

	showItem := &mygo.MenuItem{
		ID:    "show_livebar",
		Label: c.TrayShowLiveBar,
		Badge: shortcut,
		Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
			if cb.OnShowLiveBar != nil {
				cb.OnShowLiveBar()
			}
		},
	}
	hideItem := &mygo.MenuItem{
		ID:    "hide_livebar",
		Label: c.TrayHideLiveBar,
		Badge: shortcut,
		Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
			if cb.OnHideLiveBar != nil {
				cb.OnHideLiveBar()
			}
		},
	}
	if st.LiveBarVisible == nil {
		hideItem.Badge = ""
		items = append(items, showItem, hideItem)
	} else if *st.LiveBarVisible {
		items = append(items, hideItem)
	} else {
		items = append(items, showItem)
	}
	if st.OnOpenQuickSettings != nil {
		items = append(items, &mygo.MenuItem{
			ID:    "open_quick_settings",
			Label: v.TrayQuickSettings,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				st.OnOpenQuickSettings()
			},
		})
	}

	items = append(items,
		&mygo.MenuItem{
			ID:    "start_live",
			Label: c.TrayStartLive,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnStartLive != nil {
					cb.OnStartLive()
				}
			},
		},
		&mygo.MenuItem{
			ID:    "toggle_ptt",
			Label: c.TrayTogglePTT,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnTogglePTT != nil {
					cb.OnTogglePTT()
				}
			},
		},
		&mygo.MenuItem{
			ID:    "interrupt_reply",
			Label: c.TrayInterrupt,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnInterrupt != nil {
					cb.OnInterrupt()
				}
			},
		},
		&mygo.MenuItem{
			ID:    "stop_session",
			Label: c.TrayStopSession,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnStopSession != nil {
					cb.OnStopSession()
				}
			},
		},
		&mygo.MenuItem{Type: mygo.MenuItemSeparator},
		&mygo.MenuItem{
			ID:    "open_settings",
			Label: c.TrayOpenSettings,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnOpenSettings != nil {
					cb.OnOpenSettings()
				}
			},
		},
		&mygo.MenuItem{
			ID:    "open_onboarding",
			Label: c.TrayOpenOnboarding,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnOpenOnboarding != nil {
					cb.OnOpenOnboarding()
				}
			},
		},
		&mygo.MenuItem{
			ID:    "open_replay",
			Label: c.TrayOpenReplay,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnOpenReplay != nil {
					cb.OnOpenReplay()
				}
			},
		},
		&mygo.MenuItem{
			ID:    "open_about",
			Label: c.TrayOpenAbout,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnOpenAbout != nil {
					cb.OnOpenAbout()
				}
			},
		},
		&mygo.MenuItem{Type: mygo.MenuItemSeparator},
		&mygo.MenuItem{
			ID:    "quit",
			Label: c.TrayQuit,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnQuit != nil {
					cb.OnQuit()
				}
			},
		},
	)
	return mygo.NewMenu(items)
}

// RefreshTrayMenu rebuilds and installs the state-aware tray menu, tooltip, and menu bar title on tray.
func RefreshTrayMenu(tray *mygo.Tray, st TrayState, cb TrayCallbacks) *mygo.Menu {
	menu := BuildTrayMenuWithState(st, cb)
	if tray == nil {
		return menu
	}
	tray.SetMenu(menu)
	tray.SetToolTip(trayToolTipForState(st))
	tray.SetTitle(trayTitleForState(st))
	return menu
}

// BuildTrayMenu constructs the localized native menu attached to Dive Makeup's system tray icon.
func BuildTrayMenu(lang Language, cb TrayCallbacks) *mygo.Menu {
	c := copyFor(lang)
	return mygo.NewMenu([]*mygo.MenuItem{
		{
			ID:    "show_livebar",
			Label: c.TrayShowLiveBar,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnShowLiveBar != nil {
					cb.OnShowLiveBar()
				}
			},
		},
		{
			ID:    "hide_livebar",
			Label: c.TrayHideLiveBar,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnHideLiveBar != nil {
					cb.OnHideLiveBar()
				}
			},
		},
		{
			ID:    "start_live",
			Label: c.TrayStartLive,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnStartLive != nil {
					cb.OnStartLive()
				}
			},
		},
		{
			ID:    "toggle_ptt",
			Label: c.TrayTogglePTT,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnTogglePTT != nil {
					cb.OnTogglePTT()
				}
			},
		},
		{
			ID:    "interrupt_reply",
			Label: c.TrayInterrupt,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnInterrupt != nil {
					cb.OnInterrupt()
				}
			},
		},
		{
			ID:    "stop_session",
			Label: c.TrayStopSession,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnStopSession != nil {
					cb.OnStopSession()
				}
			},
		},
		{Type: mygo.MenuItemSeparator},
		{
			ID:    "open_settings",
			Label: c.TrayOpenSettings,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnOpenSettings != nil {
					cb.OnOpenSettings()
				}
			},
		},
		{
			ID:    "open_onboarding",
			Label: c.TrayOpenOnboarding,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnOpenOnboarding != nil {
					cb.OnOpenOnboarding()
				}
			},
		},
		{
			ID:    "open_replay",
			Label: c.TrayOpenReplay,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnOpenReplay != nil {
					cb.OnOpenReplay()
				}
			},
		},
		{
			ID:    "open_about",
			Label: c.TrayOpenAbout,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnOpenAbout != nil {
					cb.OnOpenAbout()
				}
			},
		},
		{Type: mygo.MenuItemSeparator},
		{
			ID:    "quit",
			Label: c.TrayQuit,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnQuit != nil {
					cb.OnQuit()
				}
			},
		},
	})
}

// BuildDockMenu constructs the macOS Dock right-click menu so users can always restore a hidden LiveBar
// or open Control Center / About straight from the Dock icon.
func BuildDockMenu(lang Language, cb TrayCallbacks) *mygo.Menu {
	c := copyFor(lang)
	return mygo.NewMenu([]*mygo.MenuItem{
		{
			ID:    "dock_show_livebar",
			Label: c.TrayShowLiveBar,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnShowLiveBar != nil {
					cb.OnShowLiveBar()
				}
			},
		},
		{
			ID:    "dock_hide_livebar",
			Label: c.TrayHideLiveBar,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnHideLiveBar != nil {
					cb.OnHideLiveBar()
				}
			},
		},
		{Type: mygo.MenuItemSeparator},
		{
			ID:    "dock_open_settings",
			Label: c.TrayOpenSettings,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnOpenSettings != nil {
					cb.OnOpenSettings()
				}
			},
		},
		{
			ID:    "dock_open_about",
			Label: c.TrayOpenAbout,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnOpenAbout != nil {
					cb.OnOpenAbout()
				}
			},
		},
	})
}

// BuildAppMenu constructs the native OS application menu bar (App, Edit with standard Copy/Paste roles,
// and Window with Show/Hide LiveBar accelerator CmdOrCtrl+Shift+L) so users always have native recovery and editing.
func BuildAppMenu(lang Language, cb TrayCallbacks) *mygo.Menu {
	return BuildAppMenuWithVisibility(lang, nil, cb)
}

// BuildAppMenuWithVisibility builds the native OS application menu bar where the Window submenu
// displays a single state-accurate Show or Hide LiveBar toggle when liveBarVisible is non-nil
// (preserving legacy dual items when liveBarVisible is nil).
func BuildAppMenuWithVisibility(lang Language, liveBarVisible *bool, cb TrayCallbacks) *mygo.Menu {
	c := copyFor(lang)
	winShowItem := &mygo.MenuItem{
		ID:          "win_show_livebar",
		Label:       c.TrayShowLiveBar,
		Accelerator: "CmdOrCtrl+Shift+L",
		Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
			if cb.OnShowLiveBar != nil {
				cb.OnShowLiveBar()
			}
		},
	}
	winHideItem := &mygo.MenuItem{
		ID:          "win_hide_livebar",
		Label:       c.TrayHideLiveBar,
		Accelerator: "CmdOrCtrl+Shift+L",
		Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
			if cb.OnHideLiveBar != nil {
				cb.OnHideLiveBar()
			}
		},
	}
	winItems := make([]*mygo.MenuItem, 0, 5)
	if liveBarVisible == nil {
		winHideItem.Accelerator = ""
		winItems = append(winItems, winShowItem, winHideItem)
	} else if *liveBarVisible {
		winItems = append(winItems, winHideItem)
	} else {
		winItems = append(winItems, winShowItem)
	}
	winItems = append(winItems,
		&mygo.MenuItem{Type: mygo.MenuItemSeparator},
		&mygo.MenuItem{
			ID:    "win_open_onboarding",
			Label: c.TrayOpenOnboarding,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnOpenOnboarding != nil {
					cb.OnOpenOnboarding()
				}
			},
		},
		&mygo.MenuItem{
			ID:    "win_open_replay",
			Label: c.TrayOpenReplay,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnOpenReplay != nil {
					cb.OnOpenReplay()
				}
			},
		},
	)
	return mygo.NewMenu([]*mygo.MenuItem{
		{
			ID:    "menu_app",
			Label: c.AppTitle,
			Submenu: []*mygo.MenuItem{
				{
					ID:    "app_about",
					Label: c.TrayOpenAbout,
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						if cb.OnOpenAbout != nil {
							cb.OnOpenAbout()
						}
					},
				},
				{Type: mygo.MenuItemSeparator},
				{
					ID:          "app_settings",
					Label:       c.TrayOpenSettings,
					Accelerator: "CmdOrCtrl+,",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						if cb.OnOpenSettings != nil {
							cb.OnOpenSettings()
						}
					},
				},
				{Type: mygo.MenuItemSeparator},
				{Role: mygo.RoleHide},
				{Role: mygo.RoleHideOthers},
				{Role: mygo.RoleUnhide},
				{Type: mygo.MenuItemSeparator},
				{
					ID:          "app_quit",
					Label:       c.TrayQuit,
					Accelerator: "CmdOrCtrl+Q",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						if cb.OnQuit != nil {
							cb.OnQuit()
						}
					},
				},
			},
		},
		{
			ID:    "menu_edit",
			Label: c.MenuEdit,
			Submenu: []*mygo.MenuItem{
				{Role: mygo.RoleUndo},
				{Role: mygo.RoleRedo},
				{Type: mygo.MenuItemSeparator},
				{Role: mygo.RoleCut},
				{Role: mygo.RoleCopy},
				{Role: mygo.RolePaste},
				{Role: mygo.RoleSelectAll},
			},
		},
		{
			ID:      "menu_window",
			Label:   c.MenuWindow,
			Submenu: winItems,
		},
	})
}

func trayTitleForState(st TrayState) string {
	lbl := strings.TrimSpace(st.ExecTaskPhaseLabel)
	if lbl == "" {
		return ""
	}
	return " " + lbl
}

func trayToolTipForState(st TrayState) string {
	c := copyFor(st.Lang)
	v := v070For(st.Lang)
	base := c.TrayTooltip
	if lbl := strings.TrimSpace(st.ExecTaskPhaseLabel); lbl != "" && st.ExecTaskRunning {
		base = lbl
	} else {
		switch {
		case !st.AIConfigured:
			base = v.TrayTooltipAINotSetUp
		case st.Busy:
			base = v.TrayTooltipWorking
		case st.NeedsPermissionAction:
			base = v.TrayTooltipPermsNeeded
		}
	}
	if costSum := strings.TrimSpace(st.SessionCostSummary); costSum != "" {
		return base + " · " + costSum
	}
	return base
}

func buildTrayOptionsWithState(st TrayState, iconPNG []byte, cb TrayCallbacks) mygo.TrayOptions {
	return mygo.TrayOptions{
		ID:             "com.webcasa.divemakeup.tray",
		Icon:           iconPNG,
		IconIsTemplate: true,
		ToolTip:        trayToolTipForState(st),
		Menu:           BuildTrayMenuWithState(st, cb),
	}
}

// SetupTrayWithState initializes the Dive Makeup system tray icon directly with the honest,
// state-aware initial menu and tooltip (eliminating any first-frame legacy dual Show/Hide flicker).
func SetupTrayWithState(st TrayState, cb TrayCallbacks) (*mygo.Tray, error) {
	iconPNG, err := GenerateTrayIconPNG()
	if err != nil {
		return nil, err
	}
	tray, err := mygo.NewTray(buildTrayOptionsWithState(st, iconPNG, cb))
	if err != nil {
		return nil, err
	}
	tray.OnAppearanceChange(func() {
		_ = tray.SetIcon(iconPNG, true)
	})
	return tray, nil
}

// SetupTray initializes the Dive Makeup system tray icon using a Retina 32x32 template PNG and
// registers an OnAppearanceChange handler to re-apply the template icon cleanly when OS theme flips.
func SetupTray(lang Language, cb TrayCallbacks) (*mygo.Tray, error) {
	iconPNG, err := GenerateTrayIconPNG()
	if err != nil {
		return nil, err
	}
	c := copyFor(lang)
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             "com.webcasa.divemakeup.tray",
		Icon:           iconPNG,
		IconIsTemplate: true,
		ToolTip:        c.TrayTooltip,
		Menu:           BuildTrayMenu(lang, cb),
	})
	if err != nil {
		return nil, err
	}
	tray.OnAppearanceChange(func() {
		_ = tray.SetIcon(iconPNG, true)
	})
	return tray, nil
}
