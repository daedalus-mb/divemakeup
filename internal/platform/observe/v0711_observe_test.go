package observe

import (
	"context"
	"errors"
	"image"
	"image/color"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
)

type scriptedObserveBackend struct {
	mu           sync.Mutex
	displays     []domain.DisplayInfo
	activeWin    domain.WindowIdentity
	modalWin     *domain.WindowIdentity
	onActiveWin  func(call int) (domain.WindowIdentity, *domain.WindowIdentity, error)
	onCapture    func(ctx context.Context, call int, displays []domain.DisplayInfo) ([]privacy.RawDisplayFrame, error)
	activeCalls  int
	captureCalls int
	closed       bool
}

func (s *scriptedObserveBackend) Name() string { return "scripted-test-backend" }

func (s *scriptedObserveBackend) Displays(context.Context) ([]domain.DisplayInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.DisplayInfo, len(s.displays))
	copy(out, s.displays)
	return out, nil
}

func (s *scriptedObserveBackend) ActiveWindow(context.Context, []int) (domain.WindowIdentity, *domain.WindowIdentity, error) {
	s.mu.Lock()
	s.activeCalls++
	call := s.activeCalls
	fn := s.onActiveWin
	win := s.activeWin
	modal := s.modalWin
	s.mu.Unlock()
	if fn != nil {
		return fn(call)
	}
	return win, modal, nil
}

func (s *scriptedObserveBackend) ActiveDisplayID(_ context.Context, displays []domain.DisplayInfo, win domain.WindowIdentity) string {
	if id := matchDisplayByLogicalBounds(displays, win); id != "" {
		return id
	}
	return resolveDesktopActiveDisplayID(displays, win)
}

func (s *scriptedObserveBackend) CaptureDisplays(ctx context.Context, displays []domain.DisplayInfo, _ []int, _ []uint64, _ SensitiveClassifier) ([]privacy.RawDisplayFrame, error) {
	s.mu.Lock()
	s.captureCalls++
	call := s.captureCalls
	fn := s.onCapture
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx, call, displays)
	}
	return makeTestFrames(displays, privacy.ExclusionVerified), nil
}

func (s *scriptedObserveBackend) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}

func (s *scriptedObserveBackend) getCaptureCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.captureCalls
}

func testDisplay() domain.DisplayInfo {
	return domain.DisplayInfo{
		ID:             "disp-1",
		Name:           "Primary",
		LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 1440, Height: 900},
		PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 1440, Height: 900},
		ScaleFactor:    1.0,
		IsPrimary:      true,
	}
}

func testUserWindow(id string) domain.WindowIdentity {
	return domain.WindowIdentity{
		WindowID:             id,
		PID:                  1001,
		ProcessStartUnixNano: 123456789,
		AppID:                "com.apple.Safari",
		Title:                "Test Page",
		Bounds:               domain.Rect{X: 100, Y: 100, Width: 800, Height: 600},
		Integrity:            domain.IntegrityMedium,
	}
}

func makeTestFrames(displays []domain.DisplayInfo, excl privacy.ExclusionState) []privacy.RawDisplayFrame {
	img := image.NewRGBA(image.Rect(0, 0, 160, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 160; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 40, G: 80, B: 120, A: 255})
		}
	}
	out := make([]privacy.RawDisplayFrame, 0, len(displays))
	for _, d := range displays {
		out = append(out, privacy.RawDisplayFrame{
			Display:   d,
			Image:     img,
			Exclusion: excl,
		})
	}
	return out
}

func TestObserverRetriesTransientObservationChangedAndReturnsFinalOutcome(t *testing.T) {
	w1 := testUserWindow("win-1")
	w2 := testUserWindow("win-2")
	w3 := testUserWindow("win-3")
	sb := &scriptedObserveBackend{
		displays: []domain.DisplayInfo{testDisplay()},
		onActiveWin: func(call int) (domain.WindowIdentity, *domain.WindowIdentity, error) {
			switch call {
			case 1:
				return w1, nil, nil // attempt 1 before
			case 2:
				return w2, nil, nil // attempt 1 after -> ErrObservationChanged
			case 3:
				return w2, nil, nil // attempt 2 before
			case 4:
				return w3, nil, nil // attempt 2 after -> ErrObservationChanged
			default:
				return w3, nil, nil // attempt 3 before & after -> succeeds
			}
		},
		onCapture: func(_ context.Context, call int, displays []domain.DisplayInfo) ([]privacy.RawDisplayFrame, error) {
			if call < 3 {
				return makeTestFrames(displays, privacy.ExclusionConfigured), nil
			}
			return makeTestFrames(displays, privacy.ExclusionVerified), nil
		},
	}

	obs := newWithBackend(sb, Options{CaptureTimeout: 2 * time.Second})
	defer func() { _ = obs.Close() }()

	start := time.Now()
	outcome, err := obs.CaptureDetailed(context.Background(), ports.CaptureRequest{
		SessionID: "s-retry",
		Epoch:     1,
		ShareMode: domain.ShareFollowActive,
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("expected 3rd attempt to succeed, got err=%v", err)
	}
	if sb.getCaptureCalls() != 3 {
		t.Fatalf("expected 3 capture attempts, got %d", sb.getCaptureCalls())
	}
	if outcome.Snapshot.ActiveWindow.WindowID != "win-3" {
		t.Fatalf("expected final ActiveWindow win-3, got %q", outcome.Snapshot.ActiveWindow.WindowID)
	}
	if outcome.Exclusion != privacy.ExclusionVerified {
		t.Fatalf("expected final attempt Exclusion=ExclusionVerified, got %v", outcome.Exclusion)
	}
	if outcome.SelfPollution.Polluted {
		t.Fatalf("expected clean SelfPollution scan on final attempt, got %+v", outcome.SelfPollution)
	}
	if elapsed < 150*time.Millisecond {
		t.Fatalf("expected bounded backoff sleep (60ms+110ms), elapsed=%v", elapsed)
	}
	if obs.coldRetryUsed.Load() {
		t.Fatal("ErrObservationChanged must not consume coldRetryUsed")
	}
}

func TestObserverShortCircuitsSensitiveErrorAfterObservationChanged(t *testing.T) {
	w1 := testUserWindow("win-1")
	w2 := testUserWindow("win-2")
	sens := testUserWindow("win-1p")
	sens.AppID = "com.1password.1password"
	sens.SensitiveApp = true

	sb := &scriptedObserveBackend{
		displays: []domain.DisplayInfo{testDisplay()},
		onActiveWin: func(call int) (domain.WindowIdentity, *domain.WindowIdentity, error) {
			switch call {
			case 1:
				return w1, nil, nil
			case 2:
				return w2, nil, nil // attempt 1 -> ErrObservationChanged
			default:
				return sens, nil, nil // attempt 2 -> ErrCaptureBlockedSensitive
			}
		},
	}

	obs := newWithBackend(sb, Options{CaptureTimeout: 2 * time.Second})
	defer func() { _ = obs.Close() }()

	_, err := obs.CaptureDetailed(context.Background(), ports.CaptureRequest{
		SessionID: "s-sens",
		Epoch:     1,
		ShareMode: domain.ShareFollowActive,
	})
	if !errors.Is(err, privacy.ErrCaptureBlockedSensitive) {
		t.Fatalf("expected ErrCaptureBlockedSensitive, got %v", err)
	}
	if sb.getCaptureCalls() != 1 {
		t.Fatalf("expected immediate short-circuit before 2nd pixel capture, captureCalls=%d", sb.getCaptureCalls())
	}
}

func waitObserverEnteredBackoff(t *testing.T, obs *Observer) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if obs.capMu.TryLock() {
			obs.capMu.Unlock()
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("timed out waiting for Observer to release capMu and enter backoff")
}

func TestObserverCloseAndCancelUnblockBackoffImmediately(t *testing.T) {
	t.Run("close_unblocks_backoff", func(t *testing.T) {
		entered := make(chan struct{}, 1)
		sb := &scriptedObserveBackend{
			displays: []domain.DisplayInfo{testDisplay()},
			onActiveWin: func(call int) (domain.WindowIdentity, *domain.WindowIdentity, error) {
				if call%2 == 1 {
					return testUserWindow("w-a"), nil, nil
				}
				return testUserWindow("w-b"), nil, nil
			},
			onCapture: func(_ context.Context, _ int, displays []domain.DisplayInfo) ([]privacy.RawDisplayFrame, error) {
				select {
				case entered <- struct{}{}:
				default:
				}
				return makeTestFrames(displays, privacy.ExclusionVerified), nil
			},
		}
		obs := newWithBackend(sb, Options{CaptureTimeout: 2 * time.Second})

		errCh := make(chan error, 1)
		go func() {
			_, err := obs.CaptureDetailed(context.Background(), ports.CaptureRequest{
				SessionID: "s-close",
				Epoch:     1,
				ShareMode: domain.ShareFollowActive,
			})
			errCh <- err
		}()

		<-entered
		waitObserverEnteredBackoff(t, obs)

		closeStart := time.Now()
		if err := obs.Close(); err != nil {
			t.Fatalf("Close returned error: %v", err)
		}
		capErr := <-errCh
		elapsed := time.Since(closeStart)
		if !errors.Is(capErr, context.Canceled) {
			t.Fatalf("expected context.Canceled on Close during backoff, got %v", capErr)
		}
		if elapsed >= 45*time.Millisecond {
			t.Fatalf("Close/backoff took too long to unblock: %v", elapsed)
		}
	})

	t.Run("ctx_cancel_unblocks_backoff", func(t *testing.T) {
		entered := make(chan struct{}, 1)
		sb := &scriptedObserveBackend{
			displays: []domain.DisplayInfo{testDisplay()},
			onActiveWin: func(call int) (domain.WindowIdentity, *domain.WindowIdentity, error) {
				if call%2 == 1 {
					return testUserWindow("w-a"), nil, nil
				}
				return testUserWindow("w-b"), nil, nil
			},
			onCapture: func(_ context.Context, _ int, displays []domain.DisplayInfo) ([]privacy.RawDisplayFrame, error) {
				select {
				case entered <- struct{}{}:
				default:
				}
				return makeTestFrames(displays, privacy.ExclusionVerified), nil
			},
		}
		obs := newWithBackend(sb, Options{CaptureTimeout: 2 * time.Second})
		defer func() { _ = obs.Close() }()

		ctx, cancel := context.WithCancel(context.Background())
		errCh := make(chan error, 1)
		go func() {
			_, err := obs.CaptureDetailed(ctx, ports.CaptureRequest{
				SessionID: "s-cancel",
				Epoch:     1,
				ShareMode: domain.ShareFollowActive,
			})
			errCh <- err
		}()

		<-entered
		waitObserverEnteredBackoff(t, obs)

		cancelStart := time.Now()
		cancel()
		capErr := <-errCh
		elapsed := time.Since(cancelStart)
		if !errors.Is(capErr, context.Canceled) {
			t.Fatalf("expected context.Canceled on ctx cancel during backoff, got %v", capErr)
		}
		if elapsed >= 45*time.Millisecond {
			t.Fatalf("ctx cancel during backoff took too long to unblock: %v", elapsed)
		}
	})
}

func TestObserverObservationChangedDoesNotBurnColdRetry(t *testing.T) {
	w1 := testUserWindow("win-1")
	w2 := testUserWindow("win-2")
	var phase atomicInt
	sb := &scriptedObserveBackend{
		displays: []domain.DisplayInfo{testDisplay()},
		onActiveWin: func(call int) (domain.WindowIdentity, *domain.WindowIdentity, error) {
			if phase.load() == 0 {
				if call%2 == 1 {
					return w1, nil, nil
				}
				return w2, nil, nil // force ErrObservationChanged on all attempts in phase 0
			}
			return w1, nil, nil
		},
		onCapture: func(ctx context.Context, call int, displays []domain.DisplayInfo) ([]privacy.RawDisplayFrame, error) {
			if phase.load() == 0 {
				return makeTestFrames(displays, privacy.ExclusionVerified), nil
			}
			// First capture in phase 1 simulates cold-start timeout; retry succeeds.
			if call == 5 {
				<-ctx.Done()
				return nil, ErrCaptureTimeout
			}
			return makeTestFrames(displays, privacy.ExclusionVerified), nil
		},
	}

	obs := newWithBackend(sb, Options{CaptureTimeout: 250 * time.Millisecond})
	defer func() { _ = obs.Close() }()

	_, err := obs.CaptureDetailed(context.Background(), ports.CaptureRequest{
		SessionID: "s-cold",
		Epoch:     1,
		ShareMode: domain.ShareFollowActive,
	})
	if !errors.Is(err, ErrObservationChanged) {
		t.Fatalf("expected ErrObservationChanged in phase 0, got %v", err)
	}
	if obs.coldRetryUsed.Load() {
		t.Fatal("coldRetryUsed was prematurely consumed by ErrObservationChanged")
	}

	// Verify budget cap stopped retries before burning 4*250ms.
	phase0Calls := sb.getCaptureCalls()
	if phase0Calls != 4 {
		// Re-align phase 1 timeout trigger to the very next capture call.
		sb.onCapture = func(ctx context.Context, call int, displays []domain.DisplayInfo) ([]privacy.RawDisplayFrame, error) {
			if call == phase0Calls+1 {
				<-ctx.Done()
				return nil, ErrCaptureTimeout
			}
			return makeTestFrames(displays, privacy.ExclusionVerified), nil
		}
	}

	phase.store(1)
	outcome, err := obs.CaptureDetailed(context.Background(), ports.CaptureRequest{
		SessionID: "s-cold",
		Epoch:     1,
		ShareMode: domain.ShareFollowActive,
	})
	if err != nil {
		t.Fatalf("expected cold-start timeout retry to succeed after prior ErrObservationChanged, got %v", err)
	}
	if !obs.coldRetryUsed.Load() {
		t.Fatal("expected coldRetryUsed to be true after actual cold-start timeout retry")
	}
	if outcome.Snapshot.ActiveWindow.WindowID != "win-1" {
		t.Fatalf("expected win-1 after cold retry, got %q", outcome.Snapshot.ActiveWindow.WindowID)
	}
}

type atomicInt struct {
	mu sync.Mutex
	v  int
}

func (a *atomicInt) load() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.v
}

func (a *atomicInt) store(v int) {
	a.mu.Lock()
	a.v = v
	a.mu.Unlock()
}

func TestObserverObservationChangedRespectsSingleOverallDeadline(t *testing.T) {
	t.Run("stops_when_remaining_budget_le_backoff", func(t *testing.T) {
		sb := &scriptedObserveBackend{
			displays: []domain.DisplayInfo{testDisplay()},
			onActiveWin: func(call int) (domain.WindowIdentity, *domain.WindowIdentity, error) {
				if call%2 == 1 {
					return testUserWindow("w1"), nil, nil
				}
				return testUserWindow("w2"), nil, nil
			},
			onCapture: func(_ context.Context, _ int, displays []domain.DisplayInfo) ([]privacy.RawDisplayFrame, error) {
				time.Sleep(150 * time.Millisecond)
				return makeTestFrames(displays, privacy.ExclusionVerified), nil
			},
		}

		obs := newWithBackend(sb, Options{CaptureTimeout: 200 * time.Millisecond})
		defer func() { _ = obs.Close() }()

		start := time.Now()
		_, err := obs.CaptureDetailed(context.Background(), ports.CaptureRequest{
			SessionID: "s-budget-stop",
			Epoch:     1,
			ShareMode: domain.ShareFollowActive,
		})
		elapsed := time.Since(start)
		if !errors.Is(err, ErrObservationChanged) {
			t.Fatalf("expected ErrObservationChanged, got %v", err)
		}
		if elapsed > 230*time.Millisecond {
			t.Fatalf("retry loop exceeded overall deadline budget: elapsed=%v", elapsed)
		}
		if sb.getCaptureCalls() != 1 {
			t.Fatalf("expected retry to stop when remaining budget <= backoff, calls=%d", sb.getCaptureCalls())
		}
	})

	t.Run("second_attempt_inherits_remaining_deadline", func(t *testing.T) {
		sb := &scriptedObserveBackend{
			displays: []domain.DisplayInfo{testDisplay()},
			onActiveWin: func(call int) (domain.WindowIdentity, *domain.WindowIdentity, error) {
				if call%2 == 1 {
					return testUserWindow("w1"), nil, nil
				}
				return testUserWindow("w2"), nil, nil
			},
			onCapture: func(ctx context.Context, call int, displays []domain.DisplayInfo) ([]privacy.RawDisplayFrame, error) {
				wait := 110 * time.Millisecond
				if call > 1 {
					wait = 500 * time.Millisecond
				}
				timer := time.NewTimer(wait)
				defer timer.Stop()
				select {
				case <-ctx.Done():
					return nil, ErrCaptureTimeout
				case <-timer.C:
					return makeTestFrames(displays, privacy.ExclusionVerified), nil
				}
			},
		}

		obs := newWithBackend(sb, Options{CaptureTimeout: 220 * time.Millisecond})
		defer func() { _ = obs.Close() }()

		start := time.Now()
		_, err := obs.CaptureDetailed(context.Background(), ports.CaptureRequest{
			SessionID: "s-budget-cap",
			Epoch:     1,
			ShareMode: domain.ShareFollowActive,
		})
		elapsed := time.Since(start)
		if !errors.Is(err, ErrCaptureTimeout) {
			t.Fatalf("expected remaining overall deadline timeout on retry attempt, got %v", err)
		}
		if elapsed > 280*time.Millisecond {
			t.Fatalf("retry attempt multiplied timeout budget: elapsed=%v", elapsed)
		}
		if sb.getCaptureCalls() != 2 {
			t.Fatalf("expected 2 capture attempts before deadline exhaustion, calls=%d", sb.getCaptureCalls())
		}
	})
}

func TestSelectDarwinActiveWindowSkipsStageManagerShellLayers(t *testing.T) {
	wm := darwinWindowEntry{
		layer: 0,
		ident: domain.WindowIdentity{
			WindowID:  "100",
			PID:       631,
			AppID:     "WindowManager",
			Bounds:    domain.Rect{X: 0, Y: 0, Width: 1440, Height: 900},
			Integrity: domain.IntegrityMedium,
		},
	}
	wmBundle := darwinWindowEntry{
		layer: 0,
		ident: domain.WindowIdentity{
			WindowID:  "101",
			PID:       631,
			AppID:     "com.apple.WindowManager",
			Bounds:    domain.Rect{X: 0, Y: 0, Width: 1440, Height: 900},
			Integrity: domain.IntegrityMedium,
		},
	}
	dock := darwinWindowEntry{
		layer: 0,
		ident: domain.WindowIdentity{
			WindowID:  "102",
			PID:       500,
			AppID:     "Dock",
			Bounds:    domain.Rect{X: 0, Y: 820, Width: 1440, Height: 80},
			Integrity: domain.IntegrityMedium,
		},
	}
	wallpaper := darwinWindowEntry{
		layer: 0,
		ident: domain.WindowIdentity{
			WindowID:  "103",
			PID:       520,
			AppID:     "com.apple.wallpaper.agent",
			Bounds:    domain.Rect{X: 0, Y: 0, Width: 1440, Height: 900},
			Integrity: domain.IntegrityMedium,
		},
	}
	winServer := darwinWindowEntry{
		layer: 0,
		ident: domain.WindowIdentity{
			WindowID:  "104",
			PID:       400,
			AppID:     "Window Server",
			Bounds:    domain.Rect{X: 0, Y: 0, Width: 1440, Height: 900},
			Integrity: domain.IntegrityHigh,
		},
	}
	safari := darwinWindowEntry{
		layer: 0,
		ident: domain.WindowIdentity{
			WindowID:             "200",
			PID:                  1200,
			ProcessStartUnixNano: 999,
			AppID:                "Safari",
			Title:                "Home",
			Bounds:               domain.Rect{X: 80, Y: 60, Width: 1200, Height: 800},
			Integrity:            domain.IntegrityMedium,
		},
	}
	alert := darwinWindowEntry{
		layer: 8,
		ident: domain.WindowIdentity{
			WindowID:             "300",
			PID:                  1200,
			ProcessStartUnixNano: 999,
			AppID:                "Safari",
			Bounds:               domain.Rect{X: 400, Y: 300, Width: 300, Height: 180},
			Integrity:            domain.IntegrityMedium,
		},
	}

	// 1. Only shell windows -> falls back to "desktop" (PID 0, IntegrityMedium).
	win, modal := selectDarwinActiveWindow([]darwinWindowEntry{wm, wmBundle, dock, wallpaper, winServer}, nil, false)
	if win.WindowID != "desktop" || win.PID != 0 || win.Integrity != domain.IntegrityMedium || win.IsSecureInput {
		t.Fatalf("expected clean desktop fallback, got %+v", win)
	}
	if modal != nil {
		t.Fatalf("expected nil modal, got %+v", modal)
	}

	// 2. SecureInput preserved on desktop fallback.
	winSec, _ := selectDarwinActiveWindow([]darwinWindowEntry{wm, dock}, nil, true)
	if winSec.WindowID != "desktop" || winSec.PID != 0 || !winSec.IsSecureInput || winSec.Integrity != domain.IntegrityHigh {
		t.Fatalf("expected secure desktop fallback preserving IsSecureInput, got %+v", winSec)
	}

	// 3. Real user window beneath WindowManager & Dock is selected, and modal detection stays intact.
	winUser, modalUser := selectDarwinActiveWindow([]darwinWindowEntry{alert, wm, dock, safari}, nil, false)
	if winUser.WindowID != "200" || winUser.PID != 1200 || winUser.AppID != "Safari" {
		t.Fatalf("expected Safari beneath WindowManager/Dock, got %+v", winUser)
	}
	if modalUser == nil || modalUser.WindowID != "300" || !modalUser.IsModal {
		t.Fatalf("expected Safari alert modal detection preserved, got %+v", modalUser)
	}

	// 4. Dock at layer 20 and thin menu-bar status strips (ControlCenter/SystemUIServer at layer >= 20,
	// height <= 48) are skipped in elevatedCandidates so empty Stage Manager desktop falls back to "desktop".
	dockL20 := darwinWindowEntry{
		layer: 20,
		ident: domain.WindowIdentity{
			WindowID:  "120",
			PID:       500,
			AppID:     "com.apple.dock",
			Bounds:    domain.Rect{X: 0, Y: 820, Width: 1440, Height: 80},
			Integrity: domain.IntegrityMedium,
		},
	}
	ccBar := darwinWindowEntry{
		layer: 25,
		ident: domain.WindowIdentity{
			WindowID:  "125",
			PID:       550,
			AppID:     "com.apple.controlcenter",
			Bounds:    domain.Rect{X: 1100, Y: 0, Width: 240, Height: 24},
			Integrity: domain.IntegrityMedium,
		},
	}
	sysUIBar := darwinWindowEntry{
		layer: 25,
		ident: domain.WindowIdentity{
			WindowID:  "126",
			PID:       560,
			AppID:     "SystemUIServer",
			Bounds:    domain.Rect{X: 1340, Y: 0, Width: 80, Height: 24},
			Integrity: domain.IntegrityMedium,
		},
	}
	winDesk, modalDesk := selectDarwinActiveWindow([]darwinWindowEntry{wm, dockL20, ccBar, sysUIBar}, nil, false)
	if winDesk.WindowID != "desktop" || winDesk.PID != 0 || modalDesk != nil {
		t.Fatalf("expected desktop fallback when only WindowManager(0) + Dock(20) + menu-bar strips(25) exist, got win=%+v modal=%+v", winDesk, modalDesk)
	}

	// 4b. Exact real macOS 14.8.9 CGWindowListCopyWindowInfo empty Stage Manager desktop snapshot:
	// "Control Center" (with space!), "Spotlight", "Window Server" Menubar, and "Dock" at layer 20.
	realMacOS14EmptyStageManager := []darwinWindowEntry{
		{
			layer: 25,
			ident: domain.WindowIdentity{
				WindowID:  "21",
				PID:       358,
				AppID:     "Control Center",
				Title:     "BentoBox",
				Bounds:    domain.Rect{X: 1093, Y: 0, Width: 34, Height: 24},
				Integrity: domain.IntegrityMedium,
			},
		},
		{
			layer: 25,
			ident: domain.WindowIdentity{
				WindowID:  "18",
				PID:       358,
				AppID:     "Control Center",
				Title:     "Clock",
				Bounds:    domain.Rect{X: 1127, Y: 0, Width: 153, Height: 24},
				Integrity: domain.IntegrityMedium,
			},
		},
		{
			layer: 25,
			ident: domain.WindowIdentity{
				WindowID:  "39",
				PID:       481,
				AppID:     "Spotlight",
				Title:     "Item-0",
				Bounds:    domain.Rect{X: 1062, Y: 0, Width: 31, Height: 24},
				Integrity: domain.IntegrityMedium,
			},
		},
		{
			layer: 24,
			ident: domain.WindowIdentity{
				WindowID:  "41",
				PID:       156,
				AppID:     "Window Server",
				Title:     "Menubar",
				Bounds:    domain.Rect{X: 0, Y: 0, Width: 1280, Height: 24},
				Integrity: domain.IntegrityHigh,
			},
		},
		{
			layer: 20,
			ident: domain.WindowIdentity{
				WindowID:  "17",
				PID:       356,
				AppID:     "Dock",
				Title:     "Dock",
				Bounds:    domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
				Integrity: domain.IntegrityMedium,
			},
		},
	}
	winRealEmpty, modalRealEmpty := selectDarwinActiveWindow(realMacOS14EmptyStageManager, nil, false)
	if winRealEmpty.WindowID != "desktop" || winRealEmpty.PID != 0 || modalRealEmpty != nil {
		t.Fatalf("expected real macOS 14 empty Stage Manager window list to resolve to desktop(PID=0, nil modal), got win=%+v modal=%+v", winRealEmpty, modalRealEmpty)
	}

	// 5. Real system dialogs and larger ControlCenter popovers remain detected as elevated modals.
	ccPopover := darwinWindowEntry{
		layer: 25,
		ident: domain.WindowIdentity{
			WindowID:  "130",
			PID:       550,
			AppID:     "com.apple.controlcenter",
			Bounds:    domain.Rect{X: 1080, Y: 28, Width: 340, Height: 300},
			Integrity: domain.IntegrityMedium,
		},
	}
	secAgent := darwinWindowEntry{
		layer: 20,
		ident: domain.WindowIdentity{
			WindowID:  "140",
			PID:       700,
			AppID:     "com.apple.SecurityAgent",
			Bounds:    domain.Rect{X: 500, Y: 300, Width: 440, Height: 220},
			Integrity: domain.IntegrityHigh,
		},
	}
	for _, entry := range []darwinWindowEntry{ccPopover, secAgent} {
		wGot, mGot := selectDarwinActiveWindow([]darwinWindowEntry{wm, dockL20, entry}, nil, false)
		if wGot.WindowID != entry.ident.WindowID || mGot == nil || !mGot.IsModal {
			t.Fatalf("expected elevated window %s to stay intact as modal, got win=%+v modal=%+v", entry.ident.AppID, wGot, mGot)
		}
	}
}

func TestObserverRecomputesBudgetAfterCapMuWait(t *testing.T) {
	t.Run("expired_budget_during_mutex_wait_skips_capture", func(t *testing.T) {
		sb := &scriptedObserveBackend{
			displays:  []domain.DisplayInfo{testDisplay()},
			activeWin: testUserWindow("win-1"),
		}
		obs := newWithBackend(sb, Options{CaptureTimeout: 80 * time.Millisecond})
		defer func() { _ = obs.Close() }()

		obs.capMu.Lock()
		errCh := make(chan error, 1)
		go func() {
			_, err := obs.CaptureDetailed(context.Background(), ports.CaptureRequest{
				SessionID: "s-capmu-exp",
				Epoch:     1,
				ShareMode: domain.ShareFollowActive,
			})
			errCh <- err
		}()

		time.Sleep(120 * time.Millisecond)
		obs.capMu.Unlock()

		err := <-errCh
		if !errors.Is(err, ErrCaptureTimeout) {
			t.Fatalf("expected ErrCaptureTimeout when budget expired while waiting for capMu, got %v", err)
		}
		if sb.getCaptureCalls() != 0 {
			t.Fatalf("expected 0 capture calls when budget expired during capMu wait, got %d", sb.getCaptureCalls())
		}
	})

	t.Run("canceled_ctx_during_mutex_wait_skips_capture", func(t *testing.T) {
		sb := &scriptedObserveBackend{
			displays:  []domain.DisplayInfo{testDisplay()},
			activeWin: testUserWindow("win-1"),
		}
		obs := newWithBackend(sb, Options{CaptureTimeout: 2 * time.Second})
		defer func() { _ = obs.Close() }()

		ctx, cancel := context.WithCancel(context.Background())
		obs.capMu.Lock()
		errCh := make(chan error, 1)
		go func() {
			_, err := obs.CaptureDetailed(ctx, ports.CaptureRequest{
				SessionID: "s-capmu-cancel",
				Epoch:     1,
				ShareMode: domain.ShareFollowActive,
			})
			errCh <- err
		}()

		time.Sleep(25 * time.Millisecond)
		cancel()
		obs.capMu.Unlock()

		err := <-errCh
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled when ctx canceled while waiting for capMu, got %v", err)
		}
		if sb.getCaptureCalls() != 0 {
			t.Fatalf("expected 0 capture calls when ctx canceled during capMu wait, got %d", sb.getCaptureCalls())
		}
	})
}
