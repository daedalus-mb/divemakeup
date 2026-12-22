package main

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"log/slog"
	"math"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
)

//go:embed app-icon.png
var approvalAppIconPNG []byte

// Self-contained 8-locale resolution for isolated cmd/dive-approval (AGENTS.md §2.3: never imports internal/ui).
func normalizeApprovalLocaleTag(raw string) string {
	s := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(raw, "_", "-")))
	if idx := strings.IndexAny(s, ".@"); idx >= 0 {
		s = s[:idx]
	}
	switch {
	case s == "zh-tw" || s == "zh-hk" || s == "zh-mo" || strings.HasPrefix(s, "zh-hant"):
		return "zh-TW"
	case s == "zh" || s == "zh-cn" || s == "zh-sg" || strings.HasPrefix(s, "zh-hans") || strings.HasPrefix(s, "zh-"):
		return "zh"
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
	case s == "en" || strings.HasPrefix(s, "en-"):
		return "en"
	default:
		return ""
	}
}

func isCLocale(raw string) bool {
	u := strings.ToUpper(strings.TrimSpace(raw))
	return u == "C" || u == "POSIX" || strings.HasPrefix(u, "C.") || strings.HasPrefix(u, "POSIX.")
}

func matchApprovalLang(locales ...string) string {
	for _, raw := range locales {
		for _, part := range strings.Split(raw, ":") {
			if code := normalizeApprovalLocaleTag(part); code != "" {
				return code
			}
		}
	}
	return ""
}

func resolveApprovalLang(locales ...string) string {
	if code := matchApprovalLang(locales...); code != "" {
		return code
	}
	return "en"
}

func resolveApprovalLangFromEnv(osLocales ...string) string {
	// Explicit app override env var takes highest priority.
	if v := strings.TrimSpace(os.Getenv("DIVE_LANG")); v != "" {
		if code := matchApprovalLang(v); code != "" {
			return code
		}
	}
	// POSIX/gettext semantics: explicit LC_ALL=C/POSIX forces English without consulting LANGUAGE or OS locales.
	if lcAll := strings.TrimSpace(os.Getenv("LC_ALL")); lcAll != "" {
		if isCLocale(lcAll) {
			return "en"
		}
		if code := matchApprovalLang(lcAll); code != "" {
			return code
		}
	}
	for _, env := range []string{"LANGUAGE", "LC_MESSAGES", "LANG"} {
		if v := strings.TrimSpace(os.Getenv(env)); v != "" {
			if code := matchApprovalLang(v); code != "" {
				return code
			}
		}
	}
	return resolveApprovalLang(osLocales...)
}

func currentApprovalLang() string {
	osLocales := append([]string(nil), mygo.App.PreferredLanguages()...)
	if loc := strings.TrimSpace(mygo.App.Locale()); loc != "" {
		osLocales = append(osLocales, loc)
	}
	return resolveApprovalLangFromEnv(osLocales...)
}

type approvalCopy struct {
	windowTitle          string
	title                string
	sourceLabel          string
	targetLabel          string
	riskLabel            string
	epochLabel           string
	echoLabel            string
	redactedText         string
	sourceRuntime        string
	sourceMCP            string
	sourceUI             string
	activeWindow         string
	riskL3               string
	riskL2               string
	riskL1               string
	riskL0               string
	notePrefix           string
	actOpenApp           string
	actOpenURL           string
	actClick             string
	actDoubleClick       string
	actRightClick        string
	actDrag              string
	actScroll            string
	actText              string
	actHotkey            string
	actFocusWindow       string
	actMove              string
	actRelease           string
	safetyLabel          string
	modeFullAuto         string
	modeAIAuto           string
	modeStandard         string
	modeReadOnly         string
	fullAutoWarn         string
	fullAutoCancel       string
	fullAutoConfirm      string
	confirmScroll        string
	rejectBtn            string
	approveBtn           string
	truncatedWarning     string
	deliverApproveFailed string
	deliverRejectFailed  string
}

var approvalCopyTable = map[string]approvalCopy{
	"en": {
		windowTitle:          "Dive Makeup Security Approval",
		title:                "Security Approval Required",
		sourceLabel:          "Source",
		targetLabel:          "Target App",
		riskLabel:            "Risk Tier",
		epochLabel:           "Epoch",
		echoLabel:            "Typed Text",
		redactedText:         "<redacted>",
		sourceRuntime:        "AI Runtime",
		sourceMCP:            "MCP Client",
		sourceUI:             "UI Command",
		activeWindow:         "Active Window",
		riskL3:               "High Risk (L3)",
		riskL2:               "Interactive (L2)",
		riskL1:               "Low Risk (L1)",
		riskL0:               "Observe (L0)",
		notePrefix:           "\nNote: %s",
		actOpenApp:           `Open application "%s"`,
		actOpenURL:           "Open URL %s",
		actClick:             "Click at %s",
		actDoubleClick:       "Double-click at %s",
		actRightClick:        "Right-click at %s",
		actDrag:              "Drag %s",
		actScroll:            "Scroll window",
		actText:              "Type text into target window",
		actHotkey:            "Press shortcut %s",
		actFocusWindow:       "Focus window %s",
		actMove:              "Move pointer to %s",
		actRelease:           "Release input controls",
		safetyLabel:          "Operation Safety",
		modeFullAuto:         "Full Auto",
		modeAIAuto:           "AI Auto",
		modeStandard:         "Ask First",
		modeReadOnly:         "Read-Only",
		fullAutoWarn:         "Full Auto skips all approval popups and unmasks sensitive windows for VM password/admin prompts (Esc stops). Enable & approve?",
		fullAutoCancel:       "Cancel",
		fullAutoConfirm:      "Enable & Approve",
		confirmScroll:        "Confirm Full Payload Read",
		rejectBtn:            "Reject",
		approveBtn:           "Approve Action",
		truncatedWarning:     payloadTruncatedWarning,
		deliverApproveFailed: "Failed to deliver approval decision. Please retry or reject.",
		deliverRejectFailed:  "Failed to deliver rejection decision. Please retry.",
	},
	"zh": {
		windowTitle:          "Dive Makeup 安全审批",
		title:                "高危操作安全确认",
		sourceLabel:          "来源",
		targetLabel:          "目标应用",
		riskLabel:            "风险等级",
		epochLabel:           "代次",
		echoLabel:            "输入文本",
		redactedText:         "<已隐藏敏感内容>",
		sourceRuntime:        "AI 执行引擎",
		sourceMCP:            "MCP 客户端",
		sourceUI:             "界面指令",
		activeWindow:         "当前活动窗口",
		riskL3:               "高风险 (L3)",
		riskL2:               "常规交互 (L2)",
		riskL1:               "低风险 (L1)",
		riskL0:               "只读观测 (L0)",
		notePrefix:           "\n备注：%s",
		actOpenApp:           "打开应用「%s」",
		actOpenURL:           "打开链接 %s",
		actClick:             "点击位置 %s",
		actDoubleClick:       "双击位置 %s",
		actRightClick:        "右键点击 %s",
		actDrag:              "拖拽操作 %s",
		actScroll:            "滚动窗口内容",
		actText:              "向目标窗口输入文本",
		actHotkey:            "按下快捷键 %s",
		actFocusWindow:       "切换至窗口 %s",
		actMove:              "移动指针至 %s",
		actRelease:           "释放输入控制",
		safetyLabel:          "操作安全",
		modeFullAuto:         "全开放",
		modeAIAuto:           "AI 自动",
		modeStandard:         "需审批",
		modeReadOnly:         "只读",
		fullAutoWarn:         "全开放将免除一切审批弹窗并关闭敏感窗口画面遮罩（供 VM 密码/管理员操作，Esc 急停），确认开启并放行？",
		fullAutoCancel:       "取消",
		fullAutoConfirm:      "确认全开放并放行",
		confirmScroll:        "确认已完整阅读",
		rejectBtn:            "拒绝",
		approveBtn:           "允许此操作",
		truncatedWarning:     "内容已截断；已安全拦截，禁止批准。",
		deliverApproveFailed: "审批结果发送失败，请重试或拒绝此操作。",
		deliverRejectFailed:  "拒绝结果发送失败，请重试。",
	},
	"zh-TW": {
		windowTitle:          "Dive Makeup 安全審批",
		title:                "高風險操作安全確認",
		sourceLabel:          "來源",
		targetLabel:          "目標應用",
		riskLabel:            "風險等級",
		epochLabel:           "代次",
		echoLabel:            "輸入文字",
		redactedText:         "<已隱藏敏感內容>",
		sourceRuntime:        "AI 執行引擎",
		sourceMCP:            "MCP 用戶端",
		sourceUI:             "介面指令",
		activeWindow:         "目前作用中視窗",
		riskL3:               "高風險 (L3)",
		riskL2:               "常規互動 (L2)",
		riskL1:               "低風險 (L1)",
		riskL0:               "唯讀觀測 (L0)",
		notePrefix:           "\n備註：%s",
		actOpenApp:           "開啟應用「%s」",
		actOpenURL:           "開啟連結 %s",
		actClick:             "點擊位置 %s",
		actDoubleClick:       "雙擊位置 %s",
		actRightClick:        "右鍵點擊 %s",
		actDrag:              "拖曳操作 %s",
		actScroll:            "捲動視窗內容",
		actText:              "向目標視窗輸入文字",
		actHotkey:            "按下快捷鍵 %s",
		actFocusWindow:       "切換至視窗 %s",
		actMove:              "移動指標至 %s",
		actRelease:           "釋放輸入控制",
		safetyLabel:          "操作安全",
		modeFullAuto:         "全開放",
		modeAIAuto:           "AI 自動",
		modeStandard:         "需審批",
		modeReadOnly:         "唯讀",
		fullAutoWarn:         "全開放將免除一切審批彈窗並關閉敏感視窗畫面遮罩（供 VM 密碼/管理員操作，Esc 急停），確認開啟並放行？",
		fullAutoCancel:       "取消",
		fullAutoConfirm:      "確認全開放並放行",
		confirmScroll:        "確認已完整閱讀",
		rejectBtn:            "拒絕",
		approveBtn:           "允許此操作",
		truncatedWarning:     "內容已截斷；已安全攔截，禁止核准。",
		deliverApproveFailed: "核准結果傳送失敗，請重試或拒絕此操作。",
		deliverRejectFailed:  "拒絕結果傳送失敗，請重試。",
	},
	"ja": {
		windowTitle:          "Dive Makeup セキュリティ承認",
		title:                "セキュリティ承認が必要です",
		sourceLabel:          "送信元",
		targetLabel:          "対象アプリ",
		riskLabel:            "リスク区分",
		epochLabel:           "エポック",
		echoLabel:            "入力テキスト",
		redactedText:         "<機密情報を非表示>",
		sourceRuntime:        "AI 実行エンジン",
		sourceMCP:            "MCP クライアント",
		sourceUI:             "UI コマンド",
		activeWindow:         "アクティブウィンドウ",
		riskL3:               "高リスク (L3)",
		riskL2:               "対話操作 (L2)",
		riskL1:               "低リスク (L1)",
		riskL0:               "読み取り専用 (L0)",
		notePrefix:           "\nメモ：%s",
		actOpenApp:           "アプリ「%s」を開く",
		actOpenURL:           "URL %s を開く",
		actClick:             "%s をクリック",
		actDoubleClick:       "%s をダブルクリック",
		actRightClick:        "%s を右クリック",
		actDrag:              "%s をドラッグ",
		actScroll:            "ウィンドウをスクロール",
		actText:              "対象ウィンドウにテキストを入力",
		actHotkey:            "ショートカット %s を押す",
		actFocusWindow:       "ウィンドウ %s に切り替え",
		actMove:              "ポインターを %s に移動",
		actRelease:           "入力制御を解放",
		safetyLabel:          "操作安全",
		modeFullAuto:         "全自動",
		modeAIAuto:           "AI 自動",
		modeStandard:         "承認制",
		modeReadOnly:         "読取専用",
		fullAutoWarn:         "完全自動は承認省略と機密画面マスク解除を行います（VM内の認証操作用・Esc停止）。有効にして許可しますか？",
		fullAutoCancel:       "キャンセル",
		fullAutoConfirm:      "有効化して許可",
		confirmScroll:        "全文を確認済み",
		rejectBtn:            "拒否",
		approveBtn:           "操作を許可",
		truncatedWarning:     "内容が切り詰められたため、承認は安全のためブロックされました。",
		deliverApproveFailed: "承認結果の送信に失敗しました。再試行または拒否してください。",
		deliverRejectFailed:  "拒否結果の送信に失敗しました。再試行してください。",
	},
	"de": {
		windowTitle:          "Dive Makeup Sicherheitsfreigabe",
		title:                "Sicherheitsfreigabe erforderlich",
		sourceLabel:          "Quelle",
		targetLabel:          "Ziel-App",
		riskLabel:            "Risikostufe",
		epochLabel:           "Epoche",
		echoLabel:            "Eingabetext",
		redactedText:         "<ausgeblendet>",
		sourceRuntime:        "KI-Laufzeit",
		sourceMCP:            "MCP-Client",
		sourceUI:             "UI-Befehl",
		activeWindow:         "Aktives Fenster",
		riskL3:               "Hohes Risiko (L3)",
		riskL2:               "Interaktiv (L2)",
		riskL1:               "Geringes Risiko (L1)",
		riskL0:               "Nur lesen (L0)",
		notePrefix:           "\nHinweis: %s",
		actOpenApp:           "App „%s“ öffnen",
		actOpenURL:           "URL %s öffnen",
		actClick:             "Klick auf %s",
		actDoubleClick:       "Doppelklick auf %s",
		actRightClick:        "Rechtsklick auf %s",
		actDrag:              "Ziehen %s",
		actScroll:            "Fenster scrollen",
		actText:              "Text in Zielfenster eingeben",
		actHotkey:            "Tastenkürzel %s drücken",
		actFocusWindow:       "Fenster %s fokussieren",
		actMove:              "Zeiger zu %s bewegen",
		actRelease:           "Eingabesteuerung freigeben",
		safetyLabel:          "Sicherheit",
		modeFullAuto:         "Vollauto",
		modeAIAuto:           "KI-Auto",
		modeStandard:         "Freigabe",
		modeReadOnly:         "Lesen",
		fullAutoWarn:         "Vollauto überspringt Freigaben und hebt die Maskierung sensibler VM-Fenster auf (Esc stoppt). Aktivieren & erlauben?",
		fullAutoCancel:       "Abbrechen",
		fullAutoConfirm:      "Aktivieren & erlauben",
		confirmScroll:        "Alles gelesen",
		rejectBtn:            "Ablehnen",
		approveBtn:           "Aktion erlauben",
		truncatedWarning:     "Inhalt abgeschnitten; Freigabe sicherheitshalber blockiert.",
		deliverApproveFailed: "Freigabe konnte nicht übermittelt werden. Bitte erneut versuchen oder ablehnen.",
		deliverRejectFailed:  "Ablehnung konnte nicht übermittelt werden. Bitte erneut versuchen.",
	},
	"ko": {
		windowTitle:          "Dive Makeup 보안 승인",
		title:                "보안 승인이 필요합니다",
		sourceLabel:          "출처",
		targetLabel:          "대상 앱",
		riskLabel:            "위험 등급",
		epochLabel:           "에포크",
		echoLabel:            "입력 텍스트",
		redactedText:         "<민감 정보 숨김>",
		sourceRuntime:        "AI 실행 엔진",
		sourceMCP:            "MCP 클라이언트",
		sourceUI:             "UI 명령",
		activeWindow:         "활성 창",
		riskL3:               "고위험 (L3)",
		riskL2:               "일반 상호작용 (L2)",
		riskL1:               "저위험 (L1)",
		riskL0:               "읽기 전용 (L0)",
		notePrefix:           "\n메모: %s",
		actOpenApp:           `앱 "%s" 열기`,
		actOpenURL:           "URL %s 열기",
		actClick:             "%s 클릭",
		actDoubleClick:       "%s 더블클릭",
		actRightClick:        "%s 우클릭",
		actDrag:              "%s 드래그",
		actScroll:            "창 스크롤",
		actText:              "대상 창에 텍스트 입력",
		actHotkey:            "단축키 %s 누르기",
		actFocusWindow:       "창 %s 포커스",
		actMove:              "포인터를 %s로 이동",
		actRelease:           "입력 제어 해제",
		safetyLabel:          "작업 안전",
		modeFullAuto:         "전체 자동",
		modeAIAuto:           "AI 자동",
		modeStandard:         "승인 필요",
		modeReadOnly:         "읽기 전용",
		fullAutoWarn:         "전체 자동은 승인 생략 및 민감 창 가림을 해제합니다(VM 인증용, Esc 중지). 켜고 허용할까요?",
		fullAutoCancel:       "취소",
		fullAutoConfirm:      "활성화 및 허용",
		confirmScroll:        "전체 내용 확인 완료",
		rejectBtn:            "거부",
		approveBtn:           "작업 허용",
		truncatedWarning:     "내용이 잘렸습니다. 안전을 위해 승인이 차단되었습니다.",
		deliverApproveFailed: "승인 결과를 전송하지 못했습니다. 다시 시도하거나 거부하세요.",
		deliverRejectFailed:  "거부 결과를 전송하지 못했습니다. 다시 시도하세요.",
	},
	"es": {
		windowTitle:          "Aprobación de seguridad de Dive Makeup",
		title:                "Se requiere aprobación de seguridad",
		sourceLabel:          "Origen",
		targetLabel:          "App destino",
		riskLabel:            "Nivel de riesgo",
		epochLabel:           "Época",
		echoLabel:            "Texto escrito",
		redactedText:         "<oculto>",
		sourceRuntime:        "Motor IA",
		sourceMCP:            "Cliente MCP",
		sourceUI:             "Comando UI",
		activeWindow:         "Ventana activa",
		riskL3:               "Riesgo alto (L3)",
		riskL2:               "Interactivo (L2)",
		riskL1:               "Riesgo bajo (L1)",
		riskL0:               "Solo lectura (L0)",
		notePrefix:           "\nNota: %s",
		actOpenApp:           `Abrir aplicación "%s"`,
		actOpenURL:           "Abrir URL %s",
		actClick:             "Hacer clic en %s",
		actDoubleClick:       "Doble clic en %s",
		actRightClick:        "Clic derecho en %s",
		actDrag:              "Arrastrar %s",
		actScroll:            "Desplazar ventana",
		actText:              "Escribir texto en la ventana destino",
		actHotkey:            "Pulsar atajo %s",
		actFocusWindow:       "Enfocar ventana %s",
		actMove:              "Mover puntero a %s",
		actRelease:           "Liberar controles de entrada",
		safetyLabel:          "Seguridad",
		modeFullAuto:         "Total",
		modeAIAuto:           "IA Auto",
		modeStandard:         "Confirmar",
		modeReadOnly:         "Lectura",
		fullAutoWarn:         "Auto total omite aprobaciones y desactiva el ocultamiento de ventanas sensibles en VM (Esc detiene). ¿Activar y aprobar?",
		fullAutoCancel:       "Cancelar",
		fullAutoConfirm:      "Activar y aprobar",
		confirmScroll:        "Leído completo",
		rejectBtn:            "Rechazar",
		approveBtn:           "Aprobar acción",
		truncatedWarning:     "Contenido truncado; aprobación bloqueada por seguridad.",
		deliverApproveFailed: "No se pudo enviar la aprobación. Reintenta o rechaza la acción.",
		deliverRejectFailed:  "No se pudo enviar el rechazo. Inténtalo de nuevo.",
	},
	"fr": {
		windowTitle:          "Approbation de sécurité Dive Makeup",
		title:                "Approbation de sécurité requise",
		sourceLabel:          "Source",
		targetLabel:          "App cible",
		riskLabel:            "Niveau de risque",
		epochLabel:           "Époque",
		echoLabel:            "Texte saisi",
		redactedText:         "<masqué>",
		sourceRuntime:        "Moteur IA",
		sourceMCP:            "Client MCP",
		sourceUI:             "Commande UI",
		activeWindow:         "Fenêtre active",
		riskL3:               "Risque élevé (L3)",
		riskL2:               "Interactif (L2)",
		riskL1:               "Risque faible (L1)",
		riskL0:               "Observation (L0)",
		notePrefix:           "\nNote : %s",
		actOpenApp:           "Ouvrir l'application « %s »",
		actOpenURL:           "Ouvrir l'URL %s",
		actClick:             "Cliquer sur %s",
		actDoubleClick:       "Double-cliquer sur %s",
		actRightClick:        "Clic droit sur %s",
		actDrag:              "Glisser %s",
		actScroll:            "Faire défiler la fenêtre",
		actText:              "Saisir du texte dans la fenêtre cible",
		actHotkey:            "Appuyer sur le raccourci %s",
		actFocusWindow:       "Activer la fenêtre %s",
		actMove:              "Déplacer le pointeur vers %s",
		actRelease:           "Libérer les contrôles d'entrée",
		safetyLabel:          "Sécurité",
		modeFullAuto:         "Auto total",
		modeAIAuto:           "IA Auto",
		modeStandard:         "Demander",
		modeReadOnly:         "Lecture",
		fullAutoWarn:         "Auto total ignore les validations et démasque les fenêtres sensibles en VM (Échap arrête). Activer et approuver ?",
		fullAutoCancel:       "Annuler",
		fullAutoConfirm:      "Activer et approuver",
		confirmScroll:        "J'ai tout lu",
		rejectBtn:            "Refuser",
		approveBtn:           "Approuver l'action",
		truncatedWarning:     "Contenu tronqué ; approbation bloquée par sécurité.",
		deliverApproveFailed: "Échec de l'envoi de l'approbation. Veuillez réessayer ou refuser.",
		deliverRejectFailed:  "Échec de l'envoi du refus. Veuillez réessayer.",
	},
}

func approvalCopyFor(lang string) approvalCopy {
	if c, ok := approvalCopyTable[lang]; ok {
		return c
	}
	return approvalCopyTable["en"]
}

func currentApprovalCopy() approvalCopy {
	return approvalCopyFor(currentApprovalLang())
}

func approvalHeaderTitle() string {
	return currentApprovalCopy().title
}

const (
	maxApprovalMetaFieldRunes = 160
	// Covers 240B+ approval summaries even under worst-case escape expansion; anything larger blocks fail-closed.
	maxApprovalSummaryRunes = 4096
	// Broker enforces maxActionTextBytes = 4096 (internal/broker/broker.go). Worst-case escape
	// expansion for valid UTF-8 control/format runes is 6 runes/byte (4096 * 6 = 24576), so normal
	// broker payloads display in full; anything larger is blocked fail-closed.
	maxApprovalEchoRunes    = 24576
	payloadTruncatedWarning = "Payload truncated; approval blocked fail-closed"
)

// EscapeApprovalText deterministically escapes all Unicode control (C0/C1, NUL, CR, LF, TAB),
// format/bidi (unicode.Cf: ALM U+061C, ZWSP/ZWNJ/ZWJ/LRM/RLM U+200B..U+200F,
// LRE/RLE/PDF/LRO/RLO U+202A..U+202E, WJ/LRI/RLI/FSI/PDI U+2060..U+2069, BOM U+FEFF),
// and line/paragraph separator (unicode.Zl U+2028, unicode.Zp U+2029) runes,
// and bounds the escaped output to at most maxRunes with a "..." suffix when truncated.
func EscapeApprovalText(raw string, maxRunes int) string {
	escaped, _ := EscapeApprovalTextWithTruncated(raw, maxRunes)
	return escaped
}

// EscapeApprovalTextWithTruncated escapes control/bidi runes like EscapeApprovalText and also
// reports whether any input rune had to be omitted due to maxRunes.
func EscapeApprovalTextWithTruncated(raw string, maxRunes int) (string, bool) {
	if raw == "" {
		return "", false
	}
	if maxRunes <= 0 {
		return "", true
	}
	var b strings.Builder
	b.Grow(min(len(raw), maxRunes))
	outRunes := 0
	cutByteIdx := 0
	truncated := false

	for _, r := range raw {
		var tok string
		var tokRunes int
		if r == '\n' {
			tok = `\n`
			tokRunes = 2
		} else if r == '\r' {
			tok = `\r`
			tokRunes = 2
		} else if r == '\t' {
			tok = `\t`
			tokRunes = 2
		} else if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) || domain.IsInvisibleTextRune(r) {
			if r <= 0xFFFF {
				tok = fmt.Sprintf(`\u%04x`, r)
				tokRunes = 6
			} else {
				tok = fmt.Sprintf(`\U%08x`, r)
				tokRunes = 10
			}
		} else {
			tokRunes = 1
		}

		if outRunes+tokRunes > maxRunes {
			truncated = true
			break
		}
		if tok != "" {
			b.WriteString(tok)
		} else {
			b.WriteRune(r)
		}
		outRunes += tokRunes
		if maxRunes > 3 && outRunes <= maxRunes-3 {
			cutByteIdx = b.Len()
		}
	}

	if !truncated {
		return b.String(), false
	}
	if maxRunes <= 3 {
		return strings.Repeat(".", maxRunes), true
	}
	// Avoid splitting an already-written escape token; cutByteIdx always sits on a rune/token boundary.
	return b.String()[:cutByteIdx] + "...", true
}

const (
	safetyModeFullAuto    = "full_auto"
	safetyModeRelaxedSafe = "relaxed_safe"
	safetyModeStandard    = "standard"
	safetyModeReadOnly    = "read_only"

	pressTargetApprove         = "approve"
	pressTargetModeRelaxedSafe = "mode_relaxed_safe"
	pressTargetModeFullAuto    = "mode_full_auto_confirm"
)

func normalizeApprovalSafetyMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case safetyModeFullAuto:
		return safetyModeFullAuto
	case safetyModeRelaxedSafe:
		return safetyModeRelaxedSafe
	case safetyModeStandard, "strict":
		return safetyModeStandard
	case safetyModeReadOnly:
		return safetyModeReadOnly
	default:
		return ""
	}
}

func resolvePromptLang(lang string) string {
	if norm := normalizeApprovalLocaleTag(lang); norm != "" {
		return norm
	}
	return currentApprovalLang()
}

func isHexSuffixedID(raw, prefix string) bool {
	if !strings.HasPrefix(raw, prefix) {
		return false
	}
	rest := raw[len(prefix):]
	if len(rest) < 8 {
		return false
	}
	for _, r := range rest {
		isHex := (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
		if !isHex && r != '-' {
			return false
		}
	}
	return true
}

func friendlyBundleName(raw string) string {
	if raw == "" || strings.ContainsAny(raw, " \t\r\n\\/") {
		return ""
	}
	lower := strings.ToLower(raw)
	isBundle := false
	for _, prefix := range []string{"com.", "org.", "net.", "io.", "dev.", "app.", "co.", "me."} {
		if strings.HasPrefix(lower, prefix) {
			isBundle = true
			break
		}
	}
	if !isBundle {
		return ""
	}
	parts := strings.Split(raw, ".")
	if len(parts) < 3 {
		return ""
	}
	last := strings.TrimSpace(parts[len(parts)-1])
	if last == "" {
		return ""
	}
	if r := []rune(last); len(r) > 0 && unicode.IsLower(r[0]) {
		r[0] = unicode.ToUpper(r[0])
		return string(r)
	}
	return last
}

func formatSourceLabel(p ApprovalPrompt, c approvalCopy) string {
	switch p.PrincipalRole {
	case domain.RoleRuntime:
		return c.sourceRuntime
	case domain.RoleMCP:
		return c.sourceMCP
	case domain.RoleUI:
		return c.sourceUI
	}
	switch {
	case p.Source == "runtime" || isHexSuffixedID(p.Source, "runtime-"):
		return c.sourceRuntime
	case p.Source == "mcp" || isHexSuffixedID(p.Source, "mcp-"):
		return c.sourceMCP
	case p.Source == "ui" || isHexSuffixedID(p.Source, "ui-"):
		return c.sourceUI
	default:
		return p.Source
	}
}

func formatTargetLabel(p ApprovalPrompt, c approvalCopy) string {
	if p.TargetApp == "" || strings.EqualFold(p.TargetApp, "Active Window") {
		if p.TargetTitle != "" && !strings.EqualFold(p.TargetTitle, "Active Window") {
			return p.TargetTitle
		}
		return c.activeWindow
	}
	if friendly := friendlyBundleName(p.TargetApp); friendly != "" {
		return friendly
	}
	return p.TargetApp
}

func formatRiskLabel(risk string, c approvalCopy) string {
	switch risk {
	case "L3_high_risk":
		return c.riskL3
	case "L2_interactive":
		return c.riskL2
	case "L1_low_risk", "L1_low_impact":
		return c.riskL1
	case "L0_observe", "L0_read_only":
		return c.riskL0
	default:
		return risk
	}
}

func isRedundantNote(kind domain.ActionKind, target, note string) bool {
	nt := strings.ToLower(strings.TrimSpace(note))
	if nt == "" {
		return true
	}
	lt := strings.ToLower(strings.TrimSpace(target))
	if lt != "" && nt == lt {
		return true
	}
	switch kind {
	case domain.ActionOpenApp:
		return lt != "" && (nt == "open app "+lt || nt == "open application "+lt || nt == "open "+lt || nt == "launch "+lt || nt == "open_app "+lt || nt == `open_app "`+lt+`"`)
	case domain.ActionOpenURL:
		if lt == "" {
			return false
		}
		if nt == "open url "+lt || nt == "open "+lt || nt == "open_url "+lt {
			return true
		}
		if idx := strings.LastIndex(lt, " ("); idx > 0 && strings.HasSuffix(lt, ")") {
			baseURL := strings.TrimSpace(lt[:idx])
			browser := strings.TrimSpace(lt[idx+2 : len(lt)-1])
			if baseURL != "" && browser != "" {
				if nt == "open url "+baseURL+" in "+browser ||
					nt == "open "+baseURL+" in "+browser ||
					nt == "open_url "+baseURL+" in "+browser ||
					nt == "open url "+baseURL ||
					nt == "open "+baseURL ||
					nt == "open_url "+baseURL {
					return true
				}
			}
		}
		return false
	case domain.ActionFocusWindow:
		return lt != "" && (nt == "focus "+lt || nt == "focus window "+lt || nt == "focus_window "+lt)
	case domain.ActionHotkey, domain.ActionPress:
		return lt != "" && (nt == "press "+lt || nt == "hotkey "+lt || nt == "press shortcut "+lt)
	case domain.ActionScroll:
		return nt == "scroll" || nt == "scroll window"
	case domain.ActionText:
		return nt == "type text" || nt == "type"
	default:
		return false
	}
}

func formatLocalizedActionSummary(p ApprovalPrompt, c approvalCopy) (string, bool) {
	if p.ActionKind == "" {
		return EscapeApprovalTextWithTruncated(p.ActionSummary, maxApprovalSummaryRunes)
	}
	targetEsc, targetTrunc := EscapeApprovalTextWithTruncated(p.ActionTarget, maxApprovalSummaryRunes)
	coordOrTarget := targetEsc
	if coordOrTarget == "" && p.HasTarget {
		coordOrTarget = fmt.Sprintf("(%.0f, %.0f)", p.TargetX, p.TargetY)
	}
	var primary string
	usesTarget := false
	switch p.ActionKind {
	case domain.ActionOpenApp:
		if targetEsc == "" {
			return EscapeApprovalTextWithTruncated(p.ActionSummary, maxApprovalSummaryRunes)
		}
		primary = fmt.Sprintf(c.actOpenApp, targetEsc)
		usesTarget = true
	case domain.ActionOpenURL:
		if targetEsc == "" {
			return EscapeApprovalTextWithTruncated(p.ActionSummary, maxApprovalSummaryRunes)
		}
		primary = fmt.Sprintf(c.actOpenURL, targetEsc)
		usesTarget = true
	case domain.ActionClick:
		if coordOrTarget == "" {
			return EscapeApprovalTextWithTruncated(p.ActionSummary, maxApprovalSummaryRunes)
		}
		primary = fmt.Sprintf(c.actClick, coordOrTarget)
		usesTarget = targetEsc != ""
	case domain.ActionDoubleClick:
		if coordOrTarget == "" {
			return EscapeApprovalTextWithTruncated(p.ActionSummary, maxApprovalSummaryRunes)
		}
		primary = fmt.Sprintf(c.actDoubleClick, coordOrTarget)
		usesTarget = targetEsc != ""
	case domain.ActionRightClick:
		if coordOrTarget == "" {
			return EscapeApprovalTextWithTruncated(p.ActionSummary, maxApprovalSummaryRunes)
		}
		primary = fmt.Sprintf(c.actRightClick, coordOrTarget)
		usesTarget = targetEsc != ""
	case domain.ActionDrag:
		if coordOrTarget == "" {
			return EscapeApprovalTextWithTruncated(p.ActionSummary, maxApprovalSummaryRunes)
		}
		primary = fmt.Sprintf(c.actDrag, coordOrTarget)
		usesTarget = targetEsc != ""
	case domain.ActionMove:
		if coordOrTarget == "" {
			return EscapeApprovalTextWithTruncated(p.ActionSummary, maxApprovalSummaryRunes)
		}
		primary = fmt.Sprintf(c.actMove, coordOrTarget)
		usesTarget = targetEsc != ""
	case domain.ActionScroll:
		primary = c.actScroll
	case domain.ActionText:
		primary = c.actText
	case domain.ActionHotkey, domain.ActionPress:
		if targetEsc == "" {
			return EscapeApprovalTextWithTruncated(p.ActionSummary, maxApprovalSummaryRunes)
		}
		primary = fmt.Sprintf(c.actHotkey, targetEsc)
		usesTarget = true
	case domain.ActionFocusWindow:
		if targetEsc == "" {
			return EscapeApprovalTextWithTruncated(p.ActionSummary, maxApprovalSummaryRunes)
		}
		primary = fmt.Sprintf(c.actFocusWindow, targetEsc)
		usesTarget = true
	case domain.ActionRelease:
		primary = c.actRelease
	default:
		return EscapeApprovalTextWithTruncated(p.ActionSummary, maxApprovalSummaryRunes)
	}
	truncated := usesTarget && targetTrunc
	noteTrim := strings.TrimSpace(p.ProposerNote)
	if !isRedundantNote(p.ActionKind, p.ActionTarget, noteTrim) {
		noteEsc, noteTrunc := EscapeApprovalTextWithTruncated(noteTrim, maxApprovalSummaryRunes)
		if noteTrunc {
			truncated = true
		}
		if noteEsc != "" {
			primary += fmt.Sprintf(c.notePrefix, noteEsc)
		}
	}
	if utf8.RuneCountInString(primary) > maxApprovalSummaryRunes+256 {
		truncated = true
	}
	return primary, truncated
}

func sanitizeApprovalPromptForLang(prompt ApprovalPrompt, lang string) (ApprovalPrompt, bool) {
	if prompt.ArmDelay <= 0 {
		prompt.ArmDelay = 350 * time.Millisecond
	}
	lang = resolvePromptLang(lang)
	c := approvalCopyFor(lang)
	prompt.Lang = lang
	prompt.CurrentSafetyMode = normalizeApprovalSafetyMode(prompt.CurrentSafetyMode)
	prompt.Source = EscapeApprovalText(prompt.Source, maxApprovalMetaFieldRunes)
	prompt.TargetApp = EscapeApprovalText(prompt.TargetApp, maxApprovalMetaFieldRunes)
	prompt.TargetTitle = EscapeApprovalText(prompt.TargetTitle, maxApprovalMetaFieldRunes)
	summary, summaryTruncated := formatLocalizedActionSummary(prompt, c)
	prompt.ActionSummary = summary
	prompt.RiskLabel = EscapeApprovalText(prompt.RiskLabel, maxApprovalMetaFieldRunes)
	echo, echoTruncated := EscapeApprovalTextWithTruncated(FormatTypedEchoForLang(prompt.TypedEcho, prompt.SensitiveRedacted, lang), maxApprovalEchoRunes)
	prompt.TypedEcho = echo
	return prompt, summaryTruncated || echoTruncated
}

// approvalPromptFromChallenge converts a raw IPC challenge payload into an unescaped ApprovalPrompt.
// Single-point escaping happens strictly once inside LoadPrompt / NewApprovalModel.
func approvalPromptFromChallenge(ch ipc.ApprovalChallengePayload, expiresAt time.Time) ApprovalPrompt {
	return ApprovalPrompt{
		ChallengeID:           ch.ChallengeID,
		ChallengeNonce:        ch.ChallengeNonce,
		Epoch:                 ch.Epoch,
		Source:                ch.PrincipalID,
		PrincipalRole:         ch.PrincipalRole,
		TargetApp:             ch.TargetAppID,
		TargetTitle:           ch.TargetTitle,
		TargetX:               ch.TargetX,
		TargetY:               ch.TargetY,
		HasTarget:             ch.HasTarget,
		ActionKind:            ch.ActionKind,
		ActionTarget:          ch.ActionTarget,
		ProposerNote:          ch.ProposerNote,
		ActionSummary:         ch.Summary,
		TypedEcho:             ch.TypedEcho,
		SensitiveRedacted:     ch.SensitiveRedacted,
		RequireScrollConfirm:  ch.RequireScrollConfirm,
		RequirePaintedBarrier: true,
		RiskLabel:             ch.EffectiveRisk.String(),
		Lang:                  ch.Lang,
		CurrentSafetyMode:     ch.CurrentSafetyMode,
		ArmDelay:              350 * time.Millisecond,
		ExpiresAt:             expiresAt,
	}
}

// ApprovalPrompt is the minimal structured payload rendered by the isolated dive-approval process.
// By architecture rule (Pi P0-1 / AGENTS.md §2.3), this binary NEVER imports internal/dsl,
// internal/ui, internal/broker, internal/launcher, internal/uiclient, or any ActionProposer path.
type ApprovalPrompt struct {
	ChallengeID           string
	ChallengeNonce        string
	Epoch                 uint64
	Source                string
	PrincipalRole         domain.PrincipalRole
	TargetApp             string
	TargetTitle           string
	TargetX               float64
	TargetY               float64
	HasTarget             bool
	ActionKind            domain.ActionKind
	ActionTarget          string
	ProposerNote          string
	ActionSummary         string
	TypedEcho             string // Exact text to be injected (ALWAYS redacted when SensitiveRedacted is true)
	SensitiveRedacted     bool   // True when targeting password/secure input so echo is strictly redacted
	RequireScrollConfirm  bool   // Long payloads require scrolling to bottom before Approve arms (read-to-bottom)
	RequirePaintedBarrier bool   // When true, MarkPaintedFrame() must fire before arming timer unlocks Approve
	RequireExposedWindow  bool   // When true, broker 4-point exposure check must report WindowExposedOK=true
	RiskLabel             string
	Lang                  string
	CurrentSafetyMode     string
	ArmDelay              time.Duration
	ExpiresAt             time.Time
}

// FormatTypedEcho returns the safe same-window text echo ("<redacted>" for sensitive/password fields).
func FormatTypedEcho(raw string, sensitive bool) string {
	if sensitive {
		return "<redacted>"
	}
	return raw
}

// FormatTypedEchoForLang returns the safe localized same-window text echo for sensitive/password fields.
func FormatTypedEchoForLang(raw string, sensitive bool, lang string) string {
	if sensitive {
		return approvalCopyFor(resolvePromptLang(lang)).redactedText
	}
	return raw
}

func formatApprovalMetaForLang(p ApprovalPrompt, lang string) string {
	c := approvalCopyFor(resolvePromptLang(lang))
	return fmt.Sprintf("%s: %s | %s: %s | %s: %s | %s: %d",
		c.sourceLabel, formatSourceLabel(p, c),
		c.targetLabel, formatTargetLabel(p, c),
		c.riskLabel, formatRiskLabel(p.RiskLabel, c),
		c.epochLabel, p.Epoch)
}

func formatApprovalMeta(p ApprovalPrompt) string {
	return formatApprovalMetaForLang(p, p.Lang)
}

// ApprovalModel guards against clickjacking, focused keyboard Enter/Space activation,
// pre-held mouse buttons across the arming window, blur/hide races, and challenge expiry.
// Signals allow ONE persistent hidden MyGo window to safely handle sequential challenges (ADR-0004).
type ApprovalModel struct {
	Prompt             ApprovalPrompt
	ShownAt            time.Time
	NowFn              func() time.Time
	Lang               *ui.Signal[string]
	CurrentSafetyMode  *ui.Signal[string]
	ConfirmingFullAuto *ui.Signal[bool]
	MetaText           *ui.Signal[string]
	SummaryText        *ui.Signal[string]
	EchoText           *ui.Signal[string]
	ErrorText          *ui.Signal[string]
	NeedScrollUnlock   *ui.Signal[bool]
	ScrollConfirmed    *ui.Signal[bool]
	Decided            *ui.Signal[string]
	// Scroll tracks the bounded content region so long-payload confirmation requires the CURRENT
	// challenge to actually be scrolled to its end (reset on every LoadPrompt).
	Scroll *ui.ScrollState
	// measuredOverflow mirrors Scroll.MaxY() > 0.5 via a reactive signal updated outside layout/draw
	// so the Confirm Full Payload Read button mounts immediately when overflow is measured.
	measuredOverflow *ui.Signal[bool]
	// PayloadTruncated is set fail-closed when ActionSummary or TypedEcho exceeded its display
	// rune budget; unseen bytes may never be approved.
	PayloadTruncated bool
	// ChallengeSeq changes on every LoadPrompt so the content region repaints and records which
	// challenge its latest laid-out scroll metrics belong to.
	ChallengeSeq       *ui.Signal[uint64]
	layoutGen          uint64 // challengeGen whose frame produced the current Scroll metrics
	viewMounted        bool   // true once RenderApproval has mounted a live ScrollView
	OnDecision         func(approved bool)
	OnDecisionWithMode func(approved bool, setSafetyMode string)

	initialSafetyMode   string
	confirmedSafetyMode string
	pendingSafetyMode   string
	armedPressActive    bool
	armedPressTarget    string
	armedReleaseReady   bool
	armedReleaseTarget  string
	armedReleaseAt      time.Time
	armedReleaseGen     uint64
	challengeGen        uint64
	scrolledToBottom    bool
	paintedFrameReady   bool
	windowExposedOK     bool
}

func (m *ApprovalModel) currentLang() string {
	if m != nil && m.Lang != nil {
		if norm := normalizeApprovalLocaleTag(m.Lang.Get()); norm != "" {
			return norm
		}
	}
	return currentApprovalLang()
}

func (m *ApprovalModel) currentLangPeek() string {
	if m != nil && m.Lang != nil {
		if norm := normalizeApprovalLocaleTag(m.Lang.Peek()); norm != "" {
			return norm
		}
	}
	return currentApprovalLang()
}

func (m *ApprovalModel) emitDecision(approved bool, setSafetyMode string) {
	mode := normalizeApprovalSafetyMode(setSafetyMode)
	if m.OnDecisionWithMode != nil {
		m.OnDecisionWithMode(approved, mode)
		return
	}
	if m.OnDecision != nil {
		m.OnDecision(approved)
	}
}

// NewApprovalModel initializes the approval model in an UNARMED state.
// The anti-clickjacking timer does NOT start until MarkShown() is invoked when the window actually appears.
func NewApprovalModel(prompt ApprovalPrompt, nowFn func() time.Time) *ApprovalModel {
	if nowFn == nil {
		nowFn = time.Now
	}
	lang := resolvePromptLang(prompt.Lang)
	prompt, echoTruncated := sanitizeApprovalPromptForLang(prompt, lang)
	initialMode := prompt.CurrentSafetyMode
	if initialMode == "" {
		initialMode = safetyModeRelaxedSafe
	}
	initialErr := ""
	if echoTruncated {
		initialErr = approvalCopyFor(lang).truncatedWarning
	}
	return &ApprovalModel{
		Prompt:              prompt,
		NowFn:               nowFn,
		Lang:                ui.NewSignal(lang),
		CurrentSafetyMode:   ui.NewSignal(initialMode),
		ConfirmingFullAuto:  ui.NewSignal(false),
		MetaText:            ui.NewSignal(formatApprovalMetaForLang(prompt, lang)),
		SummaryText:         ui.NewSignal(prompt.ActionSummary),
		EchoText:            ui.NewSignal(prompt.TypedEcho),
		ErrorText:           ui.NewSignal(initialErr),
		NeedScrollUnlock:    ui.NewSignal(prompt.RequireScrollConfirm),
		ScrollConfirmed:     ui.NewSignal(false),
		Decided:             ui.NewSignal("pending"),
		Scroll:              ui.NewScrollState(),
		measuredOverflow:    ui.NewSignal(false),
		PayloadTruncated:    echoTruncated,
		ChallengeSeq:        ui.NewSignal(uint64(0)),
		layoutGen:           ^uint64(0), // no frame laid out yet
		initialSafetyMode:   initialMode,
		confirmedSafetyMode: initialMode,
		scrolledToBottom:    !prompt.RequireScrollConfirm,
		paintedFrameReady:   !prompt.RequirePaintedBarrier,
		windowExposedOK:     !prompt.RequireExposedWindow,
	}
}

// LoadPrompt resets the model to a fresh UNARMED pending state for the next broker challenge.
// MUST be called on the approval window's UI thread (via w.Update or UI event handler).
func (m *ApprovalModel) LoadPrompt(prompt ApprovalPrompt) {
	lang := resolvePromptLang(prompt.Lang)
	prompt, echoTruncated := sanitizeApprovalPromptForLang(prompt, lang)
	initialMode := prompt.CurrentSafetyMode
	if initialMode == "" {
		initialMode = safetyModeRelaxedSafe
	}
	m.challengeGen++
	m.layoutGen = ^uint64(0)
	m.Prompt = prompt
	m.PayloadTruncated = echoTruncated
	m.ShownAt = time.Time{}
	m.initialSafetyMode = initialMode
	m.confirmedSafetyMode = initialMode
	m.pendingSafetyMode = ""
	m.scrolledToBottom = !prompt.RequireScrollConfirm
	m.paintedFrameReady = !prompt.RequirePaintedBarrier
	m.windowExposedOK = !prompt.RequireExposedWindow
	m.ResetGesture()
	if m.Lang != nil {
		m.Lang.Set(lang)
	}
	if m.CurrentSafetyMode != nil {
		m.CurrentSafetyMode.Set(initialMode)
	}
	if m.ConfirmingFullAuto != nil {
		m.ConfirmingFullAuto.Set(false)
	}
	m.MetaText.Set(formatApprovalMetaForLang(prompt, lang))
	m.SummaryText.Set(prompt.ActionSummary)
	m.EchoText.Set(prompt.TypedEcho)
	if m.ErrorText != nil {
		if echoTruncated {
			m.ErrorText.Set(approvalCopyFor(lang).truncatedWarning)
		} else {
			m.ErrorText.Set("")
		}
	}
	m.NeedScrollUnlock.Set(prompt.RequireScrollConfirm)
	if m.ScrollConfirmed != nil {
		m.ScrollConfirmed.Set(false)
	}
	if m.measuredOverflow != nil {
		m.measuredOverflow.Set(false)
	}
	m.Decided.Set("pending")
	if m.Scroll != nil {
		m.Scroll.ScrollTo(0, 0)
	}
	if m.ChallengeSeq != nil {
		m.ChallengeSeq.Set(m.challengeGen)
	}
}

// SetError updates the sanitized non-secret delivery error banner on the UI thread (AGENTS §3.4).
func (m *ApprovalModel) SetError(msg string) {
	if m.ErrorText != nil {
		m.ErrorText.Set(EscapeApprovalText(msg, maxApprovalMetaFieldRunes))
	}
}

// ReopenForRetry restores pending state after a transient decision delivery failure so the user
// can retry with a fresh armed gesture or reject immediately (Pi P2-7). It rolls back any
// unconfirmed safety-mode selection to confirmedSafetyMode and deliberately does NOT call
// MarkShown(): callers MUST let w.OnShow start the fresh ArmDelay timer once the window appears
// (or call MarkShown() only when the window was already visible / in headless mode).
func (m *ApprovalModel) ReopenForRetry(errMsg string) {
	m.ShownAt = time.Time{}
	m.pendingSafetyMode = ""
	if m.CurrentSafetyMode != nil {
		m.CurrentSafetyMode.Set(m.confirmedSafetyMode)
	}
	m.ResetGesture()
	if m.PayloadTruncated {
		m.SetError(approvalCopyFor(m.currentLangPeek()).truncatedWarning)
	} else {
		m.SetError(errMsg)
	}
	if m.Decided.Get() != "expired" {
		m.Decided.Set("pending")
	}
}

// markContentLaidOut records that a frame for the current challenge has been laid out and painted, so
// Scroll.Y()/MaxY() now describe THIS challenge (ScrollTo and new content apply on the next layout).
// Returns true on the first laid-out frame for the current challenge generation.
func (m *ApprovalModel) markContentLaidOut() bool {
	if m.layoutGen == m.challengeGen {
		return false
	}
	m.layoutGen = m.challengeGen
	return true
}

// syncMeasuredOverflow mirrors measured scroll overflow into measuredOverflow via ctx.Post when
// available so UI reactivity updates cleanly without owned-write warnings during layout or draw.
func (m *ApprovalModel) syncMeasuredOverflow(ctx *ui.Context, overflow bool) {
	if m.measuredOverflow == nil || m.measuredOverflow.Peek() == overflow {
		return
	}
	gen := m.challengeGen
	if ctx != nil {
		ctx.Post(func() {
			if m.challengeGen == gen && m.measuredOverflow != nil && m.measuredOverflow.Peek() != overflow {
				m.measuredOverflow.Set(overflow)
			}
		})
		return
	}
	m.measuredOverflow.Set(overflow)
}

// contentFullyRead reports whether the current challenge's content region is scrolled to its end
// (or needs no scrolling at all).
func (m *ApprovalModel) contentFullyRead() bool {
	if m.Scroll == nil || m.layoutGen != m.challengeGen {
		return false // no presented frame yet for this challenge: metrics may be the previous one's
	}
	maxY := m.Scroll.MaxY()
	return maxY <= 0.5 || m.Scroll.Y() >= maxY-2
}

// showScrollConfirmButton reports reactively whether the "Confirm Full Payload Read" button should be
// rendered at the bottom of the scroll region (true when explicitly required by the broker OR when a
// short multiline payload physically overflows the bounded viewport).
func (m *ApprovalModel) showScrollConfirmButton() bool {
	if m.ChallengeSeq != nil {
		_ = m.ChallengeSeq.Get()
	}
	if m.ScrollConfirmed != nil && m.ScrollConfirmed.Get() {
		return false
	}
	if m.NeedScrollUnlock != nil && m.NeedScrollUnlock.Get() {
		return true
	}
	if m.measuredOverflow != nil && m.measuredOverflow.Get() {
		return true
	}
	if m.Prompt.RequireScrollConfirm {
		return true
	}
	return m.Scroll != nil && m.Scroll.MaxY() > 0.5
}

// requiresScrollUnlockForApprove enforces fail-closed read-to-bottom confirmation whenever the broker
// flagged a long payload OR the mounted content region physically overflows the viewport (including
// short <240B multiline payloads).
func (m *ApprovalModel) requiresScrollUnlockForApprove() bool {
	if m.ScrollConfirmed != nil && m.ScrollConfirmed.Get() {
		return false
	}
	if m.Prompt.RequireScrollConfirm {
		return true
	}
	if m.viewMounted {
		if m.layoutGen != m.challengeGen {
			return true // fail-closed until current challenge layout has been measured & painted
		}
		return (m.measuredOverflow != nil && m.measuredOverflow.Peek()) || (m.Scroll != nil && m.Scroll.MaxY() > 0.5)
	}
	return false
}

// MarkScrolledToBottom unlocks read-to-bottom long-payload approval once the user scrolled to the end.
// MUST be called on the approval window's UI thread (AGENTS §3.4).
func (m *ApprovalModel) MarkScrolledToBottom() {
	if !m.contentFullyRead() {
		return // fail-closed: the user has not actually reached the end of this challenge
	}
	m.scrolledToBottom = true
	if m.ScrollConfirmed != nil {
		m.ScrollConfirmed.Set(true)
	}
	if m.NeedScrollUnlock != nil {
		m.NeedScrollUnlock.Set(false)
	}
}

// NeedsPaintedFrame reports whether the active prompt is still waiting for a painted frame barrier.
func (m *ApprovalModel) NeedsPaintedFrame() bool {
	return m.Prompt.RequirePaintedBarrier && !m.paintedFrameReady
}

// MarkPaintedFrame satisfies the first-frame painted barrier before approval can arm.
// MUST be called on the approval window's UI thread (AGENTS §3.4).
func (m *ApprovalModel) MarkPaintedFrame() {
	m.paintedFrameReady = true
}

// SetWindowExposed records the 4-point OS WindowFromPoint exposure check verdict.
// MUST be called on the approval window's UI thread (AGENTS §3.4).
// Losing exposure clears ShownAt and gesture state so re-exposure requires a fresh show + ArmDelay settle.
func (m *ApprovalModel) SetWindowExposed(exposed bool) {
	m.windowExposedOK = exposed
	if !exposed {
		m.ShownAt = time.Time{}
		m.ResetGesture()
	}
}

// MarkHiddenOrBlurred clears pointer gesture, ShownAt, AND repaint/exposure/scroll barriers so a hidden
// or blurred approval window MUST complete a fresh show + arming + barrier cycle before approval (Pi P1-3).
func (m *ApprovalModel) MarkHiddenOrBlurred() {
	m.ShownAt = time.Time{}
	m.paintedFrameReady = !m.Prompt.RequirePaintedBarrier
	m.windowExposedOK = !m.Prompt.RequireExposedWindow
	m.scrolledToBottom = !m.Prompt.RequireScrollConfirm
	if m.ScrollConfirmed != nil {
		m.ScrollConfirmed.Set(false)
	}
	if m.NeedScrollUnlock != nil {
		m.NeedScrollUnlock.Set(m.Prompt.RequireScrollConfirm)
	}
	if m.measuredOverflow != nil {
		m.measuredOverflow.Set(false)
	}
	if m.Scroll != nil {
		m.Scroll.ScrollTo(0, 0)
	}
	m.challengeGen++
	m.layoutGen = ^uint64(0)
	if m.ChallengeSeq != nil {
		m.ChallengeSeq.Set(m.challengeGen)
	}
	m.ResetGesture()
}

// NeedsRearmOnFocus reports whether a visible pending challenge lost its arming timestamp
// (e.g., after window blur) and requires a fresh ArmDelay cycle when focus returns.
func (m *ApprovalModel) NeedsRearmOnFocus() bool {
	return m.ShownAt.IsZero() && m.Decided.Peek() == "pending" && !m.Expired()
}

// OnWindowFocus restarts a fresh ArmDelay timer when an active, visible, pending challenge
// regains focus after being disarmed by blur. It never resets an already-running timer.
func (m *ApprovalModel) OnWindowFocus(hasActive bool) {
	if hasActive && m.NeedsRearmOnFocus() {
		m.MarkShown()
	}
}

// MarkShown records the monotonic timestamp when the approval window becomes visible to the user
// and clears any prior pointer gesture state.
func (m *ApprovalModel) MarkShown() {
	m.ShownAt = m.NowFn()
	m.ResetGesture()
}

func (m *ApprovalModel) clearPointerGesture() {
	m.armedPressActive = false
	m.armedPressTarget = ""
	m.armedReleaseReady = false
	m.armedReleaseTarget = ""
	m.armedReleaseAt = time.Time{}
}

// clearPointerGestureForTarget clears armed press/release state ONLY when owned by target so a
// deferred native-OS focus blur (`OnFocus(false)`) on a previously focused button never wipes a
// freshly initiated PointerPress on a newly pressed button.
func (m *ApprovalModel) clearPointerGestureForTarget(target string) {
	if target == "" {
		return
	}
	if m.armedPressTarget == target {
		m.armedPressActive = false
		m.armedPressTarget = ""
	}
	if m.armedReleaseTarget == target {
		m.armedReleaseReady = false
		m.armedReleaseTarget = ""
		m.armedReleaseAt = time.Time{}
	}
}

// ResetGesture clears any in-progress pointer press/release state and cancels pending full-auto confirmation.
func (m *ApprovalModel) ResetGesture() {
	m.clearPointerGesture()
	if m.ConfirmingFullAuto != nil {
		m.ConfirmingFullAuto.Set(false)
	}
}

// Expired reports whether the prompt deadline has passed.
func (m *ApprovalModel) Expired() bool {
	if m.Prompt.ExpiresAt.IsZero() {
		return false
	}
	return !m.NowFn().Before(m.Prompt.ExpiresAt)
}

// ApproveArmed returns true only AFTER the window has been shown, painted, verified exposed,
// scrolled to bottom (if long payload), the monotonic settle window has elapsed, and not expired.
func (m *ApprovalModel) ApproveArmed() bool {
	if m.PayloadTruncated {
		return false
	}
	if m.Decided.Get() != "pending" || m.ShownAt.IsZero() || m.Expired() {
		return false
	}
	if !m.paintedFrameReady || !m.windowExposedOK {
		return false
	}
	if m.requiresScrollUnlockForApprove() {
		return false
	}
	return m.NowFn().Sub(m.ShownAt) >= m.Prompt.ArmDelay
}

// Invalidate marks the pending challenge as expired/invalidated so it can never be approved.
func (m *ApprovalModel) Invalidate() {
	m.ResetGesture()
	if m.Decided.Get() == "pending" {
		m.Decided.Set("expired")
	}
}

// Reject immediately records a fail-safe rejection at any time while still pending.
func (m *ApprovalModel) Reject() {
	mode := m.pendingSafetyMode
	m.pendingSafetyMode = ""
	m.ResetGesture()
	if m.Decided.Get() != "pending" {
		return
	}
	m.Decided.Set("rejected")
	m.emitDecision(false, mode)
}

func (m *ApprovalModel) handleArmedTargetPointer(target string, ev ui.PointerEvent) {
	switch ev.Kind {
	case ui.PointerPress:
		if ev.Button == 0 && m.ApproveArmed() {
			m.armedPressActive = true
			m.armedPressTarget = target
			m.armedReleaseReady = false
			m.armedReleaseTarget = ""
			m.armedReleaseAt = time.Time{}
		} else {
			// Pre-held press before arming or non-primary button is rejected.
			m.clearPointerGesture()
		}
	case ui.PointerRelease:
		if ev.Button == 0 && m.armedPressActive && m.armedPressTarget == target && m.ApproveArmed() {
			m.armedPressActive = false
			m.armedPressTarget = ""
			m.armedReleaseReady = true
			m.armedReleaseTarget = target
			m.armedReleaseAt = m.NowFn()
			m.armedReleaseGen = m.challengeGen
		} else {
			m.clearPointerGesture()
		}
	case ui.PointerCancel:
		m.clearPointerGesture()
	}
}

// HandleApprovePointer tracks a complete, fresh primary-button press-and-release gesture
// that MUST start after the window is armed and complete without cancellation.
func (m *ApprovalModel) HandleApprovePointer(ev ui.PointerEvent) {
	m.handleArmedTargetPointer(pressTargetApprove, ev)
}

// HandleModePointer tracks a complete, fresh primary-button press-and-release gesture for
// safety mode transitions that approve the pending action (relaxed_safe or confirmed full_auto).
func (m *ApprovalModel) HandleModePointer(mode string, ev ui.PointerEvent) {
	switch normalizeApprovalSafetyMode(mode) {
	case safetyModeRelaxedSafe:
		if m.CurrentSafetyMode != nil && m.CurrentSafetyMode.Peek() == safetyModeRelaxedSafe {
			m.clearPointerGesture()
			return
		}
		m.handleArmedTargetPointer(pressTargetModeRelaxedSafe, ev)
	case safetyModeFullAuto:
		if m.ConfirmingFullAuto == nil || !m.ConfirmingFullAuto.Peek() {
			m.clearPointerGesture()
			return
		}
		m.handleArmedTargetPointer(pressTargetModeFullAuto, ev)
	default:
		m.clearPointerGesture()
	}
}

func (m *ApprovalModel) verifyArmedRelease(target string) bool {
	if !m.armedReleaseReady || m.armedReleaseTarget != target || !m.ApproveArmed() || m.armedReleaseGen != m.challengeGen {
		return false
	}
	// Codex P1-18: MyGo delivers PointerRelease and OnClick in separate sequential callbacks on the
	// UI thread (separated by nanoseconds/microseconds under real time.Now()). Allow a tight bounded
	// 250ms single-use gesture window bound to the exact challengeGen instead of impossible delta==0!
	elapsed := m.NowFn().Sub(m.armedReleaseAt)
	return elapsed >= 0 && elapsed <= 250*time.Millisecond
}

// decideApprovedFromGesture commits approval ONLY when backed by a freshly verified
// armed primary-button press-and-release gesture on the Approve button.
func (m *ApprovalModel) decideApprovedFromGesture() {
	defer m.ResetGesture()
	if m.Decided.Get() != "pending" {
		return
	}
	if m.Expired() {
		m.Decided.Set("expired")
		return
	}
	if !m.verifyArmedRelease(pressTargetApprove) {
		return
	}
	mode := m.pendingSafetyMode
	m.pendingSafetyMode = ""
	m.Decided.Set("approved")
	m.emitDecision(true, mode)
}

func (m *ApprovalModel) requestFullAutoConfirmation() {
	m.clearPointerGesture()
	if m.Decided.Get() != "pending" {
		return
	}
	if m.ConfirmingFullAuto != nil {
		m.ConfirmingFullAuto.Set(true)
	}
}

func (m *ApprovalModel) cancelFullAutoConfirmation() {
	m.clearPointerGesture()
	if m.ConfirmingFullAuto != nil {
		m.ConfirmingFullAuto.Set(false)
	}
}

func (m *ApprovalModel) confirmFullAutoFromGesture() {
	confirming := m.ConfirmingFullAuto != nil && m.ConfirmingFullAuto.Peek()
	defer m.ResetGesture()
	if m.Decided.Get() != "pending" {
		return
	}
	if m.Expired() {
		m.Decided.Set("expired")
		return
	}
	if !confirming || !m.verifyArmedRelease(pressTargetModeFullAuto) {
		return
	}
	m.pendingSafetyMode = ""
	if m.CurrentSafetyMode != nil {
		m.CurrentSafetyMode.Set(safetyModeFullAuto)
	}
	m.Decided.Set("approved")
	m.emitDecision(true, safetyModeFullAuto)
}

func (m *ApprovalModel) switchToRelaxedSafeFromGesture() {
	defer m.clearPointerGesture()
	if m.Decided.Get() != "pending" {
		return
	}
	if m.Expired() {
		m.Decided.Set("expired")
		return
	}
	if m.CurrentSafetyMode != nil && m.CurrentSafetyMode.Peek() == safetyModeRelaxedSafe {
		if m.ConfirmingFullAuto != nil {
			m.ConfirmingFullAuto.Set(false)
		}
		return
	}
	if !m.verifyArmedRelease(pressTargetModeRelaxedSafe) {
		return
	}
	if m.ConfirmingFullAuto != nil {
		m.ConfirmingFullAuto.Set(false)
	}
	m.pendingSafetyMode = ""
	if m.CurrentSafetyMode != nil {
		m.CurrentSafetyMode.Set(safetyModeRelaxedSafe)
	}
	m.Decided.Set("approved")
	m.emitDecision(true, safetyModeRelaxedSafe)
}

func (m *ApprovalModel) selectStandardMode() {
	m.clearPointerGesture()
	if m.Decided.Get() != "pending" {
		return
	}
	if m.ConfirmingFullAuto != nil {
		m.ConfirmingFullAuto.Set(false)
	}
	if m.CurrentSafetyMode != nil {
		m.CurrentSafetyMode.Set(safetyModeStandard)
	}
	if m.initialSafetyMode != safetyModeStandard {
		m.pendingSafetyMode = safetyModeStandard
	} else {
		m.pendingSafetyMode = ""
	}
}

// SwitchToReadOnly immediately rejects the pending action and switches safety mode to read_only.
func (m *ApprovalModel) SwitchToReadOnly() {
	m.ResetGesture()
	if m.Decided.Get() != "pending" {
		return
	}
	m.pendingSafetyMode = ""
	if m.CurrentSafetyMode != nil {
		m.CurrentSafetyMode.Set(safetyModeReadOnly)
	}
	m.Decided.Set("rejected")
	m.emitDecision(false, safetyModeReadOnly)
}

const (
	approvalWindowWidth   = 500
	approvalWindowHeight  = 316
	approvalCornerMargin  = 24
	approvalTargetClearPx = 32
)

var defaultApprovalFallbackPos = mygo.Point{X: 80, Y: 80}

func approvalDisplayUsableRect(d mygo.Display) (mygo.Rectangle, bool) {
	if d.WorkArea.Width > 0 && d.WorkArea.Height > 0 {
		return d.WorkArea, true
	}
	if d.Bounds.Width > 0 && d.Bounds.Height > 0 {
		return d.Bounds, true
	}
	return mygo.Rectangle{}, false
}

func approvalRectContainsHalfOpen(r mygo.Rectangle, x, y float64) bool {
	if r.Width <= 0 || r.Height <= 0 {
		return false
	}
	return x >= float64(r.X) && x < float64(r.X+r.Width) &&
		y >= float64(r.Y) && y < float64(r.Y+r.Height)
}

func approvalDisplayContainsPoint(d mygo.Display, x, y float64) bool {
	if d.Bounds.Width > 0 && d.Bounds.Height > 0 {
		return approvalRectContainsHalfOpen(d.Bounds, x, y)
	}
	return approvalRectContainsHalfOpen(d.WorkArea, x, y)
}

func approvalWindowHitsTarget(pos mygo.Point, winW, winH int, targetX, targetY float64) bool {
	return targetX >= float64(pos.X-approvalTargetClearPx) &&
		targetX <= float64(pos.X+winW+approvalTargetClearPx) &&
		targetY >= float64(pos.Y-approvalTargetClearPx) &&
		targetY <= float64(pos.Y+winH+approvalTargetClearPx)
}

// computeSafeApprovalCorner picks a WorkArea-clamped safe screen corner (24px margin)
// that never overlaps an optional target coordinate (32px clearance buffer).
// Preference order: top-left, bottom-right, top-right, bottom-left.
// Falls back to {80, 80} when no valid display is available.
func computeSafeApprovalCorner(winW, winH int, displays []mygo.Display, targetX, targetY float64, hasTarget bool) mygo.Point {
	if winW <= 0 {
		winW = approvalWindowWidth
	}
	if winH <= 0 {
		winH = approvalWindowHeight
	}
	if hasTarget && (math.IsNaN(targetX) || math.IsInf(targetX, 0) || math.IsNaN(targetY) || math.IsInf(targetY, 0)) {
		hasTarget = false
	}

	var wa mygo.Rectangle
	haveChosen := false

	if hasTarget {
		for _, d := range displays {
			rect, ok := approvalDisplayUsableRect(d)
			if !ok {
				continue
			}
			if approvalDisplayContainsPoint(d, targetX, targetY) {
				wa = rect
				haveChosen = true
				break
			}
		}
	}
	if !haveChosen {
		for _, d := range displays {
			rect, ok := approvalDisplayUsableRect(d)
			if !ok {
				continue
			}
			if !haveChosen {
				wa = rect
				haveChosen = true
			}
			if d.Primary {
				wa = rect
				haveChosen = true
				break
			}
		}
	}
	if !haveChosen {
		return defaultApprovalFallbackPos
	}

	leftX := wa.X + approvalCornerMargin
	rightX := wa.X + wa.Width - winW - approvalCornerMargin
	if wa.Width < winW+2*approvalCornerMargin {
		leftX = wa.X
		rightX = max(wa.X, wa.X+wa.Width-winW)
	}
	topY := wa.Y + approvalCornerMargin
	// On compact laptop screens (<1440px wide), top-left (X=24..484) overlaps the top-centered
	// 436px unified bar (X≈422..858, Y≈25..110). Offset topY cleanly below the bar when vertical space allows.
	if wa.Width < 1440 && wa.Height >= winH+112+approvalCornerMargin {
		topY = wa.Y + 112
	}
	bottomY := wa.Y + wa.Height - winH - approvalCornerMargin
	if wa.Height < winH+2*approvalCornerMargin {
		topY = wa.Y
		bottomY = max(wa.Y, wa.Y+wa.Height-winH)
	}

	candidates := [4]mygo.Point{
		{X: leftX, Y: topY},
		{X: rightX, Y: bottomY},
		{X: rightX, Y: topY},
		{X: leftX, Y: bottomY},
	}
	if !hasTarget {
		return candidates[0]
	}
	for _, p := range candidates {
		if !approvalWindowHitsTarget(p, winW, winH, targetX, targetY) {
			return p
		}
	}

	// Screen is too small for any corner to clear the target buffer; pick the
	// clamped corner whose center is farthest from the target coordinate.
	best := candidates[0]
	bestDistSq := -1.0
	halfW := float64(winW) / 2
	halfH := float64(winH) / 2
	for _, p := range candidates {
		dx := (float64(p.X) + halfW) - targetX
		dy := (float64(p.Y) + halfH) - targetY
		distSq := dx*dx + dy*dy
		if distSq > bestDistSq {
			bestDistSq = distSq
			best = p
		}
	}
	return best
}

func safeApprovalWindowPosition(targetX, targetY float64, hasTarget bool) mygo.Point {
	return computeSafeApprovalCorner(approvalWindowWidth, approvalWindowHeight, mygo.Screen.Displays(), targetX, targetY, hasTarget)
}

// ApprovalWindowOptions creates a fixed-position, standard, non-click-through security dialog.
// NEVER uses SetInputRegion, NEVER places over target coordinates, and consumes activation clicks.
// Uses defaultApprovalFallbackPos directly so unit tests and headless callers never block on the
// MyGo main loop; live UI entrypoints override opts.Position inside App.WhenReady via
// safeApprovalWindowPosition(targetX, targetY, hasTarget).
func ApprovalWindowOptions(m *ApprovalModel) mygo.WindowOptions {
	pos := defaultApprovalFallbackPos
	title := approvalCopyFor(m.currentLangPeek()).windowTitle
	return mygo.WindowOptions{
		Title:                  title,
		Width:                  approvalWindowWidth,
		Height:                 approvalWindowHeight,
		Position:               &pos,
		UseContentSize:         true,
		AlwaysOnTop:            true,
		Panel:                  true,
		DisableResize:          true,
		ConsumeActivationClick: true,
		Content:                ui.View(func() { RenderApproval(m) }),
	}
}

var (
	// The approval surface deliberately keeps its own high-contrast "security slate + amber" identity,
	// visually unlike every model-driven Dive Makeup surface, so it cannot be mimicked by an overlay.
	approvalCard = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(s.Pad(12, 12)),
		s.Gap(8),
		s.Background(s.Hex("#0F1626")),
		s.BorderWidth(2),
		s.BorderColor(s.Hex("#F59E0B")),
	)
	approvalTitle = s.Of(
		s.FontSize(17),
		s.FontWeight(s.Semibold),
		s.LetterSpacing(-0.2),
		s.TextColor(s.Hex("#FDE68A")),
	)
	approvalMeta = s.Of(
		s.FontSize(12),
		s.LineHeight(1.4),
		s.TextColor(s.Hex("#B8C4D6")),
	)
	approvalError = s.Of(
		s.FontSize(12),
		s.FontWeight(s.Medium),
		s.LineHeight(1.35),
		s.TextColor(s.Hex("#FCA5A5")),
	)
	approvalBody = s.Of(
		s.FontSize(15),
		s.FontWeight(s.Medium),
		s.LineHeight(1.4),
		s.TextColor(s.Hex("#F8FAFC")),
	)
	approvalSafetyBar = s.Of(
		s.Width(s.Fill),
		s.Gap(4),
		s.Wrap(true),
		s.Align(s.Center),
		s.Padding(s.Pad(4, 6)),
		s.Background(s.Hex("#162036")),
		s.Radius(6),
	)
	approvalSafetyLabel = s.Of(
		s.FontSize(11),
		s.FontWeight(s.Semibold),
		s.TextColor(s.Hex("#94A3B8")),
		s.Padding(s.Pad(0, 4)),
	)
	approvalModePillBase = s.Of(
		s.FontSize(11),
		s.Padding(s.Pad(3, 6)),
		s.Radius(4),
		s.Background(s.Hex("#1E293B")),
		s.TextColor(s.Hex("#CBD5E1")),
		s.BorderWidth(1),
		s.BorderColor(s.Hex("#334155")),
	)
	approvalModePillFullAutoActive = s.Of(
		s.Background(s.Hex("#78350F")),
		s.TextColor(s.Hex("#FDE68A")),
		s.BorderColor(s.Hex("#F59E0B")),
	)
	approvalModePillAIAutoActive = s.Of(
		s.Background(s.Hex("#064E3B")),
		s.TextColor(s.Hex("#A7F3D0")),
		s.BorderColor(s.Hex("#10B981")),
	)
	approvalModePillStandardActive = s.Of(
		s.Background(s.Hex("#1E3A5F")),
		s.TextColor(s.Hex("#BAE6FD")),
		s.BorderColor(s.Hex("#38BDF8")),
	)
	approvalModePillReadOnlyActive = s.Of(
		s.Background(s.Hex("#450A0A")),
		s.TextColor(s.Hex("#FECACA")),
		s.BorderColor(s.Hex("#EF4444")),
	)
	approvalFullAutoBanner = s.Of(
		s.Width(s.Fill),
		s.Gap(5),
		s.Padding(s.Pad(5, 8)),
		s.Background(s.Hex("#451A03")),
		s.BorderWidth(1),
		s.BorderColor(s.Hex("#F59E0B")),
		s.Radius(6),
	)
	approvalFullAutoWarnText = s.Of(
		s.FontSize(11),
		s.FontWeight(s.Medium),
		s.LineHeight(1.3),
		s.TextColor(s.Hex("#FEF3C7")),
	)
	approvalFullAutoConfirmBtn = s.Of(
		s.FontSize(11),
		s.FontWeight(s.Semibold),
		s.Padding(s.Pad(3, 8)),
		s.Radius(4),
		s.Background(s.Hex("#B45309")),
		s.TextColor(s.Hex("#FFFBEB")),
		s.BorderWidth(1),
		s.BorderColor(s.Hex("#FDE68A")),
	)
	approvalRow = s.Of(
		s.Width(s.Fill),
		s.Gap(6),
		s.Align(s.Center),
	)
)

// blockEnterSpaceKey blocks focused Enter and Space keyboard activation on approval-granting controls.
func blockEnterSpaceKey(onBlocked func()) func(ui.KeyEvent) bool {
	return func(k ui.KeyEvent) bool {
		if k.Key == ui.KeyEnter || k.Key == ui.KeySpace {
			if onBlocked != nil {
				onBlocked()
			}
			return true
		}
		return false
	}
}

// RenderApproval builds the isolated approval surface.
// Focused keyboard activation via Enter or Space is explicitly intercepted and blocked;
// approval requires a fresh armed primary-pointer press-and-release inside the button.
func RenderApproval(m *ApprovalModel) {
	m.viewMounted = true
	ctx := ui.Current()
	ctx.SetTheme(ui.DarkTheme())
	ui.Column().Style(approvalCard).Children(func() {
		// Variable-length content scrolls inside a bounded region so the safety switcher and
		// Reject / Approve row below are always fully visible and clickable, whatever the payload length.
		ui.ScrollView().TrackScroll(m.Scroll).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
			// Zero-gap outer wrapper so the 0×0 layout probe never adds a ghost vertical gap above the title.
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				probe := ui.Box().Style(s.Width(0), s.Height(0)).Draw(func(_ *ui.Painter, _ ui.Rect) {
					firstLayout := m.markContentLaidOut()
					needsPaint := m.NeedsPaintedFrame()
					if (firstLayout || needsPaint) && ctx != nil {
						gen := m.challengeGen
						ctx.Post(func() {
							if m.challengeGen != gen {
								return
							}
							if firstLayout && m.layoutGen == gen {
								m.syncMeasuredOverflow(nil, m.Scroll != nil && m.Scroll.MaxY() > 0.5)
							}
							if m.NeedsPaintedFrame() {
								m.MarkPaintedFrame()
							}
						})
					}
				})
				ui.Watch(m.ChallengeSeq.Get, func(_, _ uint64) { probe.Repaint() })
				ui.Watch(func() bool {
					return m.Scroll != nil && m.Scroll.MaxY() > 0.5
				}, func(overflow, _ bool) {
					if m.layoutGen == m.challengeGen {
						m.syncMeasuredOverflow(ctx, overflow)
					}
				})
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text(func() string { return approvalCopyFor(m.currentLang()).title }).Style(approvalTitle)
					ui.Text(m.MetaText).Style(approvalMeta)
					ui.Text(m.SummaryText).Style(approvalBody)
					ui.Show(func() bool { return m.EchoText != nil && m.EchoText.Get() != "" }, func() {
						ui.Text(func() string {
							return approvalCopyFor(m.currentLang()).echoLabel + ": " + m.EchoText.Get()
						}).Style(approvalMeta)
					})
					ui.Show(func() bool { return m.ErrorText != nil && m.ErrorText.Get() != "" }, func() {
						ui.Text(m.ErrorText).Style(approvalError)
					})
				})
			})
		})
		ui.Row().Style(approvalSafetyBar, s.NoShrink(true)).Children(func() {
			ui.Text(func() string { return approvalCopyFor(m.currentLang()).safetyLabel }).Style(approvalSafetyLabel)
			ui.Button(func() string { return approvalCopyFor(m.currentLang()).modeFullAuto }).
				Style(approvalModePillBase, s.When(func() bool {
					return m.CurrentSafetyMode != nil && m.CurrentSafetyMode.Get() == safetyModeFullAuto
				}, approvalModePillFullAutoActive)).
				OnKey(blockEnterSpaceKey(m.ResetGesture)).
				OnKeyUp(blockEnterSpaceKey(m.ResetGesture)).
				OnClick(func() { m.requestFullAutoConfirmation() })
			ui.Button(func() string { return approvalCopyFor(m.currentLang()).modeAIAuto }).
				Style(approvalModePillBase, s.When(func() bool {
					return m.CurrentSafetyMode != nil && m.CurrentSafetyMode.Get() == safetyModeRelaxedSafe
				}, approvalModePillAIAutoActive)).
				OnKey(blockEnterSpaceKey(m.ResetGesture)).
				OnKeyUp(blockEnterSpaceKey(m.ResetGesture)).
				OnFocus(func(focused bool) {
					if !focused {
						m.clearPointerGestureForTarget(pressTargetModeRelaxedSafe)
					}
				}).
				OnPointer(func(ev ui.PointerEvent) { m.HandleModePointer(safetyModeRelaxedSafe, ev) }).
				OnClick(func() { m.switchToRelaxedSafeFromGesture() })
			ui.Button(func() string { return approvalCopyFor(m.currentLang()).modeStandard }).
				Style(approvalModePillBase, s.When(func() bool {
					return m.CurrentSafetyMode != nil && m.CurrentSafetyMode.Get() == safetyModeStandard
				}, approvalModePillStandardActive)).
				OnKey(blockEnterSpaceKey(m.ResetGesture)).
				OnKeyUp(blockEnterSpaceKey(m.ResetGesture)).
				OnClick(func() { m.selectStandardMode() })
			ui.Button(func() string { return approvalCopyFor(m.currentLang()).modeReadOnly }).
				Style(approvalModePillBase, s.When(func() bool {
					return m.CurrentSafetyMode != nil && m.CurrentSafetyMode.Get() == safetyModeReadOnly
				}, approvalModePillReadOnlyActive)).
				OnKey(blockEnterSpaceKey(m.ResetGesture)).
				OnKeyUp(blockEnterSpaceKey(m.ResetGesture)).
				OnClick(func() { m.SwitchToReadOnly() })
		})
		ui.Show(func() bool { return m.ConfirmingFullAuto != nil && m.ConfirmingFullAuto.Get() }, func() {
			ui.Column().Style(approvalFullAutoBanner, s.NoShrink(true)).Children(func() {
				ui.Text(func() string { return approvalCopyFor(m.currentLang()).fullAutoWarn }).Style(approvalFullAutoWarnText)
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Spacer()
					ui.Button(func() string { return approvalCopyFor(m.currentLang()).fullAutoCancel }).
						Style(s.FontSize(11), s.Padding(s.Pad(3, 7))).
						OnClick(func() { m.cancelFullAutoConfirmation() })
					ui.Button(func() string { return approvalCopyFor(m.currentLang()).fullAutoConfirm }).
						Style(approvalFullAutoConfirmBtn).
						OnKey(blockEnterSpaceKey(m.ResetGesture)).
						OnKeyUp(blockEnterSpaceKey(m.ResetGesture)).
						OnFocus(func(focused bool) {
							if !focused {
								m.clearPointerGestureForTarget(pressTargetModeFullAuto)
							}
						}).
						OnPointer(func(ev ui.PointerEvent) { m.HandleModePointer(safetyModeFullAuto, ev) }).
						OnClick(func() { m.confirmFullAutoFromGesture() })
				})
			})
		})
		ui.Row().Style(approvalRow, s.NoShrink(true)).Children(func() {
			// Rendered in the fixed-height action row (never inside ScrollView) so the confirmation
			// button cannot inflate or perpetuate the ScrollView's measured MaxY() across challenges.
			ui.Show(func() bool { return m.showScrollConfirmButton() }, func() {
				ui.Button(func() string { return approvalCopyFor(m.currentLang()).confirmScroll }).
					Style(s.FontSize(13), s.Padding(s.Pad(5, 7))).
					OnClick(func() { m.MarkScrolledToBottom() })
			})
			ui.Spacer()
			ui.Button(func() string { return approvalCopyFor(m.currentLang()).rejectBtn }).
				Style(s.FontSize(13), s.Padding(s.Pad(5, 8))).
				OnClick(func() { m.Reject() })
			ui.PrimaryButton(func() string { return approvalCopyFor(m.currentLang()).approveBtn }).
				Style(s.FontSize(13), s.Padding(s.Pad(5, 10))).
				OnKey(blockEnterSpaceKey(m.ResetGesture)).
				OnKeyUp(blockEnterSpaceKey(m.ResetGesture)).
				OnFocus(func(focused bool) {
					if !focused {
						m.clearPointerGestureForTarget(pressTargetApprove)
					}
				}).
				OnPointer(func(ev ui.PointerEvent) {
					m.HandleApprovePointer(ev)
				}).
				OnClick(func() {
					m.decideApprovedFromGesture()
				})
		})
	})
}

func main() {
	summary := flag.String("summary", "Confirm sensitive desktop action", "Action summary")
	source := flag.String("source", "runtime", "Verified caller source")
	target := flag.String("target", "Active Window", "Target application")
	risk := flag.String("risk", "L3_high_risk", "Effective risk label")
	ticketFile := flag.String("ticket-file", "", "Optional one-shot 0600 IPC ticket file to connect to dive-broker as RoleApproval")
	ticketStdin := flag.Bool("ticket-stdin", false, "Read one-shot broker ticket path from inherited stdin pipe (zero-race launcher mode)")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	resolvedTicket := *ticketFile
	if *ticketStdin {
		p, err := ipc.ReadTicketPathFromReader(os.Stdin)
		if err != nil {
			logger.Error("failed to read approval ticket path from stdin", "err", err)
			os.Exit(1)
		}
		resolvedTicket = p
	}

	if resolvedTicket != "" {
		ticket, secret, err := ipc.ConsumeTicketFile(resolvedTicket)
		if err != nil {
			logger.Error("failed to consume approval IPC ticket", "err", err)
			os.Exit(1)
		}
		if ticket.Role != domain.RoleApproval {
			clear(secret)
			logger.Error("fail-closed: ticket role is not approval", "role", ticket.Role)
			os.Exit(1)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		client, err := ipc.Dial(ctx, ticket.SocketPath, ticket.PrincipalID, secret)
		clear(secret)
		if err != nil {
			cancel()
			logger.Error("failed to dial broker IPC", "err", err)
			os.Exit(1)
		}
		if err := client.SubscribeApproval(ctx); err != nil {
			cancel()
			_ = client.Close()
			logger.Error("failed to subscribe as isolated RoleApproval", "err", err)
			os.Exit(1)
		}
		cancel()
		defer func() { _ = client.Close() }()
		logger.Info("dive-approval subscribed to persistent broker challenge stream", "principal", ticket.PrincipalID)
		runPersistentApprovalUI(client, logger)
		return
	}

	model := NewApprovalModel(ApprovalPrompt{
		ChallengeID:   "m0-poc",
		Epoch:         1,
		Source:        *source,
		TargetApp:     *target,
		ActionSummary: *summary,
		RiskLabel:     *risk,
		ExpiresAt:     time.Now().Add(45 * time.Second),
	}, time.Now)
	runSingleApprovalUI(model, logger)
}

const (
	decisionCallTimeout = 5 * time.Second
	decisionRetryDelay  = 150 * time.Millisecond
	expiryCallTimeout   = 3 * time.Second
	boundsCallTimeout   = 300 * time.Millisecond
)

type decisionSendFn func(ctx context.Context, payload ipc.ApprovalDecisionPayload) error
type boundsSendFn func(ctx context.Context, payload ipc.ApprovalWindowBoundsPayload) error

func windowOuterRect(w *mygo.Window, fallbackPos mygo.Point) domain.Rect {
	if w != nil {
		b := w.Bounds()
		if b.Width > 0 && b.Height > 0 {
			return domain.Rect{
				X:      float64(b.X),
				Y:      float64(b.Y),
				Width:  float64(b.Width),
				Height: float64(b.Height),
			}
		}
	}
	return domain.Rect{
		X:      float64(fallbackPos.X),
		Y:      float64(fallbackPos.Y),
		Width:  float64(approvalWindowWidth),
		Height: float64(approvalWindowHeight),
	}
}

func reportApprovalWindowBounds(parentCtx context.Context, send boundsSendFn, chID string, epoch uint64, b domain.Rect) error {
	if send == nil || strings.TrimSpace(chID) == "" || epoch == 0 || !b.Valid() {
		return nil
	}
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	callCtx, cancel := context.WithTimeout(parentCtx, boundsCallTimeout)
	defer cancel()
	return send(callCtx, ipc.ApprovalWindowBoundsPayload{
		ChallengeID: chID,
		Epoch:       epoch,
		Bounds:      b,
	})
}

func isTerminalApprovalError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "approval challenge invalid") ||
		strings.Contains(msg, "approval challenge expired") ||
		strings.Contains(msg, "approval challenge already consumed") ||
		strings.Contains(msg, "unknown approval challenge") ||
		strings.Contains(msg, "challenge expired") ||
		strings.Contains(msg, "already consumed") ||
		strings.Contains(msg, "invalid or expired")
}

func sanitizedDecisionErrorTextForLang(approved bool, lang string) string {
	c := approvalCopyFor(resolvePromptLang(lang))
	if approved {
		return c.deliverApproveFailed
	}
	return c.deliverRejectFailed
}

func sanitizedDecisionErrorText(approved bool) string {
	return sanitizedDecisionErrorTextForLang(approved, currentApprovalLang())
}

func sendDecisionWithRetry(parentCtx context.Context, timeout, retryDelay time.Duration, send decisionSendFn, payload ipc.ApprovalDecisionPayload) error {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	if timeout <= 0 {
		timeout = decisionCallTimeout
	}
	if retryDelay <= 0 {
		retryDelay = decisionRetryDelay
	}
	attempt := func() error {
		callCtx, cancel := context.WithTimeout(parentCtx, timeout)
		defer cancel()
		return send(callCtx, payload)
	}
	err := attempt()
	if err == nil || isTerminalApprovalError(err) {
		return err
	}
	timer := time.NewTimer(retryDelay)
	defer timer.Stop()
	select {
	case <-parentCtx.Done():
		return err
	case <-timer.C:
	}
	return attempt()
}

type persistentApprovalCoordinator struct {
	mu                 sync.Mutex
	activeChallenge    *ipc.ApprovalChallengePayload
	sendingChallengeID string
	model              *ApprovalModel
	logger             *slog.Logger
	send               decisionSendFn
	runOnUI            func(func())
	showWindow         func()
	hideWindow         func()
	isWindowVisible    func() bool
	callTimeout        time.Duration
	retryDelay         time.Duration
	expiryTimeout      time.Duration
}

func (c *persistentApprovalCoordinator) setActive(ch ipc.ApprovalChallengePayload) {
	chCopy := ch
	c.mu.Lock()
	c.activeChallenge = &chCopy
	c.sendingChallengeID = ""
	c.mu.Unlock()
}

func (c *persistentApprovalCoordinator) clearIfMatches(cid string, epoch uint64) {
	c.mu.Lock()
	if c.activeChallenge != nil && c.activeChallenge.ChallengeID == cid && c.activeChallenge.Epoch == epoch {
		c.activeChallenge = nil
		if c.sendingChallengeID == cid {
			c.sendingChallengeID = ""
		}
	}
	c.mu.Unlock()
}

func (c *persistentApprovalCoordinator) hasActive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.activeChallenge != nil
}

func (c *persistentApprovalCoordinator) activeIdentity() (string, uint64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.activeChallenge == nil {
		return "", 0, false
	}
	return c.activeChallenge.ChallengeID, c.activeChallenge.Epoch, true
}

func (c *persistentApprovalCoordinator) matches(cid string, epoch uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.activeChallenge != nil && c.activeChallenge.ChallengeID == cid && c.activeChallenge.Epoch == epoch
}

func (c *persistentApprovalCoordinator) isSending() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.activeChallenge != nil && c.sendingChallengeID == c.activeChallenge.ChallengeID
}

const approvalHideConfirmTimeout = 400 * time.Millisecond

func (c *persistentApprovalCoordinator) reopenAfterTransientFailure(parentCtx context.Context, ch ipc.ApprovalChallengePayload, approved bool) {
	c.mu.Lock()
	match := c.activeChallenge != nil && c.activeChallenge.ChallengeID == ch.ChallengeID && c.activeChallenge.Epoch == ch.Epoch
	if match && c.sendingChallengeID == ch.ChallengeID {
		c.sendingChallengeID = ""
	}
	c.mu.Unlock()
	if !match {
		return
	}
	expired := c.model.Expired() || (ch.ExpiresAtUnix > 0 && !c.model.NowFn().Before(time.UnixMilli(ch.ExpiresAtUnix)))
	if expired {
		c.model.ResetGesture()
		c.model.Decided.Set("expired")
		go c.expireChallenge(parentCtx, ch.ChallengeID, ch.Epoch)
		return
	}
	c.model.ReopenForRetry(sanitizedDecisionErrorTextForLang(approved, c.model.currentLangPeek()))
	if c.showWindow != nil {
		wasVisible := c.isWindowVisible != nil && c.isWindowVisible()
		c.showWindow()
		if wasVisible {
			c.model.MarkShown()
		}
	} else {
		c.model.MarkShown()
	}
}

func (c *persistentApprovalCoordinator) deliverDecision(parentCtx context.Context, ch ipc.ApprovalChallengePayload, approved bool, setSafetyMode string, waitHide bool) {
	if waitHide && c.runOnUI != nil {
		done := make(chan struct{}, 1)
		c.runOnUI(func() {
			if c.matches(ch.ChallengeID, ch.Epoch) && c.hideWindow != nil {
				c.hideWindow()
			}
			select {
			case done <- struct{}{}:
			default:
			}
		})
		hideConfirmed := false
		timer := time.NewTimer(approvalHideConfirmTimeout)
		select {
		case <-done:
			timer.Stop()
			hideConfirmed = true
		case <-timer.C:
		}
		if !hideConfirmed && approved && c.hideWindow != nil {
			if c.logger != nil {
				c.logger.Error("approval window hide confirmation timed out; aborting approve RPC", "challenge_id", ch.ChallengeID, "epoch", ch.Epoch)
			}
			c.runOnUI(func() {
				c.reopenAfterTransientFailure(parentCtx, ch, approved)
			})
			return
		}
	}
	payload := ipc.ApprovalDecisionPayload{
		ChallengeID:     ch.ChallengeID,
		ChallengeNonce:  ch.ChallengeNonce,
		Epoch:           ch.Epoch,
		Approved:        approved,
		SetSafetyMode:   normalizeApprovalSafetyMode(setSafetyMode),
		SubmittedAtUnix: time.Now().UTC().UnixMilli(),
	}
	err := sendDecisionWithRetry(parentCtx, c.callTimeout, c.retryDelay, c.send, payload)
	if err == nil || isTerminalApprovalError(err) {
		if err != nil && c.logger != nil {
			c.logger.Warn("approval challenge closed by broker", "challenge_id", ch.ChallengeID, "epoch", ch.Epoch, "err", err)
		}
		c.runOnUI(func() {
			if c.matches(ch.ChallengeID, ch.Epoch) {
				c.clearIfMatches(ch.ChallengeID, ch.Epoch)
				if err != nil {
					c.model.ResetGesture()
					c.model.Decided.Set("expired")
				} else {
					c.model.SetError("")
				}
				if c.hideWindow != nil {
					c.hideWindow()
				}
			}
		})
		return
	}
	if c.logger != nil {
		c.logger.Error("failed to submit approval decision", "challenge_id", ch.ChallengeID, "epoch", ch.Epoch, "approved", approved, "set_safety_mode", payload.SetSafetyMode, "err", err)
	}
	c.runOnUI(func() {
		c.reopenAfterTransientFailure(parentCtx, ch, approved)
	})
}

func (c *persistentApprovalCoordinator) submitDecision(parentCtx context.Context, approved bool, async bool) {
	c.submitDecisionWithMode(parentCtx, approved, "", async)
}

func (c *persistentApprovalCoordinator) submitDecisionWithMode(parentCtx context.Context, approved bool, setSafetyMode string, async bool) {
	c.mu.Lock()
	if c.activeChallenge == nil || c.sendingChallengeID == c.activeChallenge.ChallengeID {
		c.mu.Unlock()
		return
	}
	ch := *c.activeChallenge
	c.sendingChallengeID = ch.ChallengeID
	c.mu.Unlock()

	mode := normalizeApprovalSafetyMode(setSafetyMode)
	if c.logger != nil {
		c.logger.Info("approval decision recorded", "approved", approved, "set_safety_mode", mode, "epoch", ch.Epoch)
	}
	if async {
		go c.deliverDecision(parentCtx, ch, approved, mode, true)
	} else {
		if c.runOnUI != nil {
			c.runOnUI(func() {
				if c.matches(ch.ChallengeID, ch.Epoch) && c.hideWindow != nil {
					c.hideWindow()
				}
			})
		}
		c.deliverDecision(parentCtx, ch, approved, mode, false)
	}
}

func (c *persistentApprovalCoordinator) expireChallenge(parentCtx context.Context, cid string, epoch uint64) {
	c.mu.Lock()
	if c.activeChallenge == nil || c.activeChallenge.ChallengeID != cid || c.activeChallenge.Epoch != epoch || c.sendingChallengeID == cid {
		c.mu.Unlock()
		return
	}
	expiredCh := *c.activeChallenge
	c.sendingChallengeID = cid
	c.mu.Unlock()

	// Lock out approval immediately on UI thread while retaining activeChallenge until broker notification completes.
	c.runOnUI(func() {
		if c.matches(cid, epoch) {
			c.model.Invalidate()
		}
	})

	timeout := c.expiryTimeout
	if timeout <= 0 {
		timeout = expiryCallTimeout
	}
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	callCtx, cancel := context.WithTimeout(parentCtx, timeout)
	err := c.send(callCtx, ipc.ApprovalDecisionPayload{
		ChallengeID:     expiredCh.ChallengeID,
		ChallengeNonce:  expiredCh.ChallengeNonce,
		Epoch:           expiredCh.Epoch,
		Approved:        false,
		SubmittedAtUnix: time.Now().UTC().UnixMilli(),
	})
	cancel()
	if err != nil && !isTerminalApprovalError(err) && c.logger != nil {
		c.logger.Error("failed to submit expired approval rejection", "challenge_id", expiredCh.ChallengeID, "epoch", expiredCh.Epoch, "reason", "expired", "err", err)
	}

	c.runOnUI(func() {
		if c.matches(cid, epoch) {
			c.clearIfMatches(cid, epoch)
			c.model.ResetGesture()
			c.model.Decided.Set("expired")
			if c.hideWindow != nil {
				c.hideWindow()
			}
		}
	})
}

func runPersistentApprovalUI(client *ipc.Client, logger *slog.Logger) {
	// Keep the persistent hidden approval helper out of the macOS Dock and prevent
	// startup activateIgnoringOtherApps focus stealing while idle (Audit P1-1).
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)

	model := NewApprovalModel(ApprovalPrompt{
		ChallengeID:   "idle",
		ActionSummary: "Waiting for broker challenge",
		ArmDelay:      350 * time.Millisecond,
	}, time.Now)
	model.Invalidate()

	var quitting atomic.Bool

	offBeforeQuit := mygo.App.OnBeforeQuit(func(_ *mygo.QuitEvent) {
		quitting.Store(true)
	})
	defer offBeforeQuit()

	mygo.App.SetLanguages("en", "zh-Hans", "zh-Hant", "ja", "de", "ko", "es", "fr")
	mygo.App.WhenReady(func() {
		opts := ApprovalWindowOptions(model)
		pos := safeApprovalWindowPosition(0, 0, false)
		opts.Position = &pos
		opts.Hidden = true
		lastSetPos := pos
		w := mygo.NewWindow(opts)
		w.SetContentProtection(approvalContentProtection)
		if len(approvalAppIconPNG) > 0 {
			_ = w.SetIcon(approvalAppIconPNG)
		}
		sendBounds := func(ctx context.Context, payload ipc.ApprovalWindowBoundsPayload) error {
			return client.Call(ctx, ipc.MsgApprovalWindowBounds, payload, nil)
		}
		type boundsReport struct {
			challengeID string
			epoch       uint64
			bounds      domain.Rect
		}
		boundsCh := make(chan boundsReport, 1)
		enqueueBounds := func(chID string, epoch uint64, b domain.Rect) {
			if strings.TrimSpace(chID) == "" || epoch == 0 || !b.Valid() {
				return
			}
			rep := boundsReport{challengeID: chID, epoch: epoch, bounds: b}
			// Keep-latest non-blocking push so UI callbacks (OnMove / showWindow) never block on IPC.
			select {
			case boundsCh <- rep:
			default:
				select {
				case <-boundsCh:
				default:
				}
				select {
				case boundsCh <- rep:
				default:
				}
			}
		}
		var coord *persistentApprovalCoordinator
		coord = &persistentApprovalCoordinator{
			model:  model,
			logger: logger,
			send: func(ctx context.Context, payload ipc.ApprovalDecisionPayload) error {
				return client.Call(ctx, ipc.MsgApprovalDecision, payload, nil)
			},
			runOnUI: w.Update,
			showWindow: func() {
				pos := safeApprovalWindowPosition(model.Prompt.TargetX, model.Prompt.TargetY, model.Prompt.HasTarget)
				lastSetPos = pos
				w.SetPosition(pos.X, pos.Y)
				preBounds := windowOuterRect(w, pos)
				if chID, epoch, ok := coord.activeIdentity(); ok {
					enqueueBounds(chID, epoch, preBounds)
				}
				w.Show()
				w.Focus()
				if shownBounds := windowOuterRect(w, pos); shownBounds != preBounds {
					if chID, epoch, ok := coord.activeIdentity(); ok {
						enqueueBounds(chID, epoch, shownBounds)
					}
				}
			},
			hideWindow:      w.Hide,
			isWindowVisible: w.IsVisible,
			callTimeout:     decisionCallTimeout,
			retryDelay:      decisionRetryDelay,
			expiryTimeout:   expiryCallTimeout,
		}
		go func() {
			for {
				select {
				case <-client.Done():
					return
				case rep := <-boundsCh:
					if !coord.matches(rep.challengeID, rep.epoch) {
						continue
					}
					if err := reportApprovalWindowBounds(context.Background(), sendBounds, rep.challengeID, rep.epoch, rep.bounds); err != nil && !isTerminalApprovalError(err) {
						logger.Warn("failed to sync approval window bounds", "challenge_id", rep.challengeID, "epoch", rep.epoch, "err", err)
					}
				}
			}
		}()
		w.OnShow(func() {
			model.MarkShown()
		})
		w.OnMove(func() {
			if chID, epoch, ok := coord.activeIdentity(); ok && w.IsVisible() {
				enqueueBounds(chID, epoch, windowOuterRect(w, lastSetPos))
			}
		})
		w.OnFocus(func() {
			model.OnWindowFocus(coord.hasActive() && w.IsVisible())
		})
		w.OnBlur(func() {
			model.MarkHiddenOrBlurred()
		})
		w.OnHide(func() {
			model.MarkHiddenOrBlurred()
		})
		w.OnClose(func(e *mygo.CloseEvent) {
			if quitting.Load() {
				return
			}
			e.PreventDefault()
			if coord.isSending() {
				return
			}
			if coord.hasActive() && model.Decided.Get() == "pending" {
				model.Reject()
			} else {
				w.Hide()
			}
		})
		model.OnDecisionWithMode = func(approved bool, setSafetyMode string) {
			coord.submitDecisionWithMode(context.Background(), approved, setSafetyMode, true)
		}

		go func() {
			for {
				select {
				case ch, ok := <-client.Challenges():
					if !ok {
						quitting.Store(true)
						w.Update(func() {
							model.Invalidate()
							w.Hide()
							mygo.App.Quit()
						})
						return
					}
					chCopy := ch
					expiresAt := time.UnixMilli(chCopy.ExpiresAtUnix)
					// Codex P1-20: Never display an already-expired challenge; immediately reject fail-closed.
					if !expiresAt.IsZero() && !time.Now().Before(expiresAt) {
						go func(c ipc.ApprovalChallengePayload) {
							callCtx, callCancel := context.WithTimeout(context.Background(), expiryCallTimeout)
							defer callCancel()
							if err := client.Call(callCtx, ipc.MsgApprovalDecision, ipc.ApprovalDecisionPayload{
								ChallengeID:     c.ChallengeID,
								ChallengeNonce:  c.ChallengeNonce,
								Epoch:           c.Epoch,
								Approved:        false,
								SubmittedAtUnix: time.Now().UTC().UnixMilli(),
							}, nil); err != nil && !isTerminalApprovalError(err) {
								logger.Error("failed to reject already-expired challenge", "challenge_id", c.ChallengeID, "epoch", c.Epoch, "reason", "expired", "err", err)
							}
						}(chCopy)
						continue
					}
					// 1. Reposition the hidden window on the UI thread and read its real outer bounds.
					boundsReady := make(chan domain.Rect, 1)
					w.Update(func() {
						coord.setActive(chCopy)
						model.LoadPrompt(approvalPromptFromChallenge(chCopy, expiresAt))
						w.SetTitle(approvalCopyFor(model.currentLangPeek()).windowTitle)
						// Force a real hidden -> shown transition so OnShow starts the arming timer
						// strictly after the new prompt has been committed to the window (Codex P1-19).
						if w.IsVisible() {
							w.Hide()
						}
						pos := safeApprovalWindowPosition(model.Prompt.TargetX, model.Prompt.TargetY, model.Prompt.HasTarget)
						lastSetPos = pos
						w.SetPosition(pos.X, pos.Y)
						boundsReady <- windowOuterRect(w, pos)
					})
					var preBounds domain.Rect
					select {
					case preBounds = <-boundsReady:
					case <-client.Done():
						quitting.Store(true)
						w.Update(func() {
							model.Invalidate()
							w.Hide()
							mygo.App.Quit()
						})
						return
					}
					// 2. Synchronously send real outer window bounds to broker BEFORE showing the window
					// so watcher.SetApprovalWindowRect covers the exact dialog rect from the first frame.
					if err := reportApprovalWindowBounds(context.Background(), sendBounds, chCopy.ChallengeID, chCopy.Epoch, preBounds); err != nil && !isTerminalApprovalError(err) {
						logger.Warn("failed to report approval window bounds before show", "challenge_id", chCopy.ChallengeID, "epoch", chCopy.Epoch, "err", err)
					}
					// 3. Show & focus only if this challenge is still active and unexpired, and re-sync
					// asynchronously if the OS clamped window bounds on Show (e.g., menu bar offset).
					w.Update(func() {
						if !coord.matches(chCopy.ChallengeID, chCopy.Epoch) {
							return
						}
						if !expiresAt.IsZero() && !time.Now().Before(expiresAt) {
							return
						}
						w.Show()
						w.Focus()
						if shownBounds := windowOuterRect(w, lastSetPos); shownBounds != preBounds {
							enqueueBounds(chCopy.ChallengeID, chCopy.Epoch, shownBounds)
						}
					})
					// Automatically expire challenge and notify broker fail-closed before clearing.
					if ttl := time.Until(expiresAt); ttl > 0 {
						go func(cid string, epoch uint64, wait time.Duration) {
							timer := time.NewTimer(wait)
							defer timer.Stop()
							select {
							case <-client.Done():
								return
							case <-timer.C:
								coord.expireChallenge(context.Background(), cid, epoch)
							}
						}(chCopy.ChallengeID, chCopy.Epoch, ttl+25*time.Millisecond)
					} else if !expiresAt.IsZero() {
						go coord.expireChallenge(context.Background(), chCopy.ChallengeID, chCopy.Epoch)
					}
				case <-client.Done():
					quitting.Store(true)
					w.Update(func() {
						model.Invalidate()
						w.Hide()
						mygo.App.Quit()
					})
					return
				}
			}
		}()
	})

	if err := mygo.App.Run(); err != nil {
		logger.Error("dive-approval exited", "err", err)
		os.Exit(1)
	}
}

func runSingleApprovalUI(model *ApprovalModel, logger *slog.Logger) {
	mygo.App.SetLanguages("en", "zh-Hans", "zh-Hant", "ja", "de", "ko", "es", "fr")
	mygo.App.WhenReady(func() {
		opts := ApprovalWindowOptions(model)
		pos := safeApprovalWindowPosition(model.Prompt.TargetX, model.Prompt.TargetY, model.Prompt.HasTarget)
		opts.Position = &pos
		w := mygo.NewWindow(opts)
		w.SetContentProtection(approvalContentProtection)
		if len(approvalAppIconPNG) > 0 {
			_ = w.SetIcon(approvalAppIconPNG)
		}
		w.OnShow(func() {
			model.MarkShown()
		})
		w.OnFocus(func() {
			model.OnWindowFocus(w.IsVisible())
		})
		w.OnBlur(func() {
			model.MarkHiddenOrBlurred()
		})
		w.OnHide(func() {
			model.MarkHiddenOrBlurred()
		})
		w.OnClose(func(_ *mygo.CloseEvent) {
			model.Reject()
		})
		model.OnDecisionWithMode = func(approved bool, setSafetyMode string) {
			logger.Info("approval decision recorded", "approved", approved, "set_safety_mode", setSafetyMode)
			w.Close()
		}
		// MarkShown MUST fire strictly inside w.OnShow (AGENTS.md §3.5 / Codex P1 #6).
	})
	if err := mygo.App.Run(); err != nil {
		logger.Error("dive-approval exited", "err", err)
		os.Exit(1)
	}
}
