package tutor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/skills"
)

// CompileSkillToGuideSteps compiles a validated SkillDocument into $0-cloud-cost local
// GuideStep definitions compatible with GuideModeController.
func CompileSkillToGuideSteps(doc *skills.SkillDocument, winBounds domain.Rect) ([]GuideStep, error) {
	if err := doc.Validate(); err != nil {
		return nil, err
	}
	steps := make([]GuideStep, 0, len(doc.Desktop.Steps))
	for i, st := range doc.Desktop.Steps {
		var targetRect domain.Rect
		if st.AnchorStrategy.RelativeROI != nil && winBounds.Valid() {
			if proj, err := st.AnchorStrategy.RelativeROI.ProjectToRect(winBounds); err == nil {
				targetRect = proj
			}
		}
		var expectedAX string
		minDelta := 0.03
		for _, chk := range st.PostconditionVerify.Checks {
			switch chk.Kind {
			case skills.CheckAXLabelChange:
				if expectedAX == "" && len(chk.ExpectedContains) > 0 {
					expectedAX = chk.ExpectedContains[0]
				}
			case skills.CheckROIPixelDelta:
				if chk.MinDeltaRatio > 0 {
					minDelta = chk.MinDeltaRatio
				}
			}
		}
		steps = append(steps, GuideStep{
			Index:            i,
			Instruction:      st.Instruction,
			TargetRect:       targetRect,
			ExpectedAXChange: expectedAX,
			MinPixelDelta:    minDelta,
		})
	}
	return steps, nil
}

// ErrStaleSkillSession reports that the active skill session was replaced, advanced, or aborted
// while an asynchronous anchor resolution was in flight (Codex B6).
var ErrStaleSkillSession = errors.New("tutor: skill session changed or aborted during cue resolution")

// SkillTutorBridge connects Dive Makeup's pure-Go skills.Registry and skills.SkillSession
// into the read-only Tutor engine, GuideModeController, WhiteboardCanvas, and zero-free-text
// SessionLedger without ever breaking M1 read-only isolation boundaries.
//
// Lock ordering: opMu MUST always be acquired before mu. RenderCurrentStepCue acquires mu
// only around state reads and whiteboard commits so slow anchor resolution never blocks Abort.
type SkillTutorBridge struct {
	opMu       sync.Mutex
	mu         sync.Mutex
	registry   *skills.Registry
	whiteboard *dsl.WhiteboardCanvas
	ledger     *SessionLedger
	appVersion string

	session       *skills.SkillSession
	dryRun        *skills.DryRunVerifier
	dryRunMode    bool
	sessionGen    uint64
	guideCtrl     *GuideModeController
	liveCueIDs    []string
	activeWinRect domain.Rect
}

// NewSkillTutorBridge creates a read-only Desktop Skills bridge for Tutor sessions.
func NewSkillTutorBridge(reg *skills.Registry, wb *dsl.WhiteboardCanvas, ledger *SessionLedger) *SkillTutorBridge {
	if wb == nil {
		wb = dsl.NewWhiteboardCanvas()
	}
	return &SkillTutorBridge{
		registry:   reg,
		whiteboard: wb,
		ledger:     ledger,
	}
}

// SetAppVersion configures the default app version recorded when a dry-run verification completes.
func (b *SkillTutorBridge) SetAppVersion(v string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.appVersion = strings.TrimSpace(v)
	b.mu.Unlock()
}

// IsDryRun reports whether the active skill session is running inside Phase D dry-run verification.
func (b *SkillTutorBridge) IsDryRun() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.session != nil && b.dryRunMode && b.dryRun != nil
}

// DiscoverForWindow runs Progressive Disclosure Stage 0 (OS+App filter) + Stage 1 (bilingual BM25)
// to find relevant Desktop Skills for the active window and user query.
func (b *SkillTutorBridge) DiscoverForWindow(goos string, win domain.WindowIdentity, query string) []skills.MatchCandidate {
	if b == nil || b.registry == nil {
		return nil
	}
	return b.registry.Match(skills.MatchContext{
		OS:           goos,
		ActiveWindow: win,
		Query:        query,
	})
}

// Stage0CatalogLine returns a compact (<40 tokens/entry) Progressive Disclosure summary header
// suitable for low-token Tutor prompt context.
func (b *SkillTutorBridge) Stage0CatalogLine(goos string, win domain.WindowIdentity) string {
	if b == nil || b.registry == nil {
		return ""
	}
	items := b.registry.FilterStage0(goos, win)
	appName := strings.TrimSpace(win.AppID)
	if appName == "" {
		appName = strings.TrimSpace(win.Title)
	}
	return skills.FormatStage0CatalogHeader(appName, items)
}

// StartSkill activates a single Desktop Skill strictly in M1 read-only GuideMode (automatically
// downgrading any assisted_confirm skill to guide_only), compiles local $0 GuideMode steps,
// and logs a zero-free-text LedgerSkillActivated milestone.
func (b *SkillTutorBridge) StartSkill(
	sessionID string,
	epoch uint64,
	skillName string,
	opts skills.SessionOptions,
	winBounds domain.Rect,
) (*skills.StepSnapshot, error) {
	if b == nil || b.registry == nil {
		return nil, errors.New("tutor: skill registry is not configured")
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()

	doc, ok := b.registry.Get(skillName)
	if !ok {
		return nil, fmt.Errorf("tutor: desktop skill %q not found", skillName)
	}
	// TutorEngine is strictly M1 read-only; force M1Only=true regardless of caller options!
	opts.M1Only = true
	sess, err := skills.NewSkillSession(doc, opts)
	if err != nil {
		return nil, err
	}
	guideSteps, err := CompileSkillToGuideSteps(doc, winBounds)
	if err != nil {
		return nil, err
	}
	guideCtrl := NewGuideModeController(guideSteps)

	b.mu.Lock()
	if len(b.liveCueIDs) > 0 && b.whiteboard != nil {
		b.whiteboard.EraseIDs(b.liveCueIDs)
		b.liveCueIDs = nil
	}
	b.session = sess
	b.dryRun = nil
	b.dryRunMode = false
	b.sessionGen++
	b.guideCtrl = guideCtrl
	b.activeWinRect = winBounds
	ledger := b.ledger
	b.mu.Unlock()

	snap := sess.Snapshot()
	if ledger != nil {
		code := "skill_ok"
		if snap.DowngradedToGuideOnly {
			code = "skill_downgraded"
		}
		ledger.Record(sessionID, epoch, LedgerSkillActivated, snap.SkillName, code, 0, snap.TotalSteps)
	}
	return &snap, nil
}

// StartDryRun activates a single Desktop Skill inside Phase D read-only DryRunVerifier mode.
func (b *SkillTutorBridge) StartDryRun(
	sessionID string,
	epoch uint64,
	skillName string,
	opts skills.SessionOptions,
	winBounds domain.Rect,
) (*skills.StepSnapshot, error) {
	if b == nil || b.registry == nil {
		return nil, errors.New("tutor: skill registry is not configured")
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()

	doc, ok := b.registry.Get(skillName)
	if !ok {
		return nil, fmt.Errorf("tutor: desktop skill %q not found", skillName)
	}
	opts.M1Only = true
	verifier, err := skills.StartDryRunGuide(doc, opts)
	if err != nil {
		return nil, err
	}
	guideSteps, err := CompileSkillToGuideSteps(doc, winBounds)
	if err != nil {
		return nil, err
	}
	guideCtrl := NewGuideModeController(guideSteps)

	b.mu.Lock()
	if len(b.liveCueIDs) > 0 && b.whiteboard != nil {
		b.whiteboard.EraseIDs(b.liveCueIDs)
		b.liveCueIDs = nil
	}
	b.session = verifier.Session()
	b.dryRun = verifier
	b.dryRunMode = true
	b.sessionGen++
	b.guideCtrl = guideCtrl
	b.activeWinRect = winBounds
	ledger := b.ledger
	b.mu.Unlock()

	snap := verifier.Session().Snapshot()
	if ledger != nil {
		ledger.Record(sessionID, epoch, LedgerSkillActivated, snap.SkillName, "skill_dry_run", 0, snap.TotalSteps)
	}
	return &snap, nil
}

// RenderCurrentStepCue resolves the current step's 3-tier anchor, emits read-only Whiteboard
// visual cue annotations (enforcing password-rect exclusion via dsl.ValidateNotOverPasswordRects),
// and replaces prior step cues cleanly without flickering unrelated drawings.
// For anchorless standard fallback skills, returns (nil, "text_card", nil) after enforcing privacy.
func (b *SkillTutorBridge) RenderCurrentStepCue(
	ctx context.Context,
	obs skills.StepObservation,
	canvasBounds domain.Rect,
	passwordRects []domain.Rect,
) ([]dsl.AnnotationCommand, string, error) {
	b.mu.Lock()
	sess := b.session
	wb := b.whiteboard
	gen := b.sessionGen
	b.mu.Unlock()

	if sess == nil {
		return nil, "", skills.ErrSkillCompleted
	}
	snap := sess.Snapshot()
	if snap.Completed || snap.Aborted {
		return nil, "", skills.ErrSkillCompleted
	}
	doc := sess.Document()
	if doc.IsStandardFallback() {
		if err := sess.EvaluatePrecondition(obs.ActiveWindow); err != nil {
			return nil, "", err
		}
		b.mu.Lock()
		if b.session != sess || b.sessionGen != gen {
			b.mu.Unlock()
			return nil, "text_card", ErrStaleSkillSession
		}
		if wb != nil && len(b.liveCueIDs) > 0 {
			wb.EraseIDs(b.liveCueIDs)
			b.liveCueIDs = nil
		}
		b.mu.Unlock()
		return nil, "text_card", nil
	}

	targetRect, source, err := sess.ResolveCurrentStepAnchor(ctx, obs)
	if err != nil {
		return nil, "", err
	}
	if snap.StepIndex < 0 || snap.StepIndex >= len(doc.Desktop.Steps) {
		return nil, "", skills.ErrSkillCompleted
	}
	step := doc.Desktop.Steps[snap.StepIndex]
	step.VisualCue.Label = snap.CueLabel

	var existing []domain.Rect
	if wb != nil {
		for _, box := range wb.ExportBBoxes() {
			existing = append(existing, box.BBox)
		}
	}

	cmds, err := skills.BuildVisualCue(step, snap.StepIndex, snap.TotalSteps, targetRect, canvasBounds, existing, passwordRects)
	if err != nil {
		return nil, source, err
	}

	b.mu.Lock()
	if b.session != sess || b.sessionGen != gen {
		b.mu.Unlock()
		return nil, source, ErrStaleSkillSession
	}
	curSnap := sess.Snapshot()
	if curSnap.Aborted || curSnap.Completed || curSnap.StepIndex != snap.StepIndex {
		b.mu.Unlock()
		return nil, source, ErrStaleSkillSession
	}
	if wb != nil {
		if len(b.liveCueIDs) > 0 {
			wb.EraseIDs(b.liveCueIDs)
			b.liveCueIDs = nil
		}
		var newIDs []string
		for _, cmd := range cmds {
			id, uerr := wb.Upsert(cmd, 0, passwordRects)
			if uerr != nil {
				// Fail closed if any cue violates password exclusion during upsert.
				wb.EraseIDs(newIDs)
				b.mu.Unlock()
				return nil, source, uerr
			}
			if id != "" {
				newIDs = append(newIDs, id)
			}
		}
		b.liveCueIDs = newIDs
	}
	b.mu.Unlock()
	return cmds, source, nil
}

// StepBack moves the active guide or dry-run session back one step, erases stale cues,
// and increments sessionGen so any in-flight cue resolution is discarded.
func (b *SkillTutorBridge) StepBack(sessionID string, epoch uint64) (*skills.StepSnapshot, bool) {
	if b == nil {
		return nil, false
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()

	b.mu.Lock()
	sess := b.session
	dr := b.dryRun
	isDryRun := b.dryRunMode && dr != nil
	wb := b.whiteboard
	ledger := b.ledger
	b.mu.Unlock()

	if sess == nil {
		return nil, false
	}
	var snap skills.StepSnapshot
	var ok bool
	if isDryRun {
		snap, ok = dr.StepBack()
	} else {
		snap, ok = sess.StepBack()
	}
	if ok {
		b.mu.Lock()
		if b.session == sess {
			b.sessionGen++
			if wb != nil && len(b.liveCueIDs) > 0 {
				wb.EraseIDs(b.liveCueIDs)
				b.liveCueIDs = nil
			}
		}
		b.mu.Unlock()
		if ledger != nil {
			ledger.Record(sessionID, epoch, LedgerSkillStepAdvanced, snap.SkillName, "skill_step_back", 0, snap.StepIndex)
		}
	}
	return &snap, ok
}

// EvaluateObservation evaluates the active step's Before/After postconditions locally at $0 cloud cost
// and records zero-free-text progress milestones in SessionLedger.
// When dry-run mode is active, observations are routed strictly through DryRunVerifier.
func (b *SkillTutorBridge) EvaluateObservation(
	sessionID string,
	epoch uint64,
	obs skills.StepObservation,
) (skills.StepAdvanceResult, error) {
	b.opMu.Lock()
	defer b.opMu.Unlock()

	b.mu.Lock()
	sess := b.session
	dr := b.dryRun
	isDryRun := b.dryRunMode && dr != nil
	wb := b.whiteboard
	ledger := b.ledger
	b.mu.Unlock()

	if sess == nil {
		return skills.StepAdvanceResult{}, skills.ErrSkillCompleted
	}
	var res skills.StepAdvanceResult
	var err error
	if isDryRun {
		_, res, err = dr.VerifyCurrentStep(context.Background(), obs)
	} else {
		res, err = sess.AdvanceWithObservation(obs)
	}
	snap := sess.Snapshot()
	if err != nil {
		if res.PrivacyBlocked && ledger != nil {
			ledger.Record(sessionID, epoch, LedgerSkillAborted, snap.SkillName, "skill_privacy_abort", 0, snap.StepIndex)
		}
		return res, err
	}
	if res.Advanced {
		b.mu.Lock()
		if b.session == sess {
			b.sessionGen++
			if res.AllDone && wb != nil && len(b.liveCueIDs) > 0 {
				wb.EraseIDs(b.liveCueIDs)
				b.liveCueIDs = nil
			}
		}
		b.mu.Unlock()
		if res.AllDone {
			if ledger != nil {
				ledger.Record(sessionID, epoch, LedgerSkillCompleted, snap.SkillName, "skill_ok", 0, snap.TotalSteps)
			}
		} else if ledger != nil {
			ledger.Record(sessionID, epoch, LedgerSkillStepAdvanced, snap.SkillName, "skill_ok", 0, res.NextIndex)
		}
	}
	return res, nil
}

// ConfirmCurrentStep handles explicit user confirmation of the active step:
//   - In normal guide mode: calls ManualSkipStep (strictly unverified skip, still enforcing privacy & active-app match).
//   - In dry-run mode: routes through DryRunVerifier.VerifyCurrentStep (with ManualConfirm=true so steps
//     declaring manual_confirm can advance while steps requiring other checks remain enforced), and when
//     AllDone persists verification via CompleteAndMarkVerified (returning verifiedPersisted=true only if
//     persisted to disk without error).
func (b *SkillTutorBridge) ConfirmCurrentStep(
	ctx context.Context,
	sessionID string,
	epoch uint64,
	obs skills.StepObservation,
	appVersion string,
) (skills.StepAdvanceResult, bool, error) {
	if b == nil {
		return skills.StepAdvanceResult{}, false, skills.ErrSkillCompleted
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()

	b.mu.Lock()
	sess := b.session
	dr := b.dryRun
	isDryRun := b.dryRunMode && dr != nil
	wb := b.whiteboard
	ledger := b.ledger
	defaultAppVer := b.appVersion
	b.mu.Unlock()

	if sess == nil {
		return skills.StepAdvanceResult{}, false, skills.ErrSkillCompleted
	}

	if !isDryRun {
		res, err := sess.ManualSkipStep(obs.ActiveWindow)
		snap := sess.Snapshot()
		if err != nil {
			if res.PrivacyBlocked && ledger != nil {
				ledger.Record(sessionID, epoch, LedgerSkillAborted, snap.SkillName, "skill_privacy_abort", 0, snap.StepIndex)
			}
			return res, false, err
		}
		b.mu.Lock()
		if b.session == sess {
			b.sessionGen++
			if res.AllDone && wb != nil && len(b.liveCueIDs) > 0 {
				wb.EraseIDs(b.liveCueIDs)
				b.liveCueIDs = nil
			}
		}
		b.mu.Unlock()
		if ledger != nil {
			if res.AllDone {
				ledger.Record(sessionID, epoch, LedgerSkillCompleted, snap.SkillName, "skill_manual_skip", 0, snap.TotalSteps)
			} else {
				ledger.Record(sessionID, epoch, LedgerSkillStepAdvanced, snap.SkillName, "skill_manual_skip", 0, res.NextIndex)
			}
		}
		return res, false, nil
	}

	obs.ManualConfirm = true
	_, res, err := dr.VerifyCurrentStep(ctx, obs)
	snap := sess.Snapshot()
	if err != nil {
		if res.PrivacyBlocked && ledger != nil {
			ledger.Record(sessionID, epoch, LedgerSkillAborted, snap.SkillName, "skill_privacy_abort", 0, snap.StepIndex)
		}
		return res, false, err
	}
	if !res.Advanced {
		return res, false, nil
	}

	b.mu.Lock()
	if b.session == sess {
		b.sessionGen++
		if res.AllDone && wb != nil && len(b.liveCueIDs) > 0 {
			wb.EraseIDs(b.liveCueIDs)
			b.liveCueIDs = nil
		}
	}
	b.mu.Unlock()

	if res.AllDone {
		ver := strings.TrimSpace(appVersion)
		if ver == "" {
			ver = defaultAppVer
		}
		_, verr := dr.CompleteAndMarkVerified(b.registry, ver)
		if ledger != nil {
			code := "skill_dry_run_ok"
			if errors.Is(verr, skills.ErrFallbackNotAnchorVerifiable) {
				code = "skill_walkthrough_ok"
			} else if verr != nil {
				code = "skill_dry_run_persist_err"
			}
			ledger.Record(sessionID, epoch, LedgerSkillCompleted, snap.SkillName, code, 0, snap.TotalSteps)
		}
		return res, verr == nil, verr
	}
	if ledger != nil {
		ledger.Record(sessionID, epoch, LedgerSkillStepAdvanced, snap.SkillName, "skill_dry_run_step", 0, res.NextIndex)
	}
	return res, false, nil
}

// CompleteDryRun finalizes a completed dry-run session strictly through DryRunVerifier.CompleteAndMarkVerified
// (verifying every step report + anchor source + tested SHA-256) so auto-advance polling cannot bypass verifier checks.
func (b *SkillTutorBridge) CompleteDryRun(appVersion string) (bool, error) {
	if b == nil {
		return false, skills.ErrSkillCompleted
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()

	b.mu.Lock()
	dr := b.dryRun
	dryMode := b.dryRunMode
	defaultAppVer := b.appVersion
	reg := b.registry
	b.mu.Unlock()

	if !dryMode || dr == nil {
		return false, skills.ErrDryRunIncomplete
	}
	ver := strings.TrimSpace(appVersion)
	if ver == "" {
		ver = defaultAppVer
	}
	_, err := dr.CompleteAndMarkVerified(reg, ver)
	return err == nil, err
}

// ActivePromptQuarantineBlock returns the current 2-step sliding window wrapped inside
// <untrusted_skill_procedure> prompt-injection quarantine, plus the SkillTaint flag.
func (b *SkillTutorBridge) ActivePromptQuarantineBlock() (string, bool) {
	b.mu.Lock()
	sess := b.session
	b.mu.Unlock()
	if sess == nil {
		return "", false
	}
	snap := sess.Snapshot()
	if snap.Completed || snap.Aborted {
		return "", sess.SkillTaint()
	}
	return skills.FormatUntrustedPromptBlock(sess.Document(), snap.StepIndex, 2)
}

// ActiveSnapshot returns the current active SkillSession snapshot, if any.
func (b *SkillTutorBridge) ActiveSnapshot() (skills.StepSnapshot, bool) {
	b.mu.Lock()
	sess := b.session
	b.mu.Unlock()
	if sess == nil {
		return skills.StepSnapshot{}, false
	}
	return sess.Snapshot(), true
}

// GuideController returns the local $0 GuideModeController bound to the active skill.
func (b *SkillTutorBridge) GuideController() *GuideModeController {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.guideCtrl
}

// Abort stops the active skill session, erases skill overlay cues, and logs a closed ledger entry.
func (b *SkillTutorBridge) Abort(sessionID string, epoch uint64, reasonCode string) {
	b.opMu.Lock()
	defer b.opMu.Unlock()

	b.mu.Lock()
	sess := b.session
	wb := b.whiteboard
	ledger := b.ledger
	b.session = nil
	b.dryRun = nil
	b.dryRunMode = false
	b.sessionGen++
	if wb != nil && len(b.liveCueIDs) > 0 {
		wb.EraseIDs(b.liveCueIDs)
		b.liveCueIDs = nil
	}
	b.mu.Unlock()

	if sess != nil {
		snap := sess.Snapshot()
		sess.Abort(reasonCode)
		if ledger != nil {
			code := strings.TrimSpace(reasonCode)
			if code == "" {
				code = "skill_user_cancel"
			}
			ledger.Record(sessionID, epoch, LedgerSkillAborted, snap.SkillName, code, 0, snap.StepIndex)
		}
	}
}
