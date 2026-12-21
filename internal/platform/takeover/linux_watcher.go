//go:build linux

package takeover

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	evdevEventSize = 24 // sizeof(struct input_event) on 64-bit Linux (amd64/arm64)

	evSyn uint16 = 0x00
	evKey uint16 = 0x01
	evRel uint16 = 0x02
	evAbs uint16 = 0x03

	synDropped uint16 = 3

	keyEsc     uint16 = 1
	btnMiscMin uint16 = 0x100 // BTN_MISC: codes 1..255 are real keyboard keys (KEY_ESC..KEY_MICMUTE et al.)

	btnMouseMin uint16 = 0x110 // BTN_LEFT / BTN_MOUSE
	btnMouseMax uint16 = 0x11f

	relX          uint16 = 0x00
	relY          uint16 = 0x01
	relHWheel     uint16 = 0x06
	relWheel      uint16 = 0x08
	relWheelHiRes uint16 = 0x0b
	relHWheelHi   uint16 = 0x0c

	absX           uint16 = 0x00
	absY           uint16 = 0x01
	absMTPositionX uint16 = 0x35
	absMTPositionY uint16 = 0x36

	linuxPollTimeoutMS = 200
)

// evdevDevice pairs an open /dev/input/event* FD with its probed physical input capabilities.
type evdevDevice struct {
	fd          int
	hasKeyboard bool
	hasPointer  bool
}

// eviocgbit computes Linux EVIOCGBIT(ev, len) = _IOC(_IOC_READ, 'E', 0x20+ev, len).
func eviocgbit(ev uint32, length uint32) uintptr {
	return uintptr((uint32(2) << 30) | (length << 16) | (uint32('E') << 8) | (0x20 + ev))
}

func bitIsSet(bits []byte, bit int) bool {
	if bit < 0 {
		return false
	}
	idx := bit / 8
	if idx >= len(bits) {
		return false
	}
	return bits[idx]&(1<<uint(bit%8)) != 0
}

// isEvdevSynDropped detects Linux SYN_DROPPED queue overflow notifications requiring fail-closed reset.
func isEvdevSynDropped(buf []byte) bool {
	if len(buf) < evdevEventSize {
		return false
	}
	evType := binary.LittleEndian.Uint16(buf[16:18])
	code := binary.LittleEndian.Uint16(buf[18:20])
	return evType == evSyn && code == synDropped
}

// classifyEvdevCapabilities separates real keyboard keys (1..255 below BTN_MISC) from mouse
// buttons (BTN_LEFT..0x11f) and pointer axes (REL_X/REL_Y or EV_ABS) so mice exposing EV_KEY
// are never misclassified as keyboards.
func classifyEvdevCapabilities(evBits, keyBits, relBits []byte, haveKeyBits, haveRelBits bool) (hasKeyboard, hasPointer bool) {
	if bitIsSet(evBits, int(evKey)) {
		if haveKeyBits {
			for code := 1; code < int(btnMiscMin); code++ {
				if bitIsSet(keyBits, code) {
					hasKeyboard = true
					break
				}
			}
			for code := int(btnMouseMin); code <= int(btnMouseMax); code++ {
				if bitIsSet(keyBits, code) {
					hasPointer = true
					break
				}
			}
		} else {
			hasKeyboard = true
		}
	}
	if bitIsSet(evBits, int(evAbs)) {
		hasPointer = true
	}
	if bitIsSet(evBits, int(evRel)) {
		if !haveRelBits || bitIsSet(relBits, int(relX)) || bitIsSet(relBits, int(relY)) {
			hasPointer = true
		}
	}
	return hasKeyboard, hasPointer
}

// parseEvdevEvent decodes a single 24-byte 64-bit Linux input_event record.
func parseEvdevEvent(buf []byte) (rawInputEvent, bool) {
	if len(buf) < evdevEventSize {
		return rawInputEvent{}, false
	}
	evType := binary.LittleEndian.Uint16(buf[16:18])
	code := binary.LittleEndian.Uint16(buf[18:20])
	value := int32(binary.LittleEndian.Uint32(buf[20:24]))

	switch evType {
	case evSyn:
		return rawInputEvent{}, false

	case evKey:
		if code == keyEsc {
			switch value {
			case 0:
				return rawInputEvent{kind: rawEscapeUp}, true
			case 1:
				return rawInputEvent{kind: rawEscapeDown, isRepeat: false, detail: "linux evdev Esc key"}, true
			case 2:
				return rawInputEvent{kind: rawEscapeDown, isRepeat: true, detail: "linux evdev Esc repeat"}, true
			}
			return rawInputEvent{}, false
		}
		if code >= btnMouseMin && code <= btnMouseMax {
			if value == 0 {
				return rawInputEvent{kind: rawMouseButtonUp}, true
			}
			if value == 1 {
				return rawInputEvent{kind: rawMouseClick, detail: "linux evdev physical mouse button"}, true
			}
			return rawInputEvent{}, false
		}
		if value != 1 {
			// Ignore key releases and key auto-repeat for non-Esc keys.
			return rawInputEvent{}, false
		}
		return rawInputEvent{kind: rawKeyDown, detail: "linux evdev physical key"}, true

	case evRel:
		switch code {
		case relX, relY:
			if value != 0 {
				return rawInputEvent{kind: rawPointerMove, detail: "linux evdev relative pointer move"}, true
			}
		case relWheel, relHWheel, relWheelHiRes, relHWheelHi:
			if value != 0 {
				return rawInputEvent{kind: rawMouseWheel, detail: "linux evdev physical scroll wheel"}, true
			}
		}

	case evAbs:
		switch code {
		case absX, absY, absMTPositionX, absMTPositionY:
			return rawInputEvent{kind: rawPointerMove, detail: "linux evdev absolute pointer move"}, true
		}
	}
	return rawInputEvent{}, false
}

type linuxRunner struct {
	devInputDir string
}

func newNativeRunner() nativeRunner {
	return &linuxRunner{devInputDir: "/dev/input"}
}

func evdevCaps(devs []evdevDevice) (anyKB, anyPtr bool) {
	for _, d := range devs {
		if d.hasKeyboard {
			anyKB = true
		}
		if d.hasPointer {
			anyPtr = true
		}
	}
	return anyKB, anyPtr
}

func activeEvdevCaps(devs []evdevDevice, pollFds []unix.PollFd) (anyKB, anyPtr bool) {
	for i, d := range devs {
		if i >= len(pollFds) || pollFds[i].Fd < 0 {
			continue
		}
		if d.hasKeyboard {
			anyKB = true
		}
		if d.hasPointer {
			anyPtr = true
		}
	}
	return anyKB, anyPtr
}

func (r *linuxRunner) Run(ctx context.Context, emit func(rawInputEvent), report func(monitorStatus)) error {
	dir := r.devInputDir
	if dir == "" {
		dir = "/dev/input"
	}
	// Strict fail-closed requirement (AGENTS.md §3.2): direct physical /dev/input/event* monitoring
	// covering BOTH at least one keyboard FD and at least one pointer FD is mandatory. Compositor IPC
	// cannot observe intra-window physical keystrokes, clicks, or scroll wheel events.
	devs := openEvdevDevices(dir)
	anyKB, anyPtr := evdevCaps(devs)
	if len(devs) > 0 && anyKB && anyPtr {
		defer func() {
			for _, d := range devs {
				_ = unix.Close(d.fd)
			}
		}()
		return r.runEvdevLoop(ctx, devs, emit, report)
	}
	for _, d := range devs {
		_ = unix.Close(d.fd)
	}

	return fmt.Errorf("%w: linux_input_monitoring_required (grant read access to /dev/input/event* via 'input' group)", ErrTakeoverUnsupported)
}

func openEvdevDevices(dir string) []evdevDevice {
	matches, err := filepath.Glob(filepath.Join(dir, "event*"))
	if err != nil || len(matches) == 0 {
		return nil
	}
	var devs []evdevDevice
	for _, path := range matches {
		fd, openErr := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if openErr != nil {
			continue
		}
		var evBits [8]byte
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), eviocgbit(0, uint32(len(evBits))), uintptr(unsafe.Pointer(&evBits[0])))
		if errno != 0 {
			_ = unix.Close(fd)
			continue
		}
		var keyBits [96]byte
		haveKeyBits := false
		if bitIsSet(evBits[:], int(evKey)) {
			_, _, kErrno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), eviocgbit(uint32(evKey), uint32(len(keyBits))), uintptr(unsafe.Pointer(&keyBits[0])))
			haveKeyBits = (kErrno == 0)
		}
		var relBits [8]byte
		haveRelBits := false
		if bitIsSet(evBits[:], int(evRel)) {
			_, _, rErrno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), eviocgbit(uint32(evRel), uint32(len(relBits))), uintptr(unsafe.Pointer(&relBits[0])))
			haveRelBits = (rErrno == 0)
		}
		devKbd, devPtr := classifyEvdevCapabilities(evBits[:], keyBits[:], relBits[:], haveKeyBits, haveRelBits)
		if !devKbd && !devPtr {
			_ = unix.Close(fd)
			continue
		}
		devs = append(devs, evdevDevice{
			fd:          fd,
			hasKeyboard: devKbd,
			hasPointer:  devPtr,
		})
	}
	return devs
}

func (r *linuxRunner) runEvdevLoop(ctx context.Context, devs []evdevDevice, emit func(rawInputEvent), report func(monitorStatus)) error {
	anyKB, anyPtr := evdevCaps(devs)
	if len(devs) == 0 || !anyKB || !anyPtr {
		report(monitorStatus{
			LoopAlive:            false,
			KeyboardMonitorValid: anyKB,
			PointerMonitorValid:  anyPtr,
			FaultReason:          "evdev keyboard and pointer monitoring required",
		})
		return fmt.Errorf("%w: linux_input_monitoring_required (grant read access to /dev/input/event* via 'input' group)", ErrTakeoverUnsupported)
	}

	pollFds := make([]unix.PollFd, len(devs))
	for i, d := range devs {
		pollFds[i] = unix.PollFd{Fd: int32(d.fd), Events: unix.POLLIN}
	}
	var buf [evdevEventSize * 16]byte
	report(monitorStatus{LoopAlive: true, KeyboardMonitorValid: true, PointerMonitorValid: true})

	for ctx.Err() == nil {
		nReady, err := unix.Poll(pollFds, linuxPollTimeoutMS)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			report(monitorStatus{LoopAlive: false, FaultReason: fmt.Sprintf("evdev poll failed: %v", err)})
			return fmt.Errorf("linux takeover: evdev poll failed: %w", err)
		}
		if nReady > 0 {
			for i := range pollFds {
				rev := pollFds[i].Revents
				if rev == 0 {
					continue
				}
				if rev&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 {
					// Device hot-unplugged or failed: mark inactive and re-evaluate per-capability coverage below.
					pollFds[i].Fd = -1
					continue
				}
				if rev&unix.POLLIN == 0 {
					continue
				}
				for {
					n, rErr := unix.Read(int(pollFds[i].Fd), buf[:])
					if n >= evdevEventSize {
						for off := 0; off+evdevEventSize <= n; off += evdevEventSize {
							chunk := buf[off : off+evdevEventSize]
							if isEvdevSynDropped(chunk) {
								report(monitorStatus{
									LoopAlive:            false,
									KeyboardMonitorValid: false,
									PointerMonitorValid:  false,
									FaultReason:          "evdev SYN_DROPPED queue overflow",
								})
								return errors.New("linux takeover: evdev SYN_DROPPED queue overflow")
							}
							if ev, ok := parseEvdevEvent(chunk); ok {
								emit(ev)
							}
						}
					}
					if rErr != nil {
						if errors.Is(rErr, unix.EAGAIN) || errors.Is(rErr, unix.EWOULDBLOCK) || errors.Is(rErr, unix.EINTR) {
							break
						}
						// Any fatal read error (including ENODEV/EIO/EBADF) invalidates this FD fail-closed.
						pollFds[i].Fd = -1
						break
					}
					if n == 0 {
						pollFds[i].Fd = -1
						break
					}
					if n < len(buf) {
						break
					}
				}
			}
		}
		anyKB, anyPtr = activeEvdevCaps(devs, pollFds)
		if !anyKB || !anyPtr {
			var fault string
			switch {
			case !anyKB && !anyPtr:
				fault = "all evdev input devices disconnected"
			case !anyKB:
				fault = "evdev keyboard monitoring lost"
			default:
				fault = "evdev pointer monitoring lost"
			}
			report(monitorStatus{
				LoopAlive:            false,
				KeyboardMonitorValid: anyKB,
				PointerMonitorValid:  anyPtr,
				FaultReason:          fault,
			})
			return fmt.Errorf("linux takeover: %s", fault)
		}
		report(monitorStatus{LoopAlive: true, KeyboardMonitorValid: true, PointerMonitorValid: true})
	}
	return ctx.Err()
}
