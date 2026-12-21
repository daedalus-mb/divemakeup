package ui

import (
	"context"
	"crypto/sha256"
	"errors"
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
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/privacy"
)

type v0711DisconnectableProvider struct {
	mu        sync.Mutex
	closed    bool
	sessionID string
	ch        chan realtime.Event
	turnCh    chan struct{}
	capVal    realtime.ProviderCapabilities
	name      string
	secrets   config.SecretReader
	gotKey    string
	onStart   func()
}

func newV0711DisconnectableProvider(name string, capVal realtime.ProviderCapabilities, secrets config.SecretReader) *v0711DisconnectableProvider {
	return &v0711DisconnectableProvider{
		name:    name,
		capVal:  capVal,
		secrets: secrets,
		ch:      make(chan realtime.Event, 16),
		turnCh:  make(chan struct{}, 4),
	}
}

func (p *v0711DisconnectableProvider) Name() string                                { return p.name }
func (p *v0711DisconnectableProvider) Capabilities() realtime.ProviderCapabilities { return p.capVal }
func (p *v0711DisconnectableProvider) Events() <-chan realtime.Event               { return p.ch }
func (p *v0711DisconnectableProvider) Connect(_ context.Context, pol config.SessionPolicy) error {
	if p.secrets != nil {
		if sk := pol.SecretKey(); sk != "" {
			if b, err := p.secrets.Get(sk); err == nil {
				p.mu.Lock()
				p.gotKey = string(b)
				p.mu.Unlock()
				config.ZeroBytes(b)
			}
		}
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return context.Canceled
	}
	p.sessionID = pol.SessionID()
	p.ch <- realtime.Event{Kind: realtime.EventSessionReady, SessionID: pol.SessionID(), Epoch: pol.Epoch()}
	onStart := p.onStart
	p.mu.Unlock()
	if onStart != nil {
		onStart()
	}
	return nil
}
func (p *v0711DisconnectableProvider) SubmitTurn(_ context.Context, _ realtime.TurnInput) error {
	select {
	case p.turnCh <- struct{}{}:
	default:
	}
	return nil
}
func (p *v0711DisconnectableProvider) CancelTurn(_ context.Context, _, _ uint64) error {
	return nil
}
func (p *v0711DisconnectableProvider) Interrupt(_ context.Context, _ uint64, _ string) error {
	return nil
}
func (p *v0711DisconnectableProvider) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.closed = true
		close(p.ch)
	}
	return nil
}

func (p *v0711DisconnectableProvider) emitDisconnect(ep uint64, reason string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.ch <- realtime.Event{Kind: realtime.EventDisconnected, SessionID: p.sessionID, Epoch: ep, ReasonCode: reason}
	}
}

func (p *v0711DisconnectableProvider) readGotKey() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.gotKey
}

func TestV0711_CompactLiveBarExecModeIdleKeepsMic(t *testing.T) {
	lb := NewCompactLiveBarState(LangZH, 1)
	lb.ExecMode.Set(true)
	lb.SetPhase(control.SessionPhaseActive)

	tt := mygoui.NewTester(func() { RenderLiveBar(lb) }, 340, 44)
	defer tt.Close()
	tt.Frame()

	if _, ok := tt.Find(copyFor(LangZH).PTTIdle); !ok {
		t.Fatalf("expected blue mic button visible while ExecMode=true and SessionPhaseActive idle; access=%+v", tt.AccessAll())
	}
	if _, ok := tt.Find(copyFor(LangZH).Stop); ok {
		t.Fatalf("did not expect Stop button when ExecMode=true is idle; access=%+v", tt.AccessAll())
	}

	// Only active task/busy/speaking/transcribing switches the button to Stop ■.
	lb.VoiceTranscribing.Set(true)
	tt.Frame()
	if !tt.HasText(v0711Label(LangZH, "voice_transcribing")) {
		t.Fatalf("expected transcribing label %q; texts=%v", v0711Label(LangZH, "voice_transcribing"), tt.Texts())
	}
	if _, ok := tt.Find(copyFor(LangZH).Stop); !ok {
		t.Fatalf("expected Stop button while VoiceTranscribing=true; access=%+v", tt.AccessAll())
	}
}

func TestV0711_LiveBarHybridTapLatchAndHoldToTalkAndBlurSurvival(t *testing.T) {
	lb := NewCompactLiveBarState(LangZH, 1)
	lb.ExecMode.Set(true)
	lb.SetPhase(control.SessionPhaseActive)

	var pttEvents []bool
	var latchCalls, stopCalls, abortCalls int
	lb.OnTogglePTT = func(listening bool) { pttEvents = append(pttEvents, listening) }
	lb.OnLatchPTT = func() { latchCalls++ }
	lb.OnStop = func() { stopCalls++ }
	lb.OnAbortPTT = func() { abortCalls++ }

	tt := mygoui.NewTester(func() { RenderLiveBar(lb) }, 340, 44)
	defer tt.Close()
	tt.Frame()

	micRect, ok := tt.Find(copyFor(LangZH).PTTIdle)
	if !ok {
		t.Fatalf("expected idle mic button; access=%+v", tt.AccessAll())
	}

	// 1. Short tap (<300ms): latches into continuous listening instead of cancelling on release.
	tt.Press(micRect.Center(), 0)
	tt.Release(micRect.Center())
	tt.Frame()
	if !lb.Listening.Get() || latchCalls != 1 || len(pttEvents) != 1 || !pttEvents[0] {
		t.Fatalf("expected short tap to latch listening: listening=%v latch=%d ptt=%v", lb.Listening.Get(), latchCalls, pttEvents)
	}

	// Second click on active voice button commits via OnTogglePTT(false) — NEVER OnStop/OnAbortPTT.
	sendRect, ok := tt.Find(v0711Label(LangZH, "voice_tap_to_send"))
	if !ok {
		t.Fatalf("expected tap-to-send label while listening; access=%+v", tt.AccessAll())
	}
	if sendRect != micRect {
		t.Fatalf("action button moved: mic=%+v send=%+v", micRect, sendRect)
	}
	tt.Press(sendRect.Center(), 0)
	tt.Release(sendRect.Center())
	tt.Frame()
	if lb.Listening.Get() || stopCalls != 0 || abortCalls != 0 || len(pttEvents) != 2 || pttEvents[1] {
		t.Fatalf("expected second tap to commit cleanly: listening=%v stop=%d abort=%d ptt=%v", lb.Listening.Get(), stopCalls, abortCalls, pttEvents)
	}

	// 2. Tap release while VoiceConnecting=true still latches and pressing active while connecting aborts (no OnStop).
	lb.VoiceConnecting.Set(true)
	lb.OnTogglePTT = func(listening bool) { pttEvents = append(pttEvents, listening) }
	tt.Frame()
	if !tt.HasText(v0711Label(LangZH, "voice_preparing")) {
		t.Fatalf("expected preparing text; texts=%v", tt.Texts())
	}
	cancelRect, ok := tt.Find(v0711Label(LangZH, "voice_tap_to_send"))
	if !ok {
		t.Fatalf("expected active button while VoiceConnecting=true; access=%+v", tt.AccessAll())
	}
	tt.Press(cancelRect.Center(), 0)
	tt.Release(cancelRect.Center())
	tt.Frame()
	if abortCalls != 1 || stopCalls != 0 || lb.VoiceConnecting.Get() {
		t.Fatalf("expected abort without OnStop while VoiceConnecting: abort=%d stop=%d connecting=%v", abortCalls, stopCalls, lb.VoiceConnecting.Get())
	}

	// 3. Long hold (>=300ms after mic ready) commits immediately on PointerRelease.
	pttEvents = nil
	latchCalls = 0
	tt.Press(micRect.Center(), 0)
	time.Sleep(330 * time.Millisecond)
	tt.Release(micRect.Center())
	tt.Frame()
	if lb.Listening.Get() || latchCalls != 0 || len(pttEvents) != 2 || !pttEvents[0] || pttEvents[1] {
		t.Fatalf("expected >=300ms hold to commit on release: listening=%v latch=%d ptt=%v", lb.Listening.Get(), latchCalls, pttEvents)
	}

	// 4. Latched LiveBar PTT survives handleLiveBarBlur(false) and respects silence VAD + watchdog.
	core, app, appLB := newV073TestEnv(t, config.ProviderMock, &fakeHealthyObserver{}, nil, nil, SessionCoreCallbacks{})
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession: %v", err)
	}
	tok, err := core.BeginPTT(PTTSourceLiveBar)
	if err != nil {
		t.Fatalf("BeginPTT(LiveBar): %v", err)
	}
	app.pttStateMu.Lock()
	app.liveBarToken = tok
	app.pttStateMu.Unlock()
	appLB.Listening.Set(true)
	app.handleLiveBarLatchPTT()
	if !app.isLiveBarLatched() {
		t.Fatal("expected handleLiveBarLatchPTT to mark liveBarLatched=true")
	}
	app.handleLiveBarBlur(false)
	if lease := core.PTTLeaseSnapshot(); !lease.Active || lease.Source != PTTSourceLiveBar || lease.Token != tok {
		t.Fatalf("latched LiveBar lease must survive blur, got %+v", lease)
	}
	if !appLB.Listening.Get() {
		t.Fatal("expected Listening to stay true across blur while latched")
	}
	// Verify watchdog was armed for latched PTTSourceLiveBar.
	core.pttMu.Lock()
	armed := core.pttLease.watchdogArmed && core.pttWatchdog != nil
	core.pttMu.Unlock()
	if !armed {
		t.Fatal("expected abort-only watchdog armed for latched PTTSourceLiveBar")
	}
}

func TestV0711_ThreeStageVoiceStatusOnLiveBarAndQuickInput(t *testing.T) {
	lb := NewCompactLiveBarState(LangZH, 1)
	lb.ExecMode.Set(true)
	ttLB := mygoui.NewTester(func() { RenderLiveBar(lb) }, 340, 44)
	defer ttLB.Close()

	// Stage 1: VoiceConnecting (no live waveform text yet, shows preparing).
	lb.VoiceConnecting.Set(true)
	lb.Listening.Set(true)
	ttLB.Frame()
	if !ttLB.HasText(v0711Label(LangZH, "voice_preparing")) {
		t.Fatalf("LiveBar stage 1 missing preparing text; texts=%v", ttLB.Texts())
	}
	if lb.currentOrbState() != OrbListening {
		t.Fatalf("LiveBar stage 1 orb = %v, want OrbListening", lb.currentOrbState())
	}

	// Stage 2: Listening (hardware ready).
	lb.VoiceConnecting.Set(false)
	ttLB.Frame()
	if !ttLB.HasText(copyFor(LangZH).PTTListening) {
		t.Fatalf("LiveBar stage 2 missing listening text; texts=%v", ttLB.Texts())
	}

	// Stage 3: VoiceTranscribing.
	lb.Listening.Set(false)
	lb.VoiceTranscribing.Set(true)
	ttLB.Frame()
	if !ttLB.HasText(v0711Label(LangZH, "voice_transcribing")) {
		t.Fatalf("LiveBar stage 3 missing transcribing text; texts=%v", ttLB.Texts())
	}
	if lb.currentOrbState() != OrbThinking {
		t.Fatalf("LiveBar stage 3 orb = %v, want OrbThinking", lb.currentOrbState())
	}

	// QuickInput mirrors connecting & transcribing placeholders cleanly.
	qi := NewQuickInputState(LangZH)
	qi.OnToggleMic = func() {}
	ttQI := mygoui.NewTester(func() { RenderQuickInput(qi) }, 404, 120)
	defer ttQI.Close()

	qi.VoiceConnecting.Set(true)
	ttQI.Frame()
	if _, ok := ttQI.Find(v0711Label(LangZH, "voice_preparing")); !ok {
		t.Fatalf("QuickInput stage 1 missing preparing placeholder; access=%+v", ttQI.AccessAll())
	}
	qi.VoiceConnecting.Set(false)
	qi.VoiceTranscribing.Set(true)
	ttQI.Frame()
	if _, ok := ttQI.Find(v0711Label(LangZH, "voice_transcribing")); !ok {
		t.Fatalf("QuickInput stage 3 missing transcribing placeholder; access=%+v", ttQI.AccessAll())
	}
}

func TestV0711_IdleAndActiveDisconnectCleanupAndReconnect(t *testing.T) {
	var provMu sync.Mutex
	var provs []*v0711DisconnectableProvider
	var issueMu sync.Mutex
	var issues []control.Issue

	secrets := newFakeSecretStore()
	if err := secrets.Set(config.SecretKeyQwenAPIKey, []byte("sk-qwen-v0711")); err != nil {
		t.Fatal(err)
	}
	buildProv := func(pol config.SessionPolicy, sr config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
		p := newV0711DisconnectableProvider(string(config.ProviderQwen), realtime.ProviderCapabilities{
			SupportsOnDemandTurnImage: true,
			SupportsTextTurn:          true,
			UserTranscriptCap:         realtime.UserTranscriptBatchFinal,
		}, sr)
		provMu.Lock()
		provs = append(provs, p)
		provMu.Unlock()
		return p, nil
	}

	core, app, lb := newV073TestEnv(t, config.ProviderQwen, &fakeDetailedObserver{exclusion: privacy.ExclusionVerified, dispRev: 1}, secrets, buildProv, SessionCoreCallbacks{
		OnIssue: func(iss control.Issue) {
			issueMu.Lock()
			issues = append(issues, iss)
			issueMu.Unlock()
		},
	})

	// 1. Pure idle disconnect: clears dead engine, NO IssueNetworkDisconnected, auto-reconnects on next PTT!
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession #1: %v", err)
	}
	if !core.HasActiveSession() || !core.IsBatchFinalUserTranscriptSession() {
		t.Fatal("expected active batch-final session after start")
	}
	provMu.Lock()
	p1 := provs[0]
	provMu.Unlock()
	p1.emitDisconnect(core.epochs.Current(), "idle_timeout")

	waitForCondition(t, 2*time.Second, "idle disconnect clears activeEngine", func() bool {
		return !core.HasActiveSession() && !core.IsBatchFinalUserTranscriptSession()
	})
	if _, ok := core.ActivePolicy(); ok {
		t.Fatal("expected ActivePolicy() == false after idle disconnect")
	}
	issueMu.Lock()
	for _, iss := range issues {
		if iss.Code == control.IssueNetworkDisconnected {
			issueMu.Unlock()
			t.Fatalf("idle disconnect must NOT emit IssueNetworkDisconnected, got %+v", issues)
		}
	}
	issueMu.Unlock()

	// Next LiveBar PTT click transparently auto-reconnects a fresh provider #2!
	lb.Listening.Set(true)
	lb.OnTogglePTT(true)
	waitForCondition(t, 2*time.Second, "transparent auto-reconnect after idle disconnect", func() bool {
		provMu.Lock()
		n := len(provs)
		provMu.Unlock()
		return n >= 2 && core.HasActiveSession() && core.PTTLeaseSnapshot().Active
	})
	lb.OnTogglePTT(false)
	waitForCondition(t, 2*time.Second, "PTT lease released after reconnect", func() bool {
		return !core.PTTLeaseSnapshot().Active
	})

	// 2. Active mid-turn disconnect: emits IssueNetworkDisconnected AND clears dead engine so retry works.
	provMu.Lock()
	p2 := provs[1]
	provMu.Unlock()
	if _, err := app.SubmitActivePrompt(context.Background(), "hello"); err != nil {
		t.Fatalf("SubmitActivePrompt: %v", err)
	}
	select {
	case <-p2.turnCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for provider turn start")
	}
	p2.emitDisconnect(core.epochs.Current(), "conn_reset")
	waitForCondition(t, 2*time.Second, "active disconnect clears engine and emits IssueNetworkDisconnected", func() bool {
		if core.HasActiveSession() {
			return false
		}
		issueMu.Lock()
		defer issueMu.Unlock()
		for _, iss := range issues {
			if iss.Code == control.IssueNetworkDisconnected {
				return true
			}
		}
		return false
	})
}

func TestV0711_SameVendorFallbackSecretInStartAndProbe(t *testing.T) {
	var seenKeys []string
	var mu sync.Mutex
	secrets := newFakeSecretStore()
	// Save DashScope key ONLY in SecretKeyCustomAPIKey (no SecretKeyQwenAPIKey!).
	if err := secrets.Set(config.SecretKeyCustomAPIKey, []byte("sk-dashscope-shared-v0711")); err != nil {
		t.Fatal(err)
	}
	buildProv := func(pol config.SessionPolicy, sr config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
		p := newV0711DisconnectableProvider(string(config.ProviderQwen), realtime.ProviderCapabilities{}, sr)
		p.onStart = func() {
			mu.Lock()
			seenKeys = append(seenKeys, p.readGotKey())
			mu.Unlock()
		}
		return p, nil
	}
	core, _, _ := newV073TestEnv(t, config.ProviderQwen, &fakeHealthyObserver{}, secrets, buildProv, SessionCoreCallbacks{})
	cfg := core.Config()
	cfg.Provider.Active = config.ProviderQwen
	cfg.Provider.CustomBaseURL = "https://dashscope.aliyuncs.com/compatible-mode/v1"
	if _, _, err := core.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	if ok, err := core.HasPrimaryAPIKey(cfg.Provider); err != nil || !ok {
		t.Fatalf("expected HasPrimaryAPIKey true via same-vendor fallback, got ok=%v err=%v", ok, err)
	}
	if _, err := core.TestProviderConnection(context.Background(), cfg, nil); err != nil {
		t.Fatalf("TestProviderConnection via same-vendor fallback failed: %v", err)
	}
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession via same-vendor fallback failed: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seenKeys) < 2 || seenKeys[0] != "sk-dashscope-shared-v0711" || seenKeys[1] != "sk-dashscope-shared-v0711" {
		t.Fatalf("expected probe & start to read same-vendor fallback key, got %d captures", len(seenKeys))
	}
}

func TestV0711_RetrySyncsUnsavedSettingsDraftAndProbeReminder(t *testing.T) {
	secrets := newFakeSecretStore()
	core, app, _ := newV073TestEnv(t, config.ProviderMock, &fakeHealthyObserver{}, secrets, func(pol config.SessionPolicy, _ config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
		return &namedMockProvider{
			Provider: mockprov.NewProvider(mockprov.Options{}),
			name:     string(pol.Provider()),
		}, nil
	}, SessionCoreCallbacks{})

	qwenCfg := core.Config()
	qwenCfg.Provider.Active = config.ProviderQwen
	if missing := MissingThirdPartyAIConsents(qwenCfg); len(missing) > 0 {
		if err := core.GrantThirdPartyAIConsents(RequiredConsentTokensForProviders(missing)); err != nil {
			t.Fatalf("GrantThirdPartyAIConsents(qwen): %v", err)
		}
	}
	st := NewSettingsState(mygoui.NewSignal(LangZH), core.Config(), false, nil)
	var settingsCtx *mygoui.Context
	st.OnContext = func(ctx *mygoui.Context) {
		settingsCtx = ctx
	}
	st.OnSaveConfig = func(cfg config.Config) error {
		_, _, err := core.SaveConfig(cfg)
		return err
	}
	st.OnSaveKey = func(key config.SecretKey, raw []byte) error {
		return core.SaveAPIKey(key, raw)
	}
	st.OnTestConnection = func(_ config.Config, _ []byte) (time.Duration, error) {
		return 42 * time.Millisecond, nil
	}
	app.Settings = st
	app.settingsVisible.Store(true)

	// Mount Settings first (just like an open Control Center window), then make unsaved edits.
	tt := mygoui.NewTester(func() { RenderSettings(st) }, 960, 720)
	defer tt.Close()
	tt.Frame()
	if settingsCtx == nil {
		t.Fatal("expected RenderSettings to invoke OnContext")
	}
	app.Dispatcher.RegisterContext(WindowRoleSettings, settingsCtx)
	defer app.Dispatcher.UnregisterContext(WindowRoleSettings)

	// Switch provider first (flushing ui.Watch), then type unsaved API key draft without clicking Save Changes.
	st.Provider.Set(string(config.ProviderQwen))
	st.QwenModel.Set("qwen3-omni-flash-realtime")
	tt.Frame()
	st.KeyDraft.Set("sk-unsaved-draft-v0711")
	tt.Frame()
	if !st.hasUnsavedPrimaryDraftChanges() {
		t.Fatal("expected hasUnsavedPrimaryDraftChanges() == true")
	}

	// Drive runPrimaryConnectionProbe directly via the rendered Settings context.
	runPrimaryConnectionProbe(settingsCtx, st, copyFor(LangZH))
	waitForCondition(t, 2*time.Second, "probe result with unsaved hint", func() bool {
		tt.Frame()
		return strings.Contains(st.ConnResultText.Get(), v0711Label(LangZH, "settings_probe_unsaved_hint"))
	})

	// Drive retryLiveSessionWithDraftSync off the UI thread while pumping WindowRoleSettings frames.
	done := make(chan error, 1)
	go func() {
		done <- app.retryLiveSessionWithDraftSync(context.Background(), nil)
	}()
	waitForCondition(t, 2*time.Second, "retry saves draft and starts Qwen session", func() bool {
		tt.Frame()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("retryLiveSessionWithDraftSync failed: %v", err)
			}
			return true
		default:
			return false
		}
	})
	if core.Config().Provider.Active != config.ProviderQwen {
		t.Fatalf("expected saved config ProviderQwen after retry, got %q", core.Config().Provider.Active)
	}
	if ok, err := core.HasAPIKey(config.SecretKeyQwenAPIKey); err != nil || !ok {
		t.Fatalf("expected unsaved key draft persisted before StartLiveSession, ok=%v err=%v", ok, err)
	}
	if !core.HasActiveSession() {
		t.Fatal("expected live session active after retry")
	}
	if st.HasUnsavedKeyDrafts() {
		t.Fatal("expected key draft cleared after retry commit")
	}
}

func TestV0711_SelfCheckLockdownModeAll8Locales(t *testing.T) {
	for _, lang := range all8GateLangs {
		rep := RunSelfCheck5(context.Background(), SelfCheckDeps{
			Lang: lang,
			Perms: control.PermissionSnapshot{
				ScreenRecording: "granted",
				Microphone:      "granted",
			},
			DisplaysFn: func(_ context.Context) ([]domain.DisplayInfo, error) {
				return []domain.DisplayInfo{{ID: "d1", IsPrimary: true, LogicalBounds: domain.Rect{Width: 1280, Height: 720}}}, nil
			},
			ActiveWindowFn: func(_ context.Context) (domain.WindowIdentity, error) {
				return domain.WindowIdentity{AppID: "com.apple.Safari", PID: 42, Integrity: domain.IntegrityMedium}, nil
			},
			ExecModeActive:      true,
			MonitorHealthy:      true,
			LockdownModeEnabled: true,
			VoiceEnabled:        true,
			NativeAudioMode:     true,
		})
		if len(rep.Rows) != 5 {
			t.Fatalf("%s: expected 5 rows, got %d", lang, len(rep.Rows))
		}
		winRow := rep.Rows[2]
		wantSuffix := v0711Label(lang, "selfcheck_lockdown_suffix")
		if !strings.Contains(winRow.Detail, wantSuffix) {
			t.Fatalf("%s: row 3 detail %q missing lockdown suffix %q", lang, winRow.Detail, wantSuffix)
		}
		if winRow.Status != SelfCheckWarn {
			t.Fatalf("%s: row 3 status = %q, want warn when ExecModeActive+LockdownModeEnabled", lang, winRow.Status)
		}
		if rep.AllOK {
			t.Fatalf("%s: expected AllOK=false when lockdown warns in ExecMode", lang)
		}
	}
}

func TestV0711_VoiceConnectingProjectionAndScopedOnIssue(t *testing.T) {
	app := NewDesktopAppWithOptions(DesktopAppOptions{
		Lang:      LangZH,
		SmokeExit: true,
	})
	defer app.Close()
	lb := app.LiveBar
	var lbCtx, qiCtx *mygoui.Context
	ttLB := mygoui.NewTester(func() {
		lbCtx = mygoui.Current()
		RenderLiveBar(lb)
	}, 340, 44)
	defer ttLB.Close()
	ttQI := mygoui.NewTester(func() {
		qiCtx = mygoui.Current()
		RenderQuickInput(app.QuickInput)
	}, 404, 120)
	defer ttQI.Close()
	ttLB.Frame()
	ttQI.Frame()
	if lbCtx == nil || qiCtx == nil {
		t.Fatal("expected LiveBar and QuickInput UI contexts")
	}
	app.Dispatcher.RegisterContext(WindowRoleLiveBar, lbCtx)
	app.Dispatcher.RegisterContext(WindowRoleQuickInput, qiCtx)
	defer app.Dispatcher.UnregisterContext(WindowRoleLiveBar)
	defer app.Dispatcher.UnregisterContext(WindowRoleQuickInput)

	pumpAll := func() {
		ttLB.Frame()
		ttQI.Frame()
	}

	// 1. Stale false updates must never clear VoiceConnecting while liveBarOpening is true.
	app.pttStateMu.Lock()
	app.liveBarOpening = true
	app.pttStateMu.Unlock()
	app.setVoiceConnecting(PTTSourceLiveBar, true)
	app.setVoiceConnecting(PTTSourceLiveBar, false)
	pumpAll()
	if !lb.VoiceConnecting.Get() {
		t.Fatal("stale setVoiceConnecting(LiveBar, false) clobbered active liveBarOpening=true")
	}

	// 2. toggleOpening drives BOTH LiveBar and QuickInput VoiceConnecting.
	app.pttStateMu.Lock()
	app.liveBarOpening = false
	app.quickInputOpening = false
	app.toggleOpening = true
	app.pttStateMu.Unlock()
	app.setVoiceConnecting(PTTSourceAny, false)
	pumpAll()
	if !lb.VoiceConnecting.Get() || !app.QuickInput.VoiceConnecting.Get() {
		t.Fatalf("expected both LiveBar and QuickInput VoiceConnecting=true while toggleOpening=true, got lb=%v qi=%v", lb.VoiceConnecting.Get(), app.QuickInput.VoiceConnecting.Get())
	}

	// 3. quickInputOpening keeps QuickInput.VoiceConnecting=true while LiveBar clears.
	app.pttStateMu.Lock()
	app.toggleOpening = false
	app.quickInputOpening = true
	app.pttStateMu.Unlock()
	app.setVoiceConnecting(PTTSourceAny, false)
	pumpAll()
	if lb.VoiceConnecting.Get() || !app.QuickInput.VoiceConnecting.Get() {
		t.Fatalf("expected lb=false qi=true while quickInputOpening=true, got lb=%v qi=%v", lb.VoiceConnecting.Get(), app.QuickInput.VoiceConnecting.Get())
	}

	// 4. OnIssue with Warning severity while turnBusy=true & liveBarOpening=true preserves BOTH VoiceConnecting and VoiceTranscribing.
	app.pttStateMu.Lock()
	app.quickInputOpening = false
	app.liveBarOpening = true
	app.pttStateMu.Unlock()
	app.turnBusy.Store(true)
	lb.VoiceConnecting.Set(true)
	lb.VoiceTranscribing.Set(true)
	app.QuickInput.VoiceTranscribing.Set(true)
	pumpAll()
	app.Core.cb.OnIssue(control.NewIssue(control.IssueExclusionDegraded))
	pumpAll()
	if !lb.VoiceConnecting.Get() || !lb.VoiceTranscribing.Get() || !app.QuickInput.VoiceTranscribing.Get() {
		t.Fatalf("non-fatal warning issue cleared active voice state: lbConn=%v lbTrans=%v qiTrans=%v",
			lb.VoiceConnecting.Get(), lb.VoiceTranscribing.Get(), app.QuickInput.VoiceTranscribing.Get())
	}

	// 5. OnIssue with Error severity clears VoiceTranscribing even when turnBusy=true, while VoiceConnecting stays projected.
	app.Core.cb.OnIssue(control.NewIssue(control.IssueNetworkDisconnected))
	pumpAll()
	if !lb.VoiceConnecting.Get() || lb.VoiceTranscribing.Get() || app.QuickInput.VoiceTranscribing.Get() {
		t.Fatalf("error issue should clear transcribing while keeping projected connecting: lbConn=%v lbTrans=%v qiTrans=%v",
			lb.VoiceConnecting.Get(), lb.VoiceTranscribing.Get(), app.QuickInput.VoiceTranscribing.Get())
	}

	// 6. OnIssue with Warning severity when turnBusy=false clears VoiceTranscribing and keeps VoiceConnecting projected.
	app.turnBusy.Store(false)
	app.pttStateMu.Lock()
	app.liveBarOpening = false
	app.pttStateMu.Unlock()
	lb.VoiceTranscribing.Set(true)
	app.QuickInput.VoiceTranscribing.Set(true)
	app.Core.cb.OnIssue(control.NewIssue(control.IssueExclusionDegraded))
	pumpAll()
	if lb.VoiceConnecting.Get() || lb.VoiceTranscribing.Get() || app.QuickInput.VoiceTranscribing.Get() {
		t.Fatalf("idle warning issue should clear voice flags when nothing opening/busy: lbConn=%v lbTrans=%v qiTrans=%v",
			lb.VoiceConnecting.Get(), lb.VoiceTranscribing.Get(), app.QuickInput.VoiceTranscribing.Get())
	}
}

func TestV0711_RetryDraftSyncAbortAndNoStaleFallthrough(t *testing.T) {
	secrets := newFakeSecretStore()
	core, app, _ := newV073TestEnv(t, config.ProviderMock, &fakeHealthyObserver{}, secrets, nil, SessionCoreCallbacks{})

	st := NewSettingsState(mygoui.NewSignal(LangZH), core.Config(), false, nil)
	var settingsCtx *mygoui.Context
	st.OnContext = func(ctx *mygoui.Context) { settingsCtx = ctx }
	app.Settings = st
	app.settingsVisible.Store(true)

	tt := mygoui.NewTester(func() { RenderSettings(st) }, 960, 720)
	defer tt.Close()
	tt.Frame()
	app.Dispatcher.RegisterContext(WindowRoleSettings, settingsCtx)
	defer app.Dispatcher.UnregisterContext(WindowRoleSettings)

	st.KeyDraft.Set("sk-unsaved-never-stage")
	tt.Frame()

	// 1. Cancel ctx BEFORE pumping WindowRoleSettings: CAS(0->2) wins, returns ctx.Err(),
	//    never falls through to StartLiveSession, calls focusSettings, and late UI callback is a no-op.
	ctx, cancel := context.WithCancel(context.Background())
	var focusCalls atomic.Int32
	done := make(chan error, 1)
	go func() {
		done <- app.retryLiveSessionWithDraftSync(ctx, func() { focusCalls.Add(1) })
	}()
	// Wait briefly until the UI closure has been queued (before any tt.Frame()).
	time.Sleep(15 * time.Millisecond)
	cancel()
	err := <-done
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if focusCalls.Load() != 1 {
		t.Fatalf("expected focusSettings called once, got %d", focusCalls.Load())
	}
	if core.HasActiveSession() {
		t.Fatal("must NOT fall through to StartLiveSession after caller canceled")
	}
	// Now pump the queued UI closure; it must bail out immediately without setting Saving or clearing drafts.
	tt.Frame()
	if st.Saving.Get() {
		t.Fatal("aborted retry closure must NOT leave Saving=true")
	}
	if st.KeyDraft.Get() != "sk-unsaved-never-stage" {
		t.Fatalf("aborted retry closure mutated KeyDraft: %q", st.KeyDraft.Get())
	}

	// 2. Test cleanupClaimedRetryDraft zeroes staged key bytes and resets Saving if saveGen matches.
	raw := []byte("sk-secret-to-zero")
	dCh := make(chan settingsRetryDraft, 1)
	myGen := st.saveGen.Add(1)
	st.Saving.Set(true)
	dCh <- settingsRetryDraft{
		hasDraft:   true,
		saveGen:    myGen,
		stagedKeys: []stagedKeyEntry{{Key: config.SecretKeyQwenAPIKey, Raw: raw, Digest: sha256.Sum256(raw)}},
	}
	cleanupClaimedRetryDraft(app.Dispatcher, st, dCh)
	for _, b := range raw {
		if b != 0 {
			t.Fatal("cleanupClaimedRetryDraft did not zero staged key bytes")
		}
	}
	tt.Frame()
	if st.Saving.Get() {
		t.Fatal("cleanupClaimedRetryDraft did not reset Saving=false for matching saveGen")
	}

	// 3. ClearDraft resets stuck Saving=true back to false.
	st.Saving.Set(true)
	st.ClearDraft()
	if st.Saving.Get() {
		t.Fatal("ClearDraft must reset stuck Saving=true")
	}
}

func TestV0711_DigestAndGenSafeKeyDraftClearing(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderQwen
	cfg.Share = config.ShareConfig{DefaultShareMode: domain.SharePinnedDisplay, AuthorizedDisplayIDs: []string{}}
	st := NewSettingsState(mygoui.NewSignal(LangZH), cfg, false, nil)

	// 1. applySettingsRetryCommitUI preserves newly edited draft (digest mismatch) and still shows SettingsNoDisplayWarn.
	st.KeyDraft.Set("sk-new-typed-while-saving")
	oldGen := st.saveGen.Add(1)
	oldSync := st.syncGen.Load()
	st.Saving.Set(true)
	oldDigest := sha256.Sum256([]byte("sk-old-staged"))
	applySettingsRetryCommitUI(st, settingsRetryDraft{
		hasDraft: true,
		cfg:      cfg.Clone(),
		saveGen:  oldGen,
		syncGen:  oldSync,
	}, nil, []savedKeyCommit{{Key: config.SecretKeyQwenAPIKey, Digest: oldDigest}}, true, nil)

	if st.KeyDraft.Get() != "sk-new-typed-while-saving" {
		t.Fatalf("digest mismatch draft was wiped: %q", st.KeyDraft.Get())
	}
	if st.Saving.Get() {
		t.Fatal("expected Saving=false after matching saveGen commit")
	}
	if st.FeedbackText.Get() != copyFor(LangZH).SettingsNoDisplayWarn {
		t.Fatalf("expected SettingsNoDisplayWarn feedback, got %q", st.FeedbackText.Get())
	}

	// 2. Mismatched saveGen does NOT clear even a digest-matching draft.
	st.KeyDraft.Set("sk-old-staged")
	st.saveGen.Add(1)
	applySettingsRetryCommitUI(st, settingsRetryDraft{
		hasDraft: true,
		cfg:      cfg.Clone(),
		saveGen:  oldGen,
		syncGen:  oldSync,
	}, nil, []savedKeyCommit{{Key: config.SecretKeyQwenAPIKey, Digest: oldDigest}}, true, nil)
	if st.KeyDraft.Get() != "sk-old-staged" {
		t.Fatalf("stale saveGen wiped draft: %q", st.KeyDraft.Get())
	}

	// 3. Matching saveGen + syncGen + matching digest clears cleanly (including trimmed whitespace).
	st.KeyDraft.Set("  sk-old-staged  ")
	curGen := st.saveGen.Add(1)
	curSync := st.syncGen.Load()
	applySettingsRetryCommitUI(st, settingsRetryDraft{
		hasDraft: true,
		cfg:      cfg.Clone(),
		saveGen:  curGen,
		syncGen:  curSync,
	}, nil, []savedKeyCommit{{Key: config.SecretKeyQwenAPIKey, Digest: oldDigest}}, true, nil)
	if st.KeyDraft.Get() != "" {
		t.Fatalf("matching digest draft should have cleared, got %q", st.KeyDraft.Get())
	}

	// 4. SettingsSaveBtn async callback preserves newly typed key while OnSaveKey is in flight.
	saveStarted := make(chan struct{})
	releaseSave := make(chan struct{})
	st.OnSaveConfig = func(_ config.Config) error { return nil }
	st.OnSaveKey = func(_ config.SecretKey, _ []byte) error {
		close(saveStarted)
		<-releaseSave
		return nil
	}
	tt := mygoui.NewTester(func() { RenderSettings(st) }, 960, 720)
	defer tt.Close()
	tt.Frame()
	st.KeyDraft.Set("sk-initial-async")
	tt.Frame()
	saveRect, ok := tt.Find(copyFor(LangZH).SettingsSaveBtn)
	if !ok {
		t.Fatalf("SettingsSaveBtn not found; access=%+v", tt.AccessAll())
	}
	tt.Press(saveRect.Center(), 0)
	tt.Release(saveRect.Center())
	tt.Frame()
	select {
	case <-saveStarted:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for async OnSaveKey to start (feedback=%q saving=%v keyDraft=%q)", st.FeedbackText.Get(), st.Saving.Get(), st.KeyDraft.Get())
	}
	// User types a brand-new key while async save is blocked.
	st.KeyDraft.Set("sk-newer-during-save")
	close(releaseSave)
	waitForCondition(t, 2*time.Second, "async save finishes", func() bool {
		tt.Frame()
		return !st.Saving.Get()
	})
	if st.KeyDraft.Get() != "sk-newer-during-save" {
		t.Fatalf("async SettingsSaveBtn callback wiped newer draft: %q", st.KeyDraft.Get())
	}
}

func TestV0711_FullConfigDirtyCheckOnRetry(t *testing.T) {
	secrets := newFakeSecretStore()
	core, app, _ := newV073TestEnv(t, config.ProviderMock, &fakeHealthyObserver{}, secrets, func(pol config.SessionPolicy, _ config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
		return &namedMockProvider{
			Provider: mockprov.NewProvider(mockprov.Options{}),
			name:     string(pol.Provider()),
		}, nil
	}, SessionCoreCallbacks{})

	st := NewSettingsState(mygoui.NewSignal(LangZH), core.Config(), false, nil)
	var settingsCtx *mygoui.Context
	st.OnContext = func(ctx *mygoui.Context) { settingsCtx = ctx }
	app.Settings = st
	app.settingsVisible.Store(true)

	tt := mygoui.NewTester(func() { RenderSettings(st) }, 960, 720)
	defer tt.Close()
	tt.Frame()
	app.Dispatcher.RegisterContext(WindowRoleSettings, settingsCtx)
	defer app.Dispatcher.UnregisterContext(WindowRoleSettings)

	if st.hasUnsavedPrimaryDraftChanges() {
		cand, err := st.BuildConfig()
		t.Fatalf("clean SettingsState must not report unsaved changes (err=%v provider=%v share=%v audio=%v speech=%v privacy=%v decision=%v planner=%v grounding=%v local=%v)",
			err,
			cand.Provider == st.baseCfg.Provider,
			sameShareConfig(cand.Share, st.baseCfg.Share),
			cand.Audio == st.baseCfg.Audio,
			cand.Speech == st.baseCfg.Speech,
			len(cand.Privacy.ConsentedAIProviders) == len(st.baseCfg.Privacy.ConsentedAIProviders),
			cand.Decision == st.baseCfg.Decision,
			cand.Planner == st.baseCfg.Planner,
			cand.Grounding == st.baseCfg.Grounding,
			cand.LocalLLM == st.baseCfg.LocalLLM)
	}

	// Edit Audio (MicEnabled) without touching Provider.
	origMic := core.Config().Audio.MicEnabled
	st.MicEnabled.Set(!origMic)
	tt.Frame()
	if !st.hasUnsavedPrimaryDraftChanges() {
		t.Fatal("expected Audio edit to mark hasUnsavedPrimaryDraftChanges() == true")
	}

	// retryLiveSessionWithDraftSync must persist the unsaved Audio edit.
	done := make(chan error, 1)
	go func() {
		done <- app.retryLiveSessionWithDraftSync(context.Background(), nil)
	}()
	waitForCondition(t, 2*time.Second, "retry syncs Audio edit", func() bool {
		tt.Frame()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("retryLiveSessionWithDraftSync failed: %v", err)
			}
			return true
		default:
			return false
		}
	})
	if core.Config().Audio.MicEnabled != !origMic {
		t.Fatalf("expected MicEnabled=%v after retry, got %v", !origMic, core.Config().Audio.MicEnabled)
	}
	if st.hasUnsavedPrimaryDraftChanges() {
		t.Fatal("expected clean state after retry committed Audio edit")
	}

	// Also verify Share and Speech edits are detected.
	share := st.currentShareConfig()
	share.IncludeSecondaryTile = !share.IncludeSecondaryTile
	st.ShareConfig.Set(&share)
	tt.Frame()
	if !st.hasUnsavedPrimaryDraftChanges() {
		t.Fatal("expected Share edit to mark hasUnsavedPrimaryDraftChanges() == true")
	}
	share.IncludeSecondaryTile = !share.IncludeSecondaryTile
	st.ShareConfig.Set(&share)
	tt.Frame()
	if st.hasUnsavedPrimaryDraftChanges() {
		t.Fatal("expected reverting Share edit to clear dirty flag")
	}
	if st.V030 != nil && st.V030.TTSEnabled != nil {
		st.V030.TTSEnabled.Set(!st.V030.TTSEnabled.Get())
		tt.Frame()
		if !st.hasUnsavedPrimaryDraftChanges() {
			t.Fatal("expected Speech edit to mark hasUnsavedPrimaryDraftChanges() == true")
		}
	}
}

func TestV0711_CustomFallbackKeyRotationTriggersReauth(t *testing.T) {
	var issueMu sync.Mutex
	var issues []control.Issue
	secrets := newFakeSecretStore()
	if err := secrets.Set(config.SecretKeyCustomAPIKey, []byte("sk-dashscope-shared-rotate")); err != nil {
		t.Fatal(err)
	}
	buildProv := func(pol config.SessionPolicy, sr config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
		return newV0711DisconnectableProvider(string(pol.Provider()), realtime.ProviderCapabilities{}, sr), nil
	}
	core, _, _ := newV073TestEnv(t, config.ProviderQwen, &fakeHealthyObserver{}, secrets, buildProv, SessionCoreCallbacks{
		OnIssue: func(iss control.Issue) {
			issueMu.Lock()
			issues = append(issues, iss)
			issueMu.Unlock()
		},
	})
	cfg := core.Config()
	cfg.Provider.Active = config.ProviderQwen
	cfg.Provider.CustomBaseURL = "https://dashscope.aliyuncs.com/compatible-mode/v1"
	if _, _, err := core.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession: %v", err)
	}
	if !core.HasActiveSession() {
		t.Fatal("expected active session")
	}

	// Verify pure policyDependsOnSecretKey also matches non-Custom HTTPS endpoint fallback.
	qwenCfg := cfg.Clone()
	qwenCfg.Provider.CustomBaseURL = "https://dashscope.aliyuncs.com/compatible-mode/v1"
	if polHTTPS, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		SessionID: "s-https",
		Epoch:     1,
		Config:    qwenCfg,
	}); err == nil && polHTTPS.Endpoint() != "" && config.VendorFallbackSecretKeyForURL(polHTTPS.Endpoint()) == polHTTPS.SecretKey() {
		if !policyDependsOnSecretKey(polHTTPS, config.SecretKeyCustomAPIKey) {
			t.Fatalf("expected policyDependsOnSecretKey to match CustomAPIKey on HTTPS Qwen policy endpoint=%q", polHTTPS.Endpoint())
		}
	}

	// Rotate SecretKeyCustomAPIKey -> must trigger ReauthGate teardown of the live Qwen session!
	if err := core.SaveAPIKey(config.SecretKeyCustomAPIKey, []byte("sk-dashscope-rotated")); err != nil {
		t.Fatalf("SaveAPIKey(CustomAPIKey): %v", err)
	}
	if core.HasActiveSession() {
		t.Fatal("rotating SecretKeyCustomAPIKey must tear down live Qwen session started with fallback key")
	}
	issueMu.Lock()
	defer issueMu.Unlock()
	found := false
	for _, iss := range issues {
		if iss.Code == control.IssueReauthorizationRequired {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected IssueReauthorizationRequired on fallback key rotation, got %+v", issues)
	}
}

func TestV0711_QuickInputTypingAndEscCancelVoiceConnecting(t *testing.T) {
	// 1. Typing non-empty text cancels VoiceConnecting (even when Listening=false) and clears flags BEFORE OnCancelMic.
	qi1 := NewQuickInputState(LangZH)
	var cancelCalls1 int
	var connInside1, listenInside1 bool
	qi1.VoiceConnecting.Set(true)
	qi1.Listening.Set(false)
	qi1.OnCancelMic = func() {
		cancelCalls1++
		connInside1 = qi1.VoiceConnecting.Peek()
		listenInside1 = qi1.Listening.Peek()
	}
	tt1 := mygoui.NewTester(func() { RenderQuickInput(qi1) }, 404, 120)
	defer tt1.Close()
	tt1.Frame()
	qi1.Draft.Set("hello")
	tt1.Frame()
	if cancelCalls1 != 1 {
		t.Fatalf("expected typing to call OnCancelMic once while VoiceConnecting=true, got %d", cancelCalls1)
	}
	if connInside1 || listenInside1 {
		t.Fatalf("expected VoiceConnecting and Listening cleared before OnCancelMic, got conn=%v listen=%v", connInside1, listenInside1)
	}

	// 2. Pressing Escape cancels VoiceConnecting (even when Listening=false & Busy=false) and clears flags BEFORE OnCancelMic.
	qi2 := NewQuickInputState(LangZH)
	var cancelCalls2 int
	var connInside2, listenInside2 bool
	qi2.VoiceConnecting.Set(true)
	qi2.Listening.Set(false)
	qi2.Busy.Set(false)
	qi2.OnCancelMic = func() {
		cancelCalls2++
		connInside2 = qi2.VoiceConnecting.Peek()
		listenInside2 = qi2.Listening.Peek()
	}
	tt2 := mygoui.NewTester(func() { RenderQuickInput(qi2) }, 404, 120)
	defer tt2.Close()
	tt2.Frame()
	tt2.Key(0, mygoui.KeyEscape)
	tt2.Frame()
	if cancelCalls2 != 1 {
		t.Fatalf("expected Escape to call OnCancelMic once while VoiceConnecting=true, got %d", cancelCalls2)
	}
	if connInside2 || listenInside2 {
		t.Fatalf("expected VoiceConnecting and Listening cleared before OnCancelMic on Escape, got conn=%v listen=%v", connInside2, listenInside2)
	}
}

func TestV0711_ArmPTTWatchdogUsesRemainingDuration(t *testing.T) {
	var clkMu sync.Mutex
	cur := time.Date(2026, 12, 21, 16, 0, 0, 0, time.UTC)
	nowFn := func() time.Time {
		clkMu.Lock()
		defer clkMu.Unlock()
		return cur
	}
	var issueMu sync.Mutex
	var issues []control.Issue
	core, _, _ := newV073TestEnv(t, config.ProviderMock, &fakeHealthyObserver{}, nil, nil, SessionCoreCallbacks{
		OnIssue: func(iss control.Issue) {
			issueMu.Lock()
			issues = append(issues, iss)
			issueMu.Unlock()
		},
	})
	core.nowFn = nowFn
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession: %v", err)
	}

	// Case 1: 200ms already elapsed out of 320ms MaxDuration -> remaining is ~120ms (fires well before 300ms).
	tok1, err := core.BeginPTT(PTTSourceLiveBar)
	if err != nil {
		t.Fatalf("BeginPTT #1: %v", err)
	}
	core.pttMu.Lock()
	core.pttLease.MaxDuration = 320 * time.Millisecond
	core.pttMu.Unlock()
	clkMu.Lock()
	cur = cur.Add(200 * time.Millisecond)
	clkMu.Unlock()

	t0 := time.Now()
	if !core.ArmPTTWatchdog(PTTSourceLiveBar, tok1) {
		t.Fatal("ArmPTTWatchdog #1 returned false")
	}
	waitForCondition(t, 280*time.Millisecond, "watchdog expires after remaining ~120ms", func() bool {
		return !core.PTTLeaseSnapshot().Active
	})
	if elapsed := time.Since(t0); elapsed >= 280*time.Millisecond {
		t.Fatalf("watchdog waited %v instead of remaining ~120ms", elapsed)
	}

	// Case 2: elapsed >= MaxDuration -> expires synchronously inside ArmPTTWatchdog.
	tok2, err := core.BeginPTT(PTTSourceLiveBar)
	if err != nil {
		t.Fatalf("BeginPTT #2: %v", err)
	}
	core.pttMu.Lock()
	core.pttLease.MaxDuration = 100 * time.Millisecond
	core.pttMu.Unlock()
	clkMu.Lock()
	cur = cur.Add(150 * time.Millisecond)
	clkMu.Unlock()
	if !core.ArmPTTWatchdog(PTTSourceLiveBar, tok2) {
		t.Fatal("ArmPTTWatchdog #2 returned false")
	}
	if core.PTTLeaseSnapshot().Active {
		t.Fatal("expected already-expired lease to expire immediately on ArmPTTWatchdog")
	}
	issueMu.Lock()
	defer issueMu.Unlock()
	timeouts := 0
	for _, iss := range issues {
		if iss.Code == control.IssueTogglePTTTimeout {
			timeouts++
		}
	}
	if timeouts < 2 {
		t.Fatalf("expected >=2 IssueTogglePTTTimeout events, got %d (%+v)", timeouts, issues)
	}
}

func TestV0711_DisconnectEventStreamEOFAndActivePTT(t *testing.T) {
	var provMu sync.Mutex
	var provs []*v0711DisconnectableProvider
	var issueMu sync.Mutex
	var issues []control.Issue

	secrets := newFakeSecretStore()
	if err := secrets.Set(config.SecretKeyQwenAPIKey, []byte("sk-qwen-eof-v0711")); err != nil {
		t.Fatal(err)
	}
	buildProv := func(pol config.SessionPolicy, sr config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
		p := newV0711DisconnectableProvider(string(config.ProviderQwen), realtime.ProviderCapabilities{
			SupportsOnDemandTurnImage: true,
			SupportsTextTurn:          true,
		}, sr)
		provMu.Lock()
		provs = append(provs, p)
		provMu.Unlock()
		return p, nil
	}
	core, app, _ := newV073TestEnv(t, config.ProviderQwen, &fakeDetailedObserver{exclusion: privacy.ExclusionVerified, dispRev: 1}, secrets, buildProv, SessionCoreCallbacks{
		OnIssue: func(iss control.Issue) {
			issueMu.Lock()
			issues = append(issues, iss)
			issueMu.Unlock()
		},
	})
	countDisconnectIssues := func() int {
		issueMu.Lock()
		defer issueMu.Unlock()
		n := 0
		for _, iss := range issues {
			if iss.Code == control.IssueNetworkDisconnected {
				n++
			}
		}
		return n
	}

	// 1. Unexpected evCh EOF while idle -> idle_disconnect:event_stream_closed, no IssueNetworkDisconnected.
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession #1: %v", err)
	}
	core.opMu.Lock()
	eng1 := core.activeEngine
	core.opMu.Unlock()
	_ = provs[0].Close()
	waitForCondition(t, 2*time.Second, "idle EOF clears session", func() bool {
		return !core.HasActiveSession()
	})
	if got := eng1.LastStopDetail(); got != "idle_disconnect:event_stream_closed" {
		t.Fatalf("idle EOF LastStopDetail = %q, want idle_disconnect:event_stream_closed", got)
	}
	if n := countDisconnectIssues(); n != 0 {
		t.Fatalf("idle EOF must not emit IssueNetworkDisconnected, got %d", n)
	}

	// 2. Unexpected evCh EOF while turn active -> active_disconnect:event_stream_closed, emits IssueNetworkDisconnected.
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession #2: %v", err)
	}
	core.opMu.Lock()
	eng2 := core.activeEngine
	core.opMu.Unlock()
	if _, err := app.SubmitActivePrompt(context.Background(), "hello"); err != nil {
		t.Fatalf("SubmitActivePrompt: %v", err)
	}
	select {
	case <-provs[1].turnCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for turn submit")
	}
	_ = provs[1].Close()
	waitForCondition(t, 2*time.Second, "active EOF emits IssueNetworkDisconnected", func() bool {
		return !core.HasActiveSession() && countDisconnectIssues() == 1
	})
	if got := eng2.LastStopDetail(); got != "active_disconnect:event_stream_closed" {
		t.Fatalf("active EOF LastStopDetail = %q, want active_disconnect:event_stream_closed", got)
	}

	// 3. Disconnect while PTT lease is active (before CommitPTT submits a turn) STILL emits IssueNetworkDisconnected.
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession #3: %v", err)
	}
	if _, err := core.BeginPTT(PTTSourceLiveBar); err != nil {
		t.Fatalf("BeginPTT: %v", err)
	}
	provs[2].emitDisconnect(core.epochs.Current(), "idle_timeout")
	waitForCondition(t, 2*time.Second, "disconnect during active PTT emits IssueNetworkDisconnected", func() bool {
		return !core.HasActiveSession() && countDisconnectIssues() == 2
	})
}
