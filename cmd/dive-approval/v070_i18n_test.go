package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"
)

func TestResolveApprovalLangEightLocales(t *testing.T) {
	cases := []struct {
		name    string
		locales []string
		want    string
	}{
		{"empty_defaults_en", nil, "en"},
		{"french_utf8", []string{"fr_FR.UTF-8"}, "fr"},
		{"language_list_fr_en", []string{"fr:en"}, "fr"},
		{"zh_tw", []string{"zh_TW"}, "zh-TW"},
		{"zh_hk", []string{"zh-HK.UTF-8"}, "zh-TW"},
		{"zh_hant", []string{"zh-Hant-TW"}, "zh-TW"},
		{"zh_cn", []string{"zh_CN.UTF-8"}, "zh"},
		{"zh_hans", []string{"zh-Hans"}, "zh"},
		{"ja_jp", []string{"ja_JP.UTF-8"}, "ja"},
		{"de_de", []string{"de_DE.UTF-8"}, "de"},
		{"ko_kr", []string{"ko_KR.UTF-8"}, "ko"},
		{"es_es", []string{"es_ES.UTF-8"}, "es"},
		{"en_us", []string{"en_US.UTF-8"}, "en"},
		{"unknown_then_fr", []string{"it_IT", "fr_CA"}, "fr"},
		{"unknown_defaults_en", []string{"C", "POSIX"}, "en"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveApprovalLang(tc.locales...); got != tc.want {
				t.Fatalf("resolveApprovalLang(%v) = %q, want %q", tc.locales, got, tc.want)
			}
		})
	}
}

func TestApprovalCopyAllEightLocales(t *testing.T) {
	en := approvalCopyFor("en")
	for _, lang := range []string{"en", "zh", "zh-TW", "ja", "de", "ko", "es", "fr"} {
		c := approvalCopyFor(lang)
		if c.title == "" || c.sourceLabel == "" || c.targetLabel == "" || c.riskLabel == "" ||
			c.epochLabel == "" || c.echoLabel == "" || c.confirmScroll == "" ||
			c.rejectBtn == "" || c.approveBtn == "" || c.truncatedWarning == "" ||
			c.deliverApproveFailed == "" || c.deliverRejectFailed == "" {
			t.Fatalf("lang=%s has empty approvalCopy field: %+v", lang, c)
		}
		if lang != "en" && c.title == en.title {
			t.Fatalf("lang=%s title fell back to English %q", lang, c.title)
		}
		if lang != "en" && c.approveBtn == en.approveBtn {
			t.Fatalf("lang=%s approveBtn fell back to English %q", lang, c.approveBtn)
		}
	}

	t.Setenv("DIVE_LANG", "")
	t.Setenv("LC_ALL", "")
	t.Setenv("LANGUAGE", "fr:en")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "en_US.UTF-8")

	if got := currentApprovalLang(); got != "fr" {
		t.Fatalf("LANGUAGE=fr:en resolved to %q, want \"fr\"", got)
	}
	fr := currentApprovalCopy()
	if fr.title != "Approbation de sécurité requise" || fr.rejectBtn != "Refuser" || fr.approveBtn != "Approuver l'action" {
		t.Fatalf("unexpected FR copy: %+v", fr)
	}
	if errMsg := sanitizedDecisionErrorText(true); errMsg != fr.deliverApproveFailed {
		t.Fatalf("sanitizedDecisionErrorText(true) = %q, want %q", errMsg, fr.deliverApproveFailed)
	}
}

func TestResolveApprovalLangPOSIXPrecedenceAndOSFallback(t *testing.T) {
	cases := []struct {
		name      string
		diveLang  string
		lcAll     string
		language  string
		lcMsg     string
		lang      string
		osLocales []string
		want      string
	}{
		{
			name:      "dive_lang_overrides_lc_all_c",
			diveLang:  "ja",
			lcAll:     "C",
			language:  "fr:de",
			osLocales: []string{"zh-CN"},
			want:      "ja",
		},
		{
			name:      "lc_all_c_forces_en_without_language_or_os",
			lcAll:     "C",
			language:  "fr:de",
			lcMsg:     "es_ES.UTF-8",
			lang:      "zh_CN.UTF-8",
			osLocales: []string{"zh-Hans-CN", "ja-JP"},
			want:      "en",
		},
		{
			name:      "lc_all_posix_utf8_forces_en",
			lcAll:     "POSIX.UTF-8",
			language:  "de:fr",
			osLocales: []string{"ko-KR"},
			want:      "en",
		},
		{
			name:      "lang_c_utf8_without_lc_all_falls_back_to_os",
			lang:      "C.UTF-8",
			osLocales: []string{"it-IT", "zh-Hant-TW"},
			want:      "zh-TW",
		},
		{
			name:      "empty_env_falls_back_to_os_locale",
			osLocales: []string{"de-DE"},
			want:      "de",
		},
		{
			name:      "invalid_dive_lang_falls_through_to_language",
			diveLang:  "xx-INVALID",
			language:  "es:en",
			osLocales: []string{"ja-JP"},
			want:      "es",
		},
		{
			name: "all_unset_defaults_en",
			want: "en",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DIVE_LANG", tc.diveLang)
			t.Setenv("LC_ALL", tc.lcAll)
			t.Setenv("LANGUAGE", tc.language)
			t.Setenv("LC_MESSAGES", tc.lcMsg)
			t.Setenv("LANG", tc.lang)
			if got := resolveApprovalLangFromEnv(tc.osLocales...); got != tc.want {
				t.Fatalf("resolveApprovalLangFromEnv(%v) = %q, want %q", tc.osLocales, got, tc.want)
			}
		})
	}
}

func TestApprovalAllEightLocalesFitFixedViewports(t *testing.T) {
	locales := []string{"en", "zh", "zh-TW", "ja", "de", "ko", "es", "fr"}
	viewports := []struct {
		w, h float32
	}{
		{440, 240},
		{460, 280},
	}
	for _, vp := range viewports {
		for _, lang := range locales {
			t.Run(fmt.Sprintf("%s_%.0fx%.0f", lang, vp.w, vp.h), func(t *testing.T) {
				t.Setenv("DIVE_LANG", lang)
				c := approvalCopyFor(lang)
				now := time.Now()
				m := NewApprovalModel(ApprovalPrompt{
					ChallengeID:          "ch-i18n-fit",
					Epoch:                15,
					Source:               "runtime",
					TargetApp:            "Terminal",
					ActionSummary:        strings.Repeat("Execute a long payload action in active window. ", 4),
					TypedEcho:            strings.Repeat("echo line of payload text that overflows\n", 10),
					RequireScrollConfirm: true,
					RiskLabel:            "L3_high_risk",
					ArmDelay:             350 * time.Millisecond,
					ExpiresAt:            now.Add(30 * time.Second),
				}, func() time.Time { return now })

				tt := mygoui.NewTester(func() { RenderApproval(m) }, vp.w, vp.h)
				defer tt.Close()
				tt.Frame()
				tt.Frame()

				for _, lbl := range []string{c.confirmScroll, c.rejectBtn, c.approveBtn} {
					r, ok := tt.Find(lbl)
					if !ok {
						t.Fatalf("lang=%s vp=%.0fx%.0f: button %q not found", lang, vp.w, vp.h, lbl)
					}
					if r.W <= 0 || r.H <= 0 || r.X < 0 || r.Y < 0 || r.X+r.W > vp.w || r.Y+r.H > vp.h {
						t.Fatalf("lang=%s vp=%.0fx%.0f: button %q clipped or zero-sized: rect=%+v", lang, vp.w, vp.h, lbl, r)
					}
				}
			})
		}
	}
}
