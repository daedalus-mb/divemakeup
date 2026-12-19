package observe

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/jpeg"
	"sync"
	"time"
)

const (
	DefaultIdleCadenceFPS  = 2  // 2 FPS when idle (benson dynamic cadence pattern)
	DefaultBurstCadenceFPS = 12 // 12 FPS during action/settle bursts
)

// CachedFrame holds a lazily materialized screen frame inside AdaptiveCaptureCache.
// JPEG bytes are NOT encoded until MaterializeJPEG() is called, guaranteeing 0 encoding CPU when idle.
type CachedFrame struct {
	Seq        uint64
	CapturedAt time.Time
	Dirty      bool
	Image      *image.RGBA
	Digest     string

	jpegOnce sync.Once
	jpegData []byte
	jpegErr  error
}

// MaterializeJPEG lazily encodes the raw RGBA frame to JPEG at the given quality on first demand.
func (f *CachedFrame) MaterializeJPEG(quality int) ([]byte, error) {
	if f == nil || f.Image == nil {
		return nil, nil
	}
	if quality <= 0 || quality > 100 {
		quality = 78
	}
	f.jpegOnce.Do(func() {
		var buf bytes.Buffer
		f.jpegErr = jpeg.Encode(&buf, f.Image, &jpeg.Options{Quality: quality})
		if f.jpegErr == nil {
			f.jpegData = buf.Bytes()
		}
	})
	return f.jpegData, f.jpegErr
}

// AdaptiveCaptureCache maintains a latest-frame ring with dynamic idle/burst cadence (2fps -> 12fps),
// lazy JPEG materialization, and event-driven WaitForScreenSettle notifications.
type AdaptiveCaptureCache struct {
	mu           sync.Mutex
	prevImage    *image.RGBA
	latest       *CachedFrame
	seq          uint64
	prevChangeAt time.Time
	lastChangeAt time.Time
	burstUntil   time.Time
	nowFn        func() time.Time
	notifyCh     chan struct{}
}

// NewAdaptiveCaptureCache constructs an AdaptiveCaptureCache ready for persistent stream producers.
func NewAdaptiveCaptureCache() *AdaptiveCaptureCache {
	return &AdaptiveCaptureCache{
		nowFn:    time.Now,
		notifyCh: make(chan struct{}),
	}
}

// TriggerBurst elevates target capture cadence from 2 FPS to 12 FPS for dur (e.g. right after an action).
func (c *AdaptiveCaptureCache) TriggerBurst(dur time.Duration) {
	if dur <= 0 {
		dur = 1500 * time.Millisecond
	}
	c.mu.Lock()
	until := c.nowFn().Add(dur)
	if until.After(c.burstUntil) {
		c.burstUntil = until
	}
	c.mu.Unlock()
}

// TargetInterval returns the current capture interval (83ms @ 12fps during burst, 500ms @ 2fps idle).
func (c *AdaptiveCaptureCache) TargetInterval() time.Duration {
	c.mu.Lock()
	burst := !c.burstUntil.IsZero() && c.nowFn().Before(c.burstUntil)
	c.mu.Unlock()
	if burst {
		return time.Second / DefaultBurstCadenceFPS
	}
	return time.Second / DefaultIdleCadenceFPS
}

// PushFrame clones and stores a newly captured RGBA frame so caller buffer reuse can never race
// with concurrent MaterializeJPEG encoding, computing a fast sampled digest to detect idle vs dirty.
func (c *AdaptiveCaptureCache) PushFrame(img *image.RGBA) *CachedFrame {
	now := c.nowFn()
	var owned *image.RGBA
	if img != nil {
		b := img.Bounds()
		owned = image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		copy(owned.Pix, img.Pix)
	}
	digest := fastSampledRGBAHash(owned)

	c.mu.Lock()
	c.seq++
	dirty := c.latest == nil || c.latest.Digest != digest
	if dirty && c.latest != nil && IsTemporalCaretFlicker(c.prevImage, c.latest.Image, owned) {
		// Multi-frame temporal A->B->A oscillation confined strictly to a narrow vertical caret
		// region with zero net change outside: do NOT endlessly postpone WaitForScreenSettle (v0.5.3 / Codex P2-15).
		// Note: This applies ONLY to settle timing and NEVER alters VerifyDoneClaim pixel checks.
		dirty = false
		if !c.prevChangeAt.IsZero() {
			c.lastChangeAt = c.prevChangeAt
		}
	} else if dirty {
		if !c.lastChangeAt.IsZero() {
			c.prevChangeAt = c.lastChangeAt
		} else {
			c.prevChangeAt = now
		}
		c.lastChangeAt = now
	}
	frame := &CachedFrame{
		Seq:        c.seq,
		CapturedAt: now,
		Dirty:      dirty,
		Image:      owned,
		Digest:     digest,
	}
	if c.latest != nil {
		c.prevImage = c.latest.Image
	}
	c.latest = frame
	ch := c.notifyCh
	c.notifyCh = make(chan struct{})
	c.mu.Unlock()
	close(ch)
	return frame
}

// Latest returns the most recently stored frame without triggering JPEG encoding.
func (c *AdaptiveCaptureCache) Latest() *CachedFrame {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.latest
}

// WaitForScreenSettle blocks until either no dirty frame has arrived for quietWindow
// (indicating compositor/UI settle), maxWait elapses, or ctx is cancelled (benson event-driven settle).
func (c *AdaptiveCaptureCache) WaitForScreenSettle(ctx context.Context, quietWindow, maxWait time.Duration) (*CachedFrame, bool) {
	if quietWindow <= 0 {
		quietWindow = 180 * time.Millisecond
	}
	if maxWait <= 0 {
		maxWait = 1200 * time.Millisecond
	}
	deadline := c.nowFn().Add(maxWait)
	for {
		c.mu.Lock()
		latest := c.latest
		lastChange := c.lastChangeAt
		ch := c.notifyCh
		now := c.nowFn()
		c.mu.Unlock()

		if latest != nil && !lastChange.IsZero() && now.Sub(lastChange) >= quietWindow {
			return latest, true
		}
		if !now.Before(deadline) {
			return latest, false
		}
		remQuiet := quietWindow
		if !lastChange.IsZero() {
			if r := quietWindow - now.Sub(lastChange); r > 0 && r < remQuiet {
				remQuiet = r
			}
		}
		remMax := deadline.Sub(now)
		waitDur := remQuiet
		if remMax < waitDur {
			waitDur = remMax
		}
		if waitDur <= 0 {
			waitDur = 10 * time.Millisecond
		}
		timer := time.NewTimer(waitDur)
		select {
		case <-ctx.Done():
			timer.Stop()
			return latest, false
		case <-ch:
			timer.Stop()
		case <-timer.C:
		}
	}
}

// ExtractDirtyROIIfSmall crops img to the dirty bounding box (padded by padPx) when the dirty region
// covers strictly less than 30% of total screen area, saving VLM upload tokens (open-skydive pattern).
// Returns (croppedOrFull, cropOriginRect, wasCropped).
func ExtractDirtyROIIfSmall(img *image.RGBA, dirty image.Rectangle, padPx int) (*image.RGBA, image.Rectangle, bool) {
	if img == nil {
		return nil, image.Rectangle{}, false
	}
	full := img.Bounds()
	fullArea := full.Dx() * full.Dy()
	if fullArea <= 0 || dirty.Empty() {
		return img, full, false
	}
	if padPx < 0 {
		padPx = 0
	}
	padded := image.Rect(
		dirty.Min.X-padPx,
		dirty.Min.Y-padPx,
		dirty.Max.X+padPx,
		dirty.Max.Y+padPx,
	).Intersect(full)
	if padded.Empty() {
		return img, full, false
	}
	if float64(padded.Dx()*padded.Dy())/float64(fullArea) >= 0.30 {
		return img, full, false
	}
	out := image.NewRGBA(image.Rect(0, 0, padded.Dx(), padded.Dy()))
	for y := 0; y < padded.Dy(); y++ {
		srcOff := img.PixOffset(padded.Min.X, padded.Min.Y+y)
		dstOff := out.PixOffset(0, y)
		copy(out.Pix[dstOff:dstOff+padded.Dx()*4], img.Pix[srcOff:srcOff+padded.Dx()*4])
	}
	return out, padded, true
}

func fastSampledRGBAHash(img *image.RGBA) string {
	if img == nil || len(img.Pix) == 0 {
		return ""
	}
	h := sha256.New()
	b := img.Bounds()
	stepY := max(b.Dy()/64, 1)
	stepX := max(b.Dx()/64, 1)
	var sample [4]byte
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			off := img.PixOffset(x, y)
			if off+4 <= len(img.Pix) {
				copy(sample[:], img.Pix[off:off+4])
				_, _ = h.Write(sample[:])
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

const (
	caretMaxWidthPx  = 6  // Covers 1px–3px carets at 1x and 2x DPI.
	caretMinHeightPx = 6  // Excludes tiny 1–5px noise specks.
	caretMaxHeightPx = 44 // Covers 10pt–22pt text carets at 1x and 2x DPI without matching tall bars/menus.
)

// IsTemporalCaretFlicker detects a strict 3-frame A -> B -> A oscillation whose changed pixels
// between A and B lie entirely inside a single narrow vertical caret bounding box (<=6px wide,
// 6..44px tall, height >= 2*width) with zero pixel changes anywhere else.
// Used EXCLUSIVELY by AdaptiveCaptureCache settle timing (NEVER by VerifyDoneClaim).
func IsTemporalCaretFlicker(prev2, prev1, cur *image.RGBA) bool {
	if prev2 == nil || prev1 == nil || cur == nil {
		return false
	}
	b2 := prev2.Bounds()
	b1 := prev1.Bounds()
	bc := cur.Bounds()
	w, h := b2.Dx(), b2.Dy()
	if w <= 0 || h <= 0 || b1.Dx() != w || b1.Dy() != h || bc.Dx() != w || bc.Dy() != h {
		return false
	}
	// Exact A -> B -> A return guarantees zero net change anywhere outside the oscillating caret.
	if !bytes.Equal(prev2.Pix, cur.Pix) {
		return false
	}
	if bytes.Equal(prev2.Pix, prev1.Pix) {
		return false
	}
	minX, minY := w, h
	maxX, maxY := -1, -1
	changedPixels := 0
	for y := 0; y < h; y++ {
		row2 := prev2.Pix[y*prev2.Stride : y*prev2.Stride+w*4]
		row1 := prev1.Pix[y*prev1.Stride : y*prev1.Stride+w*4]
		if bytes.Equal(row2, row1) {
			continue
		}
		for x := 0; x < w; x++ {
			off := x * 4
			if row2[off] != row1[off] || row2[off+1] != row1[off+1] || row2[off+2] != row1[off+2] || row2[off+3] != row1[off+3] {
				changedPixels++
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
				// Early fail-out once diff bounding box exceeds narrow vertical caret limits.
				if maxX-minX+1 > caretMaxWidthPx || maxY-minY+1 > caretMaxHeightPx {
					return false
				}
			}
		}
	}
	if maxX < minX || maxY < minY {
		return false
	}
	diffW := maxX - minX + 1
	diffH := maxY - minY + 1
	if diffW > caretMaxWidthPx || diffH < caretMinHeightPx || diffH > caretMaxHeightPx {
		return false
	}
	// Must be strictly vertical AND dense (>=75% solid bar fill) so hollow/icon status pulses
	// or sparse multi-pixel markers are NOT mistaken for a solid text caret (Codex Shard A P2-5).
	boxArea := diffW * diffH
	return diffH >= diffW*2 && changedPixels*4 >= boxArea*3
}
