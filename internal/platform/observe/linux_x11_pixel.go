package observe

import (
	"errors"
	"fmt"
	"image"
	"math/bits"
)

const (
	x11ByteOrderLSBFirst = 0
	x11ByteOrderMSBFirst = 1
	x11MaxFramePixels    = 64_000_000
)

var (
	errInvalidXImageLayout = errors.New("observe: invalid XImage pixel layout or buffer length")
)

type xImagePixelLayout struct {
	Width        int
	Height       int
	BitsPerPixel int
	BytesPerLine int
	ByteOrder    int
	Depth        int
	RedMask      uint64
	GreenMask    uint64
	BlueMask     uint64
}

type channelMask struct {
	mask   uint64
	shift  uint
	maxVal uint64
	is8Bit bool
}

func parseChannelMask(mask uint64) (channelMask, error) {
	if mask == 0 {
		return channelMask{}, fmt.Errorf("%w: zero RGB channel mask", errInvalidXImageLayout)
	}
	shift := uint(bits.TrailingZeros64(mask))
	shifted := mask >> shift
	width := bits.OnesCount64(shifted)
	if width == 0 || shifted != (uint64(1)<<width)-1 {
		return channelMask{}, fmt.Errorf("%w: non-contiguous RGB mask 0x%x", errInvalidXImageLayout, mask)
	}
	return channelMask{
		mask:   mask,
		shift:  shift,
		maxVal: shifted,
		is8Bit: width == 8,
	}, nil
}

func (c channelMask) toUint8(px uint64) uint8 {
	v := (px & c.mask) >> c.shift
	if c.is8Bit {
		return uint8(v)
	}
	return uint8((v*255 + c.maxVal/2) / c.maxVal)
}

func decodeXImageToRGBA(layout xImagePixelLayout, raw []byte) (*image.RGBA, error) {
	if layout.Width <= 0 || layout.Height <= 0 {
		return nil, fmt.Errorf("%w: invalid dimensions %dx%d", errInvalidXImageLayout, layout.Width, layout.Height)
	}
	pixels := uint64(layout.Width) * uint64(layout.Height)
	if pixels > x11MaxFramePixels {
		return nil, fmt.Errorf("%w: frame pixel count %d exceeds cap", errInvalidXImageLayout, pixels)
	}
	if layout.BitsPerPixel != 24 && layout.BitsPerPixel != 32 {
		return nil, fmt.Errorf("%w: unsupported bits_per_pixel %d", errInvalidXImageLayout, layout.BitsPerPixel)
	}
	if layout.ByteOrder != x11ByteOrderLSBFirst && layout.ByteOrder != x11ByteOrderMSBFirst {
		return nil, fmt.Errorf("%w: unsupported byte_order %d", errInvalidXImageLayout, layout.ByteOrder)
	}
	bpp := layout.BitsPerPixel / 8
	minRowBytes := layout.Width * bpp
	if layout.BytesPerLine < minRowBytes {
		return nil, fmt.Errorf("%w: stride %d < row bytes %d", errInvalidXImageLayout, layout.BytesPerLine, minRowBytes)
	}
	required := int64(layout.Height-1)*int64(layout.BytesPerLine) + int64(minRowBytes)
	if required < 0 || int64(len(raw)) < required {
		return nil, fmt.Errorf("%w: buffer length %d < required %d", errInvalidXImageLayout, len(raw), required)
	}

	rm, err := parseChannelMask(layout.RedMask)
	if err != nil {
		return nil, err
	}
	gm, err := parseChannelMask(layout.GreenMask)
	if err != nil {
		return nil, err
	}
	bm, err := parseChannelMask(layout.BlueMask)
	if err != nil {
		return nil, err
	}

	img := image.NewRGBA(image.Rect(0, 0, layout.Width, layout.Height))
	dst := img.Pix
	dstStride := img.Stride

	// Fast path for standard 32bpp TrueColor X11 BGRx (red=0xff0000, green=0x00ff00, blue=0x0000ff).
	if bpp == 4 && layout.RedMask == 0xff0000 && layout.GreenMask == 0x00ff00 && layout.BlueMask == 0x0000ff {
		if layout.ByteOrder == x11ByteOrderLSBFirst {
			for y := 0; y < layout.Height; y++ {
				srcRow := raw[y*layout.BytesPerLine:]
				dstRow := dst[y*dstStride:]
				for x := 0; x < layout.Width; x++ {
					si := x * 4
					di := x * 4
					dstRow[di+0] = srcRow[si+2]
					dstRow[di+1] = srcRow[si+1]
					dstRow[di+2] = srcRow[si+0]
					dstRow[di+3] = 255
				}
			}
			return img, nil
		}
		for y := 0; y < layout.Height; y++ {
			srcRow := raw[y*layout.BytesPerLine:]
			dstRow := dst[y*dstStride:]
			for x := 0; x < layout.Width; x++ {
				si := x * 4
				di := x * 4
				dstRow[di+0] = srcRow[si+1]
				dstRow[di+1] = srcRow[si+2]
				dstRow[di+2] = srcRow[si+3]
				dstRow[di+3] = 255
			}
		}
		return img, nil
	}

	for y := 0; y < layout.Height; y++ {
		srcRow := raw[y*layout.BytesPerLine:]
		dstRow := dst[y*dstStride:]
		for x := 0; x < layout.Width; x++ {
			si := x * bpp
			var px uint64
			if bpp == 4 {
				if layout.ByteOrder == x11ByteOrderLSBFirst {
					px = uint64(srcRow[si]) |
						uint64(srcRow[si+1])<<8 |
						uint64(srcRow[si+2])<<16 |
						uint64(srcRow[si+3])<<24
				} else {
					px = uint64(srcRow[si])<<24 |
						uint64(srcRow[si+1])<<16 |
						uint64(srcRow[si+2])<<8 |
						uint64(srcRow[si+3])
				}
			} else {
				if layout.ByteOrder == x11ByteOrderLSBFirst {
					px = uint64(srcRow[si]) |
						uint64(srcRow[si+1])<<8 |
						uint64(srcRow[si+2])<<16
				} else {
					px = uint64(srcRow[si])<<16 |
						uint64(srcRow[si+1])<<8 |
						uint64(srcRow[si+2])
				}
			}
			di := x * 4
			dstRow[di+0] = rm.toUint8(px)
			dstRow[di+1] = gm.toUint8(px)
			dstRow[di+2] = bm.toUint8(px)
			dstRow[di+3] = 255
		}
	}
	return img, nil
}
