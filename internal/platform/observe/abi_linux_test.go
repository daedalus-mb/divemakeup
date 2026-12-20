//go:build linux

package observe

import (
	"testing"
	"unsafe"
)

func TestLinuxX11AndPipeWireABILayouts(t *testing.T) {
	// X11 LP64 layouts verified against /usr/include/X11 headers.
	if got := unsafe.Sizeof(xImageRaw{}); got != 136 {
		t.Fatalf("xImageRaw size=%d want 136", got)
	}
	if got := unsafe.Offsetof(xImageRaw{}.Data); got != 16 {
		t.Fatalf("xImageRaw.Data offset=%d want 16", got)
	}
	if got := unsafe.Offsetof(xImageRaw{}.BytesPerLine); got != 44 {
		t.Fatalf("xImageRaw.BytesPerLine offset=%d want 44", got)
	}
	if got := unsafe.Offsetof(xImageRaw{}.BitsPerPixel); got != 48 {
		t.Fatalf("xImageRaw.BitsPerPixel offset=%d want 48", got)
	}
	if got := unsafe.Offsetof(xImageRaw{}.RedMask); got != 56 {
		t.Fatalf("xImageRaw.RedMask offset=%d want 56", got)
	}
	if got := unsafe.Offsetof(xImageRaw{}.GreenMask); got != 64 {
		t.Fatalf("xImageRaw.GreenMask offset=%d want 64", got)
	}
	if got := unsafe.Offsetof(xImageRaw{}.BlueMask); got != 72 {
		t.Fatalf("xImageRaw.BlueMask offset=%d want 72", got)
	}
	if got := unsafe.Offsetof(xImageRaw{}.DestroyImage); got != 96 {
		t.Fatalf("xImageRaw.DestroyImage offset=%d want 96", got)
	}

	if got := unsafe.Sizeof(xWindowAttributesRaw{}); got != 136 {
		t.Fatalf("xWindowAttributesRaw size=%d want 136", got)
	}
	if got := unsafe.Offsetof(xWindowAttributesRaw{}.MapState); got != 92 {
		t.Fatalf("xWindowAttributesRaw.MapState offset=%d want 92", got)
	}

	if got := unsafe.Sizeof(xrrMonitorInfoRaw{}); got != 56 {
		t.Fatalf("xrrMonitorInfoRaw size=%d want 56", got)
	}
	if got := unsafe.Offsetof(xrrMonitorInfoRaw{}.Primary); got != 8 {
		t.Fatalf("xrrMonitorInfoRaw.Primary offset=%d want 8", got)
	}
	if got := unsafe.Offsetof(xrrMonitorInfoRaw{}.X); got != 20 {
		t.Fatalf("xrrMonitorInfoRaw.X offset=%d want 20", got)
	}
	if got := unsafe.Offsetof(xrrMonitorInfoRaw{}.Width); got != 28 {
		t.Fatalf("xrrMonitorInfoRaw.Width offset=%d want 28", got)
	}
	if got := unsafe.Offsetof(xrrMonitorInfoRaw{}.Outputs); got != 48 {
		t.Fatalf("xrrMonitorInfoRaw.Outputs offset=%d want 48", got)
	}

	// PipeWire 0.3 / SPA 0.2 LP64 layouts verified against libpipewire-0.3 headers.
	if got := unsafe.Sizeof(spaHookRaw{}); got != 48 {
		t.Fatalf("spaHookRaw size=%d want 48", got)
	}
	if got := unsafe.Sizeof(pwStreamEventsRaw{}); got != 96 {
		t.Fatalf("pwStreamEventsRaw size=%d want 96", got)
	}
	if got := unsafe.Offsetof(pwStreamEventsRaw{}.StateChanged); got != 16 {
		t.Fatalf("pwStreamEventsRaw.StateChanged offset=%d want 16", got)
	}
	if got := unsafe.Offsetof(pwStreamEventsRaw{}.ParamChanged); got != 40 {
		t.Fatalf("pwStreamEventsRaw.ParamChanged offset=%d want 40", got)
	}
	if got := unsafe.Offsetof(pwStreamEventsRaw{}.Process); got != 64 {
		t.Fatalf("pwStreamEventsRaw.Process offset=%d want 64", got)
	}
	if got := unsafe.Sizeof(pwBufferRaw{}); got != 40 {
		t.Fatalf("pwBufferRaw size=%d want 40", got)
	}
	if got := unsafe.Sizeof(spaBufferRaw{}); got != 24 {
		t.Fatalf("spaBufferRaw size=%d want 24", got)
	}
	if got := unsafe.Offsetof(spaBufferRaw{}.Datas); got != 16 {
		t.Fatalf("spaBufferRaw.Datas offset=%d want 16", got)
	}
	if got := unsafe.Sizeof(spaDataRaw{}); got != 40 {
		t.Fatalf("spaDataRaw size=%d want 40", got)
	}
	if got := unsafe.Offsetof(spaDataRaw{}.FD); got != 8 {
		t.Fatalf("spaDataRaw.FD offset=%d want 8", got)
	}
	if got := unsafe.Offsetof(spaDataRaw{}.Data); got != 24 {
		t.Fatalf("spaDataRaw.Data offset=%d want 24", got)
	}
	if got := unsafe.Offsetof(spaDataRaw{}.Chunk); got != 32 {
		t.Fatalf("spaDataRaw.Chunk offset=%d want 32", got)
	}
	if got := unsafe.Sizeof(spaChunkRaw{}); got != 16 {
		t.Fatalf("spaChunkRaw size=%d want 16", got)
	}
}
