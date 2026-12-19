package tutor

import (
	"strings"
	"unicode"
)

// commonSTTNoiseMarkers are standard Whisper / faster-whisper / Lemonade silence and non-speech placeholders.
var commonSTTNoiseMarkers = map[string]struct{}{
	"[blank_audio]":   {},
	"(blank audio)":   {},
	"[blank audio]":   {},
	"[silence]":       {},
	"(silence)":       {},
	"[inaudible]":     {},
	"(inaudible)":     {},
	"[noise]":         {},
	"(noise)":         {},
	"[music]":         {},
	"(music)":         {},
	"[applause]":      {},
	"(applause)":      {},
	"[no_speech]":     {},
	"[no speech]":     {},
	"<|nospeech|>":    {},
	"<|blank_audio|>": {},
}

// emergencyStopWords are NEVER intercepted by the optional short-utterance confirmation guard
// so voice safety interrupts and immediate corrections always remain instant (v0.5.3 / Codex P1-12, Pi B P2-5).
var emergencyStopWords = map[string]struct{}{
	"stop":      {},
	"cancel":    {},
	"abort":     {},
	"halt":      {},
	"pause":     {},
	"no":        {},
	"wait":      {},
	"quit":      {},
	"exit":      {},
	"esc":       {},
	"escape":    {},
	"停":         {},
	"停下":        {},
	"停止":        {},
	"住手":        {},
	"取消":        {},
	"暂停":        {},
	"暫停":        {},
	"不要":        {},
	"别":         {},
	"別":         {},
	"别动":        {},
	"別動":        {},
	"等等":        {},
	"やめて":       {},
	"待って":       {},
	"ストップ":      {},
	"キャンセル":     {},
	"중지":        {},
	"취소":        {},
	"멈춰":        {},
	"잠깐":        {},
	"stopp":     {},
	"abbrechen": {},
	"nein":      {},
	"warte":     {},
	"parar":     {},
	"detener":   {},
	"alto":      {},
	"espera":    {},
	"arrêter":   {},
	"arreter":   {},
	"non":       {},
	"attends":   {},
}

// IsEmptyOrNoiseTranscript reports whether an STT transcription is blank, punctuation/symbol-only,
// or a known Whisper/STT silence placeholder (e.g. "[BLANK_AUDIO]", "...").
// Used to prevent accidental empty voice turns from injecting a synthetic prompt into the LLM.
func IsEmptyOrNoiseTranscript(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return true
	}
	lower := strings.ToLower(trimmed)
	if _, ok := commonSTTNoiseMarkers[lower]; ok {
		return true
	}
	// Strip surrounding brackets/parens and test again (e.g. " [BLANK_AUDIO]. ").
	stripped := strings.TrimFunc(lower, func(r rune) bool {
		return unicode.IsSpace(r) || r == '.' || r == '。' || r == '!' || r == '！' || r == ',' || r == '，'
	})
	if stripped == "" {
		return true
	}
	if _, ok := commonSTTNoiseMarkers[stripped]; ok {
		return true
	}
	// Require at least one letter or digit rune; punctuation/symbol-only output is pure noise.
	for _, r := range stripped {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// IsEmergencyStopUtterance reports whether raw is an explicit stop/cancel command that MUST
// bypass any optional short-utterance confirmation guard.
func IsEmergencyStopUtterance(raw string) bool {
	cleaned := normalizeShortUtterance(raw)
	if cleaned == "" {
		return false
	}
	_, ok := emergencyStopWords[strings.ToLower(cleaned)]
	return ok
}

// IsShortAccidentalUtterance reports whether a non-empty batch STT transcript looks like an
// ultra-short accidental trigger (<=2 CJK characters or a single short Latin word <=12 runes)
// suitable for optional QuickInput draft confirmation before calling the LLM.
// Emergency stop words and empty/noise transcripts always return false.
func IsShortAccidentalUtterance(raw string) bool {
	if IsEmptyOrNoiseTranscript(raw) || IsEmergencyStopUtterance(raw) {
		return false
	}
	cleaned := normalizeShortUtterance(raw)
	if cleaned == "" {
		return false
	}
	hasCJK := false
	alnumRunes := 0
	for _, r := range cleaned {
		if isCJKRune(r) {
			hasCJK = true
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			alnumRunes++
		}
	}
	if hasCJK {
		return alnumRunes > 0 && alnumRunes <= 2
	}
	fields := strings.Fields(cleaned)
	return len(fields) == 1 && alnumRunes > 0 && alnumRunes <= 12
}

func normalizeShortUtterance(raw string) string {
	return strings.TrimFunc(strings.TrimSpace(raw), func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r)
	})
}

func isCJKRune(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}
