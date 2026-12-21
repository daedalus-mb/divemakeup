package main

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/decision"
	"github.com/web-casa/divemakeup/internal/decision/grounding"
)

type classicPlannerResolveOpts struct {
	ConfigPath   string
	FlagProvider string
	FlagEndpoint string
	FlagModel    string
	FlagKeyEnv   string
	Secrets      config.SecretReader
}

type resolvedClassicPlanner struct {
	Protocol            config.CustomProtocol
	Endpoint            string
	Model               string
	APIKey              []byte // Caller MUST call config.ZeroBytes(APIKey) once consumed.
	Source              string
	CLIBridge           string
	CLIBridgeTier2OptIn bool
	ServiceTier         string
}

func openAIServiceTierForEndpoint(cfg config.Config, endpoint string, proto config.CustomProtocol) string {
	if proto == config.CustomProtocolAnthropic {
		return ""
	}
	tier := cfg.Provider.EffectiveOpenAIServiceTier()
	switch tier {
	case "priority", "flex", "auto":
	default:
		return ""
	}
	if config.IsOfficialOpenAIEndpoint(endpoint) {
		return tier
	}
	return ""
}

// normalizeClassicEndpoint maps a base URL (e.g. https://api.deepseek.com/v1) to its exact
// chat-completions or Anthropic messages endpoint while preserving full explicit URLs.
func normalizeClassicEndpoint(rawURL string, protocol config.CustomProtocol) string {
	trimmed := strings.TrimRight(strings.TrimSpace(rawURL), "/")
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if protocol == config.CustomProtocolAnthropic {
		if strings.HasSuffix(lower, "/messages") {
			return trimmed
		}
		return trimmed + "/messages"
	}
	if protocol == config.CustomProtocolOpenAIResponses {
		if strings.HasSuffix(lower, "/responses") {
			return trimmed
		}
		return trimmed + "/responses"
	}
	if strings.HasSuffix(lower, "/chat/completions") {
		return trimmed
	}
	return trimmed + "/chat/completions"
}

// resolveClassicPlannerSettings wires persisted config.json (L3 Planner or Custom primary fallback)
// and OS Keychain credentials into cmd/dive-runtime while preserving explicit CLI overrides (Astra R05).
func resolveClassicPlannerSettings(opts classicPlannerResolveOpts) (resolvedClassicPlanner, config.Config, error) {
	cfg := config.DefaultConfig()
	explicitCfgPath := strings.TrimSpace(opts.ConfigPath) != ""
	store, sErr := config.NewStore(opts.ConfigPath)
	if sErr != nil {
		if explicitCfgPath {
			return resolvedClassicPlanner{}, cfg, fmt.Errorf("classic planner: open explicit config %q: %w", opts.ConfigPath, sErr)
		}
		return resolvedClassicPlanner{}, cfg, fmt.Errorf("classic planner: resolve default config store: %w", sErr)
	}
	loaded, lErr := store.Load()
	if lErr != nil {
		return resolvedClassicPlanner{}, cfg, fmt.Errorf("classic planner: load config %q: %w", store.Path(), lErr)
	}
	if explicitCfgPath && loaded.CreatedDefault {
		return resolvedClassicPlanner{}, cfg, fmt.Errorf("classic planner: explicit config file %q does not exist", store.Path())
	}
	if loaded.RecoveredFromCorrupt {
		return resolvedClassicPlanner{}, cfg, fmt.Errorf("classic planner: config file %q is corrupt or invalid (refusing silent fallback)", store.Path())
	}
	cfg = loaded.Config

	envKey := func() []byte {
		if name := strings.TrimSpace(opts.FlagKeyEnv); name != "" {
			return bytes.TrimSpace([]byte(os.Getenv(name)))
		}
		return nil
	}

	secretGetFn := func(k config.SecretKey) ([]byte, error) {
		if opts.Secrets == nil {
			return nil, config.ErrSecretNotFound
		}
		return opts.Secrets.Get(k)
	}

	readKeyWithFallback := func(slot config.SecretKey, endpoint string) ([]byte, error) {
		if k := envKey(); len(k) > 0 {
			return k, nil
		}
		// Strict loopback isolation (v0.5.3): loopback targets may ONLY use the port-bound
		// managed llama-server token or an explicitly matched isolated local token slot (Lemonade/oMLX).
		// NEVER fall through to saved cloud Keychain slots for any loopback endpoint.
		if config.IsLoopbackEndpoint(endpoint) {
			return config.ResolveLocalTokenForURL(cfg.LocalLLM, "", endpoint, secretGetFn)
		}
		if opts.Secrets != nil {
			k, _, err := config.ResolveSecretWithFallback(
				opts.Secrets,
				slot,
				config.VendorFallbackSecretKeyForURL(endpoint),
			)
			if err == nil && len(k) > 0 {
				return k, nil
			}
			if err != nil && !config.IsSecretMissing(err) && !errors.Is(err, config.ErrSecretStoreUnsupported) {
				return nil, err
			}
		}
		return nil, fmt.Errorf("classic planner: API key missing for remote endpoint (set %s in Keychain or pass -classic-api-key-env)", slot)
	}

	// 1. Explicit CLI endpoint/model override (for scripting, CI, and headless automation).
	if strings.TrimSpace(opts.FlagEndpoint) != "" || strings.TrimSpace(opts.FlagModel) != "" {
		proto := config.CustomProtocolOpenAI
		switch strings.ToLower(strings.TrimSpace(opts.FlagProvider)) {
		case string(config.CustomProtocolAnthropic):
			proto = config.CustomProtocolAnthropic
		case string(config.CustomProtocolOpenAIResponses):
			proto = config.CustomProtocolOpenAIResponses
		}
		ep := normalizeClassicEndpoint(opts.FlagEndpoint, proto)
		model := strings.TrimSpace(opts.FlagModel)
		if ep == "" || model == "" {
			return resolvedClassicPlanner{}, cfg, errors.New("classic planner: both -classic-endpoint and -classic-model are required when overriding via CLI")
		}
		// Codex P1-3: Only reuse persisted SecretKeyPlannerAPIKey when CLI override matches the persisted
		// Planner origin; a different host requires -classic-api-key-env or an exact official vendor fallback.
		dedicatedSlot := config.SecretKey("")
		if sameOriginHost(ep, normalizeClassicEndpoint(cfg.Planner.BaseURL, cfg.Planner.EffectiveProtocol())) {
			dedicatedSlot = config.SecretKeyPlannerAPIKey
		}
		key, err := readKeyWithFallback(dedicatedSlot, ep)
		if err != nil {
			return resolvedClassicPlanner{}, cfg, err
		}
		return resolvedClassicPlanner{
			Protocol:    proto,
			Endpoint:    ep,
			Model:       model,
			APIKey:      key,
			Source:      "cli",
			ServiceTier: openAIServiceTierForEndpoint(cfg, ep, proto),
		}, cfg, nil
	}

	// 2. Persisted official CLI subscription bridge (v0.7.0 / ADR-0006):
	// Return IMMEDIATELY with ZERO HTTP endpoint and ZERO API key lookup (fail-closed: never fall back to HTTPS).
	// Forward ONLY Planner.CLIBridgeModel (validated, leaving empty so the CLI keeps its own default model);
	// NEVER copy the HTTP Planner.Model into the CLI --model override.
	if bridgeID := strings.ToLower(strings.TrimSpace(string(cfg.Planner.CLIBridge))); bridgeID != "" && bridgeID != "none" {
		cliModel := strings.TrimSpace(cfg.Planner.CLIBridgeModel)
		if err := config.ValidateCLIBridgeModelID(cliModel); err != nil {
			return resolvedClassicPlanner{}, cfg, fmt.Errorf("classic planner: invalid cli_bridge_model: %w", err)
		}
		return resolvedClassicPlanner{
			Model:               cliModel,
			Source:              "cli_bridge",
			CLIBridge:           bridgeID,
			CLIBridgeTier2OptIn: cfg.Planner.CLIBridgeTier2OptIn,
		}, cfg, nil
	}

	// 3. Persisted independent L3 General Planner (Control Center -> Models & Keys -> General LLM).
	if cfg.Planner.Enabled {
		proto := cfg.Planner.EffectiveProtocol()
		ep := normalizeClassicEndpoint(cfg.Planner.BaseURL, proto)
		model := strings.TrimSpace(cfg.Planner.Model)
		if ep == "" || model == "" {
			return resolvedClassicPlanner{}, cfg, errors.New("classic planner: persisted Planner config is incomplete (BaseURL and Model required)")
		}
		key, err := readKeyWithFallback(config.SecretKeyPlannerAPIKey, ep)
		if err != nil {
			return resolvedClassicPlanner{}, cfg, err
		}
		return resolvedClassicPlanner{
			Protocol:    proto,
			Endpoint:    ep,
			Model:       model,
			APIKey:      key,
			Source:      "config.planner",
			ServiceTier: openAIServiceTierForEndpoint(cfg, ep, proto),
		}, cfg, nil
	}

	// 3. Planner disabled -> honor UI contract ("reuse primary model when disabled") for Custom HTTP primary.
	if cfg.Provider.Active == config.ProviderCustom {
		proto := cfg.Provider.EffectiveCustomProtocol()
		ep := normalizeClassicEndpoint(cfg.Provider.CustomBaseURL, proto)
		model := strings.TrimSpace(cfg.Provider.CustomModel)
		if ep == "" || model == "" {
			return resolvedClassicPlanner{}, cfg, errors.New("classic planner: primary Custom model configuration is incomplete")
		}
		key, err := readKeyWithFallback(config.SecretKeyCustomAPIKey, ep)
		if err != nil {
			return resolvedClassicPlanner{}, cfg, err
		}
		return resolvedClassicPlanner{
			Protocol:    proto,
			Endpoint:    ep,
			Model:       model,
			APIKey:      key,
			Source:      "config.provider.custom",
			ServiceTier: openAIServiceTierForEndpoint(cfg, ep, proto),
		}, cfg, nil
	}

	// 4. Planner disabled -> auto-resolve official verified vendor Chat/VL fallback (or local loopback).
	// Strictly enforces VendorFallbackSecretKeyForURL / ResolveLocalTokenForURL so SecretKeyPlannerAPIKey
	// is NEVER sent across hosts and Doubao Voice keys are NEVER reused on Volcengine Ark.
	switch cfg.Provider.Active {
	case config.ProviderQwen:
		var baseURL string
		switch cfg.Provider.QwenRegion {
		case "", config.QwenRegionCN:
			baseURL = "https://dashscope.aliyuncs.com/compatible-mode/v1"
		case config.QwenRegionIntl:
			baseURL = "https://dashscope-intl.aliyuncs.com/compatible-mode/v1"
		default:
			return resolvedClassicPlanner{}, cfg, fmt.Errorf(
				"classic planner: no verified DashScope OpenAI-compatible fallback endpoint for qwen region %q; enable L3 General LLM in Settings -> Models & Keys",
				cfg.Provider.QwenRegion,
			)
		}
		ep := normalizeClassicEndpoint(baseURL, config.CustomProtocolOpenAI)
		fbSlot := config.VendorFallbackSecretKeyForURL(ep)
		if fbSlot != config.SecretKeyQwenAPIKey {
			return resolvedClassicPlanner{}, cfg, errors.New("classic planner: qwen vendor fallback endpoint failed origin key check")
		}
		key, err := readKeyWithFallback(fbSlot, ep)
		if err != nil {
			return resolvedClassicPlanner{}, cfg, err
		}
		return resolvedClassicPlanner{
			Protocol: config.CustomProtocolOpenAI,
			Endpoint: ep,
			Model:    "qwen3.5-plus",
			APIKey:   key,
			Source:   "vendor_fallback",
		}, cfg, nil

	case config.ProviderOpenAI:
		ep := normalizeClassicEndpoint("https://api.openai.com/v1", config.CustomProtocolOpenAI)
		fbSlot := config.VendorFallbackSecretKeyForURL(ep)
		if fbSlot != config.SecretKeyOpenAIAPIKey {
			return resolvedClassicPlanner{}, cfg, errors.New("classic planner: openai vendor fallback endpoint failed origin key check")
		}
		key, err := readKeyWithFallback(fbSlot, ep)
		if err != nil {
			return resolvedClassicPlanner{}, cfg, err
		}
		return resolvedClassicPlanner{
			Protocol:    config.CustomProtocolOpenAI,
			Endpoint:    ep,
			Model:       "gpt-4o",
			APIKey:      key,
			Source:      "vendor_fallback",
			ServiceTier: openAIServiceTierForEndpoint(cfg, ep, config.CustomProtocolOpenAI),
		}, cfg, nil

	case config.ProviderGemini:
		ep := normalizeClassicEndpoint("https://generativelanguage.googleapis.com/v1beta/openai", config.CustomProtocolOpenAI)
		fbSlot := config.VendorFallbackSecretKeyForURL(ep)
		if fbSlot != config.SecretKeyGeminiAPIKey {
			return resolvedClassicPlanner{}, cfg, errors.New("classic planner: gemini vendor fallback endpoint failed origin key check")
		}
		key, err := readKeyWithFallback(fbSlot, ep)
		if err != nil {
			return resolvedClassicPlanner{}, cfg, err
		}
		return resolvedClassicPlanner{
			Protocol: config.CustomProtocolOpenAI,
			Endpoint: ep,
			Model:    "gemini-2.5-flash",
			APIKey:   key,
			Source:   "vendor_fallback",
		}, cfg, nil

	case config.ProviderDoubao:
		return resolvedClassicPlanner{}, cfg, errors.New(
			"classic planner: Doubao Voice Realtime (openspeech.bytedance.com) has no default Chat/VL fallback; enable L3 General LLM in Settings -> Models & Keys with your Volcengine Ark endpoint/model and separate Volcengine Ark API key",
		)
	}

	return resolvedClassicPlanner{}, cfg, fmt.Errorf(
		"classic planner: independent L3 Planner is disabled and primary provider %q is a Realtime WebSocket tutor; enable L3 General LLM in Settings -> Models & Keys or pass -classic-endpoint/-classic-model",
		cfg.Provider.Active,
	)
}

// buildRuntimeDecisionRouter builds a live L0/L1 decision.Router from persisted config.Decision and secrets
// for cmd/dive-runtime (Astra R04 & R05). Falls back cleanly to L0 local heuristics if credentials are absent.
func buildRuntimeDecisionRouter(cfg config.DecisionConfig, secrets config.SecretReader) decision.Engine {
	return buildRuntimeDecisionRouterWithLocal(cfg, config.LocalLLMConfig{}, secrets)
}

func buildRuntimeDecisionRouterWithLocal(cfg config.DecisionConfig, localCfg config.LocalLLMConfig, secrets config.SecretReader) decision.Engine {
	return buildRuntimeDecisionRouterWithPolicy(cfg, localCfg, secrets, false, nil)
}

func buildRuntimeDecisionRouterWithPolicy(cfg config.DecisionConfig, localCfg config.LocalLLMConfig, secrets config.SecretReader, allowLAN bool, logger *slog.Logger) decision.Engine {
	if logger == nil {
		logger = slog.Default()
	}
	localFallback := decision.NewRouter(decision.RouterOptions{
		Strategy: decision.StrategyLocalFirst,
		Cache:    decision.NewCache(256, 5*time.Second, nil),
	})
	if cfg.EffectiveStrategy() == config.DecisionStrategyLocalOnly || cfg.EffectiveBackend() == config.DecisionBackendLocal {
		return localFallback
	}
	strat := decision.StrategyLocalFirst
	if cfg.EffectiveStrategy() == config.DecisionStrategyHybrid {
		strat = decision.StrategyHybrid
	}
	opts := decision.RouterOptions{
		Strategy: strat,
		Cache:    decision.NewCache(256, 5*time.Second, nil),
	}
	switch cfg.EffectiveBackend() {
	case config.DecisionBackendGemini:
		if secrets == nil {
			return localFallback
		}
		eng, err := decision.NewGeminiDecisionEngine(decision.GeminiDecisionOptions{
			Model: cfg.ActiveModel(),
			Secret: func() ([]byte, error) {
				k, _, err := config.ResolveSecretWithFallback(
					secrets,
					config.SecretKeyDecisionGeminiAPIKey,
					config.FallbackSecretKeyForDecision(cfg),
				)
				return k, err
			},
		})
		if err != nil {
			return localFallback
		}
		opts.L1Dedicated = eng
		return decision.NewRouter(opts)
	case config.DecisionBackendClef:
		if secrets == nil {
			return localFallback
		}
		eng, err := decision.NewClefDecisionEngine(decision.ClefDecisionOptions{
			AccountID: strings.TrimSpace(cfg.ClefAccountID),
			Model:     cfg.ActiveModel(),
			Secret: func() ([]byte, error) {
				return secrets.Get(config.SecretKeyDecisionClefAPIKey)
			},
		})
		if err != nil {
			return localFallback
		}
		opts.L1Dedicated = eng
		return decision.NewRouter(opts)
	case config.DecisionBackendStructured:
		ep := normalizeClassicEndpoint(cfg.StructuredURL, config.CustomProtocolOpenAI)
		fb := config.FallbackSecretKeyForDecision(cfg)
		eng, err := decision.NewStructuredDecisionEngine(decision.StructuredDecisionOptions{
			Endpoint:              ep,
			AllowLANPlaintextHTTP: allowLAN,
			Model:                 cfg.ActiveModel(),
			Secret: func() ([]byte, error) {
				if config.IsLoopbackEndpoint(ep) {
					var getFn func(config.SecretKey) ([]byte, error)
					if secrets != nil {
						getFn = secrets.Get
					}
					return config.ResolveLocalTokenForURL(localCfg, "", ep, getFn)
				}
				if secrets == nil {
					return nil, config.ErrSecretStoreUnsupported
				}
				k, _, err := config.ResolveSecretWithFallback(secrets, config.SecretKeyDecisionCustomAPIKey, fb)
				return k, err
			},
		})
		if err != nil {
			logger.Warn("runtime structured decision engine init failed; falling back to local", "err", err)
			return localFallback
		}
		opts.L2Structured = eng
		return decision.NewRouter(opts)
	case config.DecisionBackendOpenAI:
		ep := strings.TrimSpace(cfg.OpenAIURL)
		if ep == "" {
			ep = config.DefaultDecisionOpenAIURL
		}
		fb := config.FallbackSecretKeyForDecision(cfg)
		eng, err := decision.NewOpenAIDecisionEngine(decision.OpenAIDecisionOptions{
			Name:                  "openai_decisions",
			BaseURL:               ep,
			AllowLANPlaintextHTTP: allowLAN,
			Model:                 cfg.ActiveModel(),
			SupportsImg:           true,
			SecretFunc: func() ([]byte, error) {
				if config.IsLoopbackEndpoint(ep) {
					var getFn func(config.SecretKey) ([]byte, error)
					if secrets != nil {
						getFn = secrets.Get
					}
					return config.ResolveLocalTokenForURL(localCfg, "", ep, getFn)
				}
				if secrets == nil {
					return nil, config.ErrSecretStoreUnsupported
				}
				k, _, err := config.ResolveSecretWithFallback(secrets, config.SecretKeyDecisionOpenAIAPIKey, fb)
				return k, err
			},
		})
		if err != nil {
			logger.Warn("runtime openai decision engine init failed; falling back to local", "err", err)
			return localFallback
		}
		opts.L1Dedicated = eng
		return decision.NewRouter(opts)
	case config.DecisionBackendJev:
		ep := strings.TrimSpace(cfg.JevURL)
		if ep == "" {
			ep = config.DefaultDecisionJevURL
		}
		fb := config.FallbackSecretKeyForDecision(cfg)
		eng, err := decision.NewOpenAIDecisionEngine(decision.OpenAIDecisionOptions{
			Name:                  "jev",
			BaseURL:               ep,
			AllowLANPlaintextHTTP: allowLAN,
			Model:                 cfg.ActiveModel(),
			SupportsImg:           false,
			SecretFunc: func() ([]byte, error) {
				if config.IsLoopbackEndpoint(ep) {
					var getFn func(config.SecretKey) ([]byte, error)
					if secrets != nil {
						getFn = secrets.Get
					}
					return config.ResolveLocalTokenForURL(localCfg, "", ep, getFn)
				}
				if secrets == nil {
					return nil, config.ErrSecretStoreUnsupported
				}
				k, _, err := config.ResolveSecretWithFallback(secrets, config.SecretKeyDecisionJevAPIKey, fb)
				return k, err
			},
		})
		if err != nil {
			logger.Warn("runtime jev decision engine init failed; falling back to local", "err", err)
			return localFallback
		}
		opts.L1Dedicated = eng
		return decision.NewRouter(opts)
	default:
		return localFallback
	}
}

// buildRuntimeVLMGrounder constructs an OpenAI-compatible L2 VLMResolver from persisted
// config.Grounding and OS Keychain credentials (SecretKeyGroundingAPIKey with verified official
// vendor fallback or isolated loopback token). Returns nil when Grounding is disabled or
// explicitly set to ax_only (zero screenshot uploads).
func buildRuntimeVLMGrounder(cfg config.GroundingConfig, secrets config.SecretReader) grounding.VLMResolver {
	return buildRuntimeVLMGrounderWithLocal(cfg, config.LocalLLMConfig{}, secrets)
}

func buildRuntimeVLMGrounderWithLocal(cfg config.GroundingConfig, localCfg config.LocalLLMConfig, secrets config.SecretReader) grounding.VLMResolver {
	return buildRuntimeVLMGrounderWithPolicy(cfg, localCfg, secrets, false, nil)
}

func buildRuntimeVLMGrounderWithPolicy(cfg config.GroundingConfig, localCfg config.LocalLLMConfig, secrets config.SecretReader, allowLAN bool, logger *slog.Logger) grounding.VLMResolver {
	if logger == nil {
		logger = slog.Default()
	}
	if !cfg.Enabled || cfg.EffectiveMode() == config.GroundingModeAXOnly {
		return nil
	}
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		baseURL = config.DefaultGroundingBaseURL
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = config.DefaultGroundingModel
	}
	proto := cfg.Protocol
	if proto == "" {
		proto = config.CustomProtocolOpenAI
	}
	if proto != config.CustomProtocolOpenAI && proto != config.CustomProtocolOpenAIResponses {
		logger.Warn("runtime VLM grounder unsupported protocol; disabling VLM grounding", "protocol", proto)
		return nil
	}
	ep := normalizeClassicEndpoint(baseURL, proto)
	fb := config.FallbackSecretKeyForGrounding(cfg)
	res, err := grounding.NewOpenAICompatVLMResolver(grounding.OpenAICompatVLMOptions{
		Endpoint:              ep,
		AllowLANPlaintextHTTP: allowLAN,
		Protocol:              proto,
		Model:                 model,
		Secret: func() ([]byte, error) {
			if config.IsLoopbackEndpoint(ep) {
				var getFn func(config.SecretKey) ([]byte, error)
				if secrets != nil {
					getFn = secrets.Get
				}
				return config.ResolveLocalTokenForURL(localCfg, "", ep, getFn)
			}
			if secrets == nil {
				return nil, config.ErrSecretStoreUnsupported
			}
			k, _, err := config.ResolveSecretWithFallback(secrets, config.SecretKeyGroundingAPIKey, fb)
			return k, err
		},
	})
	if err != nil {
		logger.Warn("runtime VLM grounder init failed; disabling VLM grounding", "err", err)
		return nil
	}
	return res
}

// shouldSendPlannerImages enforces strict origin binding and capability-scoped consent for
// Classic Planner screenshot uploads (v0.7.8):
//   - Never upload in ax_only mode.
//   - Loopback endpoints always allow screenshots (when groundingMode != "ax_only").
//   - Remote vendor_fallback, config.provider.custom, config.planner, and same-origin CLI overrides
//     require explicit capability-scoped "<provider>:screen" consent (and for OpenRouter models
//     with a recognized upstream vendor slug, "<upstream>:screen" consent as well).
//   - Explicit L3 config.planner or CLI overrides additionally require Planner.SendImage=true and
//     same-origin host matching for CLI overrides.
func shouldSendPlannerImages(persistedCfg config.Config, resolved resolvedClassicPlanner, groundingMode string) bool {
	if groundingMode == string(config.GroundingModeAXOnly) {
		return false
	}
	if resolved.Source == "vendor_fallback_secondary" {
		if config.IsLoopbackEndpoint(resolved.Endpoint) {
			return true
		}
		return hasPlannerScreenConsent(persistedCfg, resolved)
	}
	if resolved.Source == "vendor_fallback" {
		if config.IsLoopbackEndpoint(resolved.Endpoint) {
			return true
		}
		base := config.NormalizeAIProviderConsentID(string(persistedCfg.Provider.Active))
		if base == "" {
			return false
		}
		return persistedCfg.Privacy.HasConsentedAIProvider(base + ":screen")
	}
	if resolved.Source == "config.provider.custom" {
		return hasPlannerScreenConsent(persistedCfg, resolved)
	}
	if !persistedCfg.Planner.SendImage {
		return false
	}
	if resolved.Source == "config.planner" {
		return hasPlannerScreenConsent(persistedCfg, resolved)
	}
	return persistedCfg.Planner.Enabled &&
		sameOriginHost(resolved.Endpoint, persistedCfg.Planner.BaseURL) &&
		hasPlannerScreenConsent(persistedCfg, resolved)
}

func hasPlannerScreenConsent(persistedCfg config.Config, resolved resolvedClassicPlanner) bool {
	if config.IsLoopbackEndpoint(resolved.Endpoint) {
		return true
	}
	base := config.NormalizeAIProviderConsentID(config.ClassifyRemoteAIProviderID(resolved.Endpoint))
	if base == "" {
		return false
	}
	if !persistedCfg.Privacy.HasConsentedAIProvider(base + ":screen") {
		return false
	}
	if base == "openrouter" {
		upstream := config.OpenRouterUpstreamProviderID(resolved.Model)
		if upstream == "" || !persistedCfg.Privacy.HasConsentedAIProvider(upstream+":screen") {
			return false
		}
	}
	return true
}

func sameOriginHost(a, b string) bool {
	ua, errA := url.Parse(strings.TrimSpace(a))
	ub, errB := url.Parse(strings.TrimSpace(b))
	if errA != nil || errB != nil || ua.Host == "" || ub.Host == "" {
		return false
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host)
}

// resolveClassicFallbackPlanner builds an optional secondary planner strictly respecting
// origin-bound Keychain slots and local token isolation when cfg.Fallback.Enabled is true.
// Returns (zero, false) if fallback is disabled, identical to primary, or lacks valid credentials.
func resolveClassicFallbackPlanner(cfg config.Config, primary resolvedClassicPlanner, secrets config.SecretReader) (resolvedClassicPlanner, bool) {
	if !cfg.Fallback.Enabled {
		return resolvedClassicPlanner{}, false
	}
	fbProvider := cfg.Fallback.FallbackProvider
	fbModel := strings.TrimSpace(cfg.Fallback.FallbackModel)
	if (fbProvider == "" || fbProvider == config.ProviderMock) && fbModel == "" {
		return resolvedClassicPlanner{}, false
	}

	readKey := func(slot config.SecretKey, ep string) ([]byte, error) {
		if config.IsLoopbackEndpoint(ep) {
			var getFn func(config.SecretKey) ([]byte, error)
			if secrets != nil {
				getFn = secrets.Get
			}
			return config.ResolveLocalTokenForURL(cfg.LocalLLM, "", ep, getFn)
		}
		if secrets == nil {
			return nil, config.ErrSecretNotFound
		}
		k, _, err := config.ResolveSecretWithFallback(secrets, slot, config.VendorFallbackSecretKeyForURL(ep))
		if err != nil || len(k) == 0 {
			return nil, config.ErrSecretNotFound
		}
		return k, nil
	}

	var proto config.CustomProtocol
	var ep string
	var model string
	var slot config.SecretKey
	var source string

	switch fbProvider {
	case "", config.ProviderMock:
		// Same-endpoint secondary model fallback when only FallbackModel is configured
		// (Dive Makeup defaults FallbackProvider to ProviderMock).
		proto = primary.Protocol
		ep = primary.Endpoint
		model = fbModel
		if ep == "" || model == "" {
			return resolvedClassicPlanner{}, false
		}
		switch primary.Source {
		case "config.planner":
			slot = config.SecretKeyPlannerAPIKey
		case "config.provider.custom":
			slot = config.SecretKeyCustomAPIKey
		default:
			slot = config.VendorFallbackSecretKeyForURL(ep)
		}
		source = primary.Source
	case config.ProviderOpenAI:
		proto = config.CustomProtocolOpenAI
		ep = normalizeClassicEndpoint("https://api.openai.com/v1", proto)
		model = fbModel
		if model == "" {
			model = "gpt-4o-mini"
		}
		slot = config.SecretKeyOpenAIAPIKey
		source = "vendor_fallback_secondary"
	case config.ProviderGemini:
		proto = config.CustomProtocolOpenAI
		ep = normalizeClassicEndpoint("https://generativelanguage.googleapis.com/v1beta/openai", proto)
		model = fbModel
		if model == "" {
			model = "gemini-2.5-flash"
		}
		slot = config.SecretKeyGeminiAPIKey
		source = "vendor_fallback_secondary"
	case config.ProviderQwen:
		var baseURL string
		switch cfg.Provider.QwenRegion {
		case "", config.QwenRegionCN:
			baseURL = "https://dashscope.aliyuncs.com/compatible-mode/v1"
		case config.QwenRegionIntl:
			baseURL = "https://dashscope-intl.aliyuncs.com/compatible-mode/v1"
		default:
			return resolvedClassicPlanner{}, false
		}
		proto = config.CustomProtocolOpenAI
		ep = normalizeClassicEndpoint(baseURL, proto)
		model = fbModel
		if model == "" {
			model = "qwen3.5-plus"
		}
		slot = config.SecretKeyQwenAPIKey
		source = "vendor_fallback_secondary"
	case config.ProviderCustom:
		proto = cfg.Provider.EffectiveCustomProtocol()
		ep = normalizeClassicEndpoint(cfg.Provider.CustomBaseURL, proto)
		model = fbModel
		if model == "" {
			model = strings.TrimSpace(cfg.Provider.CustomModel)
		}
		if ep == "" || model == "" {
			return resolvedClassicPlanner{}, false
		}
		slot = config.SecretKeyCustomAPIKey
		source = "config.provider.custom"
	default:
		return resolvedClassicPlanner{}, false
	}

	if strings.EqualFold(ep, primary.Endpoint) && strings.EqualFold(model, primary.Model) {
		return resolvedClassicPlanner{}, false
	}
	key, err := readKey(slot, ep)
	if err != nil {
		sameVendorOrEndpoint := fbProvider == "" || fbProvider == config.ProviderMock || fbProvider == cfg.Provider.Active
		if sameVendorOrEndpoint && sameOriginHost(ep, primary.Endpoint) && len(primary.APIKey) > 0 &&
			(fbProvider == "" || fbProvider == config.ProviderMock || config.VendorFallbackSecretKeyForURL(ep) == "") {
			key = bytes.Clone(primary.APIKey)
		} else {
			return resolvedClassicPlanner{}, false
		}
	}
	return resolvedClassicPlanner{
		Protocol:    proto,
		Endpoint:    ep,
		Model:       model,
		APIKey:      key,
		Source:      source,
		ServiceTier: openAIServiceTierForEndpoint(cfg, ep, proto),
	}, true
}
