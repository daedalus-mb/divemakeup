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

type orderedProbeObserver struct {
	onCapture func() error
}

func (o *orderedProbeObserver) CaptureDetailed(_ context.Context, _ ports.CaptureRequest) (observe.CaptureOutcome, error) {
	if o.onCapture != nil {
		if err := o.onCapture(); err != nil {
			return observe.CaptureOutcome{}, err
		}
	}
	return observe.CaptureOutcome{
		DisplayRevision: 1,
		Exclusion:       privacy.ExclusionVerified,
		Snapshot: domain.ObservationSnapshot{
			DisplayRevision: 1,
		},
	}, nil
}

func (o *orderedProbeObserver) DisplayRevision() uint64 { return 1 }
func (o *orderedProbeObserver) Close() error            { return nil }

func newV072TestCore(t *testing.T, obs DetailedObserver, cb SessionCoreCallbacks) (*SessionCore, *OverlayManager) {
	t.Helper()
	tmp := t.TempDir()
	cfgStore, err := config.NewStore(filepath.Join(tmp, "config.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ovMgr := NewOverlayManager(1, false)
	disp := tutor.OverlayGeometry{
		DisplayID:   "disp-1",
		LogicalSize: domain.Size{Width: 1280, Height: 720},
	}
	if _, err := ovMgr.BindDisplay(disp.DisplayID, disp.LogicalSize, domain.Point{}, 0); err != nil {
		t.Fatalf("BindDisplay: %v", err)
	}
	core := NewSessionCore(SessionCoreOptions{
		ConfigStore:    cfgStore,
		Observer:       obs,
		Permissions:    fakeGrantedPerms{},
		OverlayManager: ovMgr,
		HostOS:         "windows",
		ProviderBuilder: func(pol config.SessionPolicy, _ config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
			return &namedMockProvider{
				Provider: mockprov.NewProvider(mockprov.Options{}),
				name:     string(pol.Provider()),
			}, nil
		},
		Callbacks: cb,
	})
	t.Cleanup(func() { core.Close() })
	core.HandleDisplaysChanged([]tutor.OverlayGeometry{disp})
	cfg := core.Config()
	cfg.Provider.Active = config.ProviderMock
	cfg.Share = config.NormalizeShareSelection([]string{"disp-1"})
	if _, _, err := core.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	return core, ovMgr
}

func TestV072_NoABBADeadlockBetweenOpMuAndOverlaySubscriber(t *testing.T) {
	core, ovMgr := newV072TestCore(t, &fakeHealthyObserver{}, SessionCoreCallbacks{})
	st, ok := ovMgr.StoreFor("disp-1")
	if !ok || st == nil {
		t.Fatal("expected OverlayStore for disp-1")
	}

	var subCalls atomic.Int32
	unsub := st.Subscribe(func() {
		subCalls.Add(1)
		// Mirror pre-fix app.go:6020-6030 where the OverlayStore subscriber blocks
		// synchronously on the UI main thread which calls core.Config() (acquires opMu).
		// If SessionCore ever calls c.overlays.* while holding opMu, this deadlocks permanently.
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = core.Config()
		}()
		<-done
	})
	defer unsub()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		var wg sync.WaitGroup
		stopPatch := make(chan struct{})
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stopPatch:
					return
				default:
					_ = core.SaveUIPatch(func(u *config.UIConfig) {
						u.LiveBarCollapsed = !u.LiveBarCollapsed
					})
				}
			}
		}()
		defer func() {
			close(stopPatch)
			wg.Wait()
		}()

		for i := 0; i < 5; i++ {
			if err := core.StartLiveSession(ctx); err != nil {
				done <- err
				return
			}
			core.StopSession(control.StopSourceLiveBarButton, "deadlock regression stop")
		}
		done <- nil
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("StartLiveSession/StopSession failed: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("AB-BA deadlock detected between SessionCore.opMu and OverlayStore subscriber calling core.Config()")
	}
	if subCalls.Load() == 0 {
		t.Fatal("expected OverlayStore subscriber to be invoked at least once")
	}
}

func TestV072_PrepareLiveCaptureProtectionBeforeProbeAndRollback(t *testing.T) {
	t.Run("enables_before_probe_and_keeps_on_success", func(t *testing.T) {
		var mu sync.Mutex
		var events []string
		var core *SessionCore
		obs := &orderedProbeObserver{
			onCapture: func() error {
				mu.Lock()
				events = append(events, "capture")
				mu.Unlock()
				return nil
			},
		}
		core, _ = newV072TestCore(t, obs, SessionCoreCallbacks{
			OnPrepareLiveCaptureProtection: func(active bool) bool {
				mu.Lock()
				if active {
					events = append(events, "prepare:true")
				} else {
					events = append(events, "prepare:false")
				}
				mu.Unlock()
				return true
			},
		})
		if err := core.StartLiveSession(context.Background()); err != nil {
			t.Fatalf("StartLiveSession failed: %v", err)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(events) < 2 || events[0] != "prepare:true" || events[1] != "capture" {
			t.Fatalf("expected [prepare:true capture ...], got %v", events)
		}
		for _, ev := range events {
			if ev == "prepare:false" {
				t.Fatalf("unexpected rollback on successful StartLiveSession: %v", events)
			}
		}
	})

	t.Run("rolls_back_on_probe_failure", func(t *testing.T) {
		var mu sync.Mutex
		var events []string
		obs := &orderedProbeObserver{
			onCapture: func() error {
				mu.Lock()
				events = append(events, "capture")
				mu.Unlock()
				return errors.New("probe failure")
			},
		}
		core, _ := newV072TestCore(t, obs, SessionCoreCallbacks{
			OnPrepareLiveCaptureProtection: func(active bool) bool {
				mu.Lock()
				if active {
					events = append(events, "prepare:true")
				} else {
					events = append(events, "prepare:false")
				}
				mu.Unlock()
				return true
			},
		})
		if err := core.StartLiveSession(context.Background()); err == nil {
			t.Fatal("expected StartLiveSession error on probe failure")
		}
		mu.Lock()
		defer mu.Unlock()
		if len(events) != 3 || events[0] != "prepare:true" || events[1] != "capture" || events[2] != "prepare:false" {
			t.Fatalf("expected [prepare:true capture prepare:false], got %v", events)
		}
	})

	t.Run("keeps_protection_when_restart_probe_fails_with_active_live_session", func(t *testing.T) {
		var failProbe atomic.Bool
		var mu sync.Mutex
		var events []string
		obs := &orderedProbeObserver{
			onCapture: func() error {
				mu.Lock()
				events = append(events, "capture")
				mu.Unlock()
				if failProbe.Load() {
					return errors.New("second probe failure")
				}
				return nil
			},
		}
		core, _ := newV072TestCore(t, obs, SessionCoreCallbacks{
			OnPrepareLiveCaptureProtection: func(active bool) bool {
				mu.Lock()
				if active {
					events = append(events, "prepare:true")
				} else {
					events = append(events, "prepare:false")
				}
				mu.Unlock()
				return true
			},
		})
		if err := core.StartLiveSession(context.Background()); err != nil {
			t.Fatalf("initial StartLiveSession failed: %v", err)
		}
		mu.Lock()
		events = nil
		mu.Unlock()
		failProbe.Store(true)
		if err := core.StartLiveSession(context.Background()); err == nil {
			t.Fatal("expected second StartLiveSession error on probe failure")
		}
		mu.Lock()
		defer mu.Unlock()
		for _, ev := range events {
			if ev == "prepare:false" {
				t.Fatalf("must not drop protection while previous live session remains active: %v", events)
			}
		}
	})
}

func TestV072_SandboxAndShareDisabledDoNotPoisonLiveSharingProtection(t *testing.T) {
	var mu sync.Mutex
	var activePhaseStates []bool
	var core *SessionCore
	core, _ = newV072TestCore(t, &fakeHealthyObserver{}, SessionCoreCallbacks{
		OnPhaseChanged: func(phase control.SessionPhase, _ uint64) {
			if phase == control.SessionPhaseActive && core != nil {
				mu.Lock()
				activePhaseStates = append(activePhaseStates, core.IsLiveSharingSessionActive())
				mu.Unlock()
			}
		},
	})

	// 1. Offline sandbox must never report IsLiveSharingSessionActive() == true during OnPhaseChanged(Active).
	if err := core.StartSandboxSession(context.Background(), tutor.SandboxFlyerAnnotateID); err != nil {
		t.Fatalf("StartSandboxSession failed: %v", err)
	}
	if core.IsLiveSharingSessionActive() {
		t.Fatal("offline sandbox must report IsLiveSharingSessionActive() == false")
	}
	core.StopSession(control.StopSourceLiveBarButton, "stop sandbox")

	// 2. Live session with ShareDisabled must also report IsLiveSharingSessionActive() == false.
	cfg := core.Config()
	cfg.Share.DefaultShareMode = domain.ShareDisabled
	cfg.Share.AuthorizedDisplayIDs = nil
	if _, _, err := core.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig(ShareDisabled) failed: %v", err)
	}
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession(ShareDisabled) failed: %v", err)
	}
	if core.IsLiveSharingSessionActive() {
		t.Fatal("ShareDisabled live session must report IsLiveSharingSessionActive() == false")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(activePhaseStates) != 2 {
		t.Fatalf("expected 2 Active phase notifications, got %d (%v)", len(activePhaseStates), activePhaseStates)
	}
	for i, got := range activePhaseStates {
		if got {
			t.Fatalf("phase notification %d falsely reported IsLiveSharingSessionActive() == true", i)
		}
	}
}

func TestV072_StaleStopCannotClearNewerSessionSharingBorder(t *testing.T) {
	core, ovMgr := newV072TestCore(t, &fakeHealthyObserver{}, SessionCoreCallbacks{})
	st, ok := ovMgr.StoreFor("disp-1")
	if !ok || st == nil {
		t.Fatal("expected OverlayStore for disp-1")
	}

	// Simulate an older stop generating stopGen=1 while a newer start advances sharingStateGen to 2.
	stopGen := core.sharingStateGen.Add(1)
	startGen := core.sharingStateGen.Add(1)
	core.applySharingOverlayIfLatest(startGen, true, []string{"disp-1"})
	if !st.ShouldShow() {
		t.Fatal("expected newer startGen to illuminate sharing border")
	}
	// Delayed stale stop must be ignored and leave the newer session's border intact.
	core.applySharingOverlayIfLatest(stopGen, false, nil)
	if !st.ShouldShow() {
		t.Fatal("stale stopGen must not clear newer session sharing border")
	}
	// Current stopGen must clear the border cleanly.
	curStopGen := core.sharingStateGen.Add(1)
	core.applySharingOverlayIfLatest(curStopGen, false, nil)
	if st.ShouldShow() {
		t.Fatal("latest stopGen must clear sharing border")
	}
}

func TestV072_PrepareLiveCaptureProtectionTimeoutFailsClosed(t *testing.T) {
	var mu sync.Mutex
	var events []string
	var captureCalls atomic.Int32
	obs := &orderedProbeObserver{
		onCapture: func() error {
			captureCalls.Add(1)
			mu.Lock()
			events = append(events, "capture")
			mu.Unlock()
			return nil
		},
	}
	core, _ := newV072TestCore(t, obs, SessionCoreCallbacks{
		OnPrepareLiveCaptureProtection: func(active bool) bool {
			mu.Lock()
			if active {
				events = append(events, "prepare:true")
				mu.Unlock()
				return false
			}
			events = append(events, "prepare:false")
			mu.Unlock()
			return true
		},
	})
	if err := core.StartLiveSession(context.Background()); err == nil {
		t.Fatal("expected StartLiveSession to fail closed when OnPrepareLiveCaptureProtection(true) returns false")
	}
	if captureCalls.Load() != 0 {
		t.Fatalf("Observer.CaptureDetailed must NOT be called when pre-probe protection fails, got %d calls", captureCalls.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(events) != 2 || events[0] != "prepare:true" || events[1] != "prepare:false" {
		t.Fatalf("expected [prepare:true prepare:false], got %v", events)
	}
}
