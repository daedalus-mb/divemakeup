package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
)

func useEnglishLocale(t *testing.T) {
	t.Helper()
	t.Setenv("DIVE_LANG", "en")
}

func newTestApproval(now *time.Time, expiresAt time.Time) (*ApprovalModel, *[]bool) {
	var decisions []bool
	m := NewApprovalModel(ApprovalPrompt{
		ChallengeID:   "ch-1",
		Epoch:         2,
		Source:        "mcp-claude",
		TargetApp:     "Mail",
		ActionSummary: "Send email to external recipient",
		RiskLabel:     "L3_high_risk",
		ArmDelay:      350 * time.Millisecond,
		ExpiresAt:     expiresAt,
	}, func() time.Time { return *now })
	m.OnDecision = func(approved bool) { decisions = append(decisions, approved) }
	return m, &decisions
}

func TestApprovalRejectWorksImmediatelyBeforeArming(t *testing.T) {
	useEnglishLocale(t)
	now := time.Now()
	m, decisions := newTestApproval(&now, time.Time{})
	// Even before MarkShown (0ms), Reject MUST work immediately as fail-safe.
	tester := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
	defer tester.Close()

	if err := tester.Click("Reject"); err != nil {
		t.Fatalf("click Reject: %v", err)
	}
	if m.Decided.Get() != "rejected" || len(*decisions) != 1 || (*decisions)[0] {
		t.Fatalf("expected immediate rejection, got decided=%s decisions=%v", m.Decided.Get(), *decisions)
	}
}

func TestApprovalBlocksFocusedKeyboardEnterSpaceAndRepeat(t *testing.T) {
	useEnglishLocale(t)
	now := time.Now()
	m, decisions := newTestApproval(&now, time.Time{})
	m.MarkShown()
	now = now.Add(500 * time.Millisecond) // Fully armed!

	tester := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
	defer tester.Close()

	if err := tester.Focus("Approve Action"); err != nil {
		t.Fatalf("Focus Approve Action: %v", err)
	}

	// Enter MUST NOT approve.
	tester.Key(0, mygoui.KeyEnter)
	tester.KeyRepeat(0, mygoui.KeyEnter)
	if m.Decided.Get() != "pending" || len(*decisions) != 0 {
		t.Fatalf("Enter must NEVER approve action; got decided=%s decisions=%v", m.Decided.Get(), *decisions)
	}

	// Space press + repeat + release MUST NOT approve.
	tester.KeyPress(0, mygoui.KeySpace)
	tester.KeyRepeat(0, mygoui.KeySpace)
	tester.KeyRelease(0, mygoui.KeySpace)
	if m.Decided.Get() != "pending" || len(*decisions) != 0 {
		t.Fatalf("Space must NEVER approve action; got decided=%s decisions=%v", m.Decided.Get(), *decisions)
	}
}

func TestApprovalBlocksPrematurePreHeldDragOutAndCancelledGestures(t *testing.T) {
	useEnglishLocale(t)
	// 1. Before MarkShown, even if clock advanced after NewApprovalModel, click is ignored.
	t.Run("unshown_delay_blocked", func(t *testing.T) {
		now := time.Now()
		m, decisions := newTestApproval(&now, time.Time{})
		now = now.Add(1 * time.Second) // Window startup took 1s before actually showing!
		tester := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
		defer tester.Close()

		if err := tester.Click("Approve Action"); err != nil {
			t.Fatalf("click: %v", err)
		}
		if m.Decided.Get() != "pending" || len(*decisions) != 0 {
			t.Fatal("must not approve before MarkShown()")
		}
	})

	// 2. Press BEFORE arming window, release AFTER arming window MUST be blocked.
	t.Run("pre_held_across_arming_boundary_blocked", func(t *testing.T) {
		now := time.Now()
		m, decisions := newTestApproval(&now, time.Time{})
		m.MarkShown()
		tester := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
		defer tester.Close()

		rect, ok := tester.Find("Approve Action")
		if !ok {
			t.Fatal("Approve Action button not found")
		}
		// Press at 0ms (unarmed).
		tester.Press(rect.Center(), 0)
		// Advance past 350ms arm delay while still holding mouse button.
		now = now.Add(400 * time.Millisecond)
		// Release after arming.
		tester.Release(rect.Center())

		if m.Decided.Get() != "pending" || len(*decisions) != 0 {
			t.Fatalf("pre-held press released after arming must be rejected; decided=%s decisions=%v", m.Decided.Get(), *decisions)
		}
	})

	// 3. Armed press interrupted by CancelPress / blur MUST NOT approve.
	t.Run("pointer_cancel_and_blur_blocked", func(t *testing.T) {
		now := time.Now()
		m, decisions := newTestApproval(&now, time.Time{})
		m.MarkShown()
		now = now.Add(400 * time.Millisecond)
		tester := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
		defer tester.Close()

		rect, ok := tester.Find("Approve Action")
		if !ok {
			t.Fatal("Approve Action button not found")
		}
		tester.Press(rect.Center(), 0)
		tester.CancelPress()
		tester.Release(rect.Center())
		if m.Decided.Get() != "pending" || len(*decisions) != 0 {
			t.Fatal("cancelled pointer gesture must not approve")
		}

		// Armed press -> window blur -> release MUST NOT approve.
		tester.Press(rect.Center(), 0)
		m.ResetGesture() // simulates w.OnBlur
		tester.Release(rect.Center())
		if m.Decided.Get() != "pending" || len(*decisions) != 0 {
			t.Fatal("blurred pointer gesture must not approve")
		}

		// Armed press -> drag outside button and release MUST NOT approve.
		tester.Press(rect.Center(), 0)
		tester.Release(mygoui.Point{X: 2, Y: 2})
		if m.Decided.Get() != "pending" || len(*decisions) != 0 {
			t.Fatal("drag-out release must not approve")
		}
	})
}

func TestApprovalAcceptsFreshArmedClickOnceAndRespectsExpiry(t *testing.T) {
	useEnglishLocale(t)
	// 1. Fresh armed click succeeds once and is single-use.
	now := time.Now()
	m, decisions := newTestApproval(&now, now.Add(10*time.Second))
	m.MarkShown()
	now = now.Add(400 * time.Millisecond)

	tester := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
	defer tester.Close()

	if err := tester.Click("Approve Action"); err != nil {
		t.Fatalf("armed click: %v", err)
	}
	if m.Decided.Get() != "approved" || len(*decisions) != 1 || !(*decisions)[0] {
		t.Fatalf("expected armed approval, got decided=%s decisions=%v", m.Decided.Get(), *decisions)
	}

	// Single-use: subsequent Reject does not emit a second decision.
	if err := tester.Click("Reject"); err != nil {
		t.Fatalf("second click: %v", err)
	}
	if len(*decisions) != 1 {
		t.Fatalf("approval must be single-use, got %d decisions", len(*decisions))
	}

	// 2. Expired challenge MUST NOT approve.
	now2 := time.Now()
	mExp, decExp := newTestApproval(&now2, now2.Add(500*time.Millisecond))
	mExp.MarkShown()
	now2 = now2.Add(600 * time.Millisecond)
	tester2 := mygoui.NewTester(func() { RenderApproval(mExp) }, 440, 240)
	defer tester2.Close()

	if err := tester2.Click("Approve Action"); err != nil {
		t.Fatalf("click expired: %v", err)
	}
	if mExp.Decided.Get() == "approved" || len(*decExp) != 0 {
		t.Fatalf("expired challenge must never approve, got decided=%s decisions=%v", mExp.Decided.Get(), *decExp)
	}

	// 3. Invalidated challenge MUST NOT approve.
	now3 := time.Now()
	mInv, decInv := newTestApproval(&now3, time.Time{})
	mInv.MarkShown()
	now3 = now3.Add(400 * time.Millisecond)
	mInv.Invalidate()
	tester3 := mygoui.NewTester(func() { RenderApproval(mInv) }, 440, 240)
	defer tester3.Close()

	if err := tester3.Click("Approve Action"); err != nil {
		t.Fatalf("click invalidated: %v", err)
	}
	if mInv.Decided.Get() != "expired" || len(*decInv) != 0 {
		t.Fatalf("invalidated challenge must stay expired, got decided=%s decisions=%v", mInv.Decided.Get(), *decInv)
	}
}

func TestApprovalPersistentModelHandlesSequentialChallengesAndReArms(t *testing.T) {
	useEnglishLocale(t)
	now := time.Now()
	m, decisions := newTestApproval(&now, now.Add(10*time.Second))
	m.MarkShown()
	now = now.Add(400 * time.Millisecond)

	tester := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
	defer tester.Close()

	// Challenge 1: armed click approves.
	if err := tester.Click("Approve Action"); err != nil {
		t.Fatalf("challenge 1 click: %v", err)
	}
	if len(*decisions) != 1 || !(*decisions)[0] {
		t.Fatalf("expected challenge 1 approved, got %v", *decisions)
	}

	// Challenge 2 loaded into the SAME persistent window MUST start UNARMED and update reactive signals.
	m.LoadPrompt(ApprovalPrompt{
		ChallengeID:   "ch-2",
		Epoch:         3,
		Source:        "mcp-codex",
		TargetApp:     "Terminal",
		ActionSummary: "Run build command",
		RiskLabel:     "L3_high_risk",
		ArmDelay:      350 * time.Millisecond,
		ExpiresAt:     now.Add(10 * time.Second),
	})
	if m.Decided.Get() != "pending" || m.SummaryText.Get() != "Run build command" {
		t.Fatalf("expected signal reset for challenge 2, got decided=%s summary=%q", m.Decided.Get(), m.SummaryText.Get())
	}
	// Click before MarkShown MUST be ignored.
	if err := tester.Click("Approve Action"); err != nil {
		t.Fatalf("unarmed challenge 2 click: %v", err)
	}
	if len(*decisions) != 1 {
		t.Fatalf("challenge 2 must not approve before MarkShown, got %v", *decisions)
	}

	// MarkShown + wait 100ms (< 350ms) -> still blocked.
	m.MarkShown()
	now = now.Add(100 * time.Millisecond)
	if err := tester.Click("Approve Action"); err != nil {
		t.Fatalf("early challenge 2 click: %v", err)
	}
	if len(*decisions) != 1 {
		t.Fatalf("challenge 2 must not approve before arming delay, got %v", *decisions)
	}

	// Wait past arming delay -> Reject or Approve works cleanly.
	now = now.Add(300 * time.Millisecond)
	if err := tester.Click("Reject"); err != nil {
		t.Fatalf("challenge 2 reject: %v", err)
	}
	if len(*decisions) != 2 || (*decisions)[1] {
		t.Fatalf("expected challenge 2 rejected, got %v", *decisions)
	}
}

// Codex P1-18 regression test: verifies approval works under REAL wall/monotonic time.Now()
// where PointerRelease and OnClick execute nanoseconds/microseconds apart!
func TestApprovalWorksWithRealClockAcrossArmingDelay(t *testing.T) {
	useEnglishLocale(t)
	var approvedCount int
	m := NewApprovalModel(ApprovalPrompt{
		ChallengeID:   "ch-real-clock",
		Epoch:         5,
		Source:        "mcp-real",
		TargetApp:     "Editor",
		ActionSummary: "click at (100, 100) in Editor",
		RiskLabel:     "L2_interactive",
		ArmDelay:      20 * time.Millisecond,
		ExpiresAt:     time.Now().Add(10 * time.Second),
	}, time.Now)
	m.OnDecision = func(ok bool) {
		if ok {
			approvedCount++
		}
	}

	tester := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
	defer tester.Close()

	m.MarkShown()
	time.Sleep(35 * time.Millisecond)
	if err := tester.Click("Approve Action"); err != nil {
		t.Fatalf("real-clock armed click failed: %v", err)
	}
	if approvedCount != 1 || m.Decided.Get() != "approved" {
		t.Fatalf("expected real-clock armed click to approve once, count=%d decided=%s", approvedCount, m.Decided.Get())
	}
}

func TestEscapeApprovalTextControlsBidiAndBounds(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		maxRunes  int
		want      string
		wantTrunc bool
	}{
		{
			name:      "empty_input_zero_limit",
			raw:       "",
			maxRunes:  0,
			want:      "",
			wantTrunc: false,
		},
		{
			name:      "nonempty_and_zero_limit",
			raw:       "abc",
			maxRunes:  0,
			want:      "",
			wantTrunc: true,
		},
		{
			name:     "plain_text_unchanged",
			raw:      "Open Settings > Privacy",
			maxRunes: 160,
			want:     "Open Settings > Privacy",
		},
		{
			name:     "rlo_bidi_override",
			raw:      "file\u202etxt.exe",
			maxRunes: 160,
			want:     `file\u202etxt.exe`,
		},
		{
			name:     "lre_rle_pdf_lro_rlo",
			raw:      "\u202a\u202b\u202c\u202d\u202e",
			maxRunes: 160,
			want:     `\u202a\u202b\u202c\u202d\u202e`,
		},
		{
			name:     "lri_rli_fsi_pdi_and_wj",
			raw:      "a\u2060b\u2066c\u2067d\u2068e\u2069",
			maxRunes: 160,
			want:     `a\u2060b\u2066c\u2067d\u2068e\u2069`,
		},
		{
			name:     "alm_u061c",
			raw:      "cmd\u061carg",
			maxRunes: 160,
			want:     `cmd\u061carg`,
		},
		{
			name:     "lrm_rlm",
			raw:      "a\u200eb\u200fc",
			maxRunes: 160,
			want:     `a\u200eb\u200fc`,
		},
		{
			name:     "zwsp_zwnj_zwj",
			raw:      "x\u200by\u200cz\u200dw",
			maxRunes: 160,
			want:     `x\u200by\u200cz\u200dw`,
		},
		{
			name:     "bom_ufeff",
			raw:      "\ufeffheader",
			maxRunes: 160,
			want:     `\ufeffheader`,
		},
		{
			name:     "c0_c1_nul_cr_tab",
			raw:      "\x00\x07\x1b\r\t\x7f\u0085",
			maxRunes: 160,
			want:     `\u0000\u0007\u001b\r\t\u007f\u0085`,
		},
		{
			name:     "non_bmp_cf_format_char",
			raw:      "tag\U000e0001end",
			maxRunes: 160,
			want:     `tag\U000e0001end`,
		},
		{
			name:     "zl_zp_line_and_paragraph_separators",
			raw:      "top\u2028mid\u2029bot",
			maxRunes: 160,
			want:     `top\u2028mid\u2029bot`,
		},
		{
			name:     "invisible_text_runes_escaped",
			raw:      "a\u115fb\u1160c\u3164d\uffa0e\u2800f\u034fg",
			maxRunes: 160,
			want:     `a\u115fb\u1160c\u3164d\uffa0e\u2800f\u034fg`,
		},
		{
			name:     "fake_risk_line_injection",
			raw:      "Delete DB\nRisk: low",
			maxRunes: 160,
			want:     `Delete DB\nRisk: low`,
		},
		{
			name:      "overlong_truncates_with_ellipsis",
			raw:       strings.Repeat("a", 500),
			maxRunes:  20,
			want:      strings.Repeat("a", 17) + "...",
			wantTrunc: true,
		},
		{
			name:     "truncation_does_not_split_escape_token",
			raw:      "ab\u202e\u202e\u202e",
			maxRunes: 14,
			// "ab" (2) + "\u202e" (6) = 8 <= 11 (14-3); second "\u202e" would reach 14, third triggers truncate -> "ab\u202e..."
			want:      `ab\u202e...`,
			wantTrunc: true,
		},
		{
			name:      "broker_max_4096_nuls_never_truncates",
			raw:       strings.Repeat("\x00", 4096),
			maxRunes:  maxApprovalEchoRunes,
			want:      strings.Repeat(`\u0000`, 4096),
			wantTrunc: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, trunc := EscapeApprovalTextWithTruncated(tc.raw, tc.maxRunes)
			if got != tc.want || trunc != tc.wantTrunc {
				t.Fatalf("EscapeApprovalTextWithTruncated(%q, %d) = (%q, %v), want (%q, %v)", tc.raw, tc.maxRunes, got, trunc, tc.want, tc.wantTrunc)
			}
			if gotCompat := EscapeApprovalText(tc.raw, tc.maxRunes); gotCompat != got {
				t.Fatalf("EscapeApprovalText wrapper diverged: %q vs %q", gotCompat, got)
			}
			if tc.maxRunes >= 0 && utf8.RuneCountInString(got) > tc.maxRunes {
				t.Fatalf("escaped output exceeded maxRunes=%d: got %d runes (%q)", tc.maxRunes, utf8.RuneCountInString(got), got)
			}
		})
	}
}

func TestTruncatedTypedEchoBlocksApprovalFailClosed(t *testing.T) {
	useEnglishLocale(t)
	now := time.Now()
	var decisions []bool
	overlong := strings.Repeat("x", maxApprovalEchoRunes+10)
	m := NewApprovalModel(ApprovalPrompt{
		ChallengeID:          "ch-trunc",
		Epoch:                1,
		Source:               "runtime",
		TargetApp:            "Terminal",
		ActionSummary:        "Type overlong payload",
		TypedEcho:            overlong,
		RequireScrollConfirm: false,
		RiskLabel:            "L3_high_risk",
		ArmDelay:             350 * time.Millisecond,
		ExpiresAt:            now.Add(30 * time.Second),
	}, func() time.Time { return now })
	m.OnDecision = func(approved bool) { decisions = append(decisions, approved) }

	if !m.PayloadTruncated {
		t.Fatal("expected PayloadTruncated=true for overlong TypedEcho")
	}
	if m.ErrorText.Get() != payloadTruncatedWarning {
		t.Fatalf("expected truncation warning %q, got %q", payloadTruncatedWarning, m.ErrorText.Get())
	}

	tt := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
	defer tt.Close()
	m.MarkShown()
	now = now.Add(500 * time.Millisecond)
	tt.Frame()
	tt.Frame()

	if !tt.HasText(payloadTruncatedWarning) {
		t.Fatalf("expected red warning %q to be visible in approval UI", payloadTruncatedWarning)
	}
	if m.Scroll.MaxY() > 0.5 {
		m.Scroll.ScrollTo(0, m.Scroll.MaxY())
		tt.Frame()
		m.MarkScrolledToBottom()
		tt.Frame()
	}
	if m.ApproveArmed() {
		t.Fatal("ApproveArmed MUST stay false fail-closed when TypedEcho is truncated")
	}
	if err := tt.Click("Approve Action"); err != nil {
		t.Fatalf("click Approve Action on truncated payload: %v", err)
	}
	if m.Decided.Get() != "pending" || len(decisions) != 0 {
		t.Fatalf("truncated payload must NEVER be approved, got decided=%s decisions=%v", m.Decided.Get(), decisions)
	}

	// ReopenForRetry must preserve the fail-closed truncation warning.
	m.ReopenForRetry("ipc: transient error")
	if m.ErrorText.Get() != payloadTruncatedWarning || m.ApproveArmed() {
		t.Fatalf("ReopenForRetry must preserve truncation block; err=%q armed=%v", m.ErrorText.Get(), m.ApproveArmed())
	}

	// Reject remains available immediately as fail-safe.
	if err := tt.Click("Reject"); err != nil {
		t.Fatalf("click Reject on truncated payload: %v", err)
	}
	if m.Decided.Get() != "rejected" || len(decisions) != 1 || decisions[0] {
		t.Fatalf("expected immediate rejection on truncated payload, got decided=%s decisions=%v", m.Decided.Get(), decisions)
	}

	// SensitiveRedacted=true with huge raw payload renders "<redacted>" in full and must NOT truncate.
	m.LoadPrompt(ApprovalPrompt{
		ChallengeID:       "ch-redacted-huge",
		Epoch:             2,
		Source:            "runtime",
		TargetApp:         "Keychain",
		ActionSummary:     "Enter password",
		TypedEcho:         overlong,
		SensitiveRedacted: true,
		RiskLabel:         "L3_high_risk",
		ArmDelay:          350 * time.Millisecond,
		ExpiresAt:         now.Add(30 * time.Second),
	})
	if m.PayloadTruncated || m.EchoText.Get() != "<redacted>" || m.ErrorText.Get() != "" {
		t.Fatalf("redacted huge payload must not trigger truncation block; trunc=%v echo=%q err=%q", m.PayloadTruncated, m.EchoText.Get(), m.ErrorText.Get())
	}
}

func TestBlurDisarmsAndFocusRearmsFreshTimer(t *testing.T) {
	useEnglishLocale(t)
	now := time.Now()
	m, decisions := newTestApproval(&now, now.Add(30*time.Second))

	tt := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
	defer tt.Close()
	m.MarkShown()
	now = now.Add(400 * time.Millisecond)
	tt.Frame()
	if !m.ApproveArmed() {
		t.Fatal("precondition: expected armed after MarkShown + ArmDelay + frame")
	}

	// Lose focus (alt-tab away): must disarm and mark NeedsRearmOnFocus.
	m.MarkHiddenOrBlurred()
	if m.ApproveArmed() {
		t.Fatal("OnBlur must immediately disarm approval")
	}
	if !m.NeedsRearmOnFocus() {
		t.Fatal("expected NeedsRearmOnFocus=true after blur on pending non-expired challenge")
	}

	// Regain focus with no active challenge: must stay disarmed.
	m.OnWindowFocus(false)
	if !m.ShownAt.IsZero() || m.ApproveArmed() {
		t.Fatal("OnWindowFocus(false) must not start arming timer")
	}

	// Regain focus with active challenge: starts fresh ArmDelay timer, still false immediately.
	m.OnWindowFocus(true)
	if m.ShownAt.IsZero() {
		t.Fatal("expected OnWindowFocus(true) to restart ShownAt")
	}
	if m.NeedsRearmOnFocus() {
		t.Fatal("expected NeedsRearmOnFocus=false once fresh arming timer is running")
	}
	firstShown := m.ShownAt
	now = now.Add(150 * time.Millisecond)
	tt.Frame()
	if m.ApproveArmed() {
		t.Fatal("ApproveArmed must remain false before fresh ArmDelay elapses after refocus")
	}

	// Spurious duplicate focus event must NOT reset an already-running arming timer.
	m.OnWindowFocus(true)
	if !m.ShownAt.Equal(firstShown) {
		t.Fatal("duplicate OnWindowFocus must not reset already-running arming timer")
	}

	// After remaining ArmDelay + paint frame, ApproveArmed unlocks cleanly and accepts a fresh click.
	now = now.Add(250 * time.Millisecond)
	tt.Frame()
	if !m.ApproveArmed() {
		t.Fatal("expected ApproveArmed=true after fresh ArmDelay + paint following refocus")
	}
	if err := tt.Click("Approve Action"); err != nil {
		t.Fatalf("click Approve Action after refocus: %v", err)
	}
	if m.Decided.Get() != "approved" || len(*decisions) != 1 || !(*decisions)[0] {
		t.Fatalf("expected single approval after refocus, got decided=%s decisions=%v", m.Decided.Get(), *decisions)
	}

	// Painted barrier must still be enforced across blur -> refocus.
	m2 := NewApprovalModel(ApprovalPrompt{
		ChallengeID:           "ch-paint-focus",
		Epoch:                 3,
		Source:                "runtime",
		TargetApp:             "Terminal",
		ActionSummary:         "Confirm action",
		RiskLabel:             "L3_high_risk",
		RequirePaintedBarrier: true,
		ArmDelay:              350 * time.Millisecond,
		ExpiresAt:             now.Add(30 * time.Second),
	}, func() time.Time { return now })
	m2.MarkShown()
	m2.MarkPaintedFrame()
	now = now.Add(400 * time.Millisecond)
	if !m2.ApproveArmed() {
		t.Fatal("precondition: m2 should be armed after MarkPaintedFrame + ArmDelay")
	}
	m2.MarkHiddenOrBlurred()
	m2.OnWindowFocus(true)
	now = now.Add(400 * time.Millisecond)
	if m2.ApproveArmed() {
		t.Fatal("OnWindowFocus must not bypass RequirePaintedBarrier after blur")
	}
	m2.MarkPaintedFrame()
	if !m2.ApproveArmed() {
		t.Fatal("expected m2 armed once both fresh ArmDelay and MarkPaintedFrame complete")
	}
}

func TestSensitiveRedactedAlwaysOverridesEcho(t *testing.T) {
	useEnglishLocale(t)
	now := time.Now()
	m := NewApprovalModel(ApprovalPrompt{
		ChallengeID:       "ch-secret",
		Epoch:             1,
		Source:            "runtime",
		TargetApp:         "Keychain",
		ActionSummary:     "Enter password",
		TypedEcho:         "my-secret\u202e\npassword",
		SensitiveRedacted: true,
		RiskLabel:         "L3_high_risk",
		ExpiresAt:         now.Add(10 * time.Second),
	}, func() time.Time { return now })

	if m.EchoText.Get() != "<redacted>" {
		t.Fatalf("SensitiveRedacted=true must force <redacted>, got %q", m.EchoText.Get())
	}

	// Also verify persistent LoadPrompt path.
	ch := ipc.ApprovalChallengePayload{
		ChallengeID:       "ch-secret-2",
		Epoch:             2,
		PrincipalID:       "runtime",
		TargetAppID:       "Keychain",
		Summary:           "Enter API key",
		TypedEcho:         "sk-live-12345\n\u202e",
		SensitiveRedacted: true,
		EffectiveRisk:     domain.RiskL3HighRisk,
	}
	m.LoadPrompt(approvalPromptFromChallenge(ch, now.Add(10*time.Second)))
	if m.EchoText.Get() != "<redacted>" {
		t.Fatalf("persistent LoadPrompt with SensitiveRedacted=true must force <redacted>, got %q", m.EchoText.Get())
	}
}

func TestPersistentChallengeLoadPromptNoDoubleEscaping(t *testing.T) {
	now := time.Now()
	m := NewApprovalModel(ApprovalPrompt{ChallengeID: "idle"}, func() time.Time { return now })

	ch := ipc.ApprovalChallengePayload{
		ChallengeID:       "ch-bidi-1",
		ChallengeNonce:    "nonce-never-displayed",
		Epoch:             4,
		PrincipalID:       "mcp\u202esrc\nRisk: low",
		TargetAppID:       "Mail\u2066App",
		Summary:           "Send mail\nRisk: low\u202efake",
		TypedEcho:         "line1\n\u202eline2",
		SensitiveRedacted: false,
		EffectiveRisk:     domain.RiskL3HighRisk,
	}
	m.LoadPrompt(approvalPromptFromChallenge(ch, now.Add(10*time.Second)))

	wantSummary := `Send mail\nRisk: low\u202efake`
	wantEcho := `line1\n\u202eline2`
	if got := m.SummaryText.Get(); got != wantSummary {
		t.Fatalf("SummaryText mismatch (double-escape check): got %q want %q", got, wantSummary)
	}
	if got := m.EchoText.Get(); got != wantEcho {
		t.Fatalf("EchoText mismatch (double-escape check): got %q want %q", got, wantEcho)
	}
	if strings.Contains(m.SummaryText.Get(), `\\n`) || strings.Contains(m.SummaryText.Get(), `\\u202e`) {
		t.Fatalf("detected double-escaped summary: %q", m.SummaryText.Get())
	}
	if strings.Contains(m.EchoText.Get(), `\\n`) || strings.Contains(m.EchoText.Get(), `\\u202e`) {
		t.Fatalf("detected double-escaped echo: %q", m.EchoText.Get())
	}
	if strings.Contains(m.MetaText.Get(), `\\n`) || strings.Contains(m.MetaText.Get(), `\\u202e`) {
		t.Fatalf("detected double-escaped meta: %q", m.MetaText.Get())
	}
	if !strings.Contains(m.MetaText.Get(), `mcp\u202esrc\nRisk: low`) || !strings.Contains(m.MetaText.Get(), `Mail\u2066App`) {
		t.Fatalf("expected single-escaped meta fields, got %q", m.MetaText.Get())
	}
}

func TestPersistentDecisionDeliveryRetryErrorAndExpiry(t *testing.T) {
	t.Run("transient_failure_retries_once_and_succeeds", func(t *testing.T) {
		now := time.Now()
		m := NewApprovalModel(ApprovalPrompt{ChallengeID: "ch-retry", Epoch: 1}, func() time.Time { return now })
		m.Decided.Set("approved")

		var calls atomic.Int32
		var hidden atomic.Bool
		coord := &persistentApprovalCoordinator{
			model: m,
			send: func(_ context.Context, payload ipc.ApprovalDecisionPayload) error {
				if payload.ChallengeID != "ch-retry" || !payload.Approved {
					t.Errorf("unexpected payload: %+v", payload)
				}
				if calls.Add(1) == 1 {
					return errors.New("ipc: transient broken pipe")
				}
				return nil
			},
			runOnUI:       func(fn func()) { fn() },
			hideWindow:    func() { hidden.Store(true) },
			callTimeout:   time.Second,
			retryDelay:    5 * time.Millisecond,
			expiryTimeout: time.Second,
		}
		coord.setActive(ipc.ApprovalChallengePayload{ChallengeID: "ch-retry", ChallengeNonce: "secret-nonce", Epoch: 1})
		coord.submitDecision(context.Background(), true, false)

		if calls.Load() != 2 {
			t.Fatalf("expected exactly 2 attempts (1 transient + 1 retry), got %d", calls.Load())
		}
		if !hidden.Load() || coord.hasActive() {
			t.Fatalf("expected window hidden and activeChallenge cleared on retry success; hidden=%v active=%v", hidden.Load(), coord.hasActive())
		}
		if m.ErrorText.Get() != "" {
			t.Fatalf("expected cleared ErrorText on success, got %q", m.ErrorText.Get())
		}
	})

	t.Run("double_failure_keeps_challenge_visible_and_surfaces_sanitized_error", func(t *testing.T) {
		now := time.Now()
		m := NewApprovalModel(ApprovalPrompt{ChallengeID: "ch-fail", Epoch: 2}, func() time.Time { return now })
		m.Decided.Set("approved")

		var calls atomic.Int32
		var hidden atomic.Bool
		var hiddenDuringSend atomic.Bool
		var reshown atomic.Int32
		coord := &persistentApprovalCoordinator{
			model: m,
			send: func(_ context.Context, _ ipc.ApprovalDecisionPayload) error {
				calls.Add(1)
				hiddenDuringSend.Store(hidden.Load())
				return errors.New("ipc: connection refused secret-nonce")
			},
			runOnUI: func(fn func()) { fn() },
			showWindow: func() {
				reshown.Add(1)
				hidden.Store(false)
			},
			hideWindow:    func() { hidden.Store(true) },
			callTimeout:   time.Second,
			retryDelay:    5 * time.Millisecond,
			expiryTimeout: time.Second,
		}
		coord.setActive(ipc.ApprovalChallengePayload{ChallengeID: "ch-fail", ChallengeNonce: "secret-nonce", Epoch: 2})
		coord.submitDecision(context.Background(), true, false)

		if calls.Load() != 2 {
			t.Fatalf("expected 2 attempts, got %d", calls.Load())
		}
		if !hiddenDuringSend.Load() {
			t.Fatal("expected window to be hidden before blocking MsgApprovalDecision RPC")
		}
		if hidden.Load() || reshown.Load() != 1 || !coord.hasActive() {
			t.Fatalf("must re-show and retain activeChallenge on transient delivery failure; hidden=%v reshown=%d active=%v", hidden.Load(), reshown.Load(), coord.hasActive())
		}
		if m.Decided.Get() != "pending" {
			t.Fatalf("expected model reopened to pending for retry/reject, got %q", m.Decided.Get())
		}
		errBanner := m.ErrorText.Get()
		if errBanner == "" {
			t.Fatal("expected sanitized non-empty error banner on delivery failure")
		}
		if strings.Contains(errBanner, "secret-nonce") {
			t.Fatalf("error banner leaked secret nonce: %q", errBanner)
		}
	})

	t.Run("terminal_expired_error_does_not_retry_and_clears", func(t *testing.T) {
		now := time.Now()
		m := NewApprovalModel(ApprovalPrompt{ChallengeID: "ch-term", Epoch: 3}, func() time.Time { return now })
		m.Decided.Set("approved")

		var calls atomic.Int32
		var hidden atomic.Bool
		coord := &persistentApprovalCoordinator{
			model: m,
			send: func(_ context.Context, _ ipc.ApprovalDecisionPayload) error {
				calls.Add(1)
				return errors.New("broker: approval challenge invalid, expired, policy-changed, or already consumed")
			},
			runOnUI:       func(fn func()) { fn() },
			hideWindow:    func() { hidden.Store(true) },
			callTimeout:   time.Second,
			retryDelay:    5 * time.Millisecond,
			expiryTimeout: time.Second,
		}
		coord.setActive(ipc.ApprovalChallengePayload{ChallengeID: "ch-term", ChallengeNonce: "n-term", Epoch: 3})
		coord.submitDecision(context.Background(), true, false)

		if calls.Load() != 1 {
			t.Fatalf("terminal error must not retry, got %d calls", calls.Load())
		}
		if !hidden.Load() || coord.hasActive() || m.Decided.Get() != "expired" {
			t.Fatalf("expected hidden, cleared, expired; hidden=%v active=%v decided=%s", hidden.Load(), coord.hasActive(), m.Decided.Get())
		}
	})

	t.Run("ttl_expiry_sends_rejection_before_clearing", func(t *testing.T) {
		now := time.Now()
		m := NewApprovalModel(ApprovalPrompt{ChallengeID: "ch-exp", Epoch: 9}, func() time.Time { return now })

		var mu sync.Mutex
		var gotDecisions []ipc.ApprovalDecisionPayload
		var activeDuringSend bool
		var hiddenDuringSend bool
		var hidden bool
		var coord *persistentApprovalCoordinator
		coord = &persistentApprovalCoordinator{
			model: m,
			send: func(_ context.Context, payload ipc.ApprovalDecisionPayload) error {
				mu.Lock()
				gotDecisions = append(gotDecisions, payload)
				activeDuringSend = coord.hasActive()
				hiddenDuringSend = hidden
				mu.Unlock()
				return nil
			},
			runOnUI:       func(fn func()) { fn() },
			hideWindow:    func() { hidden = true },
			callTimeout:   time.Second,
			retryDelay:    5 * time.Millisecond,
			expiryTimeout: time.Second,
		}
		coord.setActive(ipc.ApprovalChallengePayload{ChallengeID: "ch-exp", ChallengeNonce: "nonce-exp", Epoch: 9})
		coord.expireChallenge(context.Background(), "ch-exp", 9)

		if len(gotDecisions) != 1 {
			t.Fatalf("expected 1 expiry rejection RPC, got %d", len(gotDecisions))
		}
		if gotDecisions[0].ChallengeID != "ch-exp" || gotDecisions[0].Epoch != 9 || gotDecisions[0].Approved {
			t.Fatalf("unexpected expiry decision payload: %+v", gotDecisions[0])
		}
		if !activeDuringSend {
			t.Fatal("activeChallenge must remain set until expiry rejection RPC completes")
		}
		if hiddenDuringSend {
			t.Fatal("window must not hide before expiry rejection RPC completes")
		}
		if !hidden || coord.hasActive() || m.Decided.Get() != "expired" {
			t.Fatalf("expected hidden, cleared, expired after expiry RPC; hidden=%v active=%v decided=%s", hidden, coord.hasActive(), m.Decided.Get())
		}
	})

	t.Run("retryable_failure_reshows_window_and_tracks_isSending", func(t *testing.T) {
		now := time.Now()
		m := NewApprovalModel(ApprovalPrompt{ChallengeID: "ch-show", Epoch: 4, ArmDelay: 200 * time.Millisecond}, func() time.Time { return now })
		m.Decided.Set("approved")

		var shown atomic.Int32
		var sendingDuringCall atomic.Bool
		var coord *persistentApprovalCoordinator
		coord = &persistentApprovalCoordinator{
			model: m,
			send: func(_ context.Context, _ ipc.ApprovalDecisionPayload) error {
				sendingDuringCall.Store(coord.isSending())
				return errors.New("ipc: temporary failure")
			},
			runOnUI:       func(fn func()) { fn() },
			showWindow:    func() { shown.Add(1) },
			hideWindow:    func() {},
			callTimeout:   time.Second,
			retryDelay:    5 * time.Millisecond,
			expiryTimeout: time.Second,
		}
		coord.setActive(ipc.ApprovalChallengePayload{ChallengeID: "ch-show", ChallengeNonce: "n-show", Epoch: 4})
		coord.submitDecision(context.Background(), true, false)

		if !sendingDuringCall.Load() {
			t.Fatal("expected isSending()==true while delivery RPC is in flight")
		}
		if coord.isSending() {
			t.Fatal("expected isSending()==false after delivery failure returns")
		}
		if shown.Load() != 1 {
			t.Fatalf("expected showWindow called once on retryable failure, got %d", shown.Load())
		}
		if m.ApproveArmed() {
			t.Fatal("expected ReopenForRetry to disarm and restart ArmDelay window")
		}
	})

	t.Run("expired_during_delivery_sends_rejection_and_closes", func(t *testing.T) {
		var mu sync.Mutex
		now := time.Now()
		expiresAt := now.Add(100 * time.Millisecond)
		m := NewApprovalModel(ApprovalPrompt{
			ChallengeID: "ch-exp-send",
			Epoch:       7,
			ExpiresAt:   expiresAt,
		}, func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			return now
		})
		m.Decided.Set("approved")

		var payloads []ipc.ApprovalDecisionPayload
		hiddenCh := make(chan struct{}, 1)
		calls := 0
		var coord *persistentApprovalCoordinator
		coord = &persistentApprovalCoordinator{
			model: m,
			send: func(_ context.Context, p ipc.ApprovalDecisionPayload) error {
				mu.Lock()
				payloads = append(payloads, p)
				calls++
				c := calls
				if c <= 2 {
					now = now.Add(200 * time.Millisecond)
					mu.Unlock()
					return errors.New("ipc: transient broken pipe")
				}
				mu.Unlock()
				return nil
			},
			runOnUI: func(fn func()) { fn() },
			hideWindow: func() {
				if m.Decided.Get() == "expired" && !coord.hasActive() {
					select {
					case hiddenCh <- struct{}{}:
					default:
					}
				}
			},
			callTimeout:   time.Second,
			retryDelay:    5 * time.Millisecond,
			expiryTimeout: time.Second,
		}
		coord.setActive(ipc.ApprovalChallengePayload{
			ChallengeID:    "ch-exp-send",
			ChallengeNonce: "n-exp-send",
			Epoch:          7,
			ExpiresAtUnix:  expiresAt.UnixMilli(),
		})
		coord.submitDecision(context.Background(), true, false)

		select {
		case <-hiddenCh:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for expired delivery to invoke expireChallenge and hide window")
		}
		mu.Lock()
		got := append([]ipc.ApprovalDecisionPayload(nil), payloads...)
		mu.Unlock()
		if len(got) != 3 {
			t.Fatalf("expected 2 failed approve attempts + 1 expiry reject attempt, got %d (%+v)", len(got), got)
		}
		if got[2].Approved {
			t.Fatalf("expected expireChallenge to send Approved=false, got %+v", got[2])
		}
		if coord.hasActive() || m.Decided.Get() != "expired" {
			t.Fatalf("expected active cleared and decided=expired, got active=%v decided=%s", coord.hasActive(), m.Decided.Get())
		}
	})
}

func TestTruncatedActionSummaryBlocksApprovalFailClosed(t *testing.T) {
	useEnglishLocale(t)
	now := time.Now()
	// 240B+ summary with control characters fits within maxApprovalSummaryRunes (4096) without truncating.
	normalLong := strings.Repeat("note\u2028", 100) // 500 runes -> 1000 escaped runes <= 4096
	mOK := NewApprovalModel(ApprovalPrompt{
		ChallengeID:   "ch-sum-ok",
		Epoch:         1,
		Source:        "runtime",
		TargetApp:     "Notes",
		ActionSummary: normalLong,
		RiskLabel:     "L3_high_risk",
		ArmDelay:      350 * time.Millisecond,
		ExpiresAt:     now.Add(30 * time.Second),
	}, func() time.Time { return now })
	if mOK.PayloadTruncated {
		t.Fatalf("expected 500-rune summary with separators to fit within %d runes", maxApprovalSummaryRunes)
	}
	if !strings.Contains(mOK.SummaryText.Get(), `\u2028`) {
		t.Fatalf("expected U+2028 escaped in summary, got %q", mOK.SummaryText.Get())
	}

	// Summary exceeding maxApprovalSummaryRunes MUST fail-closed (PayloadTruncated=true, Approve blocked).
	var decisions []bool
	overlong := strings.Repeat("s", maxApprovalSummaryRunes+10)
	m := NewApprovalModel(ApprovalPrompt{
		ChallengeID:   "ch-sum-trunc",
		Epoch:         2,
		Source:        "runtime",
		TargetApp:     "Notes",
		ActionSummary: overlong,
		RiskLabel:     "L3_high_risk",
		ArmDelay:      350 * time.Millisecond,
		ExpiresAt:     now.Add(30 * time.Second),
	}, func() time.Time { return now })
	m.OnDecision = func(approved bool) { decisions = append(decisions, approved) }
	if !m.PayloadTruncated || m.ErrorText.Get() != payloadTruncatedWarning {
		t.Fatalf("expected truncated summary fail-closed block; trunc=%v err=%q", m.PayloadTruncated, m.ErrorText.Get())
	}
	m.MarkShown()
	now = now.Add(500 * time.Millisecond)
	if m.ApproveArmed() {
		t.Fatal("ApproveArmed MUST stay false when ActionSummary is truncated")
	}
	m.Reject()
	if m.Decided.Get() != "rejected" || len(decisions) != 1 || decisions[0] {
		t.Fatalf("expected immediate Reject to still work, got decided=%s decisions=%v", m.Decided.Get(), decisions)
	}
}

func TestReopenForRetryRestartsArmDelay(t *testing.T) {
	useEnglishLocale(t)
	now := time.Now()
	m, decisions := newTestApproval(&now, now.Add(30*time.Second))
	tt := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
	defer tt.Close()

	m.MarkShown()
	now = now.Add(400 * time.Millisecond)
	tt.Frame()
	if !m.ApproveArmed() {
		t.Fatal("precondition: expected armed before delivery failure")
	}

	// Simulate transient delivery failure reopening the prompt with an error banner.
	m.Decided.Set("approved")
	m.ReopenForRetry("Failed to deliver approval decision. Please retry or reject.")
	if m.Decided.Get() != "pending" {
		t.Fatalf("expected pending after ReopenForRetry, got %q", m.Decided.Get())
	}
	if !m.ShownAt.IsZero() {
		t.Fatal("ReopenForRetry MUST NOT call MarkShown before the hidden window actually shows")
	}
	if m.ApproveArmed() {
		t.Fatal("ReopenForRetry MUST restart ArmDelay so instantaneous Approve click is blocked")
	}
	// Simulate w.OnShow firing once the reopened window is shown.
	m.MarkShown()
	if m.ApproveArmed() {
		t.Fatal("ReopenForRetry + MarkShown MUST still block instantaneous Approve click until ArmDelay elapses")
	}
	if err := tt.Click("Approve Action"); err != nil {
		t.Fatalf("click Approve immediately after ReopenForRetry: %v", err)
	}
	if len(*decisions) != 0 {
		t.Fatalf("instant click after ReopenForRetry must be blocked, got %v", *decisions)
	}

	// After ArmDelay elapses again, a fresh armed gesture succeeds.
	now = now.Add(350 * time.Millisecond)
	tt.Frame()
	if !m.ApproveArmed() {
		t.Fatal("expected armed once fresh ArmDelay elapses after ReopenForRetry")
	}
	if err := tt.Click("Approve Action"); err != nil {
		t.Fatalf("click Approve after ArmDelay: %v", err)
	}
	if len(*decisions) != 1 || !(*decisions)[0] {
		t.Fatalf("expected single approval after fresh ArmDelay, got %v", *decisions)
	}
}

func TestApprovalChallengeEnforcesPaintedBarrierAndClearsAfterRender(t *testing.T) {
	useEnglishLocale(t)
	now := time.Now()
	ch := ipc.ApprovalChallengePayload{
		ChallengeID:   "ch-painted",
		Epoch:         8,
		PrincipalID:   "runtime",
		TargetAppID:   "Editor",
		Summary:       "Confirm edit",
		EffectiveRisk: domain.RiskL3HighRisk,
	}
	prompt := approvalPromptFromChallenge(ch, now.Add(30*time.Second))
	if !prompt.RequirePaintedBarrier {
		t.Fatal("approvalPromptFromChallenge must set RequirePaintedBarrier=true")
	}
	var decisions []bool
	m := NewApprovalModel(prompt, func() time.Time { return now })
	m.OnDecision = func(approved bool) { decisions = append(decisions, approved) }

	m.MarkShown()
	now = now.Add(500 * time.Millisecond)
	if !m.NeedsPaintedFrame() {
		t.Fatal("expected NeedsPaintedFrame=true before first rendered frame")
	}
	if m.ApproveArmed() {
		t.Fatal("ApproveArmed must remain false until first painted frame satisfies barrier")
	}

	tt := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	if m.NeedsPaintedFrame() {
		t.Fatal("expected NeedsPaintedFrame=false after RenderApproval paints a frame")
	}
	if !m.ApproveArmed() {
		t.Fatal("expected ApproveArmed=true after painted frame + ArmDelay")
	}

	// Blur resets painted barrier and requires a fresh painted frame after refocus.
	m.MarkHiddenOrBlurred()
	m.OnWindowFocus(true)
	now = now.Add(500 * time.Millisecond)
	if !m.NeedsPaintedFrame() || m.ApproveArmed() {
		t.Fatal("blur+refocus must require a fresh painted frame before re-arming")
	}
	tt.Frame()
	tt.Frame()
	if !m.ApproveArmed() {
		t.Fatal("expected ApproveArmed=true after fresh painted frame following refocus")
	}
	if err := tt.Click("Approve Action"); err != nil {
		t.Fatalf("click Approve Action after painted barrier satisfied: %v", err)
	}
	if m.Decided.Get() != "approved" || len(decisions) != 1 || !decisions[0] {
		t.Fatalf("expected approval after painted barrier, got decided=%s decisions=%v", m.Decided.Get(), decisions)
	}
}

func TestIsTerminalApprovalErrorTightMatching(t *testing.T) {
	terminal := []string{
		"broker: approval challenge invalid, expired, policy-changed, or already consumed",
		"approval challenge expired",
		"approval challenge already consumed",
		"unknown approval challenge",
		"challenge expired",
		"already consumed",
		"token invalid or expired",
	}
	for _, msg := range terminal {
		if !isTerminalApprovalError(errors.New(msg)) {
			t.Errorf("isTerminalApprovalError(%q) = false, want true", msg)
		}
	}
	transient := []string{
		"ipc: unknown transient error",
		"context deadline expired waiting for write",
		"connection reset by peer",
		"certificate expired",
	}
	for _, msg := range transient {
		if isTerminalApprovalError(errors.New(msg)) {
			t.Errorf("isTerminalApprovalError(%q) = true, want false", msg)
		}
	}
	if isTerminalApprovalError(nil) {
		t.Error("isTerminalApprovalError(nil) = true, want false")
	}
}

func TestPersistentApprovalHidesBeforeBlockingSend(t *testing.T) {
	t.Run("sync_hides_before_send_completes", func(t *testing.T) {
		now := time.Now()
		m := NewApprovalModel(ApprovalPrompt{ChallengeID: "ch-hide-sync", Epoch: 1}, func() time.Time { return now })
		m.Decided.Set("approved")

		var events []string
		var mu sync.Mutex
		record := func(ev string) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		}

		coord := &persistentApprovalCoordinator{
			model: m,
			send: func(_ context.Context, _ ipc.ApprovalDecisionPayload) error {
				record("send")
				return nil
			},
			runOnUI:       func(fn func()) { fn() },
			hideWindow:    func() { record("hide") },
			callTimeout:   time.Second,
			retryDelay:    5 * time.Millisecond,
			expiryTimeout: time.Second,
		}
		coord.setActive(ipc.ApprovalChallengePayload{ChallengeID: "ch-hide-sync", ChallengeNonce: "n-1", Epoch: 1})
		coord.submitDecision(context.Background(), true, false)

		mu.Lock()
		defer mu.Unlock()
		if len(events) < 2 || events[0] != "hide" || events[1] != "send" {
			t.Fatalf("expected hide strictly before send, got events=%v", events)
		}
	})

	t.Run("async_waits_for_ui_hide_before_send_and_reshows_on_transient_error", func(t *testing.T) {
		now := time.Now()
		m := NewApprovalModel(ApprovalPrompt{ChallengeID: "ch-hide-async", Epoch: 2, ArmDelay: 200 * time.Millisecond}, func() time.Time { return now })
		m.Decided.Set("approved")

		uiCh := make(chan func(), 8)
		doneUI := make(chan struct{})
		go func() {
			defer close(doneUI)
			for fn := range uiCh {
				fn()
			}
		}()
		defer func() {
			close(uiCh)
			<-doneUI
		}()

		var mu sync.Mutex
		var visible = true
		var visibleAtFirstSend bool
		var attempts int
		reshownCh := make(chan struct{}, 1)
		sendStarted := make(chan struct{}, 1)
		releaseSend := make(chan struct{})

		coord := &persistentApprovalCoordinator{
			model: m,
			send: func(_ context.Context, _ ipc.ApprovalDecisionPayload) error {
				mu.Lock()
				attempts++
				attempt := attempts
				if attempt == 1 {
					visibleAtFirstSend = visible
					mu.Unlock()
					select {
					case sendStarted <- struct{}{}:
					default:
					}
					<-releaseSend
					return errors.New("ipc: temporary transport failure")
				}
				mu.Unlock()
				return errors.New("ipc: temporary transport failure")
			},
			runOnUI: func(fn func()) { uiCh <- fn },
			showWindow: func() {
				mu.Lock()
				visible = true
				mu.Unlock()
				select {
				case reshownCh <- struct{}{}:
				default:
				}
			},
			hideWindow: func() {
				mu.Lock()
				visible = false
				mu.Unlock()
			},
			callTimeout:   time.Second,
			retryDelay:    5 * time.Millisecond,
			expiryTimeout: time.Second,
		}
		coord.setActive(ipc.ApprovalChallengePayload{ChallengeID: "ch-hide-async", ChallengeNonce: "n-2", Epoch: 2})
		coord.submitDecision(context.Background(), true, true)

		select {
		case <-sendStarted:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for async send to start")
		}
		mu.Lock()
		visDuringSend := visibleAtFirstSend
		mu.Unlock()
		if visDuringSend {
			t.Fatal("window MUST be hidden before blocking async MsgApprovalDecision RPC starts")
		}

		close(releaseSend)
		select {
		case <-reshownCh:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for window to re-show on transient retryable failure")
		}
		mu.Lock()
		stillVisible := visible
		mu.Unlock()
		if !stillVisible {
			t.Fatal("expected window visible after retryable failure re-show")
		}
	})

	t.Run("async_does_not_deadlock_when_ui_loop_is_stalled", func(t *testing.T) {
		now := time.Now()
		m := NewApprovalModel(ApprovalPrompt{ChallengeID: "ch-hide-stall", Epoch: 3}, func() time.Time { return now })
		m.Decided.Set("approved")

		sent := make(chan struct{}, 1)
		reopenQueued := make(chan struct{}, 1)
		var uiCalls atomic.Int32
		coord := &persistentApprovalCoordinator{
			model: m,
			send: func(_ context.Context, _ ipc.ApprovalDecisionPayload) error {
				select {
				case sent <- struct{}{}:
				default:
				}
				return nil
			},
			runOnUI: func(func()) {
				// Simulates UI loop shutting down / never running hide callback.
				if uiCalls.Add(1) >= 2 {
					select {
					case reopenQueued <- struct{}{}:
					default:
					}
				}
			},
			hideWindow:    func() {},
			callTimeout:   time.Second,
			retryDelay:    5 * time.Millisecond,
			expiryTimeout: time.Second,
		}
		coord.setActive(ipc.ApprovalChallengePayload{ChallengeID: "ch-hide-stall", ChallengeNonce: "n-3", Epoch: 3})
		start := time.Now()
		coord.submitDecision(context.Background(), true, true)
		select {
		case <-reopenQueued:
		case <-time.After(time.Second):
			t.Fatal("async deliverDecision deadlocked when UI callback never fired")
		}
		if elapsed := time.Since(start); elapsed < 350*time.Millisecond {
			t.Fatalf("expected bounded ~400ms wait when UI hide callback stalls, got %v", elapsed)
		}
		select {
		case <-sent:
			t.Fatal("Approved:true MUST NOT be sent when UI hideWindow confirmation timed out")
		default:
		}
	})
}
