package tutor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

func TestV054TurnJudgeSendsChatTemplateKwargsForCustomOMLX(t *testing.T) {
	var sawCTK atomic.Bool
	var sawThink atomic.Bool
	var sawAuth atomic.Value

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth.Store(r.Header.Get("Authorization"))
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if ctk, ok := body["chat_template_kwargs"].(map[string]any); ok && ctk["enable_thinking"] == false {
			sawCTK.Store(true)
		}
		if _, exists := body["think"]; exists {
			sawThink.Store(true)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"action\":\"commit_user_turn\",\"confidence\":0.94}"}}],"usage":{"prompt_tokens":32,"completion_tokens":10}}`))
	}))
	defer srv.Close()

	cfg := config.DefaultConfig()
	cfg.Share.DefaultShareMode = domain.ShareDisabled
	cfg.LocalLLM.RuntimeMode = config.LocalRuntimeOMLX
	cfg.LocalLLM.OMLXBaseURL = srv.URL + "/v1"
	cfg.Audio.EnableFastTurnJudge = true
	cfg.Audio.TurnJudgeEndpoint = srv.URL + "/v1"
	cfg.Audio.TurnJudgeModel = "Qwen4-35B-A3B"

	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		SessionID: "sess-v054-tj",
		Epoch:     1,
		Config:    cfg,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}

	judge, err := NewOpenAICompatTurnJudge(OpenAICompatTurnJudgeOptions{
		Policy:                  pol,
		LocalLLM:                cfg.LocalLLM,
		Secrets:                 v051SecretMap{config.SecretKeyLocalOMLXAPIKey: []byte("omlx-tj-tok")},
		SupportsDisableThinking: true,
		HTTPClient:              srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatTurnJudge: %v", err)
	}

	dec := judge.Evaluate(context.Background(), TurnContext{
		SessionID:         "sess-v054-tj",
		Epoch:             1,
		UtteranceSeq:      1,
		SnapshotVersion:   1,
		Moment:            MomentUserSpeaking,
		TranscriptCap:     realtime.UserTranscriptBatchFinal,
		TurnStyle:         config.TurnStyleTutorPatient,
		SilenceDurationMS: 550,
		UserText:          "well maybe we can",
	})
	if dec.Action != TurnCommitUserTurn {
		t.Fatalf("expected TurnCommitUserTurn, got %+v", dec)
	}
	if !sawCTK.Load() {
		t.Fatal("expected TurnJudge oMLX request to include chat_template_kwargs.enable_thinking=false")
	}
	if sawThink.Load() {
		t.Fatal("TurnJudge oMLX request must not send Ollama-only think key")
	}
	if gotAuth, _ := sawAuth.Load().(string); gotAuth != "Bearer omlx-tj-tok" {
		t.Fatalf("expected isolated oMLX token header, got %q", gotAuth)
	}
}
