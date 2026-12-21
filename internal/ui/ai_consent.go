package ui

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/web-casa/divemakeup/internal/config"
)

// ErrThirdPartyAIConsentRequired is returned fail-closed by SessionCore.StartLiveSession when one
// or more configured remote third-party cloud AI providers have not yet received explicit user
// data-sharing consent (Apple App Review Guideline 5.1.2(i) & Microsoft Store Policy 10.5).
var ErrThirdPartyAIConsentRequired = errors.New("session: explicit third-party AI data-sharing consent required")

// ThirdPartyAIProviderInfo describes a remote third-party AI provider that will receive user data
// during a live session, used to render transparent per-provider consent disclosures.
type ThirdPartyAIProviderInfo struct {
	ID           string
	DisplayName  string
	EndpointHost string
	SendsScreen  bool
	SendsAudio   bool
	SendsText    bool
}

// splitConsentToken splits a canonical capability-scoped consent token (e.g. "openai:screen",
// "custom:api.example.com:audio") into its base provider ID and optional scope suffix.
func splitConsentToken(raw string) (baseID, scope string) {
	norm := config.NormalizeAIProviderConsentID(raw)
	if norm == "" {
		return "", ""
	}
	for _, sc := range []string{"screen", "audio", "text"} {
		suffix := ":" + sc
		if strings.HasSuffix(norm, suffix) && len(norm) > len(suffix) {
			return strings.TrimSuffix(norm, suffix), sc
		}
	}
	return norm, ""
}

// RequiredConsentTokens returns the canonical capability-scoped consent tokens required
// for provider p (e.g. "openai:screen", "openai:audio", "openai:text").
// Scoped tokens ensure that consenting to text-only mode never silently authorizes
// screen captures or microphone audio when those capabilities are later enabled.
func RequiredConsentTokens(p ThirdPartyAIProviderInfo) []string {
	base := config.NormalizeAIProviderConsentID(p.ID)
	if base == "" {
		return nil
	}
	tokens := make([]string, 0, 3)
	if p.SendsScreen {
		tokens = append(tokens, base+":screen")
	}
	if p.SendsAudio {
		tokens = append(tokens, base+":audio")
	}
	if p.SendsText || len(tokens) == 0 {
		tokens = append(tokens, base+":text")
	}
	return tokens
}

// RequiredConsentTokensForProviders returns the sorted, deduplicated list of capability-scoped
// consent tokens covering all supplied remote third-party providers.
func RequiredConsentTokensForProviders(providers []ThirdPartyAIProviderInfo) []string {
	seen := make(map[string]struct{}, len(providers)*2)
	var out []string
	for _, p := range providers {
		for _, tok := range RequiredConsentTokens(p) {
			if _, ok := seen[tok]; !ok {
				seen[tok] = struct{}{}
				out = append(out, tok)
			}
		}
	}
	slices.Sort(out)
	return out
}

func hasConsentedToken(priv config.PrivacyConfig, baseID, token string) bool {
	if priv.HasConsentedAIProvider(token) {
		return true
	}
	// Backward compatibility: legacy unscoped provider IDs (e.g. "openai") only cover ":text"
	// and NEVER silently authorize newly enabled screen capture or microphone audio.
	if strings.HasSuffix(token, ":text") && priv.HasConsentedAIProvider(baseID) {
		return true
	}
	return false
}

// ConsentProviderDisplayName returns the human-readable provider label for a persisted consent ID or token.
func ConsentProviderDisplayName(id string) string {
	norm, _ := splitConsentToken(id)
	switch norm {
	case "qwen":
		return "Alibaba Cloud Qwen (Model Studio)"
	case "gemini":
		return "Google Gemini"
	case "google":
		return "Google"
	case "openai":
		return "OpenAI"
	case "doubao":
		return "ByteDance Doubao (Volcengine)"
	case "deepseek":
		return "DeepSeek"
	case "anthropic":
		return "Anthropic Claude"
	case "openrouter":
		return "OpenRouter"
	case "openrouter-auto":
		return "OpenRouter (Auto-Routed Upstream Providers)"
	case "opencode":
		return "OpenCode Go (opencode.ai)"
	case "groq":
		return "Groq"
	case "siliconflow":
		return "SiliconFlow"
	case "cloudflare":
		return "Cloudflare Workers AI"
	case "meta-llama":
		return "Meta Llama"
	case "mistralai":
		return "Mistral AI"
	case "x-ai":
		return "xAI"
	case "cohere":
		return "Cohere"
	case "moonshotai":
		return "Moonshot AI"
	case "z-ai":
		return "Z.AI"
	case "nvidia":
		return "NVIDIA"
	default:
		if host, ok := strings.CutPrefix(norm, "custom:"); ok && host != "" {
			return "Custom AI (" + host + ")"
		}
		if norm == "" {
			return ""
		}
		return "OpenRouter Upstream: " + formatProviderSlugTitle(norm)
	}
}

func formatProviderSlugTitle(slug string) string {
	parts := strings.FieldsFunc(slug, func(r rune) bool {
		return r == '-' || r == '_' || r == ' ' || r == '.'
	})
	if len(parts) == 0 {
		return slug
	}
	for i, part := range parts {
		r := []rune(part)
		if len(r) > 0 {
			r[0] = unicode.ToUpper(r[0])
			parts[i] = string(r)
		}
	}
	return strings.Join(parts, " ")
}

func classifyRemoteAIURL(rawURL string, sendsScreen, sendsAudio, sendsText bool) (ThirdPartyAIProviderInfo, bool) {
	id := config.ClassifyRemoteAIProviderID(rawURL)
	if id == "" {
		return ThirdPartyAIProviderInfo{}, false
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ThirdPartyAIProviderInfo{}, false
	}
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(u.Hostname()), "."))
	if host == "" {
		return ThirdPartyAIProviderInfo{}, false
	}
	return ThirdPartyAIProviderInfo{
		ID:           id,
		DisplayName:  ConsentProviderDisplayName(id),
		EndpointHost: host,
		SendsScreen:  sendsScreen,
		SendsAudio:   sendsAudio,
		SendsText:    sendsText,
	}, true
}

func mergeThirdPartyProvider(byID map[string]ThirdPartyAIProviderInfo, info ThirdPartyAIProviderInfo) {
	if info.ID == "" {
		return
	}
	if cur, exists := byID[info.ID]; exists {
		cur.SendsScreen = cur.SendsScreen || info.SendsScreen
		cur.SendsAudio = cur.SendsAudio || info.SendsAudio
		cur.SendsText = cur.SendsText || info.SendsText
		if cur.EndpointHost == "" {
			cur.EndpointHost = info.EndpointHost
		}
		byID[info.ID] = cur
		return
	}
	byID[info.ID] = info
}

func mergeOpenRouterUpstreamIfAny(byID map[string]ThirdPartyAIProviderInfo, info ThirdPartyAIProviderInfo, model string) {
	if info.ID != "openrouter" {
		return
	}
	upstream := config.OpenRouterUpstreamProviderID(model)
	if upstream == "" || upstream == "openrouter" {
		return
	}
	host := info.EndpointHost
	if upstream == "openrouter-auto" && host == "" {
		host = "openrouter.ai"
	}
	displayName := ConsentProviderDisplayName(upstream)
	if upstream != "openrouter-auto" && !strings.HasPrefix(displayName, "OpenRouter Upstream: ") {
		displayName += " (via OpenRouter)"
	}
	mergeThirdPartyProvider(byID, ThirdPartyAIProviderInfo{
		ID:           upstream,
		DisplayName:  displayName,
		EndpointHost: host,
		SendsScreen:  info.SendsScreen,
		SendsAudio:   info.SendsAudio,
		SendsText:    info.SendsText,
	})
}

// RequiredThirdPartyAIProviders returns the deterministic list of all remote third-party cloud AI
// providers configured to receive screen captures, audio, or text prompts for cfg.
// Local offline sandboxes (ProviderMock) and local loopback inference servers (127.0.0.1 / localhost /
// ::1 such as Ollama, LM Studio, oMLX, Lemonade, and embedded llama-server) are explicitly exempt.
func RequiredThirdPartyAIProviders(cfg config.Config) []ThirdPartyAIProviderInfo {
	byID := make(map[string]ThirdPartyAIProviderInfo)
	shareActive := cfg.Share.DefaultShareMode != 0
	micActive := cfg.Audio.MicEnabled

	// 1. Primary Tutor provider.
	switch cfg.Provider.Active {
	case config.ProviderMock:
		// 100% offline; exempt.
	case config.ProviderQwen:
		host := "dashscope.aliyuncs.com"
		if cfg.Provider.QwenRegion == config.QwenRegionIntl {
			host = "dashscope-intl.aliyuncs.com"
		} else if cfg.Provider.QwenRegion == config.QwenRegionUS {
			host = "dashscope-us.aliyuncs.com"
		}
		mergeThirdPartyProvider(byID, ThirdPartyAIProviderInfo{
			ID:           "qwen",
			DisplayName:  ConsentProviderDisplayName("qwen"),
			EndpointHost: host,
			SendsScreen:  shareActive,
			SendsAudio:   micActive,
			SendsText:    true,
		})
	case config.ProviderGemini:
		mergeThirdPartyProvider(byID, ThirdPartyAIProviderInfo{
			ID:           "gemini",
			DisplayName:  ConsentProviderDisplayName("gemini"),
			EndpointHost: "generativelanguage.googleapis.com",
			SendsScreen:  shareActive,
			SendsAudio:   micActive,
			SendsText:    true,
		})
	case config.ProviderOpenAI:
		mergeThirdPartyProvider(byID, ThirdPartyAIProviderInfo{
			ID:           "openai",
			DisplayName:  ConsentProviderDisplayName("openai"),
			EndpointHost: "api.openai.com",
			SendsScreen:  shareActive,
			SendsAudio:   micActive,
			SendsText:    true,
		})
	case config.ProviderDoubao:
		mergeThirdPartyProvider(byID, ThirdPartyAIProviderInfo{
			ID:           "doubao",
			DisplayName:  ConsentProviderDisplayName("doubao"),
			EndpointHost: "openspeech.bytedance.com",
			SendsScreen:  shareActive,
			SendsAudio:   micActive,
			SendsText:    true,
		})
	case config.ProviderCustom:
		if info, remote := classifyRemoteAIURL(cfg.Provider.CustomBaseURL, shareActive, false, true); remote {
			mergeThirdPartyProvider(byID, info)
			mergeOpenRouterUpstreamIfAny(byID, info, cfg.Provider.CustomModel)
		}
	}

	// 2. Optional L1 Decision backend.
	if cfg.Decision.EffectiveStrategy() != config.DecisionStrategyLocalOnly {
		switch cfg.Decision.EffectiveBackend() {
		case config.DecisionBackendGemini:
			mergeThirdPartyProvider(byID, ThirdPartyAIProviderInfo{
				ID:           "gemini",
				DisplayName:  ConsentProviderDisplayName("gemini"),
				EndpointHost: "generativelanguage.googleapis.com",
				SendsScreen:  shareActive,
				SendsText:    true,
			})
		case config.DecisionBackendClef:
			mergeThirdPartyProvider(byID, ThirdPartyAIProviderInfo{
				ID:           "cloudflare",
				DisplayName:  ConsentProviderDisplayName("cloudflare"),
				EndpointHost: "api.cloudflare.com",
				SendsText:    true,
			})
		case config.DecisionBackendOpenAI:
			raw := strings.TrimSpace(cfg.Decision.OpenAIURL)
			if raw == "" {
				raw = config.DefaultDecisionOpenAIURL
			}
			if info, remote := classifyRemoteAIURL(raw, shareActive, false, true); remote {
				mergeThirdPartyProvider(byID, info)
				model := strings.TrimSpace(cfg.Decision.OpenAIModel)
				if model == "" {
					model = config.DefaultDecisionOpenAIModel
				}
				mergeOpenRouterUpstreamIfAny(byID, info, model)
			}
		case config.DecisionBackendStructured:
			if info, remote := classifyRemoteAIURL(cfg.Decision.StructuredURL, shareActive, false, true); remote {
				mergeThirdPartyProvider(byID, info)
				model := strings.TrimSpace(cfg.Decision.StructuredModel)
				if model == "" {
					model = config.DefaultDecisionStructuredModel
				}
				mergeOpenRouterUpstreamIfAny(byID, info, model)
			}
		case config.DecisionBackendJev:
			raw := strings.TrimSpace(cfg.Decision.JevURL)
			if raw == "" {
				raw = config.DefaultDecisionJevURL
			}
			if info, remote := classifyRemoteAIURL(raw, shareActive, false, true); remote {
				mergeThirdPartyProvider(byID, info)
				mergeOpenRouterUpstreamIfAny(byID, info, cfg.Decision.JevModel)
			}
		}
	}

	// 3. Optional L3 General Planner.
	if cfg.Planner.Enabled {
		if info, remote := classifyRemoteAIURL(cfg.Planner.BaseURL, shareActive && cfg.Planner.SendImage, false, true); remote {
			mergeThirdPartyProvider(byID, info)
			mergeOpenRouterUpstreamIfAny(byID, info, cfg.Planner.Model)
		}
	}

	// 4. Optional L2 Visual Grounding.
	if cfg.Grounding.Enabled && cfg.Grounding.EffectiveMode() != config.GroundingModeAXOnly {
		if info, remote := classifyRemoteAIURL(cfg.Grounding.BaseURL, shareActive, false, true); remote {
			mergeThirdPartyProvider(byID, info)
			mergeOpenRouterUpstreamIfAny(byID, info, cfg.Grounding.Model)
		}
	}

	// 5. Optional Standalone Speech STT / TTS.
	if cfg.Speech.STTEnabled && cfg.Speech.STTProvider != config.SpeechSTTNone {
		if info, remote := classifyRemoteAIURL(cfg.Speech.STTBaseURL, false, true, false); remote {
			mergeThirdPartyProvider(byID, info)
		}
	}
	if cfg.Speech.TTSEnabled && cfg.Speech.TTSProvider != config.SpeechTTSNone {
		if info, remote := classifyRemoteAIURL(cfg.Speech.TTSBaseURL, false, false, true); remote {
			mergeThirdPartyProvider(byID, info)
		}
	}

	// 6. Optional Fast Turn Judge remote endpoint.
	if cfg.Audio.EnableFastTurnJudge && strings.TrimSpace(cfg.Audio.TurnJudgeEndpoint) != "" {
		if info, remote := classifyRemoteAIURL(cfg.Audio.TurnJudgeEndpoint, false, false, true); remote {
			mergeThirdPartyProvider(byID, info)
		}
	}

	if len(byID) == 0 {
		return nil
	}
	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := make([]ThirdPartyAIProviderInfo, 0, len(ids))
	for _, id := range ids {
		out = append(out, byID[id])
	}
	return out
}

// MissingThirdPartyAIConsents returns the subset of RequiredThirdPartyAIProviders(cfg) that have
// one or more required data-sharing capability scopes (screen/audio/text) not yet consented to in
// cfg.Privacy.ConsentedAIProviders.
func MissingThirdPartyAIConsents(cfg config.Config) []ThirdPartyAIProviderInfo {
	return missingThirdPartyAIConsentsForPrivacy(cfg, cfg.Privacy)
}

func missingThirdPartyAIConsentsForPrivacy(cfg config.Config, priv config.PrivacyConfig) []ThirdPartyAIProviderInfo {
	req := RequiredThirdPartyAIProviders(cfg)
	if len(req) == 0 {
		return nil
	}
	var missing []ThirdPartyAIProviderInfo
	for _, p := range req {
		allConsented := true
		for _, tok := range RequiredConsentTokens(p) {
			if !hasConsentedToken(priv, p.ID, tok) {
				allConsented = false
				break
			}
		}
		if !allConsented {
			missing = append(missing, p)
		}
	}
	return missing
}

// FormatAuthorizedAIConsents groups persisted capability-scoped consent tokens by provider for
// clean, deduplicated rendering in Control Center -> Privacy & Budget.
func FormatAuthorizedAIConsents(lang Language, rawIDs []string) string {
	type scopeFlags struct {
		screen bool
		audio  bool
		text   bool
	}
	grouped := make(map[string]*scopeFlags)
	var order []string
	for _, raw := range rawIDs {
		base, sc := splitConsentToken(raw)
		if base == "" {
			continue
		}
		f, ok := grouped[base]
		if !ok {
			f = &scopeFlags{}
			grouped[base] = f
			order = append(order, base)
		}
		switch sc {
		case "screen":
			f.screen = true
		case "audio":
			f.audio = true
		case "text", "":
			f.text = true
		}
	}
	slices.Sort(order)
	parts := make([]string, 0, len(order))
	for _, base := range order {
		f := grouped[base]
		var scopes []string
		if f.screen {
			scopes = append(scopes, storeLabel(lang, "ai_consent_scope_screen"))
		}
		if f.audio {
			scopes = append(scopes, storeLabel(lang, "ai_consent_scope_audio"))
		}
		if f.text {
			scopes = append(scopes, storeLabel(lang, "ai_consent_scope_text"))
		}
		lbl := ConsentProviderDisplayName(base)
		if len(scopes) > 0 {
			lbl += " (" + strings.Join(scopes, " · ") + ")"
		}
		parts = append(parts, lbl)
	}
	return strings.Join(parts, ", ")
}

// FormatConsentProviderNames formats provider display names cleanly for consent disclosure UI.
func FormatConsentProviderNames(providers []ThirdPartyAIProviderInfo) string {
	names := make([]string, 0, len(providers))
	for _, p := range providers {
		lbl := strings.TrimSpace(p.DisplayName)
		if lbl == "" {
			lbl = ConsentProviderDisplayName(p.ID)
		}
		names = append(names, lbl)
	}
	return strings.Join(names, ", ")
}

// FormatConsentDataSummary describes the exact categories of data sent to the given remote providers.
func FormatConsentDataSummary(lang Language, providers []ThirdPartyAIProviderInfo) string {
	var sendsScreen, sendsAudio, sendsText bool
	for _, p := range providers {
		sendsScreen = sendsScreen || p.SendsScreen
		sendsAudio = sendsAudio || p.SendsAudio
		sendsText = sendsText || p.SendsText
	}
	parts := make([]string, 0, 3)
	if sendsScreen {
		parts = append(parts, storeLabel(lang, "ai_consent_data_screen"))
	}
	if sendsAudio {
		parts = append(parts, storeLabel(lang, "ai_consent_data_audio"))
	}
	if sendsText || len(parts) == 0 {
		parts = append(parts, storeLabel(lang, "ai_consent_data_text"))
	}
	return strings.Join(parts, " · ")
}

// tccRestartButtonLabel returns the appropriate macOS TCC post-grant action label for direct vs MAS sandboxed builds.
func tccRestartButtonLabel(lang Language, disableSelfRelaunch bool) string {
	if disableSelfRelaunch {
		return storeLabel(lang, "tcc_save_quit_reopen")
	}
	return copyFor(lang).OnbRestartBtn
}

// storeDict holds 8-language localized UI strings for third-party AI data consent, privacy/support
// links, store-managed updates, local-engine store guidance, and MAS manual TCC reopen flow.
var storeDict = map[string]locale8{
	"about_privacy_label": {
		zh: "隐私政策", tw: "隱私政策", en: "Privacy Policy", ja: "プライバシーポリシー",
		de: "Datenschutzrichtlinie", ko: "개인정보 처리방침", es: "Política de privacidad", fr: "Politique de confidentialité",
	},
	"about_privacy_btn": {
		zh: "查看隐私政策", tw: "檢視隱私政策", en: "Privacy Policy", ja: "ポリシーを開く",
		de: "Datenschutz öffnen", ko: "방침 보기", es: "Ver política", fr: "Voir la politique",
	},
	"about_support_label": {
		zh: "技术支持与反馈", tw: "技術支援與回饋", en: "Support & Help", ja: "サポート・お問い合わせ",
		de: "Support & Hilfe", ko: "지원 및 도움말", es: "Soporte y ayuda", fr: "Assistance et aide",
	},
	"about_support_btn": {
		zh: "获取支持", tw: "取得支援", en: "Get Support", ja: "サポートを開く",
		de: "Support öffnen", ko: "지원 페이지", es: "Obtener soporte", fr: "Obtenir de l'aide",
	},
	"store_updates_title": {
		zh: "应用商店自动更新", tw: "應用程式商店自動更新", en: "Store-Managed Updates", ja: "ストアによる自動更新",
		de: "Updates über den Store", ko: "스토어 자동 업데이트", es: "Actualizaciones por la tienda", fr: "Mises à jour via le Store",
	},
	"store_updates_desc_mas": {
		zh: "此 Mac App Store 版本由 App Store 自动管理更新，无需应用内外部下载。",
		tw: "此 Mac App Store 版本由 App Store 自動管理更新，無需套用外部下載。",
		en: "Updates for this Mac App Store edition are delivered and verified automatically through the App Store.",
		ja: "この Mac App Store 版のアップデートは App Store 経由で自動的に配信・管理されます。",
		de: "Updates für diese Mac App Store-Version werden automatisch über den App Store bereitgestellt.",
		ko: "이 Mac App Store 버전의 업데이트는 App Store를 통해 자동으로 관리됩니다.",
		es: "Las actualizaciones de esta edición se gestionan automáticamente mediante el Mac App Store.",
		fr: "Les mises à jour de cette édition sont gérées automatiquement via le Mac App Store.",
	},
	"store_updates_desc_msstore": {
		zh: "此版本由 Microsoft Store 自动管理与签名更新，确保安全一致。",
		tw: "此版本由 Microsoft Store 自動管理與簽署更新，確保安全一致。",
		en: "Updates for this edition are managed and verified automatically through the Microsoft Store.",
		ja: "このエディションのアップデートは Microsoft Store により自動的に管理されます。",
		de: "Updates für diese Edition werden automatisch über den Microsoft Store verwaltet.",
		ko: "이 버전의 업데이트는 Microsoft Store에서 자동으로 관리됩니다.",
		es: "Las actualizaciones de esta edición se gestionan automáticamente mediante Microsoft Store.",
		fr: "Les mises à jour de cette édition sont gérées automatiquement par le Microsoft Store.",
	},
	"store_updates_open_msstore": {
		zh: "在 Microsoft Store 查看", tw: "在 Microsoft Store 檢視", en: "Open in Microsoft Store", ja: "Microsoft Store で開く",
		de: "Im Microsoft Store öffnen", ko: "Microsoft Store에서 열기", es: "Abrir en Microsoft Store", fr: "Ouvrir dans le Microsoft Store",
	},
	"ai_consent_title": {
		zh: "第三方 AI 数据共享授权确认", tw: "第三方 AI 資料共享授權確認",
		en: "Third-Party AI Data Sharing Consent", ja: "サードパーティ AI データ送信の同意",
		de: "Einwilligung zur Datenübertragung an Drittanbieter-KI", ko: "제3자 AI 데이터 공유 동의",
		es: "Consentimiento de envío a IA de terceros", fr: "Consentement de partage avec une IA tierce",
	},
	"ai_consent_provider_prefix": {
		zh: "目标服务商：", tw: "目標服務商：", en: "Provider: ", ja: "送信先プロバイダー：",
		de: "Anbieter: ", ko: "제공업체: ", es: "Proveedor: ", fr: "Fournisseur : ",
	},
	"ai_consent_data_prefix": {
		zh: "发送数据：", tw: "傳送資料：", en: "Data sent: ", ja: "送信データ：",
		de: "Übertragene Daten: ", ko: "전송 데이터: ", es: "Datos enviados: ", fr: "Données envoyées : ",
	},
	"ai_consent_data_screen": {
		zh: "已授权屏幕画面（隐私脱敏 JPEG）", tw: "已授權螢幕畫面（隱私脫敏 JPEG）",
		en: "Authorized screen captures (privacy-filtered JPEG)", ja: "許可された画面キャプチャ（保護フィルタ済み JPEG）",
		de: "Freigegebene Bildschirmaufnahmen (datenschutzgefiltertes JPEG)", ko: "허용된 화면 캡처(개인정보 보호 필터 적용 JPEG)",
		es: "Capturas de pantalla autorizadas (JPEG filtrado)", fr: "Captures d'écran autorisées (JPEG filtré)",
	},
	"ai_consent_data_audio": {
		zh: "可选语音音频", tw: "可選語音音訊", en: "Optional voice audio", ja: "任意の音声入力",
		de: "Optionales Mikrofon-Audio", ko: "선택적 음성 오디오", es: "Audio de voz opcional", fr: "Audio vocal facultatif",
	},
	"ai_consent_data_text": {
		zh: "文本提示词与上下文", tw: "文字提示詞與上下文", en: "Text prompts & context", ja: "テキスト指示と文脈",
		de: "Texteingaben & Kontext", ko: "텍스트 프롬프트 및 문맥", es: "Indicaciones de texto y contexto", fr: "Textes et contexte",
	},
	"ai_consent_scope_screen": {
		zh: "屏幕", tw: "螢幕", en: "Screen", ja: "画面",
		de: "Bildschirm", ko: "화면", es: "Pantalla", fr: "Écran",
	},
	"ai_consent_scope_audio": {
		zh: "语音", tw: "語音", en: "Audio", ja: "音声",
		de: "Audio", ko: "음성", es: "Audio", fr: "Audio",
	},
	"ai_consent_scope_text": {
		zh: "文本", tw: "文字", en: "Text", ja: "テキスト",
		de: "Text", ko: "텍스트", es: "Texto", fr: "Texte",
	},
	"ai_consent_body": {
		zh: "您即将使用自带 API Key 将上述数据从本机直接发送至所选第三方 AI 服务商。Dive Makeup 不设自有云端后台、不收集遥测，您可随时在「隐私与预算」中一键撤回授权；离线练习沙盒无需此授权。",
		tw: "您即將使用自備 API Key 將上述資料從本機直接傳送至所選第三方 AI 服務商。Dive Makeup 無自有雲端後台、不收集遙測，您可隨時於「隱私與預算」一鍵撤回授權；離線練習沙盒無需此授權。",
		en: "Your device will send the data above directly to the listed third-party AI provider(s) using your own API key. Dive Makeup runs no developer cloud telemetry. You can revoke consent anytime in Privacy & Budget; offline practice sandboxes require no consent.",
		ja: "ご自身の API キーを使い、上記データが端末から選択したサードパーティ AI へ直接送信されます。Dive Makeup 側のクラウド収集はありません。「プライバシーと予算」からいつでも同意を撤回できます。",
		de: "Ihr Gerät sendet die obigen Daten mit Ihrem eigenen API-Schlüssel direkt an die genannten Drittanbieter-KI-Dienste. Dive Makeup erfasst keine Telemetrie. Widerruf jederzeit unter Datenschutz & Budget; Offline-Sandboxes funktionieren ohne Zustimmung.",
		ko: "사용자 API 키를 사용하여 위 데이터가 기기에서 선택한 제3자 AI 제공업체로 직접 전송됩니다. Dive Makeup은 자체 원격 분석 서버를 운영하지 않으며, 개인정보 및 예산에서 언제든 동의를 철회할 수 있습니다.",
		es: "Tu dispositivo enviará estos datos directamente al proveedor de IA de terceros usando tu propia clave API. Dive Makeup no recopila telemetría y puedes revocar el consentimiento en Privacidad y Presupuesto; los entornos sin conexión no lo requieren.",
		fr: "Votre appareil enverra ces données directement au fournisseur d'IA tiers avec votre propre clé API. Dive Makeup ne collecte aucune télémétrie et vous pouvez révoquer votre consentement dans Confidentialité et Budget.",
	},
	"ai_consent_agree": {
		zh: "同意并继续", tw: "同意並繼續", en: "Agree & Continue", ja: "同意して続行",
		de: "Zustimmen & fortfahren", ko: "동의 및 계속", es: "Aceptar y continuar", fr: "Accepter et continuer",
	},
	"ai_consent_cancel": {
		zh: "暂不授权", tw: "暫不授權", en: "Cancel", ja: "キャンセル",
		de: "Abbrechen", ko: "취소", es: "Cancelar", fr: "Annuler",
	},
	"privacy_ai_consent_title": {
		zh: "第三方云端 AI 数据共享授权", tw: "第三方雲端 AI 資料共享授權",
		en: "Third-Party Cloud AI Data Sharing", ja: "サードパーティクラウド AI データ共有同意",
		de: "Drittanbieter-Cloud-KI-Einwilligungen", ko: "제3자 클라우드 AI 데이터 공유 동의",
		es: "Consentimientos de IA en la nube de terceros", fr: "Consentements IA cloud tiers",
	},
	"privacy_ai_consent_desc": {
		zh: "仅在您明确同意后，才会通过自带 API Key 向对应第三方 AI 发送屏幕画面或语音；本机回环模型（Ollama / LM Studio / oMLX / Lemonade）与离线沙盒不受影响。",
		tw: "僅在您明確同意後，才會透過自備 API Key 向對應第三方 AI 傳送螢幕畫面或語音；本機回環模型與離線沙盒不受影響。",
		en: "Screen captures and optional voice are sent to remote third-party AI providers only after explicit per-provider consent. Local loopback servers (Ollama, LM Studio, oMLX, Lemonade) and offline sandboxes stay on-device.",
		ja: "画面や音声は各プロバイダーごとに明示同意した場合のみ外部 AI へ送信されます。ローカルサーバー（Ollama / LM Studio / oMLX / Lemonade）およびオフライン環境は端末内で完結します。",
		de: "Bildschirmaufnahmen und Sprache werden erst nach ausdrücklicher Einwilligung je Anbieter gesendet. Lokale Loopback-Server (Ollama, LM Studio, oMLX, Lemonade) und Offline-Sandboxes bleiben lokal.",
		ko: "화면 캡처 및 음성은 제공업체별 명시적 동의 후에만 원격 제3자 AI로 전송됩니다. 로컬 서버(Ollama, LM Studio, oMLX, Lemonade)와 오프라인 샌드박스는 기기 내에서만 동작합니다.",
		es: "Las capturas y el audio solo se envían a proveedores externos tras tu consentimiento explícito. Los servidores locales (Ollama, LM Studio, oMLX, Lemonade) y los entornos sin conexión permanecen en tu dispositivo.",
		fr: "Les captures et l'audio ne sont envoyés aux IA tierces qu'après votre consentement explicite. Les serveurs locaux (Ollama, LM Studio, oMLX, Lemonade) et les bacs à sable hors ligne restent locaux.",
	},
	"privacy_ai_consent_none": {
		zh: "当前尚未授权任何云端第三方 AI 服务商。", tw: "目前尚未授權任何雲端第三方 AI 服務商。",
		en: "No third-party cloud AI providers are currently authorized.", ja: "現在許可されている外部クラウド AI はありません。",
		de: "Derzeit sind keine externen Cloud-KI-Anbieter autorisiert.", ko: "현재 승인된 제3자 클라우드 AI 제공업체가 없습니다.",
		es: "Actualmente no hay proveedores de IA en la nube autorizados.", fr: "Aucun fournisseur d'IA cloud tiers n'est actuellement autorisé.",
	},
	"privacy_ai_consent_authorized_prefix": {
		zh: "已授权服务商：", tw: "已授權服務商：", en: "Authorized: ", ja: "許可済み：",
		de: "Autorisiert: ", ko: "승인됨: ", es: "Autorizados: ", fr: "Autorisés : ",
	},
	"privacy_ai_consent_revoke_btn": {
		zh: "一键撤回第三方 AI 授权", tw: "一鍵撤回第三方 AI 授權",
		en: "Revoke Third-Party AI Consents", ja: "サードパーティ AI 同意をすべて撤回",
		de: "Drittanbieter-KI-Einwilligungen widerrufen", ko: "제3자 AI 동의 모두 철회",
		es: "Revocar consentimientos de IA de terceros", fr: "Révoquer les consentements IA tiers",
	},
	"privacy_ai_consent_revoked_msg": {
		zh: "已撤回全部第三方云端 AI 数据共享授权，并已停止云端传输。", tw: "已撤回全部第三方雲端 AI 資料共享授權，並已停止雲端傳輸。",
		en: "All third-party cloud AI consents have been revoked and cloud transmission stopped.",
		ja: "すべてのサードパーティ AI 同意を撤回し、クラウド送信を停止しました。",
		de: "Alle Einwilligungen für Drittanbieter-KI wurden widerrufen und die Übertragung gestoppt.",
		ko: "모든 제3자 클라우드 AI 동의가 철회되었고 클라우드 전송이 중지되었습니다.",
		es: "Se revocaron todos los consentimientos de IA de terceros y se detuvo la transmisión.",
		fr: "Tous les consentements IA tiers ont été révoqués et les envois cloud arrêtés.",
	},
	"local_store_guide_title": {
		zh: "商店版支持直连本机本地推理服务", tw: "商店版支援直連本機本地推理服務",
		en: "Store Edition — Connect Your Local Inference Server", ja: "ストア版：ローカル推論サーバーに直接接続",
		de: "Store-Edition — Lokalen Inferenzserver verbinden", ko: "스토어 에디션 — 로컬 추론 서버 연결",
		es: "Edición Tienda — Conecta tu servidor de inferencia local", fr: "Édition Store — Connectez votre serveur d'inférence local",
	},
	"local_store_guide_desc": {
		zh: "遵循应用商店安全政策，本版本已禁用在线下载外部可执行引擎。请直接切换至上方 Ollama、LM Studio、oMLX 或 Lemonade，通过本机 127.0.0.1 无缝连接您已安装的本地视觉模型。",
		tw: "遵循應用程式商店安全政策，本版本已停用線上線下外部可執行引擎下載。請直接切換至上方 Ollama、LM Studio、oMLX 或 Lemonade 連接本機 127.0.0.1 本地模型。",
		en: "Per app store security policy, online downloading of external runtime binaries is disabled in this edition. Switch to Ollama, LM Studio, oMLX, or Lemonade above to connect directly to your local models over 127.0.0.1.",
		ja: "アプリストアのポリシーに準拠し、外部実行バイナリのオンライン取得は無効化されています。上の Ollama・LM Studio・oMLX・Lemonade から本機 127.0.0.1 のローカルモデルに直接接続できます。",
		de: "Gemäß Store-Richtlinien ist der Download externer Runtime-Binärdateien deaktiviert. Nutze oben Ollama, LM Studio, oMLX oder Lemonade für lokale Modelle über 127.0.0.1.",
		ko: "앱 스토어 보안 정책에 따라 외부 실행 바이너리 다운로드는 비활성화되었습니다. 위에서 Ollama, LM Studio, oMLX 또는 Lemonade를 선택해 127.0.0.1 로컬 모델에 바로 연결하세요.",
		es: "Por políticas de la tienda, la descarga de binarios externos está deshabilitada. Usa Ollama, LM Studio, oMLX o Lemonade arriba para conectar modelos locales vía 127.0.0.1.",
		fr: "Conformément aux règles du Store, le téléchargement de binaires externes est désactivé. Utilisez Ollama, LM Studio, oMLX ou Lemonade ci-dessus via 127.0.0.1.",
	},
	"local_err_store_disabled": {
		zh: "商店版已禁用在线下载外部引擎二进制；请连接本机 Ollama / LM Studio / oMLX / Lemonade。",
		tw: "商店版已停用線上外部引擎二進位檔下載；請連接本機 Ollama / LM Studio / oMLX / Lemonade。",
		en: "External runtime binary downloads are disabled in store builds. Connect local Ollama, LM Studio, oMLX, or Lemonade instead.",
		ja: "ストア版では外部エンジンバイナリのダウンロードは無効です。Ollama・LM Studio・oMLX・Lemonade に接続してください。",
		de: "Der Download externer Runtime-Binärdateien ist in Store-Builds deaktiviert. Bitte Ollama, LM Studio, oMLX oder Lemonade verbinden.",
		ko: "스토어 빌드에서는 외부 런타임 바이너리 다운로드가 비활성화됩니다. Ollama, LM Studio, oMLX 또는 Lemonade에 연결하세요.",
		es: "La descarga de binarios externos está deshabilitada en versiones de tienda. Conecta Ollama, LM Studio, oMLX o Lemonade.",
		fr: "Le téléchargement de binaires externes est désactivé sur le Store. Connectez Ollama, LM Studio, oMLX ou Lemonade.",
	},
	"tcc_save_quit_reopen": {
		zh: "保存并退出（请手动重新打开）", tw: "儲存並結束（請手動重新開啟）",
		en: "Save & Quit — Please reopen Dive Makeup", ja: "保存して終了（再度開いてください）",
		de: "Speichern & Beenden — Bitte neu öffnen", ko: "저장 후 종료 — 앱을 다시 열어 주세요",
		es: "Guardar y salir — Vuelve a abrir Dive Makeup", fr: "Enregistrer et quitter — Rouvrez Dive Makeup",
	},
}

func storeLabel(lang Language, key string) string {
	if e, ok := storeDict[key]; ok {
		return e.pick(lang)
	}
	return key
}
