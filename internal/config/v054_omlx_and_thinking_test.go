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
