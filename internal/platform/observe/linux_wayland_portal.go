//go:build linux

package observe

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/privacy"
)

const (
	portalDefaultBusName   = "org.freedesktop.portal.Desktop"
	portalDefaultObjPath   = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	portalScreenCastIface  = "org.freedesktop.portal.ScreenCast"
	portalRequestIface     = "org.freedesktop.portal.Request"
	portalSessionIface     = "org.freedesktop.portal.Session"
	portalSourceMonitor    = uint32(1)
	portalCursorEmbedded   = uint32(2)
	portalPersistPermanent = uint32(2)
	portalFirstFrameWait   = 3 * time.Second
)

type portalStreamMeta struct {
	nodeID    uint32
	displayID string
	display   domain.DisplayInfo
	consumer  pwStreamConsumer
}

type linuxWaylandOptions struct {
	busName          string
	objectPath       dbus.ObjectPath
	tokenStore       *PortalTokenStore
	dialBus          func() (*dbus.Conn, error)
	connectSession   func(ctx context.Context, pwFD int, targets []portalStreamMeta) (pwSessionCloser, []pwStreamConsumer, error)
	enumerateOutputs func(ctx context.Context) ([]domain.DisplayInfo, error)
	isLocked         func(ctx context.Context, conn *dbus.Conn) bool
}

type linuxWaylandBackend struct {
	opts     linuxWaylandOptions
	tokenSeq atomic.Uint64

	// prepMu serializes Portal negotiation WITHOUT holding stateMu so Close/ActiveWindow never deadlock.
	prepMu sync.Mutex

	mu            sync.Mutex
	conn          *dbus.Conn
	portalOwner   string
	sessionHandle dbus.ObjectPath
	pwSession     pwSessionCloser
	streams       []portalStreamMeta
	prepared      bool
	closed        bool
	prepCancel    context.CancelFunc
}

func newLinuxWaylandBackend() *linuxWaylandBackend {
	return newLinuxWaylandBackendWithOptions(linuxWaylandOptions{})
}

func newLinuxWaylandBackendWithOptions(opts linuxWaylandOptions) *linuxWaylandBackend {
	if opts.busName == "" {
		opts.busName = portalDefaultBusName
	}
	if opts.objectPath == "" {
		opts.objectPath = portalDefaultObjPath
	}
	if opts.dialBus == nil {
		opts.dialBus = func() (*dbus.Conn, error) {
			return dbus.ConnectSessionBus()
		}
	}
	if opts.connectSession == nil {
		opts.connectSession = connectPipeWireSession
	}
	if opts.enumerateOutputs == nil {
		opts.enumerateOutputs = enumerateWaylandOutputs
	}
	if opts.isLocked == nil {
		opts.isLocked = func(ctx context.Context, conn *dbus.Conn) bool {
			if conn != nil {
				return linuxScreenSaverLockedWithConn(ctx, conn)
			}
			return linuxScreenSaverLocked(ctx)
		}
	}
	return &linuxWaylandBackend{opts: opts}
}

func (b *linuxWaylandBackend) Name() string { return "linux-wayland-portal-pipewire" }

func (b *linuxWaylandBackend) Displays(ctx context.Context) ([]domain.DisplayInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("portal screencast: %w", err)
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, errors.New("portal screencast: backend closed")
	}
	if len(b.streams) > 0 {
		out := make([]domain.DisplayInfo, len(b.streams))
		for i, st := range b.streams {
			out[i] = st.display
		}
		b.mu.Unlock()
		return out, nil
	}
	b.mu.Unlock()

	if outs, err := b.opts.enumerateOutputs(ctx); err == nil && len(outs) > 0 {
		return outs, nil
	}
	return nil, fmt.Errorf("portal screencast: %w: no active Wayland outputs or portal streams", ErrUnsupportedPlatform)
}

func (b *linuxWaylandBackend) ActiveWindow(ctx context.Context, _ []int) (domain.WindowIdentity, *domain.WindowIdentity, error) {
	if err := ctx.Err(); err != nil {
		return domain.WindowIdentity{}, nil, fmt.Errorf("portal screencast: %w", err)
	}
	b.mu.Lock()
	conn := b.conn
	var primaryBounds domain.Rect
	if len(b.streams) > 0 {
		primaryBounds = b.streams[0].display.LogicalBounds
	}
	b.mu.Unlock()

	locked := b.opts.isLocked(ctx, conn)
	if !primaryBounds.Valid() {
		if outs, err := b.opts.enumerateOutputs(ctx); err == nil && len(outs) > 0 {
			primaryBounds = outs[0].LogicalBounds
		}
	}
	integrity := domain.IntegrityMedium
	if locked {
		integrity = domain.IntegritySystem
	}
	return domain.WindowIdentity{
		WindowID:      "wayland-desktop",
		AppID:         "wayland-compositor",
		Bounds:        primaryBounds,
		Integrity:     integrity,
		IsSecureInput: locked,
		SensitiveApp:  locked,
	}, nil, nil
}

func (b *linuxWaylandBackend) ActiveDisplayID(_ context.Context, displays []domain.DisplayInfo, _ domain.WindowIdentity) string {
	return primaryDisplayID(displays)
}

func ensurePortalStreamErrorPrefix(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if strings.HasPrefix(msg, "portal screencast: pipewire stream error:") {
		return err
	}
	return fmt.Errorf("portal screencast: pipewire stream error: %w", err)
}

func (b *linuxWaylandBackend) sessionErrLocked() error {
	if b.pwSession != nil {
		if err := b.pwSession.Err(); err != nil {
			return ensurePortalStreamErrorPrefix(err)
		}
	}
	for _, st := range b.streams {
		if st.consumer != nil {
			if err := st.consumer.Err(); err != nil {
				return ensurePortalStreamErrorPrefix(err)
			}
		}
	}
	return nil
}

func (b *linuxWaylandBackend) takeSessionLocked() (pwSessionCloser, []portalStreamMeta, dbus.ObjectPath, string, *dbus.Conn) {
	pwSess := b.pwSession
	b.pwSession = nil
	streams := b.streams
	b.streams = nil
	sessionPath := b.sessionHandle
	b.sessionHandle = ""
	owner := b.portalOwner
	b.portalOwner = ""
	b.prepared = false
	return pwSess, streams, sessionPath, owner, b.conn
}

func (b *linuxWaylandBackend) teardownSession(conn *dbus.Conn, owner string, sessionPath dbus.ObjectPath, pwSess pwSessionCloser, streams []portalStreamMeta) {
	for _, st := range streams {
		if st.consumer != nil {
			_ = st.consumer.Close()
		}
	}
	if pwSess != nil {
		_ = pwSess.Close()
	}
	if conn != nil && sessionPath != "" {
		b.closeRemoteSession(conn, owner, sessionPath)
	}
}

func (b *linuxWaylandBackend) PrepareCapture(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("portal screencast: %w", err)
	}

	b.prepMu.Lock()
	defer b.prepMu.Unlock()

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return errors.New("portal screencast: backend closed")
	}
	if b.prepared && len(b.streams) > 0 {
		if err := b.sessionErrLocked(); err != nil {
			pwSess, streams, sessPath, owner, conn := b.takeSessionLocked()
			b.mu.Unlock()
			b.teardownSession(conn, owner, sessPath, pwSess, streams)
			return err
		}
		b.mu.Unlock()
		return nil
	}
	prepCtx, cancel := context.WithCancel(ctx)
	b.prepCancel = cancel
	b.mu.Unlock()
	defer func() {
		cancel()
		b.mu.Lock()
		b.prepCancel = nil
		b.mu.Unlock()
	}()

	conn, err := b.ensureBusConn()
	if err != nil {
		return err
	}

	portalOwner, err := b.resolvePortalOwner(prepCtx, conn)
	if err != nil {
		return err
	}

	var savedToken string
	if b.opts.tokenStore != nil && b.opts.tokenStore.Load != nil {
		if tok, loadErr := b.opts.tokenStore.Load(); loadErr == nil {
			savedToken = strings.TrimSpace(tok)
		}
	}
	sessionHandle, streams, err := b.negotiatePortalSession(prepCtx, conn, portalOwner, savedToken)
	if err != nil && errors.Is(err, errPortalStaleToken) && savedToken != "" {
		// Retry once cleanly without the stale restore token.
		if b.opts.tokenStore != nil && b.opts.tokenStore.Clear != nil {
			_ = b.opts.tokenStore.Clear()
		}
		sessionHandle, streams, err = b.negotiatePortalSession(prepCtx, conn, portalOwner, "")
	}
	if err != nil {
		return err
	}

	// Open PipeWire remote FD using the authenticated unique bus owner.
	var pwFD dbus.UnixFD
	obj := conn.Object(portalOwner, b.opts.objectPath)
	call := obj.CallWithContext(prepCtx, portalScreenCastIface+".OpenPipeWireRemote", 0, sessionHandle, map[string]dbus.Variant{})
	if call.Err != nil {
		b.closeRemoteSession(conn, portalOwner, sessionHandle)
		return fmt.Errorf("portal screencast: OpenPipeWireRemote failed: %w", call.Err)
	}
	if err := call.Store(&pwFD); err != nil {
		b.closeRemoteSession(conn, portalOwner, sessionHandle)
		return fmt.Errorf("portal screencast: decode PipeWire remote FD: %w", err)
	}

	pwFDInt := int(pwFD)
	pwFDOwned := false
	defer func() {
		if !pwFDOwned && pwFDInt >= 0 {
			_ = syscall.Close(pwFDInt)
		}
	}()

	wlOutputs, _ := b.opts.enumerateOutputs(prepCtx)
	metas, err := alignPortalStreamsWithOutputs(streams, wlOutputs)
	if err != nil {
		b.closeRemoteSession(conn, portalOwner, sessionHandle)
		return err
	}

	waitLimit := portalFirstFrameWait
	if dl, ok := prepCtx.Deadline(); ok {
		if rem := time.Until(dl); rem < waitLimit {
			waitLimit = rem
		}
	}

	// Hand FD ownership exclusively to connectSession (which closes it only before pw_context_connect_fd).
	pwFDOwned = true
	pwSess, consumers, err := b.opts.connectSession(prepCtx, pwFDInt, metas)
	if err != nil {
		b.closeRemoteSession(conn, portalOwner, sessionHandle)
		if strings.HasPrefix(err.Error(), "portal screencast:") {
			return err
		}
		return fmt.Errorf("portal screencast: %w", err)
	}
	if len(consumers) != len(metas) {
		b.teardownSession(conn, portalOwner, sessionHandle, pwSess, nil)
		return fmt.Errorf("portal screencast: pipewire session returned %d streams for %d targets", len(consumers), len(metas))
	}
	for i := range metas {
		metas[i].consumer = consumers[i]
	}

	cleanupOpened := func() {
		b.teardownSession(conn, portalOwner, sessionHandle, pwSess, metas)
	}

	waitCtx, waitCancel := context.WithTimeout(prepCtx, waitLimit)
	defer waitCancel()
	for _, meta := range metas {
		if err := meta.consumer.WaitFirstFrame(waitCtx); err != nil {
			cleanupOpened()
			if strings.Contains(err.Error(), "pipewire stream error") {
				return ensurePortalStreamErrorPrefix(err)
			}
			return fmt.Errorf("portal screencast: waiting for initial PipeWire frame (display %s): %w", meta.displayID, err)
		}
	}

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		cleanupOpened()
		return errors.New("portal screencast: backend closed during portal setup")
	}
	b.portalOwner = portalOwner
	b.sessionHandle = sessionHandle
	b.pwSession = pwSess
	b.streams = metas
	b.prepared = true
	b.mu.Unlock()
	return nil
}

func (b *linuxWaylandBackend) CaptureDisplays(
	ctx context.Context,
	displays []domain.DisplayInfo,
	_ []int,
	_ []uint64,
	_ SensitiveClassifier,
) ([]privacy.RawDisplayFrame, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("portal screencast: %w", err)
	}
	if len(displays) == 0 {
		return nil, fmt.Errorf("portal screencast: %w", privacy.ErrNoAuthorizedDisplay)
	}

	b.mu.Lock()
	ready := b.prepared && len(b.streams) > 0
	if ready {
		if err := b.sessionErrLocked(); err != nil {
			pwSess, streams, sessPath, owner, conn := b.takeSessionLocked()
			b.mu.Unlock()
			b.teardownSession(conn, owner, sessPath, pwSess, streams)
			return nil, err
		}
	}
	b.mu.Unlock()
	if !ready {
		if err := b.PrepareCapture(ctx); err != nil {
			return nil, err
		}
	}

	b.mu.Lock()
	if err := b.sessionErrLocked(); err != nil {
		pwSess, streams, sessPath, owner, conn := b.takeSessionLocked()
		b.mu.Unlock()
		b.teardownSession(conn, owner, sessPath, pwSess, streams)
		return nil, err
	}
	streams := make([]portalStreamMeta, len(b.streams))
	copy(streams, b.streams)
	b.mu.Unlock()

	byID := make(map[string]portalStreamMeta, len(streams))
	for _, st := range streams {
		byID[st.displayID] = st
	}

	resetOnStreamErr := func(err error) error {
		b.mu.Lock()
		pwSess, curStreams, sessPath, owner, conn := b.takeSessionLocked()
		b.mu.Unlock()
		b.teardownSession(conn, owner, sessPath, pwSess, curStreams)
		return ensurePortalStreamErrorPrefix(err)
	}

	frames := make([]privacy.RawDisplayFrame, 0, len(displays))
	for _, reqDisp := range displays {
		st, ok := byID[reqDisp.ID]
		if !ok || st.consumer == nil {
			return nil, fmt.Errorf("portal screencast: %w: no PipeWire stream mapped to display %s", privacy.ErrNoAuthorizedDisplay, reqDisp.ID)
		}
		img, err := st.consumer.LatestFrame()
		if err != nil {
			return nil, resetOnStreamErr(err)
		}
		if img == nil {
			if err := st.consumer.WaitFirstFrame(ctx); err != nil {
				if st.consumer.Err() != nil {
					return nil, resetOnStreamErr(err)
				}
				return nil, fmt.Errorf("portal screencast: frame unavailable for display %s: %w", reqDisp.ID, err)
			}
			img, err = st.consumer.LatestFrame()
			if err != nil {
				return nil, resetOnStreamErr(err)
			}
			if img == nil {
				return nil, fmt.Errorf("portal screencast: empty frame for display %s", reqDisp.ID)
			}
		}
		frames = append(frames, privacy.RawDisplayFrame{
			Display:   reqDisp,
			Image:     img,
			Exclusion: privacy.ExclusionFallbackMasked,
		})
	}
	return frames, nil
}

func (b *linuxWaylandBackend) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	cancel := b.prepCancel
	pwSess, streams, session, owner, conn := b.takeSessionLocked()
	b.conn = nil
	b.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	b.teardownSession(conn, owner, session, pwSess, streams)
	if conn != nil {
		_ = conn.Close()
	}
	return nil
}

func (b *linuxWaylandBackend) ensureBusConn() (*dbus.Conn, error) {
	b.mu.Lock()
	conn := b.conn
	b.mu.Unlock()
	if conn != nil && conn.Connected() {
		return conn, nil
	}
	if conn != nil {
		b.mu.Lock()
		if b.conn == conn {
			b.conn = nil
		}
		b.mu.Unlock()
		_ = conn.Close()
	}
	dialed, err := b.opts.dialBus()
	if err != nil {
		return nil, fmt.Errorf("portal screencast: %w: session D-Bus unavailable: %v", ErrUnsupportedPlatform, err)
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		_ = dialed.Close()
		return nil, errors.New("portal screencast: backend closed")
	}
	if b.conn != nil && b.conn.Connected() {
		existing := b.conn
		b.mu.Unlock()
		_ = dialed.Close()
		return existing, nil
	}
	b.conn = dialed
	b.mu.Unlock()
	return dialed, nil
}

func (b *linuxWaylandBackend) resolvePortalOwner(ctx context.Context, conn *dbus.Conn) (string, error) {
	var owner string
	if err := conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, b.opts.busName).Store(&owner); err != nil {
		return "", fmt.Errorf("portal screencast: resolve bus owner %s: %w", b.opts.busName, err)
	}
	owner = strings.TrimSpace(owner)
	if !strings.HasPrefix(owner, ":") {
		return "", fmt.Errorf("portal screencast: invalid bus owner %q for %s", owner, b.opts.busName)
	}
	return owner, nil
}

var errPortalStaleToken = errors.New("portal screencast: failed with restore_token")

func (b *linuxWaylandBackend) negotiatePortalSession(ctx context.Context, conn *dbus.Conn, portalOwner, restoreToken string) (dbus.ObjectPath, []rawPortalStream, error) {
	// 1. CreateSession
	sessTok := b.nextToken("divemakeup_sess")
	createOpts := map[string]dbus.Variant{
		"session_handle_token": dbus.MakeVariant(sessTok),
	}
	resp, results, err := b.portalRequestCall(ctx, conn, portalOwner, portalScreenCastIface+".CreateSession", createOpts)
	if err != nil {
		return "", nil, fmt.Errorf("portal screencast: CreateSession: %w", err)
	}
	if resp != 0 {
		return "", nil, fmt.Errorf("portal screencast: CreateSession rejected (response=%d)", resp)
	}
	sessStr, ok := variantString(results["session_handle"])
	if !ok || sessStr == "" {
		return "", nil, errors.New("portal screencast: CreateSession returned empty session_handle")
	}
	sessionHandle := dbus.ObjectPath(sessStr)

	// 2. SelectSources
	selectOpts := map[string]dbus.Variant{
		"types":        dbus.MakeVariant(portalSourceMonitor),
		"multiple":     dbus.MakeVariant(true),
		"cursor_mode":  dbus.MakeVariant(portalCursorEmbedded),
		"persist_mode": dbus.MakeVariant(portalPersistPermanent),
	}
	if restoreToken != "" {
		selectOpts["restore_token"] = dbus.MakeVariant(restoreToken)
	}
	resp, _, err = b.portalRequestCall(ctx, conn, portalOwner, portalScreenCastIface+".SelectSources", sessionHandle, selectOpts)
	if err != nil {
		b.closeRemoteSession(conn, portalOwner, sessionHandle)
		return "", nil, fmt.Errorf("portal screencast: SelectSources: %w", err)
	}
	if resp != 0 {
		b.closeRemoteSession(conn, portalOwner, sessionHandle)
		return "", nil, fmt.Errorf("portal screencast: SelectSources failed (response=%d)", resp)
	}

	// 3. Start
	startOpts := map[string]dbus.Variant{}
	resp, results, err = b.portalRequestCall(ctx, conn, portalOwner, portalScreenCastIface+".Start", sessionHandle, "", startOpts)
	if err != nil {
		b.closeRemoteSession(conn, portalOwner, sessionHandle)
		return "", nil, fmt.Errorf("portal screencast: Start: %w", err)
	}
	if resp == 1 {
		b.closeRemoteSession(conn, portalOwner, sessionHandle)
		return "", nil, errors.New("portal screencast canceled: screen recording permission denied")
	}
	if resp == 2 && restoreToken != "" {
		b.closeRemoteSession(conn, portalOwner, sessionHandle)
		return "", nil, errPortalStaleToken
	}
	if resp != 0 {
		b.closeRemoteSession(conn, portalOwner, sessionHandle)
		return "", nil, fmt.Errorf("portal screencast: Start failed (response=%d)", resp)
	}

	// Delegate restore_token persistence outside the read-only observe package (NEVER log token value).
	if newToken, ok := variantString(results["restore_token"]); ok && strings.TrimSpace(newToken) != "" {
		if b.opts.tokenStore != nil && b.opts.tokenStore.Save != nil {
			_ = b.opts.tokenStore.Save(strings.TrimSpace(newToken))
		}
	}

	streams, err := parsePortalStreams(results["streams"])
	if err != nil || len(streams) == 0 {
		b.closeRemoteSession(conn, portalOwner, sessionHandle)
		if err != nil {
			return "", nil, err
		}
		return "", nil, errors.New("portal screencast: Start returned zero streams")
	}
	return sessionHandle, streams, nil
}

func (b *linuxWaylandBackend) nextToken(prefix string) string {
	return fmt.Sprintf("%s_%d_%d", prefix, os.Getpid(), b.tokenSeq.Add(1))
}

func portalRequestPathForSender(sender, handleToken string) dbus.ObjectPath {
	sanitized := strings.TrimPrefix(sender, ":")
	sanitized = strings.ReplaceAll(sanitized, ".", "_")
	return dbus.ObjectPath("/org/freedesktop/portal/desktop/request/" + sanitized + "/" + handleToken)
}

func (b *linuxWaylandBackend) portalRequestCall(
	ctx context.Context,
	conn *dbus.Conn,
	portalOwner string,
	method string,
	args ...any,
) (uint32, map[string]dbus.Variant, error) {
	if portalOwner == "" {
		var err error
		portalOwner, err = b.resolvePortalOwner(ctx, conn)
		if err != nil {
			return 0, nil, err
		}
	}
	names := conn.Names()
	if len(names) == 0 {
		return 0, nil, errors.New("portal screencast: D-Bus connection has no unique name")
	}
	handleToken := b.nextToken("divemakeup_req")

	// Insert handle_token into the final options map.
	if len(args) > 0 {
		if opts, ok := args[len(args)-1].(map[string]dbus.Variant); ok {
			opts["handle_token"] = dbus.MakeVariant(handleToken)
		}
	}

	// Broadly pre-subscribe to Request.Response from the resolved unique portalOwner BEFORE calling
	// the method so even an alternate returned request path is caught with ZERO signal race.
	sigCh := make(chan *dbus.Signal, 16)
	conn.Signal(sigCh)
	defer conn.RemoveSignal(sigCh)

	reqMatchOpts := []dbus.MatchOption{
		dbus.WithMatchSender(portalOwner),
		dbus.WithMatchInterface(portalRequestIface),
		dbus.WithMatchMember("Response"),
	}
	if err := conn.AddMatchSignalContext(ctx, reqMatchOpts...); err != nil {
		return 0, nil, fmt.Errorf("portal screencast: subscribe Response signal: %w", err)
	}
	defer func() {
		_ = conn.RemoveMatchSignal(reqMatchOpts...)
	}()

	ownerMatchOpts := []dbus.MatchOption{
		dbus.WithMatchSender("org.freedesktop.DBus"),
		dbus.WithMatchInterface("org.freedesktop.DBus"),
		dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, b.opts.busName),
	}
	if err := conn.AddMatchSignalContext(ctx, ownerMatchOpts...); err != nil {
		return 0, nil, fmt.Errorf("portal screencast: subscribe NameOwnerChanged: %w", err)
	}
	defer func() {
		_ = conn.RemoveMatchSignal(ownerMatchOpts...)
	}()

	obj := conn.Object(portalOwner, b.opts.objectPath)
	call := obj.CallWithContext(ctx, method, 0, args...)
	if call.Err != nil {
		return 0, nil, call.Err
	}
	var actualPath dbus.ObjectPath
	if err := call.Store(&actualPath); err != nil {
		return 0, nil, err
	}
	if actualPath == "" {
		return 0, nil, errors.New("portal screencast: method returned empty request path")
	}

	for {
		select {
		case sig := <-sigCh:
			if sig == nil {
				continue
			}
			if sig.Name == "org.freedesktop.DBus.NameOwnerChanged" && sig.Sender == "org.freedesktop.DBus" && len(sig.Body) >= 3 {
				name, _ := sig.Body[0].(string)
				newOwner, _ := sig.Body[2].(string)
				if name == b.opts.busName && newOwner != portalOwner {
					return 0, nil, errors.New("portal screencast: portal bus owner changed during request")
				}
				continue
			}
			if sig.Name != portalRequestIface+".Response" {
				continue
			}
			// Authenticate sender AND exact returned request object path strictly.
			if sig.Sender != portalOwner || sig.Path != actualPath {
				continue
			}
			if len(sig.Body) < 1 {
				return 0, nil, errors.New("portal screencast: Response missing response code")
			}
			code, ok := sig.Body[0].(uint32)
			if !ok {
				return 0, nil, fmt.Errorf("portal screencast: Response unexpected code type %T", sig.Body[0])
			}
			var res map[string]dbus.Variant
			if len(sig.Body) >= 2 {
				if m, ok := sig.Body[1].(map[string]dbus.Variant); ok {
					res = m
				}
			}
			return code, res, nil
		case <-ctx.Done():
			return 0, nil, ctx.Err()
		}
	}
}

func (b *linuxWaylandBackend) closeRemoteSession(conn *dbus.Conn, portalOwner string, session dbus.ObjectPath) {
	if conn == nil || session == "" {
		return
	}
	target := portalOwner
	if target == "" {
		target = b.opts.busName
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_ = conn.Object(target, session).CallWithContext(ctx, portalSessionIface+".Close", 0).Err
}

type rawPortalStream struct {
	nodeID uint32
	x, y   int32
	w, h   int32
	hasPos bool
	hasSz  bool
	id     string
}

func parsePortalStreams(v dbus.Variant) ([]rawPortalStream, error) {
	rawVal := v.Value()
	if rawVal == nil {
		return nil, errors.New("portal screencast: streams variant is nil")
	}
	rv := reflect.ValueOf(rawVal)
	if rv.Kind() != reflect.Slice {
		return nil, fmt.Errorf("portal screencast: unexpected streams type %T", rawVal)
	}
	out := make([]rawPortalStream, 0, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		elem := rv.Index(i).Interface()
		var nodeID uint32
		var props map[string]dbus.Variant
		switch t := elem.(type) {
		case []any:
			if len(t) < 2 {
				continue
			}
			n, ok := asUint32(t[0])
			if !ok {
				continue
			}
			p, ok := t[1].(map[string]dbus.Variant)
			if !ok {
				continue
			}
			nodeID, props = n, p
		default:
			er := reflect.ValueOf(elem)
			if er.Kind() == reflect.Struct && er.NumField() >= 2 {
				if n, ok := asUint32(er.Field(0).Interface()); ok {
					if p, ok := er.Field(1).Interface().(map[string]dbus.Variant); ok {
						nodeID, props = n, p
					}
				}
			}
		}
		if nodeID == 0 {
			continue
		}
		st := rawPortalStream{nodeID: nodeID}
		if s, ok := variantString(props["id"]); ok {
			st.id = s
		}
		if x, y, ok := variantInt32Pair(props["position"]); ok {
			st.x, st.y, st.hasPos = x, y, true
		}
		if w, h, ok := variantInt32Pair(props["size"]); ok {
			st.w, st.h, st.hasSz = w, h, true
		}
		out = append(out, st)
	}
	return out, nil
}

func outputSizeMatches(out domain.DisplayInfo, w, h int32) bool {
	if w <= 0 || h <= 0 {
		return false
	}
	if int32(math.Round(out.LogicalBounds.Width)) == w && int32(math.Round(out.LogicalBounds.Height)) == h {
		return true
	}
	if int32(math.Round(out.PhysicalBounds.Width)) == w && int32(math.Round(out.PhysicalBounds.Height)) == h {
		return true
	}
	if out.ScaleFactor > 0 && !math.IsNaN(out.ScaleFactor) && !math.IsInf(out.ScaleFactor, 0) {
		lw := int32(math.Round(out.PhysicalBounds.Width / out.ScaleFactor))
		lh := int32(math.Round(out.PhysicalBounds.Height / out.ScaleFactor))
		if lw == w && lh == h {
			return true
		}
		// Account for compositor rounding on fractional HiDPI scales (e.g. 1.25 / 1.5 / 1.75).
		if out.ScaleFactor != math.Trunc(out.ScaleFactor) {
			if absInt32(lw-w) <= 1 && absInt32(lh-h) <= 1 {
				return true
			}
		}
	}
	return false
}

func outputPosMatches(out domain.DisplayInfo, x, y int32) bool {
	if int32(math.Round(out.LogicalBounds.X)) == x && int32(math.Round(out.LogicalBounds.Y)) == y {
		return true
	}
	if int32(math.Round(out.PhysicalBounds.X)) == x && int32(math.Round(out.PhysicalBounds.Y)) == y {
		return true
	}
	return false
}

func absInt32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func alignPortalStreamsWithOutputs(streams []rawPortalStream, wlOutputs []domain.DisplayInfo) ([]portalStreamMeta, error) {
	if len(streams) == 0 {
		return nil, errors.New("portal screencast: zero streams to map")
	}
	matchedIdx := make([]int, len(streams))
	for i := range matchedIdx {
		matchedIdx[i] = -1
	}
	usedOut := make([]bool, len(wlOutputs))

	// Pass 1: exact unambiguous (position, size) match across physical, logical, and scaled bounds.
	for i, st := range streams {
		if !st.hasPos || !st.hasSz || st.w <= 0 || st.h <= 0 {
			continue
		}
		found := -1
		ambiguous := false
		for j, out := range wlOutputs {
			if usedOut[j] {
				continue
			}
			if outputPosMatches(out, st.x, st.y) && outputSizeMatches(out, st.w, st.h) {
				if found >= 0 {
					ambiguous = true
					break
				}
				found = j
			}
		}
		if ambiguous {
			return nil, fmt.Errorf("portal screencast: ambiguous multi-monitor stream mapping (duplicate position/size for node %d)", st.nodeID)
		}
		if found >= 0 {
			matchedIdx[i] = found
			usedOut[found] = true
		}
	}

	// Pass 2: exact unambiguous size match for streams still unmatched.
	for i, st := range streams {
		if matchedIdx[i] >= 0 || !st.hasSz || st.w <= 0 || st.h <= 0 {
			continue
		}
		found := -1
		ambiguous := false
		for j, out := range wlOutputs {
			if usedOut[j] {
				continue
			}
			if outputSizeMatches(out, st.w, st.h) {
				if found >= 0 {
					ambiguous = true
					break
				}
				found = j
			}
		}
		if ambiguous {
			return nil, fmt.Errorf("portal screencast: ambiguous multi-monitor stream mapping (duplicate size %dx%d for node %d)", st.w, st.h, st.nodeID)
		}
		if found >= 0 {
			matchedIdx[i] = found
			usedOut[found] = true
		}
	}

	// Pass 3: construct final DisplayInfo list with strict termination and ambiguity rejection.
	metas := make([]portalStreamMeta, 0, len(streams))
	usedIDs := make(map[string]bool, len(streams))
	nextSeqID := 0
	allocSeqID := func() string {
		for {
			id := strconv.Itoa(nextSeqID)
			nextSeqID++
			if !usedIDs[id] {
				usedIDs[id] = true
				return id
			}
		}
	}

	for i, st := range streams {
		var disp domain.DisplayInfo
		switch {
		case matchedIdx[i] >= 0:
			disp = wlOutputs[matchedIdx[i]]
			usedIDs[disp.ID] = true
		case len(streams) == 1 && len(wlOutputs) <= 1:
			if len(wlOutputs) == 1 {
				disp = wlOutputs[0]
				disp.ID = "0"
				usedIDs["0"] = true
			} else {
				disp = synthesizePortalDisplay(st, "0", true)
				usedIDs["0"] = true
			}
		case len(wlOutputs) == 0:
			id := allocSeqID()
			disp = synthesizePortalDisplay(st, id, id == "0")
		default:
			return nil, fmt.Errorf("portal screencast: ambiguous multi-monitor stream mapping (node %d size=%dx%d pos=%d,%d)", st.nodeID, st.w, st.h, st.x, st.y)
		}
		metas = append(metas, portalStreamMeta{
			nodeID:    st.nodeID,
			displayID: disp.ID,
			display:   disp,
		})
	}
	return metas, nil
}

func synthesizePortalDisplay(st rawPortalStream, id string, isPrimary bool) domain.DisplayInfo {
	w, h := float64(st.w), float64(st.h)
	if w <= 0 || h <= 0 {
		w, h = 1280, 720
	}
	r := domain.Rect{X: float64(st.x), Y: float64(st.y), Width: w, Height: h}
	name := st.id
	if name == "" {
		name = "Wayland-Monitor-" + id
	}
	return domain.DisplayInfo{
		ID:             id,
		Name:           name,
		PhysicalBounds: r,
		LogicalBounds:  r,
		ScaleFactor:    1.0,
		IsPrimary:      isPrimary,
	}
}

func variantString(v dbus.Variant) (string, bool) {
	s, ok := v.Value().(string)
	return s, ok
}

func asUint32(val any) (uint32, bool) {
	switch n := val.(type) {
	case uint32:
		return n, true
	case int32:
		if n >= 0 {
			return uint32(n), true
		}
	case uint64:
		if n <= 0xffffffff {
			return uint32(n), true
		}
	}
	return 0, false
}

func variantInt32Pair(v dbus.Variant) (int32, int32, bool) {
	raw := v.Value()
	if raw == nil {
		return 0, 0, false
	}
	if pair, ok := raw.([]any); ok && len(pair) >= 2 {
		a, ok1 := asInt32(pair[0])
		b, ok2 := asInt32(pair[1])
		return a, b, ok1 && ok2
	}
	return 0, 0, false
}

func asInt32(val any) (int32, bool) {
	switch n := val.(type) {
	case int32:
		return n, true
	case uint32:
		return int32(n), true
	case int:
		return int32(n), true
	}
	return 0, false
}
