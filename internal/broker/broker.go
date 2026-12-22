package broker

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/web-casa/divemakeup/internal/decision"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
	"github.com/web-casa/divemakeup/internal/telemetry"
)

const (
	defaultApprovalTTL          = 45 * time.Second
	defaultMaxObservationAge    = 5 * time.Second
	defaultMaxPendingChallenges = 32
	defaultMaxTrackedActions    = 4096
	maxActionKeys               = 8
	maxActionTextBytes          = 4096
	maxScrollDelta              = 10000.0
	maxCoordAbs                 = 1_000_000.0

	// DefaultPostApprovalFocusWait is the bounded one-shot wait for the target window to regain
	// OS focus after the isolated approval window dismisses (v0.5.1 Batch 1.1).
	DefaultPostApprovalFocusWait = 400 * time.Millisecond
	// MaxPostApprovalFocusWait is the hard upper bound on post-approval target focus recovery.
	MaxPostApprovalFocusWait = 400 * time.Millisecond
	postApprovalPollInterval = 25 * time.Millisecond
)

var (
	ErrNoWriteLease                 = errors.New("broker: principal does not hold active write lease")
	ErrWriteLeaseConflict           = errors.New("broker: another principal already holds the write lease")
	ErrStaleEpoch                   = errors.New("broker: stale execution epoch")
	ErrMonitorUnhealthy             = errors.New("broker: takeover monitor unhealthy (fail-closed)")
	ErrQuietPeriodActive            = errors.New("broker: human quiet period active")
	ErrApprovalRoleRequired         = errors.New("broker: only isolated RoleApproval may submit approval decisions")
	ErrApprovalSinkMissing          = errors.New("broker: isolated approval sink not configured (fail-closed)")
	ErrInvalidApproval              = errors.New("broker: approval challenge invalid, expired, policy-changed, or already consumed")
	ErrTargetVerification           = errors.New("broker: pre-dispatch target verification failed")
	ErrDuplicateActionID            = errors.New("broker: duplicate action ID already processed or pending")
	ErrMissingActionID              = errors.New("broker: action ID is required")
	ErrUnknownActionID              = errors.New("broker: unknown action ID")
	ErrUnsupportedAction            = errors.New("broker: unsupported or malformed desktop action")
	ErrHumanManualRequired          = errors.New("broker: irreversible L3 action must be completed manually by the user")
	ErrDeadlineExpired              = errors.New("broker: proposal deadline expired")
	ErrTooManyPending               = errors.New("broker: too many pending approval challenges")
	ErrActionCapacity               = errors.New("broker: tracked action deduplication capacity exceeded")
	ErrLedgerDegraded               = errors.New("broker: input ledger degraded after persistence/release failure (fail-closed)")
	ErrBrokerDraining               = errors.New("broker: safety broker is draining for shutdown (latched fail-closed)")
	ErrWindowLockActionOutsideScope = errors.New("window_lock_action_outside_scope")
	ErrWindowLockFocusDrifted       = errors.New("window_lock_focus_drifted")
)

// Compile-time check that SafetyBroker satisfies ports.ActionProposer without leaking secrets.
var _ ports.ActionProposer = (*SafetyBroker)(nil)

// LockedWindowScope records SafetyBroker's authoritative single-window execution lock.
// AppLabel is strictly derived from AppID — NEVER raw window titles.
type LockedWindowScope struct {
	Enabled              bool
	WindowID             string
	PID                  int
	ProcessStartUnixNano int64
	AppLabel             string
}

// ExecProgress carries conservative typing progress reported by interruptible executors.
type ExecProgress struct {
	DispatchedRunes     int
	ProgressUnconfirmed bool
}

// Executor is the private OS input sink owned exclusively by SafetyBroker.
// No Runtime, Tutor, UI, or MCP component can obtain this interface.
type Executor interface {
	Execute(ctx context.Context, act domain.Action) (domain.Outcome, error)
	ReleaseKey(key string) error
	ReleaseButton(button string) error
}

// ProgressExecutor is an optional extension of Executor reporting conservative typing progress
// when interrupted mid-chunk.
type ProgressExecutor interface {
	Executor
	ExecuteWithProgress(ctx context.Context, act domain.Action) (domain.Outcome, ExecProgress, error)
}

// TargetVerifier performs fresh observation right before OS input submission (and again after approval)
// to verify window instance identity, absence of occluding modals, local visual digest, and UIPI bounds.
type TargetVerifier func(ctx context.Context, proposal domain.ActionProposal) (domain.ObservationSnapshot, error)

// PatchSampler optionally captures a fresh RGBA frame of the target display so SafetyBroker can
// execute VerifyTargetPatchStable right before pointer dispatch (Codex P0-2).
type PatchSampler func(ctx context.Context, proposal domain.ActionProposal) (*image.RGBA, error)

// ApprovalPrompt is an immutable value delivered exclusively to the isolated cmd/dive-approval process.
// It is NEVER returned to the proposing Runtime, UI, or MCP caller.
type ApprovalPrompt struct {
	ChallengeID          string
	ChallengeNonce       string
	SessionID            string
	Epoch                uint64
	PrincipalID          string
	PrincipalRole        domain.PrincipalRole
	ActionID             string
	ActionDigest         string
	ActionKind           domain.ActionKind
	ActionTarget         string
	ProposerNote         string
	TargetWindowID       string
	TargetAppID          string
	TargetTitle          string
	TargetX              float64
	TargetY              float64
	HasTarget            bool
	PolicyRevision       uint64
	EffectiveRisk        domain.ActionRisk
	NeedsHand            bool
	TypedEcho            string
	SensitiveRedacted    bool
	RequireScrollConfirm bool
	Summary              string
	Lang                 string
	CurrentSafetyMode    string
	ExpiresAt            time.Time
}

// ApprovalSubmission is returned ONLY by the isolated cmd/dive-approval process over authenticated IPC.
type ApprovalSubmission struct {
	ChallengeID    string
	ChallengeNonce string
	Epoch          uint64
	Approved       bool
	SetSafetyMode  string         // Optional atomic mode switch: "full_auto" | "relaxed_safe" | "standard" | "read_only".
	Origin         ApprovalOrigin // Defaults to OriginPhysicalPointer for RoleApproval; OriginVoice rejected for needsHand.
	SubmittedAt    time.Time
}

// StopTiming captures the measurable four-stage emergency stop metrics (T0 -> T1 -> T2 -> T3).
type StopTiming struct {
	T0Observed time.Time
	T1Revoked  time.Time
	T2Stopped  time.Time
	T3Cleaned  time.Time
	T0ToT1     time.Duration
	T0ToT2     time.Duration
	T0ToT3     time.Duration
	OldEpoch   uint64
	NewEpoch   uint64
	CleanupErr error
}

type actionState uint8

const (
	actionPending actionState = iota + 1
	actionDispatching
	actionFinished
	actionUnknown
)

const (
	repeatClickGuardRadiusPx  = 12.0
	repeatClickHistoryCap     = 16
	repeatClickHistoryTTL     = 15 * time.Second
	repeatClickEscalateReason = "repeat_click_target_changed_or_stale"
)

type repeatClickEscalationError struct {
	obs domain.ObservationSnapshot
}

func (e *repeatClickEscalationError) Error() string {
	return repeatClickEscalateReason
}

// lastClickRecord tracks the most recently committed or indeterminate ActionClick inside
// SafetyBroker (guarded by b.mu; cleared on HandleTakeover, epoch change, or session reset).
type lastClickRecord struct {
	SessionID      string
	Epoch          uint64
	DisplayID      string
	TargetWindowID string
	X              float64
	Y              float64
	RegionDigest   string
	DispatchedAt   time.Time
	Outcome        domain.Outcome
}

type actionRecord struct {
	state                actionState
	outcome              domain.Outcome
	reason               string
	epoch                uint64
	irreversible         bool
	principalID          string
	principalInstanceGen uint64
	leaseGen             uint64
	challengeID          string
	recordedAt           time.Time
}

func sanitizeActionReason(reason string) string {
	return truncateUTF8Runes(telemetry.RedactString(strings.TrimSpace(reason)), 256, 512)
}

type approvalTarget struct {
	Window                     domain.WindowIdentity
	DisplayRevision            uint64
	TargetRevision             uint64
	RegionDigest               string
	BeforeFrame                *image.RGBA
	Layout                     domain.CompositionLayout
	DesktopActionAllowed       *bool
	InheritedForegroundBrowser bool
}

type pendingChallenge struct {
	challengeID    string
	challengeNonce string
	sessionID      string
	epoch          uint64
	leaseGen       uint64
	principalID    string
	principalRole  domain.PrincipalRole
	actionID       string
	actionDigest   string
	policyRevision uint64
	effectiveRisk  domain.ActionRisk
	needsHand      bool
	irreversible   bool
	target         approvalTarget
	expiresAt      time.Time // monotonic clock preserved
	proposal       domain.ActionProposal
	consumed       bool
}

// SafetyBroker is the single trusted login-session arbiter that owns:
//  1. Exclusive write-control lease arbitration across Desktop & MCP clients;
//  2. Monotonic Epoch revocation & takeover monitor health fail-closed gating;
//  3. Challenge-nonce single-use approval verification (isolated from UI/Runtime);
//  4. Serial OS action scheduling, pre-dispatch target verification, and InputLedger ownership.
type SafetyBroker struct {
	sessionID              string
	epochs                 *domain.EpochController
	ledger                 *InputLedger
	quiet                  *QuietPeriodGuard
	decider                decision.Engine
	executor               Executor
	verifier               TargetVerifier
	patchSampler           PatchSampler
	windowLockObserver     func(ctx context.Context) (domain.ObservationSnapshot, error)
	observerFn             func(ctx context.Context, includeImage bool, maxEdge int) (domain.ObservationSnapshot, error)
	preDispatchSettleDelay time.Duration
	postApprovalFocusWait  time.Duration
	approvalSink           func(ApprovalPrompt)
	onChallengesEmpty      func()
	currentLangFn          func() string
	currentSafetyModeFn    func() string
	onSafetyModeChange     func(mode string) error
	telemetry              *telemetry.Recorder
	approvalTTL            time.Duration
	maxObservationAge      time.Duration
	maxPendingChallenges   int
	maxTrackedActions      int
	nowFn                  func() time.Time
	physicalCoords         bool
	lockdownModeEnabled    bool

	policyRevision   atomic.Uint64
	monitorHealthy   atomic.Bool
	conservativeMode atomic.Bool
	readOnlyLocked   atomic.Bool
	stopping         atomic.Bool
	draining         atomic.Bool
	ledgerDegraded   atomic.Bool

	// Lock ordering: dispatchMu -> mu (never acquire dispatchMu while holding mu).
	dispatchMu sync.Mutex

	cancelMu         sync.Mutex
	inflightCancel   context.CancelFunc
	inflightActionID string
	inflightLeaseGen uint64
	inflightIsVerify bool

	mu                      sync.Mutex
	writeOwnerID            string
	writeOwnerRole          domain.PrincipalRole
	writeOwnerInstGen       uint64
	writeOwnerDisconnecting bool
	leaseGen                uint64
	challenges              map[string]*pendingChallenge
	actions                 map[string]actionRecord
	approvalPolicy          *ApprovalPolicyController
	webTaint                *WebTaintTracker
	retryGuard              *DispatchedNoRetryGuard
	observeTokens           *ObserveTokenStore
	windowLock              LockedWindowScope
	selfPIDs                []int
	recentClicks            []lastClickRecord
	actionVisualSeq         uint64
	lastActionVisual        *ipc.ActionVisualFeedback
}

// Config configures the sole trusted SafetyBroker instance.
// Zero values are strictly fail-closed:
//   - Conservative approval is ENABLED by default (set RelaxedApproval=true to relax L2 interactive prompts).
//   - Takeover monitor starts UNHEALTHY by default until SetTakeoverMonitorHealthy(true) is called.
//   - Verifier and Executor are mandatory.
type Config struct {
	SessionID              string
	Epochs                 *domain.EpochController
	Ledger                 *InputLedger
	Quiet                  *QuietPeriodGuard
	Decider                decision.Engine
	Executor               Executor
	Verifier               TargetVerifier
	PatchSampler           PatchSampler
	WindowLockObserver     func(ctx context.Context) (domain.ObservationSnapshot, error)
	ObserverFn             func(ctx context.Context, includeImage bool, maxEdge int) (domain.ObservationSnapshot, error)
	SelfPIDs               []int
	PreDispatchSettleDelay time.Duration // Clamped <= MaxPreDispatchSettleDelay (150ms); waits BEFORE final sample (Codex P0-2).
	PostApprovalFocusWait  time.Duration // Clamped <= MaxPostApprovalFocusWait (400ms); bounded one-shot focus recovery after approval dismissal.
	ApprovalSink           func(ApprovalPrompt)
	OnChallengesEmpty      func() // Invoked whenever pending approval challenges become empty (Codex P1-22).
	CurrentLangFn          func() string
	CurrentSafetyModeFn    func() string
	OnSafetyModeChange     func(mode string) error
	Telemetry              *telemetry.Recorder
	ApprovalTTL            time.Duration
	MaxObservationAge      time.Duration
	MaxPendingChallenges   int
	MaxTrackedActions      int
	RelaxedApproval        bool
	LockdownModeEnabled    bool
	NowFn                  func() time.Time
}

// NewSafetyBroker creates a strictly fail-closed SafetyBroker.
func NewSafetyBroker(cfg Config) (*SafetyBroker, error) {
	if strings.TrimSpace(cfg.SessionID) == "" {
		return nil, errors.New("broker: non-empty SessionID is required")
	}
	if cfg.Executor == nil {
		return nil, errors.New("broker: executor is required")
	}
	if cfg.Verifier == nil {
		return nil, errors.New("broker: target verifier is required (fail-closed)")
	}
	if cfg.Epochs == nil {
		cfg.Epochs = domain.NewEpochController()
	}
	if cfg.Ledger == nil {
		cfg.Ledger = NewInputLedger(cfg.SessionID, cfg.Epochs.Current(), "")
	}
	if cfg.Quiet == nil {
		cfg.Quiet = NewQuietPeriodGuard(DefaultQuietPeriodConfig())
	}
	if cfg.Decider == nil {
		cfg.Decider = decision.NewLocalDecider()
	}
	if cfg.Telemetry == nil {
		cfg.Telemetry = telemetry.NewRecorder(1024)
	}
	if cfg.ApprovalTTL <= 0 {
		cfg.ApprovalTTL = defaultApprovalTTL
	}
	if cfg.MaxObservationAge <= 0 {
		cfg.MaxObservationAge = defaultMaxObservationAge
	}
	if cfg.MaxPendingChallenges <= 0 {
		cfg.MaxPendingChallenges = defaultMaxPendingChallenges
	}
	if cfg.MaxTrackedActions <= 0 {
		cfg.MaxTrackedActions = defaultMaxTrackedActions
	}
	nowFn := cfg.NowFn
	if nowFn == nil {
		nowFn = time.Now
	}

	settleDelay := cfg.PreDispatchSettleDelay
	if settleDelay < 0 {
		settleDelay = 0
	}
	if settleDelay > MaxPreDispatchSettleDelay {
		settleDelay = MaxPreDispatchSettleDelay
	}
	focusWait := cfg.PostApprovalFocusWait
	if focusWait < 0 {
		focusWait = 0
	}
	if focusWait > MaxPostApprovalFocusWait {
		focusWait = MaxPostApprovalFocusWait
	}

	b := &SafetyBroker{
		sessionID:              cfg.SessionID,
		epochs:                 cfg.Epochs,
		ledger:                 cfg.Ledger,
		quiet:                  cfg.Quiet,
		decider:                cfg.Decider,
		executor:               cfg.Executor,
		verifier:               cfg.Verifier,
		patchSampler:           cfg.PatchSampler,
		windowLockObserver:     cfg.WindowLockObserver,
		observerFn:             cfg.ObserverFn,
		preDispatchSettleDelay: settleDelay,
		postApprovalFocusWait:  focusWait,
		approvalSink:           cfg.ApprovalSink,
		onChallengesEmpty:      cfg.OnChallengesEmpty,
		currentLangFn:          cfg.CurrentLangFn,
		currentSafetyModeFn:    cfg.CurrentSafetyModeFn,
		onSafetyModeChange:     cfg.OnSafetyModeChange,
		telemetry:              cfg.Telemetry,
		approvalTTL:            cfg.ApprovalTTL,
		maxObservationAge:      cfg.MaxObservationAge,
		maxPendingChallenges:   cfg.MaxPendingChallenges,
		maxTrackedActions:      cfg.MaxTrackedActions,
		nowFn:                  nowFn,
		physicalCoords:         domain.DesktopUsesPhysicalCoords(runtime.GOOS),
		lockdownModeEnabled:    cfg.LockdownModeEnabled,
		challenges:             make(map[string]*pendingChallenge),
		actions:                make(map[string]actionRecord),
		approvalPolicy:         NewApprovalPolicyController(),
		webTaint:               &WebTaintTracker{},
		retryGuard:             NewDispatchedNoRetryGuard(),
		observeTokens:          NewObserveTokenStore(ObserveTokenTTL, MaxActiveObserveTokens, nowFn),
	}
	if len(cfg.SelfPIDs) > 0 {
		b.SetSelfPIDs(cfg.SelfPIDs)
	}
	if cfg.RelaxedApproval {
		_ = b.approvalPolicy.SetTier(ApprovalTierRelaxedSafe)
	}
	b.policyRevision.Store(1)
	b.monitorHealthy.Store(false) // Fail-closed until takeover monitor reports healthy.
	b.conservativeMode.Store(!cfg.RelaxedApproval)
	return b, nil
}

// IsDraining reports whether the broker has latched permanent shutdown draining.
func (b *SafetyBroker) IsDraining() bool {
	return b.draining.Load()
}

// BeginDrainAndShutdown permanently latches draining=true so NO new write leases, proposals,
// approvals, or peer provisioning can ever succeed, clears active leases/challenges/window lock,
// revokes epoch, cancels in-flight dispatch, and releases app-owned InputLedger state (Codex P1).
func (b *SafetyBroker) BeginDrainAndShutdown(reason domain.RevocationReason, detail string) StopTiming {
	b.draining.Store(true)
	b.mu.Lock()
	b.writeOwnerID = ""
	b.writeOwnerRole = ""
	b.writeOwnerInstGen = 0
	b.writeOwnerDisconnecting = false
	b.windowLock = LockedWindowScope{}
	b.leaseGen++
	b.mu.Unlock()
	return b.HandleTakeover(reason, detail)
}

// SetSelfPIDs registers Dive Makeup's own process PIDs (launcher, UI, approval) so window locking
// fails closed if the foreground window belongs to Dive Makeup itself.
func (b *SafetyBroker) SetSelfPIDs(pids []int) {
	cleaned := make([]int, 0, len(pids))
	for _, pid := range pids {
		if pid > 0 && !slices.Contains(cleaned, pid) {
			cleaned = append(cleaned, pid)
		}
	}
	b.mu.Lock()
	b.selfPIDs = cleaned
	b.mu.Unlock()
}

func (b *SafetyBroker) isSelfPID(pid int) bool {
	if pid <= 0 {
		return false
	}
	if pid == os.Getpid() {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Contains(b.selfPIDs, pid)
}

// WindowLock returns a snapshot copy of SafetyBroker's authoritative single-window lock.
func (b *SafetyBroker) WindowLock() LockedWindowScope {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.windowLock
}

// ClearWindowLock immediately clears SafetyBroker's single-window scope lock
// and bumps policyRevision when a lock was active so pending approvals cannot bypass lock changes.
func (b *SafetyBroker) ClearWindowLock() {
	b.mu.Lock()
	wasEnabled := b.windowLock.Enabled
	b.windowLock = LockedWindowScope{}
	b.mu.Unlock()
	if wasEnabled {
		b.BumpPolicyRevision()
	}
}

// SetWindowLock enables or clears SafetyBroker's single-window execution lock.
// When enabled=true, the locked target is derived strictly from a fresh broker-side observation
// (NEVER from client-supplied window IDs) and fails closed on missing active windows or Dive Makeup PIDs.
func (b *SafetyBroker) SetWindowLock(ctx context.Context, enabled bool) (ipc.SetWindowLockResponse, error) {
	if !enabled {
		b.ClearWindowLock()
		return ipc.SetWindowLockResponse{WindowLockEnabled: false}, nil
	}
	if b.draining.Load() {
		return ipc.SetWindowLockResponse{}, ErrBrokerDraining
	}
	if err := ctx.Err(); err != nil {
		return ipc.SetWindowLockResponse{}, err
	}

	var snap domain.ObservationSnapshot
	var err error
	if b.windowLockObserver != nil {
		snap, err = b.windowLockObserver(ctx)
	} else {
		probe := domain.ActionProposal{
			SessionID:     b.sessionID,
			Epoch:         b.epochs.Current(),
			ObservationID: fmt.Sprintf("lock-probe-%d", b.nowFn().UnixNano()),
			Action:        domain.Action{Kind: domain.ActionRelease},
		}
		snap, err = b.verifier(ctx, probe)
	}
	if err != nil {
		return ipc.SetWindowLockResponse{}, fmt.Errorf("%w: cannot observe active window to lock: %v", ErrTargetVerification, err)
	}
	win := snap.ActiveWindow
	if strings.TrimSpace(win.WindowID) == "" || win.PID <= 0 || isLockscreenWindow(win) {
		return ipc.SetWindowLockResponse{}, fmt.Errorf("%w: no eligible active window to lock", ErrTargetVerification)
	}
	if b.isSelfPID(win.PID) {
		return ipc.SetWindowLockResponse{}, fmt.Errorf("%w: cannot lock onto Dive Makeup's own window", ErrWindowLockActionOutsideScope)
	}
	if b.draining.Load() {
		return ipc.SetWindowLockResponse{}, ErrBrokerDraining
	}

	lock := LockedWindowScope{
		Enabled:              true,
		WindowID:             strings.TrimSpace(win.WindowID),
		PID:                  win.PID,
		ProcessStartUnixNano: win.ProcessStartUnixNano,
		// App name ONLY — NEVER copy raw window Title to avoid leaking sensitive titles over status IPC.
		AppLabel: sanitizeBadgeString(win.AppID, 128),
	}
	b.mu.Lock()
	changed := !b.windowLock.Enabled ||
		b.windowLock.WindowID != lock.WindowID ||
		b.windowLock.PID != lock.PID ||
		b.windowLock.ProcessStartUnixNano != lock.ProcessStartUnixNano
	b.windowLock = lock
	b.mu.Unlock()
	if changed {
		b.BumpPolicyRevision()
	}
	return ipc.SetWindowLockResponse{
		WindowLockEnabled: true,
		LockedWindowID:    lock.WindowID,
		LockedAppLabel:    lock.AppLabel,
	}, nil
}

func isWindowLockEscapeHotkey(act domain.Action) bool {
	if act.Kind != domain.ActionHotkey && act.Kind != domain.ActionPress {
		return false
	}
	// Reject bare tap of win/lwin/rwin/super/meta/cmd that opens Start Menu / Overview.
	if len(act.Keys) == 1 {
		switch strings.ToLower(strings.TrimSpace(act.Keys[0])) {
		case "win", "lwin", "rwin", "super", "meta", "cmd", "command", "metaleft", "metaright", "lcmd", "rcmd":
			return true
		}
	}
	mods, primaries := domain.PolicyKeyParts(act.Keys, runtime.GOOS)
	hasWinMod := mods["win"]
	for _, pk := range primaries {
		if pk == "lwin" || pk == "rwin" {
			hasWinMod = true
		}
	}
	// Standalone held/single modifiers without other primaries can escape scope via OS gestures/menus.
	if len(primaries) == 0 && (mods["cmd"] || hasWinMod || (act.Hold && mods["alt"])) {
		return true
	}
	for _, pk := range primaries {
		if pk == "f3" || pk == "f11" {
			return true
		}
		if pk == "tab" && (mods["cmd"] || mods["alt"] || hasWinMod) {
			return true
		}
		if pk == "space" && (mods["cmd"] || mods["alt"] || hasWinMod) {
			return true
		}
		if pk == "h" && mods["cmd"] {
			return true
		}
		if pk == "escape" && (mods["alt"] || mods["ctrl"]) {
			return true
		}
		if pk == "f4" && mods["alt"] {
			return true
		}
	}
	return false
}

func isWindowLockAllowedAction(locked LockedWindowScope, act domain.Action) error {
	if !locked.Enabled || act.Kind == domain.ActionRelease {
		return nil
	}
	if act.Kind == domain.ActionOpenApp {
		return fmt.Errorf("%w: open_app is blocked while single-window lock is active", ErrWindowLockActionOutsideScope)
	}
	if act.Kind == domain.ActionOpenURL {
		return fmt.Errorf("%w: open_url is blocked while single-window lock is active", ErrWindowLockActionOutsideScope)
	}
	if tid := strings.TrimSpace(act.TargetWindowID); tid != "" && tid != locked.WindowID {
		return fmt.Errorf("%w: target window %q does not match locked window %q", ErrWindowLockActionOutsideScope, tid, locked.WindowID)
	}
	if isWindowLockEscapeHotkey(act) {
		return fmt.Errorf("%w: focus-escaping hotkey is blocked while single-window lock is active", ErrWindowLockActionOutsideScope)
	}
	return nil
}

func isWindowLockTargetAllowed(locked LockedWindowScope, act domain.Action, obs domain.ObservationSnapshot) error {
	if !locked.Enabled || act.Kind == domain.ActionRelease {
		return nil
	}
	win := resolvedTargetWindow(domain.ActionProposal{Action: act}, obs)
	winID := strings.TrimSpace(win.WindowID)
	sameProc := locked.PID > 0 &&
		win.PID == locked.PID &&
		(locked.ProcessStartUnixNano == 0 || win.ProcessStartUnixNano == locked.ProcessStartUnixNano)
	// Require exact locked WindowID; allow same-PID fallback strictly for un-ID'd transient popups/menus.
	if sameProc && (winID == locked.WindowID || winID == "") {
		return nil
	}
	return fmt.Errorf("%w: active window drifted outside locked scope", ErrWindowLockFocusDrifted)
}

// CurrentEpoch returns the active monotonic epoch.
func (b *SafetyBroker) CurrentEpoch() uint64 {
	return b.epochs.Current()
}

// PolicyRevision returns the current policy version.
func (b *SafetyBroker) PolicyRevision() uint64 {
	return b.policyRevision.Load()
}

// BumpPolicyRevision increments the policy version, cancels any in-flight verification context,
// and automatically invalidates all older pending approvals.
func (b *SafetyBroker) BumpPolicyRevision() uint64 {
	rev := b.policyRevision.Add(1)
	b.cancelMu.Lock()
	var verifyCancel context.CancelFunc
	if b.inflightIsVerify {
		verifyCancel = b.inflightCancel
	}
	b.cancelMu.Unlock()
	if verifyCancel != nil {
		verifyCancel()
	}
	b.mu.Lock()
	for id, ch := range b.challenges {
		if ch.policyRevision != rev {
			b.finishPendingActionWithReasonLocked(ch.actionID, domain.OutcomeRejected, "policy revision changed")
			b.recordActionVisualDeniedLocked(ch.epoch, ch.proposal, &ch.target.Window, ch.target.Layout)
			delete(b.challenges, id)
		}
	}
	b.mu.Unlock()
	return rev
}

// SetConservativeMode toggles conservative approval policy (L2 interactive actions require approval).
func (b *SafetyBroker) SetConservativeMode(enabled bool) {
	prev := b.conservativeMode.Swap(enabled)
	if prev != enabled {
		b.BumpPolicyRevision()
	}
}

// SetTakeoverMonitorHealthy updates monitor health. Any transition to unhealthy
// immediately fails closed by revoking the current epoch, canceling in-flight dispatch,
// and releasing app-owned InputLedger keys/buttons (Codex P1-15).
func (b *SafetyBroker) SetTakeoverMonitorHealthy(healthy bool) {
	prev := b.monitorHealthy.Swap(healthy)
	if prev && !healthy {
		_ = b.HandleTakeover(domain.RevokeHealthUnhealthy, "takeover monitor became unhealthy")
	}
}

// ApprovalTier returns the active approval tier (defaulting to ApprovalTierStandard if unset).
func (b *SafetyBroker) ApprovalTier() ApprovalTier {
	b.mu.Lock()
	pol := b.approvalPolicy
	b.mu.Unlock()
	if pol == nil {
		return ApprovalTierStandard
	}
	return pol.Tier()
}

// SetReadOnlyLocked toggles the broker's authoritative read-only execution lock.
// When locked, AcquireWriteLease and Propose fail closed with ErrNoWriteLease.
func (b *SafetyBroker) SetReadOnlyLocked(locked bool) {
	b.readOnlyLocked.Store(locked)
}

// IsReadOnlyLocked reports whether the broker is locked in read-only mode.
func (b *SafetyBroker) IsReadOnlyLocked() bool {
	return b.readOnlyLocked.Load()
}

// SetApprovalTier updates the active approval tier (rejecting forbidden "never" tier fail-closed
// and rejecting updates while draining), clears any read-only lock, and bumps policyRevision so
// pending or in-flight verifications cannot bypass the updated policy.
func (b *SafetyBroker) SetApprovalTier(tier ApprovalTier) error {
	if b.draining.Load() {
		return ErrBrokerDraining
	}
	b.mu.Lock()
	if b.draining.Load() {
		b.mu.Unlock()
		return ErrBrokerDraining
	}
	if b.approvalPolicy == nil {
		b.approvalPolicy = NewApprovalPolicyController()
	}
	if err := b.approvalPolicy.SetTier(tier); err != nil {
		b.mu.Unlock()
		return err
	}
	b.conservativeMode.Store(tier != ApprovalTierRelaxedSafe && tier != ApprovalTierFullAuto)
	b.readOnlyLocked.Store(false)
	b.mu.Unlock()
	b.BumpPolicyRevision()
	return nil
}

// ResetApprovalPolicyOnModelSwitch restores standard approval tier whenever the model changes.
func (b *SafetyBroker) ResetApprovalPolicyOnModelSwitch() {
	b.mu.Lock()
	if b.approvalPolicy != nil {
		b.approvalPolicy.ResetOnModelSwitch()
	}
	b.conservativeMode.Store(true)
	b.mu.Unlock()
	b.BumpPolicyRevision()
}

// ResetWebTaint clears session web taint, repeat-click history, interrupted-typing guards,
// and single-window lock on explicit fresh user session reset.
func (b *SafetyBroker) ResetWebTaint() {
	if b.webTaint != nil {
		b.webTaint.Reset()
	}
	if b.retryGuard != nil {
		b.retryGuard.ResetTextInterrupts()
	}
	b.mu.Lock()
	b.recentClicks = nil
	b.windowLock = LockedWindowScope{}
	b.mu.Unlock()
}

// AcquireWriteLease grants exclusive write control to one authenticated principal in this login session.
func (b *SafetyBroker) AcquireWriteLease(principalID string, role domain.PrincipalRole) error {
	return b.acquireWriteLeaseInternal(principalID, role, 0)
}

// AcquireWriteLeaseForPrincipal binds the write lease to an IPC-verified principal instance generation,
// preventing reconnected processes with the same name from silently inheriting a stale lease.
func (b *SafetyBroker) AcquireWriteLeaseForPrincipal(caller ipc.VerifiedPrincipal) error {
	if caller.InstanceGen == 0 {
		return errors.New("broker: verified principal must have non-zero InstanceGen")
	}
	return b.acquireWriteLeaseInternal(caller.PrincipalID, caller.Role, caller.InstanceGen)
}

func (b *SafetyBroker) acquireWriteLeaseInternal(principalID string, role domain.PrincipalRole, instGen uint64) error {
	if b.draining.Load() {
		return ErrBrokerDraining
	}
	if b.readOnlyLocked.Load() {
		return ErrNoWriteLease
	}
	if strings.TrimSpace(principalID) == "" {
		return errors.New("broker: non-empty principalID is required for write lease")
	}
	if !validWriterRole(role) {
		return fmt.Errorf("broker: role %q is not permitted to acquire a write lease", role)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	// Re-check draining/read-only inside b.mu to eliminate check-then-act race (Codex P1-11).
	if b.draining.Load() {
		return ErrBrokerDraining
	}
	if b.readOnlyLocked.Load() {
		return ErrNoWriteLease
	}
	if b.writeOwnerID != "" {
		if b.writeOwnerDisconnecting || b.writeOwnerID != principalID || b.writeOwnerRole != role || b.writeOwnerInstGen != instGen {
			return fmt.Errorf("%w: held by %s (%s)", ErrWriteLeaseConflict, b.writeOwnerID, b.writeOwnerRole)
		}
		return nil
	}
	b.leaseGen++
	b.writeOwnerID = principalID
	b.writeOwnerRole = role
	b.writeOwnerInstGen = instGen
	b.writeOwnerDisconnecting = false
	return nil
}

// OnPrincipalDisconnect immediately revokes the principal's write lease, increments Epoch,
// cancels any in-flight dispatch, and expires pending approval challenges owned by that principal.
func (b *SafetyBroker) OnPrincipalDisconnect(principalID string) {
	b.onPrincipalDisconnectInternal(principalID, 0, false)
}

// OnPrincipalInstanceDisconnect revokes the lease only if the disconnected process matches instGen.
func (b *SafetyBroker) OnPrincipalInstanceDisconnect(principalID string, instGen uint64) {
	b.onPrincipalDisconnectInternal(principalID, instGen, true)
}

func (b *SafetyBroker) onPrincipalDisconnectInternal(principalID string, instGen uint64, matchInst bool) {
	if principalID == "" {
		return
	}
	b.mu.Lock()
	wasOwner := !b.writeOwnerDisconnecting && b.writeOwnerID == principalID && (!matchInst || b.writeOwnerInstGen == instGen)
	ownerInst := b.writeOwnerInstGen
	if wasOwner {
		// Invalidate the disconnecting owner's leaseGen immediately so its in-flight
		// proposals/approvals cannot proceed, while keeping writeOwnerID occupied until
		// HandleTakeover finishes revoking the old epoch and releasing held inputs.
		// This linearizes lease handoff so the next writer never acquires a lease at a
		// pre-takeover epoch or gets its inputs released by the previous writer's cleanup.
		b.writeOwnerDisconnecting = true
		b.leaseGen++
	}
	clearedChallenges := false
	for id, ch := range b.challenges {
		if ch.principalID == principalID {
			b.finishPendingActionWithReasonLocked(ch.actionID, domain.OutcomeRejected, "principal disconnected")
			b.recordActionVisualDeniedLocked(ch.epoch, ch.proposal, &ch.target.Window, ch.target.Layout)
			delete(b.challenges, id)
			clearedChallenges = true
		}
	}
	emptyNow := clearedChallenges && len(b.challenges) == 0
	b.mu.Unlock()

	if emptyNow && b.onChallengesEmpty != nil {
		b.onChallengesEmpty()
	}
	if wasOwner {
		// Release any held keys/buttons owned by the disconnected writer BEFORE exposing the free lease.
		_ = b.HandleTakeover(domain.RevokeMCPControlChange, "write-lease owner disconnected")
		b.mu.Lock()
		if b.writeOwnerID == principalID && (!matchInst || b.writeOwnerInstGen == ownerInst) {
			b.writeOwnerID = ""
			b.writeOwnerRole = ""
			b.writeOwnerInstGen = 0
			b.writeOwnerDisconnecting = false
		}
		b.mu.Unlock()
	}
}

// ActionStatusForPrincipal returns the broker-authoritative outcome for actionID strictly
// when actionID was proposed by principalID (Pi P1-4).
func (b *SafetyBroker) ActionStatusForPrincipal(principalID, actionID string) (domain.Outcome, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rec, ok := b.actions[actionID]
	if !ok || (rec.principalID != "" && rec.principalID != principalID) {
		return domain.OutcomeNotStarted, false
	}
	return rec.outcome, true
}

// QueryActionResult returns the sanitized, broker-authoritative lifecycle state and outcome
// of actionID strictly for the originating verified principal instance (never exposing nonces
// or challenge internals). Missing/evicted records return State="unknown".
func (b *SafetyBroker) QueryActionResult(caller ipc.VerifiedPrincipal, actionID string) (ipc.ActionResultResponse, error) {
	if strings.TrimSpace(caller.PrincipalID) == "" {
		return ipc.ActionResultResponse{}, ErrNoWriteLease
	}
	if !validWriterRole(caller.Role) {
		return ipc.ActionResultResponse{}, ipc.ErrForbiddenRole
	}
	actionID = strings.TrimSpace(actionID)
	if actionID == "" {
		return ipc.ActionResultResponse{}, ErrMissingActionID
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.pruneExpiredChallengesLocked(b.nowFn())

	rec, exists := b.actions[actionID]
	if !exists {
		return ipc.ActionResultResponse{
			ActionID: actionID,
			State:    "unknown",
			Epoch:    b.epochs.Current(),
		}, nil
	}
	if rec.principalID != caller.PrincipalID {
		return ipc.ActionResultResponse{}, ErrUnknownActionID
	}
	if caller.InstanceGen == 0 || rec.principalInstanceGen != caller.InstanceGen {
		return ipc.ActionResultResponse{}, ErrNoWriteLease
	}

	state := "unknown"
	switch rec.state {
	case actionPending:
		state = "pending"
	case actionDispatching:
		state = "dispatching"
	case actionFinished, actionUnknown:
		state = "finished"
	}
	epoch := rec.epoch
	if epoch == 0 {
		epoch = b.epochs.Current()
	}
	return ipc.ActionResultResponse{
		ActionID: actionID,
		State:    state,
		Outcome:  rec.outcome,
		Reason:   sanitizeActionReason(rec.reason),
		Epoch:    epoch,
	}, nil
}

// CancelPrincipalAction performs exact action-bound and lease-generation-bound cancellation (Codex P1-5, Pi P1-1).
// Unknown, cross-principal, or already-finished action IDs NEVER revoke the global epoch, disturb unrelated
// in-flight actions/challenges, or touch the InputLedger.
func (b *SafetyBroker) CancelPrincipalAction(caller ipc.VerifiedPrincipal, actionID string) (bool, uint64, error) {
	actionID = strings.TrimSpace(actionID)
	if actionID == "" {
		return false, b.epochs.Current(), ErrMissingActionID
	}
	if caller.PrincipalID == "" || caller.InstanceGen == 0 || !validWriterRole(caller.Role) {
		return false, b.epochs.Current(), ErrNoWriteLease
	}

	b.mu.Lock()
	isOwner := b.writeOwnerID == caller.PrincipalID &&
		b.writeOwnerRole == caller.Role &&
		b.writeOwnerInstGen == caller.InstanceGen
	if !isOwner {
		b.mu.Unlock()
		return false, b.epochs.Current(), ErrNoWriteLease
	}
	leaseGen := b.leaseGen
	rec, exists := b.actions[actionID]
	if !exists || (rec.principalID != "" && rec.principalID != caller.PrincipalID) || (rec.leaseGen != 0 && rec.leaseGen != leaseGen) {
		b.mu.Unlock()
		return false, b.epochs.Current(), ErrUnknownActionID
	}
	switch rec.state {
	case actionFinished, actionUnknown:
		confirmed := rec.outcome == domain.OutcomeRejected || rec.outcome == domain.OutcomeFailed
		b.mu.Unlock()
		return confirmed, b.epochs.Current(), nil
	case actionPending:
		// Cancel ONLY this pending action and its associated challenge without touching unrelated actions or epoch!
		if rec.challengeID != "" {
			if ch, ok := b.challenges[rec.challengeID]; ok && ch.actionID == actionID && ch.leaseGen == leaseGen {
				b.recordActionVisualDeniedLocked(ch.epoch, ch.proposal, &ch.target.Window, ch.target.Layout)
				delete(b.challenges, rec.challengeID)
			}
		}
		b.finishPendingActionWithReasonLocked(actionID, domain.OutcomeRejected, "cancelled by principal")
		b.mu.Unlock()
		// If dispatch() is already running pre-dispatch target verification for this exact pending action,
		// cancel its verifyCtx immediately so it aborts in <1ms without holding dispatchMu.
		b.cancelMu.Lock()
		var verifyCancel context.CancelFunc
		if b.inflightActionID == actionID && b.inflightLeaseGen == leaseGen && b.inflightCancel != nil {
			verifyCancel = b.inflightCancel
		}
		b.cancelMu.Unlock()
		if verifyCancel != nil {
			verifyCancel()
		}
		return true, b.epochs.Current(), nil
	}
	b.mu.Unlock()

	// rec.state == actionDispatching: cancel ONLY if this exact (actionID, leaseGen) is currently executing.
	b.cancelMu.Lock()
	matchedInflight := b.inflightActionID == actionID && b.inflightLeaseGen == leaseGen && b.inflightCancel != nil
	var targetCancel context.CancelFunc
	if matchedInflight {
		targetCancel = b.inflightCancel
	}
	b.cancelMu.Unlock()

	if !matchedInflight {
		// Dispatch already finished between lock releases; inspect final outcome without touching unrelated actions.
		b.mu.Lock()
		finalRec, ok := b.actions[actionID]
		b.mu.Unlock()
		confirmed := ok && (finalRec.outcome == domain.OutcomeRejected || finalRec.outcome == domain.OutcomeFailed)
		return confirmed, b.epochs.Current(), nil
	}

	ev := b.epochs.Revoke(domain.RevokeApprovalCancelled, "principal cancelled active action")
	targetCancel()

	b.dispatchMu.Lock()
	cleanupErr := b.ledger.ReleaseOwned(ev.NewEpoch, b.executor.ReleaseKey, b.executor.ReleaseButton)
	if cleanupErr != nil {
		b.ledgerDegraded.Store(true)
	} else {
		b.ledgerDegraded.Store(false)
	}
	b.dispatchMu.Unlock()

	confirmed := cleanupErr == nil
	b.mu.Lock()
	if finalRec, ok := b.actions[actionID]; ok {
		switch finalRec.outcome {
		case domain.OutcomeUnknown, domain.OutcomeSubmitted, domain.OutcomeVerified:
			confirmed = false
		}
	}
	b.mu.Unlock()
	return confirmed, ev.NewEpoch, cleanupErr
}

// LastActionVisual returns a deep copy of the broker's latest zero-secret action
// visual feedback snapshot (or nil before any visual lifecycle event occurs).
func (b *SafetyBroker) LastActionVisual() *ipc.ActionVisualFeedback {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pruneExpiredChallengesLocked(b.nowFn())
	return cloneActionVisual(b.lastActionVisual)
}

func cloneActionVisual(src *ipc.ActionVisualFeedback) *ipc.ActionVisualFeedback {
	if src == nil {
		return nil
	}
	cp := *src
	if src.TargetRect != nil {
		r := *src.TargetRect
		cp.TargetRect = &r
	}
	return &cp
}

func mapVisualActionKind(kind domain.ActionKind) string {
	switch kind {
	case domain.ActionClick:
		return "click"
	case domain.ActionDoubleClick:
		return "double_click"
	case domain.ActionRightClick:
		return "right_click"
	case domain.ActionDrag:
		return "drag"
	case domain.ActionScroll:
		return "scroll"
	case domain.ActionHotkey, domain.ActionPress:
		return "hotkey"
	case domain.ActionText:
		return "type"
	case domain.ActionFocusWindow:
		return "focus_window"
	case domain.ActionOpenURL:
		return "open_url"
	case domain.ActionOpenApp:
		return "open_app"
	default:
		return ""
	}
}

func sanitizeBadgeString(s string, maxRunes int) string {
	if maxRunes <= 0 || s == "" {
		return ""
	}
	clean := strings.ToValidUTF8(s, "")
	var b strings.Builder
	b.Grow(len(clean))
	for _, r := range clean {
		if unicode.IsControl(r) ||
			unicode.Is(unicode.Cf, r) ||
			unicode.Is(unicode.Zl, r) ||
			unicode.Is(unicode.Zp, r) ||
			domain.IsInvisibleTextRune(r) {
			continue
		}
		b.WriteRune(r)
	}
	trimmed := strings.TrimSpace(b.String())
	if trimmed == "" {
		return ""
	}
	var out strings.Builder
	count := 0
	for _, r := range trimmed {
		if count >= maxRunes {
			break
		}
		out.WriteRune(r)
		count++
	}
	return out.String()
}

func isNonPointerVisualAction(kind domain.ActionKind) bool {
	switch kind {
	case domain.ActionText, domain.ActionHotkey, domain.ActionPress, domain.ActionFocusWindow, domain.ActionOpenURL, domain.ActionOpenApp:
		return true
	default:
		return false
	}
}

const maxHotkeyBadgeRunes = 16

func sanitizeActionVisualBadge(proposal domain.ActionProposal) string {
	switch proposal.Action.Kind {
	case domain.ActionClick:
		return "Click"
	case domain.ActionDoubleClick:
		return "Double"
	case domain.ActionRightClick:
		return "Right"
	case domain.ActionDrag:
		return "Drag"
	case domain.ActionScroll:
		return "Scroll"
	case domain.ActionText:
		// Zero-secret invariant: NEVER read proposal.Action.Text.
		return "Typing"
	case domain.ActionFocusWindow:
		return "Focus"
	case domain.ActionOpenURL:
		// Zero-secret invariant: NEVER echo URL query params or tokens in visual badges.
		return "Open URL"
	case domain.ActionOpenApp:
		return "Open App"
	case domain.ActionHotkey, domain.ActionPress:
		fallback := "Hotkey"
		if proposal.Action.Kind == domain.ActionPress {
			fallback = "Key"
		}
		canon := domain.CanonicalizeActionKeys(proposal.Action.Keys, "")
		if len(canon) == 0 {
			return fallback
		}
		valid := make([]string, 0, len(canon))
		for _, tok := range canon {
			if !domain.IsKnownActionKeyToken(tok) {
				return fallback
			}
			valid = append(valid, strings.ToLower(tok))
		}
		full := strings.Join(valid, "+")
		if utf8.RuneCountInString(full) <= maxHotkeyBadgeRunes {
			return full
		}
		// Truncate strictly on token boundary (never mid-word).
		const ellipsis = "+…"
		ellipsisRunes := utf8.RuneCountInString(ellipsis)
		var out strings.Builder
		used := 0
		for i, tok := range valid {
			tokRunes := utf8.RuneCountInString(tok)
			sep := 0
			if i > 0 {
				sep = 1
			}
			if used+sep+tokRunes+ellipsisRunes > maxHotkeyBadgeRunes {
				break
			}
			if i > 0 {
				out.WriteByte('+')
			}
			out.WriteString(tok)
			used += sep + tokRunes
		}
		if out.Len() == 0 {
			return fallback
		}
		out.WriteString(ellipsis)
		return out.String()
	default:
		return ""
	}
}

func (b *SafetyBroker) resolveVisualDisplayID(proposal domain.ActionProposal, targetWin *domain.WindowIdentity, layout domain.CompositionLayout) string {
	lookup := proposal
	if isNonPointerVisualAction(proposal.Action.Kind) &&
		proposal.Action.TargetPoint.X == 0 && proposal.Action.TargetPoint.Y == 0 &&
		targetWin != nil && targetWin.Bounds.Valid() {
		cx := targetWin.Bounds.X + targetWin.Bounds.Width/2
		cy := targetWin.Bounds.Y + targetWin.Bounds.Height/2
		if finiteFloat(cx) && finiteFloat(cy) {
			lookup.Action.TargetPoint = domain.Point{X: cx, Y: cy}
		}
	}
	return sanitizeBadgeString(
		normalizedClickDisplayID(lookup, domain.ObservationSnapshot{Layout: layout}, b.physicalCoords),
		128,
	)
}

func (b *SafetyBroker) recordActionVisualLocked(phase string, epoch uint64, proposal domain.ActionProposal, targetWin *domain.WindowIdentity, layout domain.CompositionLayout, badge string) {
	actionKind := mapVisualActionKind(proposal.Action.Kind)
	if phase != "takeover" && phase != "idle" && actionKind == "" {
		return
	}
	b.actionVisualSeq++
	av := &ipc.ActionVisualFeedback{
		Seq:             b.actionVisualSeq,
		Epoch:           epoch,
		Phase:           phase,
		ActionKind:      actionKind,
		BadgeText:       sanitizeBadgeString(badge, 24),
		UpdatedAtUnixMs: b.nowFn().UTC().UnixMilli(),
	}
	if phase != "takeover" && phase != "idle" {
		av.DisplayID = b.resolveVisualDisplayID(proposal, targetWin, layout)
		switch proposal.Action.Kind {
		case domain.ActionDrag:
			if finiteFloat(proposal.Action.TargetPoint.X) && finiteFloat(proposal.Action.TargetPoint.Y) {
				av.FromX = proposal.Action.TargetPoint.X
				av.FromY = proposal.Action.TargetPoint.Y
			}
			if finiteFloat(proposal.Action.EndPoint.X) && finiteFloat(proposal.Action.EndPoint.Y) {
				av.TargetX = proposal.Action.EndPoint.X
				av.TargetY = proposal.Action.EndPoint.Y
			}
		case domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick, domain.ActionScroll:
			if finiteFloat(proposal.Action.TargetPoint.X) && finiteFloat(proposal.Action.TargetPoint.Y) {
				av.TargetX = proposal.Action.TargetPoint.X
				av.TargetY = proposal.Action.TargetPoint.Y
			}
		case domain.ActionText, domain.ActionHotkey, domain.ActionPress, domain.ActionFocusWindow, domain.ActionOpenURL, domain.ActionOpenApp:
			if proposal.Action.TargetPoint.X == 0 && proposal.Action.TargetPoint.Y == 0 {
				if targetWin != nil && targetWin.Bounds.Valid() {
					cx := targetWin.Bounds.X + targetWin.Bounds.Width/2
					cy := targetWin.Bounds.Y + targetWin.Bounds.Height/2
					if finiteFloat(cx) && finiteFloat(cy) {
						av.TargetX = cx
						av.TargetY = cy
					}
				}
			} else if finiteFloat(proposal.Action.TargetPoint.X) && finiteFloat(proposal.Action.TargetPoint.Y) {
				av.TargetX = proposal.Action.TargetPoint.X
				av.TargetY = proposal.Action.TargetPoint.Y
			}
		}
		if targetWin != nil && targetWin.Bounds.Valid() {
			r := targetWin.Bounds
			av.TargetRect = &r
		}
	}
	b.lastActionVisual = av
}

func (b *SafetyBroker) recordActionVisualDeniedLocked(epoch uint64, proposal domain.ActionProposal, targetWin *domain.WindowIdentity, layout domain.CompositionLayout) {
	if !b.epochs.IsValid(epoch) {
		return
	}
	if b.lastActionVisual != nil && (b.lastActionVisual.Epoch > epoch || b.lastActionVisual.Phase == "takeover") {
		return
	}
	b.recordActionVisualLocked("denied", epoch, proposal, targetWin, layout, "Not approved")
}

// HandleTakeover executes the measurable four-stage stop sequence (T0 -> T1 -> T2 -> T3):
//   - T0 -> T1: lock-free atomic stopping flag + epoch revocation + in-flight context cancel;
//   - T2: exclusive dispatchMu acquired (guaranteed no OS input can be submitted afterwards);
//   - T3: InputLedger releases ONLY app-owned inputs while holding dispatchMu.
func (b *SafetyBroker) HandleTakeover(reason domain.RevocationReason, detail string) StopTiming {
	t0 := b.nowFn()
	b.stopping.Store(true)
	ev := b.epochs.Revoke(reason, detail)
	canceledInflight := b.cancelInflight()
	t1 := b.nowFn()

	// Record human quiet period when physical takeover or Esc interrupt occurs.
	if reason == domain.RevokeHumanTakeover || reason == domain.RevokeEscPause || reason == domain.RevokeEscTerminate {
		b.quiet.RecordPointer()
		b.quiet.RecordKeyboard()
	}

	// Invalidate all pending challenges, repeat-click history, and (on terminate/shutdown) window lock under state lock.
	b.mu.Lock()
	b.recentClicks = nil
	if reason == domain.RevokeEscTerminate || reason == domain.RevokeAppShutdownUpdate {
		b.windowLock = LockedWindowScope{}
	}
	hadActiveWork := canceledInflight || len(b.challenges) > 0 || b.hasActiveActionLocked() ||
		(b.lastActionVisual != nil && (b.lastActionVisual.Phase == "executing" || b.lastActionVisual.Phase == "pending_approval"))
	if hadActiveWork {
		b.recordActionVisualLocked("takeover", ev.NewEpoch, domain.ActionProposal{}, nil, domain.CompositionLayout{}, "You took over")
	}
	clearedChallenges := len(b.challenges) > 0
	for id, ch := range b.challenges {
		b.finishPendingActionWithReasonLocked(ch.actionID, domain.OutcomeRejected, "broker takeover revoked")
		delete(b.challenges, id)
	}
	b.mu.Unlock()
	if clearedChallenges && b.onChallengesEmpty != nil {
		b.onChallengesEmpty()
	}

	// Acquire serial OS execution lock so cleanup NEVER interleaves with any OS dispatch.
	b.dispatchMu.Lock()
	t2 := b.nowFn()
	cleanupErr := b.ledger.ReleaseOwned(ev.NewEpoch, b.executor.ReleaseKey, b.executor.ReleaseButton)
	if cleanupErr != nil {
		b.ledgerDegraded.Store(true)
	} else {
		b.ledgerDegraded.Store(false)
	}
	t3 := b.nowFn()
	b.stopping.Store(false)
	b.dispatchMu.Unlock()

	d1 := t1.Sub(t0)
	d2 := t2.Sub(t0)
	d3 := t3.Sub(t0)

	tc := telemetry.TraceContext{
		SessionID: b.sessionID,
		Epoch:     ev.NewEpoch,
	}
	b.telemetry.RecordStage(tc, "t0_to_t1_ms", d1)
	b.telemetry.RecordStage(tc, "t0_to_t2_ms", d2)
	b.telemetry.RecordStage(tc, "t0_to_t3_ms", d3)

	return StopTiming{
		T0Observed: t0.UTC(),
		T1Revoked:  t1.UTC(),
		T2Stopped:  t2.UTC(),
		T3Cleaned:  t3.UTC(),
		T0ToT1:     d1,
		T0ToT2:     d2,
		T0ToT3:     d3,
		OldEpoch:   ev.OldEpoch,
		NewEpoch:   ev.NewEpoch,
		CleanupErr: cleanupErr,
	}
}

// ProposeVerified is the authoritative IPC ingress entry point. It overwrites caller identity fields
// with the OS/HMAC-verified principal and verifies lease instance generation before proposing.
func (b *SafetyBroker) ProposeVerified(ctx context.Context, caller ipc.VerifiedPrincipal, proposal domain.ActionProposal) (domain.ActionResult, error) {
	if caller.PrincipalID == "" || !validWriterRole(caller.Role) || caller.InstanceGen == 0 {
		return b.rejected(proposal, ErrNoWriteLease.Error()), ErrNoWriteLease
	}
	proposal.PrincipalID = caller.PrincipalID
	proposal.PrincipalRole = caller.Role
	return b.proposeInternal(ctx, proposal, caller.InstanceGen, true)
}

// Propose validates lease ownership, epoch validity, monitor health, quiet period,
// target state, and fail-closed risk policy. High-risk actions pause and deliver an
// immutable ApprovalPrompt solely to ApprovalSink (never leaking ChallengeNonce to callers).
func (b *SafetyBroker) Propose(ctx context.Context, proposal domain.ActionProposal) (domain.ActionResult, error) {
	return b.proposeInternal(ctx, proposal, 0, false)
}

func (b *SafetyBroker) proposeInternal(ctx context.Context, rawProposal domain.ActionProposal, callerInstGen uint64, checkInstGen bool) (domain.ActionResult, error) {
	// Deep-clone on entry so caller mutations can NEVER alter validated/pending actions.
	proposal := cloneProposal(rawProposal)

	// Guard raw key payload bounds BEFORE canonicalizing "+"-joined combos at the trusted broker boundary (Codex P1-9).
	if len(proposal.Action.Keys) > maxActionKeys {
		err := fmt.Errorf("%w: too many keys (%d)", ErrUnsupportedAction, len(proposal.Action.Keys))
		return b.rejected(proposal, err.Error()), err
	}
	for _, rawKey := range proposal.Action.Keys {
		if len(rawKey) > maxInputTokenLen {
			err := fmt.Errorf("%w: oversized key token", ErrUnsupportedAction)
			return b.rejected(proposal, err.Error()), err
		}
	}
	// Capture desktop launcher allowlist verdict BEFORE CanonicalizeActionKeysStrict aliases
	// "super"/"meta" to "cmd" or deduplicates repeated modifiers like ["cmd","command","space"].
	rawDesktopAllowed := isDesktopAllowedAction(proposal.Action)
	if len(proposal.Action.Keys) > 0 {
		canonKeys, err := domain.CanonicalizeActionKeysStrict(proposal.Action.Keys, "")
		if err != nil {
			wrap := fmt.Errorf("%w: %v", ErrUnsupportedAction, err)
			return b.rejected(proposal, wrap.Error()), wrap
		}
		proposal.Action.Keys = canonKeys
	}

	if proposal.Action.Kind != domain.ActionOpenURL && strings.TrimSpace(proposal.Action.App) != "" {
		err := fmt.Errorf("%w: app field is only valid for open_url", ErrUnsupportedAction)
		return b.rejected(proposal, err.Error()), err
	}
	if proposal.Action.DisableBrowserInheritance &&
		(proposal.Action.Kind != domain.ActionOpenURL || strings.TrimSpace(proposal.Action.App) != "") {
		err := fmt.Errorf("%w: disable_browser_inheritance is only valid for open_url with empty app", ErrUnsupportedAction)
		return b.rejected(proposal, err.Error()), err
	}
	if proposal.Action.Kind == domain.ActionOpenURL {
		cleanURL, err := domain.ValidateOpenURLTarget(proposal.Action.Text)
		if err != nil {
			wrap := fmt.Errorf("%w: %v", ErrUnsupportedAction, err)
			return b.rejected(proposal, wrap.Error()), wrap
		}
		proposal.Action.Text = cleanURL
		if strings.TrimSpace(proposal.Action.App) != "" {
			cleanBrowser, err := domain.ValidateOpenURLBrowserTarget(proposal.Action.App, runtime.GOOS)
			if err != nil {
				wrap := fmt.Errorf("%w: %v", ErrUnsupportedAction, err)
				return b.rejected(proposal, wrap.Error()), wrap
			}
			proposal.Action.App = cleanBrowser
		}
	} else if proposal.Action.Kind == domain.ActionOpenApp {
		cleanApp, _, err := domain.ValidateOpenAppTarget(proposal.Action.Text)
		if err != nil {
			wrap := fmt.Errorf("%w: %v", ErrUnsupportedAction, err)
			return b.rejected(proposal, wrap.Error()), wrap
		}
		proposal.Action.Text = cleanApp
	}

	if err := validateActionSyntax(proposal.Action); err != nil {
		return b.rejected(proposal, err.Error()), err
	}
	serverRisk, serverIrrev, err := minimumRisk(proposal.Action)
	if err != nil {
		return b.rejected(proposal, err.Error()), err
	}
	baseRisk := serverRisk
	if proposal.Action.BaseRisk > baseRisk {
		baseRisk = proposal.Action.BaseRisk
	}
	if baseRisk > domain.RiskL3HighRisk {
		baseRisk = domain.RiskL3HighRisk
	}
	irreversible := serverIrrev || proposal.Action.Irreversible

	// Fast pre-flight checks before reserving ActionID or calling external Verifier/Decider.
	if err := b.checkGlobalGates(proposal); err != nil {
		return b.rejected(proposal, err.Error()), err
	}
	// Enforce single-window lock action restrictions across ALL safety modes (incl. full_auto & relaxed_safe).
	if err := isWindowLockAllowedAction(b.WindowLock(), proposal.Action); err != nil {
		return b.rejected(proposal, err.Error()), err
	}
	if proposal.SessionID != b.sessionID {
		return b.rejected(proposal, ErrNoWriteLease.Error()), ErrNoWriteLease
	}
	if proposal.PrincipalID == "" || !validWriterRole(proposal.PrincipalRole) {
		return b.rejected(proposal, ErrNoWriteLease.Error()), ErrNoWriteLease
	}
	if strings.TrimSpace(proposal.ActionID) == "" {
		return b.rejected(proposal, ErrMissingActionID.Error()), ErrMissingActionID
	}

	// Atomically verify lease ownership, policy revision, and reserve ActionID under state lock.
	b.mu.Lock()
	b.pruneExpiredChallengesLocked(b.nowFn())

	if b.writeOwnerID == "" ||
		b.writeOwnerDisconnecting ||
		proposal.PrincipalID != b.writeOwnerID ||
		proposal.PrincipalRole != b.writeOwnerRole ||
		(checkInstGen && b.writeOwnerInstGen != callerInstGen) ||
		(!checkInstGen && b.writeOwnerInstGen != 0) {
		b.mu.Unlock()
		return b.rejected(proposal, ErrNoWriteLease.Error()), ErrNoWriteLease
	}
	policyRev := b.policyRevision.Load()
	if proposal.PolicyRevision != 0 && proposal.PolicyRevision != policyRev {
		b.mu.Unlock()
		return b.rejected(proposal, ErrInvalidApproval.Error()), ErrInvalidApproval
	}
	if _, exists := b.actions[proposal.ActionID]; exists {
		b.mu.Unlock()
		return b.rejected(proposal, ErrDuplicateActionID.Error()), ErrDuplicateActionID
	}
	if b.retryGuard != nil {
		if err := b.retryGuard.CheckRetryAllowed(proposal.ActionID); err != nil {
			b.mu.Unlock()
			return b.rejected(proposal, err.Error()), err
		}
	}
	if !b.ensureActionCapacityLocked() {
		b.mu.Unlock()
		return b.rejected(proposal, ErrActionCapacity.Error()), ErrActionCapacity
	}
	leaseGen := b.leaseGen
	var recInstGen uint64
	if checkInstGen {
		recInstGen = callerInstGen
	}
	b.actions[proposal.ActionID] = actionRecord{
		state:                actionPending,
		outcome:              domain.OutcomeNotStarted,
		epoch:                proposal.Epoch,
		irreversible:         irreversible,
		principalID:          proposal.PrincipalID,
		principalInstanceGen: recInstGen,
		leaseGen:             leaseGen,
		recordedAt:           b.nowFn(),
	}
	b.mu.Unlock()

	failReserved := func(reason string, retErr error) (domain.ActionResult, error) {
		b.mu.Lock()
		b.finishPendingActionWithReasonLocked(proposal.ActionID, domain.OutcomeRejected, reason)
		b.mu.Unlock()
		return b.rejected(proposal, reason), retErr
	}

	// Authoritative ObserveFirstGuard pre-check for RoleMCP (fast-fail before screen capture).
	requireObserveToken := proposal.PrincipalRole == domain.RoleMCP && proposal.Action.Kind != domain.ActionRelease
	if requireObserveToken {
		if err := b.observeTokens.Peek(proposal.ObservationID, proposal.PrincipalID, proposal.PrincipalRole, proposal.SessionID, proposal.Epoch); err != nil {
			return failReserved(err.Error(), err)
		}
	}

	// Perform live observation & risk evaluation WITHOUT holding b.mu or b.dispatchMu.
	obs, err := b.verifyTargetWithOpts(ctx, proposal, nil, false, false, &rawDesktopAllowed)
	if err != nil {
		return failReserved(err.Error(), err)
	}
	if requireObserveToken {
		if err := b.observeTokens.Consume(proposal.ObservationID, proposal.PrincipalID, proposal.PrincipalRole, proposal.SessionID, proposal.Epoch, obs.DisplayRevision, obs.TargetRevision); err != nil {
			return failReserved(err.Error(), err)
		}
	}
	// Stamp broker-authoritative verified target PID BEFORE mintChallenge so the approval digest
	// and OS executor share the exact verified process identity (v0.5.1 Batch 1.2 & Batch 3.2).
	targetWin := resolvedTargetWindow(proposal, obs)
	proposal.Action.TargetPID = targetWin.PID

	// Zero-TOCTOU foreground browser inheritance (1 A): when open_url omits App, inheritance is
	// not explicitly disabled, and single-window lock is inactive, inherit the broker-verified
	// foreground browser BEFORE floor classification and approval digest minting so both the
	// approval UI and executor bind the exact same browser.
	inheritedForegroundBrowser := false
	if proposal.Action.Kind == domain.ActionOpenURL &&
		strings.TrimSpace(proposal.Action.App) == "" &&
		!proposal.Action.DisableBrowserInheritance {
		if !b.WindowLock().Enabled {
			if fgBrowser, ok := domain.CanonicalBrowserForWindow(targetWin, runtime.GOOS); ok {
				proposal.Action.App = fgBrowser
				inheritedForegroundBrowser = true
			}
		}
	}

	// Semantic anti-replay: reject blind full-string retries after an interrupted ActionText until a
	// newer TargetRevision or fresh post-interruption observation arrives.
	if proposal.Action.Kind == domain.ActionText && b.retryGuard != nil {
		if err := b.retryGuard.CheckTextRetryAllowed(targetWin.WindowID, proposal.Action.Text, proposal.Epoch, obs.TargetRevision, obs.ObservationID, obs.CapturedAt); err != nil {
			return failReserved(err.Error(), err)
		}
	}

	// Resolve explicit coordinate-less ActionScroll ONCE into a concrete verified TargetPoint
	// before approval summary, approval digest, patch verification, and OS execution (Codex P0-2).
	if proposal.Action.Kind == domain.ActionScroll && proposal.Action.CoordinateLess {
		if !targetWin.Bounds.Valid() {
			return failReserved("coordinate-less scroll requires valid active window bounds", ErrTargetVerification)
		}
		proposal.Action.TargetPoint = domain.Point{
			X: targetWin.Bounds.X + targetWin.Bounds.Width/2,
			Y: targetWin.Bounds.Y + targetWin.Bounds.Height/2,
		}
		proposal.Action.CoordinateLess = false
	}

	riskEval := decision.EvaluateRiskFailClosed(
		ctx,
		b.decider,
		&obs,
		baseRisk,
		decision.Question{
			Name:         "risk",
			Kind:         decision.KindPredicate,
			Instructions: "Does this desktop action involve sensitive credentials, payment, deletion, or unexpected UI state?",
		},
		0.70,
		0.60,
	)

	// Conservative policy: irreversible L3 actions are handed back to the human user directly.
	if b.conservativeMode.Load() && irreversible && riskEval.EffectiveRisk >= domain.RiskL3HighRisk {
		return failReserved(ErrHumanManualRequired.Error(), ErrHumanManualRequired)
	}

	// Capture owned deep-copied baseline RGBA patch at proposal time for pointer actions (Pi Shard 1 P1-1 & P2-1).
	// Uses explicit PatchSampler when provided, or decodes obs.EncodedJPEG from the single authoritative
	// verifier observation so production dive-broker runs true single-capture identity + patch drift verification!
	var beforeFrame *image.RGBA
	if isPointerPatchAction(proposal.Action.Kind) {
		if b.patchSampler != nil {
			frame, pErr := b.patchSampler(ctx, proposal)
			if pErr != nil || frame == nil {
				if pErr == nil {
					pErr = fmt.Errorf("%w: baseline patch frame unavailable", ErrTargetVerification)
				}
				return failReserved(pErr.Error(), fmt.Errorf("%w: %v", ErrTargetVerification, pErr))
			}
			beforeFrame = cloneRGBA(frame)
		} else if len(obs.EncodedJPEG) > 0 {
			beforeFrame = decodePatchJPEG(obs.EncodedJPEG)
		}
	}

	// Phase 3 (v0.3.2): Deterministic 8-language/foreground/web-taint hard-floor enforcement (non-bypassable).
	if b.webTaint != nil {
		b.webTaint.ObserveWindow(obs.ActiveWindow)
	}
	tier := ApprovalTierStandard
	if b.approvalPolicy != nil {
		tier = b.approvalPolicy.Tier()
	}
	floorVerdict := ClassifyActionFloor(proposal.Action, targetWin, tier, b.webTaint != nil && b.webTaint.IsTainted())
	if floorVerdict.EffectiveRisk > riskEval.EffectiveRisk {
		riskEval.EffectiveRisk = floorVerdict.EffectiveRisk
		riskEval.Reason = floorVerdict.Reason
	}

	needsApproval := floorVerdict.HardFloor || floorVerdict.RequireApproval ||
		(tier != ApprovalTierFullAuto && (riskEval.EffectiveRisk >= domain.RiskL3HighRisk ||
			(b.conservativeMode.Load() && riskEval.EffectiveRisk >= domain.RiskL2Interactive)))

	if needsApproval {
		if b.approvalSink == nil {
			return failReserved(ErrApprovalSinkMissing.Error(), ErrApprovalSinkMissing)
		}
		if err := b.checkGlobalGates(proposal); err != nil {
			return failReserved(err.Error(), err)
		}

		target := approvalTarget{
			Window:                     targetWin,
			DisplayRevision:            obs.DisplayRevision,
			TargetRevision:             obs.TargetRevision,
			RegionDigest:               obs.TargetRegionDigest,
			BeforeFrame:                beforeFrame,
			Layout:                     cloneLayout(obs.Layout),
			DesktopActionAllowed:       &rawDesktopAllowed,
			InheritedForegroundBrowser: inheritedForegroundBrowser,
		}
		prompt, err := b.mintChallenge(proposal, target, obs.Layout, policyRev, leaseGen, riskEval.EffectiveRisk, floorVerdict.NeedsHand, irreversible)
		if err != nil {
			return failReserved(err.Error(), err)
		}
		// Deliver full challenge (including ChallengeNonce) ONLY to the isolated approval sink.
		b.approvalSink(prompt)

		// Proposer receives ChallengeID only — NEVER ChallengeNonce or mutable challenge pointers.
		return domain.ActionResult{
			ActionID:         proposal.ActionID,
			Epoch:            proposal.Epoch,
			Outcome:          domain.OutcomeNotStarted,
			ApprovalRequired: true,
			ChallengeID:      prompt.ChallengeID,
			Reason:           riskEval.Reason,
		}, nil
	}

	directTarget := approvalTarget{
		Window:                     targetWin,
		DisplayRevision:            obs.DisplayRevision,
		TargetRevision:             obs.TargetRevision,
		RegionDigest:               obs.TargetRegionDigest,
		BeforeFrame:                beforeFrame,
		Layout:                     cloneLayout(obs.Layout),
		DesktopActionAllowed:       &rawDesktopAllowed,
		InheritedForegroundBrowser: inheritedForegroundBrowser,
	}
	res, err := b.dispatch(ctx, proposal, &directTarget, policyRev, leaseGen, irreversible, false, false, time.Time{})
	var esc *repeatClickEscalationError
	if errors.As(err, &esc) {
		return b.escalateRepeatClickChallenge(ctx, proposal, esc.obs, beforeFrame, policyRev, leaseGen, irreversible, failReserved)
	}
	return res, err
}

func (b *SafetyBroker) escalateRepeatClickChallenge(
	ctx context.Context,
	proposal domain.ActionProposal,
	escObs domain.ObservationSnapshot,
	beforeFrame *image.RGBA,
	policyRev, leaseGen uint64,
	irreversible bool,
	failReserved func(string, error) (domain.ActionResult, error),
) (domain.ActionResult, error) {
	if b.approvalSink == nil {
		return failReserved(ErrApprovalSinkMissing.Error(), ErrApprovalSinkMissing)
	}
	if err := b.checkGlobalGates(proposal); err != nil {
		return failReserved(err.Error(), err)
	}
	escWin := resolvedTargetWindow(proposal, escObs)
	escFrame := beforeFrame
	if isPointerPatchAction(proposal.Action.Kind) {
		if b.patchSampler != nil {
			frame, pErr := b.patchSampler(ctx, proposal)
			if pErr != nil || frame == nil {
				if pErr == nil {
					pErr = fmt.Errorf("%w: escalation baseline patch frame unavailable", ErrTargetVerification)
				}
				return failReserved(pErr.Error(), fmt.Errorf("%w: %v", ErrTargetVerification, pErr))
			}
			escFrame = cloneRGBA(frame)
		} else if len(escObs.EncodedJPEG) > 0 {
			escFrame = decodePatchJPEG(escObs.EncodedJPEG)
		}
	}
	escTarget := approvalTarget{
		Window:          escWin,
		DisplayRevision: escObs.DisplayRevision,
		TargetRevision:  escObs.TargetRevision,
		RegionDigest:    escObs.TargetRegionDigest,
		BeforeFrame:     escFrame,
		Layout:          cloneLayout(escObs.Layout),
	}
	prompt, err := b.mintChallenge(proposal, escTarget, escObs.Layout, policyRev, leaseGen, domain.RiskL3HighRisk, true, irreversible)
	if err != nil {
		return failReserved(err.Error(), err)
	}
	b.approvalSink(prompt)
	return domain.ActionResult{
		ActionID:         proposal.ActionID,
		Epoch:            proposal.Epoch,
		Outcome:          domain.OutcomeNotStarted,
		ApprovalRequired: true,
		ChallengeID:      prompt.ChallengeID,
		Reason:           repeatClickEscalateReason,
	}, nil
}

// SubmitApproval processes an approval response strictly from an IPC-verified RoleApproval process,
// re-verifies full action digest, deadline, quiet period, policy revision, lease, and live target
// instance identity after approval, and consumes the challenge at most once.
//
// Note on quiet period vs approval window clicks: the OS takeover watcher MUST exclude pointer/click
// events targeting the approval window itself so clicking "Approve Action" does not trip QuietPeriod.
// Any physical user input on target desktop windows during review WILL trip QuietPeriod and reject.
func (b *SafetyBroker) SubmitApproval(ctx context.Context, approver ipc.VerifiedPrincipal, sub ApprovalSubmission) (domain.ActionResult, error) {
	if approver.PrincipalID == "" || approver.Role != domain.RoleApproval {
		return domain.ActionResult{Outcome: domain.OutcomeRejected, Reason: ErrApprovalRoleRequired.Error()}, ErrApprovalRoleRequired
	}
	if b.draining.Load() {
		return domain.ActionResult{Outcome: domain.OutcomeRejected, Reason: ErrBrokerDraining.Error()}, ErrBrokerDraining
	}
	if b.stopping.Load() || !b.monitorHealthy.Load() {
		return domain.ActionResult{Outcome: domain.OutcomeRejected, Reason: ErrMonitorUnhealthy.Error()}, ErrMonitorUnhealthy
	}

	b.mu.Lock()
	ch, ok := b.challenges[sub.ChallengeID]
	if !ok || ch.consumed || len(sub.ChallengeNonce) != len(ch.challengeNonce) ||
		subtle.ConstantTimeCompare([]byte(sub.ChallengeNonce), []byte(ch.challengeNonce)) != 1 {
		b.mu.Unlock()
		return domain.ActionResult{Outcome: domain.OutcomeRejected, Reason: ErrInvalidApproval.Error()}, ErrInvalidApproval
	}
	// Consume single-use challenge immediately regardless of outcome to prevent replay.
	ch.consumed = true
	delete(b.challenges, sub.ChallengeID)
	emptyNow := len(b.challenges) == 0

	rec, hasRec := b.actions[ch.actionID]
	if !hasRec || rec.state != actionPending || rec.challengeID != ch.challengeID {
		b.mu.Unlock()
		if emptyNow && b.onChallengesEmpty != nil {
			b.onChallengesEmpty()
		}
		return b.rejected(ch.proposal, ErrInvalidApproval.Error()), ErrInvalidApproval
	}
	b.mu.Unlock()
	if emptyNow && b.onChallengesEmpty != nil {
		b.onChallengesEmpty()
	}

	failApproved := func(reason string, retErr error) (domain.ActionResult, error) {
		b.mu.Lock()
		b.finishPendingActionWithReasonLocked(ch.actionID, domain.OutcomeRejected, reason)
		b.recordActionVisualDeniedLocked(ch.epoch, ch.proposal, &ch.target.Window, ch.target.Layout)
		b.mu.Unlock()
		return b.rejected(ch.proposal, reason), retErr
	}

	// Recompute and verify full binding digest over immutable stored proposal and target.
	recomputedDigest, err := computeApprovalDigest(ch.sessionID, ch.epoch, ch.principalID, ch.principalRole, ch.actionID, ch.proposal.ObservationID, ch.policyRevision, ch.target, ch.proposal.Action)
	if err != nil || subtle.ConstantTimeCompare([]byte(recomputedDigest), []byte(ch.actionDigest)) != 1 {
		return failApproved("approval digest mismatch", ErrInvalidApproval)
	}

	now := b.nowFn()
	if now.After(ch.expiresAt) || !b.epochs.IsValid(ch.epoch) || sub.Epoch != ch.epoch {
		return failApproved(ErrInvalidApproval.Error(), ErrInvalidApproval)
	}
	if ch.policyRevision != b.policyRevision.Load() {
		return failApproved("policy revision changed during approval", ErrInvalidApproval)
	}

	reqMode := strings.ToLower(strings.TrimSpace(sub.SetSafetyMode))
	activePolicyRev := ch.policyRevision
	origin := sub.Origin
	if origin == "" {
		origin = OriginPhysicalPointer
	}
	b.mu.Lock()
	onModeChange := b.onSafetyModeChange
	b.mu.Unlock()

	if reqMode == "read_only" {
		var modeErr error
		if onModeChange != nil {
			modeErr = onModeChange("read_only")
		}
		b.SetReadOnlyLocked(true)
		b.mu.Lock()
		b.writeOwnerID = ""
		b.writeOwnerRole = ""
		b.writeOwnerInstGen = 0
		b.writeOwnerDisconnecting = false
		b.leaseGen++
		b.mu.Unlock()
		if modeErr != nil {
			return failApproved(fmt.Sprintf("switched to read-only mode (persist failed: %v)", modeErr), modeErr)
		}
		return failApproved("switched to read-only mode in approval window", nil)
	}
	if !sub.Approved && reqMode == "" {
		return failApproved("rejected by user in approval window", nil)
	}
	// Pi P1-1: Enforce needsHand voice-approval ban authoritatively inside SafetyBroker
	// BEFORE applying any tier change or dispatching.
	if err := ValidateApprovalOrigin(ActionFloorVerdict{NeedsHand: ch.needsHand}, origin); err != nil {
		return failApproved(err.Error(), err)
	}
	if err := b.checkGlobalGates(ch.proposal); err != nil {
		return failApproved(err.Error(), err)
	}

	// Confirm the original proposer still holds the exact same write lease generation.
	b.mu.Lock()
	leaseValid := b.writeOwnerID == ch.principalID &&
		b.writeOwnerRole == ch.principalRole &&
		b.leaseGen == ch.leaseGen
	b.mu.Unlock()
	if !leaseValid {
		return failApproved(ErrNoWriteLease.Error(), ErrNoWriteLease)
	}

	switch reqMode {
	case "":
		// Keep active tier and ch.policyRevision unchanged.
	case "full_auto", "relaxed_safe", "standard":
		var nextTier ApprovalTier
		switch reqMode {
		case "full_auto":
			nextTier = ApprovalTierFullAuto
		case "relaxed_safe":
			nextTier = ApprovalTierRelaxedSafe
		case "standard":
			nextTier = ApprovalTierStandard
		}
		if b.draining.Load() {
			return failApproved(ErrBrokerDraining.Error(), ErrBrokerDraining)
		}
		if onModeChange != nil {
			if mErr := onModeChange(reqMode); mErr != nil {
				return failApproved("failed to persist safety mode change", mErr)
			}
		}
		if err := b.SetApprovalTier(nextTier); err != nil {
			return failApproved(err.Error(), err)
		}
		activePolicyRev = b.policyRevision.Load()
		if !sub.Approved {
			return failApproved("rejected by user in approval window", nil)
		}
	default:
		return failApproved(ErrInvalidApprovalTier.Error(), ErrInvalidApprovalTier)
	}

	// Pre-dispatch re-verification happens INSIDE dispatchMu right before OS Execute (Pi P0-1)
	// with strict post-approval observation freshness bound to approvedAt from b.nowFn() (Codex P1-4).
	l3HumanApproved := ch.effectiveRisk >= domain.RiskL3HighRisk && origin == OriginPhysicalPointer
	res, err := b.dispatch(ctx, ch.proposal, &ch.target, activePolicyRev, ch.leaseGen, ch.irreversible, true, l3HumanApproved, now)
	var esc *repeatClickEscalationError
	if errors.As(err, &esc) {
		return b.escalateRepeatClickChallenge(ctx, ch.proposal, esc.obs, ch.target.BeforeFrame, activePolicyRev, ch.leaseGen, ch.irreversible, failApproved)
	}
	return res, err
}

func (b *SafetyBroker) checkGlobalGates(proposal domain.ActionProposal) error {
	if b.draining.Load() {
		return ErrBrokerDraining
	}
	if b.readOnlyLocked.Load() {
		return ErrNoWriteLease
	}
	if b.stopping.Load() {
		return ErrStaleEpoch
	}
	if !b.monitorHealthy.Load() {
		return ErrMonitorUnhealthy
	}
	if !b.epochs.IsValid(proposal.Epoch) {
		return ErrStaleEpoch
	}
	if !proposal.Deadline.IsZero() && !b.nowFn().Before(proposal.Deadline) {
		return ErrDeadlineExpired
	}
	if active, _ := b.quiet.Active(); active {
		return ErrQuietPeriodActive
	}
	return nil
}

func (b *SafetyBroker) verifyTarget(ctx context.Context, proposal domain.ActionProposal, expected *approvalTarget) (domain.ObservationSnapshot, error) {
	return b.verifyTargetWithOpts(ctx, proposal, expected, false, false, nil)
}

func (b *SafetyBroker) verifyTargetWithOpts(
	ctx context.Context,
	proposal domain.ActionProposal,
	expected *approvalTarget,
	fromApproval bool,
	deferPixelDigestToPatch bool,
	desktopAllowedOverride *bool,
) (domain.ObservationSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return domain.ObservationSnapshot{}, fmt.Errorf("%w: %v", ErrTargetVerification, err)
	}
	if err := isWindowLockAllowedAction(b.WindowLock(), proposal.Action); err != nil {
		return domain.ObservationSnapshot{}, err
	}
	obs, err := b.verifier(ctx, proposal)
	if err != nil {
		return domain.ObservationSnapshot{}, fmt.Errorf("%w: %v", ErrTargetVerification, err)
	}
	if obs.SessionID != b.sessionID || obs.Epoch != proposal.Epoch {
		return domain.ObservationSnapshot{}, fmt.Errorf("%w: observation session/epoch mismatch", ErrTargetVerification)
	}
	if strings.TrimSpace(obs.ObservationID) == "" {
		return domain.ObservationSnapshot{}, fmt.Errorf("%w: missing observation ID", ErrTargetVerification)
	}
	if obs.CapturedAt.IsZero() {
		return domain.ObservationSnapshot{}, fmt.Errorf("%w: missing observation capture timestamp", ErrTargetVerification)
	}
	age := b.nowFn().Sub(obs.CapturedAt)
	if age > b.maxObservationAge || age < -b.maxObservationAge {
		return domain.ObservationSnapshot{}, fmt.Errorf("%w: stale observation snapshot (%v)", ErrTargetVerification, age)
	}
	if obs.SelfPolluted {
		return domain.ObservationSnapshot{}, fmt.Errorf("%w: capture self-polluted by own overlay", ErrTargetVerification)
	}
	fullAuto := b.ApprovalTier() == ApprovalTierFullAuto
	if isLockscreenWindow(obs.ActiveWindow) {
		return domain.ObservationSnapshot{}, fmt.Errorf("%w: active target is OS lockscreen", ErrTargetVerification)
	}
	if !fullAuto {
		if obs.ActiveWindow.IsSecureInput || obs.ActiveWindow.SensitiveApp {
			return domain.ObservationSnapshot{}, fmt.Errorf("%w: active target is secure input or sensitive app", ErrTargetVerification)
		}
		if obs.TopModalWindow != nil && obs.TopModalWindow.IsModal {
			return domain.ObservationSnapshot{}, fmt.Errorf("%w: unexpected modal window occluding target", ErrTargetVerification)
		}
	}
	if proposal.Action.Kind == domain.ActionFocusWindow {
		// Dedicated ActionFocusWindow verification branch (v0.5.1 Batch 3.2):
		// validates exact target WindowID + PID + ProcessStartUnixNano + non-sensitive + non-elevated
		// without requiring the target window to ALREADY be foreground.
		targetWin := resolvedTargetWindow(proposal, obs)
		if targetWin.WindowID == "" || targetWin.PID <= 0 || targetWin.ProcessStartUnixNano <= 0 {
			return domain.ObservationSnapshot{}, fmt.Errorf("%w: incomplete focus target window identity", ErrTargetVerification)
		}
		if isLockscreenWindow(targetWin) {
			return domain.ObservationSnapshot{}, fmt.Errorf("%w: focus target is OS lockscreen", ErrTargetVerification)
		}
		if !fullAuto && (targetWin.IsSecureInput || targetWin.SensitiveApp) {
			return domain.ObservationSnapshot{}, fmt.Errorf("%w: focus target is secure input or sensitive app", ErrTargetVerification)
		}
		if targetWin.Integrity == domain.IntegrityUnknown || targetWin.Integrity >= domain.IntegrityHigh {
			return domain.ObservationSnapshot{}, fmt.Errorf("%w: unknown or elevated UIPI focus target cannot be driven", ErrTargetVerification)
		}
		if targetWin.WindowID != proposal.Action.TargetWindowID {
			return domain.ObservationSnapshot{}, fmt.Errorf("%w: focus target window does not match requested target window", ErrTargetVerification)
		}
		if err := isWindowLockTargetAllowed(b.WindowLock(), proposal.Action, obs); err != nil {
			return domain.ObservationSnapshot{}, err
		}
		if proposal.DisplayRevision != 0 && obs.DisplayRevision != proposal.DisplayRevision {
			return domain.ObservationSnapshot{}, fmt.Errorf("%w: display topology revision changed", ErrTargetVerification)
		}
		if proposal.TargetRevision != 0 && obs.TargetRevision != proposal.TargetRevision {
			return domain.ObservationSnapshot{}, fmt.Errorf("%w: target window revision changed", ErrTargetVerification)
		}
		if expected != nil {
			if !expected.Window.SameInstance(targetWin) {
				return domain.ObservationSnapshot{}, fmt.Errorf("%w: focus target window instance changed before dispatch", ErrTargetVerification)
			}
			if obs.DisplayRevision != expected.DisplayRevision {
				return domain.ObservationSnapshot{}, fmt.Errorf("%w: target display/revision drifted before dispatch", ErrTargetVerification)
			}
			if fromApproval {
				if obs.TargetRevision < expected.TargetRevision {
					return domain.ObservationSnapshot{}, fmt.Errorf("%w: target display/revision drifted before dispatch", ErrTargetVerification)
				}
				if expected.Window.Bounds.Valid() && targetWin.Bounds != expected.Window.Bounds {
					return domain.ObservationSnapshot{}, fmt.Errorf("%w: focus target window bounds changed before dispatch", ErrTargetVerification)
				}
			} else if obs.TargetRevision != expected.TargetRevision {
				return domain.ObservationSnapshot{}, fmt.Errorf("%w: target display/revision drifted before dispatch", ErrTargetVerification)
			}
		}
		return obs, nil
	}
	if obs.ActiveWindow.WindowID == "" || obs.ActiveWindow.PID <= 0 || obs.ActiveWindow.ProcessStartUnixNano <= 0 {
		if isDesktopPseudoWindow(obs.ActiveWindow) {
			// Explicit minimal-privilege rule for macOS Stage Manager / empty-desktop pseudo-target:
			// permit ONLY non-pointer desktop-launching actions when lockscreen, secure input,
			// sensitive app, occluding modal (even in full_auto), and single-window lock are all clear.
			if isLockscreenWindow(obs.ActiveWindow) ||
				obs.ActiveWindow.IsSecureInput ||
				obs.ActiveWindow.SensitiveApp ||
				obs.TopModalWindow != nil {
				return domain.ObservationSnapshot{}, fmt.Errorf("%w: desktop target blocked by security or modal state", ErrTargetVerification)
			}
			if b.WindowLock().Enabled {
				return domain.ObservationSnapshot{}, fmt.Errorf("%w: active window drifted outside locked scope", ErrWindowLockFocusDrifted)
			}
			desktopOK := isDesktopAllowedAction(proposal.Action)
			if desktopAllowedOverride != nil {
				desktopOK = *desktopAllowedOverride
			} else if expected != nil && expected.DesktopActionAllowed != nil {
				desktopOK = *expected.DesktopActionAllowed
			}
			if !desktopOK {
				return domain.ObservationSnapshot{}, fmt.Errorf("%w: action %q is not permitted on desktop target", ErrTargetVerification, proposal.Action.Kind)
			}
			if proposal.Action.TargetWindowID != "" && proposal.Action.TargetWindowID != "desktop" {
				return domain.ObservationSnapshot{}, fmt.Errorf("%w: active window does not match requested target window", ErrTargetVerification)
			}
			if proposal.DisplayRevision != 0 && obs.DisplayRevision != proposal.DisplayRevision {
				return domain.ObservationSnapshot{}, fmt.Errorf("%w: display topology revision changed", ErrTargetVerification)
			}
			if proposal.TargetRevision != 0 && obs.TargetRevision != proposal.TargetRevision {
				return domain.ObservationSnapshot{}, fmt.Errorf("%w: target window revision changed", ErrTargetVerification)
			}
			if d := strings.TrimSpace(proposal.Action.DisplayID); d != "" && len(obs.Layout.Tiles) > 0 {
				if err := obs.Layout.Validate(); err != nil {
					return domain.ObservationSnapshot{}, fmt.Errorf("%w: invalid composition layout: %v", ErrTargetVerification, err)
				}
				foundDisplay := false
				for _, tile := range obs.Layout.Tiles {
					if tile.DisplayID == d {
						foundDisplay = true
						break
					}
				}
				if !foundDisplay {
					return domain.ObservationSnapshot{}, fmt.Errorf("%w: display %q not in authorized layout", ErrTargetVerification, d)
				}
			}
			if expected != nil {
				if !isDesktopPseudoWindow(expected.Window) {
					return domain.ObservationSnapshot{}, fmt.Errorf("%w: target window instance changed before dispatch", ErrTargetVerification)
				}
				if obs.DisplayRevision != expected.DisplayRevision {
					return domain.ObservationSnapshot{}, fmt.Errorf("%w: target display/revision drifted before dispatch", ErrTargetVerification)
				}
				if fromApproval {
					if obs.TargetRevision < expected.TargetRevision {
						return domain.ObservationSnapshot{}, fmt.Errorf("%w: target display/revision drifted before dispatch", ErrTargetVerification)
					}
				} else if obs.TargetRevision != expected.TargetRevision {
					return domain.ObservationSnapshot{}, fmt.Errorf("%w: target display/revision drifted before dispatch", ErrTargetVerification)
				}
				if !deferPixelDigestToPatch && obs.TargetRegionDigest != expected.RegionDigest {
					return domain.ObservationSnapshot{}, fmt.Errorf("%w: target display/revision/visual digest drifted before dispatch", ErrTargetVerification)
				}
			}
			return obs, nil
		}
		return domain.ObservationSnapshot{}, fmt.Errorf("%w: incomplete active window identity", ErrTargetVerification)
	}
	if obs.ActiveWindow.Integrity == domain.IntegrityUnknown || obs.ActiveWindow.Integrity >= domain.IntegrityHigh {
		return domain.ObservationSnapshot{}, fmt.Errorf("%w: unknown or elevated UIPI window cannot be driven", ErrTargetVerification)
	}
	if err := isWindowLockTargetAllowed(b.WindowLock(), proposal.Action, obs); err != nil {
		return domain.ObservationSnapshot{}, err
	}
	if proposal.Action.TargetWindowID != "" && obs.ActiveWindow.WindowID != proposal.Action.TargetWindowID {
		return domain.ObservationSnapshot{}, fmt.Errorf("%w: active window does not match requested target window", ErrTargetVerification)
	}
	if proposal.DisplayRevision != 0 && obs.DisplayRevision != proposal.DisplayRevision {
		return domain.ObservationSnapshot{}, fmt.Errorf("%w: display topology revision changed", ErrTargetVerification)
	}
	if proposal.TargetRevision != 0 && obs.TargetRevision != proposal.TargetRevision {
		return domain.ObservationSnapshot{}, fmt.Errorf("%w: target window revision changed", ErrTargetVerification)
	}
	if d := strings.TrimSpace(proposal.Action.DisplayID); d != "" && len(obs.Layout.Tiles) > 0 {
		if err := obs.Layout.Validate(); err != nil {
			return domain.ObservationSnapshot{}, fmt.Errorf("%w: invalid composition layout: %v", ErrTargetVerification, err)
		}
		foundDisplay := false
		for _, tile := range obs.Layout.Tiles {
			if tile.DisplayID == d {
				foundDisplay = true
				if proposal.Action.TileRect.Valid() && tile.TileRect != proposal.Action.TileRect {
					return domain.ObservationSnapshot{}, fmt.Errorf("%w: action tile rect does not match layout", ErrTargetVerification)
				}
				if isDisplayBoundPointerAction(proposal.Action) && !tile.ContainsDesktopPoint(proposal.Action.TargetPoint, b.physicalCoords) {
					return domain.ObservationSnapshot{}, fmt.Errorf("%w: target point outside declared display %q bounds", ErrTargetVerification, d)
				}
				break
			}
		}
		if !foundDisplay {
			return domain.ObservationSnapshot{}, fmt.Errorf("%w: display %q not in authorized layout", ErrTargetVerification, d)
		}
	}
	// Bind pointer target coordinates strictly inside verified ActiveWindow bounds (when populated)
	// including ActionScroll so neither clicks nor scroll wheels can spill onto background windows (Pi P0-1 & P1-2).
	if obs.ActiveWindow.Bounds.Valid() {
		switch proposal.Action.Kind {
		case domain.ActionMove, domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick, domain.ActionDrag, domain.ActionScroll:
			if expected == nil && proposal.Action.Kind == domain.ActionScroll && proposal.Action.CoordinateLess {
				// Validated and resolved immediately in Propose to obs.ActiveWindow.Bounds center.
			} else if !obs.ActiveWindow.Bounds.Contains(proposal.Action.TargetPoint) {
				return domain.ObservationSnapshot{}, fmt.Errorf("%w: target point outside verified active window bounds", ErrTargetVerification)
			}
			if proposal.Action.Kind == domain.ActionDrag && !obs.ActiveWindow.Bounds.Contains(proposal.Action.EndPoint) {
				return domain.ObservationSnapshot{}, fmt.Errorf("%w: drag end point outside verified active window bounds", ErrTargetVerification)
			}
		}
	} else if expected == nil && proposal.Action.Kind == domain.ActionScroll && proposal.Action.CoordinateLess {
		return domain.ObservationSnapshot{}, fmt.Errorf("%w: coordinate-less scroll requires valid active window bounds", ErrTargetVerification)
	}
	if expected != nil {
		if !expected.Window.SameInstance(obs.ActiveWindow) {
			return domain.ObservationSnapshot{}, fmt.Errorf("%w: target window instance changed before dispatch", ErrTargetVerification)
		}
		if obs.DisplayRevision != expected.DisplayRevision {
			return domain.ObservationSnapshot{}, fmt.Errorf("%w: target display/revision/visual digest drifted before dispatch", ErrTargetVerification)
		}
		if fromApproval {
			if obs.TargetRevision < expected.TargetRevision {
				return domain.ObservationSnapshot{}, fmt.Errorf("%w: target display/revision/visual digest drifted before dispatch", ErrTargetVerification)
			}
			if expected.Window.Bounds.Valid() && obs.ActiveWindow.Bounds != expected.Window.Bounds {
				return domain.ObservationSnapshot{}, fmt.Errorf("%w: target window bounds changed before dispatch", ErrTargetVerification)
			}
		} else if obs.TargetRevision != expected.TargetRevision {
			return domain.ObservationSnapshot{}, fmt.Errorf("%w: target display/revision/visual digest drifted before dispatch", ErrTargetVerification)
		}
		if !deferPixelDigestToPatch && obs.TargetRegionDigest != expected.RegionDigest {
			return domain.ObservationSnapshot{}, fmt.Errorf("%w: target display/revision/visual digest drifted before dispatch", ErrTargetVerification)
		}
	}
	return obs, nil
}

// HasPendingChallenge reports whether an unconsumed, non-expired pending challenge exists
// matching challengeID and epoch.
func (b *SafetyBroker) HasPendingChallenge(challengeID string, epoch uint64) bool {
	if strings.TrimSpace(challengeID) == "" || epoch == 0 {
		return false
	}
	now := b.nowFn()
	b.mu.Lock()
	defer b.mu.Unlock()
	ch, ok := b.challenges[challengeID]
	if !ok || ch.consumed || ch.epoch != epoch || now.After(ch.expiresAt) {
		return false
	}
	return true
}

// FailPendingChallenges immediately rejects all pending approval challenges (e.g., when the isolated
// RoleApproval IPC channel drops) so pending actions fail closed without waiting for TTL expiry.
func (b *SafetyBroker) FailPendingChallenges(reason string) int {
	b.mu.Lock()
	count := len(b.challenges)
	for id, ch := range b.challenges {
		b.finishPendingActionWithReasonLocked(ch.actionID, domain.OutcomeRejected, reason)
		b.recordActionVisualDeniedLocked(ch.epoch, ch.proposal, &ch.target.Window, ch.target.Layout)
		delete(b.challenges, id)
	}
	b.mu.Unlock()
	if count > 0 {
		if b.onChallengesEmpty != nil {
			b.onChallengesEmpty()
		}
		b.telemetry.Log(telemetry.TraceContext{SessionID: b.sessionID, Epoch: b.epochs.Current()}, "approval_challenges_failed_closed", map[string]string{
			"reason": reason,
			"count":  fmt.Sprintf("%d", count),
		})
	}
	return count
}

func (b *SafetyBroker) dispatch(ctx context.Context, proposal domain.ActionProposal, expected *approvalTarget, policyRev, leaseGen uint64, irreversible bool, fromApproval bool, l3HumanApproved bool, approvedAt time.Time) (domain.ActionResult, error) {
	b.dispatchMu.Lock()
	defer b.dispatchMu.Unlock()

	var visualTargetWin *domain.WindowIdentity
	var visualLayout domain.CompositionLayout
	if expected != nil {
		tw := expected.Window
		visualTargetWin = &tw
		visualLayout = expected.Layout
	}
	denyVisualIfPendingLocked := func() {
		if fromApproval || (b.lastActionVisual != nil && b.lastActionVisual.Epoch == proposal.Epoch &&
			(b.lastActionVisual.Phase == "pending_approval" || b.lastActionVisual.Phase == "executing")) {
			b.recordActionVisualDeniedLocked(proposal.Epoch, proposal, visualTargetWin, visualLayout)
		}
	}
	denyVisualIfPending := func() {
		b.mu.Lock()
		denyVisualIfPendingLocked()
		b.mu.Unlock()
	}

	// Keep inflightCancel continuously owned from pre-dispatch verification all the way through
	// executor.Execute (zero unprotected gap for CancelAction; Pi Shard A P1-4, Codex Shard A P1-3).
	var activeVerifyCancel context.CancelFunc
	releaseVerifyCancel := func() {
		if activeVerifyCancel != nil {
			b.clearInflightCancel()
			activeVerifyCancel()
			activeVerifyCancel = nil
		}
	}
	failDispatch := func(reason string, retErr error) (domain.ActionResult, error) {
		releaseVerifyCancel()
		b.mu.Lock()
		b.finishPendingActionWithReasonLocked(proposal.ActionID, domain.OutcomeRejected, reason)
		denyVisualIfPendingLocked()
		b.mu.Unlock()
		return b.rejected(proposal, reason), retErr
	}

	// Unified pre-dispatch checks inside serial OS execution boundary.
	if err := b.checkGlobalGates(proposal); err != nil {
		return failDispatch(err.Error(), err)
	}
	if err := isWindowLockAllowedAction(b.WindowLock(), proposal.Action); err != nil {
		return failDispatch(err.Error(), err)
	}
	if err := ctx.Err(); err != nil {
		return failDispatch("context cancelled", err)
	}
	if policyRev != b.policyRevision.Load() {
		return failDispatch("policy revision changed before dispatch", ErrInvalidApproval)
	}

	// v0.5.1 Batch 1.1: One-shot, non-renewable bounded focus recovery wait strictly AFTER isolated
	// approval dismissal so the OS has <=400ms to restore foreground focus to expected.Window without
	// ever weakening takeover/watcher.go or injecting any OS events during the wait.
	if fromApproval && expected != nil && b.postApprovalFocusWait > 0 && proposal.Action.Kind != domain.ActionRelease {
		if err := b.waitForPostApprovalFocus(ctx, proposal, expected, policyRev, leaseGen); err != nil {
			return failDispatch(fmt.Sprintf("post-approval focus recovery failed: %v", err), err)
		}
	}

	// Authoritative pre-dispatch target verification INSIDE dispatchMu right before OS submission
	// (closes Decision-latency & approval-to-dispatch TOCTOU windows — Pi P0-1, Codex P0-2, Codex P1-4).
	var verifiedObs domain.ObservationSnapshot
	var hasVerifiedObs bool
	if proposal.Action.Kind != domain.ActionRelease {
		usePatchVerify := expected != nil && expected.BeforeFrame != nil && isPointerPatchAction(proposal.Action.Kind)
		settleDelay := b.preDispatchSettleDelay
		if fromApproval && settleDelay > 0 && settleDelay < 90*time.Millisecond {
			settleDelay = 90 * time.Millisecond
		}
		// Check strict post-approval observation freshness: when fromApproval is true, obs MUST be
		// captured strictly at or after approvedAt (zero pre-approval cache reuse; Codex P1-4).
		verifyFresh := func(sctx context.Context) (domain.ObservationSnapshot, error) {
			obs, err := b.verifyTargetWithOpts(sctx, proposal, expected, fromApproval, usePatchVerify, nil)
			if err != nil {
				return domain.ObservationSnapshot{}, err
			}
			if fromApproval && !approvedAt.IsZero() && obs.CapturedAt.Before(approvedAt) {
				return domain.ObservationSnapshot{}, fmt.Errorf("%w: post-approval observation predates approval acceptance", ErrTargetVerification)
			}
			// Guard inherited foreground browser against focus drift into a different browser
			// between proposal/approval and OS dispatch so URLs never leak to the wrong browser.
			if proposal.Action.Kind == domain.ActionOpenURL && expected != nil && expected.InheritedForegroundBrowser && strings.TrimSpace(proposal.Action.App) != "" {
				freshTarget := resolvedTargetWindow(proposal, obs)
				if freshBrowser, ok := domain.CanonicalBrowserForWindow(freshTarget, runtime.GOOS); ok && !domain.SameBrowserFamily(freshBrowser, proposal.Action.App) {
					return domain.ObservationSnapshot{}, fmt.Errorf("%w: target browser focus drifted before dispatch", ErrTargetVerification)
				}
			}
			// Authoritative repeatClickGuard inside dispatchMu right after obs validation.
			// Never wait for approval while holding dispatchMu; return escalation error to unlock first.
			if b.shouldEscalateRepeatClick(proposal, obs, l3HumanApproved) {
				return domain.ObservationSnapshot{}, &repeatClickEscalationError{obs: obs}
			}
			verifiedObs = obs
			hasVerifiedObs = true
			return obs, nil
		}

		// Register cancelable verification context on ALL write paths (pointer & non-pointer) so
		// HandleTakeover aborts settle or slow capture in <1ms and bounded by MaxPreDispatchSampleTimeout.
		verifyCtx, verifyCancel := context.WithTimeout(ctx, MaxPreDispatchSampleTimeout+settleDelay)
		b.cancelMu.Lock()
		if b.draining.Load() || b.stopping.Load() || !b.monitorHealthy.Load() || !b.epochs.IsValid(proposal.Epoch) || policyRev != b.policyRevision.Load() {
			revChanged := !b.draining.Load() && !b.stopping.Load() && b.monitorHealthy.Load() && b.epochs.IsValid(proposal.Epoch) && policyRev != b.policyRevision.Load()
			b.cancelMu.Unlock()
			verifyCancel()
			if revChanged {
				return failDispatch("policy revision changed before dispatch", ErrInvalidApproval)
			}
			return failDispatch(ErrStaleEpoch.Error(), ErrStaleEpoch)
		}
		b.inflightCancel = verifyCancel
		b.inflightActionID = proposal.ActionID
		b.inflightLeaseGen = leaseGen
		b.inflightIsVerify = true
		b.cancelMu.Unlock()
		activeVerifyCancel = verifyCancel

		if usePatchVerify {
			var verifyErr error
			var targetPt image.Point
			if len(expected.Layout.Tiles) > 0 {
				fb := expected.BeforeFrame.Bounds()
				mappedPt, mOK := mapDesktopPointToFramePixel(proposal, expected.Layout, fb, b.physicalCoords)
				if !mOK {
					err := fmt.Errorf("%w: target point outside composition layout or frame bounds", ErrTargetVerification)
					return failDispatch(err.Error(), err)
				}
				px := min(max(int(math.Round(mappedPt.X)), fb.Min.X), fb.Max.X-1)
				py := min(max(int(math.Round(mappedPt.Y)), fb.Min.Y), fb.Max.Y-1)
				targetPt = image.Pt(px, py)
			} else {
				targetPt = image.Pt(int(math.Round(proposal.Action.TargetPoint.X)), int(math.Round(proposal.Action.TargetPoint.Y)))
			}
			matched, _, changedRatio, pErr := VerifyTargetPatchStable(
				verifyCtx,
				expected.BeforeFrame,
				func(sctx context.Context) (*image.RGBA, bool) {
					afterObs, err := verifyFresh(sctx)
					if err != nil {
						verifyErr = err
						return nil, false
					}
					if b.patchSampler != nil {
						afterFrame, sErr := b.patchSampler(sctx, proposal)
						if sErr != nil || afterFrame == nil {
							verifyErr = sErr
							return nil, false
						}
						return cloneRGBA(afterFrame), true
					}
					decoded := decodePatchJPEG(afterObs.EncodedJPEG)
					if decoded == nil {
						verifyErr = fmt.Errorf("%w: post-settle patch frame unavailable", ErrTargetVerification)
						return nil, false
					}
					return decoded, true
				},
				targetPt,
				DefaultPatchChannelDelta,
				settleDelay,
			)

			var esc *repeatClickEscalationError
			if errors.As(verifyErr, &esc) {
				releaseVerifyCancel()
				return domain.ActionResult{}, esc
			}
			if ctxErr := verifyCtx.Err(); ctxErr != nil {
				if policyRev != b.policyRevision.Load() {
					return failDispatch("policy revision changed before execute", ErrInvalidApproval)
				}
				return failDispatch(fmt.Sprintf("pre-dispatch patch verify cancelled/expired: %v", ctxErr), fmt.Errorf("%w: %v", ErrTargetVerification, ctxErr))
			}
			if pErr != nil {
				return failDispatch(fmt.Sprintf("pre-dispatch patch verify aborted: %v", pErr), fmt.Errorf("%w: %v", ErrTargetVerification, pErr))
			}
			if verifyErr != nil {
				return failDispatch(fmt.Sprintf("pre-dispatch target verification failed: %v", verifyErr), verifyErr)
			}
			if !matched {
				err := fmt.Errorf("%w: local target patch drifted (%.2f%% changed)", ErrTargetVerification, changedRatio*100)
				return failDispatch(err.Error(), err)
			}
		} else {
			_, err := verifyFresh(verifyCtx)
			var esc *repeatClickEscalationError
			if errors.As(err, &esc) {
				releaseVerifyCancel()
				return domain.ActionResult{}, esc
			}
			// Fail closed even if a slow verifier ignored verifyCtx cancellation and returned late (Codex A P1-3).
			if ctxErr := verifyCtx.Err(); ctxErr != nil {
				if policyRev != b.policyRevision.Load() {
					return failDispatch("policy revision changed before execute", ErrInvalidApproval)
				}
				return failDispatch(fmt.Sprintf("pre-dispatch target verification cancelled/expired: %v", ctxErr), fmt.Errorf("%w: %v", ErrTargetVerification, ctxErr))
			}
			if err != nil {
				return failDispatch(fmt.Sprintf("pre-dispatch target verification failed: %v", err), err)
			}
		}
	}

	if hasVerifiedObs {
		tw := resolvedTargetWindow(proposal, verifiedObs)
		visualTargetWin = &tw
		visualLayout = verifiedObs.Layout
	}

	b.mu.Lock()
	leaseValid := b.writeOwnerID == proposal.PrincipalID &&
		b.writeOwnerRole == proposal.PrincipalRole &&
		b.leaseGen == leaseGen
	rec, hasRec := b.actions[proposal.ActionID]
	if !leaseValid {
		b.finishPendingActionWithReasonLocked(proposal.ActionID, domain.OutcomeRejected, ErrNoWriteLease.Error())
		denyVisualIfPendingLocked()
		b.mu.Unlock()
		releaseVerifyCancel()
		return b.rejected(proposal, ErrNoWriteLease.Error()), ErrNoWriteLease
	}
	if !hasRec || rec.state != actionPending {
		denyVisualIfPendingLocked()
		b.mu.Unlock()
		releaseVerifyCancel()
		return b.rejected(proposal, ErrDuplicateActionID.Error()), ErrDuplicateActionID
	}
	recInstGen := rec.principalInstanceGen
	rec.state = actionDispatching
	b.actions[proposal.ActionID] = rec
	b.mu.Unlock()

	finishAction := func(outcome domain.Outcome, reason string) {
		b.mu.Lock()
		state := actionFinished
		if outcome == domain.OutcomeUnknown {
			state = actionUnknown
		}
		b.actions[proposal.ActionID] = actionRecord{
			state:                state,
			outcome:              outcome,
			reason:               sanitizeActionReason(reason),
			epoch:                proposal.Epoch,
			irreversible:         irreversible,
			principalID:          proposal.PrincipalID,
			principalInstanceGen: recInstGen,
			leaseGen:             leaseGen,
			recordedAt:           b.nowFn(),
		}
		b.mu.Unlock()
	}

	// Special-case ActionRelease: execute exclusively via InputLedger ownership release.
	// Never fall through to ordinary Execute if ReleaseOwned fails.
	if proposal.Action.Kind == domain.ActionRelease {
		submittedAt := b.nowFn().UTC()
		relErr := b.ledger.ReleaseOwned(proposal.Epoch, b.executor.ReleaseKey, b.executor.ReleaseButton)
		completedAt := b.nowFn().UTC()
		if relErr != nil {
			b.ledgerDegraded.Store(true)
			finishAction(domain.OutcomeFailed, relErr.Error())
			return domain.ActionResult{
				ActionID:    proposal.ActionID,
				Epoch:       proposal.Epoch,
				Outcome:     domain.OutcomeFailed,
				Reason:      relErr.Error(),
				SubmittedAt: submittedAt,
				CompletedAt: completedAt,
			}, relErr
		}
		b.ledgerDegraded.Store(false)
		finishAction(domain.OutcomeVerified, "")
		return domain.ActionResult{
			ActionID:    proposal.ActionID,
			Epoch:       proposal.Epoch,
			Outcome:     domain.OutcomeVerified,
			SubmittedAt: submittedAt,
			CompletedAt: completedAt,
		}, nil
	}

	// For hold actions, persist pending intents BEFORE OS submission (fail-closed on persistence failure).
	type pendingHold struct {
		name string
		gen  uint64
	}
	var keyHolds []pendingHold
	var btnHold *pendingHold

	rollbackPendingHolds := func() {
		for _, kh := range keyHolds {
			_ = b.ledger.CancelPendingKey(proposal.Epoch, kh.name, kh.gen)
		}
		if btnHold != nil {
			_ = b.ledger.CancelPendingButton(proposal.Epoch, btnHold.name, btnHold.gen)
		}
	}

	if proposal.Action.Hold {
		if b.ledgerDegraded.Load() {
			denyVisualIfPending()
			finishAction(domain.OutcomeRejected, ErrLedgerDegraded.Error())
			return b.rejected(proposal, ErrLedgerDegraded.Error()), ErrLedgerDegraded
		}
		for _, k := range proposal.Action.Keys {
			gen, err := b.ledger.BeginKeyHold(proposal.Epoch, k)
			if err != nil {
				rollbackPendingHolds()
				b.ledgerDegraded.Store(true)
				denyVisualIfPending()
				reason := fmt.Sprintf("ledger persistence failed: %v", err)
				finishAction(domain.OutcomeFailed, reason)
				return b.rejected(proposal, reason), err
			}
			keyHolds = append(keyHolds, pendingHold{name: k, gen: gen})
		}
		holdBtn := effectiveHoldMouseButton(proposal.Action)
		if holdBtn != "" {
			proposal.Action.MouseButton = holdBtn
			gen, err := b.ledger.BeginButtonHold(proposal.Epoch, holdBtn)
			if err != nil {
				rollbackPendingHolds()
				b.ledgerDegraded.Store(true)
				denyVisualIfPending()
				reason := fmt.Sprintf("ledger persistence failed: %v", err)
				finishAction(domain.OutcomeFailed, reason)
				return b.rejected(proposal, reason), err
			}
			btnHold = &pendingHold{name: holdBtn, gen: gen}
		}
	}

	// Final atomic revocation & cancel handoff under cancelMu (Pi P1-1, Pi Shard A P1-4 + ZCode F):
	// HandleTakeover / CancelAction / SetTakeoverMonitorHealthy(false) revokes epoch BEFORE
	// acquiring cancelMu, while activeVerifyCancel remains registered until atomically swapped
	// to execCtx's cancel — leaving ZERO unprotected window between verify and Execute.
	if err := ctx.Err(); err != nil {
		releaseVerifyCancel()
		rollbackPendingHolds()
		denyVisualIfPending()
		finishAction(domain.OutcomeRejected, "context cancelled")
		return b.rejected(proposal, "context cancelled"), err
	}
	execCtx, cancel := context.WithCancel(ctx)
	b.cancelMu.Lock()
	if b.draining.Load() || b.stopping.Load() || !b.monitorHealthy.Load() || !b.epochs.IsValid(proposal.Epoch) || policyRev != b.policyRevision.Load() {
		drainingNow := b.draining.Load()
		staleNow := b.stopping.Load() || !b.monitorHealthy.Load() || !b.epochs.IsValid(proposal.Epoch)
		b.inflightCancel = nil
		b.inflightActionID = ""
		b.inflightLeaseGen = 0
		b.inflightIsVerify = false
		b.cancelMu.Unlock()
		if activeVerifyCancel != nil {
			activeVerifyCancel()
			activeVerifyCancel = nil
		}
		cancel()
		rollbackPendingHolds()
		denyVisualIfPending()
		if drainingNow {
			finishAction(domain.OutcomeRejected, ErrBrokerDraining.Error())
			return b.rejected(proposal, ErrBrokerDraining.Error()), ErrBrokerDraining
		}
		if staleNow {
			finishAction(domain.OutcomeRejected, ErrStaleEpoch.Error())
			return b.rejected(proposal, ErrStaleEpoch.Error()), ErrStaleEpoch
		}
		finishAction(domain.OutcomeRejected, "policy revision changed before execute")
		return b.rejected(proposal, "policy revision changed before execute"), ErrInvalidApproval
	}
	b.inflightCancel = cancel
	b.inflightActionID = proposal.ActionID
	b.inflightLeaseGen = leaseGen
	b.inflightIsVerify = false
	b.cancelMu.Unlock()
	if activeVerifyCancel != nil {
		activeVerifyCancel()
		activeVerifyCancel = nil
	}

	b.mu.Lock()
	b.recordActionVisualLocked("executing", proposal.Epoch, proposal, visualTargetWin, visualLayout, sanitizeActionVisualBadge(proposal))
	b.mu.Unlock()

	submittedAtMono := b.nowFn()
	submittedAt := submittedAtMono.UTC()
	var (
		outcome domain.Outcome
		prog    ExecProgress
		err     error
	)
	if pe, ok := b.executor.(ProgressExecutor); ok {
		outcome, prog, err = pe.ExecuteWithProgress(execCtx, proposal.Action)
	} else {
		outcome, err = b.executor.Execute(execCtx, proposal.Action)
	}
	completedAtMono := b.nowFn()
	completedAt := completedAtMono.UTC()
	b.clearInflightCancel()
	cancel()

	rawOutcome := outcome
	if err != nil && outcome == domain.OutcomeNotStarted {
		outcome = domain.OutcomeFailed
	}
	if proposal.Action.Kind == domain.ActionText {
		if outcome == domain.OutcomeUnknown || (prog.DispatchedRunes > 0 && outcome != domain.OutcomeVerified && outcome != domain.OutcomeSubmitted) {
			prog.ProgressUnconfirmed = true
		}
		if err != nil && rawOutcome != domain.OutcomeNotStarted && outcome != domain.OutcomeVerified && outcome != domain.OutcomeSubmitted {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
				errors.Is(err, ErrWindowLockFocusDrifted) ||
				strings.Contains(err.Error(), "takeover") ||
				strings.Contains(err.Error(), "window_lock_focus_drifted") ||
				strings.Contains(err.Error(), "windows_protected_band_or_secure_desktop") {
				prog.ProgressUnconfirmed = true
			}
		}
	}

	b.mu.Lock()
	if b.epochs.IsValid(proposal.Epoch) &&
		(b.lastActionVisual == nil || (b.lastActionVisual.Epoch == proposal.Epoch && b.lastActionVisual.Phase != "takeover")) {
		switch outcome {
		case domain.OutcomeVerified, domain.OutcomeSubmitted:
			b.recordActionVisualLocked("completed", proposal.Epoch, proposal, visualTargetWin, visualLayout, sanitizeActionVisualBadge(proposal))
		case domain.OutcomeRejected:
			b.recordActionVisualDeniedLocked(proposal.Epoch, proposal, visualTargetWin, visualLayout)
		default:
			b.recordActionVisualLocked("denied", proposal.Epoch, proposal, visualTargetWin, visualLayout, "Failed")
		}
	}
	b.mu.Unlock()

	if hasVerifiedObs {
		b.recordClickOutcome(proposal, verifiedObs, submittedAtMono, outcome)
	}

	// Reconcile pending hold states based strictly on actual executor outcome.
	if proposal.Action.Hold {
		switch outcome {
		case domain.OutcomeVerified, domain.OutcomeSubmitted:
			for _, kh := range keyHolds {
				if pErr := b.ledger.ConfirmKeyHold(proposal.Epoch, kh.name, kh.gen); pErr != nil {
					b.ledgerDegraded.Store(true)
					err = errors.Join(err, pErr)
				}
			}
			if btnHold != nil {
				if pErr := b.ledger.ConfirmButtonHold(proposal.Epoch, btnHold.name, btnHold.gen); pErr != nil {
					b.ledgerDegraded.Store(true)
					err = errors.Join(err, pErr)
				}
			}
		case domain.OutcomeUnknown:
			for _, kh := range keyHolds {
				if pErr := b.ledger.MarkKeyUnknown(proposal.Epoch, kh.name, kh.gen); pErr != nil {
					b.ledgerDegraded.Store(true)
					err = errors.Join(err, pErr)
				}
			}
			if btnHold != nil {
				if pErr := b.ledger.MarkButtonUnknown(proposal.Epoch, btnHold.name, btnHold.gen); pErr != nil {
					b.ledgerDegraded.Store(true)
					err = errors.Join(err, pErr)
				}
			}
		default:
			// Action did not press OS input — cancel pending holds so we NEVER release user-held keys.
			rollbackPendingHolds()
		}
	}

	if b.retryGuard != nil {
		b.retryGuard.MarkDispatched(proposal.ActionID, outcome)
		if proposal.Action.Kind == domain.ActionText && (outcome == domain.OutcomeUnknown || prog.ProgressUnconfirmed) {
			winID := proposal.Action.TargetWindowID
			targetRev := proposal.TargetRevision
			obsID := proposal.ObservationID
			if hasVerifiedObs {
				winID = resolvedTargetWindow(proposal, verifiedObs).WindowID
				targetRev = verifiedObs.TargetRevision
				obsID = verifiedObs.ObservationID
			}
			b.retryGuard.MarkTextInterrupted(winID, proposal.Action.Text, proposal.Epoch, targetRev, obsID, completedAtMono)
		}
	}
	var finalReason string
	if err != nil {
		finalReason = err.Error()
	}
	finishAction(outcome, finalReason)

	res := domain.ActionResult{
		ActionID:            proposal.ActionID,
		Epoch:               proposal.Epoch,
		Outcome:             outcome,
		SubmittedAt:         submittedAt,
		CompletedAt:         completedAt,
		DispatchedRunes:     prog.DispatchedRunes,
		ProgressUnconfirmed: prog.ProgressUnconfirmed,
	}
	if err != nil {
		res.Reason = finalReason
	}
	return res, err
}

// effectiveHoldMouseButton returns the canonical OS mouse button name for hold ledger tracking
// so empty MouseButton values on Click/DoubleClick/Drag always record and release "left" and
// RightClick always records and releases "right".
func effectiveHoldMouseButton(act domain.Action) string {
	btn := strings.ToLower(strings.TrimSpace(act.MouseButton))
	switch act.Kind {
	case domain.ActionRightClick:
		return "right"
	case domain.ActionClick, domain.ActionDoubleClick, domain.ActionDrag:
		if btn == "" {
			return "left"
		}
		return btn
	default:
		return btn
	}
}

func (b *SafetyBroker) mintChallenge(
	proposal domain.ActionProposal,
	target approvalTarget,
	layout domain.CompositionLayout,
	policyRev, leaseGen uint64,
	risk domain.ActionRisk,
	needsHand bool,
	irreversible bool,
) (ApprovalPrompt, error) {
	idBytes := make([]byte, 12)
	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return ApprovalPrompt{}, err
	}
	if _, err := rand.Read(nonceBytes); err != nil {
		return ApprovalPrompt{}, err
	}

	digest, err := computeApprovalDigest(
		proposal.SessionID,
		proposal.Epoch,
		proposal.PrincipalID,
		proposal.PrincipalRole,
		proposal.ActionID,
		proposal.ObservationID,
		policyRev,
		target,
		proposal.Action,
	)
	if err != nil {
		return ApprovalPrompt{}, err
	}

	now := b.nowFn()
	expiresAt := now.Add(b.approvalTTL)
	if !proposal.Deadline.IsZero() && proposal.Deadline.Before(expiresAt) {
		expiresAt = proposal.Deadline
	}

	ch := &pendingChallenge{
		challengeID:    hex.EncodeToString(idBytes),
		challengeNonce: hex.EncodeToString(nonceBytes),
		sessionID:      proposal.SessionID,
		epoch:          proposal.Epoch,
		leaseGen:       leaseGen,
		principalID:    proposal.PrincipalID,
		principalRole:  proposal.PrincipalRole,
		actionID:       proposal.ActionID,
		actionDigest:   digest,
		policyRevision: policyRev,
		effectiveRisk:  risk,
		needsHand:      needsHand,
		irreversible:   irreversible,
		target:         target,
		expiresAt:      expiresAt,
		proposal:       cloneProposal(proposal),
	}

	b.mu.Lock()
	b.pruneExpiredChallengesLocked(now)

	if b.draining.Load() || b.stopping.Load() || !b.monitorHealthy.Load() || !b.epochs.IsValid(proposal.Epoch) {
		b.mu.Unlock()
		return ApprovalPrompt{}, ErrStaleEpoch
	}
	if policyRev != b.policyRevision.Load() {
		b.mu.Unlock()
		return ApprovalPrompt{}, ErrInvalidApproval
	}
	if b.writeOwnerID != proposal.PrincipalID || b.writeOwnerRole != proposal.PrincipalRole || b.leaseGen != leaseGen {
		b.mu.Unlock()
		return ApprovalPrompt{}, ErrNoWriteLease
	}
	// Single active interactive challenge at a time prevents silent overwrite in Approval UI (Codex P1-20).
	if len(b.challenges) >= 1 || len(b.challenges) >= b.maxPendingChallenges {
		b.mu.Unlock()
		return ApprovalPrompt{}, ErrTooManyPending
	}
	rec, exists := b.actions[proposal.ActionID]
	if !exists || rec.state != actionPending {
		b.mu.Unlock()
		return ApprovalPrompt{}, ErrDuplicateActionID
	}
	rec.challengeID = ch.challengeID
	b.actions[proposal.ActionID] = rec
	b.challenges[ch.challengeID] = ch
	b.recordActionVisualLocked("pending_approval", ch.epoch, ch.proposal, &target.Window, target.Layout, "Pending")

	langFn := b.currentLangFn
	modeFn := b.currentSafetyModeFn
	activeTier := ApprovalTierStandard
	if b.approvalPolicy != nil {
		activeTier = b.approvalPolicy.Tier()
	}
	b.mu.Unlock()

	sensitiveTarget := target.Window.IsSecureInput || target.Window.SensitiveApp || privacy.DefaultPolicy().ClassifyWindow(target.Window).HardFloor
	typedEcho := ch.proposal.Action.Text
	if sensitiveTarget {
		typedEcho = "<redacted>"
	}
	reqScroll := len(typedEcho) > 240
	targetX, targetY, hasTarget := approvalPromptTargetPoint(ch.proposal.Action, layout, b.physicalCoords)
	var lang string
	if langFn != nil {
		lang = strings.TrimSpace(langFn())
	}
	currentSafetyMode := safetyModeFromApprovalTier(activeTier)
	if modeFn != nil {
		if m := strings.TrimSpace(modeFn()); m != "" {
			currentSafetyMode = m
		}
	}
	proposerNote := ""
	if note := strings.TrimSpace(telemetry.RedactString(ch.proposal.Action.Summary)); note != "" {
		proposerNote = truncateUTF8Runes(note, 120, 360)
	}

	return ApprovalPrompt{
		ChallengeID:          ch.challengeID,
		ChallengeNonce:       ch.challengeNonce,
		SessionID:            ch.sessionID,
		Epoch:                ch.epoch,
		PrincipalID:          ch.principalID,
		PrincipalRole:        ch.principalRole,
		ActionID:             ch.actionID,
		ActionDigest:         ch.actionDigest,
		ActionKind:           ch.proposal.Action.Kind,
		ActionTarget:         formatApprovalActionTarget(ch.proposal.Action),
		ProposerNote:         proposerNote,
		TargetWindowID:       target.Window.WindowID,
		TargetAppID:          target.Window.AppID,
		TargetTitle:          target.Window.Title,
		TargetX:              targetX,
		TargetY:              targetY,
		HasTarget:            hasTarget,
		PolicyRevision:       ch.policyRevision,
		EffectiveRisk:        ch.effectiveRisk,
		NeedsHand:            ch.needsHand,
		TypedEcho:            typedEcho,
		SensitiveRedacted:    sensitiveTarget,
		RequireScrollConfirm: reqScroll,
		Summary:              canonicalApprovalSummary(ch.proposal.Action, target.Window),
		Lang:                 lang,
		CurrentSafetyMode:    currentSafetyMode,
		ExpiresAt:            expiresAt.UTC(),
	}, nil
}

func isLockscreenWindow(win domain.WindowIdentity) bool {
	return domain.IsOSLockscreenWindow(win)
}

func isDesktopPseudoWindow(win domain.WindowIdentity) bool {
	return win.WindowID == "desktop" &&
		win.PID == 0 &&
		win.ProcessStartUnixNano == 0 &&
		win.Integrity == domain.IntegrityMedium
}

func isDesktopAllowedAction(act domain.Action) bool {
	switch act.Kind {
	case domain.ActionOpenApp, domain.ActionOpenURL:
		return true
	case domain.ActionHotkey:
		return isDesktopLauncherHotkey(act)
	default:
		return false
	}
}

// isDesktopLauncherHotkey restricts ActionHotkey on the "desktop" (PID == 0) pseudo-target
// strictly to non-held canonical 2-key global OS launcher shortcuts.
func isDesktopLauncherHotkey(act domain.Action) bool {
	if act.Hold || len(act.Keys) != 2 {
		return false
	}
	k0 := strings.ToLower(strings.TrimSpace(act.Keys[0]))
	k1 := strings.ToLower(strings.TrimSpace(act.Keys[1]))
	if k0 == "" || k1 == "" || k0 == k1 {
		return false
	}

	const (
		modNone = iota
		modCmd
		modSuperWin
		modCtrl
		modAlt
	)
	var modKind int
	var prim string
	for _, k := range [2]string{k0, k1} {
		switch k {
		case "cmd", "command":
			if modKind != modNone {
				return false
			}
			modKind = modCmd
		case "meta", "super", "win", "windows":
			if modKind != modNone {
				return false
			}
			modKind = modSuperWin
		case "ctrl", "control":
			if modKind != modNone {
				return false
			}
			modKind = modCtrl
		case "alt", "option":
			if modKind != modNone {
				return false
			}
			modKind = modAlt
		case "space", "f2", "r", "s":
			if prim != "" {
				return false
			}
			prim = k
		default:
			return false
		}
	}
	if modKind == modNone || prim == "" {
		return false
	}
	switch prim {
	case "space":
		return modKind == modCmd || modKind == modSuperWin || modKind == modCtrl || modKind == modAlt
	case "f2":
		return modKind == modAlt
	case "r", "s":
		return runtime.GOOS != "darwin" && modKind == modSuperWin
	default:
		return false
	}
}

// LockdownModeEnabled reports the read-only host macOS Lockdown Mode diagnostic flag.
func (b *SafetyBroker) LockdownModeEnabled() bool {
	if b == nil {
		return false
	}
	return b.lockdownModeEnabled
}

func mapDesktopPointToFramePixel(p domain.ActionProposal, layout domain.CompositionLayout, bounds image.Rectangle, physicalSpace bool) (domain.Point, bool) {
	pt := p.Action.TargetPoint
	if !pt.Valid() || bounds.Empty() || layout.Validate() != nil {
		return domain.Point{}, false
	}
	inImage := func(mapped domain.Point) bool {
		return mapped.X >= float64(bounds.Min.X) && mapped.X < float64(bounds.Max.X) &&
			mapped.Y >= float64(bounds.Min.Y) && mapped.Y < float64(bounds.Max.Y)
	}
	if d := strings.TrimSpace(p.Action.DisplayID); d != "" {
		for _, tile := range layout.Tiles {
			if tile.DisplayID != d {
				continue
			}
			if !tile.ContainsDesktopPoint(pt, physicalSpace) {
				return domain.Point{}, false
			}
			mapped, err := layout.MapDesktopPointToModel(d, pt, physicalSpace)
			if err == nil && inImage(mapped) {
				return mapped, true
			}
			return domain.Point{}, false
		}
		return domain.Point{}, false
	}
	for _, tile := range layout.Tiles {
		if !tile.ContainsDesktopPoint(pt, physicalSpace) {
			continue
		}
		mapped, err := layout.MapDesktopPointToModel(tile.DisplayID, pt, physicalSpace)
		if err == nil && inImage(mapped) {
			return mapped, true
		}
	}
	return domain.Point{}, false
}

func safetyModeFromApprovalTier(tier ApprovalTier) string {
	switch tier {
	case ApprovalTierFullAuto:
		return "full_auto"
	case ApprovalTierRelaxedSafe:
		return "relaxed_safe"
	default:
		return "standard"
	}
}

func formatApprovalActionTarget(act domain.Action) string {
	var out string
	switch act.Kind {
	case domain.ActionOpenApp:
		out = strings.TrimSpace(act.Text)
	case domain.ActionOpenURL:
		if u, err := url.Parse(strings.TrimSpace(act.Text)); err == nil && u.Scheme != "" && u.Host != "" {
			if u.Path == "" || u.Path == "/" {
				out = u.Scheme + "://" + u.Host
			} else {
				out = u.Scheme + "://" + u.Host + "/*"
			}
		} else {
			out = "invalid-url"
		}
		if app := strings.TrimSpace(act.App); app != "" {
			out = fmt.Sprintf("%s (%s)", out, app)
		}
	case domain.ActionHotkey, domain.ActionPress:
		out = strings.Join(act.Keys, "+")
	case domain.ActionFocusWindow:
		out = strings.TrimSpace(act.TargetWindowID)
	case domain.ActionDrag:
		out = fmt.Sprintf("(%.0f, %.0f) -> (%.0f, %.0f)", act.TargetPoint.X, act.TargetPoint.Y, act.EndPoint.X, act.EndPoint.Y)
	case domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick:
		out = fmt.Sprintf("(%.0f, %.0f)", act.TargetPoint.X, act.TargetPoint.Y)
	}
	if act.Hold {
		if out != "" {
			out += " [HOLD]"
		} else {
			out = "[HOLD]"
		}
	}
	return out
}

// canonicalApprovalSummary generates a broker-authoritative action description from verified
// action parameters and target window identity so untrusted proposers cannot spoof approval copy (Codex P1-21).
func canonicalApprovalSummary(act domain.Action, target domain.WindowIdentity) string {
	appName := strings.TrimSpace(target.AppID)
	if appName == "" {
		appName = "active window"
	}
	var base string
	switch act.Kind {
	case domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick, domain.ActionMove:
		base = fmt.Sprintf("%s at (%.0f, %.0f) in %s", act.Kind, act.TargetPoint.X, act.TargetPoint.Y, appName)
	case domain.ActionDrag:
		base = fmt.Sprintf("drag (%.0f, %.0f)->(%.0f, %.0f) in %s", act.TargetPoint.X, act.TargetPoint.Y, act.EndPoint.X, act.EndPoint.Y, appName)
	case domain.ActionScroll:
		base = fmt.Sprintf("scroll (dx=%.0f, dy=%.0f) at (%.0f, %.0f) in %s", act.DeltaX, act.DeltaY, act.TargetPoint.X, act.TargetPoint.Y, appName)
	case domain.ActionHotkey, domain.ActionPress:
		base = fmt.Sprintf("%s [%s] in %s", act.Kind, strings.Join(act.Keys, "+"), appName)
	case domain.ActionText:
		// Never display raw typed text (could contain sensitive strings); display byte length only.
		base = fmt.Sprintf("type text (%d bytes) in %s", len(act.Text), appName)
	case domain.ActionOpenURL:
		// Never display path tokens, query params, fragments, or embedded tokens in approval summaries.
		redactedURL := "invalid-url"
		if u, err := url.Parse(act.Text); err == nil && u.Scheme != "" && u.Host != "" {
			if u.Path == "" || u.Path == "/" {
				redactedURL = u.Scheme + "://" + u.Host
			} else {
				redactedURL = u.Scheme + "://" + u.Host + "/*"
			}
		}
		if app := strings.TrimSpace(act.App); app != "" {
			base = fmt.Sprintf("open_url %s in %q", redactedURL, app)
		} else {
			base = fmt.Sprintf("open_url %s", redactedURL)
		}
	case domain.ActionOpenApp:
		base = fmt.Sprintf("open_app %q", act.Text)
	default:
		base = fmt.Sprintf("%s in %s", act.Kind, appName)
	}
	if act.Hold {
		base += " [HOLD]"
	}
	if note := strings.TrimSpace(telemetry.RedactString(act.Summary)); note != "" {
		note = truncateUTF8Runes(note, 80, 240)
		base += fmt.Sprintf(" (proposer note: %s)", note)
	}
	return base
}

// truncateUTF8Runes sanitizes invalid UTF-8 sequences and truncates safely at a UTF-8 rune
// boundary while enforcing a hard byte ceiling against oversized multi-byte inputs (v0.5.1 Batch 1.6).
func truncateUTF8Runes(s string, maxRunes, maxBytes int) string {
	clean := strings.ToValidUTF8(s, "")
	if maxRunes <= 0 || maxBytes <= 0 {
		return ""
	}
	runes := 0
	lastGood := 0
	truncated := false
	for idx, r := range clean {
		rLen := utf8.RuneLen(r)
		if runes+1 > maxRunes || idx+rLen > maxBytes {
			truncated = true
			break
		}
		runes++
		lastGood = idx + rLen
	}
	if !truncated {
		return clean
	}
	return clean[:lastGood] + "..."
}

// isTransientFocusMismatchErr identifies strictly transient focus-handoff errors right after the
// approval window dismisses (foreground briefly empty or still switching back to expected.Window).
// Hard security violations (sensitive app, secure input, elevated UIPI, self-pollution, or visual drift)
// NEVER retry and fail closed immediately.
func isTransientFocusMismatchErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "incomplete active window identity") ||
		strings.Contains(msg, "target window instance changed before dispatch") ||
		strings.Contains(msg, "active window does not match requested target window") ||
		strings.Contains(msg, "window_lock_focus_drifted")
}

func (b *SafetyBroker) waitForPostApprovalFocus(
	ctx context.Context,
	proposal domain.ActionProposal,
	expected *approvalTarget,
	policyRev, leaseGen uint64,
) error {
	waitCtx, waitCancel := context.WithTimeout(ctx, b.postApprovalFocusWait)
	b.cancelMu.Lock()
	if b.draining.Load() || b.stopping.Load() || !b.monitorHealthy.Load() || !b.epochs.IsValid(proposal.Epoch) {
		b.cancelMu.Unlock()
		waitCancel()
		return ErrStaleEpoch
	}
	b.inflightCancel = waitCancel
	b.inflightActionID = proposal.ActionID
	b.inflightLeaseGen = leaseGen
	b.inflightIsVerify = true
	b.cancelMu.Unlock()
	defer func() {
		b.clearInflightCancel()
		waitCancel()
	}()

	deferPixelDigest := expected != nil && expected.BeforeFrame != nil && isPointerPatchAction(proposal.Action.Kind)
	var lastErr error
	for {
		if err := b.checkGlobalGates(proposal); err != nil {
			return err
		}
		if policyRev != b.policyRevision.Load() {
			return ErrInvalidApproval
		}
		if err := waitCtx.Err(); err != nil {
			if policyRev != b.policyRevision.Load() {
				return ErrInvalidApproval
			}
			if lastErr != nil {
				return lastErr
			}
			return fmt.Errorf("%w: %v", ErrTargetVerification, err)
		}
		_, err := b.verifyTargetWithOpts(waitCtx, proposal, expected, true, deferPixelDigest, nil)
		if err == nil {
			return nil
		}
		if !isTransientFocusMismatchErr(err) {
			return err
		}
		lastErr = err
		timer := time.NewTimer(postApprovalPollInterval)
		select {
		case <-waitCtx.Done():
			timer.Stop()
			if policyRev != b.policyRevision.Load() {
				return ErrInvalidApproval
			}
			return lastErr
		case <-timer.C:
		}
	}
}

func (b *SafetyBroker) pruneExpiredChallengesLocked(now time.Time) {
	hadAny := len(b.challenges) > 0
	for id, ch := range b.challenges {
		if now.After(ch.expiresAt) || !b.epochs.IsValid(ch.epoch) || ch.policyRevision != b.policyRevision.Load() {
			reason := "approval challenge expired"
			if !b.epochs.IsValid(ch.epoch) {
				reason = "execution epoch revoked"
			} else if ch.policyRevision != b.policyRevision.Load() {
				reason = "policy revision changed"
			}
			b.finishPendingActionWithReasonLocked(ch.actionID, domain.OutcomeRejected, reason)
			if now.After(ch.expiresAt) || ch.policyRevision != b.policyRevision.Load() {
				b.recordActionVisualDeniedLocked(ch.epoch, ch.proposal, &ch.target.Window, ch.target.Layout)
			}
			delete(b.challenges, id)
		}
	}
	if hadAny && len(b.challenges) == 0 && b.onChallengesEmpty != nil {
		go b.onChallengesEmpty()
	}
}

func (b *SafetyBroker) finishPendingActionLocked(actionID string, outcome domain.Outcome) {
	b.finishPendingActionWithReasonLocked(actionID, outcome, "")
}

func (b *SafetyBroker) finishPendingActionWithReasonLocked(actionID string, outcome domain.Outcome, reason string) {
	if rec, ok := b.actions[actionID]; ok && rec.state == actionPending {
		rec.state = actionFinished
		rec.outcome = outcome
		rec.reason = sanitizeActionReason(reason)
		b.actions[actionID] = rec
	}
}

func (b *SafetyBroker) ensureActionCapacityLocked() bool {
	if len(b.actions) < b.maxTrackedActions {
		return true
	}
	activeLeaseGen := uint64(0)
	if b.writeOwnerID != "" && !b.writeOwnerDisconnecting {
		activeLeaseGen = b.leaseGen
	}
	// Pass 1: evict finished non-irreversible Rejected/Failed records from inactive lease generations first,
	// retaining active-lease finished records for MsgActionResult polling.
	for id, rec := range b.actions {
		if rec.leaseGen != activeLeaseGen && rec.state == actionFinished && !rec.irreversible &&
			(rec.outcome == domain.OutcomeRejected || rec.outcome == domain.OutcomeFailed) {
			delete(b.actions, id)
			if len(b.actions) < b.maxTrackedActions {
				return true
			}
		}
	}
	// Pass 2: evict oldest finished non-irreversible OutcomeVerified/OutcomeSubmitted records from
	// inactive lease generations before touching the active lease generation.
	for len(b.actions) >= b.maxTrackedActions {
		oldestID := ""
		var oldestAt time.Time
		for id, rec := range b.actions {
			if rec.leaseGen != activeLeaseGen && rec.state == actionFinished && !rec.irreversible &&
				(rec.outcome == domain.OutcomeVerified || rec.outcome == domain.OutcomeSubmitted) {
				if oldestID == "" || rec.recordedAt.Before(oldestAt) {
					oldestID = id
					oldestAt = rec.recordedAt
				}
			}
		}
		if oldestID == "" {
			break
		}
		delete(b.actions, oldestID)
	}
	if len(b.actions) < b.maxTrackedActions {
		return true
	}
	// Pass 3: fallback to oldest finished non-irreversible Rejected/Failed records in the active lease generation.
	for len(b.actions) >= b.maxTrackedActions {
		oldestID := ""
		var oldestAt time.Time
		for id, rec := range b.actions {
			if rec.state == actionFinished && !rec.irreversible &&
				(rec.outcome == domain.OutcomeRejected || rec.outcome == domain.OutcomeFailed) {
				if oldestID == "" || rec.recordedAt.Before(oldestAt) {
					oldestID = id
					oldestAt = rec.recordedAt
				}
			}
		}
		if oldestID == "" {
			break
		}
		delete(b.actions, oldestID)
	}
	if len(b.actions) < b.maxTrackedActions {
		return true
	}
	// Pass 4: evict oldest finished non-irreversible OutcomeVerified/OutcomeSubmitted records so
	// long-running single-lease brokers do not suffer permanent capacity DoS (ZCode #10), while
	// NEVER evicting pending, dispatching, OutcomeUnknown, or irreversible records.
	for len(b.actions) >= b.maxTrackedActions {
		oldestID := ""
		var oldestAt time.Time
		for id, rec := range b.actions {
			if rec.state == actionFinished && !rec.irreversible &&
				(rec.outcome == domain.OutcomeVerified || rec.outcome == domain.OutcomeSubmitted) {
				if oldestID == "" || rec.recordedAt.Before(oldestAt) {
					oldestID = id
					oldestAt = rec.recordedAt
				}
			}
		}
		if oldestID == "" {
			break
		}
		delete(b.actions, oldestID)
	}
	return len(b.actions) < b.maxTrackedActions
}

func (b *SafetyBroker) setInflightCancel(actionID string, leaseGen uint64, cancel context.CancelFunc) {
	b.cancelMu.Lock()
	b.inflightCancel = cancel
	b.inflightActionID = actionID
	b.inflightLeaseGen = leaseGen
	b.inflightIsVerify = false
	b.cancelMu.Unlock()
}

func (b *SafetyBroker) clearInflightCancel() {
	b.cancelMu.Lock()
	b.inflightCancel = nil
	b.inflightActionID = ""
	b.inflightLeaseGen = 0
	b.inflightIsVerify = false
	b.cancelMu.Unlock()
}

// HasActiveWork reports whether SafetyBroker currently holds any active or pending action,
// pending approval challenge, active write lease, or owned InputLedger entry.
func (b *SafetyBroker) HasActiveWork() bool {
	if b == nil {
		return false
	}
	b.cancelMu.Lock()
	hasInflight := b.inflightCancel != nil
	b.cancelMu.Unlock()
	if hasInflight {
		return true
	}
	b.mu.Lock()
	active := b.writeOwnerID != "" || len(b.challenges) > 0 || b.hasActiveActionLocked()
	b.mu.Unlock()
	if active {
		return true
	}
	return b.ledger != nil && b.ledger.HasOwned()
}

func (b *SafetyBroker) hasActiveActionLocked() bool {
	for _, rec := range b.actions {
		if rec.state == actionPending || rec.state == actionDispatching {
			return true
		}
	}
	return false
}

func (b *SafetyBroker) cancelInflight() bool {
	b.cancelMu.Lock()
	cancel := b.inflightCancel
	b.cancelMu.Unlock()
	if cancel != nil {
		cancel()
		return true
	}
	return false
}

func (b *SafetyBroker) rejected(proposal domain.ActionProposal, reason string) domain.ActionResult {
	return domain.ActionResult{
		ActionID: proposal.ActionID,
		Epoch:    proposal.Epoch,
		Outcome:  domain.OutcomeRejected,
		Reason:   reason,
	}
}

func isDisplayBoundPointerAction(act domain.Action) bool {
	switch act.Kind {
	case domain.ActionMove, domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick, domain.ActionDrag:
		return act.TargetPoint.Valid()
	case domain.ActionScroll:
		return !act.CoordinateLess && act.TargetPoint.Valid()
	default:
		return false
	}
}

func normalizedClickDisplayID(proposal domain.ActionProposal, obs domain.ObservationSnapshot, physicalCoords bool) string {
	pt := proposal.Action.TargetPoint
	declared := strings.TrimSpace(proposal.Action.DisplayID)
	if len(obs.Layout.Tiles) > 0 {
		// Resolve ownership strictly against the tile containing TargetPoint in the platform's
		// authoritative coordinate space (physical on Windows, logical on macOS/Linux) so empty
		// vs explicit DisplayID calls on mixed-DPI displays cannot bypass repeatClickGuard.
		if declared != "" {
			for _, tile := range obs.Layout.Tiles {
				if strings.TrimSpace(tile.DisplayID) == declared && tile.ContainsDesktopPoint(pt, physicalCoords) {
					return declared
				}
			}
		}
		for _, tile := range obs.Layout.Tiles {
			if tile.ContainsDesktopPoint(pt, physicalCoords) {
				return strings.TrimSpace(tile.DisplayID)
			}
		}
		if declared != "" {
			return declared
		}
		if len(obs.Layout.Tiles) == 1 {
			return strings.TrimSpace(obs.Layout.Tiles[0].DisplayID)
		}
		return ""
	}
	return declared
}

func approvalPromptTargetPoint(act domain.Action, layout domain.CompositionLayout, physicalCoords bool) (float64, float64, bool) {
	switch act.Kind {
	case domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick,
		domain.ActionDrag, domain.ActionScroll, domain.ActionMove:
		if !act.TargetPoint.Valid() {
			return 0, 0, false
		}
		pt := act.TargetPoint
		if physicalCoords && len(layout.Tiles) > 0 {
			declared := strings.TrimSpace(act.DisplayID)
			var matched *domain.DisplayTransform
			if declared != "" {
				for i := range layout.Tiles {
					if strings.TrimSpace(layout.Tiles[i].DisplayID) == declared && layout.Tiles[i].ContainsDesktopPoint(pt, true) {
						matched = &layout.Tiles[i]
						break
					}
				}
			}
			if matched == nil {
				for i := range layout.Tiles {
					if layout.Tiles[i].ContainsDesktopPoint(pt, true) {
						matched = &layout.Tiles[i]
						break
					}
				}
			}
			if matched != nil {
				if matched.LogicalBounds.Valid() && matched.PhysicalBounds.Valid() {
					lx := matched.LogicalBounds.X + (pt.X-matched.PhysicalBounds.X)*(matched.LogicalBounds.Width/matched.PhysicalBounds.Width)
					ly := matched.LogicalBounds.Y + (pt.Y-matched.PhysicalBounds.Y)*(matched.LogicalBounds.Height/matched.PhysicalBounds.Height)
					lp := domain.Point{X: lx, Y: ly}
					if lp.Valid() {
						return lp.X, lp.Y, true
					}
				} else if matched.ScaleFactor > 0 && !math.IsNaN(matched.ScaleFactor) && !math.IsInf(matched.ScaleFactor, 0) {
					lp := domain.Point{X: pt.X / matched.ScaleFactor, Y: pt.Y / matched.ScaleFactor}
					if lp.Valid() {
						return lp.X, lp.Y, true
					}
				}
			}
		}
		return pt.X, pt.Y, true
	}
	return 0, 0, false
}

func isRepeatClickGuardAction(kind domain.ActionKind) bool {
	switch kind {
	case domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick:
		return true
	default:
		return false
	}
}

func (b *SafetyBroker) pruneExpiredClicksLocked(now time.Time) {
	if len(b.recentClicks) == 0 {
		return
	}
	dst := b.recentClicks[:0]
	for _, rec := range b.recentClicks {
		if rec.DispatchedAt.IsZero() {
			continue
		}
		if now.Sub(rec.DispatchedAt) > repeatClickHistoryTTL {
			continue
		}
		dst = append(dst, rec)
	}
	clear(b.recentClicks[len(dst):])
	b.recentClicks = dst
}

// shouldEscalateRepeatClick checks whether a click action (ActionClick, ActionDoubleClick, or
// ActionRightClick) repeats within 12px of any recent committed/unknown click within TTL in the
// same (SessionID, Epoch, DisplayID, TargetWindowID) while either the broker-authoritative visual
// digest changed OR the observation is not strictly newer than the previous dispatch.
// L3 physically-pointer-approved actions are exempt.
// Caller must hold dispatchMu (lock order: dispatchMu -> mu).
func (b *SafetyBroker) shouldEscalateRepeatClick(proposal domain.ActionProposal, obs domain.ObservationSnapshot, l3HumanApproved bool) bool {
	if b.ApprovalTier() == ApprovalTierFullAuto || !isRepeatClickGuardAction(proposal.Action.Kind) || l3HumanApproved {
		return false
	}
	winID := resolvedTargetWindow(proposal, obs).WindowID
	displayID := normalizedClickDisplayID(proposal, obs, b.physicalCoords)
	now := b.nowFn()

	b.mu.Lock()
	b.pruneExpiredClicksLocked(now)
	var matched *lastClickRecord
	for i := len(b.recentClicks) - 1; i >= 0; i-- {
		rec := &b.recentClicks[i]
		if rec.SessionID != proposal.SessionID || rec.Epoch != proposal.Epoch {
			continue
		}
		if rec.TargetWindowID != winID || rec.DisplayID != displayID {
			continue
		}
		if rec.Outcome != domain.OutcomeSubmitted && rec.Outcome != domain.OutcomeVerified && rec.Outcome != domain.OutcomeUnknown {
			continue
		}
		if math.Hypot(proposal.Action.TargetPoint.X-rec.X, proposal.Action.TargetPoint.Y-rec.Y) > repeatClickGuardRadiusPx {
			continue
		}
		cp := *rec
		matched = &cp
		break
	}
	b.mu.Unlock()
	if matched == nil {
		return false
	}
	if obs.TargetRegionDigest != matched.RegionDigest {
		return true
	}
	if !obs.CapturedAt.After(matched.DispatchedAt) {
		return true
	}
	return false
}

// recordClickOutcome conservatively updates the bounded recentClicks ring only for submitted,
// verified, or unknown click/double-click/right-click outcomes. Failed/rejected/cancelled attempts
// never overwrite prior records. Caller must hold dispatchMu (lock order: dispatchMu -> mu).
func (b *SafetyBroker) recordClickOutcome(proposal domain.ActionProposal, obs domain.ObservationSnapshot, dispatchedAt time.Time, outcome domain.Outcome) {
	if !isRepeatClickGuardAction(proposal.Action.Kind) {
		return
	}
	if outcome != domain.OutcomeSubmitted && outcome != domain.OutcomeVerified && outcome != domain.OutcomeUnknown {
		return
	}
	rec := lastClickRecord{
		SessionID:      proposal.SessionID,
		Epoch:          proposal.Epoch,
		DisplayID:      normalizedClickDisplayID(proposal, obs, b.physicalCoords),
		TargetWindowID: resolvedTargetWindow(proposal, obs).WindowID,
		X:              proposal.Action.TargetPoint.X,
		Y:              proposal.Action.TargetPoint.Y,
		RegionDigest:   obs.TargetRegionDigest,
		DispatchedAt:   dispatchedAt,
		Outcome:        outcome,
	}
	b.mu.Lock()
	b.pruneExpiredClicksLocked(b.nowFn())
	// Replace an existing entry at the exact same scope and coordinate so repeated taps on one
	// unchanged control do not evict records of other controls.
	dst := b.recentClicks[:0]
	for _, existing := range b.recentClicks {
		if existing.SessionID == rec.SessionID &&
			existing.Epoch == rec.Epoch &&
			existing.DisplayID == rec.DisplayID &&
			existing.TargetWindowID == rec.TargetWindowID &&
			existing.X == rec.X &&
			existing.Y == rec.Y {
			continue
		}
		dst = append(dst, existing)
	}
	clear(b.recentClicks[len(dst):])
	b.recentClicks = dst
	if len(b.recentClicks) >= repeatClickHistoryCap {
		drop := len(b.recentClicks) - repeatClickHistoryCap + 1
		copy(b.recentClicks, b.recentClicks[drop:])
		clear(b.recentClicks[len(b.recentClicks)-drop:])
		b.recentClicks = b.recentClicks[:len(b.recentClicks)-drop]
	}
	b.recentClicks = append(b.recentClicks, rec)
	b.mu.Unlock()
}

func isPointerPatchAction(kind domain.ActionKind) bool {
	switch kind {
	case domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick, domain.ActionDrag:
		return true
	default:
		return false
	}
}

func validWriterRole(role domain.PrincipalRole) bool {
	switch role {
	case domain.RoleRuntime, domain.RoleMCP:
		return true
	default:
		// RoleUI (read-only cmd/dive), RoleApproval, and RoleSupervisor NEVER hold write leases (ADR-0003).
		return false
	}
}

func cloneLayout(l domain.CompositionLayout) domain.CompositionLayout {
	l.Tiles = slices.Clone(l.Tiles)
	return l
}

func cloneProposal(p domain.ActionProposal) domain.ActionProposal {
	p.Action.Keys = slices.Clone(p.Action.Keys)
	return p
}

func finiteFloat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func resolvedTargetWindow(proposal domain.ActionProposal, obs domain.ObservationSnapshot) domain.WindowIdentity {
	if proposal.Action.Kind == domain.ActionFocusWindow && obs.FocusTargetWindow != nil {
		return *obs.FocusTargetWindow
	}
	return obs.ActiveWindow
}

func validateActionSyntax(a domain.Action) error {
	if a.TargetPID != 0 {
		return fmt.Errorf("%w: proposer must not set target_pid", ErrUnsupportedAction)
	}
	if a.CoordinateLess {
		if a.Kind != domain.ActionScroll || a.TargetPoint.X != 0 || a.TargetPoint.Y != 0 {
			return fmt.Errorf("%w: coordinate_less is only valid for ActionScroll with zero target_point", ErrUnsupportedAction)
		}
	}
	if a.Kind == domain.ActionFocusWindow && strings.TrimSpace(a.TargetWindowID) == "" {
		return fmt.Errorf("%w: focus_window requires target_window_id", ErrUnsupportedAction)
	}
	if strings.TrimSpace(a.App) != "" {
		if a.Kind != domain.ActionOpenURL {
			return fmt.Errorf("%w: app field is only valid for open_url", ErrUnsupportedAction)
		}
		if _, err := domain.ValidateOpenURLBrowserTarget(a.App, runtime.GOOS); err != nil {
			return fmt.Errorf("%w: %v", ErrUnsupportedAction, err)
		}
	}
	if a.DisableBrowserInheritance {
		if a.Kind != domain.ActionOpenURL || strings.TrimSpace(a.App) != "" {
			return fmt.Errorf("%w: disable_browser_inheritance is only valid for open_url with empty app", ErrUnsupportedAction)
		}
	}
	if a.Kind == domain.ActionOpenURL {
		if _, err := domain.ValidateOpenURLTarget(a.Text); err != nil {
			return fmt.Errorf("%w: %v", ErrUnsupportedAction, err)
		}
	}
	if a.Kind == domain.ActionOpenApp {
		if _, _, err := domain.ValidateOpenAppTarget(a.Text); err != nil {
			return fmt.Errorf("%w: %v", ErrUnsupportedAction, err)
		}
	}
	if !finiteFloat(a.TargetPoint.X) || !finiteFloat(a.TargetPoint.Y) ||
		!finiteFloat(a.EndPoint.X) || !finiteFloat(a.EndPoint.Y) ||
		!finiteFloat(a.DeltaX) || !finiteFloat(a.DeltaY) {
		return fmt.Errorf("%w: non-finite numeric parameter", ErrUnsupportedAction)
	}
	if math.Abs(a.TargetPoint.X) > maxCoordAbs || math.Abs(a.TargetPoint.Y) > maxCoordAbs ||
		math.Abs(a.EndPoint.X) > maxCoordAbs || math.Abs(a.EndPoint.Y) > maxCoordAbs {
		return fmt.Errorf("%w: coordinate out of bounds", ErrUnsupportedAction)
	}
	if math.Abs(a.DeltaX) > maxScrollDelta || math.Abs(a.DeltaY) > maxScrollDelta {
		return fmt.Errorf("%w: scroll delta out of bounds", ErrUnsupportedAction)
	}
	if len(a.Keys) > maxActionKeys {
		return fmt.Errorf("%w: too many keys (%d)", ErrUnsupportedAction, len(a.Keys))
	}
	for _, k := range a.Keys {
		if !ValidKeyToken(k) {
			return fmt.Errorf("%w: invalid key token %q", ErrUnsupportedAction, k)
		}
	}
	if a.MouseButton != "" && !ValidMouseButton(a.MouseButton) {
		return fmt.Errorf("%w: invalid mouse button %q", ErrUnsupportedAction, a.MouseButton)
	}
	if len(a.Text) > maxActionTextBytes || !utf8.ValidString(a.Text) {
		return fmt.Errorf("%w: invalid text payload", ErrUnsupportedAction)
	}
	return nil
}

// minimumRisk computes the broker-authoritative risk floor and irreversibility baseline
// independent of client-declared hints.
func minimumRisk(a domain.Action) (domain.ActionRisk, bool, error) {
	switch a.Kind {
	case domain.ActionMove:
		if a.Hold || len(a.Keys) != 0 || a.MouseButton != "" {
			return domain.RiskL2Interactive, false, nil
		}
		return domain.RiskL1LowImpact, false, nil
	case domain.ActionScroll, domain.ActionRelease, domain.ActionOpenURL:
		return domain.RiskL1LowImpact, false, nil
	case domain.ActionOpenApp:
		_, highRiskShell, err := domain.ValidateOpenAppTarget(a.Text)
		if err != nil {
			return domain.RiskL3HighRisk, true, fmt.Errorf("%w: %v", ErrUnsupportedAction, err)
		}
		if highRiskShell {
			// Escalate to L3 isolated physical-pointer approval (irreversible=false so conservative mode prompts instead of outright rejecting).
			return domain.RiskL3HighRisk, false, nil
		}
		return domain.RiskL1LowImpact, false, nil
	case domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick,
		domain.ActionDrag, domain.ActionText, domain.ActionPress,
		domain.ActionHotkey, domain.ActionFocusWindow:
		return domain.RiskL2Interactive, false, nil
	default:
		return domain.RiskL3HighRisk, true, fmt.Errorf("%w: unknown kind %q", ErrUnsupportedAction, a.Kind)
	}
}

type approvalDigestEnvelope struct {
	SessionID           string               `json:"session_id"`
	Epoch               uint64               `json:"epoch"`
	PrincipalID         string               `json:"principal_id"`
	PrincipalRole       domain.PrincipalRole `json:"principal_role"`
	ActionID            string               `json:"action_id"`
	ObservationID       string               `json:"observation_id"`
	PolicyRevision      uint64               `json:"policy_revision"`
	TargetWindowID      string               `json:"target_window_id"`
	TargetPID           int                  `json:"target_pid"`
	TargetProcStartNano int64                `json:"target_proc_start_nano"`
	DisplayRevision     uint64               `json:"display_revision"`
	TargetRevision      uint64               `json:"target_revision"`
	TargetRegionDigest  string               `json:"target_region_digest"`
	Action              domain.Action        `json:"action"`
}

func computeApprovalDigest(
	sessionID string,
	epoch uint64,
	principalID string,
	principalRole domain.PrincipalRole,
	actionID string,
	observationID string,
	policyRev uint64,
	target approvalTarget,
	act domain.Action,
) (string, error) {
	env := approvalDigestEnvelope{
		SessionID:           sessionID,
		Epoch:               epoch,
		PrincipalID:         principalID,
		PrincipalRole:       principalRole,
		ActionID:            actionID,
		ObservationID:       observationID,
		PolicyRevision:      policyRev,
		TargetWindowID:      target.Window.WindowID,
		TargetPID:           target.Window.PID,
		TargetProcStartNano: target.Window.ProcessStartUnixNano,
		DisplayRevision:     target.DisplayRevision,
		TargetRevision:      target.TargetRevision,
		TargetRegionDigest:  target.RegionDigest,
		Action:              act,
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
