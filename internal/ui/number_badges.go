package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/platform/observe"
)

const (
	// NumberBadgeTTL bounds how long "显示编号" overlays stay active for "点击 N" targeting.
	NumberBadgeTTL = 30 * time.Second
	// MaxNumberBadges caps rendered numbered callout badges to keep screens uncluttered.
	MaxNumberBadges = 24
	// ScrollFollowUpTTL bounds the stateful window for "再滚一点" / "往回一点" follow-ups.
	ScrollFollowUpTTL = 15 * time.Second
	// BarClickDodgeMarginPx expands bar hit-avoidance bounds when clicking directly under the bar.
	BarClickDodgeMarginPx = 16.0
	// BarClickDodgeDuration bounds transient Hide() -> ShowInactive() restoration during clicks.
	BarClickDodgeDuration = 320 * time.Millisecond
)

// NumberedTarget describes one live, visible, interactive AX control mapped to a numbered badge.
type NumberedTarget struct {
	Index  int
	Label  string
	Role   string
	Bounds domain.Rect
	Center domain.Point
}

// NumberBadgeStore is a pure-Go, lock-protected registry of active numbered screen targets.
type NumberBadgeStore struct {
	mu        sync.RWMutex
	active    bool
	gen       uint64
	displayID string
	windowID  string
	pid       int
	expiresAt time.Time
	targets   []NumberedTarget
}

// Set replaces active numbered targets (capped to MaxNumberBadges) with monotonic TTL expiry.
func (s *NumberBadgeStore) Set(displayID string, targets []NumberedTarget, now time.Time) {
	_ = s.SetForWindow(displayID, "", 0, targets, now)
}

// SetForWindow replaces active numbered targets bound to the scanned foreground window identity
// and returns the new monotonic generation used by expiry timers.
func (s *NumberBadgeStore) SetForWindow(displayID, windowID string, pid int, targets []NumberedTarget, now time.Time) uint64 {
	if s == nil {
		return 0
	}
	if now.IsZero() {
		now = time.Now()
	}
	if len(targets) == 0 {
		s.Clear()
		return 0
	}
	limit := len(targets)
	if limit > MaxNumberBadges {
		limit = MaxNumberBadges
	}
	cloned := make([]NumberedTarget, limit)
	for i := 0; i < limit; i++ {
		t := targets[i]
		t.Index = i + 1
		cloned[i] = t
	}
	s.mu.Lock()
	s.gen++
	gen := s.gen
	s.active = true
	s.displayID = strings.TrimSpace(displayID)
	s.windowID = strings.TrimSpace(windowID)
	s.pid = pid
	s.expiresAt = now.Add(NumberBadgeTTL)
	s.targets = cloned
	s.mu.Unlock()
	return gen
}

// Clear removes all active numbered targets immediately.
func (s *NumberBadgeStore) Clear() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.gen++
	s.active = false
	s.displayID = ""
	s.windowID = ""
	s.pid = 0
	s.expiresAt = time.Time{}
	s.targets = nil
	s.mu.Unlock()
}

// ClearIfGen clears active targets only if gen matches the current generation.
func (s *NumberBadgeStore) ClearIfGen(gen uint64) bool {
	if s == nil || gen == 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.active || s.gen != gen {
		return false
	}
	s.gen++
	s.active = false
	s.displayID = ""
	s.windowID = ""
	s.pid = 0
	s.expiresAt = time.Time{}
	s.targets = nil
	return true
}

// Lookup resolves a 1-based badge index if active and unexpired.
// It returns (target, totalShown, found). Expired stores return (zero, 0, false).
func (s *NumberBadgeStore) Lookup(index int, now time.Time) (NumberedTarget, int, bool) {
	target, total, _, _, found := s.LookupWithMeta(index, now)
	return target, total, found
}

// LookupWithMeta resolves a 1-based badge index along with the bound foreground window identity.
// Expired stores clear themselves and return (zero, 0, "", 0, false).
func (s *NumberBadgeStore) LookupWithMeta(index int, now time.Time) (NumberedTarget, int, string, int, bool) {
	if s == nil {
		return NumberedTarget{}, 0, "", 0, false
	}
	if now.IsZero() {
		now = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.active || len(s.targets) == 0 || (!s.expiresAt.IsZero() && now.After(s.expiresAt)) {
		s.gen++
		s.active = false
		s.displayID = ""
		s.windowID = ""
		s.pid = 0
		s.expiresAt = time.Time{}
		s.targets = nil
		return NumberedTarget{}, 0, "", 0, false
	}
	total := len(s.targets)
	winID := s.windowID
	pid := s.pid
	if index < 1 || index > total {
		return NumberedTarget{}, total, winID, pid, false
	}
	return s.targets[index-1], total, winID, pid, true
}

func isInteractiveAXRole(role string) bool {
	r := strings.ToLower(strings.TrimSpace(role))
	switch {
	case r == "", r == "axgroup", r == "axwindow", r == "axscrollarea", r == "axsplitgroup", r == "axtoolbar", r == "axstatictext", r == "aximage", r == "axapplication":
		return false
	}
	for _, kw := range []string{
		"button", "link", "menu", "tab", "check", "radio", "switch", "toggle",
		"textfield", "textarea", "searchfield", "combobox", "popup", "listbox",
		"slider", "stepper", "disclosure", "row", "cell", "outline", "hyperlink",
		"edit", "listitem", "treeitem", "splitbutton", "menuitem",
	} {
		if strings.Contains(r, kw) {
			return true
		}
	}
	return false
}

func sanitizeFastClickLabel(raw string) string {
	var b strings.Builder
	runes := 0
	lastSpace := false
	for _, r := range strings.TrimSpace(raw) {
		if r == '"' || r == '\\' {
			r = '\''
		}
		if r == '\r' || r == '\n' || r == '\t' || unicode.IsControl(r) || unicode.IsSpace(r) {
			if !lastSpace && runes > 0 {
				b.WriteByte(' ')
				runes++
				lastSpace = true
			}
			continue
		}
		b.WriteRune(r)
		runes++
		lastSpace = false
		if runes >= 48 {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

// BuildNumberedTargets filters read-only AX UIElements into up to maxCount deduplicated clickable
// NumberedTargets and matching overlay-local NumberedBadges.
func BuildNumberedTargets(elements []observe.UIElement, winBounds domain.Rect, dispOrigin, overlayInset domain.Point, dispSize domain.Size, maxCount int) ([]NumberedTarget, []NumberedBadge) {
	if maxCount <= 0 || maxCount > MaxNumberBadges {
		maxCount = MaxNumberBadges
	}
	collect := func(requireRole bool) ([]NumberedTarget, []NumberedBadge) {
		targets := make([]NumberedTarget, 0, min(maxCount, len(elements)))
		badges := make([]NumberedBadge, 0, min(maxCount, len(elements)))
		for _, el := range elements {
			if len(targets) >= maxCount {
				break
			}
			if el.Sensitive || !el.Enabled || !el.Bounds.Valid() {
				continue
			}
			if el.Bounds.Width <= 4 || el.Bounds.Height <= 4 {
				continue
			}
			if requireRole {
				if !isInteractiveAXRole(el.Role) {
					continue
				}
			} else {
				if strings.TrimSpace(el.Name) == "" || el.Bounds.Width > 600 || el.Bounds.Height > 240 {
					continue
				}
			}
			cx := el.Bounds.X + el.Bounds.Width/2
			cy := el.Bounds.Y + el.Bounds.Height/2
			if winBounds.Valid() && !winBounds.Contains(domain.Point{X: cx, Y: cy}) {
				continue
			}
			if dispSize.Valid() {
				dispRect := domain.Rect{X: dispOrigin.X, Y: dispOrigin.Y, Width: dispSize.Width, Height: dispSize.Height}
				if !dispRect.Contains(domain.Point{X: cx, Y: cy}) {
					continue
				}
			}
			dup := false
			for _, prev := range targets {
				if math.Hypot(prev.Center.X-cx, prev.Center.Y-cy) < 10.0 {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			idx := len(targets) + 1
			targets = append(targets, NumberedTarget{
				Index:  idx,
				Label:  sanitizeFastClickLabel(el.Name),
				Role:   strings.TrimSpace(el.Role),
				Bounds: el.Bounds,
				Center: domain.Point{X: cx, Y: cy},
			})
			bx := cx - dispOrigin.X - overlayInset.X
			by := cy - dispOrigin.Y - overlayInset.Y
			// Anchor badge on the top-left corner rim so short button labels stay unobstructed.
			if el.Bounds.Width >= 28 && el.Bounds.Height >= 20 {
				bx = max(12.0, el.Bounds.X-dispOrigin.X-overlayInset.X+2)
				by = max(12.0, el.Bounds.Y-dispOrigin.Y-overlayInset.Y+2)
			}
			badges = append(badges, NumberedBadge{
				Number: idx,
				X:      bx,
				Y:      by,
				Color:  "#2563EB",
			})
		}
		return targets, badges
	}

	targets, badges := collect(true)
	if len(targets) == 0 {
		targets, badges = collect(false)
	}
	return targets, badges
}

// FormatFastClickGoal formats a direct [DIVE_FAST_CLICK ...] micro-command goal targeting target.
func FormatFastClickGoal(target NumberedTarget, mode string) string {
	switch mode {
	case "double", "right":
	default:
		mode = "single"
	}
	label := sanitizeFastClickLabel(target.Label)
	return fmt.Sprintf("[DIVE_FAST_CLICK x=%d y=%d mode=%s label=%q]", int(math.Round(target.Center.X)), int(math.Round(target.Center.Y)), mode, label)
}

var chineseDigitLookup = map[string]int{
	"一": 1, "二": 2, "两": 2, "兩": 2, "三": 3, "四": 4, "五": 5,
	"六": 6, "七": 7, "八": 8, "九": 9, "十": 10,
}

func parseBadgeIndexToken(tok string) (int, bool) {
	t := strings.TrimSpace(strings.TrimPrefix(tok, "#"))
	if t == "" {
		return 0, false
	}
	if v, err := strconv.Atoi(t); err == nil && v >= 1 && v <= 999 {
		return v, true
	}
	if v, ok := chineseDigitLookup[t]; ok {
		return v, true
	}
	return 0, false
}

// ParseNumberClickCommand parses exact short spoken/typed commands referencing a numbered badge
// (e.g. "点击 2", "点第 2 个", "双击 2", "右键 2", "click 2", "double click 2", "right click 2").
func ParseNumberClickCommand(raw string) (index int, mode string, ok bool) {
	norm := normalizeLocalCommandInput(raw)
	if norm == "" {
		return 0, "", false
	}

	// Check ordered longest prefixes first so "double click" / "右键点击" win over "click" / "点击".
	prefixes := []struct {
		prefix string
		mode   string
	}{
		{"double click number ", "double"},
		{"double-click number ", "double"},
		{"right click number ", "right"},
		{"right-click number ", "right"},
		{"double click ", "double"},
		{"double-click ", "double"},
		{"right click ", "right"},
		{"right-click ", "right"},
		{"click number ", "single"},
		{"click ", "single"},
		{"press ", "single"},
		{"tap ", "single"},
		{"右键点击第", "right"},
		{"右键点第", "right"},
		{"右键点击", "right"},
		{"右鍵點擊", "right"},
		{"右键点", "right"},
		{"右鍵點", "right"},
		{"右键", "right"},
		{"右鍵", "right"},
		{"双击第", "double"},
		{"雙擊第", "double"},
		{"双击", "double"},
		{"雙擊", "double"},
		{"点击第", "single"},
		{"點擊第", "single"},
		{"点第", "single"},
		{"點第", "single"},
		{"点击", "single"},
		{"點擊", "single"},
		{"点", "single"},
		{"點", "single"},
	}

	for _, p := range prefixes {
		if strings.HasPrefix(norm, p.prefix) {
			rest := strings.TrimSpace(strings.TrimPrefix(norm, p.prefix))
			rest = strings.TrimSuffix(rest, "个")
			rest = strings.TrimSuffix(rest, "個")
			rest = strings.TrimSuffix(rest, "号")
			rest = strings.TrimSuffix(rest, "號")
			rest = strings.TrimSpace(rest)
			if idx, valid := parseBadgeIndexToken(rest); valid {
				return idx, p.mode, true
			}
		}
	}
	return 0, "", false
}

// ScrollDirection identifies a vertical scroll direction for 15s stateful follow-ups.
type ScrollDirection string

const (
	ScrollDirNone ScrollDirection = ""
	ScrollDirDown ScrollDirection = "down"
	ScrollDirUp   ScrollDirection = "up"
)

func oppositeScrollDirection(dir ScrollDirection) ScrollDirection {
	switch dir {
	case ScrollDirDown:
		return ScrollDirUp
	case ScrollDirUp:
		return ScrollDirDown
	default:
		return ScrollDirNone
	}
}

func detectExplicitScrollDirection(norm string) ScrollDirection {
	switch norm {
	case "向下滚动", "往下滚动", "向下滚", "往下滚", "往下滑", "向下滑", "下滑", "向下翻", "往下翻", "向下捲動", "往下捲動", "往下滑動",
		"scroll down", "page down", "go down":
		return ScrollDirDown
	case "向上滚动", "往上滚动", "向上滚", "往上滚", "往上滑", "向上滑", "上滑", "向上翻", "往上翻", "向上捲動", "往上捲動", "往上滑動",
		"scroll up", "page up", "go up":
		return ScrollDirUp
	}
	return ScrollDirNone
}

func isScrollSameFollowUp(norm string) bool {
	switch norm {
	case "再滚一点", "再往下一点", "再往上一点", "继续滚", "再来一点", "再滑一点", "再捲一點", "繼續捲", "再來一點",
		"a little more", "scroll more", "keep scrolling", "bit more":
		return true
	}
	return false
}

func isScrollBackFollowUp(norm string) bool {
	switch norm {
	case "往回一点", "往回滚", "退回来一点", "滑回去一点", "往回捲", "退回來一點",
		"go back a bit", "scroll back", "back a bit", "back a little":
		return true
	}
	return false
}

func isLikelyZHScrollPhrase(raw string) bool {
	for _, r := range raw {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func canonicalScrollPrompt(dir ScrollDirection, zh bool) string {
	if zh {
		if dir == ScrollDirUp {
			return "向上滚动"
		}
		return "向下滚动"
	}
	if dir == ScrollDirUp {
		return "scroll up"
	}
	return "scroll down"
}

// ScrollFollowUpTracker remembers the most recent scroll direction for ScrollFollowUpTTL (15s)
// so follow-up commands like "再滚一点" and "往回一点" resolve deterministically.
type ScrollFollowUpTracker struct {
	mu      sync.RWMutex
	lastDir ScrollDirection
	lastZH  bool
	at      time.Time
}

// RecordFromCommand stores scroll direction when raw matches an explicit scroll command.
func (t *ScrollFollowUpTracker) RecordFromCommand(raw string, now time.Time) {
	if t == nil {
		return
	}
	norm := normalizeLocalCommandInput(raw)
	dir := detectExplicitScrollDirection(norm)
	if dir == ScrollDirNone {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	t.mu.Lock()
	t.lastDir = dir
	t.lastZH = isLikelyZHScrollPhrase(raw)
	t.at = now
	t.mu.Unlock()
}

// ResolveFollowUp checks if raw is a relative scroll follow-up ("再滚一点" / "往回一点").
// Returns (resolvedPrompt, matched, hasDirection).
func (t *ScrollFollowUpTracker) ResolveFollowUp(raw string, now time.Time) (string, bool, bool) {
	if t == nil {
		return "", false, false
	}
	norm := normalizeLocalCommandInput(raw)
	same := isScrollSameFollowUp(norm)
	back := isScrollBackFollowUp(norm)
	if !same && !back {
		return "", false, false
	}
	if now.IsZero() {
		now = time.Now()
	}
	t.mu.RLock()
	dir := t.lastDir
	lastZH := t.lastZH
	at := t.at
	t.mu.RUnlock()
	if dir == ScrollDirNone || at.IsZero() || now.Sub(at) > ScrollFollowUpTTL {
		return "", true, false
	}
	// Preserve explicit downward/upward nuance if the user explicitly phrased "再往下一点" / "再往上一点".
	switch norm {
	case "再往下一点":
		dir = ScrollDirDown
	case "再往上一点":
		dir = ScrollDirUp
	default:
		if back {
			dir = oppositeScrollDirection(dir)
		}
	}
	useZH := lastZH || isLikelyZHScrollPhrase(raw)
	return canonicalScrollPrompt(dir, useZH), true, true
}

// Clear forgets any remembered scroll direction.
func (t *ScrollFollowUpTracker) Clear() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.lastDir = ScrollDirNone
	t.at = time.Time{}
	t.mu.Unlock()
}

// ShouldDodgeBarForPoint reports whether a click/drag target falls within margin pixels of a
// visible floating bar window rectangle (fail-safe false for invalid/empty dimensions).
func ShouldDodgeBarForPoint(targetX, targetY float64, winX, winY, winW, winH int, margin float64) bool {
	if winW <= 0 || winH <= 0 || !isFiniteFloat64(targetX) || !isFiniteFloat64(targetY) {
		return false
	}
	if !isFiniteFloat64(margin) || margin < 0 {
		margin = 0
	}
	left := float64(winX) - margin
	top := float64(winY) - margin
	right := float64(winX+winW) + margin
	bottom := float64(winY+winH) + margin
	return targetX >= left && targetX <= right && targetY >= top && targetY <= bottom
}
