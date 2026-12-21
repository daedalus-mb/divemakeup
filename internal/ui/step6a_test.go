package ui

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image/png"
	"math"
	"os"
	"path/filepath"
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
	"github.com/web-casa/divemakeup/internal/engine/tutor"
	"github.com/web-casa/divemakeup/internal/media"
	"github.com/web-casa/divemakeup/internal/platform/observe"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
)

type fakeSecretStore struct {
	mu   sync.Mutex
	vals map[config.SecretKey][]byte
}

func newFakeSecretStore() *fakeSecretStore {
	return &fakeSecretStore{vals: make(map[config.SecretKey][]byte)}
}

func (s *fakeSecretStore) Get(k config.SecretKey) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.vals[k]
	if !ok {
		return nil, config.ErrSecretNotFound
	}
	return append([]byte(nil), v...), nil
}

func (s *fakeSecretStore) Set(k config.SecretKey, v []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(v) == 0 {
		delete(s.vals, k)
		return nil
	}
	s.vals[k] = append([]byte(nil), v...)
	return nil
}

func (s *fakeSecretStore) Delete(k config.SecretKey) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.vals, k)
	return nil
}

func (s *fakeSecretStore) Has(k config.SecretKey) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.vals[k]
	return ok, nil
}

type fakePermInspector struct {
	snap control.PermissionSnapshot
}

func (p fakePermInspector) CheckAll() (control.PermissionSnapshot, error) { return p.snap, nil }

type fakeMic struct {
	mu          sync.Mutex
	started     int
	commits     int
	aborts      int
	activeSID   string
	activeEpoch uint64
}

func (m *fakeMic) Start(sessionID string, epoch uint64) error {
	m.mu.Lock()
	m.started++
	m.activeSID = sessionID
	m.activeEpoch = epoch
	m.mu.Unlock()
	return nil
}

func (m *fakeMic) StopAndCommit() ([]tutor.AudioFrame, error) {
	m.mu.Lock()
	sid := m.activeSID
	ep := m.activeEpoch
	m.activeSID = ""
	m.activeEpoch = 0
	m.commits++
	m.mu.Unlock()
	return []tutor.AudioFrame{{SessionID: sid, Epoch: ep, PCM16: make([]byte, 640)}}, nil
}

func (m *fakeMic) Abort() {
	m.mu.Lock()
	m.activeSID = ""
	m.activeEpoch = 0
	m.aborts++
	m.mu.Unlock()
}

func (m *fakeMic) Close() error { return nil }

type fakeClosableAudioSink struct {
	closed atomic.Bool
}

func (a *fakeClosableAudioSink) BeginTurn(uint64) error         { return nil }
func (a *fakeClosableAudioSink) PushPCM16(uint64, []byte) error { return nil }
func (a *fakeClosableAudioSink) FinishTurn(uint64)              {}
func (a *fakeClosableAudioSink) Interrupt(uint64) error         { return nil }
func (a *fakeClosableAudioSink) PlayedDuration() time.Duration  { return 0 }
func (a *fakeClosableAudioSink) Close() error                   { a.closed.Store(true); return nil }

type fakeDetailedObserver struct {
	mu        sync.Mutex
	exclusion privacy.ExclusionState
	polluted  bool
	capErr    error
	dispRev   uint64
}

func (o *fakeDetailedObserver) CaptureDetailed(_ context.Context, req ports.CaptureRequest) (observe.CaptureOutcome, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.dispRev == 0 {
		o.dispRev = 1
	}
	if o.capErr != nil {
		return observe.CaptureOutcome{
			Exclusion:       o.exclusion,
			SelfPollution:   privacy.SelfPollutionResult{Polluted: o.polluted},
			DisplayRevision: o.dispRev,
		}, o.capErr
	}
	obs, err := tutor.BuildSandboxObservation(tutor.SandboxFlyerAnnotateID, tutor.FlyerObservationOptions{
		SessionID:       req.SessionID,
		Epoch:           req.Epoch,
		DisplayRevision: o.dispRev,
		TargetRevision:  1,
	})
	if err != nil {
		return observe.CaptureOutcome{}, err
	}
	if len(req.AuthorizedDisplayIDs) > 0 && len(obs.Layout.Tiles) > 0 {
		obs.Layout.Tiles[0].DisplayID = req.AuthorizedDisplayIDs[0]
	}
	return observe.CaptureOutcome{
		Snapshot:        obs,
		Exclusion:       o.exclusion,
		SelfPollution:   privacy.SelfPollutionResult{Polluted: o.polluted},
		DisplayRevision: o.dispRev,
	}, nil
}

func (o *fakeDetailedObserver) DisplayRevision() uint64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.dispRev == 0 {
		return 1
	}
	return o.dispRev
}

func (o *fakeDetailedObserver) Close() error { return nil }

type countingProvider struct {
	realtime.Provider
	once    sync.Once
	onClose func()
}

func (p *countingProvider) Close() error {
	err := p.Provider.Close()
	p.once.Do(func() {
		if p.onClose != nil {
			p.onClose()
		}
	})
	return err
}

func TestSessionCoreReauthGateConcurrentStartAndInFlightTurn(t *testing.T) {
	dir := t.TempDir()
	cfgStore, err := config.NewStore(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	onbStore, err := config.NewOnboardingStore(filepath.Join(dir, "onboarding.json"))
	if err != nil {
		t.Fatalf("NewOnboardingStore: %v", err)
	}
	sec := newFakeSecretStore()
	obs := &fakeDetailedObserver{exclusion: privacy.ExclusionConfigured, dispRev: 1}
	audioSink := &fakeClosableAudioSink{}

	var issueMu sync.Mutex
	var issues []control.IssueCode
	var activeProviders atomic.Int32
	var maxConcurrentProviders atomic.Int32

	core := NewSessionCore(SessionCoreOptions{
		ConfigStore:     cfgStore,
		OnboardingStore: onbStore,
		Secrets:         sec,
		Observer:        obs,
		Audio:           audioSink,
		Permissions:     fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
		ProviderBuilder: func(policy config.SessionPolicy, _ config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
			cur := activeProviders.Add(1)
			for {
				prev := maxConcurrentProviders.Load()
				if cur <= prev || maxConcurrentProviders.CompareAndSwap(prev, cur) {
					break
				}
			}
			return &countingProvider{
				Provider: mockprov.NewProvider(mockprov.Options{ChunkDelay: 2 * time.Millisecond}),
				onClose:  func() { activeProviders.Add(-1) },
			}, nil
		},
		Callbacks: SessionCoreCallbacks{
			OnIssue: func(iss control.Issue) {
				issueMu.Lock()
				issues = append(issues, iss.Code)
				issueMu.Unlock()
			},
		},
	})

	core.HandleDisplaysChanged([]tutor.OverlayGeometry{
		{DisplayID: "disp-1", LogicalSize: domain.Size{Width: 1280, Height: 720}},
		{DisplayID: "disp-2", LogicalSize: domain.Size{Width: 1280, Height: 720}},
	})
	cfg := core.Config()
	cfg.Share = config.NormalizeShareSelection([]string{"disp-1"})
	if _, _, err := core.SaveConfig(cfg); err != nil {
		t.Fatalf("initial SaveConfig: %v", err)
	}
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession: %v", err)
	}

	// Non-sensitive budget change MUST NOT revoke the active live session (ZCode P2-4).
	nonSens := core.Config()
	nonSens.Budget.SoftCostWarningUSD = 2.50
	reauth, _, err := core.SaveConfig(nonSens)
	if err != nil || reauth {
		t.Fatalf("non-sensitive budget update should not trigger reauth: reauth=%v err=%v", reauth, err)
	}

	// Four-way race: in-flight turn + sensitive ShareMode change + two concurrent StartLiveSession calls (Pi P1-2).
	var wg sync.WaitGroup
	wg.Add(4)
	go func() {
		defer wg.Done()
		_, _ = core.SubmitTextTurn(context.Background(), "help me", domain.Point{})
	}()
	go func() {
		defer wg.Done()
		sens := core.Config()
		sens.Share = config.NormalizeShareSelection([]string{"disp-1", "disp-2"})
		_, _, _ = core.SaveConfig(sens)
	}()
	go func() {
		defer wg.Done()
		_ = core.StartLiveSession(context.Background())
	}()
	go func() {
		defer wg.Done()
		time.Sleep(1 * time.Millisecond)
		_ = core.StartLiveSession(context.Background())
	}()
	wg.Wait()

	if maxConcurrentProviders.Load() > 1 {
		t.Fatalf("transition gate failed: observed %d concurrent active providers (want <= 1)", maxConcurrentProviders.Load())
	}

	core.Close()
	if activeProviders.Load() != 0 {
		t.Fatalf("provider leak after Close(): activeProviders=%d", activeProviders.Load())
	}
	if !audioSink.closed.Load() {
		t.Fatal("SessionCore.Close() must close audio sink (Pi P2-4)")
	}
}

func TestSessionCorePTTLeaseMutualExclusionHardDurationAndCommitProvenance(t *testing.T) {
	dir := t.TempDir()
	cfgStore, _ := config.NewStore(filepath.Join(dir, "config.json"))
	mic := &fakeMic{}
	obs := &fakeDetailedObserver{exclusion: privacy.ExclusionConfigured, dispRev: 1}

	var nowMu sync.Mutex
	curNow := time.Date(2026, 12, 17, 3, 20, 0, 0, time.UTC)
	nowFn := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return curNow
	}

	var issueMu sync.Mutex
	var issues []control.IssueCode

	core := NewSessionCore(SessionCoreOptions{
		ConfigStore: cfgStore,
		Observer:    obs,
		Mic:         mic,
		Permissions: fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
		NowFn:       nowFn,
		Callbacks: SessionCoreCallbacks{
			OnIssue: func(iss control.Issue) {
				issueMu.Lock()
				issues = append(issues, iss.Code)
				issueMu.Unlock()
			},
		},
	})
	defer core.Close()

	core.HandleDisplaysChanged([]tutor.OverlayGeometry{
		{DisplayID: "disp-1", LogicalSize: domain.Size{Width: 1280, Height: 720}},
	})
	cfg := core.Config()
	cfg.Share = config.NormalizeShareSelection([]string{"disp-1"})
	cfg.Audio.MaxTogglePTTDurationSec = 5
	_, _, _ = core.SaveConfig(cfg)
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession: %v", err)
	}

	// 1. Real PTT turn MUST bind SessionID provenance and succeed end-to-end through TutorEngine (Pi P1-1)!
	tokLive, err := core.BeginPTT(PTTSourceLiveBar)
	if err != nil || tokLive == 0 {
		t.Fatalf("BeginPTT(LiveBar): tok=%d err=%v", tokLive, err)
	}
	turnID, committed, err := core.CommitPTT(context.Background(), PTTSourceLiveBar, tokLive)
	if err != nil || !committed || turnID == "" {
		t.Fatalf("expected valid LiveBar CommitPTT with bound SessionID, got turn=%q committed=%v err=%v", turnID, committed, err)
	}

	// Wait briefly for mock turn to complete so next turn is admitted cleanly.
	time.Sleep(40 * time.Millisecond)

	// 2. Global Toggle acquires lease; LiveBar conflict rejected; non-owner Commit & blur Abort are no-ops.
	tok, err := core.BeginPTT(PTTSourceGlobalToggle)
	if err != nil || tok == 0 {
		t.Fatalf("BeginPTT(GlobalToggle) failed: tok=%d err=%v", tok, err)
	}
	if _, err := core.BeginPTT(PTTSourceLiveBar); err != ErrPTTLeaseConflict {
		t.Fatalf("expected ErrPTTLeaseConflict for LiveBar during GlobalToggle, got %v", err)
	}
	if _, ok, _ := core.CommitPTT(context.Background(), PTTSourceLiveBar, 0); ok {
		t.Fatal("non-owner LiveBar CommitPTT must be a strict no-op")
	}
	if aborted := core.AbortPTT(PTTSourceLiveBar, 0, false); aborted {
		t.Fatal("LiveBar blur AbortPTT must NOT abort GlobalToggle lease")
	}

	// 3. Hard MaxDuration check inside CommitPTT MUST reject overdue Global Toggle even if AfterFunc hasn't fired (Pi P1-5)!
	nowMu.Lock()
	curNow = curNow.Add(6 * time.Second) // > 5s frozen MaxTogglePTTDurationSec
	nowMu.Unlock()
	if _, ok, err := core.CommitPTT(context.Background(), PTTSourceGlobalToggle, tok); ok || err != ErrPTTBlockedSafety {
		t.Fatalf("overdue Global Toggle CommitPTT must downgrade to Abort+ErrPTTBlockedSafety, got ok=%v err=%v", ok, err)
	}

	// 4. Atomic watchdog expiration also aborts cleanly with IssueTogglePTTTimeout.
	tok2, err := core.BeginPTT(PTTSourceGlobalToggle)
	if err != nil {
		t.Fatalf("second BeginPTT(GlobalToggle): %v", err)
	}
	core.onToggleWatchdogExpired(tok2, core.pttWatchdogSeq)
	if core.PTTLeaseSnapshot().Active {
		t.Fatal("lease should be inactive after atomic watchdog expiration")
	}
	issueMu.Lock()
	timeoutCount := 0
	for _, c := range issues {
		if c == control.IssueTogglePTTTimeout {
			timeoutCount++
		}
	}
	issueMu.Unlock()
	if timeoutCount < 2 {
		t.Fatalf("expected >=2 IssueTogglePTTTimeout issues (CommitPTT overdue + watchdog), got %d (%v)", timeoutCount, issues)
	}

	// 5. Concurrent single-slot race across 4 goroutines -> strictly 1 active owner acquires and commits (Pi P2-9).
	var wg sync.WaitGroup
	var attemptWg sync.WaitGroup
	var begunCount atomic.Int32
	var conflictCount atomic.Int32
	var totalCommits atomic.Int32
	barrier := make(chan struct{})
	allAttempted := make(chan struct{})
	attemptWg.Add(4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-barrier
			src := PTTSourceLiveBar
			if idx%2 == 1 {
				src = PTTSourceGlobalToggle
			}
			tk, e := core.BeginPTT(src)
			if e == nil {
				begunCount.Add(1)
				attemptWg.Done()
				<-allAttempted
				if _, ok, _ := core.CommitPTT(context.Background(), src, tk); ok {
					totalCommits.Add(1)
				}
				return
			}
			if errors.Is(e, ErrPTTLeaseConflict) {
				conflictCount.Add(1)
			}
			attemptWg.Done()
		}(i)
	}
	close(barrier)
	attemptWg.Wait()
	close(allAttempted)
	wg.Wait()
	if begunCount.Load() != 1 || conflictCount.Load() != 3 || totalCommits.Load() > 1 {
		t.Fatalf("simultaneous PTT race invariant failed: begun=%d conflicts=%d commits=%d", begunCount.Load(), conflictCount.Load(), totalCommits.Load())
	}
}

func makeTonePCM16(amp float64) []byte {
	// 20ms @ 16kHz mono = 320 samples = 640 bytes
	buf := make([]byte, 640)
	for i := 0; i < 320; i++ {
		v := math.Sin(2*math.Pi*440*float64(i)/16000.0) * amp
		s16 := int16(math.Round(v * 32767.0))
		binary.LittleEndian.PutUint16(buf[i*2:], uint16(s16))
	}
	return buf
}

func TestSessionCoreHandsFreeEchoGateEndToEnd(t *testing.T) {
	obs := &fakeDetailedObserver{exclusion: privacy.ExclusionConfigured, dispRev: 1}
	clk := media.NewPlaybackClock(1, media.DefaultMixerLatency, media.DefaultEchoTailSuppression, time.Now)

	core := NewSessionCore(SessionCoreOptions{
		Observer:      obs,
		PlaybackClock: clk,
		Permissions:   fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
	})
	defer core.Close()

	core.HandleDisplaysChanged([]tutor.OverlayGeometry{
		{DisplayID: "disp-1", LogicalSize: domain.Size{Width: 1280, Height: 720}},
	})
	cfg := core.Config()
	cfg.Share = config.NormalizeShareSelection([]string{"disp-1"})
	cfg.Audio.MicEnabled = true
	cfg.Audio.HandsFreeEnabled = true
	cfg.Audio.OutputRoute = config.AudioRouteHeadphones
	_, _, _ = core.SaveConfig(cfg)
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession: %v", err)
	}

	ep := core.epochs.Current()
	loud := makeTonePCM16(0.25)
	quiet := makeTonePCM16(0.001)

	// Feed 12 loud frames (240ms >= 160ms min utterance) + 26 quiet frames (520ms >= 500ms end silence) -> submits turn!
	var submittedTurn string
	for i := 0; i < 12; i++ {
		_, tid, err := core.FeedHandsFreeFrame(context.Background(), ep, loud)
		if err != nil {
			t.Fatalf("loud frame %d err: %v", i, err)
		}
		if tid != "" {
			submittedTurn = tid
		}
	}
	for i := 0; i < 26 && submittedTurn == ""; i++ {
		_, tid, err := core.FeedHandsFreeFrame(context.Background(), ep, quiet)
		if err != nil {
			t.Fatalf("quiet frame %d err: %v", i, err)
		}
		if tid != "" {
			submittedTurn = tid
		}
	}
	if submittedTurn == "" {
		t.Fatal("expected Hands-Free EchoGate+EnergyVAD to submit a valid turn on VADSpeechEnded")
	}
}

func TestSessionCoreTopologyDisappearanceAndProductionExclusionLoop(t *testing.T) {
	obs := &fakeDetailedObserver{exclusion: privacy.ExclusionConfigured, dispRev: 1}
	var issueMu sync.Mutex
	var issues []control.IssueCode

	core := NewSessionCore(SessionCoreOptions{
		Observer:    obs,
		Permissions: fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
		Callbacks: SessionCoreCallbacks{
			OnIssue: func(iss control.Issue) {
				issueMu.Lock()
				issues = append(issues, iss.Code)
				issueMu.Unlock()
			},
		},
	})
	defer core.Close()

	core.HandleDisplaysChanged([]tutor.OverlayGeometry{
		{DisplayID: "disp-1", LogicalSize: domain.Size{Width: 1280, Height: 720}},
		{DisplayID: "disp-2", LogicalSize: domain.Size{Width: 1280, Height: 720}},
	})
	cfg := core.Config()
	cfg.Share = config.NormalizeShareSelection([]string{"disp-1"})
	_, _, _ = core.SaveConfig(cfg)
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession: %v", err)
	}
	if st := core.ExclusionHealth().Snapshot().State; st != privacy.HealthHealthy {
		t.Fatalf("expected HealthHealthy after verification probe, got %s", st)
	}

	prevRev, _ := core.overlays.CurrentRevisions()
	nextRev, stopped := core.HandleDisplaysChanged([]tutor.OverlayGeometry{
		{DisplayID: "disp-2", LogicalSize: domain.Size{Width: 1280, Height: 720}},
	})
	if !stopped || nextRev <= prevRev {
		t.Fatalf("expected session stopped and DisplayRevision incremented: stopped=%v prev=%d next=%d", stopped, prevRev, nextRev)
	}
	if _, active := core.ActivePolicy(); active {
		t.Fatal("active policy must be cleared after pinned display disappearance")
	}
	if core.ExclusionHealth().CanUpload() {
		t.Fatal("ExclusionHealth must require re-verification after topology change")
	}

	issueMu.Lock()
	foundNoDisp := false
	for _, c := range issues {
		if c == control.IssueNoAuthorizedDisplay {
			foundNoDisp = true
		}
	}
	issueMu.Unlock()
	if !foundNoDisp {
		t.Fatalf("expected IssueNoAuthorizedDisplay after pinned display disconnect, got %v", issues)
	}

	obs.mu.Lock()
	obs.exclusion = privacy.ExclusionFailed
	obs.capErr = privacy.ErrExclusionFailed
	obs.mu.Unlock()
	cfg2 := core.Config()
	cfg2.Share = config.NormalizeShareSelection([]string{"disp-2"})
	_, _, _ = core.SaveConfig(cfg2)
	if err := core.StartLiveSession(context.Background()); err == nil {
		t.Fatal("expected StartLiveSession to fail closed when ExclusionFailed")
	}
	if st := core.ExclusionHealth().Snapshot().State; st != privacy.HealthBlocked {
		t.Fatalf("expected HealthBlocked on ExclusionFailed, got %s", st)
	}
}

func TestSessionCoreAllThreeSandboxesEndToEndAndReadOnlyGrading(t *testing.T) {
	dir := t.TempDir()
	onbStore, _ := config.NewOnboardingStore(filepath.Join(dir, "onboarding.json"))

	core := NewSessionCore(SessionCoreOptions{
		OnboardingStore: onbStore,
	})
	defer core.Close()

	for _, spec := range tutor.AllSandboxes() {
		if err := core.StartSandboxSession(context.Background(), spec.ID); err != nil {
			t.Fatalf("StartSandboxSession(%s): %v", spec.ID, err)
		}
		if _, err := core.SubmitTextTurn(context.Background(), spec.PromptEN, domain.Point{}); err != nil {
			t.Fatalf("SubmitTextTurn(%s): %v", spec.ID, err)
		}

		deadline := time.Now().Add(3 * time.Second)
		passed := false
		for time.Now().Before(deadline) {
			// Poll pure read-only GradeSandbox without inflating attempts or disk writes (Pi P2-9).
			if res := core.GradeSandbox(spec.ID, domain.Point{}); res.Passed {
				passed = true
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if !passed {
			t.Fatalf("sandbox %s did not pass deterministic verification via MockProvider", spec.ID)
		}
	}

	// Wait briefly for OnTurnComplete callback to persist the 3rd sandbox once.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if st := core.OnboardingState(); len(st.CompletedSandboxes) == 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	reloaded, _, err := onbStore.Load()
	if err != nil {
		t.Fatalf("reload onboarding store: %v", err)
	}
	if len(reloaded.CompletedSandboxes) != 3 {
		t.Fatalf("expected all 3 sandboxes persisted in onboarding.json, got %v", reloaded.CompletedSandboxes)
	}
}

func TestSmokeExitAndProviderOverrideNeverOverwriteUserConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	st, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	orig := config.DefaultConfig()
	orig.Provider.Active = config.ProviderGemini
	orig.Share = config.NormalizeShareSelection([]string{"disp-user-pinned"})
	if err := st.Save(orig); err != nil {
		t.Fatalf("Save orig: %v", err)
	}

	// 1. --smoke-exit MUST NOT touch user's config.json (Pi P1-4).
	smokeApp := NewDesktopAppWithOptions(DesktopAppOptions{
		ConfigPath: cfgPath,
		SmokeExit:  true,
	})
	smokeApp.Close()

	afterSmoke, err := st.Load()
	if err != nil {
		t.Fatalf("Load after smoke: %v", err)
	}
	if afterSmoke.Config.Provider.Active != config.ProviderGemini || len(afterSmoke.Config.Share.AuthorizedDisplayIDs) != 1 || afterSmoke.Config.Share.AuthorizedDisplayIDs[0] != "disp-user-pinned" {
		t.Fatalf("--smoke-exit mutated user config.json: %+v", afterSmoke.Config)
	}

	// 2. --provider override MUST be ephemeral in memory only (Pi P1-4).
	ovApp := NewDesktopAppWithOptions(DesktopAppOptions{
		ConfigPath:       cfgPath,
		ProviderOverride: "mock",
	})
	if ovApp.Core.Config().Provider.Active != config.ProviderMock {
		t.Fatalf("expected in-memory provider override mock, got %q", ovApp.Core.Config().Provider.Active)
	}
	ovApp.Close()

	afterOv, err := st.Load()
	if err != nil {
		t.Fatalf("Load after override: %v", err)
	}
	if afterOv.Config.Provider.Active != config.ProviderGemini {
		t.Fatalf("--provider override persisted to user config.json: got %q", afterOv.Config.Provider.Active)
	}
}

func TestUIDispatcherBuffersUntilContextReady(t *testing.T) {
	disp := NewUIDispatcher()
	defer disp.Close()

	var order []int
	disp.Post(WindowRoleLiveBar, func() { order = append(order, 1) })
	disp.Post(WindowRoleLiveBar, func() { order = append(order, 2) })
	if got := disp.PendingCount(WindowRoleLiveBar); got != 2 {
		t.Fatalf("expected 2 buffered callbacks before mount, got %d", got)
	}

	tester := mygoui.NewTester(func() {
		disp.RegisterContext(WindowRoleLiveBar, mygoui.Current())
		mygoui.Text("ready")
	}, 320, 80)
	defer tester.Close()
	tester.Frame()

	if got := disp.PendingCount(WindowRoleLiveBar); got != 0 {
		t.Fatalf("expected 0 pending after RegisterContext, got %d", got)
	}
	if len(order) != 2 || order[0] != 1 || order[1] != 2 {
		t.Fatalf("expected FIFO replay [1 2], got %v", order)
	}
}

func TestHeadlessSettingsOnboardingLiveBarAndTrayIcon(t *testing.T) {
	// 1. Verify procedural 32x32 Retina template PNG tray icon decodes cleanly.
	iconPNG, err := GenerateTrayIconPNG()
	if err != nil {
		t.Fatalf("GenerateTrayIconPNG: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(iconPNG))
	if err != nil {
		t.Fatalf("png.Decode tray icon: %v", err)
	}
	if img.Bounds().Dx() != 32 || img.Bounds().Dy() != 32 {
		t.Fatalf("expected 32x32 Retina tray icon, got %dx%d", img.Bounds().Dx(), img.Bounds().Dy())
	}

	// 2. Verify Settings write-only key clearing, Checkbox Watch interaction, and zero leakage into config.json.
	dir := t.TempDir()
	cfgStore, _ := config.NewStore(filepath.Join(dir, "config.json"))
	sec := newFakeSecretStore()
	sharedLang := mygoui.NewSignal(LangZH)
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderGemini

	st := NewSettingsState(sharedLang, cfg, false, []DisplayChoice{{ID: "disp-1", Label: "Main Display", Primary: true}})
	var zeroedBuf []byte
	st.OnSaveKey = func(key config.SecretKey, raw []byte) error {
		zeroedBuf = raw
		return sec.Set(key, raw)
	}
	st.OnSaveConfig = func(c config.Config) error { return cfgStore.Save(c) }

	settingsTester := mygoui.NewTester(func() { RenderSettings(st) }, 920, 640)
	defer settingsTester.Close()
	settingsTester.Frame()

	// Switch to Screen & Permissions tab and click display card to verify ShareConfig updates!
	if err := settingsTester.Click("屏幕与权限"); err != nil {
		t.Fatalf("switch to Screen & Permissions tab: %v", err)
	}
	settingsTester.Frame()
	if err := settingsTester.Click("Main Display"); err != nil {
		t.Fatalf("click Main Display card: %v", err)
	}
	settingsTester.Frame()
	if sh := st.currentShareConfig(); sh.DefaultShareMode != domain.SharePinnedDisplay || len(sh.AuthorizedDisplayIDs) != 1 || sh.AuthorizedDisplayIDs[0] != "disp-1" {
		t.Fatalf("checkbox Watch did not authorize disp-1: %+v", sh)
	}

	canaryKey := "AIzaSy-SETTINGS-CANARY-SECRET-42"
	st.KeyDraft.Set(canaryKey)
	if err := st.SaveAPIKeyFromDraft(); err != nil {
		t.Fatalf("SaveAPIKeyFromDraft: %v", err)
	}
	if st.KeyDraft.Get() != "" {
		t.Fatalf("KeyDraft Signal MUST be cleared immediately after save, got %q", st.KeyDraft.Get())
	}
	for i, b := range zeroedBuf {
		if b != 0 {
			t.Fatalf("temporary key buffer byte %d was not zeroed by config.ZeroBytes", i)
		}
	}
	builtCfg, err := st.BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig: %v", err)
	}
	if err := cfgStore.Save(builtCfg); err != nil {
		t.Fatalf("Save config.json: %v", err)
	}
	rawCfg, _ := os.ReadFile(cfgStore.Path())
	if strings.Contains(string(rawCfg), canaryKey) {
		t.Fatal("LEAK: canary API key appeared in config.json")
	}

	// 3. Verify headless Onboarding 5-step rendering.
	onbSt := NewOnboardingUIState(sharedLang, control.DefaultOnboardingState(), control.PermissionSnapshot{
		ScreenRecording: "not_determined",
		Microphone:      "not_determined",
	})
	onbTester := mygoui.NewTester(func() { RenderOnboarding(onbSt) }, 560, 480)
	defer onbTester.Close()
	for _, step := range []control.OnboardingStep{
		control.OnboardingStepWelcome,
		control.OnboardingStepPermissions,
		control.OnboardingStepProviderSetup,
		control.OnboardingStepPractice,
		control.OnboardingStepComplete,
	} {
		onbSt.Step.Set(step)
		onbTester.Frame()
	}

	// 4. Verify LiveBar split Interrupt/Stop + Issue banner + language toggle preserves SafetyPaused (Pi P2-9).
	lb := NewLiveBarStateWithLang(sharedLang, 1)
	lbTester := mygoui.NewTester(func() { RenderLiveBar(lb) }, 560, 440)
	defer lbTester.Close()
	lb.SetPhase(control.SessionPhaseStoppedForSafety)
	iss := control.NewIssue(control.IssueSensitiveWindowPaused)
	lb.SetIssue(&iss)
	lbTester.Frame()
	if err := lbTester.Click("更多"); err != nil {
		t.Fatalf("open More menu for language toggle: %v", err)
	}
	lbTester.Frame()
	if err := lbTester.Click("Switch to English"); err != nil {
		t.Fatalf("click EN language toggle: %v", err)
	}
	lbTester.Frame()
	if lb.StatusText.Get() != copyFor(LangEN).ModeSafetyStop {
		t.Fatalf("language toggle overwrote SafetyPaused status text: got %q want %q", lb.StatusText.Get(), copyFor(LangEN).ModeSafetyStop)
	}
}
