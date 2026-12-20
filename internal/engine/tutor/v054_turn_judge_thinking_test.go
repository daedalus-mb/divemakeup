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

func TestTurnJudgeMaxTokensHeadroomForReasoningModels(t *testing.T) {
	var lastMaxTokens atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if mt, ok := body["max_tokens"].(float64); ok {
			lastMaxTokens.Store(int64(mt))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"action\":\"commit_user_turn\",\"confidence\":0.9}"}}],"usage":{"prompt_tokens":24,"completion_tokens":12}}`))
	}))
	defer srv.Close()

	cfg := config.DefaultConfig()
	cfg.Share.DefaultShareMode = domain.ShareDisabled
	cfg.LocalLLM.RuntimeMode = config.LocalRuntimeOMLX
	cfg.LocalLLM.OMLXBaseURL = srv.URL + "/v1"
	cfg.Audio.EnableFastTurnJudge = true
	cfg.Audio.TurnJudgeEndpoint = srv.URL + "/v1"
	cfg.Audio.TurnJudgeModel = "deepseek-v4.1-flash"

	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		SessionID: "sess-tj-maxtok",
		Epoch:     1,
		Config:    cfg,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}

	tc := TurnContext{
		SessionID:         "sess-tj-maxtok",
		Epoch:             1,
		UtteranceSeq:      1,
		SnapshotVersion:   1,
		Moment:            MomentUserSpeaking,
		TranscriptCap:     realtime.UserTranscriptBatchFinal,
		TurnStyle:         config.TurnStyleTutorPatient,
		SilenceDurationMS: 550,
		UserText:          "how do I export this",
	}

	// Branch 1: disable-thinking NOT injected -> reasoning headroom 512.
	jNoInject, err := NewOpenAICompatTurnJudge(OpenAICompatTurnJudgeOptions{
		Policy:                  pol,
		LocalLLM:                cfg.LocalLLM,
		Secrets:                 v051SecretMap{config.SecretKeyLocalOMLXAPIKey: []byte("omlx-tok")},
		SupportsDisableThinking: false,
		HTTPClient:              srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatTurnJudge no-inject: %v", err)
	}
	if dec := jNoInject.Evaluate(context.Background(), tc); dec.Action != TurnCommitUserTurn {
		t.Fatalf("expected commit_user_turn (no-inject), got %+v", dec)
	}
	if got := lastMaxTokens.Load(); got != 512 {
		t.Fatalf("expected max_tokens=512 when disable-thinking not injected, got %d", got)
	}

	// Branch 2: disable-thinking injected -> tighter cap 128.
	jInject, err := NewOpenAICompatTurnJudge(OpenAICompatTurnJudgeOptions{
		Policy:                  pol,
		LocalLLM:                cfg.LocalLLM,
		Secrets:                 v051SecretMap{config.SecretKeyLocalOMLXAPIKey: []byte("omlx-tok")},
		SupportsDisableThinking: true,
		HTTPClient:              srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatTurnJudge inject: %v", err)
	}
	if dec := jInject.Evaluate(context.Background(), tc); dec.Action != TurnCommitUserTurn {
		t.Fatalf("expected commit_user_turn (inject), got %+v", dec)
	}
	if got := lastMaxTokens.Load(); got != 128 {
		t.Fatalf("expected max_tokens=128 when disable-thinking injected, got %d", got)
	}
}
