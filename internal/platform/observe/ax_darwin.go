//go:build darwin

package observe

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	darwinAppServicesPath = "/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices"
	kAXValueCGPointType   = 1
	kAXValueCGSizeType    = 2
	axMaxDepth            = 5
	axMaxElements         = 96
)

var (
	darwinAXOnce            sync.Once
	darwinAXLoadErr         error
	axIsProcessTrusted      func() bool
	axCreateApplication     func(pid int32) uintptr
	axSetMessagingTimeout   func(element uintptr, timeoutInSeconds float32) int32
	axCopyAttributeValue    func(element uintptr, attribute uintptr, value *uintptr) int32
	axCopyElementAtPosition func(application uintptr, x float32, y float32, element *uintptr) int32
	axValueGetValue         func(value uintptr, valueType int32, valuePtr unsafe.Pointer) bool
	darwinAXCFRelease       func(cf uintptr)
	darwinAXCFArrayCount    func(arr uintptr) int64
	darwinAXCFArrayAt       func(arr uintptr, idx int64) uintptr
	darwinAXCFStrCreate     func(alloc uintptr, cstr *byte, encoding uint32) uintptr
	darwinAXCFStrGetCStr    func(str uintptr, buf *byte, maxLen int64, encoding uint32) bool
)

func loadDarwinAX() error {
	darwinAXOnce.Do(func() {
		lib, err := purego.Dlopen(darwinAppServicesPath, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			darwinAXLoadErr = err
			return
		}
		cfLib, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			darwinAXLoadErr = err
			return
		}
		darwinAXLoadErr = errors.Join(
			registerLibFuncSafe(&axIsProcessTrusted, lib, "AXIsProcessTrusted"),
			registerLibFuncSafe(&axCreateApplication, lib, "AXUIElementCreateApplication"),
			registerLibFuncSafe(&axSetMessagingTimeout, lib, "AXUIElementSetMessagingTimeout"),
			registerLibFuncSafe(&axCopyAttributeValue, lib, "AXUIElementCopyAttributeValue"),
			registerLibFuncSafe(&axCopyElementAtPosition, lib, "AXUIElementCopyElementAtPosition"),
			registerLibFuncSafe(&axValueGetValue, lib, "AXValueGetValue"),
			registerLibFuncSafe(&darwinAXCFRelease, cfLib, "CFRelease"),
			registerLibFuncSafe(&darwinAXCFArrayCount, cfLib, "CFArrayGetCount"),
			registerLibFuncSafe(&darwinAXCFArrayAt, cfLib, "CFArrayGetValueAtIndex"),
			registerLibFuncSafe(&darwinAXCFStrCreate, cfLib, "CFStringCreateWithCString"),
			registerLibFuncSafe(&darwinAXCFStrGetCStr, cfLib, "CFStringGetCString"),
		)
	})
	return darwinAXLoadErr
}

// IsAccessibilityTrusted checks macOS Accessibility TCC status read-only (never triggers a prompt in M1; ADR-0005).
func IsAccessibilityTrusted() bool {
	if err := loadDarwinAX(); err != nil || axIsProcessTrusted == nil {
		return false
	}
	return axIsProcessTrusted()
}

func makeCFString(s string) uintptr {
	b := append([]byte(s), 0)
	return darwinAXCFStrCreate(0, &b[0], kCFStringEncodingUTF8)
}

func readAXStringAttr(elem uintptr, attrName string) string {
	attr := makeCFString(attrName)
	if attr == 0 {
		return ""
	}
	defer darwinAXCFRelease(attr)

	var val uintptr
	if axCopyAttributeValue(elem, attr, &val) != 0 || val == 0 {
		return ""
	}
	defer darwinAXCFRelease(val)

	var buf [darwinMaxUTF8BufBytes]byte
	if darwinAXCFStrGetCStr(val, &buf[0], int64(len(buf)), kCFStringEncodingUTF8) {
		for i, c := range buf {
			if c == 0 {
				return string(buf[:i])
			}
		}
	}
	return ""
}

func readAXBounds(elem uintptr) (domain.Rect, bool) {
	posAttr := makeCFString("AXPosition")
	sizeAttr := makeCFString("AXSize")
	if posAttr == 0 || sizeAttr == 0 {
		if posAttr != 0 {
			darwinAXCFRelease(posAttr)
		}
		if sizeAttr != 0 {
			darwinAXCFRelease(sizeAttr)
		}
		return domain.Rect{}, false
	}
	defer darwinAXCFRelease(posAttr)
	defer darwinAXCFRelease(sizeAttr)

	var posVal, sizeVal uintptr
	if axCopyAttributeValue(elem, posAttr, &posVal) != 0 || posVal == 0 {
		return domain.Rect{}, false
	}
	defer darwinAXCFRelease(posVal)
	if axCopyAttributeValue(elem, sizeAttr, &sizeVal) != 0 || sizeVal == 0 {
		return domain.Rect{}, false
	}
	defer darwinAXCFRelease(sizeVal)

	var pt cgPoint
	var sz cgSize
	if !axValueGetValue(posVal, kAXValueCGPointType, unsafe.Pointer(&pt)) {
		return domain.Rect{}, false
	}
	if !axValueGetValue(sizeVal, kAXValueCGSizeType, unsafe.Pointer(&sz)) {
		return domain.Rect{}, false
	}
	r := domain.Rect{X: pt.X, Y: pt.Y, Width: sz.Width, Height: sz.Height}
	return r, r.Valid()
}

func isSensitiveAXRole(role string) bool {
	lower := strings.ToLower(strings.TrimSpace(role))
	return lower == "axsecuretextfield" || strings.Contains(lower, "password") || strings.Contains(lower, "secure")
}

// SnapshotUIElements probes the foreground macOS application via read-only AXUIElement with
// mandatory AXUIElementSetMessagingTimeout (0.35s) inside a bounded worker (ADR-0005).
// Password/secure fields are flagged sensitive and text values (AXValue) are NEVER read.
func SnapshotUIElements(ctx context.Context, runner *BoundedAXRunner, pid int) (AXSnapshot, error) {
	if err := loadDarwinAX(); err != nil {
		return AXSnapshot{}, err
	}
	if !IsAccessibilityTrusted() {
		return AXSnapshot{}, ErrAccessibilityNotGranted
	}
	if pid <= 0 || pid == os.Getpid() {
		return AXSnapshot{PID: pid, CapturedAt: time.Now()}, nil
	}
	if runner == nil {
		runner = NewBoundedAXRunner(2, 400*time.Millisecond)
	}
	return runner.Run(ctx, func() (AXSnapshot, error) {
		app := axCreateApplication(int32(pid))
		if app == 0 {
			return AXSnapshot{PID: pid, CapturedAt: time.Now()}, nil
		}
		defer darwinAXCFRelease(app)
		// Enforce OS-level Mach IPC messaging timeout so hung apps cannot freeze this thread.
		_ = axSetMessagingTimeout(app, 0.35)

		snap := AXSnapshot{
			PID:        pid,
			CapturedAt: time.Now(),
			Elements:   make([]UIElement, 0, 32),
		}

		winAttr := makeCFString("AXFocusedWindow")
		if winAttr == 0 {
			return snap, nil
		}
		defer darwinAXCFRelease(winAttr)

		var rootWin uintptr
		if axCopyAttributeValue(app, winAttr, &rootWin) != 0 || rootWin == 0 {
			return snap, nil
		}
		defer darwinAXCFRelease(rootWin)

		childrenAttr := makeCFString("AXChildren")
		if childrenAttr == 0 {
			return snap, nil
		}
		defer darwinAXCFRelease(childrenAttr)

		var walk func(elem uintptr, depth int, parentTitle string, ancestorSensitive bool)
		walk = func(elem uintptr, depth int, parentTitle string, ancestorSensitive bool) {
			if depth > axMaxDepth || len(snap.Elements) >= axMaxElements {
				snap.Truncated = true
				return
			}
			role := readAXStringAttr(elem, "AXRole")
			sensitive := ancestorSensitive || isSensitiveAXRole(role)
			rawName := ""
			if !sensitive {
				rawName = readAXStringAttr(elem, "AXTitle")
				if rawName == "" {
					rawName = readAXStringAttr(elem, "AXDescription")
				}
				if IsSensitiveAXContext(role, rawName) {
					sensitive = true
					rawName = ""
				}
			}
			cleanName := ""
			cleanParent := ""
			if !sensitive {
				cleanName = SanitizeAXLabelWithLimit(rawName, MaxAXNameRunes)
				cleanParent = parentTitle
			}
			if bounds, ok := readAXBounds(elem); ok {
				if sensitive || cleanName != "" || strings.Contains(strings.ToLower(role), "button") {
					snap.Elements = append(snap.Elements, UIElement{
						ID:          fmt.Sprintf("ax-%d-%d", pid, len(snap.Elements)+1),
						Role:        role,
						Name:        cleanName,
						ParentTitle: cleanParent,
						Bounds:      bounds,
						Enabled:     !sensitive,
						Sensitive:   sensitive,
					})
				}
			}
			if sensitive || depth == axMaxDepth || len(snap.Elements) >= axMaxElements {
				return
			}
			nextParent := cleanParent
			if cleanName != "" {
				nextParent = SanitizeAXLabel(rawName)
			}
			var arr uintptr
			if axCopyAttributeValue(elem, childrenAttr, &arr) != 0 || arr == 0 {
				return
			}
			defer darwinAXCFRelease(arr)
			n := darwinAXCFArrayCount(arr)
			for i := int64(0); i < n; i++ {
				if len(snap.Elements) >= axMaxElements {
					snap.Truncated = true
					break
				}
				child := darwinAXCFArrayAt(arr, i)
				if child != 0 {
					walk(child, depth+1, nextParent, sensitive)
				}
			}
		}

		walk(rootWin, 0, "", false)
		return snap, nil
	})
}
