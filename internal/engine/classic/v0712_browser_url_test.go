package classic

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
)

func v0712TestBrowserA() (input, canonical, alias string) {
	switch runtime.GOOS {
	case "darwin":
		return "Safari", "Safari", "com.apple.Safari"
	case "windows":
		return "Firefox", "firefox.exe", "Mozilla Firefox"
	default:
		return "Firefox", "firefox", "mozilla firefox"
	}
}

func v0712TestBrowserB() (input, canonical string) {
	switch runtime.GOOS {
	case "darwin":
		return "Google Chrome", "Google Chrome"
	case "windows":
		return "Google Chrome", "chrome.exe"
	default:
		return "Google Chrome", "google-chrome"
	}
}

func v0712TestBrowserBWindow() domain.WindowIdentity {
	_, canon := v0712TestBrowserB()
	return domain.WindowIdentity{
		WindowID:             "win-browser-b",
		PID:                  202,
		ProcessStartUnixNano: 2002,
		AppID:                canon,
		Title:                "Browser B",
		Integrity:            domain.IntegrityMedium,
		Bounds:               domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
	}
}

func v0712TestNonBrowserWindow() domain.WindowIdentity {
	return domain.WindowIdentity{
		WindowID:             "win-files",
		PID:                  303,
		ProcessStartUnixNano: 3003,
		AppID:                "Finder",
		Title:                "Files",
		Integrity:            domain.IntegrityMedium,
		Bounds:               domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
	}
}

type winSeqObs struct {
	wins []domain.WindowIdentity
	idx  int
}

func (o *winSeqObs) Capture(_ context.Context, req ports.CaptureRequest) (domain.ObservationSnapshot, error) {
	var win domain.WindowIdentity
	if len(o.wins) > 0 {
		i := o.idx
		if i >= len(o.wins) {
			i = len(o.wins) - 1
		}
		win = o.wins[i]
	}
	o.idx++
	return domain.ObservationSnapshot{
		ObservationID: "obs-v0712",
		SessionID:     req.SessionID,
		Epoch:         req.Epoch,
		ActiveWindow:  win,
	}, nil
}
func (o *winSeqObs) Displays(context.Context) ([]domain.DisplayInfo, error) { return nil, nil }
func (o *winSeqObs) ActiveWindow(context.Context, int) (domain.WindowIdentity, error) {
	if len(o.wins) == 0 {
		return domain.WindowIdentity{}, nil
	}
	return o.wins[0], nil
}
func (o *winSeqObs) TargetDigest(context.Context, domain.Point) (string, error) { return "d", nil }

func TestV0712MicroCommandBrowserTargetedOpenURL(t *testing.T) {
	cases := []struct {
		goal    string
		goos    string
		wantURL string
		wantApp string
	}{
		{"帮我打开safari，然后打开google的网站", "darwin", "https://www.google.com", "Safari"},
		{"请帮我用 Safari 打开 github.com", "darwin", "https://github.com", "Safari"},
		{"在 Chrome 里打开 https://example.com。", "darwin", "https://example.com", "Google Chrome"},
		{"麻烦帮我打开 Safari 然后访问 google.com", "darwin", "https://google.com", "Safari"},
		{"打开 Safari 然后访问 google.com", "darwin", "https://google.com", "Safari"},
		{"open Safari and go to google.com", "darwin", "https://google.com", "Safari"},
		{"please open google.com in Safari", "darwin", "https://google.com", "Safari"},
		{"Could you launch Firefox, and then visit https://github.com?", "linux", "https://github.com?", "firefox"},
		{"open Firefox and visit https://example.com/report.", "linux", "https://example.com/report.", "firefox"},
		{"open Firefox and visit https://example.com/q?", "linux", "https://example.com/q?", "firefox"},
		{"open https://example.com/report in Safari.", "darwin", "https://example.com/report", "Safari"},
		{"open Safari and visit google.com.", "darwin", "https://google.com", "Safari"},
		{"用 Firefox 打开 google.com的网站", "linux", "https://google.com", "firefox"},
		{"在 Google Chrome 中打开 谷歌官网", "windows", "https://www.google.com", "chrome.exe"},
		{"帮我打开google的网站", "darwin", "https://www.google.com", ""},
		{"打开 B站网站", "linux", "https://www.bilibili.com", ""},
	}
	for _, tc := range cases {
		act, _, ok := MatchDesktopMicroCommand(tc.goal, tc.goos)
		if !ok {
			t.Fatalf("expected match for %q (%s)", tc.goal, tc.goos)
		}
		if act.Kind != domain.ActionOpenURL || act.Text != tc.wantURL || act.App != tc.wantApp {
			t.Fatalf("goal %q (%s): got %+v, want open_url text=%q app=%q", tc.goal, tc.goos, act, tc.wantURL, tc.wantApp)
		}
	}

	rejects := []struct {
		goal string
		goos string
	}{
		{"帮我打开safari，然后打开google的网站并搜索天气", "darwin"},
		{"打开 Safari，然后打开 google.com 然后搜索 Go", "darwin"},
		{"open Safari and open google.com and search weather", "darwin"},
		{"open google.com in Safari and click login", "darwin"},
		{"不要用 Safari 打开 google.com", "darwin"},
		{"不用 Safari，打开 google.com", "darwin"},
		{"don't open google.com in Safari", "darwin"},
		{"open google.com without Safari", "darwin"},
		{"帮我打开safari，然后打开google的网站", "linux"},
		{"打开网站", "darwin"},
		{"打开我的网站", "darwin"},
		{"用 Terminal 打开 google.com", "darwin"},
		{"用 Safari 打开 file:///etc/passwd", "darwin"},
		{"open İ website in Firefox", "linux"},
	}
	for _, tc := range rejects {
		if act, _, ok := MatchDesktopMicroCommand(tc.goal, tc.goos); ok {
			t.Fatalf("goal %q (%s) MUST NOT match micro-command, got %+v", tc.goal, tc.goos, act)
		}
	}
}

func TestV0712MicroCommandMultiStepFallsThroughToPlanner(t *testing.T) {
	llmCalls := 0
	planner := funcPlanner{fn: func(_ context.Context, _ PlanRequest) (PlanDecision, error) {
		llmCalls++
		return PlanDecision{Done: true, Summary: "handled by planner"}, nil
	}}
	eng, err := NewEngine(Config{
		SessionID: "sess-v0712-multi",
		ShareMode: domain.ShareFollowActive,
		Observer:  &v078Obs{},
		Proposer:  &v078Proposer{},
		Planner:   planner,
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	res, err := eng.Run(context.Background(), "t-multi", "帮我打开safari，然后打开google的网站并搜索天气", 1)
	if err != nil || res.Status != RunCompleted {
		t.Fatalf("expected planner completion, got res=%+v err=%v", res, err)
	}
	if llmCalls != 1 {
		t.Fatalf("expected multi-step goal to reach planner (llmCalls=1), got %d", llmCalls)
	}
}

func TestV0712WireBrowserDecodingAndInlineRepair(t *testing.T) {
	bA, canonA, aliasA := v0712TestBrowserA()
	bB, _ := v0712TestBrowserB()

	// 1. "browser" alias decodes to Action.App.
	dec, err := ParsePlanJSON(`{"done":false,"summary":"open","action":{"kind":"open_url","text":"https://example.com","browser":"` + bA + `"}}`)
	if err != nil || dec.Action == nil || dec.Action.App != bA {
		t.Fatalf("expected browser alias decoded to %q, got dec=%+v err=%v", bA, dec, err)
	}

	// 2. Same browser family across app + browser is allowed.
	decSame, err := ParsePlanJSON(`{"done":false,"summary":"open","action":{"kind":"open_url","text":"https://example.com","app":"` + bA + `","browser":"` + aliasA + `"}}`)
	if err != nil || decSame.Action == nil || decSame.Action.App != bA {
		t.Fatalf("expected same browser family allowed, got dec=%+v err=%v", decSame, err)
	}

	// 3. Conflicting app vs browser fails closed with *SchemaValidationError.
	_, err = ParsePlanJSON(`{"done":false,"summary":"open","action":{"kind":"open_url","text":"https://example.com","app":"` + bA + `","browser":"` + bB + `"}}`)
	if !IsRecoverableSchemaError(err) {
		t.Fatalf("expected recoverable SchemaValidationError for conflicting browser fields, got %v", err)
	}

	// 4. Non-string browser/app field fails closed with *SchemaValidationError.
	for _, raw := range []string{
		`{"done":false,"summary":"open","action":{"kind":"open_url","text":"https://example.com","browser":123}}`,
		`{"done":false,"summary":"open","action":{"kind":"open_url","text":"https://example.com","app":{"name":"` + bA + `"}}}`,
		`{"done":false,"summary":"open","action":{"kind":"open_url","text":"https://example.com","app_name":true}}`,
		`{"done":false,"summary":"open","action":{"kind":"open_url","text":"https://example.com","application":["` + bA + `"]}}`,
	} {
		if _, err := ParsePlanJSON(raw); !IsRecoverableSchemaError(err) {
			t.Fatalf("expected recoverable SchemaValidationError for non-string browser in %s, got %v", raw, err)
		}
	}

	// 5. Stray "app" on non-open_url is ignored by Wire conversion.
	decClick, err := ParsePlanJSON(`{"done":false,"summary":"click","action":{"kind":"click","x":10,"y":20,"app":"` + bA + `"}}`)
	if err != nil || decClick.Action == nil || decClick.Action.App != "" {
		t.Fatalf("expected stray app ignored on click, got dec=%+v err=%v", decClick, err)
	}

	// 5b. drag with non-zero element_id is rejected by validatePlannedActionFields.
	err = validatePlannedActionFields(domain.Action{
		Kind:        domain.ActionDrag,
		TargetPoint: domain.Point{X: 10, Y: 20},
		EndPoint:    domain.Point{X: 30, Y: 40},
	}, 1, 0, 5)
	if !IsRecoverableSchemaError(err) || !strings.Contains(err.Error(), "drag does not accept element_id") {
		t.Fatalf("expected SchemaValidationError for drag with element_id, got %v", err)
	}

	// 6. Invalid non-browser app:"Terminal" on open_url triggers 2-turn zero-screenshot inline schema repair loop.
	var calls int
	var repairOmitted bool
	var repairHint string
	planner := funcPlanner{fn: func(_ context.Context, req PlanRequest) (PlanDecision, error) {
		calls++
		if calls == 1 {
			return PlanDecision{
				Action: &domain.Action{
					Kind: domain.ActionOpenURL,
					Text: "https://example.com",
					App:  "Terminal",
				},
			}, nil
		}
		if calls == 2 {
			repairOmitted = req.OmitScreenshot && len(req.Observation.EncodedJPEG) == 0
			repairHint = req.AdvisoryHint
			return PlanDecision{
				Action: &domain.Action{
					Kind: domain.ActionOpenURL,
					Text: "https://example.com",
					App:  bA,
				},
			}, nil
		}
		return PlanDecision{Done: true, Summary: "done"}, nil
	}}
	prop := &v078Proposer{}
	eng, err := NewEngine(Config{
		SessionID: "sess-v0712-repair",
		ShareMode: domain.ShareFollowActive,
		Observer:  &v078Obs{frames: [][]byte{{1, 2, 3}}},
		Proposer:  prop,
		Planner:   planner,
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	res, err := eng.Run(context.Background(), "t-repair", "check the window then navigate to example.com", 1)
	if err != nil || res.Status != RunCompleted {
		t.Fatalf("expected repaired completion, got res=%+v err=%v", res, err)
	}
	if calls != 3 || !repairOmitted || !strings.Contains(repairHint, `"app"`) {
		t.Fatalf("unexpected repair loop: calls=%d omitScreenshot=%v hint=%q", calls, repairOmitted, repairHint)
	}
	if len(prop.actions) != 1 || prop.actions[0].App != canonA {
		t.Fatalf("expected repaired open_url app=%q, got %+v", canonA, prop.actions)
	}
}

func TestV0712EngineBrowserInheritanceFocusSwitchNegationAndCheckpoint(t *testing.T) {
	bA, canonA, _ := v0712TestBrowserA()
	mkObs := func(wins ...domain.WindowIdentity) *winSeqObs {
		return &winSeqObs{wins: wins}
	}

	t.Run("two_turn_inherits_last_opened_browser", func(t *testing.T) {
		turn := 0
		planner := funcPlanner{fn: func(_ context.Context, _ PlanRequest) (PlanDecision, error) {
			turn++
			switch turn {
			case 1:
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionOpenApp, Text: bA}}, nil
			case 2:
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com"}}, nil
			default:
				return PlanDecision{Done: true, Summary: "ok"}, nil
			}
		}}
		prop := &v078Proposer{}
		eng, err := NewEngine(Config{
			SessionID: "sess-v0712-2t",
			ShareMode: domain.ShareFollowActive,
			Observer:  mkObs(v0712TestNonBrowserWindow()),
			Proposer:  prop,
			Planner:   planner,
		})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		res, err := eng.Run(context.Background(), "t-2t", "first launch browser then navigate to example", 1)
		if err != nil || res.Status != RunCompleted {
			t.Fatalf("expected completed, got res=%+v err=%v", res, err)
		}
		if len(prop.actions) != 2 || prop.actions[1].App != canonA {
			t.Fatalf("expected turn 2 open_url to inherit %q, got %+v", canonA, prop.actions)
		}
		if res.Checkpoint.LastOpenedBrowser != canonA {
			t.Fatalf("expected checkpoint LastOpenedBrowser=%q, got %q", canonA, res.Checkpoint.LastOpenedBrowser)
		}
	})

	t.Run("manual_focus_switch_defers_to_broker_1a", func(t *testing.T) {
		turn := 0
		planner := funcPlanner{fn: func(_ context.Context, _ PlanRequest) (PlanDecision, error) {
			turn++
			switch turn {
			case 1:
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionOpenApp, Text: bA}}, nil
			case 2:
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com"}}, nil
			default:
				return PlanDecision{Done: true, Summary: "ok"}, nil
			}
		}}
		prop := &v078Proposer{}
		eng, err := NewEngine(Config{
			SessionID: "sess-v0712-focus",
			ShareMode: domain.ShareFollowActive,
			Observer:  mkObs(v0712TestNonBrowserWindow(), v0712TestBrowserBWindow(), v0712TestBrowserBWindow()),
			Proposer:  prop,
			Planner:   planner,
		})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		res, err := eng.Run(context.Background(), "t-focus", "打开 example.com 页面", 1)
		if err != nil || res.Status != RunCompleted {
			t.Fatalf("expected completed, got res=%+v err=%v", res, err)
		}
		if len(prop.actions) != 2 || prop.actions[1].App != "" {
			t.Fatalf("expected turn 2 open_url to leave App empty for broker 1A foreground inheritance, got %+v", prop.actions)
		}
		if res.Checkpoint.LastOpenedBrowser != canonA {
			t.Fatalf("expected LastOpenedBrowser to remain %q, got %q", canonA, res.Checkpoint.LastOpenedBrowser)
		}
	})

	t.Run("negation_blocks_last_opened_browser_inheritance", func(t *testing.T) {
		planner := funcPlanner{fn: func(_ context.Context, req PlanRequest) (PlanDecision, error) {
			if req.StepSeq == 2 {
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com"}}, nil
			}
			return PlanDecision{Done: true, Summary: "ok"}, nil
		}}
		prop := &v078Proposer{}
		eng, err := NewEngine(Config{
			SessionID: "sess-v0712-neg",
			ShareMode: domain.ShareFollowActive,
			Observer:  mkObs(v0712TestNonBrowserWindow()),
			Proposer:  prop,
			Planner:   planner,
		})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		cp := CheckpointState{
			TaskID:            "t-neg",
			Prompt:            "不要用 " + bA + " 打开 example.com",
			NextSeq:           2,
			SafeToResume:      true,
			LastOpenedBrowser: canonA,
			Transcript: []StepTranscript{
				{Seq: 1, ActionID: "t-neg-s001", ActionKind: "open_app", Outcome: "verified", Verified: true},
			},
		}
		res, err := eng.ResumeFromCheckpoint(context.Background(), cp, 1)
		if err != nil || res.Status != RunCompleted {
			t.Fatalf("expected completed, got res=%+v err=%v", res, err)
		}
		if len(prop.actions) != 1 || prop.actions[0].App != "" || !prop.actions[0].DisableBrowserInheritance {
			t.Fatalf("expected negated prompt to block inheritance (App=\"\", DisableBrowserInheritance=true), got %+v", prop.actions)
		}
	})

	t.Run("foreground_browser_negation_omitted_app_disables_inheritance", func(t *testing.T) {
		_, canonA, _ := v0712TestBrowserA()
		fgA := domain.WindowIdentity{
			WindowID:             "win-browser-a",
			PID:                  101,
			ProcessStartUnixNano: 1001,
			AppID:                canonA,
			Title:                "Browser A",
			Integrity:            domain.IntegrityMedium,
			Bounds:               domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
		}
		turn := 0
		planner := funcPlanner{fn: func(_ context.Context, _ PlanRequest) (PlanDecision, error) {
			turn++
			if turn == 1 {
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com"}}, nil
			}
			return PlanDecision{Done: true, Summary: "ok"}, nil
		}}
		prop := &v078Proposer{}
		eng, err := NewEngine(Config{
			SessionID: "sess-v0712-fg-neg-omit",
			ShareMode: domain.ShareFollowActive,
			Observer:  mkObs(fgA),
			Proposer:  prop,
			Planner:   planner,
		})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		res, err := eng.Run(context.Background(), "t-fg-neg-omit", "不要用 "+bA+" 打开 https://example.com", 1)
		if err != nil || res.Status != RunCompleted {
			t.Fatalf("expected completed, got res=%+v err=%v", res, err)
		}
		if len(prop.actions) != 1 || prop.actions[0].App != "" || !prop.actions[0].DisableBrowserInheritance {
			t.Fatalf("expected omitted app under negation to set DisableBrowserInheritance=true and App=\"\", got %+v", prop.actions)
		}
	})

	t.Run("foreground_browser_negation_explicit_app_cleared_and_disables_inheritance", func(t *testing.T) {
		_, canonA, _ := v0712TestBrowserA()
		fgA := domain.WindowIdentity{
			WindowID:             "win-browser-a",
			PID:                  101,
			ProcessStartUnixNano: 1001,
			AppID:                canonA,
			Title:                "Browser A",
			Integrity:            domain.IntegrityMedium,
			Bounds:               domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
		}
		turn := 0
		planner := funcPlanner{fn: func(_ context.Context, _ PlanRequest) (PlanDecision, error) {
			turn++
			if turn == 1 {
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com", App: bA}}, nil
			}
			return PlanDecision{Done: true, Summary: "ok"}, nil
		}}
		prop := &v078Proposer{}
		eng, err := NewEngine(Config{
			SessionID: "sess-v0712-fg-neg-exp",
			ShareMode: domain.ShareFollowActive,
			Observer:  mkObs(fgA),
			Proposer:  prop,
			Planner:   planner,
		})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		res, err := eng.Run(context.Background(), "t-fg-neg-exp", "不要用 "+bA+" 打开 https://example.com", 1)
		if err != nil || res.Status != RunCompleted {
			t.Fatalf("expected completed, got res=%+v err=%v", res, err)
		}
		if len(prop.actions) != 1 || prop.actions[0].App != "" || !prop.actions[0].DisableBrowserInheritance {
			t.Fatalf("expected explicit negated app cleared and DisableBrowserInheritance=true, got %+v", prop.actions)
		}
	})

	t.Run("negation_with_switch_override_replaces_negated_explicit_app", func(t *testing.T) {
		bB, canonB := v0712TestBrowserB()
		turn := 0
		planner := funcPlanner{fn: func(_ context.Context, _ PlanRequest) (PlanDecision, error) {
			turn++
			if turn == 1 {
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com", App: bA}}, nil
			}
			return PlanDecision{Done: true, Summary: "ok"}, nil
		}}
		prop := &v078Proposer{}
		eng, err := NewEngine(Config{
			SessionID: "sess-v0712-neg-switch",
			ShareMode: domain.ShareFollowActive,
			Observer:  mkObs(v0712TestNonBrowserWindow()),
			Proposer:  prop,
			Planner:   planner,
		})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		res, err := eng.Run(context.Background(), "t-neg-switch", "不要用 "+bA+"，改用 "+bB+" 打开 https://example.com", 1)
		if err != nil || res.Status != RunCompleted {
			t.Fatalf("expected completed, got res=%+v err=%v", res, err)
		}
		if len(prop.actions) != 1 || prop.actions[0].App != canonB || prop.actions[0].DisableBrowserInheritance {
			t.Fatalf("expected negated app overridden to %q with DisableBrowserInheritance=false, got %+v", canonB, prop.actions)
		}
	})

	t.Run("checkpoint_resume_and_tamper_rejection", func(t *testing.T) {
		badCP := CheckpointState{
			TaskID:            "t-bad",
			Prompt:            "open example.com",
			NextSeq:           2,
			SafeToResume:      true,
			LastOpenedBrowser: "cmd.exe",
		}
		if err := badCP.ValidateForResume(); err == nil {
			t.Fatal("expected ValidateForResume to reject tampered LastOpenedBrowser=cmd.exe")
		}

		goodCP := CheckpointState{
			TaskID:            "t-good",
			Prompt:            "navigate to example",
			NextSeq:           2,
			SafeToResume:      true,
			LastOpenedBrowser: canonA,
			Transcript: []StepTranscript{
				{Seq: 1, ActionID: "t-good-s001", ActionKind: "open_app", Outcome: "verified", Verified: true},
			},
		}
		if err := goodCP.ValidateForResume(); err != nil {
			t.Fatalf("expected valid checkpoint, got %v", err)
		}
		turn := 0
		planner := funcPlanner{fn: func(_ context.Context, _ PlanRequest) (PlanDecision, error) {
			turn++
			if turn == 1 {
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionOpenURL, Text: "https://example.com"}}, nil
			}
			return PlanDecision{Done: true, Summary: "ok"}, nil
		}}
		prop := &v078Proposer{}
		eng, err := NewEngine(Config{
			SessionID: "sess-v0712-res",
			ShareMode: domain.ShareFollowActive,
			Observer:  mkObs(v0712TestNonBrowserWindow()),
			Proposer:  prop,
			Planner:   planner,
		})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		res, err := eng.ResumeFromCheckpoint(context.Background(), goodCP, 1)
		if err != nil || res.Status != RunCompleted {
			t.Fatalf("expected resumed completion, got res=%+v err=%v", res, err)
		}
		if len(prop.actions) != 1 || prop.actions[0].App != canonA {
			t.Fatalf("expected resumed open_url to inherit %q, got %+v", canonA, prop.actions)
		}
	})
}

func makeNoisyJPEG(t *testing.T, w, h, quality int) []byte {
	t.Helper()
	rng := rand.New(rand.NewSource(42))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(rng.Intn(256)),
				G: uint8(rng.Intn(256)),
				B: uint8(rng.Intn(256)),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestV0712ShrinkJPEGFor413(t *testing.T) {
	// High-entropy image at Q95 shrinks dramatically at Q32 with exact original dimensions.
	orig := makeNoisyJPEG(t, 200, 150, 95)
	shrunk, ok := shrinkJPEGFor413SameDim(orig)
	if !ok || len(shrunk) >= len(orig) {
		t.Fatalf("expected same-size Q32 shrink: ok=%v origLen=%d shrunkLen=%d", ok, len(orig), len(shrunk))
	}
	cfg1, err := jpeg.DecodeConfig(bytes.NewReader(shrunk))
	if err != nil || cfg1.Width != 200 || cfg1.Height != 150 {
		t.Fatalf("expected preserved dims 200x150, got %dx%d err=%v", cfg1.Width, cfg1.Height, err)
	}

	// Low-quality image at Q40 already compressed -> Q32 won't reach <= 65%, triggering
	// 4x4 block-average + Q20 STILL at exact original 200x150 dimensions.
	q40 := makeNoisyJPEG(t, 200, 150, 40)
	smoothed, sok := shrinkJPEGFor413SameDim(q40)
	if !sok || len(smoothed) >= len(q40) {
		t.Fatalf("expected same-dim 4x4 block-average Q20 fallback: ok=%v origLen=%d smoothedLen=%d", sok, len(q40), len(smoothed))
	}
	cfg2, err := jpeg.DecodeConfig(bytes.NewReader(smoothed))
	if err != nil || cfg2.Width != 200 || cfg2.Height != 150 {
		t.Fatalf("expected preserved dims 200x150 after block-average, got %dx%d err=%v", cfg2.Width, cfg2.Height, err)
	}

	// Verify direct RGBA and NRGBA branches in blockAverage4x4 preserve bounds.
	rgba := image.NewRGBA(image.Rect(0, 0, 10, 7))
	rgba.SetRGBA(1, 1, color.RGBA{R: 200, G: 100, B: 50, A: 255})
	outRGBA := blockAverage4x4(rgba)
	if outRGBA.Bounds() != rgba.Bounds() {
		t.Fatalf("RGBA bounds changed: %v != %v", outRGBA.Bounds(), rgba.Bounds())
	}
	nrgba := image.NewNRGBA(image.Rect(0, 0, 10, 7))
	nrgba.SetNRGBA(1, 1, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
	outNRGBA := blockAverage4x4(nrgba)
	if outNRGBA.Bounds() != nrgba.Bounds() {
		t.Fatalf("NRGBA bounds changed: %v != %v", outNRGBA.Bounds(), nrgba.Bounds())
	}
}

func TestV0712HTTP413RetryAndCoordScaleBack(t *testing.T) {
	orig := makeNoisyJPEG(t, 200, 150, 40)
	expectedShrunk, ok := shrinkJPEGFor413SameDim(orig)
	if !ok || len(expectedShrunk) >= len(orig) {
		t.Fatalf("fixture must trigger same-dim shrink: ok=%v origLen=%d shrunkLen=%d", ok, len(orig), len(expectedShrunk))
	}
	oversizedHTMLErr := []byte("<html><body>" + strings.Repeat("E", maxClassicResponseBytes+4096) + "</body></html>")

	t.Run("openai_compat_413_same_dim_and_400_preserves_shrunk_image", func(t *testing.T) {
		var attempts atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := attempts.Add(1)
			var payload struct {
				ServiceTier string `json:"service_tier"`
				Messages    []struct {
					Content any `json:"content"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&payload)
			var sentJPEG []byte
			if parts, ok := payload.Messages[1].Content.([]any); ok && len(parts) > 1 {
				imgObj, _ := parts[1].(map[string]any)
				urlObj, _ := imgObj["image_url"].(map[string]any)
				dataURL, _ := urlObj["url"].(string)
				b64 := strings.TrimPrefix(dataURL, "data:image/jpeg;base64,")
				sentJPEG, _ = base64.StdEncoding.DecodeString(b64)
			}
			switch n {
			case 1:
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				_, _ = w.Write(oversizedHTMLErr)
				return
			case 2:
				if len(sentJPEG) >= len(orig) {
					t.Errorf("413 retry JPEG was not shrunk: got %d >= %d", len(sentJPEG), len(orig))
				}
				cfg, err := jpeg.DecodeConfig(bytes.NewReader(sentJPEG))
				if err != nil || cfg.Width != 200 || cfg.Height != 150 {
					t.Errorf("413 retry JPEG dims changed: %dx%d err=%v", cfg.Width, cfg.Height, err)
				}
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"unsupported parameter: service_tier"}`))
				return
			default:
				if payload.ServiceTier != "" {
					t.Errorf("400 retry must omit service_tier, got %q", payload.ServiceTier)
				}
				if len(sentJPEG) >= len(orig) || !bytes.Equal(sentJPEG, expectedShrunk) {
					t.Errorf("400 retry must keep shrunk JPEG (got %d bytes, orig %d bytes, want %d bytes)", len(sentJPEG), len(orig), len(expectedShrunk))
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"{\"done\":false,\"summary\":\"drag\",\"action\":{\"kind\":\"drag\",\"x\":60,\"y\":45,\"end_x\":90,\"end_y\":60}}"}}]}`))
			}
		}))
		defer srv.Close()

		p, err := NewOpenAICompatPlanner(OpenAICompatConfig{
			Endpoint:    srv.URL + "/v1/chat/completions",
			Model:       "gpt-test-413-400-oa",
			SendImage:   true,
			ServiceTier: "priority",
			HTTPClient:  srv.Client(),
		})
		if err != nil {
			t.Fatalf("NewOpenAICompatPlanner: %v", err)
		}
		dec, err := p.Plan(context.Background(), PlanRequest{
			TaskID:      "t-413-oa",
			Prompt:      "drag",
			Observation: domain.ObservationSnapshot{EncodedJPEG: orig},
		})
		if err != nil {
			t.Fatalf("Plan failed: %v", err)
		}
		if attempts.Load() != 3 {
			t.Fatalf("expected 3 attempts (initial -> 413 shrunk -> 400 drop service_tier), got %d", attempts.Load())
		}
		if dec.Action.TargetPoint.X != 60 || dec.Action.TargetPoint.Y != 45 || dec.Action.EndPoint.X != 90 || dec.Action.EndPoint.Y != 60 {
			t.Fatalf("expected exact 1:1 unscaled coords, got %+v", dec.Action)
		}
	})

	t.Run("anthropic_compat_413_oversized_err_body_and_1to1_coords", func(t *testing.T) {
		var attempts atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if attempts.Add(1) == 1 {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				_, _ = w.Write(oversizedHTMLErr)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"content":[{"type":"tool_use","name":"desktop_action","input":{"kind":"click","x":50,"y":30,"summary":"click btn"}}]}`))
		}))
		defer srv.Close()

		p, err := NewAnthropicCompatPlanner(AnthropicCompatConfig{
			Endpoint:   srv.URL + "/v1/messages",
			Model:      "claude-test",
			SendImage:  true,
			HTTPClient: srv.Client(),
		})
		if err != nil {
			t.Fatalf("NewAnthropicCompatPlanner: %v", err)
		}
		dec, err := p.Plan(context.Background(), PlanRequest{
			TaskID:      "t-413-ant",
			Prompt:      "click",
			Observation: domain.ObservationSnapshot{EncodedJPEG: orig},
		})
		if err != nil {
			t.Fatalf("Plan failed: %v", err)
		}
		if attempts.Load() != 2 {
			t.Fatalf("expected 2 attempts, got %d", attempts.Load())
		}
		if dec.Action.TargetPoint.X != 50 || dec.Action.TargetPoint.Y != 30 {
			t.Fatalf("expected exact 1:1 anthropic coords, got %+v", dec.Action)
		}
	})

	t.Run("openai_responses_413_same_dim_and_400_preserves_shrunk_image", func(t *testing.T) {
		var attempts atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := attempts.Add(1)
			var payload struct {
				ServiceTier string `json:"service_tier"`
				Input       []struct {
					Content []struct {
						Type     string `json:"type"`
						ImageURL string `json:"image_url"`
					} `json:"content"`
				} `json:"input"`
			}
			_ = json.NewDecoder(r.Body).Decode(&payload)
			var sentJPEG []byte
			if len(payload.Input) > 0 && len(payload.Input[0].Content) > 1 {
				b64 := strings.TrimPrefix(payload.Input[0].Content[1].ImageURL, "data:image/jpeg;base64,")
				sentJPEG, _ = base64.StdEncoding.DecodeString(b64)
			}
			switch n {
			case 1:
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				_, _ = w.Write(oversizedHTMLErr)
			case 2:
				if !bytes.Equal(sentJPEG, expectedShrunk) {
					t.Errorf("responses 413 retry did not send shrunk JPEG")
				}
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"unsupported parameter: service_tier"}`))
			default:
				if payload.ServiceTier != "" {
					t.Errorf("responses 400 retry must omit service_tier, got %q", payload.ServiceTier)
				}
				if !bytes.Equal(sentJPEG, expectedShrunk) {
					t.Errorf("responses 400 retry reverted to oversized JPEG (got %d bytes, want %d bytes)", len(sentJPEG), len(expectedShrunk))
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"{\"done\":false,\"summary\":\"click\",\"action\":{\"kind\":\"click\",\"x\":77,\"y\":33}}"}]}]}`))
			}
		}))
		defer srv.Close()

		p, err := NewOpenAIResponsesPlanner(OpenAICompatConfig{
			Endpoint:    srv.URL + "/v1/responses",
			Model:       "gpt-resp-test-413-400",
			SendImage:   true,
			ServiceTier: "priority",
			HTTPClient:  srv.Client(),
		})
		if err != nil {
			t.Fatalf("NewOpenAIResponsesPlanner: %v", err)
		}
		dec, err := p.Plan(context.Background(), PlanRequest{
			TaskID:      "t-413-resp-chain",
			Prompt:      "click",
			Observation: domain.ObservationSnapshot{EncodedJPEG: orig},
		})
		if err != nil {
			t.Fatalf("Plan failed: %v", err)
		}
		if attempts.Load() != 3 {
			t.Fatalf("expected 3 attempts, got %d", attempts.Load())
		}
		if dec.Action.TargetPoint.X != 77 || dec.Action.TargetPoint.Y != 33 {
			t.Fatalf("expected exact 1:1 coords, got %+v", dec.Action)
		}
	})

	t.Run("openai_responses_413_capped_at_one_retry", func(t *testing.T) {
		var attempts atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			attempts.Add(1)
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		}))
		defer srv.Close()

		p, err := NewOpenAIResponsesPlanner(OpenAICompatConfig{
			Endpoint:   srv.URL + "/v1/responses",
			Model:      "gpt-resp-test",
			SendImage:  true,
			HTTPClient: srv.Client(),
		})
		if err != nil {
			t.Fatalf("NewOpenAIResponsesPlanner: %v", err)
		}
		_, err = p.Plan(context.Background(), PlanRequest{
			TaskID:      "t-413-resp",
			Prompt:      "click",
			Observation: domain.ObservationSnapshot{EncodedJPEG: orig},
		})
		if err == nil {
			t.Fatal("expected error after persistent 413")
		}
		if attempts.Load() != 2 {
			t.Fatalf("expected exactly 2 attempts (at most 1 retry), got %d", attempts.Load())
		}
	})
}
