package jinbe

import (
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/git"
)

func pushRun(t *testing.T, r *jinbeSeamRec, chart bool) error {
	t.Helper()
	r.gated, r.push, r.head = true, true, "cafef00d"
	stubJinbeSeams(t, r)
	if chart {
		return chartLandingRun(r, "cafef00d")
	}
	return landingRun(r, "cafef00d")
}

// Under push a Checkpoint's and a Chart's Landing both fetch, compose, run the land
// gate and push (never the same-base leg), carrying the Packet body: the "is local" trap.
func TestPushLandingGatesAndPushes(t *testing.T) {
	for _, chart := range []bool{false, true} {
		r := &jinbeSeamRec{rewritten: true, approvalBody: git.CommitPin("cafef00d") + "\n\n## Background\n\nwhy\n"}
		if err := pushRun(t, r, chart); err != nil {
			t.Fatalf("chart %v: %v", chart, err)
		}
		// the tick's own fetch alone: attempt 1 composes on it, not on a second fetch
		if r.pushFetches != 1 || r.composes != 1 || r.gates != 1 || r.pushLands != 1 || r.sbLands != 0 || r.fetches != 0 {
			t.Errorf("chart %v: pushFetches %d composes %d gates %d pushLands %d sbLands %d forgeFetches %d", chart, r.pushFetches, r.composes, r.gates, r.pushLands, r.sbLands, r.fetches)
		}
		if !slices.Equal(r.closed(), []string{"ws-land"}) || r.reasons()[0] != "landed: composed1" {
			t.Errorf("chart %v: closed %v %v", chart, r.closed(), r.reasons())
		}
		if len(r.composePackets) != 1 || r.composePackets[0] != "## Background\n\nwhy" {
			t.Errorf("chart %v: composePackets %q, want the Packet body", chart, r.composePackets)
		}
	}
}

// A moved base re-fetches, re-composes, re-gates and pushes again, up to 3 attempts,
// then leaves the Landing open with gate.pending.
func TestPushLandingMovedBase(t *testing.T) {
	moved := &git.BaseMoved{Base: "b", Now: "n"}
	r := &jinbeSeamRec{landErrs: []error{moved, moved}}
	if err := pushRun(t, r, false); err != nil {
		t.Fatal(err)
	}
	if r.composes != 3 || r.gates != 3 || r.pushLands != 3 || r.reasons()[0] != "landed: composed3" {
		t.Errorf("composes %d gates %d pushes %d reasons %v", r.composes, r.gates, r.pushLands, r.reasons())
	}
	r = &jinbeSeamRec{landErrs: []error{moved, moved, moved}}
	if err := pushRun(t, r, false); err != nil || len(r.closed()) != 0 || r.pushLands != 3 {
		t.Errorf("err %v closed %v pushes %d, want open after 3", err, r.closed(), r.pushLands)
	}
}

// A real conflict on the new tip takes the existing conflict outcome.
func TestPushLandingConflict(t *testing.T) {
	r := &jinbeSeamRec{composeErr: &git.RebaseConflict{Base: "basesha"}}
	if err := pushRun(t, r, false); err != nil || r.reasons()[0] != "obsolete: conflict" {
		t.Errorf("err %v reasons %v", err, r.reasons())
	}
}

// A Chart with nothing ahead of the fetched tip lands as its Anchor and pushes nothing.
func TestPushChartNothingAheadPinsFetchedTip(t *testing.T) {
	r := &jinbeSeamRec{} // rewritten false: the pin is an ancestor of the tip
	if err := pushRun(t, r, true); err != nil {
		t.Fatal(err)
	}
	if r.composes+r.gates+r.pushLands+r.sbLands != 0 || len(r.landed) != 0 {
		t.Errorf("composes %d gates %d pushes %d landed %v, want none", r.composes, r.gates, r.pushLands, r.landed)
	}
	b, _ := bd.Show("ws-cp")
	if a, ok := git.ParseAnchor(b.Description); !ok || a != "pushtip" {
		t.Errorf("Anchor %q ok %v, want the fetched tip", a, ok)
	}
	if !slices.Equal(r.closed(), []string{"ws-land"}) || r.reasons()[0] != "landed: pushtip" {
		t.Errorf("closed %v %v", r.closed(), r.reasons())
	}
}

// Under push no MR, Watch, Renumber or Remnant is born, and no Forge is read.
func TestPushLandingTakesNonGitlabLeg(t *testing.T) {
	r := &jinbeSeamRec{rewritten: true, trailerLanded: true}
	if err := pushRun(t, r, true); err != nil {
		t.Fatal(err)
	}
	if len(r.spawned()) != 0 || r.mrReads != 0 || len(r.mrsClosed) != 0 || len(r.projects) != 0 {
		t.Errorf("spawned %v mrReads %d closedMRs %v projects %v", r.spawned(), r.mrReads, r.mrsClosed, r.projects)
	}
	if !slices.Equal(r.closed(), []string{"ws-land"}) {
		t.Errorf("closed %v", r.closed())
	}
}

// noAnswerTicks runs n Landing ticks over one graph, re-reading the Landing each tick as
// Jinbe's fresh process does, and returns each tick's error.
func noAnswerTicks(t *testing.T, r *jinbeSeamRec, n int) []error {
	t.Helper()
	r.gated, r.push, r.head = true, true, "cafef00d"
	g := seedJinbe(t, r, openLanding("cafef00d"), openCheckpoint())
	landGraph = g
	errs := make([]error, n)
	for i := range errs {
		errs[i] = reconcileLanding(g.Bead("ws-land"))
	}
	return errs
}

// landGraph is the graph noAnswerTicks seeded, for the test to read after.
var landGraph *bdtest.Fake

func noAnswerEvents(evs []eventlogtest.Event) []eventlogtest.Event {
	return slices.DeleteFunc(slices.Clone(evs), func(e eventlogtest.Event) bool { return e.Name != "land.no_answer" })
}

// loudEvents names every warn-or-worse event, so a wait's extra land.failed shows.
func loudEvents(evs []eventlogtest.Event) []string {
	var out []string
	for _, e := range evs {
		if e.Level >= slog.LevelWarn {
			out = append(out, e.Name)
		}
	}
	return out
}

// A fetch at the tick's opening that gets no answer waits quietly: Landing open, nil returned
// every tick (past the failing pause's threshold), one land.no_answer and one marker line.
func TestPushLandingFetchNoAnswerWaitsOnce(t *testing.T) {
	evs := eventlogtest.Capture(t)
	r := &jinbeSeamRec{pushFetchErr: &git.RemoteNoAnswer{Remote: "origin", Stage: "fetch", Stderr: "fatal: unable to access"}}
	for i, err := range noAnswerTicks(t, r, 6) {
		if err != nil {
			t.Fatalf("tick %d: %v", i, err)
		}
	}
	l := landGraph.Bead("ws-land")
	if !l.Open() || r.composes != 0 || strings.Count(l.Description, "No answer: logged") != 1 {
		t.Errorf("open %v composes %d body %q", l.Open(), r.composes, l.Description)
	}
	got := noAnswerEvents(*evs)
	if len(got) != 1 {
		t.Fatalf("%d land.no_answer events over 6 ticks, want 1", len(got))
	}
	if a := got[0].Attrs; a["remote"] != "origin" || a["stage"] != "fetch" || a["stderr"] != "fatal: unable to access" {
		t.Errorf("attrs %v", a)
	}
}

// The line drops at the first tick that gets any answer, and a later wait logs again.
func TestPushLandingNoAnswerLineDropsAndRelogs(t *testing.T) {
	evs := eventlogtest.Capture(t)
	na := &git.RemoteNoAnswer{Remote: "origin", Stage: "fetch", Stderr: "x"}
	r := &jinbeSeamRec{pushFetchErr: na}
	noAnswerTicks(t, r, 2)
	r.pushFetchErr = errors.New("some other failure") // any answer, even a failure
	l := landGraph.Bead("ws-land")
	if err := reconcileLanding(l); err == nil {
		t.Fatal("want the other failure returned")
	}
	if l = landGraph.Bead("ws-land"); strings.Contains(l.Description, "No answer:") {
		t.Errorf("body %q, want the line dropped", l.Description)
	}
	r.pushFetchErr = na
	if err := reconcileLanding(l); err != nil {
		t.Fatal(err)
	}
	if n := len(noAnswerEvents(*evs)); n != 2 {
		t.Errorf("%d land.no_answer events, want 2", n)
	}
}

// A push with no answer takes the same wait with stage push; one killed at its deadline records killed.
func TestPushLandingPushNoAnswerAndKilled(t *testing.T) {
	for _, c := range []struct {
		err    error
		killed bool
	}{
		{&git.RemoteNoAnswer{Remote: "origin", Stage: "push", Stderr: "denied"}, false},
		{&git.PushUnknown{Remote: "origin", Stderr: "partial"}, true},
	} {
		evs := eventlogtest.Capture(t)
		r := &jinbeSeamRec{landErrs: []error{c.err, c.err, c.err}}
		for i, err := range noAnswerTicks(t, r, 3) {
			if err != nil {
				t.Fatalf("%v tick %d: %v", c.err, i, err)
			}
		}
		if loud := loudEvents(*evs); !slices.Equal(loud, []string{"land.no_answer"}) {
			t.Errorf("%v: warn/error events %v, want only one land.no_answer", c.err, loud)
		}
		got := noAnswerEvents(*evs)
		if l := landGraph.Bead("ws-land"); !l.Open() || len(got) != 1 {
			t.Fatalf("%v: open %v events %d", c.err, l.Open(), len(got))
		}
		a := got[0].Attrs
		if a["stage"] != "push" || a["remote"] != "origin" || (a["killed"] == true) != c.killed {
			t.Errorf("%v: attrs %v", c.err, a)
		}
	}
}

// An unknown outcome leaves nothing but the open Landing: the next tick finds the trailer on
// the remote's main and closes landed with no second push.
func TestPushLandingUnknownThenTrailerLandsWithoutSecondPush(t *testing.T) {
	r := &jinbeSeamRec{landErrs: []error{&git.PushUnknown{Remote: "origin"}}}
	noAnswerTicks(t, r, 1)
	pushes := r.pushLands
	r.trailerLanded = true
	l := landGraph.Bead("ws-land")
	if err := reconcileLanding(l); err != nil {
		t.Fatal(err)
	}
	if got := landGraph.Bead("ws-land"); r.pushLands != pushes || got.Open() || got.CloseReason != "landed: landsha" {
		t.Errorf("pushes %d→%d Landing %s %q", pushes, r.pushLands, got.Status, got.CloseReason)
	}
}

// Main ahead or diverged at the fetch is still the ordinary error, and no marker is written.
func TestPushLandingMainDivergedStillFails(t *testing.T) {
	evs := eventlogtest.Capture(t)
	r := &jinbeSeamRec{pushFetchErr: &git.MainDiverged{}}
	if err := noAnswerTicks(t, r, 1)[0]; err == nil {
		t.Fatal("want the error returned")
	}
	if l := landGraph.Bead("ws-land"); strings.Contains(l.Description, "No answer:") || len(noAnswerEvents(*evs)) != 0 {
		t.Errorf("body %q", l.Description)
	}
}

// The ordinary land error returns for a failed fetch that is not a no-answer, the Landing open.
func TestPushLandingFetchErrorReturns(t *testing.T) {
	r := &jinbeSeamRec{pushFetchErr: errors.New("boom")}
	if err := pushRun(t, r, false); err == nil || len(r.closed()) != 0 || r.composes != 0 {
		t.Errorf("err %v closed %v composes %d", err, r.closed(), r.composes)
	}
}

func refusedPush() *git.PushRefused {
	return &git.PushRefused{Remote: "origin", Reason: "! [remote rejected] x -> main (pre-receive hook declined)", Stderr: "remote: hook said no"}
}

// A refused push closes the Landing obsolete: push refused and holds the container on
// one Push refused: <remote> Errand carrying the remote's reason, born discovered-from
// the Landing; a second tick (a later Landing under the open hold) files no second.
func TestPushLandingRefusedHoldsTheContainer(t *testing.T) {
	r := &jinbeSeamRec{landErrs: []error{refusedPush()}}
	if err := pushRun(t, r, false); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.closed(), []string{"ws-land"}) || r.reasons()[0] != "obsolete: push refused" || r.pushLands != 1 {
		t.Fatalf("closed %v %v pushes %d", r.closed(), r.reasons(), r.pushLands)
	}
	holds, err := bd.OpenBlockers("ws-cp")
	if err != nil || len(holds) != 1 {
		t.Fatalf("holds %v err %v, want one", holds, err)
	}
	h := holds[0]
	for _, want := range []string{"Push refused: origin\n", "pre-receive hook declined", "hook said no"} {
		if !strings.Contains(h.Description, want) {
			t.Errorf("hold body %q lacks %q", h.Description, want)
		}
	}
	if k, ok := holdKeyLine(h.Description); !ok || k.variant != keyPushRefused {
		t.Errorf("key line %v ok %v, want a recognised Push refused key", k, ok)
	}
	if !slices.Contains(h.DiscoveredFrom, "ws-land") {
		t.Errorf("discovered-from %v, want the Landing", h.DiscoveredFrom)
	}
	// the same refusal again files no second hold
	r.landErrs = []error{nil, refusedPush()}
	r.rg.Mutate("ws-land", func(b *bd.Bead) { b.Status = "open"; b.CloseReason = "" })
	if err := reconcileLanding(r.rg.Bead("ws-land")); err != nil {
		t.Fatal(err)
	}
	if holds, _ := bd.OpenBlockers("ws-cp"); len(holds) != 1 {
		t.Errorf("holds %d after a second refusal, want still one", len(holds))
	}
}

// A hold's paced check is guide-only: it never reads the remote and the human's close
// is what clears it.
func TestPushRefusedHoldCheckNeverContactsTheRemote(t *testing.T) {
	r := &jinbeSeamRec{landErrs: []error{refusedPush()}}
	if err := pushRun(t, r, false); err != nil {
		t.Fatal(err)
	}
	holds, _ := bd.OpenBlockers("ws-cp")
	key, ok := holdKeyLine(holds[0].Description)
	if !ok {
		t.Fatal("no key line")
	}
	f0, p0 := r.fetches, r.pushFetches
	d, decided := checkHold(holds[0], key)
	if decided || d.reason != "" || r.fetches != f0 || r.pushFetches != p0 {
		t.Errorf("decided %v reason %q fetches %d/%d, want undecided and no fetch", decided, d.reason, r.fetches-f0, r.pushFetches-p0)
	}
}

// After the human closes the hold, the next refusal files a fresh hold related to it.
func TestPushRefusedAfterClosedHoldFilesFreshRelatedHold(t *testing.T) {
	r := &jinbeSeamRec{landErrs: []error{refusedPush(), refusedPush()}}
	if err := pushRun(t, r, false); err != nil {
		t.Fatal(err)
	}
	first, _ := bd.OpenBlockers("ws-cp")
	if len(first) != 1 {
		t.Fatalf("holds %d", len(first))
	}
	if err := bd.Close(first[0].ID, "cleared by the human"); err != nil {
		t.Fatal(err)
	}
	r.rg.Seed(bdtest.Claimed(openLanding("cafef00d")))
	if err := reconcileLanding(r.rg.Bead("ws-land")); err != nil {
		t.Fatal(err)
	}
	second, _ := bd.OpenBlockers("ws-cp")
	if len(second) != 1 || second[0].ID == first[0].ID || !slices.Contains(second[0].Related, first[0].ID) {
		t.Errorf("second %v, want a fresh hold related to %s", second, first[0].ID)
	}
}
