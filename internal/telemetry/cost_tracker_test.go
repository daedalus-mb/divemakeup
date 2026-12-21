package telemetry

import (
	"math"
	"strings"
	"sync"
	"testing"
)

func TestCostTrackerPricingAndFormatting(t *testing.T) {
	tr := NewCostTracker()

	// Empty / unpriced local model MUST NOT display "$0.00".
	if got := tr.FormatCompact("未知"); got != "未知 · 0 tok" {
		t.Fatalf("empty compact = %q, want %q", got, "未知 · 0 tok")
	}

	// Local/custom/Ollama-tagged models increment tokens and UnpricedRequests only.
	snap, priced := tr.Record(UsageRecord{
		Provider:     "ollama",
		Model:        "qwen2.5:14b",
		InputTokens:  3100,
		OutputTokens: 1000,
	})
	if priced || snap.HasKnownCost() || snap.UnpricedRequests != 1 || snap.TotalTokens() != 4100 {
		t.Fatalf("ollama record unexpected: priced=%v snap=%+v", priced, snap)
	}
	if got := tr.FormatCompact("N/A"); got != "N/A · 4.1k tok" {
		t.Fatalf("unpriced compact = %q, want %q", got, "N/A · 4.1k tok")
	}

	// Free tier model is priced at exactly $0.00.
	freeTr := NewCostTracker()
	fSnap, fPriced := freeTr.Record(UsageRecord{
		Provider:     "opencode",
		Model:        "subq-savant-1.4-free",
		InputTokens:  2000,
		OutputTokens: 500,
	})
	if !fPriced || !fSnap.HasKnownCost() || fSnap.TotalNanoUSD != 0 {
		t.Fatalf("free tier unexpected: priced=%v snap=%+v", fPriced, fSnap)
	}
	if got := freeTr.FormatCompact("N/A"); got != "$0.00 · 2.5k tok" {
		t.Fatalf("free tier compact = %q, want %q", got, "$0.00 · 2.5k tok")
	}

	// OpenAI gpt-4o exact integer nanodollar math:
	// Input $2.50/1M (uncached), Cached $1.25/1M, Output $10.00/1M.
	// 10_000 input (4_000 cached + 6_000 uncached) + 1_000 output:
	// 6000 * 2500 + 4000 * 1250 + 1000 * 10000 = 15_000_000 + 5_000_000 + 10_000_000 = 30_000_000 nanoUSD ($0.030).
	gptTr := NewCostTracker()
	gSnap, gPriced := gptTr.Record(UsageRecord{
		Provider:          "openai",
		Model:             "gpt-4o-2026-01-01",
		InputTokens:       10_000,
		CachedInputTokens: 4_000,
		OutputTokens:      1_000,
	})
	if !gPriced || gSnap.TotalNanoUSD != 30_000_000 {
		t.Fatalf("gpt-4o nanodollars = %d (priced=%v), want 30000000", gSnap.TotalNanoUSD, gPriced)
	}
	if got := gptTr.FormatCompact("N/A"); got != "~$0.030 · 11.0k tok" {
		t.Fatalf("gpt-4o compact = %q, want %q", got, "~$0.030 · 11.0k tok")
	}

	// CachedInputTokens > InputTokens is clamped safely.
	clampTr := NewCostTracker()
	cSnap, _ := clampTr.Record(UsageRecord{
		Provider:          "openai",
		Model:             "openai/gpt-5-mini",
		InputTokens:       1000,
		CachedInputTokens: 5000,
		OutputTokens:      0,
	})
	if cSnap.CachedInputTokens != 1000 || cSnap.TotalNanoUSD != 25_000 {
		t.Fatalf("cached clamp unexpected: %+v", cSnap)
	}

	// Coverage across model families.
	for _, tc := range []struct {
		provider string
		model    string
		want     bool
	}{
		{"openai", "gpt-4.1-mini", true},
		{"openai", "gpt-6.2-sol", true},
		{"openai", "gpt-realtime", true},
		{"openai", "o3-mini", true},
		{"openai", "o4-mini", true},
		{"openai", "codex-mini", true},
		{"anthropic", "claude-sonnet-4-5", true},
		{"gemini", "gemini-2.5-flash", true},
		{"qwen", "qwen3.5-plus", true},
		{"opencode", "deepseek-v4.1-flash", true},
		{"opencode", "glm-5", true},
		{"opencode", "kimi-k2", true},
		{"opencode", "minimax-m2", true},
		{"local", "qwen3.5-plus", false},
		{"custom", "llama-server-local", false},
		{"custom", "my-private-finetune", false},
	} {
		if _, got := LookupModelPricing(tc.provider, tc.model); got != tc.want {
			t.Errorf("LookupModelPricing(%q, %q) = %v, want %v", tc.provider, tc.model, got, tc.want)
		}
	}
}

func TestCostTrackerOverflowConcurrencyAndNilSafety(t *testing.T) {
	// Overflow saturation must never wrap negative.
	tr := NewCostTracker()
	snap, priced := tr.Record(UsageRecord{
		Provider:     "anthropic",
		Model:        "claude-opus-4",
		InputTokens:  math.MaxInt64,
		OutputTokens: math.MaxInt64,
		Estimated:    true,
	})
	if !priced || snap.TotalNanoUSD != math.MaxInt64 || snap.TotalTokens() != math.MaxInt64 || snap.EstimatedRequests != 1 {
		t.Fatalf("overflow saturation failed: priced=%v snap=%+v", priced, snap)
	}

	// Concurrent safety under -race.
	tr.Reset()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				tr.Record(UsageRecord{
					Provider:     "openai",
					Model:        "gpt-4o-mini",
					InputTokens:  100,
					OutputTokens: 50,
				})
				_ = tr.Snapshot()
			}
		}()
	}
	wg.Wait()
	final := tr.Snapshot()
	if final.Requests != 1600 || final.PricedRequests != 1600 {
		t.Fatalf("concurrent count mismatch: %+v", final)
	}

	// Million-token compact formatting.
	if got := final.FormatCompact("N/A"); !strings.Contains(got, "240.0k tok") {
		t.Fatalf("unexpected compact format: %q", got)
	}

	// Nil tracker safety.
	var nilTr *CostTracker
	nilTr.Reset()
	if s, ok := nilTr.Record(UsageRecord{InputTokens: 10}); ok || s.Requests != 0 {
		t.Fatalf("nil tracker Record unexpected: %+v %v", s, ok)
	}
	if got := nilTr.FormatCompact("N/A"); got != "N/A · 0 tok" {
		t.Fatalf("nil tracker FormatCompact = %q", got)
	}
	nilTr.RecordRawSnapshotDelta(100, 10, 1, 0)
}

func TestCostTrackerRecordRawSnapshotDelta(t *testing.T) {
	tr := NewCostTracker()

	// All <= 0 values are strict no-ops.
	tr.RecordRawSnapshotDelta(0, 0, 0, 0)
	tr.RecordRawSnapshotDelta(-100, -50, -1, -2)
	if s := tr.Snapshot(); s != (CostSnapshot{}) {
		t.Fatalf("expected empty snapshot after non-positive deltas, got %+v", s)
	}

	// Normal cross-process delta folds accurately.
	tr.RecordRawSnapshotDelta(12_500_000, 4_200, 2, 1)
	s := tr.Snapshot()
	if s.TotalNanoUSD != 12_500_000 || s.TotalTokens() != 4_200 || s.PricedRequests != 2 || s.UnpricedRequests != 1 || s.Requests != 3 || !s.HasKnownCost() {
		t.Fatalf("unexpected delta snapshot: %+v", s)
	}

	// Mixed negative/positive values clamp negatives safely.
	tr.RecordRawSnapshotDelta(-500, 800, -3, 1)
	s = tr.Snapshot()
	if s.TotalNanoUSD != 12_500_000 || s.TotalTokens() != 5_000 || s.PricedRequests != 2 || s.UnpricedRequests != 2 || s.Requests != 4 {
		t.Fatalf("unexpected clamped delta snapshot: %+v", s)
	}

	// Overflow saturation must never wrap negative.
	tr.RecordRawSnapshotDelta(math.MaxInt64, math.MaxInt64, math.MaxInt64, math.MaxInt64)
	s = tr.Snapshot()
	if s.TotalNanoUSD != math.MaxInt64 || s.TotalTokens() != math.MaxInt64 || s.PricedRequests != math.MaxInt64 || s.UnpricedRequests != math.MaxInt64 || s.Requests != math.MaxInt64 {
		t.Fatalf("overflow saturation failed: %+v", s)
	}
}
