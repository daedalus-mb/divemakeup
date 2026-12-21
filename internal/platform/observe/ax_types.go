package observe

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/privacy"
)

const (
	// MaxAXParentTitleRunes caps sanitized AX container/parent titles (Codex P1-8).
	MaxAXParentTitleRunes = 64
	// MaxAXNameRunes preserves full AX control names for exact grounding while bounding length (Pi Shard 2 P2-8).
	MaxAXNameRunes = 256
	// axTopPriorityBudget balances browser chrome controls and AXWebArea interactive elements within Top-40.
	axTopPriorityBudget = 40
)

var (
	// ErrAccessibilityNotGranted indicates OS Accessibility permission has not been granted yet (ADR-0005).
	ErrAccessibilityNotGranted = errors.New("observe: accessibility permission not granted")
	// ErrAXQueryTimeout indicates a target application failed to respond within the bounded AX timeout.
	ErrAXQueryTimeout = errors.New("observe: accessibility query timed out (target app unresponsive)")
	// ErrAXUnsupported indicates read-only accessibility snapshots are unavailable on this host OS.
	ErrAXUnsupported = errors.New("observe: accessibility snapshots unsupported on this OS")
)

// UIElement is a strictly read-only accessibility/UIA node snapshot.
// Password/secure fields are excluded and text values inside input fields are NEVER captured.
type UIElement struct {
	ID          string      `json:"id"`
	Role        string      `json:"role"`
	Name        string      `json:"name"`
	ParentTitle string      `json:"parent_title,omitempty"`
	Bounds      domain.Rect `json:"bounds"`
	Enabled     bool        `json:"enabled"`
	Focused     bool        `json:"focused"`
	Sensitive   bool        `json:"sensitive"`
}

// SanitizeAXLabel strips control characters, runs secret redaction BEFORE truncation, and caps
// parent container titles to MaxAXParentTitleRunes UTF-8 runes (Codex P1-8).
func SanitizeAXLabel(raw string) string {
	return SanitizeAXLabelWithLimit(raw, MaxAXParentTitleRunes)
}

// SanitizeAXLabelWithLimit redacts secrets BEFORE truncating to maxRunes UTF-8 runes (Pi Shard 2 P2-8).
func SanitizeAXLabelWithLimit(raw string, maxRunes int) string {
	if maxRunes <= 0 {
		maxRunes = MaxAXParentTitleRunes
	}
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if r == '\r' || r == '\n' || r == '\t' {
			b.WriteByte(' ')
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	clean := strings.Join(strings.Fields(b.String()), " ")
	if clean == "" {
		return ""
	}
	redacted := privacy.RedactBeforeTruncate(clean, maxRunes*4)
	runes := []rune(redacted)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes])
	}
	return redacted
}

// IsSensitiveAXContext reports whether an AX role or window/container title matches Dive Makeup's
// default fail-closed sensitive privacy policy so ancestor sensitivity propagates downward (Codex P1-8).
func IsSensitiveAXContext(role, title string) bool {
	return IsSensitiveAXContextWithPolicy(privacy.DefaultPolicy(), "", role, title)
}

// IsSensitiveAXContextWithPolicy evaluates AX role, AppID, and title against an explicit privacy.Policy (Pi Shard 2 P2-8).
func IsSensitiveAXContextWithPolicy(pol privacy.Policy, appID, role, title string) bool {
	lowerRole := strings.ToLower(strings.TrimSpace(role))
	if lowerRole == "axsecuretextfield" || strings.Contains(lowerRole, "password") || strings.Contains(lowerRole, "secure") {
		return true
	}
	if strings.TrimSpace(title) != "" || strings.TrimSpace(appID) != "" {
		if pol.ClassifyWindow(domain.WindowIdentity{AppID: appID, Title: title}).Matched {
			return true
		}
	}
	return false
}

// AXSnapshot bundles the bounded read-only UIElement list for one foreground application PID.
type AXSnapshot struct {
	PID        int
	CapturedAt time.Time
	Elements   []UIElement
	Truncated  bool
}

// BoundedAXRunner executes synchronous cross-process AX/UIA queries inside a strictly bounded
// discard-on-timeout semaphore so a hung third-party app NEVER freezes M1 voice/UI (Pi P1-7 / ADR-0005).
type BoundedAXRunner struct {
	sem     chan struct{}
	timeout time.Duration
	mu      sync.Mutex
	dropped int
}

// NewBoundedAXRunner creates a non-blocking AX query runner capped at maxConcurrent in-flight queries.
func NewBoundedAXRunner(maxConcurrent int, defaultTimeout time.Duration) *BoundedAXRunner {
	if maxConcurrent <= 0 {
		maxConcurrent = 2
	}
	if defaultTimeout <= 0 {
		defaultTimeout = 400 * time.Millisecond
	}
	return &BoundedAXRunner{
		sem:     make(chan struct{}, maxConcurrent),
		timeout: defaultTimeout,
	}
}

// Run invokes fn inside a bounded goroutine; if ctx or timeout fires first, Run immediately returns
// ErrAXQueryTimeout without waiting for a hung OS IPC thread to unwind.
func (r *BoundedAXRunner) Run(ctx context.Context, fn func() (AXSnapshot, error)) (AXSnapshot, error) {
	select {
	case r.sem <- struct{}{}:
	default:
		r.mu.Lock()
		r.dropped++
		r.mu.Unlock()
		return AXSnapshot{}, ErrAXQueryTimeout
	}

	type res struct {
		snap AXSnapshot
		err  error
	}
	ch := make(chan res, 1)
	go func() {
		defer func() { <-r.sem }()
		s, err := fn()
		ch <- res{snap: s, err: err}
	}()

	timer := time.NewTimer(r.timeout)
	defer timer.Stop()
	select {
	case out := <-ch:
		return out.snap, out.err
	case <-timer.C:
		r.mu.Lock()
		r.dropped++
		r.mu.Unlock()
		return AXSnapshot{}, ErrAXQueryTimeout
	case <-ctx.Done():
		r.mu.Lock()
		r.dropped++
		r.mu.Unlock()
		return AXSnapshot{}, ctx.Err()
	}
}

// DroppedCount returns the number of timed-out/saturated AX queries discarded fail-safe.
func (r *BoundedAXRunner) DroppedCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.dropped
}

func isWebAreaAXRole(role string) bool {
	return strings.EqualFold(strings.TrimSpace(role), "AXWebArea")
}

func isDeepAXContainerRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "axscrollarea", "axwebarea", "axgroup":
		return true
	default:
		return false
	}
}

func isInteractiveAXRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "axtextfield", "axsearchfield", "axtextarea", "axbutton", "axlink",
		"axcheckbox", "axradiobutton", "axpopupbutton", "axcombobox":
		return true
	default:
		return false
	}
}

func axBoundsVisibleInWindow(elem, root domain.Rect, rootValid bool) bool {
	if !elem.Valid() {
		return false
	}
	if !rootValid {
		return true
	}
	return elem.X < root.X+root.Width &&
		root.X < elem.X+elem.Width &&
		elem.Y < root.Y+root.Height &&
		root.Y < elem.Y+elem.Height
}

// mergePrioritizedAXElements orders sensitive elements first, then balances visible in-bounds
// AXWebArea interactive elements alongside browser chrome controls so both appear within Top-40,
// and fills remaining capacity up to maxElements with lower-priority elements.
func mergePrioritizedAXElements(
	pid, maxElements int,
	sensitive, webInteractive, chromeInteractive, others []UIElement,
) (merged []UIElement, truncated bool) {
	if maxElements <= 0 {
		return nil, len(sensitive)+len(webInteractive)+len(chromeInteractive)+len(others) > 0
	}
	total := len(sensitive) + len(webInteractive) + len(chromeInteractive) + len(others)
	capLen := min(total, maxElements)
	out := make([]UIElement, 0, capLen)
	appendItem := func(el UIElement) bool {
		if len(out) >= maxElements {
			return false
		}
		el.ID = fmt.Sprintf("ax-%d-%d", pid, len(out)+1)
		out = append(out, el)
		return true
	}

	for _, el := range sensitive {
		if !appendItem(el) {
			return out, true
		}
	}

	// Reserve balanced slots inside Top-40 when both webpage and chrome interactive controls exist.
	webIdx, chromeIdx := 0, 0
	if len(webInteractive) > 0 && len(chromeInteractive) > 0 {
		remTop := max(axTopPriorityBudget-len(out), 0)
		chromeQuota := min(len(chromeInteractive), remTop/2)
		webQuota := min(len(webInteractive), remTop-chromeQuota)
		if rem := remTop - (chromeQuota + webQuota); rem > 0 {
			addChrome := min(len(chromeInteractive)-chromeQuota, rem)
			chromeQuota += addChrome
			rem -= addChrome
			webQuota += min(len(webInteractive)-webQuota, rem)
		}
		for webIdx < webQuota {
			if !appendItem(webInteractive[webIdx]) {
				return out, true
			}
			webIdx++
		}
		for chromeIdx < chromeQuota {
			if !appendItem(chromeInteractive[chromeIdx]) {
				return out, true
			}
			chromeIdx++
		}
	}

	for ; webIdx < len(webInteractive); webIdx++ {
		if !appendItem(webInteractive[webIdx]) {
			return out, true
		}
	}
	for ; chromeIdx < len(chromeInteractive); chromeIdx++ {
		if !appendItem(chromeInteractive[chromeIdx]) {
			return out, true
		}
	}
	for _, el := range others {
		if !appendItem(el) {
			return out, true
		}
	}
	return out, len(out) < total
}
