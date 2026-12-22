//go:build linux

package observe

import (
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestV0712ClassifyLinuxProcExePath(t *testing.T) {
	cases := []struct {
		exe  string
		want string
	}{
		{"/usr/lib/firefox/firefox", "firefox"},
		{"/usr/lib/firefox/firefox (deleted)", "firefox"},
		{"/opt/google/chrome/chrome", "chrome"},
		{"/snap/chromium/2900/usr/lib/chromium-browser/chrome", "chrome"},
		{"/var/lib/flatpak/app/io.gitlab.librewolf-community/current/active/files/lib/librewolf/librewolf", "librewolf"},
		{"/app/bin/firefox", "firefox"},
		{"/lib/firefox/firefox", "firefox"},
		{"/lib64/firefox/firefox", "firefox"},
		{"/tmp/firefox", "untrusted:firefox"},
		{"/home/user/firefox", "untrusted:firefox"},
		{"/home/user/downloads/google-chrome (deleted)", "untrusted:google-chrome"},
		{"/usr/../tmp/firefox", "untrusted:firefox"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := classifyLinuxProcExePath(tc.exe); got != tc.want {
			t.Fatalf("classifyLinuxProcExePath(%q) = %q, want %q", tc.exe, got, tc.want)
		}
	}

	// Untrusted BundleID must NOT fall back to spoofable WM_CLASS AppID.
	if canon, ok := domain.CanonicalBrowserForWindow(domain.WindowIdentity{
		WindowID: "0x123",
		PID:      4242,
		AppID:    "firefox",
		BundleID: classifyLinuxProcExePath("/tmp/firefox"),
	}, "linux"); ok || canon != "" {
		t.Fatalf("CanonicalBrowserForWindow must reject untrusted linux BundleID, got (%q, %v)", canon, ok)
	}
}
