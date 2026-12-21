package ui

// v076Copy centralizes all v0.7.6 user-facing strings across LiveBar, QuickInput,
// Control Center sidebar, Quick Settings, privacy/execution cards, and macOS
// execution permission prompts for all 8 supported concrete languages.
type v076Copy struct {
	// --- Short mode badges (LiveBar & QuickInput) ---
	ModeBadgeAuto     string
	ModeBadgeApproval string
	ModeBadgeReadOnly string

	// --- Mode & approval labels (Control Center sidebar, QuickSettings, Privacy & Budget card) ---
	ExecCardTitle        string
	ExecCardDesc         string
	ExecModeLabel        string
	ExecModeAuto         string
	ExecModeAutoDesc     string
	ExecModeApproval     string
	ExecModeApprovalDesc string
	ExecModeReadOnly     string
	ExecModeReadOnlyDesc string
	ApprovalTierLabel    string
	TierRelaxedSafe      string
	TierStandard         string
	TierStrict           string
	ExecHardFloorNote    string
	ExecMASReadOnlyNote  string

	// --- Sidebar & QuickSettings short status ---
	SidebarAuto      string
	SidebarApproval  string
	QSSafetyAuto     string
	QSSafetyApproval string

	// --- macOS execution permission prompt (one-click jump + retry) ---
	PermNeededBannerTitle       string
	PermNeededAccessibilityDesc string
	PermNeededInputMonDesc      string
	PermNeededBothDesc          string
	OpenAccessibilityBtn        string
	OpenInputMonBtn             string
	RetryExecBtn                string
	AccessAccessibilityLabel    string
	AccessInputMonLabel         string
	AccessExecPermSub           string
}

var v076Catalog = map[Language]v076Copy{
	LangZH: {
		ModeBadgeAuto:     "AI 自动",
		ModeBadgeApproval: "审批",
		ModeBadgeReadOnly: "只读",

		ExecCardTitle:        "操作模式与安全审批",
		ExecCardDesc:         "直发版默认以 AI 自动操作模式启动，常规步骤顺畅执行，敏感操作仍严格触发安全底线。",
		ExecModeLabel:        "启动与运行模式",
		ExecModeAuto:         "AI 自动操作",
		ExecModeAutoDesc:     "常规点击与输入免确认，敏感动作仍触发审批",
		ExecModeApproval:     "审批执行",
		ExecModeApprovalDesc: "执行前按审批策略弹出确认窗",
		ExecModeReadOnly:     "只读引导",
		ExecModeReadOnlyDesc: "仅看屏与画框引导，不操作鼠标键盘",
		ApprovalTierLabel:    "审批策略",
		TierRelaxedSafe:      "安全底线自动",
		TierStandard:         "标准审批",
		TierStrict:           "严格逐项审批",
		ExecHardFloorNote:    "密码、支付、删除/发送、关闭窗口与终端回车始终受安全底线保护；随时按 Esc 或移动鼠标即可接管。",
		ExecMASReadOnlyNote:  "App Store 版出于沙盒合规仅提供只读引导模式，不启用桌面操作执行。",

		SidebarAuto:      "AI 自动操作",
		SidebarApproval:  "AI 审批操作",
		QSSafetyAuto:     "AI 自动操作（安全底线开启）",
		QSSafetyApproval: "AI 审批操作",

		PermNeededBannerTitle:       "需要 macOS 系统授权才能操作电脑",
		PermNeededAccessibilityDesc: "请在系统设置中勾选 Dive Makeup 的「辅助功能」。",
		PermNeededInputMonDesc:      "请在系统设置中勾选 Dive Makeup 的「输入监控」。",
		PermNeededBothDesc:          "请在系统设置中勾选 Dive Makeup 的「辅助功能」和「输入监控」。",
		OpenAccessibilityBtn:        "打开辅助功能设置",
		OpenInputMonBtn:             "打开输入监控设置",
		RetryExecBtn:                "重试启用 AI 操作",
		AccessAccessibilityLabel:    "辅助功能",
		AccessInputMonLabel:         "输入监控",
		AccessExecPermSub:           "用于 AI 操作",
	},
	LangEN: {
		ModeBadgeAuto:     "AI Auto",
		ModeBadgeApproval: "Approval",
		ModeBadgeReadOnly: "Read-Only",

		ExecCardTitle:        "Execution Mode & Safety",
		ExecCardDesc:         "Direct builds launch into AI Auto mode so routine steps run smoothly while hard safety floors stay active.",
		ExecModeLabel:        "Operating Mode",
		ExecModeAuto:         "AI Auto-Operate",
		ExecModeAutoDesc:     "Normal clicks & typing run automatically; sensitive actions still ask",
		ExecModeApproval:     "Approval Mode",
		ExecModeApprovalDesc: "Prompts for confirmation based on approval tier",
		ExecModeReadOnly:     "Read-Only Tutor",
		ExecModeReadOnlyDesc: "Screen viewing & annotations only; no input injection",
		ApprovalTierLabel:    "Approval Tier",
		TierRelaxedSafe:      "Auto (Safe Floor)",
		TierStandard:         "Standard",
		TierStrict:           "Strict",
		ExecHardFloorNote:    "Passwords, payments, delete/send, closing windows, and terminal Enter are always protected by hard safety floors; press Esc or move the mouse anytime to take over.",
		ExecMASReadOnlyNote:  "The App Store build provides Read-Only Tutor mode only for sandbox compliance; desktop input execution is disabled.",

		SidebarAuto:      "AI Auto",
		SidebarApproval:  "AI Approval",
		QSSafetyAuto:     "AI Auto-Operate (Safe Floor On)",
		QSSafetyApproval: "AI Approval Mode",

		PermNeededBannerTitle:       "macOS permission required to control your Mac",
		PermNeededAccessibilityDesc: "Enable Dive Makeup under Accessibility in System Settings.",
		PermNeededInputMonDesc:      "Enable Dive Makeup under Input Monitoring in System Settings.",
		PermNeededBothDesc:          "Enable Dive Makeup under Accessibility and Input Monitoring in System Settings.",
		OpenAccessibilityBtn:        "Open Accessibility Settings",
		OpenInputMonBtn:             "Open Input Monitoring Settings",
		RetryExecBtn:                "Retry Enabling AI Control",
		AccessAccessibilityLabel:    "Accessibility",
		AccessInputMonLabel:         "Input Monitoring",
		AccessExecPermSub:           "For AI control",
	},
	LangZHTW: {
		ModeBadgeAuto:     "AI 自動",
		ModeBadgeApproval: "審批",
		ModeBadgeReadOnly: "唯讀",

		ExecCardTitle:        "操作模式與安全審批",
		ExecCardDesc:         "直發版預設以 AI 自動操作模式啟動，一般步驟流暢執行，敏感操作仍嚴格觸發安全底線。",
		ExecModeLabel:        "啟動與執行模式",
		ExecModeAuto:         "AI 自動操作",
		ExecModeAutoDesc:     "一般點擊與輸入免確認，敏感動作仍觸發審批",
		ExecModeApproval:     "審批執行",
		ExecModeApprovalDesc: "執行前依審批策略彈出確認視窗",
		ExecModeReadOnly:     "唯讀引導",
		ExecModeReadOnlyDesc: "僅看畫面與畫框引導，不操作滑鼠鍵盤",
		ApprovalTierLabel:    "審批策略",
		TierRelaxedSafe:      "安全底線自動",
		TierStandard:         "標準審批",
		TierStrict:           "嚴格逐項審批",
		ExecHardFloorNote:    "密碼、付款、刪除/傳送、關閉視窗與終端機 Enter 始終受安全底線保護；隨時按 Esc 或移動滑鼠即可接管。",
		ExecMASReadOnlyNote:  "App Store 版基於沙盒合規僅提供唯讀引導模式，不啟用桌面操作執行。",

		SidebarAuto:      "AI 自動操作",
		SidebarApproval:  "AI 審批操作",
		QSSafetyAuto:     "AI 自動操作（安全底線開啟）",
		QSSafetyApproval: "AI 審批操作",

		PermNeededBannerTitle:       "需要 macOS 系統授權才能操作電腦",
		PermNeededAccessibilityDesc: "請在系統設定中勾選 Dive Makeup 的「輔助使用」。",
		PermNeededInputMonDesc:      "請在系統設定中勾選 Dive Makeup 的「輸入監控」。",
		PermNeededBothDesc:          "請在系統設定中勾選 Dive Makeup 的「輔助使用」與「輸入監控」。",
		OpenAccessibilityBtn:        "開啟輔助使用設定",
		OpenInputMonBtn:             "開啟輸入監控設定",
		RetryExecBtn:                "重試啟用 AI 操作",
		AccessAccessibilityLabel:    "輔助使用",
		AccessInputMonLabel:         "輸入監控",
		AccessExecPermSub:           "用於 AI 操作",
	},
	LangJA: {
		ModeBadgeAuto:     "AI 自動",
		ModeBadgeApproval: "承認",
		ModeBadgeReadOnly: "読取専用",

		ExecCardTitle:        "操作モードと安全承認",
		ExecCardDesc:         "直接配布版は AI 自動操作モードで起動し、通常の操作は自動実行しつつ厳格な安全ガードを維持します。",
		ExecModeLabel:        "起動・実行モード",
		ExecModeAuto:         "AI 自動操作",
		ExecModeAutoDesc:     "通常のクリックや入力は自動実行し、機密操作のみ承認を求めます",
		ExecModeApproval:     "承認実行",
		ExecModeApprovalDesc: "承認ポリシーに応じて実行前に確認ダイアログを表示します",
		ExecModeReadOnly:     "読み取り専用ガイド",
		ExecModeReadOnlyDesc: "画面確認と枠表示の案内のみを行い、マウスやキーボードは操作しません",
		ApprovalTierLabel:    "承認ポリシー",
		TierRelaxedSafe:      "自動（安全ガード有効）",
		TierStandard:         "標準承認",
		TierStrict:           "厳格（都度承認）",
		ExecHardFloorNote:    "パスワード、支払い、削除/送信、ウィンドウ終了、ターミナルの Enter は常に安全ガードで保護されます。Esc キーまたはマウス移動でいつでも引き継げます。",
		ExecMASReadOnlyNote:  "App Store 版はサンドボックス規約のため読み取り専用ガイドのみ提供し、デスクトップ操作の実行は無効です。",

		SidebarAuto:      "AI 自動操作",
		SidebarApproval:  "AI 承認操作",
		QSSafetyAuto:     "AI 自動操作（安全ガード有効）",
		QSSafetyApproval: "AI 承認操作",

		PermNeededBannerTitle:       "パソコンを操作するには macOS の権限が必要です",
		PermNeededAccessibilityDesc: "システム設定の「アクセシビリティ」で Dive Makeup を有効にしてください。",
		PermNeededInputMonDesc:      "システム設定の「入力監視」で Dive Makeup を有効にしてください。",
		PermNeededBothDesc:          "システム設定の「アクセシビリティ」と「入力監視」で Dive Makeup を有効にしてください。",
		OpenAccessibilityBtn:        "アクセシビリティ設定を開く",
		OpenInputMonBtn:             "入力監視設定を開く",
		RetryExecBtn:                "AI 操作の有効化を再試行",
		AccessAccessibilityLabel:    "アクセシビリティ",
		AccessInputMonLabel:         "入力監視",
		AccessExecPermSub:           "AI 操作に使用",
	},
	LangDE: {
		ModeBadgeAuto:     "KI Auto",
		ModeBadgeApproval: "Freigabe",
		ModeBadgeReadOnly: "Nur Lesen",

		ExecCardTitle:        "Ausführungsmodus & Sicherheit",
		ExecCardDesc:         "Direkt-Builds starten im KI-Auto-Modus für reibungslose Routineschritte bei aktivem Sicherheitsnetz.",
		ExecModeLabel:        "Betriebsmodus",
		ExecModeAuto:         "KI-Automatik",
		ExecModeAutoDesc:     "Normale Klicks & Eingaben laufen automatisch; sensible Aktionen fragen nach",
		ExecModeApproval:     "Freigabemodus",
		ExecModeApprovalDesc: "Fragt vor der Ausführung gemäß Freigabestufe nach Bestätigung",
		ExecModeReadOnly:     "Nur-Lesen-Assistent",
		ExecModeReadOnlyDesc: "Nur Bildschirmansicht & Markierungen, keine Eingabesteuerung",
		ApprovalTierLabel:    "Freigabestufe",
		TierRelaxedSafe:      "Auto (Sicherheitsbasis)",
		TierStandard:         "Standard",
		TierStrict:           "Strikt",
		ExecHardFloorNote:    "Passwörter, Zahlungen, Löschen/Senden, Fensterschließen und Terminal-Enter sind immer geschützt; jederzeit Esc drücken oder Maus bewegen, um zu übernehmen.",
		ExecMASReadOnlyNote:  "Die App-Store-Version bietet aus Sandbox-Gründen nur den Nur-Lesen-Modus ohne Desktop-Steuerung.",

		SidebarAuto:      "KI-Auto",
		SidebarApproval:  "KI-Freigabe",
		QSSafetyAuto:     "KI-Automatik (Sicherheit aktiv)",
		QSSafetyApproval: "KI-Freigabemodus",

		PermNeededBannerTitle:       "macOS-Berechtigung zur Steuerung erforderlich",
		PermNeededAccessibilityDesc: "Aktiviere Dive Makeup in den Systemeinstellungen unter „Bedienungshilfen“.",
		PermNeededInputMonDesc:      "Aktiviere Dive Makeup in den Systemeinstellungen unter „Eingabeüberwachung“.",
		PermNeededBothDesc:          "Aktiviere Dive Makeup in den Systemeinstellungen unter „Bedienungshilfen“ und „Eingabeüberwachung“.",
		OpenAccessibilityBtn:        "Bedienungshilfen öffnen",
		OpenInputMonBtn:             "Eingabeüberwachung öffnen",
		RetryExecBtn:                "KI-Steuerung erneut aktivieren",
		AccessAccessibilityLabel:    "Bedienungshilfen",
		AccessInputMonLabel:         "Eingabeüberwachung",
		AccessExecPermSub:           "Für KI-Steuerung",
	},
	LangKO: {
		ModeBadgeAuto:     "AI 자동",
		ModeBadgeApproval: "승인",
		ModeBadgeReadOnly: "읽기 전용",

		ExecCardTitle:        "작업 모드 및 안전 승인",
		ExecCardDesc:         "직접 배포판은 AI 자동 모드로 시작하며, 일반 작업은 원활히 실행하고 핵심 안전선은 항상 유지합니다.",
		ExecModeLabel:        "실행 모드",
		ExecModeAuto:         "AI 자동 조작",
		ExecModeAutoDesc:     "일반 클릭과 입력은 자동 실행하며, 민감한 작업은 승인을 요청합니다",
		ExecModeApproval:     "승인 실행",
		ExecModeApprovalDesc: "승인 정책에 따라 실행 전 확인 창을 표시합니다",
		ExecModeReadOnly:     "읽기 전용 안내",
		ExecModeReadOnlyDesc: "화면 보기와 강조 표시만 제공하며 마우스·키보드는 조작하지 않습니다",
		ApprovalTierLabel:    "승인 정책",
		TierRelaxedSafe:      "자동 (안전선 유지)",
		TierStandard:         "표준 승인",
		TierStrict:           "엄격 승인",
		ExecHardFloorNote:    "비밀번호, 결제, 삭제/전송, 창 닫기, 터미널 Enter는 항상 안전선으로 보호됩니다. 언제든 Esc를 누르거나 마우스를 움직여 제어권을 가져올 수 있습니다.",
		ExecMASReadOnlyNote:  "App Store 버전은 샌드박스 정책상 읽기 전용 안내 모드만 제공하며 데스크톱 조작을 지원하지 않습니다.",

		SidebarAuto:      "AI 자동 조작",
		SidebarApproval:  "AI 승인 조작",
		QSSafetyAuto:     "AI 자동 조작 (안전선 켜짐)",
		QSSafetyApproval: "AI 승인 조작",

		PermNeededBannerTitle:       "컴퓨터를 조작하려면 macOS 권한이 필요합니다",
		PermNeededAccessibilityDesc: "시스템 설정의 '손쉬운 사용'에서 Dive Makeup을 허용해 주세요.",
		PermNeededInputMonDesc:      "시스템 설정의 '입력 모니터링'에서 Dive Makeup을 허용해 주세요.",
		PermNeededBothDesc:          "시스템 설정의 '손쉬운 사용' 및 '입력 모니터링'에서 Dive Makeup을 허용해 주세요.",
		OpenAccessibilityBtn:        "손쉬운 사용 설정 열기",
		OpenInputMonBtn:             "입력 모니터링 설정 열기",
		RetryExecBtn:                "AI 조작 다시 시도",
		AccessAccessibilityLabel:    "손쉬운 사용",
		AccessInputMonLabel:         "입력 모니터링",
		AccessExecPermSub:           "AI 조작에 사용",
	},
	LangES: {
		ModeBadgeAuto:     "IA Auto",
		ModeBadgeApproval: "Aprobación",
		ModeBadgeReadOnly: "Solo lectura",

		ExecCardTitle:        "Modo de ejecución y seguridad",
		ExecCardDesc:         "Las compilaciones directas inician en modo IA Auto para agilizar tareas rutinarias manteniendo activas las salvaguardas críticas.",
		ExecModeLabel:        "Modo operativo",
		ExecModeAuto:         "Auto-operación IA",
		ExecModeAutoDesc:     "Los clics y escrituras normales se ejecutan solos; las acciones sensibles piden confirmación",
		ExecModeApproval:     "Modo de aprobación",
		ExecModeApprovalDesc: "Solicita confirmación antes de ejecutar según el nivel de aprobación",
		ExecModeReadOnly:     "Tutor de solo lectura",
		ExecModeReadOnlyDesc: "Solo vista de pantalla y anotaciones; sin inyección de entrada",
		ApprovalTierLabel:    "Nivel de aprobación",
		TierRelaxedSafe:      "Auto (base segura)",
		TierStandard:         "Estándar",
		TierStrict:           "Estricto",
		ExecHardFloorNote:    "Contraseñas, pagos, borrar/enviar, cerrar ventanas y Enter en terminal siempre están protegidos; pulsa Esc o mueve el ratón en cualquier momento para tomar el control.",
		ExecMASReadOnlyNote:  "La versión de App Store solo ofrece modo de solo lectura por cumplimiento del sandbox; la ejecución de escritorio está desactivada.",

		SidebarAuto:      "IA Auto",
		SidebarApproval:  "IA Aprobación",
		QSSafetyAuto:     "Auto-operación IA (base segura activa)",
		QSSafetyApproval: "Modo IA con aprobación",

		PermNeededBannerTitle:       "Se requiere permiso de macOS para controlar el equipo",
		PermNeededAccessibilityDesc: "Activa Dive Makeup en «Accesibilidad» dentro de Ajustes del Sistema.",
		PermNeededInputMonDesc:      "Activa Dive Makeup en «Monitorización de entrada» dentro de Ajustes del Sistema.",
		PermNeededBothDesc:          "Activa Dive Makeup en «Accesibilidad» y «Monitorización de entrada» en Ajustes del Sistema.",
		OpenAccessibilityBtn:        "Abrir Accesibilidad",
		OpenInputMonBtn:             "Abrir Monitorización de entrada",
		RetryExecBtn:                "Reintentar control IA",
		AccessAccessibilityLabel:    "Accesibilidad",
		AccessInputMonLabel:         "Monitorización de entrada",
		AccessExecPermSub:           "Para control IA",
	},
	LangFR: {
		ModeBadgeAuto:     "IA Auto",
		ModeBadgeApproval: "Validation",
		ModeBadgeReadOnly: "Lecture seule",

		ExecCardTitle:        "Mode d'exécution et sécurité",
		ExecCardDesc:         "Les versions directes démarrent en mode IA Auto pour fluidifier les actions courantes tout en maintenant les garde-fous stricts.",
		ExecModeLabel:        "Mode de fonctionnement",
		ExecModeAuto:         "Auto-pilotage IA",
		ExecModeAutoDesc:     "Clics et saisies courants automatiques ; les actions sensibles demandent validation",
		ExecModeApproval:     "Mode validation",
		ExecModeApprovalDesc: "Demande confirmation avant d'agir selon le niveau de validation",
		ExecModeReadOnly:     "Tuteur lecture seule",
		ExecModeReadOnlyDesc: "Affichage et annotations uniquement ; aucune saisie souris/clavier",
		ApprovalTierLabel:    "Niveau de validation",
		TierRelaxedSafe:      "Auto (seuil sûr)",
		TierStandard:         "Standard",
		TierStrict:           "Strict",
		ExecHardFloorNote:    "Mots de passe, paiements, suppression/envoi, fermeture de fenêtres et Entrée dans le terminal restent toujours protégés ; appuyez sur Échap ou bougez la souris à tout moment pour reprendre la main.",
		ExecMASReadOnlyNote:  "La version App Store propose uniquement le mode lecture seule pour respecter le bac à sable ; le pilotage du bureau est désactivé.",

		SidebarAuto:      "IA Auto",
		SidebarApproval:  "IA Validation",
		QSSafetyAuto:     "Auto-pilotage IA (seuil sûr actif)",
		QSSafetyApproval: "Mode IA avec validation",

		PermNeededBannerTitle:       "Autorisation macOS requise pour contrôler le Mac",
		PermNeededAccessibilityDesc: "Activez Dive Makeup dans « Accessibilité » dans Réglages Système.",
		PermNeededInputMonDesc:      "Activez Dive Makeup dans « Surveillance de l'entrée » dans Réglages Système.",
		PermNeededBothDesc:          "Activez Dive Makeup dans « Accessibilité » et « Surveillance de l'entrée » dans Réglages Système.",
		OpenAccessibilityBtn:        "Ouvrir Accessibilité",
		OpenInputMonBtn:             "Ouvrir Surveillance de l'entrée",
		RetryExecBtn:                "Réessayer le contrôle IA",
		AccessAccessibilityLabel:    "Accessibilité",
		AccessInputMonLabel:         "Surveillance de l'entrée",
		AccessExecPermSub:           "Pour le contrôle IA",
	},
}

func v076For(lang Language) v076Copy {
	if c, ok := v076Catalog[lang]; ok {
		return c
	}
	return v076Catalog[LangEN]
}
