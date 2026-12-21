package ui

import (
	"context"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	defaultFluidSampleInterval = 16 * time.Millisecond // ~60Hz while moving
	defaultFluidIdlePoll       = 90 * time.Millisecond // Low-power wake poll while stationary
	defaultFluidIdleSleepAfter = 180 * time.Millisecond
	defaultFluidTrailDuration  = 175 * time.Millisecond
	fluidStationaryEpsilonPx   = 0.5
	fluidMaxTrailSamples       = 24
)

// SystemCursorSampler samples the host OS pointer state in overlay logical coordinates.
// Returning yield=true signals that the experimental FluidCursor must hide immediately
// (e.g. during AI execution takeover, password fields, or fullscreen exclusive games).
type SystemCursorSampler func() (pos domain.Point, visible bool, shape string, yield bool, ok bool)

// SystemFluidCursorOptions configures SystemFluidCursorController.
type SystemFluidCursorOptions struct {
	Overlay          *OverlayManager
	Sampler          SystemCursorSampler
	DisplayIDFn      func(domain.Point) string
	Preset           string // "skydive" (default), "mist", "obsidian"
	NowFn            func() time.Time
	TickInterval     time.Duration
	IdlePollInterval time.Duration
	IdleSleepAfter   time.Duration
	TrailDuration    time.Duration
}

type fluidTrailSample struct {
	pos domain.Point
	at  time.Time
}

// SystemFluidCursorController drives the optional experimental Option 2B comet follower on top
// of OverlayManager.SetSystemFluidCursor: it samples at 60Hz while moving, keeps a 175ms trail
// buffer, computes instantaneous SpeedPxSec, yields immediately when instructed, and sleeps
// without emitting overlay redraws after 180ms stationary.
type SystemFluidCursorController struct {
	overlay          *OverlayManager
	sampler          SystemCursorSampler
	displayIDFn      func(domain.Point) string
	preset           string
	nowFn            func() time.Time
	tickInterval     time.Duration
	idlePollInterval time.Duration
	idleSleepAfter   time.Duration
	trailDuration    time.Duration

	mu           sync.Mutex
	trail        []fluidTrailSample
	lastPos      domain.Point
	lastShape    string
	hasLast      bool
	lastMoveAt   time.Time
	sleeping     bool
	overlayShown bool
	running      bool
	closed       bool
	cancel       context.CancelFunc
	wg           sync.WaitGroup
}

// NewSystemFluidCursorController constructs a SystemFluidCursorController with safe defaults.
func NewSystemFluidCursorController(opts SystemFluidCursorOptions) *SystemFluidCursorController {
	preset := strings.TrimSpace(opts.Preset)
	if preset == "" {
		preset = "skydive"
	}
	nowFn := opts.NowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	tick := opts.TickInterval
	if tick <= 0 {
		tick = defaultFluidSampleInterval
	}
	idlePoll := opts.IdlePollInterval
	if idlePoll <= 0 {
		idlePoll = defaultFluidIdlePoll
	}
	idleSleep := opts.IdleSleepAfter
	if idleSleep <= 0 {
		idleSleep = defaultFluidIdleSleepAfter
	}
	trailDur := opts.TrailDuration
	if trailDur <= 0 {
		trailDur = defaultFluidTrailDuration
	}
	return &SystemFluidCursorController{
		overlay:          opts.Overlay,
		sampler:          opts.Sampler,
		displayIDFn:      opts.DisplayIDFn,
		preset:           preset,
		nowFn:            nowFn,
		tickInterval:     tick,
		idlePollInterval: idlePoll,
		idleSleepAfter:   idleSleep,
		trailDuration:    trailDur,
	}
}

// SetPreset updates the active visual preset ("skydive", "mist", "obsidian").
func (c *SystemFluidCursorController) SetPreset(preset string) {
	if c == nil {
		return
	}
	p := strings.TrimSpace(preset)
	if p == "" {
		p = "skydive"
	}
	c.mu.Lock()
	c.preset = p
	c.mu.Unlock()
}

// IsSleeping reports whether the controller is currently in low-CPU stationary sleep mode.
func (c *SystemFluidCursorController) IsSleeping() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sleeping
}

// Start begins asynchronous sampling. Calling Start while already running or after Stop is a no-op.
func (c *SystemFluidCursorController) Start() {
	if c == nil || c.overlay == nil || c.sampler == nil {
		return
	}
	c.mu.Lock()
	if c.running || c.closed {
		c.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.running = true
	c.cancel = cancel
	c.wg.Add(1)
	c.mu.Unlock()

	go func() {
		defer c.wg.Done()
		for {
			sleeping := c.StepOnce(c.nowFn())
			delay := c.tickInterval
			if sleeping {
				delay = c.idlePollInterval
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				c.clearOverlay()
				return
			case <-timer.C:
			}
		}
	}()
}

// Stop halts background sampling, prevents future Start calls, clears any active overlay visual,
// and waits for exit.
func (c *SystemFluidCursorController) Stop() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.closed = true
	cancel := c.cancel
	c.cancel = nil
	c.running = false
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	c.wg.Wait()
	c.clearOverlay()
}

func (c *SystemFluidCursorController) clearOverlay() {
	if c == nil {
		return
	}
	c.mu.Lock()
	hadOverlay := c.overlayShown
	c.overlayShown = false
	c.trail = nil
	c.hasLast = false
	c.lastShape = ""
	c.sleeping = false
	c.mu.Unlock()
	if hadOverlay && c.overlay != nil {
		c.overlay.SetSystemFluidCursor("", nil)
	}
}

// StepOnce performs a single synchronous sample & overlay update and returns whether the
// controller is now in stationary idle sleep mode. Safe for deterministic unit tests.
func (c *SystemFluidCursorController) StepOnce(now time.Time) (sleeping bool) {
	if c == nil || c.overlay == nil || c.sampler == nil {
		return true
	}
	pos, visible, shape, yield, ok := c.sampler()
	if !ok || !visible || yield || !pos.Valid() {
		c.clearOverlay()
		return true
	}
	shape = strings.TrimSpace(shape)
	if shape == "" {
		shape = "arrow"
	}

	c.mu.Lock()
	preset := c.preset
	moved := !c.hasLast || math.Hypot(pos.X-c.lastPos.X, pos.Y-c.lastPos.Y) > fluidStationaryEpsilonPx
	shapeChanged := !c.hasLast || shape != c.lastShape
	if moved || shapeChanged {
		c.lastPos = pos
		c.lastShape = shape
		c.hasLast = true
		c.lastMoveAt = now
		c.sleeping = false
		c.trail = append(c.trail, fluidTrailSample{pos: pos, at: now})
		c.pruneTrailLocked(now)
		if len(c.trail) > fluidMaxTrailSamples {
			c.trail = append([]fluidTrailSample(nil), c.trail[len(c.trail)-fluidMaxTrailSamples:]...)
		}
		pts := make([]domain.Point, len(c.trail))
		for i, s := range c.trail {
			pts[i] = s.pos
		}
		speed := computeTrailSpeedPxSec(c.trail)
		c.overlayShown = true
		c.mu.Unlock()

		c.overlay.SetSystemFluidCursor(c.resolveDisplayID(pos), &SystemFluidCursorVisual{
			Position:   pos,
			Trail:      pts,
			SpeedPxSec: speed,
			Shape:      shape,
			Preset:     preset,
		})
		return false
	}

	// Stationary: emit one calm settled frame once IdleSleepAfter elapses, then emit zero frames
	// (0% idle redraw CPU) until the pointer moves or changes shape again.
	if c.sleeping {
		c.mu.Unlock()
		return true
	}
	if !now.Before(c.lastMoveAt.Add(c.idleSleepAfter)) {
		c.sleeping = true
		c.trail = []fluidTrailSample{{pos: pos, at: now}}
		c.overlayShown = true
		c.mu.Unlock()

		c.overlay.SetSystemFluidCursor(c.resolveDisplayID(pos), &SystemFluidCursorVisual{
			Position:   pos,
			Trail:      []domain.Point{pos},
			SpeedPxSec: 0,
			Shape:      shape,
			Preset:     preset,
		})
		return true
	}

	// Within the 180ms settle window: decay the trailing tail smoothly.
	c.pruneTrailLocked(now)
	pts := make([]domain.Point, len(c.trail))
	for i, s := range c.trail {
		pts[i] = s.pos
	}
	speed := computeTrailSpeedPxSec(c.trail)
	c.overlayShown = true
	c.mu.Unlock()

	c.overlay.SetSystemFluidCursor(c.resolveDisplayID(pos), &SystemFluidCursorVisual{
		Position:   pos,
		Trail:      pts,
		SpeedPxSec: speed,
		Shape:      shape,
		Preset:     preset,
	})
	return false
}

func (c *SystemFluidCursorController) pruneTrailLocked(now time.Time) {
	cutoff := now.Add(-c.trailDuration)
	keep := 0
	for keep < len(c.trail) && c.trail[keep].at.Before(cutoff) {
		keep++
	}
	if keep > 0 {
		remaining := len(c.trail) - keep
		copy(c.trail, c.trail[keep:])
		c.trail = c.trail[:remaining]
	}
}

func (c *SystemFluidCursorController) resolveDisplayID(pos domain.Point) string {
	if c.displayIDFn != nil {
		if id := strings.TrimSpace(c.displayIDFn(pos)); id != "" {
			return id
		}
	}
	if ids := c.overlay.BoundDisplayIDs(); len(ids) > 0 {
		return ids[0]
	}
	return ""
}

func computeTrailSpeedPxSec(samples []fluidTrailSample) float64 {
	if len(samples) < 2 {
		return 0
	}
	oldest := samples[0]
	newest := samples[len(samples)-1]
	if len(samples) > 3 {
		oldest = samples[len(samples)-3]
	}
	dt := newest.at.Sub(oldest.at).Seconds()
	if dt <= 0.001 || math.IsNaN(dt) || math.IsInf(dt, 0) {
		return 0
	}
	var dist float64
	start := 0
	if len(samples) > 3 {
		start = len(samples) - 3
	}
	for i := start + 1; i < len(samples); i++ {
		dist += math.Hypot(samples[i].pos.X-samples[i-1].pos.X, samples[i].pos.Y-samples[i-1].pos.Y)
	}
	spd := dist / dt
	if math.IsNaN(spd) || math.IsInf(spd, 0) || spd < 0 {
		return 0
	}
	return spd
}
