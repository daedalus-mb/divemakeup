package telemetry

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxDiscoveredUsers = 16
)

// commonGenericUsers are excluded from context-free bare-word secondary scrubbing so
// machines whose OS account is named e.g. "user" or "admin" do not corrupt ordinary logs
// like "user denied" into "~ denied". They are still redacted inside filesystem paths,
// cloud-sync folder names ("OneDrive - user"), and explicit attribution ("sent by user").
var commonGenericUsers = map[string]struct{}{
	"user":          {},
	"admin":         {},
	"administrator": {},
	"runner":        {},
	"guest":         {},
	"owner":         {},
	"me":            {},
	"ai":            {},
	"dev":           {},
	"test":          {},
	"app":           {},
	"bin":           {},
	"lib":           {},
	"tmp":           {},
	"var":           {},
	"opt":           {},
	"sys":           {},
	"etc":           {},
}

func isCommonGenericUser(user string) bool {
	_, ok := commonGenericUsers[strings.ToLower(strings.TrimSpace(user))]
	return ok
}

var (
	// Allow internal apostrophes (e.g. /Users/o'brien/docs) while excluding closing-quote delimiters
	// at the boundary; also cover Windows UNC shares (\\Host\Users\Name, \\?\UNC\Host\c$\Users\Name),
	// verbatim paths, bare \Users\<name>\ prefixes, and ~username/ shorthand without greedily
	// swallowing two paths on one line or mutating URL paths containing "://".
	unixHomePathWithSepRe  = regexp.MustCompile(`/(?:Users|home)/([^/"'` + "`" + `,;:\])}>\r\n]+(?:'[^/\s"'` + "`" + `,;:\])}>\r\n]+)*)/`)
	unixHomePathRe         = regexp.MustCompile(`/(?:Users|home)/([^/\s"'` + "`" + `,;:\])}>]+(?:'[^/\s"'` + "`" + `,;:\])}>]+)*)`)
	tildeHomePathWithSepRe = regexp.MustCompile(`~([^\s/"'` + "`" + `,;:\])}>\r\n]+)/`)
	winUNCSepRe            = regexp.MustCompile(`(?i)(?:\\\\\?\\UNC\\|\\\\)[^\\\s"'` + "`" + `,;:\])}>\r\n]+\\(?:[A-Z]\$\\)?Users\\([^\\"'` + "`" + `,;:\])}>\r\n]+(?:'[^\\\s"'` + "`" + `,;:\])}>\r\n]+)*)\\`)
	winUNCRe               = regexp.MustCompile(`(?i)(?:\\\\\?\\UNC\\|\\\\)[^\\\s"'` + "`" + `,;:\])}>\r\n]+\\(?:[A-Z]\$\\)?Users\\([^\\\s"'` + "`" + `,;:\])}>\r\n]+(?:'[^\\\s"'` + "`" + `,;:\])}>\r\n]+)*)`)
	winVerbatimWithSepRe   = regexp.MustCompile(`(?i)\\\\\?\\[A-Z]:\\Users\\([^\\"'` + "`" + `,;:\])}>\r\n]+(?:'[^\\\s"'` + "`" + `,;:\])}>\r\n]+)*)\\`)
	winHomePathWithSepRe   = regexp.MustCompile(`(?i)[A-Z]:\\Users\\([^\\"'` + "`" + `,;:\])}>\r\n]+(?:'[^\\\s"'` + "`" + `,;:\])}>\r\n]+)*)\\`)
	winBareUsersSepRe      = regexp.MustCompile(`(?i)(?:^|[\s"'(\[{])\\Users\\([^\\"'` + "`" + `,;:\])}>\r\n]+(?:'[^\\\s"'` + "`" + `,;:\])}>\r\n]+)*)\\`)
	winHomePathRe          = regexp.MustCompile(`(?i)(?:\\\\\?\\)?[A-Z]:\\Users\\([^\\\s"'` + "`" + `,;:\])}>]+(?:'[^\\\s"'` + "`" + `,;:\])}>]+)*)`)
	winDriveJoinSplitRe    = regexp.MustCompile(`(?i)\s+(?:and|or|to|from|vs)\s+[A-Z]:\\`)
)

// RedactUserHomePath replaces the current OS user's home directory prefix as well as common
// /Users/<name>, /home/<name>, ~<name>/, C:\Users\<name>, verbatim \\?\C:\Users\..., and UNC share
// paths (including usernames containing spaces or apostrophes, multiple paths on the same line, and
// repeated username segments such as "OneDrive - <Name>") with "~" so diagnostic reports, error
// strings, and UI status banners never disclose local OS usernames.
//
// Precision & safety bounds:
//   - Non-ASCII usernames require >= 2 Unicode runes (avoids single-rune CJK false hits like "周").
//   - ASCII usernames enforce ASCII-alphanumeric boundaries on secondary scrubbing (redacts
//     "是ann的文件" without corrupting "annual" or "Linux").
//   - URL paths (containing "://") and "~/" templates are left untouched.
//   - Only the actual os.UserHomeDir() is treated as a non-standard home prefix (never blind
//     /var/lib/<service> or D:\Profiles\Public).
//   - Secondary scrubbing scans the full string with zero per-call regexp.Compile overhead so
//     usernames past 64 KiB are always redacted.
//   - Generic English/system usernames (e.g. "user", "admin", "test") are excluded from bare
//     context-free scrubbing while still redacted in paths, sync folders, and attribution phrases.
func RedactUserHomePath(input string) string {
	s := input
	if s == "" {
		return ""
	}
	var discoveredUsers []string
	addUser := func(u string) {
		if len(discoveredUsers) >= maxDiscoveredUsers {
			return
		}
		u = strings.TrimSpace(strings.Trim(u, `'"`))
		if utf8.RuneCountInString(u) < 2 {
			return
		}
		low := strings.ToLower(u)
		if low == "root" || low == "public" || low == "default" || low == "shared" {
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

	// Replace patterns while collecting matched usernames for secondary scrubbing.
	replaceWithSep := func(re *regexp.Regexp, repl string, skipURL bool) {
		locs := re.FindAllStringSubmatchIndex(s, -1)
		if len(locs) == 0 {
			return
		}
		var b strings.Builder
		b.Grow(len(s))
		cursor := 0
		for _, loc := range locs {
			start, end := loc[0], loc[1]
			if start < cursor {
				continue
			}
			if skipURL && isInsideURLPath(s, start) {
				continue
			}
			if len(loc) >= 4 && loc[2] >= 0 && loc[3] >= 0 {
				cand := s[loc[2]:loc[3]]
				// Guard against greedy swallowing across two space-containing paths on one line
				// when a bare \Users\ appears after an unseparated path.
				if strings.Contains(strings.ToLower(cand), `\users\`) || strings.Contains(strings.ToLower(cand), `/users/`) {
					continue
				}
				if winDriveJoinSplitRe.MatchString(cand) {
					continue
				}
				addUser(cand)
			}
			b.WriteString(s[cursor:start])
			b.WriteString(repl)
			cursor = end
		}
		b.WriteString(s[cursor:])
		s = b.String()
	}

	replaceWithSep(winUNCSepRe, `~\`, false)
	replaceWithSep(winVerbatimWithSepRe, `~\`, false)
	replaceWithSep(winHomePathWithSepRe, `~\`, false)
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

	// Unix paths (skip URL paths like https://host/home/alice/doc).
	replaceWithSep(unixHomePathWithSepRe, "~/", true)
	s = replaceSubmatchSkipURL(s, unixHomePathRe, "~", addUser)

	// ~username/ shorthand (excludes ~/ templates, URL paths, and mid-word tildes).
	s = redactTildeUsernamePaths(s, addUser)

	if len(discoveredUsers) == 0 {
		return s
	}

	// Secondary pass (full-string, zero dynamic regexp compilation):
	//  1. Cloud-sync folders (e.g. "OneDrive - Ann Smith", "Dropbox (Ann Smith)", "iCloud - O'Brien")
	//     and explicit attribution phrases (e.g. "sent by user").
	//  2. Merged spelling variants (spaces/dots removed, >= 4 runes) strictly in path/sync/attribution contexts.
	//  3. Boundary-enforced bare-word scrubbing of non-generic discovered usernames
	//     (e.g. "是ann的文件" without touching "annual"/"Linux" or corrupting "user denied").
	variantsUsed := 0
	for _, user := range discoveredUsers {
		s = redactUserInContext(s, user, false)
		if merged := mergedUserVariant(user); merged != "" && variantsUsed < maxDiscoveredUsers {
			variantsUsed++
			s = redactUserInContext(s, merged, true)
		}
		if !isCommonGenericUser(user) {
			s = redactUserWithASCIIBoundary(s, user)
		}
	}
	return s
}

func replaceSubmatchSkipURL(s string, re *regexp.Regexp, repl string, addUser func(string)) string {
	locs := re.FindAllStringSubmatchIndex(s, -1)
	if len(locs) == 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	cursor := 0
	for _, loc := range locs {
		start, end := loc[0], loc[1]
		if start < cursor {
			continue
		}
		if isInsideURLPath(s, start) {
			continue
		}
		if len(loc) >= 4 && loc[2] >= 0 && loc[3] >= 0 {
			addUser(s[loc[2]:loc[3]])
		}
		b.WriteString(s[cursor:start])
		b.WriteString(repl)
		cursor = end
	}
	b.WriteString(s[cursor:])
	return b.String()
}

func redactTildeUsernamePaths(s string, addUser func(string)) string {
	locs := tildeHomePathWithSepRe.FindAllStringSubmatchIndex(s, -1)
	if len(locs) == 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	cursor := 0
	for _, loc := range locs {
		start, end := loc[0], loc[1]
		if start < cursor {
			continue
		}
		if start > 0 && !isTildeLeftBoundary(s[start-1]) {
			continue
		}
		if isInsideURLPath(s, start) {
			continue
		}
		if len(loc) >= 4 && loc[2] >= 0 && loc[3] >= 0 {
			addUser(s[loc[2]:loc[3]])
		}
		b.WriteString(s[cursor:start])
		b.WriteString("~/")
		cursor = end
	}
	b.WriteString(s[cursor:])
	return b.String()
}

func isTildeLeftBoundary(b byte) bool {
	if isASCIIAlnum(b) || b == '/' || b == '.' || b == '_' {
		return false
	}
	return true
}

func isInsideURLPath(s string, matchStart int) bool {
	tokStart := matchStart
	for tokStart > 0 {
		switch s[tokStart-1] {
		case ' ', '\t', '\r', '\n', '"', '\'', '`', '(', '[', '{', '<', ',', ';':
			goto check
		}
		tokStart--
	}
check:
	prefix := s[tokStart:matchStart]
	idx := strings.Index(prefix, "://")
	if idx < 0 {
		return false
	}
	// Require non-empty scheme and authority host before the path (so "https://host/home/alice" skips).
	if idx == 0 {
		return false
	}
	afterScheme := prefix[idx+3:]
	return len(afterScheme) > 0 && afterScheme[0] != '/'
}

func isASCIIAlnum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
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

var (
	syncProviderWords = [][]string{
		{"onedrive"},
		{"dropbox"},
		{"sharepoint"},
		{"google", "drive"},
		{"box"},
		{"icloud"},
	}
	strictAttributionWords = [][]string{
		{"sent", "by"},
		{"created", "by"},
		{"owned", "by"},
		{"modified", "by"},
	}
	broadContextWords = [][]string{
		{"by"},
		{"from"},
		{"for"},
		{"owner"},
		{"user"},
		{"author"},
	}
)

func isAllASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func asciiLowerByte(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func asciiUpperByte(b byte) byte {
	if b >= 'a' && b <= 'z' {
		return b - ('a' - 'A')
	}
	return b
}

func toLowerASCII(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			out := make([]byte, len(s))
			copy(out, s[:i])
			for j := i; j < len(s); j++ {
				out[j] = asciiLowerByte(s[j])
			}
			return string(out)
		}
	}
	return s
}

func findNextFoldMatch(s string, from int, needleLower string, needleASCII bool) (int, int, bool) {
	if needleLower == "" || from >= len(s) {
		return 0, 0, false
	}
	if needleASCII {
		n := len(needleLower)
		if from+n > len(s) {
			return 0, 0, false
		}
		firstL := needleLower[0]
		firstU := asciiUpperByte(firstL)
		limit := len(s) - n
		for i := from; i <= limit; i++ {
			c := s[i]
			if c != firstL && c != firstU {
				continue
			}
			matched := true
			for j := 1; j < n; j++ {
				if asciiLowerByte(s[i+j]) != needleLower[j] {
					matched = false
					break
				}
			}
			if matched {
				return i, i + n, true
			}
		}
		return 0, 0, false
	}
	firstNR, firstNSize := utf8.DecodeRuneInString(needleLower)
	firstNR = unicode.ToLower(firstNR)
	for i := from; i < len(s); {
		sr, sSize := utf8.DecodeRuneInString(s[i:])
		if unicode.ToLower(sr) == firstNR {
			si := i + sSize
			ni := firstNSize
			matched := true
			for ni < len(needleLower) {
				if si >= len(s) {
					matched = false
					break
				}
				r1, sz1 := utf8.DecodeRuneInString(s[si:])
				r2, sz2 := utf8.DecodeRuneInString(needleLower[ni:])
				if unicode.ToLower(r1) != unicode.ToLower(r2) {
					matched = false
					break
				}
				si += sz1
				ni += sz2
			}
			if matched {
				return i, si, true
			}
		}
		i += sSize
	}
	return 0, 0, false
}

func skipSpacesTabsBack(s string, pos int) int {
	for pos > 0 && (s[pos-1] == ' ' || s[pos-1] == '\t') {
		pos--
	}
	return pos
}

func matchWordsBefore(s string, end int, words []string) bool {
	for i := len(words) - 1; i >= 0; i-- {
		w := words[i]
		if end < len(w) {
			return false
		}
		start := end - len(w)
		for j := 0; j < len(w); j++ {
			if asciiLowerByte(s[start+j]) != w[j] {
				return false
			}
		}
		if i > 0 {
			p := skipSpacesTabsBack(s, start)
			if p == start {
				return false
			}
			end = p
		} else {
			return start == 0 || !isASCIIAlnum(s[start-1])
		}
	}
	return false
}

func matchSyncPrefixBefore(s string, pos int) bool {
	p := skipSpacesTabsBack(s, pos)
	if p == 0 {
		return false
	}
	switch {
	case s[p-1] == '-' || s[p-1] == '(':
		p--
	case p >= 3 && s[p-3] == 0xE2 && s[p-2] == 0x80 && s[p-1] == 0x93: // U+2013 en-dash '–'
		p -= 3
	default:
		return false
	}
	p = skipSpacesTabsBack(s, p)
	for _, words := range syncProviderWords {
		if matchWordsBefore(s, p, words) {
			return true
		}
	}
	return false
}

func matchStrictAttributionBefore(s string, pos int) bool {
	p := skipSpacesTabsBack(s, pos)
	if p == pos {
		return false
	}
	for _, words := range strictAttributionWords {
		if matchWordsBefore(s, p, words) {
			return true
		}
	}
	return false
}

func matchBroadContextBefore(s string, pos int) bool {
	if pos > 0 && (s[pos-1] == '/' || s[pos-1] == '\\') {
		return true
	}
	p := skipSpacesTabsBack(s, pos)
	if p == pos {
		return false
	}
	for _, words := range broadContextWords {
		if matchWordsBefore(s, p, words) {
			return true
		}
	}
	return false
}

// redactUserInContext replaces occurrences of user preceded by cloud-sync folder prefixes
// ("OneDrive - ", "Dropbox (", etc.), explicit attribution phrases ("sent by ", "created by ", etc.),
// and—when includeBroadCtx is true for merged multi-word variants—short prepositions or path separators.
// Uses zero regexp.Compile calls and scans the complete string with lazy buffer allocation.
func redactUserInContext(s, user string, includeBroadCtx bool) string {
	if utf8.RuneCountInString(user) < 2 {
		return s
	}
	ascii := isAllASCII(user)
	needle := user
	if ascii {
		needle = toLowerASCII(user)
	}
	var b strings.Builder
	cursor := 0
	searchFrom := 0
	replaced := false
	for {
		start, end, ok := findNextFoldMatch(s, searchFrom, needle, ascii)
		if !ok {
			break
		}
		if end < len(s) && isASCIIAlnum(s[end]) {
			searchFrom = start + 1
			continue
		}
		hit := matchSyncPrefixBefore(s, start)
		if !hit && !isInsideURLPath(s, start) {
			hit = matchStrictAttributionBefore(s, start) || (includeBroadCtx && matchBroadContextBefore(s, start))
		}
		if !hit {
			searchFrom = start + 1
			continue
		}
		if !replaced {
			b.Grow(len(s))
			replaced = true
		}
		b.WriteString(s[cursor:start])
		b.WriteByte('~')
		cursor = end
		searchFrom = end
	}
	if !replaced {
		return s
	}
	b.WriteString(s[cursor:])
	return b.String()
}

// mergedUserVariant returns the compact form of user with spaces and dots removed
// (e.g. "Ann Smith" -> "AnnSmith", "jane.doe" -> "janedoe") when it differs from user
// and has length >= 4 runes.
func mergedUserVariant(user string) string {
	if !strings.ContainsAny(user, " \t.") {
		return ""
	}
	var b strings.Builder
	b.Grow(len(user))
	for _, r := range user {
		if r == ' ' || r == '\t' || r == '.' {
			continue
		}
		b.WriteRune(r)
	}
	merged := b.String()
	if merged == "" || strings.EqualFold(merged, user) || utf8.RuneCountInString(merged) < 4 {
		return ""
	}
	return merged
}

func redactUserWithASCIIBoundary(s, user string) string {
	if utf8.RuneCountInString(user) < 2 {
		return s
	}
	ascii := isAllASCII(user)
	needle := user
	if ascii {
		needle = toLowerASCII(user)
	}
	var b strings.Builder
	cursor := 0
	searchFrom := 0
	replaced := false
	for {
		start, end, ok := findNextFoldMatch(s, searchFrom, needle, ascii)
		if !ok {
			break
		}
		leftOK := start == 0 || !isASCIIAlnum(s[start-1])
		rightOK := end == len(s) || !isASCIIAlnum(s[end])
		if !leftOK || !rightOK || isInsideURLPath(s, start) {
			searchFrom = start + 1
			continue
		}
		if !replaced {
			b.Grow(len(s))
			replaced = true
		}
		b.WriteString(s[cursor:start])
		b.WriteByte('~')
		cursor = end
		searchFrom = end
	}
	if !replaced {
		return s
	}
	b.WriteString(s[cursor:])
	return b.String()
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
		if isInsideURLPath(s, matchStart) || (matchStart > 0 && isASCIIAlnum(s[matchStart-1])) {
			b.WriteString(s[i : matchStart+1])
			i = matchStart + 1
			continue
		}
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
