package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestV070PlatformRegistrySingleSourceOfTruth(t *testing.T) {
	// New secret slots must be allowlisted, tracked, host-bound, and labeled.
	newSlots := []SecretKey{
		SecretKeyBigModelAPIKey,
		SecretKeyModelScopeAPIKey,
		SecretKeyVercelGatewayAPIKey,
	}
	tracked := AllTrackedSecretKeys()
	hostBound := HostBoundSecretSlots()
	for _, k := range newSlots {
		if !k.Valid() {
			t.Errorf("new secret slot %q is not Valid()", k)
		}
		if !slices.Contains(tracked, k) {
			t.Errorf("new secret slot %q missing from AllTrackedSecretKeys()", k)
		}
		if !slices.Contains(hostBound, k) {
			t.Errorf("new secret slot %q missing from HostBoundSecretSlots()", k)
		}
		if label := TargetVendorLabelForSecretKey(k); label == "" {
			t.Errorf("new secret slot %q missing vendor label", k)
		}
	}
	// Resume handle must never be tracked as an API key slot.
	if slices.Contains(tracked, SecretKeyGeminiResumeHandle) {
		t.Fatal("SecretKeyGeminiResumeHandle must not appear in AllTrackedSecretKeys()")
	}
	// All tracked keys must be unique and valid.
	seen := make(map[SecretKey]bool, len(tracked))
	for _, k := range tracked {
		if !k.Valid() {
			t.Errorf("tracked key %q is not Valid()", k)
		}
		if seen[k] {
			t.Errorf("duplicate key %q in AllTrackedSecretKeys()", k)
		}
		seen[k] = true
		if TargetVendorLabelForSecretKey(k) == "" {
			t.Errorf("tracked key %q missing TargetVendorLabelForSecretKey()", k)
		}
	}
	if TargetVendorLabelForSecretKey(SecretKey("provider.unknown.api_key")) != "" {
		t.Fatal("unknown secret key should return empty vendor label")
	}

	// Catalog must contain all 10 platforms with honest capability flags.
	cat := PlatformCatalog()
	if len(cat) != 10 {
		t.Fatalf("expected 10 platforms in PlatformCatalog(), got %d", len(cat))
	}
	// Mutating returned catalog must not mutate global registry.
	cat[0].OfficialHosts[0] = "tampered.example"
	fresh, ok := LookupPlatform(PlatformBailian)
	if !ok || fresh.OfficialHosts[0] != "dashscope.aliyuncs.com" {
		t.Fatalf("PlatformCatalog mutation leaked into registry: %+v", fresh.OfficialHosts)
	}

	bailian, ok := LookupPlatform(PlatformBailian)
	if !ok || !bailian.SupportsRealtimeWS || bailian.SupportsSpeechStandalone || !bailian.DefaultForChinese {
		t.Fatalf("unexpected bailian spec: %+v", bailian)
	}
	gemini, ok := LookupPlatform(PlatformGemini)
	if !ok || !gemini.SupportsRealtimeWS || !gemini.FreeTierAvailable || !gemini.DefaultForGlobal {
		t.Fatalf("unexpected gemini spec: %+v", gemini)
	}
	openai, ok := LookupPlatform(PlatformOpenAI)
	if !ok || !openai.SupportsRealtimeWS || !openai.SupportsSpeechStandalone {
		t.Fatalf("unexpected openai spec: %+v", openai)
	}
	doubao, ok := LookupPlatform(PlatformDoubao)
	if !ok || !doubao.RequiresDualKey || doubao.PrimaryKey != SecretKeyDoubaoAPIKey || doubao.SecondaryKey != SecretKeyVolcArkAPIKey {
		t.Fatalf("unexpected doubao spec: %+v", doubao)
	}
	sf, ok := LookupPlatform(PlatformSiliconFlow)
	if !ok || sf.SupportsRealtimeWS || !sf.FreeTierAvailable {
		t.Fatalf("unexpected siliconflow spec: %+v", sf)
	}
	ds, ok := LookupPlatform(PlatformDeepSeek)
	if !ok || ds.SupportsRealtimeWS || ds.SupportsSpeechStandalone {
		t.Fatalf("unexpected deepseek spec: %+v", ds)
	}
	or, ok := LookupPlatform(PlatformOpenRouter)
	if !ok || or.SupportsRealtimeWS || !or.FreeTierAvailable {
		t.Fatalf("unexpected openrouter spec: %+v", or)
	}
	bm, ok := LookupPlatform(PlatformBigModel)
	if !ok || bm.SupportsRealtimeWS || bm.VideoFCWarning == "" {
		t.Fatalf("unexpected bigmodel spec: %+v", bm)
	}
	ms, ok := LookupPlatform(PlatformModelScope)
	if !ok || ms.SupportsRealtimeWS || !ms.FreeTierAvailable || !strings.Contains(strings.ToLower(ms.Caveat), "real-name") {
		t.Fatalf("unexpected modelscope spec: %+v", ms)
	}
	cg, ok := LookupPlatform(PlatformCustomGateway)
	if !ok || !cg.KeyOptional || cg.PrimaryKey != SecretKeyVercelGatewayAPIKey || cg.FallbackKey != SecretKeyCustomAPIKey {
		t.Fatalf("unexpected custom_gateway spec: %+v", cg)
	}
}

func TestV070VendorFallbackNewHostsAndStrictHTTPSOnly(t *testing.T) {
	cases := []struct {
		raw  string
		want SecretKey
	}{
		{"https://open.bigmodel.cn/api/paas/v4", SecretKeyBigModelAPIKey},
		{"https://api-inference.modelscope.cn/v1", SecretKeyModelScopeAPIKey},
		{"https://ai-gateway.vercel.sh/v1", SecretKeyVercelGatewayAPIKey},
		{"https://api.siliconflow.com/v1", SecretKeySiliconFlowAPIKey},
		{"https://api.anthropic.com/v1", SecretKeyAnthropicAPIKey},
		{"https://api.groq.com/openai/v1", SecretKeyGroqAPIKey},
		{"https://ark.cn-beijing.volces.com/api/v3", SecretKeyVolcArkAPIKey},
		// Strictly isolated / rejected:
		{"https://openspeech.bytedance.com/api/v3/realtime", ""},
		{"http://open.bigmodel.cn/api/paas/v4", ""},
		{"http://api-inference.modelscope.cn/v1", ""},
		{"http://ai-gateway.vercel.sh/v1", ""},
		{"http://192.168.1.50:11434/v1", ""},
		{"http://10.0.0.2:8000/v1", ""},
		{"https://open.bigmodel.cn:8443/api/paas/v4", ""},
		{"https://open.bigmodel.cn.evil.example/api/paas/v4", ""},
	}
	for _, tc := range cases {
		if got := VendorFallbackSecretKeyForURL(tc.raw); got != tc.want {
			t.Errorf("VendorFallbackSecretKeyForURL(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestV070PrefixHintsAndAdvisoryNoSecretLeak(t *testing.T) {
	secretSuffix := "SUPER_SECRET_DO_NOT_ECHO_987654"
	pid, hint := HintPlatformForKeyPrefix("sk-sp-" + secretSuffix)
	if pid != PlatformBailian || !strings.Contains(hint, "Coding Plan") || strings.Contains(hint, secretSuffix) {
		t.Fatalf("unexpected Coding Plan hint: pid=%q hint=%q", pid, hint)
	}
	if p, h := HintPlatformForKeyPrefix("AIza" + secretSuffix); p != PlatformGemini || strings.Contains(h, secretSuffix) {
		t.Fatalf("unexpected Gemini hint: p=%q h=%q", p, h)
	}
	if p, h := HintPlatformForKeyPrefix("sk-or-v1-" + secretSuffix); p != PlatformOpenRouter || strings.Contains(h, secretSuffix) {
		t.Fatalf("unexpected OpenRouter hint: p=%q h=%q", p, h)
	}
	if p, h := HintPlatformForKeyPrefix("sk-proj-" + secretSuffix); p != PlatformOpenAI || strings.Contains(h, secretSuffix) {
		t.Fatalf("unexpected OpenAI hint: p=%q h=%q", p, h)
	}
	if p, h := HintPlatformForKeyPrefix("sk-" + secretSuffix); p != "" || h == "" || strings.Contains(h, secretSuffix) {
		t.Fatalf("generic sk- should be ambiguous soft hint without echoing secret: p=%q h=%q", p, h)
	}

	adv := CheckAPIKeyPrefixAdvisory(SecretKeyQwenAPIKey, []byte("sk-sp-"+secretSuffix))
	if adv == "" || !strings.Contains(adv, "Coding Plan") || !strings.Contains(adv, "401") || strings.Contains(adv, secretSuffix) {
		t.Fatalf("unexpected Bailian sk-sp- advisory: %q", adv)
	}
	advMismatch := CheckAPIKeyPrefixAdvisory(SecretKeyBigModelAPIKey, []byte("AIza"+secretSuffix))
	if advMismatch == "" || !strings.Contains(advMismatch, "google") || strings.Contains(advMismatch, secretSuffix) {
		t.Fatalf("unexpected BigModel mismatch advisory: %q", advMismatch)
	}
	if advEmpty := CheckAPIKeyPrefixAdvisory(SecretKeyOpenAIAPIKey, []byte("sk-proj-"+secretSuffix)); advEmpty != "" {
		t.Fatalf("matching OpenAI prefix should produce empty advisory, got %q", advEmpty)
	}
}

func TestV070BuildPlatformConfigPatchAllPlatforms(t *testing.T) {
	base := DefaultConfig()
	for _, spec := range PlatformCatalog() {
		cfg, roles, err := BuildPlatformConfigPatch(base, spec.ID, "", "", "")
		if err != nil {
			t.Errorf("BuildPlatformConfigPatch(%q) failed: %v", spec.ID, err)
			continue
		}
		if len(roles) == 0 {
			t.Errorf("BuildPlatformConfigPatch(%q) returned empty roles", spec.ID)
		}
		if err := cfg.Validate(); err != nil {
			t.Errorf("BuildPlatformConfigPatch(%q) produced invalid config: %v", spec.ID, err)
		}
	}

	// Bailian intl region switches both realtime and HTTP URLs honestly without enabling speech.
	intlCfg, _, err := BuildPlatformConfigPatch(base, PlatformBailian, "intl", "", "ws-abc123")
	if err != nil {
		t.Fatalf("Bailian intl failed: %v", err)
	}
	if intlCfg.Provider.QwenRegion != QwenRegionIntl || intlCfg.Provider.WorkspaceID != "ws-abc123" ||
		intlCfg.Speech.STTEnabled || intlCfg.Speech.TTSEnabled ||
		!strings.Contains(intlCfg.Planner.BaseURL, "dashscope-intl.aliyuncs.com") {
		t.Fatalf("unexpected Bailian intl config: provider=%+v planner=%+v speech=%+v", intlCfg.Provider, intlCfg.Planner, intlCfg.Speech)
	}
	if _, _, err := BuildPlatformConfigPatch(base, PlatformBailian, "us", "", ""); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for unverified bailian us region, got %v", err)
	}

	// Custom gateway honors LAN HTTP only when Privacy.AllowLANPlaintextHTTP is opted in.
	if _, _, err := BuildPlatformConfigPatch(base, PlatformCustomGateway, "", "http://192.168.1.50:11434/v1", ""); !errors.Is(err, ErrDisallowedEndpoint) {
		t.Fatalf("expected ErrDisallowedEndpoint for LAN HTTP without opt-in, got %v", err)
	}
	lanBase := base.Clone()
	lanBase.Privacy.AllowLANPlaintextHTTP = true
	lanCfg, _, err := BuildPlatformConfigPatch(lanBase, PlatformCustomGateway, "", "http://192.168.1.50:11434/v1", "")
	if err != nil || lanCfg.Provider.CustomBaseURL != "http://192.168.1.50:11434/v1" {
		t.Fatalf("expected opted-in LAN HTTP custom gateway to succeed, cfg=%+v err=%v", lanCfg.Provider, err)
	}

	// Switching away from BigModel (GLM-5V-Turbo) MUST reset/replace stale vendor model on ModelScope & CustomGateway.
	bmCfg, _, err := BuildPlatformConfigPatch(base, PlatformBigModel, "", "", "")
	if err != nil || bmCfg.Provider.CustomModel != "GLM-5V-Turbo" {
		t.Fatalf("expected BigModel preset model GLM-5V-Turbo, got %q err=%v", bmCfg.Provider.CustomModel, err)
	}
	msCfg, _, err := BuildPlatformConfigPatch(bmCfg, PlatformModelScope, "", "", "")
	if err != nil || msCfg.Provider.CustomModel != "Qwen/Qwen3-VL-8B-Instruct" {
		t.Fatalf("expected ModelScope to replace stale GLM-5V-Turbo with Qwen/Qwen3-VL-8B-Instruct, got %q err=%v", msCfg.Provider.CustomModel, err)
	}
	cgCfg, _, err := BuildPlatformConfigPatch(bmCfg, PlatformCustomGateway, "", "https://ai-gateway.vercel.sh/v1", "")
	if err != nil || cgCfg.Provider.CustomModel == "GLM-5V-Turbo" || cgCfg.Provider.CustomModel != "gpt-4o-mini" {
		t.Fatalf("expected CustomGateway to reset stale GLM-5V-Turbo to neutral default gpt-4o-mini, got %q err=%v", cgCfg.Provider.CustomModel, err)
	}
	customModelBase := base.Clone()
	customModelBase.Provider.CustomModel = "my-org/custom-vlm-7b"
	cgKeep, _, err := BuildPlatformConfigPatch(customModelBase, PlatformCustomGateway, "", "https://ai-gateway.vercel.sh/v1", "")
	if err != nil || cgKeep.Provider.CustomModel != "my-org/custom-vlm-7b" {
		t.Fatalf("expected CustomGateway to preserve user custom model, got %q err=%v", cgKeep.Provider.CustomModel, err)
	}
}

type faultSecretStore struct {
	inner     *MemorySecretStore
	failSetOn SecretKey
	setErr    error
	setCalls  []SecretKey
}

func (f *faultSecretStore) Get(k SecretKey) ([]byte, error) { return f.inner.Get(k) }
func (f *faultSecretStore) Has(k SecretKey) (bool, error)   { return f.inner.Has(k) }
func (f *faultSecretStore) Delete(k SecretKey) error        { return f.inner.Delete(k) }
func (f *faultSecretStore) Set(k SecretKey, val []byte) error {
	f.setCalls = append(f.setCalls, k)
	if f.failSetOn != "" && k == f.failSetOn {
		return f.setErr
	}
	return f.inner.Set(k, val)
}

func TestV070TransactionalApplyPlatformBundleFaultInjection(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	store, err := NewStore(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	initialCfg := DefaultConfig()
	if err := store.Save(initialCfg); err != nil {
		t.Fatal(err)
	}

	mem := NewMemorySecretStore()
	if err := mem.Set(SecretKeyOpenAIAPIKey, []byte("old-openai-key")); err != nil {
		t.Fatal(err)
	}
	if err := mem.Set(SecretKeyDeepSeekAPIKey, []byte("old-deepseek-key")); err != nil {
		t.Fatal(err)
	}

	// 1. Invalid nextCfg leaves secrets & config untouched.
	badCfg := DefaultConfig()
	badCfg.SchemaVersion = 999
	secretPayload := []byte("brand-new-secret-NEVER-LEAK")
	if err := TransactionalApplyPlatformBundle(store, mem, badCfg, map[SecretKey][]byte{
		SecretKeyOpenAIAPIKey: secretPayload,
	}, []SecretKey{SecretKeyDeepSeekAPIKey}); !errors.Is(err, ErrUnsupportedSchemaVersion) {
		t.Fatalf("expected ErrUnsupportedSchemaVersion, got %v", err)
	}
	if got, _ := mem.Get(SecretKeyOpenAIAPIKey); !bytes.Equal(got, []byte("old-openai-key")) {
		t.Fatalf("invalid config mutated OpenAI secret: %q", string(got))
	}
	if got, _ := mem.Get(SecretKeyDeepSeekAPIKey); !bytes.Equal(got, []byte("old-deepseek-key")) {
		t.Fatalf("invalid config deleted DeepSeek secret: %q", string(got))
	}

	// 2. Conflicting update & delete slot rejected before mutating anything.
	nextCfg, _, err := BuildPlatformConfigPatch(initialCfg, PlatformOpenAI, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := TransactionalApplyPlatformBundle(store, mem, nextCfg, map[SecretKey][]byte{
		SecretKeyOpenAIAPIKey: secretPayload,
	}, []SecretKey{SecretKeyOpenAIAPIKey}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for overlapping update/delete, got %v", err)
	}

	// 3. Mid-way SecretStore.Set failure rolls back already-written slots & leaks zero secret bytes.
	// Sorted order: provider.bigmodel.api_key < provider.openai.api_key.
	injectedErr := errors.New("keychain write denied")
	faulty := &faultSecretStore{inner: mem, failSetOn: SecretKeyOpenAIAPIKey, setErr: injectedErr}
	err = TransactionalApplyPlatformBundle(store, faulty, nextCfg, map[SecretKey][]byte{
		SecretKeyBigModelAPIKey: []byte("new-bigmodel-secret"),
		SecretKeyOpenAIAPIKey:   secretPayload,
	}, nil)
	if !errors.Is(err, injectedErr) {
		t.Fatalf("expected wrapped injected error, got %v", err)
	}
	if strings.Contains(err.Error(), "new-bigmodel-secret") || strings.Contains(err.Error(), string(secretPayload)) {
		t.Fatalf("error leaked secret material: %v", err)
	}
	if ok, _ := mem.Has(SecretKeyBigModelAPIKey); ok {
		t.Fatal("newly written BigModel key was not rolled back after mid-way Set failure")
	}
	if got, _ := mem.Get(SecretKeyOpenAIAPIKey); !bytes.Equal(got, []byte("old-openai-key")) {
		t.Fatalf("existing OpenAI key was not preserved: %q", string(got))
	}
	loaded, err := store.Load()
	if err != nil || loaded.Config.Provider.Active != ProviderMock {
		t.Fatalf("config.json should remain unchanged after Set failure, got active=%q err=%v", loaded.Config.Provider.Active, err)
	}

	// 4. store.Save failure rolls back ALL updated AND deleted secret slots cleanly.
	failDir := filepath.Join(dir, "save-fails-dir")
	if err := os.Mkdir(failDir, 0o700); err != nil {
		t.Fatal(err)
	}
	failStore, err := NewStore(failDir) // os.Rename(file, existingDir) fails on POSIX.
	if err != nil {
		t.Fatal(err)
	}
	err = TransactionalApplyPlatformBundle(failStore, mem, nextCfg, map[SecretKey][]byte{
		SecretKeyOpenAIAPIKey:   []byte("new-openai-key"),
		SecretKeyBigModelAPIKey: []byte("temp-bigmodel-key"),
	}, []SecretKey{SecretKeyDeepSeekAPIKey})
	if err == nil {
		t.Fatal("expected store.Save failure when target path is a directory")
	}
	if got, err := mem.Get(SecretKeyOpenAIAPIKey); err != nil || !bytes.Equal(got, []byte("old-openai-key")) {
		t.Fatalf("OpenAI key not rolled back after Save failure: got=%q err=%v", string(got), err)
	}
	if ok, _ := mem.Has(SecretKeyBigModelAPIKey); ok {
		t.Fatal("new BigModel key not rolled back after Save failure")
	}
	if got, err := mem.Get(SecretKeyDeepSeekAPIKey); err != nil || !bytes.Equal(got, []byte("old-deepseek-key")) {
		t.Fatalf("deleted DeepSeek key not rolled back after Save failure: got=%q err=%v", string(got), err)
	}

	// 5. Happy path commits both secrets and config.json atomically.
	if err := TransactionalApplyPlatformBundle(store, mem, nextCfg, map[SecretKey][]byte{
		SecretKeyOpenAIAPIKey:   []byte("final-openai-key"),
		SecretKeyBigModelAPIKey: []byte("final-bigmodel-key"),
	}, []SecretKey{SecretKeyDeepSeekAPIKey}); err != nil {
		t.Fatalf("happy-path TransactionalApplyPlatformBundle failed: %v", err)
	}
	if got, err := mem.Get(SecretKeyOpenAIAPIKey); err != nil || !bytes.Equal(got, []byte("final-openai-key")) {
		t.Fatalf("expected updated OpenAI key, got=%q err=%v", string(got), err)
	}
	if got, err := mem.Get(SecretKeyBigModelAPIKey); err != nil || !bytes.Equal(got, []byte("final-bigmodel-key")) {
		t.Fatalf("expected updated BigModel key, got=%q err=%v", string(got), err)
	}
	if ok, _ := mem.Has(SecretKeyDeepSeekAPIKey); ok {
		t.Fatal("expected DeepSeek key deleted on happy path")
	}
	loaded2, err := store.Load()
	if err != nil || loaded2.Config.Provider.Active != ProviderOpenAI {
		t.Fatalf("expected committed OpenAI config, got active=%q err=%v", loaded2.Config.Provider.Active, err)
	}
}

type concurrentFaultSecretStore struct {
	mu          sync.Mutex
	inner       *MemorySecretStore
	failErr     error
	failPrefix  []byte
	delayOnSlot SecretKey
	delay       time.Duration
}

func (c *concurrentFaultSecretStore) Get(k SecretKey) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.inner.Get(k)
}

func (c *concurrentFaultSecretStore) Has(k SecretKey) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.inner.Has(k)
}

func (c *concurrentFaultSecretStore) Delete(k SecretKey) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.inner.Delete(k)
}

func (c *concurrentFaultSecretStore) Set(k SecretKey, val []byte) error {
	c.mu.Lock()
	delay := time.Duration(0)
	if c.delayOnSlot == k {
		delay = c.delay
	}
	shouldFail := k == SecretKeyOpenAIAPIKey && len(c.failPrefix) > 0 && bytes.HasPrefix(val, c.failPrefix)
	c.mu.Unlock()

	if delay > 0 {
		time.Sleep(delay)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if shouldFail {
		return c.failErr
	}
	return c.inner.Set(k, val)
}

func TestV070TransactionalApplyPlatformBundleConcurrentIsolation(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	initCfg := DefaultConfig()
	initCfg.Provider.WorkspaceID = "init"
	if err := store.Save(initCfg); err != nil {
		t.Fatal(err)
	}

	mem := NewMemorySecretStore()
	if err := mem.Set(SecretKeyBigModelAPIKey, []byte("init")); err != nil {
		t.Fatal(err)
	}
	if err := mem.Set(SecretKeyOpenAIAPIKey, []byte("init")); err != nil {
		t.Fatal(err)
	}

	injectedErr := errors.New("concurrent keychain write denied")
	faulty := &concurrentFaultSecretStore{
		inner:       mem,
		failErr:     injectedErr,
		failPrefix:  []byte("fail-"),
		delayOnSlot: SecretKeyBigModelAPIKey,
		delay:       time.Millisecond,
	}

	const pairs = 8
	var wg sync.WaitGroup
	errCh := make(chan error, pairs*2)

	for i := range pairs {
		wg.Add(2)
		go func(id int) {
			defer wg.Done()
			tag := fmt.Sprintf("ok-%d", id)
			cfg := DefaultConfig()
			cfg.Provider.WorkspaceID = tag
			if txErr := TransactionalApplyPlatformBundle(store, faulty, cfg, map[SecretKey][]byte{
				SecretKeyBigModelAPIKey: []byte(tag),
				SecretKeyOpenAIAPIKey:   []byte(tag),
			}, nil); txErr != nil {
				errCh <- fmt.Errorf("succeeding tx %s failed: %w", tag, txErr)
			}
		}(i)

		go func(id int) {
			defer wg.Done()
			tag := fmt.Sprintf("fail-%d", id)
			cfg := DefaultConfig()
			cfg.Provider.WorkspaceID = tag
			txErr := TransactionalApplyPlatformBundle(store, faulty, cfg, map[SecretKey][]byte{
				SecretKeyBigModelAPIKey: []byte(tag),
				SecretKeyOpenAIAPIKey:   []byte(tag),
			}, nil)
			if !errors.Is(txErr, injectedErr) {
				errCh <- fmt.Errorf("failing tx %s expected injectedErr, got %v", tag, txErr)
			}
		}(i)
	}

	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Error(e)
	}

	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("load final config: %v", err)
	}
	bmVal, err := mem.Get(SecretKeyBigModelAPIKey)
	if err != nil {
		t.Fatalf("get final bigmodel key: %v", err)
	}
	oaVal, err := mem.Get(SecretKeyOpenAIAPIKey)
	if err != nil {
		t.Fatalf("get final openai key: %v", err)
	}

	cfgTag := loaded.Config.Provider.WorkspaceID
	bmTag := string(bmVal)
	oaTag := string(oaVal)
	if !strings.HasPrefix(cfgTag, "ok-") {
		t.Fatalf("final config tag %q must be from a committed succeeding bundle", cfgTag)
	}
	if bmTag != cfgTag || oaTag != cfgTag {
		t.Fatalf("inconsistent final bundle state: config=%q bigmodel=%q openai=%q", cfgTag, bmTag, oaTag)
	}
}

func TestV070SessionPolicyFreezesAllowLANPlaintextHTTP(t *testing.T) {
	base := DefaultConfig()
	base.Share.DefaultShareMode = 0
	pOff, err := BuildSessionPolicy(SessionPolicyInput{
		Config:    base,
		SessionID: "sess-lan-off",
		Epoch:     1,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy(off): %v", err)
	}
	if pOff.AllowLANPlaintextHTTP() {
		t.Fatal("expected AllowLANPlaintextHTTP() false by default")
	}

	lanCfg := base.Clone()
	lanCfg.Privacy.AllowLANPlaintextHTTP = true
	pOn, err := BuildSessionPolicy(SessionPolicyInput{
		Config:    lanCfg,
		SessionID: "sess-lan-on",
		Epoch:     2,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy(on): %v", err)
	}
	if !pOn.AllowLANPlaintextHTTP() {
		t.Fatal("expected AllowLANPlaintextHTTP() true when opted in")
	}
	if pOff.PolicyHash() == pOn.PolicyHash() {
		t.Fatal("PolicyHash must change when AllowLANPlaintextHTTP toggles")
	}
	reauth, diffs := pOff.RequiresReauthorization(pOn)
	if !reauth || !slices.Contains(diffs, "privacy_rules") {
		t.Fatalf("expected reauthorization with privacy_rules diff, got reauth=%v diffs=%v", reauth, diffs)
	}
}
