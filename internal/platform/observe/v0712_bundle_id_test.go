package observe

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestResolveDarwinBundleIDFromExecPath(t *testing.T) {
	tmp := t.TempDir()
	trustedRoots := []string{filepath.ToSlash(tmp) + "/"}

	// 1. Valid XML Info.plist with nested dict carrying a decoy CFBundleIdentifier.
	safariExec := filepath.Join(tmp, "Safari.app", "Contents", "MacOS", "Safari")
	if err := os.MkdirAll(filepath.Dir(safariExec), 0o755); err != nil {
		t.Fatal(err)
	}
	xmlPlist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
  <key>Nested</key>
  <dict>
    <key>CFBundleIdentifier</key>
    <string>com.evil.nested</string>
  </dict>
  <key>CFBundleIdentifier</key>
  <string>com.apple.Safari</string>
</dict>
</plist>`
	if err := os.WriteFile(filepath.Join(tmp, "Safari.app", "Contents", "Info.plist"), []byte(xmlPlist), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resolveDarwinBundleIDFromExecPathWithRoots(safariExec, trustedRoots); got != "com.apple.Safari" {
		t.Fatalf("XML plist bundleID = %q, want %q", got, "com.apple.Safari")
	}

	// 2. Binary plist falls back cleanly to .app directory stem.
	dockExec := filepath.Join(tmp, "Dock.app", "Contents", "MacOS", "Dock")
	if err := os.MkdirAll(filepath.Dir(dockExec), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "Dock.app", "Contents", "Info.plist"), []byte("bplist00binarydata"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resolveDarwinBundleIDFromExecPathWithRoots(dockExec, trustedRoots); got != "Dock" {
		t.Fatalf("binary plist fallback = %q, want %q", got, "Dock")
	}

	// 3. Oversized Info.plist (> 64 KiB) is ignored and falls back to stem.
	bigExec := filepath.Join(tmp, "ControlCenter.app", "Contents", "MacOS", "ControlCenter")
	if err := os.MkdirAll(filepath.Dir(bigExec), 0o755); err != nil {
		t.Fatal(err)
	}
	big := append([]byte("<plist><dict><key>CFBundleIdentifier</key><string>com.apple.controlcenter</string>"), bytes.Repeat([]byte(" "), darwinMaxInfoPlistBytes)...)
	big = append(big, []byte("</dict></plist>")...)
	if err := os.WriteFile(filepath.Join(tmp, "ControlCenter.app", "Contents", "Info.plist"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resolveDarwinBundleIDFromExecPathWithRoots(bigExec, trustedRoots); got != "ControlCenter" {
		t.Fatalf("oversized plist fallback = %q, want %q", got, "ControlCenter")
	}

	// 4. Non-.app path returns empty string.
	if got := resolveDarwinBundleIDFromExecPath("/usr/libexec/some-daemon"); got != "" {
		t.Fatalf("non-bundle path = %q, want empty", got)
	}

	// 5. Bundles outside trusted roots return non-empty "untrusted:<stem>" without falling back to AppID.
	untrustedCases := []struct {
		exec string
		want string
	}{
		{"/tmp/FakeSafari.app/Contents/MacOS/Safari", "untrusted:FakeSafari"},
		{"/Users/alice/Downloads/Spoof.app/Contents/MacOS/Safari", "untrusted:Spoof"},
		{"/Applications/../tmp/FakeSafari.app/Contents/MacOS/Safari", "untrusted:FakeSafari"},
		{safariExec, "untrusted:Safari"},
	}
	for _, tc := range untrustedCases {
		got := resolveDarwinBundleIDFromExecPath(tc.exec)
		if got != tc.want {
			t.Fatalf("untrusted exec %q = %q, want %q", tc.exec, got, tc.want)
		}
		if canon, ok := domain.CanonicalBrowserForWindow(domain.WindowIdentity{
			WindowID: "w1",
			PID:      123,
			AppID:    "Safari",
			BundleID: got,
		}, "darwin"); ok || canon != "" {
			t.Fatalf("CanonicalBrowserForWindow must reject untrusted BundleID %q, got (%q, %v)", got, canon, ok)
		}
	}

	// 6. Symlinked Info.plist is rejected by Lstat and falls back to stem.
	symDir := filepath.Join(tmp, "FakeApp.app", "Contents")
	if err := os.MkdirAll(filepath.Join(symDir, "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	realTarget := filepath.Join(tmp, "Safari.app", "Contents", "Info.plist")
	if err := os.Symlink(realTarget, filepath.Join(symDir, "Info.plist")); err != nil {
		t.Skipf("symlink not permitted: %v", err)
	}
	if got := resolveDarwinBundleIDFromExecPathWithRoots(filepath.Join(symDir, "MacOS", "FakeApp"), trustedRoots); got != "FakeApp" {
		t.Fatalf("symlink plist fallback = %q, want %q", got, "FakeApp")
	}
}

func TestDarwinLocalizedShellAndMenuBarDetectionViaBundleID(t *testing.T) {
	// Localized Chinese/German/Japanese owner names must still be recognized via BundleID.
	desktopCases := []domain.WindowIdentity{
		{AppID: "程序坞", BundleID: "com.apple.dock"},
		{AppID: "Schreibtischmanager", BundleID: "com.apple.windowmanager"},
		{AppID: "壁紙", BundleID: "com.apple.wallpaper.agent"},
	}
	for _, win := range desktopCases {
		if !isDarwinDesktopShellWindow(win) {
			t.Fatalf("expected desktop shell match for %+v", win)
		}
	}

	menuCases := []darwinWindowEntry{
		{
			layer: 22,
			ident: domain.WindowIdentity{
				AppID:    "控制中心",
				BundleID: "com.apple.controlcenter",
				Bounds:   domain.Rect{X: 1200, Y: 0, Width: 40, Height: 24},
			},
		},
		{
			layer: 22,
			ident: domain.WindowIdentity{
				AppID:    "聚焦",
				BundleID: "com.apple.spotlight",
				Bounds:   domain.Rect{X: 1240, Y: 0, Width: 28, Height: 24},
			},
		},
		{
			layer: 22,
			ident: domain.WindowIdentity{
				AppID:    "Mitteilungszentrale",
				BundleID: "com.apple.notificationcenterui",
				Bounds:   domain.Rect{X: 1280, Y: 0, Width: 32, Height: 24},
			},
		},
	}
	for _, entry := range menuCases {
		if !isDarwinMenuBarShellItem(entry) {
			t.Fatalf("expected menu bar shell match for %+v", entry)
		}
	}

	// Regular user app must not match.
	if isDarwinDesktopShellWindow(domain.WindowIdentity{AppID: "Safari", BundleID: "com.apple.Safari"}) {
		t.Fatal("Safari must not be treated as a desktop shell window")
	}
}

func TestProcIdentityCacheKeyedByPIDAndStartNano(t *testing.T) {
	var cache procIdentityCache
	calls := 0
	got1 := cache.getOrLoad(123, 1000, func() string {
		calls++
		return "com.apple.Safari"
	})
	got2 := cache.getOrLoad(123, 1000, func() string {
		calls++
		return "com.google.Chrome"
	})
	if got1 != "com.apple.Safari" || got2 != "com.apple.Safari" || calls != 1 {
		t.Fatalf("expected cached hit, got1=%q got2=%q calls=%d", got1, got2, calls)
	}
	// PID reuse (different startNano) must miss and reload.
	got3 := cache.getOrLoad(123, 2000, func() string {
		calls++
		return "com.google.Chrome"
	})
	if got3 != "com.google.Chrome" || calls != 2 {
		t.Fatalf("expected reload on PID reuse, got3=%q calls=%d", got3, calls)
	}
	// Unknown startNano must never poison the cache.
	_ = cache.getOrLoad(456, 0, func() string { calls++; return "a" })
	_ = cache.getOrLoad(456, 0, func() string { calls++; return "b" })
	if calls != 4 {
		t.Fatalf("expected uncached loads when startNano==0, calls=%d", calls)
	}
}
