package skills

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/decision"
	"github.com/web-casa/divemakeup/internal/decision/grounding"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/privacy"
	"github.com/web-casa/divemakeup/internal/telemetry"
)

const (
	DefaultMaxRecordedFrames = 120
	DefaultMaxRecordDuration = 10 * time.Minute
	DefaultMaxVoiceSegments  = 240
	DefaultSettleWindow      = 600 * time.Millisecond
	DefaultDetourWindow      = 12 * time.Second
	DefaultDetourSimilarity  = 0.96
	voiceAlignBeforeWindow   = 2500 * time.Millisecond
	voiceAlignAfterWindow    = 1500 * time.Millisecond
)

var (
	// ErrHumanApprovalRequired refuses saving a recorded skill draft without explicit human sign-off.
	ErrHumanApprovalRequired = errors.New("skills: human review and explicit approval are required before saving recorded skill")

	// ErrRecordingStopped indicates frames/voice were submitted while recorder is not active.
	ErrRecordingStopped = errors.New("skills: recorder is not actively recording")

	// ErrRecordingLimitReached indicates bounded frame count or duration cap has been reached.
	ErrRecordingLimitReached = errors.New("skills: recording safety cap reached (max frames or max duration)")

	// ErrDryRunIncomplete refuses marking a skill verified before all dry-run steps pass.
	ErrDryRunIncomplete = errors.New("skills: dry-run verification has not passed all steps")

	// ErrDraftApprovalMismatch indicates the approved SHA-256 does not match the immutable rendered draft snapshot.
	ErrDraftApprovalMismatch = errors.New("skills: approved draft hash does not match rendered markdown")

	// ErrSkillAlreadyExists refuses overwriting an existing skill directory when allowOverwrite is false.
	ErrSkillAlreadyExists = errors.New("skills: skill directory already exists")

	// ErrFallbackNotAnchorVerifiable refuses promoting an anchorless standard fallback skill to anchor-verified status.
	ErrFallbackNotAnchorVerifiable = errors.New("skills: standard fallback skill has no screen anchors and cannot be marked anchor-verified")

	emailPIIRe = regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`)
	jwtPIIRe   = regexp.MustCompile(`\beyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}\b`)
	ipv4PIIRe  = regexp.MustCompile(`\b(?:10\.\d{1,3}|172\.(?:1[6-9]|2\d|3[01])|192\.168)\.\d{1,3}\.\d{1,3}\b`)
	phonePIIRe = regexp.MustCompile(`(?:\+?\d{1,3}[\s\-]?)?(?:\(\d{2,4}\)[\s\-]?|\d{3,4}[\s\-])\d{3,4}[\s\-]\d{4}\b`)
)

// RecorderOptions configures Phase A M1 read-only observation recording.
type RecorderOptions struct {
	Policy       privacy.Policy
	LockedAppID  string // Optional single-app privacy lock (frames from other apps become privacy gaps)
	MaxFrames    int
	MaxDuration  time.Duration
	SettleWindow time.Duration
	NowFn        func() time.Time
}

// RecordObservationInput is one M1 read-only frame/window/AX observation submitted to SkillRecorder.
// Zero raw keystrokes, zero clipboard contents, and zero OS input hooks are ever accepted.
type RecordObservationInput struct {
	ObservedAt     time.Time // Monotonic clock timestamp
	ActiveWindow   domain.WindowIdentity
	CursorPos      *domain.Point      // Display-space cursor position (immediately converted to normalized [0..1]!)
	UnderCursorAX  *grounding.Element // Optional read-only AX control under cursor
	FrameRGBA      *image.RGBA        // Optional raw RGBA keyframe (SensitiveRects masked immediately in memory)
	SensitiveRects []domain.Rect      // Frame-local sensitive/password rects to black-mask irreversibly
	ManualBookmark bool               // Optional explicit "Mark as step" trigger
}

// RecordedFrameEvent is a privacy-filtered, memory-bounded Phase A observation sample.
type RecordedFrameEvent struct {
	Seq              uint64
	ObservedAt       time.Time
	ActiveWindow     domain.WindowIdentity
	CursorRelPos     *domain.Point // Window-normalized [0..1]
	UnderCursorAX    *grounding.Element
	SensitiveOmitted bool
	LumaGrid         [decision.DirtyGridRows * decision.DirtyGridCols]uint8
	HasGrid          bool
	DirtyDiff        decision.GridDiffResult
	MaskedRectCount  int
	PrivacyGap       bool
	PrivacyReason    string
	ManualBookmark   bool
	FrameRGBA        *image.RGBA // Only retained after passing privacy floor + black-masking SensitiveRects
}

// VoiceNarrationSegment captures a timestamped, immediately scrubbed voice transcript utterance.
type VoiceNarrationSegment struct {
	ObservedAt time.Time
	Text       string
}

// RecorderPrivacyReport summarizes deterministic privacy protections applied during recording.
type RecorderPrivacyReport struct {
	DroppedSensitiveFrames int `json:"dropped_sensitive_frames"`
	MaskedSensitiveRects   int `json:"masked_sensitive_rects"`
	OmittedSensitiveAX     int `json:"omitted_sensitive_ax"`
	RedactedTextCount      int `json:"redacted_text_count"`
	CollapsedDetours       int `json:"collapsed_detours"`
}

// RecordedStepDraft is one coalesced, scrubbed candidate step produced by Phase B.
type RecordedStepDraft struct {
	ID              string        `json:"id"`
	Title           string        `json:"title"`
	Instruction     string        `json:"instruction"`
	VoiceAligned    string        `json:"voice_aligned,omitempty"`
	AXRole          string        `json:"ax_role,omitempty"`
	AXName          string        `json:"ax_name,omitempty"`
	RelativeROI     RelativeROI   `json:"relative_roi"`
	VisualCueKind   VisualCueKind `json:"visual_cue_kind"`
	ExpectedWindow  string        `json:"expected_window,omitempty"`
	ExpectedAXLabel string        `json:"expected_ax_label,omitempty"`
	MinDeltaRatio   float64       `json:"min_delta_ratio"`
	CollapsedDetour bool          `json:"collapsed_detour"`
	ObservedAt      time.Time     `json:"-"`
}

// RecordedSkillDraft is the Phase B/C human-reviewable skill draft (always Unverified until Phase D dry-run).
type RecordedSkillDraft struct {
	Name          string                `json:"name"`
	Description   string                `json:"description"`
	OS            []string              `json:"os"`
	TargetApp     AppMatchRule          `json:"target_app"`
	Steps         []RecordedStepDraft   `json:"steps"`
	PrivacyReport RecorderPrivacyReport `json:"privacy_report"`
	Unverified    bool                  `json:"unverified"`
}

// SkillRecorder implements Phase A (M1 zero-hook read-only observation recording) with
// hard privacy floors, bounded memory, and voice narration capture.
type SkillRecorder struct {
	mu           sync.Mutex
	policy       privacy.Policy
	lockedAppID  string
	maxFrames    int
	maxDuration  time.Duration
	settleWindow time.Duration
	nowFn        func() time.Time
	dirtyTracker *decision.DirtyGridTracker

	recording     bool
	startedAt     time.Time
	seq           uint64
	events        []RecordedFrameEvent
	voice         []VoiceNarrationSegment
	privacyReport RecorderPrivacyReport
}

// NewSkillRecorder initializes a bounded M1 read-only skill recorder.
func NewSkillRecorder(opts RecorderOptions) *SkillRecorder {
	maxFrames := opts.MaxFrames
	if maxFrames <= 0 || maxFrames > 512 {
		maxFrames = DefaultMaxRecordedFrames
	}
	maxDur := opts.MaxDuration
	if maxDur <= 0 || maxDur > 30*time.Minute {
		maxDur = DefaultMaxRecordDuration
	}
	settle := opts.SettleWindow
	if settle <= 0 {
		settle = DefaultSettleWindow
	}
	nowFn := opts.NowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	return &SkillRecorder{
		policy:       privacy.MergeWithDefaults(opts.Policy),
		lockedAppID:  strings.TrimSpace(opts.LockedAppID),
		maxFrames:    maxFrames,
		maxDuration:  maxDur,
		settleWindow: settle,
		nowFn:        nowFn,
		dirtyTracker: decision.NewDirtyGridTracker(12, 2),
	}
}

// Start begins a fresh recording session, clearing any previous in-memory trajectory.
func (r *SkillRecorder) Start() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.recording = true
	r.startedAt = r.nowFn()
	r.seq = 0
	r.events = nil
	r.voice = nil
	r.privacyReport = RecorderPrivacyReport{}
	r.dirtyTracker.Reset()
}

// Stop halts recording and returns the current privacy summary.
func (r *SkillRecorder) Stop() RecorderPrivacyReport {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.recording = false
	return r.privacyReport
}

// IsRecording reports whether Phase A capture is active.
func (r *SkillRecorder) IsRecording() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.recording
}

// ObserveFrame ingests one M1 read-only observation snapshot under strict fail-closed privacy guards:
//   - Sensitive windows (password managers, lock screen, UAC, SecureInput, banking/login) are IMMEDIATELY dropped
//     and replaced with a text-free PrivacyGap placeholder.
//   - SensitiveRects are irreversibly black-masked (#000000) in memory BEFORE retention.
//   - Sensitive AX nodes are discarded completely.
//   - All retained strings are scrubbed via RedactUserHomePath + FastSecretPrefilter + RedactString + PII patterns.
func (r *SkillRecorder) ObserveFrame(in RecordObservationInput) (RecordedFrameEvent, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.recording {
		return RecordedFrameEvent{}, ErrRecordingStopped
	}
	now := in.ObservedAt
	if now.IsZero() {
		now = r.nowFn()
	}
	if !r.startedAt.IsZero() && now.Sub(r.startedAt) > r.maxDuration {
		r.recording = false
		return RecordedFrameEvent{}, ErrRecordingLimitReached
	}
	if len(r.events) >= r.maxFrames {
		r.recording = false
		return RecordedFrameEvent{}, ErrRecordingLimitReached
	}

	r.seq++

	// 1. Hard privacy floor check on active window (password managers / OS auth / SecureInput / banking).
	if cls := r.policy.ClassifyWindow(in.ActiveWindow); cls.Matched {
		r.privacyReport.DroppedSensitiveFrames++
		gap := RecordedFrameEvent{
			Seq:           r.seq,
			ObservedAt:    now,
			PrivacyGap:    true,
			PrivacyReason: cls.ReasonCode,
		}
		r.events = append(r.events, gap)
		return gap, nil
	}

	// 2. PasswordGuard evaluation (SecureInput or withhold policy drops entire frame).
	pwRects := domainRectsToImageRects(in.SensitiveRects)
	verdict := privacy.EvaluatePasswordGuard(in.ActiveWindow, pwRects, privacy.PasswordModeRedact)
	if verdict.WithholdFrame {
		r.privacyReport.DroppedSensitiveFrames++
		gap := RecordedFrameEvent{
			Seq:           r.seq,
			ObservedAt:    now,
			PrivacyGap:    true,
			PrivacyReason: verdict.Reason,
		}
		r.events = append(r.events, gap)
		return gap, nil
	}

	// 3. Single-app privacy lock check (if user bound recording to one app).
	if r.lockedAppID != "" && !strings.EqualFold(strings.TrimSpace(in.ActiveWindow.AppID), r.lockedAppID) {
		r.privacyReport.DroppedSensitiveFrames++
		gap := RecordedFrameEvent{
			Seq:           r.seq,
			ObservedAt:    now,
			PrivacyGap:    true,
			PrivacyReason: "single_app_lock_other_app",
		}
		r.events = append(r.events, gap)
		return gap, nil
	}

	// 4. Clone and irreversibly mask SensitiveRects in FrameRGBA BEFORE computing grids or retaining pixels.
	var maskedImg *image.RGBA
	maskedCount := 0
	if in.FrameRGBA != nil {
		maskedImg = cloneRGBAImage(in.FrameRGBA)
		if len(verdict.MaskRects) > 0 {
			maskedCount = blackMaskRects(maskedImg, verdict.MaskRects)
			r.privacyReport.MaskedSensitiveRects += maskedCount
		}
	}

	// 5. Scrub window metadata (NEVER retain raw home paths or secrets).
	cleanWin := in.ActiveWindow
	scrubbedTitle, titleRedacted := ScrubSensitiveText(cleanWin.Title)
	cleanWin.Title = scrubbedTitle
	if titleRedacted {
		r.privacyReport.RedactedTextCount++
	}

	// 6. Convert cursor display coordinates to window-normalized [0..1] (NEVER store absolute screen coords).
	var relCursor *domain.Point
	if in.CursorPos != nil && in.CursorPos.Valid() && cleanWin.Bounds.Valid() {
		rx := clamp01((in.CursorPos.X - cleanWin.Bounds.X) / cleanWin.Bounds.Width)
		ry := clamp01((in.CursorPos.Y - cleanWin.Bounds.Y) / cleanWin.Bounds.Height)
		relCursor = &domain.Point{X: rx, Y: ry}
	}

	// 7. Filter and scrub optional read-only AX element under cursor.
	var cleanAX *grounding.Element
	sensitiveOmitted := false
	if in.UnderCursorAX != nil {
		if in.UnderCursorAX.Sensitive || isSensitiveAXRole(in.UnderCursorAX.Role) {
			sensitiveOmitted = true
			r.privacyReport.OmittedSensitiveAX++
		} else {
			axCopy := *in.UnderCursorAX
			var redName, redParent bool
			axCopy.Name, redName = ScrubSensitiveText(axCopy.Name)
			axCopy.ParentTitle, redParent = ScrubSensitiveText(axCopy.ParentTitle)
			if redName || redParent {
				r.privacyReport.RedactedTextCount++
			}
			cleanAX = &axCopy
		}
	}

	// 8. Compute 64x36 grayscale luma grid & BFS dirty rects on the ALREADY-MASKED image.
	var grid [decision.DirtyGridRows * decision.DirtyGridCols]uint8
	hasGrid := false
	var diff decision.GridDiffResult
	if maskedImg != nil {
		grid = decision.ComputeLumaGrid64x36(maskedImg)
		hasGrid = true
		diff = r.dirtyTracker.ObserveGrid(grid)
	}

	ev := RecordedFrameEvent{
		Seq:              r.seq,
		ObservedAt:       now,
		ActiveWindow:     cleanWin,
		CursorRelPos:     relCursor,
		UnderCursorAX:    cleanAX,
		SensitiveOmitted: sensitiveOmitted,
		LumaGrid:         grid,
		HasGrid:          hasGrid,
		DirtyDiff:        diff,
		MaskedRectCount:  maskedCount,
		ManualBookmark:   in.ManualBookmark,
		FrameRGBA:        maskedImg,
	}
	r.events = append(r.events, ev)
	return ev, nil
}

// RecordVoiceSegment captures a timestamped user narration utterance and immediately scrubs PII/secrets.
func (r *SkillRecorder) RecordVoiceSegment(at time.Time, rawText string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.recording {
		return ErrRecordingStopped
	}
	if len(r.voice) >= DefaultMaxVoiceSegments {
		return ErrRecordingLimitReached
	}
	if at.IsZero() {
		at = r.nowFn()
	}
	scrubbed, redacted := ScrubSensitiveText(rawText)
	if redacted {
		r.privacyReport.RedactedTextCount++
	}
	scrubbed = strings.TrimSpace(scrubbed)
	if scrubbed == "" {
		return nil
	}
	r.voice = append(r.voice, VoiceNarrationSegment{
		ObservedAt: at,
		Text:       scrubbed,
	})
	return nil
}

// Events returns a snapshot slice of recorded observation events (for UI preview / testing).
func (r *SkillRecorder) Events() []RecordedFrameEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]RecordedFrameEvent, len(r.events))
	copy(out, r.events)
	return out
}

// EventCount returns the number of non-privacy-gap observation frames captured so far.
func (r *SkillRecorder) EventCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, ev := range r.events {
		if !ev.PrivacyGap {
			n++
		}
	}
	return n
}

// PrivacyReport returns a snapshot of the current recording session's privacy counters.
func (r *SkillRecorder) PrivacyReport() RecorderPrivacyReport {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.privacyReport
}

// BuildDraft executes Phase B (event coalescing, detour pruning, voice-visual alignment, final scrubbing)
// and returns a human-reviewable RecordedSkillDraft (always Unverified=true).
func (r *SkillRecorder) BuildDraft(skillName, description string) (RecordedSkillDraft, error) {
	r.mu.Lock()
	events := append([]RecordedFrameEvent(nil), r.events...)
	voice := append([]VoiceNarrationSegment(nil), r.voice...)
	report := r.privacyReport
	settle := r.settleWindow
	r.mu.Unlock()

	return CoalesceToDraft(skillName, description, events, voice, report, settle)
}

// CoalesceToDraft runs Phase B pure-Go event coalescing on a recorded observation trajectory:
//  1. Filters out PrivacyGap placeholders.
//  2. Merges noisy intermediate transitions occurring within settleWindow into settled steps.
//  3. Collapses backtrack/undo detours (>96% luma grid similarity returning to an earlier state).
//  4. Aligns voice narration segments within [-2.5s, +1.5s] to each transition step.
func CoalesceToDraft(
	skillName, description string,
	events []RecordedFrameEvent,
	voice []VoiceNarrationSegment,
	report RecorderPrivacyReport,
	settleWindow time.Duration,
) (RecordedSkillDraft, error) {
	if settleWindow <= 0 {
		settleWindow = DefaultSettleWindow
	}
	cleanName := sanitizeSkillSlug(skillName)
	if !isValidSlug(cleanName, MaxSkillNameLen) {
		cleanName = "recorded-desktop-skill"
	}
	cleanDesc, red := ScrubSensitiveText(strings.TrimSpace(description))
	if red {
		report.RedactedTextCount++
	}

	// Collect non-gap events.
	var valid []RecordedFrameEvent
	for _, ev := range events {
		if ev.PrivacyGap {
			continue
		}
		valid = append(valid, ev)
	}
	if len(valid) == 0 {
		return RecordedSkillDraft{}, fmt.Errorf("%w: no non-sensitive frames recorded", ErrInvalidSkill)
	}

	// Step 1: Identify significant transitions and coalesce bursts inside settleWindow.
	type transitionCluster struct {
		anchorEv  RecordedFrameEvent
		settledEv RecordedFrameEvent
		beforeEv  *RecordedFrameEvent
	}
	var clusters []transitionCluster
	var lastBaseline *RecordedFrameEvent

	for i := range valid {
		ev := valid[i]
		isTransition := ev.ManualBookmark ||
			(lastBaseline == nil) ||
			ev.ActiveWindow.Title != lastBaseline.ActiveWindow.Title ||
			ev.ActiveWindow.AppID != lastBaseline.ActiveWindow.AppID ||
			(!ev.DirtyDiff.IsBaseline && ev.DirtyDiff.ChangedRatio >= 0.015) ||
			(ev.UnderCursorAX != nil && (lastBaseline.UnderCursorAX == nil || ev.UnderCursorAX.Name != lastBaseline.UnderCursorAX.Name))

		if !isTransition {
			continue
		}

		// Merge into the previous cluster if inside settleWindow and not an explicit bookmark.
		if len(clusters) > 0 && !ev.ManualBookmark {
			prev := &clusters[len(clusters)-1]
			if ev.ObservedAt.Sub(prev.settledEv.ObservedAt) <= settleWindow &&
				ev.ActiveWindow.AppID == prev.settledEv.ActiveWindow.AppID {
				prev.settledEv = ev
				if prev.anchorEv.UnderCursorAX == nil && ev.UnderCursorAX != nil {
					prev.anchorEv.UnderCursorAX = ev.UnderCursorAX
				}
				if prev.anchorEv.CursorRelPos == nil && ev.CursorRelPos != nil {
					prev.anchorEv.CursorRelPos = ev.CursorRelPos
				}
				lastBaseline = &prev.settledEv
				continue
			}
		}

		var beforeCopy *RecordedFrameEvent
		if lastBaseline != nil {
			bc := *lastBaseline
			beforeCopy = &bc
		}
		clusters = append(clusters, transitionCluster{
			anchorEv:  ev,
			settledEv: ev,
			beforeEv:  beforeCopy,
		})
		lastBaseline = &clusters[len(clusters)-1].settledEv
	}

	// Step 2: Detour / undo pruning (>96% luma similarity returning to prior state within DefaultDetourWindow).
	collapsed := make([]bool, len(clusters))
	for i := 1; i < len(clusters); i++ {
		if collapsed[i] || clusters[i].anchorEv.ManualBookmark {
			continue
		}
		cur := clusters[i].settledEv
		if !cur.HasGrid {
			continue
		}
		// Compare against cluster i-1's beforeEv (meaning cluster i-1 did something and cluster i undid it).
		if clusters[i-1].beforeEv != nil && clusters[i-1].beforeEv.HasGrid &&
			!clusters[i-1].anchorEv.ManualBookmark &&
			cur.ObservedAt.Sub(clusters[i-1].anchorEv.ObservedAt) <= DefaultDetourWindow &&
			cur.ActiveWindow.AppID == clusters[i-1].beforeEv.ActiveWindow.AppID &&
			cur.ActiveWindow.Title == clusters[i-1].beforeEv.ActiveWindow.Title {
			sim := lumaGridSimilarity(cur.LumaGrid, clusters[i-1].beforeEv.LumaGrid)
			if sim >= DefaultDetourSimilarity {
				collapsed[i-1] = true
				collapsed[i] = true
				report.CollapsedDetours++
			}
		}
	}

	// Step 3: Build TargetApp rule from primary observed window.
	primaryWin := valid[0].ActiveWindow
	targetApp := buildAppRuleFromWindow(primaryWin)

	// Step 4: Emit RecordedStepDraft items with aligned voice narration.
	voiceUsed := make([]bool, len(voice))
	var steps []RecordedStepDraft
	stepNum := 0
	for i, cl := range clusters {
		ev := cl.anchorEv
		settled := cl.settledEv

		// Align voice narration segments within [-2.5s, +1.5s].
		var alignedParts []string
		for vi, seg := range voice {
			if voiceUsed[vi] {
				continue
			}
			delta := seg.ObservedAt.Sub(ev.ObservedAt)
			if delta >= -voiceAlignBeforeWindow && delta <= voiceAlignAfterWindow {
				alignedParts = append(alignedParts, seg.Text)
				voiceUsed[vi] = true
			}
		}
		voiceText := strings.Join(alignedParts, " ")

		roi := deriveRelativeROI(ev, settled)
		var axRole, axName string
		if ev.UnderCursorAX != nil && !ev.UnderCursorAX.Sensitive && !isSensitiveAXRole(ev.UnderCursorAX.Role) {
			axRole = NormalizeAXRole(ev.UnderCursorAX.Role)
			axName = strings.TrimSpace(ev.UnderCursorAX.Name)
		}

		stepNum++
		title := fmt.Sprintf("Step %d", stepNum)
		if axName != "" {
			title = fmt.Sprintf("Interact with %s", truncateSummaryUTF8(axName, 48))
		} else if voiceText != "" {
			title = truncateSummaryUTF8(voiceText, 64)
		}
		instruction := voiceText
		if instruction == "" {
			if axName != "" {
				instruction = fmt.Sprintf("Click %s in %s.", axName, targetApp.DisplayName)
			} else {
				instruction = fmt.Sprintf("Perform the highlighted action in %s.", targetApp.DisplayName)
			}
		}

		var expectedWin string
		if cl.beforeEv != nil && settled.ActiveWindow.Title != "" && settled.ActiveWindow.Title != cl.beforeEv.ActiveWindow.Title {
			expectedWin = truncateSummaryUTF8(settled.ActiveWindow.Title, 80)
		}
		cueKind := CueSpotlight
		if stepNum%2 == 0 {
			cueKind = CueGhostCursor
		}

		steps = append(steps, RecordedStepDraft{
			ID:              fmt.Sprintf("step-%d", stepNum),
			Title:           title,
			Instruction:     instruction,
			VoiceAligned:    voiceText,
			AXRole:          axRole,
			AXName:          axName,
			RelativeROI:     roi,
			VisualCueKind:   cueKind,
			ExpectedWindow:  expectedWin,
			ExpectedAXLabel: axName,
			MinDeltaRatio:   0.02,
			CollapsedDetour: collapsed[i],
			ObservedAt:      ev.ObservedAt,
		})
	}

	// Ensure at least one non-collapsed step remains.
	activeCount := 0
	for _, st := range steps {
		if !st.CollapsedDetour {
			activeCount++
		}
	}
	if activeCount == 0 && len(steps) > 0 {
		steps[0].CollapsedDetour = false
	}

	if cleanDesc == "" {
		cleanDesc = fmt.Sprintf("Recorded read-only desktop guide for %s (%d steps).", targetApp.DisplayName, activeCount)
	}

	goos := runtime.GOOS
	if _, ok := allowedOS[goos]; !ok {
		goos = "linux"
	}

	return RecordedSkillDraft{
		Name:          cleanName,
		Description:   cleanDesc,
		OS:            []string{goos},
		TargetApp:     targetApp,
		Steps:         steps,
		PrivacyReport: report,
		Unverified:    true,
	}, nil
}

// RenderSkillMarkdown deterministically serializes draft into a strictly valid,
// agentskills.io + dive_desktop v1 compliant SKILL.md (round-trip validated via ParseSkillMarkdown).
func RenderSkillMarkdown(draft RecordedSkillDraft) (string, error) {
	if !isValidSlug(draft.Name, MaxSkillNameLen) {
		return "", fmt.Errorf("%w: invalid draft skill name %q", ErrInvalidSkill, draft.Name)
	}
	desc, _ := ScrubSensitiveText(strings.TrimSpace(draft.Description))
	if desc == "" {
		desc = fmt.Sprintf("Recorded desktop guide for %s.", draft.TargetApp.DisplayName)
	}

	var activeSteps []RecordedStepDraft
	for _, st := range draft.Steps {
		if !st.CollapsedDetour {
			activeSteps = append(activeSteps, st)
		}
	}
	if len(activeSteps) == 0 {
		return "", fmt.Errorf("%w: draft contains zero active steps", ErrInvalidSkill)
	}

	osList := draft.OS
	if len(osList) == 0 {
		osList = []string{"darwin", "windows", "linux"}
	}

	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "name: %s\n", draft.Name)
	fmt.Fprintf(&b, "description: %s\n", yamlQuote(desc))
	b.WriteString("license: LicenseRef-MITNC-1.0\n")
	fmt.Fprintf(&b, "compatibility: %s\n", yamlQuote(fmt.Sprintf("%s (recorded read-only guide_only draft)", draft.TargetApp.DisplayName)))
	b.WriteString("metadata:\n")
	b.WriteString("  author: user-recorded\n")
	b.WriteString("  version: \"0.1.0\"\n")
	b.WriteString("  recorded_by: dive-makeup-m1-recorder\n")
	if draft.Unverified {
		b.WriteString("  status: unverified\n")
	} else {
		b.WriteString("  status: verified\n")
	}

	b.WriteString("dive_desktop:\n")
	b.WriteString("  schema_version: 1\n")
	b.WriteString("  execution_mode: guide_only\n")
	b.WriteString("  os:\n")
	for _, o := range osList {
		fmt.Fprintf(&b, "    - %s\n", strings.ToLower(strings.TrimSpace(o)))
	}
	b.WriteString("  apps:\n")
	fmt.Fprintf(&b, "    - display_name: %s\n", yamlQuote(draft.TargetApp.DisplayName))
	if len(draft.TargetApp.BundleIDs) > 0 {
		b.WriteString("      bundle_ids:\n")
		for _, id := range draft.TargetApp.BundleIDs {
			fmt.Fprintf(&b, "        - %s\n", yamlQuote(id))
		}
	}
	if len(draft.TargetApp.Executables) > 0 {
		b.WriteString("      executables:\n")
		for _, exe := range draft.TargetApp.Executables {
			fmt.Fprintf(&b, "        - %s\n", yamlQuote(exe))
		}
	}
	if len(draft.TargetApp.WMClasses) > 0 {
		b.WriteString("      wm_classes:\n")
		for _, wm := range draft.TargetApp.WMClasses {
			fmt.Fprintf(&b, "        - %s\n", yamlQuote(wm))
		}
	}
	if len(draft.TargetApp.TitlePatterns) > 0 {
		b.WriteString("      title_patterns:\n")
		for _, tp := range draft.TargetApp.TitlePatterns {
			fmt.Fprintf(&b, "        - %s\n", yamlQuote(tp))
		}
	}
	b.WriteString("  required_capabilities:\n")
	b.WriteString("    - screen_read\n")
	b.WriteString("    - ax_read\n")
	b.WriteString("  risk_ceiling: L0\n")
	b.WriteString("  sensitive_policy: default_hard_floor\n")
	b.WriteString("  steps:\n")

	for i, st := range activeSteps {
		stepID := st.ID
		if !isValidSlug(stepID, 64) {
			stepID = fmt.Sprintf("step-%d", i+1)
		}
		title, _ := ScrubSensitiveText(st.Title)
		if strings.TrimSpace(title) == "" {
			title = fmt.Sprintf("Step %d", i+1)
		}
		instr, _ := ScrubSensitiveText(st.Instruction)
		if strings.TrimSpace(instr) == "" {
			instr = title
		}
		roi := clampRelativeROI(st.RelativeROI)
		cueKind := st.VisualCueKind
		if cueKind == "" {
			cueKind = CueSpotlight
		}

		fmt.Fprintf(&b, "    - id: %s\n", stepID)
		fmt.Fprintf(&b, "      title: %s\n", yamlQuote(title))
		fmt.Fprintf(&b, "      instruction: %s\n", yamlQuote(instr))
		b.WriteString("      precondition:\n")
		b.WriteString("        active_app_match: true\n")
		b.WriteString("        window_not_sensitive: true\n")
		b.WriteString("      anchor_strategy:\n")
		if st.AXName != "" || st.AXRole != "" {
			b.WriteString("        ax:\n")
			if st.AXRole != "" && !isSensitiveAXRole(st.AXRole) {
				fmt.Fprintf(&b, "          role: %s\n", yamlQuote(st.AXRole))
			}
			if st.AXName != "" {
				fmt.Fprintf(&b, "          name_contains: [%s]\n", yamlQuote(st.AXName))
			}
		}
		b.WriteString("        vlm:\n")
		fmt.Fprintf(&b, "          visual_desc: %s\n", yamlQuote(fmt.Sprintf("Target region for %s in %s", title, draft.TargetApp.DisplayName)))
		b.WriteString("          zoom_crop_hint: true\n")
		fmt.Fprintf(&b, "        relative_roi: { x: %.4f, y: %.4f, width: %.4f, height: %.4f }\n", roi.X, roi.Y, roi.Width, roi.Height)
		b.WriteString("      visual_cue:\n")
		fmt.Fprintf(&b, "        kind: %s\n", cueKind)
		b.WriteString("        color: cyan\n")
		fmt.Fprintf(&b, "        label: %s\n", yamlQuote(fmt.Sprintf("Step %d: %s", i+1, truncateSummaryUTF8(title, 60))))
		b.WriteString("      postcondition_verify:\n")
		b.WriteString("        mode: any_of\n")
		b.WriteString("        checks:\n")
		if st.ExpectedWindow != "" {
			fmt.Fprintf(&b, "          - kind: window_title_change\n")
			fmt.Fprintf(&b, "            expected_contains: [%s]\n", yamlQuote(st.ExpectedWindow))
		}
		minDelta := st.MinDeltaRatio
		if minDelta <= 0 || minDelta > 1 {
			minDelta = 0.02
		}
		fmt.Fprintf(&b, "          - kind: roi_pixel_delta\n")
		fmt.Fprintf(&b, "            roi_relative: { x: %.4f, y: %.4f, width: %.4f, height: %.4f }\n", roi.X, roi.Y, roi.Width, roi.Height)
		fmt.Fprintf(&b, "            min_delta_ratio: %.3f\n", minDelta)
		b.WriteString("          - kind: manual_confirm\n")
		b.WriteString("        timeout_ms: 45000\n")
	}

	b.WriteString("---\n\n")
	fmt.Fprintf(&b, "# %s\n\n", draft.Name)
	fmt.Fprintf(&b, "%s\n\n## Steps\n", desc)
	for i, st := range activeSteps {
		title, _ := ScrubSensitiveText(st.Title)
		instr, _ := ScrubSensitiveText(st.Instruction)
		fmt.Fprintf(&b, "%d. **%s**: %s\n", i+1, title, instr)
	}

	rendered := b.String()
	// Fail-closed round-trip verification: guarantee RenderSkillMarkdown ALWAYS produces valid SKILL.md!
	if _, err := ParseSkillMarkdown([]byte(rendered), TrustUserLocal); err != nil {
		return "", fmt.Errorf("skills: generated SKILL.md failed self-validation: %w", err)
	}
	return rendered, nil
}

// ApprovedDraftSnapshot binds an immutable RecordedSkillDraft copy to the exact rendered
// SKILL.md bytes and SHA-256 digest shown to the user during Phase C human review.
type ApprovedDraftSnapshot struct {
	Draft          RecordedSkillDraft
	MarkdownBytes  []byte
	MarkdownSHA256 string
}

// BuildApprovedDraftSnapshot forces Unverified=true, deep-copies draft slices, renders
// deterministic SKILL.md bytes, and computes its SHA-256 digest for hash-bound approval.
func BuildApprovedDraftSnapshot(draft RecordedSkillDraft) (ApprovedDraftSnapshot, error) {
	cp := cloneRecordedSkillDraft(draft)
	cp.Unverified = true
	rendered, err := RenderSkillMarkdown(cp)
	if err != nil {
		return ApprovedDraftSnapshot{}, err
	}
	mdBytes := []byte(rendered)
	return ApprovedDraftSnapshot{
		Draft:          cp,
		MarkdownBytes:  mdBytes,
		MarkdownSHA256: sha256Hex(mdBytes),
	}, nil
}

// SaveApprovedRecordedSkill writes the exact snap.MarkdownBytes to <skillsRootDir>/<name>/SKILL.md
// ONLY when approvedSHA256 and the live hash of snap.MarkdownBytes both match snap.MarkdownSHA256,
// re-validates via ParseSkillMarkdown, and refuses overwriting existing directories when !allowOverwrite.
func SaveApprovedRecordedSkill(skillsRootDir string, snap ApprovedDraftSnapshot, approvedSHA256 string, allowOverwrite bool) (string, error) {
	want := strings.TrimSpace(approvedSHA256)
	if want == "" || !strings.EqualFold(want, snap.MarkdownSHA256) {
		return "", ErrDraftApprovalMismatch
	}
	if len(snap.MarkdownBytes) == 0 || !strings.EqualFold(sha256Hex(snap.MarkdownBytes), snap.MarkdownSHA256) {
		return "", ErrDraftApprovalMismatch
	}
	if !isValidSlug(snap.Draft.Name, MaxSkillNameLen) {
		return "", fmt.Errorf("%w: invalid skill name %q", ErrInvalidSkill, snap.Draft.Name)
	}
	doc, err := ParseSkillMarkdown(snap.MarkdownBytes, TrustUserLocal)
	if err != nil {
		return "", err
	}
	if doc.Name != snap.Draft.Name {
		return "", fmt.Errorf("%w: rendered SKILL.md name %q != draft name %q", ErrDirNameMismatch, doc.Name, snap.Draft.Name)
	}
	cleanRoot, err := checkSafeNoSymlinkPath(skillsRootDir)
	if err != nil {
		return "", err
	}
	if !allowOverwrite {
		targetDir := filepath.Join(cleanRoot, snap.Draft.Name)
		if info, serr := os.Lstat(targetDir); serr == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return "", fmt.Errorf("%w: %s", ErrSymlinkForbidden, snap.Draft.Name)
			}
			return "", fmt.Errorf("%w: %s", ErrSkillAlreadyExists, snap.Draft.Name)
		} else if !errors.Is(serr, os.ErrNotExist) {
			return "", serr
		}
	}
	relFile := snap.Draft.Name + "/SKILL.md"
	if err := atomicWriteInRoot0600(cleanRoot, relFile, snap.MarkdownBytes); err != nil {
		return "", err
	}
	return filepath.Join(cleanRoot, snap.Draft.Name, "SKILL.md"), nil
}

func cloneRecordedSkillDraft(d RecordedSkillDraft) RecordedSkillDraft {
	cp := d
	cp.OS = append([]string(nil), d.OS...)
	cp.TargetApp.BundleIDs = append([]string(nil), d.TargetApp.BundleIDs...)
	cp.TargetApp.Executables = append([]string(nil), d.TargetApp.Executables...)
	cp.TargetApp.WMClasses = append([]string(nil), d.TargetApp.WMClasses...)
	cp.TargetApp.TitlePatterns = append([]string(nil), d.TargetApp.TitlePatterns...)
	cp.Steps = append([]RecordedStepDraft(nil), d.Steps...)
	return cp
}

// SaveRecordedSkill atomically persists a human-approved recorded skill to
// <skillsRootDir>/<draft.Name>/SKILL.md with 0700 dir / 0600 file permissions and zero symlinks.
// Refuses fail-closed whenever humanApproved == false!
func SaveRecordedSkill(skillsRootDir string, draft RecordedSkillDraft, humanApproved bool) (string, error) {
	if !humanApproved {
		return "", ErrHumanApprovalRequired
	}
	snap, err := BuildApprovedDraftSnapshot(draft)
	if err != nil {
		return "", err
	}
	return SaveApprovedRecordedSkill(skillsRootDir, snap, snap.MarkdownSHA256, true)
}

// --- Phase D: GuideMode Dry-Run Verification ---

// DryRunStepReport records anchor provenance and postcondition status for one dry-run step.
type DryRunStepReport struct {
	StepIndex    int    `json:"step_index"`
	StepID       string `json:"step_id"`
	AnchorSource string `json:"anchor_source"`
	Passed       bool   `json:"passed"`
	Reason       string `json:"reason"`
}

// DryRunVerifier wraps a strictly read-only M1 SkillSession to verify a newly recorded or
// downloaded skill end-to-end before marking it verified in .local-state.json.
// Lock ordering: stepMu MUST always be acquired before mu.
type DryRunVerifier struct {
	stepMu       sync.Mutex
	mu           sync.Mutex
	session      *SkillSession
	testedSHA256 string
	reports      []DryRunStepReport
}

// StartDryRunGuide launches Phase D dry-run verification strictly in M1 read-only GuideMode.
func StartDryRunGuide(doc *SkillDocument, opts SessionOptions) (*DryRunVerifier, error) {
	opts.M1Only = true // Phase D dry-run is ALWAYS read-only GuideMode!
	sess, err := NewSkillSession(doc, opts)
	if err != nil {
		return nil, err
	}
	return &DryRunVerifier{
		session:      sess,
		testedSHA256: doc.SourceSHA256,
		reports:      make([]DryRunStepReport, len(doc.Desktop.Steps)),
	}, nil
}

// Session returns the underlying strictly read-only SkillSession.
func (v *DryRunVerifier) Session() *SkillSession {
	return v.session
}

// StepBack moves the dry-run verifier back one step and clears recorded verification reports
// for the target step and all subsequent steps so they must be re-verified.
func (v *DryRunVerifier) StepBack() (StepSnapshot, bool) {
	v.stepMu.Lock()
	defer v.stepMu.Unlock()
	snap, ok := v.session.StepBack()
	if ok {
		v.mu.Lock()
		for i := snap.StepIndex; i < len(v.reports); i++ {
			v.reports[i] = DryRunStepReport{}
		}
		v.mu.Unlock()
	}
	return snap, ok
}

// VerifyCurrentStep serializes anchor resolution AND postcondition advancement for the current step
// so concurrent polls, manual confirmations, and StepBack calls can never interleave.
func (v *DryRunVerifier) VerifyCurrentStep(ctx context.Context, obs StepObservation) (DryRunStepReport, StepAdvanceResult, error) {
	v.stepMu.Lock()
	defer v.stepMu.Unlock()

	startSnap := v.session.Snapshot()
	if startSnap.Completed || startSnap.Aborted {
		return DryRunStepReport{}, StepAdvanceResult{}, ErrSkillCompleted
	}

	if v.session.Document().IsStandardFallback() {
		if err := v.session.EvaluatePrecondition(obs.ActiveWindow); err != nil {
			adv := StepAdvanceResult{
				Advanced:       false,
				CompletedIndex: -1,
				NextIndex:      startSnap.StepIndex,
				PrivacyBlocked: errors.Is(err, ErrSensitiveWindowBlocked),
				Reason:         "privacy_blocked",
			}
			return DryRunStepReport{}, adv, err
		}
		if !obs.ManualConfirm {
			rep := DryRunStepReport{
				StepIndex:    startSnap.StepIndex,
				StepID:       startSnap.StepID,
				AnchorSource: "manual_walkthrough",
				Passed:       false,
				Reason:       "waiting_manual_confirm",
			}
			adv := StepAdvanceResult{
				Advanced:       false,
				CompletedIndex: -1,
				NextIndex:      startSnap.StepIndex,
				Reason:         "waiting_manual_confirm",
			}
			return rep, adv, nil
		}
		adv, err := v.session.AdvanceWithObservation(obs)
		if err != nil {
			return DryRunStepReport{}, adv, err
		}
		rep := DryRunStepReport{
			StepIndex:    startSnap.StepIndex,
			StepID:       startSnap.StepID,
			AnchorSource: "manual_walkthrough",
			Passed:       adv.Advanced,
			Reason:       adv.Reason,
		}
		v.mu.Lock()
		if startSnap.StepIndex >= 0 && startSnap.StepIndex < len(v.reports) {
			v.reports[startSnap.StepIndex] = rep
		}
		v.mu.Unlock()
		return rep, adv, nil
	}

	_, anchorSource, err := v.session.ResolveCurrentStepAnchor(ctx, obs)
	if err != nil {
		adv := StepAdvanceResult{
			Advanced:       false,
			CompletedIndex: -1,
			NextIndex:      startSnap.StepIndex,
			PrivacyBlocked: errors.Is(err, ErrSensitiveWindowBlocked),
			Reason:         "anchor_resolution_failed",
		}
		return DryRunStepReport{}, adv, err
	}
	// Ensure step did not shift before advancing.
	if curSnap := v.session.Snapshot(); curSnap.Completed || curSnap.Aborted || curSnap.StepIndex != startSnap.StepIndex {
		return DryRunStepReport{}, StepAdvanceResult{}, ErrSkillCompleted
	}
	adv, err := v.session.AdvanceWithObservation(obs)
	if err != nil {
		return DryRunStepReport{}, adv, err
	}
	rep := DryRunStepReport{
		StepIndex:    startSnap.StepIndex,
		StepID:       startSnap.StepID,
		AnchorSource: anchorSource,
		Passed:       adv.Advanced,
		Reason:       adv.Reason,
	}
	v.mu.Lock()
	if startSnap.StepIndex >= 0 && startSnap.StepIndex < len(v.reports) {
		v.reports[startSnap.StepIndex] = rep
	}
	v.mu.Unlock()
	return rep, adv, nil
}

// CompleteAndMarkVerified confirms all anchored steps passed dry-run verification and records verified
// metadata in reg's .local-state.json (preserving SKILL.md SHA-256 unchanged).
// Anchorless standard fallback skills return ErrFallbackNotAnchorVerifiable and are never marked anchor-verified.
func (v *DryRunVerifier) CompleteAndMarkVerified(reg *Registry, appVersion string) ([]DryRunStepReport, error) {
	v.stepMu.Lock()
	defer v.stepMu.Unlock()

	snap := v.session.Snapshot()
	v.mu.Lock()
	reps := append([]DryRunStepReport(nil), v.reports...)
	v.mu.Unlock()
	if !snap.Completed {
		return reps, ErrDryRunIncomplete
	}
	if v.session.Document().IsStandardFallback() {
		return reps, ErrFallbackNotAnchorVerifiable
	}
	for _, r := range reps {
		if !r.Passed || r.AnchorSource == "" || r.AnchorSource == "manual_walkthrough" {
			return reps, ErrDryRunIncomplete
		}
	}
	if reg != nil {
		if err := reg.MarkVerifiedHash(snap.SkillName, v.testedSHA256, appVersion, time.Now()); err != nil {
			return reps, err
		}
	}
	return reps, nil
}

// ScrubSensitiveText deterministically removes OS home paths, API keys, Bearer/Cookie credentials,
// JWTs, emails, private IPv4 addresses, and phone numbers BEFORE any text enters a Skill draft.
func ScrubSensitiveText(raw string) (scrubbed string, changed bool) {
	if raw == "" {
		return "", false
	}
	s := telemetry.RedactUserHomePath(raw)
	if privacy.FastSecretPrefilter(s) {
		s = telemetry.RedactString(s)
	} else {
		// Always run RedactString as a safety net for bearer/token shapes not caught by prefilter.
		s = telemetry.RedactString(s)
	}
	s = jwtPIIRe.ReplaceAllString(s, "[REDACTED_JWT]")
	s = emailPIIRe.ReplaceAllString(s, "{{user_email}}")
	s = ipv4PIIRe.ReplaceAllString(s, "{{server_host}}")
	s = phonePIIRe.ReplaceAllString(s, "{{phone_number}}")
	// Strip any forbidden BiDi or control runes.
	s = strings.Map(func(r rune) rune {
		if isBiDiRune(r) || isForbiddenControlRune(r) {
			return ' '
		}
		return r
	}, s)
	return s, s != raw
}

func domainRectsToImageRects(rects []domain.Rect) []image.Rectangle {
	if len(rects) == 0 {
		return nil
	}
	out := make([]image.Rectangle, 0, len(rects))
	for _, r := range rects {
		if r.Valid() {
			out = append(out, rectToImageRect(r))
		}
	}
	return out
}

func blackMaskRects(img *image.RGBA, rects []image.Rectangle) int {
	if img == nil || len(rects) == 0 {
		return 0
	}
	bounds := img.Bounds()
	masked := 0
	black := color.RGBA{R: 0, G: 0, B: 0, A: 255}
	for _, r := range rects {
		box := r.Intersect(bounds)
		if box.Empty() {
			continue
		}
		masked++
		for y := box.Min.Y; y < box.Max.Y; y++ {
			for x := box.Min.X; x < box.Max.X; x++ {
				img.SetRGBA(x, y, black)
			}
		}
	}
	return masked
}

func lumaGridSimilarity(a, b [decision.DirtyGridRows * decision.DirtyGridCols]uint8) float64 {
	total := len(a)
	if total == 0 {
		return 1.0
	}
	same := 0
	for i := range a {
		var d uint8
		if a[i] >= b[i] {
			d = a[i] - b[i]
		} else {
			d = b[i] - a[i]
		}
		if d < 12 {
			same++
		}
	}
	return float64(same) / float64(total)
}

func buildAppRuleFromWindow(win domain.WindowIdentity) AppMatchRule {
	appID := strings.TrimSpace(win.AppID)
	title := strings.TrimSpace(win.Title)
	display := appID
	if display == "" {
		display = title
	}
	if display == "" {
		display = "Desktop App"
	}
	rule := AppMatchRule{DisplayName: truncateSummaryUTF8(display, 64)}
	if appID != "" {
		low := strings.ToLower(appID)
		base := filepath.Base(strings.ReplaceAll(appID, `\`, "/"))
		switch {
		case strings.HasSuffix(low, ".exe"):
			rule.Executables = []string{strings.ToLower(base)}
		case strings.Contains(appID, ".") && !strings.ContainsAny(appID, `/\ `):
			rule.BundleIDs = []string{appID}
		default:
			rule.WMClasses = []string{strings.ToLower(base)}
		}
	}
	if title != "" {
		rule.TitlePatterns = []string{truncateSummaryUTF8(title, 80)}
	}
	if len(rule.BundleIDs) == 0 && len(rule.Executables) == 0 && len(rule.WMClasses) == 0 && len(rule.TitlePatterns) == 0 {
		rule.TitlePatterns = []string{rule.DisplayName}
	}
	return rule
}

func deriveRelativeROI(anchorEv, settledEv RecordedFrameEvent) RelativeROI {
	if anchorEv.CursorRelPos != nil {
		cx := clamp01(anchorEv.CursorRelPos.X)
		cy := clamp01(anchorEv.CursorRelPos.Y)
		return clampRelativeROI(RelativeROI{
			X:      math.Max(0, cx-0.08),
			Y:      math.Max(0, cy-0.05),
			Width:  0.16,
			Height: 0.10,
		})
	}
	if len(settledEv.DirtyDiff.DirtyRects) > 0 {
		dr := settledEv.DirtyDiff.DirtyRects[0]
		return clampRelativeROI(RelativeROI{
			X:      dr.X0,
			Y:      dr.Y0,
			Width:  math.Max(0.05, dr.X1-dr.X0),
			Height: math.Max(0.05, dr.Y1-dr.Y0),
		})
	}
	return RelativeROI{X: 0.10, Y: 0.10, Width: 0.30, Height: 0.20}
}

func clampRelativeROI(r RelativeROI) RelativeROI {
	x := clamp01(r.X)
	y := clamp01(r.Y)
	w := r.Width
	h := r.Height
	if !isFinite(w) || w <= 0.01 {
		w = 0.12
	}
	if !isFinite(h) || h <= 0.01 {
		h = 0.08
	}
	if w > 1.0 {
		w = 1.0
	}
	if h > 1.0 {
		h = 1.0
	}
	if x+w > 1.0 {
		x = math.Max(0, 1.0-w)
	}
	if y+h > 1.0 {
		y = math.Max(0, 1.0-h)
	}
	return RelativeROI{X: x, Y: y, Width: w, Height: h}
}

func clamp01(v float64) float64 {
	if !isFinite(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func sanitizeSkillSlug(raw string) string {
	low := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	prevHyphen := true
	for _, r := range low {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevHyphen = false
		} else if !prevHyphen && (r == '-' || r == '_' || r == ' ') {
			b.WriteByte('-')
			prevHyphen = true
		}
		if b.Len() >= MaxSkillNameLen {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

func yamlQuote(s string) string {
	clean := strings.ReplaceAll(s, "\r\n", " ")
	clean = strings.ReplaceAll(clean, "\n", " ")
	clean = strings.TrimSpace(clean)
	return strconv.Quote(clean)
}
