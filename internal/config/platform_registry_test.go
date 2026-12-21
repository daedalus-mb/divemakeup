package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestV070PlatformRegistrySingleSourceOfTruth(t *testing.T) {
	// New secret slots must be allowlisted, tracked, host-bound, and labeled.
	newSlots := []SecretKey{
		SecretKeyBigModelAPIKey,
		SecretKeyModelScopeAPIKey,
		SecretKeyVercelGatewayAPIKey,
		SecretKeyOpenCodeGoAPIKey,
	}
	tracked := AllTrackedSecretKeys()
	hostBound := HostBoundSecretSlots()
	for _, k := range newSlots {
		if !k.Valid() {
			t.Errorf("new secret slot %q is not Valid()", k)
		}
		if !slices.Contains(tracked, k) {
			t.Errorf("new secret slot %q missing from AllTrackedSecretKeys()", k)
		}
		if !slices.Contains(hostBound, k) {
			t.Errorf("new secret slot %q missing from HostBoundSecretSlots()", k)
		}
		if label := TargetVendorLabelForSecretKey(k); label == "" {
			t.Errorf("new secret slot %q missing vendor label", k)
		}
	}
	// Resume handle must never be tracked as an API key slot.
	if slices.Contains(tracked, SecretKeyGeminiResumeHandle) {
		t.Fatal("SecretKeyGeminiResumeHandle must not appear in AllTrackedSecretKeys()")
	}
	// All tracked keys must be unique and valid.
	seen := make(map[SecretKey]bool, len(tracked))
	for _, k := range tracked {
		if !k.Valid() {
			t.Errorf("tracked key %q is not Valid()", k)
		}
		if seen[k] {
			t.Errorf("duplicate key %q in AllTrackedSecretKeys()", k)
		}
		seen[k] = true
		if TargetVendorLabelForSecretKey(k) == "" {
			t.Errorf("tracked key %q missing TargetVendorLabelForSecretKey()", k)
		}
	}
	if TargetVendorLabelForSecretKey(SecretKey("provider.unknown.api_key")) != "" {
		t.Fatal("unknown secret key should return empty vendor label")
	}

	// Catalog must contain all 11 platforms with honest capability flags.
	cat := PlatformCatalog()
	if len(cat) != 11 {
		t.Fatalf("expected 11 platforms in PlatformCatalog(), got %d", len(cat))
	}
	// Mutating returned catalog must not mutate global registry.
	cat[0].OfficialHosts[0] = "tampered.example"
	fresh, ok := LookupPlatform(PlatformBailian)
	if !ok || fresh.OfficialHosts[0] != "dashscope.aliyuncs.com" {
		t.Fatalf("PlatformCatalog mutation leaked into registry: %+v", fresh.OfficialHosts)
	}

	bailian, ok := LookupPlatform(PlatformBailian)
	if !ok || !bailian.SupportsRealtimeWS || bailian.SupportsSpeechStandalone || !bailian.DefaultForChinese {
		t.Fatalf("unexpected bailian spec: %+v", bailian)
	}
	gemini, ok := LookupPlatform(PlatformGemini)
	if !ok || !gemini.SupportsRealtimeWS || !gemini.FreeTierAvailable || !gemini.DefaultForGlobal {
		t.Fatalf("unexpected gemini spec: %+v", gemini)
	}
	openai, ok := LookupPlatform(PlatformOpenAI)
	if !ok || !openai.SupportsRealtimeWS || !openai.SupportsSpeechStandalone {
		t.Fatalf("unexpected openai spec: %+v", openai)
	}
	doubao, ok := LookupPlatform(PlatformDoubao)
	if !ok || !doubao.RequiresDualKey || doubao.PrimaryKey != SecretKeyDoubaoAPIKey || doubao.SecondaryKey != SecretKeyVolcArkAPIKey {
		t.Fatalf("unexpected doubao spec: %+v", doubao)
	}
	sf, ok := LookupPlatform(PlatformSiliconFlow)
	if !ok || sf.SupportsRealtimeWS || !sf.FreeTierAvailable {
		t.Fatalf("unexpected siliconflow spec: %+v", sf)
	}
	ds, ok := LookupPlatform(PlatformDeepSeek)
	if !ok || ds.SupportsRealtimeWS || ds.SupportsSpeechStandalone {
		t.Fatalf("unexpected deepseek spec: %+v", ds)
	}
	or, ok := LookupPlatform(PlatformOpenRouter)
	if !ok || or.SupportsRealtimeWS || !or.FreeTierAvailable {
		t.Fatalf("unexpected openrouter spec: %+v", or)
	}
	ocg, ok := LookupPlatform(PlatformOpenCodeGo)
	if !ok || ocg.SupportsRealtimeWS || ocg.SupportsSpeechStandalone || ocg.FreeTierAvailable || ocg.PrimaryKey != SecretKeyOpenCodeGoAPIKey || ocg.DefaultBaseURL != "https://opencode.ai/inference/go/v1" {
		t.Fatalf("unexpected opencode_go spec: %+v", ocg)
	}
	bm, ok := LookupPlatform(PlatformBigModel)
	if !ok || bm.SupportsRealtimeWS || bm.VideoFCWarning == "" {
		t.Fatalf("unexpected bigmodel spec: %+v", bm)
	}
	ms, ok := LookupPlatform(PlatformModelScope)
	if !ok || ms.SupportsRealtimeWS || !ms.FreeTierAvailable || !strings.Contains(strings.ToLower(ms.Caveat), "real-name") {
		t.Fatalf("unexpected modelscope spec: %+v", ms)
	}
	cg, ok := LookupPlatform(PlatformCustomGateway)
	if !ok || !cg.KeyOptional || cg.PrimaryKey != SecretKeyVercelGatewayAPIKey || cg.FallbackKey != SecretKeyCustomAPIKey {
		t.Fatalf("unexpected custom_gateway spec: %+v", cg)
	}
}

func TestV070VendorFallbackNewHostsAndStrictHTTPSOnly(t *testing.T) {
	cases := []struct {
		raw  string
		want SecretKey
	}{
		{"https://open.bigmodel.cn/api/paas/v4", SecretKeyBigModelAPIKey},
		{"https://api-inference.modelscope.cn/v1", SecretKeyModelScopeAPIKey},
		{"https://ai-gateway.vercel.sh/v1", SecretKeyVercelGatewayAPIKey},
		{"https://api.siliconflow.com/v1", SecretKeySiliconFlowAPIKey},
		{"https://api.anthropic.com/v1", SecretKeyAnthropicAPIKey},
		{"https://api.groq.com/openai/v1", SecretKeyGroqAPIKey},
		{"https://ark.cn-beijing.volces.com/api/v3", SecretKeyVolcArkAPIKey},
		// Strictly isolated / rejected:
		{"https://openspeech.bytedance.com/api/v3/realtime", ""},
		{"http://open.bigmodel.cn/api/paas/v4", ""},
		{"http://api-inference.modelscope.cn/v1", ""},
		{"http://ai-gateway.vercel.sh/v1", ""},
		{"http://192.168.1.50:11434/v1", ""},
		{"http://10.0.0.2:8000/v1", ""},
		{"https://open.bigmodel.cn:8443/api/paas/v4", ""},
		{"https://open.bigmodel.cn.evil.example/api/paas/v4", ""},
	}
	for _, tc := range cases {
		if got := VendorFallbackSecretKeyForURL(tc.raw); got != tc.want {
			t.Errorf("VendorFallbackSecretKeyForURL(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestV070PrefixHintsAndAdvisoryNoSecretLeak(t *testing.T) {
	secretSuffix := "SUPER_SECRET_DO_NOT_ECHO_987654"
	pid, hint := HintPlatformForKeyPrefix("sk-sp-" + secretSuffix)
	if pid != PlatformBailian || !strings.Contains(hint, "Coding Plan") || strings.Contains(hint, secretSuffix) {
		t.Fatalf("unexpected Coding Plan hint: pid=%q hint=%q", pid, hint)
	}
	if p, h := HintPlatformForKeyPrefix("AIza" + secretSuffix); p != PlatformGemini || strings.Contains(h, secretSuffix) {
		t.Fatalf("unexpected Gemini hint: p=%q h=%q", p, h)
	}
	if p, h := HintPlatformForKeyPrefix("sk-or-v1-" + secretSuffix); p != PlatformOpenRouter || strings.Contains(h, secretSuffix) {
		t.Fatalf("unexpected OpenRouter hint: p=%q h=%q", p, h)
	}
	if p, h := HintPlatformForKeyPrefix("sk-proj-" + secretSuffix); p != PlatformOpenAI || strings.Contains(h, secretSuffix) {
		t.Fatalf("unexpected OpenAI hint: p=%q h=%q", p, h)
	}
	if p, h := HintPlatformForKeyPrefix("sk-" + secretSuffix); p != "" || h == "" || strings.Contains(h, secretSuffix) {
		t.Fatalf("generic sk- should be ambiguous soft hint without echoing secret: p=%q h=%q", p, h)
	}

	adv := CheckAPIKeyPrefixAdvisory(SecretKeyQwenAPIKey, []byte("sk-sp-"+secretSuffix))
	if adv == "" || !strings.Contains(adv, "Coding Plan") || !strings.Contains(adv, "401") || strings.Contains(adv, secretSuffix) {
		t.Fatalf("unexpected Bailian sk-sp- advisory: %q", adv)
	}
	advMismatch := CheckAPIKeyPrefixAdvisory(SecretKeyBigModelAPIKey, []byte("AIza"+secretSuffix))
	if advMismatch == "" || !strings.Contains(advMismatch, "google") || strings.Contains(advMismatch, secretSuffix) {
		t.Fatalf("unexpected BigModel mismatch advisory: %q", advMismatch)
	}
	if advEmpty := CheckAPIKeyPrefixAdvisory(SecretKeyOpenAIAPIKey, []byte("sk-proj-"+secretSuffix)); advEmpty != "" {
		t.Fatalf("matching OpenAI prefix should produce empty advisory, got %q", advEmpty)
	}
}

func TestV070BuildPlatformConfigPatchAllPlatforms(t *testing.T) {
	base := DefaultConfig()
	for _, spec := range PlatformCatalog() {
		cfg, roles, err := BuildPlatformConfigPatch(base, spec.ID, "", "", "")
		if err != nil {
			t.Errorf("BuildPlatformConfigPatch(%q) failed: %v", spec.ID, err)
			continue
		}
		if len(roles) == 0 {
			t.Errorf("BuildPlatformConfigPatch(%q) returned empty roles", spec.ID)
		}
		if err := cfg.Validate(); err != nil {
			t.Errorf("BuildPlatformConfigPatch(%q) produced invalid config: %v", spec.ID, err)
		}
	}

	// Bailian intl region switches both realtime and HTTP URLs honestly without enabling speech.
	intlCfg, _, err := BuildPlatformConfigPatch(base, PlatformBailian, "intl", "", "ws-abc123")
	if err != nil {
		t.Fatalf("Bailian intl failed: %v", err)
	}
	if intlCfg.Provider.QwenRegion != QwenRegionIntl || intlCfg.Provider.WorkspaceID != "ws-abc123" ||
		intlCfg.Speech.STTEnabled || intlCfg.Speech.TTSEnabled ||
		!strings.Contains(intlCfg.Planner.BaseURL, "dashscope-intl.aliyuncs.com") {
		t.Fatalf("unexpected Bailian intl config: provider=%+v planner=%+v speech=%+v", intlCfg.Provider, intlCfg.Planner, intlCfg.Speech)
	}
	if _, _, err := BuildPlatformConfigPatch(base, PlatformBailian, "us", "", ""); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for unverified bailian us region, got %v", err)
	}

	// Custom gateway honors LAN HTTP only when Privacy.AllowLANPlaintextHTTP is opted in.
	if _, _, err := BuildPlatformConfigPatch(base, PlatformCustomGateway, "", "http://192.168.1.50:11434/v1", ""); !errors.Is(err, ErrDisallowedEndpoint) {
		t.Fatalf("expected ErrDisallowedEndpoint for LAN HTTP without opt-in, got %v", err)
	}
	lanBase := base.Clone()
	lanBase.Privacy.AllowLANPlaintextHTTP = true
	lanCfg, _, err := BuildPlatformConfigPatch(lanBase, PlatformCustomGateway, "", "http://192.168.1.50:11434/v1", "")
	if err != nil || lanCfg.Provider.CustomBaseURL != "http://192.168.1.50:11434/v1" {
		t.Fatalf("expected opted-in LAN HTTP custom gateway to succeed, cfg=%+v err=%v", lanCfg.Provider, err)
	}

	// Switching away from BigModel (GLM-5V-Turbo) MUST reset/replace stale vendor model on ModelScope & CustomGateway.
	bmCfg, _, err := BuildPlatformConfigPatch(base, PlatformBigModel, "", "", "")
	if err != nil || bmCfg.Provider.CustomModel != "GLM-5V-Turbo" {
		t.Fatalf("expected BigModel preset model GLM-5V-Turbo, got %q err=%v", bmCfg.Provider.CustomModel, err)
	}
	msCfg, _, err := BuildPlatformConfigPatch(bmCfg, PlatformModelScope, "", "", "")
	if err != nil || msCfg.Provider.CustomModel != "Qwen/Qwen3-VL-8B-Instruct" {
		t.Fatalf("expected ModelScope to replace stale GLM-5V-Turbo with Qwen/Qwen3-VL-8B-Instruct, got %q err=%v", msCfg.Provider.CustomModel, err)
	}
	cgCfg, _, err := BuildPlatformConfigPatch(bmCfg, PlatformCustomGateway, "", "https://ai-gateway.vercel.sh/v1", "")
	if err != nil || cgCfg.Provider.CustomModel == "GLM-5V-Turbo" || cgCfg.Provider.CustomModel != DefaultCustomModel {
		t.Fatalf("expected CustomGateway to reset stale GLM-5V-Turbo to neutral default %s, got %q err=%v", DefaultCustomModel, cgCfg.Provider.CustomModel, err)
	}
	legacyCG := base.Clone()
	legacyCG.Provider.CustomModel = "gpt-4o-mini"
	cgLegacyKeep, _, err := BuildPlatformConfigPatch(legacyCG, PlatformCustomGateway, "", "https://ai-gateway.vercel.sh/v1", "")
	if err != nil || cgLegacyKeep.Provider.CustomModel != "gpt-4o-mini" {
		t.Fatalf("expected CustomGateway to preserve legacy gpt-4o-mini, got %q err=%v", cgLegacyKeep.Provider.CustomModel, err)
	}
	customModelBase := base.Clone()
	customModelBase.Provider.CustomModel = "my-org/custom-vlm-7b"
	cgKeep, _, err := BuildPlatformConfigPatch(customModelBase, PlatformCustomGateway, "", "https://ai-gateway.vercel.sh/v1", "")
	if err != nil || cgKeep.Provider.CustomModel != "my-org/custom-vlm-7b" {
		t.Fatalf("expected CustomGateway to preserve user custom model, got %q err=%v", cgKeep.Provider.CustomModel, err)
	}
}

func TestV071RoleTypedPresetsLayoutAndStructuredCodes(t *testing.T) {
	// Global DefaultSTTModel must stay whisper-1 while OpenAI platform uses gpt-4o-mini-transcribe.
	if DefaultSTTModel != "whisper-1" {
		t.Fatalf("DefaultSTTModel must remain whisper-1, got %q", DefaultSTTModel)
	}
	if oa, ok := LookupPlatform(PlatformOpenAI); !ok || oa.STTModel != "gpt-4o-mini-transcribe" {
		t.Fatalf("OpenAI STTModel mismatch: ok=%v stt=%q", ok, oa.STTModel)
	}

	// 2+2 Onboarding layout helpers partition all 11 platforms cleanly.
	multi := MultiModelPlatformIDs()
	single := SingleAPIPlatformIDs()
	if len(multi) != 5 || len(single) != 6 {
		t.Fatalf("expected 5 multi + 6 single platforms, got %d + %d", len(multi), len(single))
	}
	seenPlat := make(map[PlatformID]bool, 11)
	for _, id := range append(slices.Clone(multi), single...) {
		if seenPlat[id] {
			t.Fatalf("duplicate platform %q across MultiModel/SingleAPI lists", id)
		}
		if _, ok := LookupPlatform(id); !ok {
			t.Fatalf("unknown platform %q in layout lists", id)
		}
		seenPlat[id] = true
	}
	if len(seenPlat) != 11 {
		t.Fatalf("expected 11 unique platforms across layout lists, got %d", len(seenPlat))
	}

	// All 11 platforms expose non-empty strictly role-typed primary presets; slices are defensive copies.
	realtimeSet := map[PlatformID]bool{
		PlatformBailian: true,
		PlatformGemini:  true,
		PlatformOpenAI:  true,
		PlatformDoubao:  true,
	}
	for _, spec := range PlatformCatalog() {
		role, presets := PlatformPrimaryModelPresets(spec.ID)
		if len(presets) == 0 {
			t.Fatalf("platform %q has empty PlatformPrimaryModelPresets", spec.ID)
		}
		if realtimeSet[spec.ID] {
			if role != PlatformModelRoleRealtime {
				t.Fatalf("platform %q expected role %q, got %q", spec.ID, PlatformModelRoleRealtime, role)
			}
			// Mutating returned slice must not pollute future calls.
			presets[0] = "tampered"
			_, fresh := PlatformPrimaryModelPresets(spec.ID)
			if fresh[0] == "tampered" {
				t.Fatalf("PlatformPrimaryModelPresets(%q) leaked mutable slice", spec.ID)
			}
		} else if role != PlatformModelRoleVisionPlanner {
			t.Fatalf("platform %q expected role %q, got %q", spec.ID, PlatformModelRoleVisionPlanner, role)
		}
		plannerPresets := PlatformPlannerModelPresets(spec.ID)
		if spec.ID == PlatformDoubao {
			if len(plannerPresets) != 0 {
				t.Fatalf("Doubao Voice must not expose Ark planner presets under primary key, got %v", plannerPresets)
			}
		} else if len(plannerPresets) == 0 {
			t.Fatalf("platform %q expected non-empty PlatformPlannerModelPresets", spec.ID)
		}
	}
	if role, presets := PlatformPrimaryModelPresets("nonexistent"); role != "" || len(presets) != 0 {
		t.Fatalf("unknown platform should return empty role/presets, got %q %v", role, presets)
	}

	// ModelScope spec now has populated VisionModel/VisionModels/PlannerModel/DecisionModel.
	msSpec, ok := LookupPlatform(PlatformModelScope)
	if !ok || msSpec.VisionModel != "Qwen/Qwen3-VL-8B-Instruct" || len(msSpec.VisionModels) < 2 || msSpec.PlannerModel == "" || msSpec.DecisionModel == "" {
		t.Fatalf("ModelScope spec incomplete: %+v", msSpec)
	}

	// BuildPlatformConfigPatchWithModel & Detailed honor selectedModel per role & reject bad inputs.
	base := DefaultConfig()
	if _, _, err := BuildPlatformConfigPatchWithModel(base, PlatformOpenAI, "", "", "", "bad\nmodel"); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for control char selectedModel, got %v", err)
	}
	if _, _, err := BuildPlatformConfigPatchWithModel(base, PlatformOpenAI, "", "", "", strings.Repeat("x", 129)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for >128 byte selectedModel, got %v", err)
	}

	modelCases := []struct {
		id         PlatformID
		selected   string
		wantCodes  []ActivatedRoleCode
		checkField func(t *testing.T, cfg Config)
	}{
		{
			PlatformBailian, "  qwen3.5-omni-flash-realtime  ",
			[]ActivatedRoleCode{RoleCodeRealtimeVoiceScreen, RoleCodeDecision, RoleCodePlanner},
			func(t *testing.T, cfg Config) {
				if cfg.Provider.QwenModel != "qwen3.5-omni-flash-realtime" {
					t.Fatalf("QwenModel=%q", cfg.Provider.QwenModel)
				}
			},
		},
		{
			PlatformGemini, "gemini-3.8-live",
			[]ActivatedRoleCode{RoleCodeRealtimeVoiceScreen, RoleCodeDecision, RoleCodePlanner},
			func(t *testing.T, cfg Config) {
				if cfg.Provider.GeminiModel != "gemini-3.8-live" {
					t.Fatalf("GeminiModel=%q", cfg.Provider.GeminiModel)
				}
			},
		},
		{
			PlatformOpenAI, "gpt-realtime-2.1-mini",
			[]ActivatedRoleCode{RoleCodeRealtimeVoiceScreen, RoleCodeDecision, RoleCodePlanner, RoleCodeSpeechSTTTTS},
			func(t *testing.T, cfg Config) {
				if cfg.Provider.OpenAIModel != "gpt-realtime-2.1-mini" || cfg.Speech.STTModel != "gpt-4o-mini-transcribe" {
					t.Fatalf("OpenAIModel=%q STT=%q", cfg.Provider.OpenAIModel, cfg.Speech.STTModel)
				}
			},
		},
		{
			PlatformDoubao, "Doubao-Seed-Realtime-1.0",
			[]ActivatedRoleCode{RoleCodeDoubaoVoiceOnly, RoleCodeDoubaoArkOptional},
			func(t *testing.T, cfg Config) {
				if cfg.Provider.DoubaoModel != "Doubao-Seed-Realtime-1.0" {
					t.Fatalf("DoubaoModel=%q", cfg.Provider.DoubaoModel)
				}
			},
		},
		{
			PlatformOpenRouter, "anthropic/claude-sonnet-5-5",
			[]ActivatedRoleCode{RoleCodeDecision, RoleCodePlanner},
			func(t *testing.T, cfg Config) {
				if cfg.Provider.CustomModel != "anthropic/claude-sonnet-5-5" || cfg.Planner.Model != "anthropic/claude-sonnet-5-5" {
					t.Fatalf("OpenRouter Custom=%q Planner=%q", cfg.Provider.CustomModel, cfg.Planner.Model)
				}
			},
		},
		{
			PlatformOpenCodeGo, "glm-5.4",
			[]ActivatedRoleCode{RoleCodeVisionGrounding, RoleCodeDecision, RoleCodePlanner},
			func(t *testing.T, cfg Config) {
				if cfg.Provider.CustomModel != "glm-5.4" || cfg.Grounding.Model != "glm-5.4" || !cfg.Grounding.Enabled || cfg.Planner.Model != "glm-5.4" || !cfg.Planner.SendImage {
					t.Fatalf("OpenCodeGo Custom=%q Grounding=%+v Planner=%+v", cfg.Provider.CustomModel, cfg.Grounding, cfg.Planner)
				}
			},
		},
		{
			PlatformSiliconFlow, "Qwen/Qwen3-VL-32B-Instruct",
			[]ActivatedRoleCode{RoleCodeVisionGrounding, RoleCodeDecision, RoleCodePlanner},
			func(t *testing.T, cfg Config) {
				if cfg.Provider.CustomModel != "Qwen/Qwen3-VL-32B-Instruct" || cfg.Grounding.Model != "Qwen/Qwen3-VL-32B-Instruct" || cfg.Planner.Model != "Qwen/Qwen3-VL-32B-Instruct" {
					t.Fatalf("SiliconFlow Custom=%q Grounding=%q Planner=%q", cfg.Provider.CustomModel, cfg.Grounding.Model, cfg.Planner.Model)
				}
			},
		},
		{
			PlatformDeepSeek, "deepseek-v4-pro",
			[]ActivatedRoleCode{RoleCodeDecision, RoleCodePlanner},
			func(t *testing.T, cfg Config) {
				if cfg.Provider.CustomModel != "deepseek-v4-pro" || cfg.Planner.Model != "deepseek-v4-pro" {
					t.Fatalf("DeepSeek Custom=%q Planner=%q", cfg.Provider.CustomModel, cfg.Planner.Model)
				}
			},
		},
		{
			PlatformBigModel, "GLM-5.4",
			[]ActivatedRoleCode{RoleCodeDecision, RoleCodePlanner},
			func(t *testing.T, cfg Config) {
				if cfg.Provider.CustomModel != "GLM-5.4" || cfg.Planner.Model != "GLM-5.4" {
					t.Fatalf("BigModel Custom=%q Planner=%q", cfg.Provider.CustomModel, cfg.Planner.Model)
				}
			},
		},
		{
			PlatformModelScope, "Qwen/Qwen3-VL-32B-Instruct",
			[]ActivatedRoleCode{RoleCodePrimaryVision},
			func(t *testing.T, cfg Config) {
				if cfg.Provider.CustomModel != "Qwen/Qwen3-VL-32B-Instruct" || cfg.Planner.Model != "Qwen/Qwen3-VL-32B-Instruct" {
					t.Fatalf("ModelScope Custom=%q Planner=%q", cfg.Provider.CustomModel, cfg.Planner.Model)
				}
			},
		},
		{
			PlatformCustomGateway, "claude-sonnet-5-5",
			[]ActivatedRoleCode{RoleCodePrimaryVision},
			func(t *testing.T, cfg Config) {
				if cfg.Provider.CustomModel != "claude-sonnet-5-5" || cfg.Planner.Model != "claude-sonnet-5-5" {
					t.Fatalf("CustomGateway Custom=%q Planner=%q", cfg.Provider.CustomModel, cfg.Planner.Model)
				}
			},
		},
	}
	for _, tc := range modelCases {
		cfg, codes, err := BuildPlatformConfigPatchDetailed(base, tc.id, "", "", "", tc.selected)
		if err != nil {
			t.Fatalf("%s detailed patch failed: %v", tc.id, err)
		}
		if !slices.Equal(codes, tc.wantCodes) {
			t.Fatalf("%s role codes mismatch: got %v want %v", tc.id, codes, tc.wantCodes)
		}
		tc.checkField(t, cfg)
		if _, roles, err := BuildPlatformConfigPatchWithModel(base, tc.id, "", "", "", tc.selected); err != nil || len(roles) == 0 {
			t.Fatalf("%s BuildPlatformConfigPatchWithModel failed: roles=%v err=%v", tc.id, roles, err)
		}
	}

	// Structured prefix advisory codes.
	prefixCases := []struct {
		key      string
		wantPlat PlatformID
		wantCode PrefixAdvisoryCode
	}{
		{"", "", PrefixAdvisoryNone},
		{"sk-sp-secret", PlatformBailian, PrefixAdvisoryBailianCodingPlan},
		{"AIzaSecret", PlatformGemini, PrefixAdvisoryGemini},
		{"sk-or-v1-secret", PlatformOpenRouter, PrefixAdvisoryOpenRouter},
		{"sk-proj-secret", PlatformOpenAI, PrefixAdvisoryOpenAIProj},
		{"sk-ant-secret", "", PrefixAdvisoryAnthropic},
		{"gsk_secret", "", PrefixAdvisoryGroq},
		{"sk-secret", "", PrefixAdvisorySharedSK},
		{"other-key", "", PrefixAdvisoryNone},
	}
	for _, tc := range prefixCases {
		gotPlat, gotCode := HintPlatformForKeyPrefixCode(tc.key)
		if gotPlat != tc.wantPlat || gotCode != tc.wantCode {
			t.Errorf("HintPlatformForKeyPrefixCode(%q) = (%q,%q), want (%q,%q)", tc.key, gotPlat, gotCode, tc.wantPlat, tc.wantCode)
		}
	}

	// Catalog coverage for OpenRouter, BigModel, ModelScope, and Vercel AI Gateway.
	hasModel := func(list []string, target string) bool {
		return slices.Contains(list, target)
	}
	var gModels, dModels, pModels, cModels []string
	for _, g := range GroundingCloudPresets() {
		gModels = append(gModels, g.Model)
	}
	for _, d := range DecisionPresets() {
		dModels = append(dModels, d.Model)
	}
	for _, p := range PlannerCloudPresets() {
		pModels = append(pModels, p.Model)
	}
	for _, c := range CustomPrimaryPresets() {
		cModels = append(cModels, c.Model)
	}
	for _, req := range []string{"openrouter/free", "GLM-5V-Turbo", "GLM-4.6V", "Qwen/Qwen3-VL-8B-Instruct", "gpt-6.2-sol"} {
		if !hasModel(gModels, req) {
			t.Errorf("GroundingCloudPresets missing %q", req)
		}
		if !hasModel(pModels, req) {
			t.Errorf("PlannerCloudPresets missing %q", req)
		}
		if !hasModel(cModels, req) {
			t.Errorf("CustomPrimaryPresets missing %q", req)
		}
	}
	if !hasModel(pModels, "GLM-5.4") {
		t.Error("PlannerCloudPresets missing GLM-5.4")
	}
	for _, req := range []string{"openrouter/free", "GLM-4.6V", "Qwen/Qwen3-VL-8B-Instruct", "gpt-6.2-sol"} {
		if !hasModel(dModels, req) {
			t.Errorf("DecisionPresets missing %q", req)
		}
	}

	// All 12 CLI bridges have non-empty CLIBridgeModelPresets.
	allBridges := []CLIBridgeKind{
		CLIBridgeCodex, CLIBridgeOpenCode, CLIBridgeClaude, CLIBridgePi,
		CLIBridgeAgy, CLIBridgeKimi, CLIBridgeCursor, CLIBridgeCopilot,
		CLIBridgeGemini, CLIBridgeQoder, CLIBridgeCodeBuddy, CLIBridgeQwenCode,
	}
	for _, b := range allBridges {
		ps := CLIBridgeModelPresets(b)
		if len(ps) == 0 {
			t.Errorf("CLIBridgeModelPresets(%q) must be non-empty", b)
		}
		ps[0] = "tampered"
		if CLIBridgeModelPresets(b)[0] == "tampered" {
			t.Errorf("CLIBridgeModelPresets(%q) leaked mutable slice", b)
		}
	}
	if len(CLIBridgeModelPresets(CLIBridgeNone)) != 0 || len(CLIBridgeModelPresets("unknown")) != 0 {
		t.Fatal("CLIBridgeModelPresets should return empty for none/unknown")
	}
}

func TestV071CLIToCloudClearsBridgeAndHonestGroundingRole(t *testing.T) {
	base := DefaultConfig()
	base.Planner.CLIBridge = CLIBridgeClaude
	base.Planner.CLIBridgeModel = "claude-sonnet-4-5"
	base.Planner.CLIBridgeTier2OptIn = true

	for _, spec := range PlatformCatalog() {
		cfg, codes, err := BuildPlatformConfigPatchDetailed(base, spec.ID, "", "", "", "vendor/custom-model-id")
		if err != nil {
			t.Fatalf("%s patch with custom model failed: %v", spec.ID, err)
		}
		if cfg.Planner.CLIBridge != CLIBridgeNone || cfg.Planner.CLIBridgeModel != "" || cfg.Planner.CLIBridgeTier2OptIn {
			t.Fatalf("%s failed to clear stale CLI bridge: bridge=%q model=%q tier2=%v", spec.ID, cfg.Planner.CLIBridge, cfg.Planner.CLIBridgeModel, cfg.Planner.CLIBridgeTier2OptIn)
		}
		hasGroundingRole := slices.Contains(codes, RoleCodeVisionGrounding)
		if hasGroundingRole != cfg.Grounding.Enabled {
			t.Fatalf("%s role mismatch: RoleCodeVisionGrounding=%v but Grounding.Enabled=%v (codes=%v)", spec.ID, hasGroundingRole, cfg.Grounding.Enabled, codes)
		}
	}
}

type faultSecretStore struct {
	inner     *MemorySecretStore
	failSetOn SecretKey
	setErr    error
	setCalls  []SecretKey
}

func (f *faultSecretStore) Get(k SecretKey) ([]byte, error) { return f.inner.Get(k) }
func (f *faultSecretStore) Has(k SecretKey) (bool, error)   { return f.inner.Has(k) }
func (f *faultSecretStore) Delete(k SecretKey) error        { return f.inner.Delete(k) }
func (f *faultSecretStore) Set(k SecretKey, val []byte) error {
	f.setCalls = append(f.setCalls, k)
	if f.failSetOn != "" && k == f.failSetOn {
		return f.setErr
	}
	return f.inner.Set(k, val)
}

func TestV070TransactionalApplyPlatformBundleFaultInjection(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	store, err := NewStore(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	initialCfg := DefaultConfig()
	if err := store.Save(initialCfg); err != nil {
		t.Fatal(err)
	}

	mem := NewMemorySecretStore()
	if err := mem.Set(SecretKeyOpenAIAPIKey, []byte("old-openai-key")); err != nil {
		t.Fatal(err)
	}
	if err := mem.Set(SecretKeyDeepSeekAPIKey, []byte("old-deepseek-key")); err != nil {
		t.Fatal(err)
	}

	// 1. Invalid nextCfg leaves secrets & config untouched.
	badCfg := DefaultConfig()
	badCfg.SchemaVersion = 999
	secretPayload := []byte("brand-new-secret-NEVER-LEAK")
	if err := TransactionalApplyPlatformBundle(store, mem, badCfg, map[SecretKey][]byte{
		SecretKeyOpenAIAPIKey: secretPayload,
	}, []SecretKey{SecretKeyDeepSeekAPIKey}); !errors.Is(err, ErrUnsupportedSchemaVersion) {
		t.Fatalf("expected ErrUnsupportedSchemaVersion, got %v", err)
	}
	if got, _ := mem.Get(SecretKeyOpenAIAPIKey); !bytes.Equal(got, []byte("old-openai-key")) {
		t.Fatalf("invalid config mutated OpenAI secret: %q", string(got))
	}
	if got, _ := mem.Get(SecretKeyDeepSeekAPIKey); !bytes.Equal(got, []byte("old-deepseek-key")) {
		t.Fatalf("invalid config deleted DeepSeek secret: %q", string(got))
	}

	// 2. Conflicting update & delete slot rejected before mutating anything.
	nextCfg, _, err := BuildPlatformConfigPatch(initialCfg, PlatformOpenAI, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := TransactionalApplyPlatformBundle(store, mem, nextCfg, map[SecretKey][]byte{
		SecretKeyOpenAIAPIKey: secretPayload,
	}, []SecretKey{SecretKeyOpenAIAPIKey}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for overlapping update/delete, got %v", err)
	}

	// 3. Mid-way SecretStore.Set failure rolls back already-written slots & leaks zero secret bytes.
	// Sorted order: provider.bigmodel.api_key < provider.openai.api_key.
	injectedErr := errors.New("keychain write denied")
	faulty := &faultSecretStore{inner: mem, failSetOn: SecretKeyOpenAIAPIKey, setErr: injectedErr}
	err = TransactionalApplyPlatformBundle(store, faulty, nextCfg, map[SecretKey][]byte{
		SecretKeyBigModelAPIKey: []byte("new-bigmodel-secret"),
		SecretKeyOpenAIAPIKey:   secretPayload,
	}, nil)
	if !errors.Is(err, injectedErr) {
		t.Fatalf("expected wrapped injected error, got %v", err)
	}
	if strings.Contains(err.Error(), "new-bigmodel-secret") || strings.Contains(err.Error(), string(secretPayload)) {
		t.Fatalf("error leaked secret material: %v", err)
	}
	if ok, _ := mem.Has(SecretKeyBigModelAPIKey); ok {
		t.Fatal("newly written BigModel key was not rolled back after mid-way Set failure")
	}
	if got, _ := mem.Get(SecretKeyOpenAIAPIKey); !bytes.Equal(got, []byte("old-openai-key")) {
		t.Fatalf("existing OpenAI key was not preserved: %q", string(got))
	}
	loaded, err := store.Load()
	if err != nil || loaded.Config.Provider.Active != ProviderMock {
		t.Fatalf("config.json should remain unchanged after Set failure, got active=%q err=%v", loaded.Config.Provider.Active, err)
	}

	// 4. store.Save failure rolls back ALL updated AND deleted secret slots cleanly.
	failDir := filepath.Join(dir, "save-fails-dir")
	if err := os.Mkdir(failDir, 0o700); err != nil {
		t.Fatal(err)
	}
	failStore, err := NewStore(failDir) // os.Rename(file, existingDir) fails on POSIX.
	if err != nil {
		t.Fatal(err)
	}
	err = TransactionalApplyPlatformBundle(failStore, mem, nextCfg, map[SecretKey][]byte{
		SecretKeyOpenAIAPIKey:   []byte("new-openai-key"),
		SecretKeyBigModelAPIKey: []byte("temp-bigmodel-key"),
	}, []SecretKey{SecretKeyDeepSeekAPIKey})
	if err == nil {
		t.Fatal("expected store.Save failure when target path is a directory")
	}
	if got, err := mem.Get(SecretKeyOpenAIAPIKey); err != nil || !bytes.Equal(got, []byte("old-openai-key")) {
		t.Fatalf("OpenAI key not rolled back after Save failure: got=%q err=%v", string(got), err)
	}
	if ok, _ := mem.Has(SecretKeyBigModelAPIKey); ok {
		t.Fatal("new BigModel key not rolled back after Save failure")
	}
	if got, err := mem.Get(SecretKeyDeepSeekAPIKey); err != nil || !bytes.Equal(got, []byte("old-deepseek-key")) {
		t.Fatalf("deleted DeepSeek key not rolled back after Save failure: got=%q err=%v", string(got), err)
	}

	// 5. Happy path commits both secrets and config.json atomically.
	if err := TransactionalApplyPlatformBundle(store, mem, nextCfg, map[SecretKey][]byte{
		SecretKeyOpenAIAPIKey:   []byte("final-openai-key"),
		SecretKeyBigModelAPIKey: []byte("final-bigmodel-key"),
	}, []SecretKey{SecretKeyDeepSeekAPIKey}); err != nil {
		t.Fatalf("happy-path TransactionalApplyPlatformBundle failed: %v", err)
	}
	if got, err := mem.Get(SecretKeyOpenAIAPIKey); err != nil || !bytes.Equal(got, []byte("final-openai-key")) {
		t.Fatalf("expected updated OpenAI key, got=%q err=%v", string(got), err)
	}
	if got, err := mem.Get(SecretKeyBigModelAPIKey); err != nil || !bytes.Equal(got, []byte("final-bigmodel-key")) {
		t.Fatalf("expected updated BigModel key, got=%q err=%v", string(got), err)
	}
	if ok, _ := mem.Has(SecretKeyDeepSeekAPIKey); ok {
		t.Fatal("expected DeepSeek key deleted on happy path")
	}
	loaded2, err := store.Load()
	if err != nil || loaded2.Config.Provider.Active != ProviderOpenAI {
		t.Fatalf("expected committed OpenAI config, got active=%q err=%v", loaded2.Config.Provider.Active, err)
	}
}

type concurrentFaultSecretStore struct {
	mu          sync.Mutex
	inner       *MemorySecretStore
	failErr     error
	failPrefix  []byte
	delayOnSlot SecretKey
	delay       time.Duration
}

func (c *concurrentFaultSecretStore) Get(k SecretKey) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.inner.Get(k)
}

func (c *concurrentFaultSecretStore) Has(k SecretKey) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.inner.Has(k)
}

func (c *concurrentFaultSecretStore) Delete(k SecretKey) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.inner.Delete(k)
}

func (c *concurrentFaultSecretStore) Set(k SecretKey, val []byte) error {
	c.mu.Lock()
	delay := time.Duration(0)
	if c.delayOnSlot == k {
		delay = c.delay
	}
	shouldFail := k == SecretKeyOpenAIAPIKey && len(c.failPrefix) > 0 && bytes.HasPrefix(val, c.failPrefix)
	c.mu.Unlock()

	if delay > 0 {
		time.Sleep(delay)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if shouldFail {
		return c.failErr
	}
	return c.inner.Set(k, val)
}

func TestV070TransactionalApplyPlatformBundleConcurrentIsolation(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	initCfg := DefaultConfig()
	initCfg.Provider.WorkspaceID = "init"
	if err := store.Save(initCfg); err != nil {
		t.Fatal(err)
	}

	mem := NewMemorySecretStore()
	if err := mem.Set(SecretKeyBigModelAPIKey, []byte("init")); err != nil {
		t.Fatal(err)
	}
	if err := mem.Set(SecretKeyOpenAIAPIKey, []byte("init")); err != nil {
		t.Fatal(err)
	}

	injectedErr := errors.New("concurrent keychain write denied")
	faulty := &concurrentFaultSecretStore{
		inner:       mem,
		failErr:     injectedErr,
		failPrefix:  []byte("fail-"),
		delayOnSlot: SecretKeyBigModelAPIKey,
		delay:       time.Millisecond,
	}

	const pairs = 8
	var wg sync.WaitGroup
	errCh := make(chan error, pairs*2)

	for i := range pairs {
		wg.Add(2)
		go func(id int) {
			defer wg.Done()
			tag := fmt.Sprintf("ok-%d", id)
			cfg := DefaultConfig()
			cfg.Provider.WorkspaceID = tag
			if txErr := TransactionalApplyPlatformBundle(store, faulty, cfg, map[SecretKey][]byte{
				SecretKeyBigModelAPIKey: []byte(tag),
				SecretKeyOpenAIAPIKey:   []byte(tag),
			}, nil); txErr != nil {
				errCh <- fmt.Errorf("succeeding tx %s failed: %w", tag, txErr)
			}
		}(i)

		go func(id int) {
			defer wg.Done()
			tag := fmt.Sprintf("fail-%d", id)
			cfg := DefaultConfig()
			cfg.Provider.WorkspaceID = tag
			txErr := TransactionalApplyPlatformBundle(store, faulty, cfg, map[SecretKey][]byte{
				SecretKeyBigModelAPIKey: []byte(tag),
				SecretKeyOpenAIAPIKey:   []byte(tag),
			}, nil)
			if !errors.Is(txErr, injectedErr) {
				errCh <- fmt.Errorf("failing tx %s expected injectedErr, got %v", tag, txErr)
			}
		}(i)
	}

	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Error(e)
	}

	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("load final config: %v", err)
	}
	bmVal, err := mem.Get(SecretKeyBigModelAPIKey)
	if err != nil {
		t.Fatalf("get final bigmodel key: %v", err)
	}
	oaVal, err := mem.Get(SecretKeyOpenAIAPIKey)
	if err != nil {
		t.Fatalf("get final openai key: %v", err)
	}

	cfgTag := loaded.Config.Provider.WorkspaceID
	bmTag := string(bmVal)
	oaTag := string(oaVal)
	if !strings.HasPrefix(cfgTag, "ok-") {
		t.Fatalf("final config tag %q must be from a committed succeeding bundle", cfgTag)
	}
	if bmTag != cfgTag || oaTag != cfgTag {
		t.Fatalf("inconsistent final bundle state: config=%q bigmodel=%q openai=%q", cfgTag, bmTag, oaTag)
	}
}

func TestV070SessionPolicyFreezesAllowLANPlaintextHTTP(t *testing.T) {
	base := DefaultConfig()
	base.Share.DefaultShareMode = 0
	pOff, err := BuildSessionPolicy(SessionPolicyInput{
		Config:    base,
		SessionID: "sess-lan-off",
		Epoch:     1,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy(off): %v", err)
	}
	if pOff.AllowLANPlaintextHTTP() {
		t.Fatal("expected AllowLANPlaintextHTTP() false by default")
	}

	lanCfg := base.Clone()
	lanCfg.Privacy.AllowLANPlaintextHTTP = true
	pOn, err := BuildSessionPolicy(SessionPolicyInput{
		Config:    lanCfg,
		SessionID: "sess-lan-on",
		Epoch:     2,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy(on): %v", err)
	}
	if !pOn.AllowLANPlaintextHTTP() {
		t.Fatal("expected AllowLANPlaintextHTTP() true when opted in")
	}
	if pOff.PolicyHash() == pOn.PolicyHash() {
		t.Fatal("PolicyHash must change when AllowLANPlaintextHTTP toggles")
	}
	reauth, diffs := pOff.RequiresReauthorization(pOn)
	if !reauth || !slices.Contains(diffs, "privacy_rules") {
		t.Fatalf("expected reauthorization with privacy_rules diff, got reauth=%v diffs=%v", reauth, diffs)
	}
}

func TestV078SingleKeyPlannerSendImageAndOpenRouterUpstream(t *testing.T) {
	base := DefaultConfig()
	base.Planner.SendImage = false

	// All 6 multimodal planner platforms enable Planner.SendImage=true out of the box.
	for _, pid := range []PlatformID{
		PlatformBailian,
		PlatformGemini,
		PlatformOpenAI,
		PlatformSiliconFlow,
		PlatformOpenRouter,
		PlatformBigModel,
	} {
		cfg, _, err := BuildPlatformConfigPatch(base, pid, "", "", "")
		if err != nil {
			t.Fatalf("BuildPlatformConfigPatch(%q): %v", pid, err)
		}
		if !cfg.Planner.Enabled || !cfg.Planner.SendImage {
			t.Fatalf("platform %q expected Planner.Enabled=true and Planner.SendImage=true, got %+v", pid, cfg.Planner)
		}
	}

	// Switching from a multimodal platform to DeepSeek MUST reset Planner.SendImage back to false.
	gemCfg, _, err := BuildPlatformConfigPatch(base, PlatformGemini, "", "", "")
	if err != nil || !gemCfg.Planner.SendImage {
		t.Fatalf("expected Gemini SendImage=true, err=%v", err)
	}
	dsCfg, _, err := BuildPlatformConfigPatch(gemCfg, PlatformDeepSeek, "", "", "")
	if err != nil || dsCfg.Planner.SendImage {
		t.Fatalf("expected DeepSeek SendImage=false after switching from Gemini, got %v err=%v", dsCfg.Planner.SendImage, err)
	}

	// OpenRouter model catalog includes Gemini 2.5 Flash and GPT-4o while preserving existing models.
	orSpec, ok := LookupPlatform(PlatformOpenRouter)
	if !ok {
		t.Fatal("missing PlatformOpenRouter")
	}
	for _, want := range []string{"openrouter/free", "google/gemini-3.5-flash", "google/gemini-2.5-flash", "openai/gpt-4o"} {
		if !slices.Contains(orSpec.VisionModels, want) {
			t.Fatalf("PlatformOpenRouter.VisionModels missing %q: %v", want, orSpec.VisionModels)
		}
	}

	// OpenRouterUpstreamProviderID extracts upstream provider consent IDs fail-closed.
	cases := map[string]string{
		"google/gemini-2.5-flash":   "google",
		"  OpenAI/gpt-4o  ":         "openai",
		"anthropic/claude-sonnet-4": "anthropic",
		"qwen/qwen3-vl-8b-instruct": "qwen",
		"deepseek/deepseek-v3":      "deepseek",
		"mistralai/pixtral-large":   "mistralai",
		"meta-llama/llama-4":        "meta-llama",
		"x-ai/grok-4":               "x-ai",
		"openrouter/free":           "openrouter-auto",
		"openrouter/auto":           "openrouter-auto",
		"no-slash-model":            "openrouter-auto",
		"/leading-slash":            "openrouter-auto",
		"bad slug/model":            "openrouter-auto",
		"":                          "openrouter-auto",
	}
	for in, want := range cases {
		if got := OpenRouterUpstreamProviderID(in); got != want {
			t.Errorf("OpenRouterUpstreamProviderID(%q) = %q, want %q", in, got, want)
		}
	}
}
