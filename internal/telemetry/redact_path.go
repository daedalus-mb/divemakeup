package telemetry

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	// Allow internal apostrophes (e.g. /Users/o'brien/docs) while excluding closing-quote delimiters
	// at the boundary; also cover Windows UNC shares (\\Host\Users\Name, \\?\UNC\Host\c$\Users\Name),
	// verbatim paths, and bare \Users\<name>\ prefixes without greedily swallowing two paths on one line.
	unixHomePathWithSepRe = regexp.MustCompile(`/(?:Users|home)/([^/"'` + "`" + `,;:\])}>\r\n]+(?:'[^/\s"'` + "`" + `,;:\])}>\r\n]+)*)/`)
	unixHomePathRe        = regexp.MustCompile(`/(?:Users|home)/([^/\s"'` + "`" + `,;:\])}>]+(?:'[^/\s"'` + "`" + `,;:\])}>]+)*)`)
	winUNCSepRe           = regexp.MustCompile(`(?i)(?:\\\\\?\\UNC\\|\\\\)[^\\\s"'` + "`" + `,;:\])}>\r\n]+\\(?:[A-Z]\$\\)?Users\\([^\\"'` + "`" + `,;:\])}>\r\n]+(?:'[^\\\s"'` + "`" + `,;:\])}>\r\n]+)*)\\`)
	winUNCRe              = regexp.MustCompile(`(?i)(?:\\\\\?\\UNC\\|\\\\)[^\\\s"'` + "`" + `,;:\])}>\r\n]+\\(?:[A-Z]\$\\)?Users\\([^\\\s"'` + "`" + `,;:\])}>]+(?:'[^\\\s"'` + "`" + `,;:\])}>]+)*)`)
	winVerbatimWithSepRe  = regexp.MustCompile(`(?i)\\\\\?\\[A-Z]:\\Users\\([^\\"'` + "`" + `,;:\])}>\r\n]+(?:'[^\\\s"'` + "`" + `,;:\])}>\r\n]+)*)\\`)
	winHomePathWithSepRe  = regexp.MustCompile(`(?i)[A-Z]:\\Users\\([^\\"'` + "`" + `,;:\])}>\r\n]+(?:'[^\\\s"'` + "`" + `,;:\])}>\r\n]+)*)\\`)
	winBareUsersSepRe     = regexp.MustCompile(`(?i)(?:^|[\s"'(\[{])\\Users\\([^\\"'` + "`" + `,;:\])}>\r\n]+(?:'[^\\\s"'` + "`" + `,;:\])}>\r\n]+)*)\\`)
	winHomePathRe         = regexp.MustCompile(`(?i)(?:\\\\\?\\)?[A-Z]:\\Users\\([^\\\s"'` + "`" + `,;:\])}>]+(?:'[^\\\s"'` + "`" + `,;:\])}>]+)*)`)
	winDriveJoinSplitRe   = regexp.MustCompile(`(?i)\s+(?:and|or|to|from|vs)\s+[A-Z]:\\`)
)

// RedactUserHomePath replaces the current OS user's home directory prefix as well as common
// /Users/<name>, /home/<name>, C:\Users\<name>, verbatim \\?\C:\Users\..., and UNC share paths
// (including usernames containing spaces or apostrophes, multiple paths on the same line, and
// repeated username segments such as "OneDrive - <Name>") with "~" so diagnostic reports, error
// strings, and UI status banners never disclose local OS usernames.
func RedactUserHomePath(input string) string {
	s := input
	if s == "" {
		return ""
	}
	var discoveredUsers []string
	addUser := func(u string) {
		u = strings.TrimSpace(strings.Trim(u, `'"`))
		if len(u) < 2 {
			return
		}
		for _, prev := range discoveredUsers {
			if strings.EqualFold(prev, u) {
				return
			}
		}
		discoveredUsers = append(discoveredUsers, u)
	}

	if home, err := os.UserHomeDir(); err == nil {
		home = strings.TrimRight(strings.TrimSpace(home), `/\`)
		if len(home) > 1 {
			if base := filepath.Base(home); base != "" && base != "." && base != string(filepath.Separator) && !strings.EqualFold(base, "root") {
				addUser(base)
			}
			s = replacePathPrefixFold(s, home, "~")
			if slashHome := filepath.ToSlash(home); slashHome != home {
				s = replacePathPrefixFold(s, slashHome, "~")
			}
		}
	}

	// Replace patterns while collecting matched usernames for secondary path-segment scrubbing (e.g. OneDrive - <Name>).
	replaceWithSep := func(re *regexp.Regexp, repl string) {
		s = re.ReplaceAllStringFunc(s, func(m string) string {
			sub := re.FindStringSubmatch(m)
			if len(sub) > 1 {
				cand := sub[1]
				// Guard against greedy swallowing across two space-containing paths on one line
				// when a bare \Users\ appears after an unseparated path.
				if strings.Contains(strings.ToLower(cand), `\users\`) || strings.Contains(strings.ToLower(cand), `/users/`) {
					return m
				}
				if winDriveJoinSplitRe.MatchString(cand) {
					return m
				}
				// Strip trailing single quote if the entire path was single-quoted (e.g. '/Users/alice/').
				addUser(cand)
			}
			return repl
		})
	}

	replaceWithSep(winUNCSepRe, `~\`)
	replaceWithSep(winVerbatimWithSepRe, `~\`)
	replaceWithSep(winHomePathWithSepRe, `~\`)
	s = winBareUsersSepRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := winBareUsersSepRe.FindStringSubmatch(m)
		if len(sub) > 1 {
			addUser(sub[1])
		}
		// Preserve any leading whitespace or opening quote/bracket before \Users\.
		idx := strings.Index(strings.ToLower(m), `\users\`)
		if idx > 0 {
			return m[:idx] + `~\`
		}
		return `~\`
	})

	// Handle unseparated paths (potentially containing spaces up to a known conjunction + next drive path,
	// or single/apostrophe tokens at end-of-line/punctuation).
	s = redactUnseparatedWinPaths(s, addUser)
	s = winUNCRe.ReplaceAllStringFunc(s, func(m string) string {
		if sub := winUNCRe.FindStringSubmatch(m); len(sub) > 1 {
			addUser(sub[1])
		}
		return "~"
	})
	s = winHomePathRe.ReplaceAllStringFunc(s, func(m string) string {
		if sub := winHomePathRe.FindStringSubmatch(m); len(sub) > 1 {
			addUser(sub[1])
		}
		return "~"
	})

	replaceWithSep(unixHomePathWithSepRe, "~/")
	s = unixHomePathRe.ReplaceAllStringFunc(s, func(m string) string {
		if sub := unixHomePathRe.FindStringSubmatch(m); len(sub) > 1 {
			addUser(sub[1])
		}
		return "~"
	})

	// Secondary pass: redact repeated appearances of discovered usernames inside common cloud-sync folders
	// (e.g. "OneDrive - Ann Smith", "Dropbox (Ann Smith)", "iCloud - O'Brien").
	for _, user := range discoveredUsers {
		s = redactRepeatedUserInSyncSegments(s, user)
	}
	return s
}

var winUnseparatedPrefixRe = regexp.MustCompile(`(?i)(?:\\\\\?\\)?[A-Z]:\\Users\\`)

func redactUnseparatedWinPaths(s string, addUser func(string)) string {
	locs := winUnseparatedPrefixRe.FindAllStringIndex(s, -1)
	if len(locs) == 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	cursor := 0
	for i, loc := range locs {
		if loc[0] < cursor {
			continue
		}
		b.WriteString(s[cursor:loc[0]])
		restStart := loc[1]
		limit := len(s)
		if i+1 < len(locs) {
			limit = locs[i+1][0]
		}
		seg := s[restStart:limit]
		// Stop before punctuation/newline/path separator/conjunction preceding the next path.
		end := len(seg)
		for j := 0; j < len(seg); j++ {
			ch := seg[j]
			if ch == '\\' || ch == '/' || ch == '"' || ch == '`' || ch == ',' || ch == ';' || ch == ':' || ch == ']' || ch == ')' || ch == '}' || ch == '>' || ch == '\r' || ch == '\n' {
				end = j
				break
			}
			if ch == '\'' && (j+1 == len(seg) || seg[j+1] == ' ' || seg[j+1] == ',' || seg[j+1] == ';' || seg[j+1] == ')' || seg[j+1] == ']') {
				end = j
				break
			}
		}
		cand := seg[:end]
		trimmedRight := strings.TrimRight(cand, " \t")
		// If followed by another path on the same line, strip trailing connector words ("and", "or", "to", "from", "->").
		if i+1 < len(locs) {
			for _, conn := range []string{" and", " or", " to", " from", " vs", " ->"} {
				low := strings.ToLower(trimmedRight)
				if strings.HasSuffix(low, conn) {
					trimmedRight = strings.TrimRight(trimmedRight[:len(trimmedRight)-len(conn)], " \t")
					break
				}
			}
		}
		if trimmedRight == "" {
			b.WriteString(s[loc[0]:restStart])
			cursor = restStart
			continue
		}
		addUser(trimmedRight)
		b.WriteString("~")
		cursor = restStart + len(trimmedRight)
	}
	b.WriteString(s[cursor:])
	return b.String()
}

func redactRepeatedUserInSyncSegments(s, user string) string {
	if len(user) < 2 {
		return s
	}
	quoted := regexp.QuoteMeta(user)
	re := regexp.MustCompile(`(?i)(\b(?:OneDrive|Dropbox|SharePoint|Google Drive|Box)\s*[-–(]\s*)` + quoted + `(\b|\)|\\|/|$)`)
	return re.ReplaceAllString(s, "${1}~${2}")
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
