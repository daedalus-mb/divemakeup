package ui

import (
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/buildflags"
	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
)

func TestPlatformVaultAndModelMatrixParity(t *testing.T) {
	allLangs := []Language{LangZH, LangZHTW, LangEN, LangJA, LangDE, LangKO, LangES, LangFR}
	catalog := config.PlatformCatalog()
	if len(catalog) != 11 {
		t.Fatalf("expected 11 canonical platforms, got %d", len(catalog))
	}

	vaultByKey := make(map[config.SecretKey]vendorVaultEntry, len(canonicalVendorVaultEntries))
	for _, entry := range canonicalVendorVaultEntries {
		vaultByKey[entry.Key] = entry
	}

	t.Run("vault_draft_and_8lang_label_parity", func(t *testing.T) {
		required := make([]config.SecretKey, 0, len(catalog)*2+2)
		addReq := func(sk config.SecretKey) {
			if sk == "" || slices.Contains(required, sk) {
				return
			}
			required = append(required, sk)
		}
		for _, spec := range catalog {
			addReq(spec.PrimaryKey)
			addReq(spec.SecondaryKey)
			addReq(spec.FallbackKey)
		}
		addReq(config.SecretKeyLocalLemonadeAPIKey)
		addReq(config.SecretKeyLocalOMLXAPIKey)

		for _, sk := range required {
			if !slices.Contains(allTrackedDraftSecretKeys, sk) {
				t.Errorf("allTrackedDraftSecretKeys missing required secret slot %q", sk)
			}
			entry, ok := vaultByKey[sk]
			if !ok {
				t.Errorf("canonicalVendorVaultEntries missing required secret slot %q", sk)
				continue
			}
			for _, lang := range allLangs {
				name := strings.TrimSpace(modelsV042Label(lang, entry.ID))
				if name == "" || name == entry.ID {
					t.Errorf("slot %q missing localized vendor name for lang=%q (key=%q got=%q)", sk, lang, entry.ID, name)
				}
				roles := strings.TrimSpace(modelsV042Label(lang, entry.Roles))
				if roles == "" || roles == entry.Roles {
					t.Errorf("slot %q missing localized role summary for lang=%q (key=%q got=%q)", sk, lang, entry.Roles, roles)
				}
			}
		}
	})

	t.Run("role_typed_model_presets_and_patch_overrides", func(t *testing.T) {
		base := config.DefaultConfig()
		base.Provider.WorkspaceID = ""
		base.Provider.CustomBaseURL = "https://initial.example/v1"
		base.Planner.Model = "initial-planner"
		base.Decision.StructuredModel = "initial-decision"

		for _, spec := range catalog {
			role, presets := config.PlatformPrimaryModelPresets(spec.ID)
			if len(presets) == 0 {
				t.Fatalf("platform %q has empty PlatformPrimaryModelPresets", spec.ID)
			}
			if role != config.PlatformModelRoleRealtime && role != config.PlatformModelRoleVisionPlanner {
				t.Fatalf("platform %q returned invalid model role %q", spec.ID, role)
			}

			customModel := "custom-model-" + string(spec.ID)
			patched, rolesEN, err := config.BuildPlatformConfigPatchWithModel(base, spec.ID, "", "", "", customModel)
			if err != nil {
				t.Fatalf("BuildPlatformConfigPatchWithModel(%s): %v", spec.ID, err)
			}
			if len(rolesEN) == 0 {
				t.Errorf("platform %q returned empty English role descriptions", spec.ID)
			}
			patchedDet, roleCodes, err := config.BuildPlatformConfigPatchDetailed(base, spec.ID, "", "", "", customModel)
			if err != nil {
				t.Fatalf("BuildPlatformConfigPatchDetailed(%s): %v", spec.ID, err)
			}
			if len(roleCodes) == 0 {
				t.Errorf("platform %q returned empty ActivatedRoleCode list", spec.ID)
			}
			for _, code := range roleCodes {
				for _, lang := range allLangs {
					lbl := strings.TrimSpace(localizedActivatedRole(lang, code))
					if lbl == "" || lbl == string(code) {
						t.Errorf("missing localized activated role for code=%q lang=%q got=%q", code, lang, lbl)
					}
				}
			}

			switch spec.ID {
			case config.PlatformBailian:
				if patched.Provider.QwenModel != customModel || patchedDet.Provider.QwenModel != customModel {
					t.Errorf("Bailian QwenModel=%q want %q", patched.Provider.QwenModel, customModel)
				}
			case config.PlatformGemini:
				if patched.Provider.GeminiModel != customModel {
					t.Errorf("Gemini GeminiModel=%q want %q", patched.Provider.GeminiModel, customModel)
				}
			case config.PlatformOpenAI:
				if patched.Provider.OpenAIModel != customModel {
					t.Errorf("OpenAI OpenAIModel=%q want %q", patched.Provider.OpenAIModel, customModel)
				}
			case config.PlatformDoubao:
				if patched.Provider.DoubaoModel != customModel {
					t.Errorf("Doubao DoubaoModel=%q want %q", patched.Provider.DoubaoModel, customModel)
				}
				// Ensure Doubao never leaks model ID into non-model fields.
				if patched.Provider.WorkspaceID == customModel ||
					patched.Provider.DoubaoVoice == customModel ||
					patched.Provider.CustomBaseURL == customModel ||
					patched.Provider.CustomModel == customModel ||
					patched.Planner.Model == customModel ||
					patched.Decision.StructuredModel == customModel {
					t.Fatalf("Doubao leaked selected model %q into non-model field: provider=%+v planner=%q decision=%q",
						customModel, patched.Provider, patched.Planner.Model, patched.Decision.StructuredModel)
				}
			default:
				if patched.Provider.CustomModel != customModel || patched.Planner.Model != customModel {
					t.Errorf("platform %q CustomModel=%q PlannerModel=%q want %q",
						spec.ID, patched.Provider.CustomModel, patched.Planner.Model, customModel)
				}
			}
		}
	})

	t.Run("vercel_vs_custom_gateway_host_isolation", func(t *testing.T) {
		secrets := newFakeSecretStore()
		_ = secrets.Set(config.SecretKeyCustomAPIKey, []byte("custom-host-a-token"))
		_ = secrets.Set(config.SecretKeyVercelGatewayAPIKey, []byte("vercel-gateway-token"))

		cfg := config.DefaultConfig()
		cfg.Provider.Active = config.ProviderCustom
		cfg.Provider.CustomBaseURL = "https://gateway-a.example/v1"
		cfg.Provider.CustomModel = "gpt-6.2-sol"

		st := NewSettingsState(mygoui.NewSignal(LangEN), cfg, true, nil)
		var cleared []config.SecretKey
		st.OnClearKey = func(sk config.SecretKey) error {
			cleared = append(cleared, sk)
			return secrets.Delete(sk)
		}

		// Switching CustomGateway to a different non-Vercel origin MUST clear SecretKeyCustomAPIKey
		// while preserving Vercel AI Gateway's strictly host-bound slot.
		didClear, err := st.ClearStaleKeyIfHostChanged(config.SecretKeyCustomAPIKey, "https://gateway-b.example/v1")
		if err != nil || !didClear {
			t.Fatalf("ClearStaleKeyIfHostChanged(CustomAPIKey -> gateway-b) = (%v, %v), want (true, nil)", didClear, err)
		}
		if !slices.Contains(cleared, config.SecretKeyCustomAPIKey) {
			t.Fatalf("expected SecretKeyCustomAPIKey cleared, got %v", cleared)
		}
		if has, _ := secrets.Has(config.SecretKeyCustomAPIKey); has {
			t.Fatal("stale SecretKeyCustomAPIKey remained after host switch")
		}
		if has, _ := secrets.Has(config.SecretKeyVercelGatewayAPIKey); !has {
			t.Fatal("VercelGatewayAPIKey must remain untouched when switching non-Vercel custom host")
		}

		// FallbackSecretKeyForCustomPrimary must NEVER cross Vercel key onto non-Vercel hosts.
		if fb := config.FallbackSecretKeyForCustomPrimary(config.ProviderConfig{
			CustomBaseURL: "https://ai-gateway.vercel.sh/v1",
		}); fb != config.SecretKeyVercelGatewayAPIKey {
			t.Fatalf("Vercel AI Gateway fallback=%q want %q", fb, config.SecretKeyVercelGatewayAPIKey)
		}
		if fb := config.FallbackSecretKeyForCustomPrimary(config.ProviderConfig{
			CustomBaseURL: "https://gateway-b.example/v1",
		}); fb != "" {
			t.Fatalf("non-Vercel custom host fallback=%q want empty (must never leak Vercel key)", fb)
		}
	})

	t.Run("refresh_all_key_statuses_covers_v071_slots", func(t *testing.T) {
		secrets := newFakeSecretStore()
		targets := []config.SecretKey{
			config.SecretKeyBigModelAPIKey,
			config.SecretKeyModelScopeAPIKey,
			config.SecretKeyVercelGatewayAPIKey,
			config.SecretKeyLocalLemonadeAPIKey,
			config.SecretKeyLocalOMLXAPIKey,
		}
		for _, sk := range targets {
			_ = secrets.Set(sk, []byte("dummy-token-"+string(sk)))
		}
		st := NewSettingsState(mygoui.NewSignal(LangEN), config.DefaultConfig(), false, nil)
		st.OnCheckKey = secrets.Has
		st.refreshAllKeyStatuses()
		for _, sk := range targets {
			sig := st.KeyVault.Configured[sk]
			if sig == nil || !sig.Peek() {
				t.Errorf("refreshAllKeyStatuses did not mark %q as configured", sk)
			}
		}
	})

	t.Run("cli_bridge_direct_vs_store_and_onboarding_sync", func(t *testing.T) {
		cfgPath := filepath.Join(t.TempDir(), "config.json")
		cfgStore, err := config.NewStore(cfgPath)
		if err != nil {
			t.Fatalf("NewStore: %v", err)
		}
		initCfg := config.DefaultConfig()
		initCfg.Provider.Active = config.ProviderMock
		if err := cfgStore.Save(initCfg); err != nil {
			t.Fatalf("Save: %v", err)
		}
		core := NewSessionCore(SessionCoreOptions{
			ConfigStore: cfgStore,
			Secrets:     newFakeSecretStore(),
		})
		defer core.Close()

		disp := NewUIDispatcher()
		defer disp.Close()
		langSig := mygoui.NewSignal(LangEN)
		onb := NewOnboardingUIState(langSig, control.DefaultOnboardingState(), control.PermissionSnapshot{})
		st := NewSettingsState(langSig, initCfg, false, nil)
		st.ModelsSub.Set(DetailPaneCLIBridge)

		app := &DesktopApp{
			Core:       core,
			Onboarding: onb,
			Settings:   st,
			Dispatcher: disp,
		}
		app.lastLang.Store(LangEN)

		if buildflags.IsStoreBuild() {
			// Store build: UI hides CLI bridge pane, falls back to Primary, and ApplyToConfig refuses non-empty CLIBridge.
			cliCfg := config.DefaultConfig()
			cliCfg.Planner.CLIBridge = config.CLIBridgeCodex
			cliCfg.Planner.CLIBridgeModel = "gpt-5.4-codex"
			cliCfg.Planner.CLIBridgeTier2OptIn = true
			sec := NewV030ModelSection(cliCfg)
			if sec.PlannerCLIBridge.Get() != "" || sec.PlannerCLIBridgeModel.Get() != "" {
				t.Fatalf("Store build NewV030ModelSection leaked CLI bridge: %q / %q", sec.PlannerCLIBridge.Get(), sec.PlannerCLIBridgeModel.Get())
			}
			sec.PlannerCLIBridge.Set("codex")
			sec.PlannerCLIBridgeModel.Set("gpt-5.4-codex")
			roundtrip := config.DefaultConfig()
			sec.ApplyToConfig(&roundtrip)
			if roundtrip.Planner.CLIBridge != config.CLIBridgeNone || roundtrip.Planner.CLIBridgeModel != "" {
				t.Fatalf("Store build ApplyToConfig persisted CLI bridge: %q / %q", roundtrip.Planner.CLIBridge, roundtrip.Planner.CLIBridgeModel)
			}

			mygoui.TakeTurn(t)
			st.ActiveTab.Set(TabModels)
			tt := mygoui.NewTester(func() { RenderSettings(st) }, 1040, 720)
			defer tt.Close()
			tt.Frame()
			if tt.HasText(v050Label(LangEN, "cli_bridge_title")) {
				t.Fatalf("Store build rendered CLI Bridge pane unexpectedly")
			}

			// Backend helper must also fail closed in Store build.
			app.commitVerifiedCLIBridgeSelection(app.cliProbeSeq.Add(1), OnboardingCLIAgent{
				ID: "codex", DisplayName: "Codex", Tier: 1, Installed: true, ReadOnlyVerified: true,
			}, false, "gpt-5.4-codex", nil)
			if got := core.Config().Planner.CLIBridge; got != config.CLIBridgeNone {
				t.Fatalf("Store build commitVerifiedCLIBridgeSelection wrote %q", got)
			}
			return
		}

		// Direct build: DetailPaneCLIBridge is visible, validates model IDs, and syncs Onboarding -> Settings.V030 immediately.
		mygoui.TakeTurn(t)
		st.ActiveTab.Set(TabModels)
		tt := mygoui.NewTester(func() { RenderSettings(st) }, 1040, 720)
		defer tt.Close()
		tt.Frame()
		if !tt.HasText(v050Label(LangEN, "cli_bridge_title")) {
			t.Fatalf("Direct build did not render CLI Bridge pane; texts=%v", tt.Texts())
		}

		// Invalid model IDs must be rejected without writing to disk.
		for _, bad := range []string{"-flag", "bad model", "a,b", strings.Repeat("x", 129)} {
			if err := config.ValidateCLIBridgeModelID(bad); err == nil {
				t.Errorf("ValidateCLIBridgeModelID(%q) succeeded, want error", bad)
			}
		}
		app.selectCLIAgent("codex", false, "-bad-model", nil)
		flushUIDispatcher(disp, WindowRoleOnboarding, WindowRoleSettings)
		if got := core.Config().Planner.CLIBridge; got != config.CLIBridgeNone {
			t.Fatalf("invalid CLI model mutated config to %q", got)
		}
		if gotMsg := onb.StatusMessage.Get(); gotMsg != v050Label(LangEN, "cli_bridge_model_invalid") {
			t.Fatalf("expected 8-lang invalid model notice on Onboarding, got %q", gotMsg)
		}
		if gotFb := st.FeedbackText.Get(); gotFb != v050Label(LangEN, "cli_bridge_model_invalid") {
			t.Fatalf("expected 8-lang invalid model notice on Settings, got %q", gotFb)
		}

		// Valid verified CLI selection persists and syncs Settings.V030 immediately.
		var trayCalls atomic.Int32
		seq := app.cliProbeSeq.Add(1)
		app.commitVerifiedCLIBridgeSelection(seq, OnboardingCLIAgent{
			ID: "codex", DisplayName: "Codex", Tier: 1, Installed: true, ReadOnlyVerified: true,
		}, false, "gpt-5.4-codex", func() { trayCalls.Add(1) })
		flushUIDispatcher(disp, WindowRoleOnboarding, WindowRoleSettings)

		savedCfg := core.Config()
		if savedCfg.Planner.CLIBridge != config.CLIBridgeCodex || savedCfg.Planner.CLIBridgeModel != "gpt-5.4-codex" {
			t.Fatalf("saved CLI bridge = (%q, %q), want (codex, gpt-5.4-codex)", savedCfg.Planner.CLIBridge, savedCfg.Planner.CLIBridgeModel)
		}
		if st.V030.PlannerCLIBridge.Get() != "codex" || st.V030.PlannerCLIBridgeModel.Get() != "gpt-5.4-codex" {
			t.Fatalf("Settings.V030 did not sync after CLI selection: (%q, %q)", st.V030.PlannerCLIBridge.Get(), st.V030.PlannerCLIBridgeModel.Get())
		}
		if trayCalls.Load() != 1 {
			t.Fatalf("expected tray refresh once after CLI selection, got %d", trayCalls.Load())
		}

		// ApplyToConfig preserves valid CLI bridge fields cleanly.
		var roundtrip config.Config
		roundtrip = config.DefaultConfig()
		st.V030.ApplyToConfig(&roundtrip)
		if roundtrip.Planner.CLIBridge != config.CLIBridgeCodex || roundtrip.Planner.CLIBridgeModel != "gpt-5.4-codex" {
			t.Fatalf("Direct ApplyToConfig lost CLI bridge fields: (%q, %q)", roundtrip.Planner.CLIBridge, roundtrip.Planner.CLIBridgeModel)
		}

		// Empty agentID disables CLI bridge and clears persisted + UI signals.
		app.selectCLIAgent("", false, "", func() { trayCalls.Add(1) })
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			flushUIDispatcher(disp, WindowRoleOnboarding, WindowRoleSettings)
			if core.Config().Planner.CLIBridge == config.CLIBridgeNone &&
				core.Config().Planner.CLIBridgeModel == "" &&
				st.V030.PlannerCLIBridge.Get() == "" &&
				st.V030.PlannerCLIBridgeModel.Get() == "" {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if core.Config().Planner.CLIBridge != config.CLIBridgeNone || core.Config().Planner.CLIBridgeModel != "" {
			t.Fatalf("disable CLI bridge left persisted config (%q, %q)", core.Config().Planner.CLIBridge, core.Config().Planner.CLIBridgeModel)
		}
		if st.V030.PlannerCLIBridge.Get() != "" || st.V030.PlannerCLIBridgeModel.Get() != "" {
			t.Fatalf("disable CLI bridge left Settings.V030 (%q, %q)", st.V030.PlannerCLIBridge.Get(), st.V030.PlannerCLIBridgeModel.Get())
		}

		// Pi P1-4: Clicking an unverified CLI card MUST NOT mutate PlannerCLIBridge before verification succeeds.
		st.V030.OnSelectCLIBridge = nil
		st.V030.SetCLIAgents([]OnboardingCLIAgent{
			{ID: "opencode", DisplayName: "OpenCode", Tier: 1, Installed: true, ReadOnlyVerified: false},
		})
		tt.Frame()
		if err := tt.Click("OpenCode"); err != nil {
			t.Fatalf("click unverified OpenCode card: %v", err)
		}
		tt.Frame()
		if st.V030.PlannerCLIBridge.Get() != "" {
			t.Fatalf("unverified CLI card mutated PlannerCLIBridge to %q before verification", st.V030.PlannerCLIBridge.Get())
		}
		var unverifiedRT config.Config
		unverifiedRT = config.DefaultConfig()
		st.V030.ApplyToConfig(&unverifiedRT)
		if unverifiedRT.Planner.CLIBridge != config.CLIBridgeNone {
			t.Fatalf("ApplyToConfig leaked unverified CLI bridge %q", unverifiedRT.Planner.CLIBridge)
		}
		if st.FeedbackText.Get() != v071Label(LangEN, "cli_bridge_no_launcher") {
			t.Fatalf("expected no-launcher feedback on unverified click, got %q", st.FeedbackText.Get())
		}
		if !tt.HasText(v071Label(LangEN, "cli_bridge_pending_hint")) {
			t.Fatalf("expected pending verification hint on unverified CLI detail pane; texts=%v", tt.Texts())
		}

		// Pi Shard A P1-2: Even when an agent carries cached ReadOnlyVerified=true, clicking its card
		// MUST NOT mutate PlannerCLIBridge or PlannerCLIBridgeModel before verification commits.
		st.V030.PlannerCLIBridge.Set("codex")
		st.V030.PlannerCLIBridgeModel.Set("gpt-5.4-codex")
		st.V030.SetCLIAgents([]OnboardingCLIAgent{
			{ID: "codex", DisplayName: "Codex", Tier: 1, Installed: true, ReadOnlyVerified: true},
			{ID: "claude", DisplayName: "Claude Code", Tier: 1, Installed: true, ReadOnlyVerified: true},
		})
		var deferredAgent, deferredModel string
		var deferredCalls int
		st.V030.OnSelectCLIBridge = func(agentID string, _ bool, modelID string) {
			deferredCalls++
			deferredAgent = agentID
			deferredModel = modelID
		}
		tt.Frame()
		if err := tt.Click("Claude Code"); err != nil {
			t.Fatalf("click verified Claude Code card: %v", err)
		}
		tt.Frame()
		if deferredCalls != 1 || deferredAgent != "claude" || deferredModel != "" {
			t.Fatalf("expected deferred OnSelectCLIBridge(claude, \"\"), got calls=%d (%q, %q)", deferredCalls, deferredAgent, deferredModel)
		}
		if st.V030.PlannerCLIBridge.Get() != "codex" || st.V030.PlannerCLIBridgeModel.Get() != "gpt-5.4-codex" {
			t.Fatalf("cached verified card mutated active signals before commit: (%q, %q)", st.V030.PlannerCLIBridge.Get(), st.V030.PlannerCLIBridgeModel.Get())
		}
		if !tt.HasText(v071Label(LangEN, "cli_bridge_pending_hint")) {
			t.Fatalf("expected pending hint while switching to cached verified CLI; texts=%v", tt.Texts())
		}
		// Clicking when OnSelectCLIBridge==nil must also leave active signals intact.
		st.V030.OnSelectCLIBridge = nil
		if err := tt.Click("Claude Code"); err != nil {
			t.Fatalf("click Claude Code without launcher: %v", err)
		}
		tt.Frame()
		if st.V030.PlannerCLIBridge.Get() != "codex" || st.V030.PlannerCLIBridgeModel.Get() != "gpt-5.4-codex" {
			t.Fatalf("nil launcher click mutated active signals: (%q, %q)", st.V030.PlannerCLIBridge.Get(), st.V030.PlannerCLIBridgeModel.Get())
		}
		if st.FeedbackText.Get() != v071Label(LangEN, "cli_bridge_no_launcher") {
			t.Fatalf("expected no-launcher feedback on cached verified click, got %q", st.FeedbackText.Get())
		}

		// RoleCodePrimaryVision must be localized in all 8 languages.
		for _, lang := range AllConcreteLanguages() {
			got := localizedActivatedRole(lang, config.RoleCodePrimaryVision)
			if strings.TrimSpace(got) == "" || got == string(config.RoleCodePrimaryVision) {
				t.Fatalf("missing localized RoleCodePrimaryVision for %s: %q", lang, got)
			}
		}
	})
}
