package observe

import (
	"context"
	"errors"
	"image"
	"image/color"
	"sync/atomic"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
)

type countingCaptureBackend struct {
	fakeBackend
	captureCalls atomic.Int32
}

func (c *countingCaptureBackend) CaptureDisplays(ctx context.Context, displays []domain.DisplayInfo, excludePIDs []int, excludeWinIDs []uint64, isSensitive SensitiveClassifier) ([]privacy.RawDisplayFrame, error) {
	c.captureCalls.Add(1)
	return c.fakeBackend.CaptureDisplays(ctx, displays, excludePIDs, excludeWinIDs, isSensitive)
}

func TestCaptureMetadataPrivacyLayoutParityAndZeroPixelCapture(t *testing.T) {
	img1 := image.NewRGBA(image.Rect(0, 0, 1280, 800))
	img2 := image.NewRGBA(image.Rect(0, 0, 1280, 800))
	for y := 0; y < 800; y++ {
		for x := 0; x < 1280; x++ {
			img1.SetRGBA(x, y, color.RGBA{R: 40, G: 90, B: 140, A: 255})
			img2.SetRGBA(x, y, color.RGBA{R: 70, G: 110, B: 160, A: 255})
		}
	}
	disp1 := domain.DisplayInfo{
		ID:             "disp-1",
		IsPrimary:      true,
		PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
		LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
		ScaleFactor:    1,
	}
	disp2 := domain.DisplayInfo{
		ID:             "disp-2",
		IsPrimary:      false,
		PhysicalBounds: domain.Rect{X: 1280, Y: 0, Width: 1280, Height: 800},
		LogicalBounds:  domain.Rect{X: 1280, Y: 0, Width: 1280, Height: 800},
		ScaleFactor:    1,
	}
	safariWin := domain.WindowIdentity{
		WindowID:             "win-safari",
		PID:                  101,
		ProcessStartUnixNano: 999,
		AppID:                "com.apple.Safari",
		Title:                "Dive Makeup Docs",
		Integrity:            domain.IntegrityMedium,
		Bounds:               domain.Rect{X: 100, Y: 80, Width: 900, Height: 600},
	}

	backend := &countingCaptureBackend{
		fakeBackend: fakeBackend{
			displays:  []domain.DisplayInfo{disp1, disp2},
			activeWin: safariWin,
			frames:    map[string]*image.RGBA{"disp-1": img1, "disp-2": img2},
			exclusion: privacy.ExclusionVerified,
		},
	}
	obs := newWithBackend(backend, Options{})

	req := ports.CaptureRequest{
		SessionID: "sess-meta",
		Epoch:     3,
		ShareMode: domain.ShareFollowActive,
	}
	metaSnap, err := obs.CaptureMetadata(context.Background(), req)
	if err != nil {
		t.Fatalf("CaptureMetadata failed: %v", err)
	}
	if got := backend.captureCalls.Load(); got != 0 {
		t.Fatalf("CaptureMetadata must invoke 0 pixel captures, got %d", got)
	}
	if len(metaSnap.EncodedJPEG) != 0 || metaSnap.ObservationID == "" {
		t.Fatalf("unexpected metadata snapshot payload: id=%q jpeg=%d", metaSnap.ObservationID, len(metaSnap.EncodedJPEG))
	}
	if metaSnap.ActiveWindow.WindowID != "win-safari" || len(metaSnap.Layout.Tiles) != 1 {
		t.Fatalf("unexpected metadata target/layout: win=%+v tiles=%+v", metaSnap.ActiveWindow, metaSnap.Layout.Tiles)
	}

	// Compare CompositionLayout geometry against full pixel Capture with no byte budget downscale.
	fullSnap, err := obs.Capture(context.Background(), req)
	if err != nil {
		t.Fatalf("Capture failed: %v", err)
	}
	if metaSnap.Layout.EncodedSize != fullSnap.Layout.EncodedSize ||
		metaSnap.Layout.Tiles[0].TileRect != fullSnap.Layout.Tiles[0].TileRect {
		t.Fatalf("CaptureMetadata layout diverged from Capture: meta=%+v full=%+v", metaSnap.Layout, fullSnap.Layout)
	}

	// Off-display redaction: pinning disp-2 while active window is on disp-1 must redact ActiveWindow.
	offSnap, err := obs.CaptureMetadata(context.Background(), ports.CaptureRequest{
		SessionID:            "sess-meta",
		Epoch:                3,
		ShareMode:            domain.SharePinnedDisplay,
		AuthorizedDisplayIDs: []string{"disp-2"},
	})
	if err != nil {
		t.Fatalf("CaptureMetadata pinned disp-2 failed: %v", err)
	}
	if offSnap.ActiveWindow.WindowID != "off-display" || offSnap.ActiveWindow.Integrity != domain.IntegrityUnknown {
		t.Fatalf("expected off-display redaction on unshared active display, got %+v", offSnap.ActiveWindow)
	}

	// Sensitive window blocking must fail closed unless AllowSensitiveCapture is true (and OS lockscreens still fail closed).
	backend.activeWin = domain.WindowIdentity{
		WindowID:      "win-1pw",
		PID:           202,
		AppID:         "com.1password.1password",
		Title:         "Vault",
		SensitiveApp:  true,
		IsSecureInput: true,
		Bounds:        domain.Rect{X: 100, Y: 80, Width: 600, Height: 400},
	}
	if _, err := obs.CaptureMetadata(context.Background(), req); !errors.Is(err, privacy.ErrCaptureBlockedSensitive) {
		t.Fatalf("expected ErrCaptureBlockedSensitive on password manager, got %v", err)
	}
	obs.SetAllowSensitiveCapture(true)
	if _, err := obs.CaptureMetadata(context.Background(), req); err != nil {
		t.Fatalf("expected AllowSensitiveCapture=true to permit non-lockscreen sensitive metadata, got %v", err)
	}
	backend.activeWin = domain.WindowIdentity{
		WindowID:      "lockscreen",
		PID:           1,
		AppID:         "com.apple.loginwindow",
		IsSecureInput: true,
		Bounds:        domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
	}
	if _, err := obs.CaptureMetadata(context.Background(), req); !errors.Is(err, privacy.ErrCaptureBlockedSensitive) {
		t.Fatalf("expected OS lockscreen to fail closed even in full_auto, got %v", err)
	}
}
