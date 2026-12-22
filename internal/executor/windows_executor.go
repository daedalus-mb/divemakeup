//go:build windows

package executor

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"structs"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/web-casa/divemakeup/internal/broker"
	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	inputMouse    uint32 = 0
	inputKeyboard uint32 = 1

	mouseEventfMove        uint32 = 0x0001
	mouseEventfLeftDown    uint32 = 0x0002
	mouseEventfLeftUp      uint32 = 0x0004
	mouseEventfRightDown   uint32 = 0x0008
	mouseEventfRightUp     uint32 = 0x0010
	mouseEventfMiddleDown  uint32 = 0x0020
	mouseEventfMiddleUp    uint32 = 0x0040
	mouseEventfWheel       uint32 = 0x0800
	mouseEventfHWheel      uint32 = 0x1000
	mouseEventfVirtualDesk uint32 = 0x4000
	mouseEventfAbsolute    uint32 = 0x8000

	keyEventfExtendedKey uint32 = 0x0001
	keyEventfKeyUp       uint32 = 0x0002
	keyEventfUnicode     uint32 = 0x0004

	smXVirtualScreen  uintptr = 76
	smYVirtualScreen  uintptr = 77
	smCXVirtualScreen uintptr = 78
	smCYVirtualScreen uintptr = 79

	swShowNormal uintptr = 1
	swRestore    uintptr = 9

	monitorDefaultToNearest uintptr = 2

	winCrossMonitorPollInterval = 10 * time.Millisecond
	winCrossMonitorWaitTimeout  = 120 * time.Millisecond
	winCrossMonitorPumpSettle   = 25 * time.Millisecond

	wheelDelta int32 = 120

	cfBitmap      uint32  = 2
	cfDIB         uint32  = 8
	cfUnicodeText uint32  = 13
	cfHDrop       uint32  = 15
	gmemMoveable  uintptr = 0x0002

	winClipboardOpenRetries    = 3
	winClipboardRetryDelay     = 10 * time.Millisecond
	winPasteSettleDelay        = 70 * time.Millisecond
	winPasteCancelRestoreDelay = 40 * time.Millisecond
	maxWinClipboardUTF16       = 1 << 20 // 2 MiB upper bound on snapshotted UTF-16 clipboard text
)

var (
	modUser32                      = windows.NewLazySystemDLL("user32.dll")
	modKernel32                    = windows.NewLazySystemDLL("kernel32.dll")
	modShell32                     = windows.NewLazySystemDLL("shell32.dll")
	procSendInput                  = modUser32.NewProc("SendInput")
	procGetSystemMetrics           = modUser32.NewProc("GetSystemMetrics")
	procGetCursorPos               = modUser32.NewProc("GetCursorPos")
	procSetProcessDpiAwarenessCtx  = modUser32.NewProc("SetProcessDpiAwarenessContext")
	procIsWindow                   = modUser32.NewProc("IsWindow")
	procGetWindowThreadProcessId   = modUser32.NewProc("GetWindowThreadProcessId")
	procGetTickCount               = modKernel32.NewProc("GetTickCount")
	procSetForegroundWindow        = modUser32.NewProc("SetForegroundWindow")
	procGetForegroundWindow        = modUser32.NewProc("GetForegroundWindow")
	procBringWindowToTop           = modUser32.NewProc("BringWindowToTop")
	procIsIconic                   = modUser32.NewProc("IsIconic")
	procShowWindow                 = modUser32.NewProc("ShowWindow")
	procMonitorFromPoint           = modUser32.NewProc("MonitorFromPoint")
	procMonitorFromWindow          = modUser32.NewProc("MonitorFromWindow")
	procWindowFromPoint            = modUser32.NewProc("WindowFromPoint")
	procOpenClipboard              = modUser32.NewProc("OpenClipboard")
	procCloseClipboard             = modUser32.NewProc("CloseClipboard")
	procEmptyClipboard             = modUser32.NewProc("EmptyClipboard")
	procGetClipboardData           = modUser32.NewProc("GetClipboardData")
	procSetClipboardData           = modUser32.NewProc("SetClipboardData")
	procIsClipboardFormatAvailable = modUser32.NewProc("IsClipboardFormatAvailable")
	procEnumClipboardFormats       = modUser32.NewProc("EnumClipboardFormats")
	procCountClipboardFormats      = modUser32.NewProc("CountClipboardFormats")
	procGetClipboardSequenceNumber = modUser32.NewProc("GetClipboardSequenceNumber")
	procGlobalAlloc                = modKernel32.NewProc("GlobalAlloc")
	procGlobalLock                 = modKernel32.NewProc("GlobalLock")
	procGlobalUnlock               = modKernel32.NewProc("GlobalUnlock")
	procGlobalFree                 = modKernel32.NewProc("GlobalFree")
	procGlobalSize                 = modKernel32.NewProc("GlobalSize")
	procShellExecuteW              = modShell32.NewProc("ShellExecuteW")
	winDpiInitOnce                 sync.Once
)

// winMouseInput matches Win32 MOUSEINPUT on 64-bit Windows (windows/amd64 & windows/arm64).
type winMouseInput struct {
	_         structs.HostLayout
	DX        int32
	DY        int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	_pad      uint32
	ExtraInfo uintptr
}

// winKeybdInput matches Win32 KEYBDINPUT on 64-bit Windows (padded to match union size 32 bytes).
type winKeybdInput struct {
	_         structs.HostLayout
	VK        uint16
	Scan      uint16
	Flags     uint32
	Time      uint32
	_pad0     uint32
	ExtraInfo uintptr
	_pad1     uintptr
}

// winInput matches the exact 40-byte 64-bit Win32 INPUT structure (type uint32 + 4B pad + 32B union).
type winInput struct {
	_     structs.HostLayout
	Type  uint32
	_pad  uint32
	Union [32]byte
}

type winPoint struct {
	_ structs.HostLayout
	X int32
	Y int32
}

// Compile-time 64-bit Windows SendInput ABI layout guards.
var (
	_ [40 - unsafe.Sizeof(winInput{})]byte
	_ [unsafe.Sizeof(winInput{}) - 40]byte
	_ [8 - unsafe.Offsetof(winInput{}.Union)]byte
	_ [unsafe.Offsetof(winInput{}.Union) - 8]byte
	_ [32 - unsafe.Sizeof(winMouseInput{})]byte
	_ [32 - unsafe.Sizeof(winKeybdInput{})]byte
)

func initWindowsDPIAwareness() {
	winDpiInitOnce.Do(func() {
		// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (DPI_AWARENESS_CONTEXT)-4
		const dpiAwarenessContextPerMonitorAwareV2 = ^uintptr(3)
		if procSetProcessDpiAwarenessCtx.Find() == nil {
			_, _, _ = procSetProcessDpiAwarenessCtx.Call(dpiAwarenessContextPerMonitorAwareV2)
		}
	})
}

type windowsExecutor struct {
	opts Options
}

func newNativeExecutor(opts Options) broker.Executor {
	initWindowsDPIAwareness()
	return &windowsExecutor{opts: opts}
}

func (e *windowsExecutor) setAutomation(active bool) {
	if e.opts.OnAutomationState != nil {
		e.opts.OnAutomationState(active)
	}
}

func (e *windowsExecutor) currentLocation() domain.Point {
	var pt winPoint
	r, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if r == 0 {
		return domain.Point{}
	}
	return domain.Point{X: float64(pt.X), Y: float64(pt.Y)}
}

func (e *windowsExecutor) virtualDesktopBounds() (vx, vy, vw, vh int) {
	x, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	y, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	w, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
	h, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
	return int(int32(x)), int(int32(y)), int(int32(w)), int(int32(h))
}

func (e *windowsExecutor) sendInputsCount(inputs []winInput) (int, error) {
	if len(inputs) == 0 {
		return 0, nil
	}
	sent, _, callErr := procSendInput.Call(
		uintptr(len(inputs)),
		uintptr(unsafe.Pointer(&inputs[0])),
		unsafe.Sizeof(winInput{}),
	)
	n := int(sent)
	if n != len(inputs) {
		return n, fmt.Errorf("%w: SendInput delivered %d/%d events (%v)", ErrInputBlockedUIPI, n, len(inputs), callErr)
	}
	return n, nil
}

func (e *windowsExecutor) sendInputs(inputs []winInput) error {
	_, err := e.sendInputsCount(inputs)
	return err
}

func makeMouseInput(dx, dy int32, mouseData, flags uint32, extra uintptr) winInput {
	return makeMouseInputTimed(dx, dy, mouseData, flags, 0, extra)
}

func makeMouseInputTimed(dx, dy int32, mouseData, flags, timeMS uint32, extra uintptr) winInput {
	in := winInput{Type: inputMouse}
	mi := (*winMouseInput)(unsafe.Pointer(&in.Union[0]))
	mi.DX = dx
	mi.DY = dy
	mi.MouseData = mouseData
	mi.Flags = flags
	mi.Time = timeMS
	mi.ExtraInfo = extra
	return in
}

func winDoubleClickTimestamps(baseTick uint32) [4]uint32 {
	// Keep explicit monotonic spacing well within Windows' default 500 ms GetDoubleClickTime()
	// so low-level mouse hooks (CRD/mouse drivers/DLP) cannot degrade double-clicks into two single clicks.
	return [4]uint32{
		baseTick,
		baseTick + 10,
		baseTick + 60,
		baseTick + 70,
	}
}

func currentWinTickCount() uint32 {
	t, _, _ := procGetTickCount.Call()
	return uint32(t)
}

func makeKeyInput(vk, scan uint16, flags uint32, extra uintptr) winInput {
	in := winInput{Type: inputKeyboard}
	ki := (*winKeybdInput)(unsafe.Pointer(&in.Union[0]))
	ki.VK = vk
	ki.Scan = scan
	ki.Flags = flags
	ki.ExtraInfo = extra
	return in
}

func (e *windowsExecutor) moveTo(ctx context.Context, to domain.Point, preset domain.SpeedPreset) error {
	vx, vy, vw, vh := e.virtualDesktopBounds()
	from := e.currentLocation()
	pts, stepDelay := InterpolatePath(from, to, preset)
	if e.opts.StepIntervalOverride > 0 {
		stepDelay = e.opts.StepIntervalOverride
	}
	for i, pt := range pts {
		if err := ctx.Err(); err != nil {
			return err
		}
		nx, ny, err := NormalizeVirtualDesktopCoords(pt, vx, vy, vw, vh)
		if err != nil {
			return err
		}
		in := makeMouseInput(nx, ny, 0, mouseEventfMove|mouseEventfAbsolute|mouseEventfVirtualDesk, uintptr(e.opts.SourceTag))
		if err := e.sendInputs([]winInput{in}); err != nil {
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

func packWinPoint(x, y int32) uintptr {
	return uintptr(uint32(x)) | (uintptr(uint32(y)) << 32)
}

func (e *windowsExecutor) waitForCrossMonitorFocus(ctx context.Context, prevFG uintptr, packedPt uintptr) {
	deadline := time.Now().Add(winCrossMonitorWaitTimeout)
	for {
		curFG, _, _ := procGetForegroundWindow.Call()
		if curFG != 0 && curFG != prevFG {
			_ = sleepContext(ctx, winCrossMonitorPumpSettle)
			return
		}
		if curFG != 0 && procWindowFromPoint.Find() == nil {
			wndAtPt, _, _ := procWindowFromPoint.Call(packedPt)
			if wndAtPt != 0 {
				fgTID, _, _ := procGetWindowThreadProcessId.Call(curFG, 0)
				ptTID, _, _ := procGetWindowThreadProcessId.Call(wndAtPt, 0)
				if fgTID != 0 && fgTID == ptTID {
					_ = sleepContext(ctx, winCrossMonitorPumpSettle)
					return
				}
			}
		}
		if time.Now().After(deadline) {
			return
		}
		if err := sleepContext(ctx, winCrossMonitorPollInterval); err != nil {
			return
		}
	}
}

func shellExecuteOpen(target string) error {
	verbPtr, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	targetPtr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	ret, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(targetPtr)),
		0,
		0,
		swShowNormal,
	)
	if ret <= 32 {
		return fmt.Errorf("ShellExecuteW failed (code=%d: %v)", ret, callErr)
	}
	return nil
}

var windowsTrustedBrowserRelPaths = map[string][]string{
	"chrome.exe":         {`Google\Chrome\Application\chrome.exe`},
	"msedge.exe":         {`Microsoft\Edge\Application\msedge.exe`},
	"firefox.exe":        {`Mozilla Firefox\firefox.exe`},
	"brave.exe":          {`BraveSoftware\Brave-Browser\Application\brave.exe`},
	"chromium.exe":       {`Chromium\Application\chrome.exe`, `Chromium\Application\chromium.exe`},
	"vivaldi.exe":        {`Vivaldi\Application\vivaldi.exe`},
	"opera.exe":          {`Opera\opera.exe`, `Opera\launcher.exe`},
	"librewolf.exe":      {`LibreWolf\librewolf.exe`},
	"waterfox.exe":       {`Waterfox\waterfox.exe`},
	"floorp.exe":         {`Ablaze Floorp\floorp.exe`},
	"zen.exe":            {`Zen Browser\zen.exe`},
	"mullvadbrowser.exe": {`Mullvad Browser\mullvadbrowser.exe`},
}

func trustedWindowsInstallRoots() []string {
	var roots []string
	addRoot := func(raw string) {
		r := strings.TrimSpace(raw)
		if r == "" {
			return
		}
		r = filepath.Clean(r)
		if !filepath.IsAbs(r) {
			return
		}
		for _, existing := range roots {
			if strings.EqualFold(existing, r) {
				return
			}
		}
		roots = append(roots, r)
	}
	addRoot(os.Getenv("ProgramFiles"))
	addRoot(os.Getenv("ProgramFiles(x86)"))
	if drive := strings.TrimSpace(os.Getenv("SystemDrive")); drive != "" {
		addRoot(drive + `\Program Files`)
		addRoot(drive + `\Program Files (x86)`)
	}
	return roots
}

func isPathUnderWindowsRoot(p, root string) bool {
	cp := strings.ToLower(filepath.Clean(p))
	cr := strings.ToLower(filepath.Clean(root))
	if !strings.HasSuffix(cr, `\`) {
		cr += `\`
	}
	return strings.HasPrefix(cp, cr)
}

func isTrustedWindowsRegularExe(p string, roots []string, expectedBase string) bool {
	cleaned := filepath.Clean(strings.Trim(strings.TrimSpace(p), `"`))
	if cleaned == "" || !filepath.IsAbs(cleaned) {
		return false
	}
	if !strings.HasSuffix(strings.ToLower(cleaned), ".exe") {
		return false
	}
	if expectedBase != "" && !strings.EqualFold(filepath.Base(cleaned), expectedBase) {
		return false
	}
	matchedRoot := ""
	for _, root := range roots {
		if isPathUnderWindowsRoot(cleaned, root) {
			matchedRoot = root
			break
		}
	}
	if matchedRoot == "" {
		return false
	}
	// Verify file exists, is not a directory, and neither the exe nor any parent below root is a reparse point (symlink/junction).
	cur := cleaned
	for {
		p16, err := syscall.UTF16PtrFromString(cur)
		if err != nil {
			return false
		}
		attrs, err := syscall.GetFileAttributes(p16)
		if err != nil || attrs == syscall.INVALID_FILE_ATTRIBUTES {
			return false
		}
		if cur == cleaned && attrs&syscall.FILE_ATTRIBUTE_DIRECTORY != 0 {
			return false
		}
		if attrs&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return false
		}
		parent := filepath.Dir(cur)
		if parent == cur || strings.EqualFold(filepath.Clean(parent), filepath.Clean(matchedRoot)) || !isPathUnderWindowsRoot(parent, matchedRoot) {
			break
		}
		cur = parent
	}
	return true
}

// resolveTrustedWindowsBrowserPath resolves an allowlisted browser executable strictly from
// HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths or fixed canonical Program Files paths.
// It NEVER reads HKCU registry overrides, NEVER calls exec.LookPath (PATH hijacking), and rejects
// symlinks/junctions via FILE_ATTRIBUTE_REPARSE_POINT.
func resolveTrustedWindowsBrowserPath(cleanBrowser string) (string, error) {
	roots := trustedWindowsInstallRoots()
	if len(roots) == 0 {
		return "", fmt.Errorf("windows open_url: no trusted Program Files roots available")
	}
	const appPathsPrefix = `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, appPathsPrefix+cleanBrowser, registry.QUERY_VALUE); err == nil {
		val, _, valErr := k.GetStringValue("")
		_ = k.Close()
		if valErr == nil {
			cand := strings.Trim(strings.TrimSpace(val), `"`)
			if isTrustedWindowsRegularExe(cand, roots, cleanBrowser) {
				return filepath.Clean(cand), nil
			}
		}
	}
	relPaths := windowsTrustedBrowserRelPaths[strings.ToLower(cleanBrowser)]
	for _, root := range roots {
		for _, rel := range relPaths {
			cand := filepath.Join(root, rel)
			if isTrustedWindowsRegularExe(cand, roots, filepath.Base(rel)) {
				return filepath.Clean(cand), nil
			}
		}
	}
	return "", fmt.Errorf("windows open_url: trusted executable for browser %q not found", cleanBrowser)
}

func resolveWindowsAppPath(cleanApp string) (string, error) {
	candidates := []string{cleanApp}
	if !strings.HasSuffix(strings.ToLower(cleanApp), ".exe") {
		candidates = append(candidates, cleanApp+".exe")
	}
	roots := []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE}
	const appPathsPrefix = `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`
	for _, root := range roots {
		for _, cand := range candidates {
			k, err := registry.OpenKey(root, appPathsPrefix+cand, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			val, _, valErr := k.GetStringValue("")
			_ = k.Close()
			if valErr != nil {
				continue
			}
			p := strings.Trim(strings.TrimSpace(val), `"`)
			if p == "" || !strings.HasSuffix(strings.ToLower(p), ".exe") {
				continue
			}
			if info, statErr := os.Stat(p); statErr == nil && !info.IsDir() {
				return p, nil
			}
		}
	}
	for _, cand := range candidates {
		resolved, err := exec.LookPath(cand)
		if err != nil || errors.Is(err, exec.ErrDot) {
			continue
		}
		ext := strings.ToLower(filepath.Ext(resolved))
		if ext == ".exe" || ext == ".com" {
			return resolved, nil
		}
	}
	return "", fmt.Errorf("windows open_app: application %q not found in App Paths or PATH", cleanApp)
}

func (e *windowsExecutor) Execute(ctx context.Context, act domain.Action) (domain.Outcome, error) {
	out, _, err := e.ExecuteWithProgress(ctx, act)
	return out, err
}

func (e *windowsExecutor) ExecuteWithProgress(ctx context.Context, act domain.Action) (domain.Outcome, broker.ExecProgress, error) {
	if err := ctx.Err(); err != nil {
		return domain.OutcomeNotStarted, broker.ExecProgress{}, err
	}
	initWindowsDPIAwareness()
	if err := checkWindowsProtectedBandOrDesktop(); err != nil {
		return domain.OutcomeFailed, broker.ExecProgress{}, err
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
	extra := uintptr(e.opts.SourceTag)

	switch act.Kind {
	case domain.ActionOpenURL:
		cleanURL, err := domain.ValidateOpenURLTarget(act.Text)
		if err != nil {
			return domain.OutcomeRejected, broker.ExecProgress{}, err
		}
		lower := strings.ToLower(cleanURL)
		if strings.HasPrefix(cleanURL, "-") || (!strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://")) || strings.ContainsAny(cleanURL, "\"\\ \t\r\n") {
			return domain.OutcomeRejected, broker.ExecProgress{}, fmt.Errorf("%w: only http/https URLs permitted", domain.ErrInvalidOpenURL)
		}
		if strings.TrimSpace(act.App) == "" {
			if err := shellExecuteOpen(cleanURL); err != nil {
				return domain.OutcomeFailed, broker.ExecProgress{}, fmt.Errorf("windows open_url: %w", err)
			}
			return domain.OutcomeSubmitted, broker.ExecProgress{}, nil
		}
		cleanBrowser, err := domain.ValidateOpenURLBrowserTarget(act.App, "windows")
		if err != nil {
			return domain.OutcomeRejected, broker.ExecProgress{}, err
		}
		exePath, err := resolveTrustedWindowsBrowserPath(cleanBrowser)
		if err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		cmd := exec.Command(exePath, cleanURL)
		if err := cmd.Start(); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, fmt.Errorf("windows open_url: %w", err)
		}
		go func() { _ = cmd.Wait() }()
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionOpenApp:
		cleanApp, _, err := domain.ValidateOpenAppTarget(act.Text)
		if err != nil {
			return domain.OutcomeRejected, broker.ExecProgress{}, err
		}
		resolved, err := resolveWindowsAppPath(cleanApp)
		if err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		if err := shellExecuteOpen(resolved); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, fmt.Errorf("windows open_app: %w", err)
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionMove:
		if err := e.moveTo(ctx, act.TargetPoint, act.Speed); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick:
		prevFG, _, _ := procGetForegroundWindow.Call()
		packedPt := packWinPoint(int32(math.Round(act.TargetPoint.X)), int32(math.Round(act.TargetPoint.Y)))
		var prevMon, targetMon uintptr
		if prevFG != 0 && procMonitorFromWindow.Find() == nil {
			prevMon, _, _ = procMonitorFromWindow.Call(prevFG, monitorDefaultToNearest)
		}
		if procMonitorFromPoint.Find() == nil {
			targetMon, _, _ = procMonitorFromPoint.Call(packedPt, monitorDefaultToNearest)
		}

		if err := e.moveTo(ctx, act.TargetPoint, act.Speed); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		downFlag, upFlag := winMouseFlags(act.MouseButton)
		if act.Kind == domain.ActionRightClick {
			downFlag, upFlag = mouseEventfRightDown, mouseEventfRightUp
		}
		clicks := 1
		var clickTimes [4]uint32
		useExplicitTimes := false
		if act.Kind == domain.ActionDoubleClick {
			clicks = 2
			clickTimes = winDoubleClickTimestamps(currentWinTickCount())
			useExplicitTimes = true
		}
		for i := 0; i < clicks; i++ {
			if err := ctx.Err(); err != nil {
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
			var downTime, upTime uint32
			if useExplicitTimes {
				downTime = clickTimes[i*2]
				upTime = clickTimes[i*2+1]
			}
			if err := e.sendInputs([]winInput{makeMouseInputTimed(0, 0, 0, downFlag, downTime, extra)}); err != nil {
				return domain.OutcomeFailed, broker.ExecProgress{}, err
			}
			if act.Hold && i == clicks-1 {
				return domain.OutcomeSubmitted, broker.ExecProgress{}, nil
			}
			if err := e.sendInputs([]winInput{makeMouseInputTimed(0, 0, 0, upFlag, upTime, extra)}); err != nil {
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
		}
		// Wait for cross-monitor focus handoff while automation guard stays active so immediate
		// follow-up text/hotkeys never hit the old monitor or trigger false takeover pauses.
		if targetMon != 0 && prevMon != 0 && targetMon != prevMon {
			e.waitForCrossMonitorFocus(ctx, prevFG, packedPt)
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionDrag:
		if err := e.moveTo(ctx, act.TargetPoint, act.Speed); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		if err := e.sendInputs([]winInput{makeMouseInput(0, 0, 0, mouseEventfLeftDown, extra)}); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		if err := e.moveTo(ctx, act.EndPoint, act.Speed); err != nil {
			_ = e.sendInputs([]winInput{makeMouseInput(0, 0, 0, mouseEventfLeftUp, extra)})
			return domain.OutcomeUnknown, broker.ExecProgress{}, err
		}
		if !act.Hold {
			if err := e.sendInputs([]winInput{makeMouseInput(0, 0, 0, mouseEventfLeftUp, extra)}); err != nil {
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionScroll:
		// Move pointer onto verified target point before scrolling so wheel events cannot spill onto background windows (Pi P1-2).
		if act.TargetPoint.X != 0 || act.TargetPoint.Y != 0 {
			if err := e.moveTo(ctx, act.TargetPoint, act.Speed); err != nil {
				return domain.OutcomeFailed, broker.ExecProgress{}, err
			}
		}
		var batch []winInput
		if dy := int32(math.Round(act.DeltaY)); dy != 0 {
			batch = append(batch, makeMouseInput(0, 0, uint32(dy*wheelDelta), mouseEventfWheel, extra))
		}
		if dx := int32(math.Round(act.DeltaX)); dx != 0 {
			batch = append(batch, makeMouseInput(0, 0, uint32(dx*wheelDelta), mouseEventfHWheel, extra))
		}
		if err := e.sendInputs(batch); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionPress:
		if len(act.Keys) != 1 {
			return domain.OutcomeRejected, broker.ExecProgress{}, broker.ErrUnsupportedAction
		}
		vk, ext, ok := winVirtualKey(act.Keys[0])
		if !ok {
			return domain.OutcomeRejected, broker.ExecProgress{}, fmt.Errorf("%w: unknown windows key %q", broker.ErrUnsupportedAction, act.Keys[0])
		}
		var flags uint32
		if ext {
			flags |= keyEventfExtendedKey
		}
		if sent, err := e.sendInputsCount([]winInput{makeKeyInput(vk, 0, flags, extra)}); err != nil {
			if sent > 0 {
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		if !act.Hold {
			if err := e.sendInputs([]winInput{makeKeyInput(vk, 0, flags|keyEventfKeyUp, extra)}); err != nil {
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionHotkey:
		if len(act.Keys) == 0 {
			return domain.OutcomeRejected, broker.ExecProgress{}, broker.ErrUnsupportedAction
		}
		type vkEntry struct {
			vk  uint16
			ext bool
		}
		entries := make([]vkEntry, 0, len(act.Keys))
		for _, k := range act.Keys {
			vk, ext, ok := winVirtualKey(k)
			if !ok {
				return domain.OutcomeRejected, broker.ExecProgress{}, fmt.Errorf("%w: unknown windows key %q", broker.ErrUnsupportedAction, k)
			}
			entries = append(entries, vkEntry{vk: vk, ext: ext})
		}
		batch := make([]winInput, 0, len(entries)*2)
		for _, en := range entries {
			var f uint32
			if en.ext {
				f |= keyEventfExtendedKey
			}
			batch = append(batch, makeKeyInput(en.vk, 0, f, extra))
		}
		if !act.Hold {
			for i := len(entries) - 1; i >= 0; i-- {
				f := keyEventfKeyUp
				if entries[i].ext {
					f |= keyEventfExtendedKey
				}
				batch = append(batch, makeKeyInput(entries[i].vk, 0, f, extra))
			}
		}
		if sent, err := e.sendInputsCount(batch); err != nil {
			if sent > 0 {
				// Partial SendInput delivery: release pressed keys best-effort and report OutcomeUnknown.
				limit := min(sent, len(entries))
				if !act.Hold && sent >= len(entries) {
					limit = len(entries)
				}
				rel := make([]winInput, 0, limit)
				for i := limit - 1; i >= 0; i-- {
					f := keyEventfKeyUp
					if entries[i].ext {
						f |= keyEventfExtendedKey
					}
					rel = append(rel, makeKeyInput(entries[i].vk, 0, f, extra))
				}
				_ = e.sendInputs(rel)
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionText:
		if shouldUseClipboardFastPasteForChunkedTyping(act.Text) {
			if err := ctx.Err(); err != nil {
				return domain.OutcomeNotStarted, broker.ExecProgress{}, err
			}
			handled, pErr := e.tryPasteText(ctx, act.Text, extra)
			if handled {
				if pErr != nil {
					return domain.OutcomeUnknown, broker.ExecProgress{ProgressUnconfirmed: true}, pErr
				}
				return domain.OutcomeSubmitted, broker.ExecProgress{DispatchedRunes: utf8.RuneCountInString(act.Text)}, nil
			}
		}
		dispatched, unconfirmed, err := typeUTF16Chunks(
			ctx,
			act.Text,
			false,
			func(chunk []uint16) (int, error) {
				if bandErr := checkWindowsProtectedBandOrDesktop(); bandErr != nil {
					return 0, bandErr
				}
				batch := make([]winInput, 0, len(chunk)*2)
				for _, code := range chunk {
					batch = append(batch,
						makeKeyInput(0, code, keyEventfUnicode, extra),
						makeKeyInput(0, code, keyEventfUnicode|keyEventfKeyUp, extra),
					)
				}
				sent, sErr := e.sendInputsCount(batch)
				if sErr != nil {
					if sent > 0 && sent%2 == 1 {
						code := chunk[(sent-1)/2]
						_ = e.sendInputs([]winInput{makeKeyInput(0, code, keyEventfUnicode|keyEventfKeyUp, extra)})
					}
					if sent <= 0 {
						return 0, sErr
					}
					return (sent + 1) / 2, sErr
				}
				return len(chunk), nil
			},
			sleepContext,
		)
		if err != nil {
			if dispatched == 0 && errors.Is(err, context.Canceled) {
				return domain.OutcomeUnknown, broker.ExecProgress{DispatchedRunes: 0, ProgressUnconfirmed: true}, err
			}
			if dispatched == 0 && errors.Is(err, ErrWindowsProtectedBandOrDesktop) {
				return domain.OutcomeFailed, broker.ExecProgress{DispatchedRunes: 0, ProgressUnconfirmed: false}, err
			}
			return domain.OutcomeUnknown, broker.ExecProgress{DispatchedRunes: dispatched, ProgressUnconfirmed: unconfirmed}, err
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{DispatchedRunes: dispatched}, nil

	case domain.ActionFocusWindow:
		if err := e.focusWindow(ctx, act.TargetWindowID, act.TargetPID); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	default:
		return domain.OutcomeRejected, broker.ExecProgress{}, broker.ErrUnsupportedAction
	}
}

func parseWindowsHWND(raw string) (uintptr, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("windows focus: empty target window id")
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "hwnd:") {
		s = strings.TrimSpace(s[5:])
	}
	v, err := strconv.ParseUint(s, 0, 64)
	if err != nil || v == 0 {
		return 0, fmt.Errorf("windows focus: invalid hwnd %q", raw)
	}
	return uintptr(v), nil
}

// focusWindow verifies live HWND + authoritative TargetPID ownership before activating and
// requires post-focus GetForegroundWindow() + PID confirmation fail-closed (v0.5.1 Batch 3.2).
// Never uses ASFW_ANY or AttachThreadInput; falls back only to non-blocking BringWindowToTop
// with HWND/PID re-validation and read-only TokenElevation UIPI diagnostics on failure.
func (e *windowsExecutor) focusWindow(ctx context.Context, windowID string, targetPID int) error {
	if targetPID <= 0 {
		return fmt.Errorf("windows focus: missing broker-authoritative target_pid")
	}
	hwnd, err := parseWindowsHWND(windowID)
	if err != nil {
		return err
	}
	verifyTarget := func() error {
		if r, _, _ := procIsWindow.Call(hwnd); r == 0 {
			return fmt.Errorf("windows focus: target hwnd is no longer a valid window")
		}
		var actualPID uint32
		_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&actualPID)))
		if actualPID == 0 || actualPID != uint32(targetPID) {
			return fmt.Errorf("windows focus: hwnd pid mismatch (want=%d got=%d)", targetPID, actualPID)
		}
		return nil
	}
	isTargetForeground := func() bool {
		fg, _, _ := procGetForegroundWindow.Call()
		if fg != hwnd {
			return false
		}
		var fgPID uint32
		_, _, _ = procGetWindowThreadProcessId.Call(fg, uintptr(unsafe.Pointer(&fgPID)))
		return fgPID == uint32(targetPID)
	}

	if err := verifyTarget(); err != nil {
		return err
	}
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swRestore)
	}
	_, _, _ = procSetForegroundWindow.Call(hwnd)

	bringTopAttempted := false
	deadline := time.Now().Add(120 * time.Millisecond)
	for {
		if isTargetForeground() {
			return nil
		}
		if !bringTopAttempted {
			bringTopAttempted = true
			if err := verifyTarget(); err != nil {
				return err
			}
			_, _, _ = procBringWindowToTop.Call(hwnd)
			if isTargetForeground() {
				return nil
			}
		}
		if time.Now().After(deadline) {
			break
		}
		if err := sleepContext(ctx, 10*time.Millisecond); err != nil {
			return err
		}
	}
	if err := verifyTarget(); err != nil {
		return err
	}
	diag := diagnoseWindowsElevation(uint32(targetPID))
	return ClassifyFocusFailure(targetPID, diag)
}

func (e *windowsExecutor) ReleaseKey(key string) error {
	vk, ext, ok := winVirtualKey(key)
	if !ok {
		return fmt.Errorf("%w: unknown windows key %q", broker.ErrInvalidInputToken, key)
	}
	e.setAutomation(true)
	defer e.setAutomation(false)
	flags := keyEventfKeyUp
	if ext {
		flags |= keyEventfExtendedKey
	}
	return e.sendInputs([]winInput{makeKeyInput(vk, 0, flags, uintptr(e.opts.SourceTag))})
}

func (e *windowsExecutor) ReleaseButton(button string) error {
	_, upFlag := winMouseFlags(button)
	e.setAutomation(true)
	defer e.setAutomation(false)
	return e.sendInputs([]winInput{makeMouseInput(0, 0, 0, upFlag, uintptr(e.opts.SourceTag))})
}

func winMouseFlags(name string) (down, up uint32) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "right":
		return mouseEventfRightDown, mouseEventfRightUp
	case "middle":
		return mouseEventfMiddleDown, mouseEventfMiddleUp
	default:
		return mouseEventfLeftDown, mouseEventfLeftUp
	}
}

var winKeyMap = map[string]struct {
	vk  uint16
	ext bool
}{
	"backspace": {0x08, false}, "tab": {0x09, false}, "enter": {0x0D, false}, "return": {0x0D, false},
	"shift": {0x10, false}, "lshift": {0xA0, false}, "rshift": {0xA1, true}, "shiftleft": {0xA0, false}, "shiftright": {0xA1, true},
	"ctrl": {0x11, false}, "control": {0x11, false}, "lctrl": {0xA2, false}, "rctrl": {0xA3, true}, "controlleft": {0xA2, false}, "controlright": {0xA3, true},
	"alt": {0x12, false}, "option": {0x12, false}, "lalt": {0xA4, false}, "ralt": {0xA5, true}, "altleft": {0xA4, false}, "altright": {0xA5, true},
	"capslock": {0x14, false}, "escape": {0x1B, false}, "esc": {0x1B, false}, "space": {0x20, false},
	"pageup": {0x21, true}, "pagedown": {0x22, true}, "end": {0x23, true}, "home": {0x24, true},
	"left": {0x25, true}, "up": {0x26, true}, "right": {0x27, true}, "down": {0x28, true},
	"delete": {0x2E, true}, "del": {0x2E, true},
	"cmd": {0x5B, true}, "command": {0x5B, true}, "meta": {0x5B, true}, "super": {0x5B, true}, "win": {0x5B, true},
	"lcmd": {0x5B, true}, "rcmd": {0x5C, true}, "metaleft": {0x5B, true}, "metaright": {0x5C, true},
	"f1": {0x70, false}, "f2": {0x71, false}, "f3": {0x72, false}, "f4": {0x73, false},
	"f5": {0x74, false}, "f6": {0x75, false}, "f7": {0x76, false}, "f8": {0x77, false},
	"f9": {0x78, false}, "f10": {0x79, false}, "f11": {0x7A, false}, "f12": {0x7B, false},
}

func winVirtualKey(token string) (uint16, bool, bool) {
	t := strings.ToLower(strings.TrimSpace(token))
	if entry, ok := winKeyMap[t]; ok {
		return entry.vk, entry.ext, true
	}
	if len(t) == 1 {
		ch := t[0]
		if ch >= 'a' && ch <= 'z' {
			return uint16('A' + (ch - 'a')), false, true
		}
		if ch >= '0' && ch <= '9' {
			return uint16(ch), false, true
		}
	}
	return 0, false, false
}

func openWinClipboard(ctx context.Context) bool {
	for i := 0; i < winClipboardOpenRetries; i++ {
		if r, _, _ := procOpenClipboard.Call(0); r != 0 {
			return true
		}
		if i < winClipboardOpenRetries-1 {
			if err := sleepContext(ctx, winClipboardRetryDelay); err != nil {
				return false
			}
		}
	}
	return false
}

func readWinClipboardTextLocked() (text string, ok bool) {
	hData, _, _ := procGetClipboardData.Call(uintptr(cfUnicodeText))
	if hData == 0 {
		return "", false
	}
	sizeBytes, _, _ := procGlobalSize.Call(hData)
	if sizeBytes == 0 || sizeBytes > maxWinClipboardUTF16*2 {
		return "", false
	}
	maxUnits := int(sizeBytes / 2)
	if maxUnits <= 0 {
		return "", false
	}
	ptr, _, _ := procGlobalLock.Call(hData)
	if ptr == 0 {
		return "", false
	}
	defer procGlobalUnlock.Call(hData)

	units := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), maxUnits)
	n := -1
	for i, u := range units {
		if u == 0 {
			n = i
			break
		}
	}
	if n < 0 {
		return "", false
	}
	return string(utf16.Decode(units[:n])), true
}

func writeWinClipboardTextLocked(text string) bool {
	u16 := utf16.Encode([]rune(text))
	u16 = append(u16, 0)
	byteLen := uintptr(len(u16) * 2)
	hMem, _, _ := procGlobalAlloc.Call(gmemMoveable, byteLen)
	if hMem == 0 {
		return false
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return false
	}
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), len(u16))
	copy(dst, u16)
	_, _, _ = procGlobalUnlock.Call(hMem)

	if r, _, _ := procEmptyClipboard.Call(); r == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return false
	}
	if r, _, _ := procSetClipboardData.Call(uintptr(cfUnicodeText), hMem); r == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return false
	}
	// OS owns hMem after SetClipboardData succeeds.
	return true
}

func restoreWinClipboardIfUnchanged(ctx context.Context, ourSeq uint32, hadPrior bool, priorText string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !openWinClipboard(ctx) {
		return
	}
	defer procCloseClipboard.Call()
	curSeq, _, _ := procGetClipboardSequenceNumber.Call()
	if uint32(curSeq) != ourSeq {
		return
	}
	if hadPrior {
		_ = writeWinClipboardTextLocked(priorText)
	} else {
		_, _, _ = procEmptyClipboard.Call()
	}
}

// tryPasteText temporarily puts plain Unicode text on the Windows clipboard, sends Ctrl+V,
// and restores prior plain text (or clears if empty) ONLY if the clipboard sequence number
// still matches ours. Skips paste whenever ANY non-plain-text format is present.
func (e *windowsExecutor) tryPasteText(ctx context.Context, text string, extra uintptr) (handled bool, err error) {
	// Pin goroutine to a single Win32 thread so OpenClipboard(0) and CloseClipboard() execute on the same thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !openWinClipboard(ctx) {
		return false, nil
	}
	fmtCount, _, _ := procCountClipboardFormats.Call()
	if fmtCount > 0 {
		if procEnumClipboardFormats.Find() != nil {
			_, _, _ = procCloseClipboard.Call()
			return false, nil
		}
		hasUnicode := false
		for fmtID := uint32(0); ; {
			r, _, _ := procEnumClipboardFormats.Call(uintptr(fmtID))
			nextFmt := uint32(r)
			if nextFmt == 0 {
				break
			}
			if !isAllowedWinPlainTextClipboardFormat(nextFmt) {
				_, _, _ = procCloseClipboard.Call()
				return false, nil
			}
			if nextFmt == cfUnicodeText {
				hasUnicode = true
			}
			fmtID = nextFmt
		}
		if !hasUnicode {
			_, _, _ = procCloseClipboard.Call()
			return false, nil
		}
	}

	hadPrior := fmtCount > 0
	var priorText string
	if hadPrior {
		var ok bool
		priorText, ok = readWinClipboardTextLocked()
		if !ok {
			_, _, _ = procCloseClipboard.Call()
			return false, nil
		}
	}

	if !writeWinClipboardTextLocked(text) {
		if hadPrior {
			_ = writeWinClipboardTextLocked(priorText)
		}
		_, _, _ = procCloseClipboard.Call()
		return false, nil
	}
	seqRet, _, _ := procGetClipboardSequenceNumber.Call()
	ourSeq := uint32(seqRet)
	_, _, _ = procCloseClipboard.Call()

	const (
		vkControl uint16 = 0x11
		vkV       uint16 = 'V'
	)
	batch := []winInput{
		makeKeyInput(vkControl, 0, 0, extra),
		makeKeyInput(vkV, 0, 0, extra),
		makeKeyInput(vkV, 0, keyEventfKeyUp, extra),
		makeKeyInput(vkControl, 0, keyEventfKeyUp, extra),
	}
	sent, sendErr := e.sendInputsCount(batch)
	if sendErr != nil {
		if sent > 0 {
			// Partial Ctrl+V delivery: release V and Ctrl best-effort and NEVER fall back to typeText!
			_ = e.sendInputs([]winInput{
				makeKeyInput(vkV, 0, keyEventfKeyUp, extra),
				makeKeyInput(vkControl, 0, keyEventfKeyUp, extra),
			})
			_ = sleepContext(context.Background(), winPasteCancelRestoreDelay)
			restoreWinClipboardIfUnchanged(context.Background(), ourSeq, hadPrior, priorText)
			return true, sendErr
		}
		restoreWinClipboardIfUnchanged(context.Background(), ourSeq, hadPrior, priorText)
		return false, nil
	}
	if sErr := sleepContext(ctx, winPasteSettleDelay); sErr != nil {
		_ = sleepContext(context.Background(), winPasteCancelRestoreDelay)
	}
	restoreWinClipboardIfUnchanged(context.Background(), ourSeq, hadPrior, priorText)
	return true, nil
}
