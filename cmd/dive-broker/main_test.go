package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/broker"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
)

func encodeTestJPEG(t *testing.T, img *image.RGBA) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func fillRect(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

func TestComputeSnapshotTargetDigestLocalPatchAndFallback(t *testing.T) {
	base := image.NewRGBA(image.Rect(0, 0, 400, 300))
	fillRect(base, base.Bounds(), color.RGBA{R: 240, G: 240, B: 240, A: 255})
	// Target button centered around (100, 100).
	fillRect(base, image.Rect(76, 86, 124, 114), color.RGBA{R: 32, G: 112, B: 224, A: 255})
	// Distant clock/animation area at (300, 200), well outside ±48px around (100, 100).
	fillRect(base, image.Rect(280, 180, 360, 240), color.RGBA{R: 40, G: 40, B: 40, A: 255})

	// Clock changes outside target patch.
	clockChanged := image.NewRGBA(base.Bounds())
	copy(clockChanged.Pix, base.Pix)
	fillRect(clockChanged, image.Rect(280, 180, 360, 240), color.RGBA{R: 220, G: 50, B: 50, A: 255})

	// Button changes inside target patch.
	buttonChanged := image.NewRGBA(base.Bounds())
	copy(buttonChanged.Pix, base.Pix)
	fillRect(buttonChanged, image.Rect(82, 92, 118, 108), color.RGBA{R: 250, G: 200, B: 10, A: 255})

	win := domain.WindowIdentity{
		WindowID:             "win-1",
		PID:                  123,
		ProcessStartUnixNano: 999,
		AppID:                "com.example.shop",
		Title:                "Cart",
		Integrity:            domain.IntegrityMedium,
	}
	prop := domain.ActionProposal{
		SessionID: "sess-1",
		Epoch:     1,
		Action: domain.Action{
			Kind:        domain.ActionClick,
			TargetPoint: domain.Point{X: 100, Y: 100},
		},
	}

	snapBase := domain.ObservationSnapshot{ActiveWindow: win, TargetRevision: 1, EncodedJPEG: encodeTestJPEG(t, base)}
	snapClock := domain.ObservationSnapshot{ActiveWindow: win, TargetRevision: 1, EncodedJPEG: encodeTestJPEG(t, clockChanged)}
	snapBtn := domain.ObservationSnapshot{ActiveWindow: win, TargetRevision: 1, EncodedJPEG: encodeTestJPEG(t, buttonChanged)}

	digBase := computeSnapshotTargetDigest(prop, snapBase)
	digClock := computeSnapshotTargetDigest(prop, snapClock)
	digBtn := computeSnapshotTargetDigest(prop, snapBtn)

	if digBase == "" || digBase == broker.ComputeFrameDigest(snapBase.EncodedJPEG) {
		t.Fatalf("expected local patch digest instead of full-frame digest, got %q", digBase)
	}
	if digBase != digClock {
		t.Fatalf("outside clock/animation change altered TargetRegionDigest: base=%q clock=%q", digBase, digClock)
	}
	if digBase == digBtn {
		t.Fatalf("inside target button change failed to alter TargetRegionDigest: %q", digBtn)
	}

	// Layout scaling maps logical (200, 200) on 800x600 display to JPEG pixel (100, 100) on 400x300 encoded image.
	layout := domain.CompositionLayout{
		TopologyRevision: 1,
		EncodedSize:      domain.Size{Width: 400, Height: 300},
		Tiles: []domain.DisplayTransform{{
			DisplayID:      "disp-1",
			Authorized:     true,
			TileRect:       domain.Rect{X: 0, Y: 0, Width: 400, Height: 300},
			CropRect:       domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
			PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
			LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
			ScaleFactor:    1.0,
		}},
	}
	scaledProp := prop
	scaledProp.Action.DisplayID = "disp-1"
	scaledProp.Action.TargetPoint = domain.Point{X: 200, Y: 200}
	snapScaledBase := snapBase
	snapScaledBase.Layout = layout
	snapScaledClock := snapClock
	snapScaledClock.Layout = layout
	snapScaledBtn := snapBtn
	snapScaledBtn.Layout = layout

	sBase := computeSnapshotTargetDigest(scaledProp, snapScaledBase)
	sClock := computeSnapshotTargetDigest(scaledProp, snapScaledClock)
	sBtn := computeSnapshotTargetDigest(scaledProp, snapScaledBtn)
	if sBase != sClock || sBase == sBtn {
		t.Fatalf("scaled layout digest mismatch: base=%q clock=%q btn=%q", sBase, sClock, sBtn)
	}

	// Non-pointer actions use deterministic structural window digests (immune to 1s clock ticks
	// and blinking carets, while failing closed on window/PID/bounds/revision changes).
	textProp := domain.ActionProposal{Action: domain.Action{Kind: domain.ActionText, Text: "hi"}}
	structBase := computeStructuralWindowDigest(snapBase)
	if got := computeSnapshotTargetDigest(textProp, snapBase); got != structBase {
		t.Fatalf("ActionText structural digest mismatch: got %q want %q", got, structBase)
	}
	if got := computeSnapshotTargetDigest(textProp, snapClock); got != structBase {
		t.Fatalf("ActionText digest drifted on clock pixel change: got %q want %q", got, structBase)
	}
	winChanged := snapBase
	winChanged.ActiveWindow.WindowID = "win-2"
	if got := computeSnapshotTargetDigest(textProp, winChanged); got == structBase {
		t.Fatalf("ActionText digest failed to change when WindowID changed: %q", got)
	}
	// TargetRevision bounce alone (from approval dialog focus bounce) must NOT invalidate
	// the structural window digest, while DisplayRevision/PID/ProcStart/AppID/Bounds MUST.
	revChanged := snapBase
	revChanged.TargetRevision = 2
	if got := computeSnapshotTargetDigest(textProp, revChanged); got != structBase {
		t.Fatalf("ActionText structural digest drifted on TargetRevision-only bounce: got %q want %q", got, structBase)
	}
	dispChanged := snapBase
	dispChanged.DisplayRevision = 2
	if got := computeSnapshotTargetDigest(textProp, dispChanged); got == structBase {
		t.Fatalf("ActionText digest failed to change when DisplayRevision changed: %q", got)
	}
	boundsChanged := snapBase
	boundsChanged.ActiveWindow.Bounds = domain.Rect{X: 10, Y: 20, Width: 800, Height: 600}
	if got := computeSnapshotTargetDigest(textProp, boundsChanged); got == structBase {
		t.Fatalf("ActionText digest failed to change when Bounds changed: %q", got)
	}
	pidChanged := snapBase
	pidChanged.ActiveWindow.PID = 456
	if got := computeSnapshotTargetDigest(textProp, pidChanged); got == structBase {
		t.Fatalf("ActionText digest failed to change when PID changed: %q", got)
	}
	pstartChanged := snapBase
	pstartChanged.ActiveWindow.ProcessStartUnixNano = 1000
	if got := computeSnapshotTargetDigest(textProp, pstartChanged); got == structBase {
		t.Fatalf("ActionText digest failed to change when ProcessStartUnixNano changed: %q", got)
	}
	appChanged := snapBase
	appChanged.ActiveWindow.AppID = "com.example.other"
	if got := computeSnapshotTargetDigest(textProp, appChanged); got == structBase {
		t.Fatalf("ActionText digest failed to change when AppID changed: %q", got)
	}
	scrollNoCoord := domain.ActionProposal{Action: domain.Action{Kind: domain.ActionScroll, CoordinateLess: true}}
	if got := computeSnapshotTargetDigest(scrollNoCoord, snapBase); got != structBase {
		t.Fatalf("coordinate-less scroll structural digest mismatch: got %q want %q", got, structBase)
	}
	badSnap := domain.ObservationSnapshot{ActiveWindow: win, EncodedJPEG: []byte("not-a-valid-jpeg")}
	if got, want := computeSnapshotTargetDigest(prop, badSnap), broker.ComputeFrameDigest(badSnap.EncodedJPEG); got != want {
		t.Fatalf("corrupt JPEG pointer fallback must use full-frame pixel digest: got %q want %q", got, want)
	}
	if got := computeSnapshotTargetDigest(prop, badSnap); got == computeStructuralWindowDigest(badSnap) {
		t.Fatalf("pointer action must never degrade to structural metadata digest: %q", got)
	}
	// Out-of-bounds pointer target with valid JPEG must also fall back to full-frame pixel digest.
	oobProp := domain.ActionProposal{Action: domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 9999, Y: 9999}}}
	if got, want := computeSnapshotTargetDigest(oobProp, snapBase), broker.ComputeFrameDigest(snapBase.EncodedJPEG); got != want {
		t.Fatalf("unmapped pointer fallback must use full-frame pixel digest: got %q want %q", got, want)
	}
}

func TestCoordinateLessScrollNoTOCTOUDrift(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	fillRect(img, img.Bounds(), color.RGBA{R: 230, G: 230, B: 230, A: 255})
	fillRect(img, image.Rect(160, 120, 240, 180), color.RGBA{R: 40, G: 120, B: 220, A: 255})
	jpg := encodeTestJPEG(t, img)

	win := domain.WindowIdentity{
		WindowID:             "win-scroll",
		PID:                  456,
		ProcessStartUnixNano: 12345,
		AppID:                "com.example.reader",
		Title:                "Doc",
		Bounds:               domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
		Integrity:            domain.IntegrityMedium,
	}
	layout := domain.CompositionLayout{
		TopologyRevision: 1,
		EncodedSize:      domain.Size{Width: 400, Height: 300},
		Tiles: []domain.DisplayTransform{{
			DisplayID:      "disp-1",
			Authorized:     true,
			TileRect:       domain.Rect{X: 0, Y: 0, Width: 400, Height: 300},
			CropRect:       domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
			PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
			LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
			ScaleFactor:    1.0,
		}},
	}
	baseSnap := domain.ObservationSnapshot{
		ObservationID:   "obs-scroll",
		SessionID:       "sess-scroll",
		Epoch:           1,
		DisplayRevision: 1,
		TargetRevision:  1,
		Layout:          layout,
		ActiveWindow:    win,
		EncodedJPEG:     jpg,
	}

	// Coordinate-less ActionScroll (Propose) and resolved ActionScroll (Dispatch) MUST both produce structural window digest.
	unres := domain.ActionProposal{Action: domain.Action{Kind: domain.ActionScroll, CoordinateLess: true, DeltaY: -3}}
	resolved := domain.ActionProposal{Action: domain.Action{Kind: domain.ActionScroll, CoordinateLess: false, TargetPoint: domain.Point{X: 400, Y: 300}, DeltaY: -3}}
	if actionHasTargetPoint(unres.Action) || actionHasTargetPoint(resolved.Action) {
		t.Fatal("actionHasTargetPoint must return false for ActionScroll regardless of CoordinateLess")
	}
	structDig := computeStructuralWindowDigest(baseSnap)
	if got := computeSnapshotTargetDigestForSpace(unres, baseSnap, false); got != structDig {
		t.Fatalf("unresolved scroll digest = %q, want structural %q", got, structDig)
	}
	if got := computeSnapshotTargetDigestForSpace(resolved, baseSnap, false); got != structDig {
		t.Fatalf("resolved scroll digest = %q, want structural %q", got, structDig)
	}

	// End-to-end Propose -> Dispatch through SafetyBroker with computeSnapshotTargetDigest wired into Verifier.
	now := time.Now()
	verifier := func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
		snap := baseSnap
		snap.Epoch = p.Epoch
		snap.CapturedAt = now
		snap.TargetRegionDigest = computeSnapshotTargetDigest(p, snap)
		return snap, nil
	}
	sb, err := broker.NewSafetyBroker(broker.Config{
		SessionID:       "sess-scroll",
		Executor:        smokeNoopExecutor{},
		Verifier:        verifier,
		Quiet:           broker.NewQuietPeriodGuard(broker.QuietPeriodConfig{}),
		RelaxedApproval: true,
		NowFn:           func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	sb.SetTakeoverMonitorHealthy(true)
	if err := sb.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}
	res, err := sb.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-scroll",
		Epoch:         sb.CurrentEpoch(),
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ActionID:      "scroll-1",
		ObservationID: "obs-scroll",
		Action: domain.Action{
			Kind:           domain.ActionScroll,
			CoordinateLess: true,
			DeltaY:         -4,
			BaseRisk:       domain.RiskL1LowImpact,
		},
	})
	if err != nil || res.Outcome != domain.OutcomeVerified {
		t.Fatalf("coordinate-less scroll Propose->Dispatch failed with TOCTOU drift: res=%+v err=%v", res, err)
	}
}

func TestResolveImageTargetPointPhysicalAndLogicalMixedDPI(t *testing.T) {
	// 800x300 composed canvas: left tile [0..400) = disp-1 (2x), right tile [400..800) = disp-2 (1x).
	// Windows physical layout:
	//   disp-1: Physical [0,0,1600,1200], Logical [0,0,800,600], Scale 2.0 (200%)
	//   disp-2: Physical [1600,0,800,600], Logical [800,0,800,600], Scale 1.0 (100%)
	base := image.NewRGBA(image.Rect(0, 0, 800, 300))
	fillRect(base, base.Bounds(), color.RGBA{R: 240, G: 240, B: 240, A: 255})
	// Target on disp-1 at model pixel (200, 150) <=> physical (800, 600) <=> logical (400, 300).
	fillRect(base, image.Rect(185, 135, 215, 165), color.RGBA{R: 20, G: 100, B: 220, A: 255})
	// Distant patch on disp-2 at model pixel (600, 150).
	fillRect(base, image.Rect(585, 135, 615, 165), color.RGBA{R: 40, G: 180, B: 80, A: 255})

	changedDisp2 := image.NewRGBA(base.Bounds())
	copy(changedDisp2.Pix, base.Pix)
	fillRect(changedDisp2, image.Rect(585, 135, 615, 165), color.RGBA{R: 220, G: 40, B: 40, A: 255})

	changedDisp1Target := image.NewRGBA(base.Bounds())
	copy(changedDisp1Target.Pix, base.Pix)
	fillRect(changedDisp1Target, image.Rect(190, 140, 210, 160), color.RGBA{R: 250, G: 200, B: 10, A: 255})

	layout := domain.CompositionLayout{
		TopologyRevision: 1,
		EncodedSize:      domain.Size{Width: 800, Height: 300},
		Tiles: []domain.DisplayTransform{
			{
				DisplayID:      "disp-1",
				Authorized:     true,
				TileRect:       domain.Rect{X: 0, Y: 0, Width: 400, Height: 300},
				CropRect:       domain.Rect{X: 0, Y: 0, Width: 1600, Height: 1200},
				PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 1600, Height: 1200},
				LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
				ScaleFactor:    2.0,
			},
			{
				DisplayID:      "disp-2",
				Authorized:     true,
				TileRect:       domain.Rect{X: 400, Y: 0, Width: 400, Height: 300},
				CropRect:       domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
				PhysicalBounds: domain.Rect{X: 1600, Y: 0, Width: 800, Height: 600},
				LogicalBounds:  domain.Rect{X: 800, Y: 0, Width: 800, Height: 600},
				ScaleFactor:    1.0,
			},
		},
	}
	win := domain.WindowIdentity{
		WindowID:             "win-1",
		PID:                  100,
		ProcessStartUnixNano: 1000,
		AppID:                "com.example.app",
		Title:                "App",
		Integrity:            domain.IntegrityMedium,
	}
	snapBase := domain.ObservationSnapshot{ActiveWindow: win, TargetRevision: 1, Layout: layout, EncodedJPEG: encodeTestJPEG(t, base)}
	snapOther := domain.ObservationSnapshot{ActiveWindow: win, TargetRevision: 1, Layout: layout, EncodedJPEG: encodeTestJPEG(t, changedDisp2)}
	snapHit := domain.ObservationSnapshot{ActiveWindow: win, TargetRevision: 1, Layout: layout, EncodedJPEG: encodeTestJPEG(t, changedDisp1Target)}

	// Windows 200% physical point (800, 600) maps to disp-1 model pixel (200, 150) even without explicit DisplayID.
	winProp := domain.ActionProposal{Action: domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 800, Y: 600}}}
	ptWin, dispWin, ok := resolveImageTargetPointForSpace(winProp, snapBase, base.Bounds(), true)
	if !ok || dispWin != "disp-1" || ptWin.X != 200 || ptWin.Y != 150 {
		t.Fatalf("Windows 200%% physical map got (pt=%+v, disp=%q, ok=%v), want ((200,150), disp-1, true)", ptWin, dispWin, ok)
	}
	dBase := computeSnapshotTargetDigestForSpace(winProp, snapBase, true)
	dOther := computeSnapshotTargetDigestForSpace(winProp, snapOther, true)
	dHit := computeSnapshotTargetDigestForSpace(winProp, snapHit, true)
	if dBase != dOther || dBase == dHit {
		t.Fatalf("Windows 200%% local patch digest mismatch: base=%q other=%q hit=%q", dBase, dOther, dHit)
	}

	// Mismatched explicit DisplayID must fail mapping (falling back to full-frame digest).
	winBadDisp := domain.ActionProposal{Action: domain.Action{Kind: domain.ActionClick, DisplayID: "disp-2", TargetPoint: domain.Point{X: 800, Y: 600}}}
	if _, _, ok := resolveImageTargetPointForSpace(winBadDisp, snapBase, base.Bounds(), true); ok {
		t.Fatal("mismatched explicit DisplayID must not resolve in physical space")
	}

	// macOS/Linux logical point (1200, 300) falls in disp-2 [800..1600), NOT disp-1 (whose PhysicalBounds covers 0..1600).
	macProp := domain.ActionProposal{Action: domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 1200, Y: 300}}}
	ptMac, dispMac, ok := resolveImageTargetPointForSpace(macProp, snapBase, base.Bounds(), false)
	if !ok || dispMac != "disp-2" || ptMac.X != 600 || ptMac.Y != 150 {
		t.Fatalf("macOS logical map got (pt=%+v, disp=%q, ok=%v), want ((600,150), disp-2, true)", ptMac, dispMac, ok)
	}
}

func TestMapLogicalApprovalRectToWatcherSpace(t *testing.T) {
	// 1. macOS/Linux logical space: top-left, bottom-right, negative secondary display, client-only fallback padding.
	t.Run("logical_space_darwin_linux", func(t *testing.T) {
		for _, goos := range []string{"darwin", "linux"} {
			// Outer frame (height 308 > 290) gets uniform 10 DIP padding.
			tlOuter := domain.Rect{X: 24, Y: 49, Width: 460, Height: 308}
			gotTL := mapLogicalApprovalRectToWatcherSpace(tlOuter, nil, goos)
			wantTL := domain.Rect{X: 14, Y: 39, Width: 480, Height: 328}
			if gotTL != wantTL {
				t.Fatalf("%s top-left outer: got %+v, want %+v", goos, gotTL, wantTL)
			}

			// Bottom-right client-only fallback (height 280 <= 290) gets padX=10, padTop=40, padBottom=12.
			brClient := domain.Rect{X: 1436, Y: 776, Width: 460, Height: 280}
			gotBR := mapLogicalApprovalRectToWatcherSpace(brClient, nil, goos)
			wantBR := domain.Rect{X: 1426, Y: 736, Width: 480, Height: 332}
			if gotBR != wantBR {
				t.Fatalf("%s bottom-right fallback: got %+v, want %+v", goos, gotBR, wantBR)
			}
			if !gotBR.Contains(domain.Point{X: 1850, Y: 1030}) {
				t.Fatalf("%s bottom-right watcherRect %+v must contain Approve click", goos, gotBR)
			}
			if gotBR.Contains(domain.Point{X: 200, Y: 200}) {
				t.Fatalf("%s bottom-right watcherRect %+v must reject stale top-left click", goos, gotBR)
			}

			// Negative secondary display stays in negative logical DIP coords.
			negRect := domain.Rect{X: -1896, Y: -76, Width: 460, Height: 308}
			gotNeg := mapLogicalApprovalRectToWatcherSpace(negRect, nil, goos)
			wantNeg := domain.Rect{X: -1906, Y: -86, Width: 480, Height: 328}
			if gotNeg != wantNeg {
				t.Fatalf("%s negative display: got %+v, want %+v", goos, gotNeg, wantNeg)
			}
		}
	})

	// 2. Windows mixed-DPI: 100% primary [0..1920), 150% secondary [1920..3627) -> phys [1920..4480),
	//    and 200% left negative secondary [-1280..0) -> phys [-2560..0).
	t.Run("windows_mixed_dpi", func(t *testing.T) {
		tiles := displayTransformsFromInfo([]domain.DisplayInfo{
			{
				ID:             "win-primary",
				IsPrimary:      true,
				LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
				PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
				ScaleFactor:    1.0,
			},
			{
				ID:             "win-right-150",
				LogicalBounds:  domain.Rect{X: 1920, Y: 0, Width: 2560.0 / 1.5, Height: 1440.0 / 1.5},
				PhysicalBounds: domain.Rect{X: 1920, Y: 0, Width: 2560, Height: 1440},
				ScaleFactor:    1.5,
			},
			{
				ID:             "win-left-200",
				LogicalBounds:  domain.Rect{X: -1280, Y: 0, Width: 1280, Height: 720},
				PhysicalBounds: domain.Rect{X: -2560, Y: 0, Width: 2560, Height: 1440},
				ScaleFactor:    2.0,
			},
		})

		// Primary 100% bottom-right 460x280 fallback.
		brPrimary := domain.Rect{X: 1436, Y: 776, Width: 460, Height: 280}
		gotP := mapLogicalApprovalRectToWatcherSpace(brPrimary, tiles, "windows")
		if !gotP.Contains(domain.Point{X: 1850, Y: 1030}) || gotP.Contains(domain.Point{X: 200, Y: 200}) {
			t.Fatalf("Windows 100%% primary bottom-right rect %+v containment mismatch", gotP)
		}

		// Secondary 150% bottom-right 460x280 window at logical corner:
		// rightX = 1920 + 2560/1.5 - 460 - 24 = 3142.6667, bottomY = 960 - 280 - 24 = 656.
		// Physical bottom-right click near (1920 + 2560 - 60, 1440 - 60) = (4420, 1380).
		br150 := domain.Rect{X: 1920 + 2560.0/1.5 - 460 - 24, Y: 960 - 280 - 24, Width: 460, Height: 280}
		got150 := mapLogicalApprovalRectToWatcherSpace(br150, tiles, "windows")
		if !got150.Contains(domain.Point{X: 4420, Y: 1380}) {
			t.Fatalf("Windows 150%% physical click (4420,1380) must lie inside %+v", got150)
		}
		// Click outside in primary or above dialog on secondary MUST be rejected.
		if got150.Contains(domain.Point{X: 3000, Y: 1000}) || got150.Contains(domain.Point{X: 1000, Y: 500}) {
			t.Fatalf("Windows 150%% outside clicks must NOT lie inside %+v", got150)
		}

		// Left negative 200% secondary bottom-right 460x312 outer frame:
		// logical X = -460-24 = -484, Y = 720-312-24 = 384 -> phys X = -968, Y = 768, W = 920, H = 624.
		br200 := domain.Rect{X: -484, Y: 384, Width: 460, Height: 312}
		got200 := mapLogicalApprovalRectToWatcherSpace(br200, tiles, "windows")
		if !got200.Contains(domain.Point{X: -100, Y: 1300}) {
			t.Fatalf("Windows 200%% negative physical click (-100,1300) must lie inside %+v", got200)
		}
		if got200.Contains(domain.Point{X: -1200, Y: 200}) {
			t.Fatalf("Windows 200%% outside click (-1200,200) must NOT lie inside %+v", got200)
		}
	})

	// 3. Invalid, oversized, undersized, and non-finite rects fail closed to zero domain.Rect{}.
	t.Run("fail_closed_invalid_rects", func(t *testing.T) {
		bad := []domain.Rect{
			{},
			{X: 0, Y: 0, Width: 681, Height: 280},
			{X: 0, Y: 0, Width: 460, Height: 521},
			{X: 0, Y: 0, Width: 99, Height: 280},
			{X: 0, Y: 0, Width: 460, Height: 99},
			{X: 0, Y: 0, Width: -460, Height: 280},
			{X: math.NaN(), Y: 0, Width: 460, Height: 280},
			{X: math.Inf(1), Y: 0, Width: 460, Height: 280},
			{X: 1_500_000, Y: 0, Width: 460, Height: 280},
		}
		for _, r := range bad {
			for _, goos := range []string{"darwin", "linux", "windows"} {
				if got := mapLogicalApprovalRectToWatcherSpace(r, nil, goos); got != (domain.Rect{}) {
					t.Fatalf("goos=%s rect=%+v expected zero fail-closed rect, got %+v", goos, r, got)
				}
			}
		}
	})
}

func TestBrokerExcludeTrackerAndIdleTakeoverFilter(t *testing.T) {
	var tr brokerExcludeTracker
	var synced []int
	apply := func(pids []int) {
		synced = append([]int(nil), pids...)
	}
	got := tr.setLauncherAndUI(101, 202, apply)
	if len(got) != 2 || got[0] != 101 || got[1] != 202 || len(synced) != 2 {
		t.Fatalf("initial exclude pids = %v (synced=%v), want [101 202]", got, synced)
	}
	got = tr.setApprovalPID(303, apply)
	if len(got) != 3 || got[0] != 101 || got[1] != 202 || got[2] != 303 || len(synced) != 3 {
		t.Fatalf("with approval pid = %v (synced=%v), want [101 202 303]", got, synced)
	}
	// Stale disconnect with non-matching PID MUST NOT clear active approvalPID 303.
	got = tr.clearApprovalPIDIfMatch(999, apply)
	if len(got) != 3 || got[2] != 303 {
		t.Fatalf("mismatched approval disconnect cleared active pid: got=%v, want [101 202 303]", got)
	}
	// Matching disconnect clears ONLY approvalPID; launcherPID and uiPID MUST stay excluded.
	got = tr.clearApprovalPIDIfMatch(303, apply)
	if len(got) != 2 || got[0] != 101 || got[1] != 202 || len(synced) != 2 {
		t.Fatalf("after matching approval disconnect = %v (synced=%v), want [101 202]", got, synced)
	}
	// Zero/negative disconnect force-clears approvalPID cleanly.
	tr.setApprovalPID(505, apply)
	got = tr.clearApprovalPIDIfMatch(0, apply)
	if len(got) != 2 || got[0] != 101 || got[1] != 202 {
		t.Fatalf("after zero approval disconnect = %v, want [101 202]", got)
	}
	got = tr.setUIPID(202, apply)
	if len(got) != 2 || got[0] != 101 || got[1] != 202 {
		t.Fatalf("dedup ui pid = %v, want [101 202]", got)
	}
	got = tr.setUIPID(404, apply)
	if len(got) != 2 || got[0] != 101 || got[1] != 404 || synced[1] != 404 {
		t.Fatalf("updated ui pid = %v (synced=%v), want [101 404]", got, synced)
	}

	if shouldHandleTakeoverSignal(ports.TakeoverSignal{Reason: domain.RevokeHumanTakeover}, false) {
		t.Fatal("idle passive human input must not trigger HandleTakeover")
	}
	if !shouldHandleTakeoverSignal(ports.TakeoverSignal{Reason: domain.RevokeHumanTakeover}, true) {
		t.Fatal("active work passive human input must trigger HandleTakeover")
	}
	if !shouldHandleTakeoverSignal(ports.TakeoverSignal{Reason: domain.RevokeEscPause}, false) {
		t.Fatal("Escape must always trigger HandleTakeover")
	}
	if !shouldHandleTakeoverSignal(ports.TakeoverSignal{Reason: domain.RevokeEscTerminate}, false) {
		t.Fatal("Double Escape must always trigger HandleTakeover")
	}
}
