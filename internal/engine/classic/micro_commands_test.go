package classic

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestMatchDesktopMicroCommandFastClick(t *testing.T) {
	act, sum, ok := MatchDesktopMicroCommand(`[DIVE_FAST_CLICK x=580 y=336 mode=single label="搜索"]`, "darwin")
	if !ok {
		t.Fatal("expected single fast-click match")
	}
	if act.Kind != domain.ActionClick || act.TargetPoint.X != 580 || act.TargetPoint.Y != 336 || act.BaseRisk != domain.RiskL1LowImpact {
		t.Fatalf("unexpected action: %+v", act)
	}
	if sum != "Click 搜索" || act.Summary != "Click 搜索" {
		t.Fatalf("unexpected summary: %q / %q", sum, act.Summary)
	}

	dbl, _, ok := MatchDesktopMicroCommand(`[DIVE_FAST_CLICK x=100.5 y=200.25 mode=double label="Open File"]`, "windows")
	if !ok || dbl.Kind != domain.ActionDoubleClick || dbl.TargetPoint.X != 100.5 || dbl.TargetPoint.Y != 200.25 || dbl.Summary != "Click Open File" {
		t.Fatalf("unexpected double fast-click: %+v ok=%v", dbl, ok)
	}

	rt, _, ok := MatchDesktopMicroCommand(`[DIVE_FAST_CLICK x=10 y=20 mode=right label="Menu"]`, "linux")
	if !ok || rt.Kind != domain.ActionRightClick {
		t.Fatalf("unexpected right fast-click: %+v ok=%v", rt, ok)
	}

	for _, bad := range []string{
		`[DIVE_FAST_CLICK x=NaN y=10 mode=single label="x"]`,
		`[DIVE_FAST_CLICK x=10 y=20 mode=bogus label="x"]`,
		`[DIVE_FAST_CLICK x=10 mode=single label="x"]`,
		`[DIVE_FAST_CLICK x=10 y=20 label="unclosed]`,
	} {
		if _, _, ok := MatchDesktopMicroCommand(bad, "darwin"); ok {
			t.Fatalf("expected malformed fast-click %q to be rejected", bad)
		}
	}
}

func TestMatchDesktopMicroCommandScrollAndHotkeys(t *testing.T) {
	scrollCases := []struct {
		goal string
		dy   float64
	}{
		{"向下滚动", -360},
		{"往下滑。", -360},
		{"scroll down", -360},
		{"page down", -360},
		{"大幅向下滚动", -720},
		{"scroll down more", -720},
		{"向上滚动", 360},
		{"往上滚", 360},
		{"scroll up!", 360},
		{"大幅向上滑", 720},
		{"scroll up more", 720},
	}
	for _, tc := range scrollCases {
		act, _, ok := MatchDesktopMicroCommand(tc.goal, "darwin")
		if !ok || act.Kind != domain.ActionScroll || !act.CoordinateLess || act.DeltaY != tc.dy {
			t.Fatalf("scroll %q: got act=%+v ok=%v, want dy=%v", tc.goal, act, ok, tc.dy)
		}
	}

	hotkeyCases := []struct {
		goal string
		goos string
		keys []string
	}{
		{"新建标签页", "darwin", []string{"cmd", "t"}},
		{"new tab", "windows", []string{"ctrl", "t"}},
		{"下一个标签页", "darwin", []string{"ctrl", "tab"}},
		{"prev tab", "linux", []string{"ctrl", "shift", "tab"}},
		{"返回上一页", "darwin", []string{"cmd", "["}},
		{"browser back", "windows", []string{"alt", "left"}},
		{"网页前进", "darwin", []string{"cmd", "]"}},
		{"go forward page", "linux", []string{"alt", "right"}},
		{"刷新页面", "darwin", []string{"cmd", "r"}},
		{"reload page", "windows", []string{"ctrl", "r"}},
		{"定位地址栏", "darwin", []string{"cmd", "l"}},
		{"focus address bar", "linux", []string{"ctrl", "l"}},
	}
	for _, tc := range hotkeyCases {
		act, _, ok := MatchDesktopMicroCommand(tc.goal, tc.goos)
		if !ok || act.Kind != domain.ActionHotkey || !reflect.DeepEqual(act.Keys, tc.keys) {
			t.Fatalf("hotkey %q (%s): got act=%+v ok=%v, want %v", tc.goal, tc.goos, act, ok, tc.keys)
		}
	}
}

func TestMatchDesktopMicroCommandOpenURLAndAppBoundaries(t *testing.T) {
	// Single-step URLs.
	for _, tc := range []struct {
		goal string
		want string
	}{
		{"打开 https://dive.makeup", "https://dive.makeup"},
		{"open https://github.com/web-casa", "https://github.com/web-casa"},
		{"打开 google.com", "https://google.com"},
		{"open github.com", "https://github.com"},
		{"访问 dive.makeup。", "https://dive.makeup"},
		{"go to example.com/docs", "https://example.com/docs"},
	} {
		act, _, ok := MatchDesktopMicroCommand(tc.goal, "darwin")
		if !ok || act.Kind != domain.ActionOpenURL || act.Text != tc.want {
			t.Fatalf("open url %q: got act=%+v ok=%v, want %q", tc.goal, act, ok, tc.want)
		}
	}

	// Single-step apps & high-risk escalation.
	appCases := []struct {
		goal     string
		goos     string
		wantApp  string
		wantRisk domain.ActionRisk
	}{
		{"打开 Safari", "darwin", "Safari", domain.RiskL1LowImpact},
		{"打开 访达", "darwin", "Finder", domain.RiskL1LowImpact},
		{"打开 计算器", "darwin", "Calculator", domain.RiskL1LowImpact},
		{"open Calculator", "darwin", "Calculator", domain.RiskL1LowImpact},
		{"打开 计算器", "windows", "calc.exe", domain.RiskL1LowImpact},
		{"打开 Terminal", "darwin", "Terminal", domain.RiskL3HighRisk},
		{"open Terminal", "darwin", "Terminal", domain.RiskL3HighRisk},
		{"打开 终端", "darwin", "Terminal", domain.RiskL3HighRisk},
		{"打开 cmd.exe", "windows", "cmd.exe", domain.RiskL3HighRisk},
	}
	for _, tc := range appCases {
		act, _, ok := MatchDesktopMicroCommand(tc.goal, tc.goos)
		if !ok || act.Kind != domain.ActionOpenApp || act.Text != tc.wantApp || act.BaseRisk != tc.wantRisk {
			t.Fatalf("open app %q (%s): got act=%+v ok=%v, want app=%q risk=%v", tc.goal, tc.goos, act, ok, tc.wantApp, tc.wantRisk)
		}
	}

	// Multi-step goals, UI-internal commands, and unsafe URLs MUST NOT be intercepted!
	rejectGoals := []string{
		"打开 google.com 搜索天气",
		"打开 github.com 并搜索 divemakeup",
		"open github.com and search divemakeup",
		"打开google.com并搜索",
		"打开 Safari 然后访问 google.com",
		"open Safari and go to google.com",
		"打开设置",
		"打开技能",
		"打开沙盒",
		"open settings",
		"打开 file:///etc/passwd",
		"open javascript:alert(1)",
		"打开我的账单看看",
		"帮我写一封邮件给张三",
		"打开 Chrome 搜索今天新闻",
		"打开 Safari.app 并关闭标签页",
		`"打开 google.com"`,
		`'scroll down'`,
		`“打开 Safari”`,
		`‘向下滚动’`,
		"`open github.com`",
		`"打开 Terminal`,
		`scroll up"`,
	}
	for _, g := range rejectGoals {
		if act, _, ok := MatchDesktopMicroCommand(g, "darwin"); ok {
			t.Fatalf("goal %q MUST NOT match micro-command fast-path, got %+v", g, act)
		}
	}
}

func TestEngineMicroCommandFastPathZeroLLMAndPreservesApproval(t *testing.T) {
	llmCalls := 0
	planner := funcPlanner{fn: func(_ context.Context, _ PlanRequest) (PlanDecision, error) {
		llmCalls++
		return PlanDecision{Done: true, Summary: "should never be called"}, nil
	}}
	obs := &v078Obs{frames: [][]byte{{1}}}
	prop := &v078Proposer{}
	eng, err := NewEngine(Config{
		SessionID:             "sess-micro-fast",
		ShareMode:             domain.ShareFollowActive,
		Observer:              obs,
		Proposer:              prop,
		Planner:               planner,
		InterStepSettleDelay:  500 * time.Millisecond,
		PostScrollSettleDelay: 500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	start := time.Now()
	res, err := eng.Run(context.Background(), "t-micro-1", "向下滚动", 1)
	elapsed := time.Since(start)
	if err != nil || res.Status != RunCompleted || res.StepsRun != 1 {
		t.Fatalf("expected 1-step micro-command completion, got res=%+v err=%v", res, err)
	}
	if llmCalls != 0 {
		t.Fatalf("expected 0 LLM planner invocations, got %d", llmCalls)
	}
	if elapsed > 200*time.Millisecond {
		t.Fatalf("micro-command should skip post-verify sleep, took %v", elapsed)
	}
	if len(prop.actions) != 1 || prop.actions[0].Kind != domain.ActionScroll || !prop.actions[0].CoordinateLess || prop.actions[0].DeltaY != -360 {
		t.Fatalf("unexpected proposed micro-command action: %+v", prop.actions)
	}
	if obs.idx != 1 {
		t.Fatalf("expected exactly 1 observation capture (no post-verify screenshot), got %d", obs.idx)
	}

	// OutcomeSubmitted also completes immediately in 1 step with 0 LLM calls and honest verified=false.
	propSub := &v078Proposer{
		onCall: func(_ int, p domain.ActionProposal) (domain.ActionResult, error) {
			return domain.ActionResult{ActionID: p.ActionID, Epoch: p.Epoch, Outcome: domain.OutcomeSubmitted}, nil
		},
	}
	engSub, _ := NewEngine(Config{
		SessionID: "sess-micro-sub",
		ShareMode: domain.ShareFollowActive,
		Observer:  &v078Obs{},
		Proposer:  propSub,
		Planner:   planner,
	})
	subRes, err := engSub.Run(context.Background(), "t-micro-sub", "打开 google.com", 1)
	if err != nil || subRes.Status != RunCompleted || subRes.StepsRun != 1 || llmCalls != 0 {
		t.Fatalf("expected submitted micro-command completion with 0 LLM calls, got res=%+v llmCalls=%d err=%v", subRes, llmCalls, err)
	}
	if len(subRes.Transcript) != 1 || subRes.Transcript[0].Outcome != "submitted" || subRes.Transcript[0].Verified {
		t.Fatalf("expected honest submitted/unverified transcript entry, got %+v", subRes.Transcript)
	}

	// High-risk "打开 Terminal" retains RiskL3HighRisk and pauses/waits on broker ApprovalRequired!
	var sawApprovalRisk domain.ActionRisk
	propApproval := &v078Proposer{
		onCall: func(_ int, p domain.ActionProposal) (domain.ActionResult, error) {
			sawApprovalRisk = p.Action.BaseRisk
			return domain.ActionResult{
				ActionID:         p.ActionID,
				Epoch:            p.Epoch,
				Outcome:          domain.OutcomeNotStarted,
				ApprovalRequired: true,
				ChallengeID:      "chal-terminal-1",
				Reason:           "high risk shell app",
			}, nil
		},
	}
	engAppr, _ := NewEngine(Config{
		SessionID: "sess-micro-approval",
		ShareMode: domain.ShareFollowActive,
		Observer:  &v078Obs{},
		Proposer:  propApproval,
		Planner:   planner,
	})
	apprRes, err := engAppr.Run(context.Background(), "t-micro-term", "打开 Terminal", 1)
	if err != nil || apprRes.Status != RunPausedApproval || apprRes.ChallengeID != "chal-terminal-1" {
		t.Fatalf("expected RunPausedApproval for Terminal, got res=%+v err=%v", apprRes, err)
	}
	if sawApprovalRisk != domain.RiskL3HighRisk {
		t.Fatalf("expected BaseRisk=RiskL3HighRisk for Terminal, got %v", sawApprovalRisk)
	}
	if llmCalls != 0 {
		t.Fatalf("expected 0 LLM calls even on approval-gated micro-command, got %d", llmCalls)
	}

	// When WaitApproval resolves verified, completes immediately in 1 step.
	engWait, _ := NewEngine(Config{
		SessionID: "sess-micro-wait",
		ShareMode: domain.ShareFollowActive,
		Observer:  &v078Obs{},
		Proposer:  propApproval,
		Planner:   planner,
		WaitApproval: func(_ context.Context, actionID string, epoch uint64) (domain.ActionResult, error) {
			return domain.ActionResult{ActionID: actionID, Epoch: epoch, Outcome: domain.OutcomeVerified}, nil
		},
	})
	waitRes, err := engWait.Run(context.Background(), "t-micro-wait", "打开 Terminal", 1)
	if err != nil || waitRes.Status != RunCompleted || waitRes.StepsRun != 1 || llmCalls != 0 {
		t.Fatalf("expected approval-continued completion with 0 LLM calls, got res=%+v llmCalls=%d err=%v", waitRes, llmCalls, err)
	}

	// PostVerifier confirmation & pause parity on OutcomeSubmitted micro-commands.
	engPVOK, _ := NewEngine(Config{
		SessionID: "sess-micro-pv-ok",
		ShareMode: domain.ShareFollowActive,
		Observer:  &v078Obs{},
		Proposer:  propSub,
		Planner:   planner,
		PostVerifier: func(_ context.Context, _, _ domain.ObservationSnapshot, _ domain.Action) (bool, string) {
			return true, "url opened"
		},
	})
	pvOKRes, err := engPVOK.Run(context.Background(), "t-micro-pv-ok", "打开 google.com", 1)
	if err != nil || pvOKRes.Status != RunCompleted || !pvOKRes.Transcript[0].Verified || pvOKRes.Checkpoint.HasAmbiguousPending {
		t.Fatalf("expected PostVerifier-confirmed micro-command completion, got res=%+v err=%v", pvOKRes, err)
	}

	engPVFail, _ := NewEngine(Config{
		SessionID: "sess-micro-pv-fail",
		ShareMode: domain.ShareFollowActive,
		Observer:  &v078Obs{},
		Proposer:  propSub,
		Planner:   planner,
		PostVerifier: func(_ context.Context, _, _ domain.ObservationSnapshot, _ domain.Action) (bool, string) {
			return false, "browser did not open"
		},
	})
	pvFailRes, err := engPVFail.Run(context.Background(), "t-micro-pv-fail", "打开 google.com", 1)
	if err != nil || pvFailRes.Status != RunPausedUnverified || pvFailRes.Transcript[0].Verified {
		t.Fatalf("expected RunPausedUnverified when PostVerifier rejects, got res=%+v err=%v", pvFailRes, err)
	}

	// Epoch revocation during WaitApproval must return RunStoppedEpoch instead of RunCompleted.
	epochs := domain.NewEpochController()
	startEp := epochs.Current()
	engRevoked, _ := NewEngine(Config{
		SessionID: "sess-micro-revoked",
		ShareMode: domain.ShareFollowActive,
		Observer:  &v078Obs{},
		Proposer:  propApproval,
		Planner:   planner,
		Epochs:    epochs,
		WaitApproval: func(_ context.Context, actionID string, epoch uint64) (domain.ActionResult, error) {
			epochs.Revoke(domain.RevokeHumanTakeover, "takeover during approval")
			return domain.ActionResult{ActionID: actionID, Epoch: epoch, Outcome: domain.OutcomeVerified}, nil
		},
	})
	revRes, err := engRevoked.Run(context.Background(), "t-micro-revoked", "打开 Terminal", startEp)
	if err != nil || revRes.Status != RunStoppedEpoch {
		t.Fatalf("expected RunStoppedEpoch when epoch revoked during WaitApproval, got res=%+v err=%v", revRes, err)
	}
}
