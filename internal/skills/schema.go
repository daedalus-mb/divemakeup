// Package skills implements Dive Makeup's pure-Go, zero-MyGo Desktop Skills engine
// (agentskills.io-compatible SKILL.md + dive_desktop v1 schema, Progressive Disclosure
// bilingual matcher, M1 read-only GuideMode runner, zero-hook Record a Skill pipeline,
// and offline Ed25519 static registry verification).
package skills

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	// CurrentSchemaVersion is the only supported dive_desktop schema version.
	CurrentSchemaVersion = 1

	// Hard parser and package resource bounds (Fail-Closed DoS protection).
	MaxSkillFileBytes     = 64 * 1024  // 64 KiB total SKILL.md limit
	MaxFrontmatterBytes   = 16 * 1024  // 16 KiB YAML frontmatter limit
	MaxBodyBytes          = 48 * 1024  // 48 KiB Markdown body limit
	MaxYAMLNestingDepth   = 6          // Max logical container depth
	MaxSkillNameLen       = 64         // agentskills.io max name length
	MaxDescriptionLen     = 1024       // agentskills.io max description length
	MaxStepsPerSkill      = 64         // Hard cap on steps per skill
	MaxAppsPerSkill       = 16         // Hard cap on app selector rules
	MaxParamsPerSkill     = 16         // Hard cap on parameters
	MaxChecksPerStep      = 8          // Hard cap on postcondition checks per step
	MaxStringFieldBytes   = 2048       // Single scalar string field bound
	MaxReferenceFileBytes = 32 * 1024  // references/ per-file cap
	MaxAssetFileBytes     = 128 * 1024 // assets/ per-file cap
	MaxPackageTotalBytes  = 512 * 1024 // Static registry package download cap
	MaxStepTimeoutMS      = 600_000    // 10 minutes max per step timeout
	MinStableDurationMS   = 100        // Minimum settle duration for roi_settled
	MaxStableDurationMS   = 60_000     // Maximum settle duration for roi_settled
)

var (
	// ErrInvalidSkill indicates a schema, geometry, capability, or security constraint violation.
	ErrInvalidSkill = errors.New("skills: invalid desktop skill specification")

	// ErrHardcodedPixels indicates absolute pixel coordinates (> 1.0 or forbidden pixel fields).
	ErrHardcodedPixels = errors.New("skills: absolute pixel coordinates are forbidden; use normalized relative_roi [0..1]")

	// ErrSensitiveTargetForbidden indicates an anchor attempting to target a password or secure input control.
	ErrSensitiveTargetForbidden = errors.New("skills: targeting password or secure-input controls is forbidden")
)

// ExecutionMode declares whether a skill guides the user read-only or proposes broker-gated actions.
type ExecutionMode string

const (
	ExecModeGuideOnly       ExecutionMode = "guide_only"
	ExecModeAssistedConfirm ExecutionMode = "assisted_confirm"
)

// TrustTier records the authoritative origin trust classification of a loaded skill.
type TrustTier string

const (
	TrustBuiltinVerified    TrustTier = "builtin_verified"
	TrustUserLocal          TrustTier = "user_local"
	TrustRegistrySigned     TrustTier = "registry_signed"
	TrustWorkspaceUntrusted TrustTier = "workspace_untrusted"
)

// TrustRank orders trust tiers from highest to lowest for deterministic precedence.
func (t TrustTier) TrustRank() int {
	switch t {
	case TrustUserLocal:
		return 4
	case TrustBuiltinVerified:
		return 3
	case TrustRegistrySigned:
		return 2
	case TrustWorkspaceUntrusted:
		return 1
	default:
		return 0
	}
}

// Capability enumerates minimal runtime capabilities declared by a skill.
type Capability string

const (
	CapScreenRead      Capability = "screen_read"
	CapAXRead          Capability = "ax_read"
	CapMic             Capability = "mic"
	CapControlledInput Capability = "controlled_input"
)

// RiskCeiling bounds the maximum risk tier a skill declares (never lowers SafetyBroker floor).
type RiskCeiling string

const (
	RiskL0 RiskCeiling = "L0"
	RiskL1 RiskCeiling = "L1"
	RiskL2 RiskCeiling = "L2"
	RiskL3 RiskCeiling = "L3"
)

// ToDomainRisk maps a RiskCeiling token to domain.ActionRisk.
func (r RiskCeiling) ToDomainRisk() domain.ActionRisk {
	switch r {
	case RiskL0:
		return domain.RiskL0ReadOnly
	case RiskL1:
		return domain.RiskL1LowImpact
	case RiskL2:
		return domain.RiskL2Interactive
	case RiskL3:
		return domain.RiskL3HighRisk
	default:
		return domain.RiskL3HighRisk
	}
}

// SensitivePolicy selects the privacy policy profile enforced during skill execution.
type SensitivePolicy string

const (
	SensitiveDefaultHardFloor SensitivePolicy = "default_hard_floor"
	SensitiveStrictAXOnly     SensitivePolicy = "strict_ax_only"
	SensitiveSingleAppPrivate SensitivePolicy = "single_app_private"
)

// ParameterType enumerates typed skill parameter slots.
type ParameterType string

const (
	ParamEnum   ParameterType = "enum"
	ParamString ParameterType = "string"
	ParamInt    ParameterType = "int"
	ParamBool   ParameterType = "bool"
)

// VisualCueKind enumerates supported read-only Tutor overlay visual cues.
type VisualCueKind string

const (
	CueSpotlight   VisualCueKind = "spotlight"
	CueGhostCursor VisualCueKind = "ghost_cursor"
	CueStepCard    VisualCueKind = "step_card"
	CueCallout     VisualCueKind = "callout"
)

// VerifyMode specifies how multiple postcondition checks combine.
type VerifyMode string

const (
	VerifyAnyOf VerifyMode = "any_of"
	VerifyAllOf VerifyMode = "all_of"
)

// VerifyCheckKind enumerates deterministic local Before/After postcondition verifiers.
type VerifyCheckKind string

const (
	CheckAXLabelChange     VerifyCheckKind = "ax_label_change"
	CheckROIPixelDelta     VerifyCheckKind = "roi_pixel_delta"
	CheckWindowTitleChange VerifyCheckKind = "window_title_change"
	CheckROISettled        VerifyCheckKind = "roi_settled"
	CheckManualConfirm     VerifyCheckKind = "manual_confirm"
)

// SkillDocument is the validated, immutable representation of a parsed SKILL.md.
type SkillDocument struct {
	// Standard agentskills.io 6 frontmatter fields.
	Name          string            `json:"name"`
	Description   string            `json:"description"`
	License       string            `json:"license,omitempty"`
	Compatibility string            `json:"compatibility,omitempty"`
	Metadata      map[string]string `json:"metadata,omitempty"`
	// AllowedTools is parsed strictly for transparency/warning ONLY and NEVER grants execution power.
	AllowedTools []string `json:"allowed_tools,omitempty"`

	// Dive Makeup desktop extension (dive_desktop v1).
	Desktop DiveDesktopSpec `json:"dive_desktop"`

	// Markdown body & verified provenance metadata.
	BodyMarkdown     string    `json:"body_markdown,omitempty"`
	Trust            TrustTier `json:"trust"`
	SourcePath       string    `json:"source_path,omitempty"`
	SourceSHA256     string    `json:"source_sha256,omitempty"`
	HasScriptsDir    bool      `json:"has_scripts_dir"`
	Unverified       bool      `json:"unverified"`
	Warnings         []string  `json:"warnings,omitempty"`
	standardFallback bool
}

// IsStandardFallback reports whether this document was synthesized from a standard
// agentskills.io SKILL.md without an explicit dive_desktop extension.
// Because standardFallback is unexported, external callers cannot forge fallback mode.
func (d *SkillDocument) IsStandardFallback() bool {
	return d != nil && d.standardFallback
}

// DiveDesktopSpec defines the strict Dive Makeup desktop schema embedded under dive_desktop.
type DiveDesktopSpec struct {
	SchemaVersion        int              `json:"schema_version"`
	ExecutionMode        ExecutionMode    `json:"execution_mode"`
	OS                   []string         `json:"os"`
	Apps                 []AppMatchRule   `json:"apps"`
	RequiredCapabilities []Capability     `json:"required_capabilities"`
	RiskCeiling          RiskCeiling      `json:"risk_ceiling"`
	SensitivePolicy      SensitivePolicy  `json:"sensitive_policy"`
	Parameters           []SkillParameter `json:"parameters,omitempty"`
	Steps                []SkillStep      `json:"steps"`
}

// AppMatchRule matches target desktop or web applications using deterministic identifiers and literal substrings (zero regex).
type AppMatchRule struct {
	DisplayName   string   `json:"display_name"`
	BundleIDs     []string `json:"bundle_ids,omitempty"`
	Executables   []string `json:"executables,omitempty"`
	WMClasses     []string `json:"wm_classes,omitempty"`
	TitlePatterns []string `json:"title_patterns,omitempty"`
	VersionRange  string   `json:"version_range,omitempty"`
}

// SkillParameter defines a typed user-configurable parameter slot.
type SkillParameter struct {
	Name          string        `json:"name"`
	Type          ParameterType `json:"type"`
	AllowedValues []string      `json:"allowed_values,omitempty"`
	Default       string        `json:"default,omitempty"`
	Required      bool          `json:"required"`
	Secret        bool          `json:"secret"`
	Description   string        `json:"description,omitempty"`
}

// RelativeROI defines a window-normalized [0..1] rectangle; absolute pixel coordinates are strictly forbidden.
type RelativeROI struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Validate enforces finite normalized bounds [0.0, 1.0] with strictly positive dimensions.
func (r RelativeROI) Validate() error {
	if !isFinite(r.X) || !isFinite(r.Y) || !isFinite(r.Width) || !isFinite(r.Height) {
		return fmt.Errorf("%w: relative_roi contains non-finite value", ErrInvalidSkill)
	}
	if r.X > 1.0 || r.Y > 1.0 || r.Width > 1.0 || r.Height > 1.0 {
		return fmt.Errorf("%w: relative_roi value > 1.0 (x=%.3f y=%.3f w=%.3f h=%.3f)", ErrHardcodedPixels, r.X, r.Y, r.Width, r.Height)
	}
	if r.X < 0 || r.Y < 0 || r.Width <= 0 || r.Height <= 0 {
		return fmt.Errorf("%w: relative_roi out of [0..1] bounds (x=%.3f y=%.3f w=%.3f h=%.3f)", ErrInvalidSkill, r.X, r.Y, r.Width, r.Height)
	}
	const eps = 1e-6
	if r.X+r.Width > 1.0+eps || r.Y+r.Height > 1.0+eps {
		return fmt.Errorf("%w: relative_roi exceeds normalized window bounds [0..1]", ErrInvalidSkill)
	}
	return nil
}

// ProjectToRect maps a validated RelativeROI onto a concrete active window rectangle.
func (r RelativeROI) ProjectToRect(winBounds domain.Rect) (domain.Rect, error) {
	if err := r.Validate(); err != nil {
		return domain.Rect{}, err
	}
	if !winBounds.Valid() {
		return domain.Rect{}, fmt.Errorf("%w: invalid active window bounds for ROI projection", ErrInvalidSkill)
	}
	x := winBounds.X + r.X*winBounds.Width
	y := winBounds.Y + r.Y*winBounds.Height
	w := r.Width * winBounds.Width
	h := r.Height * winBounds.Height
	if x+w > winBounds.X+winBounds.Width {
		w = (winBounds.X + winBounds.Width) - x
	}
	if y+h > winBounds.Y+winBounds.Height {
		h = (winBounds.Y + winBounds.Height) - y
	}
	out := domain.Rect{X: x, Y: y, Width: w, Height: h}
	if !out.Valid() {
		return domain.Rect{}, fmt.Errorf("%w: projected ROI is degenerate", ErrInvalidSkill)
	}
	return out, nil
}

// AXAnchor specifies a cross-platform semantic accessibility control matcher.
type AXAnchor struct {
	Role                string   `json:"role,omitempty"`
	NameContains        []string `json:"name_contains,omitempty"`
	ParentTitleContains []string `json:"parent_title_contains,omitempty"`
}

// VLMAnchor specifies a semantic visual description and optional 2x dense-UI zoom hint.
type VLMAnchor struct {
	VisualDesc   string `json:"visual_desc"`
	ZoomCropHint bool   `json:"zoom_crop_hint"`
}

// AnchorStrategy defines the 3-tier resilient target resolution chain: AX -> VLM (+ ZoomCrop) -> RelativeROI.
type AnchorStrategy struct {
	AX          *AXAnchor    `json:"ax,omitempty"`
	VLM         *VLMAnchor   `json:"vlm,omitempty"`
	RelativeROI *RelativeROI `json:"relative_roi,omitempty"`
}

// VisualCue configures the non-activating overlay hint drawn for a step.
type VisualCue struct {
	Kind  VisualCueKind `json:"kind"`
	Color string        `json:"color"`
	Label string        `json:"label"`
}

// StepPrecondition declares guard conditions evaluated before displaying or acting on a step.
type StepPrecondition struct {
	ActiveAppMatch     bool `json:"active_app_match"`
	WindowNotSensitive bool `json:"window_not_sensitive"`
}

// PostconditionCheck defines one deterministic Before/After verification probe.
type PostconditionCheck struct {
	Kind             VerifyCheckKind `json:"kind"`
	ExpectedContains []string        `json:"expected_contains,omitempty"`
	ROIRelative      *RelativeROI    `json:"roi_relative,omitempty"`
	MinDeltaRatio    float64         `json:"min_delta_ratio,omitempty"`
	StableMS         int             `json:"stable_ms,omitempty"`
}

// PostconditionVerify specifies how a step confirms completion before advancing.
type PostconditionVerify struct {
	Mode      VerifyMode           `json:"mode"`
	Checks    []PostconditionCheck `json:"checks"`
	TimeoutMS int                  `json:"timeout_ms,omitempty"`
}

// ActionHint provides an optional, strictly bounded proposal hint when execution_mode == assisted_confirm.
// It NEVER grants direct OS execution and MUST still pass through SafetyBroker + cmd/dive-approval.
type ActionHint struct {
	Kind    domain.ActionKind `json:"kind"`
	Keys    []string          `json:"keys,omitempty"`
	DeltaY  float64           `json:"delta_y,omitempty"`
	Summary string            `json:"summary,omitempty"`
}

// SkillStep describes a single guided or broker-assisted desktop workflow step.
type SkillStep struct {
	ID                  string              `json:"id"`
	Title               string              `json:"title"`
	Instruction         string              `json:"instruction"`
	Precondition        StepPrecondition    `json:"precondition"`
	AnchorStrategy      AnchorStrategy      `json:"anchor_strategy"`
	VisualCue           VisualCue           `json:"visual_cue"`
	PostconditionVerify PostconditionVerify `json:"postcondition_verify"`
	ActionHint          *ActionHint         `json:"action_hint,omitempty"`
}

var (
	allowedOS = map[string]struct{}{
		"darwin":  {},
		"windows": {},
		"linux":   {},
	}
	allowedSafeColors = map[string]struct{}{
		"blue":   {},
		"red":    {},
		"green":  {},
		"amber":  {},
		"yellow": {},
		"cyan":   {},
		"purple": {},
		"white":  {},
	}
	allowedActionHintKinds = map[domain.ActionKind]struct{}{
		domain.ActionClick:       {},
		domain.ActionDoubleClick: {},
		domain.ActionRightClick:  {},
		domain.ActionScroll:      {},
		domain.ActionHotkey:      {},
		domain.ActionPress:       {},
		domain.ActionMove:        {},
	}
	forbiddenSensitiveAXRoles = map[string]struct{}{
		"axsecuretextfield": {},
		"secure_text_field": {},
		"securetextfield":   {},
		"password":          {},
		"password_field":    {},
		"passwordfield":     {},
		"es_password":       {},
	}
)

// Validate performs strict fail-closed validation of the entire SkillDocument.
func (d *SkillDocument) Validate() error {
	if d == nil {
		return fmt.Errorf("%w: nil skill document", ErrInvalidSkill)
	}
	if !isValidSlug(d.Name, MaxSkillNameLen) {
		return fmt.Errorf("%w: invalid skill name %q (must match ^[a-z0-9]+(-[a-z0-9]+)*$, <= %d chars)", ErrInvalidSkill, d.Name, MaxSkillNameLen)
	}
	desc := strings.TrimSpace(d.Description)
	if desc == "" || len(desc) > MaxDescriptionLen {
		return fmt.Errorf("%w: description must be non-empty and <= %d bytes", ErrInvalidSkill, MaxDescriptionLen)
	}
	if err := checkSafeText("description", desc); err != nil {
		return err
	}
	if err := checkSafeText("license", d.License); err != nil {
		return err
	}
	if err := checkSafeText("compatibility", d.Compatibility); err != nil {
		return err
	}
	for k, v := range d.Metadata {
		if strings.TrimSpace(k) == "" || len(k) > 128 || len(v) > MaxStringFieldBytes {
			return fmt.Errorf("%w: invalid metadata key/value bounds", ErrInvalidSkill)
		}
		if err := checkSafeText("metadata."+k, v); err != nil {
			return err
		}
	}
	if err := checkSafeText("body_markdown", d.BodyMarkdown); err != nil {
		return err
	}

	spec := d.Desktop
	if spec.SchemaVersion != CurrentSchemaVersion {
		return fmt.Errorf("%w: unsupported dive_desktop.schema_version %d (want %d)", ErrInvalidSkill, spec.SchemaVersion, CurrentSchemaVersion)
	}
	switch spec.ExecutionMode {
	case ExecModeGuideOnly, ExecModeAssistedConfirm:
	default:
		return fmt.Errorf("%w: unsupported execution_mode %q", ErrInvalidSkill, spec.ExecutionMode)
	}

	if len(spec.OS) == 0 {
		return fmt.Errorf("%w: dive_desktop.os must list at least one platform", ErrInvalidSkill)
	}
	seenOS := make(map[string]struct{}, len(spec.OS))
	for _, osName := range spec.OS {
		norm := strings.ToLower(strings.TrimSpace(osName))
		if _, ok := allowedOS[norm]; !ok {
			return fmt.Errorf("%w: unsupported os %q", ErrInvalidSkill, osName)
		}
		if _, dup := seenOS[norm]; dup {
			return fmt.Errorf("%w: duplicate os %q", ErrInvalidSkill, osName)
		}
		seenOS[norm] = struct{}{}
	}

	if d.standardFallback {
		if spec.ExecutionMode != ExecModeGuideOnly {
			return fmt.Errorf("%w: standard fallback skill must use execution_mode guide_only", ErrInvalidSkill)
		}
		if spec.RiskCeiling != RiskL0 {
			return fmt.Errorf("%w: standard fallback skill must declare risk_ceiling L0", ErrInvalidSkill)
		}
		if spec.SensitivePolicy != SensitiveDefaultHardFloor {
			return fmt.Errorf("%w: standard fallback skill must use sensitive_policy default_hard_floor", ErrInvalidSkill)
		}
		if len(spec.Apps) != 0 {
			return fmt.Errorf("%w: standard fallback skill must not declare apps", ErrInvalidSkill)
		}
		if err := validateFallbackCapabilities(spec.RequiredCapabilities); err != nil {
			return err
		}
	} else {
		if len(spec.Apps) == 0 || len(spec.Apps) > MaxAppsPerSkill {
			return fmt.Errorf("%w: dive_desktop.apps must contain 1..%d rules", ErrInvalidSkill, MaxAppsPerSkill)
		}
		for i, app := range spec.Apps {
			if err := validateAppRule(i, app); err != nil {
				return err
			}
		}
		if err := validateCapabilities(spec.ExecutionMode, spec.RequiredCapabilities); err != nil {
			return err
		}
	}

	switch spec.RiskCeiling {
	case RiskL0, RiskL1, RiskL2, RiskL3:
	default:
		return fmt.Errorf("%w: unsupported risk_ceiling %q", ErrInvalidSkill, spec.RiskCeiling)
	}
	if spec.ExecutionMode == ExecModeGuideOnly && spec.RiskCeiling != RiskL0 {
		return fmt.Errorf("%w: guide_only skill must declare risk_ceiling L0 (got %q)", ErrInvalidSkill, spec.RiskCeiling)
	}

	switch spec.SensitivePolicy {
	case SensitiveDefaultHardFloor, SensitiveStrictAXOnly, SensitiveSingleAppPrivate:
	default:
		return fmt.Errorf("%w: unsupported sensitive_policy %q", ErrInvalidSkill, spec.SensitivePolicy)
	}

	if len(spec.Parameters) > MaxParamsPerSkill {
		return fmt.Errorf("%w: parameters count %d exceeds limit %d", ErrInvalidSkill, len(spec.Parameters), MaxParamsPerSkill)
	}
	seenParams := make(map[string]struct{}, len(spec.Parameters))
	for i, param := range spec.Parameters {
		if err := validateParameter(i, param, seenParams); err != nil {
			return err
		}
	}

	if len(spec.Steps) == 0 || len(spec.Steps) > MaxStepsPerSkill {
		return fmt.Errorf("%w: dive_desktop.steps must contain 1..%d steps", ErrInvalidSkill, MaxStepsPerSkill)
	}
	seenStepIDs := make(map[string]struct{}, len(spec.Steps))
	for i, step := range spec.Steps {
		if err := validateStep(i, step, spec.ExecutionMode, d.standardFallback, seenStepIDs); err != nil {
			return err
		}
	}
	return nil
}

func validateAppRule(idx int, app AppMatchRule) error {
	if strings.TrimSpace(app.DisplayName) == "" || len(app.DisplayName) > 128 {
		return fmt.Errorf("%w: apps[%d].display_name must be 1..128 bytes", ErrInvalidSkill, idx)
	}
	if err := checkSafeText("apps.display_name", app.DisplayName); err != nil {
		return err
	}
	if len(app.BundleIDs) == 0 && len(app.Executables) == 0 && len(app.WMClasses) == 0 && len(app.TitlePatterns) == 0 {
		return fmt.Errorf("%w: apps[%d] must specify at least one selector (bundle_ids, executables, wm_classes, or title_patterns)", ErrInvalidSkill, idx)
	}
	for _, exe := range app.Executables {
		trimmed := strings.TrimSpace(exe)
		if trimmed == "" || strings.ContainsAny(trimmed, `/\`) || strings.Contains(trimmed, "..") {
			return fmt.Errorf("%w: apps[%d].executables entry %q must be a plain executable basename", ErrInvalidSkill, idx, exe)
		}
		if err := checkSafeText("apps.executables", trimmed); err != nil {
			return err
		}
	}
	for _, b := range app.BundleIDs {
		if strings.TrimSpace(b) == "" || len(b) > 256 {
			return fmt.Errorf("%w: apps[%d].bundle_ids contains empty/oversized entry", ErrInvalidSkill, idx)
		}
		if err := checkSafeText("apps.bundle_ids", b); err != nil {
			return err
		}
	}
	for _, w := range app.WMClasses {
		if strings.TrimSpace(w) == "" || len(w) > 256 {
			return fmt.Errorf("%w: apps[%d].wm_classes contains empty/oversized entry", ErrInvalidSkill, idx)
		}
		if err := checkSafeText("apps.wm_classes", w); err != nil {
			return err
		}
	}
	for _, tp := range app.TitlePatterns {
		if strings.TrimSpace(tp) == "" || len(tp) > 256 {
			return fmt.Errorf("%w: apps[%d].title_patterns contains empty/oversized entry", ErrInvalidSkill, idx)
		}
		if err := checkSafeText("apps.title_patterns", tp); err != nil {
			return err
		}
	}
	if err := checkSafeText("apps.version_range", app.VersionRange); err != nil {
		return err
	}
	return nil
}

func validateFallbackCapabilities(caps []Capability) error {
	if len(caps) == 0 {
		return fmt.Errorf("%w: standard fallback required_capabilities must include screen_read", ErrInvalidSkill)
	}
	seen := make(map[Capability]struct{}, len(caps))
	for _, c := range caps {
		if c != CapScreenRead {
			return fmt.Errorf("%w: standard fallback skill only permits screen_read capability (got %q)", ErrInvalidSkill, c)
		}
		if _, dup := seen[c]; dup {
			return fmt.Errorf("%w: duplicate capability %q", ErrInvalidSkill, c)
		}
		seen[c] = struct{}{}
	}
	return nil
}

func validateCapabilities(mode ExecutionMode, caps []Capability) error {
	if len(caps) == 0 {
		return fmt.Errorf("%w: required_capabilities must include screen_read", ErrInvalidSkill)
	}
	seen := make(map[Capability]struct{}, len(caps))
	hasScreenRead := false
	for _, c := range caps {
		switch c {
		case CapScreenRead:
			hasScreenRead = true
		case CapAXRead, CapMic:
		case CapControlledInput:
			if mode == ExecModeGuideOnly {
				return fmt.Errorf("%w: controlled_input capability is forbidden on guide_only skills", ErrInvalidSkill)
			}
		default:
			return fmt.Errorf("%w: unsupported capability %q", ErrInvalidSkill, c)
		}
		if _, dup := seen[c]; dup {
			return fmt.Errorf("%w: duplicate capability %q", ErrInvalidSkill, c)
		}
		seen[c] = struct{}{}
	}
	if !hasScreenRead {
		return fmt.Errorf("%w: required_capabilities must include screen_read", ErrInvalidSkill)
	}
	return nil
}

func validateParameter(idx int, p SkillParameter, seen map[string]struct{}) error {
	if !isValidParamName(p.Name) {
		return fmt.Errorf("%w: parameters[%d].name %q must match ^[a-z][a-z0-9_]*$ (<= 48 chars)", ErrInvalidSkill, idx, p.Name)
	}
	if _, dup := seen[p.Name]; dup {
		return fmt.Errorf("%w: duplicate parameter name %q", ErrInvalidSkill, p.Name)
	}
	seen[p.Name] = struct{}{}

	if p.Secret && strings.TrimSpace(p.Default) != "" {
		return fmt.Errorf("%w: secret parameter %q must not embed a default value in SKILL.md", ErrInvalidSkill, p.Name)
	}
	if err := checkSafeText("parameter.description", p.Description); err != nil {
		return err
	}
	if err := checkSafeText("parameter.default", p.Default); err != nil {
		return err
	}
	switch p.Type {
	case ParamEnum:
		if len(p.AllowedValues) == 0 {
			return fmt.Errorf("%w: enum parameter %q requires non-empty allowed_values", ErrInvalidSkill, p.Name)
		}
		if p.Default != "" && !slices.Contains(p.AllowedValues, p.Default) {
			return fmt.Errorf("%w: enum parameter %q default %q not in allowed_values", ErrInvalidSkill, p.Name, p.Default)
		}
	case ParamString:
	case ParamInt:
		if p.Default != "" {
			if _, err := strconv.Atoi(p.Default); err != nil {
				return fmt.Errorf("%w: int parameter %q has non-integer default %q", ErrInvalidSkill, p.Name, p.Default)
			}
		}
	case ParamBool:
		if p.Default != "" && p.Default != "true" && p.Default != "false" {
			return fmt.Errorf("%w: bool parameter %q has invalid default %q", ErrInvalidSkill, p.Name, p.Default)
		}
	default:
		return fmt.Errorf("%w: parameter %q has unsupported type %q", ErrInvalidSkill, p.Name, p.Type)
	}
	return nil
}

func validateStep(idx int, step SkillStep, mode ExecutionMode, standardFallback bool, seenIDs map[string]struct{}) error {
	if !isValidSlug(step.ID, 64) {
		return fmt.Errorf("%w: steps[%d].id %q must match ^[a-z0-9]+(-[a-z0-9]+)*$", ErrInvalidSkill, idx, step.ID)
	}
	if _, dup := seenIDs[step.ID]; dup {
		return fmt.Errorf("%w: duplicate step id %q", ErrInvalidSkill, step.ID)
	}
	seenIDs[step.ID] = struct{}{}

	if strings.TrimSpace(step.Title) == "" || len(step.Title) > 256 {
		return fmt.Errorf("%w: steps[%d].title must be 1..256 bytes", ErrInvalidSkill, idx)
	}
	if strings.TrimSpace(step.Instruction) == "" || len(step.Instruction) > MaxStringFieldBytes {
		return fmt.Errorf("%w: steps[%d].instruction must be 1..%d bytes", ErrInvalidSkill, idx, MaxStringFieldBytes)
	}
	if err := checkSafeText("step.title", step.Title); err != nil {
		return err
	}
	if err := checkSafeText("step.instruction", step.Instruction); err != nil {
		return err
	}

	// Validate 3-tier anchor strategy (standard fallback skills strictly omit anchors).
	a := step.AnchorStrategy
	if standardFallback {
		if !step.Precondition.WindowNotSensitive {
			return fmt.Errorf("%w: standard fallback steps[%d] (%s) must enforce window_not_sensitive", ErrInvalidSkill, idx, step.ID)
		}
		if step.Precondition.ActiveAppMatch {
			return fmt.Errorf("%w: standard fallback steps[%d] (%s) must not require active_app_match", ErrInvalidSkill, idx, step.ID)
		}
		if a.AX != nil || a.VLM != nil || a.RelativeROI != nil {
			return fmt.Errorf("%w: standard fallback steps[%d] (%s) must not declare anchor_strategy", ErrInvalidSkill, idx, step.ID)
		}
	} else if a.AX == nil && a.VLM == nil && a.RelativeROI == nil {
		return fmt.Errorf("%w: steps[%d] (%s) requires at least one anchor_strategy tier (ax, vlm, or relative_roi)", ErrInvalidSkill, idx, step.ID)
	}
	if a.AX != nil {
		roleNorm := strings.ToLower(strings.TrimSpace(a.AX.Role))
		if isSensitiveAXRole(roleNorm) {
			return fmt.Errorf("%w: steps[%d] (%s) AX role %q is forbidden", ErrSensitiveTargetForbidden, idx, step.ID, a.AX.Role)
		}
		if roleNorm == "" && len(a.AX.NameContains) == 0 {
			return fmt.Errorf("%w: steps[%d] (%s) ax anchor requires role or name_contains", ErrInvalidSkill, idx, step.ID)
		}
		for _, n := range a.AX.NameContains {
			if err := checkSafeText("ax.name_contains", n); err != nil {
				return err
			}
		}
		for _, p := range a.AX.ParentTitleContains {
			if err := checkSafeText("ax.parent_title_contains", p); err != nil {
				return err
			}
		}
	}
	if a.VLM != nil {
		if strings.TrimSpace(a.VLM.VisualDesc) == "" || len(a.VLM.VisualDesc) > MaxStringFieldBytes {
			return fmt.Errorf("%w: steps[%d] (%s) vlm.visual_desc must be non-empty and <= %d bytes", ErrInvalidSkill, idx, step.ID, MaxStringFieldBytes)
		}
		if err := checkSafeText("vlm.visual_desc", a.VLM.VisualDesc); err != nil {
			return err
		}
	}
	if a.RelativeROI != nil {
		if err := a.RelativeROI.Validate(); err != nil {
			return fmt.Errorf("steps[%d] (%s): %w", idx, step.ID, err)
		}
	}

	// Validate VisualCue.
	switch step.VisualCue.Kind {
	case CueSpotlight, CueGhostCursor, CueStepCard, CueCallout:
	default:
		return fmt.Errorf("%w: steps[%d] (%s) unsupported visual_cue.kind %q", ErrInvalidSkill, idx, step.ID, step.VisualCue.Kind)
	}
	if !isSafeCueColor(step.VisualCue.Color) {
		return fmt.Errorf("%w: steps[%d] (%s) unsupported visual_cue.color %q", ErrInvalidSkill, idx, step.ID, step.VisualCue.Color)
	}
	if strings.TrimSpace(step.VisualCue.Label) == "" || len(step.VisualCue.Label) > 256 {
		return fmt.Errorf("%w: steps[%d] (%s) visual_cue.label must be 1..256 bytes", ErrInvalidSkill, idx, step.ID)
	}
	if err := checkSafeText("visual_cue.label", step.VisualCue.Label); err != nil {
		return err
	}

	// Validate PostconditionVerify.
	pv := step.PostconditionVerify
	switch pv.Mode {
	case VerifyAnyOf, VerifyAllOf:
	default:
		return fmt.Errorf("%w: steps[%d] (%s) unsupported postcondition_verify.mode %q", ErrInvalidSkill, idx, step.ID, pv.Mode)
	}
	if len(pv.Checks) == 0 || len(pv.Checks) > MaxChecksPerStep {
		return fmt.Errorf("%w: steps[%d] (%s) postcondition_verify.checks must have 1..%d entries", ErrInvalidSkill, idx, step.ID, MaxChecksPerStep)
	}
	if pv.TimeoutMS < 0 || pv.TimeoutMS > MaxStepTimeoutMS {
		return fmt.Errorf("%w: steps[%d] (%s) postcondition_verify.timeout_ms out of range [0..%d]", ErrInvalidSkill, idx, step.ID, MaxStepTimeoutMS)
	}
	for ci, chk := range pv.Checks {
		if standardFallback && chk.Kind != CheckManualConfirm {
			return fmt.Errorf("%w: standard fallback steps[%d] (%s) checks[%d] must be manual_confirm (got %q)", ErrInvalidSkill, idx, step.ID, ci, chk.Kind)
		}
		if err := validatePostconditionCheck(idx, step.ID, ci, chk); err != nil {
			return err
		}
	}

	// Validate optional ActionHint.
	if step.ActionHint != nil {
		if standardFallback || mode == ExecModeGuideOnly {
			return fmt.Errorf("%w: steps[%d] (%s) action_hint is forbidden on guide_only skills", ErrInvalidSkill, idx, step.ID)
		}
		if _, ok := allowedActionHintKinds[step.ActionHint.Kind]; !ok {
			return fmt.Errorf("%w: steps[%d] (%s) disallowed action_hint.kind %q", ErrInvalidSkill, idx, step.ID, step.ActionHint.Kind)
		}
		if !isFinite(step.ActionHint.DeltaY) || math.Abs(step.ActionHint.DeltaY) > 10_000 {
			return fmt.Errorf("%w: steps[%d] (%s) invalid action_hint.delta_y", ErrInvalidSkill, idx, step.ID)
		}
		if err := checkSafeText("action_hint.summary", step.ActionHint.Summary); err != nil {
			return err
		}
	}
	return nil
}

func validatePostconditionCheck(stepIdx int, stepID string, chkIdx int, chk PostconditionCheck) error {
	switch chk.Kind {
	case CheckAXLabelChange, CheckWindowTitleChange:
		if len(chk.ExpectedContains) == 0 {
			return fmt.Errorf("%w: steps[%d] (%s) checks[%d] (%s) requires non-empty expected_contains", ErrInvalidSkill, stepIdx, stepID, chkIdx, chk.Kind)
		}
		for _, exp := range chk.ExpectedContains {
			if strings.TrimSpace(exp) == "" || len(exp) > 256 {
				return fmt.Errorf("%w: steps[%d] (%s) checks[%d] expected_contains has empty/oversized item", ErrInvalidSkill, stepIdx, stepID, chkIdx)
			}
			if err := checkSafeText("check.expected_contains", exp); err != nil {
				return err
			}
		}
	case CheckROIPixelDelta:
		if chk.ROIRelative == nil {
			return fmt.Errorf("%w: steps[%d] (%s) checks[%d] roi_pixel_delta requires roi_relative", ErrInvalidSkill, stepIdx, stepID, chkIdx)
		}
		if err := chk.ROIRelative.Validate(); err != nil {
			return fmt.Errorf("steps[%d] (%s) checks[%d]: %w", stepIdx, stepID, chkIdx, err)
		}
		if !isFinite(chk.MinDeltaRatio) || chk.MinDeltaRatio <= 0 || chk.MinDeltaRatio > 1.0 {
			return fmt.Errorf("%w: steps[%d] (%s) checks[%d] min_delta_ratio must be in (0, 1]", ErrInvalidSkill, stepIdx, stepID, chkIdx)
		}
	case CheckROISettled:
		if chk.ROIRelative == nil {
			return fmt.Errorf("%w: steps[%d] (%s) checks[%d] roi_settled requires roi_relative", ErrInvalidSkill, stepIdx, stepID, chkIdx)
		}
		if err := chk.ROIRelative.Validate(); err != nil {
			return fmt.Errorf("steps[%d] (%s) checks[%d]: %w", stepIdx, stepID, chkIdx, err)
		}
		if chk.StableMS < MinStableDurationMS || chk.StableMS > MaxStableDurationMS {
			return fmt.Errorf("%w: steps[%d] (%s) checks[%d] stable_ms must be in [%d..%d]", ErrInvalidSkill, stepIdx, stepID, chkIdx, MinStableDurationMS, MaxStableDurationMS)
		}
	case CheckManualConfirm:
		// Always valid.
	default:
		return fmt.Errorf("%w: steps[%d] (%s) checks[%d] unsupported kind %q", ErrInvalidSkill, stepIdx, stepID, chkIdx, chk.Kind)
	}
	return nil
}

func isValidSlug(s string, maxLen int) bool {
	if len(s) == 0 || len(s) > maxLen {
		return false
	}
	prevHyphen := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			prevHyphen = false
			continue
		}
		if c == '-' && i > 0 && i < len(s)-1 && !prevHyphen {
			prevHyphen = true
			continue
		}
		return false
	}
	return true
}

func isValidParamName(s string) bool {
	if len(s) == 0 || len(s) > 48 {
		return false
	}
	if s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' {
			continue
		}
		return false
	}
	return true
}

func isSafeCueColor(raw string) bool {
	c := strings.ToLower(strings.TrimSpace(raw))
	if c == "" {
		return true // defaults cleanly to blue
	}
	if _, ok := allowedSafeColors[c]; ok {
		return true
	}
	if len(c) == 7 && c[0] == '#' {
		for i := 1; i < 7; i++ {
			ch := c[i]
			if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
				return false
			}
		}
		return true
	}
	return false
}

func isSensitiveAXRole(role string) bool {
	norm := strings.ToLower(strings.TrimSpace(role))
	if norm == "" {
		return false
	}
	if _, ok := forbiddenSensitiveAXRoles[norm]; ok {
		return true
	}
	return strings.Contains(norm, "securetext") || strings.Contains(norm, "password")
}

// NormalizeAXRole maps platform-specific macOS AXRole or Windows UIA/Win32 class tokens
// to cross-platform semantic role names so one SKILL.md works across OSes.
func NormalizeAXRole(role string) string {
	r := strings.ToLower(strings.TrimSpace(role))
	switch r {
	case "button", "axbutton", "pushbutton", "controltype.button":
		return "button"
	case "menu_item", "menuitem", "axmenuitem", "axmenubaritem", "controltype.menuitem":
		return "menu_item"
	case "checkbox", "axcheckbox", "controltype.checkbox":
		return "checkbox"
	case "tab", "axtab", "axradiobutton", "controltype.tabitem":
		return "tab"
	case "text_field", "textfield", "axtextfield", "axtextarea", "edit", "controltype.edit":
		return "text_field"
	case "combo_box", "combobox", "axpopupbutton", "axcombobox", "controltype.combobox":
		return "combo_box"
	case "tree_item", "treeitem", "axrow", "axoutline", "controltype.treeitem":
		return "tree_item"
	case "link", "axlink", "hyperlink", "controltype.hyperlink":
		return "link"
	default:
		return r
	}
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func checkSafeText(field, s string) error {
	if !utf8.ValidString(s) {
		return fmt.Errorf("%w: %s contains invalid UTF-8", ErrInvalidUTF8, field)
	}
	for _, r := range s {
		if isBiDiRune(r) {
			return fmt.Errorf("%w: %s contains BiDi control rune U+%04X", ErrBiDiControlChar, field, r)
		}
		if isForbiddenControlRune(r) {
			return fmt.Errorf("%w: %s contains forbidden control rune U+%04X", ErrForbiddenControlChar, field, r)
		}
	}
	return nil
}

func isBiDiRune(r rune) bool {
	return (r >= 0x202A && r <= 0x202E) ||
		(r >= 0x2066 && r <= 0x2069) ||
		r == 0x200E || r == 0x200F || r == 0x061C
}

func isForbiddenControlRune(r rune) bool {
	if r == '\n' || r == '\r' || r == '\t' {
		return false
	}
	return (r >= 0x00 && r <= 0x1F) || r == 0x7F
}
