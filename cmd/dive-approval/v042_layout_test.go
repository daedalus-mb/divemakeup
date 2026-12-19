package main

import (
	"strings"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"
)

// TestApprovalActionsStayVisibleWithLongContentAtMinimumSize guards the v0.4.2 restyle (Codex P1):
// at the historical 440×240 minimum, long metadata, a long summary and a multi-line typed payload must
// scroll inside the content region while Reject and Approve stay fully inside the window and clickable.
func TestApprovalActionsStayVisibleWithLongContentAtMinimumSize(t *testing.T) {
	useEnglishLocale(t)
	now := time.Now()
	m := NewApprovalModel(ApprovalPrompt{
		ChallengeID:   "ch-long",
		Epoch:         7,
		Source:        "mcp-" + strings.Repeat("very-long-client-name-", 4),
		TargetApp:     strings.Repeat("Extremely Long Target Application Name ", 3),
		ActionSummary: strings.Repeat("Send a long message to an external recipient. ", 4),
		TypedEcho:     strings.Repeat("line of typed payload text that wraps\n", 4),
		RiskLabel:     "L3_high_risk",
		ArmDelay:      350 * time.Millisecond,
	}, func() time.Time { return now })
	var decisions []bool
	m.OnDecision = func(approved bool) { decisions = append(decisions, approved) }

	const w, h = 440, 240
	tt := mygoui.NewTester(func() { RenderApproval(m) }, w, h)
	defer tt.Close()
	tt.Frame()

	for _, label := range []string{"Reject", "Approve Action"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("%q not found", label)
		}
		if r.X < 0 || r.Y < 0 || r.X+r.W > w || r.Y+r.H > h || r.W <= 0 || r.H <= 0 {
			t.Fatalf("%q must stay fully inside the %dx%d window, got %+v", label, w, h, r)
		}
	}
	if err := tt.Click("Reject"); err != nil {
		t.Fatalf("Reject must stay clickable with long content: %v", err)
	}
	if m.Decided.Get() != "rejected" || len(decisions) != 1 || decisions[0] {
		t.Fatalf("expected rejection, got decided=%s decisions=%v", m.Decided.Get(), decisions)
	}
}

// TestApprovalScrollConfirmRequiresReadingCurrentChallenge (Codex v0.4.2 re-review P1): the long-payload
// confirmation only unlocks after the CURRENT challenge's content is scrolled to its end, and the scroll
// offset resets for every new challenge.
func TestApprovalScrollConfirmRequiresReadingCurrentChallenge(t *testing.T) {
	useEnglishLocale(t)
	now := time.Now()
	long := func(id string) ApprovalPrompt {
		return ApprovalPrompt{
			ChallengeID:          id,
			Epoch:                9,
			Source:               "runtime",
			TargetApp:            "Terminal",
			ActionSummary:        strings.Repeat("Type a long command into the terminal. ", 3),
			TypedEcho:            strings.Repeat("echo a long line of payload that keeps going\n", 12),
			RequireScrollConfirm: true,
			RiskLabel:            "L3_high_risk",
			ArmDelay:             350 * time.Millisecond,
		}
	}
	m := NewApprovalModel(long("c1"), func() time.Time { return now })
	tt := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
	defer tt.Close()
	tt.Frame()

	if m.Scroll.MaxY() <= 0 {
		t.Fatal("test precondition: long payload must overflow the bounded content region")
	}
	m.MarkScrolledToBottom() // attempted bypass before reading
	if !m.NeedScrollUnlock.Get() || m.scrolledToBottom {
		t.Fatal("confirmation must stay locked until the content is actually scrolled to the end")
	}

	m.Scroll.ScrollTo(0, m.Scroll.MaxY())
	tt.Frame()
	if err := tt.Click("Confirm Full Payload Read"); err != nil {
		t.Fatalf("click confirm after reading: %v", err)
	}
	if m.NeedScrollUnlock.Get() || !m.scrolledToBottom {
		t.Fatal("confirmation must unlock once the current challenge was read to the end")
	}

	// Approve end-to-end for c1 once read: armed fresh pointer gesture succeeds.
	m.MarkShown()
	now = now.Add(500 * time.Millisecond)
	if err := tt.Click("Approve Action"); err != nil {
		t.Fatalf("click Approve after reading: %v", err)
	}
	if m.Decided.Get() != "approved" {
		t.Fatalf("expected approval after reading to the end, got %s", m.Decided.Get())
	}

	// New challenge: before ANY frame is presented, the previous bottom position must not count.
	m.LoadPrompt(long("c2"))
	m.MarkScrolledToBottom()
	if !m.NeedScrollUnlock.Get() || m.scrolledToBottom {
		t.Fatal("confirmation before the new challenge is laid out must stay locked (stale scroll metrics)")
	}
	tt.Frame()
	if m.Scroll.Y() != 0 {
		t.Fatalf("scroll offset must reset for a new challenge, got %.1f", m.Scroll.Y())
	}
	m.MarkScrolledToBottom()
	if !m.NeedScrollUnlock.Get() || m.scrolledToBottom {
		t.Fatal("a new challenge must not inherit the previous challenge's read-to-bottom state")
	}
}

// TestApprovalShortMultilineOverflowRequiresReadToBottom (Codex v0.4.2 final P1): even when the
// broker did NOT set RequireScrollConfirm (payload < 240 bytes), a short multiline payload that
// physically overflows the bounded approval viewport MUST require scrolling to the end and clicking
// confirmation before Approve Action can arm.
func TestApprovalShortMultilineOverflowRequiresReadToBottom(t *testing.T) {
	useEnglishLocale(t)
	now := time.Now()
	// < 240B broker threshold, escaped multiline payload whose wrapped lines still overflow 440x240.
	shortMultiline := "step-01-alpha\nstep-02-bravo\nstep-03-charlie\nstep-04-delta\nstep-05-echo\nstep-06-foxtrot\nstep-07-golf\nstep-08-hotel\nstep-09-india\nstep-10-juliet\nstep-11-kilo\nrm -rf /tmp/x"
	if len(shortMultiline) >= 240 {
		t.Fatalf("test precondition failed: payload must be <240 bytes, got %d", len(shortMultiline))
	}
	m := NewApprovalModel(ApprovalPrompt{
		ChallengeID:          "ch-short-multi",
		Epoch:                11,
		Source:               "runtime",
		TargetApp:            "Terminal",
		ActionSummary:        "Run pasted shell command sequence inside active terminal session",
		TypedEcho:            shortMultiline,
		RequireScrollConfirm: false,
		RiskLabel:            "L3_high_risk",
		ArmDelay:             350 * time.Millisecond,
	}, func() time.Time { return now })
	var decisions []bool
	m.OnDecision = func(approved bool) { decisions = append(decisions, approved) }

	tt := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
	defer tt.Close()
	m.MarkShown()
	now = now.Add(500 * time.Millisecond)
	tt.Frame()
	tt.Frame() // allow dynamic Confirm button to mount once MaxY > 0 is measured

	if m.Scroll.MaxY() <= 0.5 {
		t.Fatalf("test precondition: short multiline payload must overflow bounded viewport, maxY=%.1f", m.Scroll.MaxY())
	}
	if m.ApproveArmed() {
		t.Fatal("Approve must stay unarmed while short multiline payload overflows and has not been read to bottom")
	}
	if err := tt.Click("Approve Action"); err != nil {
		t.Fatalf("click Approve Action while locked: %v", err)
	}
	if m.Decided.Get() != "pending" || len(decisions) != 0 {
		t.Fatalf("Approve must ignore clicks before read-to-bottom confirmation, got decided=%s decisions=%v", m.Decided.Get(), decisions)
	}
	if !tt.HasText("Confirm Full Payload Read") {
		t.Fatal("Confirm Full Payload Read button must appear when short multiline payload overflows")
	}

	// Scroll to bottom, confirm, then Approve must unlock and accept a fresh click.
	m.Scroll.ScrollTo(0, m.Scroll.MaxY())
	tt.Frame()
	if err := tt.Click("Confirm Full Payload Read"); err != nil {
		t.Fatalf("click Confirm Full Payload Read at bottom: %v", err)
	}
	tt.Frame()
	if !m.ApproveArmed() {
		t.Fatal("Approve must arm after scrolling to bottom and confirming full payload read")
	}
	if err := tt.Click("Approve Action"); err != nil {
		t.Fatalf("click Approve Action after confirmation: %v", err)
	}
	if m.Decided.Get() != "approved" || len(decisions) != 1 || !decisions[0] {
		t.Fatalf("expected approval after read-to-bottom confirmation, got decided=%s decisions=%v", m.Decided.Get(), decisions)
	}
}

// TestApprovalLongToFittingSequentialChallengeClearsOverflow (Codex v0.4.2 sign-off P2): loading a
// fitting challenge after an unconfirmed overflowing challenge MUST measure the new content cleanly
// without the confirmation button perpetuating stale overflow, and all 3 action buttons must stay
// inside the 440×240 minimum window while overflowing.
func TestApprovalLongToFittingSequentialChallengeClearsOverflow(t *testing.T) {
	useEnglishLocale(t)
	now := time.Now()
	var decisions []bool
	m := NewApprovalModel(ApprovalPrompt{
		ChallengeID:          "ch-overflow-1",
		Epoch:                12,
		Source:               "runtime",
		TargetApp:            "Terminal",
		ActionSummary:        "Run long command",
		TypedEcho:            strings.Repeat("echo line\n", 12),
		RequireScrollConfirm: true,
		RiskLabel:            "L3_high_risk",
		ArmDelay:             350 * time.Millisecond,
	}, func() time.Time { return now })
	m.OnDecision = func(approved bool) { decisions = append(decisions, approved) }

	const w, h = 440, 240
	tt := mygoui.NewTester(func() { RenderApproval(m) }, w, h)
	defer tt.Close()
	tt.Frame()

	for _, lbl := range []string{"Confirm Full Payload Read", "Reject", "Approve Action"} {
		r, ok := tt.Find(lbl)
		if !ok || r.X < 0 || r.Y < 0 || r.X+r.W > w || r.Y+r.H > h {
			t.Fatalf("%q must fit inside %dx%d while overflowing, ok=%v rect=%+v", lbl, w, h, ok, r)
		}
	}

	// Switch directly from the unconfirmed overflowing challenge to a short fitting challenge
	// (3 lines of text: fits cleanly in the ScrollView on its own, without the confirm button).
	m.LoadPrompt(ApprovalPrompt{
		ChallengeID:          "ch-fit-2",
		Epoch:                13,
		Source:               "runtime",
		TargetApp:            "Notes",
		ActionSummary:        "Paste short note",
		TypedEcho:            "hello world",
		RequireScrollConfirm: false,
		RiskLabel:            "L3_high_risk",
		ArmDelay:             350 * time.Millisecond,
	})
	m.MarkShown()
	now = now.Add(500 * time.Millisecond)
	tt.Frame()
	tt.Frame()

	if m.Scroll.MaxY() > 0.5 {
		t.Fatalf("fitting challenge must not overflow ScrollView, got maxY=%.1f", m.Scroll.MaxY())
	}
	if tt.HasText("Confirm Full Payload Read") {
		t.Fatal("fitting challenge must not retain stale Confirm Full Payload Read button from previous challenge")
	}
	if !m.ApproveArmed() {
		t.Fatal("fitting challenge must arm cleanly without requiring scroll confirmation")
	}
	if err := tt.Click("Approve Action"); err != nil {
		t.Fatalf("click Approve Action on fitting challenge: %v", err)
	}
	if m.Decided.Get() != "approved" || len(decisions) != 1 || !decisions[0] {
		t.Fatalf("expected clean approval on fitting challenge, got decided=%s decisions=%v", m.Decided.Get(), decisions)
	}
}
