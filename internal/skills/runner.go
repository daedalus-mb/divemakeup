package skills

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/decision"
	"github.com/web-casa/divemakeup/internal/decision/grounding"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/privacy"
)

var (
	// ErrUntrustedSkillNotApproved rejects workspace_untrusted skills without explicit SHA-256 confirmation.
	ErrUntrustedSkillNotApproved = errors.New("skills: untrusted workspace skill requires explicit SHA-256 approval")

	// ErrSensitiveWindowBlocked halts guidance or proposals whenever a sensitive/password/locked window is active.
	ErrSensitiveWindowBlocked = errors.New("skills: paused because active window is sensitive or secure-input")

	// ErrActiveAppMismatch reports that the active foreground window does not match the skill's target app.
	ErrActiveAppMismatch = errors.New("skills: active window does not match target application")

	// ErrGuideOnlyMode rejects assisted action proposal construction while running in read-only guide_only mode.
	ErrGuideOnlyMode = errors.New("skills: action proposals are disabled in guide_only / M1 read-only mode")

	// ErrSkillCompleted indicates no remaining steps exist in the skill session.
	ErrSkillCompleted = errors.New("skills: session has already completed or aborted")

	// ErrInvalidParameterValue indicates a missing required parameter or type/enum mismatch.
	ErrInvalidParameterValue = errors.New("skills: invalid skill parameter value")
)

// SessionOptions configures a SkillSession state machine.
type SessionOptions struct {
	// M1Only enforces strict read-only tutoring (cmd/dive & MAS App Sandbox).
	// Any assisted_confirm skill is automatically downgraded to guide_only!
	M1Only bool

	// AllowWorkspaceUntrusted and ApprovedWorkspaceSHA256 must BOTH be supplied to run a
	// workspace_untrusted skill (fail-closed T4 defense).
	AllowWorkspaceUntrusted bool
	ApprovedWorkspaceSHA256 string

	Parameters    map[string]string
	PrivacyPolicy privacy.Policy
	VLM           grounding.VLMResolver
	NowFn         func() time.Time
}

// StepObservation bundles read-only live screen/window/AX observations for anchor resolution
// and Before/After postcondition verification.
type StepObservation struct {
	ObservedAt      time.Time
	BeforeWindow    domain.WindowIdentity
	ActiveWindow    domain.WindowIdentity
	Elements        []grounding.Element
	InitialAXLabel  string
	ObservedAXLabel string
	BeforeFrame     *image.RGBA
	AfterFrame      *image.RGBA
	FrameJPEG       []byte
	DirtyDiff       decision.GridDiffResult
	SensitiveRects  []domain.Rect
	ManualConfirm   bool
}

// StepSnapshot is an immutable UI/engine view of the active skill step.
type StepSnapshot struct {
	SkillName             string        `json:"skill_name"`
	StepIndex             int           `json:"step_index"`
	TotalSteps            int           `json:"total_steps"`
	StepID                string        `json:"step_id"`
	Title                 string        `json:"title"`
	Instruction           string        `json:"instruction"`
	CueLabel              string        `json:"cue_label"`
	CueKind               VisualCueKind `json:"cue_kind"`
	CueColor              string        `json:"cue_color"`
	EffectiveMode         ExecutionMode `json:"effective_mode"`
	DowngradedToGuideOnly bool          `json:"downgraded_to_guide_only"`
	SkillTaint            bool          `json:"skill_taint"`
	StandardFallback      bool          `json:"standard_fallback,omitempty"`
	CanGoBack             bool          `json:"can_go_back"`
	Completed             bool          `json:"completed"`
	Aborted               bool          `json:"aborted"`
	AbortReason           string        `json:"abort_reason,omitempty"`
}

// StepAdvanceResult reports the outcome of evaluating a step's PostconditionVerify checks.
type StepAdvanceResult struct {
	Advanced       bool
	CompletedIndex int
	NextIndex      int
	AllDone        bool
	Reason         string
	PrivacyBlocked bool
}

// SkillActionProposalRequest is the strictly bounded, untrusted proposal handed off to
// M1.5 cmd/dive-runtime -> SafetyBroker.ProposeVerified -> TargetVerifier -> cmd/dive-approval.
// SkillSession NEVER executes OS input directly.
type SkillActionProposalRequest struct {
	SkillName               string
	StepID                  string
	StepIndex               int
	Action                  domain.Action
	TargetRect              domain.Rect
	AnchorSource            string
	RiskCeiling             domain.ActionRisk
	SkillTaint              bool // ALWAYS true so SafetyBroker enforces conservative approval!
	RequireExplicitApproval bool // ALWAYS true!
}

// SkillSession orchestrates deterministic step-by-step execution of a single Desktop Skill.
type SkillSession struct {
	mu                    sync.Mutex
	doc                   *SkillDocument
	m1Only                bool
	effectiveMode         ExecutionMode
	downgradedToGuideOnly bool
	skillTaint            bool
	privacyPolicy         privacy.Policy
	vlm                   grounding.VLMResolver
	nowFn                 func() time.Time
	boundParams           map[string]string
	secretParamNames      map[string]struct{}

	currentStep int
	completed   bool
	aborted     bool
	abortReason string

	// Per-step local settle tracking for roi_settled checks (monotonic clock!).
	settleStepIdx int
	settleSince   time.Time
	lastSettleImg *image.RGBA
}

// NewSkillSession validates doc, enforces trust & M1 read-only downgrades, binds parameters,
// and returns a ready-to-run SkillSession.
func NewSkillSession(doc *SkillDocument, opts SessionOptions) (*SkillSession, error) {
	if err := doc.Validate(); err != nil {
		return nil, err
	}
	cp := cloneSkillDocument(doc)

	// Fail-closed T4 gate: workspace_untrusted skills require explicit hash approval.
	if cp.Trust == TrustWorkspaceUntrusted {
		if !opts.AllowWorkspaceUntrusted || strings.TrimSpace(opts.ApprovedWorkspaceSHA256) == "" ||
			!strings.EqualFold(strings.TrimSpace(opts.ApprovedWorkspaceSHA256), cp.SourceSHA256) {
			return nil, fmt.Errorf("%w: skill=%s sha256=%s", ErrUntrustedSkillNotApproved, cp.Name, cp.SourceSHA256)
		}
	}

	effective := cp.Desktop.ExecutionMode
	downgraded := false
	if cp.standardFallback {
		// Standard fallback skills are strictly read-only, L0, manual-confirm, and tainted.
		if cp.Desktop.ExecutionMode != ExecModeGuideOnly || cp.Desktop.RiskCeiling != RiskL0 || len(cp.Desktop.Apps) != 0 {
			return nil, fmt.Errorf("%w: standard fallback invariant violated", ErrInvalidSkill)
		}
		effective = ExecModeGuideOnly
	}
	if cp.Trust == TrustWorkspaceUntrusted && effective != ExecModeGuideOnly {
		effective = ExecModeGuideOnly
		downgraded = true
	}
	if opts.M1Only && effective != ExecModeGuideOnly {
		effective = ExecModeGuideOnly
		downgraded = true
	}

	bound, secrets, err := bindSkillParameters(cp.Desktop.Parameters, opts.Parameters)
	if err != nil {
		return nil, err
	}

	nowFn := opts.NowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	pol := privacy.MergeWithDefaults(opts.PrivacyPolicy)

	skillTaint := IsSkillTainted(cp)
	if cp.standardFallback {
		skillTaint = true
	}

	return &SkillSession{
		doc:                   cp,
		m1Only:                opts.M1Only,
		effectiveMode:         effective,
		downgradedToGuideOnly: downgraded,
		skillTaint:            skillTaint,
		privacyPolicy:         pol,
		vlm:                   opts.VLM,
		nowFn:                 nowFn,
		boundParams:           bound,
		secretParamNames:      secrets,
		settleStepIdx:         -1,
	}, nil
}

// Document returns a defensive copy of the active skill specification.
func (s *SkillSession) Document() *SkillDocument {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneSkillDocument(s.doc)
}

// EffectiveMode returns the authoritative runtime mode after M1/trust downgrades.
func (s *SkillSession) EffectiveMode() ExecutionMode {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.effectiveMode
}

// DowngradedToGuideOnly reports whether an assisted_confirm skill was automatically downgraded to guide_only.
func (s *SkillSession) DowngradedToGuideOnly() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.downgradedToGuideOnly
}

// SkillTaint reports whether this session carries untrusted-skill taint for SafetyBroker enforcement.
func (s *SkillSession) SkillTaint() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.skillTaint
}

// Snapshot returns the current immutable step state (with non-secret parameters rendered).
func (s *SkillSession) Snapshot() StepSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked()
}

func (s *SkillSession) snapshotLocked() StepSnapshot {
	snap := StepSnapshot{
		SkillName:             s.doc.Name,
		StepIndex:             s.currentStep,
		TotalSteps:            len(s.doc.Desktop.Steps),
		EffectiveMode:         s.effectiveMode,
		DowngradedToGuideOnly: s.downgradedToGuideOnly,
		SkillTaint:            s.skillTaint,
		StandardFallback:      s.doc.standardFallback,
		CanGoBack:             !s.completed && !s.aborted && s.currentStep > 0,
		Completed:             s.completed,
		Aborted:               s.aborted,
		AbortReason:           s.abortReason,
	}
	if !s.completed && !s.aborted && s.currentStep >= 0 && s.currentStep < len(s.doc.Desktop.Steps) {
		st := s.doc.Desktop.Steps[s.currentStep]
		snap.StepID = st.ID
		snap.Title = s.renderText(st.Title)
		snap.Instruction = s.renderText(st.Instruction)
		snap.CueLabel = s.renderText(st.VisualCue.Label)
		snap.CueKind = st.VisualCue.Kind
		snap.CueColor = st.VisualCue.Color
	}
	return snap
}

// StepBack moves the active session back one step while resetting per-step settle tracking.
// Returns (currentSnapshot, false) if already at step 0, completed, or aborted.
func (s *SkillSession) StepBack() (StepSnapshot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.completed || s.aborted || s.currentStep <= 0 {
		return s.snapshotLocked(), false
	}
	s.currentStep--
	s.settleStepIdx = -1
	s.settleSince = time.Time{}
	s.lastSettleImg = nil
	return s.snapshotLocked(), true
}

// ManualSkipStep explicitly advances the current step in read-only guide mode WITHOUT producing
// verification evidence. Still enforces the hard privacy floor and active-app match precondition
// fail-closed.
func (s *SkillSession) ManualSkipStep(win domain.WindowIdentity) (StepAdvanceResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.completed || s.aborted || s.currentStep >= len(s.doc.Desktop.Steps) {
		return StepAdvanceResult{}, ErrSkillCompleted
	}
	step := s.doc.Desktop.Steps[s.currentStep]
	if cls := s.privacyPolicy.ClassifyWindow(win); cls.Matched {
		return StepAdvanceResult{
			Advanced:       false,
			PrivacyBlocked: true,
			Reason:         cls.ReasonCode,
		}, fmt.Errorf("%w (%s)", ErrSensitiveWindowBlocked, cls.ReasonCode)
	}
	if err := s.evaluatePreconditionLocked(step, win); err != nil {
		return StepAdvanceResult{
			Advanced:       false,
			CompletedIndex: -1,
			NextIndex:      s.currentStep,
			Reason:         "active_app_mismatch",
		}, err
	}
	completedIdx := s.currentStep
	s.currentStep++
	s.settleStepIdx = -1
	s.settleSince = time.Time{}
	s.lastSettleImg = nil
	allDone := s.currentStep >= len(s.doc.Desktop.Steps)
	if allDone {
		s.completed = true
	}
	return StepAdvanceResult{
		Advanced:       true,
		CompletedIndex: completedIdx,
		NextIndex:      s.currentStep,
		AllDone:        allDone,
		Reason:         "manual_skip_unverified",
	}, nil
}

// Abort terminates the session cleanly with a closed reason code.
func (s *SkillSession) Abort(reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.aborted = true
	s.abortReason = strings.TrimSpace(reason)
}

// EvaluatePrecondition enforces privacy hard floors and active-app matching for the current step.
func (s *SkillSession) EvaluatePrecondition(win domain.WindowIdentity) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.completed || s.aborted || s.currentStep >= len(s.doc.Desktop.Steps) {
		return ErrSkillCompleted
	}
	return s.evaluatePreconditionLocked(s.doc.Desktop.Steps[s.currentStep], win)
}

func (s *SkillSession) evaluatePreconditionLocked(step SkillStep, win domain.WindowIdentity) error {
	// Hard privacy floor is ALWAYS evaluated first regardless of skill flags.
	if cls := s.privacyPolicy.ClassifyWindow(win); cls.Matched {
		return fmt.Errorf("%w (%s)", ErrSensitiveWindowBlocked, cls.ReasonCode)
	}
	if step.Precondition.ActiveAppMatch {
		if strings.TrimSpace(win.AppID) == "" && strings.TrimSpace(win.Title) == "" && !win.Bounds.Valid() {
			return ErrActiveAppMismatch
		}
		if !MatchesAnyApp(s.doc.Desktop.Apps, win) {
			return ErrActiveAppMismatch
		}
	}
	return nil
}

// ResolveCurrentStepAnchor resolves the target screen rectangle for the active step using
// the 3-tier resilient fallback chain: AX -> VLM (+ optional 2x ZoomCropHint) -> RelativeROI.
// Fails closed if any resolved target overlaps a sensitive/password control.
func (s *SkillSession) ResolveCurrentStepAnchor(ctx context.Context, obs StepObservation) (domain.Rect, string, error) {
	s.mu.Lock()
	if s.completed || s.aborted || s.currentStep >= len(s.doc.Desktop.Steps) {
		s.mu.Unlock()
		return domain.Rect{}, "", ErrSkillCompleted
	}
	step := s.doc.Desktop.Steps[s.currentStep]
	if err := s.evaluatePreconditionLocked(step, obs.ActiveWindow); err != nil {
		s.mu.Unlock()
		return domain.Rect{}, "", err
	}
	vlm := s.vlm
	strictAX := s.doc.Desktop.SensitivePolicy == SensitiveStrictAXOnly
	s.mu.Unlock()

	return ResolveStepAnchor(ctx, vlm, step, obs, strictAX)
}

// ResolveStepAnchor resolves step's 3-tier AnchorStrategy against obs.
func ResolveStepAnchor(
	ctx context.Context,
	vlm grounding.VLMResolver,
	step SkillStep,
	obs StepObservation,
	strictAXOnly bool,
) (domain.Rect, string, error) {
	anc := step.AnchorStrategy

	// Tier 1: Local read-only AX control match ($0 cloud tokens, zero screenshot upload).
	if anc.AX != nil && len(obs.Elements) > 0 {
		if rect, ok, err := matchAXAnchor(anc.AX, obs.Elements, obs.SensitiveRects); err != nil {
			return domain.Rect{}, "", err
		} else if ok {
			return rect, "ax_exact", nil
		}
	}

	// Tier 2: VLM semantic localization with optional 2x dense-UI CropAndZoomJPEG.
	if !strictAXOnly && anc.VLM != nil && vlm != nil && len(obs.FrameJPEG) > 0 {
		if anc.VLM.ZoomCropHint && anc.RelativeROI != nil && obs.ActiveWindow.Bounds.Valid() {
			cropROI, err := anc.RelativeROI.ProjectToRect(obs.ActiveWindow.Bounds)
			if err == nil {
				zoomed, zt, zerr := grounding.CropAndZoomJPEG(obs.FrameJPEG, cropROI, obs.SensitiveRects, grounding.DefaultZoomFactor)
				if errors.Is(zerr, grounding.ErrInspectSensitiveROI) {
					return domain.Rect{}, "", zerr
				}
				if zerr == nil {
					pt, _, verr := vlm.Resolve(ctx, anc.VLM.VisualDesc, zoomed)
					if verr == nil {
						if fullPt, merr := zt.MapCropToFull(pt); merr == nil {
							if _, hitErr := grounding.HitTest(fullPt, obs.Elements); hitErr != nil {
								return domain.Rect{}, "", hitErr
							}
							rect := pointToTargetRect(fullPt, 44, 32)
							if overlapsAnyRect(rect, obs.SensitiveRects) {
								return domain.Rect{}, "", grounding.ErrHitTestSensitiveTarget
							}
							return rect, "vlm_zoom", nil
						}
					}
				}
			}
		}
		frameForVLM := obs.FrameJPEG
		if len(obs.SensitiveRects) > 0 {
			redacted, rerr := maskSensitiveRectsJPEG(obs.FrameJPEG, obs.SensitiveRects)
			if rerr != nil {
				return domain.Rect{}, "", fmt.Errorf("skills: redact sensitive rects before VLM fallback: %w", rerr)
			}
			frameForVLM = redacted
		}
		pt, _, verr := vlm.Resolve(ctx, anc.VLM.VisualDesc, frameForVLM)
		if verr == nil && pt.Valid() {
			if _, hitErr := grounding.HitTest(pt, obs.Elements); hitErr != nil {
				return domain.Rect{}, "", hitErr
			}
			rect := pointToTargetRect(pt, 44, 32)
			if overlapsAnyRect(rect, obs.SensitiveRects) {
				return domain.Rect{}, "", grounding.ErrHitTestSensitiveTarget
			}
			return rect, "vlm", nil
		}
	}

	// Tier 3: Window-normalized relative_roi fallback (strictly [0..1] projected onto ActiveWindow.Bounds).
	if anc.RelativeROI != nil && obs.ActiveWindow.Bounds.Valid() {
		rect, err := anc.RelativeROI.ProjectToRect(obs.ActiveWindow.Bounds)
		if err != nil {
			return domain.Rect{}, "", err
		}
		center := domain.Point{X: rect.X + rect.Width/2, Y: rect.Y + rect.Height/2}
		if _, hitErr := grounding.HitTest(center, obs.Elements); hitErr != nil {
			return domain.Rect{}, "", hitErr
		}
		if overlapsAnyRect(rect, obs.SensitiveRects) {
			return domain.Rect{}, "", grounding.ErrHitTestSensitiveTarget
		}
		return rect, "relative_roi", nil
	}

	return domain.Rect{}, "", grounding.ErrNoGroundingSource
}

// maskSensitiveRectsJPEG irreversibly paints opaque black (#000000) masks over every sensitive
// rectangle in rawJPEG before a full-frame VLM grounding request is ever dispatched (Codex B1).
func maskSensitiveRectsJPEG(rawJPEG []byte, sensitiveRects []domain.Rect) ([]byte, error) {
	if len(sensitiveRects) == 0 {
		return rawJPEG, nil
	}
	if len(rawJPEG) == 0 {
		return nil, errors.New("empty JPEG frame")
	}
	src, err := jpeg.Decode(bytes.NewReader(rawJPEG))
	if err != nil {
		return nil, fmt.Errorf("decode JPEG: %w", err)
	}
	bounds := src.Bounds()
	rgba := image.NewRGBA(bounds)
	draw.Draw(rgba, bounds, src, bounds.Min, draw.Src)
	mask := image.NewUniform(color.RGBA{R: 0, G: 0, B: 0, A: 255})
	for _, r := range sensitiveRects {
		if !r.Valid() {
			continue
		}
		x0 := int(math.Floor(r.X))
		y0 := int(math.Floor(r.Y))
		x1 := int(math.Ceil(r.X + r.Width))
		y1 := int(math.Ceil(r.Y + r.Height))
		rect := image.Rect(x0, y0, x1, y1).Intersect(bounds)
		if !rect.Empty() {
			draw.Draw(rgba, rect, mask, image.Point{}, draw.Src)
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, rgba, &jpeg.Options{Quality: 85}); err != nil {
		return nil, fmt.Errorf("encode redacted JPEG: %w", err)
	}
	return out.Bytes(), nil
}

// BuildVisualCue compiles a SkillStep's VisualCue into validated read-only dsl.AnnotationCommands,
// enforcing dsl.ValidateAnnotation AND dsl.ValidateNotOverPasswordRects on every emitted command.
func BuildVisualCue(
	step SkillStep,
	stepIndex, totalSteps int,
	targetRect domain.Rect,
	canvasBounds domain.Rect,
	existing []domain.Rect,
	passwordRects []domain.Rect,
) ([]dsl.AnnotationCommand, error) {
	if !targetRect.Valid() {
		return nil, fmt.Errorf("%w: invalid target rect for visual cue", ErrInvalidSkill)
	}
	color := strings.TrimSpace(step.VisualCue.Color)
	if color == "" {
		color = "blue"
	}
	label := strings.TrimSpace(step.VisualCue.Label)
	if label == "" {
		label = fmt.Sprintf("Step %d/%d: %s", stepIndex+1, totalSteps, step.Title)
	}
	center := domain.Point{
		X: targetRect.X + targetRect.Width/2,
		Y: targetRect.Y + targetRect.Height/2,
	}
	avoid := append([]domain.Rect(nil), existing...)
	avoid = append(avoid, targetRect)
	avoid = append(avoid, passwordRects...)
	cardRect := dsl.ComputeNonOverlappingStepCard(center, 240, 56, avoid, canvasBounds)

	var rawCmds []dsl.AnnotationCommand
	prefix := fmt.Sprintf("skill-step-%d", stepIndex+1)
	switch step.VisualCue.Kind {
	case CueSpotlight:
		rawCmds = append(rawCmds,
			dsl.AnnotationCommand{
				Op:     dsl.AnnotRect,
				ID:     prefix + "-spot",
				Color:  color,
				Points: []domain.Point{{X: targetRect.X, Y: targetRect.Y}, {X: targetRect.X + targetRect.Width, Y: targetRect.Y + targetRect.Height}},
			},
			dsl.AnnotationCommand{
				Op:     dsl.AnnotLabel,
				ID:     prefix + "-lbl",
				Color:  color,
				Points: []domain.Point{{X: cardRect.X, Y: cardRect.Y + 16}},
				Text:   label,
			},
		)
	case CueGhostCursor:
		rawCmds = append(rawCmds,
			dsl.AnnotationCommand{
				Op:     dsl.AnnotPointer,
				ID:     prefix + "-ptr",
				Color:  color,
				Points: []domain.Point{center},
			},
			dsl.AnnotationCommand{
				Op:     dsl.AnnotLabel,
				ID:     prefix + "-lbl",
				Color:  color,
				Points: []domain.Point{{X: cardRect.X, Y: cardRect.Y + 16}},
				Text:   label,
			},
		)
	case CueStepCard:
		rawCmds = append(rawCmds,
			dsl.AnnotationCommand{
				Op:     dsl.AnnotRect,
				ID:     prefix + "-box",
				Color:  color,
				Points: []domain.Point{{X: targetRect.X, Y: targetRect.Y}, {X: targetRect.X + targetRect.Width, Y: targetRect.Y + targetRect.Height}},
			},
			dsl.AnnotationCommand{
				Op:     dsl.AnnotPlatter,
				ID:     prefix + "-card",
				Color:  color,
				Points: []domain.Point{{X: cardRect.X, Y: cardRect.Y}},
				Text:   label,
			},
		)
	case CueCallout:
		rad := math.Max(18, math.Min(targetRect.Width, targetRect.Height)/2)
		rawCmds = append(rawCmds,
			dsl.AnnotationCommand{
				Op:     dsl.AnnotCircle,
				ID:     prefix + "-ring",
				Color:  color,
				Points: []domain.Point{center},
				Radius: rad,
			},
			dsl.AnnotationCommand{
				Op:     dsl.AnnotPlatter,
				ID:     prefix + "-callout",
				Color:  color,
				Points: []domain.Point{{X: cardRect.X, Y: cardRect.Y}},
				Text:   label,
			},
		)
	default:
		return nil, fmt.Errorf("%w: unknown visual_cue.kind %q", ErrInvalidSkill, step.VisualCue.Kind)
	}

	out := make([]dsl.AnnotationCommand, 0, len(rawCmds))
	for _, cmd := range rawCmds {
		clean, err := dsl.ValidateAnnotation(cmd)
		if err != nil {
			return nil, err
		}
		if err := dsl.ValidateNotOverPasswordRects(clean, passwordRects); err != nil {
			return nil, err
		}
		out = append(out, clean)
	}
	return out, nil
}

// AdvanceWithObservation evaluates the active step's Precondition and PostconditionVerify checks
// and advances to the next step ONLY when verified.
func (s *SkillSession) AdvanceWithObservation(obs StepObservation) (StepAdvanceResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.completed || s.aborted || s.currentStep >= len(s.doc.Desktop.Steps) {
		return StepAdvanceResult{}, ErrSkillCompleted
	}
	step := s.doc.Desktop.Steps[s.currentStep]

	// Always check privacy hard floor first!
	if cls := s.privacyPolicy.ClassifyWindow(obs.ActiveWindow); cls.Matched {
		return StepAdvanceResult{
			Advanced:       false,
			PrivacyBlocked: true,
			Reason:         cls.ReasonCode,
		}, fmt.Errorf("%w (%s)", ErrSensitiveWindowBlocked, cls.ReasonCode)
	}

	now := obs.ObservedAt
	if now.IsZero() {
		now = s.nowFn()
	}

	pv := step.PostconditionVerify
	passedCount := 0
	var matchedReasons []string
	manualMatched := false

	for _, chk := range pv.Checks {
		ok, reason := s.evalCheckLocked(s.currentStep, chk, obs, now)
		if ok {
			passedCount++
			matchedReasons = append(matchedReasons, reason)
			if chk.Kind == CheckManualConfirm {
				manualMatched = true
			}
		}
	}

	var satisfied bool
	switch pv.Mode {
	case VerifyAllOf:
		satisfied = passedCount == len(pv.Checks)
	default:
		satisfied = passedCount > 0
	}
	if !satisfied {
		return StepAdvanceResult{
			Advanced:       false,
			CompletedIndex: -1,
			NextIndex:      s.currentStep,
			Reason:         "waiting_postcondition",
		}, nil
	}

	// Corroborate non-manual automatic advances when explicit Before/After window+diff evidence is provided.
	if !manualMatched && obs.BeforeWindow.WindowID != "" && obs.AfterFrame == nil && !obs.DirtyDiff.IsBaseline && obs.DirtyDiff.ChangedCells == 0 && obs.ObservedAXLabel == "" && obs.BeforeWindow.Title == obs.ActiveWindow.Title {
		verdict := decision.VerifyDoneClaim(decision.DoneEvidence{
			BeforeWindow: obs.BeforeWindow,
			AfterWindow:  obs.ActiveWindow,
			PixelDiff:    obs.DirtyDiff,
		})
		if !verdict.Accepted {
			return StepAdvanceResult{
				Advanced:       false,
				CompletedIndex: -1,
				NextIndex:      s.currentStep,
				Reason:         verdict.Reason,
			}, nil
		}
	}

	completedIdx := s.currentStep
	s.currentStep++
	s.settleStepIdx = -1
	s.settleSince = time.Time{}
	s.lastSettleImg = nil
	allDone := s.currentStep >= len(s.doc.Desktop.Steps)
	if allDone {
		s.completed = true
	}
	return StepAdvanceResult{
		Advanced:       true,
		CompletedIndex: completedIdx,
		NextIndex:      s.currentStep,
		AllDone:        allDone,
		Reason:         strings.Join(matchedReasons, "+"),
	}, nil
}

// BuildActionProposal constructs a broker-gated SkillActionProposalRequest for M1.5 assisted_confirm mode.
// Strictly refuses in M1 / guide_only mode, NEVER executes OS input, and ALWAYS stamps SkillTaint=true
// and RequireExplicitApproval=true so SafetyBroker + cmd/dive-approval remain authoritative.
func (s *SkillSession) BuildActionProposal(ctx context.Context, obs StepObservation) (*SkillActionProposalRequest, error) {
	s.mu.Lock()
	if s.m1Only || s.effectiveMode != ExecModeAssistedConfirm {
		s.mu.Unlock()
		return nil, ErrGuideOnlyMode
	}
	if s.completed || s.aborted || s.currentStep >= len(s.doc.Desktop.Steps) {
		s.mu.Unlock()
		return nil, ErrSkillCompleted
	}
	stepIdx := s.currentStep
	step := s.doc.Desktop.Steps[stepIdx]
	skillName := s.doc.Name
	riskCeiling := s.doc.Desktop.RiskCeiling.ToDomainRisk()
	summary := s.renderText(step.Title)
	s.mu.Unlock()

	targetRect, source, err := s.ResolveCurrentStepAnchor(ctx, obs)
	if err != nil {
		return nil, err
	}

	kind := domain.ActionClick
	var keys []string
	var deltaY float64
	if step.ActionHint != nil {
		kind = step.ActionHint.Kind
		keys = slices.Clone(step.ActionHint.Keys)
		deltaY = step.ActionHint.DeltaY
		if strings.TrimSpace(step.ActionHint.Summary) != "" {
			summary = step.ActionHint.Summary
		}
	}
	center := domain.Point{
		X: targetRect.X + targetRect.Width/2,
		Y: targetRect.Y + targetRect.Height/2,
	}
	act := domain.Action{
		Kind:           kind,
		TargetPoint:    center,
		DeltaY:         deltaY,
		Keys:           keys,
		TargetWindowID: obs.ActiveWindow.WindowID,
		TargetPID:      0, // MUST remain 0 for proposers; SafetyBroker stamps authoritative TargetPID!
		Summary:        summary,
		BaseRisk:       riskCeiling,
	}
	return &SkillActionProposalRequest{
		SkillName:               skillName,
		StepID:                  step.ID,
		StepIndex:               stepIdx,
		Action:                  act,
		TargetRect:              targetRect,
		AnchorSource:            source,
		RiskCeiling:             riskCeiling,
		SkillTaint:              true,
		RequireExplicitApproval: true,
	}, nil
}

func (s *SkillSession) evalCheckLocked(stepIdx int, chk PostconditionCheck, obs StepObservation, now time.Time) (bool, string) {
	switch chk.Kind {
	case CheckManualConfirm:
		if obs.ManualConfirm {
			return true, "manual_confirm"
		}
		return false, ""

	case CheckAXLabelChange:
		obsLbl := strings.TrimSpace(obs.ObservedAXLabel)
		if obsLbl == "" {
			return false, ""
		}
		if strings.EqualFold(obsLbl, strings.TrimSpace(obs.InitialAXLabel)) {
			return false, ""
		}
		low := strings.ToLower(obsLbl)
		for _, exp := range chk.ExpectedContains {
			if strings.Contains(low, strings.ToLower(strings.TrimSpace(exp))) {
				return true, "ax_label_change"
			}
		}
		return false, ""

	case CheckWindowTitleChange:
		curTitle := strings.TrimSpace(obs.ActiveWindow.Title)
		if curTitle == "" {
			return false, ""
		}
		if strings.EqualFold(curTitle, strings.TrimSpace(obs.BeforeWindow.Title)) {
			return false, ""
		}
		low := strings.ToLower(curTitle)
		for _, exp := range chk.ExpectedContains {
			if strings.Contains(low, strings.ToLower(strings.TrimSpace(exp))) {
				return true, "window_title_change"
			}
		}
		return false, ""

	case CheckROIPixelDelta:
		if chk.ROIRelative == nil {
			return false, ""
		}
		minRatio := chk.MinDeltaRatio
		if minRatio <= 0 {
			minRatio = 0.02
		}
		// Path 1: Direct RGBA Before/After comparison projected onto frame bounds.
		if obs.BeforeFrame != nil && obs.AfterFrame != nil {
			winBounds := obs.ActiveWindow.Bounds
			if !winBounds.Valid() {
				b := obs.AfterFrame.Bounds()
				winBounds = domain.Rect{X: float64(b.Min.X), Y: float64(b.Min.Y), Width: float64(b.Dx()), Height: float64(b.Dy())}
			}
			proj, err := chk.ROIRelative.ProjectToRect(winBounds)
			if err == nil {
				ratio := rgbaROIDeltaRatio(obs.BeforeFrame, obs.AfterFrame, rectToImageRect(proj))
				if ratio >= minRatio {
					return true, "roi_pixel_delta"
				}
			}
		}
		// Path 2: DirtyGridTracker BFS overlap corroboration.
		if !obs.DirtyDiff.IsBaseline && obs.DirtyDiff.ChangedRatio >= minRatio {
			if dirtyRectsIntersectRelative(obs.DirtyDiff.DirtyRects, *chk.ROIRelative) {
				return true, "roi_dirty_grid_delta"
			}
		}
		return false, ""

	case CheckROISettled:
		if chk.ROIRelative == nil || obs.AfterFrame == nil {
			return false, ""
		}
		winBounds := obs.ActiveWindow.Bounds
		if !winBounds.Valid() {
			b := obs.AfterFrame.Bounds()
			winBounds = domain.Rect{X: float64(b.Min.X), Y: float64(b.Min.Y), Width: float64(b.Dx()), Height: float64(b.Dy())}
		}
		proj, err := chk.ROIRelative.ProjectToRect(winBounds)
		if err != nil {
			return false, ""
		}
		roi := rectToImageRect(proj)
		if s.settleStepIdx != stepIdx || s.lastSettleImg == nil {
			s.settleStepIdx = stepIdx
			s.lastSettleImg = cloneRGBAImage(obs.AfterFrame)
			s.settleSince = now
			return false, ""
		}
		if rgbaROIDeltaRatio(s.lastSettleImg, obs.AfterFrame, roi) >= 0.02 {
			s.lastSettleImg = cloneRGBAImage(obs.AfterFrame)
			s.settleSince = now
			return false, ""
		}
		stableDur := time.Duration(chk.StableMS) * time.Millisecond
		if now.Sub(s.settleSince) >= stableDur {
			return true, "roi_settled"
		}
		return false, ""

	default:
		return false, ""
	}
}

func (s *SkillSession) renderText(tmpl string) string {
	if len(s.boundParams) == 0 || !strings.Contains(tmpl, "{{") {
		return tmpl
	}
	out := tmpl
	for k, v := range s.boundParams {
		if _, isSecret := s.secretParamNames[k]; isSecret {
			out = strings.ReplaceAll(out, "{{"+k+"}}", "[MANUAL_INPUT]")
			continue
		}
		out = strings.ReplaceAll(out, "{{"+k+"}}", v)
	}
	return out
}

func bindSkillParameters(defs []SkillParameter, provided map[string]string) (map[string]string, map[string]struct{}, error) {
	bound := make(map[string]string, len(defs))
	secrets := make(map[string]struct{})
	for _, p := range defs {
		if p.Secret {
			secrets[p.Name] = struct{}{}
			if provided != nil && strings.TrimSpace(provided[p.Name]) != "" {
				return nil, nil, fmt.Errorf("%w: secret parameter %q cannot be passed into SkillSession (must be entered directly by user)", ErrInvalidParameterValue, p.Name)
			}
			continue
		}
		val := p.Default
		if provided != nil {
			if raw, ok := provided[p.Name]; ok {
				val = strings.TrimSpace(raw)
			}
		}
		if val == "" {
			if p.Required {
				return nil, nil, fmt.Errorf("%w: missing required parameter %q", ErrInvalidParameterValue, p.Name)
			}
			continue
		}
		if err := checkSafeText("param."+p.Name, val); err != nil {
			return nil, nil, err
		}
		switch p.Type {
		case ParamEnum:
			if !slices.Contains(p.AllowedValues, val) {
				return nil, nil, fmt.Errorf("%w: parameter %q value %q not in allowed_values", ErrInvalidParameterValue, p.Name, val)
			}
		case ParamInt:
			if _, err := strconv.Atoi(val); err != nil {
				return nil, nil, fmt.Errorf("%w: parameter %q expects integer", ErrInvalidParameterValue, p.Name)
			}
		case ParamBool:
			if val != "true" && val != "false" {
				return nil, nil, fmt.Errorf("%w: parameter %q expects true/false", ErrInvalidParameterValue, p.Name)
			}
		}
		bound[p.Name] = val
	}
	return bound, secrets, nil
}

func matchAXAnchor(ax *AXAnchor, elements []grounding.Element, sensitiveRects []domain.Rect) (domain.Rect, bool, error) {
	wantRole := NormalizeAXRole(ax.Role)
	var matched []grounding.Element
	for _, el := range elements {
		if !el.Enabled || !el.Bounds.Valid() {
			continue
		}
		if el.Sensitive || isSensitiveAXRole(el.Role) {
			continue
		}
		if wantRole != "" && NormalizeAXRole(el.Role) != wantRole {
			continue
		}
		if len(ax.NameContains) > 0 && !containsAnyFold(el.Name, ax.NameContains) {
			continue
		}
		if len(ax.ParentTitleContains) > 0 && !containsAnyFold(el.ParentTitle, ax.ParentTitleContains) {
			continue
		}
		matched = append(matched, el)
	}
	if len(matched) == 0 {
		return domain.Rect{}, false, nil
	}
	// Pick smallest-area match deterministically (most specific control).
	best := matched[0]
	bestArea := best.Bounds.Width * best.Bounds.Height
	for _, m := range matched[1:] {
		if a := m.Bounds.Width * m.Bounds.Height; a < bestArea {
			best = m
			bestArea = a
		}
	}
	if _, err := grounding.HitTest(best.Center(), elements); err != nil {
		return domain.Rect{}, false, err
	}
	if overlapsAnyRect(best.Bounds, sensitiveRects) {
		return domain.Rect{}, false, grounding.ErrHitTestSensitiveTarget
	}
	return best.Bounds, true, nil
}

func containsAnyFold(haystack string, needles []string) bool {
	low := strings.ToLower(strings.TrimSpace(haystack))
	if low == "" {
		return false
	}
	for _, n := range needles {
		norm := strings.ToLower(strings.TrimSpace(n))
		if norm != "" && strings.Contains(low, norm) {
			return true
		}
	}
	return false
}

func pointToTargetRect(pt domain.Point, w, h float64) domain.Rect {
	x := pt.X - w/2
	y := pt.Y - h/2
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	return domain.Rect{X: x, Y: y, Width: w, Height: h}
}

func overlapsAnyRect(r domain.Rect, rects []domain.Rect) bool {
	if !r.Valid() {
		return false
	}
	for _, other := range rects {
		if !other.Valid() {
			continue
		}
		if r.X < other.X+other.Width && r.X+r.Width > other.X &&
			r.Y < other.Y+other.Height && r.Y+r.Height > other.Y {
			return true
		}
	}
	return false
}

func dirtyRectsIntersectRelative(dirty []decision.DirtyRect, roi RelativeROI) bool {
	rx1 := roi.X + roi.Width
	ry1 := roi.Y + roi.Height
	for _, dr := range dirty {
		if dr.X0 < rx1 && dr.X1 > roi.X && dr.Y0 < ry1 && dr.Y1 > roi.Y {
			return true
		}
	}
	return false
}

func rectToImageRect(r domain.Rect) image.Rectangle {
	return image.Rect(int(math.Floor(r.X)), int(math.Floor(r.Y)), int(math.Ceil(r.X+r.Width)), int(math.Ceil(r.Y+r.Height)))
}

func rgbaROIDeltaRatio(a, b *image.RGBA, roi image.Rectangle) float64 {
	if a == nil || b == nil || a.Bounds() != b.Bounds() {
		return 0
	}
	box := roi.Intersect(a.Bounds())
	if box.Empty() {
		return 0
	}
	total, changed := 0, 0
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			o1 := a.PixOffset(x, y)
			o2 := b.PixOffset(x, y)
			dr := absInt(int(a.Pix[o1]) - int(b.Pix[o2]))
			dg := absInt(int(a.Pix[o1+1]) - int(b.Pix[o2+1]))
			db := absInt(int(a.Pix[o1+2]) - int(b.Pix[o2+2]))
			if dr > 20 || dg > 20 || db > 20 {
				changed++
			}
			total++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(changed) / float64(total)
}

func cloneRGBAImage(src *image.RGBA) *image.RGBA {
	if src == nil {
		return nil
	}
	dst := image.NewRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
