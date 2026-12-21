package broker

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

func solidTestJPEG(w, h int, c color.RGBA) []byte {
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, solidTestRGBA(w, h, c), &jpeg.Options{Quality: 90})
	return buf.Bytes()
}

func solidTestRGBA(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func TestV041SecurityMatrixS29ToS32(t *testing.T) {
	safeWin := domain.WindowIdentity{
		WindowID:             "win-editor",
		AppID:                "com.example.notes",
		Title:                "Quarterly Notes.md",
		PID:                  4242,
		ProcessStartUnixNano: 123456,
		Integrity:            domain.IntegrityMedium,
		Bounds:               domain.Rect{X: 0, Y: 0, Width: 1200, Height: 800},
	}

	t.Run("S29_WindowCloseHardFloorAcrossHotkeysReversedOrderAnd8Languages", func(t *testing.T) {
		cases := []struct {
			name string
			act  domain.Action
		}{
			{"cmd+q", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"cmd", "q"}, BaseRisk: domain.RiskL1LowImpact}},
			{"ctrl+q", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ctrl", "q"}, BaseRisk: domain.RiskL1LowImpact}},
			{"alt+f4", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"alt", "f4"}, BaseRisk: domain.RiskL1LowImpact}},
			{"cmd+w", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"cmd", "w"}, BaseRisk: domain.RiskL1LowImpact}},
			{"ctrl+w", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ctrl", "w"}, BaseRisk: domain.RiskL1LowImpact}},
			{"ctrl+f4", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ctrl", "f4"}, BaseRisk: domain.RiskL1LowImpact}},
			{"primary+w_joined", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"primary+w"}, BaseRisk: domain.RiskL1LowImpact}},
			{"reversed_q_cmd", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"Q", "Command"}, BaseRisk: domain.RiskL1LowImpact}},
			{"side_specific_MetaLeft_q", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"MetaLeft", "q"}, BaseRisk: domain.RiskL1LowImpact}},
			{"side_specific_ControlLeft_w", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ControlLeft", "w"}, BaseRisk: domain.RiskL1LowImpact}},
			{"multi_mod_cmd_shift_q", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"cmd", "shift", "q"}, BaseRisk: domain.RiskL1LowImpact}},
			{"multi_mod_cmd_shift_w", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"cmd", "shift", "w"}, BaseRisk: domain.RiskL1LowImpact}},
			{"multi_mod_ctrl_shift_w", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ctrl", "shift", "w"}, BaseRisk: domain.RiskL1LowImpact}},
			{"multi_mod_alt_shift_f4", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"alt", "shift", "f4"}, BaseRisk: domain.RiskL1LowImpact}},
			{"ax_close_button", domain.Action{Kind: domain.ActionClick, Summary: "Click AXCloseButton", BaseRisk: domain.RiskL1LowImpact}},
			{"spaced_close_button", domain.Action{Kind: domain.ActionClick, Summary: "Click Close Button", BaseRisk: domain.RiskL1LowImpact}},
			{"zh_cn_close_app", domain.Action{Kind: domain.ActionClick, Summary: "点击 关闭应用", BaseRisk: domain.RiskL1LowImpact}},
			{"zh_cn_close_window", domain.Action{Kind: domain.ActionClick, Summary: "点击 关闭窗口", BaseRisk: domain.RiskL1LowImpact}},
			{"zh_tw_quit_app", domain.Action{Kind: domain.ActionClick, Summary: "結束應用程式", BaseRisk: domain.RiskL1LowImpact}},
			{"ja_close_window", domain.Action{Kind: domain.ActionClick, Summary: "ウィンドウを閉じる", BaseRisk: domain.RiskL1LowImpact}},
			{"de_close_window", domain.Action{Kind: domain.ActionClick, Summary: "Fenster schließen", BaseRisk: domain.RiskL1LowImpact}},
			{"ko_close_window", domain.Action{Kind: domain.ActionClick, Summary: "창 닫기", BaseRisk: domain.RiskL1LowImpact}},
			{"es_close_window", domain.Action{Kind: domain.ActionClick, Summary: "Cerrar ventana", BaseRisk: domain.RiskL1LowImpact}},
			{"fr_close_window", domain.Action{Kind: domain.ActionClick, Summary: "Fermer la fenêtre", BaseRisk: domain.RiskL1LowImpact}},
		}
		for _, tc := range cases {
			v := ClassifyActionFloor(tc.act, safeWin, ApprovalTierStandard, false)
			if !v.HardFloor || !v.NeedsHand || v.FloorCategory != "window_close" || v.EffectiveRisk != domain.RiskL3HighRisk {
				t.Fatalf("%s: expected S29 window_close hard floor in standard, got %+v", tc.name, v)
			}
			if err := ValidateApprovalOrigin(v, OriginVoice); !errors.Is(err, ErrVoiceApprovalForbidden) {
				t.Fatalf("%s: voice approval must be forbidden for window_close, got %v", tc.name, err)
			}
		}
		// Full application quits stay hard-floored even in relaxed_safe.
		for _, tc := range []struct {
			name string
			act  domain.Action
		}{
			{"cmd+q", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"cmd", "q"}, BaseRisk: domain.RiskL1LowImpact}},
			{"ctrl+q", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"ctrl", "q"}, BaseRisk: domain.RiskL1LowImpact}},
			{"alt+f4", domain.Action{Kind: domain.ActionHotkey, Keys: []string{"alt", "f4"}, BaseRisk: domain.RiskL1LowImpact}},
			{"zh_cn_close_app", domain.Action{Kind: domain.ActionClick, Summary: "点击 关闭应用", BaseRisk: domain.RiskL1LowImpact}},
			{"zh_tw_quit_app", domain.Action{Kind: domain.ActionClick, Summary: "結束應用程式", BaseRisk: domain.RiskL1LowImpact}},
		} {
			v := ClassifyActionFloor(tc.act, safeWin, ApprovalTierRelaxedSafe, false)
			if !v.HardFloor || !v.NeedsHand || v.FloorCategory != "window_close" || v.EffectiveRisk != domain.RiskL3HighRisk {
				t.Fatalf("%s: expected app quit hard floor in relaxed_safe, got %+v", tc.name, v)
			}
		}

		// Codex P1-7: generic tooltip/banner "close" phrasing must NOT false-positive as window_close.
		benign := ClassifyActionFloor(
			domain.Action{Kind: domain.ActionClick, Summary: "Dismiss tooltip close icon", BaseRisk: domain.RiskL1LowImpact},
			safeWin,
			ApprovalTierRelaxedSafe,
			false,
		)
		if benign.FloorCategory == "window_close" {
			t.Fatalf("generic tooltip close should not trigger window_close floor, got %+v", benign)
		}

		// Pi Shard 1 P1-3: LCmd+V / RCtrl+V MUST still hit terminal_run hard floor in Terminal windows!
		termWin := safeWin
		termWin.AppID = "com.apple.Terminal"
		termWin.Title = "zsh — Terminal"
		for _, pasteKeys := range [][]string{{"LCmd", "V"}, {"RCmd", "v"}, {"ControlLeft", "v"}, {"RCtrl", "V"}} {
			pv := ClassifyActionFloor(
				domain.Action{Kind: domain.ActionHotkey, Keys: pasteKeys, BaseRisk: domain.RiskL1LowImpact},
				termWin,
				ApprovalTierRelaxedSafe,
				false,
			)
			if !pv.HardFloor || !pv.NeedsHand {
				t.Fatalf("terminal paste %v must hit hard floor, got %+v", pasteKeys, pv)
			}
		}
	})

	t.Run("S30_BrokerCanonicalizesKeysBeforePolicyChallengeLedgerAndDispatch", func(t *testing.T) {
		exec := &fakeExecutor{}
		var prompt ApprovalPrompt
		b, err := NewSafetyBroker(Config{
			SessionID:       "sess-s30",
			Executor:        exec,
			Verifier:        defaultVerifier(domain.ObservationSnapshot{ActiveWindow: safeWin}),
			ApprovalSink:    func(p ApprovalPrompt) { prompt = p },
			Quiet:           NewQuietPeriodGuard(QuietPeriodConfig{}),
			RelaxedApproval: true,
		})
		if err != nil {
			t.Fatalf("NewSafetyBroker: %v", err)
		}
		b.SetTakeoverMonitorHealthy(true)
		_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

		// 1. Reversed primary+q MUST hit S29 window_close floor AFTER broker canonicalization.
		res, err := b.Propose(context.Background(), domain.ActionProposal{
			SessionID:     "sess-s30",
			Epoch:         b.CurrentEpoch(),
			ActionID:      "act-s30-close",
			PrincipalID:   "rt-1",
			PrincipalRole: domain.RoleRuntime,
			ObservationID: "obs-1",
			Action: domain.Action{
				Kind:     domain.ActionHotkey,
				Keys:     []string{"Q+Primary"},
				BaseRisk: domain.RiskL1LowImpact,
			},
		})
		if err != nil || !res.ApprovalRequired || !prompt.NeedsHand {
			t.Fatalf("expected S29 hard-floor approval prompt for Q+Primary, got res=%+v err=%v prompt=%+v", res, err, prompt)
		}
		b.FailPendingChallenges("cleanup")

		// 2. Non-floor canonicalized combo primary+x executes with canonicalized keys.
		res, err = b.Propose(context.Background(), domain.ActionProposal{
			SessionID:     "sess-s30",
			Epoch:         b.CurrentEpoch(),
			ActionID:      "act-s30-cut",
			PrincipalID:   "rt-1",
			PrincipalRole: domain.RoleRuntime,
			ObservationID: "obs-2",
			Action: domain.Action{
				Kind:     domain.ActionHotkey,
				Keys:     []string{"Primary+X"},
				BaseRisk: domain.RiskL1LowImpact,
			},
		})
		if err != nil || res.ApprovalRequired {
			t.Fatalf("expected relaxed_safe dispatch for Primary+X, got res=%+v err=%v", res, err)
		}
		expectedPrimary := "ctrl"
		if runtime.GOOS == "darwin" {
			expectedPrimary = "cmd"
		}
		got := exec.lastAction()
		if !slices.Equal(got.Keys, []string{expectedPrimary, "x"}) {
			t.Fatalf("expected canonical [%s x], got %v", expectedPrimary, got.Keys)
		}

		// 3. Shift+Return canonicalizes cleanly to [shift enter].
		_, err = b.Propose(context.Background(), domain.ActionProposal{
			SessionID:     "sess-s30",
			Epoch:         b.CurrentEpoch(),
			ActionID:      "act-s30-shift-enter",
			PrincipalID:   "rt-1",
			PrincipalRole: domain.RoleRuntime,
			ObservationID: "obs-3",
			Action: domain.Action{
				Kind:     domain.ActionHotkey,
				Keys:     []string{"Return+Shift"},
				BaseRisk: domain.RiskL1LowImpact,
			},
		})
		if err != nil {
			t.Fatalf("Propose Return+Shift: %v", err)
		}
		if got := exec.lastAction(); !slices.Equal(got.Keys, []string{"shift", "enter"}) {
			t.Fatalf("expected canonical [shift enter], got %v", got.Keys)
		}

		// 4. Pi Shard 1 P2-4: Malformed "+" key combinations MUST fail closed with ErrUnsupportedAction!
		for _, badKeys := range [][]string{{"+"}, {"cmd+"}, {"+c"}, {"cmd++c"}} {
			_, badErr := b.Propose(context.Background(), domain.ActionProposal{
				SessionID:     "sess-s30",
				Epoch:         b.CurrentEpoch(),
				ActionID:      "act-s30-bad-" + badKeys[0],
				PrincipalID:   "rt-1",
				PrincipalRole: domain.RoleRuntime,
				ObservationID: "obs-bad",
				Action:        domain.Action{Kind: domain.ActionHotkey, Keys: badKeys},
			})
			if !errors.Is(badErr, ErrUnsupportedAction) {
				t.Fatalf("malformed keys %v must fail closed with ErrUnsupportedAction, got %v", badKeys, badErr)
			}
		}
	})

	t.Run("S31_PreDispatchPatchSettleAndFailClosedDriftAndFastTakeoverCancel", func(t *testing.T) {
		baseImg := solidTestRGBA(400, 300, color.RGBA{R: 240, G: 245, B: 250, A: 255})
		driftedImg := solidTestRGBA(400, 300, color.RGBA{R: 30, G: 30, B: 40, A: 255})

		// Case A: Settled identical patch succeeds cleanly.
		exec := &fakeExecutor{}
		var sampleCount atomic.Int32
		b, err := NewSafetyBroker(Config{
			SessionID: "sess-s31a",
			Executor:  exec,
			Verifier:  defaultVerifier(domain.ObservationSnapshot{ActiveWindow: safeWin}),
			PatchSampler: func(context.Context, domain.ActionProposal) (*image.RGBA, error) {
				sampleCount.Add(1)
				return baseImg, nil
			},
			PreDispatchSettleDelay: 15 * time.Millisecond,
			Quiet:                  NewQuietPeriodGuard(QuietPeriodConfig{}),
			RelaxedApproval:        true,
		})
		if err != nil {
			t.Fatalf("NewSafetyBroker: %v", err)
		}
		b.SetTakeoverMonitorHealthy(true)
		_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

		_, err = b.Propose(context.Background(), domain.ActionProposal{
			SessionID:     "sess-s31a",
			Epoch:         b.CurrentEpoch(),
			ActionID:      "act-s31-ok",
			PrincipalID:   "rt-1",
			PrincipalRole: domain.RoleRuntime,
			ObservationID: "obs-1",
			Action: domain.Action{
				Kind:        domain.ActionClick,
				TargetPoint: domain.Point{X: 200, Y: 150},
				Summary:     "Click Save Draft button",
				BaseRisk:    domain.RiskL1LowImpact,
			},
		})
		if err != nil || exec.count() != 1 || sampleCount.Load() != 2 {
			t.Fatalf("expected 1 click after 2 patch samples (before+after), err=%v exec=%d samples=%d", err, exec.count(), sampleCount.Load())
		}

		// Case B: Drifted patch MUST fail closed permanently (NEVER revive/retry).
		execB := &fakeExecutor{}
		var callsB atomic.Int32
		bB, _ := NewSafetyBroker(Config{
			SessionID: "sess-s31b",
			Executor:  execB,
			Verifier:  defaultVerifier(domain.ObservationSnapshot{ActiveWindow: safeWin}),
			PatchSampler: func(context.Context, domain.ActionProposal) (*image.RGBA, error) {
				if callsB.Add(1) == 1 {
					return baseImg, nil
				}
				return driftedImg, nil
			},
			PreDispatchSettleDelay: 10 * time.Millisecond,
			Quiet:                  NewQuietPeriodGuard(QuietPeriodConfig{}),
			RelaxedApproval:        true,
		})
		bB.SetTakeoverMonitorHealthy(true)
		_ = bB.AcquireWriteLease("rt-1", domain.RoleRuntime)

		_, err = bB.Propose(context.Background(), domain.ActionProposal{
			SessionID:     "sess-s31b",
			Epoch:         bB.CurrentEpoch(),
			ActionID:      "act-s31-drift",
			PrincipalID:   "rt-1",
			PrincipalRole: domain.RoleRuntime,
			ObservationID: "obs-2",
			Action: domain.Action{
				Kind:        domain.ActionClick,
				TargetPoint: domain.Point{X: 200, Y: 150},
				Summary:     "Click Save Draft button",
				BaseRisk:    domain.RiskL1LowImpact,
			},
		})
		if !errors.Is(err, ErrTargetVerification) || execB.count() != 0 || callsB.Load() != 2 {
			t.Fatalf("expected permanent fail-closed ErrTargetVerification without retry, err=%v exec=%d calls=%d", err, execB.count(), callsB.Load())
		}

		// Case C: HandleTakeover during settle wait aborts immediately (<50ms) and NEVER executes.
		execC := &fakeExecutor{}
		inSettle := make(chan struct{})
		var callsC atomic.Int32
		bC, _ := NewSafetyBroker(Config{
			SessionID: "sess-s31c",
			Executor:  execC,
			Verifier:  defaultVerifier(domain.ObservationSnapshot{ActiveWindow: safeWin}),
			PatchSampler: func(context.Context, domain.ActionProposal) (*image.RGBA, error) {
				if callsC.Add(1) == 1 {
					close(inSettle)
				}
				return baseImg, nil
			},
			PreDispatchSettleDelay: 150 * time.Millisecond,
			Quiet:                  NewQuietPeriodGuard(QuietPeriodConfig{}),
			RelaxedApproval:        true,
		})
		bC.SetTakeoverMonitorHealthy(true)
		_ = bC.AcquireWriteLease("rt-1", domain.RoleRuntime)

		done := make(chan error, 1)
		go func() {
			_, pErr := bC.Propose(context.Background(), domain.ActionProposal{
				SessionID:     "sess-s31c",
				Epoch:         bC.CurrentEpoch(),
				ActionID:      "act-s31-takeover",
				PrincipalID:   "rt-1",
				PrincipalRole: domain.RoleRuntime,
				ObservationID: "obs-3",
				Action: domain.Action{
					Kind:        domain.ActionClick,
					TargetPoint: domain.Point{X: 200, Y: 150},
					Summary:     "Click Save Draft button",
					BaseRisk:    domain.RiskL1LowImpact,
				},
			})
			done <- pErr
		}()
		<-inSettle
		time.Sleep(15 * time.Millisecond)
		t0 := time.Now()
		_ = bC.HandleTakeover(domain.RevokeHumanTakeover, "user grabbed mouse during settle")
		elapsed := time.Since(t0)
		pErr := <-done
		if pErr == nil || execC.count() != 0 {
			t.Fatalf("expected abort on takeover during settle, err=%v exec=%d", pErr, execC.count())
		}
		if elapsed > 100*time.Millisecond {
			t.Fatalf("HandleTakeover took %v (should abort 150ms settle immediately)", elapsed)
		}

		// Case D (Pi Shard 1 P2-1): Reused mutable *image.RGBA buffer mutated between captures MUST fail closed!
		sharedBuf := solidTestRGBA(400, 300, color.RGBA{R: 240, G: 245, B: 250, A: 255})
		var callsD atomic.Int32
		execD := &fakeExecutor{}
		bD, _ := NewSafetyBroker(Config{
			SessionID: "sess-s31d",
			Executor:  execD,
			Verifier:  defaultVerifier(domain.ObservationSnapshot{ActiveWindow: safeWin}),
			PatchSampler: func(context.Context, domain.ActionProposal) (*image.RGBA, error) {
				if callsD.Add(1) == 2 {
					// Mutate the EXACT same underlying Pix buffer in place!
					for i := 0; i < len(sharedBuf.Pix); i += 4 {
						sharedBuf.Pix[i], sharedBuf.Pix[i+1], sharedBuf.Pix[i+2] = 10, 10, 15
					}
				}
				return sharedBuf, nil
			},
			Quiet:           NewQuietPeriodGuard(QuietPeriodConfig{}),
			RelaxedApproval: true,
		})
		bD.SetTakeoverMonitorHealthy(true)
		_ = bD.AcquireWriteLease("rt-1", domain.RoleRuntime)
		_, err = bD.Propose(context.Background(), domain.ActionProposal{
			SessionID:     "sess-s31d",
			Epoch:         bD.CurrentEpoch(),
			ActionID:      "act-s31-reused-buf",
			PrincipalID:   "rt-1",
			PrincipalRole: domain.RoleRuntime,
			ObservationID: "obs-4",
			Action: domain.Action{
				Kind:        domain.ActionClick,
				TargetPoint: domain.Point{X: 200, Y: 150},
				Summary:     "Click Save Draft button",
				BaseRisk:    domain.RiskL1LowImpact,
			},
		})
		if !errors.Is(err, ErrTargetVerification) || execD.count() != 0 {
			t.Fatalf("reused mutated RGBA buffer MUST fail closed via deep copy, got err=%v exec=%d", err, execD.count())
		}

		// Case E (Pi Shard 1 P1-1): Production single-capture JPEG path (PatchSampler == nil) detects drift atomically!
		jpgBefore := solidTestJPEG(400, 300, color.RGBA{R: 240, G: 245, B: 250, A: 255})
		jpgDrifted := solidTestJPEG(400, 300, color.RGBA{R: 20, G: 25, B: 30, A: 255})
		var callsE atomic.Int32
		execE := &fakeExecutor{}
		bE, _ := NewSafetyBroker(Config{
			SessionID: "sess-s31e",
			Executor:  execE,
			Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
				frame := jpgBefore
				if callsE.Add(1) > 1 {
					frame = jpgDrifted
				}
				return domain.ObservationSnapshot{
					ObservationID:      p.ObservationID,
					SessionID:          p.SessionID,
					Epoch:              p.Epoch,
					CapturedAt:         time.Now(),
					ActiveWindow:       safeWin,
					EncodedJPEG:        frame,
					TargetRegionDigest: "fixed-digest-to-prove-local-patch-catches-drift",
				}, nil
			},
			PreDispatchSettleDelay: 10 * time.Millisecond,
			Quiet:                  NewQuietPeriodGuard(QuietPeriodConfig{}),
			RelaxedApproval:        true,
		})
		bE.SetTakeoverMonitorHealthy(true)
		_ = bE.AcquireWriteLease("rt-1", domain.RoleRuntime)
		_, err = bE.Propose(context.Background(), domain.ActionProposal{
			SessionID:     "sess-s31e",
			Epoch:         bE.CurrentEpoch(),
			ActionID:      "act-s31-jpeg-drift",
			PrincipalID:   "rt-1",
			PrincipalRole: domain.RoleRuntime,
			ObservationID: "obs-5",
			Action: domain.Action{
				Kind:        domain.ActionClick,
				TargetPoint: domain.Point{X: 200, Y: 150},
				Summary:     "Click Save Draft button",
				BaseRisk:    domain.RiskL1LowImpact,
			},
		})
		if !errors.Is(err, ErrTargetVerification) || execE.count() != 0 {
			t.Fatalf("single-capture JPEG drift MUST fail closed even without custom PatchSampler, got err=%v exec=%d", err, execE.count())
		}
	})

	t.Run("S32_HorizontalScrollDispatchAndWindowBoundsGuard", func(t *testing.T) {
		exec := &fakeExecutor{}
		b, _ := NewSafetyBroker(Config{
			SessionID:       "sess-s32",
			Executor:        exec,
			Verifier:        defaultVerifier(domain.ObservationSnapshot{ActiveWindow: safeWin}),
			Quiet:           NewQuietPeriodGuard(QuietPeriodConfig{}),
			RelaxedApproval: true,
		})
		b.SetTakeoverMonitorHealthy(true)
		_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

		_, err := b.Propose(context.Background(), domain.ActionProposal{
			SessionID:     "sess-s32",
			Epoch:         b.CurrentEpoch(),
			ActionID:      "act-s32-hscroll",
			PrincipalID:   "rt-1",
			PrincipalRole: domain.RoleRuntime,
			ObservationID: "obs-1",
			Action: domain.Action{
				Kind:        domain.ActionScroll,
				TargetPoint: domain.Point{X: 300, Y: 300},
				DeltaX:      -180,
				DeltaY:      0,
				BaseRisk:    domain.RiskL1LowImpact,
			},
		})
		if err != nil {
			t.Fatalf("horizontal scroll failed: %v", err)
		}
		if got := exec.lastAction(); got.DeltaX != -180 || got.DeltaY != 0 {
			t.Fatalf("expected DeltaX=-180 DeltaY=0, got %+v", got)
		}

		// Out-of-bounds horizontal scroll MUST fail closed.
		_, err = b.Propose(context.Background(), domain.ActionProposal{
			SessionID:     "sess-s32",
			Epoch:         b.CurrentEpoch(),
			ActionID:      "act-s32-hscroll-oob",
			PrincipalID:   "rt-1",
			PrincipalRole: domain.RoleRuntime,
			ObservationID: "obs-2",
			Action: domain.Action{
				Kind:        domain.ActionScroll,
				TargetPoint: domain.Point{X: 1500, Y: 300},
				DeltaX:      120,
				BaseRisk:    domain.RiskL1LowImpact,
			},
		})
		if !errors.Is(err, ErrTargetVerification) {
			t.Fatalf("expected out-of-bounds horizontal scroll to fail closed, got %v", err)
		}
	})
}
