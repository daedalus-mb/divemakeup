package ui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/decision"
	"github.com/web-casa/divemakeup/internal/domain"
)

func TestV054WaylandShortcutFailureDoesNotBlockConfigSave(t *testing.T) {
	portalErr := errors.New("mygo: global shortcuts on Wayland need the app installed, with its desktop entry dive.desktop: GDBus.Error:org.freedesktop.portal.Error.NotAllowed: An app id is required")

	// Case 1: Unchanged hotkeys + Wayland portal refusal -> config.json MUST persist cleanly!
	prevCfg := config.DefaultConfig()
	nextCfg := prevCfg.Clone()
	nextCfg.Provider.Active = config.ProviderCustom
	var persisted bool
	var applyCalls int
	err := saveConfigWithGlobalShortcuts(
		prevCfg, nextCfg, false,
		func() (string, string) { return "", "" },
		func(string, string) error { applyCalls++; return portalErr },
		func(string, string) { t.Fatal("unexpected rollback when hotkeys unchanged") },
		func(config.Config) error { persisted = true; return nil },
	)
	if err != nil {
		t.Fatalf("expected save to succeed despite Wayland portal refusal, got: %v", err)
	}
	if !persisted {
		t.Fatal("expected persistCfg to commit config.json")
	}
	if applyCalls != 1 {
		t.Fatalf("expected 1 best-effort apply call, got %d", applyCalls)
	}

	// Case 2: Changed hotkey + Wayland portal refusal -> non-fatal platform error still persists cfg.
	changedCfg := prevCfg.Clone()
	changedCfg.UI.TogglePTTHotkey = "Alt+Shift+D"
	persisted = false
	err = saveConfigWithGlobalShortcuts(
		prevCfg, changedCfg, false,
		func() (string, string) { return "", "" },
		func(string, string) error { return portalErr },
		func(string, string) {},
		func(config.Config) error { persisted = true; return nil },
	)
	if err != nil || !persisted {
		t.Fatalf("expected Wayland portal refusal on changed hotkey to persist gracefully, err=%v persisted=%v", err, persisted)
	}

	// Case 3: Real OS hotkey conflict on supporting OS -> blocks save AND maps to ErrHotkeyBindFailed!
	conflictErr := errors.New("hotkey already registered by another application")
	persisted = false
	err = saveConfigWithGlobalShortcuts(
		prevCfg, changedCfg, false,
		func() (string, string) {
			return prevCfg.UI.EffectiveTogglePTTHotkey(), prevCfg.UI.EffectiveEmergencyStopHotkey()
		},
		func(string, string) error { return conflictErr },
		func(string, string) {},
		func(config.Config) error { persisted = true; return nil },
	)
	if err == nil || persisted {
		t.Fatalf("expected real OS hotkey conflict to block save, err=%v persisted=%v", err, persisted)
	}
	for _, lang := range []Language{LangEN, LangZH, LangZHTW, LangJA, LangDE, LangKO, LangES, LangFR} {
		msg := localizedSettingsError(lang, portalErr)
		want := copyFor(lang).ErrHotkeyBindFailed
		if msg == "" || msg != want || msg == copyFor(lang).ErrGenericSettings {
			t.Fatalf("lang=%s localizedSettingsError(portalErr) = %q, want ErrHotkeyBindFailed %q", lang, msg, want)
		}
	}

	// Case 4: Transactional rollback when shortcut rebind succeeded but config persistence failed.
	var rolledBack bool
	err = saveConfigWithGlobalShortcuts(
		prevCfg, changedCfg, false,
		func() (string, string) { return "Alt+Space", "Ctrl+Shift+Escape" },
		func(string, string) error { return nil },
		func(p, s string) {
			if p == "Alt+Space" && s == "Ctrl+Shift+Escape" {
				rolledBack = true
			}
		},
		func(config.Config) error { return errors.New("disk full") },
	)
	if err == nil || !rolledBack {
		t.Fatalf("expected rollback on persist failure, err=%v rolledBack=%v", err, rolledBack)
	}
}

func TestV054CustomOMLXUIProbeDecisionTokenAndStaleClear(t *testing.T) {
	var sawAuth atomic.Value
	omlxSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth.Store(r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/v1/models"):
			_, _ = w.Write([]byte(`{"data":[{"id":"Qwen4-35B-A3B"}]}`))
		case strings.HasSuffix(r.URL.Path, "/v1/chat/completions"):
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"answers\":{\"q1\":{\"probability\":0.92,\"confidence\":0.9}}}"}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer omlxSrv.Close()

	cfg := config.DefaultConfig()
	cfg.LocalLLM.RuntimeMode = config.LocalRuntimeOMLX
	cfg.LocalLLM.OMLXBaseURL = omlxSrv.URL + "/v1"

	// 1. UI section round-trip + custom oMLX discovery probe (matching saved origin receives token).
	sec := NewLocalLLMUISection(cfg)
	if got := sec.OMLXBaseURL.Get(); got != cfg.LocalLLM.OMLXBaseURL {
		t.Fatalf("OMLXBaseURL signal = %q, want %q", got, cfg.LocalLLM.OMLXBaseURL)
	}
	readTok := func(sk config.SecretKey) ([]byte, error) {
		if sk == config.SecretKeyLocalOMLXAPIKey {
			return []byte("omlx-probe-tok"), nil
		}
		return nil, config.ErrSecretNotFound
	}
	res := ProbeExternalLocalServersWithOptions(context.Background(), cfg.LocalLLM.OMLXBaseURL, sec.SavedOMLXBaseURL, sec.Port, readTok)
	if !res.OMLXReachable || len(res.OMLXModels) != 1 || res.OMLXModels[0] != "Qwen4-35B-A3B" {
		t.Fatalf("custom oMLX probe failed: %+v", res)
	}
	if gotAuth, _ := sawAuth.Load().(string); gotAuth != "Bearer omlx-probe-tok" {
		t.Fatalf("custom oMLX probe auth = %q, want Bearer omlx-probe-tok", gotAuth)
	}

	// 1b. Codex P1-2: Unsaved different oMLX port MUST NOT receive the stored token from the prior saved origin!
	sawAuth.Store("")
	resUnsaved := ProbeExternalLocalServersWithOptions(context.Background(), cfg.LocalLLM.OMLXBaseURL, config.DefaultOMLXBaseURL, sec.Port, readTok)
	if !resUnsaved.OMLXReachable {
		t.Fatalf("unsaved custom oMLX probe should still discover unauthenticated server, got %+v", resUnsaved)
	}
	if gotAuth, _ := sawAuth.Load().(string); gotAuth != "" {
		t.Fatalf("unsaved oMLX port received prior port's stored token: %q", gotAuth)
	}
	// Conflicting managed port (e.g. :11434 Ollama) is skipped without probing as oMLX!
	resConflict := ProbeExternalLocalServersWithOptions(context.Background(), "http://127.0.0.1:11434/v1", "http://127.0.0.1:11434/v1", sec.Port, readTok)
	if resConflict.OMLXReachable || resConflict.OMLXBaseURL != "" {
		t.Fatalf("conflicting port :11434 must not be probed as oMLX: %+v", resConflict)
	}

	// 2. BuildDecisionRouterWithLocal resolves SecretKeyLocalOMLXAPIKey for custom-port oMLX!
	sawAuth.Store("")
	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyLocalOMLXAPIKey, []byte("omlx-decision-tok"))
	decCfg := config.DecisionConfig{
		Strategy:        config.DecisionStrategyHybrid,
		Backend:         config.DecisionBackendStructured,
		StructuredURL:   omlxSrv.URL + "/v1",
		StructuredModel: "Qwen4-35B-A3B",
	}
	router, err := BuildDecisionRouterWithLocal(decCfg, cfg.LocalLLM, secrets)
	if err != nil {
		t.Fatalf("BuildDecisionRouterWithLocal: %v", err)
	}
	_, err = router.Decide(context.Background(), &domain.ObservationSnapshot{
		ObservationID: "obs-1",
		ActiveWindow:  domain.WindowIdentity{AppID: "com.test.app", Title: "Editor", Integrity: domain.IntegrityMedium},
	}, []decision.Question{{Name: "q1", Kind: decision.KindPredicate, Instructions: "Is the screen ready?"}})
	if err != nil {
		t.Fatalf("router.Decide(custom oMLX): %v", err)
	}
	if gotAuth, _ := sawAuth.Load().(string); gotAuth != "Bearer omlx-decision-tok" {
		t.Fatalf("Decision L1 custom oMLX auth = %q, want Bearer omlx-decision-tok", gotAuth)
	}

	// 3. Changing oMLX loopback port MUST mark SecretKeyLocalOMLXAPIKey stale so tokens never cross ports.
	st := NewSettingsState(mygoui.NewSignal(LangEN), cfg, true, nil)
	changed := cfg.Clone()
	changed.LocalLLM.OMLXBaseURL = "http://127.0.0.1:19999/v1"
	stale := st.changedHostOrigins(changed)
	if _, ok := stale[config.SecretKeyLocalOMLXAPIKey]; !ok {
		t.Fatalf("expected changing oMLX loopback port to mark SecretKeyLocalOMLXAPIKey stale, got %v", stale)
	}
}

func TestV054OllamaCloudModelFilterAndNearPanelDodgeAndEnvLocalePrecedence(t *testing.T) {
	// 1. Ollama discovery filters :cloud proxy tags and entries with non-empty remote_host.
	ollamaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"models":[
			{"name":"qwen3-vl:4b"},
			{"name":"qwen3.5:397b-cloud:cloud"},
			{"name":"deepseek-v3:cloud"},
			{"name":"proxied-model:latest","remote_host":"https://ollama.com"},
			{"name":"gemma4:e4b"}
		]}`))
	}))
	defer ollamaSrv.Close()

	ok, models := probeOllamaLoopbackURL(context.Background(), ollamaSrv.Client(), ollamaSrv.URL+"/api/tags")
	if !ok {
		t.Fatal("expected probeOllamaLoopbackURL to succeed")
	}
	if len(models) != 2 || models[0] != "qwen3-vl:4b" || models[1] != "gemma4:e4b" {
		t.Fatalf("expected only truly local models, got %v", models)
	}

	// 2. Near-panel click within 120x54 verification patch half-extents (outside old 24px margin) triggers dodge!
	work := domain.Rect{X: 0, Y: 0, Width: 1440, Height: 900}
	panelTopCenter := domain.Rect{X: 460, Y: 24, Width: 520, Height: 66} // right edge x=980, bottom edge y=90
	nearClick := domain.Point{X: 1040, Y: 60}                            // 60px right of panel: inside 120px half-patch!
	pos, dodged := ComputeDodgePositionForAction(panelTopCenter, domain.Action{
		Kind:        domain.ActionClick,
		TargetPoint: nearClick,
	}, work, work)
	if !dodged {
		t.Fatalf("expected near-panel click 60px from edge (within 120x54 verification patch) to trigger dodge, got pos=%+v", pos)
	}

	// 3. GNU gettext LANGUAGE precedence over LANG (Issue #11 bonus).
	t.Setenv("LC_ALL", "")
	t.Setenv("LANGUAGE", "fr_FR:en_US")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "en_US.UTF-8")
	locs := detectEnvLocales()
	if len(locs) < 2 || locs[0] != "fr_FR" {
		t.Fatalf("expected LANGUAGE (fr_FR) to precede LANG (en_US.UTF-8), got %v", locs)
	}
	if resolved := ResolveEffectiveLanguage(LangSystem, locs...); resolved != LangFR {
		t.Fatalf("expected LangFR from LANGUAGE=fr_FR, got %s", resolved)
	}
}
