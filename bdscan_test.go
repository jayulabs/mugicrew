package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// sanctionedBdVars is the exact set of package-level bd function bindings the
// module may hold. Each key is "<package dir> <var> = bd.<X>", the dir relative
// to the module root (the root is ".").
var sanctionedBdVars = map[string]string{
	". initBD = bd.RunIn":                         "CLI-level bootstrap that runs bd to create the graph",
	". doctorActor = bd.Actor":                    "the process's cached bd identity; tests pin it with bdtest.PinActor",
	"loop effortRefsAcross = bd.EffortRefsAcross": "a git for-each-ref seam under ADR 0064 (mugicrew-loop-restart-test-seams)",
	"tui readRefs = bd.RefsAcross":                "git for-each-ref across declared repos, loop's seam's shape",
	"withdraw required = bd.RequireInitiativesOn": "a git repo root plus a cfglayer read, no bd",
}

// bdFuncs parses package bd's non-test sources under bdDir and returns its
// top-level (receiverless) func names.
func bdFuncs(t *testing.T, bdDir string) map[string]bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(bdDir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range af.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil {
				out[fd.Name.Name] = true
			}
		}
	}
	return out
}

// scanBdVars walks every non-test .go file under root and returns, sorted, each
// package-level `var x = bd.X` (in a var block or not) where X is a func of
// package bd, keyed "<dir> <var> = bd.<X>". Nothing nested in a composite or a
// func literal matches; consts and non-func vars are skipped.
func scanBdVars(t *testing.T, root, bdDir string) []string {
	t.Helper()
	funcs := bdFuncs(t, bdDir)
	var out []string
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			n := d.Name()
			if path != root && (strings.HasPrefix(n, ".") || n == "testdata" || n == "node_modules" || n == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		af, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		dir, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		dir = filepath.ToSlash(dir)
		for _, decl := range af.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, s := range gd.Specs {
				vs := s.(*ast.ValueSpec)
				for i, v := range vs.Values {
					sel, ok := v.(*ast.SelectorExpr)
					if !ok || i >= len(vs.Names) {
						continue
					}
					if id, ok := sel.X.(*ast.Ident); ok && id.Name == "bd" && funcs[sel.Sel.Name] {
						out = append(out, dir+" "+vs.Names[i].Name+" = bd."+sel.Sel.Name)
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// diffBdVars names each side of the exact-set comparison.
func diffBdVars(got []string, want map[string]string) (unlisted, missing []string) {
	seen := map[string]bool{}
	for _, g := range got {
		seen[g] = true
		if _, ok := want[g]; !ok {
			unlisted = append(unlisted, g)
		}
	}
	for w := range want {
		if !seen[w] {
			missing = append(missing, w)
		}
	}
	sort.Strings(missing)
	return unlisted, missing
}

// TestModuleBindsOnlySanctionedBdVars pins the Initiative's Done-when: no
// package binds a bd function at package level outside the sanctioned five.
func TestModuleBindsOnlySanctionedBdVars(t *testing.T) {
	got := scanBdVars(t, ".", "bd")
	unlisted, missing := diffBdVars(got, sanctionedBdVars)
	if len(unlisted) > 0 {
		t.Errorf("unlisted bd bindings (remove them or sanction them with a reason): %v", unlisted)
	}
	if len(missing) > 0 {
		t.Errorf("sanctioned entries not found (drop them from the list): %v", missing)
	}
}

func TestBdVarScanSelfTest(t *testing.T) {
	root := t.TempDir()
	write := func(rel, src string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("bd/bd.go", "package bd\n\nconst Name = \"x\"\n\nfunc Show() {}\nfunc Edit() {}\nfunc RunIn() {}\n")
	// Root: a sanctioned name retargeted, a non-func const binding, and a nested use.
	write("p.go", "package main\n\nimport \"x/bd\"\n\nvar initBD = bd.Edit\n\nvar skipped = bd.Name\n\nvar nested = []any{bd.Show}\n")
	// Package q: an unlisted binding in a block, and a sanctioned name reused.
	write("q/q.go", "package q\n\nimport \"x/bd\"\n\nvar (\n\tplanted = bd.Show\n)\n\nvar initBD = bd.RunIn\n")
	got := scanBdVars(t, root, filepath.Join(root, "bd"))
	want := map[string]string{". initBD = bd.RunIn": "sanctioned", ". doctorActor = bd.Actor": "sanctioned"}
	unlisted, missing := diffBdVars(got, want)
	wantUnlisted := []string{". initBD = bd.Edit", "q initBD = bd.RunIn", "q planted = bd.Show"}
	if strings.Join(unlisted, "|") != strings.Join(wantUnlisted, "|") {
		t.Errorf("unlisted = %v, want %v", unlisted, wantUnlisted)
	}
	wantMissing := []string{". doctorActor = bd.Actor", ". initBD = bd.RunIn"}
	if strings.Join(missing, "|") != strings.Join(wantMissing, "|") {
		t.Errorf("missing = %v, want %v", missing, wantMissing)
	}
}
