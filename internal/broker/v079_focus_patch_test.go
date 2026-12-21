package broker

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

func v079SolidJPEG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func v079ButtonJPEG(t *testing.T, w, h int, bg, btn color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x >= 150 && x < 250 && y >= 120 && y < 180 {
				img.SetRGBA(x, y, btn)
			} else {
				img.SetRGBA(x, y, bg)
			}
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestV079ApprovalFocusBounceTargetRevAndPatchVerification(t *testing.T) {
	baseBounds := domain.Rect{X: 0, Y: 0, Width: 800, Height: 600}
	baseWin := domain.WindowIdentity{
		WindowID:             "win-brave-1",
		PID:                  4242,
		ProcessStartUnixNano: 1000,
		AppID:                "com.brave.Browser",
		Title:                "Browser",
		Integrity:            domain.IntegrityMedium,
		Bounds:               baseBounds,
	}

	// Sub-threshold noise (RGB delta <= 12) simulates AppKit titlebar/JPEG repaint after dialog close.
	jpgBefore := v079SolidJPEG(t, 400, 300, color.RGBA{R: 220, G: 224, B: 230, A: 255})
	jpgSubtleNoise := v079SolidJPEG(t, 400, 300, color.RGBA{R: 210, G: 214, B: 220, A: 255})
	jpgDriftedBtn := v079ButtonJPEG(t, 400, 300, color.RGBA{R: 220, G: 224, B: 230, A: 255}, color.RGBA{R: 15, G: 15, B: 15, A: 255})

	t.Run("target_rev_bounce_and_subtle_patch_noise_succeed", func(t *testing.T) {
		exec := &fakeExecutor{}
		var calls atomic.Int32
		var prompt ApprovalPrompt
		var submittedAt time.Time

		b, err := NewSafetyBroker(Config{
			SessionID:              "sess-v079",
			Executor:               exec,
			ApprovalSink:           func(p ApprovalPrompt) { prompt = p },
			Quiet:                  NewQuietPeriodGuard(QuietPeriodConfig{}),
			PreDispatchSettleDelay: 35 * time.Millisecond, // raised to >=90ms for fromApproval patch settle
			PostApprovalFocusWait:  DefaultPostApprovalFocusWait,
			Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
				n := calls.Add(1)
				snap := domain.ObservationSnapshot{
					ObservationID:      p.ObservationID,
					SessionID:          p.SessionID,
					Epoch:              p.Epoch,
					DisplayRevision:    1,
					TargetRevision:     1,
					TargetRegionDigest: "sha256:before",
					CapturedAt:         time.Now(),
					ActiveWindow:       baseWin,
					EncodedJPEG:        jpgBefore,
				}
				switch n {
				case 1:
					// Propose: initial baseline (TargetRevision=1, jpgBefore).
				case 2:
					// Focus bounce intermediate frame #1: transient other window (approval dialog closing).
					snap.ActiveWindow.WindowID = "win-desktop-transient"
					snap.ActiveWindow.PID = 999
					snap.TargetRevision = 2
					snap.TargetRegionDigest = "sha256:transient"
				case 3:
					// Focus bounce restored to exact same target window & Bounds, with TargetRevision=3
					// and sub-threshold repaint noise changing exact SHA-256 TargetRegionDigest.
					snap.TargetRevision = 3
					snap.TargetRegionDigest = "sha256:after-subtle-tint"
					snap.EncodedJPEG = jpgSubtleNoise
				default:
					snap.TargetRevision = 3
					snap.TargetRegionDigest = "sha256:after-subtle-tint"
					snap.EncodedJPEG = jpgSubtleNoise
				}
				return snap, nil
			},
		})
		if err != nil {
			t.Fatalf("NewSafetyBroker: %v", err)
		}
		b.SetTakeoverMonitorHealthy(true)
		if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
			t.Fatalf("AcquireWriteLease: %v", err)
		}
		prop := domain.ActionProposal{
			SessionID:     "sess-v079",
			Epoch:         b.CurrentEpoch(),
			ActionID:      "act-bounce-ok",
			PrincipalID:   "rt-1",
			PrincipalRole: domain.RoleRuntime,
			ObservationID: "obs-1",
			Action: domain.Action{
				Kind:        domain.ActionClick,
				TargetPoint: domain.Point{X: 200, Y: 150},
				BaseRisk:    domain.RiskL2Interactive,
			},
		}
		if res, err := b.Propose(context.Background(), prop); err != nil || !res.ApprovalRequired {
			t.Fatalf("Propose: res=%+v err=%v", res, err)
		}
		submittedAt = time.Now()
		res, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
			ChallengeID:    prompt.ChallengeID,
			ChallengeNonce: prompt.ChallengeNonce,
			Epoch:          prompt.Epoch,
			Approved:       true,
		})
		elapsed := time.Since(submittedAt)
		if err != nil || (res.Outcome != domain.OutcomeSubmitted && res.Outcome != domain.OutcomeVerified) {
			t.Fatalf("expected focus bounce + subtle patch noise to pass, res=%+v err=%v", res, err)
		}
		if exec.count() != 1 {
			t.Fatalf("expected 1 executed action, got %d", exec.count())
		}
		// Must have waited at least ~90ms for fromApproval settle delay when PreDispatchSettleDelay is 35ms.
		if elapsed < 85*time.Millisecond {
			t.Fatalf("expected fromApproval patch settle delay >= 90ms (got elapsed=%v)", elapsed)
		}
	})

	t.Run("bounds_change_during_approval_fails_closed", func(t *testing.T) {
		exec := &fakeExecutor{}
		var calls atomic.Int32
		var prompt ApprovalPrompt

		b, err := NewSafetyBroker(Config{
			SessionID:             "sess-v079-b",
			Executor:              exec,
			ApprovalSink:          func(p ApprovalPrompt) { prompt = p },
			Quiet:                 NewQuietPeriodGuard(QuietPeriodConfig{}),
			PostApprovalFocusWait: 80 * time.Millisecond,
			Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
				snap := domain.ObservationSnapshot{
					ObservationID:      p.ObservationID,
					SessionID:          p.SessionID,
					Epoch:              p.Epoch,
					DisplayRevision:    1,
					TargetRevision:     1,
					TargetRegionDigest: "sha256:before",
					CapturedAt:         time.Now(),
					ActiveWindow:       baseWin,
					EncodedJPEG:        jpgBefore,
				}
				if calls.Add(1) > 1 {
					snap.TargetRevision = 3
					snap.ActiveWindow.Bounds = domain.Rect{X: 40, Y: 0, Width: 800, Height: 600}
				}
				return snap, nil
			},
		})
		if err != nil {
			t.Fatalf("NewSafetyBroker: %v", err)
		}
		b.SetTakeoverMonitorHealthy(true)
		_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)
		prop := domain.ActionProposal{
			SessionID:     "sess-v079-b",
			Epoch:         b.CurrentEpoch(),
			ActionID:      "act-bounds-drift",
			PrincipalID:   "rt-1",
			PrincipalRole: domain.RoleRuntime,
			ObservationID: "obs-1",
			Action: domain.Action{
				Kind:        domain.ActionClick,
				TargetPoint: domain.Point{X: 200, Y: 150},
				BaseRisk:    domain.RiskL2Interactive,
			},
		}
		if _, err := b.Propose(context.Background(), prop); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		_, err = b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
			ChallengeID:    prompt.ChallengeID,
			ChallengeNonce: prompt.ChallengeNonce,
			Epoch:          prompt.Epoch,
			Approved:       true,
		})
		if !errors.Is(err, ErrTargetVerification) || exec.count() != 0 {
			t.Fatalf("moved/resized bounds during approval MUST fail closed, err=%v exec=%d", err, exec.count())
		}
	})

	t.Run("genuine_target_patch_drift_fails_closed", func(t *testing.T) {
		exec := &fakeExecutor{}
		var calls atomic.Int32
		var prompt ApprovalPrompt

		b, err := NewSafetyBroker(Config{
			SessionID:             "sess-v079-p",
			Executor:              exec,
			ApprovalSink:          func(p ApprovalPrompt) { prompt = p },
			Quiet:                 NewQuietPeriodGuard(QuietPeriodConfig{}),
			PostApprovalFocusWait: DefaultPostApprovalFocusWait,
			Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
				snap := domain.ObservationSnapshot{
					ObservationID:      p.ObservationID,
					SessionID:          p.SessionID,
					Epoch:              p.Epoch,
					DisplayRevision:    1,
					TargetRevision:     1,
					TargetRegionDigest: "sha256:before",
					CapturedAt:         time.Now(),
					ActiveWindow:       baseWin,
					EncodedJPEG:        jpgBefore,
				}
				if calls.Add(1) > 1 {
					snap.TargetRevision = 3
					snap.TargetRegionDigest = "sha256:after-big-change"
					snap.EncodedJPEG = jpgDriftedBtn
				}
				return snap, nil
			},
		})
		if err != nil {
			t.Fatalf("NewSafetyBroker: %v", err)
		}
		b.SetTakeoverMonitorHealthy(true)
		_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)
		prop := domain.ActionProposal{
			SessionID:     "sess-v079-p",
			Epoch:         b.CurrentEpoch(),
			ActionID:      "act-patch-drift",
			PrincipalID:   "rt-1",
			PrincipalRole: domain.RoleRuntime,
			ObservationID: "obs-1",
			Action: domain.Action{
				Kind:        domain.ActionClick,
				TargetPoint: domain.Point{X: 200, Y: 150},
				BaseRisk:    domain.RiskL2Interactive,
			},
		}
		if _, err := b.Propose(context.Background(), prop); err != nil {
			t.Fatalf("Propose: %v", err)
		}
		_, err = b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
			ChallengeID:    prompt.ChallengeID,
			ChallengeNonce: prompt.ChallengeNonce,
			Epoch:          prompt.Epoch,
			Approved:       true,
		})
		if !errors.Is(err, ErrTargetVerification) || exec.count() != 0 {
			t.Fatalf("genuine button pixel drift (>0.8%% delta >24) MUST fail closed, err=%v exec=%d", err, exec.count())
		}
	})

	t.Run("focus_window_allows_target_rev_bounce_but_rejects_bounds_change", func(t *testing.T) {
		bgWin := baseWin
		bgWin.WindowID = "win-target-bg"
		fgWin := baseWin
		fgWin.WindowID = "win-fg"
		fgWin.PID = 9001

		var focusRev uint64 = 1
		focusBounds := baseBounds
		exec := &fakeExecutor{}
		var prompt ApprovalPrompt
		b := newTestBroker(t, exec, func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			tw := bgWin
			tw.Bounds = focusBounds
			return domain.ObservationSnapshot{
				ObservationID:     p.ObservationID,
				SessionID:         p.SessionID,
				Epoch:             p.Epoch,
				DisplayRevision:   1,
				TargetRevision:    focusRev,
				CapturedAt:        time.Now(),
				ActiveWindow:      fgWin,
				FocusTargetWindow: &tw,
			}, nil
		}, func(p ApprovalPrompt) { prompt = p })
		_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

		prop := domain.ActionProposal{
			SessionID:     "sess-1",
			Epoch:         b.CurrentEpoch(),
			ActionID:      "act-fw-bounce",
			PrincipalID:   "rt-1",
			PrincipalRole: domain.RoleRuntime,
			ObservationID: "obs-fw-1",
			Action: domain.Action{
				Kind:           domain.ActionFocusWindow,
				TargetWindowID: "win-target-bg",
			},
		}
		if _, err := b.Propose(context.Background(), prop); err != nil {
			t.Fatalf("Propose focus window: %v", err)
		}
		focusRev = 3
		res, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
			ChallengeID:    prompt.ChallengeID,
			ChallengeNonce: prompt.ChallengeNonce,
			Epoch:          prompt.Epoch,
			Approved:       true,
		})
		if err != nil || (res.Outcome != domain.OutcomeSubmitted && res.Outcome != domain.OutcomeVerified) {
			t.Fatalf("expected ActionFocusWindow to allow monotonic TargetRevision bounce, res=%+v err=%v", res, err)
		}

		// Bounds change during approval must fail closed for ActionFocusWindow too.
		focusRev = 1
		focusBounds = baseBounds
		prop2 := prop
		prop2.ActionID = "act-fw-bounds"
		if _, err := b.Propose(context.Background(), prop2); err != nil {
			t.Fatalf("Propose focus window 2: %v", err)
		}
		focusRev = 2
		focusBounds = domain.Rect{X: 25, Y: 0, Width: 800, Height: 600}
		if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
			ChallengeID:    prompt.ChallengeID,
			ChallengeNonce: prompt.ChallengeNonce,
			Epoch:          prompt.Epoch,
			Approved:       true,
		}); !errors.Is(err, ErrTargetVerification) {
			t.Fatalf("expected ErrTargetVerification when ActionFocusWindow bounds changed, got %v", err)
		}
	})

	t.Run("direct_verifyTarget_still_rejects_target_rev_increment_and_digest_drift", func(t *testing.T) {
		exec := &fakeExecutor{}
		b := newTestBroker(t, exec, func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			return domain.ObservationSnapshot{
				ObservationID:      p.ObservationID,
				SessionID:          p.SessionID,
				Epoch:              p.Epoch,
				DisplayRevision:    1,
				TargetRevision:     11,
				TargetRegionDigest: "sha256:orig",
				CapturedAt:         time.Now(),
				ActiveWindow:       baseWin,
			}, nil
		}, nil)

		expected := &approvalTarget{
			Window:          baseWin,
			DisplayRevision: 1,
			TargetRevision:  10,
			RegionDigest:    "sha256:orig",
		}
		prop := domain.ActionProposal{
			SessionID:     "sess-1",
			Epoch:         b.CurrentEpoch(),
			ActionID:      "act-direct",
			ObservationID: "obs-direct",
			Action: domain.Action{
				Kind:        domain.ActionClick,
				TargetPoint: domain.Point{X: 200, Y: 150},
			},
		}
		if _, err := b.verifyTarget(context.Background(), prop, expected); !errors.Is(err, ErrTargetVerification) {
			t.Fatalf("direct verifyTarget (fromApproval=false) MUST reject TargetRevision increment, got %v", err)
		}
	})
}
