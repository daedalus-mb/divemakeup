package observe

import "testing"

func TestDecodeXImageToRGBA(t *testing.T) {
	// 1. 32bpp LSBFirst standard TrueColor BGRx with padded stride.
	raw32LSB := []byte{
		// row 0: (R=10,G=20,B=30), (R=40,G=50,B=60), pad 4 bytes
		30, 20, 10, 0, 60, 50, 40, 255, 9, 9, 9, 9,
		// row 1: (R=70,G=80,B=90), (R=100,G=110,B=120)
		90, 80, 70, 0, 120, 110, 100, 0, 8, 8, 8, 8,
	}
	img, err := decodeXImageToRGBA(xImagePixelLayout{
		Width: 2, Height: 2, BitsPerPixel: 32, BytesPerLine: 12,
		ByteOrder: x11ByteOrderLSBFirst, Depth: 24,
		RedMask: 0xff0000, GreenMask: 0x00ff00, BlueMask: 0x0000ff,
	}, raw32LSB)
	if err != nil {
		t.Fatalf("32bpp LSBFirst decode failed: %v", err)
	}
	if got := img.RGBAAt(0, 0); got.R != 10 || got.G != 20 || got.B != 30 || got.A != 255 {
		t.Fatalf("row0 col0 got %+v", got)
	}
	if got := img.RGBAAt(1, 1); got.R != 100 || got.G != 110 || got.B != 120 || got.A != 255 {
		t.Fatalf("row1 col1 got %+v", got)
	}

	// 2. 32bpp MSBFirst (0x00RRGGBB in big-endian bytes).
	raw32MSB := []byte{0, 12, 34, 56}
	img, err = decodeXImageToRGBA(xImagePixelLayout{
		Width: 1, Height: 1, BitsPerPixel: 32, BytesPerLine: 4,
		ByteOrder: x11ByteOrderMSBFirst, Depth: 24,
		RedMask: 0xff0000, GreenMask: 0x00ff00, BlueMask: 0x0000ff,
	}, raw32MSB)
	if err != nil {
		t.Fatalf("32bpp MSBFirst decode failed: %v", err)
	}
	if got := img.RGBAAt(0, 0); got.R != 12 || got.G != 34 || got.B != 56 || got.A != 255 {
		t.Fatalf("MSBFirst got %+v", got)
	}

	// 3. 24bpp LSBFirst & MSBFirst.
	raw24LSB := []byte{0x11, 0x22, 0x33} // pixel=0x332211 => R=0x33,G=0x22,B=0x11
	img, err = decodeXImageToRGBA(xImagePixelLayout{
		Width: 1, Height: 1, BitsPerPixel: 24, BytesPerLine: 3,
		ByteOrder: x11ByteOrderLSBFirst, Depth: 24,
		RedMask: 0xff0000, GreenMask: 0x00ff00, BlueMask: 0x0000ff,
	}, raw24LSB)
	if err != nil {
		t.Fatalf("24bpp LSBFirst decode failed: %v", err)
	}
	if got := img.RGBAAt(0, 0); got.R != 0x33 || got.G != 0x22 || got.B != 0x11 || got.A != 255 {
		t.Fatalf("24bpp LSBFirst got %+v", got)
	}

	raw24MSB := []byte{0x44, 0x55, 0x66} // pixel=0x445566
	img, err = decodeXImageToRGBA(xImagePixelLayout{
		Width: 1, Height: 1, BitsPerPixel: 24, BytesPerLine: 3,
		ByteOrder: x11ByteOrderMSBFirst, Depth: 24,
		RedMask: 0xff0000, GreenMask: 0x00ff00, BlueMask: 0x0000ff,
	}, raw24MSB)
	if err != nil {
		t.Fatalf("24bpp MSBFirst decode failed: %v", err)
	}
	if got := img.RGBAAt(0, 0); got.R != 0x44 || got.G != 0x55 || got.B != 0x66 || got.A != 255 {
		t.Fatalf("24bpp MSBFirst got %+v", got)
	}

	// 4. Custom 10-bit RGB masks (30-bit visual: R=0x3ff00000, G=0x000ffc00, B=0x000003ff).
	px10 := uint32(1023)<<20 | uint32(512)<<10 | uint32(0)
	raw10 := []byte{byte(px10), byte(px10 >> 8), byte(px10 >> 16), byte(px10 >> 24)}
	img, err = decodeXImageToRGBA(xImagePixelLayout{
		Width: 1, Height: 1, BitsPerPixel: 32, BytesPerLine: 4,
		ByteOrder: x11ByteOrderLSBFirst, Depth: 30,
		RedMask: 0x3ff00000, GreenMask: 0x000ffc00, BlueMask: 0x000003ff,
	}, raw10)
	if err != nil {
		t.Fatalf("10-bit mask decode failed: %v", err)
	}
	if got := img.RGBAAt(0, 0); got.R != 255 || got.G != 128 || got.B != 0 || got.A != 255 {
		t.Fatalf("10-bit got %+v want R=255 G=128 B=0 A=255", got)
	}

	// 5. Invalid layouts fail closed.
	if _, err := decodeXImageToRGBA(xImagePixelLayout{
		Width: 2, Height: 1, BitsPerPixel: 16, BytesPerLine: 4,
		ByteOrder: x11ByteOrderLSBFirst, RedMask: 0xf800, GreenMask: 0x07e0, BlueMask: 0x001f,
	}, make([]byte, 4)); err == nil {
		t.Fatalf("expected 16bpp rejection")
	}
	if _, err := decodeXImageToRGBA(xImagePixelLayout{
		Width: 2, Height: 1, BitsPerPixel: 32, BytesPerLine: 4,
		ByteOrder: x11ByteOrderLSBFirst, RedMask: 0xff0000, GreenMask: 0x00ff00, BlueMask: 0x0000ff,
	}, make([]byte, 8)); err == nil {
		t.Fatalf("expected short stride rejection")
	}
	if _, err := decodeXImageToRGBA(xImagePixelLayout{
		Width: 1, Height: 1, BitsPerPixel: 32, BytesPerLine: 4,
		ByteOrder: x11ByteOrderLSBFirst, RedMask: 0, GreenMask: 0x00ff00, BlueMask: 0x0000ff,
	}, make([]byte, 4)); err == nil {
		t.Fatalf("expected zero mask rejection")
	}
}
