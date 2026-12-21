package tutor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

func TestV079TurnJudgeOpenCodeGoHeaderThinkingAndThinkStrip(t *testing.T) {
	var gotHdr string
	var gotThinking map[string]any
	var sawThinkKey bool
	ocSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHdr = r.Header.Get("x-opencode-session")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotThinking, _ = body["thinking"].(map[string]any)
		_, sawThinkKey = body["think"]
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"<think>analyzing pause</think>Note: {\"action\":\"commit_user_turn\",\"confidence\":0.95}"}}],"usage":{"prompt_tokens":30,"completion_tokens":12}}`))
	}))
	defer ocSrv.Close()

	cfg := config.DefaultConfig()
	cfg.Share.DefaultShareMode = domain.ShareDisabled
	cfg.Audio.EnableFastTurnJudge = true
	cfg.Audio.TurnJudgeEndpoint = ocSrv.URL + "/inference/go/v1"
	cfg.Audio.TurnJudgeModel = "deepseek-v4.1-flash"

	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		SessionID: "sess-v079-tj",
		Epoch:     1,
		Config:    cfg,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}
	judge, err := NewOpenAICompatTurnJudge(OpenAICompatTurnJudgeOptions{
		Policy:                  pol,
		SupportsDisableThinking: true,
		HTTPClient:              ocSrv.Client(),
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatTurnJudge: %v", err)
	}
	dec := judge.Evaluate(context.Background(), TurnContext{
		SessionID:         "sess-v079-tj",
		Epoch:             1,
		UtteranceSeq:      1,
		SnapshotVersion:   1,
		Moment:            MomentUserSpeaking,
		TranscriptCap:     realtime.UserTranscriptBatchFinal,
		TurnStyle:         config.TurnStyleTutorPatient,
		SilenceDurationMS: 550,
		UserText:          "well maybe we can",
	})
	if dec.Action != TurnCommitUserTurn || dec.Confidence != 0.95 {
		t.Fatalf("expected commit_user_turn 0.95, got %+v", dec)
	}
	if !strings.HasPrefix(gotHdr, "dive-") {
		t.Fatalf("expected x-opencode-session dive-..., got %q", gotHdr)
	}
	if gotThinking == nil || gotThinking["type"] != "disabled" || sawThinkKey {
		t.Fatalf("expected thinking={type:disabled} without think key, got thinking=%#v sawThink=%v", gotThinking, sawThinkKey)
	}

	// Non-OpenCode endpoint must NEVER receive x-opencode-session.
	var nonOCHdr string
	nonOCSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nonOCHdr = r.Header.Get("x-opencode-session")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"action\":\"commit_user_turn\",\"confidence\":0.9}"}}],"usage":{"prompt_tokens":20,"completion_tokens":8}}`))
	}))
	defer nonOCSrv.Close()
	cfg2 := config.DefaultConfig()
	cfg2.Share.DefaultShareMode = domain.ShareDisabled
	cfg2.Audio.EnableFastTurnJudge = true
	cfg2.Audio.TurnJudgeEndpoint = nonOCSrv.URL + "/v1"
	cfg2.Audio.TurnJudgeModel = "local-model"
	pol2, _ := config.BuildSessionPolicy(config.SessionPolicyInput{SessionID: "sess-tj-nonoc", Epoch: 1, Config: cfg2})
	judge2, _ := NewOpenAICompatTurnJudge(OpenAICompatTurnJudgeOptions{
		Policy:                  pol2,
		SupportsDisableThinking: false,
		HTTPClient:              nonOCSrv.Client(),
	})
	_ = judge2.Evaluate(context.Background(), TurnContext{
		SessionID:         "sess-tj-nonoc",
		Epoch:             1,
		UtteranceSeq:      1,
		SnapshotVersion:   1,
		Moment:            MomentUserSpeaking,
		TranscriptCap:     realtime.UserTranscriptBatchFinal,
		TurnStyle:         config.TurnStyleTutorPatient,
		SilenceDurationMS: 550,
		UserText:          "well maybe we can",
	})
	if nonOCHdr != "" {
		t.Fatalf("non-OpenCode TurnJudge must NOT send x-opencode-session, got %q", nonOCHdr)
	}

	// HTTP 422 compatibility retry drops thinking fields, and CheckRedirect=nil is hardened.
	var calls422 int
	redirTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("redirect target must never be reached (got %s)", r.URL.Path)
		w.WriteHeader(http.StatusOK)
	}))
	defer redirTarget.Close()
	srv422 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls422++
		if calls422 == 1 {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"error":"unsupported field"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"action\":\"commit_user_turn\",\"confidence\":0.91}"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`))
	}))
	defer srv422.Close()
	cfg422 := config.DefaultConfig()
	cfg422.Share.DefaultShareMode = domain.ShareDisabled
	cfg422.Audio.EnableFastTurnJudge = true
	cfg422.Audio.TurnJudgeEndpoint = srv422.URL + "/inference/go/v1"
	cfg422.Audio.TurnJudgeModel = "deepseek-v4.1-flash"
	pol422, _ := config.BuildSessionPolicy(config.SessionPolicyInput{SessionID: "sess-tj-422", Epoch: 1, Config: cfg422})
	providedClient := &http.Client{}
	judge422, err := NewOpenAICompatTurnJudge(OpenAICompatTurnJudgeOptions{
		Policy:                  pol422,
		SupportsDisableThinking: true,
		HTTPClient:              providedClient,
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatTurnJudge 422: %v", err)
	}
	if providedClient.CheckRedirect != nil {
		t.Fatal("must not mutate caller HTTPClient")
	}
	if judge422.client.CheckRedirect == nil {
		t.Fatal("expected shallow-copied HTTPClient to install non-redirecting CheckRedirect")
	}
	dec422 := judge422.Evaluate(context.Background(), TurnContext{
		SessionID:         "sess-tj-422",
		Epoch:             1,
		UtteranceSeq:      1,
		SnapshotVersion:   1,
		Moment:            MomentUserSpeaking,
		TranscriptCap:     realtime.UserTranscriptBatchFinal,
		TurnStyle:         config.TurnStyleTutorPatient,
		SilenceDurationMS: 550,
		UserText:          "well maybe we can",
	})
	if calls422 != 2 || dec422.Action != TurnCommitUserTurn || dec422.Confidence != 0.91 {
		t.Fatalf("expected 422 retry to succeed in 2 calls, got calls=%d dec=%+v", calls422, dec422)
	}
}
