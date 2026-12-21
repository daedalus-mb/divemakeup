package config

import (
	"errors"
	"testing"
)

func TestV030BackwardCompatibilityWithV026ConfigJSON(t *testing.T) {
	// Exact v0.2.6 JSON lacking profile, grounding, speech, fallback, and new decision/planner fields.
	v026JSON := []byte(`{
		"schema_version": 1,
		"provider": {
			"active": "openai",
			"qwen_region": "cn",
			"qwen_model": "qwen3.8-omni-flash-realtime",
			"gemini_model": "gemini-4-live",
			"openai_model": "gpt-realtime"
		},
		"decision": {
			"strategy": "local_first",
			"backend": "local"
		},
		"share": {
			"default_share_mode": 1,
			"authorized_display_ids": ["disp-1"],
			"include_secondary_tile": false
		},
		"audio": {
			"mic_enabled": true,
			"hands_free_enabled": false,
			"max_toggle_ptt_duration_sec": 45,
			"chime_enabled": true
		},
		"privacy": {
			"protect_terminals": true,
			"max_jpeg_bytes": 196608
		},
		"budget": {
			"max_session_minutes": 60,
			"soft_cost_warning_usd": 1.0,
			"hard_cost_limit_usd": 5.0
		},
		"ui": {
			"language": "zh",
			"theme": "light"
		}
	}`)
	cfg, err := ParseStrictJSON(v026JSON)
	if err != nil {
		t.Fatalf("v0.2.6 config must remain 100%% compatible under schema v1: %v", err)
	}
	if cfg.Grounding.EffectiveMode() != GroundingModeVLMOnly {
		t.Fatalf("expected default grounding mode vlm_only, got %q", cfg.Grounding.EffectiveMode())
	}
	if cfg.Decision.EffectiveVerifyMode() != VerifyModeOSOnly {
		t.Fatalf("expected default verify mode os_only, got %q", cfg.Decision.EffectiveVerifyMode())
	}
	if cfg.Provider.AllowOllamaRemote {
		t.Fatal("AllowOllamaRemote must default to false (fail-closed)")
	}
}

func TestV030ProfilesGroundingSpeechValidationAndPrefixGuard(t *testing.T) {
	base := DefaultConfig()
	for _, pid := range []ProfileID{ProfileLocalPrivacy, ProfileHybridValue, ProfileCloudFlagship, ProfileOfflineTutor} {
		cfg := ApplyProfile(base, pid)
		if err := cfg.Validate(); err != nil {
			t.Fatalf("ApplyProfile(%q) produced invalid config: %v", pid, err)
		}
	}

	// Phase 2 (v0.3.1 / ADR-0005): ax_only is now valid when native AX/UIA grounding is enabled.
	axCfg := DefaultConfig()
	axCfg.Grounding.Enabled = true
	axCfg.Grounding.Mode = GroundingModeAXOnly
	if err := axCfg.Validate(); err != nil {
		t.Fatalf("expected ax_only to validate cleanly in v0.3.1+, got %v", err)
	}

	// local_whisper MUST reject remote URLs.
	sttCfg := DefaultConfig()
	sttCfg.Speech.STTEnabled = true
	sttCfg.Speech.STTProvider = SpeechSTTLocalWhisper
	sttCfg.Speech.STTBaseURL = "https://remote.example.com/v1"
	if err := sttCfg.Validate(); !errors.Is(err, ErrDisallowedEndpoint) {
		t.Fatalf("expected ErrDisallowedEndpoint for non-loopback local_whisper, got %v", err)
	}

	// OpenRouter Realtime & OpenAI Responses WS are rejected fail-closed until full transport wiring (Pi P2-2).
	orCfg := DefaultConfig()
	orCfg.Provider.Active = ProviderGemini
	orCfg.Provider.OpenRouterRealtime = true
	if err := orCfg.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for unimplemented OpenRouterRealtime, got %v", err)
	}
	wsCfg := DefaultConfig()
	wsCfg.Provider.Active = ProviderOpenAI
	wsCfg.Provider.OpenAIResponsesWS = true
	if err := wsCfg.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for unimplemented OpenAIResponsesWS, got %v", err)
	}

	// Anti-footgun API key prefix check (zero secret echo).
	if m := CheckAPIKeyPrefix("openai", []byte("sk-ant-api03-dummy")); m == nil || m.DetectedVendor != "anthropic" {
		t.Fatalf("expected anthropic mismatch for openai, got %+v", m)
	}
	if m := CheckAPIKeyPrefix("anthropic", []byte("sk-ant-api03-dummy")); m != nil {
		t.Fatalf("valid anthropic prefix should pass, got %+v", m)
	}
	if m := CheckAPIKeyPrefix("qwen", []byte("AIzaSyDummyKey123456")); m == nil || m.DetectedVendor != "google" {
		t.Fatalf("expected google mismatch for qwen, got %+v", m)
	}

	// New inline secret keys must be rejected by ParseStrictJSON.
	if _, err := ParseStrictJSON([]byte(`{"schema_version":1,"stt_path_token":"deadbeef"}`)); !errors.Is(err, ErrInlineSecretForbidden) {
		t.Fatalf("expected ErrInlineSecretForbidden for stt_path_token, got %v", err)
	}
}

func TestV0710LocalSenseVoiceServiceTierAndFallbackValidation(t *testing.T) {
	// local_sensevoice defaults to loopback when STTBaseURL is empty and permits loopback URLs.
	sv := DefaultConfig()
	sv.Speech.STTEnabled = true
	sv.Speech.STTProvider = SpeechSTTLocalSenseVoice
	sv.Speech.STTBaseURL = ""
	if err := sv.Validate(); err != nil {
		t.Fatalf("expected local_sensevoice with empty URL to default to loopback and pass: %v", err)
	}
	if !sv.Speech.CanTranscribeAudio() {
		t.Fatal("expected CanTranscribeAudio()=true for enabled local_sensevoice with default loopback URL")
	}
	sv.Speech.STTBaseURL = "http://127.0.0.1:8179/v1"
	if err := sv.Validate(); err != nil {
		t.Fatalf("expected local_sensevoice with loopback URL to pass: %v", err)
	}
	sv.Speech.STTBaseURL = "https://remote.example.com/v1"
	if err := sv.Validate(); !errors.Is(err, ErrDisallowedEndpoint) {
		t.Fatalf("expected ErrDisallowedEndpoint for remote local_sensevoice URL, got %v", err)
	}
	sv.Privacy.AllowLANPlaintextHTTP = true
	sv.Speech.STTBaseURL = "http://192.168.1.50:8179/v1"
	if err := sv.Validate(); !errors.Is(err, ErrDisallowedEndpoint) {
		t.Fatalf("expected ErrDisallowedEndpoint for LAN local_sensevoice URL even with opt-in, got %v", err)
	}
	// Even when STTEnabled is false, non-empty non-loopback URL with local_sensevoice is rejected.
	sv.Speech.STTEnabled = false
	if err := sv.Validate(); !errors.Is(err, ErrDisallowedEndpoint) {
		t.Fatalf("expected ErrDisallowedEndpoint for disabled local_sensevoice with non-loopback URL, got %v", err)
	}

	// OpenAIServiceTier validation and normalization.
	for _, tier := range []string{"", "auto", "priority", "flex", "  PRIORITY  "} {
		cfg := DefaultConfig()
		cfg.Provider.OpenAIServiceTier = tier
		if err := cfg.Validate(); err != nil {
			t.Fatalf("expected valid openai_service_tier %q, got %v", tier, err)
		}
	}
	normCfg := DefaultConfig()
	normCfg.Provider.OpenAIServiceTier = "  Flex "
	if got := normCfg.Provider.EffectiveOpenAIServiceTier(); got != "flex" {
		t.Fatalf("expected normalized service tier 'flex', got %q", got)
	}
	badTier := DefaultConfig()
	badTier.Provider.OpenAIServiceTier = "turbo"
	if err := badTier.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for unsupported openai_service_tier, got %v", err)
	}

	// FallbackModel & CooldownSeconds validation.
	fb := DefaultConfig()
	fb.Fallback.Enabled = true
	fb.Fallback.FallbackProvider = ProviderOpenAI
	fb.Fallback.FallbackModel = "gpt-5-mini"
	fb.Fallback.CooldownSeconds = 30
	if err := fb.Validate(); err != nil {
		t.Fatalf("expected valid fallback config, got %v", err)
	}
	fb.Fallback.CooldownSeconds = -1
	if err := fb.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for negative cooldown_seconds, got %v", err)
	}
}
