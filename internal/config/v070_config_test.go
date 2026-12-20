package config

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/web-casa/divemakeup/internal/buildflags"
)

func TestV070GLMRealtimeBlockedInValidate(t *testing.T) {
	for _, model := range []string{"glm-realtime-flash", "glm-realtime-air", "GLM-REALTIME-PLUS"} {
		cfg := DefaultConfig()
		cfg.Provider.Active = ProviderCustom
		cfg.Provider.CustomBaseURL = "https://open.bigmodel.cn/api/paas/v4"
		cfg.Provider.CustomModel = model
		err := cfg.Validate()
		if !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("model %q: expected ErrInvalidConfig, got %v", model, err)
		}
		meta, _ := LookupModelCapability(model)
		if !strings.Contains(err.Error(), meta.VideoFCWarning) {
			t.Fatalf("model %q: expected VideoFCWarning %q in error %q", model, meta.VideoFCWarning, err.Error())
		}
	}

	// Inactive stale CustomModel must NOT block saving another valid active provider.
	cfg := DefaultConfig()
	cfg.Provider.Active = ProviderGemini
	cfg.Provider.CustomModel = "glm-realtime-flash"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("inactive stale glm-realtime-flash CustomModel should not block valid Gemini config: %v", err)
	}
}

func TestV070AllowLANPlaintextHTTPPolicy(t *testing.T) {
	// Default policy MUST reject LAN plaintext HTTP.
	base := DefaultConfig()
	if base.Privacy.AllowLANPlaintextHTTP {
		t.Fatal("AllowLANPlaintextHTTP must default to false")
	}
	base.Provider.Active = ProviderCustom
	base.Provider.CustomBaseURL = "http://192.168.1.50:11434/v1"
	if err := base.Validate(); !errors.Is(err, ErrDisallowedEndpoint) {
		t.Fatalf("expected ErrDisallowedEndpoint with default policy, got %v", err)
	}
	if _, err := VerifyCustomHTTPEndpoint("http://192.168.1.50:11434/v1"); !errors.Is(err, ErrDisallowedEndpoint) {
		t.Fatalf("VerifyCustomHTTPEndpoint must keep rejecting LAN HTTP, got %v", err)
	}

	// Allowed numeric RFC1918 IPv4 and IPv6 ULA with explicit port when opted in.
	allowed := []string{
		"http://10.0.0.5:11434/v1",
		"http://172.16.2.3:8000/v1",
		"http://192.168.1.50:1234/v1",
		"http://[fc00::1]:8080/v1",
		"http://[fd12:3456:789a::1]:11434/v1",
	}
	for _, raw := range allowed {
		got, err := VerifyCustomHTTPEndpointWithPolicy(raw, true)
		if err != nil || got != raw {
			t.Errorf("expected allowed LAN HTTP %q, got %q err=%v", raw, got, err)
		}
		if sk := VendorFallbackSecretKeyForURL(raw); sk != "" {
			t.Errorf("VendorFallbackSecretKeyForURL(%q) must never return a key, got %q", raw, sk)
		}
	}

	// Rejected even when allowLANPlaintext == true.
	rejected := []string{
		"http://192.168.1.50/v1",                // missing port
		"http://192.168.1.50:/v1",               // empty port
		"http://192.168.1.50:0/v1",              // invalid port 0
		"http://192.168.1.50:70000/v1",          // invalid port > 65535
		"http://8.8.8.8:8080/v1",                // public IP
		"http://172.32.0.1:8080/v1",             // outside 172.16/12
		"http://169.254.169.254:80/latest",      // link-local / cloud metadata
		"http://[fd00:ec2::254]:80/latest",      // AWS IPv6 IMDS metadata (inside fc00::/7)
		"http://[fd00:ec2::1]:8080/v1",          // AWS IPv6 IMDS prefix
		"http://[fe80::1]:8080/v1",              // IPv6 link-local
		"http://[febf::1]:8080/v1",              // IPv6 link-local upper edge (fe80::/10)
		"http://[fe80::1%25eth0]:8080/v1",       // IPv6 zone ID
		"http://[::ffff:192.168.1.50]:11434/v1", // IPv4-mapped IPv6 ambiguity
		"http://ollama.local:11434/v1",          // mDNS hostname (DNS rebinding risk)
		"http://evil.com:11434/v1",              // arbitrary hostname
		"http://user:pass@192.168.1.50:11434/v1",
	}
	for _, raw := range rejected {
		if _, err := VerifyCustomHTTPEndpointWithPolicy(raw, true); !errors.Is(err, ErrDisallowedEndpoint) {
			t.Errorf("expected ErrDisallowedEndpoint for %q even with LAN opt-in, got %v", raw, err)
		}
	}

	// Full Config.Validate() + BuildSessionPolicy honor AllowLANPlaintextHTTP across HTTP role URLs.
	lanCfg := DefaultConfig()
	lanCfg.Privacy.AllowLANPlaintextHTTP = true
	lanCfg.Provider.Active = ProviderCustom
	lanCfg.Provider.CustomBaseURL = "http://192.168.1.50:11434/v1"
	lanCfg.Decision.Strategy = DecisionStrategyHybrid
	lanCfg.Decision.Backend = DecisionBackendStructured
	lanCfg.Decision.StructuredURL = "http://10.0.0.10:8000/v1"
	lanCfg.Decision.OpenAIURL = "http://172.16.0.10:8001/v1"
	lanCfg.Decision.JevURL = "http://[fd00::1]:8002/v1"
	lanCfg.Grounding.Enabled = true
	lanCfg.Grounding.BaseURL = "http://192.168.1.51:11434/v1"
	lanCfg.Planner.Enabled = true
	lanCfg.Planner.BaseURL = "http://192.168.1.52:1234/v1"
	lanCfg.Speech.STTEnabled = true
	lanCfg.Speech.STTProvider = SpeechSTTOpenAICompat
	lanCfg.Speech.STTBaseURL = "http://192.168.1.53:8178/v1"
	lanCfg.Speech.TTSEnabled = true
	lanCfg.Speech.TTSProvider = SpeechTTSOpenAICompat
	lanCfg.Speech.TTSBaseURL = "http://192.168.1.54:8179/v1"
	lanCfg.Audio.TurnJudgeEndpoint = "http://192.168.1.55:11434/v1"
	if err := lanCfg.Validate(); err != nil {
		t.Fatalf("expected valid LAN plaintext config when opted in, got %v", err)
	}
	lanPolicy, err := BuildSessionPolicy(SessionPolicyInput{
		Config:          lanCfg,
		SessionID:       "sess-lan",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy failed for valid opted-in LAN HTTP config: %v", err)
	}
	if !lanPolicy.CustomAPIKeyOptional() {
		t.Fatal("expected CustomAPIKeyOptional=true for opted-in LAN RFC1918 HTTP custom endpoint")
	}

	// audio.turn_judge_endpoint MUST be rejected when AllowLANPlaintextHTTP is false.
	noLANJudge := DefaultConfig()
	noLANJudge.Audio.TurnJudgeEndpoint = "http://192.168.1.55:11434/v1"
	if err := noLANJudge.Validate(); !errors.Is(err, ErrDisallowedEndpoint) {
		t.Fatalf("turn_judge_endpoint must reject LAN HTTP when AllowLANPlaintextHTTP=false, got %v", err)
	}

	// IsKeylessLocalEndpoint + KeyOptionalWithPolicy consistency checks.
	if !IsKeylessLocalEndpoint("http://127.0.0.1:11434/v1", false) {
		t.Fatal("loopback must always be keyless")
	}
	if IsKeylessLocalEndpoint("http://192.168.1.50:11434/v1", false) {
		t.Fatal("LAN HTTP must NOT be keyless when allowLAN=false")
	}
	for _, raw := range allowed {
		if !IsKeylessLocalEndpoint(raw, true) {
			t.Errorf("IsKeylessLocalEndpoint(%q, true) = false, want true", raw)
		}
	}
	for _, raw := range append(rejected, "https://api.openai.com/v1", "https://192.168.1.50:11434/v1") {
		if IsKeylessLocalEndpoint(raw, true) {
			t.Errorf("IsKeylessLocalEndpoint(%q, true) = true, want false", raw)
		}
	}
	// Verify Decision / Planner / Grounding KeyOptional() stays fail-closed (false) and *WithPolicy(true) allows LAN HTTP.
	if lanCfg.Decision.KeyOptional() || !lanCfg.Decision.KeyOptionalWithPolicy(true) {
		t.Fatalf("DecisionConfig KeyOptional mismatch: default=%v withLAN=%v", lanCfg.Decision.KeyOptional(), lanCfg.Decision.KeyOptionalWithPolicy(true))
	}
	decOpenAI := lanCfg.Decision
	decOpenAI.Backend = DecisionBackendOpenAI
	if decOpenAI.KeyOptional() || !decOpenAI.KeyOptionalWithPolicy(true) {
		t.Fatalf("DecisionConfig(openai) KeyOptional mismatch")
	}
	decJev := lanCfg.Decision
	decJev.Backend = DecisionBackendJev
	if decJev.KeyOptional() || !decJev.KeyOptionalWithPolicy(true) {
		t.Fatalf("DecisionConfig(jev) KeyOptional mismatch")
	}
	if lanCfg.Planner.KeyOptional() || !lanCfg.Planner.KeyOptionalWithPolicy(true) {
		t.Fatalf("PlannerConfig KeyOptional mismatch: default=%v withLAN=%v", lanCfg.Planner.KeyOptional(), lanCfg.Planner.KeyOptionalWithPolicy(true))
	}
	if lanCfg.Grounding.KeyOptional() || !lanCfg.Grounding.KeyOptionalWithPolicy(true) {
		t.Fatalf("GroundingConfig KeyOptional mismatch: default=%v withLAN=%v", lanCfg.Grounding.KeyOptional(), lanCfg.Grounding.KeyOptionalWithPolicy(true))
	}

	// CustomAPIKeyOptional must remain false when AllowLANPlaintextHTTP is false or endpoint is public HTTPS.
	pubCfg := DefaultConfig()
	pubCfg.Provider.Active = ProviderCustom
	pubCfg.Provider.CustomBaseURL = "https://api.openai.com/v1"
	pubCfg.Privacy.AllowLANPlaintextHTTP = true
	pubPolicy, err := BuildSessionPolicy(SessionPolicyInput{
		Config:          pubCfg,
		SessionID:       "sess-pub",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy public HTTPS failed: %v", err)
	}
	if pubPolicy.CustomAPIKeyOptional() {
		t.Fatal("public HTTPS custom endpoint must NEVER be keyless even when AllowLANPlaintextHTTP=true")
	}

	// local_whisper MUST still stay strictly loopback-only even when AllowLANPlaintextHTTP is true.
	lwCfg := lanCfg.Clone()
	lwCfg.Speech.STTProvider = SpeechSTTLocalWhisper
	if err := lwCfg.Validate(); !errors.Is(err, ErrDisallowedEndpoint) {
		t.Fatalf("local_whisper must reject non-loopback LAN HTTP even with opt-in, got %v", err)
	}
}

func TestV070CLIBridgeTier1AndTier2OptIn(t *testing.T) {
	tier1 := []CLIBridgeKind{CLIBridgeNone, CLIBridgeCodex, CLIBridgeOpenCode, CLIBridgeClaude, CLIBridgePi}
	for _, k := range tier1 {
		if !k.Valid() || k.IsTier2() {
			t.Errorf("tier-1 kind %q: Valid=%v IsTier2=%v", k, k.Valid(), k.IsTier2())
		}
		if k.IsEnabled() != (k != CLIBridgeNone) {
			t.Errorf("tier-1 kind %q: unexpected IsEnabled=%v", k, k.IsEnabled())
		}
		cfg := DefaultConfig()
		cfg.Planner.CLIBridge = k
		err := cfg.Validate()
		if buildflags.IsStoreBuild() && k != CLIBridgeNone {
			if !errors.Is(err, ErrInvalidConfig) {
				t.Errorf("store build must reject non-empty tier-1 kind %q, got %v", k, err)
			}
		} else if err != nil {
			t.Errorf("tier-1 kind %q should validate without opt-in, got %v", k, err)
		}
	}

	tier2 := []CLIBridgeKind{
		CLIBridgeAgy, CLIBridgeKimi, CLIBridgeCursor, CLIBridgeCopilot,
		CLIBridgeGemini, CLIBridgeQoder, CLIBridgeCodeBuddy, CLIBridgeQwenCode,
	}
	for _, k := range tier2 {
		if !k.Valid() || !k.IsTier2() || !k.IsEnabled() {
			t.Errorf("tier-2 kind %q: Valid=%v IsTier2=%v IsEnabled=%v", k, k.Valid(), k.IsTier2(), k.IsEnabled())
		}
		cfg := DefaultConfig()
		cfg.Planner.CLIBridge = k
		if err := cfg.Validate(); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("tier-2 kind %q must fail closed without opt-in, got %v", k, err)
		}
		cfg.Planner.CLIBridgeTier2OptIn = true
		err := cfg.Validate()
		if buildflags.IsStoreBuild() {
			if !errors.Is(err, ErrInvalidConfig) {
				t.Errorf("store build must reject opted-in tier-2 kind %q, got %v", k, err)
			}
		} else if err != nil {
			t.Errorf("tier-2 kind %q with opt-in should validate, got %v", k, err)
		}
	}

	unknown := CLIBridgeKind("unknown-cli")
	if unknown.Valid() {
		t.Fatal("unknown CLI bridge kind must not be Valid()")
	}
	badCfg := DefaultConfig()
	badCfg.Planner.CLIBridge = unknown
	badCfg.Planner.CLIBridgeTier2OptIn = true
	if err := badCfg.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for unknown cli_bridge, got %v", err)
	}
}

func TestV071CLIBridgeModelValidationAndJSONRoundTrip(t *testing.T) {
	validModels := []string{
		"",
		"   ",
		"gpt-5-codex",
		"anthropic/claude-sonnet-4-5",
		"qwen3-coder-plus",
		strings.Repeat("a", 128),
	}
	for _, m := range validModels {
		if err := ValidateCLIBridgeModelID(m); err != nil {
			t.Errorf("ValidateCLIBridgeModelID(%q) unexpected error: %v", m, err)
		}
		cfg := DefaultConfig()
		cfg.Planner.CLIBridgeModel = m
		if err := cfg.Validate(); err != nil {
			t.Errorf("Config.Validate() with CLIBridgeModel=%q unexpected error: %v", m, err)
		}
	}

	invalidModels := []struct {
		name string
		val  string
	}{
		{"leading_dash", "-flag"},
		{"leading_double_dash", "--model=gpt-5"},
		{"space", "gpt 5"},
		{"tab", "gpt\t5"},
		{"cr", "gpt\r5"},
		{"lf", "gpt\n5"},
		{"nbsp", "gpt\u00a05"},
		{"comma", "gpt-5,claude"},
		{"nul", "gpt\x005"},
		{"bell", "gpt\x075"},
		{"del", "gpt\x7f5"},
		{"too_long_129", strings.Repeat("m", 129)},
	}
	for _, tc := range invalidModels {
		if err := ValidateCLIBridgeModelID(tc.val); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("%s: ValidateCLIBridgeModelID expected ErrInvalidConfig, got %v", tc.name, err)
		}
		cfg := DefaultConfig()
		cfg.Planner.CLIBridgeModel = tc.val
		if err := cfg.Validate(); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("%s: Config.Validate() expected ErrInvalidConfig, got %v", tc.name, err)
		}
	}

	cfg := DefaultConfig()
	cfg.Planner.CLIBridgeModel = "gpt-5-codex"
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"cli_bridge_model":"gpt-5-codex"`) {
		t.Fatalf("expected cli_bridge_model JSON key, got %s", string(raw))
	}
	parsed, err := ParseStrictJSON(raw)
	if err != nil {
		t.Fatalf("ParseStrictJSON failed: %v", err)
	}
	if parsed.Planner.CLIBridgeModel != "gpt-5-codex" {
		t.Fatalf("CLIBridgeModel round-trip mismatch: got %q", parsed.Planner.CLIBridgeModel)
	}
}

func TestV070UIConfigAdditiveFieldsAndValidation(t *testing.T) {
	def := DefaultConfig()
	if !def.UI.EffectiveEarconsEnabled() {
		t.Fatal("EffectiveEarconsEnabled must default to true when nil")
	}
	if def.UI.EffectiveShowInMode() != "both" {
		t.Fatalf("EffectiveShowInMode must default to 'both', got %q", def.UI.EffectiveShowInMode())
	}

	earconsOff := false
	cfg := DefaultConfig()
	cfg.UI.LiveBarAnchorX = 128.5
	cfg.UI.LiveBarAnchorY = -42.25
	cfg.UI.LiveBarAnchorSet = true
	cfg.UI.LiveBarAnchorEdge = "right"
	cfg.UI.LiveBarCollapsed = true
	cfg.UI.EarconsEnabled = &earconsOff
	cfg.UI.CustomInstructions = strings.Repeat("妆", 2000) // exactly 2000 multibyte runes
	cfg.UI.ShowInMode = "menubar"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid v0.7.0 UIConfig rejected: %v", err)
	}

	// Clone must deep-copy EarconsEnabled pointer.
	cloned := cfg.Clone()
	*cloned.UI.EarconsEnabled = true
	if cfg.UI.EffectiveEarconsEnabled() {
		t.Fatal("Clone did not deep-copy UI.EarconsEnabled")
	}

	// Round-trip through strict JSON parser.
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseStrictJSON(raw)
	if err != nil {
		t.Fatalf("ParseStrictJSON round-trip failed: %v", err)
	}
	if !parsed.UI.LiveBarAnchorSet || parsed.UI.LiveBarAnchorX != 128.5 || parsed.UI.LiveBarAnchorY != -42.25 ||
		parsed.UI.LiveBarAnchorEdge != "right" || !parsed.UI.LiveBarCollapsed ||
		parsed.UI.EffectiveEarconsEnabled() || parsed.UI.EffectiveShowInMode() != "menubar" {
		t.Fatalf("UIConfig round-trip mismatch: %+v", parsed.UI)
	}

	// Invalid coordinates, enums, and rune overflow must fail closed.
	invalidCases := []struct {
		name   string
		mutate func(*Config)
	}{
		{"nan_x", func(c *Config) { c.UI.LiveBarAnchorX = math.NaN() }},
		{"inf_y", func(c *Config) { c.UI.LiveBarAnchorY = math.Inf(1) }},
		{"out_of_range_x", func(c *Config) { c.UI.LiveBarAnchorX = 40000 }},
		{"out_of_range_y", func(c *Config) { c.UI.LiveBarAnchorY = -32769 }},
		{"bad_edge", func(c *Config) { c.UI.LiveBarAnchorEdge = "diagonal" }},
		{"instructions_too_long", func(c *Config) { c.UI.CustomInstructions = strings.Repeat("妆", 2001) }},
		{"bad_show_in_mode", func(c *Config) { c.UI.ShowInMode = "tray_only" }},
	}
	for _, tc := range invalidCases {
		c := DefaultConfig()
		tc.mutate(&c)
		if err := c.Validate(); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("%s: expected ErrInvalidConfig, got %v", tc.name, err)
		}
	}
}
