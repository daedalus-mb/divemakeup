package domain

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxOpenURLLen = 2048
	MaxOpenAppLen = 128
)

var (
	ErrInvalidOpenURL = errors.New("domain: invalid or disallowed open_url target")
	ErrInvalidOpenApp = errors.New("domain: invalid or disallowed open_app target")
)

// ValidateOpenURLTarget strictly validates an ActionOpenURL target fail-closed:
//   - Only http:// and https:// schemes are permitted (rejects file://, javascript:, data:, smb://, custom schemes).
//   - Rejects embedded userinfo credentials, control characters, whitespace, empty hosts, and cloud metadata endpoints.
func ValidateOpenURLTarget(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > MaxOpenURLLen || !utf8.ValidString(s) {
		return "", fmt.Errorf("%w: empty, oversized, or invalid UTF-8 URL", ErrInvalidOpenURL)
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", fmt.Errorf("%w: URL must not contain whitespace or control characters", ErrInvalidOpenURL)
		}
		if r == '"' || r == '\\' {
			return "", fmt.Errorf("%w: URL must not contain raw quotes or backslashes", ErrInvalidOpenURL)
		}
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidOpenURL, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return "", fmt.Errorf("%w: scheme %q is forbidden (only http/https allowed)", ErrInvalidOpenURL, u.Scheme)
	}
	if u.User != nil {
		return "", fmt.Errorf("%w: embedded userinfo credentials are forbidden", ErrInvalidOpenURL)
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return "", fmt.Errorf("%w: missing hostname", ErrInvalidOpenURL)
	}
	cleanHost := strings.TrimRight(host, ".")
	if cleanHost == "" {
		return "", fmt.Errorf("%w: missing hostname", ErrInvalidOpenURL)
	}
	if cleanHost == "metadata.google.internal" || cleanHost == "metadata" || (strings.HasSuffix(cleanHost, ".internal") && strings.Contains(cleanHost, "metadata")) {
		return "", fmt.Errorf("%w: cloud metadata host is forbidden", ErrInvalidOpenURL)
	}
	if ip, ipErr := netip.ParseAddr(host); ipErr == nil {
		ip = ip.Unmap()
		if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
			return "", fmt.Errorf("%w: link-local or unspecified IP %s is forbidden", ErrInvalidOpenURL, host)
		}
	} else if cleanHost != "localhost" {
		lastLabel := cleanHost[strings.LastIndexByte(cleanHost, '.')+1:]
		if isAllASCIIDigits(lastLabel) || strings.HasPrefix(lastLabel, "0x") {
			return "", fmt.Errorf("%w: non-canonical numeric or hex host %q is forbidden", ErrInvalidOpenURL, host)
		}
	}
	return u.String(), nil
}

func isAllASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

var highRiskShellOrAdminApps = []string{
	"terminal", "iterm", "iterm2", "warp", "kitty", "alacritty", "wezterm", "ghostty",
	"hyper", "tabby", "rio", "foot", "konsole", "gnome-terminal", "xfce4-terminal",
	"lxterminal", "tilix", "terminator", "xterm", "urxvt",
	"cmd", "cmd.exe", "command prompt", "powershell", "powershell.exe", "pwsh", "pwsh.exe",
	"windows terminal", "wt", "wt.exe", "wsl", "wsl.exe", "git bash", "bash", "zsh", "sh", "fish",
	"script editor", "applescript", "automator", "shortcuts",
	"regedit", "regedit.exe", "registry editor", "mmc", "gpedit",
	"task manager", "taskmgr", "activity monitor", "disk utility", "keychain access",
	"1password", "bitwarden", "keepass", "keepassxc", "lastpass", "dashlane",
}

// ValidateOpenAppTarget validates an ActionOpenApp name/bundle identifier fail-closed:
//   - Rejects path separators, CLI flag prefixes ('-'), shell metacharacters, and control runes
//     so an app launch can NEVER pass arbitrary file paths or command-line flags.
//   - Reports highRiskShellOrAdmin=true for terminals, shells, script runners, password vaults,
//     and admin utilities so SafetyBroker escalates them to RiskHigh (L3 isolated approval).
func ValidateOpenAppTarget(raw string) (clean string, highRiskShellOrAdmin bool, err error) {
	s := strings.TrimSpace(raw)
	if s == "" || !utf8.ValidString(s) {
		return "", false, fmt.Errorf("%w: empty or invalid UTF-8 app name", ErrInvalidOpenApp)
	}
	if utf8.RuneCountInString(s) > MaxOpenAppLen {
		return "", false, fmt.Errorf("%w: app name exceeds %d runes", ErrInvalidOpenApp, MaxOpenAppLen)
	}
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, ".") {
		return "", false, fmt.Errorf("%w: flag or hidden prefix is forbidden", ErrInvalidOpenApp)
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", false, fmt.Errorf("%w: control characters are forbidden", ErrInvalidOpenApp)
		}
		switch r {
		case '/', '\\', ':', ';', '|', '&', '$', '`', '<', '>', '"', '\'', '*', '?', '%', '!', '\n', '\r', '\t':
			return "", false, fmt.Errorf("%w: path or shell metacharacter %q is forbidden", ErrInvalidOpenApp, r)
		}
	}
	norm := strings.Join(strings.Fields(s), " ")
	lower := strings.ToLower(norm)
	base := lower
	for _, suf := range []string{".desktop", ".app", ".exe"} {
		if strings.HasSuffix(base, suf) {
			base = strings.TrimSuffix(base, suf)
			break
		}
	}
	if base == "org.gnome.console" || strings.HasSuffix(base, ".gnome.console") || base == "gnome-console" {
		return norm, true, nil
	}
	if strings.Contains(lower, "terminal") ||
		strings.Contains(lower, "powershell") ||
		strings.Contains(lower, "keychain") ||
		strings.Contains(lower, "password") {
		return norm, true, nil
	}
	segments := strings.FieldsFunc(base, func(r rune) bool {
		return r == '.' || r == '-' || r == '_' || r == ' '
	})
	for _, token := range highRiskShellOrAdminApps {
		if lower == token || base == token || strings.HasSuffix(base, "."+token) {
			return norm, true, nil
		}
		for _, seg := range segments {
			if seg == token {
				return norm, true, nil
			}
		}
	}
	return norm, false, nil
}
