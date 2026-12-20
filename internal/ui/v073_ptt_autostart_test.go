package ui

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mockprov "github.com/web-casa/divemakeup/internal/adapters/realtime/mock"
	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
	"github.com/web-casa/divemakeup/internal/platform/observe"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
)

type preparingProbeObserver struct {
	prepareFn func(ctx context.Context) error
	captureFn func() error
}

func (o *preparingProbeObserver) PrepareCapture(ctx context.Context) error {
	if o.prepareFn != nil {
		return o.prepareFn(ctx)
	}
	return nil
}

func (o *preparingProbeObserver) CaptureDetailed(_ context.Context, _ ports.CaptureRequest) (observe.CaptureOutcome, error) {
	if o.captureFn != nil {
		if err := o.captureFn(); err != nil {
			return observe.CaptureOutcome{}, err
		}
	}
	return observe.CaptureOutcome{
		DisplayRevision: 1,
		Exclusion:       privacy.ExclusionVerified,
		Snapshot:        domain.ObservationSnapshot{DisplayRevision: 1},
	}, nil
}

func (o *preparingProbeObserver) DisplayRevision() uint64 { return 1 }
func (o *preparingProbeObserver) Close() error            { return nil }

func flushV073Dispatcher(d *UIDispatcher, role WindowRole) {
	if d == nil {
		return
	}
	d.mu.Lock()
	slot := d.slots[role]
	var pending []func()
	if slot != nil && len(slot.pending) > 0 {
		pending = slot.pending
		slot.pending = nil
	}
	d.mu.Unlock()
	for _, fn := range pending {
		fn()
	}
}

func newV073TestEnv(t *testing.T, provider config.ProviderID, obs DetailedObserver, secrets config.SecretStore, buildProv ProviderBuilder, cb SessionCoreCallbacks) (*SessionCore, *DesktopApp, *LiveBarState) {
	t.Helper()
	dir := t.TempDir()
	cfgStore, err := config.NewStore(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	onbStore, err := config.NewOnboardingStore(filepath.Join(dir, "onboarding.json"))
	if err != nil {
		t.Fatalf("NewOnboardingStore: %v", err)
	}
	ovMgr := NewOverlayManager(1, false)
	disp := tutor.OverlayGeometry{
		DisplayID:   "disp-1",
		LogicalSize: domain.Size{Width: 1280, Height: 720},
	}
	if _, err := ovMgr.BindDisplay(disp.DisplayID, disp.LogicalSize, domain.Point{}, 0); err != nil {
		t.Fatalf("BindDisplay: %v", err)
	}
	if secrets == nil {
		secrets = newFakeSecretStore()
	}
	if buildProv == nil {
		buildProv = func(pol config.SessionPolicy, _ config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
			return &namedMockProvider{
				Provider: mockprov.NewProvider(mockprov.Options{}),
				name:     string(pol.Provider()),
			}, nil
		}
	}
	core := NewSessionCore(SessionCoreOptions{
		ConfigStore:     cfgStore,
		OnboardingStore: onbStore,
		Secrets:         secrets,
		Observer:        obs,
		Mic:             &fakeMic{},
		Permissions:     fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
		OverlayManager:  ovMgr,
		HostOS:          "linux",
		ProviderBuilder: buildProv,
		Callbacks:       cb,
	})
	t.Cleanup(func() { core.Close() })
	core.HandleDisplaysChanged([]tutor.OverlayGeometry{disp})

	cfg := core.Config()
	cfg.Provider.Active = provider
	cfg.Audio.MicEnabled = true
	cfg.Audio.HandsFreeEnabled = false
	cfg.Share = config.NormalizeShareSelection([]string{"disp-1"})
	if _, _, err := core.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	if missing := MissingThirdPartyAIConsents(core.Config()); len(missing) > 0 {
		if err := core.GrantThirdPartyAIConsents(RequiredConsentTokensForProviders(missing)); err != nil {
			t.Fatalf("GrantThirdPartyAIConsents: %v", err)
		}
	}

	lb := NewLiveBarState(LangEN, 1)
	qi := NewQuickInputState(LangEN)
	uiDisp := NewUIDispatcher()
	t.Cleanup(func() { uiDisp.Close() })
	app := &DesktopApp{
		Core:       core,
		LiveBar:    lb,
		QuickInput: qi,
		Dispatcher: uiDisp,
	}
	t.Cleanup(func() { app.stopSessionActionWorker() })
	lb.OnTogglePTT = func(listening bool) {
		app.handleLiveBarTogglePTT(lb, listening)
	}
	return core, app, lb
}

type streamingFakeMic struct {
	mu           sync.Mutex
	hfStartCount atomic.Int32
	aborted      atomic.Int32
	ch           chan tutor.AudioFrame
}

func (m *streamingFakeMic) Start(_ string, _ uint64) error { return nil }
func (m *streamingFakeMic) StopAndCommit() ([]tutor.AudioFrame, error) {
	return nil, nil
}
func (m *streamingFakeMic) Abort() { m.aborted.Add(1) }
func (m *streamingFakeMic) Close() error {
	m.mu.Lock()
	if m.ch != nil {
		close(m.ch)
		m.ch = nil
	}
	m.mu.Unlock()
	return nil
}
func (m *streamingFakeMic) StartHandsFreeStream(_ string, _ uint64) (<-chan tutor.AudioFrame, error) {
	m.hfStartCount.Add(1)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ch != nil {
		close(m.ch)
	}
	m.ch = make(chan tutor.AudioFrame, 8)
	return m.ch, nil
}

type v073BlockingConnectProvider struct {
	realtime.Provider
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (p *v073BlockingConnectProvider) Connect(ctx context.Context, pol config.SessionPolicy) error {
	p.once.Do(func() { close(p.entered) })
	select {
	case <-p.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	return p.Provider.Connect(ctx, pol)
}

func waitForCondition(t *testing.T, timeout time.Duration, desc string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestV073BeginPTTInactiveAndTransitioningNeverEmitReauth(t *testing.T) {
	var mu sync.Mutex
	var issues []control.Issue
	core, _, _ := newV073TestEnv(t, config.ProviderMock, &fakeHealthyObserver{}, nil, nil, SessionCoreCallbacks{
		OnIssue: func(iss control.Issue) {
			mu.Lock()
			issues = append(issues, iss)
			mu.Unlock()
		},
	})

	if core.HasActiveSession() {
		t.Fatal("expected HasActiveSession() == false before start")
	}

	// 1. Inactive session emits IssueSessionNotStarted (NEVER IssueReauthorizationRequired).
	if _, err := core.BeginPTT(PTTSourceLiveBar); !errors.Is(err, ErrSessionNotActive) {
		t.Fatalf("expected ErrSessionNotActive, got %v", err)
	}
	mu.Lock()
	if len(issues) != 1 || issues[0].Code != control.IssueSessionNotStarted {
		t.Fatalf("expected single IssueSessionNotStarted, got %+v", issues)
	}
	issues = nil
	mu.Unlock()

	// 2. transitioning == true returns ErrReauthInProgress without emitting any Issue.
	core.opMu.Lock()
	core.transitioning = true
	core.opMu.Unlock()

	_, err := core.BeginPTT(PTTSourceLiveBar)

	core.opMu.Lock()
	core.transitioning = false
	core.opMu.Unlock()

	if !errors.Is(err, ErrReauthInProgress) {
		t.Fatalf("expected ErrReauthInProgress while transitioning, got %v", err)
	}
	mu.Lock()
	if len(issues) != 0 {
		t.Fatalf("expected no issues emitted while transitioning, got %+v", issues)
	}
	mu.Unlock()
}

func TestV073StartLiveSessionPrepareCaptureOrderAndStopCancellation(t *testing.T) {
	// Part A: PrepareCapture runs strictly BEFORE OnPrepareLiveCaptureProtection and verifyExclusionHealth.
	var mu sync.Mutex
	var order []string
	obs := &preparingProbeObserver{
		prepareFn: func(_ context.Context) error {
			mu.Lock()
			order = append(order, "prepare")
			mu.Unlock()
			return nil
		},
		captureFn: func() error {
			mu.Lock()
			order = append(order, "verify")
			mu.Unlock()
			return nil
		},
	}
	core, _, _ := newV073TestEnv(t, config.ProviderMock, obs, nil, nil, SessionCoreCallbacks{
		OnPrepareLiveCaptureProtection: func(active bool) bool {
			if active {
				mu.Lock()
				order = append(order, "protect")
				mu.Unlock()
			}
			return true
		},
	})
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession: %v", err)
	}
	mu.Lock()
	gotOrder := append([]string(nil), order...)
	mu.Unlock()
	if len(gotOrder) != 3 || gotOrder[0] != "prepare" || gotOrder[1] != "protect" || gotOrder[2] != "verify" {
		t.Fatalf("unexpected startup order %v, want [prepare protect verify]", gotOrder)
	}
	if !core.HasActiveSession() {
		t.Fatal("expected HasActiveSession() == true after StartLiveSession")
	}

	// Part B: StopSession immediately cancels an in-flight PrepareCapture without emitting bogus network error.
	entered := make(chan struct{})
	var stopIssuesMu sync.Mutex
	var stopIssues []control.Issue
	blockingObs := &preparingProbeObserver{
		prepareFn: func(ctx context.Context) error {
			close(entered)
			<-ctx.Done()
			return ctx.Err()
		},
	}
	core2, _, _ := newV073TestEnv(t, config.ProviderMock, blockingObs, nil, nil, SessionCoreCallbacks{
		OnIssue: func(iss control.Issue) {
			stopIssuesMu.Lock()
			stopIssues = append(stopIssues, iss)
			stopIssuesMu.Unlock()
		},
	})
	errCh := make(chan error, 1)
	go func() {
		errCh <- core2.StartLiveSession(context.Background())
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for PrepareCapture to start")
	}
	core2.StopSession(control.StopSourceLiveBarButton, "user cancelled portal")
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled from aborted PrepareCapture, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("StopSession failed to cancel in-flight PrepareCapture")
	}
	stopIssuesMu.Lock()
	for _, iss := range stopIssues {
		if iss.Code == control.IssueNetworkDisconnected {
			t.Fatalf("StopSession cancellation emitted bogus IssueNetworkDisconnected: %+v", iss)
		}
	}
	stopIssuesMu.Unlock()

	// Part C: PrepareCapture returning unsupported capture backend emits IssueCaptureBackendUnavailable.
	var capIssues []control.Issue
	unavailObs := &preparingProbeObserver{
		prepareFn: func(_ context.Context) error {
			return errors.New("observe: native desktop capture unavailable on this OS or headless desktop session")
		},
	}
	core3, _, _ := newV073TestEnv(t, config.ProviderMock, unavailObs, nil, nil, SessionCoreCallbacks{
		OnIssue: func(iss control.Issue) {
			capIssues = append(capIssues, iss)
		},
	})
	if err := core3.StartLiveSession(context.Background()); err == nil {
		t.Fatal("expected StartLiveSession error when PrepareCapture fails")
	}
	if len(capIssues) != 1 || capIssues[0].Code != control.IssueCaptureBackendUnavailable {
		t.Fatalf("expected IssueCaptureBackendUnavailable, got %+v", capIssues)
	}
}

func TestV073LiveBarIdleAutoStartFailurePreservesRootCauseIssue(t *testing.T) {
	var mu sync.Mutex
	var issues []control.Issue
	// No API key saved for Qwen -> StartLiveSession MUST fail with IssueAPIKeyMissing
	// and LiveBar auto-start MUST NOT overwrite it with IssueSessionNotStarted or IssueReauthorizationRequired.
	_, app, lb := newV073TestEnv(t, config.ProviderQwen, &fakeHealthyObserver{}, newFakeSecretStore(), nil, SessionCoreCallbacks{
		OnIssue: func(iss control.Issue) {
			mu.Lock()
			issues = append(issues, iss)
			mu.Unlock()
		},
	})

	lb.Listening.Set(true)
	lb.OnTogglePTT(true)

	waitForCondition(t, 2*time.Second, "lb.Listening reset to false", func() bool {
		flushV073Dispatcher(app.Dispatcher, WindowRoleLiveBar)
		return !lb.Listening.Get()
	})
	waitForCondition(t, 2*time.Second, "liveBarOpening cleared", func() bool {
		app.pttStateMu.Lock()
		defer app.pttStateMu.Unlock()
		return !app.liveBarOpening
	})

	mu.Lock()
	defer mu.Unlock()
	if len(issues) != 1 || issues[0].Code != control.IssueAPIKeyMissing {
		t.Fatalf("expected ONLY IssueAPIKeyMissing, got %+v", issues)
	}
}

func TestV073LiveBarIdleAutoStartHeldAcquiresPTTAndQuickReleaseDoesNotLeak(t *testing.T) {
	// Subtest 1: Held button auto-starts Live Session and seamlessly acquires LiveBar PTT lease.
	secrets := newFakeSecretStore()
	if err := secrets.Set(config.SecretKeyQwenAPIKey, []byte("sk-test-v073-valid")); err != nil {
		t.Fatalf("Set secret: %v", err)
	}
	core, _, lb := newV073TestEnv(t, config.ProviderQwen, &fakeHealthyObserver{}, secrets, nil, SessionCoreCallbacks{})

	lb.Listening.Set(true)
	lb.OnTogglePTT(true)
	waitForCondition(t, 2*time.Second, "LiveBar PTT lease acquired after auto-start", func() bool {
		lease := core.PTTLeaseSnapshot()
		return core.HasActiveSession() && lease.Active && lease.Source == PTTSourceLiveBar
	})

	// Release cleanly commits/ends lease.
	lb.OnTogglePTT(false)
	waitForCondition(t, 2*time.Second, "LiveBar PTT lease released", func() bool {
		return !core.PTTLeaseSnapshot().Active
	})

	// Subtest 2: Quick release while StartLiveSession is still connecting finishes session cleanly with NO leaked mic!
	prepEntered := make(chan struct{})
	prepRelease := make(chan struct{})
	var micBeginCount atomic.Int32
	obs := &preparingProbeObserver{
		prepareFn: func(ctx context.Context) error {
			close(prepEntered)
			select {
			case <-prepRelease:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	}
	secrets2 := newFakeSecretStore()
	if err := secrets2.Set(config.SecretKeyQwenAPIKey, []byte("sk-test-v073-valid-2")); err != nil {
		t.Fatalf("Set secret: %v", err)
	}
	var issuesMu sync.Mutex
	var issues []control.Issue
	core2, app2, lb2 := newV073TestEnv(t, config.ProviderQwen, obs, secrets2, nil, SessionCoreCallbacks{
		OnIssue: func(iss control.Issue) {
			issuesMu.Lock()
			issues = append(issues, iss)
			issuesMu.Unlock()
		},
		OnPTTChanged: func(active bool, _ PTTSource) {
			if active {
				micBeginCount.Add(1)
			}
		},
	})
	lb2.Listening.Set(true)
	lb2.OnTogglePTT(true)
	select {
	case <-prepEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for StartLiveSession PrepareCapture")
	}

	// User releases quickly while still connecting: gesture-bound context MUST cancel startup cleanly.
	lb2.Listening.Set(false)
	lb2.OnTogglePTT(false)
	close(prepRelease)

	waitForCondition(t, 2*time.Second, "liveBarOpening cleared after quick release cancel", func() bool {
		app2.pttStateMu.Lock()
		defer app2.pttStateMu.Unlock()
		return !app2.liveBarOpening
	})
	time.Sleep(40 * time.Millisecond)

	if core2.HasActiveSession() {
		t.Fatal("expected canceled quick-release auto-start NOT to install an active session")
	}
	if core2.PTTLeaseSnapshot().Active || micBeginCount.Load() != 0 {
		t.Fatalf("expected NO leaked mic lease on quick release, active=%v pttStarts=%d", core2.PTTLeaseSnapshot().Active, micBeginCount.Load())
	}
	issuesMu.Lock()
	defer issuesMu.Unlock()
	if len(issues) != 0 {
		t.Fatalf("expected zero error banners after quick release auto-start cancel, got %+v", issues)
	}
}

func TestV073QuickInputAndGlobalToggleIdleAutoStart(t *testing.T) {
	// QuickInput auto-start success path.
	secrets := newFakeSecretStore()
	if err := secrets.Set(config.SecretKeyQwenAPIKey, []byte("sk-test-v073-qi")); err != nil {
		t.Fatalf("Set secret: %v", err)
	}
	coreQI, appQI, _ := newV073TestEnv(t, config.ProviderQwen, &fakeHealthyObserver{}, secrets, nil, SessionCoreCallbacks{})
	appQI.islandHandoff.active.Store(true)
	appQI.handleQuickInputToggleMic()
	waitForCondition(t, 2*time.Second, "QuickInput auto-start acquires PTT lease", func() bool {
		lease := coreQI.PTTLeaseSnapshot()
		return coreQI.HasActiveSession() && lease.Active && lease.Source == PTTSourceQuickInput
	})

	// QuickInput auto-start failure populates ErrorText cleanly without overwriting root cause.
	_, appQIFail, _ := newV073TestEnv(t, config.ProviderQwen, &fakeHealthyObserver{}, newFakeSecretStore(), nil, SessionCoreCallbacks{})
	appQIFail.islandHandoff.active.Store(true)
	appQIFail.handleQuickInputToggleMic()
	waitForCondition(t, 2*time.Second, "QuickInput ErrorText populated on auto-start failure", func() bool {
		flushV073Dispatcher(appQIFail.Dispatcher, WindowRoleQuickInput)
		return appQIFail.QuickInput.ErrorText.Get() != ""
	})
	wantTitle := control.NewIssue(control.IssueAPIKeyMissing).Title(string(appQIFail.QuickInput.Lang.Get()))
	if got := appQIFail.QuickInput.ErrorText.Get(); got != wantTitle {
		t.Fatalf("QuickInput.ErrorText = %q, want %q", got, wantTitle)
	}

	// Global Toggle auto-start success path.
	secretsGT := newFakeSecretStore()
	if err := secretsGT.Set(config.SecretKeyQwenAPIKey, []byte("sk-test-v073-gt")); err != nil {
		t.Fatalf("Set secret: %v", err)
	}
	coreGT, appGT, _ := newV073TestEnv(t, config.ProviderQwen, &fakeHealthyObserver{}, secretsGT, nil, SessionCoreCallbacks{})
	appGT.handleTogglePTTHotkey(nil, nil)
	waitForCondition(t, 2*time.Second, "GlobalToggle auto-start acquires PTT lease", func() bool {
		lease := coreGT.PTTLeaseSnapshot()
		return coreGT.HasActiveSession() && lease.Active && lease.Source == PTTSourceGlobalToggle
	})

	// Global Toggle auto-start while canceled mid-connect leaks NO mic lease.
	prepEntered := make(chan struct{})
	prepRelease := make(chan struct{})
	obs := &preparingProbeObserver{
		prepareFn: func(ctx context.Context) error {
			close(prepEntered)
			select {
			case <-prepRelease:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	}
	secretsGTCancel := newFakeSecretStore()
	if err := secretsGTCancel.Set(config.SecretKeyQwenAPIKey, []byte("sk-test-v073-gt-cancel")); err != nil {
		t.Fatalf("Set secret: %v", err)
	}
	coreGTCancel, appGTCancel, _ := newV073TestEnv(t, config.ProviderQwen, obs, secretsGTCancel, nil, SessionCoreCallbacks{})
	appGTCancel.handleTogglePTTHotkey(nil, nil)
	select {
	case <-prepEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for GlobalToggle PrepareCapture")
	}
	// Second press cancels the pending open AND its gesture-bound startup context.
	appGTCancel.handleTogglePTTHotkey(nil, nil)
	close(prepRelease)
	waitForCondition(t, 2*time.Second, "GlobalToggle toggleOpening cleared after cancel", func() bool {
		appGTCancel.pttStateMu.Lock()
		defer appGTCancel.pttStateMu.Unlock()
		return !appGTCancel.toggleOpening
	})
	time.Sleep(40 * time.Millisecond)
	if coreGTCancel.HasActiveSession() {
		t.Fatal("expected canceled GlobalToggle auto-start NOT to install an active session")
	}
	if coreGTCancel.PTTLeaseSnapshot().Active {
		t.Fatalf("expected NO leaked mic lease after GlobalToggle cancel during auto-start, got %+v", coreGTCancel.PTTLeaseSnapshot())
	}
}

func TestV073StopSessionStartupGenerationFence(t *testing.T) {
	newHFCore := func(t *testing.T, obs DetailedObserver, bp ProviderBuilder, cb SessionCoreCallbacks) (*SessionCore, *streamingFakeMic) {
		t.Helper()
		dir := t.TempDir()
		cfgStore, err := config.NewStore(filepath.Join(dir, "config.json"))
		if err != nil {
			t.Fatalf("NewStore: %v", err)
		}
		onbStore, err := config.NewOnboardingStore(filepath.Join(dir, "onboarding.json"))
		if err != nil {
			t.Fatalf("NewOnboardingStore: %v", err)
		}
		ovMgr := NewOverlayManager(1, false)
		disp := tutor.OverlayGeometry{DisplayID: "disp-1", LogicalSize: domain.Size{Width: 1280, Height: 720}}
		_, _ = ovMgr.BindDisplay(disp.DisplayID, disp.LogicalSize, domain.Point{}, 0)
		mic := &streamingFakeMic{}
		if bp == nil {
			bp = func(pol config.SessionPolicy, _ config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
				return &namedMockProvider{Provider: mockprov.NewProvider(mockprov.Options{}), name: string(pol.Provider())}, nil
			}
		}
		core := NewSessionCore(SessionCoreOptions{
			ConfigStore:     cfgStore,
			OnboardingStore: onbStore,
			Secrets:         newFakeSecretStore(),
			Observer:        obs,
			Mic:             mic,
			Permissions:     fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
			OverlayManager:  ovMgr,
			HostOS:          "linux",
			ProviderBuilder: bp,
			Callbacks:       cb,
		})
		t.Cleanup(func() { core.Close() })
		core.HandleDisplaysChanged([]tutor.OverlayGeometry{disp})
		cfg := core.Config()
		cfg.Provider.Active = config.ProviderMock
		cfg.Audio.MicEnabled = true
		cfg.Audio.HandsFreeEnabled = true
		cfg.Share = config.NormalizeShareSelection([]string{"disp-1"})
		if _, _, err := core.SaveConfig(cfg); err != nil {
			t.Fatalf("SaveConfig: %v", err)
		}
		return core, mic
	}

	t.Run("stop_before_prepare_capture", func(t *testing.T) {
		var prepCalls atomic.Int32
		obs := &preparingProbeObserver{
			prepareFn: func(_ context.Context) error {
				prepCalls.Add(1)
				return nil
			},
		}
		core, mic := newHFCore(t, obs, nil, SessionCoreCallbacks{})
		preCtx, cancel := context.WithCancel(context.Background())
		cancel()
		core.StopSession(control.StopSourceLiveBarButton, "pre-stop")
		err := core.StartLiveSession(preCtx)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled when stopped before PrepareCapture, got %v", err)
		}
		if prepCalls.Load() != 0 || core.HasActiveSession() || mic.hfStartCount.Load() != 0 {
			t.Fatalf("expected no prepare/active/HF, prep=%d active=%v hf=%d", prepCalls.Load(), core.HasActiveSession(), mic.hfStartCount.Load())
		}
	})

	t.Run("stop_right_after_prepare_capture", func(t *testing.T) {
		var coreRef atomic.Pointer[SessionCore]
		var prepDone atomic.Bool
		obs := &preparingProbeObserver{
			prepareFn: func(_ context.Context) error {
				prepDone.Store(true)
				return nil
			},
		}
		core, mic := newHFCore(t, obs, nil, SessionCoreCallbacks{
			OnPrepareLiveCaptureProtection: func(active bool) bool {
				if active && prepDone.Load() {
					if c := coreRef.Load(); c != nil {
						c.StopSession(control.StopSourceLiveBarButton, "stop right after prepare")
					}
				}
				return true
			},
		})
		coreRef.Store(core)
		err := core.StartLiveSession(context.Background())
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled when stopped right after PrepareCapture, got %v", err)
		}
		if core.HasActiveSession() || mic.hfStartCount.Load() != 0 {
			t.Fatalf("expected no active session or HF after post-prepare stop, active=%v hf=%d", core.HasActiveSession(), mic.hfStartCount.Load())
		}
	})

	t.Run("stop_during_provider_connect", func(t *testing.T) {
		entered := make(chan struct{})
		release := make(chan struct{})
		bp := func(pol config.SessionPolicy, _ config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
			return &v073BlockingConnectProvider{
				Provider: &namedMockProvider{Provider: mockprov.NewProvider(mockprov.Options{}), name: string(pol.Provider())},
				entered:  entered,
				release:  release,
			}, nil
		}
		core, mic := newHFCore(t, &fakeHealthyObserver{}, bp, SessionCoreCallbacks{})
		errCh := make(chan error, 1)
		go func() { errCh <- core.StartLiveSession(context.Background()) }()
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for provider Connect")
		}
		core.StopSession(control.StopSourceLiveBarButton, "stop during connect")
		close(release)
		select {
		case err := <-errCh:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("expected context.Canceled when stopped during Connect, got %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for StartLiveSession abort during Connect")
		}
		if core.HasActiveSession() || mic.hfStartCount.Load() != 0 {
			t.Fatalf("expected no active session or HF after connect stop, active=%v hf=%d", core.HasActiveSession(), mic.hfStartCount.Load())
		}
	})
}

func TestV073IdlePTTCancelWithHandsFreeNeverOpensMic(t *testing.T) {
	runCase := func(t *testing.T, trigger func(app *DesktopApp, lb *LiveBarState), cancel func(app *DesktopApp, lb *LiveBarState)) {
		t.Helper()
		prepEntered := make(chan struct{})
		prepRelease := make(chan struct{})
		obs := &preparingProbeObserver{
			prepareFn: func(ctx context.Context) error {
				close(prepEntered)
				select {
				case <-prepRelease:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			},
		}
		dir := t.TempDir()
		cfgStore, _ := config.NewStore(filepath.Join(dir, "config.json"))
		onbStore, _ := config.NewOnboardingStore(filepath.Join(dir, "onboarding.json"))
		ovMgr := NewOverlayManager(1, false)
		disp := tutor.OverlayGeometry{DisplayID: "disp-1", LogicalSize: domain.Size{Width: 1280, Height: 720}}
		_, _ = ovMgr.BindDisplay(disp.DisplayID, disp.LogicalSize, domain.Point{}, 0)
		secrets := newFakeSecretStore()
		_ = secrets.Set(config.SecretKeyQwenAPIKey, []byte("sk-hf-cancel"))
		mic := &streamingFakeMic{}
		core := NewSessionCore(SessionCoreOptions{
			ConfigStore:     cfgStore,
			OnboardingStore: onbStore,
			Secrets:         secrets,
			Observer:        obs,
			Mic:             mic,
			Permissions:     fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
			OverlayManager:  ovMgr,
			HostOS:          "linux",
			ProviderBuilder: func(pol config.SessionPolicy, _ config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
				return &namedMockProvider{Provider: mockprov.NewProvider(mockprov.Options{}), name: string(pol.Provider())}, nil
			},
		})
		t.Cleanup(func() { core.Close() })
		core.HandleDisplaysChanged([]tutor.OverlayGeometry{disp})
		cfg := core.Config()
		cfg.Provider.Active = config.ProviderQwen
		cfg.Audio.MicEnabled = true
		cfg.Audio.HandsFreeEnabled = true
		cfg.Share = config.NormalizeShareSelection([]string{"disp-1"})
		_, _, _ = core.SaveConfig(cfg)
		if missing := MissingThirdPartyAIConsents(core.Config()); len(missing) > 0 {
			_ = core.GrantThirdPartyAIConsents(RequiredConsentTokensForProviders(missing))
		}
		lb := NewLiveBarState(LangEN, 1)
		uiDisp := NewUIDispatcher()
		t.Cleanup(func() { uiDisp.Close() })
		app := &DesktopApp{Core: core, LiveBar: lb, QuickInput: NewQuickInputState(LangEN), Dispatcher: uiDisp}
		t.Cleanup(func() { app.stopSessionActionWorker() })

		trigger(app, lb)
		select {
		case <-prepEntered:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for PrepareCapture")
		}
		cancel(app, lb)
		close(prepRelease)

		waitForCondition(t, 2*time.Second, "startup canceled cleanly", func() bool {
			app.pttStateMu.Lock()
			defer app.pttStateMu.Unlock()
			return !app.liveBarOpening && !app.toggleOpening
		})
		time.Sleep(40 * time.Millisecond)
		if core.HasActiveSession() || mic.hfStartCount.Load() != 0 || core.PTTLeaseSnapshot().Active {
			t.Fatalf("expected Hands-Free canceled cleanly, active=%v hfStarts=%d lease=%+v", core.HasActiveSession(), mic.hfStartCount.Load(), core.PTTLeaseSnapshot())
		}
	}

	t.Run("livebar_release_cancels_handsfree", func(t *testing.T) {
		runCase(t,
			func(app *DesktopApp, lb *LiveBarState) {
				lb.Listening.Set(true)
				app.handleLiveBarTogglePTT(lb, true)
			},
			func(app *DesktopApp, lb *LiveBarState) {
				lb.Listening.Set(false)
				app.handleLiveBarTogglePTT(lb, false)
			},
		)
	})
	t.Run("global_toggle_cancel_cancels_handsfree", func(t *testing.T) {
		runCase(t,
			func(app *DesktopApp, _ *LiveBarState) { app.handleTogglePTTHotkey(nil, nil) },
			func(app *DesktopApp, _ *LiveBarState) { app.handleTogglePTTHotkey(nil, nil) },
		)
	})
}

func TestV073LiveBarIdleAutoStartHandsFreeKeepsListeningIndicator(t *testing.T) {
	dir := t.TempDir()
	cfgStore, _ := config.NewStore(filepath.Join(dir, "config.json"))
	onbStore, _ := config.NewOnboardingStore(filepath.Join(dir, "onboarding.json"))
	ovMgr := NewOverlayManager(1, false)
	disp := tutor.OverlayGeometry{DisplayID: "disp-1", LogicalSize: domain.Size{Width: 1280, Height: 720}}
	_, _ = ovMgr.BindDisplay(disp.DisplayID, disp.LogicalSize, domain.Point{}, 0)
	secrets := newFakeSecretStore()
	_ = secrets.Set(config.SecretKeyQwenAPIKey, []byte("sk-hf-keep"))
	mic := &streamingFakeMic{}
	lb := NewLiveBarState(LangEN, 1)
	uiDisp := NewUIDispatcher()
	t.Cleanup(func() { uiDisp.Close() })
	core := NewSessionCore(SessionCoreOptions{
		ConfigStore:     cfgStore,
		OnboardingStore: onbStore,
		Secrets:         secrets,
		Observer:        &fakeHealthyObserver{},
		Mic:             mic,
		Permissions:     fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
		OverlayManager:  ovMgr,
		HostOS:          "linux",
		ProviderBuilder: func(pol config.SessionPolicy, _ config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
			return &namedMockProvider{Provider: mockprov.NewProvider(mockprov.Options{}), name: string(pol.Provider())}, nil
		},
		Callbacks: SessionCoreCallbacks{
			OnPTTChanged: func(active bool, _ PTTSource) {
				uiDisp.Post(WindowRoleLiveBar, func() { lb.Listening.Set(active) })
			},
		},
	})
	t.Cleanup(func() { core.Close() })
	core.HandleDisplaysChanged([]tutor.OverlayGeometry{disp})
	cfg := core.Config()
	cfg.Provider.Active = config.ProviderQwen
	cfg.Audio.MicEnabled = true
	cfg.Audio.HandsFreeEnabled = true
	cfg.Share = config.NormalizeShareSelection([]string{"disp-1"})
	_, _, _ = core.SaveConfig(cfg)
	if missing := MissingThirdPartyAIConsents(core.Config()); len(missing) > 0 {
		_ = core.GrantThirdPartyAIConsents(RequiredConsentTokensForProviders(missing))
	}

	app := &DesktopApp{Core: core, LiveBar: lb, QuickInput: NewQuickInputState(LangEN), Dispatcher: uiDisp}
	t.Cleanup(func() { app.stopSessionActionWorker() })

	lb.Listening.Set(true)
	app.handleLiveBarTogglePTT(lb, true)

	waitForCondition(t, 2*time.Second, "Hands-Free lease active after LiveBar auto-start", func() bool {
		lease := core.PTTLeaseSnapshot()
		return core.HasActiveSession() && lease.Active && lease.Source == PTTSourceHandsFree
	})
	waitForCondition(t, 2*time.Second, "liveBarOpening cleared", func() bool {
		app.pttStateMu.Lock()
		defer app.pttStateMu.Unlock()
		return !app.liveBarOpening
	})
	flushV073Dispatcher(uiDisp, WindowRoleLiveBar)
	if !lb.Listening.Get() {
		t.Fatal("expected lb.Listening to remain true when Hands-Free auto-starts cleanly")
	}
}

func TestV073StaleLiveBarFailureNeverClearsNewerLeaseIndicator(t *testing.T) {
	var failFirst atomic.Bool
	failFirst.Store(true)
	firstEntered := make(chan struct{})
	firstRelease := make(chan struct{})
	obs := &preparingProbeObserver{
		prepareFn: func(_ context.Context) error {
			if failFirst.CompareAndSwap(true, false) {
				close(firstEntered)
				<-firstRelease
				return errors.New("observe: native desktop capture unavailable on this OS or headless desktop session")
			}
			return nil
		},
	}
	secrets := newFakeSecretStore()
	_ = secrets.Set(config.SecretKeyQwenAPIKey, []byte("sk-stale-fail"))
	core, app, lb := newV073TestEnv(t, config.ProviderQwen, obs, secrets, nil, SessionCoreCallbacks{})

	// Attempt 1 enters PrepareCapture and will fail once released.
	lb.Listening.Set(true)
	app.handleLiveBarTogglePTT(lb, true)
	select {
	case <-firstEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for attempt 1 PrepareCapture")
	}

	// User starts Attempt 2 while Attempt 1 is still winding down; Attempt 2 succeeds and acquires lease.
	lb.Listening.Set(true)
	app.handleLiveBarTogglePTT(lb, true)
	close(firstRelease)

	waitForCondition(t, 2*time.Second, "attempt 2 acquires LiveBar PTT lease", func() bool {
		lease := core.PTTLeaseSnapshot()
		return core.HasActiveSession() && lease.Active && lease.Source == PTTSourceLiveBar
	})
	flushV073Dispatcher(app.Dispatcher, WindowRoleLiveBar)
	if !lb.Listening.Get() {
		t.Fatal("stale failure from attempt 1 must NEVER clear lb.Listening while attempt 2 lease is active")
	}
}

func TestV073PrecheckPTTBlocksAutoStart(t *testing.T) {
	cases := []struct {
		name      string
		setup     func(cfg *config.Config, perm *control.PermissionSnapshot)
		wantErr   error
		wantIssue control.IssueCode
	}{
		{
			name: "mic_disabled",
			setup: func(cfg *config.Config, _ *control.PermissionSnapshot) {
				cfg.Provider.Active = config.ProviderQwen
				cfg.Audio.MicEnabled = false
			},
			wantErr:   ErrPTTBlockedSafety,
			wantIssue: control.IssueMicPermissionDenied,
		},
		{
			name: "mic_permission_denied",
			setup: func(cfg *config.Config, perm *control.PermissionSnapshot) {
				cfg.Provider.Active = config.ProviderQwen
				cfg.Audio.MicEnabled = true
				perm.Microphone = "denied"
			},
			wantErr:   ErrPTTBlockedSafety,
			wantIssue: control.IssueMicPermissionDenied,
		},
		{
			name: "custom_http_without_stt",
			setup: func(cfg *config.Config, _ *control.PermissionSnapshot) {
				cfg.Provider.Active = config.ProviderCustom
				cfg.Provider.CustomProtocol = config.CustomProtocolOpenAI
				cfg.Provider.CustomBaseURL = "http://127.0.0.1:11434/v1"
				cfg.Provider.CustomModel = "qwen2.5vl:7b"
				cfg.Audio.MicEnabled = true
				cfg.Speech = config.SpeechConfig{}
			},
			wantErr:   tutor.ErrAudioInputNotSupported,
			wantIssue: control.IssueCustomHTTPTextOnly,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var prepCalls atomic.Int32
			obs := &preparingProbeObserver{
				prepareFn: func(_ context.Context) error {
					prepCalls.Add(1)
					return nil
				},
			}
			var mu sync.Mutex
			var issues []control.Issue
			dir := t.TempDir()
			cfgStore, _ := config.NewStore(filepath.Join(dir, "config.json"))
			onbStore, _ := config.NewOnboardingStore(filepath.Join(dir, "onboarding.json"))
			ovMgr := NewOverlayManager(1, false)
			disp := tutor.OverlayGeometry{DisplayID: "disp-1", LogicalSize: domain.Size{Width: 1280, Height: 720}}
			_, _ = ovMgr.BindDisplay(disp.DisplayID, disp.LogicalSize, domain.Point{}, 0)
			cfg := config.DefaultConfig()
			cfg.Share = config.NormalizeShareSelection([]string{"disp-1"})
			perm := control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}
			tc.setup(&cfg, &perm)
			secrets := newFakeSecretStore()
			_ = secrets.Set(config.SecretKeyQwenAPIKey, []byte("sk-precheck"))

			core := NewSessionCore(SessionCoreOptions{
				ConfigStore:     cfgStore,
				OnboardingStore: onbStore,
				Secrets:         secrets,
				Observer:        obs,
				Mic:             &fakeMic{},
				Permissions:     fakePermInspector{snap: perm},
				OverlayManager:  ovMgr,
				HostOS:          "linux",
				Callbacks: SessionCoreCallbacks{
					OnIssue: func(iss control.Issue) {
						mu.Lock()
						issues = append(issues, iss)
						mu.Unlock()
					},
				},
			})
			t.Cleanup(func() { core.Close() })
			core.HandleDisplaysChanged([]tutor.OverlayGeometry{disp})
			if _, _, err := core.SaveConfig(cfg); err != nil {
				t.Fatalf("SaveConfig: %v", err)
			}
			if err := core.PrecheckPTT(); !errors.Is(err, tc.wantErr) {
				t.Fatalf("PrecheckPTT() = %v, want %v", err, tc.wantErr)
			}
			lb := NewLiveBarState(LangEN, 1)
			uiDisp := NewUIDispatcher()
			t.Cleanup(func() { uiDisp.Close() })
			app := &DesktopApp{Core: core, LiveBar: lb, QuickInput: NewQuickInputState(LangEN), Dispatcher: uiDisp}
			t.Cleanup(func() { app.stopSessionActionWorker() })

			lb.Listening.Set(true)
			app.handleLiveBarTogglePTT(lb, true)
			waitForCondition(t, 2*time.Second, "liveBarOpening cleared", func() bool {
				app.pttStateMu.Lock()
				defer app.pttStateMu.Unlock()
				return !app.liveBarOpening
			})
			flushV073Dispatcher(uiDisp, WindowRoleLiveBar)
			if prepCalls.Load() != 0 {
				t.Fatalf("expected PrepareCapture called 0 times when PrecheckPTT blocks, got %d", prepCalls.Load())
			}
			if core.HasActiveSession() {
				t.Fatal("expected no active session when PrecheckPTT blocks")
			}
			mu.Lock()
			found := false
			for _, iss := range issues {
				if iss.Code == tc.wantIssue {
					found = true
				}
			}
			mu.Unlock()
			if !found {
				t.Fatalf("expected issue %q emitted, got %+v", tc.wantIssue, issues)
			}
		})
	}
}

func TestV073SaveConfigClearsPortalRestoreTokenOnShareChange(t *testing.T) {
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	tokPath, err := config.DefaultPortalRestoreTokenPath()
	if err != nil {
		t.Fatalf("DefaultPortalRestoreTokenPath: %v", err)
	}
	if err := config.SavePortalRestoreToken(tokPath, "tok-stale-1"); err != nil {
		t.Fatalf("SavePortalRestoreToken: %v", err)
	}

	core, _, _ := newV073TestEnv(t, config.ProviderMock, &fakeHealthyObserver{}, nil, nil, SessionCoreCallbacks{})
	// Changing AuthorizedDisplayIDs MUST clear stale restore token.
	cfg := core.Config()
	cfg.Share = config.NormalizeShareSelection([]string{"disp-2"})
	if _, _, err := core.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig(disp-2): %v", err)
	}
	if tok, err := config.LoadPortalRestoreToken(tokPath); err != nil || tok != "" {
		t.Fatalf("expected portal token cleared on AuthorizedDisplayIDs change, got %q err=%v", tok, err)
	}

	// Switching ShareMode to ShareDisabled MUST clear stale restore token.
	if err := config.SavePortalRestoreToken(tokPath, "tok-stale-2"); err != nil {
		t.Fatalf("SavePortalRestoreToken 2: %v", err)
	}
	cfg = core.Config()
	cfg.Share.DefaultShareMode = domain.ShareDisabled
	cfg.Share.AuthorizedDisplayIDs = nil
	if _, _, err := core.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig(ShareDisabled): %v", err)
	}
	if tok, err := config.LoadPortalRestoreToken(tokPath); err != nil || tok != "" {
		t.Fatalf("expected portal token cleared on ShareDisabled, got %q err=%v", tok, err)
	}
}
