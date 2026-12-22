//go:build darwin

package executor

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/web-casa/divemakeup/internal/broker"
	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	kCGHIDEventTap        uint32 = 0
	kCGEventLeftMouseDown uint32 = 1
	kCGEventLeftMouseUp   uint32 = 2
	kCGEventRightMouseDn  uint32 = 3
	kCGEventRightMouseUp  uint32 = 4
	kCGEventMouseMoved    uint32 = 5
	kCGEventLeftDragged   uint32 = 6
	kCGEventKeyDown       uint32 = 10
	kCGEventKeyUp         uint32 = 11
	kCGEventScrollWheel   uint32 = 22
	kCGEventOtherMouseDn  uint32 = 25
	kCGEventOtherMouseUp  uint32 = 26

	kCGMouseButtonLeft   uint32 = 0
	kCGMouseButtonRight  uint32 = 1
	kCGMouseButtonCenter uint32 = 2

	kCGEventSourceUserData         uint32 = 42
	kCGMouseEventClickState        uint32 = 1
	kCGScrollWheelEventIsCont      uint32 = 88
	kCGScrollWheelEventDeltaAxis1  uint32 = 11
	kCGScrollWheelEventDeltaAxis2  uint32 = 12
	kCGScrollWheelEventPointDelta1 uint32 = 96
	kCGScrollWheelEventPointDelta2 uint32 = 97

	kCGEventFlagMaskAlphaShift uint64 = 0x00010000
	kCGEventFlagMaskShift      uint64 = 0x00020000
	kCGEventFlagMaskControl    uint64 = 0x00040000
	kCGEventFlagMaskAlternate  uint64 = 0x00080000
	kCGEventFlagMaskCommand    uint64 = 0x00100000

	kUCKeyActionDisplay          uint16 = 3
	kUCKeyTranslateNoDeadKeysBit uint32 = 1 << 0

	// NSApplicationActivateIgnoringOtherApps = 1 << 1 (AppKit NSRunningApplication.h).
	nsAppActivateIgnoringOtherApps uint64 = 1 << 1
	darwinActivationTimeout               = 1200 * time.Millisecond
	darwinActivationPoll                  = 15 * time.Millisecond
	darwinAXFrontmostFallbackDelay        = 240 * time.Millisecond

	kCFStringEncodingUTF8         uint32  = 0x08000100
	kAXValueTypeCGPoint           int32   = 1
	kAXValueTypeCGSize            int32   = 2
	darwinAXPressTimeoutSec       float32 = 0.15
	darwinAXMaxParentHops                 = 2
	darwinAXHitMarginPx                   = 2.0
	darwinPasteSettleDelay                = 85 * time.Millisecond
	darwinPasteCancelRestoreDelay         = 40 * time.Millisecond
	kVKANSIV                      uint16  = 0x09
)

type cgPoint struct {
	X float64
	Y float64
}

type cgSize struct {
	Width  float64
	Height float64
}

type darwinExecSyms struct {
	once    sync.Once
	initErr error

	cgEventCreate                func(source uintptr) uintptr
	cgEventSetType               func(event uintptr, evType uint32)
	cgEventGetLocation           func(event uintptr) cgPoint
	cgEventSetLocation           func(event uintptr, location cgPoint)
	cgEventCreateMouseEvent      func(source uintptr, mouseType uint32, pos cgPoint, button uint32) uintptr
	cgEventCreateKeyboardEvent   func(source uintptr, virtualKey uint16, keyDown bool) uintptr
	cgEventKeyboardSetUnicodeStr func(event uintptr, length uint64, utf16Ptr *uint16)
	cgEventSetIntegerValueField  func(event uintptr, field uint32, value int64)
	cgEventSetFlags              func(event uintptr, flags uint64)
	cgEventPost                  func(tap uint32, event uintptr)
	cfRelease                    func(cf uintptr)

	// Optional read-only diagnostics & CoreFoundation / Accessibility symbols.
	cgPreflightListenEventAccess func() bool
	cgWindowListCopyWindowInfo   func(option uint32, relativeToWindow uint32) uintptr
	axIsProcessTrusted           func() bool
	axCreateSystemWide           func() uintptr
	axCreateApplication          func(pid int32) uintptr
	axCopyElementAtPosition      func(application uintptr, x float32, y float32, element *uintptr) int32
	axCopyAttributeValue         func(element uintptr, attribute uintptr, value *uintptr) int32
	axSetAttributeValue          func(element uintptr, attribute uintptr, value uintptr) int32
	axPerformAction              func(element uintptr, action uintptr) int32
	axSetMessagingTimeout        func(element uintptr, timeoutInSeconds float32) int32
	axGetPid                     func(element uintptr, pid *int32) int32
	axValueGetValue              func(value uintptr, valueType int32, valuePtr unsafe.Pointer) bool
	axValueGetTypeID             func() uintptr
	cfPreferencesCopyAppValue    func(key uintptr, applicationID uintptr) uintptr
	cfArrayGetCount              func(theArray uintptr) int64
	cfArrayGetValueAtIndex       func(theArray uintptr, idx int64) uintptr
	cfDictGetValue               func(theDict uintptr, key uintptr) uintptr
	cfNumberGetValue             func(number uintptr, theType int64, valuePtr unsafe.Pointer) bool
	cfNumberGetTypeID            func() uintptr
	cfBooleanGetTypeID           func() uintptr
	cfBooleanGetValue            func(b uintptr) bool
	cfDataGetBytePtr             func(data uintptr) uintptr
	cfDataGetLength              func(data uintptr) int64
	cfStringCreateWithCString    func(alloc uintptr, cStr *byte, enc uint32) uintptr
	cfStringGetCString           func(str uintptr, buf *byte, maxLen int64, enc uint32) bool
	cfStringGetTypeID            func() uintptr
	cfGetTypeID                  func(cf uintptr) uintptr
	kCFBooleanTrue               uintptr
	kCFPrefsAnyApplication       uintptr

	// Optional Carbon HIToolbox layout & Secure Keyboard Entry symbols.
	tisCopyCurrentKeyboardLayout          func() uintptr
	tisCopyCurrentASCIICapableKeybdLayout func() uintptr
	tisGetInputSourceProperty             func(source uintptr, propertyKey uintptr) uintptr
	ucKeyTranslate                        func(
		keyLayoutPtr uintptr,
		virtualKeyCode uint16,
		keyAction uint16,
		modifierKeyState uint32,
		keyboardType uint32,
		keyTranslateOptions uint32,
		deadKeyState *uint32,
		maxStringLength uint64,
		actualStringLength *uint64,
		unicodeString *uint16,
	) int32
	lmGetKbdType              func() uint8
	isSecureEventInputEnabled func() bool
	propUnicodeKeyLayoutData  uintptr

	// Explicit AppKit/ObjC symbols for fail-closed target PID activation (v0.5.1 Batch 1.2)
	// and safe NSPasteboard fast-paste with autorelease pool scoping.
	objcGetClass          func(name string) uintptr
	selRegisterName       func(name string) uintptr
	objcAutoreleasePush   func() uintptr
	objcAutoreleasePop    func(pool uintptr)
	objcMsgSendPtr        func(recv, sel uintptr) uintptr
	objcMsgSendPtrPtr     func(recv, sel, arg uintptr) uintptr
	objcMsgSendPtrInt32   func(recv, sel uintptr, pid int32) uintptr
	objcMsgSendPtrU64     func(recv, sel uintptr, idx uint64) uintptr
	objcMsgSendPtrCStr    func(recv, sel uintptr, cstr *byte) uintptr
	objcMsgSendBool       func(recv, sel uintptr) bool
	objcMsgSendBoolU64    func(recv, sel uintptr, opts uint64) bool
	objcMsgSendBoolPtrPtr func(recv, sel, a1, a2 uintptr) bool
	objcMsgSendInt32      func(recv, sel uintptr) int32
	objcMsgSendU64        func(recv, sel uintptr) uint64
	objcMsgSendI64        func(recv, sel uintptr) int64
	objcMsgSendCStr       func(recv, sel uintptr) *byte

	clsRunningApp        uintptr
	clsWorkspace         uintptr
	clsPasteboard        uintptr
	clsNSString          uintptr
	selRunningWithPID    uintptr
	selIsActive          uintptr
	selActivateWithOpt   uintptr
	selSharedWorkspace   uintptr
	selFrontmostApp      uintptr
	selProcessID         uintptr
	selGeneralPasteboard uintptr
	selTypes             uintptr
	selCount             uintptr
	selObjectAtIndex     uintptr
	selUTF8String        uintptr
	selStringForType     uintptr
	selClearContents     uintptr
	selSetStringForType  uintptr
	selChangeCount       uintptr
	selStringWithUTF8    uintptr
}

var globalDarwinExec darwinExecSyms

func (d *darwinExecSyms) init() error {
	d.once.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			d.initErr = fmt.Errorf("darwin executor: dlopen CoreGraphics: %w", err)
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			d.initErr = fmt.Errorf("darwin executor: dlopen CoreFoundation: %w", err)
			return
		}
		if _, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
			d.initErr = fmt.Errorf("darwin executor: dlopen Foundation: %w", err)
			return
		}
		if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
			d.initErr = fmt.Errorf("darwin executor: dlopen AppKit: %w", err)
			return
		}
		objc, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			d.initErr = fmt.Errorf("darwin executor: dlopen libobjc: %w", err)
			return
		}
		for _, item := range []struct {
			dst  any
			lib  uintptr
			name string
		}{
			{&d.cgEventCreate, cg, "CGEventCreate"},
			{&d.cgEventSetType, cg, "CGEventSetType"},
			{&d.cgEventGetLocation, cg, "CGEventGetLocation"},
			{&d.cgEventSetLocation, cg, "CGEventSetLocation"},
			{&d.cgEventCreateMouseEvent, cg, "CGEventCreateMouseEvent"},
			{&d.cgEventCreateKeyboardEvent, cg, "CGEventCreateKeyboardEvent"},
			{&d.cgEventKeyboardSetUnicodeStr, cg, "CGEventKeyboardSetUnicodeString"},
			{&d.cgEventSetIntegerValueField, cg, "CGEventSetIntegerValueField"},
			{&d.cgEventSetFlags, cg, "CGEventSetFlags"},
			{&d.cgEventPost, cg, "CGEventPost"},
			{&d.cfRelease, cf, "CFRelease"},
			{&d.objcGetClass, objc, "objc_getClass"},
			{&d.selRegisterName, objc, "sel_registerName"},
			{&d.objcMsgSendPtr, objc, "objc_msgSend"},
			{&d.objcMsgSendPtrPtr, objc, "objc_msgSend"},
			{&d.objcMsgSendPtrInt32, objc, "objc_msgSend"},
			{&d.objcMsgSendPtrU64, objc, "objc_msgSend"},
			{&d.objcMsgSendPtrCStr, objc, "objc_msgSend"},
			{&d.objcMsgSendBool, objc, "objc_msgSend"},
			{&d.objcMsgSendBoolU64, objc, "objc_msgSend"},
			{&d.objcMsgSendBoolPtrPtr, objc, "objc_msgSend"},
			{&d.objcMsgSendInt32, objc, "objc_msgSend"},
			{&d.objcMsgSendU64, objc, "objc_msgSend"},
			{&d.objcMsgSendI64, objc, "objc_msgSend"},
			{&d.objcMsgSendCStr, objc, "objc_msgSend"},
		} {
			sym, sErr := purego.Dlsym(item.lib, item.name)
			if sErr != nil || sym == 0 {
				d.initErr = fmt.Errorf("darwin executor: missing symbol %s: %w", item.name, sErr)
				return
			}
			purego.RegisterFunc(item.dst, sym)
		}

		// Optional permission diagnostic & CoreFoundation data helpers.
		if sym, sErr := purego.Dlsym(cg, "CGPreflightListenEventAccess"); sErr == nil && sym != 0 {
			purego.RegisterFunc(&d.cgPreflightListenEventAccess, sym)
		}
		if sym, sErr := purego.Dlsym(cg, "CGWindowListCopyWindowInfo"); sErr == nil && sym != 0 {
			purego.RegisterFunc(&d.cgWindowListCopyWindowInfo, sym)
		}
		if sym, sErr := purego.Dlsym(cf, "CFDataGetBytePtr"); sErr == nil && sym != 0 {
			purego.RegisterFunc(&d.cfDataGetBytePtr, sym)
		}
		if sym, sErr := purego.Dlsym(cf, "CFDataGetLength"); sErr == nil && sym != 0 {
			purego.RegisterFunc(&d.cfDataGetLength, sym)
		}
		for _, item := range []struct {
			dst  any
			name string
		}{
			{&d.cfPreferencesCopyAppValue, "CFPreferencesCopyAppValue"},
			{&d.cfArrayGetCount, "CFArrayGetCount"},
			{&d.cfArrayGetValueAtIndex, "CFArrayGetValueAtIndex"},
			{&d.cfDictGetValue, "CFDictionaryGetValue"},
			{&d.cfNumberGetValue, "CFNumberGetValue"},
			{&d.cfNumberGetTypeID, "CFNumberGetTypeID"},
			{&d.cfBooleanGetTypeID, "CFBooleanGetTypeID"},
			{&d.cfBooleanGetValue, "CFBooleanGetValue"},
			{&d.cfStringCreateWithCString, "CFStringCreateWithCString"},
			{&d.cfStringGetCString, "CFStringGetCString"},
			{&d.cfStringGetTypeID, "CFStringGetTypeID"},
			{&d.cfGetTypeID, "CFGetTypeID"},
		} {
			if sym, sErr := purego.Dlsym(cf, item.name); sErr == nil && sym != 0 {
				purego.RegisterFunc(item.dst, sym)
			}
		}
		if sym, sErr := purego.Dlsym(cf, "kCFBooleanTrue"); sErr == nil && sym != 0 {
			d.kCFBooleanTrue = *(*uintptr)(unsafe.Pointer(sym))
		}
		if sym, sErr := purego.Dlsym(cf, "kCFPreferencesAnyApplication"); sErr == nil && sym != 0 {
			d.kCFPrefsAnyApplication = *(*uintptr)(unsafe.Pointer(sym))
		}
		for _, item := range []struct {
			dst  any
			name string
		}{
			{&d.objcAutoreleasePush, "objc_autoreleasePoolPush"},
			{&d.objcAutoreleasePop, "objc_autoreleasePoolPop"},
		} {
			if sym, sErr := purego.Dlsym(objc, item.name); sErr == nil && sym != 0 {
				purego.RegisterFunc(item.dst, sym)
			}
		}
		if appSvc, aErr := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_LAZY|purego.RTLD_GLOBAL); aErr == nil && appSvc != 0 {
			for _, item := range []struct {
				dst  any
				name string
			}{
				{&d.axIsProcessTrusted, "AXIsProcessTrusted"},
				{&d.axCreateSystemWide, "AXUIElementCreateSystemWide"},
				{&d.axCreateApplication, "AXUIElementCreateApplication"},
				{&d.axCopyElementAtPosition, "AXUIElementCopyElementAtPosition"},
				{&d.axCopyAttributeValue, "AXUIElementCopyAttributeValue"},
				{&d.axSetAttributeValue, "AXUIElementSetAttributeValue"},
				{&d.axPerformAction, "AXUIElementPerformAction"},
				{&d.axSetMessagingTimeout, "AXUIElementSetMessagingTimeout"},
				{&d.axGetPid, "AXUIElementGetPid"},
				{&d.axValueGetValue, "AXValueGetValue"},
				{&d.axValueGetTypeID, "AXValueGetTypeID"},
			} {
				if sym, sErr := purego.Dlsym(appSvc, item.name); sErr == nil && sym != 0 {
					purego.RegisterFunc(item.dst, sym)
				}
			}
		}

		// Optional Carbon HIToolbox layout & Secure Keyboard Entry symbols; stripped environments
		// fall back gracefully to static ANSI darwinKeyMap without failing init().
		if carbon, cErr := purego.Dlopen("/System/Library/Frameworks/Carbon.framework/Carbon", purego.RTLD_LAZY|purego.RTLD_GLOBAL); cErr == nil && carbon != 0 {
			for _, item := range []struct {
				dst  any
				name string
			}{
				{&d.tisCopyCurrentKeyboardLayout, "TISCopyCurrentKeyboardLayoutInputSource"},
				{&d.tisCopyCurrentASCIICapableKeybdLayout, "TISCopyCurrentASCIICapableKeyboardLayoutInputSource"},
				{&d.tisGetInputSourceProperty, "TISGetInputSourceProperty"},
				{&d.ucKeyTranslate, "UCKeyTranslate"},
				{&d.lmGetKbdType, "LMGetKbdType"},
				{&d.isSecureEventInputEnabled, "IsSecureEventInputEnabled"},
			} {
				if sym, sErr := purego.Dlsym(carbon, item.name); sErr == nil && sym != 0 {
					purego.RegisterFunc(item.dst, sym)
				}
			}
			if sym, sErr := purego.Dlsym(carbon, "kTISPropertyUnicodeKeyLayoutData"); sErr == nil && sym != 0 {
				d.propUnicodeKeyLayoutData = *(*uintptr)(unsafe.Pointer(sym))
			}
		}

		d.clsRunningApp = d.objcGetClass("NSRunningApplication")
		d.clsWorkspace = d.objcGetClass("NSWorkspace")
		d.selRunningWithPID = d.selRegisterName("runningApplicationWithProcessIdentifier:")
		d.selIsActive = d.selRegisterName("isActive")
		d.selActivateWithOpt = d.selRegisterName("activateWithOptions:")
		d.selSharedWorkspace = d.selRegisterName("sharedWorkspace")
		d.selFrontmostApp = d.selRegisterName("frontmostApplication")
		d.selProcessID = d.selRegisterName("processIdentifier")
		d.clsPasteboard = d.objcGetClass("NSPasteboard")
		d.clsNSString = d.objcGetClass("NSString")
		d.selGeneralPasteboard = d.selRegisterName("generalPasteboard")
		d.selTypes = d.selRegisterName("types")
		d.selCount = d.selRegisterName("count")
		d.selObjectAtIndex = d.selRegisterName("objectAtIndex:")
		d.selUTF8String = d.selRegisterName("UTF8String")
		d.selStringForType = d.selRegisterName("stringForType:")
		d.selClearContents = d.selRegisterName("clearContents")
		d.selSetStringForType = d.selRegisterName("setString:forType:")
		d.selChangeCount = d.selRegisterName("changeCount")
		d.selStringWithUTF8 = d.selRegisterName("stringWithUTF8String:")
		if d.clsRunningApp == 0 || d.clsWorkspace == 0 ||
			d.selRunningWithPID == 0 || d.selIsActive == 0 ||
			d.selActivateWithOpt == 0 || d.selSharedWorkspace == 0 ||
			d.selFrontmostApp == 0 || d.selProcessID == 0 {
			d.initErr = fmt.Errorf("darwin executor: failed to resolve AppKit NSRunningApplication/NSWorkspace runtime selectors")
			return
		}
	})
	return d.initErr
}

// DetectDarwinLockdownMode returns true if macOS global Lockdown Mode (LDMGlobalEnabled)
// is enabled in global preferences. Strictly read-only diagnostic signal — never weakens any security check.
func DetectDarwinLockdownMode() bool {
	_ = globalDarwinExec.init()
	enabled, _ := globalDarwinExec.detectLockdownModeState()
	return enabled
}

func (d *darwinExecSyms) detectLockdownModeState() (enabled bool, available bool) {
	if d.cfPreferencesCopyAppValue == nil ||
		d.kCFPrefsAnyApplication == 0 ||
		d.cfStringCreateWithCString == nil ||
		d.cfGetTypeID == nil ||
		d.cfRelease == nil ||
		d.cfBooleanGetTypeID == nil ||
		d.cfBooleanGetValue == nil {
		return false, false
	}
	appID := d.kCFPrefsAnyApplication
	key := d.makeCFString("LDMGlobalEnabled")
	if key == 0 {
		return false, false
	}
	defer d.cfRelease(key)

	val := d.cfPreferencesCopyAppValue(key, appID)
	if val == 0 {
		return false, true
	}
	defer d.cfRelease(val)

	tid := d.cfGetTypeID(val)
	if tid == d.cfBooleanGetTypeID() {
		return d.cfBooleanGetValue(val), true
	}
	if d.cfNumberGetTypeID != nil && d.cfNumberGetValue != nil && tid == d.cfNumberGetTypeID() {
		const (
			kCFNumberSInt32Type int64 = 3
			kCFNumberSInt64Type int64 = 4
		)
		var n int64
		if d.cfNumberGetValue(val, kCFNumberSInt64Type, unsafe.Pointer(&n)) {
			return n == 1, true
		}
		var n32 int32
		if d.cfNumberGetValue(val, kCFNumberSInt32Type, unsafe.Pointer(&n32)) {
			return n32 == 1, true
		}
	}
	return false, true
}

func (d *darwinExecSyms) tryAXFrontmost(targetPID int) bool {
	if targetPID <= 0 || targetPID > math.MaxInt32 ||
		d.axIsProcessTrusted == nil || !d.axIsProcessTrusted() ||
		d.axCreateApplication == nil || d.axSetAttributeValue == nil ||
		d.cfStringCreateWithCString == nil || d.cfRelease == nil ||
		d.kCFBooleanTrue == 0 {
		return false
	}
	axApp := d.axCreateApplication(int32(targetPID))
	if axApp == 0 {
		return false
	}
	defer d.cfRelease(axApp)
	if d.axSetMessagingTimeout != nil {
		_ = d.axSetMessagingTimeout(axApp, darwinAXPressTimeoutSec)
	}
	cfAttrFrontmost := d.makeCFString("AXFrontmost")
	if cfAttrFrontmost == 0 {
		return false
	}
	defer d.cfRelease(cfAttrFrontmost)
	return d.axSetAttributeValue(axApp, cfAttrFrontmost, d.kCFBooleanTrue) == 0
}

// DiagnoseDarwinInputPermissions inspects Accessibility, Input Monitoring, Secure Keyboard Entry, and Lockdown Mode.
func DiagnoseDarwinInputPermissions() DarwinInputPermissions {
	_ = globalDarwinExec.init()
	return globalDarwinExec.permissions()
}

func (d *darwinExecSyms) permissions() DarwinInputPermissions {
	var p DarwinInputPermissions
	if d.axIsProcessTrusted != nil {
		p.AXCheckAvailable = true
		p.AccessibilityTrusted = d.axIsProcessTrusted()
	}
	if d.cgPreflightListenEventAccess != nil {
		p.ListenCheckAvailable = true
		p.InputMonitoringGranted = d.cgPreflightListenEventAccess()
	}
	if d.isSecureEventInputEnabled != nil {
		p.SecureCheckAvailable = true
		p.SecureInputActive = d.isSecureEventInputEnabled()
	}
	enabled, avail := d.detectLockdownModeState()
	p.LockdownCheckAvailable = avail
	p.LockdownModeEnabled = enabled
	return p
}

func (d *darwinExecSyms) hasLayoutTranslator() bool {
	return d.tisCopyCurrentKeyboardLayout != nil &&
		d.tisGetInputSourceProperty != nil &&
		d.propUnicodeKeyLayoutData != 0 &&
		d.ucKeyTranslate != nil &&
		d.cfDataGetBytePtr != nil &&
		d.cfDataGetLength != nil
}

func (d *darwinExecSyms) layoutDataFromSource(src uintptr) uintptr {
	if src == 0 {
		return 0
	}
	data := d.tisGetInputSourceProperty(src, d.propUnicodeKeyLayoutData)
	if data == 0 || d.cfDataGetLength(data) <= 0 {
		return 0
	}
	return d.cfDataGetBytePtr(data)
}

func (d *darwinExecSyms) currentLayoutTable() ([128]rune, bool) {
	var table [128]rune
	if !d.hasLayoutTranslator() {
		return table, false
	}

	var layoutPtr uintptr
	if curSrc := d.tisCopyCurrentKeyboardLayout(); curSrc != 0 {
		layoutPtr = d.layoutDataFromSource(curSrc)
		d.cfRelease(curSrc)
	}
	// When CJK/input-method sources yield nil unicode layout data, fall back to the active ASCII-capable layout.
	if layoutPtr == 0 && d.tisCopyCurrentASCIICapableKeybdLayout != nil {
		if asciiSrc := d.tisCopyCurrentASCIICapableKeybdLayout(); asciiSrc != 0 {
			layoutPtr = d.layoutDataFromSource(asciiSrc)
			d.cfRelease(asciiSrc)
		}
	}
	if layoutPtr == 0 {
		return table, false
	}

	var kbdType uint32
	if d.lmGetKbdType != nil {
		kbdType = uint32(d.lmGetKbdType())
	}

	populated := false
	var uniBuf [4]uint16
	for vk := uint16(0); vk < 128; vk++ {
		var deadKeyState uint32
		var actualLen uint64
		status := d.ucKeyTranslate(
			layoutPtr,
			vk,
			kUCKeyActionDisplay,
			0,
			kbdType,
			kUCKeyTranslateNoDeadKeysBit,
			&deadKeyState,
			uint64(len(uniBuf)),
			&actualLen,
			&uniBuf[0],
		)
		if status != 0 || actualLen == 0 {
			continue
		}
		if actualLen > uint64(len(uniBuf)) {
			actualLen = uint64(len(uniBuf))
		}
		runes := utf16.Decode(uniBuf[:actualLen])
		if len(runes) > 0 && runes[0] != 0 {
			table[vk] = unicode.ToLower(runes[0])
			populated = true
		}
	}
	return table, populated
}

// darwinKeycodeForCurrentLayout maps printable key tokens using the active macOS keyboard layout
// (AZERTY, QWERTZ, Dvorak, Colemak, CJK IME -> ASCII-capable fallback) and keeps non-character keys
// on static physical virtual keycodes.
func darwinKeycodeForCurrentLayout(token string) (uint16, bool) {
	norm := strings.ToLower(strings.TrimSpace(token))
	if _, isPrintable := isDarwinPrintableLayoutToken(norm); !isPrintable {
		return darwinKeycode(norm)
	}
	if table, ok := globalDarwinExec.currentLayoutTable(); ok {
		return matchKeycodeFromTranslatedTable(norm, table)
	}
	return darwinKeycode(norm)
}

type darwinExecutor struct {
	opts Options
}

func newNativeExecutor(opts Options) broker.Executor {
	return &darwinExecutor{opts: opts}
}

func (e *darwinExecutor) setAutomation(active bool) {
	if e.opts.OnAutomationState != nil {
		e.opts.OnAutomationState(active)
	}
}

func (e *darwinExecutor) preflightInput(isKeyboard bool) error {
	perms := globalDarwinExec.permissions()
	if perms.AXCheckAvailable && !perms.AccessibilityTrusted {
		return formatDarwinInputBlockedErr(perms, isKeyboard)
	}
	if isKeyboard && perms.SecureCheckAvailable && perms.SecureInputActive {
		return formatDarwinInputBlockedErr(perms, true)
	}
	return nil
}

func (e *darwinExecutor) currentLocation() domain.Point {
	ev := globalDarwinExec.cgEventCreate(0)
	if ev == 0 {
		return domain.Point{}
	}
	defer globalDarwinExec.cfRelease(ev)
	pt := globalDarwinExec.cgEventGetLocation(ev)
	return domain.Point{X: pt.X, Y: pt.Y}
}

func (e *darwinExecutor) postEvent(ev uintptr, isKeyboard bool) error {
	if ev == 0 {
		return formatDarwinInputBlockedErr(globalDarwinExec.permissions(), isKeyboard)
	}
	if e.opts.SourceTag != 0 {
		globalDarwinExec.cgEventSetIntegerValueField(ev, kCGEventSourceUserData, int64(e.opts.SourceTag))
	}
	globalDarwinExec.cgEventPost(kCGHIDEventTap, ev)
	return nil
}

func (e *darwinExecutor) postMouse(evType uint32, pt domain.Point, btn uint32, clickCount int64) error {
	ev := globalDarwinExec.cgEventCreateMouseEvent(0, evType, cgPoint{X: pt.X, Y: pt.Y}, btn)
	if ev == 0 {
		return formatDarwinInputBlockedErr(globalDarwinExec.permissions(), false)
	}
	defer globalDarwinExec.cfRelease(ev)
	if clickCount > 1 {
		globalDarwinExec.cgEventSetIntegerValueField(ev, kCGMouseEventClickState, clickCount)
	}
	return e.postEvent(ev, false)
}

func (e *darwinExecutor) moveTo(ctx context.Context, to domain.Point, preset domain.SpeedPreset, dragged bool) error {
	from := e.currentLocation()
	pts, stepDelay := InterpolatePath(from, to, preset)
	if e.opts.StepIntervalOverride > 0 {
		stepDelay = e.opts.StepIntervalOverride
	}
	evType := kCGEventMouseMoved
	if dragged {
		evType = kCGEventLeftDragged
	}
	for i, pt := range pts {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := e.postMouse(evType, pt, kCGMouseButtonLeft, 1); err != nil {
			return err
		}
		if i < len(pts)-1 && stepDelay > 0 {
			if err := sleepContext(ctx, stepDelay); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *darwinExecSyms) axFrontmostPID() int {
	if d.axCreateSystemWide == nil || d.axCopyAttributeValue == nil || d.axGetPid == nil ||
		d.cfStringCreateWithCString == nil || d.cfRelease == nil {
		return 0
	}
	sysElem := d.axCreateSystemWide()
	if sysElem == 0 {
		return 0
	}
	defer d.cfRelease(sysElem)
	if d.axSetMessagingTimeout != nil {
		_ = d.axSetMessagingTimeout(sysElem, darwinAXPressTimeoutSec)
	}
	attr := d.makeCFString("AXFocusedApplication")
	if attr == 0 {
		return 0
	}
	defer d.cfRelease(attr)
	var focusedApp uintptr
	if rc := d.axCopyAttributeValue(sysElem, attr, &focusedApp); rc != 0 || focusedApp == 0 {
		return 0
	}
	defer d.cfRelease(focusedApp)
	var pid int32
	if rc := d.axGetPid(focusedApp, &pid); rc != 0 || pid <= 0 {
		return 0
	}
	return int(pid)
}

func (d *darwinExecSyms) cgFrontmostLayer0PID() int {
	if d.cgWindowListCopyWindowInfo == nil || d.cfArrayGetCount == nil ||
		d.cfArrayGetValueAtIndex == nil || d.cfDictGetValue == nil ||
		d.cfNumberGetValue == nil || d.cfStringCreateWithCString == nil || d.cfRelease == nil {
		return 0
	}
	const (
		kCGWindowListOptionOnScreenOnly    uint32 = 1 << 0
		kCGWindowListExcludeDesktopElement uint32 = 1 << 4
		kCFNumberSInt64Type                int64  = 4
	)
	list := d.cgWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly|kCGWindowListExcludeDesktopElement, 0)
	if list == 0 {
		return 0
	}
	defer d.cfRelease(list)
	keyLayer := d.makeCFString("kCGWindowLayer")
	if keyLayer == 0 {
		return 0
	}
	defer d.cfRelease(keyLayer)
	keyPID := d.makeCFString("kCGWindowOwnerPID")
	if keyPID == 0 {
		return 0
	}
	defer d.cfRelease(keyPID)

	n := d.cfArrayGetCount(list)
	for i := int64(0); i < n; i++ {
		dict := d.cfArrayGetValueAtIndex(list, i)
		if dict == 0 {
			continue
		}
		layerRef := d.cfDictGetValue(dict, keyLayer)
		if layerRef == 0 {
			continue
		}
		var layer int64
		if !d.cfNumberGetValue(layerRef, kCFNumberSInt64Type, unsafe.Pointer(&layer)) || layer != 0 {
			continue
		}
		pidRef := d.cfDictGetValue(dict, keyPID)
		if pidRef == 0 {
			continue
		}
		var pid int64
		if d.cfNumberGetValue(pidRef, kCFNumberSInt64Type, unsafe.Pointer(&pid)) && pid > 0 {
			return int(pid)
		}
	}
	return 0
}

// frontmostPID queries live frontmost process identity via synchronous HIServices/WindowServer IPC
// (AXFocusedApplication -> CGWindowListCopyWindowInfo layer-0 fallback -> NSWorkspace fallback).
// Headless dive-broker runs without an NSApplication/CFRunLoop pump on macOS 14+, where
// NSWorkspace.sharedWorkspace.frontmostApplication otherwise caches its first queried PID forever.
func (e *darwinExecutor) frontmostPID() int {
	if pid := globalDarwinExec.axFrontmostPID(); pid > 0 {
		return pid
	}
	if pid := globalDarwinExec.cgFrontmostLayer0PID(); pid > 0 {
		return pid
	}
	if globalDarwinExec.objcAutoreleasePush != nil && globalDarwinExec.objcAutoreleasePop != nil {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		pool := globalDarwinExec.objcAutoreleasePush()
		defer globalDarwinExec.objcAutoreleasePop(pool)
	}
	ws := globalDarwinExec.objcMsgSendPtr(globalDarwinExec.clsWorkspace, globalDarwinExec.selSharedWorkspace)
	if ws == 0 {
		return 0
	}
	app := globalDarwinExec.objcMsgSendPtr(ws, globalDarwinExec.selFrontmostApp)
	if app == 0 {
		return 0
	}
	return int(globalDarwinExec.objcMsgSendInt32(app, globalDarwinExec.selProcessID))
}

// ensureAppActivated activates the broker-verified TargetPID before posting macOS pointer/key events
// and verifies frontmost process identity fail-closed (v0.5.1 Batch 1.2).
// Note: headless dive-broker has no NSApplication run loop, so NSRunningApplication.isActive can
// remain stale false even when NSWorkspace.frontmostApplication.processIdentifier already matches.
func (e *darwinExecutor) ensureAppActivated(ctx context.Context, targetPID int) error {
	if targetPID <= 0 || targetPID > math.MaxInt32 {
		return fmt.Errorf("darwin executor: invalid target pid %d", targetPID)
	}
	app := globalDarwinExec.objcMsgSendPtrInt32(globalDarwinExec.clsRunningApp, globalDarwinExec.selRunningWithPID, int32(targetPID))
	if app == 0 {
		return fmt.Errorf("darwin executor: target pid %d is not running", targetPID)
	}
	if e.frontmostPID() == targetPID {
		return nil
	}
	if !globalDarwinExec.objcMsgSendBoolU64(app, globalDarwinExec.selActivateWithOpt, nsAppActivateIgnoringOtherApps) {
		return fmt.Errorf("darwin executor: failed to activate target pid %d", targetPID)
	}
	started := time.Now()
	deadline := started.Add(darwinActivationTimeout)
	axTried := false
	for {
		if e.frontmostPID() == targetPID {
			return nil
		}
		now := time.Now()
		if !axTried && now.Sub(started) >= darwinAXFrontmostFallbackDelay {
			axTried = true
			_ = globalDarwinExec.tryAXFrontmost(targetPID)
			if e.frontmostPID() == targetPID {
				return nil
			}
		}
		if now.After(deadline) {
			lockdown, _ := globalDarwinExec.detectLockdownModeState()
			return formatDarwinActivationTimeoutErr(targetPID, e.frontmostPID(), lockdown)
		}
		if err := sleepContext(ctx, darwinActivationPoll); err != nil {
			return err
		}
	}
}

func (d *darwinExecSyms) hasAXDirectPress() bool {
	return d.axIsProcessTrusted != nil &&
		d.axCreateApplication != nil &&
		d.axCopyElementAtPosition != nil &&
		d.axCopyAttributeValue != nil &&
		d.axPerformAction != nil &&
		d.axSetMessagingTimeout != nil &&
		d.cfStringCreateWithCString != nil &&
		d.cfStringGetCString != nil &&
		d.cfStringGetTypeID != nil &&
		d.cfGetTypeID != nil &&
		d.cfRelease != nil
}

func (d *darwinExecSyms) makeCFString(s string) uintptr {
	b := append([]byte(s), 0)
	return d.cfStringCreateWithCString(0, &b[0], kCFStringEncodingUTF8)
}

func (d *darwinExecSyms) readAXRole(elem uintptr) string {
	attr := d.makeCFString("AXRole")
	if attr == 0 {
		return ""
	}
	defer d.cfRelease(attr)

	var val uintptr
	if d.axCopyAttributeValue(elem, attr, &val) != 0 || val == 0 {
		return ""
	}
	defer d.cfRelease(val)
	if d.cfGetTypeID(val) != d.cfStringGetTypeID() {
		return ""
	}
	var buf [128]byte
	if !d.cfStringGetCString(val, &buf[0], int64(len(buf)), kCFStringEncodingUTF8) {
		return ""
	}
	for i, c := range buf {
		if c == 0 {
			return string(buf[:i])
		}
	}
	return string(buf[:])
}

func (d *darwinExecSyms) readAXBounds(elem uintptr) (domain.Rect, bool) {
	if d.axValueGetValue == nil || d.axValueGetTypeID == nil {
		return domain.Rect{}, false
	}
	posAttr := d.makeCFString("AXPosition")
	sizeAttr := d.makeCFString("AXSize")
	if posAttr == 0 || sizeAttr == 0 {
		if posAttr != 0 {
			d.cfRelease(posAttr)
		}
		if sizeAttr != 0 {
			d.cfRelease(sizeAttr)
		}
		return domain.Rect{}, false
	}
	defer d.cfRelease(posAttr)
	defer d.cfRelease(sizeAttr)

	var posVal, sizeVal uintptr
	if d.axCopyAttributeValue(elem, posAttr, &posVal) != 0 || posVal == 0 {
		return domain.Rect{}, false
	}
	defer d.cfRelease(posVal)
	if d.axCopyAttributeValue(elem, sizeAttr, &sizeVal) != 0 || sizeVal == 0 {
		return domain.Rect{}, false
	}
	defer d.cfRelease(sizeVal)

	axValType := d.axValueGetTypeID()
	if d.cfGetTypeID(posVal) != axValType || d.cfGetTypeID(sizeVal) != axValType {
		return domain.Rect{}, false
	}
	var pt cgPoint
	var sz cgSize
	if !d.axValueGetValue(posVal, kAXValueTypeCGPoint, unsafe.Pointer(&pt)) {
		return domain.Rect{}, false
	}
	if !d.axValueGetValue(sizeVal, kAXValueTypeCGSize, unsafe.Pointer(&sz)) {
		return domain.Rect{}, false
	}
	r := domain.Rect{X: pt.X, Y: pt.Y, Width: sz.Width, Height: sz.Height}
	return r, r.Valid()
}

// tryAXDirectPress triggers an unambiguous discrete control directly via Accessibility AXPress
// without moving the user's physical mouse cursor or stealing focus. It requires readable positive
// finite bounds containing (x, y) within 2px and matching target PID ownership when available.
// Only unsupported/disabled AX errors fall back to CGEvent click; other errors fail ambiguous.
func (e *darwinExecutor) tryAXDirectPress(targetPID int, x, y float32) (bool, error) {
	d := &globalDarwinExec
	if targetPID <= 0 || targetPID > math.MaxInt32 || !d.hasAXDirectPress() || !d.axIsProcessTrusted() {
		return false, nil
	}
	if !isFinite(float64(x)) || !isFinite(float64(y)) {
		return false, nil
	}
	appElem := d.axCreateApplication(int32(targetPID))
	if appElem == 0 {
		return false, nil
	}
	defer d.cfRelease(appElem)
	_ = d.axSetMessagingTimeout(appElem, darwinAXPressTimeoutSec)

	var hitElem uintptr
	if d.axCopyElementAtPosition(appElem, x, y, &hitElem) != 0 || hitElem == 0 {
		return false, nil
	}
	cur := hitElem
	defer func() {
		if cur != 0 {
			d.cfRelease(cur)
		}
	}()

	pressAttr := d.makeCFString("AXPress")
	if pressAttr == 0 {
		return false, nil
	}
	defer d.cfRelease(pressAttr)

	parentAttr := d.makeCFString("AXParent")
	if parentAttr == 0 {
		return false, nil
	}
	defer d.cfRelease(parentAttr)

	for hop := 0; hop <= darwinAXMaxParentHops; hop++ {
		_ = d.axSetMessagingTimeout(cur, darwinAXPressTimeoutSec)
		if d.axGetPid != nil {
			var elemPID int32
			if d.axGetPid(cur, &elemPID) != 0 || int(elemPID) != targetPID {
				return false, nil
			}
		}
		role := d.readAXRole(cur)
		if isEditableOrContainerStopAXRole(role) {
			return false, nil
		}
		if isDiscretePressableAXRole(role) {
			bounds, ok := d.readAXBounds(cur)
			if !ok || !axRectContainsWithMargin(bounds, float64(x), float64(y), darwinAXHitMarginPx) {
				return false, nil
			}
			rc := d.axPerformAction(cur, pressAttr)
			if rc == 0 {
				return true, nil
			}
			if isFallbackSafeAXPressError(rc) {
				return false, nil
			}
			return false, fmt.Errorf("darwin executor: AXPress failed (AXError=%d)", rc)
		}
		if hop == darwinAXMaxParentHops {
			return false, nil
		}
		var parent uintptr
		if d.axCopyAttributeValue(cur, parentAttr, &parent) != 0 || parent == 0 {
			return false, nil
		}
		d.cfRelease(cur)
		cur = parent
	}
	return false, nil
}

func (d *darwinExecSyms) hasPasteboard() bool {
	return d.clsPasteboard != 0 &&
		d.clsNSString != 0 &&
		d.objcAutoreleasePush != nil &&
		d.objcAutoreleasePop != nil &&
		d.selGeneralPasteboard != 0 &&
		d.selTypes != 0 &&
		d.selCount != 0 &&
		d.selObjectAtIndex != 0 &&
		d.selUTF8String != 0 &&
		d.selStringForType != 0 &&
		d.selClearContents != 0 &&
		d.selSetStringForType != 0 &&
		d.selChangeCount != 0 &&
		d.selStringWithUTF8 != 0
}

func (d *darwinExecSyms) nsString(s string) uintptr {
	b := append([]byte(s), 0)
	return d.objcMsgSendPtrCStr(d.clsNSString, d.selStringWithUTF8, &b[0])
}

func cStringToGoStrict(ptr *byte, maxLen int) (string, bool) {
	if ptr == nil || maxLen <= 0 {
		return "", false
	}
	buf := unsafe.Slice(ptr, maxLen)
	for i, c := range buf {
		if c == 0 {
			return string(buf[:i]), true
		}
	}
	return "", false
}

// tryPasteText temporarily places plain text onto NSPasteboard.generalPasteboard, posts Cmd+V,
// and restores the prior plain-text string ONLY if changeCount matches ours after settle.
// If the pasteboard holds rich non-text items (files, images, RTF, etc.), it refuses and returns
// (false, nil) so the caller falls back to Unicode typing without clobbering user clipboard data.
func (e *darwinExecutor) tryPasteText(ctx context.Context, text string) (handled bool, err error) {
	d := &globalDarwinExec
	if !d.hasPasteboard() {
		return false, nil
	}
	// Pin goroutine to a single OS thread so objc_autoreleasePoolPush and objc_autoreleasePoolPop
	// ALWAYS execute on the same thread's TLS autorelease stack across sleepContext yields.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	pool := d.objcAutoreleasePush()
	defer d.objcAutoreleasePop(pool)

	pb := d.objcMsgSendPtr(d.clsPasteboard, d.selGeneralPasteboard)
	if pb == 0 {
		return false, nil
	}
	preCount := d.objcMsgSendI64(pb, d.selChangeCount)
	types := d.objcMsgSendPtr(pb, d.selTypes)
	var typeCount uint64
	if types != 0 {
		typeCount = d.objcMsgSendU64(types, d.selCount)
	}
	for i := uint64(0); i < typeCount; i++ {
		item := d.objcMsgSendPtrU64(types, d.selObjectAtIndex, i)
		if item == 0 {
			return false, nil
		}
		ut, ok := cStringToGoStrict(d.objcMsgSendCStr(item, d.selUTF8String), 256)
		if !ok || !isPlainTextPasteboardType(ut) {
			return false, nil
		}
	}

	plainType := d.nsString("public.utf8-plain-text")
	if plainType == 0 {
		return false, nil
	}

	hadPrior := typeCount > 0
	var priorText string
	if hadPrior {
		priorNS := d.objcMsgSendPtrPtr(pb, d.selStringForType, plainType)
		if priorNS == 0 {
			// Unexpected nil string when types reported non-empty; fail safe to typing.
			return false, nil
		}
		var ok bool
		priorText, ok = cStringToGoStrict(d.objcMsgSendCStr(priorNS, d.selUTF8String), 1<<20)
		if !ok {
			// Oversized plain-text clipboard (>1 MiB); fail safe to typing instead of truncating.
			return false, nil
		}
	}

	newNS := d.nsString(text)
	if newNS == 0 {
		return false, nil
	}
	// Abort without touching clipboard if another process modified pasteboard during inspection.
	if d.objcMsgSendI64(pb, d.selChangeCount) != preCount {
		return false, nil
	}
	_ = d.objcMsgSendI64(pb, d.selClearContents)
	if !d.objcMsgSendBoolPtrPtr(pb, d.selSetStringForType, newNS, plainType) {
		if hadPrior {
			if pNS := d.nsString(priorText); pNS != 0 {
				_ = d.objcMsgSendI64(pb, d.selClearContents)
				_ = d.objcMsgSendBoolPtrPtr(pb, d.selSetStringForType, pNS, plainType)
			}
		}
		return false, nil
	}
	ourChangeCount := d.objcMsgSendI64(pb, d.selChangeCount)
	restoreIfUnchanged := func() {
		if d.objcMsgSendI64(pb, d.selChangeCount) == ourChangeCount {
			_ = d.objcMsgSendI64(pb, d.selClearContents)
			if hadPrior {
				if pNS := d.nsString(priorText); pNS != 0 {
					_ = d.objcMsgSendBoolPtrPtr(pb, d.selSetStringForType, pNS, plainType)
				}
			}
		}
	}

	kc, ok := darwinKeycodeForCurrentLayout("v")
	if !ok {
		kc = kVKANSIV
	}
	if err := e.postKey(kc, true, kCGEventFlagMaskCommand); err != nil {
		restoreIfUnchanged()
		return false, nil
	}
	upErr := e.postKey(kc, false, kCGEventFlagMaskCommand)
	if upErr == nil {
		if sErr := sleepContext(ctx, darwinPasteSettleDelay); sErr != nil {
			_ = sleepContext(context.Background(), darwinPasteCancelRestoreDelay)
		}
	}
	restoreIfUnchanged()
	if upErr != nil {
		return true, upErr
	}
	return true, nil
}

func (e *darwinExecutor) Execute(ctx context.Context, act domain.Action) (domain.Outcome, error) {
	out, _, err := e.ExecuteWithProgress(ctx, act)
	return out, err
}

func (e *darwinExecutor) ExecuteWithProgress(ctx context.Context, act domain.Action) (domain.Outcome, broker.ExecProgress, error) {
	if err := ctx.Err(); err != nil {
		return domain.OutcomeNotStarted, broker.ExecProgress{}, err
	}

	switch act.Kind {
	case domain.ActionOpenURL:
		cleanURL, err := domain.ValidateOpenURLTarget(act.Text)
		if err != nil {
			return domain.OutcomeRejected, broker.ExecProgress{}, err
		}
		lower := strings.ToLower(cleanURL)
		if strings.HasPrefix(cleanURL, "-") || (!strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://")) || strings.ContainsAny(cleanURL, "\"\\") {
			return domain.OutcomeRejected, broker.ExecProgress{}, fmt.Errorf("%w: only http/https URLs permitted", domain.ErrInvalidOpenURL)
		}
		args, err := darwinOpenURLArgs(cleanURL, act.App)
		if err != nil {
			return domain.OutcomeRejected, broker.ExecProgress{}, err
		}
		e.setAutomation(true)
		defer e.setAutomation(false)
		if err := exec.CommandContext(ctx, "/usr/bin/open", args...).Run(); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, fmt.Errorf("darwin open_url failed: %w", err)
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionOpenApp:
		cleanApp, _, err := domain.ValidateOpenAppTarget(act.Text)
		if err != nil {
			return domain.OutcomeRejected, broker.ExecProgress{}, err
		}
		e.setAutomation(true)
		defer e.setAutomation(false)
		var lastErr error
		for _, args := range darwinOpenAppArgs(cleanApp) {
			if err := exec.CommandContext(ctx, "/usr/bin/open", args...).Run(); err == nil {
				return domain.OutcomeSubmitted, broker.ExecProgress{}, nil
			} else {
				lastErr = err
			}
		}
		return domain.OutcomeFailed, broker.ExecProgress{}, fmt.Errorf("darwin open_app failed for %q: %w", cleanApp, lastErr)
	}

	if err := globalDarwinExec.init(); err != nil {
		return domain.OutcomeFailed, broker.ExecProgress{}, err
	}

	// Zero-cursor Accessibility direct press for unambiguous discrete controls on single left click.
	isSingleLeftClick := act.Kind == domain.ActionClick &&
		!act.Hold &&
		(act.MouseButton == "" || strings.EqualFold(strings.TrimSpace(act.MouseButton), "left"))
	if isSingleLeftClick && act.TargetPID > 0 {
		if err := e.preflightInput(false); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		pressed, axErr := e.tryAXDirectPress(act.TargetPID, float32(act.TargetPoint.X), float32(act.TargetPoint.Y))
		if axErr != nil {
			return domain.OutcomeUnknown, broker.ExecProgress{}, axErr
		}
		if pressed {
			return domain.OutcomeSubmitted, broker.ExecProgress{}, nil
		}
	}

	if actionMovesPointer(act) {
		if err := waitForUserMouseRelease(ctx, e.opts.IsUserMouseButtonHeld); err != nil {
			if errors.Is(err, ErrUserMouseHeld) {
				return domain.OutcomeFailed, broker.ExecProgress{}, err
			}
			return domain.OutcomeNotStarted, broker.ExecProgress{}, err
		}
	}

	e.setAutomation(true)
	defer e.setAutomation(false)

	switch act.Kind {
	case domain.ActionFocusWindow:
		if err := e.ensureAppActivated(ctx, act.TargetPID); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick,
		domain.ActionDrag, domain.ActionScroll, domain.ActionPress, domain.ActionHotkey, domain.ActionText:
		isKeyboard := act.Kind == domain.ActionPress || act.Kind == domain.ActionHotkey || act.Kind == domain.ActionText
		if err := e.preflightInput(isKeyboard); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		if act.TargetPID > 0 {
			if err := e.ensureAppActivated(ctx, act.TargetPID); err != nil {
				return domain.OutcomeFailed, broker.ExecProgress{}, err
			}
		}
	case domain.ActionMove:
		if err := e.preflightInput(false); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
	}

	switch act.Kind {
	case domain.ActionMove:
		if err := e.moveTo(ctx, act.TargetPoint, act.Speed, false); err != nil {
			return domain.OutcomeUnknown, broker.ExecProgress{}, err
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick:
		if err := e.moveTo(ctx, act.TargetPoint, act.Speed, false); err != nil {
			return domain.OutcomeUnknown, broker.ExecProgress{}, err
		}
		btn, downType, upType := darwinMouseButton(act.MouseButton)
		if act.Kind == domain.ActionRightClick {
			btn, downType, upType = kCGMouseButtonRight, kCGEventRightMouseDn, kCGEventRightMouseUp
		}
		clicks := int64(1)
		if act.Kind == domain.ActionDoubleClick {
			clicks = 2
		}
		for c := int64(1); c <= clicks; c++ {
			if err := ctx.Err(); err != nil {
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
			if err := e.postMouse(downType, act.TargetPoint, btn, c); err != nil {
				return domain.OutcomeFailed, broker.ExecProgress{}, err
			}
			if act.Hold && c == clicks {
				return domain.OutcomeSubmitted, broker.ExecProgress{}, nil
			}
			if err := e.postMouse(upType, act.TargetPoint, btn, c); err != nil {
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionDrag:
		if err := e.moveTo(ctx, act.TargetPoint, act.Speed, false); err != nil {
			return domain.OutcomeUnknown, broker.ExecProgress{}, err
		}
		if err := e.postMouse(kCGEventLeftMouseDown, act.TargetPoint, kCGMouseButtonLeft, 1); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		if err := e.moveTo(ctx, act.EndPoint, act.Speed, true); err != nil {
			_ = e.postMouse(kCGEventLeftMouseUp, act.EndPoint, kCGMouseButtonLeft, 1)
			return domain.OutcomeUnknown, broker.ExecProgress{}, err
		}
		if !act.Hold {
			if err := e.postMouse(kCGEventLeftMouseUp, act.EndPoint, kCGMouseButtonLeft, 1); err != nil {
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionScroll:
		// Move pointer onto verified target point before scrolling so wheel events cannot spill onto background windows (Pi P1-2).
		if act.TargetPoint.X != 0 || act.TargetPoint.Y != 0 {
			if err := e.moveTo(ctx, act.TargetPoint, act.Speed, false); err != nil {
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
		}
		// Strictly NON-VARIADIC scroll event construction (ABI-safe on both darwin/arm64 & darwin/amd64).
		ev := globalDarwinExec.cgEventCreate(0)
		if ev == 0 {
			return domain.OutcomeFailed, broker.ExecProgress{}, formatDarwinInputBlockedErr(globalDarwinExec.permissions(), false)
		}
		defer globalDarwinExec.cfRelease(ev)
		globalDarwinExec.cgEventSetType(ev, kCGEventScrollWheel)
		if act.TargetPoint.Valid() && (act.TargetPoint.X != 0 || act.TargetPoint.Y != 0) && globalDarwinExec.cgEventSetLocation != nil {
			globalDarwinExec.cgEventSetLocation(ev, cgPoint{X: act.TargetPoint.X, Y: act.TargetPoint.Y})
		}
		lineDY, ptDY := normalizeDarwinScrollAxis(act.DeltaY)
		lineDX, ptDX := normalizeDarwinScrollAxis(act.DeltaX)
		// Set line-axis deltas BEFORE IsContinuous + PointDelta so CoreGraphics does not clobber PointDelta.
		globalDarwinExec.cgEventSetIntegerValueField(ev, kCGScrollWheelEventDeltaAxis1, lineDY)
		globalDarwinExec.cgEventSetIntegerValueField(ev, kCGScrollWheelEventDeltaAxis2, lineDX)
		globalDarwinExec.cgEventSetIntegerValueField(ev, kCGScrollWheelEventIsCont, 1)
		globalDarwinExec.cgEventSetIntegerValueField(ev, kCGScrollWheelEventPointDelta1, ptDY)
		globalDarwinExec.cgEventSetIntegerValueField(ev, kCGScrollWheelEventPointDelta2, ptDX)
		if err := e.postEvent(ev, false); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionPress:
		if len(act.Keys) != 1 {
			return domain.OutcomeRejected, broker.ExecProgress{}, broker.ErrUnsupportedAction
		}
		kc, ok := darwinKeycodeForCurrentLayout(act.Keys[0])
		if !ok {
			return domain.OutcomeRejected, broker.ExecProgress{}, fmt.Errorf("%w: unknown darwin key %q", broker.ErrUnsupportedAction, act.Keys[0])
		}
		if err := e.postKey(kc, true, 0); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		if !act.Hold {
			if err := e.postKey(kc, false, 0); err != nil {
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionHotkey:
		if len(act.Keys) == 0 {
			return domain.OutcomeRejected, broker.ExecProgress{}, broker.ErrUnsupportedAction
		}
		var flags uint64
		codes := make([]uint16, 0, len(act.Keys))
		for _, k := range act.Keys {
			kc, ok := darwinKeycodeForCurrentLayout(k)
			if !ok {
				return domain.OutcomeRejected, broker.ExecProgress{}, fmt.Errorf("%w: unknown darwin key %q", broker.ErrUnsupportedAction, k)
			}
			flags |= darwinModifierFlag(k)
			codes = append(codes, kc)
		}
		pressedKeys := make([]uint16, 0, len(codes))
		releasePressedReverse := func() {
			for i := len(pressedKeys) - 1; i >= 0; i-- {
				_ = e.postKey(pressedKeys[i], false, flags)
			}
		}
		for _, kc := range codes {
			if err := ctx.Err(); err != nil {
				releasePressedReverse()
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
			if err := e.postKey(kc, true, flags); err != nil {
				releasePressedReverse()
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
			pressedKeys = append(pressedKeys, kc)
		}
		if !act.Hold {
			for i := len(pressedKeys) - 1; i >= 0; i-- {
				if err := e.postKey(pressedKeys[i], false, flags); err != nil {
					for j := i - 1; j >= 0; j-- {
						_ = e.postKey(pressedKeys[j], false, flags)
					}
					return domain.OutcomeUnknown, broker.ExecProgress{}, err
				}
			}
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionText:
		if shouldUseClipboardFastPasteForChunkedTyping(act.Text) {
			if err := ctx.Err(); err != nil {
				return domain.OutcomeNotStarted, broker.ExecProgress{}, err
			}
			handled, pErr := e.tryPasteText(ctx, act.Text)
			if handled {
				if pErr != nil {
					return domain.OutcomeUnknown, broker.ExecProgress{ProgressUnconfirmed: true}, pErr
				}
				return domain.OutcomeSubmitted, broker.ExecProgress{DispatchedRunes: utf8.RuneCountInString(act.Text)}, nil
			}
		}
		// PeriodSubstitutionGuard: break consecutive spaces with non-coalesced pause so macOS
		// double-space auto-period substitution never corrupts injected text or mutates global prefs.
		// Check ctx.Err() before every 16-UTF-16-unit chunk for responsive physical-key takeover.
		dispatched, unconfirmed, err := typeUTF16Chunks(
			ctx,
			act.Text,
			true,
			func(chunk []uint16) (int, error) {
				if sErr := e.postUnicodeChunk(chunk); sErr != nil {
					return 0, sErr
				}
				return len(chunk), nil
			},
			sleepContext,
		)
		if err != nil {
			return domain.OutcomeUnknown, broker.ExecProgress{DispatchedRunes: dispatched, ProgressUnconfirmed: unconfirmed}, err
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{DispatchedRunes: dispatched}, nil

	default:
		return domain.OutcomeRejected, broker.ExecProgress{}, broker.ErrUnsupportedAction
	}
}

func (e *darwinExecutor) postKey(kc uint16, down bool, flags uint64) error {
	ev := globalDarwinExec.cgEventCreateKeyboardEvent(0, kc, down)
	if ev == 0 {
		return formatDarwinInputBlockedErr(globalDarwinExec.permissions(), true)
	}
	defer globalDarwinExec.cfRelease(ev)
	// Unconditionally set modifier flags (even when 0) so CGEventCreateKeyboardEvent(0, ...)
	// never inherits sticky HID modifier flags (e.g. Cmd from a preceding Cmd+V fast-paste).
	globalDarwinExec.cgEventSetFlags(ev, flags)
	return e.postEvent(ev, true)
}

func (e *darwinExecutor) postUnicodeChunk(chunk []uint16) error {
	if len(chunk) == 0 {
		return nil
	}
	evDown := globalDarwinExec.cgEventCreateKeyboardEvent(0, 0, true)
	if evDown == 0 {
		return formatDarwinInputBlockedErr(globalDarwinExec.permissions(), true)
	}
	defer globalDarwinExec.cfRelease(evDown)
	globalDarwinExec.cgEventSetFlags(evDown, 0)
	globalDarwinExec.cgEventKeyboardSetUnicodeStr(evDown, uint64(len(chunk)), (*uint16)(unsafe.Pointer(&chunk[0])))
	if err := e.postEvent(evDown, true); err != nil {
		return err
	}
	evUp := globalDarwinExec.cgEventCreateKeyboardEvent(0, 0, false)
	if evUp == 0 {
		return formatDarwinInputBlockedErr(globalDarwinExec.permissions(), true)
	}
	defer globalDarwinExec.cfRelease(evUp)
	globalDarwinExec.cgEventSetFlags(evUp, 0)
	globalDarwinExec.cgEventKeyboardSetUnicodeStr(evUp, uint64(len(chunk)), (*uint16)(unsafe.Pointer(&chunk[0])))
	return e.postEvent(evUp, true)
}

func (e *darwinExecutor) ReleaseKey(key string) error {
	if err := globalDarwinExec.init(); err != nil {
		return err
	}
	kc, ok := darwinKeycodeForCurrentLayout(key)
	if !ok {
		return fmt.Errorf("%w: unknown darwin key %q", broker.ErrInvalidInputToken, key)
	}
	e.setAutomation(true)
	defer e.setAutomation(false)
	return e.postKey(kc, false, 0)
}

func (e *darwinExecutor) ReleaseButton(button string) error {
	if err := globalDarwinExec.init(); err != nil {
		return err
	}
	btn, _, upType := darwinMouseButton(button)
	e.setAutomation(true)
	defer e.setAutomation(false)
	return e.postMouse(upType, e.currentLocation(), btn, 1)
}

func darwinMouseButton(name string) (btn uint32, downType uint32, upType uint32) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "right":
		return kCGMouseButtonRight, kCGEventRightMouseDn, kCGEventRightMouseUp
	case "middle":
		return kCGMouseButtonCenter, kCGEventOtherMouseDn, kCGEventOtherMouseUp
	default:
		return kCGMouseButtonLeft, kCGEventLeftMouseDown, kCGEventLeftMouseUp
	}
}

func darwinModifierFlag(name string) uint64 {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "shift", "lshift", "rshift", "shiftleft", "shiftright":
		return kCGEventFlagMaskShift
	case "ctrl", "control", "lctrl", "rctrl", "controlleft", "controlright":
		return kCGEventFlagMaskControl
	case "alt", "option", "lalt", "ralt", "altleft", "altright":
		return kCGEventFlagMaskAlternate
	case "cmd", "command", "meta", "super", "lcmd", "rcmd", "metaleft", "metaright":
		return kCGEventFlagMaskCommand
	case "capslock":
		return kCGEventFlagMaskAlphaShift
	default:
		return 0
	}
}
