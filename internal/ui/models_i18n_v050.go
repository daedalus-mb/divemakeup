package ui

// Full 8-language localization table for the v0.5.0 Master-Detail Models & Keys experience,
// Built-in Local Engine manager, Privacy Stealth toggle, and unsaved draft warnings.
// Strictly audited by TestNoCJKLeakInNonZHLocales so non-Chinese locales never leak CJK characters.

type locale8 struct {
	zh, tw, en, ja, de, ko, es, fr string
}

func (l locale8) pick(lang Language) string {
	switch lang {
	case LangZH:
		return l.zh
	case LangZHTW:
		return l.tw
	case LangJA:
		return l.ja
	case LangDE:
		return l.de
	case LangKO:
		return l.ko
	case LangES:
		return l.es
	case LangFR:
		return l.fr
	default:
		return l.en
	}
}

var v050Dict = map[string]locale8{
	"models_subtitle": {
		zh: "只需配置 1 个「必填」主模型即可使用；其余均为可选增强体验",
		tw: "只需設定 1 個「必填」主模型即可使用；其餘均為可選增強體驗",
		en: "Configure just 1 Required primary model to start; all others are optional enhancements",
		ja: "「必須」のメインモデルを1つ設定するだけで開始できます。その他は任意の拡張機能です",
		de: "Konfiguriere nur 1 erforderliches Primärmodell zum Start; alle weiteren sind optional",
		ko: "'필수' 기본 모델 1개만 설정하면 바로 시작할 수 있으며 나머지는 선택 확장 기능입니다",
		es: "Configura solo 1 modelo principal obligatorio para empezar; el resto son mejoras opcionales",
		fr: "Configurez un seul modèle principal requis pour commencer ; les autres sont des options",
	},
	"free_guide_btn": {
		zh: "免费模型清单 ↗", tw: "免費模型清單 ↗", en: "Free Models Guide ↗", ja: "無料モデル一覧 ↗",
		de: "Gratis-Modelle ↗", ko: "무료 모델 안내 ↗", es: "Modelos gratis ↗", fr: "Modèles gratuits ↗",
	},
	"sec_required": {
		zh: "必填 · 开始使用", tw: "必填 · 開始使用", en: "REQUIRED", ja: "必須 · 基本設定",
		de: "ERFORDERLICH", ko: "필수 · 시작하기", es: "OBLIGATORIO", fr: "REQUIS",
	},
	"sec_optional": {
		zh: "可选 · 增强体验", tw: "可選 · 增強體驗", en: "OPTIONAL ENHANCEMENTS", ja: "任意 · 体験を強化",
		de: "OPTIONALE ERWEITERUNGEN", ko: "선택 · 경험 향상", es: "MEJORAS OPCIONALES", fr: "OPTIONS AVANCÉES",
	},
	"sec_engine_keys": {
		zh: "本地引擎与密钥", tw: "本機引擎與金鑰", en: "LOCAL & KEYS", ja: "ローカル＆キー",
		de: "LOKAL & SCHLÜSSEL", ko: "로컬 엔진 및 키", es: "LOCAL Y CLAVES", fr: "LOCAL ET CLÉS",
	},
	"badge_required": {
		zh: "必填", tw: "必填", en: "Required", ja: "必須",
		de: "Erforderlich", ko: "필수", es: "Obligatorio", fr: "Requis",
	},
	"badge_optional": {
		zh: "可选增强", tw: "可選增強", en: "Optional", ja: "任意",
		de: "Optional", ko: "선택", es: "Opcional", fr: "Optionnel",
	},
	"badge_free": {
		zh: "免费额度", tw: "免費額度", en: "Free Tier", ja: "無料枠",
		de: "Gratis", ko: "무료 할당", es: "Gratis", fr: "Gratuit",
	},
	"rail_primary": {
		zh: "主交互模型", tw: "主互動模型", en: "Primary Model", ja: "メイン対話モデル",
		de: "Primärmodell", ko: "기본 대화 모델", es: "Modelo principal", fr: "Modèle principal",
	},
	"rail_decision": {
		zh: "快速决策路由 (L1)", tw: "快速決策路由 (L1)", en: "Decision (L1)", ja: "高速判定 (L1)",
		de: "Entscheidung (L1)", ko: "빠른 결정 (L1)", es: "Decisión (L1)", fr: "Décision (L1)",
	},
	"rail_planner": {
		zh: "复杂任务规划 (L3)", tw: "複雜任務規劃 (L3)", en: "Planner (L3)", ja: "タスク計画 (L3)",
		de: "Planer (L3)", ko: "작업 계획 (L3)", es: "Planificador (L3)", fr: "Planificateur (L3)",
	},
	"rail_grounding": {
		zh: "视觉元素定位 (L2)", tw: "視覺元素定位 (L2)", en: "Grounding (L2)", ja: "視覚特定 (L2)",
		de: "Ortung (L2)", ko: "시각 위치 (L2)", es: "Ubicación (L2)", fr: "Repérage (L2)",
	},
	"rail_speech": {
		zh: "独立语音 STT/TTS", tw: "獨立語音 STT/TTS", en: "Speech STT/TTS", ja: "独立音声 STT/TTS",
		de: "Sprache STT/TTS", ko: "독립 음성 STT/TTS", es: "Voz STT/TTS", fr: "Voix STT/TTS",
	},
	"rail_local_engine": {
		zh: "本地引擎", tw: "本機引擎", en: "Local Engine", ja: "ローカルエンジン",
		de: "Lokale Engine", ko: "로컬 엔진", es: "Motor local", fr: "Moteur local",
	},
	"rail_key_vault": {
		zh: "服务商密钥库", tw: "服務商金鑰庫", en: "API Key Vault", ja: "API キー管理",
		de: "API-Schlüsseltresor", ko: "API 키 보관함", es: "Bóveda de claves", fr: "Coffre de clés API",
	},
	"rail_key_vault_sub": {
		zh: "集中管理与跨角色复用", tw: "集中管理與跨角色複用", en: "Centralized & auto-reused", ja: "一元管理と自動再利用",
		de: "Zentral & wiederverwendet", ko: "중앙 관리 및 자동 재사용", es: "Centralizado y reutilizable", fr: "Centralisé et réutilisé",
	},
	"primary_desc": {
		zh: "负责看屏、对话与教学引导（必填）；支持官方实时语音、自定义端点或本地引擎。",
		tw: "負責看屏、對話與教學引導（必填）；支援官方即時語音、自訂端點或本機引擎。",
		en: "Required core model for screen sight, voice, and guidance. Supports realtime APIs, custom endpoints, or local engines.",
		ja: "画面認識・会話・ガイドを担う必須モデル。リアルタイムAPI、カスタムAPI、ローカルエンジンに対応。",
		de: "Erforderliches Kernmodell für Bildschirm, Sprache und Anleitung (Echtzeit, Custom-API oder Lokal).",
		ko: "화면 인식·대화·안내를 담당하는 필수 핵심 모델입니다. 실시간 API, 커스텀, 로컬 엔진을 지원합니다.",
		es: "Modelo principal obligatorio para pantalla, voz y guía (tiempo real, API personalizada o motor local).",
		fr: "Modèle principal requis pour l'écran, la voix et le guidage (temps réel, API personnalisée ou moteur local).",
	},
	"decision_desc": {
		zh: "敏感窗口始终由本地规则 <1ms 硬拦截；按需开启 L1 提升意图与完成判断。",
		tw: "敏感視窗始終由本機規則 <1ms 硬攔截；按需開啟 L1 提升意圖與完成判斷。",
		en: "Sensitive windows are always hard-blocked locally (<1 ms). Enable L1 for smarter intent checks.",
		ja: "機密画面は常にローカル規則が <1ms で遮断。L1 で意図・完了判定を強化できます。",
		de: "Sensible Fenster werden immer lokal (<1 ms) blockiert. L1 verbessert Absichtsprüfungen.",
		ko: "민감한 창은 항상 로컬 규칙이 <1ms로 차단하며, L1을 켜면 의도 판단이 더 정확해집니다.",
		es: "Las ventanas sensibles siempre se bloquean localmente (<1 ms). Activa L1 para validar intención.",
		fr: "Les fenêtres sensibles sont toujours bloquées localement (<1 ms). L1 affine l'intention.",
	},
	"planner_desc": {
		zh: "启用独立推理模型拆解多步骤复杂任务。",
		tw: "啟用獨立推理模型拆解多步驟複雜任務。",
		en: "Pair a dedicated reasoning model to break down complex multi-step tasks.",
		ja: "独立した推論モデルで複数ステップの複雑なタスクを分解します。",
		de: "Nutze ein dediziertes Planungsmodell für komplexe Mehrschritt-Aufgaben.",
		ko: "별도 추론 모델로 복잡한 다단계 작업을 분해합니다.",
		es: "Usa un modelo de razonamiento para dividir tareas complejas en pasos.",
		fr: "Associez un modèle de raisonnement pour décomposer les tâches complexes.",
	},
	"grounding_desc": {
		zh: "常规界面默认由系统辅助功能树零费用定位；仅画布或自绘界面需开启视觉模型。",
		tw: "常規介面預設由系統輔助功能樹零費用定位；僅畫布或自繪介面需開啟視覺模型。",
		en: "Standard UIs use the free OS Accessibility tree; enable a vision model only for custom canvases.",
		ja: "標準UIはOSアクセシビリティで無料特定。独自描画やキャンバス画面のみ視覚モデルを使用します。",
		de: "Standard-UIs nutzen kostenlos OS-Barrierefreiheit; ein Vision-Modell wird nur für eigene Canvas-UIs benötigt.",
		ko: "일반 UI는 OS 접근성 트리로 무료 탐색하며 캔버스·자체 렌더링 화면에서만 시각 모델을 켜세요.",
		es: "Las apps estándar usan accesibilidad gratis; activa un modelo visual solo para lienzos propios.",
		fr: "Les apps standard utilisent l'accessibilité gratuitement ; activez un modèle visuel pour les canevas.",
	},
	"speech_desc": {
		zh: "官方实时模型已内置语音；仅自定义文本或本地模型需要独立语音。",
		tw: "官方即時模型已內建語音；僅自訂文字或本機模型需要獨立語音。",
		en: "Realtime providers include native voice; enable standalone speech only for text or local models.",
		ja: "公式リアルタイムモデルは音声内蔵。テキスト・ローカルモデル使用時のみ有効化します。",
		de: "Echtzeit-Anbieter enthalten Sprache; nur für reine Text- oder lokale Modelle aktivieren.",
		ko: "실시간 모델은 음성이 내장되어 있으며 텍스트·로컬 모델 사용 시에만 켜세요.",
		es: "Los modelos en tiempo real ya tienen voz; actívalo solo para modelos de texto o locales.",
		fr: "Les modèles temps réel incluent la voix ; à activer uniquement pour les modèles texte ou locaux.",
	},
	"strategy_local_first_title": {
		zh: "本地优先", tw: "本機優先", en: "Local-First", ja: "ローカル優先",
		de: "Lokal zuerst", ko: "로컬 우선", es: "Local primero", fr: "Local d'abord",
	},
	"strategy_local_first_tag": {
		zh: "推荐 · <1ms", tw: "推薦 · <1ms", en: "Recommended · <1ms", ja: "推奨 · <1ms",
		de: "Empfohlen · <1ms", ko: "추천 · <1ms", es: "Recomendado · <1ms", fr: "Recommandé · <1ms",
	},
	"strategy_local_first_desc": {
		zh: "常规检查由本地规则 0 费用秒答；仅语义不确定时调用 L1（省约 80% 费用）。",
		tw: "常規檢查由本機規則 0 費用秒答；僅語意不確定時呼叫 L1（省約 80% 費用）。",
		en: "Local rules answer routine checks at $0 (<1 ms); calls L1 only when semantic intent is uncertain.",
		ja: "定型判定はローカル規則が無料即答。意味判断が必要な場合のみ L1 を呼び出します。",
		de: "Lokale Regeln antworten kostenlos in <1 ms; L1 nur bei semantischer Unsicherheit.",
		ko: "일반 검사는 로컬 규칙이 무료 즉시 처리하고 의미 판단 시에만 L1을 호출합니다.",
		es: "Las reglas locales responden gratis en <1 ms; solo llama a L1 si hay duda semántica.",
		fr: "Les règles locales répondent gratuitement (<1 ms) ; L1 uniquement en cas d'ambiguïté.",
	},
	"strategy_hybrid_title": {
		zh: "混合智能", tw: "混合智慧", en: "Hybrid Smart", ja: "ハイブリッド",
		de: "Hybrid-Smart", ko: "하이브리드", es: "Híbrido", fr: "Hybride",
	},
	"strategy_hybrid_tag": {
		zh: "L0+L1 双校", tw: "L0+L1 雙校", en: "L0+L1 Dual", ja: "L0+L1 高精度",
		de: "L0+L1 Präzise", ko: "L0+L1 이중", es: "L0+L1 Doble", fr: "L0+L1 Double",
	},
	"strategy_hybrid_desc": {
		zh: "本地拦截敏感窗口后，常规画面也经 L1 复核（带 5s 缓存），准确率更高。",
		tw: "本機攔截敏感視窗後，常規畫面也經 L1 覆核（帶 5s 快取），準確率更高。",
		en: "After local privacy blocking, routine screens get a fast L1 second check (5s cache) for higher accuracy.",
		ja: "プライバシー遮断後、通常画面も L1 が5秒キャッシュ付きで二次確認し精度を高めます。",
		de: "Nach lokalem Datenschutz-Block prüft L1 zusätzlich semantisch (5s-Cache) für höhere Genauigkeit.",
		ko: "개인정보 차단 후 일반 화면도 L1이 5초 캐시로 이중 검증해 정확도를 높입니다.",
		es: "Tras el bloqueo de privacidad, L1 verifica semánticamente (caché 5 s) con mayor precisión.",
		fr: "Après blocage de confidentialité, L1 effectue une double vérification (cache 5 s).",
	},
	"save_key_now": {
		zh: "立即存密钥", tw: "立即存金鑰", en: "Save Key Now", ja: "今すぐ保存",
		de: "Schlüssel speichern", ko: "키 즉시 저장", es: "Guardar clave", fr: "Enregistrer la clé",
	},
	"refresh_keychain": {
		zh: "重新检查钥匙串", tw: "重新檢查鑰匙圈", en: "Re-check Keychain", ja: "キーチェーン再確認",
		de: "Schlüsselbund prüfen", ko: "키체인 다시 확인", es: "Revisar llavero", fr: "Vérifier le trousseau",
	},
	"saved_in_keychain": {
		zh: "✓ 已安全存入系统钥匙串", tw: "✓ 已安全存入系統鑰匙圈", en: "✓ Saved in OS Keychain", ja: "✓ OSキーチェーンに保存済み",
		de: "✓ Im Schlüsselbund gespeichert", ko: "✓ OS 키체인에 저장됨", es: "✓ Guardada en el llavero", fr: "✓ Enregistrée dans le trousseau",
	},
	"reusing_key_banner": {
		zh: "✓ 自动复用已保存密钥：", tw: "✓ 自動複用已儲存金鑰：", en: "✓ Auto-reusing saved key: ", ja: "✓ 保存済みキーを自動再利用：",
		de: "✓ Gespeicherter Schlüssel wiederverwendet: ", ko: "✓ 저장된 키 자동 재사용: ", es: "✓ Reutilizando clave guardada: ", fr: "✓ Clé enregistrée réutilisée : ",
	},
	"keychain_locked_warn": {
		zh: "⚠ 系统钥匙串暂不可访问，请解锁系统凭据库后点击「重新检查钥匙串」或重新保存",
		tw: "⚠ 系統鑰匙圈暫不可存取，請解鎖系統憑證庫後點擊「重新檢查鑰匙圈」或重新儲存",
		en: "⚠ OS Keychain temporarily unavailable. Unlock your credential store and click Re-check Keychain.",
		ja: "⚠ OSキーチェーンにアクセスできません。ロック解除後に再確認してください。",
		de: "⚠ OS-Schlüsselbund nicht erreichbar. Entsperre ihn und prüfe erneut.",
		ko: "⚠ OS 키체인에 접근할 수 없습니다. 잠금 해제 후 다시 확인하세요.",
		es: "⚠ El llavero del sistema no está disponible. Desbloquéalo y vuelve a comprobar.",
		fr: "⚠ Trousseau système inaccessible. Déverrouillez-le puis vérifiez à nouveau.",
	},
	"unsaved_key_draft_hint": {
		zh: "⚠ 检测到未保存的 API 密钥输入：请点击「立即存密钥」或右下角「保存更改」，关闭窗口会清空草稿。",
		tw: "⚠ 偵測到未儲存的 API 金鑰輸入：請點擊「立即存金鑰」或右下角「儲存變更」，關閉視窗會清空草稿。",
		en: "⚠ Unsaved API key draft: click Save Key Now or Save Changes before closing.",
		ja: "⚠ 未保存のAPIキーがあります。閉じる前に「今すぐ保存」または「変更を保存」を押してください。",
		de: "⚠ Ungespeicherter API-Schlüssel: Klicke vor dem Schließen auf Speichern.",
		ko: "⚠ 저장되지 않은 API 키가 있습니다. 닫기 전에 '키 즉시 저장' 또는 '변경 사항 저장'을 클릭하세요.",
		es: "⚠ Clave API sin guardar: haz clic en Guardar clave o Guardar cambios antes de cerrar.",
		fr: "⚠ Clé API non enregistrée : cliquez sur Enregistrer avant de fermer.",
	},
	"custom_model_id_hint": {
		zh: "支持自由填写任意自定义模型 ID", tw: "支援自由填寫任意自訂模型 ID", en: "Enter any custom model ID", ja: "任意のカスタムモデルIDを入力可能",
		de: "Beliebige Modell-ID eingeben", ko: "원하는 커스텀 모델 ID 입력 가능", es: "Escribe cualquier ID de modelo", fr: "Saisissez n'importe quel ID de modèle",
	},
	"quick_presets_hint": {
		zh: "快捷预设（点选自动回填，下方模型 ID 与地址仍可随时自定义）",
		tw: "快捷預設（點選自動回填，下方模型 ID 與位址仍可隨時自訂）",
		en: "Quick presets (fills below; you can still customize Model ID & Base URL freely)",
		ja: "クイックプリセット（選択後もモデルIDとURLを自由に編集可能）",
		de: "Schnellvorlagen (Modell-ID & Basis-URL bleiben frei anpassbar)",
		ko: "빠른 프리셋 (선택 후에도 모델 ID와 주소를 자유롭게 수정 가능)",
		es: "Ajustes rápidos (puedes editar el ID de modelo y la URL libremente)",
		fr: "Préréglages rapides (ID de modèle et URL restent modifiables)",
	},
	"decision_presets_label": {
		zh: "决策模型预设（12+ 含免费额度与本地）", tw: "決策模型預設（12+ 含免費額度與本機）",
		en: "Decision Presets (12+ incl. Free & Local)", ja: "判定モデル（無料枠・ローカル含む12種以上）",
		de: "Entscheidungsmodelle (12+ inkl. Gratis & Lokal)", ko: "결정 모델 프리셋 (무료·로컬 포함 12종+)",
		es: "Modelos de decisión (12+ gratis y locales)", fr: "Modèles de décision (12+ gratuits et locaux)",
	},
	"stealth_title": {
		zh: "防截屏隐身模式（共享屏幕时尽力隐藏 Dive 窗口）",
		tw: "防截圖隱身模式（共享螢幕時盡力隱藏 Dive 視窗）",
		en: "Stealth mode (best-effort hide Dive windows during screen sharing)",
		ja: "ステルスモード（画面共有時に Dive ウィンドウを可能な限り隠す）",
		de: "Stealth-Modus (Dive-Fenster bei Bildschirmfreigabe bestmöglich verbergen)",
		ko: "스텔스 모드(화면 공유 시 Dive 창 숨기기 시도)",
		es: "Modo sigilo (ocultar ventanas de Dive al compartir pantalla)",
		fr: "Mode discret (masquer au mieux les fenêtres Dive lors d'un partage)",
	},
	"stealth_desc": {
		zh: "默认关闭以便自由截图（Dive 自身采集已自动排除本软件窗口）。在 Zoom/腾讯会议等第三方共享屏幕时建议开启（尽力隐藏；高危审批窗始终强制防截屏）。",
		tw: "預設關閉以便自由截圖（Dive 自身擷取已自動排除本軟體視窗）。在第三方會議共享螢幕時建議開啟（盡力隱藏；高危審批視窗始終強制防截圖）。",
		en: "Off by default so OS screenshots work normally (Dive's own capture already excludes Dive windows). Best-effort protection recommended during Zoom/Teams sharing; high-risk approval dialogs always stay protected.",
		ja: "既定オフのため OS 標準のスクショが使えます（Dive 自身の取得は既に除外済み）。Zoom 等の画面共有時にオン推奨（ベストエフォート；高リスク承認窓は常に保護）。",
		de: "Standardmäßig aus für eigene Screenshots (Dive schließt eigene Fenster bereits aus). Best-Effort-Schutz für Zoom/Teams-Freigaben; Sicherheitsabfragen bleiben immer geschützt.",
		ko: "기본 꺼짐 상태라 평소처럼 스크린샷이 가능합니다(Dive 자체 캡처는 이미 제외). Zoom/Teams 공유 시 켜는 것을 권장하며 승인 창은 항상 보호됩니다.",
		es: "Desactivado por defecto para permitir capturas (la captura interna de Dive ya las excluye). Recomendado al compartir en Zoom/Teams; las aprobaciones siempre están protegidas.",
		fr: "Désactivé par défaut pour autoriser les captures (la capture interne de Dive exclut déjà ses fenêtres). Recommandé pour Zoom/Teams ; les approbations restent toujours protégées.",
	},
	"vendor_deepseek": {
		zh: "DeepSeek（官方 V4.1）", tw: "DeepSeek（官方 V4.1）", en: "DeepSeek (Official V4.1)", ja: "DeepSeek（公式 V4.1）",
		de: "DeepSeek (Offiziell V4.1)", ko: "DeepSeek (공식 V4.1)", es: "DeepSeek (Oficial V4.1)", fr: "DeepSeek (Officiel V4.1)",
	},
	"roles_deepseek": {
		zh: "主模型 · 快速决策 · 复杂规划（deepseek-flash / deepseek-v4-pro）",
		tw: "主模型 · 快速決策 · 複雜規劃（deepseek-flash / deepseek-v4-pro）",
		en: "Primary · Decision · Planner (deepseek-flash / deepseek-v4-pro)",
		ja: "メイン・判定・計画（deepseek-flash / deepseek-v4-pro）",
		de: "Primär · Entscheidung · Planer (deepseek-flash / deepseek-v4-pro)",
		ko: "기본 · 결정 · 계획 (deepseek-flash / deepseek-v4-pro)",
		es: "Principal · Decisión · Plan (deepseek-flash / deepseek-v4-pro)",
		fr: "Principal · Décision · Plan (deepseek-flash / deepseek-v4-pro)",
	},
	"vendor_anthropic": {
		zh: "Anthropic Claude", tw: "Anthropic Claude", en: "Anthropic Claude", ja: "Anthropic Claude",
		de: "Anthropic Claude", ko: "Anthropic Claude", es: "Anthropic Claude", fr: "Anthropic Claude",
	},
	"roles_anthropic": {
		zh: "主模型 · 复杂规划（claude-sonnet-5-5 / opus-5-5）",
		tw: "主模型 · 複雜規劃（claude-sonnet-5-5 / opus-5-5）",
		en: "Primary · Planner (claude-sonnet-5-5 / opus-5-5)",
		ja: "メイン・計画（claude-sonnet-5-5 / opus-5-5）",
		de: "Primär · Planer (claude-sonnet-5-5 / opus-5-5)",
		ko: "기본 · 계획 (claude-sonnet-5-5 / opus-5-5)",
		es: "Principal · Planificador (claude-sonnet-5-5 / opus-5-5)",
		fr: "Principal · Planificateur (claude-sonnet-5-5 / opus-5-5)",
	},
	"vendor_openrouter": {
		zh: "OpenRouter（含免费模型与 Jev）", tw: "OpenRouter（含免費模型與 Jev）", en: "OpenRouter (Free models & Jev)", ja: "OpenRouter（無料枠＆Jev）",
		de: "OpenRouter (Gratis & Jev)", ko: "OpenRouter (무료 모델 및 Jev)", es: "OpenRouter (Gratis y Jev)", fr: "OpenRouter (Gratuits et Jev)",
	},
	"roles_openrouter": {
		zh: "主模型 · Jev 快速决策 · 复杂规划", tw: "主模型 · Jev 快速決策 · 複雜規劃",
		en: "Primary · Jev Decision · Planner", ja: "メイン・Jev判定・計画",
		de: "Primär · Jev-Entscheidung · Planer", ko: "기본 · Jev 결정 · 계획",
		es: "Principal · Decisión Jev · Plan", fr: "Principal · Décision Jev · Plan",
	},
	"vendor_groq": {
		zh: "Groq（免费超低延迟 / Whisper）", tw: "Groq（免費超低延遲 / Whisper）", en: "Groq (Free fast LPU / Whisper)", ja: "Groq（無料高速 / Whisper）",
		de: "Groq (Gratis LPU / Whisper)", ko: "Groq (무료 초저지연 / Whisper)", es: "Groq (Gratis / Whisper)", fr: "Groq (Gratuit / Whisper)",
	},
	"roles_groq": {
		zh: "快速决策 · 独立语音转写 STT", tw: "快速決策 · 獨立語音轉寫 STT",
		en: "Fast Decision · Standalone Whisper STT", ja: "高速判定・音声認識 Whisper STT",
		de: "Schnellentscheidung · Whisper STT", ko: "빠른 결정 · 독립 Whisper STT",
		es: "Decisión rápida · Whisper STT", fr: "Décision rapide · Whisper STT",
	},
	"vendor_siliconflow": {
		zh: "硅基流动 SiliconFlow（免费开源模型）", tw: "矽基流動 SiliconFlow（免費開源模型）",
		en: "SiliconFlow (Free OSS models)", ja: "SiliconFlow（無料OSSモデル）",
		de: "SiliconFlow (Gratis OSS-Modelle)", ko: "SiliconFlow (무료 오픈소스 모델)",
		es: "SiliconFlow (Modelos OSS gratis)", fr: "SiliconFlow (Modèles OSS gratuits)",
	},
	"roles_siliconflow": {
		zh: "主视觉模型 · 快速决策 · 复杂规划", tw: "主視覺模型 · 快速決策 · 複雜規劃",
		en: "Vision Primary · Decision · Planner", ja: "視覚メイン・判定・計画",
		de: "Vision · Entscheidung · Planer", ko: "시각 기본 · 결정 · 계획",
		es: "Visión · Decisión · Planificador", fr: "Vision · Décision · Planificateur",
	},
	"local_title": {
		zh: "Dive 内置本地推理引擎（受控 llama-server · MIT）",
		tw: "Dive 內建本機推理引擎（受控 llama-server · MIT）",
		en: "Dive Built-in Local Engine (Managed llama-server · MIT)",
		ja: "Dive 内蔵ローカル推論エンジン（管理型 llama-server · MIT）",
		de: "Dive Lokale Engine (Verwalteter llama-server · MIT)",
		ko: "Dive 내장 로컬 추론 엔진 (관리형 llama-server · MIT)",
		es: "Motor local integrado de Dive (llama-server gestionado · MIT)",
		fr: "Moteur local intégré Dive (llama-server géré · MIT)",
	},
	"local_desc": {
		zh: "无需手动安装 Ollama：独立本地子进程运行（仅监听 127.0.0.1），支持视觉看屏与完全离线使用；同时自动发现本机 Ollama / LM Studio。",
		tw: "無需手動安裝 Ollama：獨立本機子程序執行（僅監聽 127.0.0.1），支援視覺看屏與完全離線使用；同時自動發現本機 Ollama / LM Studio。",
		en: "No external install needed: runs an isolated loopback-only (127.0.0.1) vision server offline, plus auto-discovers local Ollama & LM Studio.",
		ja: "Ollama の手動導入不要。127.0.0.1 限定の独立子プロセスでオフライン視覚推論を実行し、既存の Ollama / LM Studio も自動検出します。",
		de: "Ohne externe Installation: isolierter Loopback-Server (127.0.0.1) für Offline-Vision plus automatische Ollama/LM-Studio-Erkennung.",
		ko: "Ollama 설치 없이 127.0.0.1 전용 격리 프로세스로 오프라인 시각 추론을 실행하며, 로컬 Ollama / LM Studio도 자동 감지합니다.",
		es: "Sin instalar nada externo: ejecuta un servidor visual aislado en 127.0.0.1 sin conexión y detecta Ollama / LM Studio.",
		fr: "Sans installation externe : serveur visuel isolé sur 127.0.0.1 hors ligne, avec détection auto d'Ollama et LM Studio.",
	},
	"local_flavor_thin": {
		zh: "Thin 轻量包 · 按需下载", tw: "Thin 輕量包 · 按需下載", en: "Thin Package · On-Demand", ja: "Thin 軽量版・オンデマンド",
		de: "Thin-Paket · Bei Bedarf", ko: "Thin 경량 패키지 · 필요 시 다운로드", es: "Paquete Thin · Bajo demanda", fr: "Pack Thin · À la demande",
	},
	"local_flavor_bundled": {
		zh: "预置模型包 · 离线开箱即用", tw: "預置模型包 · 離線開箱即用", en: "Bundled Pack · Offline Ready", ja: "モデル同梱版・オフライン対応",
		de: "Bundled-Paket · Offline bereit", ko: "사전 탑재 패키지 · 오프라인 즉시 사용", es: "Paquete completo · Listo sin red", fr: "Pack complet · Prêt hors ligne",
	},
	"local_running": {
		zh: "● 运行中", tw: "● 執行中", en: "● Running", ja: "● 実行中",
		de: "● Läuft", ko: "● 실행 중", es: "● En ejecución", fr: "● En cours",
	},
	"local_stopped": {
		zh: "已停止", tw: "已停止", en: "Stopped", ja: "停止済み",
		de: "Gestoppt", ko: "중지됨", es: "Detenido", fr: "Arrêté",
	},
	"local_start_btn": {
		zh: "启动内置引擎", tw: "啟動內建引擎", en: "Start Local Engine", ja: "ローカルエンジン起動",
		de: "Engine starten", ko: "로컬 엔진 시작", es: "Iniciar motor local", fr: "Démarrer le moteur",
	},
	"local_stop_btn": {
		zh: "停止引擎", tw: "停止引擎", en: "Stop Engine", ja: "エンジン停止",
		de: "Engine stoppen", ko: "엔진 중지", es: "Detener motor", fr: "Arrêter le moteur",
	},
	"local_use_primary": {
		zh: "设为默认主模型", tw: "設為預設主模型", en: "Use as Primary Model", ja: "メインモデルに設定",
		de: "Als Primärmodell nutzen", ko: "기본 모델로 사용", es: "Usar como principal", fr: "Définir comme principal",
	},
	"local_download_btn": {
		zh: "一键下载", tw: "一鍵下載", en: "Download", ja: "ダウンロード",
		de: "Herunterladen", ko: "다운로드", es: "Descargar", fr: "Télécharger",
	},
	"local_downloaded": {
		zh: "已下载", tw: "已下載", en: "Downloaded", ja: "取得済み",
		de: "Heruntergeladen", ko: "다운로드됨", es: "Descargado", fr: "Téléchargé",
	},
	"local_mirror_toggle": {
		zh: "使用国内镜像加速 (hf-mirror.com)", tw: "使用鏡像加速 (hf-mirror.com)", en: "Use HF Mirror (hf-mirror.com)",
		ja: "HFミラーを使用 (hf-mirror.com)", de: "HF-Mirror nutzen (hf-mirror.com)",
		ko: "HF 미러 사용 (hf-mirror.com)", es: "Usar espejo HF (hf-mirror.com)", fr: "Utiliser le miroir HF (hf-mirror.com)",
	},
	"local_detect_btn": {
		zh: "刷新检测", tw: "重新整理偵測", en: "Detect", ja: "再検出",
		de: "Prüfen", ko: "다시 감지", es: "Detectar", fr: "Détecter",
	},
	"local_use_ollama": {
		zh: "一键接入 Ollama", tw: "一鍵接入 Ollama", en: "Connect Ollama", ja: "Ollama に接続",
		de: "Ollama verbinden", ko: "Ollama 연결", es: "Conectar Ollama", fr: "Connecter Ollama",
	},
	"local_use_lmstudio": {
		zh: "一键接入 LM Studio", tw: "一鍵接入 LM Studio", en: "Connect LM Studio", ja: "LM Studio に接続",
		de: "LM Studio verbinden", ko: "LM Studio 연결", es: "Conectar LM Studio", fr: "Connecter LM Studio",
	},
	"local_custom_gguf": {
		zh: "自定义本地 GGUF 路径（可选）", tw: "自訂本機 GGUF 路徑（可選）", en: "Custom local GGUF path (optional)",
		ja: "カスタム GGUF パス（任意）", de: "Eigener GGUF-Pfad (optional)", ko: "사용자 지정 GGUF 경로 (선택)",
		es: "Ruta GGUF local personalizada (opcional)", fr: "Chemin GGUF local personnalisé (optionnel)",
	},
	"local_custom_mmproj": {
		zh: "视觉投影 mmproj 路径（可选）", tw: "視覺投影 mmproj 路徑（可選）", en: "Vision mmproj path (optional)",
		ja: "視覚 mmproj パス（任意）", de: "Vision-mmproj-Pfad (optional)", ko: "비전 mmproj 경로 (선택)",
		es: "Ruta mmproj de visión (opcional)", fr: "Chemin mmproj vision (optionnel)",
	},
	"local_no_launcher": {
		zh: "提示：通过 Dive Launcher（正式安装包）启动时可一键托管下载并启停内置 llama-server；当前亦可直接接入本机 Ollama / LM Studio。",
		tw: "提示：透過 Dive Launcher（正式安裝包）啟動時可一鍵託管下載並啟停內建 llama-server；目前亦可直接接入本機 Ollama / LM Studio。",
		en: "Tip: Launch via Dive Makeup app/launcher to manage embedded llama-server downloads and lifecycle, or connect directly to Ollama / LM Studio below.",
		ja: "ヒント：Dive Launcher 経由で起動すると内蔵 llama-server のダウンロードと管理が可能です。下の Ollama / LM Studio にもすぐ接続できます。",
		de: "Tipp: Über den Dive Launcher lässt sich der integrierte llama-server verwalten; alternativ direkt mit Ollama / LM Studio verbinden.",
		ko: "팁: Dive Launcher로 실행하면 내장 llama-server 다운로드와 제어가 가능하며, 아래 Ollama / LM Studio에도 바로 연결할 수 있습니다.",
		es: "Consejo: inicia con Dive Launcher para gestionar llama-server integrado, o conéctate directamente a Ollama / LM Studio abajo.",
		fr: "Astuce : lancez via Dive Launcher pour gérer llama-server intégré, ou connectez Ollama / LM Studio ci-dessous.",
	},
	"key_status_saved_short": {
		zh: "已存", tw: "已存", en: "Saved", ja: "保存済",
		de: "Gespeichert", ko: "저장됨", es: "Guardada", fr: "Enregistrée",
	},
	"key_status_need_short": {
		zh: "待配密钥", tw: "待配金鑰", en: "Key Needed", ja: "キー必要",
		de: "Key fehlt", ko: "키 필요", es: "Falta clave", fr: "Clé requise",
	},
	"key_count_fmt": {
		zh: "%d 已存", tw: "%d 已存", en: "%d saved", ja: "%d 件保存",
		de: "%d gesp.", ko: "%d개 저장", es: "%d guard.", fr: "%d enreg.",
	},
	"grounding_key_label": {
		zh: "视觉定位 API 密钥（可选）", tw: "視覺定位 API 金鑰（可選）", en: "Grounding API Key (optional)",
		ja: "視覚特定 API キー（任意）", de: "Grounding-API-Schlüssel (optional)", ko: "시각 위치 API 키 (선택)",
		es: "Clave API de ubicación (opcional)", fr: "Clé API repérage (optionnel)",
	},
	"stt_key_label": {
		zh: "STT 语音转写 API 密钥", tw: "STT 語音轉寫 API 金鑰", en: "STT API Key",
		ja: "STT 音声認識 API キー", de: "STT-API-Schlüssel", ko: "STT 음성 인식 API 키",
		es: "Clave API STT", fr: "Clé API STT",
	},
	"tts_key_label": {
		zh: "TTS 语音播报 API 密钥", tw: "TTS 語音播報 API 金鑰", en: "TTS API Key",
		ja: "TTS 音声合成 API キー", de: "TTS-API-Schlüssel", ko: "TTS 음성 합성 API 키",
		es: "Clave API TTS", fr: "Clé API TTS",
	},
	"err_save_host_change_first": {
		zh: "你刚刚修改了端点地址，请点击右下角「保存更改」将新地址与密钥一并安全保存。",
		tw: "你剛剛修改了端點位址，請點擊右下角「儲存變更」將新位址與金鑰一併安全儲存。",
		en: "Endpoint URL changed. Click Save Changes below to commit the new URL and API key together safely.",
		ja: "エンドポイントURLが変更されました。下の「変更を保存」でURLとキーをまとめて安全に保存してください。",
		de: "Endpunkt-URL geändert. Klicke unten auf Änderungen speichern, um URL und Schlüssel gemeinsam zu sichern.",
		ko: "엔드포인트 URL이 변경되었습니다. 아래 '변경 사항 저장'을 눌러 URL과 키를 함께 안전하게 저장하세요.",
		es: "Cambiaste la URL del punto final. Haz clic en Guardar cambios para guardar la URL y la clave juntas.",
		fr: "URL modifiée. Cliquez sur Enregistrer ci-dessous pour sauvegarder l'URL et la clé ensemble.",
	},
	"local_cancel_btn": {
		zh: "取消下载", tw: "取消下載", en: "Cancel", ja: "中止",
		de: "Abbrechen", ko: "취소", es: "Cancelar", fr: "Annuler",
	},
	"local_select_model_btn": {
		zh: "选择此模型", tw: "選擇此模型", en: "Select", ja: "選択",
		de: "Auswählen", ko: "선택", es: "Elegir", fr: "Choisir",
	},
	"local_selected_badge": {
		zh: "当前选中", tw: "目前選中", en: "Selected", ja: "選択中",
		de: "Ausgewählt", ko: "선택됨", es: "Seleccionado", fr: "Sélectionné",
	},
	"local_service_offline": {
		zh: "未检测到运行中的服务", tw: "未偵測到執行中的服務", en: "Not running", ja: "未起動",
		de: "Nicht aktiv", ko: "미실행", es: "No detectado", fr: "Hors ligne",
	},
	"local_start_first_hint": {
		zh: "已切到本地引擎。请先完成模型下载并点击上方「启动本地引擎」，再点右下角「保存更改」。",
		tw: "已切至本機引擎。請先完成模型下載並點擊上方「啟動本機引擎」，再點右下角「儲存變更」。",
		en: "Selected local engine. Download a model and click Start Local Engine above, then click Save Changes.",
		ja: "ローカルエンジンを選択しました。モデルをダウンロードして起動後、「変更を保存」を押してください。",
		de: "Lokale Engine gewählt. Lade ein Modell herunter, starte die Engine oben und klicke dann auf Speichern.",
		ko: "로컬 엔진으로 전환됨. 모델 다운로드 및 엔진 시작 후 '변경 사항 저장'을 누르세요.",
		es: "Motor local seleccionado. Descarga un modelo, inicia el motor arriba y luego pulsa Guardar cambios.",
		fr: "Moteur local sélectionné. Téléchargez un modèle, démarrez le moteur ci-dessus puis enregistrez.",
	},
	"local_accel_auto": {
		zh: "自动 GPU 加速（推荐）", tw: "自動 GPU 加速（推薦）", en: "Auto GPU (Recommended)", ja: "自動 GPU 加速（推奨）",
		de: "Auto GPU (Empfohlen)", ko: "자동 GPU 가속 (추천)", es: "GPU automática (Recomendado)", fr: "GPU auto (Recommandé)",
	},
	"local_accel_cpu": {
		zh: "仅 CPU 兼容模式", tw: "僅 CPU 相容模式", en: "CPU Only", ja: "CPU のみ",
		de: "Nur CPU", ko: "CPU 전용", es: "Solo CPU", fr: "CPU uniquement",
	},
	"local_flavor_thin_short": {
		zh: "轻量", tw: "輕量", en: "Thin", ja: "軽量",
		de: "Thin", ko: "경량", es: "Ligero", fr: "Léger",
	},
	"local_flavor_bundled_short": {
		zh: "预置", tw: "預置", en: "Bundled", ja: "内蔵",
		de: "Paket", ko: "내장", es: "Incluido", fr: "Intégré",
	},
	"grounding_planned_note": {
		zh: "提示：常规桌面软件默认已由系统辅助功能树 0 费用精准定位；下方的视觉模型端点配置会保存供视觉定位运行时使用，新手无需额外付费密钥即可开始。",
		tw: "提示：常規桌面軟體預設已由系統輔助功能樹 0 費用精準定位；下方的視覺模型端點設定會儲存供視覺定位執行時使用，新手無需額外付費金鑰即可開始。",
		en: "Note: Standard desktop apps are grounded for free via the OS Accessibility Tree today. Custom vision grounding settings below are optional and not required to get started.",
		ja: "補足：標準アプリはOSアクセシビリティツリー（無料）で特定されます。下の視覚モデル設定は任意で、開始には不要です。",
		de: "Hinweis: Standard-Apps werden kostenlos per OS-Barrierefreiheit geortet. Die VLM-Einstellungen unten sind optional.",
		ko: "참고: 일반 데스크톱 앱은 OS 접근성 트리(무료)로 정확히 찾습니다. 아래 시각 모델 설정은 선택 사항입니다.",
		es: "Nota: Las apps estándar ya se ubican gratis con el árbol de accesibilidad del sistema. Esta opción es completamente opcional.",
		fr: "Note : Les apps standard sont repérées gratuitement via l'accessibilité système. Cette configuration est entièrement optionnelle.",
	},
	"onb_beginner_free_tip": {
		zh: "新手提示：只需配置 1 个「必填」主模型；支持 Google/硅基流动等免费额度，或内置 0 费用本地引擎。",
		tw: "新手提示：只需設定 1 個「必填」主模型；支援 Google/矽基流動等免費額度，或內建 0 費用本機引擎。",
		en: "Tip: You only need 1 Required primary model — use a free-tier cloud API (Google, SiliconFlow, OpenRouter) or our $0 built-in local engine.",
		ja: "ヒント：「必須」のメインモデル1つだけで開始できます。無料枠のクラウドAPIや内蔵の無料ローカルエンジンも利用可能です。",
		de: "Tipp: Du brauchst nur 1 erforderliches Primärmodell – nutze kostenlose Cloud-APIs oder unsere integrierte lokale Engine.",
		ko: "팁: '필수' 기본 모델 1개만 설정하면 됩니다. 무료 클라우드 API나 내장 무료 로컬 엔진을 바로 사용할 수 있습니다.",
		es: "Consejo: solo necesitas 1 modelo principal obligatorio. Usa una API gratuita en la nube o nuestro motor local integrado sin costo.",
		fr: "Astuce : un seul modèle principal requis suffit — utilisez une API cloud gratuite ou notre moteur local intégré à 0 $.",
	},
	"beginner_try_free_cloud": {
		zh: "一键启用免费云端配方", tw: "一鍵啟用免費雲端配方", en: "Start with Free Cloud", ja: "無料クラウドで開始",
		de: "Mit Gratis-Cloud starten", ko: "무료 클라우드로 시작", es: "Empezar con nube gratis", fr: "Démarrer en cloud gratuit",
	},
	"beginner_try_local": {
		zh: "使用内置本地模型（免密钥）", tw: "使用內建本機模型（免金鑰）", en: "Use Built-in Local Engine (No Key)", ja: "内蔵ローカルモデルを使う（キー不要）",
		de: "Lokale Engine nutzen (ohne Key)", ko: "내장 로컬 엔진 사용 (키 불필요)", es: "Usar motor local (sin clave)", fr: "Moteur local (sans clé)",
	},
	"local_quickstart_steps": {
		zh: "三步免配上手：① 点下方「一键下载」（自动配齐引擎）→ ② 点「启动本地引擎」→ ③ 点「设为默认主模型」并点右下角「保存更改」。",
		tw: "三步免配上手：① 點下方「一鍵下載」（自動配齊引擎）→ ② 點「啟動本機引擎」→ ③ 點「設為預設主模型」並點右下角「儲存變更」。",
		en: "Quickstart: 1) Click Download below (installs runtime + model) → 2) Click Start Local Engine → 3) Click Use as Primary & Save Changes.",
		ja: "3ステップ導入：① 下の「ダウンロード」（エンジンも自動導入）→ ②「エンジン起動」→ ③「メインに設定」して「変更を保存」。",
		de: "Schnellstart: 1) Unten herunterladen (inkl. Runtime) → 2) Lokale Engine starten → 3) Als Primärmodell wählen & speichern.",
		ko: "3단계 빠른 시작: ① 아래 '다운로드'(엔진 자동 설치) → ② '로컬 엔진 시작' → ③ '기본 모델로 설정' 후 '변경 사항 저장'.",
		es: "Inicio rápido: 1) Pulsa Descargar abajo (instala motor + modelo) → 2) Inicia el motor local → 3) Usar como principal y Guardar.",
		fr: "Démarrage rapide : 1) Téléchargez ci-dessous (moteur + modèle) → 2) Démarrez le moteur → 3) Définir en principal et Enregistrer.",
	},
	"more_presets": {
		zh: "更多预设", tw: "更多預設", en: "More", ja: "もっと見る",
		de: "Mehr", ko: "더 보기", es: "Más", fr: "Plus",
	},
	"less_presets": {
		zh: "收起", tw: "收起", en: "Less", ja: "閉じる",
		de: "Weniger", ko: "접기", es: "Menos", fr: "Moins",
	},
	"livebar_dock_label": {
		zh: "悬浮条停靠位置", tw: "懸浮列停靠位置", en: "LiveBar Dock Position", ja: "LiveBar 表示位置",
		de: "LiveBar-Position", ko: "LiveBar 도킹 위치", es: "Posición de LiveBar", fr: "Position de la LiveBar",
	},
	"dock_top_center": {
		zh: "顶部居中", tw: "頂部置中", en: "Top Center", ja: "上部中央",
		de: "Oben Mitte", ko: "상단 가운데", es: "Arriba centro", fr: "Haut centré",
	},
	"dock_bottom_center": {
		zh: "底部居中", tw: "底部置中", en: "Bottom Center", ja: "下部中央",
		de: "Unten Mitte", ko: "하단 가운데", es: "Abajo centro", fr: "Bas centré",
	},
	"dock_top_right": {
		zh: "右上角", tw: "右上角", en: "Top Right", ja: "右上",
		de: "Oben rechts", ko: "오른쪽 상단", es: "Arriba derecha", fr: "Haut droite",
	},
	"dock_top_left": {
		zh: "左上角", tw: "左上角", en: "Top Left", ja: "左上",
		de: "Oben links", ko: "왼쪽 상단", es: "Arriba izquierda", fr: "Haut gauche",
	},
	"provider_doubao_name": {
		zh: "豆包实时语音", tw: "豆包即時語音", en: "Doubao Realtime", ja: "Doubao リアルタイム",
		de: "Doubao Realtime", ko: "Doubao 실시간", es: "Doubao en vivo", fr: "Doubao temps réel",
	},
	"vendor_doubao": {
		zh: "豆包实时语音（火山语音）", tw: "豆包即時語音（火山語音）", en: "Doubao Voice (openspeech)", ja: "Doubao 音声 (openspeech)",
		de: "Doubao Voice (openspeech)", ko: "Doubao 음성 (openspeech)", es: "Doubao Voz (openspeech)", fr: "Doubao Voix (openspeech)",
	},
	"roles_doubao": {
		zh: "仅用于主实时模型（Doubao-Seed-Realtime-1.0，与火山方舟密钥隔离）",
		tw: "僅用於主即時模型（Doubao-Seed-Realtime-1.0，與火山方舟金鑰隔離）",
		en: "Primary Realtime ONLY (Doubao-Seed-Realtime-1.0, isolated from Volcengine Ark)",
		ja: "リアルタイム主モデル専用（Volcengine Ark キーとは分離）",
		de: "Nur Primär-Echtzeitmodell (von Volcengine Ark isoliert)",
		ko: "실시간 기본 모델 전용 (Volcengine Ark 키와 분리)",
		es: "Solo modelo principal en tiempo real (aislado de Volcengine Ark)",
		fr: "Modèle principal temps réel uniquement (isolé de Volcengine Ark)",
	},
	"vendor_volc_ark": {
		zh: "火山方舟（Volcengine Ark）", tw: "火山方舟（Volcengine Ark）", en: "Volcengine Ark", ja: "Volcengine Ark",
		de: "Volcengine Ark", ko: "Volcengine Ark", es: "Volcengine Ark", fr: "Volcengine Ark",
	},
	"roles_volc_ark": {
		zh: "仅用于方舟自定义 / L3 规划模型（ark.cn-beijing.volces.com）",
		tw: "僅用於方舟自訂 / L3 規劃模型（ark.cn-beijing.volces.com）",
		en: "Custom / L3 Planner on ark.cn-beijing.volces.com ONLY",
		ja: "カスタム / L3 プランナー専用（ark.cn-beijing.volces.com）",
		de: "Nur für Custom / L3 Planer auf ark.cn-beijing.volces.com",
		ko: "ark.cn-beijing.volces.com 커스텀 / L3 플래너 전용",
		es: "Solo modelos personalizados / L3 en ark.cn-beijing.volces.com",
		fr: "Modèles personnalisés / L3 sur ark.cn-beijing.volces.com uniquement",
	},
	"support_report_title": {
		zh: "脱敏诊断报告", tw: "脫敏診斷報告", en: "Sanitized Diagnostics", ja: "匿名化診断レポート",
		de: "Anonymisierte Diagnose", ko: "민감 정보 제외 진단 리포트", es: "Diagnóstico anonimizado", fr: "Diagnostic anonymisé",
	},
	"support_report_desc": {
		zh: "仅包含版本、系统架构、权限状态与密钥槽是否存在（不含任何密钥、截图、聊天或自定义域名）。",
		tw: "僅包含版本、系統架構、權限狀態與金鑰槽是否存在（不含任何金鑰、截圖、對話或自訂網域）。",
		en: "Contains only version, OS/arch, permissions, and key-slot presence (zero secrets, screenshots, transcripts, or custom hosts).",
		ja: "バージョン・OS/アーキテクチャ・権限状態・キー有無のみ含みます（キー・画面・会話・独自ホストは一切含まれません）。",
		de: "Enthält nur Version, OS/Arch, Berechtigungen und Key-Slot-Status (keine Secrets, Screenshots, Texte oder Custom-Hosts).",
		ko: "버전, OS/아키텍처, 권한 상태, 키 설정 여부만 포함됩니다 (키·스크린샷·대화·사용자 도메인 미포함).",
		es: "Solo incluye versión, SO/arquitectura, permisos y estado de claves (cero secretos, capturas, textos ni hosts).",
		fr: "Contient uniquement version, OS/arch, autorisations et état des clés (zéro secret, capture, texte ou hôte).",
	},
	"support_report_preview": {
		zh: "预览报告", tw: "預覽報告", en: "Preview JSON", ja: "プレビュー",
		de: "Vorschau", ko: "미리보기", es: "Vista previa", fr: "Aperçu JSON",
	},
	"support_report_hide": {
		zh: "隐藏预览", tw: "隱藏預覽", en: "Hide Preview", ja: "閉じる",
		de: "Ausblenden", ko: "미리보기 닫기", es: "Ocultar", fr: "Masquer",
	},
	"support_report_export": {
		zh: "导出 JSON 报告", tw: "匯出 JSON 報告", en: "Export JSON Report", ja: "JSON レポート出力",
		de: "JSON-Bericht exportieren", ko: "JSON 리포트 내보내기", es: "Exportar informe JSON", fr: "Exporter le rapport JSON",
	},
	"support_report_exported": {
		zh: "已导出脱敏诊断报告：", tw: "已匯出脫敏診斷報告：", en: "Exported sanitized report: ", ja: "匿名化レポートを保存しました: ",
		de: "Bericht exportiert: ", ko: "진단 리포트 저장 완료: ", es: "Informe exportado: ", fr: "Rapport exporté : ",
	},
	"protocol_openai_responses": {
		zh: "Responses API", tw: "Responses API", en: "Responses API", ja: "Responses API",
		de: "Responses API", ko: "Responses API", es: "Responses API", fr: "Responses API",
	},
	// v0.5.2 Unified Local Engine, Localized Chips, Display Transparency, and Closed Error Codes
	"provider_local_engine": {
		zh: "本地引擎", tw: "本機引擎", en: "Local Engine", ja: "ローカルエンジン",
		de: "Lokale Engine", ko: "로컬 엔진", es: "Motor local", fr: "Moteur local",
	},
	"local_rt_embedded": {
		zh: "内置引擎", tw: "內建引擎", en: "Built-in Engine", ja: "内蔵エンジン",
		de: "Integriert", ko: "내장 엔진", es: "Motor integrado", fr: "Moteur intégré",
	},
	"local_rt_ollama": {
		zh: "Ollama", tw: "Ollama", en: "Ollama", ja: "Ollama",
		de: "Ollama", ko: "Ollama", es: "Ollama", fr: "Ollama",
	},
	"local_rt_lmstudio": {
		zh: "LM Studio", tw: "LM Studio", en: "LM Studio", ja: "LM Studio",
		de: "LM Studio", ko: "LM Studio", es: "LM Studio", fr: "LM Studio",
	},
	"local_manage_link": {
		zh: "管理本地模型 →", tw: "管理本機模型 →", en: "Manage local models →", ja: "ローカルモデル管理 →",
		de: "Lokale Modelle verwalten →", ko: "로컬 모델 관리 →", es: "Gestionar modelos locales →", fr: "Gérer les modèles locaux →",
	},
	"local_advanced_toggle": {
		zh: "高级：自定义 GGUF 路径", tw: "進階：自訂 GGUF 路徑", en: "Advanced: Custom GGUF paths", ja: "詳細：カスタム GGUF パス",
		de: "Erweitert: Eigene GGUF-Pfade", ko: "고급: 사용자 지정 GGUF 경로", es: "Avanzado: Rutas GGUF", fr: "Avancé : Chemins GGUF",
	},
	"local_no_key_needed": {
		zh: "本地运行无需 API 密钥", tw: "本機執行無需 API 金鑰", en: "No API key required locally", ja: "ローカル実行は API キー不要",
		de: "Lokal kein API-Schlüssel nötig", ko: "로컬 실행은 API 키가 필요 없습니다", es: "Sin clave API en modo local", fr: "Aucune clé API requise en local",
	},
	"local_intel_mac_hint": {
		zh: "当前架构暂不支持官方预编译内置引擎，请直接切换上方 Ollama 或 LM Studio。",
		tw: "目前架構暫不支援官方預編譯內建引擎，請直接切換上方 Ollama 或 LM Studio。",
		en: "Prebuilt embedded runtime is unavailable for this CPU architecture; switch to Ollama or LM Studio above.",
		ja: "このCPUアーキテクチャでは内蔵ランタイム非対応です。上の Ollama または LM Studio をご利用ください。",
		de: "Für diese CPU-Architektur ist keine integrierte Runtime verfügbar; nutze oben Ollama oder LM Studio.",
		ko: "이 CPU 아키텍처는 내장 런타임을 지원하지 않습니다. 위에서 Ollama 또는 LM Studio로 전환하세요.",
		es: "No hay binario integrado para esta arquitectura; cambia a Ollama o LM Studio arriba.",
		fr: "Aucun moteur intégré pour cette architecture ; basculez sur Ollama ou LM Studio ci-dessus.",
	},
	"local_ollama_empty": {
		zh: "已连接 Ollama，但尚未发现已拉取模型；请先运行 ollama pull qwen3-vl:4b 后刷新。",
		tw: "已連線 Ollama，但尚未發現已拉取模型；請先執行 ollama pull qwen3-vl:4b 後重新整理。",
		en: "Connected to Ollama, but no local models found yet. Run `ollama pull qwen3-vl:4b` and refresh.",
		ja: "Ollama に接続済みですがモデル未検出です。`ollama pull qwen3-vl:4b` 後に更新してください。",
		de: "Mit Ollama verbunden, aber keine Modelle gefunden. Führe `ollama pull qwen3-vl:4b` aus.",
		ko: "Ollama에 연결되었지만 모델이 없습니다. `ollama pull qwen3-vl:4b` 실행 후 새로고침하세요.",
		es: "Conectado a Ollama, pero no hay modelos. Ejecuta `ollama pull qwen3-vl:4b` y actualiza.",
		fr: "Connecté à Ollama, aucun modèle trouvé. Exécutez `ollama pull qwen3-vl:4b` puis actualisez.",
	},
	"local_lmstudio_empty": {
		zh: "已连接 LM Studio，但未检测到已加载模型；请先在 LM Studio 中加载模型后刷新。",
		tw: "已連線 LM Studio，但未偵測到已載入模型；請先在 LM Studio 中載入模型後重新整理。",
		en: "Connected to LM Studio, but no loaded model detected. Load a model in LM Studio and refresh.",
		ja: "LM Studio に接続済みですが読み込み済みモデルがありません。モデル読込後に更新してください。",
		de: "Mit LM Studio verbunden, aber kein Modell geladen. Lade ein Modell in LM Studio.",
		ko: "LM Studio에 연결되었지만 로드된 모델이 없습니다. 모델을 로드한 뒤 새로고침하세요.",
		es: "Conectado a LM Studio, sin modelos cargados. Carga un modelo y actualiza.",
		fr: "Connecté à LM Studio, aucun modèle chargé. Chargez un modèle puis actualisez.",
	},
	"local_offline_hint": {
		zh: "未检测到运行中的服务，请启动该软件并开启本地接口后点击「刷新检测」。",
		tw: "未偵測到執行中的服務，請啟動該軟體並開啟本機介面後點擊「重新整理偵測」。",
		en: "Service not detected on loopback. Start the local server and click Detect.",
		ja: "ローカルサービスが未検出です。起動して「再検出」を押してください。",
		de: "Lokaler Dienst nicht erreichbar. Starte den Server und klicke auf Prüfen.",
		ko: "실행 중인 로컬 서비스가 없습니다. 실행 후 '다시 감지'를 클릭하세요.",
		es: "Servicio local no detectado. Inícialo y pulsa Detectar.",
		fr: "Service local introuvable. Démarrez-le puis cliquez sur Détecter.",
	},
	"local_models_detected": {
		zh: "已检测到本地模型（点击选用）", tw: "已偵測到本機模型（點擊選用）", en: "Detected local models (click to select)", ja: "検出済みローカルモデル（クリックで選択）",
		de: "Erkannte lokale Modelle (zum Auswählen klicken)", ko: "감지된 로컬 모델 (클릭하여 선택)", es: "Modelos locales detectados (clic para elegir)", fr: "Modèles locaux détectés (cliquer pour choisir)",
	},
	"local_connected": {
		zh: "已连接", tw: "已連線", en: "Connected", ja: "接続済み",
		de: "Verbunden", ko: "연결됨", es: "Conectado", fr: "Connecté",
	},
	"local_model_manual_placeholder": {
		zh: "如 qwen3-vl:4b 或留空后点击刷新检测", tw: "如 qwen3-vl:4b 或留空後點擊重新整理", en: "e.g. qwen3-vl:4b (or click Detect)", ja: "例: qwen3-vl:4b（または再検出）",
		de: "z. B. qwen3-vl:4b (oder Prüfen)", ko: "예: qwen3-vl:4b (또는 다시 감지)", es: "ej. qwen3-vl:4b (o Detectar)", fr: "ex. qwen3-vl:4b (ou Détecter)",
	},
	"dec_backend_openai": {
		zh: "OpenAI 决策", tw: "OpenAI 決策", en: "OpenAI Decisions", ja: "OpenAI 判定",
		de: "OpenAI-Entscheidung", ko: "OpenAI 결정", es: "Decisiones OpenAI", fr: "Décisions OpenAI",
	},
	"dec_backend_jev": {
		zh: "OpenRouter Jev", tw: "OpenRouter Jev", en: "OpenRouter Jev", ja: "OpenRouter Jev",
		de: "OpenRouter Jev", ko: "OpenRouter Jev", es: "OpenRouter Jev", fr: "OpenRouter Jev",
	},
	"grounding_mode_vlm_only": {
		zh: "仅视觉定位", tw: "僅視覺定位", en: "Vision Only", ja: "視覚のみ",
		de: "Nur Vision", ko: "시각 전용", es: "Solo visión", fr: "Vision seule",
	},
	"stt_local_whisper": {
		zh: "本地 Whisper", tw: "本機 Whisper", en: "Local Whisper", ja: "ローカル Whisper",
		de: "Lokales Whisper", ko: "로컬 Whisper", es: "Whisper local", fr: "Whisper local",
	},
	"stt_groq_whisper": {
		zh: "Groq Whisper v3", tw: "Groq Whisper v3", en: "Groq Whisper v3", ja: "Groq Whisper v3",
		de: "Groq Whisper v3", ko: "Groq Whisper v3", es: "Groq Whisper v3", fr: "Groq Whisper v3",
	},
	"stt_openai_whisper": {
		zh: "OpenAI Whisper", tw: "OpenAI Whisper", en: "OpenAI Whisper", ja: "OpenAI Whisper",
		de: "OpenAI Whisper", ko: "OpenAI Whisper", es: "OpenAI Whisper", fr: "OpenAI Whisper",
	},
	"tts_openai_compat": {
		zh: "OpenAI 兼容", tw: "OpenAI 相容", en: "OpenAI Compat", ja: "OpenAI 互換",
		de: "OpenAI-Kompat.", ko: "OpenAI 호환", es: "Compat. OpenAI", fr: "Compat. OpenAI",
	},
	"tts_local_http": {
		zh: "本地 HTTP", tw: "本機 HTTP", en: "Local HTTP", ja: "ローカル HTTP",
		de: "Lokales HTTP", ko: "로컬 HTTP", es: "HTTP local", fr: "HTTP local",
	},
	"screen_mode_follow_active": {
		zh: "当前模式：跟随活动屏幕（包含新连接的显示器）。点击下方屏幕可切换为仅授权指定屏幕。",
		tw: "目前模式：跟隨活動螢幕（包含新連接的顯示器）。點擊下方螢幕可切換為僅授權指定螢幕。",
		en: "Mode: Follow active display (includes newly connected displays). Click a display below to restrict.",
		ja: "現在：アクティブ画面を追従（新しく接続した画面も含む）。下の画面をクリックすると指定画面のみに制限します。",
		de: "Modus: Aktivem Display folgen (inkl. neuer Displays). Klicke unten, um auf bestimmte Displays einzuschränken.",
		ko: "현재 모드: 활성 화면 따르기(새로 연결된 화면 포함). 아래 화면을 클릭하면 지정 화면만 허용합니다.",
		es: "Modo: Seguir pantalla activa (incluye pantallas nuevas). Haz clic abajo para restringir.",
		fr: "Mode : Suivre l'écran actif (inclut les nouveaux écrans). Cliquez ci-dessous pour restreindre.",
	},
	"screen_mode_explicit": {
		zh: "当前模式：仅授权下方已勾选的屏幕。",
		tw: "目前模式：僅授權下方已勾選的螢幕。",
		en: "Mode: Restricted to selected displays only.",
		ja: "現在：下で選択した画面のみ許可しています。",
		de: "Modus: Nur ausgewählte Displays sind freigegeben.",
		ko: "현재 모드: 아래에서 선택한 화면만 허용됩니다.",
		es: "Modo: Restringido solo a las pantallas seleccionadas.",
		fr: "Mode : Limité uniquement aux écrans sélectionnés.",
	},
	"screen_badge_authorized": {
		zh: "已授权", tw: "已授權", en: "Authorized", ja: "許可済み",
		de: "Freigegeben", ko: "허용됨", es: "Autorizada", fr: "Autorisé",
	},
	"screen_badge_click_select": {
		zh: "未勾选 · 点击授权", tw: "未勾選 · 點擊授權", en: "Not selected · Click to authorize", ja: "未選択 · クリックで許可",
		de: "Nicht gewählt · Klicken", ko: "미선택 · 클릭하여 허용", es: "Sin seleccionar · Clic para autorizar", fr: "Non sélectionné · Cliquer",
	},
	// Closed local_llm_err:* localized messages (strictly single-line, zero URLs/secrets)
	"local_err_disallowed_host": {
		zh: "下载受阻：目标服务器地址不在安全白名单内，请开启或切换国内镜像后重试。",
		tw: "下載受阻：目標伺服器位址不在安全白名單內，請開啟或切換鏡像後重試。",
		en: "Download blocked: target host is outside the verified asset allowlist.",
		ja: "ダウンロード遮断：許可された配信ホスト以外への接続をブロックしました。",
		de: "Download blockiert: Ziel-Host steht nicht auf der geprüften Allowlist.",
		ko: "다운로드 차단: 허용된 공식 자산 호스트가 아닙니다.",
		es: "Descarga bloqueada: el servidor de destino no está en la lista segura.",
		fr: "Téléchargement bloqué : l'hôte cible ne figure pas dans la liste autorisée.",
	},
	"local_err_redirects": {
		zh: "下载失败：重定向次数过多，请稍后重试或切换国内镜像。",
		tw: "下載失敗：重新導向次數過多，請稍後重試或切換鏡像。",
		en: "Download failed: too many HTTP redirects. Retry or toggle Mirror.",
		ja: "ダウンロード失敗：リダイレクト回数が上限を超えました。",
		de: "Download fehlgeschlagen: zu viele HTTP-Weiterleitungen.",
		ko: "다운로드 실패: 리디렉션 횟수가 너무 많습니다.",
		es: "Error de descarga: demasiadas redirecciones HTTP.",
		fr: "Échec du téléchargement : trop de redirections HTTP.",
	},
	"local_err_sha256": {
		zh: "下载校验失败：文件 SHA-256 摘要不匹配，已自动丢弃以确保安全，请重试。",
		tw: "下載校驗失敗：檔案 SHA-256 摘要不符，已自動丟棄以確保安全，請重試。",
		en: "Download integrity check failed (SHA-256 mismatch); file discarded. Please retry.",
		ja: "整合性検証に失敗（SHA-256 不一致）したため破棄しました。再試行してください。",
		de: "Integritätsprüfung fehlgeschlagen (SHA-256 stimmt nicht überein). Bitte erneut versuchen.",
		ko: "무결성 검증 실패(SHA-256 불일치)로 파일을 폐기했습니다. 다시 시도하세요.",
		es: "Error de integridad (SHA-256 no coincide); archivo descartado. Reintenta.",
		fr: "Échec de vérification (SHA-256 invalide) ; fichier rejeté. Veuillez réessayer.",
	},
	"local_err_http": {
		zh: "下载失败：远程模型仓库返回异常状态，请稍后重试或切换镜像。",
		tw: "下載失敗：遠端模型倉庫回傳異常狀態，請稍後重試或切換鏡像。",
		en: "Download failed: remote model repository returned an HTTP error. Retry or toggle Mirror.",
		ja: "ダウンロード失敗：モデル配信元から HTTP エラーが返されました。",
		de: "Download fehlgeschlagen: HTTP-Fehler vom Modell-Repository.",
		ko: "다운로드 실패: 원격 모델 저장소에서 HTTP 오류를 반환했습니다.",
		es: "Error de descarga: el repositorio remoto devolvió un error HTTP.",
		fr: "Échec du téléchargement : erreur HTTP du dépôt distant.",
	},
	"local_err_timeout": {
		zh: "下载超时：网络连接缓慢，建议开启「国内加速镜像」后重试。",
		tw: "下載逾時：網路連線緩慢，建議開啟加速鏡像後重試。",
		en: "Download timed out. Check your network or toggle Mirror and retry.",
		ja: "ダウンロードがタイムアウトしました。ネットワークを確認して再試行してください。",
		de: "Zeitüberschreitung beim Download. Prüfe die Verbindung und versuche es erneut.",
		ko: "다운로드 시간이 초과되었습니다. 네트워크를 확인하거나 미러를 켜고 다시 시도하세요.",
		es: "Tiempo de espera agotado. Comprueba la red o activa el espejo.",
		fr: "Délai d'attente dépassé. Vérifiez le réseau ou activez le miroir.",
	},
	"local_err_network": {
		zh: "下载失败：无法连接模型仓库，请检查网络或代理设置后重试。",
		tw: "下載失敗：無法連線模型倉庫，請檢查網路或代理設定後重試。",
		en: "Download failed: unable to reach model repository. Check network or proxy settings.",
		ja: "ダウンロード失敗：モデル配信元に接続できません。ネットワークを確認してください。",
		de: "Download fehlgeschlagen: Modell-Repository nicht erreichbar.",
		ko: "다운로드 실패: 모델 저장소에 연결할 수 없습니다.",
		es: "Error de descarga: no se pudo conectar con el repositorio.",
		fr: "Échec du téléchargement : impossible de joindre le dépôt de modèles.",
	},
	"local_err_symlink": {
		zh: "安全拦截：检测到缓存路径包含符号链接，已拒绝写入。",
		tw: "安全攔截：偵測到快取路徑包含符號連結，已拒絕寫入。",
		en: "Blocked for safety: cache directory or target path contains a symbolic link.",
		ja: "安全保護：キャッシュ経路にシンボリックリンクが検出されたため中止しました。",
		de: "Sicherheitsstopp: Cache-Pfad enthält einen symbolischen Link.",
		ko: "보안 차단: 캐시 경로에 심볼릭 링크가 감지되어 작업을 중단했습니다.",
		es: "Bloqueado por seguridad: la ruta de caché contiene un enlace simbólico.",
		fr: "Bloqué par sécurité : le chemin de cache contient un lien symbolique.",
	},
	"local_err_disk": {
		zh: "本地写入失败：请检查磁盘剩余空间和缓存目录写入权限。",
		tw: "本機寫入失敗：請檢查磁碟剩餘空間和快取目錄寫入權限。",
		en: "Local storage error: check free disk space and cache folder permissions.",
		ja: "ローカル書き込み失敗：ディスク空き容量と権限を確認してください。",
		de: "Lokaler Schreibfehler: Speicherplatz und Zugriffsrechte prüfen.",
		ko: "로컬 저장 실패: 디스크 여유 공간과 쓰기 권한을 확인하세요.",
		es: "Error de escritura local: revisa el espacio en disco y los permisos.",
		fr: "Échec d'écriture locale : vérifiez l'espace disque et les permissions.",
	},
	"local_err_runtime_missing": {
		zh: "尚未安装内置推理引擎，请先点击下方任一模型的「一键下载」。",
		tw: "尚未安裝內建推理引擎，請先點擊下方任一模型的「一鍵下載」。",
		en: "Embedded runtime not installed yet. Click Download on any model below first.",
		ja: "内蔵エンジンが未導入です。下のモデルから「ダウンロード」を押してください。",
		de: "Integrierte Runtime fehlt noch. Lade zuerst ein Modell unten herunter.",
		ko: "내장 런타임이 아직 설치되지 않았습니다. 아래에서 모델을 먼저 다운로드하세요.",
		es: "Motor integrado aún no instalado. Descarga un modelo abajo primero.",
		fr: "Moteur intégré non installé. Téléchargez d'abord un modèle ci-dessous.",
	},
	"local_err_model_missing": {
		zh: "所选模型尚未下载，请先完成下载后再启动。",
		tw: "所選模型尚未下載，請先完成下載後再啟動。",
		en: "Selected model is not downloaded yet. Download it first before starting.",
		ja: "選択したモデルが未ダウンロードです。先にダウンロードしてください。",
		de: "Ausgewähltes Modell ist noch nicht heruntergeladen.",
		ko: "선택한 모델이 아직 다운로드되지 않았습니다.",
		es: "El modelo seleccionado aún no se ha descargado.",
		fr: "Le modèle sélectionné n'est pas encore téléchargé.",
	},
	"local_err_gguf_path": {
		zh: "自定义 GGUF 路径无效或不可读取（须为本地非符号链接的 .gguf 文件）。",
		tw: "自訂 GGUF 路徑無效或無法讀取（須為本機非符號連結的 .gguf 檔案）。",
		en: "Invalid custom GGUF path (must be a readable local non-symlink .gguf file).",
		ja: "カスタム GGUF パスが無効です（ローカルの .gguf ファイルを指定してください）。",
		de: "Ungültiger GGUF-Pfad (lokale .gguf-Datei erforderlich).",
		ko: "유효하지 않은 GGUF 경로입니다(로컬 .gguf 파일 필요).",
		es: "Ruta GGUF inválida (debe ser un archivo .gguf local válido).",
		fr: "Chemin GGUF invalide (fichier .gguf local requis).",
	},
	"local_err_port": {
		zh: "本地端口被占用，请关闭冲突进程后重试。",
		tw: "本機連接埠被佔用，請關閉衝突程序後重試。",
		en: "Local loopback port is unavailable. Close conflicting processes and retry.",
		ja: "ローカルポートが使用中です。競合プロセスを終了して再試行してください。",
		de: "Lokaler Port ist belegt. Beende störende Prozesse und versuche es erneut.",
		ko: "로컬 포트를 사용할 수 없습니다. 충돌 프로세스를 종료 후 다시 시도하세요.",
		es: "Puerto local ocupado. Cierra procesos en conflicto y reintenta.",
		fr: "Port local occupé. Fermez le processus en conflit puis réessayez.",
	},
	"local_err_start_failed": {
		zh: "内置引擎启动失败：内存可能不足，建议切换「仅 CPU」或较小模型后重试。",
		tw: "內建引擎啟動失敗：記憶體可能不足，建議切換「僅 CPU」或較小模型後重試。",
		en: "Embedded engine failed to start. Try CPU Only mode or a smaller model.",
		ja: "内蔵エンジンの起動に失敗しました。CPU のみ、または軽量モデルでお試しください。",
		de: "Lokale Engine konnte nicht starten. Teste Nur-CPU oder ein kleineres Modell.",
		ko: "내장 엔진 시작 실패: CPU 전용 모드 또는 더 가벼운 모델로 시도해 보세요.",
		es: "No se pudo iniciar el motor integrado. Prueba Solo CPU o un modelo más ligero.",
		fr: "Échec du démarrage du moteur intégré. Essayez le mode CPU ou un modèle plus léger.",
	},
	"local_err_download_busy": {
		zh: "已有模型正在下载中，请等待完成或先取消当前任务。",
		tw: "已有模型正在下載中，請等待完成或先取消目前任務。",
		en: "Another model download is already in progress. Wait or cancel it first.",
		ja: "別のモデルをダウンロード中です。完了を待つか中止してください。",
		de: "Ein anderer Modell-Download läuft bereits.",
		ko: "다른 모델 다운로드가 이미 진행 중입니다.",
		es: "Ya hay una descarga en curso. Espera o cancélala primero.",
		fr: "Un autre téléchargement est déjà en cours.",
	},
	"local_err_generic": {
		zh: "本地引擎操作未完成，请检查网络或服务状态后重试。",
		tw: "本機引擎操作未完成，請檢查網路或服務狀態後重試。",
		en: "Local engine operation failed. Check service status or network and retry.",
		ja: "ローカルエンジンの操作に失敗しました。状態を確認して再試行してください。",
		de: "Aktion der lokalen Engine fehlgeschlagen. Bitte erneut versuchen.",
		ko: "로컬 엔진 작업에 실패했습니다. 상태를 확인하고 다시 시도하세요.",
		es: "Error en el motor local. Revisa el estado y reintenta.",
		fr: "Opération du moteur local échouée. Vérifiez l'état et réessayez.",
	},
	"err_support_report_failed": {
		zh: "生成或导出诊断报告失败，请检查本地写入权限后重试。",
		tw: "產生或匯出診斷報告失敗，請檢查本機寫入權限後重試。",
		en: "Failed to build or export diagnostics report. Check folder permissions and retry.",
		ja: "診断レポートの作成・出力に失敗しました。権限を確認してください。",
		de: "Diagnosebericht konnte nicht erstellt oder exportiert werden.",
		ko: "진단 리포트 생성 또는 내보내기에 실패했습니다.",
		es: "No se pudo generar o exportar el informe de diagnóstico.",
		fr: "Échec de génération ou d'export du rapport de diagnostic.",
	},
	"local_rt_lemonade": {
		zh: "Lemonade", tw: "Lemonade", en: "Lemonade", ja: "Lemonade",
		de: "Lemonade", ko: "Lemonade", es: "Lemonade", fr: "Lemonade",
	},
	"local_rt_omlx": {
		zh: "oMLX", tw: "oMLX", en: "oMLX", ja: "oMLX",
		de: "oMLX", ko: "oMLX", es: "oMLX", fr: "oMLX",
	},
	"local_lemonade_empty": {
		zh: "已连上 Lemonade Server，但暂未加载模型；请先在 Lemonade 加载模型或手动输入模型 ID。",
		tw: "已連上 Lemonade Server，但暫未載入模型；請先於 Lemonade 載入模型或手動輸入模型 ID。",
		en: "Lemonade Server connected, but no models are loaded yet. Load a model in Lemonade or enter a model ID below.",
		ja: "Lemonade Server に接続済みですがモデル未ロードです。モデルを読み込むか手動入力してください。",
		de: "Lemonade Server verbunden, aber kein Modell geladen. Modell in Lemonade laden oder ID unten eingeben.",
		ko: "Lemonade Server에 연결되었지만 로드된 모델이 없습니다. 모델을 로드하거나 아래에 ID를 입력하세요.",
		es: "Lemonade Server conectado, sin modelos cargados aún. Carga un modelo o escribe su ID abajo.",
		fr: "Lemonade Server connecté, aucun modèle chargé. Chargez un modèle ou saisissez son ID ci-dessous.",
	},
	"local_omlx_empty": {
		zh: "已连上 oMLX，但暂未发现模型；请先在 oMLX 加载 MLX 模型或手动输入模型 ID。",
		tw: "已連上 oMLX，但暫未發現模型；請先於 oMLX 載入 MLX 模型或手動輸入模型 ID。",
		en: "oMLX connected, but no models are listed yet. Load an MLX model in oMLX or enter a model ID below.",
		ja: "oMLX に接続済みですがモデル未検出です。MLX モデルを読み込むか手動入力してください。",
		de: "oMLX verbunden, aber keine Modelle gelistet. MLX-Modell in oMLX laden oder ID eingeben.",
		ko: "oMLX에 연결되었지만 모델이 없습니다. MLX 모델을 로드하거나 아래에 ID를 입력하세요.",
		es: "oMLX conectado, sin modelos listados. Carga un modelo MLX o escribe su ID abajo.",
		fr: "oMLX connecté, aucun modèle listé. Chargez un modèle MLX ou saisissez son ID ci-dessous.",
	},
	"local_auth_required": {
		zh: "需要本机 Token", tw: "需要本機 Token", en: "Token required", ja: "トークン必須",
		de: "Token erforderlich", ko: "토큰 필요", es: "Token requerido", fr: "Jeton requis",
	},
	"local_optional_token_label": {
		zh: "本机 API Token（可选）", tw: "本機 API Token（可選）", en: "Local API Token (Optional)",
		ja: "ローカル API トークン（任意）", de: "Lokales API-Token (optional)", ko: "로컬 API 토큰 (선택)",
		es: "Token API local (opcional)", fr: "Jeton API local (optionnel)",
	},
	"local_optional_token_placeholder": {
		zh: "默认留空免密；仅当本机服务开启鉴权时填写", tw: "預設留空免密；僅當本機服務開啟驗證時填寫",
		en: "Leave blank if unauthenticated; only needed when local auth is enabled",
		ja: "認証なしの場合は空欄；ローカル認証有効時のみ入力", de: "Leer lassen ohne Auth; nur bei lokaler Auth ausfüllen",
		ko: "인증이 없으면 비워 두세요. 로컬 인증 사용 시에만 입력", es: "Déjalo vacío sin auth; solo si activaste auth local",
		fr: "Laissez vide sans auth ; requis uniquement si l'auth locale est activée",
	},
	"local_optional_token_note": {
		zh: "独立存入系统钥匙串，绝不与云端密钥混用；仅发往本机对应端口（不校验本机监听进程身份）。",
		tw: "獨立存入系統鑰匙圈，絕不與雲端金鑰混用；僅發往本機對應埠（不校驗本機監聽行程身分）。",
		en: "Stored in an isolated OS Keychain slot (never shared with cloud keys) and sent only to this loopback port (does not authenticate peer PID).",
		ja: "独立した OS キーチェーンに保存（クラウドキー非共有）。本機ポート専用（待受プロセス認証は行いません）。",
		de: "Isoliert im OS-Schlüsselbund gespeichert (nie mit Cloud-Keys geteilt), nur für diesen Loopback-Port.",
		ko: "독립 OS 키체인 슬롯에 저장(클라우드 키 비공유)되며 해당 루프백 포트로만 전송됩니다.",
		es: "Guardado de forma aislada en el llavero (nunca mezclado con claves cloud), solo para este puerto local.",
		fr: "Stocké isolément dans le trousseau (jamais partagé avec les clés cloud), uniquement pour ce port local.",
	},
	"stt_lemonade_local": {
		zh: "Lemonade 本地语音", tw: "Lemonade 本機語音", en: "Lemonade Local STT", ja: "Lemonade ローカル STT",
		de: "Lemonade Lokal-STT", ko: "Lemonade 로컬 STT", es: "Lemonade STT local", fr: "Lemonade STT local",
	},
	"tts_lemonade_local": {
		zh: "Lemonade 本地播报", tw: "Lemonade 本機播報", en: "Lemonade Local TTS", ja: "Lemonade ローカル TTS",
		de: "Lemonade Lokal-TTS", ko: "Lemonade 로컬 TTS", es: "Lemonade TTS local", fr: "Lemonade TTS local",
	},
	"tts_openai_preset": {
		zh: "OpenAI TTS", tw: "OpenAI TTS", en: "OpenAI TTS", ja: "OpenAI TTS",
		de: "OpenAI TTS", ko: "OpenAI TTS", es: "OpenAI TTS", fr: "OpenAI TTS",
	},
	"stt_confirm_short_title": {
		zh: "短语音填入输入框确认（防误触发）", tw: "短語音填入輸入框確認（防誤觸發）", en: "Confirm short STT transcripts in Quick Input",
		ja: "短い音声認識結果は入力欄で確認", de: "Kurze STT-Transkripte vor dem Senden bestätigen", ko: "짧은 음성 인식 결과 입력창에서 확인",
		es: "Confirmar transcripciones STT cortas antes de enviar", fr: "Confirmer les transcriptions STT courtes avant envoi",
	},
	"local_omlx_endpoint_label": {
		zh: "本机地址", tw: "本機位址", en: "Loopback URL", ja: "ローカル URL",
		de: "Loopback-URL", ko: "루프백 URL", es: "URL local", fr: "URL locale",
	},
}

func v050Label(lang Language, key string) string {
	if e, ok := v050Dict[key]; ok {
		return e.pick(lang)
	}
	return key
}

func unsavedKeyDraftHint(lang Language) string {
	return v050Label(lang, "unsaved_key_draft_hint")
}

func hideFromScreenShareCopy(lang Language) (string, string) {
	return v050Label(lang, "stealth_title"), v050Label(lang, "stealth_desc")
}
