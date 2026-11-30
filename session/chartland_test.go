package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/route"
)

// A landed Chart's own dispatch (its speccing session) is cut at the landed commit,
// never the Chart branch's head: a file that reached the branch after the landed
// pin is absent, a deleted branch no longer fails the cut, an on-time land reads
// the same content, and an Anchor: pin cuts at that pin.
func TestCutTreeOfALandedChartIsCutAtTheLandedSha(t *testing.T) {
	g := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e.com", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	ws, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g(ws, "init", "-q", "-b", "main")
	g(ws, "commit", "-q", "--allow-empty", "-m", "root")
	g(ws, "checkout", "-q", "-b", "chart/ch1")
	os.WriteFile(filepath.Join(ws, "landed.md"), []byte("x"), 0o644)
	g(ws, "add", ".")
	g(ws, "commit", "-q", "-m", "chart work")
	g(ws, "checkout", "-q", "main")
	g(ws, "merge", "-q", "--squash", "chart/ch1")
	g(ws, "commit", "-q", "-m", "docs: chart\n\nChart: ch1")
	landed := g(ws, "rev-parse", "HEAD")
	g(ws, "checkout", "-q", "chart/ch1")
	os.WriteFile(filepath.Join(ws, "later.md"), []byte("y"), 0o644)
	g(ws, "add", ".")
	g(ws, "commit", "-q", "-m", "after the pin")
	g(ws, "checkout", "-q", "main")
	t.Chdir(ws)

	fake := bdtest.New(t)
	setChart := fake.Replace
	d := route.Destination{Placement: route.Detached, Branch: "chart/ch1"}
	cutHas := func(file string) bool {
		t.Helper()
		wt, down, err := CutTree("ch1", d)
		if err != nil {
			t.Fatal(err)
		}
		defer down()
		_, err = os.Stat(filepath.Join(wt, file))
		return err == nil
	}

	setChart(bd.Bead{ID: "ch1", Kind: contract.KindChart})
	if !cutHas("landed.md") || cutHas("later.md") {
		t.Error("branch advanced past the landed pin: want the landed content and not the later file")
	}
	g(ws, "branch", "-D", "chart/ch1")
	if !cutHas("landed.md") {
		t.Error("deleted chart branch: the landed cut should still succeed")
	}
	// an Anchor: pin cuts at the pin, whatever mainline carries
	g(ws, "commit", "-q", "--allow-empty", "-m", "later mainline")
	setChart(bd.Bead{ID: "ch1", Kind: contract.KindChart, Description: "body\nAnchor: " + landed})
	if !cutHas("landed.md") {
		t.Error("Anchor: pin: want the pinned content")
	}
}
