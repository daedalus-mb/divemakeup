package grounding

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	// DefaultZoomFactor is the default 2x bilinear upscale factor for dense-UI inspect crops.
	DefaultZoomFactor = 2.0
	// MaxZoomFactor caps upscale ratio to prevent excessive allocations.
	MaxZoomFactor = 4.0
	// MaxZoomOutputDimension caps zoomed crop width/height to 1280px (v0.5.3).
	MaxZoomOutputDimension = 1280
	// MaxInspectSourceDimension & MaxInspectSourcePixels bound decoded source image allocation
	// BEFORE calling image.Decode to prevent compressed JPEG decompression-bomb OOM (Codex B P1-3).
	MaxInspectSourceDimension = 8192
	MaxInspectSourcePixels    = int64(33554432) // 32 megapixels
	minInspectCropPx          = 4
)

// ErrInspectSensitiveROI is returned fail-closed when an inspect ROI overlaps any sensitive/redacted region.
var ErrInspectSensitiveROI = errors.New("grounding: inspect ROI intersects sensitive or redacted region (fail-closed)")

// ZoomTransform records the exact mapping between a cropped/zoomed inspect JPEG and the full source frame.
type ZoomTransform struct {
	CropRect     domain.Rect `json:"crop_rect"`
	OutputWidth  int         `json:"output_width"`
	OutputHeight int         `json:"output_height"`
	FullWidth    int         `json:"full_width"`
	FullHeight   int         `json:"full_height"`
}

// MapCropToFull maps a pixel coordinate in the zoomed crop image back to full source frame pixel space.
func (z ZoomTransform) MapCropToFull(cropPt domain.Point) (domain.Point, error) {
	if !cropPt.Valid() || !z.CropRect.Valid() || z.OutputWidth <= 0 || z.OutputHeight <= 0 || z.FullWidth <= 0 || z.FullHeight <= 0 {
		return domain.Point{}, errors.New("grounding: invalid zoom transform or point")
	}
	if cropPt.X < 0 || cropPt.Y < 0 || cropPt.X > float64(z.OutputWidth) || cropPt.Y > float64(z.OutputHeight) {
		return domain.Point{}, errors.New("grounding: crop point outside zoomed image bounds")
	}
	fullX := z.CropRect.X + (cropPt.X/float64(z.OutputWidth))*z.CropRect.Width
	fullY := z.CropRect.Y + (cropPt.Y/float64(z.OutputHeight))*z.CropRect.Height
	maxX := math.Max(0, float64(z.FullWidth)-1)
	maxY := math.Max(0, float64(z.FullHeight)-1)
	return domain.Point{
		X: clampFloat(fullX, 0, maxX),
		Y: clampFloat(fullY, 0, maxY),
	}, nil
}

// CropAndZoomJPEG crops an already privacy-redacted, non-self-polluted JPEG frame to roi, refuses
// fail-closed if roi overlaps any sensitiveRect, bilinearly upscales by zoomFactor (capped at
// MaxZoomOutputDimension), and returns the zoomed JPEG alongside its exact inverse ZoomTransform.
// Strictly pure Go stdlib (Gate 2c compliant).
func CropAndZoomJPEG(encodedJPEG []byte, roi domain.Rect, sensitiveRects []domain.Rect, zoomFactor float64) ([]byte, ZoomTransform, error) {
	if len(encodedJPEG) == 0 {
		return nil, ZoomTransform{}, errors.New("grounding: source screenshot JPEG is empty")
	}
	if len(encodedJPEG) > maxVLMGroundingImageBytes {
		return nil, ZoomTransform{}, errors.New("grounding: source screenshot JPEG exceeds size limit")
	}
	if !roi.Valid() {
		return nil, ZoomTransform{}, errors.New("grounding: inspect ROI is invalid")
	}
	if math.IsNaN(zoomFactor) || math.IsInf(zoomFactor, 0) || zoomFactor <= 0 {
		zoomFactor = DefaultZoomFactor
	}
	if zoomFactor < 1.0 {
		zoomFactor = 1.0
	}
	if zoomFactor > MaxZoomFactor {
		zoomFactor = MaxZoomFactor
	}

	// Decode header dimensions BEFORE full pixel decode to block JPEG decompression-bomb OOM (Codex B P1-3).
	imgCfg, _, err := image.DecodeConfig(bytes.NewReader(encodedJPEG))
	if err != nil {
		return nil, ZoomTransform{}, fmt.Errorf("grounding: decode source frame header: %w", err)
	}
	if imgCfg.Width < minInspectCropPx || imgCfg.Height < minInspectCropPx {
		return nil, ZoomTransform{}, errors.New("grounding: source frame too small to inspect")
	}
	if imgCfg.Width > MaxInspectSourceDimension || imgCfg.Height > MaxInspectSourceDimension {
		return nil, ZoomTransform{}, fmt.Errorf("grounding: source frame dimensions %dx%d exceed %dpx safety bound", imgCfg.Width, imgCfg.Height, MaxInspectSourceDimension)
	}
	if int64(imgCfg.Width)*int64(imgCfg.Height) > MaxInspectSourcePixels {
		return nil, ZoomTransform{}, fmt.Errorf("grounding: source frame pixel count exceeds %d safety bound", MaxInspectSourcePixels)
	}

	src, _, err := image.Decode(bytes.NewReader(encodedJPEG))
	if err != nil {
		return nil, ZoomTransform{}, fmt.Errorf("grounding: decode source frame: %w", err)
	}
	sb := src.Bounds()
	fullW, fullH := sb.Dx(), sb.Dy()
	if fullW < minInspectCropPx || fullH < minInspectCropPx {
		return nil, ZoomTransform{}, errors.New("grounding: source frame too small to inspect")
	}

	// Clip ROI to full image bounds.
	x1 := math.Max(0, math.Floor(roi.X))
	y1 := math.Max(0, math.Floor(roi.Y))
	x2 := math.Min(float64(fullW), math.Ceil(roi.X+roi.Width))
	y2 := math.Min(float64(fullH), math.Ceil(roi.Y+roi.Height))
	cropW := x2 - x1
	cropH := y2 - y1
	if cropW < minInspectCropPx || cropH < minInspectCropPx {
		return nil, ZoomTransform{}, errors.New("grounding: clipped inspect ROI is too small")
	}
	clipped := domain.Rect{X: x1, Y: y1, Width: cropW, Height: cropH}

	// Fail-closed privacy guard: refuse inspecting any region intersecting a sensitive/redacted rect.
	for _, sr := range sensitiveRects {
		if sr.Valid() && rectsOverlap(clipped, sr) {
			return nil, ZoomTransform{}, ErrInspectSensitiveROI
		}
	}

	// Compute aspect-preserving output dimensions capped at MaxZoomOutputDimension.
	outWf := cropW * zoomFactor
	outHf := cropH * zoomFactor
	if maxDim := math.Max(outWf, outHf); maxDim > float64(MaxZoomOutputDimension) {
		scale := float64(MaxZoomOutputDimension) / maxDim
		outWf *= scale
		outHf *= scale
	}
	outW := max(int(math.Round(outWf)), 1)
	outH := max(int(math.Round(outHf)), 1)

	dst := bilinearCropScale(src, sb.Min.X+int(x1), sb.Min.Y+int(y1), int(cropW), int(cropH), outW, outH)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 88}); err != nil {
		return nil, ZoomTransform{}, fmt.Errorf("grounding: encode zoomed JPEG: %w", err)
	}
	zt := ZoomTransform{
		CropRect:     clipped,
		OutputWidth:  outW,
		OutputHeight: outH,
		FullWidth:    fullW,
		FullHeight:   fullH,
	}
	return buf.Bytes(), zt, nil
}

func rectsOverlap(a, b domain.Rect) bool {
	return a.X < b.X+b.Width && a.X+a.Width > b.X &&
		a.Y < b.Y+b.Height && a.Y+a.Height > b.Y
}

func bilinearCropScale(src image.Image, cropX, cropY, cropW, cropH, outW, outH int) *image.RGBA {
	// Materialize crop region into a tight RGBA buffer for fast zero-allocation inner sampling.
	cropRGBA := image.NewRGBA(image.Rect(0, 0, cropW, cropH))
	for y := 0; y < cropH; y++ {
		for x := 0; x < cropW; x++ {
			c := color.RGBAModel.Convert(src.At(cropX+x, cropY+y)).(color.RGBA)
			off := cropRGBA.PixOffset(x, y)
			cropRGBA.Pix[off] = c.R
			cropRGBA.Pix[off+1] = c.G
			cropRGBA.Pix[off+2] = c.B
			cropRGBA.Pix[off+3] = 255
		}
	}

	dst := image.NewRGBA(image.Rect(0, 0, outW, outH))
	scaleX := float64(cropW) / float64(outW)
	scaleY := float64(cropH) / float64(outH)
	maxSX := cropW - 1
	maxSY := cropH - 1

	for dy := 0; dy < outH; dy++ {
		sy := (float64(dy)+0.5)*scaleY - 0.5
		if sy < 0 {
			sy = 0
		}
		if sy > float64(maxSY) {
			sy = float64(maxSY)
		}
		y0 := int(sy)
		y1 := min(y0+1, maxSY)
		fy := sy - float64(y0)
		wy0 := 1.0 - fy

		for dx := 0; dx < outW; dx++ {
			sx := (float64(dx)+0.5)*scaleX - 0.5
			if sx < 0 {
				sx = 0
			}
			if sx > float64(maxSX) {
				sx = float64(maxSX)
			}
			x0 := int(sx)
			x1 := min(x0+1, maxSX)
			fx := sx - float64(x0)
			wx0 := 1.0 - fx

			o00 := cropRGBA.PixOffset(x0, y0)
			o10 := cropRGBA.PixOffset(x1, y0)
			o01 := cropRGBA.PixOffset(x0, y1)
			o11 := cropRGBA.PixOffset(x1, y1)

			w00 := wx0 * wy0
			w10 := fx * wy0
			w01 := wx0 * fy
			w11 := fx * fy

			doff := dst.PixOffset(dx, dy)
			for ch := 0; ch < 3; ch++ {
				v := float64(cropRGBA.Pix[o00+ch])*w00 +
					float64(cropRGBA.Pix[o10+ch])*w10 +
					float64(cropRGBA.Pix[o01+ch])*w01 +
					float64(cropRGBA.Pix[o11+ch])*w11
				dst.Pix[doff+ch] = uint8(math.Round(clampFloat(v, 0, 255)))
			}
			dst.Pix[doff+3] = 255
		}
	}
	return dst
}
