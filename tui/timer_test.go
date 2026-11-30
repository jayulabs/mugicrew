package tui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// timerCalls are the selector calls the scan refuses outside the allowlist.
var timerCalls = map[string]bool{
	"tea.Tick": true, "tea.Every": true, "time.Sleep": true, "time.After": true,
	"time.NewTimer": true, "time.NewTicker": true, "time.AfterFunc": true, "time.Tick": true,
}

// timerAllowed matches by enclosing declaration and call, not line number.
var timerAllowed = map[string]bool{
	"timer.go:timerCmd:tea.Tick":                   true, // the seam's definition
	"upgrade.go:(Model).upgradePlanned:time.Sleep": true, // the upgrade wait; TestMain zeroes upgradePoll
}

// scanTimers returns "file:line: call in decl" for each direct timer call in src.
func scanTimers(t *testing.T, name string, src any) []string {
	t.Helper()
	return scanTimersSeen(t, name, src, map[string]bool{})
}

// scanTimersSeen is scanTimers that also records each allowlist entry it met in seen.
func scanTimersSeen(t *testing.T, name string, src any, seen map[string]bool) []string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range f.Decls {
		decl := declName(d)
		ast.Inspect(d, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			call := id.Name + "." + sel.Sel.Name
			if !timerCalls[call] {
				return true
			}
			key := filepath.Base(name) + ":" + decl + ":" + call
			if timerAllowed[key] {
				seen[key] = true
				return true
			}
			out = append(out, fset.Position(sel.Pos()).String()+": "+call+" in "+decl)
			return true
		})
	}
	return out
}

func declName(d ast.Decl) string {
	switch d := d.(type) {
	case *ast.FuncDecl:
		if d.Recv != nil && len(d.Recv.List) == 1 {
			t := d.Recv.List[0].Type
			if s, ok := t.(*ast.StarExpr); ok {
				t = s.X
			}
			if id, ok := t.(*ast.Ident); ok {
				return "(" + id.Name + ")." + d.Name.Name
			}
		}
		return d.Name.Name
	case *ast.GenDecl:
		for _, s := range d.Specs {
			if vs, ok := s.(*ast.ValueSpec); ok && len(vs.Names) > 0 {
				return vs.Names[0].Name
			}
		}
	}
	return ""
}

func TestNoDirectTimersOutsideTheSeam(t *testing.T) {
	// srcDir, not the working directory: TestMain chdirs into an empty scratch repo.
	files, err := filepath.Glob(filepath.Join(srcDir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	parsed := 0
	for _, p := range files {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		parsed++
		for _, v := range scanTimersSeen(t, p, nil, seen) {
			t.Errorf("direct timer outside the seam (use timerCmd): %s", v)
		}
	}
	if parsed == 0 {
		t.Fatalf("the scan parsed no non-test file in %q; it would pass vacuously", srcDir)
	}
	for k := range timerAllowed {
		if !seen[k] {
			t.Errorf("allowlist entry %q matched no site; stale or the scan is not reading it", k)
		}
	}
}

func TestTimerScanFailsOnADirectTimeAfter(t *testing.T) {
	src := "package tui\nimport \"time\"\nfunc f() { <-time.After(time.Second) }\n"
	got := scanTimers(t, "synthetic.go", src)
	if len(got) != 1 || !strings.Contains(got[0], "synthetic.go:3") || !strings.Contains(got[0], "time.After") {
		t.Errorf("scan = %v, want one time.After finding at synthetic.go:3", got)
	}
}
