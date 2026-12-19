package telemetry

import (
	"strings"
	"testing"
)

func TestV054RedactUserHomePathBoundaryCases(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		forbid  []string
		wantSub []string
	}{
		{
			name:    "apostrophe macOS username",
			in:      `failed to open /Users/o'brien/Library/Application Support/DiveMakeup/config.json`,
			forbid:  []string{"o'brien", "brien"},
			wantSub: []string{"~/Library/Application Support/DiveMakeup/config.json"},
		},
		{
			name:    "apostrophe Linux username at EOL",
			in:      `home dir is /home/d'angelo`,
			forbid:  []string{"d'angelo", "angelo"},
			wantSub: []string{"home dir is ~"},
		},
		{
			name:    "two space-containing Windows home paths on one line without trailing sep",
			in:      `migrated C:\Users\Ann Smith and C:\Users\Bob Lee`,
			forbid:  []string{"Ann Smith", "Ann", "Bob Lee", "Bob"},
			wantSub: []string{"~ and ~"},
		},
		{
			name:    "two space-containing Windows paths with subdirs on one line",
			in:      `copied C:\Users\Ann Smith\AppData\a.txt to C:\Users\Bob Lee\AppData\b.txt`,
			forbid:  []string{"Ann Smith", "Bob Lee"},
			wantSub: []string{`~\AppData\a.txt`, `~\AppData\b.txt`},
		},
		{
			name:    "Windows UNC and verbatim UNC user share paths",
			in:      `read \\Alice-PC\Users\Bob Lee\docs\a.txt and \\?\UNC\Alice-PC\c$\Users\Carol Wu\notes.md`,
			forbid:  []string{"Alice-PC", "Bob Lee", "Carol Wu"},
			wantSub: []string{`~\docs\a.txt`, `~\notes.md`},
		},
		{
			name:    "repeated username inside OneDrive sync folder",
			in:      `err opening C:\Users\Ann Smith\OneDrive - Ann Smith\Projects\plan.md`,
			forbid:  []string{"Ann Smith"},
			wantSub: []string{`~\OneDrive - ~\Projects\plan.md`},
		},
		{
			name:    "single-quoted Unix path followed by second Unix path (Codex P2-1)",
			in:      `comparing '/Users/alice' and '/Users/bob/file.txt'`,
			forbid:  []string{"alice", "bob"},
			wantSub: []string{"'~'", "'~/file.txt'"},
		},
		{
			name:    "apostrophe Unix path in single quotes followed by second path",
			in:      `moved '/Users/o'brien/docs' to '/Users/carol/out.txt'`,
			forbid:  []string{"o'brien", "brien", "carol"},
			wantSub: []string{"'~/docs'", "'~/out.txt'"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := RedactUserHomePath(tc.in)
			for _, bad := range tc.forbid {
				if strings.Contains(strings.ToLower(got), strings.ToLower(bad)) {
					t.Fatalf("RedactUserHomePath(%q) leaked %q -> %q", tc.in, bad, got)
				}
			}
			for _, want := range tc.wantSub {
				if !strings.Contains(got, want) {
					t.Fatalf("RedactUserHomePath(%q) = %q, want substring %q", tc.in, got, want)
				}
			}
		})
	}
}
