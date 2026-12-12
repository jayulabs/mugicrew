package runnow

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/dispatch"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/liveness"
	"jayulabs.org/mugicrew/loop"
	"jayulabs.org/mugicrew/session"
)

func TestMain(m *testing.M) {
	eventlogtest.Discard()
	bd.PinActor(bdtest.Actor)
	loop.ReadAutoApprove = func() loop.AutoApprove { return loop.AutoApprove{Source: "default"} }
	loop.ReadApprovalRules = func() loop.ApprovalRules { return loop.ApprovalRules{} }
	os.Exit(m.Run())
}

// fakeIO is an IO with every seam inert and no host start.
func fakeIO(common string) IO {
	return IO{
		StampModes: func([]bd.Bead) {},
		Sessions:   func() (map[string]session.Info, error) { return nil, nil },
		Orphans:    func([]bd.Bead) map[string]bool { return nil },
		LandHold:   func() string { return "" },
		NewView:    func(func() *git.EffortSet, ...[]bd.Bead) loop.View { return emptyView{} },
		Claim:      func(bd.Bead) (*liveness.Hold, error) { return nil, errors.New("claim reached") },
		TreeDirty:  func(string) (bool, error) { return false, nil },
		DropOrphan: func(string) error { return nil },
		CommonDir:  func() (string, error) { return common, nil },
		StartHost:  func(*exec.Cmd) error { return errors.New("StartHost not stubbed") },
		Hint:       func(b bd.Bead, v loop.Verdict) string { return "hint " + b.ID + " " + string(v.Cause) },
	}
}

type emptyView struct{}

func (emptyView) Children(string) ([]bd.Bead, error)             { return nil, nil }
func (emptyView) Efforts() (*git.EffortSet, error)               { return git.NewEffortSet(), nil }
func (emptyView) Landed(bd.Bead) (loop.Trailer, error)           { return loop.Trailer{}, nil }
func (emptyView) SameRepo(_, _ bd.Bead) bool                     { return true }
func (emptyView) CheckpointTip(string) (string, error)           { return "", nil }
func (emptyView) Contains(bd.Bead, string, string) (bool, error) { return true, nil }
func (emptyView) Bead(id string) (bd.Bead, error)                { return bd.Bead{}, errors.New("no bead " + id) }
func (emptyView) Blockers(bd.Bead) ([]loop.Blocker, error)       { return nil, nil }

// A full pool refuses with the TUI's words and claims nothing; a non-full one reaches the claim.
func TestClaimPoolFullClaimsNothing(t *testing.T) {
	b := bd.Bead{ID: "r1", Kind: contract.KindResearch, Status: "open"}
	var busy []bd.Bead
	for i := range loop.Pool(".") {
		busy = append(busy, bd.Bead{ID: fmt.Sprintf("busy%d", i), Kind: contract.KindBuild, Status: "in_progress"})
	}
	g := bdtest.New(t)
	g.Seed(b)
	g.Seed(busy...)
	io := fakeIO(t.TempDir())
	crews := map[string]contract.Crewmate{"nami": nil}
	r := Claim(io, nil, b, crews, false)
	if !strings.Contains(r.Status, "AFK pool full") || r.Claimed() {
		t.Errorf("result = %+v, want the pool-full refusal", r)
	}
	if got := g.Bead("r1").Status; got != "open" {
		t.Errorf("r1 is %q after a refusal, want open", got)
	}
	io.Orphans = func(bs []bd.Bead) map[string]bool {
		m := map[string]bool{}
		for _, x := range bs {
			m[x.ID] = true
		}
		return m
	}
	if r := Claim(io, nil, b, crews, false); !strings.Contains(r.Status, "claim reached") {
		t.Errorf("orphaned pool: status = %q, want the claim reached", r.Status)
	}
}

// A bead the verdict refuses is worded by the caller's Hint, and claims nothing.
func TestClaimNotRunnableUsesHint(t *testing.T) {
	b := bd.Bead{ID: "r1", Kind: contract.KindResearch, Status: "open", Labels: []string{"paused:manual"}}
	bdtest.New(t).Seed(b)
	r := Claim(fakeIO(t.TempDir()), nil, b, nil, false)
	if !strings.HasPrefix(r.Status, "hint r1 ") || r.Claimed() {
		t.Errorf("result = %+v, want the Hint's refusal", r)
	}
}

type spawnFixture struct {
	r       dispatch.Inflight
	io      IO
	common  string
	started *exec.Cmd
}

func newSpawnFixture(t *testing.T, startErr error) *spawnFixture {
	t.Helper()
	t.Setenv("BEADS_DIR", t.TempDir())
	f := &spawnFixture{common: t.TempDir()}
	b := bd.Bead{ID: "mc-r", Status: "in_progress", Assignee: bdtest.Actor}
	bdtest.New(t).Seed(b)
	hold, err := liveness.Acquire(b.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hold.Release)
	f.r = dispatch.Inflight{ID: "e1", Bead: b, Hold: hold}
	f.io = fakeIO(f.common)
	f.io.StartHost = func(c *exec.Cmd) error { f.started = c; return startErr }
	return f
}

func (f *spawnFixture) holdClosed() bool {
	_, err := f.r.Hold.File().Stat()
	return err != nil
}

// The host gets exactly the one hold as fd 3, setsid, output on run-<id>.out truncated;
// the caller's copy of the hold closes once Start returns.
func TestSpawnHostHandsOverTheHold(t *testing.T) {
	f := newSpawnFixture(t, nil)
	out := filepath.Join(f.common, "mugicrew", "run-mc-r.out")
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, []byte("stale\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd, got, err := SpawnHost(f.io, f.r)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"run", "mc-r", "--lock-fd=3"}; !slices.Equal(cmd.Args[1:], want) {
		t.Errorf("args = %v, want self + %v", cmd.Args, want)
	}
	if len(cmd.ExtraFiles) != 1 || cmd.ExtraFiles[0] != f.r.Hold.File() {
		t.Errorf("ExtraFiles = %v, want the hold alone", cmd.ExtraFiles)
	}
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.Setsid {
		t.Error("host is not setsid-detached")
	}
	if got != out {
		t.Errorf("out = %q, want %q", got, out)
	}
	if b, _ := os.ReadFile(out); len(b) != 0 {
		t.Errorf("run-mc-r.out = %q, want truncated", b)
	}
	if !f.holdClosed() {
		t.Error("the caller kept its copy of the hold after Start")
	}
}

// A Start error unclaims with run.failed and releases the hold.
func TestSpawnHostStartFailureUnclaims(t *testing.T) {
	f := newSpawnFixture(t, errors.New("fork: nope"))
	evs := eventlogtest.Capture(t)
	if _, _, err := SpawnHost(f.io, f.r); err == nil || !strings.Contains(err.Error(), "fork: nope") {
		t.Fatalf("err = %v, want the Start error", err)
	}
	if !f.holdClosed() {
		t.Error("hold not released")
	}
	names := eventlogtest.Names(*evs)
	if !slices.Contains(names, "run.failed") || !slices.Contains(names, "claim.released") {
		t.Fatalf("events = %v, want run.failed and claim.released", names)
	}
}
