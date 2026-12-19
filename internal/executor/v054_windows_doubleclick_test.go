//go:build windows

package executor

import (
	"testing"
	"unsafe"
)

func TestV054WindowsDoubleClickExplicitMonotonicTimestamps(t *testing.T) {
	ts := winDoubleClickTimestamps(1000)
	if ts[0] != 1000 || ts[1] != 1010 || ts[2] != 1060 || ts[3] != 1070 {
		t.Fatalf("unexpected double-click timestamps: %v", ts)
	}
	if ts[2]-ts[0] >= 500 || ts[3] <= ts[2] || ts[1] <= ts[0] {
		t.Fatalf("double-click timestamps must be strictly monotonic and well within 500ms: %v", ts)
	}

	in := makeMouseInputTimed(0, 0, 0, mouseEventfLeftDown, ts[2], 0x1234)
	mi := (*winMouseInput)(unsafe.Pointer(&in.Union[0]))
	if mi.Time != ts[2] {
		t.Fatalf("winMouseInput.Time = %d, want %d", mi.Time, ts[2])
	}
}
