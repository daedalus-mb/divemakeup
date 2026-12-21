package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"io"
	"log/slog"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	customprov "github.com/web-casa/divemakeup/internal/adapters/realtime/custom"
	doubaoprov "github.com/web-casa/divemakeup/internal/adapters/realtime/doubao"
	"github.com/web-casa/divemakeup/internal/adapters/realtime/gemini"
	mockprov "github.com/web-casa/divemakeup/internal/adapters/realtime/mock"
	openaiprov "github.com/web-casa/divemakeup/internal/adapters/realtime/openai"
	"github.com/web-casa/divemakeup/internal/adapters/realtime/qwen"
	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/decision"
	"github.com/web-casa/divemakeup/internal/decision/grounding"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
	"github.com/web-casa/divemakeup/internal/media"
	"github.com/web-casa/divemakeup/internal/media/speech"
	"github.com/web-casa/divemakeup/internal/platform/observe"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
	"github.com/web-casa/divemakeup/internal/skills"
	"github.com/web-casa/divemakeup/internal/telemetry"
)

var (
	// ErrReauthInProgress rejects concurrent session starts or config saves while a session
	// transition (start or sensitive-settings reauthorization teardown) is in progress (Pi P1-2, P1-3).
	ErrReauthInProgress = errors.New("session: lifecycle transition or reauthorization in progress")

	// ErrPTTLeaseConflict reports a second PTT source attempting capture while another source owns the lease.
	ErrPTTLeaseConflict = errors.New("session: another push-to-talk source currently holds the mic lease")

	// ErrSessionNotActive reports an attempt to record or submit a turn with no active session.
	ErrSessionNotActive = errors.New("session: no active tutor session")

	// ErrPTTBlockedSafety reports a PTT start or commit blocked fail-closed by permissions, timeout, safety pause, or budget.
	ErrPTTBlockedSafety = errors.New("session: push-to-talk blocked by safety, timeout, permission, or budget gate")
)

// PTTSource identifies the exclusive owner of an active push-to-talk microphone lease (Pi P1-2, ZCode P1-2).
type PTTSource string

const (
	PTTSourceNone         PTTSource = ""
	PTTSourceLiveBar      PTTSource = "livebar_hold"
	PTTSourceGlobalToggle PTTSource = "global_toggle"
	PTTSourceQuickInput   PTTSource = "quick_input"
	PTTSourceSettings     PTTSource = "settings"
	PTTSourceHandsFree    PTTSource = "hands_free"
	PTTSourceAny          PTTSource = "any" // Used strictly by authoritative Stop/Safety abort paths.
)

// MicLeaseMode distinguishes PTT capture vs continuous Hands-Free awake/sleeping leases
// under SessionCore's unified MicArbiter (v0.5.1 Batch 4.1, Codex P0-1).
type MicLeaseMode uint8

const (
	MicModeNone MicLeaseMode = iota
	MicModePTT
	MicModeHandsFreeAwake
	MicModeHandsFreeSleeping
)

// PTTLease models single-owner microphone capture ownership with frozen watchdog duration
// and monotonic CaptureGen revocation fencing.
type PTTLease struct {
	Active        bool
	Source        PTTSource
	Mode          MicLeaseMode
	SessionID     string
	Epoch         uint64
	CaptureGen    uint64
	Token         uint64
	MaxDuration   time.Duration
	StartedAt     time.Time
	watchdogArmed bool
}

// DetailedObserver captures physical frames while reporting OS exclusion and self-pollution state
// to drive ExclusionHealthMachine cleanly across both production and marker-probe modes (Pi P0-1).
type DetailedObserver interface {
	CaptureDetailed(ctx context.Context, req ports.CaptureRequest) (observe.CaptureOutcome, error)
	DisplayRevision() uint64
	Close() error
}

// MicCaptureHandle abstracts read-only microphone capture so SessionCore tests deterministically
// without host audio hardware. Start binds capture-time SessionID and Epoch provenance directly
// onto every emitted tutor.AudioFrame (Pi P1-1).
type MicCaptureHandle interface {
	Start(sessionID string, epoch uint64) error
	StopAndCommit() ([]tutor.AudioFrame, error)
	Abort()
	Close() error
}

// HandsFreeStreamHandle is an optional interface implemented by production microphone adapters
// (e.g. mygoMicAdapter) to stream continuous 20ms PCM16LE frames into SessionCore's unified
// MicArbiter + SleepWake + EchoGate consumer when HandsFreeEnabled is opted in (v0.5.1 Codex P1).
type HandsFreeStreamHandle interface {
	StartHandsFreeStream(sessionID string, epoch uint64) (<-chan tutor.AudioFrame, error)
}

// PermissionInspector queries M1-only permissions (Screen Recording + optional Mic) without MyGo coupling.
type PermissionInspector interface {
	CheckAll() (control.PermissionSnapshot, error)
}

// ProviderBuilder constructs a realtime.Provider for a frozen SessionPolicy.
type ProviderBuilder func(policy config.SessionPolicy, secrets config.SecretReader, budget *control.SessionBudget) (realtime.Provider, error)

// SessionCoreCallbacks bridges pure-Go SessionCore state transitions onto UI dispatchers or tests.
type SessionCoreCallbacks struct {
	OnIssue                        func(iss control.Issue)
	OnIssueCleared                 func()
	OnPhaseChanged                 func(phase control.SessionPhase, epoch uint64)
	OnPTTChanged                   func(active bool, source PTTSource)
	OnTranscriptDelta              func(epoch uint64, turnID, text string)
	OnTranscriptDone               func(epoch uint64, turnID, text string)
	OnUserTranscript               func(epoch uint64, turnID, text string)
	OnDegradedNotice               func(notice tutor.DegradedNotice)
	OnShortUtterance               func(transcript string)
	OnEmptyUtterance               func()
	OnSandboxVerified              func(res tutor.SandboxResult)
	OnAIConsentRequired            func(missing []ThirdPartyAIProviderInfo)
	OnPrepareLiveCaptureProtection func(active bool) bool
	OnAudioDuck                    func(ducked bool, gain float32)
	OnHonestActionNotice           func(notice string)
}

// SessionCoreOptions configures the pure-Go, zero-MyGo M1 Tutor session orchestrator.
type SessionCoreOptions struct {
	ConfigStore       *config.Store
	OnboardingStore   *config.OnboardingStore
	Secrets           config.SecretStore
	Observer          DetailedObserver
	Mic               MicCaptureHandle
	Audio             tutor.AudioSink
	PlaybackClock     *media.PlaybackClock
	PlaybackRef       *media.PlaybackReference
	Permissions       PermissionInspector
	ProviderBuilder   ProviderBuilder
	OverlayManager    *OverlayManager
	Epochs            *domain.EpochController
	State             *control.StateMachine
	ExclusionHealth   *privacy.ExclusionHealthMachine
	Logger            *slog.Logger
	HostOS            string // Defaults to runtime.GOOS; injectable for cross-OS unit tests.
	MarkerEnabled     bool
	Callbacks         SessionCoreCallbacks
	NowFn             func() time.Time
	IdleCheckInterval time.Duration // Defaults to 5s; injectable for deterministic idle-timeout tests.
}

// SessionCore encapsulates ALL pure-Go M1 session orchestration (Zero-MyGo dependencies):
//   - Full lifecycle transition gate serializing StartLiveSession / StartSandboxSession / SaveConfig / SaveAPIKey
//   - Single-owner PTTLease + atomic hard-duration CommitPTT check & abort-only Global Toggle watchdog
//   - Production ExclusionHealth closed loop via DetailedObserver
//   - Multi-display topology disappearance fail-closed stop + re-verification + non-blocking async close
//   - Onboarding state machine + bounded TCC restart + rollback-safe persistence + 3 offline sandboxes
//   - Optional hands-free EnergyVAD + EchoGate processing loop
type SessionCore struct {
	cfgStore          *config.Store
	onbStore          *config.OnboardingStore
	secrets           config.SecretStore
	observer          DetailedObserver
	mic               MicCaptureHandle
	audio             tutor.AudioSink
	clock             *media.PlaybackClock
	playbackRef       *media.PlaybackReference
	echoGate          *media.EchoGate
	permissions       PermissionInspector
	buildProv         ProviderBuilder
	overlays          *OverlayManager
	epochs            *domain.EpochController
	state             *control.StateMachine
	exclHealth        *privacy.ExclusionHealthMachine
	logger            *slog.Logger
	hostOS            string
	markerOn          bool
	cb                SessionCoreCallbacks
	nowFn             func() time.Time
	idleCheckInterval time.Duration

	// opMu + transitioning serialize ALL session lifecycle mutations (Start/Reauth/SaveConfig/SaveAPIKey)
	// so concurrent starts or saves can NEVER leak dual providers or start with stale authorization (Pi P1-2).
	opMu          sync.Mutex
	transitioning bool
	stopSeq       atomic.Uint64
	startGen      uint64
	startCancel   context.CancelFunc // cancels any in-flight StartLiveSession on StopSession/Close (guarded by opMu)
	// overlaySyncMu serializes OverlayManager.SetSharingActive* calls strictly outside opMu.
	// Invariant: NEVER hold opMu and overlaySyncMu simultaneously, and NEVER acquire overlaySyncMu inside mygo.RunOnMain.
	overlaySyncMu            sync.Mutex
	sharingStateGen          atomic.Uint64
	cfg                      config.Config
	decisionRouter           *decision.Router
	onboarding               *control.OnboardingMachine
	activeEngine             *tutor.TutorEngine
	activePolicy             *config.SessionPolicy
	activeResolvedSecretSlot config.SecretKey
	activeTranscriptCap      realtime.UserTranscriptCapability
	activeSandboxID          string
	prevTargetRect           domain.Rect
	prevTargetWin            domain.WindowIdentity
	liveDisplays             []tutor.OverlayGeometry
	warnThrottleMu           sync.Mutex
	warnLastLogged           map[string]time.Time
	axRunnerMu               sync.Mutex
	axRunner                 *observe.BoundedAXRunner
	sessionSeq               atomic.Uint64
	consentRev               atomic.Uint64
	replayVisible            atomic.Bool
	effectiveLang            atomic.Value // Stores concrete Language for AI Tutor response language (Issue #11).
	closed                   bool
	closeWg                  sync.WaitGroup

	pttMu                 sync.Mutex
	pttLease              PTTLease
	pttTokenSeq           uint64
	captureGenSeq         uint64
	pttWatchdog           *time.Timer
	pttWatchdogSeq        uint64
	lastCutRevokedSession string
	hfCancel              context.CancelFunc
	idleCancel            context.CancelFunc

	hfMu             sync.Mutex
	hfFrames         []tutor.AudioFrame
	hfEpoch          uint64
	sleepWake        *media.SleepWakeController
	ledger           *tutor.SessionLedger
	scheduler        *tutor.PoliteScheduler
	decisionLog      *tutor.DecisionLogger
	turnJudge        tutor.TurnJudge
	utteranceSeq     atomic.Uint64
	privacyPaused    atomic.Bool
	lastActivityNano atomic.Int64
	hfLoopWg         sync.WaitGroup

	// Ephemeral, in-memory-only runtime endpoint/token for managed local SenseVoice-Small STT.
	// NEVER persisted to config files or emitted in logs.
	localSTTMu      sync.RWMutex
	localSTTBaseURL string
	localSTTModelID string
	localSTTToken   []byte
	// Track cumulative TutorEngine usage deltas recorded into DefaultSessionCostTracker.
	costDeltaMu sync.Mutex
	costLastIn  int64
	costLastOut int64
	costLastAud int64
	costLastImg int64
	costSessID  string
}

func resolveLoopbackToken(localCfg config.LocalLLMConfig, rawURL string, secrets config.SecretReader) ([]byte, error) {
	var getFn func(config.SecretKey) ([]byte, error)
	if secrets != nil {
		getFn = secrets.Get
	}
	return config.ResolveLocalTokenForURL(localCfg, "", rawURL, getFn)
}

// ReadLocalToken reads ONLY an isolated external-local Bearer token slot (Lemonade / oMLX) for
// loopback model discovery. Cloud secret keys are strictly rejected. Callers MUST zero returned bytes.
func (c *SessionCore) ReadLocalToken(slot config.SecretKey) ([]byte, error) {
	if slot != config.SecretKeyLocalLemonadeAPIKey && slot != config.SecretKeyLocalOMLXAPIKey {
		return nil, config.ErrInvalidSecretKey
	}
	if c == nil || c.secrets == nil {
		return nil, config.ErrSecretNotFound
	}
	return c.secrets.Get(slot)
}

// DefaultProviderBuilder constructs the verified read-only provider (mock, qwen, gemini, openai, or custom).
func DefaultProviderBuilder(policy config.SessionPolicy, secrets config.SecretReader, budget *control.SessionBudget) (realtime.Provider, error) {
	return defaultProviderBuilderWithSTTOverride(policy, secrets, budget, "", "", nil)
}

func defaultProviderBuilderWithSTTOverride(
	policy config.SessionPolicy,
	secrets config.SecretReader,
	budget *control.SessionBudget,
	localSTTBaseURL string,
	localSTTModelID string,
	localSTTTokenFn func() ([]byte, error),
) (realtime.Provider, error) {
	langDirective := TutorLanguageDirective(policy.ResponseLanguage())
	switch policy.Provider() {
	case config.ProviderMock:
		return mockprov.NewProvider(mockprov.Options{
			Language: policy.ResponseLanguage(),
		}), nil
	case config.ProviderQwen:
		if secrets == nil {
			return nil, config.ErrSecretStoreUnsupported
		}
		return qwen.NewProvider(qwen.Options{
			Secrets:           secrets,
			Budget:            budget,
			LanguageDirective: langDirective,
		})
	case config.ProviderGemini:
		if secrets == nil {
			return nil, config.ErrSecretStoreUnsupported
		}
		return gemini.NewProvider(gemini.Options{
			Secrets:           secrets,
			Budget:            budget,
			LanguageDirective: langDirective,
		})
	case config.ProviderOpenAI:
		if secrets == nil {
			return nil, config.ErrSecretStoreUnsupported
		}
		return openaiprov.NewProvider(openaiprov.Options{
			Secrets:           secrets,
			Budget:            budget,
			LanguageDirective: langDirective,
		})
	case config.ProviderDoubao:
		if secrets == nil {
			return nil, config.ErrSecretStoreUnsupported
		}
		return doubaoprov.NewProvider(doubaoprov.Options{
			Secrets:           secrets,
			Budget:            budget,
			LanguageDirective: langDirective,
		})
	case config.ProviderCustom:
		if secrets == nil {
			if policy.CustomAPIKeyOptional() || config.IsKeylessLocalEndpoint(policy.Endpoint(), policy.AllowLANPlaintextHTTP()) {
				secrets = config.NewMemorySecretStore()
			} else {
				return nil, config.ErrSecretStoreUnsupported
			}
		}
		spCfg := policy.Speech()
		localCfg := policy.LocalLLM()
		customHost := normalizedHostFromURL(policy.Endpoint())
		var sttClient speech.Transcriber
		if spCfg.CanTranscribeAudio() {
			if spCfg.EffectiveSTTProvider() == config.SpeechSTTLocalSenseVoice && strings.TrimSpace(localSTTBaseURL) != "" {
				model := strings.TrimSpace(localSTTModelID)
				if model == "" {
					model = spCfg.STTModel
				}
				if model == "" {
					model = config.DefaultLocalSTTModelID
				}
				if c, err := speech.NewSTTClient(speech.STTConfig{
					BaseURL:               strings.TrimSpace(localSTTBaseURL),
					AllowLANPlaintextHTTP: false,
					Model:                 model,
					APIKeyFunc:            localSTTTokenFn,
				}); err == nil {
					sttClient = c
				}
			} else if strings.TrimSpace(spCfg.STTBaseURL) != "" {
				sttHost := normalizedHostFromURL(spCfg.STTBaseURL)
				if c, err := speech.NewSTTClient(speech.STTConfig{
					BaseURL:               spCfg.STTBaseURL,
					AllowLANPlaintextHTTP: policy.AllowLANPlaintextHTTP(),
					Model:                 spCfg.STTModel,
					APIKeyFunc: func() ([]byte, error) {
						if config.IsLoopbackEndpoint(spCfg.STTBaseURL) {
							return resolveLoopbackToken(localCfg, spCfg.STTBaseURL, secrets)
						}
						var fallbacks []config.SecretKey
						if vf := config.VendorFallbackSecretKeyForURL(spCfg.STTBaseURL); vf != "" {
							fallbacks = append(fallbacks, vf)
						}
						// Pi P1-2: ONLY reuse Custom primary key if host strictly matches (never leak cross-vendor keys!).
						if customHost != "" && sttHost == customHost {
							fallbacks = append(fallbacks, config.SecretKeyCustomAPIKey)
						}
						k, _, err := config.ResolveSecretWithFallback(secrets, config.SecretKeySTTAPIKey, fallbacks...)
						return k, err
					},
				}); err == nil {
					sttClient = c
				}
			}
		}
		var ttsClient *speech.TTSClient
		if spCfg.TTSEnabled && spCfg.EffectiveTTSProvider() != config.SpeechTTSNone && strings.TrimSpace(spCfg.TTSBaseURL) != "" {
			ttsHost := normalizedHostFromURL(spCfg.TTSBaseURL)
			if c, err := speech.NewTTSClient(speech.TTSConfig{
				BaseURL:               spCfg.TTSBaseURL,
				AllowLANPlaintextHTTP: policy.AllowLANPlaintextHTTP(),
				Model:                 spCfg.TTSModel,
				Voice:                 spCfg.TTSVoice,
				Speed:                 spCfg.TTSSpeed,
				APIKeyFunc: func() ([]byte, error) {
					if config.IsLoopbackEndpoint(spCfg.TTSBaseURL) {
						return resolveLoopbackToken(localCfg, spCfg.TTSBaseURL, secrets)
					}
					var fallbacks []config.SecretKey
					if vf := config.VendorFallbackSecretKeyForURL(spCfg.TTSBaseURL); vf != "" {
						fallbacks = append(fallbacks, vf)
					}
					// Pi P1-2: ONLY reuse Custom primary key if host strictly matches.
					if customHost != "" && ttsHost == customHost {
						fallbacks = append(fallbacks, config.SecretKeyCustomAPIKey)
					}
					k, _, err := config.ResolveSecretWithFallback(secrets, config.SecretKeyTTSAPIKey, fallbacks...)
					return k, err
				},
			}); err == nil {
				ttsClient = c
			}
		}
		if fb := config.VendorFallbackSecretKeyForURL(policy.Endpoint()); fb != "" {
			secrets = primaryFallbackSecretReader{
				base:      secrets,
				primary:   config.SecretKeyCustomAPIKey,
				fallbacks: []config.SecretKey{fb},
			}
		}
		return customprov.NewProvider(customprov.Options{
			Secrets:               secrets,
			Budget:                budget,
			LanguageDirective:     langDirective,
			DisableThinking:       policy.DisableThinking(),
			ReasoningEffort:       policy.ReasoningEffort(),
			LocalLLM:              localCfg,
			STT:                   sttClient,
			TTS:                   ttsClient,
			ConfirmShortUtterance: spCfg.ConfirmShortUtterance,
		})
	default:
		return nil, fmt.Errorf("session: unsupported provider %q", policy.Provider())
	}
}

type primaryFallbackSecretReader struct {
	base      config.SecretReader
	primary   config.SecretKey
	fallbacks []config.SecretKey
}

func (r primaryFallbackSecretReader) Get(key config.SecretKey) ([]byte, error) {
	if key == r.primary && len(r.fallbacks) > 0 {
		k, _, err := config.ResolveSecretWithFallback(r.base, key, r.fallbacks...)
		return k, err
	}
	return r.base.Get(key)
}

func (r primaryFallbackSecretReader) Has(key config.SecretKey) (bool, error) {
	if key == r.primary && len(r.fallbacks) > 0 {
		ok, _, err := config.HasSecretWithFallback(r.base, key, r.fallbacks...)
		return ok, err
	}
	return r.base.Has(key)
}

type probeSecretReader struct {
	base       config.SecretReader
	overlay    map[config.SecretKey][]byte
	blockedKey config.SecretKey
}

func (p *probeSecretReader) Get(key config.SecretKey) ([]byte, error) {
	if raw, ok := p.overlay[key]; ok {
		return bytes.Clone(raw), nil
	}
	if p.blockedKey != "" && key == p.blockedKey {
		return nil, config.ErrSecretNotFound
	}
	if p.base == nil {
		return nil, config.ErrSecretNotFound
	}
	return p.base.Get(key)
}

func (p *probeSecretReader) Has(key config.SecretKey) (bool, error) {
	if raw, ok := p.overlay[key]; ok {
		return len(raw) > 0, nil
	}
	if p.blockedKey != "" && key == p.blockedKey {
		return false, nil
	}
	if p.base == nil {
		return false, nil
	}
	return p.base.Has(key)
}

func (p *probeSecretReader) zero() {
	for k, v := range p.overlay {
		config.ZeroBytes(v)
		delete(p.overlay, k)
	}
}

// NewSessionCore builds a ready pure-Go SessionCore from opts.
func NewSessionCore(opts SessionCoreOptions) *SessionCore {
	nowFn := opts.NowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	hostOS := strings.TrimSpace(opts.HostOS)
	if hostOS == "" {
		hostOS = runtime.GOOS
	}
	epochs := opts.Epochs
	if epochs == nil {
		epochs = domain.NewEpochController()
	}
	initialEpoch := epochs.Current()
	sm := opts.State
	if sm == nil {
		sm = control.NewStateMachine(initialEpoch)
	}
	overlays := opts.OverlayManager
	if overlays == nil {
		overlays = NewOverlayManager(initialEpoch, opts.MarkerEnabled)
	}
	exclHealth := opts.ExclusionHealth
	if exclHealth == nil {
		exclHealth = privacy.NewExclusionHealthMachine(nowFn)
	}
	buildProv := opts.ProviderBuilder
	if buildProv == nil {
		buildProv = DefaultProviderBuilder
	}

	cfg := config.DefaultConfig()
	if opts.ConfigStore != nil {
		if res, err := opts.ConfigStore.Load(); err == nil {
			cfg = res.Config
		} else {
			logger.Warn("config load failed, falling back to safe defaults", "err", err)
		}
	}

	onbState := control.DefaultOnboardingState()
	if opts.OnboardingStore != nil {
		if loaded, _, err := opts.OnboardingStore.Load(); err == nil {
			onbState = loaded
		} else {
			logger.Warn("onboarding store load failed, using default state", "err", err)
		}
	}
	onb := control.NewOnboardingMachine(onbState, nowFn)

	clk := opts.PlaybackClock
	if clk == nil {
		clk = media.NewPlaybackClock(initialEpoch, media.DefaultMixerLatency, media.DefaultEchoTailSuppression, nowFn)
	}
	gateCfg := media.DefaultEchoGateConfig()
	gateCfg.Route = toMediaRoute(cfg.Audio.OutputRoute)
	gateCfg.PlaybackRef = opts.PlaybackRef
	gateCfg.EnableExperimentalEchoFilter = cfg.Audio.EnableExperimentalEchoFilter
	gate := media.NewEchoGate(initialEpoch, clk, gateCfg)

	idleInterval := opts.IdleCheckInterval
	if idleInterval <= 0 {
		idleInterval = 5 * time.Second
	}
	sc := &SessionCore{
		cfgStore:          opts.ConfigStore,
		onbStore:          opts.OnboardingStore,
		secrets:           opts.Secrets,
		observer:          opts.Observer,
		mic:               opts.Mic,
		audio:             opts.Audio,
		clock:             clk,
		playbackRef:       opts.PlaybackRef,
		echoGate:          gate,
		permissions:       opts.Permissions,
		buildProv:         buildProv,
		overlays:          overlays,
		epochs:            epochs,
		state:             sm,
		exclHealth:        exclHealth,
		logger:            logger,
		hostOS:            hostOS,
		markerOn:          opts.MarkerEnabled,
		cb:                opts.Callbacks,
		nowFn:             nowFn,
		idleCheckInterval: idleInterval,
		cfg:               cfg,
		onboarding:        onb,
		decisionLog:       tutor.NewDecisionLogger(512, nowFn),
	}
	sc.lastActivityNano.Store(nowFn().UnixNano())
	sc.applyRuntimePreferences(cfg)
	sc.rebuildDecisionRouterLocked()
	return sc
}

// ActiveDecisionRouter returns the live L0/L1 tiered decision router synchronized with Config & SecretStore.
func (c *SessionCore) ActiveDecisionRouter() *decision.Router {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	if c.decisionRouter == nil {
		c.rebuildDecisionRouterLocked()
	}
	return c.decisionRouter
}

func (c *SessionCore) rebuildDecisionRouterLocked() {
	router, err := BuildDecisionRouterWithPolicy(c.cfg.Decision, c.cfg.LocalLLM, c.secrets, c.cfg.Privacy.AllowLANPlaintextHTTP)
	if err != nil {
		c.logger.Warn("decision router fell back to L0 local heuristics", "err", err)
		c.decisionRouter = decision.NewRouter(decision.RouterOptions{
			Strategy: decision.StrategyLocalFirst,
			Cache:    decision.NewCache(256, 5*time.Second, c.nowFn),
		})
		return
	}
	c.decisionRouter = router
}

// BuildDecisionRouter constructs a live L0/L1 tiered decision.Router from cfg and secrets.
func BuildDecisionRouter(cfg config.DecisionConfig, secrets config.SecretReader) (*decision.Router, error) {
	return BuildDecisionRouterWithLocal(cfg, config.LocalLLMConfig{}, secrets)
}

// BuildDecisionRouterWithLocal constructs a live L0/L1 tiered decision.Router while threading the
// user's configured LocalLLMConfig so custom loopback ports (e.g. custom oMLX ports; Issue #9)
// resolve their isolated Keychain local token slot accurately.
func BuildDecisionRouterWithLocal(cfg config.DecisionConfig, localCfg config.LocalLLMConfig, secrets config.SecretReader) (*decision.Router, error) {
	return BuildDecisionRouterWithPolicy(cfg, localCfg, secrets, false)
}

// BuildDecisionRouterWithPolicy constructs a live L0/L1 tiered decision.Router while threading
// local loopback settings and the explicit Privacy.AllowLANPlaintextHTTP policy.
func BuildDecisionRouterWithPolicy(cfg config.DecisionConfig, localCfg config.LocalLLMConfig, secrets config.SecretReader, allowLANPlaintext bool) (*decision.Router, error) {
	strat := decision.StrategyLocalFirst
	switch cfg.EffectiveStrategy() {
	case config.DecisionStrategyHybrid:
		strat = decision.StrategyHybrid
	case config.DecisionStrategyLocalOnly:
		return decision.NewRouter(decision.RouterOptions{
			Strategy: decision.StrategyLocalFirst,
			Cache:    decision.NewCache(256, 5*time.Second, nil),
		}), nil
	}

	opts := decision.RouterOptions{
		Strategy: strat,
		Cache:    decision.NewCache(256, 5*time.Second, nil),
	}

	switch cfg.EffectiveBackend() {
	case config.DecisionBackendLocal:
		return decision.NewRouter(opts), nil

	case config.DecisionBackendGemini:
		if secrets == nil {
			return nil, config.ErrSecretStoreUnsupported
		}
		eng, err := decision.NewGeminiDecisionEngine(decision.GeminiDecisionOptions{
			Model: cfg.ActiveModel(),
			Secret: func() ([]byte, error) {
				k, _, err := config.ResolveSecretWithFallback(
					secrets,
					config.SecretKeyDecisionGeminiAPIKey,
					config.FallbackSecretKeyForDecision(cfg),
				)
				return k, err
			},
		})
		if err != nil {
			return nil, err
		}
		opts.L1Dedicated = eng
		return decision.NewRouter(opts), nil

	case config.DecisionBackendClef:
		if secrets == nil {
			return nil, config.ErrSecretStoreUnsupported
		}
		if strings.TrimSpace(cfg.ClefAccountID) == "" {
			return nil, errors.New("decision: clef_account_id is required")
		}
		eng, err := decision.NewClefDecisionEngine(decision.ClefDecisionOptions{
			AccountID: strings.TrimSpace(cfg.ClefAccountID),
			Model:     cfg.ActiveModel(),
			Secret: func() ([]byte, error) {
				return secrets.Get(config.SecretKeyDecisionClefAPIKey)
			},
		})
		if err != nil {
			return nil, err
		}
		opts.L1Dedicated = eng
		return decision.NewRouter(opts), nil

	case config.DecisionBackendStructured:
		ep, err := config.VerifyCustomHTTPEndpointWithPolicy(cfg.StructuredURL, allowLANPlaintext)
		if err != nil {
			return nil, err
		}
		if !strings.HasSuffix(ep, "/chat/completions") {
			ep = strings.TrimRight(ep, "/") + "/chat/completions"
		}
		fb := config.FallbackSecretKeyForDecision(cfg)
		secretFn := func() ([]byte, error) {
			if config.IsLoopbackEndpoint(ep) {
				return resolveLoopbackToken(localCfg, ep, secrets)
			}
			if secrets == nil {
				return nil, config.ErrSecretStoreUnsupported
			}
			k, _, err := config.ResolveSecretWithFallback(secrets, config.SecretKeyDecisionCustomAPIKey, fb)
			return k, err
		}
		eng, err := decision.NewStructuredDecisionEngine(decision.StructuredDecisionOptions{
			Endpoint: ep,
			Model:    cfg.ActiveModel(),
			Secret:   secretFn,
		})
		if err != nil {
			return nil, err
		}
		opts.L2Structured = eng
		return decision.NewRouter(opts), nil

	case config.DecisionBackendOpenAI:
		ep, err := config.VerifyCustomHTTPEndpointWithPolicy(cfg.OpenAIURL, allowLANPlaintext)
		if err != nil {
			return nil, err
		}
		fb := config.FallbackSecretKeyForDecision(cfg)
		eng, err := decision.NewOpenAIDecisionEngine(decision.OpenAIDecisionOptions{
			Name:        "openai_decisions",
			BaseURL:     ep,
			Model:       cfg.ActiveModel(),
			SupportsImg: true,
			SecretFunc: func() ([]byte, error) {
				if config.IsLoopbackEndpoint(ep) {
					return resolveLoopbackToken(localCfg, ep, secrets)
				}
				if secrets == nil {
					return nil, config.ErrSecretStoreUnsupported
				}
				k, _, err := config.ResolveSecretWithFallback(secrets, config.SecretKeyDecisionOpenAIAPIKey, fb)
				return k, err
			},
		})
		if err != nil {
			return nil, err
		}
		opts.L1Dedicated = eng
		return decision.NewRouter(opts), nil

	case config.DecisionBackendJev:
		ep, err := config.VerifyCustomHTTPEndpointWithPolicy(cfg.JevURL, allowLANPlaintext)
		if err != nil {
			return nil, err
		}
		fb := config.FallbackSecretKeyForDecision(cfg)
		eng, err := decision.NewOpenAIDecisionEngine(decision.OpenAIDecisionOptions{
			Name:        "jev",
			BaseURL:     ep,
			Model:       cfg.ActiveModel(),
			SupportsImg: false,
			SecretFunc: func() ([]byte, error) {
				if config.IsLoopbackEndpoint(ep) {
					return resolveLoopbackToken(localCfg, ep, secrets)
				}
				if secrets == nil {
					return nil, config.ErrSecretStoreUnsupported
				}
				k, _, err := config.ResolveSecretWithFallback(secrets, config.SecretKeyDecisionJevAPIKey, fb)
				return k, err
			},
		})
		if err != nil {
			return nil, err
		}
		opts.L1Dedicated = eng
		return decision.NewRouter(opts), nil

	default:
		return decision.NewRouter(opts), nil
	}
}

func (c *SessionCore) applyRuntimePreferences(cfg config.Config) {
	if c.overlays != nil {
		c.overlays.SetReduceMotion(cfg.UI.ReduceMotion)
		c.overlays.SetActionMotionMode(cfg.UI.EffectiveActionFeedbackMotion())
	}
	type privacyPrefSetter interface {
		SetPrivacyPreferences(protectTerminals bool, extraKeywords []string)
	}
	if setter, ok := c.observer.(privacyPrefSetter); ok {
		setter.SetPrivacyPreferences(cfg.Privacy.ProtectTerminals, cfg.Privacy.ExtraBlockedKeywords)
	}
}

func toMediaRoute(r config.AudioOutputRoute) media.AudioOutputRoute {
	switch r {
	case config.AudioRouteHeadphones:
		return media.AudioRouteHeadphones
	case config.AudioRouteSpeaker:
		return media.AudioRouteSpeaker
	default:
		return media.AudioRouteUnknown
	}
}

// Config returns a deep-cloned copy of the current validated configuration.
func (c *SessionCore) Config() config.Config {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	return c.cfg.Clone()
}

// ConfigStorePath returns the persisted config.json path, or "" if running in-memory only.
func (c *SessionCore) ConfigStorePath() string {
	if c == nil || c.cfgStore == nil {
		return ""
	}
	return c.cfgStore.Path()
}

// ApplyExternalExecutionConfig reconciles an externally persisted ExecutionConfig (e.g. written
// by dive-broker from the isolated cmd/dive-approval popup) into SessionCore's in-memory snapshot
// without touching config.json or unrelated settings. It returns true when effective startup mode
// or approval tier changed.
func (c *SessionCore) ApplyExternalExecutionConfig(execCfg config.ExecutionConfig) (config.ExecutionConfig, bool) {
	applied, changed, _ := c.TryApplyExternalExecutionConfig(execCfg)
	return applied, changed
}

// TryApplyExternalExecutionConfig reconciles execCfg into SessionCore and sets retryLater=true
// when a transient SessionCore operation (c.transitioning) prevented immediate application so
// callers do not advance their file-watcher baseline prematurely.
func (c *SessionCore) TryApplyExternalExecutionConfig(execCfg config.ExecutionConfig) (applied config.ExecutionConfig, changed bool, retryLater bool) {
	if c == nil {
		return config.ExecutionConfig{}, false, false
	}
	c.opMu.Lock()
	defer c.opMu.Unlock()
	if c.closed {
		return c.cfg.Execution, false, false
	}
	if c.transitioning {
		return c.cfg.Execution, false, true
	}
	prevMode := c.cfg.Execution.EffectiveStartupMode()
	prevTier := c.cfg.Execution.EffectiveApprovalTier()
	nextMode := execCfg.EffectiveStartupMode()
	nextTier := execCfg.EffectiveApprovalTier()
	if prevMode == nextMode && prevTier == nextTier {
		return c.cfg.Execution, false, false
	}
	c.cfg.Execution = execCfg
	return c.cfg.Execution, true, false
}

// ApplyEphemeralConfig updates in-memory configuration WITHOUT writing to config.json
// (used strictly by CLI overrides such as --smoke-exit / --provider so user configs are never clobbered; Pi P1-4).
func (c *SessionCore) ApplyEphemeralConfig(cfg config.Config) error {
	clean := cfg.Clone()
	if err := clean.Validate(); err != nil {
		return err
	}
	c.opMu.Lock()
	c.cfg = clean
	c.opMu.Unlock()
	c.echoGate.SetRoute(toMediaRoute(clean.Audio.OutputRoute), c.epochs.Current())
	c.applyRuntimePreferences(clean)
	return nil
}

// SetEffectiveLanguage records the resolved concrete UI language so new live sessions
// default their AI Tutor response language to match the user's interface (Issue #11).
func (c *SessionCore) SetEffectiveLanguage(lang Language) {
	if c == nil {
		return
	}
	norm := config.NormalizeLanguageCode(string(lang))
	if norm == "" || norm == "system" {
		return
	}
	c.effectiveLang.Store(Language(norm))
}

// EffectiveLanguage returns the currently tracked concrete UI language (or "" if unset).
func (c *SessionCore) EffectiveLanguage() Language {
	if c == nil {
		return ""
	}
	if v, ok := c.effectiveLang.Load().(Language); ok {
		return v
	}
	return ""
}

// SaveLanguage persists only UI.Language cleanly without disrupting or reauthorizing active sessions (Audit P1-10).
func (c *SessionCore) SaveLanguage(lang string) error {
	cleanLang := config.NormalizeLanguageCode(lang)
	if cleanLang == "" {
		cleanLang = "system"
	}
	if cleanLang != "system" {
		c.effectiveLang.Store(Language(cleanLang))
	}
	c.opMu.Lock()
	if c.closed {
		c.opMu.Unlock()
		return errors.New("session: core closed")
	}
	next := c.cfg.Clone()
	next.UI.Language = cleanLang
	if err := next.Validate(); err != nil {
		c.opMu.Unlock()
		return err
	}
	if c.cfgStore != nil {
		if err := c.cfgStore.Save(next); err != nil {
			c.opMu.Unlock()
			return err
		}
	}
	c.cfg = next
	c.opMu.Unlock()
	return nil
}

// SaveTheme persists only UI.Theme cleanly without disrupting or reauthorizing active sessions.
func (c *SessionCore) SaveTheme(theme string) error {
	cleanTheme := string(NormalizeThemeMode(theme))
	c.opMu.Lock()
	if c.closed {
		c.opMu.Unlock()
		return errors.New("session: core closed")
	}
	next := c.cfg.Clone()
	next.UI.Theme = cleanTheme
	if err := next.Validate(); err != nil {
		c.opMu.Unlock()
		return err
	}
	if c.cfgStore != nil {
		if err := c.cfgStore.Save(next); err != nil {
			c.opMu.Unlock()
			return err
		}
	}
	c.cfg = next
	c.opMu.Unlock()
	return nil
}

// SaveUIPatch validates and persists non-sensitive UI preferences (LiveBar collapse/anchor,
// EarconsEnabled, CustomInstructions, ShowInMode) cleanly under opMu without disrupting or
// reauthorizing active sessions.
func (c *SessionCore) SaveUIPatch(mutate func(ui *config.UIConfig)) error {
	if mutate == nil {
		return nil
	}
	c.opMu.Lock()
	if c.closed {
		c.opMu.Unlock()
		return errors.New("session: core closed")
	}
	next := c.cfg.Clone()
	mutate(&next.UI)
	if err := next.Validate(); err != nil {
		c.opMu.Unlock()
		return err
	}
	if c.cfgStore != nil {
		if err := c.cfgStore.Save(next); err != nil {
			c.opMu.Unlock()
			return err
		}
	}
	c.cfg = next
	c.opMu.Unlock()
	return nil
}

// applySecretsAtomic validates and commits multi-slot secret updates/deletes with pre-commit
// snapshot rollback when SessionCore has no config.Store (in-memory/test configuration).
func applySecretsAtomic(
	secrets config.SecretStore,
	secretUpdates map[config.SecretKey][]byte,
	secretDeletes []config.SecretKey,
) error {
	if len(secretUpdates) == 0 && len(secretDeletes) == 0 {
		return nil
	}
	if secrets == nil {
		return fmt.Errorf("%w: secret store is required for credential changes", config.ErrInvalidConfig)
	}
	updateKeys := make([]config.SecretKey, 0, len(secretUpdates))
	updateSet := make(map[config.SecretKey]struct{}, len(secretUpdates))
	for k, v := range secretUpdates {
		if err := config.ValidateSecretKey(k); err != nil {
			return fmt.Errorf("config: invalid secret update slot: %w", err)
		}
		if len(v) > config.MaxSecretSize {
			return fmt.Errorf("config: secret update slot %s: %w", k, config.ErrSecretTooLarge)
		}
		updateKeys = append(updateKeys, k)
		updateSet[k] = struct{}{}
	}
	slices.Sort(updateKeys)

	deleteSet := make(map[config.SecretKey]struct{}, len(secretDeletes))
	deleteKeys := make([]config.SecretKey, 0, len(secretDeletes))
	for _, k := range secretDeletes {
		if err := config.ValidateSecretKey(k); err != nil {
			return fmt.Errorf("config: invalid secret delete slot: %w", err)
		}
		if _, conflict := updateSet[k]; conflict {
			return fmt.Errorf("%w: secret slot %s appears in both updates and deletes", config.ErrInvalidConfig, k)
		}
		if _, dup := deleteSet[k]; dup {
			continue
		}
		deleteSet[k] = struct{}{}
		deleteKeys = append(deleteKeys, k)
	}
	slices.Sort(deleteKeys)

	type secretSnap struct {
		key     config.SecretKey
		existed bool
		value   []byte
	}
	allKeys := make([]config.SecretKey, 0, len(updateKeys)+len(deleteKeys))
	allKeys = append(allKeys, updateKeys...)
	allKeys = append(allKeys, deleteKeys...)
	slices.Sort(allKeys)

	snapshots := make(map[config.SecretKey]secretSnap, len(allKeys))
	defer func() {
		for k, snap := range snapshots {
			config.ZeroBytes(snap.value)
			snap.value = nil
			snapshots[k] = snap
		}
	}()
	for _, k := range allKeys {
		raw, err := secrets.Get(k)
		if err == nil {
			cp := bytes.Clone(raw)
			config.ZeroBytes(raw)
			snapshots[k] = secretSnap{key: k, existed: true, value: cp}
			continue
		}
		if config.IsSecretMissing(err) {
			snapshots[k] = secretSnap{key: k, existed: false}
			continue
		}
		return fmt.Errorf("config: snapshot secret slot %s failed: %w", k, err)
	}

	mutated := make([]secretSnap, 0, len(allKeys))
	rollback := func() {
		for i := len(mutated) - 1; i >= 0; i-- {
			snap := mutated[i]
			if snap.existed {
				_ = secrets.Set(snap.key, bytes.Clone(snap.value))
			} else {
				_ = secrets.Delete(snap.key)
			}
		}
	}
	for _, k := range updateKeys {
		if err := secrets.Set(k, bytes.Clone(secretUpdates[k])); err != nil {
			rollback()
			return err
		}
		mutated = append(mutated, snapshots[k])
	}
	for _, k := range deleteKeys {
		if err := secrets.Delete(k); err != nil && !config.IsSecretMissing(err) {
			rollback()
			return err
		}
		mutated = append(mutated, snapshots[k])
	}
	return nil
}

// CommitPlatformBundle atomically validates and commits a platform config patch together with
// multi-slot secret updates/deletes via config.TransactionalApplyPlatformBundle under the
// serialized lifecycle gate. On any failure, existing config and credentials remain intact.
func (c *SessionCore) CommitPlatformBundle(
	nextCfg config.Config,
	secretUpdates map[config.SecretKey][]byte,
	secretDeletes []config.SecretKey,
) (bool, []string, error) {
	return c.commitPlatformBundleInternal(nil, nextCfg, false, secretUpdates, secretDeletes)
}

// CommitPlatformBundleFromLatest acquires the serialized lifecycle gate, clones the latest
// SessionCore config (preserving concurrent updates such as AI consent revocations), applies
// mutate, validates, persists atomically together with secretUpdates/secretDeletes, and
// reconciles runtime preferences, audio route, and any active session.
// mutate must be a pure config transform and must not call back into SessionCore.
func (c *SessionCore) CommitPlatformBundleFromLatest(
	mutate func(latest config.Config) (config.Config, error),
	secretUpdates map[config.SecretKey][]byte,
	secretDeletes []config.SecretKey,
) (needReauth bool, err error) {
	reauth, _, err := c.commitPlatformBundleInternal(mutate, config.Config{}, true, secretUpdates, secretDeletes)
	return reauth, err
}

func (c *SessionCore) commitPlatformBundleInternal(
	mutate func(latest config.Config) (config.Config, error),
	providedCfg config.Config,
	useMutate bool,
	secretUpdates map[config.SecretKey][]byte,
	secretDeletes []config.SecretKey,
) (bool, []string, error) {
	var clean config.Config
	if !useMutate {
		clean = providedCfg.Clone()
		if err := clean.Validate(); err != nil {
			return false, nil, err
		}
	}

	c.opMu.Lock()
	if c.closed {
		c.opMu.Unlock()
		return false, nil, errors.New("session: core closed")
	}
	if c.transitioning {
		c.opMu.Unlock()
		return false, nil, ErrReauthInProgress
	}
	c.transitioning = true
	locked := true
	defer func() {
		if locked {
			c.transitioning = false
			c.opMu.Unlock()
			return
		}
		c.opMu.Lock()
		c.transitioning = false
		c.opMu.Unlock()
	}()

	if useMutate {
		latest := c.cfg.Clone()
		var err error
		nextCfg := latest
		if mutate != nil {
			nextCfg, err = mutate(latest)
			if err != nil {
				return false, nil, err
			}
		}
		clean = nextCfg.Clone()
		if err := clean.Validate(); err != nil {
			return false, nil, err
		}
	}
	if c.cfg.UI.OnboardingCompleted {
		clean.UI.OnboardingCompleted = true
	}

	// Keep opMu held through persistence so concurrent RevokeAllThirdPartyAIConsents / SaveUIPatch
	// / Close cannot interleave and have their disk updates clobbered by a stale snapshot.
	if c.cfgStore != nil {
		if err := config.TransactionalApplyPlatformBundle(c.cfgStore, c.secrets, clean, secretUpdates, secretDeletes); err != nil {
			return false, nil, err
		}
	} else if err := applySecretsAtomic(c.secrets, secretUpdates, secretDeletes); err != nil {
		return false, nil, err
	}
	c.InvalidateSecretCache()

	if c.closed {
		return false, nil, errors.New("session: core closed")
	}

	oldRoute := c.cfg.Audio.OutputRoute
	oldShare := c.cfg.Share
	c.cfg = clean
	c.rebuildDecisionRouterLocked()
	var oldEngine *tutor.TutorEngine
	var staleSandboxEngine *tutor.TutorEngine
	var stopGen uint64
	var reauthTriggered bool
	var diffs []string
	if c.activePolicy != nil && c.activeSandboxID == "" {
		pinned := ""
		if len(clean.Share.AuthorizedDisplayIDs) == 1 {
			pinned = clean.Share.AuthorizedDisplayIDs[0]
		} else if len(c.activePolicy.AuthorizedDisplayIDs()) > 0 {
			pinned = c.activePolicy.AuthorizedDisplayIDs()[0]
		}
		candPol, polErr := config.BuildSessionPolicy(config.SessionPolicyInput{
			Config:          clean,
			SessionID:       c.activePolicy.SessionID(),
			Epoch:           c.activePolicy.Epoch(),
			PinnedDisplayID: pinned,
			MicAllowed:      c.activePolicy.MicAllowed(),
		})
		if polErr != nil {
			reauthTriggered = true
			diffs = []string{"policy_invalidated"}
		} else {
			reauthTriggered, diffs = c.activePolicy.RequiresReauthorization(candPol)
		}
		if reauthTriggered {
			oldEngine = c.activeEngine
			c.activeEngine = nil
			c.activePolicy = nil
			c.activeResolvedSecretSlot = ""
			c.prevTargetRect = domain.Rect{}
			c.prevTargetWin = domain.WindowIdentity{}
			stopGen = c.sharingStateGen.Add(1)
		}
	} else if c.activePolicy != nil && c.activeSandboxID != "" && clean.Provider.Active != config.ProviderMock {
		staleSandboxEngine = c.activeEngine
		c.activeEngine = nil
		c.activePolicy = nil
		c.activeResolvedSecretSlot = ""
		c.activeSandboxID = ""
		c.prevTargetRect = domain.Rect{}
		c.prevTargetWin = domain.WindowIdentity{}
		stopGen = c.sharingStateGen.Add(1)
	}
	gate := c.echoGate
	c.opMu.Unlock()
	locked = false

	c.applyRuntimePreferences(clean)
	if shareSelectionInvalidatesPortalToken(oldShare, clean.Share) {
		c.clearPortalRestoreTokenIfLinux()
	}
	if oldRoute != clean.Audio.OutputRoute && gate != nil {
		gate.SetRoute(toMediaRoute(clean.Audio.OutputRoute), c.epochs.Current())
	}
	if staleSandboxEngine != nil {
		c.applySharingOverlayIfLatest(stopGen, false, nil)
		rep := staleSandboxEngine.StopSession(control.StopSourceSettingsChange, "sandbox retired after platform bundle update")
		c.overlays.ClearAll(rep.NewEpoch)
		c.overlays.NotifySessionStopped()
		c.closeEngineAsync(staleSandboxEngine)
		c.notifyPhase(control.SessionPhaseStopped, rep.NewEpoch)
	}
	if reauthTriggered {
		c.applySharingOverlayIfLatest(stopGen, false, nil)
		c.teardownEngineForReauth(oldEngine, "platform bundle updated: "+strings.Join(diffs, ","))
		if clean.Share.DefaultShareMode == domain.ShareDisabled {
			c.emitIssue(control.NewIssue(control.IssueNoAuthorizedDisplay))
		} else {
			c.emitIssue(control.NewIssue(control.IssueReauthorizationRequired))
		}
	}
	return reauthTriggered, diffs, nil
}

// GrantThirdPartyAIConsents records explicit user data-sharing consent for the specified remote
// third-party AI provider IDs and persists config.json atomically.
func (c *SessionCore) GrantThirdPartyAIConsents(providerIDs []string) error {
	c.opMu.Lock()
	if c.closed {
		c.opMu.Unlock()
		return errors.New("session: core closed")
	}
	next := c.cfg.Clone()
	for _, id := range providerIDs {
		next.Privacy.GrantAIProviderConsent(id)
	}
	if err := next.Validate(); err != nil {
		c.opMu.Unlock()
		return err
	}
	if c.cfgStore != nil {
		if err := c.cfgStore.Save(next); err != nil {
			c.opMu.Unlock()
			return err
		}
	}
	c.cfg = next
	c.opMu.Unlock()
	return nil
}

// RevokeAllThirdPartyAIConsents clears all persisted third-party AI data-sharing consents,
// persists config.json atomically, and immediately stops any active live session that relies on
// a remote third-party cloud provider (offline sandboxes and local loopback sessions stay unaffected).
func (c *SessionCore) RevokeAllThirdPartyAIConsents() (int, error) {
	c.opMu.Lock()
	if c.closed {
		c.opMu.Unlock()
		return 0, errors.New("session: core closed")
	}
	next := c.cfg.Clone()
	removed := next.Privacy.RevokeAllAIProviderConsent()
	if err := next.Validate(); err != nil {
		c.opMu.Unlock()
		return 0, err
	}
	if c.cfgStore != nil {
		if err := c.cfgStore.Save(next); err != nil {
			c.opMu.Unlock()
			return 0, err
		}
	}
	c.cfg = next
	c.consentRev.Add(1)
	shouldStopLive := c.activeEngine != nil && c.activeSandboxID == "" && len(RequiredThirdPartyAIProviders(next)) > 0
	c.opMu.Unlock()

	if shouldStopLive {
		c.StopSession(control.StopSourceSettingsChange, "third-party AI consent revoked")
	}
	return removed, nil
}

// IsLiveSharingActive reports whether a live desktop screen-sharing session (NOT an offline sandbox)
// is active OR a lifecycle start/reauth transition is currently in flight (Codex P1-1: prevents
// Replay idle shortcut from racing with an in-progress StartLiveSession).
func (c *SessionCore) IsLiveSharingActive() bool {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	if c.transitioning {
		return true
	}
	return c.activePolicy != nil && c.activeSandboxID == "" && c.activePolicy.ScreenSharingAllowed()
}

// IsLiveSharingSessionActive reports whether an actual live screen-sharing session
// (excluding offline sandboxes, ShareDisabled sessions, and unrelated transitions) is active.
func (c *SessionCore) IsLiveSharingSessionActive() bool {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	return c.activeEngine != nil && c.activePolicy != nil && c.activeSandboxID == "" && c.activePolicy.ScreenSharingAllowed()
}

func (c *SessionCore) applySharingOverlayIfLatest(gen uint64, active bool, authorizedIDs []string) {
	c.overlaySyncMu.Lock()
	defer c.overlaySyncMu.Unlock()
	if c.sharingStateGen.Load() != gen {
		return
	}
	if active {
		c.overlays.SetSharingActiveDisplays(true, authorizedIDs)
	} else {
		c.overlays.SetSharingActive(false)
	}
}

// HandleMicHardwareError aborts any active PTT lease and surfaces a structured audio hardware issue (Audit P1-4).
func (c *SessionCore) HandleMicHardwareError(err error) {
	if err == nil {
		return
	}
	c.AbortPTT(PTTSourceAny, 0, false)
	c.emitIssue(control.ClassifyError(err))
}

// OnboardingState returns a deep copy of the current OnboardingMachine state.
func (c *SessionCore) OnboardingState() control.OnboardingState {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	return c.onboarding.State()
}

// EchoGate returns the hands-free EchoGate synchronized with PlaybackClock and AudioOutputRoute.
func (c *SessionCore) EchoGate() *media.EchoGate {
	return c.echoGate
}

// ExclusionHealth returns the authoritative own-window exclusion state machine.
func (c *SessionCore) ExclusionHealth() *privacy.ExclusionHealthMachine {
	return c.exclHealth
}

// ActivePolicy returns a copy of the currently active frozen SessionPolicy (if any),
// excluding sessions whose installed TutorEngine has already transitioned to Stopped.
func (c *SessionCore) ActivePolicy() (config.SessionPolicy, bool) {
	c.opMu.Lock()
	eng := c.activeEngine
	pol := c.activePolicy
	var cp config.SessionPolicy
	if pol != nil {
		cp = *pol
	}
	c.opMu.Unlock()
	if pol == nil {
		return config.SessionPolicy{}, false
	}
	if eng != nil {
		ph := eng.Phase()
		if ph == control.SessionPhaseStopped || ph == control.SessionPhaseStoppedForSafety {
			return config.SessionPolicy{}, false
		}
	}
	return cp, true
}

// ActiveSandboxID returns the currently bound offline sandbox ID (or "" when in live desktop mode).
func (c *SessionCore) ActiveSandboxID() string {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	return c.activeSandboxID
}

// PTTLeaseSnapshot returns a copy of the current microphone lease state.
func (c *SessionCore) PTTLeaseSnapshot() PTTLease {
	c.pttMu.Lock()
	defer c.pttMu.Unlock()
	return c.pttLease
}

// ApplyStartupResume reconciles --after-tcc-restart against persisted onboarding state and
// authoritative OS permissions, immediately persisting consumption so stale markers never replay.
func (c *SessionCore) ApplyStartupResume(afterTCCFlag bool) (bool, *control.Issue) {
	perms := c.queryPermissions()

	c.opMu.Lock()
	resumed, iss := c.onboarding.ApplyStartupResume(c.hostOS, afterTCCFlag, perms)
	st := c.onboarding.State()
	_ = c.persistOnboardingLocked(st)
	c.opMu.Unlock()

	if iss != nil {
		c.emitIssue(*iss)
	}
	return resumed, iss
}

// PrepareTCCRestart validates the macOS TCC restart cap (max 1) and atomically persists
// onboarding.json BEFORE the caller invokes mygo.App.Relaunch("--after-tcc-restart").
// Rolls back in-memory state if persistence fails so the single auto-restart quota is never lost (Pi P2-6).
func (c *SessionCore) PrepareTCCRestart() (bool, *control.Issue) {
	c.opMu.Lock()
	prev := c.onboarding.State()
	allowed, iss := c.onboarding.BeginTCCRestart(c.hostOS)
	if allowed {
		if err := c.persistOnboardingLocked(c.onboarding.State()); err != nil {
			c.onboarding.RollbackState(prev)
			c.opMu.Unlock()
			c.logger.Warn("failed to persist onboarding state prior to TCC restart; rolled back quota", "err", err)
			failIss := control.NewIssue(control.IssueScreenPermissionRequired)
			c.emitIssue(failIss)
			return false, &failIss
		}
	}
	c.opMu.Unlock()

	if iss != nil {
		c.emitIssue(*iss)
	}
	return allowed, iss
}

// PrepareManualTCCRestart persists pending_tcc_restart for an explicit user click on macOS
// "Restart to Apply" without permanently locking out retries after earlier relaunches (Audit P0-1, P1-2).
func (c *SessionCore) PrepareManualTCCRestart() bool {
	c.opMu.Lock()
	prev := c.onboarding.State()
	allowed := c.onboarding.BeginManualTCCRestart(c.hostOS)
	if allowed {
		if err := c.persistOnboardingLocked(c.onboarding.State()); err != nil {
			c.onboarding.RollbackState(prev)
			c.opMu.Unlock()
			c.logger.Warn("failed to persist onboarding state prior to manual TCC restart", "err", err)
			failIss := control.NewIssue(control.IssueScreenPermissionRequired)
			c.emitIssue(failIss)
			return false
		}
	}
	c.opMu.Unlock()
	return allowed
}

// RecordOnboardingShown records a zero-PII onboarding shown event.
func (c *SessionCore) RecordOnboardingShown() {
	c.opMu.Lock()
	c.onboarding.MarkShown()
	_ = c.persistOnboardingLocked(c.onboarding.State())
	c.opMu.Unlock()
}

// RecordScreenPermissionPrompt records a zero-PII Screen Recording prompt click.
func (c *SessionCore) RecordScreenPermissionPrompt() {
	c.opMu.Lock()
	c.onboarding.RecordScreenPermissionPrompt()
	_ = c.persistOnboardingLocked(c.onboarding.State())
	c.opMu.Unlock()
}

// RecordMicPermissionPrompt records a zero-PII Microphone prompt click.
func (c *SessionCore) RecordMicPermissionPrompt() {
	c.opMu.Lock()
	c.onboarding.RecordMicPermissionPrompt()
	_ = c.persistOnboardingLocked(c.onboarding.State())
	c.opMu.Unlock()
}

// GoBackOnboarding moves one step backward in the onboarding wizard and persists progress (Audit P1-6).
func (c *SessionCore) GoBackOnboarding() control.OnboardingStep {
	c.opMu.Lock()
	step := c.onboarding.GoBack()
	_ = c.persistOnboardingLocked(c.onboarding.State())
	c.opMu.Unlock()
	return step
}

// ResetOnboarding resets the wizard back to the Permissions step so users can re-run setup or sandboxes (Audit P1-6).
func (c *SessionCore) ResetOnboarding() control.OnboardingState {
	c.opMu.Lock()
	c.onboarding.Reset()
	c.onboarding.AdvanceFromWelcome()
	st := c.onboarding.State()
	_ = c.persistOnboardingLocked(st)
	c.opMu.Unlock()
	return st
}

// CheckAndAdvanceOnboardingPermissions verifies M1-only permissions (Screen Recording + optional Mic)
// and persists onboarding progress.
func (c *SessionCore) CheckAndAdvanceOnboardingPermissions(userGuidedToSettings, allowOfflineSkip bool) (bool, *control.Issue) {
	perms := c.queryPermissions()
	c.opMu.Lock()
	ok, iss := c.onboarding.AdvanceFromPermissions(c.hostOS, perms, userGuidedToSettings, allowOfflineSkip)
	_ = c.persistOnboardingLocked(c.onboarding.State())
	c.opMu.Unlock()
	if iss != nil {
		c.emitIssue(*iss)
	}
	return ok, iss
}

// AdvanceOnboardingFromWelcome transitions Welcome -> Permissions.
func (c *SessionCore) AdvanceOnboardingFromWelcome() control.OnboardingStep {
	c.opMu.Lock()
	step := c.onboarding.AdvanceFromWelcome()
	_ = c.persistOnboardingLocked(c.onboarding.State())
	c.opMu.Unlock()
	return step
}

// AdvanceOnboardingFromProvider transitions ProviderSetup -> Practice.
func (c *SessionCore) AdvanceOnboardingFromProvider(skipped bool) control.OnboardingStep {
	c.opMu.Lock()
	step := c.onboarding.AdvanceFromProviderSetup(skipped)
	_ = c.persistOnboardingLocked(c.onboarding.State())
	c.opMu.Unlock()
	return step
}

// CompleteOnboarding marks onboarding completed in both onboarding.json and config.json.
func (c *SessionCore) CompleteOnboarding() {
	c.opMu.Lock()
	st := c.onboarding.Finish()
	_ = c.persistOnboardingLocked(st)
	c.cfg.UI.OnboardingCompleted = true
	if c.cfgStore != nil {
		_ = c.cfgStore.Save(c.cfg)
	}
	c.opMu.Unlock()
}

// SaveAPIKey writes keyBytes into the OS SecretStore (zeroing the buffer immediately afterward)
// and triggers the ReauthGate if key belongs to the currently active cloud provider.
func (c *SessionCore) SaveAPIKey(key config.SecretKey, keyBytes []byte) error {
	defer config.ZeroBytes(keyBytes)

	if c.secrets == nil {
		c.emitIssue(control.NewIssue(control.IssueSecretStoreUnavailable))
		return config.ErrSecretStoreUnsupported
	}

	c.opMu.Lock()
	if c.closed {
		c.opMu.Unlock()
		return errors.New("session: core closed")
	}
	if c.transitioning {
		c.opMu.Unlock()
		return ErrReauthInProgress
	}
	c.transitioning = true
	c.opMu.Unlock()

	defer func() {
		c.opMu.Lock()
		c.transitioning = false
		c.opMu.Unlock()
	}()

	if err := c.secrets.Set(key, keyBytes); err != nil {
		c.emitIssue(control.ClassifyError(err))
		return err
	}

	c.opMu.Lock()
	if key == config.SecretKeyDecisionGeminiAPIKey || key == config.SecretKeyGeminiAPIKey ||
		key == config.SecretKeyDecisionClefAPIKey || key == config.SecretKeyDecisionCustomAPIKey ||
		key == config.SecretKeyDecisionOpenAIAPIKey || key == config.SecretKeyDecisionJevAPIKey ||
		key == config.SecretKeyOpenAIAPIKey || key == config.SecretKeyQwenAPIKey ||
		key == config.SecretKeyCustomAPIKey {
		c.rebuildDecisionRouterLocked()
	}
	c.opMu.Unlock()

	// If the updated/deleted key affects the active cloud session (primary, resolved fallback,
	// vendor fallback, decision, or active speech STT/TTS routes), revoke the live session via ReauthGate (Codex P1-7).
	c.opMu.Lock()
	needsReauth := c.activePolicy != nil && key != "" &&
		(key == c.activeResolvedSecretSlot || policyDependsOnSecretKey(*c.activePolicy, key) ||
			(key == config.SecretKeyCustomAPIKey &&
				c.activePolicy.Provider() != config.ProviderCustom &&
				c.activePolicy.Provider() != config.ProviderMock &&
				config.VendorFallbackSecretKeyForURL(c.cfg.Provider.CustomBaseURL) == c.activePolicy.SecretKey()))
	var oldEngine *tutor.TutorEngine
	if needsReauth {
		oldEngine = c.activeEngine
		c.activeEngine = nil
		c.activePolicy = nil
		c.activeResolvedSecretSlot = ""
		c.activeSandboxID = ""
	}
	c.opMu.Unlock()

	if needsReauth {
		c.teardownEngineForReauth(oldEngine, "api key updated or cleared for active provider")
		c.emitIssue(control.NewIssue(control.IssueReauthorizationRequired))
	}
	return nil
}

// TestProviderConnection performs a read-only, zero-secret connectivity and auth probe
// against the candidate provider configuration without mutating active sessions or persisted config.
// If draftKey is non-empty, it is used in-memory for the probe and zeroed before returning.
func (c *SessionCore) TestProviderConnection(ctx context.Context, cfg config.Config, draftKey []byte) (time.Duration, error) {
	return c.testProviderConnection(ctx, cfg, cfg.Provider.ActiveSecretKey(), draftKey, false)
}

func (c *SessionCore) testProviderConnection(ctx context.Context, cfg config.Config, draftSlot config.SecretKey, draftKey []byte, excludeDedicated bool) (time.Duration, error) {
	defer config.ZeroBytes(draftKey)

	clean := cfg.Clone()
	clean.Share.DefaultShareMode = domain.ShareDisabled
	clean.Share.AuthorizedDisplayIDs = []string{}
	if err := clean.Validate(); err != nil {
		return 0, err
	}
	if clean.Provider.Active == config.ProviderMock {
		return 0, nil
	}

	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// Build a temporary SecretReader preserving credential provenance (draftSlot) and optional
	// dedicated-slot exclusion when the user edited BaseURL to a different host (Codex P0-1 / P1-1).
	pr := &probeSecretReader{
		base:    c.secrets,
		overlay: make(map[config.SecretKey][]byte, 1),
	}
	defer pr.zero()
	sk := clean.Provider.ActiveSecretKey()
	if excludeDedicated && sk != "" {
		pr.blockedKey = sk
	}
	trimmedDraft := bytes.TrimSpace(draftKey)
	if len(trimmedDraft) > 0 && draftSlot != "" {
		pr.overlay[draftSlot] = bytes.Clone(trimmedDraft)
	}
	var reader config.SecretReader = pr

	if clean.Provider.Active == config.ProviderCustom {
		var keyBytes []byte
		if config.IsLoopbackEndpoint(clean.Provider.CustomBaseURL) {
			// Strict loopback isolation: Loopback endpoints may ONLY use the configured embedded
			// runtime token or the matched isolated local slot (Lemonade/oMLX). NEVER send cloud secrets or cloud drafts!
			if localTok, lErr := resolveLoopbackToken(clean.LocalLLM, clean.Provider.CustomBaseURL, reader); lErr == nil {
				keyBytes = localTok
			} else {
				return 0, lErr
			}
		} else {
			if k, _, err := config.ResolveSecretWithFallback(
				reader,
				config.SecretKeyCustomAPIKey,
				config.FallbackSecretKeyForCustomPrimary(clean.Provider),
			); err == nil {
				keyBytes = k
			} else if !config.IsSecretMissing(err) && !config.IsKeylessLocalEndpoint(clean.Provider.CustomBaseURL, clean.Privacy.AllowLANPlaintextHTTP) {
				return 0, err
			}
		}
		defer config.ZeroBytes(keyBytes)
		return customprov.ProbeConnectionWithPolicy(probeCtx, clean.Provider.EffectiveCustomProtocol(), clean.Provider.CustomBaseURL, clean.Provider.CustomModel, keyBytes, clean.Privacy.AllowLANPlaintextHTTP)
	}

	if c.secrets == nil && len(pr.overlay) == 0 {
		return 0, config.ErrSecretStoreUnsupported
	}
	fallbacks := config.FallbackSecretKeysForPrimary(clean.Provider)
	if has, _, err := config.HasSecretWithFallback(reader, sk, fallbacks...); err != nil {
		return 0, err
	} else if !has {
		return 0, config.ErrSecretNotFound
	}
	if len(fallbacks) > 0 {
		reader = primaryFallbackSecretReader{base: reader, primary: sk, fallbacks: fallbacks}
	}

	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:    clean,
		SessionID: "probe-conn",
		Epoch:     1,
		CreatedAt: c.nowFn(),
	})
	if err != nil {
		return 0, err
	}
	prov, err := c.buildProv(pol, reader, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = prov.Close() }()

	start := time.Now()
	if err := prov.Connect(probeCtx, pol); err != nil {
		return time.Since(start), err
	}
	return time.Since(start), nil
}

// TestDecisionConnection runs a lightweight read-only single-predicate probe against the
// configured L1 Decision model without mutating active sessions or persisted config.
func (c *SessionCore) TestDecisionConnection(ctx context.Context, cfg config.Config, draftKey []byte) (time.Duration, error) {
	return c.testDecisionConnection(ctx, cfg, cfg.Decision.ActiveSecretKey(), draftKey, false)
}

func (c *SessionCore) testDecisionConnection(ctx context.Context, cfg config.Config, draftSlot config.SecretKey, draftKey []byte, excludeDedicated bool) (time.Duration, error) {
	defer config.ZeroBytes(draftKey)

	clean := cfg.Clone()
	if err := clean.Validate(); err != nil {
		return 0, err
	}
	if clean.Decision.EffectiveStrategy() == config.DecisionStrategyLocalOnly || clean.Decision.EffectiveBackend() == config.DecisionBackendLocal {
		return 0, nil
	}

	// Preserve exact draftSlot provenance so vendor drafts can NEVER be promoted into unrestricted
	// dedicated decision slots (Codex P0-1).
	pr := &probeSecretReader{
		base:    c.secrets,
		overlay: make(map[config.SecretKey][]byte, 1),
	}
	defer pr.zero()
	sk := clean.Decision.ActiveSecretKey()
	if excludeDedicated && sk != "" {
		pr.blockedKey = sk
	}
	trimmedDraft := bytes.TrimSpace(draftKey)
	if len(trimmedDraft) > 0 && draftSlot != "" {
		pr.overlay[draftSlot] = bytes.Clone(trimmedDraft)
	}
	var reader config.SecretReader = pr

	probeCfg := clean.Decision
	// Force Hybrid during explicit connectivity probe so L1/L2 backend is actually exercised!
	probeCfg.Strategy = config.DecisionStrategyHybrid
	router, err := BuildDecisionRouterWithPolicy(probeCfg, clean.LocalLLM, reader, clean.Privacy.AllowLANPlaintextHTTP)
	if err != nil {
		return 0, err
	}

	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	obs := &domain.ObservationSnapshot{
		ObservationID: "probe-obs-1",
		SessionID:     "probe-decision",
		Epoch:         1,
		CapturedAt:    c.nowFn(),
		ActiveWindow: domain.WindowIdentity{
			AppID:     "com.webcasa.divemakeup.probe",
			Title:     "Connectivity Health Check",
			Integrity: domain.IntegrityMedium,
		},
	}
	start := time.Now()
	_, err = router.Decide(probeCtx, obs, []decision.Question{
		{
			Name:         "probe_ready",
			Kind:         decision.KindPredicate,
			Instructions: "Is the observed window titled Connectivity Health Check?",
		},
	})
	return time.Since(start), err
}

// TestPlannerConnection runs a zero-secret read-only reachability & auth probe against the
// independent L3 General Planner LLM (e.g. DeepSeek, Claude, GPT, OpenRouter, local Ollama).
func (c *SessionCore) TestPlannerConnection(ctx context.Context, cfg config.Config, draftKey []byte) (time.Duration, error) {
	return c.testPlannerConnection(ctx, cfg, config.SecretKeyPlannerAPIKey, draftKey, false)
}

// TestRoleEndpointConnection runs a strictly origin-bound, zero-redirect, cancellable connectivity
// probe for optional roles (L2 Grounding / STT / TTS) using either an in-memory draft key or the
// matching slot/origin-bound vendor key (v0.5.1 Batch 2.2).
func (c *SessionCore) TestRoleEndpointConnection(
	ctx context.Context,
	slot config.SecretKey,
	protocol config.CustomProtocol,
	baseURL string,
	draftSlot config.SecretKey,
	draftKey []byte,
	excludeDedicated bool,
) (time.Duration, error) {
	defer config.ZeroBytes(draftKey)
	curCfg := c.Config()
	allowLAN := curCfg.Privacy.AllowLANPlaintextHTTP
	cleanURL, err := config.VerifyCustomHTTPEndpointWithPolicy(baseURL, allowLAN)
	if err != nil {
		return 0, err
	}
	pr := &probeSecretReader{
		base:    c.secrets,
		overlay: make(map[config.SecretKey][]byte, 1),
	}
	defer pr.zero()
	if excludeDedicated && slot != "" && (draftSlot != slot || len(draftKey) == 0) {
		pr.blockedKey = slot
	}
	if len(draftKey) > 0 && draftSlot != "" {
		pr.overlay[draftSlot] = bytes.Clone(draftKey)
	}
	var rawKey []byte
	if config.IsLoopbackEndpoint(cleanURL) {
		// Strict loopback isolation: NEVER send cloud drafts or cloud keychain secrets to loopback.
		localCfg := curCfg.LocalLLM
		if localTok, lErr := resolveLoopbackToken(localCfg, cleanURL, pr); lErr == nil {
			rawKey = localTok
		} else {
			return 0, lErr
		}
	} else {
		var fallbacks []config.SecretKey
		if vf := config.VendorFallbackSecretKeyForURL(cleanURL); vf != "" && vf != slot {
			fallbacks = append(fallbacks, vf)
		}
		k, _, kErr := config.ResolveSecretWithFallback(pr, slot, fallbacks...)
		if kErr != nil {
			return 0, kErr
		}
		rawKey = k
	}
	defer config.ZeroBytes(rawKey)
	if protocol == "" {
		protocol = config.CustomProtocolOpenAI
	}
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return customprov.ProbeConnectionWithPolicy(probeCtx, protocol, cleanURL, "", rawKey, allowLAN)
}

func (c *SessionCore) testPlannerConnection(ctx context.Context, cfg config.Config, draftSlot config.SecretKey, draftKey []byte, excludeDedicated bool) (time.Duration, error) {
	defer config.ZeroBytes(draftKey)

	clean := cfg.Clone()
	if err := clean.Validate(); err != nil {
		return 0, err
	}
	pr := &probeSecretReader{
		base:    c.secrets,
		overlay: make(map[config.SecretKey][]byte, 1),
	}
	defer pr.zero()
	if excludeDedicated {
		pr.blockedKey = config.SecretKeyPlannerAPIKey
	}
	trimmedDraft := bytes.TrimSpace(draftKey)
	if len(trimmedDraft) > 0 && draftSlot != "" {
		pr.overlay[draftSlot] = bytes.Clone(trimmedDraft)
	}
	var keyBytes []byte
	if config.IsLoopbackEndpoint(clean.Planner.BaseURL) {
		// Strict loopback isolation: NEVER send cloud drafts or cloud keychain secrets to loopback.
		if localTok, lErr := resolveLoopbackToken(clean.LocalLLM, clean.Planner.BaseURL, pr); lErr == nil {
			keyBytes = localTok
		} else {
			return 0, lErr
		}
	} else {
		if k, _, err := config.ResolveSecretWithFallback(
			pr,
			config.SecretKeyPlannerAPIKey,
			config.FallbackSecretKeyForPlanner(clean.Planner),
		); err == nil {
			keyBytes = k
		} else if !config.IsSecretMissing(err) {
			return 0, err
		}
	}
	defer config.ZeroBytes(keyBytes)

	return customprov.ProbeConnectionWithPolicy(ctx, clean.Planner.EffectiveProtocol(), clean.Planner.BaseURL, clean.Planner.Model, keyBytes, clean.Privacy.AllowLANPlaintextHTTP)
}

func loopbackLocalSlotMatches(localCfg config.LocalLLMConfig, rawURL string, key config.SecretKey) bool {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" || !config.IsLoopbackEndpoint(rawURL) {
		return false
	}
	if m, ok := localCfg.MatchManagedLocalEndpointURL(rawURL); ok {
		if localSlot := config.LocalSecretSlotForMode(m); localSlot != "" && key == localSlot {
			return true
		}
	}
	return false
}

func policyDependsOnSecretKey(pol config.SessionPolicy, key config.SecretKey) bool {
	if pol.SecretKey() == key {
		return true
	}
	if key == config.SecretKeyCustomAPIKey && pol.Provider() != config.ProviderCustom && pol.Provider() != config.ProviderMock {
		if pol.Endpoint() != "" && config.VendorFallbackSecretKeyForURL(pol.Endpoint()) == pol.SecretKey() {
			return true
		}
	}
	localCfg := pol.LocalLLM()
	if pol.Provider() == config.ProviderCustom {
		if loopbackLocalSlotMatches(localCfg, pol.Endpoint(), key) {
			return true
		}
		if fb := config.VendorFallbackSecretKeyForURL(pol.Endpoint()); fb == key {
			return true
		}
		sp := pol.Speech()
		if sp.CanTranscribeAudio() {
			if key == config.SecretKeySTTAPIKey || key == config.SecretKeyCustomAPIKey ||
				config.FallbackSecretKeyForSpeechSTT(sp) == key ||
				loopbackLocalSlotMatches(localCfg, sp.STTBaseURL, key) {
				return true
			}
		}
		if sp.TTSEnabled && sp.EffectiveTTSProvider() != config.SpeechTTSNone {
			if key == config.SecretKeyTTSAPIKey || key == config.SecretKeyCustomAPIKey ||
				config.FallbackSecretKeyForSpeechTTS(sp) == key ||
				loopbackLocalSlotMatches(localCfg, sp.TTSBaseURL, key) {
				return true
			}
		}
	}
	if pol.DecisionStrategy() != config.DecisionStrategyLocalOnly && pol.DecisionBackend() != config.DecisionBackendLocal {
		if dsk := pol.DecisionSecretKey(); dsk != "" && key == dsk {
			return true
		}
		if fb := pol.DecisionFallbackSecretKey(); fb != "" && key == fb {
			return true
		}
		if loopbackLocalSlotMatches(localCfg, pol.DecisionEndpoint(), key) {
			return true
		}
	}
	if pol.PlannerEnabled() {
		if key == config.SecretKeyPlannerAPIKey ||
			config.VendorFallbackSecretKeyForURL(pol.PlannerBaseURL()) == key ||
			loopbackLocalSlotMatches(localCfg, pol.PlannerBaseURL(), key) {
			return true
		}
	}
	if gr := pol.Grounding(); gr.Enabled && gr.EffectiveMode() != config.GroundingModeAXOnly {
		if loopbackLocalSlotMatches(localCfg, gr.BaseURL, key) {
			return true
		}
	}
	return false
}

// HasAPIKey reports whether key exists in the OS SecretStore (zeroing fetched bytes immediately).
func (c *SessionCore) HasAPIKey(key config.SecretKey) (bool, error) {
	if c.secrets == nil {
		return false, config.ErrSecretStoreUnsupported
	}
	return c.secrets.Has(key)
}

// HasPrimaryAPIKey reports whether the primary provider's active key slot or any strictly
// origin-verified same-vendor fallback slot exists in the OS SecretStore.
func (c *SessionCore) HasPrimaryAPIKey(p config.ProviderConfig) (bool, error) {
	sk := p.ActiveSecretKey()
	if sk == "" {
		return false, nil
	}
	if c.secrets == nil {
		return false, config.ErrSecretStoreUnsupported
	}
	has, _, err := config.HasSecretWithFallback(c.secrets, sk, config.FallbackSecretKeysForPrimary(p)...)
	return has, err
}

// InvalidateSecretCache clears any cached Keychain existence booleans so subsequent HasAPIKey calls
// re-query the OS credential store directly (e.g., after macOS runloop starts or Keychain unlocks).
func (c *SessionCore) InvalidateSecretCache() {
	if inv, ok := c.secrets.(interface{ InvalidateCache() }); ok {
		inv.InvalidateCache()
	}
}

// SaveConfig validates and atomically persists newCfg inside the serialized lifecycle gate (Pi P1-2, P1-3):
//   - Rejects with ErrReauthInProgress if another start/reauth transition is currently active.
//   - Preserves OnboardingCompleted=true once completed if not explicitly reset.
//   - If an active live session exists and ANY of the 12 security-sensitive SessionPolicy fields changed,
//     tears down the old session (draining async provider cancellations) and emits IssueReauthorizationRequired.
func (c *SessionCore) SaveConfig(newCfg config.Config) (reauthTriggered bool, diffs []string, err error) {
	clean := newCfg.Clone()
	if err := clean.Validate(); err != nil {
		c.emitIssue(control.ClassifyError(err))
		return false, nil, err
	}

	c.opMu.Lock()
	if c.closed {
		c.opMu.Unlock()
		return false, nil, errors.New("session: core closed")
	}
	if c.transitioning {
		c.opMu.Unlock()
		return false, nil, ErrReauthInProgress
	}
	c.transitioning = true
	return c.commitConfigWhileTransitioning(clean)
}

// SaveConfigPatch clones the latest SessionCore config under opMu, applies mutate, validates,
// persists, and runs full SaveConfig session reconciliation atomically without stale-snapshot races.
// mutate must be a pure config transform and must not call back into SessionCore.
func (c *SessionCore) SaveConfigPatch(mutate func(*config.Config)) (needReauth bool, err error) {
	c.opMu.Lock()
	if c.closed {
		c.opMu.Unlock()
		return false, errors.New("session: core closed")
	}
	if c.transitioning {
		c.opMu.Unlock()
		return false, ErrReauthInProgress
	}
	c.transitioning = true
	next := c.cfg.Clone()
	if mutate != nil {
		mutate(&next)
	}
	if err := next.Validate(); err != nil {
		c.transitioning = false
		c.opMu.Unlock()
		c.emitIssue(control.ClassifyError(err))
		return false, err
	}
	reauth, _, err := c.commitConfigWhileTransitioning(next)
	return reauth, err
}

// commitConfigWhileTransitioning MUST be called with c.opMu held and c.transitioning == true.
// It always releases c.opMu and resets c.transitioning = false before returning.
func (c *SessionCore) commitConfigWhileTransitioning(clean config.Config) (reauthTriggered bool, diffs []string, err error) {
	locked := true
	holdingTransition := true
	defer func() {
		if !holdingTransition {
			return
		}
		if locked {
			c.transitioning = false
			holdingTransition = false
			c.opMu.Unlock()
			return
		}
		c.opMu.Lock()
		c.transitioning = false
		holdingTransition = false
		c.opMu.Unlock()
	}()

	// Never let a stale Settings snapshot silently regress OnboardingCompleted back to false (Pi P2-9).
	if c.cfg.UI.OnboardingCompleted {
		clean.UI.OnboardingCompleted = true
	}
	if c.cfgStore != nil {
		if err := c.cfgStore.Save(clean); err != nil {
			locked = false
			holdingTransition = false
			c.transitioning = false
			c.opMu.Unlock()
			c.emitIssue(control.ClassifyError(err))
			return false, nil, err
		}
	}

	oldRoute := c.cfg.Audio.OutputRoute
	oldShare := c.cfg.Share
	c.cfg = clean
	c.rebuildDecisionRouterLocked()

	var oldEngine *tutor.TutorEngine
	var staleSandboxEngine *tutor.TutorEngine
	var stopGen uint64
	if c.activePolicy != nil && c.activeSandboxID == "" {
		pinned := ""
		if len(clean.Share.AuthorizedDisplayIDs) == 1 {
			pinned = clean.Share.AuthorizedDisplayIDs[0]
		} else if len(c.activePolicy.AuthorizedDisplayIDs()) > 0 {
			pinned = c.activePolicy.AuthorizedDisplayIDs()[0]
		}
		candPol, polErr := config.BuildSessionPolicy(config.SessionPolicyInput{
			Config:          clean,
			SessionID:       c.activePolicy.SessionID(),
			Epoch:           c.activePolicy.Epoch(),
			PinnedDisplayID: pinned,
			MicAllowed:      c.activePolicy.MicAllowed(),
		})
		if polErr != nil {
			reauthTriggered = true
			diffs = []string{"policy_invalidated"}
		} else {
			reauthTriggered, diffs = c.activePolicy.RequiresReauthorization(candPol)
		}
		if reauthTriggered {
			oldEngine = c.activeEngine
			c.activeEngine = nil
			c.activePolicy = nil
			c.activeResolvedSecretSlot = ""
			stopGen = c.sharingStateGen.Add(1)
		}
	} else if c.activePolicy != nil && c.activeSandboxID != "" && clean.Provider.Active != config.ProviderMock {
		// Audit P0-5: When user switches from default offline mock sandbox to a real BYOK cloud provider,
		// retire the pre-started offline sandbox so subsequent prompts route to the configured cloud provider
		// instead of silently replying with mock sandbox output.
		staleSandboxEngine = c.activeEngine
		c.activeEngine = nil
		c.activePolicy = nil
		c.activeResolvedSecretSlot = ""
		c.activeSandboxID = ""
		stopGen = c.sharingStateGen.Add(1)
	}
	gate := c.echoGate
	c.opMu.Unlock()
	locked = false

	c.applyRuntimePreferences(clean)
	if shareSelectionInvalidatesPortalToken(oldShare, clean.Share) {
		c.clearPortalRestoreTokenIfLinux()
	}
	if oldRoute != clean.Audio.OutputRoute && gate != nil {
		gate.SetRoute(toMediaRoute(clean.Audio.OutputRoute), c.epochs.Current())
	}

	if staleSandboxEngine != nil {
		c.applySharingOverlayIfLatest(stopGen, false, nil)
		rep := staleSandboxEngine.StopSession(control.StopSourceSettingsChange, "sandbox retired after config update")
		c.overlays.ClearAll(rep.NewEpoch)
		c.overlays.NotifySessionStopped()
		c.closeEngineAsync(staleSandboxEngine)
		c.notifyPhase(control.SessionPhaseStopped, rep.NewEpoch)
	}

	if reauthTriggered {
		c.applySharingOverlayIfLatest(stopGen, false, nil)
		c.teardownEngineForReauth(oldEngine, "sensitive settings changed: "+strings.Join(diffs, ","))
		if clean.Share.DefaultShareMode == domain.ShareDisabled {
			c.emitIssue(control.NewIssue(control.IssueNoAuthorizedDisplay))
		} else {
			c.emitIssue(control.NewIssue(control.IssueReauthorizationRequired))
		}
	}
	return reauthTriggered, diffs, nil
}

func buildSessionBudget(pol config.SessionPolicy) *control.SessionBudget {
	var limits control.BudgetLimits
	switch pol.Provider() {
	case config.ProviderGemini:
		limits = control.DefaultGeminiLiveLimits()
	default:
		limits = control.DefaultQwenLimits()
	}
	if pol.MaxSessionDuration() > 0 {
		limits.MaxSessionDuration = pol.MaxSessionDuration()
	}
	limits.SoftCostWarningUSD = pol.SoftCostWarningUSD()
	limits.MaxEstimatedCostUSD = pol.HardCostLimitUSD()
	return control.NewSessionBudget(limits)
}

func (c *SessionCore) teardownEngineForReauth(oldEngine *tutor.TutorEngine, detail string) {
	c.AbortPTT(PTTSourceAny, 0, false)
	c.resetHandsFreeBuffers(c.epochs.Current())
	if oldEngine != nil {
		oldEngine.StopSession(control.StopSourceSettingsChange, detail)
		done := make(chan struct{})
		go func() {
			_ = oldEngine.Close()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			c.logger.Warn("reauth teardown wait timed out; escalating to safety stop")
			ev := c.epochs.Revoke(domain.RevokeEscTerminate, "reauth teardown timeout")
			c.state.OnEpochRevoked(ev.NewEpoch)
			c.notifyPhase(control.SessionPhaseStoppedForSafety, ev.NewEpoch)
			c.overlays.ClearAll(ev.NewEpoch)
			return
		}
	}
	c.overlays.ClearAll(c.epochs.Current())
	c.notifyPhase(control.SessionPhaseStopped, c.epochs.Current())
}

// closeEngineAsync closes oldEngine off the UI main thread while tracking it in closeWg so
// SessionCore.Close() waits cleanly and UI Stop/Topology callbacks never freeze (Pi P2-3).
func (c *SessionCore) closeEngineAsync(oldEngine *tutor.TutorEngine) {
	if oldEngine == nil {
		return
	}
	c.closeWg.Add(1)
	go func() {
		defer c.closeWg.Done()
		_ = oldEngine.Close()
	}()
}

// StartSandboxSession launches an offline zero-network, zero-permission session bound strictly
// to ProviderMock and one of the 3 canonical sandboxes (FlyerAnnotate, GuideFinder, MockForm).
// Serialized under transitioning so concurrent starts/saves never leak dual engines (Pi P1-2).
func (c *SessionCore) StartSandboxSession(ctx context.Context, sandboxID string) error {
	spec, ok := tutor.SandboxByID(sandboxID)
	if !ok {
		return fmt.Errorf("session: unknown sandbox %q", sandboxID)
	}

	c.opMu.Lock()
	if c.closed {
		c.opMu.Unlock()
		return errors.New("session: core closed")
	}
	if c.transitioning {
		c.opMu.Unlock()
		return ErrReauthInProgress
	}
	c.transitioning = true
	cfg := c.cfg.Clone()
	prev := c.activeEngine
	c.opMu.Unlock()

	defer func() {
		c.opMu.Lock()
		c.transitioning = false
		c.opMu.Unlock()
	}()

	if _, ok := c.overlays.DisplayOverlayGeometry(spec.DisplayID); !ok {
		_, _ = c.overlays.BindDisplay(spec.DisplayID, spec.LogicalSize, domain.Point{}, 0)
	}

	cfg.Provider.Active = config.ProviderMock
	cfg.Share = config.ShareConfig{
		DefaultShareMode:     domain.SharePinnedDisplay,
		AuthorizedDisplayIDs: []string{spec.DisplayID},
		IncludeSecondaryTile: false,
	}

	// Tear down previous engine cleanly BEFORE starting replacement (guarantees <= 1 active provider).
	if prev != nil {
		c.AbortPTT(PTTSourceAny, 0, false)
		var prevStopGen uint64
		c.opMu.Lock()
		if c.activeEngine == prev {
			c.activeEngine = nil
			c.activePolicy = nil
			c.activeResolvedSecretSlot = ""
			c.activeSandboxID = ""
			prevStopGen = c.sharingStateGen.Add(1)
		}
		c.opMu.Unlock()
		if prevStopGen != 0 {
			c.applySharingOverlayIfLatest(prevStopGen, false, nil)
		}
		_ = prev.Close()
	}

	seq := c.sessionSeq.Add(1)
	ep := c.epochs.Current()
	if seq > 1 || prev != nil {
		ep = c.epochs.Revoke(domain.RevokeEscPause, "start sandbox session").NewEpoch
	}
	c.opMu.Lock()
	preGen := c.sharingStateGen.Add(1)
	c.opMu.Unlock()
	c.applySharingOverlayIfLatest(preGen, false, nil)
	c.overlays.ClearAll(ep)
	sid := fmt.Sprintf("sandbox-%s-%d", spec.ID, seq)
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:           cfg,
		SessionID:        sid,
		Epoch:            ep,
		PinnedDisplayID:  spec.DisplayID,
		MicAllowed:       false,
		ResponseLanguage: string(c.EffectiveLanguage()),
		CreatedAt:        c.nowFn(),
	})
	if err != nil {
		return err
	}
	budget := buildSessionBudget(pol)
	prov, err := c.buildProv(pol, nil, budget)
	if err != nil {
		return err
	}
	eng, err := tutor.NewTutorEngine(tutor.Options{
		Policy:          pol,
		Provider:        prov,
		Epochs:          c.epochs,
		State:           c.state,
		Budget:          budget,
		Overlay:         c.overlays,
		Audio:           c.audio,
		Revisions:       c.overlays,
		ExclusionHealth: c.exclHealth,
		Callbacks:       c.buildEngineCallbacks(spec.ID, sid),
		NowFn:           c.nowFn,
	})
	if err != nil {
		_ = prov.Close()
		return err
	}
	if err := eng.Start(ctx); err != nil {
		_ = eng.Close()
		return err
	}

	c.opMu.Lock()
	if c.closed {
		c.opMu.Unlock()
		_ = eng.Close()
		return errors.New("session: core closed")
	}
	c.activeEngine = eng
	c.activePolicy = &pol
	c.activeResolvedSecretSlot = ""
	c.activeTranscriptCap = prov.Capabilities().UserTranscriptCap
	c.activeSandboxID = spec.ID
	c.prevTargetRect = domain.Rect{}
	c.prevTargetWin = domain.WindowIdentity{}
	c.echoGate.Reset(ep)
	c.resetHandsFreeBuffers(ep)
	sbGen := c.sharingStateGen.Add(1)
	c.opMu.Unlock()

	c.clearIssue()
	// Offline sandbox runs against synthetic fixture frames, NOT live OS desktop screen sharing.
	// Keep sharingActive=false so idle full-screen Overlay windows stay Hidden until actual
	// sandbox annotations arrive or the user explicitly starts a live desktop sharing session.
	c.applySharingOverlayIfLatest(sbGen, false, nil)
	c.notifyPhase(control.SessionPhaseActive, ep)
	return nil
}

// StartLiveSession starts a real desktop Tutor session (Mock, Qwen, or Gemini) under the
// serialized transitioning gate (Pi P1-2):
//  1. Validates config, BYOK key, M1 permissions, live display topology, and ExclusionHealth
//     BEFORE tearing down any currently running session (so failed starts never destroy healthy state!).
//  2. Serializes against concurrent StartLiveSession / SaveConfig / SaveAPIKey so dual providers
//     and stale-config starts are impossible.
func (c *SessionCore) StartLiveSession(ctx context.Context) error {
	c.opMu.Lock()
	if c.closed {
		c.opMu.Unlock()
		return errors.New("session: core closed")
	}
	if c.transitioning {
		c.opMu.Unlock()
		return ErrReauthInProgress
	}
	// Codex P1-25: Refuse to restart live desktop sharing while Replay window is open without verified exclusion!
	if c.replayVisible.Load() && !c.IsExclusionVerified() {
		c.opMu.Unlock()
		return errors.New("session: cannot start screen sharing while Replay window is open without verified capture exclusion")
	}
	c.transitioning = true
	myStopSeq := c.stopSeq.Load()
	c.startGen++
	myStartGen := c.startGen
	startCtx, startCancel := context.WithCancel(ctx)
	c.startCancel = startCancel
	cfg := c.cfg.Clone()
	startConsentRev := c.consentRev.Load()
	liveDisplays := slices.Clone(c.liveDisplays)
	prev := c.activeEngine
	c.opMu.Unlock()

	isAborted := func() bool {
		return c.stopSeq.Load() != myStopSeq || startCtx.Err() != nil
	}

	holdingTransition := true
	defer func() {
		startCancel()
		if !holdingTransition {
			return
		}
		c.opMu.Lock()
		if c.startGen == myStartGen {
			c.startCancel = nil
		}
		c.transitioning = false
		c.opMu.Unlock()
	}()
	preparedLiveProtection := false
	startedOK := false
	defer func() {
		if !startedOK && preparedLiveProtection && c.cb.OnPrepareLiveCaptureProtection != nil {
			if !c.IsLiveSharingSessionActive() {
				c.cb.OnPrepareLiveCaptureProtection(false)
			}
		}
	}()

	if err := cfg.Validate(); err != nil {
		c.emitIssue(control.ClassifyError(err))
		return err
	}
	if missing := MissingThirdPartyAIConsents(cfg); len(missing) > 0 {
		if c.cb.OnAIConsentRequired != nil {
			c.cb.OnAIConsentRequired(missing)
		}
		return ErrThirdPartyAIConsentRequired
	}

	var secretReader config.SecretReader
	var resolvedPrimarySlot config.SecretKey
	if sk := cfg.Provider.ActiveSecretKey(); sk != "" {
		keyOptional := cfg.Provider.Active == config.ProviderCustom && config.IsKeylessLocalEndpoint(cfg.Provider.CustomBaseURL, cfg.Privacy.AllowLANPlaintextHTTP)
		if c.secrets == nil {
			if keyOptional {
				secretReader = config.NewMemorySecretStore()
			} else {
				c.emitIssue(control.NewIssue(control.IssueSecretStoreUnavailable))
				return config.ErrSecretStoreUnsupported
			}
		} else {
			fallbacks := config.FallbackSecretKeysForPrimary(cfg.Provider)
			has, matchedSlot, err := config.HasSecretWithFallback(c.secrets, sk, fallbacks...)
			if err != nil && !keyOptional {
				c.emitIssue(control.ClassifyError(err))
				return err
			}
			if !has && !keyOptional {
				c.emitIssue(control.NewIssue(control.IssueAPIKeyMissing))
				return config.ErrSecretNotFound
			}
			if has {
				resolvedPrimarySlot = matchedSlot
			}
			secretReader = c.secrets
			if len(fallbacks) > 0 {
				secretReader = primaryFallbackSecretReader{base: c.secrets, primary: sk, fallbacks: fallbacks}
			}
		}
	}

	perms := c.queryPermissions()
	if cfg.Share.DefaultShareMode != domain.ShareDisabled && !perms.ScreenGranted() {
		c.emitIssue(control.NewIssue(control.IssueScreenPermissionRequired))
		return errors.New("session: screen recording permission required")
	}
	// Custom HTTP models accept audio ONLY when standalone STT is configured (Astra R07 + v0.3.0 STT).
	providerSupportsAudio := cfg.Provider.Active != config.ProviderCustom || cfg.Speech.CanTranscribeAudio()
	micAllowed := providerSupportsAudio && cfg.Audio.MicEnabled && perms.MicGranted()
	micAdvisoryNeeded := providerSupportsAudio && cfg.Audio.MicEnabled && !perms.MicGranted()

	visibleIDs := make([]string, 0, len(liveDisplays))
	for _, d := range liveDisplays {
		visibleIDs = append(visibleIDs, d.DisplayID)
	}
	validIDs, _, hasAuth := config.ValidateAuthorizedDisplaysAgainstTopology(cfg.Share, visibleIDs)
	pinnedID := ""
	if cfg.Share.DefaultShareMode == domain.SharePinnedDisplay {
		if !hasAuth || len(validIDs) != 1 {
			c.emitIssue(control.NewIssue(control.IssueNoAuthorizedDisplay))
			return privacy.ErrNoAuthorizedDisplay
		}
		pinnedID = validIDs[0]
	} else if cfg.Share.DefaultShareMode != domain.ShareDisabled && !hasAuth {
		c.emitIssue(control.NewIssue(control.IssueNoAuthorizedDisplay))
		return privacy.ErrNoAuthorizedDisplay
	}

	// Build candidate policy first and run mandatory ExclusionHealth verification BEFORE tearing down prev.
	probePol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:           cfg,
		SessionID:        "verify-probe",
		Epoch:            c.epochs.Current(),
		PinnedDisplayID:  pinnedID,
		MicAllowed:       micAllowed,
		ResponseLanguage: string(c.EffectiveLanguage()),
		CreatedAt:        c.nowFn(),
	})
	if err != nil {
		c.emitIssue(control.ClassifyError(err))
		return err
	}
	if probePol.ScreenSharingAllowed() {
		if isAborted() {
			return context.Canceled
		}
		if c.observer != nil {
			if prep, ok := c.observer.(capturePreparer); ok {
				if err := c.runPrepareCapture(startCtx, prep); err != nil {
					if !errors.Is(err, context.Canceled) && c.stopSeq.Load() == myStopSeq {
						c.emitIssue(control.ClassifyError(err))
					}
					if isAborted() {
						return context.Canceled
					}
					return err
				}
			}
		}
		if isAborted() {
			return context.Canceled
		}
		// Enable OS capture-exclusion protection (e.g. Windows WDA_EXCLUDEFROMCAPTURE) on our own
		// windows BEFORE running the self-pollution verification probe so visible own windows are
		// not falsely reported as unprotected/degraded on the first capture.
		if c.cb.OnPrepareLiveCaptureProtection != nil {
			preparedLiveProtection = true
			if !c.cb.OnPrepareLiveCaptureProtection(true) {
				err := errors.New("session: timed out applying window capture protection before live capture")
				if !isAborted() {
					c.emitIssue(control.ClassifyError(err))
					return err
				}
				return context.Canceled
			}
		}
		if isAborted() {
			return context.Canceled
		}
		if c.observer != nil {
			if err := c.verifyExclusionHealth(startCtx, probePol, true); err != nil {
				if isAborted() || errors.Is(err, context.Canceled) {
					return context.Canceled
				}
				return err
			}
		}
	}

	if isAborted() {
		return context.Canceled
	}

	// Validation & ExclusionHealth succeeded: now tear down prior engine cleanly before connecting new provider.
	if prev != nil {
		c.AbortPTT(PTTSourceAny, 0, false)
		var prevStopGen uint64
		c.opMu.Lock()
		if c.activeEngine == prev {
			c.activeEngine = nil
			c.activePolicy = nil
			c.activeResolvedSecretSlot = ""
			c.activeSandboxID = ""
			prevStopGen = c.sharingStateGen.Add(1)
		}
		c.opMu.Unlock()
		if prevStopGen != 0 {
			c.applySharingOverlayIfLatest(prevStopGen, false, nil)
		}
		_ = prev.Close()
	}

	seq := c.sessionSeq.Add(1)
	ep := c.epochs.Current()
	if seq > 1 || prev != nil {
		ep = c.epochs.Revoke(domain.RevokeEscPause, "start live tutor session").NewEpoch
	}
	c.overlays.ClearAll(ep)
	sid := fmt.Sprintf("live-%s-%d", cfg.Provider.Active, seq)
	c.resetSessionCostTracking(sid)
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:           cfg,
		SessionID:        sid,
		Epoch:            ep,
		PinnedDisplayID:  pinnedID,
		MicAllowed:       micAllowed,
		ResponseLanguage: string(c.EffectiveLanguage()),
		CreatedAt:        c.nowFn(),
	})
	if err != nil {
		c.emitIssue(control.ClassifyError(err))
		return err
	}

	budget := buildSessionBudget(pol)
	prov, err := c.buildProviderForPolicy(pol, secretReader, budget)
	if err != nil {
		c.emitIssue(control.ClassifyError(err))
		return err
	}

	eng, err := tutor.NewTutorEngine(tutor.Options{
		Policy:          pol,
		Provider:        prov,
		Epochs:          c.epochs,
		State:           c.state,
		Budget:          budget,
		Overlay:         c.overlays,
		Audio:           c.audio,
		Revisions:       c.overlays,
		ExclusionHealth: c.exclHealth,
		Decider:         c.ActiveDecisionRouter(),
		Callbacks:       c.buildEngineCallbacks("", sid),
		NowFn:           c.nowFn,
	})
	if err != nil {
		_ = prov.Close()
		c.emitIssue(control.ClassifyError(err))
		return err
	}

	if isAborted() {
		_ = eng.Close()
		return context.Canceled
	}
	if err := eng.Start(startCtx); err != nil {
		_ = eng.Close()
		if isAborted() || errors.Is(err, context.Canceled) {
			return context.Canceled
		}
		c.emitIssue(control.ClassifyError(err))
		return err
	}

	c.opMu.Lock()
	if c.closed {
		c.opMu.Unlock()
		_ = eng.Close()
		return errors.New("session: core closed")
	}
	if c.stopSeq.Load() != myStopSeq || startCtx.Err() != nil {
		c.opMu.Unlock()
		_ = eng.Close()
		return context.Canceled
	}
	// Codex P1-1: Re-check replayVisible atomically under opMu right before installing the live engine!
	if c.replayVisible.Load() && pol.ScreenSharingAllowed() && !c.IsExclusionVerified() {
		c.opMu.Unlock()
		_ = eng.Close()
		return errors.New("session: cannot activate screen sharing while Replay window is open without verified capture exclusion")
	}
	// Codex Shard A P1-A1: Fail closed if third-party AI consent was revoked or became insufficient
	// while StartLiveSession was connecting off-lock.
	if len(RequiredThirdPartyAIProviders(cfg)) > 0 {
		missingNow := missingThirdPartyAIConsentsForPrivacy(cfg, c.cfg.Privacy)
		if c.consentRev.Load() != startConsentRev || len(missingNow) > 0 {
			c.opMu.Unlock()
			_ = eng.Close()
			if len(missingNow) > 0 && c.cb.OnAIConsentRequired != nil {
				c.cb.OnAIConsentRequired(missingNow)
			}
			return ErrThirdPartyAIConsentRequired
		}
	}
	c.activeEngine = eng
	c.activePolicy = &pol
	c.activeResolvedSecretSlot = resolvedPrimarySlot
	c.activeTranscriptCap = prov.Capabilities().UserTranscriptCap
	c.activeSandboxID = ""
	c.prevTargetRect = domain.Rect{}
	c.prevTargetWin = domain.WindowIdentity{}
	c.privacyPaused.Store(false)
	c.lastActivityNano.Store(c.nowFn().UnixNano())
	gateCfg := media.DefaultEchoGateConfig()
	gateCfg.Route = toMediaRoute(cfg.Audio.OutputRoute)
	gateCfg.PlaybackRef = c.playbackRef
	gateCfg.EnableExperimentalEchoFilter = pol.EnableExperimentalEchoFilter()
	c.echoGate = media.NewEchoGate(ep, c.clock, gateCfg)
	swCfg := media.DefaultSleepWakeConfig()
	swCfg.PreRollMillis = pol.PreRollMillis()
	var activeJudge tutor.TurnJudge = heuristicTurnJudgeAdapter{}
	if pol.EnableFastTurnJudge() {
		if fj, fjErr := tutor.NewOpenAICompatTurnJudge(tutor.OpenAICompatTurnJudgeOptions{
			Policy:  pol,
			Secrets: secretReader,
			Budget:  budget,
			IsFresh: func(sessID string, checkEp, _, _ uint64) bool {
				c.opMu.Lock()
				curEng := c.activeEngine
				curPol := c.activePolicy
				c.opMu.Unlock()
				if curEng == nil || curPol == nil {
					return false
				}
				return curPol.SessionID() == sessID && curEng.CurrentEpoch() == checkEp && !c.isPrivacyPaused(curPol)
			},
			NowFn: c.nowFn,
		}); fjErr == nil {
			activeJudge = fj
		}
	}
	c.hfMu.Lock()
	c.sleepWake = media.NewSleepWakeController(swCfg)
	c.ledger = tutor.NewSessionLedger(pol.SessionID(), ep, 256, c.nowFn)
	c.scheduler = tutor.NewPoliteScheduler(pol.SessionID(), tutor.DefaultPoliteSchedulerConfig(), c.nowFn)
	c.turnJudge = activeJudge
	c.hfMu.Unlock()
	c.resetHandsFreeBuffers(ep)
	// Keep c.transitioning = true (holdingTransition = true) until idle watcher, automatic
	// Hands-Free startup, sharing-border activation, and phase notification complete (Shard B P1-2).
	c.opMu.Unlock()

	if isAborted() {
		c.uninstallAbortedStartupEngine(eng, pol.SessionID(), false)
		return context.Canceled
	}

	// Schedule automatic background idle power watcher (Tier 1 sleep + Tier 2 hard disconnect; Codex P1).
	c.startIdlePowerWatcher(pol.SessionID())

	// Production continuous Hands-Free streaming when opted in and mic supports streaming (Codex P1).
	var hfErr error
	if pol.HandsFreeAllowed() && c.mic != nil {
		if _, ok := c.mic.(HandsFreeStreamHandle); ok {
			if isAborted() {
				c.uninstallAbortedStartupEngine(eng, pol.SessionID(), false)
				return context.Canceled
			}
			if hfErr = c.startHandsFreeInternal(true); hfErr != nil {
				c.logger.Warn("failed to start hands-free mic stream", "err", hfErr)
			}
			if isAborted() {
				c.uninstallAbortedStartupEngine(eng, pol.SessionID(), true)
				return context.Canceled
			}
		}
	}

	// Re-verify session ownership under opMu before illuminating sharing borders or emitting active phase.
	// Never notify c.overlays while holding c.opMu (prevents AB-BA deadlock with UI main thread).
	c.opMu.Lock()
	abortedNow := c.stopSeq.Load() != myStopSeq || startCtx.Err() != nil
	stillValid := !c.closed && !abortedNow && c.activeEngine == eng && c.activePolicy != nil && c.activePolicy.Epoch() == ep
	var startGen uint64
	if stillValid {
		startGen = c.sharingStateGen.Add(1)
	}
	c.opMu.Unlock()
	if !stillValid {
		if abortedNow {
			c.uninstallAbortedStartupEngine(eng, pol.SessionID(), true)
			return context.Canceled
		}
		return errors.New("session: startup superseded by stop or close")
	}
	c.applySharingOverlayIfLatest(startGen, pol.ScreenSharingAllowed(), pol.AuthorizedDisplayIDs())
	c.opMu.Lock()
	abortedNow = c.stopSeq.Load() != myStopSeq || startCtx.Err() != nil
	stillValid = !c.closed && !abortedNow && c.activeEngine == eng && c.activePolicy != nil && c.activePolicy.Epoch() == ep
	var rollbackGen uint64
	if !stillValid {
		rollbackGen = c.sharingStateGen.Add(1)
	}
	c.opMu.Unlock()
	if !stillValid {
		c.applySharingOverlayIfLatest(rollbackGen, false, nil)
		if abortedNow {
			c.uninstallAbortedStartupEngine(eng, pol.SessionID(), true)
			return context.Canceled
		}
		return errors.New("session: startup superseded by stop or close")
	}

	// Audit P0-8 & P1-8: Clear stale error banners on successful start (preserving non-fatal mic advisory
	// if mic is enabled but ungranted or Hands-Free failed to start), and illuminate blue sharing borders
	// ONLY on authorized displays!
	if micAdvisoryNeeded {
		c.emitIssue(control.NewIssue(control.IssueMicPermissionDenied))
	} else if hfErr != nil {
		iss := control.ClassifyError(hfErr)
		if iss.Code == control.IssueNetworkDisconnected {
			iss = control.NewIssue(control.IssueMicPermissionDenied)
		}
		c.emitIssue(iss)
	} else {
		c.clearIssue()
	}
	c.notifyPhase(control.SessionPhaseActive, ep)
	if !pol.ScreenSharingAllowed() || c.IsLiveSharingSessionActive() {
		startedOK = true
	}
	return nil
}

type capturePreparer interface {
	PrepareCapture(ctx context.Context) error
}

func (c *SessionCore) uninstallAbortedStartupEngine(eng *tutor.TutorEngine, sessionID string, stopVoice bool) {
	c.opMu.Lock()
	owned := c.activeEngine == eng
	var stopGen uint64
	if owned {
		c.activeEngine = nil
		c.activePolicy = nil
		c.activeResolvedSecretSlot = ""
		c.activeSandboxID = ""
		c.prevTargetRect = domain.Rect{}
		c.prevTargetWin = domain.WindowIdentity{}
		stopGen = c.sharingStateGen.Add(1)
	}
	c.opMu.Unlock()
	if !owned {
		return
	}
	if stopVoice {
		c.pttMu.Lock()
		leaseMatches := c.pttLease.Active && c.pttLease.SessionID == sessionID
		c.pttMu.Unlock()
		if leaseMatches {
			c.revokeAllVoicePipelinesSync()
		} else {
			c.pttMu.Lock()
			idleCancel := c.idleCancel
			c.idleCancel = nil
			c.pttMu.Unlock()
			if idleCancel != nil {
				idleCancel()
			}
		}
	} else {
		c.pttMu.Lock()
		idleCancel := c.idleCancel
		c.idleCancel = nil
		c.pttMu.Unlock()
		if idleCancel != nil {
			idleCancel()
		}
	}
	c.applySharingOverlayIfLatest(stopGen, false, nil)
	_ = eng.Close()
}

func shareSelectionInvalidatesPortalToken(prev, next config.ShareConfig) bool {
	if !slices.Equal(prev.AuthorizedDisplayIDs, next.AuthorizedDisplayIDs) {
		return true
	}
	return next.DefaultShareMode == domain.ShareDisabled && prev.DefaultShareMode != domain.ShareDisabled
}

func (c *SessionCore) clearPortalRestoreTokenIfLinux() {
	if c.hostOS != "linux" {
		return
	}
	tokPath, err := config.DefaultPortalRestoreTokenPath()
	if err != nil {
		if c.logger != nil {
			c.logger.Warn("resolve portal restore token path failed", "err", err)
		}
		return
	}
	if err := config.RemovePortalRestoreToken(tokPath); err != nil {
		if c.logger != nil {
			c.logger.Warn("remove stale portal restore token failed", "err", err)
		}
	}
}

func (c *SessionCore) runPrepareCapture(ctx context.Context, prep capturePreparer) error {
	prepCtx, prepCancel := context.WithTimeout(ctx, 60*time.Second)
	defer prepCancel()
	err := prep.PrepareCapture(prepCtx)
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return fmt.Errorf("portal screencast: capture preparation timed out: %w", err)
	}
	return err
}

// PrecheckPTT performs non-invasive eligibility checks before idle PTT auto-start so
// disabled/denied microphone or text-only Custom HTTP providers never trigger a Wayland
// Portal dialog or cloud connection.
func (c *SessionCore) PrecheckPTT() error {
	if c == nil {
		return ErrSessionNotActive
	}
	c.opMu.Lock()
	if c.closed {
		c.opMu.Unlock()
		return errors.New("session: core closed")
	}
	if c.transitioning {
		c.opMu.Unlock()
		return ErrReauthInProgress
	}
	cfg := c.cfg.Clone()
	c.opMu.Unlock()

	if cfg.Provider.Active == config.ProviderCustom && !cfg.Speech.CanTranscribeAudio() {
		c.emitIssue(control.NewLocalizedIssue(control.IssueCustomHTTPTextOnly, c.nowFn()))
		return tutor.ErrAudioInputNotSupported
	}
	if !cfg.Audio.MicEnabled {
		c.emitIssue(control.NewIssue(control.IssueMicPermissionDenied))
		return ErrPTTBlockedSafety
	}
	if !c.queryPermissions().MicGranted() {
		c.emitIssue(control.NewIssue(control.IssueMicPermissionDenied))
		return ErrPTTBlockedSafety
	}
	return nil
}

// HasActiveSession reports whether a live or sandbox Tutor session is currently installed and not stopped.
// Non-blocking; checks engine phase outside opMu to avoid lock-order inversion.
func (c *SessionCore) HasActiveSession() bool {
	if c == nil {
		return false
	}
	c.opMu.Lock()
	eng := c.activeEngine
	hasPol := c.activePolicy != nil
	c.opMu.Unlock()
	if eng == nil || !hasPol {
		return false
	}
	ph := eng.Phase()
	return ph != control.SessionPhaseStopped && ph != control.SessionPhaseStoppedForSafety
}

// verifyExclusionHealth executes a verification observation via DetailedObserver.
// explicitUserRecovery is true ONLY on explicit user-initiated StartLiveSession; passive mid-turn
// re-checks NEVER auto-clear sticky HealthBlocked (Pi P2-2).
func (c *SessionCore) verifyExclusionHealth(ctx context.Context, pol config.SessionPolicy, explicitUserRecovery bool) error {
	if c.exclHealth.Snapshot().State == privacy.HealthBlocked {
		if !explicitUserRecovery {
			c.emitIssue(control.NewIssue(control.IssueSelfPollutionDetected))
			return privacy.ErrSelfPollutedCapture
		}
		c.exclHealth.BeginRecoveryVerification("explicit_user_session_restart")
	}
	for attempt := 0; attempt < 2; attempt++ {
		probeGen, ok := c.exclHealth.BeginVerifying()
		if !ok {
			c.emitIssue(control.NewIssue(control.IssueSelfPollutionDetected))
			return privacy.ErrSelfPollutedCapture
		}

		out, capErr := c.observer.CaptureDetailed(ctx, pol.CaptureRequest(1920))
		if errors.Is(capErr, privacy.ErrCaptureBlockedSensitive) {
			c.emitIssue(control.NewIssue(control.IssueSensitiveWindowPaused))
			return capErr
		}
		if errors.Is(capErr, privacy.ErrNoAuthorizedDisplay) || errors.Is(capErr, privacy.ErrShareDisabled) {
			c.emitIssue(control.NewIssue(control.IssueNoAuthorizedDisplay))
			return capErr
		}

		dispRev, _ := c.overlays.CurrentRevisions()
		obsRev := max(out.DisplayRevision, dispRev)
		health := c.exclHealth.RecordObservation(probeGen, obsRev, out.Exclusion, out.SelfPollution, capErr)
		if errors.Is(capErr, context.Canceled) && health != privacy.HealthBlocked {
			return capErr
		}
		switch health {
		case privacy.HealthHealthy:
			return nil
		case privacy.HealthDegraded:
			c.emitIssue(control.NewIssue(control.IssueExclusionDegraded))
			return nil
		case privacy.HealthBlocked:
			c.emitIssue(control.NewIssue(control.IssueSelfPollutionDetected))
			if capErr != nil {
				return capErr
			}
			return privacy.ErrSelfPollutedCapture
		default:
			if attempt == 0 && health == privacy.HealthUnknown && capErr == nil && !out.SelfPollution.Polluted && out.Exclusion != privacy.ExclusionFailed {
				continue
			}
			if capErr != nil {
				c.emitIssue(control.ClassifyError(capErr))
				return capErr
			}
			c.emitIssue(control.NewIssue(control.IssueSelfPollutionDetected))
			return tutor.ErrExclusionUnverified
		}
	}
	c.emitIssue(control.NewIssue(control.IssueSelfPollutionDetected))
	return tutor.ErrExclusionUnverified
}

// HandleDisplaysChanged reconciles display topology changes atomically (Pi P1-7, P2-3):
//  1. Updates OverlayManager (clearing stale annotations & advancing DisplayRevision).
//  2. Invalidates ExclusionHealth so subsequent captures MUST re-verify before uploading.
//  3. If an active live session's authorized display vanished, synchronously stops local pipelines
//     and closes the provider asynchronously (never freezing the UI main thread!).
func (c *SessionCore) HandleDisplaysChanged(displays []tutor.OverlayGeometry) (dispRev uint64, stopped bool) {
	dispRev = c.overlays.UpdateDisplays(displays, 0)
	c.exclHealth.OnTopologyOrOverlayChanged(dispRev, "display_topology_changed")

	visibleIDs := make([]string, 0, len(displays))
	for _, d := range displays {
		if id := strings.TrimSpace(d.DisplayID); id != "" {
			visibleIDs = append(visibleIDs, id)
		}
	}

	c.opMu.Lock()
	c.liveDisplays = slices.Clone(displays)
	var stopEngine *tutor.TutorEngine
	var stopGen uint64
	if c.activePolicy != nil && c.activeSandboxID == "" && c.activePolicy.ScreenSharingAllowed() {
		shareCfg := config.ShareConfig{
			DefaultShareMode:     c.activePolicy.ShareMode(),
			AuthorizedDisplayIDs: c.activePolicy.AuthorizedDisplayIDs(),
			IncludeSecondaryTile: c.activePolicy.IncludeSecondaryTile(),
		}
		_, _, hasAuth := config.ValidateAuthorizedDisplaysAgainstTopology(shareCfg, visibleIDs)
		if !hasAuth {
			stopEngine = c.activeEngine
			c.activeEngine = nil
			c.activePolicy = nil
			c.activeResolvedSecretSlot = ""
			stopGen = c.sharingStateGen.Add(1)
			stopped = true
		}
	}
	c.opMu.Unlock()

	if stopEngine != nil {
		c.applySharingOverlayIfLatest(stopGen, false, nil)
		c.AbortPTT(PTTSourceAny, 0, false)
		c.resetHandsFreeBuffers(c.epochs.Current())
		rep := stopEngine.StopSession(control.StopSourceDisplayTopology, "authorized display disconnected")
		c.closeEngineAsync(stopEngine)
		c.notifyPhase(rep.ResultPhase, rep.NewEpoch)
		c.emitIssue(control.NewIssue(control.IssueNoAuthorizedDisplay))
	}
	return dispRev, stopped
}

// SubmitTextTurn sends a user text prompt paired with either the active offline sandbox observation
// or a live privacy-filtered physical screen observation.
func (c *SessionCore) SubmitTextTurn(ctx context.Context, text string, overlayInset domain.Point) (string, error) {
	return c.SubmitTextTurnWithCursor(ctx, text, overlayInset, domain.Point{}, nil)
}

// SubmitTextTurnWithCursor resolves whole-page overview vs pointer-anchored deictic intent
// (preserving sensitive-control HitTest redaction) before submitting the user text turn
// (v0.5.1 Batch 2.3).
func (c *SessionCore) SubmitTextTurnWithCursor(
	ctx context.Context,
	text string,
	overlayInset domain.Point,
	cursorPt domain.Point,
	elements []grounding.Element,
) (string, error) {
	c.opMu.Lock()
	eng := c.activeEngine
	pol := c.activePolicy
	sandboxID := c.activeSandboxID
	customInstr := strings.TrimSpace(c.cfg.UI.CustomInstructions)
	c.opMu.Unlock()

	if eng == nil || pol == nil {
		return "", ErrSessionNotActive
	}

	effectiveText := text
	if deictic := grounding.ResolveDeicticReference(text, cursorPt, elements); deictic.EnrichedPrompt != "" {
		effectiveText = deictic.EnrichedPrompt
	}
	if sandboxID == "" && customInstr != "" && strings.TrimSpace(effectiveText) != "" {
		effectiveText = "[User guidance preferences]\n" + customInstr + "\n[/User guidance preferences]\n\n" + effectiveText
	}

	if sandboxID != "" {
		dispRev, targetRev := c.overlays.CurrentRevisions()
		obs, err := tutor.BuildSandboxObservation(sandboxID, tutor.FlyerObservationOptions{
			SessionID:       pol.SessionID(),
			Epoch:           eng.CurrentEpoch(),
			DisplayRevision: dispRev,
			TargetRevision:  targetRev,
			OverlayInset:    overlayInset,
		})
		if err != nil {
			return "", err
		}
		turnID, err := eng.SubmitTurn(ctx, tutor.TurnRequest{
			Text:              effectiveText,
			Observation:       &obs,
			ObservationSource: tutor.SourceOfflineSandbox,
		})
		if err != nil {
			c.emitIssue(control.ClassifyError(err))
			return "", err
		}
		return turnID, nil
	}

	var obsPtr *domain.ObservationSnapshot
	var src tutor.ObservationSource
	if pol.ScreenSharingAllowed() && c.observer != nil {
		obs, err := c.capturePhysicalForTurn(ctx, *pol, eng)
		if err != nil {
			return "", err
		}
		obsPtr = &obs
		src = tutor.SourcePhysicalCapture
	}
	if sandboxID == "" && c.overlays != nil {
		c.overlays.NotifyNewTurnStarted()
	}
	turnID, err := eng.SubmitTurn(ctx, tutor.TurnRequest{
		Text:              effectiveText,
		Observation:       obsPtr,
		ObservationSource: src,
	})
	if err != nil {
		c.emitIssue(control.ClassifyError(err))
		return "", err
	}
	return turnID, nil
}

func (c *SessionCore) capturePhysicalForTurn(ctx context.Context, pol config.SessionPolicy, eng *tutor.TutorEngine) (domain.ObservationSnapshot, error) {
	var (
		out       observe.CaptureOutcome
		dispRev   uint64
		targetRev uint64
		health    privacy.ExclusionHealth
	)
	for attempt := 0; attempt < 2; attempt++ {
		if c.exclHealth.NeedsVerification() {
			if err := c.verifyExclusionHealth(ctx, pol, false); err != nil {
				return domain.ObservationSnapshot{}, err
			}
		}
		if !c.exclHealth.CanUpload() {
			c.emitIssue(control.NewIssue(control.IssueSelfPollutionDetected))
			return domain.ObservationSnapshot{}, tutor.ErrExclusionUnverified
		}

		probeGen := c.exclHealth.Generation()
		req := pol.CaptureRequest(1920)
		req.Epoch = eng.CurrentEpoch()
		var err error
		out, err = c.observer.CaptureDetailed(ctx, req)
		if errors.Is(err, privacy.ErrCaptureBlockedSensitive) {
			c.SetPrivacyPaused(true)
			c.AbortPTT(PTTSourceAny, 0, false)
			eng.SafetyStop(control.StopSourceSensitiveWindow, "sensitive window blocked capture")
			c.emitIssue(control.NewIssue(control.IssueSensitiveWindowPaused))
			return domain.ObservationSnapshot{}, err
		}
		dispRev, targetRev = c.overlays.CurrentRevisions()
		obsRev := max(out.DisplayRevision, dispRev)
		if errors.Is(err, privacy.ErrSelfPollutedCapture) || errors.Is(err, privacy.ErrExclusionFailed) {
			c.exclHealth.RecordObservation(probeGen, obsRev, out.Exclusion, out.SelfPollution, err)
			c.AbortPTT(PTTSourceAny, 0, false)
			eng.SafetyStop(control.StopSourceSelfPollution, "self-pollution or exclusion failure")
			c.emitIssue(control.NewIssue(control.IssueSelfPollutionDetected))
			return domain.ObservationSnapshot{}, err
		}
		health = c.exclHealth.RecordObservation(probeGen, obsRev, out.Exclusion, out.SelfPollution, err)
		if err != nil {
			c.emitIssue(control.ClassifyError(err))
			return domain.ObservationSnapshot{}, err
		}
		if attempt == 0 && health == privacy.HealthUnknown && !out.SelfPollution.Polluted && out.Exclusion != privacy.ExclusionFailed {
			continue
		}
		// Fail-closed on ANY state other than Healthy or Degraded (including Unknown/Verifying/Blocked; Pi P2-1).
		if health != privacy.HealthHealthy && health != privacy.HealthDegraded {
			c.AbortPTT(PTTSourceAny, 0, false)
			eng.SafetyStop(control.StopSourceSelfPollution, "exclusion health unverified or blocked")
			c.emitIssue(control.NewIssue(control.IssueSelfPollutionDetected))
			if health == privacy.HealthBlocked {
				return domain.ObservationSnapshot{}, privacy.ErrSelfPollutedCapture
			}
			return domain.ObservationSnapshot{}, tutor.ErrExclusionUnverified
		}
		break
	}
	if health == privacy.HealthDegraded {
		c.emitIssue(control.NewIssue(control.IssueExclusionDegraded))
	}
	snap := out.Snapshot
	if c.overlays != nil {
		c.opMu.Lock()
		prevRect := c.prevTargetRect
		prevWin := c.prevTargetWin
		c.opMu.Unlock()

		curWin := snap.ActiveWindow
		curWinID := strings.TrimSpace(curWin.WindowID)
		prevWinID := strings.TrimSpace(prevWin.WindowID)
		curAppID := strings.TrimSpace(curWin.AppID)
		prevAppID := strings.TrimSpace(prevWin.AppID)

		curVerified := !curWin.IsSecureInput && !curWin.SensitiveApp && curWin.Bounds.Valid() &&
			(curWinID != "" || curAppID != "")
		prevVerified := !prevWin.IsSecureInput && !prevWin.SensitiveApp && prevWin.Bounds.Valid() &&
			(prevWinID != "" || prevAppID != "")

		sameIdentity := false
		if prevVerified && curVerified &&
			prevWin.PID == curWin.PID &&
			prevWin.ProcessStartUnixNano == curWin.ProcessStartUnixNano &&
			prevAppID == curAppID {
			if curWinID != "" || prevWinID != "" {
				sameIdentity = curWinID != "" && prevWinID != "" && curWinID == prevWinID
			} else {
				sameBounds := math.Abs(curWin.Bounds.X-prevWin.Bounds.X) <= targetMoveClearThresholdDIP &&
					math.Abs(curWin.Bounds.Y-prevWin.Bounds.Y) <= targetMoveClearThresholdDIP &&
					math.Abs(curWin.Bounds.Width-prevWin.Bounds.Width) <= targetMoveClearThresholdDIP &&
					math.Abs(curWin.Bounds.Height-prevWin.Bounds.Height) <= targetMoveClearThresholdDIP
				sameIdentity = curAppID != "" && prevAppID != "" && sameBounds
			}
		}

		if prevVerified && (!curVerified || !sameIdentity) {
			// Underlying non-Dive target window changed identity, lost valid bounds (e.g. minimized/offscreen),
			// or became unverified/sensitive: fail closed by advancing TargetRevision and clearing active annotations.
			_, curTargetRev := c.overlays.CurrentRevisions()
			nextRev := max(curTargetRev+1, snap.TargetRevision)
			c.overlays.SetTargetRevision(nextRev)
			dispRev, targetRev = c.overlays.CurrentRevisions()
		} else if curWin.Bounds.Valid() && prevRect.Valid() && (!prevVerified || sameIdentity) {
			if c.overlays.NotifyTargetWindowMoved(prevRect, curWin.Bounds) {
				dispRev, targetRev = c.overlays.CurrentRevisions()
			}
		}

		c.opMu.Lock()
		if !curVerified {
			c.prevTargetWin = domain.WindowIdentity{}
			c.prevTargetRect = domain.Rect{}
		} else {
			c.prevTargetWin = curWin
			c.prevTargetRect = curWin.Bounds
		}
		c.opMu.Unlock()
	}
	if snap.DisplayRevision < dispRev {
		snap.DisplayRevision = dispRev
		snap.Layout.TopologyRevision = dispRev
	}
	if snap.TargetRevision < targetRev {
		snap.TargetRevision = targetRev
	}
	return snap, nil
}

// PrimaryDisplayBounds returns the logical bounds of the primary live display (or 1280x720 fallback)
// for M1 read-only Desktop Skills visual cue projection.
func (c *SessionCore) PrimaryDisplayBounds() domain.Rect {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	if len(c.liveDisplays) > 0 && c.liveDisplays[0].LogicalSize.Valid() {
		return domain.Rect{
			X:      0,
			Y:      0,
			Width:  c.liveDisplays[0].LogicalSize.Width,
			Height: c.liveDisplays[0].LogicalSize.Height,
		}
	}
	return domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720}
}

// CaptureReadOnlySkillObservation captures one strictly local, M1 read-only observation snapshot
// for Desktop Skills Phase A recording (zero keystroke hooks, zero cloud uploads, fail-closed on
// missing Screen Recording permission or sensitive windows; Codex B3).
func (c *SessionCore) CaptureReadOnlySkillObservation(ctx context.Context) (skills.RecordObservationInput, error) {
	if c == nil || c.observer == nil {
		return skills.RecordObservationInput{}, errors.New("session: read-only screen observer unavailable")
	}
	perms := c.queryPermissions()
	if !perms.ScreenGranted() {
		return skills.RecordObservationInput{}, errors.New("session: screen recording permission required")
	}
	c.opMu.Lock()
	cfg := c.cfg.Clone()
	liveDisplays := slices.Clone(c.liveDisplays)
	ep := c.epochs.Current()
	now := c.nowFn()
	c.opMu.Unlock()

	visibleIDs := make([]string, 0, len(liveDisplays))
	for _, d := range liveDisplays {
		visibleIDs = append(visibleIDs, d.DisplayID)
	}
	validIDs, _, _ := config.ValidateAuthorizedDisplaysAgainstTopology(cfg.Share, visibleIDs)
	dispID := ""
	if len(validIDs) > 0 {
		dispID = validIDs[0]
	} else if len(visibleIDs) > 0 {
		dispID = visibleIDs[0]
	}
	maxBytes := cfg.Privacy.MaxJPEGBytes
	if maxBytes <= 0 {
		maxBytes = config.DefaultMaxJPEGBytes
	}
	var authIDs []string
	if dispID != "" {
		authIDs = []string{dispID}
	}
	req := ports.CaptureRequest{
		SessionID:            "skill-record",
		Epoch:                ep,
		ShareMode:            domain.SharePinnedDisplay,
		AuthorizedDisplayIDs: authIDs,
		MaxLongEdgePx:        1280,
		MaxEncodedBytes:      maxBytes,
	}
	out, err := c.observer.CaptureDetailed(ctx, req)
	if errors.Is(err, privacy.ErrCaptureBlockedSensitive) {
		return skills.RecordObservationInput{
			ObservedAt: now,
			ActiveWindow: domain.WindowIdentity{
				IsSecureInput: true,
			},
		}, nil
	}
	if err != nil {
		return skills.RecordObservationInput{}, err
	}
	snap := out.Snapshot
	var rgba *image.RGBA
	if len(snap.EncodedJPEG) > 0 {
		if decoded, derr := jpeg.Decode(bytes.NewReader(snap.EncodedJPEG)); derr == nil {
			b := decoded.Bounds()
			img := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
			draw.Draw(img, img.Bounds(), decoded, b.Min, draw.Src)
			rgba = img
		}
	}
	obsAt := snap.CapturedAt
	if obsAt.IsZero() {
		obsAt = now
	}
	win := snap.ActiveWindow
	if !win.Bounds.Valid() && rgba != nil {
		win.Bounds = domain.Rect{
			X:      0,
			Y:      0,
			Width:  float64(rgba.Bounds().Dx()),
			Height: float64(rgba.Bounds().Dy()),
		}
	}
	return skills.RecordObservationInput{
		ObservedAt:     obsAt,
		ActiveWindow:   win,
		FrameRGBA:      rgba,
		SensitiveRects: append([]domain.Rect(nil), snap.SensitiveRects...),
	}, nil
}

// BeginPTT acquires the single-owner microphone lease after passing all fail-closed pre-gates
// (active session, MicAllowed, OS mic permission, non-SafetyPause, non-HealthBlocked, budget,
// and lease exclusivity) BEFORE opening microphone hardware (Pi P1-1, P1-2, ZCode P1-2).
// For PTTSourceGlobalToggle, freezes MaxTogglePTTDurationSec and arms an abort-only watchdog.
func (c *SessionCore) BeginPTT(source PTTSource) (uint64, error) {
	if source != PTTSourceLiveBar && source != PTTSourceGlobalToggle && source != PTTSourceQuickInput && source != PTTSourceSettings {
		return 0, fmt.Errorf("session: invalid PTT source %q", source)
	}

	c.opMu.Lock()
	eng := c.activeEngine
	pol := c.activePolicy
	maxSecs := c.cfg.Audio.MaxTogglePTTDurationSec
	trans := c.transitioning
	sandbox := c.activeSandboxID
	c.opMu.Unlock()

	if trans {
		return 0, ErrReauthInProgress
	}
	if eng == nil || pol == nil {
		c.emitIssue(control.NewIssue(control.IssueSessionNotStarted))
		return 0, ErrSessionNotActive
	}
	if !pol.MicAllowed() {
		if sandbox != "" {
			c.emitIssue(control.NewLocalizedIssue(control.IssueOfflineSandboxTextOnly, c.nowFn()))
			return 0, ErrPTTBlockedSafety
		}
		if pol.Provider() == config.ProviderCustom && !pol.Speech().CanTranscribeAudio() {
			c.emitIssue(control.NewLocalizedIssue(control.IssueCustomHTTPTextOnly, c.nowFn()))
			return 0, tutor.ErrAudioInputNotSupported
		}
		c.emitIssue(control.NewIssue(control.IssueMicPermissionDenied))
		return 0, ErrPTTBlockedSafety
	}
	phase := eng.Phase()
	if phase == control.SessionPhaseStopped || phase == control.SessionPhaseStoppedForSafety {
		return 0, ErrPTTBlockedSafety
	}
	if sandbox == "" && pol.ScreenSharingAllowed() && c.exclHealth.Snapshot().State == privacy.HealthBlocked {
		c.emitIssue(control.NewIssue(control.IssueSelfPollutionDetected))
		return 0, ErrPTTBlockedSafety
	}
	if !c.queryPermissions().MicGranted() {
		c.emitIssue(control.NewIssue(control.IssueMicPermissionDenied))
		return 0, ErrPTTBlockedSafety
	}
	if b := eng.BudgetSnapshot(); b.Exhausted {
		c.emitIssue(control.NewIssue(control.IssueBudgetHardLimitReached))
		return 0, ErrPTTBlockedSafety
	}

	ep := eng.CurrentEpoch()
	sid := pol.SessionID()
	if maxSecs < 5 {
		maxSecs = 45
	}
	frozenMaxDur := time.Duration(maxSecs) * time.Second

	c.pttMu.Lock()
	if c.pttLease.Active {
		c.pttMu.Unlock()
		return 0, ErrPTTLeaseConflict
	}
	c.pttTokenSeq++
	c.captureGenSeq++
	token := c.pttTokenSeq
	lease := PTTLease{
		Active:        true,
		Source:        source,
		Mode:          MicModePTT,
		SessionID:     sid,
		Epoch:         ep,
		CaptureGen:    c.captureGenSeq,
		Token:         token,
		MaxDuration:   frozenMaxDur,
		StartedAt:     c.nowFn(),
		watchdogArmed: source == PTTSourceGlobalToggle,
	}
	c.pttLease = lease
	c.pttMu.Unlock()
	c.lastActivityNano.Store(c.nowFn().UnixNano())

	if c.mic != nil {
		if err := c.mic.Start(sid, ep); err != nil {
			c.pttMu.Lock()
			if c.pttLease.Active && c.pttLease.Token == token {
				c.pttLease = PTTLease{}
			}
			c.pttMu.Unlock()
			c.emitIssue(control.ClassifyError(err))
			return 0, err
		}
	}
	// Notify mute-hint-capable realtime providers (e.g. Doubao V3) that user mic is live (Codex P1).
	eng.SetMicMutedHint(context.Background(), false)

	// Codex P1-2: Re-verify lease ownership under pttMu AFTER c.mic.Start returns; if StopSession
	// or AbortPTT revoked this lease while audio hardware was opening, abort hardware cleanly and
	// NEVER publish MediaListening or OnPTTChanged(true)!
	c.pttMu.Lock()
	stillOwned := c.pttLease.Active && c.pttLease.Token == token
	if !stillOwned {
		c.pttMu.Unlock()
		if c.mic != nil {
			c.mic.Abort()
		}
		return 0, ErrPTTBlockedSafety
	}
	// Arm abort-only watchdog for Global Toggle hotkey (Pi P1-2, P1-5: NEVER auto-commits a paid turn!).
	if source == PTTSourceGlobalToggle {
		c.pttWatchdogSeq++
		wSeq := c.pttWatchdogSeq
		c.pttWatchdog = time.AfterFunc(frozenMaxDur, func() {
			c.onPTTWatchdogExpired(PTTSourceGlobalToggle, token, wSeq)
		})
	}
	c.pttMu.Unlock()

	c.state.SetMedia(control.MediaListening)
	if c.cb.OnPTTChanged != nil {
		c.cb.OnPTTChanged(true, source)
	}
	return token, nil
}

// ArmPTTWatchdog arms the frozen abort-only MaxTogglePTTDurationSec watchdog for an active
// Global Toggle or latched Tap-to-Toggle LiveBar lease.
func (c *SessionCore) ArmPTTWatchdog(source PTTSource, token uint64) bool {
	if c == nil || (source != PTTSourceGlobalToggle && source != PTTSourceLiveBar) {
		return false
	}
	c.pttMu.Lock()
	if !c.pttLease.Active || c.pttLease.Source != source || (token != 0 && c.pttLease.Token != token) {
		c.pttMu.Unlock()
		return false
	}
	if c.pttWatchdog != nil {
		c.pttWatchdog.Stop()
		c.pttWatchdog = nil
	}
	dur := c.pttLease.MaxDuration
	if dur <= 0 {
		dur = 45 * time.Second
		c.pttLease.MaxDuration = dur
	}
	elapsed := c.nowFn().Sub(c.pttLease.StartedAt)
	if elapsed < 0 {
		elapsed = 0
	}
	remaining := dur - elapsed
	c.pttLease.watchdogArmed = true
	tok := c.pttLease.Token
	c.pttWatchdogSeq++
	wSeq := c.pttWatchdogSeq
	if remaining <= 0 {
		c.pttMu.Unlock()
		c.onPTTWatchdogExpired(source, tok, wSeq)
		return true
	}
	c.pttWatchdog = time.AfterFunc(remaining, func() {
		c.onPTTWatchdogExpired(source, tok, wSeq)
	})
	c.pttMu.Unlock()
	return true
}

// onToggleWatchdogExpired atomically consumes the matching Global Toggle lease inside ONE pttMu acquisition
// (eliminating the check-then-abort TOCTOU gap; Pi P1-5) and strictly aborts without committing.
func (c *SessionCore) onToggleWatchdogExpired(token uint64, wSeq uint64) {
	c.onPTTWatchdogExpired(PTTSourceGlobalToggle, token, wSeq)
}

func (c *SessionCore) onPTTWatchdogExpired(source PTTSource, token uint64, wSeq uint64) {
	c.pttMu.Lock()
	if !c.pttLease.Active || c.pttLease.Source != source || c.pttLease.Token != token || c.pttWatchdogSeq != wSeq {
		c.pttMu.Unlock()
		return
	}
	c.pttLease = PTTLease{}
	if c.pttWatchdog != nil {
		c.pttWatchdog.Stop()
		c.pttWatchdog = nil
	}
	c.pttMu.Unlock()

	if c.mic != nil {
		c.mic.Abort()
	}
	c.opMu.Lock()
	engForMute := c.activeEngine
	c.opMu.Unlock()
	if engForMute != nil {
		engForMute.SetMicMutedHint(context.Background(), true)
	}
	c.state.SetMedia(control.MediaMuted)
	if c.cb.OnPTTChanged != nil {
		c.cb.OnPTTChanged(false, source)
	}
	c.emitIssue(control.NewIssue(control.IssueTogglePTTTimeout))
}

// CommitPTT ends and submits the active microphone turn ONLY if:
//  1. source+token match the active lease owner (non-owners are a strict no-op);
//  2. Global Toggle hard MaxDuration has NOT elapsed (checked atomically under pttMu using nowFn(); Pi P1-5);
//  3. epoch, session phase, and ExclusionHealth/sensitive gates remain valid.
//
// Any timeout or safety degradation downgrades cleanly to Abort without submitting a paid turn.
func (c *SessionCore) CommitPTT(ctx context.Context, source PTTSource, token uint64) (string, bool, error) {
	c.pttMu.Lock()
	if !c.pttLease.Active || c.pttLease.Source != source || (token != 0 && c.pttLease.Token != token) {
		c.pttMu.Unlock()
		return "", false, nil // Non-owner no-op.
	}
	lease := c.pttLease
	c.pttLease = PTTLease{}
	if c.pttWatchdog != nil {
		c.pttWatchdog.Stop()
		c.pttWatchdog = nil
	}
	timedOut := (lease.Source == PTTSourceGlobalToggle || lease.watchdogArmed) && lease.MaxDuration > 0 && c.nowFn().Sub(lease.StartedAt) > lease.MaxDuration
	c.pttMu.Unlock()

	c.state.SetMedia(control.MediaMuted)
	if c.cb.OnPTTChanged != nil {
		c.cb.OnPTTChanged(false, source)
	}

	if timedOut {
		if c.mic != nil {
			c.mic.Abort()
		}
		c.emitIssue(control.NewIssue(control.IssueTogglePTTTimeout))
		return "", false, ErrPTTBlockedSafety
	}

	c.opMu.Lock()
	eng := c.activeEngine
	pol := c.activePolicy
	trans := c.transitioning
	sandbox := c.activeSandboxID
	c.opMu.Unlock()

	if trans || eng == nil || pol == nil || eng.CurrentEpoch() != lease.Epoch || pol.SessionID() != lease.SessionID ||
		eng.Phase() == control.SessionPhaseStopped || eng.Phase() == control.SessionPhaseStoppedForSafety ||
		(sandbox == "" && pol.ScreenSharingAllowed() && !c.exclHealth.CanUpload()) {
		if c.mic != nil {
			c.mic.Abort()
		}
		return "", false, ErrPTTBlockedSafety
	}

	var frames []tutor.AudioFrame
	if c.mic != nil {
		var err error
		frames, err = c.mic.StopAndCommit()
		if err != nil {
			c.emitIssue(control.ClassifyError(err))
			return "", false, err
		}
	}
	if len(frames) == 0 {
		return "", false, nil
	}

	var obsPtr *domain.ObservationSnapshot
	var obsSrc tutor.ObservationSource
	if sandbox == "" && pol.ScreenSharingAllowed() && c.observer != nil {
		obs, err := c.capturePhysicalForTurn(ctx, *pol, eng)
		if err != nil {
			return "", false, err
		}
		obsPtr = &obs
		obsSrc = tutor.SourcePhysicalCapture
	}

	if sandbox == "" && c.overlays != nil {
		c.overlays.NotifyNewTurnStarted()
	}
	turnID, err := eng.SubmitTurn(ctx, tutor.TurnRequest{
		AudioFrames:       frames,
		Observation:       obsPtr,
		ObservationSource: obsSrc,
	})
	if err != nil {
		c.emitIssue(control.ClassifyError(err))
		eng.SetMicMutedHint(context.Background(), true)
		return "", false, err
	}
	// Mic is idle again between PTT turns; send mute hint so Doubao V3 never hits 52000042 (Codex P1).
	eng.SetMicMutedHint(context.Background(), true)
	return turnID, true, nil
}

// AbortPTT immediately cancels an active microphone lease WITHOUT submitting a model turn.
//   - source == PTTSourceAny aborts any active lease (used by Stop/Safety/EpochRevoke).
//   - source == PTTSourceLiveBar only aborts LiveBar-owned leases (blur/hide never kills Global Toggle!).
//   - isWatchdogTimeout == true emits IssueTogglePTTTimeout.
func (c *SessionCore) AbortPTT(source PTTSource, token uint64, isWatchdogTimeout bool) bool {
	c.pttMu.Lock()
	if !c.pttLease.Active {
		c.pttMu.Unlock()
		return false
	}
	if source != PTTSourceAny && c.pttLease.Source != source {
		c.pttMu.Unlock()
		return false
	}
	if token != 0 && c.pttLease.Token != token {
		c.pttMu.Unlock()
		return false
	}
	owner := c.pttLease.Source
	c.pttLease = PTTLease{}
	if c.pttWatchdog != nil {
		c.pttWatchdog.Stop()
		c.pttWatchdog = nil
	}
	hfCancel := c.hfCancel
	if owner == PTTSourceHandsFree || source == PTTSourceAny {
		c.hfCancel = nil
	}
	c.pttMu.Unlock()

	if hfCancel != nil && (owner == PTTSourceHandsFree || source == PTTSourceAny) {
		hfCancel()
	}
	if c.mic != nil {
		c.mic.Abort()
	}
	c.opMu.Lock()
	engForMute := c.activeEngine
	c.opMu.Unlock()
	if engForMute != nil && owner != PTTSourceHandsFree {
		engForMute.SetMicMutedHint(context.Background(), true)
	}
	c.state.SetMedia(control.MediaMuted)
	if c.cb.OnPTTChanged != nil {
		c.cb.OnPTTChanged(false, owner)
	}
	if isWatchdogTimeout {
		c.emitIssue(control.NewIssue(control.IssueTogglePTTTimeout))
	}
	return true
}

// AbortMicIfOwnedBy aborts active microphone capture ONLY when the active lease belongs to owner
// (or owner == PTTSourceAny). Closing Settings or QuickInput calls this with its own PTTSource so
// an active LiveBar or GlobalToggle voice capture is never disrupted (v0.5.1 Batch 2.5).
func (c *SessionCore) AbortMicIfOwnedBy(owner PTTSource) bool {
	if owner == PTTSourceNone {
		return false
	}
	return c.AbortPTT(owner, 0, false)
}

// SetPrivacyPaused updates the authoritative SessionCore privacy-pause state (bound to sensitive
// window blocks or user privacy shield), clearing owned mutable voice buffers fail-closed (Codex P0-1).
func (c *SessionCore) SetPrivacyPaused(paused bool) {
	c.privacyPaused.Store(paused)
	if paused {
		c.opMu.Lock()
		pol := c.activePolicy
		eng := c.activeEngine
		c.opMu.Unlock()
		c.hfMu.Lock()
		for i := range c.hfFrames {
			clear(c.hfFrames[i].PCM16)
		}
		c.hfFrames = nil
		if c.sleepWake != nil {
			c.sleepWake.Clear()
		}
		if c.ledger != nil && pol != nil && eng != nil {
			c.ledger.Record(pol.SessionID(), eng.CurrentEpoch(), tutor.LedgerPrivacyPaused, "", "privacy_pause", 0, 1)
		}
		c.hfMu.Unlock()
	}
}

// isPrivacyPaused evaluates the authoritative privacy-shield state from SessionCore's
// explicit privacyPaused flag and ExclusionHealthMachine (when screen sharing is active).
func (c *SessionCore) isPrivacyPaused(pol *config.SessionPolicy) bool {
	if c.privacyPaused.Load() {
		return true
	}
	if pol != nil && pol.ScreenSharingAllowed() && c.exclHealth != nil && c.exclHealth.Snapshot().State == privacy.HealthBlocked {
		return true
	}
	return false
}

func (c *SessionCore) rollbackHandsFreeLease(token, captureGen uint64, cancel context.CancelFunc) bool {
	if cancel != nil {
		cancel()
	}
	c.pttMu.Lock()
	owned := c.pttLease.Active && c.pttLease.Source == PTTSourceHandsFree && c.pttLease.Token == token && c.pttLease.CaptureGen == captureGen
	if owned {
		c.pttLease = PTTLease{}
		c.hfCancel = nil
	}
	c.pttMu.Unlock()
	return owned
}

func (c *SessionCore) launchHandsFreeLoop(loopCtx context.Context, frames <-chan tutor.AudioFrame, gen uint64, sid string) {
	c.hfLoopWg.Add(1)
	go func(captureGen uint64, sessionID string) {
		defer c.hfLoopWg.Done()
		defer func() {
			c.pttMu.Lock()
			if c.pttLease.Active && c.pttLease.Source == PTTSourceHandsFree && c.pttLease.CaptureGen == captureGen {
				c.pttLease = PTTLease{}
				c.hfCancel = nil
			}
			c.pttMu.Unlock()
		}()
		for {
			select {
			case <-loopCtx.Done():
				return
			case fr, ok := <-frames:
				if !ok {
					return
				}
				c.pttMu.Lock()
				leaseOK := c.pttLease.Active && c.pttLease.Source == PTTSourceHandsFree && c.pttLease.CaptureGen == captureGen && c.pttLease.SessionID == sessionID
				c.pttMu.Unlock()
				if !leaseOK {
					return
				}
				if fr.SessionID != "" && fr.SessionID != sessionID {
					continue
				}
				c.opMu.Lock()
				curEng := c.activeEngine
				c.opMu.Unlock()
				if curEng == nil {
					return
				}
				frameEpoch := fr.Epoch
				if frameEpoch == 0 {
					frameEpoch = curEng.CurrentEpoch()
				}
				_, _, _ = c.FeedHandsFreeFrame(loopCtx, frameEpoch, fr.PCM16)
			}
		}
	}(gen, sid)
}

// StartHandsFreeAtomic atomically checks live session eligibility and lease availability (lock
// order: opMu -> pttMu), acquires the PTTSourceHandsFree lease FIRST (returning ErrPTTLeaseConflict
// WITHOUT touching c.mic.Abort() if another source owns the mic), opens StartHandsFreeStream,
// and launches the continuous consumer goroutine (rolling back ONLY its own lease on failure).
func (c *SessionCore) StartHandsFreeAtomic() error {
	return c.startHandsFreeInternal(false)
}

func (c *SessionCore) startHandsFreeInternal(allowWhileTransitioning bool) error {
	if c == nil || c.mic == nil {
		return ErrPTTBlockedSafety
	}
	streamMic, ok := c.mic.(HandsFreeStreamHandle)
	if !ok {
		return ErrPTTBlockedSafety
	}
	if !c.queryPermissions().MicGranted() {
		return ErrPTTBlockedSafety
	}
	loopCtx, loopCancel := context.WithCancel(context.Background())

	c.opMu.Lock()
	eng := c.activeEngine
	pol := c.activePolicy
	if c.closed || (!allowWhileTransitioning && c.transitioning) || eng == nil || pol == nil || !pol.HandsFreeAllowed() || c.isPrivacyPaused(pol) {
		c.opMu.Unlock()
		loopCancel()
		return ErrPTTBlockedSafety
	}
	ep := eng.CurrentEpoch()
	sid := pol.SessionID()

	c.pttMu.Lock()
	if c.pttLease.Active {
		c.pttMu.Unlock()
		c.opMu.Unlock()
		loopCancel()
		return ErrPTTLeaseConflict
	}
	c.pttTokenSeq++
	c.captureGenSeq++
	token := c.pttTokenSeq
	gen := c.captureGenSeq
	c.pttLease = PTTLease{
		Active:     true,
		Source:     PTTSourceHandsFree,
		Mode:       MicModeHandsFreeAwake,
		SessionID:  sid,
		Epoch:      ep,
		CaptureGen: gen,
		Token:      token,
		StartedAt:  c.nowFn(),
	}
	c.hfCancel = loopCancel
	c.pttMu.Unlock()
	c.opMu.Unlock()

	frames, sErr := streamMic.StartHandsFreeStream(sid, ep)
	if sErr != nil {
		c.rollbackHandsFreeLease(token, gen, loopCancel)
		return sErr
	}
	if frames == nil {
		if c.rollbackHandsFreeLease(token, gen, loopCancel) {
			c.mic.Abort()
		}
		return errors.New("session: nil hands-free frame channel")
	}

	c.opMu.Lock()
	sessionValid := !c.closed && (allowWhileTransitioning || !c.transitioning) && c.activeEngine == eng && c.activePolicy != nil && c.activePolicy.SessionID() == sid
	if !sessionValid {
		c.opMu.Unlock()
		if c.rollbackHandsFreeLease(token, gen, loopCancel) {
			c.mic.Abort()
		}
		return ErrPTTBlockedSafety
	}
	c.pttMu.Lock()
	stillOwned := c.pttLease.Active && c.pttLease.Source == PTTSourceHandsFree && c.pttLease.Token == token && c.pttLease.CaptureGen == gen
	anotherActive := c.pttLease.Active && !stillOwned
	c.pttMu.Unlock()
	if !stillOwned {
		c.opMu.Unlock()
		loopCancel()
		if !anotherActive {
			c.mic.Abort()
		}
		return ErrPTTBlockedSafety
	}
	c.launchHandsFreeLoop(loopCtx, frames, gen, sid)
	c.opMu.Unlock()
	c.state.SetMedia(control.MediaListening)
	if c.cb.OnPTTChanged != nil {
		c.cb.OnPTTChanged(true, PTTSourceHandsFree)
	}
	return nil
}

// StartHandsFreeConsumer binds a unified PTTSourceHandsFree MicLease (mutually exclusive with PTT/Settings)
// and launches the production continuous frame consumer goroutine (Codex v3 P0-1). The goroutine
// checks lease CaptureGen, active session/epoch, privacy pause, SleepWakeController, and EchoGate on
// every frame, and exits immediately when the lease is revoked by StopSession/SafetyStop/OnCutInputs.
func (c *SessionCore) StartHandsFreeConsumer(ctx context.Context, frames <-chan tutor.AudioFrame) (uint64, error) {
	if frames == nil {
		return 0, errors.New("session: nil hands-free frame channel")
	}
	if !c.queryPermissions().MicGranted() {
		return 0, ErrPTTBlockedSafety
	}
	loopCtx, loopCancel := context.WithCancel(ctx)

	c.opMu.Lock()
	eng := c.activeEngine
	pol := c.activePolicy
	if c.closed || c.transitioning || eng == nil || pol == nil || !pol.HandsFreeAllowed() || c.isPrivacyPaused(pol) {
		c.opMu.Unlock()
		loopCancel()
		return 0, ErrPTTBlockedSafety
	}
	ep := eng.CurrentEpoch()
	sid := pol.SessionID()

	c.pttMu.Lock()
	if c.pttLease.Active {
		c.pttMu.Unlock()
		c.opMu.Unlock()
		loopCancel()
		return 0, ErrPTTLeaseConflict
	}
	c.pttTokenSeq++
	c.captureGenSeq++
	gen := c.captureGenSeq
	c.pttLease = PTTLease{
		Active:     true,
		Source:     PTTSourceHandsFree,
		Mode:       MicModeHandsFreeAwake,
		SessionID:  sid,
		Epoch:      ep,
		CaptureGen: gen,
		Token:      c.pttTokenSeq,
		StartedAt:  c.nowFn(),
	}
	c.hfCancel = loopCancel
	c.pttMu.Unlock()
	c.launchHandsFreeLoop(loopCtx, frames, gen, sid)
	c.opMu.Unlock()
	c.state.SetMedia(control.MediaListening)
	if c.cb.OnPTTChanged != nil {
		c.cb.OnPTTChanged(true, PTTSourceHandsFree)
	}
	return gen, nil
}

type heuristicTurnJudgeAdapter struct{}

func (heuristicTurnJudgeAdapter) Evaluate(_ context.Context, tc tutor.TurnContext) tutor.TurnDecision {
	return (tutor.HeuristicTurnJudge{}).Evaluate(tc)
}

// startIdlePowerWatcher launches a lightweight background ticker that evaluates CheckIdlePowerState
// for sessionID until revoked by StopSession / SafetyStop / Close (v0.5.1 Codex P1).
func (c *SessionCore) startIdlePowerWatcher(sessionID string) {
	c.pttMu.Lock()
	if c.idleCancel != nil {
		c.idleCancel()
		c.idleCancel = nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.idleCancel = cancel
	interval := c.idleCheckInterval
	c.pttMu.Unlock()

	if interval <= 0 {
		interval = 5 * time.Second
	}
	c.hfLoopWg.Add(1)
	go func() {
		defer c.hfLoopWg.Done()
		tk := time.NewTicker(interval)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
				c.opMu.Lock()
				pol := c.activePolicy
				c.opMu.Unlock()
				if pol == nil || pol.SessionID() != sessionID {
					return
				}
				_, timedOut := c.CheckIdlePowerState(c.nowFn())
				if timedOut {
					return
				}
			}
		}
	}()
}

// CheckIdlePowerState evaluates two-tier idle token protection for the active session (v0.5.1 Batch 4.1):
//   - Tier 1 (IdleSleepSeconds): transitions SleepWakeController -> VoiceSleeping (local wake only, zero cloud calls).
//   - Tier 2 (IdleTimeoutMinutes): triggers authoritative StopSession(StopSourceIdleTimeout) to end billing.
func (c *SessionCore) CheckIdlePowerState(now time.Time) (enteredSleep bool, timedOut bool) {
	if now.IsZero() {
		now = c.nowFn()
	}
	c.opMu.Lock()
	eng := c.activeEngine
	pol := c.activePolicy
	c.opMu.Unlock()
	if eng == nil || pol == nil {
		return false, false
	}
	if eng.Phase() != control.SessionPhaseActive && eng.Phase() != control.SessionPhasePaused {
		return false, false
	}
	lastAct := time.Unix(0, c.lastActivityNano.Load())
	idleDur := now.Sub(lastAct)
	if idleDur < 0 {
		return false, false
	}

	// Tier 2 hard idle disconnect timeout takes precedence.
	if hardMins := pol.IdleTimeoutMinutes(); hardMins > 0 && idleDur >= time.Duration(hardMins)*time.Minute {
		c.StopSession(control.StopSourceIdleTimeout, "session idle timeout")
		return false, true
	}

	// Tier 1 soft voice sleep (only when idle >= IdleSleepSeconds and not currently playing audio).
	if sleepSecs := pol.IdleSleepSeconds(); sleepSecs > 0 && idleDur >= time.Duration(sleepSecs)*time.Second {
		if c.clock != nil && c.clock.IsEchoSuppressed() {
			return false, false
		}
		c.hfMu.Lock()
		sw := c.sleepWake
		led := c.ledger
		c.hfMu.Unlock()
		if sw != nil && sw.EnterSleep(now) {
			c.pttMu.Lock()
			if c.pttLease.Active && c.pttLease.Source == PTTSourceHandsFree {
				c.pttLease.Mode = MicModeHandsFreeSleeping
			}
			c.pttMu.Unlock()
			c.resetHandsFreeBuffers(eng.CurrentEpoch())
			eng.SetMicMutedHint(context.Background(), true)
			if led != nil {
				led.Record(pol.SessionID(), eng.CurrentEpoch(), tutor.LedgerVoiceSleep, "", "idle_sleep", idleDur.Milliseconds(), 1)
			}
			return true, false
		}
	}
	return false, false
}

// VoicePowerState returns the current SleepWakeController state (VoiceAwake if no live session).
func (c *SessionCore) VoicePowerState() media.VoicePowerState {
	c.hfMu.Lock()
	sw := c.sleepWake
	c.hfMu.Unlock()
	if sw == nil {
		return media.VoiceAwake
	}
	return sw.State()
}

// SessionLedgerSnapshot returns the strictly typed, zero-free-text SessionLedger snapshot.
func (c *SessionCore) SessionLedgerSnapshot() tutor.LedgerSnapshot {
	c.hfMu.Lock()
	led := c.ledger
	c.hfMu.Unlock()
	if led == nil {
		return tutor.LedgerSnapshot{}
	}
	return led.Snapshot()
}

// PoliteScheduler returns the active session's independent pending-task PoliteScheduler (or nil).
func (c *SessionCore) PoliteScheduler() *tutor.PoliteScheduler {
	c.hfMu.Lock()
	sched := c.scheduler
	c.hfMu.Unlock()
	return sched
}

// DecisionLogger returns SessionCore's opt-in (default OFF) redacted decision logger.
func (c *SessionCore) DecisionLogger() *tutor.DecisionLogger {
	return c.decisionLog
}

// revokeAllVoicePipelinesSync synchronously invalidates ALL active mic leases (PTT or HandsFree),
// stops the HandsFree consumer context, and wipes owned mutable PCM buffers + session ledger/scheduler
// on terminal StopSession / TutorEngine SafetyStop (Codex v3 P0-1). Never acquires c.opMu.
// Returns whether an active user audio turn (PTT lease or non-empty HandsFree utterance) was revoked
// and the SessionID owning that revoked lease.
func (c *SessionCore) revokeAllVoicePipelinesSync() (bool, string) {
	c.pttMu.Lock()
	owner := c.pttLease.Source
	hadLease := c.pttLease.Active
	leaseSID := c.pttLease.SessionID
	c.pttLease = PTTLease{}
	c.captureGenSeq++
	if c.pttWatchdog != nil {
		c.pttWatchdog.Stop()
		c.pttWatchdog = nil
	}
	hfCancel := c.hfCancel
	c.hfCancel = nil
	idleCancel := c.idleCancel
	c.idleCancel = nil
	c.pttMu.Unlock()

	if idleCancel != nil {
		idleCancel()
	}
	if hfCancel != nil {
		hfCancel()
	}
	if c.mic != nil && hadLease {
		c.mic.Abort()
	}

	c.hfMu.Lock()
	hadHFUtterance := owner == PTTSourceHandsFree && len(c.hfFrames) > 0
	for i := range c.hfFrames {
		clear(c.hfFrames[i].PCM16)
	}
	c.hfFrames = nil
	if c.sleepWake != nil {
		c.sleepWake.Clear()
	}
	if c.scheduler != nil {
		c.scheduler.OnSessionEnded()
	}
	if c.ledger != nil {
		c.ledger.Clear()
	}
	c.hfMu.Unlock()

	if hadLease {
		c.state.SetMedia(control.MediaMuted)
		if c.cb.OnPTTChanged != nil {
			c.cb.OnPTTChanged(false, owner)
		}
	}
	hadActiveUserAudio := (hadLease && owner != PTTSourceHandsFree) || hadHFUtterance
	return hadActiveUserAudio, leaseSID
}

func (c *SessionCore) consumeCutRevokedSession(sessionID string) bool {
	c.pttMu.Lock()
	defer c.pttMu.Unlock()
	if c.lastCutRevokedSession != "" && c.lastCutRevokedSession == sessionID {
		c.lastCutRevokedSession = ""
		return true
	}
	return false
}

// FeedHandsFreeFrame feeds one 20ms PCM16LE mic frame through Privacy gate + SleepWakeController +
// single-lock EchoGate + EnergyVAD when optional hands-free mode is explicitly enabled in the frozen
// SessionPolicy (Pi P2-8, v0.5.1 Batch 4.1 & 4.2):
//   - Fail-closed drops frames & clears buffers while privacyPaused or ExclusionHealth is blocked.
//   - While VoiceSleeping/VoiceSleepDisconnected, runs pure local wake confirmation with pre-roll
//     merging (zero cloud calls on short noise bursts, zero duplicate/dropped leading frames).
//   - Suppresses acoustic speaker echo during playback + unified 180ms tail unless BargeInOverride fires.
//   - On BargeInOverride, calls InterruptReply, verifies fresh legal rep.NewEpoch, and carries the
//     triggering near-end frame cleanly into the new epoch (Codex P1-4).
//   - Buffers active utterance frames with bound SessionID+Epoch and submits on VADSpeechEnded.
//   - Strictly aborts and emits IssueTogglePTTTimeout on VADMaxDurationHit (never auto-commits).
func (c *SessionCore) FeedHandsFreeFrame(ctx context.Context, epoch uint64, pcm16 []byte) (media.EchoGateDecision, string, error) {
	c.opMu.Lock()
	eng := c.activeEngine
	pol := c.activePolicy
	trans := c.transitioning
	sandbox := c.activeSandboxID
	gate := c.echoGate
	c.opMu.Unlock()

	if trans || eng == nil || pol == nil || !pol.HandsFreeAllowed() || epoch == 0 || eng.CurrentEpoch() != epoch {
		return media.EchoGateDecision{Suppressed: true}, "", nil
	}
	if eng.Phase() == control.SessionPhaseStopped || eng.Phase() == control.SessionPhaseStoppedForSafety {
		return media.EchoGateDecision{Suppressed: true}, "", nil
	}
	if c.isPrivacyPaused(pol) {
		return media.EchoGateDecision{Suppressed: true}, "", nil
	}

	// Tier-1 SleepWakeController local pre-roll & wake confirmation (zero network calls while sleeping).
	c.hfMu.Lock()
	sw := c.sleepWake
	led := c.ledger
	sched := c.scheduler
	c.hfMu.Unlock()

	var wakeMerged []media.PreRollFrame
	if sw != nil && sw.State() != media.VoiceAwake {
		wakeAct := sw.Feed(pcm16, c.nowFn())
		if !wakeAct.WokeUp {
			return media.EchoGateDecision{Suppressed: true}, "", nil
		}
		wakeMerged = wakeAct.MergedFrames
		c.lastActivityNano.Store(c.nowFn().UnixNano())
		c.pttMu.Lock()
		if c.pttLease.Active && c.pttLease.Source == PTTSourceHandsFree {
			c.pttLease.Mode = MicModeHandsFreeAwake
		}
		c.pttMu.Unlock()
		eng.SetMicMutedHint(context.Background(), false)
		if led != nil {
			code := "wake_local"
			if wakeAct.NeedsReconnect {
				code = "wake_reconnect"
			}
			led.Record(pol.SessionID(), epoch, tutor.LedgerVoiceWake, "", code, 0, len(wakeMerged))
		}
		if sched != nil {
			sched.OnUserEngaged()
		}
	}

	dec := gate.ProcessFrame(epoch, pcm16)
	if dec.Suppressed {
		return dec, "", nil
	}

	framePCM := dec.FilteredPCM16
	if len(framePCM) == 0 {
		framePCM = pcm16
	}

	if dec.BargeInOverride {
		// Codex P1-4: Interrupt reply first, obtain fresh legal rep.NewEpoch, verify session still
		// active & non-paused, and carry the triggering near-end frame into the new epoch!
		rep := c.InterruptReply(control.StopSourceNewPTT, "hands-free high-energy barge-in")
		newEpoch := rep.NewEpoch
		c.opMu.Lock()
		stillEng := c.activeEngine
		stillPol := c.activePolicy
		c.opMu.Unlock()
		if stillEng != nil && stillPol != nil && !c.isPrivacyPaused(stillPol) && newEpoch > 0 {
			c.lastActivityNano.Store(c.nowFn().UnixNano())
			c.hfMu.Lock()
			c.hfEpoch = newEpoch
			c.hfFrames = []tutor.AudioFrame{{
				SessionID: stillPol.SessionID(),
				Epoch:     newEpoch,
				PCM16:     slices.Clone(framePCM),
			}}
			if c.ledger != nil {
				c.ledger.Record(stillPol.SessionID(), newEpoch, tutor.LedgerTurnInterrupted, "", "interrupted", 0, 1)
			}
			c.hfMu.Unlock()
		}
		return dec, "", nil
	}

	switch dec.VAD.Transition {
	case media.VADSpeechStarted, media.VADSpeechContinuing:
		c.lastActivityNano.Store(c.nowFn().UnixNano())
		if sched != nil {
			sched.OnUserEngaged()
		}
		c.hfMu.Lock()
		if c.hfEpoch != epoch {
			c.hfEpoch = epoch
			c.hfFrames = nil
		}
		// Prepend strictly ascending pre-roll + wake frames on exact wake transition (zero duplicates).
		for _, wf := range wakeMerged {
			if len(c.hfFrames) < 6000 {
				c.hfFrames = append(c.hfFrames, tutor.AudioFrame{
					SessionID: pol.SessionID(),
					Epoch:     epoch,
					PCM16:     slices.Clone(wf.PCM16),
				})
			}
			clear(wf.PCM16)
		}
		if len(wakeMerged) == 0 && len(c.hfFrames) < 6000 {
			c.hfFrames = append(c.hfFrames, tutor.AudioFrame{
				SessionID: pol.SessionID(),
				Epoch:     epoch,
				PCM16:     slices.Clone(framePCM),
			})
		}
		c.hfMu.Unlock()
		return dec, "", nil

	case media.VADUtteranceTooShort:
		c.resetHandsFreeBuffers(epoch)
		return dec, "", nil

	case media.VADMaxDurationHit:
		c.resetHandsFreeBuffers(epoch)
		c.emitIssue(control.NewIssue(control.IssueTogglePTTTimeout))
		return dec, "", ErrPTTBlockedSafety

	case media.VADSpeechEnded:
		c.lastActivityNano.Store(c.nowFn().UnixNano())
		c.hfMu.Lock()
		frames := slices.Clone(c.hfFrames)
		c.hfFrames = nil
		c.hfMu.Unlock()
		if len(frames) == 0 {
			return dec, "", nil
		}
		var obsPtr *domain.ObservationSnapshot
		var obsSrc tutor.ObservationSource
		if sandbox == "" && pol.ScreenSharingAllowed() && c.observer != nil {
			obs, err := c.capturePhysicalForTurn(ctx, *pol, eng)
			if err != nil {
				return dec, "", err
			}
			obsPtr = &obs
			obsSrc = tutor.SourcePhysicalCapture
		}
		if sandbox == "" && c.overlays != nil {
			c.overlays.NotifyNewTurnStarted()
		}
		turnID, err := eng.SubmitTurn(ctx, tutor.TurnRequest{
			AudioFrames:       frames,
			Observation:       obsPtr,
			ObservationSource: obsSrc,
		})
		if err != nil {
			c.emitIssue(control.ClassifyError(err))
			return dec, "", err
		}
		if led != nil {
			led.Record(pol.SessionID(), epoch, tutor.LedgerTurnSubmitted, "", "ok", 0, len(frames))
		}
		return dec, turnID, nil
	}
	if len(wakeMerged) > 0 {
		c.hfMu.Lock()
		if c.hfEpoch != epoch {
			c.hfEpoch = epoch
			c.hfFrames = nil
		}
		for _, wf := range wakeMerged {
			if len(c.hfFrames) < 6000 {
				c.hfFrames = append(c.hfFrames, tutor.AudioFrame{
					SessionID: pol.SessionID(),
					Epoch:     epoch,
					PCM16:     slices.Clone(wf.PCM16),
				})
			}
			clear(wf.PCM16)
		}
		c.hfMu.Unlock()
	}
	return dec, "", nil
}

func (c *SessionCore) resetHandsFreeBuffers(newEpoch uint64) {
	c.hfMu.Lock()
	for i := range c.hfFrames {
		clear(c.hfFrames[i].PCM16)
	}
	c.hfEpoch = newEpoch
	c.hfFrames = nil
	c.hfMu.Unlock()
}

// ResumePausedSession transitions an active paused session back to listening-ready
// (SessionPhaseIdle) WITHOUT tearing down the engine or revoking the execution epoch.
// Returns (false, nil) when no active engine exists or the session is not paused.
func (c *SessionCore) ResumePausedSession() (resumed bool, err error) {
	c.opMu.Lock()
	if c.closed {
		c.opMu.Unlock()
		return false, errors.New("session: core closed")
	}
	if c.transitioning {
		c.opMu.Unlock()
		return false, ErrReauthInProgress
	}
	eng := c.activeEngine
	pol := c.activePolicy
	if eng == nil || pol == nil {
		c.opMu.Unlock()
		return false, nil
	}
	if eng.Phase() != control.SessionPhasePaused {
		c.opMu.Unlock()
		return false, nil
	}
	if c.isPrivacyPaused(pol) {
		c.opMu.Unlock()
		return false, ErrPTTBlockedSafety
	}
	ep := eng.CurrentEpoch()
	if c.activeEngine != eng || c.activePolicy == nil || c.epochs.Current() != ep {
		c.opMu.Unlock()
		return false, nil
	}
	c.lastActivityNano.Store(c.nowFn().UnixNano())
	c.opMu.Unlock()

	if c.epochs.Current() != ep {
		return false, nil
	}
	c.notifyPhase(control.SessionPhaseIdle, ep)
	return true, nil
}

// InterruptReply pauses the current model response (mutes TTS, clears overlays, bumps epoch)
// while keeping the active session alive for the next user turn.
func (c *SessionCore) InterruptReply(source control.StopSource, detail string) control.StopReport {
	c.AbortPTT(PTTSourceLiveBar, 0, false)
	c.AbortPTT(PTTSourceGlobalToggle, 0, false)
	c.AbortPTT(PTTSourceQuickInput, 0, false)
	c.AbortPTT(PTTSourceSettings, 0, false)
	c.opMu.Lock()
	eng := c.activeEngine
	gate := c.echoGate
	c.opMu.Unlock()

	c.hfMu.Lock()
	sched := c.scheduler
	c.hfMu.Unlock()
	if sched != nil {
		sched.OnInterruptReply()
	}

	if eng != nil {
		rep := eng.InterruptReply(source, detail)
		gate.Reset(rep.NewEpoch)
		c.resetHandsFreeBuffers(rep.NewEpoch)
		c.notifyPhase(rep.ResultPhase, rep.NewEpoch)
		return rep
	}
	ep := c.epochs.Revoke(domain.RevokeEscPause, detail).NewEpoch
	c.overlays.ClearAll(ep)
	gate.Reset(ep)
	c.resetHandsFreeBuffers(ep)
	c.notifyPhase(control.SessionPhasePaused, ep)
	return control.StopReport{NewEpoch: ep, Source: source, Mode: control.StopModeInterruptReply, ResultPhase: control.SessionPhasePaused}
}

// StopSession terminates the active session completely (EndSession): synchronously cuts PTT/HandsFree,
// mutes audio, clears overlays, and revokes epoch (<1ms), then closes the network provider
// asynchronously so the UI main thread never freezes (Pi P2-3).
func (c *SessionCore) StopSession(source control.StopSource, detail string) control.StopReport {
	c.stopSeq.Add(1)
	c.revokeAllVoicePipelinesSync()
	c.opMu.Lock()
	startCancel := c.startCancel
	c.startCancel = nil
	eng := c.activeEngine
	gate := c.echoGate
	c.activeEngine = nil
	c.activePolicy = nil
	c.activeResolvedSecretSlot = ""
	c.activeSandboxID = ""
	c.prevTargetRect = domain.Rect{}
	c.prevTargetWin = domain.WindowIdentity{}
	stopGen := c.sharingStateGen.Add(1)
	c.opMu.Unlock()
	if startCancel != nil {
		startCancel()
	}
	c.applySharingOverlayIfLatest(stopGen, false, nil)
	c.overlays.NotifySessionStopped()

	var rep control.StopReport
	if eng != nil {
		rep = eng.StopSession(source, detail)
		c.closeEngineAsync(eng)
	} else {
		ep := c.epochs.Revoke(domain.RevokeEscTerminate, detail).NewEpoch
		c.overlays.ClearAll(ep)
		rep = control.StopReport{NewEpoch: ep, Source: source, Mode: control.StopModeEndSession, ResultPhase: control.SessionPhaseStopped}
	}
	gate.Reset(rep.NewEpoch)
	c.resetHandsFreeBuffers(rep.NewEpoch)
	c.notifyPhase(rep.ResultPhase, rep.NewEpoch)
	return rep
}

// GradeSandbox performs pure read-only deterministic grading of rendered OverlayManager annotations
// WITHOUT mutating funnel counters or writing onboarding.json (safe for polling loops; Pi P2-9).
func (c *SessionCore) GradeSandbox(sandboxID string, overlayInset domain.Point) tutor.SandboxResult {
	spec, ok := tutor.SandboxByID(sandboxID)
	if !ok {
		return tutor.SandboxResult{SandboxID: sandboxID}
	}
	_, cmds, _ := c.overlays.SnapshotDisplay(spec.DisplayID)
	return tutor.VerifySandboxAnnotations(spec.ID, cmds, overlayInset)
}

// VerifySandbox deterministically grades rendered OverlayManager annotations for sandboxID
// and records completion once into OnboardingMachine + OnboardingStore.
func (c *SessionCore) VerifySandbox(sandboxID string, overlayInset domain.Point) tutor.SandboxResult {
	res := c.GradeSandbox(sandboxID, overlayInset)
	if _, ok := tutor.SandboxByID(sandboxID); !ok {
		return res
	}

	c.opMu.Lock()
	c.onboarding.RecordSandboxResult(res.SandboxID, res.Passed)
	_ = c.persistOnboardingLocked(c.onboarding.State())
	c.opMu.Unlock()

	if c.cb.OnSandboxVerified != nil {
		c.cb.OnSandboxVerified(res)
	}
	return res
}

// Close shuts down any active TutorEngine, pending async closes, microphone, observer, and audio sink cleanly (Pi P2-4).
func (c *SessionCore) Close() {
	c.stopSeq.Add(1)
	c.revokeAllVoicePipelinesSync()
	c.hfLoopWg.Wait()

	c.opMu.Lock()
	if c.closed {
		c.opMu.Unlock()
		return
	}
	c.closed = true
	startCancel := c.startCancel
	c.startCancel = nil
	eng := c.activeEngine
	c.activeEngine = nil
	c.activePolicy = nil
	c.activeResolvedSecretSlot = ""
	closeGen := c.sharingStateGen.Add(1)
	c.opMu.Unlock()
	if startCancel != nil {
		startCancel()
	}
	c.applySharingOverlayIfLatest(closeGen, false, nil)

	c.localSTTMu.Lock()
	clear(c.localSTTToken)
	c.localSTTToken = nil
	c.localSTTBaseURL = ""
	c.localSTTModelID = ""
	c.localSTTMu.Unlock()
	if eng != nil {
		_ = eng.Close()
	}
	c.closeWg.Wait()
	if c.mic != nil {
		_ = c.mic.Close()
	}
	if c.observer != nil {
		_ = c.observer.Close()
	}
	if closer, ok := c.audio.(io.Closer); ok && closer != nil {
		_ = closer.Close()
	}
}

func (c *SessionCore) buildEngineCallbacks(sandboxID, sessionID string) tutor.Callbacks {
	isCurrentSession := func() bool {
		c.opMu.Lock()
		cur := c.activePolicy != nil && c.activePolicy.SessionID() == sessionID
		c.opMu.Unlock()
		return cur
	}
	return tutor.Callbacks{
		OnTranscriptDelta: func(ep uint64, turnID, delta string) {
			if !isCurrentSession() {
				return
			}
			if c.cb.OnTranscriptDelta != nil {
				c.cb.OnTranscriptDelta(ep, turnID, delta)
			}
		},
		OnTranscriptDone: func(ep uint64, turnID, full string) {
			if !isCurrentSession() {
				return
			}
			c.lastActivityNano.Store(c.nowFn().UnixNano())
			c.recordSessionCostDelta(sessionID)
			if c.cb.OnTranscriptDone != nil {
				c.cb.OnTranscriptDone(ep, turnID, full)
			}
		},
		OnUserTranscript: func(ep uint64, turnID, text string) {
			if !isCurrentSession() {
				return
			}
			c.lastActivityNano.Store(c.nowFn().UnixNano())
			c.opMu.Lock()
			pol := c.activePolicy
			c.opMu.Unlock()
			c.hfMu.Lock()
			sched := c.scheduler
			judge := c.turnJudge
			sw := c.sleepWake
			c.hfMu.Unlock()
			if sched != nil {
				sched.OnUserEngaged()
			}
			if judge != nil && pol != nil && strings.TrimSpace(text) != "" {
				moment := tutor.MomentUserSpeaking
				switch {
				case c.isPrivacyPaused(pol):
					moment = tutor.MomentPausedPrivacy
				case sw != nil && sw.State() != media.VoiceAwake:
					moment = tutor.MomentSleeping
				case c.clock != nil && c.clock.IsEchoSuppressed():
					moment = tutor.MomentBothSpeaking
				}
				tc := tutor.TurnContext{
					SessionID:       pol.SessionID(),
					Epoch:           ep,
					UtteranceSeq:    c.utteranceSeq.Add(1),
					SnapshotVersion: 1,
					Moment:          moment,
					TranscriptCap:   realtime.UserTranscriptStreamingPartial,
					TurnStyle:       pol.TurnStyle(),
					UserText:        tutor.TruncateTurnExcerpt(text, 256),
				}
				dec := judge.Evaluate(context.Background(), tc)
				if c.decisionLog != nil {
					c.decisionLog.Record(tc, dec)
				}
				if dec.Action == tutor.TurnInterruptAssistant && moment == tutor.MomentBothSpeaking {
					c.InterruptReply(control.StopSourceNewPTT, "turn_judge_overlap_interrupt")
				}
			}
			if c.cb.OnUserTranscript != nil && strings.TrimSpace(text) != "" {
				c.cb.OnUserTranscript(ep, turnID, strings.TrimSpace(text))
			}
		},
		OnTurnComplete: func(ep uint64, turnID string) {
			if !isCurrentSession() {
				return
			}
			c.lastActivityNano.Store(c.nowFn().UnixNano())
			c.recordSessionCostDelta(sessionID)
			c.opMu.Lock()
			pol := c.activePolicy
			c.opMu.Unlock()
			c.hfMu.Lock()
			led := c.ledger
			c.hfMu.Unlock()
			if led != nil && pol != nil {
				led.Record(pol.SessionID(), ep, tutor.LedgerTurnCompleted, "", "ok", 0, 1)
			}
			if sandboxID != "" {
				// Sandbox previews render inside a standalone canvas with zero OS menu-bar inset.
				c.VerifySandbox(sandboxID, domain.Point{})
			}
		},
		OnCutInputs: func(mode control.StopMode, _ control.SessionPhase) {
			// Guard against retired engines finishing closeEngineAsync clobbering a newer live session.
			if !isCurrentSession() {
				return
			}
			// Codex v3 P0-1: TutorEngine internal SafetyStop / EndSession synchronously revokes
			// any active MicLease (PTT or HandsFree) and wipes owned buffers before async close!
			if mode == control.StopModeEndSession || mode == control.StopModeSafetyPause {
				if hadActiveUserAudio, leaseSID := c.revokeAllVoicePipelinesSync(); hadActiveUserAudio && leaseSID == sessionID {
					c.pttMu.Lock()
					c.lastCutRevokedSession = sessionID
					c.pttMu.Unlock()
				}
			} else if mode == control.StopModeInterruptReply {
				c.hfMu.Lock()
				sched := c.scheduler
				c.hfMu.Unlock()
				if sched != nil {
					sched.OnInterruptReply()
				}
			}
		},
		OnDegradedNotice: func(notice tutor.DegradedNotice) {
			if !isCurrentSession() {
				return
			}
			safeCode := sanitizeDiagDetail(notice.Code)
			safeDetail := sanitizeDiagDetail(notice.Detail)
			c.logThrottledWarn("degraded:"+safeCode, 5*time.Second, "tutor annotation degraded",
				"code", safeCode,
				"detail", safeDetail,
			)
			if c.cb.OnDegradedNotice != nil {
				c.cb.OnDegradedNotice(notice)
			}
		},
		OnWarning: func(code, detail string) {
			if !isCurrentSession() {
				return
			}
			switch code {
			case "budget_soft_warning":
				c.emitIssue(control.NewIssue(control.IssueBudgetSoftWarning))
			case "budget_hard_limit":
				c.emitIssue(control.NewIssue(control.IssueBudgetHardLimitReached))
			case "stt_short_confirm":
				if c.cb.OnShortUtterance != nil && strings.TrimSpace(detail) != "" {
					c.cb.OnShortUtterance(strings.TrimSpace(detail))
				}
			case "stt_empty_or_noise":
				if c.cb.OnEmptyUtterance != nil {
					c.cb.OnEmptyUtterance()
				}
			default:
				safeCode := sanitizeDiagDetail(code)
				c.logThrottledWarn("warning:"+safeCode, 5*time.Second, "tutor provider warning",
					"code", safeCode,
				)
			}
		},
		OnError: func(err error) {
			if !isCurrentSession() {
				return
			}
			if err != nil {
				c.emitIssue(control.ClassifyError(err))
			}
		},
		OnStopReport: func(rep control.StopReport) {
			// Guard against retired engines finishing closeEngineAsync clobbering active overlays/phase!
			if !isCurrentSession() {
				return
			}
			cutRevoked := c.consumeCutRevokedSession(sessionID)
			if rep.ResultPhase == control.SessionPhaseStopped || rep.ResultPhase == control.SessionPhaseStoppedForSafety {
				var stopGen uint64
				var deadEng *tutor.TutorEngine
				var closeTracked bool
				c.opMu.Lock()
				cur := c.activePolicy != nil && c.activePolicy.SessionID() == sessionID
				if cur {
					deadEng = c.activeEngine
					c.activeEngine = nil
					c.activePolicy = nil
					c.activeResolvedSecretSlot = ""
					c.activeSandboxID = ""
					c.prevTargetRect = domain.Rect{}
					c.prevTargetWin = domain.WindowIdentity{}
					stopGen = c.sharingStateGen.Add(1)
					if deadEng != nil && !c.closed {
						c.closeWg.Add(1)
						closeTracked = true
					}
				}
				c.opMu.Unlock()
				var stopDetail string
				if deadEng != nil {
					stopDetail = deadEng.LastStopDetail()
				}
				if cur {
					c.applySharingOverlayIfLatest(stopGen, false, nil)
					c.overlays.NotifySessionStopped()
					if deadEng != nil && closeTracked {
						go func() {
							defer c.closeWg.Done()
							_ = deadEng.Close()
						}()
					}
				}
				if rep.Source == control.StopSourceDisconnect {
					// Suppress red disconnect banner ONLY for pure idle background timeouts with no active turn/mic.
					lease := c.PTTLeaseSnapshot()
					hadActiveMic := cutRevoked || (lease.Active && (lease.SessionID == "" || lease.SessionID == sessionID))
					if !strings.HasPrefix(stopDetail, "idle_disconnect:") || hadActiveMic {
						c.emitIssue(control.NewIssue(control.IssueNetworkDisconnected))
					}
				}
			}
			c.notifyPhase(rep.ResultPhase, rep.NewEpoch)
		},
		OnAudioDuck: func(ducked bool, gain float32) {
			if !isCurrentSession() {
				return
			}
			if c.cb.OnAudioDuck != nil {
				c.cb.OnAudioDuck(ducked, gain)
			}
		},
		OnHonestActionNotice: func(notice string) {
			if !isCurrentSession() {
				return
			}
			if c.cb.OnHonestActionNotice != nil {
				c.cb.OnHonestActionNotice(notice)
			}
		},
	}
}

// SetLocalSTTRuntime updates the ephemeral in-memory loopback URL and BearerToken for
// dive-launcher's managed SenseVoice-Small STT server. Token bytes are cloned defensively,
// prior bytes are zeroed, and nothing is ever written to config files or logs.
func (c *SessionCore) SetLocalSTTRuntime(baseURL, modelID string, bearerToken []byte) {
	if c == nil {
		return
	}
	trimmedURL := strings.TrimSpace(baseURL)
	if trimmedURL != "" && !config.IsLoopbackEndpoint(trimmedURL) {
		trimmedURL = ""
	}
	c.localSTTMu.Lock()
	clear(c.localSTTToken)
	if trimmedURL == "" {
		c.localSTTBaseURL = ""
		c.localSTTModelID = ""
		c.localSTTToken = nil
	} else {
		c.localSTTBaseURL = trimmedURL
		c.localSTTModelID = strings.TrimSpace(modelID)
		if len(bearerToken) > 0 {
			c.localSTTToken = bytes.Clone(bearerToken)
		} else {
			c.localSTTToken = nil
		}
	}
	c.localSTTMu.Unlock()
}

// LocalSTTRuntimeURL returns the currently configured in-memory loopback local STT URL, if any.
func (c *SessionCore) LocalSTTRuntimeURL() string {
	if c == nil {
		return ""
	}
	c.localSTTMu.RLock()
	defer c.localSTTMu.RUnlock()
	return c.localSTTBaseURL
}

type localSTTProviderWrapper struct {
	inner        realtime.Provider
	stt          speech.Transcriber
	confirmShort bool
	zeroTok      func()
	events       chan realtime.Event
	synthCh      chan realtime.Event
	ctx          context.Context
	cancel       context.CancelFunc
	wg           sync.WaitGroup
	closeOnce    sync.Once
}

func newLocalSTTProviderWrapper(inner realtime.Provider, stt speech.Transcriber, confirmShort bool, zeroTok func()) *localSTTProviderWrapper {
	ctx, cancel := context.WithCancel(context.Background())
	w := &localSTTProviderWrapper{
		inner:        inner,
		stt:          stt,
		confirmShort: confirmShort,
		zeroTok:      zeroTok,
		events:       make(chan realtime.Event, 64),
		synthCh:      make(chan realtime.Event, 8),
		ctx:          ctx,
		cancel:       cancel,
	}
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		defer close(w.events)
		inCh := inner.Events()
		for {
			// Prioritize locally emitted STT transcript / warning events before inner responses.
			select {
			case ev := <-w.synthCh:
				select {
				case w.events <- ev:
				case <-ctx.Done():
					return
				}
				continue
			default:
			}
			select {
			case <-ctx.Done():
				return
			case ev := <-w.synthCh:
				select {
				case w.events <- ev:
				case <-ctx.Done():
					return
				}
			case ev, ok := <-inCh:
				if !ok {
					return
				}
				select {
				case w.events <- ev:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return w
}

func (w *localSTTProviderWrapper) emit(ev realtime.Event) {
	select {
	case w.synthCh <- ev:
	case <-w.ctx.Done():
	}
}

func (w *localSTTProviderWrapper) Name() string { return w.inner.Name() }

func (w *localSTTProviderWrapper) Capabilities() realtime.ProviderCapabilities {
	caps := w.inner.Capabilities()
	caps.SupportsAudioInput = true
	caps.UserTranscriptCap = realtime.UserTranscriptBatchFinal
	return caps
}

func (w *localSTTProviderWrapper) Connect(ctx context.Context, policy config.SessionPolicy) error {
	return w.inner.Connect(ctx, policy)
}

func (w *localSTTProviderWrapper) SubmitTurn(ctx context.Context, in realtime.TurnInput) error {
	if strings.TrimSpace(in.Text) == "" && len(in.AudioPCM16) > 0 && w.stt != nil {
		var flat bytes.Buffer
		for _, ch := range in.AudioPCM16 {
			_, _ = flat.Write(ch)
		}
		var transcribed string
		if flat.Len() > 0 {
			var err error
			transcribed, err = w.stt.Transcribe(ctx, flat.Bytes(), 16000)
			if err != nil {
				w.emit(realtime.Event{
					Kind:       realtime.EventError,
					SessionID:  in.SessionID,
					Epoch:      in.Epoch,
					TurnID:     in.TurnID,
					ObservedAt: time.Now(),
					ReasonCode: "stt_failed",
					Err:        err,
				})
				return err
			}
		}
		rawText := strings.TrimSpace(transcribed)
		if tutor.IsEmptyOrNoiseTranscript(rawText) {
			w.emit(realtime.Event{
				Kind:       realtime.EventWarning,
				SessionID:  in.SessionID,
				Epoch:      in.Epoch,
				TurnID:     in.TurnID,
				ObservedAt: time.Now(),
				ReasonCode: "stt_empty_or_noise",
				Text:       rawText,
			})
			w.emit(realtime.Event{
				Kind:       realtime.EventTurnComplete,
				SessionID:  in.SessionID,
				Epoch:      in.Epoch,
				TurnID:     in.TurnID,
				ObservedAt: time.Now(),
			})
			return nil
		}
		if w.confirmShort && tutor.IsShortAccidentalUtterance(rawText) {
			w.emit(realtime.Event{
				Kind:       realtime.EventWarning,
				SessionID:  in.SessionID,
				Epoch:      in.Epoch,
				TurnID:     in.TurnID,
				ObservedAt: time.Now(),
				ReasonCode: "stt_short_confirm",
				Text:       rawText,
			})
			w.emit(realtime.Event{
				Kind:       realtime.EventTurnComplete,
				SessionID:  in.SessionID,
				Epoch:      in.Epoch,
				TurnID:     in.TurnID,
				ObservedAt: time.Now(),
			})
			return nil
		}
		w.emit(realtime.Event{
			Kind:       realtime.EventUserTranscript,
			SessionID:  in.SessionID,
			Epoch:      in.Epoch,
			TurnID:     in.TurnID,
			ObservedAt: time.Now(),
			Text:       rawText,
		})
		in.Text = rawText
		in.AudioPCM16 = nil
	}
	return w.inner.SubmitTurn(ctx, in)
}

func (w *localSTTProviderWrapper) CancelTurn(ctx context.Context, prevEpoch, newEpoch uint64) error {
	return w.inner.CancelTurn(ctx, prevEpoch, newEpoch)
}

func (w *localSTTProviderWrapper) SendMuteHint(ctx context.Context, muted bool) error {
	if mp, ok := w.inner.(realtime.MuteHintProvider); ok {
		return mp.SendMuteHint(ctx, muted)
	}
	return nil
}

func (w *localSTTProviderWrapper) Events() <-chan realtime.Event { return w.events }

func (w *localSTTProviderWrapper) Close() error {
	var err error
	w.closeOnce.Do(func() {
		w.cancel()
		if w.inner != nil {
			err = w.inner.Close()
		}
		w.wg.Wait()
		if w.zeroTok != nil {
			w.zeroTok()
		}
	})
	return err
}

func (c *SessionCore) buildProviderForPolicy(pol config.SessionPolicy, secrets config.SecretReader, budget *control.SessionBudget) (realtime.Provider, error) {
	if pol.Speech().EffectiveSTTProvider() != config.SpeechSTTLocalSenseVoice {
		if c.buildProv == nil {
			return nil, errors.New("session: provider builder is nil")
		}
		return c.buildProv(pol, secrets, budget)
	}
	c.localSTTMu.RLock()
	baseURL := c.localSTTBaseURL
	modelID := c.localSTTModelID
	var tokCopy []byte
	if len(c.localSTTToken) > 0 {
		tokCopy = bytes.Clone(c.localSTTToken)
	}
	c.localSTTMu.RUnlock()
	if baseURL == "" || !pol.Speech().CanTranscribeAudio() {
		if c.buildProv == nil {
			return nil, errors.New("session: provider builder is nil")
		}
		return c.buildProv(pol, secrets, budget)
	}
	var tokFn func() ([]byte, error)
	var zeroTok func()
	if len(tokCopy) > 0 {
		var tokMu sync.Mutex
		tokFn = func() ([]byte, error) {
			tokMu.Lock()
			defer tokMu.Unlock()
			if len(tokCopy) == 0 {
				return nil, errors.New("session: local STT token cleared")
			}
			c.localSTTMu.RLock()
			stillSame := c.localSTTBaseURL == baseURL && bytes.Equal(c.localSTTToken, tokCopy)
			c.localSTTMu.RUnlock()
			if !stillSame {
				return nil, errors.New("session: local STT runtime endpoint or token changed")
			}
			return bytes.Clone(tokCopy), nil
		}
		zeroTok = func() {
			tokMu.Lock()
			clear(tokCopy)
			tokCopy = nil
			tokMu.Unlock()
		}
	}
	if pol.Provider() == config.ProviderCustom {
		return defaultProviderBuilderWithSTTOverride(pol, secrets, budget, baseURL, modelID, tokFn)
	}
	if c.buildProv == nil {
		if zeroTok != nil {
			zeroTok()
		}
		return nil, errors.New("session: provider builder is nil")
	}
	inner, err := c.buildProv(pol, secrets, budget)
	if err != nil {
		if zeroTok != nil {
			zeroTok()
		}
		return nil, err
	}
	model := strings.TrimSpace(modelID)
	if model == "" {
		model = pol.Speech().STTModel
	}
	if model == "" {
		model = config.DefaultLocalSTTModelID
	}
	sttClient, sttErr := speech.NewSTTClient(speech.STTConfig{
		BaseURL:               strings.TrimSpace(baseURL),
		AllowLANPlaintextHTTP: false,
		Model:                 model,
		APIKeyFunc:            tokFn,
	})
	if sttErr != nil {
		if zeroTok != nil {
			zeroTok()
		}
		c.logger.Warn("managed local STT wrapper skipped due to client init error", "err", sttErr)
		return inner, nil
	}
	return newLocalSTTProviderWrapper(inner, sttClient, pol.Speech().ConfirmShortUtterance, zeroTok), nil
}

const estimatedTokensPerImageFrame int64 = 765

func (c *SessionCore) resetSessionCostTracking(sessionID string) {
	if c == nil || sessionID == "" {
		return
	}
	c.costDeltaMu.Lock()
	if c.costSessID != sessionID {
		c.costSessID = sessionID
		c.costLastIn = 0
		c.costLastOut = 0
		c.costLastAud = 0
		c.costLastImg = 0
		c.costDeltaMu.Unlock()
		telemetry.DefaultSessionCostTracker().Reset()
		return
	}
	c.costDeltaMu.Unlock()
}

func (c *SessionCore) recordSessionCostDelta(sessionID string) {
	if sessionID == "" {
		return
	}
	c.opMu.Lock()
	eng := c.activeEngine
	pol := c.activePolicy
	c.opMu.Unlock()
	if eng == nil || pol == nil || pol.SessionID() != sessionID {
		return
	}
	usage := eng.BudgetSnapshot()
	audioTok := int64(math.Round(usage.AudioHistorySecs * 25.0))
	if audioTok < 0 {
		audioTok = 0
	}
	c.costDeltaMu.Lock()
	var resetTracker bool
	if c.costSessID != sessionID {
		c.costSessID = sessionID
		c.costLastIn = 0
		c.costLastOut = 0
		c.costLastAud = 0
		c.costLastImg = 0
		resetTracker = true
	}
	dIn := usage.InputTokens - c.costLastIn
	dOut := usage.OutputTokens - c.costLastOut
	dAud := audioTok - c.costLastAud
	dImg := usage.ImageFrames - c.costLastImg
	if dIn > 0 {
		c.costLastIn = usage.InputTokens
	} else {
		dIn = 0
	}
	if dOut > 0 {
		c.costLastOut = usage.OutputTokens
	} else {
		dOut = 0
	}
	if dAud > 0 {
		c.costLastAud = audioTok
	} else {
		dAud = 0
	}
	if dImg > 0 {
		c.costLastImg = usage.ImageFrames
	} else {
		dImg = 0
	}
	c.costDeltaMu.Unlock()
	if resetTracker {
		telemetry.DefaultSessionCostTracker().Reset()
	}
	if dIn == 0 && dOut == 0 && dAud == 0 && dImg == 0 {
		return
	}
	telemetry.DefaultSessionCostTracker().Record(telemetry.UsageRecord{
		Provider:         string(pol.Provider()),
		Model:            pol.Model(),
		InputTokens:      dIn,
		OutputTokens:     dOut,
		AudioInputTokens: dAud,
		ImageTokens:      dImg * estimatedTokensPerImageFrame,
		Estimated:        true,
	})
}

// BeginPendingAction gates speculative completion audio/transcripts on TutorEngine while an
// external execution action is in flight.
func (c *SessionCore) BeginPendingAction(actionID string) {
	if c == nil || strings.TrimSpace(actionID) == "" {
		return
	}
	c.opMu.Lock()
	eng := c.activeEngine
	pol := c.activePolicy
	c.opMu.Unlock()
	if eng == nil || pol == nil {
		return
	}
	eng.BeginPendingAction(pol.SessionID(), eng.CurrentEpoch(), actionID)
}

// ResolvePendingAction resolves a previously begun pending action on TutorEngine, flushing
// buffered output on success or discarding it and emitting localizedFailureNotice on failure.
func (c *SessionCore) ResolvePendingAction(res domain.ActionResult, localizedFailureNotice string) {
	if c == nil || strings.TrimSpace(res.ActionID) == "" {
		return
	}
	c.opMu.Lock()
	eng := c.activeEngine
	pol := c.activePolicy
	c.opMu.Unlock()
	if eng == nil || pol == nil {
		return
	}
	eng.ResolvePendingAction(pol.SessionID(), eng.CurrentEpoch(), res, localizedFailureNotice)
}

// IsOnsetLocked reports whether TutorEngine's acoustic onset pre-lock is currently active and unexpired.
func (c *SessionCore) IsOnsetLocked() bool {
	if c == nil {
		return false
	}
	c.opMu.Lock()
	eng := c.activeEngine
	c.opMu.Unlock()
	if eng == nil {
		return false
	}
	return eng.IsOnsetLocked()
}

// HandleSpeechOnset engages TutorEngine's acoustic OnsetGuard and playback ducking while speaking or acting.
func (c *SessionCore) HandleSpeechOnset() uint64 {
	if c == nil {
		return 0
	}
	c.opMu.Lock()
	eng := c.activeEngine
	c.opMu.Unlock()
	if eng == nil {
		return 0
	}
	return eng.HandleSpeechOnset()
}

// DiscardEchoOnset discards a spurious TTS echo / click-pop onset token.
func (c *SessionCore) DiscardEchoOnset(token uint64) bool {
	if c == nil {
		return false
	}
	c.opMu.Lock()
	eng := c.activeEngine
	c.opMu.Unlock()
	if eng == nil {
		return false
	}
	return eng.DiscardEchoOnset(token)
}

// EvaluateUserUtterance routes user speech/text through TutorEngine's 3-path non-destructive guard
// (wait-free standalone stop, backchannel duck-resume, and mid-flight revision steering).
func (c *SessionCore) EvaluateUserUtterance(text string, isFinal bool, moment tutor.TurnMoment) (tutor.TurnDecision, bool) {
	if c == nil {
		return tutor.TurnDecision{}, false
	}
	c.opMu.Lock()
	eng := c.activeEngine
	c.opMu.Unlock()
	if eng == nil {
		return tutor.TurnDecision{}, false
	}
	return eng.EvaluateUserUtterance(text, isFinal, moment), true
}

func (c *SessionCore) queryPermissions() control.PermissionSnapshot {
	if c.permissions == nil {
		return control.PermissionSnapshot{
			ScreenRecording: "not_required",
			Microphone:      "not_required",
		}
	}
	snap, err := c.permissions.CheckAll()
	if err != nil {
		return control.PermissionSnapshot{
			ScreenRecording: "unknown",
			Microphone:      "unknown",
		}
	}
	return snap
}

func (c *SessionCore) persistOnboardingLocked(st control.OnboardingState) error {
	if c.onbStore == nil {
		return nil
	}
	return c.onbStore.Save(st)
}

func (c *SessionCore) emitIssue(iss control.Issue) {
	if c.cb.OnIssue != nil {
		c.cb.OnIssue(iss)
	}
}

func (c *SessionCore) clearIssue() {
	if c.cb.OnIssueCleared != nil {
		c.cb.OnIssueCleared()
	}
}

func (c *SessionCore) notifyPhase(phase control.SessionPhase, ep uint64) {
	if c.cb.OnPhaseChanged != nil {
		c.cb.OnPhaseChanged(phase, ep)
	}
}

// SetExtraExcludePIDs dynamically updates auxiliary Dive Makeup helper PIDs (e.g. dive-approval
// during controlled execution) on the underlying capture observer so approval windows never
// trigger capture self-pollution (ADR-0004).
func (c *SessionCore) SetExtraExcludePIDs(pids []int) {
	type extraPIDExcluder interface {
		SetExtraExcludePIDs([]int)
	}
	if ex, ok := c.observer.(extraPIDExcluder); ok {
		ex.SetExtraExcludePIDs(pids)
	}
}

// IsExclusionVerified reports whether capture-side own-window exclusion is currently verified.
func (c *SessionCore) IsExclusionVerified() bool {
	if c.exclHealth == nil {
		return false
	}
	snap := c.exclHealth.Snapshot()
	return snap.State == privacy.HealthHealthy && snap.LastExclusionState == privacy.ExclusionVerified
}

// SetReplayVisible records whether the Native GPU Replay window is currently shown under opMu
// so StartLiveSession and Replay visibility checks are strictly serialized (Codex P1-1, P1-25).
func (c *SessionCore) SetReplayVisible(visible bool) {
	c.opMu.Lock()
	c.replayVisible.Store(visible)
	c.opMu.Unlock()
}

// SuspendSharingForReplay halts active LIVE desktop screen sharing fail-closed before revealing Replay
// whenever capture-side exclusion has not yet been verified, while preserving offline zero-capture
// sandboxes intact (AGENTS.md §2.4, Codex P1-25 & P2-08).
func (c *SessionCore) SuspendSharingForReplay(reason string) bool {
	c.opMu.Lock()
	isLiveSharing := c.activePolicy != nil && c.activeSandboxID == "" && c.activePolicy.ScreenSharingAllowed()
	inTransition := c.transitioning
	c.opMu.Unlock()
	if inTransition {
		return false
	}
	if isLiveSharing {
		c.StopSession(control.StopSourceSelfPollution, reason)
	}
	c.opMu.Lock()
	stillLive := c.activePolicy != nil && c.activeSandboxID == "" && c.activePolicy.ScreenSharingAllowed()
	c.opMu.Unlock()
	return !stillLive
}

// IsStandaloneSTTSession reports whether the active session uses a Custom provider with standalone STT
// (where EventUserTranscript fires once with a complete final transcript rather than streaming partials).
func (c *SessionCore) IsStandaloneSTTSession() bool {
	if c == nil {
		return false
	}
	c.opMu.Lock()
	pol := c.activePolicy
	c.opMu.Unlock()
	if pol == nil || !pol.Speech().CanTranscribeAudio() {
		return false
	}
	if pol.Provider() == config.ProviderCustom {
		return true
	}
	return pol.Speech().EffectiveSTTProvider() == config.SpeechSTTLocalSenseVoice && c.LocalSTTRuntimeURL() != ""
}

// IsBatchFinalUserTranscriptSession reports whether the active session's provider emits complete
// final user transcripts per turn (e.g. Qwen & OpenAI Realtime) rather than streaming partials,
// allowing 0ms voice-to-execution dispatch without waiting for a settle debounce.
func (c *SessionCore) IsBatchFinalUserTranscriptSession() bool {
	if c == nil {
		return false
	}
	c.opMu.Lock()
	eng := c.activeEngine
	hasPol := c.activePolicy != nil
	capVal := c.activeTranscriptCap
	c.opMu.Unlock()
	if eng == nil || !hasPol || capVal != realtime.UserTranscriptBatchFinal {
		return false
	}
	ph := eng.Phase()
	return ph != control.SessionPhaseStopped && ph != control.SessionPhaseStoppedForSafety
}

// ShouldClientAutoEndpoint reports whether unified-bar/toggle PTT should apply client-side
// adaptive silence endpointing without risking double-commits against server-side VAD.
func (c *SessionCore) ShouldClientAutoEndpoint() bool {
	if c == nil {
		return false
	}
	c.opMu.Lock()
	pol := c.activePolicy
	c.opMu.Unlock()
	if pol == nil {
		return false
	}
	if pol.Provider() == config.ProviderCustom {
		return pol.Speech().CanTranscribeAudio()
	}
	switch pol.Provider() {
	case config.ProviderMock, config.ProviderQwen, config.ProviderOpenAI, config.ProviderGemini:
		// All verified manual-VAD / turn_detection:null providers.
		return true
	default:
		return false
	}
}

// QueryActiveWindowIdentity returns the current foreground window identity using the read-only
// observer without performing a full accessibility tree snapshot.
func (c *SessionCore) QueryActiveWindowIdentity(ctx context.Context) (domain.WindowIdentity, error) {
	if c == nil || c.observer == nil {
		return domain.WindowIdentity{}, errors.New("session: read-only screen observer unavailable")
	}
	type activeWindowQuerier interface {
		ActiveWindow(ctx context.Context, excludePID int) (domain.WindowIdentity, error)
	}
	awq, ok := c.observer.(activeWindowQuerier)
	if !ok {
		return domain.WindowIdentity{}, observe.ErrAXUnsupported
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return awq.ActiveWindow(ctx, 0)
}

// QueryActiveWindowElements captures strictly read-only accessibility/UIA controls for the
// current foreground target window under a bounded timeout runner so hung apps never stall UI.
func (c *SessionCore) QueryActiveWindowElements(ctx context.Context) (domain.WindowIdentity, observe.AXSnapshot, error) {
	if c == nil || c.observer == nil {
		return domain.WindowIdentity{}, observe.AXSnapshot{}, errors.New("session: read-only screen observer unavailable")
	}
	type activeWindowQuerier interface {
		ActiveWindow(ctx context.Context, excludePID int) (domain.WindowIdentity, error)
	}
	awq, ok := c.observer.(activeWindowQuerier)
	if !ok {
		return domain.WindowIdentity{}, observe.AXSnapshot{}, observe.ErrAXUnsupported
	}
	if ctx == nil {
		ctx = context.Background()
	}
	win, err := awq.ActiveWindow(ctx, 0)
	if err != nil {
		return domain.WindowIdentity{}, observe.AXSnapshot{}, err
	}
	if win.PID <= 0 {
		return win, observe.AXSnapshot{}, errors.New("session: active window PID unavailable")
	}
	c.axRunnerMu.Lock()
	if c.axRunner == nil {
		c.axRunner = observe.NewBoundedAXRunner(2, 400*time.Millisecond)
	}
	runner := c.axRunner
	c.axRunnerMu.Unlock()
	snap, err := observe.SnapshotUIElements(ctx, runner, win.PID)
	return win, snap, err
}

const (
	maxSanitizedDiagRunes = 160
	maxWarnThrottleKeys   = 64
)

func sanitizeDiagDetail(detail string) string {
	trimmed := strings.TrimSpace(detail)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(min(len(trimmed), maxSanitizedDiagRunes))
	runes := 0
	lastSpace := false
	for _, r := range trimmed {
		if r == '\r' || r == '\n' || r == '\t' || unicode.IsControl(r) || unicode.IsSpace(r) {
			if !lastSpace && runes > 0 {
				b.WriteByte(' ')
				runes++
				lastSpace = true
			}
		} else {
			b.WriteRune(r)
			runes++
			lastSpace = false
		}
		if runes >= maxSanitizedDiagRunes {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

func (c *SessionCore) logThrottledWarn(key string, minInterval time.Duration, msg string, args ...any) {
	if c == nil || c.logger == nil {
		return
	}
	now := time.Now()
	if c.nowFn != nil {
		now = c.nowFn()
	}
	c.warnThrottleMu.Lock()
	if c.warnLastLogged == nil {
		c.warnLastLogged = make(map[string]time.Time)
	}
	if last, ok := c.warnLastLogged[key]; ok && minInterval > 0 && now.Sub(last) < minInterval {
		c.warnThrottleMu.Unlock()
		return
	}
	if len(c.warnLastLogged) >= maxWarnThrottleKeys {
		clear(c.warnLastLogged)
	}
	c.warnLastLogged[key] = now
	c.warnThrottleMu.Unlock()
	c.logger.Warn(msg, args...)
}
