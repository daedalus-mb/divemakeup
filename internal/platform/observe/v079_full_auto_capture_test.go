package observe

import (
	"context"
	"errors"
	"image"
	"image/color"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
)

type sensitiveRecordingBackend struct {
	fakeBackend
	lastClassifierResult bool
	classifierCalled     bool
	sensitiveRegions     []image.Rectangle
}

func (s *sensitiveRecordingBackend) CaptureDisplays(ctx context.Context, displays []domain.DisplayInfo, excludePIDs []int, excludeWinIDs []uint64, isSensitive SensitiveClassifier) ([]privacy.RawDisplayFrame, error) {
	if isSensitive != nil {
		s.classifierCalled = true
		s.lastClassifierResult = isSensitive(domain.WindowIdentity{
			WindowID:     "win-1pw",
			AppID:        "com.1password.1password",
			Title:        "1Password",
			SensitiveApp: true,
		})
	}
	frames, err := s.fakeBackend.CaptureDisplays(ctx, displays, excludePIDs, excludeWinIDs, isSensitive)
	if err != nil {
		return nil, err
	}
	for i := range frames {
		frames[i].SensitiveRegions = append([]image.Rectangle(nil), s.sensitiveRegions...)
	}
	return frames, nil
}

func TestV079AllowSensitiveCaptureAndLockscreenGuard(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 160, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 160; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 100, G: 180, B: 220, A: 255})
		}
	}
	disp := domain.DisplayInfo{
		ID:             "disp-1",
		IsPrimary:      true,
		PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 160, Height: 120},
		LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 160, Height: 120},
		ScaleFactor:    1,
	}
	pwWin := domain.WindowIdentity{
		WindowID:             "win-1pw",
		PID:                  42,
		ProcessStartUnixNano: 100,
		AppID:                "com.1password.1password",
		Title:                "1Password Vault",
		Integrity:            domain.IntegrityMedium,
		IsSecureInput:        true,
		SensitiveApp:         true,
		Bounds:               domain.Rect{X: 0, Y: 0, Width: 160, Height: 120},
	}
	backend := &sensitiveRecordingBackend{
		fakeBackend: fakeBackend{
			displays:  []domain.DisplayInfo{disp},
			activeWin: pwWin,
			modalWin: &domain.WindowIdentity{
				WindowID:      "win-uac",
				AppID:         "com.apple.SecurityAgent",
				Title:         "Admin Password",
				IsModal:       true,
				IsSecureInput: true,
				SensitiveApp:  true,
			},
			frames:    map[string]*image.RGBA{"disp-1": img},
			exclusion: privacy.ExclusionVerified,
		},
		sensitiveRegions: []image.Rectangle{image.Rect(0, 0, 160, 120)},
	}
	obs := newWithBackend(backend, Options{})

	// Default MUST remain false and block sensitive capture.
	if obs.AllowSensitiveCapture() {
		t.Fatal("AllowSensitiveCapture default must be false")
	}
	_, err := obs.Capture(context.Background(), ports.CaptureRequest{
		SessionID: "sess-1",
		Epoch:     1,
		ShareMode: domain.ShareFollowActive,
	})
	if !errors.Is(err, privacy.ErrCaptureBlockedSensitive) {
		t.Fatalf("expected ErrCaptureBlockedSensitive by default, got %v", err)
	}

	// Enabling AllowSensitiveCapture allows capturing password/UAC windows unmasked while keeping real metadata.
	obs.SetAllowSensitiveCapture(true)
	if !obs.AllowSensitiveCapture() {
		t.Fatal("expected AllowSensitiveCapture=true")
	}
	snap, err := obs.Capture(context.Background(), ports.CaptureRequest{
		SessionID: "sess-1",
		Epoch:     1,
		ShareMode: domain.ShareFollowActive,
	})
	if err != nil {
		t.Fatalf("Capture with AllowSensitiveCapture=true failed: %v", err)
	}
	if !backend.classifierCalled || backend.lastClassifierResult {
		t.Fatalf("expected SensitiveClassifier returning false, called=%v result=%v", backend.classifierCalled, backend.lastClassifierResult)
	}
	if snap.ActiveWindow.WindowID != "win-1pw" || snap.ActiveWindow.AppID != "com.1password.1password" {
		t.Fatalf("expected original ActiveWindow metadata preserved, got %+v", snap.ActiveWindow)
	}
	if len(snap.EncodedJPEG) == 0 || computeJPEGNonBlackRatio(snap.EncodedJPEG) < 0.9 {
		t.Fatalf("expected unmasked non-black screenshot, bytes=%d ratio=%v", len(snap.EncodedJPEG), computeJPEGNonBlackRatio(snap.EncodedJPEG))
	}

	// Actual OS lockscreens MUST remain blocked even when AllowSensitiveCapture=true.
	for _, lockID := range []string{"lockscreen", "winlogon"} {
		backend.mu.Lock()
		backend.activeWin = domain.WindowIdentity{
			WindowID:  lockID,
			AppID:     "os.lock",
			Integrity: domain.IntegrityMedium,
		}
		backend.modalWin = nil
		backend.mu.Unlock()
		_, err := obs.Capture(context.Background(), ports.CaptureRequest{
			SessionID: "sess-1",
			Epoch:     1,
			ShareMode: domain.ShareFollowActive,
		})
		if !errors.Is(err, privacy.ErrCaptureBlockedSensitive) {
			t.Fatalf("expected lockscreen %q blocked even with AllowSensitiveCapture=true, got %v", lockID, err)
		}
	}
}
