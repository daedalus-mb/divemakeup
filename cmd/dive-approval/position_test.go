package main

import (
	"context"
	"go/parser"
	"go/token"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
)

func TestComputeSafeApprovalCorner_EmptyDisplaysFallback(t *testing.T) {
	got := computeSafeApprovalCorner(460, 280, nil, 0, 0, false)
	want := mygo.Point{X: 80, Y: 80}
	if got != want {
		t.Fatalf("empty displays: got %+v, want %+v", got, want)
	}

	// Displays with invalid zero/negative rectangles also fall back safely.
	invalid := []mygo.Display{{ID: 1, Primary: true}}
	got = computeSafeApprovalCorner(460, 280, invalid, 50, 50, true)
	if got != want {
		t.Fatalf("invalid displays: got %+v, want %+v", got, want)
	}
}

func TestComputeSafeApprovalCorner_SingleDisplayDefaultAndAvoidance(t *testing.T) {
	displays := []mygo.Display{
		{
			ID:       1,
			Primary:  true,
			Bounds:   mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080},
			WorkArea: mygo.Rectangle{X: 0, Y: 25, Width: 1920, Height: 1055},
		},
	}

	// Default without target picks top-left with 24px margin inside WorkArea.
	got := computeSafeApprovalCorner(460, 280, displays, 0, 0, false)
	wantTL := mygo.Point{X: 24, Y: 49}
	if got != wantTL {
		t.Fatalf("default single display: got %+v, want %+v", got, wantTL)
	}

	// Target inside top-left switches to bottom-right.
	got = computeSafeApprovalCorner(460, 280, displays, 200, 200, true)
	wantBR := mygo.Point{X: 1920 - 460 - 24, Y: 25 + 1055 - 280 - 24}
	if got != wantBR {
		t.Fatalf("target in top-left: got %+v, want %+v", got, wantBR)
	}

	// Target strictly inside the 32px clearance buffer around top-left also switches corner.
	got = computeSafeApprovalCorner(460, 280, displays, float64(wantTL.X+460+32), float64(wantTL.Y+100), true)
	if got != wantBR {
		t.Fatalf("target on 32px buffer boundary: got %+v, want %+v", got, wantBR)
	}

	// Target outside 32px clearance buffer keeps preferred top-left.
	got = computeSafeApprovalCorner(460, 280, displays, float64(wantTL.X+460+33), float64(wantTL.Y+100), true)
	if got != wantTL {
		t.Fatalf("target outside 32px buffer: got %+v, want %+v", got, wantTL)
	}

	// NaN/Inf target coordinates fail safe to default top-left instead of panicking/drifting.
	got = computeSafeApprovalCorner(460, 280, displays, math.NaN(), 100, true)
	if got != wantTL {
		t.Fatalf("NaN target: got %+v, want %+v", got, wantTL)
	}
}

func TestComputeSafeApprovalCorner_MultiMonitorNegativeCoords(t *testing.T) {
	displays := []mygo.Display{
		{
			ID:       1,
			Primary:  true,
			Bounds:   mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080},
			WorkArea: mygo.Rectangle{X: 0, Y: 25, Width: 1920, Height: 1055},
		},
		{
			ID:       2,
			Primary:  false,
			Bounds:   mygo.Rectangle{X: -1920, Y: -100, Width: 1920, Height: 1080},
			WorkArea: mygo.Rectangle{X: -1920, Y: -100, Width: 1920, Height: 1040},
		},
	}

	// Target on left monitor with negative coords selects that monitor and avoids top-left.
	got := computeSafeApprovalCorner(460, 280, displays, -1800, 0, true)
	wantBR := mygo.Point{X: -1920 + 1920 - 460 - 24, Y: -100 + 1040 - 280 - 24}
	if got != wantBR {
		t.Fatalf("negative monitor top-left collision: got %+v, want %+v", got, wantBR)
	}

	// Target at center of negative monitor keeps its top-left corner cleanly clear.
	got = computeSafeApprovalCorner(460, 280, displays, -960, 400, true)
	wantTL := mygo.Point{X: -1896, Y: -76}
	if got != wantTL {
		t.Fatalf("negative monitor center target: got %+v, want %+v", got, wantTL)
	}

	// Falls back to Bounds when WorkArea is empty/invalid (and offsets topY below unified bar on <1440px narrow screens).
	boundsOnly := []mygo.Display{
		{
			ID:      3,
			Primary: true,
			Bounds:  mygo.Rectangle{X: -1280, Y: 0, Width: 1280, Height: 720},
		},
	}
	got = computeSafeApprovalCorner(460, 280, boundsOnly, 0, 0, false)
	want := mygo.Point{X: -1256, Y: 112}
	if got != want {
		t.Fatalf("bounds fallback: got %+v, want %+v", got, want)
	}
}

func TestComputeSafeApprovalCorner_TinyWorkArea(t *testing.T) {
	// WorkArea smaller than window clamps safely to WorkArea origin.
	tiny := []mygo.Display{
		{
			ID:       1,
			Primary:  true,
			Bounds:   mygo.Rectangle{X: 0, Y: 0, Width: 400, Height: 220},
			WorkArea: mygo.Rectangle{X: 10, Y: 25, Width: 390, Height: 195},
		},
	}
	got := computeSafeApprovalCorner(460, 280, tiny, 50, 50, true)
	want := mygo.Point{X: 10, Y: 25}
	if got != want {
		t.Fatalf("tiny workarea smaller than window: got %+v, want %+v", got, want)
	}

	// WorkArea large enough to fit window, too small for any corner to clear the 32px buffer:
	// selects the clamped corner whose center is farthest from the target.
	tight := []mygo.Display{
		{
			ID:       1,
			Primary:  true,
			Bounds:   mygo.Rectangle{X: 0, Y: 0, Width: 600, Height: 400},
			WorkArea: mygo.Rectangle{X: 0, Y: 0, Width: 600, Height: 400},
		},
	}
	// Target near top-left (10, 10) -> all 4 corners collide, farthest center is bottom-right.
	got = computeSafeApprovalCorner(460, 280, tight, 10, 10, true)
	wantFarthest := mygo.Point{X: 600 - 460 - 24, Y: 400 - 280 - 24}
	if got != wantFarthest {
		t.Fatalf("tight workarea farthest corner: got %+v, want %+v", got, wantFarthest)
	}
}

func TestApprovalWindowOptionsSafetyInvariants(t *testing.T) {
	m := NewApprovalModel(ApprovalPrompt{
		ChallengeID:   "pos-check",
		Epoch:         1,
		Source:        "runtime",
		TargetApp:     "App",
		ActionSummary: "Confirm",
		RiskLabel:     "L3_high_risk",
		ExpiresAt:     time.Now().Add(30 * time.Second),
	}, time.Now)
	opts := ApprovalWindowOptions(m)
	if !opts.ConsumeActivationClick {
		t.Fatal("ApprovalWindowOptions must keep ConsumeActivationClick=true")
	}
	if !opts.Panel || !opts.AlwaysOnTop || opts.DisableFocus {
		t.Fatalf("ApprovalWindowOptions must keep Panel=true, AlwaysOnTop=true, DisableFocus=false, got %+v", opts)
	}
	if !approvalContentProtection {
		t.Fatal("default build must keep approvalContentProtection=true")
	}
	if opts.Position == nil {
		t.Fatal("ApprovalWindowOptions must set explicit Position")
	}
	if opts.Vibrancy != mygo.VibrancyNone || opts.CornerRadius != 0 {
		t.Fatalf("standard titled approval window must keep VibrancyNone & CornerRadius=0, got %v / %d", opts.Vibrancy, opts.CornerRadius)
	}
}

func TestApprovalPromptFromChallengeTargetAvoidance(t *testing.T) {
	displays := []mygo.Display{
		{
			ID:       1,
			Primary:  true,
			Bounds:   mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080},
			WorkArea: mygo.Rectangle{X: 0, Y: 25, Width: 1920, Height: 1055},
		},
	}

	exp := time.Now().Add(30 * time.Second)
	prompt := approvalPromptFromChallenge(ipc.ApprovalChallengePayload{
		ChallengeID: "ch-avoid",
		Epoch:       2,
		PrincipalID: "rt-1",
		TargetAppID: "com.example.shop",
		TargetX:     200,
		TargetY:     200,
		HasTarget:   true,
		Summary:     "click at (200, 200)",
	}, exp)
	if !prompt.HasTarget || prompt.TargetX != 200 || prompt.TargetY != 200 {
		t.Fatalf("approvalPromptFromChallenge dropped target coords: %+v", prompt)
	}
	got := computeSafeApprovalCorner(approvalWindowWidth, approvalWindowHeight, displays, prompt.TargetX, prompt.TargetY, prompt.HasTarget)
	wantBR := mygo.Point{X: 1920 - approvalWindowWidth - approvalCornerMargin, Y: 25 + 1055 - approvalWindowHeight - approvalCornerMargin}
	if got != wantBR {
		t.Fatalf("expected target-bearing challenge to move approval dialog to bottom-right %+v, got %+v", wantBR, got)
	}

	noTarget := approvalPromptFromChallenge(ipc.ApprovalChallengePayload{
		ChallengeID: "ch-no-target",
		Epoch:       2,
		HasTarget:   false,
	}, exp)
	if noTarget.HasTarget {
		t.Fatalf("expected HasTarget=false when payload has no target, got %+v", noTarget)
	}
	gotDefault := computeSafeApprovalCorner(approvalWindowWidth, approvalWindowHeight, displays, noTarget.TargetX, noTarget.TargetY, noTarget.HasTarget)
	wantTL := mygo.Point{X: approvalCornerMargin, Y: 25 + approvalCornerMargin}
	if gotDefault != wantTL {
		t.Fatalf("expected non-target challenge to stay at top-left %+v, got %+v", wantTL, gotDefault)
	}
}

func TestApprovalWindowBoundsHelpersAndGate3Imports(t *testing.T) {
	// windowOuterRect falls back cleanly to {fallbackPos, 460, 280} when window is nil.
	fb := mygo.Point{X: 1436, Y: 776}
	gotFB := windowOuterRect(nil, fb)
	wantFB := domain.Rect{X: 1436, Y: 776, Width: approvalWindowWidth, Height: approvalWindowHeight}
	if gotFB != wantFB {
		t.Fatalf("windowOuterRect(nil) got %+v, want %+v", gotFB, wantFB)
	}

	// reportApprovalWindowBounds sends valid payload and skips empty/zero/invalid inputs.
	var calls int
	var gotPayload ipc.ApprovalWindowBoundsPayload
	send := func(_ context.Context, p ipc.ApprovalWindowBoundsPayload) error {
		calls++
		gotPayload = p
		return nil
	}
	if err := reportApprovalWindowBounds(context.Background(), send, "", 1, wantFB); err != nil || calls != 0 {
		t.Fatalf("empty challenge_id must skip send: calls=%d err=%v", calls, err)
	}
	if err := reportApprovalWindowBounds(context.Background(), send, "ch-1", 0, wantFB); err != nil || calls != 0 {
		t.Fatalf("zero epoch must skip send: calls=%d err=%v", calls, err)
	}
	if err := reportApprovalWindowBounds(context.Background(), send, "ch-1", 3, domain.Rect{}); err != nil || calls != 0 {
		t.Fatalf("invalid rect must skip send: calls=%d err=%v", calls, err)
	}
	if err := reportApprovalWindowBounds(context.Background(), send, "ch-1", 3, wantFB); err != nil {
		t.Fatalf("reportApprovalWindowBounds valid call failed: %v", err)
	}
	if calls != 1 || gotPayload.ChallengeID != "ch-1" || gotPayload.Epoch != 3 || gotPayload.Bounds != wantFB {
		t.Fatalf("unexpected bounds payload: calls=%d payload=%+v", calls, gotPayload)
	}

	// activeIdentity tracks setActive / clearIfMatches cleanly.
	coord := &persistentApprovalCoordinator{}
	if _, _, ok := coord.activeIdentity(); ok {
		t.Fatal("expected inactive coordinator initially")
	}
	coord.setActive(ipc.ApprovalChallengePayload{ChallengeID: "ch-9", Epoch: 7})
	id, epoch, ok := coord.activeIdentity()
	if !ok || id != "ch-9" || epoch != 7 {
		t.Fatalf("activeIdentity got (%q, %d, %v), want (ch-9, 7, true)", id, epoch, ok)
	}
	coord.clearIfMatches("ch-9", 7)
	if _, _, ok := coord.activeIdentity(); ok {
		t.Fatal("expected inactive coordinator after clearIfMatches")
	}

	// Verify Gate 3 Approval Separation on non-test Go sources in cmd/dive-approval.
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("Glob: %v", err)
	}
	fset := token.NewFileSet()
	forbiddenPrefixes := []string{
		"github.com/web-casa/divemakeup/internal/dsl",
		"github.com/web-casa/divemakeup/internal/skills",
		"github.com/web-casa/divemakeup/internal/ui",
		"github.com/web-casa/divemakeup/internal/uiclient",
		"github.com/web-casa/divemakeup/internal/launcher",
		"github.com/web-casa/divemakeup/internal/broker",
		"github.com/web-casa/divemakeup/internal/ports",
		"github.com/web-casa/divemakeup/internal/privacy",
		"github.com/web-casa/divemakeup/internal/platform",
		"github.com/web-casa/divemakeup/internal/executor",
		"github.com/web-casa/divemakeup/internal/store",
		"github.com/web-casa/divemakeup/internal/mcpserver",
		"modernc.org/sqlite",
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, pErr := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		if pErr != nil {
			t.Fatalf("parse %s: %v", f, pErr)
		}
		for _, imp := range parsed.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			for _, bad := range forbiddenPrefixes {
				if path == bad || strings.HasPrefix(path, bad+"/") {
					t.Fatalf("Gate 3 violation in %s: forbidden import %q", f, path)
				}
			}
		}
	}
}
