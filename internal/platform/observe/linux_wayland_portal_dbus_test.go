//go:build linux

package observe

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/godbus/dbus/v5"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/privacy"
)

type fakePWSession struct {
	mu         sync.Mutex
	err        error
	closeCount atomic.Int32
}

func (f *fakePWSession) Err() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

func (f *fakePWSession) Close() error {
	f.closeCount.Add(1)
	return nil
}

type fakePWConsumer struct {
	mu         sync.Mutex
	img        *image.RGBA
	err        error
	closeCount atomic.Int32
}

func (f *fakePWConsumer) setErr(err error) {
	f.mu.Lock()
	f.err = err
	f.mu.Unlock()
}

func (f *fakePWConsumer) Err() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

func (f *fakePWConsumer) LatestFrame() (*image.RGBA, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return f.img, nil
}

func (f *fakePWConsumer) WaitFirstFrame(context.Context) error {
	return f.Err()
}

func (f *fakePWConsumer) Close() error {
	f.closeCount.Add(1)
	return nil
}

type mockPortalStreamTuple struct {
	NodeID uint32
	Props  map[string]dbus.Variant
}

type mockPortalServer struct {
	conn           *dbus.Conn
	sessionPath    dbus.ObjectPath
	mu             sync.Mutex
	seenRestoreTok []string
	startResponse  uint32
	returnToken    string
	useAltReqPath  bool
	spoofConn      *dbus.Conn
	sessionClosed  atomic.Bool
	pipeReadFD     int
	pipeWriteFD    int
}

func (m *mockPortalServer) emitResponse(reqPath dbus.ObjectPath, code uint32, results map[string]dbus.Variant) {
	go func() {
		if m.spoofConn != nil {
			// Immediately emit a spoofed rejection from a different bus sender on the exact request path.
			_ = m.spoofConn.Emit(reqPath, portalRequestIface+".Response", uint32(1), map[string]dbus.Variant{})
		}
		time.Sleep(20 * time.Millisecond)
		_ = m.conn.Emit(reqPath, portalRequestIface+".Response", code, results)
	}()
}

func (m *mockPortalServer) reqPathFor(sender dbus.Sender, tok string) dbus.ObjectPath {
	m.mu.Lock()
	alt := m.useAltReqPath
	m.mu.Unlock()
	if alt {
		return dbus.ObjectPath("/org/freedesktop/portal/desktop/request/alt/" + tok)
	}
	return portalRequestPathForSender(string(sender), tok)
}

func (m *mockPortalServer) CreateSession(sender dbus.Sender, options map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	tok, _ := variantString(options["handle_token"])
	reqPath := m.reqPathFor(sender, tok)
	m.emitResponse(reqPath, 0, map[string]dbus.Variant{
		"session_handle": dbus.MakeVariant(string(m.sessionPath)),
	})
	return reqPath, nil
}

func (m *mockPortalServer) SelectSources(sender dbus.Sender, sessionHandle dbus.ObjectPath, options map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	tok, _ := variantString(options["handle_token"])
	rt, _ := variantString(options["restore_token"])
	m.mu.Lock()
	m.seenRestoreTok = append(m.seenRestoreTok, rt)
	m.mu.Unlock()
	reqPath := m.reqPathFor(sender, tok)
	m.emitResponse(reqPath, 0, map[string]dbus.Variant{})
	return reqPath, nil
}

func (m *mockPortalServer) Start(sender dbus.Sender, sessionHandle dbus.ObjectPath, parentWindow string, options map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	tok, _ := variantString(options["handle_token"])
	reqPath := m.reqPathFor(sender, tok)
	m.mu.Lock()
	code := m.startResponse
	retTok := m.returnToken
	// If stale token test (code==2 when token was supplied), succeed after retry without token.
	if code == 2 && len(m.seenRestoreTok) > 0 && m.seenRestoreTok[len(m.seenRestoreTok)-1] == "" {
		code = 0
	}
	m.mu.Unlock()
	res := map[string]dbus.Variant{}
	if code == 0 {
		if retTok != "" {
			res["restore_token"] = dbus.MakeVariant(retTok)
		}
		res["streams"] = dbus.MakeVariant([]mockPortalStreamTuple{
			{
				NodeID: 42,
				Props: map[string]dbus.Variant{
					"id":       dbus.MakeVariant("DP-1"),
					"position": dbus.MakeVariant([]int32{0, 0}),
					"size":     dbus.MakeVariant([]int32{1280, 720}),
				},
			},
		})
	}
	m.emitResponse(reqPath, code, res)
	return reqPath, nil
}

func (m *mockPortalServer) OpenPipeWireRemote(sessionHandle dbus.ObjectPath, options map[string]dbus.Variant) (dbus.UnixFD, *dbus.Error) {
	return dbus.UnixFD(m.pipeReadFD), nil
}

type mockPortalSession struct {
	srv *mockPortalServer
}

func (s *mockPortalSession) Close() *dbus.Error {
	s.srv.sessionClosed.Store(true)
	return nil
}

type mockScreenSaver struct {
	active atomic.Bool
}

func (s *mockScreenSaver) GetActive() (bool, *dbus.Error) {
	return s.active.Load(), nil
}

type mockLogin1Manager struct {
	noSession atomic.Bool
	sessPath  dbus.ObjectPath
}

func (m *mockLogin1Manager) GetSession(id string) (dbus.ObjectPath, *dbus.Error) {
	if m.noSession.Load() {
		return "", &dbus.Error{Name: "org.freedesktop.login1.NoSuchSession"}
	}
	return m.sessPath, nil
}

func (m *mockLogin1Manager) GetSessionByPID(pid uint32) (dbus.ObjectPath, *dbus.Error) {
	if m.noSession.Load() {
		return "", &dbus.Error{Name: "org.freedesktop.login1.NoSessionForPID"}
	}
	return m.sessPath, nil
}

type mockLogin1Props struct {
	locked atomic.Bool
}

func (p *mockLogin1Props) Get(iface, prop string) (dbus.Variant, *dbus.Error) {
	if iface == "org.freedesktop.login1.Session" && prop == "LockedHint" {
		return dbus.MakeVariant(p.locked.Load()), nil
	}
	return dbus.Variant{}, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownProperty"}
}

func newMemoryTokenStore() (*PortalTokenStore, *string, *atomic.Int32) {
	var mu sync.Mutex
	var tok string
	clears := &atomic.Int32{}
	store := &PortalTokenStore{
		Load: func() (string, error) {
			mu.Lock()
			defer mu.Unlock()
			return tok, nil
		},
		Save: func(v string) error {
			mu.Lock()
			tok = v
			mu.Unlock()
			return nil
		},
		Clear: func() error {
			clears.Add(1)
			mu.Lock()
			tok = ""
			mu.Unlock()
			return nil
		},
	}
	return store, &tok, clears
}

func TestLinuxWaylandPortalFullFlowAndLockScreen(t *testing.T) {
	if strings.TrimSpace(os.Getenv("DBUS_SESSION_BUS_ADDRESS")) == "" {
		t.Skip("DBUS_SESSION_BUS_ADDRESS is unset; run under dbus-run-session")
	}

	srvConn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatalf("ConnectSessionBus failed: %v", err)
	}
	defer srvConn.Close()

	busName := fmt.Sprintf("org.freedesktop.portal.TestDesktop_%d", os.Getpid())
	reply, err := srvConn.RequestName(busName, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("RequestName(%s) failed: reply=%v err=%v", busName, reply, err)
	}

	var fds [2]int
	if err := syscall.Pipe(fds[:]); err != nil {
		t.Fatalf("pipe failed: %v", err)
	}
	defer func() {
		_ = syscall.Close(fds[0])
		_ = syscall.Close(fds[1])
	}()
	const probePayload = "pw-fd-ok"
	if _, err := syscall.Write(fds[1], []byte(probePayload)); err != nil {
		t.Fatalf("write pipe failed: %v", err)
	}

	srv := &mockPortalServer{
		conn:          srvConn,
		sessionPath:   "/org/freedesktop/portal/desktop/session/test_1",
		startResponse: 0,
		returnToken:   "secret-restore-token-abc",
		pipeReadFD:    fds[0],
		pipeWriteFD:   fds[1],
	}
	if err := srvConn.Export(srv, portalDefaultObjPath, portalScreenCastIface); err != nil {
		t.Fatalf("export ScreenCast failed: %v", err)
	}
	if err := srvConn.Export(&mockPortalSession{srv: srv}, srv.sessionPath, portalSessionIface); err != nil {
		t.Fatalf("export Session failed: %v", err)
	}

	ss := &mockScreenSaver{}
	if reply, err := srvConn.RequestName("org.freedesktop.ScreenSaver", dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("RequestName ScreenSaver failed: reply=%v err=%v", reply, err)
	}
	if err := srvConn.Export(ss, "/org/freedesktop/ScreenSaver", "org.freedesktop.ScreenSaver"); err != nil {
		t.Fatalf("export ScreenSaver failed: %v", err)
	}

	tokenStore, savedTok, clearCount := newMemoryTokenStore()
	var gotFDProbe string
	var gotNodeID uint32
	fakeImg := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	var activeSess *fakePWSession
	var activeCons *fakePWConsumer

	b := newLinuxWaylandBackendWithOptions(linuxWaylandOptions{
		busName:    busName,
		tokenStore: tokenStore,
		enumerateOutputs: func(context.Context) ([]domain.DisplayInfo, error) {
			r := domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720}
			return []domain.DisplayInfo{{ID: "0", Name: "DP-1", PhysicalBounds: r, LogicalBounds: r, ScaleFactor: 1.0, IsPrimary: true}}, nil
		},
		connectSession: func(_ context.Context, pwFD int, targets []portalStreamMeta) (pwSessionCloser, []pwStreamConsumer, error) {
			defer func() { _ = syscall.Close(pwFD) }()
			if len(targets) != 1 {
				return nil, nil, fmt.Errorf("expected 1 target, got %d", len(targets))
			}
			gotNodeID = targets[0].nodeID
			buf := make([]byte, len(probePayload))
			n, err := syscall.Read(pwFD, buf)
			if err != nil {
				return nil, nil, err
			}
			gotFDProbe = string(buf[:n])
			activeSess = &fakePWSession{}
			activeCons = &fakePWConsumer{img: fakeImg}
			return activeSess, []pwStreamConsumer{activeCons}, nil
		},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// 1. Unlocked ActiveWindow check.
	ss.active.Store(false)
	win, _, err := b.ActiveWindow(ctx, nil)
	if err != nil || win.WindowID != "wayland-desktop" || win.IsSecureInput || win.SensitiveApp {
		t.Fatalf("expected unlocked wayland-desktop, got %+v err=%v", win, err)
	}

	// 2. Full PrepareCapture + external PortalTokenStore persistence + Unix FD verification.
	obs := newWithBackend(b, Options{PortalTokenStore: tokenStore})
	if err := obs.PrepareCapture(ctx); err != nil {
		t.Fatalf("PrepareCapture failed: %v", err)
	}
	if gotNodeID != 42 || gotFDProbe != probePayload {
		t.Fatalf("unexpected PipeWire connect node=%d probe=%q", gotNodeID, gotFDProbe)
	}
	if *savedTok != "secret-restore-token-abc" {
		t.Fatalf("expected saved restore token, got %q", *savedTok)
	}

	// 3. Displays & CaptureDisplays.
	displays, err := b.Displays(ctx)
	if err != nil || len(displays) != 1 || displays[0].ID != "0" {
		t.Fatalf("unexpected displays=%+v err=%v", displays, err)
	}
	frames, err := b.CaptureDisplays(ctx, displays, nil, nil, nil)
	if err != nil || len(frames) != 1 || frames[0].Exclusion != privacy.ExclusionFallbackMasked {
		t.Fatalf("unexpected frames=%+v err=%v", frames, err)
	}

	// 4. Stream error propagation: CaptureDisplays detects errored stream, tears down session, and returns portal error prefix.
	activeCons.setErr(errors.New("portal screencast: pipewire stream error: compositor died"))
	if _, err := b.CaptureDisplays(ctx, displays, nil, nil, nil); err == nil || !strings.Contains(err.Error(), "portal screencast: pipewire stream error:") {
		t.Fatalf("expected stream error propagation, got %v", err)
	}
	if activeSess.closeCount.Load() != 1 || activeCons.closeCount.Load() != 1 || !srv.sessionClosed.Load() {
		t.Fatalf("expected errored session teardown (sessClose=%d consClose=%d remoteClosed=%v)",
			activeSess.closeCount.Load(), activeCons.closeCount.Load(), srv.sessionClosed.Load())
	}

	// 5. Subsequent PrepareCapture renegotiates cleanly after stream error!
	srv.sessionClosed.Store(false)
	if _, err := syscall.Write(fds[1], []byte(probePayload)); err != nil {
		t.Fatalf("rewrite pipe failed: %v", err)
	}
	if err := b.PrepareCapture(ctx); err != nil {
		t.Fatalf("renegotiate PrepareCapture failed: %v", err)
	}
	// Trigger error before PrepareCapture call as well.
	activeCons.setErr(errors.New("portal screencast: pipewire stream error: revoked"))
	if err := b.PrepareCapture(ctx); err == nil || !strings.Contains(err.Error(), "portal screencast: pipewire stream error:") {
		t.Fatalf("expected PrepareCapture to surface stream error and reset, got %v", err)
	}

	// 6. Lock screen ActiveWindow check (fail-closed).
	ss.active.Store(true)
	lockedWin, _, err := b.ActiveWindow(ctx, nil)
	if err != nil || !lockedWin.IsSecureInput || !lockedWin.SensitiveApp {
		t.Fatalf("expected locked win IsSecureInput=true SensitiveApp=true, got %+v err=%v", lockedWin, err)
	}

	// 7. Close is idempotent.
	if err := b.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// 8. Stale restore_token triggers automatic Clear + single clean retry without token.
	srv.mu.Lock()
	srv.seenRestoreTok = nil
	srv.startResponse = 2
	srv.returnToken = "fresh-token-xyz"
	srv.mu.Unlock()
	srv.sessionClosed.Store(false)

	bRetry := newLinuxWaylandBackendWithOptions(linuxWaylandOptions{
		busName:    busName,
		tokenStore: tokenStore,
		connectSession: func(_ context.Context, pwFD int, _ []portalStreamMeta) (pwSessionCloser, []pwStreamConsumer, error) {
			_ = syscall.Close(pwFD)
			return &fakePWSession{}, []pwStreamConsumer{&fakePWConsumer{img: fakeImg}}, nil
		},
	})
	defer func() { _ = bRetry.Close() }()
	if err := bRetry.PrepareCapture(ctx); err != nil {
		t.Fatalf("stale restore_token retry failed: %v", err)
	}
	srv.mu.Lock()
	seen := append([]string(nil), srv.seenRestoreTok...)
	srv.mu.Unlock()
	if len(seen) != 2 || seen[0] != "secret-restore-token-abc" || seen[1] != "" {
		t.Fatalf("expected [stale, empty] restore_token attempts, got %v", seen)
	}
	if clearCount.Load() != 1 || *savedTok != "fresh-token-xyz" {
		t.Fatalf("expected clear=1 and fresh token saved, got clear=%d tok=%q", clearCount.Load(), *savedTok)
	}

	// 9. User cancel error message check.
	srv.mu.Lock()
	srv.startResponse = 1
	srv.mu.Unlock()
	bCancel := newLinuxWaylandBackendWithOptions(linuxWaylandOptions{
		busName:    busName,
		tokenStore: tokenStore,
		connectSession: func(_ context.Context, pwFD int, _ []portalStreamMeta) (pwSessionCloser, []pwStreamConsumer, error) {
			_ = syscall.Close(pwFD)
			return &fakePWSession{}, []pwStreamConsumer{&fakePWConsumer{img: fakeImg}}, nil
		},
	})
	defer func() { _ = bCancel.Close() }()
	if err := bCancel.PrepareCapture(ctx); err == nil || !strings.Contains(err.Error(), "portal screencast canceled: screen recording permission denied") {
		t.Fatalf("expected portal canceled error, got %v", err)
	}
}

func TestLinuxWaylandPortalSenderAuthAndAltRequestPath(t *testing.T) {
	if strings.TrimSpace(os.Getenv("DBUS_SESSION_BUS_ADDRESS")) == "" {
		t.Skip("DBUS_SESSION_BUS_ADDRESS is unset; run under dbus-run-session")
	}

	srvConn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatalf("ConnectSessionBus failed: %v", err)
	}
	defer srvConn.Close()
	spoofConn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatalf("ConnectSessionBus (spoof) failed: %v", err)
	}
	defer spoofConn.Close()

	busName := fmt.Sprintf("org.freedesktop.portal.TestAuth_%d", os.Getpid())
	reply, err := srvConn.RequestName(busName, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("RequestName(%s) failed: reply=%v err=%v", busName, reply, err)
	}

	var fds [2]int
	if err := syscall.Pipe(fds[:]); err != nil {
		t.Fatalf("pipe failed: %v", err)
	}
	defer func() {
		_ = syscall.Close(fds[0])
		_ = syscall.Close(fds[1])
	}()

	srv := &mockPortalServer{
		conn:          srvConn,
		sessionPath:   "/org/freedesktop/portal/desktop/session/auth_1",
		startResponse: 0,
		useAltReqPath: true,
		spoofConn:     spoofConn,
		pipeReadFD:    fds[0],
		pipeWriteFD:   fds[1],
	}
	if err := srvConn.Export(srv, portalDefaultObjPath, portalScreenCastIface); err != nil {
		t.Fatalf("export ScreenCast failed: %v", err)
	}
	if err := srvConn.Export(&mockPortalSession{srv: srv}, srv.sessionPath, portalSessionIface); err != nil {
		t.Fatalf("export Session failed: %v", err)
	}

	b := newLinuxWaylandBackendWithOptions(linuxWaylandOptions{
		busName: busName,
		connectSession: func(_ context.Context, pwFD int, _ []portalStreamMeta) (pwSessionCloser, []pwStreamConsumer, error) {
			_ = syscall.Close(pwFD)
			return &fakePWSession{}, []pwStreamConsumer{&fakePWConsumer{img: image.NewRGBA(image.Rect(0, 0, 1280, 720))}}, nil
		},
	})
	defer func() { _ = b.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := b.PrepareCapture(ctx); err != nil {
		t.Fatalf("expected authentic portalOwner Response on alt request path to win over spoofed sender, got %v", err)
	}
}

func TestAlignPortalStreamsWithOutputs(t *testing.T) {
	disp0 := domain.DisplayInfo{
		ID:             "0",
		Name:           "DP-1",
		PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
		LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
		ScaleFactor:    1.0,
		IsPrimary:      true,
	}
	disp1 := domain.DisplayInfo{
		ID:             "1",
		Name:           "DP-2",
		PhysicalBounds: domain.Rect{X: 1920, Y: 0, Width: 2560, Height: 1440},
		LogicalBounds:  domain.Rect{X: 1920, Y: 0, Width: 2560, Height: 1440},
		ScaleFactor:    1.0,
	}
	disp1HiDPI := domain.DisplayInfo{
		ID:             "1",
		Name:           "eDP-1",
		PhysicalBounds: domain.Rect{X: 1920, Y: 0, Width: 3000, Height: 2000},
		LogicalBounds:  domain.Rect{X: 1920, Y: 0, Width: 3000, Height: 2000},
		ScaleFactor:    1.5, // logical 2000x1333
	}

	// 1. Reordered multi-monitor outputs matched strictly by geometry.
	metas, err := alignPortalStreamsWithOutputs([]rawPortalStream{
		{nodeID: 20, x: 1920, y: 0, w: 2560, h: 1440, hasPos: true, hasSz: true},
		{nodeID: 10, x: 0, y: 0, w: 1920, h: 1080, hasPos: true, hasSz: true},
	}, []domain.DisplayInfo{disp0, disp1})
	if err != nil {
		t.Fatalf("reordered match failed: %v", err)
	}
	if metas[0].displayID != "1" || metas[1].displayID != "0" {
		t.Fatalf("expected [1, 0], got [%s, %s]", metas[0].displayID, metas[1].displayID)
	}

	// 2. Single-subset monitor #2 selection maps to "1", NOT "0".
	metas, err = alignPortalStreamsWithOutputs([]rawPortalStream{
		{nodeID: 22, x: 1920, y: 0, w: 2560, h: 1440, hasPos: true, hasSz: true},
	}, []domain.DisplayInfo{disp0, disp1})
	if err != nil || len(metas) != 1 || metas[0].displayID != "1" {
		t.Fatalf("expected subset monitor #2 -> \"1\", got metas=%+v err=%v", metas, err)
	}

	// 3. Fractional HiDPI scaled output matching (3000x2000 @ 1.5x -> 2000x1333).
	metas, err = alignPortalStreamsWithOutputs([]rawPortalStream{
		{nodeID: 30, x: 1920, y: 0, w: 2000, h: 1333, hasPos: true, hasSz: true},
	}, []domain.DisplayInfo{disp0, disp1HiDPI})
	if err != nil || metas[0].displayID != "1" {
		t.Fatalf("expected HiDPI fractional match -> \"1\", got metas=%+v err=%v", metas, err)
	}

	// 4. Unambiguous size-only match when position is omitted and resolutions differ.
	metas, err = alignPortalStreamsWithOutputs([]rawPortalStream{
		{nodeID: 40, w: 2560, h: 1440, hasSz: true},
	}, []domain.DisplayInfo{disp0, disp1})
	if err != nil || metas[0].displayID != "1" {
		t.Fatalf("expected unambiguous size match -> \"1\", got metas=%+v err=%v", metas, err)
	}

	// 5. Ambiguous multi-monitor rejection (identical resolution, no position).
	dupDisp := disp0
	dupDisp.ID = "1"
	dupDisp.IsPrimary = false
	dupDisp.PhysicalBounds.X = 1920
	dupDisp.LogicalBounds.X = 1920
	if _, err := alignPortalStreamsWithOutputs([]rawPortalStream{
		{nodeID: 50, w: 1920, h: 1080, hasSz: true},
	}, []domain.DisplayInfo{disp0, dupDisp}); err == nil || !strings.Contains(err.Error(), "portal screencast: ambiguous multi-monitor stream mapping") {
		t.Fatalf("expected ambiguous error, got %v", err)
	}

	// 6. Ambiguous multi-monitor rejection (missing geometry on 2-monitor setup).
	if _, err := alignPortalStreamsWithOutputs([]rawPortalStream{
		{nodeID: 51},
	}, []domain.DisplayInfo{disp0, disp1}); err == nil || !strings.Contains(err.Error(), "portal screencast: ambiguous multi-monitor stream mapping") {
		t.Fatalf("expected ambiguous error for missing geometry, got %v", err)
	}

	// 7. Zero wl_outputs assigns sequential IDs guaranteed to terminate (no infinite loop!).
	metas, err = alignPortalStreamsWithOutputs([]rawPortalStream{
		{nodeID: 1}, {nodeID: 2}, {nodeID: 3},
	}, nil)
	if err != nil || len(metas) != 3 || metas[0].displayID != "0" || metas[1].displayID != "1" || metas[2].displayID != "2" {
		t.Fatalf("expected sequential [0,1,2], got metas=%+v err=%v", metas, err)
	}

	// 8. Single-monitor setup maps cleanly to "0".
	metas, err = alignPortalStreamsWithOutputs([]rawPortalStream{
		{nodeID: 9},
	}, []domain.DisplayInfo{disp0})
	if err != nil || len(metas) != 1 || metas[0].displayID != "0" {
		t.Fatalf("expected single-monitor fallback \"0\", got metas=%+v err=%v", metas, err)
	}
}

func TestLinuxScreenSaverHardening(t *testing.T) {
	// 1. Unset DBUS_SESSION_BUS_ADDRESS returns false (bare headless/Xvfb).
	t.Run("unset_addr_unlocked", func(t *testing.T) {
		t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
		if linuxScreenSaverLocked(context.Background()) {
			t.Fatalf("expected unlocked when DBUS_SESSION_BUS_ADDRESS is unset")
		}
	})

	// 2. Explicitly configured yet unreachable session bus fails closed (returns true).
	t.Run("broken_addr_fails_closed", func(t *testing.T) {
		t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/dive-test-dbus.sock")
		if !linuxScreenSaverLocked(context.Background()) {
			t.Fatalf("expected fail-closed (true) when DBUS_SESSION_BUS_ADDRESS fails to connect")
		}
	})

	if strings.TrimSpace(os.Getenv("DBUS_SESSION_BUS_ADDRESS")) == "" {
		t.Skip("DBUS_SESSION_BUS_ADDRESS is unset; run under dbus-run-session")
	}

	srvConn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatalf("ConnectSessionBus failed: %v", err)
	}
	defer srvConn.Close()

	// 3. Cached session D-Bus connection is reused across calls.
	addr := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	c1, err := cachedSessionBus(addr)
	if err != nil {
		t.Fatalf("cachedSessionBus(1) failed: %v", err)
	}
	c2, err := cachedSessionBus(addr)
	if err != nil {
		t.Fatalf("cachedSessionBus(2) failed: %v", err)
	}
	if c1 != c2 {
		t.Fatalf("expected cached session D-Bus connection reuse")
	}

	// 4. org.xfce.ScreenSaver active state is respected.
	xfce := &mockScreenSaver{}
	if reply, err := srvConn.RequestName("org.xfce.ScreenSaver", dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("RequestName org.xfce.ScreenSaver failed: reply=%v err=%v", reply, err)
	}
	if err := srvConn.Export(xfce, "/org/xfce/ScreenSaver", "org.xfce.ScreenSaver"); err != nil {
		t.Fatalf("export xfce ScreenSaver failed: %v", err)
	}
	xfce.active.Store(true)
	if !linuxScreenSaverLockedWithConn(context.Background(), c1) {
		t.Fatalf("expected locked when org.xfce.ScreenSaver reports active=true")
	}
	xfce.active.Store(false)

	// 5. org.freedesktop.login1 LockedHint check via checkLogin1LockedWithConn.
	mgr := &mockLogin1Manager{sessPath: "/org/freedesktop/login1/session/c1"}
	props := &mockLogin1Props{}
	if reply, err := srvConn.RequestName("org.freedesktop.login1", dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("RequestName login1 failed: reply=%v err=%v", reply, err)
	}
	if err := srvConn.Export(mgr, "/org/freedesktop/login1", "org.freedesktop.login1.Manager"); err != nil {
		t.Fatalf("export login1 Manager failed: %v", err)
	}
	if err := srvConn.Export(props, mgr.sessPath, "org.freedesktop.DBus.Properties"); err != nil {
		t.Fatalf("export login1 Props failed: %v", err)
	}
	ctx := context.Background()
	props.locked.Store(true)
	if locked, present, err := checkLogin1LockedWithConn(ctx, c1, "", uint32(os.Getpid())); err != nil || !present || !locked {
		t.Fatalf("expected login1 locked=true present=true, got locked=%v present=%v err=%v", locked, present, err)
	}
	props.locked.Store(false)
	if locked, present, err := checkLogin1LockedWithConn(ctx, c1, "", uint32(os.Getpid())); err != nil || !present || locked {
		t.Fatalf("expected login1 locked=false present=true, got locked=%v present=%v err=%v", locked, present, err)
	}
	mgr.noSession.Store(true)
	if locked, present, err := checkLogin1LockedWithConn(ctx, c1, "", uint32(os.Getpid())); err != nil || present || locked {
		t.Fatalf("expected login1 NoSessionForPID absent, got locked=%v present=%v err=%v", locked, present, err)
	}
}

func TestPipeWireStreamErrorAndDoubleBuffer(t *testing.T) {
	handleID := pwStreamSeq.Add(1)
	st := &pwStream{
		handleID:     handleID,
		displayID:    "0",
		firstFrameCh: make(chan struct{}),
		errCh:        make(chan struct{}),
	}
	pwStreams.Store(handleID, st)
	defer pwStreams.Delete(handleID)

	// 1. Double-buffer reuse via convertPipeWireFrameInto + publishFrame + LatestFrame.
	src := make([]byte, 4*4*4)
	src[0], src[1], src[2], src[3] = 30, 20, 10, 255 // BGRx -> RGB(10,20,30)
	buf1, err := convertPipeWireFrameInto(st.takeDecodeBuf(), spaVideoFormatBGRx, 4, 4, 16, src)
	if err != nil {
		t.Fatalf("convert frame 1 failed: %v", err)
	}
	st.publishFrame(buf1)
	snap1, err := st.LatestFrame()
	if err != nil || snap1 == nil || snap1.Pix[0] != 10 || snap1.Pix[1] != 20 || snap1.Pix[2] != 30 {
		t.Fatalf("unexpected snap1=%v err=%v", snap1, err)
	}

	// Second frame reuses buffer (Wait: only 1 frame in flight, so spareBuf/decodeBuf may be nil on 2nd frame,
	// and reused from 3rd frame onwards with zero allocations).
	buf2, err := convertPipeWireFrameInto(st.takeDecodeBuf(), spaVideoFormatBGRx, 4, 4, 16, src)
	if err != nil {
		t.Fatalf("convert frame 2 failed: %v", err)
	}
	st.publishFrame(buf2)
	reused := st.takeDecodeBuf()
	if reused != buf1 {
		t.Fatalf("expected double-buffer recycle to return buf1 for frame 3")
	}
	buf3, err := convertPipeWireFrameInto(reused, spaVideoFormatBGRx, 4, 4, 16, src)
	if err != nil || buf3 != buf1 {
		t.Fatalf("expected in-place conversion reusing buf1, err=%v", err)
	}
	st.publishFrame(buf3)

	// 2. onPWStateChanged captures C error string safely and propagates via Err() and LatestFrame().
	cMsg := append([]byte("compositor lost buffer\x00ignored"), 0)
	onPWStateChanged(handleID, pwStreamStateStreaming, pwStreamStateError, unsafe.Pointer(&cMsg[0]))
	if st.Err() == nil || st.Err().Error() != "portal screencast: pipewire stream error: compositor lost buffer" {
		t.Fatalf("unexpected stream error: %v", st.Err())
	}
	if _, err := st.LatestFrame(); err == nil || err.Error() != "portal screencast: pipewire stream error: compositor lost buffer" {
		t.Fatalf("expected LatestFrame to fail with stream error, got %v", err)
	}
	if err := st.WaitFirstFrame(context.Background()); err == nil || !strings.Contains(err.Error(), "compositor lost buffer") {
		t.Fatalf("expected WaitFirstFrame to return stream error, got %v", err)
	}
}
