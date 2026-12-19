package observe

import (
	"context"
	"image"
	"image/color"
	"testing"
	"time"
)

func TestV053FailClosedScreenLockStates(t *testing.T) {
	// macOS 3-state evaluation.
	if st := EvaluateDarwinSessionDictFlags(false, false, false, false, false); st != LockStateUnknown || !st.BlocksCapture() {
		t.Fatalf("nil darwin session dict must fail-closed Unknown, got %v", st)
	}
	if st := EvaluateDarwinSessionDictFlags(true, false, false, false, false); st != LockStateUnknown || !st.BlocksCapture() {
		t.Fatalf("missing onConsoleKey must fail-closed Unknown, got %v", st)
	}
	if st := EvaluateDarwinSessionDictFlags(true, true, false, false, false); st != LockStateLocked || !st.BlocksCapture() {
		t.Fatalf("onConsole=false must block as Locked, got %v", st)
	}
	if st := EvaluateDarwinSessionDictFlags(true, true, true, true, true); st != LockStateLocked || !st.BlocksCapture() {
		t.Fatalf("screenIsLocked=true must block as Locked, got %v", st)
	}
	if st := EvaluateDarwinSessionDictFlags(true, true, true, true, false); st != LockStateUnlocked || st.BlocksCapture() {
		t.Fatalf("onConsole=true && screenIsLocked=false must be Unlocked, got %v", st)
	}
	// Present-but-malformed non-CFBoolean CGSSessionScreenIsLocked MUST fail closed as Unknown (Codex A P1-1).
	if st := EvaluateDarwinSessionDictFlagsTyped(true, true, true, true, true, false, false); st != LockStateUnknown || !st.BlocksCapture() {
		t.Fatalf("malformed non-bool screenIsLocked must fail-closed Unknown, got %v", st)
	}
	// Genuinely absent CGSSessionScreenIsLocked on active console remains Unlocked.
	if st := EvaluateDarwinSessionDictFlagsTyped(true, true, true, true, false, true, false); st != LockStateUnlocked || st.BlocksCapture() {
		t.Fatalf("absent screenIsLocked on active console must be Unlocked, got %v", st)
	}

	// Windows screensaver 3-state evaluation.
	if st := EvaluateWindowsScreensaverCall(false, false); st != LockStateUnknown || !st.BlocksCapture() {
		t.Fatalf("SPI API failure must fail-closed Unknown, got %v", st)
	}
	if st := EvaluateWindowsScreensaverCall(true, true); st != LockStateLocked || !st.BlocksCapture() {
		t.Fatalf("screensaver running must block as Locked, got %v", st)
	}
	if st := EvaluateWindowsScreensaverCall(true, false); st != LockStateUnlocked || st.BlocksCapture() {
		t.Fatalf("screensaver not running must be Unlocked, got %v", st)
	}
}

func makeSolidRGBA(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func paintRectRGBA(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

func TestV053TemporalCaretFlickerFilterSettleOnly(t *testing.T) {
	bg := color.RGBA{R: 245, G: 245, B: 248, A: 255}
	fg := color.RGBA{R: 20, G: 24, B: 30, A: 255}

	frameA := makeSolidRGBA(128, 128, bg)
	frameB := makeSolidRGBA(128, 128, bg)
	// Narrow vertical 2x18px blinking text caret (matches caret bounds).
	paintRectRGBA(frameB, image.Rect(40, 30, 42, 48), fg)

	if !IsTemporalCaretFlicker(frameA, frameB, frameA) {
		t.Fatal("expected A->B->A narrow vertical 2x18 caret oscillation to be classified as caret flicker")
	}
	if !IsTemporalCaretFlicker(frameB, frameA, frameB) {
		t.Fatal("expected B->A->B narrow vertical 2x18 caret oscillation to be classified as caret flicker")
	}

	// Horizontal progress bar (40x4px) MUST NOT be suppressed!
	frameProg := makeSolidRGBA(128, 128, bg)
	paintRectRGBA(frameProg, image.Rect(20, 60, 60, 64), fg)
	if IsTemporalCaretFlicker(frameA, frameProg, frameA) {
		t.Fatal("horizontal progress bar must NEVER be misclassified as caret flicker")
	}

	// Sparse / hollow vertical indicator (only 4 corner pixels in 4x20 box, <75% fill) MUST NOT be suppressed (Codex A P2-5)!
	frameSparse := makeSolidRGBA(128, 128, bg)
	frameSparse.SetRGBA(40, 30, fg)
	frameSparse.SetRGBA(43, 30, fg)
	frameSparse.SetRGBA(40, 49, fg)
	frameSparse.SetRGBA(43, 49, fg)
	if IsTemporalCaretFlicker(frameA, frameSparse, frameA) {
		t.Fatal("sparse non-solid vertical pulse must NEVER be misclassified as caret flicker")
	}

	// Real non-oscillating change (A -> B -> C) MUST NOT be suppressed!
	frameC := makeSolidRGBA(128, 128, bg)
	paintRectRGBA(frameC, image.Rect(46, 30, 48, 48), fg)
	if IsTemporalCaretFlicker(frameA, frameB, frameC) {
		t.Fatal("non-oscillating A->B->C movement must NEVER be misclassified as caret flicker")
	}

	// Verify AdaptiveCaptureCache.WaitForScreenSettle settles cleanly despite continuous caret blinking.
	cache := NewAdaptiveCaptureCache()
	now := time.Now()
	cache.nowFn = func() time.Time { return now }

	cache.PushFrame(frameA) // t=0 (real frame)
	now = now.Add(100 * time.Millisecond)
	cache.PushFrame(frameB) // t=100ms (caret appears)
	now = now.Add(100 * time.Millisecond)
	f3 := cache.PushFrame(frameA) // t=200ms (A->B->A caret oscillation -> restores lastChangeAt=0!)
	if f3.Dirty {
		t.Fatal("expected caret flicker oscillation frame to report Dirty=false for settle timing")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, settled := cache.WaitForScreenSettle(ctx, 180*time.Millisecond, 500*time.Millisecond)
	if !settled {
		t.Fatal("expected WaitForScreenSettle to settle cleanly during blinking text caret")
	}
}
