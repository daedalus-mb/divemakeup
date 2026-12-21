package ui

import (
	"context"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

func TestIssue11AllEightLocalesInOnboardingQuickSettingsAndTray(t *testing.T) {
	langs := []Language{LangEN, LangZH, LangZHTW, LangJA, LangDE, LangKO, LangES, LangFR}
	nonEN := []Language{LangZH, LangZHTW, LangJA, LangDE, LangKO, LangES, LangFR}

	enCopy := v070For(LangEN)
	for _, lang := range langs {
		v := v070For(lang)
		if v.OnbTrySandboxBtn == "" || v.OnbChooseAITitle == "" || v.QSYourAI == "" || v.TrayStatusAINotSetUp == "" {
			t.Fatalf("lang=%s has empty required v070 copy fields", lang)
		}
		if lang != LangEN {
			if v.OnbChooseAITitle == enCopy.OnbChooseAITitle {
				t.Fatalf("lang=%s OnbChooseAITitle fell back to English %q", lang, v.OnbChooseAITitle)
			}
			if v.QSYourAI == enCopy.QSYourAI {
				t.Fatalf("lang=%s QSYourAI fell back to English %q", lang, v.QSYourAI)
			}
			if v.TrayStatusAINotSetUp == enCopy.TrayStatusAINotSetUp {
				t.Fatalf("lang=%s TrayStatusAINotSetUp fell back to English %q", lang, v.TrayStatusAINotSetUp)
			}
		}
	}

	// Render Onboarding (Choose AI step) in French and verify native strings.
	langSig := ui.NewSignal(LangFR)
	onb := NewOnboardingUIState(langSig, control.OnboardingState{Step: control.OnboardingStepProviderSetup}, control.PermissionSnapshot{})
	ttOnb := ui.NewTester(func() {
		RenderOnboarding(onb)
	}, 720, 620)
	defer ttOnb.Close()
	ttOnb.Frame()
	for _, want := range []string{
		"Choisir votre IA",
		"Garder sur cet ordinateur",
		"Utiliser une clé API",
	} {
		if !ttOnb.HasText(want) {
			t.Fatalf("Onboarding FR missing %q; texts=%v", want, ttOnb.Texts())
		}
	}

	// Render Quick Settings root in all non-English locales and verify native strings.
	qsLang := ui.NewSignal(LangFR)
	qs := NewQuickSettingsStateWithLang(qsLang)
	ttQS := ui.NewTester(func() {
		RenderQuickSettings(qs)
	}, QuickSettingsDrawerWidth, 560)
	defer ttQS.Close()
	for _, lang := range nonEN {
		qsLang.Set(lang)
		ttQS.Frame()
		v := v070For(lang)
		for _, want := range []string{v.QSYourAI, v.QSAINotSetUp, v.QSDesktopSkills, v.QSSafety, v.QSAccess, v.QSMore} {
			if !ttQS.HasText(want) {
				t.Fatalf("QuickSettings lang=%s missing %q; texts=%v", lang, want, ttQS.Texts())
			}
		}
	}

	// Explicitly verify French strings in Quick Settings & Voice subpage language cycling across all 8 locales.
	qsLang.Set(LangFR)
	ttQS.Frame()
	for _, want := range []string{"Votre IA", "Non configuré", "Skills bureau", "Sécurité", "Accès", "Raccourci", "Plus"} {
		if !ttQS.HasText(want) {
			t.Fatalf("QuickSettings FR missing %q; texts=%v", want, ttQS.Texts())
		}
	}
	seen := map[Language]bool{}
	cur := LangEN
	for i := 0; i < 8; i++ {
		seen[cur] = true
		cur, _ = nextConcreteLanguage(cur)
	}
	if len(seen) != 8 {
		t.Fatalf("nextConcreteLanguage only visited %d/8 locales: %v", len(seen), seen)
	}

	// Verify Tray status rows in French (and every non-English locale).
	for _, lang := range nonEN {
		v := v070For(lang)
		vis := false
		menu := BuildTrayMenuWithState(TrayState{
			Lang:                lang,
			AIConfigured:        false,
			LiveBarVisible:      &vis,
			OnOpenQuickSettings: func() {},
		}, TrayCallbacks{})
		if st := menu.ItemByID("status_summary"); st == nil || st.Label != v.TrayStatusAINotSetUp {
			t.Fatalf("Tray lang=%s status_summary=%v, want %q", lang, st, v.TrayStatusAINotSetUp)
		}
		if qsItem := menu.ItemByID("open_quick_settings"); qsItem == nil || qsItem.Label != v.TrayQuickSettings {
			t.Fatalf("Tray lang=%s open_quick_settings=%v, want %q", lang, qsItem, v.TrayQuickSettings)
		}
		if showItem := menu.ItemByID("show_livebar"); showItem == nil || showItem.Label != copyFor(lang).TrayShowLiveBar {
			t.Fatalf("Tray lang=%s show_livebar=%v, want %q", lang, showItem, copyFor(lang).TrayShowLiveBar)
		}
	}

	// Verify IslandSheet, LocalCommandConfirmation, LocalCommandCheatSheet, and nextConcreteLanguage fallback across all 8 locales.
	allCmds := []LocalCommandAction{
		LocalCmdNextStep, LocalCmdPrevStep, LocalCmdReplayMarks, LocalCmdClearMarks,
		LocalCmdPause, LocalCmdResume, LocalCmdMute, LocalCmdUnmute,
		LocalCmdOpenSkills, LocalCmdOpenSettings, LocalCmdSwitchDisplay, LocalCmdOpenSandbox, LocalCmdStop,
		LocalCmdShowNumbers, LocalCmdHideNumbers,
	}
	enSheet := LocalCommandCheatSheet(LangEN)
	zhSheet := LocalCommandCheatSheet(LangZH)
	for _, lang := range langs {
		v := v070For(lang)
		if v.IslandFollowUpPH == "" || v.IslandGearLabel == "" || v.IslandEscStoppedHint == "" || v.QSAccessNotRequired == "" {
			t.Fatalf("lang=%s has empty IslandSheet or QSAccessNotRequired copy", lang)
		}
		if lang != LangEN {
			if v.IslandFollowUpPH == enCopy.IslandFollowUpPH || v.IslandGearLabel == enCopy.IslandGearLabel || v.IslandEscStoppedHint == enCopy.IslandEscStoppedHint || v.QSAccessNotRequired == enCopy.QSAccessNotRequired {
				t.Fatalf("lang=%s IslandSheet/Access copy fell back to English", lang)
			}
		}
		sheet := LocalCommandCheatSheet(lang)
		if len(sheet) != 15 {
			t.Fatalf("lang=%s cheat sheet len=%d, want 15", lang, len(sheet))
		}
		for i, item := range sheet {
			if item.Description == "" || item.Category == "" || item.Phrase == "" {
				t.Fatalf("lang=%s cheat sheet item %d has empty field: %+v", lang, i, item)
			}
			if lang != LangEN && item.Description == enSheet[i].Description {
				t.Fatalf("lang=%s cheat sheet item %d description fell back to English: %q", lang, i, item.Description)
			}
			if lang == LangZHTW && item.Description == zhSheet[i].Description {
				t.Fatalf("lang=zh-TW cheat sheet item %d leaked simplified Chinese description: %q", i, item.Description)
			}
		}
		for _, cmd := range allCmds {
			got := LocalCommandConfirmation(cmd, lang)
			if got == "" {
				t.Fatalf("lang=%s LocalCommandConfirmation(%s) is empty", lang, cmd)
			}
			if lang != LangEN && got == LocalCommandConfirmation(cmd, LangEN) {
				t.Fatalf("lang=%s LocalCommandConfirmation(%s) fell back to English: %q", lang, cmd, got)
			}
			if lang == LangZHTW && cmd == LocalCmdOpenSettings && got == LocalCommandConfirmation(cmd, LangZH) {
				t.Fatalf("lang=zh-TW LocalCommandConfirmation(%s) leaked simplified Chinese: %q", cmd, got)
			}
		}
	}

	// Render IslandSheet with reply in FR and verify localized gear label + follow-up placeholder.
	qiLang := ui.NewSignal(LangFR)
	qi := NewQuickInputStateWithLang(qiLang)
	qi.UpdateStreamingReply("Réponse test")
	ttQI := ui.NewTester(func() { RenderQuickInput(qi) }, 368, 560)
	defer ttQI.Close()
	ttQI.Frame()
	if _, ok := ttQI.Find(v070For(LangFR).IslandGearLabel); !ok {
		t.Fatalf("IslandSheet FR missing localized gear label %q", v070For(LangFR).IslandGearLabel)
	}
	if _, ok := ttQI.Find(v070For(LangFR).IslandFollowUpPH); !ok {
		t.Fatalf("IslandSheet FR missing localized follow-up placeholder %q", v070For(LangFR).IslandFollowUpPH)
	}

	// Render Quick Settings More subpage in all non-English locales to verify localized cheat sheet.
	qs.Page.Set(QSMore)
	for _, lang := range nonEN {
		qsLang.Set(lang)
		ttQS.Frame()
		first := LocalCommandCheatSheet(lang)[0]
		if !ttQS.HasText(first.Description) {
			t.Fatalf("QuickSettings More lang=%s missing localized cheat sheet description %q", lang, first.Description)
		}
	}

	// P2-11: Unknown current language in nextConcreteLanguage returns all[0] (not all[1]).
	if next, _ := nextConcreteLanguage(Language("xx-UNKNOWN")); next != AllConcreteLanguages()[0] {
		t.Fatalf("P2-11: nextConcreteLanguage(unknown)=%q, want %q", next, AllConcreteLanguages()[0])
	}
}

func TestIssue11TutorLanguageDirectiveAndSessionCorePropagation(t *testing.T) {
	for _, lang := range []Language{LangEN, LangZH, LangZHTW, LangJA, LangDE, LangKO, LangES, LangFR} {
		dir := TutorLanguageDirective(string(lang))
		if strings.TrimSpace(dir) == "" {
			t.Fatalf("TutorLanguageDirective(%q) returned empty string", lang)
		}
	}
	if got := TutorLanguageDirective(""); got != "" {
		t.Fatalf("TutorLanguageDirective(\"\") = %q, want empty", got)
	}
	if got := TutorLanguageDirective("system"); got != "" {
		t.Fatalf("TutorLanguageDirective(\"system\") = %q, want empty", got)
	}
	if got := TutorLanguageDirective("fr-FR"); !strings.Contains(got, "French") {
		t.Fatalf("TutorLanguageDirective(\"fr-FR\") = %q, want French mention", got)
	}

	// Verify SessionPolicy leaves hash unchanged when ResponseLanguage is empty,
	// and does NOT trigger security reauthorization when UI language changes.
	cfg := config.DefaultConfig()
	basePol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "s1",
		Epoch:           1,
		PinnedDisplayID: "display-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy base: %v", err)
	}
	frPol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:           cfg,
		SessionID:        "s1",
		Epoch:            1,
		PinnedDisplayID:  "display-1",
		ResponseLanguage: "fr",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy fr: %v", err)
	}
	if frPol.ResponseLanguage() != "fr" {
		t.Fatalf("frPol.ResponseLanguage()=%q, want \"fr\"", frPol.ResponseLanguage())
	}
	if basePol.PolicyHash() == frPol.PolicyHash() {
		t.Fatalf("expected non-empty ResponseLanguage to change policy hash")
	}
	if reauth, diffs := basePol.RequiresReauthorization(frPol); reauth {
		t.Fatalf("UI response language change must NOT require security reauth, got diffs=%v", diffs)
	}

	// Verify SessionCore propagates EffectiveLanguage() into StartLiveSession's frozen SessionPolicy.
	var capturedLang string
	secrets := config.NewMemorySecretStore()
	core := NewSessionCore(SessionCoreOptions{
		Secrets: secrets,
		ProviderBuilder: func(policy config.SessionPolicy, _ config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
			capturedLang = policy.ResponseLanguage()
			return DefaultProviderBuilder(policy, nil, nil)
		},
	})
	defer core.Close()

	liveCfg := config.DefaultConfig()
	liveCfg.Provider.Active = config.ProviderMock
	liveCfg.Share.DefaultShareMode = domain.ShareDisabled
	liveCfg.Share.AuthorizedDisplayIDs = []string{}
	if err := core.ApplyEphemeralConfig(liveCfg); err != nil {
		t.Fatalf("ApplyEphemeralConfig: %v", err)
	}

	core.SetEffectiveLanguage(LangFR)
	if core.EffectiveLanguage() != LangFR {
		t.Fatalf("EffectiveLanguage()=%q, want %q", core.EffectiveLanguage(), LangFR)
	}
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession: %v", err)
	}
	if capturedLang != "fr" {
		t.Fatalf("captured policy ResponseLanguage=%q, want \"fr\"", capturedLang)
	}
}

func TestIssue11ZeroMyGoInConfigAndRealtimeAdapters(t *testing.T) {
	dirs := []string{
		"../config",
		"../adapters/realtime/qwen",
		"../adapters/realtime/gemini",
		"../adapters/realtime/openai",
		"../adapters/realtime/doubao",
		"../adapters/realtime/custom",
	}
	fset := token.NewFileSet()
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("ReadDir(%s): %v", dir, err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			full := filepath.Join(dir, e.Name())
			f, err := parser.ParseFile(fset, full, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("ParseFile(%s): %v", full, err)
			}
			for _, imp := range f.Imports {
				p := strings.Trim(imp.Path.Value, `"`)
				if strings.Contains(p, "github.com/egoist/mygo") || strings.Contains(p, "internal/ui") {
					t.Fatalf("forbidden import %q in %s", p, full)
				}
			}
		}
	}
}
