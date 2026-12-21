package telemetry

import (
	"fmt"
	"math"
	"math/bits"
	"strings"
	"sync"
)

const (
	// NanoUSDPerUSD is 1e9 nanodollars per US dollar.
	NanoUSDPerUSD int64 = 1_000_000_000

	// nanoUSDPerMilliUSDPer1M converts USD-per-1M-tokens expressed in milli-USD ($0.001)
	// into nanoUSD per 1M tokens (1 milli-USD / 1M tok = 1_000_000 nanoUSD / 1M tok = 1 nanoUSD/tok).
	nanoPerMilliPer1M int64  = 1_000_000
	tokensPerMillion  uint64 = 1_000_000
)

// UsageRecord reports sanitized token counts for a single model request.
// NEVER include prompts, screenshots, audio bytes, API keys, or user identifiers.
// InputTokens MUST be the total prompt/input token count (including CachedInputTokens).
type UsageRecord struct {
	Provider          string
	Model             string
	InputTokens       int64
	OutputTokens      int64
	CachedInputTokens int64
	AudioInputTokens  int64
	ImageTokens       int64
	Estimated         bool
}

// CostSnapshot is an immutable snapshot of cumulative session token and nanodollar cost totals.
type CostSnapshot struct {
	InputTokens       int64 `json:"input_tokens"`
	OutputTokens      int64 `json:"output_tokens"`
	CachedInputTokens int64 `json:"cached_input_tokens"`
	AudioInputTokens  int64 `json:"audio_input_tokens"`
	ImageTokens       int64 `json:"image_tokens"`
	Requests          int64 `json:"requests"`
	PricedRequests    int64 `json:"priced_requests"`
	UnpricedRequests  int64 `json:"unpriced_requests"`
	EstimatedRequests int64 `json:"estimated_requests"`
	TotalNanoUSD      int64 `json:"total_nano_usd"`
}

// TotalTokens returns the saturating sum of non-overlapping prompt, output, audio, and image tokens.
func (s CostSnapshot) TotalTokens() int64 {
	total := satAdd(0, max(s.InputTokens, 0))
	total = satAdd(total, max(s.OutputTokens, 0))
	total = satAdd(total, max(s.AudioInputTokens, 0))
	total = satAdd(total, max(s.ImageTokens, 0))
	return total
}

// HasKnownCost reports whether at least one request matched a known pricing entry.
// When false, UI should display a localized "N/A / unknown" label instead of misleading "$0.00".
func (s CostSnapshot) HasKnownCost() bool {
	return s.PricedRequests > 0
}

// FormatCompact formats cumulative cost and token totals for compact UI status display,
// e.g. "~$0.014 · 18.2k tok" or "N/A · 4.1k tok".
func (s CostSnapshot) FormatCompact(unknownLabel string) string {
	if strings.TrimSpace(unknownLabel) == "" {
		unknownLabel = "N/A"
	}
	tokStr := formatCompactTokens(s.TotalTokens())
	if !s.HasKnownCost() {
		return fmt.Sprintf("%s · %s", unknownLabel, tokStr)
	}
	usd := float64(s.TotalNanoUSD) / float64(NanoUSDPerUSD)
	prefix := "~"
	if s.TotalNanoUSD == 0 && s.EstimatedRequests == 0 && s.UnpricedRequests == 0 {
		prefix = ""
	}
	var money string
	switch {
	case s.TotalNanoUSD == 0:
		money = "$0.00"
	case usd < 0.001:
		money = fmt.Sprintf("$%.4f", usd)
	case usd < 1.0:
		money = fmt.Sprintf("$%.3f", usd)
	default:
		money = fmt.Sprintf("$%.2f", usd)
	}
	return fmt.Sprintf("%s%s · %s", prefix, money, tokStr)
}

func formatCompactTokens(n int64) string {
	if n < 0 {
		n = 0
	}
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM tok", float64(n)/1_000_000.0)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk tok", float64(n)/1_000.0)
	default:
		return fmt.Sprintf("%d tok", n)
	}
}

// ModelPricing stores integer nanoUSD-per-1M-token rates to eliminate floating-point drift.
type ModelPricing struct {
	InputNanoPer1M       int64
	CachedInputNanoPer1M int64
	OutputNanoPer1M      int64
	AudioInputNanoPer1M  int64
	ImageNanoPer1M       int64
}

func rate(milliUSDPer1M int64) int64 {
	return milliUSDPer1M * nanoPerMilliPer1M
}

type pricingRule struct {
	prefix  string
	pricing ModelPricing
}

// Ordered from most-specific prefix to broadest family fallback.
// Public reference rates (approximate list prices, integer nanoUSD per 1M tokens).
var builtinPricingRules = []pricingRule{
	// Free tier models ($0.00)
	{"subq-savant-1.4-free", ModelPricing{}},

	// OpenAI GPT-6 / GPT-5 / GPT-4.1 / GPT-4o / Realtime / Reasoning / Codex
	{"gpt-6", ModelPricing{InputNanoPer1M: rate(2500), CachedInputNanoPer1M: rate(250), OutputNanoPer1M: rate(10000), ImageNanoPer1M: rate(2500)}},
	{"gpt-5-nano", ModelPricing{InputNanoPer1M: rate(50), CachedInputNanoPer1M: rate(5), OutputNanoPer1M: rate(400), ImageNanoPer1M: rate(50)}},
	{"gpt-5-mini", ModelPricing{InputNanoPer1M: rate(250), CachedInputNanoPer1M: rate(25), OutputNanoPer1M: rate(2000), ImageNanoPer1M: rate(250)}},
	{"gpt-5", ModelPricing{InputNanoPer1M: rate(1250), CachedInputNanoPer1M: rate(125), OutputNanoPer1M: rate(10000), ImageNanoPer1M: rate(1250)}},
	{"gpt-4.1-nano", ModelPricing{InputNanoPer1M: rate(100), CachedInputNanoPer1M: rate(25), OutputNanoPer1M: rate(400), ImageNanoPer1M: rate(100)}},
	{"gpt-4.1-mini", ModelPricing{InputNanoPer1M: rate(400), CachedInputNanoPer1M: rate(100), OutputNanoPer1M: rate(1600), ImageNanoPer1M: rate(400)}},
	{"gpt-4.1", ModelPricing{InputNanoPer1M: rate(2000), CachedInputNanoPer1M: rate(500), OutputNanoPer1M: rate(8000), ImageNanoPer1M: rate(2000)}},
	{"gpt-4o-mini", ModelPricing{InputNanoPer1M: rate(150), CachedInputNanoPer1M: rate(75), OutputNanoPer1M: rate(600), ImageNanoPer1M: rate(150)}},
	{"gpt-4o", ModelPricing{InputNanoPer1M: rate(2500), CachedInputNanoPer1M: rate(1250), OutputNanoPer1M: rate(10000), ImageNanoPer1M: rate(2500)}},
	{"gpt-realtime-mini", ModelPricing{InputNanoPer1M: rate(600), CachedInputNanoPer1M: rate(60), OutputNanoPer1M: rate(2400), AudioInputNanoPer1M: rate(10000), ImageNanoPer1M: rate(600)}},
	{"gpt-realtime", ModelPricing{InputNanoPer1M: rate(4000), CachedInputNanoPer1M: rate(400), OutputNanoPer1M: rate(16000), AudioInputNanoPer1M: rate(32000), ImageNanoPer1M: rate(4000)}},
	{"o4-mini", ModelPricing{InputNanoPer1M: rate(1100), CachedInputNanoPer1M: rate(275), OutputNanoPer1M: rate(4400), ImageNanoPer1M: rate(1100)}},
	{"o3-mini", ModelPricing{InputNanoPer1M: rate(1100), CachedInputNanoPer1M: rate(550), OutputNanoPer1M: rate(4400), ImageNanoPer1M: rate(1100)}},
	{"o3", ModelPricing{InputNanoPer1M: rate(2000), CachedInputNanoPer1M: rate(500), OutputNanoPer1M: rate(8000), ImageNanoPer1M: rate(2000)}},
	{"codex", ModelPricing{InputNanoPer1M: rate(1500), CachedInputNanoPer1M: rate(375), OutputNanoPer1M: rate(6000), ImageNanoPer1M: rate(1500)}},

	// Anthropic Claude
	{"claude-opus", ModelPricing{InputNanoPer1M: rate(15000), CachedInputNanoPer1M: rate(1500), OutputNanoPer1M: rate(75000), ImageNanoPer1M: rate(15000)}},
	{"claude-haiku", ModelPricing{InputNanoPer1M: rate(800), CachedInputNanoPer1M: rate(80), OutputNanoPer1M: rate(4000), ImageNanoPer1M: rate(800)}},
	{"claude-sonnet", ModelPricing{InputNanoPer1M: rate(3000), CachedInputNanoPer1M: rate(300), OutputNanoPer1M: rate(15000), ImageNanoPer1M: rate(3000)}},
	{"claude-", ModelPricing{InputNanoPer1M: rate(3000), CachedInputNanoPer1M: rate(300), OutputNanoPer1M: rate(15000), ImageNanoPer1M: rate(3000)}},

	// Google Gemini
	{"gemini-2.5-flash-lite", ModelPricing{InputNanoPer1M: rate(100), CachedInputNanoPer1M: rate(10), OutputNanoPer1M: rate(400), AudioInputNanoPer1M: rate(300), ImageNanoPer1M: rate(100)}},
	{"gemini-2.5-flash", ModelPricing{InputNanoPer1M: rate(300), CachedInputNanoPer1M: rate(30), OutputNanoPer1M: rate(2500), AudioInputNanoPer1M: rate(1000), ImageNanoPer1M: rate(300)}},
	{"gemini-2.5-pro", ModelPricing{InputNanoPer1M: rate(1250), CachedInputNanoPer1M: rate(125), OutputNanoPer1M: rate(10000), AudioInputNanoPer1M: rate(1250), ImageNanoPer1M: rate(1250)}},
	{"gemini-2.0-flash", ModelPricing{InputNanoPer1M: rate(100), CachedInputNanoPer1M: rate(25), OutputNanoPer1M: rate(400), AudioInputNanoPer1M: rate(700), ImageNanoPer1M: rate(100)}},
	{"gemini-3", ModelPricing{InputNanoPer1M: rate(500), CachedInputNanoPer1M: rate(50), OutputNanoPer1M: rate(3000), AudioInputNanoPer1M: rate(1000), ImageNanoPer1M: rate(500)}},
	{"gemini-", ModelPricing{InputNanoPer1M: rate(300), CachedInputNanoPer1M: rate(30), OutputNanoPer1M: rate(2500), AudioInputNanoPer1M: rate(1000), ImageNanoPer1M: rate(300)}},

	// Alibaba Qwen
	{"qwen-turbo", ModelPricing{InputNanoPer1M: rate(50), CachedInputNanoPer1M: rate(10), OutputNanoPer1M: rate(200), ImageNanoPer1M: rate(50)}},
	{"qwen-plus", ModelPricing{InputNanoPer1M: rate(400), CachedInputNanoPer1M: rate(80), OutputNanoPer1M: rate(1200), ImageNanoPer1M: rate(400)}},
	{"qwen-max", ModelPricing{InputNanoPer1M: rate(1600), CachedInputNanoPer1M: rate(320), OutputNanoPer1M: rate(6400), ImageNanoPer1M: rate(1600)}},
	{"qwen3.5-plus", ModelPricing{InputNanoPer1M: rate(400), CachedInputNanoPer1M: rate(80), OutputNanoPer1M: rate(1200), ImageNanoPer1M: rate(400)}},
	{"qwen", ModelPricing{InputNanoPer1M: rate(400), CachedInputNanoPer1M: rate(80), OutputNanoPer1M: rate(1200), AudioInputNanoPer1M: rate(1000), ImageNanoPer1M: rate(400)}},

	// DeepSeek / GLM / Kimi / MiniMax (including OpenCode Go slugs)
	{"deepseek-reasoner", ModelPricing{InputNanoPer1M: rate(550), CachedInputNanoPer1M: rate(140), OutputNanoPer1M: rate(2190)}},
	{"deepseek-v4.1-flash", ModelPricing{InputNanoPer1M: rate(140), CachedInputNanoPer1M: rate(28), OutputNanoPer1M: rate(560)}},
	{"deepseek-chat", ModelPricing{InputNanoPer1M: rate(270), CachedInputNanoPer1M: rate(70), OutputNanoPer1M: rate(1100)}},
	{"deepseek", ModelPricing{InputNanoPer1M: rate(270), CachedInputNanoPer1M: rate(70), OutputNanoPer1M: rate(1100)}},
	{"glm-", ModelPricing{InputNanoPer1M: rate(600), CachedInputNanoPer1M: rate(120), OutputNanoPer1M: rate(2200)}},
	{"glm", ModelPricing{InputNanoPer1M: rate(600), CachedInputNanoPer1M: rate(120), OutputNanoPer1M: rate(2200)}},
	{"kimi-", ModelPricing{InputNanoPer1M: rate(600), CachedInputNanoPer1M: rate(150), OutputNanoPer1M: rate(2500)}},
	{"kimi", ModelPricing{InputNanoPer1M: rate(600), CachedInputNanoPer1M: rate(150), OutputNanoPer1M: rate(2500)}},
	{"minimax-", ModelPricing{InputNanoPer1M: rate(300), CachedInputNanoPer1M: rate(60), OutputNanoPer1M: rate(1200)}},
	{"minimax", ModelPricing{InputNanoPer1M: rate(300), CachedInputNanoPer1M: rate(60), OutputNanoPer1M: rate(1200)}},
}

func isLocalProvider(provider string) bool {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "local", "ollama", "llama-server", "llamacpp", "lmstudio", "omlx", "lemonade":
		return true
	default:
		return false
	}
}

// LookupModelPricing resolves built-in public pricing for provider/model.
// Local/custom providers and Ollama-tagged models (e.g. "qwen2.5:14b") return (zero, false)
// so callers track tokens without fabricating a cloud dollar cost.
func LookupModelPricing(provider, model string) (ModelPricing, bool) {
	if isLocalProvider(provider) {
		return ModelPricing{}, false
	}
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return ModelPricing{}, false
	}
	// Strip single router namespace prefix such as "openai/gpt-5-mini" or "google/gemini-2.5-flash".
	if slash := strings.LastIndexByte(m, '/'); slash >= 0 && slash+1 < len(m) {
		m = m[slash+1:]
	}
	// Explicit local engine names or Ollama-style quantization/parameter tags are unpriced custom/local models.
	if strings.Contains(m, "llama-server") || strings.Contains(m, "ollama") || strings.Contains(m, ":") {
		return ModelPricing{}, false
	}
	for _, r := range builtinPricingRules {
		if strings.HasPrefix(m, r.prefix) {
			return r.pricing, true
		}
	}
	return ModelPricing{}, false
}

// CostTracker accumulates session token usage and integer nanodollar costs safely across goroutines.
type CostTracker struct {
	mu   sync.RWMutex
	snap CostSnapshot
}

var defaultSessionCostTracker = NewCostTracker()

// NewCostTracker returns an empty thread-safe session CostTracker.
func NewCostTracker() *CostTracker {
	return &CostTracker{}
}

// DefaultSessionCostTracker returns the process-wide default session CostTracker.
func DefaultSessionCostTracker() *CostTracker {
	return defaultSessionCostTracker
}

// Record adds a sanitized usage record to t and returns the updated snapshot and whether
// the request matched a known pricing entry.
func (t *CostTracker) Record(rec UsageRecord) (CostSnapshot, bool) {
	if t == nil {
		return CostSnapshot{}, false
	}
	inTok := max(rec.InputTokens, 0)
	outTok := max(rec.OutputTokens, 0)
	cachedTok := max(rec.CachedInputTokens, 0)
	if cachedTok > inTok {
		cachedTok = inTok
	}
	uncachedTok := inTok - cachedTok
	audioTok := max(rec.AudioInputTokens, 0)
	imgTok := max(rec.ImageTokens, 0)

	pricing, priced := LookupModelPricing(rec.Provider, rec.Model)
	var reqCost int64
	if priced {
		reqCost = satAdd(reqCost, mulDivNano(uncachedTok, pricing.InputNanoPer1M))
		reqCost = satAdd(reqCost, mulDivNano(cachedTok, pricing.CachedInputNanoPer1M))
		reqCost = satAdd(reqCost, mulDivNano(outTok, pricing.OutputNanoPer1M))
		audioRate := pricing.AudioInputNanoPer1M
		if audioRate == 0 {
			audioRate = pricing.InputNanoPer1M
		}
		reqCost = satAdd(reqCost, mulDivNano(audioTok, audioRate))
		imgRate := pricing.ImageNanoPer1M
		if imgRate == 0 {
			imgRate = pricing.InputNanoPer1M
		}
		reqCost = satAdd(reqCost, mulDivNano(imgTok, imgRate))
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	t.snap.InputTokens = satAdd(t.snap.InputTokens, inTok)
	t.snap.OutputTokens = satAdd(t.snap.OutputTokens, outTok)
	t.snap.CachedInputTokens = satAdd(t.snap.CachedInputTokens, cachedTok)
	t.snap.AudioInputTokens = satAdd(t.snap.AudioInputTokens, audioTok)
	t.snap.ImageTokens = satAdd(t.snap.ImageTokens, imgTok)
	t.snap.Requests = satAdd(t.snap.Requests, 1)
	if rec.Estimated {
		t.snap.EstimatedRequests = satAdd(t.snap.EstimatedRequests, 1)
	}
	if priced {
		t.snap.PricedRequests = satAdd(t.snap.PricedRequests, 1)
		t.snap.TotalNanoUSD = satAdd(t.snap.TotalNanoUSD, reqCost)
	} else {
		t.snap.UnpricedRequests = satAdd(t.snap.UnpricedRequests, 1)
	}
	return t.snap, priced
}

// RecordRawSnapshotDelta folds cross-process cost/token deltas (such as dive-runtime Classic
// planner usage reported over IPC/progress output) into t safely without overflow.
// Non-positive arguments are clamped to 0, and calls where all four deltas are <= 0 are no-ops.
func (t *CostTracker) RecordRawSnapshotDelta(nanoUSD, totalTokens, pricedReqs, unpricedReqs int64) {
	if t == nil {
		return
	}
	if nanoUSD <= 0 && totalTokens <= 0 && pricedReqs <= 0 && unpricedReqs <= 0 {
		return
	}
	nano := max(nanoUSD, 0)
	tok := max(totalTokens, 0)
	priced := max(pricedReqs, 0)
	unpriced := max(unpricedReqs, 0)
	reqs := satAdd(priced, unpriced)

	t.mu.Lock()
	defer t.mu.Unlock()
	t.snap.TotalNanoUSD = satAdd(t.snap.TotalNanoUSD, nano)
	t.snap.InputTokens = satAdd(t.snap.InputTokens, tok)
	t.snap.PricedRequests = satAdd(t.snap.PricedRequests, priced)
	t.snap.UnpricedRequests = satAdd(t.snap.UnpricedRequests, unpriced)
	t.snap.Requests = satAdd(t.snap.Requests, reqs)
}

// Snapshot returns a thread-safe copy of the accumulated totals.
func (t *CostTracker) Snapshot() CostSnapshot {
	if t == nil {
		return CostSnapshot{}
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.snap
}

// Reset zeroes all accumulated counters.
func (t *CostTracker) Reset() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.snap = CostSnapshot{}
	t.mu.Unlock()
}

// FormatCompact returns a concise cost and token summary string.
func (t *CostTracker) FormatCompact(unknownLabel string) string {
	if t == nil {
		return CostSnapshot{}.FormatCompact(unknownLabel)
	}
	return t.Snapshot().FormatCompact(unknownLabel)
}

func satAdd(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	if b < 0 && a < math.MinInt64-b {
		return math.MinInt64
	}
	return a + b
}

// mulDivNano computes round((tokens * rateNanoPer1M) / 1_000_000) without int64 overflow,
// saturating at math.MaxInt64 if the quotient exceeds int64 range.
func mulDivNano(tokens, rateNanoPer1M int64) int64 {
	if tokens <= 0 || rateNanoPer1M <= 0 {
		return 0
	}
	hi, lo := bits.Mul64(uint64(tokens), uint64(rateNanoPer1M))
	// Add half-divisor for round-to-nearest integer nanodollar.
	lo, carry := bits.Add64(lo, tokensPerMillion/2, 0)
	hi += carry
	if hi >= tokensPerMillion {
		return math.MaxInt64
	}
	q, _ := bits.Div64(hi, lo, tokensPerMillion)
	if q > uint64(math.MaxInt64) {
		return math.MaxInt64
	}
	return int64(q)
}
