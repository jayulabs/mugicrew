package tui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// bdVarSeams are the package-level vars of tui's non-test Go bound to a bd function; ADR 0441
// (mugicrew-tui-tests-run-on-a-per-test-bdtest-fake…) leaves readRefs alone, as a read of git
// refs the fake does not model.
var bdVarSeams = []string{"readRefs"}

// bdBoundVars scans the non-test Go under dir for package-level vars whose value is a bd
// function (bd.X) or a func literal that calls one (a type or constant in a composite value is no seam), as "<file>: <name>".
func bdBoundVars(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, sp := range gd.Specs {
				vs := sp.(*ast.ValueSpec)
				for i, v := range vs.Values {
					if i < len(vs.Names) && mentionsBd(v) {
						out = append(out, filepath.Base(path)+": "+vs.Names[i].Name)
					}
				}
			}
		}
	}
	return out
}

// isBdSel is whether e is bd.<name>.
func isBdSel(e ast.Expr) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && x.Name == "bd"
}

// mentionsBd is whether v is a bd member itself (a re-export) or a func literal that calls one.
func mentionsBd(v ast.Expr) bool {
	if isBdSel(v) {
		return true
	}
	lit, ok := v.(*ast.FuncLit)
	if !ok {
		return false
	}
	found := false
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && isBdSel(call.Fun) {
			found = true
		}
		return !found
	})
	return found
}

func bdVarsOutsideTheSeams(vars []string) []string {
	var bad []string
	for _, v := range vars {
		_, name, _ := strings.Cut(v, ": ")
		if !slices.Contains(bdVarSeams, name) {
			bad = append(bad, v)
		}
	}
	return bad
}

func TestTuiDeclaresNoPackageVarBoundToABdFunction(t *testing.T) {
	if bad := bdVarsOutsideTheSeams(bdBoundVars(t, srcDir)); len(bad) != 0 {
		t.Errorf("tui declares package-level vars bound to bd: %v", bad)
	}
}

func TestBdVarPinFailsOnAScratchReExportVar(t *testing.T) {
	dir := t.TempDir()
	src := "package x\nimport \"jayulabs.org/mugicrew/bd\"\nvar readRefs = bd.RefsAcross\nvar update = bd.Update\nvar wrapped = func(id string) error { return bd.Close(id) }\nvar other = len\n"
	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	bad := bdVarsOutsideTheSeams(bdBoundVars(t, dir))
	slices.Sort(bad)
	if want := []string{"x.go: update", "x.go: wrapped"}; !slices.Equal(bad, want) {
		t.Errorf("flagged %q, want %q", bad, want)
	}
}
