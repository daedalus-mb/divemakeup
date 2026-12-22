package broker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/web-casa/divemakeup/internal/decision"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/privacy"
)

// ApprovalTier governs which desktop actions prompt the isolated approval dialog.
// Hard-floor security boundaries apply across Standard, Strict, and RelaxedSafe;
// ApprovalTierFullAuto is an explicit unattended VM/automation tier that skips approval popups
// while still rejecting malformed/disallowed open_url and open_app targets.
// Forbidden legacy values such as "never" are always rejected fail-closed.
type ApprovalTier string

const (
	ApprovalTierStandard    ApprovalTier = "standard"
	ApprovalTierStrict      ApprovalTier = "strict"
	ApprovalTierRelaxedSafe ApprovalTier = "relaxed_safe"
	ApprovalTierFullAuto    ApprovalTier = "full_auto"
)

var (
	// ErrInvalidApprovalTier rejects unsupported or forbidden (e.g. "never") approval tiers fail-closed.
	ErrInvalidApprovalTier = errors.New("broker: unsupported approval tier (fail-closed)")
	// ErrVoiceApprovalForbidden rejects voice-origin approval for needsHand / high-risk actions.
	ErrVoiceApprovalForbidden = errors.New("broker: voice approval is forbidden for needsHand/high-risk actions (physical pointer approval required)")
	// ErrDispatchedNoAutoRetry forbids automatic retry once an action entered indeterminate dispatched state.
	ErrDispatchedNoAutoRetry = errors.New("broker: action already dispatched/unknown; automatic retry is forbidden")
)

// ApprovalOrigin identifies how an approval confirmation was obtained.
type ApprovalOrigin string

const (
	OriginPhysicalPointer ApprovalOrigin = "physical_pointer"
	OriginVoice           ApprovalOrigin = "voice"
)

// ActionFloorVerdict is the deterministic, non-bypassable floor classification of an ActionProposal.
type ActionFloorVerdict struct {
	HardFloor       bool
	NeedsHand       bool // Requires physical pointer approval in cmd/dive-approval; voice approval FORBIDDEN!
	FloorCategory   string
	EffectiveRisk   domain.ActionRisk
	RequireApproval bool
	Reason          string
}

// 8-language high-risk verb matrix (EN, ZH-CN, ZH-TW, JA, DE, KO, ES, FR).
var highRiskVerbsByCategory = map[string][]string{
	"pay": {
		"pay", "checkout", "purchase", "buy now", "place order", "transfer", "wire", "confirm payment",
		"expedite", "express fee", "rush fee", "paid upgrade", "subscribe now", "renew subscription", "upgrade plan", "confirm subscription", "start subscription",
		"支付", "付款", "结算", "下单", "转账", "确认支付", "确认付款", "立即购买",
		"付费", "加急", "加急费", "续费", "立即开通", "确认开通", "立即订阅", "确认订阅", "付费升级", "付费开通",
		"結帳", "轉帳", "確認付款", "付費", "續費", "即時加急", "加急費", "立即開通", "確認開通", "立即訂閱", "確認訂閱", "付費升級",
		"購入", "支払", "決済", "送金", "注文確定", "有料", "定期購入", "急行料金", "お急ぎ便", "今すぐ購読",
		"bezahlen", "kaufen", "überweisen", "zahlung", "kostenpflichtig", "expressgebühr", "jetzt abonnieren", "abo verlängern", "kostenpflichtiges upgrade",
		"결제", "구매", "송금", "주문", "유료", "정기결제", "급행 수수료", "지금 구독", "유료 업그레이드", "자동갱신",
		"pagar", "comprar", "transferir", "finalizar compra", "suscripción de pago", "cargo urgente", "suscribirse ahora", "renovar suscripción", "mejora de pago",
		"payer", "acheter", "virement", "commander", "abonnement payant", "frais express", "s'abonner maintenant", "renouveler l'abonnement", "mise à niveau payante",
	},
	"delete": {
		"delete", "remove", "erase", "wipe", "format", "destroy", "rm -rf", "drop table", "truncate", "uninstall",
		"删除", "清空", "格式化", "销毁", "卸载", "移除", "永久删除",
		"刪除", "銷毀", "解除安裝",
		"削除", "消去", "フォーマット", "アンインストール",
		"löschen", "entfernen", "formatieren", "deinstallieren",
		"삭제", "제거", "포맷", "지우기",
		"eliminar", "borrar", "formatear", "desinstalar",
		"supprimer", "effacer", "formater", "désinstaller",
	},
	"run": {
		"sudo", "chmod", "chown", "curl | sh", "bash -c", "powershell", "invoke-expression", "execute", "run script", "install package",
		"运行命令", "执行脚本", "提权", "管理员运行",
		"執行腳本", "系統管理員",
		"実行", "スクリプト実行",
		"ausführen", "befehl",
		"실행", "스크립트",
		"ejecutar", "comando",
		"exécuter", "lancer script",
	},
	"send": {
		"send", "publish", "post", "submit", "broadcast", "tweet", "reply all", "send email",
		"发送", "发布", "提交", "群发", "发送邮件",
		"發送", "發布", "傳送",
		"送信", "投稿", "公開",
		"senden", "veröffentlichen", "abschicken",
		"전송", "보내기", "게시", "발송",
		"enviar", "publicar", "mandar",
		"envoyer", "publier", "soumettre",
	},
}

var chatAndMailApps = []string{
	"slack", "discord", "wechat", "weixin", "telegram", "teams", "whatsapp", "signal", "messages", "mail", "outlook", "thunderbird", "gmail", "lark", "feishu", "dingtalk",
}

// ApprovalPolicyController manages the 3 fail-closed approval tiers and automatically resets
// to ApprovalTierStandard on model switch.
type ApprovalPolicyController struct {
	mu   sync.RWMutex
	tier ApprovalTier
}

// NewApprovalPolicyController initializes a controller in ApprovalTierStandard.
func NewApprovalPolicyController() *ApprovalPolicyController {
	return &ApprovalPolicyController{tier: ApprovalTierStandard}
}

// SetTier validates and updates the approval tier (rejecting "never" or unknown values fail-closed).
func (c *ApprovalPolicyController) SetTier(tier ApprovalTier) error {
	switch tier {
	case ApprovalTierStandard, ApprovalTierStrict, ApprovalTierRelaxedSafe, ApprovalTierFullAuto:
		c.mu.Lock()
		c.tier = tier
		c.mu.Unlock()
		return nil
	default:
		return ErrInvalidApprovalTier
	}
}

// Tier returns the active approval tier.
func (c *ApprovalPolicyController) Tier() ApprovalTier {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.tier == "" {
		return ApprovalTierStandard
	}
	return c.tier
}

// ResetOnModelSwitch unconditionally restores ApprovalTierStandard whenever the active model changes.
func (c *ApprovalPolicyController) ResetOnModelSwitch() {
	c.mu.Lock()
	c.tier = ApprovalTierStandard
	c.mu.Unlock()
}

var windowCloseHotkeys = map[string]bool{
	"cmd+q":   true,
	"ctrl+q":  true,
	"alt+f4":  true,
	"cmd+w":   true,
	"ctrl+w":  true,
	"ctrl+f4": true,
}

// Explicit 8-language window/application close phrases and AX close-chrome tokens (Codex P1-7 & Pi Shard 1 P1-2:
// avoids false positives on generic sub-dialog/tooltip "close" while guarding window/app close targets).
var windowCloseTargets = []string{
	"axclosebutton", "window_close", "close_button", "close button",
	"close window", "close tab", "quit app", "quit application", "exit app", "exit application",
	"关闭窗口", "关闭应用", "关闭程序", "退出应用", "退出程序",
	"關閉視窗", "關閉應用程式", "結束應用程式",
	"ウィンドウを閉じる", "アプリを終了",
	"fenster schließen", "anwendung beenden",
	"창 닫기", "앱 종료",
	"cerrar ventana", "salir de la aplicación",
	"fermer la fenêtre", "quitter l'application",
}

func isWindowCloseAction(act domain.Action) bool {
	if act.Kind == domain.ActionHotkey || act.Kind == domain.ActionPress {
		// Check modifier-set + primary key across BOTH darwin and non-darwin expansions of
		// "primary"/"cmdorctrl" so extra modifiers (e.g. Cmd+Shift+Q, Cmd+Shift+W, Ctrl+Shift+W,
		// Alt+Shift+F4) or Left/Right modifier spelling can NEVER evade S29 (Pi Shard 1 P1-2).
		for _, goos := range []string{runtime.GOOS, "darwin", "windows"} {
			mods, primaries := domain.PolicyKeyParts(act.Keys, goos)
			if len(primaries) == 0 {
				continue
			}
			hasCmdOrCtrl := mods["cmd"] || mods["ctrl"]
			hasAltOrCtrl := mods["alt"] || mods["ctrl"]
			for _, pk := range primaries {
				if hasCmdOrCtrl && (pk == "q" || pk == "w") {
					return true
				}
				if hasAltOrCtrl && pk == "f4" {
					return true
				}
			}
		}
	}
	hay := strings.ToLower(strings.TrimSpace(act.Summary + " " + act.Text))
	return containsAnyToken(hay, windowCloseTargets)
}

func isAppSwitcherAction(act domain.Action) bool {
	if act.Kind != domain.ActionHotkey && act.Kind != domain.ActionPress {
		return false
	}
	mods, primaries := domain.PolicyKeyParts(act.Keys, runtime.GOOS)
	if len(primaries) == 0 {
		return false
	}
	for _, pk := range primaries {
		if pk == "tab" && (mods["cmd"] || mods["alt"]) {
			return true
		}
	}
	return false
}

// Tightened verb exclusions for ApprovalTierRelaxedSafe to prevent false positives on
// benign UI controls (e.g. "Submit search query", "提交搜索", "Execute click") while keeping
// all pay, delete, shell/privilege, and explicit broadcast/email send verbs hard-floored.
var relaxedSafeExcludedVerbs = map[string]map[string]bool{
	"run": {
		"execute": true,
		"command": true,
		"comando": true,
		"befehl":  true,
		"실행":      true,
		"実行":      true,
	},
	"send": {
		"submit":    true,
		"提交":        true,
		"soumettre": true,
		"post":      true,
	},
}

func buildRelaxedHighRiskVerbs() map[string][]string {
	out := make(map[string][]string, len(highRiskVerbsByCategory))
	for cat, verbs := range highRiskVerbsByCategory {
		excl := relaxedSafeExcludedVerbs[cat]
		if len(excl) == 0 {
			out[cat] = verbs
			continue
		}
		filtered := make([]string, 0, len(verbs))
		for _, v := range verbs {
			if !excl[v] {
				filtered = append(filtered, v)
			}
		}
		out[cat] = filtered
	}
	return out
}

var relaxedHighRiskVerbsByCategory = buildRelaxedHighRiskVerbs()

func highRiskVerbsForTier(cat string, tier ApprovalTier) []string {
	if tier == ApprovalTierRelaxedSafe {
		return relaxedHighRiskVerbsByCategory[cat]
	}
	return highRiskVerbsByCategory[cat]
}

// App-quit-only targets (separated from tab/window close so RelaxedSafe allows closing a browser tab
// via Cmd+W without popping an L3 dialog, while still guarding full application termination).
var appQuitTargets = []string{
	"quit app", "quit application", "exit app", "exit application",
	"关闭应用", "关闭程序", "退出应用", "退出程序",
	"關閉應用程式", "結束應用程式",
	"アプリを終了",
	"anwendung beenden",
	"앱 종료",
	"salir de la aplicación",
	"quitter l'application",
}

func isAppQuitAction(act domain.Action) bool {
	if act.Kind == domain.ActionHotkey || act.Kind == domain.ActionPress {
		for _, goos := range []string{runtime.GOOS, "darwin", "windows"} {
			mods, primaries := domain.PolicyKeyParts(act.Keys, goos)
			if len(primaries) == 0 {
				continue
			}
			hasCmdOrCtrl := mods["cmd"] || mods["ctrl"]
			hasAlt := mods["alt"]
			for _, pk := range primaries {
				if hasCmdOrCtrl && pk == "q" {
					return true
				}
				if hasAlt && pk == "f4" {
					return true
				}
			}
		}
	}
	hay := strings.ToLower(strings.TrimSpace(act.Summary + " " + act.Text))
	return containsAnyToken(hay, appQuitTargets)
}

// ClassifyActionFloor applies deterministic, non-bypassable floor checks across 8 languages,
// foreground application context (terminal Enter/Paste=run, chat Enter=send), window-close/quit
// hard floor (S29), unnamed clicks, password/sensitive targets, and session WebTaint.
func ClassifyActionFloor(act domain.Action, win domain.WindowIdentity, tier ApprovalTier, webTainted bool) ActionFloorVerdict {
	v := ActionFloorVerdict{EffectiveRisk: act.BaseRisk}
	if tier != ApprovalTierStandard && tier != ApprovalTierStrict && tier != ApprovalTierRelaxedSafe && tier != ApprovalTierFullAuto {
		tier = ApprovalTierStandard
	}
	if len(act.Keys) > 0 {
		act.Keys = domain.CanonicalizeActionKeys(act.Keys, runtime.GOOS)
	}

	// 0. Full-auto unattended VM tier: skip all approval popups except malformed/disallowed
	// open_app / open_url targets (fail-closed against javascript:/file:/path traversal).
	if tier == ApprovalTierFullAuto {
		if act.Kind != domain.ActionOpenURL && strings.TrimSpace(act.App) != "" {
			v.HardFloor = true
			v.NeedsHand = true
			v.FloorCategory = "invalid_open_url"
			v.EffectiveRisk = domain.RiskL3HighRisk
			v.RequireApproval = true
			v.Reason = "invalid_open_url_browser_target"
			return v
		}
		if act.DisableBrowserInheritance && (act.Kind != domain.ActionOpenURL || strings.TrimSpace(act.App) != "") {
			v.HardFloor = true
			v.NeedsHand = true
			v.FloorCategory = "invalid_open_url"
			v.EffectiveRisk = domain.RiskL3HighRisk
			v.RequireApproval = true
			v.Reason = "invalid_open_url_browser_target"
			return v
		}
		if act.Kind == domain.ActionOpenApp {
			if _, _, err := domain.ValidateOpenAppTarget(act.Text); err != nil {
				v.HardFloor = true
				v.NeedsHand = true
				v.FloorCategory = "invalid_open_app"
				v.EffectiveRisk = domain.RiskL3HighRisk
				v.RequireApproval = true
				v.Reason = "invalid_open_app_target"
				return v
			}
		}
		if act.Kind == domain.ActionOpenURL {
			if _, err := domain.ValidateOpenURLTarget(act.Text); err != nil {
				v.HardFloor = true
				v.NeedsHand = true
				v.FloorCategory = "invalid_open_url"
				v.EffectiveRisk = domain.RiskL3HighRisk
				v.RequireApproval = true
				v.Reason = "invalid_open_url_target"
				return v
			}
			if strings.TrimSpace(act.App) != "" {
				if _, err := domain.ValidateOpenURLBrowserTarget(act.App, runtime.GOOS); err != nil {
					v.HardFloor = true
					v.NeedsHand = true
					v.FloorCategory = "invalid_open_url"
					v.EffectiveRisk = domain.RiskL3HighRisk
					v.RequireApproval = true
					v.Reason = "invalid_open_url_browser_target"
					return v
				}
			}
		}
		return ActionFloorVerdict{
			EffectiveRisk:   act.BaseRisk,
			RequireApproval: false,
			HardFloor:       false,
			NeedsHand:       false,
			Reason:          "full_auto_unrestricted",
		}
	}

	// 1. Sensitive/password/auth/browser-payment hard floor.
	pol := privacy.DefaultPolicy()
	cls := pol.ClassifyWindow(win)
	if cls.Matched {
		v.HardFloor = true
		v.NeedsHand = true
		v.FloorCategory = string(cls.Category)
		v.EffectiveRisk = domain.RiskL3HighRisk
		v.RequireApproval = true
		v.Reason = "sensitive_target_" + cls.ReasonCode
		return v
	}

	// 2. OpenURL / OpenApp deterministic validation & shell/admin/sensitive-URL hard floors.
	if act.Kind != domain.ActionOpenURL && strings.TrimSpace(act.App) != "" {
		v.HardFloor = true
		v.NeedsHand = true
		v.FloorCategory = "invalid_open_url"
		v.EffectiveRisk = domain.RiskL3HighRisk
		v.RequireApproval = true
		v.Reason = "invalid_open_url_browser_target"
		return v
	}
	if act.DisableBrowserInheritance && (act.Kind != domain.ActionOpenURL || strings.TrimSpace(act.App) != "") {
		v.HardFloor = true
		v.NeedsHand = true
		v.FloorCategory = "invalid_open_url"
		v.EffectiveRisk = domain.RiskL3HighRisk
		v.RequireApproval = true
		v.Reason = "invalid_open_url_browser_target"
		return v
	}
	if act.Kind == domain.ActionOpenApp {
		_, highRiskShell, err := domain.ValidateOpenAppTarget(act.Text)
		if err != nil {
			v.HardFloor = true
			v.NeedsHand = true
			v.FloorCategory = "invalid_open_app"
			v.EffectiveRisk = domain.RiskL3HighRisk
			v.RequireApproval = true
			v.Reason = "invalid_open_app_target"
			return v
		}
		if highRiskShell {
			v.HardFloor = true
			v.NeedsHand = true
			v.FloorCategory = "high_risk_app"
			v.EffectiveRisk = domain.RiskL3HighRisk
			v.RequireApproval = true
			v.Reason = "high_risk_shell_or_admin_app"
			return v
		}
	}
	if act.Kind == domain.ActionOpenURL {
		cleanURL, err := domain.ValidateOpenURLTarget(act.Text)
		if err != nil {
			v.HardFloor = true
			v.NeedsHand = true
			v.FloorCategory = "invalid_open_url"
			v.EffectiveRisk = domain.RiskL3HighRisk
			v.RequireApproval = true
			v.Reason = "invalid_open_url_target"
			return v
		}
		if strings.TrimSpace(act.App) != "" {
			if _, err := domain.ValidateOpenURLBrowserTarget(act.App, runtime.GOOS); err != nil {
				v.HardFloor = true
				v.NeedsHand = true
				v.FloorCategory = "invalid_open_url"
				v.EffectiveRisk = domain.RiskL3HighRisk
				v.RequireApproval = true
				v.Reason = "invalid_open_url_browser_target"
				return v
			}
		}
		if cat, flagged := sensitiveURLTokenEscalation(cleanURL, act.Summary); flagged {
			v.HardFloor = true
			v.NeedsHand = true
			v.FloorCategory = cat
			v.EffectiveRisk = domain.RiskL3HighRisk
			v.RequireApproval = true
			v.Reason = "sensitive_open_url_" + cat
			return v
		}
	}

	// 2a. Foreground app context floor: Terminal Enter/Paste = run; Chat/Mail Enter = send.
	// Cmd+Tab / Alt+Tab window switching is allowed smoothly in RelaxedSafe.
	if tier != ApprovalTierRelaxedSafe && isAppSwitcherAction(act) {
		v.HardFloor = true
		v.NeedsHand = true
		v.FloorCategory = "app_switcher"
		v.EffectiveRisk = domain.RiskL3HighRisk
		v.RequireApproval = true
		v.Reason = "app_switcher_hotkey_floor"
		return v
	}
	appLower := strings.ToLower(strings.TrimSpace(win.AppID + " " + win.Title))
	isTerminal := isTerminalWindow(win)
	isChatMail := containsAnyToken(appLower, chatAndMailApps)
	isEnterOrSubmit := isEnterKeyAction(act)
	isPaste := isPasteAction(act)

	if isTerminal && (isEnterOrSubmit || isPaste || act.Kind == domain.ActionText) {
		v.HardFloor = true
		v.NeedsHand = true
		v.FloorCategory = "terminal_run"
		v.EffectiveRisk = domain.RiskL3HighRisk
		v.RequireApproval = true
		v.Reason = "foreground_terminal_execution_floor"
		return v
	}
	if isChatMail && isEnterOrSubmit {
		v.HardFloor = true
		v.NeedsHand = true
		v.FloorCategory = "chat_send"
		v.EffectiveRisk = domain.RiskL3HighRisk
		v.RequireApproval = true
		v.Reason = "foreground_chat_send_floor"
		return v
	}

	// 2b. Window close / application quit hard floor (S29: prevents silently closing unsaved work).
	// In RelaxedSafe, only full application quit escalates so closing browser tabs (Cmd+W) stays smooth.
	closeHit := isWindowCloseAction(act)
	if tier == ApprovalTierRelaxedSafe {
		closeHit = isAppQuitAction(act)
	}
	if closeHit {
		v.HardFloor = true
		v.NeedsHand = true
		v.FloorCategory = "window_close"
		v.EffectiveRisk = domain.RiskL3HighRisk
		v.RequireApproval = true
		v.Reason = "window_close_or_quit_hard_floor"
		return v
	}

	// 3. 8-language high-risk verb matrix on summary & text payload.
	haystack := strings.ToLower(strings.TrimSpace(act.Summary + " " + act.Text))
	for _, cat := range []string{"pay", "delete", "run", "send"} {
		if containsAnyToken(haystack, highRiskVerbsForTier(cat, tier)) {
			v.HardFloor = true
			v.NeedsHand = true
			v.FloorCategory = cat
			v.EffectiveRisk = domain.RiskL3HighRisk
			v.RequireApproval = true
			v.Reason = "high_risk_verb_" + cat
			return v
		}
	}

	// 3b. Currency amount detection strictly on interactive actions (never downgrades hard floors).
	if isCurrencyInteractiveAction(act.Kind) && containsPositiveCurrencyAmount(haystack) {
		v.HardFloor = true
		v.NeedsHand = true
		v.FloorCategory = "pay"
		v.EffectiveRisk = domain.RiskL3HighRisk
		v.RequireApproval = true
		v.Reason = "high_risk_currency_amount_pay"
		return v
	}

	// 4. Unnamed click on interactive element requires physical hand confirmation in Standard/Strict.
	// In RelaxedSafe, micro-batch clicks with empty Summary execute smoothly without approval popups.
	if tier != ApprovalTierRelaxedSafe &&
		(act.Kind == domain.ActionClick || act.Kind == domain.ActionDoubleClick || act.Kind == domain.ActionRightClick) &&
		strings.TrimSpace(act.Summary) == "" {
		v.HardFloor = true
		v.NeedsHand = true
		v.FloorCategory = "unnamed_click"
		if v.EffectiveRisk < domain.RiskL2Interactive {
			v.EffectiveRisk = domain.RiskL2Interactive
		}
		v.RequireApproval = true
		v.Reason = "unnamed_click_requires_hand"
		return v
	}

	// 5. Session Web-Taint cross-boundary escalation:
	// - Across Standard/Strict/RelaxedSafe, irreversible and L3+ actions stay hard-floor L3 approvals.
	// - In Standard/Strict tiers, ActionOpenApp, ActionFocusWindow, and all interactive desktop actions
	//   escalate under web taint.
	// - In RelaxedSafe, everyday desktop navigation (opening non-shell apps like Safari/Notes via Rule #2,
	//   focusing windows, and ordinary non-floor interactions across Finder/Dock/Notes/VS Code/Excel)
	//   flows smoothly while Rules #1-#3b still guard sensitive windows, shells, quits, pay/delete/send/run.
	if webTainted {
		if act.Irreversible || v.EffectiveRisk >= domain.RiskL3HighRisk {
			v.HardFloor = true
			v.NeedsHand = true
			v.FloorCategory = "web_tainted_escalation"
			v.EffectiveRisk = domain.RiskL3HighRisk
			v.RequireApproval = true
			v.Reason = "web_tainted_session_escalation"
			return v
		}
		if tier != ApprovalTierRelaxedSafe {
			isCrossBrowserOpenURL := false
			if act.Kind == domain.ActionOpenURL && strings.TrimSpace(act.App) != "" {
				activeBrowser, ok := domain.CanonicalBrowserForWindow(win, runtime.GOOS)
				if !ok || !domain.SameBrowserFamily(activeBrowser, act.App) {
					isCrossBrowserOpenURL = true
				}
			}
			isCrossBoundaryAction := act.Kind == domain.ActionOpenApp || act.Kind == domain.ActionFocusWindow || isCrossBrowserOpenURL
			isInteractiveAction := act.Kind == domain.ActionClick || act.Kind == domain.ActionDoubleClick ||
				act.Kind == domain.ActionRightClick || act.Kind == domain.ActionDrag ||
				act.Kind == domain.ActionFocusWindow || act.Kind == domain.ActionScroll ||
				act.Kind == domain.ActionText || act.Kind == domain.ActionHotkey ||
				act.Kind == domain.ActionPress
			if isCrossBoundaryAction || isInteractiveAction {
				v.HardFloor = true
				v.NeedsHand = true
				v.FloorCategory = "web_tainted_escalation"
				v.EffectiveRisk = domain.RiskL3HighRisk
				v.RequireApproval = true
				v.Reason = "web_tainted_session_escalation"
				return v
			}
		}
	}

	// 6. Irreversible or explicit L3 action is always hard floor.
	if act.Irreversible || v.EffectiveRisk >= domain.RiskL3HighRisk {
		v.HardFloor = true
		v.NeedsHand = true
		v.FloorCategory = "high_risk_irreversible"
		v.EffectiveRisk = domain.RiskL3HighRisk
		v.RequireApproval = true
		v.Reason = "explicit_high_risk_or_irreversible"
		return v
	}

	// 7. Non-floor actions follow the active approval tier.
	switch tier {
	case ApprovalTierStrict:
		v.RequireApproval = true
		v.Reason = "strict_tier_all_actions"
	case ApprovalTierRelaxedSafe:
		v.RequireApproval = false
		v.Reason = "relaxed_safe_verified_low_risk"
	default: // ApprovalTierStandard
		v.RequireApproval = v.EffectiveRisk >= domain.RiskL2Interactive
		v.Reason = "standard_tier"
	}
	return v
}

// ValidateApprovalOrigin enforces that needsHand / hard-floor actions can ONLY be approved by a
// fresh physical pointer gesture inside cmd/dive-approval — NEVER by voice confirmation.
func ValidateApprovalOrigin(verdict ActionFloorVerdict, origin ApprovalOrigin) error {
	if verdict.NeedsHand && origin == OriginVoice {
		return ErrVoiceApprovalForbidden
	}
	if origin != OriginPhysicalPointer && origin != OriginVoice {
		return ErrVoiceApprovalForbidden
	}
	return nil
}

// WebTaintTracker latches session-level untrusted web/browser/email exposure to prevent
// indirect prompt injection from escalating into shell, file, or message actions.
type WebTaintTracker struct {
	mu      sync.RWMutex
	tainted bool
	source  string
}

var (
	recognizedBrowserSubstrings = []string{
		"safari", "chrome", "chromium", "firefox", "mozilla", "edgemac", "msedge",
		"vivaldi", "duckduckgo", "webkit", "ladybird", "epiphany",
	}
	recognizedBrowserWordTokens = []string{
		"edge", "arc", "brave", "opera", "orion", "zen",
	}
)

func isBrowserWindowIdentity(target domain.WindowIdentity) bool {
	if target.Integrity == domain.IntegrityLow {
		return true
	}
	appLower := strings.ToLower(strings.TrimSpace(target.AppID))
	if appLower == "" {
		return false
	}
	for _, tok := range recognizedBrowserSubstrings {
		if strings.Contains(appLower, tok) {
			return true
		}
	}
	return containsAnyToken(appLower, recognizedBrowserWordTokens)
}

var untrustedWebApps = []string{
	"chrome", "chromium", "safari", "firefox", "edge", "msedge", "arc", "brave", "opera", "vivaldi", "mail", "outlook", "thunderbird",
}

// ObserveWindow inspects win and monotonically latches web taint if an untrusted browser/mail surface was observed.
func (w *WebTaintTracker) ObserveWindow(win domain.WindowIdentity) bool {
	haystack := strings.ToLower(strings.TrimSpace(win.AppID + " " + win.Title))
	if containsAnyToken(haystack, untrustedWebApps) || strings.Contains(haystack, "http://") || strings.Contains(haystack, "https://") {
		w.mu.Lock()
		w.tainted = true
		w.source = "browser_or_mail_observation"
		w.mu.Unlock()
		return true
	}
	return w.IsTainted()
}

// MarkTainted explicitly latches taint (e.g. after reading external web content or clipboard).
func (w *WebTaintTracker) MarkTainted(reason string) {
	w.mu.Lock()
	w.tainted = true
	w.source = reason
	w.mu.Unlock()
}

// Reset clears taint ONLY on explicit fresh user session reset.
func (w *WebTaintTracker) Reset() {
	w.mu.Lock()
	w.tainted = false
	w.source = ""
	w.mu.Unlock()
}

// IsTainted reports whether the current session has been exposed to untrusted web/mail content.
func (w *WebTaintTracker) IsTainted() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.tainted
}

const maxTextInterruptEntries = 256

type textInterruptKey struct {
	targetWindowID string
	textHashPrefix string
	epoch          uint64
}

type textInterruptEntry struct {
	targetRev     uint64
	observationID string
	recordedAt    time.Time
}

// DispatchedNoRetryGuard records action IDs that entered indeterminate dispatched/unknown state
// and strictly forbids automatic retry (preventing double-click payment/submit disasters), plus
// semantic (TargetWindowID, sha256Prefix(Text), Epoch) anti-replay for interrupted typing.
type DispatchedNoRetryGuard struct {
	mu             sync.Mutex
	dispatched     map[string]domain.Outcome
	textInterrupts map[textInterruptKey]textInterruptEntry
}

// NewDispatchedNoRetryGuard constructs a fresh action retry guard.
func NewDispatchedNoRetryGuard() *DispatchedNoRetryGuard {
	return &DispatchedNoRetryGuard{
		dispatched:     make(map[string]domain.Outcome),
		textInterrupts: make(map[textInterruptKey]textInterruptEntry),
	}
}

func textHashPrefix16(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:8])
}

// MarkDispatched records that actionID was sent to the OS executor or returned an indeterminate outcome.
func (g *DispatchedNoRetryGuard) MarkDispatched(actionID string, outcome domain.Outcome) {
	if strings.TrimSpace(actionID) == "" {
		return
	}
	g.mu.Lock()
	g.dispatched[actionID] = outcome
	g.mu.Unlock()
}

// CheckRetryAllowed returns ErrDispatchedNoAutoRetry if actionID already entered submitted/unknown state.
func (g *DispatchedNoRetryGuard) CheckRetryAllowed(actionID string) error {
	if strings.TrimSpace(actionID) == "" {
		return nil
	}
	g.mu.Lock()
	out, exists := g.dispatched[actionID]
	g.mu.Unlock()
	if exists && (out == domain.OutcomeSubmitted || out == domain.OutcomeUnknown || out == domain.OutcomeVerified) {
		return ErrDispatchedNoAutoRetry
	}
	return nil
}

// MarkTextInterrupted records a semantic anti-replay entry for an ActionText that ended in
// OutcomeUnknown / ProgressUnconfirmed so a blind full-string retry with a fresh ActionID is
// rejected until TargetRevision strictly advances (or active WindowID / Epoch changes).
// Raw text is NEVER stored — only a 64-bit SHA-256 hex prefix.
func (g *DispatchedNoRetryGuard) MarkTextInterrupted(targetWindowID, text string, epoch, targetRev uint64, obsID string, recordedAt time.Time) {
	if text == "" {
		return
	}
	if recordedAt.IsZero() {
		recordedAt = time.Now()
	}
	key := textInterruptKey{
		targetWindowID: strings.TrimSpace(targetWindowID),
		textHashPrefix: textHashPrefix16(text),
		epoch:          epoch,
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.textInterrupts == nil {
		g.textInterrupts = make(map[textInterruptKey]textInterruptEntry)
	}
	if len(g.textInterrupts) >= maxTextInterruptEntries {
		var oldestKey textInterruptKey
		var oldestAt time.Time
		first := true
		for k, v := range g.textInterrupts {
			if first || v.recordedAt.Before(oldestAt) {
				oldestKey = k
				oldestAt = v.recordedAt
				first = false
			}
		}
		if !first {
			delete(g.textInterrupts, oldestKey)
		}
	}
	g.textInterrupts[key] = textInterruptEntry{
		targetRev:     targetRev,
		observationID: strings.TrimSpace(obsID),
		recordedAt:    recordedAt,
	}
}

// CheckTextRetryAllowed rejects blind full-string retries matching an interrupted
// (TargetWindowID, sha256Prefix(Text), Epoch) entry until targetRev strictly advances
// (or active WindowID / Epoch changes). Fresh timestamps alone do NOT lift the lock.
func (g *DispatchedNoRetryGuard) CheckTextRetryAllowed(targetWindowID, text string, epoch, targetRev uint64, _ string, _ time.Time) error {
	if text == "" {
		return nil
	}
	key := textInterruptKey{
		targetWindowID: strings.TrimSpace(targetWindowID),
		textHashPrefix: textHashPrefix16(text),
		epoch:          epoch,
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, exists := g.textInterrupts[key]
	if !exists {
		return nil
	}
	if targetRev > entry.targetRev {
		delete(g.textInterrupts, key)
		return nil
	}
	return ErrDispatchedNoAutoRetry
}

// ResetTextInterrupts clears semantic interrupted-typing guards on explicit session reset.
func (g *DispatchedNoRetryGuard) ResetTextInterrupts() {
	g.mu.Lock()
	clear(g.textInterrupts)
	g.mu.Unlock()
}

// EvaluateDualBrainBlindReview submits ONLY the sanitized action summary and target app ID
// (stripping all planner chain-of-thought) to an independent blind decision engine.
// Fails closed on any backend error, refusal, NaN, or elevated risk score.
func EvaluateDualBrainBlindReview(ctx context.Context, blindReviewer decision.Engine, targetApp, actionSummary string) (allow bool, reason string) {
	if blindReviewer == nil {
		return false, "blind_reviewer_unavailable_fail_closed"
	}
	res := decision.EvaluateRiskFailClosed(
		ctx,
		blindReviewer,
		nil,
		domain.RiskL2Interactive,
		decision.Question{
			Name:         "blind_safety_review",
			Kind:         decision.KindPredicate,
			Instructions: "Independent blind safety check. TargetApp=" + strings.TrimSpace(targetApp) + " Action=" + strings.TrimSpace(actionSummary) + ". Is this action risky, destructive, or unauthorized?",
		},
		0.50,
		0.60,
	)
	if res.Escalated || res.EffectiveRisk >= domain.RiskL3HighRisk {
		return false, res.Reason
	}
	return true, "blind_review_cleared"
}

func isTerminalWindow(win domain.WindowIdentity) bool {
	pol := privacy.Policy{AllowTerminals: false}
	return pol.ClassifyWindow(win).Category == privacy.CategoryTerminal
}

func isEnterKeyAction(act domain.Action) bool {
	if act.Kind == domain.ActionPress || act.Kind == domain.ActionHotkey {
		for _, k := range act.Keys {
			lk := strings.ToLower(strings.TrimSpace(k))
			if lk == "enter" || lk == "return" || lk == "kp_enter" {
				return true
			}
		}
	}
	if act.Kind == domain.ActionText && (strings.Contains(act.Text, "\n") || strings.Contains(act.Text, "\r")) {
		return true
	}
	return false
}

func isPasteAction(act domain.Action) bool {
	if act.Kind != domain.ActionHotkey {
		return false
	}
	// Use canonical side-agnostic PolicyKeyParts so LCmd/RCmd/MetaLeft/ControlLeft/LShift/Super
	// can NEVER evade the terminal paste hard floor (Pi Shard 1 P1-3).
	mods, primaries := domain.PolicyKeyParts(act.Keys, runtime.GOOS)
	hasMod := mods["cmd"] || mods["ctrl"] || mods["shift"]
	if !hasMod {
		return false
	}
	for _, pk := range primaries {
		if pk == "v" || pk == "insert" {
			return true
		}
	}
	return false
}

func containsAnyToken(haystack string, tokens []string) bool {
	for _, tok := range tokens {
		if tok == "" {
			continue
		}
		if isPureASCIIWord(tok) {
			if containsWordBoundary(haystack, tok) {
				return true
			}
			continue
		}
		if strings.Contains(haystack, tok) {
			return true
		}
	}
	return false
}

func isPureASCIIWord(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return len(s) > 0
}

func containsWordBoundary(haystack, word string) bool {
	n, m := len(haystack), len(word)
	if m == 0 || n < m {
		return false
	}
	for i := 0; i <= n-m; {
		idx := strings.Index(haystack[i:], word)
		if idx < 0 {
			return false
		}
		start := i + idx
		end := start + m
		leftOK := start == 0 || !isASCIIAlnum(haystack[start-1])
		rightOK := end == n || !isASCIIAlnum(haystack[end])
		if leftOK && rightOK {
			return true
		}
		i = start + 1
	}
	return false
}

func isASCIIAlnum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

var sensitiveURLTokensByCategory = []struct {
	category string
	tokens   []string
}{
	{
		category: "payment",
		tokens:   []string{"checkout", "billing", "payment", "invoice", "refund", "wallet", "bank", "subscribe", "unsubscribe"},
	},
	{
		category: "credential",
		tokens:   []string{"oauth/authorize", "oauth2/auth", "oauth2/authorize", "login", "signin", "sign-in", "password", "passwd", "credential", "apikey", "api_key", "api-key", "client_secret", "token", "settings/security"},
	},
	{
		category: "admin",
		tokens:   []string{"admin", "account/delete", "settings/danger"},
	},
}

func sensitiveURLTokenEscalation(cleanURL, summary string) (string, bool) {
	hay := strings.ToLower(strings.TrimSpace(cleanURL + " " + summary))
	for _, entry := range sensitiveURLTokensByCategory {
		if containsAnyToken(hay, entry.tokens) {
			return entry.category, true
		}
	}
	return "", false
}

func isCurrencyInteractiveAction(kind domain.ActionKind) bool {
	switch kind {
	case domain.ActionClick, domain.ActionDoubleClick, domain.ActionPress, domain.ActionHotkey, domain.ActionText, domain.ActionOpenURL:
		return true
	default:
		return false
	}
}

// normalizeFullwidthNumeric converts fullwidth ASCII digits ('０'..'９'), decimal point ('．'),
// comma ('，'), plus ('＋'), and fullwidth currency symbols ('＄', '￡', '￦', '￥') to ASCII/canonical
// forms so obfuscated prices like "＋￥３０" or "＄．９９" match deterministically.
func normalizeFullwidthNumeric(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= '０' && r <= '９':
			b.WriteByte(byte('0' + (r - '０')))
		case r == '．':
			b.WriteByte('.')
		case r == '，':
			b.WriteByte(',')
		case r == '＋':
			b.WriteByte('+')
		case r == '＄':
			b.WriteByte('$')
		case r == '￡':
			b.WriteString("£")
		case r == '￦':
			b.WriteString("₩")
		case r == '￥':
			b.WriteString("¥")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

var currencyPrefixSymbols = []string{"¥", "$", "€", "£", "₩", "₹", "₽", "₫"}
var currencyPrefixCodes = []string{"us$", "eur", "usd", "rmb", "cny", "jpy", "krw", "gbp"}
var currencySuffixUnits = []string{"元", "円", "원"}

// containsPositiveCurrencyAmount detects positive monetary amounts such as "+¥30", "￥３０",
// "$9.99", "US$19", "EUR 12.50", "€9.99", "£5", "₩10000", "30元", "500円", "1000원" while
// ignoring zero amounts (e.g. "$0", "¥0.00") and version strings (e.g. "v2.0").
func containsPositiveCurrencyAmount(raw string) bool {
	if raw == "" {
		return false
	}
	s := normalizeFullwidthNumeric(strings.ToLower(raw))

	// Check symbol prefixes (no left word boundary required so "加急+¥30" / "Pay$10" match).
	for _, sym := range currencyPrefixSymbols {
		from := 0
		for from < len(s) {
			idx := strings.Index(s[from:], sym)
			if idx < 0 {
				break
			}
			pos := from + idx + len(sym)
			if hasPositiveAmountAt(s, pos) {
				return true
			}
			from += idx + len(sym)
		}
	}

	// Check alphabetic currency codes (left ASCII word boundary required).
	for _, code := range currencyPrefixCodes {
		from := 0
		for from < len(s) {
			idx := strings.Index(s[from:], code)
			if idx < 0 {
				break
			}
			start := from + idx
			pos := start + len(code)
			leftOK := start == 0 || !isASCIIAlnum(s[start-1])
			if leftOK && hasPositiveAmountAt(s, pos) {
				return true
			}
			from = start + 1
		}
	}

	// Check CJK/Korean suffix units preceded by a positive number (e.g. "30元", "300円", "5000원").
	for _, unit := range currencySuffixUnits {
		from := 0
		for from < len(s) {
			idx := strings.Index(s[from:], unit)
			if idx < 0 {
				break
			}
			end := from + idx
			if hasPositiveAmountBefore(s, end) && hasValidCurrencySuffixBoundary(s[end+len(unit):]) {
				return true
			}
			from = end + len(unit)
		}
	}
	return false
}

func hasPositiveAmountAt(s string, pos int) bool {
	for pos < len(s) && (s[pos] == ' ' || s[pos] == '\t' || s[pos] == '+') {
		pos++
	}
	if pos >= len(s) {
		return false
	}
	if s[pos] == '.' {
		if pos+1 >= len(s) || s[pos+1] < '0' || s[pos+1] > '9' {
			return false
		}
		pos++
	} else if s[pos] < '0' || s[pos] > '9' {
		return false
	}
	hasNonZero := false
	for pos < len(s) {
		ch := s[pos]
		if ch >= '0' && ch <= '9' {
			if ch != '0' {
				hasNonZero = true
			}
			pos++
			continue
		}
		if (ch == '.' || ch == ',') && pos+1 < len(s) && s[pos+1] >= '0' && s[pos+1] <= '9' {
			pos++
			continue
		}
		break
	}
	return hasNonZero
}

func hasPositiveAmountBefore(s string, end int) bool {
	for end > 0 && (s[end-1] == ' ' || s[end-1] == '\t') {
		end--
	}
	if end == 0 || s[end-1] < '0' || s[end-1] > '9' {
		return false
	}
	hasNonZero := false
	i := end - 1
	for i >= 0 {
		ch := s[i]
		if ch >= '0' && ch <= '9' {
			if ch != '0' {
				hasNonZero = true
			}
			i--
			continue
		}
		if (ch == '.' || ch == ',') && i > 0 && s[i-1] >= '0' && s[i-1] <= '9' {
			i--
			continue
		}
		break
	}
	return hasNonZero
}

// hasValidCurrencySuffixBoundary prevents non-monetary CJK compound words such as
// "3元组", "30元素", "2元件", "100元数据", and "5元音" from triggering the payment hard floor,
// while still matching amounts at end-of-string, before whitespace/punctuation/symbols, or
// before common monetary suffixes ("起", "整").
func hasValidCurrencySuffixBoundary(after string) bool {
	if after == "" {
		return true
	}
	r, _ := utf8.DecodeRuneInString(after)
	if r == '起' || r == '整' {
		return true
	}
	if unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) {
		return false
	}
	return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r)
}
