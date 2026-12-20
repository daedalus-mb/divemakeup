package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestV054CustomOMLXLoopbackURLAndTokenIsolation(t *testing.T) {
	cfg := DefaultConfig()
	cfg.LocalLLM.RuntimeMode = LocalRuntimeOMLX
	cfg.LocalLLM.OMLXBaseURL = "http://127.0.0.1:11436/v1"

	if err := cfg.Validate(); err != nil {
		t.Fatalf("custom oMLX port 11436 should validate cleanly: %v", err)
	}
	if got := cfg.LocalLLM.EffectiveOMLXBaseURL(); got != "http://127.0.0.1:11436/v1" {
		t.Fatalf("EffectiveOMLXBaseURL() = %q, want http://127.0.0.1:11436/v1", got)
	}
	if got := cfg.LocalLLM.EffectiveOMLXPort(); got != 11436 {
		t.Fatalf("EffectiveOMLXPort() = %d, want 11436", got)
	}
	if got := cfg.LocalLLM.LoopbackBaseURL(); got != "http://127.0.0.1:11436/v1" {
		t.Fatalf("LoopbackBaseURL() = %q, want http://127.0.0.1:11436/v1", got)
	}
	if mode, ok := cfg.LocalLLM.MatchManagedLocalEndpointURL("http://localhost:11436/v1/chat/completions"); !ok || mode != LocalRuntimeOMLX {
		t.Fatalf("MatchManagedLocalEndpointURL custom oMLX = (%q, %v), want (%q, true)", mode, ok, LocalRuntimeOMLX)
	}
	// Bare origin without /v1 normalizes cleanly to /v1.
	if norm, ok := NormalizeOMLXLoopbackURL("http://127.0.0.1:11436"); !ok || norm != "http://127.0.0.1:11436/v1" {
		t.Fatalf("NormalizeOMLXLoopbackURL bare origin = (%q, %v), want (http://127.0.0.1:11436/v1, true)", norm, ok)
	}

	// Reject non-loopback, HTTPS, query/userinfo, invalid ports, and colliding managed ports.
	badURLs := []string{
		"https://127.0.0.1:11436/v1",
		"http://example.com:11436/v1",
		"http://user:pass@127.0.0.1:11436/v1",
		"http://127.0.0.1:11436/v1?foo=bar",
		"http://127.0.0.1:80/v1",
		"http://127.0.0.1:11434/v1", // Ollama conflict
		"http://127.0.0.1:1234/v1",  // LM Studio conflict
		"http://127.0.0.1:13305/v1", // Lemonade conflict
		"http://127.0.0.1:18492/v1", // Embedded default conflict
		"http://127.0.0.1:11436/api/v1",
	}
	for _, bad := range badURLs {
		c := DefaultConfig()
		c.LocalLLM.OMLXBaseURL = bad
		if err := c.Validate(); err == nil {
			t.Fatalf("expected Validate() to reject invalid/conflicting omlx_base_url %q", bad)
		}
	}

	// Token isolation: custom oMLX port uses ONLY SecretKeyLocalOMLXAPIKey and NEVER receives embedded runtime.token.
	tokFile := filepath.Join(t.TempDir(), "runtime.token")
	rawTok, _ := json.Marshal(LocalLLMTokenRecord{Port: 11436, Token: "embedded-runtime-secret"})
	if err := os.WriteFile(tokFile, rawTok, 0o600); err != nil {
		t.Fatalf("write fake token file: %v", err)
	}
	t.Setenv(LocalLLMTokenFileEnv, tokFile)

	readSecret := func(sk SecretKey) ([]byte, error) {
		if sk == SecretKeyLocalOMLXAPIKey {
			return []byte("omlx-custom-port-tok"), nil
		}
		return []byte("wrong-cloud-key"), nil
	}
	gotTok, err := ResolveLocalTokenForURL(cfg.LocalLLM, "", "http://127.0.0.1:11436/v1/chat/completions", readSecret)
	if err != nil {
		t.Fatalf("ResolveLocalTokenForURL(custom oMLX): %v", err)
	}
	defer ZeroBytes(gotTok)
	if !bytes.Equal(gotTok, []byte("omlx-custom-port-tok")) {
		t.Fatalf("custom oMLX token = %q, want omlx-custom-port-tok (must never read runtime.token)", string(gotTok))
	}

	// Changing OMLXBaseURL MUST trigger SessionPolicy reauth and alter PolicyHash.
	baseCfg := DefaultConfig()
	baseCfg.LocalLLM.RuntimeMode = LocalRuntimeOMLX
	p1, err := BuildSessionPolicy(SessionPolicyInput{SessionID: "s1", Epoch: 1, PinnedDisplayID: "disp-1", Config: baseCfg})
	if err != nil {
		t.Fatalf("BuildSessionPolicy p1: %v", err)
	}
	p2Cfg := baseCfg.Clone()
	p2Cfg.LocalLLM.OMLXBaseURL = "http://127.0.0.1:11436/v1"
	p2, err := BuildSessionPolicy(SessionPolicyInput{SessionID: "s1", Epoch: 1, PinnedDisplayID: "disp-1", Config: p2Cfg})
	if err != nil {
		t.Fatalf("BuildSessionPolicy p2: %v", err)
	}
	need, diffs := p1.RequiresReauthorization(p2)
	if !need || !strings.Contains(strings.Join(diffs, ","), "local_llm") {
		t.Fatalf("expected local_llm reauth on OMLXBaseURL change, got need=%v diffs=%v", need, diffs)
	}
	if p1.PolicyHash() == p2.PolicyHash() {
		t.Fatal("PolicyHash must change when LocalLLM.OMLXBaseURL changes")
	}
}

func TestV054ApplyDisableThinkingPayloadRouting(t *testing.T) {
	localCfg := DefaultConfig().LocalLLM
	localCfg.OMLXBaseURL = "http://127.0.0.1:11436/v1"

	// 1. Ollama -> think: false only.
	pOllama := map[string]any{}
	if !ApplyDisableThinkingPayload(pOllama, "http://127.0.0.1:11434/v1/chat/completions", localCfg) {
		t.Fatal("expected injected=true for Ollama")
	}
	if pOllama["think"] != false {
		t.Fatalf("Ollama payload missing think=false: %#v", pOllama)
	}
	if _, exists := pOllama["chat_template_kwargs"]; exists {
		t.Fatalf("Ollama payload should not inject chat_template_kwargs: %#v", pOllama)
	}

	// 2. Apple oMLX (custom port) -> chat_template_kwargs.enable_thinking=false only.
	pOMLX := map[string]any{}
	if !ApplyDisableThinkingPayload(pOMLX, "http://127.0.0.1:11436/v1/chat/completions", localCfg) {
		t.Fatal("expected injected=true for custom-port oMLX")
	}
	ctk, ok := pOMLX["chat_template_kwargs"].(map[string]any)
	if !ok || ctk["enable_thinking"] != false {
		t.Fatalf("oMLX payload missing chat_template_kwargs.enable_thinking=false: %#v", pOMLX)
	}
	if _, exists := pOMLX["think"]; exists {
		t.Fatalf("oMLX payload should not include Ollama-only think key: %#v", pOMLX)
	}

	// 3. Strict official OpenAI -> skipped completely.
	pOpenAI := map[string]any{}
	if ApplyDisableThinkingPayload(pOpenAI, "https://api.openai.com/v1/chat/completions", localCfg) {
		t.Fatalf("strict OpenAI endpoint must not inject unknown thinking fields: %#v", pOpenAI)
	}
	if len(pOpenAI) != 0 {
		t.Fatalf("expected empty OpenAI payload, got %#v", pOpenAI)
	}

	// 4. Generic third-party OpenAI-compat -> injects both + StripDisableThinkingPayload removes both cleanly.
	pCustom := map[string]any{"model": "qwen"}
	if !ApplyDisableThinkingPayload(pCustom, "http://127.0.0.1:9999/v1/chat/completions", localCfg) {
		t.Fatal("expected injected=true for generic OpenAI-compat endpoint")
	}
	if pCustom["think"] != false || pCustom["chat_template_kwargs"] == nil {
		t.Fatalf("expected both think and chat_template_kwargs for generic endpoint: %#v", pCustom)
	}
	StripDisableThinkingPayload(pCustom)
	if _, ok := pCustom["think"]; ok {
		t.Fatalf("StripDisableThinkingPayload did not remove think")
	}
	if _, ok := pCustom["chat_template_kwargs"]; ok {
		t.Fatalf("StripDisableThinkingPayload did not remove chat_template_kwargs")
	}
	if pCustom["model"] != "qwen" {
		t.Fatalf("StripDisableThinkingPayload mutated unrelated fields")
	}
}

func TestCustomOllamaAndLMStudioLoopbackURLPersistence(t *testing.T) {
	cfg := DefaultConfig()
	cfg.LocalLLM.RuntimeMode = LocalRuntimeOllama
	cfg.LocalLLM.OllamaBaseURL = "http://127.0.0.1:11435/v1"
	cfg.LocalLLM.LMStudioBaseURL = "http://localhost:1235"

	if err := cfg.Validate(); err != nil {
		t.Fatalf("custom Ollama/LM Studio loopback ports should validate cleanly: %v", err)
	}
	if got := cfg.LocalLLM.EffectiveOllamaBaseURL(); got != "http://127.0.0.1:11435/v1" {
		t.Fatalf("EffectiveOllamaBaseURL() = %q", got)
	}
	if got := cfg.LocalLLM.EffectiveOllamaPort(); got != 11435 {
		t.Fatalf("EffectiveOllamaPort() = %d", got)
	}
	if got := cfg.LocalLLM.EffectiveLMStudioBaseURL(); got != "http://localhost:1235/v1" {
		t.Fatalf("EffectiveLMStudioBaseURL() = %q", got)
	}
	if got := cfg.LocalLLM.EffectiveLMStudioPort(); got != 1235 {
		t.Fatalf("EffectiveLMStudioPort() = %d", got)
	}
	if got := cfg.LocalLLM.LoopbackBaseURLForMode(LocalRuntimeOllama); got != "http://127.0.0.1:11435/v1" {
		t.Fatalf("LoopbackBaseURLForMode(Ollama) = %q", got)
	}
	if got := cfg.LocalLLM.LoopbackBaseURLForMode(LocalRuntimeLMStudio); got != "http://localhost:1235/v1" {
		t.Fatalf("LoopbackBaseURLForMode(LMStudio) = %q", got)
	}

	// Empty fields fall back cleanly to defaults.
	def := DefaultConfig().LocalLLM
	if got := def.EffectiveOllamaBaseURL(); got != DefaultOllamaBaseURL {
		t.Fatalf("default EffectiveOllamaBaseURL() = %q, want %q", got, DefaultOllamaBaseURL)
	}
	if got := def.EffectiveLMStudioBaseURL(); got != DefaultLMStudioBaseURL {
		t.Fatalf("default EffectiveLMStudioBaseURL() = %q, want %q", got, DefaultLMStudioBaseURL)
	}

	// Persist and reload via Store round-trip.
	storePath := filepath.Join(t.TempDir(), "config.json")
	st, err := NewStore(storePath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if err := st.Save(cfg); err != nil {
		t.Fatalf("Store.Save: %v", err)
	}
	loaded, err := st.Load()
	if err != nil {
		t.Fatalf("Store.Load: %v", err)
	}
	if loaded.Config.LocalLLM.OllamaBaseURL != "http://127.0.0.1:11435/v1" ||
		loaded.Config.LocalLLM.LMStudioBaseURL != "http://localhost:1235" {
		t.Fatalf("round-trip mismatch: %+v", loaded.Config.LocalLLM)
	}

	// ApplyProfile(ProfileLocalPrivacy) must reuse custom loopback URLs and DetectProfile must recognize them.
	ollamaProf := ApplyProfile(loaded.Config, ProfileLocalPrivacy)
	if ollamaProf.Provider.CustomBaseURL != "http://127.0.0.1:11435/v1" || DetectProfile(ollamaProf) != ProfileLocalPrivacy {
		t.Fatalf("Ollama custom ApplyProfile/DetectProfile mismatch: url=%q profile=%q", ollamaProf.Provider.CustomBaseURL, DetectProfile(ollamaProf))
	}
	lmsBase := loaded.Config.Clone()
	lmsBase.LocalLLM.RuntimeMode = LocalRuntimeLMStudio
	lmsProf := ApplyProfile(lmsBase, ProfileLocalPrivacy)
	if lmsProf.Provider.CustomBaseURL != "http://localhost:1235/v1" || DetectProfile(lmsProf) != ProfileLocalPrivacy {
		t.Fatalf("LM Studio custom ApplyProfile/DetectProfile mismatch: url=%q profile=%q", lmsProf.Provider.CustomBaseURL, DetectProfile(lmsProf))
	}

	// Thinking payload routing uses custom Ollama/LM Studio ports accurately.
	pOllama := map[string]any{}
	if !ApplyDisableThinkingPayload(pOllama, "http://127.0.0.1:11435/v1/chat/completions", cfg.LocalLLM) || pOllama["think"] != false {
		t.Fatalf("custom Ollama thinking payload mismatch: %#v", pOllama)
	}
	if _, hasCTK := pOllama["chat_template_kwargs"]; hasCTK {
		t.Fatalf("custom Ollama should not inject chat_template_kwargs: %#v", pOllama)
	}
	pLMS := map[string]any{}
	if !ApplyDisableThinkingPayload(pLMS, "http://127.0.0.1:1235/v1/chat/completions", cfg.LocalLLM) {
		t.Fatalf("expected custom LM Studio thinking payload injection")
	}
	if ctk, ok := pLMS["chat_template_kwargs"].(map[string]any); !ok || ctk["enable_thinking"] != false {
		t.Fatalf("custom LM Studio thinking payload mismatch: %#v", pLMS)
	}

	// Reject non-loopback, HTTPS, userinfo, query, bad port, bad path, and colliding managed ports.
	badURLs := []string{
		"https://127.0.0.1:11435/v1",
		"http://example.com:11435/v1",
		"http://user:pass@127.0.0.1:11435/v1",
		"http://127.0.0.1:11435/v1?x=1",
		"http://127.0.0.1:80/v1",
		"http://127.0.0.1:11435/api/v1",
		"http://127.0.0.1:13305/v1", // Lemonade conflict
		"http://127.0.0.1:8000/v1",  // oMLX conflict
		"http://127.0.0.1:18492/v1", // Embedded conflict
	}
	for _, bad := range badURLs {
		c1 := DefaultConfig()
		c1.LocalLLM.OllamaBaseURL = bad
		if err := c1.Validate(); err == nil {
			t.Fatalf("expected Validate() to reject invalid ollama_base_url %q", bad)
		}
		c2 := DefaultConfig()
		c2.LocalLLM.LMStudioBaseURL = bad
		if err := c2.Validate(); err == nil {
			t.Fatalf("expected Validate() to reject invalid lmstudio_base_url %q", bad)
		}
	}
	// Cross-field collision between custom Ollama and custom LM Studio ports must fail validation.
	collide := DefaultConfig()
	collide.LocalLLM.OllamaBaseURL = "http://127.0.0.1:11440/v1"
	collide.LocalLLM.LMStudioBaseURL = "http://127.0.0.1:11440/v1"
	if err := collide.Validate(); err == nil {
		t.Fatal("expected Validate() to reject colliding custom Ollama and LM Studio ports")
	}

	// Token isolation: embedded runtime.token MUST NEVER be issued to custom Ollama or LM Studio ports.
	tokFile := filepath.Join(t.TempDir(), "runtime.token")
	rawTok, _ := json.Marshal(LocalLLMTokenRecord{Port: 11435, Token: "embedded-runtime-secret"})
	if err := os.WriteFile(tokFile, rawTok, 0o600); err != nil {
		t.Fatalf("write fake token file: %v", err)
	}
	t.Setenv(LocalLLMTokenFileEnv, tokFile)
	if tok, err := ResolveLocalTokenForURL(cfg.LocalLLM, "", "http://127.0.0.1:11435/v1/chat/completions", nil); err != nil || len(tok) != 0 {
		t.Fatalf("expected no token leaked to custom Ollama port, got len=%d err=%v", len(tok), err)
	}

	// SessionPolicy reauthorization and PolicyHash cover both OllamaBaseURL and LMStudioBaseURL.
	baseCfg := DefaultConfig()
	p0, _ := BuildSessionPolicy(SessionPolicyInput{SessionID: "s1", Epoch: 1, PinnedDisplayID: "d1", Config: baseCfg})
	cOllama := baseCfg.Clone()
	cOllama.LocalLLM.OllamaBaseURL = "http://127.0.0.1:11435/v1"
	pOllamaPol, _ := BuildSessionPolicy(SessionPolicyInput{SessionID: "s1", Epoch: 1, PinnedDisplayID: "d1", Config: cOllama})
	if need, _ := p0.RequiresReauthorization(pOllamaPol); !need || p0.PolicyHash() == pOllamaPol.PolicyHash() {
		t.Fatal("SessionPolicy must reauthorize and change hash when OllamaBaseURL changes")
	}
	cLMS := baseCfg.Clone()
	cLMS.LocalLLM.LMStudioBaseURL = "http://127.0.0.1:1235/v1"
	pLMSPol, _ := BuildSessionPolicy(SessionPolicyInput{SessionID: "s1", Epoch: 1, PinnedDisplayID: "d1", Config: cLMS})
	if need, _ := p0.RequiresReauthorization(pLMSPol); !need || p0.PolicyHash() == pLMSPol.PolicyHash() {
		t.Fatal("SessionPolicy must reauthorize and change hash when LMStudioBaseURL changes")
	}
}
