package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contexts/contextstest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
)

func openCheckpoint() bd.Bead {
	return bd.Bead{ID: "cp", Title: "The Checkpoint", Kind: contract.KindCheckpoint, Status: "open"}
}

func boundErrandBead() bd.Bead {
	return bd.Bead{ID: "er", Kind: contract.KindErrand, Labels: []string{"checkpoint:cp"}}
}

// A bound Errand's tree is cut detached at the Checkpoint branch's tip, the sha read
// off the tree; the tree holds no branch, and Start takes the cut rather than cutting again.
func TestPlaceBoundCutsADetachedTreeAtTheCheckpointTip(t *testing.T) {
	bdtest.New(t, openCheckpoint())
	repo := t.TempDir()
	g := func(dir string, args ...string) string { return contextstest.Git(t, dir, args...) }
	g(repo, "init", "-q", "-b", "main")
	g(repo, "commit", "-q", "--allow-empty", "-m", "root")
	g(repo, "branch", "checkpoint/cp")
	g(repo, "commit", "-q", "--allow-empty", "-m", "mainline moves on")
	t.Chdir(repo)
	tip := g(repo, "rev-parse", "checkpoint/cp")

	tree, ok, err := PlaceBound(boundErrandBead())
	if err != nil || !ok {
		t.Fatalf("PlaceBound = %v, %v", ok, err)
	}
	t.Cleanup(func() { ReleaseBound("er") })
	if tree.Sha != tip {
		t.Errorf("sha = %s, want the Checkpoint tip %s", tree.Sha, tip)
	}
	if head := g(tree.Path, "rev-parse", "HEAD"); head != tip {
		t.Errorf("tree HEAD = %s, want %s", head, tip)
	}
	if br := g(tree.Path, "branch", "--show-current"); br != "" {
		t.Errorf("tree is on branch %q, want detached", br)
	}
	cwd, wt, down, err := placeTree(boundErrandBead())
	if err != nil || cwd != tree.Path || wt != tree.Path {
		t.Fatalf("placeTree = %q %q %v, want the pre-cut tree %s", cwd, wt, err, tree.Path)
	}
	// the live tree holds no branch, so integrate onto the Checkpoint is never Held
	if h, held, err := git.WorktreeOn("checkpoint/cp"); err != nil || held {
		t.Errorf("WorktreeOn(checkpoint/cp) = %v, %v, %v with the tree live; want no holder", h, held, err)
	}
	down()
	if _, err := os.Stat(tree.Path); err == nil {
		t.Error("teardown left the tree")
	}
}

// Any other bead cuts nothing.
func TestPlaceBoundIgnoresOtherBeads(t *testing.T) {
	for _, b := range []bd.Bead{
		{ID: "er", Kind: contract.KindErrand},
		{ID: "er", Kind: contract.KindErrand, Parent: "init", Labels: []string{"order:before-land"}},
		{ID: "b", Kind: contract.KindBuild, Parent: "cp"},
	} {
		if _, ok, err := PlaceBound(b); ok || err != nil {
			t.Errorf("PlaceBound(%s %v) = %v, %v; want nothing cut", b.Kind, b.Labels, ok, err)
		}
	}
}

// Under a repo = Checkpoint the cut is the nested land cut: the host detached at
// mainline, the child detached at the Checkpoint tip.
func TestPlaceBoundNestedCutsTheChildAtTheCheckpointTip(t *testing.T) {
	_, kid := contextstest.Workspace(t)
	bdtest.New(t, bd.Bead{ID: "cp", Title: "cp", Kind: contract.KindCheckpoint, Status: "open", Labels: []string{contextstest.Label}})
	contextstest.Git(t, kid, "branch", "checkpoint/cp")
	contextstest.Git(t, kid, "checkout", "-q", "checkpoint/cp")
	contextstest.Git(t, kid, "commit", "-q", "--allow-empty", "-m", "built")
	contextstest.Git(t, kid, "checkout", "-q", "main")
	tip := contextstest.Git(t, kid, "rev-parse", "checkpoint/cp")

	tree, ok, err := PlaceBound(boundErrandBead())
	if err != nil || !ok {
		t.Fatalf("PlaceBound = %v, %v", ok, err)
	}
	if tree.Sha != tip {
		t.Errorf("sha = %s, want the child's Checkpoint tip %s", tree.Sha, tip)
	}
	if head := contextstest.Git(t, filepath.Join(tree.Path, "kid"), "rev-parse", "HEAD"); head != tip {
		t.Errorf("child tree HEAD = %s, want %s", head, tip)
	}
	ReleaseBound("er")
	if _, err := os.Stat(tree.Path); err == nil {
		t.Error("ReleaseBound left the host")
	}
	if out, _ := exec.Command("git", "-C", kid, "worktree", "list").Output(); strings.Count(string(out), "\n") != 1 {
		t.Errorf("child still lists a linked tree: %s", out)
	}
}

// A bound Errand is relaunched, never resumed: Resume refuses it before spawning anything.
func TestResumeRefusesABoundErrand(t *testing.T) {
	stubServer(t)
	stubDrafts(t, nil)
	bdtest.New(t, openCheckpoint())
	err := Resume(boundErrandBead(), Info{Session: "s1", Worktree: t.TempDir()}, okResume{})
	if err == nil || !strings.Contains(err.Error(), "bound Errand") {
		t.Fatalf("err = %v, want the bound-Errand refusal", err)
	}
}

// stubFate fakes the landed reading and counts the tree cuts.
func stubFate(t *testing.T, landed bool) *int {
	t.Helper()
	origLanded, origNew, origRepos := checkpointLanded, git.NewDetachedWorktree, declaredRepos
	t.Cleanup(func() { checkpointLanded, git.NewDetachedWorktree, declaredRepos = origLanded, origNew, origRepos })
	checkpointLanded = func(bd.Bead) (bool, error) { return landed, nil }
	declaredRepos = func(string) map[string]string { return nil }
	cuts := 0
	git.NewDetachedWorktree = func(string) (string, func(), error) { cuts++; return t.TempDir(), func() {}, nil }
	return &cuts
}

// A binding whose Checkpoint landed cuts no tree: the guide runs at the repo root and
// the prompt is told which Checkpoint landed.
func TestPlaceBoundLandedRunsAtTheRepoRootWithNoTree(t *testing.T) {
	repo := t.TempDir()
	contextstest.Git(t, repo, "init", "-q", "-b", "main")
	t.Chdir(repo)
	for _, status := range []string{"open", "closed"} { // landed, whether or not the bead is closed yet
		cp := openCheckpoint()
		cp.Status = status
		bdtest.New(t, cp)
		cuts := stubFate(t, true)
		tree, ok, err := PlaceBound(boundErrandBead())
		if err != nil || !ok || tree.Path != "" || tree.Landed != "cp" {
			t.Fatalf("%s: PlaceBound = %+v, %v, %v; want no tree, Landed cp", status, tree, ok, err)
		}
		cwd, wt, _, err := placeTree(boundErrandBead())
		if err != nil || wt != "" || cwd == "" || *cuts != 0 {
			t.Errorf("%s: placeTree = %q %q %v with %d cuts, want the repo root and no worktree", status, cwd, wt, err, *cuts)
		}
	}
}

// A Checkpoint closed without landing refuses the launch, naming it and its reason,
// before any tree is cut; so does a stranded one, open Remnant or exited.
func TestPlaceBoundRefusals(t *testing.T) {
	closed := openCheckpoint()
	closed.Status, closed.CloseReason = "closed", "obsolete: superseded"
	remnant := func(status, reason string) bd.Bead {
		return bd.Bead{ID: "rem", Title: "Remnant of The Checkpoint", Kind: contract.KindRemnant, Status: status, CloseReason: reason, Related: []string{"cp"}}
	}
	for _, c := range []struct {
		name   string
		beads  []bd.Bead
		landed bool
		want   []string
	}{
		{"closed unlanded", []bd.Bead{closed}, false, []string{"The Checkpoint", "obsolete: superseded"}},
		{"open remnant", []bd.Bead{openCheckpoint(), remnant("open", "")}, true, []string{"Remnant of The Checkpoint", "still open"}},
		{"offshoot", []bd.Bead{openCheckpoint(), remnant("closed", "offshoot: sig")}, true, []string{"Remnant of The Checkpoint", "offshoot: sig"}},
		{"drop", []bd.Bead{openCheckpoint(), remnant("closed", "dropped")}, true, []string{"Remnant of The Checkpoint", "dropped"}},
	} {
		bdtest.New(t, c.beads...)
		cuts := stubFate(t, c.landed)
		_, ok, err := PlaceBound(boundErrandBead())
		if err == nil || ok {
			t.Errorf("%s: PlaceBound = %v, %v; want a refusal", c.name, ok, err)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: err = %q, want it to name %q", c.name, err, w)
			}
		}
		if _, _, _, err := placeTree(boundErrandBead()); err == nil {
			t.Errorf("%s: a Start without a PlaceBound was not refused", c.name)
		}
		if *cuts != 0 {
			t.Errorf("%s: %d trees cut, want none", c.name, *cuts)
		}
	}
}
