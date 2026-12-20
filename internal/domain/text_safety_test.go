package domain

import "testing"

func TestIsInvisibleTextRune(t *testing.T) {
	invisible := []rune{
		0x115F, // HANGUL CHOSEONG FILLER
		0x1160, // HANGUL JUNGSEONG FILLER
		0x3164, // HANGUL FILLER
		0xFFA0, // HALFWIDTH HANGUL FILLER
		0x2800, // BRAILLE PATTERN BLANK
		0x034F, // COMBINING GRAPHEME JOINER
	}
	for _, r := range invisible {
		if !IsInvisibleTextRune(r) {
			t.Fatalf("expected IsInvisibleTextRune(U+%04X) == true", r)
		}
	}

	visible := []rune{'a', 'Z', '0', ' ', '中', '한', '⠃', '-', '\n'}
	for _, r := range visible {
		if IsInvisibleTextRune(r) {
			t.Fatalf("expected IsInvisibleTextRune(U+%04X) == false", r)
		}
	}
}
