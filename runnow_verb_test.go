package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/dispatch"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/launch"
	"jayulabs.org/mugicrew/loop"
	"jayulabs.org/mugicrew/runnow"
	"jayulabs.org/mugicrew/session"
)

// runNowWorld seeds a graph and runs the verb against the TUI's shared wiring with the host
// start faked (no test forks the test binary). started counts host starts; startErr fails one.
type runNowWorld struct {
	fake     *bdtest.Fake
	started  int
	common   string // the host spawn's common dir, a temp dir
	startErr error
}

func newRunNowWorld(t *testing.T, beads ...bd.Bead) *runNowWorld {
	t.Helper()
	t.Setenv(eventlog.EffortEnv, "") // a test run from inside a crew session is no crewmate's
	t.Setenv("BEADS_DIR", t.TempDir())
	stubCommonDir(t)
	t.Cleanup(dispatch.PinNoSyncRemote())
	w := &runNowWorld{fake: bdtest.New(t, beads...), common: t.TempDir()}
	// not Profiled: the profile gate would read the ambient git checkout
	seam(t, &runNowCtx, func() contract.Ctx { return struct{ contract.Ctx }{newCtx()} })
	base := runNowIO
	seam(t, &runNowIO, func() runnow.IO {
		io := base()
		io.StampModes = func([]bd.Bead) {}
		io.Sessions = func() (map[string]session.Info, error) { return nil, nil }
		io.Orphans = func([]bd.Bead) map[string]bool { return nil }
		io.LandHold = func() string { return "" }
		io.Launch = func() launch.IO { return launch.IO{} }
		io.CommonDir = func() (string, error) { return w.common, nil } // the tui's own seam, not git.CommonDir
		io.WorktreeOn = func(bd.Bead, string) (git.Holder, bool, error) { return git.Holder{}, false, nil }
		io.StartHost = func(*exec.Cmd) error { w.started++; return w.startErr }
		return io
	})
	return w
}

func (w *runNowWorld) run(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := runRunNow(args, &out, &errb)
	return code, out.String(), errb.String()
}

func seam[T any](t *testing.T, p *T, v T) {
	t.Helper()
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

func research(id string, labels ...string) bd.Bead {
	return bd.Bead{ID: id, Title: "t " + id, Kind: contract.KindResearch, Status: "open", Labels: labels}
}

func TestRunNowClaimsSpawnsAndReports(t *testing.T) {
	w := newRunNowWorld(t, research("mc-r"))
	code, out, errs := w.run("mc-r")
	if code != 0 || errs != "" || !strings.HasPrefix(out, "mc-r: running, output ") || !strings.HasSuffix(out, "run-mc-r.out\n") || !strings.Contains(out, w.common) {
		t.Fatalf("%d %q %q", code, out, errs)
	}
	if got := w.fake.Bead("mc-r").Status; got != "in_progress" || w.started != 1 {
		t.Errorf("status %q, %d host starts", got, w.started)
	}
}

func TestRunNowJSON(t *testing.T) {
	w := newRunNowWorld(t, research("mc-r"))
	code, out, errs := w.run("--json", "mc-r")
	var o struct{ Bead, Result, Effort, Output string }
	if err := json.Unmarshal([]byte(out), &o); code != 0 || errs != "" || err != nil ||
		o.Bead != "mc-r" || o.Result != "running" || o.Effort == "" || !strings.HasSuffix(o.Output, "run-mc-r.out") {
		t.Fatalf("%d %q %q %v", code, out, errs, err)
	}
}

func TestRunNowRefusalsClaimNothing(t *testing.T) {
	for _, c := range []struct {
		name  string
		beads []bd.Bead
		want  string
	}{
		{"initiative", []bd.Bead{{ID: "mc-r", Kind: contract.KindInitiative, Container: true, Status: "open"}}, "a container with no effort to run"},
		{"legacy tasks", []bd.Bead{research("mc-r"), {ID: "mc-old", Status: "open", Labels: []string{"kind:task"}}}, "mugicrew doctor fix"},
		{"manual pause", []bd.Bead{research("mc-r", "paused:manual")}, "paused:manual"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newRunNowWorld(t, c.beads...)
			code, out, errs := w.run("mc-r")
			if code != 1 || out != "" || !strings.Contains(errs, c.want) || w.started != 0 || w.fake.Bead("mc-r").Status == "in_progress" {
				t.Errorf("%d %q %q started %d", code, out, errs, w.started)
			}
		})
	}
}

func TestRunNowPoolFullRefuses(t *testing.T) {
	beads := []bd.Bead{research("mc-r")}
	for i := range loop.Pool(".") {
		beads = append(beads, bd.Bead{ID: fmt.Sprintf("mc-busy%d", i), Kind: contract.KindBuild, Status: "in_progress"})
	}
	w := newRunNowWorld(t, beads...)
	code, _, errs := w.run("mc-r")
	if code != 1 || !strings.Contains(errs, "AFK pool full") || !strings.Contains(errs, "mc-r will run once an AFK effort finishes") || w.started != 0 || w.fake.Bead("mc-r").Status == "in_progress" {
		t.Errorf("%d %q started %d", code, errs, w.started)
	}
}

func TestRunNowCrewmateCallerRefused(t *testing.T) {
	w := newRunNowWorld(t, research("mc-r"))
	t.Setenv(eventlog.EffortEnv, "e-1")
	code, out, errs := w.run("mc-r")
	if code != 1 || out != "" || errs != "run-now: refused: a crewmate cannot run beads — not run\n" || w.started != 0 || w.fake.Bead("mc-r").Status == "in_progress" {
		t.Errorf("%d %q %q", code, out, errs)
	}
}

func TestRunNowUsageErrors(t *testing.T) {
	w := newRunNowWorld(t, research("mc-r"))
	for _, args := range [][]string{nil, {"--bogus", "mc-r"}, {"mc-r", "extra"}} {
		if code, out, errs := w.run(args...); code != 1 || out != "" || errs != runNowUsage+"\n" {
			t.Errorf("%v: %d %q %q", args, code, out, errs)
		}
	}
}

func TestRunNowSpawnFailureUnclaims(t *testing.T) {
	w := newRunNowWorld(t, research("mc-r"))
	w.startErr = errors.New("no fork")
	code, out, errs := w.run("mc-r")
	if code != 1 || out != "" || !strings.Contains(errs, "failed to start: no fork") || w.fake.Bead("mc-r").Status == "in_progress" {
		t.Errorf("%d %q %q status %q", code, out, errs, w.fake.Bead("mc-r").Status)
	}
}

// Each flag answers only its own cause: a blocked bead given --allow-behind and a behind
// bead given --allow-blocked are refused, and each runs with its own flag.
func TestRunNowFlagPerCause(t *testing.T) {
	blocked := []bd.Bead{{ID: "mc-dep", Title: "the dep", Kind: contract.KindResearch, Status: "open"}, research("mc-r")}
	blocked[1].BlockedBy = []string{"mc-dep"}
	t.Run("blocked: refused without its flag, --allow-behind is no stand-in", func(t *testing.T) {
		for _, args := range [][]string{{"mc-r"}, {"mc-r", "--allow-behind"}} {
			w := newRunNowWorld(t, blocked...)
			code, _, errs := w.run(args...)
			if code != 1 || !strings.Contains(errs, "mc-dep") || !strings.Contains(errs, "--allow-blocked") || w.started != 0 || w.fake.Bead("mc-r").Status == "in_progress" {
				t.Errorf("%v: %d %q", args, code, errs)
			}
		}
	})
	t.Run("blocked: runs with --allow-blocked", func(t *testing.T) {
		w := newRunNowWorld(t, blocked...)
		code, out, errs := w.run("mc-r", "--allow-blocked")
		if code != 0 || !strings.Contains(out, "mc-r: running") || errs != "" || w.fake.Bead("mc-r").Status != "in_progress" {
			t.Errorf("%d %q %q", code, out, errs)
		}
	})
}

// behindView is the live view with a landed blocker's Checkpoint missing its land commit.
type behindView struct{ loop.View }

func (behindView) Landed(bd.Bead) (loop.Trailer, error) {
	return loop.Trailer{Landed: true, Sha: "land1"}, nil
}
func (behindView) CheckpointTip(string) (string, error)           { return "tip", nil }
func (behindView) Contains(bd.Bead, string, string) (bool, error) { return false, nil }
func (behindView) SameRepo(a, b bd.Bead) bool                     { return true }

func behindGraph(extra ...string) []bd.Bead {
	return []bd.Bead{
		{ID: "mc-cp", Kind: contract.KindCheckpoint, Container: true, Status: "open"},
		{ID: "mc-ocp", Kind: contract.KindCheckpoint, Container: true, Status: "closed"},
		{ID: "mc-dep", Title: "landed dep", Kind: contract.KindBuild, Status: "closed", Parent: "mc-ocp"},
		{ID: "mc-open", Title: "open dep", Kind: contract.KindBuild, Status: "open", Parent: "mc-cp"},
		{ID: "mc-b", Title: "the build", Kind: contract.KindBuild, Status: "open", Parent: "mc-cp", BlockedBy: append([]string{"mc-dep"}, extra...)},
	}
}

func TestRunNowBehindMainlineFlag(t *testing.T) {
	world := func(t *testing.T, beads []bd.Bead) *runNowWorld {
		w := newRunNowWorld(t, beads...)
		base := runNowIO
		seam(t, &runNowIO, func() runnow.IO {
			io := base()
			nv := io.NewView
			io.NewView = func(e func() *git.EffortSet, seed ...[]bd.Bead) loop.View { return behindView{nv(e, seed...)} }
			return io
		})
		return w
	}
	for _, c := range []struct {
		name  string
		extra []string
		args  []string
		want  string // "" runs
	}{
		{"behind refused bare", nil, []string{"mc-b"}, "--allow-behind"},
		{"behind refused with only --allow-blocked", nil, []string{"mc-b", "--allow-blocked"}, "--allow-behind"},
		{"behind runs with its flag", nil, []string{"mc-b", "--allow-behind"}, ""},
		{"blocked and behind: --allow-blocked alone is refused", []string{"mc-open"}, []string{"mc-b", "--allow-blocked"}, "--allow-behind"},
		{"blocked and behind: --allow-behind alone is refused", []string{"mc-open"}, []string{"mc-b", "--allow-behind"}, "--allow-blocked"},
		{"blocked and behind: both flags run", []string{"mc-open"}, []string{"mc-b", "--allow-blocked", "--allow-behind"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := world(t, behindGraph(c.extra...))
			code, out, errs := w.run(c.args...)
			running := w.fake.Bead("mc-b").Status == "in_progress"
			if c.want == "" && (code != 0 || !running || !strings.Contains(out, "mc-b: running") || w.started != 1) ||
				c.want != "" && (code != 1 || running || out != "" || !strings.Contains(errs, c.want) || w.started != 0) {
				t.Errorf("%d %q %q running %v", code, out, errs, running)
			}
		})
	}
}
