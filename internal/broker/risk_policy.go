package broker

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync"

	"github.com/web-casa/divemakeup/internal/decision"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/privacy"
)

// ApprovalTier governs which non-floor desktop actions prompt the isolated approval dialog.
// Per Pi P0-1 security architecture, there is NO "never" bypass tier: hard-floor security boundaries
// (S01-S28, password managers, auth screens, terminals, pay/delete/run/send, needsHand, web-taint)
// are non-disableable code constants across EVERY tier.
type ApprovalTier string

const (
	ApprovalTierStandard    ApprovalTier = "standard"
	ApprovalTierStrict      ApprovalTier = "strict"
	ApprovalTierRelaxedSafe ApprovalTier = "relaxed_safe"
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
		"支付", "付款", "结算", "下单", "转账", "确认支付", "立即购买",
		"結帳", "轉帳", "確認付款",
		"購入", "支払", "決済", "送金", "注文確定",
		"bezahlen", "kaufen", "überweisen", "zahlung",
		"결제", "구매", "송금", "주문",
		"pagar", "comprar", "transferir", "finalizar compra",
		"payer", "acheter", "virement", "commander",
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
	case ApprovalTierStandard, ApprovalTierStrict, ApprovalTierRelaxedSafe:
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

// ClassifyActionFloor applies deterministic, non-bypassable floor checks across 8 languages,
// foreground application context (terminal Enter/Paste=run, chat Enter=send), window-close/quit
// hard floor (S29), unnamed clicks, password/sensitive targets, and session WebTaint.
func ClassifyActionFloor(act domain.Action, win domain.WindowIdentity, tier ApprovalTier, webTainted bool) ActionFloorVerdict {
	v := ActionFloorVerdict{EffectiveRisk: act.BaseRisk}
	if tier != ApprovalTierStandard && tier != ApprovalTierStrict && tier != ApprovalTierRelaxedSafe {
		tier = ApprovalTierStandard
	}
	if len(act.Keys) > 0 {
		act.Keys = domain.CanonicalizeActionKeys(act.Keys, runtime.GOOS)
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

	// 2. Foreground app context floor: Terminal Enter/Paste = run; Chat/Mail Enter = send.
	if isAppSwitcherAction(act) {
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
	if isWindowCloseAction(act) {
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
		if containsAnyToken(haystack, highRiskVerbsByCategory[cat]) {
			v.HardFloor = true
			v.NeedsHand = true
			v.FloorCategory = cat
			v.EffectiveRisk = domain.RiskL3HighRisk
			v.RequireApproval = true
			v.Reason = "high_risk_verb_" + cat
			return v
		}
	}

	// 4. Unnamed click on interactive element requires physical hand confirmation.
	if (act.Kind == domain.ActionClick || act.Kind == domain.ActionDoubleClick || act.Kind == domain.ActionRightClick) && strings.TrimSpace(act.Summary) == "" {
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

	// 5. Session Web-Taint escalates ALL interactive desktop actions (clicks, drags, focus, scroll,
	// text, hotkeys, presses, irreversible) to mandatory approval so relaxed_safe cannot be abused (Pi P1-4).
	if webTainted && (act.Kind == domain.ActionClick || act.Kind == domain.ActionDoubleClick ||
		act.Kind == domain.ActionRightClick || act.Kind == domain.ActionDrag ||
		act.Kind == domain.ActionFocusWindow || act.Kind == domain.ActionScroll ||
		act.Kind == domain.ActionText || act.Kind == domain.ActionHotkey ||
		act.Kind == domain.ActionPress || act.Irreversible) {
		v.HardFloor = true
		v.NeedsHand = true
		v.FloorCategory = "web_tainted_escalation"
		v.EffectiveRisk = domain.RiskL3HighRisk
		v.RequireApproval = true
		v.Reason = "web_tainted_session_escalation"
		return v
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

// DispatchedNoRetryGuard records action IDs that entered indeterminate dispatched/unknown state
// and strictly forbids automatic retry (preventing double-click payment/submit disasters).
type DispatchedNoRetryGuard struct {
	mu         sync.Mutex
	dispatched map[string]domain.Outcome
}

// NewDispatchedNoRetryGuard constructs a fresh action retry guard.
func NewDispatchedNoRetryGuard() *DispatchedNoRetryGuard {
	return &DispatchedNoRetryGuard{dispatched: make(map[string]domain.Outcome)}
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
