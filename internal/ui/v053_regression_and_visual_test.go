package ui

import (
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
)

func TestV053ComputeDodgePositionForAction(t *testing.T) {
	work := domain.Rect{X: 0, Y: 0, Width: 1440, Height: 900}
	panelTopCenter := domain.Rect{X: 460, Y: 24, Width: 520, Height: 66}

	// 1. Single-point click inside panel zone -> dodges cleanly to a strictly collision-free slot inside workArea.
	clickPt := domain.Point{X: 600, Y: 50}
	pos, dodged := ComputeDodgePositionForAction(panelTopCenter, domain.Action{
		Kind:        domain.ActionClick,
		TargetPoint: clickPt,
	}, work, work)
	if !dodged {
		t.Fatalf("expected click inside top LiveBar to dodge, got pos=%+v dodged=%v", pos, dodged)
	}
	dodgedExpanded := domain.Rect{X: pos.X - 24, Y: pos.Y - 24, Width: panelTopCenter.Width + 48, Height: panelTopCenter.Height + 48}
	if dodgedExpanded.Contains(clickPt) {
		t.Fatalf("dodged panel at %+v still collides with clickPt %+v", pos, clickPt)
	}
	if pos.X < work.X || pos.Y < work.Y || pos.X+panelTopCenter.Width > work.X+work.Width || pos.Y+panelTopCenter.Height > work.Y+work.Height {
		t.Fatalf("dodged panel at %+v escaped workArea %+v", pos, work)
	}

	// 2. Coordinate-less scroll centered on active window overlapping panel -> dodges cleanly to a collision-free slot.
	activeTopWin := domain.Rect{X: 400, Y: 0, Width: 600, Height: 120} // center (700, 60) hits panelTopCenter!
	scrollCenter := domain.Point{X: 700, Y: 60}
	pos, dodged = ComputeDodgePositionForAction(panelTopCenter, domain.Action{
		Kind:           domain.ActionScroll,
		CoordinateLess: true,
		DeltaY:         -3,
	}, activeTopWin, work)
	if !dodged {
		t.Fatalf("expected coordinate-less scroll center overlapping panel to dodge, got pos=%+v dodged=%v", pos, dodged)
	}
	scrollDodgedExpanded := domain.Rect{X: pos.X - 24, Y: pos.Y - 24, Width: panelTopCenter.Width + 48, Height: panelTopCenter.Height + 48}
	if scrollDodgedExpanded.Contains(scrollCenter) {
		t.Fatalf("dodged panel at %+v still collides with scroll center %+v", pos, scrollCenter)
	}

	// 3. Liang-Barsky drag crossing THROUGH panel even though BOTH endpoints are OUTSIDE panel!
	dragAct := domain.Action{
		Kind:        domain.ActionDrag,
		TargetPoint: domain.Point{X: 300, Y: 50},  // left of panel
		EndPoint:    domain.Point{X: 1150, Y: 50}, // right of panel (horizontal line passes right through panel!)
	}
	pos, dodged = ComputeDodgePositionForAction(panelTopCenter, dragAct, work, work)
	if !dodged {
		t.Fatal("expected Liang-Barsky drag crossing panel to trigger dodge even with exterior endpoints")
	}
	dodgedRect := domain.Rect{X: pos.X - 24, Y: pos.Y - 24, Width: panelTopCenter.Width + 48, Height: panelTopCenter.Height + 48}
	if segmentIntersectsRect(dragAct.TargetPoint, dragAct.EndPoint, dodgedRect) {
		t.Fatalf("dodged panel position %+v still intersects drag segment!", pos)
	}

	// 4. Tiny workArea where NO collision-free slot exists -> returns dodged=false without jitter!
	tinyWork := domain.Rect{X: 0, Y: 0, Width: 540, Height: 100}
	tinyPanel := domain.Rect{X: 10, Y: 10, Width: 520, Height: 66}
	stayPos, dodged := ComputeDodgePositionForAction(tinyPanel, domain.Action{
		Kind:        domain.ActionClick,
		TargetPoint: domain.Point{X: 270, Y: 50},
	}, tinyWork, tinyWork)
	if dodged || stayPos.X != tinyPanel.X || stayPos.Y != tinyPanel.Y {
		t.Fatalf("expected dodged=false when no collision-free slot exists, got pos=%+v dodged=%v", stayPos, dodged)
	}

	// 5. Negative multi-monitor display origin + multi-segment polyline batch avoidance (Codex B P2-7, Pi B P1-1).
	negWork := domain.Rect{X: -1920, Y: 0, Width: 1920, Height: 1080}
	negOrigin := domain.Point{X: -1920, Y: 0}
	negPanel := domain.Rect{X: -1220, Y: 24, Width: 520, Height: 66}
	acts := annotationVisualDodgeActions(negOrigin, domain.Point{X: 0, Y: 0}, []dsl.AnnotationCommand{
		{
			Op: dsl.AnnotPolyline,
			Points: []domain.Point{
				{X: 100, Y: 400}, // far from top panel
				{X: 960, Y: 50},  // middle vertex hits negPanel (-960, 50)!
				{X: 1800, Y: 400},
			},
		},
		{
			Op:     dsl.AnnotCircle,
			Points: []domain.Point{{X: 960, Y: 1020}}, // bottom-center also occupied!
			Radius: 20,
		},
	})
	if len(acts) < 3 {
		t.Fatalf("expected all polyline segments + circle points translated, got %d actions", len(acts))
	}
	negPos, negDodged := ComputeDodgePositionForActions(negPanel, acts, negWork, negWork)
	if !negDodged {
		t.Fatal("expected multi-monitor negative-origin polyline/circle batch to trigger dodge")
	}
	negExp := domain.Rect{X: negPos.X - 24, Y: negPos.Y - 24, Width: negPanel.Width + 48, Height: negPanel.Height + 48}
	// Must avoid BOTH the polyline hitting top-center AND the circle at bottom-center!
	if negExp.Contains(domain.Point{X: -960, Y: 50}) || negExp.Contains(domain.Point{X: -960, Y: 1020}) {
		t.Fatalf("dodged negative-origin panel at %+v still collides with batch annotations!", negPos)
	}
}

func TestV053StaleProbeGenAndPolicySecretRevocation(t *testing.T) {
	// 1. SyncFromConfig advances snapGen and ResolvedEndpointAndModel prefers synced LemonadeBaseURL (Codex B P2-8, Pi B P2-4).
	cfg := config.DefaultConfig()
	cfg.LocalLLM.RuntimeMode = config.LocalRuntimeLemonade
	cfg.LocalLLM.LemonadeBaseURL = "http://127.0.0.1:13305/api/v1"
	sec := NewLocalLLMUISection(cfg)
	staleGen := sec.NextSnapshotGen()

	// Newer config sync resets LemonadeBaseURL to /v1 and invalidates staleGen!
	cfg2 := cfg.Clone()
	cfg2.LocalLLM.LemonadeBaseURL = config.DefaultLemonadeBaseURL
	sec.SyncFromConfig(cfg2)
	if sec.SetSnapshotIfLatest(staleGen, LocalLLMSnapshot{LemonadeBaseURL: "http://127.0.0.1:13305/api/v1"}) {
		t.Fatal("stale probe generation must be rejected after SyncFromConfig")
	}
	if u, _, _ := sec.ResolvedEndpointAndModel(config.LocalRuntimeLemonade); u != config.DefaultLemonadeBaseURL {
		t.Fatalf("ResolvedEndpointAndModel(Lemonade) = %q, want synced %q", u, config.DefaultLemonadeBaseURL)
	}

	// 2. policyDependsOnSecretKey covers Lemonade/oMLX local slots across STT/TTS/Decision/Planner/Grounding (Pi B P2-3).
	pCfg := config.DefaultConfig()
	pCfg.Provider.Active = config.ProviderCustom
	pCfg.Provider.CustomBaseURL = "http://127.0.0.1:11434/v1"
	pCfg.Provider.CustomModel = "qwen3-vl:4b"
	pCfg.Speech.STTEnabled = true
	pCfg.Speech.STTProvider = config.SpeechSTTLocalWhisper
	pCfg.Speech.STTBaseURL = "http://127.0.0.1:13305/v1"
	pCfg.Speech.STTModel = "Whisper-Tiny"
	pCfg.Planner.Enabled = true
	pCfg.Planner.BaseURL = "http://127.0.0.1:8000/v1"
	pCfg.Planner.Model = "mlx-community/Qwen3-VL-4B-4bit"
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		SessionID:       "sess-local-rev",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
		Config:          pCfg,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}
	if !policyDependsOnSecretKey(pol, config.SecretKeyLocalLemonadeAPIKey) {
		t.Fatal("expected policyDependsOnSecretKey to match Lemonade slot via STTBaseURL")
	}
	if !policyDependsOnSecretKey(pol, config.SecretKeyLocalOMLXAPIKey) {
		t.Fatal("expected policyDependsOnSecretKey to match oMLX slot via PlannerBaseURL")
	}
}

func TestV053ProbeExternalLocalServersLemonadeFallbackAndAuthIsolation(t *testing.T) {
	var mu sync.Mutex
	var lemonadeAuth, omlxAuth, ollamaAuth string
	var lemonadePaths []string

	ollamaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ollamaAuth = r.Header.Get("Authorization")
		mu.Unlock()
		_, _ = w.Write([]byte(`{"models":[{"name":"qwen3-vl:4b"}]}`))
	}))
	defer ollamaSrv.Close()

	lmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"qwen3-vl-4b-instruct"}]}`))
	}))
	defer lmSrv.Close()

	// Lemonade server returns 404 on /v1/models and 200 on /api/v1/models (Codex P1-6!).
	lemonadeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		lemonadePaths = append(lemonadePaths, r.URL.Path)
		lemonadeAuth = r.Header.Get("Authorization")
		mu.Unlock()
		if r.URL.Path == "/v1/models" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Path == "/api/v1/models" {
			_, _ = w.Write([]byte(`{"data":[{"id":"Qwen3-VL-4B-GGUF"},{"id":"Whisper-Tiny"}]}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer lemonadeSrv.Close()

	// oMLX server requires Bearer token; returns 401 when missing/wrong.
	omlxSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		omlxAuth = r.Header.Get("Authorization")
		mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer omlx-secret-99" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"mlx-community/Qwen3-VL-4B-4bit"}]}`))
	}))
	defer omlxSrv.Close()

	cli := &http.Client{
		Timeout: 2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// Pass 1: No tokens -> oMLX reports AuthRequired, Lemonade auto-discovers /api/v1!
	resNoAuth := probeExternalLocalServersWithEndpoints(
		context.Background(), cli,
		ollamaSrv.URL, lmSrv.URL, lemonadeSrv.URL, omlxSrv.URL,
		nil,
	)
	if !resNoAuth.LemonadeReachable || resNoAuth.LemonadeBaseURL != lemonadeSrv.URL+"/api/v1" {
		t.Fatalf("expected Lemonade /api/v1 fallback discovery, got reachable=%v baseURL=%q paths=%v", resNoAuth.LemonadeReachable, resNoAuth.LemonadeBaseURL, lemonadePaths)
	}
	if len(resNoAuth.LemonadeModels) != 2 {
		t.Fatalf("expected 2 Lemonade models, got %v", resNoAuth.LemonadeModels)
	}
	if resNoAuth.OMLXReachable || !resNoAuth.OMLXAuthRequired {
		t.Fatalf("expected oMLX reachable=false + authRequired=true on 401, got %+v", resNoAuth)
	}

	// Pass 2: With isolated local tokens -> ONLY Lemonade gets Lemonade token, ONLY oMLX gets oMLX token, Ollama gets NONE!
	resWithAuth := probeExternalLocalServersWithEndpoints(
		context.Background(), cli,
		ollamaSrv.URL, lmSrv.URL, lemonadeSrv.URL, omlxSrv.URL,
		func(slot config.SecretKey) ([]byte, error) {
			switch slot {
			case config.SecretKeyLocalLemonadeAPIKey:
				return []byte("lemon-secret-77"), nil
			case config.SecretKeyLocalOMLXAPIKey:
				return []byte("omlx-secret-99"), nil
			default:
				return nil, config.ErrSecretNotFound
			}
		},
	)
	if !resWithAuth.OMLXReachable || resWithAuth.OMLXAuthRequired || len(resWithAuth.OMLXModels) != 1 {
		t.Fatalf("expected oMLX authenticated discovery, got %+v", resWithAuth)
	}
	mu.Lock()
	defer mu.Unlock()
	if ollamaAuth != "" {
		t.Fatalf("Ollama must NEVER receive Lemonade/oMLX local tokens, got %q", ollamaAuth)
	}
	if lemonadeAuth != "Bearer lemon-secret-77" {
		t.Fatalf("Lemonade auth = %q, want Bearer lemon-secret-77", lemonadeAuth)
	}
	if omlxAuth != "Bearer omlx-secret-99" {
		t.Fatalf("oMLX auth = %q, want Bearer omlx-secret-99", omlxAuth)
	}
}

func TestV053VisualRenderFiveBackendLocalEngineAndSpeechPresets(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.LocalLLM.RuntimeMode = config.LocalRuntimeLemonade
	cfg.LocalLLM.LemonadeModel = "Qwen3-VL-4B-GGUF"
	cfg.LocalLLM.LemonadeBaseURL = "http://127.0.0.1:13305/api/v1"
	cfg.LocalLLM.OMLXModel = "mlx-community/Qwen3-VL-4B-4bit"
	cfg.Speech.STTEnabled = true
	cfg.Speech.STTProvider = config.SpeechSTTLocalWhisper
	cfg.Speech.STTBaseURL = config.DefaultLemonadeBaseURL
	cfg.Speech.STTModel = "Whisper-Tiny"
	cfg.Speech.ConfirmShortUtterance = true
	cfg.Speech.TTSEnabled = true
	cfg.Speech.TTSProvider = config.SpeechTTSLocalHTTP
	cfg.Speech.TTSBaseURL = config.DefaultLemonadeBaseURL
	cfg.Speech.TTSModel = "kokoro-v1"

	st := NewSettingsState(mygoui.NewSignal(LangZH), cfg, false, nil)
	st.ActiveTab.Set(TabModels)
	st.ModelsSub.Set(ModelsSubLocalEngine)
	st.LocalLLM.SetSnapshot(LocalLLMSnapshot{
		PackageFlavor:     "thin",
		LauncherConnected: true,
		RuntimeInstalled:  true,
		Running:           false,
		AcceleratorLabel:  "Apple Metal",
		OllamaReachable:   true,
		OllamaModels:      []string{"qwen3-vl:4b"},
		LMStudioReachable: true,
		LMStudioModels:    []string{"qwen3-vl-4b-instruct"},
		LemonadeReachable: true,
		LemonadeBaseURL:   "http://127.0.0.1:13305/api/v1",
		LemonadeModels:    []string{"Qwen3-VL-4B-GGUF", "Whisper-Tiny"},
		OMLXReachable:     true,
		OMLXModels:        []string{"mlx-community/Qwen3-VL-4B-4bit"},
	})

	dumpDir := strings.TrimSpace(os.Getenv("DIVE_DUMP_V053_DIR"))
	dump := func(name string, img *image.RGBA) {
		if dumpDir == "" {
			return
		}
		if err := os.MkdirAll(dumpDir, 0o755); err != nil {
			t.Fatalf("mkdir dumpDir: %v", err)
		}
		f, err := os.Create(filepath.Join(dumpDir, name))
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("png.Encode %s: %v", name, err)
		}
	}

	tt := mygoui.NewTester(func() { RenderSettings(st) }, 960, 660)
	defer tt.Close()
	tt.Frame()

	// 1. 5-backend Local Engine -> Lemonade Server pane.
	for _, want := range []string{
		v050Label(LangZH, "local_rt_embedded"),
		v050Label(LangZH, "local_rt_ollama"),
		v050Label(LangZH, "local_rt_lmstudio"),
		v050Label(LangZH, "local_rt_lemonade"),
		v050Label(LangZH, "local_rt_omlx"),
		"Qwen3-VL-4B-GGUF",
		v050Label(LangZH, "local_optional_token_label"),
	} {
		if !tt.HasText(want) {
			t.Fatalf("Lemonade Local Engine pane missing %q among %v", want, tt.Texts())
		}
	}
	dump("v053_01_local_engine_lemonade.png", rasterizeFrame(t, tt, 960, 660))

	// 2. Switch to Apple Silicon oMLX tab.
	if err := tt.Click(v050Label(LangZH, "local_rt_omlx")); err != nil {
		t.Fatalf("click oMLX runtime segment: %v", err)
	}
	tt.Frame()
	if !tt.HasText("mlx-community/Qwen3-VL-4B-4bit") {
		t.Fatalf("oMLX pane missing discovered model among %v", tt.Texts())
	}
	dump("v053_02_local_engine_omlx.png", rasterizeFrame(t, tt, 960, 660))

	// 3. Speech STT/TTS pane: Lemonade STT chip + ConfirmShortUtterance toggle + Lemonade TTS / OpenAI TTS chips.
	st.ModelsSub.Set(ModelsSubSpeech)
	tt.Frame()
	for _, want := range []string{
		v050Label(LangZH, "stt_confirm_short_title"),
		"Lemonade 本地语音",
		"Lemonade 本地播报",
		"OpenAI TTS",
	} {
		if !tt.HasText(want) {
			t.Fatalf("Speech pane missing %q among %v", want, tt.Texts())
		}
	}
	dump("v053_03_speech_stt_tts_presets.png", rasterizeFrame(t, tt, 960, 660))

	// 4. Decision pane -> click unified Local Engine tab and verify all 5 local backends appear cleanly.
	st.ModelsSub.Set(ModelsSubDecision)
	st.DecisionStrategy.Set(string(config.DecisionStrategyLocalFirst))
	st.DecisionBackend.Set(string(config.DecisionBackendStructured))
	tt.Frame()
	decLocalBtn := "云端快速状态判断 · " + v050Label(LangZH, "provider_local_engine")
	if err := tt.Click(decLocalBtn); err != nil {
		t.Fatalf("click Decision Local Engine button (%q): %v", decLocalBtn, err)
	}
	tt.Frame()
	for _, want := range []string{
		v050Label(LangZH, "local_rt_embedded"),
		v050Label(LangZH, "local_rt_ollama"),
		v050Label(LangZH, "local_rt_lmstudio"),
		v050Label(LangZH, "local_rt_lemonade"),
		v050Label(LangZH, "local_rt_omlx"),
	} {
		if !tt.HasText(want) {
			t.Fatalf("Decision Local Engine view missing %q among %v", want, tt.Texts())
		}
	}
	dump("v053_04_decision_5backends.png", rasterizeFrame(t, tt, 960, 660))
}
