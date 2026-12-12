package chopper

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/liveness"
	"jayulabs.org/mugicrew/looplock"
	"jayulabs.org/mugicrew/registry"
	"jayulabs.org/mugicrew/route"
	"jayulabs.org/mugicrew/session"
)

// stranded is the common force-stop leftover: a Build on its effort tree, still
// claimed, paused abandoned.
func stranded() bd.Bead {
	return bd.Bead{ID: "mc-a", Kind: contract.KindBuild, Parent: "mc-cp", Status: "in_progress", Labels: []string{"paused:abandoned"}}
}

// hitl is a Surgery, a HITL bead, stranded on its tree.
func hitl() bd.Bead {
	return bd.Bead{ID: "mc-a", Kind: contract.KindSurgery, Parent: "mc-cp", Status: "in_progress", Labels: []string{"paused:abandoned"}}
}

// world is the host Recover's non-bd seams read and write, with the bead and its Drafts seeded
// into a bdtest fake by stub. calls logs the non-bd seams (lock, probe, abort rebase, drop); a
// lock and a probe taken once the bead is fenced paused:recovering say so, which keeps ADR 0127's
// check → fence → re-check order proven (ADR 0463 item 1). The bd writes are read off the fake.
type world struct {
	bead               bd.Bead // seeded; a claimed (in_progress) bead is held by the test actor
	g                  *bdtest.Fake
	tree               string
	files              int
	rebase             bool // the tree is stopped mid-rebase, its HEAD detached
	after              int  // the files the tree holds once its rebase is aborted
	drafts             []string
	probe              func(n int) []int // the n-th probe's pids, n from 1
	cwd                []int
	cwdErr             error            // the cwd scan fails
	sess               session.Info     // the bead's session; zero is gone
	fail               map[string]error // a seam's name → its error: an abort rebase or drop, by the logged call
	bare               bool             // a shell with no graph dir: stub leaves BEADS_DIR unset
	calls              []string
	probes             int
	excl               []int  // the exclude set the cwd scan was handed
	loop               string // the loop lock's state; "" reads off
	branch, integrated bool   // effort/<id> exists; its tip equals its cut ref
}

// set points seam p at v until the test ends.
func set[T any](t *testing.T, p *T, v T) {
	orig := *p
	*p = v
	t.Cleanup(func() { *p = orig })
}

// seed is bead as the fake holds it: a claimed bead is held by the test actor.
func seed(b bd.Bead) bd.Bead {
	if b.Status == "in_progress" && b.Assignee == "" {
		b = bdtest.Claimed(b)
	}
	return b
}

// now is the bead as the graph holds it.
func (w *world) now() bd.Bead { return w.g.Bead(w.bead.ID) }

// drafted seeds ids as the bead's Drafts.
func (w *world) drafted(ids ...string) {
	for _, id := range ids {
		w.g.Seed(bdtest.Draft(w.bead.ID, bd.Bead{ID: id, Kind: contract.KindBuild}))
	}
}

// reset seeds b as the bead, leaving its Drafts.
func (w *world) reset(b bd.Bead) {
	w.bead = b
	w.g.Seed(seed(b))
}

// writes is the fake's calls that changed the graph, reads dropped.
func (w *world) writes() []string {
	return slices.DeleteFunc(w.g.Calls(), func(c string) bool {
		verb, _, _ := strings.Cut(c, " ")
		return slices.Contains([]string{"Show", "List", "Ready", "Edges", "Comments", "Skeleton", "SearchClosed", "GraphDir"}, verb)
	})
}

// fenced reports whether the bead stands paused:recovering now.
func (w *world) fenced() bool { return bd.PausedBy(w.now(), bd.PausedRecovering) }

// seen is name, marked once the bead is fenced.
func (w *world) seen(name string) string {
	if w.fenced() {
		return name + " fenced"
	}
	return name
}

func stub(t *testing.T, w *world) {
	t.Helper()
	if w.bare {
		t.Setenv("BEADS_DIR", "")
	} else {
		t.Setenv("BEADS_DIR", t.TempDir()) // the sandbox has no repo to resolve a graph dir from
	}
	w.g = bdtest.New(t, seed(w.bead))
	w.drafted(w.drafts...)
	write := func(name string, apply func()) error {
		w.calls = append(w.calls, name)
		if err := w.fail[name]; err != nil {
			return err
		}
		apply()
		return nil
	}
	set(t, &holderAcross, func(branch string, _ map[string]string) (git.Holder, git.Repo, error) {
		if branch != "effort/"+w.bead.ID {
			t.Errorf("tree looked up on %s, want effort/%s", branch, w.bead.ID)
		}
		if w.tree == "" {
			return git.Holder{}, "", nil
		}
		return git.Holder{Path: w.tree, Rebasing: w.rebase}, "", nil
	})
	set(t, &effortRefs, func() (*git.EffortSet, error) {
		es := git.NewEffortSet()
		es.Branches[w.bead.ID], es.Integrated[w.bead.ID] = w.branch, w.integrated
		return es, nil
	})
	set(t, &abortRebase, func(p string) error {
		return write("abort rebase "+p, func() { w.rebase, w.files = false, w.after })
	})
	set(t, &dirtyFiles, func(string) (int, error) { return w.files, nil })
	set(t, &sessions, func() (map[string]session.Info, error) {
		if !w.sess.Has() {
			return nil, nil
		}
		return map[string]session.Info{w.bead.ID: w.sess}, nil
	})
	set(t, &probe, func(string) []int {
		w.probes++
		w.calls = append(w.calls, w.seen("probe"))
		if w.probe == nil {
			return nil
		}
		return w.probe(w.probes)
	})
	set(t, &inTree, func(_ string, exclude []int) ([]int, error) {
		w.excl = exclude
		return slices.DeleteFunc(slices.Clone(w.cwd), func(p int) bool { return slices.Contains(exclude, p) }), w.cwdErr
	})
	set(t, &loopState, func() (string, error) {
		w.calls = append(w.calls, w.seen("lock"))
		if w.loop == "" {
			return looplock.Off, nil
		}
		return w.loop, nil
	})
	set(t, &lineage, func(pid int) []int { return []int{pid, 1} })
	set(t, &dropTree, func(p string) error { return write("drop "+p, func() { w.tree, w.files = "", 0 }) })
}

// Judge encodes the AFK rows of ADR 0127 §2 as amended by ADR 0391: a live
// probe or any cwd in the tree, or a held dispatcher lock, reads alive and names
// mugicrew abort, even forced. An AFK bead past those is an Orphaned claim: dead
// on a worktree or detached route, paused abandoned or not; on a repo-root route
// ambiguous without --force (never naming the loop) and forced with it. The loop
// lock and the TUI-alive read decide no AFK verdict; HITL rows are unchanged.
func TestJudge(t *testing.T) {
	ab := []string{"paused:abandoned"}
	spec := bd.Bead{ID: "mc-a", Kind: contract.KindSpec, Labels: ab}
	held := bd.Bead{ID: "mc-a", Kind: contract.KindBuild, Status: "in_progress"} // claimed, not abandoned
	const heldBy = "held by its dispatcher"
	cases := []struct {
		name string
		h    Holder
		want string // a verdict, or a substring of the refusal
	}{
		{"probe alive", Holder{Bead: stranded(), Placement: route.Worktree, LockFree: true, Probe: []int{7}}, "mugicrew abort mc-a"},
		{"cwd in the tree", Holder{Bead: stranded(), Placement: route.Worktree, LockFree: true, Cwd: []int{8, 9}}, "8 9"},
		{"cwds unreadable", Holder{Bead: stranded(), Placement: route.Worktree, LockFree: true, CwdErr: errors.New("lsof: not found")}, "can't read process cwds"},
		{"cwds unreadable, forced", Holder{Bead: stranded(), Placement: route.Worktree, LockFree: true, Force: true, CwdErr: errors.New("lsof: not found")}, "can't read process cwds"},
		{"cwd names abort", Holder{Bead: stranded(), Placement: route.Worktree, LockFree: true, Cwd: []int{8}}, "mugicrew abort mc-a"},
		{"forced, still alive", Holder{Bead: stranded(), Placement: route.Worktree, LockFree: true, Force: true, Probe: []int{7}}, "mugicrew abort mc-a"},
		{"dispatcher lock held, dead", Holder{Bead: stranded(), Placement: route.Worktree, Held: true}, heldBy},
		{"graph dir unresolvable, worktree orphan", Holder{Bead: stranded(), Placement: route.Worktree, HeldErr: errors.New("no graph")}, "can't resolve the graph dir"},
		{"dispatcher lock held, forced", Holder{Bead: stranded(), Placement: route.Worktree, LockFree: true, Held: true, Force: true}, heldBy},
		{"dispatcher lock held, forced with the loop on", Holder{Bead: stranded(), Placement: route.Worktree, Held: true, Force: true}, heldBy},
		{"dispatcher lock held, not abandoned", Holder{Bead: held, Placement: route.Worktree, LockFree: true, Held: true}, "mugicrew abort mc-a"},
		{"dispatcher lock held, in-process, forced, loop off", Holder{Bead: held, Placement: route.RepoRoot, LockFree: true, Held: true, Force: true}, "mugicrew abort mc-a"},
		{"worktree, abandoned", Holder{Bead: stranded(), Placement: route.Worktree}, Dead},
		{"detached, abandoned", Holder{Bead: bd.Bead{ID: "mc-a", Kind: contract.KindCheckpoint, Labels: ab}, Placement: route.Detached}, Dead},
		{"fenced by an earlier recover", Holder{Bead: bd.Bead{ID: "mc-a", Kind: contract.KindBuild, Labels: []string{"paused:recovering"}}, Placement: route.Worktree}, Dead},
		{"in-process, abandoned", Holder{Bead: spec, Placement: route.RepoRoot}, "pgrep -a claude"},
		{"in-process, abandoned, lock free, no TUI", Holder{Bead: spec, Placement: route.RepoRoot, LockFree: true}, "--force"},
		{"in-process, abandoned, forced", Holder{Bead: spec, Placement: route.RepoRoot, LockFree: true, Force: true}, Forced},
		{"in-process, forced with the loop on", Holder{Bead: spec, Placement: route.RepoRoot, Force: true}, Forced},
		{"in-process orphan, loop on", Holder{Bead: bd.Bead{ID: "mc-a", Kind: contract.KindSpec, Status: "in_progress"}, Placement: route.RepoRoot}, "pgrep -a claude"},
		{"worktree orphan, not abandoned, loop on", Holder{Bead: held, Placement: route.Worktree}, Dead},
		{"worktree orphan, not abandoned, loop free", Holder{Bead: held, Placement: route.Worktree, LockFree: true}, Dead},
		{"worktree orphan, abandoned, loop on", Holder{Bead: stranded(), Placement: route.Worktree}, Dead},
		{"worktree orphan, forced with the loop on", Holder{Bead: held, Placement: route.Worktree, Force: true}, Dead},
		{"dead, forced, lock free", Holder{Bead: stranded(), Placement: route.Worktree, LockFree: true, Force: true}, Dead},
		{"HITL session alive", Holder{Bead: hitl(), Session: session.Info{State: session.Alive}}, "alive"},
		{"HITL session alive and closing", Holder{Bead: hitl(), Session: session.Info{State: session.Alive, Closing: true}}, "alive"},
		{"HITL session exited", Holder{Bead: hitl(), Session: session.Info{State: session.Exited}}, "drop it from the TUI"},
		{"HITL session gone", Holder{Bead: hitl()}, Dead},
		{"HITL session gone, not abandoned", Holder{Bead: bd.Bead{ID: "mc-a", Kind: contract.KindSurgery, Status: "in_progress"}}, Dead},
		{"HITL session table unreadable", Holder{Bead: hitl(), SessionErr: errors.New("tmux: EACCES")}, "tmux: EACCES"},
		{"HITL, forced with the loop on", Holder{Bead: hitl(), Force: true}, "loop is off"},
		{"HITL, forced with the loop off", Holder{Bead: hitl(), LockFree: true, Force: true}, Dead},
		{"HITL session gone, probe alive", Holder{Bead: hitl(), Probe: []int{7}}, "mugicrew abort mc-a"},
		{"worktree AFK orphan, session table unreadable", Holder{Bead: stranded(), Placement: route.Worktree, SessionErr: errors.New("tmux: EACCES")}, Dead},
		{"worktree AFK paused:checkup, session table unreadable", Holder{Bead: bd.Bead{ID: "mc-a", Kind: contract.KindBuild, Parent: "mc-cp", Status: "in_progress", Labels: []string{"paused:checkup"}}, Placement: route.Worktree, SessionErr: errors.New("tmux: EACCES")}, "tmux: EACCES"},
		{"open AFK paused:checkup, session table unreadable", Holder{Bead: bd.Bead{ID: "mc-a", Kind: contract.KindBuild, Parent: "mc-cp", Status: "open", Labels: []string{"paused:checkup"}}, Placement: route.Worktree, SessionErr: errors.New("tmux: EACCES")}, "tmux: EACCES"},
		{"in-process AFK, session table unreadable", Holder{Bead: spec, Placement: route.RepoRoot, SessionErr: errors.New("tmux: EACCES")}, "pgrep -a claude"},
		{"kindless bead", Holder{Bead: bd.Bead{ID: "mc-a", Status: "in_progress"}}, "not a mugicrew bead"},
		{"unroutable", Holder{Bead: stranded(), RouteErr: errors.New("no parent")}, "no parent"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v, err := Judge(c.h)
			switch c.want {
			case Dead, Forced:
				if err != nil || v != c.want {
					t.Errorf("Judge = %q, %v; want %s", v, err, c.want)
				}
			default:
				var rf *Refused
				if !errors.As(err, &rf) || !strings.Contains(err.Error(), c.want) {
					t.Errorf("Judge = %q, %v; want a refusal naming %q", v, err, c.want)
				}
			}
		})
	}
}

// The full repair runs check → fence → re-check → drop tree → delete Drafts →
// unclaim → lift, prints one line per step, and logs one recover.done.
func TestRecoverRepairsInOrder(t *testing.T) {
	evs := eventlogtest.Capture(t)
	w := &world{bead: stranded(), tree: "/tmp/mugicrew-wt-1/wt", drafts: []string{"mc-d1", "mc-d2"}}
	w.bead.Labels = append(w.bead.Labels, "paused:foreign-hold")
	stub(t, w)
	r, err := Recover("mc-a", Opts{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"lock", "probe", "lock fenced", "probe fenced", "drop /tmp/mugicrew-wt-1/wt"}
	if !slices.Equal(w.calls, want) {
		t.Errorf("calls = %q\nwant    %q", w.calls, want)
	}
	if b := w.now(); b.Status != "open" || b.Assignee != "" || len(bd.PausedCauses(b)) != 0 {
		t.Errorf("bead = %+v, want unclaimed with every pause lifted", b)
	}
	if ds, _ := bd.Drafts("mc-a"); len(ds) != 0 {
		t.Errorf("Drafts left: %v", bd.IDs(ds))
	}
	lines := []string{"fenced with paused:recovering", "dropped tree /tmp/mugicrew-wt-1/wt", "deleted Drafts mc-d1, mc-d2", "unclaimed", "lifted abandoned, foreign-hold, recovering"}
	if !slices.Equal(r.Lines, lines) || len(r.Remaining) != 0 {
		t.Errorf("report = %q remaining %q, want %q", r.Lines, r.Remaining, lines)
	}
	if names := eventlogtest.Names(*evs); !slices.Equal(names, []string{"recover.done"}) {
		t.Fatalf("events = %v, want one recover.done", names)
	}
	a := (*evs)[0].Attrs
	if a["bead"] != "mc-a" || a["parent"] != "mc-cp" || a["verdict"] != "dead" || a["tree"] != "/tmp/mugicrew-wt-1/wt" ||
		a["discarded"] != false || !slices.Equal(a["drafts"].([]string), []string{"mc-d1", "mc-d2"}) ||
		a["unclaimed"] != true || !slices.Equal(a["lifted"].([]string), []string{"abandoned", "foreign-hold", "recovering"}) || len(a["remaining"].([]string)) != 0 {
		t.Errorf("recover.done = %v", a)
	}
}

// A bead with no leftover is nothing to recover: no write, no event.
func TestRecoverNothingToRecover(t *testing.T) {
	evs := eventlogtest.Capture(t)
	w := &world{bead: bd.Bead{ID: "mc-a", Kind: contract.KindBuild, Parent: "mc-cp", Status: "open", Labels: []string{"paused:foreign-hold"}}}
	stub(t, w)
	r, err := Recover("mc-a", Opts{})
	if err != nil || r.Verdict != "" || len(w.calls) != 0 || len(w.writes()) != 0 || len(*evs) != 0 {
		t.Errorf("Recover = %+v, %v; calls %q writes %q events %v, want nothing", r, err, w.calls, w.writes(), *evs)
	}
}

// Each step with no leftover is a no-op: an unclaimed abandoned bead with no tree
// and no Drafts is only fenced and lifted.
func TestRecoverSkipsAbsentLeftovers(t *testing.T) {
	eventlogtest.Capture(t)
	w := &world{bead: stranded()}
	w.bead.Status = "open"
	stub(t, w)
	r, err := Recover("mc-a", Opts{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"lock", "probe", "lock fenced", "probe fenced"}; !slices.Equal(w.calls, want) {
		t.Errorf("calls = %q, want %q", w.calls, want)
	}
	if b := w.now(); len(bd.PausedCauses(b)) != 0 || slices.Contains(w.g.Calls(), "Unclaim mc-a") || slices.ContainsFunc(w.g.Calls(), func(c string) bool { return strings.HasPrefix(c, "Delete") }) {
		t.Errorf("bead %+v, calls %q, want only the fence and its lifts", b, w.g.Calls())
	}
	if want := []string{"fenced with paused:recovering", "lifted abandoned, recovering"}; !slices.Equal(r.Lines, want) {
		t.Errorf("lines = %q, want %q", r.Lines, want)
	}
}

// A failed step logs one recover.failed naming it, leaves paused:recovering and
// returns *Failed; the re-run rolls forward from there to one recover.done.
func TestRecoverFailedStepRollsForward(t *testing.T) {
	evs := eventlogtest.Capture(t)
	boom := errors.New("bd down")
	w := &world{bead: stranded(), tree: "/tmp/mugicrew-wt-1/wt", drafts: []string{"mc-d1"}}
	stub(t, w)
	w.g.FailOn("Unclaim", "mc-a", boom)
	_, err := Recover("mc-a", Opts{})
	var f *Failed
	if !errors.As(err, &f) || f.Step != "unclaim" || !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the unclaim step failed", err)
	}
	if !strings.Contains(err.Error(), "re-run mugicrew recover mc-a") || !w.fenced() {
		t.Errorf("a failed step must leave the fence and say re-run: %v, labels %q", err, w.now().Labels)
	}
	if names := eventlogtest.Names(*evs); !slices.Equal(names, []string{"recover.failed"}) {
		t.Fatalf("events = %v, want one recover.failed", names)
	}
	if a := (*evs)[0].Attrs; a["bead"] != "mc-a" || a["step"] != "unclaim" || a["error"] != "bd down" {
		t.Errorf("recover.failed = %v", a)
	}

	w.g.Heal("Unclaim", "mc-a")
	*evs, w.calls = nil, nil
	r, err := Recover("mc-a", Opts{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"lock fenced", "probe fenced", "lock fenced", "probe fenced"}; !slices.Equal(w.calls, want) {
		t.Errorf("re-run calls = %q, want %q", w.calls, want)
	}
	if b := w.now(); b.Status != "open" || len(bd.PausedCauses(b)) != 0 {
		t.Errorf("re-run left %+v, want unclaimed and unpaused", b)
	}
	if want := []string{"unclaimed", "lifted abandoned, recovering"}; !slices.Equal(r.Lines, want) {
		t.Errorf("re-run lines = %q, want %q", r.Lines, want)
	}
	if names := eventlogtest.Names(*evs); !slices.Equal(names, []string{"recover.done"}) {
		t.Errorf("re-run events = %v, want one recover.done", names)
	}
}

// A holder that appears between check and fence is refused at the re-check, and
// the fence stays so the bead stays safe.
func TestRecoverRecheckRefusalLeavesFence(t *testing.T) {
	evs := eventlogtest.Capture(t)
	w := &world{bead: stranded(), tree: "/tmp/mugicrew-wt-1/wt", probe: func(n int) []int {
		if n == 2 {
			return []int{77}
		}
		return nil
	}}
	stub(t, w)
	_, err := Recover("mc-a", Opts{})
	var rf *Refused
	if !errors.As(err, &rf) || !strings.Contains(err.Error(), "mugicrew abort mc-a") || !strings.Contains(err.Error(), "paused:recovering stays") {
		t.Fatalf("err = %v, want refused naming abort and the fence left", err)
	}
	if want := []string{"lock", "probe", "lock fenced", "probe fenced"}; !slices.Equal(w.calls, want) || !w.fenced() || w.now().Status != "in_progress" {
		t.Errorf("calls = %q bead %+v, want the fence left and nothing repaired", w.calls, w.now())
	}
	if names := eventlogtest.Names(*evs); !slices.Equal(names, []string{"recover.refused"}) || (*evs)[0].Attrs["reason"] != err.Error() {
		t.Errorf("events = %v, want one recover.refused with the reason", *evs)
	}
}

// manual and integrate-conflict are never lifted, nor failing with no rebase
// aborted; each is reported as remaining.
func TestRecoverKeepsManualAndIntegrateConflict(t *testing.T) {
	evs := eventlogtest.Capture(t)
	w := &world{bead: stranded()}
	w.bead.Labels = append(w.bead.Labels, "paused:integrate-conflict", "paused:manual", "paused:failing")
	stub(t, w)
	r, err := Recover("mc-a", Opts{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{bd.PausedManual, bd.PausedIntegrateConflict, bd.PausedFailing}; !slices.Equal(r.Remaining, want) || !slices.Equal(bd.PausedCauses(w.now()), want) {
		t.Errorf("remaining = %q, labels %q, want %q kept", r.Remaining, w.now().Labels, want)
	}
	if got := (*evs)[0].Attrs["remaining"].([]string); !slices.Equal(got, []string{"manual", "integrate-conflict", "failing"}) {
		t.Errorf("recover.done remaining = %q", got)
	}
}

// A dirty tree is refused naming its path, writing nothing, unless Discard; with
// it the tree is dropped and the discard recorded. Nothing is ever committed.
func TestRecoverDirtyTree(t *testing.T) {
	evs := eventlogtest.Capture(t)
	w := &world{bead: stranded(), tree: "/tmp/mugicrew-wt-1/wt", files: 3}
	stub(t, w)
	_, err := Recover("mc-a", Opts{})
	var rf *Refused
	if !errors.As(err, &rf) || !strings.Contains(err.Error(), "/tmp/mugicrew-wt-1/wt") || !strings.Contains(err.Error(), "--discard") {
		t.Fatalf("err = %v, want refused naming the path and --discard", err)
	}
	if want := []string{"lock", "probe"}; !slices.Equal(w.calls, want) || len(w.writes()) != 0 {
		t.Errorf("calls = %q writes %q, want no write", w.calls, w.writes())
	}
	*evs, w.calls = nil, nil
	r, err := Recover("mc-a", Opts{Discard: true})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(r.Lines, "dropped tree /tmp/mugicrew-wt-1/wt, discarding 3 changed files") {
		t.Errorf("lines = %q, want the discard named", r.Lines)
	}
	if a := (*evs)[0].Attrs; a["discarded"] != true {
		t.Errorf("recover.done = %v, want discarded", a)
	}
}

// recover's own pid and its ancestors (its shell, inside the tree, the id in its
// argv) are left out of both the probe and the cwd scan (prior art
// TestAbortExcludesItsOwnPid).
func TestRecoverExcludesItsOwnLineage(t *testing.T) {
	eventlogtest.Capture(t)
	self := os.Getpid()
	w := &world{bead: stranded(), tree: "/tmp/mugicrew-wt-1/wt", cwd: []int{self, 1}, probe: func(int) []int { return []int{self} }}
	stub(t, w)
	if _, err := Recover("mc-a", Opts{}); err != nil {
		t.Fatalf("Recover = %v, want its own lineage excluded", err)
	}
	if !slices.Equal(w.excl, []int{self, 1}) {
		t.Errorf("cwd scan excluded %v, want own lineage [%d 1]", w.excl, self)
	}
}

// An Orphaned claim on a worktree route (in_progress, not paused abandoned) is
// dead whether the loop is on or off and whatever TUIs are alive, and is judged
// again after the fence: a dispatcher that takes the flock in between refuses.
func TestRecoverOrphanWithLoopOn(t *testing.T) {
	evs := eventlogtest.Capture(t)
	claimed := bd.Bead{ID: "mc-a", Kind: contract.KindBuild, Parent: "mc-cp", Status: "in_progress"}
	w := &world{bead: claimed, loop: looplock.On}
	stub(t, w)
	r, err := Recover("mc-a", Opts{})
	if err != nil || r.Verdict != Dead || (*evs)[len(*evs)-1].Attrs["verdict"] != Dead {
		t.Fatalf("Recover = %+v, %v; want dead with the loop on", r, err)
	}
	if b := w.now(); b.Status == "in_progress" {
		t.Errorf("bead %+v still claimed", b)
	}

	// A dispatcher that takes the flock between check and fence refuses at the re-check; the fence stays.
	*evs, w.calls = nil, nil
	w.reset(claimed)
	holds := 0
	set(t, &held, func(string) (bool, error) { holds++; return holds > 1, nil })
	_, err = Recover("mc-a", Opts{})
	var rf *Refused
	if !errors.As(err, &rf) || !strings.Contains(err.Error(), "held by its dispatcher") || !w.fenced() || w.now().Status != "in_progress" {
		t.Fatalf("err = %v, bead %+v; want alive at the re-check with the fence left", err, w.now())
	}
}

// A repo-root Orphaned claim needs --force, with the loop on or off, and the
// refusal never tells the human to stop the loop. A HITL bead's --force is still
// refused while the loop lock is held.
func TestRecoverForce(t *testing.T) {
	evs := eventlogtest.Capture(t)
	w := &world{bead: bd.Bead{ID: "mc-a", Kind: contract.KindSpec, Status: "in_progress"}, loop: looplock.On}
	stub(t, w)
	_, err := Recover("mc-a", Opts{})
	var rf *Refused
	if !errors.As(err, &rf) || rf.Verdict != Ambiguous || strings.Contains(err.Error(), "loop") || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("err = %v; want ambiguous naming --force and not the loop", err)
	}
	*evs = nil
	r, err := Recover("mc-a", Opts{Force: true})
	if err != nil || r.Verdict != Forced || (*evs)[len(*evs)-1].Attrs["verdict"] != Forced {
		t.Fatalf("Recover = %+v, %v, events %v; want forced with the loop on", r, err, *evs)
	}

	h := &world{bead: hitl(), loop: looplock.On}
	stub(t, h)
	if _, err = Recover("mc-a", Opts{Force: true}); !errors.As(err, &rf) || !strings.Contains(err.Error(), "loop is off") {
		t.Fatalf("HITL err = %v; want --force refused with the loop on", err)
	}
}

// A HITL bead whose session is gone runs the full repair as a dead AFK bead does;
// one whose session Exited (resumable) is refused naming the TUI drop, with no
// write, not even the fence, so the Drafts a resume would publish are kept.
func TestRecoverHITLBySession(t *testing.T) {
	evs := eventlogtest.Capture(t)
	w := &world{bead: hitl(), tree: "/tmp/mugicrew-wt-1/wt", drafts: []string{"mc-d1"}, sess: session.Info{State: session.Exited}}
	stub(t, w)
	_, err := Recover("mc-a", Opts{})
	var rf *Refused
	if !errors.As(err, &rf) || !strings.Contains(err.Error(), "drop it from the TUI") {
		t.Fatalf("err = %v, want refused naming the TUI drop", err)
	}
	if want := []string{"lock", "probe"}; !slices.Equal(w.calls, want) || len(w.writes()) != 0 {
		t.Errorf("exited calls = %q writes %q, want no write", w.calls, w.writes())
	}
	if names := eventlogtest.Names(*evs); !slices.Equal(names, []string{"recover.refused"}) {
		t.Errorf("exited events = %v, want one recover.refused", names)
	}

	*evs, w.calls, w.sess = nil, nil, session.Info{}
	if _, err := Recover("mc-a", Opts{}); err != nil {
		t.Fatalf("gone session: Recover = %v, want repaired", err)
	}
	want := []string{"lock", "probe", "lock fenced", "probe fenced", "drop /tmp/mugicrew-wt-1/wt"}
	if !slices.Equal(w.calls, want) {
		t.Errorf("gone calls = %q\nwant      %q", w.calls, want)
	}
	if b := w.now(); b.Status != "open" || len(bd.PausedCauses(b)) != 0 {
		t.Errorf("gone: bead %+v, want unclaimed and unpaused", b)
	}
	if ds, _ := bd.Drafts("mc-a"); len(ds) != 0 {
		t.Errorf("gone: Drafts left %v", bd.IDs(ds))
	}
}

// A tree stopped mid-rebase (detached, so only its rebase state names
// effort/<id>) has its rebase aborted between the re-check and the tree drop; its
// conflicted files are the rebase's, not uncommitted work, so no --discard is
// needed. failing, which the CutFailed loop it caused set, is lifted with it.
func TestRecoverAbortsAStoppedRebase(t *testing.T) {
	evs := eventlogtest.Capture(t)
	w := &world{bead: stranded(), tree: "/tmp/mugicrew-wt-1/wt", rebase: true, files: 2}
	w.bead.Labels = append(w.bead.Labels, "paused:failing")
	stub(t, w)
	r, err := Recover("mc-a", Opts{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"lock", "probe", "lock fenced", "probe fenced", "abort rebase /tmp/mugicrew-wt-1/wt", "drop /tmp/mugicrew-wt-1/wt"}
	if !slices.Equal(w.calls, want) {
		t.Errorf("calls = %q\nwant    %q", w.calls, want)
	}
	if b := w.now(); b.Status != "open" || len(bd.PausedCauses(b)) != 0 {
		t.Errorf("bead %+v, want unclaimed with failing lifted too", b)
	}
	if !slices.Contains(r.Lines, "aborted the rebase in /tmp/mugicrew-wt-1/wt") || len(r.Remaining) != 0 {
		t.Errorf("report = %q remaining %q, want the abort named and nothing left", r.Lines, r.Remaining)
	}
	if a := (*evs)[0].Attrs; a["rebase_aborted"] != true || a["discarded"] != false ||
		!slices.Equal(a["lifted"].([]string), []string{"abandoned", "recovering", "failing"}) {
		t.Errorf("recover.done = %v, want rebase_aborted and failing lifted", a)
	}
}

// A rebase abort that leaves files behind (an autostash put back) is a dirty tree:
// refused without --discard, the fence left, and the re-run drops it with the
// abort's step a no-op.
func TestRecoverDirtyAfterRebaseAbort(t *testing.T) {
	eventlogtest.Capture(t)
	w := &world{bead: stranded(), tree: "/tmp/mugicrew-wt-1/wt", rebase: true, after: 1}
	stub(t, w)
	_, err := Recover("mc-a", Opts{})
	var rf *Refused
	if !errors.As(err, &rf) || !strings.Contains(err.Error(), "--discard") || !w.fenced() {
		t.Fatalf("err = %v labels %q, want refused naming --discard with the fence left", err, w.now().Labels)
	}
	w.calls = nil
	if _, err := Recover("mc-a", Opts{Discard: true}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"lock fenced", "probe fenced", "lock fenced", "probe fenced", "drop /tmp/mugicrew-wt-1/wt"}; !slices.Equal(w.calls, want) {
		t.Errorf("re-run calls = %q, want %q", w.calls, want)
	}
	if b := w.now(); b.Status != "open" || len(bd.PausedCauses(b)) != 0 {
		t.Errorf("re-run left %+v, want unclaimed and unpaused", b)
	}
}

// Assess is the TUI's press-time read (Spec FR36-39): the inventory and the
// verdict, writing nothing and logging nothing. A dirty tree is the confirm's to
// state, not a refusal; an ambiguous holder's refusal says so, so the TUI can
// point at mugicrew recover --force instead of a confirm; one alive is not ambiguous.
func TestAssess(t *testing.T) {
	evs := eventlogtest.Capture(t)
	w := &world{bead: stranded(), tree: "/tmp/mugicrew-wt-1/wt", files: 2, drafts: []string{"mc-d1"}}
	stub(t, w)
	inv, v, err := Assess("mc-a", Opts{})
	if err != nil || v != Dead || inv.Tree != w.tree || inv.Files != 2 || !slices.Equal(inv.Drafts, []string{"mc-d1"}) {
		t.Fatalf("Assess = %+v, %q, %v; want dead with its tree, 2 files and its Draft", inv, v, err)
	}
	if want := []string{"lock", "probe"}; !slices.Equal(w.calls, want) || len(w.writes()) != 0 || len(*evs) != 0 {
		t.Errorf("calls = %q writes %q events %v; want reads only, no event", w.calls, w.writes(), *evs)
	}

	w.reset(bd.Bead{ID: "mc-a", Kind: contract.KindBuild, Parent: "mc-cp", Status: "in_progress"})
	w.tree, w.files = "", 0
	w.loop = looplock.On // the loop being on decides no AFK verdict
	if _, v, err = Assess("mc-a", Opts{}); err != nil || v != Dead {
		t.Errorf("loop on: %q, %v; want dead", v, err)
	}
	w.loop = ""
	w.reset(bd.Bead{ID: "mc-a", Kind: contract.KindSpec, Status: "in_progress"})
	_, _, err = Assess("mc-a", Opts{})
	var rf *Refused
	if !errors.As(err, &rf) || rf.Verdict != Ambiguous {
		t.Errorf("repo-root orphan: err = %v; want an ambiguous refusal", err)
	}
	w.reset(bd.Bead{ID: "mc-a", Kind: contract.KindBuild, Parent: "mc-cp", Status: "in_progress"})
	w.probe = func(int) []int { return []int{7} }
	if _, _, err = Assess("mc-a", Opts{}); !errors.As(err, &rf) || rf.Verdict == Ambiguous {
		t.Errorf("probe alive: err = %v; want a refusal that is not ambiguous", err)
	}

	w.probe, w.cwdErr, w.tree = nil, errors.New("lsof: not found"), "/tmp/mugicrew-wt-1/wt"
	if _, _, err = Assess("mc-a", Opts{}); !errors.As(err, &rf) || rf.Verdict == Ambiguous || !strings.Contains(err.Error(), "cwd") {
		t.Errorf("cwd read fails: err = %v; want a refusal that is not ambiguous naming the cwd read", err)
	}
	w.cwdErr, w.tree = nil, ""

	w.bead, w.probe = bd.Bead{ID: "mc-a", Kind: contract.KindBuild, Status: "open"}, nil
	w.g.Replace(w.bead) // and no Drafts
	if _, v, err = Assess("mc-a", Opts{}); err != nil || v != "" {
		t.Errorf("nothing stranded: %q, %v; want no verdict", v, err)
	}
	if len(*evs) != 0 {
		t.Errorf("events = %v, want none", *evs)
	}
}

// A shell without BEADS_DIR still reads the loop lock: recover resolves the Bead
// Graph itself, so --force is refused for the held loop, not failed at check.
func TestRecoverForceResolvesGraphWithoutBeadsDir(t *testing.T) {
	graph := t.TempDir()
	t.Setenv("BEADS_DIR", "")
	set(t, &git.RepoRoot, func() (string, error) { return filepath.Dir(graph), nil })
	set(t, &git.CommonDir, func() (string, error) { return t.TempDir(), nil })
	lock, err := looplock.Acquire(filepath.Join(graph, "mugicrew-loop.lock"), "rev", "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lock.Close() })
	realState := loopState
	w := &world{bead: bd.Bead{ID: "mc-x", Kind: contract.KindSurgery, Status: "in_progress"}, bare: true} // HITL: --force still needs the loop off
	stub(t, w)
	w.g.SetGraphDir(graph)
	set(t, &loopState, realState) // the real lock read is what this test is for; stub scripted its own
	_, err = Recover("mc-x", Opts{Force: true})
	var r *Refused
	if !errors.As(err, &r) {
		t.Fatalf("Recover(--force, loop held, no BEADS_DIR) = %v, want a *Refused", err)
	}
}

// With BEADS_DIR unset, recover resolves the repo root's graph dir through the Core's GraphDir;
// with it set, the env wins and the Core is not asked (the fake answers no graph).
func TestRecoverBeadsDirSetAndUnset(t *testing.T) {
	graph := filepath.Join(t.TempDir(), ".beads")
	root := filepath.Dir(graph)
	set(t, &git.RepoRoot, func() (string, error) { return root, nil })
	bdtest.New(t).SetGraphDir(graph)

	t.Setenv("BEADS_DIR", "")
	if got, err := beadsDir(); err != nil || got != graph {
		t.Errorf("unset: beadsDir = %q, %v; want the Core's %q", got, err, graph)
	}
	other := t.TempDir()
	t.Setenv("BEADS_DIR", other)
	if got, err := beadsDir(); err != nil || got != other {
		t.Errorf("set: beadsDir = %q, %v; want $BEADS_DIR %q", got, err, other)
	}
}

// A bare shell in a repo with no Bead Graph fails the graph-dir read with the Core's *NoGraphError.
func TestRecoverBareShellWithNoGraph(t *testing.T) {
	t.Setenv("BEADS_DIR", "")
	set(t, &git.RepoRoot, func() (string, error) { return t.TempDir(), nil })
	bdtest.New(t)
	var ng *bd.NoGraphError
	if _, err := beadsDir(); !errors.As(err, &ng) {
		t.Errorf("beadsDir = %v, want a *bd.NoGraphError", err)
	}
}

// A lock read error before the fence is a failed check for a HITL bead, as on the
// --force pre-check; an AFK verdict reads no loop lock and goes past it.
func TestRecoverLockReadErrorFailsCheck(t *testing.T) {
	w := &world{bead: hitl(), tree: "/tmp/mugicrew-wt-1/wt"}
	stub(t, w)
	set(t, &loopState, func() (string, error) { return "", errors.New("boom") })
	_, err := Recover("mc-a", Opts{})
	var f *Failed
	if !errors.As(err, &f) || f.Step != stepCheck {
		t.Fatalf("err = %v, want a Failed at step check", err)
	}
}

// A bare shell (no BEADS_DIR) reads the same per-effort lock the dispatcher took:
// recover refuses a held effort and, once the hold is released, proceeds.
func TestRecoverBareShellReadsDispatcherHold(t *testing.T) {
	graph := t.TempDir()
	t.Setenv("BEADS_DIR", graph)
	hold, err := liveness.Acquire("mc-a")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BEADS_DIR", "")
	set(t, &git.RepoRoot, func() (string, error) { return filepath.Dir(graph), nil })
	set(t, &git.CommonDir, func() (string, error) { return t.TempDir(), nil })
	w := &world{bead: stranded(), tree: "/tmp/mugicrew-wt-1/wt", bare: true}
	stub(t, w)
	w.g.SetGraphDir(graph)
	set(t, &loopState, func() (string, error) { return looplock.Off, nil })
	_, err = Recover("mc-a", Opts{Force: true})
	var r *Refused
	if !errors.As(err, &r) || r.Verdict != Alive || strings.Contains(err.Error(), "pid") {
		t.Fatalf("Recover under a held lock = %v, want an Alive refusal naming no pid", err)
	}
	hold.Release()
	if _, err := Recover("mc-a", Opts{Force: true}); err != nil {
		t.Fatalf("Recover after release = %v", err)
	}
}

// nested stubs w's holder as a repo = "sub" child inside a real host dir.
func nested(t *testing.T, w *world, rebase bool) (host, child string) {
	t.Helper()
	host = t.TempDir()
	child = filepath.Join(host, "sub")
	w.tree, w.rebase = host, rebase
	set(t, &holderAcross, func(string, map[string]string) (git.Holder, git.Repo, error) {
		return git.Holder{Path: child, Host: host, Dir: "sub", Rebasing: w.rebase}, git.Repo("/ws/sub"), nil
	})
	set(t, &repoDirs, func() map[string]string { return map[string]string{"s": "sub"} })
	return host, child
}

// A nested holder is recovered child first (Spec FR 52): its rebase aborted in the
// child, both trees' files counted (--discard covers both), the host dropped (which
// takes the child down first), and recover.done names the repo.
func TestRecoverNestedHolder(t *testing.T) {
	evs := eventlogtest.Capture(t)
	w := &world{bead: stranded(), after: 1}
	stub(t, w)
	host, child := nested(t, w, true)
	set(t, &dirtyFiles, func(p string) (int, error) {
		if p == child || p == host {
			return 1 + w.after, nil
		}
		t.Errorf("counted files in %s", p)
		return 0, nil
	})
	if _, err := Recover("mc-a", Opts{}); err == nil || !strings.Contains(err.Error(), "--discard") {
		t.Fatalf("a dirty child and host must refuse without --discard, got %v", err)
	}
	if !slices.Contains(w.calls, "abort rebase "+child) || slices.Contains(w.calls, "drop "+host) {
		t.Errorf("calls = %q, want the abort in the child and no drop yet", w.calls)
	}
	r, err := Recover("mc-a", Opts{Discard: true}) // the re-run rolls forward past the abort
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(w.calls, "drop "+host) || !slices.Contains(r.Lines, "dropped tree "+host+" (child "+child+" first), discarding 4 changed files") {
		t.Errorf("calls = %q lines = %q, want the host dropped with both trees' files", w.calls, r.Lines)
	}
	done := (*evs)[len(*evs)-1].Attrs
	if done["repo"] != "sub" || done["tree"] != host || done["discarded"] != true {
		t.Errorf("recover.done = %v, want repo=sub tree=host", done)
	}
}

// A drifted nested bead is refused with the hint, before any write (Spec FR 55).
func TestRecoverDriftRefuses(t *testing.T) {
	w := &world{bead: stranded()}
	w.bead.Labels = append(w.bead.Labels, "context:s", "repo:old")
	stub(t, w)
	nested(t, w, false)
	_, err := Recover("mc-a", Opts{})
	var rf *Refused
	if !errors.As(err, &rf) || !strings.Contains(err.Error(), "clear paused:context first") {
		t.Fatalf("err = %v, want the drift refusal", err)
	}
	if len(w.writes()) != 0 {
		t.Errorf("writes = %q, drift must refuse before the fence", w.writes())
	}
}

// The stamp lives on the container: an unstamped leaf under a drifted container is
// refused too (Spec FR 55, D5).
func TestRecoverDriftRefusesUnstampedLeaf(t *testing.T) {
	w := &world{bead: stranded()}
	w.bead.Parent = "mc-c"
	stub(t, w)
	nested(t, w, false)
	w.g.Seed(bd.Bead{ID: "mc-c", Labels: []string{"context:s", "repo:old"}})
	_, err := Recover("mc-a", Opts{})
	var rf *Refused
	if !errors.As(err, &rf) || !strings.Contains(err.Error(), "clear paused:context first") {
		t.Fatalf("err = %v, want the drift refusal", err)
	}
}

// A Workspace with no context reads no config in Take and Recover: the holder
// lookup alone runs, once for the cwd, and no repo is searched.
func TestRecoverNoContextReadsNoRepos(t *testing.T) {
	w := &world{bead: stranded(), tree: "/tmp/mugicrew-wt-1/wt"}
	stub(t, w)
	lookups := 0
	set(t, &holderAcross, func(string, map[string]string) (git.Holder, git.Repo, error) {
		lookups++
		return git.Holder{Path: w.tree}, "", nil
	})
	set(t, &repoDirs, func() map[string]string { return nil }) // config-only when nothing is declared
	if _, err := Recover("mc-a", Opts{}); err != nil {
		t.Fatal(err)
	}
	if lookups != 2 { // the check and the re-check each take the inventory
		t.Errorf("holder lookups = %d, want 2", lookups)
	}
}

// A parented leaf in a Workspace with no repo = declared costs no parent show.
func TestRecoverNoContextLeafSkipsParentShow(t *testing.T) {
	w := &world{bead: stranded()}
	w.bead.Parent = "mc-c"
	stub(t, w)
	set(t, &repoDirs, func() map[string]string { return nil })
	if _, err := Recover("mc-a", Opts{}); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(w.g.Calls(), "Show mc-c") {
		t.Error("parent shown")
	}
}

// A stranded Initiative needs no special case: with no session and no effort
// branch it judges Dead, and recover drops its Drafts and unclaims with no tree.
func TestRecoverStrandedInitiative(t *testing.T) {
	w := &world{bead: bd.Bead{ID: "mc-a", Kind: contract.KindInitiative, Container: true, Status: "in_progress"}, drafts: []string{"mc-d1"}}
	stub(t, w)
	if _, err := Recover("mc-a", Opts{}); err != nil {
		t.Fatal(err)
	}
	want := []string{"lock", "probe", "lock fenced", "probe fenced"}
	if !slices.Equal(w.calls, want) {
		t.Errorf("calls = %q\nwant    %q", w.calls, want)
	}
	if b := w.now(); b.Status != "open" || len(bd.PausedCauses(b)) != 0 {
		t.Errorf("bead %+v, want unclaimed and unpaused", b)
	}
	if ds, _ := bd.Drafts("mc-a"); len(ds) != 0 {
		t.Errorf("Drafts left: %v", bd.IDs(ds))
	}
}

// With auto-approve on, an Approval is judged as an AFK bead: a held flock is
// Alive first, and an abandoned one on the repo root is ambiguous. A marked
// Approval is HITL, so a gone session is dead.
func TestJudgeApprovalFollowsAutoApprove(t *testing.T) {
	ap := bd.Bead{ID: "mc-a", Kind: contract.KindApproval, Parent: "mc-cp", Status: "in_progress", Labels: []string{"paused:abandoned"}}
	marked := ap
	marked.Labels = []string{"paused:abandoned", registry.AutoApproveFailedLabel}
	registry.SetApprovalModes(map[string]registry.Mode{ap.ID: registry.AFK})
	t.Cleanup(registry.ResetModeSnapshots)

	if _, err := Judge(Holder{Bead: ap, Placement: route.RepoRoot, Held: true}); err == nil || !strings.Contains(err.Error(), "held by its dispatcher") {
		t.Errorf("held AFK Approval: err = %v, want the held-flock refusal", err)
	}
	if _, err := Judge(Holder{Bead: ap, Placement: route.RepoRoot, LockFree: true}); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Errorf("abandoned AFK Approval on the repo root: err = %v, want the AFK arm's --force refusal", err)
	}
	if v, err := Judge(Holder{Bead: marked}); err != nil || v != Dead {
		t.Errorf("marked Approval = %q, %v; want %s", v, err, Dead)
	}
}

// A Remnant's Drafts are its respin Checkpoint: recover leaves them (the respin
// re-run publishes them), so an open, unclaimed Remnant holding one is nothing
// to recover.
func TestRecoverLeavesARemnantsDrafts(t *testing.T) {
	w := &world{bead: bd.Bead{ID: "mc-r", Kind: contract.KindRemnant, Status: "open"}, drafts: []string{"mc-cp2"}}
	stub(t, w)
	inv, v, err := Assess("mc-r", Opts{})
	if err != nil || v != "" || len(inv.Drafts) != 0 {
		t.Errorf("Assess = %+v, %q, %v, want nothing to recover", inv, v, err)
	}
	r, err := Recover("mc-r", Opts{})
	if err != nil || r.Verdict != "" || len(w.writes()) != 0 {
		t.Errorf("Recover = %+v, %v; writes %q, want the Draft kept and no write", r, err, w.writes())
	}
}

// A closed Remnant's Draft is stranded (respin refuses it), so recover deletes it.
func TestRecoverDeletesAClosedRemnantsDrafts(t *testing.T) {
	w := &world{bead: bd.Bead{ID: "mc-r", Kind: contract.KindRemnant, Status: "closed"}, drafts: []string{"mc-cp2"}}
	stub(t, w)
	inv, _, err := Assess("mc-r", Opts{})
	if err != nil || !slices.Equal(inv.Drafts, []string{"mc-cp2"}) {
		t.Errorf("Assess = %+v, %v, want the Draft inventoried", inv, err)
	}
}

// recover's Draft delete is an accepted race (ADR 0464 row 24), not a claim's: an open bead fenced
// paused:abandoned that holds no claim still has its Drafts deleted.
func TestRecoverDeletesDraftsOfAnUnclaimedAbandonedBead(t *testing.T) {
	w := &world{bead: bd.Bead{ID: "mc-a", Kind: contract.KindBuild, Parent: "mc-cp", Status: "open", Labels: []string{"paused:abandoned"}}, drafts: []string{"mc-d1"}}
	stub(t, w)
	r, err := Recover("mc-a", Opts{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(r.Lines, "deleted Drafts mc-d1") {
		t.Errorf("lines = %q, want the Draft deleted", r.Lines)
	}
	if ds, _ := bd.Drafts("mc-a"); len(ds) != 0 {
		t.Errorf("Drafts left: %v", bd.IDs(ds))
	}
	if b := w.now(); b.Status != "open" || len(bd.PausedCauses(b)) != 0 {
		t.Errorf("bead %+v, want open and unpaused", b)
	}
}

// A claim held by another bd actor is refused before any write, for an AFK and a HITL bead alike,
// by Recover and by Assess (ADR 0240 §2, §4).
func TestRecoverRefusesAnotherActorsClaim(t *testing.T) {
	for name, mk := range map[string]func() bd.Bead{"afk": stranded, "hitl": hitl} {
		t.Run(name, func(t *testing.T) {
			evs := eventlogtest.Capture(t)
			w := &world{bead: mk(), tree: "/tmp/mugicrew-wt-1/wt", drafts: []string{"mc-d1"}}
			w.bead.Assignee = "other@elsewhere"
			stub(t, w)
			want := "mc-a is claimed by other@elsewhere — not yours to recover; bd unclaim mc-a --force once other@elsewhere is gone"
			_, err := Recover("mc-a", Opts{})
			var rf *Refused
			if !errors.As(err, &rf) || rf.Reason != want || rf.Verdict != "" {
				t.Errorf("Recover err = %v, want a Refused %q with no verdict", err, want)
			}
			if len(w.calls) != 0 || len(w.writes()) != 0 {
				t.Errorf("calls %q writes %q, want none", w.calls, w.writes())
			}
			if names := eventlogtest.Names(*evs); !slices.Equal(names, []string{"recover.refused"}) {
				t.Errorf("events = %v, want one recover.refused", names)
			}
			_, v, err := Assess("mc-a", Opts{})
			if !errors.As(err, &rf) || rf.Reason != want || v != "" {
				t.Errorf("Assess = %q, %v, want the same Refused", v, err)
			}
			if len(w.writes()) != 0 {
				t.Errorf("Assess wrote %q", w.writes())
			}
		})
	}
}

// With nothing to recover, another actor's assignee changes nothing: no refusal, no event.
func TestRecoverForeignAssigneeNothingToRecover(t *testing.T) {
	evs := eventlogtest.Capture(t)
	w := &world{bead: bd.Bead{ID: "mc-a", Kind: contract.KindBuild, Parent: "mc-cp", Status: "open", Assignee: "other@elsewhere"}}
	stub(t, w)
	r, err := Recover("mc-a", Opts{})
	if err != nil || r.Verdict != "" || len(w.writes()) != 0 || len(*evs) != 0 {
		t.Errorf("Recover = %+v, %v; writes %q events %v, want nothing", r, err, w.writes(), *evs)
	}
	if _, v, err := Assess("mc-a", Opts{}); err != nil || v != "" {
		t.Errorf("Assess = %q, %v, want nothing", v, err)
	}
}

// A closed bead whose effort branch still holds unintegrated work names it, with
// HeldHint's ways out, in the report and the inventory; recover deletes nothing, and
// a re-run says the same. An integrated or absent branch is not reported.
func TestRecoverNamesAHeldEffortBranch(t *testing.T) {
	cases := []struct {
		name               string
		branch, integrated bool
		held               bool
	}{
		{"held", true, false, true},
		{"integrated", true, true, false},
		{"absent", false, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			eventlogtest.Capture(t)
			w := &world{bead: bd.Bead{ID: "mc-a", Kind: contract.KindCritique, Parent: "mc-cp", Status: "closed"}, branch: c.branch, integrated: c.integrated}
			stub(t, w)
			inv, _, err := Assess("mc-a", Opts{})
			if err != nil || inv.HeldBranch != c.held {
				t.Fatalf("Assess inventory HeldBranch = %v, %v; want %v", inv.HeldBranch, err, c.held)
			}
			if got := strings.Contains(Leftovers(inv, false), "effort/mc-a"); got != c.held {
				t.Errorf("Leftovers names the branch = %v, want %v", got, c.held)
			}
			for range 2 { // a repeat run still deletes nothing
				r, err := Recover("mc-a", Opts{})
				if err != nil || r.Verdict != "" {
					t.Fatalf("Recover = %+v, %v; want nothing to recover", r, err)
				}
				want := ""
				if c.held {
					want = bd.HeldHint([]bd.Bead{w.bead})
				}
				if r.Held != want {
					t.Errorf("Held = %q, want %q", r.Held, want)
				}
				if len(w.writes()) != 0 {
					t.Errorf("writes = %q, want none", w.writes())
				}
			}
		})
	}
}

// The held branch is display only: a failed read of the effort refs leaves it unreported
// instead of refusing a closed bead's recover.
func TestRecoverSurvivesAnUnreadableEffortRefSet(t *testing.T) {
	eventlogtest.Capture(t)
	w := &world{bead: bd.Bead{ID: "mc-a", Kind: contract.KindCritique, Parent: "mc-cp", Status: "closed"}, branch: true}
	stub(t, w)
	set(t, &effortRefs, func() (*git.EffortSet, error) { return nil, errors.New("for-each-ref failed") })
	inv, _, err := Assess("mc-a", Opts{})
	if err != nil || inv.HeldBranch {
		t.Fatalf("Assess = HeldBranch %v, %v; want unreported and no error", inv.HeldBranch, err)
	}
}
