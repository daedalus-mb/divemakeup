package telemetry

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	// Match usernames with spaces when bounded by a trailing path separator first (e.g. /Users/John Doe/Library),
	// then fall back to single-token usernames at end-of-string or before punctuation/quotes (Pi Shard A P2-3).
	unixHomePathWithSepRe = regexp.MustCompile(`/(?:Users|home)/[^/"'` + "`" + `,;:\])}>\r\n]+/`)
	unixHomePathRe        = regexp.MustCompile(`/(?:Users|home)/[^/\s"'` + "`" + `,;:\])}>]+`)
	winVerbatimWithSepRe  = regexp.MustCompile(`(?i)\\\\\?\\[A-Z]:\\Users\\[^\\"'` + "`" + `,;:\])}>\r\n]+\\`)
	winHomePathWithSepRe  = regexp.MustCompile(`(?i)[A-Z]:\\Users\\[^\\"'` + "`" + `,;:\])}>\r\n]+\\`)
	winHomePathRe         = regexp.MustCompile(`(?i)(?:\\\\\?\\)?[A-Z]:\\Users\\[^\\\s"'` + "`" + `,;:\])}>]+`)
)

// RedactUserHomePath replaces the current OS user's home directory prefix as well as common
// /Users/<name>, /home/<name>, and C:\Users\<name> (including verbatim \\?\C:\Users\... and
// usernames containing spaces) with "~" so diagnostic reports, error strings, and UI status
// banners never disclose local OS usernames.
func RedactUserHomePath(input string) string {
	s := input
	if s == "" {
		return ""
	}
	if home, err := os.UserHomeDir(); err == nil {
		home = strings.TrimRight(strings.TrimSpace(home), `/\`)
		if len(home) > 1 {
			s = replacePathPrefixFold(s, home, "~")
			if slashHome := filepath.ToSlash(home); slashHome != home {
				s = replacePathPrefixFold(s, slashHome, "~")
			}
		}
	}
	s = unixHomePathWithSepRe.ReplaceAllString(s, "~/")
	s = unixHomePathRe.ReplaceAllString(s, "~")
	s = winVerbatimWithSepRe.ReplaceAllString(s, `~\`)
	s = winHomePathWithSepRe.ReplaceAllString(s, `~\`)
	s = winHomePathRe.ReplaceAllString(s, "~")
	return s
}

func replacePathPrefixFold(s, target, repl string) string {
	if target == "" || len(s) < len(target) {
		return s
	}
	lowS := strings.ToLower(s)
	lowT := strings.ToLower(target)
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		idx := strings.Index(lowS[i:], lowT)
		if idx < 0 {
			b.WriteString(s[i:])
			break
		}
		matchStart := i + idx
		matchEnd := matchStart + len(target)
		// Ensure boundary after home dir (end of string, path separator, or delimiter) so
		// "/Users/al" does not corrupt "/Users/alice" before the regex pass.
		if matchEnd < len(s) {
			next := s[matchEnd]
			if next != '/' && next != '\\' && next != ' ' && next != '"' && next != '\'' && next != ',' && next != ';' && next != ')' && next != ']' && next != '}' {
				b.WriteString(s[i : matchStart+1])
				i = matchStart + 1
				continue
			}
		}
		b.WriteString(s[i:matchStart])
		b.WriteString(repl)
		i = matchEnd
	}
	return b.String()
}
