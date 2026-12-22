package ui

import "strings"

// v0712I18nDict centralizes all v0.7.12 user-visible localized micro-command summaries across
// all 8 supported concrete languages (zh, zh-TW, en, ja, de, ko, es, fr).
// Registered directly into i18n_audit_gate_test.go.
var v0712I18nDict = map[string]locale8{
	"micro_open_url_in": {
		zh: "已在 {app} 中打开 {url}",
		tw: "已在 {app} 中開啟 {url}",
		en: "Opened {url} in {app}",
		ja: "{app} で {url} を開きました",
		de: "{url} in {app} geöffnet",
		ko: "{app}에서 {url} 열기 완료",
		es: "{url} abierto en {app}",
		fr: "{url} ouvert dans {app}",
	},
	"micro_open_url": {
		zh: "已打开 {url}",
		tw: "已開啟 {url}",
		en: "Opened {url}",
		ja: "{url} を開きました",
		de: "{url} geöffnet",
		ko: "{url} 열기 완료",
		es: "{url} abierto",
		fr: "{url} ouvert",
	},
	"micro_open_app": {
		zh: "已打开 {app}",
		tw: "已開啟 {app}",
		en: "Opened {app}",
		ja: "{app} を起動しました",
		de: "{app} geöffnet",
		ko: "{app} 실행 완료",
		es: "{app} abierto",
		fr: "{app} ouvert",
	},
	"micro_click_target": {
		zh: "已点击 {target}",
		tw: "已點擊 {target}",
		en: "Clicked {target}",
		ja: "{target} をクリックしました",
		de: "{target} angeklickt",
		ko: "{target} 클릭 완료",
		es: "Clic en {target}",
		fr: "Clic sur {target}",
	},
	"micro_scroll_down": {
		zh: "向下滚动",
		tw: "向下捲動",
		en: "Scrolled down",
		ja: "下にスクロール",
		de: "Nach unten gescrollt",
		ko: "아래로 스크롤",
		es: "Desplazado hacia abajo",
		fr: "Défilement vers le bas",
	},
	"micro_scroll_down_more": {
		zh: "大幅向下滚动",
		tw: "大幅向下捲動",
		en: "Scrolled down further",
		ja: "大きく下にスクロール",
		de: "Weiter nach unten gescrollt",
		ko: "아래로 크게 스크롤",
		es: "Desplazado más hacia abajo",
		fr: "Défilement plus bas",
	},
	"micro_scroll_up": {
		zh: "向上滚动",
		tw: "向上捲動",
		en: "Scrolled up",
		ja: "上にスクロール",
		de: "Nach oben gescrollt",
		ko: "위로 스크롤",
		es: "Desplazado hacia arriba",
		fr: "Défilement vers le haut",
	},
	"micro_scroll_up_more": {
		zh: "大幅向上滚动",
		tw: "大幅向上捲動",
		en: "Scrolled up further",
		ja: "大きく上にスクロール",
		de: "Weiter nach oben gescrollt",
		ko: "위로 크게 스크롤",
		es: "Desplazado más hacia arriba",
		fr: "Défilement plus haut",
	},
	"micro_new_tab": {
		zh: "新建标签页",
		tw: "新增分頁",
		en: "Opened new tab",
		ja: "新しいタブを開きました",
		de: "Neuer Tab geöffnet",
		ko: "새 탭 열기",
		es: "Nueva pestaña abierta",
		fr: "Nouvel onglet ouvert",
	},
	"micro_next_tab": {
		zh: "切换到下一个标签页",
		tw: "切換至下一個分頁",
		en: "Switched to next tab",
		ja: "次のタブへ切り替え",
		de: "Zum nächsten Tab gewechselt",
		ko: "다음 탭으로 전환",
		es: "Cambiado a la pestaña siguiente",
		fr: "Onglet suivant",
	},
	"micro_prev_tab": {
		zh: "切换到上一个标签页",
		tw: "切換至上一個分頁",
		en: "Switched to previous tab",
		ja: "前のタブへ切り替え",
		de: "Zum vorherigen Tab gewechselt",
		ko: "이전 탭으로 전환",
		es: "Cambiado a la pestaña anterior",
		fr: "Onglet précédent",
	},
	"micro_browser_back": {
		zh: "返回上一页",
		tw: "返回上一頁",
		en: "Navigated back",
		ja: "前のページに戻る",
		de: "Seite zurück",
		ko: "이전 페이지로 이동",
		es: "Página anterior",
		fr: "Page précédente",
	},
	"micro_browser_forward": {
		zh: "前进到下一页",
		tw: "前進至下一頁",
		en: "Navigated forward",
		ja: "次のページに進む",
		de: "Seite vorwärts",
		ko: "다음 페이지로 이동",
		es: "Página siguiente",
		fr: "Page suivante",
	},
	"micro_refresh_page": {
		zh: "刷新页面",
		tw: "重新整理頁面",
		en: "Refreshed page",
		ja: "ページを再読み込み",
		de: "Seite neu geladen",
		ko: "페이지 새로고침",
		es: "Página actualizada",
		fr: "Page actualisée",
	},
	"micro_focus_address_bar": {
		zh: "聚焦地址栏",
		tw: "聚焦網址列",
		en: "Focused address bar",
		ja: "アドレスバーにフォーカス",
		de: "Adressleiste fokussiert",
		ko: "주소창 포커스",
		es: "Barra de direcciones enfocada",
		fr: "Barre d'adresse ciblée",
	},
}

func v0712Label(lang Language, key string) string {
	entry, ok := v0712I18nDict[key]
	if !ok {
		return key
	}
	return entry.pick(lang)
}

// localizeCanonicalExecSummary maps deterministic internal micro-command summaries
// (emitted by classic.MatchDesktopMicroCommand) into natural 8-locale UI text while
// passing planner-authored localized summaries through untouched.
func localizeCanonicalExecSummary(lang Language, raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	switch s {
	case "Scroll down":
		return v0712Label(lang, "micro_scroll_down")
	case "Scroll down more":
		return v0712Label(lang, "micro_scroll_down_more")
	case "Scroll up":
		return v0712Label(lang, "micro_scroll_up")
	case "Scroll up more":
		return v0712Label(lang, "micro_scroll_up_more")
	case "New tab":
		return v0712Label(lang, "micro_new_tab")
	case "Next tab":
		return v0712Label(lang, "micro_next_tab")
	case "Previous tab":
		return v0712Label(lang, "micro_prev_tab")
	case "Browser back":
		return v0712Label(lang, "micro_browser_back")
	case "Browser forward":
		return v0712Label(lang, "micro_browser_forward")
	case "Refresh page":
		return v0712Label(lang, "micro_refresh_page")
	case "Focus address bar":
		return v0712Label(lang, "micro_focus_address_bar")
	}
	if strings.HasPrefix(s, "Open URL ") {
		rest := strings.TrimSpace(strings.TrimPrefix(s, "Open URL "))
		if idx := strings.LastIndex(rest, " in "); idx > 0 {
			urlPart := strings.TrimSpace(rest[:idx])
			appPart := strings.TrimSpace(rest[idx+len(" in "):])
			if urlPart != "" && appPart != "" && !strings.Contains(urlPart, " ") {
				return strings.NewReplacer("{url}", urlPart, "{app}", appPart).Replace(v0712Label(lang, "micro_open_url_in"))
			}
		}
		if rest != "" && !strings.Contains(rest, " ") {
			return strings.ReplaceAll(v0712Label(lang, "micro_open_url"), "{url}", rest)
		}
	}
	if strings.HasPrefix(s, "Open app ") {
		appPart := strings.TrimSpace(strings.TrimPrefix(s, "Open app "))
		if appPart != "" {
			return strings.ReplaceAll(v0712Label(lang, "micro_open_app"), "{app}", appPart)
		}
	}
	if strings.HasPrefix(s, "Click ") {
		target := strings.TrimSpace(strings.TrimPrefix(s, "Click "))
		if target != "" {
			return strings.ReplaceAll(v0712Label(lang, "micro_click_target"), "{target}", target)
		}
	}
	return s
}
