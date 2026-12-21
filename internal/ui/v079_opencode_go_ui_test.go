package ui

import (
	"slices"
	"strings"
	"testing"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
)

func TestV079_OpenCodeGoOnboardingPresetsCustomAndSave(t *testing.T) {
	mygoui.TakeTurn(t)
	langSig := mygoui.NewSignal(LangEN)
	st := NewOnboardingUIState(langSig, control.OnboardingState{Step: control.OnboardingStepProviderSetup}, control.PermissionSnapshot{})
	st.ChooseAISubview.Set("multi_platform")
	st.SelectedPlatform.Set(config.PlatformBailian)
	st.SelectedModel.Set(firstPlatformPreset(config.PlatformBailian))

	var gotPlatform config.PlatformID
	var gotKey, gotModel string
	verifyCalls := 0
	st.OnVerifyAndApplyPlatformWithModel = func(p config.PlatformID, k1, _k2, _reg, _ws, _url, model string) {
		verifyCalls++
		gotPlatform = p
		gotKey = k1
		gotModel = model
	}

	tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 760, 660)
	defer tt.Close()
	tt.Frame()

	// OpenCode Go must be shown directly inside the multi_platform subview.
	ocLabel := platformDisplayLabel(config.PlatformOpenCodeGo, LangEN)
	if !tt.HasText(ocLabel) {
		t.Fatalf("expected OpenCode Go pill %q in multi_platform subview, texts=%v", ocLabel, tt.Texts())
	}
	if err := tt.Click(ocLabel); err != nil {
		t.Fatalf("click OpenCode Go pill: %v", err)
	}
	tt.Frame()

	if st.SelectedPlatform.Get() != config.PlatformOpenCodeGo {
		t.Fatalf("SelectedPlatform = %q, want %q", st.SelectedPlatform.Get(), config.PlatformOpenCodeGo)
	}
	if st.SelectedModel.Get() != "deepseek-v4.1-flash" {
		t.Fatalf("default model = %q, want deepseek-v4.1-flash", st.SelectedModel.Get())
	}
	if st.CustomModelDraft.Get() != "" {
		t.Fatalf("expected CustomModelDraft cleared on platform switch, got %q", st.CustomModelDraft.Get())
	}

	// Verify preset pills (including glm-5.4, kimi-k3.1-pro, minimax-m4) and custom model input exist.
	for _, wantPreset := range []string{"deepseek-v4.1-flash", "glm-5.4", "kimi-k3.1-pro", "minimax-m4"} {
		if !tt.HasText(wantPreset) {
			t.Fatalf("missing OpenCode Go preset %q, texts=%v", wantPreset, tt.Texts())
		}
	}
	if _, ok := tt.Find(v070For(LangEN).OnbCustomModelLabel); !ok {
		t.Fatalf("missing custom model input label %q", v070For(LangEN).OnbCustomModelLabel)
	}

	// Selecting a preset updates SelectedModel cleanly.
	if err := tt.Click("glm-5.4"); err != nil {
		t.Fatalf("click glm-5.4 preset: %v", err)
	}
	tt.Frame()
	if st.SelectedModel.Get() != "glm-5.4" {
		t.Fatalf("SelectedModel after preset click = %q, want glm-5.4", st.SelectedModel.Get())
	}

	// Typing a custom model overrides preset and passes through to the verify/apply callback.
	st.APIKeyDraft.Set("oc-go-dummy-key")
	st.CustomModelDraft.Set("custom-opencode-model")
	tt.Frame()
	if err := tt.Click(v070For(LangEN).OnbVerifyAndApplyBtn); err != nil {
		t.Fatalf("click Verify & Apply: %v", err)
	}
	tt.Frame()
	if verifyCalls != 1 || gotPlatform != config.PlatformOpenCodeGo || gotKey != "oc-go-dummy-key" || gotModel != "custom-opencode-model" {
		t.Fatalf("unexpected verify callback: calls=%d plat=%q keySet=%v model=%q", verifyCalls, gotPlatform, gotKey != "", gotModel)
	}

	// Verify config patch maps OpenCode Go to SecretKeyOpenCodeGoAPIKey & canonical BaseURL.
	spec, ok := config.LookupPlatform(config.PlatformOpenCodeGo)
	if !ok {
		t.Fatal("LookupPlatform(PlatformOpenCodeGo) returned false")
	}
	if spec.PrimaryKey != config.SecretKeyOpenCodeGoAPIKey {
		t.Fatalf("PrimaryKey = %q, want %q", spec.PrimaryKey, config.SecretKeyOpenCodeGoAPIKey)
	}
	if spec.DefaultBaseURL != "https://opencode.ai/inference/go/v1" {
		t.Fatalf("DefaultBaseURL = %q, want https://opencode.ai/inference/go/v1", spec.DefaultBaseURL)
	}
	patched, _, err := config.BuildPlatformConfigPatchDetailed(config.DefaultConfig(), config.PlatformOpenCodeGo, "", "", "", gotModel)
	if err != nil {
		t.Fatalf("BuildPlatformConfigPatchDetailed(PlatformOpenCodeGo): %v", err)
	}
	if patched.Provider.CustomBaseURL != "https://opencode.ai/inference/go/v1" || patched.Provider.CustomModel != "custom-opencode-model" {
		t.Fatalf("unexpected patched provider: base=%q model=%q", patched.Provider.CustomBaseURL, patched.Provider.CustomModel)
	}
}

func TestV079_OpenCodeGoConsentVaultAndDiagnostics(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg, _, err := config.BuildPlatformConfigPatchDetailed(cfg, config.PlatformOpenCodeGo, "", "", "", "deepseek-v4.1-flash")
	if err != nil {
		t.Fatalf("BuildPlatformConfigPatchDetailed: %v", err)
	}

	providers := RequiredThirdPartyAIProviders(cfg)
	var found *ThirdPartyAIProviderInfo
	for i := range providers {
		if providers[i].ID == "opencode" {
			found = &providers[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("expected provider ID 'opencode' in RequiredThirdPartyAIProviders, got %+v", providers)
	}
	if found.DisplayName != "OpenCode Go (opencode.ai)" {
		t.Fatalf("DisplayName = %q, want %q", found.DisplayName, "OpenCode Go (opencode.ai)")
	}
	if found.EndpointHost != "opencode.ai" {
		t.Fatalf("EndpointHost = %q, want opencode.ai", found.EndpointHost)
	}

	// Key vault ordering places OpenCode Go immediately after OpenRouter.
	idxOR := slices.IndexFunc(canonicalVendorVaultEntries, func(e vendorVaultEntry) bool {
		return e.Key == config.SecretKeyOpenRouterAPIKey
	})
	idxOC := slices.IndexFunc(canonicalVendorVaultEntries, func(e vendorVaultEntry) bool {
		return e.Key == config.SecretKeyOpenCodeGoAPIKey
	})
	if idxOR < 0 || idxOC != idxOR+1 {
		t.Fatalf("expected SecretKeyOpenCodeGoAPIKey directly after SecretKeyOpenRouterAPIKey in canonicalVendorVaultEntries (idxOR=%d idxOC=%d)", idxOR, idxOC)
	}

	// Sanitized support report tracks SecretKeyOpenCodeGoAPIKey slot.
	rep := BuildSanitizedSupportReport(cfg, control.PermissionSnapshot{}, 1, func(sk config.SecretKey) bool {
		return sk == config.SecretKeyOpenCodeGoAPIKey
	}, nil)
	if !rep.ConfiguredKeySlots[string(config.SecretKeyOpenCodeGoAPIKey)] {
		t.Fatalf("expected ConfiguredKeySlots[%q]=true, got %+v", config.SecretKeyOpenCodeGoAPIKey, rep.ConfiguredKeySlots)
	}
	if rep.AppVersion != "0.7.10" {
		t.Fatalf("SanitizedSupportReport.AppVersion = %q, want 0.7.10", rep.AppVersion)
	}
}

func TestV079_OpenCodeGoAll8Locales(t *testing.T) {
	allLangs := []Language{LangZH, LangZHTW, LangEN, LangJA, LangDE, LangKO, LangES, LangFR}
	for _, lang := range allLangs {
		if got := platformDisplayLabel(config.PlatformOpenCodeGo, lang); strings.TrimSpace(got) == "" || got == string(config.PlatformOpenCodeGo) {
			t.Errorf("lang=%s platformDisplayLabel(PlatformOpenCodeGo) = %q", lang, got)
		}
		if got := v050Label(lang, "vendor_opencode_go"); strings.TrimSpace(got) == "" || got == "vendor_opencode_go" {
			t.Errorf("lang=%s vendor_opencode_go missing/empty: %q", lang, got)
		}
		if got := v050Label(lang, "roles_opencode_go"); strings.TrimSpace(got) == "" || got == "roles_opencode_go" {
			t.Errorf("lang=%s roles_opencode_go missing/empty: %q", lang, got)
		}
		if got := vendorDisplayName(lang, config.SecretKeyOpenCodeGoAPIKey); got != "OpenCode Go" {
			t.Errorf("lang=%s vendorDisplayName(SecretKeyOpenCodeGoAPIKey) = %q, want OpenCode Go", lang, got)
		}
		if sub := v070For(lang).OnbCardMultiSub; !strings.Contains(sub, "OpenCode Go") {
			t.Errorf("lang=%s OnbCardMultiSub missing OpenCode Go: %q", lang, sub)
		}
		if lbl := v070For(lang).OnbShowAllPlatformsBtn; !strings.Contains(lbl, "11") {
			t.Errorf("lang=%s OnbShowAllPlatformsBtn expected 11: %q", lang, lbl)
		}
	}
}
