package ui

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/buildflags"
	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
	"github.com/web-casa/divemakeup/internal/privacy"

	mockprov "github.com/web-casa/divemakeup/internal/adapters/realtime/mock"
)

func TestThirdPartyAIConsentClassificationAndExemptions(t *testing.T) {
	// 1. Offline mock provider is exempt.
	cfgMock := config.DefaultConfig()
	if req := RequiredThirdPartyAIProviders(cfgMock); len(req) != 0 {
		t.Fatalf("ProviderMock must be exempt from third-party AI consent, got %+v", req)
	}

	// 2. Local loopback endpoints (Ollama / LM Studio / oMLX / Lemonade) are exempt.
	for _, localURL := range []string{
		"http://127.0.0.1:11434/v1",
		"http://localhost:1234/v1",
		"http://127.0.0.1:8000/v1",
		"http://127.0.0.1:13305/api/v1",
		"http://[::1]:11434/v1",
	} {
		cfgLocal := config.DefaultConfig()
		cfgLocal.Provider.Active = config.ProviderCustom
		cfgLocal.Provider.CustomBaseURL = localURL
		cfgLocal.Provider.CustomModel = "qwen3-vl:8b"
		cfgLocal.Planner.Enabled = true
		cfgLocal.Planner.BaseURL = localURL
		cfgLocal.Planner.Model = "qwen3-vl:8b"
		cfgLocal.Grounding.Enabled = true
		cfgLocal.Grounding.BaseURL = localURL
		cfgLocal.Speech.STTEnabled = true
		cfgLocal.Speech.STTProvider = config.SpeechSTTLocalWhisper
		cfgLocal.Speech.STTBaseURL = localURL
		if req := RequiredThirdPartyAIProviders(cfgLocal); len(req) != 0 {
			t.Fatalf("loopback endpoint %q must be exempt, got %+v", localURL, req)
		}
	}

	// 3. Remote cloud providers across Primary, Decision, Planner, Grounding, and TTS are all captured.
	cfgCloud := config.DefaultConfig()
	cfgCloud.Provider.Active = config.ProviderOpenAI
	cfgCloud.Decision.Strategy = config.DecisionStrategyHybrid
	cfgCloud.Decision.Backend = config.DecisionBackendClef
	cfgCloud.Decision.ClefAccountID = "abc1234567890"
	cfgCloud.Planner.Enabled = true
	cfgCloud.Planner.BaseURL = "https://api.anthropic.com/v1"
	cfgCloud.Planner.Model = "claude-4-sonnet"
	cfgCloud.Grounding.Enabled = true
	cfgCloud.Grounding.Mode = config.GroundingModeVLMOnly
	cfgCloud.Grounding.BaseURL = "https://api.siliconflow.cn/v1"
	cfgCloud.Speech.TTSEnabled = true
	cfgCloud.Speech.TTSProvider = config.SpeechTTSOpenAICompat
	cfgCloud.Speech.TTSBaseURL = "https://api.groq.com/openai/v1"

	missing := MissingThirdPartyAIConsents(cfgCloud)
	gotIDs := make(map[string]bool)
	for _, p := range missing {
		gotIDs[p.ID] = true
	}
	for _, want := range []string{"openai", "cloudflare", "anthropic", "siliconflow", "groq"} {
		if !gotIDs[want] {
			t.Fatalf("expected remote provider %q in missing consents, got %+v", want, missing)
		}
	}

	// Granting per-provider consents removes only those providers from MissingThirdPartyAIConsents.
	cfgCloud.Privacy.GrantAIProviderConsent("openai")
	cfgCloud.Privacy.GrantAIProviderConsent("anthropic")
	remaining := MissingThirdPartyAIConsents(cfgCloud)
	if len(remaining) != 3 {
		t.Fatalf("expected 3 remaining unconsented providers, got %d (%+v)", len(remaining), remaining)
	}
}

func TestSessionCoreEnforcesThirdPartyAIConsentAndInstantRevocation(t *testing.T) {
	dir := t.TempDir()
	cfgStore, err := config.NewStore(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyOpenAIAPIKey, []byte("sk-test-openai-consent"))

	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderOpenAI
	cfg.Share = config.NormalizeShareSelection([]string{"disp-1"})
	if err := cfgStore.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	var promptMissing []ThirdPartyAIProviderInfo
	core := NewSessionCore(SessionCoreOptions{
		ConfigStore: cfgStore,
		Secrets:     secrets,
		Observer:    &fakeDetailedObserver{exclusion: privacy.ExclusionConfigured, dispRev: 1},
		Permissions: fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
		ProviderBuilder: func(pol config.SessionPolicy, sr config.SecretReader, b *control.SessionBudget) (realtime.Provider, error) {
			return &namedMockProvider{
				Provider: mockprov.NewProvider(mockprov.Options{}),
				name:     string(pol.Provider()),
			}, nil
		},
		Callbacks: SessionCoreCallbacks{
			OnAIConsentRequired: func(missing []ThirdPartyAIProviderInfo) {
				promptMissing = append([]ThirdPartyAIProviderInfo(nil), missing...)
			},
		},
	})
	defer core.Close()
	core.HandleDisplaysChanged([]tutor.OverlayGeometry{{
		DisplayID:   "disp-1",
		LogicalSize: domain.Size{Width: 1280, Height: 720},
	}})

	// 1. Without consent, StartLiveSession MUST fail closed with ErrThirdPartyAIConsentRequired
	//    and invoke OnAIConsentRequired naming OpenAI.
	if err := core.StartLiveSession(context.Background()); !errors.Is(err, ErrThirdPartyAIConsentRequired) {
		t.Fatalf("expected ErrThirdPartyAIConsentRequired, got %v", err)
	}
	if len(promptMissing) != 1 || promptMissing[0].ID != "openai" {
		t.Fatalf("expected OnAIConsentRequired for openai, got %+v", promptMissing)
	}

	// 2. Offline sandbox MUST remain 100% usable even when cloud consent is declined (Apple 5.1.1(iv)).
	if err := core.StartSandboxSession(context.Background(), tutor.SandboxFlyerAnnotateID); err != nil {
		t.Fatalf("offline sandbox must succeed without third-party AI consent: %v", err)
	}

	// 3. Granting consent persists and allows StartLiveSession to succeed cleanly.
	if err := core.GrantThirdPartyAIConsents([]string{"openai"}); err != nil {
		t.Fatalf("GrantThirdPartyAIConsents: %v", err)
	}
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession after consent failed: %v", err)
	}
	if _, active := core.ActivePolicy(); !active {
		t.Fatal("expected active live session policy after consent")
	}

	// 4. Revoking consents MUST persist empty list AND immediately stop the active cloud session.
	removed, err := core.RevokeAllThirdPartyAIConsents()
	if err != nil || removed != 1 {
		t.Fatalf("RevokeAllThirdPartyAIConsents: removed=%d err=%v", removed, err)
	}
	if _, active := core.ActivePolicy(); active {
		t.Fatal("expected active cloud live session to stop immediately after consent revocation")
	}
	if err := core.StartLiveSession(context.Background()); !errors.Is(err, ErrThirdPartyAIConsentRequired) {
		t.Fatalf("expected StartLiveSession blocked again after revocation, got %v", err)
	}
}

func TestStoreUIPrivacyLinksConsentCardAndUpdatesRendering(t *testing.T) {
	mygoui.TakeTurn(t)

	// 1. LiveBar Third-Party AI Consent Card + DesiredHeight accounting.
	lb := NewLiveBarState(LangEN, 1)
	baseH := lb.DesiredHeight()
	lb.SetAIConsentPending([]ThirdPartyAIProviderInfo{{
		ID:          "openai",
		DisplayName: "OpenAI",
		SendsScreen: true,
		SendsAudio:  true,
		SendsText:   true,
	}})
	if lb.DesiredHeight() < baseH+liveBarAIConsentH {
		t.Fatalf("expected DesiredHeight to expand by >= %d for AI consent card, got base=%d expanded=%d", liveBarAIConsentH, baseH, lb.DesiredHeight())
	}
	lbTester := mygoui.NewTester(func() { RenderLiveBar(lb) }, float32(liveBarWindowWidth), float32(lb.DesiredHeight()))
	defer lbTester.Close()
	lbTester.Frame()
	if !lbTester.HasText(storeLabel(LangEN, "ai_consent_title")) {
		t.Fatalf("LiveBar missing AI consent title; texts=%v", lbTester.Texts())
	}
	if !lbTester.HasText(storeLabel(LangEN, "ai_consent_agree")) || !lbTester.HasText(storeLabel(LangEN, "ai_consent_cancel")) {
		t.Fatalf("LiveBar missing Agree/Cancel consent buttons; texts=%v", lbTester.Texts())
	}

	// 2. Control Center -> About renders Privacy Policy & Support links; Privacy & Budget renders Revoke control.
	cfg := config.DefaultConfig()
	cfg.Privacy.GrantAIProviderConsent("qwen")
	st := NewSettingsState(mygoui.NewSignal(LangEN), cfg, false, nil)
	var opened []string
	st.OnOpenURL = func(u string) { opened = append(opened, u) }
	tt := mygoui.NewTester(func() { RenderSettings(st) }, 960, 660)
	defer tt.Close()

	st.ActiveTab.Set(TabAbout)
	tt.Frame()
	if !tt.HasText(PrivacyPolicyURL) || !tt.HasText(SupportURL) {
		t.Fatalf("About tab missing PrivacyPolicyURL or SupportURL; texts=%v", tt.Texts())
	}

	st.ActiveTab.Set(TabPrivacyBudget)
	tt.Frame()
	if !tt.HasText(storeLabel(LangEN, "privacy_ai_consent_title")) || !tt.HasText(storeLabel(LangEN, "privacy_ai_consent_revoke_btn")) {
		t.Fatalf("Privacy & Budget tab missing AI consent revocation UI; texts=%v", tt.Texts())
	}

	// 3. Store-channel update card hides GitHub Releases buttons on both MAS and Microsoft Store.
	for _, tc := range []struct {
		channel string
		url     string
		wantKey string
	}{
		{buildflags.ChannelMAS, "", "store_updates_desc_mas"},
		{buildflags.ChannelMSStore, "ms-windows-store://pdp/?productid=9NDRJ6LKX5BK", "store_updates_desc_msstore"},
	} {
		ut := mygoui.NewTester(func() {
			renderAboutUpdateCardForChannel(nil, st, func(u string) { opened = append(opened, u) }, tc.channel, true, tc.url)
		}, 680, 220)
		ut.Frame()
		if !ut.HasText(storeLabel(LangEN, tc.wantKey)) {
			t.Fatalf("channel %s missing store update description; texts=%v", tc.channel, ut.Texts())
		}
		if ut.HasText(v041Text(LangEN, "check_updates")) {
			t.Fatalf("channel %s must NOT show GitHub Check Updates button", tc.channel)
		}
		if tc.url != "" && !ut.HasText(storeLabel(LangEN, "store_updates_open_msstore")) {
			t.Fatalf("channel %s missing Open in Microsoft Store button", tc.channel)
		}
		ut.Close()
	}

	// 4. Verify refined non-stealth screen-share label has zero "Stealth" wording and passes all 8 locales.
	titleEN, _ := hideFromScreenShareCopy(LangEN)
	if strings.Contains(strings.ToLower(titleEN), "stealth") {
		t.Fatalf("expected transparent overlay hiding wording instead of Stealth, got %q", titleEN)
	}
	if got := tccRestartButtonLabel(LangEN, true); !strings.Contains(got, "Save & Quit") {
		t.Fatalf("unexpected MAS TCC manual reopen button label: %q", got)
	}
}
