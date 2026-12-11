package loop

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/git"
)

// sweepFixture stubs the sweep's seams: repos' branch lists, the worktree read, the
// ancestor check and the delete, recording each delete as "repo branch".
type sweepFixture struct {
	branches map[git.Repo][]string
	checked  map[git.Repo]map[string]bool
	checkErr map[git.Repo]error
	off      map[string]bool // "repo branch" tips off mainline
	refuse   map[string]error
	dels     []string
}

func newSweepFixture(t *testing.T, repos ...git.Repo) *sweepFixture {
	t.Helper()
	oR, oB, oC, oA, oD := sweepRepos, sweepBranches, sweepCheckedOut, sweepOnMainline, sweepDelete
	t.Cleanup(func() { sweepRepos, sweepBranches, sweepCheckedOut, sweepOnMainline, sweepDelete = oR, oB, oC, oA, oD })
	f := &sweepFixture{branches: map[git.Repo][]string{}, checked: map[git.Repo]map[string]bool{}, checkErr: map[git.Repo]error{}, off: map[string]bool{}, refuse: map[string]error{}}
	sweepRepos = func() []git.Repo { return repos }
	sweepBranches = func(r git.Repo) ([]string, error) { return f.branches[r], nil }
	sweepCheckedOut = func(r git.Repo) (map[string]bool, error) { return f.checked[r], f.checkErr[r] }
	sweepOnMainline = func(r git.Repo, b string) bool { return !f.off[string(r)+" "+b] }
	sweepDelete = func(r git.Repo, b string) error {
		f.dels = append(f.dels, string(r)+" "+b)
		return f.refuse[string(r)+" "+b]
	}
	return f
}

func TestSweepDeletesGoneBeadsOnMainline(t *testing.T) {
	f := newSweepFixture(t, "")
	f.branches[""] = []string{"chart/gone-c", "checkpoint/gone-k"}
	bdtest.New(t)
	evs := captureEvents(t)
	sweepContainerBranches()
	if want := []string{" chart/gone-c", " checkpoint/gone-k"}; !slices.Equal(f.dels, want) {
		t.Errorf("deletes = %v, want %v", f.dels, want)
	}
	if n := countEvents(*evs, "branch.deleted"); n != 2 {
		t.Errorf("branch.deleted = %d, want 2: %+v", n, *evs)
	}
}

func TestSweepKeepsBranchesWithABead(t *testing.T) {
	f := newSweepFixture(t, "")
	f.branches[""] = []string{"chart/open", "chart/closed", "checkpoint/draft"}
	bdtest.New(t, bd.Bead{ID: "open", Status: "open"}, bd.Bead{ID: "closed", Status: "closed"}, bd.Bead{ID: "draft", Status: "deferred"})
	evs := captureEvents(t)
	sweepContainerBranches()
	if len(f.dels) != 0 || len(*evs) != 0 {
		t.Errorf("deletes = %v, events = %+v, want none", f.dels, *evs)
	}
}

func TestSweepKeepsWorkCheckedOutAndOtherRefsSilently(t *testing.T) {
	f := newSweepFixture(t, "")
	f.branches[""] = []string{"chart/work", "chart/tree", "effort/e1", "feature/x", "chart/free"}
	f.off[" chart/work"] = true
	f.checked[""] = map[string]bool{"chart/tree": true}
	bdtest.New(t)
	evs := captureEvents(t)
	sweepContainerBranches()
	if want := []string{" chart/free"}; !slices.Equal(f.dels, want) {
		t.Errorf("deletes = %v, want %v", f.dels, want)
	}
	if n := countEvents(*evs, "branch.deleted"); n != 1 || len(*evs) != 1 {
		t.Errorf("events = %+v, want one branch.deleted", *evs)
	}
}

func TestSweepRecordsARefusedDeleteAsKept(t *testing.T) {
	f := newSweepFixture(t, "")
	f.branches[""] = []string{"chart/a"}
	f.refuse[" chart/a"] = errors.New("boom")
	bdtest.New(t)
	evs := captureEvents(t)
	sweepContainerBranches()
	if n := countEvents(*evs, "branch.kept"); n != 1 || len(*evs) != 1 {
		t.Errorf("events = %+v, want one branch.kept", *evs)
	}
}

func TestSweepKeepsEverythingWhenTheGraphReadFails(t *testing.T) {
	f := newSweepFixture(t, "")
	f.branches[""] = []string{"chart/a"}
	g := bdtest.New(t)
	g.FailOn("List", "*", errors.New("bd down"))
	evs := captureEvents(t)
	sweepContainerBranches()
	if len(f.dels) != 0 {
		t.Errorf("deletes = %v, want none", f.dels)
	}
	if n := countEvents(*evs, "branch.reap_failed"); n != 1 {
		t.Errorf("events = %+v, want one warning", *evs)
	}
}

func TestSweepWorktreeReadErrorKeepsOnlyThatRepo(t *testing.T) {
	f := newSweepFixture(t, "", "/ws/child")
	f.branches[""] = []string{"chart/a"}
	f.branches["/ws/child"] = []string{"chart/b"}
	f.checkErr[""] = errors.New("no worktree list")
	bdtest.New(t)
	captureEvents(t)
	sweepContainerBranches()
	if want := []string{"/ws/child chart/b"}; !slices.Equal(f.dels, want) {
		t.Errorf("deletes = %v, want %v", f.dels, want)
	}
}

func TestSweepJudgesAChildBranchAgainstTheChild(t *testing.T) {
	f := newSweepFixture(t, "", "/ws/child")
	f.branches[""] = []string{"chart/a"}
	f.branches["/ws/child"] = []string{"chart/a2"}
	f.off["/ws/child chart/a2"] = true
	bdtest.New(t)
	captureEvents(t)
	sweepContainerBranches()
	if want := []string{" chart/a"}; !slices.Equal(f.dels, want) {
		t.Errorf("deletes = %v, want %v", f.dels, want)
	}
}

func countEvents(evs []eventlogtest.Event, name string) int {
	n := 0
	for _, e := range evs {
		if e.Name == name {
			n++
		}
	}
	return n
}

// With real git: a chart cut at mainline with no bead goes, in the Workspace and the
// child; one with a commit on it survives.
func TestSweepWithRealGit(t *testing.T) {
	ws := t.TempDir()
	g := func(dir string, args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e.com", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	g(ws, "init", "-q", "-b", "main")
	os.MkdirAll(filepath.Join(ws, ".mugicrew"), 0o755)
	os.WriteFile(filepath.Join(ws, ".mugicrew", "config.toml"), []byte("[context.child]\nrepo = \"child\"\n"), 0o644)
	g(ws, "add", ".")
	g(ws, "commit", "-q", "-m", "root")
	child := filepath.Join(ws, "child")
	os.Mkdir(child, 0o755)
	g(child, "init", "-q", "-b", "main")
	g(child, "commit", "-q", "--allow-empty", "-m", "root")
	for _, dir := range []string{ws, child} {
		g(dir, "branch", "chart/bare")
		g(dir, "branch", "checkpoint/bare")
		g(dir, "branch", "chart/work")
		g(dir, "switch", "-q", "chart/work")
		g(dir, "commit", "-q", "--allow-empty", "-m", "work")
		g(dir, "switch", "-q", "main")
	}
	t.Chdir(ws)
	bdtest.New(t)
	captureEvents(t)
	oR := sweepRepos
	t.Cleanup(func() { sweepRepos = oR })
	sweepRepos = workspaceAndChildRepos
	sweepContainerBranches()
	for _, dir := range []string{ws, child} {
		out, err := exec.Command("git", "-C", dir, "branch", "--format=%(refname:short)").Output()
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Fields(string(out)); !slices.Equal(got, []string{"chart/work", "main"}) {
			t.Errorf("%s branches = %v, want chart/work and main", dir, got)
		}
	}
}
