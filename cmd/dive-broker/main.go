package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/jpeg"
	"log/slog"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/web-casa/divemakeup/internal/broker"
	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/executor"
	"github.com/web-casa/divemakeup/internal/ipc"
	"github.com/web-casa/divemakeup/internal/platform/observe"
	"github.com/web-casa/divemakeup/internal/platform/takeover"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
	"github.com/web-casa/divemakeup/internal/store"
	"github.com/web-casa/divemakeup/internal/telemetry"
)

const (
	defaultTargetDigestHalfSizePx = 48

	approvalMinAllowedDim    = 100.0
	approvalMaxAllowedWidth  = 680.0
	approvalMaxAllowedHeight = 520.0
	approvalPadX             = 10.0
	approvalPadUniform       = 10.0
	approvalPadTopClientOnly = 40.0
	approvalPadBottomClient  = 12.0
	approvalClientOnlyMaxH   = 290.0
	approvalMaxCoordAbs      = 1_000_000.0
)

func displayTransformsFromInfo(displays []domain.DisplayInfo) []domain.DisplayTransform {
	if len(displays) == 0 {
		return nil
	}
	out := make([]domain.DisplayTransform, 0, len(displays))
	for _, d := range displays {
		out = append(out, domain.DisplayTransform{
			DisplayID:       d.ID,
			IsPrimaryActive: d.IsPrimary,
			PhysicalBounds:  d.PhysicalBounds,
			LogicalBounds:   d.LogicalBounds,
			ScaleFactor:     d.ScaleFactor,
			RotationDegrees: d.RotationDegrees,
		})
	}
	return out
}

func padApprovalLogicalRect(r domain.Rect) domain.Rect {
	padTop := approvalPadUniform
	padBottom := approvalPadUniform
	if r.Height <= approvalClientOnlyMaxH {
		padTop = approvalPadTopClientOnly
		padBottom = approvalPadBottomClient
	}
	return domain.Rect{
		X:      r.X - approvalPadX,
		Y:      r.Y - padTop,
		Width:  r.Width + 2*approvalPadX,
		Height: r.Height + padTop + padBottom,
	}
}

func rectsIntersectOpen(a, b domain.Rect) bool {
	return a.X < b.X+b.Width &&
		b.X < a.X+a.Width &&
		a.Y < b.Y+b.Height &&
		b.Y < a.Y+a.Height
}

// mapLogicalApprovalRectToWatcherSpace converts outer approval window bounds reported in screen
// DIPs (from MyGo Window.Bounds) into the host OS takeover watcher's raw mouse-click coordinate
// space (logical DIPs on macOS/Linux; physical desktop pixels on Windows).
// Invalid or oversized rects fail closed by returning a zero domain.Rect{}.
func mapLogicalApprovalRectToWatcherSpace(logicalRect domain.Rect, tiles []domain.DisplayTransform, goos string) domain.Rect {
	if !logicalRect.Valid() ||
		math.Abs(logicalRect.X) > approvalMaxCoordAbs || math.Abs(logicalRect.Y) > approvalMaxCoordAbs ||
		logicalRect.Width < approvalMinAllowedDim || logicalRect.Width > approvalMaxAllowedWidth ||
		logicalRect.Height < approvalMinAllowedDim || logicalRect.Height > approvalMaxAllowedHeight {
		return domain.Rect{}
	}
	padded := padApprovalLogicalRect(logicalRect)
	if !padded.Valid() {
		return domain.Rect{}
	}
	if !domain.DesktopUsesPhysicalCoords(goos) {
		return padded
	}
	center := domain.Point{
		X: padded.X + padded.Width/2,
		Y: padded.Y + padded.Height/2,
	}
	var matched *domain.DisplayTransform
	for i := range tiles {
		if tiles[i].LogicalBounds.Valid() && tiles[i].LogicalBounds.Contains(center) {
			matched = &tiles[i]
			break
		}
	}
	if matched == nil {
		for i := range tiles {
			if tiles[i].LogicalBounds.Valid() && rectsIntersectOpen(padded, tiles[i].LogicalBounds) {
				matched = &tiles[i]
				break
			}
		}
	}
	if matched == nil {
		for i := range tiles {
			if tiles[i].IsPrimaryActive && (tiles[i].LogicalBounds.Valid() || (tiles[i].ScaleFactor > 0 && !math.IsNaN(tiles[i].ScaleFactor) && !math.IsInf(tiles[i].ScaleFactor, 0))) {
				matched = &tiles[i]
				break
			}
		}
	}
	if matched == nil {
		for i := range tiles {
			if tiles[i].LogicalBounds.Valid() || (tiles[i].ScaleFactor > 0 && !math.IsNaN(tiles[i].ScaleFactor) && !math.IsInf(tiles[i].ScaleFactor, 0)) {
				matched = &tiles[i]
				break
			}
		}
	}
	if matched == nil {
		return padded
	}
	scaleX := matched.ScaleFactor
	if math.IsNaN(scaleX) || math.IsInf(scaleX, 0) || scaleX <= 0 {
		scaleX = 1.0
	}
	scaleY := scaleX
	if matched.LogicalBounds.Valid() && matched.PhysicalBounds.Valid() {
		sx := matched.PhysicalBounds.Width / matched.LogicalBounds.Width
		sy := matched.PhysicalBounds.Height / matched.LogicalBounds.Height
		if !math.IsNaN(sx) && !math.IsInf(sx, 0) && sx > 0 && !math.IsNaN(sy) && !math.IsInf(sy, 0) && sy > 0 {
			scaleX = sx
			scaleY = sy
		}
		out := domain.Rect{
			X:      matched.PhysicalBounds.X + (padded.X-matched.LogicalBounds.X)*scaleX,
			Y:      matched.PhysicalBounds.Y + (padded.Y-matched.LogicalBounds.Y)*scaleY,
			Width:  padded.Width * scaleX,
			Height: padded.Height * scaleY,
		}
		if !out.Valid() {
			return domain.Rect{}
		}
		return out
	}
	out := domain.Rect{
		X:      padded.X * scaleX,
		Y:      padded.Y * scaleY,
		Width:  padded.Width * scaleX,
		Height: padded.Height * scaleY,
	}
	if !out.Valid() {
		return domain.Rect{}
	}
	return out
}

func actionHasTargetPoint(act domain.Action) bool {
	switch act.Kind {
	case domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick,
		domain.ActionDrag, domain.ActionMove:
		return act.TargetPoint.Valid()
	default:
		// ActionScroll always uses the full-frame digest so coordinate-less scrolls resolved
		// once inside SafetyBroker.Propose never switch digest modes between Propose and Dispatch.
		return false
	}
}

func pointInImageBounds(pt domain.Point, b image.Rectangle) bool {
	return pt.X >= float64(b.Min.X) && pt.X < float64(b.Max.X) &&
		pt.Y >= float64(b.Min.Y) && pt.Y < float64(b.Max.Y)
}

func resolveImageTargetPoint(p domain.ActionProposal, snap domain.ObservationSnapshot, bounds image.Rectangle) (domain.Point, string, bool) {
	return resolveImageTargetPointForSpace(p, snap, bounds, domain.DesktopUsesPhysicalCoords(runtime.GOOS))
}

func resolveImageTargetPointForSpace(p domain.ActionProposal, snap domain.ObservationSnapshot, bounds image.Rectangle, physicalSpace bool) (domain.Point, string, bool) {
	pt := p.Action.TargetPoint
	if !pt.Valid() {
		return domain.Point{}, "", false
	}
	if len(snap.Layout.Tiles) > 0 {
		if snap.Layout.Validate() != nil {
			return domain.Point{}, "", false
		}
		if d := strings.TrimSpace(p.Action.DisplayID); d != "" {
			for _, tile := range snap.Layout.Tiles {
				if tile.DisplayID != d {
					continue
				}
				if !tile.ContainsDesktopPoint(pt, physicalSpace) {
					return domain.Point{}, "", false
				}
				mapped, err := snap.Layout.MapDesktopPointToModel(d, pt, physicalSpace)
				if err == nil && pointInImageBounds(mapped, bounds) {
					return mapped, d, true
				}
				return domain.Point{}, "", false
			}
			return domain.Point{}, "", false
		}
		for _, tile := range snap.Layout.Tiles {
			if !tile.ContainsDesktopPoint(pt, physicalSpace) {
				continue
			}
			mapped, err := snap.Layout.MapDesktopPointToModel(tile.DisplayID, pt, physicalSpace)
			if err == nil && pointInImageBounds(mapped, bounds) {
				return mapped, tile.DisplayID, true
			}
		}
		return domain.Point{}, "", false
	}
	if pointInImageBounds(pt, bounds) {
		return pt, strings.TrimSpace(p.Action.DisplayID), true
	}
	return domain.Point{}, "", false
}

// computeStructuralWindowDigest hashes immutable window/topology identity metadata so
// non-pointer actions fail closed on window/PID/bounds/display drift without false
// rejections from 1s menu-bar clock ticks, blinking carets, or approval focus bounces.
func computeStructuralWindowDigest(snap domain.ObservationSnapshot) string {
	w := snap.ActiveWindow
	raw := fmt.Sprintf("win-struct:v1|disp=%d|wid=%s|pid=%d|pstart=%d|app=%s|bounds=%v",
		snap.DisplayRevision,
		w.WindowID, w.PID, w.ProcessStartUnixNano, w.AppID, w.Bounds)
	sum := sha256.Sum256([]byte(raw))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// computeSnapshotTargetDigest hashes a local ±48px patch around the action target inside the
// decoded JPEG for targeted pointer actions (falling back strictly to the full-frame pixel digest
// if JPEG decoding or mapping fails — never to pixel-blind structural metadata), and uses the
// deterministic structural target window digest strictly for non-pointer actions.
func computeSnapshotTargetDigest(p domain.ActionProposal, snap domain.ObservationSnapshot) string {
	return computeSnapshotTargetDigestForSpace(p, snap, domain.DesktopUsesPhysicalCoords(runtime.GOOS))
}

func computeSnapshotTargetDigestForSpace(p domain.ActionProposal, snap domain.ObservationSnapshot, physicalSpace bool) string {
	if actionHasTargetPoint(p.Action) {
		if len(snap.EncodedJPEG) > 0 {
			if img, err := jpeg.Decode(bytes.NewReader(snap.EncodedJPEG)); err == nil && img != nil {
				if targetPx, displayID, ok := resolveImageTargetPointForSpace(p, snap, img.Bounds(), physicalSpace); ok {
					if dig := privacy.ComputeScopedTargetDigest(img, displayID, snap.ActiveWindow, snap.TargetRevision, targetPx, defaultTargetDigestHalfSizePx); dig != "" {
						return dig
					}
				}
			}
		}
		return broker.ComputeFrameDigest(snap.EncodedJPEG)
	}
	return computeStructuralWindowDigest(snap)
}

type brokerExcludeTracker struct {
	mu          sync.Mutex
	launcherPID int
	uiPID       int
	approvalPID int
}

func (t *brokerExcludeTracker) updateAndSync(fn func(*brokerExcludeTracker), apply func([]int)) []int {
	t.mu.Lock()
	defer t.mu.Unlock()
	if fn != nil {
		fn(t)
	}
	pids := t.pidsLocked()
	if apply != nil {
		apply(pids)
	}
	return pids
}

func (t *brokerExcludeTracker) setLauncherAndUI(launcherPID, uiPID int, apply func([]int)) []int {
	return t.updateAndSync(func(tr *brokerExcludeTracker) {
		if launcherPID > 0 {
			tr.launcherPID = launcherPID
		}
		if uiPID > 0 {
			tr.uiPID = uiPID
		}
	}, apply)
}

func (t *brokerExcludeTracker) setUIPID(uiPID int, apply func([]int)) []int {
	return t.updateAndSync(func(tr *brokerExcludeTracker) {
		if uiPID > 0 {
			tr.uiPID = uiPID
		}
	}, apply)
}

func (t *brokerExcludeTracker) setApprovalPID(approvalPID int, apply func([]int)) []int {
	return t.updateAndSync(func(tr *brokerExcludeTracker) {
		if approvalPID > 0 {
			tr.approvalPID = approvalPID
		} else {
			tr.approvalPID = 0
		}
	}, apply)
}

func (t *brokerExcludeTracker) clearApprovalPIDIfMatch(pid int, apply func([]int)) []int {
	return t.updateAndSync(func(tr *brokerExcludeTracker) {
		if pid <= 0 || tr.approvalPID == pid {
			tr.approvalPID = 0
		}
	}, apply)
}

func (t *brokerExcludeTracker) pidsLocked() []int {
	out := make([]int, 0, 3)
	for _, pid := range []int{t.launcherPID, t.uiPID, t.approvalPID} {
		if pid > 0 && !slices.Contains(out, pid) {
			out = append(out, pid)
		}
	}
	return out
}

func shouldHandleTakeoverSignal(sig ports.TakeoverSignal, hasActiveWork bool) bool {
	if sig.Reason == domain.RevokeEscPause || sig.Reason == domain.RevokeEscTerminate {
		return true
	}
	return hasActiveWork
}

// smokeNoopExecutor is strictly for M0 structural smoke checks — it performs NO OS input injection.
type smokeNoopExecutor struct{}

func (smokeNoopExecutor) Execute(_ context.Context, _ domain.Action) (domain.Outcome, error) {
	return domain.OutcomeVerified, nil
}
func (smokeNoopExecutor) ReleaseKey(string) error    { return nil }
func (smokeNoopExecutor) ReleaseButton(string) error { return nil }

func smokeVerifier(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
	return domain.ObservationSnapshot{
		ObservationID: p.ObservationID,
		SessionID:     p.SessionID,
		Epoch:         p.Epoch,
		CapturedAt:    time.Now(),
		ActiveWindow: domain.WindowIdentity{
			WindowID:             "smoke-win",
			PID:                  os.Getpid(),
			ProcessStartUnixNano: 1,
			AppID:                "divemakeup.smoke",
			Title:                "M0 Smoke",
			Integrity:            domain.IntegrityMedium,
		},
	}, nil
}

func mintRandomSourceTag() (uint64, error) {
	var b [8]byte
	for i := 0; i < 4; i++ {
		if _, err := rand.Read(b[:]); err != nil {
			return 0, fmt.Errorf("broker: CSPRNG unavailable for takeover source tag: %w", err)
		}
		if tag := binary.LittleEndian.Uint64(b[:]); tag != 0 {
			return tag, nil
		}
	}
	return 0, fmt.Errorf("broker: CSPRNG generated zero source tag repeatedly")
}

func runHardwareProbe(logger *slog.Logger, extraExcludePID int, probeFrames int) int {
	if probeFrames < 1 {
		probeFrames = 1
	}
	if probeFrames > 10 {
		probeFrames = 10
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(6+probeFrames*2)*time.Second)
	defer cancel()

	var excludePIDs []int
	if extraExcludePID > 0 {
		excludePIDs = []int{extraExcludePID}
	}
	obs := observe.New(observe.Options{ExcludePIDs: excludePIDs})
	defer obs.Close()
	rep := obs.Probe(ctx, "m0-probe", 1)
	if rep.Err != "" {
		rep.Err = telemetry.RedactString(rep.Err)
	}

	type warmFrameMetric struct {
		TotalMS            float64 `json:"total_ms"`
		BackendCaptureMS   float64 `json:"backend_capture_ms"`
		PrivacyComposeMS   float64 `json:"privacy_compose_ms"`
		EncodedBytes       int     `json:"encoded_bytes"`
		NonBlackPixelRatio float64 `json:"non_black_pixel_ratio"`
	}
	var warmFrameDurationsMS []float64
	var warmMetrics []warmFrameMetric
	if rep.Err == "" && probeFrames > 1 {
		warmFrameDurationsMS = make([]float64, 0, probeFrames-1)
		warmMetrics = make([]warmFrameMetric, 0, probeFrames-1)
		for i := 2; i <= probeFrames; i++ {
			wrep := obs.Probe(ctx, "m0-probe", uint64(i))
			elapsedMS := float64(wrep.CaptureDuration.Microseconds()) / 1000.0
			warmFrameDurationsMS = append(warmFrameDurationsMS, elapsedMS)
			warmMetrics = append(warmMetrics, warmFrameMetric{
				TotalMS:            elapsedMS,
				BackendCaptureMS:   wrep.BackendCaptureMS,
				PrivacyComposeMS:   wrep.PrivacyComposeMS,
				EncodedBytes:       wrep.EncodedBytes,
				NonBlackPixelRatio: wrep.NonBlackPixelRatio,
			})
			if wrep.Err != "" {
				rep.Err = telemetry.RedactString(wrep.Err)
				break
			}
		}
	}

	watcher := takeover.New(takeover.Options{})
	watchCtx, watchCancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	watchErr := watcher.Start(watchCtx, func(_ ports.TakeoverSignal) {})
	var watchHealthy bool
	var beats uint64
	if watchErr == nil {
		// Verify sustained periodic heartbeats (not just the initial startup beat) before stopping.
		deadline := time.Now().Add(650 * time.Millisecond)
		for time.Now().Before(deadline) {
			if watcher.BeatCount() >= 2 {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		watchHealthy = watcher.Healthy()
		beats = watcher.BeatCount()
	}
	watchCancel()
	watcher.Wait()

	type probeOutput struct {
		Observe              observe.ProbeReport `json:"observe"`
		WarmFrameDurationsMS []float64           `json:"warm_frame_durations_ms,omitempty"`
		WarmFrameMetrics     []warmFrameMetric   `json:"warm_frame_metrics,omitempty"`
		TakeoverHealthy      bool                `json:"takeover_healthy"`
		TakeoverBeats        uint64              `json:"takeover_beats"`
		TakeoverErr          string              `json:"takeover_err,omitempty"`
	}
	out := probeOutput{
		Observe:              rep,
		WarmFrameDurationsMS: warmFrameDurationsMS,
		WarmFrameMetrics:     warmMetrics,
		TakeoverHealthy:      watchHealthy,
		TakeoverBeats:        beats,
	}
	if watchErr != nil {
		out.TakeoverErr = telemetry.RedactString(watchErr.Error())
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		logger.Error("encode probe report failed", "err", err)
		return 1
	}
	// Fail-closed exit status: BOTH observation and sustained takeover monitoring MUST succeed.
	if rep.Err != "" || watchErr != nil || !watchHealthy || beats < 2 {
		return 1
	}
	return 0
}

func resolveBrokerBinDir() (string, error) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return "", fmt.Errorf("broker: resolve executable path: %w", err)
	}
	if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil && resolved != "" {
		exe = resolved
	}
	return filepath.Clean(filepath.Dir(exe)), nil
}

func parseApprovalTierFlag(raw string) (broker.ApprovalTier, error) {
	switch broker.ApprovalTier(strings.TrimSpace(raw)) {
	case broker.ApprovalTierStandard:
		return broker.ApprovalTierStandard, nil
	case broker.ApprovalTierStrict:
		return broker.ApprovalTierStrict, nil
	case broker.ApprovalTierRelaxedSafe:
		return broker.ApprovalTierRelaxedSafe, nil
	case broker.ApprovalTierFullAuto:
		return broker.ApprovalTierFullAuto, nil
	default:
		return "", broker.ErrInvalidApprovalTier
	}
}

func isPrivilegedApprovalTier(tier broker.ApprovalTier) bool {
	return tier == broker.ApprovalTierRelaxedSafe || tier == broker.ApprovalTierFullAuto
}

func safetyModeFromTier(tier broker.ApprovalTier) string {
	switch tier {
	case broker.ApprovalTierFullAuto:
		return "full_auto"
	case broker.ApprovalTierRelaxedSafe:
		return "relaxed_safe"
	default:
		return "standard"
	}
}

func safetyModeFromConfig(cfg config.Config) string {
	if cfg.Execution.EffectiveStartupMode() == config.ExecutionModeReadOnly {
		return "read_only"
	}
	switch cfg.Execution.EffectiveApprovalTier() {
	case config.ApprovalPolicyFullAuto:
		return "full_auto"
	case config.ApprovalPolicyRelaxedSafe:
		return "relaxed_safe"
	default:
		return "standard"
	}
}

func brokerTierFromConfig(cfg config.Config) broker.ApprovalTier {
	if cfg.Execution.EffectiveStartupMode() == config.ExecutionModeReadOnly {
		return broker.ApprovalTierStandard
	}
	switch cfg.Execution.EffectiveApprovalTier() {
	case config.ApprovalPolicyFullAuto:
		return broker.ApprovalTierFullAuto
	case config.ApprovalPolicyRelaxedSafe:
		return broker.ApprovalTierRelaxedSafe
	case config.ApprovalPolicyStrict:
		return broker.ApprovalTierStrict
	default:
		return broker.ApprovalTierStandard
	}
}

func runServeDaemon(logger *slog.Logger, socketPath, sessionID, dbPath, ledgerPath, configPath string, stdinBootstrap bool, approvalTier broker.ApprovalTier) int {
	if _, err := parseApprovalTierFlag(string(approvalTier)); err != nil {
		logger.Error("fail-closed: invalid approval tier", "tier", approvalTier, "err", err)
		return 1
	}
	if isPrivilegedApprovalTier(approvalTier) && !stdinBootstrap {
		logger.Error("fail-closed: -approval-tier=relaxed_safe|full_auto is permitted only with -serve and -launcher-stdin-bootstrap=true")
		return 1
	}
	binDir, err := resolveBrokerBinDir()
	if err != nil {
		logger.Error("fail-closed: cannot resolve trusted sibling binary dir", "err", err)
		return 1
	}

	// Codex P0-03: Validate inherited launcher bootstrap + parent PID + exact dive-launcher basename
	// BEFORE opening SQLite, binding any IPC socket, or starting OS monitors!
	var boot ipc.LauncherBootstrap
	var bootSecret []byte
	if stdinBootstrap {
		var bErr error
		boot, bootSecret, bErr = ipc.ReadBootstrapFromReader(os.Stdin)
		if bErr != nil {
			logger.Error("fail-closed: read inherited launcher bootstrap failed", "err", bErr)
			return 1
		}
		defer clear(bootSecret)
		ppid, pErr := actualParentPID()
		if pErr != nil || ppid != boot.LauncherPID {
			logger.Error("fail-closed: bootstrap launcher PID does not match actual OS parent PID", "claimed", boot.LauncherPID, "ppid", ppid, "err", pErr)
			return 1
		}
		canonLauncher, lErr := filepath.EvalSymlinks(boot.LauncherBinary)
		if lErr != nil || filepath.Clean(filepath.Dir(canonLauncher)) != binDir {
			logger.Error("fail-closed: bootstrap launcher binary outside trusted sibling dir")
			return 1
		}
		base := filepath.Base(canonLauncher)
		if (runtime.GOOS == "windows" && !strings.EqualFold(base, "dive-launcher.exe")) ||
			(runtime.GOOS != "windows" && base != "dive-launcher") {
			logger.Error("fail-closed: bootstrap binary is not dive-launcher", "base", base)
			return 1
		}
	}

	cfgDir, err := os.UserConfigDir()
	if err != nil || cfgDir == "" {
		logger.Error("fail-closed: cannot resolve user config directory for durable state", "err", err)
		return 1
	}
	var ownSocketDir string
	if socketPath == "" {
		// Codex P1-05: Always use a dedicated private subdir, never OS TempDir root.
		sDir, mErr := os.MkdirTemp("", "dv-b-")
		if mErr != nil {
			logger.Error("fail-closed: create private broker socket dir failed", "err", mErr)
			return 1
		}
		if runtime.GOOS != "windows" && ipc.ValidateSocketPath(filepath.Join(sDir, "b.sock")) != nil {
			_ = os.RemoveAll(sDir)
			sDir, mErr = os.MkdirTemp("/tmp", "dv-b-")
			if mErr != nil {
				logger.Error("fail-closed: create fallback /tmp broker socket dir failed", "err", mErr)
				return 1
			}
		}
		ownSocketDir = sDir
		defer func() { _ = os.RemoveAll(ownSocketDir) }()
		socketPath = filepath.Join(sDir, "b.sock")
	}
	if dbPath == "" {
		dbPath = filepath.Join(cfgDir, "DiveMakeup", "state", "divemakeup.db")
	}
	if sessionID == "" {
		sessionID = fmt.Sprintf("broker-%d", time.Now().Unix())
	}

	// Pass empty instanceID so store.Open ALWAYS mints a unique CSPRNG fencing ID independent of sessionID (Codex P1-9, Pi P1-3).
	taskStore, err := store.Open(dbPath, "")
	if err != nil {
		logger.Error("fail-closed: open authoritative SQLite WAL store failed", "err", err)
		return 1
	}
	defer func() { _ = taskStore.Close() }()
	if recovered, rErr := taskStore.RecoverInterruptedTasks(context.Background()); rErr != nil {
		logger.Error("fail-closed: fenced recovery of interrupted tasks failed", "err", rErr)
		return 1
	} else if recovered > 0 {
		logger.Warn("recovered interrupted tasks from previous broker instance (paused for user resume)", "count", recovered)
	}

	sourceTag, err := mintRandomSourceTag()
	if err != nil {
		logger.Error("fail-closed: cannot mint CSPRNG source tag", "err", err)
		return 1
	}
	epochs := domain.NewEpochController()
	ledger := broker.NewInputLedger(sessionID, epochs.Current(), ledgerPath)
	rec := telemetry.NewRecorder(1024)
	obs := observe.New(observe.Options{})
	obs.SetAllowSensitiveCapture(approvalTier == broker.ApprovalTierFullAuto)
	defer obs.Close()
	// Dedicated observer with NO extra excluded PIDs so WindowLock sees Dive Makeup's own UI/approval
	// windows when they are foreground and rejects locking onto them via isSelfPID.
	lockObs := observe.New(observe.Options{})
	defer lockObs.Close()

	var (
		liveLang       atomic.Value
		liveSafetyMode atomic.Value
		liveDaemon     atomic.Pointer[broker.Daemon]
		cfgModMu       sync.Mutex
		lastCfgMod     time.Time
		cfgStore       *config.Store
	)
	liveLang.Store("")
	liveSafetyMode.Store(safetyModeFromTier(approvalTier))
	if cs, csErr := config.NewStore(configPath); csErr == nil {
		cfgStore = cs
		if loadRes, loadErr := cs.Load(); loadErr == nil {
			if norm := config.NormalizeLanguageCode(loadRes.Config.UI.Language); norm != "" {
				liveLang.Store(norm)
			}
		}
		if fi, stErr := os.Stat(cs.Path()); stErr == nil {
			lastCfgMod = fi.ModTime()
		}
	}

	var excludeTracker brokerExcludeTracker
	syncExcludedPIDs := func(pids []int) {
		obs.SetExtraExcludePIDs(pids)
		if d := liveDaemon.Load(); d != nil {
			d.Broker().SetSelfPIDs(pids)
		}
	}
	if stdinBootstrap {
		excludeTracker.setLauncherAndUI(boot.LauncherPID, boot.UIPID, syncExcludedPIDs)
	}

	var watcher *takeover.Watcher
	var layoutMu sync.RWMutex
	var lastTiles []domain.DisplayTransform
	exec := executor.New(executor.Options{
		SourceTag: sourceTag,
		OnAutomationState: func(active bool) {
			if watcher != nil {
				watcher.SetAutomationActive(active)
			}
		},
		IsUserMouseButtonHeld: func() bool {
			return watcher != nil && watcher.IsMouseButtonHeld()
		},
	})

	liveVerifier := func(ctx context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
		if d := liveDaemon.Load(); d != nil {
			if d.Broker().IsReadOnlyLocked() {
				obs.SetAllowSensitiveCapture(false)
				liveSafetyMode.Store("read_only")
			} else {
				t := d.Broker().ApprovalTier()
				obs.SetAllowSensitiveCapture(t == broker.ApprovalTierFullAuto)
				liveSafetyMode.Store(safetyModeFromTier(t))
			}
		}
		capReq := ports.CaptureRequest{
			SessionID: p.SessionID,
			Epoch:     p.Epoch,
			ShareMode: domain.ShareFollowActive,
		}
		if p.Action.DisplayID != "" {
			capReq.ShareMode = domain.SharePinnedDisplay
			capReq.AuthorizedDisplayIDs = []string{p.Action.DisplayID}
		}
		var (
			snap domain.ObservationSnapshot
			err  error
		)
		if actionHasTargetPoint(p.Action) {
			snap, err = obs.Capture(ctx, capReq)
		} else {
			// Structural non-pointer-patch actions (scroll, text, hotkey, press, open_url, open_app,
			// focus_window) use computeStructuralWindowDigest without touching raw screen pixels,
			// avoiding duplicate ScreenCaptureKit/DXGI stalls while enforcing 100% of target/privacy gates.
			snap, err = obs.CaptureMetadata(ctx, capReq)
		}
		if err != nil {
			return domain.ObservationSnapshot{}, err
		}
		if snap.ObservationID == "" {
			snap.ObservationID = fmt.Sprintf("obs-%d", time.Now().UnixNano())
		}
		if p.Action.Kind == domain.ActionFocusWindow && strings.TrimSpace(p.Action.TargetWindowID) != "" {
			if targetWin, lErr := obs.LookupWindow(ctx, p.Action.TargetWindowID); lErr == nil {
				snap.FocusTargetWindow = &targetWin
			}
		}
		if len(snap.Layout.Tiles) > 0 {
			tilesCopy := slices.Clone(snap.Layout.Tiles)
			layoutMu.Lock()
			lastTiles = tilesCopy
			layoutMu.Unlock()
		}
		snap.TargetRegionDigest = computeSnapshotTargetDigest(p, snap)
		return snap, nil
	}

	windowLockObserver := func(ctx context.Context) (domain.ObservationSnapshot, error) {
		win, err := lockObs.ActiveWindow(ctx, 0)
		if err != nil {
			return domain.ObservationSnapshot{}, err
		}
		return domain.ObservationSnapshot{
			SessionID:       sessionID,
			Epoch:           epochs.Current(),
			DisplayRevision: obs.DisplayRevision(),
			TargetRevision:  obs.TargetRevision(),
			CapturedAt:      time.Now(),
			ActiveWindow:    win,
		}, nil
	}

	brokerObserver := func(ctx context.Context, includeImage bool, _ int) (domain.ObservationSnapshot, error) {
		if d := liveDaemon.Load(); d != nil {
			if d.Broker().IsReadOnlyLocked() {
				obs.SetAllowSensitiveCapture(false)
			} else {
				obs.SetAllowSensitiveCapture(d.Broker().ApprovalTier() == broker.ApprovalTierFullAuto)
			}
		}
		capReq := ports.CaptureRequest{
			SessionID: sessionID,
			Epoch:     epochs.Current(),
			ShareMode: domain.ShareFollowActive,
		}
		if !includeImage {
			return obs.CaptureMetadata(ctx, capReq)
		}
		return obs.Capture(ctx, capReq)
	}

	ctx, stopSig := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSig()

	daemon, err := broker.NewDaemon(broker.DaemonConfig{
		SocketPath:    socketPath,
		Store:         taskStore,
		AllowedBinDir: binDir,
		TicketDir:     filepath.Join(filepath.Dir(socketPath), "t"),
		BrokerConfig: broker.Config{
			SessionID:              sessionID,
			Epochs:                 epochs,
			Ledger:                 ledger,
			Executor:               exec,
			Verifier:               liveVerifier,
			WindowLockObserver:     windowLockObserver,
			ObserverFn:             brokerObserver,
			PreDispatchSettleDelay: 35 * time.Millisecond, // Pi Shard 1 P1-1: single-capture JPEG patch verification active in production.
			PostApprovalFocusWait:  broker.DefaultPostApprovalFocusWait,
			Telemetry:              rec,
			RelaxedApproval:        approvalTier == broker.ApprovalTierRelaxedSafe || approvalTier == broker.ApprovalTierFullAuto,
			LockdownModeEnabled:    executor.DetectDarwinLockdownMode(),
			CurrentLangFn: func() string {
				if v, ok := liveLang.Load().(string); ok {
					return v
				}
				return ""
			},
			CurrentSafetyModeFn: func() string {
				if v, ok := liveSafetyMode.Load().(string); ok && v != "" {
					return v
				}
				return safetyModeFromTier(approvalTier)
			},
			OnSafetyModeChange: func(mode string) error {
				norm := strings.ToLower(strings.TrimSpace(mode))
				switch norm {
				case "full_auto", "relaxed_safe", "standard", "read_only":
				default:
					return broker.ErrInvalidApprovalTier
				}
				if cfgStore != nil {
					loadRes, loadErr := cfgStore.Load()
					if loadErr != nil {
						logger.Warn("safety mode change: load config failed", "mode", norm, "err", loadErr)
						return loadErr
					}
					cfg := loadRes.Config
					switch norm {
					case "full_auto":
						cfg.Execution.StartupMode = config.ExecutionModeAuto
						cfg.Execution.ApprovalTier = config.ApprovalPolicyFullAuto
					case "relaxed_safe":
						cfg.Execution.StartupMode = config.ExecutionModeAuto
						cfg.Execution.ApprovalTier = config.ApprovalPolicyRelaxedSafe
					case "standard":
						cfg.Execution.StartupMode = config.ExecutionModeApproval
						cfg.Execution.ApprovalTier = config.ApprovalPolicyStandard
					case "read_only":
						cfg.Execution.StartupMode = config.ExecutionModeReadOnly
						if cfg.Execution.ApprovalTier == config.ApprovalPolicyFullAuto {
							cfg.Execution.ApprovalTier = config.ApprovalPolicyRelaxedSafe
						}
					}
					if saveErr := cfgStore.Save(cfg); saveErr != nil {
						logger.Warn("safety mode change: save config failed", "mode", norm, "err", saveErr)
						if norm == "read_only" {
							obs.SetAllowSensitiveCapture(false)
							liveSafetyMode.Store(norm)
						}
						return saveErr
					}
					if fi, stErr := os.Stat(cfgStore.Path()); stErr == nil {
						cfgModMu.Lock()
						lastCfgMod = fi.ModTime()
						cfgModMu.Unlock()
					}
				}
				obs.SetAllowSensitiveCapture(norm == "full_auto")
				liveSafetyMode.Store(norm)
				return nil
			},
		},
		OnApprovalStart: func(ttl time.Duration) {
			if watcher != nil {
				// Fail closed until cmd/dive-approval reports its real outer window bounds
				// right before showing the dialog.
				watcher.SetApprovalWindowRect(domain.Rect{})
				watcher.SetApprovalInProgress(ttl)
			}
		},
		OnApprovalBounds: func(logicalBounds domain.Rect) {
			if watcher == nil {
				return
			}
			var tiles []domain.DisplayTransform
			if domain.DesktopUsesPhysicalCoords(runtime.GOOS) {
				// Prefer live display enumeration on Windows so DPI/monitor changes take effect immediately;
				// fall back to last captured layout tiles if Displays fails.
				dCtx, dCancel := context.WithTimeout(ctx, 200*time.Millisecond)
				if displays, dErr := obs.Displays(dCtx); dErr == nil && len(displays) > 0 {
					tiles = displayTransformsFromInfo(displays)
				}
				dCancel()
				if len(tiles) == 0 {
					layoutMu.RLock()
					tiles = slices.Clone(lastTiles)
					layoutMu.RUnlock()
				}
			}
			if watcherRect := mapLogicalApprovalRectToWatcherSpace(logicalBounds, tiles, runtime.GOOS); watcherRect.Valid() {
				watcher.SetApprovalWindowRect(watcherRect)
			}
		},
		OnApprovalEnd: func() {
			if watcher != nil {
				watcher.ClearApprovalInProgress()
			}
		},
		OnApprovalConnected: func(pid int) {
			// Codex P1-25: exclude isolated dive-approval alongside dive-launcher and dive UI.
			if pid > 0 {
				excludeTracker.setApprovalPID(pid, syncExcludedPIDs)
			}
		},
		OnApprovalDisconnect: func(pid int) {
			// Clear ONLY approvalPID when it matches the disconnecting peer; keep LauncherPID and UIPID excluded.
			excludeTracker.clearApprovalPIDIfMatch(pid, syncExcludedPIDs)
		},
		OnUIPIDUpdated: func(pid int) {
			if pid > 0 {
				excludeTracker.setUIPID(pid, syncExcludedPIDs)
			}
		},
		OnShutdown: func() {
			stopSig()
		},
	})
	if err != nil {
		logger.Error("failed to start broker daemon", "err", err)
		return 1
	}
	liveDaemon.Store(daemon)
	if stdinBootstrap {
		daemon.Broker().SetSelfPIDs(excludeTracker.setLauncherAndUI(boot.LauncherPID, boot.UIPID, nil))
	}
	defer func() { _ = daemon.Close() }()
	if err := daemon.Broker().SetApprovalTier(approvalTier); err != nil {
		logger.Error("fail-closed: apply approval tier failed", "tier", approvalTier, "err", err)
		return 1
	}

	if stdinBootstrap {
		if err := daemon.RegisterLauncherBootstrap(boot, bootSecret); err != nil {
			logger.Error("fail-closed: register launcher bootstrap failed", "err", err)
			return 1
		}
		clear(bootSecret)
		logger.Info("registered sole verified RoleLauncher via inherited pipe", "launcher_pid", boot.LauncherPID)
		// Codex P1-16: Fail-closed initial connect watchdog so broker exits cleanly if launcher crashes before dialing.
		go func() {
			timer := time.NewTimer(30 * time.Second)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				if !daemon.LauncherConnected() {
					logger.Error("fail-closed: RoleLauncher never authenticated within 30s; shutting down broker")
					stopSig()
				}
			}
		}()
	}

	// Fail-closed startup: Takeover monitor MUST start healthy before SafetyBroker unlocks writes.
	watcher = takeover.New(takeover.Options{
		ExpectedSourceTag: sourceTag,
		OnHealthChange: func(healthy bool) {
			daemon.Broker().SetTakeoverMonitorHealthy(healthy)
			if !healthy {
				logger.Warn("takeover monitor degraded; write execution locked fail-closed")
			}
		},
	})
	// Default to Opensky-style mouse coexistence mode in production daemon, then sync user config
	// (including GentleMouseDeadZonePx, live MouseTakeoverMode, language, and execution tier changes).
	watcher.SetMouseMode(takeover.MouseModeCoexist)
	if cfgStore != nil {
		applyBrokerCfg := func(syncTier bool) bool {
			loadRes, loadErr := cfgStore.Load()
			if loadErr != nil {
				logger.Warn("broker config reload failed; retrying on next poll", "err", loadErr)
				return false
			}
			watcher.SetMouseMode(takeover.ParseMouseMode(loadRes.Config.UI.EffectiveMouseTakeoverMode()))
			if loadRes.Config.UI.GentleMouseDeadZonePx > 0 {
				watcher.SetGentleMouseDeadZone(float64(loadRes.Config.UI.GentleMouseDeadZonePx), takeover.MaxGentleMouseDeadZoneDur)
			} else {
				watcher.SetGentleMouseDeadZone(0, 0)
			}
			if norm := config.NormalizeLanguageCode(loadRes.Config.UI.Language); norm != "" {
				liveLang.Store(norm)
			}
			if syncTier {
				nextMode := safetyModeFromConfig(loadRes.Config)
				nextTier := brokerTierFromConfig(loadRes.Config)
				liveSafetyMode.Store(nextMode)
				obs.SetAllowSensitiveCapture(nextMode == "full_auto")
				if nextTier != daemon.Broker().ApprovalTier() {
					if err := daemon.Broker().SetApprovalTier(nextTier); err != nil {
						logger.Warn("broker config reload: update approval tier failed", "tier", nextTier, "err", err)
						return false
					}
				}
				daemon.Broker().SetReadOnlyLocked(nextMode == "read_only")
			}
			return true
		}
		if fi, stErr := os.Stat(cfgStore.Path()); stErr == nil {
			if applyBrokerCfg(false) {
				cfgModMu.Lock()
				lastCfgMod = fi.ModTime()
				cfgModMu.Unlock()
			}
		} else {
			_ = applyBrokerCfg(false)
		}
		go func() {
			ticker := time.NewTicker(1500 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					fi, stErr := os.Stat(cfgStore.Path())
					if stErr != nil {
						continue
					}
					cfgModMu.Lock()
					unchanged := fi.ModTime().Equal(lastCfgMod)
					cfgModMu.Unlock()
					if unchanged {
						continue
					}
					if applyBrokerCfg(true) {
						cfgModMu.Lock()
						lastCfgMod = fi.ModTime()
						cfgModMu.Unlock()
					}
				}
			}
		}()
	}
	// Reset dead-zone baseline/window on EVERY monotonic epoch revocation (Pi Shard 1 P2-3).
	epochCh, unsubEpoch := epochs.Subscribe()
	defer unsubEpoch()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-epochCh:
				if !ok {
					return
				}
				watcher.ResetDeadZoneOnEpochChange()
			}
		}
	}()
	if err := watcher.Start(ctx, func(sig ports.TakeoverSignal) {
		if !shouldHandleTakeoverSignal(sig, daemon.Broker().HasActiveWork()) {
			return
		}
		timing := daemon.Broker().HandleTakeover(sig.Reason, sig.Detail)
		logger.Info("human takeover handled",
			"reason", sig.Reason,
			"old_epoch", timing.OldEpoch,
			"new_epoch", timing.NewEpoch,
			"t0_to_t3", timing.T0ToT3,
		)
	}); err != nil {
		logger.Error("takeover watcher failed to start (fail-closed, staying locked)", "err", err)
		return 1
	}
	defer func() {
		stopSig()
		watcher.Wait()
	}()

	logger.Info("dive-broker serving authenticated local IPC",
		"socket", daemon.Server().SocketPath(),
		"session_id", sessionID,
		"approval_tier", daemon.Broker().ApprovalTier(),
		"sqlite_version", taskStore.SQLiteVersion(),
		"pid", os.Getpid(),
	)

	<-ctx.Done()
	timing := daemon.Broker().BeginDrainAndShutdown(domain.RevokeAppShutdownUpdate, "broker shutdown")
	if timing.CleanupErr != nil {
		logger.Error("shutdown ledger cleanup failed", "err", timing.CleanupErr)
		return 1
	}
	logger.Info("dive-broker stopped cleanly", "final_epoch", timing.NewEpoch)
	return 0
}

func main() {
	smoke := flag.Bool("smoke", true, "Run M0 headless SafetyBroker smoke self-check")
	probe := flag.Bool("probe", false, "Run real-OS read-only observe & takeover probe (macOS/Windows)")
	serve := flag.Bool("serve", false, "Run M1.5 authenticated local IPC SafetyBroker daemon")
	socketPath := flag.String("socket", "", "Owner-only short AF_UNIX socket path (<=96 bytes) for -serve mode")
	dbPath := flag.String("db", "", "Owner-only SQLite WAL database path for -serve mode")
	sessionID := flag.String("session", "", "Explicit broker session ID for -serve mode")
	stdinBootstrap := flag.Bool("launcher-stdin-bootstrap", false, "Read sole RoleLauncher bootstrap secret once from inherited stdin pipe")
	approvalTier := flag.String("approval-tier", string(broker.ApprovalTierStandard), "Initial approval tier for -serve mode (standard, strict, or relaxed_safe/full_auto with -launcher-stdin-bootstrap)")
	excludePID := flag.Int("exclude-pid", 0, "Optional external GUI PID to exclude during -probe capture self-pollution verification")
	probeFrames := flag.Int("probe-frames", 1, "Number of captures (1..10) to run within one warm Observer during -probe")
	ledgerPath := flag.String("ledger-snapshot", "", "Optional path to persist InputLedger crash-recovery snapshot")
	configFlag := flag.String("config", "", "Optional path to config.json")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	parsedTier, tierErr := parseApprovalTierFlag(*approvalTier)
	if tierErr != nil {
		logger.Error("fail-closed: invalid -approval-tier value", "tier", *approvalTier, "err", tierErr)
		os.Exit(1)
	}
	if isPrivilegedApprovalTier(parsedTier) && (!*serve || !*stdinBootstrap) {
		logger.Error("fail-closed: -approval-tier=relaxed_safe|full_auto is permitted only with -serve and -launcher-stdin-bootstrap=true")
		os.Exit(1)
	}
	if *probe {
		os.Exit(runHardwareProbe(logger, *excludePID, *probeFrames))
	}
	if *serve {
		os.Exit(runServeDaemon(logger, *socketPath, *sessionID, *dbPath, *ledgerPath, *configFlag, *stdinBootstrap, parsedTier))
	}

	epochs := domain.NewEpochController()
	ledger := broker.NewInputLedger("m0-broker", epochs.Current(), *ledgerPath)
	auth := ipc.NewAuthenticator(30 * time.Second)
	rec := telemetry.NewRecorder(256)

	sb, err := broker.NewSafetyBroker(broker.Config{
		SessionID: "m0-broker",
		Epochs:    epochs,
		Ledger:    ledger,
		Executor:  smokeNoopExecutor{},
		Verifier:  smokeVerifier,
		Telemetry: rec,
	})
	if err != nil {
		logger.Error("failed to initialize safety broker", "err", err)
		os.Exit(1)
	}

	if *smoke {
		sb.SetTakeoverMonitorHealthy(true)
		exePath, err := os.Executable()
		if err != nil || exePath == "" {
			exePath = "dive-broker"
		}
		if _, err := auth.RegisterPrincipal("smoke-runtime", domain.RoleRuntime, ipc.PeerIdentity{
			BinaryPath: exePath,
			PID:        os.Getpid(),
		}); err != nil {
			logger.Error("register smoke principal failed", "err", err)
			os.Exit(1)
		}
		timing := sb.HandleTakeover(domain.RevokeEscPause, "m0 smoke check")
		if timing.CleanupErr != nil {
			logger.Error("takeover cleanup failed", "err", timing.CleanupErr)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "dive-broker ok: epoch=%d t0_to_t1=%v t0_to_t2=%v t0_to_t3=%v\n",
			timing.NewEpoch, timing.T0ToT1, timing.T0ToT2, timing.T0ToT3)
	}
}
