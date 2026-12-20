package privacy

import (
	"strings"
	"unicode"

	"github.com/web-casa/divemakeup/internal/domain"
)

// SensitiveCategory classifies why a window is blocked or masked without revealing raw window titles.
type SensitiveCategory string

const (
	CategoryNone               SensitiveCategory = ""
	CategoryPasswordManager    SensitiveCategory = "password_manager"
	CategorySystemAuthAndLock  SensitiveCategory = "system_auth_lock"
	CategoryTerminal           SensitiveCategory = "terminal"
	CategoryBrowserAuthPayment SensitiveCategory = "browser_auth_payment"
	CategoryCustomKeyword      SensitiveCategory = "custom_keyword"
)

// SensitiveClassification is a redacted, structured classification result safe for telemetry and UI banners.
type SensitiveClassification struct {
	Matched    bool
	Category   SensitiveCategory
	HardFloor  bool // True when category is non-disableable (password manager / OS auth / SecureInput).
	ReasonCode string
}

// Hard-floor password manager substrings (non-disableable in M1/M1.5).
var passwordManagerKeywords = []string{
	"1password",
	"bitwarden",
	"keepass",
	"keepassxc",
	"lastpass",
	"dashlane",
	"nordpass",
	"proton pass",
	"enpass",
	"keychain access",
	"keychain",
	"apple passwords",
	"com.apple.passwords",
	"credential",
	"passkey",
}

// Exact macOS CGWindowOwnerName / executable basenames for hard-floor password managers.
var passwordManagerExactApps = map[string]struct{}{
	"passwords":       {}, // macOS 15+ Apple Passwords CGWindowOwnerName
	"passwords.app":   {},
	"keychain access": {},
	"1password":       {},
	"bitwarden":       {},
	"keepassxc":       {},
	"proton pass":     {},
	"dashlane":        {},
	"lastpass":        {},
	"nordpass":        {},
	"enpass":          {},
}

// Layer (a): Hard-floor OS authentication, lock-screen, and UAC elevation identifiers (non-disableable).
var systemAuthAndLockKeywords = []string{
	"securityagent",
	"localauthentication",
	"useraccountcontrol",
	"user account control",
	"consent.exe",
	"logonui",
	"lockapp",
	"loginwindow",
	"screensaverengine",
	"credentialui",
	"com.apple.security",
}

// Layer (a-app): Dedicated Polkit authentication agent binaries matched strictly against AppID
// (never against window titles, so browser tabs discussing "polkit" never false-positive).
var polkitAgentAppTokens = []string{
	"polkit-gnome-authentication-agent",
	"polkit-kde-authentication-agent",
	"polkit-mate-authentication-agent",
	"lxpolkit",
	"xfce-polkit",
	"kde-polkit",
	"hyprpolkitagent",
	"polkit-agent-helper",
}

// Layer (b): Exact localized 8-language UAC / OS privilege elevation dialog titles.
// Deliberately avoids broad generic words like "polkit", "autenticación", "authentifizierung",
// or "Windows 安全中心" as unconditional global substrings.
var systemElevationTitlePhrases = []string{
	"用户帐户控制",
	"用户账户控制",
	"使用者帳戶控制",
	"ユーザー アカウント制御",
	"ユーザーアカウント制御",
	"benutzerkontensteuerung",
	"contrôle de compte d'utilisateur",
	"contrôle de compte d’utilisateur",
	"control de cuentas de usuario",
	"사용자 계정 컨트롤",
}

// Layer (c): Generic localized Polkit / macOS authentication dialog titles.
// Matched ONLY when the owning AppID is a known system auth/Polkit process or empty/unknown.
var genericAuthDialogTitlePhrases = []string{
	"authentication required",
	"administrator privileges required",
	"enter your password to allow",
	"需要身份验证",
	"需要验证身份",
	"需要管理员权限",
	"请输入密码以允许",
	"需要身分驗證",
	"需要身份驗證",
	"需要系統管理員權限",
	"請輸入密碼以允許",
	"認証が必要",
	"管理者権限が必要",
	"許可するにはパスワードを入力",
	"authentifizierung erforderlich",
	"administratorrechte erforderlich",
	"authentification requise",
	"droits d'administrateur requis",
	"droits d’administrateur requis",
	"se requiere autenticación",
	"se requieren privilegios de administrador",
	"인증 필요",
	"관리자 권한 필요",
	"암호를 입력",
}

// Major browser AppID tokens used to prevent Layer (c) false positives on web articles
// (e.g. Chrome/Safari/Firefox reading "Authentifizierung – Wikipedia" or "Authentication Required - Docs").
var majorBrowserAppTokens = []string{
	"chrome",
	"chromium",
	"safari",
	"firefox",
	"msedge",
	"microsoft edge",
	"com.microsoft.edgemac",
	"edge",
	"company.thebrowser.browser",
	"brave",
	"opera",
	"vivaldi",
	"zen browser",
}

var systemAuthDialogAppTokens = []string{
	"polkit",
	"lxpolkit",
	"xfce-polkit",
	"kde-polkit",
	"gnome-shell",
	"securityagent",
	"osascript",
	"consent",
	"credential",
	"authorizationhost",
}

func isSystemAuthDialogApp(appLower string) bool {
	if appLower == "" {
		return true
	}
	if isMajorBrowserApp(appLower) {
		return false
	}
	return containsAnyKeyword(appLower, systemAuthDialogAppTokens)
}

func normalizeElevationTitle(title string) string {
	s := strings.ToLower(strings.ReplaceAll(title, "’", "'"))
	return strings.Join(strings.Fields(s), " ")
}

func matchesSystemElevationTitle(appLower, title string) bool {
	if isMajorBrowserApp(appLower) {
		return false
	}
	titleNorm := normalizeElevationTitle(title)
	if titleNorm == "" {
		return false
	}
	for _, phrase := range systemElevationTitlePhrases {
		p := strings.ReplaceAll(phrase, "’", "'")
		if titleNorm == p ||
			strings.HasPrefix(titleNorm, p+":") ||
			strings.HasPrefix(titleNorm, p+"：") {
			return true
		}
	}
	return false
}

func isPolkitAgentApp(appLower string) bool {
	if appLower == "" {
		return false
	}
	return containsAnyKeyword(appLower, polkitAgentAppTokens)
}

func isMajorBrowserApp(appLower string) bool {
	if appLower == "" {
		return false
	}
	if appLower == "arc" || appLower == "zen" {
		return true
	}
	for _, tok := range majorBrowserAppTokens {
		if tok == "edge" || tok == "opera" || tok == "brave" || tok == "safari" || tok == "chrome" || tok == "firefox" || tok == "vivaldi" || tok == "chromium" {
			if containsWord(appLower, tok) {
				return true
			}
			continue
		}
		if strings.Contains(appLower, tok) {
			return true
		}
	}
	return false
}

// Default-protected terminal emulators & shells (user may explicitly opt out via AllowTerminals).
var terminalAppKeywords = []string{
	"com.apple.terminal",
	"terminal.app",
	"iterm2",
	"com.googlecode.iterm2",
	"dev.warp.warp",
	"wezterm",
	"ghostty",
	"net.kovidgoyal.kitty",
	"alacritty",
	"windowsterminal",
	"wt.exe",
	"powershell",
	"pwsh.exe",
	"cmd.exe",
}

// Browser login, banking, 2FA/OTP, and checkout/payment window title signals.
var browserAuthPaymentKeywords = []string{
	"sign in", "log in", "login", "two-factor", "2fa", "verification code", "one-time password", "otp",
	"checkout", "billing", "credit card", "payment method", "online banking", "paypal", "stripe checkout",
	"oauth", "authorize application", "security verification",
	"登录", "登陆", "收银台", "支付确认", "验证码", "银行卡", "信用卡", "安全验证",
}

// Exact macOS CGWindowOwnerName / executable basenames for terminal apps (avoids false positives
// on browser tabs mentioning "warp" or "kitty" in titles while accurately catching darwin AppIDs).
var terminalExactApps = map[string]struct{}{
	"terminal":        {},
	"iterm2":          {},
	"warp":            {},
	"kitty":           {},
	"wezterm":         {},
	"wezterm-gui":     {},
	"ghostty":         {},
	"alacritty":       {},
	"windowsterminal": {},
	"powershell":      {},
	"pwsh":            {},
	"cmd":             {},
}

// ClassifyWindow evaluates win against Dive Makeup's tiered privacy rules:
//  1. Hard floors (SecureInput, SensitiveApp flag, password managers, OS auth/lock/UAC) ALWAYS match.
//  2. Terminal emulators match by default unless p.AllowTerminals is explicitly true.
//  3. Caller-supplied extra SensitiveKeywords match as CategoryCustomKeyword.
//
// Returned ReasonCode contains only fixed category tokens — never raw window titles or app paths.
func (p Policy) ClassifyWindow(win domain.WindowIdentity) SensitiveClassification {
	if win.IsSecureInput {
		return SensitiveClassification{
			Matched:    true,
			Category:   CategorySystemAuthAndLock,
			HardFloor:  true,
			ReasonCode: "secure_input_active",
		}
	}
	if win.SensitiveApp {
		return SensitiveClassification{
			Matched:    true,
			Category:   CategoryPasswordManager,
			HardFloor:  true,
			ReasonCode: "os_marked_sensitive_app",
		}
	}

	appLower := normalizeAppName(win.AppID)
	titleLower := strings.ToLower(win.Title)
	haystack := strings.ToLower(win.AppID + " " + win.Title)

	if _, ok := passwordManagerExactApps[appLower]; ok || containsAnyKeyword(haystack, passwordManagerKeywords) {
		return SensitiveClassification{
			Matched:    true,
			Category:   CategoryPasswordManager,
			HardFloor:  true,
			ReasonCode: "password_manager_matched",
		}
	}
	if containsAnyKeyword(haystack, systemAuthAndLockKeywords) ||
		containsWord(haystack, "uac") ||
		isPolkitAgentApp(appLower) ||
		matchesSystemElevationTitle(appLower, win.Title) ||
		(isSystemAuthDialogApp(appLower) && containsAnyKeyword(titleLower, genericAuthDialogTitlePhrases)) {
		return SensitiveClassification{
			Matched:    true,
			Category:   CategorySystemAuthAndLock,
			HardFloor:  true,
			ReasonCode: "system_auth_or_lock_matched",
		}
	}

	if !p.AllowTerminals {
		if _, ok := terminalExactApps[appLower]; ok || containsAnyKeyword(haystack, terminalAppKeywords) {
			return SensitiveClassification{
				Matched:    true,
				Category:   CategoryTerminal,
				HardFloor:  false,
				ReasonCode: "terminal_protected",
			}
		}
	}

	if containsAnyKeyword(haystack, browserAuthPaymentKeywords) {
		return SensitiveClassification{
			Matched:    true,
			Category:   CategoryBrowserAuthPayment,
			HardFloor:  true,
			ReasonCode: "browser_auth_or_payment_matched",
		}
	}

	for _, kw := range p.SensitiveKeywords {
		kw = strings.ToLower(strings.TrimSpace(kw))
		if kw != "" && strings.Contains(haystack, kw) {
			return SensitiveClassification{
				Matched:    true,
				Category:   CategoryCustomKeyword,
				HardFloor:  false,
				ReasonCode: "custom_keyword_matched",
			}
		}
	}

	return SensitiveClassification{Category: CategoryNone}
}

func normalizeAppName(appID string) string {
	s := strings.ToLower(strings.TrimSpace(appID))
	s = strings.TrimSuffix(s, ".exe")
	return s
}

func containsAnyKeyword(haystack string, keywords []string) bool {
	for _, kw := range keywords {
		if kw != "" && strings.Contains(haystack, kw) {
			return true
		}
	}
	return false
}

// containsWord matches an ASCII/Unicode word token bounded by non-alphanumeric delimiters
// so "UAC Prompt" matches "uac" while ordinary words like "evacuate" do not false-positive.
func containsWord(haystack, word string) bool {
	if word == "" || len(haystack) < len(word) {
		return false
	}
	for i := 0; i <= len(haystack)-len(word); {
		idx := strings.Index(haystack[i:], word)
		if idx < 0 {
			return false
		}
		start := i + idx
		end := start + len(word)
		leftOK := start == 0 || !isWordChar(rune(haystack[start-1]))
		rightOK := end == len(haystack) || !isWordChar(rune(haystack[end]))
		if leftOK && rightOK {
			return true
		}
		i = start + 1
	}
	return false
}

func isWordChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}
