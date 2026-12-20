package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/decision"
	"github.com/web-casa/divemakeup/internal/engine/classic"
)

func TestResolveClassicPlannerFromPersistedL3PlannerConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	store, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.Planner.Enabled = true
	cfg.Planner.Protocol = config.CustomProtocolOpenAI
	cfg.Planner.BaseURL = "https://api.deepseek.com/v1"
	cfg.Planner.Model = "deepseek-v4-pro"
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	secrets := config.NewMemorySecretStore()
	if err := secrets.Set(config.SecretKeyPlannerAPIKey, []byte("sk-deepseek-planner-key")); err != nil {
		t.Fatalf("Set planner key: %v", err)
	}

	res, _, err := resolveClassicPlannerSettings(classicPlannerResolveOpts{
		ConfigPath: cfgPath,
		Secrets:    secrets,
	})
	if err != nil {
		t.Fatalf("resolveClassicPlannerSettings: %v", err)
	}
	defer config.ZeroBytes(res.APIKey)

	if res.Source != "config.planner" {
		t.Fatalf("expected source config.planner, got %q", res.Source)
	}
	if res.Endpoint != "https://api.deepseek.com/v1/chat/completions" {
		t.Fatalf("expected normalized /chat/completions endpoint, got %q", res.Endpoint)
	}
	if res.Model != "deepseek-v4-pro" || string(res.APIKey) != "sk-deepseek-planner-key" {
		t.Fatalf("unexpected planner resolution: model=%q keyLen=%d", res.Model, len(res.APIKey))
	}
}

func TestResolveClassicPlannerReusesCustomPrimaryWhenDisabled(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	store, _ := config.NewStore(cfgPath)
	cfg := config.DefaultConfig()
	cfg.Planner.Enabled = false
	cfg.Provider.Active = config.ProviderCustom
	cfg.Provider.CustomProtocol = config.CustomProtocolAnthropic
	cfg.Provider.CustomBaseURL = "https://api.anthropic.com/v1"
	cfg.Provider.CustomModel = "claude-sonnet-5-5"
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyCustomAPIKey, []byte("sk-ant-primary"))

	res, _, err := resolveClassicPlannerSettings(classicPlannerResolveOpts{
		ConfigPath: cfgPath,
		Secrets:    secrets,
	})
	if err != nil {
		t.Fatalf("resolveClassicPlannerSettings fallback: %v", err)
	}
	defer config.ZeroBytes(res.APIKey)

	if res.Source != "config.provider.custom" || res.Protocol != config.CustomProtocolAnthropic {
		t.Fatalf("expected custom primary fallback, got source=%q proto=%q", res.Source, res.Protocol)
	}
	if res.Endpoint != "https://api.anthropic.com/v1/messages" {
		t.Fatalf("expected /messages endpoint, got %q", res.Endpoint)
	}
	if string(res.APIKey) != "sk-ant-primary" {
		t.Fatal("expected custom primary API key from keychain")
	}
}

func TestResolveClassicPlannerLoopbackAllowsEmptyKeyAndRemoteFailsClosed(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	store, _ := config.NewStore(cfgPath)

	// 1. Loopback Ollama with empty key MUST succeed.
	cfg := config.DefaultConfig()
	cfg.Planner.Enabled = true
	cfg.Planner.BaseURL = "http://127.0.0.1:11434/v1"
	cfg.Planner.Model = "qwen2.5:14b"
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save loopback: %v", err)
	}
	res, _, err := resolveClassicPlannerSettings(classicPlannerResolveOpts{
		ConfigPath: cfgPath,
		Secrets:    config.NewMemorySecretStore(),
	})
	if err != nil {
		t.Fatalf("loopback empty key should succeed: %v", err)
	}
	if len(res.APIKey) != 0 || res.Endpoint != "http://127.0.0.1:11434/v1/chat/completions" {
		t.Fatalf("unexpected loopback resolution: %+v", res)
	}

	// 2. Remote HTTPS without key MUST fail closed.
	cfg.Planner.BaseURL = "https://api.openai.com/v1"
	cfg.Planner.Model = "gpt-5.4"
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save remote: %v", err)
	}
	if _, _, err := resolveClassicPlannerSettings(classicPlannerResolveOpts{
		ConfigPath: cfgPath,
		Secrets:    config.NewMemorySecretStore(),
	}); err == nil || !strings.Contains(err.Error(), "API key missing") {
		t.Fatalf("expected missing API key error for remote planner, got %v", err)
	}

	// 3. P2-3: Loopback Anthropic planner with empty key MUST succeed in both resolver and constructor.
	cfg.Planner.Enabled = true
	cfg.Planner.Protocol = config.CustomProtocolAnthropic
	cfg.Planner.BaseURL = "http://127.0.0.1:8080/v1"
	cfg.Planner.Model = "claude-local-proxy"
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save loopback anthropic: %v", err)
	}
	antRes, _, err := resolveClassicPlannerSettings(classicPlannerResolveOpts{
		ConfigPath: cfgPath,
		Secrets:    config.NewMemorySecretStore(),
	})
	if err != nil {
		t.Fatalf("P2-3: loopback anthropic resolver failed: %v", err)
	}
	ap, err := classic.NewAnthropicCompatPlanner(classic.AnthropicCompatConfig{
		Endpoint:    antRes.Endpoint,
		Model:       antRes.Model,
		APIKeyBytes: antRes.APIKey,
	})
	if err != nil {
		t.Fatalf("P2-3: NewAnthropicCompatPlanner must allow empty key on loopback: %v", err)
	}
	ap.Close()

	// 4. P2-4: Explicit missing OR corrupt -config file MUST fail closed (never silently fallback).
	if _, _, err := resolveClassicPlannerSettings(classicPlannerResolveOpts{
		ConfigPath:   filepath.Join(dir, "does-not-exist.json"),
		FlagEndpoint: "http://127.0.0.1:11434/v1",
		FlagModel:    "llama3",
	}); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("P2-4: expected fail-closed error for missing explicit -config, got %v", err)
	}
	corruptPath := filepath.Join(dir, "corrupt.json")
	_ = os.WriteFile(corruptPath, []byte(`{not valid json`), 0o600)
	if _, _, err := resolveClassicPlannerSettings(classicPlannerResolveOpts{
		ConfigPath:   corruptPath,
		FlagEndpoint: "http://127.0.0.1:11434/v1",
		FlagModel:    "llama3",
	}); err == nil || !strings.Contains(err.Error(), "corrupt") {
		t.Fatalf("P2-4: expected fail-closed error for corrupt -config, got %v", err)
	}
}

func TestBuildRuntimeVLMGrounderWiringAndLocalAuth(t *testing.T) {
	// 1. Disabled or ax_only MUST return nil VLMResolver (zero image uploads).
	if got := buildRuntimeVLMGrounder(config.GroundingConfig{Enabled: false, Mode: config.GroundingModeVLMOnly}, config.NewMemorySecretStore()); got != nil {
		t.Fatalf("disabled grounding must return nil resolver")
	}
	if got := buildRuntimeVLMGrounder(config.GroundingConfig{Enabled: true, Mode: config.GroundingModeAXOnly}, config.NewMemorySecretStore()); got != nil {
		t.Fatalf("ax_only grounding must return nil resolver")
	}

	// 2. Enabled grounding wires SecretKeyGroundingAPIKey (and managed local token override on matching loopback port).
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": `{"found":true,"x":500,"y":500,"confidence":0.9}`}},
			},
		})
	}))
	defer srv.Close()

	var jpegBuf bytes.Buffer
	_ = jpeg.Encode(&jpegBuf, image.NewRGBA(image.Rect(0, 0, 1000, 500)), nil)

	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyGroundingAPIKey, []byte("sk-ground-dedicated"))

	res := buildRuntimeVLMGrounder(config.GroundingConfig{
		Enabled: true,
		Mode:    config.GroundingModeAXThenVLM,
		BaseURL: srv.URL + "/v1",
		Model:   "Qwen/Qwen2.5-VL-7B-Instruct",
	}, secrets)
	if res == nil {
		t.Fatal("expected non-nil VLMResolver when grounding is enabled")
	}
	// 2. Enabled grounding on loopback MUST NOT leak cloud SecretKeyGroundingAPIKey (strict loopback isolation),
	// while still succeeding unauthenticated against local servers.
	pt, conf, err := res.Resolve(context.Background(), "Save button", jpegBuf.Bytes())
	if err != nil || pt.X != 500 || pt.Y != 250 || conf != 0.9 || gotAuth != "" {
		t.Fatalf("unexpected loopback grounding resolve (cloud key must NOT be sent to loopback): pt=%+v conf=%.2f auth=%q err=%v", pt, conf, gotAuth, err)
	}

	// 3. When a managed local token file matches the loopback port, it takes precedence over stale keys.
	parts := strings.Split(srv.Listener.Addr().String(), ":")
	port, _ := strconv.Atoi(parts[len(parts)-1])
	tokPath := filepath.Join(t.TempDir(), "runtime.token")
	if err := config.WriteManagedLocalTokenFile(tokPath, port, "dive-local-ephemeral-999"); err != nil {
		t.Fatalf("WriteManagedLocalTokenFile: %v", err)
	}
	t.Setenv(config.LocalLLMTokenFileEnv, tokPath)
	pt, _, err = res.Resolve(context.Background(), "Save button", jpegBuf.Bytes())
	if err != nil || pt.X != 500 || gotAuth != "Bearer dive-local-ephemeral-999" {
		t.Fatalf("expected managed local token precedence on matching port, auth=%q err=%v", gotAuth, err)
	}

	// 4. Grounding Protocol=openai_responses wires /v1/responses cleanly (Codex A P2-4, Pi A P1-2).
	var respPath string
	respSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		respPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"{\"found\":true,\"x\":250,\"y\":500,\"confidence\":0.91}"}]}]}`))
	}))
	defer respSrv.Close()
	respRes := buildRuntimeVLMGrounderWithLocal(config.GroundingConfig{
		Enabled:  true,
		Mode:     config.GroundingModeVLMOnly,
		Protocol: config.CustomProtocolOpenAIResponses,
		BaseURL:  respSrv.URL + "/v1",
		Model:    "gpt-6.2-sol",
	}, config.LocalLLMConfig{}, config.NewMemorySecretStore())
	if respRes == nil {
		t.Fatal("expected non-nil VLMResolver for openai_responses protocol")
	}
	pt2, _, err := respRes.Resolve(context.Background(), "Cancel", jpegBuf.Bytes())
	if err != nil || respPath != "/v1/responses" || pt2.X != 250 || pt2.Y != 250 {
		t.Fatalf("openai_responses grounding resolve: path=%q pt=%+v err=%v", respPath, pt2, err)
	}
}

func TestV053PlannerSendImageOriginBinding(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Planner.Enabled = true
	cfg.Planner.BaseURL = "http://127.0.0.1:11434/v1"
	cfg.Planner.SendImage = true

	if !shouldSendPlannerImages(cfg, resolvedClassicPlanner{Source: "config.planner", Endpoint: "http://127.0.0.1:11434/v1/chat/completions"}, "vlm_only") {
		t.Fatal("expected SendImage=true for persisted config.planner")
	}
	if shouldSendPlannerImages(cfg, resolvedClassicPlanner{Source: "config.planner", Endpoint: "http://127.0.0.1:11434/v1/chat/completions"}, string(config.GroundingModeAXOnly)) {
		t.Fatal("ax_only mode must ALWAYS disable planner screenshot uploads")
	}
	if shouldSendPlannerImages(cfg, resolvedClassicPlanner{Source: "cli", Endpoint: "https://other.example.com/v1/chat/completions"}, "vlm_only") {
		t.Fatal("CLI override to different host MUST NOT inherit persisted Planner.SendImage=true")
	}
	if !shouldSendPlannerImages(cfg, resolvedClassicPlanner{Source: "cli", Endpoint: "http://127.0.0.1:11434/v1/responses"}, "vlm_only") {
		t.Fatal("same-origin CLI override should preserve explicit Planner.SendImage=true")
	}
}

func TestAllowLANPlaintextHTTPPropagationAcrossRuntimeAndCore(t *testing.T) {
	const lanBase = "http://192.168.1.50:11434/v1"
	const lanChat = lanBase + "/chat/completions"
	const lanResp = lanBase + "/responses"
	const lanMsgs = lanBase + "/messages"

	// 1. decision.ValidateDecisionEndpointWithPolicy & engines
	if _, err := decision.ValidateDecisionEndpointWithPolicy(lanBase, false); err == nil {
		t.Fatal("expected LAN HTTP rejected when allowLAN=false")
	}
	if got, err := decision.ValidateDecisionEndpointWithPolicy(lanBase, true); err != nil || got != lanBase {
		t.Fatalf("expected LAN HTTP accepted when allowLAN=true, got=%q err=%v", got, err)
	}
	if _, err := decision.NewStructuredDecisionEngine(decision.StructuredDecisionOptions{
		Endpoint: lanChat,
		Secret:   decision.StaticSecret([]byte("sk-lan")),
	}); err == nil {
		t.Fatal("StructuredDecisionEngine must reject LAN HTTP when AllowLANPlaintextHTTP=false")
	}
	if _, err := decision.NewStructuredDecisionEngine(decision.StructuredDecisionOptions{
		Endpoint:              lanChat,
		AllowLANPlaintextHTTP: true,
		Secret:                decision.StaticSecret([]byte("sk-lan")),
	}); err != nil {
		t.Fatalf("StructuredDecisionEngine must allow LAN HTTP when AllowLANPlaintextHTTP=true: %v", err)
	}
	if _, err := decision.NewOpenAIDecisionEngine(decision.OpenAIDecisionOptions{
		Name:    "openai_decisions",
		BaseURL: lanBase,
		Model:   "gpt-6-luna",
	}); err == nil {
		t.Fatal("OpenAIDecisionEngine must reject LAN HTTP when AllowLANPlaintextHTTP=false")
	}
	if _, err := decision.NewOpenAIDecisionEngine(decision.OpenAIDecisionOptions{
		Name:                  "openai_decisions",
		BaseURL:               lanBase,
		AllowLANPlaintextHTTP: true,
		Model:                 "gpt-6-luna",
	}); err != nil {
		t.Fatalf("OpenAIDecisionEngine must allow LAN HTTP when AllowLANPlaintextHTTP=true: %v", err)
	}

	// 2. classic planners (OpenAI-compat, Responses, Anthropic-compat)
	if _, err := classic.NewOpenAICompatPlanner(classic.OpenAICompatConfig{Endpoint: lanChat, Model: "m"}); err == nil {
		t.Fatal("NewOpenAICompatPlanner must reject LAN HTTP by default")
	}
	if p, err := classic.NewOpenAICompatPlanner(classic.OpenAICompatConfig{Endpoint: lanChat, AllowLANPlaintextHTTP: true, Model: "m"}); err != nil {
		t.Fatalf("NewOpenAICompatPlanner with AllowLANPlaintextHTTP=true failed: %v", err)
	} else {
		p.Close()
	}
	if _, err := classic.NewOpenAIResponsesPlanner(classic.OpenAICompatConfig{Endpoint: lanResp, Model: "m"}); err == nil {
		t.Fatal("NewOpenAIResponsesPlanner must reject LAN HTTP by default")
	}
	if p, err := classic.NewOpenAIResponsesPlanner(classic.OpenAICompatConfig{Endpoint: lanResp, AllowLANPlaintextHTTP: true, Model: "m"}); err != nil {
		t.Fatalf("NewOpenAIResponsesPlanner with AllowLANPlaintextHTTP=true failed: %v", err)
	} else {
		p.Close()
	}
	if _, err := classic.NewAnthropicCompatPlanner(classic.AnthropicCompatConfig{Endpoint: lanMsgs, Model: "m", APIKey: "sk-lan"}); err == nil {
		t.Fatal("NewAnthropicCompatPlanner must reject LAN HTTP by default")
	}
	if p, err := classic.NewAnthropicCompatPlanner(classic.AnthropicCompatConfig{Endpoint: lanMsgs, AllowLANPlaintextHTTP: true, Model: "m", APIKey: "sk-lan"}); err != nil {
		t.Fatalf("NewAnthropicCompatPlanner with AllowLANPlaintextHTTP=true failed: %v", err)
	} else {
		p.Close()
	}

	// 3. buildRuntimeDecisionRouterWithPolicy propagates allowLAN & logs init error when disallowed.
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))
	decCfg := config.DecisionConfig{
		Strategy:        config.DecisionStrategyHybrid,
		Backend:         config.DecisionBackendStructured,
		StructuredURL:   lanBase,
		StructuredModel: "local-decider",
	}
	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyDecisionCustomAPIKey, []byte("sk-lan"))
	_ = buildRuntimeDecisionRouterWithPolicy(decCfg, config.LocalLLMConfig{}, secrets, false, logger)
	if !strings.Contains(logBuf.String(), "init failed") {
		t.Fatalf("expected warning log when LAN decision router rejected with allowLAN=false, got: %s", logBuf.String())
	}
	logBuf.Reset()
	_ = buildRuntimeDecisionRouterWithPolicy(decCfg, config.LocalLLMConfig{}, secrets, true, logger)
	if strings.Contains(logBuf.String(), "init failed") {
		t.Fatalf("expected no init error when LAN decision router opted in, got: %s", logBuf.String())
	}

	// 4. buildRuntimeVLMGrounderWithPolicy propagates allowLAN & logs error instead of failing silently.
	gCfg := config.GroundingConfig{
		Enabled: true,
		Mode:    config.GroundingModeVLMOnly,
		BaseURL: lanBase,
		Model:   "qwen3-vl:4b",
	}
	logBuf.Reset()
	if got := buildRuntimeVLMGrounderWithPolicy(gCfg, config.LocalLLMConfig{}, secrets, false, logger); got != nil {
		t.Fatal("expected nil VLMResolver when allowLAN=false on LAN HTTP URL")
	}
	if !strings.Contains(logBuf.String(), "init failed") {
		t.Fatalf("expected warning log when VLM grounder build fails, got: %s", logBuf.String())
	}
	logBuf.Reset()
	if got := buildRuntimeVLMGrounderWithPolicy(gCfg, config.LocalLLMConfig{}, secrets, true, logger); got == nil {
		t.Fatalf("expected non-nil VLMResolver when allowLAN=true on LAN HTTP URL, log=%s", logBuf.String())
	}
}

func TestResolveClassicPlannerCLIBridgeModel(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	store, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// 1. Empty CLIBridgeModel MUST stay empty so CLI uses its own default,
	//    NEVER inheriting the HTTP cfg.Planner.Model.
	cfg := config.DefaultConfig()
	cfg.Planner.Enabled = true
	cfg.Planner.BaseURL = "https://api.deepseek.com/v1"
	cfg.Planner.Model = "deepseek-v4-pro"
	cfg.Planner.CLIBridge = config.CLIBridgeCodex
	cfg.Planner.CLIBridgeModel = ""
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save default cli bridge model: %v", err)
	}
	res, _, err := resolveClassicPlannerSettings(classicPlannerResolveOpts{
		ConfigPath: cfgPath,
		Secrets:    config.NewMemorySecretStore(),
	})
	if err != nil {
		t.Fatalf("resolveClassicPlannerSettings (empty cli_bridge_model): %v", err)
	}
	if res.Source != "cli_bridge" || res.CLIBridge != "codex" || res.Model != "" {
		t.Fatalf("expected cli_bridge codex with empty default model, got source=%q bridge=%q model=%q", res.Source, res.CLIBridge, res.Model)
	}

	// 2. Explicit valid CLIBridgeModel is trimmed and forwarded accurately.
	cfg.Planner.CLIBridgeModel = "  gpt-5-codex  "
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save explicit cli bridge model: %v", err)
	}
	res, _, err = resolveClassicPlannerSettings(classicPlannerResolveOpts{
		ConfigPath: cfgPath,
		Secrets:    config.NewMemorySecretStore(),
	})
	if err != nil {
		t.Fatalf("resolveClassicPlannerSettings (explicit cli_bridge_model): %v", err)
	}
	if res.Source != "cli_bridge" || res.CLIBridge != "codex" || res.Model != "gpt-5-codex" {
		t.Fatalf("expected cli_bridge codex with model gpt-5-codex, got source=%q bridge=%q model=%q", res.Source, res.CLIBridge, res.Model)
	}

	// 3. Invalid leading '-' flag injection in raw config.json MUST fail closed.
	badCfgPath := filepath.Join(dir, "bad_cli_model.json")
	rawJSON := []byte(`{"planner":{"cli_bridge":"codex","cli_bridge_model":"--danger-exec"}}`)
	if err := os.WriteFile(badCfgPath, rawJSON, 0o600); err != nil {
		t.Fatalf("WriteFile bad config: %v", err)
	}
	if _, _, err := resolveClassicPlannerSettings(classicPlannerResolveOpts{
		ConfigPath: badCfgPath,
		Secrets:    config.NewMemorySecretStore(),
	}); err == nil {
		t.Fatal("expected fail-closed error when cli_bridge_model starts with '-'")
	}

	// 4. Non-CLI HTTP planner path remains unchanged (still uses cfg.Planner.Model).
	cfg.Planner.CLIBridge = config.CLIBridgeNone
	cfg.Planner.CLIBridgeModel = "gpt-5-codex"
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save non-cli planner: %v", err)
	}
	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyPlannerAPIKey, []byte("sk-deepseek-key"))
	res, _, err = resolveClassicPlannerSettings(classicPlannerResolveOpts{
		ConfigPath: cfgPath,
		Secrets:    secrets,
	})
	if err != nil {
		t.Fatalf("resolveClassicPlannerSettings (non-cli): %v", err)
	}
	defer config.ZeroBytes(res.APIKey)
	if res.Source != "config.planner" || res.Model != "deepseek-v4-pro" {
		t.Fatalf("non-cli path should preserve Planner.Model, got source=%q model=%q", res.Source, res.Model)
	}

	// 5. Switching from CLI bridge back to a cloud platform via BuildPlatformConfigPatch MUST clear
	// stale CLIBridge/CLIBridgeModel so resolveClassicPlannerSettings routes to the new cloud platform.
	cliCfg := config.DefaultConfig()
	cliCfg.Planner.CLIBridge = config.CLIBridgeClaude
	cliCfg.Planner.CLIBridgeModel = "claude-sonnet-4-5"
	cloudCfg, _, pErr := config.BuildPlatformConfigPatch(cliCfg, config.PlatformDeepSeek, "", "", "")
	if pErr != nil {
		t.Fatalf("BuildPlatformConfigPatch(DeepSeek): %v", pErr)
	}
	if err := store.Save(cloudCfg); err != nil {
		t.Fatalf("Save patched cloud config: %v", err)
	}
	cloudSecrets := config.NewMemorySecretStore()
	_ = cloudSecrets.Set(config.SecretKeyDeepSeekAPIKey, []byte("sk-deepseek-switched"))
	res, _, err = resolveClassicPlannerSettings(classicPlannerResolveOpts{
		ConfigPath: cfgPath,
		Secrets:    cloudSecrets,
	})
	if err != nil {
		t.Fatalf("resolveClassicPlannerSettings after CLI->cloud switch: %v", err)
	}
	defer config.ZeroBytes(res.APIKey)
	if res.Source != "config.planner" || res.CLIBridge != "" || res.Model != "deepseek-v4-pro" {
		t.Fatalf("CLI->cloud switch should route to cloud planner, got %+v", res)
	}
}
