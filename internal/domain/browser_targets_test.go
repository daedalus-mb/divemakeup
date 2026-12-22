package domain

import (
	"errors"
	"testing"
)

func TestValidateOpenURLTargetRejectsQuotesAndBackslashes(t *testing.T) {
	bad := []string{
		`https://example.com/?q="evil`,
		`https://example.com/?q=\evil`,
		`https://example.com/path"inject`,
		`https://example.com/path\inject`,
	}
	for _, u := range bad {
		if got, err := ValidateOpenURLTarget(u); err == nil {
			t.Fatalf("expected raw quote/backslash URL %q to be rejected, got %q", u, got)
		}
	}
	if got, err := ValidateOpenURLTarget("https://example.com/?q=%22ok%5C"); err != nil || got != "https://example.com/?q=%22ok%5C" {
		t.Fatalf("percent-encoded URL should pass: got=%q err=%v", got, err)
	}
}

func TestValidateOpenURLBrowserTargetAllowlistAndChannelIsolation(t *testing.T) {
	cases := []struct {
		raw     string
		goos    string
		want    string
		wantErr bool
	}{
		{"Safari", "darwin", "Safari", false},
		{"safari浏览器", "darwin", "Safari", false},
		{"com.apple.Safari", "darwin", "Safari", false},
		{"Safari", "windows", "", true},
		{"Safari", "linux", "", true},
		{"Google Chrome", "darwin", "Google Chrome", false},
		{"Chrome Canary", "darwin", "Google Chrome Canary", false},
		// Canary / Dev / Nightly must NOT silently collapse onto stable chrome.exe / firefox.exe (Codex P2-5, Pi P2-4).
		{"Chrome Canary", "windows", "", true},
		{"Firefox Developer Edition", "windows", "", true},
		{"Firefox Nightly", "linux", "", true},
		{"Firefox Developer Edition", "darwin", "Firefox Developer Edition", false},
		{"谷歌浏览器", "windows", "chrome.exe", false},
		{"chrome", "linux", "google-chrome", false},
		{"Brave", "darwin", "Brave Browser", false},
		{"brave.exe", "windows", "brave.exe", false},
		{"Microsoft Edge", "windows", "msedge.exe", false},
		{"火狐", "linux", "firefox", false},
		{"Terminal", "darwin", "", true},
		{"Notes", "darwin", "", true},
		{"cmd.exe", "windows", "", true},
		{"python3", "linux", "", true},
		{"untrusted:firefox", "linux", "", true},
		{"-a Safari", "darwin", "", true},
		{"/Applications/Safari.app", "darwin", "", true},
	}
	for _, tc := range cases {
		got, err := ValidateOpenURLBrowserTarget(tc.raw, tc.goos)
		if tc.wantErr {
			if err == nil || !errors.Is(err, ErrInvalidOpenURLBrowser) {
				t.Fatalf("ValidateOpenURLBrowserTarget(%q, %q) = (%q, %v), expected ErrInvalidOpenURLBrowser", tc.raw, tc.goos, got, err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("ValidateOpenURLBrowserTarget(%q, %q) = (%q, %v), want %q", tc.raw, tc.goos, got, err, tc.want)
		}
	}
}

func TestCanonicalBrowserForWindowAntiSpoofingAndLocalization(t *testing.T) {
	winSafariZH := WindowIdentity{
		WindowID: "101",
		PID:      500,
		AppID:    "Safari浏览器",
		BundleID: "com.apple.Safari",
	}
	if got, ok := CanonicalBrowserForWindow(winSafariZH, "darwin"); !ok || got != "Safari" {
		t.Fatalf("expected Safari via BundleID, got (%q, %v)", got, ok)
	}

	winSpoof := WindowIdentity{
		WindowID: "0x20001",
		PID:      600,
		AppID:    "Google-chrome",
		BundleID: "python3",
	}
	if got, ok := CanonicalBrowserForWindow(winSpoof, "linux"); ok {
		t.Fatalf("expected spoofed WM_CLASS with non-browser BundleID to be rejected, got %q", got)
	}

	winUntrustedTmp := WindowIdentity{
		WindowID: "0x20002",
		PID:      601,
		AppID:    "firefox",
		BundleID: "untrusted:firefox",
	}
	if got, ok := CanonicalBrowserForWindow(winUntrustedTmp, "linux"); ok {
		t.Fatalf("expected untrusted:/tmp/firefox marker to be rejected without AppID fallback, got %q", got)
	}

	if _, ok := CanonicalBrowserForWindow(WindowIdentity{WindowID: "wayland-desktop", PID: 1, AppID: "wayland-compositor"}, "linux"); ok {
		t.Fatal("wayland-desktop must not resolve to a browser")
	}
	if _, ok := CanonicalBrowserForWindow(WindowIdentity{WindowID: "desktop", PID: 0, AppID: "desktop"}, "darwin"); ok {
		t.Fatal("desktop PID=0 must not resolve to a browser")
	}
}

func TestMatchAffirmativeBrowserClauseAndIntent(t *testing.T) {
	cases := []struct {
		prompt      string
		goos        string
		wantCanon   string
		wantBlocked bool
		negatedTest string
	}{
		{"帮我打开safari，然后打开google的网站", "darwin", "Safari", false, ""},
		{"Open https://example.com in Brave", "darwin", "Brave Browser", false, ""},
		{"不要用 Chrome 打开 https://example.com", "darwin", "", true, "Google Chrome"},
		{"请先保存内容，不要用 Safari 打开 https://example.com", "darwin", "", true, "Safari"},
		{"Don't use Safari, open https://example.com", "darwin", "", true, "Safari"},
		{"Never use Chrome to open https://example.com", "darwin", "", true, "Google Chrome"},
		{"Avoid using Firefox for https://example.com", "darwin", "", true, "Firefox"},
		{"Stop using Brave; open https://example.com", "darwin", "", true, "Brave Browser"},
		{"别用 Safari 了，改用 Chrome 打开 github.com", "darwin", "Google Chrome", false, "Safari"},
		{"不要用 Safari 改用 Firefox 打开 github.com", "darwin", "Firefox", false, "Safari"},
		{"Don't use Safari, switch to Firefox.", "darwin", "Firefox", false, "Safari"},
		{"Use Brave instead of Chrome to open https://example.com", "darwin", "Brave Browser", false, "Google Chrome"},
		{"先改用 Safari，再改用 Chrome 打开网页", "darwin", "", true, ""},
		{"把 Safari 里的链接和 Chrome 对比一下", "darwin", "", true, ""},
		{"打开 https://chrome.google.com/webstore", "darwin", "", false, ""},
		{`在 Google 搜索 "chrome extension" 教程`, "darwin", "", false, ""},
		{"Play arcade game in zed editor", "darwin", "", false, ""},
	}
	for _, tc := range cases {
		intent := AnalyzePromptBrowserIntent(tc.prompt, tc.goos)
		got, blocked := MatchAffirmativeBrowserClause(tc.prompt, tc.goos)
		if got != tc.wantCanon || blocked != tc.wantBlocked {
			t.Fatalf("MatchAffirmativeBrowserClause(%q, %q) = (%q, %v), want (%q, %v) [intent=%+v]",
				tc.prompt, tc.goos, got, blocked, tc.wantCanon, tc.wantBlocked, intent)
		}
		if tc.negatedTest != "" && !intent.IsNegated(tc.negatedTest) {
			t.Fatalf("AnalyzePromptBrowserIntent(%q).IsNegated(%q) = false, want true [intent=%+v]",
				tc.prompt, tc.negatedTest, intent)
		}
	}
}
