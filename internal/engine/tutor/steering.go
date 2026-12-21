package tutor

import (
	"image"
	"strings"
	"sync"
	"time"
)

const (
	defaultMaxSteeringQueue = 16
	// DefaultReplanDeltaThreshold triggers replan_check whenever >2% of the screen changes unexpectedly.
	DefaultReplanDeltaThreshold = 0.02
)

// SteeringNote represents a live mid-run user correction injected without restarting the session.
type SteeringNote struct {
	Epoch             uint64
	Text              string
	RawText           string
	HasRevisionCue    bool
	PreserveCompleted bool
	CreatedAt         time.Time
}

// LiveSteeringQueue holds epoch-fenced live steering corrections injected mid-run.
// Stale notes from superseded epochs are automatically discarded fail-safe.
type LiveSteeringQueue struct {
	mu    sync.Mutex
	limit int
	items []SteeringNote
}

// NewLiveSteeringQueue creates a bounded epoch-fenced live steering queue.
func NewLiveSteeringQueue(limit int) *LiveSteeringQueue {
	if limit <= 0 {
		limit = defaultMaxSteeringQueue
	}
	return &LiveSteeringQueue{limit: limit}
}

// Push enqueues a non-empty user correction bound to activeEpoch.
func (q *LiveSteeringQueue) Push(activeEpoch uint64, text string) bool {
	return q.PushNote(SteeringNote{
		Epoch: activeEpoch,
		Text:  text,
	})
}

// PushNote enqueues a structured steering note bound to note.Epoch without mutating RawText.
func (q *LiveSteeringQueue) PushNote(note SteeringNote) bool {
	clean := strings.TrimSpace(note.Text)
	if clean == "" || note.Epoch == 0 {
		return false
	}
	note.Text = clean
	if note.CreatedAt.IsZero() {
		note.CreatedAt = time.Now()
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) >= q.limit {
		copy(q.items, q.items[1:])
		q.items[len(q.items)-1] = note
		return true
	}
	q.items = append(q.items, note)
	return true
}

// DrainForEpoch returns all queued steering notes matching activeEpoch and drops stale-epoch notes.
func (q *LiveSteeringQueue) DrainForEpoch(activeEpoch uint64) []SteeringNote {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		return nil
	}
	var out []SteeringNote
	for _, n := range q.items {
		if n.Epoch == activeEpoch {
			out = append(out, n)
		}
	}
	q.items = q.items[:0]
	return out
}

// ShouldTriggerReplanCheck compares baseline and current frames, returning true when changed pixel
// ratio exceeds threshold (default >2%) so the agent triggers concurrent replan_check / early_done.
func ShouldTriggerReplanCheck(baseline, current *image.RGBA, threshold float64) (replan bool, deltaRatio float64) {
	if baseline == nil || current == nil || baseline.Bounds() != current.Bounds() {
		return true, 1.0
	}
	if threshold <= 0 {
		threshold = DefaultReplanDeltaThreshold
	}
	ratio := localROIDeltaRatio(baseline, current, baseline.Bounds())
	return ratio > threshold, ratio
}
