package config

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/web-casa/divemakeup/internal/buildflags"
)

func TestExecutionConfigDefaultsAndChannelBehavior(t *testing.T) {
	cfg := DefaultConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("DefaultConfig().Validate() failed: %v", err)
	}

	if buildflags.DisableControlledExecution {
		if cfg.Execution.StartupMode != ExecutionModeReadOnly {
			t.Fatalf("MAS default StartupMode = %q, want %q", cfg.Execution.StartupMode, ExecutionModeReadOnly)
		}
		if cfg.Execution.ApprovalTier != ApprovalPolicyStandard {
			t.Fatalf("MAS default ApprovalTier = %q, want %q", cfg.Execution.ApprovalTier, ApprovalPolicyStandard)
		}
		for _, mode := range []ExecutionStartupMode{"", ExecutionModeAuto, ExecutionModeApproval, ExecutionModeReadOnly, " AUTO ", "invalid"} {
			e := ExecutionConfig{StartupMode: mode}
			if got := e.EffectiveStartupMode(); got != ExecutionModeReadOnly {
				t.Fatalf("MAS EffectiveStartupMode(%q) = %q, want %q", mode, got, ExecutionModeReadOnly)
			}
		}
		for _, tier := range []ApprovalPolicyTier{"", ApprovalPolicyRelaxedSafe, ApprovalPolicyStandard, ApprovalPolicyStrict, "never", "invalid"} {
			e := ExecutionConfig{ApprovalTier: tier}
			if got := e.EffectiveApprovalTier(); got != ApprovalPolicyStandard {
				t.Fatalf("MAS EffectiveApprovalTier(%q) = %q, want %q", tier, got, ApprovalPolicyStandard)
			}
		}
		return
	}

	if cfg.Execution.StartupMode != ExecutionModeAuto {
		t.Fatalf("Direct default StartupMode = %q, want %q", cfg.Execution.StartupMode, ExecutionModeAuto)
	}
	if cfg.Execution.ApprovalTier != ApprovalPolicyRelaxedSafe {
		t.Fatalf("Direct default ApprovalTier = %q, want %q", cfg.Execution.ApprovalTier, ApprovalPolicyRelaxedSafe)
	}
	if got := (ExecutionConfig{}).EffectiveStartupMode(); got != ExecutionModeAuto {
		t.Fatalf("empty EffectiveStartupMode() = %q, want %q", got, ExecutionModeAuto)
	}
	if got := (ExecutionConfig{}).EffectiveApprovalTier(); got != ApprovalPolicyRelaxedSafe {
		t.Fatalf("empty EffectiveApprovalTier() = %q, want %q", got, ApprovalPolicyRelaxedSafe)
	}
	if got := (ExecutionConfig{StartupMode: ExecutionModeApproval}).EffectiveApprovalTier(); got != ApprovalPolicyStandard {
		t.Fatalf("approval mode default EffectiveApprovalTier() = %q, want %q", got, ApprovalPolicyStandard)
	}
	for _, tc := range []struct {
		cfg      ExecutionConfig
		wantMode ExecutionStartupMode
		wantTier ApprovalPolicyTier
	}{
		{ExecutionConfig{StartupMode: " AUTO "}, ExecutionModeAuto, ApprovalPolicyRelaxedSafe},
		{ExecutionConfig{StartupMode: "APPROVAL"}, ExecutionModeApproval, ApprovalPolicyStandard},
		{ExecutionConfig{StartupMode: "readonly"}, ExecutionModeReadOnly, ApprovalPolicyRelaxedSafe},
		{ExecutionConfig{StartupMode: ExecutionModeApproval, ApprovalTier: " STRICT "}, ExecutionModeApproval, ApprovalPolicyStrict},
		{ExecutionConfig{StartupMode: ExecutionModeAuto, ApprovalTier: "standard"}, ExecutionModeAuto, ApprovalPolicyStandard},
		{ExecutionConfig{StartupMode: ExecutionModeApproval, ApprovalTier: "relaxed_safe"}, ExecutionModeApproval, ApprovalPolicyRelaxedSafe},
		{ExecutionConfig{StartupMode: ExecutionModeAuto, ApprovalTier: "full_auto"}, ExecutionModeAuto, ApprovalPolicyFullAuto},
		{ExecutionConfig{StartupMode: ExecutionModeAuto, ApprovalTier: " FULL_AUTO "}, ExecutionModeAuto, ApprovalPolicyFullAuto},
		{ExecutionConfig{StartupMode: "unknown_mode"}, ExecutionModeReadOnly, ApprovalPolicyRelaxedSafe},
		{ExecutionConfig{StartupMode: "turbo", ApprovalTier: "never"}, ExecutionModeReadOnly, ApprovalPolicyStandard},
		{ExecutionConfig{StartupMode: ExecutionModeAuto, ApprovalTier: "never"}, ExecutionModeAuto, ApprovalPolicyStandard},
		{ExecutionConfig{StartupMode: ExecutionModeAuto, ApprovalTier: "invalid"}, ExecutionModeAuto, ApprovalPolicyStandard},
	} {
		if got := tc.cfg.EffectiveStartupMode(); got != tc.wantMode {
			t.Fatalf("EffectiveStartupMode(%+v) = %q, want %q", tc.cfg, got, tc.wantMode)
		}
		if got := tc.cfg.EffectiveApprovalTier(); got != tc.wantTier {
			t.Fatalf("EffectiveApprovalTier(%+v) = %q, want %q", tc.cfg, got, tc.wantTier)
		}
	}
}

func TestExecutionConfigValidationAndMigration(t *testing.T) {
	for _, mode := range []ExecutionStartupMode{"", ExecutionModeAuto, ExecutionModeApproval, ExecutionModeReadOnly} {
		for _, tier := range []ApprovalPolicyTier{"", ApprovalPolicyFullAuto, ApprovalPolicyRelaxedSafe, ApprovalPolicyStandard, ApprovalPolicyStrict} {
			cfg := DefaultConfig()
			cfg.Execution = ExecutionConfig{StartupMode: mode, ApprovalTier: tier}
			if err := cfg.Validate(); err != nil {
				t.Fatalf("expected valid execution config (%q, %q), got %v", mode, tier, err)
			}
		}
	}

	for _, badMode := range []ExecutionStartupMode{"enabled", "on", "full", "turbo", "always"} {
		cfg := DefaultConfig()
		cfg.Execution.StartupMode = badMode
		if err := cfg.Validate(); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("expected ErrInvalidConfig for startup_mode %q, got %v", badMode, err)
		}
	}

	for _, badTier := range []ApprovalPolicyTier{"never", "bypass", "none", "off", "always", "auto"} {
		cfg := DefaultConfig()
		cfg.Execution.ApprovalTier = badTier
		if err := cfg.Validate(); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("expected ErrInvalidConfig for approval_tier %q, got %v", badTier, err)
		}
	}

	// v0.7.5 config JSON without an "execution" block migrates cleanly.
	migrated, err := ParseStrictJSON([]byte(`{"schema_version":1}`))
	if err != nil {
		t.Fatalf("ParseStrictJSON v0.7.5 migration failed: %v", err)
	}
	if buildflags.DisableControlledExecution {
		if migrated.Execution.EffectiveStartupMode() != ExecutionModeReadOnly {
			t.Fatalf("MAS migrated EffectiveStartupMode = %q, want %q", migrated.Execution.EffectiveStartupMode(), ExecutionModeReadOnly)
		}
	} else {
		if migrated.Execution.EffectiveStartupMode() != ExecutionModeAuto || migrated.Execution.EffectiveApprovalTier() != ApprovalPolicyRelaxedSafe {
			t.Fatalf("Direct migrated execution = %+v, want auto + relaxed_safe", migrated.Execution)
		}
	}

	// Omitted approval_tier with startup_mode:"approval" MUST resolve to standard (not relaxed_safe).
	approvalCfg, err := ParseStrictJSON([]byte(`{"schema_version":1,"execution":{"startup_mode":"approval"}}`))
	if err != nil {
		t.Fatalf("ParseStrictJSON approval without tier failed: %v", err)
	}
	if !buildflags.DisableControlledExecution {
		if approvalCfg.Execution.EffectiveStartupMode() != ExecutionModeApproval || approvalCfg.Execution.EffectiveApprovalTier() != ApprovalPolicyStandard {
			t.Fatalf("approval without tier resolved to mode=%q tier=%q, want approval+standard",
				approvalCfg.Execution.EffectiveStartupMode(), approvalCfg.Execution.EffectiveApprovalTier())
		}
	}

	// Forbidden "never" and unknown modes in JSON fail closed.
	if _, err := ParseStrictJSON([]byte(`{"schema_version":1,"execution":{"approval_tier":"never"}}`)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for JSON approval_tier=never, got %v", err)
	}
	if _, err := ParseStrictJSON([]byte(`{"schema_version":1,"execution":{"startup_mode":"invalid"}}`)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for JSON startup_mode=invalid, got %v", err)
	}

	// Round-trip persistence and Clone isolation.
	store, err := NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := DefaultConfig()
	cfg.Execution = ExecutionConfig{StartupMode: ExecutionModeApproval, ApprovalTier: ApprovalPolicyStrict}
	cloned := cfg.Clone()
	cloned.Execution.ApprovalTier = ApprovalPolicyRelaxedSafe
	if cfg.Execution.ApprovalTier != ApprovalPolicyStrict {
		t.Fatal("Clone did not preserve Execution value independence")
	}
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.RecoveredFromCorrupt {
		t.Fatalf("Load: res=%+v err=%v", loaded, err)
	}
	if loaded.Config.Execution != cfg.Execution {
		t.Fatalf("persisted Execution mismatch: got %+v want %+v", loaded.Config.Execution, cfg.Execution)
	}
}

func TestClassifyRemoteAIProviderID(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"://bad-url", ""},
		{"http://127.0.0.1:11434/v1", ""},
		{"http://localhost:8080/v1", ""},
		{"http://[::1]:1234/v1", ""},
		{"https://api.deepseek.com/v1", "deepseek"},
		{"https://deepseek.com/v1", "deepseek"},
		{"https://API.ANTHROPIC.COM./v1", "anthropic"},
		{"https://openrouter.ai/api/v1", "openrouter"},
		{"https://opencode.ai/inference/go/v1", "opencode"},
		{"https://api.opencode.ai./zen/go/v1", "opencode"},
		{"https://api.groq.com/openai/v1", "groq"},
		{"https://api.siliconflow.cn/v1", "siliconflow"},
		{"https://api.siliconflow.com/v1", "siliconflow"},
		{"https://api.openai.com/v1", "openai"},
		{"https://generativelanguage.googleapis.com/v1beta/openai", "gemini"},
		{"https://dashscope.aliyuncs.com/compatible-mode/v1", "qwen"},
		{"https://openspeech.bytedance.com/api/v3/realtime", "doubao"},
		{"https://ark.cn-beijing.volces.com/api/v3", "doubao"},
		{"https://console.volcengine.com/api", "doubao"},
		{"https://api.cloudflare.com/client/v4", "cloudflare"},
		{"https://llm.example.org/v1/chat/completions", "custom:llm.example.org"},
		{"https://LLM.EXAMPLE.ORG./v1", "custom:llm.example.org"},
		{"https://notdeepseek.com/v1", "custom:notdeepseek.com"},
	}
	for _, tc := range cases {
		if got := ClassifyRemoteAIProviderID(tc.raw); got != tc.want {
			t.Fatalf("ClassifyRemoteAIProviderID(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}
