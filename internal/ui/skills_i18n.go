package ui

// Full 8-language localization table for the Desktop Skills & Record a Skill panel.
// Strictly audited by TestSkillsI18nNoCJKLeakInNonZHLocales so non-Chinese locales
// (en, de, ko, es, fr) never leak Han/CJK characters.

var skillsI18nDict = map[string]locale8{
	"page_title": {
		zh: "桌面技能（Desktop Skills）",
		tw: "桌面技能（Desktop Skills）",
		en: "Desktop Skills",
		ja: "デスクトップスキル",
		de: "Desktop-Skills",
		ko: "데스크톱 스킬",
		es: "Habilidades de escritorio",
		fr: "Compétences bureau",
	},
	"page_subtitle": {
		zh: "按当前应用自动推荐可复用的分步教学引导，或以 M1 只读零钩子模式录制自己的工作流",
		tw: "依目前應用自動推薦可重複使用的分步教學引導，或以 M1 唯讀零掛鉤模式錄製自己的工作流",
		en: "Browse reusable step-by-step guides matched to your active app, or record your own workflow in read-only zero-hook mode",
		ja: "アクティブなアプリに合わせた再利用可能なステップガイドを起動したり、読み取り専用・フック不要でワークフローを録画できます",
		de: "Starte wiederverwendbare Schritt-für-Schritt-Anleitungen für deine aktive App oder zeichne Workflows im schreibgeschützten Modus auf",
		ko: "현재 앱에 맞는 재사용 가능한 단계별 가이드를 실행하거나 읽기 전용 무후킹 모드로 나만의 워크플로를 녹화하세요",
		es: "Explora guías paso a paso reutilizables para tu aplicación activa o graba tu propio flujo en modo solo lectura sin ganchos",
		fr: "Parcourez des guides étape par étape adaptés à votre application active ou enregistrez votre flux en mode lecture seule sans hook",
	},
	"search_placeholder": {
		zh: "按名称、软件或意图搜索技能…",
		tw: "依名稱、軟體或意圖搜尋技能…",
		en: "Search skills by name, app, or goal...",
		ja: "名前・アプリ・目的でスキルを検索...",
		de: "Skills nach Name, App oder Ziel durchsuchen...",
		ko: "이름, 앱 또는 목표로 스킬 검색...",
		es: "Buscar habilidades por nombre, app u objetivo...",
		fr: "Rechercher par nom, application ou objectif...",
	},
	"filter_all": {
		zh: "全部", tw: "全部", en: "All", ja: "すべて",
		de: "Alle", ko: "전체", es: "Todas", fr: "Toutes",
	},
	"filter_active_app": {
		zh: "当前应用", tw: "目前應用", en: "Active App", ja: "現在のアプリ",
		de: "Aktive App", ko: "현재 앱", es: "App activa", fr: "App active",
	},
	"filter_builtin": {
		zh: "官方内置", tw: "官方內建", en: "Built-in", ja: "公式内蔵",
		de: "Integriert", ko: "기본 내장", es: "Integradas", fr: "Intégrées",
	},
	"filter_user": {
		zh: "我的录制", tw: "我的錄製", en: "My Skills", ja: "マイスキル",
		de: "Meine Skills", ko: "내 스킬", es: "Mis habilidades", fr: "Mes compétences",
	},
	"record_start_btn": {
		zh: "录制技能", tw: "錄製技能", en: "Record a Skill", ja: "スキルを録画",
		de: "Skill aufnehmen", ko: "스킬 녹화", es: "Grabar habilidad", fr: "Enregistrer",
	},
	"record_stop_btn": {
		zh: "停止录制", tw: "停止錄製", en: "Stop Recording", ja: "録画を停止",
		de: "Aufnahme stoppen", ko: "녹화 중지", es: "Detener grabación", fr: "Arrêter l'enregistrement",
	},
	"recording_live_badge": {
		zh: "正在只读观察录制（零键击记录）",
		tw: "正在唯讀觀察錄製（零按鍵記錄）",
		en: "Recording read-only observations (zero keylogger)",
		ja: "読み取り専用で観察録画中（キーロガー不使用）",
		de: "Schreibgeschützte Aufnahme aktiv (kein Keylogger)",
		ko: "읽기 전용 관찰 녹화 중 (키로거 없음)",
		es: "Grabando observaciones en solo lectura (sin keylogger)",
		fr: "Enregistrement en lecture seule (aucun keylogger)",
	},
	"recording_privacy_stats": {
		zh: "已捕获步骤：%d · 敏感窗口拦截：%d",
		tw: "已擷取步驟：%d · 敏感視窗攔截：%d",
		en: "Captured steps: %d · Sensitive frames blocked: %d",
		ja: "記録ステップ: %d · 機密画面ブロック: %d",
		de: "Erfasste Schritte: %d · Sensible Frames blockiert: %d",
		ko: "기록된 단계: %d · 민감 화면 차단: %d",
		es: "Pasos capturados: %d · Marcos sensibles bloqueados: %d",
		fr: "Étapes capturées : %d · Écrans sensibles bloqués : %d",
	},
	"draft_review_title": {
		zh: "录制草案审查（保存前请确认无敏感信息）",
		tw: "錄製草案審查（儲存前請確認無敏感資訊）",
		en: "Review Recorded Draft (verify no sensitive details before saving)",
		ja: "録画ドラフトの確認（保存前に機密情報がないか確認してください）",
		de: "Aufgenommenen Entwurf prüfen (vor dem Speichern auf sensible Daten prüfen)",
		ko: "녹화 초안 검토 (저장 전 민감 정보가 없는지 확인하세요)",
		es: "Revisar borrador grabado (verifica que no haya datos sensibles antes de guardar)",
		fr: "Vérifier le brouillon enregistré (assurez-vous qu'aucune donnée sensible n'apparaît)",
	},
	"draft_approve_toggle": {
		zh: "我已审查上方 SKILL.md 草案并确认保存",
		tw: "我已審查上方 SKILL.md 草案並確認儲存",
		en: "I have reviewed this SKILL.md draft and approve saving",
		ja: "上記の SKILL.md ドラフトを確認し、保存を承認します",
		de: "Ich habe diesen SKILL.md-Entwurf geprüft und stimme dem Speichern zu",
		ko: "위 SKILL.md 초안을 검토했으며 저장을 승인합니다",
		es: "He revisado este borrador SKILL.md y apruebo guardarlo",
		fr: "J'ai vérifié ce brouillon SKILL.md et j'approuve l'enregistrement",
	},
	"draft_save_btn": {
		zh: "保存为本地技能", tw: "儲存為本機技能", en: "Save Skill", ja: "スキルを保存",
		de: "Skill speichern", ko: "스킬 저장", es: "Guardar habilidad", fr: "Enregistrer",
	},
	"draft_dryrun_btn": {
		zh: "试运行验证", tw: "試運行驗證", en: "Dry-Run Verify", ja: "ドライラン検証",
		de: "Testlauf prüfen", ko: "시험 실행 검증", es: "Verificar en prueba", fr: "Vérifier à blanc",
	},
	"draft_discard_btn": {
		zh: "丢弃草案", tw: "捨棄草案", en: "Discard Draft", ja: "ドラフトを破棄",
		de: "Entwurf verwerfen", ko: "초안 버리기", es: "Descartar borrador", fr: "Ignorer le brouillon",
	},
	"mode_guide_only": {
		zh: "只读引导", tw: "唯讀引導", en: "Guide Only", ja: "ガイドのみ",
		de: "Nur Anleitung", ko: "가이드 전용", es: "Solo guía", fr: "Guide seul",
	},
	"mode_assisted": {
		zh: "受控辅助", tw: "受控輔助", en: "Assisted", ja: "制御アシスト",
		de: "Assistiert", ko: "제어 보조", es: "Asistido", fr: "Assisté",
	},
	"badge_verified": {
		zh: "已验证", tw: "已驗證", en: "Verified", ja: "検証済み",
		de: "Verifiziert", ko: "검증됨", es: "Verificada", fr: "Vérifiée",
	},
	"badge_unverified": {
		zh: "待验证", tw: "待驗證", en: "Unverified", ja: "未検証",
		de: "Ungeprüft", ko: "미검증", es: "Sin verificar", fr: "Non vérifiée",
	},
	"badge_scripts_warn": {
		zh: "含脚本目录（已禁用执行）",
		tw: "含腳本目錄（已停用執行）",
		en: "scripts/ present (execution blocked)",
		ja: "scripts/ 検出（実行ブロック済み）",
		de: "scripts/ vorhanden (Ausführung blockiert)",
		ko: "scripts/ 감지됨 (실행 차단됨)",
		es: "scripts/ presente (ejecución bloqueada)",
		fr: "scripts/ présent (exécution bloquée)",
	},
	"badge_downgraded": {
		zh: "当前为 M1 只读模式，已自动降级为视觉引导",
		tw: "目前為 M1 唯讀模式，已自動降級為視覺引導",
		en: "M1 read-only mode active: downgraded to visual guide_only",
		ja: "M1 読み取り専用モードのため、視覚ガイドのみに自動切替しました",
		de: "M1-Lesemodus aktiv: automatisch auf visuelle Anleitung herabgestuft",
		ko: "M1 읽기 전용 모드 활성: 시각적 가이드 전용으로 자동 전환됨",
		es: "Modo M1 de solo lectura activo: degradado a guía visual",
		fr: "Mode M1 lecture seule actif : basculé en guide visuel seul",
	},
	"steps_count_fmt": {
		zh: "%d 步", tw: "%d 步", en: "%d steps", ja: "%d ステップ",
		de: "%d Schritte", ko: "%d단계", es: "%d pasos", fr: "%d étapes",
	},
	"start_guide_btn": {
		zh: "启动分步引导", tw: "啟動分步引導", en: "Start Guide", ja: "ガイドを開始",
		de: "Anleitung starten", ko: "가이드 시작", es: "Iniciar guía", fr: "Démarrer le guide",
	},
	"stop_guide_btn": {
		zh: "结束引导", tw: "結束引導", en: "Stop Guide", ja: "ガイドを終了",
		de: "Anleitung beenden", ko: "가이드 종료", es: "Detener guía", fr: "Arrêter le guide",
	},
	"active_session_fmt": {
		zh: "正在引导：%s（第 %d / %d 步）",
		tw: "正在引導：%s（第 %d / %d 步）",
		en: "Active guide: %s (Step %d / %d)",
		ja: "ガイド実行中: %s（ステップ %d / %d）",
		de: "Aktive Anleitung: %s (Schritt %d / %d)",
		ko: "진행 중인 가이드: %s (%d / %d단계)",
		es: "Guía activa: %s (Paso %d / %d)",
		fr: "Guide actif : %s (Étape %d / %d)",
	},
	"empty_list": {
		zh: "未找到匹配的桌面技能。可切换筛选条件或点击“录制技能”创建新流程。",
		tw: "未找到相符的桌面技能。可切換篩選條件或點擊「錄製技能」建立新流程。",
		en: "No matching Desktop Skills found. Adjust filters or click Record a Skill to create one.",
		ja: "一致するデスクトップスキルがありません。フィルタを変更するか「スキルを録画」から作成してください。",
		de: "Keine passenden Desktop-Skills gefunden. Passe den Filter an oder klicke auf Skill aufnehmen.",
		ko: "일치하는 데스크톱 스킬이 없습니다. 필터를 조정하거나 스킬 녹화를 눌러 새로 만드세요.",
		es: "No se encontraron habilidades coincidentes. Ajusta los filtros o haz clic en Grabar habilidad.",
		fr: "Aucune compétence correspondante. Ajustez les filtres ou cliquez sur Enregistrer.",
	},
	"err_approval_required": {
		zh: "请先勾选人工审查确认框，再保存录制的技能。",
		tw: "請先勾選人工審查確認框，再儲存錄製的技能。",
		en: "Please check the human-review confirmation box before saving.",
		ja: "保存する前に人間によるレビュー確認ボックスにチェックを入れてください。",
		de: "Bitte bestätige zuerst die manuelle Prüfung vor dem Speichern.",
		ko: "저장하기 전에 검토 승인 확인란을 먼저 선택해 주세요.",
		es: "Marca la casilla de revisión manual antes de guardar.",
		fr: "Veuillez cocher la confirmation de vérification humaine avant d'enregistrer.",
	},
	"status_saved": {
		zh: "技能草案已安全保存（状态：待试运行验证）。",
		tw: "技能草案已安全儲存（狀態：待試運行驗證）。",
		en: "Skill draft saved safely (status: unverified until dry-run passes).",
		ja: "スキルドラフトを安全に保存しました（ドライラン検証待ち）。",
		de: "Skill-Entwurf sicher gespeichert (Status: bis zum Testlauf ungeprüft).",
		ko: "스킬 초안이 안전하게 저장되었습니다 (시험 실행 검증 대기).",
		es: "Borrador guardado de forma segura (pendiente de verificación en prueba).",
		fr: "Brouillon enregistré en toute sécurité (en attente de vérification à blanc).",
	},
}

func skillsLabel(lang Language, key string) string {
	entry, ok := skillsI18nDict[key]
	if !ok {
		return key
	}
	return entry.pick(lang)
}
