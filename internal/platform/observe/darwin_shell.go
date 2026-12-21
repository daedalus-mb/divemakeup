package observe

import (
	"slices"
	"strings"

	"github.com/web-casa/divemakeup/internal/domain"
)

type darwinWindowEntry struct {
	ident domain.WindowIdentity
	layer int64
}

func normalizeDarwinOwnerKey(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "_", "")
	return s
}

// isDarwinDesktopShellWindow identifies non-interactive macOS desktop shell owners
// (Stage Manager WindowManager, Dock, Wallpaper agent, and Window Server backdrop)
// so foreground primary-window election skips them without removing them from global
// window enumeration, modal detection, or CaptureDisplays masking.
func isDarwinDesktopShellWindow(win domain.WindowIdentity) bool {
	switch normalizeDarwinOwnerKey(win.AppID) {
	case "windowmanager", "com.apple.windowmanager",
		"dock", "com.apple.dock",
		"wallpaper", "wallpaperagent", "com.apple.wallpaper.agent",
		"windowserver", "com.apple.windowserver":
		return true
	default:
		return false
	}
}

// isDarwinMenuBarShellItem identifies thin macOS status-bar shell strips (e.g. "Control Center",
// "Spotlight", "SystemUIServer", "TextInputMenuAgent", or any NSStatusItem at layer 24..25 in the
// top menu bar) so they never masquerade as occluding modals when all user windows are hidden,
// while keeping larger popovers/panels and system dialogs intact.
func isDarwinMenuBarShellItem(e darwinWindowEntry) bool {
	if e.layer < 20 || !e.ident.Bounds.Valid() || e.ident.Bounds.Height > 48 {
		return false
	}
	if e.layer >= 24 && e.layer <= 25 && e.ident.Bounds.Y >= -4 && e.ident.Bounds.Y <= 8 {
		return true
	}
	switch normalizeDarwinOwnerKey(e.ident.AppID) {
	case "controlcenter", "com.apple.controlcenter",
		"systemuiserver", "com.apple.systemuiserver",
		"spotlight", "com.apple.spotlight",
		"textinputmenuagent", "com.apple.textinputmenuagent",
		"siri", "com.apple.siri",
		"notificationcenter", "com.apple.notificationcenterui":
		return true
	default:
		return false
	}
}

func selectDarwinActiveWindow(entries []darwinWindowEntry, excludePIDs []int, secureInput bool) (domain.WindowIdentity, *domain.WindowIdentity) {
	var primaryWin domain.WindowIdentity
	var foundPrimary bool
	var elevatedCandidates []darwinWindowEntry

	for _, e := range entries {
		if slices.Contains(excludePIDs, e.ident.PID) {
			continue
		}
		if e.layer == 0 && !foundPrimary {
			if isDarwinDesktopShellWindow(e.ident) {
				continue
			}
			primaryWin = e.ident
			foundPrimary = true
			break
		}
		// Only consider realistic modal/alert/dialog layers (floating/modal panel 3..25 or SecurityAgent).
		if e.layer >= 3 && e.layer <= 25 && !foundPrimary {
			if isDarwinDesktopShellWindow(e.ident) || isDarwinMenuBarShellItem(e) {
				continue
			}
			elevatedCandidates = append(elevatedCandidates, e)
		}
	}

	var topModal *domain.WindowIdentity
	if foundPrimary {
		for _, c := range elevatedCandidates {
			sameOwner := c.ident.PID == primaryWin.PID
			isSystemPrompt := c.ident.Integrity == domain.IntegrityHigh
			if (sameOwner || isSystemPrompt) && rectsOverlap(c.ident.Bounds, primaryWin.Bounds) {
				m := c.ident
				m.IsModal = true
				topModal = &m
				break
			}
		}
	} else if len(elevatedCandidates) > 0 {
		m := elevatedCandidates[0].ident
		m.IsModal = true
		return m, &m
	}

	if !foundPrimary {
		integrity := domain.IntegrityMedium
		if secureInput {
			integrity = domain.IntegrityHigh
		}
		return domain.WindowIdentity{
			WindowID:      "desktop",
			PID:           0,
			IsSecureInput: secureInput,
			Integrity:     integrity,
		}, nil
	}
	return primaryWin, topModal
}

func rectsOverlap(a, b domain.Rect) bool {
	if !a.Valid() || !b.Valid() {
		return false
	}
	return a.X < b.X+b.Width && b.X < a.X+a.Width && a.Y < b.Y+b.Height && b.Y < a.Y+a.Height
}
