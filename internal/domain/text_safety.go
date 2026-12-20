package domain

// IsInvisibleTextRune identifies invisible spacing/filler/joiner runes outside Unicode Cc/Cf
// (e.g. Hangul fillers, Braille Pattern Blank, Combining Grapheme Joiner) that can spoof blank
// or misleading text in approvals and workflow templates.
func IsInvisibleTextRune(r rune) bool {
	switch r {
	case 0x115F, // HANGUL CHOSEONG FILLER
		0x1160, // HANGUL JUNGSEONG FILLER
		0x3164, // HANGUL FILLER (General Category Lo)
		0xFFA0, // HALFWIDTH HANGUL FILLER
		0x2800, // BRAILLE PATTERN BLANK
		0x034F: // COMBINING GRAPHEME JOINER
		return true
	default:
		return false
	}
}
