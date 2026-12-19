package media

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"math"
)

// FitJPEGToBase64Limit ensures rawJPEG fits within maxBase64Bytes after standard Base64 encoding.
func FitJPEGToBase64Limit(rawJPEG []byte, maxBase64Bytes int) ([]byte, error) {
	out, _, _, err := FitJPEGToBase64LimitWithSize(rawJPEG, maxBase64Bytes)
	return out, err
}

// FitJPEGToBase64LimitWithSize ensures rawJPEG fits within maxBase64Bytes after standard Base64
// encoding (for example Qwen-Omni-Realtime's 256 KiB image frame ceiling) and returns the output
// image's exact pixel dimensions so callers can preserve frame_px coordinate projection if downscaling
// was required. Quality-only re-encoding is attempted before any spatial downscale so typical desktop
// captures retain 1:1 coordinates. AST Gate 2c clean (pure Go stdlib).
func FitJPEGToBase64LimitWithSize(rawJPEG []byte, maxBase64Bytes int) ([]byte, int, int, error) {
	if len(rawJPEG) == 0 {
		return nil, 0, 0, errors.New("media: empty JPEG payload")
	}
	if maxBase64Bytes <= 0 {
		return nil, 0, 0, errors.New("media: invalid base64 size limit")
	}
	if base64.StdEncoding.EncodedLen(len(rawJPEG)) <= maxBase64Bytes {
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(rawJPEG))
		if err != nil {
			// Preserve existing passthrough behavior for already-small payloads even if synthetic in unit tests.
			return rawJPEG, 0, 0, nil
		}
		return rawJPEG, cfg.Width, cfg.Height, nil
	}

	src, err := jpeg.Decode(bytes.NewReader(rawJPEG))
	if err != nil {
		return nil, 0, 0, err
	}
	bounds := src.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil, 0, 0, errors.New("media: decoded JPEG has zero dimensions")
	}

	type attempt struct {
		scale   float64
		quality int
	}
	attempts := []attempt{
		{1.0, 72},
		{1.0, 55},
		{1.0, 42},
		{1.0, 30},
		{1.0, 20},
		{0.85, 50},
		{0.70, 45},
		{0.55, 42},
		{0.40, 38},
		{0.30, 35},
	}

	var buf bytes.Buffer
	var scaledCache image.Image
	lastScale := -1.0
	for _, a := range attempts {
		var img image.Image
		outW, outH := srcW, srcH
		if a.scale >= 0.999 {
			img = src
		} else if math.Abs(a.scale-lastScale) < 1e-6 && scaledCache != nil {
			img = scaledCache
			outW = scaledCache.Bounds().Dx()
			outH = scaledCache.Bounds().Dy()
		} else {
			dstW := int(math.Round(float64(srcW) * a.scale))
			dstH := int(math.Round(float64(srcH) * a.scale))
			if dstW < 1 {
				dstW = 1
			}
			if dstH < 1 {
				dstH = 1
			}
			scaledCache = scaleBilinearRGBA(src, dstW, dstH)
			lastScale = a.scale
			img = scaledCache
			outW, outH = dstW, dstH
		}

		buf.Reset()
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: a.quality}); err != nil {
			return nil, 0, 0, err
		}
		if base64.StdEncoding.EncodedLen(buf.Len()) <= maxBase64Bytes {
			out := make([]byte, buf.Len())
			copy(out, buf.Bytes())
			return out, outW, outH, nil
		}
	}
	return nil, 0, 0, errors.New("media: unable to fit JPEG within base64 limit")
}

func scaleBilinearRGBA(src image.Image, dstW, dstH int) *image.RGBA {
	sb := src.Bounds()
	srcW, srcH := sb.Dx(), sb.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	if srcW <= 0 || srcH <= 0 || dstW <= 0 || dstH <= 0 {
		return dst
	}

	// Materialize into contiguous RGBA once so inner loop reads bytes directly without interface dispatch.
	srcRGBA, ok := src.(*image.RGBA)
	if !ok || sb.Min.X != 0 || sb.Min.Y != 0 {
		srcRGBA = image.NewRGBA(image.Rect(0, 0, srcW, srcH))
		draw.Draw(srcRGBA, srcRGBA.Bounds(), src, sb.Min, draw.Src)
	}
	sPix := srcRGBA.Pix
	sStride := srcRGBA.Stride
	dPix := dst.Pix
	dStride := dst.Stride

	xRatio := float64(srcW) / float64(dstW)
	yRatio := float64(srcH) / float64(dstH)
	for dy := 0; dy < dstH; dy++ {
		sy := (float64(dy)+0.5)*yRatio - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(sy)
		y1 := y0 + 1
		fy := sy - float64(y0)
		if y0 >= srcH-1 {
			y0 = srcH - 1
			y1 = srcH - 1
			fy = 0
		}
		row0 := y0 * sStride
		row1 := y1 * sStride
		dRow := dy * dStride
		oneMinusFy := 1 - fy
		for dx := 0; dx < dstW; dx++ {
			sx := (float64(dx)+0.5)*xRatio - 0.5
			if sx < 0 {
				sx = 0
			}
			x0 := int(sx)
			x1 := x0 + 1
			fx := sx - float64(x0)
			if x0 >= srcW-1 {
				x0 = srcW - 1
				x1 = srcW - 1
				fx = 0
			}
			oneMinusFx := 1 - fx
			w00 := oneMinusFx * oneMinusFy
			w10 := fx * oneMinusFy
			w01 := oneMinusFx * fy
			w11 := fx * fy

			o00 := row0 + x0*4
			o10 := row0 + x1*4
			o01 := row1 + x0*4
			o11 := row1 + x1*4

			dOff := dRow + dx*4
			dPix[dOff+0] = uint8(float64(sPix[o00+0])*w00 + float64(sPix[o10+0])*w10 + float64(sPix[o01+0])*w01 + float64(sPix[o11+0])*w11 + 0.5)
			dPix[dOff+1] = uint8(float64(sPix[o00+1])*w00 + float64(sPix[o10+1])*w10 + float64(sPix[o01+1])*w01 + float64(sPix[o11+1])*w11 + 0.5)
			dPix[dOff+2] = uint8(float64(sPix[o00+2])*w00 + float64(sPix[o10+2])*w10 + float64(sPix[o01+2])*w01 + float64(sPix[o11+2])*w11 + 0.5)
			dPix[dOff+3] = 255
		}
	}
	return dst
}
