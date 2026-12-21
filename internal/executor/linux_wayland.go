//go:build linux

package executor

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/unix"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	wlDisplayObjID  uint32 = 1
	wlRegistryObjID uint32 = 2

	wlDisplayOpSync        uint16 = 0
	wlDisplayOpGetRegistry uint16 = 1
	wlDisplayEvError       uint16 = 0

	wlRegistryOpBind   uint16 = 0
	wlRegistryEvGlobal uint16 = 0

	wlCallbackEvDone uint16 = 0

	wlOutputEvGeometry uint16 = 0
	wlOutputEvMode     uint16 = 1
	wlOutputEvScale    uint16 = 3
	wlOutputModeCurr   uint32 = 1

	// zwlr_virtual_pointer_manager_v1 & zwlr_virtual_pointer_v1
	zwlrVPtrMgrOpCreate uint16 = 0
	zwlrVPtrOpMotionAbs uint16 = 1
	zwlrVPtrOpButton    uint16 = 2
	zwlrVPtrOpAxis      uint16 = 3
	zwlrVPtrOpFrame     uint16 = 4

	// zwp_virtual_keyboard_manager_v1 & zwp_virtual_keyboard_v1
	zwpVKbdMgrOpCreate uint16 = 0
	zwpVKbdOpKeymap    uint16 = 0
	zwpVKbdOpKey       uint16 = 1
	zwpVKbdOpModifiers uint16 = 2

	wlKeymapFormatXKBV1 uint32 = 1
	wlAxisVertical      uint32 = 0
	wlAxisHorizontal    uint32 = 1

	linuxBtnLeft   uint32 = 0x110
	linuxBtnRight  uint32 = 0x111
	linuxBtnMiddle uint32 = 0x112
)

var errWaylandVirtualInputUnsupported = errors.New("executor: wayland compositor does not advertise virtual pointer/keyboard protocols")

type wlOutputGeom struct {
	x, y      int32
	width     int32
	height    int32
	scale     int32
	transform int32
}

type wlGlobal struct {
	name    uint32
	iface   string
	version uint32
}

type keymapMode uint8

const (
	keymapNone keymapMode = iota
	keymapStandardUS
	keymapUnicodeBatch
)

type waylandVirtualBackend struct {
	mu      sync.Mutex
	conn    *net.UnixConn
	nextID  uint32
	seatID  uint32
	vPtrID  uint32
	vKbdID  uint32
	outputs map[uint32]*wlOutputGeom

	minX, minY     float64
	totalW, totalH float64
	mode           keymapMode
	startTime      time.Time
}

func resolveWaylandSocketPath() (string, error) {
	wlDisp := strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY"))
	if wlDisp == "" {
		return "", errors.New("executor: WAYLAND_DISPLAY is unset")
	}
	if filepath.IsAbs(wlDisp) {
		return wlDisp, nil
	}
	xdg := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR"))
	if xdg == "" {
		return "", errors.New("executor: XDG_RUNTIME_DIR is unset")
	}
	return filepath.Join(xdg, wlDisp), nil
}

func dialWaylandVirtualBackend(ctx context.Context, sockPath string) (*waylandVirtualBackend, error) {
	timeout := 2 * time.Second
	if dl, ok := ctx.Deadline(); ok {
		if rem := time.Until(dl); rem < timeout {
			timeout = rem
		}
	}
	if timeout <= 0 {
		return nil, context.DeadlineExceeded
	}
	dialer := net.Dialer{Timeout: timeout}
	rawConn, err := dialer.DialContext(ctx, "unix", sockPath)
	if err != nil {
		return nil, err
	}
	uConn, ok := rawConn.(*net.UnixConn)
	if !ok {
		_ = rawConn.Close()
		return nil, errors.New("executor: wayland connection is not a UnixConn")
	}
	b := &waylandVirtualBackend{
		conn:      uConn,
		nextID:    3,
		outputs:   make(map[uint32]*wlOutputGeom),
		totalW:    1920,
		totalH:    1080,
		startTime: time.Now(),
	}
	if err := b.handshakeLocked(ctx); err != nil {
		_ = uConn.Close()
		return nil, err
	}
	return b, nil
}

func (b *waylandVirtualBackend) name() string { return "wayland-wlr-virtual-input" }

func (b *waylandVirtualBackend) allocID() uint32 {
	id := b.nextID
	b.nextID++
	return id
}

func (b *waylandVirtualBackend) timeMS() uint32 {
	return uint32(time.Since(b.startTime).Milliseconds())
}

func (b *waylandVirtualBackend) handshakeLocked(ctx context.Context) error {
	_ = b.conn.SetDeadline(time.Now().Add(2 * time.Second))
	defer func() { _ = b.conn.SetDeadline(time.Time{}) }()

	if err := wlSendMsg(b.conn, wlDisplayObjID, wlDisplayOpGetRegistry, wlUint32(wlRegistryObjID)); err != nil {
		return err
	}
	sync1 := b.allocID()
	if err := wlSendMsg(b.conn, wlDisplayObjID, wlDisplayOpSync, wlUint32(sync1)); err != nil {
		return err
	}

	var seatG, vPtrMgrG, vKbdMgrG *wlGlobal
	var outputGlobals []wlGlobal

	for i := 0; i < 4096; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		objID, opcode, payload, err := wlRecvMsg(b.conn)
		if err != nil {
			return err
		}
		if objID == wlDisplayObjID && opcode == wlDisplayEvError {
			msg, _, _ := wlReadString(payload, 8)
			return fmt.Errorf("executor: wayland protocol error: %s", msg)
		}
		if objID == wlRegistryObjID && opcode == wlRegistryEvGlobal && len(payload) >= 8 {
			name := binary.LittleEndian.Uint32(payload[0:4])
			iface, next, ok := wlReadString(payload, 4)
			if !ok || next+4 > len(payload) {
				continue
			}
			ver := binary.LittleEndian.Uint32(payload[next : next+4])
			g := wlGlobal{name: name, iface: iface, version: ver}
			switch iface {
			case "wl_seat":
				if seatG == nil {
					if g.version > 7 {
						g.version = 7
					}
					gg := g
					seatG = &gg
				}
			case "zwlr_virtual_pointer_manager_v1":
				if vPtrMgrG == nil {
					if g.version > 2 {
						g.version = 2
					}
					gg := g
					vPtrMgrG = &gg
				}
			case "zwp_virtual_keyboard_manager_v1":
				if vKbdMgrG == nil {
					if g.version > 1 {
						g.version = 1
					}
					gg := g
					vKbdMgrG = &gg
				}
			case "wl_output":
				if g.version > 4 {
					g.version = 4
				}
				outputGlobals = append(outputGlobals, g)
			}
			continue
		}
		if objID == sync1 && opcode == wlCallbackEvDone {
			break
		}
	}

	if seatG == nil || vPtrMgrG == nil || vKbdMgrG == nil {
		return errWaylandVirtualInputUnsupported
	}

	bind := func(g wlGlobal) (uint32, error) {
		id := b.allocID()
		var args []byte
		args = append(args, wlUint32(g.name)...)
		args = append(args, wlString(g.iface)...)
		args = append(args, wlUint32(g.version)...)
		args = append(args, wlUint32(id)...)
		return id, wlSendMsg(b.conn, wlRegistryObjID, wlRegistryOpBind, args)
	}

	var err error
	b.seatID, err = bind(*seatG)
	if err != nil {
		return err
	}
	vPtrMgrID, err := bind(*vPtrMgrG)
	if err != nil {
		return err
	}
	vKbdMgrID, err := bind(*vKbdMgrG)
	if err != nil {
		return err
	}
	for _, og := range outputGlobals {
		oid, bindErr := bind(og)
		if bindErr != nil {
			return bindErr
		}
		b.outputs[oid] = &wlOutputGeom{scale: 1}
	}

	b.vPtrID = b.allocID()
	var ptrArgs []byte
	ptrArgs = append(ptrArgs, wlUint32(b.seatID)...)
	ptrArgs = append(ptrArgs, wlUint32(b.vPtrID)...)
	if err := wlSendMsg(b.conn, vPtrMgrID, zwlrVPtrMgrOpCreate, ptrArgs); err != nil {
		return err
	}

	b.vKbdID = b.allocID()
	var kbdArgs []byte
	kbdArgs = append(kbdArgs, wlUint32(b.seatID)...)
	kbdArgs = append(kbdArgs, wlUint32(b.vKbdID)...)
	if err := wlSendMsg(b.conn, vKbdMgrID, zwpVKbdMgrOpCreate, kbdArgs); err != nil {
		return err
	}

	if err := b.roundtripLocked(ctx); err != nil {
		return err
	}
	b.recomputeDesktopBoundsLocked()
	return b.ensureStandardKeymapLocked(ctx)
}

func (b *waylandVirtualBackend) handleOutputEventLocked(objID uint32, opcode uint16, payload []byte) {
	st, ok := b.outputs[objID]
	if !ok {
		return
	}
	switch opcode {
	case wlOutputEvGeometry:
		if len(payload) >= 20 {
			st.x = int32(binary.LittleEndian.Uint32(payload[0:4]))
			st.y = int32(binary.LittleEndian.Uint32(payload[4:8]))
			_, next, ok1 := wlReadString(payload, 20)
			if ok1 {
				_, next2, ok2 := wlReadString(payload, next)
				if ok2 && next2+4 <= len(payload) {
					st.transform = int32(binary.LittleEndian.Uint32(payload[next2 : next2+4]))
				}
			}
		}
	case wlOutputEvMode:
		if len(payload) >= 12 {
			flags := binary.LittleEndian.Uint32(payload[0:4])
			if flags&wlOutputModeCurr != 0 {
				st.width = int32(binary.LittleEndian.Uint32(payload[4:8]))
				st.height = int32(binary.LittleEndian.Uint32(payload[8:12]))
			}
		}
	case wlOutputEvScale:
		if len(payload) >= 4 {
			if sc := int32(binary.LittleEndian.Uint32(payload[0:4])); sc >= 1 {
				st.scale = sc
			}
		}
	}
}

func (b *waylandVirtualBackend) recomputeDesktopBoundsLocked() {
	first := true
	var minX, minY, maxX, maxY float64
	for _, st := range b.outputs {
		if st == nil || st.width <= 0 || st.height <= 0 {
			continue
		}
		sc := float64(st.scale)
		if sc < 1 {
			sc = 1
		}
		lw := float64(st.width) / sc
		lh := float64(st.height) / sc
		switch st.transform {
		case 1, 3, 5, 7:
			lw, lh = lh, lw
		}
		x0 := float64(st.x)
		y0 := float64(st.y)
		x1 := x0 + lw
		y1 := y0 + lh
		if first {
			minX, minY, maxX, maxY = x0, y0, x1, y1
			first = false
		} else {
			if x0 < minX {
				minX = x0
			}
			if y0 < minY {
				minY = y0
			}
			if x1 > maxX {
				maxX = x1
			}
			if y1 > maxY {
				maxY = y1
			}
		}
	}
	if !first && maxX-minX > 1 && maxY-minY > 1 {
		b.minX = minX
		b.minY = minY
		b.totalW = maxX - minX
		b.totalH = maxY - minY
	}
}

func (b *waylandVirtualBackend) roundtripLocked(ctx context.Context) error {
	deadline := time.Now().Add(2 * time.Second)
	if ctx != nil {
		if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
			deadline = dl
		}
	}
	_ = b.conn.SetDeadline(deadline)
	defer func() { _ = b.conn.SetDeadline(time.Time{}) }()

	cbID := b.allocID()
	if err := wlSendMsg(b.conn, wlDisplayObjID, wlDisplayOpSync, wlUint32(cbID)); err != nil {
		return err
	}
	for i := 0; i < 4096; i++ {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		objID, opcode, payload, err := wlRecvMsg(b.conn)
		if err != nil {
			return err
		}
		if objID == wlDisplayObjID && opcode == wlDisplayEvError {
			msg, _, _ := wlReadString(payload, 8)
			return fmt.Errorf("executor: wayland protocol error: %s", msg)
		}
		if objID == cbID && opcode == wlCallbackEvDone {
			return nil
		}
		b.handleOutputEventLocked(objID, opcode, payload)
	}
	return errors.New("executor: wayland roundtrip exceeded message limit")
}

func (b *waylandVirtualBackend) sendKeymapLocked(keymapBytes []byte) error {
	fd, err := unix.MemfdCreate("dive-xkb", unix.MFD_CLOEXEC)
	if err != nil {
		return fmt.Errorf("executor: wayland memfd_create: %w", err)
	}
	defer func() { _ = unix.Close(fd) }()

	written := 0
	for written < len(keymapBytes) {
		n, wErr := unix.Write(fd, keymapBytes[written:])
		if wErr != nil {
			return fmt.Errorf("executor: wayland memfd write: %w", wErr)
		}
		written += n
	}
	if _, err := unix.Seek(fd, 0, io.SeekStart); err != nil {
		return fmt.Errorf("executor: wayland memfd seek: %w", err)
	}

	// Wayland wire format omits fd arguments from the message body; the fd travels strictly via SCM_RIGHTS.
	var payload [8]byte
	binary.LittleEndian.PutUint32(payload[0:4], wlKeymapFormatXKBV1)
	binary.LittleEndian.PutUint32(payload[4:8], uint32(len(keymapBytes)))
	return wlSendMsgFD(b.conn, b.vKbdID, zwpVKbdOpKeymap, payload[:], fd)
}

func (b *waylandVirtualBackend) ensureStandardKeymapLocked(ctx context.Context) error {
	if b.mode == keymapStandardUS {
		return nil
	}
	if err := b.sendKeymapLocked(buildStandardUSXKBKeymap()); err != nil {
		return err
	}
	b.mode = keymapStandardUS
	return b.roundtripLocked(ctx)
}

func (b *waylandVirtualBackend) moveAbs(ctx context.Context, pt domain.Point) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.moveAbsLocked(ctx, pt)
}

func (b *waylandVirtualBackend) moveAbsLocked(_ context.Context, pt domain.Point) error {
	if !isFinite(pt.X) || !isFinite(pt.Y) {
		return errors.New("executor: non-finite wayland coordinates")
	}
	w := b.totalW
	h := b.totalH
	if w < 1 {
		w = 1920
	}
	if h < 1 {
		h = 1080
	}
	rx := math.Round(pt.X - b.minX)
	ry := math.Round(pt.Y - b.minY)
	if rx < 0 {
		rx = 0
	} else if rx > w-1 {
		rx = w - 1
	}
	if ry < 0 {
		ry = 0
	} else if ry > h-1 {
		ry = h - 1
	}
	var payload [20]byte
	binary.LittleEndian.PutUint32(payload[0:4], b.timeMS())
	binary.LittleEndian.PutUint32(payload[4:8], uint32(rx))
	binary.LittleEndian.PutUint32(payload[8:12], uint32(ry))
	binary.LittleEndian.PutUint32(payload[12:16], uint32(math.Round(w)))
	binary.LittleEndian.PutUint32(payload[16:20], uint32(math.Round(h)))
	if err := wlSendMsg(b.conn, b.vPtrID, zwlrVPtrOpMotionAbs, payload[:]); err != nil {
		return err
	}
	return wlSendMsg(b.conn, b.vPtrID, zwlrVPtrOpFrame, nil)
}

func (b *waylandVirtualBackend) mouseButton(button string, pressed bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	var payload [12]byte
	binary.LittleEndian.PutUint32(payload[0:4], b.timeMS())
	binary.LittleEndian.PutUint32(payload[4:8], linuxButtonCode(button))
	state := uint32(0)
	if pressed {
		state = 1
	}
	binary.LittleEndian.PutUint32(payload[8:12], state)
	if err := wlSendMsg(b.conn, b.vPtrID, zwlrVPtrOpButton, payload[:]); err != nil {
		return err
	}
	return wlSendMsg(b.conn, b.vPtrID, zwlrVPtrOpFrame, nil)
}

func (b *waylandVirtualBackend) scroll(dx, dy float64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	sent := false
	// Match macOS/Windows sign convention: positive DeltaY scrolls UP (Wayland negative vertical axis).
	if dy != 0 {
		var payload [12]byte
		binary.LittleEndian.PutUint32(payload[0:4], b.timeMS())
		binary.LittleEndian.PutUint32(payload[4:8], wlAxisVertical)
		binary.LittleEndian.PutUint32(payload[8:12], uint32(wlFixedFromFloat(-dy*15.0)))
		if err := wlSendMsg(b.conn, b.vPtrID, zwlrVPtrOpAxis, payload[:]); err != nil {
			return err
		}
		sent = true
	}
	if dx != 0 {
		var payload [12]byte
		binary.LittleEndian.PutUint32(payload[0:4], b.timeMS())
		binary.LittleEndian.PutUint32(payload[4:8], wlAxisHorizontal)
		binary.LittleEndian.PutUint32(payload[8:12], uint32(wlFixedFromFloat(dx*15.0)))
		if err := wlSendMsg(b.conn, b.vPtrID, zwlrVPtrOpAxis, payload[:]); err != nil {
			return err
		}
		sent = true
	}
	if sent {
		return wlSendMsg(b.conn, b.vPtrID, zwlrVPtrOpFrame, nil)
	}
	return nil
}

func (b *waylandVirtualBackend) sendKeyLocked(evdev uint32, pressed bool) error {
	var payload [12]byte
	binary.LittleEndian.PutUint32(payload[0:4], b.timeMS())
	binary.LittleEndian.PutUint32(payload[4:8], evdev)
	state := uint32(0)
	if pressed {
		state = 1
	}
	binary.LittleEndian.PutUint32(payload[8:12], state)
	return wlSendMsg(b.conn, b.vKbdID, zwpVKbdOpKey, payload[:])
}

func (b *waylandVirtualBackend) sendModifiersLocked(depressed uint32) error {
	var payload [16]byte
	binary.LittleEndian.PutUint32(payload[0:4], depressed)
	return wlSendMsg(b.conn, b.vKbdID, zwpVKbdOpModifiers, payload[:])
}

func (b *waylandVirtualBackend) keyPress(ctx context.Context, token string, pressed bool, modMask uint32) error {
	evdev, ok := linuxEvdevCode(token)
	if !ok {
		return fmt.Errorf("executor: unknown linux key %q", token)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.ensureStandardKeymapLocked(ctx); err != nil {
		return err
	}
	if err := b.sendKeyLocked(evdev, pressed); err != nil {
		return err
	}
	return b.sendModifiersLocked(modMask)
}

func (b *waylandVirtualBackend) typeText(ctx context.Context, text string) error {
	_, err := b.typeTextWithProgress(ctx, text)
	return err
}

func (b *waylandVirtualBackend) typeTextWithProgress(ctx context.Context, text string) (int, error) {
	u16Chunks := chunkUTF16PreserveSurrogates(strings.ReplaceAll(text, "\r\n", "\n"), 16)
	if len(u16Chunks) == 0 {
		return 0, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	if err := b.sendModifiersLocked(0); err != nil {
		return 0, err
	}
	dispatched := 0
	for _, u16Chunk := range u16Chunks {
		if err := ctx.Err(); err != nil {
			return dispatched, err
		}
		chunk := utf16.Decode(u16Chunk)
		distinct := make([]rune, 0, min(len(chunk), xkbUnicodeSlotCount))
		seen := make(map[rune]struct{}, min(len(chunk), xkbUnicodeSlotCount))
		for _, r := range chunk {
			if r == '\n' || r == '\r' || r == '\t' || r == ' ' {
				continue
			}
			if _, ok := seen[r]; !ok {
				if len(distinct) >= xkbUnicodeSlotCount {
					break
				}
				seen[r] = struct{}{}
				distinct = append(distinct, r)
			}
		}

		keymapBytes, evdevByRune := buildUnicodeXKBKeymap(distinct)
		if err := b.sendKeymapLocked(keymapBytes); err != nil {
			return dispatched, err
		}
		b.mode = keymapUnicodeBatch
		if err := b.roundtripLocked(ctx); err != nil {
			return dispatched, err
		}

		for i := 0; i < len(chunk); i++ {
			if err := ctx.Err(); err != nil {
				return dispatched, err
			}
			r := chunk[i]
			var evdev uint32
			switch r {
			case '\r':
				if i+1 < len(chunk) && chunk[i+1] == '\n' {
					dispatched++
					continue
				}
				evdev = 28 // KEY_ENTER
			case '\n':
				evdev = 28 // KEY_ENTER
			case '\t':
				evdev = 15 // KEY_TAB
			case ' ':
				evdev = 57 // KEY_SPACE
			default:
				var ok bool
				evdev, ok = evdevByRune[r]
				if !ok {
					continue
				}
			}
			if err := b.sendKeyLocked(evdev, true); err != nil {
				return dispatched, err
			}
			if err := b.sendKeyLocked(evdev, false); err != nil {
				return dispatched, err
			}
			dispatched++
		}
		if err := b.roundtripLocked(ctx); err != nil {
			return dispatched, err
		}
	}

	if err := b.ensureStandardKeymapLocked(ctx); err != nil {
		return dispatched, err
	}
	return dispatched, nil
}

func (b *waylandVirtualBackend) roundtrip(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.roundtripLocked(ctx)
}

func (b *waylandVirtualBackend) close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conn == nil {
		return nil
	}
	err := b.conn.Close()
	b.conn = nil
	return err
}

func linuxButtonCode(name string) uint32 {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "right":
		return linuxBtnRight
	case "middle":
		return linuxBtnMiddle
	default:
		return linuxBtnLeft
	}
}

func wlFixedFromFloat(v float64) int32 {
	return int32(math.Round(v * 256.0))
}

func wlUint32(v uint32) []byte {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	return b[:]
}

func wlString(s string) []byte {
	n := len(s) + 1
	padded := (n + 3) &^ 3
	out := make([]byte, 4+padded)
	binary.LittleEndian.PutUint32(out[0:4], uint32(n))
	copy(out[4:], s)
	return out
}

func wlReadString(buf []byte, off int) (string, int, bool) {
	if off < 0 || off+4 > len(buf) {
		return "", 0, false
	}
	n := int(binary.LittleEndian.Uint32(buf[off : off+4]))
	if n < 0 {
		return "", 0, false
	}
	padded := (n + 3) &^ 3
	end := off + 4 + padded
	if end > len(buf) {
		return "", 0, false
	}
	if n == 0 {
		return "", end, true
	}
	raw := buf[off+4 : off+4+n]
	if raw[len(raw)-1] == 0 {
		raw = raw[:len(raw)-1]
	}
	return string(raw), end, true
}

func wlSendMsg(w io.Writer, objID uint32, opcode uint16, payload []byte) error {
	size := 8 + len(payload)
	if size > 65535 {
		return errors.New("executor: wayland message too large")
	}
	hdr := make([]byte, size)
	binary.LittleEndian.PutUint32(hdr[0:4], objID)
	binary.LittleEndian.PutUint32(hdr[4:8], uint32(size)<<16|uint32(opcode))
	copy(hdr[8:], payload)
	_, err := w.Write(hdr)
	return err
}

func wlSendMsgFD(conn *net.UnixConn, objID uint32, opcode uint16, payload []byte, fd int) error {
	size := 8 + len(payload)
	if size > 65535 {
		return errors.New("executor: wayland fd message too large")
	}
	buf := make([]byte, size)
	binary.LittleEndian.PutUint32(buf[0:4], objID)
	binary.LittleEndian.PutUint32(buf[4:8], uint32(size)<<16|uint32(opcode))
	copy(buf[8:], payload)
	oob := unix.UnixRights(fd)
	n, _, err := conn.WriteMsgUnix(buf, oob, nil)
	if err != nil {
		return err
	}
	if n != len(buf) {
		return io.ErrShortWrite
	}
	return nil
}

func wlRecvMsg(r io.Reader) (objID uint32, opcode uint16, payload []byte, err error) {
	var hdr [8]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, 0, nil, err
	}
	objID = binary.LittleEndian.Uint32(hdr[0:4])
	sizeOp := binary.LittleEndian.Uint32(hdr[4:8])
	size := int(sizeOp >> 16)
	opcode = uint16(sizeOp & 0xffff)
	if size < 8 || size > 65536 {
		return 0, 0, nil, fmt.Errorf("executor: invalid wayland message size %d", size)
	}
	payload = make([]byte, size-8)
	if len(payload) > 0 {
		if _, err := io.ReadFull(r, payload); err != nil {
			return 0, 0, nil, err
		}
	}
	return objID, opcode, payload, nil
}
