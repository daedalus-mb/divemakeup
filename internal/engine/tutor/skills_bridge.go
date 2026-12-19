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
type SkillTutorBridge struct {
	mu         sync.Mutex
	registry   *skills.Registry
	whiteboard *dsl.WhiteboardCanvas
	ledger     *SessionLedger

	session       *skills.SkillSession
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

// RenderCurrentStepCue resolves the current step's 3-tier anchor, emits read-only Whiteboard
// visual cue annotations (enforcing password-rect exclusion via dsl.ValidateNotOverPasswordRects),
// and replaces prior step cues cleanly without flickering unrelated drawings.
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

	targetRect, source, err := sess.ResolveCurrentStepAnchor(ctx, obs)
	if err != nil {
		return nil, "", err
	}
	doc := sess.Document()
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

// EvaluateObservation evaluates the active step's Before/After postconditions locally at $0 cloud cost
// and records zero-free-text progress milestones in SessionLedger.
func (b *SkillTutorBridge) EvaluateObservation(
	sessionID string,
	epoch uint64,
	obs skills.StepObservation,
) (skills.StepAdvanceResult, error) {
	b.mu.Lock()
	sess := b.session
	wb := b.whiteboard
	ledger := b.ledger
	b.mu.Unlock()

	if sess == nil {
		return skills.StepAdvanceResult{}, skills.ErrSkillCompleted
	}
	res, err := sess.AdvanceWithObservation(obs)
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
	b.mu.Lock()
	sess := b.session
	wb := b.whiteboard
	ledger := b.ledger
	b.session = nil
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
