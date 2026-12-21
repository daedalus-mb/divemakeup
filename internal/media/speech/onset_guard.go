package speech

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
)

// DefaultOnsetWatchdog is the hard upper bound for an acoustic onset queue pre-lock so a transient
// audio glitch can never permanently deadlock action dispatch (Valen-Team duplex pattern).
const DefaultOnsetWatchdog = 3 * time.Second

const maxOnsetStack = 16

type onsetEntry struct {
	token    uint64
	deadline time.Time
}

// OnsetGuard pre-locks queued automation/reply execution the instant user voice energy starts,
// carrying a monotonic lock token through intent adjudication and auto-expiring after Watchdog.
// Prior unexpired watchdog deadlines are stacked so discarding a spurious TTS echo / click-pop
// onset restores the previous unexpired deadline instead of wiping it.
type OnsetGuard struct {
	mu           sync.Mutex
	stack        []onsetEntry
	token        uint64
	lastClearGen uint64
	clearGen     atomic.Uint64
	watchdog     time.Duration
	nowFn        func() time.Time
}

// NewOnsetGuard constructs an OnsetGuard with a bounded watchdog duration (default 3s).
func NewOnsetGuard(watchdog time.Duration) *OnsetGuard {
	if watchdog <= 0 {
		watchdog = DefaultOnsetWatchdog
	}
	return &OnsetGuard{
		watchdog: watchdog,
		nowFn:    time.Now,
	}
}

func (g *OnsetGuard) syncClearLocked() {
	gen := g.clearGen.Load()
	if gen != g.lastClearGen {
		g.stack = g.stack[:0]
		g.lastClearGen = gen
	}
}

func (g *OnsetGuard) pruneExpiredLocked(now time.Time) {
	if len(g.stack) == 0 {
		return
	}
	kept := g.stack[:0]
	for _, entry := range g.stack {
		if now.Before(entry.deadline) {
			kept = append(kept, entry)
		}
	}
	g.stack = kept
}

// AcquireOnset engages or refreshes the acoustic onset pre-lock and returns its token,
// preserving any prior unexpired watchdog deadlines so DiscardEchoOnset can restore them.
// Returns 0 without modifying the stack if ClearAll races concurrently.
func (g *OnsetGuard) AcquireOnset() uint64 {
	genAtStart := g.clearGen.Load()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.syncClearLocked()
	if g.clearGen.Load() != genAtStart {
		return 0
	}
	now := g.nowFn()
	g.pruneExpiredLocked(now)
	g.token++
	tok := g.token
	if len(g.stack) >= maxOnsetStack {
		copy(g.stack, g.stack[1:])
		g.stack[len(g.stack)-1] = onsetEntry{token: tok, deadline: now.Add(g.watchdog)}
	} else {
		g.stack = append(g.stack, onsetEntry{token: tok, deadline: now.Add(g.watchdog)})
	}
	// If ClearAll ran during AcquireOnset, immediately drop the new entry and return 0.
	if g.clearGen.Load() != genAtStart {
		g.syncClearLocked()
		return 0
	}
	return tok
}

// Watchdog returns the configured onset pre-lock watchdog duration.
func (g *OnsetGuard) Watchdog() time.Duration {
	if g == nil {
		return DefaultOnsetWatchdog
	}
	return g.watchdog
}

// ActiveToken returns the currently active (top-of-stack) unexpired onset token, or 0 if unlocked.
func (g *OnsetGuard) ActiveToken() uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.syncClearLocked()
	g.pruneExpiredLocked(g.nowFn())
	if len(g.stack) == 0 {
		return 0
	}
	return g.stack[len(g.stack)-1].token
}

// Release releases the pre-lock iff token matches the active (latest) lock (stale releases are no-ops).
func (g *OnsetGuard) Release(token uint64) bool {
	if token == 0 {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.syncClearLocked()
	now := g.nowFn()
	g.pruneExpiredLocked(now)
	if len(g.stack) == 0 || g.stack[len(g.stack)-1].token != token {
		return false
	}
	g.stack = g.stack[:0]
	return true
}

// DiscardEchoOnset discards the active onset token when it is classified as TTS echo or a click-pop,
// restoring the previous active unexpired watchdog deadline (if any) rather than wiping it.
// Stale tokens that do not match the active onset return false and leave the guard intact.
func (g *OnsetGuard) DiscardEchoOnset(token uint64) bool {
	if token == 0 {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.syncClearLocked()
	now := g.nowFn()
	g.pruneExpiredLocked(now)
	if len(g.stack) == 0 || g.stack[len(g.stack)-1].token != token {
		return false
	}
	g.stack = g.stack[:len(g.stack)-1]
	g.pruneExpiredLocked(now)
	return true
}

// ClearAll unconditionally clears all active and saved onset deadlines without blocking,
// suitable for <15ms Stop preemption even under mutex contention.
func (g *OnsetGuard) ClearAll() {
	g.clearGen.Add(1)
	if g.mu.TryLock() {
		g.stack = g.stack[:0]
		g.lastClearGen = g.clearGen.Load()
		g.mu.Unlock()
	}
}

// ForceClear unconditionally unlocks (used on session Stop/Reset).
func (g *OnsetGuard) ForceClear() {
	g.ClearAll()
}

// IsLocked reports whether queued actions should hold pending acoustic adjudication,
// automatically expiring entries past their monotonic watchdog deadlines.
func (g *OnsetGuard) IsLocked() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.syncClearLocked()
	g.pruneExpiredLocked(g.nowFn())
	return len(g.stack) > 0
}

// ActiveDeadline returns the currently active onset deadline and true if locked and unexpired.
func (g *OnsetGuard) ActiveDeadline() (time.Time, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.syncClearLocked()
	g.pruneExpiredLocked(g.nowFn())
	if len(g.stack) == 0 {
		return time.Time{}, false
	}
	return g.stack[len(g.stack)-1].deadline, true
}

// VoiceUtteranceAnalysis classifies a user utterance on an internal normalized boundary view
// without ever mutating Raw (preserving URLs, file paths, and code identifiers verbatim).
type VoiceUtteranceAnalysis struct {
	Raw                string
	IsStandaloneStop   bool
	IsShortBackchannel bool
	HasRevisionCue     bool
	RevisedInstruction string
}

var (
	// zhResetRevisionCues are mid-flight self-correction markers whose trailing clause supersedes
	// the immediately preceding phrase inside the same utterance.
	zhResetRevisionCues = []string{
		"不是这个", "不对", "不是", "说错了", "搞错了", "算了", "等等", "等一下", "等会", "重来", "重新来",
	}

	// zhReplaceRevisionCues mark in-place replacements; keep the whole trimmed utterance when no
	// later reset cue exists so target nouns (e.g. "把背景改成蓝色") are never stripped.
	zhReplaceRevisionCues = []string{
		"改成", "换成", "换个", "先别", "别点", "重新",
	}

	enResetRevisionCues = []string{
		"no wait", "never mind", "nevermind", "scratch that", "i meant", "hold on",
		"actually", "wait", "no",
	}

	enReplaceRevisionCues = []string{
		"change that", "instead",
	}

	zhRevisionCues = []string{
		"不对", "不是", "说错了", "搞错了", "改成", "换个", "换成", "等一下", "等会", "先别", "别点", "算了", "等等", "重来", "重新",
	}

	// zhFalsePositiveSubstrings prevent interrogatives from false-firing as self-corrections.
	zhFalsePositiveSubstrings = []string{
		"是不是", "对不对", "行不行", "好不好", "能不能",
	}

	zhStandaloneStops = map[string]struct{}{
		"停": {}, "停止": {}, "停下": {}, "别动": {}, "暂停": {}, "取消": {},
	}

	enStandaloneStops = map[string]struct{}{
		"stop": {}, "halt": {}, "cancel": {}, "abort": {},
	}

	standaloneStopModifiers = map[string]struct{}{
		"please": {}, "now": {},
	}

	standaloneBackchannels = map[string]struct{}{
		// Chinese brief listener acknowledgments
		"嗯": {}, "嗯嗯": {}, "哦": {}, "哦哦": {}, "嗯哼": {},
		"好": {}, "好的": {}, "行": {}, "对": {}, "对对": {},
		"明白": {}, "明白了": {}, "知道了": {}, "收到": {},
		// English brief listener acknowledgments
		"ok": {}, "okay": {}, "uh-huh": {}, "uh huh": {},
		"mm-hmm": {}, "mm hmm": {}, "mhm": {},
		"yeah": {}, "yep": {}, "got it": {}, "i see": {}, "aha": {},
	}
)

// AnalyzeVoiceUtterance inspects raw transcript text non-destructively using an internal
// normalized boundary view (masking URLs, file paths, and code identifiers during cue scanning).
// Raw is always returned verbatim.
func AnalyzeVoiceUtterance(raw string) VoiceUtteranceAnalysis {
	out := VoiceUtteranceAnalysis{Raw: raw}
	if strings.TrimSpace(raw) == "" {
		return out
	}

	// Mask URLs, file paths, and code identifiers in an internal rune-aligned scan buffer so
	// tokens like https://dive.makeup/docs/stop or /tmp/actually_wait.go never trigger cues and
	// original byte/rune offsets stay aligned with raw.
	masked := maskProtectedTokens(raw)

	hasCue, revised := detectRevisionCueAndTail(raw, masked)
	out.HasRevisionCue = hasCue
	if hasCue {
		out.RevisedInstruction = revised
	}

	if isStandaloneStopView(masked) {
		out.IsStandaloneStop = true
		return out
	}

	if !out.HasRevisionCue && isShortBackchannelView(masked) {
		out.IsShortBackchannel = true
	}
	return out
}

// ContainsRevisionCue reports whether partial transcript text ends with or signals a bilingual
// mid-utterance self-correction, instructing VAD/endpointing to extend the silence window rather
// than committing a half-revised instruction (Valen-Team voice-flow pattern).
func ContainsRevisionCue(partialTranscript string) bool {
	if strings.TrimSpace(partialTranscript) == "" {
		return false
	}
	masked := maskProtectedTokens(partialTranscript)
	hasCue, _ := detectRevisionCueAndTail(partialTranscript, masked)
	return hasCue
}

// EffectiveSilenceDeadline extends baseSilence when the partial transcript contains a revision cue.
func EffectiveSilenceDeadline(baseSilence time.Duration, partialTranscript string) time.Duration {
	if baseSilence <= 0 {
		baseSilence = 320 * time.Millisecond
	}
	if ContainsRevisionCue(partialTranscript) {
		ext := baseSilence * 2
		if ext < 750*time.Millisecond {
			ext = 750 * time.Millisecond
		}
		if ext > 1800*time.Millisecond {
			ext = 1800 * time.Millisecond
		}
		return ext
	}
	return baseSilence
}

// MergeRevisedGoal combines previousGoal, newUtterance, and completedSteps non-destructively,
// preserving completed steps context and inserting a clean boundary separator (" | ") ONLY
// between glued segments so revision particles never fuse into adjacent words or URLs/paths.
func MergeRevisedGoal(previousGoal, newUtterance string, completedSteps []string) string {
	prev := strings.TrimSpace(previousGoal)
	next := strings.TrimSpace(newUtterance)

	var steps []string
	hasCJK := containsCJKRune(prev) || containsCJKRune(next)
	for _, s := range completedSteps {
		clean := strings.TrimSpace(s)
		if clean == "" {
			continue
		}
		if containsCJKRune(clean) {
			hasCJK = true
		}
		steps = append(steps, clean)
	}

	var core string
	switch {
	case prev == "":
		core = next
	case next == "":
		core = prev
	default:
		if needsBoundarySeparator(prev, next) {
			core = prev + " | " + next
		} else {
			core = prev + next
		}
	}

	if len(steps) == 0 {
		return core
	}
	label := "Completed: "
	if hasCJK {
		label = "已完成: "
	}
	prefix := label + strings.Join(steps, " | ")
	if core == "" {
		return prefix
	}
	return prefix + " | " + core
}

func needsBoundarySeparator(prev, next string) bool {
	if prev == "" || next == "" {
		return false
	}
	lastRune, _ := utf8.DecodeLastRuneInString(prev)
	firstRune, _ := utf8.DecodeRuneInString(next)
	if isBoundaryRune(lastRune) || isBoundaryRune(firstRune) {
		return false
	}
	return true
}

func isBoundaryRune(r rune) bool {
	if unicode.IsSpace(r) {
		return true
	}
	switch r {
	case '|', ';', '；', ',', '，', '.', '。', ':', '：', '!', '！', '?', '？', '、', '\n', '\t':
		return true
	default:
		return false
	}
}

func containsCJKRune(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
			unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
			return true
		}
	}
	return false
}

// maskProtectedTokens replaces URLs, file paths, and identifier-like tokens (containing '/', '\\',
// '_', or internal '.') with equal-byte-length neutral 'x' placeholders (ASCII) inside a scan view
// so byte offsets stay aligned with raw for safe non-mutating slicing.
func maskProtectedTokens(raw string) string {
	b := []byte(raw)
	n := len(b)
	i := 0
	for i < n {
		r, size := utf8.DecodeRune(b[i:])
		if unicode.IsSpace(r) || isDelimiterPunct(r) || isCJKRune(r) {
			i += size
			continue
		}
		// Find contiguous non-whitespace, non-CJK, non-punctuation span.
		start := i
		for i < n {
			rn, sz := utf8.DecodeRune(b[i:])
			if unicode.IsSpace(rn) || isDelimiterPunct(rn) || isCJKRune(rn) {
				break
			}
			i += sz
		}
		if i == start {
			i += size
			continue
		}
		tok := string(b[start:i])
		if isProtectedToken(tok) {
			for k := start; k < i; k++ {
				b[k] = 'x'
			}
		}
	}
	return string(b)
}

func isDelimiterPunct(r rune) bool {
	switch r {
	case ',', '，', '。', '!', '！', '?', '？', ';', '；', '、', '(', ')', '（', '）', '[', ']', '"', '“', '”', '\'', '‘', '’':
		return true
	default:
		return false
	}
}

func isProtectedToken(tok string) bool {
	lower := strings.ToLower(tok)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "file://") || strings.HasPrefix(lower, "ws://") ||
		strings.HasPrefix(lower, "wss://") {
		return true
	}
	if strings.ContainsRune(tok, '/') || strings.ContainsRune(tok, '\\') || strings.ContainsRune(tok, '_') {
		return true
	}
	// Dotted identifier/domain/filename (e.g. dive.makeup, main.go), ignoring trailing sentence period.
	trimmed := strings.TrimRight(tok, ".")
	if strings.ContainsRune(trimmed, '.') && !strings.HasPrefix(trimmed, ".") {
		return true
	}
	return false
}

func isCJKRune(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}

func isStandaloneStopView(masked string) bool {
	cleaned := strings.TrimFunc(masked, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r)
	})
	if cleaned == "" {
		return false
	}
	// Split on clause punctuation (comma/semicolon/slash/etc.) to permit pure compound stops like "停，别动".
	clauses := strings.FieldsFunc(cleaned, func(r rune) bool {
		switch r {
		case ',', '，', '。', '.', '!', '！', '?', '？', ';', '；', '、', ':':
			return true
		default:
			return false
		}
	})
	if len(clauses) == 0 {
		return false
	}
	sawStop := false
	for _, cl := range clauses {
		seg := strings.TrimSpace(cl)
		if seg == "" {
			continue
		}
		lower := strings.ToLower(seg)
		if _, ok := zhStandaloneStops[seg]; ok {
			sawStop = true
			continue
		}
		// Allow simple concatenated Chinese stop repetitions such as "停停" or "停下别动".
		if isPureZHStopSequence(seg) {
			sawStop = true
			continue
		}
		words := strings.Fields(lower)
		if len(words) == 0 {
			continue
		}
		segHasStop := false
		for _, w := range words {
			w = strings.TrimFunc(w, func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) })
			if w == "" {
				continue
			}
			if _, ok := enStandaloneStops[w]; ok {
				segHasStop = true
				sawStop = true
				continue
			}
			if _, ok := standaloneStopModifiers[w]; ok {
				continue
			}
			return false
		}
		if !segHasStop {
			return false
		}
	}
	return sawStop
}

func isPureZHStopSequence(s string) bool {
	if s == "" {
		return false
	}
	// Greedy match only exact zhStandaloneStops tokens (longest first: 2-rune before 1-rune).
	ordered := []string{"停止", "停下", "别动", "暂停", "取消", "停"}
	rem := s
	matched := 0
	for rem != "" {
		hit := false
		for _, tok := range ordered {
			if strings.HasPrefix(rem, tok) {
				rem = strings.TrimPrefix(rem, tok)
				matched++
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	return matched > 0
}

func isShortBackchannelView(masked string) bool {
	cleaned := strings.TrimFunc(masked, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r)
	})
	if cleaned == "" {
		return false
	}
	if len([]rune(cleaned)) > 16 {
		return false
	}
	clauses := strings.FieldsFunc(cleaned, func(r rune) bool {
		switch r {
		case ',', '，', '。', '.', '!', '！', '?', '？', ';', '；', '、':
			return true
		default:
			return false
		}
	})
	if len(clauses) == 0 {
		return false
	}
	alnumCount := 0
	sawBackchannel := false
	for _, cl := range clauses {
		seg := strings.ToLower(strings.TrimSpace(cl))
		if seg == "" {
			continue
		}
		if _, ok := standaloneBackchannels[seg]; !ok {
			return false
		}
		sawBackchannel = true
		for _, r := range seg {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				alnumCount++
			}
		}
	}
	return sawBackchannel && alnumCount > 0 && alnumCount <= 12
}

func detectRevisionCueAndTail(raw, masked string) (bool, string) {
	// Scrub Chinese interrogative false-positives ("是不是", "对不对", ...) from an internal copy only.
	scanZH := masked
	for _, fp := range zhFalsePositiveSubstrings {
		if strings.Contains(scanZH, fp) {
			scanZH = strings.ReplaceAll(scanZH, fp, strings.Repeat("x", len(fp)))
		}
	}

	// Track the furthest clause-reset cue match end offset (in bytes inside masked, aligned with raw).
	resetMatched := false
	lastResetEnd := -1

	// Chinese reset cues (byte offsets align 1:1 with raw because masking uses equal-length ASCII bytes).
	for _, cue := range zhResetRevisionCues {
		idx := 0
		for {
			pos := strings.Index(scanZH[idx:], cue)
			if pos < 0 {
				break
			}
			end := idx + pos + len(cue)
			resetMatched = true
			if end > lastResetEnd {
				lastResetEnd = end
			}
			idx = end
		}
	}

	// English reset cues with ASCII word-boundary checks (ASCII-only lowercasing preserves byte offsets).
	lowerASCII := asciiLowerCopy(masked)
	for _, cue := range enResetRevisionCues {
		requireTrailingSpaceOrPunct := cue == "no"
		idx := 0
		for {
			pos := strings.Index(lowerASCII[idx:], cue)
			if pos < 0 {
				break
			}
			start := idx + pos
			end := start + len(cue)
			if isEnglishCueBoundary(lowerASCII, start, end, requireTrailingSpaceOrPunct) {
				resetMatched = true
				if end > lastResetEnd {
					lastResetEnd = end
				}
			}
			idx = end
		}
	}

	if resetMatched {
		tail := ""
		if lastResetEnd >= 0 && lastResetEnd < len(raw) {
			tail = strings.TrimLeftFunc(raw[lastResetEnd:], func(r rune) bool {
				return unicode.IsSpace(r) || r == ',' || r == '，' || r == '。' || r == '、' || r == ':' || r == '：' || r == ';' || r == '；' || r == '!' || r == '！' || r == '-' || r == '—'
			})
			tail = strings.TrimSpace(tail)
		}
		return true, tail
	}

	// Inline replacement cues (e.g. "把背景改成蓝色" or "open docs instead").
	for _, cue := range zhReplaceRevisionCues {
		if strings.Contains(scanZH, cue) {
			return true, strings.TrimSpace(raw)
		}
	}
	for _, cue := range enReplaceRevisionCues {
		idx := 0
		for {
			pos := strings.Index(lowerASCII[idx:], cue)
			if pos < 0 {
				break
			}
			start := idx + pos
			end := start + len(cue)
			if isEnglishCueBoundary(lowerASCII, start, end, false) {
				return true, strings.TrimSpace(raw)
			}
			idx = end
		}
	}

	// Backwards-compatibility check against full zhRevisionCues list.
	for _, cue := range zhRevisionCues {
		if strings.Contains(scanZH, cue) {
			return true, strings.TrimSpace(raw)
		}
	}
	return false, ""
}

// asciiLowerCopy lowercases only ASCII A-Z bytes so byte offsets always match raw 1:1.
func asciiLowerCopy(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

func isEnglishCueBoundary(s string, start, end int, requireFollower bool) bool {
	if start > 0 {
		prev, _ := utf8.DecodeLastRuneInString(s[:start])
		if isASCIILetterOrDigit(prev) || prev == '\'' {
			return false
		}
	}
	if end >= len(s) {
		return !requireFollower
	}
	next, _ := utf8.DecodeRuneInString(s[end:])
	if isASCIILetterOrDigit(next) || next == '\'' {
		return false
	}
	if requireFollower {
		return unicode.IsSpace(next) || next == ',' || next == ';' || next == ':' || next == '，' || next == '、'
	}
	return true
}

func isASCIILetterOrDigit(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}
