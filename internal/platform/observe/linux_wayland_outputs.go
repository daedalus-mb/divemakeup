//go:build linux

package observe

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	wlDisplayID        uint32 = 1
	wlRegistryID       uint32 = 2
	wlDisplaySyncOp    uint16 = 0
	wlDisplayGetRegOp  uint16 = 1
	wlDisplayEvError   uint16 = 0
	wlRegistryBindOp   uint16 = 0
	wlRegistryEvGlobal uint16 = 0
	wlCallbackEvDone   uint16 = 0
	wlOutputEvGeometry uint16 = 0
	wlOutputEvMode     uint16 = 1
	wlOutputEvDone     uint16 = 2
	wlOutputEvScale    uint16 = 3
	wlOutputEvName     uint16 = 4
	wlOutputModeCurr   uint32 = 1
)

type wlOutputState struct {
	name      string
	model     string
	x, y      int32
	width     int32
	height    int32
	scale     int32
	transform int32
}

// enumerateWaylandOutputs performs a minimal pure-Go Wayland wire handshake on
// $XDG_RUNTIME_DIR/$WAYLAND_DISPLAY to list wl_output geometries before a Portal session starts.
func enumerateWaylandOutputs(ctx context.Context) ([]domain.DisplayInfo, error) {
	wlDisp := strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY"))
	if wlDisp == "" {
		return nil, errors.New("observe: WAYLAND_DISPLAY is unset")
	}
	sockPath := wlDisp
	if !filepath.IsAbs(sockPath) {
		xdgRuntime := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR"))
		if xdgRuntime == "" {
			return nil, errors.New("observe: XDG_RUNTIME_DIR is unset")
		}
		sockPath = filepath.Join(xdgRuntime, wlDisp)
	}

	timeout := 500 * time.Millisecond
	if dl, ok := ctx.Deadline(); ok {
		if rem := time.Until(dl); rem < timeout {
			timeout = rem
		}
	}
	if timeout <= 0 {
		return nil, context.DeadlineExceeded
	}
	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "unix", sockPath)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	nextID := uint32(3)
	allocID := func() uint32 {
		id := nextID
		nextID++
		return id
	}

	if err := wlSendMsg(conn, wlDisplayID, wlDisplayGetRegOp, wlUint32(wlRegistryID)); err != nil {
		return nil, err
	}
	sync1 := allocID()
	if err := wlSendMsg(conn, wlDisplayID, wlDisplaySyncOp, wlUint32(sync1)); err != nil {
		return nil, err
	}

	type pendingGlobal struct {
		name    uint32
		version uint32
	}
	var pending []pendingGlobal
	outputs := make(map[uint32]*wlOutputState)
	var order []uint32
	sync2 := uint32(0)
	maxMsgs := 2048

	for i := 0; i < maxMsgs; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		objID, opcode, payload, err := wlRecvMsg(conn)
		if err != nil {
			return nil, err
		}
		switch objID {
		case wlDisplayID:
			if opcode == wlDisplayEvError {
				msg, _, _ := wlReadString(payload, 8)
				return nil, fmt.Errorf("observe: wayland protocol error: %s", msg)
			}
		case wlRegistryID:
			if opcode == wlRegistryEvGlobal && len(payload) >= 8 {
				name := binary.LittleEndian.Uint32(payload[0:4])
				iface, next, ok := wlReadString(payload, 4)
				if ok && next+4 <= len(payload) && iface == "wl_output" {
					ver := binary.LittleEndian.Uint32(payload[next : next+4])
					if ver > 4 {
						ver = 4
					}
					pending = append(pending, pendingGlobal{name: name, version: ver})
				}
			}
		case sync1:
			if opcode == wlCallbackEvDone {
				if len(pending) == 0 {
					return nil, nil
				}
				for _, g := range pending {
					outID := allocID()
					var args []byte
					args = append(args, wlUint32(g.name)...)
					args = append(args, wlString("wl_output")...)
					args = append(args, wlUint32(g.version)...)
					args = append(args, wlUint32(outID)...)
					if err := wlSendMsg(conn, wlRegistryID, wlRegistryBindOp, args); err != nil {
						return nil, err
					}
					outputs[outID] = &wlOutputState{scale: 1}
					order = append(order, outID)
				}
				sync2 = allocID()
				if err := wlSendMsg(conn, wlDisplayID, wlDisplaySyncOp, wlUint32(sync2)); err != nil {
					return nil, err
				}
			}
		case sync2:
			if sync2 != 0 && opcode == wlCallbackEvDone {
				var out []domain.DisplayInfo
				for _, id := range order {
					st := outputs[id]
					if st == nil || st.width <= 0 || st.height <= 0 {
						continue
					}
					scale := st.scale
					if scale < 1 {
						scale = 1
					}
					pw := float64(st.width)
					ph := float64(st.height)
					lw := pw / float64(scale)
					lh := ph / float64(scale)
					rot := 0
					switch st.transform {
					case 1, 5:
						rot = 90
						lw, lh = lh, lw
					case 2, 6:
						rot = 180
					case 3, 7:
						rot = 270
						lw, lh = lh, lw
					}
					name := st.name
					if name == "" {
						name = st.model
					}
					out = append(out, domain.DisplayInfo{
						Name:            name,
						PhysicalBounds:  domain.Rect{X: float64(st.x), Y: float64(st.y), Width: pw, Height: ph},
						LogicalBounds:   domain.Rect{X: float64(st.x), Y: float64(st.y), Width: lw, Height: lh},
						ScaleFactor:     float64(scale),
						RotationDegrees: rot,
					})
				}
				return canonicalizePrimaryFirst(out), nil
			}
		default:
			st, ok := outputs[objID]
			if !ok {
				continue
			}
			switch opcode {
			case wlOutputEvGeometry:
				if len(payload) >= 20 {
					st.x = int32(binary.LittleEndian.Uint32(payload[0:4]))
					st.y = int32(binary.LittleEndian.Uint32(payload[4:8]))
					_, next, ok1 := wlReadString(payload, 20)
					if ok1 {
						model, next2, ok2 := wlReadString(payload, next)
						if ok2 && next2+4 <= len(payload) {
							st.model = model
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
			case wlOutputEvName:
				if n, _, ok := wlReadString(payload, 0); ok {
					st.name = n
				}
			case wlOutputEvDone:
			}
		}
	}
	return nil, errors.New("observe: wayland output enumeration exceeded message limit")
}

func wlUint32(v uint32) []byte {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	return b[:]
}

func wlString(s string) []byte {
	n := len(s) + 1 // trailing NUL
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
		return errors.New("observe: wayland message too large")
	}
	hdr := make([]byte, size)
	binary.LittleEndian.PutUint32(hdr[0:4], objID)
	binary.LittleEndian.PutUint32(hdr[4:8], uint32(size)<<16|uint32(opcode))
	copy(hdr[8:], payload)
	_, err := w.Write(hdr)
	return err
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
		return 0, 0, nil, fmt.Errorf("observe: invalid wayland message size %d", size)
	}
	payload = make([]byte, size-8)
	if len(payload) > 0 {
		if _, err := io.ReadFull(r, payload); err != nil {
			return 0, 0, nil, err
		}
	}
	return objID, opcode, payload, nil
}
