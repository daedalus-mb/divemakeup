//go:build ignore

// AST-level read-only security gate for internal/platform/observe and internal/privacy.
// Verifies per-GOOS/GOARCH build files contain ZERO OS write/focus injection APIs,
// resolves constant string concatenations/constants, and enforces a strict positive allowlist
// on every dynamic native FFI symbol lookup (NewProc, RegisterLibFunc, Dlsym, RegisterName, Dlopen).
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var forbiddenSymbols = map[string]struct{}{
	"SendInput":                    {},
	"CGEventPost":                  {},
	"CGEventPostToPid":             {},
	"CGWarpMouseCursorPosition":    {},
	"CGEventTapCreate":             {},
	"SetForegroundWindow":          {},
	"SetFocus":                     {},
	"SetCursorPos":                 {},
	"keybd_event":                  {},
	"mouse_event":                  {},
	"BringWindowToTop":             {},
	"SwitchToThisWindow":           {},
	"AttachThreadInput":            {},
	"PostMessageW":                 {},
	"PostMessageA":                 {},
	"SendMessageW":                 {},
	"SendMessageA":                 {},
	"SetWindowsHookExW":            {},
	"SetWindowsHookExA":            {},
	"AXUIElementPerformAction":     {},
	"AXUIElementSetAttributeValue": {},
}

// Strict positive allowlist for dynamic native libraries/procs/symbols/selectors in read-only observe packages.
var allowedNativeSymbols = map[string]struct{}{
	// macOS Frameworks & read-only libSystem environment inspection (MAS-01)
	"/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics":               {},
	"/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation":           {},
	"/System/Library/Frameworks/Foundation.framework/Foundation":                   {},
	"/System/Library/Frameworks/Carbon.framework/Carbon":                           {},
	"/System/Library/Frameworks/ScreenCaptureKit.framework/ScreenCaptureKit":       {},
	"/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices": {},
	"/usr/lib/libSystem.B.dylib":                                                   {},
	// macOS read-only C symbols
	"getenv":                                 {},
	"proc_pidpath":                           {},
	"CGGetActiveDisplayList":                 {},
	"CGMainDisplayID":                        {},
	"CGDisplayBounds":                        {},
	"CGDisplayCopyDisplayMode":               {},
	"CGDisplayModeGetPixelWidth":             {},
	"CGDisplayModeGetPixelHeight":            {},
	"CGDisplayModeRelease":                   {},
	"CGDisplayRotation":                      {},
	"CGWindowListCopyWindowInfo":             {},
	"CGSessionCopyCurrentDictionary":         {},
	"CGRectMakeWithDictionaryRepresentation": {},
	"CGImageGetWidth":                        {},
	"CGImageGetHeight":                       {},
	"CGImageRetain":                          {},
	"CGImageRelease":                         {},
	"CGColorSpaceCreateDeviceRGB":            {},
	"CGColorSpaceRelease":                    {},
	"CGBitmapContextCreate":                  {},
	"CGContextDrawImage":                     {},
	"CGContextRelease":                       {},
	"CFRelease":                              {},
	"CFRetain":                               {},
	"CFArrayGetCount":                        {},
	"CFArrayGetValueAtIndex":                 {},
	"CFDictionaryGetValue":                   {},
	"CFStringCreateWithCString":              {},
	"CFStringGetCString":                     {},
	"CFNumberGetValue":                       {},
	"CFNumberGetTypeID":                      {},
	"CFNumberIsFloatType":                    {},
	"CFGetTypeID":                            {},
	"CFBooleanGetTypeID":                     {},
	"CFBooleanGetValue":                      {},
	"IsSecureEventInputEnabled":              {},
	"AXIsProcessTrusted":                     {},
	"AXUIElementCreateApplication":           {},
	"AXUIElementCopyAttributeValue":          {},
	"AXUIElementCopyElementAtPosition":       {},
	"AXUIElementSetMessagingTimeout":         {},
	"AXValueGetValue":                        {},
	"kCGWindowNumber":                        {},
	"kCGWindowOwnerPID":                      {},
	"kCGWindowLayer":                         {},
	"kCGWindowOwnerName":                     {},
	"kCGWindowName":                          {},
	"kCGWindowBounds":                        {},
	// macOS read-only ObjC selectors
	"alloc":             {},
	"init":              {},
	"drain":             {},
	"retain":            {},
	"release":           {},
	"count":             {},
	"objectAtIndex:":    {},
	"addObject:":        {},
	"windows":           {},
	"applications":      {},
	"displays":          {},
	"displayID":         {},
	"windowID":          {},
	"owningApplication": {},
	"processID":         {},
	"getShareableContentExcludingDesktopWindows:onScreenWindowsOnly:completionHandler:": {},
	"initWithDisplay:excludingWindows:":                                                 {},
	"initWithDisplay:excludingApplications:exceptingWindows:":                           {},
	"setWidth:":       {},
	"setHeight:":      {},
	"setPixelFormat:": {},
	"setShowsCursor:": {},
	"captureImageWithFilter:configuration:completionHandler:": {},
	"localizedDescription": {},
	"UTF8String":           {},
	// Windows DLLs
	"user32.dll":   {},
	"gdi32.dll":    {},
	"shcore.dll":   {},
	"kernel32.dll": {},
	"dxgi.dll":     {},
	"d3d11.dll":    {},
	"dwmapi.dll":   {},
	// Windows read-only Win32 / DXGI / D3D11 / DWM procs
	"DwmGetWindowAttribute":         {},
	"GetDisplayConfigBufferSizes":   {},
	"QueryDisplayConfig":            {},
	"DisplayConfigGetDeviceInfo":    {},
	"GetCursorPos":                  {},
	"GetCursorInfo":                 {},
	"LoadCursorW":                   {},
	"WindowFromPoint":               {},
	"EnumChildWindows":              {},
	"GetParent":                     {},
	"GetClassNameW":                 {},
	"GetWindowLongW":                {},
	"IsWindowEnabled":               {},
	"CreateDXGIFactory1":            {},
	"D3D11CreateDevice":             {},
	"EnumDisplayMonitors":           {},
	"GetMonitorInfoW":               {},
	"MonitorFromWindow":             {},
	"EnumDisplaySettingsW":          {},
	"GetForegroundWindow":           {},
	"GetWindowThreadProcessId":      {},
	"GetWindowTextW":                {},
	"GetWindowRect":                 {},
	"GetWindowDisplayAffinity":      {},
	"GetLastActivePopup":            {},
	"IsWindowVisible":               {},
	"EnumWindows":                   {},
	"OpenInputDesktop":              {},
	"CloseDesktop":                  {},
	"GetUserObjectInformationW":     {},
	"SystemParametersInfoW":         {},
	"GetDC":                         {},
	"ReleaseDC":                     {},
	"SetProcessDpiAwarenessContext": {},
	"GetDpiForMonitor":              {},
	"CreateCompatibleDC":            {},
	"DeleteDC":                      {},
	"CreateCompatibleBitmap":        {},
	"SelectObject":                  {},
	"DeleteObject":                  {},
	"BitBlt":                        {},
	"GetDIBits":                     {},
	"GetProcessTimes":               {},
	// Linux read-only X11 / XRandR / PipeWire libraries
	"libX11.so.6":          {},
	"libXrandr.so.2":       {},
	"libpipewire-0.3.so.0": {},
	// Linux read-only X11 / XRandR symbols
	"XOpenDisplay":          {},
	"XCloseDisplay":         {},
	"XDefaultRootWindow":    {},
	"XDefaultScreen":        {},
	"XDisplayWidth":         {},
	"XDisplayHeight":        {},
	"XSetErrorHandler":      {},
	"XInternAtom":           {},
	"XGetWindowProperty":    {},
	"XGetWindowAttributes":  {},
	"XQueryTree":            {},
	"XTranslateCoordinates": {},
	"XGetImage":             {},
	"XDestroyImage":         {},
	"XFree":                 {},
	"XSync":                 {},
	"XRRGetMonitors":        {},
	"XRRFreeMonitors":       {},
	// Linux read-only PipeWire stream consumer symbols
	"pw_init":                  {},
	"pw_thread_loop_new":       {},
	"pw_thread_loop_get_loop":  {},
	"pw_thread_loop_start":     {},
	"pw_thread_loop_stop":      {},
	"pw_thread_loop_lock":      {},
	"pw_thread_loop_unlock":    {},
	"pw_thread_loop_destroy":   {},
	"pw_context_new":           {},
	"pw_context_connect_fd":    {},
	"pw_context_destroy":       {},
	"pw_core_disconnect":       {},
	"pw_properties_new_string": {},
	"pw_stream_new":            {},
	"pw_stream_add_listener":   {},
	"pw_stream_connect":        {},
	"pw_stream_disconnect":     {},
	"pw_stream_destroy":        {},
	"pw_stream_dequeue_buffer": {},
	"pw_stream_queue_buffer":   {},
	"pw_stream_update_params":  {},
}

// FFI lookup call names and the argument index holding the native symbol/library string.
var ffiLookupArgIdx = map[string]int{
	"NewLazySystemDLL":    0,
	"NewLazyDLL":          0,
	"NewProc":             0,
	"Dlopen":              0,
	"Dlsym":               1,
	"RegisterLibFunc":     2,
	"registerLibFuncSafe": 2,
	"RegisterName":        0,
}

func main() {
	goos := flag.String("goos", "", "Target GOOS")
	goarch := flag.String("goarch", "", "Target GOARCH")
	mode := flag.String("mode", "readonly-ffi", "Check mode: readonly-ffi, pure-core, mygo-ui-allowlist, or uiclient-readonly")
	selfTest := flag.Bool("self-test", false, "Run built-in negative self-tests for the AST checker")
	flag.Parse()

	if *selfTest {
		if err := runSelfTests(); err != nil {
			fmt.Fprintf(os.Stderr, "FAIL [Gate2b-SelfTest]: %v\n", err)
			os.Exit(1)
		}
		return
	}
	if *mode != "readonly-ffi" && *mode != "pure-core" && *mode != "mygo-ui-allowlist" && *mode != "uiclient-readonly" {
		fmt.Fprintf(os.Stderr, "FAIL [Gate2b-AST]: unsupported mode %q\n", *mode)
		os.Exit(1)
	}

	dirs := flag.Args()
	if len(dirs) == 0 {
		fmt.Fprintln(os.Stderr, "FAIL [Gate2b-AST]: no target directories provided")
		os.Exit(1)
	}

	bctx := build.Default
	bctx.CgoEnabled = false
	if *goos != "" {
		bctx.GOOS = *goos
	}
	if *goarch != "" {
		bctx.GOARCH = *goarch
	}

	var violations []string
	totalFiles := 0

	for _, dir := range dirs {
		fi, err := os.Stat(dir)
		if err != nil || !fi.IsDir() {
			fmt.Fprintf(os.Stderr, "FAIL [Gate2b-AST]: directory %q missing or unreadable\n", dir)
			os.Exit(1)
		}
		pkg, err := bctx.ImportDir(dir, 0)
		if err != nil {
			fmt.Fprintf(os.Stderr, "FAIL [Gate2b-AST]: import %s (%s/%s): %v\n", dir, bctx.GOOS, bctx.GOARCH, err)
			os.Exit(1)
		}
		if len(pkg.GoFiles) == 0 {
			fmt.Fprintf(os.Stderr, "FAIL [Gate2b-AST]: no Go files matched in %s for %s/%s\n", dir, bctx.GOOS, bctx.GOARCH)
			os.Exit(1)
		}
		fset := token.NewFileSet()
		parsed := make([]*ast.File, 0, len(pkg.GoFiles))
		consts := make(map[string]string)

		for _, name := range pkg.GoFiles {
			path := filepath.Join(dir, name)
			f, err := parser.ParseFile(fset, path, nil, 0) // Comments excluded from AST walk -> zero comment false positives.
			if err != nil {
				fmt.Fprintf(os.Stderr, "FAIL [Gate2b-AST]: parse %s: %v\n", path, err)
				os.Exit(1)
			}
			parsed = append(parsed, f)
			collectStringConsts(f, consts)
			totalFiles++
		}
		bindings := newDualUseBindings()
		if *mode == "readonly-ffi" {
			for _, f := range parsed {
				collectDualUseBindings(f, consts, bindings)
			}
		}
		for _, f := range parsed {
			switch *mode {
			case "pure-core":
				violations = append(violations, inspectPureCoreFile(fset, f, consts)...)
			case "mygo-ui-allowlist":
				violations = append(violations, inspectMyGoUIAllowlistFile(fset, f, consts)...)
			case "uiclient-readonly":
				violations = append(violations, inspectUIClientReadOnlyFile(fset, f, consts)...)
			default:
				violations = append(violations, inspectReadOnlyFFIFile(fset, f, consts, bindings)...)
			}
		}
	}

	if totalFiles == 0 {
		fmt.Fprintln(os.Stderr, "FAIL [Gate2b-AST]: zero Go files scanned")
		os.Exit(1)
	}
	if len(violations) > 0 {
		for _, v := range violations {
			fmt.Fprintln(os.Stderr, "FAIL [Gate2b-AST]:", v)
		}
		os.Exit(1)
	}
}

func collectStringConsts(f *ast.File, out map[string]string) {
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if i < len(vs.Values) {
					if val, ok := evalStringExpr(vs.Values[i], out); ok {
						out[name.Name] = val
					}
				}
			}
		}
	}
}

func evalStringExpr(expr ast.Expr, consts map[string]string) (string, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			s, err := strconv.Unquote(e.Value)
			if err == nil {
				return s, true
			}
		}
	case *ast.Ident:
		if v, ok := consts[e.Name]; ok {
			return v, true
		}
	case *ast.ParenExpr:
		return evalStringExpr(e.X, consts)
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			l, okL := evalStringExpr(e.X, consts)
			r, okR := evalStringExpr(e.Y, consts)
			if okL && okR {
				return l + r, true
			}
		}
	}
	return "", false
}

func collectIntConsts(f *ast.File, out map[string]int64) {
	ast.Inspect(f, func(n ast.Node) bool {
		vs, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for i, name := range vs.Names {
			if i >= len(vs.Values) {
				continue
			}
			if v, ok := evalIntExpr(vs.Values[i], out); ok {
				out[name.Name] = v
			}
		}
		return true
	})
}

func evalIntExpr(expr ast.Expr, consts map[string]int64) (int64, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind == token.INT {
			v, err := strconv.ParseInt(e.Value, 0, 64)
			if err == nil {
				return v, true
			}
		}
	case *ast.Ident:
		if v, ok := consts[e.Name]; ok {
			return v, true
		}
	case *ast.ParenExpr:
		return evalIntExpr(e.X, consts)
	case *ast.CallExpr:
		// Allow explicit uintptr/uint32/int/int32(...) constant conversions.
		if id, ok := e.Fun.(*ast.Ident); ok && (id.Name == "uintptr" || id.Name == "uint32" || id.Name == "int" || id.Name == "int32") && len(e.Args) == 1 {
			return evalIntExpr(e.Args[0], consts)
		}
	}
	return 0, false
}

func evalBoolOrIntExpr(expr ast.Expr, consts map[string]int64) (int64, bool) {
	switch e := expr.(type) {
	case *ast.Ident:
		if e.Name == "true" {
			return 1, true
		}
		if e.Name == "false" {
			return 0, true
		}
	case *ast.ParenExpr:
		return evalBoolOrIntExpr(e.X, consts)
	}
	return evalIntExpr(expr, consts)
}

var forbiddenReadOnlyFSFuncs = map[string]struct{}{
	"WriteFile":  {},
	"Create":     {},
	"CreateTemp": {},
	"Remove":     {},
	"RemoveAll":  {},
	"Rename":     {},
	"Mkdir":      {},
	"MkdirAll":   {},
	"Truncate":   {},
	"Chmod":      {},
	"Chown":      {},
	"Symlink":    {},
	"Link":       {},
}

type dualUseBindings struct {
	internAtomVars  map[string]struct{}
	internAtomProcs map[string]struct{}
	getWinPropVars  map[string]struct{}
	getWinPropProcs map[string]struct{}
}

func newDualUseBindings() *dualUseBindings {
	return &dualUseBindings{
		internAtomVars:  map[string]struct{}{"XInternAtom": {}},
		internAtomProcs: make(map[string]struct{}),
		getWinPropVars:  map[string]struct{}{"XGetWindowProperty": {}},
		getWinPropProcs: make(map[string]struct{}),
	}
}

func extractAddrTargetName(expr ast.Expr) string {
	ue, ok := expr.(*ast.UnaryExpr)
	if !ok || ue.Op != token.AND {
		return ""
	}
	switch x := ue.X.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return x.Sel.Name
	}
	return ""
}

func matchFFILookupSymbol(expr ast.Expr, consts map[string]string) (string, bool) {
	ce, ok := expr.(*ast.CallExpr)
	if !ok {
		return "", false
	}
	argIdx, tracked := ffiLookupArgIdx[callName(ce.Fun)]
	if !tracked || argIdx >= len(ce.Args) {
		return "", false
	}
	return evalStringExpr(ce.Args[argIdx], consts)
}

func collectDualUseBindings(f *ast.File, consts map[string]string, b *dualUseBindings) {
	ast.Inspect(f, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.CallExpr:
			fn := callName(node.Fun)
			if (fn == "registerLibFuncSafe" || fn == "RegisterLibFunc") && len(node.Args) >= 3 {
				sym, ok := evalStringExpr(node.Args[2], consts)
				if !ok {
					return true
				}
				target := extractAddrTargetName(node.Args[0])
				if target == "" {
					return true
				}
				switch sym {
				case "XInternAtom":
					b.internAtomVars[target] = struct{}{}
				case "XGetWindowProperty":
					b.getWinPropVars[target] = struct{}{}
				}
			}
		case *ast.ValueSpec:
			for i, name := range node.Names {
				if i >= len(node.Values) {
					continue
				}
				if sym, ok := matchFFILookupSymbol(node.Values[i], consts); ok {
					switch sym {
					case "XInternAtom":
						b.internAtomProcs[name.Name] = struct{}{}
					case "XGetWindowProperty":
						b.getWinPropProcs[name.Name] = struct{}{}
					}
				}
			}
		case *ast.AssignStmt:
			for i, lhs := range node.Lhs {
				if id, ok := lhs.(*ast.Ident); ok && i < len(node.Rhs) {
					if sym, ok := matchFFILookupSymbol(node.Rhs[i], consts); ok {
						switch sym {
						case "XInternAtom":
							b.internAtomProcs[id.Name] = struct{}{}
						case "XGetWindowProperty":
							b.getWinPropProcs[id.Name] = struct{}{}
						}
					}
				}
			}
		}
		return true
	})
}

func inspectReadOnlyFFIFile(fset *token.FileSet, f *ast.File, consts map[string]string, bindings *dualUseBindings) []string {
	var errs []string
	intConsts := make(map[string]int64)
	collectIntConsts(f, intConsts)

	osAliases := make(map[string]struct{})
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if path == "os" {
			if imp.Name != nil && imp.Name.Name == "." {
				errs = append(errs, fmt.Sprintf("%s: readonly-ffi forbids dot-import of \"os\"", fset.Position(imp.Pos())))
				continue
			}
			alias := "os"
			if imp.Name != nil && imp.Name.Name != "_" {
				alias = imp.Name.Name
			}
			osAliases[alias] = struct{}{}
		}
	}

	validateXInternAtom := func(pos token.Pos, args []ast.Expr) {
		if len(args) < 3 {
			errs = append(errs, fmt.Sprintf("%s: XInternAtom must pass at least 3 arguments with constant non-zero onlyIfExists", fset.Position(pos)))
			return
		}
		val, ok := evalBoolOrIntExpr(args[2], intConsts)
		if !ok || val == 0 {
			errs = append(errs, fmt.Sprintf("%s: XInternAtom onlyIfExists (arg 2) must be constant non-zero/true (atom creation forbidden)", fset.Position(pos)))
		}
	}
	validateXGetWindowProperty := func(pos token.Pos, args []ast.Expr) {
		if len(args) < 6 {
			errs = append(errs, fmt.Sprintf("%s: XGetWindowProperty must pass at least 6 arguments with constant 0/false delete flag", fset.Position(pos)))
			return
		}
		val, ok := evalBoolOrIntExpr(args[5], intConsts)
		if !ok || val != 0 {
			errs = append(errs, fmt.Sprintf("%s: XGetWindowProperty delete (arg 5) must be constant 0/false (destructive read forbidden)", fset.Position(pos)))
		}
	}

	// Track legal direct call nodes, declarations, and &field registration nodes so non-call aliases are rejected.
	directCallFuns := make(map[ast.Node]struct{})
	directCallIdents := make(map[*ast.Ident]struct{})
	allowedAddrExprs := make(map[ast.Node]struct{})
	declIdents := make(map[*ast.Ident]struct{})
	ast.Inspect(f, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.CallExpr:
			directCallFuns[node.Fun] = struct{}{}
			switch fn := node.Fun.(type) {
			case *ast.Ident:
				directCallIdents[fn] = struct{}{}
			case *ast.SelectorExpr:
				directCallIdents[fn.Sel] = struct{}{}
			}
			fnName := callName(node.Fun)
			if (fnName == "registerLibFuncSafe" || fnName == "RegisterLibFunc") && len(node.Args) >= 3 {
				if ue, ok := node.Args[0].(*ast.UnaryExpr); ok && ue.Op == token.AND {
					allowedAddrExprs[ue.X] = struct{}{}
					if sel, ok := ue.X.(*ast.SelectorExpr); ok {
						allowedAddrExprs[sel.Sel] = struct{}{}
					}
				}
			}
		case *ast.Field:
			for _, id := range node.Names {
				declIdents[id] = struct{}{}
			}
		case *ast.ValueSpec:
			for _, id := range node.Names {
				declIdents[id] = struct{}{}
			}
		}
		return true
	})

	isTrackedXlibVar := func(name string) bool {
		_, a := bindings.internAtomVars[name]
		_, g := bindings.getWinPropVars[name]
		return a || g
	}

	ast.Inspect(f, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.SelectorExpr:
			if xIdent, ok := node.X.(*ast.Ident); ok {
				if _, isOS := osAliases[xIdent.Name]; isOS {
					if _, bad := forbiddenReadOnlyFSFuncs[node.Sel.Name]; bad {
						errs = append(errs, fmt.Sprintf("%s: readonly-ffi forbids filesystem mutation %s.%s", fset.Position(node.Pos()), xIdent.Name, node.Sel.Name))
					}
				}
			}
			if isTrackedXlibVar(node.Sel.Name) {
				if _, isCall := directCallFuns[node]; !isCall {
					if _, isReg := allowedAddrExprs[node]; !isReg {
						errs = append(errs, fmt.Sprintf("%s: non-call reference/alias to read-only-constrained Xlib symbol %q is forbidden", fset.Position(node.Pos()), node.Sel.Name))
					}
				}
			}
		case *ast.Ident:
			if isTrackedXlibVar(node.Name) {
				_, isCall := directCallIdents[node]
				_, isReg := allowedAddrExprs[node]
				_, isDecl := declIdents[node]
				if !isCall && !isReg && !isDecl {
					errs = append(errs, fmt.Sprintf("%s: non-call reference/alias to read-only-constrained Xlib symbol %q is forbidden", fset.Position(node.Pos()), node.Name))
				}
			}
		case *ast.CallExpr:
			name := callName(node.Fun)
			if _, isIntern := bindings.internAtomVars[name]; isIntern {
				validateXInternAtom(node.Pos(), node.Args)
			}
			if _, isGetProp := bindings.getWinPropVars[name]; isGetProp {
				validateXGetWindowProperty(node.Pos(), node.Args)
			}
			if sel, ok := node.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Call" {
				if id, ok := sel.X.(*ast.Ident); ok {
					if _, isIntern := bindings.internAtomProcs[id.Name]; isIntern {
						validateXInternAtom(node.Pos(), node.Args)
					}
					if _, isGetProp := bindings.getWinPropProcs[id.Name]; isGetProp {
						validateXGetWindowProperty(node.Pos(), node.Args)
					}
				} else if sym, ok := matchFFILookupSymbol(sel.X, consts); ok {
					switch sym {
					case "XInternAtom":
						validateXInternAtom(node.Pos(), node.Args)
					case "XGetWindowProperty":
						validateXGetWindowProperty(node.Pos(), node.Args)
					}
				}
			}
		}
		return true
	})

	errs = append(errs, inspectFile(fset, f, consts)...)
	return errs
}

func callName(fun ast.Expr) string {
	switch f := fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

func inspectFile(fset *token.FileSet, f *ast.File, consts map[string]string) []string {
	var errs []string
	intConsts := make(map[string]int64)
	collectIntConsts(f, intConsts)

	// Collect any variables bound to SystemParametersInfoW so we can enforce that EVERY
	// invocation passes ONLY the read-only constant SPI_GETSCREENSAVERRUNNING (0x0072) and fWinIni=0
	// (Pi Shard A P1-3: prevents dual-use SystemParametersInfoW from ever performing SPI_SET_* writes).
	spiProcVars := make(map[string]struct{})
	const spiGetScreensaverRunningVal = int64(0x0072)

	// Allow only direct calls inside the two internal wrapper definitions (registerLibFuncSafe,
	// loadCFStringSymbol) to forward their parameter to purego.Dlsym, while strictly checking every
	// callsite (including init), nested closures, and all declarations before/after them, and
	// forbidding any non-call alias/value reference to either helper or raw FFI lookup functions.
	var nodeStack []ast.Node
	var funcScopeStack []string
	inDirectHelperBody := func() bool {
		if len(funcScopeStack) == 0 {
			return false
		}
		name := funcScopeStack[len(funcScopeStack)-1]
		return name == "registerLibFuncSafe" || name == "loadCFStringSymbol"
	}

	localHelpers := map[string]int{
		"registerLibFuncSafe": 2,
		"loadCFStringSymbol":  1,
	}

	// Track direct call-target nodes and helper definition names so aliasing an FFI lookup
	// function or local helper (e.g. f := mod.NewProc or f := registerLibFuncSafe) is rejected.
	directCallFuns := make(map[ast.Node]struct{})
	directCallIdents := make(map[*ast.Ident]struct{})
	declFuncIdents := make(map[*ast.Ident]struct{})
	isSystemParametersInfoLookup := func(expr ast.Expr) bool {
		ce, ok := expr.(*ast.CallExpr)
		if !ok {
			return false
		}
		argIdx, tracked := ffiLookupArgIdx[callName(ce.Fun)]
		if !tracked || argIdx >= len(ce.Args) {
			return false
		}
		sym, ok := evalStringExpr(ce.Args[argIdx], consts)
		return ok && sym == "SystemParametersInfoW"
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.ValueSpec:
			for i, name := range node.Names {
				if i < len(node.Values) && isSystemParametersInfoLookup(node.Values[i]) {
					spiProcVars[name.Name] = struct{}{}
				}
			}
		case *ast.AssignStmt:
			for i, lhs := range node.Lhs {
				if id, ok := lhs.(*ast.Ident); ok && i < len(node.Rhs) && isSystemParametersInfoLookup(node.Rhs[i]) {
					spiProcVars[id.Name] = struct{}{}
				}
			}
		case *ast.CallExpr:
			directCallFuns[node.Fun] = struct{}{}
			switch fn := node.Fun.(type) {
			case *ast.Ident:
				directCallIdents[fn] = struct{}{}
			case *ast.SelectorExpr:
				directCallIdents[fn.Sel] = struct{}{}
			}
		case *ast.FuncDecl:
			declFuncIdents[node.Name] = struct{}{}
		}
		return true
	})

	validateSPICall := func(pos token.Pos, args []ast.Expr) {
		if len(args) != 4 {
			errs = append(errs, fmt.Sprintf("%s: SystemParametersInfoW must pass exactly 4 arguments (only SPI_GETSCREENSAVERRUNNING=0x0072 is permitted)", fset.Position(pos)))
			return
		}
		actionVal, okAction := evalIntExpr(args[0], intConsts)
		if !okAction || actionVal != spiGetScreensaverRunningVal {
			errs = append(errs, fmt.Sprintf("%s: SystemParametersInfoW uiAction must be constant SPI_GETSCREENSAVERRUNNING (0x0072); write/dynamic actions are forbidden", fset.Position(pos)))
		}
		winIniVal, okIni := evalIntExpr(args[3], intConsts)
		if !okIni || winIniVal != 0 {
			errs = append(errs, fmt.Sprintf("%s: SystemParametersInfoW fWinIni must be constant 0 (read-only query)", fset.Position(pos)))
		}
	}

	validateAllowlistedSym := func(pos token.Pos, fnName string, expr ast.Expr) {
		sym, ok := evalStringExpr(expr, consts)
		if !ok {
			errs = append(errs, fmt.Sprintf("%s: dynamic/non-constant FFI symbol passed to %s (rejected fail-closed)", fset.Position(pos), fnName))
			return
		}
		if _, bad := forbiddenSymbols[sym]; bad {
			errs = append(errs, fmt.Sprintf("%s: forbidden FFI symbol %q in %s", fset.Position(pos), sym, fnName))
			return
		}
		if _, allowed := allowedNativeSymbols[sym]; !allowed {
			errs = append(errs, fmt.Sprintf("%s: FFI symbol %q in %s is not in read-only allowlist", fset.Position(pos), sym, fnName))
		}
	}

	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil {
			top := nodeStack[len(nodeStack)-1]
			nodeStack = nodeStack[:len(nodeStack)-1]
			switch top.(type) {
			case *ast.FuncDecl, *ast.FuncLit:
				funcScopeStack = funcScopeStack[:len(funcScopeStack)-1]
			}
			return false
		}
		nodeStack = append(nodeStack, n)
		switch node := n.(type) {
		case *ast.FuncDecl:
			funcScopeStack = append(funcScopeStack, node.Name.Name)
			return true
		case *ast.FuncLit:
			funcScopeStack = append(funcScopeStack, "")
			return true

		case *ast.SelectorExpr:
			if _, tracked := ffiLookupArgIdx[node.Sel.Name]; tracked {
				if _, isDirectCall := directCallFuns[node]; !isDirectCall {
					pos := fset.Position(node.Pos())
					errs = append(errs, fmt.Sprintf("%s: non-call reference/alias to FFI lookup %q is forbidden", pos, node.Sel.Name))
				}
			}
			if _, tracked := localHelpers[node.Sel.Name]; tracked {
				if _, isDirectCall := directCallFuns[node]; !isDirectCall {
					pos := fset.Position(node.Pos())
					errs = append(errs, fmt.Sprintf("%s: non-call reference/alias to local FFI helper %q is forbidden", pos, node.Sel.Name))
				}
			}

		case *ast.Ident:
			if _, bad := forbiddenSymbols[node.Name]; bad {
				pos := fset.Position(node.Pos())
				errs = append(errs, fmt.Sprintf("%s: forbidden identifier %q", pos, node.Name))
			}
			if _, isHelper := localHelpers[node.Name]; isHelper {
				_, isCall := directCallIdents[node]
				_, isDecl := declFuncIdents[node]
				if !isCall && !isDecl {
					pos := fset.Position(node.Pos())
					errs = append(errs, fmt.Sprintf("%s: non-call reference/alias to local FFI helper %q is forbidden", pos, node.Name))
				}
			}
			if _, isLookup := ffiLookupArgIdx[node.Name]; isLookup {
				_, isCall := directCallIdents[node]
				_, isDecl := declFuncIdents[node]
				if !isCall && !isDecl {
					pos := fset.Position(node.Pos())
					errs = append(errs, fmt.Sprintf("%s: non-call reference/alias to FFI lookup %q is forbidden", pos, node.Name))
				}
			}

		case *ast.BasicLit:
			if node.Kind == token.STRING {
				if val, err := strconv.Unquote(node.Value); err == nil {
					if _, bad := forbiddenSymbols[val]; bad {
						pos := fset.Position(node.Pos())
						errs = append(errs, fmt.Sprintf("%s: forbidden string literal %q", pos, val))
					}
				}
			}

		case *ast.BinaryExpr:
			if val, ok := evalStringExpr(node, consts); ok {
				if _, bad := forbiddenSymbols[val]; bad {
					pos := fset.Position(node.Pos())
					errs = append(errs, fmt.Sprintf("%s: forbidden folded string %q", pos, val))
				}
			}

		case *ast.CallExpr:
			if sel, ok := node.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Call" {
				if id, ok := sel.X.(*ast.Ident); ok {
					if _, isSPI := spiProcVars[id.Name]; isSPI {
						validateSPICall(node.Pos(), node.Args)
					}
				} else if isSystemParametersInfoLookup(sel.X) {
					validateSPICall(node.Pos(), node.Args)
				}
			}
			name := callName(node.Fun)
			if argIdx, isHelper := localHelpers[name]; isHelper {
				if argIdx >= len(node.Args) {
					errs = append(errs, fmt.Sprintf("%s: malformed call to %s missing symbol argument", fset.Position(node.Pos()), name))
					return true
				}
				validateAllowlistedSym(node.Pos(), name, node.Args[argIdx])
				return true
			}
			if argIdx, tracked := ffiLookupArgIdx[name]; tracked {
				if inDirectHelperBody() {
					return true
				}
				if argIdx >= len(node.Args) {
					return true
				}
				validateAllowlistedSym(node.Pos(), name, node.Args[argIdx])
			}
		}
		return true
	})

	return errs
}

func isForbiddenPureCoreImport(path string) bool {
	switch path {
	case "os/exec", "unsafe", "syscall", "github.com/ebitengine/purego", "github.com/ebitengine/purego/objc":
		return true
	}
	return strings.HasPrefix(path, "golang.org/x/sys/") || path == "golang.org/x/sys" ||
		strings.HasPrefix(path, "github.com/ebitengine/purego/")
}

func inspectPureCoreFile(fset *token.FileSet, f *ast.File, consts map[string]string) []string {
	var errs []string
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if isForbiddenPureCoreImport(path) {
			pos := fset.Position(imp.Pos())
			errs = append(errs, fmt.Sprintf("%s: pure-core package forbids native/exec import %q", pos, path))
		}
	}
	// Also forbid any write/injection symbol identifiers or string literals.
	errs = append(errs, inspectFile(fset, f, consts)...)
	return errs
}

// Gate 2d: Strict positive capability allowlist for internal/ui and internal/adapters/mygo (Pi P1-6).
// plugins/glass is strictly a pure visual GPU shader material (Metal/HLSL/GLSL/CPU blur & refraction)
// importing only fmt/math/time/mygo/style/mygo/ui with zero OS privilege or FFI surface.
var allowedMyGoImports = map[string]struct{}{
	"github.com/egoist/mygo":                        {},
	"github.com/egoist/mygo/ui":                     {},
	"github.com/egoist/mygo/style":                  {},
	"github.com/egoist/mygo/audio":                  {},
	"github.com/egoist/mygo/plugins/audiocapture":   {},
	"github.com/egoist/mygo/plugins/glass":          {},
	"github.com/egoist/mygo/plugins/permissionflow": {},
}

var forbiddenMyGoCapabilities = map[string]struct{}{
	// Disallowed MyGo desktop modules in M1 read-only mode
	"Shell":     {},
	"Clipboard": {},
	"WebView":   {},
	// Disallowed audiocapture loopback source (ADR-0002 forbids SystemAudio in M1)
	"KindSystem": {},
	// Disallowed OS permissions in M1 (deferred to M1.5 with explicit re-consent)
	"Accessibility":   {},
	"InputMonitoring": {},
	"AppleEvents":     {},
	"Automation":      {},
	"Camera":          {},
	"Location":        {},
}

func inspectMyGoUIAllowlistFile(fset *token.FileSet, f *ast.File, consts map[string]string) []string {
	var errs []string
	mygoAliases := make(map[string]string) // local package identifier -> import path

	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if isForbiddenPureCoreImport(path) {
			pos := fset.Position(imp.Pos())
			errs = append(errs, fmt.Sprintf("%s: Gate2d forbids native/exec import %q in UI/MyGo layer", pos, path))
			continue
		}
		if path == "github.com/egoist/mygo" || strings.HasPrefix(path, "github.com/egoist/mygo/") {
			if _, ok := allowedMyGoImports[path]; !ok {
				pos := fset.Position(imp.Pos())
				errs = append(errs, fmt.Sprintf("%s: Gate2d unallowlisted MyGo subpackage %q (update ADR-0002 + Gate 2d allowlist if justified)", pos, path))
				continue
			}
			// Reject dot-imports fail-closed so forbidden capabilities (Shell/Clipboard/Accessibility/KindSystem)
			// can never bypass SelectorExpr checks as bare identifiers (Pi P1-6).
			if imp.Name != nil && imp.Name.Name == "." {
				pos := fset.Position(imp.Pos())
				errs = append(errs, fmt.Sprintf("%s: Gate2d forbids dot-import of MyGo package %q", pos, path))
				continue
			}
			alias := filepath.Base(path)
			if imp.Name != nil && imp.Name.Name != "_" {
				alias = imp.Name.Name
			}
			mygoAliases[alias] = path
		}
	}

	ast.Inspect(f, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.SelectorExpr:
			if xIdent, ok := node.X.(*ast.Ident); ok {
				if _, isMyGo := mygoAliases[xIdent.Name]; isMyGo {
					if _, bad := forbiddenMyGoCapabilities[node.Sel.Name]; bad {
						pos := fset.Position(node.Pos())
						errs = append(errs, fmt.Sprintf("%s: Gate2d forbids MyGo capability %s.%s in M1 read-only mode", pos, xIdent.Name, node.Sel.Name))
					}
				}
			}
		case *ast.AssignStmt:
			// Forbid imperative assignment to .SystemAudio (e.g. opts.SystemAudio = true or variable; Pi P1-6).
			for _, lhs := range node.Lhs {
				if sel, ok := lhs.(*ast.SelectorExpr); ok && sel.Sel.Name == "SystemAudio" {
					pos := fset.Position(sel.Pos())
					errs = append(errs, fmt.Sprintf("%s: Gate2d forbids assigning SystemAudio field imperatively in M1", pos))
				}
			}
		case *ast.CompositeLit:
			// Forbid positional (unkeyed) audiocapture.Options literals that could smuggle SystemAudio=true (Pi P1-6).
			if sel, ok := node.Type.(*ast.SelectorExpr); ok && sel.Sel.Name == "Options" {
				if xIdent, ok := sel.X.(*ast.Ident); ok && mygoAliases[xIdent.Name] == "github.com/egoist/mygo/plugins/audiocapture" {
					for _, elt := range node.Elts {
						if _, keyed := elt.(*ast.KeyValueExpr); !keyed {
							pos := fset.Position(elt.Pos())
							errs = append(errs, fmt.Sprintf("%s: Gate2d requires keyed fields on audiocapture.Options (positional literal rejected)", pos))
						}
					}
				}
			}
		case *ast.KeyValueExpr:
			if kIdent, ok := node.Key.(*ast.Ident); ok && kIdent.Name == "SystemAudio" {
				if vIdent, ok := node.Value.(*ast.Ident); !ok || vIdent.Name != "false" {
					pos := fset.Position(node.Pos())
					errs = append(errs, fmt.Sprintf("%s: Gate2d requires SystemAudio: false in M1 (got non-false value)", pos))
				}
			}
		}
		return true
	})

	errs = append(errs, inspectFile(fset, f, consts)...)
	return errs
}

// ADR-0004 (Codex P2-13): TRUE positive allowlist for internal/uiclient IPC message constants,
// literal wire message types, and .Call(...) second arguments. Any new or unknown IPC message
// type, dynamic message variable, or raw filesystem deletion/write call is rejected fail-closed!
var allowedUIClientIPCMsgConsts = map[string]struct{}{
	"MsgUserIntent":    {},
	"MsgBrokerStatus":  {},
	"MsgTaskList":      {},
	"MsgTaskSteps":     {},
	"MsgVFSRead":       {},
	"MsgEmergencyStop": {},
	"MsgDataClear":     {},
	"MsgCLIBridge":     {},
}

var allowedUIClientIPCMsgWire = map[string]struct{}{
	"user.intent":    {},
	"broker.status":  {},
	"task.list":      {},
	"task.steps":     {},
	"vfs.read":       {},
	"emergency.stop": {},
	"data.clear":     {},
	"cli.bridge":     {},
}

var forbiddenUIClientFSFuncs = map[string]struct{}{
	"Remove":    {},
	"RemoveAll": {},
	"WriteFile": {},
	"Create":    {},
	"OpenFile":  {},
	"Rename":    {},
	"Link":      {},
}

func inspectUIClientReadOnlyFile(fset *token.FileSet, f *ast.File, consts map[string]string) []string {
	var errs []string
	ipcAliases := make(map[string]struct{})
	osAliases := make(map[string]struct{})
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if isForbiddenPureCoreImport(path) {
			errs = append(errs, fmt.Sprintf("%s: uiclient forbids native/exec import %q", fset.Position(imp.Pos()), path))
		}
		if path == "github.com/egoist/mygo" || strings.HasPrefix(path, "github.com/egoist/mygo/") {
			errs = append(errs, fmt.Sprintf("%s: uiclient must remain zero-MyGo (forbids %q)", fset.Position(imp.Pos()), path))
		}
		if path == "os" {
			alias := "os"
			if imp.Name != nil && imp.Name.Name != "_" {
				alias = imp.Name.Name
			}
			osAliases[alias] = struct{}{}
		}
		if strings.HasPrefix(path, "github.com/web-casa/divemakeup/internal/") {
			switch path {
			case "github.com/web-casa/divemakeup/internal/domain",
				"github.com/web-casa/divemakeup/internal/dsl",
				"github.com/web-casa/divemakeup/internal/ipc":
				if path == "github.com/web-casa/divemakeup/internal/ipc" {
					if imp.Name != nil && imp.Name.Name == "." {
						errs = append(errs, fmt.Sprintf("%s: uiclient forbids dot-import of internal/ipc", fset.Position(imp.Pos())))
					} else {
						alias := "ipc"
						if imp.Name != nil && imp.Name.Name != "_" {
							alias = imp.Name.Name
						}
						ipcAliases[alias] = struct{}{}
					}
				}
			default:
				errs = append(errs, fmt.Sprintf("%s: uiclient forbids internal import %q", fset.Position(imp.Pos()), path))
			}
		}
	}

	isAllowlistedIPCMessageExpr := func(expr ast.Expr) bool {
		if sel, ok := expr.(*ast.SelectorExpr); ok {
			if xIdent, ok := sel.X.(*ast.Ident); ok {
				if _, isIPC := ipcAliases[xIdent.Name]; isIPC {
					_, allowed := allowedUIClientIPCMsgConsts[sel.Sel.Name]
					return allowed
				}
			}
		}
		if val, ok := evalStringExpr(expr, consts); ok {
			_, allowed := allowedUIClientIPCMsgWire[val]
			return allowed
		}
		return false
	}

	ast.Inspect(f, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.SelectorExpr:
			if xIdent, ok := node.X.(*ast.Ident); ok {
				if _, isIPC := ipcAliases[xIdent.Name]; isIPC {
					// Positive allowlist for EVERY ipc.Msg* constant referenced in uiclient!
					if strings.HasPrefix(node.Sel.Name, "Msg") {
						if _, allowed := allowedUIClientIPCMsgConsts[node.Sel.Name]; !allowed {
							errs = append(errs, fmt.Sprintf("%s: uiclient forbids unallowlisted IPC message constant %s.%s (ADR-0004 positive allowlist)", fset.Position(node.Pos()), xIdent.Name, node.Sel.Name))
						}
					}
					// Forbid raw SubscribeApproval / Server / WriteTicket helpers in uiclient.
					switch node.Sel.Name {
					case "SubscribeApproval", "NewServer", "WriteTicketFile", "WriteTicketFileExclusive", "WriteTicketPointerExclusive", "NewAuthenticator":
						errs = append(errs, fmt.Sprintf("%s: uiclient forbids privileged IPC symbol %s.%s (ADR-0004)", fset.Position(node.Pos()), xIdent.Name, node.Sel.Name))
					}
				}
				if _, isOS := osAliases[xIdent.Name]; isOS {
					if _, bad := forbiddenUIClientFSFuncs[node.Sel.Name]; bad {
						errs = append(errs, fmt.Sprintf("%s: uiclient forbids filesystem mutation/deletion %s.%s (Codex P0-04)", fset.Position(node.Pos()), xIdent.Name, node.Sel.Name))
					}
				}
			}
		case *ast.CallExpr:
			// Positive allowlist on EVERY .Call(ctx, msgType, ...) invocation in uiclient:
			// msgType MUST statically resolve to one of the allowlisted read-only/intent constants!
			if sel, ok := node.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Call" && len(node.Args) >= 2 {
				if !isAllowlistedIPCMessageExpr(node.Args[1]) {
					errs = append(errs, fmt.Sprintf("%s: uiclient .Call() msgType argument is not in positive read-only allowlist (dynamic/unallowlisted message rejected fail-closed)", fset.Position(node.Args[1].Pos())))
				}
			}
		}
		return true
	})
	errs = append(errs, inspectFile(fset, f, consts)...)
	return errs
}

func runSelfTests() error {
	cases := []struct {
		name        string
		mode        string
		src         string
		wantFailure bool
	}{
		{
			name:        "direct_SendInput",
			mode:        "readonly-ffi",
			src:         `package p; func f() { _ = mod.NewProc("SendInput") }`,
			wantFailure: true,
		},
		{
			name:        "concatenated_SendInput",
			mode:        "readonly-ffi",
			src:         `package p; func f() { _ = mod.NewProc("Send" + "Input") }`,
			wantFailure: true,
		},
		{
			name:        "const_folded_SetFocus",
			mode:        "readonly-ffi",
			src:         `package p; const a = "Set"; const b = "Focus"; func f() { _ = mod.NewProc(a + b) }`,
			wantFailure: true,
		},
		{
			name:        "dynamic_symbol_fail_closed",
			mode:        "readonly-ffi",
			src:         `package p; func f(name string) { _ = mod.NewProc(name) }`,
			wantFailure: true,
		},
		{
			name:        "ffi_lookup_alias_bypass_rejected",
			mode:        "readonly-ffi",
			src:         `package p; func f() { fn := mod.NewProc; _ = fn("GetWindowRect") }`,
			wantFailure: true,
		},
		{
			name:        "local_helper_alias_bypass_rejected",
			mode:        "readonly-ffi",
			src:         `package p; func registerLibFuncSafe(a any, b uintptr, c string) error { return nil }; func f() { fn := registerLibFuncSafe; _ = fn(nil, 0, "CGGetActiveDisplayList") }`,
			wantFailure: true,
		},
		{
			name:        "dynamic_registerLibFuncSafe_in_init_rejected",
			mode:        "readonly-ffi",
			src:         `package p; func (d *s) init(sym string) { _ = registerLibFuncSafe(nil, 0, sym) }`,
			wantFailure: true,
		},
		{
			name:        "unallowlisted_registerLibFuncSafe_in_init_rejected",
			mode:        "readonly-ffi",
			src:         `package p; func (d *s) init() { _ = registerLibFuncSafe(nil, 0, "UnknownSymbol") }`,
			wantFailure: true,
		},
		{
			name:        "unallowlisted_symbol_fail_closed",
			mode:        "readonly-ffi",
			src:         `package p; func f() { _ = mod.NewProc("UnknownProcW") }`,
			wantFailure: true,
		},
		{
			name:        "ax_write_perform_action_rejected",
			mode:        "readonly-ffi",
			src:         `package p; func f() { _ = registerLibFuncSafe(nil, 0, "AXUIElementPerformAction") }`,
			wantFailure: true,
		},
		{
			name:        "ax_write_set_attribute_rejected",
			mode:        "readonly-ffi",
			src:         `package p; func f() { _ = registerLibFuncSafe(nil, 0, "AXUIElementSetAttributeValue") }`,
			wantFailure: true,
		},
		{
			name:        "comment_mentioning_SendInput_allowed",
			mode:        "readonly-ffi",
			src:         `package p; // NEVER call SendInput here` + "\n" + `func f() { _ = mod.NewProc("GetWindowRect") }`,
			wantFailure: false,
		},
		{
			name:        "pure_core_forbids_os_exec",
			mode:        "pure-core",
			src:         `package p; import "os/exec"; func f() { _ = exec.Command("ls") }`,
			wantFailure: true,
		},
		{
			name:        "pure_core_forbids_unsafe",
			mode:        "pure-core",
			src:         `package p; import "unsafe"; func f(x int) uintptr { return unsafe.Sizeof(x) }`,
			wantFailure: true,
		},
		{
			name:        "pure_core_forbids_purego",
			mode:        "pure-core",
			src:         `package p; import "github.com/ebitengine/purego"; func f() { _ = purego.RTLD_LAZY }`,
			wantFailure: true,
		},
		{
			name:        "pure_core_forbids_xsys",
			mode:        "pure-core",
			src:         `package p; import "golang.org/x/sys/windows"; func f() { _ = windows.MAX_PATH }`,
			wantFailure: true,
		},
		{
			name:        "pure_core_allows_stdlib",
			mode:        "pure-core",
			src:         `package p; import "context"; func f(ctx context.Context) error { return ctx.Err() }`,
			wantFailure: false,
		},
		{
			name:        "gate2d_forbids_mygo_shell",
			mode:        "mygo-ui-allowlist",
			src:         `package p; import "github.com/egoist/mygo"; func f() { _ = mygo.Shell }`,
			wantFailure: true,
		},
		{
			name:        "gate2d_forbids_mygo_clipboard",
			mode:        "mygo-ui-allowlist",
			src:         `package p; import m "github.com/egoist/mygo"; func f() { _ = m.Clipboard }`,
			wantFailure: true,
		},
		{
			name:        "gate2d_forbids_permissionflow_accessibility",
			mode:        "mygo-ui-allowlist",
			src:         `package p; import "github.com/egoist/mygo/plugins/permissionflow"; func f() { _ = permissionflow.Accessibility }`,
			wantFailure: true,
		},
		{
			name:        "gate2d_forbids_audiocapture_system_audio_true",
			mode:        "mygo-ui-allowlist",
			src:         `package p; import "github.com/egoist/mygo/plugins/audiocapture"; func f() { _ = audiocapture.Options{SystemAudio: true} }`,
			wantFailure: true,
		},
		{
			name:        "gate2d_forbids_audiocapture_kind_system",
			mode:        "mygo-ui-allowlist",
			src:         `package p; import "github.com/egoist/mygo/plugins/audiocapture"; func f() { _ = audiocapture.KindSystem }`,
			wantFailure: true,
		},
		{
			name:        "gate2d_forbids_unallowlisted_mygo_plugin",
			mode:        "mygo-ui-allowlist",
			src:         `package p; import _ "github.com/egoist/mygo/plugins/automation"`,
			wantFailure: true,
		},
		{
			name:        "gate2d_forbids_os_exec_in_ui",
			mode:        "mygo-ui-allowlist",
			src:         `package p; import "os/exec"; func f() { _ = exec.Command("open") }`,
			wantFailure: true,
		},
		{
			name:        "gate2d_forbids_dot_import_mygo",
			mode:        "mygo-ui-allowlist",
			src:         `package p; import . "github.com/egoist/mygo"; func f() { _ = Shell }`,
			wantFailure: true,
		},
		{
			name:        "gate2d_forbids_assign_system_audio",
			mode:        "mygo-ui-allowlist",
			src:         `package p; import "github.com/egoist/mygo/plugins/audiocapture"; func f() { var o audiocapture.Options; o.SystemAudio = true }`,
			wantFailure: true,
		},
		{
			name:        "gate2d_forbids_positional_audiocapture_options",
			mode:        "mygo-ui-allowlist",
			src:         `package p; import "github.com/egoist/mygo/plugins/audiocapture"; func f() { _ = audiocapture.Options{"", true} }`,
			wantFailure: true,
		},
		{
			name:        "gate2d_allows_approved_mygo_readonly_surface",
			mode:        "mygo-ui-allowlist",
			src:         `package p; import ("github.com/egoist/mygo"; "github.com/egoist/mygo/plugins/audiocapture"; "github.com/egoist/mygo/plugins/permissionflow"); func f() { _ = mygo.Screen; _ = audiocapture.Options{SystemAudio: false}; _ = permissionflow.ScreenRecording }`,
			wantFailure: false,
		},
		{
			name:        "uiclient_forbids_action_proposal_const",
			mode:        "uiclient-readonly",
			src:         `package p; import "github.com/web-casa/divemakeup/internal/ipc"; func f() { _ = ipc.MsgActionProposal }`,
			wantFailure: true,
		},
		{
			name:        "uiclient_forbids_action_result_const",
			mode:        "uiclient-readonly",
			src:         `package p; import "github.com/web-casa/divemakeup/internal/ipc"; func f() { _ = ipc.MsgActionResult }`,
			wantFailure: true,
		},
		{
			name:        "uiclient_forbids_action_result_literal_in_call",
			mode:        "uiclient-readonly",
			src:         `package p; import "github.com/web-casa/divemakeup/internal/ipc"; func f(c *ipc.Client) { _ = c.Call(nil, "action."+"result", nil, nil) }`,
			wantFailure: true,
		},
		{
			name:        "uiclient_forbids_task_create_const",
			mode:        "uiclient-readonly",
			src:         `package p; import "github.com/web-casa/divemakeup/internal/ipc"; func f() { _ = ipc.MsgTaskCreate }`,
			wantFailure: true,
		},
		{
			name:        "uiclient_forbids_unknown_future_msg_const_positive_allowlist",
			mode:        "uiclient-readonly",
			src:         `package p; import "github.com/web-casa/divemakeup/internal/ipc"; func f() { _ = ipc.MsgBrandNewFutureWrite }`,
			wantFailure: true,
		},
		{
			name:        "uiclient_forbids_dynamic_call_msg_type",
			mode:        "uiclient-readonly",
			src:         `package p; import "github.com/web-casa/divemakeup/internal/ipc"; func f(c *ipc.Client, m string) { _ = c.Call(nil, m, nil, nil) }`,
			wantFailure: true,
		},
		{
			name:        "uiclient_forbids_vfs_patch_literal_in_call",
			mode:        "uiclient-readonly",
			src:         `package p; import "github.com/web-casa/divemakeup/internal/ipc"; func f(c *ipc.Client) { _ = c.Call(nil, "vfs."+"patch", nil, nil) }`,
			wantFailure: true,
		},
		{
			name:        "uiclient_forbids_os_remove",
			mode:        "uiclient-readonly",
			src:         `package p; import "os"; func f(p string) { _ = os.Remove(p) }`,
			wantFailure: true,
		},
		{
			name:        "uiclient_forbids_provision_peer",
			mode:        "uiclient-readonly",
			src:         `package p; import "github.com/web-casa/divemakeup/internal/ipc"; func f() { _ = ipc.MsgProvisionPeer }`,
			wantFailure: true,
		},
		{
			name:        "forbids_system_parameters_info_write_action",
			mode:        "readonly-ffi",
			src:         `package p; import "syscall"; var u = syscall.NewLazyDLL("user32.dll"); var spi = u.NewProc("SystemParametersInfoW"); func f() { _, _, _ = spi.Call(0x0014, 0, 0, 0) }`,
			wantFailure: true,
		},
		{
			name:        "forbids_system_parameters_info_dynamic_action",
			mode:        "readonly-ffi",
			src:         `package p; import "syscall"; var u = syscall.NewLazyDLL("user32.dll"); var spi = u.NewProc("SystemParametersInfoW"); func f(a uintptr) { _, _, _ = spi.Call(a, 0, 0, 0) }`,
			wantFailure: true,
		},
		{
			name:        "allows_system_parameters_info_get_screensaver",
			mode:        "readonly-ffi",
			src:         `package p; import "syscall"; var u = syscall.NewLazyDLL("user32.dll"); var spi = u.NewProc("SystemParametersInfoW"); func f(ptr uintptr) { const spiGet = 0x0072; _, _, _ = spi.Call(spiGet, 0, ptr, 0) }`,
			wantFailure: false,
		},
		{
			name:        "pkg_var_after_registerLibFuncSafe_rejected",
			mode:        "readonly-ffi",
			src:         `package p; func registerLibFuncSafe(a any, b uintptr, c string) error { return nil }; var dyn string; var bad = mod.NewProc(dyn)`,
			wantFailure: true,
		},
		{
			name:        "toplevel_closure_after_loadCFStringSymbol_rejected",
			mode:        "readonly-ffi",
			src:         `package p; type s struct{}; func (d *s) loadCFStringSymbol(lib uintptr, symbol string) uintptr { return 0 }; var dyn string; var f = func() { _ = mod.NewProc(dyn) }`,
			wantFailure: true,
		},
		{
			name:        "nested_closure_inside_registerLibFuncSafe_rejected",
			mode:        "readonly-ffi",
			src:         `package p; func registerLibFuncSafe(a any, b uintptr, c string) error { fn := func() { _ = mod.NewProc(c) }; fn(); return nil }`,
			wantFailure: true,
		},
		{
			name:        "readonly_ffi_forbids_os_writefile",
			mode:        "readonly-ffi",
			src:         `package p; import "os"; func f() { _ = os.WriteFile("/tmp/x", nil, 0o600) }`,
			wantFailure: true,
		},
		{
			name:        "readonly_ffi_forbids_os_create_alias",
			mode:        "readonly-ffi",
			src:         `package p; import myos "os"; func f() { _, _ = myos.Create("/tmp/x") }`,
			wantFailure: true,
		},
		{
			name:        "readonly_ffi_forbids_os_dot_import",
			mode:        "readonly-ffi",
			src:         `package p; import . "os"; func f() { _ = Remove("/tmp/x") }`,
			wantFailure: true,
		},
		{
			name:        "readonly_ffi_forbids_xinternatom_zero",
			mode:        "readonly-ffi",
			src:         `package p; type s struct{ xInternAtom func(uintptr, *byte, int32) uintptr }; func (x *s) init(lib uintptr) { _ = registerLibFuncSafe(&x.xInternAtom, lib, "XInternAtom"); _ = x.xInternAtom(0, nil, 0) }`,
			wantFailure: true,
		},
		{
			name:        "readonly_ffi_forbids_xinternatom_dynamic",
			mode:        "readonly-ffi",
			src:         `package p; type s struct{ xInternAtom func(uintptr, *byte, int32) uintptr }; func (x *s) init(lib uintptr, flag int32) { _ = registerLibFuncSafe(&x.xInternAtom, lib, "XInternAtom"); _ = x.xInternAtom(0, nil, flag) }`,
			wantFailure: true,
		},
		{
			name:        "readonly_ffi_allows_xinternatom_one",
			mode:        "readonly-ffi",
			src:         `package p; type s struct{ xInternAtom func(uintptr, *byte, int32) uintptr }; func (x *s) init(lib uintptr) { _ = registerLibFuncSafe(&x.xInternAtom, lib, "XInternAtom"); _ = x.xInternAtom(0, nil, 1) }`,
			wantFailure: false,
		},
		{
			name:        "readonly_ffi_forbids_xgetwindowproperty_delete_one",
			mode:        "readonly-ffi",
			src:         `package p; type s struct{ xGetWindowProperty func(uintptr, uintptr, uintptr, int64, int64, int32, uintptr) int32 }; func (x *s) init(lib uintptr) { _ = registerLibFuncSafe(&x.xGetWindowProperty, lib, "XGetWindowProperty"); _ = x.xGetWindowProperty(0, 0, 0, 0, 1024, 1, 0) }`,
			wantFailure: true,
		},
		{
			name:        "readonly_ffi_forbids_xgetwindowproperty_dynamic_delete",
			mode:        "readonly-ffi",
			src:         `package p; type s struct{ xGetWindowProperty func(uintptr, uintptr, uintptr, int64, int64, int32, uintptr) int32 }; func (x *s) init(lib uintptr, del int32) { _ = registerLibFuncSafe(&x.xGetWindowProperty, lib, "XGetWindowProperty"); _ = x.xGetWindowProperty(0, 0, 0, 0, 1024, del, 0) }`,
			wantFailure: true,
		},
		{
			name:        "readonly_ffi_allows_xgetwindowproperty_delete_zero",
			mode:        "readonly-ffi",
			src:         `package p; type s struct{ xGetWindowProperty func(uintptr, uintptr, uintptr, int64, int64, int32, uintptr) int32 }; func (x *s) init(lib uintptr) { _ = registerLibFuncSafe(&x.xGetWindowProperty, lib, "XGetWindowProperty"); _ = x.xGetWindowProperty(0, 0, 0, 0, 1024, 0, 0) }`,
			wantFailure: false,
		},
		{
			name:        "readonly_ffi_allows_xquerytree",
			mode:        "readonly-ffi",
			src:         `package p; type s struct{ xQueryTree func() int32 }; func (x *s) init(lib uintptr) { _ = registerLibFuncSafe(&x.xQueryTree, lib, "XQueryTree") }`,
			wantFailure: false,
		},
		{
			name:        "uiclient_allows_readonly_messages",
			mode:        "uiclient-readonly",
			src:         `package p; import "github.com/web-casa/divemakeup/internal/ipc"; func f(c *ipc.Client) { _ = c.Call(nil, ipc.MsgUserIntent, nil, nil); _ = c.Call(nil, ipc.MsgTaskList, nil, nil); _ = c.Call(nil, ipc.MsgTaskSteps, nil, nil); _ = c.Call(nil, ipc.MsgVFSRead, nil, nil); _ = c.Call(nil, ipc.MsgEmergencyStop, nil, nil); _ = c.Call(nil, ipc.MsgBrokerStatus, nil, nil); _ = c.Call(nil, ipc.MsgDataClear, nil, nil); _ = c.Call(nil, ipc.MsgCLIBridge, nil, nil) }`,
			wantFailure: false,
		},
	}

	for _, tc := range cases {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, tc.name+".go", tc.src, 0)
		if err != nil {
			return fmt.Errorf("parse fixture %s: %w", tc.name, err)
		}
		consts := make(map[string]string)
		collectStringConsts(f, consts)
		var violations []string
		switch tc.mode {
		case "pure-core":
			violations = inspectPureCoreFile(fset, f, consts)
		case "mygo-ui-allowlist":
			violations = inspectMyGoUIAllowlistFile(fset, f, consts)
		case "uiclient-readonly":
			violations = inspectUIClientReadOnlyFile(fset, f, consts)
		default:
			bindings := newDualUseBindings()
			collectDualUseBindings(f, consts, bindings)
			violations = inspectReadOnlyFFIFile(fset, f, consts, bindings)
		}
		failed := len(violations) > 0
		if failed != tc.wantFailure {
			return fmt.Errorf("fixture %s: got failed=%v (violations=%s), want %v",
				tc.name, failed, strings.Join(violations, "; "), tc.wantFailure)
		}
	}
	return nil
}
