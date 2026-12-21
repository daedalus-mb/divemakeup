package executor

import (
	"errors"
	"sync"
)

var (
	// ErrRoundtripUnconfirmed indicates compositor roundtrip failed so held keys remain tracked fail-closed.
	ErrRoundtripUnconfirmed = errors.New("executor: wayland compositor roundtrip unconfirmed; keys kept in release ledger")
	// ErrNilReleaseHandler fails closed when caller passes a nil OS release/unload callback (Pi P1-4).
	ErrNilReleaseHandler = errors.New("executor: nil release/unload handler rejected fail-closed")
)

// LinuxKeyReleaseTracker enforces Wayland/wlroots/libei release-confirmed roundtrip semantics with
// per-key monotonic generations so concurrent MarkPressed calls can never lose key ownership (Pi P1-4/P1-5).
type LinuxKeyReleaseTracker struct {
	mu         sync.Mutex
	genSeq     uint64
	heldKeys   map[string]uint64
	aecModules []string
}

// NewLinuxKeyReleaseTracker constructs a fail-closed Linux Wayland release tracker.
func NewLinuxKeyReleaseTracker() *LinuxKeyReleaseTracker {
	return &LinuxKeyReleaseTracker{
		heldKeys: make(map[string]uint64),
	}
}

// MarkPressed records a key held by Dive Makeup with a fresh monotonic press generation.
func (t *LinuxKeyReleaseTracker) MarkPressed(key string) {
	if key == "" {
		return
	}
	t.mu.Lock()
	t.genSeq++
	t.heldKeys[key] = t.genSeq
	t.mu.Unlock()
}

// ReleaseAllWithRoundtrip sends release events via non-nil releaseFn and clears ONLY keys whose
// press generation did not advance during release/roundtrip (preventing lost ownership; Pi P1-4/P1-5).
func (t *LinuxKeyReleaseTracker) ReleaseAllWithRoundtrip(releaseFn func(key string) error, roundtripFn func() error) error {
	t.mu.Lock()
	snap := make(map[string]uint64, len(t.heldKeys))
	for k, g := range t.heldKeys {
		snap[k] = g
	}
	t.mu.Unlock()

	if len(snap) == 0 {
		return nil
	}
	if releaseFn == nil {
		return ErrNilReleaseHandler
	}
	if roundtripFn == nil {
		return ErrRoundtripUnconfirmed
	}
	var firstErr error
	released := make(map[string]uint64, len(snap))
	for k, g := range snap {
		if err := releaseFn(k); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		released[k] = g
	}
	if err := roundtripFn(); err != nil {
		return errors.Join(firstErr, ErrRoundtripUnconfirmed, err)
	}
	t.mu.Lock()
	for k, g := range released {
		// Delete ONLY if the key was not pressed again concurrently while releasing!
		if curGen, exists := t.heldKeys[k]; exists && curGen == g {
			delete(t.heldKeys, k)
		}
	}
	t.mu.Unlock()
	return firstErr
}

// ReleaseOneWithRoundtrip releases a single key via non-nil releaseFn and clears it ONLY if the
// roundtrip succeeds and its press generation did not advance concurrently.
func (t *LinuxKeyReleaseTracker) ReleaseOneWithRoundtrip(key string, releaseFn func(key string) error, roundtripFn func() error) error {
	if releaseFn == nil {
		return ErrNilReleaseHandler
	}
	if roundtripFn == nil {
		return ErrRoundtripUnconfirmed
	}
	t.mu.Lock()
	gen, tracked := t.heldKeys[key]
	t.mu.Unlock()

	if err := releaseFn(key); err != nil {
		return err
	}
	if err := roundtripFn(); err != nil {
		return errors.Join(ErrRoundtripUnconfirmed, err)
	}
	if tracked {
		t.mu.Lock()
		if curGen, exists := t.heldKeys[key]; exists && curGen == gen {
			delete(t.heldKeys, key)
		}
		t.mu.Unlock()
	}
	return nil
}

// HeldCount returns how many keys still await compositor-confirmed release.
func (t *LinuxKeyReleaseTracker) HeldCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.heldKeys)
}

// RegisterTransientAECModule records a transient PulseAudio/PipeWire WebRTC AEC loopback module ID
// without overwriting previously tracked modules (Pi P2-4).
func (t *LinuxKeyReleaseTracker) RegisterTransientAECModule(moduleID string) {
	if moduleID == "" {
		return
	}
	t.mu.Lock()
	for _, id := range t.aecModules {
		if id == moduleID {
			t.mu.Unlock()
			return
		}
	}
	t.aecModules = append(t.aecModules, moduleID)
	t.mu.Unlock()
}

// CleanupTransientAEC unloads all tracked transient AEC modules fail-closed (requires non-nil unloadFn).
func (t *LinuxKeyReleaseTracker) CleanupTransientAEC(unloadFn func(moduleID string) error) error {
	t.mu.Lock()
	ids := append([]string(nil), t.aecModules...)
	t.mu.Unlock()
	if len(ids) == 0 {
		return nil
	}
	if unloadFn == nil {
		return ErrNilReleaseHandler
	}
	var firstErr error
	succeeded := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if err := unloadFn(id); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		succeeded[id] = struct{}{}
	}
	t.mu.Lock()
	kept := t.aecModules[:0]
	for _, id := range t.aecModules {
		if _, ok := succeeded[id]; !ok {
			kept = append(kept, id)
		}
	}
	clear(t.aecModules[len(kept):])
	t.aecModules = kept
	t.mu.Unlock()
	return firstErr
}
