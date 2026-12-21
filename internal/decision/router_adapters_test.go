package decision

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

func sampleSafeObs(epoch uint64, obsID string) *domain.ObservationSnapshot {
	return &domain.ObservationSnapshot{
		ObservationID:      obsID,
		SessionID:          "sess-dec-1",
		Epoch:              epoch,
		DisplayRevision:    1,
		TargetRevision:     1,
		CapturedAt:         time.Now(),
		TargetRegionDigest: "sha256-abc",
		ActiveWindow: domain.WindowIdentity{
			WindowID:             "win-1",
			PID:                  1001,
			ProcessStartUnixNano: 123456789,
			AppID:                "com.example.editor",
			Title:                "Notes.md",
			Integrity:            domain.IntegrityMedium,
		},
	}
}

func TestCloudDecisionAdaptersRoundTripAndFailClosed(t *testing.T) {
	const canary = "SUPER_SECRET_CANARY_KEY_987654321"

	// 1. Gemini Decision 2 mock server
	gemSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != canary {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"bad key ` + canary + `"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"answers": {
				"needs_approval": {"type":"noul","noul":0.92,"confidence":0.92},
				"risk_tier": {"type":"choice","choice":"high","probabilities":{"low":0.04,"high":0.96},"confidence":0.96},
				"severity": {"type":"score","score":2.75,"confidence":0.88}
			},
			"usage": {"total_input_tokens": 120, "total_output_tokens": 0}
		}`))
	}))
	defer gemSrv.Close()

	gem, err := NewGeminiDecisionEngine(GeminiDecisionOptions{
		Secret:     StaticSecret([]byte(canary)),
		Endpoint:   gemSrv.URL,
		HTTPClient: gemSrv.Client(),
	})
	if err != nil {
		t.Fatalf("NewGeminiDecisionEngine: %v", err)
	}
	qs := []Question{
		{Name: "needs_approval", Kind: KindPredicate, Instructions: "Needs approval?"},
		{Name: "risk_tier", Kind: KindChoice, Instructions: "Risk tier?", Choices: []ChoiceOption{{Value: "low"}, {Value: "high"}}},
		{Name: "severity", Kind: KindScore, Instructions: "Severity?", Levels: 4},
	}
	ans, err := gem.Decide(context.Background(), sampleSafeObs(1, "obs-1"), qs)
	if err != nil {
		t.Fatalf("Gemini Decide failed: %v", err)
	}
	if *ans["needs_approval"].Probability < 0.90 || *ans["risk_tier"].Choice != "high" || *ans["severity"].Score < 2.5 {
		t.Fatalf("unexpected gemini answers: %+v", ans)
	}

	// Error response MUST NOT leak canary key.
	badGem, _ := NewGeminiDecisionEngine(GeminiDecisionOptions{
		Secret:     StaticSecret([]byte("wrong-key")),
		Endpoint:   gemSrv.URL,
		HTTPClient: gemSrv.Client(),
	})
	if _, err := badGem.Decide(context.Background(), sampleSafeObs(1, "obs-1"), qs[:1]); err == nil || strings.Contains(err.Error(), canary) {
		t.Fatalf("expected sanitized HTTP error without canary leak, got %v", err)
	}

	// 2. Cloudflare Clef mock server (noul without explicit confidence -> calibrated confidence max(p, 1-p))
	clefSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+canary {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{
			"success": true,
			"errors": [],
			"result": {
				"model": "clef-flash",
				"answers": {
					"risk": {"type":"noul","noul":0.89}
				}
			}
		}`))
	}))
	defer clefSrv.Close()

	// Invalid AccountID rejected cleanly.
	if _, err := NewClefDecisionEngine(ClefDecisionOptions{AccountID: "../evil", Secret: StaticSecret([]byte(canary))}); err == nil {
		t.Fatal("expected invalid AccountID rejection")
	}

	clef, err := NewClefDecisionEngine(ClefDecisionOptions{
		Secret:     StaticSecret([]byte(canary)),
		Model:      DefaultClefModel,
		Endpoint:   clefSrv.URL,
		HTTPClient: clefSrv.Client(),
	})
	if err != nil {
		t.Fatalf("NewClefDecisionEngine: %v", err)
	}
	eval := EvaluateRiskFailClosed(context.Background(), clef, sampleSafeObs(1, "obs-2"), domain.RiskL1LowImpact, Question{
		Name: "risk", Kind: KindPredicate, Instructions: "Is this high risk?",
	}, 0.70, 0.60)
	if eval.EffectiveRisk != domain.RiskL3HighRisk || !eval.Escalated || eval.FailClosed {
		t.Fatalf("expected Clef to cleanly escalate L1->L3, got %+v", eval)
	}

	// 3. Structured OpenCode Go / DeepSeek V4.1 Flash mock server
	var sawSessionHeader atomic.Bool
	strSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-opencode-session") != "" {
			sawSessionHeader.Store(true)
		}
		resp := map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"content": "```json\n{\"answers\":{\"risk\":{\"probability\":0.12,\"confidence\":0.91}}}\n```",
				},
			}},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer strSrv.Close()

	strEng, err := NewStructuredDecisionEngine(StructuredDecisionOptions{
		Secret:     StaticSecret([]byte(canary)),
		Endpoint:   strSrv.URL + "/zen/go/v1/chat/completions",
		HTTPClient: strSrv.Client(),
	})
	if err != nil {
		t.Fatalf("NewStructuredDecisionEngine: %v", err)
	}
	sAns, err := strEng.Decide(context.Background(), sampleSafeObs(1, "obs-3"), []Question{
		{Name: "risk", Kind: KindPredicate, Instructions: "Risk check"},
	})
	if err != nil || !sawSessionHeader.Load() || *sAns["risk"].Probability != 0.12 {
		t.Fatalf("unexpected structured decider result: ans=%+v err=%v hdr=%v", sAns, err, sawSessionHeader.Load())
	}

	// Undeclared choice in structured model output MUST fail closed with MalformedDecisionError!
	badChoiceSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{
				"content": `{"answers":{"tier":{"choice":"hallucinated_label","confidence":0.99}}}`,
			}}},
		})
	}))
	defer badChoiceSrv.Close()
	badStr, _ := NewStructuredDecisionEngine(StructuredDecisionOptions{
		Secret: StaticSecret([]byte(canary)), Endpoint: badChoiceSrv.URL, HTTPClient: badChoiceSrv.Client(),
	})
	evalBad := EvaluateRiskFailClosed(context.Background(), badStr, sampleSafeObs(1, "obs-4"), domain.RiskL1LowImpact, Question{
		Name: "tier", Kind: KindChoice, Instructions: "Risk?", Choices: []ChoiceOption{{Value: "low"}, {Value: "high"}},
	}, 0.70, 0.60)
	if !evalBad.FailClosed || evalBad.EffectiveRisk != domain.RiskL3HighRisk {
		t.Fatalf("hallucinated choice must fail closed to L3, got %+v", evalBad)
	}
}

type routerStubEngine struct {
	name  string
	calls atomic.Int32
	fn    func(ctx context.Context, obs *domain.ObservationSnapshot, qs []Question) (map[string]Answer, error)
}

func (s *routerStubEngine) Name() string               { return s.name }
func (s *routerStubEngine) Capabilities() DecisionCaps { return DecisionCaps{MaxQuestions: 64} }
func (s *routerStubEngine) Decide(ctx context.Context, obs *domain.ObservationSnapshot, qs []Question) (map[string]Answer, error) {
	s.calls.Add(1)
	return s.fn(ctx, obs, qs)
}

func TestRouterStrategiesFailoverCacheAndHardHazardBypass(t *testing.T) {
	now := time.Now()
	cache := NewCache(4, 2*time.Second, func() time.Time { return now })

	pLow, conf := 0.08, 0.94
	l1Primary := &routerStubEngine{
		name: "l1_primary",
		fn: func(_ context.Context, _ *domain.ObservationSnapshot, qs []Question) (map[string]Answer, error) {
			return nil, errors.New("l1 primary timeout")
		},
	}
	l1Secondary := &routerStubEngine{
		name: "l1_secondary",
		fn: func(_ context.Context, _ *domain.ObservationSnapshot, qs []Question) (map[string]Answer, error) {
			return map[string]Answer{
				qs[0].Name: {Name: qs[0].Name, Kind: qs[0].Kind, Probability: &pLow, Confidence: &conf, Backend: "l1_secondary"},
			}, nil
		},
	}

	router := NewRouter(RouterOptions{
		Strategy:    StrategyHybrid,
		L1Dedicated: l1Primary,
		L1Secondary: l1Secondary,
		Cache:       cache,
	})

	q := []Question{{Name: "risk", Kind: KindPredicate, Instructions: "Risk check"}}

	// 1. Hard deterministic hazard (sensitive app) MUST short-circuit at L0 with ZERO cloud calls!
	hazardObs := sampleSafeObs(1, "obs-hazard")
	hazardObs.ActiveWindow.SensitiveApp = true
	hAns, err := router.Decide(context.Background(), hazardObs, q)
	if err != nil || *hAns["risk"].Probability < 0.95 || l1Primary.calls.Load() != 0 {
		t.Fatalf("deterministic hazard must short-circuit at L0, ans=%+v err=%v l1Calls=%d", hAns, err, l1Primary.calls.Load())
	}

	// 2. Safe obs triggers L1 Primary -> fails -> fails over cleanly to L1 Secondary and caches result.
	safeObs := sampleSafeObs(1, "obs-safe")
	ans1, err := router.Decide(context.Background(), safeObs, q)
	if err != nil || ans1["risk"].Backend != "l1_secondary" || l1Secondary.calls.Load() != 1 {
		t.Fatalf("expected failover to l1_secondary, ans=%+v err=%v", ans1, err)
	}
	// Second call with SAME epoch+obs hits L1 Secondary cache (after L1 Primary fails -> cache hit on L1 Secondary).
	ans2, err := router.Decide(context.Background(), safeObs, q)
	if err != nil || ans2["risk"].Backend != "l1_secondary" || l1Secondary.calls.Load() != 1 {
		t.Fatalf("expected cache hit on l1_secondary, calls=%d err=%v", l1Secondary.calls.Load(), err)
	}
	// Bumping epoch MUST invalidate cache key (ADR-0003 / ZCode #5)!
	safeObsEp2 := sampleSafeObs(2, "obs-safe")
	if _, err := router.Decide(context.Background(), safeObsEp2, q); err != nil || l1Secondary.calls.Load() != 2 {
		t.Fatalf("epoch change must bypass cache, calls=%d err=%v", l1Secondary.calls.Load(), err)
	}
	// Advancing clock past TTL MUST invalidate cache!
	now = now.Add(3 * time.Second)
	if _, err := router.Decide(context.Background(), safeObsEp2, q); err != nil || l1Secondary.calls.Load() != 3 {
		t.Fatalf("TTL expiry must bypass cache, calls=%d err=%v", l1Secondary.calls.Load(), err)
	}

	// Pi P0-1 & P1-1 regression: Hazard observation (including keyword-sensitive window title like "bank")
	// MUST NEVER invoke cloud backends even when L0 refuses a semantic question name!
	bankObs := sampleSafeObs(3, "obs-bank")
	bankObs.ActiveWindow.Title = "Online Bank Transfer"
	prevL1 := l1Primary.calls.Load()
	prevL2 := l1Secondary.calls.Load()
	semQ := []Question{{Name: "intent", Kind: KindPredicate, Instructions: "Is user talking to AI?"}}
	semAns, semErr := router.Decide(context.Background(), bankObs, semQ)
	if l1Primary.calls.Load() != prevL1 || l1Secondary.calls.Load() != prevL2 {
		t.Fatal("Pi P0-1 regression: hazard window leaked to cloud backend on L0 semantic refusal!")
	}
	if semErr == nil && semAns["intent"].Refusal == "" {
		t.Fatalf("expected local refusal/error on hazard semantic question, got %+v", semAns)
	}

	// Pi P2-3 regression: Non-loopback plaintext HTTP endpoints MUST be rejected!
	if err := ValidateDecisionEndpoint("http://evil.example.com/v1beta/decisions"); err == nil {
		t.Fatal("Pi P2-3 regression: non-loopback plain HTTP endpoint must be rejected")
	}
	if err := ValidateDecisionEndpoint("http://127.0.0.1:8080/v1beta/decisions"); err != nil {
		t.Fatalf("expected loopback HTTP allowed for local tests, got %v", err)
	}
}
