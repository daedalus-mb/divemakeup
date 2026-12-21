package config

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/web-casa/divemakeup/internal/buildflags"
)

func TestV078FluidCursorConfigDefaultsAndGating(t *testing.T) {
	cfg := DefaultConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("DefaultConfig().Validate() failed: %v", err)
	}
	if cfg.UI.ExperimentalSystemFluidCursor {
		t.Fatal("ExperimentalSystemFluidCursor must default to false")
	}
	if got := cfg.UI.EffectiveSystemFluidCursorPreset(); got != "skydive" {
		t.Fatalf("default EffectiveSystemFluidCursorPreset() = %q, want %q", got, "skydive")
	}
	if cfg.UI.EffectiveExperimentalSystemFluidCursor("windows") {
		t.Fatal("default EffectiveExperimentalSystemFluidCursor(windows) must be false")
	}

	enabled := UIConfig{
		ExperimentalSystemFluidCursor: true,
		SystemFluidCursorPreset:       "obsidian",
	}
	for _, goos := range []string{"darwin", "linux", "", "freebsd", "WINDOWS"} {
		if enabled.EffectiveExperimentalSystemFluidCursor(goos) {
			t.Fatalf("EffectiveExperimentalSystemFluidCursor(%q) must be false", goos)
		}
	}

	wantWin := !buildflags.IsStoreBuild()
	if got := enabled.EffectiveExperimentalSystemFluidCursor("windows"); got != wantWin {
		t.Fatalf("EffectiveExperimentalSystemFluidCursor(windows) = %v, want %v (IsStoreBuild=%v)", got, wantWin, buildflags.IsStoreBuild())
	}

	for _, tc := range []struct {
		raw  string
		want string
	}{
		{"", "skydive"},
		{"skydive", "skydive"},
		{" MIST ", "mist"},
		{"Obsidian", "obsidian"},
		{"unknown", "skydive"},
	} {
		u := UIConfig{SystemFluidCursorPreset: tc.raw}
		if got := u.EffectiveSystemFluidCursorPreset(); got != tc.want {
			t.Fatalf("EffectiveSystemFluidCursorPreset(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestV078FluidCursorConfigValidationCloneAndRoundTrip(t *testing.T) {
	for _, preset := range []string{"", "skydive", "mist", "obsidian", " MIST ", "Obsidian"} {
		cfg := DefaultConfig()
		cfg.UI.SystemFluidCursorPreset = preset
		if err := cfg.Validate(); err != nil {
			t.Fatalf("expected valid preset %q, got %v", preset, err)
		}
	}
	for _, bad := range []string{"neon", "glass", "default", "invalid"} {
		cfg := DefaultConfig()
		cfg.UI.SystemFluidCursorPreset = bad
		if err := cfg.Validate(); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("expected ErrInvalidConfig for preset %q, got %v", bad, err)
		}
	}

	if _, err := ParseStrictJSON([]byte(`{"schema_version":1,"ui":{"language":"system","system_fluid_cursor_preset":"bogus"}}`)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for invalid JSON preset, got %v", err)
	}

	migrated, err := ParseStrictJSON([]byte(`{"schema_version":1}`))
	if err != nil {
		t.Fatalf("ParseStrictJSON migration failed: %v", err)
	}
	if migrated.UI.ExperimentalSystemFluidCursor {
		t.Fatalf("migrated UI cursor flag must default false, got %+v", migrated.UI)
	}
	if migrated.UI.EffectiveSystemFluidCursorPreset() != "skydive" {
		t.Fatalf("migrated preset = %q, want skydive", migrated.UI.EffectiveSystemFluidCursorPreset())
	}

	cfg := DefaultConfig()
	cfg.UI.ExperimentalSystemFluidCursor = true
	cfg.UI.SystemFluidCursorPreset = "mist"

	cloned := cfg.Clone()
	cloned.UI.ExperimentalSystemFluidCursor = false
	cloned.UI.SystemFluidCursorPreset = "obsidian"
	if !cfg.UI.ExperimentalSystemFluidCursor || cfg.UI.SystemFluidCursorPreset != "mist" {
		t.Fatal("Clone() did not preserve UIConfig fluid cursor field independence")
	}

	store, err := NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.RecoveredFromCorrupt {
		t.Fatalf("Load: res=%+v err=%v", loaded, err)
	}
	if loaded.Config.UI.ExperimentalSystemFluidCursor != cfg.UI.ExperimentalSystemFluidCursor ||
		loaded.Config.UI.SystemFluidCursorPreset != cfg.UI.SystemFluidCursorPreset {
		t.Fatalf("round-trip UI mismatch: got %+v want %+v", loaded.Config.UI, cfg.UI)
	}
}
