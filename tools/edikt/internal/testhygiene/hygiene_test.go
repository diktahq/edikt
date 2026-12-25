package testhygiene_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// historicalRetiredSkips allowlists the single documented retired negative
// control kept intentionally skipped by SPEC-023 AC-4.6 so AC-2.4 does not
// falsely read as passing (see preserve_table_test.go). Never add new entries
// here; delete dead tests under SUB-4 instead.
var historicalRetiredSkips = map[string]bool{
	"internal/pinpreserve/preserve_table_test.go:TestProhibitionArm_StillUnreached": true,
}

func TestNoUnconditionalGoTestSkips(t *testing.T) {
	moduleRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve module root: %v", err)
	}

	var scanned int
	var violations []string
	err = filepath.WalkDir(moduleRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if name == "testdata" || name == ".git" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, relErr := filepath.Rel(moduleRoot, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		src, readErr := os.ReadFile(path) // #nosec G304 -- walks repository test files under moduleRoot
		if readErr != nil {
			return readErr
		}
		scanned++
		found, parseErr := findUnconditionalSkips(rel, src)
		if parseErr != nil {
			return fmt.Errorf("parse %s: %w", rel, parseErr)
		}
		for _, v := range found {
			key := rel + ":" + v.funcName
			if historicalRetiredSkips[key] {
				continue
			}
			violations = append(violations, fmt.Sprintf("%s:%d (%s): unconditional %s", rel, v.line, v.funcName, v.call))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk module test files: %v", err)
	}
	if scanned == 0 {
		t.Fatal("scanned 0 Go test files — hygiene gate must never pass vacuously")
	}
	if len(violations) > 0 {
		t.Fatalf("unconditional Go test skips violate RULE-0001 (use guarded if-checks for env/short/OS skips or delete dead tests under SUB-4):\n%s",
			strings.Join(violations, "\n"))
	}
}

type skipViolation struct {
	funcName string
	line     int
	call     string
}

func findUnconditionalSkips(filename string, src []byte) ([]skipViolation, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, 0)
	if err != nil {
		return nil, err
	}

	var out []skipViolation
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Body == nil || !strings.HasPrefix(fn.Name.Name, "Test") {
			continue
		}
		tParam := testingTParamName(fn.Type)
		if tParam == "" {
			continue
		}
		inspectTestBlock(fset, fn.Name.Name, map[string]bool{tParam: true}, fn.Body.List, &out)
	}
	return out, nil
}

func inspectTestBlock(fset *token.FileSet, scopeName string, tParams map[string]bool, stmts []ast.Stmt, out *[]skipViolation) {
	seenConditionalExit := false
	for _, stmt := range stmts {
		if blk, ok := stmt.(*ast.BlockStmt); ok {
			inspectTestBlock(fset, scopeName, tParams, blk.List, out)
			continue
		}
		if callName, ok := directSkipCall(stmt, tParams); ok && !seenConditionalExit {
			pos := fset.Position(stmt.Pos())
			*out = append(*out, skipViolation{
				funcName: scopeName,
				line:     pos.Line,
				call:     callName,
			})
		}
		if hasDirectConditionalReturn(stmt) {
			seenConditionalExit = true
		}
		// Inspect nested t.Run("...", func(subT *testing.T) { ... }) subtests,
		// preserving outer *testing.T names so outer-t skips are also caught.
		ast.Inspect(stmt, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Run" || len(call.Args) < 2 {
				return true
			}
			lit, ok := call.Args[len(call.Args)-1].(*ast.FuncLit)
			if !ok || lit.Body == nil {
				return true
			}
			subT := testingTParamName(lit.Type)
			if subT == "" {
				return true
			}
			nextParams := maps.Clone(tParams)
			nextParams[subT] = true
			inspectTestBlock(fset, scopeName+"/subtest", nextParams, lit.Body.List, out)
			return false
		})
	}
}

// hasDirectConditionalReturn reports whether a control-flow statement returns
// directly from the enclosing test function (e.g., a loop that returns on
// fixture match before a fallback skip). It never descends into *ast.FuncLit
// closures so returns inside callbacks cannot mask later unconditional skips.
func hasDirectConditionalReturn(stmt ast.Stmt) bool {
	switch s := stmt.(type) {
	case *ast.IfStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.ForStmt, *ast.RangeStmt:
		found := false
		ast.Inspect(s, func(n ast.Node) bool {
			if _, isClosure := n.(*ast.FuncLit); isClosure {
				return false
			}
			if _, ok := n.(*ast.ReturnStmt); ok {
				found = true
				return false
			}
			return true
		})
		return found
	default:
		return false
	}
}

func testingTParamName(ft *ast.FuncType) string {
	if ft == nil || ft.Params == nil || len(ft.Params.List) == 0 {
		return ""
	}
	first := ft.Params.List[0]
	star, ok := first.Type.(*ast.StarExpr)
	if !ok {
		return ""
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "T" {
		return ""
	}
	if len(first.Names) == 0 {
		return ""
	}
	return first.Names[0].Name
}

func directSkipCall(stmt ast.Stmt, tParams map[string]bool) (string, bool) {
	exprStmt, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return "", false
	}
	call, ok := exprStmt.X.(*ast.CallExpr)
	if !ok {
		return "", false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok || !tParams[ident.Name] {
		return "", false
	}
	switch sel.Sel.Name {
	case "Skip", "Skipf", "SkipNow":
		return ident.Name + "." + sel.Sel.Name, true
	default:
		return "", false
	}
}

func TestUnconditionalSkipDetectorSelfTest(t *testing.T) {
	cleanSrc := []byte(`package sample_test
import (
	"os"
	"os/exec"
	"runtime"
	"testing"
)
func TestGuardedSkips(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	if os.Getenv("API_KEY") == "" {
		t.Skip("env unset")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skipf("git missing: %v", err)
	}
	if runtime.GOOS == "windows" {
		t.Skip("posix only")
	}
	t.Run("guarded-subtest", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root bypasses chmod")
		}
	})
}
`)
	gotClean, err := findUnconditionalSkips("clean_test.go", cleanSrc)
	if err != nil {
		t.Fatalf("parse clean: %v", err)
	}
	if len(gotClean) != 0 {
		t.Fatalf("expected 0 violations on guarded skips, got %+v", gotClean)
	}

	dirtySrc := []byte(`package sample_test
import "testing"
func TestUnconditionalTop(t *testing.T) {
	t.Skip("smuggled skip")
}
func TestUnconditionalSkipfAfterClosureReturn(t *testing.T) {
	if true {
		fn := func() bool { return true }
		_ = fn()
	}
	t.Skipf("smuggled %s", "skipf")
}
func TestUnconditionalSubAndOuterT(t *testing.T) {
	t.Run("sub", func(st *testing.T) {
		st.SkipNow()
	})
	t.Run("outer", func(st *testing.T) {
		t.Skip("outer t skip")
	})
}
func TestUnconditionalPlainBlock(t *testing.T) {
	{
		t.Skip("block skip")
	}
}
`)
	gotDirty, err := findUnconditionalSkips("dirty_test.go", dirtySrc)
	if err != nil {
		t.Fatalf("parse dirty: %v", err)
	}
	if len(gotDirty) != 5 {
		t.Fatalf("expected 5 violations on planted unconditional skips, got %d: %+v", len(gotDirty), gotDirty)
	}
}

var focusedOnlyPattern = regexp.MustCompile(`\b(test|it|describe|suite|context)\.only\s*\(`)

func TestNoFocusedOnlyInJSTestFiles(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

	// Self-test regex first so zero JS test files cannot leave the pattern untested.
	if !focusedOnlyPattern.MatchString(`test.only("focused", () => {})`) ||
		!focusedOnlyPattern.MatchString(`describe.only('suite', () => {})`) ||
		focusedOnlyPattern.MatchString(`qs.only("id")`) {
		t.Fatal("focusedOnlyPattern self-test failed")
	}

	var violations []string
	for _, dir := range []string{"test", "website"} {
		root := filepath.Join(repoRoot, dir)
		if _, statErr := os.Stat(root); statErr != nil {
			continue
		}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				switch d.Name() {
				case "node_modules", "dist", ".vitepress", "fixtures":
					return filepath.SkipDir
				}
				return nil
			}
			switch filepath.Ext(path) {
			case ".js", ".ts", ".mjs", ".cjs", ".jsx", ".tsx":
			default:
				return nil
			}
			data, readErr := os.ReadFile(path) // #nosec G304 -- walks repository JS/TS files
			if readErr != nil {
				return readErr
			}
			for i, line := range strings.Split(string(data), "\n") {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "*") {
					continue
				}
				if focusedOnlyPattern.MatchString(line) {
					rel, _ := filepath.Rel(repoRoot, path)
					violations = append(violations, fmt.Sprintf("%s:%d: focused .only( call", filepath.ToSlash(rel), i+1))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
	if len(violations) > 0 {
		t.Fatalf("focused .only( test calls violate RULE-0001:\n%s", strings.Join(violations, "\n"))
	}
}
