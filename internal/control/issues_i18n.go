package control

import (
	"strings"
	"time"
)

// Supplemental 8-language informational IssueCode constants emitted when PTT is invoked
// in text-only modes (kept outside the 20 canonical M1 IssueCodes in AllIssueCodes).
const (
	IssueOfflineSandboxTextOnly IssueCode = "offline_sandbox_text_only"
	IssueCustomHTTPTextOnly     IssueCode = "custom_http_text_only"
)

// NewLocalizedIssue constructs a structured Issue for supplemental 8-language codes
// (or delegates to NewIssue for canonical IssueCodes).
func NewLocalizedIssue(code IssueCode, occurredAt time.Time) Issue {
	if occurredAt.IsZero() {
		occurredAt = time.Now()
	}
	switch code {
	case IssueOfflineSandboxTextOnly:
		return Issue{
			Code:       IssueOfflineSandboxTextOnly,
			Severity:   IssueSeverityInfo,
			TitleZH:    "离线沙盒仅支持文字练习",
			TitleEN:    "Offline sandbox uses text prompts only",
			SummaryZH:  "当前处于零权限离线练习模式，请使用「输入」发送练习问题，或先在设置配置提供方后点击「开始教学」使用语音。",
			SummaryEN:  "You are in the zero-permission offline sandbox. Use Type to test prompts, or configure a provider and click Start Live for voice.",
			Actions:    []IssueAction{makeAction(ActionOpenSettings, true), makeAction(ActionDismiss, false)},
			OccurredAt: occurredAt.UTC(),
		}
	case IssueCustomHTTPTextOnly:
		return Issue{
			Code:       IssueCustomHTTPTextOnly,
			Severity:   IssueSeverityInfo,
			TitleZH:    "自定义 HTTP 模型仅支持文字与截图输入",
			TitleEN:    "Custom HTTP models use text + screenshot input only",
			SummaryZH:  "当前自定义模型不支持原始语音流，请点击「输入」发送文字问题，或在设置中切换通义千问 / Gemini Live / OpenAI Realtime 以启用语音。",
			SummaryEN:  "Custom OpenAI/Anthropic HTTP endpoints do not accept raw PCM audio. Click Type to send text questions, or switch to Qwen / Gemini Live / OpenAI Realtime for voice.",
			Actions:    []IssueAction{makeAction(ActionSwitchProvider, true), makeAction(ActionDismiss, false)},
			OccurredAt: occurredAt.UTC(),
		}
	default:
		iss := NewIssue(code)
		iss.OccurredAt = occurredAt
		return iss
	}
}

type localizedIssueCopy struct {
	Title   string
	Summary string
}

func normalizeIssueLang(lang string) string {
	s := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(lang, "_", "-")))
	switch {
	case s == "" || s == "zh" || s == "zh-cn" || strings.HasPrefix(s, "zh-hans"):
		return "zh"
	case s == "zh-tw" || s == "zh-hk" || s == "zh-mo" || strings.HasPrefix(s, "zh-hant"):
		return "zh-TW"
	case s == "ja" || strings.HasPrefix(s, "ja-"):
		return "ja"
	case s == "de" || strings.HasPrefix(s, "de-"):
		return "de"
	case s == "ko" || strings.HasPrefix(s, "ko-"):
		return "ko"
	case s == "es" || strings.HasPrefix(s, "es-"):
		return "es"
	case s == "fr" || strings.HasPrefix(s, "fr-"):
		return "fr"
	default:
		return "en"
	}
}

var localizedActionLabels = map[string]map[IssueActionKind]string{
	"zh-TW": {
		ActionOpenScreenSettings: "開啟螢幕錄製設定",
		ActionOpenMicSettings:    "開啟麥克風設定",
		ActionRecheckPermissions: "重新檢查權限",
		ActionRestartAfterTCC:    "重新啟動以套用",
		ActionContinueTextOnly:   "僅以文字繼續",
		ActionOpenSettings:       "開啟設定",
		ActionRetrySession:       "重試連線",
		ActionSwitchProvider:     "切換模型提供方",
		ActionTryOfflineSandbox:  "體驗內建沙盒",
		ActionResumeWhenSafe:     "安全後繼續",
		ActionEndSession:         "結束工作階段",
		ActionDismiss:            "知道了",
	},
	"ja": {
		ActionOpenScreenSettings: "画面収録の設定を開く",
		ActionOpenMicSettings:    "マイクの設定を開く",
		ActionRecheckPermissions: "権限を再確認",
		ActionRestartAfterTCC:    "再起動して適用",
		ActionContinueTextOnly:   "テキストのみで続行",
		ActionOpenSettings:       "設定を開く",
		ActionRetrySession:       "再接続",
		ActionSwitchProvider:     "モデルを切替",
		ActionTryOfflineSandbox:  "サンドボックスを試す",
		ActionResumeWhenSafe:     "安全後に再開",
		ActionEndSession:         "セッション終了",
		ActionDismiss:            "閉じる",
	},
	"de": {
		ActionOpenScreenSettings: "Bildschirmaufnahme öffnen",
		ActionOpenMicSettings:    "Mikrofoneinstellungen öffnen",
		ActionRecheckPermissions: "Rechte prüfen",
		ActionRestartAfterTCC:    "Neu starten",
		ActionContinueTextOnly:   "Nur mit Text fortfahren",
		ActionOpenSettings:       "Einstellungen",
		ActionRetrySession:       "Erneut verbinden",
		ActionSwitchProvider:     "Anbieter wechseln",
		ActionTryOfflineSandbox:  "Sandbox testen",
		ActionResumeWhenSafe:     "Sicher fortsetzen",
		ActionEndSession:         "Sitzung beenden",
		ActionDismiss:            "Schließen",
	},
	"ko": {
		ActionOpenScreenSettings: "화면 기록 설정 열기",
		ActionOpenMicSettings:    "마이크 설정 열기",
		ActionRecheckPermissions: "권한 다시 확인",
		ActionRestartAfterTCC:    "재시작하여 적용",
		ActionContinueTextOnly:   "텍스트로 계속",
		ActionOpenSettings:       "설정 열기",
		ActionRetrySession:       "다시 연결",
		ActionSwitchProvider:     "모델 전환",
		ActionTryOfflineSandbox:  "샌드박스 체험",
		ActionResumeWhenSafe:     "안전 시 재개",
		ActionEndSession:         "세션 종료",
		ActionDismiss:            "확인",
	},
	"es": {
		ActionOpenScreenSettings: "Abrir Grabación de Pantalla",
		ActionOpenMicSettings:    "Abrir Micrófono",
		ActionRecheckPermissions: "Verificar Permisos",
		ActionRestartAfterTCC:    "Reiniciar para Aplicar",
		ActionContinueTextOnly:   "Seguir Solo con Texto",
		ActionOpenSettings:       "Abrir Ajustes",
		ActionRetrySession:       "Reintentar",
		ActionSwitchProvider:     "Cambiar Proveedor",
		ActionTryOfflineSandbox:  "Probar Sandbox",
		ActionResumeWhenSafe:     "Reanudar Seguro",
		ActionEndSession:         "Finalizar Sesión",
		ActionDismiss:            "Entendido",
	},
	"fr": {
		ActionOpenScreenSettings: "Ouvrir Enregistrement d'écran",
		ActionOpenMicSettings:    "Ouvrir Microphone",
		ActionRecheckPermissions: "Vérifier les accès",
		ActionRestartAfterTCC:    "Redémarrer",
		ActionContinueTextOnly:   "Continuer en texte",
		ActionOpenSettings:       "Ouvrir Réglages",
		ActionRetrySession:       "Réessayer",
		ActionSwitchProvider:     "Changer de modèle",
		ActionTryOfflineSandbox:  "Essayer le Sandbox",
		ActionResumeWhenSafe:     "Reprendre en sécurité",
		ActionEndSession:         "Arrêter la session",
		ActionDismiss:            "Fermer",
	},
}

var localizedIssueTexts = map[string]map[IssueCode]localizedIssueCopy{
	"zh-TW": {
		IssueScreenPermissionRequired:      {"需要螢幕錄製權限", "只讀教學模式僅申請螢幕錄製權限以觀察畫面，絕不控制滑鼠鍵盤。您也可先體驗內建沙盒模擬。"},
		IssueScreenPermissionRestartNeeded: {"授權後需要重新啟動 Dive Makeup", "macOS 螢幕錄製權限需重新啟動應用程式後方能生效。"},
		IssueMicPermissionDenied:           {"麥克風未授權（可繼續文字提問）", "麥克風為選填權限，您可直接以文字提問，或前往系統設定開啟。"},
		IssueAPIKeyMissing:                 {"尚未設定目前模型的 API 金鑰", "請在控制中心安全儲存金鑰（寫入系統鑰匙圈），或先體驗內建沙盒模擬。"},
		IssueAPIKeyRejected:                {"雲端驗證失敗（API 金鑰或權限無效）", "上游服務拒絕了目前憑證，請在控制中心重新儲存金鑰或切換模型。"},
		IssueWorkspaceIDRequired:           {"Workspace ID 格式無效", "如使用專屬空間請輸入單段 DNS 標籤，或留空使用預設節點。"},
		IssueSecretStoreUnavailable:        {"系統憑證庫無法使用或已鎖定", "無法存取系統鑰匙圈，請先解鎖或使用內建沙盒模擬。"},
		IssueNoAuthorizedDisplay:           {"未選擇可共享的顯示器", "目前無授權顯示器，螢幕共享已安全停止。請在「螢幕與權限」勾選螢幕。"},
		IssueSensitiveWindowPaused:         {"偵測到敏感視窗，已自動暫停", "偵測到密碼管理員、鎖定畫面、安全輸入或終端機，已立即暫停擷取。"},
		IssueSelfPollutionDetected:         {"自有視窗排除失效，已阻斷上傳", "為避免自污染，已立即停止上傳畫面。請結束並重啟工作階段。"},
		IssueExclusionDegraded:             {"已啟用自有視窗遮罩備援", "部分自有視窗將自動塗黑遮罩後再編碼上傳，確保無自污染。"},
		IssueNetworkDisconnected:           {"連線已中斷", "與模型服務的連線中斷或逾時，請檢查網路後重試。"},
		IssueBudgetSoftWarning:             {"已達本次工作階段費用提醒閾值", "預估費用已達提醒值，您可繼續使用、調整護欄或結束工作階段。"},
		IssueBudgetHardLimitReached:        {"已達工作階段費用或時長硬上限", "為防止超額扣費，工作階段已自動停止。"},
		IssueHotkeyUnavailable:             {"全域快速鍵已被佔用", "系統快速鍵可能與其他軟體衝突，您仍可透過懸浮條或系統匣操作。"},
		IssueTogglePTTTimeout:              {"語音錄音達時長上限，已中止", "為避免誤錄，語音已中止且未送出至模型。"},
		IssueReauthorizationRequired:       {"敏感設定已變更，舊工作階段已結束", "由於模型、螢幕或隱私設定變更，請確認後重新開始。"},
		IssueSessionNotStarted:             {"尚未啟動即時工作階段", "請先啟動即時工作階段後再使用語音錄製，或前往設定檢查模型組態。"},
		IssueCaptureBackendUnavailable:     {"目前桌面環境暫無法擷取螢幕", "目前桌面工作階段無法啟動原生螢幕擷取（Linux Wayland 請確認已安裝 xdg-desktop-portal 與 PipeWire；X11 請確認 DISPLAY 正常）。您也可在設定中將螢幕共享設為「關閉」，以純語音/文字模式繼續使用。"},
		IssueCaptureTransientBusy:          {"螢幕畫面正在切換，請重試", "擷取瞬間偵測到前景視窗或顯示器畫面發生變化，安全校驗已中止本次擷取。請待視窗動畫穩定後點擊重試。"},
		IssueOfflineSandboxTextOnly:        {"離線沙盒僅支援文字練習", "目前處於零權限離線練習模式，請使用「輸入」傳送練習問題，或先在設定配置提供方後點擊「開始教學」使用語音。"},
		IssueCustomHTTPTextOnly:            {"自訂 HTTP 模型僅支援文字與截圖輸入", "目前自訂模型不支援原始語音串流，請點擊「輸入」傳送文字問題，或在設定中切換即時語音提供方。"},
	},
	"ja": {
		IssueScreenPermissionRequired:      {"画面収録の権限が必要です", "読み取り専用チューターは画面観察のみを行い、マウスやキーボードを操作しません。"},
		IssueScreenPermissionRestartNeeded: {"権限の適用には再起動が必要です", "macOS の画面収録権限はアプリ再起動後に有効になります。"},
		IssueMicPermissionDenied:           {"マイク未許可（テキスト入力は利用可能）", "マイクは任意です。テキスト入力で続行するかシステム設定で許可してください。"},
		IssueAPIKeyMissing:                 {"API キーが未設定です", "コントロールセンターで API キーを保存するか、内蔵サンドボックスをお試しください。"},
		IssueAPIKeyRejected:                {"認証に失敗しました（API キー無効）", "キーを確認して再保存するか、別のモデルに切り替えてください。"},
		IssueWorkspaceIDRequired:           {"Workspace ID の形式が不正です", "有効な単一 DNS ラベルを入力するか、空欄のままにしてください。"},
		IssueSecretStoreUnavailable:        {"OS キーチェーンが利用できません", "キーチェーンのロックを解除するか、内蔵サンドボックスを使用してください。"},
		IssueNoAuthorizedDisplay:           {"共有対象ディスプレイが未選択です", "「画面と権限」でディスプレイを 1 つ以上選択してください。"},
		IssueSensitiveWindowPaused:         {"機密ウィンドウを検出し一時停止しました", "パスワード管理アプリや認証画面のためキャプチャを停止しました。"},
		IssueSelfPollutionDetected:         {"ウィンドウ除外に失敗し送信を遮断しました", "安全のためフレーム送信を停止しました。セッションを再開してください。"},
		IssueExclusionDegraded:             {"マスク保護モードで稼働中", "一部ウィンドウを黒塗りマスクして安全に送信しています。"},
		IssueNetworkDisconnected:           {"接続が切断されました", "ネットワークを確認して再接続してください。"},
		IssueBudgetSoftWarning:             {"コスト警告しきい値に到達しました", "設定で上限を調整するか、セッションを終了できます。"},
		IssueBudgetHardLimitReached:        {"上限に達したためセッションを停止しました", "設定で予算または時間上限を調整してから再開してください。"},
		IssueHotkeyUnavailable:             {"グローバルショートカットが競合しています", "LiveBar またはメニューバーから引き続き操作できます。"},
		IssueTogglePTTTimeout:              {"音声録音が上限時間に達し中止しました", "誤送信防止のためモデルへは送信されていません。"},
		IssueReauthorizationRequired:       {"設定変更により旧セッションを終了しました", "新しい設定でセッションを再開してください。"},
		IssueSessionNotStarted:             {"アクティブなライブセッションがありません", "音声入力を使用する前にライブセッションを開始するか、設定で AI モデルを確認してください。"},
		IssueCaptureBackendUnavailable:     {"このデスクトップ環境では画面キャプチャを利用できません", "この環境ではネイティブ画面キャプチャを開始できません（Linux Wayland は xdg-desktop-portal と PipeWire、X11 は DISPLAY を確認してください）。設定で画面共有を「オフ」にすると音声/テキストのみで利用できます。"},
		IssueCaptureTransientBusy:          {"画面が切り替わり中です — 再試行してください", "キャプチャ中にアクティブウィンドウまたはディスプレイ構成が変化したため、安全検証により中断しました。アニメーションが落ち着いてから再試行してください。"},
		IssueOfflineSandboxTextOnly:        {"オフラインサンドボックスはテキスト入力のみ対応", "ゼロ権限の練習モードです。「質問」からテキストを入力するか、設定でモデルを構成して音声をご利用ください。"},
		IssueCustomHTTPTextOnly:            {"カスタム HTTP モデルはテキストと画面のみ対応", "このエンドポイントは生の音声ストリームに未対応です。「質問」からテキストを送信するか、リアルタイム音声モデルに切り替えてください。"},
	},
	"de": {
		IssueScreenPermissionRequired:      {"Bildschirmaufnahme erforderlich", "Der Nur-Lese-Tutor beobachtet nur freigegebene Bildschirme und steuert weder Maus noch Tastatur."},
		IssueScreenPermissionRestartNeeded: {"Neustart zum Aktivieren erforderlich", "macOS aktiviert Bildschirmaufnahme-Rechte meist erst nach einem Neustart."},
		IssueMicPermissionDenied:           {"Mikrofon nicht freigegeben (Text bereit)", "Mikrofon ist optional. Nutzen Sie Texteingabe oder aktivieren Sie es in den Systemeinstellungen."},
		IssueAPIKeyMissing:                 {"API-Schlüssel nicht konfiguriert", "Speichern Sie Ihren API-Schlüssel im Kontrollzentrum oder testen Sie die Sandbox."},
		IssueAPIKeyRejected:                {"Authentifizierung fehlgeschlagen", "Der Anbieter hat den Schlüssel abgelehnt. Bitte prüfen oder Anbieter wechseln."},
		IssueWorkspaceIDRequired:           {"Ungültige Workspace-ID", "Geben Sie ein gültiges DNS-Label ein oder lassen Sie das Feld leer."},
		IssueSecretStoreUnavailable:        {"Schlüsselbund nicht verfügbar", "Entsperren Sie den OS-Schlüsselbund oder nutzen Sie die Sandbox."},
		IssueNoAuthorizedDisplay:           {"Kein Bildschirm ausgewählt", "Wählen Sie unter Bildschirm & Rechte mindestens ein Display aus."},
		IssueSensitiveWindowPaused:         {"Für sensibles Fenster pausiert", "Passwortmanager, Sperrbildschirm oder geschütztes Terminal erkannt."},
		IssueSelfPollutionDetected:         {"Fensterausschluss fehlgeschlagen — blockiert", "Upload zum Schutz vor Selbstaufnahme gestoppt. Sitzung neu starten."},
		IssueExclusionDegraded:             {"Fallback-Maskierung aktiv", "Eigene Fenster werden vor dem Senden automatisch geschwärzt."},
		IssueNetworkDisconnected:           {"Verbindung getrennt", "Netzwerkverbindung unterbrochen. Bitte erneut verbinden."},
		IssueBudgetSoftWarning:             {"Kosten-Warnschwelle erreicht", "Sie können fortfahren, Limits anpassen oder die Sitzung beenden."},
		IssueBudgetHardLimitReached:        {"Sitzungslimit erreicht — gestoppt", "Zum Schutz Ihres Budgets wurde die Sitzung beendet."},
		IssueHotkeyUnavailable:             {"Kurzbefehl bereits belegt", "LiveBar und Menüleiste bleiben vollständig nutzbar."},
		IssueTogglePTTTimeout:              {"Sprachaufnahme am Zeitlimit abgebrochen", "Kein kostenpflichtiger Auftrag wurde gesendet."},
		IssueReauthorizationRequired:       {"Einstellungen geändert — Sitzung beendet", "Starten Sie eine neue Sitzung mit den aktualisierten Einstellungen."},
		IssueSessionNotStarted:             {"Keine aktive Live-Sitzung", "Starten Sie zuerst eine Live-Sitzung für die Spracheingabe oder prüfen Sie Ihr KI-Modell in den Einstellungen."},
		IssueCaptureBackendUnavailable:     {"Bildschirmaufnahme auf diesem Desktop nicht verfügbar", "Die native Bildschirmaufnahme ist in dieser Umgebung nicht verfügbar (Linux Wayland: xdg-desktop-portal & PipeWire prüfen; X11: DISPLAY prüfen). In den Einstellungen können Sie die Bildschirmfreigabe deaktivieren, um nur per Sprache/Text fortzufahren."},
		IssueCaptureTransientBusy:          {"Bildschirm ändert sich — bitte erneut versuchen", "Das aktive Fenster oder die Display-Anordnung hat sich während der Aufnahme geändert. Bitte versuchen Sie es erneut, sobald die Animationen abgeschlossen sind."},
		IssueOfflineSandboxTextOnly:        {"Offline-Sandbox unterstützt nur Texteingabe", "Sie befinden sich im schreibgeschützten Übungsmodus. Nutzen Sie Textfragen oder richten Sie einen Anbieter für Sprache ein."},
		IssueCustomHTTPTextOnly:            {"Eigene HTTP-Modelle nutzen nur Text + Screenshot", "Dieser Endpunkt akzeptiert kein rohes Audiosignal. Senden Sie Textfragen oder wechseln Sie zu einem Echtzeit-Sprachanbieter."},
	},
	"ko": {
		IssueScreenPermissionRequired:      {"화면 기록 권한이 필요합니다", "읽기 전용 튜터 모드는 화면 관찰만 수행하며 마우스나 키보드를 제어하지 않습니다."},
		IssueScreenPermissionRestartNeeded: {"권한 적용을 위해 재시작이 필요합니다", "macOS 화면 기록 권한은 앱을 다시 시작한 후 적용됩니다."},
		IssueMicPermissionDenied:           {"마이크 권한 없음 (텍스트 질문 가능)", "마이크는 선택 사항입니다. 텍스트로 계속하거나 시스템 설정에서 허용하세요."},
		IssueAPIKeyMissing:                 {"API 키가 설정되지 않았습니다", "제어 센터에서 API 키를 안전하게 저장하거나 내장 샌드박스를 사용해 보세요."},
		IssueAPIKeyRejected:                {"인증 실패 (API 키 오류)", "제공자가 키를 거부했습니다. 설정에서 키를 다시 저장하거나 모델을 전환하세요."},
		IssueWorkspaceIDRequired:           {"Workspace ID 형식이 올바르지 않습니다", "유효한 단일 DNS 라벨을 입력하거나 비워 두세요."},
		IssueSecretStoreUnavailable:        {"시스템 키체인을 사용할 수 없습니다", "OS 키체인 잠금을 해제하거나 내장 샌드박스를 이용하세요."},
		IssueNoAuthorizedDisplay:           {"공유할 디스플레이가 선택되지 않았습니다", "화면 및 권한 탭에서 공유할 화면을 선택해 주세요."},
		IssueSensitiveWindowPaused:         {"민감한 창 감지로 자동 일시정지됨", "비밀번호 관리자, 잠금 화면 또는 보호된 터미널이 감지되어 캡처를 중단했습니다."},
		IssueSelfPollutionDetected:         {"자체 창 제외 실패 — 업로드 차단됨", "보안을 위해 화면 전송을 중단했습니다. 세션을 다시 시작하세요."},
		IssueExclusionDegraded:             {"자체 창 마스킹 보호 활성", "일부 자체 창 영역을 자동으로 가린 후 전송합니다."},
		IssueNetworkDisconnected:           {"연결이 끊어졌습니다", "네트워크 상태를 확인하고 다시 시도해 주세요."},
		IssueBudgetSoftWarning:             {"비용 알림 임계값 도달", "계속 진행하거나 설정에서 한도를 조정할 수 있습니다."},
		IssueBudgetHardLimitReached:        {"예산 또는 시간 한도 도달 — 중지됨", "비용 보호를 위해 세션이 자동 종료되었습니다."},
		IssueHotkeyUnavailable:             {"전역 단축키가 이미 사용 중입니다", "LiveBar 버튼과 트레이 메뉴는 정상적으로 사용할 수 있습니다."},
		IssueTogglePTTTimeout:              {"음성 녹음 시간 제한 초과로 취소됨", "오전송 방지를 위해 모델로 전송되지 않았습니다."},
		IssueReauthorizationRequired:       {"보안 설정 변경으로 이전 세션 종료", "새 설정 확인 후 세션을 다시 시작해 주세요."},
		IssueSessionNotStarted:             {"활성 라이브 세션 없음", "음성 입력을 사용하기 전에 라이브 세션을 시작하거나 설정에서 AI 모델 구성을 확인하세요."},
		IssueCaptureBackendUnavailable:     {"이 데스크톱 환경에서는 화면 캡처를 사용할 수 없습니다", "현재 환경에서 네이티브 화면 캡처를 시작할 수 없습니다(Linux Wayland는 xdg-desktop-portal과 PipeWire, X11은 DISPLAY를 확인하세요). 설정에서 화면 공유를 '끄기'로 전환하면 음성/텍스트 전용으로 사용할 수 있습니다."},
		IssueCaptureTransientBusy:          {"화면이 전환 중입니다 — 다시 시도해 주세요", "캡처 순간 활성 창 또는 디스플레이 구성이 변경되어 안전 검증이 중단되었습니다. 창 애니메이션이 안정된 후 다시 시도해 주세요."},
		IssueOfflineSandboxTextOnly:        {"오프라인 샌드박스는 텍스트 연습만 지원합니다", "권한 없는 연습 모드입니다. 텍스트 질문을 입력하거나 설정에서 제공자를 구성한 뒤 음성을 사용하세요."},
		IssueCustomHTTPTextOnly:            {"사용자 지정 HTTP 모델은 텍스트·스크린샷만 지원", "이 엔드포인트는 실시간 오디오 스트림을 받지 않습니다. 텍스트 질문을 보내거나 실시간 음성 모델로 전환하세요."},
	},
	"es": {
		IssueScreenPermissionRequired:      {"Se requiere permiso de Grabación de Pantalla", "El modo Tutor solo observa la pantalla autorizada y nunca controla el ratón ni el teclado."},
		IssueScreenPermissionRestartNeeded: {"Reinicia Dive Makeup para aplicar el permiso", "macOS requiere reiniciar la aplicación para activar la grabación de pantalla."},
		IssueMicPermissionDenied:           {"Micrófono no disponible (Texto listo)", "El micrófono es opcional. Continúa escribiendo o actívalo en Ajustes del Sistema."},
		IssueAPIKeyMissing:                 {"Falta la clave API", "Guarda tu clave API en el Centro de Control o prueba el Simulador Sandbox."},
		IssueAPIKeyRejected:                {"Error de autenticación del proveedor", "El proveedor rechazó las credenciales. Vuelve a guardar la clave o cambia de modelo."},
		IssueWorkspaceIDRequired:           {"Workspace ID no válido", "Introduce una etiqueta DNS válida o déjalo vacío para el servidor estándar."},
		IssueSecretStoreUnavailable:        {"Llavero del sistema no disponible", "Desbloquea el llavero del sistema operativo o usa el modo Sandbox."},
		IssueNoAuthorizedDisplay:           {"Ninguna pantalla autorizada", "Selecciona al menos una pantalla en Pantalla y Permisos."},
		IssueSensitiveWindowPaused:         {"Pausado por ventana sensible", "Se detectó un gestor de contraseñas, pantalla bloqueada o terminal protegido."},
		IssueSelfPollutionDetected:         {"Fallo de exclusión propia — Envío bloqueado", "Se bloqueó la captura por seguridad. Reinicia la sesión."},
		IssueExclusionDegraded:             {"Enmascarado de respaldo activo", "Las ventanas propias se ocultan automáticamente antes de enviar."},
		IssueNetworkDisconnected:           {"Conexión desconectada", "Revisa tu conexión a internet e inténtalo de nuevo."},
		IssueBudgetSoftWarning:             {"Aviso de costo de sesión alcanzado", "Puedes continuar, ajustar límites o finalizar la sesión."},
		IssueBudgetHardLimitReached:        {"Límite máximo alcanzado — Detenido", "La sesión se detuvo automáticamente para proteger tu presupuesto."},
		IssueHotkeyUnavailable:             {"Atajo global en uso", "Los botones de la barra flotante y la bandeja siguen disponibles."},
		IssueTogglePTTTimeout:              {"Grabación de voz cancelada por límite de tiempo", "No se envió ninguna solicitud al modelo."},
		IssueReauthorizationRequired:       {"Ajustes sensibles cambiados — Sesión cerrada", "Inicia una nueva sesión para aplicar la configuración."},
		IssueSessionNotStarted:             {"No hay sesión en vivo activa", "Inicia una sesión en vivo antes de usar la captura de voz o revisa tu modelo de IA en Ajustes."},
		IssueCaptureBackendUnavailable:     {"Captura de pantalla no disponible en este escritorio", "La captura nativa no está disponible en este entorno (en Linux Wayland revisa xdg-desktop-portal y PipeWire; en X11 revisa DISPLAY). Puedes desactivar la compartición de pantalla en Ajustes para usar solo voz y texto."},
		IssueCaptureTransientBusy:          {"La pantalla está cambiando — reintenta", "La ventana activa o la configuración de pantalla cambió durante la captura, por lo que la verificación se detuvo de forma segura. Reintenta cuando las animaciones se estabilicen."},
		IssueOfflineSandboxTextOnly:        {"El sandbox sin conexión solo admite texto", "Estás en el modo de práctica sin permisos. Usa texto para probar preguntas o configura un proveedor para voz."},
		IssueCustomHTTPTextOnly:            {"Los modelos HTTP personalizados solo admiten texto y captura", "Este endpoint no acepta audio PCM en bruto. Envía preguntas de texto o cambia a un proveedor de voz en tiempo real."},
	},
	"fr": {
		IssueScreenPermissionRequired:      {"Accès Enregistrement d'écran requis", "Le mode Tuteur observe uniquement l'écran autorisé sans jamais contrôler la souris ou le clavier."},
		IssueScreenPermissionRestartNeeded: {"Redémarrez Dive Makeup pour appliquer", "macOS nécessite un redémarrage pour activer l'enregistrement d'écran."},
		IssueMicPermissionDenied:           {"Microphone indisponible (Texte prêt)", "Le microphone est optionnel. Continuez par texte ou activez-le dans Réglages Système."},
		IssueAPIKeyMissing:                 {"Clé API non configurée", "Enregistrez votre clé API dans le Centre de contrôle ou essayez le Sandbox."},
		IssueAPIKeyRejected:                {"Échec d'authentification du fournisseur", "Le fournisseur a refusé la clé. Vérifiez-la ou changez de modèle."},
		IssueWorkspaceIDRequired:           {"Workspace ID invalide", "Saisissez un label DNS valide ou laissez vide pour le serveur par défaut."},
		IssueSecretStoreUnavailable:        {"Trousseau système indisponible", "Déverrouillez le trousseau du système ou utilisez le simulateur Sandbox."},
		IssueNoAuthorizedDisplay:           {"Aucun écran autorisé", "Sélectionnez au moins un écran dans Écran & Accès."},
		IssueSensitiveWindowPaused:         {"Mis en pause (fenêtre sensible)", "Gestionnaire de mots de passe, écran verrouillé ou terminal protégé détecté."},
		IssueSelfPollutionDetected:         {"Échec d'exclusion — Envoi bloqué", "Envoi interrompu par sécurité. Relancez une session."},
		IssueExclusionDegraded:             {"Masquage de secours actif", "Les fenêtres propres sont automatiquement masquées avant l'envoi."},
		IssueNetworkDisconnected:           {"Connexion interrompue", "Vérifiez votre réseau puis réessayez."},
		IssueBudgetSoftWarning:             {"Seuil d'alerte de coût atteint", "Vous pouvez continuer, ajuster les limites ou arrêter la session."},
		IssueBudgetHardLimitReached:        {"Limite maximale atteinte — Arrêté", "La session s'est arrêtée automatiquement pour protéger votre budget."},
		IssueHotkeyUnavailable:             {"Raccourci global déjà utilisé", "La barre flottante et la barre des menus restent pleinement accessibles."},
		IssueTogglePTTTimeout:              {"Enregistrement vocal annulé (durée max)", "Aucune requête n'a été envoyée au modèle."},
		IssueReauthorizationRequired:       {"Réglages sensibles modifiés — Session arrêtée", "Démarrez une nouvelle session pour appliquer les changements."},
		IssueSessionNotStarted:             {"Aucune session en direct active", "Démarrez une session en direct avant d'utiliser la capture vocale ou vérifiez votre modèle IA dans Réglages."},
		IssueCaptureBackendUnavailable:     {"Capture d'écran indisponible sur ce bureau", "La capture native est indisponible dans cet environnement (sous Linux Wayland vérifiez xdg-desktop-portal et PipeWire ; sous X11 vérifiez DISPLAY). Vous pouvez désactiver le partage d'écran dans Réglages pour le mode voix/texte uniquement."},
		IssueCaptureTransientBusy:          {"L'écran change — veuillez réessayer", "La fenêtre active ou la disposition des écrans a changé pendant la capture. La vérification s'est arrêtée par sécurité ; réessayez une fois les animations stabilisées."},
		IssueOfflineSandboxTextOnly:        {"Le sandbox hors ligne accepte uniquement le texte", "Vous êtes en mode d'entraînement sans autorisation. Utilisez le texte ou configurez un fournisseur pour la voix."},
		IssueCustomHTTPTextOnly:            {"Les modèles HTTP personnalisés n'acceptent que texte et capture", "Ce point de terminaison n'accepte pas l'audio brut. Posez votre question par écrit ou passez à un fournisseur vocal en temps réel."},
	},
}
