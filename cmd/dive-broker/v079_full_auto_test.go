package main

import (
	"errors"
	"testing"

	"github.com/web-casa/divemakeup/internal/broker"
	"github.com/web-casa/divemakeup/internal/buildflags"
	"github.com/web-casa/divemakeup/internal/config"
)

func TestV079BrokerFullAutoTierAndSafetyModeHelpers(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want broker.ApprovalTier
	}{
		{"standard", broker.ApprovalTierStandard},
		{"strict", broker.ApprovalTierStrict},
		{"relaxed_safe", broker.ApprovalTierRelaxedSafe},
		{"full_auto", broker.ApprovalTierFullAuto},
	} {
		got, err := parseApprovalTierFlag(tc.raw)
		if err != nil || got != tc.want {
			t.Fatalf("parseApprovalTierFlag(%q) = (%q, %v), want (%q, nil)", tc.raw, got, err, tc.want)
		}
	}
	if _, err := parseApprovalTierFlag("never"); !errors.Is(err, broker.ErrInvalidApprovalTier) {
		t.Fatalf("expected ErrInvalidApprovalTier for 'never', got %v", err)
	}
	if !isPrivilegedApprovalTier(broker.ApprovalTierFullAuto) || !isPrivilegedApprovalTier(broker.ApprovalTierRelaxedSafe) || isPrivilegedApprovalTier(broker.ApprovalTierStandard) {
		t.Fatal("isPrivilegedApprovalTier classification mismatch")
	}
	if safetyModeFromTier(broker.ApprovalTierFullAuto) != "full_auto" ||
		safetyModeFromTier(broker.ApprovalTierRelaxedSafe) != "relaxed_safe" ||
		safetyModeFromTier(broker.ApprovalTierStandard) != "standard" {
		t.Fatal("safetyModeFromTier mismatch")
	}

	if buildflags.DisableControlledExecution {
		return
	}
	cfg := config.DefaultConfig()
	cfg.Execution = config.ExecutionConfig{StartupMode: config.ExecutionModeAuto, ApprovalTier: config.ApprovalPolicyFullAuto}
	if got := safetyModeFromConfig(cfg); got != "full_auto" {
		t.Fatalf("safetyModeFromConfig = %q, want full_auto", got)
	}
	if got := brokerTierFromConfig(cfg); got != broker.ApprovalTierFullAuto {
		t.Fatalf("brokerTierFromConfig = %q, want full_auto", got)
	}
	cfg.Execution.StartupMode = config.ExecutionModeReadOnly
	if got := safetyModeFromConfig(cfg); got != "read_only" {
		t.Fatalf("safetyModeFromConfig(readonly) = %q, want read_only", got)
	}
	if got := brokerTierFromConfig(cfg); got != broker.ApprovalTierStandard {
		t.Fatalf("brokerTierFromConfig(readonly) = %q, want standard", got)
	}
}
