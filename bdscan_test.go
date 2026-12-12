package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// sanctionedBdVars is the exact set of package-level bd function bindings the
// module may hold. Each key is "<package dir> <var> = bd.<X>", the dir relative
// to the module root (the root is ".").
var sanctionedBdVars = map[string]string{
	". initBD = bd.RunIn":                         "CLI-level bootstrap that runs bd to create the graph",
	". signalRejectShow = bd.Show":                "the reject verb's fresh read of the Signal; its tests fail it",
	". signalRejectClose = bd.Close":              "the reject verb's close write; its tests fail it",
	". pauseShow = bd.Show":                       "the pause verbs' fresh read of the bead; their tests fail it",
	". pauseWrite = bd.Pause":                     "the pause verb's paused:manual add; its tests fail it",
	". pauseLift = bd.Unpause":                    "the unpause verb's paused:manual removal; its tests fail it",
	". runNowShow = bd.Show":                      "the run-now verb's fresh read of the bead; its tests fake it",
	". undoBeads = bd.ListAll":                    "the history undo verb's read of the graph for the Rollback refusal table; its tests fake it",
	". undoShow = bd.Show":                        "the history undo verb's fresh read of the Checkpoint; its tests fake it",
	". undoFile = bd.NewRollbackUnder":            "the history undo verb's Rollback create; its tests fail it",
	". doctorActor = bd.Actor":                    "the process's cached bd identity; tests pin it with bdtest.PinActor",
	"graphsync actor = bd.Actor":                  "the process's cached bd identity for the sync actor check; graphsync tests replace it with a fixed Device identity",
	"hitlclaim local = bd.Claim":                  "a graph with no sync remote claims through bd's local CAS (ADR 0052); hitlclaim tests script its refusals",
	"hitlclaim show = bd.Show":                    "the lost-claim line reads the winner off the row the claim's pull took in; hitlclaim tests script it",
	"graphsync claimBD = bd.Claim":                "bd's status CAS the refereed claim runs between the merge and the push (ADR 0052); graphsync tests script its refusals",
	"graphsync releaseShow = bd.Show":             "the bead re-read the refereed release guards on between the merge and the push; graphsync tests script it",
	"graphsync releaseUnclaim = bd.UnclaimFrom":   "bd's holder-guarded unclaim the refereed release runs between the merge and the push (never --force); graphsync tests script its refusals",
	"graphsync handoverReassign = bd.HandOver":    "bd's holder- and status-guarded reassign the refereed handover runs between the merge and the push (never --force); graphsync tests script its refusals",
	"graphsync freshActor = bd.ReadActorFresh":    "the uncached bd actor read that explains a Device-less cached actor as stale; graphsync tests pin it, and fail if a healthy sync reads it",
	"loop effortRefsAcross = bd.EffortRefsAcross": "a git for-each-ref seam under ADR 0064 (mugicrew-loop-restart-test-seams)",
	"chopper effortRefs = bd.EffortRefsAcross":    "a git for-each-ref seam: recover names a closed bead's held effort branch (ADR 0394)",
	"tui startGate = bd.VersionOutput":            "the gated read cycle's path choice (Spec mc-f1ym4 D3); the suite fences bd and runs ungated",
	"tui readRefs = bd.RefsAcross":                "git for-each-ref across declared repos, loop's seam's shape",
	"withdraw required = bd.RequireInitiativesOn": "a git repo root plus a cfglayer read, no bd",
	". doctorGraphRootCheck = bd.CheckGraphRow":   "the doctor Bead Graph root row's by-hash check, a var so row tests fake it",
	". doctorGraphRoot = bd.GraphRoot":            "the root commit doctor names beside a mismatched Graph id row, a var so row tests fake it",
	". graphRootSeed = bd.SeedGraphRoot":          "the cold scan the bdroot fill verb runs, a var so its test fakes it",
	"history graphRow = bd.CheckGraphRow":         "Bounding's precondition read of the Graph id row, a var so history tests fake it",
	"backup SQL = bd.DoltSQL":                     "the dolt-client query of the sql-server, a var so backup and graphsync tests fake it",
	"loop startGate = bd.VersionOutput":           "the loop's direct-path choice hands bd version to bddirect.Start for its pin check; a var so the suite, which fences bd, runs ungated",
	"peerliveness query = bd.SQLRows":             "the one SELECT over the Liveness records, a var so reader tests fake it",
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
// bd func used as a value anywhere inside a package-level var's initializer
// (descending into composite literals, keyed elements, unary & and func-literal
// bodies, and the arguments of a call, whose position is an (i) segment). A call
// bd.X(...) is not a value use. Each is keyed
// "<dir> <var>[.<field path>] = bd.<X>": a struct field gives .Name, a map or
// slice key gives [literal], an unkeyed element gives [i], and a hit inside a
// func literal takes the path of the element holding the literal.
func scanBdVars(t *testing.T, root, bdDir string) []string {
	t.Helper()
	funcs := bdFuncs(t, bdDir)
	seen := map[string]bool{}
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
		skip := map[ast.Expr]bool{}
		var walk func(n ast.Node, key string)
		walk = func(n ast.Node, key string) {
			switch x := n.(type) {
			case *ast.ParenExpr:
				walk(x.X, key)
			case *ast.UnaryExpr:
				walk(x.X, key)
			case *ast.CallExpr:
				skip[x.Fun] = true
				walk(x.Fun, key)
				for i, a := range x.Args {
					walk(a, key+"("+strconv.Itoa(i)+")")
				}
			case *ast.CompositeLit:
				for i, el := range x.Elts {
					if kv, ok := el.(*ast.KeyValueExpr); ok {
						seg := "[" + types.ExprString(kv.Key) + "]"
						if id, ok := kv.Key.(*ast.Ident); ok {
							seg = "." + id.Name
						}
						walk(kv.Value, key+seg)
					} else {
						walk(el, key+"["+strconv.Itoa(i)+"]")
					}
				}
			default:
				ast.Inspect(n, func(m ast.Node) bool {
					switch y := m.(type) {
					case *ast.CallExpr:
						skip[y.Fun] = true
					case *ast.SelectorExpr:
						if id, ok := y.X.(*ast.Ident); ok && id.Name == "bd" && funcs[y.Sel.Name] && !skip[y] {
							seen[dir+" "+key+" = bd."+y.Sel.Name] = true
						}
					}
					return true
				})
			}
		}
		for _, decl := range af.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, s := range gd.Specs {
				vs := s.(*ast.ValueSpec)
				for i, v := range vs.Values {
					name := vs.Names[0].Name
					if i < len(vs.Names) {
						name = vs.Names[i].Name
					}
					walk(v, name)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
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
// package binds a bd function at package level outside the sanctioned set.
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
	// Root: a sanctioned name retargeted (initBD), a non-func const binding (skipped), a slice
	// element (nested), a struct field (top), a map key holding a func literal that returns a
	// bd func (m), a composite literal passed to a package-level call (viaCall), and a func
	// literal that only calls bd (called, not flagged).
	write("p.go", "package main\n\nimport \"x/bd\"\n\nvar initBD = bd.Edit\n\nvar skipped = bd.Name\n\nvar nested = []any{bd.Show}\n\nvar top = struct{ F any }{F: bd.Edit}\n\nvar m = map[string]any{\"k\": func() any { bd.Show(); return bd.Edit }}\n\nvar called = func() { bd.Show() }\n\nvar viaCall = wrap(struct{ F any }{F: bd.Show})\n")
	// Package q: an unlisted binding in a block, and a sanctioned name reused.
	write("q/q.go", "package q\n\nimport \"x/bd\"\n\nvar (\n\tplanted = bd.Show\n)\n\nvar initBD = bd.RunIn\n")
	got := scanBdVars(t, root, filepath.Join(root, "bd"))
	want := map[string]string{". initBD = bd.RunIn": "sanctioned", ". doctorActor = bd.Actor": "sanctioned"}
	unlisted, missing := diffBdVars(got, want)
	wantUnlisted := []string{". initBD = bd.Edit", ". m[\"k\"] = bd.Edit", ". nested[0] = bd.Show", ". top.F = bd.Edit", ". viaCall(0).F = bd.Show", "q initBD = bd.RunIn", "q planted = bd.Show"}
	if strings.Join(unlisted, "|") != strings.Join(wantUnlisted, "|") {
		t.Errorf("unlisted = %v, want %v", unlisted, wantUnlisted)
	}
	wantMissing := []string{". doctorActor = bd.Actor", ". initBD = bd.RunIn"}
	if strings.Join(missing, "|") != strings.Join(wantMissing, "|") {
		t.Errorf("missing = %v, want %v", missing, wantMissing)
	}
}
