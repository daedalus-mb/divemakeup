//go:build linux

package observe

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
)

func TestLinuxX11DisplaysActiveWindowAndCapture(t *testing.T) {
	dispEnv := strings.TrimSpace(os.Getenv("DISPLAY"))
	if dispEnv == "" {
		t.Skip("DISPLAY is unset; run under xvfb-run")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	b := newLinuxX11Backend()
	defer func() { _ = b.Close() }()

	displays, err := b.Displays(ctx)
	if err != nil {
		t.Fatalf("Displays failed: %v", err)
	}
	if len(displays) == 0 {
		t.Fatalf("expected at least 1 display")
	}
	if displays[0].ID != "0" || !displays[0].IsPrimary {
		t.Fatalf("expected primary canonical ID \"0\", got %+v", displays[0])
	}
	if !displays[0].PhysicalBounds.Valid() {
		t.Fatalf("invalid display bounds: %+v", displays[0].PhysicalBounds)
	}

	// 0. Clean empty Xvfb root (no viewable windows): ExclusionConfigured is honest.
	cleanFrames, err := b.CaptureDisplays(ctx, displays[:1], []int{os.Getpid()}, nil, nil)
	if err != nil {
		t.Fatalf("clean CaptureDisplays failed: %v", err)
	}
	if len(cleanFrames) != 1 || cleanFrames[0].Exclusion != privacy.ExclusionConfigured {
		t.Fatalf("expected ExclusionConfigured on empty root, got %+v", cleanFrames)
	}

	// 1. Paint a real solid magenta EWMH window via pure-Go X11 wire protocol (zero libX11 write symbols, zero exec).
	ownConn, err := dialAndCreateTestX11WindowOpts(dispEnv, 100, 80, 240, 160, 0x00ff00ff, uint32(os.Getpid()), "DiveOverlayTest", "dive-test", false, true)
	if err != nil {
		t.Fatalf("setup test X11 window failed: %v", err)
	}
	defer ownConn.Close()

	// 2. Also create an override-redirect floating window (NOT in _NET_CLIENT_LIST_STACKING or _NET_ACTIVE_WINDOW!).
	orConn, err := dialAndCreateTestX11WindowOpts(dispEnv, 460, 120, 180, 140, 0x00ff00ff, uint32(os.Getpid()), "DiveLiveBarOR", "dive-or", true, false)
	if err != nil {
		t.Fatalf("setup override-redirect X11 window failed: %v", err)
	}
	defer orConn.Close()

	// Wait briefly for Xvfb to composite both mapped windows.
	time.Sleep(50 * time.Millisecond)

	// Excluding our own PID must skip the test window and return safe synthetic desktop identity.
	win, _, err := b.ActiveWindow(ctx, []int{os.Getpid()})
	if err != nil {
		t.Fatalf("ActiveWindow(excludeSelf) failed: %v", err)
	}
	if win.WindowID != "desktop" {
		t.Fatalf("expected synthetic desktop when own window excluded, got %+v", win)
	}
	if win.Integrity != domain.IntegrityMedium {
		t.Fatalf("expected unlocked desktop IntegrityMedium, got %v", win.Integrity)
	}

	// Without excluding our PID, ActiveWindow must discover our real test X11 window.
	winSelf, _, err := b.ActiveWindow(ctx, nil)
	if err != nil {
		t.Fatalf("ActiveWindow(nil) failed: %v", err)
	}
	if winSelf.PID != os.Getpid() || winSelf.AppID != "DiveOverlayTest" {
		t.Fatalf("expected test X11 window identity, got %+v", winSelf)
	}
	if winSelf.Integrity != domain.IntegrityMedium {
		t.Fatalf("expected normal user X11 window IntegrityMedium, got %v", winSelf.Integrity)
	}

	// Capture WITH self PID excluded -> BOTH EWMH AND override-redirect own windows must be discovered via XQueryTree!
	frames, err := b.CaptureDisplays(ctx, displays[:1], []int{os.Getpid()}, nil, nil)
	if err != nil {
		t.Fatalf("CaptureDisplays failed: %v", err)
	}
	if len(frames) != 1 || frames[0].Image == nil {
		t.Fatalf("expected 1 non-nil captured frame, got %d", len(frames))
	}
	img := frames[0].Image
	if img.Bounds().Dx() != int(displays[0].PhysicalBounds.Width) || img.Bounds().Dy() != int(displays[0].PhysicalBounds.Height) {
		t.Fatalf("captured dimensions %v != display bounds %v", img.Bounds(), displays[0].PhysicalBounds)
	}
	if frames[0].Exclusion != privacy.ExclusionFallbackMasked {
		t.Fatalf("expected ExclusionFallbackMasked when own windows present, got %s", frames[0].Exclusion)
	}
	wantEWMH := image.Rect(100, 80, 340, 240)
	wantOR := image.Rect(460, 120, 640, 260)
	var gotEWMH, gotOR bool
	for _, r := range frames[0].OwnWindowRegions {
		if r == wantEWMH {
			gotEWMH = true
		}
		if r == wantOR {
			gotOR = true
		}
	}
	if !gotEWMH || !gotOR {
		t.Fatalf("expected both EWMH %v and override-redirect %v in OwnWindowRegions, got %v", wantEWMH, wantOR, frames[0].OwnWindowRegions)
	}

	// Verify raw capture actually saw live Xvfb magenta pixels inside both windows.
	for _, pt := range []image.Point{{150, 120}, {500, 160}} {
		cr, cg, cb, ca := img.At(pt.X, pt.Y).RGBA()
		if (cr>>8) < 240 || (cg>>8) > 15 || (cb>>8) < 240 || (ca>>8) != 255 {
			t.Fatalf("expected raw X11 window pixel magenta at %v, got RGBA(%d,%d,%d,%d)", pt, cr>>8, cg>>8, cb>>8, ca>>8)
		}
	}

	// 1. Default marker-scan mode detects raw #FF00FF own window leaking past X11 (which has no compositor exclusion).
	obsMarker := newWithBackend(b, Options{ExcludePIDs: []int{os.Getpid()}})
	if _, err := obsMarker.Capture(ctx, ports.CaptureRequest{
		SessionID: "xvfb-marker-test",
		Epoch:     1,
		ShareMode: domain.ShareFollowActive,
	}); !errors.Is(err, privacy.ErrSelfPollutedCapture) {
		t.Fatalf("expected ErrSelfPollutedCapture in MarkerScanDefault mode, got %v", err)
	}

	// 2. Production MarkerScanOSExclusionOnly mode masks out BOTH EWMH and override-redirect OwnWindowRegions cleanly.
	obs := newWithBackend(b, Options{
		ExcludePIDs: []int{os.Getpid()},
		Privacy:     privacy.Policy{MarkerScanMode: privacy.MarkerScanOSExclusionOnly},
	})
	snap, err := obs.Capture(ctx, ports.CaptureRequest{
		SessionID: "xvfb-test",
		Epoch:     1,
		ShareMode: domain.ShareFollowActive,
	})
	if err != nil {
		t.Fatalf("Observer.Capture(MarkerScanOSExclusionOnly) failed: %v", err)
	}
	if len(snap.EncodedJPEG) == 0 {
		t.Fatalf("expected non-empty encoded JPEG")
	}
	if snap.SelfPolluted {
		t.Fatalf("expected SelfPolluted=false in MarkerScanOSExclusionOnly mode")
	}
	decoded, err := jpeg.Decode(bytes.NewReader(snap.EncodedJPEG))
	if err != nil {
		t.Fatalf("decode JPEG: %v", err)
	}
	for _, pt := range []image.Point{{150, 120}, {500, 160}} {
		mr, mg, mb, _ := decoded.At(pt.X, pt.Y).RGBA()
		if (mr>>8) > 200 && (mb>>8) > 200 && (mg>>8) < 40 {
			t.Fatalf("own window pixel leaked unmasked magenta into JPEG at %v: RGB(%d,%d,%d)", pt, mr>>8, mg>>8, mb>>8)
		}
	}

	// 3. Unclassified viewable window (PID == 0, not in EWMH) must report ExclusionFallbackMasked, never ExclusionConfigured.
	_ = ownConn.Close()
	_ = orConn.Close()
	unknownConn, err := dialAndCreateTestX11WindowOpts(dispEnv, 20, 20, 100, 100, 0x0000aa00, 0, "NoPIDWin", "no-pid", true, false)
	if err != nil {
		t.Fatalf("setup no-PID X11 window failed: %v", err)
	}
	defer unknownConn.Close()
	time.Sleep(50 * time.Millisecond)

	unclassFrames, err := b.CaptureDisplays(ctx, displays[:1], []int{os.Getpid()}, nil, nil)
	if err != nil {
		t.Fatalf("unclassified CaptureDisplays failed: %v", err)
	}
	if len(unclassFrames) != 1 || unclassFrames[0].Exclusion != privacy.ExclusionFallbackMasked {
		t.Fatalf("expected ExclusionFallbackMasked when unclassified PID=0 window is visible, got %+v", unclassFrames)
	}
}

func TestLinuxX11ClampRectToDisplay(t *testing.T) {
	got, ok := clampRectToDisplay(-20, 50, 100, 100, domain.Rect{X: 0, Y: 0, Width: 200, Height: 200})
	if !ok || got != image.Rect(0, 50, 80, 150) {
		t.Fatalf("unexpected clamped rect %v ok=%v", got, ok)
	}
	if _, ok := clampRectToDisplay(300, 50, 100, 100, domain.Rect{X: 0, Y: 0, Width: 200, Height: 200}); ok {
		t.Fatalf("expected off-display rect to be rejected")
	}
}

// --- Minimal pure-Go X11 wire client used ONLY by TestLinuxX11DisplaysActiveWindowAndCapture ---

func parseX11DisplayNumber(disp string) (string, error) {
	disp = strings.TrimSpace(disp)
	colon := strings.LastIndexByte(disp, ':')
	if colon < 0 {
		return "", fmt.Errorf("invalid DISPLAY %q", disp)
	}
	num := disp[colon+1:]
	if dot := strings.IndexByte(num, '.'); dot >= 0 {
		num = num[:dot]
	}
	if _, err := strconv.Atoi(num); err != nil {
		return "", fmt.Errorf("invalid DISPLAY number %q: %w", num, err)
	}
	return num, nil
}

func readXAuthorityCookie(displayNum string) (proto string, data []byte) {
	authPath := os.Getenv("XAUTHORITY")
	if authPath == "" {
		if home, err := os.UserHomeDir(); err == nil {
			authPath = filepath.Join(home, ".Xauthority")
		}
	}
	if authPath == "" {
		return "", nil
	}
	raw, err := os.ReadFile(authPath)
	if err != nil {
		return "", nil
	}
	readStr := func(pos int) (string, int, bool) {
		if pos+2 > len(raw) {
			return "", 0, false
		}
		n := int(binary.BigEndian.Uint16(raw[pos : pos+2]))
		pos += 2
		if pos+n > len(raw) {
			return "", 0, false
		}
		return string(raw[pos : pos+n]), pos + n, true
	}
	pos := 0
	for pos+2 <= len(raw) {
		pos += 2 // family
		if _, np, ok := readStr(pos); !ok {
			break
		} else {
			pos = np
		}
		num, np, ok := readStr(pos)
		if !ok {
			break
		}
		pos = np
		name, np, ok := readStr(pos)
		if !ok {
			break
		}
		pos = np
		cookie, np, ok := readStr(pos)
		if !ok {
			break
		}
		pos = np
		if num == "" || num == displayNum {
			return name, []byte(cookie)
		}
	}
	return "", nil
}

func dialAndCreateTestX11WindowOpts(
	dispEnv string,
	x, y, w, h int16,
	bgRGB uint32,
	pid uint32,
	wmClass, title string,
	overrideRedirect bool,
	registerEWMH bool,
) (net.Conn, error) {
	dispNum, err := parseX11DisplayNumber(dispEnv)
	if err != nil {
		return nil, err
	}
	conn, err := net.DialTimeout("unix", "/tmp/.X11-unix/X"+dispNum, 2*time.Second)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))

	authName, authData := readXAuthorityCookie(dispNum)
	pad4 := func(n int) int { return (4 - (n % 4)) % 4 }
	setup := make([]byte, 0, 64)
	setup = append(setup, 'l', 0) // LSBFirst
	setup = binary.LittleEndian.AppendUint16(setup, 11)
	setup = binary.LittleEndian.AppendUint16(setup, 0)
	setup = binary.LittleEndian.AppendUint16(setup, uint16(len(authName)))
	setup = binary.LittleEndian.AppendUint16(setup, uint16(len(authData)))
	setup = append(setup, 0, 0)
	setup = append(setup, authName...)
	setup = append(setup, make([]byte, pad4(len(authName)))...)
	setup = append(setup, authData...)
	setup = append(setup, make([]byte, pad4(len(authData)))...)
	if _, err := conn.Write(setup); err != nil {
		_ = conn.Close()
		return nil, err
	}

	var hdr [8]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		_ = conn.Close()
		return nil, err
	}
	extraLen := int(binary.LittleEndian.Uint16(hdr[6:8])) * 4
	body := make([]byte, extraLen)
	if _, err := io.ReadFull(conn, body); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if hdr[0] != 1 {
		_ = conn.Close()
		return nil, fmt.Errorf("X11 setup refused (status=%d)", hdr[0])
	}
	resIDBase := binary.LittleEndian.Uint32(body[4:8])
	vendorLen := int(binary.LittleEndian.Uint16(body[16:18]))
	numFormats := int(body[21])
	screenOff := 32 + vendorLen + pad4(vendorLen) + numFormats*8
	rootWin := binary.LittleEndian.Uint32(body[screenOff : screenOff+4])
	rootVisual := binary.LittleEndian.Uint32(body[screenOff+32 : screenOff+36])
	winID := resIDBase + 1

	internAtom := func(name string) (uint32, error) {
		req := make([]byte, 8+len(name)+pad4(len(name)))
		req[0] = 16 // InternAtom
		req[1] = 0
		binary.LittleEndian.PutUint16(req[2:4], uint16(len(req)/4))
		binary.LittleEndian.PutUint16(req[4:6], uint16(len(name)))
		copy(req[8:], name)
		if _, err := conn.Write(req); err != nil {
			return 0, err
		}
		var rep [32]byte
		if _, err := io.ReadFull(conn, rep[:]); err != nil {
			return 0, err
		}
		if rep[0] != 1 {
			return 0, fmt.Errorf("InternAtom(%s) failed (type=%d code=%d)", name, rep[0], rep[1])
		}
		return binary.LittleEndian.Uint32(rep[8:12]), nil
	}
	atomPID, err := internAtom("_NET_WM_PID")
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	atomStack, err := internAtom("_NET_CLIENT_LIST_STACKING")
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	atomActive, err := internAtom("_NET_ACTIVE_WINDOW")
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	atomWMClass := uint32(67) // XA_WM_CLASS
	atomWMName := uint32(39)  // XA_WM_NAME
	atomCard := uint32(6)     // XA_CARDINAL
	atomString := uint32(31)  // XA_STRING
	atomWindow := uint32(33)  // XA_WINDOW

	// CreateWindow (opcode 1) with CWBackPixel (0x2) and optional CWOverrideRedirect (0x200).
	valueMask := uint32(0x2)
	values := []uint32{bgRGB}
	if overrideRedirect {
		valueMask |= 0x200
		values = append(values, 1)
	}
	createReq := make([]byte, 32+len(values)*4)
	createReq[0] = 1
	createReq[1] = 0 // CopyFromParent depth
	binary.LittleEndian.PutUint16(createReq[2:4], uint16(len(createReq)/4))
	binary.LittleEndian.PutUint32(createReq[4:8], winID)
	binary.LittleEndian.PutUint32(createReq[8:12], rootWin)
	binary.LittleEndian.PutUint16(createReq[12:14], uint16(x))
	binary.LittleEndian.PutUint16(createReq[14:16], uint16(y))
	binary.LittleEndian.PutUint16(createReq[16:18], uint16(w))
	binary.LittleEndian.PutUint16(createReq[18:20], uint16(h))
	binary.LittleEndian.PutUint16(createReq[20:22], 0) // border
	binary.LittleEndian.PutUint16(createReq[22:24], 1) // InputOutput
	binary.LittleEndian.PutUint32(createReq[24:28], rootVisual)
	binary.LittleEndian.PutUint32(createReq[28:32], valueMask)
	for i, v := range values {
		binary.LittleEndian.PutUint32(createReq[32+i*4:36+i*4], v)
	}
	if _, err := conn.Write(createReq); err != nil {
		_ = conn.Close()
		return nil, err
	}

	changeProp := func(target, prop, typ uint32, format byte, data []byte) error {
		nitems := len(data)
		if format == 32 {
			nitems /= 4
		}
		req := make([]byte, 24+len(data)+pad4(len(data)))
		req[0] = 18 // ChangeProperty
		req[1] = 0  // Replace
		binary.LittleEndian.PutUint16(req[2:4], uint16(len(req)/4))
		binary.LittleEndian.PutUint32(req[4:8], target)
		binary.LittleEndian.PutUint32(req[8:12], prop)
		binary.LittleEndian.PutUint32(req[12:16], typ)
		req[16] = format
		binary.LittleEndian.PutUint32(req[20:24], uint32(nitems))
		copy(req[24:], data)
		_, err := conn.Write(req)
		return err
	}

	var u32 [4]byte
	if pid > 0 {
		binary.LittleEndian.PutUint32(u32[:], pid)
		if err := changeProp(winID, atomPID, atomCard, 32, u32[:]); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	classData := append([]byte("dive\x00"), []byte(wmClass+"\x00")...)
	if err := changeProp(winID, atomWMClass, atomString, 8, classData); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := changeProp(winID, atomWMName, atomString, 8, []byte(title)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if registerEWMH {
		binary.LittleEndian.PutUint32(u32[:], winID)
		if err := changeProp(rootWin, atomStack, atomWindow, 32, u32[:]); err != nil {
			_ = conn.Close()
			return nil, err
		}
		if err := changeProp(rootWin, atomActive, atomWindow, 32, u32[:]); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}

	// MapWindow (opcode 8)
	var mapReq [8]byte
	mapReq[0] = 8
	binary.LittleEndian.PutUint16(mapReq[2:4], 2)
	binary.LittleEndian.PutUint32(mapReq[4:8], winID)
	if _, err := conn.Write(mapReq[:]); err != nil {
		_ = conn.Close()
		return nil, err
	}
	// GetInputFocus (opcode 43) acts as a round-trip sync.
	var syncReq [4]byte
	syncReq[0] = 43
	binary.LittleEndian.PutUint16(syncReq[2:4], 1)
	if _, err := conn.Write(syncReq[:]); err != nil {
		_ = conn.Close()
		return nil, err
	}
	var syncRep [32]byte
	if _, err := io.ReadFull(conn, syncRep[:]); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if syncRep[0] != 1 {
		_ = conn.Close()
		return nil, fmt.Errorf("X11 sync error (type=%d code=%d)", syncRep[0], syncRep[1])
	}
	return conn, nil
}
