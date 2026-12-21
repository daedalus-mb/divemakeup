package executor

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestV078ShouldUseClipboardFastPaste(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		{"", false},
		{"hello", false},
		{"1234567890", false},
		{"12345678901", true},
		{"中文", true},
		{"café", true},
		{"https://x.y", true},
		{"a://b", true},
		{"hello\x00world longer string", false},
	}
	for _, tc := range cases {
		if got := shouldUseClipboardFastPaste(tc.text); got != tc.want {
			t.Fatalf("shouldUseClipboardFastPaste(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}
}

func TestV078AXDirectPressRoleAndBoundsHelpers(t *testing.T) {
	for _, role := range []string{"AXButton", "AXLink", "AXMenuItem", "AXCheckBox", "AXRadioButton", "AXPopUpButton", "AXTab"} {
		if !isDiscretePressableAXRole(role) {
			t.Fatalf("expected %q to be discrete pressable", role)
		}
	}
	for _, role := range []string{"AXGroup", "AXWindow", "AXWebArea", "AXTextField", "AXTextArea", "AXStaticText"} {
		if isDiscretePressableAXRole(role) {
			t.Fatalf("expected %q NOT to be discrete pressable", role)
		}
	}
	for _, role := range []string{"AXTextField", "AXTextArea", "AXSecureTextField", "AXComboBox", "AXWindow", "AXWebArea"} {
		if !isEditableOrContainerStopAXRole(role) {
			t.Fatalf("expected %q to stop parent walk", role)
		}
	}

	r := domain.Rect{X: 100, Y: 200, Width: 80, Height: 30}
	if !axRectContainsWithMargin(r, 100, 200, 2) {
		t.Fatal("exact corner should be contained")
	}
	if !axRectContainsWithMargin(r, 98, 232, 2) {
		t.Fatal("point within 2px margin should be contained")
	}
	if axRectContainsWithMargin(r, 97.9, 215, 2) {
		t.Fatal("point outside 2px margin must be rejected")
	}

	for _, code := range []int32{kAXErrorActionUnsupported, kAXErrorAttributeUnsupported, kAXErrorAPIDisabled, kAXErrorNoValue, kAXErrorCannotComplete} {
		if !isFallbackSafeAXPressError(code) {
			t.Fatalf("expected AXError %d to be fallback-safe", code)
		}
	}
	if isFallbackSafeAXPressError(-25200) {
		t.Fatal("kAXErrorFailure (-25200) must not blindly fall back to CGEvent")
	}
	for _, fmtID := range []uint32{1, 7, 13, 16} {
		if !isAllowedWinPlainTextClipboardFormat(fmtID) {
			t.Fatalf("expected clipboard format %d allowed", fmtID)
		}
	}
	for _, fmtID := range []uint32{2, 8, 15, 49152} {
		if isAllowedWinPlainTextClipboardFormat(fmtID) {
			t.Fatalf("expected rich/custom clipboard format %d rejected", fmtID)
		}
	}

	if !isPlainTextPasteboardType("public.utf8-plain-text") || !isPlainTextPasteboardType("NSStringPboardType") {
		t.Fatal("plain text pasteboard types must be accepted")
	}
	for _, rich := range []string{"public.file-url", "public.png", "public.tiff", "public.rtf", "public.html"} {
		if isPlainTextPasteboardType(rich) {
			t.Fatalf("rich pasteboard type %q must be rejected", rich)
		}
	}
}

func TestV078WaitForUserMouseRelease(t *testing.T) {
	// Immediate pass when nil or false.
	if err := waitForUserMouseRelease(context.Background(), nil); err != nil {
		t.Fatalf("nil isHeld error: %v", err)
	}
	if err := waitForUserMouseRelease(context.Background(), func() bool { return false }); err != nil {
		t.Fatalf("false isHeld error: %v", err)
	}

	// Waits until user releases mouse button.
	var checks atomic.Int32
	start := time.Now()
	err := waitForUserMouseRelease(context.Background(), func() bool {
		return checks.Add(1) <= 3
	})
	if err != nil {
		t.Fatalf("waitForUserMouseRelease error: %v", err)
	}
	if checks.Load() < 4 || time.Since(start) < 40*time.Millisecond {
		t.Fatalf("expected polling wait for release, checks=%d elapsed=%v", checks.Load(), time.Since(start))
	}

	// Fail closed with ErrUserMouseHeld when button remains held past wait deadline.
	err = waitForUserMouseReleaseWithTimeout(context.Background(), func() bool { return true }, 30*time.Millisecond)
	if !errors.Is(err, ErrUserMouseHeld) {
		t.Fatalf("expected ErrUserMouseHeld on timeout, got %v", err)
	}

	// Respects context cancellation promptly.
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	err = waitForUserMouseRelease(ctx, func() bool { return true })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
}

func TestV078ChunkUTF16PreserveSurrogates(t *testing.T) {
	// 15 ASCII units + 1 emoji (2 UTF-16 units) + "z" => must split [15 ASCII], [surrogate pair + 'z'].
	text := "123456789012345😀z"
	chunks := chunkUTF16PreserveSurrogates(text, 16)
	if len(chunks) != 2 {
		t.Fatalf("expected 2 chunks, got %d (%v)", len(chunks), chunks)
	}
	if len(chunks[0]) != 15 {
		t.Fatalf("chunk 0 len = %d, want 15 (must not split surrogate pair)", len(chunks[0]))
	}
	if len(chunks[1]) != 3 {
		t.Fatalf("chunk 1 len = %d, want 3 (2 surrogate units + 'z')", len(chunks[1]))
	}
	// Verify high surrogate (0xD83D) and low surrogate (0xDE00) stay together.
	if chunks[1][0] != 0xD83D || chunks[1][1] != 0xDE00 || chunks[1][2] != uint16('z') {
		t.Fatalf("unexpected chunk 1 UTF-16 units: %x", chunks[1])
	}
}

func TestV078ActionMovesPointer(t *testing.T) {
	if !actionMovesPointer(domain.Action{Kind: domain.ActionClick}) {
		t.Fatal("click moves pointer")
	}
	if !actionMovesPointer(domain.Action{Kind: domain.ActionScroll, TargetPoint: domain.Point{X: 10, Y: 20}}) {
		t.Fatal("positioned scroll moves pointer")
	}
	if actionMovesPointer(domain.Action{Kind: domain.ActionScroll, CoordinateLess: true}) {
		t.Fatal("zero-point scroll does not move pointer")
	}
	if actionMovesPointer(domain.Action{Kind: domain.ActionText, Text: "hi"}) {
		t.Fatal("text action does not move pointer")
	}
	if actionMovesPointer(domain.Action{Kind: domain.ActionHotkey, Keys: []string{"cmd", "t"}}) {
		t.Fatal("hotkey action does not move pointer")
	}
}
