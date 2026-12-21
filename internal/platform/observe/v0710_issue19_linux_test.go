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
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestIssue19ParseLinuxProcStatusUIDsAndIntegrity(t *testing.T) {
	cases := []struct {
		name     string
		pid      int
		status   string
		err      error
		selfEUID int
		want     domain.IntegrityLevel
	}{
		{
			name:     "normal_user_window",
			pid:      1234,
			status:   "Name:\tdeepin-terminal\nUid:\t1000\t1000\t1000\t1000\nGid:\t1000\t1000\t1000\t1000\n",
			selfEUID: 1000,
			want:     domain.IntegrityMedium,
		},
		{
			name:     "root_window_in_user_session_blocked",
			pid:      2222,
			status:   "Name:\tpkexec-gui\nUid:\t0\t0\t0\t0\n",
			selfEUID: 1000,
			want:     domain.IntegrityHigh,
		},
		{
			name:     "setuid_root_euid_blocked",
			pid:      2223,
			status:   "Name:\tprivileged-tool\nUid:\t1000\t0\t1000\t0\n",
			selfEUID: 1000,
			want:     domain.IntegrityHigh,
		},
		{
			name:     "saved_root_suid_blocked",
			pid:      2224,
			status:   "Name:\tsudo-helper\nUid:\t1000\t1000\t0\t1000\n",
			selfEUID: 1000,
			want:     domain.IntegrityHigh,
		},
		{
			name:     "root_container_matches_session_uid",
			pid:      3333,
			status:   "Name:\ttest-app\nUid:\t0\t0\t0\t0\n",
			selfEUID: 0,
			want:     domain.IntegrityMedium,
		},
		{
			name:     "unreadable_status_fail_closed",
			pid:      4444,
			err:      os.ErrPermission,
			selfEUID: 1000,
			want:     domain.IntegrityUnknown,
		},
		{
			name:     "missing_uid_line_fail_closed",
			pid:      4445,
			status:   "Name:\tbroken\nState:\tS (sleeping)\n",
			selfEUID: 1000,
			want:     domain.IntegrityUnknown,
		},
		{
			name:     "malformed_uid_line_fail_closed",
			pid:      4446,
			status:   "Uid:\t1000\tbad\n",
			selfEUID: 1000,
			want:     domain.IntegrityUnknown,
		},
		{
			name:     "legacy_no_pid_x11_window",
			pid:      0,
			selfEUID: 1000,
			want:     domain.IntegrityMedium,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyLinuxWindowIntegrity(tc.pid, tc.status, tc.err, tc.selfEUID)
			if got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}

	ruid, euid, suid, ok := parseLinuxProcStatusUIDs("Name:\tapp\nUid:\t1001\t1002\t1003\t1004\n")
	if !ok || ruid != 1001 || euid != 1002 || suid != 1003 {
		t.Fatalf("unexpected parsed UIDs: ruid=%d euid=%d suid=%d ok=%v", ruid, euid, suid, ok)
	}

	if got := readLinuxWindowIntegrity(os.Getpid()); got != domain.IntegrityMedium {
		t.Fatalf("readLinuxWindowIntegrity(self) = %v, want IntegrityMedium", got)
	}
}

func TestIssue19WaylandDesktopIntegrity(t *testing.T) {
	ctx := context.Background()
	lockedFlag := false
	b := newLinuxWaylandBackendWithOptions(linuxWaylandOptions{
		enumerateOutputs: func(context.Context) ([]domain.DisplayInfo, error) {
			return []domain.DisplayInfo{{
				ID:             "0",
				LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
				PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
				ScaleFactor:    1,
				IsPrimary:      true,
			}}, nil
		},
		isLocked: func(context.Context, *dbus.Conn) bool { return lockedFlag },
	})

	unlockedWin, _, err := b.ActiveWindow(ctx, nil)
	if err != nil {
		t.Fatalf("ActiveWindow(unlocked) failed: %v", err)
	}
	if unlockedWin.WindowID != "wayland-desktop" || unlockedWin.Integrity != domain.IntegrityMedium || unlockedWin.IsSecureInput {
		t.Fatalf("unexpected unlocked wayland-desktop window: %+v", unlockedWin)
	}

	lockedFlag = true
	lockedWin, _, err := b.ActiveWindow(ctx, nil)
	if err != nil {
		t.Fatalf("ActiveWindow(locked) failed: %v", err)
	}
	if lockedWin.WindowID != "wayland-desktop" || lockedWin.Integrity != domain.IntegritySystem || !lockedWin.IsSecureInput || !lockedWin.SensitiveApp {
		t.Fatalf("unexpected locked wayland-desktop window: %+v", lockedWin)
	}
}

func TestIssue19DBusScreenSaverAndLogin1AbsentErrors(t *testing.T) {
	if linuxScreenSaverTimeout < 350*time.Millisecond {
		t.Fatalf("expected linuxScreenSaverTimeout >= 350ms, got %v", linuxScreenSaverTimeout)
	}

	absentNames := []string{
		"org.freedesktop.DBus.Error.ServiceUnknown",
		"org.freedesktop.DBus.Error.NameHasNoOwner",
		"org.freedesktop.DBus.Error.UnknownObject",
		"org.freedesktop.DBus.Error.UnknownInterface",
		"org.freedesktop.DBus.Error.UnknownMethod",
		"org.freedesktop.DBus.Error.UnknownProperty",
		"org.freedesktop.DBus.Error.Spawn.ServiceNotFound",
		"org.freedesktop.DBus.Error.Spawn.ChildExited",
		"org.freedesktop.DBus.Error.Spawn.ExecFailed",
		"org.freedesktop.DBus.Error.Spawn.Failed",
		"org.freedesktop.DBus.Error.NotSupported",
		"org.freedesktop.DBus.Error.InvalidArgs",
		"org.freedesktop.login1.NoSuchSession",
		"org.freedesktop.login1.Error.NoSuchSession",
		"org.freedesktop.login1.NoSessionForPID",
		"org.freedesktop.login1.Error.NoSessionForPID",
		"org.freedesktop.login1.NoSessionForUID",
		"org.freedesktop.login1.Error.NoSessionForUID",
	}
	for _, name := range absentNames {
		if !isDBusServiceAbsentError(dbus.Error{Name: name}) {
			t.Fatalf("expected isDBusServiceAbsentError(%q) == true", name)
		}
	}

	failClosedNames := []string{
		"org.freedesktop.DBus.Error.AccessDenied",
		"org.freedesktop.DBus.Error.Timeout",
		"org.freedesktop.DBus.Error.NoReply",
		"org.freedesktop.DBus.Error.Disconnected",
	}
	for _, name := range failClosedNames {
		if isDBusServiceAbsentError(dbus.Error{Name: name}) {
			t.Fatalf("expected isDBusServiceAbsentError(%q) == false", name)
		}
	}
	if isDBusServiceAbsentError(errors.New("plain error")) {
		t.Fatalf("expected non-DBus error to return false")
	}

	if got := parseLogin1DisplaySessionPath(dbus.MakeVariant([]any{"c2", dbus.ObjectPath("/org/freedesktop/login1/session/c2")})); got != "/org/freedesktop/login1/session/c2" {
		t.Fatalf("unexpected display session path: %q", got)
	}
	if got := parseLogin1DisplaySessionPath(dbus.MakeVariant([]any{"", dbus.ObjectPath("/")})); got != "" {
		t.Fatalf("expected empty session path for sentinel (\"\", \"/\"), got %q", got)
	}
	if got := parseLogin1DisplaySessionPath(dbus.Variant{}); got != "" {
		t.Fatalf("expected empty session path for zero variant, got %q", got)
	}
}

type mockLogin1FallbackManager struct {
	errName atomic.Value
}

func (m *mockLogin1FallbackManager) GetSession(string) (dbus.ObjectPath, *dbus.Error) {
	return "", dbus.MakeFailedError(errors.New("unused"))
}

func (m *mockLogin1FallbackManager) GetSessionByPID(uint32) (dbus.ObjectPath, *dbus.Error) {
	name := "org.freedesktop.login1.Error.NoSessionForPID"
	if v, ok := m.errName.Load().(string); ok && v != "" {
		name = v
	}
	return "", &dbus.Error{Name: name, Body: []any{"no session for pid"}}
}

type mockLogin1UserProps struct {
	displaySessionID   atomic.Value
	displaySessionPath atomic.Value
}

func (p *mockLogin1UserProps) Get(iface, prop string) (dbus.Variant, *dbus.Error) {
	if iface == "org.freedesktop.login1.User" && prop == "Display" {
		id, _ := p.displaySessionID.Load().(string)
		path, _ := p.displaySessionPath.Load().(dbus.ObjectPath)
		return dbus.MakeVariant(struct {
			ID   string
			Path dbus.ObjectPath
		}{ID: id, Path: path}), nil
	}
	return dbus.Variant{}, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownProperty"}
}

func TestIssue19Login1UserDisplayFallback(t *testing.T) {
	if strings.TrimSpace(os.Getenv("DBUS_SESSION_BUS_ADDRESS")) == "" {
		t.Skip("DBUS_SESSION_BUS_ADDRESS is unset; run under dbus-run-session")
	}

	srvConn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatalf("ConnectSessionBus (server) failed: %v", err)
	}
	defer srvConn.Close()

	cliConn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatalf("ConnectSessionBus (client) failed: %v", err)
	}
	defer cliConn.Close()

	mgr := &mockLogin1FallbackManager{}
	userProps := &mockLogin1UserProps{}
	sessProps := &mockLogin1Props{}
	sessPath := dbus.ObjectPath("/org/freedesktop/login1/session/c99")

	if reply, err := srvConn.RequestName("org.freedesktop.login1", dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("RequestName login1 failed: reply=%v err=%v", reply, err)
	}
	defer func() { _, _ = srvConn.ReleaseName("org.freedesktop.login1") }()

	if err := srvConn.Export(mgr, "/org/freedesktop/login1", "org.freedesktop.login1.Manager"); err != nil {
		t.Fatalf("export login1 Manager failed: %v", err)
	}
	if err := srvConn.Export(userProps, "/org/freedesktop/login1/user/self", "org.freedesktop.DBus.Properties"); err != nil {
		t.Fatalf("export login1 User props failed: %v", err)
	}
	if err := srvConn.Export(sessProps, sessPath, "org.freedesktop.DBus.Properties"); err != nil {
		t.Fatalf("export login1 Session props failed: %v", err)
	}

	ctx := context.Background()

	// 1. User has graphical session c99, unlocked.
	userProps.displaySessionID.Store("c99")
	userProps.displaySessionPath.Store(sessPath)
	sessProps.locked.Store(false)
	if locked, present, err := checkLogin1LockedWithConn(ctx, cliConn, "", uint32(os.Getpid())); err != nil || !present || locked {
		t.Fatalf("expected unlocked fallback session, got locked=%v present=%v err=%v", locked, present, err)
	}

	// 2. User has graphical session c99, locked.
	sessProps.locked.Store(true)
	if locked, present, err := checkLogin1LockedWithConn(ctx, cliConn, "", uint32(os.Getpid())); err != nil || !present || !locked {
		t.Fatalf("expected locked fallback session, got locked=%v present=%v err=%v", locked, present, err)
	}

	// 3. User has NO graphical display session ("", "/"): treat as absent, never false-lock.
	userProps.displaySessionID.Store("")
	userProps.displaySessionPath.Store(dbus.ObjectPath("/"))
	if locked, present, err := checkLogin1LockedWithConn(ctx, cliConn, "", uint32(os.Getpid())); err != nil || present || locked {
		t.Fatalf("expected absent when User.Display is empty sentinel, got locked=%v present=%v err=%v", locked, present, err)
	}
}

func TestIssue19X11FocusProxyInheritanceXvfb(t *testing.T) {
	dispEnv := strings.TrimSpace(os.Getenv("DISPLAY"))
	if dispEnv == "" {
		t.Skip("DISPLAY is unset; run under xvfb-run")
	}

	// Keep one X11 display connection open across subtests so Xvfb does not reset between them.
	b := newLinuxX11Backend()
	defer func() { _ = b.Close() }()
	initCtx, initCancel := context.WithTimeout(context.Background(), 5*time.Second)
	if _, err := b.Displays(initCtx); err != nil {
		initCancel()
		t.Fatalf("initial X11 Displays failed: %v", err)
	}
	initCancel()

	t.Run("parent_frame_inheritance", func(t *testing.T) {
		conn, err := dialAndCreateIssue19ProxyWindow(dispEnv, uint32(os.Getpid()), "ProxyParentClass", "Proxy Parent Title", false)
		if err != nil {
			t.Fatalf("setup parent+proxy X11 windows failed: %v", err)
		}
		defer conn.Close()
		time.Sleep(50 * time.Millisecond)

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		win, _, err := b.ActiveWindow(ctx, nil)
		if err != nil {
			t.Fatalf("ActiveWindow failed: %v", err)
		}
		if win.PID != os.Getpid() || win.AppID != "ProxyParentClass" || win.Title != "Proxy Parent Title" {
			t.Fatalf("expected inherited parent metadata, got %+v", win)
		}
		if win.Integrity != domain.IntegrityMedium {
			t.Fatalf("expected IntegrityMedium, got %v", win.Integrity)
		}
	})

	t.Run("wm_client_leader_inheritance", func(t *testing.T) {
		conn, err := dialAndCreateIssue19ProxyWindow(dispEnv, uint32(os.Getpid()), "LeaderAppClass", "Leader Window Title", true)
		if err != nil {
			t.Fatalf("setup leader+proxy X11 windows failed: %v", err)
		}
		defer conn.Close()
		time.Sleep(50 * time.Millisecond)

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		win, _, err := b.ActiveWindow(ctx, nil)
		if err != nil {
			t.Fatalf("ActiveWindow failed: %v", err)
		}
		if win.PID != os.Getpid() || win.AppID != "LeaderAppClass" || win.Title != "Leader Window Title" {
			t.Fatalf("expected inherited WM_CLIENT_LEADER metadata, got %+v", win)
		}
		if win.Integrity != domain.IntegrityMedium {
			t.Fatalf("expected IntegrityMedium, got %v", win.Integrity)
		}
	})
}

func dialAndCreateIssue19ProxyWindow(
	dispEnv string,
	pid uint32,
	wmClass, title string,
	useClientLeader bool,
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
	setup = append(setup, 'l', 0)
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

	ownerWin := resIDBase + 1
	childWin := resIDBase + 2

	internAtom := func(name string) (uint32, error) {
		req := make([]byte, 8+len(name)+pad4(len(name)))
		req[0] = 16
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
			return 0, fmt.Errorf("InternAtom(%s) failed", name)
		}
		return binary.LittleEndian.Uint32(rep[8:12]), nil
	}

	atomPID, err := internAtom("_NET_WM_PID")
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	atomActive, err := internAtom("_NET_ACTIVE_WINDOW")
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	atomLeader, err := internAtom("WM_CLIENT_LEADER")
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	atomWMClass := uint32(67)
	atomWMName := uint32(39)
	atomCard := uint32(6)
	atomString := uint32(31)
	atomWindow := uint32(33)

	createWin := func(wid, parent uint32, x, y, w, h int16) error {
		req := make([]byte, 36)
		req[0] = 1
		binary.LittleEndian.PutUint16(req[2:4], uint16(len(req)/4))
		binary.LittleEndian.PutUint32(req[4:8], wid)
		binary.LittleEndian.PutUint32(req[8:12], parent)
		binary.LittleEndian.PutUint16(req[12:14], uint16(x))
		binary.LittleEndian.PutUint16(req[14:16], uint16(y))
		binary.LittleEndian.PutUint16(req[16:18], uint16(w))
		binary.LittleEndian.PutUint16(req[18:20], uint16(h))
		binary.LittleEndian.PutUint16(req[22:24], 1)
		binary.LittleEndian.PutUint32(req[24:28], rootVisual)
		binary.LittleEndian.PutUint32(req[28:32], 0x2)
		binary.LittleEndian.PutUint32(req[32:36], 0x00112233)
		_, err := conn.Write(req)
		return err
	}
	changeProp := func(target, prop, typ uint32, format byte, data []byte) error {
		nitems := len(data)
		if format == 32 {
			nitems /= 4
		}
		req := make([]byte, 24+len(data)+pad4(len(data)))
		req[0] = 18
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
	mapWin := func(wid uint32) error {
		var req [8]byte
		req[0] = 8
		binary.LittleEndian.PutUint16(req[2:4], 2)
		binary.LittleEndian.PutUint32(req[4:8], wid)
		_, err := conn.Write(req[:])
		return err
	}

	parentForChild := ownerWin
	if useClientLeader {
		parentForChild = rootWin
	}
	if err := createWin(ownerWin, rootWin, 40, 40, 300, 200); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := createWin(childWin, parentForChild, 0, 0, 100, 80); err != nil {
		_ = conn.Close()
		return nil, err
	}

	var u32 [4]byte
	binary.LittleEndian.PutUint32(u32[:], pid)
	if err := changeProp(ownerWin, atomPID, atomCard, 32, u32[:]); err != nil {
		_ = conn.Close()
		return nil, err
	}
	classData := append([]byte("proxy\x00"), []byte(wmClass+"\x00")...)
	if err := changeProp(ownerWin, atomWMClass, atomString, 8, classData); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := changeProp(ownerWin, atomWMName, atomString, 8, []byte(title)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if useClientLeader {
		binary.LittleEndian.PutUint32(u32[:], ownerWin)
		if err := changeProp(childWin, atomLeader, atomWindow, 32, u32[:]); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	binary.LittleEndian.PutUint32(u32[:], childWin)
	if err := changeProp(rootWin, atomActive, atomWindow, 32, u32[:]); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := mapWin(ownerWin); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := mapWin(childWin); err != nil {
		_ = conn.Close()
		return nil, err
	}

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
	return conn, nil
}
