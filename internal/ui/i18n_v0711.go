package ui

// v0711I18nDict centralizes all v0.7.11 user-visible strings across all 8 supported concrete
// languages (zh, zh-TW, en, ja, de, ko, es, fr). Registered directly into i18n_audit_gate_test.go.
var v0711I18nDict = map[string]locale8{
	"voice_preparing": {
		zh: "正在准备语音…",
		tw: "正在準備語音…",
		en: "Preparing voice…",
		ja: "音声を準備中…",
		de: "Sprache wird vorbereitet…",
		ko: "음성 준비 중…",
		es: "Preparando voz…",
		fr: "Préparation vocale…",
	},
	"voice_transcribing": {
		zh: "正在识别语音…",
		tw: "正在辨識語音…",
		en: "Transcribing…",
		ja: "音声を認識中…",
		de: "Sprache wird erkannt…",
		ko: "음성 인식 중…",
		es: "Transcribiendo…",
		fr: "Transcription en cours…",
	},
	"voice_tap_to_send": {
		zh: "点击完成说话并发送",
		tw: "點擊完成說話並傳送",
		en: "Click to finish and send",
		ja: "クリックして送信",
		de: "Zum Abschließen und Senden klicken",
		ko: "클릭하여 말하기 완료 및 전송",
		es: "Clic para finalizar y enviar",
		fr: "Cliquer pour terminer et envoyer",
	},
	"settings_probe_unsaved_hint": {
		zh: "请点击「保存更改」生效",
		tw: "請點擊「儲存變更」生效",
		en: "Click \"Save Changes\" to apply",
		ja: "「変更を保存」をクリックして適用",
		de: "Zum Übernehmen auf „Änderungen speichern“ klicken",
		ko: "적용하려면 「변경 사항 저장」을 클릭하세요",
		es: "Haz clic en «Guardar cambios» para aplicar",
		fr: "Cliquez sur « Enregistrer les modifications » pour appliquer",
	},
	"selfcheck_lockdown_suffix": {
		zh: "锁定模式",
		tw: "鎖定模式",
		en: "Lockdown Mode",
		ja: "ロックダウン",
		de: "Blockiermodus",
		ko: "차단 모드",
		es: "Modo aislamiento",
		fr: "Mode isolement",
	},
}

func v0711Label(lang Language, key string) string {
	entry, ok := v0711I18nDict[key]
	if !ok {
		return key
	}
	return entry.pick(lang)
}
