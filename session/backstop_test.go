package session

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/git/gittest"
	"jayulabs.org/mugicrew/route"
)

// liveHold is the Serializer a caller hands the backstop in these tests: a live dispatcher hold.
func liveHold() bd.Serializer { return bd.UnderHold("mc-b", func() bool { return true }) }

// tearing is a teardown that records itself in did.
func tearing(did *[]string) func() { return func() { *did = append(*did, "teardown") } }

// labelled reports whether id carries label.
func labelled(g *bdtest.Fake, id, label string) bool { return g.Bead(id).HasLabel(label) }

// The backstop runs the integrate verb with no agent after an effort and maps its
// exit (Spec D6, FR 15–19, 23): 0 deletes the effort branch and the tree;
// a conflict aborts the rebase, pauses integrate-conflict, reopens a closed bead
// and keeps both; a transient keeps the branch, drops the tree and reopens a closed
// bead so the next tick retries it; a failed effort skips the integrate, keeps the
// branch and drops the tree. A transient exit over a rebase stopped in the tree
// (an agent's, on a detached HEAD the verb can't read) is a conflict, so the
// teardown never drops it mid-rebase. A bead a confirm sweep closed out from under
// the effort (it or its container closed obsolete:) is a failed effort whatever
// the integrate would say: never integrated, reopened or paused; a sweep that lands
// during the integrate is honoured too. A container closed any other way (an empty
// Surgery's abandoned close) is no sweep: the integrate runs. kept says the effort
// branch outlives the backstop.
func TestBackstopMapsIntegrateOutcome(t *testing.T) {
	const (
		same   = ""          // the bead's status is left as seeded
		signal = "signal"    // a stranded Signal is filed and carries the close
		paused = "paused"    // integrate-conflict is on the bead
		none   = "no-effect" // nothing written
	)
	cases := []struct {
		name     string
		failed   bool
		exit     int
		rebasing bool
		status   string
		cpStatus string
		sweep    string // "": none; "member" or "container": the bead or ws-cp closed obsolete: before the backstop; "during": both, while the integrate runs
		stranded bool
		kept     bool
		want     []string // the git steps the backstop took, in order
		final    string   // the bead's status afterwards ("" = as seeded)
		effect   string   // the bd end state beyond status
	}{
		{"integrated", false, 0, false, "closed", "open", "", false, false, []string{"integrate", "teardown", "delete effort/mc-b"}, "", none},
		{"conflict on a closed bead", false, 2, true, "closed", "open", "", true, true, []string{"integrate", "abort /wt"}, "open", paused},
		{"conflict on an open bead", false, 2, true, "in_progress", "open", "", true, true, []string{"integrate", "abort /wt"}, "", paused},
		{"held", false, 2, false, "in_progress", "open", "", true, true, []string{"integrate", "abort /wt"}, "", paused},
		{"landed", false, 3, false, "in_progress", "open", "", false, true, []string{"integrate", "abort /wt", "teardown"}, "closed", signal},
		{"landed on a closed bead", false, 3, false, "closed", "open", "", false, true, []string{"integrate", "abort /wt", "teardown"}, "closed", signal},
		{"landed, facts fail", false, 3, false, "in_progress", "open", "facts", true, true, []string{"integrate", "abort /wt"}, "", paused},
		{"landed, signal fails", false, 3, false, "in_progress", "open", "signal", true, true, []string{"integrate", "abort /wt"}, "", paused},
		{"landed, close fails", false, 3, false, "in_progress", "open", "close", true, true, []string{"integrate", "abort /wt"}, "", paused},
		{"swept, landed", false, 3, false, "closed", "closed", "member", false, true, []string{"teardown"}, "", none},
		{"no cut point", false, 4, false, "in_progress", "open", "", true, true, []string{"integrate", "abort /wt"}, "", paused},
		{"no cut point on a closed bead", false, 4, false, "closed", "open", "", true, true, []string{"integrate", "abort /wt"}, "open", paused},
		{"transient on a closed bead", false, 1, false, "closed", "open", "", false, true, []string{"integrate", "abort /wt", "teardown"}, "open", none},
		{"transient on an open bead", false, 1, false, "in_progress", "open", "", false, true, []string{"integrate", "abort /wt", "teardown"}, "", none},
		{"transient mid-rebase", false, 1, true, "in_progress", "open", "", true, true, []string{"integrate", "abort /wt"}, "", paused},
		{"failed effort", true, 0, false, "in_progress", "open", "", false, true, []string{"teardown"}, "", none},
		{"swept, transient", false, 1, false, "closed", "closed", "member", false, true, []string{"teardown"}, "", none},
		{"swept, conflict", false, 2, true, "closed", "closed", "container", false, true, []string{"teardown"}, "", none},
		{"swept, clean", false, 0, false, "closed", "closed", "container", false, true, []string{"teardown"}, "", none},
		{"swept member, container still open", false, 1, false, "closed", "open", "member", false, true, []string{"teardown"}, "", none},
		{"empty surgery closed abandoned", false, 0, false, "closed", "closed", "", false, false, []string{"integrate", "teardown", "delete effort/mc-b"}, "", none},
		{"swept during a transient", false, 1, false, "closed", "open", "during", false, true, []string{"integrate", "abort /wt", "teardown"}, "", none},
		{"swept during a conflict", false, 2, true, "closed", "open", "during", false, true, []string{"integrate", "abort /wt", "teardown"}, "", none},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			evs := eventlogtest.Capture(t)
			var did []string
			g := backstopGraph(t, &did, c.exit, c.rebasing, c.status, c.cpStatus, c.sweep)
			b := bd.Bead{ID: "mc-b", Kind: contract.KindBuild, Parent: "ws-cp"}
			stranded, kept := Backstop(b, "/wt", c.failed, tearing(&did), io.Discard, liveHold())
			if stranded != c.stranded || kept != c.kept {
				t.Errorf("stranded, kept = %v, %v; want %v, %v", stranded, kept, c.stranded, c.kept)
			}
			if !slices.Equal(did, c.want) {
				t.Errorf("did %q, want %q", did, c.want)
			}
			got := g.Bead("mc-b")
			if want := cmpStatus(c.final, c.status); got.Status != want {
				t.Errorf("status = %q, want %q", got.Status, want)
			}
			if p := labelled(g, "mc-b", "paused:"+bd.PausedIntegrateConflict); p != (c.effect == paused) {
				t.Errorf("paused:integrate-conflict = %v, want %v", p, c.effect == paused)
			}
			made := g.CreatedByRun()
			wantMade := 0
			if c.effect == signal || c.sweep == "close" {
				wantMade = 1
			}
			if len(made) != wantMade {
				t.Errorf("created %d beads, want %d", len(made), wantMade)
			}
			if c.effect == signal && len(made) == 1 {
				if want := bd.CarriedByReason(made[0].ID); got.CloseReason != want {
					t.Errorf("close reason %q, want %q", got.CloseReason, want)
				}
			}
			names := eventlogtest.Names(*evs)
			if landed := c.exit == 3 && !c.stranded && c.sweep == ""; slices.Contains(names, "effort.stranded") != landed {
				t.Errorf("events %v: effort.stranded logged %v, want %v", names, !landed, landed)
			}
			pausedEv := slices.Contains(names, "effort.paused")
			if pausedEv != c.stranded {
				t.Errorf("events %v: effort.paused logged %v, want %v", names, pausedEv, c.stranded)
			}
		})
	}
}

// cmpStatus is final, or seeded when final is "".
func cmpStatus(final, seeded string) string {
	if final == "" {
		return seeded
	}
	return final
}

// Every reopen and the offPin re-pin run under the Serializer the caller handed the backstop; the
// commutative writes (pause, unpause, comment, close, the Conflict edge) pass none, so a backstop
// that only pauses or closes never asks it.
func TestBackstopWritesUnderTheSerializerItWasHanded(t *testing.T) {
	asked := 0
	ser := bd.UnderHold("mc-b", func() bool { asked++; return true })
	run := func(t *testing.T, exit int, status string, setup func(g *bdtest.Fake)) {
		t.Helper()
		asked = 0
		eventlogtest.Capture(t)
		var did []string
		g := backstopGraph(t, &did, exit, false, status, "open", "")
		if setup != nil {
			setup(g)
		}
		Backstop(bd.Bead{ID: "mc-b", Kind: contract.KindBuild, Parent: "ws-cp"}, "/wt", false, tearing(&did), io.Discard, ser)
	}
	t.Run("transient reopen", func(t *testing.T) {
		run(t, 1, "closed", nil)
		if asked != 1 {
			t.Errorf("serializer asked %d times, want 1", asked)
		}
	})
	t.Run("conflict pause on an open bead", func(t *testing.T) {
		run(t, 2, "in_progress", nil)
		if asked != 0 {
			t.Errorf("serializer asked %d times, want 0", asked)
		}
	})
	t.Run("off-pin re-pin and reopen", func(t *testing.T) {
		swapSeam(t, &routeBead, func(bd.Bead) (route.Destination, error) { return route.Destination{Container: "checkpoint/ws-cp"}, nil })
		swapSeam(t, &containerTip, func(git.Repo, string) (string, error) { return "n3w", nil })
		swapSeam(t, &isAncestor, func(git.Repo, string, string) bool { return false })
		run(t, ExitOffPin, "closed", func(g *bdtest.Fake) {
			g.Mutate("mc-b", func(b *bd.Bead) { b.Description = "Fix.\nBase: b4se\nTip: 0ld" })
		})
		if asked != 2 {
			t.Errorf("serializer asked %d times, want 2 (re-pin, reopen)", asked)
		}
	})
}

// backstopGraph seeds the graph a backstop test reads back, mc-b under its Checkpoint ws-cp with
// the statuses given, and scripts the backstop over it (stubBackstop). sweep also injects the bd
// faults "signal" (a failed Signal create) and "close" (a failed close of mc-b).
func backstopGraph(t *testing.T, did *[]string, exit int, rebasing bool, status, cpStatus, sweep string) *bdtest.Fake {
	t.Helper()
	gittest.InScratchRepo(t) // bd.AppendLines takes the land lock
	reason, cpReason := "Closed", "abandoned: surgery ended with no commits"
	switch sweep {
	case "member":
		reason = bd.ObsoleteReason + " x"
	case "container":
		cpReason = bd.ObsoleteReason + " x"
	}
	g := bdtest.New(t,
		bd.Bead{ID: "mc-b", Kind: contract.KindBuild, Status: status, Parent: "ws-cp", CloseReason: reason},
		bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: cpStatus, CloseReason: cpReason},
	)
	switch sweep {
	case "signal":
		g.FailOn("Create", "*", errors.New("bd down"))
	case "close":
		g.FailOn("Close", "mc-b", errors.New("bd down"))
	}
	stubBackstop(t, g, did, exit, rebasing, sweep)
	return g
}

// stubBackstop scripts the backstop's integrate exit, whether a rebase is stopped in the tree
// and the git facts a landed refusal reads, recording every git step in *did. sweep "facts" fails
// the landing facts and "during" closes ws-cp obsolete: in g while the integrate runs.
func stubBackstop(t *testing.T, g *bdtest.Fake, did *[]string, exit int, rebasing bool, sweep string) {
	t.Helper()
	origI, origA, origD := integrateIn, abortRebase, deleteBranch
	t.Cleanup(func() { integrateIn, abortRebase, deleteBranch = origI, origA, origD })
	origF, origStrat, origT := landedFacts, landStrategy, trailerCount
	t.Cleanup(func() { landedFacts, landStrategy, trailerCount = origF, origStrat, origT })
	landStrategy = func() (string, error) { return git.LandStrategyLocal, nil }
	landedFacts = func(b bd.Bead, _ *Child) (strandedInfo, error) {
		if sweep == "facts" {
			return strandedInfo{}, errors.New("no facts")
		}
		return strandedInfo{Title: "t", Body: "b"}, nil
	}
	integrateIn = func(string, io.Writer) int {
		*did = append(*did, "integrate")
		if sweep == "during" {
			g.Mutate("ws-cp", func(b *bd.Bead) { b.Status, b.CloseReason = "closed", bd.ObsoleteReason+" x" })
		}
		return exit
	}
	abortRebase = func(wt string) error {
		*did = append(*did, "abort "+wt)
		if !rebasing {
			return errors.New("no rebase in progress")
		}
		return nil
	}
	trailerCount = func(git.Repo, string, string) (int, error) { return 1, nil }
	deleteBranch = func(name string) error { *did = append(*did, "delete "+name); return nil }
}

// A re-run Build carrying paused:not-built is unpaused only when its trailer count
// is above zero (ADR 0248); a count of 0 re-pauses it. Either way it is not reopened
// on the lift path, and its branch is deleted on the lift.
func TestBackstopLiftsNotBuilt(t *testing.T) {
	for _, c := range []struct {
		name  string
		count int
		want  []string
	}{
		{"built", 1, []string{"integrate", "teardown", "delete effort/mc-b"}},
		{"built nothing", 0, []string{"integrate", "teardown"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			evs := eventlogtest.Capture(t)
			var did []string
			g := backstopGraph(t, &did, 0, false, "closed", "open", "")
			label := "paused:" + bd.PausedNotBuilt
			g.Mutate("mc-b", func(b *bd.Bead) { b.Labels = []string{label} })
			b := g.Bead("mc-b")
			b.Kind = contract.KindBuild
			trailerCount = func(git.Repo, string, string) (int, error) { return c.count, nil }
			stranded, kept := Backstop(b, "/wt", false, tearing(&did), io.Discard, liveHold())
			if stranded != (c.count == 0) || kept != (c.count == 0) || !slices.Equal(did, c.want) {
				t.Errorf("stranded, kept = %v, %v; did %q, want %q", stranded, kept, did, c.want)
			}
			if lifted := !labelled(g, "mc-b", label); lifted != (c.count > 0) {
				t.Errorf("paused:not-built lifted = %v, want %v", lifted, c.count > 0)
			}
			if open := g.Bead("mc-b").Status == "open"; open != (c.count == 0) {
				t.Errorf("reopened = %v, want %v", open, c.count == 0)
			}
			resumed := false
			for _, e := range *evs {
				resumed = resumed || e.Name == "effort.resumed" && e.Attrs["cause"] == bd.PausedNotBuilt
			}
			if resumed != (c.count > 0) {
				t.Errorf("effort.resumed logged = %v", resumed)
			}
		})
	}
}

// An exit-0 integrate of a closed, unswept Build with no integrate trailer on its
// Checkpoint is a Build that built nothing: tear down, keep effort/<id>, pause
// not-built, reopen, report (stranded, kept) with the agent's "Not built:" note on
// effort.paused (ADR 0248). Anything else keeps the integrated arm.
func TestBackstopPausesNotBuilt(t *testing.T) {
	cases := []struct {
		name   string
		kind   contract.Kind
		status string
		sweep  string
		count  int
		err    error
		note   string
		paused bool
	}{
		{"closed, no trailer", contract.KindBuild, "closed", "", 0, nil, "", true},
		{"closed, no trailer, noted", contract.KindBuild, "closed", "", 0, nil, "no repo", true},
		{"count errors", contract.KindBuild, "closed", "", 0, errors.New("git down"), "", true},
		{"pivoted build still open", contract.KindBuild, "in_progress", "", 0, nil, "", false},
		{"swept during integrate", contract.KindBuild, "closed", "during", 0, nil, "", false},
		{"closed surgery", contract.KindSurgery, "closed", "", 0, nil, "", false},
		{"closed, trailer present", contract.KindBuild, "closed", "", 1, nil, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			evs := eventlogtest.Capture(t)
			var did []string
			g := backstopGraph(t, &did, 0, false, c.status, "open", c.sweep)
			trailerCount = func(_ git.Repo, parent, trailer string) (int, error) {
				if parent != "ws-cp" || trailer != git.TrailerFor("build", "mc-b") {
					t.Errorf("counted %q %q", parent, trailer)
				}
				return c.count, c.err
			}
			if c.note != "" {
				g.AddComment("mc-b", "Not built: "+c.note)
			}
			b := bd.Bead{ID: "mc-b", Kind: c.kind, Parent: "ws-cp"}
			stranded, kept := Backstop(b, "/wt", false, tearing(&did), io.Discard, liveHold())
			want := []string{"integrate", "teardown", "delete effort/mc-b"}
			if c.paused {
				want = []string{"integrate", "teardown"}
			}
			if stranded != c.paused || kept != c.paused {
				t.Errorf("stranded, kept = %v, %v", stranded, kept)
			}
			if !slices.Equal(did, want) {
				t.Errorf("did %q, want %q", did, want)
			}
			if got := labelled(g, "mc-b", "paused:"+bd.PausedNotBuilt); got != c.paused {
				t.Errorf("paused:not-built = %v, want %v", got, c.paused)
			}
			if c.paused && g.Bead("mc-b").Status != "open" {
				t.Errorf("status = %q, want reopened", g.Bead("mc-b").Status)
			}
			var ev map[string]any
			for _, e := range *evs {
				if e.Name == "effort.paused" {
					ev = e.Attrs
				}
			}
			if (ev != nil) != c.paused {
				t.Fatalf("events %v", eventlogtest.Names(*evs))
			}
			if !c.paused {
				return
			}
			if ev["cause"] != bd.PausedNotBuilt || ev["branch"] != "effort/mc-b" || ev["tree"] != nil {
				t.Errorf("attrs %v", ev)
			}
			if got, _ := ev["note"].(string); got != c.note {
				t.Errorf("note %q, want %q", got, c.note)
			}
			if _, has := ev["note"]; has != (c.note != "") {
				t.Errorf("note present = %v", has)
			}
			if _, has := ev["error"]; has != (c.err != nil) {
				t.Errorf("error present = %v", has)
			}
		})
	}
}

// A Build integrated into a nested repo's Checkpoint has its trailer counted in the
// child repo (kid.Main), not the host's tree, so it is not paused as not built (FR 29, ADR 0248).
func TestBackstopCountsNestedBuildTrailerInChild(t *testing.T) {
	var did []string
	g := backstopGraph(t, &did, 0, false, "closed", "open", "")
	origP := probeChildren
	t.Cleanup(func() { probeChildren = origP })
	kid := Child{Repo: "/wt/child", Main: "/root/child", Context: "c", Dir: "child", Effort: "mc-b"}
	probeChildren = func(string) []Child { return []Child{kid} }
	var counted git.Repo
	trailerCount = func(repo git.Repo, parent, trailer string) (int, error) {
		counted = repo
		return 1, nil
	}
	b := bd.Bead{ID: "mc-b", Kind: contract.KindBuild, Parent: "ws-cp"}
	stranded, kept := Backstop(b, "/wt", false, tearing(&did), io.Discard, liveHold())
	if counted != kid.Main {
		t.Errorf("counted in %q, want the child's %q", counted, kid.Main)
	}
	if stranded || kept || labelled(g, "mc-b", "paused:"+bd.PausedNotBuilt) {
		t.Errorf("stranded, kept = %v, %v; did %q", stranded, kept, did)
	}
}

// A replace bead refused off its pinned Tip (FR 33–35), Franky's Conflict and
// Nami's Chart-conflict alike: closed moot when the container already descends from
// its Base:; else re-pinned once (Tip: replaced, Re-pinned: added, branch and cut
// ref dropped, bead left open); else paused on the second refusal.
func TestBackstopOffPin(t *testing.T) {
	const body = "Fix.\nBase: b4se\nTip: 0ld"
	for _, kind := range []contract.Kind{contract.KindConflict, contract.KindChartConflict} {
		for _, c := range []struct {
			name     string
			desc     string
			status   string
			onBase   bool
			stranded bool
			want     []string
			final    string
			wantDesc string
			paused   bool
		}{
			{"moot", body, "in_progress", true, false, []string{"integrate", "abort /wt", "teardown", "delete effort/mc-b"}, "closed", body, false},
			{"re-pin", body, "closed", false, false, []string{"integrate", "abort /wt", "teardown", "delete effort/mc-b"}, "open", "Fix.\nBase: b4se\nTip: n3w\nRe-pinned: 0ld", false},
			{"no pinned tip", "Fix.\nBase: b4se", "closed", false, true, []string{"integrate", "abort /wt"}, "open", "Fix.\nBase: b4se", true},
			{"second refusal", body + "\nRe-pinned: 0lder", "closed", false, true, []string{"integrate", "abort /wt"}, "open", body + "\nRe-pinned: 0lder", true},
		} {
			t.Run(string(kind)+" "+c.name, func(t *testing.T) {
				evs := eventlogtest.Capture(t)
				var did []string
				g := backstopGraph(t, &did, ExitOffPin, false, c.status, "open", "")
				g.Mutate("mc-b", func(b *bd.Bead) { b.Kind, b.Description = kind, c.desc })
				swapSeam(t, &routeBead, func(bd.Bead) (route.Destination, error) { return route.Destination{Container: "checkpoint/ws-cp"}, nil })
				swapSeam(t, &containerTip, func(git.Repo, string) (string, error) { return "n3w", nil })
				swapSeam(t, &isAncestor, func(_ git.Repo, a, b string) bool { return c.onBase && a == "b4se" && b == "n3w" })
				b := bd.Bead{ID: "mc-b", Kind: kind, Parent: "ws-cp"}
				stranded, kept := Backstop(b, "/wt", false, tearing(&did), io.Discard, liveHold())
				if stranded != c.stranded || !kept {
					t.Errorf("stranded, kept = %v, %v; want %v, true", stranded, kept, c.stranded)
				}
				if !slices.Equal(did, c.want) {
					t.Errorf("did %q, want %q", did, c.want)
				}
				got := g.Bead("mc-b")
				if got.Status != c.final || got.Description != c.wantDesc {
					t.Errorf("status %q description %q; want %q, %q", got.Status, got.Description, c.final, c.wantDesc)
				}
				if c.name == "moot" && got.CloseReason != "moot: container already on base b4se" {
					t.Errorf("close reason %q", got.CloseReason)
				}
				if labelled(g, "mc-b", "paused:"+bd.PausedIntegrateConflict) != c.paused {
					t.Errorf("paused:integrate-conflict = %v, want %v", !c.paused, c.paused)
				}
				if paused := slices.Contains(eventlogtest.Names(*evs), "effort.paused"); paused != c.stranded {
					t.Errorf("effort.paused logged %v, want %v", paused, c.stranded)
				}
				if c.name == "no pinned tip" {
					for _, e := range *evs {
						if e.Name == "effort.paused" && e.Attrs["reason"] != "no-pinned-tip" {
							t.Errorf("pause reason = %v, want no-pinned-tip", e.Attrs["reason"])
						}
					}
				}
			})
		}
	}
}

// A running child refused ExitLanded under a container with a Remnant appends its
// Kept:/Child: lines (once), closes carried by the Remnant, files no Signal, keeps
// effort/<id> and logs the remnant on effort.stranded; a missing cut ref still lists the
// branch, marked "(no cut ref)".
func TestBackstopLandedCarriesToRemnant(t *testing.T) {
	for _, cut := range []string{"c1", ""} {
		t.Run("cut="+cut, func(t *testing.T) {
			evs := eventlogtest.Capture(t)
			var did []string
			g := backstopGraph(t, &did, 3, false, "in_progress", "open", "")
			g.Seed(bd.Bead{ID: "mc-rem", Kind: contract.KindRemnant, Status: "open", Related: []string{"ws-cp"}})
			origH, origK := headIn, keptLine
			t.Cleanup(func() { headIn, keptLine = origH, origK })
			headIn = func(ref string) (string, error) {
				switch ref {
				case "refs/mugicrew/cut/mc-b":
					if cut == "" {
						return "", git.ErrMissingRef
					}
					return cut, nil
				case "refs/heads/effort/mc-b":
					return "h1", nil
				}
				return "", errors.New("unexpected " + ref)
			}
			b := bd.Bead{ID: "mc-b", Kind: contract.KindBuild, Title: "T", Parent: "ws-cp"}
			for range 2 {
				stranded, kept := Backstop(b, "/wt", false, func() {}, io.Discard, liveHold())
				if stranded || !kept {
					t.Fatalf("stranded, kept = %v, %v", stranded, kept)
				}
			}
			want := "Child: mc-b build T — obsolete: container landed; carried by mc-rem\n"
			if cut != "" {
				want = "Kept: effort/mc-b c1..h1\n" + want
			} else {
				want = "Kept: effort/mc-b h1 (no cut ref)\n" + want
			}
			if body := g.Bead("mc-rem").Description; strings.TrimSpace(body) != strings.TrimSpace(want) {
				t.Errorf("remnant body %q, want %q", body, want)
			}
			if made := g.CreatedByRun(); len(made) != 0 || slices.ContainsFunc(did, func(d string) bool { return strings.HasPrefix(d, "delete") }) {
				t.Errorf("created %v, did %q: want no Signal and no branch delete", made, did)
			}
			if got := g.Bead("mc-b"); got.Status != "closed" || got.CloseReason != "obsolete: container landed; carried by mc-rem" {
				t.Errorf("mc-b %q %q: want the carried close", got.Status, got.CloseReason)
			}
			var found bool
			for _, e := range *evs {
				if e.Name == "effort.stranded" {
					found = true
					if e.Attrs["remnant"] != "mc-rem" || e.Attrs["signal"] != nil {
						t.Errorf("attrs %v: want remnant mc-rem and no signal", e.Attrs)
					}
				}
			}
			if !found {
				t.Error("no effort.stranded event")
			}
		})
	}
}

// A closed Remnant takes nothing: the late child files today's per-child Signal and
// appends no line to it.
func TestBackstopLandedClosedRemnantYieldsTheSignal(t *testing.T) {
	var did []string
	g := backstopGraph(t, &did, 3, false, "in_progress", "open", "")
	g.Seed(bd.Bead{ID: "mc-rem", Kind: contract.KindRemnant, Status: "closed", Related: []string{"ws-cp"}})
	b := bd.Bead{ID: "mc-b", Kind: contract.KindBuild, Title: "T", Parent: "ws-cp"}
	Backstop(b, "/wt", false, func() {}, io.Discard, liveHold())
	made := g.CreatedByRun()
	if len(made) != 1 || made[0].Kind != contract.KindSignal || !slices.Contains(made[0].DiscoveredFrom, "mc-b") {
		t.Fatalf("created %v: want the per-child Signal discovered from mc-b", made)
	}
	if got := g.Bead("mc-b"); got.Status != "closed" || got.CloseReason != bd.CarriedByReason(made[0].ID) {
		t.Errorf("mc-b %q %q: want the carried close", got.Status, got.CloseReason)
	}
	if body := g.Bead("mc-rem").Description; body != "" {
		t.Errorf("appended to the closed Remnant: %q", body)
	}
}

// A child refused ExitLanded under an open Workspace Checkpoint, or an open Chart with an
// open Landing, on gitlab whose Remnant isn't filed yet files no Signal and isn't closed: it
// pauses, so it is Running when the filer makes it hold the Remnant. A Chart with no open
// Landing (none filed, or all closed landed: or obsolete:) can get no Remnant from one, so
// the child files its own Signal, as under a closed container or another strategy.
func TestBackstopLandedBeforeRemnantPauses(t *testing.T) {
	open := []bd.Bead{{ID: "l2", Kind: contract.KindLanding, Status: "open"}}
	landed := []bd.Bead{{ID: "l1", Kind: contract.KindLanding, Status: "closed", CloseReason: "landed: abc"}}
	obsolete := []bd.Bead{{ID: "l0", Kind: contract.KindLanding, Status: "closed", CloseReason: "obsolete: conflict"}}
	for _, c := range []struct {
		name     string
		kind     contract.Kind
		status   string
		strategy string
		landings []bd.Bead
		pauses   bool
	}{
		{"open gitlab checkpoint", contract.KindCheckpoint, "open", git.LandStrategyGitlab, nil, true},
		{"open gitlab chart, open landing", contract.KindChart, "open", git.LandStrategyGitlab, open, true},
		{"open gitlab chart, no landing", contract.KindChart, "open", git.LandStrategyGitlab, nil, false},
		{"open gitlab chart, obsolete landing", contract.KindChart, "open", git.LandStrategyGitlab, obsolete, false},
		{"chart whose landing closed landed", contract.KindChart, "open", git.LandStrategyGitlab, landed, false},
		{"closed chart", contract.KindChart, "closed", git.LandStrategyGitlab, nil, false},
		{"local chart", contract.KindChart, "open", git.LandStrategyLocal, nil, false},
		{"closed checkpoint", contract.KindCheckpoint, "closed", git.LandStrategyGitlab, nil, false},
		{"local strategy", contract.KindCheckpoint, "open", git.LandStrategyLocal, nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			eventlogtest.Capture(t)
			var did []string
			g := backstopGraph(t, &did, 3, false, "in_progress", c.status, "")
			landStrategy = func() (string, error) { return c.strategy, nil }
			g.Mutate("ws-cp", func(b *bd.Bead) { b.Kind, b.CloseReason = c.kind, "landed" })
			for _, l := range c.landings {
				l.Parent = "ws-cp"
				g.Seed(l)
			}
			b := bd.Bead{ID: "mc-b", Kind: contract.KindBuild, Parent: "ws-cp"}
			stranded, kept := Backstop(b, "/wt", false, func() {}, io.Discard, liveHold())
			signalled := len(g.CreatedByRun()) == 1
			isPaused := labelled(g, "mc-b", "paused:"+bd.PausedIntegrateConflict)
			if c.pauses != (stranded && !signalled && isPaused) || !kept || c.pauses == signalled {
				t.Errorf("stranded, kept = %v, %v; signalled %v, paused %v; want pause %v", stranded, kept, signalled, isPaused, c.pauses)
			}
			cs, _ := bd.Comments("mc-b")
			if got := slices.ContainsFunc(cs, func(c bd.Comment) bool { return c.Text == remnantPendingNote }); got != c.pauses {
				t.Errorf("hold comment = %v, want %v", got, c.pauses)
			}
		})
	}
}

// A defog child of a landed Chart with an open Remnant joins it: carried by the Remnant,
// lines appended, no Signal, effort/<id> kept.
func TestBackstopLandedChartChildCarriesToRemnant(t *testing.T) {
	eventlogtest.Capture(t)
	var did []string
	g := backstopGraph(t, &did, 3, false, "in_progress", "open", "")
	g.Seed(
		bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Status: "closed", CloseReason: "landed"},
		bd.Bead{ID: "mc-rem", Kind: contract.KindRemnant, Status: "open", Parent: "ws-chart"},
	)
	g.Mutate("mc-b", func(b *bd.Bead) { b.Kind, b.Parent = contract.KindGrilling, "ws-chart" })
	swapSeam(t, &headIn, func(string) (string, error) { return "h1", nil })
	b := bd.Bead{ID: "mc-b", Kind: contract.KindGrilling, Title: "G", Parent: "ws-chart"}
	if stranded, kept := Backstop(b, "/wt", false, func() {}, io.Discard, liveHold()); stranded || !kept {
		t.Errorf("stranded, kept = %v, %v", stranded, kept)
	}
	if got := g.Bead("mc-b"); got.CloseReason != "obsolete: container landed; carried by mc-rem" || len(g.CreatedByRun()) != 0 {
		t.Errorf("mc-b %q, created %v: want the carried close and no Signal", got.CloseReason, g.CreatedByRun())
	}
	if body := g.Bead("mc-rem").Description; !strings.Contains(body, "Child: mc-b") {
		t.Errorf("remnant body %q: want a Child: line", body)
	}
}

// behindFixture stubs the git half of a confirmed Behind mainline: report: the Checkpoint tip,
// whether mainline is its ancestor, and a zero trailer count.
func behindFixture(t *testing.T, did *[]string, status string, tipErr, ancErr error, ancestor bool) *bdtest.Fake {
	t.Helper()
	g := backstopGraph(t, did, 0, false, status, "open", "")
	swapSeam(t, &trailerCount, func(git.Repo, string, string) (int, error) { return 0, nil })
	swapSeam(t, &containerTip, func(_ git.Repo, container string) (string, error) {
		if container != "checkpoint/ws-cp" {
			t.Errorf("tip of %q", container)
		}
		return "tip", tipErr
	})
	swapSeam(t, &containsCommit, func(git.Repo, string, string) (bool, error) { return ancestor, ancErr })
	return g
}

// A Build reporting "Behind mainline:" whose integrate left no trailer pauses
// behind-mainline and reopens only when mainline has commits the Checkpoint lacks;
// a failed check, an errored one or a newer Not built: pause not-built (ADR 0420).
func TestBackstopPausesBehindMainline(t *testing.T) {
	for _, c := range []struct {
		name     string
		report   string
		ancestor bool
		tipErr   error
		ancErr   error
		cause    string
	}{
		{"confirmed", "no helper", false, nil, nil, bd.PausedBehindMainline},
		{"mainline already in tip", "no helper", true, nil, nil, bd.PausedNotBuilt},
		{"check errors", "no helper", false, errors.New("git down"), nil, bd.PausedNotBuilt},
		{"ancestry read errors", "no helper", false, nil, errors.New("exit 128"), bd.PausedNotBuilt},
		{"not built newer", "", false, nil, nil, bd.PausedNotBuilt},
	} {
		t.Run(c.name, func(t *testing.T) {
			evs := eventlogtest.Capture(t)
			var did []string
			g := behindFixture(t, &did, "closed", c.tipErr, c.ancErr, c.ancestor)
			if c.report != "" {
				g.AddComment("mc-b", "Behind mainline: "+c.report)
			} else {
				g.AddComment("mc-b", "Behind mainline: older")
				g.AddComment("mc-b", "Not built: newer")
			}
			b := bd.Bead{ID: "mc-b", Kind: contract.KindBuild, Parent: "ws-cp"}
			stranded, kept := Backstop(b, "/wt", false, tearing(&did), io.Discard, liveHold())
			if !stranded || !kept || !slices.Equal(did, []string{"integrate", "teardown"}) {
				t.Errorf("stranded, kept = %v, %v; did %q", stranded, kept, did)
			}
			for _, cause := range []string{bd.PausedBehindMainline, bd.PausedNotBuilt} {
				if got := labelled(g, "mc-b", "paused:"+cause); got != (cause == c.cause) {
					t.Errorf("paused:%s = %v, want %v", cause, got, cause == c.cause)
				}
			}
			if g.Bead("mc-b").Status != "open" {
				t.Errorf("status = %q, want reopened", g.Bead("mc-b").Status)
			}
			for _, e := range *evs {
				if e.Name != "effort.paused" {
					continue
				}
				if e.Attrs["cause"] != c.cause || (c.cause == bd.PausedBehindMainline && e.Attrs["note"] != c.report) {
					t.Errorf("attrs %v", e.Attrs)
				}
			}
		})
	}
}

// conflict is a Conflict child of ws-cp.
func conflict(id, status, variant string) bd.Bead {
	return bd.Bead{ID: id, Kind: contract.KindConflict, Status: status, Parent: "ws-cp", Description: "variant: " + variant}
}

// A confirmed Behind mainline: report with a requested rebase, rebase-conflict or
// number-clash Conflict open on the Checkpoint edges the Build behind it and
// reopens it unpaused; another variant or a closed Conflict leaves the pause.
func TestBackstopWaitsOnStandingRewrite(t *testing.T) {
	for _, c := range []struct {
		name string
		kids []bd.Bead
		edge bool
	}{
		{"requested", []bd.Bead{conflict("mc-r", "open", "requested")}, true},
		{"rebase-conflict", []bd.Bead{conflict("mc-r", "in_progress", "rebase-conflict")}, true},
		{"number-clash", []bd.Bead{conflict("mc-r", "open", "number-clash")}, true},
		{"other variant", []bd.Bead{conflict("mc-r", "open", "replay")}, false},
		{"land conflict", []bd.Bead{{ID: "mc-r", Kind: contract.KindConflict, Status: "open", Parent: "ws-cp"}}, false},
		{"closed", []bd.Bead{conflict("mc-r", "closed", "requested")}, false},
		{"none", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			evs := eventlogtest.Capture(t)
			var did []string
			g := behindFixture(t, &did, "closed", nil, nil, false)
			g.AddComment("mc-b", "Behind mainline: no helper")
			g.Seed(c.kids...)
			b := bd.Bead{ID: "mc-b", Kind: contract.KindBuild, Parent: "ws-cp"}
			stranded, kept := Backstop(b, "/wt", false, tearing(&did), io.Discard, liveHold())
			if !stranded || !kept || !slices.Equal(did, []string{"integrate", "teardown"}) {
				t.Errorf("stranded, kept = %v, %v; did %q", stranded, kept, did)
			}
			got := g.Bead("mc-b")
			if edged := slices.Contains(got.BlockedBy, "mc-r"); edged != c.edge {
				t.Errorf("blocked by mc-r = %v, want %v", edged, c.edge)
			}
			if p := labelled(g, "mc-b", "paused:"+bd.PausedBehindMainline); p == c.edge {
				t.Errorf("paused:behind-mainline = %v, want %v", p, !c.edge)
			}
			if got.Status != "open" {
				t.Errorf("status = %q, want reopened", got.Status)
			}
			if c.edge {
				if e, r := g.CallIndex(func(c string) bool { return c == "AddEdge mc-b,mc-r" }), g.CallIndex(func(c string) bool { return c == "Reopen mc-b" }); e < 0 || r < e {
					t.Errorf("edge call at %d, reopen at %d: the edge must precede the release", e, r)
				}
			}
			// ADR 0029: no new event name; the wait rides effort.paused with the rewrite as blocker.
			for _, e := range *evs {
				if e.Name == "effort.waiting" {
					t.Errorf("logged new event name %q", e.Name)
				}
			}
			if c.edge {
				found := false
				for _, e := range *evs {
					found = found || e.Name == "effort.paused" && e.Attrs["cause"] == bd.PausedBehindMainline && e.Attrs["blocker"] == "mc-r"
				}
				if !found {
					t.Errorf("no effort.paused with blocker mc-r; events %v", eventlogtest.Names(*evs))
				}
			}
		})
	}
}

// A failed edge write must not release the Build: it falls back to the behind-mainline pause.
func TestBackstopPausesWhenRewriteEdgeFails(t *testing.T) {
	var did []string
	g := behindFixture(t, &did, "closed", nil, nil, false)
	g.AddComment("mc-b", "Behind mainline: no helper")
	g.Seed(conflict("mc-r", "open", "requested"))
	g.FailOn("AddEdge", "*", errors.New("dolt down"))
	b := bd.Bead{ID: "mc-b", Kind: contract.KindBuild, Parent: "ws-cp"}
	Backstop(b, "/wt", false, tearing(&did), io.Discard, liveHold())
	got := g.Bead("mc-b")
	if slices.Contains(got.BlockedBy, "mc-r") || !got.HasLabel("paused:"+bd.PausedBehindMainline) || got.Status != "open" {
		t.Errorf("mc-b %q labels %v blocked by %v: want the behind-mainline pause, reopened, no edge", got.Status, got.Labels, got.BlockedBy)
	}
}

// A re-run that integrates lifts paused:behind-mainline, logging effort.resumed.
func TestBackstopLiftsBehindMainline(t *testing.T) {
	evs := eventlogtest.Capture(t)
	var did []string
	g := backstopGraph(t, &did, 0, false, "closed", "open", "")
	g.Mutate("mc-b", func(b *bd.Bead) { b.Labels = []string{"paused:" + bd.PausedBehindMainline} })
	b := g.Bead("mc-b")
	b.Kind = contract.KindBuild
	Backstop(b, "/wt", false, tearing(&did), io.Discard, liveHold())
	if want := []string{"integrate", "teardown", "delete effort/mc-b"}; !slices.Equal(did, want) {
		t.Errorf("did %q, want %q", did, want)
	}
	if labelled(g, "mc-b", "paused:"+bd.PausedBehindMainline) {
		t.Error("paused:behind-mainline not lifted")
	}
	resumed := false
	for _, e := range *evs {
		resumed = resumed || e.Name == "effort.resumed" && e.Attrs["cause"] == bd.PausedBehindMainline
	}
	if !resumed {
		t.Error("no effort.resumed")
	}
}

// A Build first paused not-built that now reports Behind mainline: has the stale
// paused:not-built lifted once its pause or edge is written, so the rebase's close frees it.
func TestBackstopLiftsStaleNotBuiltOnBehindMainline(t *testing.T) {
	for _, c := range []struct {
		name string
		kids []bd.Bead
		edge bool
	}{
		{"pause", nil, false},
		{"edge", []bd.Bead{conflict("mc-r", "open", "requested")}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			evs := eventlogtest.Capture(t)
			var did []string
			g := behindFixture(t, &did, "closed", nil, nil, false)
			g.AddComment("mc-b", "Not built: first")
			g.AddComment("mc-b", "Behind mainline: no helper")
			g.Seed(c.kids...)
			g.Mutate("mc-b", func(b *bd.Bead) { b.Labels = []string{"paused:" + bd.PausedNotBuilt} })
			b := g.Bead("mc-b")
			b.Kind = contract.KindBuild
			Backstop(b, "/wt", false, tearing(&did), io.Discard, liveHold())
			got := g.Bead("mc-b")
			if edged := slices.Contains(got.BlockedBy, "mc-r"); edged != c.edge || got.HasLabel("paused:"+bd.PausedBehindMainline) == c.edge || got.Status != "open" {
				t.Errorf("mc-b %q labels %v blocked by %v: want edge %v", got.Status, got.Labels, got.BlockedBy, c.edge)
			}
			if got.HasLabel("paused:" + bd.PausedNotBuilt) {
				t.Error("stale paused:not-built not lifted")
			}
			resumed := false
			for _, e := range *evs {
				resumed = resumed || e.Name == "effort.resumed" && e.Attrs["cause"] == bd.PausedNotBuilt
			}
			if !resumed {
				t.Error("no effort.resumed not-built")
			}
		})
	}
}

// An exit-0 integrate of a Critique whose close claims a fix (completed, or accepted: with its
// newest Rationale: note) and whose Critique: <id> trailer is missing from its Checkpoint (or whose
// count failed) is not built, like a Build: pause not-built, reopen, keep effort/<id>. The session's
// own verdict closes, a sweep and a still-open Critique are left alone.
func TestBackstopPausesNotBuiltCritique(t *testing.T) {
	cases := []struct {
		name   string
		reason string
		sweep  string
		status string
		count  int
		err    error
		paused bool
	}{
		{"completed, no trailer", bd.CompletedReason, "", "closed", 0, nil, true},
		{"rationale-accepted, no trailer", "accepted: Rationale body", "", "closed", 0, nil, true},
		{"completed, trailer present", bd.CompletedReason, "", "closed", 1, nil, false},
		{"completed, count fails", bd.CompletedReason, "", "closed", 0, errors.New("git down"), true},
		{"rejected", "rejected: not needed", "", "closed", 0, nil, false},
		{"deferred", "deferred: elsewhere", "", "closed", 0, nil, false},
		{"accepted without the rationale", "accepted: already fixed", "", "closed", 0, nil, false},
		{"pivoted", "pivoted: mc-p", "", "closed", 0, nil, false},
		{"swept during integrate", bd.CompletedReason, "during", "closed", 0, nil, false},
		{"still open", bd.CompletedReason, "", "in_progress", 0, nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			evs := eventlogtest.Capture(t)
			var did []string
			g := backstopGraph(t, &did, 0, false, c.status, "open", c.sweep)
			g.Mutate("mc-b", func(b *bd.Bead) { b.Kind, b.CloseReason = contract.KindCritique, c.reason })
			g.AddComment("mc-b", "Rationale: Rationale body")
			g.AddComment("mc-b", "Not built: no repo")
			trailerCount = func(_ git.Repo, parent, trailer string) (int, error) {
				if parent != "ws-cp" || trailer != git.TrailerFor("critique", "mc-b") {
					t.Errorf("counted %q %q", parent, trailer)
				}
				return c.count, c.err
			}
			b := bd.Bead{ID: "mc-b", Kind: contract.KindCritique, Parent: "ws-cp"}
			stranded, kept := Backstop(b, "/wt", false, tearing(&did), io.Discard, liveHold())
			want := []string{"integrate", "teardown", "delete effort/mc-b"}
			if c.paused {
				want = []string{"integrate", "teardown"}
			}
			if stranded != c.paused || kept != c.paused || !slices.Equal(did, want) {
				t.Errorf("stranded, kept = %v, %v; did %q, want %q", stranded, kept, did, want)
			}
			if got := labelled(g, "mc-b", "paused:"+bd.PausedNotBuilt); got != c.paused {
				t.Errorf("paused:not-built = %v, want %v", got, c.paused)
			}
			if c.paused && g.Bead("mc-b").Status != "open" {
				t.Errorf("status = %q, want reopened", g.Bead("mc-b").Status)
			}
			var ev map[string]any
			for _, e := range *evs {
				if e.Name == "effort.paused" {
					ev = e.Attrs
				}
			}
			if (ev != nil) != c.paused {
				t.Fatalf("events %v", eventlogtest.Names(*evs))
			}
			if c.paused && (ev["cause"] != bd.PausedNotBuilt || ev["branch"] != "effort/mc-b" || ev["note"] != "no repo") {
				t.Errorf("attrs %v", ev)
			}
		})
	}
}

// A paused:not-built Critique re-run and closed completed is lifted once its trailer is counted.
func TestBackstopLiftsNotBuiltCritique(t *testing.T) {
	evs := eventlogtest.Capture(t)
	var did []string
	g := backstopGraph(t, &did, 0, false, "closed", "open", "")
	label := "paused:" + bd.PausedNotBuilt
	g.Mutate("mc-b", func(b *bd.Bead) {
		b.Kind, b.CloseReason, b.Labels = contract.KindCritique, bd.CompletedReason, []string{label}
	})
	b := g.Bead("mc-b")
	stranded, kept := Backstop(b, "/wt", false, tearing(&did), io.Discard, liveHold())
	if stranded || kept || labelled(g, "mc-b", label) {
		t.Errorf("stranded, kept = %v, %v; did %q", stranded, kept, did)
	}
	resumed := false
	for _, e := range *evs {
		resumed = resumed || e.Name == "effort.resumed" && e.Attrs["cause"] == bd.PausedNotBuilt
	}
	if !resumed {
		t.Error("effort.resumed not logged")
	}
}
