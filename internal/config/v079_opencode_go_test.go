package config

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestV079OpenCodeGoRegistryAndHelpers(t *testing.T) {
	// 1. PlatformOpenCodeGo sits directly after PlatformOpenRouter in MultiModelPlatformIDs.
	multi := MultiModelPlatformIDs()
	idxOR := slices.Index(multi, PlatformOpenRouter)
	idxOC := slices.Index(multi, PlatformOpenCodeGo)
	if idxOR < 0 || idxOC != idxOR+1 {
		t.Fatalf("expected PlatformOpenCodeGo directly after PlatformOpenRouter in MultiModelPlatformIDs(), got %v", multi)
	}

	// 2. Host-bound secret fallback and remote provider classification.
	if got := VendorFallbackSecretKeyForURL("https://opencode.ai/inference/go/v1"); got != SecretKeyOpenCodeGoAPIKey {
		t.Fatalf("VendorFallbackSecretKeyForURL(opencode.ai) = %q, want %q", got, SecretKeyOpenCodeGoAPIKey)
	}
	if got := ClassifyRemoteAIProviderID("https://opencode.ai/inference/go/v1/chat/completions"); got != "opencode" {
		t.Fatalf("ClassifyRemoteAIProviderID(opencode.ai) = %q, want opencode", got)
	}

	// 3. IsOpenCodeEndpoint detection.
	for _, yes := range []string{
		"https://opencode.ai/inference/go/v1/chat/completions",
		"https://opencode.ai/inference/go/openai/v1/chat/completions",
		"https://api.opencode.ai./zen/go/v1/chat/completions",
		"http://127.0.0.1:18080/inference/go/v1/chat/completions",
		"http://127.0.0.1:18080/zen/go/v1/chat/completions",
	} {
		if !IsOpenCodeEndpoint(yes) {
			t.Errorf("IsOpenCodeEndpoint(%q) = false, want true", yes)
		}
	}
	for _, no := range []string{
		"",
		"wss://opencode.ai/inference/go/v1",
		"https://api.openai.com/v1/chat/completions",
		"https://notopencode.ai/v1/chat/completions",
		"https://evil.com/inference/go/v1/chat/completions",
		"https://evil.com/zen/go/v1/chat/completions",
		"http://127.0.0.1:11434/v1/chat/completions",
	} {
		if IsOpenCodeEndpoint(no) {
			t.Errorf("IsOpenCodeEndpoint(%q) = true, want false", no)
		}
	}

	// 4. OpenCodeSessionHeader stickiness, safe ASCII alphabet, and non-OpenCode exclusion.
	safeRe := regexp.MustCompile(`^dive-[a-z0-9-]+$`)
	hk1, hv1, ok1 := OpenCodeSessionHeader("https://opencode.ai/inference/go/v1/chat/completions", "plan", "")
	hk2, hv2, ok2 := OpenCodeSessionHeader("https://opencode.ai/zen/go/v1/chat/completions", "plan", "")
	if !ok1 || !ok2 || hk1 != "x-opencode-session" || hk2 != "x-opencode-session" {
		t.Fatalf("unexpected header names/ok: (%q,%q,%v) (%q,%q,%v)", hk1, hv1, ok1, hk2, hv2, ok2)
	}
	if hv1 != hv2 {
		t.Fatalf("process-lifetime fallback seed should be sticky across calls: %q vs %q", hv1, hv2)
	}
	if !safeRe.MatchString(hv1) {
		t.Fatalf("unsafe session header value: %q", hv1)
	}
	if _, _, ok := OpenCodeSessionHeader("https://api.openai.com/v1/chat/completions", "plan", "task-1"); ok {
		t.Fatal("non-OpenCode endpoint must not receive x-opencode-session header")
	}

	// 5. Prefix advisory never echoes secret material.
	const canary = "OC_SECRET_NEVER_ECHO_12345"
	adv := CheckAPIKeyPrefixAdvisory(SecretKeyOpenCodeGoAPIKey, []byte("sk-ant-"+canary))
	if adv == "" || !strings.Contains(adv, "anthropic") || strings.Contains(adv, canary) {
		t.Fatalf("unexpected OpenCode Go prefix advisory: %q", adv)
	}

	// 6. Text-only slug handling in BuildPlatformConfigPatchWithModel.
	base := DefaultConfig()
	txtCfg, txtCodes, err := BuildPlatformConfigPatchDetailed(base, PlatformOpenCodeGo, "", "", "", "deepseek-v4-pro")
	if err != nil {
		t.Fatalf("BuildPlatformConfigPatchDetailed text-only failed: %v", err)
	}
	if txtCfg.Grounding.Enabled || txtCfg.Planner.SendImage || slices.Contains(txtCodes, RoleCodeVisionGrounding) {
		t.Fatalf("text-only OpenCode Go model should disable grounding & SendImage: grounding=%+v planner=%+v codes=%v", txtCfg.Grounding, txtCfg.Planner, txtCodes)
	}
	visCfg, visCodes, err := BuildPlatformConfigPatchDetailed(base, PlatformOpenCodeGo, "", "", "", "deepseek-v4.1-flash")
	if err != nil {
		t.Fatalf("BuildPlatformConfigPatchDetailed vision failed: %v", err)
	}
	if !visCfg.Grounding.Enabled || !visCfg.Planner.SendImage || !slices.Contains(visCodes, RoleCodeVisionGrounding) {
		t.Fatalf("vision OpenCode Go model should enable grounding & SendImage: grounding=%+v planner=%+v codes=%v", visCfg.Grounding, visCfg.Planner, visCodes)
	}
}

func TestV079ApplyDisableThinkingForModelRouting(t *testing.T) {
	localCfg := DefaultConfig().LocalLLM

	thinkingOnlyCases := []struct {
		name  string
		url   string
		model string
	}{
		{"opencode_go_https", "https://opencode.ai/inference/go/v1/chat/completions", "deepseek-v4.1-flash"},
		{"opencode_go_loopback_proxy", "http://127.0.0.1:18080/zen/go/v1/chat/completions", "custom-alias"},
		{"deepseek_host", "https://api.deepseek.com/v1/chat/completions", "custom"},
		{"bigmodel_host", "https://open.bigmodel.cn/api/paas/v4/chat/completions", "custom"},
		{"volces_host", "https://ark.cn-beijing.volces.com/api/v3/chat/completions", "custom"},
		{"volcengine_host", "https://api.volcengine.com/v1/chat/completions", "custom"},
		{"moonshot_cn", "https://api.moonshot.cn/v1/chat/completions", "custom"},
		{"moonshot_ai", "https://api.moonshot.ai/v1/chat/completions", "custom"},
		{"minimax_io", "https://api.minimax.io/v1/chat/completions", "custom"},
		{"minimaxi_com", "https://api.minimaxi.com/v1/chat/completions", "custom"},
		{"model_deepseek", "https://openrouter.ai/api/v1/chat/completions", "deepseek/deepseek-v4.1-flash"},
		{"model_glm", "https://openrouter.ai/api/v1/chat/completions", "zhipu/glm-5.4"},
		{"model_kimi", "https://openrouter.ai/api/v1/chat/completions", "moonshotai/kimi-k3.1-pro"},
		{"model_minimax", "https://openrouter.ai/api/v1/chat/completions", "minimax/minimax-m4"},
		{"model_doubao", "https://openrouter.ai/api/v1/chat/completions", "doubao-1.5"},
		{"model_mimo", "https://openrouter.ai/api/v1/chat/completions", "xiaomi/mimo-v2"},
		{"model_step", "https://openrouter.ai/api/v1/chat/completions", "stepfun/step-2"},
		{"model_hy4", "https://openrouter.ai/api/v1/chat/completions", "tencent/hy4-flash"},
	}

	for _, tc := range thinkingOnlyCases {
		t.Run(tc.name, func(t *testing.T) {
			p := map[string]any{"model": tc.model}
			if !ApplyDisableThinkingForModel(p, tc.url, tc.model, localCfg) {
				t.Fatalf("expected injected=true")
			}
			th, ok := p["thinking"].(map[string]any)
			if !ok || th["type"] != "disabled" {
				t.Fatalf("expected thinking={type:disabled}, got %#v", p)
			}
			if _, hasThink := p["think"]; hasThink {
				t.Fatalf("must NOT set think:false on %s: %#v", tc.name, p)
			}
			if _, hasCTK := p["chat_template_kwargs"]; hasCTK {
				t.Fatalf("must NOT set chat_template_kwargs on %s: %#v", tc.name, p)
			}
			StripDisableThinkingPayload(p)
			if _, exists := p["thinking"]; exists {
				t.Fatalf("StripDisableThinkingPayload did not remove thinking")
			}
		})
	}

	// Ensure ApplyDisableThinkingPayload delegates using payload["model"].
	deleg := map[string]any{"model": "kimi-k3.1-pro"}
	if !ApplyDisableThinkingPayload(deleg, "https://openrouter.ai/api/v1/chat/completions", localCfg) {
		t.Fatal("expected ApplyDisableThinkingPayload delegation to inject thinking")
	}
	if _, ok := deleg["thinking"].(map[string]any); !ok || deleg["think"] != nil {
		t.Fatalf("expected delegated thinking={type:disabled} only, got %#v", deleg)
	}

	// Ensure bytes.Equal works cleanly for SecretKeyOpenCodeGoAPIKey round-trip in MemorySecretStore.
	mem := NewMemorySecretStore()
	if err := mem.Set(SecretKeyOpenCodeGoAPIKey, []byte("oc-test-key")); err != nil {
		t.Fatalf("MemorySecretStore.Set: %v", err)
	}
	got, err := mem.Get(SecretKeyOpenCodeGoAPIKey)
	if err != nil || !bytes.Equal(got, []byte("oc-test-key")) {
		t.Fatalf("MemorySecretStore.Get mismatch: err=%v len=%d", err, len(got))
	}
}

func TestStripThinkBlocksOutsideQuotes(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"plain_json", `{"ok":true}`, `{"ok":true}`},
		{"leading_think_case_insensitive", `<ThInK>reasoning</tHiNk>{"ok":true}`, `{"ok":true}`},
		{"unmatched_quote_inside_think", `<think>user said "submit</think>{"ok":true}`, `{"ok":true}`},
		{"think_inside_json_string_preserved", `{"text":"literal <think>foo</think> stays"}`, `{"text":"literal <think>foo</think> stays"}`},
		{"escaped_quote_inside_json_string", `{"text":"a \" <think>keep</think> \" b"}`, `{"text":"a \" <think>keep</think> \" b"}`},
		{"unclosed_trailing_think", `{"ok":true} <think>cut off`, `{"ok":true}`},
		{"multi_block_linear", strings.Repeat("<think>x</think>", 200) + `{"ok":true}`, `{"ok":true}`},
		{"quoted_then_real_think", `{"a":"<think>keep</think>"}<think>drop</think>`, `{"a":"<think>keep</think>"}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := StripThinkBlocksOutsideQuotes(tc.in); got != tc.want {
				t.Fatalf("StripThinkBlocksOutsideQuotes(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
