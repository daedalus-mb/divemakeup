package domain

import (
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ErrInvalidOpenURLBrowser indicates that an ActionOpenURL.App value is empty, malformed,
// not in the known-browser allowlist, or unsupported on the target OS.
var ErrInvalidOpenURLBrowser = errors.New("domain: invalid or disallowed open_url browser target")

type browserFamily struct {
	id             string
	darwinApp      string
	darwinBundleID string
	windowsExe     string
	linuxTarget    string
	aliases        []string
	promptPhrases  []string
}

// Note: Distinct release-channel variants (Chrome Canary, Firefox Developer Edition, Firefox Nightly)
// only populate OS targets where they resolve to a distinct bundle/executable (darwin .app bundles
// and distinct Linux binary names), never collapsing onto stable chrome.exe / firefox.exe (Codex P2-5, Pi P2-4).
var knownBrowserFamilies = []browserFamily{
	{
		id:             "safari-tp",
		darwinApp:      "Safari Technology Preview",
		darwinBundleID: "com.apple.SafariTechnologyPreview",
		aliases: []string{
			"safari technology preview", "safaritechnologypreview",
			"com.apple.safaritechnologypreview",
		},
		promptPhrases: []string{"safari technology preview"},
	},
	{
		id:             "safari",
		darwinApp:      "Safari",
		darwinBundleID: "com.apple.Safari",
		aliases: []string{
			"safari", "com.apple.safari", "safari浏览器", "苹果浏览器", "苹果自带浏览器",
		},
		promptPhrases: []string{"safari浏览器", "苹果自带浏览器", "苹果浏览器", "safari"},
	},
	{
		id:             "chrome-canary",
		darwinApp:      "Google Chrome Canary",
		darwinBundleID: "com.google.Chrome.canary",
		aliases: []string{
			"google chrome canary", "chrome canary", "com.google.chrome.canary",
		},
		promptPhrases: []string{"google chrome canary", "chrome canary"},
	},
	{
		id:             "chrome",
		darwinApp:      "Google Chrome",
		darwinBundleID: "com.google.Chrome",
		windowsExe:     "chrome.exe",
		linuxTarget:    "google-chrome",
		aliases: []string{
			"chrome", "google chrome", "google-chrome", "google-chrome-stable",
			"com.google.chrome", "谷歌浏览器", "chrome浏览器", "google浏览器",
		},
		promptPhrases: []string{
			"google chrome", "google-chrome", "谷歌浏览器", "chrome浏览器", "google浏览器", "chrome",
		},
	},
	{
		id:             "chromium",
		darwinApp:      "Chromium",
		darwinBundleID: "org.chromium.Chromium",
		windowsExe:     "chromium.exe",
		linuxTarget:    "chromium",
		aliases: []string{
			"chromium", "chromium-browser", "chromium browser",
			"org.chromium.chromium", "chromium浏览器",
		},
		promptPhrases: []string{"chromium-browser", "chromium browser", "chromium浏览器", "chromium"},
	},
	{
		id:             "brave",
		darwinApp:      "Brave Browser",
		darwinBundleID: "com.brave.Browser",
		windowsExe:     "brave.exe",
		linuxTarget:    "brave-browser",
		aliases: []string{
			"brave", "brave browser", "brave-browser", "com.brave.browser", "brave浏览器",
		},
		promptPhrases: []string{"brave browser", "brave-browser", "brave浏览器", "brave"},
	},
	{
		id:             "edge",
		darwinApp:      "Microsoft Edge",
		darwinBundleID: "com.microsoft.edgemac",
		windowsExe:     "msedge.exe",
		linuxTarget:    "microsoft-edge",
		aliases: []string{
			"edge", "microsoft edge", "microsoft-edge", "microsoft-edge-stable",
			"msedge", "com.microsoft.edgemac", "com.microsoft.edge",
			"edge浏览器", "微软浏览器", "微软edge",
		},
		promptPhrases: []string{
			"microsoft edge", "microsoft-edge", "msedge", "edge浏览器", "微软浏览器", "微软edge", "edge",
		},
	},
	{
		id:             "firefox-dev",
		darwinApp:      "Firefox Developer Edition",
		darwinBundleID: "org.mozilla.firefoxdeveloperedition",
		aliases: []string{
			"firefox developer edition", "org.mozilla.firefoxdeveloperedition",
		},
		promptPhrases: []string{"firefox developer edition"},
	},
	{
		id:             "firefox-nightly",
		darwinApp:      "Firefox Nightly",
		darwinBundleID: "org.mozilla.nightly",
		aliases: []string{
			"firefox nightly", "org.mozilla.nightly",
		},
		promptPhrases: []string{"firefox nightly"},
	},
	{
		id:             "firefox",
		darwinApp:      "Firefox",
		darwinBundleID: "org.mozilla.firefox",
		windowsExe:     "firefox.exe",
		linuxTarget:    "firefox",
		aliases: []string{
			"firefox", "mozilla firefox", "firefox-esr", "firefox-bin",
			"org.mozilla.firefox", "火狐", "火狐浏览器", "firefox浏览器",
		},
		promptPhrases: []string{
			"mozilla firefox", "firefox-esr", "火狐浏览器", "firefox浏览器", "firefox", "火狐",
		},
	},
	{
		id:             "arc",
		darwinApp:      "Arc",
		darwinBundleID: "company.thebrowser.Browser",
		windowsExe:     "Arc.exe",
		aliases: []string{
			"arc", "arc browser", "company.thebrowser.browser", "arc浏览器",
		},
		promptPhrases: []string{"arc browser", "arc浏览器", "arc"},
	},
	{
		id:             "zen",
		darwinApp:      "Zen",
		darwinBundleID: "app.zen-browser.zen",
		windowsExe:     "zen.exe",
		linuxTarget:    "zen",
		aliases: []string{
			"zen", "zen browser", "zen-browser", "app.zen-browser.zen", "zen浏览器",
		},
		promptPhrases: []string{"zen browser", "zen-browser", "zen浏览器", "zen"},
	},
	{
		id:             "vivaldi",
		darwinApp:      "Vivaldi",
		darwinBundleID: "com.vivaldi.Vivaldi",
		windowsExe:     "vivaldi.exe",
		linuxTarget:    "vivaldi",
		aliases: []string{
			"vivaldi", "vivaldi-stable", "vivaldi-bin", "com.vivaldi.vivaldi", "vivaldi浏览器",
		},
		promptPhrases: []string{"vivaldi浏览器", "vivaldi"},
	},
	{
		id:             "opera",
		darwinApp:      "Opera",
		darwinBundleID: "com.operasoftware.Opera",
		windowsExe:     "opera.exe",
		linuxTarget:    "opera",
		aliases: []string{
			"opera", "opera gx", "opera browser", "com.operasoftware.opera", "opera浏览器",
		},
		promptPhrases: []string{"opera gx", "opera browser", "opera浏览器", "opera"},
	},
	{
		id:             "orion",
		darwinApp:      "Orion",
		darwinBundleID: "com.kagi.kagimacos",
		aliases: []string{
			"orion", "orion browser", "com.kagi.kagimacos",
		},
		promptPhrases: []string{"orion browser", "orion"},
	},
	{
		id:             "duckduckgo",
		darwinApp:      "DuckDuckGo",
		darwinBundleID: "com.duckduckgo.macos.browser",
		windowsExe:     "DuckDuckGo.exe",
		aliases: []string{
			"duckduckgo", "duckduckgo browser", "com.duckduckgo.macos.browser",
		},
		promptPhrases: []string{"duckduckgo browser", "duckduckgo"},
	},
	{
		id:          "epiphany",
		linuxTarget: "epiphany",
		aliases: []string{
			"epiphany", "epiphany-browser", "gnome web", "org.gnome.epiphany",
		},
		promptPhrases: []string{"epiphany-browser", "gnome web", "epiphany"},
	},
	{
		id:             "librewolf",
		darwinApp:      "LibreWolf",
		darwinBundleID: "org.mozilla.librewolf",
		windowsExe:     "librewolf.exe",
		linuxTarget:    "librewolf",
		aliases: []string{
			"librewolf", "org.mozilla.librewolf", "io.gitlab.librewolf-community",
		},
		promptPhrases: []string{"librewolf"},
	},
	{
		id:             "waterfox",
		darwinApp:      "Waterfox",
		darwinBundleID: "net.waterfox.waterfox",
		windowsExe:     "waterfox.exe",
		linuxTarget:    "waterfox",
		aliases: []string{
			"waterfox", "net.waterfox.waterfox",
		},
		promptPhrases: []string{"waterfox"},
	},
	{
		id:             "floorp",
		darwinApp:      "Floorp",
		darwinBundleID: "org.mozilla.floorp",
		windowsExe:     "floorp.exe",
		linuxTarget:    "floorp",
		aliases: []string{
			"floorp", "org.mozilla.floorp", "one.ablaze.floorp",
		},
		promptPhrases: []string{"floorp"},
	},
	{
		id:             "mullvad",
		darwinApp:      "Mullvad Browser",
		darwinBundleID: "net.mullvad.mullvadbrowser",
		windowsExe:     "mullvadbrowser.exe",
		linuxTarget:    "mullvad-browser",
		aliases: []string{
			"mullvad browser", "mullvad-browser", "mullvadbrowser", "net.mullvad.mullvadbrowser",
		},
		promptPhrases: []string{"mullvad browser", "mullvad-browser"},
	},
	{
		id:             "ladybird",
		darwinApp:      "Ladybird",
		darwinBundleID: "org.ladybird.Ladybird",
		linuxTarget:    "ladybird",
		aliases: []string{
			"ladybird", "org.ladybird.ladybird",
		},
		promptPhrases: []string{"ladybird"},
	},
}

func effectiveGOOS(goos string) string {
	g := strings.ToLower(strings.TrimSpace(goos))
	if g == "" {
		return runtime.GOOS
	}
	return g
}

func (f browserFamily) canonicalForOS(goos string) (string, bool) {
	switch effectiveGOOS(goos) {
	case "darwin":
		return f.darwinApp, f.darwinApp != ""
	case "windows":
		return f.windowsExe, f.windowsExe != ""
	case "linux":
		return f.linuxTarget, f.linuxTarget != ""
	default:
		return "", false
	}
}

func normalizeBrowserLookupKey(raw string) string {
	s := strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(raw)), " "))
	for _, suf := range []string{".desktop", ".app", ".exe"} {
		if strings.HasSuffix(s, suf) {
			s = strings.TrimSpace(strings.TrimSuffix(s, suf))
			break
		}
	}
	return s
}

func lookupBrowserFamily(raw string) (*browserFamily, bool) {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(trimmed), "untrusted:") {
		return nil, false
	}
	key := normalizeBrowserLookupKey(trimmed)
	if key == "" {
		return nil, false
	}
	keySpace := strings.ReplaceAll(strings.ReplaceAll(key, "_", " "), "-", " ")
	keySpace = strings.Join(strings.Fields(keySpace), " ")
	for i := range knownBrowserFamilies {
		fam := &knownBrowserFamilies[i]
		for _, al := range fam.aliases {
			if key == al {
				return fam, true
			}
			if !strings.Contains(al, ".") && keySpace == strings.ReplaceAll(al, "-", " ") {
				return fam, true
			}
		}
	}
	return nil, false
}

// ValidateOpenURLBrowserTarget validates and canonicalizes an ActionOpenURL target browser
// against both ValidateOpenAppTarget (blocking flags, paths, shell metacharacters, and admin/shell
// binaries) and the strict known-browser allowlist for the target OS.
func ValidateOpenURLBrowserTarget(raw string, goos string) (string, error) {
	clean, highRisk, err := ValidateOpenAppTarget(raw)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidOpenURLBrowser, err)
	}
	if highRisk {
		return "", fmt.Errorf("%w: shell or admin binary %q is forbidden for open_url", ErrInvalidOpenURLBrowser, clean)
	}
	fam, ok := lookupBrowserFamily(clean)
	if !ok {
		return "", fmt.Errorf("%w: %q is not a recognized web browser", ErrInvalidOpenURLBrowser, clean)
	}
	canon, supported := fam.canonicalForOS(goos)
	if !supported {
		return "", fmt.Errorf("%w: browser %q is not supported on %s", ErrInvalidOpenURLBrowser, clean, effectiveGOOS(goos))
	}
	return canon, nil
}

// DarwinBrowserBundleID returns the authoritative macOS CFBundleIdentifier for a recognized browser.
func DarwinBrowserBundleID(raw string) (string, bool) {
	fam, ok := lookupBrowserFamily(raw)
	if !ok || fam.darwinBundleID == "" {
		return "", false
	}
	return fam.darwinBundleID, true
}

// SameBrowserFamily reports whether two app/bundle/exe identifiers refer to the exact same browser family.
func SameBrowserFamily(a, b string) bool {
	fa, okA := lookupBrowserFamily(a)
	fb, okB := lookupBrowserFamily(b)
	return okA && okB && fa.id == fb.id
}

// CanonicalBrowserForAppID resolves a window AppID/BundleID string to a canonical browser target
// on goos, returning ("", false) for desktop shells, Wayland portal compositors, untrusted paths,
// and non-browsers.
func CanonicalBrowserForAppID(appID string, goos string) (string, bool) {
	s := strings.TrimSpace(appID)
	if s == "" || strings.HasPrefix(strings.ToLower(s), "untrusted:") {
		return "", false
	}
	lower := strings.ToLower(s)
	switch lower {
	case "desktop", "x11-desktop", "wayland-compositor", "wayland-desktop",
		"vm.full_auto.capture", "com.apple.loginwindow", "loginwindow":
		return "", false
	}
	fam, ok := lookupBrowserFamily(s)
	if !ok {
		return "", false
	}
	return fam.canonicalForOS(goos)
}

// CanonicalBrowserForWindow resolves a live WindowIdentity to a canonical browser target on goos.
// When BundleID (populated from trusted system install roots) is non-empty, it takes precedence over
// AppID and rejects untrusted markers ("untrusted:<base>") without falling back to spoofable AppIDs.
func CanonicalBrowserForWindow(win WindowIdentity, goos string) (string, bool) {
	if win.PID <= 0 || IsOSLockscreenWindow(win) {
		return "", false
	}
	switch strings.ToLower(strings.TrimSpace(win.WindowID)) {
	case "", "desktop", "x11-desktop", "wayland-desktop":
		return "", false
	}
	if bid := strings.TrimSpace(win.BundleID); bid != "" {
		return CanonicalBrowserForAppID(bid, goos)
	}
	return CanonicalBrowserForAppID(win.AppID, goos)
}

// PromptBrowserIntent summarizes affirmative, negated, and ambiguous browser mentions in a user prompt.
type PromptBrowserIntent struct {
	Affirmative     string
	NegatedFamilies []string
	Ambiguous       bool
}

// Blocked reports whether default foreground / last-opened browser inheritance must be suppressed
// because the prompt contains explicit browser negation or multi-browser ambiguity without an affirmative target.
func (p PromptBrowserIntent) Blocked() bool {
	return p.Affirmative == "" && (p.Ambiguous || len(p.NegatedFamilies) > 0)
}

// IsNegated reports whether raw matches a browser family explicitly negated in the prompt.
func (p PromptBrowserIntent) IsNegated(raw string) bool {
	if len(p.NegatedFamilies) == 0 {
		return false
	}
	fam, ok := lookupBrowserFamily(raw)
	if !ok {
		return false
	}
	return slices.Contains(p.NegatedFamilies, fam.id)
}

var promptURLStripRe = regexp.MustCompile(`(?i)\bhttps?://[^\s"'<>“”‘’` + "`" + `]+`)

func isContractionApostrophe(runes []rune, idx int) bool {
	if runes[idx] != '\'' && runes[idx] != '’' {
		return false
	}
	return idx > 0 && idx+1 < len(runes) && unicode.IsLetter(runes[idx-1]) && unicode.IsLetter(runes[idx+1])
}

func closingQuoteFor(open rune) rune {
	switch open {
	case '“':
		return '”'
	case '‘':
		return '’'
	default:
		return open
	}
}

func maskQuotedAndURLSpans(s string) string {
	noURL := promptURLStripRe.ReplaceAllString(s, " ")
	runes := []rune(noURL)
	out := append([]rune(nil), runes...)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r != '"' && r != '\'' && r != '`' && r != '“' && r != '‘' {
			continue
		}
		if isContractionApostrophe(runes, i) {
			continue
		}
		wantClose := closingQuoteFor(r)
		closeIdx := -1
		for j := i + 1; j < len(runes); j++ {
			if runes[j] == wantClose && !isContractionApostrophe(runes, j) {
				closeIdx = j
				break
			}
		}
		if closeIdx > i {
			for k := i; k <= closeIdx; k++ {
				out[k] = ' '
			}
			i = closeIdx
		}
	}
	return string(out)
}

func isASCIIWordRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.'
}

func cutAfterLastClauseDelimiter(s string) string {
	lastEnd := 0
	for idx, r := range s {
		switch r {
		case '，', ',', '。', '；', ';', '！', '!', '？', '?', '\n':
			lastEnd = idx + utf8.RuneLen(r)
		}
	}
	return strings.TrimSpace(s[lastEnd:])
}

func tailRunes(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[len(runes)-maxRunes:])
}

func hasBrowserNegationPrefix(prefixLower string) bool {
	clause := cutAfterLastClauseDelimiter(strings.TrimRightFunc(prefixLower, unicode.IsSpace))
	if clause == "" {
		return false
	}
	nearZH := tailRunes(clause, 14)
	zhCues := []string{
		"不要使用", "不要用", "不要在", "不要打开", "不要启动", "不要",
		"别使用", "别用", "别在", "别打开", "别启动", "别",
		"不用", "禁止用", "禁止使用", "禁止", "不是用", "不是在", "不是", "除了", "勿用", "勿",
	}
	for _, cue := range zhCues {
		if strings.HasSuffix(nearZH, cue) || strings.Contains(nearZH, cue) {
			return true
		}
	}
	enCues := []string{
		"do not use", "don't use", "dont use",
		"do not open", "don't open", "dont open",
		"do not launch", "don't launch", "dont launch",
		"never use", "never open", "never launch", "never in", "never with",
		"avoid using", "avoid opening", "stop using",
		"not in", "not with", "not using",
		"instead of", "other than", "rather than",
		"not", "never", "without", "except", "avoid",
	}
	for _, cue := range enCues {
		if clause == cue || strings.HasSuffix(clause, " "+cue) {
			return true
		}
	}
	return false
}

func hasExplicitSwitchPrefix(prefixLower, suffixLower string) bool {
	clause := cutAfterLastClauseDelimiter(strings.TrimRightFunc(prefixLower, unicode.IsSpace))
	zhSwitch := []string{"改用", "换成", "换用", "切到", "切换到", "改在", "改成用", "改成"}
	for _, cue := range zhSwitch {
		if strings.HasSuffix(clause, cue) {
			return true
		}
	}
	enSwitch := []string{"switch to", "instead use", "change to"}
	for _, cue := range enSwitch {
		if clause == cue || strings.HasSuffix(clause, " "+cue) {
			return true
		}
	}
	if (clause == "use" || strings.HasSuffix(clause, " use")) &&
		strings.HasPrefix(strings.TrimLeftFunc(suffixLower, unicode.IsSpace), "instead") {
		for _, r := range strings.TrimPrefix(strings.TrimLeftFunc(suffixLower, unicode.IsSpace), "instead") {
			return !isASCIIWordRune(r)
		}
		return true
	}
	return false
}

type phraseSpan struct {
	start    int
	end      int
	familyID string
	canon    string
}

// AnalyzePromptBrowserIntent scans a task prompt (after stripping URLs and quoted text) for
// affirmative, negated, and switch-override browser mentions on goos.
func AnalyzePromptBrowserIntent(prompt string, goos string) PromptBrowserIntent {
	cleaned := maskQuotedAndURLSpans(prompt)
	if strings.TrimSpace(cleaned) == "" {
		return PromptBrowserIntent{}
	}
	lower := strings.ToLower(cleaned)

	var spans []phraseSpan
	overlaps := func(start, end int) bool {
		for _, sp := range spans {
			if start < sp.end && end > sp.start {
				return true
			}
		}
		return false
	}

	for i := range knownBrowserFamilies {
		fam := &knownBrowserFamilies[i]
		canon, supported := fam.canonicalForOS(goos)
		if !supported {
			continue
		}
		for _, ph := range fam.promptPhrases {
			searchFrom := 0
			for searchFrom < len(lower) {
				idx := strings.Index(lower[searchFrom:], ph)
				if idx < 0 {
					break
				}
				absStart := searchFrom + idx
				absEnd := absStart + len(ph)
				searchFrom = absStart + 1

				if overlaps(absStart, absEnd) {
					continue
				}
				firstR, _ := utf8.DecodeRuneInString(ph)
				lastR, _ := utf8.DecodeLastRuneInString(ph)
				if firstR < 128 && absStart > 0 {
					prevR, prevW := utf8.DecodeLastRuneInString(lower[:absStart])
					if prevR == '.' {
						if absStart-prevW > 0 {
							prevPrevR, _ := utf8.DecodeLastRuneInString(lower[:absStart-prevW])
							if isASCIIWordRune(prevPrevR) {
								continue
							}
						}
					} else if isASCIIWordRune(prevR) {
						continue
					}
				}
				if lastR < 128 && absEnd < len(lower) {
					nextR, nextW := utf8.DecodeRuneInString(lower[absEnd:])
					if nextR == '.' {
						if absEnd+nextW < len(lower) {
							nextNextR, _ := utf8.DecodeRuneInString(lower[absEnd+nextW:])
							if isASCIIWordRune(nextNextR) {
								continue
							}
						}
					} else if isASCIIWordRune(nextR) {
						continue
					}
				}
				spans = append(spans, phraseSpan{
					start:    absStart,
					end:      absEnd,
					familyID: fam.id,
					canon:    canon,
				})
			}
		}
	}

	if len(spans) == 0 {
		return PromptBrowserIntent{}
	}

	slices.SortFunc(spans, func(a, b phraseSpan) int {
		return a.start - b.start
	})

	affirmativeOrder := make([]string, 0, 2)
	affirmativeCanon := make(map[string]string, 2)
	negatedOrder := make([]string, 0, 2)
	negatedSet := make(map[string]bool, 2)
	switchOrder := make([]string, 0, 1)
	switchCanon := make(map[string]string, 1)

	prevSpanEnd := 0
	for _, sp := range spans {
		prefix := lower[prevSpanEnd:sp.start]
		prevSpanEnd = sp.end
		suffix := lower[sp.end:]
		if hasExplicitSwitchPrefix(prefix, suffix) {
			if _, seen := switchCanon[sp.familyID]; !seen {
				switchOrder = append(switchOrder, sp.familyID)
				switchCanon[sp.familyID] = sp.canon
			}
			if _, seen := affirmativeCanon[sp.familyID]; !seen {
				affirmativeOrder = append(affirmativeOrder, sp.familyID)
				affirmativeCanon[sp.familyID] = sp.canon
			}
			continue
		}
		if hasBrowserNegationPrefix(prefix) {
			if !negatedSet[sp.familyID] {
				negatedSet[sp.familyID] = true
				negatedOrder = append(negatedOrder, sp.familyID)
			}
			continue
		}
		if _, seen := affirmativeCanon[sp.familyID]; !seen {
			affirmativeOrder = append(affirmativeOrder, sp.familyID)
			affirmativeCanon[sp.familyID] = sp.canon
		}
	}

	// Filter out any family that was negated in the same prompt.
	validSwitch := make([]string, 0, len(switchOrder))
	for _, id := range switchOrder {
		if !negatedSet[id] {
			validSwitch = append(validSwitch, id)
		}
	}
	if len(validSwitch) == 1 {
		return PromptBrowserIntent{
			Affirmative:     switchCanon[validSwitch[0]],
			NegatedFamilies: negatedOrder,
		}
	}
	if len(validSwitch) > 1 {
		return PromptBrowserIntent{
			NegatedFamilies: negatedOrder,
			Ambiguous:       true,
		}
	}

	filtered := make([]string, 0, len(affirmativeOrder))
	for _, id := range affirmativeOrder {
		if !negatedSet[id] {
			filtered = append(filtered, id)
		}
	}
	if len(filtered) == 1 {
		return PromptBrowserIntent{
			Affirmative:     affirmativeCanon[filtered[0]],
			NegatedFamilies: negatedOrder,
		}
	}
	if len(filtered) > 1 {
		return PromptBrowserIntent{
			NegatedFamilies: negatedOrder,
			Ambiguous:       true,
		}
	}
	return PromptBrowserIntent{
		NegatedFamilies: negatedOrder,
	}
}

// MatchAffirmativeBrowserClause returns (canonical, blockedByNegationOrAmbiguity) for a task prompt.
func MatchAffirmativeBrowserClause(prompt string, goos string) (canonical string, blockedByNegationOrAmbiguity bool) {
	intent := AnalyzePromptBrowserIntent(prompt, goos)
	return intent.Affirmative, intent.Blocked()
}
