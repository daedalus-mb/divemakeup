//go:build linux

package executor

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	portalBusName         = "org.freedesktop.portal.Desktop"
	portalObjectPath      = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	portalRemoteDesktopIf = "org.freedesktop.portal.RemoteDesktop"
	portalRequestIf       = "org.freedesktop.portal.Request"
	portalSessionIf       = "org.freedesktop.portal.Session"

	portalDeviceKeyboard uint32 = 1
	portalDevicePointer  uint32 = 2
)

type portalRemoteDesktopBackend struct {
	mu      sync.Mutex
	conn    *dbus.Conn
	obj     dbus.BusObject
	session dbus.ObjectPath
	stream  uint32
	closed  bool
}

func randomPortalToken(prefix string) string {
	var raw [6]byte
	_, _ = rand.Read(raw[:])
	return prefix + "_" + hex.EncodeToString(raw[:])
}

func predictPortalRequestPath(conn *dbus.Conn, token string) dbus.ObjectPath {
	names := conn.Names()
	sender := ""
	for _, n := range names {
		if strings.HasPrefix(n, ":") {
			sender = strings.ReplaceAll(strings.TrimPrefix(n, ":"), ".", "_")
			break
		}
	}
	return dbus.ObjectPath("/org/freedesktop/portal/desktop/request/" + sender + "/" + token)
}

func dialPortalRemoteDesktopBackend(ctx context.Context) (*portalRemoteDesktopBackend, error) {
	conn, err := dbus.SessionBus()
	if err != nil {
		return nil, fmt.Errorf("executor: portal session dbus: %w", err)
	}
	b := &portalRemoteDesktopBackend{
		conn: conn,
		obj:  conn.Object(portalBusName, portalObjectPath),
	}
	if err := b.negotiateSessionLocked(ctx); err != nil {
		_ = b.closeLocked()
		return nil, err
	}
	return b, nil
}

func (b *portalRemoteDesktopBackend) name() string { return "wayland-portal-remotedesktop" }

func (b *portalRemoteDesktopBackend) callPortalRequestLocked(ctx context.Context, method string, token string, args ...any) (map[string]dbus.Variant, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	predictedPath := predictPortalRequestPath(b.conn, token)
	sigCh := make(chan *dbus.Signal, 4)
	b.conn.Signal(sigCh)
	defer b.conn.RemoveSignal(sigCh)

	_ = b.conn.AddMatchSignal(
		dbus.WithMatchInterface(portalRequestIf),
		dbus.WithMatchMember("Response"),
		dbus.WithMatchObjectPath(predictedPath),
	)
	defer func() {
		_ = b.conn.RemoveMatchSignal(
			dbus.WithMatchInterface(portalRequestIf),
			dbus.WithMatchMember("Response"),
			dbus.WithMatchObjectPath(predictedPath),
		)
	}()

	var reqPath dbus.ObjectPath
	call := b.obj.CallWithContext(reqCtx, portalRemoteDesktopIf+"."+method, 0, args...)
	if err := call.Store(&reqPath); err != nil {
		return nil, fmt.Errorf("executor: portal %s: %w", method, err)
	}
	if reqPath != "" && reqPath != predictedPath {
		_ = b.conn.AddMatchSignal(
			dbus.WithMatchInterface(portalRequestIf),
			dbus.WithMatchMember("Response"),
			dbus.WithMatchObjectPath(reqPath),
		)
		defer func() {
			_ = b.conn.RemoveMatchSignal(
				dbus.WithMatchInterface(portalRequestIf),
				dbus.WithMatchMember("Response"),
				dbus.WithMatchObjectPath(reqPath),
			)
		}()
	}

	for {
		select {
		case <-reqCtx.Done():
			return nil, fmt.Errorf("executor: portal %s timed out: %w", method, reqCtx.Err())
		case sig := <-sigCh:
			if sig == nil || sig.Name != portalRequestIf+".Response" {
				continue
			}
			if sig.Path != reqPath && sig.Path != predictedPath {
				continue
			}
			if len(sig.Body) < 1 {
				return nil, fmt.Errorf("executor: portal %s malformed response", method)
			}
			code, ok := sig.Body[0].(uint32)
			if !ok {
				return nil, fmt.Errorf("executor: portal %s invalid response code type", method)
			}
			if code != 0 {
				return nil, fmt.Errorf("executor: portal %s rejected/cancelled (code=%d)", method, code)
			}
			if len(sig.Body) >= 2 {
				if res, ok := sig.Body[1].(map[string]dbus.Variant); ok {
					return res, nil
				}
			}
			return map[string]dbus.Variant{}, nil
		}
	}
}

func (b *portalRemoteDesktopBackend) negotiateSessionLocked(ctx context.Context) error {
	createTok := randomPortalToken("dive_rd_create")
	sessTok := randomPortalToken("dive_rd_sess")
	res, err := b.callPortalRequestLocked(ctx, "CreateSession", createTok, map[string]dbus.Variant{
		"handle_token":         dbus.MakeVariant(createTok),
		"session_handle_token": dbus.MakeVariant(sessTok),
	})
	if err != nil {
		return err
	}
	rawSess, ok := res["session_handle"]
	if !ok {
		return errors.New("executor: portal CreateSession omitted session_handle")
	}
	sessStr, ok := rawSess.Value().(string)
	if !ok || sessStr == "" {
		return errors.New("executor: portal CreateSession invalid session_handle")
	}
	b.session = dbus.ObjectPath(sessStr)

	selTok := randomPortalToken("dive_rd_select")
	_, err = b.callPortalRequestLocked(ctx, "SelectDevices", selTok, b.session, map[string]dbus.Variant{
		"handle_token": dbus.MakeVariant(selTok),
		"types":        dbus.MakeVariant(portalDeviceKeyboard | portalDevicePointer),
	})
	if err != nil {
		return err
	}

	startTok := randomPortalToken("dive_rd_start")
	startRes, err := b.callPortalRequestLocked(ctx, "Start", startTok, b.session, "", map[string]dbus.Variant{
		"handle_token": dbus.MakeVariant(startTok),
	})
	if err != nil {
		return err
	}
	if devVar, ok := startRes["devices"]; ok {
		if mask, ok := devVar.Value().(uint32); ok && (mask&(portalDeviceKeyboard|portalDevicePointer)) == 0 {
			return errors.New("executor: portal RemoteDesktop granted zero input devices")
		}
	}
	return nil
}

func (b *portalRemoteDesktopBackend) moveAbs(ctx context.Context, pt domain.Point) error {
	if !isFinite(pt.X) || !isFinite(pt.Y) {
		return errors.New("executor: non-finite portal coordinates")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || b.session == "" {
		return errors.New("executor: portal session closed")
	}
	return b.obj.CallWithContext(
		ctx,
		portalRemoteDesktopIf+".NotifyPointerMotionAbsolute",
		0,
		b.session,
		map[string]dbus.Variant{},
		b.stream,
		pt.X,
		pt.Y,
	).Err
}

func (b *portalRemoteDesktopBackend) mouseButton(button string, pressed bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || b.session == "" {
		return errors.New("executor: portal session closed")
	}
	state := uint32(0)
	if pressed {
		state = 1
	}
	return b.obj.Call(
		portalRemoteDesktopIf+".NotifyPointerButton",
		0,
		b.session,
		map[string]dbus.Variant{},
		int32(linuxButtonCode(button)),
		state,
	).Err
}

func (b *portalRemoteDesktopBackend) scroll(dx, dy float64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || b.session == "" {
		return errors.New("executor: portal session closed")
	}
	// Match macOS/Windows sign convention: positive DeltaY scrolls UP (Portal negative vertical steps).
	if steps := int32(math.Round(-dy)); steps != 0 {
		if err := b.obj.Call(
			portalRemoteDesktopIf+".NotifyPointerAxisDiscrete",
			0,
			b.session,
			map[string]dbus.Variant{},
			wlAxisVertical,
			steps,
		).Err; err != nil {
			return err
		}
	}
	if steps := int32(math.Round(dx)); steps != 0 {
		if err := b.obj.Call(
			portalRemoteDesktopIf+".NotifyPointerAxisDiscrete",
			0,
			b.session,
			map[string]dbus.Variant{},
			wlAxisHorizontal,
			steps,
		).Err; err != nil {
			return err
		}
	}
	return nil
}

func (b *portalRemoteDesktopBackend) keyPress(ctx context.Context, token string, pressed bool, _ uint32) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || b.session == "" {
		return errors.New("executor: portal session closed")
	}
	state := uint32(0)
	if pressed {
		state = 1
	}
	if evdev, ok := linuxEvdevCode(token); ok {
		return b.obj.CallWithContext(
			ctx,
			portalRemoteDesktopIf+".NotifyKeyboardKeycode",
			0,
			b.session,
			map[string]dbus.Variant{},
			int32(evdev),
			state,
		).Err
	}
	ks, ok := linuxTokenToKeysym(token)
	if !ok {
		return fmt.Errorf("executor: unknown portal key %q", token)
	}
	return b.obj.CallWithContext(
		ctx,
		portalRemoteDesktopIf+".NotifyKeyboardKeysym",
		0,
		b.session,
		map[string]dbus.Variant{},
		int32(ks),
		state,
	).Err
}

func (b *portalRemoteDesktopBackend) typeText(ctx context.Context, text string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || b.session == "" {
		return errors.New("executor: portal session closed")
	}
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		r := runes[i]
		if r == '\r' && i+1 < len(runes) && runes[i+1] == '\n' {
			continue
		}
		ks, ok := runeToX11Keysym(r)
		if !ok {
			continue
		}
		if err := b.obj.CallWithContext(
			ctx,
			portalRemoteDesktopIf+".NotifyKeyboardKeysym",
			0,
			b.session,
			map[string]dbus.Variant{},
			int32(ks),
			uint32(1),
		).Err; err != nil {
			return err
		}
		if err := b.obj.CallWithContext(
			ctx,
			portalRemoteDesktopIf+".NotifyKeyboardKeysym",
			0,
			b.session,
			map[string]dbus.Variant{},
			int32(ks),
			uint32(0),
		).Err; err != nil {
			return err
		}
	}
	return nil
}

func (b *portalRemoteDesktopBackend) roundtrip(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || b.session == "" {
		return errors.New("executor: portal session closed")
	}
	// Query Properties.Get as a lightweight ordered D-Bus barrier on the portal connection.
	var v dbus.Variant
	return b.obj.CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, portalRemoteDesktopIf, "AvailableDeviceTypes").Store(&v)
}

func (b *portalRemoteDesktopBackend) closeLocked() error {
	if b.closed {
		return nil
	}
	b.closed = true
	if b.session != "" && b.conn != nil {
		_ = b.conn.Object(portalBusName, b.session).Call(portalSessionIf+".Close", 0).Err
		b.session = ""
	}
	// Note: dbus.SessionBus() returns a shared process-wide bus connection; do not close it directly.
	return nil
}

func (b *portalRemoteDesktopBackend) close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closeLocked()
}
