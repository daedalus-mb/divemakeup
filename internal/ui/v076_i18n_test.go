package ui

import (
	"reflect"
	"strings"
	"testing"
	"unicode"
)

func TestV076I18n_All8LocalesCompleteAndNoCJKLeak(t *testing.T) {
	allLangs := AllConcreteLanguages()
	if len(allLangs) != 8 {
		t.Fatalf("expected 8 concrete languages, got %d", len(allLangs))
	}

	nonCJK := map[Language]bool{
		LangEN: true,
		LangDE: true,
		LangES: true,
		LangFR: true,
	}

	for _, lang := range allLangs {
		c, ok := v076Catalog[lang]
		if !ok {
			t.Fatalf("missing v076Catalog entry for language %q", lang)
		}
		got := v076For(lang)
		if got != c {
			t.Fatalf("v076For(%q) did not return catalog entry", lang)
		}

		rv := reflect.ValueOf(c)
		rt := rv.Type()
		for i := 0; i < rv.NumField(); i++ {
			fieldName := rt.Field(i).Name
			val := rv.Field(i).String()
			if strings.TrimSpace(val) == "" {
				t.Errorf("locale %q field %s is empty", lang, fieldName)
			}
			for _, r := range val {
				if nonCJK[lang] {
					if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
						t.Errorf("locale %q field %s leaked CJK rune %q in %q", lang, fieldName, r, val)
						break
					}
				} else if lang == LangKO {
					if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) {
						t.Errorf("locale %q field %s leaked Han/Kana rune %q in %q", lang, fieldName, r, val)
						break
					}
				}
			}
		}
	}

	// Unknown / system fallback resolves cleanly to English.
	if v076For(Language("xx-unknown")) != v076Catalog[LangEN] {
		t.Errorf("expected unknown language fallback to match LangEN")
	}
}
