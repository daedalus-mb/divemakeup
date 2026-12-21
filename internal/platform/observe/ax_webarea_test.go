package observe

import (
	"context"
	"errors"
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
)

func TestObserverDefaultTimeoutAndColdStartRetry(t *testing.T) {
	disp := domain.DisplayInfo{
		ID:             "disp-1",
		Name:           "Main",
		LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720},
		PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720},
		ScaleFactor:    1.0,
		IsPrimary:      true,
	}
	win := domain.WindowIdentity{
		WindowID:             "win-1",
		PID:                  100,
		ProcessStartUnixNano: 1000,
		AppID:                "com.apple.Safari",
		Title:                "Browser",
		Bounds:               domain.Rect{X: 10, Y: 10, Width: 800, Height: 600},
		Integrity:            domain.IntegrityMedium,
	}
	frame := solidRGBA(320, 180, color.RGBA{R: 25, G: 35, B: 45, A: 255})

	// 1. Default capture timeout raised to 4500ms for ScreenCaptureKit cold start.
	defaultObs := newWithBackend(&fakeBackend{}, Options{})
	if defaultObs.captureTimeout != 4500*time.Millisecond {
		t.Fatalf("default captureTimeout = %v, want 4500ms", defaultObs.captureTimeout)
	}

	// 2. First capture failing with context.DeadlineExceeded retries once and marks warmCaptureDone.
	fb := &fakeBackend{
		displays:   []domain.DisplayInfo{disp},
		activeWin:  win,
		frames:     map[string]*image.RGBA{"disp-1": frame},
		captureErr: context.DeadlineExceeded,
	}
	fb.onCapture = func() {
		fb.mu.Lock()
		if fb.captureCalls == 1 {
			fb.captureErr = nil
		}
		fb.mu.Unlock()
	}
	obs := newWithBackend(fb, Options{CaptureTimeout: 200 * time.Millisecond})
	req := ports.CaptureRequest{SessionID: "s1", Epoch: 1, ShareMode: domain.ShareFollowActive}
	if _, err := obs.Capture(context.Background(), req); err != nil {
		t.Fatalf("expected cold-start retry to succeed, got %v", err)
	}
	if fb.captureCalls != 2 || !obs.warmCaptureDone.Load() {
		t.Fatalf("expected 2 capture calls and warmCaptureDone=true, got calls=%d warm=%v", fb.captureCalls, obs.warmCaptureDone.Load())
	}

	// 3. Subsequent DeadlineExceeded after warmCaptureDone must NOT retry.
	fb.mu.Lock()
	fb.captureCalls = 0
	fb.captureErr = context.DeadlineExceeded
	fb.onCapture = nil
	fb.mu.Unlock()
	if _, err := obs.Capture(context.Background(), req); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
	if fb.captureCalls != 1 {
		t.Fatalf("warm observer must not retry DeadlineExceeded, got %d calls", fb.captureCalls)
	}

	// 4. First capture timing out with darwin-style ErrCaptureTimeout + expired capCtx retries once.
	fb2 := &fakeBackend{
		displays:  []domain.DisplayInfo{disp},
		activeWin: win,
		frames:    map[string]*image.RGBA{"disp-1": frame},
	}
	slow := &slowFirstCaptureBackend{fakeBackend: fb2}
	obs2 := newWithBackend(slow, Options{CaptureTimeout: 40 * time.Millisecond})
	if _, err := obs2.Capture(context.Background(), req); err != nil {
		t.Fatalf("expected cold-start ErrCaptureTimeout retry to succeed, got %v", err)
	}
	if slow.attempts != 2 || fb2.captureCalls != 1 {
		t.Fatalf("expected 2 attempts (1 timeout + 1 success), got attempts=%d successes=%d", slow.attempts, fb2.captureCalls)
	}

	// 5. Cold-start retry is executed at most ONCE per Observer even if both cold attempts time out.
	fb3 := &fakeBackend{
		displays:   []domain.DisplayInfo{disp},
		activeWin:  win,
		frames:     map[string]*image.RGBA{"disp-1": frame},
		captureErr: context.DeadlineExceeded,
	}
	obs3 := newWithBackend(fb3, Options{CaptureTimeout: 40 * time.Millisecond})
	if _, err := obs3.Capture(context.Background(), req); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded on double cold timeout, got %v", err)
	}
	if fb3.captureCalls != 2 {
		t.Fatalf("expected 2 attempts on first double cold timeout, got %d", fb3.captureCalls)
	}
	if _, err := obs3.Capture(context.Background(), req); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded on subsequent call, got %v", err)
	}
	if fb3.captureCalls != 3 {
		t.Fatalf("cold retry must fire at most ONCE per Observer (total 3 calls across 2 Captures), got %d", fb3.captureCalls)
	}
}

type slowFirstCaptureBackend struct {
	*fakeBackend
	attempts int
}

func (s *slowFirstCaptureBackend) CaptureDisplays(
	ctx context.Context,
	displays []domain.DisplayInfo,
	excludePIDs []int,
	excludeWindowIDs []uint64,
	isSensitive SensitiveClassifier,
) ([]privacy.RawDisplayFrame, error) {
	s.mu.Lock()
	s.attempts++
	attempt := s.attempts
	s.mu.Unlock()
	if attempt == 1 {
		<-ctx.Done()
		return nil, ErrCaptureTimeout
	}
	return s.fakeBackend.CaptureDisplays(ctx, displays, excludePIDs, excludeWindowIDs, isSensitive)
}

func TestAXWebAreaHelpersAndPrioritization(t *testing.T) {
	if !isWebAreaAXRole("AXWebArea") || isWebAreaAXRole("AXGroup") {
		t.Fatal("isWebAreaAXRole mismatch")
	}
	if !isDeepAXContainerRole("AXScrollArea") || !isDeepAXContainerRole("AXWebArea") || !isDeepAXContainerRole("AXGroup") {
		t.Fatal("isDeepAXContainerRole should include AXScrollArea, AXWebArea, and AXGroup")
	}
	for _, role := range []string{"AXTextField", "AXSearchField", "AXTextArea", "AXButton", "AXLink", "AXCheckBox", "AXRadioButton", "AXPopUpButton", "AXComboBox"} {
		if !isInteractiveAXRole(role) {
			t.Fatalf("expected %q to be interactive", role)
		}
	}
	root := domain.Rect{X: 0, Y: 0, Width: 1200, Height: 800}
	if !axBoundsVisibleInWindow(domain.Rect{X: 100, Y: 100, Width: 200, Height: 40}, root, true) {
		t.Fatal("expected in-window rect to be visible")
	}
	if axBoundsVisibleInWindow(domain.Rect{X: 1400, Y: 100, Width: 200, Height: 40}, root, true) {
		t.Fatal("expected offscreen rect to be invisible")
	}

	var chrome, web []UIElement
	for i := 0; i < 35; i++ {
		chrome = append(chrome, UIElement{Role: "AXButton", Name: "tab", Bounds: domain.Rect{X: float64(i * 10), Y: 20, Width: 20, Height: 20}})
	}
	for i := 0; i < 15; i++ {
		web = append(web, UIElement{Role: "AXTextField", Name: "web-input", Bounds: domain.Rect{X: 100, Y: float64(100 + i*30), Width: 200, Height: 24}})
	}
	sensitive := []UIElement{{Role: "AXSecureTextField", Sensitive: true, Bounds: domain.Rect{X: 100, Y: 200, Width: 120, Height: 24}}}
	others := []UIElement{{Role: "AXStaticText", Name: "label", Bounds: domain.Rect{X: 10, Y: 10, Width: 40, Height: 12}}}

	merged, truncated := mergePrioritizedAXElements(42, 45, sensitive, web, chrome, others)
	if !truncated {
		t.Fatal("expected truncated=true when total exceeds maxElements")
	}
	if len(merged) != 45 {
		t.Fatalf("len(merged) = %d, want 45", len(merged))
	}
	if !merged[0].Sensitive {
		t.Fatal("sensitive element must appear first")
	}
	top40Web, top40Chrome := 0, 0
	for _, el := range merged[:40] {
		switch el.Name {
		case "web-input":
			top40Web++
		case "tab":
			top40Chrome++
		}
	}
	if top40Web != 15 || top40Chrome != 24 {
		t.Fatalf("expected balanced Top-40 (1 sensitive + 15 web + 24 chrome), got web=%d chrome=%d", top40Web, top40Chrome)
	}
}
