//go:build linux

package executor

import (
	"fmt"
	"strings"
)

const (
	xkbModShift uint32 = 1 << 0
	xkbModLock  uint32 = 1 << 1
	xkbModCtrl  uint32 = 1 << 2
	xkbModAlt   uint32 = 1 << 3
	xkbModSuper uint32 = 1 << 6

	// Scratch XKB keycodes 200..247 correspond to Linux evdev keycodes 192..239 (xkb = evdev + 8).
	xkbUnicodeSlotBase  = 200
	xkbUnicodeSlotCount = 48
)

// linuxEvdevKeyMap maps canonical lowercase key tokens to Linux input-event-codes (evdev).
var linuxEvdevKeyMap = map[string]uint32{
	"escape": 1, "esc": 1,
	"1": 2, "2": 3, "3": 4, "4": 5, "5": 6, "6": 7, "7": 8, "8": 9, "9": 10, "0": 11,
	"-": 12, "=": 13, "backspace": 14, "tab": 15,
	"q": 16, "w": 17, "e": 18, "r": 19, "t": 20, "y": 21, "u": 22, "i": 23, "o": 24, "p": 25,
	"[": 26, "]": 27, "enter": 28, "return": 28,
	"ctrl": 29, "control": 29, "lctrl": 29, "controlleft": 29,
	"a": 30, "s": 31, "d": 32, "f": 33, "g": 34, "h": 35, "j": 36, "k": 37, "l": 38,
	";": 39, "'": 40, "`": 41,
	"shift": 42, "lshift": 42, "shiftleft": 42, "\\": 43,
	"z": 44, "x": 45, "c": 46, "v": 47, "b": 48, "n": 49, "m": 50, ",": 51, ".": 52, "/": 53,
	"rshift": 54, "shiftright": 54,
	"alt": 56, "option": 56, "lalt": 56, "altleft": 56,
	"space": 57, "capslock": 58,
	"f1": 59, "f2": 60, "f3": 61, "f4": 62, "f5": 63, "f6": 64, "f7": 65, "f8": 66, "f9": 67, "f10": 68,
	"f11": 87, "f12": 88,
	"rctrl": 97, "controlright": 97,
	"ralt": 100, "altright": 100,
	"home": 102, "up": 103, "pageup": 104, "left": 105, "right": 106,
	"end": 107, "down": 108, "pagedown": 109, "delete": 111, "del": 111,
	"cmd": 125, "command": 125, "meta": 125, "super": 125, "win": 125, "lcmd": 125, "metaleft": 125,
	"rcmd": 126, "metaright": 126,
}

var linuxSpecialKeysyms = map[string]uint32{
	"escape": 0xFF1B, "esc": 0xFF1B,
	"backspace": 0xFF08,
	"tab":       0xFF09,
	"enter":     0xFF0D, "return": 0xFF0D,
	"space":  0x0020,
	"delete": 0xFFFF, "del": 0xFFFF,
	"home":     0xFF50,
	"left":     0xFF51,
	"up":       0xFF52,
	"right":    0xFF53,
	"down":     0xFF54,
	"pageup":   0xFF55,
	"pagedown": 0xFF56,
	"end":      0xFF57,
	"capslock": 0xFFE5,
	"shift":    0xFFE1, "lshift": 0xFFE1, "shiftleft": 0xFFE1, "rshift": 0xFFE2, "shiftright": 0xFFE2,
	"ctrl": 0xFFE3, "control": 0xFFE3, "lctrl": 0xFFE3, "controlleft": 0xFFE3, "rctrl": 0xFFE4, "controlright": 0xFFE4,
	"alt": 0xFFE9, "option": 0xFFE9, "lalt": 0xFFE9, "altleft": 0xFFE9, "ralt": 0xFFEA, "altright": 0xFFEA,
	"cmd": 0xFFEB, "command": 0xFFEB, "meta": 0xFFEB, "super": 0xFFEB, "win": 0xFFEB, "lcmd": 0xFFEB, "metaleft": 0xFFEB,
	"rcmd": 0xFFEC, "metaright": 0xFFEC,
	"f1": 0xFFBE, "f2": 0xFFBF, "f3": 0xFFC0, "f4": 0xFFC1, "f5": 0xFFC2, "f6": 0xFFC3,
	"f7": 0xFFC4, "f8": 0xFFC5, "f9": 0xFFC6, "f10": 0xFFC7, "f11": 0xFFC8, "f12": 0xFFC9,
}

func linuxEvdevCode(token string) (uint32, bool) {
	code, ok := linuxEvdevKeyMap[strings.ToLower(strings.TrimSpace(token))]
	return code, ok
}

func linuxModifierBit(token string) uint32 {
	switch strings.ToLower(strings.TrimSpace(token)) {
	case "shift", "lshift", "rshift", "shiftleft", "shiftright":
		return xkbModShift
	case "capslock":
		return xkbModLock
	case "ctrl", "control", "lctrl", "rctrl", "controlleft", "controlright":
		return xkbModCtrl
	case "alt", "option", "lalt", "ralt", "altleft", "altright":
		return xkbModAlt
	case "cmd", "command", "meta", "super", "win", "lcmd", "rcmd", "metaleft", "metaright":
		return xkbModSuper
	default:
		return 0
	}
}

func linuxTokenToKeysym(token string) (uint32, bool) {
	norm := strings.ToLower(strings.TrimSpace(token))
	if ks, ok := linuxSpecialKeysyms[norm]; ok {
		return ks, true
	}
	rs := []rune(norm)
	if len(rs) == 1 {
		if ks, ok := runeToX11Keysym(rs[0]); ok {
			return ks, true
		}
	}
	return 0, false
}

func runeToX11Keysym(r rune) (uint32, bool) {
	switch r {
	case '\n', '\r':
		return 0xFF0D, true
	case '\t':
		return 0xFF09, true
	}
	if r >= 0x20 && r <= 0x7E {
		return uint32(r), true
	}
	if r >= 0xA0 && r <= 0xFF {
		return uint32(r), true
	}
	if r >= 0x100 && r <= 0x10FFFF {
		return 0x01000000 | uint32(r), true
	}
	return 0, false
}

func xkbKeysymName(r rune) string {
	if r > 0xFFFF {
		return fmt.Sprintf("U%06X", r)
	}
	return fmt.Sprintf("U%04X", r)
}

const xkbHeaderAndTypes = `xkb_types "dive" {
	virtual_modifiers NumLock,Alt,LevelThree,Super;
	type "ONE_LEVEL" {
		modifiers= none;
		level_name[Level1]= "Any";
	};
	type "TWO_LEVEL" {
		modifiers= Shift;
		map[Shift]= Level2;
		level_name[Level1]= "Base";
		level_name[Level2]= "Shift";
	};
	type "ALPHABETIC" {
		modifiers= Shift+Lock;
		map[Shift]= Level2;
		map[Lock]= Level2;
		level_name[Level1]= "Base";
		level_name[Level2]= "Caps";
	};
};
xkb_compatibility "dive" {
	interpret Any+AnyOf(all) {
		action= SetMods(modifiers=modMapMods);
	};
};
`

const xkbStandardUSKeycodes = `xkb_keycodes "dive" {
	minimum = 8;
	maximum = 255;
	<ESC> = 9;
	<AE01> = 10; <AE02> = 11; <AE03> = 12; <AE04> = 13; <AE05> = 14;
	<AE06> = 15; <AE07> = 16; <AE08> = 17; <AE09> = 18; <AE10> = 19;
	<AE11> = 20; <AE12> = 21; <BKSP> = 22; <TAB> = 23;
	<AD01> = 24; <AD02> = 25; <AD03> = 26; <AD04> = 27; <AD05> = 28;
	<AD06> = 29; <AD07> = 30; <AD08> = 31; <AD09> = 32; <AD10> = 33;
	<AD11> = 34; <AD12> = 35; <RTRN> = 36; <LCTL> = 37;
	<AC01> = 38; <AC02> = 39; <AC03> = 40; <AC04> = 41; <AC05> = 42;
	<AC06> = 43; <AC07> = 44; <AC08> = 45; <AC09> = 46; <AC10> = 47;
	<AC11> = 48; <TLDE> = 49; <LFSH> = 50; <BKSL> = 51;
	<AB01> = 52; <AB02> = 53; <AB03> = 54; <AB04> = 55; <AB05> = 56;
	<AB06> = 57; <AB07> = 58; <AB08> = 59; <AB09> = 60; <AB10> = 61;
	<RTSH> = 62; <LALT> = 64; <SPCE> = 65; <CAPS> = 66;
	<FK01> = 67; <FK02> = 68; <FK03> = 69; <FK04> = 70; <FK05> = 71;
	<FK06> = 72; <FK07> = 73; <FK08> = 74; <FK09> = 75; <FK10> = 76;
	<FK11> = 95; <FK12> = 96;
	<RCTL> = 105; <RALT> = 108; <HOME> = 110; <UP> = 111; <PGUP> = 112;
	<LEFT> = 113; <RGHT> = 114; <END> = 115; <DOWN> = 116; <PGDN> = 117;
	<DELE> = 119; <LWIN> = 133; <RWIN> = 134;
};
`

const xkbStandardUSSymbols = `xkb_symbols "dive" {
	key <ESC>  { [ Escape ] };
	key <AE01> { [ 1, exclam ] };
	key <AE02> { [ 2, at ] };
	key <AE03> { [ 3, numbersign ] };
	key <AE04> { [ 4, dollar ] };
	key <AE05> { [ 5, percent ] };
	key <AE06> { [ 6, asciicircum ] };
	key <AE07> { [ 7, ampersand ] };
	key <AE08> { [ 8, asterisk ] };
	key <AE09> { [ 9, parenleft ] };
	key <AE10> { [ 0, parenright ] };
	key <AE11> { [ minus, underscore ] };
	key <AE12> { [ equal, plus ] };
	key <BKSP> { [ BackSpace ] };
	key <TAB>  { [ Tab ] };
	key <AD01> { [ q, Q ] };
	key <AD02> { [ w, W ] };
	key <AD03> { [ e, E ] };
	key <AD04> { [ r, R ] };
	key <AD05> { [ t, T ] };
	key <AD06> { [ y, Y ] };
	key <AD07> { [ u, U ] };
	key <AD08> { [ i, I ] };
	key <AD09> { [ o, O ] };
	key <AD10> { [ p, P ] };
	key <AD11> { [ bracketleft, braceleft ] };
	key <AD12> { [ bracketright, braceright ] };
	key <RTRN> { [ Return ] };
	key <LCTL> { [ Control_L ] };
	key <AC01> { [ a, A ] };
	key <AC02> { [ s, S ] };
	key <AC03> { [ d, D ] };
	key <AC04> { [ f, F ] };
	key <AC05> { [ g, G ] };
	key <AC06> { [ h, H ] };
	key <AC07> { [ j, J ] };
	key <AC08> { [ k, K ] };
	key <AC09> { [ l, L ] };
	key <AC10> { [ semicolon, colon ] };
	key <AC11> { [ apostrophe, quotedbl ] };
	key <TLDE> { [ grave, asciitilde ] };
	key <LFSH> { [ Shift_L ] };
	key <BKSL> { [ backslash, bar ] };
	key <AB01> { [ z, Z ] };
	key <AB02> { [ x, X ] };
	key <AB03> { [ c, C ] };
	key <AB04> { [ v, V ] };
	key <AB05> { [ b, B ] };
	key <AB06> { [ n, N ] };
	key <AB07> { [ m, M ] };
	key <AB08> { [ comma, less ] };
	key <AB09> { [ period, greater ] };
	key <AB10> { [ slash, question ] };
	key <RTSH> { [ Shift_R ] };
	key <LALT> { [ Alt_L ] };
	key <SPCE> { [ space ] };
	key <CAPS> { [ Caps_Lock ] };
	key <FK01> { [ F1 ] };
	key <FK02> { [ F2 ] };
	key <FK03> { [ F3 ] };
	key <FK04> { [ F4 ] };
	key <FK05> { [ F5 ] };
	key <FK06> { [ F6 ] };
	key <FK07> { [ F7 ] };
	key <FK08> { [ F8 ] };
	key <FK09> { [ F9 ] };
	key <FK10> { [ F10 ] };
	key <FK11> { [ F11 ] };
	key <FK12> { [ F12 ] };
	key <RCTL> { [ Control_R ] };
	key <RALT> { [ Alt_R ] };
	key <HOME> { [ Home ] };
	key <UP>   { [ Up ] };
	key <PGUP> { [ Prior ] };
	key <LEFT> { [ Left ] };
	key <RGHT> { [ Right ] };
	key <END>  { [ End ] };
	key <DOWN> { [ Down ] };
	key <PGDN> { [ Next ] };
	key <DELE> { [ Delete ] };
	key <LWIN> { [ Super_L ] };
	key <RWIN> { [ Super_R ] };
	modifier_map Shift { <LFSH>, <RTSH> };
	modifier_map Lock { <CAPS> };
	modifier_map Control { <LCTL>, <RCTL> };
	modifier_map Mod1 { <LALT>, <RALT> };
	modifier_map Mod4 { <LWIN>, <RWIN> };
};
`

// buildStandardUSXKBKeymap returns a NUL-terminated XKB_V1 keymap for standard keys & hotkeys.
func buildStandardUSXKBKeymap() []byte {
	var b strings.Builder
	b.WriteString("xkb_keymap {\n")
	b.WriteString(xkbStandardUSKeycodes)
	b.WriteString(xkbHeaderAndTypes)
	b.WriteString(xkbStandardUSSymbols)
	b.WriteString("};\n\x00")
	return []byte(b.String())
}

// buildUnicodeXKBKeymap constructs a transient NUL-terminated XKB_V1 keymap binding up to 48
// distinct Unicode runes to scratch keycodes <I200>..<I247> (Linux evdev codes 192..239), while
// preserving <ESC>, <RTRN>, <TAB>, <BKSP>, <SPCE>, and modifiers.
func buildUnicodeXKBKeymap(runes []rune) ([]byte, map[rune]uint32) {
	evdevByRune := make(map[rune]uint32, len(runes))
	var keycodes strings.Builder
	var symbols strings.Builder

	keycodes.WriteString("xkb_keycodes \"dive\" {\n")
	keycodes.WriteString("\tminimum = 8;\n\tmaximum = 255;\n")
	keycodes.WriteString("\t<ESC> = 9;\n\t<TAB> = 23;\n\t<RTRN> = 36;\n\t<BKSP> = 22;\n\t<SPCE> = 65;\n")
	keycodes.WriteString("\t<LCTL> = 37;\n\t<LFSH> = 50;\n\t<LALT> = 64;\n\t<LWIN> = 133;\n")

	symbols.WriteString("xkb_symbols \"dive\" {\n")
	symbols.WriteString("\tkey <ESC>  { [ Escape ] };\n")
	symbols.WriteString("\tkey <TAB>  { [ Tab ] };\n")
	symbols.WriteString("\tkey <RTRN> { [ Return ] };\n")
	symbols.WriteString("\tkey <BKSP> { [ BackSpace ] };\n")
	symbols.WriteString("\tkey <SPCE> { [ space ] };\n")
	symbols.WriteString("\tkey <LCTL> { [ Control_L ] };\n")
	symbols.WriteString("\tkey <LFSH> { [ Shift_L ] };\n")
	symbols.WriteString("\tkey <LALT> { [ Alt_L ] };\n")
	symbols.WriteString("\tkey <LWIN> { [ Super_L ] };\n")

	slot := 0
	for _, r := range runes {
		if slot >= xkbUnicodeSlotCount {
			break
		}
		if r == '\n' || r == '\r' || r == '\t' || r == ' ' {
			continue
		}
		if _, dup := evdevByRune[r]; dup {
			continue
		}
		xkbCode := xkbUnicodeSlotBase + slot
		evdevCode := uint32(xkbCode - 8)
		evdevByRune[r] = evdevCode
		name := fmt.Sprintf("<I%d>", xkbCode)
		fmt.Fprintf(&keycodes, "\t%s = %d;\n", name, xkbCode)
		fmt.Fprintf(&symbols, "\tkey %s { [ %s ] };\n", name, xkbKeysymName(r))
		slot++
	}

	keycodes.WriteString("};\n")
	symbols.WriteString("\tmodifier_map Shift { <LFSH> };\n")
	symbols.WriteString("\tmodifier_map Control { <LCTL> };\n")
	symbols.WriteString("\tmodifier_map Mod1 { <LALT> };\n")
	symbols.WriteString("\tmodifier_map Mod4 { <LWIN> };\n")
	symbols.WriteString("};\n")

	var out strings.Builder
	out.WriteString("xkb_keymap {\n")
	out.WriteString(keycodes.String())
	out.WriteString(xkbHeaderAndTypes)
	out.WriteString(symbols.String())
	out.WriteString("};\n\x00")
	return []byte(out.String()), evdevByRune
}
