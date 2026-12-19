package config

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/web-casa/divemakeup/internal/buildflags"
)

func TestV052SingleSourceOfTruthCatalogAndSafeQwenMigration(t *testing.T) {
	// 1. Qwen presets MUST contain verified official IDs and NEVER hallucinated qwen3.6-omni-realtime.
	qwenPresets := QwenRealtimePresets()
	if len(qwenPresets) < 2 {
		t.Fatalf("expected >=2 verified Qwen realtime presets, got %v", qwenPresets)
	}
	has38, has35Plus, has35Flash := false, false, false
	for _, id := range qwenPresets {
		if strings.Contains(strings.ToLower(id), "qwen3.6") {
			t.Fatalf("hallucinated model ID %q must never exist in QwenRealtimePresets", id)
		}
		switch id {
		case "qwen3.8-omni-flash-realtime":
			has38 = true
		case "qwen3.5-omni-plus-realtime":
			has35Plus = true
		case "qwen3.5-omni-flash-realtime":
			has35Flash = true
		}
		if capEntry, ok := LookupModelCapability(id); !ok || capEntry.FunctionCalling != CapSupported {
			t.Errorf("Qwen preset %q missing verified capability catalog entry: ok=%v entry=%+v", id, ok, capEntry)
		}
	}
	if !has38 || !has35Plus || !has35Flash {
		t.Fatalf("missing verified Qwen realtime presets: 3.8=%v 3.5-plus=%v 3.5-flash=%v", has38, has35Plus, has35Flash)
	}

	// 2. Codex P1-8: Safe migration of mistaken qwen3.6-omni-realtime ONLY on cn/intl (never breaks US region).
	cfgCN := DefaultConfig()
	cfgCN.Provider.Active = ProviderQwen
	cfgCN.Provider.QwenRegion = QwenRegionCN
	cfgCN.Provider.QwenModel = "qwen3.6-omni-realtime"
	migratedCN, notesCN := MigrateDeprecatedModelIDs(cfgCN)
	if migratedCN.Provider.QwenModel != DefaultQwenModel || len(notesCN) == 0 {
		t.Fatalf("expected CN qwen3.6-omni-realtime migrated to %q, got %q notes=%v", DefaultQwenModel, migratedCN.Provider.QwenModel, notesCN)
	}
	if err := migratedCN.Validate(); err != nil {
		t.Fatalf("migrated CN config failed validation: %v", err)
	}

	cfgUS := DefaultConfig()
	cfgUS.Provider.Active = ProviderQwen
	cfgUS.Provider.QwenRegion = QwenRegionUS
	cfgUS.Provider.QwenModel = "qwen3.6-omni-realtime"
	migratedUS, _ := MigrateDeprecatedModelIDs(cfgUS)
	if migratedUS.Provider.QwenModel != "qwen3.6-omni-realtime" {
		t.Fatalf("US-region config must NOT be silently migrated to cn/intl-only qwen3.8, got %q", migratedUS.Provider.QwenModel)
	}

	// 3. DecisionPresets includes LM Studio alongside Ollama and Built-in local runtimes.
	hasLMStudio := false
	for _, p := range DecisionPresets() {
		if p.ID == "local_lmstudio" && p.Local && strings.Contains(p.BaseURL, ":1234") {
			hasLMStudio = true
		}
	}
	if !hasLMStudio {
		t.Fatal("expected local_lmstudio preset in DecisionPresets()")
	}
	// 4. ZCode P2-2: EVERY built-in realtime preset across all providers MUST have a verified capability entry.
	for _, group := range [][]string{
		QwenRealtimePresets(),
		GeminiRealtimePresets(),
		OpenAIRealtimePresets(),
		DoubaoRealtimePresets(),
	} {
		for _, id := range group {
			if capEntry, ok := LookupModelCapability(id); !ok || capEntry.FunctionCalling != CapSupported {
				t.Errorf("realtime preset %q missing verified capability entry: ok=%v entry=%+v", id, ok, capEntry)
			}
		}
	}
}

func TestV052LocalLLMPerBackendModelsAndProfileDetectionCompatibility(t *testing.T) {
	cfg := DefaultConfig()
	cfg.LocalLLM.RuntimeMode = LocalRuntimeLMStudio
	cfg.LocalLLM.OllamaModel = "qwen3-vl:8b"
	cfg.LocalLLM.LMStudioModel = "gemma-4-e4b-it"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid LocalLLM multi-backend config rejected: %v", err)
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var roundTrip Config
	if err := json.Unmarshal(raw, &roundTrip); err != nil {
		t.Fatal(err)
	}
	if roundTrip.LocalLLM.OllamaModel != "qwen3-vl:8b" || roundTrip.LocalLLM.LMStudioModel != "gemma-4-e4b-it" {
		t.Fatalf("per-backend local model round-trip mismatch: %+v", roundTrip.LocalLLM)
	}

	// MatchManagedLocalMode distinguishes managed local runtimes from arbitrary custom loopback ports.
	if m, ok := cfg.LocalLLM.MatchManagedLocalMode("http://127.0.0.1:18492/v1"); !ok || m != LocalRuntimeEmbedded {
		t.Fatalf("expected :18492 -> embedded, got %q ok=%v", m, ok)
	}
	if m, ok := cfg.LocalLLM.MatchManagedLocalMode("http://127.0.0.1:11434/v1"); !ok || m != LocalRuntimeOllama {
		t.Fatalf("expected :11434 -> ollama, got %q ok=%v", m, ok)
	}
	if m, ok := cfg.LocalLLM.MatchManagedLocalMode("http://127.0.0.1:1234/v1"); !ok || m != LocalRuntimeLMStudio {
		t.Fatalf("expected :1234 -> lmstudio, got %q ok=%v", m, ok)
	}
	if _, ok := cfg.LocalLLM.MatchManagedLocalMode("http://127.0.0.1:8080/v1"); ok {
		t.Fatal("arbitrary loopback port :8080 must NOT be misclassified as managed local runtime")
	}

	// Codex P1-5: ApplyProfile(ProfileLocalPrivacy) follows embedded/ollama/lmstudio AND DetectProfile
	// recognizes ALL three plus legacy :11434 configs!
	for _, mode := range []LocalRuntimeMode{LocalRuntimeEmbedded, LocalRuntimeOllama, LocalRuntimeLMStudio} {
		base := DefaultConfig()
		base.LocalLLM.RuntimeMode = mode
		applied := ApplyProfile(base, ProfileLocalPrivacy)
		if applied.Provider.CustomBaseURL != base.LocalLLM.LoopbackBaseURL() {
			t.Errorf("mode=%s: expected CustomBaseURL=%q, got %q", mode, base.LocalLLM.LoopbackBaseURL(), applied.Provider.CustomBaseURL)
		}
		if got := DetectProfile(applied); got != ProfileLocalPrivacy {
			t.Errorf("mode=%s: DetectProfile returned %q, want %q", mode, got, ProfileLocalPrivacy)
		}
	}

	// Legacy :11434 profile loaded while LocalLLM.RuntimeMode is default (embedded) MUST still detect as ProfileLocalPrivacy.
	legacy := ApplyProfile(func() Config {
		c := DefaultConfig()
		c.LocalLLM.RuntimeMode = LocalRuntimeOllama
		return c
	}(), ProfileLocalPrivacy)
	legacy.LocalLLM.RuntimeMode = ""
	if got := DetectProfile(legacy); got != ProfileLocalPrivacy {
		t.Fatalf("legacy :11434 LocalPrivacy config misclassified as %q", got)
	}
}

func TestV052UpdateCheckClosedErrorSanitization(t *testing.T) {
	res := CheckLatestReleaseWithTransport(context.Background(), "0.5.2", true, "https://evil.example/latest?token=secret123", nil)
	if buildflags.DisableSelfUpdate {
		if res.Error != ErrSelfUpdateDisabled.Error() {
			t.Fatalf("expected ErrSelfUpdateDisabled on store build, got %q", res.Error)
		}
		return
	}
	if res.Error != "update_err:disallowed_url" || strings.Contains(res.Error, "secret123") || strings.Contains(res.Error, "evil.example") {
		t.Fatalf("expected closed update_err:disallowed_url without URL leakage, got %q", res.Error)
	}
}
