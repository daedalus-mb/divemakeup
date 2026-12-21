package config

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// platformBundleTxMu serializes TransactionalApplyPlatformBundle across concurrent callers so
// snapshot -> mutate -> save -> rollback cannot interleave and clobber newly committed credentials.
var platformBundleTxMu sync.Mutex

// PlatformID identifies one of Dive Makeup's 11 canonical BYOK API Key platforms.
type PlatformID string

const (
	PlatformBailian       PlatformID = "bailian"
	PlatformGemini        PlatformID = "gemini"
	PlatformOpenAI        PlatformID = "openai"
	PlatformDoubao        PlatformID = "doubao"
	PlatformSiliconFlow   PlatformID = "siliconflow"
	PlatformDeepSeek      PlatformID = "deepseek"
	PlatformOpenRouter    PlatformID = "openrouter"
	PlatformOpenCodeGo    PlatformID = "opencode_go"
	PlatformBigModel      PlatformID = "bigmodel"
	PlatformModelScope    PlatformID = "modelscope"
	PlatformCustomGateway PlatformID = "custom_gateway"
)

// PlatformModelRole classifies a platform's primary model selector by capability contract
// so non-realtime HTTP models are never mixed into Realtime WebSocket configuration fields.
type PlatformModelRole string

const (
	PlatformModelRoleRealtime      PlatformModelRole = "realtime"
	PlatformModelRoleVisionPlanner PlatformModelRole = "vision_planner"
)

// PrefixAdvisoryCode identifies a structured, locale-agnostic advisory for a public API key prefix.
// UI layers render localized guidance from this code without parsing English strings.
type PrefixAdvisoryCode string

const (
	PrefixAdvisoryNone              PrefixAdvisoryCode = ""
	PrefixAdvisoryBailianCodingPlan PrefixAdvisoryCode = "bailian_coding_plan"
	PrefixAdvisoryGemini            PrefixAdvisoryCode = "gemini"
	PrefixAdvisoryOpenRouter        PrefixAdvisoryCode = "openrouter"
	PrefixAdvisoryOpenAIProj        PrefixAdvisoryCode = "openai_proj"
	PrefixAdvisoryAnthropic         PrefixAdvisoryCode = "anthropic"
	PrefixAdvisoryGroq              PrefixAdvisoryCode = "groq"
	PrefixAdvisorySharedSK          PrefixAdvisoryCode = "shared_sk"
)

// ActivatedRoleCode identifies a structured, locale-agnostic role activated by a platform patch.
type ActivatedRoleCode string

const (
	RoleCodeRealtimeVoiceScreen ActivatedRoleCode = "realtime_voice_screen"
	RoleCodePrimaryVision       ActivatedRoleCode = "primary_vision"
	RoleCodeVisionGrounding     ActivatedRoleCode = "vision_grounding"
	RoleCodeDecision            ActivatedRoleCode = "decision"
	RoleCodePlanner             ActivatedRoleCode = "planner"
	RoleCodeSpeechSTTTTS        ActivatedRoleCode = "speech_stt_tts"
	RoleCodeDoubaoVoiceOnly     ActivatedRoleCode = "doubao_voice_only"
	RoleCodeDoubaoArkOptional   ActivatedRoleCode = "doubao_ark_optional"
)

// PlatformSpec is the single-source-of-truth descriptor for an API Key platform,
// its isolated secret slot(s), verified official hosts, supported roles, and honest caveats.
type PlatformSpec struct {
	ID                       PlatformID
	DisplayName              string
	PrimaryKey               SecretKey
	SecondaryKey             SecretKey
	FallbackKey              SecretKey
	RequiresDualKey          bool
	KeyOptional              bool
	OfficialHosts            []string
	SecondaryOfficialHosts   []string
	Regions                  []string
	DefaultBaseURL           string
	DefaultBaseURLIntl       string
	RealtimeModels           []string
	DecisionModel            string
	DecisionBackend          DecisionBackend
	DecisionBaseURL          string
	VisionModel              string
	VisionModels             []string
	PlannerModel             string
	PlannerProtocol          CustomProtocol
	STTModel                 string
	TTSModel                 string
	SupportsRealtimeWS       bool
	SupportsSpeechStandalone bool
	FreeTierAvailable        bool
	DefaultForChinese        bool
	DefaultForGlobal         bool
	KeyPrefixHints           []string
	Caveat                   string
	VideoFCWarning           string
}

var platformRegistry = []PlatformSpec{
	{
		ID:                       PlatformBailian,
		DisplayName:              "Alibaba Cloud Bailian / DashScope",
		PrimaryKey:               SecretKeyQwenAPIKey,
		OfficialHosts:            []string{"dashscope.aliyuncs.com", "dashscope-intl.aliyuncs.com"},
		Regions:                  []string{string(QwenRegionCN), string(QwenRegionIntl)},
		DefaultBaseURL:           "https://dashscope.aliyuncs.com/compatible-mode/v1",
		DefaultBaseURLIntl:       "https://dashscope-intl.aliyuncs.com/compatible-mode/v1",
		RealtimeModels:           []string{"qwen3.8-omni-flash-realtime", "qwen3.5-omni-flash-realtime"},
		DecisionModel:            "qwen3.8-flash",
		DecisionBackend:          DecisionBackendStructured,
		DecisionBaseURL:          "https://dashscope.aliyuncs.com/compatible-mode/v1",
		VisionModel:              "qwen3-vl",
		VisionModels:             []string{"qwen3-vl"},
		PlannerModel:             "qwen3.5-plus",
		PlannerProtocol:          CustomProtocolOpenAI,
		SupportsRealtimeWS:       true,
		SupportsSpeechStandalone: false,
		DefaultForChinese:        true,
		KeyPrefixHints:           []string{"sk-"},
		Caveat:                   "Standard Bailian API key required for Realtime/Omni. Coding Plan keys (sk-sp-) have endpoint and model limitations; however, HTTP 401 can also indicate an invalid key, region mismatch, or missing Workspace ID.",
	},
	{
		ID:                       PlatformGemini,
		DisplayName:              "Google AI Studio (Gemini)",
		PrimaryKey:               SecretKeyGeminiAPIKey,
		OfficialHosts:            []string{"generativelanguage.googleapis.com"},
		DefaultBaseURL:           "https://generativelanguage.googleapis.com/v1beta/openai",
		RealtimeModels:           []string{"gemini-4-live", "gemini-3.8-live"},
		DecisionModel:            "gemini-decision-2",
		DecisionBackend:          DecisionBackendGemini,
		DecisionBaseURL:          "https://generativelanguage.googleapis.com/v1beta/openai",
		VisionModel:              "gemini-3.5-flash-lite",
		VisionModels:             []string{"gemini-3.5-flash-lite"},
		PlannerModel:             "gemini-3.5-flash-lite",
		PlannerProtocol:          CustomProtocolOpenAI,
		SupportsRealtimeWS:       true,
		SupportsSpeechStandalone: false,
		FreeTierAvailable:        true,
		DefaultForGlobal:         true,
		KeyPrefixHints:           []string{"AIza"},
	},
	{
		ID:                       PlatformOpenAI,
		DisplayName:              "OpenAI API",
		PrimaryKey:               SecretKeyOpenAIAPIKey,
		OfficialHosts:            []string{"api.openai.com"},
		DefaultBaseURL:           "https://api.openai.com/v1",
		RealtimeModels:           []string{"gpt-realtime-2.1", "gpt-realtime-2.1-mini"},
		DecisionModel:            "gpt-6-luna",
		DecisionBackend:          DecisionBackendOpenAI,
		DecisionBaseURL:          "https://api.openai.com/v1",
		PlannerModel:             DefaultCustomModel,
		PlannerProtocol:          CustomProtocolOpenAIResponses,
		STTModel:                 "gpt-4o-mini-transcribe",
		TTSModel:                 "gpt-4o-mini-tts",
		SupportsRealtimeWS:       true,
		SupportsSpeechStandalone: true,
		KeyPrefixHints:           []string{"sk-", "sk-proj-"},
	},
	{
		ID:                       PlatformDoubao,
		DisplayName:              "Volcengine Doubao",
		PrimaryKey:               SecretKeyDoubaoAPIKey,
		SecondaryKey:             SecretKeyVolcArkAPIKey,
		RequiresDualKey:          true,
		OfficialHosts:            []string{"openspeech.bytedance.com"},
		SecondaryOfficialHosts:   []string{"ark.cn-beijing.volces.com"},
		DefaultBaseURL:           "https://ark.cn-beijing.volces.com/api/v3",
		RealtimeModels:           []string{"1.3.0.0", "Doubao-Seed-Realtime-1.0"},
		PlannerProtocol:          CustomProtocolOpenAI,
		SupportsRealtimeWS:       true,
		SupportsSpeechStandalone: false,
		Caveat:                   "Honest 2-key split: Doubao Voice Realtime (openspeech.bytedance.com) and optional Volcengine Ark L2/L3 Vision/Planner (ark.cn-beijing.volces.com) require separate, strictly isolated keys.",
	},
	{
		ID:                       PlatformSiliconFlow,
		DisplayName:              "SiliconFlow",
		PrimaryKey:               SecretKeySiliconFlowAPIKey,
		OfficialHosts:            []string{"api.siliconflow.cn"},
		DefaultBaseURL:           "https://api.siliconflow.cn/v1",
		DecisionModel:            "Qwen/Qwen3-VL-8B-Instruct",
		DecisionBackend:          DecisionBackendStructured,
		DecisionBaseURL:          "https://api.siliconflow.cn/v1",
		VisionModel:              "Qwen/Qwen3-VL-8B-Instruct",
		VisionModels:             []string{"Qwen/Qwen3-VL-8B-Instruct", "Qwen/Qwen3-VL-32B-Instruct"},
		PlannerModel:             "Qwen/Qwen3-VL-8B-Instruct",
		PlannerProtocol:          CustomProtocolOpenAI,
		SupportsRealtimeWS:       false,
		SupportsSpeechStandalone: true,
		FreeTierAvailable:        true,
	},
	{
		ID:                       PlatformDeepSeek,
		DisplayName:              "DeepSeek API",
		PrimaryKey:               SecretKeyDeepSeekAPIKey,
		OfficialHosts:            []string{"api.deepseek.com"},
		DefaultBaseURL:           "https://api.deepseek.com/v1",
		DecisionModel:            "deepseek-flash",
		DecisionBackend:          DecisionBackendStructured,
		DecisionBaseURL:          "https://api.deepseek.com/v1",
		VisionModel:              "deepseek-flash",
		VisionModels:             []string{"deepseek-flash"},
		PlannerModel:             "deepseek-v4-pro",
		PlannerProtocol:          CustomProtocolOpenAI,
		SupportsRealtimeWS:       false,
		SupportsSpeechStandalone: false,
	},
	{
		ID:                       PlatformOpenRouter,
		DisplayName:              "OpenRouter",
		PrimaryKey:               SecretKeyOpenRouterAPIKey,
		OfficialHosts:            []string{"openrouter.ai"},
		DefaultBaseURL:           "https://openrouter.ai/api/v1",
		DecisionModel:            "openrouter/free",
		DecisionBackend:          DecisionBackendStructured,
		DecisionBaseURL:          "https://openrouter.ai/api/v1",
		VisionModel:              "openrouter/free",
		VisionModels:             []string{"openrouter/free", "google/gemini-3.5-flash", "anthropic/claude-sonnet-5-5", "openai/gpt-6.2-sol", "google/gemini-2.5-flash", "openai/gpt-4o"},
		PlannerModel:             "openrouter/free",
		PlannerProtocol:          CustomProtocolOpenAI,
		SupportsRealtimeWS:       false,
		SupportsSpeechStandalone: false,
		FreeTierAvailable:        true,
		KeyPrefixHints:           []string{"sk-or-"},
	},
	{
		ID:                       PlatformOpenCodeGo,
		DisplayName:              "OpenCode Go",
		PrimaryKey:               SecretKeyOpenCodeGoAPIKey,
		OfficialHosts:            []string{"opencode.ai", "api.opencode.ai"},
		DefaultBaseURL:           "https://opencode.ai/inference/go/v1",
		DecisionModel:            "deepseek-v4.1-flash",
		DecisionBackend:          DecisionBackendStructured,
		DecisionBaseURL:          "https://opencode.ai/inference/go/v1",
		VisionModel:              "deepseek-v4.1-flash",
		VisionModels:             []string{"deepseek-v4.1-flash", "deepseek-v4.1-flash-fast", "glm-5.4", "kimi-k3.1-pro", "minimax-m4", "qwen3.8-flash", "subq-savant-1.4-free"},
		PlannerModel:             "deepseek-v4.1-flash",
		PlannerProtocol:          CustomProtocolOpenAI,
		SupportsRealtimeWS:       false,
		SupportsSpeechStandalone: false,
		FreeTierAvailable:        false,
		Caveat:                   "OpenCode Go subscription gateway (opencode.ai/inference/go/v1); Dive Makeup automatically attaches anonymous per-session x-opencode-session routing headers and reasoning controls.",
	},
	{
		ID:                       PlatformBigModel,
		DisplayName:              "Zhipu BigModel (GLM)",
		PrimaryKey:               SecretKeyBigModelAPIKey,
		OfficialHosts:            []string{"open.bigmodel.cn"},
		DefaultBaseURL:           "https://open.bigmodel.cn/api/paas/v4",
		DecisionModel:            "GLM-4.6V",
		DecisionBackend:          DecisionBackendStructured,
		DecisionBaseURL:          "https://open.bigmodel.cn/api/paas/v4",
		VisionModel:              "GLM-5V-Turbo",
		VisionModels:             []string{"GLM-5V-Turbo", "GLM-4.6V"},
		PlannerModel:             "GLM-5.4",
		PlannerProtocol:          CustomProtocolOpenAI,
		SupportsRealtimeWS:       false,
		SupportsSpeechStandalone: false,
		VideoFCWarning:           "glm-realtime-flash lacks Function Calling in video mode; use GLM-5V-Turbo / GLM-4.6V for vision and GLM-5.4 for planning, or Qwen3.8-Omni / Gemini 4 Live / OpenAI Realtime for live voice+screen.",
	},
	{
		ID:                       PlatformModelScope,
		DisplayName:              "ModelScope",
		PrimaryKey:               SecretKeyModelScopeAPIKey,
		OfficialHosts:            []string{"api-inference.modelscope.cn"},
		DefaultBaseURL:           "https://api-inference.modelscope.cn/v1",
		DecisionModel:            "Qwen/Qwen3-VL-8B-Instruct",
		DecisionBackend:          DecisionBackendStructured,
		DecisionBaseURL:          "https://api-inference.modelscope.cn/v1",
		VisionModel:              "Qwen/Qwen3-VL-8B-Instruct",
		VisionModels:             []string{"Qwen/Qwen3-VL-8B-Instruct", "Qwen/Qwen3-VL-32B-Instruct"},
		PlannerModel:             "Qwen/Qwen3-VL-8B-Instruct",
		PlannerProtocol:          CustomProtocolOpenAI,
		SupportsRealtimeWS:       false,
		SupportsSpeechStandalone: false,
		FreeTierAvailable:        true,
		Caveat:                   "ModelScope inference requires real-name account verification and enforces daily free-tier quota limits.",
	},
	{
		ID:                       PlatformCustomGateway,
		DisplayName:              "Vercel AI Gateway / Custom Server",
		PrimaryKey:               SecretKeyVercelGatewayAPIKey,
		FallbackKey:              SecretKeyCustomAPIKey,
		KeyOptional:              true,
		OfficialHosts:            []string{"ai-gateway.vercel.sh"},
		DefaultBaseURL:           "https://ai-gateway.vercel.sh/v1",
		VisionModel:              DefaultCustomModel,
		VisionModels:             []string{"gpt-6.2-sol", "claude-sonnet-5-5", "gpt-4o-mini"},
		PlannerModel:             DefaultCustomModel,
		PlannerProtocol:          CustomProtocolOpenAI,
		SupportsRealtimeWS:       false,
		SupportsSpeechStandalone: false,
		Caveat:                   "Uses Vercel AI Gateway key on ai-gateway.vercel.sh, or falls back to the custom API key slot for arbitrary custom HTTPS endpoints (or explicitly opted-in numeric LAN HTTP endpoints).",
	},
}

func clonePlatformSpec(s PlatformSpec) PlatformSpec {
	out := s
	out.OfficialHosts = slices.Clone(s.OfficialHosts)
	out.SecondaryOfficialHosts = slices.Clone(s.SecondaryOfficialHosts)
	out.Regions = slices.Clone(s.Regions)
	out.RealtimeModels = slices.Clone(s.RealtimeModels)
	out.VisionModels = slices.Clone(s.VisionModels)
	out.KeyPrefixHints = slices.Clone(s.KeyPrefixHints)
	return out
}

// PlatformCatalog returns deep clones of all 11 canonical BYOK API Key platforms in display order.
func PlatformCatalog() []PlatformSpec {
	out := make([]PlatformSpec, len(platformRegistry))
	for i, spec := range platformRegistry {
		out[i] = clonePlatformSpec(spec)
	}
	return out
}

// LookupPlatform finds a canonical platform descriptor by PlatformID (case-insensitive, trimmed).
func LookupPlatform(id PlatformID) (PlatformSpec, bool) {
	norm := PlatformID(strings.ToLower(strings.TrimSpace(string(id))))
	for _, spec := range platformRegistry {
		if spec.ID == norm {
			return clonePlatformSpec(spec), true
		}
	}
	return PlatformSpec{}, false
}

// MultiModelPlatformIDs returns the ordered multi-model aggregator/hub platform IDs
// shown on the primary Onboarding multi-platform card.
func MultiModelPlatformIDs() []PlatformID {
	return []PlatformID{
		PlatformBailian,
		PlatformOpenRouter,
		PlatformOpenCodeGo,
		PlatformSiliconFlow,
		PlatformModelScope,
	}
}

// SingleAPIPlatformIDs returns the ordered single-vendor / custom-gateway platform IDs
// shown on the secondary Onboarding API key card.
func SingleAPIPlatformIDs() []PlatformID {
	return []PlatformID{
		PlatformGemini,
		PlatformOpenAI,
		PlatformDoubao,
		PlatformDeepSeek,
		PlatformBigModel,
		PlatformCustomGateway,
	}
}

// PlatformPrimaryModelPresets returns the strict role-typed primary model presets for id.
// Realtime platforms return ONLY realtime WebSocket-compatible models; HTTP platforms return
// ONLY vision/planner-compatible models. Always returns a fresh slice.
func PlatformPrimaryModelPresets(id PlatformID) (PlatformModelRole, []string) {
	norm := PlatformID(strings.ToLower(strings.TrimSpace(string(id))))
	switch norm {
	case PlatformBailian:
		return PlatformModelRoleRealtime, []string{"qwen3.8-omni-flash-realtime", "qwen3.5-omni-flash-realtime"}
	case PlatformGemini:
		return PlatformModelRoleRealtime, []string{"gemini-4-live", "gemini-3.8-live"}
	case PlatformOpenAI:
		return PlatformModelRoleRealtime, []string{"gpt-realtime-2.1", "gpt-realtime-2.1-mini"}
	case PlatformDoubao:
		return PlatformModelRoleRealtime, []string{"1.3.0.0", "Doubao-Seed-Realtime-1.0"}
	case PlatformOpenRouter:
		return PlatformModelRoleVisionPlanner, []string{"openrouter/free", "google/gemini-3.5-flash", "anthropic/claude-sonnet-5-5", "openai/gpt-6.2-sol", "google/gemini-2.5-flash", "openai/gpt-4o"}
	case PlatformOpenCodeGo:
		return PlatformModelRoleVisionPlanner, []string{"deepseek-v4.1-flash", "deepseek-v4.1-flash-fast", "glm-5.4", "kimi-k3.1-pro", "minimax-m4", "qwen3.8-flash", "subq-savant-1.4-free"}
	case PlatformSiliconFlow:
		return PlatformModelRoleVisionPlanner, []string{"Qwen/Qwen3-VL-8B-Instruct", "Qwen/Qwen3-VL-32B-Instruct"}
	case PlatformDeepSeek:
		return PlatformModelRoleVisionPlanner, []string{"deepseek-flash", "deepseek-v4-pro"}
	case PlatformBigModel:
		return PlatformModelRoleVisionPlanner, []string{"GLM-5V-Turbo", "GLM-4.6V", "GLM-5.4"}
	case PlatformModelScope:
		return PlatformModelRoleVisionPlanner, []string{"Qwen/Qwen3-VL-8B-Instruct", "Qwen/Qwen3-VL-32B-Instruct"}
	case PlatformCustomGateway:
		return PlatformModelRoleVisionPlanner, []string{"gpt-6.2-sol", "claude-sonnet-5-5", "gpt-4o-mini"}
	default:
		return "", nil
	}
}

// OpenRouterUpstreamProviderID extracts the normalized upstream provider consent identifier
// from an OpenRouter model slug (e.g. "google/gemini-2.5-flash" -> "google",
// "mistralai/pixtral-large" -> "mistralai", "openrouter/free" -> "openrouter-auto").
// Always returns a non-empty consent ID so OpenRouter screenshot routing fails closed
// unless both OpenRouter and its upstream provider (or meta-router) are consented.
func OpenRouterUpstreamProviderID(model string) string {
	trimmed := strings.TrimSpace(model)
	if trimmed == "" {
		return "openrouter-auto"
	}
	idx := strings.IndexByte(trimmed, '/')
	if idx <= 0 {
		return "openrouter-auto"
	}
	prefix := strings.ToLower(strings.TrimSpace(trimmed[:idx]))
	if prefix == "" || prefix == "openrouter" {
		return "openrouter-auto"
	}
	if norm := NormalizeAIProviderConsentID(prefix); norm != "" {
		return norm
	}
	return "openrouter-auto"
}

// PlatformPlannerModelPresets returns optional L3 Planner/Vision presets compatible with the
// platform's primary credential. Doubao Voice returns nil because Volcengine Ark requires a
// strictly isolated second key. Always returns a fresh slice.
func PlatformPlannerModelPresets(id PlatformID) []string {
	norm := PlatformID(strings.ToLower(strings.TrimSpace(string(id))))
	switch norm {
	case PlatformBailian:
		return []string{"qwen3.5-plus", "qwen3-vl", "qwen3.8-flash"}
	case PlatformGemini:
		return []string{"gemini-3.5-flash-lite", "gemini-3.5-flash"}
	case PlatformOpenAI:
		return []string{"gpt-6.2-sol", "gpt-6-luna"}
	case PlatformDoubao:
		return nil
	default:
		role, presets := PlatformPrimaryModelPresets(norm)
		if role == PlatformModelRoleVisionPlanner {
			return presets
		}
		return nil
	}
}

// HintPlatformForKeyPrefixCode provides a purely advisory, locale-agnostic hint code from a
// public key prefix. It NEVER echoes any portion of rawKey beyond known public prefix tokens.
func HintPlatformForKeyPrefixCode(rawKey string) (PlatformID, PrefixAdvisoryCode) {
	k := strings.TrimSpace(rawKey)
	if k == "" {
		return "", PrefixAdvisoryNone
	}
	switch {
	case strings.HasPrefix(k, "sk-sp-"):
		return PlatformBailian, PrefixAdvisoryBailianCodingPlan
	case strings.HasPrefix(k, "AIza"):
		return PlatformGemini, PrefixAdvisoryGemini
	case strings.HasPrefix(k, "sk-or-"):
		return PlatformOpenRouter, PrefixAdvisoryOpenRouter
	case strings.HasPrefix(k, "sk-proj-"):
		return PlatformOpenAI, PrefixAdvisoryOpenAIProj
	case strings.HasPrefix(k, "sk-ant-"):
		return "", PrefixAdvisoryAnthropic
	case strings.HasPrefix(k, "gsk_"):
		return "", PrefixAdvisoryGroq
	case strings.HasPrefix(k, "sk-"):
		return "", PrefixAdvisorySharedSK
	default:
		return "", PrefixAdvisoryNone
	}
}

// HintPlatformForKeyPrefix provides a purely advisory, non-probing soft hint from a public key
// prefix. It NEVER echoes any portion of rawKey beyond known public prefix tokens.
func HintPlatformForKeyPrefix(rawKey string) (PlatformID, string) {
	pid, code := HintPlatformForKeyPrefixCode(rawKey)
	switch code {
	case PrefixAdvisoryBailianCodingPlan:
		return pid, "Alibaba Cloud Coding Plan key prefix (sk-sp-): note endpoint and model limitations; standard Bailian API keys are required for Realtime/Omni."
	case PrefixAdvisoryGemini:
		return pid, "Google AI Studio (Gemini) API key prefix (AIza)."
	case PrefixAdvisoryOpenRouter:
		return pid, "OpenRouter API key prefix (sk-or-)."
	case PrefixAdvisoryOpenAIProj:
		return pid, "OpenAI project API key prefix (sk-proj-)."
	case PrefixAdvisoryAnthropic:
		return pid, "Anthropic API key prefix (sk-ant-): configure via Planner or Custom Gateway (anthropic_compat)."
	case PrefixAdvisoryGroq:
		return pid, "Groq API key prefix (gsk_): configure via Custom Gateway or standalone Speech STT."
	case PrefixAdvisorySharedSK:
		return pid, "Shared sk- prefix used by multiple providers (OpenAI, Bailian, DeepSeek, etc.); select the target platform explicitly."
	default:
		return "", ""
	}
}

var allTrackedSecretKeys = []SecretKey{
	SecretKeyQwenAPIKey,
	SecretKeyGeminiAPIKey,
	SecretKeyOpenAIAPIKey,
	SecretKeyDoubaoAPIKey,
	SecretKeyVolcArkAPIKey,
	SecretKeySiliconFlowAPIKey,
	SecretKeyDeepSeekAPIKey,
	SecretKeyAnthropicAPIKey,
	SecretKeyOpenRouterAPIKey,
	SecretKeyOpenCodeGoAPIKey,
	SecretKeyGroqAPIKey,
	SecretKeyBigModelAPIKey,
	SecretKeyModelScopeAPIKey,
	SecretKeyVercelGatewayAPIKey,
	SecretKeyCustomAPIKey,
	SecretKeyDecisionGeminiAPIKey,
	SecretKeyDecisionClefAPIKey,
	SecretKeyDecisionCustomAPIKey,
	SecretKeyDecisionOpenAIAPIKey,
	SecretKeyDecisionJevAPIKey,
	SecretKeyGroundingAPIKey,
	SecretKeySTTAPIKey,
	SecretKeyTTSAPIKey,
	SecretKeyPlannerAPIKey,
	SecretKeyLocalLemonadeAPIKey,
	SecretKeyLocalOMLXAPIKey,
}

var hostBoundSecretSlots = []SecretKey{
	SecretKeyQwenAPIKey,
	SecretKeyGeminiAPIKey,
	SecretKeyOpenAIAPIKey,
	SecretKeyDoubaoAPIKey,
	SecretKeyVolcArkAPIKey,
	SecretKeySiliconFlowAPIKey,
	SecretKeyDeepSeekAPIKey,
	SecretKeyAnthropicAPIKey,
	SecretKeyOpenRouterAPIKey,
	SecretKeyOpenCodeGoAPIKey,
	SecretKeyGroqAPIKey,
	SecretKeyBigModelAPIKey,
	SecretKeyModelScopeAPIKey,
	SecretKeyVercelGatewayAPIKey,
	SecretKeyLocalLemonadeAPIKey,
	SecretKeyLocalOMLXAPIKey,
}

// AllTrackedSecretKeys returns a deterministic ordered copy of all valid API key credential slots
// (excluding transient session resume handles like SecretKeyGeminiResumeHandle).
func AllTrackedSecretKeys() []SecretKey {
	return slices.Clone(allTrackedSecretKeys)
}

// HostBoundSecretSlots returns a deterministic ordered copy of credential slots strictly bound
// to specific official vendor hosts or isolated local loopback runtimes.
func HostBoundSecretSlots() []SecretKey {
	return slices.Clone(hostBoundSecretSlots)
}

// TargetVendorLabelForSecretKey returns a human-readable vendor/slot label for UI display and
// diagnostics, never containing secret values. Returns "" for unrecognized keys.
func TargetVendorLabelForSecretKey(k SecretKey) string {
	switch k {
	case SecretKeyQwenAPIKey:
		return "Alibaba Cloud Bailian / DashScope"
	case SecretKeyGeminiAPIKey:
		return "Google AI Studio (Gemini)"
	case SecretKeyOpenAIAPIKey:
		return "OpenAI"
	case SecretKeyDoubaoAPIKey:
		return "Volcengine Doubao Voice"
	case SecretKeyVolcArkAPIKey:
		return "Volcengine Ark"
	case SecretKeySiliconFlowAPIKey:
		return "SiliconFlow"
	case SecretKeyDeepSeekAPIKey:
		return "DeepSeek"
	case SecretKeyAnthropicAPIKey:
		return "Anthropic"
	case SecretKeyOpenRouterAPIKey:
		return "OpenRouter"
	case SecretKeyOpenCodeGoAPIKey:
		return "OpenCode Go"
	case SecretKeyGroqAPIKey:
		return "Groq"
	case SecretKeyBigModelAPIKey:
		return "Zhipu BigModel (GLM)"
	case SecretKeyModelScopeAPIKey:
		return "ModelScope"
	case SecretKeyVercelGatewayAPIKey:
		return "Vercel AI Gateway"
	case SecretKeyCustomAPIKey:
		return "Custom Endpoint"
	case SecretKeyDecisionGeminiAPIKey:
		return "Gemini Decision"
	case SecretKeyDecisionClefAPIKey:
		return "Cloudflare Clef"
	case SecretKeyDecisionCustomAPIKey:
		return "Custom Decision"
	case SecretKeyDecisionOpenAIAPIKey:
		return "OpenAI Decisions"
	case SecretKeyDecisionJevAPIKey:
		return "OpenRouter Jev"
	case SecretKeyGroundingAPIKey:
		return "L2 Grounding"
	case SecretKeySTTAPIKey:
		return "Speech STT"
	case SecretKeyTTSAPIKey:
		return "Speech TTS"
	case SecretKeyPlannerAPIKey:
		return "L3 Planner"
	case SecretKeyLocalLemonadeAPIKey:
		return "Local Lemonade"
	case SecretKeyLocalOMLXAPIKey:
		return "Local oMLX"
	case SecretKeyGeminiResumeHandle:
		return "Gemini Session Resume"
	default:
		return ""
	}
}

// CheckAPIKeyPrefixAdvisory returns a non-blocking soft hint for Onboarding/QuickSettings UI
// when key exhibits a notable public vendor prefix (e.g. Bailian Coding Plan sk-sp- or a
// mismatching vendor prefix). Never echoes any secret material beyond known public prefixes.
func CheckAPIKeyPrefixAdvisory(slot SecretKey, key []byte) string {
	trimmed := bytes.TrimSpace(key)
	if len(trimmed) == 0 {
		return ""
	}
	if slot == SecretKeyQwenAPIKey && bytes.HasPrefix(trimmed, []byte("sk-sp-")) {
		return "Notice: sk-sp- looks like an Alibaba Cloud Coding Plan key, which has endpoint/model restrictions for Realtime/Omni. Note that HTTP 401 may also be caused by an invalid key, region mismatch, or missing Workspace ID."
	}

	var checkVendor string
	switch slot {
	case SecretKeyQwenAPIKey:
		checkVendor = "qwen"
	case SecretKeyGeminiAPIKey, SecretKeyDecisionGeminiAPIKey:
		checkVendor = "gemini"
	case SecretKeyOpenAIAPIKey, SecretKeyDecisionOpenAIAPIKey:
		checkVendor = "openai"
	case SecretKeyDeepSeekAPIKey:
		checkVendor = "deepseek"
	case SecretKeyAnthropicAPIKey:
		checkVendor = "anthropic"
	case SecretKeyOpenRouterAPIKey, SecretKeyDecisionJevAPIKey:
		checkVendor = "openrouter"
	case SecretKeyGroqAPIKey:
		checkVendor = "groq"
	case SecretKeySiliconFlowAPIKey:
		checkVendor = "siliconflow"
	case SecretKeyBigModelAPIKey, SecretKeyModelScopeAPIKey, SecretKeyOpenCodeGoAPIKey, SecretKeyDoubaoAPIKey, SecretKeyVolcArkAPIKey, SecretKeyVercelGatewayAPIKey:
		if detected := detectPublicKeyVendor(trimmed); detected != "" {
			return fmt.Sprintf("Notice: key prefix resembles %s rather than %s; double-check before saving.", detected, TargetVendorLabelForSecretKey(slot))
		}
		return ""
	default:
		return ""
	}
	if mismatch := CheckAPIKeyPrefix(checkVendor, trimmed); mismatch != nil {
		return fmt.Sprintf("Notice: key prefix resembles %s rather than %s; double-check before saving.", mismatch.DetectedVendor, mismatch.ExpectedVendor)
	}
	return ""
}

func detectPublicKeyVendor(trimmed []byte) string {
	switch {
	case bytes.HasPrefix(trimmed, []byte("sk-ant-")):
		return "anthropic"
	case bytes.HasPrefix(trimmed, []byte("sk-or-v1-")):
		return "openrouter"
	case bytes.HasPrefix(trimmed, []byte("AIza")):
		return "google"
	case bytes.HasPrefix(trimmed, []byte("sk-proj-")):
		return "openai"
	case bytes.HasPrefix(trimmed, []byte("gsk_")):
		return "groq"
	default:
		return ""
	}
}

// BuildPlatformConfigPatch derives a validated Config updated to activate the requested platform
// along with an honest list of activated role descriptions (only roles backed by real adapters).
func BuildPlatformConfigPatch(base Config, platform PlatformID, region string, customBaseURL string, workspaceID string) (Config, []string, error) {
	return BuildPlatformConfigPatchWithModel(base, platform, region, customBaseURL, workspaceID, "")
}

// BuildPlatformConfigPatchWithModel derives a validated Config updated to activate the requested
// platform with an optional role-scoped primary model override and English role descriptions.
func BuildPlatformConfigPatchWithModel(base Config, platform PlatformID, region string, customBaseURL string, workspaceID string, selectedModel string) (Config, []string, error) {
	cfg, _, roles, err := buildPlatformConfigPatch(base, platform, region, customBaseURL, workspaceID, selectedModel)
	if err != nil {
		return base, nil, err
	}
	return cfg, roles, nil
}

// BuildPlatformConfigPatchDetailed derives a validated Config updated to activate the requested
// platform with an optional role-scoped primary model override and locale-agnostic ActivatedRoleCode entries.
func BuildPlatformConfigPatchDetailed(base Config, platform PlatformID, region string, customBaseURL string, workspaceID string, selectedModel string) (Config, []ActivatedRoleCode, error) {
	cfg, codes, _, err := buildPlatformConfigPatch(base, platform, region, customBaseURL, workspaceID, selectedModel)
	if err != nil {
		return base, nil, err
	}
	return cfg, codes, nil
}

func buildPlatformConfigPatch(base Config, platform PlatformID, region string, customBaseURL string, workspaceID string, selectedModel string) (Config, []ActivatedRoleCode, []string, error) {
	spec, ok := LookupPlatform(platform)
	if !ok {
		return base, nil, nil, fmt.Errorf("%w: unknown platform %q", ErrInvalidConfig, platform)
	}
	if err := validateShortIdentifier("selected_model", selectedModel, maxModelNameLen, false); err != nil {
		return base, nil, nil, err
	}
	selected := strings.TrimSpace(selectedModel)

	cfg := base.Clone()
	cfg.Profile = ProfileCustom
	cfg.Provider.OpenRouterRealtime = false
	cfg.Provider.OpenAIResponsesWS = false
	cfg.Grounding.Enabled = false
	cfg.Speech.STTEnabled = false
	cfg.Speech.STTProvider = SpeechSTTNone
	cfg.Speech.TTSEnabled = false
	cfg.Speech.TTSProvider = SpeechTTSNone
	cfg.Planner.Enabled = false
	cfg.Planner.SendImage = false
	cfg.Planner.CLIBridge = ""
	cfg.Planner.CLIBridgeModel = ""
	cfg.Planner.CLIBridgeTier2OptIn = false
	cfg.Fallback.Enabled = false

	var roleCodes []ActivatedRoleCode
	var roles []string
	trimWS := strings.TrimSpace(workspaceID)
	trimRegion := strings.ToLower(strings.TrimSpace(region))

	switch spec.ID {
	case PlatformBailian:
		qwenRegion := QwenRegionCN
		baseURL := spec.DefaultBaseURL
		switch trimRegion {
		case "", string(QwenRegionCN):
			qwenRegion = QwenRegionCN
			baseURL = spec.DefaultBaseURL
		case string(QwenRegionIntl):
			qwenRegion = QwenRegionIntl
			baseURL = spec.DefaultBaseURLIntl
		default:
			return base, nil, nil, fmt.Errorf("%w: unsupported bailian region %q (supported: cn, intl)", ErrInvalidConfig, region)
		}
		qwenModel := DefaultQwenModel
		if selected != "" {
			qwenModel = selected
		}
		cfg.Provider.Active = ProviderQwen
		cfg.Provider.QwenRegion = qwenRegion
		cfg.Provider.QwenModel = qwenModel
		cfg.Provider.WorkspaceID = trimWS
		cfg.Decision.Strategy = DecisionStrategyLocalFirst
		cfg.Decision.Backend = DecisionBackendStructured
		cfg.Decision.StructuredURL = baseURL
		cfg.Decision.StructuredModel = spec.DecisionModel
		cfg.Planner.Enabled = true
		cfg.Planner.SendImage = true
		cfg.Planner.Protocol = spec.PlannerProtocol
		cfg.Planner.BaseURL = baseURL
		cfg.Planner.Model = spec.PlannerModel
		roleCodes = []ActivatedRoleCode{
			RoleCodeRealtimeVoiceScreen,
			RoleCodeDecision,
			RoleCodePlanner,
		}
		roles = []string{
			fmt.Sprintf("Realtime Tutor (WebSocket): %s (%s)", qwenModel, qwenRegion),
			fmt.Sprintf("L1 Fast Decision (Structured HTTP): %s", spec.DecisionModel),
			fmt.Sprintf("L3 Planner (OpenAI-compat HTTP): %s", spec.PlannerModel),
		}

	case PlatformGemini:
		geminiModel := DefaultGeminiModel
		if selected != "" {
			geminiModel = selected
		}
		cfg.Provider.Active = ProviderGemini
		cfg.Provider.GeminiModel = geminiModel
		cfg.Decision.Strategy = DecisionStrategyLocalFirst
		cfg.Decision.Backend = spec.DecisionBackend
		cfg.Decision.GeminiModel = spec.DecisionModel
		cfg.Planner.Enabled = true
		cfg.Planner.SendImage = true
		cfg.Planner.Protocol = spec.PlannerProtocol
		cfg.Planner.BaseURL = spec.DefaultBaseURL
		cfg.Planner.Model = spec.PlannerModel
		roleCodes = []ActivatedRoleCode{
			RoleCodeRealtimeVoiceScreen,
			RoleCodeDecision,
			RoleCodePlanner,
		}
		roles = []string{
			fmt.Sprintf("Realtime Tutor (WebSocket): %s", geminiModel),
			fmt.Sprintf("L1 Fast Decision (Gemini native): %s", spec.DecisionModel),
			fmt.Sprintf("L3 Planner (OpenAI-compat HTTP): %s", spec.PlannerModel),
		}

	case PlatformOpenAI:
		openaiModel := DefaultOpenAIModel
		if selected != "" {
			openaiModel = selected
		}
		cfg.Provider.Active = ProviderOpenAI
		cfg.Provider.OpenAIModel = openaiModel
		cfg.Decision.Strategy = DecisionStrategyLocalFirst
		cfg.Decision.Backend = spec.DecisionBackend
		cfg.Decision.OpenAIURL = spec.DecisionBaseURL
		cfg.Decision.OpenAIModel = spec.DecisionModel
		cfg.Planner.Enabled = true
		cfg.Planner.SendImage = true
		cfg.Planner.Protocol = spec.PlannerProtocol
		cfg.Planner.BaseURL = spec.DefaultBaseURL
		cfg.Planner.Model = spec.PlannerModel
		cfg.Speech.STTEnabled = true
		cfg.Speech.STTProvider = SpeechSTTOpenAICompat
		cfg.Speech.STTBaseURL = spec.DefaultBaseURL
		cfg.Speech.STTModel = spec.STTModel
		cfg.Speech.TTSEnabled = true
		cfg.Speech.TTSProvider = SpeechTTSOpenAICompat
		cfg.Speech.TTSBaseURL = spec.DefaultBaseURL
		cfg.Speech.TTSModel = spec.TTSModel
		cfg.Speech.TTSVoice = DefaultTTSVoice
		roleCodes = []ActivatedRoleCode{
			RoleCodeRealtimeVoiceScreen,
			RoleCodeDecision,
			RoleCodePlanner,
			RoleCodeSpeechSTTTTS,
		}
		roles = []string{
			fmt.Sprintf("Realtime Tutor (WebSocket): %s", openaiModel),
			fmt.Sprintf("L1 Fast Decision (OpenAI /v1/decisions): %s", spec.DecisionModel),
			fmt.Sprintf("L3 Planner (OpenAI Responses HTTP): %s", spec.PlannerModel),
			fmt.Sprintf("Standalone STT (OpenAI-compat HTTP): %s", spec.STTModel),
			fmt.Sprintf("Standalone TTS (OpenAI-compat HTTP): %s", spec.TTSModel),
		}

	case PlatformDoubao:
		doubaoModel := DefaultDoubaoModel
		if selected != "" {
			doubaoModel = selected
		}
		cfg.Provider.Active = ProviderDoubao
		cfg.Provider.DoubaoModel = doubaoModel
		cfg.Provider.DoubaoVoice = DefaultDoubaoVoice
		cfg.Decision.Strategy = DecisionStrategyLocalFirst
		cfg.Decision.Backend = DecisionBackendLocal
		roleCodes = []ActivatedRoleCode{
			RoleCodeDoubaoVoiceOnly,
			RoleCodeDoubaoArkOptional,
		}
		roles = []string{
			fmt.Sprintf("Realtime Tutor (WebSocket): %s (Doubao-Seed-Realtime-1.0)", doubaoModel),
		}

	case PlatformSiliconFlow:
		visionModel := spec.VisionModel
		plannerModel := spec.PlannerModel
		if selected != "" {
			visionModel = selected
			plannerModel = selected
		}
		cfg.Provider.Active = ProviderCustom
		cfg.Provider.CustomProtocol = CustomProtocolOpenAI
		cfg.Provider.CustomBaseURL = spec.DefaultBaseURL
		cfg.Provider.CustomModel = visionModel
		cfg.Decision.Strategy = DecisionStrategyLocalFirst
		cfg.Decision.Backend = spec.DecisionBackend
		cfg.Decision.StructuredURL = spec.DecisionBaseURL
		cfg.Decision.StructuredModel = spec.DecisionModel
		cfg.Grounding.Enabled = true
		cfg.Grounding.Mode = GroundingModeVLMOnly
		cfg.Grounding.Protocol = CustomProtocolOpenAI
		cfg.Grounding.BaseURL = spec.DefaultBaseURL
		cfg.Grounding.Model = visionModel
		cfg.Planner.Enabled = true
		cfg.Planner.SendImage = true
		cfg.Planner.Protocol = spec.PlannerProtocol
		cfg.Planner.BaseURL = spec.DefaultBaseURL
		cfg.Planner.Model = plannerModel
		roleCodes = []ActivatedRoleCode{
			RoleCodeVisionGrounding,
			RoleCodeDecision,
			RoleCodePlanner,
		}
		roles = []string{
			fmt.Sprintf("Primary Vision/Chat (OpenAI-compat HTTP): %s", visionModel),
			fmt.Sprintf("L1 Fast Decision (Structured HTTP): %s", spec.DecisionModel),
			fmt.Sprintf("L2 Visual Grounding (OpenAI-compat HTTP): %s", visionModel),
			fmt.Sprintf("L3 Planner (OpenAI-compat HTTP): %s", plannerModel),
		}

	case PlatformDeepSeek:
		primaryModel := spec.VisionModel
		plannerModel := spec.PlannerModel
		if selected != "" {
			primaryModel = selected
			plannerModel = selected
		}
		cfg.Provider.Active = ProviderCustom
		cfg.Provider.CustomProtocol = CustomProtocolOpenAI
		cfg.Provider.CustomBaseURL = spec.DefaultBaseURL
		cfg.Provider.CustomModel = primaryModel
		cfg.Decision.Strategy = DecisionStrategyLocalFirst
		cfg.Decision.Backend = spec.DecisionBackend
		cfg.Decision.StructuredURL = spec.DecisionBaseURL
		cfg.Decision.StructuredModel = spec.DecisionModel
		cfg.Planner.Enabled = true
		cfg.Planner.Protocol = spec.PlannerProtocol
		cfg.Planner.BaseURL = spec.DefaultBaseURL
		cfg.Planner.Model = plannerModel
		roleCodes = []ActivatedRoleCode{
			RoleCodeDecision,
			RoleCodePlanner,
		}
		roles = []string{
			fmt.Sprintf("Primary Vision/Chat (OpenAI-compat HTTP): %s", primaryModel),
			fmt.Sprintf("L1 Fast Decision (Structured HTTP): %s", spec.DecisionModel),
			fmt.Sprintf("L3 Planner (OpenAI-compat HTTP): %s", plannerModel),
		}

	case PlatformOpenRouter:
		primaryModel := spec.VisionModel
		plannerModel := spec.PlannerModel
		if selected != "" {
			primaryModel = selected
			plannerModel = selected
		}
		cfg.Provider.Active = ProviderCustom
		cfg.Provider.CustomProtocol = CustomProtocolOpenAI
		cfg.Provider.CustomBaseURL = spec.DefaultBaseURL
		cfg.Provider.CustomModel = primaryModel
		cfg.Decision.Strategy = DecisionStrategyLocalFirst
		cfg.Decision.Backend = spec.DecisionBackend
		cfg.Decision.StructuredURL = spec.DecisionBaseURL
		cfg.Decision.StructuredModel = spec.DecisionModel
		cfg.Planner.Enabled = true
		cfg.Planner.SendImage = true
		cfg.Planner.Protocol = spec.PlannerProtocol
		cfg.Planner.BaseURL = spec.DefaultBaseURL
		cfg.Planner.Model = plannerModel
		roleCodes = []ActivatedRoleCode{
			RoleCodeDecision,
			RoleCodePlanner,
		}
		roles = []string{
			fmt.Sprintf("Primary Vision/Chat (OpenAI-compat HTTP): %s", primaryModel),
			fmt.Sprintf("L1 Fast Decision (Structured HTTP): %s", spec.DecisionModel),
			fmt.Sprintf("L3 Planner (OpenAI-compat HTTP): %s", plannerModel),
		}

	case PlatformOpenCodeGo:
		visionModel := spec.VisionModel
		plannerModel := spec.PlannerModel
		if selected != "" {
			visionModel = selected
			plannerModel = selected
		}
		isTextOnly := IsKnownTextOnlyModel(visionModel)
		cfg.Provider.Active = ProviderCustom
		cfg.Provider.CustomProtocol = CustomProtocolOpenAI
		cfg.Provider.CustomBaseURL = spec.DefaultBaseURL
		cfg.Provider.CustomModel = visionModel
		cfg.Decision.Strategy = DecisionStrategyLocalFirst
		cfg.Decision.Backend = spec.DecisionBackend
		cfg.Decision.StructuredURL = spec.DecisionBaseURL
		cfg.Decision.StructuredModel = spec.DecisionModel
		if !isTextOnly {
			cfg.Grounding.Enabled = true
			cfg.Grounding.Mode = GroundingModeVLMOnly
			cfg.Grounding.Protocol = CustomProtocolOpenAI
			cfg.Grounding.BaseURL = spec.DefaultBaseURL
			cfg.Grounding.Model = visionModel
		}
		cfg.Planner.Enabled = true
		cfg.Planner.SendImage = !IsKnownTextOnlyModel(plannerModel)
		cfg.Planner.Protocol = spec.PlannerProtocol
		cfg.Planner.BaseURL = spec.DefaultBaseURL
		cfg.Planner.Model = plannerModel
		if !isTextOnly {
			roleCodes = []ActivatedRoleCode{
				RoleCodeVisionGrounding,
				RoleCodeDecision,
				RoleCodePlanner,
			}
			roles = []string{
				fmt.Sprintf("Primary Vision/Chat (OpenAI-compat HTTP): %s", visionModel),
				fmt.Sprintf("L1 Fast Decision (Structured HTTP): %s", spec.DecisionModel),
				fmt.Sprintf("L2 Visual Grounding (OpenAI-compat HTTP): %s", visionModel),
				fmt.Sprintf("L3 Planner (OpenAI-compat HTTP): %s", plannerModel),
			}
		} else {
			roleCodes = []ActivatedRoleCode{
				RoleCodeDecision,
				RoleCodePlanner,
			}
			roles = []string{
				fmt.Sprintf("Primary Text/Chat (OpenAI-compat HTTP): %s", visionModel),
				fmt.Sprintf("L1 Fast Decision (Structured HTTP): %s", spec.DecisionModel),
				fmt.Sprintf("L3 Planner (OpenAI-compat HTTP, text+AX): %s", plannerModel),
			}
		}

	case PlatformBigModel:
		primaryModel := spec.VisionModel
		plannerModel := spec.PlannerModel
		if selected != "" {
			primaryModel = selected
			plannerModel = selected
		}
		cfg.Provider.Active = ProviderCustom
		cfg.Provider.CustomProtocol = CustomProtocolOpenAI
		cfg.Provider.CustomBaseURL = spec.DefaultBaseURL
		cfg.Provider.CustomModel = primaryModel
		cfg.Decision.Strategy = DecisionStrategyLocalFirst
		cfg.Decision.Backend = spec.DecisionBackend
		cfg.Decision.StructuredURL = spec.DecisionBaseURL
		cfg.Decision.StructuredModel = spec.DecisionModel
		cfg.Planner.Enabled = true
		cfg.Planner.SendImage = true
		cfg.Planner.Protocol = spec.PlannerProtocol
		cfg.Planner.BaseURL = spec.DefaultBaseURL
		cfg.Planner.Model = plannerModel
		roleCodes = []ActivatedRoleCode{
			RoleCodeDecision,
			RoleCodePlanner,
		}
		roles = []string{
			fmt.Sprintf("Primary Vision/Chat (OpenAI-compat HTTP): %s", primaryModel),
			fmt.Sprintf("L1 Fast Decision (Structured HTTP): %s", spec.DecisionModel),
			fmt.Sprintf("L3 Planner (OpenAI-compat HTTP): %s", plannerModel),
		}

	case PlatformModelScope:
		primaryModel := spec.VisionModel
		if selected != "" {
			primaryModel = selected
			cfg.Planner.Model = selected
		}
		cfg.Provider.Active = ProviderCustom
		cfg.Provider.CustomProtocol = CustomProtocolOpenAI
		cfg.Provider.CustomBaseURL = spec.DefaultBaseURL
		cfg.Provider.CustomModel = primaryModel
		cfg.Decision.Strategy = DecisionStrategyLocalFirst
		cfg.Decision.Backend = DecisionBackendLocal
		roleCodes = []ActivatedRoleCode{
			RoleCodePrimaryVision,
		}
		roles = []string{
			fmt.Sprintf("Primary Vision/Chat Endpoint (OpenAI-compat HTTP): %s", spec.DefaultBaseURL),
		}

	case PlatformCustomGateway:
		targetURL := strings.TrimSpace(customBaseURL)
		if targetURL == "" {
			targetURL = spec.DefaultBaseURL
		}
		cleanURL, err := VerifyCustomHTTPEndpointWithPolicy(targetURL, cfg.Privacy.AllowLANPlaintextHTTP)
		if err != nil {
			return base, nil, nil, err
		}
		cfg.Provider.Active = ProviderCustom
		cfg.Provider.CustomProtocol = CustomProtocolOpenAI
		cfg.Provider.CustomBaseURL = cleanURL
		if selected != "" {
			cfg.Provider.CustomModel = selected
			cfg.Planner.Model = selected
		} else if strings.TrimSpace(cfg.Provider.CustomModel) == "" || isPresetModelFromOtherPlatform(cfg.Provider.CustomModel, PlatformCustomGateway) {
			cfg.Provider.CustomModel = DefaultCustomModel
		}
		cfg.Decision.Strategy = DecisionStrategyLocalFirst
		cfg.Decision.Backend = DecisionBackendLocal
		roleCodes = []ActivatedRoleCode{
			RoleCodePrimaryVision,
		}
		roles = []string{
			fmt.Sprintf("Primary Vision/Chat Endpoint (OpenAI-compat HTTP): %s", cleanURL),
		}
	}

	if err := cfg.Validate(); err != nil {
		return base, nil, nil, err
	}
	return cfg, roleCodes, roles, nil
}

// IsKnownTextOnlyModel reports whether model matches a known text-only model slug that should
// not receive image_url inputs or be wired as a VLM grounder.
func IsKnownTextOnlyModel(model string) bool {
	slug := strings.ToLower(strings.TrimSpace(model))
	if slug == "" {
		return false
	}
	if idx := strings.LastIndexByte(slug, '/'); idx >= 0 && idx+1 < len(slug) {
		slug = slug[idx+1:]
	}
	switch slug {
	case "deepseek-v4-pro",
		"deepseek-chat",
		"deepseek-reasoner",
		"deepseek-coder",
		"glm-5.3",
		"glm-5.3-fast",
		"iceman-contributor-free",
		"beam-contributor",
		"qwen3-coder-plus",
		"qwen-coder-plus":
		return true
	default:
		return false
	}
}

func isPresetModelFromOtherPlatform(model string, exclude PlatformID) bool {
	norm := strings.ToLower(strings.TrimSpace(model))
	if norm == "" {
		return false
	}
	for _, spec := range platformRegistry {
		if spec.ID == exclude {
			continue
		}
		if strings.EqualFold(norm, strings.TrimSpace(spec.VisionModel)) ||
			strings.EqualFold(norm, strings.TrimSpace(spec.DecisionModel)) ||
			strings.EqualFold(norm, strings.TrimSpace(spec.PlannerModel)) {
			return true
		}
		for _, m := range spec.VisionModels {
			if strings.EqualFold(norm, strings.TrimSpace(m)) {
				return true
			}
		}
		for _, m := range spec.RealtimeModels {
			if strings.EqualFold(norm, strings.TrimSpace(m)) {
				return true
			}
		}
	}
	return false
}

type secretSnapshot struct {
	key     SecretKey
	existed bool
	value   []byte
}

// TransactionalApplyPlatformBundle validates nextCfg and commits multi-slot secret updates/deletes
// together with store.Save(nextCfg). Any failure in secret writes/deletes or config persistence
// triggers best-effort rollback of all previously mutated secret slots from pre-commit snapshots.
// Returned errors never contain raw secret bytes.
func TransactionalApplyPlatformBundle(
	store *Store,
	secrets SecretStore,
	nextCfg Config,
	secretUpdates map[SecretKey][]byte,
	secretDeletes []SecretKey,
) error {
	if store == nil {
		return fmt.Errorf("%w: config store is required", ErrInvalidConfig)
	}
	// 1. Fail fast on invalid config BEFORE touching Keychain or disk.
	if err := nextCfg.Validate(); err != nil {
		return err
	}
	if len(secretUpdates) == 0 && len(secretDeletes) == 0 {
		platformBundleTxMu.Lock()
		defer platformBundleTxMu.Unlock()
		return store.Save(nextCfg)
	}
	if secrets == nil {
		return fmt.Errorf("%w: secret store is required for credential changes", ErrInvalidConfig)
	}

	// 2. Validate allowlist, size bounds, and absence of conflicting update/delete slots.
	updateKeys := make([]SecretKey, 0, len(secretUpdates))
	updateSet := make(map[SecretKey]struct{}, len(secretUpdates))
	for k, v := range secretUpdates {
		if err := ValidateSecretKey(k); err != nil {
			return fmt.Errorf("config: invalid secret update slot: %w", err)
		}
		if len(v) > MaxSecretSize {
			return fmt.Errorf("config: secret update slot %s: %w", k, ErrSecretTooLarge)
		}
		updateKeys = append(updateKeys, k)
		updateSet[k] = struct{}{}
	}
	slices.Sort(updateKeys)

	deleteSet := make(map[SecretKey]struct{}, len(secretDeletes))
	deleteKeys := make([]SecretKey, 0, len(secretDeletes))
	for _, k := range secretDeletes {
		if err := ValidateSecretKey(k); err != nil {
			return fmt.Errorf("config: invalid secret delete slot: %w", err)
		}
		if _, conflict := updateSet[k]; conflict {
			return fmt.Errorf("%w: secret slot %s appears in both updates and deletes", ErrInvalidConfig, k)
		}
		if _, dup := deleteSet[k]; dup {
			continue
		}
		deleteSet[k] = struct{}{}
		deleteKeys = append(deleteKeys, k)
	}
	slices.Sort(deleteKeys)

	// 3. Serialize snapshot -> mutate -> save -> rollback across concurrent bundle transactions.
	platformBundleTxMu.Lock()
	defer platformBundleTxMu.Unlock()

	allKeys := make([]SecretKey, 0, len(updateKeys)+len(deleteKeys))
	allKeys = append(allKeys, updateKeys...)
	allKeys = append(allKeys, deleteKeys...)
	slices.Sort(allKeys)

	snapshots := make(map[SecretKey]secretSnapshot, len(allKeys))
	defer func() {
		for k, snap := range snapshots {
			ZeroBytes(snap.value)
			snap.value = nil
			snapshots[k] = snap
		}
	}()

	for _, k := range allKeys {
		raw, err := secrets.Get(k)
		if err == nil {
			cp := bytes.Clone(raw)
			ZeroBytes(raw)
			snapshots[k] = secretSnapshot{key: k, existed: true, value: cp}
			continue
		}
		if IsSecretMissing(err) {
			snapshots[k] = secretSnapshot{key: k, existed: false}
			continue
		}
		return fmt.Errorf("config: snapshot secret slot %s failed: %w", k, err)
	}

	mutated := make([]secretSnapshot, 0, len(allKeys))
	rollback := func() error {
		var errs []error
		for i := len(mutated) - 1; i >= 0; i-- {
			snap := mutated[i]
			if snap.existed {
				if rbErr := secrets.Set(snap.key, snap.value); rbErr != nil {
					errs = append(errs, fmt.Errorf("rollback restore slot %s: %w", snap.key, rbErr))
				}
			} else {
				if rbErr := secrets.Delete(snap.key); rbErr != nil && !IsSecretMissing(rbErr) {
					errs = append(errs, fmt.Errorf("rollback delete slot %s: %w", snap.key, rbErr))
				}
			}
		}
		return errors.Join(errs...)
	}

	// 4. Apply secret updates and deletes deterministically.
	for _, k := range updateKeys {
		val := secretUpdates[k]
		snap := snapshots[k]
		if len(val) == 0 {
			if snap.existed {
				if err := secrets.Delete(k); err != nil {
					rbErr := rollback()
					return errors.Join(fmt.Errorf("config: clear secret slot %s failed: %w", k, err), rbErr)
				}
				mutated = append(mutated, snap)
			}
			continue
		}
		if err := secrets.Set(k, val); err != nil {
			rbErr := rollback()
			return errors.Join(fmt.Errorf("config: write secret slot %s failed: %w", k, err), rbErr)
		}
		mutated = append(mutated, snap)
	}

	for _, k := range deleteKeys {
		snap := snapshots[k]
		if !snap.existed {
			continue
		}
		if err := secrets.Delete(k); err != nil {
			rbErr := rollback()
			return errors.Join(fmt.Errorf("config: delete secret slot %s failed: %w", k, err), rbErr)
		}
		mutated = append(mutated, snap)
	}

	// 5. Commit config.json atomically; roll back all secret mutations if Save fails.
	if err := store.Save(nextCfg); err != nil {
		rbErr := rollback()
		return errors.Join(err, rbErr)
	}
	return nil
}
