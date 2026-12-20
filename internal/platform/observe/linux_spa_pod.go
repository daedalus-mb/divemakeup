package observe

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
)

// Verified PipeWire 0.3 / SPA 0.2 constants.
const (
	spaParamEnumFormat uint32 = 3
	spaParamFormat     uint32 = 4
	spaParamBuffers    uint32 = 5

	spaTypeNone      uint32 = 1
	spaTypeBool      uint32 = 2
	spaTypeId        uint32 = 3
	spaTypeInt       uint32 = 4
	spaTypeLong      uint32 = 5
	spaTypeFloat     uint32 = 6
	spaTypeDouble    uint32 = 7
	spaTypeString    uint32 = 8
	spaTypeBytes     uint32 = 9
	spaTypeRectangle uint32 = 10
	spaTypeFraction  uint32 = 11
	spaTypeBitmap    uint32 = 12
	spaTypeArray     uint32 = 13
	spaTypeStruct    uint32 = 14
	spaTypeObject    uint32 = 15
	spaTypeSequence  uint32 = 16
	spaTypePointer   uint32 = 17
	spaTypeFd        uint32 = 18
	spaTypeChoice    uint32 = 19
	spaTypePod       uint32 = 20

	spaChoiceNone  uint32 = 0
	spaChoiceRange uint32 = 1
	spaChoiceStep  uint32 = 2
	spaChoiceEnum  uint32 = 3
	spaChoiceFlags uint32 = 4

	spaTypeObjectFormat       uint32 = 262147
	spaTypeObjectParamBuffers uint32 = 262148

	spaFormatMediaType      uint32 = 1
	spaFormatMediaSubtype   uint32 = 2
	spaFormatVideoFormat    uint32 = 131073
	spaFormatVideoSize      uint32 = 131075
	spaFormatVideoFramerate uint32 = 131076

	spaMediaTypeVideo  uint32 = 2
	spaMediaSubtypeRaw uint32 = 1

	spaVideoFormatRGBx uint32 = 7
	spaVideoFormatBGRx uint32 = 8
	spaVideoFormatRGBA uint32 = 11
	spaVideoFormatBGRA uint32 = 12
	spaVideoFormatRGB  uint32 = 15
	spaVideoFormatBGR  uint32 = 16

	spaParamBuffersBuffers  uint32 = 1
	spaParamBuffersBlocks   uint32 = 2
	spaParamBuffersSize     uint32 = 3
	spaParamBuffersStride   uint32 = 4
	spaParamBuffersAlign    uint32 = 5
	spaParamBuffersDataType uint32 = 6

	spaDataInvalid uint32 = 0
	spaDataMemPtr  uint32 = 1
	spaDataMemFd   uint32 = 2
	spaDataDmaBuf  uint32 = 3

	spaMaxVideoDim    uint32 = 8192
	spaMaxFramePixels uint64 = 33_177_600 // 8K UHD (7680x4320)
)

var (
	errInvalidSPAPod   = errors.New("observe: invalid SPA pod")
	errInvalidPWFormat = errors.New("observe: unsupported PipeWire video format or geometry")
)

type spaPodBuilder struct {
	buf []byte
}

func (b *spaPodBuilder) appendU32(v uint32) {
	var tmp [4]byte
	binary.LittleEndian.PutUint32(tmp[:], v)
	b.buf = append(b.buf, tmp[:]...)
}

func (b *spaPodBuilder) pad8() {
	if rem := len(b.buf) % 8; rem != 0 {
		b.buf = append(b.buf, make([]byte, 8-rem)...)
	}
}

func (b *spaPodBuilder) startObject(objType, objID uint32) int {
	pos := len(b.buf)
	b.appendU32(0) // placeholder pod size
	b.appendU32(spaTypeObject)
	b.appendU32(objType)
	b.appendU32(objID)
	return pos
}

func (b *spaPodBuilder) finishPod(pos int) {
	size := uint32(len(b.buf) - pos - 8)
	binary.LittleEndian.PutUint32(b.buf[pos:pos+4], size)
	b.pad8()
}

func (b *spaPodBuilder) addPropHeader(key, flags uint32) {
	b.appendU32(key)
	b.appendU32(flags)
}

func (b *spaPodBuilder) addId(key, val uint32) {
	b.addPropHeader(key, 0)
	b.appendU32(4)
	b.appendU32(spaTypeId)
	b.appendU32(val)
	b.pad8()
}

func (b *spaPodBuilder) addInt(key uint32, val int32) {
	b.addPropHeader(key, 0)
	b.appendU32(4)
	b.appendU32(spaTypeInt)
	b.appendU32(uint32(val))
	b.pad8()
}

func (b *spaPodBuilder) addChoiceIds(key, choiceType uint32, vals []uint32) {
	b.addPropHeader(key, 0)
	pos := len(b.buf)
	b.appendU32(0) // placeholder size
	b.appendU32(spaTypeChoice)
	b.appendU32(choiceType)
	b.appendU32(0) // choice flags
	b.appendU32(4)
	b.appendU32(spaTypeId)
	for _, v := range vals {
		b.appendU32(v)
	}
	b.finishPod(pos)
}

func (b *spaPodBuilder) addChoiceInts(key, choiceType uint32, vals []int32) {
	b.addPropHeader(key, 0)
	pos := len(b.buf)
	b.appendU32(0) // placeholder size
	b.appendU32(spaTypeChoice)
	b.appendU32(choiceType)
	b.appendU32(0) // choice flags
	b.appendU32(4)
	b.appendU32(spaTypeInt)
	for _, v := range vals {
		b.appendU32(uint32(v))
	}
	b.finishPod(pos)
}

func (b *spaPodBuilder) addChoiceRects(key, choiceType uint32, rects [][2]uint32) {
	b.addPropHeader(key, 0)
	pos := len(b.buf)
	b.appendU32(0)
	b.appendU32(spaTypeChoice)
	b.appendU32(choiceType)
	b.appendU32(0)
	b.appendU32(8)
	b.appendU32(spaTypeRectangle)
	for _, r := range rects {
		b.appendU32(r[0])
		b.appendU32(r[1])
	}
	b.finishPod(pos)
}

func (b *spaPodBuilder) addChoiceFractions(key, choiceType uint32, fracs [][2]uint32) {
	b.addPropHeader(key, 0)
	pos := len(b.buf)
	b.appendU32(0)
	b.appendU32(spaTypeChoice)
	b.appendU32(choiceType)
	b.appendU32(0)
	b.appendU32(8)
	b.appendU32(spaTypeFraction)
	for _, f := range fracs {
		b.appendU32(f[0])
		b.appendU32(f[1])
	}
	b.finishPod(pos)
}

// BuildVideoEnumFormatPod constructs an 8-byte aligned SPA_PARAM_EnumFormat pod advertising
// raw CPU-readable RGB/BGR pixel formats.
func BuildVideoEnumFormatPod(defaultW, defaultH, defaultFPS uint32) []byte {
	if defaultW == 0 {
		defaultW = 1280
	}
	if defaultH == 0 {
		defaultH = 720
	}
	if defaultFPS == 0 {
		defaultFPS = 30
	}
	var b spaPodBuilder
	b.buf = make([]byte, 0, 256)
	obj := b.startObject(spaTypeObjectFormat, spaParamEnumFormat)
	b.addId(spaFormatMediaType, spaMediaTypeVideo)
	b.addId(spaFormatMediaSubtype, spaMediaSubtypeRaw)
	b.addChoiceIds(spaFormatVideoFormat, spaChoiceEnum, []uint32{
		spaVideoFormatBGRx, // default
		spaVideoFormatBGRx,
		spaVideoFormatBGRA,
		spaVideoFormatRGBx,
		spaVideoFormatRGBA,
		spaVideoFormatRGB,
		spaVideoFormatBGR,
	})
	b.addChoiceRects(spaFormatVideoSize, spaChoiceRange, [][2]uint32{
		{defaultW, defaultH},
		{1, 1},
		{spaMaxVideoDim, spaMaxVideoDim},
	})
	b.addChoiceFractions(spaFormatVideoFramerate, spaChoiceRange, [][2]uint32{
		{defaultFPS, 1},
		{0, 1},
		{120, 1},
	})
	b.finishPod(obj)
	return b.buf
}

func pipeWireBytesPerPixel(format uint32) (uint32, bool) {
	switch format {
	case spaVideoFormatRGBx, spaVideoFormatBGRx, spaVideoFormatRGBA, spaVideoFormatBGRA:
		return 4, true
	case spaVideoFormatRGB, spaVideoFormatBGR:
		return 3, true
	default:
		return 0, false
	}
}

// BuildSHMBuffersPod constructs an 8-byte aligned SPA_PARAM_Buffers pod requesting CPU-readable
// MemFd or MemPtr buffers (no DMA-BUF required).
func BuildSHMBuffersPod(width, height, format uint32) ([]byte, error) {
	if width == 0 || height == 0 || width > spaMaxVideoDim || height > spaMaxVideoDim {
		return nil, fmt.Errorf("%w: invalid dimensions %dx%d", errInvalidPWFormat, width, height)
	}
	if uint64(width)*uint64(height) > spaMaxFramePixels {
		return nil, fmt.Errorf("%w: frame dimensions %dx%d exceed cap", errInvalidPWFormat, width, height)
	}
	bpp, ok := pipeWireBytesPerPixel(format)
	if !ok {
		return nil, fmt.Errorf("%w: format id %d", errInvalidPWFormat, format)
	}
	stride := uint64(width) * uint64(bpp)
	bufSize := stride * uint64(height)
	if stride > 0x7fffffff || bufSize > 0x7fffffff {
		return nil, fmt.Errorf("%w: buffer size overflow", errInvalidPWFormat)
	}

	var b spaPodBuilder
	b.buf = make([]byte, 0, 192)
	obj := b.startObject(spaTypeObjectParamBuffers, spaParamBuffers)
	b.addChoiceInts(spaParamBuffersBuffers, spaChoiceRange, []int32{2, 1, 4})
	b.addInt(spaParamBuffersBlocks, 1)
	b.addInt(spaParamBuffersSize, int32(bufSize))
	b.addInt(spaParamBuffersStride, int32(stride))
	dataTypeMask := int32((1 << spaDataMemFd) | (1 << spaDataMemPtr))
	b.addChoiceInts(spaParamBuffersDataType, spaChoiceFlags, []int32{dataTypeMask})
	b.finishPod(obj)
	return b.buf, nil
}

// ParseVideoFormatPod parses an SPA_TYPE_OBJECT_Format pod and returns (format, width, height).
func ParseVideoFormatPod(data []byte) (format, width, height uint32, err error) {
	if len(data) < 16 {
		return 0, 0, 0, fmt.Errorf("%w: truncated header (%d bytes)", errInvalidSPAPod, len(data))
	}
	podSize := binary.LittleEndian.Uint32(data[0:4])
	podType := binary.LittleEndian.Uint32(data[4:8])
	if podType != spaTypeObject {
		return 0, 0, 0, fmt.Errorf("%w: expected Object pod (15), got %d", errInvalidSPAPod, podType)
	}
	if uint64(podSize)+8 > uint64(len(data)) || podSize < 8 {
		return 0, 0, 0, fmt.Errorf("%w: object size %d out of bounds (%d bytes)", errInvalidSPAPod, podSize, len(data))
	}
	objType := binary.LittleEndian.Uint32(data[8:12])
	if objType != spaTypeObjectFormat {
		return 0, 0, 0, fmt.Errorf("%w: expected Format object (%d), got %d", errInvalidSPAPod, spaTypeObjectFormat, objType)
	}

	end := 8 + int(podSize)
	off := 16
	var gotFmt, gotSize bool
	for off < end {
		if off+16 > end {
			return 0, 0, 0, fmt.Errorf("%w: truncated property header at %d", errInvalidSPAPod, off)
		}
		key := binary.LittleEndian.Uint32(data[off : off+4])
		// skip flags (off+4..off+8)
		valSize := binary.LittleEndian.Uint32(data[off+8 : off+12])
		valType := binary.LittleEndian.Uint32(data[off+12 : off+16])
		valStart := off + 16
		valEnd := valStart + int(valSize)
		if int(valSize) < 0 || valEnd > end {
			return 0, 0, 0, fmt.Errorf("%w: property value overflows object at %d", errInvalidSPAPod, off)
		}
		val := data[valStart:valEnd]
		switch key {
		case spaFormatVideoFormat:
			if v, ok := parseSPAIdOrChoice(valType, val); ok {
				format = v
				gotFmt = true
			}
		case spaFormatVideoSize:
			if w, h, ok := parseSPARectOrChoice(valType, val); ok {
				width = w
				height = h
				gotSize = true
			}
		}
		padded := (int(valSize) + 7) &^ 7
		off = valStart + padded
	}
	if !gotFmt || !gotSize || width == 0 || height == 0 {
		return 0, 0, 0, fmt.Errorf("%w: missing video format or size property", errInvalidSPAPod)
	}
	return format, width, height, nil
}

func parseSPAIdOrChoice(valType uint32, val []byte) (uint32, bool) {
	if valType == spaTypeId && len(val) >= 4 {
		return binary.LittleEndian.Uint32(val[0:4]), true
	}
	if valType == spaTypeChoice && len(val) >= 20 {
		childSize := binary.LittleEndian.Uint32(val[8:12])
		childType := binary.LittleEndian.Uint32(val[12:16])
		if childType == spaTypeId && childSize >= 4 && len(val) >= 16+int(childSize) {
			return binary.LittleEndian.Uint32(val[16:20]), true
		}
	}
	return 0, false
}

func parseSPARectOrChoice(valType uint32, val []byte) (uint32, uint32, bool) {
	if valType == spaTypeRectangle && len(val) >= 8 {
		return binary.LittleEndian.Uint32(val[0:4]), binary.LittleEndian.Uint32(val[4:8]), true
	}
	if valType == spaTypeChoice && len(val) >= 24 {
		childSize := binary.LittleEndian.Uint32(val[8:12])
		childType := binary.LittleEndian.Uint32(val[12:16])
		if childType == spaTypeRectangle && childSize >= 8 && len(val) >= 16+int(childSize) {
			return binary.LittleEndian.Uint32(val[16:20]), binary.LittleEndian.Uint32(val[20:24]), true
		}
	}
	return 0, 0, false
}

// ConvertPipeWireFrameToRGBA decodes a single raw PipeWire video buffer into an opaque *image.RGBA.
func ConvertPipeWireFrameToRGBA(format, width, height, stride uint32, src []byte) (*image.RGBA, error) {
	return convertPipeWireFrameInto(nil, format, width, height, stride, src)
}

// convertPipeWireFrameInto decodes a raw PipeWire video buffer into dst when dimensions match,
// allocating a fresh *image.RGBA only when dst is nil or resized (avoids per-frame GC churn).
func convertPipeWireFrameInto(dst *image.RGBA, format, width, height, stride uint32, src []byte) (*image.RGBA, error) {
	if width == 0 || height == 0 || width > spaMaxVideoDim || height > spaMaxVideoDim {
		return nil, fmt.Errorf("%w: invalid dimensions %dx%d", errInvalidPWFormat, width, height)
	}
	if uint64(width)*uint64(height) > spaMaxFramePixels {
		return nil, fmt.Errorf("%w: frame pixel count exceeds 8K cap", errInvalidPWFormat)
	}
	bpp, ok := pipeWireBytesPerPixel(format)
	if !ok {
		return nil, fmt.Errorf("%w: unsupported format id %d", errInvalidPWFormat, format)
	}
	minRow := uint64(width) * uint64(bpp)
	if uint64(stride) < minRow {
		return nil, fmt.Errorf("%w: stride %d < min row bytes %d", errInvalidPWFormat, stride, minRow)
	}
	required := uint64(height-1)*uint64(stride) + minRow
	if uint64(len(src)) < required {
		return nil, fmt.Errorf("%w: source length %d < required %d", errInvalidPWFormat, len(src), required)
	}

	w := int(width)
	h := int(height)
	st := int(stride)
	img := dst
	if img == nil || img.Bounds().Min.X != 0 || img.Bounds().Min.Y != 0 || img.Bounds().Dx() != w || img.Bounds().Dy() != h || img.Stride != w*4 || len(img.Pix) < w*h*4 {
		img = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	dstPix := img.Pix
	dstStride := img.Stride

	switch format {
	case spaVideoFormatRGBx, spaVideoFormatRGBA:
		for y := 0; y < h; y++ {
			sRow := src[y*st:]
			dRow := dstPix[y*dstStride:]
			for x := 0; x < w; x++ {
				i := x * 4
				dRow[i+0] = sRow[i+0]
				dRow[i+1] = sRow[i+1]
				dRow[i+2] = sRow[i+2]
				dRow[i+3] = 255
			}
		}
	case spaVideoFormatBGRx, spaVideoFormatBGRA:
		for y := 0; y < h; y++ {
			sRow := src[y*st:]
			dRow := dstPix[y*dstStride:]
			for x := 0; x < w; x++ {
				i := x * 4
				dRow[i+0] = sRow[i+2]
				dRow[i+1] = sRow[i+1]
				dRow[i+2] = sRow[i+0]
				dRow[i+3] = 255
			}
		}
	case spaVideoFormatRGB:
		for y := 0; y < h; y++ {
			sRow := src[y*st:]
			dRow := dstPix[y*dstStride:]
			for x := 0; x < w; x++ {
				si := x * 3
				di := x * 4
				dRow[di+0] = sRow[si+0]
				dRow[di+1] = sRow[si+1]
				dRow[di+2] = sRow[si+2]
				dRow[di+3] = 255
			}
		}
	case spaVideoFormatBGR:
		for y := 0; y < h; y++ {
			sRow := src[y*st:]
			dRow := dstPix[y*dstStride:]
			for x := 0; x < w; x++ {
				si := x * 3
				di := x * 4
				dRow[di+0] = sRow[si+2]
				dRow[di+1] = sRow[si+1]
				dRow[di+2] = sRow[si+0]
				dRow[di+3] = 255
			}
		}
	}
	return img, nil
}
