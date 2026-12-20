package mock

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
)

func buildMockPolicy(t *testing.T) config.SessionPolicy {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderMock
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-mock-1",
		Epoch:           1,
		PinnedDisplayID: tutor.SandboxFlyerDisplayID,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy failed: %v", err)
	}
	return pol
}

func TestMockProviderDefaultFlyerScriptAndUsage(t *testing.T) {
	pol := buildMockPolicy(t)
	p := NewProvider(Options{})
	defer func() { _ = p.Close() }()

	if err := p.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	obs, err := tutor.BuildFlyerSyntheticObservation(tutor.FlyerObservationOptions{
		SessionID:       pol.SessionID(),
		Epoch:           1,
		DisplayRevision: 1,
		TargetRevision:  1,
	})
	if err != nil {
		t.Fatalf("BuildFlyerSyntheticObservation failed: %v", err)
	}

	if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID:   pol.SessionID(),
		Epoch:       1,
		TurnID:      "turn-1",
		Text:        "Mark flyer mistakes",
		Observation: &obs,
	}); err != nil {
		t.Fatalf("SubmitTurn failed: %v", err)
	}

	var gotReady, gotDone, gotAudioDone, gotUsage, gotComplete bool
	var spaces []dsl.CoordSpace
	var audioChunks int
	deadline := time.After(3 * time.Second)
	for !gotComplete {
		select {
		case <-deadline:
			t.Fatal("timed out waiting for mock turn completion")
		case ev, ok := <-p.Events():
			if !ok {
				t.Fatal("events channel closed early")
			}
			switch ev.Kind {
			case realtime.EventSessionReady:
				gotReady = true
			case realtime.EventTranscriptDone:
				gotDone = true
			case realtime.EventAnnotationBatch:
				spaces = append(spaces, ev.AnnotationEnv.Space)
			case realtime.EventAudioDelta:
				if len(ev.AudioPCM16) > 0 {
					audioChunks++
				}
			case realtime.EventAudioDone:
				gotAudioDone = true
			case realtime.EventUsage:
				if ev.Usage != nil && ev.Usage.ResponseID == "mock-resp-turn-1" {
					gotUsage = true
				}
			case realtime.EventTurnComplete:
				gotComplete = true
			}
		}
	}

	if !gotReady || !gotDone || !gotAudioDone || !gotUsage {
		t.Fatalf("missing expected lifecycle events: ready=%v done=%v audioDone=%v usage=%v", gotReady, gotDone, gotAudioDone, gotUsage)
	}
	if audioChunks != 3 {
		t.Fatalf("expected 3 audio chunks, got %d", audioChunks)
	}
	if len(spaces) != 2 || spaces[0] != dsl.SpaceFramePx || spaces[1] != dsl.SpaceTileNorm {
		t.Fatalf("expected both SpaceFramePx and SpaceTileNorm batches, got %+v", spaces)
	}
}

func TestMockProviderCancelTurnPersistsRevokedEpochAndCloseIsRaceFree(t *testing.T) {
	pol := buildMockPolicy(t)
	p := NewProvider(Options{ChunkDelay: 40 * time.Millisecond})

	if err := p.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	<-p.Events()

	if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: pol.SessionID(),
		Epoch:     1,
		TurnID:    "turn-slow",
		Text:      "Slow reply",
	}); err != nil {
		t.Fatalf("SubmitTurn failed: %v", err)
	}

	ev := <-p.Events()
	if ev.Kind != realtime.EventTranscriptDelta {
		t.Fatalf("expected transcript delta, got %s", ev.Kind)
	}
	if err := p.CancelTurn(context.Background(), 1, 2); err != nil {
		t.Fatalf("CancelTurn failed: %v", err)
	}

	// Persisted revocation MUST reject late SubmitTurn for revoked epoch 1 (Codex P0-02).
	if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: pol.SessionID(),
		Epoch:     1,
		TurnID:    "turn-revoked",
		Text:      "Must fail",
	}); !errors.Is(err, ErrEpochRevoked) {
		t.Fatalf("expected ErrEpochRevoked for late epoch-1 SubmitTurn, got %v", err)
	}

	if err := p.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	for rem := range p.Events() {
		if rem.Kind == realtime.EventTurnComplete {
			t.Fatal("cancelled turn unexpectedly emitted EventTurnComplete")
		}
	}
}

// Regression for Codex P1-06: concurrent Connect() and Close() must NEVER panic with send on closed channel.
func TestMockProviderConcurrentConnectAndCloseNeverPanics(t *testing.T) {
	pol := buildMockPolicy(t)
	for i := 0; i < 64; i++ {
		p := NewProvider(Options{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_ = p.Connect(context.Background(), pol)
		}()
		go func() {
			defer wg.Done()
			_ = p.Close()
		}()
		wg.Wait()
	}
}

func TestMockProviderAllEightLocalesAndThreeSandboxes(t *testing.T) {
	locales := []string{"zh", "zh-TW", "en", "ja", "ko", "de", "es", "fr"}
	sandboxes := []struct {
		id        string
		displayID string
		labelID0  string
		labelID2  string
	}{
		{
			id:        tutor.SandboxFlyerAnnotateID,
			displayID: tutor.SandboxFlyerDisplayID,
			labelID0:  "flyer-date-label",
			labelID2:  "flyer-rsvp-note",
		},
		{
			id:        tutor.SandboxGuideFinderID,
			displayID: tutor.SandboxGuideFinderDisplayID,
			labelID0:  tutor.SandboxGuideFinderID + "-target1-label",
			labelID2:  tutor.SandboxGuideFinderID + "-target3-note",
		},
		{
			id:        tutor.SandboxMockFormID,
			displayID: tutor.SandboxMockFormDisplayID,
			labelID0:  tutor.SandboxMockFormID + "-target1-label",
			labelID2:  tutor.SandboxMockFormID + "-target3-note",
		},
	}

	englishLeakTokens := []string{
		"Found 3 flyer mistakes",
		"Located 3 audio desk controls",
		"Found 3 expense form issues",
		"Invalid date (Feb 30)",
		"Reversed time (14:00 - 13:00)",
		"Broken RSVP URL",
		"Input Gain Trim",
		"Noise Gate Threshold",
		"Export Master (",
		"Invalid currency code",
		"Negative total amount",
		"Missing receipt attachment",
	}

	for _, loc := range locales {
		for _, sb := range sandboxes {
			t.Run(loc+"/"+sb.id, func(t *testing.T) {
				cfg := config.DefaultConfig()
				cfg.Provider.Active = config.ProviderMock
				pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
					Config:          cfg,
					SessionID:       "sess-i18n-" + loc + "-" + sb.id,
					Epoch:           1,
					PinnedDisplayID: sb.displayID,
				})
				if err != nil {
					t.Fatalf("BuildSessionPolicy: %v", err)
				}
				p := NewProvider(Options{Language: loc})
				defer func() { _ = p.Close() }()
				if err := p.Connect(context.Background(), pol); err != nil {
					t.Fatalf("Connect: %v", err)
				}
				obs, err := tutor.BuildSandboxObservation(sb.id, tutor.FlyerObservationOptions{
					SessionID:       pol.SessionID(),
					Epoch:           1,
					DisplayRevision: 1,
					TargetRevision:  1,
				})
				if err != nil {
					t.Fatalf("BuildSandboxObservation: %v", err)
				}
				if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
					SessionID:   pol.SessionID(),
					Epoch:       1,
					TurnID:      "turn-i18n",
					Text:        "check",
					Observation: &obs,
				}); err != nil {
					t.Fatalf("SubmitTurn: %v", err)
				}

				var transcript string
				labelsByID := make(map[string]string)
				done := false
				deadline := time.After(3 * time.Second)
				for !done {
					select {
					case <-deadline:
						t.Fatal("timed out")
					case ev := <-p.Events():
						switch ev.Kind {
						case realtime.EventTranscriptDone:
							transcript = ev.Text
						case realtime.EventAnnotationBatch:
							for _, cmd := range ev.Annotations {
								if cmd.Op == dsl.AnnotLabel || cmd.Op == dsl.AnnotPlatter {
									labelsByID[cmd.ID] = cmd.Text
								}
							}
						case realtime.EventTurnComplete:
							done = true
						}
					}
				}
				if strings.TrimSpace(transcript) == "" {
					t.Fatal("empty transcript")
				}
				l0 := labelsByID[sb.labelID0]
				l2 := labelsByID[sb.labelID2]
				if strings.TrimSpace(l0) == "" || strings.TrimSpace(l2) == "" {
					t.Fatalf("missing canonical label IDs (%s, %s): got %+v", sb.labelID0, sb.labelID2, labelsByID)
				}
				if loc != "en" {
					combined := transcript + "\n" + l0 + "\n" + l2
					for _, leak := range englishLeakTokens {
						if strings.Contains(combined, leak) {
							t.Fatalf("locale %q sandbox %q leaked English phrase %q in: %s", loc, sb.id, leak, combined)
						}
					}
				}
				if loc == "zh" && sb.id == tutor.SandboxFlyerAnnotateID {
					want := "发现海报 3 处错误：1) 2月30日为无效日期，2) 时间 14:00 - 13:00 倒置，3) 链接 htp:// 缺少一个 t。"
					if transcript != want {
						t.Fatalf("zh flyer transcript=%q, want %q", transcript, want)
					}
					if l0 != "无效日期（2 月 30 日）" || l2 != "错误链接协议（htp://）" {
						t.Fatalf("unexpected zh flyer labels: l0=%q l2=%q", l0, l2)
					}
				}
			})
		}
	}

	// Verify policy.ResponseLanguage() fallback and in.Text inference when Options.Language is empty.
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderMock
	polJA, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:           cfg,
		SessionID:        "sess-pol-ja",
		Epoch:            1,
		PinnedDisplayID:  tutor.SandboxFlyerDisplayID,
		ResponseLanguage: "ja",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy ja: %v", err)
	}
	pJA := NewProvider(Options{})
	defer func() { _ = pJA.Close() }()
	if err := pJA.Connect(context.Background(), polJA); err != nil {
		t.Fatalf("Connect ja: %v", err)
	}
	if err := pJA.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: polJA.SessionID(),
		Epoch:     1,
		TurnID:    "t-ja",
		Text:      "check",
	}); err != nil {
		t.Fatalf("SubmitTurn ja: %v", err)
	}
	var jaTranscript string
	for ev := range func() <-chan realtime.Event { return pJA.Events() }() {
		if ev.Kind == realtime.EventTranscriptDone {
			jaTranscript = ev.Text
		}
		if ev.Kind == realtime.EventTurnComplete {
			break
		}
	}
	if !strings.Contains(jaTranscript, "ポスター") {
		t.Fatalf("expected Japanese transcript from policy.ResponseLanguage(), got %q", jaTranscript)
	}

	polZH := buildMockPolicy(t)
	pInfer := NewProvider(Options{})
	defer func() { _ = pInfer.Close() }()
	if err := pInfer.Connect(context.Background(), polZH); err != nil {
		t.Fatalf("Connect infer: %v", err)
	}
	if err := pInfer.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: polZH.SessionID(),
		Epoch:     1,
		TurnID:    "t-infer",
		Text:      "请帮我检查这张海报",
	}); err != nil {
		t.Fatalf("SubmitTurn infer: %v", err)
	}
	var zhTranscript string
	for ev := range pInfer.Events() {
		if ev.Kind == realtime.EventTranscriptDone {
			zhTranscript = ev.Text
		}
		if ev.Kind == realtime.EventTurnComplete {
			break
		}
	}
	if !strings.Contains(zhTranscript, "发现海报 3 处错误") {
		t.Fatalf("expected inferred zh transcript from in.Text, got %q", zhTranscript)
	}
}
