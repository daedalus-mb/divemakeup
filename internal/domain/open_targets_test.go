package domain

import "testing"

func TestValidateOpenURLTarget(t *testing.T) {
	good := []string{
		"https://google.com",
		"https://www.google.com/search?q=Dive+Makeup",
		"https://1.1.1.1/",
		"http://localhost:8080/docs",
	}
	for _, u := range good {
		got, err := ValidateOpenURLTarget(u)
		if err != nil || got == "" {
			t.Fatalf("ValidateOpenURLTarget(%q) unexpected error: %v", u, err)
		}
	}

	bad := []string{
		"",
		"file:///etc/passwd",
		"javascript:alert(1)",
		"data:text/html,<script>alert(1)</script>",
		"smb://192.168.1.1/share",
		"x-apple.systempreferences:com.apple.preference.security",
		"ms-settings:privacy-microphone",
		"https://user:secret@example.com/",
		"http://169.254.169.254/latest/meta-data/",
		"http://2852039166/",
		"http://0xa9fea9fe/",
		"http://0251.0376.0251.0376/",
		"http://169.254.43518/",
		"http://169.254.0xa9.0xfe/",
		"http://[::ffff:169.254.169.254]/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://metadata.google.internal./computeMetadata/v1/",
		"https://example.com/has space",
		"https://example.com/\nnewline",
	}
	for _, u := range bad {
		if got, err := ValidateOpenURLTarget(u); err == nil {
			t.Fatalf("ValidateOpenURLTarget(%q) = %q, expected fail-closed rejection", u, got)
		}
	}
}

func TestValidateOpenAppTarget(t *testing.T) {
	safeApps := []string{"Safari", "Google Chrome", "Visual Studio Code", "System Settings", "com.apple.Safari", "Game Console"}
	for _, a := range safeApps {
		clean, highRisk, err := ValidateOpenAppTarget(a)
		if err != nil || clean == "" || highRisk {
			t.Fatalf("ValidateOpenAppTarget(%q) = (%q, %v, %v), want safe non-high-risk", a, clean, highRisk, err)
		}
	}

	riskyApps := []string{
		"Terminal",
		"iTerm2",
		"com.googlecode.iterm2",
		"PowerShell",
		"cmd.exe",
		"com.apple.Terminal",
		"kitty.desktop",
		"org.wezfurlong.wezterm.desktop",
		"Alacritty.desktop",
		"org.gnome.Console.desktop",
		"com.bitwarden.desktop",
		"org.keepassxc.KeePassXC.desktop",
		"Keychain Access",
		"1Password",
	}
	for _, a := range riskyApps {
		_, highRisk, err := ValidateOpenAppTarget(a)
		if err != nil || !highRisk {
			t.Fatalf("ValidateOpenAppTarget(%q) = (highRisk=%v, err=%v), want highRisk=true", a, highRisk, err)
		}
	}

	badApps := []string{"", "-a", "../Safari", "/bin/sh", "C:\\Windows\\System32\\cmd.exe", "Safari; rm -rf /", "App`id`"}
	for _, a := range badApps {
		if clean, _, err := ValidateOpenAppTarget(a); err == nil {
			t.Fatalf("ValidateOpenAppTarget(%q) = %q, expected fail-closed rejection", a, clean)
		}
	}
}
