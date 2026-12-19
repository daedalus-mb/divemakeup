package media

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func makeDenseTestJPEG(t *testing.T, w, h, quality int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// Deterministic high-frequency pattern so JPEG encoding does not collapse to a few KB.
			v := uint8(((x*37 ^ y*91) + (x*y)&0xff) & 0xff)
			img.SetRGBA(x, y, color.RGBA{
				R: v,
				G: uint8((x*17 + y*29) & 0xff),
				B: uint8((x*53 ^ y*13) & 0xff),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestFitJPEGToBase64LimitPassthroughAndDownscale(t *testing.T) {
	small := makeDenseTestJPEG(t, 64, 64, 80)
	gotSmall, err := FitJPEGToBase64Limit(small, 256*1024)
	if err != nil {
		t.Fatalf("FitJPEGToBase64Limit small: %v", err)
	}
	if !bytes.Equal(gotSmall, small) {
		t.Fatal("expected already-fitting JPEG to be returned unchanged without re-encoding")
	}

	// Build a JPEG whose base64 size exceeds 256 KiB and confirm FitJPEGToBase64Limit compresses it within budget.
	large := makeDenseTestJPEG(t, 1600, 900, 95)
	const limit = 256 * 1024
	if base64.StdEncoding.EncodedLen(len(large)) <= limit {
		t.Fatalf("test fixture too small: b64=%d <= %d", base64.StdEncoding.EncodedLen(len(large)), limit)
	}

	fitted, err := FitJPEGToBase64Limit(large, limit)
	if err != nil {
		t.Fatalf("FitJPEGToBase64Limit large: %v", err)
	}
	if b64 := base64.StdEncoding.EncodedLen(len(fitted)); b64 > limit {
		t.Fatalf("fitted JPEG base64 = %d exceeds limit %d", b64, limit)
	}
	if _, err := jpeg.Decode(bytes.NewReader(fitted)); err != nil {
		t.Fatalf("fitted output is not valid JPEG: %v", err)
	}
}
