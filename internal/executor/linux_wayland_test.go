//go:build linux

package executor

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/web-casa/divemakeup/internal/domain"
)

type recordedWLMsg struct {
	objID   uint32
	opcode  uint16
	payload []byte
	keymap  string
}

type fakeWaylandServer struct {
	ln   *net.UnixListener
	sock string

	mu   sync.Mutex
	msgs []recordedWLMsg

	wg sync.WaitGroup
}

func startFakeWaylandServer(t *testing.T) *fakeWaylandServer {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "wayland-0")
	addr, err := net.ResolveUnixAddr("unix", sock)
	if err != nil {
		t.Fatalf("resolve unix addr: %v", err)
	}
	ln, err := net.ListenUnix("unix", addr)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	s := &fakeWaylandServer{ln: ln, sock: sock}
	s.wg.Add(1)
	go s.serve(t)
	t.Cleanup(func() {
		_ = ln.Close()
		s.wg.Wait()
	})
	return s
}

func wlRecvMsgWithFD(conn *net.UnixConn) (objID uint32, opcode uint16, payload []byte, fds []int, err error) {
	var hdr [8]byte
	oob := make([]byte, 128)
	n, oobn, _, _, rErr := conn.ReadMsgUnix(hdr[:], oob)
	if rErr != nil {
		return 0, 0, nil, nil, rErr
	}
	if n < 8 {
		return 0, 0, nil, nil, io.ErrUnexpectedEOF
	}
	if oobn > 0 {
		scms, pErr := unix.ParseSocketControlMessage(oob[:oobn])
		if pErr == nil {
			for _, scm := range scms {
				if parsed, uErr := unix.ParseUnixRights(&scm); uErr == nil {
					fds = append(fds, parsed...)
				}
			}
		}
	}
	objID = binary.LittleEndian.Uint32(hdr[0:4])
	sizeOp := binary.LittleEndian.Uint32(hdr[4:8])
	size := int(sizeOp >> 16)
	opcode = uint16(sizeOp & 0xffff)
	if size > 8 {
		payload = make([]byte, size-8)
		if _, err := io.ReadFull(conn, payload); err != nil {
			return 0, 0, nil, fds, err
		}
	}
	return objID, opcode, payload, fds, nil
}

func (s *fakeWaylandServer) serve(_ *testing.T) {
	defer s.wg.Done()
	conn, err := s.ln.AcceptUnix()
	if err != nil {
		return
	}
	defer conn.Close()

	var (
		regID     uint32
		outputID  uint32
		vPtrMgrID uint32
		vKbdMgrID uint32
		vPtrID    uint32
		vKbdID    uint32
	)
	boundNames := make(map[uint32]uint32)

	for {
		objID, opcode, payload, fds, err := wlRecvMsgWithFD(conn)
		if err != nil {
			for _, fd := range fds {
				_ = unix.Close(fd)
			}
			return
		}

		rec := recordedWLMsg{objID: objID, opcode: opcode, payload: append([]byte(nil), payload...)}
		if len(fds) > 0 {
			for _, fd := range fds {
				var buf [8192]byte
				if _, sErr := unix.Seek(fd, 0, io.SeekStart); sErr == nil {
					var all []byte
					for {
						n, rErr := unix.Read(fd, buf[:])
						if n > 0 {
							all = append(all, buf[:n]...)
						}
						if rErr != nil || n == 0 {
							break
						}
					}
					rec.keymap = string(all)
				}
				_ = unix.Close(fd)
			}
		}

		s.mu.Lock()
		s.msgs = append(s.msgs, rec)
		s.mu.Unlock()

		if objID == wlDisplayObjID && opcode == wlDisplayOpGetRegistry && len(payload) >= 4 {
			regID = binary.LittleEndian.Uint32(payload[0:4])
			emitGlobal := func(name uint32, iface string, ver uint32) {
				var p []byte
				p = append(p, wlUint32(name)...)
				p = append(p, wlString(iface)...)
				p = append(p, wlUint32(ver)...)
				_ = wlSendMsg(conn, regID, wlRegistryEvGlobal, p)
			}
			emitGlobal(1, "wl_seat", 7)
			emitGlobal(2, "wl_output", 4)
			emitGlobal(3, "zwlr_virtual_pointer_manager_v1", 2)
			emitGlobal(4, "zwp_virtual_keyboard_manager_v1", 1)
			continue
		}

		if objID == wlDisplayObjID && opcode == wlDisplayOpSync && len(payload) >= 4 {
			cbID := binary.LittleEndian.Uint32(payload[0:4])
			if outputID != 0 {
				var geom []byte
				geom = append(geom, wlUint32(0)...) // x
				geom = append(geom, wlUint32(0)...) // y
				geom = append(geom, wlUint32(500)...)
				geom = append(geom, wlUint32(300)...)
				geom = append(geom, wlUint32(0)...)
				geom = append(geom, wlString("FakeMake")...)
				geom = append(geom, wlString("FakeModel")...)
				geom = append(geom, wlUint32(0)...)
				_ = wlSendMsg(conn, outputID, wlOutputEvGeometry, geom)

				var mode []byte
				mode = append(mode, wlUint32(wlOutputModeCurr)...)
				mode = append(mode, wlUint32(1920)...)
				mode = append(mode, wlUint32(1080)...)
				mode = append(mode, wlUint32(60000)...)
				_ = wlSendMsg(conn, outputID, wlOutputEvMode, mode)
				outputID = 0 // send once
			}
			_ = wlSendMsg(conn, cbID, wlCallbackEvDone, wlUint32(0))
			continue
		}

		if objID == regID && opcode == wlRegistryOpBind && len(payload) >= 12 {
			name := binary.LittleEndian.Uint32(payload[0:4])
			iface, next, ok := wlReadString(payload, 4)
			if ok && next+8 <= len(payload) {
				newID := binary.LittleEndian.Uint32(payload[next+4 : next+8])
				boundNames[newID] = name
				switch iface {
				case "wl_output":
					outputID = newID
				case "zwlr_virtual_pointer_manager_v1":
					vPtrMgrID = newID
				case "zwp_virtual_keyboard_manager_v1":
					vKbdMgrID = newID
				}
			}
			continue
		}

		if objID == vPtrMgrID && opcode == zwlrVPtrMgrOpCreate && len(payload) >= 8 {
			vPtrID = binary.LittleEndian.Uint32(payload[4:8])
			continue
		}
		if objID == vKbdMgrID && opcode == zwpVKbdMgrOpCreate && len(payload) >= 8 {
			vKbdID = binary.LittleEndian.Uint32(payload[4:8])
			continue
		}
		_ = vPtrID
		_ = vKbdID
		_ = boundNames
	}
}

func TestLinuxWaylandVirtualInputProtocolAndUnicode(t *testing.T) {
	srv := startFakeWaylandServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wl, err := dialWaylandVirtualBackend(ctx, srv.sock)
	if err != nil {
		t.Fatalf("dialWaylandVirtualBackend: %v", err)
	}
	defer func() { _ = wl.close() }()

	exec := newLinuxExecutorWithBackend(Options{StepIntervalOverride: time.Millisecond}, wl)

	// 1. Click should send motion_absolute + button press/release + frame.
	out, err := exec.Execute(ctx, domain.Action{
		Kind:        domain.ActionClick,
		TargetPoint: domain.Point{X: 640, Y: 360},
		Speed:       domain.SpeedFast,
	})
	if err != nil || out != domain.OutcomeSubmitted {
		t.Fatalf("click failed: out=%v err=%v", out, err)
	}

	// 2. Unicode text should transmit memfd XKB keymap over SCM_RIGHTS with U4F60/U597D ("你好").
	out, err = exec.Execute(ctx, domain.Action{
		Kind: domain.ActionText,
		Text: "Hello 你好",
	})
	if err != nil || out != domain.OutcomeSubmitted {
		t.Fatalf("unicode text failed: out=%v err=%v", out, err)
	}

	// 3. Held hotkey + ReleaseKey + ReleaseButton should complete roundtrip cleanly.
	out, err = exec.Execute(ctx, domain.Action{
		Kind: domain.ActionHotkey,
		Keys: []string{"ctrl", "c"},
		Hold: true,
	})
	if err != nil || out != domain.OutcomeSubmitted {
		t.Fatalf("hold hotkey failed: out=%v err=%v", out, err)
	}
	if exec.tracker.HeldCount() != 2 {
		t.Fatalf("expected 2 held keys tracked, got %d", exec.tracker.HeldCount())
	}
	if err := exec.ReleaseKey("ctrl"); err != nil {
		t.Fatalf("ReleaseKey ctrl: %v", err)
	}
	if exec.tracker.HeldCount() != 1 {
		t.Fatalf("expected 1 held key remaining after releasing ctrl, got %d", exec.tracker.HeldCount())
	}
	if err := exec.ReleaseKey("c"); err != nil {
		t.Fatalf("ReleaseKey c: %v", err)
	}
	if exec.tracker.HeldCount() != 0 {
		t.Fatalf("expected 0 held keys remaining, got %d", exec.tracker.HeldCount())
	}
	if err := exec.ReleaseButton("left"); err != nil {
		t.Fatalf("ReleaseButton left: %v", err)
	}

	// Validate recorded Wayland wire protocol messages.
	srv.mu.Lock()
	msgs := append([]recordedWLMsg(nil), srv.msgs...)
	srv.mu.Unlock()

	var (
		sawMotionAbs  bool
		sawBtnDown    bool
		sawBtnUp      bool
		sawFrame      bool
		sawStdKeymap  bool
		sawUnicodeMap bool
		sawKeyEvent   bool
	)
	for _, m := range msgs {
		if m.objID == wl.vPtrID {
			switch m.opcode {
			case zwlrVPtrOpMotionAbs:
				if len(m.payload) == 20 {
					ew := binary.LittleEndian.Uint32(m.payload[12:16])
					eh := binary.LittleEndian.Uint32(m.payload[16:20])
					if ew == 1920 && eh == 1080 {
						sawMotionAbs = true
					}
				}
			case zwlrVPtrOpButton:
				if len(m.payload) == 12 {
					btn := binary.LittleEndian.Uint32(m.payload[4:8])
					state := binary.LittleEndian.Uint32(m.payload[8:12])
					if btn == linuxBtnLeft && state == 1 {
						sawBtnDown = true
					}
					if btn == linuxBtnLeft && state == 0 {
						sawBtnUp = true
					}
				}
			case zwlrVPtrOpFrame:
				sawFrame = true
			}
		}
		if m.objID == wl.vKbdID {
			switch m.opcode {
			case zwpVKbdOpKeymap:
				if strings.Contains(m.keymap, "key <AC01> { [ a, A ] }") && strings.HasSuffix(m.keymap, "\x00") {
					sawStdKeymap = true
				}
				if strings.Contains(m.keymap, "U4F60") && strings.Contains(m.keymap, "U597D") && strings.HasSuffix(m.keymap, "\x00") {
					sawUnicodeMap = true
				}
			case zwpVKbdOpKey:
				sawKeyEvent = true
			}
		}
	}
	if !sawMotionAbs || !sawBtnDown || !sawBtnUp || !sawFrame {
		t.Fatalf("missing pointer events: motion=%v down=%v up=%v frame=%v", sawMotionAbs, sawBtnDown, sawBtnUp, sawFrame)
	}
	if !sawStdKeymap || !sawUnicodeMap || !sawKeyEvent {
		t.Fatalf("missing keyboard events: stdMap=%v unicodeMap=%v keyEv=%v", sawStdKeymap, sawUnicodeMap, sawKeyEvent)
	}
}

func TestLinuxOpenURLValidationRejectsUnsafeSchemes(t *testing.T) {
	exec := newLinuxExecutorWithBackend(Options{}, nil)
	for _, bad := range []string{"file:///etc/passwd", "javascript:alert(1)", "--help"} {
		out, err := exec.Execute(context.Background(), domain.Action{Kind: domain.ActionOpenURL, Text: bad})
		if out != domain.OutcomeRejected || !errors.Is(err, domain.ErrInvalidOpenURL) {
			t.Fatalf("open_url %q: want Rejected/ErrInvalidOpenURL, got %v / %v", bad, out, err)
		}
	}
}

func TestParseX11Display(t *testing.T) {
	netw, addr, num, err := parseX11Display(":0.0")
	if err != nil || netw != "unix" || addr != "/tmp/.X11-unix/X0" || num != "0" {
		t.Fatalf("unexpected unix parse: %s %s %s %v", netw, addr, num, err)
	}
	netw, addr, num, err = parseX11Display("127.0.0.1:2")
	if err != nil || netw != "tcp" || addr != "127.0.0.1:6002" || num != "2" {
		t.Fatalf("unexpected tcp parse: %s %s %s %v", netw, addr, num, err)
	}
}
