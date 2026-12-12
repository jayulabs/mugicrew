// Package session is the shared launch-cwd wiring both HITL entry points consume:
// given a bead, where does the human's spawned session run and how is
// that tree torn down. It turns the pure route.Route decision into a
// concrete cwd + teardown by touching git — the git-bearing counterpart to the
// pure, git-free route package, kept out of route so route stays checkable with
// fake beads and no git subprocess.
//
// An in-tree kind (charting/grilling → chart/<...>) runs in a fresh per-session
// worktree of its container branch; every bead-ops leaf (signal triage, spec
// slicing) runs from the repo root. The CLI signal triage verb (runInteractive)
// wraps a foreground run in Placement and tears down unconditionally on exit. The
// TUI launches through Start instead (tmux.go): a detached tmux session whose
// in-pane hitl-run wrapper tears down only on a clean exit (ADR 0037, ADR 0039 §4–5).
package session

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/cfglayer"
	"jayulabs.org/mugicrew/contexts"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/route"
)

// Placement resolves bead b's launch cwd and its teardown, per route.Route: a
// Worktree kind gets a fresh worktree of the routed container branch, a Detached
// land step one detached at its tip (teardown =
// `git worktree remove --force`, unconditional so a dirty/crashed tree still
// drops); a repo-root leaf runs from the repo root with a no-op teardown. The
// teardown is always non-nil, so a caller can defer it without a guard.
func Placement(b bd.Bead) (cwd string, teardown func(), err error) {
	cwd, _, teardown, err = placeTree(b)
	return cwd, teardown, err
}

// placeTree is Placement plus the worktree path ("" for a repo-root leaf), which the
// tmux launch hands hitl-run so a clean exit can tear exactly that tree down.
func placeTree(b bd.Bead) (cwd, worktree string, teardown func(), err error) {
	t, ok := takeBound(b.ID) // PlaceBound decided it for the guide's prompt
	if ok && t.Path != "" {
		return t.Path, t.Path, t.down, nil
	}
	d, err := route.Route(b)
	if err != nil {
		return "", "", func() {}, err
	}
	if d.Reads && !ok { // a bound Errand's fate is decided by PlaceBound at launch, never here
		return "", "", func() {}, fmt.Errorf("%s is a bound Errand: PlaceBound must run before its Start", b.Title)
	}
	if ok {
		d = route.Destination{Placement: route.RepoRoot} // landed: mainline carries the work
	}
	if d.Placement != route.RepoRoot {
		wt, td, err := CutTree(b.ID, d)
		return wt, wt, td, err
	}
	root, err := git.RepoRoot()
	return root, "", func() {}, err
}

// CutTree cuts bead id's tree at its routed d, the one cut both launch paths
// share: a route.Worktree effort/<id>, cut at its container's tip or reused to
// roll forward (Spec D2), or a route.Detached land step's tree at its
// container, which it never checks out (ADR 0102 §8). Under a repo = container the
// effort tree is a Workspace host with only the child materialized in it (Spec D4).
func CutTree(id string, d route.Destination) (path string, teardown func(), err error) {
	// the declared-repo gate comes first: a no-context launch reads one config pair
	// and no bead (ADR 0157)
	repos := declaredRepos(".")
	if d.Placement == route.Detached {
		ref := d.Branch
		kind, cid := git.ParseBranchName(d.Branch)
		var c bd.Bead
		if len(repos) > 0 || (kind == string(contract.KindChart) && cid == id) {
			var err error
			if c, err = bd.Show(cid); err != nil {
				return "", nil, err
			}
		}
		// A landed Chart's own dispatch (its speccing session) reads the landed commit,
		// never the Chart branch's head, which may hold later files or be deleted.
		if kind == string(contract.KindChart) && cid == id {
			sha, landed, err := ChartLandedSha(c)
			if foreign := (*git.ForeignLanding)(nil); errors.As(err, &foreign) {
				landed, err = false, nil // reconcile holds it; the cut stays at the branch
			}
			if err != nil {
				return "", nil, err
			}
			if landed {
				ref = sha
			}
		}
		if len(repos) > 0 {
			if r, dir := contexts.RepoDirOf(c); r != "" {
				return cutNestedLand(ref, r, dir)
			}
		}
		return git.NewDetachedWorktree(ref)
	}
	if len(repos) > 0 && d.Container != "" {
		_, cid := git.ParseBranchName(d.Container)
		c, err := bd.Show(cid)
		if err != nil {
			return "", nil, err
		}
		if r, dir := contexts.RepoDirOf(c); r != "" {
			return cutNested(id, d, r, dir)
		}
	}
	return git.NewEffortWorktree(id, d.Container, d.Tip)
}

// ChartLandedSha is a seam (a test outside the package stubs it, as it does
// git.NewDetachedWorktree) over chartLandedSha, which reads mainline with git.
var ChartLandedSha = chartLandedSha

// chartLandedSha is the commit chart landed at: its Anchor: pin, else the commit
// carrying its "Chart: <id>" trailer on mainline (landed false when neither).
func chartLandedSha(chart bd.Bead) (sha string, landed bool, err error) {
	if sha, ok := git.ParseAnchor(chart.Description); ok {
		return sha, true, nil
	}
	return contexts.Landed(chart, git.TrailerFor(string(contract.KindChart), chart.ID), git.LandedBase)
}

// declaredRepos is the repo = table, a seam so a test counts who reads config.
var declaredRepos = cfglayer.Repos

// cutNestedLand is the land tree of a repo = container (Spec D4): the host detached at
// Workspace mainline, plus the child detached at branch's tip at <host>/<dir>, where
// Compose runs. Teardown is child first, host second.
// It skips RequireIgnored: the child was already cut and ignored when the effort began.
func cutNestedLand(branch string, r git.Repo, dir string) (string, func(), error) {
	host, hostDown, err := git.NewDetachedWorktree(git.Mainline())
	if err != nil {
		return "", nil, err
	}
	childDown, err := r.MaterializeDetached(filepath.Join(host, dir), branch)
	if err != nil {
		hostDown()
		return "", nil, err
	}
	return host, func() { childDown(); hostDown() }, nil
}

// cutNested is CutTree under a repo = container: the host detached at Workspace
// mainline, then the child materialized at <host>/<dir>. Teardown is child first,
// host second; a failed materialize brings the host down.
func cutNested(id string, d route.Destination, r git.Repo, dir string) (string, func(), error) {
	if err := git.RequireIgnored(dir); err != nil {
		return "", nil, err
	}
	host, hostDown, err := git.NewDetachedWorktree(git.Mainline())
	if err != nil {
		return "", nil, err
	}
	childDown, err := r.Materialize(filepath.Join(host, dir), id, d.Container, d.Tip)
	if err != nil {
		hostDown()
		return "", nil, err
	}
	return host, func() { childDown(); hostDown() }, nil
}

// BoundTree is a bound Errand's placement. Path is where the guide's Steps run and Sha
// the Checkpoint tip it was cut at (read off the tree, so a push racing the cut never
// disagrees with what the tree holds); down is the teardown. A binding whose Checkpoint
// landed has no tree: Path is "", the guide runs at the repo root, and Landed names
// that Checkpoint for the prompt's note.
type BoundTree struct {
	Path, Sha, Landed string
	down              func()
}

// treeHead is the commit a cut tree's HEAD is at, a seam for tests with a fake cut.
var treeHead = func(path string) (string, error) { return git.Repo(path).Head("HEAD") }

// checkpointLanded reads whether cp's Checkpoint: trailer is on its mainline (the
// Context's landed reading), a seam for tests.
var checkpointLanded = func(cp bd.Bead) (bool, error) {
	_, landed, err := contexts.Landed(cp, git.TrailerFor(string(contract.KindCheckpoint), cp.ID), git.LandedBase)
	return landed, err
}

// pending holds placements PlaceBound made that no Start has taken yet, by bead id:
// Brook's prompt names the tree, so it is cut before the launch command is composed.
var pending = struct {
	sync.Mutex
	m map[string]BoundTree
}{m: map[string]BoundTree{}}

// PlaceBound places bead b when b is a bound Errand (route reads it as a Detached
// reader of its Checkpoint's branch) and holds the result for the Start that follows,
// which takes it instead of placing again. The binding's fate is resolved first, at
// every launch: an open Checkpoint is cut at its current tip; a landed one cuts nothing
// (the guide runs at the repo root, t.Landed set); one closed without landing, or
// stranded, refuses the launch. ok is false, with nothing cut, for any other bead. A
// caller whose launch fails before Start calls ReleaseBound.
func PlaceBound(b bd.Bead) (t BoundTree, ok bool, err error) {
	d, err := route.Route(b)
	if err != nil || !d.Reads {
		return BoundTree{}, false, err
	}
	ReleaseBound(b.ID) // a stale cut of an earlier attempt
	if t, err = placeBoundFate(b, d); err != nil {
		return BoundTree{}, false, err
	}
	pending.Lock()
	pending.m[b.ID] = t
	pending.Unlock()
	return t, true, nil
}

// placeBoundFate resolves the bound Checkpoint's fate, then cuts or not.
func placeBoundFate(b bd.Bead, d route.Destination) (BoundTree, error) {
	_, cid := git.ParseBranchName(d.Branch)
	cp, err := bd.Show(cid)
	if err != nil {
		return BoundTree{}, err
	}
	landed, err := checkpointLanded(cp)
	if err != nil {
		return BoundTree{}, err
	}
	if landed {
		// A strand landed the Checkpoint early: mainline lacks the stranded work, so a
		// Checkpoint with a Remnant is not landed whole (ADR 0505 §5-6, Spec Further Notes).
		rem, has, err := bd.RemnantOf(cid)
		if err != nil {
			return BoundTree{}, err
		}
		switch {
		case has && rem.Open():
			return BoundTree{}, fmt.Errorf("%s is bound to Checkpoint %s, which landed stranded: its Remnant %s is still open", b.Title, cp.Title, rem.Title)
		case has:
			return BoundTree{}, fmt.Errorf("%s is bound to Checkpoint %s, which landed stranded and its Remnant %s closed (%s): the stranded work is not on mainline", b.Title, cp.Title, rem.Title, rem.CloseReason)
		}
		return BoundTree{Landed: cid}, nil
	}
	if !cp.Open() {
		return BoundTree{}, fmt.Errorf("%s is bound to Checkpoint %s, which closed without landing (%s)", b.Title, cp.Title, cp.CloseReason)
	}
	path, down, err := CutTree(b.ID, d)
	if err != nil {
		return BoundTree{}, err
	}
	head := path
	if len(declaredRepos(".")) > 0 {
		if child := contexts.ChildTree(cp, path); child != "" {
			head = child
		}
	}
	sha, err := treeHead(head)
	if err != nil {
		down()
		return BoundTree{}, err
	}
	return BoundTree{Path: path, Sha: sha, down: down}, nil
}

// ReleaseBound tears down the tree PlaceBound cut for id when no Start took it.
func ReleaseBound(id string) {
	if t, ok := takeBound(id); ok && t.down != nil {
		t.down()
	}
}

func takeBound(id string) (BoundTree, bool) {
	pending.Lock()
	defer pending.Unlock()
	t, ok := pending.m[id]
	delete(pending.m, id)
	return t, ok
}
