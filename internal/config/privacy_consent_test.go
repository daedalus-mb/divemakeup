package config

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivacyConsentedAIProvidersPersistenceAndValidation(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Privacy.HasConsentedAIProvider("qwen") {
		t.Fatal("default config must not pre-consent any third-party AI provider")
	}

	if !cfg.Privacy.GrantAIProviderConsent("  Qwen  ") {
		t.Fatal("expected first GrantAIProviderConsent(qwen) to return true")
	}
	if cfg.Privacy.GrantAIProviderConsent("qwen") {
		t.Fatal("expected duplicate GrantAIProviderConsent(qwen) to return false")
	}
	if !cfg.Privacy.GrantAIProviderConsent("openai") {
		t.Fatal("expected GrantAIProviderConsent(openai) to return true")
	}
	if cfg.Privacy.GrantAIProviderConsent("bad id with spaces") {
		t.Fatal("invalid provider ID containing whitespace must be rejected")
	}
	if !cfg.Privacy.HasConsentedAIProvider("QWEN") || !cfg.Privacy.HasConsentedAIProvider("openai") {
		t.Fatalf("expected qwen and openai consented, got %v", cfg.Privacy.ConsentedAIProviders)
	}

	// Verify Clone deep-copies ConsentedAIProviders independently.
	cloned := cfg.Clone()
	cloned.Privacy.RevokeAllAIProviderConsent()
	if !cfg.Privacy.HasConsentedAIProvider("qwen") {
		t.Fatal("mutating Clone() must not alter original ConsentedAIProviders")
	}

	// Verify atomic Store Save + Load round-trip.
	store, err := NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loadedRes, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	loaded := loadedRes.Config
	if !loaded.Privacy.HasConsentedAIProvider("qwen") || !loaded.Privacy.HasConsentedAIProvider("openai") {
		t.Fatalf("expected persisted consents after reload, got %v", loaded.Privacy.ConsentedAIProviders)
	}

	// Verify RevokeAllAIProviderConsent clears all entries and persists cleanly.
	removed := loaded.Privacy.RevokeAllAIProviderConsent()
	if removed != 2 || len(loaded.Privacy.ConsentedAIProviders) != 0 {
		t.Fatalf("expected 2 consents revoked, got removed=%d remaining=%v", removed, loaded.Privacy.ConsentedAIProviders)
	}
	if err := store.Save(loaded); err != nil {
		t.Fatalf("Save after revoke: %v", err)
	}
	reloadedRes, err := store.Load()
	if err != nil {
		t.Fatalf("Load after revoke: %v", err)
	}
	reloaded := reloadedRes.Config
	if len(reloaded.Privacy.ConsentedAIProviders) != 0 {
		t.Fatalf("expected zero consents after revoke reload, got %v", reloaded.Privacy.ConsentedAIProviders)
	}

	// Verify Validate rejects malformed entries and oversize slices.
	bad := DefaultConfig()
	bad.Privacy.ConsentedAIProviders = []string{"has space"}
	if err := bad.Validate(); err == nil {
		t.Fatal("expected Validate to reject consented_ai_providers entry with whitespace")
	}
	tooMany := DefaultConfig()
	for i := 0; i < maxConsentedAIProviders+1; i++ {
		tooMany.Privacy.ConsentedAIProviders = append(tooMany.Privacy.ConsentedAIProviders, fmt.Sprintf("p%d", i))
	}
	if err := tooMany.Validate(); err == nil {
		t.Fatal("expected Validate to reject oversized consented_ai_providers slice")
	}
	tooLong := DefaultConfig()
	tooLong.Privacy.ConsentedAIProviders = []string{strings.Repeat("a", maxConsentedAIProviderIDLen+1)}
	if err := tooLong.Validate(); err == nil {
		t.Fatal("expected Validate to reject overlong consented_ai_provider entry")
	}
}
