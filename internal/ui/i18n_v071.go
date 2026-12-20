package ui

import (
	"fmt"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
)

// v071I18nDict centralizes Wave 3 8-language UI strings outside i18n_v070.go so
// LiveBar, Quick Settings, Sandbox Preview, and runtime status messages stay fully localized.
var v071I18nDict = map[string]locale8{
	// --- LiveBar compact island & drag handle ---
	"expand_livebar": {
		zh: "展开 Dive Makeup",
		tw: "展開 Dive Makeup",
		en: "Expand Dive Makeup",
		ja: "Dive Makeup を展開",
		de: "Dive Makeup erweitern",
		ko: "Dive Makeup 펼치기",
		es: "Expandir Dive Makeup",
		fr: "Déplier Dive Makeup",
	},
	"collapse_mini_orb": {
		zh: "收起为悬浮球",
		tw: "收合為懸浮球",
		en: "Collapse to mini orb",
		ja: "ミニオーブに折りたたむ",
		de: "Auf Mini-Kugel einklappen",
		ko: "미니 오브로 접기",
		es: "Contraer a mini orbe",
		fr: "Réduire en mini orbe",
	},
	"ask_placeholder": {
		zh: "问我...",
		tw: "問我…",
		en: "Ask Dive...",
		ja: "質問する…",
		de: "Frag Dive…",
		ko: "질문하기…",
		es: "Pregunta…",
		fr: "Demander…",
	},
	"quick_settings_btn": {
		zh: "快捷设置",
		tw: "快捷設定",
		en: "Quick Settings",
		ja: "クイック設定",
		de: "Schnelleinstellungen",
		ko: "빠른 설정",
		es: "Ajustes rápidos",
		fr: "Réglages rapides",
	},
	"drag_floating_bar": {
		zh: "拖动悬浮条",
		tw: "拖曳懸浮條",
		en: "Drag floating bar",
		ja: "フローティングバーを移動",
		de: "Schwebende Leiste ziehen",
		ko: "플로팅 바 이동",
		es: "Arrastrar barra flotante",
		fr: "Déplacer la barre flottante",
	},

	// --- Quick Settings provider display names ---
	"provider_bailian_name": {
		zh: "阿里云百炼",
		tw: "阿里雲百煉",
		en: "Alibaba Cloud Bailian",
		ja: "Alibaba Cloud 百煉",
		de: "Alibaba Cloud Bailian",
		ko: "Alibaba Cloud Bailian",
		es: "Alibaba Cloud Bailian",
		fr: "Alibaba Cloud Bailian",
	},

	// --- Sandbox Preview titles (without redundant Offline Sandbox suffix) ---
	"sandbox_title_flyer": {
		zh: "海报纠错标注",
		tw: "海報糾錯標註",
		en: "Workshop Flyer Markup",
		ja: "ポスター修正マークアップ",
		de: "Workshop-Flyer-Markierung",
		ko: "워크숍 포스터 오류 표시",
		es: "Corrección de cartel",
		fr: "Annotation d'affiche",
	},
	"sandbox_title_guide_finder": {
		zh: "控件导航定位",
		tw: "控制項導覽定位",
		en: "Control Panel Guide Finder",
		ja: "コントロールナビゲーション",
		de: "Bedienfeld-Navigation",
		ko: "제어판 탐색 가이드",
		es: "Localizador de controles",
		fr: "Repérage de commandes",
	},
	"sandbox_title_mock_form": {
		zh: "表单只读稽核",
		tw: "表單唯讀稽核",
		en: "Expense Form Audit",
		ja: "経費フォーム読み取り専用監査",
		de: "Spesenformular-Prüfung",
		ko: "경비 양식 읽기 전용 점검",
		es: "Revisión de formulario de gastos",
		fr: "Audit de note de frais",
	},
	"sandbox_headline_flyer": {
		zh: "社区咖啡手冲工作坊",
		tw: "社群咖啡手沖工作坊",
		en: "Community Coffee Workshop",
		ja: "コミュニティ・コーヒーワークショップ",
		de: "Community-Kaffee-Workshop",
		ko: "커뮤니티 커피 워크숍",
		es: "Taller comunitario de café",
		fr: "Atelier café communautaire",
	},
	"sandbox_headline_guide_finder": {
		zh: "播客调音台",
		tw: "Podcast 調音台",
		en: "Podcast Desk",
		ja: "ポッドキャストミキサー",
		de: "Podcast-Mischpult",
		ko: "팟캐스트 믹서",
		es: "Mesa de pódcast",
		fr: "Console podcast",
	},
	"sandbox_headline_mock_form": {
		zh: "团队差旅报销单",
		tw: "團隊差旅報銷單",
		en: "Team Travel Expenses",
		ja: "チーム出張経費精算書",
		de: "Team-Reisekostenabrechnung",
		ko: "팀 출장 경비 정산서",
		es: "Gastos de viaje del equipo",
		fr: "Note de frais d'équipe",
	},
	"sandbox_target_fallback_fmt": {
		zh: "目标 %d",
		tw: "目標 %d",
		en: "Target %d",
		ja: "対象 %d",
		de: "Ziel %d",
		ko: "대상 %d",
		es: "Objetivo %d",
		fr: "Cible %d",
	},

	// --- Runtime status & Quick Settings / IslandSheet notices (used by app.go Wave 2B-3) ---
	"budget_summary_cap_fmt": {
		zh: "最长 %d 分钟 · 上限 $%.2f",
		tw: "最長 %d 分鐘 · 上限 $%.2f",
		en: "Max %d min · Cap $%.2f",
		ja: "最大 %d 分 · 上限 $%.2f",
		de: "Max. %d Min. · Limit $%.2f",
		ko: "최대 %d분 · 한도 $%.2f",
		es: "Máx. %d min · Límite $%.2f",
		fr: "Max %d min · Plafond $%.2f",
	},
	"budget_summary_local_fmt": {
		zh: "最长 %d 分钟 · 本地统计",
		tw: "最長 %d 分鐘 · 本機統計",
		en: "Max %d min · Local tracking",
		ja: "最大 %d 分 · ローカル集計",
		de: "Max. %d Min. · Lokal erfasst",
		ko: "최대 %d분 · 로컬 집계",
		es: "Máx. %d min · Seguimiento local",
		fr: "Max %d min · Suivi local",
	},
	"err_need_api_key_fmt": {
		zh: "请先为 %s 配置 API 密钥。",
		tw: "請先為 %s 設定 API 金鑰。",
		en: "Add an API key for %s first.",
		ja: "先に %s の API キーを設定してください。",
		de: "Bitte zuerst einen API-Schlüssel für %s hinzufügen.",
		ko: "먼저 %s API 키를 설정해 주세요.",
		es: "Añade primero una clave API para %s.",
		fr: "Ajoutez d'abord une clé API pour %s.",
	},
	"err_switch_failed_fmt": {
		zh: "切换失败（已保留当前会话）：%s",
		tw: "切換失敗（已保留目前工作階段）：%s",
		en: "Switch failed (current session kept): %s",
		ja: "切替に失敗しました（現在のセッションを維持）：%s",
		de: "Wechsel fehlgeschlagen (aktuelle Sitzung bleibt aktiv): %s",
		ko: "전환 실패 (현재 세션 유지됨): %s",
		es: "Error al cambiar (se mantiene la sesión actual): %s",
		fr: "Échec du changement (session actuelle conservée) : %s",
	},
	"status_switched_reconnect_fmt": {
		zh: "已切换至 %s · 请点击开始或按快捷键重新连接",
		tw: "已切換至 %s · 請點擊開始或按快速鍵重新連線",
		en: "Switched to %s · Press hotkey or mic to reconnect",
		ja: "%s に切り替えました · ホットキーまたはマイクで再接続してください",
		de: "Zu %s gewechselt · Zum Neuverbinden Kurzbefehl oder Mikrofon drücken",
		ko: "%s(으)로 전환되었습니다 · 단축키 또는 마이크를 눌러 다시 연결하세요",
		es: "Cambiado a %s · Pulsa el atajo o el micrófono para reconectar",
		fr: "Basculé vers %s · Appuyez sur le raccourci ou le micro pour reconnecter",
	},
	"status_mic_busy_other": {
		zh: "麦克风正在其他入口使用中",
		tw: "麥克風正在其他入口使用中",
		en: "Microphone is active from another control",
		ja: "マイクは別の操作パネルで使用中です",
		de: "Mikrofon ist in einem anderen Bereich aktiv",
		ko: "마이크가 다른 제어창에서 사용 중입니다",
		es: "El micrófono está activo en otro control",
		fr: "Le microphone est actif dans un autre contrôle",
	},
	"err_no_active_skill_next": {
		zh: "当前没有进行中的桌面技能",
		tw: "目前沒有進行中的桌面技能",
		en: "No active desktop skill to advance",
		ja: "進行中のデスクトップスキルがありません",
		de: "Kein aktiver Desktop-Skill zum Fortfahren",
		ko: "진행 중인 데스크톱 스킬이 없습니다",
		es: "No hay ninguna habilidad activa para avanzar",
		fr: "Aucune compétence active à faire avancer",
	},
	"err_no_active_skill_prev": {
		zh: "当前没有进行中的桌面技能",
		tw: "目前沒有進行中的桌面技能",
		en: "No active desktop skill to step back",
		ja: "戻れる進行中のデスクトップスキルがありません",
		de: "Kein aktiver Desktop-Skill zum Zurückgehen",
		ko: "이전으로 돌아갈 활성 데스크톱 스킬이 없습니다",
		es: "No hay ninguna habilidad activa para retroceder",
		fr: "Aucune compétence active à reculer",
	},
	"err_no_annotations_replay": {
		zh: "当前屏幕上没有可重放的标注",
		tw: "目前螢幕上沒有可重播的標註",
		en: "No active annotations to replay",
		ja: "再表示できる現在の注釈はありません",
		de: "Keine aktiven Markierungen zum Wiederholen",
		ko: "다시 재생할 활성 주석이 없습니다",
		es: "No hay anotaciones activas para repetir",
		fr: "Aucune annotation active à rejouer",
	},
	"status_session_already_active": {
		zh: "当前会话已在运行中",
		tw: "目前工作階段已在執行中",
		en: "Session is already active",
		ja: "セッションはすでに実行中です",
		de: "Sitzung ist bereits aktiv",
		ko: "세션이 이미 실행 중입니다",
		es: "La sesión ya está activa",
		fr: "La session est déjà active",
	},

	// --- Onboarding verification statuses (used by app.go Wave 2B-3) ---
	"onb_verify_unknown_platform_fmt": {
		zh: "未知平台：%s",
		tw: "未知平台：%s",
		en: "Unknown platform: %s",
		ja: "不明なプラットフォーム: %s",
		de: "Unbekannte Plattform: %s",
		ko: "알 수 없는 플랫폼: %s",
		es: "Plataforma desconocida: %s",
		fr: "Plateforme inconnue : %s",
	},
	"onb_verify_key_required_fmt": {
		zh: "请输入 %s 的 API 密钥",
		tw: "請輸入 %s 的 API 金鑰",
		en: "API key is required for %s",
		ja: "%s の API キーを入力してください",
		de: "API-Schlüssel für %s ist erforderlich",
		ko: "%s API 키가 필요합니다",
		es: "Se requiere una clave API para %s",
		fr: "Une clé API est requise pour %s",
	},
	"onb_verify_failed_fmt": {
		zh: "验证失败（原有配置未变更）：%s",
		tw: "驗證失敗（原有設定未變更）：%s",
		en: "Verification failed (existing config unchanged): %s",
		ja: "検証に失敗しました（既存の設定は未変更）：%s",
		de: "Überprüfung fehlgeschlagen (bestehende Konfiguration unverändert): %s",
		ko: "검증 실패 (기존 설정 유지됨): %s",
		es: "Error de verificación (configuración actual sin cambios): %s",
		fr: "Échec de la vérification (configuration existante inchangée) : %s",
	},
	"onb_verify_save_failed_fmt": {
		zh: "保存失败（原有配置未变更）：%s",
		tw: "儲存失敗（原有設定未變更）：%s",
		en: "Save failed (existing config unchanged): %s",
		ja: "保存に失敗しました（既存の設定は未変更）：%s",
		de: "Speichern fehlgeschlagen (bestehende Konfiguration unverändert): %s",
		ko: "저장 실패 (기존 설정 유지됨): %s",
		es: "Error al guardar (configuración actual sin cambios): %s",
		fr: "Échec de l'enregistrement (configuration existante inchangée) : %s",
	},
	"onb_verify_connected_fmt": {
		zh: "已连接 %s（%d 毫秒）",
		tw: "已連線 %s（%d 毫秒）",
		en: "Connected to %s (%dms)",
		ja: "%s に接続しました（%dms）",
		de: "Verbunden mit %s (%d ms)",
		ko: "%s에 연결됨 (%dms)",
		es: "Conectado a %s (%d ms)",
		fr: "Connecté à %s (%d ms)",
	},

	// --- Local loopback & CLI bridge diagnostics ---
	"onb_local_store_sub": {
		zh: "无需上传屏幕到云端，连接本机 Ollama / LM Studio / Lemonade / oMLX。",
		tw: "無需上傳螢幕到雲端，連接本機 Ollama / LM Studio / Lemonade / oMLX。",
		en: "Keep your screen private by connecting local Ollama, LM Studio, Lemonade, or oMLX.",
		ja: "画面をクラウドへ送信せず、ローカルの Ollama / LM Studio / Lemonade / oMLX に接続します。",
		de: "Ohne Cloud-Upload direkt mit lokalem Ollama, LM Studio, Lemonade oder oMLX verbinden.",
		ko: "화면을 클라우드에 올리지 않고 로컬 Ollama / LM Studio / Lemonade / oMLX에 연결하세요.",
		es: "Mantén tu pantalla privada conectando Ollama, LM Studio, Lemonade u oMLX locales.",
		fr: "Gardez votre écran privé en connectant Ollama, LM Studio, Lemonade ou oMLX en local.",
	},
	"local_err_bad_endpoint": {
		zh: "本机地址格式无效：仅支持 http://127.0.0.1、localhost 或 [::1]，且不能包含用户名、查询参数或片段。",
		tw: "本機位址格式無效：僅支援 http://127.0.0.1、localhost 或 [::1]，且不能包含使用者名稱、查詢參數或片段。",
		en: "Invalid local endpoint: only http://127.0.0.1, localhost, or [::1] without credentials, query parameters, or fragments is allowed.",
		ja: "ローカル接続先が無効です。認証情報・クエリ・フラグメントを含まない http://127.0.0.1、localhost、または [::1] のみ利用できます。",
		de: "Ungültige lokale Adresse: Erlaubt ist nur http://127.0.0.1, localhost oder [::1] ohne Zugangsdaten, Abfrageparameter oder Fragment.",
		ko: "잘못된 로컬 주소입니다. 인증 정보, 쿼리 또는 프래그먼트가 없는 http://127.0.0.1, localhost 또는 [::1]만 허용됩니다.",
		es: "Dirección local no válida: solo se permite http://127.0.0.1, localhost o [::1] sin credenciales, parámetros de consulta ni fragmentos.",
		fr: "Adresse locale invalide : seul http://127.0.0.1, localhost ou [::1] sans identifiants, paramètres ni fragment est autorisé.",
	},
	"cli_bridge_no_launcher": {
		zh: "当前窗口未连接启动器服务，无法验证或切换 CLI 桥接。",
		tw: "目前視窗未連線啟動器服務，無法驗證或切換 CLI 橋接。",
		en: "Launcher service is unavailable; cannot verify or enable this CLI bridge.",
		ja: "ランチャーサービスに接続できないため、CLI 連携を検証または有効化できません。",
		de: "Launcher-Dienst nicht verfügbar; CLI-Brücke kann nicht geprüft oder aktiviert werden.",
		ko: "런처 서비스에 연결할 수 없어 CLI 브리지를 검증하거나 활성화할 수 없습니다.",
		es: "El servicio lanzador no está disponible; no se puede verificar ni activar este puente CLI.",
		fr: "Service de lancement indisponible ; impossible de vérifier ou d'activer ce pont CLI.",
	},
	"cli_bridge_unverified_feedback": {
		zh: "CLI 只读验证未通过，未更改当前生效配置。",
		tw: "CLI 唯讀驗證未通過，未變更目前生效設定。",
		en: "CLI read-only verification failed; active configuration was kept unchanged.",
		ja: "CLI の読み取り専用検証に失敗したため、現在の設定は変更されませんでした。",
		de: "Schreibgeschützte CLI-Prüfung fehlgeschlagen; aktive Konfiguration blieb unverändert.",
		ko: "CLI 읽기 전용 검증에 실패하여 현재 설정은 변경되지 않았습니다.",
		es: "Falló la verificación de solo lectura de la CLI; se mantuvo la configuración activa.",
		fr: "Échec de la vérification en lecture seule du CLI ; la configuration active est conservée.",
	},
	"cli_bridge_pending_hint": {
		zh: "待只读验证通过后才会生效并写入配置。",
		tw: "待唯讀驗證通過後才會生效並寫入設定。",
		en: "Will activate and persist only after read-only verification succeeds.",
		ja: "読み取り専用検証に合格してから有効化・保存されます。",
		de: "Wird erst nach erfolgreicher schreibgeschützter Prüfung aktiviert und gespeichert.",
		ko: "읽기 전용 검증이 통과한 뒤에만 활성화되고 저장됩니다.",
		es: "Solo se activará y guardará cuando supere la verificación de solo lectura.",
		fr: "Ne sera activé et enregistré qu'après réussite de la vérification en lecture seule.",
	},
	"cli_bridge_apply_model_first": {
		zh: "请先点击「应用」验证此自定义模型，再继续下一步。",
		tw: "請先點擊「套用」驗證此自訂模型，再繼續下一步。",
		en: "Click Apply to verify this custom model before continuing.",
		ja: "続行する前に「適用」を押してこのカスタムモデルを検証してください。",
		de: "Klicken Sie auf Anwenden, um dieses benutzerdefinierte Modell zuerst zu prüfen.",
		ko: "계속하기 전에 적용을 눌러 이 사용자 지정 모델을 검증하세요.",
		es: "Pulsa Aplicar para verificar este modelo personalizado antes de continuar.",
		fr: "Cliquez sur Appliquer pour vérifier ce modèle personnalisé avant de continuer.",
	},

	// --- Windows UIPI elevation diagnostic hint ---
	"uipi_elevation_hint": {
		zh: "目标窗口正以管理员权限运行，Windows 安全隔离（UIPI）阻止了普通权限下的自动聚焦或输入。请以相同权限运行或手动切换该窗口。",
		tw: "目標視窗正以系統管理員權限執行，Windows 安全隔離（UIPI）阻止了一般權限下的自動聚焦或輸入。請以相同權限執行或手動切換該視窗。",
		en: "The target window is running elevated as administrator, so Windows UIPI blocks focus or input from a standard process. Match its elevation level or switch to it manually.",
		ja: "対象ウィンドウが管理者権限で実行されているため、Windows UIPI により通常権限からのフォーカスや操作が制限されています。同じ権限で実行するか手動で切り替えてください。",
		de: "Das Zielfenster läuft mit Administratorrechten. Die Windows-UIPI blockiert Fokus und Eingaben eines Standardprozesses. Starten Sie mit gleichen Rechten oder wechseln Sie manuell.",
		ko: "대상 창이 관리자 권한으로 실행 중이어서 Windows UIPI가 일반 권한의 포커스 및 입력을 차단합니다. 권한 수준을 맞추거나 직접 전환해 주세요.",
		es: "La ventana de destino se ejecuta con privilegios de administrador y Windows UIPI bloquea el foco o la entrada. Iguala el nivel de privilegios o cambia manualmente.",
		fr: "La fenêtre cible s'exécute en tant qu'administrateur ; la protection Windows UIPI bloque le focus et les entrées depuis un processus standard. Utilisez les mêmes droits ou basculez manuellement.",
	},
}

var sandboxTargetI18nDict = map[string]locale8{
	"issue-date": {
		zh: "无效日期（2 月 30 日）",
		tw: "無效日期（2 月 30 日）",
		en: "Invalid date (Feb 30)",
		ja: "無効な日付（2月30日）",
		de: "Ungültiges Datum (30. Feb.)",
		ko: "잘못된 날짜 (2월 30일)",
		es: "Fecha no válida (30 de feb.)",
		fr: "Date invalide (30 fév.)",
	},
	"issue-time": {
		zh: "倒置时间（14:00 - 13:00）",
		tw: "倒置時間（14:00 - 13:00）",
		en: "Reversed time (14:00 - 13:00)",
		ja: "逆転した時間（14:00 - 13:00）",
		de: "Vertauschte Zeit (14:00 - 13:00)",
		ko: "역전된 시간 (14:00 - 13:00)",
		es: "Hora invertida (14:00 - 13:00)",
		fr: "Horaire inversé (14:00 - 13:00)",
	},
	"issue-rsvp": {
		zh: "错误链接协议（htp://）",
		tw: "錯誤連結通訊協定（htp://）",
		en: "Broken RSVP URL (htp://)",
		ja: "不正なリンク形式（htp://）",
		de: "Fehlerhafter RSVP-Link (htp://)",
		ko: "잘못된 링크 프로토콜 (htp://)",
		es: "Enlace RSVP incorrecto (htp://)",
		fr: "Lien RSVP invalide (htp://)",
	},
	"ctrl-gain-trim": {
		zh: "输入增益（INPUT GAIN +0DB）",
		tw: "輸入增益（INPUT GAIN +0DB）",
		en: "Input Gain Trim (INPUT GAIN +0DB)",
		ja: "入力ゲイン（INPUT GAIN +0DB）",
		de: "Eingangsverstärkung (INPUT GAIN +0DB)",
		ko: "입력 게인 (INPUT GAIN +0DB)",
		es: "Ganancia de entrada (INPUT GAIN +0DB)",
		fr: "Gain d'entrée (INPUT GAIN +0DB)",
	},
	"ctrl-noise-gate": {
		zh: "降噪门限（NOISE GATE -42DB）",
		tw: "降噪門限（NOISE GATE -42DB）",
		en: "Noise Gate Threshold (NOISE GATE -42DB)",
		ja: "ノイズゲート（NOISE GATE -42DB）",
		de: "Noise-Gate-Schwelle (NOISE GATE -42DB)",
		ko: "노이즈 게이트 (NOISE GATE -42DB)",
		es: "Umbral Noise Gate (NOISE GATE -42DB)",
		fr: "Seuil Noise Gate (NOISE GATE -42DB)",
	},
	"ctrl-export-wav": {
		zh: "导出母带（EXPORT MASTER WAV）",
		tw: "匯出母帶（EXPORT MASTER WAV）",
		en: "Export Master (EXPORT MASTER WAV)",
		ja: "マスター書き出し（EXPORT MASTER WAV）",
		de: "Master exportieren (EXPORT MASTER WAV)",
		ko: "마스터 내보내기 (EXPORT MASTER WAV)",
		es: "Exportar máster (EXPORT MASTER WAV)",
		fr: "Exporter le master (EXPORT MASTER WAV)",
	},
	"form-currency": {
		zh: "无效币种代码（USX）",
		tw: "無效幣別代碼（USX）",
		en: "Invalid currency code (USX)",
		ja: "無効な通貨コード（USX）",
		de: "Ungültiger Währungscode (USX)",
		ko: "잘못된 통화 코드 (USX)",
		es: "Código de moneda inválido (USX)",
		fr: "Code devise invalide (USX)",
	},
	"form-amount": {
		zh: "负数报销总额（-420.00）",
		tw: "負數報銷總額（-420.00）",
		en: "Negative total amount (-420.00)",
		ja: "負の合計金額（-420.00）",
		de: "Negativer Gesamtbetrag (-420.00)",
		ko: "음수 총액 (-420.00)",
		es: "Importe total negativo (-420.00)",
		fr: "Montant total négatif (-420.00)",
	},
	"form-receipt": {
		zh: "缺少发票附件（MISSING）",
		tw: "缺少發票附件（MISSING）",
		en: "Missing receipt attachment (MISSING)",
		ja: "領収書添付なし（MISSING）",
		de: "Fehlender Beleg (MISSING)",
		ko: "영수증 첨부 누락 (MISSING)",
		es: "Falta recibo adjunto (MISSING)",
		fr: "Justificatif manquant (MISSING)",
	},
}

var activatedRoleI18nDict = map[config.ActivatedRoleCode]locale8{
	config.RoleCodeRealtimeVoiceScreen: {
		zh: "实时语音与看屏教学",
		tw: "即時語音與看螢幕教學",
		en: "Realtime voice & screen tutor",
		ja: "リアルタイム音声・画面ガイド",
		de: "Echtzeit-Sprach- & Bildschirm-Tutor",
		ko: "실시간 음성·화면 튜터",
		es: "Tutor de voz y pantalla en tiempo real",
		fr: "Tuteur vocal et écran en temps réel",
	},
	config.RoleCodePrimaryVision: {
		zh: "主视觉与对话",
		tw: "主視覺與對話",
		en: "Primary vision & chat",
		ja: "メイン視覚・対話",
		de: "Haupt-Vision & Chat",
		ko: "기본 비전 및 대화",
		es: "Visión principal y chat",
		fr: "Vision principale et chat",
	},
	config.RoleCodeVisionGrounding: {
		zh: "视觉理解与定位",
		tw: "視覺理解與定位",
		en: "Vision & grounding",
		ja: "視覚理解・位置特定",
		de: "Vision & Lokalisierung",
		ko: "시각 이해 및 위치 지정",
		es: "Visión y localización",
		fr: "Vision et repérage",
	},
	config.RoleCodeDecision: {
		zh: "决策路由",
		tw: "決策路由",
		en: "Decision routing",
		ja: "判断ルーティング",
		de: "Entscheidungs-Routing",
		ko: "판단 라우팅",
		es: "Enrutamiento de decisiones",
		fr: "Routage de décision",
	},
	config.RoleCodePlanner: {
		zh: "规划推理",
		tw: "規劃推理",
		en: "Planning & reasoning",
		ja: "計画・推論",
		de: "Planung & Analyse",
		ko: "계획 및 추론",
		es: "Planificación y razonamiento",
		fr: "Planification et raisonnement",
	},
	config.RoleCodeSpeechSTTTTS: {
		zh: "语音转写与合成",
		tw: "語音轉寫與合成",
		en: "Speech STT/TTS",
		ja: "音声認識・合成",
		de: "Spracherkennung & -ausgabe",
		ko: "음성 인식 및 합성",
		es: "Voz STT/TTS",
		fr: "Voix STT/TTS",
	},
	config.RoleCodeDoubaoVoiceOnly: {
		zh: "豆包实时语音",
		tw: "豆包即時語音",
		en: "Doubao realtime voice",
		ja: "Doubao リアルタイム音声",
		de: "Doubao-Echtzeitsprache",
		ko: "Doubao 실시간 음성",
		es: "Voz en tiempo real Doubao",
		fr: "Voix temps réel Doubao",
	},
	config.RoleCodeDoubaoArkOptional: {
		zh: "火山方舟规划模型（可选）",
		tw: "火山方舟規劃模型（可選）",
		en: "Volcengine Ark planner (optional)",
		ja: "Volcengine Ark プランナー（任意）",
		de: "Volcengine Ark-Planer (optional)",
		ko: "Volcengine Ark 플래너 (선택)",
		es: "Planificador Volcengine Ark (opcional)",
		fr: "Planificateur Volcengine Ark (optionnel)",
	},
}

// v071Label returns the localized string for key across all 8 concrete languages.
func v071Label(lang Language, key string) string {
	entry, ok := v071I18nDict[key]
	if !ok {
		return key
	}
	return entry.pick(lang)
}

// localizedPrefixAdvisory maps a structured config.PrefixAdvisoryCode to its 8-language UI hint,
// reusing the canonical v070 copy entries to keep a single source of truth.
func localizedPrefixAdvisory(lang Language, code config.PrefixAdvisoryCode) string {
	v := v070For(lang)
	switch code {
	case config.PrefixAdvisoryBailianCodingPlan:
		return v.OnbHintBailianCodingPlan
	case config.PrefixAdvisoryGemini:
		return v.OnbHintGemini
	case config.PrefixAdvisoryOpenRouter:
		return v.OnbHintOpenRouter
	case config.PrefixAdvisoryOpenAIProj:
		return v.OnbHintOpenAIProj
	case config.PrefixAdvisoryAnthropic:
		return v.OnbHintAnthropic
	case config.PrefixAdvisoryGroq:
		return v.OnbHintGroq
	case config.PrefixAdvisorySharedSK:
		return v.OnbHintSharedSK
	default:
		return ""
	}
}

// localizedActivatedRole returns the 8-language label for a structured config.ActivatedRoleCode.
func localizedActivatedRole(lang Language, code config.ActivatedRoleCode) string {
	entry, ok := activatedRoleI18nDict[code]
	if !ok {
		return string(code)
	}
	return entry.pick(lang)
}

// localizedBudgetSummary formats the session budget/duration guardrail summary across all 8 languages.
func localizedBudgetSummary(lang Language, b config.BudgetConfig) string {
	if b.HardCostLimitUSD > 0 {
		return fmt.Sprintf(v071Label(lang, "budget_summary_cap_fmt"), b.MaxSessionMinutes, b.HardCostLimitUSD)
	}
	return fmt.Sprintf(v071Label(lang, "budget_summary_local_fmt"), b.MaxSessionMinutes)
}

// localizedOnboardingVerifyStatus formats Onboarding platform verification/save/connect messages
// across all 8 languages. Supported kinds: "unknown_platform", "key_required", "verify_failed",
// "save_failed", "connected".
func localizedOnboardingVerifyStatus(lang Language, kind, platformName, detail string, latencyMS int64) string {
	switch kind {
	case "unknown_platform":
		return fmt.Sprintf(v071Label(lang, "onb_verify_unknown_platform_fmt"), platformName)
	case "key_required":
		return fmt.Sprintf(v071Label(lang, "onb_verify_key_required_fmt"), platformName)
	case "verify_failed":
		return fmt.Sprintf(v071Label(lang, "onb_verify_failed_fmt"), detail)
	case "save_failed":
		return fmt.Sprintf(v071Label(lang, "onb_verify_save_failed_fmt"), detail)
	case "connected":
		return fmt.Sprintf(v071Label(lang, "onb_verify_connected_fmt"), platformName, latencyMS)
	default:
		return detail
	}
}

// localizedElevationUIPIHint returns the 8-language advisory shown when Windows UIPI blocks
// focusing or sending input to an elevated target window.
func localizedElevationUIPIHint(lang Language) string {
	return v071Label(lang, "uipi_elevation_hint")
}

func localizedSandboxTitle(id string, lang Language) string {
	switch id {
	case tutor.SandboxGuideFinderID:
		return v071Label(lang, "sandbox_title_guide_finder")
	case tutor.SandboxMockFormID:
		return v071Label(lang, "sandbox_title_mock_form")
	case tutor.SandboxFlyerAnnotateID:
		return v071Label(lang, "sandbox_title_flyer")
	default:
		return ""
	}
}

func localizedSandboxHeadline(id string, lang Language) string {
	switch id {
	case tutor.SandboxGuideFinderID:
		return v071Label(lang, "sandbox_headline_guide_finder")
	case tutor.SandboxMockFormID:
		return v071Label(lang, "sandbox_headline_mock_form")
	default:
		return v071Label(lang, "sandbox_headline_flyer")
	}
}

func localizedSandboxTargetLabel(targetID string, idx int, lang Language) string {
	if entry, ok := sandboxTargetI18nDict[targetID]; ok {
		return entry.pick(lang)
	}
	return fmt.Sprintf(v071Label(lang, "sandbox_target_fallback_fmt"), idx+1)
}
