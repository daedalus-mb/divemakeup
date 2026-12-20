package observe

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func TestSPAPodBuildersAndParser(t *testing.T) {
	enumPod := BuildVideoEnumFormatPod(1920, 1080, 30)
	if len(enumPod)%8 != 0 {
		t.Fatalf("EnumFormat pod length %d not 8-byte aligned", len(enumPod))
	}
	format, w, h, err := ParseVideoFormatPod(enumPod)
	if err != nil {
		t.Fatalf("ParseVideoFormatPod failed: %v", err)
	}
	if format != spaVideoFormatBGRx || w != 1920 || h != 1080 {
		t.Fatalf("unexpected parsed format=%d size=%dx%d", format, w, h)
	}

	// Golden byte-for-byte check against PipeWire's C spa_pod_builder output for 1280x720 BGRx.
	wantBuffersHex := "" +
		"a80000000f0000000400040005000000" +
		"01000000000000001c00000013000000" +
		"01000000000000000400000004000000" +
		"02000000010000000400000000000000" +
		"02000000000000000400000004000000" +
		"01000000000000000300000000000000" +
		"04000000040000000040380000000000" +
		"04000000000000000400000004000000" +
		"00140000000000000600000000000000" +
		"14000000130000000400000000000000" +
		"04000000040000000600000000000000"
	wantBuffers, err := hex.DecodeString(wantBuffersHex)
	if err != nil {
		t.Fatalf("decode golden hex: %v", err)
	}
	gotBuffers, err := BuildSHMBuffersPod(1280, 720, spaVideoFormatBGRx)
	if err != nil {
		t.Fatalf("BuildSHMBuffersPod failed: %v", err)
	}
	if !bytes.Equal(gotBuffers, wantBuffers) {
		t.Fatalf("ParamBuffers pod mismatch:\ngot:  %x\nwant: %x", gotBuffers, wantBuffers)
	}

	if _, _, _, err := ParseVideoFormatPod(enumPod[:12]); err == nil {
		t.Fatalf("expected truncated pod to fail")
	}
	if _, err := BuildSHMBuffersPod(0, 720, spaVideoFormatBGRx); err == nil {
		t.Fatalf("expected zero width to fail")
	}
	if _, err := BuildSHMBuffersPod(100, 100, 999); err == nil {
		t.Fatalf("expected unsupported format to fail")
	}
}

func TestConvertPipeWireFrameToRGBA(t *testing.T) {
	// 2x1 with stride padding for each supported pixel format.
	cases := []struct {
		name   string
		format uint32
		stride uint32
		src    []byte
		wantP0 [4]byte
		wantP1 [4]byte
	}{
		{
			name:   "BGRx",
			format: spaVideoFormatBGRx,
			stride: 12,
			src:    []byte{30, 20, 10, 0, 60, 50, 40, 99, 0, 0, 0, 0},
			wantP0: [4]byte{10, 20, 30, 255},
			wantP1: [4]byte{40, 50, 60, 255},
		},
		{
			name:   "BGRA",
			format: spaVideoFormatBGRA,
			stride: 8,
			src:    []byte{3, 2, 1, 0, 6, 5, 4, 128},
			wantP0: [4]byte{1, 2, 3, 255},
			wantP1: [4]byte{4, 5, 6, 255},
		},
		{
			name:   "RGBx",
			format: spaVideoFormatRGBx,
			stride: 8,
			src:    []byte{10, 20, 30, 0, 40, 50, 60, 0},
			wantP0: [4]byte{10, 20, 30, 255},
			wantP1: [4]byte{40, 50, 60, 255},
		},
		{
			name:   "RGBA",
			format: spaVideoFormatRGBA,
			stride: 8,
			src:    []byte{11, 22, 33, 5, 44, 55, 66, 7},
			wantP0: [4]byte{11, 22, 33, 255},
			wantP1: [4]byte{44, 55, 66, 255},
		},
		{
			name:   "RGB",
			format: spaVideoFormatRGB,
			stride: 8,
			src:    []byte{100, 150, 200, 10, 20, 30, 0, 0},
			wantP0: [4]byte{100, 150, 200, 255},
			wantP1: [4]byte{10, 20, 30, 255},
		},
		{
			name:   "BGR",
			format: spaVideoFormatBGR,
			stride: 6,
			src:    []byte{200, 150, 100, 30, 20, 10},
			wantP0: [4]byte{100, 150, 200, 255},
			wantP1: [4]byte{10, 20, 30, 255},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			img, err := ConvertPipeWireFrameToRGBA(tc.format, 2, 1, tc.stride, tc.src)
			if err != nil {
				t.Fatalf("ConvertPipeWireFrameToRGBA failed: %v", err)
			}
			gotP0 := [4]byte{img.Pix[0], img.Pix[1], img.Pix[2], img.Pix[3]}
			gotP1 := [4]byte{img.Pix[4], img.Pix[5], img.Pix[6], img.Pix[7]}
			if gotP0 != tc.wantP0 || gotP1 != tc.wantP1 {
				t.Fatalf("got p0=%v p1=%v want p0=%v p1=%v", gotP0, gotP1, tc.wantP0, tc.wantP1)
			}
		})
	}

	if _, err := ConvertPipeWireFrameToRGBA(spaVideoFormatBGRx, 2, 1, 4, make([]byte, 8)); err == nil {
		t.Fatalf("expected short stride rejection")
	}
	if _, err := ConvertPipeWireFrameToRGBA(spaVideoFormatBGRx, 2, 1, 8, make([]byte, 7)); err == nil {
		t.Fatalf("expected short buffer rejection")
	}
}
