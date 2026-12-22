//go:build linux

package observe

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path"
	"runtime"
	"slices"
	"strings"
	"structs"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/privacy"
)

const (
	x11ZPixmap       int32   = 2
	x11AllPlanes     uintptr = ^uintptr(0)
	x11IsViewable    int32   = 2
	x11Success       int32   = 0
	x11AtomCardinal  uintptr = 6
	x11AtomString    uintptr = 31
	x11AtomWindow    uintptr = 33
	x11AnyPropertyTy uintptr = 0
)

// Verified 64-bit LP64 C struct layouts matching /usr/include/X11 headers.
type xImageRaw struct {
	_              structs.HostLayout
	Width          int32
	Height         int32
	XOffset        int32
	Format         int32
	Data           unsafe.Pointer
	ByteOrder      int32
	BitmapUnit     int32
	BitmapBitOrder int32
	BitmapPad      int32
	Depth          int32
	BytesPerLine   int32
	BitsPerPixel   int32
	_              [4]byte
	RedMask        uint64
	GreenMask      uint64
	BlueMask       uint64
	_              [16]byte
	DestroyImage   uintptr
	_              [32]byte
}

type xWindowAttributesRaw struct {
	_        structs.HostLayout
	X        int32
	Y        int32
	Width    int32
	Height   int32
	_        [76]byte
	MapState int32
	_        [40]byte
}

type xrrMonitorInfoRaw struct {
	_         structs.HostLayout
	Name      uintptr
	Primary   int32
	Automatic int32
	NOutput   int32
	X         int32
	Y         int32
	Width     int32
	Height    int32
	MWidth    int32
	MHeight   int32
	_         [4]byte
	Outputs   uintptr
}

// Compile-time ABI assertions across linux/amd64 and linux/arm64 (LP64).
var (
	_ [136 - unsafe.Sizeof(xImageRaw{})]byte
	_ [unsafe.Sizeof(xImageRaw{}) - 136]byte
	_ [16 - unsafe.Offsetof(xImageRaw{}.Data)]byte
	_ [unsafe.Offsetof(xImageRaw{}.Data) - 16]byte
	_ [44 - unsafe.Offsetof(xImageRaw{}.BytesPerLine)]byte
	_ [unsafe.Offsetof(xImageRaw{}.BytesPerLine) - 44]byte
	_ [48 - unsafe.Offsetof(xImageRaw{}.BitsPerPixel)]byte
	_ [unsafe.Offsetof(xImageRaw{}.BitsPerPixel) - 48]byte
	_ [56 - unsafe.Offsetof(xImageRaw{}.RedMask)]byte
	_ [unsafe.Offsetof(xImageRaw{}.RedMask) - 56]byte
	_ [64 - unsafe.Offsetof(xImageRaw{}.GreenMask)]byte
	_ [unsafe.Offsetof(xImageRaw{}.GreenMask) - 64]byte
	_ [72 - unsafe.Offsetof(xImageRaw{}.BlueMask)]byte
	_ [unsafe.Offsetof(xImageRaw{}.BlueMask) - 72]byte
	_ [96 - unsafe.Offsetof(xImageRaw{}.DestroyImage)]byte
	_ [unsafe.Offsetof(xImageRaw{}.DestroyImage) - 96]byte

	_ [136 - unsafe.Sizeof(xWindowAttributesRaw{})]byte
	_ [unsafe.Sizeof(xWindowAttributesRaw{}) - 136]byte
	_ [92 - unsafe.Offsetof(xWindowAttributesRaw{}.MapState)]byte
	_ [unsafe.Offsetof(xWindowAttributesRaw{}.MapState) - 92]byte

	_ [56 - unsafe.Sizeof(xrrMonitorInfoRaw{})]byte
	_ [unsafe.Sizeof(xrrMonitorInfoRaw{}) - 56]byte
	_ [8 - unsafe.Offsetof(xrrMonitorInfoRaw{}.Primary)]byte
	_ [unsafe.Offsetof(xrrMonitorInfoRaw{}.Primary) - 8]byte
	_ [20 - unsafe.Offsetof(xrrMonitorInfoRaw{}.X)]byte
	_ [unsafe.Offsetof(xrrMonitorInfoRaw{}.X) - 20]byte
	_ [28 - unsafe.Offsetof(xrrMonitorInfoRaw{}.Width)]byte
	_ [unsafe.Offsetof(xrrMonitorInfoRaw{}.Width) - 28]byte
	_ [48 - unsafe.Offsetof(xrrMonitorInfoRaw{}.Outputs)]byte
	_ [unsafe.Offsetof(xrrMonitorInfoRaw{}.Outputs) - 48]byte
)

type x11Syms struct {
	once    sync.Once
	initErr error

	hasRandR bool

	xOpenDisplay          func(name uintptr) uintptr
	xCloseDisplay         func(dpy uintptr) int32
	xDefaultRootWindow    func(dpy uintptr) uintptr
	xDefaultScreen        func(dpy uintptr) int32
	xDisplayWidth         func(dpy uintptr, screen int32) int32
	xDisplayHeight        func(dpy uintptr, screen int32) int32
	xSetErrorHandler      func(handler uintptr) uintptr
	xInternAtom           func(dpy uintptr, name *byte, onlyIfExists int32) uintptr
	xGetWindowProperty    func(dpy, w, property uintptr, longOffset, longLength int64, del int32, reqType uintptr, actualType *uintptr, actualFormat *int32, nitems, bytesAfter *uintptr, prop *unsafe.Pointer) int32
	xGetWindowAttributes  func(dpy, w uintptr, attr *xWindowAttributesRaw) int32
	xQueryTree            func(dpy, w uintptr, rootReturn, parentReturn *uintptr, childrenReturn *unsafe.Pointer, nchildrenReturn *uint32) int32
	xTranslateCoordinates func(dpy, srcW, destW uintptr, srcX, srcY int32, dstX, dstY *int32, child *uintptr) int32
	xGetImage             func(dpy, drawable uintptr, x, y int32, w, h uint32, planeMask uintptr, format int32) unsafe.Pointer
	xDestroyImage         func(img unsafe.Pointer) int32
	xFree                 func(ptr unsafe.Pointer) int32
	xSync                 func(dpy uintptr, discard int32) int32

	xrrGetMonitors  func(dpy, window uintptr, getActive int32, nmonitors *int32) unsafe.Pointer
	xrrFreeMonitors func(monitors unsafe.Pointer)
}

var (
	globalX11Syms     x11Syms
	x11ErrHandlerOnce sync.Once
	x11ErrHandlerPtr  uintptr
)

func installX11ErrorHandlerOnce(s *x11Syms) {
	x11ErrHandlerOnce.Do(func() {
		// One-time global callback so transient BadWindow/BadMatch errors never terminate the process.
		x11ErrHandlerPtr = purego.NewCallback(func(dpy uintptr, ev uintptr) int32 {
			return 0
		})
		s.xSetErrorHandler(x11ErrHandlerPtr)
	})
}

func (s *x11Syms) init() error {
	s.once.Do(func() {
		libX11, err := purego.Dlopen("libX11.so.6", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			s.initErr = fmt.Errorf("linux-x11: dlopen libX11.so.6: %w", err)
			return
		}
		err = errors.Join(
			registerLibFuncSafe(&s.xOpenDisplay, libX11, "XOpenDisplay"),
			registerLibFuncSafe(&s.xCloseDisplay, libX11, "XCloseDisplay"),
			registerLibFuncSafe(&s.xDefaultRootWindow, libX11, "XDefaultRootWindow"),
			registerLibFuncSafe(&s.xDefaultScreen, libX11, "XDefaultScreen"),
			registerLibFuncSafe(&s.xDisplayWidth, libX11, "XDisplayWidth"),
			registerLibFuncSafe(&s.xDisplayHeight, libX11, "XDisplayHeight"),
			registerLibFuncSafe(&s.xSetErrorHandler, libX11, "XSetErrorHandler"),
			registerLibFuncSafe(&s.xInternAtom, libX11, "XInternAtom"),
			registerLibFuncSafe(&s.xGetWindowProperty, libX11, "XGetWindowProperty"),
			registerLibFuncSafe(&s.xGetWindowAttributes, libX11, "XGetWindowAttributes"),
			registerLibFuncSafe(&s.xQueryTree, libX11, "XQueryTree"),
			registerLibFuncSafe(&s.xTranslateCoordinates, libX11, "XTranslateCoordinates"),
			registerLibFuncSafe(&s.xGetImage, libX11, "XGetImage"),
			registerLibFuncSafe(&s.xDestroyImage, libX11, "XDestroyImage"),
			registerLibFuncSafe(&s.xFree, libX11, "XFree"),
			registerLibFuncSafe(&s.xSync, libX11, "XSync"),
		)
		if err != nil {
			s.initErr = err
			return
		}
		installX11ErrorHandlerOnce(s)

		if libRR, rrErr := purego.Dlopen("libXrandr.so.2", purego.RTLD_NOW|purego.RTLD_LOCAL); rrErr == nil {
			if errors.Join(
				registerLibFuncSafe(&s.xrrGetMonitors, libRR, "XRRGetMonitors"),
				registerLibFuncSafe(&s.xrrFreeMonitors, libRR, "XRRFreeMonitors"),
			) == nil {
				s.hasRandR = true
			}
		}
	})
	return s.initErr
}

type x11Atoms struct {
	netActiveWindow    uintptr
	netClientListStack uintptr
	netClientList      uintptr
	netWMPID           uintptr
	netWMName          uintptr
	wmName             uintptr
	wmClass            uintptr
	wmClientLeader     uintptr
	utf8String         uintptr
	netWMWindowType    uintptr
	netWMWindowTypeDlg uintptr
}

type linuxX11Backend struct {
	displayName string
	syms        *x11Syms

	mu     sync.Mutex
	dpy    uintptr
	root   uintptr
	screen int32
	atoms  x11Atoms
	closed bool
}

func newLinuxX11Backend() *linuxX11Backend {
	return &linuxX11Backend{
		syms: &globalX11Syms,
	}
}

func newLinuxX11BackendForDisplay(displayName string) *linuxX11Backend {
	return &linuxX11Backend{
		displayName: displayName,
		syms:        &globalX11Syms,
	}
}

func (b *linuxX11Backend) Name() string { return "linux-x11-xrandr" }

func (b *linuxX11Backend) ensureDisplayLocked() error {
	if b.closed {
		return errors.New("linux-x11: backend closed")
	}
	if b.dpy != 0 {
		return nil
	}
	if err := b.syms.init(); err != nil {
		return err
	}
	var cName []byte
	var namePtr uintptr
	if b.displayName != "" {
		cName = append([]byte(b.displayName), 0)
		namePtr = uintptr(unsafe.Pointer(&cName[0]))
	}
	dpy := b.syms.xOpenDisplay(namePtr)
	runtime.KeepAlive(cName)
	if dpy == 0 {
		return fmt.Errorf("%w: cannot open X11 display", ErrUnsupportedPlatform)
	}
	b.dpy = dpy
	b.screen = b.syms.xDefaultScreen(dpy)
	b.root = b.syms.xDefaultRootWindow(dpy)
	b.atoms = x11Atoms{
		netActiveWindow:    b.internAtomLocked("_NET_ACTIVE_WINDOW"),
		netClientListStack: b.internAtomLocked("_NET_CLIENT_LIST_STACKING"),
		netClientList:      b.internAtomLocked("_NET_CLIENT_LIST"),
		netWMPID:           b.internAtomLocked("_NET_WM_PID"),
		netWMName:          b.internAtomLocked("_NET_WM_NAME"),
		wmName:             b.internAtomLocked("WM_NAME"),
		wmClass:            b.internAtomLocked("WM_CLASS"),
		wmClientLeader:     b.internAtomLocked("WM_CLIENT_LEADER"),
		utf8String:         b.internAtomLocked("UTF8_STRING"),
		netWMWindowType:    b.internAtomLocked("_NET_WM_WINDOW_TYPE"),
		netWMWindowTypeDlg: b.internAtomLocked("_NET_WM_WINDOW_TYPE_DIALOG"),
	}
	return nil
}

func (b *linuxX11Backend) internAtomLocked(name string) uintptr {
	cStr := append([]byte(name), 0)
	// Strictly read-only: onlyIfExists=1 (True) never mutates the X server atom table.
	atom := b.syms.xInternAtom(b.dpy, &cStr[0], 1)
	runtime.KeepAlive(cStr)
	return atom
}

func (b *linuxX11Backend) refreshMissingAtomsLocked() {
	check := func(slot *uintptr, name string) {
		if *slot == 0 {
			*slot = b.internAtomLocked(name)
		}
	}
	check(&b.atoms.netActiveWindow, "_NET_ACTIVE_WINDOW")
	check(&b.atoms.netClientListStack, "_NET_CLIENT_LIST_STACKING")
	check(&b.atoms.netClientList, "_NET_CLIENT_LIST")
	check(&b.atoms.netWMPID, "_NET_WM_PID")
	check(&b.atoms.netWMName, "_NET_WM_NAME")
	check(&b.atoms.wmName, "WM_NAME")
	check(&b.atoms.wmClass, "WM_CLASS")
	check(&b.atoms.wmClientLeader, "WM_CLIENT_LEADER")
	check(&b.atoms.utf8String, "UTF8_STRING")
	check(&b.atoms.netWMWindowType, "_NET_WM_WINDOW_TYPE")
	check(&b.atoms.netWMWindowTypeDlg, "_NET_WM_WINDOW_TYPE_DIALOG")
}

func (b *linuxX11Backend) Displays(ctx context.Context) ([]domain.DisplayInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.ensureDisplayLocked(); err != nil {
		return nil, err
	}
	return b.displaysLocked(), nil
}

func (b *linuxX11Backend) displaysLocked() []domain.DisplayInfo {
	var raw []domain.DisplayInfo
	if b.syms.hasRandR && b.syms.xrrGetMonitors != nil && b.syms.xrrFreeMonitors != nil {
		var count int32
		ptr := b.syms.xrrGetMonitors(b.dpy, b.root, 1, &count)
		if ptr != nil && count > 0 && count <= 64 {
			mons := unsafe.Slice((*xrrMonitorInfoRaw)(ptr), int(count))
			for i, m := range mons {
				if m.Width <= 0 || m.Height <= 0 {
					continue
				}
				r := domain.Rect{
					X:      float64(m.X),
					Y:      float64(m.Y),
					Width:  float64(m.Width),
					Height: float64(m.Height),
				}
				raw = append(raw, domain.DisplayInfo{
					ID:             fmt.Sprintf("%d", i),
					Name:           fmt.Sprintf("X11-Monitor-%d", i),
					PhysicalBounds: r,
					LogicalBounds:  r,
					ScaleFactor:    1.0,
					IsPrimary:      m.Primary != 0,
				})
			}
		}
		if ptr != nil {
			b.syms.xrrFreeMonitors(ptr)
		}
	}
	if len(raw) == 0 {
		w := b.syms.xDisplayWidth(b.dpy, b.screen)
		h := b.syms.xDisplayHeight(b.dpy, b.screen)
		if w > 0 && h > 0 {
			r := domain.Rect{X: 0, Y: 0, Width: float64(w), Height: float64(h)}
			raw = []domain.DisplayInfo{{
				ID:             "0",
				Name:           "X11-Root",
				PhysicalBounds: r,
				LogicalBounds:  r,
				ScaleFactor:    1.0,
				IsPrimary:      true,
			}}
		}
	}
	return canonicalizePrimaryFirst(raw)
}

func (b *linuxX11Backend) ActiveWindow(ctx context.Context, excludePIDs []int) (domain.WindowIdentity, *domain.WindowIdentity, error) {
	if err := ctx.Err(); err != nil {
		return domain.WindowIdentity{}, nil, err
	}
	// Query session screensaver outside the Xlib mutex so D-Bus never blocks X11 calls.
	locked := linuxScreenSaverLocked(ctx)

	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.ensureDisplayLocked(); err != nil {
		return domain.WindowIdentity{}, nil, err
	}

	displays := b.displaysLocked()
	var primaryBounds domain.Rect
	if len(displays) > 0 {
		primaryBounds = displays[0].PhysicalBounds
	}
	if locked {
		return domain.WindowIdentity{
			WindowID:      "desktop",
			AppID:         "x11-desktop",
			Bounds:        primaryBounds,
			Integrity:     domain.IntegritySystem,
			IsSecureInput: true,
			SensitiveApp:  true,
		}, nil, nil
	}

	b.refreshMissingAtomsLocked()

	// 1. Try _NET_ACTIVE_WINDOW.
	if activeXID := b.readSingleWindowPropLocked(b.root, b.atoms.netActiveWindow); activeXID != 0 && activeXID != b.root {
		if win, ok := b.inspectWindowLocked(activeXID); ok && !isExcludedPID(excludePIDs, win.PID) {
			return win, nil, nil
		}
	}

	// 2. Fallback to _NET_CLIENT_LIST_STACKING top-to-bottom (or _NET_CLIENT_LIST).
	stack := b.clientListLocked()
	for i := len(stack) - 1; i >= 0; i-- {
		xid := stack[i]
		if xid == 0 || xid == b.root {
			continue
		}
		if win, ok := b.inspectWindowLocked(xid); ok && !isExcludedPID(excludePIDs, win.PID) {
			return win, nil, nil
		}
	}

	// 3. Bare desktop / empty Xvfb root: return safe synthetic identity so capture still proceeds.
	return domain.WindowIdentity{
		WindowID:  "desktop",
		AppID:     "x11-desktop",
		Bounds:    primaryBounds,
		Integrity: domain.IntegrityMedium,
	}, nil, nil
}

func (b *linuxX11Backend) ActiveDisplayID(ctx context.Context, displays []domain.DisplayInfo, win domain.WindowIdentity) string {
	if win.WindowID == "desktop" {
		if id := resolveDesktopActiveDisplayID(displays, win); id != "" {
			return id
		}
	}
	if id := matchDisplayByPhysicalBounds(displays, win); id != "" {
		return id
	}
	return primaryDisplayID(displays)
}

func (b *linuxX11Backend) CaptureDisplays(
	ctx context.Context,
	displays []domain.DisplayInfo,
	excludePIDs []int,
	excludeWindowIDs []uint64,
	isSensitive SensitiveClassifier,
) ([]privacy.RawDisplayFrame, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(displays) == 0 {
		return nil, privacy.ErrNoAuthorizedDisplay
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.ensureDisplayLocked(); err != nil {
		return nil, err
	}

	b.refreshMissingAtomsLocked()

	rootW := int(b.syms.xDisplayWidth(b.dpy, b.screen))
	rootH := int(b.syms.xDisplayHeight(b.dpy, b.screen))
	if rootW <= 0 || rootH <= 0 {
		return nil, errors.New("linux-x11: invalid root window geometry")
	}

	type trackedWindow struct {
		xid          uintptr
		win          domain.WindowIdentity
		isOwn        bool
		sensitive    bool
		unclassified bool
	}
	snapshotWindows := func() ([]trackedWindow, bool) {
		treeXIDs, treeOK := b.queryRootChildrenLocked()
		ewmhXIDs := b.clientListLocked()
		seen := make(map[uintptr]struct{}, len(treeXIDs)+len(ewmhXIDs))
		merged := make([]uintptr, 0, len(treeXIDs)+len(ewmhXIDs))
		for _, list := range [][]uintptr{treeXIDs, ewmhXIDs} {
			for _, xid := range list {
				if xid == 0 || xid == b.root {
					continue
				}
				if _, dup := seen[xid]; dup {
					continue
				}
				seen[xid] = struct{}{}
				merged = append(merged, xid)
			}
		}
		tracked := make([]trackedWindow, 0, len(merged))
		for _, xid := range merged {
			win, ok := b.inspectWindowLocked(xid)
			if !ok {
				continue
			}
			isOwn := isExcludedPID(excludePIDs, win.PID) || slices.Contains(excludeWindowIDs, uint64(xid))
			sens := false
			if !isOwn && isSensitive != nil {
				sens = isSensitive(win)
			}
			unclassified := !isOwn && win.PID <= 0
			if isOwn || sens || unclassified {
				tracked = append(tracked, trackedWindow{
					xid:          xid,
					win:          win,
					isOwn:        isOwn,
					sensitive:    sens,
					unclassified: unclassified,
				})
			}
		}
		return tracked, treeOK
	}

	// Pre-capture window snapshot (includes override-redirect windows via XQueryTree).
	preTracked, preTreeOK := snapshotWindows()

	frames := make([]privacy.RawDisplayFrame, 0, len(displays))
	for _, disp := range displays {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dx := int(disp.PhysicalBounds.X)
		dy := int(disp.PhysicalBounds.Y)
		dw := int(disp.PhysicalBounds.Width)
		dh := int(disp.PhysicalBounds.Height)
		cx := max(0, dx)
		cy := max(0, dy)
		cx2 := min(rootW, dx+dw)
		cy2 := min(rootH, dy+dh)
		cw := cx2 - cx
		ch := cy2 - cy
		if cw <= 0 || ch <= 0 {
			return nil, fmt.Errorf("linux-x11: display %s outside root window bounds", disp.ID)
		}

		ximgPtr := b.syms.xGetImage(b.dpy, b.root, int32(cx), int32(cy), uint32(cw), uint32(ch), x11AllPlanes, x11ZPixmap)
		if ximgPtr == nil {
			b.syms.xSync(b.dpy, 0)
			return nil, fmt.Errorf("linux-x11: XGetImage failed for display %s", disp.ID)
		}
		img, decErr := copyAndDecodeXImage(ximgPtr)
		b.syms.xDestroyImage(ximgPtr)
		if decErr != nil {
			return nil, fmt.Errorf("linux-x11: decode display %s: %w", disp.ID, decErr)
		}

		// Re-enumerate post-capture and union pre/post window rects to eliminate move races.
		postTracked, postTreeOK := snapshotWindows()

		var ownRegions []image.Rectangle
		var sensRegions []image.Rectangle
		hasUnclassified := false
		seenOwn := make(map[image.Rectangle]struct{})
		seenSens := make(map[image.Rectangle]struct{})
		clampedBounds := domain.Rect{X: float64(cx), Y: float64(cy), Width: float64(cw), Height: float64(ch)}
		for _, list := range [][]trackedWindow{preTracked, postTracked} {
			for _, tw := range list {
				rect, ok := clampRectToDisplay(
					int(tw.win.Bounds.X),
					int(tw.win.Bounds.Y),
					int(tw.win.Bounds.Width),
					int(tw.win.Bounds.Height),
					clampedBounds,
				)
				if !ok {
					continue
				}
				if tw.isOwn {
					if _, dup := seenOwn[rect]; !dup {
						seenOwn[rect] = struct{}{}
						ownRegions = append(ownRegions, rect)
					}
				} else if tw.sensitive {
					if _, dup := seenSens[rect]; !dup {
						seenSens[rect] = struct{}{}
						sensRegions = append(sensRegions, rect)
					}
				}
				if tw.unclassified {
					hasUnclassified = true
				}
			}
		}

		excl := privacy.ExclusionConfigured
		if !preTreeOK || !postTreeOK {
			excl = privacy.ExclusionFailed
		} else if len(ownRegions) > 0 || hasUnclassified {
			excl = privacy.ExclusionFallbackMasked
		}
		frames = append(frames, privacy.RawDisplayFrame{
			Display:                disp,
			Image:                  img,
			OwnWindowRegions:       ownRegions,
			SensitiveRegions:       sensRegions,
			WindowBoundsInPhysical: true,
			Exclusion:              excl,
		})
		preTracked, preTreeOK = postTracked, postTreeOK
	}
	return frames, nil
}

func copyAndDecodeXImage(ximgPtr unsafe.Pointer) (*image.RGBA, error) {
	xi := (*xImageRaw)(ximgPtr)
	if xi.Data == nil || xi.Width <= 0 || xi.Height <= 0 || xi.BytesPerLine <= 0 {
		return nil, errInvalidXImageLayout
	}
	totalBytes := int64(xi.Height) * int64(xi.BytesPerLine)
	if totalBytes <= 0 || totalBytes > 256*1024*1024 {
		return nil, errInvalidXImageLayout
	}
	src := unsafe.Slice((*byte)(xi.Data), int(totalBytes))
	return decodeXImageToRGBA(xImagePixelLayout{
		Width:        int(xi.Width),
		Height:       int(xi.Height),
		BitsPerPixel: int(xi.BitsPerPixel),
		BytesPerLine: int(xi.BytesPerLine),
		ByteOrder:    int(xi.ByteOrder),
		Depth:        int(xi.Depth),
		RedMask:      xi.RedMask,
		GreenMask:    xi.GreenMask,
		BlueMask:     xi.BlueMask,
	}, src)
}

func (b *linuxX11Backend) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	if b.dpy != 0 {
		b.syms.xCloseDisplay(b.dpy)
		b.dpy = 0
		b.root = 0
	}
	return nil
}

func (b *linuxX11Backend) queryRootChildrenLocked() ([]uintptr, bool) {
	if b.syms.xQueryTree == nil || b.dpy == 0 || b.root == 0 {
		return nil, false
	}
	var rootRet, parentRet uintptr
	var childrenPtr unsafe.Pointer
	var nChildren uint32
	status := b.syms.xQueryTree(b.dpy, b.root, &rootRet, &parentRet, &childrenPtr, &nChildren)
	if childrenPtr != nil {
		defer b.syms.xFree(childrenPtr)
	}
	if status == 0 {
		return nil, false
	}
	if childrenPtr == nil || nChildren == 0 {
		return nil, true
	}
	if nChildren > 16384 {
		return nil, false
	}
	src := unsafe.Slice((*uintptr)(childrenPtr), int(nChildren))
	out := make([]uintptr, len(src))
	copy(out, src)
	return out, true
}

func (b *linuxX11Backend) queryParentWindowLocked(w uintptr) uintptr {
	if b.syms.xQueryTree == nil || b.dpy == 0 || w == 0 || w == b.root {
		return 0
	}
	var rootRet, parentRet uintptr
	var childrenPtr unsafe.Pointer
	var nChildren uint32
	status := b.syms.xQueryTree(b.dpy, w, &rootRet, &parentRet, &childrenPtr, &nChildren)
	if childrenPtr != nil {
		b.syms.xFree(childrenPtr)
	}
	if status == 0 || parentRet == 0 || parentRet == w {
		return 0
	}
	return parentRet
}

func (b *linuxX11Backend) clientListLocked() []uintptr {
	if list := b.readWindowListPropLocked(b.root, b.atoms.netClientListStack); len(list) > 0 {
		return list
	}
	return b.readWindowListPropLocked(b.root, b.atoms.netClientList)
}

func (b *linuxX11Backend) inspectWindowLocked(xid uintptr) (domain.WindowIdentity, bool) {
	var attr xWindowAttributesRaw
	if b.syms.xGetWindowAttributes(b.dpy, xid, &attr) == 0 {
		return domain.WindowIdentity{}, false
	}
	if attr.MapState != x11IsViewable || attr.Width <= 0 || attr.Height <= 0 {
		return domain.WindowIdentity{}, false
	}
	var rx, ry int32
	var child uintptr
	if b.syms.xTranslateCoordinates(b.dpy, xid, b.root, 0, 0, &rx, &ry, &child) == 0 {
		rx, ry = attr.X, attr.Y
	}
	pid := int(b.readCardinalPropLocked(xid, b.atoms.netWMPID))
	appID := b.readWMClassLocked(xid)
	title := b.readStringPropLocked(xid, b.atoms.netWMName, b.atoms.utf8String)
	if title == "" {
		title = b.readStringPropLocked(xid, b.atoms.wmName, x11AnyPropertyTy)
	}
	if pid <= 0 || appID == "" || title == "" {
		fillFrom := func(cand uintptr) {
			if cand == 0 || cand == b.root {
				return
			}
			if pid <= 0 {
				pid = int(b.readCardinalPropLocked(cand, b.atoms.netWMPID))
			}
			if appID == "" {
				appID = b.readWMClassLocked(cand)
			}
			if title == "" {
				title = b.readStringPropLocked(cand, b.atoms.netWMName, b.atoms.utf8String)
				if title == "" {
					title = b.readStringPropLocked(cand, b.atoms.wmName, x11AnyPropertyTy)
				}
			}
		}
		if leader := b.readSingleWindowPropLocked(xid, b.atoms.wmClientLeader); leader != 0 && leader != b.root && leader != xid {
			fillFrom(leader)
		}
		cur := xid
		for hops := 0; hops < 8 && (pid <= 0 || appID == "" || title == ""); hops++ {
			parent := b.queryParentWindowLocked(cur)
			if parent == 0 || parent == b.root || parent == cur {
				break
			}
			fillFrom(parent)
			if pid <= 0 || appID == "" || title == "" {
				if leader := b.readSingleWindowPropLocked(parent, b.atoms.wmClientLeader); leader != 0 && leader != b.root && leader != parent && leader != xid {
					fillFrom(leader)
				}
			}
			cur = parent
		}
	}
	isModal := false
	if b.atoms.netWMWindowType != 0 && b.atoms.netWMWindowTypeDlg != 0 {
		for _, a := range b.readWindowListPropLocked(xid, b.atoms.netWMWindowType) {
			if a == b.atoms.netWMWindowTypeDlg {
				isModal = true
				break
			}
		}
	}
	startNano := readLinuxProcessStartUnixNano(pid)
	bundleID := resolveLinuxProcExeBase(pid, startNano)
	return domain.WindowIdentity{
		WindowID:             fmt.Sprintf("0x%x", xid),
		PID:                  pid,
		ProcessStartUnixNano: startNano,
		AppID:                appID,
		BundleID:             bundleID,
		Title:                title,
		Bounds: domain.Rect{
			X:      float64(rx),
			Y:      float64(ry),
			Width:  float64(attr.Width),
			Height: float64(attr.Height),
		},
		Integrity: readLinuxWindowIntegrity(pid),
		IsModal:   isModal,
	}, true
}

func (b *linuxX11Backend) readSingleWindowPropLocked(w, prop uintptr) uintptr {
	list := b.readWindowListPropLocked(w, prop)
	if len(list) == 0 {
		return 0
	}
	return list[0]
}

func (b *linuxX11Backend) readWindowListPropLocked(w, prop uintptr) []uintptr {
	if prop == 0 {
		return nil
	}
	var actualType uintptr
	var actualFmt int32
	var nitems, bytesAfter uintptr
	var dataPtr unsafe.Pointer
	status := b.syms.xGetWindowProperty(b.dpy, w, prop, 0, 1024, 0, x11AnyPropertyTy, &actualType, &actualFmt, &nitems, &bytesAfter, &dataPtr)
	if dataPtr != nil {
		defer b.syms.xFree(dataPtr)
	}
	if status != x11Success || dataPtr == nil || actualFmt != 32 || nitems == 0 || nitems > 4096 {
		return nil
	}
	// Xlib format=32 always returns arrays of C `unsigned long` (8 bytes on LP64).
	src := unsafe.Slice((*uintptr)(dataPtr), int(nitems))
	out := make([]uintptr, len(src))
	copy(out, src)
	return out
}

func (b *linuxX11Backend) readCardinalPropLocked(w, prop uintptr) uint64 {
	vals := b.readWindowListPropLocked(w, prop)
	if len(vals) == 0 {
		return 0
	}
	return uint64(vals[0])
}

func (b *linuxX11Backend) readStringPropLocked(w, prop, reqType uintptr) string {
	if prop == 0 {
		return ""
	}
	var actualType uintptr
	var actualFmt int32
	var nitems, bytesAfter uintptr
	var dataPtr unsafe.Pointer
	status := b.syms.xGetWindowProperty(b.dpy, w, prop, 0, 512, 0, reqType, &actualType, &actualFmt, &nitems, &bytesAfter, &dataPtr)
	if dataPtr != nil {
		defer b.syms.xFree(dataPtr)
	}
	if status != x11Success || dataPtr == nil || actualFmt != 8 || nitems == 0 {
		return ""
	}
	if nitems > 2048 {
		nitems = 2048
	}
	raw := unsafe.Slice((*byte)(dataPtr), int(nitems))
	raw = bytes.TrimRight(raw, "\x00")
	return string(raw)
}

func (b *linuxX11Backend) readWMClassLocked(w uintptr) string {
	if b.atoms.wmClass == 0 {
		return ""
	}
	var actualType uintptr
	var actualFmt int32
	var nitems, bytesAfter uintptr
	var dataPtr unsafe.Pointer
	status := b.syms.xGetWindowProperty(b.dpy, w, b.atoms.wmClass, 0, 128, 0, x11AtomString, &actualType, &actualFmt, &nitems, &bytesAfter, &dataPtr)
	if dataPtr != nil {
		defer b.syms.xFree(dataPtr)
	}
	if status != x11Success || dataPtr == nil || actualFmt != 8 || nitems == 0 {
		return ""
	}
	if nitems > 512 {
		nitems = 512
	}
	raw := unsafe.Slice((*byte)(dataPtr), int(nitems))
	parts := bytes.Split(raw, []byte{0})
	// WM_CLASS contains "instance\0class\0"; prefer the class name (index 1) when non-empty.
	if len(parts) >= 2 && len(parts[1]) > 0 {
		return string(parts[1])
	}
	return string(parts[0])
}

func isExcludedPID(excludePIDs []int, pid int) bool {
	return pid > 0 && slices.Contains(excludePIDs, pid)
}

var defaultLinuxTrustedExePrefixes = []string{
	"/usr/",
	"/lib/",
	"/lib64/",
	"/opt/",
	"/snap/",
	"/var/lib/flatpak/",
	"/app/",
}

func classifyLinuxProcExePath(exe string) string {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(exe), " (deleted)"))
	if s == "" {
		return ""
	}
	clean := path.Clean(s)
	base := path.Base(clean)
	if base == "" || base == "." || base == "/" {
		return ""
	}
	for _, prefix := range defaultLinuxTrustedExePrefixes {
		if strings.HasPrefix(clean, prefix) {
			return base
		}
	}
	return "untrusted:" + base
}

func resolveLinuxProcExeBase(pid int, startNano int64) string {
	if pid <= 0 {
		return ""
	}
	return globalLinuxProcExeCache.getOrLoad(pid, startNano, func() string {
		exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
		if err != nil || exe == "" {
			return ""
		}
		return classifyLinuxProcExePath(exe)
	})
}
