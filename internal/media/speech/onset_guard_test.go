package speech

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOnsetGuardDiscardEchoRestoresPriorWatchdogDeadline(t *testing.T) {
	now := time.Now()
	g := NewOnsetGuard(3 * time.Second)
	g.nowFn = func() time.Time { return now }

	// Acquire onset A at t=0 -> deadline t=3s.
	tokA := g.AcquireOnset()
	dlA, ok := g.ActiveDeadline()
	if !ok {
		t.Fatal("expected guard locked after tokA")
	}

	// Advance to t=1.2s and acquire onset B (e.g. TTS echo) -> deadline t=4.2s.
	now = now.Add(1200 * time.Millisecond)
	tokB := g.AcquireOnset()
	dlB, ok := g.ActiveDeadline()
	if !ok || !dlB.After(dlA) {
		t.Fatalf("expected tokB deadline after tokA deadline: dlA=%v dlB=%v ok=%v", dlA, dlB, ok)
	}

	// Stale token discard must return false and leave tokB intact.
	if g.DiscardEchoOnset(tokA) {
		t.Fatal("stale tokA discard must return false while tokB is active")
	}
	if curDL, ok := g.ActiveDeadline(); !ok || !curDL.Equal(dlB) {
		t.Fatalf("expected tokB deadline preserved after stale discard, got %v (ok=%v)", curDL, ok)
	}

	// Discarding echo tokB MUST restore tokA's exact unexpired deadline (t=3s), NOT wipe it.
	if !g.DiscardEchoOnset(tokB) {
		t.Fatal("expected DiscardEchoOnset(tokB) to return true")
	}
	restoredDL, ok := g.ActiveDeadline()
	if !ok || !restoredDL.Equal(dlA) {
		t.Fatalf("expected restored deadline %v, got %v (ok=%v)", dlA, restoredDL, ok)
	}

	// Still locked at t=2.9s, then expires at t=3.0s.
	now = now.Add(1700 * time.Millisecond) // t=2.9s
	if !g.IsLocked() {
		t.Fatal("expected restored prior deadline to remain locked at t=2.9s")
	}
	now = now.Add(100 * time.Millisecond) // t=3.0s
	if g.IsLocked() {
		t.Fatal("expected restored prior deadline to expire at t=3.0s")
	}

	// If prior deadline already expired before echo discard, discarding echo unlocks immediately.
	tokC := g.AcquireOnset() // t=3.0s -> deadline t=6.0s
	now = now.Add(2500 * time.Millisecond)
	tokD := g.AcquireOnset() // t=5.5s -> deadline t=8.5s
	now = now.Add(600 * time.Millisecond)
	if !g.DiscardEchoOnset(tokD) {
		t.Fatalf("expected tokD discard true (tokC=%d)", tokC)
	}
	if g.IsLocked() {
		t.Fatal("expected unlocked when prior deadline already expired")
	}
}

func TestOnsetGuardClearAllIsNonBlockingUnderContention(t *testing.T) {
	g := NewOnsetGuard(3 * time.Second)
	g.AcquireOnset()
	if !g.IsLocked() {
		t.Fatal("expected locked before ClearAll")
	}

	// Hold mutex externally to prove ClearAll does not block.
	g.mu.Lock()
	done := make(chan time.Duration, 1)
	go func() {
		start := time.Now()
		g.ClearAll()
		done <- time.Since(start)
	}()
	select {
	case dur := <-done:
		if dur > 15*time.Millisecond {
			t.Fatalf("ClearAll took too long under contention: %v", dur)
		}
	case <-time.After(50 * time.Millisecond):
		g.mu.Unlock()
		t.Fatal("ClearAll blocked on held mutex")
	}
	g.mu.Unlock()

	if g.IsLocked() {
		t.Fatal("expected unlocked after contended ClearAll")
	}

	// Deterministic race test: AcquireOnset waiting on mu while ClearAll increments clearGen
	// MUST return 0 and leave the guard unlocked.
	g.mu.Lock()
	tokCh := make(chan uint64, 1)
	go func() {
		tokCh <- g.AcquireOnset()
	}()
	time.Sleep(10 * time.Millisecond)
	g.ClearAll()
	g.mu.Unlock()
	if tok := <-tokCh; tok != 0 {
		t.Fatalf("AcquireOnset racing with ClearAll must return 0, got %d", tok)
	}
	if g.IsLocked() {
		t.Fatal("guard must remain unlocked after raced AcquireOnset + ClearAll")
	}

	// Concurrent stress test for race detector cleanliness.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				tok := g.AcquireOnset()
				switch (id + j) % 4 {
				case 0:
					g.Release(tok)
				case 1:
					g.DiscardEchoOnset(tok)
				case 2:
					g.ClearAll()
				default:
					_ = g.IsLocked()
					_ = g.ActiveToken()
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestAnalyzeVoiceUtteranceStopsBackchannelsAndRevisions(t *testing.T) {
	stops := []string{
		"停", "停！", "停止", "停止。", "停下", "别动", "暂停", "取消",
		"停，别动", "停下别动", "stop", "Stop!", "STOP.", "halt", "cancel", "abort",
		"stop please", "please stop",
	}
	for _, s := range stops {
		a := AnalyzeVoiceUtterance(s)
		if a.Raw != s {
			t.Fatalf("Raw mutated: got %q want %q", a.Raw, s)
		}
		if !a.IsStandaloneStop {
			t.Fatalf("expected IsStandaloneStop=true for %q, got %+v", s, a)
		}
	}

	nonStops := []string{
		"别停", "不要停", "不要停止", "别暂停", "别取消", "不停",
		"don't stop", "do not stop", "stop button", "click the stop button",
		"点击暂停按钮", "点击停止按钮", "暂停按钮", "如何取消订单",
		"https://dive.makeup/stop", "/tmp/stop_script.sh", "stop_btn",
		"停止，不对改成打开设置",
	}
	for _, s := range nonStops {
		a := AnalyzeVoiceUtterance(s)
		if a.Raw != s {
			t.Fatalf("Raw mutated: got %q want %q", a.Raw, s)
		}
		if a.IsStandaloneStop {
			t.Fatalf("expected IsStandaloneStop=false for %q, got %+v", s, a)
		}
	}

	backchannels := []string{
		"嗯", "嗯嗯", "哦", "好", "好的", "行", "对", "明白", "知道了",
		"ok", "okay", "uh-huh", "mm-hmm", "yeah", "yep", "got it",
		"OK.", "嗯，好的", "好的！",
	}
	for _, s := range backchannels {
		a := AnalyzeVoiceUtterance(s)
		if !a.IsShortBackchannel || a.IsStandaloneStop || a.HasRevisionCue {
			t.Fatalf("expected pure backchannel for %q, got %+v", s, a)
		}
	}

	nonBackchannels := []string{
		"好的帮我点保存", "对，打开设置", "ok click submit", "嗯，不对", "好的等等", "行，改成蓝色",
	}
	for _, s := range nonBackchannels {
		a := AnalyzeVoiceUtterance(s)
		if a.IsShortBackchannel {
			t.Fatalf("expected IsShortBackchannel=false for %q, got %+v", s, a)
		}
	}

	// Revision cues + strict preservation of URLs, file paths, and code identifiers.
	cases := []struct {
		raw      string
		wantCue  bool
		wantTail string
		mustKeep string
	}{
		{
			raw:      "不对，打开 https://dive.makeup/docs",
			wantCue:  true,
			wantTail: "打开 https://dive.makeup/docs",
			mustKeep: "https://dive.makeup/docs",
		},
		{
			raw:      "不是这个，打开 /usr/local/bin/my_tool",
			wantCue:  true,
			wantTail: "打开 /usr/local/bin/my_tool",
			mustKeep: "/usr/local/bin/my_tool",
		},
		{
			raw:      "说错了，点击 OnStopReport 按钮",
			wantCue:  true,
			wantTail: "点击 OnStopReport 按钮",
			mustKeep: "OnStopReport",
		},
		{
			raw:      "搞错了，算了，打开 https://dive.makeup/api",
			wantCue:  true,
			wantTail: "打开 https://dive.makeup/api",
			mustKeep: "https://dive.makeup/api",
		},
		{
			raw:      "把背景改成深色模式",
			wantCue:  true,
			wantTail: "把背景改成深色模式",
			mustKeep: "背景改成深色模式",
		},
		{
			raw:      "把图标换成 /assets/logo_v2.png",
			wantCue:  true,
			wantTail: "把图标换成 /assets/logo_v2.png",
			mustKeep: "/assets/logo_v2.png",
		},
		{
			raw:      "open https://dive.makeup/a wait actually https://dive.makeup/b",
			wantCue:  true,
			wantTail: "https://dive.makeup/b",
			mustKeep: "https://dive.makeup/b",
		},
		{
			raw:      "no open settings",
			wantCue:  true,
			wantTail: "open settings",
			mustKeep: "open settings",
		},
		{
			raw:      "open docs instead",
			wantCue:  true,
			wantTail: "open docs instead",
			mustKeep: "open docs instead",
		},
		{
			raw:      "重来，打开 C:\\Users\\dev\\config.json",
			wantCue:  true,
			wantTail: "打开 C:\\Users\\dev\\config.json",
			mustKeep: "C:\\Users\\dev\\config.json",
		},
		{
			raw:     "等等",
			wantCue: true,
		},
		// False-positive rejections (URLs, paths, identifiers, interrogatives, word substrings).
		{raw: "打开 https://dive.makeup/docs/actually-wait", wantCue: false},
		{raw: "检查 /tmp/no_wait_test.go", wantCue: false},
		{raw: "node app.js", wantCue: false},
		{raw: "know how to export", wantCue: false},
		{raw: "await response from server", wantCue: false},
		{raw: "join the waitlist", wantCue: false},
		{raw: "这是不是保存按钮", wantCue: false},
		{raw: "这个颜色对不对", wantCue: false},
		{raw: "stop_btn_handler", wantCue: false},
	}
	for _, tc := range cases {
		a := AnalyzeVoiceUtterance(tc.raw)
		if a.Raw != tc.raw {
			t.Fatalf("Raw mutated: got %q want %q", a.Raw, tc.raw)
		}
		if a.HasRevisionCue != tc.wantCue {
			t.Fatalf("AnalyzeVoiceUtterance(%q).HasRevisionCue=%v want %v (got %+v)", tc.raw, a.HasRevisionCue, tc.wantCue, a)
		}
		if tc.wantTail != "" && a.RevisedInstruction != tc.wantTail {
			t.Fatalf("AnalyzeVoiceUtterance(%q).RevisedInstruction=%q want %q", tc.raw, a.RevisedInstruction, tc.wantTail)
		}
		if tc.mustKeep != "" && !strings.Contains(a.RevisedInstruction, tc.mustKeep) {
			t.Fatalf("expected %q preserved verbatim in %q", tc.mustKeep, a.RevisedInstruction)
		}
	}
}

func TestMergeRevisedGoalPreservesStepsAndInsertsBoundaryOnlyWhenGlued(t *testing.T) {
	// Glued CJK segments -> inserts clean separator and preserves completed steps.
	got := MergeRevisedGoal("打开设置", "不对改成打开 https://dive.makeup/docs", []string{"启动应用", "登录账号"})
	want := "已完成: 启动应用 | 登录账号 | 打开设置 | 不对改成打开 https://dive.makeup/docs"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}

	// Already separated by punctuation -> does NOT insert duplicate separator.
	got2 := MergeRevisedGoal("打开设置。", "改成打开 /tmp/a_b.txt", nil)
	want2 := "打开设置。改成打开 /tmp/a_b.txt"
	if got2 != want2 {
		t.Fatalf("got %q want %q", got2, want2)
	}

	// Glued English segments -> inserts clean separator without fusing words or URLs.
	got3 := MergeRevisedGoal("open https://dive.makeup/a", "actually https://dive.makeup/b", []string{"step_1"})
	want3 := "Completed: step_1 | open https://dive.makeup/a | actually https://dive.makeup/b"
	if got3 != want3 {
		t.Fatalf("got %q want %q", got3, want3)
	}

	// Existing trailing separator in previous goal -> no duplicate separator.
	got4 := MergeRevisedGoal("open docs |", " actually open api", nil)
	want4 := "open docs |actually open api"
	if got4 != want4 {
		t.Fatalf("got %q want %q", got4, want4)
	}
}
