package config

import (
	"path/filepath"
	"testing"
)

func TestV078MouseTakeoverModeDefaultsNormalizationAndRoundTrip(t *testing.T) {
	cfg := DefaultConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("DefaultConfig().Validate() failed: %v", err)
	}
	if cfg.UI.MouseTakeoverMode != MouseTakeoverCoexist {
		t.Fatalf("default UI.MouseTakeoverMode = %q, want %q", cfg.UI.MouseTakeoverMode, MouseTakeoverCoexist)
	}
	if got := cfg.UI.EffectiveMouseTakeoverMode(); got != MouseTakeoverCoexist {
		t.Fatalf("default EffectiveMouseTakeoverMode() = %q, want %q", got, MouseTakeoverCoexist)
	}

	for _, tc := range []struct {
		raw  string
		want string
	}{
		{"", MouseTakeoverCoexist},
		{"   ", MouseTakeoverCoexist},
		{"coexist", MouseTakeoverCoexist},
		{" COEXIST ", MouseTakeoverCoexist},
		{"unknown", MouseTakeoverCoexist},
		{"strict", MouseTakeoverStrict},
		{" STRICT ", MouseTakeoverStrict},
	} {
		if got := NormalizeMouseTakeoverMode(tc.raw); got != tc.want {
			t.Fatalf("NormalizeMouseTakeoverMode(%q) = %q, want %q", tc.raw, got, tc.want)
		}
		if got := (UIConfig{MouseTakeoverMode: tc.raw}).EffectiveMouseTakeoverMode(); got != tc.want {
			t.Fatalf("EffectiveMouseTakeoverMode(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	// ParseStrictJSON normalizes omitted or unrecognized mouse_takeover_mode to "coexist"
	// and preserves explicit "strict".
	for _, tc := range []struct {
		json string
		want string
	}{
		{`{"schema_version":1}`, MouseTakeoverCoexist},
		{`{"schema_version":1,"ui":{"mouse_takeover_mode":""}}`, MouseTakeoverCoexist},
		{`{"schema_version":1,"ui":{"mouse_takeover_mode":"weird_legacy"}}`, MouseTakeoverCoexist},
		{`{"schema_version":1,"ui":{"mouse_takeover_mode":"strict"}}`, MouseTakeoverStrict},
		{`{"schema_version":1,"ui":{"mouse_takeover_mode":" STRICT "}}`, MouseTakeoverStrict},
	} {
		parsed, err := ParseStrictJSON([]byte(tc.json))
		if err != nil {
			t.Fatalf("ParseStrictJSON(%s) unexpected error: %v", tc.json, err)
		}
		if parsed.UI.MouseTakeoverMode != tc.want {
			t.Fatalf("ParseStrictJSON(%s) MouseTakeoverMode = %q, want %q", tc.json, parsed.UI.MouseTakeoverMode, tc.want)
		}
	}

	// Save -> Load round-trip preserves explicit "strict".
	store, err := NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg.UI.MouseTakeoverMode = MouseTakeoverStrict
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.RecoveredFromCorrupt {
		t.Fatalf("Load: res=%+v err=%v", loaded, err)
	}
	if loaded.Config.UI.MouseTakeoverMode != MouseTakeoverStrict {
		t.Fatalf("loaded MouseTakeoverMode = %q, want %q", loaded.Config.UI.MouseTakeoverMode, MouseTakeoverStrict)
	}
}
