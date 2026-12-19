package ui

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"

	mockprov "github.com/web-casa/divemakeup/internal/adapters/realtime/mock"
	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
	"github.com/web-casa/divemakeup/internal/platform/observe"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
)

func TestCanonicalDisplayIDCrossOS(t *testing.T) {
	if got := canonicalDisplayID("windows", 123456, `\\.\DISPLAY1`); got != `\\.\DISPLAY1` {
		t.Fatalf("windows display ID must match Win32 szDevice, got %q", got)
	}
	if got := canonicalDisplayID("windows", 42, ""); got != "42" {
		t.Fatalf("windows fallback when label empty should be numeric ID, got %q", got)
	}
	if got := canonicalDisplayID("darwin", 69733382, "Built-in Retina Display"); got != "69733382" {
		t.Fatalf("darwin display ID must be CGDirectDisplayID decimal, got %q", got)
	}
	if got := canonicalDisplayID("linux", 7, "DP-1"); got != "7" {
		t.Fatalf("linux display ID must remain numeric ID, got %q", got)
	}
}

func TestLiveBarCompactDesiredHeightTranscriptAndExecStarting(t *testing.T) {
	lb := NewLiveBarState(LangEN, 1)
	if h := lb.DesiredHeight(); h != liveBarCompactH {
		t.Fatalf("idle LiveBar must stay compact (%dpx) to avoid invisible click-trap, got %d", liveBarCompactH, h)
	}

	lb.SetTranscript("Click the blue Save button on the top right.")
	hWithCaption := lb.DesiredHeight()
	if hWithCaption <= liveBarCompactH {
		t.Fatalf("transcript bubble must expand LiveBar height, got %d", hWithCaption)
	}

	iss := control.NewIssue(control.IssueNetworkDisconnected)
	lb.SetIssue(&iss)
	if h := lb.DesiredHeight(); h <= hWithCaption {
		t.Fatalf("issue banner must further expand LiveBar height, got %d <= %d", h, hWithCaption)
	}

	// Clearing transcript and issue collapses LiveBar back to exact compact height.
	lb.SetTranscript("")
	lb.SetIssue(nil)
	if h := lb.DesiredHeight(); h != liveBarCompactH {
		t.Fatalf("cleared LiveBar must collapse back to %dpx, got %d", liveBarCompactH, h)
	}

	// Double-click re-entry guard on Confirm Exec (Audit P2-3) via sleek ••• More popover.
	lb.LauncherConnected.Set(true)
	confirmCalls := 0
	lb.OnConfirmEnableExec = func() { confirmCalls++ }
	tt := mygoui.NewTester(func() { RenderLiveBar(lb) }, liveBarWindowWidth, 380)
	defer tt.Close()

	if err := tt.Click("More"); err != nil {
		t.Fatalf("click More: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Enable Exec…"); err != nil {
		t.Fatalf("click Enable Exec: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Confirm Exec"); err != nil {
		t.Fatalf("click Confirm Exec: %v", err)
	}
	tt.Frame()
	if !lb.ExecStarting.Get() || confirmCalls != 1 {
		t.Fatalf("expected ExecStarting=true and 1 callback, got starting=%v calls=%d", lb.ExecStarting.Get(), confirmCalls)
	}
	// While ExecStarting is true, consent button is hidden and cannot be clicked again.
	if _, ok := tt.Find("Confirm Exec"); ok {
		t.Fatal("Confirm Exec button must hide while ExecStarting is true")
	}
}

func TestQuickInputEscapeAndErrorFeedback(t *testing.T) {
	qi := NewQuickInputState(LangEN)
	closed := 0
	qi.OnClose = func() { closed++ }
	qi.ErrorText.Set("Network connection interrupted")

	tt := mygoui.NewTester(func() { RenderQuickInput(qi) }, 520, 180)
	defer tt.Close()

	if _, ok := tt.Find("Network connection interrupted"); !ok {
		t.Fatal("expected QuickInput ErrorText to be visible")
	}
	tt.Key(0, mygoui.KeyEscape)
	tt.Frame()
	if closed != 1 || qi.ErrorText.Get() != "" {
		t.Fatalf("Escape must close QuickInput and clear ErrorText, got closed=%d err=%q", closed, qi.ErrorText.Get())
	}
}

func TestOverlayManagerAuthorizedDisplaysOnlyAndReduceMotion(t *testing.T) {
	mgr := NewOverlayManager(1, false)
	s1, _ := mgr.BindDisplay("disp-1", domain.Size{Width: 1920, Height: 1080}, domain.Point{}, 1)
	s2, _ := mgr.BindDisplay("disp-2", domain.Size{Width: 1920, Height: 1080}, domain.Point{}, 1)

	mgr.SetSharingActiveDisplays(true, []string{"disp-1"})
	if !s1.SharingActive() || !s1.ShouldShow() {
		t.Fatal("authorized display disp-1 must show sharing border")
	}
	if s2.SharingActive() || s2.ShouldShow() {
		t.Fatal("unauthorized secondary display disp-2 must NOT show sharing border (Audit P1-8)")
	}

	mgr.SetReduceMotion(true)
	if !s1.ReduceMotion() || !s2.ReduceMotion() {
		t.Fatal("SetReduceMotion(true) must propagate to existing display stores")
	}
	s3, err := mgr.BindDisplay("disp-3", domain.Size{Width: 1280, Height: 720}, domain.Point{}, 0)
	if err != nil || s3 == nil {
		t.Fatalf("BindDisplay disp-3: %v", err)
	}
	if !s3.ReduceMotion() {
		t.Fatal("newly bound display store must inherit ReduceMotion=true")
	}
	if s3.SharingActive() {
		t.Fatal("newly hotplugged unauthorized display disp-3 must NOT inherit sharing border")
	}
}

type fakeHealthyObserver struct {
	protectTerms bool
	extraKW      []string
}

func (f *fakeHealthyObserver) CaptureDetailed(_ context.Context, _ ports.CaptureRequest) (observe.CaptureOutcome, error) {
	return observe.CaptureOutcome{
		DisplayRevision: 1,
		Exclusion:       privacy.ExclusionVerified,
		SelfPollution:   privacy.SelfPollutionResult{},
		Snapshot: domain.ObservationSnapshot{
			DisplayRevision: 1,
		},
	}, nil
}

func (f *fakeHealthyObserver) DisplayRevision() uint64 { return 1 }
func (f *fakeHealthyObserver) Close() error            { return nil }
func (f *fakeHealthyObserver) SetPrivacyPreferences(protectTerminals bool, extraKeywords []string) {
	f.protectTerms = protectTerminals
	f.extraKW = slices.Clone(extraKeywords)
}

type fakeGrantedPerms struct{}

func (fakeGrantedPerms) CheckAll() (control.PermissionSnapshot, error) {
	return control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}, nil
}

type fakeMemSecrets struct {
	m map[config.SecretKey][]byte
}

func (f *fakeMemSecrets) Set(k config.SecretKey, v []byte) error {
	if f.m == nil {
		f.m = make(map[config.SecretKey][]byte)
	}
	if len(v) == 0 {
		delete(f.m, k)
		return nil
	}
	f.m[k] = slices.Clone(v)
	return nil
}
func (f *fakeMemSecrets) Get(k config.SecretKey) ([]byte, error) {
	v, ok := f.m[k]
	if !ok {
		return nil, config.ErrSecretNotFound
	}
	return slices.Clone(v), nil
}
func (f *fakeMemSecrets) Delete(k config.SecretKey) error { delete(f.m, k); return nil }
func (f *fakeMemSecrets) Has(k config.SecretKey) (bool, error) {
	_, ok := f.m[k]
	return ok, nil
}

type namedMockProvider struct {
	*mockprov.Provider
	name string
}

func (n *namedMockProvider) Name() string { return n.name }

func TestSaveConfigRetiresStaleSandboxClearsIssueAndSavesLanguage(t *testing.T) {
	tmp := t.TempDir()
	cfgStore, err := config.NewStore(filepath.Join(tmp, "config.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	onbStore, err := config.NewOnboardingStore(filepath.Join(tmp, "onboarding.json"))
	if err != nil {
		t.Fatalf("NewOnboardingStore: %v", err)
	}
	obs := &fakeHealthyObserver{}
	sec := &fakeMemSecrets{m: map[config.SecretKey][]byte{
		config.SecretKeyQwenAPIKey: []byte("test-qwen-key"),
	}}
	ovMgr := NewOverlayManager(1, false)
	var issuesCleared int
	core := NewSessionCore(SessionCoreOptions{
		ConfigStore:     cfgStore,
		OnboardingStore: onbStore,
		Secrets:         sec,
		Observer:        obs,
		Permissions:     fakeGrantedPerms{},
		OverlayManager:  ovMgr,
		HostOS:          "darwin",
		ProviderBuilder: func(pol config.SessionPolicy, sr config.SecretReader, b *control.SessionBudget) (realtime.Provider, error) {
			return &namedMockProvider{
				Provider: mockprov.NewProvider(mockprov.Options{}),
				name:     string(pol.Provider()),
			}, nil
		},
		Callbacks: SessionCoreCallbacks{
			OnIssueCleared: func() { issuesCleared++ },
		},
	})
	defer core.Close()

	// Start default offline sandbox first.
	if err := core.StartSandboxSession(context.Background(), tutor.SandboxFlyerAnnotateID); err != nil {
		t.Fatalf("StartSandboxSession: %v", err)
	}
	if core.ActiveSandboxID() != tutor.SandboxFlyerAnnotateID {
		t.Fatalf("expected active sandbox, got %q", core.ActiveSandboxID())
	}

	// Configure real BYOK Qwen provider + Privacy/ReduceMotion preferences -> MUST retire stale mock sandbox!
	cfg := core.Config()
	cfg.Provider.Active = config.ProviderQwen
	cfg.Share = config.NormalizeShareSelection([]string{"disp-1"})
	cfg.Privacy.ProtectTerminals = false
	cfg.Privacy.ExtraBlockedKeywords = []string{"vault"}
	for _, tok := range RequiredConsentTokensForProviders(RequiredThirdPartyAIProviders(cfg)) {
		cfg.Privacy.GrantAIProviderConsent(tok)
	}
	cfg.UI.ReduceMotion = true
	reauth, _, err := core.SaveConfig(cfg)
	if err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	if reauth {
		t.Fatal("retiring offline sandbox should not emit live reauth banner")
	}
	if core.ActiveSandboxID() != "" {
		t.Fatalf("stale offline sandbox must be retired after switching to cloud provider (Audit P0-5), got %q", core.ActiveSandboxID())
	}
	if obs.protectTerms || len(obs.extraKW) != 1 || obs.extraKW[0] != "vault" {
		t.Fatalf("privacy preferences must sync to observer (Audit P1-3), got protect=%v kw=%v", obs.protectTerms, obs.extraKW)
	}

	// Register 2 displays and start live session -> MUST clear stale issues & activate border ONLY on disp-1!
	core.HandleDisplaysChanged([]tutor.OverlayGeometry{
		{DisplayID: "disp-1", LogicalSize: domain.Size{Width: 1920, Height: 1080}},
		{DisplayID: "disp-2", LogicalSize: domain.Size{Width: 1920, Height: 1080}},
	})
	clearedBefore := issuesCleared
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession: %v", err)
	}
	if issuesCleared <= clearedBefore {
		t.Fatal("StartLiveSession must clear stale issues on success (Audit P0-8)")
	}
	s1, _ := ovMgr.StoreFor("disp-1")
	s2, _ := ovMgr.StoreFor("disp-2")
	if !s1.SharingActive() || s2.SharingActive() {
		t.Fatalf("only authorized disp-1 may be sharing-active, got s1=%v s2=%v", s1.SharingActive(), s2.SharingActive())
	}

	// SaveLanguage persists cleanly without disrupting the active live session (Audit P1-10).
	if err := core.SaveLanguage("en"); err != nil {
		t.Fatalf("SaveLanguage: %v", err)
	}
	if !core.IsLiveSharingActive() {
		t.Fatal("SaveLanguage must not stop active live session")
	}
	loaded, err := cfgStore.Load()
	if err != nil || loaded.Config.UI.Language != "en" {
		t.Fatalf("expected persisted UI.Language=en, got %+v err=%v", loaded.Config.UI.Language, err)
	}
}

func TestOnboardingManualTCCRestartBackResetAndSandboxPreview(t *testing.T) {
	tmp := t.TempDir()
	onbStore, err := config.NewOnboardingStore(filepath.Join(tmp, "onboarding.json"))
	if err != nil {
		t.Fatalf("NewOnboardingStore: %v", err)
	}
	core := NewSessionCore(SessionCoreOptions{
		OnboardingStore: onbStore,
		HostOS:          "darwin",
	})
	defer core.Close()

	// Exhaust automated restart cap (1), then verify explicit user manual restart STILL works (Audit P0-1, P1-2).
	if ok, _ := core.PrepareTCCRestart(); !ok {
		t.Fatal("first auto PrepareTCCRestart on darwin should succeed")
	}
	if ok, _ := core.PrepareTCCRestart(); ok {
		t.Fatal("second auto PrepareTCCRestart must respect MaxAutoTCCRestarts=1")
	}
	if !core.PrepareManualTCCRestart() {
		t.Fatal("explicit user PrepareManualTCCRestart must never permanently lock out retries on darwin")
	}

	// GoBack & ResetOnboarding navigation (Audit P1-6).
	core.AdvanceOnboardingFromWelcome()
	core.AdvanceOnboardingFromProvider(true)
	if step := core.GoBackOnboarding(); step != control.OnboardingStepProviderSetup {
		t.Fatalf("expected GoBack from Practice -> ProviderSetup, got %s", step)
	}
	st := core.ResetOnboarding()
	if st.Step != control.OnboardingStepPermissions {
		t.Fatalf("expected ResetOnboarding -> Permissions, got %s", st.Step)
	}

	// Sandbox preview window renders target boxes AND scaled annotations cleanly (Audit P0-6).
	mgr := NewOverlayManager(1, false)
	spec := tutor.FlyerSandboxSpec()
	_, _ = mgr.BindDisplay(spec.DisplayID, spec.LogicalSize, domain.Point{}, 1)
	_ = mgr.Apply(spec.DisplayID, 1, dsl.AnnotationCommand{
		Op:     dsl.AnnotCircle,
		ID:     "preview-c1",
		Points: []domain.Point{{X: 300, Y: 240}},
		Radius: 40,
		Color:  "blue",
	})
	sbState := NewSandboxPreviewState(mygoui.NewSignal(LangZH), mgr)
	sbState.SandboxID.Set(spec.ID)
	sbState.PassedText.Set("✓ 已通过")
	tt := mygoui.NewTester(func() { RenderSandboxPreview(sbState) }, 860, 580)
	defer tt.Close()
	if _, ok := tt.Find("✓ 已通过"); !ok {
		t.Fatal("expected passed badge in SandboxPreview window")
	}
}

func TestSettingsRejectsInvalidNumbersAndAutoSavesTypedKey(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderQwen
	st := NewSettingsState(mygoui.NewSignal(LangEN), cfg, false, []DisplayChoice{
		{ID: "d1", Label: "Main", Primary: true},
	})
	var keyMu sync.Mutex
	var savedKey string
	var savedCfgCount atomic.Int32
	st.OnSaveKey = func(k config.SecretKey, raw []byte) error {
		keyMu.Lock()
		savedKey = string(k) + ":" + string(raw)
		keyMu.Unlock()
		return nil
	}
	st.OnSaveConfig = func(c config.Config) error {
		savedCfgCount.Add(1)
		return nil
	}

	tt := mygoui.NewTester(func() { RenderSettings(st) }, 620, 740)
	defer tt.Close()

	// Invalid numeric input must be rejected explicitly (NEVER silently save as "OK"; Audit P1-3).
	st.ToggleMaxSecs.Set("not-a-number")
	for range 8 {
		tt.Scroll(mygoui.Point{X: 300, Y: 320}, 0, 120)
		tt.Frame()
	}
	if err := tt.Click(copyFor(LangEN).SettingsSaveBtn); err != nil {
		t.Fatalf("click Save Settings: %v", err)
	}
	tt.Frame()
	if savedCfgCount.Load() != 0 || st.FeedbackText.Get() != copyFor(LangEN).SettingsInvalidNum {
		t.Fatalf("invalid number must reject save, got count=%d status=%q", savedCfgCount.Load(), st.FeedbackText.Get())
	}

	// Valid numeric + unsaved API key draft -> clicking Save Settings auto-saves the API key too (Audit P0-5)!
	st.ToggleMaxSecs.Set("45")
	st.KeyDraft.Set("sk-autosaved-key")
	if err := tt.Click(copyFor(LangEN).SettingsSaveBtn); err != nil {
		t.Fatalf("click Save Settings second time: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		keyMu.Lock()
		gotKey := savedKey
		keyMu.Unlock()
		if savedCfgCount.Load() == 1 && gotKey != "" && !st.Saving.Get() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	keyMu.Lock()
	gotKey := savedKey
	keyMu.Unlock()
	if savedCfgCount.Load() != 1 || gotKey != string(config.SecretKeyQwenAPIKey)+":sk-autosaved-key" || st.KeyDraft.Get() != "" {
		t.Fatalf("expected auto-saved key + cleared draft + saved config, got cfgCount=%d key=%q draft=%q",
			savedCfgCount.Load(), gotKey, st.KeyDraft.Get())
	}
}

func TestFormatExecEnableErrorAndRelaunchArgs(t *testing.T) {
	if msg := formatExecEnableError(LangZH, errors.New("broker: macos_input_monitoring_required")); !strings.Contains(msg, "输入监控") {
		t.Fatalf("expected Chinese Input Monitoring hint, got %q", msg)
	}
	if msg := formatExecEnableError(LangEN, errors.New("broker: macos_accessibility_required")); !strings.Contains(msg, "Accessibility") {
		t.Fatalf("expected English Accessibility hint, got %q", msg)
	}
	if msg := formatExecEnableError(LangEN, errors.New("broker: store_locked")); !strings.Contains(msg, "lock") {
		t.Fatalf("expected store lock hint, got %q", msg)
	}

	app := &DesktopApp{
		opts: DesktopAppOptions{
			Lang:                      LangEN,
			LangExplicit:              true,
			ConfigPath:                "/tmp/c.json",
			ProviderOverride:          "qwen",
			SandboxID:                 "mock_form",
			EnableSelfPollutionMarker: true,
			LauncherTicketPath:        "/tmp/secret.ticket",
			LauncherTicketPointer:     "/tmp/secret.ptr",
		},
	}
	args := app.relaunchArgs()
	joined := strings.Join(args, " ")
	for _, mustContain := range []string{"-after-tcc-restart", "-lang en", "-config /tmp/c.json", "-provider qwen", "-sandbox mock_form"} {
		if !strings.Contains(joined, mustContain) {
			t.Fatalf("relaunchArgs missing %q: %v", mustContain, args)
		}
	}
	for _, mustForbid := range []string{"ticket", "self-pollution-marker"} {
		if strings.Contains(joined, mustForbid) {
			t.Fatalf("relaunchArgs must NOT carry %q: %v", mustForbid, args)
		}
	}
}

func TestReplayIdleSkipsSpuriousExclusionBanner(t *testing.T) {
	store := NewReplayStore()
	store.Load("t1", "Idle Replay", []ReplayStep{{Seq: 1, ActionID: "a1", ActionKind: "annotate", Summary: "ok"}})
	st := NewReplayUIState(mygoui.NewSignal(LangZH), store)
	st.IsSharingActive = func() bool { return false }
	st.ExclusionVerifier = func() bool { return false }
	suspendCalled := false
	st.OnSuspendSharing = func(string) bool { suspendCalled = true; return true }

	if !st.RefreshFromStore() {
		t.Fatal("idle Replay without live sharing must succeed cleanly")
	}
	if suspendCalled || st.ExclusionBanner.Get() != "" {
		t.Fatalf("idle Replay must not call OnSuspendSharing or emit warning banner: suspend=%v banner=%q", suspendCalled, st.ExclusionBanner.Get())
	}

	// Codex P1-1: While SessionCore is transitioning (StartLiveSession in flight), IsLiveSharingActive
	// MUST report true and SuspendSharingForReplay MUST return false so Replay fails closed!
	core := NewSessionCore(SessionCoreOptions{HostOS: "darwin"})
	defer core.Close()
	core.opMu.Lock()
	core.transitioning = true
	core.opMu.Unlock()
	if !core.IsLiveSharingActive() {
		t.Fatal("IsLiveSharingActive must report true while StartLiveSession/reauth transition is in flight")
	}
	if core.SuspendSharingForReplay("test during transition") {
		t.Fatal("SuspendSharingForReplay must fail-closed (false) while transition is in flight")
	}
	core.opMu.Lock()
	core.transitioning = false
	core.opMu.Unlock()
}

type blockingStartMic struct {
	startedCh chan struct{}
	releaseCh chan struct{}
	aborted   atomic.Int32
}

func (m *blockingStartMic) Start(string, uint64) error {
	close(m.startedCh)
	<-m.releaseCh
	return nil
}
func (m *blockingStartMic) StopAndCommit() ([]tutor.AudioFrame, error) { return nil, nil }
func (m *blockingStartMic) Abort()                                     { m.aborted.Add(1) }
func (m *blockingStartMic) Close() error                               { return nil }

func TestBeginPTTAbortedDuringMicStartNeverPublishesListening(t *testing.T) {
	tmp := t.TempDir()
	cfgStore, _ := config.NewStore(filepath.Join(tmp, "config.json"))
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderMock
	cfg.Share = config.NormalizeShareSelection([]string{"disp-1"})
	cfg.Audio.MicEnabled = true
	_ = cfgStore.Save(cfg)

	mic := &blockingStartMic{
		startedCh: make(chan struct{}),
		releaseCh: make(chan struct{}),
	}
	var pttPublishedTrue atomic.Int32
	core := NewSessionCore(SessionCoreOptions{
		ConfigStore: cfgStore,
		Observer:    &fakeHealthyObserver{},
		Mic:         mic,
		Permissions: fakeGrantedPerms{},
		HostOS:      "darwin",
		Callbacks: SessionCoreCallbacks{
			OnPTTChanged: func(active bool, _ PTTSource) {
				if active {
					pttPublishedTrue.Add(1)
				}
			},
		},
	})
	defer core.Close()

	core.HandleDisplaysChanged([]tutor.OverlayGeometry{
		{DisplayID: "disp-1", LogicalSize: domain.Size{Width: 1920, Height: 1080}},
	})
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession: %v", err)
	}

	errCh := make(chan error, 1)
	go func() {
		_, err := core.BeginPTT(PTTSourceLiveBar)
		errCh <- err
	}()
	<-mic.startedCh
	// StopSession fires while audio hardware is still opening!
	core.StopSession(control.StopSourceLiveBarButton, "stop during mic start")
	close(mic.releaseCh)

	err := <-errCh
	if !errors.Is(err, ErrPTTBlockedSafety) {
		t.Fatalf("expected ErrPTTBlockedSafety when lease revoked during mic.Start, got %v", err)
	}
	if pttPublishedTrue.Load() != 0 {
		t.Fatalf("BeginPTT must NEVER publish OnPTTChanged(true) after concurrent StopSession, got %d", pttPublishedTrue.Load())
	}
	if mic.aborted.Load() < 2 {
		t.Fatalf("expected hardware Abort both on StopSession and post-Start recheck, got %d", mic.aborted.Load())
	}
}

func TestGlacierControlCenterTabsThemeAndPersistence(t *testing.T) {
	dir := t.TempDir()
	cfgStore, err := config.NewStore(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	core := NewSessionCore(SessionCoreOptions{
		ConfigStore: cfgStore,
		Permissions: fakeGrantedPerms{},
		HostOS:      "darwin",
	})
	defer core.Close()

	// Default Glacier theme must be light.
	if got := NormalizeThemeMode(core.Config().UI.Theme); got != ThemeLight {
		t.Fatalf("expected default Glacier theme light, got %q", got)
	}
	// Persist dark & system cleanly via SaveTheme without disrupting config.
	if err := core.SaveTheme("dark"); err != nil {
		t.Fatalf("SaveTheme(dark): %v", err)
	}
	reloaded, err := cfgStore.Load()
	if err != nil || reloaded.Config.UI.Theme != "dark" {
		t.Fatalf("expected persisted theme dark, got %q (err=%v)", reloaded.Config.UI.Theme, err)
	}
	if err := core.SaveTheme("system"); err != nil {
		t.Fatalf("SaveTheme(system): %v", err)
	}
	if got := core.Config().UI.Theme; got != "system" {
		t.Fatalf("expected theme system, got %q", got)
	}

	// Verify Control Center renders all 6 tabs cleanly and Theme selection propagates.
	st := NewSettingsState(mygoui.NewSignal(LangZH), core.Config(), false, []DisplayChoice{
		{ID: "disp-primary", Label: "Built-in Retina 2560x1600 (Primary)", Primary: true},
		{ID: "disp-ext", Label: "External 4K 3840x2160", Primary: false},
	})
	var themeEvents []ThemeMode
	st.OnThemeChange = func(m ThemeMode) { themeEvents = append(themeEvents, m) }

	tt := mygoui.NewTester(func() { RenderSettings(st) }, 920, 640)
	defer tt.Close()

	c := copyFor(LangZH)
	for _, navLabel := range []string{
		c.NavGeneral,
		c.NavModels,
		c.NavScreenPerms,
		c.NavVoice,
		c.NavPrivacyBudget,
		c.NavPracticeReplay,
		c.NavGeneral,
	} {
		if err := tt.Click(navLabel); err != nil {
			t.Fatalf("click Control Center tab %q: %v", navLabel, err)
		}
		tt.Frame()
	}
	if err := tt.Click(c.ThemeDarkLabel); err != nil {
		t.Fatalf("click Dark theme segment: %v", err)
	}
	tt.Frame()
	if st.Theme.Get() != ThemeDark || len(themeEvents) != 1 || themeEvents[0] != ThemeDark {
		t.Fatalf("expected ThemeDark selected and callback fired, got theme=%s events=%v", st.Theme.Get(), themeEvents)
	}
	built, err := st.BuildConfig()
	if err != nil || built.UI.Theme != "dark" {
		t.Fatalf("BuildConfig must carry UI.Theme=dark, got %q (err=%v)", built.UI.Theme, err)
	}

	// Display meta formatter must cleanly extract resolution and NEVER leak raw internal IDs.
	n1, m1 := splitDisplayMeta(DisplayChoice{ID: "disp-primary", Label: "Built-in Retina 2560x1600 (Primary)", Primary: true}, c)
	if n1 != "Built-in Retina" || m1 != "主显示器 · 2560 × 1600" {
		t.Fatalf("unexpected primary display meta: name=%q meta=%q", n1, m1)
	}
	n2, m2 := splitDisplayMeta(DisplayChoice{ID: "disp-ext", Label: `\\.\DISPLAY2`, Primary: false}, c)
	if n2 != c.DisplayExternalLabel || strings.Contains(m2, "disp-ext") {
		t.Fatalf("unexpected fallback display meta: name=%q meta=%q", n2, m2)
	}

	// Codex P2-1 regression: LiveBar ••• menu DesiredHeight grows cleanly when Active + LauncherConnected.
	lb := NewLiveBarState(LangZH, 1)
	lb.SetPhase(control.SessionPhaseStopped)
	lb.MenuOpen.Set(true)
	hBase := lb.DesiredHeight()
	lb.SetPhase(control.SessionPhaseActive)
	lb.LauncherConnected.Set(true)
	hFull := lb.DesiredHeight()
	if hFull <= hBase+60 {
		t.Fatalf("expected LauncherConnected + Active menu DesiredHeight to expand cleanly, base=%d full=%d", hBase, hFull)
	}
}
