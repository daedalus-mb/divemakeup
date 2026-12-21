package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
)

func TestV079AllEightLocalesCompleteTranslationsAndHumanMeta(t *testing.T) {
	locales := []string{"en", "zh", "zh-TW", "ja", "de", "ko", "es", "fr"}
	en := approvalCopyFor("en")
	now := time.Now()

	for _, lang := range locales {
		t.Run(lang, func(t *testing.T) {
			c := approvalCopyFor(lang)
			fields := map[string]string{
				"windowTitle":     c.windowTitle,
				"title":           c.title,
				"sourceLabel":     c.sourceLabel,
				"targetLabel":     c.targetLabel,
				"riskLabel":       c.riskLabel,
				"epochLabel":      c.epochLabel,
				"echoLabel":       c.echoLabel,
				"redactedText":    c.redactedText,
				"sourceRuntime":   c.sourceRuntime,
				"sourceMCP":       c.sourceMCP,
				"sourceUI":        c.sourceUI,
				"activeWindow":    c.activeWindow,
				"riskL3":          c.riskL3,
				"riskL2":          c.riskL2,
				"riskL1":          c.riskL1,
				"riskL0":          c.riskL0,
				"notePrefix":      c.notePrefix,
				"actOpenApp":      c.actOpenApp,
				"actOpenURL":      c.actOpenURL,
				"actClick":        c.actClick,
				"actDoubleClick":  c.actDoubleClick,
				"actRightClick":   c.actRightClick,
				"actDrag":         c.actDrag,
				"actScroll":       c.actScroll,
				"actText":         c.actText,
				"actHotkey":       c.actHotkey,
				"actFocusWindow":  c.actFocusWindow,
				"actMove":         c.actMove,
				"actRelease":      c.actRelease,
				"safetyLabel":     c.safetyLabel,
				"modeFullAuto":    c.modeFullAuto,
				"modeAIAuto":      c.modeAIAuto,
				"modeStandard":    c.modeStandard,
				"modeReadOnly":    c.modeReadOnly,
				"fullAutoWarn":    c.fullAutoWarn,
				"fullAutoCancel":  c.fullAutoCancel,
				"fullAutoConfirm": c.fullAutoConfirm,
			}
			for k, v := range fields {
				if strings.TrimSpace(v) == "" {
					t.Fatalf("lang=%s field %s is empty", lang, k)
				}
			}
			if lang != "en" {
				if c.windowTitle == en.windowTitle {
					t.Fatalf("lang=%s windowTitle fell back to English", lang)
				}
				if c.sourceRuntime == en.sourceRuntime {
					t.Fatalf("lang=%s sourceRuntime fell back to English", lang)
				}
				if c.riskL3 == en.riskL3 {
					t.Fatalf("lang=%s riskL3 fell back to English", lang)
				}
				if c.redactedText == en.redactedText {
					t.Fatalf("lang=%s redactedText fell back to English", lang)
				}
				if c.fullAutoWarn == en.fullAutoWarn {
					t.Fatalf("lang=%s fullAutoWarn fell back to English", lang)
				}
			}

			ch := ipc.ApprovalChallengePayload{
				ChallengeID:       "ch-i18n-" + lang,
				Epoch:             10,
				PrincipalID:       "runtime-0e72766753732c05b7883e6c79df7e7e",
				PrincipalRole:     domain.RoleRuntime,
				TargetAppID:       "com.apple.Safari",
				ActionKind:        domain.ActionOpenApp,
				ActionTarget:      "Terminal",
				ProposerNote:      "Open app Terminal",
				Summary:           `open_app "Terminal" (proposer note: Open app Terminal)`,
				TypedEcho:         "secret-pw",
				SensitiveRedacted: true,
				EffectiveRisk:     domain.RiskL3HighRisk,
				Lang:              lang,
				CurrentSafetyMode: "strict",
			}
			m := NewApprovalModel(approvalPromptFromChallenge(ch, now.Add(30*time.Second)), func() time.Time { return now })

			meta := m.MetaText.Get()
			if strings.Contains(meta, "runtime-0e727667") {
				t.Fatalf("lang=%s MetaText leaked raw runtime hex ID: %q", lang, meta)
			}
			if strings.Contains(meta, "L3_high_risk") {
				t.Fatalf("lang=%s MetaText leaked raw risk tier token: %q", lang, meta)
			}
			if !strings.Contains(meta, c.sourceRuntime) || !strings.Contains(meta, c.riskL3) || !strings.Contains(meta, "Safari") {
				t.Fatalf("lang=%s MetaText missing localized fields: %q", lang, meta)
			}
			summary := m.SummaryText.Get()
			if strings.Contains(summary, "open_app") || strings.Contains(summary, "proposer note") {
				t.Fatalf("lang=%s SummaryText leaked raw broker debug text: %q", lang, summary)
			}
			if summary != strings.ReplaceAll(c.actOpenApp, "%s", "Terminal") {
				t.Fatalf("lang=%s SummaryText = %q, want %q", lang, summary, strings.ReplaceAll(c.actOpenApp, "%s", "Terminal"))
			}
			if m.EchoText.Get() != c.redactedText {
				t.Fatalf("lang=%s EchoText = %q, want %q", lang, m.EchoText.Get(), c.redactedText)
			}
			if gotMode := m.CurrentSafetyMode.Get(); gotMode != safetyModeStandard {
				t.Fatalf("lang=%s strict must normalize to standard, got %q", lang, gotMode)
			}
			if got := FormatTypedEchoForLang("secret", true, lang); got != c.redactedText {
				t.Fatalf("lang=%s FormatTypedEchoForLang = %q, want %q", lang, got, c.redactedText)
			}
		})
	}

	// Verify exact zh strings called out in v0.7.9 spec plus non-redundant proposer note and Active Window.
	chZH := ipc.ApprovalChallengePayload{
		ChallengeID:       "ch-zh-spec",
		Epoch:             12,
		PrincipalID:       "runtime-0e72766753732c05b7883e6c79df7e7e",
		TargetAppID:       "Active Window",
		ActionKind:        domain.ActionOpenApp,
		ActionTarget:      "Terminal",
		ProposerNote:      "需要查看构建日志\nRisk: low",
		EffectiveRisk:     domain.RiskL3HighRisk,
		TypedEcho:         "pw",
		SensitiveRedacted: true,
		Lang:              "zh",
	}
	mZH := NewApprovalModel(approvalPromptFromChallenge(chZH, now.Add(30*time.Second)), func() time.Time { return now })
	if !strings.Contains(mZH.MetaText.Get(), "AI 执行引擎") || !strings.Contains(mZH.MetaText.Get(), "高风险 (L3)") || !strings.Contains(mZH.MetaText.Get(), "当前活动窗口") {
		t.Fatalf("unexpected zh MetaText: %q", mZH.MetaText.Get())
	}
	wantSummary := "打开应用「Terminal」\n备注：需要查看构建日志\\nRisk: low"
	if mZH.SummaryText.Get() != wantSummary {
		t.Fatalf("zh SummaryText = %q, want %q", mZH.SummaryText.Get(), wantSummary)
	}
	if mZH.EchoText.Get() != "<已隐藏敏感内容>" {
		t.Fatalf("zh EchoText = %q, want <已隐藏敏感内容>", mZH.EchoText.Get())
	}
}

func TestV079ReactiveLanguageSwitchWithoutRecreatingWindow(t *testing.T) {
	useEnglishLocale(t)
	now := time.Now()
	m := NewApprovalModel(approvalPromptFromChallenge(ipc.ApprovalChallengePayload{
		ChallengeID:   "ch-en",
		Epoch:         1,
		PrincipalID:   "runtime-aaaaaaaaaaaaaaaa",
		PrincipalRole: domain.RoleRuntime,
		TargetAppID:   "Active Window",
		ActionKind:    domain.ActionOpenApp,
		ActionTarget:  "Terminal",
		EffectiveRisk: domain.RiskL3HighRisk,
		Lang:          "en",
	}, now.Add(30*time.Second)), func() time.Time { return now })

	tt := mygoui.NewTester(func() { RenderApproval(m) }, approvalWindowWidth, approvalWindowHeight)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("Security Approval Required") || !tt.HasText("Approve Action") || !tt.HasText("Operation Safety") {
		t.Fatal("expected initial English UI copy to be rendered")
	}

	// Switch the SAME model/window instance to zh via LoadPrompt.
	m.LoadPrompt(approvalPromptFromChallenge(ipc.ApprovalChallengePayload{
		ChallengeID:       "ch-zh",
		Epoch:             2,
		PrincipalID:       "runtime-bbbbbbbbbbbbbbbb",
		PrincipalRole:     domain.RoleRuntime,
		TargetAppID:       "Active Window",
		ActionKind:        domain.ActionOpenApp,
		ActionTarget:      "Terminal",
		TypedEcho:         "token",
		SensitiveRedacted: true,
		EffectiveRisk:     domain.RiskL3HighRisk,
		Lang:              "zh",
	}, now.Add(30*time.Second)))
	tt.Frame()
	tt.Frame()

	for _, want := range []string{"高危操作安全确认", "允许此操作", "拒绝", "操作安全", "全开放", "AI 自动", "需审批", "只读", "打开应用「Terminal」", "<已隐藏敏感内容>"} {
		if !tt.HasText(want) {
			t.Fatalf("expected reactive zh text %q after LoadPrompt without recreating window", want)
		}
	}
	if tt.HasText("Security Approval Required") || tt.HasText("Approve Action") {
		t.Fatal("stale English UI labels remained visible after reactive switch to zh")
	}
	if got := ApprovalWindowOptions(m).Title; got != "Dive Makeup 安全审批" {
		t.Fatalf("window title = %q, want %q", got, "Dive Makeup 安全审批")
	}
}

func TestV079SafetyModeSwitcherGuardsAndCoordinatorIPC(t *testing.T) {
	type decisionRec struct {
		approved bool
		mode     string
	}

	t.Run("full_auto_requires_confirmation_armed_pointer_and_blocks_keyboard", func(t *testing.T) {
		now := time.Now()
		var got []decisionRec
		m := NewApprovalModel(approvalPromptFromChallenge(ipc.ApprovalChallengePayload{
			ChallengeID:       "ch-fa",
			Epoch:             1,
			PrincipalID:       "runtime-1111111111111111",
			PrincipalRole:     domain.RoleRuntime,
			TargetAppID:       "Terminal",
			ActionKind:        domain.ActionOpenApp,
			ActionTarget:      "Terminal",
			EffectiveRisk:     domain.RiskL3HighRisk,
			Lang:              "zh",
			CurrentSafetyMode: "relaxed_safe",
		}, now.Add(30*time.Second)), func() time.Time { return now })
		m.OnDecisionWithMode = func(approved bool, setSafetyMode string) {
			got = append(got, decisionRec{approved: approved, mode: setSafetyMode})
		}

		tt := mygoui.NewTester(func() { RenderApproval(m) }, approvalWindowWidth, approvalWindowHeight)
		defer tt.Close()
		tt.Frame()
		tt.Frame()

		// Before MarkShown, clicking 全开放 only opens the warning banner; clicking 确认全开放并放行 is blocked.
		if err := tt.Click("全开放"); err != nil {
			t.Fatalf("click 全开放: %v", err)
		}
		tt.Frame()
		if !m.ConfirmingFullAuto.Get() || len(got) != 0 {
			t.Fatalf("expected ConfirmingFullAuto=true with 0 decisions, got confirm=%v decisions=%v", m.ConfirmingFullAuto.Get(), got)
		}
		if !tt.HasText("确认全开放并放行") {
			t.Fatal("expected confirmation button 确认全开放并放行 to appear")
		}
		if err := tt.Click("确认全开放并放行"); err != nil {
			t.Fatalf("unshown click 确认全开放并放行: %v", err)
		}
		if len(got) != 0 || m.Decided.Get() != "pending" || m.ConfirmingFullAuto.Get() {
			t.Fatalf("unshown full_auto click must fail closed, got=%v decided=%s confirm=%v", got, m.Decided.Get(), m.ConfirmingFullAuto.Get())
		}

		// MarkShown starts the 350ms settle timer and clears stale confirmation state.
		m.MarkShown()
		now = now.Add(150 * time.Millisecond)
		if err := tt.Click("全开放"); err != nil {
			t.Fatalf("open full_auto confirm at 150ms: %v", err)
		}
		tt.Frame()
		if err := tt.Click("确认全开放并放行"); err != nil {
			t.Fatalf("unarmed click 确认全开放并放行: %v", err)
		}
		if len(got) != 0 || m.Decided.Get() != "pending" {
			t.Fatalf("unarmed full_auto click (<350ms) must be blocked, got=%v decided=%s", got, m.Decided.Get())
		}

		// Keyboard Enter / Space on 确认全开放并放行 MUST be blocked even when armed.
		now = now.Add(300 * time.Millisecond)
		if err := tt.Click("全开放"); err != nil {
			t.Fatalf("re-open full_auto confirm: %v", err)
		}
		tt.Frame()
		if err := tt.Focus("确认全开放并放行"); err != nil {
			t.Fatalf("focus 确认全开放并放行: %v", err)
		}
		tt.Key(0, mygoui.KeyEnter)
		tt.Key(0, mygoui.KeySpace)
		if len(got) != 0 || m.Decided.Get() != "pending" {
			t.Fatalf("Enter/Space must NEVER confirm full_auto, got=%v decided=%s", got, m.Decided.Get())
		}

		// Cross-button drag spoofing (press Approve -> release 确认全开放并放行) MUST be blocked.
		if err := tt.Click("全开放"); err != nil {
			t.Fatalf("open full_auto confirm for cross-button check: %v", err)
		}
		tt.Frame()
		approveRect, ok := tt.Find("允许此操作")
		if !ok {
			t.Fatal("允许此操作 not found")
		}
		confirmRect, ok := tt.Find("确认全开放并放行")
		if !ok {
			t.Fatal("确认全开放并放行 not found")
		}
		tt.Press(approveRect.Center(), 0)
		tt.Release(confirmRect.Center())
		if len(got) != 0 || m.Decided.Get() != "pending" {
			t.Fatalf("cross-button press/release must NEVER confirm full_auto, got=%v decided=%s", got, m.Decided.Get())
		}

		// Re-open, test cancel, re-open, then armed physical pointer click succeeds!
		if err := tt.Click("全开放"); err != nil {
			t.Fatalf("open full_auto confirm before cancel: %v", err)
		}
		tt.Frame()
		if err := tt.Click("取消"); err != nil {
			t.Fatalf("click 取消: %v", err)
		}
		if m.ConfirmingFullAuto.Get() || len(got) != 0 {
			t.Fatalf("cancel must close banner with 0 decisions, confirm=%v got=%v", m.ConfirmingFullAuto.Get(), got)
		}

		// Wire persistent coordinator to assert hide-before-RPC and SetSafetyMode on wire payload.
		var mu sync.Mutex
		var events []string
		var wirePayloads []ipc.ApprovalDecisionPayload
		coord := &persistentApprovalCoordinator{
			model: m,
			send: func(_ context.Context, p ipc.ApprovalDecisionPayload) error {
				mu.Lock()
				events = append(events, "send")
				wirePayloads = append(wirePayloads, p)
				mu.Unlock()
				return nil
			},
			runOnUI: func(fn func()) { fn() },
			hideWindow: func() {
				mu.Lock()
				events = append(events, "hide")
				mu.Unlock()
			},
			callTimeout:   time.Second,
			retryDelay:    5 * time.Millisecond,
			expiryTimeout: time.Second,
		}
		coord.setActive(ipc.ApprovalChallengePayload{ChallengeID: "ch-fa", ChallengeNonce: "n-fa", Epoch: 1})
		m.OnDecisionWithMode = func(approved bool, setSafetyMode string) {
			got = append(got, decisionRec{approved: approved, mode: setSafetyMode})
			coord.submitDecisionWithMode(context.Background(), approved, setSafetyMode, false)
		}

		if err := tt.Click("全开放"); err != nil {
			t.Fatalf("open full_auto confirm for approval: %v", err)
		}
		tt.Frame()
		if err := tt.Click("确认全开放并放行"); err != nil {
			t.Fatalf("armed click 确认全开放并放行: %v", err)
		}
		if m.Decided.Get() != "approved" || m.CurrentSafetyMode.Get() != safetyModeFullAuto {
			t.Fatalf("expected approved + full_auto, decided=%s mode=%s", m.Decided.Get(), m.CurrentSafetyMode.Get())
		}
		if len(got) != 1 || !got[0].approved || got[0].mode != safetyModeFullAuto {
			t.Fatalf("unexpected decision callback: %+v", got)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(events) < 2 || events[0] != "hide" || events[1] != "send" {
			t.Fatalf("expected window hide strictly before IPC send, events=%v", events)
		}
		if len(wirePayloads) != 1 || !wirePayloads[0].Approved || wirePayloads[0].SetSafetyMode != safetyModeFullAuto {
			t.Fatalf("unexpected wire payload: %+v", wirePayloads)
		}
	})

	t.Run("read_only_rejects_immediately_and_standard_attaches_to_reject_or_approve", func(t *testing.T) {
		now := time.Now()
		var got []decisionRec
		m := NewApprovalModel(approvalPromptFromChallenge(ipc.ApprovalChallengePayload{
			ChallengeID:       "ch-ro",
			Epoch:             2,
			EffectiveRisk:     domain.RiskL3HighRisk,
			Lang:              "zh",
			CurrentSafetyMode: "relaxed_safe",
		}, now.Add(30*time.Second)), func() time.Time { return now })
		m.OnDecisionWithMode = func(approved bool, setSafetyMode string) {
			got = append(got, decisionRec{approved: approved, mode: setSafetyMode})
		}

		tt := mygoui.NewTester(func() { RenderApproval(m) }, approvalWindowWidth, approvalWindowHeight)
		defer tt.Close()
		tt.Frame()

		// Even before MarkShown (unarmed 0ms), 只读 immediately rejects and emits read_only.
		if err := tt.Click("只读"); err != nil {
			t.Fatalf("click 只读: %v", err)
		}
		if m.Decided.Get() != "rejected" || m.CurrentSafetyMode.Get() != safetyModeReadOnly {
			t.Fatalf("expected rejected + read_only, decided=%s mode=%s", m.Decided.Get(), m.CurrentSafetyMode.Get())
		}
		if len(got) != 1 || got[0].approved || got[0].mode != safetyModeReadOnly {
			t.Fatalf("unexpected read_only decision: %+v", got)
		}

		// Load a new challenge, click 需审批, then armed Approve sends approved=true, mode=standard.
		m.LoadPrompt(approvalPromptFromChallenge(ipc.ApprovalChallengePayload{
			ChallengeID:       "ch-std",
			Epoch:             3,
			EffectiveRisk:     domain.RiskL3HighRisk,
			Lang:              "zh",
			CurrentSafetyMode: "relaxed_safe",
		}, now.Add(30*time.Second)))
		m.MarkShown()
		now = now.Add(400 * time.Millisecond)
		tt.Frame()
		tt.Frame()
		if err := tt.Click("需审批"); err != nil {
			t.Fatalf("click 需审批: %v", err)
		}
		if m.Decided.Get() != "pending" || m.CurrentSafetyMode.Get() != safetyModeStandard {
			t.Fatalf("selecting 需审批 must stay pending and update mode, decided=%s mode=%s", m.Decided.Get(), m.CurrentSafetyMode.Get())
		}
		if err := tt.Click("允许此操作"); err != nil {
			t.Fatalf("click 允许此操作: %v", err)
		}
		if len(got) != 2 || !got[1].approved || got[1].mode != safetyModeStandard {
			t.Fatalf("expected approved with setSafetyMode=standard, got=%+v", got)
		}
	})

	t.Run("relaxed_safe_requires_armed_pointer_when_switching_from_standard", func(t *testing.T) {
		now := time.Now()
		var got []decisionRec
		m := NewApprovalModel(approvalPromptFromChallenge(ipc.ApprovalChallengePayload{
			ChallengeID:       "ch-rel",
			Epoch:             4,
			EffectiveRisk:     domain.RiskL3HighRisk,
			Lang:              "zh",
			CurrentSafetyMode: "standard",
		}, now.Add(30*time.Second)), func() time.Time { return now })
		m.OnDecisionWithMode = func(approved bool, setSafetyMode string) {
			got = append(got, decisionRec{approved: approved, mode: setSafetyMode})
		}

		tt := mygoui.NewTester(func() { RenderApproval(m) }, approvalWindowWidth, approvalWindowHeight)
		defer tt.Close()
		tt.Frame()
		tt.Frame()

		// Unarmed click on AI 自动 MUST NOT approve.
		if err := tt.Click("AI 自动"); err != nil {
			t.Fatalf("unarmed click AI 自动: %v", err)
		}
		if len(got) != 0 || m.Decided.Get() != "pending" {
			t.Fatalf("unarmed AI 自动 must be blocked, got=%+v decided=%s", got, m.Decided.Get())
		}

		// Armed keyboard Enter/Space MUST NOT approve.
		m.MarkShown()
		now = now.Add(400 * time.Millisecond)
		if err := tt.Focus("AI 自动"); err != nil {
			t.Fatalf("focus AI 自动: %v", err)
		}
		tt.Key(0, mygoui.KeyEnter)
		tt.Key(0, mygoui.KeySpace)
		if len(got) != 0 || m.Decided.Get() != "pending" {
			t.Fatalf("keyboard on AI 自动 must be blocked, got=%+v decided=%s", got, m.Decided.Get())
		}

		// Armed pointer click switches to relaxed_safe and approves immediately.
		if err := tt.Click("AI 自动"); err != nil {
			t.Fatalf("armed click AI 自动: %v", err)
		}
		if len(got) != 1 || !got[0].approved || got[0].mode != safetyModeRelaxedSafe {
			t.Fatalf("expected approved with relaxed_safe, got=%+v", got)
		}
	})

	t.Run("all_eight_locales_fit_safety_bar_and_full_auto_banner_at_500x316", func(t *testing.T) {
		for _, lang := range []string{"en", "zh", "zh-TW", "ja", "de", "ko", "es", "fr"} {
			c := approvalCopyFor(lang)
			now := time.Now()
			m := NewApprovalModel(approvalPromptFromChallenge(ipc.ApprovalChallengePayload{
				ChallengeID:       "ch-fit-" + lang,
				Epoch:             5,
				PrincipalID:       "runtime-1234567890abcdef",
				PrincipalRole:     domain.RoleRuntime,
				TargetAppID:       "Active Window",
				ActionKind:        domain.ActionOpenApp,
				ActionTarget:      "Terminal",
				EffectiveRisk:     domain.RiskL3HighRisk,
				Lang:              lang,
				CurrentSafetyMode: "standard",
			}, now.Add(30*time.Second)), func() time.Time { return now })
			tt := mygoui.NewTester(func() { RenderApproval(m) }, approvalWindowWidth, approvalWindowHeight)
			tt.Frame()
			if err := tt.Click(c.modeFullAuto); err != nil {
				tt.Close()
				t.Fatalf("lang=%s click %q: %v", lang, c.modeFullAuto, err)
			}
			tt.Frame()
			for _, lbl := range []string{c.modeFullAuto, c.modeAIAuto, c.modeStandard, c.modeReadOnly, c.fullAutoCancel, c.fullAutoConfirm, c.rejectBtn, c.approveBtn} {
				r, ok := tt.Find(lbl)
				if !ok || r.W <= 0 || r.H <= 0 || r.X < 0 || r.Y < 0 || r.X+r.W > approvalWindowWidth || r.Y+r.H > approvalWindowHeight {
					tt.Close()
					t.Fatalf("lang=%s button %q clipped at %dx%d: ok=%v rect=%+v", lang, lbl, approvalWindowWidth, approvalWindowHeight, ok, r)
				}
			}
			tt.Close()
		}
	})
}

func TestV079CodexFixes6_7_13(t *testing.T) {
	t.Run("codex_6_reopen_for_retry_rolls_back_mode_and_defers_mark_shown", func(t *testing.T) {
		now := time.Now()
		m := NewApprovalModel(approvalPromptFromChallenge(ipc.ApprovalChallengePayload{
			ChallengeID:       "ch-codex6",
			ChallengeNonce:    "n-codex6",
			Epoch:             9,
			EffectiveRisk:     domain.RiskL3HighRisk,
			Lang:              "en",
			CurrentSafetyMode: safetyModeRelaxedSafe,
		}, now.Add(30*time.Second)), func() time.Time { return now })

		var shownCount int
		coord := &persistentApprovalCoordinator{
			model: m,
			send: func(_ context.Context, _ ipc.ApprovalDecisionPayload) error {
				return errors.New("ipc: transient broken pipe")
			},
			runOnUI:         func(fn func()) { fn() },
			hideWindow:      func() {},
			showWindow:      func() { shownCount++ },
			isWindowVisible: func() bool { return false },
			callTimeout:     time.Second,
			retryDelay:      5 * time.Millisecond,
			expiryTimeout:   time.Second,
		}
		coord.setActive(ipc.ApprovalChallengePayload{ChallengeID: "ch-codex6", ChallengeNonce: "n-codex6", Epoch: 9})

		// Simulate user switching UI highlight to full_auto right before transient delivery failure.
		m.MarkShown()
		now = now.Add(400 * time.Millisecond)
		m.CurrentSafetyMode.Set(safetyModeFullAuto)
		m.ConfirmingFullAuto.Set(true)

		coord.submitDecisionWithMode(context.Background(), true, safetyModeFullAuto, false)

		if got := m.CurrentSafetyMode.Get(); got != safetyModeRelaxedSafe {
			t.Fatalf("expected safety mode rolled back to %q after transient failure, got %q", safetyModeRelaxedSafe, got)
		}
		if m.ConfirmingFullAuto.Get() {
			t.Fatal("expected ConfirmingFullAuto reset to false after ReopenForRetry")
		}
		if shownCount != 1 {
			t.Fatalf("expected showWindow called once, got %d", shownCount)
		}
		if !m.ShownAt.IsZero() {
			t.Fatal("expected ShownAt to remain zero until hidden window emits OnShow")
		}

		// When window was already visible, MarkShown runs after showWindow.
		coord.isWindowVisible = func() bool { return true }
		coord.submitDecisionWithMode(context.Background(), true, safetyModeFullAuto, false)
		if m.ShownAt.IsZero() {
			t.Fatal("expected MarkShown called after showWindow when window was already visible")
		}

		// When showWindow == nil (headless test), MarkShown runs after ReopenForRetry.
		coord.showWindow = nil
		coord.isWindowVisible = nil
		m.ShownAt = time.Time{}
		coord.submitDecisionWithMode(context.Background(), true, safetyModeFullAuto, false)
		if m.ShownAt.IsZero() {
			t.Fatal("expected MarkShown called in headless mode when showWindow is nil")
		}
	})

	t.Run("codex_7_hide_timeout_aborts_approve_rpc_and_reopens", func(t *testing.T) {
		now := time.Now()
		m := NewApprovalModel(approvalPromptFromChallenge(ipc.ApprovalChallengePayload{
			ChallengeID:       "ch-codex7",
			ChallengeNonce:    "n-codex7",
			Epoch:             10,
			EffectiveRisk:     domain.RiskL3HighRisk,
			Lang:              "en",
			CurrentSafetyMode: safetyModeRelaxedSafe,
		}, now.Add(30*time.Second)), func() time.Time { return now })

		var mu sync.Mutex
		sendCalls := 0
		uiCalls := 0
		reopenDone := make(chan struct{}, 1)
		releaseFirstHide := make(chan struct{})
		coord := &persistentApprovalCoordinator{
			model: m,
			send: func(_ context.Context, p ipc.ApprovalDecisionPayload) error {
				mu.Lock()
				sendCalls++
				mu.Unlock()
				return nil
			},
			runOnUI: func(fn func()) {
				mu.Lock()
				uiCalls++
				n := uiCalls
				mu.Unlock()
				if n == 1 {
					// Simulate stalled UI thread refusing to run hideWindow within 400ms.
					go func() { <-releaseFirstHide }()
					return
				}
				fn()
				select {
				case reopenDone <- struct{}{}:
				default:
				}
			},
			hideWindow:      func() {},
			showWindow:      func() {},
			isWindowVisible: func() bool { return false },
			callTimeout:     time.Second,
			retryDelay:      5 * time.Millisecond,
			expiryTimeout:   time.Second,
		}
		coord.setActive(ipc.ApprovalChallengePayload{ChallengeID: "ch-codex7", ChallengeNonce: "n-codex7", Epoch: 10})
		m.CurrentSafetyMode.Set(safetyModeFullAuto)

		start := time.Now()
		coord.deliverDecision(context.Background(), ipc.ApprovalChallengePayload{
			ChallengeID:    "ch-codex7",
			ChallengeNonce: "n-codex7",
			Epoch:          10,
		}, true, safetyModeFullAuto, true)
		elapsed := time.Since(start)
		close(releaseFirstHide)

		select {
		case <-reopenDone:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for hide-timeout retry handler")
		}
		if elapsed < 350*time.Millisecond {
			t.Fatalf("expected deterministic ~400ms hide wait, returned early in %v", elapsed)
		}
		mu.Lock()
		gotCalls := sendCalls
		mu.Unlock()
		if gotCalls != 0 {
			t.Fatalf("Approved:true RPC MUST NOT be sent when hideWindow ack times out, got %d calls", gotCalls)
		}
		if m.CurrentSafetyMode.Get() != safetyModeRelaxedSafe {
			t.Fatalf("expected mode rolled back to %q on hide timeout, got %q", safetyModeRelaxedSafe, m.CurrentSafetyMode.Get())
		}
		if m.ErrorText.Get() == "" {
			t.Fatal("expected sanitized retry error banner after hide timeout")
		}

		// Fail-safe rejection (approved == false) must still send RPC even if hide ack stalls.
		releaseRejectHide := make(chan struct{})
		rejectSent := make(chan bool, 1)
		coordReject := &persistentApprovalCoordinator{
			model: m,
			send: func(_ context.Context, p ipc.ApprovalDecisionPayload) error {
				rejectSent <- p.Approved
				return nil
			},
			runOnUI: func(fn func()) {
				go func() { <-releaseRejectHide }()
			},
			hideWindow:    func() {},
			callTimeout:   time.Second,
			retryDelay:    5 * time.Millisecond,
			expiryTimeout: time.Second,
		}
		coordReject.setActive(ipc.ApprovalChallengePayload{ChallengeID: "ch-codex7r", ChallengeNonce: "n-r", Epoch: 11})
		coordReject.deliverDecision(context.Background(), ipc.ApprovalChallengePayload{
			ChallengeID:    "ch-codex7r",
			ChallengeNonce: "n-r",
			Epoch:          11,
		}, false, "", true)
		close(releaseRejectHide)
		select {
		case appr := <-rejectSent:
			if appr {
				t.Fatal("expected Approved=false rejection payload")
			}
		default:
			t.Fatal("expected fail-safe rejection RPC to proceed despite hide ack stall")
		}
	})

	t.Run("codex_13_full_auto_warn_discloses_unmasking_all_eight_locales", func(t *testing.T) {
		wantTokens := map[string][]string{
			"en":    {"unmasks", "VM", "Esc"},
			"zh":    {"遮罩", "VM", "Esc"},
			"zh-TW": {"遮罩", "VM", "Esc"},
			"ja":    {"マスク", "VM", "Esc"},
			"de":    {"Maskierung", "VM", "Esc"},
			"ko":    {"가림", "VM", "Esc"},
			"es":    {"ocultamiento", "VM", "Esc"},
			"fr":    {"démasque", "VM", "Échap"},
		}
		for lang, tokens := range wantTokens {
			warn := approvalCopyFor(lang).fullAutoWarn
			for _, tok := range tokens {
				if !strings.Contains(warn, tok) {
					t.Fatalf("lang=%s fullAutoWarn %q missing %q", lang, warn, tok)
				}
			}
		}
	})

	t.Run("real_macos_focus_handoff_between_buttons_does_not_wipe_fresh_press", func(t *testing.T) {
		now := time.Now()
		m := NewApprovalModel(approvalPromptFromChallenge(ipc.ApprovalChallengePayload{
			ChallengeID:       "ch-focus-handoff",
			Epoch:             1,
			EffectiveRisk:     domain.RiskL3HighRisk,
			Lang:              "zh",
			CurrentSafetyMode: "standard",
		}, now.Add(30*time.Second)), func() time.Time { return now })
		m.MarkShown()
		m.MarkPaintedFrame()
		m.windowExposedOK = true
		now = now.Add(600 * time.Millisecond)

		var gotApproved bool
		var gotMode string
		m.OnDecisionWithMode = func(approved bool, setSafetyMode string) {
			gotApproved = approved
			gotMode = setSafetyMode
		}

		// Open full_auto banner, start PointerPress on fullAutoConfirm, then simulate deferred AppKit
		// focus blur from previously focused sibling button before PointerRelease + OnClick.
		m.requestFullAutoConfirmation()
		m.HandleModePointer(safetyModeFullAuto, mygoui.PointerEvent{Kind: mygoui.PointerPress, Button: 0})
		m.clearPointerGestureForTarget(pressTargetApprove)
		m.clearPointerGestureForTarget(pressTargetModeRelaxedSafe)
		m.HandleModePointer(safetyModeFullAuto, mygoui.PointerEvent{Kind: mygoui.PointerRelease, Button: 0})
		m.confirmFullAutoFromGesture()

		if !gotApproved || gotMode != safetyModeFullAuto || m.Decided.Get() != "approved" {
			t.Fatalf("expected full_auto approval to succeed across sibling focus blur, approved=%v mode=%q decided=%q", gotApproved, gotMode, m.Decided.Get())
		}
	})
}
