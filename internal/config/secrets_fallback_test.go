package config

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestVendorFallbackSecretKeyForURLStrictHostMatching(t *testing.T) {
	cases := []struct {
		raw  string
		want SecretKey
	}{
		{"https://api.openai.com/v1", SecretKeyOpenAIAPIKey},
		{"https://API.OPENAI.COM:443/v1/chat/completions", SecretKeyOpenAIAPIKey},
		{"https://generativelanguage.googleapis.com/v1beta", SecretKeyGeminiAPIKey},
		{"https://dashscope.aliyuncs.com/compatible-mode/v1", SecretKeyQwenAPIKey},
		{"https://dashscope-intl.aliyuncs.com/compatible-mode/v1", SecretKeyQwenAPIKey},
		{"https://api.deepseek.com/v1", SecretKeyDeepSeekAPIKey},
		{"https://api.anthropic.com/v1", SecretKeyAnthropicAPIKey},
		{"https://openrouter.ai/api/v1", SecretKeyOpenRouterAPIKey},
		{"https://opencode.ai/inference/go/v1", SecretKeyOpenCodeGoAPIKey},
		{"https://opencode.ai/zen/go/v1/chat/completions", SecretKeyOpenCodeGoAPIKey},
		{"https://api.groq.com/openai/v1", SecretKeyGroqAPIKey},
		{"https://api.siliconflow.cn/v1", SecretKeySiliconFlowAPIKey},
		// Strictly rejected: plain HTTP, userinfo, non-443 explicit port, trailing dot, query/fragment, subdomain spoofs, third-party & loopback hosts.
		{"http://api.openai.com/v1", ""},
		{"https://user:pass@api.openai.com/v1", ""},
		{"https://api.openai.com:8443/v1", ""},
		{"https://api.openai.com./v1", ""},
		{"https://api.openai.com/v1?x=1", ""},
		{"https://api.openai.com/v1#frag", ""},
		{"https://api.openai.com.evil.example/v1", ""},
		{"https://evil-api.openai.com/v1", ""},
		{"https://proxy.thirdparty.example/v1", ""},
		{"http://127.0.0.1:11434/v1", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := VendorFallbackSecretKeyForURL(tc.raw); got != tc.want {
			t.Errorf("VendorFallbackSecretKeyForURL(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	// OpenAI Decision fallback MUST reject custom/loopback URLs (Codex P0-1).
	if got := FallbackSecretKeyForDecision(DecisionConfig{
		Backend:   DecisionBackendOpenAI,
		OpenAIURL: "http://127.0.0.1:18080/v1/decisions",
	}); got != "" {
		t.Fatalf("expected no OpenAI vendor fallback for loopback decision URL, got %q", got)
	}
	if got := FallbackSecretKeyForDecision(DecisionConfig{
		Backend:   DecisionBackendOpenAI,
		OpenAIURL: "https://evil.example/v1/decisions",
	}); got != "" {
		t.Fatalf("expected no OpenAI vendor fallback for third-party decision URL, got %q", got)
	}
	if got := FallbackSecretKeyForDecision(DecisionConfig{
		Backend:   DecisionBackendOpenAI,
		OpenAIURL: "https://api.openai.com/v1/decisions",
	}); got != SecretKeyOpenAIAPIKey {
		t.Fatalf("expected SecretKeyOpenAIAPIKey for official OpenAI decision URL, got %q", got)
	}

	// Local Privacy MUST disable previously enabled cloud TTS & remote fallback (Codex P1-2).
	cloudTTS := DefaultConfig()
	cloudTTS.Speech.TTSEnabled = true
	cloudTTS.Speech.TTSProvider = SpeechTTSOpenAICompat
	cloudTTS.Speech.TTSBaseURL = "https://api.openai.com/v1"
	cloudTTS.Fallback.Enabled = true
	localCfg := ApplyProfile(cloudTTS, ProfileLocalPrivacy)
	if localCfg.Speech.TTSEnabled || localCfg.Speech.TTSProvider != SpeechTTSNone || localCfg.Fallback.Enabled {
		t.Fatalf("ProfileLocalPrivacy left cloud TTS or fallback enabled: tts=%+v fallback=%+v", localCfg.Speech, localCfg.Fallback)
	}
	if got := DetectProfile(localCfg); got != ProfileLocalPrivacy {
		t.Fatalf("DetectProfile(localCfg) = %q, want %q", got, ProfileLocalPrivacy)
	}
	localCfg.Speech.TTSEnabled = true
	localCfg.Speech.TTSProvider = SpeechTTSOpenAICompat
	localCfg.Speech.TTSBaseURL = "https://api.openai.com/v1"
	if got := DetectProfile(localCfg); got != "" {
		t.Fatalf("DetectProfile with cloud TTS enabled must not report LocalPrivacy, got %q", got)
	}
}

func TestResolveSecretWithFallbackPrecedenceAndReuse(t *testing.T) {
	store := NewMemorySecretStore()
	if err := store.Set(SecretKeyOpenAIAPIKey, []byte("vendor-openai-secret")); err != nil {
		t.Fatal(err)
	}

	// 1. Primary empty -> falls back to official vendor key.
	got, matched, err := ResolveSecretWithFallback(store, SecretKeyPlannerAPIKey, VendorFallbackSecretKeyForURL("https://api.openai.com/v1"))
	if err != nil || matched != SecretKeyOpenAIAPIKey || !bytes.Equal(got, []byte("vendor-openai-secret")) {
		t.Fatalf("expected vendor fallback, got matched=%q err=%v", matched, err)
	}
	ZeroBytes(got)

	ok, hasMatched, err := HasSecretWithFallback(store, SecretKeyPlannerAPIKey, SecretKeyOpenAIAPIKey)
	if err != nil || !ok || hasMatched != SecretKeyOpenAIAPIKey {
		t.Fatalf("expected HasSecretWithFallback to match vendor slot, ok=%v matched=%q err=%v", ok, hasMatched, err)
	}

	// 2. Different official vendor host gets ONLY its own vendor slot (never OpenAI!).
	if _, _, err := ResolveSecretWithFallback(store, SecretKeyPlannerAPIKey, VendorFallbackSecretKeyForURL("https://api.deepseek.com/v1")); !IsSecretMissing(err) {
		t.Fatalf("DeepSeek host must not inherit OpenAI key, got err=%v", err)
	}
	if err := store.Set(SecretKeyDeepSeekAPIKey, []byte("vendor-deepseek-secret")); err != nil {
		t.Fatal(err)
	}
	if dsGot, dsMatched, err := ResolveSecretWithFallback(store, SecretKeyPlannerAPIKey, VendorFallbackSecretKeyForURL("https://api.deepseek.com/v1")); err != nil || dsMatched != SecretKeyDeepSeekAPIKey || !bytes.Equal(dsGot, []byte("vendor-deepseek-secret")) {
		t.Fatalf("DeepSeek host should reuse SecretKeyDeepSeekAPIKey, got matched=%q err=%v", dsMatched, err)
	} else {
		ZeroBytes(dsGot)
	}
	// Unknown third-party host gets NO vendor fallback at all.
	if _, _, err := ResolveSecretWithFallback(store, SecretKeyPlannerAPIKey, VendorFallbackSecretKeyForURL("https://proxy.thirdparty.example/v1")); !IsSecretMissing(err) {
		t.Fatalf("unknown third-party host must not inherit any vendor key, got err=%v", err)
	}

	// 3. Dedicated role slot always wins over vendor fallback.
	if err := store.Set(SecretKeyPlannerAPIKey, []byte("dedicated-planner-secret")); err != nil {
		t.Fatal(err)
	}
	got2, matched2, err := ResolveSecretWithFallback(store, SecretKeyPlannerAPIKey, SecretKeyOpenAIAPIKey)
	if err != nil || matched2 != SecretKeyPlannerAPIKey || !bytes.Equal(got2, []byte("dedicated-planner-secret")) {
		t.Fatalf("expected dedicated planner slot to win, got matched=%q err=%v", matched2, err)
	}
	ZeroBytes(got2)

	// 4. Grounding vendor fallback matches official HTTPS host only.
	if got := FallbackSecretKeyForGrounding(GroundingConfig{BaseURL: "https://api.siliconflow.cn/v1"}); got != SecretKeySiliconFlowAPIKey {
		t.Fatalf("expected SecretKeySiliconFlowAPIKey for SiliconFlow grounding URL, got %q", got)
	}
	if got := FallbackSecretKeyForGrounding(GroundingConfig{BaseURL: "http://127.0.0.1:11434/v1"}); got != "" {
		t.Fatalf("expected no vendor fallback for loopback grounding URL, got %q", got)
	}
}

func TestManagedLocalTokenFilePortBindingAndCleanup(t *testing.T) {
	dir := t.TempDir()
	tokPath := filepath.Join(dir, "runtime.token")
	if err := WriteManagedLocalTokenFile(tokPath, 18492, "dive-local-secret-abc"); err != nil {
		t.Fatalf("WriteManagedLocalTokenFile: %v", err)
	}

	// Exact loopback port match returns token.
	got, ok := ResolveManagedLocalTokenForURLFromFile(tokPath, "http://127.0.0.1:18492/v1/chat/completions")
	if !ok || !bytes.Equal(got, []byte("dive-local-secret-abc")) {
		t.Fatalf("expected matching loopback port token, ok=%v len=%d", ok, len(got))
	}
	ZeroBytes(got)

	// Different loopback port (e.g., Ollama :11434) or remote host MUST NOT receive the managed token.
	if tok, ok := ResolveManagedLocalTokenForURLFromFile(tokPath, "http://127.0.0.1:11434/v1"); ok || len(tok) > 0 {
		t.Fatalf("mismatched loopback port must never receive managed local token")
	}
	if tok, ok := ResolveManagedLocalTokenForURLFromFile(tokPath, "https://api.openai.com:18492/v1"); ok || len(tok) > 0 {
		t.Fatalf("remote host must never receive managed local token")
	}

	// Symlink token file is rejected fail-closed.
	symPath := filepath.Join(dir, "sym.token")
	if err := os.Symlink(tokPath, symPath); err == nil {
		if tok, ok := ResolveManagedLocalTokenForURLFromFile(symPath, "http://127.0.0.1:18492/v1"); ok || len(tok) > 0 {
			t.Fatalf("symlink token file must be rejected fail-closed")
		}
	}

	// Remove scrubs & deletes cleanly.
	RemoveManagedLocalTokenFile(tokPath)
	if _, err := os.Stat(tokPath); !os.IsNotExist(err) {
		t.Fatalf("expected token file removed, stat err=%v", err)
	}
}

func TestFallbackSecretKeysForPrimarySameVendorIsolation(t *testing.T) {
	cases := []struct {
		name string
		cfg  ProviderConfig
		want []SecretKey
	}{
		// ProviderCustom -> verified official vendor key only.
		{
			name: "custom dashscope cn falls back to qwen",
			cfg:  ProviderConfig{Active: ProviderCustom, CustomBaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1"},
			want: []SecretKey{SecretKeyQwenAPIKey},
		},
		{
			name: "custom dashscope intl falls back to qwen",
			cfg:  ProviderConfig{Active: ProviderCustom, CustomBaseURL: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1"},
			want: []SecretKey{SecretKeyQwenAPIKey},
		},
		{
			name: "custom openai falls back to openai",
			cfg:  ProviderConfig{Active: ProviderCustom, CustomBaseURL: "https://api.openai.com/v1"},
			want: []SecretKey{SecretKeyOpenAIAPIKey},
		},
		{
			name: "custom unknown host has no fallback",
			cfg:  ProviderConfig{Active: ProviderCustom, CustomBaseURL: "https://proxy.thirdparty.example/v1"},
			want: nil,
		},
		{
			name: "custom loopback has no fallback",
			cfg:  ProviderConfig{Active: ProviderCustom, CustomBaseURL: "http://127.0.0.1:11434/v1"},
			want: nil,
		},
		// ProviderQwen -> SecretKeyCustomAPIKey ONLY when CustomBaseURL is official DashScope HTTPS.
		{
			name: "qwen with official dashscope cn custom url falls back to custom slot",
			cfg:  ProviderConfig{Active: ProviderQwen, CustomBaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1"},
			want: []SecretKey{SecretKeyCustomAPIKey},
		},
		{
			name: "qwen with official dashscope intl custom url falls back to custom slot",
			cfg:  ProviderConfig{Active: ProviderQwen, CustomBaseURL: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1"},
			want: []SecretKey{SecretKeyCustomAPIKey},
		},
		{
			name: "qwen with empty custom url must not fall back",
			cfg:  ProviderConfig{Active: ProviderQwen, CustomBaseURL: ""},
			want: nil,
		},
		{
			name: "qwen with openrouter custom url must not fall back",
			cfg:  ProviderConfig{Active: ProviderQwen, CustomBaseURL: "https://openrouter.ai/api/v1"},
			want: nil,
		},
		{
			name: "qwen with deepseek custom url must not fall back",
			cfg:  ProviderConfig{Active: ProviderQwen, CustomBaseURL: "https://api.deepseek.com/v1"},
			want: nil,
		},
		{
			name: "qwen with openai custom url must not fall back",
			cfg:  ProviderConfig{Active: ProviderQwen, CustomBaseURL: "https://api.openai.com/v1"},
			want: nil,
		},
		{
			name: "qwen with loopback custom url must not fall back",
			cfg:  ProviderConfig{Active: ProviderQwen, CustomBaseURL: "http://127.0.0.1:11434/v1"},
			want: nil,
		},
		{
			name: "qwen with plain http dashscope custom url must not fall back",
			cfg:  ProviderConfig{Active: ProviderQwen, CustomBaseURL: "http://dashscope.aliyuncs.com/compatible-mode/v1"},
			want: nil,
		},
		{
			name: "qwen with spoofed dashscope host must not fall back",
			cfg:  ProviderConfig{Active: ProviderQwen, CustomBaseURL: "https://dashscope.aliyuncs.com.evil.example/v1"},
			want: nil,
		},
		// ProviderOpenAI / ProviderGemini / ProviderDoubao strictly origin-verified same-vendor only.
		{
			name: "openai with official openai custom url falls back to custom slot",
			cfg:  ProviderConfig{Active: ProviderOpenAI, CustomBaseURL: "https://api.openai.com/v1"},
			want: []SecretKey{SecretKeyCustomAPIKey},
		},
		{
			name: "openai with dashscope custom url must not fall back",
			cfg:  ProviderConfig{Active: ProviderOpenAI, CustomBaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1"},
			want: nil,
		},
		{
			name: "gemini with official gemini custom url falls back to custom slot",
			cfg:  ProviderConfig{Active: ProviderGemini, CustomBaseURL: "https://generativelanguage.googleapis.com/v1beta/openai"},
			want: []SecretKey{SecretKeyCustomAPIKey},
		},
		{
			name: "gemini with openai custom url must not fall back",
			cfg:  ProviderConfig{Active: ProviderGemini, CustomBaseURL: "https://api.openai.com/v1"},
			want: nil,
		},
		{
			name: "doubao never falls back to custom slot even on ark or openspeech",
			cfg:  ProviderConfig{Active: ProviderDoubao, CustomBaseURL: "https://ark.cn-beijing.volces.com/api/v3"},
			want: nil,
		},
		{
			name: "doubao openspeech wss has no custom slot fallback",
			cfg:  ProviderConfig{Active: ProviderDoubao, CustomBaseURL: "https://openspeech.bytedance.com/api/v3"},
			want: nil,
		},
		{
			name: "mock provider has no fallback",
			cfg:  ProviderConfig{Active: ProviderMock, CustomBaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1"},
			want: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := FallbackSecretKeysForPrimary(tc.cfg)
			if len(got) != len(tc.want) {
				t.Fatalf("FallbackSecretKeysForPrimary(%+v) = %v, want %v", tc.cfg, got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("FallbackSecretKeysForPrimary(%+v)[%d] = %q, want %q", tc.cfg, i, got[i], tc.want[i])
				}
			}
		})
	}

	// End-to-end verification with ResolveSecretWithFallback for DashScope same-vendor key reuse.
	store := NewMemorySecretStore()
	if err := store.Set(SecretKeyCustomAPIKey, []byte("dashscope-saved-in-custom")); err != nil {
		t.Fatal(err)
	}
	qwenSameVendor := ProviderConfig{Active: ProviderQwen, CustomBaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1"}
	got, matched, err := ResolveSecretWithFallback(store, qwenSameVendor.ActiveSecretKey(), FallbackSecretKeysForPrimary(qwenSameVendor)...)
	if err != nil || matched != SecretKeyCustomAPIKey || !bytes.Equal(got, []byte("dashscope-saved-in-custom")) {
		t.Fatalf("expected DashScope same-vendor fallback, matched=%q err=%v", matched, err)
	}
	ZeroBytes(got)

	qwenCrossVendor := ProviderConfig{Active: ProviderQwen, CustomBaseURL: "https://openrouter.ai/api/v1"}
	if _, _, err := ResolveSecretWithFallback(store, qwenCrossVendor.ActiveSecretKey(), FallbackSecretKeysForPrimary(qwenCrossVendor)...); !IsSecretMissing(err) {
		t.Fatalf("cross-vendor custom url must NOT fall back to custom slot, got err=%v", err)
	}
}
