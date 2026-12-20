package ui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/buildflags"
	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
)

func TestPlatformRegistryUISyncAndKeyStaging(t *testing.T) {
	registryKeys := config.AllTrackedSecretKeys()
	if len(allTrackedDraftSecretKeys) != len(registryKeys) {
		t.Fatalf("allTrackedDraftSecretKeys len=%d want %d from config.AllTrackedSecretKeys()", len(allTrackedDraftSecretKeys), len(registryKeys))
	}
	for _, sk := range registryKeys {
		if !slices.Contains(allTrackedDraftSecretKeys, sk) {
			t.Errorf("allTrackedDraftSecretKeys missing registry key %q", sk)
		}
	}

	// Host-bound tracking list must include every config.HostBoundSecretSlots() entry AND all mutable URL slots.
	for _, sk := range config.HostBoundSecretSlots() {
		if !slices.Contains(hostBoundSecretSlotOrder, sk) {
			t.Errorf("hostBoundSecretSlotOrder missing config.HostBoundSecretSlots() entry %q", sk)
		}
	}
	mutableSlots := []config.SecretKey{
		config.SecretKeyCustomAPIKey,
		config.SecretKeyPlannerAPIKey,
		config.SecretKeyDecisionCustomAPIKey,
		config.SecretKeyDecisionOpenAIAPIKey,
		config.SecretKeyDecisionJevAPIKey,
		config.SecretKeyGroundingAPIKey,
		config.SecretKeySTTAPIKey,
		config.SecretKeyTTSAPIKey,
		config.SecretKeyLocalOMLXAPIKey,
	}
	for _, sk := range mutableSlots {
		if !slices.Contains(hostBoundSecretSlotOrder, sk) {
			t.Errorf("hostBoundSecretSlotOrder missing mutable URL slot %q", sk)
		}
	}

	cfg := config.DefaultConfig()
	st := NewSettingsState(mygoui.NewSignal(LangEN), cfg, false, nil)
	for _, sk := range registryKeys {
		got := targetVendorForSecretKey(st, sk)
		want := config.TargetVendorLabelForSecretKey(sk)
		if got == "" || got != want {
			t.Errorf("targetVendorForSecretKey(%q) = %q, want non-empty %q", sk, got, want)
		}
	}
	// Anthropic protocol overrides still resolve to Anthropic label cleanly.
	st.CustomProtocol.Set(string(config.CustomProtocolAnthropic))
	if got := targetVendorForSecretKey(st, config.SecretKeyCustomAPIKey); got != config.TargetVendorLabelForSecretKey(config.SecretKeyAnthropicAPIKey) {
		t.Errorf("CustomAPIKey with anthropic protocol got %q, want Anthropic label", got)
	}
	st.CustomProtocol.Set(string(config.CustomProtocolOpenAI))

	// New v0.7.0 platform keys (BigModel, ModelScope, VercelGateway) must NOT be dropped by stageAllPendingKeyDrafts.
	st.KeyVault.Drafts[config.SecretKeyBigModelAPIKey].Set("bm-dummy-token-01")
	st.KeyVault.Drafts[config.SecretKeyModelScopeAPIKey].Set("ms-dummy-token-02")
	st.KeyVault.Drafts[config.SecretKeyVercelGatewayAPIKey].Set("vg-dummy-token-03")
	staged, advMsg, err := st.stageAllPendingKeyDrafts(cfg)
	defer zeroStagedKeys(staged)
	if err != nil {
		t.Fatalf("stageAllPendingKeyDrafts unexpectedly failed for new platforms: %v (%s)", err, advMsg)
	}
	if advMsg != "" {
		t.Errorf("expected empty advisory for clean new platform keys, got %q", advMsg)
	}
	gotSlots := make(map[config.SecretKey]bool, len(staged))
	for _, e := range staged {
		gotSlots[e.Key] = true
	}
	for _, wantSlot := range []config.SecretKey{
		config.SecretKeyBigModelAPIKey,
		config.SecretKeyModelScopeAPIKey,
		config.SecretKeyVercelGatewayAPIKey,
	} {
		if !gotSlots[wantSlot] {
			t.Errorf("stageAllPendingKeyDrafts dropped %q", wantSlot)
		}
	}

	// Soft advisory prefix hint (sk-sp- on Qwen, AIza on BigModel) must warn softly without blocking save.
	st.KeyVault.ClearDrafts()
	st.KeyVault.Drafts[config.SecretKeyQwenAPIKey].Set("sk-sp-dummy-coding-plan")
	st.KeyVault.Drafts[config.SecretKeyBigModelAPIKey].Set("AIzaDummyPrefixHint")
	stagedAdv, advText, advErr := st.stageAllPendingKeyDrafts(cfg)
	defer zeroStagedKeys(stagedAdv)
	if advErr != nil {
		t.Fatalf("expected soft advisory (nil err) for sk-sp-/BigModel hint, got err=%v msg=%q", advErr, advText)
	}
	if advText == "" {
		t.Fatal("expected non-empty advisory text for sk-sp-/BigModel prefix hint")
	}

	// SaveSlotKeyFromDraft saves BigModel key cleanly with advisory feedback instead of blocking.
	var savedSlot config.SecretKey
	st.OnSaveKey = func(sk config.SecretKey, _ []byte) error {
		savedSlot = sk
		return nil
	}
	st.KeyVault.ClearDrafts()
	st.KeyVault.Drafts[config.SecretKeyBigModelAPIKey].Set("AIzaDummyBigModelSave")
	if err := st.SaveSlotKeyFromDraft(config.SecretKeyBigModelAPIKey); err != nil {
		t.Fatalf("SaveSlotKeyFromDraft(BigModel) should warn softly, got err=%v", err)
	}
	if savedSlot != config.SecretKeyBigModelAPIKey {
		t.Fatalf("expected BigModel key saved, got %q", savedSlot)
	}
	if !strings.Contains(st.FeedbackText.Get(), "Notice:") {
		t.Fatalf("expected soft advisory Notice in feedback, got %q", st.FeedbackText.Get())
	}

	// Strict foreign prefix mismatch on OpenAI must STILL block save.
	st.KeyVault.ClearDrafts()
	st.KeyVault.Drafts[config.SecretKeyOpenAIAPIKey].Set("sk-ant-api03-wrong-vendor")
	if _, _, err := st.stageAllPendingKeyDrafts(cfg); err == nil {
		t.Fatal("expected strict mismatch error when staging sk-ant- key into OpenAI slot")
	}

	// OpenRouterRealtime must never cause accidental ErrInvalidConfig failures on Save (Pi P2-1).
	legacyCfg := config.DefaultConfig()
	legacyCfg.Provider.OpenRouterRealtime = true
	v030 := NewV030ModelSection(legacyCfg)
	if v030.OpenRouterRealtime.Get() {
		t.Fatal("NewV030ModelSection must normalize OpenRouterRealtime=false")
	}
	v030.SyncFromConfig(legacyCfg)
	if v030.OpenRouterRealtime.Get() {
		t.Fatal("SyncFromConfig must normalize OpenRouterRealtime=false")
	}
	v030.OpenRouterRealtime.Set(true)
	roundtrip := config.DefaultConfig()
	v030.ApplyToConfig(&roundtrip)
	if roundtrip.Provider.OpenRouterRealtime {
		t.Fatal("ApplyToConfig must force OpenRouterRealtime=false")
	}
	if err := roundtrip.Validate(); err != nil {
		t.Fatalf("expected valid config after ApplyToConfig, got %v", err)
	}

	// hostOriginsForConfig includes new platform official origins.
	origins := hostOriginsForConfig(config.DefaultConfig())
	if origins[config.SecretKeyBigModelAPIKey] != "https://open.bigmodel.cn" {
		t.Errorf("BigModel origin = %q, want https://open.bigmodel.cn", origins[config.SecretKeyBigModelAPIKey])
	}
	if origins[config.SecretKeyModelScopeAPIKey] != "https://api-inference.modelscope.cn" {
		t.Errorf("ModelScope origin = %q, want https://api-inference.modelscope.cn", origins[config.SecretKeyModelScopeAPIKey])
	}
	if origins[config.SecretKeyVercelGatewayAPIKey] != "https://ai-gateway.vercel.sh" {
		t.Errorf("VercelGateway origin = %q, want https://ai-gateway.vercel.sh", origins[config.SecretKeyVercelGatewayAPIKey])
	}
}

func TestIslandHandoffFocusGuardAndMicOwnership(t *testing.T) {
	var h islandHandoffState

	// Idle: LiveBar blur aborts LiveBar-owned mic lease as expected.
	if h.ShouldIgnoreLiveBarBlur() {
		t.Fatal("idle handoff must not ignore LiveBar blur")
	}
	if !h.ShouldAbortMicOnLiveBarBlur(PTTSourceLiveBar) {
		t.Fatal("idle LiveBar blur must abort PTTSourceLiveBar lease")
	}
	if h.ShouldAbortMicOnLiveBarBlur(PTTSourceGlobalToggle) {
		t.Fatal("LiveBar blur must never abort PTTSourceGlobalToggle lease")
	}

	// Handoff LiveBar -> IslandSheet: ignore LiveBar blur AND transient input blur.
	h.BeginOpen()
	if !h.ShouldIgnoreLiveBarBlur() {
		t.Fatal("BeginOpen must ignore LiveBar blur")
	}
	if !h.ShouldIgnoreInputBlur(false) {
		t.Fatal("BeginOpen must ignore transient input blur during focus handoff")
	}
	if h.ShouldAbortMicOnLiveBarBlur(PTTSourceLiveBar) {
		t.Fatal("handoff must NOT abort active PTTSourceLiveBar lease")
	}
	h.FinishOpen()

	// While IslandSheet remains open, LiveBar blur still MUST NOT kill active listening.
	if !h.ShouldIgnoreLiveBarBlur() {
		t.Fatal("active IslandSheet must keep ignoring LiveBar blur")
	}
	if h.ShouldAbortMicOnLiveBarBlur(PTTSourceLiveBar) {
		t.Fatal("active IslandSheet must NOT abort PTTSourceLiveBar lease on LiveBar blur")
	}
	if h.ShouldIgnoreInputBlur(false) {
		t.Fatal("settled open IslandSheet should honor genuine input blur")
	}
	if !h.ShouldIgnoreInputBlur(true) {
		t.Fatal("quitting must ignore input blur")
	}

	// Hiding IslandSheet may abort ONLY PTTSourceQuickInput.
	if !h.ShouldAbortMicOnInputHide(PTTSourceQuickInput) {
		t.Fatal("hiding IslandSheet must abort PTTSourceQuickInput lease")
	}
	for _, other := range []PTTSource{PTTSourceLiveBar, PTTSourceGlobalToggle, PTTSourceHandsFree, PTTSourceSettings} {
		if h.ShouldAbortMicOnInputHide(other) {
			t.Errorf("hiding IslandSheet must NEVER abort %q lease", other)
		}
	}

	// Closing IslandSheet restores normal LiveBar blur behavior.
	h.BeginClose()
	if !h.ShouldIgnoreInputBlur(false) {
		t.Fatal("BeginClose must ignore re-entrant input blur")
	}
	h.FinishClose()
	if h.ShouldIgnoreLiveBarBlur() {
		t.Fatal("closed IslandSheet must stop ignoring LiveBar blur")
	}
	if !h.ShouldAbortMicOnLiveBarBlur(PTTSourceLiveBar) {
		t.Fatal("closed IslandSheet must restore LiveBar blur abort for PTTSourceLiveBar")
	}
}

func TestIslandHandoffStableAnchorAndLiveBarOpsGuard(t *testing.T) {
	var h islandHandoffState
	wa := domain.Rect{X: 0, Y: 25, Width: 1280, Height: 775}

	// Idle: LiveBar window ops allowed, no anchored island position.
	if h.ShouldSkipLiveBarWindowOps() {
		t.Fatal("idle handoff must allow LiveBar window ops")
	}
	if _, _, ok := h.AnchoredIslandPos(368, 56, wa); ok {
		t.Fatal("idle handoff must not report an anchored island position")
	}

	// Open IslandSheet from centered 260x44 LiveBar at (510, 25) -> centerX=640, y=25.
	h.RecordAnchor(640, 25, wa)
	h.BeginOpen()
	h.FinishOpen()

	if !h.ShouldSkipLiveBarWindowOps() {
		t.Fatal("active IslandSheet must skip LiveBar show/move/resize/dodge ops")
	}
	if !h.ShouldIgnoreLiveBarBlur() {
		t.Fatal("active IslandSheet must ignore LiveBar blur/hide so mic/listening stays alive")
	}
	// Prompt (368x56) and dynamic Reply (368x160) stay strictly top-centered at x=456, y=25.
	if x, y, ok := h.AnchoredIslandPos(368, 56, wa); !ok || x != 456 || y != 25 {
		t.Fatalf("prompt AnchoredIslandPos(368,56) = (%d,%d,%v), want (456,25,true)", x, y, ok)
	}
	if x, y, ok := h.AnchoredIslandPos(368, 160, wa); !ok || x != 456 || y != 25 {
		t.Fatalf("reply AnchoredIslandPos(368,160) = (%d,%d,%v), want (456,25,true)", x, y, ok)
	}

	// Edge-clamping works cleanly inside workArea.
	h.RecordAnchor(1200, 25, wa)
	if x, y, ok := h.AnchoredIslandPos(368, 56, wa); !ok || x != 912 || y != 25 {
		t.Fatalf("right-clamped AnchoredIslandPos(368,56) = (%d,%d,%v), want (912,25,true)", x, y, ok)
	}

	// Close pops anchor and restores LiveBar ops.
	h.BeginClose()
	cx, cy, gotWA, ok := h.TakeAnchor()
	h.FinishClose()
	if !ok || cx != 1200 || cy != 25 || gotWA != wa {
		t.Fatalf("TakeAnchor() = (%.0f,%.0f,%+v,%v), want (1200,25,%+v,true)", cx, cy, gotWA, ok, wa)
	}
	if h.ShouldSkipLiveBarWindowOps() || h.ShouldIgnoreLiveBarBlur() {
		t.Fatal("closed IslandSheet must restore LiveBar window ops and blur handling")
	}
	if _, _, _, ok := h.TakeAnchor(); ok {
		t.Fatal("second TakeAnchor must report ok=false")
	}
}

func TestTrayStateDerivationHonesty(t *testing.T) {
	permsOK := control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}
	permsDenied := control.PermissionSnapshot{ScreenRecording: "denied", Microphone: "granted"}
	visTrue, visFalse := true, false

	// 1. Offline Mock -> never reports AI configured.
	mockCfg := config.DefaultConfig()
	stMock := deriveTrayState(LangEN, mockCfg, false, permsOK, false, "⌥ Space", nil)
	if stMock.AIConfigured || stMock.AISummary != "" {
		t.Fatalf("Mock config must yield AIConfigured=false and empty summary, got %+v", stMock)
	}
	if stMock.NeedsPermissionAction {
		t.Fatal("granted permissions must not set NeedsPermissionAction")
	}
	if stMock.LiveBarVisible != nil {
		t.Fatalf("expected nil LiveBarVisible when omitted, got %v", *stMock.LiveBarVisible)
	}

	// 2. Cloud provider WITHOUT key -> still unconfigured.
	qwenCfg := config.DefaultConfig()
	qwenCfg.Provider.Active = config.ProviderQwen
	stNoKey := deriveTrayState(LangZH, qwenCfg, false, permsDenied, false, "⌥ Space", &visFalse)
	if stNoKey.AIConfigured {
		t.Fatal("cloud provider without key must yield AIConfigured=false")
	}
	if !stNoKey.NeedsPermissionAction {
		t.Fatal("denied screen recording must set NeedsPermissionAction=true")
	}
	if stNoKey.LiveBarVisible == nil || *stNoKey.LiveBarVisible {
		t.Fatalf("expected LiveBarVisible=false propagated, got %v", stNoKey.LiveBarVisible)
	}

	// 3. Cloud provider WITH key -> configured with summary + busy propagated.
	stReady := deriveTrayState(LangZH, qwenCfg, true, permsOK, true, "⌥ Space", &visTrue)
	if !stReady.AIConfigured || !strings.Contains(stReady.AISummary, "Bailian") {
		t.Fatalf("configured Qwen must yield AIConfigured=true with summary, got %+v", stReady)
	}
	if !stReady.Busy {
		t.Fatal("busy=true must propagate to TrayState.Busy")
	}
	if stReady.LiveBarVisible == nil || !*stReady.LiveBarVisible {
		t.Fatalf("expected LiveBarVisible=true propagated, got %v", stReady.LiveBarVisible)
	}

	// 4. Loopback custom endpoint -> configured even without API key.
	localCfg := config.DefaultConfig()
	localCfg.Provider.Active = config.ProviderCustom
	localCfg.Provider.CustomBaseURL = "http://127.0.0.1:8080/v1"
	stLocal := deriveTrayState(LangEN, localCfg, false, permsOK, false, "Ctrl+Shift+Space", &visTrue)
	if !stLocal.AIConfigured || !strings.Contains(stLocal.AISummary, "Local") {
		t.Fatalf("loopback custom endpoint must yield AIConfigured=true, got %+v", stLocal)
	}
}

func TestOverlayManagerProductionHooks(t *testing.T) {
	mgr := NewOverlayManager(1, false)
	const dispID = "disp-test-1"
	if _, err := mgr.BindDisplay(dispID, domain.Size{Width: 1280, Height: 720}, domain.Point{}, 0); err != nil {
		t.Fatalf("BindDisplay: %v", err)
	}
	applySample := func() {
		cmd := dsl.AnnotationCommand{
			Op:     dsl.AnnotCircle,
			Points: []domain.Point{{X: 200, Y: 200}},
			Radius: 20,
			Color:  "blue",
			ID:     "c1",
		}
		if err := mgr.Apply(dispID, 1, cmd); err != nil {
			t.Fatalf("Apply: %v", err)
		}
	}

	applySample()
	_, revBefore := mgr.CurrentRevisions()
	prev := domain.Rect{X: 100, Y: 100, Width: 800, Height: 600}
	smallShift := domain.Rect{X: 104, Y: 103, Width: 800, Height: 600}
	if mgr.NotifyTargetWindowMoved(prev, smallShift) {
		t.Fatal("sub-threshold move (<=6 DIPs) must not clear annotations")
	}
	if _, items, _ := mgr.SnapshotDisplay(dispID); len(items) != 1 {
		t.Fatalf("expected 1 annotation preserved after small shift, got %d", len(items))
	}

	bigMove := domain.Rect{X: 120, Y: 100, Width: 800, Height: 600}
	if !mgr.NotifyTargetWindowMoved(prev, bigMove) {
		t.Fatal("move >6 DIPs must clear annotations and advance targetRevision")
	}
	_, revAfter := mgr.CurrentRevisions()
	if revAfter <= revBefore {
		t.Fatalf("expected targetRevision bump, before=%d after=%d", revBefore, revAfter)
	}
	if _, items, _ := mgr.SnapshotDisplay(dispID); len(items) != 0 {
		t.Fatalf("expected annotations cleared after target window move, got %d", len(items))
	}

	// New turn start clears stale annotations.
	applySample()
	mgr.NotifyNewTurnStarted()
	if _, items, _ := mgr.SnapshotDisplay(dispID); len(items) != 0 {
		t.Fatalf("expected annotations cleared on NotifyNewTurnStarted, got %d", len(items))
	}

	// Session stop clears stale annotations.
	applySample()
	mgr.NotifySessionStopped()
	if _, items, _ := mgr.SnapshotDisplay(dispID); len(items) != 0 {
		t.Fatalf("expected annotations cleared on NotifySessionStopped, got %d", len(items))
	}
}

func TestDesktopAppCompactIslandDefaultsAndSaveUIPatch(t *testing.T) {
	app := NewDesktopAppWithOptions(DesktopAppOptions{
		Lang:      LangEN,
		SmokeExit: true,
	})
	defer app.Close()

	if !app.LiveBar.CompactIsland.Get() {
		t.Fatal("production DesktopApp must default LiveBar CompactIsland=true")
	}
	w, h := app.LiveBar.DesiredSize()
	if w != 260 || h != 44 {
		t.Fatalf("production DesktopApp compact LiveBar DesiredSize = (%d,%d), want (260,44)", w, h)
	}
	if app.QuickInput.QuickSettings == nil {
		t.Fatal("production DesktopApp must initialize QuickInput.QuickSettings")
	}

	// Verify SaveUIPatch persists non-sensitive UI fields cleanly without reauth errors.
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	store, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	core := NewSessionCore(SessionCoreOptions{
		ConfigStore: store,
		Secrets:     config.NewMemorySecretStore(),
	})
	defer core.Close()

	earconsOff := false
	if err := core.SaveUIPatch(func(u *config.UIConfig) {
		u.LiveBarCollapsed = true
		u.LiveBarAnchorX = 420
		u.LiveBarAnchorY = 12
		u.LiveBarAnchorSet = true
		u.LiveBarAnchorEdge = "top"
		u.EarconsEnabled = &earconsOff
		u.CustomInstructions = "Be concise and friendly."
		u.ShowInMode = "menubar"
	}); err != nil {
		t.Fatalf("SaveUIPatch: %v", err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("store.Load: %v", err)
	}
	uiCfg := loaded.Config.UI
	if !uiCfg.LiveBarCollapsed || !uiCfg.LiveBarAnchorSet || uiCfg.LiveBarAnchorX != 420 || uiCfg.LiveBarAnchorEdge != "top" {
		t.Fatalf("unexpected persisted LiveBar anchor: %+v", uiCfg)
	}
	if uiCfg.EffectiveEarconsEnabled() {
		t.Fatal("expected EarconsEnabled=false persisted")
	}
	if uiCfg.CustomInstructions != "Be concise and friendly." || uiCfg.EffectiveShowInMode() != "menubar" {
		t.Fatalf("unexpected persisted instructions/show_in: %+v", uiCfg)
	}

	// Sanity check canonical sandbox display binding still intact.
	if _, ok := app.OverlayManager.StoreFor(tutor.SandboxFlyerDisplayID); !ok {
		t.Fatal("expected canonical sandbox display bound")
	}
}

func flushUIDispatcher(d *UIDispatcher, roles ...WindowRole) {
	for _, r := range roles {
		d.mu.Lock()
		slot := d.slots[r]
		var pending []func()
		if slot != nil {
			pending = slot.pending
			slot.pending = nil
		}
		d.mu.Unlock()
		for _, fn := range pending {
			fn()
		}
	}
}

type switchProbeProvider struct {
	v051CapturePromptProvider
	name      string
	onConnect func(policy config.SessionPolicy) error
}

func (p *switchProbeProvider) Name() string {
	if p.name != "" {
		return p.name
	}
	return p.v051CapturePromptProvider.Name()
}

func (p *switchProbeProvider) Connect(ctx context.Context, policy config.SessionPolicy) error {
	if p.onConnect != nil {
		if err := p.onConnect(policy); err != nil {
			return err
		}
	}
	return p.v051CapturePromptProvider.Connect(ctx, policy)
}

type fakeHandsFreeMic struct {
	fakeMic
	mu           sync.Mutex
	streamStarts int
	streamCh     chan tutor.AudioFrame
}

func (m *fakeHandsFreeMic) StartHandsFreeStream(sessionID string, epoch uint64) (<-chan tutor.AudioFrame, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.streamCh != nil {
		close(m.streamCh)
	}
	ch := make(chan tutor.AudioFrame, 16)
	m.streamCh = ch
	m.streamStarts++
	m.activeSID = sessionID
	m.activeEpoch = epoch
	return ch, nil
}

func (m *fakeHandsFreeMic) Abort() {
	m.mu.Lock()
	if m.streamCh != nil {
		close(m.streamCh)
		m.streamCh = nil
	}
	m.activeSID = ""
	m.activeEpoch = 0
	m.aborts++
	m.mu.Unlock()
}

func (m *fakeHandsFreeMic) stats() (streamStarts, aborts int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.streamStarts, m.aborts
}

func TestSwitchAIModelProbeFailurePreservesSessionAndReauthNotice(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfgStore, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderQwen
	cfg.Share.DefaultShareMode = domain.ShareDisabled
	if err := cfgStore.Save(cfg); err != nil {
		t.Fatalf("Save config: %v", err)
	}

	secrets := newFakeSecretStore()
	_ = secrets.Set(config.SecretKeyQwenAPIKey, []byte("sk-qwen-dummy"))
	_ = secrets.Set(config.SecretKeyGeminiAPIKey, []byte("AIza-gemini-dummy"))

	var failGeminiProbe atomic.Bool
	failGeminiProbe.Store(true)
	var triggerSaveConflict atomic.Bool

	disp := NewUIDispatcher()
	defer disp.Close()
	langSig := mygoui.NewSignal(LangEN)
	qs := NewQuickSettingsStateWithLang(langSig)
	qi := NewQuickInputStateWithLang(langSig)
	qi.QuickSettings = qs
	lb := NewLiveBarStateWithLang(langSig, 1)

	var core *SessionCore
	core = NewSessionCore(SessionCoreOptions{
		ConfigStore: cfgStore,
		Secrets:     secrets,
		Mic:         &fakeMic{},
		Permissions: fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
		ProviderBuilder: func(policy config.SessionPolicy, _ config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
			return &switchProbeProvider{
				name: string(policy.Provider()),
				onConnect: func(pol config.SessionPolicy) error {
					if pol.SessionID() == "probe-conn" && pol.Provider() == config.ProviderGemini && failGeminiProbe.Load() {
						return errors.New("401 unauthorized sk-leak-test-999")
					}
					if pol.SessionID() == "probe-conn" && triggerSaveConflict.Swap(false) {
						core.opMu.Lock()
						core.transitioning = true
						core.opMu.Unlock()
					}
					return nil
				},
			}, nil
		},
	})
	defer core.Close()

	geminiCfg := cfg.Clone()
	geminiCfg.Provider.Active = config.ProviderGemini
	consentTokens := append(
		RequiredConsentTokensForProviders(RequiredThirdPartyAIProviders(cfg)),
		RequiredConsentTokensForProviders(RequiredThirdPartyAIProviders(geminiCfg))...,
	)
	if err := core.GrantThirdPartyAIConsents(consentTokens); err != nil {
		t.Fatalf("GrantThirdPartyAIConsents: %v", err)
	}
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession: %v", err)
	}
	lb.SetPhase(control.SessionPhaseActive)

	app := &DesktopApp{
		Core:       core,
		QuickInput: qi,
		LiveBar:    lb,
		Dispatcher: disp,
	}
	app.lastLang.Store(LangEN)

	var syncCalls, trayCalls int
	syncFn := func() { syncCalls++ }
	trayFn := func() { trayCalls++ }

	// 1. Probe failure keeps active Qwen session & config untouched and sanitizes the error notice.
	app.switchAIModel("gemini_4_live", nil, syncFn, trayFn)
	flushUIDispatcher(disp, WindowRoleQuickInput, WindowRoleLiveBar)
	if got := core.Config().Provider.Active; got != config.ProviderQwen {
		t.Fatalf("probe failure must preserve active provider Qwen, got %q", got)
	}
	if pol, active := core.ActivePolicy(); !active || pol.Provider() != config.ProviderQwen {
		t.Fatalf("probe failure must keep active Qwen session alive, active=%v", active)
	}
	if lb.Phase.Get() != control.SessionPhaseActive {
		t.Fatalf("probe failure must keep LiveBar active, got %v", lb.Phase.Get())
	}
	notice := qs.ActiveSwitchNotice.Get()
	if !strings.Contains(notice, "Switch failed (current session kept)") {
		t.Fatalf("expected failure notice keeping session, got %q", notice)
	}
	if strings.Contains(notice, "sk-leak-test-999") {
		t.Fatalf("switch failure notice leaked secret token: %q", notice)
	}
	if syncCalls != 1 || trayCalls != 0 {
		t.Fatalf("expected syncCalls=1 trayCalls=0 on probe fail, got sync=%d tray=%d", syncCalls, trayCalls)
	}

	// 2. SaveConfig failure after successful probe keeps old config/session and syncs selection back.
	failGeminiProbe.Store(false)
	triggerSaveConflict.Store(true)
	app.switchAIModel("gemini_4_live", nil, syncFn, trayFn)
	core.opMu.Lock()
	core.transitioning = false
	core.opMu.Unlock()
	flushUIDispatcher(disp, WindowRoleQuickInput, WindowRoleLiveBar)
	if got := core.Config().Provider.Active; got != config.ProviderQwen {
		t.Fatalf("SaveConfig failure must preserve Qwen config, got %q", got)
	}
	if !strings.Contains(qs.ActiveSwitchNotice.Get(), "Switch failed (current session kept)") {
		t.Fatalf("expected SaveConfig failure notice, got %q", qs.ActiveSwitchNotice.Get())
	}
	if syncCalls != 2 || trayCalls != 0 {
		t.Fatalf("expected syncCalls=2 trayCalls=0 on SaveConfig fail, got sync=%d tray=%d", syncCalls, trayCalls)
	}

	// 3. Successful switch with active session triggers reauth: LiveBar refreshes to Stopped and
	//    ActiveSwitchNotice honestly prompts reconnection instead of clearing to "".
	app.switchAIModel("gemini_4_live", nil, syncFn, trayFn)
	flushUIDispatcher(disp, WindowRoleQuickInput, WindowRoleLiveBar)
	if got := core.Config().Provider.Active; got != config.ProviderGemini {
		t.Fatalf("expected switched provider Gemini, got %q", got)
	}
	if _, active := core.ActivePolicy(); active {
		t.Fatal("expected old session torn down when reauth triggered")
	}
	if lb.Phase.Get() != control.SessionPhaseStopped {
		t.Fatalf("expected LiveBar refreshed to SessionPhaseStopped, got %v", lb.Phase.Get())
	}
	reauthNotice := qs.ActiveSwitchNotice.Get()
	if !strings.Contains(reauthNotice, "Switched to ") || !strings.Contains(reauthNotice, "reconnect") {
		t.Fatalf("expected honest reconnect notice after reauth, got %q", reauthNotice)
	}
	if syncCalls != 3 || trayCalls != 1 {
		t.Fatalf("expected syncCalls=3 trayCalls=1 after reauth switch, got sync=%d tray=%d", syncCalls, trayCalls)
	}

	// 4. Chinese locale reconnect notice when switching back from an active Gemini session.
	langSig.Set(LangZH)
	app.lastLang.Store(LangZH)
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession(Gemini): %v", err)
	}
	lb.SetPhase(control.SessionPhaseActive)
	app.switchAIModel("bailian_qwen38", nil, syncFn, trayFn)
	flushUIDispatcher(disp, WindowRoleQuickInput, WindowRoleLiveBar)
	zhNotice := qs.ActiveSwitchNotice.Get()
	if !strings.Contains(zhNotice, "已切换至") || !strings.Contains(zhNotice, "重新连接") {
		t.Fatalf("expected Chinese reconnect notice, got %q", zhNotice)
	}
}

func TestLocalCmdMuteAndUnmuteRestoreHandsFree(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfgStore, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderMock
	cfg.Audio.MicEnabled = true
	cfg.Audio.HandsFreeEnabled = true
	cfg.Share.DefaultShareMode = domain.ShareDisabled
	if err := cfgStore.Save(cfg); err != nil {
		t.Fatalf("Save config: %v", err)
	}

	mic := &fakeHandsFreeMic{}
	var pttEventMu sync.Mutex
	var lastPTTActive bool
	var lastPTTSrc PTTSource

	disp := NewUIDispatcher()
	defer disp.Close()
	langSig := mygoui.NewSignal(LangEN)
	qi := NewQuickInputStateWithLang(langSig)

	core := NewSessionCore(SessionCoreOptions{
		ConfigStore: cfgStore,
		Secrets:     newFakeSecretStore(),
		Mic:         mic,
		Permissions: fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
		ProviderBuilder: func(policy config.SessionPolicy, _ config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
			return &v051CapturePromptProvider{}, nil
		},
		Callbacks: SessionCoreCallbacks{
			OnPTTChanged: func(active bool, src PTTSource) {
				pttEventMu.Lock()
				lastPTTActive = active
				lastPTTSrc = src
				pttEventMu.Unlock()
			},
		},
	})
	defer core.Close()

	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession: %v", err)
	}
	// StartLiveSession leaves transitioning=true until return (session_core.go:1964/2198), so bind
	// the initial Hands-Free consumer explicitly right after StartLiveSession returns (same as v051_batch4_voice_ux_test.go).
	if !core.PTTLeaseSnapshot().Active {
		pol, ok := core.ActivePolicy()
		if !ok {
			t.Fatal("expected active policy after StartLiveSession")
		}
		ch, err := mic.StartHandsFreeStream(pol.SessionID(), pol.Epoch())
		if err != nil {
			t.Fatalf("StartHandsFreeStream: %v", err)
		}
		if _, err := core.StartHandsFreeConsumer(context.Background(), ch); err != nil {
			t.Fatalf("StartHandsFreeConsumer: %v", err)
		}
	}
	if lease := core.PTTLeaseSnapshot(); !lease.Active || lease.Source != PTTSourceHandsFree {
		t.Fatalf("expected initial Hands-Free lease active, got %+v", lease)
	}
	startsBeforeUnmute, _ := mic.stats()

	app := &DesktopApp{
		Core:       core,
		QuickInput: qi,
		Dispatcher: disp,
	}
	var toggleMicCalls atomic.Int32
	qi.OnToggleMic = func() { toggleMicCalls.Add(1) }

	// Mute records Hands-Free ownership and aborts capture (idempotent on repeated mute).
	app.handleLocalMute()
	if !app.handsFreeMutedByLocalCmd.Load() {
		t.Fatal("expected handsFreeMutedByLocalCmd=true after LocalCmdMute")
	}
	if lease := core.PTTLeaseSnapshot(); lease.Active {
		t.Fatalf("expected mic lease inactive after mute, got %+v", lease)
	}
	app.handleLocalMute()
	if !app.handsFreeMutedByLocalCmd.Load() {
		t.Fatal("expected handsFreeMutedByLocalCmd to remain true on repeated mute")
	}

	// Unmute restores continuous Hands-Free capture instead of calling one-shot PTT toggle.
	app.handleLocalUnmute()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		lease := core.PTTLeaseSnapshot()
		if lease.Active && lease.Source == PTTSourceHandsFree {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if lease := core.PTTLeaseSnapshot(); !lease.Active || lease.Source != PTTSourceHandsFree {
		t.Fatalf("expected Hands-Free lease restored after unmute, got %+v", lease)
	}
	if got := toggleMicCalls.Load(); got != 0 {
		t.Fatalf("LocalCmdUnmute in Hands-Free mode must NOT call OnToggleMic, got %d calls", got)
	}
	if app.handsFreeMutedByLocalCmd.Load() {
		t.Fatal("expected handsFreeMutedByLocalCmd cleared once Hands-Free restored")
	}
	streamStarts, aborts := mic.stats()
	if streamStarts != startsBeforeUnmute+1 || aborts < 1 {
		t.Fatalf("expected streamStarts=%d aborts>=1, got starts=%d aborts=%d", startsBeforeUnmute+1, streamStarts, aborts)
	}
	pttEventMu.Lock()
	gotActive, gotSrc := lastPTTActive, lastPTTSrc
	pttEventMu.Unlock()
	if !gotActive || gotSrc != PTTSourceHandsFree {
		t.Fatalf("expected OnPTTChanged(true, PTTSourceHandsFree), got (%v, %q)", gotActive, gotSrc)
	}

	// Non-Hands-Free mode falls back to normal PTT toggle on unmute.
	cfg.Audio.HandsFreeEnabled = false
	if _, _, err := core.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig(HandsFreeEnabled=false): %v", err)
	}
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession(PTT mode): %v", err)
	}
	app.handleLocalMute()
	if app.handsFreeMutedByLocalCmd.Load() {
		t.Fatal("expected handsFreeMutedByLocalCmd=false in PTT mode")
	}
	app.handleLocalUnmute()
	if got := toggleMicCalls.Load(); got != 1 {
		t.Fatalf("expected LocalCmdUnmute fallback to OnToggleMic once in PTT mode, got %d", got)
	}
}

func TestVerifyAndApplyPlatformDeletesStaleCustomKeyPreservesConsentAndFencesSeq(t *testing.T) {
	// Verify official platforms (DeepSeek, OpenRouter, Vercel AI Gateway) never keep stale SecretKeyCustomAPIKey
	// and never fail validation when switching via verifyAndApplyOnboardingPlatform.
	// Note: official hosts are unreachable in offline unit tests, so we verify:
	//  (a) switching to PlatformCustomGateway with a non-Vercel URL tests raw custom path safely,
	//  (b) for DeepSeek/OpenRouter/Vercel, secretDeletes explicitly targets SecretKeyCustomAPIKey
	//      when tested against a fake Core / secret store + CommitPlatformBundleFromLatest.
	for _, tc := range []struct {
		name     string
		platform config.PlatformID
		wantSlot config.SecretKey
		url      string
	}{
		{"deepseek", config.PlatformDeepSeek, config.SecretKeyDeepSeekAPIKey, ""},
		{"openrouter", config.PlatformOpenRouter, config.SecretKeyOpenRouterAPIKey, ""},
		{"vercel_gateway", config.PlatformCustomGateway, config.SecretKeyVercelGatewayAPIKey, "https://ai-gateway.vercel.sh/v1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfgPath := filepath.Join(t.TempDir(), "config.json")
			cfgStore, err := config.NewStore(cfgPath)
			if err != nil {
				t.Fatalf("NewStore: %v", err)
			}
			cfg := config.DefaultConfig()
			cfg.Privacy.ConsentedAIProviders = []string{"existing-provider"}
			if err := cfgStore.Save(cfg); err != nil {
				t.Fatalf("Save: %v", err)
			}
			secrets := newFakeSecretStore()
			_ = secrets.Set(config.SecretKeyCustomAPIKey, []byte("stale-custom-secret-XYZ"))

			previewCfg, _, err := config.BuildPlatformConfigPatch(cfg, tc.platform, "", tc.url, "")
			if err != nil {
				t.Fatalf("BuildPlatformConfigPatch: %v", err)
			}
			spec, _ := config.LookupPlatform(tc.platform)
			if spec.PrimaryKey != tc.wantSlot {
				t.Fatalf("PrimaryKey=%q want %q", spec.PrimaryKey, tc.wantSlot)
			}
			// Simulate the probe reader logic used by SessionCore.testProviderConnection:
			// with primarySlot = tc.wantSlot and excludeDedicated=true, stale custom key MUST be blocked.
			pr := &probeSecretReader{
				base:       secrets,
				overlay:    map[config.SecretKey][]byte{tc.wantSlot: []byte("new-platform-secret-OK")},
				blockedKey: previewCfg.Provider.ActiveSecretKey(),
			}
			got, src, err := config.ResolveSecretWithFallback(
				pr,
				config.SecretKeyCustomAPIKey,
				config.FallbackSecretKeyForCustomPrimary(previewCfg.Provider),
			)
			if err != nil || src != tc.wantSlot || string(got) != "new-platform-secret-OK" {
				t.Fatalf("probe resolved (%q, %q, err=%v), want slot=%q new key", string(got), src, err, tc.wantSlot)
			}

			// Commit via CommitPlatformBundleFromLatest deleting SecretKeyCustomAPIKey while preserving
			// a concurrent consent revocation applied to the latest config during probe.
			core := NewSessionCore(SessionCoreOptions{
				ConfigStore: cfgStore,
				Secrets:     secrets,
			})
			defer core.Close()
			if _, err := core.SaveConfigPatch(func(c *config.Config) {
				c.Privacy.ConsentedAIProviders = nil
			}); err != nil {
				t.Fatalf("revoke consent concurrently: %v", err)
			}
			_, err = core.CommitPlatformBundleFromLatest(func(latest config.Config) (config.Config, error) {
				next, _, pErr := config.BuildPlatformConfigPatch(latest, tc.platform, "", tc.url, "")
				return next, pErr
			}, map[config.SecretKey][]byte{
				tc.wantSlot: []byte("new-platform-secret-OK"),
			}, []config.SecretKey{config.SecretKeyCustomAPIKey})
			if err != nil {
				t.Fatalf("CommitPlatformBundleFromLatest: %v", err)
			}
			if has, _ := secrets.Has(config.SecretKeyCustomAPIKey); has {
				t.Fatalf("stale SecretKeyCustomAPIKey MUST be deleted when switching to %s", tc.platform)
			}
			if has, _ := secrets.Has(tc.wantSlot); !has {
				t.Fatalf("expected new primary slot %q stored", tc.wantSlot)
			}
			if gotConsents := core.Config().Privacy.ConsentedAIProviders; len(gotConsents) != 0 {
				t.Fatalf("concurrent consent revocation was overwritten! got=%v", gotConsents)
			}
		})
	}

	// Verify generation fencing: a stale seq never overwrites Onboarding signals or commits config.
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfgStore, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	core := NewSessionCore(SessionCoreOptions{
		ConfigStore: cfgStore,
		Secrets:     newFakeSecretStore(),
	})
	defer core.Close()
	disp := NewUIDispatcher()
	defer disp.Close()
	langSig := mygoui.NewSignal(LangEN)
	onb := NewOnboardingUIState(langSig, control.DefaultOnboardingState(), control.PermissionSnapshot{})
	onb.ProbeBusy.Set(true)
	app := &DesktopApp{
		Core:       core,
		Onboarding: onb,
		Dispatcher: disp,
	}
	app.lastLang.Store(LangEN)
	app.platformVerifySeq.Store(2)
	// Stale seq=1 must be ignored completely (even on missing key validation error).
	app.verifyAndApplyOnboardingPlatform(1, config.PlatformOpenAI, "", "", "", "", "", "", nil, nil)
	flushUIDispatcher(disp, WindowRoleOnboarding)
	if !onb.ProbeBusy.Get() || onb.ProbeStatusText.Get() != "" {
		t.Fatalf("stale seq=1 mutated Onboarding state: busy=%v status=%q", onb.ProbeBusy.Get(), onb.ProbeStatusText.Get())
	}
}

func TestTextOnlyHotkeyRoutingQuickInputPTTGuardAndLocalDownloadSync(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfgStore, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderMock
	cfg.Audio.MicEnabled = false
	cfg.Share.DefaultShareMode = domain.ShareDisabled
	if err := cfgStore.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	mic := &fakeMic{}
	disp := NewUIDispatcher()
	defer disp.Close()
	langSig := mygoui.NewSignal(LangEN)
	qi := NewQuickInputStateWithLang(langSig)
	onb := NewOnboardingUIState(langSig, control.DefaultOnboardingState(), control.PermissionSnapshot{})
	lb := NewCompactLiveBarStateWithLang(langSig, 1)
	core := NewSessionCore(SessionCoreOptions{
		ConfigStore: cfgStore,
		Secrets:     newFakeSecretStore(),
		Mic:         mic,
		Permissions: fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
		ProviderBuilder: func(policy config.SessionPolicy, _ config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
			return &v051CapturePromptProvider{}, nil
		},
	})
	defer core.Close()

	app := &DesktopApp{
		Core:       core,
		QuickInput: qi,
		Onboarding: onb,
		LiveBar:    lb,
		Dispatcher: disp,
	}
	defer app.cancelCustomInstrTimer()
	defer app.cancelOrbDoneTimer()

	// 1. Text-only hotkey opens IslandSheet prompt instead of starting mic PTT,
	//    and marks Onboarding.ShortcutVerified when onboarding is visible.
	app.onboardingVisible.Store(true)
	liveShown, promptOpened := 0, 0
	app.handleTogglePTTHotkey(func() { liveShown++ }, func() { promptOpened++ })
	flushUIDispatcher(disp, WindowRoleOnboarding)
	if liveShown != 1 || promptOpened != 1 {
		t.Fatalf("expected text-only hotkey to show LiveBar & open prompt, got live=%d prompt=%d", liveShown, promptOpened)
	}
	if !onb.ShortcutVerified.Get() {
		t.Fatal("expected Onboarding.ShortcutVerified=true when hotkey fires during onboarding")
	}
	if core.PTTLeaseSnapshot().Active {
		t.Fatal("text-only hotkey must NOT acquire microphone lease")
	}

	// 2. QuickInput.OnToggleMic must NEVER commit/abort another source's active PTT lease.
	if _, err := core.SaveConfigPatch(func(c *config.Config) {
		c.Audio.MicEnabled = true
	}); err != nil {
		t.Fatalf("SaveConfigPatch(MicEnabled=true): %v", err)
	}
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession: %v", err)
	}
	liveTok, err := core.BeginPTT(PTTSourceLiveBar)
	if err != nil {
		t.Fatalf("BeginPTT(LiveBar): %v", err)
	}
	app.handleQuickInputToggleMic()
	flushUIDispatcher(disp, WindowRoleQuickInput)
	lease := core.PTTLeaseSnapshot()
	if !lease.Active || lease.Source != PTTSourceLiveBar || lease.Token != liveTok {
		t.Fatalf("QuickInput toggle hijacked LiveBar PTT lease: %+v", lease)
	}
	if qi.StatusHint.Get() == "" {
		t.Fatal("expected non-destructive hint when another control owns the mic lease")
	}

	// 3. cancelQuickInputPTT aborts ONLY QuickInput and bumps sequence guard.
	core.AbortPTT(PTTSourceLiveBar, liveTok, false)
	app.islandHandoff.BeginOpen()
	app.quickInputOpening = true
	seqBefore := app.quickInputPTTSeq
	app.cancelQuickInputPTT()
	if app.quickInputOpening || app.quickInputPTTSeq <= seqBefore || app.quickInputToken != 0 {
		t.Fatalf("cancelQuickInputPTT failed to reset in-flight state: opening=%v seq=%d/%d tok=%d",
			app.quickInputOpening, app.quickInputPTTSeq, seqBefore, app.quickInputToken)
	}

	// 4. Local download progress syncs cleanly onto Onboarding signals.
	app.syncOnboardingLocalDownload(LocalLLMSnapshot{DownloadingID: "qwen-vl", DownloadPercent: 73})
	flushUIDispatcher(disp, WindowRoleOnboarding)
	if !onb.LocalDownloadBusy.Get() || onb.LocalDownloadPct.Get() != 73 {
		t.Fatalf("unexpected Onboarding local download sync: busy=%v pct=%d", onb.LocalDownloadBusy.Get(), onb.LocalDownloadPct.Get())
	}
	app.syncOnboardingLocalDownload(LocalLLMSnapshot{DownloadingID: "", DownloadPercent: 100})
	flushUIDispatcher(disp, WindowRoleOnboarding)
	if onb.LocalDownloadBusy.Get() {
		t.Fatal("expected LocalDownloadBusy=false when DownloadingID cleared")
	}

	// 5. Orb transitions Thinking -> Speaking -> Done -> Idle.
	app.setLiveBarOrbThinking()
	flushUIDispatcher(disp, WindowRoleLiveBar)
	if lb.currentOrbState() != OrbThinking {
		t.Fatalf("expected OrbThinking, got %v", lb.currentOrbState())
	}
	app.setLiveBarOrbDone("All set")
	flushUIDispatcher(disp, WindowRoleLiveBar)
	if lb.currentOrbState() != OrbDone {
		t.Fatalf("expected OrbDone, got %v", lb.currentOrbState())
	}
	app.resetLiveBarOrb()
	flushUIDispatcher(disp, WindowRoleLiveBar)
	if lb.currentOrbState() != OrbIdle {
		t.Fatalf("expected OrbIdle after reset, got %v", lb.currentOrbState())
	}
}

type hookHandsFreeMic struct {
	fakeHandsFreeMic
	onStart func(sessionID string, epoch uint64)
}

func (m *hookHandsFreeMic) StartHandsFreeStream(sessionID string, epoch uint64) (<-chan tutor.AudioFrame, error) {
	if m.onStart != nil {
		m.onStart(sessionID, epoch)
	}
	return m.fakeHandsFreeMic.StartHandsFreeStream(sessionID, epoch)
}

type blockingConnectProvider struct {
	v051CapturePromptProvider
	onConnect func(ctx context.Context) error
}

func (p *blockingConnectProvider) Connect(ctx context.Context, pol config.SessionPolicy) error {
	if p.onConnect != nil {
		if err := p.onConnect(ctx); err != nil {
			return err
		}
	}
	return p.v051CapturePromptProvider.Connect(ctx, pol)
}

func TestCommitConfigWhileTransitioningSaveErrorNoDoubleReset(t *testing.T) {
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "config.json")
	cfgStore, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderMock
	if err := cfgStore.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	var core *SessionCore
	otherTookTransition := false
	core = NewSessionCore(SessionCoreOptions{
		ConfigStore: cfgStore,
		Secrets:     newFakeSecretStore(),
		Callbacks: SessionCoreCallbacks{
			OnIssue: func(_ control.Issue) {
				if otherTookTransition {
					return
				}
				// Right after commitConfigWhileTransitioning unlocks opMu on Save error,
				// simulate another goroutine acquiring the transitioning flag.
				core.opMu.Lock()
				core.transitioning = true
				core.opMu.Unlock()
				otherTookTransition = true
			},
		},
	})
	defer func() {
		core.opMu.Lock()
		core.transitioning = false
		core.opMu.Unlock()
		core.Close()
	}()

	// Force cfgStore.Save to fail deterministically (even if running as root).
	if err := os.Remove(cfgPath); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if err := os.Mkdir(cfgPath, 0o755); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cfgPath, "keep"), []byte("x"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	_, err = core.SaveConfigPatch(func(c *config.Config) {
		c.Audio.MicEnabled = !c.Audio.MicEnabled
	})
	if err == nil {
		t.Fatal("expected SaveConfigPatch to fail when config path is a non-empty directory")
	}
	if !otherTookTransition {
		t.Fatal("expected OnIssueChanged hook to run and claim transitioning")
	}
	core.opMu.Lock()
	stillTransitioning := core.transitioning
	core.opMu.Unlock()
	if !stillTransitioning {
		t.Fatal("commitConfigWhileTransitioning defer double-reset another goroutine's transitioning flag")
	}
}

func TestStartLiveSessionHoldsTransitioningAcrossHandsFreeAndRespectsConcurrentStop(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfgStore, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderMock
	cfg.Audio.MicEnabled = true
	cfg.Audio.HandsFreeEnabled = true
	cfg.Share.DefaultShareMode = domain.ShareDisabled
	if err := cfgStore.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Subtest A: transitioning remains true while Hands-Free stream opens.
	t.Run("holds_transitioning_during_handsfree", func(t *testing.T) {
		mic := &hookHandsFreeMic{}
		var core *SessionCore
		var sawReauthInProgress atomic.Bool
		mic.onStart = func(_ string, _ uint64) {
			if _, err := core.SaveConfigPatch(func(c *config.Config) {
				c.Audio.MicEnabled = false
			}); errors.Is(err, ErrReauthInProgress) {
				sawReauthInProgress.Store(true)
			}
		}
		core = NewSessionCore(SessionCoreOptions{
			ConfigStore: cfgStore,
			Secrets:     newFakeSecretStore(),
			Mic:         mic,
			Permissions: fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
			ProviderBuilder: func(policy config.SessionPolicy, _ config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
				return &v051CapturePromptProvider{}, nil
			},
		})
		defer core.Close()

		if err := core.StartLiveSession(context.Background()); err != nil {
			t.Fatalf("StartLiveSession: %v", err)
		}
		if !sawReauthInProgress.Load() {
			t.Fatal("expected SaveConfigPatch to fail with ErrReauthInProgress while StartLiveSession runs Hands-Free startup")
		}
		if lease := core.PTTLeaseSnapshot(); !lease.Active || lease.Source != PTTSourceHandsFree {
			t.Fatalf("expected active Hands-Free lease after StartLiveSession, got %+v", lease)
		}
	})

	// Subtest B: concurrent StopSession during Hands-Free startup suppresses SessionPhaseActive.
	t.Run("respects_concurrent_stop_during_handsfree", func(t *testing.T) {
		mic := &hookHandsFreeMic{}
		var core *SessionCore
		var emittedActive atomic.Bool
		mic.onStart = func(_ string, _ uint64) {
			core.StopSession(control.StopSourceLiveBarButton, "concurrent stop")
		}
		core = NewSessionCore(SessionCoreOptions{
			ConfigStore: cfgStore,
			Secrets:     newFakeSecretStore(),
			Mic:         mic,
			Permissions: fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
			ProviderBuilder: func(policy config.SessionPolicy, _ config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
				return &v051CapturePromptProvider{}, nil
			},
			Callbacks: SessionCoreCallbacks{
				OnPhaseChanged: func(phase control.SessionPhase, _ uint64) {
					if phase == control.SessionPhaseActive {
						emittedActive.Store(true)
					}
				},
			},
		})
		defer core.Close()

		if err := core.StartLiveSession(context.Background()); err == nil {
			t.Fatal("expected StartLiveSession to return error when stopped concurrently during Hands-Free setup")
		}
		if emittedActive.Load() {
			t.Fatal("StartLiveSession must not emit SessionPhaseActive after concurrent StopSession")
		}
		if _, active := core.ActivePolicy(); active {
			t.Fatal("expected no active policy after concurrent StopSession")
		}
		if core.PTTLeaseSnapshot().Active {
			t.Fatalf("expected no dangling mic lease after concurrent StopSession, got %+v", core.PTTLeaseSnapshot())
		}
		core.opMu.Lock()
		trans := core.transitioning
		core.opMu.Unlock()
		if trans {
			t.Fatal("expected transitioning=false after StartLiveSession exits")
		}
	})
}

func TestLiveBarBlurAndAbortPreserveGlobalToggleLease(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfgStore, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderMock
	cfg.Audio.MicEnabled = true
	cfg.Share.DefaultShareMode = domain.ShareDisabled
	if err := cfgStore.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	mic := &fakeMic{}
	disp := NewUIDispatcher()
	defer disp.Close()
	langSig := mygoui.NewSignal(LangEN)
	lb := NewCompactLiveBarStateWithLang(langSig, 1)
	core := NewSessionCore(SessionCoreOptions{
		ConfigStore: cfgStore,
		Secrets:     newFakeSecretStore(),
		Mic:         mic,
		Permissions: fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
		ProviderBuilder: func(policy config.SessionPolicy, _ config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
			return &v051CapturePromptProvider{}, nil
		},
	})
	defer core.Close()

	app := &DesktopApp{
		Core:       core,
		LiveBar:    lb,
		Dispatcher: disp,
	}
	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession: %v", err)
	}
	gTok, err := core.BeginPTT(PTTSourceGlobalToggle)
	if err != nil {
		t.Fatalf("BeginPTT(GlobalToggle): %v", err)
	}
	app.pttStateMu.Lock()
	app.toggleToken = gTok
	app.pttStateMu.Unlock()
	lb.Listening.Set(true)

	app.handleLiveBarBlur(false)
	if lease := core.PTTLeaseSnapshot(); !lease.Active || lease.Source != PTTSourceGlobalToggle || lease.Token != gTok {
		t.Fatalf("LiveBar blur aborted PTTSourceGlobalToggle lease: %+v", lease)
	}
	if !lb.Listening.Get() {
		t.Fatal("LiveBar blur cleared Listening while PTTSourceGlobalToggle owned the mic")
	}

	app.handleLiveBarAbortPTT()
	if lease := core.PTTLeaseSnapshot(); !lease.Active || lease.Source != PTTSourceGlobalToggle || lease.Token != gTok {
		t.Fatalf("LiveBar OnAbortPTT aborted PTTSourceGlobalToggle lease: %+v", lease)
	}

	app.handleInputHide()
	if lease := core.PTTLeaseSnapshot(); !lease.Active || lease.Source != PTTSourceGlobalToggle || lease.Token != gTok {
		t.Fatalf("Input hide aborted PTTSourceGlobalToggle lease: %+v", lease)
	}

	// Verify LiveBar blur DOES abort a LiveBar-owned lease.
	core.AbortPTT(PTTSourceGlobalToggle, gTok, false)
	lbTok, err := core.BeginPTT(PTTSourceLiveBar)
	if err != nil {
		t.Fatalf("BeginPTT(LiveBar): %v", err)
	}
	app.pttStateMu.Lock()
	app.liveBarToken = lbTok
	app.pttStateMu.Unlock()
	lb.Listening.Set(true)

	app.handleLiveBarBlur(false)
	if core.PTTLeaseSnapshot().Active {
		t.Fatalf("expected LiveBar blur to abort PTTSourceLiveBar lease, got %+v", core.PTTLeaseSnapshot())
	}
	if lb.Listening.Get() {
		t.Fatal("expected LiveBar blur to clear Listening when PTTSourceLiveBar owned the mic")
	}
}

func TestSwitchAIModelPreservesConcurrentConsentRevocation(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfgStore, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderOpenAI
	cfg.Share.DefaultShareMode = domain.ShareDisabled
	cfg.Privacy.ConsentedAIProviders = []string{string(config.ProviderOpenAI), string(config.ProviderGemini)}
	if err := cfgStore.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	secrets := newFakeSecretStore()
	_ = secrets.Set(config.SecretKeyOpenAIAPIKey, []byte("sk-openai-test"))
	_ = secrets.Set(config.SecretKeyGeminiAPIKey, []byte("AIza-gemini-test"))

	probeEntered := make(chan struct{})
	probeRelease := make(chan struct{})
	core := NewSessionCore(SessionCoreOptions{
		ConfigStore: cfgStore,
		Secrets:     secrets,
		Permissions: fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
		ProviderBuilder: func(policy config.SessionPolicy, _ config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
			return &blockingConnectProvider{
				onConnect: func(context.Context) error {
					close(probeEntered)
					<-probeRelease
					return nil
				},
			}, nil
		},
	})
	defer core.Close()

	disp := NewUIDispatcher()
	defer disp.Close()
	app := &DesktopApp{
		Core:       core,
		Dispatcher: disp,
		QuickInput: NewQuickInputStateWithLang(mygoui.NewSignal(LangEN)),
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		app.switchAIModel("gemini_4_live", nil, nil, nil)
	}()

	select {
	case <-probeEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for switchAIModel provider probe")
	}

	// Revoke all consents while switchAIModel's probe is in flight.
	if _, err := core.RevokeAllThirdPartyAIConsents(); err != nil {
		t.Fatalf("RevokeAllThirdPartyAIConsents: %v", err)
	}
	close(probeRelease)
	<-done

	after := core.Config()
	if after.Provider.Active != config.ProviderGemini {
		t.Fatalf("expected active provider gemini after switchAIModel, got %q", after.Provider.Active)
	}
	if len(after.Privacy.ConsentedAIProviders) != 0 {
		t.Fatalf("switchAIModel clobbered concurrent consent revocation in memory: %v", after.Privacy.ConsentedAIProviders)
	}
	diskCfg, err := cfgStore.Load()
	if err != nil {
		t.Fatalf("cfgStore.Load: %v", err)
	}
	if len(diskCfg.Config.Privacy.ConsentedAIProviders) != 0 {
		t.Fatalf("switchAIModel clobbered concurrent consent revocation on disk: %v", diskCfg.Config.Privacy.ConsentedAIProviders)
	}
}

func TestIsVercelAIGatewayURL(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"https://ai-gateway.vercel.sh/v1", true},
		{"https://ai-gateway.vercel.sh:443/v1", true},
		{"HTTPS://AI-GATEWAY.VERCEL.SH:443/v1", true},
		{"http://ai-gateway.vercel.sh/v1", false},
		{"https://ai-gateway.vercel.sh:8443/v1", false},
		{"https://evil.example/v1", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := isVercelAIGatewayURL(tc.raw); got != tc.want {
			t.Errorf("isVercelAIGatewayURL(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestResumePausedSessionDoesNotEmitAfterEpochRevoke(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfgStore, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderMock
	cfg.Share.DefaultShareMode = domain.ShareDisabled
	if err := cfgStore.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	var idleCount atomic.Int32
	core := NewSessionCore(SessionCoreOptions{
		ConfigStore: cfgStore,
		Secrets:     newFakeSecretStore(),
		Permissions: fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
		ProviderBuilder: func(policy config.SessionPolicy, _ config.SecretReader, _ *control.SessionBudget) (realtime.Provider, error) {
			return &v051CapturePromptProvider{}, nil
		},
		Callbacks: SessionCoreCallbacks{
			OnPhaseChanged: func(phase control.SessionPhase, _ uint64) {
				if phase == control.SessionPhaseIdle {
					idleCount.Add(1)
				}
			},
		},
	})
	defer core.Close()

	if err := core.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession: %v", err)
	}
	core.InterruptReply(control.StopSourceLiveBarButton, "pause")
	core.StopSession(control.StopSourceLiveBarButton, "stop")

	resumed, err := core.ResumePausedSession()
	if err != nil || resumed {
		t.Fatalf("expected (false, nil) after stop, got (%v, %v)", resumed, err)
	}
	if idleCount.Load() != 0 {
		t.Fatalf("expected no SessionPhaseIdle emitted after stop, got %d", idleCount.Load())
	}
}

func TestProviderSelectionSeqLocalApplyClearsCLIAndPersistsLoopbackURLs(t *testing.T) {
	if buildflags.IsStoreBuild() {
		t.Skip("CLI bridge & embedded local download are direct-build only")
	}
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfgStore, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	initCfg := config.DefaultConfig()
	initCfg.Planner.CLIBridge = config.CLIBridgeCodex
	initCfg.Planner.CLIBridgeModel = "gpt-5.4-codex"
	initCfg.Planner.CLIBridgeTier2OptIn = true
	if err := cfgStore.Save(initCfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	core := NewSessionCore(SessionCoreOptions{
		ConfigStore: cfgStore,
		Secrets:     newFakeSecretStore(),
	})
	defer core.Close()
	disp := NewUIDispatcher()
	defer disp.Close()
	langSig := mygoui.NewSignal(LangEN)
	onb := NewOnboardingUIState(langSig, control.DefaultOnboardingState(), control.PermissionSnapshot{})
	st := NewSettingsState(langSig, initCfg, false, nil)
	app := &DesktopApp{
		Core:       core,
		Onboarding: onb,
		Settings:   st,
		Dispatcher: disp,
	}
	app.lastLang.Store(LangEN)

	// 1. Late CLI probe captured before a Cloud/Local switch MUST NOT overwrite committed config.
	staleCLISeq := app.cliProbeSeq.Add(1)
	staleSelSeq := app.providerSelectionSeq.Load()
	_ = app.nextProviderSelectionSeq()
	app.commitVerifiedCLIBridgeSelectionWithGen(staleCLISeq, staleSelSeq, OnboardingCLIAgent{
		ID: "claude", DisplayName: "Claude Code", Tier: 1, Installed: true, ReadOnlyVerified: true,
	}, false, "claude-opus-4", nil)
	if got := core.Config().Planner.CLIBridge; got != config.CLIBridgeCodex {
		t.Fatalf("stale CLI commit overwrote Planner.CLIBridge to %q", got)
	}

	// 2. Embedded local apply clears Planner.CLIBridge, CLIBridgeModel, CLIBridgeTier2OptIn.
	st.LocalLLM.OnRefreshStatus = func(context.Context) (LocalLLMSnapshot, error) {
		return LocalLLMSnapshot{
			RuntimeInstalled: true,
			DownloadedModels: []string{config.DefaultLocalModelID},
		}, nil
	}
	app.applyOnboardingLocalBackend(string(config.LocalRuntimeEmbedded), "", "", config.DefaultOllamaVisionModel, nil, nil)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		flushUIDispatcher(disp, WindowRoleOnboarding, WindowRoleSettings)
		c := core.Config()
		if c.LocalLLM.Enabled && c.LocalLLM.RuntimeMode == config.LocalRuntimeEmbedded {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	embCfg := core.Config()
	if embCfg.Planner.Enabled || embCfg.Planner.CLIBridge != config.CLIBridgeNone || embCfg.Planner.CLIBridgeModel != "" || embCfg.Planner.CLIBridgeTier2OptIn {
		t.Fatalf("embedded local apply did not clear CLI bridge: %+v", embCfg.Planner)
	}

	// 3. External Ollama & LM Studio custom loopback URLs clear CLI bridge AND persist in cfg.LocalLLM + survive ApplyProfile.
	ollamaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": "qwen3-vl:4b"}}})
	}))
	defer ollamaSrv.Close()
	ollamaBase := strings.TrimRight(ollamaSrv.URL, "/") + "/v1"

	if _, err := core.SaveConfigPatch(func(c *config.Config) {
		c.Planner.CLIBridge = config.CLIBridgeCodex
		c.Planner.CLIBridgeModel = "gpt-5.4-codex"
		c.Planner.CLIBridgeTier2OptIn = true
	}); err != nil {
		t.Fatalf("seed CLI bridge: %v", err)
	}
	app.applyOnboardingLocalBackend(string(config.LocalRuntimeOllama), ollamaBase, "", "qwen3-vl:4b", nil, nil)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		flushUIDispatcher(disp, WindowRoleOnboarding, WindowRoleSettings)
		c := core.Config()
		if c.LocalLLM.RuntimeMode == config.LocalRuntimeOllama && c.LocalLLM.OllamaBaseURL == ollamaBase {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	olCfg := core.Config()
	if olCfg.LocalLLM.OllamaBaseURL != ollamaBase || olCfg.Provider.CustomBaseURL != ollamaBase {
		t.Fatalf("Ollama custom URL not persisted: local=%q provider=%q want=%q", olCfg.LocalLLM.OllamaBaseURL, olCfg.Provider.CustomBaseURL, ollamaBase)
	}
	if olCfg.Planner.Enabled || olCfg.Planner.CLIBridge != config.CLIBridgeNone || olCfg.Planner.CLIBridgeModel != "" || olCfg.Planner.CLIBridgeTier2OptIn {
		t.Fatalf("external Ollama apply did not clear CLI bridge: %+v", olCfg.Planner)
	}
	olProf := config.ApplyProfile(olCfg, config.ProfileLocalPrivacy)
	if olProf.LocalLLM.OllamaBaseURL != ollamaBase || olProf.Provider.CustomBaseURL != ollamaBase {
		t.Fatalf("ApplyProfile dropped custom Ollama URL: local=%q provider=%q", olProf.LocalLLM.OllamaBaseURL, olProf.Provider.CustomBaseURL)
	}

	lmsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "qwen3-vl:4b"}}})
	}))
	defer lmsSrv.Close()
	lmsBase := strings.TrimRight(lmsSrv.URL, "/") + "/v1"
	app.applyOnboardingLocalBackend(string(config.LocalRuntimeLMStudio), lmsBase, "", "qwen3-vl:4b", nil, nil)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		flushUIDispatcher(disp, WindowRoleOnboarding, WindowRoleSettings)
		c := core.Config()
		if c.LocalLLM.RuntimeMode == config.LocalRuntimeLMStudio && c.LocalLLM.LMStudioBaseURL == lmsBase {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	lmsCfg := core.Config()
	if lmsCfg.LocalLLM.LMStudioBaseURL != lmsBase || lmsCfg.Provider.CustomBaseURL != lmsBase {
		t.Fatalf("LM Studio custom URL not persisted: local=%q provider=%q want=%q", lmsCfg.LocalLLM.LMStudioBaseURL, lmsCfg.Provider.CustomBaseURL, lmsBase)
	}
	lmsProf := config.ApplyProfile(lmsCfg, config.ProfileLocalPrivacy)
	if lmsProf.LocalLLM.LMStudioBaseURL != lmsBase || lmsProf.Provider.CustomBaseURL != lmsBase {
		t.Fatalf("ApplyProfile dropped custom LM Studio URL: local=%q provider=%q", lmsProf.LocalLLM.LMStudioBaseURL, lmsProf.Provider.CustomBaseURL)
	}

	// 4. QuickSettings missing-key jump resets model/draft via setOnboardingPlatform and routes multi-model platforms properly.
	onb.SelectedModel.Set("stale-model")
	onb.CustomModelDraft.Set("stale-draft")
	setOnboardingPlatform(onb, config.PlatformBailian)
	onb.ChooseAISubview.Set(onboardingSubviewForPlatform(config.PlatformBailian))
	if onb.ChooseAISubview.Get() != "multi_platform" || onb.CustomModelDraft.Get() != "" || onb.SelectedModel.Get() != firstPlatformPreset(config.PlatformBailian) {
		t.Fatalf("multi-model jump state mismatch: subview=%q model=%q draft=%q", onb.ChooseAISubview.Get(), onb.SelectedModel.Get(), onb.CustomModelDraft.Get())
	}
	setOnboardingPlatform(onb, config.PlatformGemini)
	onb.ChooseAISubview.Set(onboardingSubviewForPlatform(config.PlatformGemini))
	if onb.ChooseAISubview.Get() != "apikey" || onb.SelectedModel.Get() != firstPlatformPreset(config.PlatformGemini) {
		t.Fatalf("single-API jump state mismatch: subview=%q model=%q", onb.ChooseAISubview.Get(), onb.SelectedModel.Get())
	}

	// 5. Embedded background download completion (busy -> idle with model downloaded) unlocks ProviderReady.
	onb.SelectedLocalBackend.Set(string(config.LocalRuntimeEmbedded))
	onb.SelectedLocalModel.Set(config.DefaultOllamaVisionModel)
	onb.CustomLocalModelDraft.Set("")
	onb.ProviderReady.Set(false)
	onb.LocalStatusText.Set("")
	onb.LocalStatusError.Set(true)
	dlSel := app.nextProviderSelectionSeq()
	app.onboardingLocalDLSeq.Store(dlSel)
	app.syncOnboardingLocalDownload(LocalLLMSnapshot{DownloadingID: config.DefaultLocalModelID, DownloadPercent: 45})
	flushUIDispatcher(disp, WindowRoleOnboarding)
	if !onb.LocalDownloadBusy.Get() || onb.ProviderReady.Get() {
		t.Fatalf("expected busy=true ready=false during download, got busy=%v ready=%v", onb.LocalDownloadBusy.Get(), onb.ProviderReady.Get())
	}
	app.syncOnboardingLocalDownload(LocalLLMSnapshot{DownloadingID: "", DownloadPercent: 100, DownloadedModels: []string{config.DefaultLocalModelID}})
	flushUIDispatcher(disp, WindowRoleOnboarding)
	if onb.LocalDownloadBusy.Get() || !onb.ProviderReady.Get() || onb.LocalStatusError.Get() || !strings.Contains(onb.LocalStatusText.Get(), config.DefaultOllamaVisionModel) {
		t.Fatalf("expected download completion to unlock ProviderReady: busy=%v ready=%v err=%v status=%q",
			onb.LocalDownloadBusy.Get(), onb.ProviderReady.Get(), onb.LocalStatusError.Get(), onb.LocalStatusText.Get())
	}

	// Switching away from embedded (or bumping providerSelectionSeq) must prevent late completion from unlocking.
	onb.ProviderReady.Set(false)
	onb.SelectedLocalBackend.Set(string(config.LocalRuntimeOllama))
	app.syncOnboardingLocalDownload(LocalLLMSnapshot{DownloadingID: config.DefaultLocalModelID, DownloadPercent: 50})
	flushUIDispatcher(disp, WindowRoleOnboarding)
	app.syncOnboardingLocalDownload(LocalLLMSnapshot{DownloadingID: "", DownloadPercent: 100, DownloadedModels: []string{config.DefaultLocalModelID}})
	flushUIDispatcher(disp, WindowRoleOnboarding)
	if onb.ProviderReady.Get() {
		t.Fatal("late embedded download completion must not unlock ProviderReady after switching to Ollama")
	}
}
