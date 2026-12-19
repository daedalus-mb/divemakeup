package telemetry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestV053RedactUserHomePath(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"/Users/alice/Library/Application Support/DiveMakeup/config.json", "~/Library/Application Support/DiveMakeup/config.json"},
		{"/Users/John Doe/Library/Application Support/DiveMakeup/config.json", "~/Library/Application Support/DiveMakeup/config.json"},
		{"/home/bob/.config/divemakeup/state.db", "~/.config/divemakeup/state.db"},
		{`C:\Users\张伟\AppData\Local\DiveMakeup\config.json`, `~\AppData\Local\DiveMakeup\config.json`},
		{`C:\Users\John Doe\AppData\Local\DiveMakeup\config.json`, `~\AppData\Local\DiveMakeup\config.json`},
		{`\\?\C:\Users\Alice\AppData\Local\DiveMakeup\state.db`, `~\AppData\Local\DiveMakeup\state.db`},
		{`\\?\C:\Users\John Doe\Desktop\notes.txt`, `~\Desktop\notes.txt`},
		{`D:\Users\Jane.Doe\AppData\Roaming\divemakeup`, `~\AppData\Roaming\divemakeup`},
		{"error reading /Users/alice/docs/a.txt and /home/bob/b.txt", "error reading ~/docs/a.txt and ~/b.txt"},
		{"/opt/divemakeup/bin/dive-launcher", "/opt/divemakeup/bin/dive-launcher"},
	}
	for _, tc := range cases {
		if got := RedactUserHomePath(tc.in); got != tc.want {
			t.Errorf("RedactUserHomePath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		sample := filepath.Join(home, "secret-user-dir", "config.json")
		got := RedactUserHomePath(sample)
		if strings.Contains(got, home) {
			t.Fatalf("RedactUserHomePath(%q) leaked real home dir %q -> %q", sample, home, got)
		}
		if !strings.HasPrefix(got, "~") {
			t.Fatalf("expected ~ prefix, got %q", got)
		}
	}
}
