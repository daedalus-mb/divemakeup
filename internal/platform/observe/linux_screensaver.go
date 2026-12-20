//go:build linux

package observe

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

const linuxScreenSaverTimeout = 150 * time.Millisecond

type screenSaverTarget struct {
	busName string
	path    dbus.ObjectPath
	iface   string
}

var defaultScreenSaverTargets = []screenSaverTarget{
	{
		busName: "org.freedesktop.ScreenSaver",
		path:    "/org/freedesktop/ScreenSaver",
		iface:   "org.freedesktop.ScreenSaver",
	},
	{
		busName: "org.gnome.ScreenSaver",
		path:    "/org/gnome/ScreenSaver",
		iface:   "org.gnome.ScreenSaver",
	},
	{
		busName: "org.xfce.ScreenSaver",
		path:    "/org/xfce/ScreenSaver",
		iface:   "org.xfce.ScreenSaver",
	},
}

var (
	screenSaverSessionMu   sync.Mutex
	screenSaverSessionAddr string
	screenSaverSessionConn *dbus.Conn

	screenSaverSystemMu   sync.Mutex
	screenSaverSystemConn *dbus.Conn
)

func cachedSessionBus(addr string) (*dbus.Conn, error) {
	screenSaverSessionMu.Lock()
	defer screenSaverSessionMu.Unlock()

	if screenSaverSessionConn != nil && screenSaverSessionConn.Connected() && screenSaverSessionAddr == addr {
		return screenSaverSessionConn, nil
	}
	if screenSaverSessionConn != nil {
		_ = screenSaverSessionConn.Close()
		screenSaverSessionConn = nil
		screenSaverSessionAddr = ""
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	screenSaverSessionConn = conn
	screenSaverSessionAddr = addr
	return conn, nil
}

func cachedSystemBus() (*dbus.Conn, error) {
	screenSaverSystemMu.Lock()
	defer screenSaverSystemMu.Unlock()

	if screenSaverSystemConn != nil && screenSaverSystemConn.Connected() {
		return screenSaverSystemConn, nil
	}
	if screenSaverSystemConn != nil {
		_ = screenSaverSystemConn.Close()
		screenSaverSystemConn = nil
	}
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return nil, err
	}
	screenSaverSystemConn = conn
	return conn, nil
}

// linuxScreenSaverLocked checks org.freedesktop.ScreenSaver, org.gnome.ScreenSaver,
// org.xfce.ScreenSaver on the cached session D-Bus, and org.freedesktop.login1 LockedHint
// on the cached system D-Bus (when available), each with a tight 150ms timeout.
// It fails closed (returns true) when DBUS_SESSION_BUS_ADDRESS is set yet connecting fails,
// or when any lock provider reports active or errors unexpectedly. It returns false only
// when no session bus address exists (bare headless/Xvfb) or when queried providers are
// explicitly unlocked / absent on a working bus.
func linuxScreenSaverLocked(ctx context.Context) bool {
	addr := strings.TrimSpace(os.Getenv("DBUS_SESSION_BUS_ADDRESS"))
	if addr == "" {
		return false
	}
	conn, err := cachedSessionBus(addr)
	if err != nil {
		// Fail closed: session bus is explicitly configured yet unreachable/unauthenticated.
		return true
	}
	return linuxScreenSaverLockedWithConn(ctx, conn)
}

func linuxScreenSaverLockedWithConn(ctx context.Context, conn *dbus.Conn) bool {
	if conn == nil {
		return strings.TrimSpace(os.Getenv("DBUS_SESSION_BUS_ADDRESS")) != ""
	}
	if ctx == nil {
		ctx = context.Background()
	}
	for _, target := range defaultScreenSaverTargets {
		locked, present, err := checkScreenSaverService(ctx, conn, target.busName, target.path, target.iface)
		if !present {
			continue
		}
		if err != nil || locked {
			// Fail closed whenever a screensaver service exists and reports active or cannot answer.
			return true
		}
	}
	if sysConn, err := cachedSystemBus(); err == nil && sysConn != nil {
		locked, present, err := checkLogin1LockedWithConn(ctx, sysConn, strings.TrimSpace(os.Getenv("XDG_SESSION_ID")), uint32(os.Getpid()))
		if present && (err != nil || locked) {
			return true
		}
	}
	return false
}

func checkScreenSaverService(ctx context.Context, conn *dbus.Conn, busName string, path dbus.ObjectPath, iface string) (locked bool, present bool, err error) {
	callCtx, cancel := context.WithTimeout(ctx, linuxScreenSaverTimeout)
	defer cancel()

	var active bool
	obj := conn.Object(busName, path)
	call := obj.CallWithContext(callCtx, iface+".GetActive", 0)
	if call.Err != nil {
		if isDBusServiceAbsentError(call.Err) {
			return false, false, nil
		}
		return true, true, call.Err
	}
	if err := call.Store(&active); err != nil {
		return true, true, err
	}
	return active, true, nil
}

func checkLogin1LockedWithConn(ctx context.Context, sysConn *dbus.Conn, sessionID string, pid uint32) (locked bool, present bool, err error) {
	if sysConn == nil {
		return false, false, nil
	}
	callCtx, cancel := context.WithTimeout(ctx, linuxScreenSaverTimeout)
	defer cancel()

	mgr := sysConn.Object("org.freedesktop.login1", "/org/freedesktop/login1")
	var sessionPath dbus.ObjectPath
	var call *dbus.Call
	if sessionID != "" {
		call = mgr.CallWithContext(callCtx, "org.freedesktop.login1.Manager.GetSession", 0, sessionID)
	} else {
		call = mgr.CallWithContext(callCtx, "org.freedesktop.login1.Manager.GetSessionByPID", 0, pid)
	}
	if call.Err != nil {
		if isDBusServiceAbsentError(call.Err) {
			return false, false, nil
		}
		return true, true, call.Err
	}
	if err := call.Store(&sessionPath); err != nil {
		return true, true, err
	}
	if sessionPath == "" {
		return false, false, nil
	}

	var lockedVariant dbus.Variant
	sessObj := sysConn.Object("org.freedesktop.login1", sessionPath)
	propCall := sessObj.CallWithContext(callCtx, "org.freedesktop.DBus.Properties.Get", 0, "org.freedesktop.login1.Session", "LockedHint")
	if propCall.Err != nil {
		if isDBusServiceAbsentError(propCall.Err) {
			return false, false, nil
		}
		return true, true, propCall.Err
	}
	if err := propCall.Store(&lockedVariant); err != nil {
		return true, true, err
	}
	val, ok := lockedVariant.Value().(bool)
	if !ok {
		return true, true, errors.New("login1: LockedHint property is not bool")
	}
	return val, true, nil
}

func isDBusServiceAbsentError(err error) bool {
	var dbusErr dbus.Error
	if !errors.As(err, &dbusErr) {
		return false
	}
	switch dbusErr.Name {
	case "org.freedesktop.DBus.Error.ServiceUnknown",
		"org.freedesktop.DBus.Error.NameHasNoOwner",
		"org.freedesktop.DBus.Error.UnknownObject",
		"org.freedesktop.DBus.Error.UnknownInterface",
		"org.freedesktop.DBus.Error.UnknownMethod",
		"org.freedesktop.DBus.Error.UnknownProperty",
		"org.freedesktop.login1.NoSuchSession",
		"org.freedesktop.login1.NoSessionForPID":
		return true
	default:
		return false
	}
}
