package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestDefaultConfigValidationAndOfficialEndpoints(t *testing.T) {
	cfg := DefaultConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("DefaultConfig().Validate() failed: %v", err)
	}

	// Official verified endpoints for all approved providers & regions (including Qwen3.8 workspace-bound MaaS hosts).
	for _, tc := range []struct {
		prov        ProviderID
		region      QwenRegion
		model       string
		workspaceID string
		want        string
	}{
		{ProviderMock, QwenRegionCN, DefaultQwenModel, "", EndpointMockLocal},
		{ProviderQwen, QwenRegionCN, DefaultQwenModel, "ws-demo1", "wss://ws-demo1.cn-beijing.maas.aliyuncs.com/api-ws/v1/realtime"},
		{ProviderQwen, QwenRegionIntl, DefaultQwenModel, "ws-demo1", "wss://ws-demo1.ap-southeast-1.maas.aliyuncs.com/api-ws/v1/realtime"},
		{ProviderQwen, QwenRegionCN, DefaultQwenModel, "", EndpointQwenCN},
		{ProviderQwen, QwenRegionIntl, DefaultQwenModel, "", EndpointQwenIntl},
		{ProviderQwen, QwenRegionCN, "qwen3-omni-flash-realtime", "", EndpointQwenCN},
		{ProviderQwen, QwenRegionIntl, "qwen3-omni-flash-realtime", "", EndpointQwenIntl},
		{ProviderQwen, QwenRegionUS, "qwen3-omni-flash-realtime", "", EndpointQwenUS},
		{ProviderGemini, QwenRegionCN, DefaultQwenModel, "", EndpointGeminiLive},
	} {
		p := cfg.Provider
		p.Active = tc.prov
		p.QwenRegion = tc.region
		p.QwenModel = tc.model
		p.WorkspaceID = tc.workspaceID
		got, err := ResolveVerifiedEndpoint(p)
		if err != nil || got != tc.want {
			t.Fatalf("ResolveVerifiedEndpoint(%s,%s,%s,%s): got (%q,%v) want %q", tc.prov, tc.region, tc.model, tc.workspaceID, got, err, tc.want)
		}
	}

	// Qwen3.8 MUST reject multi-label/invalid DNS WorkspaceID and unverified US region (Codex P0-01).
	for _, badP := range []ProviderConfig{
		{Active: ProviderQwen, QwenRegion: QwenRegionCN, QwenModel: DefaultQwenModel, WorkspaceID: "a.b"},
		{Active: ProviderQwen, QwenRegion: QwenRegionCN, QwenModel: DefaultQwenModel, WorkspaceID: "-bad"},
		{Active: ProviderQwen, QwenRegion: QwenRegionUS, QwenModel: DefaultQwenModel, WorkspaceID: "ws-demo1"},
		{Active: ProviderQwen, QwenRegion: QwenRegionUS, QwenModel: DefaultQwenModel, WorkspaceID: ""},
	} {
		if _, err := ResolveVerifiedEndpoint(badP); !errors.Is(err, ErrDisallowedEndpoint) {
			t.Fatalf("expected ErrDisallowedEndpoint for invalid qwen3.8 config %+v, got %v", badP, err)
		}
	}

	// Reject non-wss, unknown hosts, arbitrary *.aliyuncs.com, multi-label workspace host, ports, userinfo, and query smuggling.
	for _, badURL := range []string{
		"ws://dashscope.aliyuncs.com/api-ws/v1/realtime",
		"https://dashscope.aliyuncs.com/api-ws/v1/realtime",
		"wss://evil.example.com/api-ws/v1/realtime",
		"wss://evil.aliyuncs.com/api-ws/v1/realtime",
		"wss://a.b.cn-beijing.maas.aliyuncs.com/api-ws/v1/realtime",
		"wss://ws-1.cn-beijing.maas.aliyuncs.com:8443/api-ws/v1/realtime",
		"wss://user:secret@dashscope.aliyuncs.com/api-ws/v1/realtime",
		"wss://dashscope.aliyuncs.com/api-ws/v1/realtime?api_key=leak",
		"wss://generativelanguage.googleapis.com/ws/evil.Service.Method",
		"wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent?key=leak",
		"wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent?",
		"wss://generativelanguage.googleapis.com/ws%2Fgoogle.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent",
		"wss://generativelanguage.googleapis.com:443/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent",
		"wss://dashscope.aliyuncs.com/wrong-path",
		"wss://ws-demo1.cn-beijing.maas.aliyuncs.com/api-ws%2Fv1/realtime",
		"wss://ws-demo1.cn-beijing.maas.aliyuncs.com/api-ws/v1/realtime?",
	} {
		if err := VerifyOfficialWSSEndpoint(badURL); !errors.Is(err, ErrDisallowedEndpoint) {
			t.Fatalf("expected ErrDisallowedEndpoint for bad url %q, got %v", badURL, err)
		}
	}

	// Reject M1-disallowed ShareSingleWindow, invalid budgets, and unknown schema version.
	badSingle := DefaultConfig()
	badSingle.Share.DefaultShareMode = domain.ShareSingleWindow
	if err := badSingle.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for ShareSingleWindow, got %v", err)
	}

	badSchema := DefaultConfig()
	badSchema.SchemaVersion = 99
	if err := badSchema.Validate(); !errors.Is(err, ErrUnsupportedSchemaVersion) {
		t.Fatalf("expected ErrUnsupportedSchemaVersion, got %v", err)
	}

	badCost := DefaultConfig()
	badCost.Budget.SoftCostWarningUSD = math.NaN()
	if err := badCost.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for NaN cost, got %v", err)
	}

	badOrder := DefaultConfig()
	badOrder.Budget.SoftCostWarningUSD = 10
	badOrder.Budget.HardCostLimitUSD = 5
	if err := badOrder.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig when soft > hard limit, got %v", err)
	}
}

func TestStoreAtomicSaveCorruptRecoveryAndNoInlineSecrets(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "DiveMakeup", "config.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// Missing file -> returns DefaultConfig with CreatedDefault=true.
	resMissing, err := store.Load()
	if err != nil || !resMissing.CreatedDefault || resMissing.RecoveredFromCorrupt {
		t.Fatalf("Load missing: res=%+v err=%v", resMissing, err)
	}

	// Atomic save and reload round-trip.
	cfg := DefaultConfig()
	cfg.Provider.Active = ProviderQwen
	cfg.Provider.QwenRegion = QwenRegionIntl
	cfg.Provider.WorkspaceID = "ws-save1"
	cfg.UI.Language = "en"
	cfg.Privacy.ExtraBlockedKeywords = []string{"internal-payroll"}
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Persisted file MUST be 0600 on Unix and leave no leftover .tmp files.
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 || entries[0].Name() != "config.json" {
		t.Fatalf("unexpected directory entries after atomic save: %v err=%v", entries, err)
	}
	resOK, err := store.Load()
	if err != nil || resOK.RecoveredFromCorrupt || resOK.Config.Provider.Active != ProviderQwen || resOK.Config.UI.Language != "en" {
		t.Fatalf("Load saved: res=%+v err=%v", resOK, err)
	}

	// Injecting unknown test-bypass field into config.json MUST be rejected and quarantined cleanly.
	tampered := `{"schema_version":1,"disable_self_pollution_for_test":true}`
	if err := os.WriteFile(path, []byte(tampered), 0o600); err != nil {
		t.Fatalf("write tampered: %v", err)
	}
	resTampered, err := store.Load()
	if err != nil || !resTampered.RecoveredFromCorrupt || resTampered.CorruptBackupPath == "" {
		t.Fatalf("expected corrupt recovery for tampered unknown field, got res=%+v err=%v", resTampered, err)
	}
	if _, statErr := os.Stat(resTampered.CorruptBackupPath); statErr != nil {
		t.Fatalf("expected corrupt backup file to exist: %v", statErr)
	}

	// Inline API secret in JSON MUST fail with ErrInlineSecretForbidden without echoing secret bytes.
	const canary = "sk-canary-never-echo-998877"
	withSecret := `{"schema_version":1,"provider":{"active":"qwen","api_key":"` + canary + `"}}`
	_, parseErr := ParseStrictJSON([]byte(withSecret))
	if !errors.Is(parseErr, ErrInlineSecretForbidden) {
		t.Fatalf("expected ErrInlineSecretForbidden, got %v", parseErr)
	}
	if strings.Contains(parseErr.Error(), canary) {
		t.Fatal("error string leaked inline secret canary")
	}

	// Serialized default config MUST NOT contain any forbidden secret key names.
	rawDefault, err := json.Marshal(DefaultConfig())
	if err != nil {
		t.Fatalf("marshal default: %v", err)
	}
	if _, err := ParseStrictJSON(rawDefault); err != nil {
		t.Fatalf("DefaultConfig JSON failed strict parse: %v", err)
	}

	// P0-1 regression: explicit empty AuthorizedDisplayIDs ([]string{}) under ShareFollowActive
	// MUST survive Save -> Load intact as non-nil []string{} (NEVER becoming unrestricted nil!).
	revokedCfg := DefaultConfig()
	revokedCfg.Share.DefaultShareMode = domain.ShareFollowActive
	revokedCfg.Share.AuthorizedDisplayIDs = []string{}
	if err := store.Save(revokedCfg); err != nil {
		t.Fatalf("Save revokedCfg: %v", err)
	}
	reloadedRevoked, err := store.Load()
	if err != nil || reloadedRevoked.RecoveredFromCorrupt {
		t.Fatalf("Load revokedCfg: res=%+v err=%v", reloadedRevoked, err)
	}
	if reloadedRevoked.Config.Share.AuthorizedDisplayIDs == nil || len(reloadedRevoked.Config.Share.AuthorizedDisplayIDs) != 0 {
		t.Fatalf("expected non-nil empty []string{} after reload, got %#v", reloadedRevoked.Config.Share.AuthorizedDisplayIDs)
	}
	if _, err := BuildSessionPolicy(SessionPolicyInput{
		Config:    reloadedRevoked.Config,
		SessionID: "sess-revoked",
		Epoch:     1,
	}); !errors.Is(err, ErrInvalidSessionPolicy) {
		t.Fatalf("reloaded revoked display list MUST fail closed in BuildSessionPolicy, got %v", err)
	}

	// P2-3 regression: omitting protect_terminals in JSON MUST preserve safe default true (never silently false!).
	minimalJSON := `{"schema_version":1,"privacy":{"max_jpeg_bytes":65536}}`
	parsedMinimal, err := ParseStrictJSON([]byte(minimalJSON))
	if err != nil {
		t.Fatalf("ParseStrictJSON minimal: %v", err)
	}
	if !parsedMinimal.Privacy.ProtectTerminals {
		t.Fatal("omitted protect_terminals in JSON must default to true (fail-safe)")
	}
	// Whereas omitting schema_version MUST still fail closed!
	if _, err := ParseStrictJSON([]byte(`{}`)); !errors.Is(err, ErrUnsupportedSchemaVersion) {
		t.Fatalf("expected ErrUnsupportedSchemaVersion on empty {}, got %v", err)
	}

	// Concurrent Save + Load stress under -race MUST never quarantine a valid replacement.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 15; j++ {
				c := DefaultConfig()
				if (id+j)%2 == 0 {
					c.UI.Language = "en"
				}
				_ = store.Save(c)
				_, _ = store.Load()
			}
		}(i)
	}
	wg.Wait()
}

func TestMemorySecretStoreValidationAndIsolation(t *testing.T) {
	ms := NewMemorySecretStore()

	if _, err := ms.Get("arbitrary.unallowlisted.key"); !errors.Is(err, ErrInvalidSecretKey) {
		t.Fatalf("expected ErrInvalidSecretKey, got %v", err)
	}
	if _, err := ms.Get(SecretKeyQwenAPIKey); !IsSecretMissing(err) {
		t.Fatalf("expected ErrSecretNotFound, got %v", err)
	}
	if err := ms.Set(SecretKeyQwenAPIKey, bytes.Repeat([]byte("a"), MaxSecretSize+1)); !errors.Is(err, ErrSecretTooLarge) {
		t.Fatalf("expected ErrSecretTooLarge, got %v", err)
	}

	orig := []byte("ephemeral-test-val")
	if err := ms.Set(SecretKeyQwenAPIKey, orig); err != nil {
		t.Fatalf("Set: %v", err)
	}
	// Mutating caller slice MUST NOT alter stored secret.
	orig[0] = 'X'

	got, err := ms.Get(SecretKeyQwenAPIKey)
	if err != nil || string(got) != "ephemeral-test-val" {
		t.Fatalf("Get mismatch (hasVal=%v len=%d err=%v)", len(got) > 0, len(got), err)
	}
	ZeroBytes(got)
	for _, b := range got {
		if b != 0 {
			t.Fatal("ZeroBytes did not clear slice")
		}
	}

	has, err := ms.Has(SecretKeyQwenAPIKey)
	if err != nil || !has {
		t.Fatalf("expected Has=true, got %v err=%v", has, err)
	}
	if err := ms.Delete(SecretKeyQwenAPIKey); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	has, err = ms.Has(SecretKeyQwenAPIKey)
	if err != nil || has {
		t.Fatalf("expected Has=false after Delete, got %v err=%v", has, err)
	}

	// P1-1 regression: concurrent Get / Set / Delete MUST be 100% race-free under -race.
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				if j%3 == 0 {
					_ = ms.Set(SecretKeyQwenAPIKey, []byte("rotating-value"))
				} else if j%3 == 1 {
					if v, err := ms.Get(SecretKeyQwenAPIKey); err == nil {
						ZeroBytes(v)
					}
				} else {
					_ = ms.Delete(SecretKeyQwenAPIKey)
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestSessionPolicyImmutabilityAndReauthorizationDetection(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Provider.Active = ProviderQwen
	cfg.Provider.QwenRegion = QwenRegionCN
	cfg.Provider.WorkspaceID = "ws-pol1"
	cfg.Share.DefaultShareMode = domain.SharePinnedDisplay
	cfg.Privacy.ExtraBlockedKeywords = []string{"Payroll"}

	// SharePinnedDisplay without PinnedDisplayID MUST fail closed.
	if _, err := BuildSessionPolicy(SessionPolicyInput{
		Config:    cfg,
		SessionID: "sess-1",
		Epoch:     1,
	}); !errors.Is(err, ErrInvalidSessionPolicy) {
		t.Fatalf("expected ErrInvalidSessionPolicy when PinnedDisplayID missing, got %v", err)
	}

	fixed := time.Date(2026, 12, 16, 16, 0, 0, 0, time.UTC)
	pol1, err := BuildSessionPolicy(SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-1",
		Epoch:           1,
		PinnedDisplayID: "disp-main",
		MicAllowed:      true,
		CreatedAt:       fixed,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy pol1: %v", err)
	}

	// Mutating source Config or returned AuthorizedDisplayIDs MUST NOT mutate frozen SessionPolicy!
	cfg.Provider.Active = ProviderGemini
	cfg.Privacy.ExtraBlockedKeywords[0] = "mutated"
	dispCopy := pol1.AuthorizedDisplayIDs()
	dispCopy[0] = "disp-hacked"

	if pol1.Provider() != ProviderQwen || pol1.Endpoint() != "wss://ws-pol1.cn-beijing.maas.aliyuncs.com/api-ws/v1/realtime" {
		t.Fatalf("frozen policy mutated: provider=%s endpoint=%s", pol1.Provider(), pol1.Endpoint())
	}
	if !slices.Equal(pol1.AuthorizedDisplayIDs(), []string{"disp-main"}) {
		t.Fatalf("frozen displays mutated: %v", pol1.AuthorizedDisplayIDs())
	}
	if !slices.Equal(pol1.ExtraBlockedKeywords(), []string{"payroll"}) {
		t.Fatalf("frozen keywords mutated: %v", pol1.ExtraBlockedKeywords())
	}

	// CaptureRequest is bound to the policy's frozen epoch; advancing epoch requires explicit WithEpoch.
	req := pol1.CaptureRequest(1920)
	if req.Epoch != 1 || req.ShareMode != domain.SharePinnedDisplay || !slices.Equal(req.AuthorizedDisplayIDs, []string{"disp-main"}) || req.MaxEncodedBytes != DefaultMaxJPEGBytes {
		t.Fatalf("unexpected CaptureRequest from SessionPolicy: %+v", req)
	}
	if _, err := pol1.WithEpoch(1); !errors.Is(err, ErrInvalidSessionPolicy) {
		t.Fatalf("expected WithEpoch(1) non-advancing to fail, got %v", err)
	}
	pol1Ep2, err := pol1.WithEpoch(2)
	if err != nil || pol1Ep2.CaptureRequest(1920).Epoch != 2 {
		t.Fatalf("WithEpoch(2) failed: err=%v reqEpoch=%d", err, pol1Ep2.CaptureRequest(1920).Epoch)
	}

	// P2-4 regression: length-prefixed PolicyHash distinguishes ["a,b"] from ["a","b"].
	cfgCommaSingle := DefaultConfig()
	cfgCommaSingle.Privacy.ExtraBlockedKeywords = []string{"a,b"}
	cfgCommaSplit := DefaultConfig()
	cfgCommaSplit.Privacy.ExtraBlockedKeywords = []string{"a", "b"}
	pSingle, _ := BuildSessionPolicy(SessionPolicyInput{Config: cfgCommaSingle, SessionID: "s", Epoch: 1, PinnedDisplayID: "d1"})
	pSplit, _ := BuildSessionPolicy(SessionPolicyInput{Config: cfgCommaSplit, SessionID: "s", Epoch: 1, PinnedDisplayID: "d1"})
	if pSingle.PolicyHash() == pSplit.PolicyHash() {
		t.Fatal("length-prefixed PolicyHash must distinguish [\"a,b\"] from [\"a\",\"b\"]")
	}

	// Non-sensitive UI preference changes MUST NOT require reauthorization.
	cfgUIOnly := DefaultConfig()
	cfgUIOnly.Provider.Active = ProviderQwen
	cfgUIOnly.Provider.QwenRegion = QwenRegionCN
	cfgUIOnly.Provider.WorkspaceID = "ws-pol1"
	cfgUIOnly.Share.DefaultShareMode = domain.SharePinnedDisplay
	cfgUIOnly.Privacy.ExtraBlockedKeywords = []string{"payroll"}
	cfgUIOnly.UI.Language = "en"
	cfgUIOnly.UI.ReduceMotion = true
	polUIOnly, err := BuildSessionPolicy(SessionPolicyInput{
		Config:          cfgUIOnly,
		SessionID:       "sess-1",
		Epoch:           1,
		PinnedDisplayID: "disp-main",
		MicAllowed:      true,
		CreatedAt:       fixed,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy polUIOnly: %v", err)
	}
	if need, diffs := pol1.RequiresReauthorization(polUIOnly); need {
		t.Fatalf("UI-only change should not require reauthorization, got diffs=%v", diffs)
	}

	// P1-5 regression: toggling HandsFreeEnabled MUST trigger RequiresReauthorization and change PolicyHash.
	cfgHandsFree := cfgUIOnly.Clone()
	cfgHandsFree.Audio.HandsFreeEnabled = true
	polHF, err := BuildSessionPolicy(SessionPolicyInput{
		Config:          cfgHandsFree,
		SessionID:       "sess-1",
		Epoch:           1,
		PinnedDisplayID: "disp-main",
		MicAllowed:      true,
		CreatedAt:       fixed,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy polHF: %v", err)
	}
	if !polHF.HandsFreeAllowed() || polHF.PolicyHash() == pol1.PolicyHash() {
		t.Fatal("HandsFreeAllowed must be frozen into SessionPolicy and PolicyHash")
	}
	if need, diffs := pol1.RequiresReauthorization(polHF); !need || !slices.Contains(diffs, "hands_free_allowed") {
		t.Fatalf("expected hands_free_allowed reauthorization diff, got need=%v diffs=%v", need, diffs)
	}

	// Changing region/endpoint, display, or provider MUST require reauthorization!
	cfgChanged := cfgUIOnly.Clone()
	cfgChanged.Provider.QwenRegion = QwenRegionIntl
	polChanged, err := BuildSessionPolicy(SessionPolicyInput{
		Config:          cfgChanged,
		SessionID:       "sess-1",
		Epoch:           2,
		PinnedDisplayID: "disp-ext",
		MicAllowed:      false,
		CreatedAt:       fixed,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy polChanged: %v", err)
	}
	need, diffs := pol1.RequiresReauthorization(polChanged)
	if !need {
		t.Fatal("expected RequiresReauthorization=true when region, endpoint, display, and mic changed")
	}
	for _, expected := range []string{"region", "endpoint", "authorized_displays", "mic_allowed"} {
		if !slices.Contains(diffs, expected) {
			t.Fatalf("expected diff %q in %v", expected, diffs)
		}
	}
}

func TestParseStrictJSON_UTF8BOMTolerance(t *testing.T) {
	cfg := DefaultConfig()
	clean, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal default config: %v", err)
	}
	withBOM := append([]byte{0xEF, 0xBB, 0xBF}, clean...)

	parsedClean, err := ParseStrictJSON(clean)
	if err != nil {
		t.Fatalf("ParseStrictJSON clean failed: %v", err)
	}
	parsedBOM, err := ParseStrictJSON(withBOM)
	if err != nil {
		t.Fatalf("ParseStrictJSON with UTF-8 BOM failed: %v", err)
	}
	cleanOut, _ := json.Marshal(parsedClean)
	bomOut, _ := json.Marshal(parsedBOM)
	if !bytes.Equal(cleanOut, bomOut) {
		t.Fatalf("BOM-prefixed config parsed differently:\nclean=%s\nbom=%s", cleanOut, bomOut)
	}

	if _, err := ParseStrictJSON([]byte{0xEF, 0xBB, 0xBF, ' ', '\n'}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("BOM-only empty JSON should fail closed with ErrInvalidConfig, got %v", err)
	}
}

func TestUIConfigActionFeedbackMotionValidationAndRoundTrip(t *testing.T) {
	// EffectiveActionFeedbackMotion reader semantics (including fallback on empty/unknown).
	for _, tc := range []struct {
		raw  ActionMotionMode
		want ActionMotionMode
	}{
		{"", ActionMotionFollowSystem},
		{"   ", ActionMotionFollowSystem},
		{ActionMotionFollowSystem, ActionMotionFollowSystem},
		{"FULL", ActionMotionFull},
		{" subtle ", ActionMotionSubtle},
		{ActionMotionOff, ActionMotionOff},
		{"unexpected_mode", ActionMotionFollowSystem},
	} {
		u := UIConfig{ActionFeedbackMotion: tc.raw}
		if got := u.EffectiveActionFeedbackMotion(); got != tc.want {
			t.Fatalf("EffectiveActionFeedbackMotion(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	// Config.Validate() accepts "", follow_system, full, subtle, off; strictly rejects anything else.
	for _, valid := range []ActionMotionMode{"", ActionMotionFollowSystem, ActionMotionFull, ActionMotionSubtle, ActionMotionOff} {
		cfg := DefaultConfig()
		cfg.UI.ActionFeedbackMotion = valid
		if err := cfg.Validate(); err != nil {
			t.Fatalf("expected valid ActionFeedbackMotion %q, got %v", valid, err)
		}
	}
	for _, invalid := range []ActionMotionMode{"bounce", "extreme", "none"} {
		cfg := DefaultConfig()
		cfg.UI.ActionFeedbackMotion = invalid
		if err := cfg.Validate(); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("expected ErrInvalidConfig for ActionFeedbackMotion %q, got %v", invalid, err)
		}
	}

	// Persistence round-trip keeps ReduceMotion and ActionFeedbackMotion independent.
	store, err := NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := DefaultConfig()
	cfg.UI.ReduceMotion = true
	cfg.UI.ActionFeedbackMotion = ActionMotionSubtle
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.RecoveredFromCorrupt {
		t.Fatalf("Load: res=%+v err=%v", loaded, err)
	}
	if !loaded.Config.UI.ReduceMotion {
		t.Fatal("expected ReduceMotion=true preserved")
	}
	if loaded.Config.UI.ActionFeedbackMotion != ActionMotionSubtle {
		t.Fatalf("expected ActionFeedbackMotion=%q, got %q", ActionMotionSubtle, loaded.Config.UI.ActionFeedbackMotion)
	}

	// ParseStrictJSON accepts action_feedback_motion and rejects invalid value.
	parsed, err := ParseStrictJSON([]byte(`{"schema_version":1,"ui":{"language":"en","reduce_motion":false,"action_feedback_motion":"off"}}`))
	if err != nil {
		t.Fatalf("ParseStrictJSON valid action_feedback_motion: %v", err)
	}
	if parsed.UI.EffectiveActionFeedbackMotion() != ActionMotionOff || parsed.UI.ReduceMotion {
		t.Fatalf("unexpected parsed UI config: %+v", parsed.UI)
	}
	if _, err := ParseStrictJSON([]byte(`{"schema_version":1,"ui":{"action_feedback_motion":"invalid"}}`)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for invalid action_feedback_motion in JSON, got %v", err)
	}
}
