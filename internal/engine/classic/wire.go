package classic

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"runtime"
	"strings"

	"github.com/web-casa/divemakeup/internal/decision/grounding"
	"github.com/web-casa/divemakeup/internal/domain"
)

// SchemaValidationError marks a recoverable planner output schema failure (such as missing
// required fields, invalid target URL/app, out-of-range element_id, malformed plan JSON, or
// exceeding MaxBatchActions) eligible for bounded zero-image inline repair retries.
type SchemaValidationError struct {
	Reason string
}

func (e *SchemaValidationError) Error() string {
	return "classic: planner schema validation failed: " + e.Reason
}

// IsRecoverableSchemaError reports whether err is a recoverable planner schema error.
func IsRecoverableSchemaError(err error) bool {
	var schemaErr *SchemaValidationError
	return errors.As(err, &schemaErr)
}

// ActionWire is the shared JSON wire schema for both HTTP planners and the CLI bridge planner.
// Alias fields use json.RawMessage so non-string values are safely ignored without aborting decode.
type ActionWire struct {
	Kind           string          `json:"kind"`
	ElementID      int             `json:"element_id,omitempty"`
	X              float64         `json:"x,omitempty"`
	Y              float64         `json:"y,omitempty"`
	EndX           float64         `json:"end_x,omitempty"`
	EndY           float64         `json:"end_y,omitempty"`
	DeltaX         float64         `json:"delta_x,omitempty"`
	DeltaY         float64         `json:"delta_y,omitempty"`
	Text           string          `json:"text,omitempty"`
	Keys           []string        `json:"keys,omitempty"`
	MouseButton    string          `json:"mouse_button,omitempty"`
	TargetWindowID string          `json:"target_window_id,omitempty"`
	DisplayID      string          `json:"display_id,omitempty"`
	Summary        string          `json:"summary,omitempty"`
	URL            json.RawMessage `json:"url,omitempty"`
	Href           json.RawMessage `json:"href,omitempty"`
	App            json.RawMessage `json:"app,omitempty"`
	Browser        json.RawMessage `json:"browser,omitempty"`
	AppName        json.RawMessage `json:"app_name,omitempty"`
	Application    json.RawMessage `json:"application,omitempty"`
	Name           json.RawMessage `json:"name,omitempty"`
	Target         json.RawMessage `json:"target,omitempty"`
	Value          json.RawMessage `json:"value,omitempty"`
	Content        json.RawMessage `json:"content,omitempty"`

	wireDecoded bool
	hasX        bool
	hasY        bool
	hasEndX     bool
	hasEndY     bool
}

func parseOptionalFiniteCoord(raw json.RawMessage, field string) (float64, bool, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0, false, nil
	}
	var v float64
	if err := json.Unmarshal(trimmed, &v); err != nil {
		return 0, false, fmt.Errorf("invalid numeric field %q: %w", field, err)
	}
	if !isFiniteFloat(v) {
		return 0, false, fmt.Errorf("field %q must be finite", field)
	}
	return v, true, nil
}

// UnmarshalJSON safely extracts string-typed kind/text values while preserving raw alias fields.
// Non-string values for kind/text/alias fields decode as empty strings instead of failing decode.
// Coordinate presence (including explicit 0 and to_x/to_y aliases for drag) is recorded so
// omitted coordinates on wire-decoded pointer/drag/scroll actions fail closed with *SchemaValidationError.
func (a *ActionWire) UnmarshalJSON(data []byte) error {
	type rawWire struct {
		Kind           json.RawMessage `json:"kind"`
		ElementID      int             `json:"element_id,omitempty"`
		X              json.RawMessage `json:"x,omitempty"`
		Y              json.RawMessage `json:"y,omitempty"`
		EndX           json.RawMessage `json:"end_x,omitempty"`
		EndY           json.RawMessage `json:"end_y,omitempty"`
		ToX            json.RawMessage `json:"to_x,omitempty"`
		ToY            json.RawMessage `json:"to_y,omitempty"`
		DeltaX         float64         `json:"delta_x,omitempty"`
		DeltaY         float64         `json:"delta_y,omitempty"`
		Text           json.RawMessage `json:"text,omitempty"`
		Keys           []string        `json:"keys,omitempty"`
		MouseButton    json.RawMessage `json:"mouse_button,omitempty"`
		TargetWindowID json.RawMessage `json:"target_window_id,omitempty"`
		DisplayID      json.RawMessage `json:"display_id,omitempty"`
		Summary        json.RawMessage `json:"summary,omitempty"`
		URL            json.RawMessage `json:"url,omitempty"`
		Href           json.RawMessage `json:"href,omitempty"`
		App            json.RawMessage `json:"app,omitempty"`
		Browser        json.RawMessage `json:"browser,omitempty"`
		AppName        json.RawMessage `json:"app_name,omitempty"`
		Application    json.RawMessage `json:"application,omitempty"`
		Name           json.RawMessage `json:"name,omitempty"`
		Target         json.RawMessage `json:"target,omitempty"`
		Value          json.RawMessage `json:"value,omitempty"`
		Content        json.RawMessage `json:"content,omitempty"`
	}
	var rw rawWire
	if err := json.Unmarshal(data, &rw); err != nil {
		return err
	}
	xVal, hasX, err := parseOptionalFiniteCoord(rw.X, "x")
	if err != nil {
		return err
	}
	yVal, hasY, err := parseOptionalFiniteCoord(rw.Y, "y")
	if err != nil {
		return err
	}
	endXVal, hasEndX, err := parseOptionalFiniteCoord(rw.EndX, "end_x")
	if err != nil {
		return err
	}
	toXVal, hasToX, err := parseOptionalFiniteCoord(rw.ToX, "to_x")
	if err != nil {
		return err
	}
	if !hasEndX && hasToX {
		endXVal = toXVal
		hasEndX = true
	}
	endYVal, hasEndY, err := parseOptionalFiniteCoord(rw.EndY, "end_y")
	if err != nil {
		return err
	}
	toYVal, hasToY, err := parseOptionalFiniteCoord(rw.ToY, "to_y")
	if err != nil {
		return err
	}
	if !hasEndY && hasToY {
		endYVal = toYVal
		hasEndY = true
	}
	*a = ActionWire{
		Kind:           extractWireString(rw.Kind),
		ElementID:      rw.ElementID,
		X:              xVal,
		Y:              yVal,
		EndX:           endXVal,
		EndY:           endYVal,
		DeltaX:         rw.DeltaX,
		DeltaY:         rw.DeltaY,
		Text:           extractWireString(rw.Text),
		Keys:           rw.Keys,
		MouseButton:    extractWireString(rw.MouseButton),
		TargetWindowID: extractWireString(rw.TargetWindowID),
		DisplayID:      extractWireString(rw.DisplayID),
		Summary:        extractWireString(rw.Summary),
		URL:            rw.URL,
		Href:           rw.Href,
		App:            rw.App,
		Browser:        rw.Browser,
		AppName:        rw.AppName,
		Application:    rw.Application,
		Name:           rw.Name,
		Target:         rw.Target,
		Value:          rw.Value,
		Content:        rw.Content,
		wireDecoded:    true,
		hasX:           hasX,
		hasY:           hasY,
		hasEndX:        hasEndX,
		hasEndY:        hasEndY,
	}
	return nil
}

// InspectROIWire models a read-only 2x zoom ROI request.
type InspectROIWire struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// PlanWire is the shared top-level JSON plan wire schema across HTTP and CLI bridge planners.
type PlanWire struct {
	Done            bool            `json:"done"`
	Summary         string          `json:"summary"`
	Thought         string          `json:"thought,omitempty"`
	ClarifyQuestion string          `json:"clarify_question,omitempty"`
	Refused         bool            `json:"refused,omitempty"`
	InspectROI      *InspectROIWire `json:"inspect_roi,omitempty"`
	Action          *ActionWire     `json:"action,omitempty"`
	Actions         []ActionWire    `json:"actions,omitempty"`
}

type (
	jsonActionWire     = ActionWire
	jsonInspectROIWire = InspectROIWire
	jsonPlanWire       = PlanWire
)

// extractWireString decodes a JSON string verbatim without sanitizing or stripping characters.
// Non-string JSON values (null, numbers, booleans, arrays, objects) return "".
func extractWireString(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || trimmed[0] != '"' {
		return ""
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return ""
	}
	return s
}

// resolveText normalizes required target text strictly when strings.TrimSpace(a.Text) == "".
// Returned strings remain completely raw (never passed through sanitizePlannerText) so
// domain.ValidateOpenURLTarget / domain.ValidateOpenAppTarget strictly reject unsafe payloads.
func (a ActionWire) resolveText() string {
	if strings.TrimSpace(a.Text) != "" {
		return a.Text
	}
	kind := domain.ActionKind(strings.TrimSpace(a.Kind))
	var candidates []json.RawMessage
	switch kind {
	case domain.ActionOpenURL:
		candidates = []json.RawMessage{a.URL, a.Href, a.Target, a.Value}
	case domain.ActionOpenApp:
		candidates = []json.RawMessage{a.App, a.AppName, a.Application, a.Name, a.Target, a.Value}
	case domain.ActionText:
		candidates = []json.RawMessage{a.Value, a.Content}
	default:
		return a.Text
	}
	for _, raw := range candidates {
		if s := extractWireString(raw); strings.TrimSpace(s) != "" {
			return s
		}
	}
	if kind == domain.ActionText {
		for _, raw := range candidates {
			if s := extractWireString(raw); s != "" {
				return s
			}
		}
	}
	return a.Text
}

// resolveOpenURLBrowser extracts and validates the raw optional browser target field for open_url.
// Non-null non-string JSON values or conflicting browser families fail closed with *SchemaValidationError.
// The returned string is kept unmodified so domain.ValidateOpenURLBrowserTarget validates it strictly.
func (a ActionWire) resolveOpenURLBrowser() (string, error) {
	if domain.ActionKind(strings.TrimSpace(a.Kind)) != domain.ActionOpenURL {
		return "", nil
	}
	candidates := []json.RawMessage{a.App, a.Browser, a.AppName, a.Application}
	first := ""
	for _, raw := range candidates {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			continue
		}
		if trimmed[0] != '"' {
			return "", &SchemaValidationError{Reason: "open_url browser field must be a string"}
		}
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return "", &SchemaValidationError{Reason: "open_url browser field must be a string"}
		}
		if strings.TrimSpace(s) == "" {
			continue
		}
		if first == "" {
			first = s
			continue
		}
		if !strings.EqualFold(first, s) && !domain.SameBrowserFamily(first, s) {
			return "", &SchemaValidationError{Reason: "open_url has conflicting browser fields"}
		}
	}
	return first, nil
}

// ToDomainAction converts ActionWire into a domain.Action with raw alias fallback on Text.
func (a ActionWire) ToDomainAction() (domain.Action, error) {
	return a.toDomainAction()
}

func (a ActionWire) toDomainAction() (domain.Action, error) {
	kind := strings.TrimSpace(a.Kind)
	if kind == "" {
		return domain.Action{}, &SchemaValidationError{Reason: "action is missing required field \"kind\""}
	}
	var app string
	if domain.ActionKind(kind) == domain.ActionOpenURL {
		var err error
		app, err = a.resolveOpenURLBrowser()
		if err != nil {
			return domain.Action{}, err
		}
	}
	if a.wireDecoded {
		switch domain.ActionKind(kind) {
		case domain.ActionMove, domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick:
			if a.ElementID <= 0 && (!a.hasX || !a.hasY) {
				return domain.Action{}, &SchemaValidationError{
					Reason: fmt.Sprintf("%s requires explicit \"x\" and \"y\" coordinates when element_id is omitted", kind),
				}
			}
		case domain.ActionDrag:
			if a.ElementID <= 0 && (!a.hasX || !a.hasY) {
				return domain.Action{}, &SchemaValidationError{
					Reason: "drag requires explicit \"x\" and \"y\" coordinates when element_id is omitted",
				}
			}
			if !a.hasEndX || !a.hasEndY {
				return domain.Action{}, &SchemaValidationError{
					Reason: "drag requires explicit \"end_x\"/\"to_x\" and \"end_y\"/\"to_y\" coordinates",
				}
			}
		case domain.ActionScroll:
			if a.ElementID <= 0 && (!a.hasX || !a.hasY) {
				return domain.Action{}, &SchemaValidationError{
					Reason: "scroll requires explicit \"x\" and \"y\" coordinates when element_id is omitted",
				}
			}
			if !isFiniteFloat(a.DeltaX) || !isFiniteFloat(a.DeltaY) || (a.DeltaX == 0 && a.DeltaY == 0) {
				return domain.Action{}, &SchemaValidationError{
					Reason: "scroll requires non-zero finite \"delta_x\" or \"delta_y\"",
				}
			}
		}
	}
	return domain.Action{
		Kind:           domain.ActionKind(kind),
		TargetPoint:    domain.Point{X: a.X, Y: a.Y},
		EndPoint:       domain.Point{X: a.EndX, Y: a.EndY},
		DeltaX:         a.DeltaX,
		DeltaY:         a.DeltaY,
		Text:           a.resolveText(),
		App:            app,
		Keys:           a.Keys,
		MouseButton:    strings.TrimSpace(a.MouseButton),
		TargetWindowID: strings.TrimSpace(a.TargetWindowID),
		DisplayID:      strings.TrimSpace(a.DisplayID),
		Summary:        sanitizePlannerText(a.Summary),
	}, nil
}

// ToDecision converts PlanWire into a validated PlanDecision.
// Exceeding MaxBatchActions returns a recoverable *SchemaValidationError instead of silently truncating.
func (w PlanWire) ToDecision() (PlanDecision, error) {
	return w.toDecision()
}

func (w PlanWire) toDecision() (PlanDecision, error) {
	dec := PlanDecision{
		Done:            w.Done,
		Summary:         sanitizePlannerText(w.Summary),
		Thought:         sanitizePlannerText(w.Thought),
		ClarifyQuestion: sanitizePlannerText(w.ClarifyQuestion),
		Refused:         w.Refused,
	}
	if dec.Done || dec.ClarifyQuestion != "" || dec.Refused {
		return dec, nil
	}
	if w.InspectROI != nil {
		roi := domain.Rect{X: w.InspectROI.X, Y: w.InspectROI.Y, Width: w.InspectROI.Width, Height: w.InspectROI.Height}
		if !roi.Valid() {
			return PlanDecision{}, &SchemaValidationError{Reason: "inspect_roi must have finite x,y and positive width,height"}
		}
		dec.InspectROI = &roi
		return dec, nil
	}
	if len(w.Actions) > 0 {
		if len(w.Actions) > MaxBatchActions {
			return PlanDecision{}, &SchemaValidationError{
				Reason: fmt.Sprintf("actions batch has %d items, exceeding maximum %d (return 1..%d actions)", len(w.Actions), MaxBatchActions, MaxBatchActions),
			}
		}
		dec.Actions = make([]domain.Action, 0, len(w.Actions))
		dec.ActionElementIDs = make([]int, 0, len(w.Actions))
		for i := range w.Actions {
			act, err := w.Actions[i].toDomainAction()
			if err != nil {
				return PlanDecision{}, err
			}
			dec.Actions = append(dec.Actions, act)
			dec.ActionElementIDs = append(dec.ActionElementIDs, w.Actions[i].ElementID)
		}
		first := dec.Actions[0]
		dec.Action = &first
		dec.TargetElementID = dec.ActionElementIDs[0]
		return dec, nil
	}
	if w.Action == nil || strings.TrimSpace(w.Action.Kind) == "" {
		return PlanDecision{}, &SchemaValidationError{Reason: "done=false requires a valid \"action\" or \"actions\" array with non-empty \"kind\""}
	}
	act, err := w.Action.toDomainAction()
	if err != nil {
		return PlanDecision{}, err
	}
	dec.Action = &act
	dec.TargetElementID = w.Action.ElementID
	dec.Actions = []domain.Action{act}
	dec.ActionElementIDs = []int{w.Action.ElementID}
	return dec, nil
}

// ParsePlanJSON extracts the plan JSON object (stripping think tags, markdown fences, and wrapping prose),
// decodes it using the shared alias-normalizing PlanWire, and returns a PlanDecision.
// Empty, malformed, or schema-invalid JSON returns a recoverable *SchemaValidationError.
func ParsePlanJSON(raw string) (PlanDecision, error) {
	extracted := extractPlannerJSON(raw)
	if extracted == "" {
		return PlanDecision{}, &SchemaValidationError{Reason: "empty plan JSON reply"}
	}
	var wire PlanWire
	if err := json.Unmarshal([]byte(extracted), &wire); err != nil {
		return PlanDecision{}, &SchemaValidationError{Reason: fmt.Sprintf("decode plan JSON: %v", err)}
	}
	return wire.toDecision()
}

// FormatAXElementsTable renders the bounded interactive AX controls table identically across
// HTTP planners and the CLI bridge planner.
func FormatAXElementsTable(els []grounding.Element) string {
	if len(els) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Interactive Controls (use element_id or x,y):\n")
	for i, el := range els {
		c := el.Center()
		role := sanitizePlannerText(el.Role)
		name := sanitizePlannerText(el.Name)
		fmt.Fprintf(&b, "  [%d] role=%q name=%q center=(%.0f,%.0f) focused=%t\n",
			i+1, role, name, c.X, c.Y, el.Focused)
	}
	return b.String()
}

func isFiniteFloat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// validatePlannedActionFields atomically validates required fields and coordinate finiteness
// for a single planned action before any pending step record or broker proposal is submitted.
// High-risk shell/admin open_app targets (highRiskShellOrAdmin == true, err == nil) are preserved
// so SafetyBroker continues routing them to isolated approval.
func validatePlannedActionFields(act domain.Action, elemID int, bi int, maxAX int) error {
	switch act.Kind {
	case domain.ActionOpenURL:
		if strings.TrimSpace(act.Text) == "" {
			return &SchemaValidationError{Reason: fmt.Sprintf("action[%d] open_url requires non-empty http/https URL in \"text\"", bi)}
		}
		if _, err := domain.ValidateOpenURLTarget(act.Text); err != nil {
			return &SchemaValidationError{Reason: fmt.Sprintf("action[%d] open_url has invalid target in \"text\": %v", bi, err)}
		}
		if strings.TrimSpace(act.App) != "" {
			if _, err := domain.ValidateOpenURLBrowserTarget(act.App, runtime.GOOS); err != nil {
				return &SchemaValidationError{Reason: fmt.Sprintf("action[%d] open_url has invalid browser in \"app\": %v", bi, err)}
			}
		}
	case domain.ActionOpenApp:
		if strings.TrimSpace(act.Text) == "" {
			return &SchemaValidationError{Reason: fmt.Sprintf("action[%d] open_app requires non-empty application name in \"text\"", bi)}
		}
		if _, _, err := domain.ValidateOpenAppTarget(act.Text); err != nil {
			return &SchemaValidationError{Reason: fmt.Sprintf("action[%d] open_app has invalid target in \"text\": %v", bi, err)}
		}
	case domain.ActionText:
		if len(act.Text) == 0 {
			return &SchemaValidationError{Reason: fmt.Sprintf("action[%d] text requires non-empty \"text\"", bi)}
		}
	case domain.ActionPress, domain.ActionHotkey:
		if len(act.Keys) == 0 {
			return &SchemaValidationError{Reason: fmt.Sprintf("action[%d] %s requires non-empty \"keys\" array", bi, act.Kind)}
		}
		for ki, k := range act.Keys {
			if strings.TrimSpace(k) == "" {
				return &SchemaValidationError{Reason: fmt.Sprintf("action[%d] %s has empty key at keys[%d]", bi, act.Kind, ki)}
			}
		}
	case domain.ActionFocusWindow:
		if strings.TrimSpace(act.TargetWindowID) == "" {
			return &SchemaValidationError{Reason: fmt.Sprintf("action[%d] focus_window requires non-empty \"target_window_id\"", bi)}
		}
	case domain.ActionMove, domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick:
		if elemID != 0 {
			if elemID < 1 || elemID > maxAX {
				return &SchemaValidationError{Reason: fmt.Sprintf("action[%d] %s has out-of-range element_id %d (valid range 1..%d)", bi, act.Kind, elemID, maxAX)}
			}
		} else {
			if !isFiniteFloat(act.TargetPoint.X) || !isFiniteFloat(act.TargetPoint.Y) {
				return &SchemaValidationError{Reason: fmt.Sprintf("action[%d] %s requires finite x and y coordinates", bi, act.Kind)}
			}
		}
	case domain.ActionDrag:
		if elemID != 0 {
			return &SchemaValidationError{Reason: fmt.Sprintf("action[%d] drag does not accept element_id; specify explicit x, y, end_x, and end_y coordinates", bi)}
		}
		if !isFiniteFloat(act.TargetPoint.X) || !isFiniteFloat(act.TargetPoint.Y) ||
			!isFiniteFloat(act.EndPoint.X) || !isFiniteFloat(act.EndPoint.Y) {
			return &SchemaValidationError{Reason: fmt.Sprintf("action[%d] drag requires finite x, y, end_x, and end_y coordinates", bi)}
		}
	case domain.ActionScroll:
		if elemID != 0 {
			if elemID < 1 || elemID > maxAX {
				return &SchemaValidationError{Reason: fmt.Sprintf("action[%d] scroll has out-of-range element_id %d (valid range 1..%d)", bi, elemID, maxAX)}
			}
		}
		if !isFiniteFloat(act.TargetPoint.X) || !isFiniteFloat(act.TargetPoint.Y) ||
			!isFiniteFloat(act.DeltaX) || !isFiniteFloat(act.DeltaY) {
			return &SchemaValidationError{Reason: fmt.Sprintf("action[%d] scroll requires finite x, y, delta_x, and delta_y values", bi)}
		}
		if act.DeltaX == 0 && act.DeltaY == 0 {
			return &SchemaValidationError{Reason: fmt.Sprintf("action[%d] scroll requires non-zero delta_x or delta_y", bi)}
		}
	case domain.ActionRelease:
		// No required fields.
	default:
		return &SchemaValidationError{Reason: fmt.Sprintf("action[%d] has unsupported kind %q", bi, act.Kind)}
	}
	return nil
}

func validatePlannedBatch(actions []domain.Action, elemIDs []int, maxAX int) error {
	if len(actions) == 0 {
		return &SchemaValidationError{Reason: "done=false requires at least one action"}
	}
	if len(actions) > MaxBatchActions {
		return &SchemaValidationError{
			Reason: fmt.Sprintf("actions batch has %d items, exceeding maximum %d (return 1..%d actions)", len(actions), MaxBatchActions, MaxBatchActions),
		}
	}
	for i, act := range actions {
		elemID := 0
		if i < len(elemIDs) {
			elemID = elemIDs[i]
		}
		if err := validatePlannedActionFields(act, elemID, i, maxAX); err != nil {
			return err
		}
	}
	return nil
}

func formatSchemaRepairHint(err error) string {
	detail := sanitizePlannerText(err.Error())
	return fmt.Sprintf(
		"Schema repair required (previous reply rejected before execution): %s. Return ONLY valid JSON matching the schema with all required fields: kind=\"open_url\" puts full http/https URL in \"text\" (and optional target browser name in \"app\"); kind=\"open_app\" puts valid application name in \"text\"; kind=\"text\" requires non-empty \"text\"; kind=\"press\"/\"hotkey\" require non-empty \"keys\"; kind=\"focus_window\" requires \"target_window_id\"; pointer/drag/scroll require explicit finite x,y when element_id is omitted (plus end_x,end_y for drag and non-zero delta_x/delta_y for scroll); \"actions\" length must be 1..%d.",
		detail, MaxBatchActions,
	)
}
