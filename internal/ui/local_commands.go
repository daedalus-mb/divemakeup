package ui

import (
	"strings"
	"unicode"
)

// LocalCommandAction identifies a deterministic, 0ms, M1-safe read-only local command.
// None of these commands perform OS-level clicks, typing, or focus injection.
type LocalCommandAction int

const (
	LocalCmdNone LocalCommandAction = iota
	LocalCmdNextStep
	LocalCmdPrevStep
	LocalCmdReplayMarks
	LocalCmdClearMarks
	LocalCmdPause
	LocalCmdResume
	LocalCmdMute
	LocalCmdUnmute
	LocalCmdOpenSkills
	LocalCmdOpenSettings
	LocalCmdSwitchDisplay
	LocalCmdOpenSandbox
	LocalCmdStop
	LocalCmdShowNumbers
	LocalCmdHideNumbers
	LocalCmdLockWindow
	LocalCmdUnlockWindow
)

// String returns a stable identifier for logging and diagnostics.
func (a LocalCommandAction) String() string {
	switch a {
	case LocalCmdNextStep:
		return "next_step"
	case LocalCmdPrevStep:
		return "prev_step"
	case LocalCmdReplayMarks:
		return "replay_marks"
	case LocalCmdClearMarks:
		return "clear_marks"
	case LocalCmdPause:
		return "pause"
	case LocalCmdResume:
		return "resume"
	case LocalCmdMute:
		return "mute"
	case LocalCmdUnmute:
		return "unmute"
	case LocalCmdOpenSkills:
		return "open_skills"
	case LocalCmdOpenSettings:
		return "open_settings"
	case LocalCmdSwitchDisplay:
		return "switch_display"
	case LocalCmdOpenSandbox:
		return "open_sandbox"
	case LocalCmdStop:
		return "stop"
	case LocalCmdShowNumbers:
		return "show_numbers"
	case LocalCmdHideNumbers:
		return "hide_numbers"
	case LocalCmdLockWindow:
		return "lock_window"
	case LocalCmdUnlockWindow:
		return "unlock_window"
	default:
		return "none"
	}
}

// LocalCommandHelpItem describes one local command for Quick Settings ("More -> What you can say").
type LocalCommandHelpItem struct {
	Action      LocalCommandAction
	Phrase      string
	Description string
	Category    string
}

var localCommandLookup = map[string]LocalCommandAction{
	// Next step
	"next":          LocalCmdNextStep,
	"next step":     LocalCmdNextStep,
	"go next":       LocalCmdNextStep,
	"continue step": LocalCmdNextStep,
	"下一步":           LocalCmdNextStep,
	"继续下一步":         LocalCmdNextStep,
	"下个步骤":          LocalCmdNextStep,
	"下一条":           LocalCmdNextStep,

	// Previous step
	"prev":          LocalCmdPrevStep,
	"prev step":     LocalCmdPrevStep,
	"previous":      LocalCmdPrevStep,
	"previous step": LocalCmdPrevStep,
	"last step":     LocalCmdPrevStep,
	"back":          LocalCmdPrevStep,
	"go back":       LocalCmdPrevStep,
	"上一步":           LocalCmdPrevStep,
	"返回上一步":         LocalCmdPrevStep,
	"上一个步骤":         LocalCmdPrevStep,
	"退回":            LocalCmdPrevStep,

	// Replay marks
	"replay":             LocalCmdReplayMarks,
	"replay marks":       LocalCmdReplayMarks,
	"replay annotations": LocalCmdReplayMarks,
	"repeat marks":       LocalCmdReplayMarks,
	"show again":         LocalCmdReplayMarks,
	"重放":                 LocalCmdReplayMarks,
	"重放标注":               LocalCmdReplayMarks,
	"重放标记":               LocalCmdReplayMarks,
	"再画一遍":               LocalCmdReplayMarks,
	"再看一遍":               LocalCmdReplayMarks,
	"重新标注":               LocalCmdReplayMarks,

	// Clear marks
	"clear":             LocalCmdClearMarks,
	"clear marks":       LocalCmdClearMarks,
	"clear annotations": LocalCmdClearMarks,
	"clear overlay":     LocalCmdClearMarks,
	"hide marks":        LocalCmdClearMarks,
	"erase marks":       LocalCmdClearMarks,
	"清除标注":              LocalCmdClearMarks,
	"清空标注":              LocalCmdClearMarks,
	"清除标记":              LocalCmdClearMarks,
	"清空标记":              LocalCmdClearMarks,
	"清除屏幕标注":            LocalCmdClearMarks,
	"清屏":                LocalCmdClearMarks,

	// Pause
	"pause":         LocalCmdPause,
	"pause session": LocalCmdPause,
	"pause guide":   LocalCmdPause,
	"hold on":       LocalCmdPause,
	"暂停":            LocalCmdPause,
	"暂停引导":          LocalCmdPause,
	"先暂停":           LocalCmdPause,
	"暂停一下":          LocalCmdPause,

	// Resume
	"resume":         LocalCmdResume,
	"resume session": LocalCmdResume,
	"resume guide":   LocalCmdResume,
	"unpause":        LocalCmdResume,
	"继续":             LocalCmdResume,
	"恢复":             LocalCmdResume,
	"恢复引导":           LocalCmdResume,
	"继续引导":           LocalCmdResume,

	// Mute
	"mute":            LocalCmdMute,
	"mute mic":        LocalCmdMute,
	"mute microphone": LocalCmdMute,
	"turn off mic":    LocalCmdMute,
	"silence":         LocalCmdMute,
	"静音":              LocalCmdMute,
	"关闭麦克风":           LocalCmdMute,
	"关麦":              LocalCmdMute,
	"闭麦":              LocalCmdMute,

	// Unmute
	"unmute":            LocalCmdUnmute,
	"unmute mic":        LocalCmdUnmute,
	"unmute microphone": LocalCmdUnmute,
	"turn on mic":       LocalCmdUnmute,
	"取消静音":              LocalCmdUnmute,
	"开启麦克风":             LocalCmdUnmute,
	"开麦":                LocalCmdUnmute,
	"恢复语音":              LocalCmdUnmute,

	// Open skills
	"skills":         LocalCmdOpenSkills,
	"open skills":    LocalCmdOpenSkills,
	"desktop skills": LocalCmdOpenSkills,
	"show skills":    LocalCmdOpenSkills,
	"技能":             LocalCmdOpenSkills,
	"打开技能":           LocalCmdOpenSkills,
	"桌面技能":           LocalCmdOpenSkills,
	"技能中心":           LocalCmdOpenSkills,
	"查看技能":           LocalCmdOpenSkills,

	// Open settings
	"settings":         LocalCmdOpenSettings,
	"open settings":    LocalCmdOpenSettings,
	"preferences":      LocalCmdOpenSettings,
	"open preferences": LocalCmdOpenSettings,
	"control center":   LocalCmdOpenSettings,
	"设置":               LocalCmdOpenSettings,
	"打开设置":             LocalCmdOpenSettings,
	"偏好设置":             LocalCmdOpenSettings,
	"控制中心":             LocalCmdOpenSettings,

	// Switch display
	"switch display": LocalCmdSwitchDisplay,
	"next display":   LocalCmdSwitchDisplay,
	"change display": LocalCmdSwitchDisplay,
	"switch monitor": LocalCmdSwitchDisplay,
	"next monitor":   LocalCmdSwitchDisplay,
	"switch screen":  LocalCmdSwitchDisplay,
	"切换屏幕":           LocalCmdSwitchDisplay,
	"切换显示器":          LocalCmdSwitchDisplay,
	"换个屏幕":           LocalCmdSwitchDisplay,
	"下一块屏幕":          LocalCmdSwitchDisplay,

	// Open sandbox
	"sandbox":          LocalCmdOpenSandbox,
	"open sandbox":     LocalCmdOpenSandbox,
	"practice":         LocalCmdOpenSandbox,
	"practice sandbox": LocalCmdOpenSandbox,
	"try sandbox":      LocalCmdOpenSandbox,
	"tutorial sandbox": LocalCmdOpenSandbox,
	"沙盒":               LocalCmdOpenSandbox,
	"打开沙盒":             LocalCmdOpenSandbox,
	"练习沙盒":             LocalCmdOpenSandbox,
	"打开练习沙盒":           LocalCmdOpenSandbox,
	"离线演练":             LocalCmdOpenSandbox,

	// Stop
	"stop":           LocalCmdStop,
	"stop now":       LocalCmdStop,
	"emergency stop": LocalCmdStop,
	"halt":           LocalCmdStop,
	"stop session":   LocalCmdStop,
	"stop guide":     LocalCmdStop,
	"停止":             LocalCmdStop,
	"立即停止":           LocalCmdStop,
	"紧急停止":           LocalCmdStop,
	"停下":             LocalCmdStop,
	"结束引导":           LocalCmdStop,
	"全部停止":           LocalCmdStop,

	// Show / hide numbered badges
	"show numbers":   LocalCmdShowNumbers,
	"number buttons": LocalCmdShowNumbers,
	"show labels":    LocalCmdShowNumbers,
	"显示编号":           LocalCmdShowNumbers,
	"显示数字":           LocalCmdShowNumbers,
	"标出编号":           LocalCmdShowNumbers,
	"按钮编号":           LocalCmdShowNumbers,
	"顯示編號":           LocalCmdShowNumbers,
	"顯示數字":           LocalCmdShowNumbers,
	"hide numbers":   LocalCmdHideNumbers,
	"隐藏编号":           LocalCmdHideNumbers,
	"关闭编号":           LocalCmdHideNumbers,
	"隱藏編號":           LocalCmdHideNumbers,
	"關閉編號":           LocalCmdHideNumbers,

	// Single-window scope lock / unlock (v0.7.10)
	"use this window":        LocalCmdLockWindow,
	"lock window":            LocalCmdLockWindow,
	"one window only":        LocalCmdLockWindow,
	"仅限当前窗口":                 LocalCmdLockWindow,
	"锁定当前窗口":                 LocalCmdLockWindow,
	"僅限目前視窗":                 LocalCmdLockWindow,
	"鎖定目前視窗":                 LocalCmdLockWindow,
	"このウィンドウのみ":              LocalCmdLockWindow,
	"ウィンドウをロック":              LocalCmdLockWindow,
	"nur ein fenster":        LocalCmdLockWindow,
	"fenster sperren":        LocalCmdLockWindow,
	"이 창만 사용":                LocalCmdLockWindow,
	"창 잠금":                   LocalCmdLockWindow,
	"solo una ventana":       LocalCmdLockWindow,
	"bloquear ventana":       LocalCmdLockWindow,
	"une seule fenêtre":      LocalCmdLockWindow,
	"verrouiller fenêtre":    LocalCmdLockWindow,
	"unlock window":          LocalCmdUnlockWindow,
	"all windows":            LocalCmdUnlockWindow,
	"解除窗口锁定":                 LocalCmdUnlockWindow,
	"取消窗口锁定":                 LocalCmdUnlockWindow,
	"解除視窗鎖定":                 LocalCmdUnlockWindow,
	"取消視窗鎖定":                 LocalCmdUnlockWindow,
	"ウィンドウロック解除":             LocalCmdUnlockWindow,
	"fenstersperre aufheben": LocalCmdUnlockWindow,
	"창 잠금 해제":                LocalCmdUnlockWindow,
	"desbloquear ventana":    LocalCmdUnlockWindow,
	"déverrouiller fenêtre":  LocalCmdUnlockWindow,
}

func normalizeLocalCommandInput(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	// Strip leading slash (e.g. "/stop", "/next") so power users can invoke commands cleanly.
	s = strings.TrimPrefix(s, "/")
	s = strings.TrimFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(".!?。！？,，~～;；", r)
	})
	if s == "" {
		return ""
	}
	return strings.Join(strings.Fields(s), " ")
}

// MatchLocalCommand matches normalized EN and ZH deterministic local commands.
// It uses exact normalized phrase matching so normal AI questions are never swallowed.
func MatchLocalCommand(raw string) (LocalCommandAction, bool) {
	norm := normalizeLocalCommandInput(raw)
	if norm == "" {
		return LocalCmdNone, false
	}
	act, ok := localCommandLookup[norm]
	if !ok {
		return LocalCmdNone, false
	}
	return act, true
}

// LocalCommandConfirmation returns a crisp localized status confirmation after a 0ms local command executes.
func LocalCommandConfirmation(action LocalCommandAction, lang Language) string {
	switch lang {
	case LangZH:
		return localCommandConfirmZH[action]
	case LangZHTW:
		return localCommandConfirmZHTW[action]
	case LangJA:
		return localCommandConfirmJA[action]
	case LangDE:
		return localCommandConfirmDE[action]
	case LangKO:
		return localCommandConfirmKO[action]
	case LangES:
		return localCommandConfirmES[action]
	case LangFR:
		return localCommandConfirmFR[action]
	default:
		return localCommandConfirmEN[action]
	}
}

var localCommandConfirmEN = map[LocalCommandAction]string{
	LocalCmdNextStep:      "Moved to next step",
	LocalCmdPrevStep:      "Moved to previous step",
	LocalCmdReplayMarks:   "Replayed screen marks",
	LocalCmdClearMarks:    "Cleared screen marks",
	LocalCmdPause:         "Guidance paused",
	LocalCmdResume:        "Guidance resumed",
	LocalCmdMute:          "Microphone muted",
	LocalCmdUnmute:        "Microphone unmuted",
	LocalCmdOpenSkills:    "Opened Desktop Skills",
	LocalCmdOpenSettings:  "Opened Settings",
	LocalCmdSwitchDisplay: "Switched display",
	LocalCmdOpenSandbox:   "Opened practice sandbox",
	LocalCmdStop:          "Stopped immediately",
	LocalCmdShowNumbers:   "Showing numbered controls",
	LocalCmdHideNumbers:   "Numbers hidden",
	LocalCmdLockWindow:    "Locked to the current window only",
	LocalCmdUnlockWindow:  "Window lock released",
}

var localCommandConfirmZH = map[LocalCommandAction]string{
	LocalCmdNextStep:      "已切换到下一步",
	LocalCmdPrevStep:      "已回到上一步",
	LocalCmdReplayMarks:   "已重放当前屏幕标注",
	LocalCmdClearMarks:    "已清除屏幕标注",
	LocalCmdPause:         "已暂停引导",
	LocalCmdResume:        "已继续引导",
	LocalCmdMute:          "已静音麦克风",
	LocalCmdUnmute:        "已开启麦克风",
	LocalCmdOpenSkills:    "已打开桌面技能",
	LocalCmdOpenSettings:  "已打开设置",
	LocalCmdSwitchDisplay: "已切换引导屏幕",
	LocalCmdOpenSandbox:   "已打开练习沙盒",
	LocalCmdStop:          "已立即停止",
	LocalCmdShowNumbers:   "已显示控件编号",
	LocalCmdHideNumbers:   "已隐藏编号",
	LocalCmdLockWindow:    "已锁定当前窗口，仅在该窗口内操作",
	LocalCmdUnlockWindow:  "已解除单窗口锁定",
}

var localCommandConfirmZHTW = map[LocalCommandAction]string{
	LocalCmdNextStep:      "已切換到下一步",
	LocalCmdPrevStep:      "已回到上一步",
	LocalCmdReplayMarks:   "已重放目前螢幕標註",
	LocalCmdClearMarks:    "已清除螢幕標註",
	LocalCmdPause:         "已暫停引導",
	LocalCmdResume:        "已繼續引導",
	LocalCmdMute:          "已靜音麥克風",
	LocalCmdUnmute:        "已開啟麥克風",
	LocalCmdOpenSkills:    "已開啟桌面技能",
	LocalCmdOpenSettings:  "已開啟設定",
	LocalCmdSwitchDisplay: "已切換引導螢幕",
	LocalCmdOpenSandbox:   "已開啟練習沙盒",
	LocalCmdStop:          "已立即停止",
	LocalCmdShowNumbers:   "已顯示控制項編號",
	LocalCmdHideNumbers:   "已隱藏編號",
	LocalCmdLockWindow:    "已鎖定目前視窗，僅在該視窗內操作",
	LocalCmdUnlockWindow:  "已解除單視窗鎖定",
}

var localCommandConfirmJA = map[LocalCommandAction]string{
	LocalCmdNextStep:      "次のステップに進みました",
	LocalCmdPrevStep:      "前のステップに戻りました",
	LocalCmdReplayMarks:   "画面のマークを再表示しました",
	LocalCmdClearMarks:    "画面のマークを消去しました",
	LocalCmdPause:         "ガイドを一時停止しました",
	LocalCmdResume:        "ガイドを再開しました",
	LocalCmdMute:          "マイクをミュートしました",
	LocalCmdUnmute:        "マイクのミュートを解除しました",
	LocalCmdOpenSkills:    "デスクトップスキルを開きました",
	LocalCmdOpenSettings:  "設定を開きました",
	LocalCmdSwitchDisplay: "表示ディスプレイを切り替えました",
	LocalCmdOpenSandbox:   "練習サンドボックスを開きました",
	LocalCmdStop:          "すぐに停止しました",
	LocalCmdShowNumbers:   "コントロール番号を表示しました",
	LocalCmdHideNumbers:   "番号を非表示にしました",
	LocalCmdLockWindow:    "現在のウィンドウのみにロックしました",
	LocalCmdUnlockWindow:  "ウィンドウロックを解除しました",
}

var localCommandConfirmDE = map[LocalCommandAction]string{
	LocalCmdNextStep:      "Zum nächsten Schritt gewechselt",
	LocalCmdPrevStep:      "Zum vorherigen Schritt zurück",
	LocalCmdReplayMarks:   "Markierungen erneut abgespielt",
	LocalCmdClearMarks:    "Bildschirmmarkierungen gelöscht",
	LocalCmdPause:         "Anleitung pausiert",
	LocalCmdResume:        "Anleitung fortgesetzt",
	LocalCmdMute:          "Mikrofon stummgeschaltet",
	LocalCmdUnmute:        "Mikrofon aktiviert",
	LocalCmdOpenSkills:    "Desktop-Skills geöffnet",
	LocalCmdOpenSettings:  "Einstellungen geöffnet",
	LocalCmdSwitchDisplay: "Bildschirm gewechselt",
	LocalCmdOpenSandbox:   "Übungs-Sandbox geöffnet",
	LocalCmdStop:          "Sofort gestoppt",
	LocalCmdShowNumbers:   "Nummern werden angezeigt",
	LocalCmdHideNumbers:   "Nummern ausgeblendet",
	LocalCmdLockWindow:    "Auf das aktuelle Fenster beschränkt",
	LocalCmdUnlockWindow:  "Fenstersperre aufgehoben",
}

var localCommandConfirmKO = map[LocalCommandAction]string{
	LocalCmdNextStep:      "다음 단계로 이동했습니다",
	LocalCmdPrevStep:      "이전 단계로 돌아갔습니다",
	LocalCmdReplayMarks:   "화면 표시를 다시 재생했습니다",
	LocalCmdClearMarks:    "화면 표시를 지웠습니다",
	LocalCmdPause:         "안내를 일시 중지했습니다",
	LocalCmdResume:        "안내를 다시 시작했습니다",
	LocalCmdMute:          "마이크를 음소거했습니다",
	LocalCmdUnmute:        "마이크 음소거를 해제했습니다",
	LocalCmdOpenSkills:    "데스크톱 스킬을 열었습니다",
	LocalCmdOpenSettings:  "설정을 열었습니다",
	LocalCmdSwitchDisplay: "디스플레이를 전환했습니다",
	LocalCmdOpenSandbox:   "연습 샌드박스를 열었습니다",
	LocalCmdStop:          "즉시 중지했습니다",
	LocalCmdShowNumbers:   "컨트롤 번호를 표시했습니다",
	LocalCmdHideNumbers:   "번호를 숨겼습니다",
	LocalCmdLockWindow:    "현재 창으로만 범위를 잠갔습니다",
	LocalCmdUnlockWindow:  "창 잠금을 해제했습니다",
}

var localCommandConfirmES = map[LocalCommandAction]string{
	LocalCmdNextStep:      "Paso siguiente activado",
	LocalCmdPrevStep:      "Paso anterior activado",
	LocalCmdReplayMarks:   "Marcas en pantalla repetidas",
	LocalCmdClearMarks:    "Marcas en pantalla borradas",
	LocalCmdPause:         "Guía en pausa",
	LocalCmdResume:        "Guía reanudada",
	LocalCmdMute:          "Micrófono silenciado",
	LocalCmdUnmute:        "Micrófono activado",
	LocalCmdOpenSkills:    "Skills de escritorio abiertos",
	LocalCmdOpenSettings:  "Ajustes abiertos",
	LocalCmdSwitchDisplay: "Pantalla cambiada",
	LocalCmdOpenSandbox:   "Sandbox de práctica abierto",
	LocalCmdStop:          "Detenido de inmediato",
	LocalCmdShowNumbers:   "Mostrando números en pantalla",
	LocalCmdHideNumbers:   "Números ocultos",
	LocalCmdLockWindow:    "Bloqueado solo a la ventana actual",
	LocalCmdUnlockWindow:  "Bloqueo de ventana liberado",
}

var localCommandConfirmFR = map[LocalCommandAction]string{
	LocalCmdNextStep:      "Passé à l'étape suivante",
	LocalCmdPrevStep:      "Revenu à l'étape précédente",
	LocalCmdReplayMarks:   "Repères écran rejoués",
	LocalCmdClearMarks:    "Repères écran effacés",
	LocalCmdPause:         "Guidage en pause",
	LocalCmdResume:        "Guidage repris",
	LocalCmdMute:          "Microphone coupé",
	LocalCmdUnmute:        "Microphone réactivé",
	LocalCmdOpenSkills:    "Skills bureau ouverts",
	LocalCmdOpenSettings:  "Réglages ouverts",
	LocalCmdSwitchDisplay: "Écran changé",
	LocalCmdOpenSandbox:   "Bac à sable ouvert",
	LocalCmdStop:          "Arrêté immédiatement",
	LocalCmdShowNumbers:   "Numéros affichés",
	LocalCmdHideNumbers:   "Numéros masqués",
	LocalCmdLockWindow:    "Verrouillé sur la fenêtre actuelle",
	LocalCmdUnlockWindow:  "Verrouillage de fenêtre levé",
}

// LocalCommandCheatSheet returns the ordered list of all 15 M1-safe local commands for
// display inside Quick Settings ("More -> What you can say").
// Non-EN/ZH locales display matched EN/ZH trigger phrases alongside native descriptions.
func LocalCommandCheatSheet(lang Language) []LocalCommandHelpItem {
	switch lang {
	case LangZH:
		return []LocalCommandHelpItem{
			{Action: LocalCmdNextStep, Phrase: "下一步", Description: "前进到当前技能的下一步引导", Category: "引导"},
			{Action: LocalCmdPrevStep, Phrase: "上一步", Description: "返回上一个引导步骤", Category: "引导"},
			{Action: LocalCmdReplayMarks, Phrase: "重放标注", Description: "重新动画播放最近一次屏幕高亮", Category: "标注"},
			{Action: LocalCmdClearMarks, Phrase: "清除标注", Description: "立即清空所有屏幕标注覆盖层", Category: "标注"},
			{Action: LocalCmdPause, Phrase: "暂停", Description: "暂停当前引导与语音响应", Category: "控制"},
			{Action: LocalCmdResume, Phrase: "继续", Description: "恢复已暂停的引导", Category: "控制"},
			{Action: LocalCmdMute, Phrase: "静音", Description: "关闭麦克风输入", Category: "语音"},
			{Action: LocalCmdUnmute, Phrase: "取消静音", Description: "重新开启麦克风输入", Category: "语音"},
			{Action: LocalCmdOpenSkills, Phrase: "打开技能", Description: "打开桌面技能面板", Category: "快捷"},
			{Action: LocalCmdOpenSettings, Phrase: "打开设置", Description: "打开设置面板", Category: "快捷"},
			{Action: LocalCmdSwitchDisplay, Phrase: "切换屏幕", Description: "在多个显示器间切换引导目标", Category: "快捷"},
			{Action: LocalCmdOpenSandbox, Phrase: "打开沙盒", Description: "打开离线练习沙盒窗口", Category: "快捷"},
			{Action: LocalCmdStop, Phrase: "停止", Description: "紧急停止当前任务并清空标注", Category: "控制"},
			{Action: LocalCmdShowNumbers, Phrase: "显示编号", Description: "为当前窗口的可点击控件标出数字编号", Category: "标注"},
			{Action: LocalCmdHideNumbers, Phrase: "隐藏编号", Description: "关闭并清除屏幕上的所有数字编号", Category: "标注"},
			{Action: LocalCmdLockWindow, Phrase: "仅限当前窗口", Description: "将受控执行锁定到当前前台窗口", Category: "控制"},
			{Action: LocalCmdUnlockWindow, Phrase: "解除窗口锁定", Description: "解除单窗口执行作用域锁", Category: "控制"},
		}
	case LangZHTW:
		return []LocalCommandHelpItem{
			{Action: LocalCmdNextStep, Phrase: "下一步 / next step", Description: "前進到目前技能的下一步引導", Category: "引導"},
			{Action: LocalCmdPrevStep, Phrase: "上一步 / previous step", Description: "返回上一個引導步驟", Category: "引導"},
			{Action: LocalCmdReplayMarks, Phrase: "重放标注 / replay marks", Description: "重新動畫播放最近一次螢幕高亮", Category: "標註"},
			{Action: LocalCmdClearMarks, Phrase: "清除标注 / clear marks", Description: "立即清空所有螢幕標註覆蓋層", Category: "標註"},
			{Action: LocalCmdPause, Phrase: "暂停 / pause", Description: "暫停目前引導與語音回應", Category: "控制"},
			{Action: LocalCmdResume, Phrase: "继续 / resume", Description: "恢復已暫停的引導", Category: "控制"},
			{Action: LocalCmdMute, Phrase: "静音 / mute", Description: "關閉麥克風輸入", Category: "語音"},
			{Action: LocalCmdUnmute, Phrase: "取消静音 / unmute", Description: "重新開啟麥克風輸入", Category: "語音"},
			{Action: LocalCmdOpenSkills, Phrase: "打开技能 / open skills", Description: "開啟桌面技能面板", Category: "快捷"},
			{Action: LocalCmdOpenSettings, Phrase: "打开设置 / open settings", Description: "開啟設定面板", Category: "快捷"},
			{Action: LocalCmdSwitchDisplay, Phrase: "切换屏幕 / switch display", Description: "在多個顯示器間切換引導目標", Category: "快捷"},
			{Action: LocalCmdOpenSandbox, Phrase: "打开沙盒 / open sandbox", Description: "開啟離線練習沙盒視窗", Category: "快捷"},
			{Action: LocalCmdStop, Phrase: "停止 / stop", Description: "緊急停止目前任務並清空標註", Category: "控制"},
			{Action: LocalCmdShowNumbers, Phrase: "显示编号 / show numbers", Description: "為目前視窗的可點擊控制項標出數字編號", Category: "標註"},
			{Action: LocalCmdHideNumbers, Phrase: "隐藏编号 / hide numbers", Description: "關閉並清除螢幕上的所有數字編號", Category: "標註"},
			{Action: LocalCmdLockWindow, Phrase: "僅限目前視窗 / use this window", Description: "將受控執行鎖定到目前前景視窗", Category: "控制"},
			{Action: LocalCmdUnlockWindow, Phrase: "解除視窗鎖定 / unlock window", Description: "解除單視窗執行作用域鎖", Category: "控制"},
		}
	case LangJA:
		return []LocalCommandHelpItem{
			{Action: LocalCmdNextStep, Phrase: "next step", Description: "現在のスキルの次のステップへ進む", Category: "ガイド"},
			{Action: LocalCmdPrevStep, Phrase: "previous step", Description: "1つ前のガイドステップへ戻る", Category: "ガイド"},
			{Action: LocalCmdReplayMarks, Phrase: "replay marks", Description: "直近の画面ハイライトを再表示する", Category: "マーク"},
			{Action: LocalCmdClearMarks, Phrase: "clear marks", Description: "画面上のマークをすべて消去する", Category: "マーク"},
			{Action: LocalCmdPause, Phrase: "pause", Description: "現在のガイドと応答を一時停止する", Category: "制御"},
			{Action: LocalCmdResume, Phrase: "resume", Description: "一時停止中のガイドを再開する", Category: "制御"},
			{Action: LocalCmdMute, Phrase: "mute", Description: "マイク入力をミュートする", Category: "音声"},
			{Action: LocalCmdUnmute, Phrase: "unmute", Description: "マイク入力のミュートを解除する", Category: "音声"},
			{Action: LocalCmdOpenSkills, Phrase: "open skills", Description: "デスクトップスキルパネルを開く", Category: "クイック"},
			{Action: LocalCmdOpenSettings, Phrase: "open settings", Description: "設定パネルを開く", Category: "クイック"},
			{Action: LocalCmdSwitchDisplay, Phrase: "switch display", Description: "ガイド対象のディスプレイを切り替える", Category: "クイック"},
			{Action: LocalCmdOpenSandbox, Phrase: "open sandbox", Description: "オフライン練習サンドボックスを開く", Category: "クイック"},
			{Action: LocalCmdStop, Phrase: "stop", Description: "即座に停止してマークを消去する", Category: "制御"},
			{Action: LocalCmdShowNumbers, Phrase: "show numbers", Description: "操作可能な要素に番号を表示する", Category: "マーク"},
			{Action: LocalCmdHideNumbers, Phrase: "hide numbers", Description: "画面上の番号を非表示にして消去する", Category: "マーク"},
			{Action: LocalCmdLockWindow, Phrase: "use this window", Description: "現在の前面ウィンドウのみに操作範囲をロックする", Category: "制御"},
			{Action: LocalCmdUnlockWindow, Phrase: "unlock window", Description: "単一ウィンドウロックを解除する", Category: "制御"},
		}
	case LangDE:
		return []LocalCommandHelpItem{
			{Action: LocalCmdNextStep, Phrase: "next step", Description: "Zum nächsten geführten Schritt weitergehen", Category: "Hilfe"},
			{Action: LocalCmdPrevStep, Phrase: "previous step", Description: "Einen geführten Schritt zurückgehen", Category: "Hilfe"},
			{Action: LocalCmdReplayMarks, Phrase: "replay marks", Description: "Letzte Bildschirmmarkierungen wiederholen", Category: "Marken"},
			{Action: LocalCmdClearMarks, Phrase: "clear marks", Description: "Alle Overlay-Markierungen löschen", Category: "Marken"},
			{Action: LocalCmdPause, Phrase: "pause", Description: "Aktuelle Anleitung und Antwort pausieren", Category: "Steuerung"},
			{Action: LocalCmdResume, Phrase: "resume", Description: "Pausierte Anleitung fortsetzen", Category: "Steuerung"},
			{Action: LocalCmdMute, Phrase: "mute", Description: "Mikrofoneingang stummschalten", Category: "Sprache"},
			{Action: LocalCmdUnmute, Phrase: "unmute", Description: "Mikrofoneingang aktivieren", Category: "Sprache"},
			{Action: LocalCmdOpenSkills, Phrase: "open skills", Description: "Desktop-Skills öffnen", Category: "Schnell"},
			{Action: LocalCmdOpenSettings, Phrase: "open settings", Description: "Einstellungen öffnen", Category: "Schnell"},
			{Action: LocalCmdSwitchDisplay, Phrase: "switch display", Description: "Zielbildschirm für die Anleitung wechseln", Category: "Schnell"},
			{Action: LocalCmdOpenSandbox, Phrase: "open sandbox", Description: "Offline-Übungs-Sandbox öffnen", Category: "Schnell"},
			{Action: LocalCmdStop, Phrase: "stop", Description: "Sofort stoppen und Markierungen löschen", Category: "Steuerung"},
			{Action: LocalCmdShowNumbers, Phrase: "show numbers", Description: "Klickbare Elemente im Fenster nummerieren", Category: "Marken"},
			{Action: LocalCmdHideNumbers, Phrase: "hide numbers", Description: "Alle Nummern auf dem Bildschirm ausblenden", Category: "Marken"},
			{Action: LocalCmdLockWindow, Phrase: "use this window", Description: "Ausführung auf das aktuelle Fenster beschränken", Category: "Steuerung"},
			{Action: LocalCmdUnlockWindow, Phrase: "unlock window", Description: "Einzelfenster-Sperre aufheben", Category: "Steuerung"},
		}
	case LangKO:
		return []LocalCommandHelpItem{
			{Action: LocalCmdNextStep, Phrase: "next step", Description: "현재 스킬의 다음 안내 단계로 이동", Category: "안내"},
			{Action: LocalCmdPrevStep, Phrase: "previous step", Description: "이전 안내 단계로 돌아가기", Category: "안내"},
			{Action: LocalCmdReplayMarks, Phrase: "replay marks", Description: "최근 화면 강조 표시를 다시 재생", Category: "표시"},
			{Action: LocalCmdClearMarks, Phrase: "clear marks", Description: "화면의 모든 오버레이 표시 지우기", Category: "표시"},
			{Action: LocalCmdPause, Phrase: "pause", Description: "현재 안내와 응답을 일시 중지", Category: "제어"},
			{Action: LocalCmdResume, Phrase: "resume", Description: "일시 중지된 안내를 다시 시작", Category: "제어"},
			{Action: LocalCmdMute, Phrase: "mute", Description: "마이크 입력 음소거", Category: "음성"},
			{Action: LocalCmdUnmute, Phrase: "unmute", Description: "마이크 입력 음소거 해제", Category: "음성"},
			{Action: LocalCmdOpenSkills, Phrase: "open skills", Description: "데스크톱 스킬 패널 열기", Category: "빠른 실행"},
			{Action: LocalCmdOpenSettings, Phrase: "open settings", Description: "설정 패널 열기", Category: "빠른 실행"},
			{Action: LocalCmdSwitchDisplay, Phrase: "switch display", Description: "안내할 대상 디스플레이 전환", Category: "빠른 실행"},
			{Action: LocalCmdOpenSandbox, Phrase: "open sandbox", Description: "오프라인 연습 샌드박스 열기", Category: "빠른 실행"},
			{Action: LocalCmdStop, Phrase: "stop", Description: "즉시 중지하고 표시 모두 지우기", Category: "제어"},
			{Action: LocalCmdShowNumbers, Phrase: "show numbers", Description: "활성 창의 클릭 가능한 항목에 번호 표시", Category: "표시"},
			{Action: LocalCmdHideNumbers, Phrase: "hide numbers", Description: "화면에 표시된 모든 번호 숨기기", Category: "표시"},
			{Action: LocalCmdLockWindow, Phrase: "use this window", Description: "제어 실행 범위를 현재 창으로 잠그기", Category: "제어"},
			{Action: LocalCmdUnlockWindow, Phrase: "unlock window", Description: "단일 창 잠금 해제", Category: "제어"},
		}
	case LangES:
		return []LocalCommandHelpItem{
			{Action: LocalCmdNextStep, Phrase: "next step", Description: "Avanzar al siguiente paso guiado", Category: "Guía"},
			{Action: LocalCmdPrevStep, Phrase: "previous step", Description: "Volver al paso guiado anterior", Category: "Guía"},
			{Action: LocalCmdReplayMarks, Phrase: "replay marks", Description: "Repetir los últimos resaltados en pantalla", Category: "Marcas"},
			{Action: LocalCmdClearMarks, Phrase: "clear marks", Description: "Borrar todas las marcas de superposición", Category: "Marcas"},
			{Action: LocalCmdPause, Phrase: "pause", Description: "Pausar la guía y respuesta actual", Category: "Control"},
			{Action: LocalCmdResume, Phrase: "resume", Description: "Reanudar la guía pausada", Category: "Control"},
			{Action: LocalCmdMute, Phrase: "mute", Description: "Silenciar la entrada del micrófono", Category: "Voz"},
			{Action: LocalCmdUnmute, Phrase: "unmute", Description: "Activar la entrada del micrófono", Category: "Voz"},
			{Action: LocalCmdOpenSkills, Phrase: "open skills", Description: "Abrir el panel de Skills de escritorio", Category: "Rápido"},
			{Action: LocalCmdOpenSettings, Phrase: "open settings", Description: "Abrir el panel de Ajustes", Category: "Rápido"},
			{Action: LocalCmdSwitchDisplay, Phrase: "switch display", Description: "Cambiar la pantalla objetivo de la guía", Category: "Rápido"},
			{Action: LocalCmdOpenSandbox, Phrase: "open sandbox", Description: "Abrir el sandbox offline de práctica", Category: "Rápido"},
			{Action: LocalCmdStop, Phrase: "stop", Description: "Detener de inmediato y borrar marcas", Category: "Control"},
			{Action: LocalCmdShowNumbers, Phrase: "show numbers", Description: "Numerar controles clicables en la ventana", Category: "Marcas"},
			{Action: LocalCmdHideNumbers, Phrase: "hide numbers", Description: "Ocultar y borrar todos los números", Category: "Marcas"},
			{Action: LocalCmdLockWindow, Phrase: "use this window", Description: "Limitar la ejecución solo a la ventana actual", Category: "Control"},
			{Action: LocalCmdUnlockWindow, Phrase: "unlock window", Description: "Liberar el bloqueo de ventana única", Category: "Control"},
		}
	case LangFR:
		return []LocalCommandHelpItem{
			{Action: LocalCmdNextStep, Phrase: "next step", Description: "Passer à l'étape guidée suivante", Category: "Guide"},
			{Action: LocalCmdPrevStep, Phrase: "previous step", Description: "Revenir à l'étape guidée précédente", Category: "Guide"},
			{Action: LocalCmdReplayMarks, Phrase: "replay marks", Description: "Rejouer les derniers surlignages à l'écran", Category: "Repères"},
			{Action: LocalCmdClearMarks, Phrase: "clear marks", Description: "Effacer tous les repères superposés", Category: "Repères"},
			{Action: LocalCmdPause, Phrase: "pause", Description: "Mettre le guidage et la réponse en pause", Category: "Contrôle"},
			{Action: LocalCmdResume, Phrase: "resume", Description: "Reprendre le guidage en pause", Category: "Contrôle"},
			{Action: LocalCmdMute, Phrase: "mute", Description: "Couper l'entrée du microphone", Category: "Voix"},
			{Action: LocalCmdUnmute, Phrase: "unmute", Description: "Réactiver l'entrée du microphone", Category: "Voix"},
			{Action: LocalCmdOpenSkills, Phrase: "open skills", Description: "Ouvrir le panneau des Skills bureau", Category: "Rapide"},
			{Action: LocalCmdOpenSettings, Phrase: "open settings", Description: "Ouvrir le panneau des Réglages", Category: "Rapide"},
			{Action: LocalCmdSwitchDisplay, Phrase: "switch display", Description: "Changer l'écran cible du guidage", Category: "Rapide"},
			{Action: LocalCmdOpenSandbox, Phrase: "open sandbox", Description: "Ouvrir le bac à sable hors ligne", Category: "Rapide"},
			{Action: LocalCmdStop, Phrase: "stop", Description: "Arrêter immédiatement et effacer les repères", Category: "Contrôle"},
			{Action: LocalCmdShowNumbers, Phrase: "show numbers", Description: "Numéroter les contrôles cliquables actifs", Category: "Repères"},
			{Action: LocalCmdHideNumbers, Phrase: "hide numbers", Description: "Masquer et effacer tous les numéros", Category: "Repères"},
			{Action: LocalCmdLockWindow, Phrase: "use this window", Description: "Limiter l'exécution à la fenêtre actuelle", Category: "Contrôle"},
			{Action: LocalCmdUnlockWindow, Phrase: "unlock window", Description: "Lever le verrouillage de fenêtre unique", Category: "Contrôle"},
		}
	default:
		return []LocalCommandHelpItem{
			{Action: LocalCmdNextStep, Phrase: "next step", Description: "Advance to the next guided step", Category: "Guide"},
			{Action: LocalCmdPrevStep, Phrase: "previous step", Description: "Go back one guided step", Category: "Guide"},
			{Action: LocalCmdReplayMarks, Phrase: "replay marks", Description: "Replay the latest screen highlights", Category: "Marks"},
			{Action: LocalCmdClearMarks, Phrase: "clear marks", Description: "Clear all screen overlay marks", Category: "Marks"},
			{Action: LocalCmdPause, Phrase: "pause", Description: "Pause current guidance and reply", Category: "Control"},
			{Action: LocalCmdResume, Phrase: "resume", Description: "Resume paused guidance", Category: "Control"},
			{Action: LocalCmdMute, Phrase: "mute", Description: "Mute microphone input", Category: "Voice"},
			{Action: LocalCmdUnmute, Phrase: "unmute", Description: "Unmute microphone input", Category: "Voice"},
			{Action: LocalCmdOpenSkills, Phrase: "open skills", Description: "Open Desktop Skills panel", Category: "Quick"},
			{Action: LocalCmdOpenSettings, Phrase: "open settings", Description: "Open Settings panel", Category: "Quick"},
			{Action: LocalCmdSwitchDisplay, Phrase: "switch display", Description: "Switch target display for guidance", Category: "Quick"},
			{Action: LocalCmdOpenSandbox, Phrase: "open sandbox", Description: "Open offline practice sandbox", Category: "Quick"},
			{Action: LocalCmdStop, Phrase: "stop", Description: "Stop immediately and clear marks", Category: "Control"},
			{Action: LocalCmdShowNumbers, Phrase: "show numbers", Description: "Number clickable controls in the active window", Category: "Marks"},
			{Action: LocalCmdHideNumbers, Phrase: "hide numbers", Description: "Hide and clear all numbered control badges", Category: "Marks"},
			{Action: LocalCmdLockWindow, Phrase: "use this window", Description: "Lock controlled execution to the current window only", Category: "Control"},
			{Action: LocalCmdUnlockWindow, Phrase: "unlock window", Description: "Release the single-window scope lock", Category: "Control"},
		}
	}
}
