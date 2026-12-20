package ui

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
)

func isStandardTitledWindow(opts mygo.WindowOptions) bool {
	return !opts.Frameless &&
		opts.TitleBarStyle != mygo.TitleBarHidden &&
		opts.TitleBarStyle != mygo.TitleBarHiddenInset
}

func TestWindowOptionsPlatformSafety(t *testing.T) {
	langSig := mygoui.NewSignal(LangEN)
	cases := []struct {
		name string
		opts mygo.WindowOptions
	}{
		{"OnboardingWindowOptions", OnboardingWindowOptions(NewOnboardingUIState(langSig, control.DefaultOnboardingState(), control.PermissionSnapshot{}))},
		{"SettingsWindowOptions", SettingsWindowOptions(NewSettingsState(langSig, config.DefaultConfig(), false, nil))},
		{"ReplayWindowOptions", ReplayWindowOptions(NewReplayUIState(langSig, nil))},
		{"SandboxWindowOptions", SandboxWindowOptions(NewSandboxPreviewState(langSig, nil))},
		{"LiveBarWindowOptions", LiveBarWindowOptions(NewLiveBarState(LangEN, 1))},
		{"QuickInputWindowOptions", QuickInputWindowOptions(NewQuickInputState(LangEN))},
		{"IslandSheetWindowOptions", IslandSheetWindowOptions(NewQuickInputState(LangEN))},
		{"OverlayWindowOptions", OverlayWindowOptions("d1", mygo.Rectangle{X: 0, Y: 0, Width: 1280, Height: 720}, NewOverlayStore(1, false))},
	}

	for _, tc := range cases {
		if isStandardTitledWindow(tc.opts) {
			if tc.opts.Vibrancy != mygo.VibrancyNone {
				t.Errorf("%s: standard titled window must use VibrancyNone, got %v", tc.name, tc.opts.Vibrancy)
			}
			if tc.opts.CornerRadius > 0 {
				t.Errorf("%s: standard titled window must use CornerRadius=0, got %d", tc.name, tc.opts.CornerRadius)
			}
		}
		if tc.opts.Frameless && tc.opts.Transparent && runtime.GOOS == "windows" {
			if tc.opts.Vibrancy != mygo.VibrancyNone {
				t.Errorf("%s: windows frameless transparent window must use VibrancyNone, got %v", tc.name, tc.opts.Vibrancy)
			}
			if tc.opts.CornerRadius != 0 {
				t.Errorf("%s: windows frameless transparent window must use CornerRadius=0, got %d", tc.name, tc.opts.CornerRadius)
			}
		}
	}

	// Permanent cross-OS guarantee against Windows 11 DWM gray Acrylic slab & ghosting.
	if got := PlatformVibrancyForOS("windows", true); got != mygo.VibrancyNone {
		t.Errorf("PlatformVibrancyForOS(windows, true) = %q, want %q", got, mygo.VibrancyNone)
	}
	if got := PlatformFloatingCornerRadius("windows"); got != 0 {
		t.Errorf("PlatformFloatingCornerRadius(windows) = %d, want 0", got)
	}

	// AST scan guards all existing and future mygo.WindowOptions{...} literals.
	scanDirs := []string{".", filepath.Join("..", "..", "cmd", "dive-approval")}
	for _, dir := range scanDirs {
		violations, err := scanWindowOptionsLiteralsInDir(dir)
		if err != nil {
			t.Fatalf("scan %s: %v", dir, err)
		}
		for _, v := range violations {
			t.Errorf("WindowOptions platform safety violation: %s", v)
		}
	}
}

func TestASTWindowOptionsPlatformSafetySelfTest(t *testing.T) {
	cases := []struct {
		name      string
		src       string
		wantCount int
	}{
		{
			name: "bad_titled_vibrancy",
			src: `package p
import "github.com/egoist/mygo"
func f() mygo.WindowOptions {
	return mygo.WindowOptions{Title: "Bad", Vibrancy: mygo.VibrancySidebar}
}`,
			wantCount: 1,
		},
		{
			name: "bad_titled_corner_radius",
			src: `package p
import "github.com/egoist/mygo"
func f() mygo.WindowOptions {
	return mygo.WindowOptions{Title: "Bad", CornerRadius: 12}
}`,
			wantCount: 1,
		},
		{
			name: "bad_explicit_default_titlebar_and_alias",
			src: `package p
import mg "github.com/egoist/mygo"
func f(r int) mg.WindowOptions {
	return mg.WindowOptions{Frameless: false, TitleBarStyle: mg.TitleBarDefault, CornerRadius: int(r)}
}`,
			wantCount: 1,
		},
		{
			name: "ok_standard_titled",
			src: `package p
import "github.com/egoist/mygo"
func f() mygo.WindowOptions {
	return mygo.WindowOptions{Title: "OK", Width: 720, Height: 596}
}`,
			wantCount: 0,
		},
		{
			name: "ok_standard_titled_explicit_zero",
			src: `package p
import "github.com/egoist/mygo"
func f() mygo.WindowOptions {
	return mygo.WindowOptions{Title: "OK", Vibrancy: mygo.VibrancyNone, CornerRadius: 0}
}`,
			wantCount: 0,
		},
		{
			name: "ok_frameless",
			src: `package p
import "github.com/egoist/mygo"
func f() mygo.WindowOptions {
	return mygo.WindowOptions{Frameless: true, Vibrancy: mygo.VibrancyHUDWindow, CornerRadius: 12}
}`,
			wantCount: 0,
		},
		{
			name: "ok_titlebar_hidden",
			src: `package p
import "github.com/egoist/mygo"
func f() mygo.WindowOptions {
	return mygo.WindowOptions{TitleBarStyle: mygo.TitleBarHidden, Vibrancy: mygo.VibrancySidebar, CornerRadius: 12}
}`,
			wantCount: 0,
		},
		{
			name: "ok_titlebar_hidden_inset",
			src: `package p
import "github.com/egoist/mygo"
func f() mygo.WindowOptions {
	return mygo.WindowOptions{TitleBarStyle: mygo.TitleBarHiddenInset, CornerRadius: 10}
}`,
			wantCount: 0,
		},
		{
			name: "bad_frameless_transparent_acrylic",
			src: `package p
import "github.com/egoist/mygo"
func f() mygo.WindowOptions {
	return mygo.WindowOptions{Frameless: true, Transparent: true, Vibrancy: mygo.VibrancyAcrylic}
}`,
			wantCount: 1,
		},
		{
			name: "bad_frameless_transparent_bar_radius",
			src: `package p
import "github.com/egoist/mygo"
func f() mygo.WindowOptions {
	return mygo.WindowOptions{Frameless: true, Transparent: true, Vibrancy: PlatformVibrancyForOS(runtime.GOOS, true), CornerRadius: int(PlatformBarRadius())}
}`,
			wantCount: 1,
		},
		{
			name: "bad_frameless_transparent_literal_radius",
			src: `package p
import "github.com/egoist/mygo"
func f() mygo.WindowOptions {
	return mygo.WindowOptions{Frameless: true, Transparent: true, CornerRadius: 12}
}`,
			wantCount: 1,
		},
		{
			name: "ok_frameless_transparent_platform_helpers",
			src: `package p
import "github.com/egoist/mygo"
func f() mygo.WindowOptions {
	return mygo.WindowOptions{Frameless: true, Transparent: true, Vibrancy: PlatformVibrancyForOS(runtime.GOOS, true), CornerRadius: PlatformFloatingCornerRadius(runtime.GOOS)}
}`,
			wantCount: 0,
		},
	}

	for _, tc := range cases {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, tc.name+".go", tc.src, 0)
		if err != nil {
			t.Fatalf("%s: parse error: %v", tc.name, err)
		}
		got := checkWindowOptionsLiteralsInFile(fset, file)
		if len(got) != tc.wantCount {
			t.Errorf("%s: got %d violations (%v), want %d", tc.name, len(got), got, tc.wantCount)
		}
	}
}

func scanWindowOptionsLiteralsInDir(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	var violations []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		path := filepath.Join(dir, name)
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		violations = append(violations, checkWindowOptionsLiteralsInFile(fset, file)...)
	}
	return violations, nil
}

func mygoImportAliases(file *ast.File) map[string]bool {
	aliases := make(map[string]bool)
	for _, imp := range file.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil || path != "github.com/egoist/mygo" {
			continue
		}
		if imp.Name != nil {
			if imp.Name.Name != "_" && imp.Name.Name != "." {
				aliases[imp.Name.Name] = true
			}
		} else {
			aliases["mygo"] = true
		}
	}
	return aliases
}

func isSelectorFromAliases(expr ast.Expr, aliases map[string]bool, names ...string) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || !aliases[id.Name] {
		return false
	}
	for _, n := range names {
		if sel.Sel.Name == n {
			return true
		}
	}
	return false
}

func isBoolTrueExpr(expr ast.Expr) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == "true"
}

func isZeroIntExpr(expr ast.Expr) bool {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.INT {
		return false
	}
	v, err := strconv.ParseInt(lit.Value, 0, 64)
	return err == nil && v == 0
}

func isAllowedFloatingVibrancyExpr(expr ast.Expr, aliases map[string]bool) bool {
	if isSelectorFromAliases(expr, aliases, "VibrancyNone") {
		return true
	}
	ce, ok := expr.(*ast.CallExpr)
	if !ok || len(ce.Args) != 2 {
		return false
	}
	id, ok := ce.Fun.(*ast.Ident)
	if !ok || id.Name != "PlatformVibrancyForOS" {
		return false
	}
	return isBoolTrueExpr(ce.Args[1])
}

func isAllowedFloatingRadiusExpr(expr ast.Expr) bool {
	if isZeroIntExpr(expr) {
		return true
	}
	ce, ok := expr.(*ast.CallExpr)
	if !ok || len(ce.Args) != 1 {
		return false
	}
	id, ok := ce.Fun.(*ast.Ident)
	return ok && id.Name == "PlatformFloatingCornerRadius"
}

func checkWindowOptionsLiteralsInFile(fset *token.FileSet, file *ast.File) []string {
	aliases := mygoImportAliases(file)
	if len(aliases) == 0 {
		return nil
	}
	var violations []string
	ast.Inspect(file, func(n ast.Node) bool {
		comp, ok := n.(*ast.CompositeLit)
		if !ok || !isSelectorFromAliases(comp.Type, aliases, "WindowOptions") {
			return true
		}
		frameless := false
		transparent := false
		hiddenTitleBar := false
		var badVibrancy ast.Expr
		var badFloatingVibrancy ast.Expr
		var badRadius ast.Expr
		var badFloatingRadius ast.Expr

		for _, elt := range comp.Elts {
			kv, ok := elt.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			key, ok := kv.Key.(*ast.Ident)
			if !ok {
				continue
			}
			switch key.Name {
			case "Frameless":
				frameless = isBoolTrueExpr(kv.Value)
			case "Transparent":
				transparent = isBoolTrueExpr(kv.Value)
			case "TitleBarStyle":
				hiddenTitleBar = isSelectorFromAliases(kv.Value, aliases, "TitleBarHidden", "TitleBarHiddenInset")
			case "Vibrancy":
				if !isSelectorFromAliases(kv.Value, aliases, "VibrancyNone") {
					badVibrancy = kv.Value
				}
				if !isAllowedFloatingVibrancyExpr(kv.Value, aliases) {
					badFloatingVibrancy = kv.Value
				}
			case "CornerRadius":
				if !isZeroIntExpr(kv.Value) {
					badRadius = kv.Value
				}
				if !isAllowedFloatingRadiusExpr(kv.Value) {
					badFloatingRadius = kv.Value
				}
			}
		}

		pos := fset.Position(comp.Pos())
		if !frameless && !hiddenTitleBar {
			if badVibrancy != nil {
				violations = append(violations, fmt.Sprintf("%s: standard titled WindowOptions must not set non-none Vibrancy", pos))
			}
			if badRadius != nil {
				violations = append(violations, fmt.Sprintf("%s: standard titled WindowOptions must not set non-zero CornerRadius", pos))
			}
		} else if frameless && transparent {
			if badFloatingVibrancy != nil {
				violations = append(violations, fmt.Sprintf("%s: frameless transparent WindowOptions must use VibrancyNone or PlatformVibrancyForOS(..., true)", pos))
			}
			if badFloatingRadius != nil {
				violations = append(violations, fmt.Sprintf("%s: frameless transparent WindowOptions must use 0 or PlatformFloatingCornerRadius(...)", pos))
			}
		}
		return true
	})
	return violations
}

func TestASTNoDragWindowWithClickOrPointer(t *testing.T) {
	scanDirs := []string{".", filepath.Join("..", "..", "cmd", "dive-approval")}
	for _, dir := range scanDirs {
		violations, err := scanDragWindowConflictsInDir(dir)
		if err != nil {
			t.Fatalf("scan %s: %v", dir, err)
		}
		for _, v := range violations {
			t.Errorf("DragWindow conflict violation: %s", v)
		}
	}
}

func TestASTNoDragWindowWithClickOrPointerSelfTest(t *testing.T) {
	cases := []struct {
		name      string
		src       string
		wantCount int
	}{
		{
			name: "chain_drag_then_onclick",
			src: `package p
func f() {
	ui.Row().DragWindow().Style(1).Label("x").OnClick(func() {})
}`,
			wantCount: 1,
		},
		{
			name: "chain_onclick_then_drag",
			src: `package p
func f() {
	ui.Row().OnClick(func() {}).DragWindow()
}`,
			wantCount: 1,
		},
		{
			name: "chain_drag_then_onpointer",
			src: `package p
func f() {
	ui.Row().DragWindow().Style(1).OnPointer(func(e int) {})
}`,
			wantCount: 1,
		},
		{
			name: "chain_onpointer_then_drag_with_children",
			src: `package p
func f() {
	ui.Row().OnPointer(func(e int) {}).DragWindow().Children(func() {})
}`,
			wantCount: 1,
		},
		{
			name: "var_drag_then_onclick",
			src: `package p
func f() {
	el := ui.Row()
	el.DragWindow()
	el.OnClick(func() {})
}`,
			wantCount: 1,
		},
		{
			name: "var_chain_drag_then_reassign_then_onpointer",
			src: `package p
func f() {
	el := ui.Row().DragWindow()
	el = el.Style(1)
	el.OnPointer(func(e int) {})
}`,
			wantCount: 1,
		},
		{
			name: "var_alias_drag_and_onclick",
			src: `package p
func f() {
	a := ui.Row()
	b := a
	a.DragWindow()
	b.OnClick(func() {})
}`,
			wantCount: 1,
		},
		{
			name: "var_captured_in_closure",
			src: `package p
func f() {
	el := ui.Row().DragWindow()
	run(func() {
		el.OnClick(func() {})
	})
}`,
			wantCount: 1,
		},
		{
			name: "ok_drag_parent_with_clickable_child",
			src: `package p
func f() {
	ui.Row().DragWindow().Style(1).Children(func() {
		ui.Row().OnClick(func() {})
	})
}`,
			wantCount: 0,
		},
		{
			name: "ok_sibling_elements",
			src: `package p
func f() {
	ui.Row().DragWindow()
	ui.Row().OnClick(func() {})
	ui.Row().OnPointer(func(e int) {})
}`,
			wantCount: 0,
		},
		{
			name: "ok_reassigned_to_fresh_element",
			src: `package p
func f() {
	el := ui.Row().DragWindow()
	_ = el
	el = ui.Button("ok").OnClick(func() {})
	_ = el
}`,
			wantCount: 0,
		},
		{
			name: "ok_shadowed_in_inner_scope",
			src: `package p
func f() {
	el := ui.Row().DragWindow()
	_ = el
	{
		el := ui.Button("ok").OnClick(func() {})
		_ = el
	}
}`,
			wantCount: 0,
		},
		{
			name: "ok_separate_functions_same_var_name",
			src: `package p
func f1() {
	el := ui.Row().DragWindow()
	_ = el
}
func f2() {
	el := ui.Row().OnClick(func() {})
	_ = el
}`,
			wantCount: 0,
		},
	}

	for _, tc := range cases {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, tc.name+".go", tc.src, 0)
		if err != nil {
			t.Fatalf("%s: parse error: %v", tc.name, err)
		}
		got := checkDragWindowConflictsInFile(fset, file)
		if len(got) != tc.wantCount {
			t.Errorf("%s: got %d violations (%v), want %d", tc.name, len(got), got, tc.wantCount)
		}
	}
}

func scanDragWindowConflictsInDir(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	var violations []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		path := filepath.Join(dir, name)
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		violations = append(violations, checkDragWindowConflictsInFile(fset, file)...)
	}
	return violations, nil
}

type elemUsage struct {
	dragPos     token.Pos
	interactPos token.Pos
	interactMtd string
	reported    bool
}

type dragScope struct {
	parent *dragScope
	vars   map[string]*elemUsage
}

func (sc *dragScope) lookup(name string) *elemUsage {
	for cur := sc; cur != nil; cur = cur.parent {
		if u, ok := cur.vars[name]; ok {
			return u
		}
	}
	return nil
}

func (sc *dragScope) define(name string, u *elemUsage) {
	if sc.vars == nil {
		sc.vars = make(map[string]*elemUsage)
	}
	sc.vars[name] = u
}

func (sc *dragScope) assign(name string, u *elemUsage) {
	for cur := sc; cur != nil; cur = cur.parent {
		if _, ok := cur.vars[name]; ok {
			cur.vars[name] = u
			return
		}
	}
}

type dragConflictChecker struct {
	fset       *token.FileSet
	violations []string
}

func (c *dragConflictChecker) record(u *elemUsage, method string, pos token.Pos) {
	switch method {
	case "DragWindow":
		if !u.dragPos.IsValid() {
			u.dragPos = pos
		}
	case "OnClick", "OnPointer":
		if !u.interactPos.IsValid() {
			u.interactPos = pos
			u.interactMtd = method
		}
	}
}

func (c *dragConflictChecker) maybeReport(u *elemUsage, label string) {
	if u.reported || !u.dragPos.IsValid() || !u.interactPos.IsValid() {
		return
	}
	u.reported = true
	c.violations = append(c.violations, fmt.Sprintf(
		"%s: %s combines DragWindow (%s) with %s (%s)",
		c.fset.Position(u.dragPos), label, c.fset.Position(u.dragPos),
		u.interactMtd, c.fset.Position(u.interactPos),
	))
}

func (c *dragConflictChecker) analyzeCallChain(call *ast.CallExpr, sc *dragScope) *elemUsage {
	type step struct {
		name string
		pos  token.Pos
		args []ast.Expr
	}
	var steps []step
	var cur ast.Expr = call
	for {
		ce, ok := cur.(*ast.CallExpr)
		if !ok {
			break
		}
		sel, ok := ce.Fun.(*ast.SelectorExpr)
		if !ok {
			// Head call (e.g. ui.Row(...)); walk its args separately and stop.
			for _, arg := range ce.Args {
				c.walkExpr(arg, sc)
			}
			cur = nil
			break
		}
		steps = append(steps, step{name: sel.Sel.Name, pos: sel.Sel.Pos(), args: ce.Args})
		cur = sel.X
	}

	var u *elemUsage
	var rootName string
	if id, ok := cur.(*ast.Ident); ok {
		if existing := sc.lookup(id.Name); existing != nil {
			u = existing
			rootName = id.Name
		}
	} else if cur != nil {
		c.walkExpr(cur, sc)
	}
	if u == nil {
		u = &elemUsage{}
	}

	// Process chain calls from base to outermost, and walk each call's arguments
	// independently so child closures inside .Children(...) stay isolated.
	for i := len(steps) - 1; i >= 0; i-- {
		st := steps[i]
		c.record(u, st.name, st.pos)
		for _, arg := range st.args {
			c.walkExpr(arg, sc)
		}
	}
	if rootName != "" {
		c.maybeReport(u, fmt.Sprintf("variable %q", rootName))
	} else {
		c.maybeReport(u, "expression chain")
	}
	return u
}

func (c *dragConflictChecker) walkExpr(expr ast.Expr, sc *dragScope) *elemUsage {
	if expr == nil {
		return nil
	}
	switch e := expr.(type) {
	case *ast.CallExpr:
		if _, ok := e.Fun.(*ast.SelectorExpr); ok {
			return c.analyzeCallChain(e, sc)
		}
		c.walkExpr(e.Fun, sc)
		for _, arg := range e.Args {
			c.walkExpr(arg, sc)
		}
		return nil
	case *ast.Ident:
		return sc.lookup(e.Name)
	case *ast.FuncLit:
		inner := &dragScope{parent: sc}
		c.walkBlock(e.Body, inner)
		return nil
	case *ast.ParenExpr:
		return c.walkExpr(e.X, sc)
	case *ast.UnaryExpr:
		c.walkExpr(e.X, sc)
	case *ast.BinaryExpr:
		c.walkExpr(e.X, sc)
		c.walkExpr(e.Y, sc)
	case *ast.CompositeLit:
		for _, elt := range e.Elts {
			c.walkExpr(elt, sc)
		}
	case *ast.KeyValueExpr:
		c.walkExpr(e.Key, sc)
		c.walkExpr(e.Value, sc)
	case *ast.IndexExpr:
		c.walkExpr(e.X, sc)
		c.walkExpr(e.Index, sc)
	case *ast.SliceExpr:
		c.walkExpr(e.X, sc)
		c.walkExpr(e.Low, sc)
		c.walkExpr(e.High, sc)
		c.walkExpr(e.Max, sc)
	case *ast.TypeAssertExpr:
		c.walkExpr(e.X, sc)
	case *ast.StarExpr:
		c.walkExpr(e.X, sc)
	case *ast.SelectorExpr:
		c.walkExpr(e.X, sc)
	}
	return nil
}

func (c *dragConflictChecker) walkAssign(stmt *ast.AssignStmt, sc *dragScope) {
	for i, lhs := range stmt.Lhs {
		var rhs ast.Expr
		if i < len(stmt.Rhs) {
			rhs = stmt.Rhs[i]
		}
		var tracked *elemUsage
		if rhs != nil {
			tracked = c.walkExpr(rhs, sc)
		}
		id, ok := lhs.(*ast.Ident)
		if !ok || id.Name == "_" {
			continue
		}
		if tracked == nil {
			tracked = &elemUsage{}
		}
		if stmt.Tok == token.DEFINE {
			sc.define(id.Name, tracked)
		} else if stmt.Tok == token.ASSIGN {
			sc.assign(id.Name, tracked)
		}
	}
	for i := len(stmt.Lhs); i < len(stmt.Rhs); i++ {
		c.walkExpr(stmt.Rhs[i], sc)
	}
}

func (c *dragConflictChecker) walkStmt(stmt ast.Stmt, sc *dragScope) {
	if stmt == nil {
		return
	}
	switch st := stmt.(type) {
	case *ast.BlockStmt:
		c.walkBlock(st, &dragScope{parent: sc})
	case *ast.ExprStmt:
		c.walkExpr(st.X, sc)
	case *ast.AssignStmt:
		c.walkAssign(st, sc)
	case *ast.DeclStmt:
		gd, ok := st.Decl.(*ast.GenDecl)
		if !ok {
			return
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				var tracked *elemUsage
				if i < len(vs.Values) {
					tracked = c.walkExpr(vs.Values[i], sc)
				}
				if name.Name != "_" {
					if tracked == nil {
						tracked = &elemUsage{}
					}
					sc.define(name.Name, tracked)
				}
			}
			for i := len(vs.Names); i < len(vs.Values); i++ {
				c.walkExpr(vs.Values[i], sc)
			}
		}
	case *ast.IfStmt:
		inner := &dragScope{parent: sc}
		c.walkStmt(st.Init, inner)
		c.walkExpr(st.Cond, inner)
		c.walkBlock(st.Body, &dragScope{parent: inner})
		c.walkStmt(st.Else, inner)
	case *ast.ForStmt:
		inner := &dragScope{parent: sc}
		c.walkStmt(st.Init, inner)
		c.walkExpr(st.Cond, inner)
		c.walkStmt(st.Post, inner)
		c.walkBlock(st.Body, &dragScope{parent: inner})
	case *ast.RangeStmt:
		inner := &dragScope{parent: sc}
		c.walkExpr(st.X, inner)
		c.walkBlock(st.Body, &dragScope{parent: inner})
	case *ast.SwitchStmt:
		inner := &dragScope{parent: sc}
		c.walkStmt(st.Init, inner)
		c.walkExpr(st.Tag, inner)
		c.walkBlock(st.Body, inner)
	case *ast.TypeSwitchStmt:
		inner := &dragScope{parent: sc}
		c.walkStmt(st.Init, inner)
		c.walkStmt(st.Assign, inner)
		c.walkBlock(st.Body, inner)
	case *ast.CaseClause:
		for _, e := range st.List {
			c.walkExpr(e, sc)
		}
		inner := &dragScope{parent: sc}
		for _, s := range st.Body {
			c.walkStmt(s, inner)
		}
	case *ast.SelectStmt:
		c.walkBlock(st.Body, sc)
	case *ast.CommClause:
		inner := &dragScope{parent: sc}
		c.walkStmt(st.Comm, inner)
		for _, s := range st.Body {
			c.walkStmt(s, inner)
		}
	case *ast.ReturnStmt:
		for _, r := range st.Results {
			c.walkExpr(r, sc)
		}
	case *ast.GoStmt:
		c.walkExpr(st.Call, sc)
	case *ast.DeferStmt:
		c.walkExpr(st.Call, sc)
	case *ast.SendStmt:
		c.walkExpr(st.Chan, sc)
		c.walkExpr(st.Value, sc)
	case *ast.LabeledStmt:
		c.walkStmt(st.Stmt, sc)
	}
}

func (c *dragConflictChecker) walkBlock(block *ast.BlockStmt, sc *dragScope) {
	if block == nil {
		return
	}
	for _, stmt := range block.List {
		c.walkStmt(stmt, sc)
	}
}

func checkDragWindowConflictsInFile(fset *token.FileSet, file *ast.File) []string {
	c := &dragConflictChecker{fset: fset}
	for _, decl := range file.Decls {
		if fd, ok := decl.(*ast.FuncDecl); ok && fd.Body != nil {
			c.walkBlock(fd.Body, &dragScope{})
		}
	}
	return c.violations
}
