package telemetry

import (
	"runtime"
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

func TestV071RedactUserHomePathPrecisionAndBounds(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    string
		forbid  []string
		wantSub []string
	}{
		{
			name:    "single_rune_cjk_username_does_not_corrupt_text",
			in:      "failed /Users/周/docs 本周计划",
			want:    "failed ~/docs 本周计划",
			wantSub: []string{"~/docs", "本周计划"},
		},
		{
			name:    "ascii_boundary_redacts_cjk_adjacent_but_preserves_words",
			in:      "/Users/ann/x 是ann的文件 annual Linux",
			want:    "~/x 是~的文件 annual Linux",
			wantSub: []string{"~/x", "是~的文件", "annual", "Linux"},
		},
		{
			name:    "tilde_username_redacted_but_template_preserved",
			in:      "cd ~ann/projects and see ~/docs",
			forbid:  []string{"ann"},
			wantSub: []string{"~/projects", "~/docs"},
		},
		{
			name:    "url_paths_with_home_or_tilde_untouched",
			in:      "see https://host/home/alice/doc and http://example.com/~bob/page",
			want:    "see https://host/home/alice/doc and http://example.com/~bob/page",
			wantSub: []string{"https://host/home/alice/doc", "http://example.com/~bob/page"},
		},
		{
			name:    "non_standard_system_dirs_not_blindly_redacted",
			in:      `checking /var/lib/dpkg/status and D:\Profiles\Public\docs`,
			want:    `checking /var/lib/dpkg/status and D:\Profiles\Public\docs`,
			wantSub: []string{"/var/lib/dpkg/status", `D:\Profiles\Public\docs`},
		},
		{
			name:    "merged_spelling_variant_in_attribution_and_sync_context",
			in:      `opened C:\Users\Ann Smith\OneDrive - Ann Smith\a.txt sent by AnnSmith`,
			forbid:  []string{"Ann Smith", "AnnSmith"},
			wantSub: []string{`~\OneDrive - ~\a.txt`, "sent by ~"},
		},
		{
			name:    "non_home_public_user_not_added_to_secondary_scrub",
			in:      `read C:\Users\Public\docs Public API`,
			wantSub: []string{`~\docs`, "Public API"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := RedactUserHomePath(tc.in)
			if tc.want != "" && got != tc.want {
				t.Fatalf("RedactUserHomePath(%q) = %q, want %q", tc.in, got, tc.want)
			}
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

	t.Run("custom_home_env_prefix_redacted", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Setenv("USERPROFILE", `D:\Profiles\ann`)
			got := RedactUserHomePath(`D:\Profiles\ann\config.json vs D:\Profiles\Public\status`)
			if !strings.Contains(got, `~\config.json`) || !strings.Contains(got, `D:\Profiles\Public\status`) || strings.Contains(strings.ToLower(got), "ann") {
				t.Fatalf("unexpected custom USERPROFILE redaction: %q", got)
			}
			return
		}
		t.Setenv("HOME", "/var/lib/ann")
		got := RedactUserHomePath("/var/lib/ann/config.json vs /var/lib/dpkg/status")
		if !strings.Contains(got, "~/config.json") || !strings.Contains(got, "/var/lib/dpkg/status") {
			t.Fatalf("unexpected custom HOME redaction: %q", got)
		}
	})

	t.Run("tail_past_64kib_still_redacted", func(t *testing.T) {
		pad := strings.Repeat("x", 70*1024)
		in := `err opening C:\Users\alice\docs\a.txt ` + pad + ` tail alice and OneDrive - alice\secret.txt`
		got := RedactUserHomePath(in)
		if strings.Contains(strings.ToLower(got), "alice") {
			t.Fatalf("expected username past 64 KiB tail to be redacted, still leaked in len=%d tail=%q", len(got), got[len(got)-64:])
		}
		if !strings.Contains(got, `OneDrive - ~\secret.txt`) {
			t.Fatalf("expected sync folder in tail past 64 KiB to be redacted, tail=%q", got[len(got)-64:])
		}
	})

	t.Run("generic_username_user_preserves_logs_but_redacts_paths_and_contexts", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Setenv("USERPROFILE", `C:\Users\user`)
		} else {
			t.Setenv("HOME", "/home/user")
		}
		in := `C:\Users\user\docs\a.txt OneDrive - user\b.txt sent by user; user denied permission`
		got := RedactUserHomePath(in)
		if !strings.Contains(got, `~\docs\a.txt`) {
			t.Fatalf("expected user path redacted, got %q", got)
		}
		if !strings.Contains(got, `OneDrive - ~\b.txt`) {
			t.Fatalf("expected OneDrive sync context redacted, got %q", got)
		}
		if !strings.Contains(got, `sent by ~`) {
			t.Fatalf("expected sent-by attribution redacted, got %q", got)
		}
		if !strings.Contains(got, "user denied permission") {
			t.Fatalf("expected ordinary log phrase 'user denied permission' preserved, got %q", got)
		}
	})
}

func BenchmarkRedactUserHomePath(b *testing.B) {
	sample := `failed reading /Users/ann/Library/Application Support/DiveMakeup/config.json and C:\Users\Ann Smith\OneDrive - Ann Smith\Projects\plan.md sent by AnnSmith; see https://host/home/alice/doc`
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = RedactUserHomePath(sample)
	}
}
