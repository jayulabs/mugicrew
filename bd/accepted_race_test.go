package bd

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestAcceptedRaceRecordsItsADRAndSection(t *testing.T) {
	got, ok := AcceptedRace("0438", "2: adopt").(AcceptedRaceSer)
	if !ok || got.ADR != "0438" || got.Section != "2: adopt" {
		t.Errorf("AcceptedRace = %+v, %v", got, ok)
	}
}

// acceptingADRs are the ADRs whose sites may pass AcceptedRace: 0438 (mugicrew-tui-keypress-
// writes-are-ruled-per-site…), 0459 and 0462 (mugicrew-session-write-sites-are-ruled-per-site…), 0464 (mugicrew-loop-
// chopper-brook-write-sites-are-ruled-per-site…).
// 0466 (mugicrew-withdraw-jira-contexts-write-sites-are-ruled-per-site…), and 0469 (mugicrew-rebase-remnant-write-sites-are-ruled-per-site…).
var acceptingADRs = []string{"0438", "0459", "0462", "0464", "0466", "0469"}

// acceptedRaceSites are the sites of those ADRs that may pass AcceptedRace, each as
// "<file>:<adr> <section literal>" for one call. The callers are
// compared as a multiset: a second call in a listed file with a listed literal, a new
// use, or a listed site with no caller fails until the ADR and this list are amended.
var acceptedRaceSites = []string{
	"tui/actions.go:0438 2: priority bump",
	"tui/graphforms.go:0438 2: release",
	"tui/graphforms.go:0438 2: surgery fresh checkpoint",
	"tui/graphforms.go:0438 2: surgery joins checkpoint",
	"tui/graphforms.go:0438 2: adopt",
	"tui/history.go:0438 2: rollback create",
	"history_verb.go:0438 2: rollback create",
	"tui/signalform.go:0438 2: initiative external ref",
	"errandnew.go:0459 3: errand new placement",
	"offshoot.go:0459 3: signal offshoot placement",
	"main.go:0459 3: surgery fresh checkpoint",
	"main.go:0459 3: surgery joins checkpoint",
	"main.go:0459 3: initiative adopt",
	"main.go:0459 3: initiative release",
	"withdraw/cleanup.go:0462 3: withdraw cleanup",
	"withdraw/withdraw.go:0466 3: withdraw release",
	"session/hitlrun.go:0462 3: hitl backstop after settle",
	"session/stranded.go:0462 3: stranded signal placement",
	"chopper/recover.go:0464 3: recover drafts delete",
	"jira/intake.go:0466 3: jira intake carrier",
	"rebase/rebase.go:0469 3: rebase conflict",
}

// acceptedRaceCallers scans the non-test Go under root and returns each call of AcceptedRace
// as "<file>:<adr> <section literal>" (each literal is "?" when the section is not a string literal).
func acceptedRaceCallers(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			name := ""
			switch fn := call.Fun.(type) {
			case *ast.Ident:
				name = fn.Name
			case *ast.SelectorExpr:
				if x, ok := fn.X.(*ast.Ident); ok && x.Name == "bd" {
					name = fn.Sel.Name
				}
			}
			if name != "AcceptedRace" {
				return true
			}
			lit := func(i int) string {
				if len(call.Args) == 2 {
					if l, ok := call.Args[i].(*ast.BasicLit); ok && l.Kind == token.STRING {
						if s, err := strconv.Unquote(l.Value); err == nil {
							return s
						}
					}
				}
				return "?"
			}
			rel, _ := filepath.Rel(root, path)
			out = append(out, filepath.ToSlash(rel)+":"+lit(0)+" "+lit(1))
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// unmatchedAcceptedRace is the pin's disagreements with the list, an exact multiset match: each
// caller beyond its listed count, then each listed site short of a caller ("missing: <site>").
func unmatchedAcceptedRace(callers []string) []string {
	var bad []string
	left := slices.Clone(acceptedRaceSites)
	for _, c := range callers {
		if i := slices.Index(left, c); i >= 0 {
			left = slices.Delete(left, i, i+1)
		} else {
			bad = append(bad, c)
		}
	}
	for _, s := range left {
		bad = append(bad, "missing: "+s)
	}
	return bad
}

func TestAcceptedRaceCallersMatchTheAcceptingADRSitesExactly(t *testing.T) {
	for _, s := range acceptedRaceSites {
		if adr, _, _ := strings.Cut(s[strings.Index(s, ":")+1:], " "); !slices.Contains(acceptingADRs, adr) {
			t.Errorf("listed site %q names an ADR outside %v", s, acceptingADRs)
		}
	}
	if bad := unmatchedAcceptedRace(acceptedRaceCallers(t, "..")); len(bad) != 0 {
		t.Errorf("AcceptedRace callers differ from the sites of %v: %v", acceptingADRs, bad)
	}
}

func TestAcceptedRacePinFailsOnAnUnlistedCallerOverAFixtureTree(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	call := func(adr, sec string) string {
		return "package x\nimport \"jayulabs.org/mugicrew/bd\"\nvar _ = bd.AcceptedRace(" + adr + ", " + sec + ")\n"
	}
	write("tui/graphforms.go", call(`"0438"`, `"2: adopt"`)+"var _ = bd.AcceptedRace(\"0438\", \"2: adopt\")\n") // listed literal twice
	write("tui/actions.go", call(`"0438"`, `"2: priority bump"`))                                                // exact
	write("tui/history.go", call(`"9999"`, `"2: rollback create"`))                                              // wrong ADR
	write("rogue.go", call(`"0438"`, `"2: sneaky"`))
	write("rogue0459.go", call(`"0459"`, `"3: sneaky"`)) // a 0459 use outside the list
	write("dyn.go", "package x\nimport \"jayulabs.org/mugicrew/bd\"\nvar sec = \"2: adopt\"\nvar _ = bd.AcceptedRace(\"0438\", sec)\n")
	write("main.go", call(`"0462"`, `"3: surgery fresh checkpoint"`)) // a listed file and section under the wrong accepting ADR
	write("skip_test.go", call(`"0438"`, `"2: sneaky"`))
	bad := unmatchedAcceptedRace(acceptedRaceCallers(t, dir))
	for _, w := range []string{
		"tui/graphforms.go:0438 2: adopt", // the second call of a listed site's literal
		"tui/history.go:9999 2: rollback create",
		"rogue.go:0438 2: sneaky",
		"rogue0459.go:0459 3: sneaky",
		"dyn.go:0438 ?",
		"missing: tui/history.go:0438 2: rollback create",
		"main.go:0462 3: surgery fresh checkpoint", // the 0462 caller stands in for nothing
		"missing: main.go:0459 3: surgery fresh checkpoint",
	} {
		if !slices.Contains(bad, w) {
			t.Errorf("unmatched %q lacks %q", bad, w)
		}
	}
	if slices.Contains(bad, "tui/actions.go:0438 2: priority bump") || slices.Contains(bad, "missing: tui/actions.go:0438 2: priority bump") {
		t.Errorf("exact caller flagged: %q", bad)
	}
	if n := strings.Count(strings.Join(bad, "\n"), "tui/graphforms.go:0438 2: adopt"); n != 1 {
		t.Errorf("adopt flagged %d times, want 1 (one call is listed): %q", n, bad)
	}
}
