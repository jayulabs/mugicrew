package jinbe

import (
	"errors"
	"fmt"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/forge"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/session"
)

// holdRig seeds a bdtest graph for the step (the Hold Errand and the beads it blocks, all
// unclaimed: the step needs no claim) and stubs the tmux session table, a queue of tables
// (the last repeats). What a test asserts is the graph's end state.
type holdRig struct {
	g      *bdtest.Fake
	tables []map[string]session.Info
	tabErr error
	reads  int
}

func newHoldRig(t *testing.T) *holdRig {
	t.Helper()
	r := &holdRig{g: bdtest.New(t, bd.Bead{ID: "cp1", Kind: contract.KindCheckpoint, Status: "closed"})}
	oldS := holdSessions
	t.Cleanup(func() { holdSessions = oldS })
	holdSessions = func() (map[string]session.Info, error) {
		if r.tabErr != nil {
			return nil, r.tabErr
		}
		i := min(r.reads, len(r.tables)-1)
		r.reads++
		if i < 0 {
			return nil, nil
		}
		return r.tables[i], nil
	}
	return r
}

// seed puts the Hold Errand e in the graph with each blocked bead behind it through a blocks
// edge (a Rollback bead undoes cp1), and returns e.
func (r *holdRig) seed(e bd.Bead, blocked ...bd.Bead) bd.Bead {
	r.g.Seed(e)
	for _, b := range blocked {
		b.BlockedBy = append(b.BlockedBy, e.ID)
		if b.Kind == contract.KindRollback && len(b.Related) == 0 {
			b.Related = []string{"cp1"}
		}
		r.g.Seed(b)
	}
	return e
}

func (r *holdRig) run(open ...bd.Bead) (checked []string) {
	ClearHolds(open, func(string) bool { return true }, func(id string) { checked = append(checked, id) })
	return checked
}

// outcome fails the test unless Errand id ended closed with reason, or, for reason "", still
// in the status it was seeded in.
func (r *holdRig) outcome(t *testing.T, id, seeded, reason string) {
	t.Helper()
	got := r.g.Bead(id)
	switch {
	case reason == "" && got.Status != seeded:
		t.Fatalf("%s status = %q (reason %q), want it left %q", id, got.Status, got.CloseReason, seeded)
	case reason != "" && (got.Status != "closed" || got.CloseReason != reason):
		t.Fatalf("%s status = %q reason = %q, want closed %q", id, got.Status, got.CloseReason, reason)
	}
}

func errand(id, status, key string) bd.Bead {
	return bd.Bead{ID: id, Kind: contract.KindErrand, Status: status, Description: "Lead.\n" + key + "\nMR link: x\n"}
}

func closedBlocked(id string, kind contract.Kind, reason string) bd.Bead {
	return bd.Bead{ID: id, Kind: kind, Status: "closed", CloseReason: reason}
}

func TestClearHoldsMootEveryKeyLineAndKind(t *testing.T) {
	keys := []string{"Closed MR: !12", "Merged MR: !12", "Pipeline: 4411", "Foreign: abc123"}
	kinds := []contract.Kind{contract.KindCheckpoint, contract.KindChart, contract.KindRollback}
	for _, k := range keys {
		for _, kind := range kinds {
			t.Run(k+"/"+string(kind), func(t *testing.T) {
				r := newHoldRig(t)
				r.run(r.seed(errand("e1", "open", k), closedBlocked("c1", kind, "obsolete: Spec superseded")))
				r.outcome(t, "e1", "open", "obsolete: c1 closed")
			})
		}
	}
}

func TestClearHoldsLeavesAlone(t *testing.T) {
	closedCP := func(id, reason string) bd.Bead { return closedBlocked(id, contract.KindCheckpoint, reason) }
	cases := map[string]struct {
		e       bd.Bead
		blocked []bd.Bead
	}{
		"withdrawn":    {errand("e1", "open", "Closed MR: !1"), []bd.Bead{closedCP("c", "withdrawn")}},
		"withdrawn: x": {errand("e1", "open", "Closed MR: !1"), []bd.Bead{closedCP("c", "withdrawn: head")}},
		"cancelled":    {errand("e1", "open", "Closed MR: !1"), []bd.Bead{closedBlocked("c", contract.KindChart, "cancelled: why")}},
		"draft":        {errand("e1", "deferred", "Closed MR: !1"), []bd.Bead{closedCP("c", "x")}},
		"no key":       {errand("e1", "open", "Ask: something"), []bd.Bead{closedCP("c", "x")}},
		"no target":    {errand("e1", "open", "Closed MR: !1"), nil},
		"two targets":  {errand("e1", "open", "Closed MR: !1"), []bd.Bead{closedCP("c", "x"), closedCP("d", "x")}},
		"other kind":   {errand("e1", "open", "Closed MR: !1"), []bd.Bead{closedBlocked("c", contract.KindSignal, "x")}},
		"still open":   {errand("e1", "open", "Closed MR: !1"), []bd.Bead{{ID: "c", Kind: contract.KindCheckpoint, Status: "open"}}},
		"not errand": {bd.Bead{ID: "e1", Kind: contract.KindLatch, Status: "open", Description: "Closed MR: !1\n"},
			[]bd.Bead{closedCP("c", "x")}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := newHoldRig(t)
			r.run(r.seed(c.e, c.blocked...))
			r.outcome(t, "e1", c.e.Status, "")
		})
	}
}

// An Errand blocking one open and one closed bead has two targets, not one: the
// open list alone would read it as exactly one.
func TestClearHoldsCountsClosedTargetsToo(t *testing.T) {
	r := newHoldRig(t)
	r.run(r.seed(errand("e1", "open", "Foreign: abc"),
		closedBlocked("c0", contract.KindCheckpoint, "x"), bd.Bead{ID: "c", Kind: contract.KindCheckpoint, Status: "open"}))
	r.outcome(t, "e1", "open", "")
}

func TestClearHoldsLiveness(t *testing.T) {
	moot := func(r *holdRig) bd.Bead {
		return r.seed(errand("e1", "in_progress", "Closed MR: !1"), closedBlocked("c", contract.KindCheckpoint, "x"))
	}
	alive := map[string]session.Info{"e1": {State: session.Alive}}
	closing := map[string]session.Info{"e1": {State: session.Alive, Closing: true}}
	none := map[string]session.Info{}
	exited := map[string]session.Info{"e1": {State: session.Exited}}
	cases := map[string]struct {
		tables []map[string]session.Info
		want   bool
	}{
		"alive":                  {[]map[string]session.Info{alive}, false},
		"closing":                {[]map[string]session.Info{closing}, false},
		"none (idle claim)":      {[]map[string]session.Info{none}, true},
		"exited":                 {[]map[string]session.Info{exited}, true},
		"alive on the re-read":   {[]map[string]session.Info{none, alive}, false},
		"alive only at 1st read": {[]map[string]session.Info{alive, none}, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := newHoldRig(t)
			r.tables = c.tables
			r.run(moot(r))
			if c.want {
				r.outcome(t, "e1", "in_progress", "obsolete: c closed")
			} else {
				r.outcome(t, "e1", "in_progress", "")
			}
		})
	}
	t.Run("table read error closes nothing", func(t *testing.T) {
		r := newHoldRig(t)
		r.tabErr = errors.New("tmux")
		r.run(moot(r))
		r.outcome(t, "e1", "in_progress", "")
	})
	t.Run("one table read per tick with nothing decided", func(t *testing.T) {
		r := newHoldRig(t)
		r.run(r.seed(errand("e1", "open", "Closed MR: !1")))
		if r.reads != 0 {
			t.Fatalf("reads = %d", r.reads)
		}
	})
}

// A failed close leaves its Hold Errand standing and the step goes on to the next one.
func TestClearHoldsCloseFailureLeavesTheHoldAndGoesOn(t *testing.T) {
	r := newHoldRig(t)
	r.g.FailOn("Close", "e1", errors.New("bd down"))
	r.run(r.seed(errand("e1", "open", "Closed MR: !1"), closedBlocked("c1", contract.KindCheckpoint, "x")),
		r.seed(errand("e2", "open", "Closed MR: !2"), closedBlocked("c2", contract.KindCheckpoint, "x")))
	r.outcome(t, "e1", "open", "")
	r.outcome(t, "e2", "open", "obsolete: c2 closed")
}

func TestClearHoldsPacingAndErrors(t *testing.T) {
	r := newHoldRig(t)
	open := []bd.Bead{r.seed(errand("e1", "open", "Closed MR: !1")), r.seed(errand("e2", "open", "Closed MR: !2"))}
	ClearHolds(open, func(id string) bool { return id == "e2" }, func(id string) {
		if id != "e2" {
			t.Fatalf("stamped %s", id)
		}
	})
	r.g.FailOn("Edges", "e1", errors.New("bd down"))
	var stamped []string
	ClearHolds(open[:1], func(string) bool { return true }, func(id string) { stamped = append(stamped, id) })
	if len(stamped) != 1 {
		t.Fatalf("a failed check still stamps: %v", stamped)
	}
	r.outcome(t, "e1", "open", "")
}

// The pacing stamp lands after the check's reads, on a failed read too.
func TestClearHoldsStampsAfterTheReads(t *testing.T) {
	for _, fail := range []bool{false, true} {
		r := newHoldRig(t)
		if fail {
			r.g.FailOn("Edges", "e1", errors.New("bd down"))
		}
		stamps := 0
		ClearHolds([]bd.Bead{r.seed(errand("e1", "open", "Closed MR: !1"))}, func(string) bool { return true }, func(string) {
			stamps++
			if r.g.CallIndex(func(c string) bool { return c == "Edges e1" }) < 0 {
				t.Fatalf("fail=%v: stamped before the read", fail)
			}
		})
		if stamps != 1 {
			t.Fatalf("fail=%v: stamps %d", fail, stamps)
		}
	}
}

// landRig stubs the landed read's seams on top of holdRig: fetches counted, the trailers
// asked for recorded, and the set of trailers on mainline.
type landRig struct {
	*holdRig
	fetches  int
	fetchErr error
	asked    []string
	onMain   map[string]bool
}

func newLandRig(t *testing.T) *landRig {
	t.Helper()
	l := &landRig{holdRig: newHoldRig(t), onMain: map[string]bool{}}
	oF, oL, oD := fetchForge, landedBase, repoDirOf
	t.Cleanup(func() { fetchForge, landedBase, repoDirOf = oF, oL, oD })
	fetchForge = func(git.Repo) (string, error) { l.fetches++; return "", l.fetchErr }
	landedBase = func(tr string) (string, error) {
		l.asked = append(l.asked, tr)
		if l.onMain[tr] {
			return "sha", nil
		}
		return "", git.ErrNotLanded
	}
	repoDirOf = func(bd.Bead) (git.Repo, string) { return "", "" }
	return l
}

func openBlocked(id string, kind contract.Kind) bd.Bead {
	return bd.Bead{ID: id, Kind: kind, Status: "open"}
}

func TestClearHoldsLandedTrailerClearsAsKeyLine(t *testing.T) {
	cp, rb := contract.KindCheckpoint, contract.KindRollback
	cases := []struct {
		key     string
		kind    contract.Kind
		trailer string
	}{
		{"Closed MR: !12", cp, checkpointTrailer("c1")},
		{"Merged MR: !12", cp, checkpointTrailer("c1")},
		{"Pipeline: 4411", cp, checkpointTrailer("c1")},
		{"Closed MR: !12", contract.KindChart, git.TrailerFor(string(contract.KindChart), "c1")},
		{"Merged MR: !12", contract.KindChart, git.TrailerFor(string(contract.KindChart), "c1")},
		{"Merged MR: !12", rb, git.RevertsTrailer(string(cp), "cp1")},
		{"Pipeline: 4411", rb, git.RevertsTrailer(string(cp), "cp1")},
	}
	for _, c := range cases {
		t.Run(c.key+"/"+string(c.kind), func(t *testing.T) {
			l := newLandRig(t)
			l.onMain[c.trailer] = true
			l.run(l.seed(errand("e1", "open", c.key), openBlocked("c1", c.kind)))
			l.outcome(t, "e1", "open", "cleared: "+c.key)
			if l.fetches != 1 || len(l.asked) != 1 || l.asked[0] != c.trailer {
				t.Fatalf("fetches %d asked %v, want one fetch for %q", l.fetches, l.asked, c.trailer)
			}
		})
	}
}

func TestClearHoldsLandedReadLeavesOpen(t *testing.T) {
	cp, rb := contract.KindCheckpoint, contract.KindRollback
	cases := map[string]struct {
		key     string
		kind    contract.Kind
		fetches int
	}{
		"no trailer cp":    {"Merged MR: !1", cp, 1},
		"no trailer rb":    {"Pipeline: 9", rb, 1},
		"foreign":          {"Foreign: abc", cp, 0},
		"chart pipeline":   {"Pipeline: 9", contract.KindChart, 0},
		"rollback closed":  {"Closed MR: !1", rb, 0},
		"foreign rollback": {"Foreign: abc", rb, 0},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			l := newLandRig(t)
			l.onMain[checkpointTrailer("c1")] = c.fetches == 0 // foreign/chart: landed, yet never read
			l.run(l.seed(errand("e1", "open", c.key), openBlocked("c1", c.kind)))
			l.outcome(t, "e1", "open", "")
			if l.fetches != c.fetches {
				t.Fatalf("fetches %d, want %d", l.fetches, c.fetches)
			}
		})
	}
}

func TestClearHoldsMootDecidesBeforeLandedRead(t *testing.T) {
	l := newLandRig(t)
	l.onMain[checkpointTrailer("c1")] = true
	l.run(l.seed(errand("e1", "open", "Merged MR: !1"), closedBlocked("c1", contract.KindCheckpoint, "x")))
	l.outcome(t, "e1", "open", "obsolete: c1 closed")
	if l.fetches != 0 {
		t.Fatalf("fetches %d", l.fetches)
	}
}

func TestClearHoldsFetchErrorLeavesOpenAndStamps(t *testing.T) {
	l := newLandRig(t)
	l.fetchErr = errors.New("net")
	l.onMain[checkpointTrailer("c1")] = true
	got := l.run(l.seed(errand("e1", "open", "Merged MR: !1"), openBlocked("c1", contract.KindCheckpoint)))
	l.outcome(t, "e1", "open", "")
	if len(got) != 1 {
		t.Fatalf("stamped %v", got)
	}
}

// Roll-forward: a container's trailer lands under an open hold; the step closes the
// Errand cleared, then the container's reconcile closes it landed without --force.
func TestClearHoldsRollsContainerForward(t *testing.T) {
	r := &jinbeSeamRec{trailerLanded: true}
	h := newHoldRig(t)
	cp := openCheckpoint()
	e := h.seed(errand("e1", "open", "Merged MR: !7"), cp)
	stubJinbeSeamsOver(t, r, h.g)
	h.run(e)
	h.outcome(t, "e1", "open", "cleared: Merged MR: !7")
	if err := reconcileCheckpoint(h.g.Bead(cp.ID)); err != nil {
		t.Fatal(err)
	}
	if got := r.closed(); !slices.Equal(got, []string{"e1", cp.ID}) {
		t.Fatalf("closed %v, want the hold then the Checkpoint landed", got)
	}
}

// restRig stubs the REST read's seams on top of landRig: Forge reads counted.
type restRig struct {
	*landRig
	mrReads, plReads int
	mr               forge.MR
	pl               forge.Pipeline
	restErr          error
}

func newRestRig(t *testing.T) *restRig {
	t.Helper()
	x := &restRig{landRig: newLandRig(t)}
	oM, oP, oJ := forgeMR, holdGetPipeline, projectOf
	t.Cleanup(func() { forgeMR, holdGetPipeline, projectOf = oM, oP, oJ })
	projectOf = func(git.Repo) (forge.Project, error) { return forge.Project{}, nil }
	forgeMR = func(_ forge.Project, iid int) (*forge.MR, error) {
		x.mrReads++
		mr := x.mr
		mr.IID = iid
		return &mr, x.restErr
	}
	holdGetPipeline = func(_ forge.Project, id int) (*forge.Pipeline, error) {
		x.plReads++
		pl := x.pl
		pl.ID = id
		return &pl, x.restErr
	}
	return x
}

func TestClearHoldsRestReadVariants(t *testing.T) {
	cp, rb, ch := contract.KindCheckpoint, contract.KindRollback, contract.KindChart
	ok := &forge.Pipeline{ID: 77, Status: "success"} // not the key's id: a green head supersedes the failure
	bad := &forge.Pipeline{Status: "failed"}
	cases := map[string]struct {
		key           string
		kind          contract.Kind
		mr            forge.MR
		pl            forge.Pipeline
		want          string
		mrN, plN, fet int
	}{
		"closed mr reopened":    {"Closed MR: !12", cp, forge.MR{State: "opened"}, forge.Pipeline{}, "cleared: Closed MR: !12", 1, 0, 1},
		"chart closed reopened": {"Closed MR: !12", ch, forge.MR{State: "opened"}, forge.Pipeline{}, "cleared: Closed MR: !12", 1, 0, 1},
		"chart closed still":    {"Closed MR: !12", ch, forge.MR{State: "closed"}, forge.Pipeline{}, "", 1, 0, 1},
		"closed mr still":       {"Closed MR: !12", cp, forge.MR{State: "closed"}, forge.Pipeline{}, "", 1, 0, 1},
		"cp pipeline success":   {"Pipeline: 4411", cp, forge.MR{}, forge.Pipeline{Status: "success"}, "cleared: Pipeline: 4411", 0, 1, 1},
		"cp pipeline failed":    {"Pipeline: 4411", cp, forge.MR{}, forge.Pipeline{Status: "failed"}, "", 0, 1, 1},
		"cp pipeline running":   {"Pipeline: 4411", cp, forge.MR{}, forge.Pipeline{Status: "running"}, "", 0, 1, 1},
		"rb head success":       {"Pipeline: 9", rb, forge.MR{State: "opened", HeadPipeline: ok}, forge.Pipeline{}, "cleared: Pipeline: 9", 1, 0, 1},
		"rb merged":             {"Pipeline: 9", rb, forge.MR{State: "merged", HeadPipeline: bad}, forge.Pipeline{}, "cleared: Pipeline: 9", 1, 0, 1},
		"rb closed":             {"Pipeline: 9", rb, forge.MR{State: "closed", HeadPipeline: bad}, forge.Pipeline{}, "obsolete: revert merge request closed", 1, 0, 1},
		"rb undecided":          {"Pipeline: 9", rb, forge.MR{State: "opened", HeadPipeline: bad}, forge.Pipeline{}, "", 1, 0, 1},
		"merged mr no read":     {"Merged MR: !1", cp, forge.MR{State: "opened"}, forge.Pipeline{Status: "success"}, "", 0, 0, 1},
		"foreign no read":       {"Foreign: abc", cp, forge.MR{State: "opened"}, forge.Pipeline{Status: "success"}, "", 0, 0, 0},
		"chart pipeline":        {"Pipeline: 9", ch, forge.MR{State: "opened"}, forge.Pipeline{Status: "success"}, "", 0, 0, 0},
		"rb closed mr guide":    {"Closed MR: !1", rb, forge.MR{State: "opened"}, forge.Pipeline{Status: "success"}, "", 0, 0, 0},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			x := newRestRig(t)
			x.mr, x.pl = c.mr, c.pl
			blocked := bd.Bead{ID: "c1", Kind: c.kind, Status: "open", Description: "MR: !77\n"}
			x.run(x.seed(errand("e1", "open", c.key), blocked))
			x.outcome(t, "e1", "open", c.want)
			if x.mrReads != c.mrN || x.plReads != c.plN || x.fetches != c.fet {
				t.Fatalf("mr %d pipeline %d fetch %d, want %d %d %d", x.mrReads, x.plReads, x.fetches, c.mrN, c.plN, c.fet)
			}
		})
	}
}

func TestClearHoldsRollbackReadsRecordedRevertMR(t *testing.T) {
	x := newRestRig(t)
	x.mr = forge.MR{State: "merged"}
	var got int
	forgeMR = func(_ forge.Project, iid int) (*forge.MR, error) { got = iid; return &x.mr, nil }
	e := errand("e1", "open", "Pipeline: 9")
	e.Description += "MR: !5\n"
	x.run(x.seed(e, bd.Bead{ID: "r1", Kind: contract.KindRollback, Status: "open", Description: "MR: !77\n"}))
	x.outcome(t, "e1", "open", "cleared: Pipeline: 9")
	if got != 77 {
		t.Fatalf("iid %d", got)
	}
}

func TestClearHoldsLandedDecidesBeforeRest(t *testing.T) {
	x := newRestRig(t)
	x.mr = forge.MR{State: "opened"}
	x.onMain[checkpointTrailer("c1")] = true
	x.run(x.seed(errand("e1", "open", "Closed MR: !3"), openBlocked("c1", contract.KindCheckpoint)))
	x.outcome(t, "e1", "open", "cleared: Closed MR: !3")
	if x.mrReads != 0 {
		t.Fatalf("mr reads %d", x.mrReads)
	}
}

func TestClearHoldsRestErrorLeavesOpenAndStamps(t *testing.T) {
	for _, err := range []error{forge.ErrRateLimited, errors.New("boom")} {
		x := newRestRig(t)
		x.restErr = err
		x.mr = forge.MR{State: "opened"}
		stamped := x.run(x.seed(errand("e1", "open", "Closed MR: !3"), openBlocked("c1", contract.KindCheckpoint)))
		x.outcome(t, "e1", "open", "")
		if len(stamped) != 1 {
			t.Fatalf("%v: stamped %v", err, stamped)
		}
	}
}

// A Rollback hold's check resolves the target and its repo bead once, however many
// reads follow.
func TestClearHoldsResolvesRollbackOnce(t *testing.T) {
	x := newRestRig(t)
	x.mr = forge.MR{State: "opened"}
	x.run(x.seed(errand("e1", "open", "Pipeline: 9"), bd.Bead{ID: "r1", Kind: contract.KindRollback, Status: "open", Description: "MR: !77\n"}))
	count := func(call string) int {
		return len(slices.DeleteFunc(x.g.Calls(), func(c string) bool { return c != call }))
	}
	if targets, shows := count("Edges r1"), count("Show cp1"); targets != 1 || shows != 1 || x.fetches != 1 || x.mrReads != 1 {
		t.Fatalf("target reads %d show reads %d fetches %d mr reads %d", targets, shows, x.fetches, x.mrReads)
	}
}

// unreadRoot is the retryable root-read error as GraphID returns it, wrapped.
func unreadRoot() error {
	return fmt.Errorf("bd: read Bead Graph root (check): %w: i/o timeout", git.ErrGraphRootUnread)
}

func graphUnreadEvents(evs []eventlogtest.Event, name string) int {
	n := 0
	for _, e := range evs {
		if e.Name == name {
			n++
		}
	}
	return n
}

// A Landing that hits the sentinel holds: nil every tick, one land.graph_unread over two
// ticks, no land.failed, the Landing open; the first tick past the read drops the marker.
func TestLandingHoldsOnUnreadGraphRoot(t *testing.T) {
	evs := eventlogtest.Capture(t)
	r := &jinbeSeamRec{pushFetchErr: unreadRoot()}
	for i, err := range noAnswerTicks(t, r, 2) {
		if err != nil {
			t.Fatalf("tick %d: %v", i, err)
		}
	}
	l := landGraph.Bead("ws-land")
	if !l.Open() || strings.Count(l.Description, "Graph unread: logged") != 1 {
		t.Errorf("open %v body %q, want open with one marker", l.Open(), l.Description)
	}
	if n := graphUnreadEvents(*evs, "land.graph_unread"); n != 1 {
		t.Errorf("%d land.graph_unread events over 2 ticks, want 1", n)
	}
	if loud := loudEvents(*evs); !slices.Equal(loud, []string{"land.graph_unread"}) {
		t.Errorf("warn/error events %v, want only land.graph_unread (no land.failed)", loud)
	}
	r.pushFetchErr = forge.ErrRateLimited // a later read got past the root and held on something else: the line drops
	if err := reconcileLanding(landGraph.Bead("ws-land")); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(landGraph.Bead("ws-land").Description, "Graph unread") {
		t.Errorf("body %q keeps the marker after a read succeeded", landGraph.Bead("ws-land").Description)
	}
}

// A Rollback that hits the sentinel holds the same way.
func TestRollbackHoldsOnUnreadGraphRoot(t *testing.T) {
	evs := eventlogtest.Capture(t)
	r := pushRollback(t, func(r *rollbackRec) { r.pushFetchErr = unreadRoot() })
	for i := 0; i < 2; i++ {
		if err := reconcileRollback(r.rollback()); err != nil {
			t.Fatalf("tick %d: %v", i, err)
		}
	}
	if ok, _ := r.rbClosed(); ok || len(r.successors()) != 0 {
		t.Errorf("the held Rollback closed or handed off")
	}
	if n := graphUnreadEvents(*evs, "revert.graph_unread"); n != 1 || strings.Count(r.rbBody(), "Graph unread: logged") != 1 {
		t.Errorf("%d events, body %q; want one each", n, r.rbBody())
	}
	if loud := loudEvents(*evs); !slices.Equal(loud, []string{"revert.graph_unread"}) {
		t.Errorf("warn/error events %v, want only revert.graph_unread", loud)
	}
	r.pushFetchErr = forge.ErrRateLimited
	if err := reconcileRollback(r.rollback()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.rbBody(), "Graph unread") {
		t.Errorf("closed %v body %q, want the marker dropped", false, r.rbBody())
	}
}

// A Checkpoint whose landed read hits the sentinel holds before any spawn.
func TestCheckpointHoldsOnUnreadGraphRoot(t *testing.T) {
	evs := eventlogtest.Capture(t)
	r := &jinbeSeamRec{landedErr: unreadRoot()}
	g := seedJinbe(t, r, openCheckpoint())
	r.rg = g
	for i := 0; i < 2; i++ {
		if err := reconcileCheckpoint(g.Bead("ws-cp")); err != nil {
			t.Fatalf("tick %d: %v", i, err)
		}
	}
	cp := g.Bead("ws-cp")
	if !cp.Open() || strings.Count(cp.Description, "Graph unread: logged") != 1 || len(r.spawned()) != 0 {
		t.Errorf("open %v body %q spawned %v", cp.Open(), cp.Description, r.spawned())
	}
	if n := graphUnreadEvents(*evs, "checkpoint.graph_unread"); n != 1 {
		t.Errorf("%d checkpoint.graph_unread events, want 1", n)
	}
	r.landedErr = nil
	if err := reconcileCheckpoint(g.Bead("ws-cp")); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(g.Bead("ws-cp").Description, "Graph unread") {
		t.Errorf("body %q keeps the marker", g.Bead("ws-cp").Description)
	}
}

// Any other error is not the sentinel and still fails loudly.
func TestHoldGraphUnreadPassesOtherErrorsThrough(t *testing.T) {
	boom := errors.New("boom")
	if got := holdGraphUnread(func(bd.Bead, func(string) string) {}, bd.Bead{}, "x", boom, nil); got != boom {
		t.Errorf("got %v, want the error unchanged", got)
	}
}
