package observe

import (
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	darwinMaxInfoPlistBytes = 64 * 1024
	maxProcIdentityEntries  = 512
)

type procIdentityKey struct {
	pid       int
	startNano int64
}

// procIdentityCache caches process bundle IDs (read from XML Info.plist under trusted system
// roots, not code-signature verified) / executable basenames keyed by (pid, ProcessStartUnixNano)
// so Info.plist and /proc/<pid>/exe are read at most once per live process instance without
// PID-reuse staleness.
type procIdentityCache struct {
	mu      sync.Mutex
	entries map[procIdentityKey]string
	order   []procIdentityKey
}

func (c *procIdentityCache) getOrLoad(pid int, startNano int64, load func() string) string {
	if pid <= 0 {
		return ""
	}
	if startNano <= 0 {
		return load()
	}
	key := procIdentityKey{pid: pid, startNano: startNano}
	c.mu.Lock()
	if val, ok := c.entries[key]; ok {
		c.mu.Unlock()
		return val
	}
	c.mu.Unlock()

	val := load()

	c.mu.Lock()
	if c.entries == nil {
		c.entries = make(map[procIdentityKey]string, 64)
	}
	if _, exists := c.entries[key]; !exists {
		for len(c.entries) >= maxProcIdentityEntries && len(c.order) > 0 {
			oldest := c.order[0]
			c.order = c.order[1:]
			delete(c.entries, oldest)
		}
		c.entries[key] = val
		c.order = append(c.order, key)
	}
	c.mu.Unlock()
	return val
}

var (
	globalDarwinBundleCache procIdentityCache
	globalLinuxProcExeCache procIdentityCache
)

var defaultDarwinTrustedAppRoots = []string{
	"/Applications/",
	"/System/Applications/",
	"/System/Library/CoreServices/",
	"/System/Volumes/Preboot/Cryptexes/App/System/Applications/",
	"/Library/Apple/",
}

// resolveDarwinBundleIDFromExecPath resolves a macOS CFBundleIdentifier from an executable path
// returned by proc_pidpath against defaultDarwinTrustedAppRoots. It reads Info.plist XML directly
// (no code-signature verification); bundles outside trustedRoots return "untrusted:<stem>" so
// callers reject them without falling back to spoofable AppIDs.
func resolveDarwinBundleIDFromExecPath(execPath string) string {
	return resolveDarwinBundleIDFromExecPathWithRoots(execPath, defaultDarwinTrustedAppRoots)
}

// resolveDarwinBundleIDFromExecPathWithRoots resolves a macOS CFBundleIdentifier from execPath
// when the ".app" bundle resides under one of trustedRoots. When execPath contains
// ".app/Contents/MacOS/" outside trustedRoots, it returns "untrusted:<stem>". Inside a trusted
// root, it reads "<BundleDir>/Contents/Info.plist" only if it is a regular file <= 64 KiB and
// parses the top-level XML CFBundleIdentifier string (not code-signature verified); binary plists
// or unreadable plists fall back cleanly to the ".app" directory stem.
func resolveDarwinBundleIDFromExecPathWithRoots(execPath string, trustedRoots []string) string {
	s := strings.TrimSpace(filepath.ToSlash(execPath))
	if s == "" {
		return ""
	}
	s = path.Clean(s)
	const marker = ".app/Contents/MacOS/"
	idx := strings.LastIndex(s, marker)
	if idx < 0 {
		return ""
	}
	bundleDir := s[:idx+len(".app")]
	stem := strings.TrimSuffix(path.Base(bundleDir), ".app")
	if stem == "." || stem == "/" {
		stem = ""
	}
	trusted := false
	for _, root := range trustedRoots {
		normRoot := strings.TrimSpace(filepath.ToSlash(root))
		if normRoot == "" {
			continue
		}
		normRoot = path.Clean(normRoot)
		if !strings.HasSuffix(normRoot, "/") {
			normRoot += "/"
		}
		if strings.HasPrefix(bundleDir, normRoot) {
			trusted = true
			break
		}
	}
	if !trusted {
		if stem == "" {
			return "untrusted:unknown"
		}
		return "untrusted:" + stem
	}
	plistPath := filepath.Join(filepath.FromSlash(bundleDir), "Contents", "Info.plist")
	fi, err := os.Lstat(plistPath)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() <= 0 || fi.Size() > darwinMaxInfoPlistBytes {
		return stem
	}
	f, err := os.Open(plistPath)
	if err != nil {
		return stem
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, darwinMaxInfoPlistBytes+1))
	if err != nil || len(data) == 0 || len(data) > darwinMaxInfoPlistBytes {
		return stem
	}
	if bid := parseInfoPlistBundleID(data); bid != "" {
		return bid
	}
	return stem
}

// parseInfoPlistBundleID extracts the top-level <key>CFBundleIdentifier</key><string>...</string>
// entry from an XML Apple property list without spawning external tools or allocating unbounded DOMs.
func parseInfoPlistBundleID(data []byte) string {
	if len(data) == 0 || bytes.HasPrefix(data, []byte("bplist")) {
		return ""
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	dictDepth := 0
	expectBundleID := false
	for {
		tok, err := dec.Token()
		if err != nil {
			return ""
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "dict":
				dictDepth++
				if dictDepth > 1 {
					expectBundleID = false
				}
			case "key":
				if dictDepth == 1 {
					var k string
					if err := dec.DecodeElement(&k, &t); err != nil {
						return ""
					}
					expectBundleID = strings.TrimSpace(k) == "CFBundleIdentifier"
				}
			case "string":
				if dictDepth == 1 && expectBundleID {
					var v string
					if err := dec.DecodeElement(&v, &t); err != nil {
						return ""
					}
					return strings.TrimSpace(v)
				}
				if dictDepth == 1 {
					expectBundleID = false
				}
			default:
				if dictDepth == 1 && t.Name.Local != "plist" {
					expectBundleID = false
				}
			}
		case xml.EndElement:
			if t.Name.Local == "dict" && dictDepth > 0 {
				dictDepth--
			}
		}
	}
}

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

func isDarwinDesktopShellKey(raw string) bool {
	switch normalizeDarwinOwnerKey(raw) {
	case "windowmanager", "com.apple.windowmanager",
		"dock", "com.apple.dock",
		"wallpaper", "wallpaperagent", "com.apple.wallpaper.agent",
		"windowserver", "com.apple.windowserver":
		return true
	default:
		return false
	}
}

// isDarwinDesktopShellWindow identifies non-interactive macOS desktop shell owners
// (Stage Manager WindowManager, Dock, Wallpaper agent, and Window Server backdrop)
// so foreground primary-window election skips them without removing them from global
// window enumeration, modal detection, or CaptureDisplays masking.
func isDarwinDesktopShellWindow(win domain.WindowIdentity) bool {
	return isDarwinDesktopShellKey(win.BundleID) || isDarwinDesktopShellKey(win.AppID)
}

func isDarwinMenuBarShellKey(raw string) bool {
	switch normalizeDarwinOwnerKey(raw) {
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
	return isDarwinMenuBarShellKey(e.ident.BundleID) || isDarwinMenuBarShellKey(e.ident.AppID)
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
