package ui

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
)

// all8GateLangs lists every concrete UI language required by the bidirectional i18n gate.
var all8GateLangs = []Language{
	LangZH, LangZHTW, LangEN, LangJA, LangDE, LangKO, LangES, LangFR,
}

// nonHanGateLangs lists languages where any Han (CJK ideograph) rune is strictly forbidden.
// Japanese (LangJA) legitimately uses Kanji and is intentionally excluded.
var nonHanGateLangs = []Language{
	LangEN, LangDE, LangKO, LangES, LangFR,
}

// defaultRegionHelperWhitelist lists the ONLY functions permitted to inspect LangZH/LangZHTW
// for regional default platform selection (not UI copy branching).
var defaultRegionHelperWhitelist = map[string]bool{
	"defaultMultiPlatform":     true,
	"defaultSingleAPIPlatform": true,
	"defaultPrimaryPlatform":   true,
}

// englishProperNounWhitelist holds minimal canonical brand/product/protocol terms that
// legitimately contain 4+ consecutive Latin words even inside Chinese (zh/zh-TW) UI strings.
var englishProperNounWhitelist = []string{
	"Dive Makeup",
	"Google AI Studio",
	"Alibaba Cloud Bailian",
	"Vercel AI Gateway",
	"Visual Studio Code",
	"Proxmox VE Web UI",
	"Model Context Protocol",
	"Screen Recording",
	"Command Prompt",
	"LM Studio",
	"Claude Code",
	"WordPress Permalink SSL Check",
	"GitHub Desktop",
	"Cloudflare Dashboard",
	"DaVinci Resolve",
	"OBS Studio",
	"Docker Desktop",
	"Microsoft Excel",
	"Adobe Photoshop",
	"Google Gemini",
	"Apple Silicon",
	"Apple Shortcuts",
	"Windows PowerShell",
	"OpenAI Compatible",
	"OpenAI Realtime",
	"Gemini Live",
	"Realtime Voice",
	"Keychain Access",
	"Privacy & Security",
	"SenseVoice-Small",
	"SenseVoiceSmall",
	"sherpa-onnx",
	"FunASR",
	"FunASR Model License",
	"Antigravity",
}

// nativeLanguageEndonyms are intentionally rendered in their native script inside language pickers
// regardless of the active UI language (e.g., "简体中文" appears in the English Settings language selector).
var nativeLanguageEndonyms = []string{
	"简体中文",
	"繁體中文",
	"日本語",
	"한국어",
}

var (
	urlTokenRe        = regexp.MustCompile(`https?://\S+`)
	englishWordRunRe  = regexp.MustCompile(`\b[A-Za-z]{2,}(?:[\s'’]+[A-Za-z]{2,}){3,}\b`)
	english3WordRunRe = regexp.MustCompile(`\b[A-Za-z]{2,}(?:\s+[A-Za-z]{2,}){2,}\b`)
)

type binaryBranchFinding struct {
	file   string
	line   int
	reason string
}

func scanFileForChineseBinaryBranch(fset *token.FileSet, file *ast.File, relPath string) []binaryBranchFinding {
	var findings []binaryBranchFinding
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.FuncDecl:
			name := node.Name.Name
			if strings.Contains(strings.ToLower(name), "ischinese") {
				pos := fset.Position(node.Pos())
				findings = append(findings, binaryBranchFinding{
					file:   relPath,
					line:   pos.Line,
					reason: fmt.Sprintf("forbidden helper definition %q (contains isChinese)", name),
				})
			}
			// Skip inspecting body of strictly whitelisted region-default platform helpers.
			if defaultRegionHelperWhitelist[name] {
				return false
			}
		case *ast.CallExpr:
			var callee string
			switch fn := node.Fun.(type) {
			case *ast.Ident:
				callee = fn.Name
			case *ast.SelectorExpr:
				callee = fn.Sel.Name
			}
			if callee != "" && strings.Contains(strings.ToLower(callee), "ischinese") {
				pos := fset.Position(node.Pos())
				findings = append(findings, binaryBranchFinding{
					file:   relPath,
					line:   pos.Line,
					reason: fmt.Sprintf("forbidden call to %q (contains isChinese)", callee),
				})
			}
		case *ast.BinaryExpr:
			if node.Op == token.EQL || node.Op == token.NEQ {
				if isLangZHIdent(node.X) || isLangZHIdent(node.Y) {
					pos := fset.Position(node.Pos())
					findings = append(findings, binaryBranchFinding{
						file:   relPath,
						line:   pos.Line,
						reason: fmt.Sprintf("forbidden boolean comparison with %s", exprIdentName(node.X, node.Y)),
					})
				}
			}
		}
		return true
	})
	return findings
}

func isLangZHIdent(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	return ident.Name == "LangZH" || ident.Name == "LangZHTW"
}

func exprIdentName(x, y ast.Expr) string {
	if isLangZHIdent(x) {
		return x.(*ast.Ident).Name
	}
	if isLangZHIdent(y) {
		return y.(*ast.Ident).Name
	}
	return "LangZH/LangZHTW"
}

func parseNonTestUIFiles(t *testing.T) (*token.FileSet, map[string]*ast.File) {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read internal/ui dir: %v", err)
	}
	fset := token.NewFileSet()
	files := make(map[string]*ast.File)
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		files[name] = f
	}
	return fset, files
}

// Gate 1: Ban isChinese* helpers and LangZH/LangZHTW boolean copy branching in internal/ui.
func TestI18nGate_NoChineseBinaryBranchInUI(t *testing.T) {
	// Self-test positive and negative cases for the AST detector first.
	selfTests := []struct {
		name       string
		src        string
		wantCaught bool
	}{
		{
			name:       "catches_isChineseOnbLang_call",
			src:        `package ui; func f(l Language) string { if isChineseOnbLang(l) { return "a" }; return "b" }`,
			wantCaught: true,
		},
		{
			name:       "catches_LangZH_boolean_or",
			src:        `package ui; func f(lang Language) bool { isZH := lang == LangZH || lang == LangZHTW; return isZH }`,
			wantCaught: true,
		},
		{
			name:       "catches_isChinese_func_def",
			src:        `package ui; func isChineseHelper(l Language) bool { return l == LangEN }`,
			wantCaught: true,
		},
		{
			name: "allows_8_locale_switch",
			src: `package ui; func f(lang Language) string {
				switch lang {
				case LangZH: return "a"
				case LangZHTW: return "b"
				case LangEN: return "c"
				case LangJA: return "d"
				case LangDE: return "e"
				case LangKO: return "f"
				case LangES: return "g"
				default: return "h"
				}
			}`,
			wantCaught: false,
		},
		{
			name: "allows_whitelisted_defaultMultiPlatform",
			src: `package ui; func defaultMultiPlatform(lang Language) string {
				if lang == LangZH || lang == LangZHTW { return "bailian" }
				return "openrouter"
			}`,
			wantCaught: false,
		},
	}
	for _, tc := range selfTests {
		fset := token.NewFileSet()
		af, err := parser.ParseFile(fset, tc.name+".go", tc.src, 0)
		if err != nil {
			t.Fatalf("self-test %s parse error: %v", tc.name, err)
		}
		got := scanFileForChineseBinaryBranch(fset, af, tc.name+".go")
		if tc.wantCaught && len(got) == 0 {
			t.Fatalf("self-test %s: expected violation to be caught, got none", tc.name)
		}
		if !tc.wantCaught && len(got) > 0 {
			t.Fatalf("self-test %s: unexpected violation(s): %+v", tc.name, got)
		}
	}

	fset, files := parseNonTestUIFiles(t)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	var allFindings []binaryBranchFinding
	for _, name := range names {
		allFindings = append(allFindings, scanFileForChineseBinaryBranch(fset, files[name], name)...)
	}
	if len(allFindings) > 0 {
		var b strings.Builder
		fmt.Fprintf(&b, "found %d forbidden isChinese/LangZH binary branch(es) in internal/ui:\n", len(allFindings))
		for _, f := range allFindings {
			fmt.Fprintf(&b, "  - %s:%d: %s\n", f.file, f.line, f.reason)
		}
		t.Fatal(b.String())
	}
}

func locale8Field(l locale8, lang Language) string {
	switch lang {
	case LangZH:
		return l.zh
	case LangZHTW:
		return l.tw
	case LangEN:
		return l.en
	case LangJA:
		return l.ja
	case LangDE:
		return l.de
	case LangKO:
		return l.ko
	case LangES:
		return l.es
	case LangFR:
		return l.fr
	default:
		return ""
	}
}

// extractModelsV042Dict parses the local `dict := map[string]locale8{...}` literal inside modelsV042Label.
func extractModelsV042Dict(t *testing.T, fset *token.FileSet, files map[string]*ast.File) map[string]locale8 {
	t.Helper()
	af, ok := files["settings_models_v042.go"]
	if !ok {
		t.Fatal("settings_models_v042.go not found")
	}
	out := make(map[string]locale8)
	found := false
	ast.Inspect(af, func(n ast.Node) bool {
		fn, ok := n.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "modelsV042Label" {
			return true
		}
		ast.Inspect(fn.Body, func(bn ast.Node) bool {
			assign, ok := bn.(*ast.AssignStmt)
			if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
				return true
			}
			ident, ok := assign.Lhs[0].(*ast.Ident)
			if !ok || ident.Name != "dict" {
				return true
			}
			comp, ok := assign.Rhs[0].(*ast.CompositeLit)
			if !ok {
				return true
			}
			found = true
			for _, elt := range comp.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				keyLit, ok := kv.Key.(*ast.BasicLit)
				if !ok || keyLit.Kind != token.STRING {
					continue
				}
				key, err := strconv.Unquote(keyLit.Value)
				if err != nil {
					t.Fatalf("unquote modelsV042 key %s: %v", keyLit.Value, err)
				}
				valComp, ok := kv.Value.(*ast.CompositeLit)
				if !ok {
					continue
				}
				var loc locale8
				for _, fElt := range valComp.Elts {
					fkv, ok := fElt.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					fi, ok := fkv.Key.(*ast.Ident)
					fv, ok2 := fkv.Value.(*ast.BasicLit)
					if !ok || !ok2 || fv.Kind != token.STRING {
						continue
					}
					s, err := strconv.Unquote(fv.Value)
					if err != nil {
						t.Fatalf("unquote modelsV042 value for %s.%s: %v", key, fi.Name, err)
					}
					switch fi.Name {
					case "zh":
						loc.zh = s
					case "tw":
						loc.tw = s
					case "en":
						loc.en = s
					case "ja":
						loc.ja = s
					case "de":
						loc.de = s
					case "ko":
						loc.ko = s
					case "es":
						loc.es = s
					case "fr":
						loc.fr = s
					}
				}
				out[key] = loc
			}
			return false
		})
		return false
	})
	if !found || len(out) == 0 {
		t.Fatal("failed to locate local dict in modelsV042Label (settings_models_v042.go)")
	}
	return out
}

func assertStructStringsComplete(t *testing.T, structName string, lang Language, v any) {
	t.Helper()
	rv := reflect.ValueOf(v)
	rt := rv.Type()
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		if !f.IsExported() || f.Type.Kind() != reflect.String {
			continue
		}
		val := strings.TrimSpace(rv.Field(i).String())
		if val == "" {
			t.Errorf("%s[%s].%s is empty", structName, lang, f.Name)
		}
	}
}

func assertLocale8DictComplete(t *testing.T, dictName string, dict map[string]locale8) {
	t.Helper()
	if len(dict) == 0 {
		t.Fatalf("%s is empty", dictName)
	}
	for key, loc := range dict {
		for _, lang := range all8GateLangs {
			if strings.TrimSpace(locale8Field(loc, lang)) == "" {
				t.Errorf("%s[%q][%s] is empty", dictName, key, lang)
			}
		}
	}
}

// Gate 2: Every 8-language struct/dictionary is 100% populated, and every literal label key used in code exists.
func TestI18nGate_AllDictionariesCompleteAndUsedKeysExist(t *testing.T) {
	fset, files := parseNonTestUIFiles(t)
	modelsV042Dict := extractModelsV042Dict(t, fset, files)

	// 2a. Verify completeness across all 8 languages.
	for _, lang := range all8GateLangs {
		assertStructStringsComplete(t, "Copy", lang, copyFor(lang))
		assertStructStringsComplete(t, "v070Copy", lang, v070For(lang))
	}
	assertLocale8DictComplete(t, "skillsI18nDict", skillsI18nDict)
	assertLocale8DictComplete(t, "v050Dict", v050Dict)
	assertLocale8DictComplete(t, "modelsV042Dict", modelsV042Dict)
	assertLocale8DictComplete(t, "v071I18nDict", v071I18nDict)
	assertLocale8DictComplete(t, "v0710I18nDict", v0710I18nDict)
	assertLocale8DictComplete(t, "v0711I18nDict", v0711I18nDict)
	assertLocale8DictComplete(t, "v0712I18nDict", v0712I18nDict)
	assertLocale8DictComplete(t, "sandboxTargetI18nDict", sandboxTargetI18nDict)

	if len(activatedRoleI18nDict) == 0 {
		t.Fatal("activatedRoleI18nDict is empty")
	}
	for code, loc := range activatedRoleI18nDict {
		for _, lang := range all8GateLangs {
			if strings.TrimSpace(locale8Field(loc, lang)) == "" {
				t.Errorf("activatedRoleI18nDict[%q][%s] is empty", code, lang)
			}
		}
	}

	if len(officialSkillsCatalogI18n) == 0 {
		t.Fatal("officialSkillsCatalogI18n is empty")
	}
	for slug, entry := range officialSkillsCatalogI18n {
		for _, lang := range all8GateLangs {
			if strings.TrimSpace(locale8Field(entry.Title, lang)) == "" {
				t.Errorf("officialSkillsCatalogI18n[%q].Title[%s] is empty", slug, lang)
			}
			if strings.TrimSpace(locale8Field(entry.Description, lang)) == "" {
				t.Errorf("officialSkillsCatalogI18n[%q].Description[%s] is empty", slug, lang)
			}
		}
	}

	// 2b. Verify every literal key passed to skillsLabel / v050Label / modelsV042Label / v071Label exists.
	lookupKeyExists := func(fnName, key string) bool {
		switch fnName {
		case "skillsLabel":
			_, ok := skillsI18nDict[key]
			return ok
		case "v050Label":
			_, ok := v050Dict[key]
			return ok
		case "modelsV042Label":
			if _, ok := v050Dict[key]; ok {
				return true
			}
			_, ok := modelsV042Dict[key]
			return ok
		case "v071Label":
			_, ok := v071I18nDict[key]
			return ok
		case "v0710Label":
			_, ok := v0710I18nDict[key]
			return ok
		case "v0711Label":
			_, ok := v0711I18nDict[key]
			return ok
		case "v0712Label":
			_, ok := v0712I18nDict[key]
			return ok
		default:
			return true
		}
	}

	checkedRefs := 0
	for name, af := range files {
		ast.Inspect(af, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}
			ident, ok := call.Fun.(*ast.Ident)
			if !ok {
				return true
			}
			switch ident.Name {
			case "skillsLabel", "v050Label", "modelsV042Label", "v071Label", "v0710Label", "v0711Label":
			default:
				return true
			}
			lit, ok := call.Args[1].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			key, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			checkedRefs++
			if !lookupKeyExists(ident.Name, key) {
				pos := fset.Position(call.Pos())
				t.Errorf("%s:%d: %s referenced missing key %q", name, pos.Line, ident.Name, key)
			}
			return true
		})
	}
	if checkedRefs == 0 {
		t.Fatal("expected AST scan to inspect label call references, found 0")
	}
	t.Logf("verified %d literal label key references across internal/ui", checkedRefs)
}

func stripWhitelistedTerms(s string, terms []string) string {
	out := s
	for _, term := range terms {
		out = strings.ReplaceAll(out, term, " ")
	}
	return out
}

func findNonWhitelistedEnglishLeak(s string) string {
	cleaned := urlTokenRe.ReplaceAllString(s, " ")
	cleaned = stripWhitelistedTerms(cleaned, englishProperNounWhitelist)
	if m := englishWordRunRe.FindString(cleaned); m != "" {
		return m
	}
	return ""
}

func isNonHanLang(lang Language) bool {
	for _, l := range nonHanGateLangs {
		if lang == l {
			return true
		}
	}
	return false
}

// Gate 3: Bidirectional script integrity (respecting Japanese Kanji!) + English leak check + soft review log.
func TestI18nGate_BiDirectionalScriptAndEnglishLeak(t *testing.T) {
	// Self-test English leak detector (catches prose sentences; skips URLs, kebab model IDs, markers).
	if leak := findNonWhitelistedEnglishLeak("请先点击 Click here to open settings 打开"); leak == "" {
		t.Fatal("self-test: expected English prose leak to be caught")
	}
	for _, benign := range []string{
		"M0-SELF-POLLUTION-MARKER",
		"https://github.com/web-casa/divemakeup",
		"主模型（deepseek-flash / deepseek-v4-pro）",
		"请先运行 ollama pull qwen3-vl:4b 后刷新。",
	} {
		if leak := findNonWhitelistedEnglishLeak(benign); leak != "" {
			t.Fatalf("self-test: unexpected false positive %q for %q", leak, benign)
		}
	}

	fset, files := parseNonTestUIFiles(t)
	modelsV042Dict := extractModelsV042Dict(t, fset, files)

	var softReview []string

	checkString := func(ctx string, lang Language, val string, enRef string) {
		if isNonHanLang(lang) && containsHan(val) {
			t.Errorf("%s[%s] contains forbidden Han character: %q", ctx, lang, val)
		}
		if lang == LangZH || lang == LangZHTW {
			if leak := findNonWhitelistedEnglishLeak(val); leak != "" {
				t.Errorf("%s[%s] has untranslated >=4-word English run %q in %q", ctx, lang, leak, val)
			}
		}
		if (lang == LangDE || lang == LangES || lang == LangFR) && enRef != "" && val == enRef {
			cleaned := stripWhitelistedTerms(val, englishProperNounWhitelist)
			if english3WordRunRe.MatchString(cleaned) {
				softReview = append(softReview, fmt.Sprintf("%s[%s] == en: %q", ctx, lang, val))
			}
		}
	}

	checkStruct := func(name string, get func(Language) any) {
		enVal := reflect.ValueOf(get(LangEN))
		enType := enVal.Type()
		for _, lang := range all8GateLangs {
			rv := reflect.ValueOf(get(lang))
			for i := 0; i < enType.NumField(); i++ {
				f := enType.Field(i)
				if !f.IsExported() || f.Type.Kind() != reflect.String {
					continue
				}
				checkString(name+"."+f.Name, lang, rv.Field(i).String(), enVal.Field(i).String())
			}
		}
	}

	checkStruct("Copy", func(l Language) any { return copyFor(l) })
	checkStruct("v070Copy", func(l Language) any { return v070For(l) })

	checkLocale8Map := func(name string, m map[string]locale8) {
		for key, loc := range m {
			for _, lang := range all8GateLangs {
				checkString(fmt.Sprintf("%s[%q]", name, key), lang, locale8Field(loc, lang), loc.en)
			}
		}
	}

	checkLocale8Map("skillsI18nDict", skillsI18nDict)
	checkLocale8Map("v050Dict", v050Dict)
	checkLocale8Map("modelsV042Dict", modelsV042Dict)
	checkLocale8Map("v071I18nDict", v071I18nDict)
	checkLocale8Map("v0710I18nDict", v0710I18nDict)
	checkLocale8Map("v0711I18nDict", v0711I18nDict)
	checkLocale8Map("v0712I18nDict", v0712I18nDict)
	checkLocale8Map("sandboxTargetI18nDict", sandboxTargetI18nDict)

	for code, loc := range activatedRoleI18nDict {
		for _, lang := range all8GateLangs {
			checkString(fmt.Sprintf("activatedRoleI18nDict[%q]", code), lang, locale8Field(loc, lang), loc.en)
		}
	}
	for slug, entry := range officialSkillsCatalogI18n {
		for _, lang := range all8GateLangs {
			checkString(fmt.Sprintf("officialSkillsCatalogI18n[%q].Title", slug), lang, locale8Field(entry.Title, lang), entry.Title.en)
			checkString(fmt.Sprintf("officialSkillsCatalogI18n[%q].Description", slug), lang, locale8Field(entry.Description, lang), entry.Description.en)
		}
	}

	if len(softReview) > 0 {
		sort.Strings(softReview)
		t.Logf("soft review: %d de/es/fr string(s) (>=3 words) identical to en:", len(softReview))
		for _, item := range softReview {
			t.Logf("  [review] %s", item)
		}
	}
}

func parseSkillFrontmatterName(t *testing.T, skillMDPath string) string {
	t.Helper()
	raw, err := os.ReadFile(skillMDPath)
	if err != nil {
		t.Fatalf("read %s: %v", skillMDPath, err)
	}
	lines := strings.Split(string(raw), "\n")
	inFM := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "---" {
			if !inFM {
				inFM = true
				continue
			}
			break
		}
		if inFM && strings.HasPrefix(trimmed, "name:") {
			val := strings.TrimSpace(strings.TrimPrefix(trimmed, "name:"))
			val = strings.Trim(val, `"'`)
			return val
		}
	}
	t.Fatalf("missing frontmatter name in %s", skillMDPath)
	return ""
}

// Gate 4: All 6 starter skills + 7 catalog skills on disk are registered in officialSkillsCatalogI18n.
func TestI18nGate_OfficialSkillsFull8LocaleCoverage(t *testing.T) {
	starterPaths, err := filepath.Glob(filepath.Join("..", "skills", "starter", "*", "SKILL.md"))
	if err != nil {
		t.Fatalf("glob starter skills: %v", err)
	}
	catalogPaths, err := filepath.Glob(filepath.Join("..", "..", "catalog", "skills", "*", "SKILL.md"))
	if err != nil {
		t.Fatalf("glob catalog skills: %v", err)
	}
	if len(starterPaths) != 6 {
		t.Fatalf("expected 6 starter SKILL.md files, got %d: %v", len(starterPaths), starterPaths)
	}
	if len(catalogPaths) != 7 {
		t.Fatalf("expected 7 catalog SKILL.md files, got %d: %v", len(catalogPaths), catalogPaths)
	}

	allPaths := append(starterPaths, catalogPaths...)
	sort.Strings(allPaths)
	for _, p := range allPaths {
		slug := parseSkillFrontmatterName(t, p)
		entry, ok := officialSkillsCatalogI18n[slug]
		if !ok {
			t.Errorf("official skill %q (%s) missing from officialSkillsCatalogI18n", slug, p)
			continue
		}
		for _, lang := range all8GateLangs {
			title := strings.TrimSpace(locale8Field(entry.Title, lang))
			desc := strings.TrimSpace(locale8Field(entry.Description, lang))
			if title == "" {
				t.Errorf("official skill %q Title[%s] is empty", slug, lang)
			}
			if desc == "" {
				t.Errorf("official skill %q Description[%s] is empty", slug, lang)
			}
			if isNonHanLang(lang) {
				if containsHan(title) {
					t.Errorf("official skill %q Title[%s] contains Han: %q", slug, lang, title)
				}
				if containsHan(desc) {
					t.Errorf("official skill %q Description[%s] contains Han: %q", slug, lang, desc)
				}
			}
			if lang == LangZH || lang == LangZHTW {
				if leak := findNonWhitelistedEnglishLeak(title); leak != "" {
					t.Errorf("official skill %q Title[%s] English leak %q in %q", slug, lang, leak, title)
				}
				if leak := findNonWhitelistedEnglishLeak(desc); leak != "" {
					t.Errorf("official skill %q Description[%s] English leak %q in %q", slug, lang, leak, desc)
				}
			}
		}
	}
}

func checkRenderedTexts(t *testing.T, label string, lang Language, texts []string) {
	t.Helper()
	for _, raw := range texts {
		txt := strings.TrimSpace(raw)
		if txt == "" {
			continue
		}
		if isNonHanLang(lang) {
			stripped := stripWhitelistedTerms(txt, nativeLanguageEndonyms)
			if containsHan(stripped) {
				t.Errorf("%s[%s] rendered forbidden Han character in %q", label, lang, txt)
			}
		}
		if lang == LangZH || lang == LangZHTW {
			if leak := findNonWhitelistedEnglishLeak(txt); leak != "" {
				t.Errorf("%s[%s] rendered untranslated >=4-word English run %q in %q", label, lang, leak, txt)
			}
		}
	}
}

func countStylePageTitleInFunc(t *testing.T, af *ast.File, funcName string) int {
	t.Helper()
	count := 0
	found := false
	ast.Inspect(af, func(n ast.Node) bool {
		fn, ok := n.(*ast.FuncDecl)
		if !ok || fn.Name.Name != funcName {
			return true
		}
		found = true
		ast.Inspect(fn.Body, func(bn ast.Node) bool {
			if id, ok := bn.(*ast.Ident); ok && id.Name == "stylePageTitle" {
				count++
			}
			return true
		})
		return false
	})
	if !found {
		t.Fatalf("function %s not found", funcName)
	}
	return count
}

// Gate 5: Rendered UI trees across Onboarding, LiveBar, QuickInput, and Settings + single stylePageTitle.
func TestI18nGate_RenderedTreesAndSinglePageTitle(t *testing.T) {
	// 5a. Onboarding across 4 steps + 4 Choose-AI subviews in all 8 languages.
	onbCases := []struct {
		name    string
		step    control.OnboardingStep
		subview string
	}{
		{"welcome", control.OnboardingStepWelcome, ""},
		{"permissions", control.OnboardingStepPermissions, ""},
		{"provider_root", control.OnboardingStepProviderSetup, ""},
		{"provider_multi_platform", control.OnboardingStepProviderSetup, "multi_platform"},
		{"provider_apikey", control.OnboardingStepProviderSetup, "apikey"},
		{"provider_cli", control.OnboardingStepProviderSetup, "cli"},
		{"provider_local", control.OnboardingStepProviderSetup, "local"},
		{"practice", control.OnboardingStepPractice, ""},
	}
	for _, lang := range all8GateLangs {
		for _, tc := range onbCases {
			t.Run("onboarding_"+string(lang)+"_"+tc.name, func(t *testing.T) {
				mygoui.TakeTurn(t)
				st := NewOnboardingUIState(
					mygoui.NewSignal(lang),
					control.OnboardingState{Step: tc.step},
					control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"},
				)
				st.ChooseAISubview.Set(tc.subview)
				tt := mygoui.NewTester(func() { RenderOnboarding(st) }, 720, 620)
				defer tt.Close()
				tt.Frame()
				checkRenderedTexts(t, "Onboarding/"+tc.name, lang, tt.Texts())
			})
		}
	}

	// 5b. LiveBar (260x44 expanded & 44x44 collapsed mini orb) in all 8 languages.
	for _, lang := range all8GateLangs {
		for _, mini := range []bool{false, true} {
			w, h := float32(260), float32(44)
			name := "livebar_expanded_" + string(lang)
			if mini {
				w, h = 44, 44
				name = "livebar_mini_" + string(lang)
			}
			t.Run(name, func(t *testing.T) {
				mygoui.TakeTurn(t)
				st := NewCompactLiveBarState(lang, 1)
				st.CollapsedMini.Set(mini)
				tt := mygoui.NewTester(func() { RenderLiveBar(st) }, w, h)
				defer tt.Close()
				tt.Frame()
				checkRenderedTexts(t, name, lang, tt.Texts())
			})
		}
	}

	// 5c. QuickInput (Prompt & QuickSettings modes) in all 8 languages.
	for _, lang := range all8GateLangs {
		for _, mode := range []IslandSheetMode{IslandModePrompt, IslandModeSettings} {
			modeName := "prompt"
			if mode == IslandModeSettings {
				modeName = "quick_settings"
			}
			name := "quickinput_" + modeName + "_" + string(lang)
			t.Run(name, func(t *testing.T) {
				mygoui.TakeTurn(t)
				st := NewQuickInputState(lang)
				st.Mode.Set(mode)
				tt := mygoui.NewTester(func() { RenderQuickInput(st) }, QuickSettingsDrawerWidth, 560)
				defer tt.Close()
				tt.Frame()
				checkRenderedTexts(t, name, lang, tt.Texts())
			})
		}
	}

	// 5d. Settings (all 7 tabs) in all 8 languages.
	tabs := []struct {
		name string
		tab  SettingsTab
	}{
		{"general", TabGeneral},
		{"models", TabModels},
		{"screen_perms", TabScreenPerms},
		{"voice", TabVoice},
		{"privacy_budget", TabPrivacyBudget},
		{"practice_replay", TabPracticeReplay},
		{"about", TabAbout},
	}
	for _, lang := range all8GateLangs {
		for _, tc := range tabs {
			name := "settings_" + tc.name + "_" + string(lang)
			t.Run(name, func(t *testing.T) {
				mygoui.TakeTurn(t)
				langSig := mygoui.NewSignal(lang)
				cfg := config.DefaultConfig()
				st := NewSettingsState(langSig, cfg, false, nil)
				st.Skills = NewSkillsPanelState(langSig, nil)
				st.ActiveTab.Set(tc.tab)
				tt := mygoui.NewTester(func() { RenderSettings(st) }, 1040, 720)
				defer tt.Close()
				tt.Frame()
				checkRenderedTexts(t, name, lang, tt.Texts())
			})
		}
	}

	// 5e. Dynamic localization helpers across all 8 languages.
	for _, lang := range all8GateLangs {
		t.Run("dynamic_helpers_"+string(lang), func(t *testing.T) {
			var texts []string
			for _, kind := range []string{"unknown_platform", "key_required", "verify_failed", "save_failed", "connected"} {
				texts = append(texts, localizedOnboardingVerifyStatus(lang, kind, "OpenRouter", "HTTP 401", 120))
			}
			for _, sbID := range []string{tutor.SandboxGuideFinderID, tutor.SandboxMockFormID, tutor.SandboxFlyerAnnotateID} {
				texts = append(texts, localizedSandboxTitle(sbID, lang), localizedSandboxHeadline(sbID, lang))
			}
			for targetID := range sandboxTargetI18nDict {
				texts = append(texts, localizedSandboxTargetLabel(targetID, 0, lang))
			}
			texts = append(texts,
				localizedSandboxTargetLabel("unknown-target", 2, lang),
				localizedBudgetSummary(lang, config.BudgetConfig{MaxSessionMinutes: 15, HardCostLimitUSD: 1.5}),
				localizedBudgetSummary(lang, config.BudgetConfig{MaxSessionMinutes: 15, HardCostLimitUSD: 0}),
				localizedElevationUIPIHint(lang),
			)
			for _, code := range []config.PrefixAdvisoryCode{
				config.PrefixAdvisoryBailianCodingPlan,
				config.PrefixAdvisoryGemini,
				config.PrefixAdvisoryOpenRouter,
				config.PrefixAdvisoryOpenAIProj,
				config.PrefixAdvisoryAnthropic,
				config.PrefixAdvisoryGroq,
				config.PrefixAdvisorySharedSK,
			} {
				texts = append(texts, localizedPrefixAdvisory(lang, code))
			}
			for role := range activatedRoleI18nDict {
				texts = append(texts, localizedActivatedRole(lang, role))
			}
			checkRenderedTexts(t, "DynamicHelpers", lang, texts)
		})
	}

	// 5f. Single stylePageTitle across renderPracticeReplayTab + RenderSkillsPanel.
	_, files := parseNonTestUIFiles(t)
	replayCount := countStylePageTitleInFunc(t, files["settings.go"], "renderPracticeReplayTab")
	skillsCount := countStylePageTitleInFunc(t, files["skills_panel.go"], "RenderSkillsPanel")
	if replayCount != 1 || skillsCount != 0 {
		t.Fatalf("expected renderPracticeReplayTab=1 stylePageTitle and RenderSkillsPanel=0, got replay=%d skills=%d", replayCount, skillsCount)
	}
}
