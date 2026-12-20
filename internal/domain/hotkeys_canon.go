package domain

import (
	"errors"
	"runtime"
	"slices"
	"strings"
)

// ErrMalformedKeyCombo is returned when a "+"-joined key combo contains empty/malformed segments.
var ErrMalformedKeyCombo = errors.New("domain: malformed key combination")

var canonicalKeyAliases = map[string]string{
	"command":  "cmd",
	"super":    "cmd",
	"meta":     "cmd",
	"control":  "ctrl",
	"ctl":      "ctrl",
	"option":   "alt",
	"opt":      "alt",
	"return":   "enter",
	"ret":      "enter",
	"kp_enter": "enter",
	"↵":        "enter",
	"esc":      "escape",
	"del":      "delete",
}

var canonicalLowerKeys = map[string]bool{
	"cmd": true, "ctrl": true, "alt": true, "shift": true, "win": true,
	"enter": true, "escape": true, "delete": true, "backspace": true,
	"tab": true, "space": true, "capslock": true,
	"home": true, "end": true, "pageup": true, "pagedown": true,
	"left": true, "right": true, "up": true, "down": true,
	"f1": true, "f2": true, "f3": true, "f4": true, "f5": true, "f6": true,
	"f7": true, "f8": true, "f9": true, "f10": true, "f11": true, "f12": true,
}

var knownActionKeyTokens = map[string]bool{
	// Standard modifiers
	"cmd": true, "ctrl": true, "alt": true, "shift": true,
	"super": true, "meta": true, "win": true,
	"opt": true, "option": true, "control": true, "command": true,
	// Navigation, editing, and named punctuation keys
	"enter": true, "return": true, "tab": true, "space": true,
	"esc": true, "escape": true, "backspace": true, "delete": true, "del": true,
	"insert": true, "home": true, "end": true,
	"pageup": true, "pagedown": true, "pgup": true, "pgdn": true,
	"up": true, "down": true, "left": true, "right": true,
	"capslock": true, "printscreen": true, "pause": true, "menu": true,
	"plus": true, "minus": true, "comma": true, "period": true,
	"slash": true, "backslash": true, "semicolon": true, "quote": true,
	"backtick": true, "bracketleft": true, "bracketright": true, "equal": true,
}

// IsKnownActionKeyToken reports whether tok is strictly in the safe allowlist of
// standard modifiers, single ASCII letters/digits (a-z, 0-9), function keys (f1-f24),
// or recognized navigation/editing/punctuation key names. Arbitrary ASCII words are rejected
// so UI visual badges never echo plaintext secrets.
func IsKnownActionKeyToken(tok string) bool {
	if tok == "" {
		return false
	}
	t := strings.ToLower(tok)
	if len(t) == 1 {
		c := t[0]
		return (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
	}
	if knownActionKeyTokens[t] {
		return true
	}
	if t[0] == 'f' && (len(t) == 2 || len(t) == 3) {
		if t[1] < '1' || t[1] > '9' {
			return false
		}
		n := int(t[1] - '0')
		if len(t) == 3 {
			if t[2] < '0' || t[2] > '9' {
				return false
			}
			n = n*10 + int(t[2]-'0')
		}
		return n >= 1 && n <= 24
	}
	return false
}

var canonicalModOrder = map[string]int{
	"cmd":          1,
	"metaleft":     1,
	"metaright":    1,
	"lcmd":         1,
	"rcmd":         1,
	"ctrl":         2,
	"controlleft":  2,
	"controlright": 2,
	"lctrl":        2,
	"rctrl":        2,
	"alt":          3,
	"altleft":      3,
	"altright":     3,
	"lalt":         3,
	"ralt":         3,
	"shift":        4,
	"shiftleft":    4,
	"shiftright":   4,
	"lshift":       4,
	"rshift":       4,
	"win":          5,
}

// CanonicalizeActionKeys splits "+"-joined key combos (e.g. "primary+x", "shift+enter"),
// resolves platform-independent "primary" / "cmdorctrl" aliases against goos ("cmd" on darwin,
// "ctrl" on windows/linux), normalizes standard aliases and single-letter/function keys,
// preserves exact casing for side-specific HID key tokens (e.g. "ControlLeft", "ShiftLeft"),
// deduplicates modifiers in deterministic order before primary keys, and returns the canonical
// key slice seen by policy, ledger, and executor.
func CanonicalizeActionKeys(keys []string, goos string) []string {
	if len(keys) == 0 {
		return nil
	}
	if strings.TrimSpace(goos) == "" {
		goos = runtime.GOOS
	}
	isDarwin := strings.EqualFold(strings.TrimSpace(goos), "darwin")
	primaryMod := "ctrl"
	if isDarwin {
		primaryMod = "cmd"
	}

	// macOS Tab-cycling rule (v0.5.3): "primary+tab" / "primary+shift+tab" means in-app tab
	// cycling (Ctrl+Tab on macOS), NEVER macOS App Switcher (Cmd+Tab). Explicit "cmd+tab" is
	// preserved verbatim so policy can classify/approve app switching separately.
	hasTabPrimary := false
	if isDarwin {
		for _, raw := range keys {
			for _, tok := range strings.Split(raw, "+") {
				t := strings.ToLower(strings.TrimSpace(tok))
				if alias, ok := canonicalKeyAliases[t]; ok {
					t = alias
				}
				if t == "tab" {
					hasTabPrimary = true
				}
			}
		}
	}
	if isDarwin && hasTabPrimary {
		primaryMod = "ctrl"
	}

	type modItem struct {
		lower string
		token string
		order int
	}
	var mods []modItem
	seenMod := make(map[string]struct{}, 4)
	var primaries []string
	seenPrimary := make(map[string]struct{}, 4)

	for _, raw := range keys {
		for _, tok := range strings.Split(raw, "+") {
			trimmed := strings.TrimSpace(tok)
			if trimmed == "" {
				continue
			}
			lower := strings.ToLower(trimmed)
			outTok := trimmed
			if lower == "primary" || lower == "cmdorctrl" {
				lower = primaryMod
				outTok = primaryMod
			} else if alias, ok := canonicalKeyAliases[lower]; ok {
				lower = alias
				outTok = alias
			} else if canonicalLowerKeys[lower] || (len(lower) == 1 && ((lower[0] >= 'a' && lower[0] <= 'z') || (lower[0] >= '0' && lower[0] <= '9'))) {
				outTok = lower
			}
			if order, isMod := canonicalModOrder[lower]; isMod {
				if _, dup := seenMod[lower]; !dup {
					seenMod[lower] = struct{}{}
					mods = append(mods, modItem{lower: lower, token: outTok, order: order})
				}
			} else {
				if _, dup := seenPrimary[lower]; !dup {
					seenPrimary[lower] = struct{}{}
					primaries = append(primaries, outTok)
				}
			}
		}
	}

	slices.SortFunc(mods, func(a, b modItem) int {
		if a.order < b.order {
			return -1
		}
		if a.order > b.order {
			return 1
		}
		return strings.Compare(a.lower, b.lower)
	})

	out := make([]string, 0, len(mods)+len(primaries))
	for _, m := range mods {
		out = append(out, m.token)
	}
	out = append(out, primaries...)
	return out
}

// CanonicalizeActionKeysStrict validates that no "+"-joined key token contains empty segments
// (e.g. "+", "cmd+", "+c", "cmd++c") before returning CanonicalizeActionKeys (Pi Shard 1 P2-4).
func CanonicalizeActionKeysStrict(keys []string, goos string) ([]string, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	for _, raw := range keys {
		trimmedRaw := strings.TrimSpace(raw)
		if trimmedRaw == "" {
			return nil, ErrMalformedKeyCombo
		}
		if strings.Contains(trimmedRaw, "+") {
			parts := strings.Split(trimmedRaw, "+")
			for _, part := range parts {
				if strings.TrimSpace(part) == "" {
					return nil, ErrMalformedKeyCombo
				}
			}
		}
	}
	out := CanonicalizeActionKeys(keys, goos)
	if len(out) == 0 {
		return nil, ErrMalformedKeyCombo
	}
	return out, nil
}

// PolicyKeyParts returns the side-agnostic modifier set ("cmd", "ctrl", "alt", "shift", "win")
// and primary non-modifier key tokens (lowercased) for deterministic security floor checks
// regardless of extra modifiers (e.g. Cmd+Shift+W, Alt+Shift+F4, LCmd+V) (Pi Shard 1 P1-2, P1-3).
func PolicyKeyParts(keys []string, goos string) (mods map[string]bool, primaries []string) {
	canon := CanonicalizeActionKeys(keys, goos)
	if len(canon) == 0 {
		return nil, nil
	}
	mods = make(map[string]bool, 4)
	seenPrim := make(map[string]struct{}, 2)
	for _, k := range canon {
		lk := strings.ToLower(strings.TrimSpace(k))
		switch lk {
		case "cmd", "metaleft", "metaright", "lcmd", "rcmd", "command", "meta", "super":
			mods["cmd"] = true
		case "ctrl", "controlleft", "controlright", "lctrl", "rctrl", "control":
			mods["ctrl"] = true
		case "alt", "altleft", "altright", "lalt", "ralt", "option":
			mods["alt"] = true
		case "shift", "shiftleft", "shiftright", "lshift", "rshift":
			mods["shift"] = true
		case "win":
			mods["win"] = true
		default:
			if lk != "" {
				if _, dup := seenPrim[lk]; !dup {
					seenPrim[lk] = struct{}{}
					primaries = append(primaries, lk)
				}
			}
		}
	}
	return mods, primaries
}

// PolicyKeyCombo returns a lowercase, side-agnostic combo string (e.g. "cmd+q", "ctrl+w", "alt+f4")
// for deterministic security floor classification regardless of Left/Right modifier spelling.
func PolicyKeyCombo(keys []string, goos string) string {
	canon := CanonicalizeActionKeys(keys, goos)
	if len(canon) == 0 {
		return ""
	}
	parts := make([]string, 0, len(canon))
	seen := make(map[string]struct{}, len(canon))
	for _, k := range canon {
		lk := strings.ToLower(strings.TrimSpace(k))
		switch lk {
		case "metaleft", "metaright", "lcmd", "rcmd":
			lk = "cmd"
		case "controlleft", "controlright", "lctrl", "rctrl":
			lk = "ctrl"
		case "altleft", "altright", "lalt", "ralt":
			lk = "alt"
		case "shiftleft", "shiftright", "lshift", "rshift":
			lk = "shift"
		}
		if _, dup := seen[lk]; dup {
			continue
		}
		seen[lk] = struct{}{}
		parts = append(parts, lk)
	}
	return strings.Join(parts, "+")
}
