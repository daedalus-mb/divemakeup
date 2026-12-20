package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	MaxWorkflowSteps     = 8
	MaxWorkflowsStored   = 64
	MaxWorkflowStepBytes = 1024
	MaxWorkflowFileBytes = 1 << 20 // 1 MiB ceiling on workflows.json
)

var (
	// ErrWorkflowOriginForbidden forbids voice/model/screen/web creation or mutation of workflows (anti-injection).
	ErrWorkflowOriginForbidden = errors.New("store: workflows can only be saved by explicit OriginUser action (voice/model mutation forbidden)")
	// ErrInvalidWorkflow indicates a malformed workflow definition, symlink path, control chars, or missing variable binding.
	ErrInvalidWorkflow = errors.New("store: invalid workflow definition")

	workflowVarRe = regexp.MustCompile(`\{\{([A-Za-z0-9_]{1,32})\}\}`)
)

// Workflow is a parameterized local reusable prompt/step template (1..8 steps, {{var}} placeholders).
type Workflow struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Variables   []string `json:"variables,omitempty"`
	Steps       []string `json:"steps"`
}

// Validate checks structural bounds (1..8 steps, valid ID/Name, bounded length).
func (w Workflow) Validate() error {
	if strings.TrimSpace(w.ID) == "" || len(w.ID) > 64 {
		return fmt.Errorf("%w: invalid id", ErrInvalidWorkflow)
	}
	if strings.TrimSpace(w.Name) == "" || len(w.Name) > 128 {
		return fmt.Errorf("%w: invalid name", ErrInvalidWorkflow)
	}
	if len(w.Steps) == 0 || len(w.Steps) > MaxWorkflowSteps {
		return fmt.Errorf("%w: steps count must be 1..%d", ErrInvalidWorkflow, MaxWorkflowSteps)
	}
	for i, s := range w.Steps {
		if strings.TrimSpace(s) == "" || len(s) > MaxWorkflowStepBytes {
			return fmt.Errorf("%w: step[%d] empty or oversized", ErrInvalidWorkflow, i)
		}
	}
	return nil
}

func hasForbiddenWorkflowRune(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u0085' || r == '\u2028' || r == '\u2029' || domain.IsInvisibleTextRune(r) {
			return true
		}
	}
	return false
}

// RenderSteps substitutes {{var}} placeholders using vars, failing closed if any referenced variable is
// missing, contains ASCII/Unicode control or line-separator runes, or leaves unresolved {{...}} tokens (Pi P2-3).
func (w Workflow) RenderSteps(vars map[string]string) ([]string, error) {
	if err := w.Validate(); err != nil {
		return nil, err
	}
	out := make([]string, len(w.Steps))
	for i, step := range w.Steps {
		var renderErr error
		rendered := workflowVarRe.ReplaceAllStringFunc(step, func(match string) string {
			sub := workflowVarRe.FindStringSubmatch(match)
			if len(sub) != 2 {
				return match
			}
			val, ok := vars[sub[1]]
			if !ok || strings.TrimSpace(val) == "" {
				renderErr = fmt.Errorf("%w: missing required variable %q", ErrInvalidWorkflow, sub[1])
				return ""
			}
			if hasForbiddenWorkflowRune(val) {
				renderErr = fmt.Errorf("%w: variable %q contains forbidden control/line-separator characters", ErrInvalidWorkflow, sub[1])
				return ""
			}
			return val
		})
		if renderErr != nil {
			return nil, renderErr
		}
		if strings.Contains(rendered, "{{") || strings.Contains(rendered, "}}") {
			return nil, fmt.Errorf("%w: unresolved template placeholder remaining in step[%d]", ErrInvalidWorkflow, i)
		}
		out[i] = rendered
	}
	return out, nil
}

func validateWorkflowList(list []Workflow) error {
	if len(list) > MaxWorkflowsStored {
		return fmt.Errorf("%w: too many workflows (%d > %d)", ErrInvalidWorkflow, len(list), MaxWorkflowsStored)
	}
	seen := make(map[string]struct{}, len(list))
	for _, wf := range list {
		if err := wf.Validate(); err != nil {
			return err
		}
		if _, dup := seen[wf.ID]; dup {
			return fmt.Errorf("%w: duplicate workflow id %q", ErrInvalidWorkflow, wf.ID)
		}
		seen[wf.ID] = struct{}{}
	}
	return nil
}

func rejectSymlinkPath(path string) error {
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: refusing symlink path %q", ErrInvalidWorkflow, path)
		}
	}
	dir := filepath.Dir(path)
	if dfi, err := os.Lstat(dir); err == nil {
		if dfi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: refusing symlink parent directory %q", ErrInvalidWorkflow, dir)
		}
	}
	return nil
}

// SaveWorkflowsAtomic atomically writes workflows.json with 0600 permissions ONLY when origin == OriginUser,
// rejecting symlink targets/parents, cleaning temp files on rename error, and syncing the parent directory (Pi P2-5).
func SaveWorkflowsAtomic(path string, origin MemoryOrigin, list []Workflow) error {
	if origin != OriginUser {
		return fmt.Errorf("%w: origin=%q", ErrWorkflowOriginForbidden, origin)
	}
	if err := validateWorkflowList(list); err != nil {
		return err
	}
	if err := rejectSymlinkPath(path); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := rejectSymlinkPath(path); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".workflows-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanupTmp := func() { _ = os.Remove(tmpName) }

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanupTmp()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		cleanupTmp()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanupTmp()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanupTmp()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanupTmp()
		return err
	}
	if df, err := os.Open(dir); err == nil {
		_ = df.Sync()
		_ = df.Close()
	}
	return nil
}

// LoadWorkflows reads (capped at 1 MiB) and enforces full structural, count, and duplicate-ID validation (Pi P2-4).
func LoadWorkflows(path string) ([]Workflow, error) {
	if err := rejectSymlinkPath(path); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, MaxWorkflowFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxWorkflowFileBytes {
		return nil, fmt.Errorf("%w: workflows file exceeds 1 MiB ceiling", ErrInvalidWorkflow)
	}
	var list []Workflow
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidWorkflow, err)
	}
	if err := validateWorkflowList(list); err != nil {
		return nil, err
	}
	return list, nil
}
