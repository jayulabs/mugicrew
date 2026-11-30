package tui

import (
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git/gittest"
)

// The bd half of the tui rig (ADR 0441, mugicrew-tui-tests-run-on-a-per-test-bdtest-fake…,
// as amended by ADR 0442 §8 to §10). TestMain installs bdtest.Floor, so a test that asks for
// no graph reads nothing and fails on a write. graph(t) gives a test its own bdtest graph;
// send mirrors the Model's beads into it.
var cur struct {
	t      *testing.T
	f      *bdtest.Fake
	last   []bd.Bead
	synced bool
	made   []string // ids the graph minted before a mirror's Replace cleared its created list
}

// graph is t's bdtest graph, made the first time t (or a subtest) asks. Its cleanup hands
// the outer test's graph back, so no test reads what an earlier one wrote. A test that
// asks with an outer t while one of its subtests holds the graph gets the subtest's.
func graph(t *testing.T) *bdtest.Fake {
	t.Helper()
	if cur.t == t {
		return cur.f
	}
	if cur.t != nil && strings.HasPrefix(cur.t.Name(), t.Name()+"/") {
		return cur.f // a test handing its own t to code running inside its subtest gets the subtest's graph
	}
	prev := cur
	cur.t, cur.f, cur.last, cur.synced, cur.made = t, bdtest.New(t), nil, false, nil
	t.Cleanup(func() { cur = prev })
	return cur.f
}

// mirror makes t's graph exactly beads (a first send of none leaves the graph the test seeded), unless they are the beads it mirrored last: what a
// keypress wrote then survives until the test hands the Model new beads.
func mirror(t *testing.T, beads []bd.Bead) {
	t.Helper()
	g := graph(t)
	if cur.synced && reflect.DeepEqual(cur.last, beads) {
		return
	}
	if !cur.synced && len(beads) == 0 {
		return // a Model with no beads yet leaves what the test seeded before it
	}
	for _, b := range g.CreatedByRun() {
		cur.made = append(cur.made, b.ID)
	}
	g.Replace(beads...)
	cur.last, cur.synced = slices.Clone(beads), true
}

// filedOf is the beads of kind that t's graph filed through the Core, oldest first, as the
// graph holds them now. A mirror's Replace clears the fake's created list, so the ids it held
// then are kept in cur.made; one the Model's beads dropped is no longer filed.
func filedOf(t *testing.T, kind contract.Kind) []bd.Bead {
	t.Helper()
	g := graph(t)
	var out []bd.Bead
	seen := map[string]bool{}
	for _, id := range cur.made {
		if seen[id] {
			continue
		}
		seen[id] = true
		if b, err := g.Show(id); err == nil && b.Kind == kind {
			out = append(out, b)
		}
	}
	for _, b := range g.CreatedByRun() {
		if !seen[b.ID] && b.Kind == kind {
			out = append(out, b)
		}
	}
	return out
}

// inMainlineRepo runs t in a fresh scratch repo whose main has a commit, so a Surgery on a
// fresh Checkpoint can cut its checkpoint/<id> branch there and nowhere near the Workspace's repo.
func inMainlineRepo(t *testing.T) {
	t.Helper()
	gittest.InScratchRepo(t)
	for _, args := range [][]string{
		{"checkout", "-q", "-b", "main"},
		{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}
