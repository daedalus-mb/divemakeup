package skills

import (
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	// MaxSummaryDescBytes keeps Stage 0 Progressive Disclosure catalog entries strictly under ~40 tokens.
	MaxSummaryDescBytes = 110
)

// CatalogSummary is a compact (<40-token) Progressive Disclosure Stage 0 entry.
type CatalogSummary struct {
	Name          string        `json:"name"`
	ShortDesc     string        `json:"short_desc"`
	ExecutionMode ExecutionMode `json:"execution_mode"`
	Trust         TrustTier     `json:"trust"`
	Verified      bool          `json:"verified"`
	AppMatched    bool          `json:"app_matched"`
	StepCount     int           `json:"step_count"`
}

// CompactLine formats one low-token Stage 0 catalog entry for LLM prompt disclosure.
func (c CatalogSummary) CompactLine() string {
	return fmt.Sprintf("- %s [%s]: %s", c.Name, c.ExecutionMode, c.ShortDesc)
}

// MatchContext supplies OS, active window, and optional user intent query to the two-stage matcher.
type MatchContext struct {
	OS               string
	ActiveWindow     domain.WindowIdentity
	Query            string
	IncludeOtherApps bool // When true, non-matching apps are still scored (useful for manual browse UI).
	MaxResults       int  // Optional cap (default 8).
}

// MatchCandidate is a ranked Stage 1 Progressive Disclosure candidate.
type MatchCandidate struct {
	Document      *SkillDocument `json:"-"`
	Name          string         `json:"name"`
	ShortDesc     string         `json:"short_desc"`
	ExecutionMode ExecutionMode  `json:"execution_mode"`
	Trust         TrustTier      `json:"trust"`
	Verified      bool           `json:"verified"`
	AppMatched    bool           `json:"app_matched"`
	AutoEligible  bool           `json:"auto_eligible"`
	Score         float64        `json:"score"`
}

// MatchesOS checks whether doc supports goos (case-insensitive).
func MatchesOS(doc *SkillDocument, goos string) bool {
	if doc == nil {
		return false
	}
	target := strings.ToLower(strings.TrimSpace(goos))
	if target == "" {
		target = runtime.GOOS
	}
	for _, osName := range doc.Desktop.OS {
		if strings.EqualFold(strings.TrimSpace(osName), target) {
			return true
		}
	}
	return false
}

// MatchesAppRule deterministically matches win against rule using exact case-insensitive
// bundle ID / executable / WM_CLASS matching and literal substring matching on TitlePatterns
// (strictly zero regex to guarantee zero ReDoS surface).
func MatchesAppRule(rule AppMatchRule, win domain.WindowIdentity) bool {
	appID := strings.ToLower(strings.TrimSpace(win.AppID))
	appBase := strings.ToLower(strings.TrimSpace(filepath.Base(strings.ReplaceAll(win.AppID, `\`, "/"))))
	appBaseNoExe := strings.TrimSuffix(appBase, ".exe")
	titleLower := strings.ToLower(strings.TrimSpace(win.Title))

	if appID != "" {
		for _, bid := range rule.BundleIDs {
			if strings.EqualFold(strings.TrimSpace(bid), appID) {
				return true
			}
		}
		for _, exe := range rule.Executables {
			norm := strings.ToLower(strings.TrimSpace(exe))
			if norm == "" {
				continue
			}
			if appID == norm || appBase == norm || appBaseNoExe == strings.TrimSuffix(norm, ".exe") {
				return true
			}
		}
		for _, wm := range rule.WMClasses {
			norm := strings.ToLower(strings.TrimSpace(wm))
			if norm != "" && (appID == norm || appBase == norm || appBaseNoExe == norm) {
				return true
			}
		}
	}

	if titleLower != "" {
		for _, pat := range rule.TitlePatterns {
			norm := strings.ToLower(strings.TrimSpace(pat))
			if norm != "" && strings.Contains(titleLower, norm) {
				return true
			}
		}
	}
	return false
}

// MatchesAnyApp reports whether win matches at least one AppMatchRule in rules.
func MatchesAnyApp(rules []AppMatchRule, win domain.WindowIdentity) bool {
	for _, r := range rules {
		if MatchesAppRule(r, win) {
			return true
		}
	}
	return false
}

// FilterStage0 performs L0 deterministic OS + active-window filtering and emits compact
// (<40-token) catalog summaries without touching any LLM.
func FilterStage0(docs []*SkillDocument, goos string, activeWin domain.WindowIdentity) []CatalogSummary {
	hasWin := strings.TrimSpace(activeWin.AppID) != "" || strings.TrimSpace(activeWin.Title) != ""
	var out []CatalogSummary
	for _, doc := range docs {
		if doc == nil || !MatchesOS(doc, goos) {
			continue
		}
		appMatched := MatchesAnyApp(doc.Desktop.Apps, activeWin)
		if hasWin && !appMatched {
			continue
		}
		out = append(out, CatalogSummary{
			Name:          doc.Name,
			ShortDesc:     truncateSummaryUTF8(doc.Description, MaxSummaryDescBytes),
			ExecutionMode: doc.Desktop.ExecutionMode,
			Trust:         doc.Trust,
			Verified:      !doc.Unverified,
			AppMatched:    appMatched,
			StepCount:     len(doc.Desktop.Steps),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].AppMatched != out[j].AppMatched {
			return out[i].AppMatched
		}
		if out[i].Trust.TrustRank() != out[j].Trust.TrustRank() {
			return out[i].Trust.TrustRank() > out[j].Trust.TrustRank()
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// FormatStage0CatalogHeader builds a single compact Progressive Disclosure block for prompt injection.
func FormatStage0CatalogHeader(appDisplay string, items []CatalogSummary) string {
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[available_skills app=%q count=%d]\n", strings.TrimSpace(appDisplay), len(items))
	for _, item := range items {
		b.WriteString(item.CompactLine())
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

// MatchSkills executes Stage 0 filtering followed by Stage 1 bilingual (EN + CJK unigram/bigram) BM25 scoring.
func MatchSkills(docs []*SkillDocument, ctx MatchContext) []MatchCandidate {
	hasWin := strings.TrimSpace(ctx.ActiveWindow.AppID) != "" || strings.TrimSpace(ctx.ActiveWindow.Title) != ""
	pool := make([]*SkillDocument, 0, len(docs))
	appMatchFlags := make([]bool, 0, len(docs))

	for _, doc := range docs {
		if doc == nil || !MatchesOS(doc, ctx.OS) {
			continue
		}
		appMatched := hasWin && MatchesAnyApp(doc.Desktop.Apps, ctx.ActiveWindow)
		if hasWin && !appMatched && !ctx.IncludeOtherApps {
			continue
		}
		pool = append(pool, doc)
		appMatchFlags = append(appMatchFlags, appMatched)
	}
	if len(pool) == 0 {
		return nil
	}

	queryTokens := TokenizeBilingual(ctx.Query)

	// Build weighted term-frequency representations for Okapi BM25.
	docTF := make([]map[string]float64, len(pool))
	docLen := make([]float64, len(pool))
	df := make(map[string]int)
	var totalLen float64

	for i, doc := range pool {
		tf := make(map[string]float64)
		addWeightedTokens(tf, doc.Name, 3.0)
		addWeightedTokens(tf, doc.Description, 2.0)
		if doc.Metadata != nil {
			addWeightedTokens(tf, doc.Metadata["tags"], 2.5)
			addWeightedTokens(tf, doc.Metadata["category"], 1.5)
		}
		for _, app := range doc.Desktop.Apps {
			addWeightedTokens(tf, app.DisplayName, 2.5)
			for _, tp := range app.TitlePatterns {
				addWeightedTokens(tf, tp, 2.0)
			}
		}
		for _, st := range doc.Desktop.Steps {
			addWeightedTokens(tf, st.Title, 1.5)
			addWeightedTokens(tf, st.Instruction, 0.8)
		}
		var dl float64
		for tok, w := range tf {
			dl += w
			df[tok]++
		}
		docTF[i] = tf
		docLen[i] = dl
		totalLen += dl
	}

	avgDL := totalLen / float64(len(pool))
	if avgDL <= 0 {
		avgDL = 1.0
	}

	const (
		bm25K1 = 1.5
		bm25B  = 0.75
	)
	nDocs := float64(len(pool))

	candidates := make([]MatchCandidate, 0, len(pool))
	for i, doc := range pool {
		score := 0.0
		if len(queryTokens) > 0 {
			seenQ := make(map[string]struct{}, len(queryTokens))
			for _, qt := range queryTokens {
				if _, dup := seenQ[qt]; dup {
					continue
				}
				seenQ[qt] = struct{}{}
				tf := docTF[i][qt]
				if tf <= 0 {
					continue
				}
				docFreq := float64(df[qt])
				idf := math.Log(1.0 + (nDocs-docFreq+0.5)/(docFreq+0.5))
				norm := tf * (bm25K1 + 1.0) / (tf + bm25K1*(1.0-bm25B+bm25B*(docLen[i]/avgDL)))
				score += idf * norm
			}
		}
		if appMatchFlags[i] {
			score += 2.0
		}
		if doc.Trust == TrustWorkspaceUntrusted {
			score -= 0.5
		}
		// When user typed a specific query and neither BM25 nor active-app matched, omit noise.
		if len(queryTokens) > 0 && score <= 0 && !appMatchFlags[i] {
			continue
		}
		candidates = append(candidates, MatchCandidate{
			Document:      doc,
			Name:          doc.Name,
			ShortDesc:     truncateSummaryUTF8(doc.Description, MaxSummaryDescBytes),
			ExecutionMode: doc.Desktop.ExecutionMode,
			Trust:         doc.Trust,
			Verified:      !doc.Unverified,
			AppMatched:    appMatchFlags[i],
			AutoEligible:  doc.Trust != TrustWorkspaceUntrusted,
			Score:         score,
		})
	}

	sort.Slice(candidates, func(i, j int) bool {
		if math.Abs(candidates[i].Score-candidates[j].Score) > 1e-9 {
			return candidates[i].Score > candidates[j].Score
		}
		if candidates[i].AppMatched != candidates[j].AppMatched {
			return candidates[i].AppMatched
		}
		if candidates[i].Trust.TrustRank() != candidates[j].Trust.TrustRank() {
			return candidates[i].Trust.TrustRank() > candidates[j].Trust.TrustRank()
		}
		return candidates[i].Name < candidates[j].Name
	})

	limit := ctx.MaxResults
	if limit <= 0 {
		limit = 8
	}
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return candidates
}

// TokenizeBilingual splits mixed English/Latin and CJK (Han/Kana/Hangul) text into
// lowercase ASCII words plus CJK unigrams and contiguous bigrams (zero external NLP deps).
func TokenizeBilingual(text string) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var tokens []string
	var latinBuf []rune
	var cjkRun []rune

	flushLatin := func() {
		if len(latinBuf) == 0 {
			return
		}
		w := strings.ToLower(string(latinBuf))
		latinBuf = latinBuf[:0]
		if len(w) >= 2 || (len(w) == 1 && (w[0] >= '0' && w[0] <= '9')) {
			if !isStopwordEN(w) {
				tokens = append(tokens, w)
			}
		}
	}
	flushCJK := func() {
		if len(cjkRun) == 0 {
			return
		}
		for i, r := range cjkRun {
			tokens = append(tokens, string(r))
			if i+1 < len(cjkRun) {
				tokens = append(tokens, string([]rune{r, cjkRun[i+1]}))
			}
		}
		cjkRun = cjkRun[:0]
	}

	for _, r := range text {
		switch {
		case isCJKRune(r):
			flushLatin()
			cjkRun = append(cjkRun, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushCJK()
			latinBuf = append(latinBuf, r)
		default:
			flushLatin()
			flushCJK()
		}
	}
	flushLatin()
	flushCJK()
	return tokens
}

func addWeightedTokens(tf map[string]float64, text string, weight float64) {
	for _, tok := range TokenizeBilingual(text) {
		tf[tok] += weight
	}
}

func isCJKRune(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}

func isStopwordEN(w string) bool {
	switch w {
	case "the", "and", "for", "with", "that", "this", "from", "into", "your", "when", "how", "use", "to", "in", "on", "of", "as", "or", "is", "an", "be", "by":
		return true
	default:
		return false
	}
}

func truncateSummaryUTF8(s string, maxBytes int) string {
	s = strings.Join(strings.Fields(s), " ")
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes - 3
	if cut < 1 {
		cut = 1
	}
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimSpace(s[:cut]) + "..."
}
