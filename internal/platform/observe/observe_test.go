package observe

import (
	"context"
	"errors"
	"image"
	"image/color"
	"sync"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
)

type fakeBackend struct {
	mu           sync.Mutex
	displays     []domain.DisplayInfo
	activeWin    domain.WindowIdentity
	modalWin     *domain.WindowIdentity
	frames       map[string]*image.RGBA
	captureCalls int
	capturedIDs  []string
	onCapture    func()
	captureErr   error
	exclusion    privacy.ExclusionState
	closed       bool
}

func (f *fakeBackend) Name() string { return "fake-test-backend" }

func (f *fakeBackend) Displays(context.Context) ([]domain.DisplayInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]domain.DisplayInfo, len(f.displays))
	copy(out, f.displays)
	return out, nil
}

func (f *fakeBackend) ActiveWindow(context.Context, []int) (domain.WindowIdentity, *domain.WindowIdentity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.activeWin, f.modalWin, nil
}

func (f *fakeBackend) ActiveDisplayID(_ context.Context, displays []domain.DisplayInfo, win domain.WindowIdentity) string {
	if id := matchDisplayByLogicalBounds(displays, win); id != "" {
		return id
	}
	return resolveDesktopActiveDisplayID(displays, win)
}

func (f *fakeBackend) CaptureDisplays(_ context.Context, displays []domain.DisplayInfo, _ []int, _ []uint64, _ SensitiveClassifier) ([]privacy.RawDisplayFrame, error) {
	f.mu.Lock()
	hook := f.onCapture
	capErr := f.captureErr
	f.captureCalls++
	if capErr != nil {
		f.mu.Unlock()
		if hook != nil {
			hook()
		}
		return nil, capErr
	}
	f.capturedIDs = f.capturedIDs[:0]
	excl := f.exclusion
	if excl == privacy.ExclusionUnknown {
		excl = privacy.ExclusionConfigured
	}
	out := make([]privacy.RawDisplayFrame, 0, len(displays))
	for _, d := range displays {
		f.capturedIDs = append(f.capturedIDs, d.ID)
		img := f.frames[d.ID]
		if img == nil {
			img = image.NewRGBA(image.Rect(0, 0, 320, 180))
		}
		out = append(out, privacy.RawDisplayFrame{
			Display:   d,
			Image:     img,
			Exclusion: excl,
		})
	}
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	return out, nil
}

func (f *fakeBackend) Close() error {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	return nil
}

func TestObserverRetinaLogicalMatchConsistencyTOCTOUAndProbeRedaction(t *testing.T) {
	// Retina primary (logical [0,1440), physical [0,2880)) + external right display (logical [1440,3360)).
	// A window centered at logical X=1800 MUST match disp-ext, NEVER disp-retina!
	fb := &fakeBackend{
		displays: []domain.DisplayInfo{
			{
				ID:             "disp-retina",
				Name:           "Built-in Retina",
				LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 1440, Height: 900},
				PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 2880, Height: 1800},
				ScaleFactor:    2.0,
				IsPrimary:      true,
			},
			{
				ID:             "disp-ext",
				Name:           "External 1080p",
				LogicalBounds:  domain.Rect{X: 1440, Y: 0, Width: 1920, Height: 1080},
				PhysicalBounds: domain.Rect{X: 1440, Y: 0, Width: 1920, Height: 1080},
				ScaleFactor:    1.0,
			},
		},
		activeWin: domain.WindowIdentity{
			WindowID:             "win-ext",
			PID:                  500,
			ProcessStartUnixNano: 12345,
			AppID:                "com.example.browser",
			Title:                "Secret Bank Statement - Top Secret",
			Bounds:               domain.Rect{X: 1500, Y: 100, Width: 600, Height: 400}, // center X=1800
			Integrity:            domain.IntegrityMedium,
		},
		frames: map[string]*image.RGBA{
			"disp-retina": solidRGBA(640, 400, color.RGBA{R: 25, G: 35, B: 45, A: 255}),
			"disp-ext":    solidRGBA(640, 360, color.RGBA{R: 40, G: 50, B: 60, A: 255}),
		},
		exclusion: privacy.ExclusionFallbackMasked,
	}

	obs := newWithBackend(fb, Options{Privacy: privacy.Policy{JPEGQuality: 75}})
	defer obs.Close()

	// 0. Zero-value ShareMode (ShareDisabled) MUST reject before touching backend CaptureDisplays.
	if _, err := obs.Capture(context.Background(), ports.CaptureRequest{SessionID: "s1", Epoch: 1}); !errors.Is(err, privacy.ErrShareDisabled) {
		t.Fatalf("expected ErrShareDisabled on zero ShareMode, got %v", err)
	}
	if fb.captureCalls != 0 {
		t.Fatalf("ShareDisabled must fail before CaptureDisplays, got %d calls", fb.captureCalls)
	}

	// 1. ShareFollowActive capture MUST select disp-ext (logical X=1800), NOT disp-retina!
	snap, err := obs.Capture(context.Background(), ports.CaptureRequest{SessionID: "s1", Epoch: 1, ShareMode: domain.ShareFollowActive})
	if err != nil {
		t.Fatalf("Capture on external display: %v", err)
	}
	if len(fb.capturedIDs) != 1 || fb.capturedIDs[0] != "disp-ext" {
		t.Fatalf("expected ONLY disp-ext captured for logical X=1800, got %v", fb.capturedIDs)
	}
	if snap.DisplayRevision != 1 || snap.TargetRevision != 1 {
		t.Fatalf("expected initial revisions 1/1, got %d/%d", snap.DisplayRevision, snap.TargetRevision)
	}

	// 2. Reversing OS display enumeration order MUST NOT bump DisplayRevision.
	fb.mu.Lock()
	fb.displays[0], fb.displays[1] = fb.displays[1], fb.displays[0]
	fb.mu.Unlock()
	if _, err := obs.Displays(context.Background()); err != nil {
		t.Fatalf("Displays reordered: %v", err)
	}
	if obs.DisplayRevision() != 1 {
		t.Fatalf("reordering displays must not bump DisplayRevision, got %d", obs.DisplayRevision())
	}

	// 3. Mid-capture switch to a sensitive password manager MUST fail closed (TOCTOU protection).
	fb.mu.Lock()
	fb.onCapture = func() {
		fb.mu.Lock()
		fb.activeWin = domain.WindowIdentity{
			WindowID:             "win-pw",
			PID:                  600,
			ProcessStartUnixNano: 99999,
			AppID:                "com.1password.1password",
			Title:                "1Password Vault",
			Bounds:               domain.Rect{X: 1500, Y: 100, Width: 500, Height: 400},
			Integrity:            domain.IntegrityMedium,
		}
		fb.mu.Unlock()
	}
	fb.mu.Unlock()
	if _, err := obs.Capture(context.Background(), ports.CaptureRequest{SessionID: "s1", Epoch: 1, ShareMode: domain.ShareFollowActive}); !errors.Is(err, privacy.ErrCaptureBlockedSensitive) {
		t.Fatalf("expected ErrCaptureBlockedSensitive on mid-capture sensitive switch, got %v", err)
	}

	// 4. Probe MUST redact raw window title and MUST NOT report ExclusionVerified=true on fallback masking.
	fb.mu.Lock()
	fb.onCapture = nil
	fb.activeWin = domain.WindowIdentity{
		WindowID:             "win-normal",
		PID:                  700,
		ProcessStartUnixNano: 88888,
		AppID:                "com.example.editor",
		Title:                "Confidential API Token Draft",
		Bounds:               domain.Rect{X: 1500, Y: 100, Width: 500, Height: 400},
		Integrity:            domain.IntegrityMedium,
	}
	fb.mu.Unlock()

	rep := obs.Probe(context.Background(), "s1", 1)
	if rep.Err != "" {
		t.Fatalf("Probe unexpected error: %s", rep.Err)
	}
	if rep.ExclusionVerified {
		t.Fatal("fallback-masked capture MUST NOT report ExclusionVerified=true")
	}
	if rep.ExclusionState != privacy.ExclusionFallbackMasked.String() {
		t.Fatalf("expected ExclusionState=fallback_masked, got %q", rep.ExclusionState)
	}
	if !rep.ActiveWindow.HasTitle || rep.ActiveWindow.TitleLen != len("Confidential API Token Draft") {
		t.Fatalf("unexpected redacted window summary: %+v", rep.ActiveWindow)
	}
	if rep.NonBlackPixelRatio < 0.99 {
		t.Fatalf("expected visible non-black desktop ratio near 1.0, got %.3f", rep.NonBlackPixelRatio)
	}
	if rep.BackendCaptureMS < 0 || rep.PrivacyComposeMS < 0 {
		t.Fatalf("expected non-negative stage timings, got backend=%.2f compose=%.2f", rep.BackendCaptureMS, rep.PrivacyComposeMS)
	}

	// 5. Strict SingleWindowID MUST reject before touching backend CaptureDisplays.
	callsBefore := fb.captureCalls
	if _, err := obs.Capture(context.Background(), ports.CaptureRequest{
		SessionID:      "s1",
		Epoch:          1,
		ShareMode:      domain.ShareSingleWindow,
		SingleWindowID: "win-normal",
	}); !errors.Is(err, privacy.ErrSingleWindowUnsupported) {
		t.Fatalf("expected ErrSingleWindowUnsupported, got %v", err)
	}
	if fb.captureCalls != callsBefore {
		t.Fatal("SingleWindowID rejection must happen before CaptureDisplays")
	}
}

func TestNormalizeDesktopOrientationFourCorners(t *testing.T) {
	// 4x2 landscape panel with 4 distinct corner colors:
	// TL(0,0)=Red, TR(3,0)=Green, BL(0,1)=Blue, BR(3,1)=Yellow
	red := color.RGBA{R: 255, G: 0, B: 0, A: 255}
	green := color.RGBA{R: 0, G: 255, B: 0, A: 255}
	blue := color.RGBA{R: 0, G: 0, B: 255, A: 255}
	yellow := color.RGBA{R: 255, G: 255, B: 0, A: 255}

	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	src.SetRGBA(0, 0, red)
	src.SetRGBA(3, 0, green)
	src.SetRGBA(0, 1, blue)
	src.SetRGBA(3, 1, yellow)

	// 0°: unchanged
	r0, err := NormalizeDesktopOrientation(src, 0)
	if err != nil || r0.Bounds() != image.Rect(0, 0, 4, 2) || r0.RGBAAt(0, 0) != red || r0.RGBAAt(3, 1) != yellow {
		t.Fatalf("rot 0 failed: err=%v bounds=%v", err, r0.Bounds())
	}

	// 90° CW -> 2x4 portrait: TL=Blue(0,0), TR=Red(1,0), BL=Yellow(0,3), BR=Green(1,3)
	r90, err := NormalizeDesktopOrientation(src, 90)
	if err != nil || r90.Bounds() != image.Rect(0, 0, 2, 4) {
		t.Fatalf("rot 90 bounds failed: err=%v bounds=%v", err, r90.Bounds())
	}
	if r90.RGBAAt(0, 0) != blue || r90.RGBAAt(1, 0) != red || r90.RGBAAt(0, 3) != yellow || r90.RGBAAt(1, 3) != green {
		t.Fatalf("rot 90 corners wrong: TL=%v TR=%v BL=%v BR=%v",
			r90.RGBAAt(0, 0), r90.RGBAAt(1, 0), r90.RGBAAt(0, 3), r90.RGBAAt(1, 3))
	}

	// 180° -> 4x2: TL=Yellow(0,0), TR=Blue(3,0), BL=Green(0,1), BR=Red(3,1)
	r180, err := NormalizeDesktopOrientation(src, 180)
	if err != nil || r180.Bounds() != image.Rect(0, 0, 4, 2) {
		t.Fatalf("rot 180 bounds failed: err=%v bounds=%v", err, r180.Bounds())
	}
	if r180.RGBAAt(0, 0) != yellow || r180.RGBAAt(3, 0) != blue || r180.RGBAAt(0, 1) != green || r180.RGBAAt(3, 1) != red {
		t.Fatalf("rot 180 corners wrong: TL=%v TR=%v BL=%v BR=%v",
			r180.RGBAAt(0, 0), r180.RGBAAt(3, 0), r180.RGBAAt(0, 1), r180.RGBAAt(3, 1))
	}

	// 270° CW (90° CCW) -> 2x4 portrait: TL=Green(0,0), TR=Yellow(1,0), BL=Red(0,3), BR=Blue(1,3)
	r270, err := NormalizeDesktopOrientation(src, 270)
	if err != nil || r270.Bounds() != image.Rect(0, 0, 2, 4) {
		t.Fatalf("rot 270 bounds failed: err=%v bounds=%v", err, r270.Bounds())
	}
	if r270.RGBAAt(0, 0) != green || r270.RGBAAt(1, 0) != yellow || r270.RGBAAt(0, 3) != red || r270.RGBAAt(1, 3) != blue {
		t.Fatalf("rot 270 corners wrong: TL=%v TR=%v BL=%v BR=%v",
			r270.RGBAAt(0, 0), r270.RGBAAt(1, 0), r270.RGBAAt(0, 3), r270.RGBAAt(1, 3))
	}
}

func TestDesktopActiveWindowFallbackFailClosed(t *testing.T) {
	displays := []domain.DisplayInfo{
		{
			ID:             "disp-ext",
			Name:           "External DELL",
			LogicalBounds:  domain.Rect{X: 1440, Y: 0, Width: 1920, Height: 1080},
			PhysicalBounds: domain.Rect{X: 1440, Y: 0, Width: 1920, Height: 1080},
			ScaleFactor:    1.0,
		},
		{
			ID:             "disp-retina",
			Name:           "Built-in Retina",
			LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 1440, Height: 900},
			PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 2880, Height: 1800},
			ScaleFactor:    2.0,
			IsPrimary:      true,
		},
	}
	desktopWin := domain.WindowIdentity{WindowID: "desktop"}

	// Helper unit assertions.
	if got := resolveDesktopActiveDisplayID(displays, desktopWin); got != "disp-retina" {
		t.Fatalf("expected primary disp-retina for desktop window, got %q", got)
	}
	if got := resolveDesktopActiveDisplayID(displays, domain.WindowIdentity{WindowID: "desktop", IsSecureInput: true}); got != "" {
		t.Fatalf("expected empty display ID when IsSecureInput is true, got %q", got)
	}
	if got := resolveDesktopActiveDisplayID(displays, domain.WindowIdentity{WindowID: "desktop", SensitiveApp: true}); got != "" {
		t.Fatalf("expected empty display ID when SensitiveApp is true, got %q", got)
	}
	if got := resolveDesktopActiveDisplayID(displays, domain.WindowIdentity{WindowID: "unknown-win"}); got != "" {
		t.Fatalf("expected empty display ID for non-desktop window with empty bounds, got %q", got)
	}
	noPrimary := []domain.DisplayInfo{{ID: "disp-a"}, {ID: "disp-b"}}
	if got := resolveDesktopActiveDisplayID(noPrimary, desktopWin); got != "disp-a" {
		t.Fatalf("expected displays[0] fallback when none marked primary, got %q", got)
	}
	if got := resolveDesktopActiveDisplayID(nil, desktopWin); got != "" {
		t.Fatalf("expected empty display ID for empty display slice, got %q", got)
	}

	fb := &fakeBackend{
		displays:  displays,
		activeWin: desktopWin,
		frames: map[string]*image.RGBA{
			"disp-retina": solidRGBA(320, 200, color.RGBA{R: 30, G: 40, B: 50, A: 255}),
			"disp-ext":    solidRGBA(320, 180, color.RGBA{R: 60, G: 70, B: 80, A: 255}),
		},
		exclusion: privacy.ExclusionConfigured,
	}
	obs := newWithBackend(fb, Options{Privacy: privacy.Policy{JPEGQuality: 75}})
	defer obs.Close()

	// 1. Unrestricted ShareFollowActive(nil) resolves primary display cleanly.
	if _, err := obs.Capture(context.Background(), ports.CaptureRequest{
		SessionID: "s1", Epoch: 1, ShareMode: domain.ShareFollowActive,
	}); err != nil {
		t.Fatalf("expected unrestricted ShareFollowActive desktop capture to succeed, got %v", err)
	}
	if len(fb.capturedIDs) != 1 || fb.capturedIDs[0] != "disp-retina" {
		t.Fatalf("expected primary disp-retina captured, got %v", fb.capturedIDs)
	}

	// 2. Explicit ShareFollowActive containing primary succeeds.
	if _, err := obs.Capture(context.Background(), ports.CaptureRequest{
		SessionID: "s1", Epoch: 1, ShareMode: domain.ShareFollowActive, AuthorizedDisplayIDs: []string{"disp-retina"},
	}); err != nil {
		t.Fatalf("expected authorized primary ShareFollowActive desktop capture to succeed, got %v", err)
	}

	// 3. Explicit ShareFollowActive NOT containing primary MUST fail closed.
	callsBefore := fb.captureCalls
	if _, err := obs.Capture(context.Background(), ports.CaptureRequest{
		SessionID: "s1", Epoch: 1, ShareMode: domain.ShareFollowActive, AuthorizedDisplayIDs: []string{"disp-ext"},
	}); !errors.Is(err, privacy.ErrNoAuthorizedDisplay) {
		t.Fatalf("expected ErrNoAuthorizedDisplay when primary not authorized, got %v", err)
	}
	if fb.captureCalls != callsBefore {
		t.Fatal("unauthorized desktop capture must fail before CaptureDisplays")
	}

	// 4. Explicitly revoked []string{} MUST fail closed.
	if _, err := obs.Capture(context.Background(), ports.CaptureRequest{
		SessionID: "s1", Epoch: 1, ShareMode: domain.ShareFollowActive, AuthorizedDisplayIDs: []string{},
	}); !errors.Is(err, privacy.ErrNoAuthorizedDisplay) {
		t.Fatalf("expected ErrNoAuthorizedDisplay when AuthorizedDisplayIDs is empty slice, got %v", err)
	}

	// 5. Desktop with IsSecureInput == true MUST block capture fail-closed.
	fb.mu.Lock()
	fb.activeWin = domain.WindowIdentity{WindowID: "desktop", IsSecureInput: true}
	fb.mu.Unlock()
	if _, err := obs.Capture(context.Background(), ports.CaptureRequest{
		SessionID: "s1", Epoch: 1, ShareMode: domain.ShareFollowActive,
	}); !errors.Is(err, privacy.ErrCaptureBlockedSensitive) {
		t.Fatalf("expected ErrCaptureBlockedSensitive on secure desktop, got %v", err)
	}
}

func TestObserverTransientCaptureErrorReturnsExclusionUnknown(t *testing.T) {
	disp := domain.DisplayInfo{
		ID:             "disp-main",
		Name:           "Main",
		LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720},
		PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720},
		ScaleFactor:    1.0,
		IsPrimary:      true,
	}
	fb := &fakeBackend{
		displays: []domain.DisplayInfo{disp},
		activeWin: domain.WindowIdentity{
			WindowID:             "win-1",
			PID:                  100,
			ProcessStartUnixNano: 1000,
			AppID:                "com.example.app",
			Title:                "Workspace",
			Bounds:               domain.Rect{X: 100, Y: 100, Width: 600, Height: 400},
			Integrity:            domain.IntegrityMedium,
		},
		frames: map[string]*image.RGBA{
			"disp-main": solidRGBA(320, 180, color.RGBA{R: 20, G: 30, B: 40, A: 255}),
		},
		exclusion: privacy.ExclusionConfigured,
	}
	obs := newWithBackend(fb, Options{Privacy: privacy.Policy{JPEGQuality: 75}})
	defer obs.Close()

	req := ports.CaptureRequest{SessionID: "s1", Epoch: 1, ShareMode: domain.ShareFollowActive}

	for _, tc := range []struct {
		name string
		err  error
		want privacy.ExclusionState
	}{
		{"timeout", ErrCaptureTimeout, privacy.ExclusionUnknown},
		{"canceled", context.Canceled, privacy.ExclusionUnknown},
		{"exclusion_failed", privacy.ErrExclusionFailed, privacy.ExclusionFailed},
		{"self_polluted", privacy.ErrSelfPollutedCapture, privacy.ExclusionFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fb.mu.Lock()
			fb.captureErr = tc.err
			fb.mu.Unlock()

			out, err := obs.CaptureDetailed(context.Background(), req)
			if !errors.Is(err, tc.err) {
				t.Fatalf("expected err %v, got %v", tc.err, err)
			}
			if out.Exclusion != tc.want {
				t.Fatalf("expected Exclusion=%s, got %s", tc.want, out.Exclusion)
			}
		})
	}
}

func solidRGBA(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}
