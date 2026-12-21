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
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	x11OpGetInputFocus         uint8 = 43
	x11OpQueryExtension        uint8 = 98
	x11OpChangeKeyboardMapping uint8 = 100
	x11OpGetKeyboardMapping    uint8 = 101

	x11TestMinorFakeInput uint8 = 2

	x11TypeKeyPress      uint8 = 2
	x11TypeKeyRelease    uint8 = 3
	x11TypeButtonPress   uint8 = 4
	x11TypeButtonRelease uint8 = 5
	x11TypeMotionNotify  uint8 = 6
)

type x11KeySymInfo struct {
	keycode byte
	shift   bool
}

type x11TestBackend struct {
	mu           sync.Mutex
	conn         net.Conn
	root         uint32
	minKeycode   byte
	maxKeycode   byte
	xtestMajor   uint8
	keysymPerKey int
	keysymMap    map[uint32]x11KeySymInfo
	spareKeycode byte
	shiftKeycode byte
}

func parseX11Display(display string) (network, addr, dispNum string, err error) {
	d := strings.TrimSpace(display)
	if d == "" {
		return "", "", "", errors.New("executor: DISPLAY is unset")
	}
	colon := strings.LastIndexByte(d, ':')
	if colon < 0 {
		return "", "", "", fmt.Errorf("executor: invalid DISPLAY %q", display)
	}
	host := d[:colon]
	rest := d[colon+1:]
	if dot := strings.IndexByte(rest, '.'); dot >= 0 {
		rest = rest[:dot]
	}
	num, err := strconv.Atoi(rest)
	if err != nil || num < 0 || num > 65535 {
		return "", "", "", fmt.Errorf("executor: invalid DISPLAY number %q", display)
	}
	if host == "" || host == "unix" {
		return "unix", fmt.Sprintf("/tmp/.X11-unix/X%d", num), rest, nil
	}
	return "tcp", net.JoinHostPort(host, strconv.Itoa(6000+num)), rest, nil
}

func readXAuthorityCookie(dispNum string) (authName, authData []byte) {
	authFile := strings.TrimSpace(os.Getenv("XAUTHORITY"))
	if authFile == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return nil, nil
		}
		authFile = filepath.Join(home, ".Xauthority")
	}
	raw, err := os.ReadFile(authFile)
	if err != nil || len(raw) == 0 {
		return nil, nil
	}
	readCounted := func(off int) ([]byte, int, bool) {
		if off+2 > len(raw) {
			return nil, 0, false
		}
		n := int(binary.BigEndian.Uint16(raw[off : off+2]))
		off += 2
		if off+n > len(raw) {
			return nil, 0, false
		}
		return raw[off : off+n], off + n, true
	}
	off := 0
	for off+2 <= len(raw) {
		family := binary.BigEndian.Uint16(raw[off : off+2])
		off += 2
		_, off, ok := readCounted(off) // address
		if !ok {
			return nil, nil
		}
		number, nextOff, ok := readCounted(off)
		if !ok {
			return nil, nil
		}
		off = nextOff
		name, nextOff, ok := readCounted(off)
		if !ok {
			return nil, nil
		}
		off = nextOff
		data, nextOff, ok := readCounted(off)
		if !ok {
			return nil, nil
		}
		off = nextOff
		if (family == 256 || family == 0) && string(number) == dispNum && string(name) == "MIT-MAGIC-COOKIE-1" {
			return name, data
		}
	}
	return nil, nil
}

func dialX11TestBackend(ctx context.Context, display string) (*x11TestBackend, error) {
	network, addr, dispNum, err := parseX11Display(display)
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{Timeout: 2 * time.Second}
	conn, err := dialer.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	b := &x11TestBackend{conn: conn, keysymMap: make(map[uint32]x11KeySymInfo)}
	if err := b.handshakeLocked(ctx, dispNum); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return b, nil
}

func (b *x11TestBackend) name() string { return "x11-xtest" }

func x11Pad4(n int) int {
	return (4 - (n % 4)) % 4
}

func (b *x11TestBackend) handshakeLocked(_ context.Context, dispNum string) error {
	_ = b.conn.SetDeadline(time.Now().Add(2 * time.Second))
	defer func() { _ = b.conn.SetDeadline(time.Time{}) }()

	authName, authData := readXAuthorityCookie(dispNum)
	req := make([]byte, 12+len(authName)+x11Pad4(len(authName))+len(authData)+x11Pad4(len(authData)))
	req[0] = 'l' // little-endian
	binary.LittleEndian.PutUint16(req[2:4], 11)
	binary.LittleEndian.PutUint16(req[4:6], 0)
	binary.LittleEndian.PutUint16(req[6:8], uint16(len(authName)))
	binary.LittleEndian.PutUint16(req[8:10], uint16(len(authData)))
	off := 12
	copy(req[off:], authName)
	off += len(authName) + x11Pad4(len(authName))
	copy(req[off:], authData)
	if _, err := b.conn.Write(req); err != nil {
		return err
	}

	var hdr [8]byte
	if _, err := io.ReadFull(b.conn, hdr[:]); err != nil {
		return err
	}
	addLen := int(binary.LittleEndian.Uint16(hdr[6:8])) * 4
	body := make([]byte, addLen)
	if addLen > 0 {
		if _, err := io.ReadFull(b.conn, body); err != nil {
			return err
		}
	}
	if hdr[0] != 1 {
		return fmt.Errorf("executor: x11 setup failed (status=%d)", hdr[0])
	}
	if len(body) < 32 {
		return errors.New("executor: truncated x11 setup response")
	}
	vendorLen := int(binary.LittleEndian.Uint16(body[16:18]))
	numFormats := int(body[21])
	b.minKeycode = body[26]
	b.maxKeycode = body[27]
	screenOff := 32 + vendorLen + x11Pad4(vendorLen) + numFormats*8
	if screenOff+4 > len(body) {
		return errors.New("executor: truncated x11 root screen descriptor")
	}
	b.root = binary.LittleEndian.Uint32(body[screenOff : screenOff+4])

	// QueryExtension("XTEST")
	extName := "XTEST"
	qLen := 8 + len(extName) + x11Pad4(len(extName))
	qReq := make([]byte, qLen)
	qReq[0] = x11OpQueryExtension
	binary.LittleEndian.PutUint16(qReq[2:4], uint16(qLen/4))
	binary.LittleEndian.PutUint16(qReq[4:6], uint16(len(extName)))
	copy(qReq[8:], extName)
	if _, err := b.conn.Write(qReq); err != nil {
		return err
	}
	reply, err := b.readReplyLocked()
	if err != nil {
		return err
	}
	if reply[8] == 0 || reply[9] == 0 {
		return errors.New("executor: x11 server lacks XTEST extension")
	}
	b.xtestMajor = reply[9]

	return b.loadKeyboardMappingLocked()
}

func (b *x11TestBackend) readReplyLocked() ([]byte, error) {
	for {
		var pkt [32]byte
		if _, err := io.ReadFull(b.conn, pkt[:]); err != nil {
			return nil, err
		}
		if pkt[0] == 0 {
			return nil, fmt.Errorf("executor: x11 error code=%d major=%d minor=%d", pkt[1], pkt[10], binary.LittleEndian.Uint16(pkt[8:10]))
		}
		if pkt[0] != 1 {
			// Skip asynchronous X11 events.
			continue
		}
		extraBytes := int(binary.LittleEndian.Uint32(pkt[4:8])) * 4
		if extraBytes > 4*1024*1024 {
			return nil, errors.New("executor: oversized x11 reply")
		}
		out := make([]byte, 32+extraBytes)
		copy(out[:32], pkt[:])
		if extraBytes > 0 {
			if _, err := io.ReadFull(b.conn, out[32:]); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
}

func (b *x11TestBackend) loadKeyboardMappingLocked() error {
	count := int(b.maxKeycode) - int(b.minKeycode) + 1
	if count <= 0 || count > 248 {
		return errors.New("executor: invalid x11 keycode range")
	}
	var req [8]byte
	req[0] = x11OpGetKeyboardMapping
	binary.LittleEndian.PutUint16(req[2:4], 2)
	req[4] = b.minKeycode
	req[5] = byte(count)
	if _, err := b.conn.Write(req[:]); err != nil {
		return err
	}
	reply, err := b.readReplyLocked()
	if err != nil {
		return err
	}
	perKey := int(reply[1])
	if perKey <= 0 {
		return errors.New("executor: invalid x11 keysyms per keycode")
	}
	b.keysymPerKey = perKey
	data := reply[32:]
	for i := 0; i < count; i++ {
		kc := b.minKeycode + byte(i)
		baseOff := i * perKey * 4
		if baseOff+perKey*4 > len(data) {
			break
		}
		allZero := true
		for col := 0; col < perKey; col++ {
			ks := binary.LittleEndian.Uint32(data[baseOff+col*4 : baseOff+col*4+4])
			if ks == 0 {
				continue
			}
			allZero = false
			if ks == 0xFFE1 && b.shiftKeycode == 0 {
				b.shiftKeycode = kc
			}
			if _, exists := b.keysymMap[ks]; !exists && (col == 0 || col == 1) {
				b.keysymMap[ks] = x11KeySymInfo{keycode: kc, shift: col == 1}
			}
		}
		if allZero && b.spareKeycode == 0 && kc >= 120 {
			b.spareKeycode = kc
		}
	}
	if b.spareKeycode == 0 {
		b.spareKeycode = b.maxKeycode
	}
	return nil
}

func (b *x11TestBackend) sendFakeInputLocked(evType, detail byte, rootX, rootY int16) error {
	var pkt [36]byte
	pkt[0] = b.xtestMajor
	pkt[1] = x11TestMinorFakeInput
	binary.LittleEndian.PutUint16(pkt[2:4], 9)
	pkt[4] = evType
	pkt[5] = detail
	binary.LittleEndian.PutUint32(pkt[12:16], b.root)
	binary.LittleEndian.PutUint16(pkt[24:26], uint16(rootX))
	binary.LittleEndian.PutUint16(pkt[26:28], uint16(rootY))
	_, err := b.conn.Write(pkt[:])
	return err
}

func (b *x11TestBackend) remapKeycodeLocked(kc byte, ks uint32) error {
	perKey := b.keysymPerKey
	if perKey <= 0 {
		perKey = 1
	}
	reqLen := 8 + perKey*4
	req := make([]byte, reqLen)
	req[0] = x11OpChangeKeyboardMapping
	req[1] = 1 // keycodeCount
	binary.LittleEndian.PutUint16(req[2:4], uint16(reqLen/4))
	req[4] = kc
	req[5] = byte(perKey)
	binary.LittleEndian.PutUint32(req[8:12], ks)
	_, err := b.conn.Write(req)
	return err
}

func (b *x11TestBackend) roundtripLocked(ctx context.Context) error {
	deadline := time.Now().Add(2 * time.Second)
	if ctx != nil {
		if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
			deadline = dl
		}
	}
	_ = b.conn.SetDeadline(deadline)
	defer func() { _ = b.conn.SetDeadline(time.Time{}) }()
	var req [4]byte
	req[0] = x11OpGetInputFocus
	binary.LittleEndian.PutUint16(req[2:4], 1)
	if _, err := b.conn.Write(req[:]); err != nil {
		return err
	}
	_, err := b.readReplyLocked()
	return err
}

func (b *x11TestBackend) moveAbs(_ context.Context, pt domain.Point) error {
	if !isFinite(pt.X) || !isFinite(pt.Y) {
		return errors.New("executor: non-finite x11 coordinates")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	rx := int16(math.Round(pt.X))
	ry := int16(math.Round(pt.Y))
	return b.sendFakeInputLocked(x11TypeMotionNotify, 0, rx, ry)
}

func x11MouseButton(name string) byte {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "middle":
		return 2
	case "right":
		return 3
	default:
		return 1
	}
}

func (b *x11TestBackend) mouseButton(button string, pressed bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	evType := x11TypeButtonRelease
	if pressed {
		evType = x11TypeButtonPress
	}
	return b.sendFakeInputLocked(evType, x11MouseButton(button), 0, 0)
}

func (b *x11TestBackend) scroll(dx, dy float64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	pulse := func(btn byte, count int) error {
		for i := 0; i < count; i++ {
			if err := b.sendFakeInputLocked(x11TypeButtonPress, btn, 0, 0); err != nil {
				return err
			}
			if err := b.sendFakeInputLocked(x11TypeButtonRelease, btn, 0, 0); err != nil {
				return err
			}
		}
		return nil
	}
	if steps := int(math.Round(dy)); steps != 0 {
		btn := byte(4) // scroll up
		if steps < 0 {
			btn = 5 // scroll down
			steps = -steps
		}
		if err := pulse(btn, steps); err != nil {
			return err
		}
	}
	if steps := int(math.Round(dx)); steps != 0 {
		btn := byte(7) // scroll right
		if steps < 0 {
			btn = 6 // scroll left
			steps = -steps
		}
		if err := pulse(btn, steps); err != nil {
			return err
		}
	}
	return nil
}

func (b *x11TestBackend) keyPress(_ context.Context, token string, pressed bool, _ uint32) error {
	ks, ok := linuxTokenToKeysym(token)
	if !ok {
		return fmt.Errorf("executor: unknown x11 key %q", token)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	info, ok := b.keysymMap[ks]
	if !ok {
		return fmt.Errorf("executor: key %q (keysym 0x%x) not mapped in X11 keymap", token, ks)
	}
	evType := x11TypeKeyRelease
	if pressed {
		evType = x11TypeKeyPress
	}
	return b.sendFakeInputLocked(evType, info.keycode, 0, 0)
}

func (b *x11TestBackend) typeText(ctx context.Context, text string) error {
	_, err := b.typeTextWithProgress(ctx, text)
	return err
}

func (b *x11TestBackend) typeTextWithProgress(ctx context.Context, text string) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	remapped := false
	defer func() {
		if remapped && b.spareKeycode != 0 {
			_ = b.remapKeycodeLocked(b.spareKeycode, 0)
		}
	}()
	dispatched := 0
	for _, u16Chunk := range chunkUTF16PreserveSurrogates(strings.ReplaceAll(text, "\r\n", "\n"), 16) {
		if err := ctx.Err(); err != nil {
			return dispatched, err
		}
		runes := utf16.Decode(u16Chunk)
		for i := 0; i < len(runes); i++ {
			if err := ctx.Err(); err != nil {
				return dispatched, err
			}
			r := runes[i]
			if r == '\r' && i+1 < len(runes) && runes[i+1] == '\n' {
				dispatched++
				continue
			}
			ks, ok := runeToX11Keysym(r)
			if !ok {
				continue
			}
			info, mapped := b.keysymMap[ks]
			if !mapped && r >= 'A' && r <= 'Z' {
				if lower, okLower := b.keysymMap[uint32(r+0x20)]; okLower {
					info = x11KeySymInfo{keycode: lower.keycode, shift: true}
					mapped = true
				}
			}
			if mapped {
				if info.shift && b.shiftKeycode != 0 {
					if err := b.sendFakeInputLocked(x11TypeKeyPress, b.shiftKeycode, 0, 0); err != nil {
						return dispatched, err
					}
				}
				if err := b.sendFakeInputLocked(x11TypeKeyPress, info.keycode, 0, 0); err != nil {
					return dispatched, err
				}
				if err := b.sendFakeInputLocked(x11TypeKeyRelease, info.keycode, 0, 0); err != nil {
					return dispatched, err
				}
				if info.shift && b.shiftKeycode != 0 {
					if err := b.sendFakeInputLocked(x11TypeKeyRelease, b.shiftKeycode, 0, 0); err != nil {
						return dispatched, err
					}
				}
				dispatched++
				continue
			}
			if b.spareKeycode == 0 {
				continue
			}
			remapped = true
			if err := b.remapKeycodeLocked(b.spareKeycode, ks); err != nil {
				return dispatched, err
			}
			if err := b.roundtripLocked(ctx); err != nil {
				return dispatched, err
			}
			if err := b.sendFakeInputLocked(x11TypeKeyPress, b.spareKeycode, 0, 0); err != nil {
				return dispatched, err
			}
			if err := b.sendFakeInputLocked(x11TypeKeyRelease, b.spareKeycode, 0, 0); err != nil {
				return dispatched, err
			}
			dispatched++
		}
	}
	if err := b.roundtripLocked(ctx); err != nil {
		return dispatched, err
	}
	return dispatched, nil
}

func (b *x11TestBackend) roundtrip(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.roundtripLocked(ctx)
}

func (b *x11TestBackend) close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conn == nil {
		return nil
	}
	err := b.conn.Close()
	b.conn = nil
	return err
}
