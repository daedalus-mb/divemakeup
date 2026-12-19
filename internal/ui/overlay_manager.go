package ui

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
)

const targetMoveClearThresholdDIP = 6.0

var (
	// ErrOverlayDisplayNotBound reports an annotation targeted at an unbound display ID.
	ErrOverlayDisplayNotBound = errors.New("overlay manager: display is not bound")

	// ErrStaleGeometryRevision reports an apply or update carrying an outdated display or target revision.
	ErrStaleGeometryRevision = errors.New("overlay manager: stale display or target geometry revision")
)

// Compile-time checks verifying OverlayManager implements both tutor.OverlaySink and tutor.RevisionSource.
var (
	_ tutor.OverlaySink    = (*OverlayManager)(nil)
	_ tutor.RevisionSource = (*OverlayManager)(nil)
)

type displayBinding struct {
	geom  tutor.OverlayGeometry
	store *OverlayStore
}

// OverlayManager coordinates per-display OverlayStore instances and one authoritative monotonic
// display/target geometry revision. All commits and invalidations run atomically under lock order
// (OverlayManager.mu -> OverlayStore.mu), while subscriber notifications ALWAYS run lock-free
// (Codex P1-10, P1-11, P1-12).
type OverlayManager struct {
	mu               sync.RWMutex
	epoch            uint64
	displayRevision  uint64
	targetRevision   uint64
	enableMarker     bool
	sharingActive    bool
	authorizedIDs    map[string]struct{}
	reduceMotion     bool
	revealDetails    bool
	lastAnnouncement string
	bindings         map[string]*displayBinding
	onBatchApplied   func(displayID string, inset domain.Point, cmds []dsl.AnnotationCommand)
}

// SetOnBatchApplied registers an optional visual notification hook invoked lock-free after
// ApplyBatch commits annotations on a display (e.g. LiveBar visual anti-occlusion dodge; v0.5.3).
func (m *OverlayManager) SetOnBatchApplied(fn func(displayID string, inset domain.Point, cmds []dsl.AnnotationCommand)) {
	m.mu.Lock()
	m.onBatchApplied = fn
	m.mu.Unlock()
}

func (m *OverlayManager) isDisplaySharingLocked(displayID string) bool {
	if !m.sharingActive {
		return false
	}
	if len(m.authorizedIDs) == 0 {
		return true
	}
	_, ok := m.authorizedIDs[displayID]
	return ok
}

// NewOverlayManager creates an OverlayManager initialized to initialEpoch (minimum 1).
func NewOverlayManager(initialEpoch uint64, enableMarker bool) *OverlayManager {
	if initialEpoch == 0 {
		initialEpoch = 1
	}
	return &OverlayManager{
		epoch:           initialEpoch,
		displayRevision: 1,
		targetRevision:  1,
		enableMarker:    enableMarker,
		bindings:        make(map[string]*displayBinding),
	}
}

// BindDisplay registers or updates one display's overlay surface and returns its OverlayStore.
// Rejects explicitly stale geometry revisions; whenever geometry changes, advances the unified
// displayRevision across ALL bound displays and atomically clears stale annotations before unlocking.
func (m *OverlayManager) BindDisplay(displayID string, logicalSize domain.Size, overlayInset domain.Point, geometryRevision uint64) (*OverlayStore, error) {
	id := strings.TrimSpace(displayID)
	if id == "" {
		return nil, errors.New("overlay manager: displayID is required")
	}
	if !logicalSize.Valid() || !overlayInset.Valid() {
		return nil, errors.New("overlay manager: invalid display logical size or overlay inset")
	}

	m.mu.Lock()
	if geometryRevision != 0 && geometryRevision < m.displayRevision {
		m.mu.Unlock()
		return nil, ErrStaleGeometryRevision
	}

	var toNotify []*OverlayStore
	var retStore *OverlayStore

	if existing, ok := m.bindings[id]; ok {
		changed := existing.geom.LogicalSize != logicalSize || existing.geom.OverlayInset != overlayInset
		if changed {
			if geometryRevision > m.displayRevision {
				m.displayRevision = geometryRevision
			} else {
				m.displayRevision++
			}
		} else if geometryRevision > m.displayRevision {
			m.displayRevision = geometryRevision
		}
		existing.geom.LogicalSize = logicalSize
		existing.geom.OverlayInset = overlayInset
		for _, b := range m.bindings {
			b.geom.GeometryRevision = m.displayRevision
		}
		if changed {
			toNotify = m.clearAllStoresQuietLocked(m.epoch)
		}
		retStore = existing.store
	} else {
		if geometryRevision > m.displayRevision {
			m.displayRevision = geometryRevision
		} else if len(m.bindings) > 0 {
			// Adding a new display changes topology revision consistently across all displays.
			m.displayRevision++
		}
		store := NewOverlayStore(m.epoch, m.enableMarker)
		if m.reduceMotion {
			store.SetReduceMotion(true)
		}
		if m.isDisplaySharingLocked(id) {
			store.SetSharingActive(true)
		}
		m.bindings[id] = &displayBinding{
			geom: tutor.OverlayGeometry{
				DisplayID:        id,
				LogicalSize:      logicalSize,
				OverlayInset:     overlayInset,
				GeometryRevision: m.displayRevision,
			},
			store: store,
		}
		for _, b := range m.bindings {
			b.geom.GeometryRevision = m.displayRevision
		}
		retStore = store
	}
	m.mu.Unlock()

	for _, st := range toNotify {
		st.notifySubscribers()
	}
	return retStore, nil
}

// UpdateDisplays reconciles the live display list against currently bound overlays.
// Rejects explicitly stale incoming GeometryRevision values. If any display was added, removed,
// resized, or shifted its WorkArea inset, DisplayRevision increments monotonically and all stores
// are cleared atomically BEFORE releasing locks (notifying subscribers outside locks).
func (m *OverlayManager) UpdateDisplays(displays []tutor.OverlayGeometry, newEpoch uint64) uint64 {
	m.mu.Lock()
	incoming := make(map[string]tutor.OverlayGeometry, len(displays))
	maxIncomingRev := uint64(0)
	for _, d := range displays {
		id := strings.TrimSpace(d.DisplayID)
		if id == "" || !d.LogicalSize.Valid() || !d.OverlayInset.Valid() {
			continue
		}
		if d.GeometryRevision != 0 && d.GeometryRevision < m.displayRevision {
			// Reject stale topology update without mutating live revision or stores (Codex P1-12).
			rev := m.displayRevision
			m.mu.Unlock()
			return rev
		}
		if d.GeometryRevision > maxIncomingRev {
			maxIncomingRev = d.GeometryRevision
		}
		d.DisplayID = id
		incoming[id] = d
	}

	epochAdvanced := newEpoch > m.epoch
	if epochAdvanced {
		m.epoch = newEpoch
	}
	curEpoch := m.epoch

	changed := len(incoming) != len(m.bindings)
	if !changed {
		for id, cur := range m.bindings {
			next, ok := incoming[id]
			if !ok || cur.geom.LogicalSize != next.LogicalSize || cur.geom.OverlayInset != next.OverlayInset {
				changed = true
				break
			}
		}
	}

	if changed {
		if maxIncomingRev > m.displayRevision {
			m.displayRevision = maxIncomingRev
		} else {
			m.displayRevision++
		}
	} else if maxIncomingRev > m.displayRevision {
		m.displayRevision = maxIncomingRev
	}
	rev := m.displayRevision

	var toNotify []*OverlayStore
	// Remove vanished displays and clear their stores atomically before unlocking.
	for id, cur := range m.bindings {
		if _, keep := incoming[id]; !keep {
			if cur.store.clearForEpochQuiet(curEpoch) {
				toNotify = append(toNotify, cur.store)
			}
			delete(m.bindings, id)
		}
	}

	// Upsert remaining/new displays with unified authoritative revision.
	for id, next := range incoming {
		next.GeometryRevision = rev
		if existing, ok := m.bindings[id]; ok {
			existing.geom = next
		} else {
			store := NewOverlayStore(curEpoch, m.enableMarker)
			if m.reduceMotion {
				store.SetReduceMotion(true)
			}
			if m.isDisplaySharingLocked(id) {
				store.SetSharingActive(true)
			}
			m.bindings[id] = &displayBinding{
				geom:  next,
				store: store,
			}
		}
	}

	if changed || epochAdvanced {
		toNotify = append(toNotify, m.clearAllStoresQuietLocked(curEpoch)...)
	}
	m.mu.Unlock()

	for _, st := range toNotify {
		st.notifySubscribers()
	}
	return rev
}

// SetTargetRevision advances the active target window revision monotonically and immediately
// clears already-rendered annotations so stale target highlights vanish atomically (Codex P1-11).
func (m *OverlayManager) SetTargetRevision(rev uint64) {
	m.mu.Lock()
	var toNotify []*OverlayStore
	if rev > m.targetRevision {
		m.targetRevision = rev
		toNotify = m.clearAllStoresQuietLocked(m.epoch)
	}
	m.mu.Unlock()

	for _, st := range toNotify {
		st.notifySubscribers()
	}
}

// CurrentRevisions implements tutor.RevisionSource.
func (m *OverlayManager) CurrentRevisions() (displayRev, targetRev uint64) {
	m.mu.RLock()
	displayRev = m.displayRevision
	targetRev = m.targetRevision
	m.mu.RUnlock()
	return displayRev, targetRev
}

// DisplayOverlayGeometry implements tutor.OverlaySink.
func (m *OverlayManager) DisplayOverlayGeometry(displayID string) (tutor.OverlayGeometry, bool) {
	m.mu.RLock()
	b, ok := m.bindings[displayID]
	var geom tutor.OverlayGeometry
	if ok {
		geom = b.geom
	}
	m.mu.RUnlock()
	return geom, ok
}

// ApplyBatch implements tutor.OverlaySink with full transactional atomicity across displays
// and atomic revision fencing under (epoch, expectedDisplayRev, expectedTargetRev) (Codex P1-10, P1-11).
func (m *OverlayManager) ApplyBatch(epoch, expectedDisplayRev, expectedTargetRev uint64, items []tutor.OverlayBatchItem) error {
	if len(items) == 0 {
		return fmt.Errorf("%w: empty overlay batch", ErrInvalidAnnotation)
	}

	// Group & pre-validate all commands per display BEFORE locking OverlayManager.
	perDisplay := make(map[string][]dsl.AnnotationCommand, 2)
	for _, it := range items {
		sanitized, err := validateOverlayCommand(it.Command)
		if err != nil {
			return err
		}
		perDisplay[it.DisplayID] = append(perDisplay[it.DisplayID], sanitized)
	}
	displayIDs := make([]string, 0, len(perDisplay))
	for id := range perDisplay {
		displayIDs = append(displayIDs, id)
	}
	sort.Strings(displayIDs)

	m.mu.Lock()
	if epoch == 0 || epoch != m.epoch {
		m.mu.Unlock()
		return ErrStaleOverlayEpoch
	}
	if expectedDisplayRev == 0 || expectedDisplayRev != m.displayRevision ||
		expectedTargetRev == 0 || expectedTargetRev != m.targetRevision {
		m.mu.Unlock()
		return ErrStaleGeometryRevision
	}

	// Acquire every target OverlayStore lock in canonical sorted order, stage ALL mutations,
	// and commit ONLY if every display succeeds (strict all-or-nothing batch transaction).
	lockedStores := make([]*OverlayStore, 0, len(displayIDs))
	stagedStates := make([]stagedStoreState, 0, len(displayIDs))
	var stageErr error

	for _, id := range displayIDs {
		b, ok := m.bindings[id]
		if !ok {
			stageErr = fmt.Errorf("%w: %q", ErrOverlayDisplayNotBound, id)
			break
		}
		if b.geom.GeometryRevision != expectedDisplayRev {
			stageErr = ErrStaleGeometryRevision
			break
		}
		b.store.mu.Lock()
		lockedStores = append(lockedStores, b.store)

		st, err := b.store.stageBatchLocked(epoch, perDisplay[id])
		if err != nil {
			stageErr = err
			break
		}
		stagedStates = append(stagedStates, st)
	}

	if stageErr != nil {
		for _, st := range lockedStores {
			st.mu.Unlock()
		}
		m.mu.Unlock()
		return stageErr
	}

	type appliedNotice struct {
		displayID string
		inset     domain.Point
		cmds      []dsl.AnnotationCommand
	}
	notices := make([]appliedNotice, 0, len(displayIDs))
	onApplied := m.onBatchApplied
	if onApplied != nil {
		for _, id := range displayIDs {
			if b, ok := m.bindings[id]; ok {
				notices = append(notices, appliedNotice{
					displayID: id,
					inset:     b.geom.OverlayInset,
					cmds:      append([]dsl.AnnotationCommand(nil), perDisplay[id]...),
				})
			}
		}
	}

	for i, st := range lockedStores {
		st.commitStagedLocked(stagedStates[i])
		st.mu.Unlock()
	}
	announcement := FormatAnnounceThenReveal(
		"Guided annotations",
		fmt.Sprintf("%d annotation update(s) ready", len(items)),
		m.revealDetails,
	)
	m.lastAnnouncement = announcement
	for _, st := range lockedStores {
		st.setAnnouncementQuiet(announcement)
	}
	m.mu.Unlock()

	for _, st := range lockedStores {
		st.notifySubscribers()
	}
	if onApplied != nil {
		for _, n := range notices {
			onApplied(n.displayID, n.inset, n.cmds)
		}
	}
	return nil
}

// Apply is a convenience helper applying a single validated annotation using the manager's
// current display and target revisions.
func (m *OverlayManager) Apply(displayID string, epoch uint64, cmd dsl.AnnotationCommand) error {
	dispRev, targetRev := m.CurrentRevisions()
	return m.ApplyBatch(epoch, dispRev, targetRev, []tutor.OverlayBatchItem{
		{DisplayID: displayID, Command: cmd},
	})
}

// ClearAll implements tutor.OverlaySink. Strictly a NO-OP when newEpoch < current epoch so an
// older cleanup call can NEVER wipe newer-epoch annotations (Codex P1-12).
func (m *OverlayManager) ClearAll(newEpoch uint64) {
	m.mu.Lock()
	if newEpoch < m.epoch {
		m.mu.Unlock()
		return
	}
	if newEpoch > m.epoch {
		m.epoch = newEpoch
	}
	toNotify := m.clearAllStoresQuietLocked(m.epoch)
	m.mu.Unlock()

	for _, st := range toNotify {
		st.notifySubscribers()
	}
}

func (m *OverlayManager) clearAllStoresQuietLocked(targetEpoch uint64) []*OverlayStore {
	var notified []*OverlayStore
	m.lastAnnouncement = ""
	for _, b := range m.bindings {
		if b.store.clearForEpochQuiet(targetEpoch) {
			notified = append(notified, b.store)
		}
	}
	return notified
}

// SetRevealDetails controls whether FormatOverlayAnnouncement reveals detail text immediately
// or emits the privacy-safe announce-before-reveal prompt.
func (m *OverlayManager) SetRevealDetails(reveal bool) {
	m.mu.Lock()
	m.revealDetails = reveal
	m.mu.Unlock()
}

// FormatOverlayAnnouncement formats a privacy-safe overlay status announcement via
// FormatAnnounceThenReveal and caches it on overlay manager and bound stores.
func (m *OverlayManager) FormatOverlayAnnouncement(summary string, hasAnnotations bool) string {
	category := "Overlay update"
	if hasAnnotations {
		category = "Guided annotations"
	}
	m.mu.Lock()
	revealed := m.revealDetails
	msg := FormatAnnounceThenReveal(category, summary, revealed)
	m.lastAnnouncement = msg
	stores := make([]*OverlayStore, 0, len(m.bindings))
	for _, b := range m.bindings {
		stores = append(stores, b.store)
	}
	m.mu.Unlock()

	for _, st := range stores {
		st.SetAnnouncement(msg)
	}
	return msg
}

// LastAnnouncement returns the most recently formatted overlay announcement.
func (m *OverlayManager) LastAnnouncement() string {
	m.mu.RLock()
	msg := m.lastAnnouncement
	m.mu.RUnlock()
	return msg
}

// NotifyTargetWindowMoved clears all active annotations, spotlight, badges, ghost cursor, and
// click ripples immediately when the tracked target window shifts origin or size by > 6 DIPs
// (also advancing targetRevision so in-flight pre-move batches fail revision fencing).
func (m *OverlayManager) NotifyTargetWindowMoved(prev, next domain.Rect) bool {
	if !prev.Valid() && !next.Valid() {
		return false
	}
	if prev.Valid() && next.Valid() {
		dx := math.Abs(next.X - prev.X)
		dy := math.Abs(next.Y - prev.Y)
		dw := math.Abs(next.Width - prev.Width)
		dh := math.Abs(next.Height - prev.Height)
		if dx <= targetMoveClearThresholdDIP &&
			dy <= targetMoveClearThresholdDIP &&
			dw <= targetMoveClearThresholdDIP &&
			dh <= targetMoveClearThresholdDIP {
			return false
		}
	}
	m.mu.Lock()
	m.targetRevision++
	toNotify := m.clearAllStoresQuietLocked(m.epoch)
	m.mu.Unlock()

	for _, st := range toNotify {
		st.notifySubscribers()
	}
	return true
}

// NotifySessionStopped clears all active overlay marks and visual effects when a session stops
// and advances targetRevision so in-flight stale batches from the stopped session fail fencing.
func (m *OverlayManager) NotifySessionStopped() {
	m.mu.Lock()
	m.targetRevision++
	toNotify := m.clearAllStoresQuietLocked(m.epoch)
	m.mu.Unlock()

	for _, st := range toNotify {
		st.notifySubscribers()
	}
}

// NotifyNewTurnStarted clears the previous turn's annotations and visual effects atomically
// and advances targetRevision so in-flight stale batches from the previous turn fail fencing.
func (m *OverlayManager) NotifyNewTurnStarted() {
	m.mu.Lock()
	m.targetRevision++
	toNotify := m.clearAllStoresQuietLocked(m.epoch)
	m.mu.Unlock()

	for _, st := range toNotify {
		st.notifySubscribers()
	}
}

// SetSharingActive toggles the active live screen sharing state across all bound display
// overlays (and any displays bound subsequently), driving on-demand overlay Show/Hide.
func (m *OverlayManager) SetSharingActive(active bool) {
	m.SetSharingActiveDisplays(active, nil)
}

// SetSharingActiveDisplays toggles active live screen sharing borders strictly on authorizedIDs
// when active==true and len(authorizedIDs)>0 so unauthorized secondary monitors never light up
// a misleading sharing border (Audit P1-8). When active==false, all displays are cleared.
func (m *OverlayManager) SetSharingActiveDisplays(active bool, authorizedIDs []string) {
	var authSet map[string]struct{}
	if active && len(authorizedIDs) > 0 {
		authSet = make(map[string]struct{}, len(authorizedIDs))
		for _, id := range authorizedIDs {
			authSet[id] = struct{}{}
		}
	}
	type pair struct {
		store  *OverlayStore
		active bool
	}
	m.mu.Lock()
	m.sharingActive = active
	m.authorizedIDs = authSet
	pairs := make([]pair, 0, len(m.bindings))
	for id, b := range m.bindings {
		pairs = append(pairs, pair{store: b.store, active: m.isDisplaySharingLocked(id)})
	}
	m.mu.Unlock()
	for _, p := range pairs {
		p.store.SetSharingActive(p.active)
	}
}

// SetReduceMotion propagates the user's Settings ReduceMotion preference to all bound and future overlays (Audit P1-3).
func (m *OverlayManager) SetReduceMotion(reduce bool) {
	m.mu.Lock()
	m.reduceMotion = reduce
	stores := make([]*OverlayStore, 0, len(m.bindings))
	for _, b := range m.bindings {
		stores = append(stores, b.store)
	}
	m.mu.Unlock()
	for _, st := range stores {
		st.SetReduceMotion(reduce)
	}
}

// StoreFor returns the bound OverlayStore for displayID if present.
func (m *OverlayManager) StoreFor(displayID string) (*OverlayStore, bool) {
	m.mu.RLock()
	b, ok := m.bindings[displayID]
	var st *OverlayStore
	if ok {
		st = b.store
	}
	m.mu.RUnlock()
	return st, ok
}

// SnapshotDisplay returns the current epoch and deep-cloned annotations for displayID.
func (m *OverlayManager) SnapshotDisplay(displayID string) (uint64, []dsl.AnnotationCommand, bool) {
	st, ok := m.StoreFor(displayID)
	if !ok {
		return 0, nil, false
	}
	ep, items, _ := st.Snapshot()
	return ep, items, true
}
