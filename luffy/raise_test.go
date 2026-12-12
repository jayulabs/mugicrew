package luffy

import (
	"encoding/json"
	"fmt"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
)

// raiseGraph is the reroute graph with the Errand seeded and holding the host: the
// Errand blocks the host Checkpoint, which is how the probe finds it.
type raiseGraph struct {
	*rerouteGraph
}

func stubRaiseSeams(t *testing.T, errand bd.Bead) *raiseGraph { return newRaiseGraph(t, t, errand) }

// newRaiseGraph is stubRaiseSeams with ft the TB the fake reports violations to.
func newRaiseGraph(t *testing.T, ft testing.TB, errand bd.Bead) *raiseGraph {
	t.Helper()
	g := &raiseGraph{rerouteGraph: newRerouteGraph(t, ft, true)}
	if errand.Open() {
		errand = bdtest.Claimed(errand)
	}
	g.seed(errand)
	g.hold(errand.ID, hostID)
	t.Cleanup(func() {
		if len(g.carries()) != 0 {
			t.Error("the probe carried")
		}
	})
	return g
}

// hold makes the Errand block cp, as a hold Errand does.
func (g *raiseGraph) hold(errand, cp string) {
	g.f.Mutate(cp, func(b *bd.Bead) { b.BlockedBy = append(b.BlockedBy, errand) })
}

var openErrand = bd.Bead{ID: "ws-errand", Kind: contract.KindErrand, Status: "in_progress", Title: "walk"}

func TestProbeRaiseNamesCheckpointSpecAndBranch(t *testing.T) {
	stubRaiseSeams(t, openErrand)
	var out strings.Builder
	if err := ProbeRaise(openErrand.ID, &out); err != nil {
		t.Fatalf("ProbeRaise: %v", err)
	}
	for _, want := range []string{hostID, "ws-spec-of-host", "checkpoint/" + hostID} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output %q lacks %q", out.String(), want)
		}
	}
}

func TestProbeRaiseNamesChildRepo(t *testing.T) {
	g := stubRaiseSeams(t, openErrand)
	g.f.Mutate(hostID, func(b *bd.Bead) { b.Labels = []string{"context:api"} })
	swap(t, &repoOf, func(bd.Bead) git.Repo { return "/ws/api" })
	var out strings.Builder
	if err := ProbeRaise(openErrand.ID, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "git -C /ws/api") {
		t.Errorf("output %q does not name the repo for git -C", out.String())
	}
}

func TestProbeRaiseWarnsOfMRAndNotesSurgery(t *testing.T) {
	g := stubRaiseSeams(t, openErrand)
	g.kid(bd.Bead{ID: "ws-w", Kind: contract.KindMRWatch, Status: "open"})
	g.kid(bd.Bead{ID: "ws-sg", Kind: contract.KindSurgery, Status: "open", Title: "by hand"})
	var out strings.Builder
	if err := ProbeRaise(openErrand.ID, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"warning:", "https://gl/mr/7", "note:", "ws-sg"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output %q lacks %q", out.String(), want)
		}
	}
}

// Every refusal writes nothing (the probe's carry stub fails the test) and names the
// offshoot-Signal fallback.
func TestProbeRaiseRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		errand bd.Bead
		setup  func(*raiseGraph)
		want   string
	}{
		"not an Errand": {bd.Bead{ID: "ws-errand", Kind: contract.KindSignal, Status: "open"}, func(*raiseGraph) {}, "not an Errand"},
		"closed":        {bd.Bead{ID: "ws-errand", Kind: contract.KindErrand, Status: "closed"}, func(*raiseGraph) {}, "not open"},
		"none":          {openErrand, func(g *raiseGraph) { g.f.Mutate(hostID, func(b *bd.Bead) { b.BlockedBy = nil }) }, "no open, unlanded Checkpoint"},
		"several": {openErrand, func(g *raiseGraph) {
			g.seed(bd.Bead{ID: "ws-cp2", Kind: contract.KindCheckpoint, Status: "open"})
			g.hold(openErrand.ID, "ws-cp2")
		}, "ws-cp, ws-cp2"},
		"no spec": {openErrand, func(g *raiseGraph) { g.noSpec() }, "no Spec"},
		"landing": {openErrand, func(g *raiseGraph) { g.kid(bd.Bead{ID: "ws-l", Kind: contract.KindLanding, Status: "open"}) }, "landing"},
		"landed":  {openErrand, func(g *raiseGraph) { g.landed = true }, "no open, unlanded Checkpoint"},
	} {
		g := stubRaiseSeams(t, c.errand)
		c.setup(g)
		var out strings.Builder
		err := ProbeRaise(c.errand.ID, &out)
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "offshoot Signal") {
			t.Errorf("%s: err = %v, want %q and the offshoot Signal fallback", name, err, c.want)
		}
		if out.Len() != 0 {
			t.Errorf("%s: printed %q on a refusal", name, out.String())
		}
		if n := len(g.spawned()); n != 0 {
			t.Errorf("%s: filed %d beads", name, n)
		}
	}
}

func TestRaiseFromErrandLoneCritique(t *testing.T) {
	g := stubRaiseSeams(t, openErrand)
	g.f.Mutate(openErrand.ID, func(b *bd.Bead) {
		b.Priority = 0
		b.Metadata = bd.Meta{RaiseMergesMeta: json.RawMessage(`[{"pivot":"ws-old"}]`), "keep": json.RawMessage(`"me"`)}
	})
	if err := RaiseFromErrand(openErrand.ID, RaiseRequest{Critiques: []string{"# fix it\nbody"}}); err != nil {
		t.Fatalf("RaiseFromErrand: %v", err)
	}
	if n := len(g.spawned()); n != 1 {
		t.Fatalf("created %d Drafts, want 1", n)
	}
	c := g.draft(t, "# fix it\nbody")
	if c.Kind != contract.KindCritique || c.Status != "deferred" || !c.HasLabel(contract.DraftedBy(openErrand.ID)) || !c.HasLabel("kind:critique") ||
		c.Parent != hostID || c.Title != "fix it" || c.CausedBy != "" || c.Priority != 2 {
		t.Errorf("Critique = %+v, want a deferred Critique drafted-by the Errand, parented to the host, at bd's default priority", c)
	}
	if !slices.Equal(c.DiscoveredFrom, []string{"ws-errand"}) {
		t.Errorf("discovered-from = %v, want only the Errand", c.DiscoveredFrom)
	}
	meta := g.f.Bead(openErrand.ID).Metadata
	if _, left := meta[RaiseMergesMeta]; left || string(meta["keep"]) != `"me"` {
		t.Errorf("errand metadata = %v, want leftover merges cleared and other keys kept", meta)
	}
}

// With the Errand's claim unheld the fake refuses the raise_merges write and, with
// nothing to clear, the Draft create: nothing is filed.
func TestRaiseFromErrandUnheldClaimIsRefused(t *testing.T) {
	for name, merges := range map[string][]RaiseMerge{"metadata write": {{Pivot: "ws-old", Evidence: "e"}}, "draft create": nil} {
		ft := &faultT{TB: t}
		g := newRaiseGraph(t, ft, openErrand)
		g.f.Mutate(openErrand.ID, func(b *bd.Bead) { b.Assignee = "someone-else" }) // the claim is lost
		g.gate(bd.Bead{ID: "ws-old", Kind: contract.KindPivot, Status: "open"})
		err := RaiseFromErrand(openErrand.ID, RaiseRequest{Critiques: []string{"c"}, Merges: merges})
		if err == nil || len(ft.errs) == 0 {
			t.Errorf("%s: err = %v, violations = %v, want the fake to refuse the write", name, err, ft.errs)
		}
		if n := len(g.spawned()); n != 0 {
			t.Errorf("%s: filed %d Drafts, want none", name, n)
		}
		if _, has := g.f.Bead(openErrand.ID).Metadata[RaiseMergesMeta]; has {
			t.Errorf("%s: raise_merges written without the claim", name)
		}
	}
}

func TestRaiseFromErrandPivotWithAskCritique(t *testing.T) {
	evs := eventlogtest.Capture(t)
	g := stubRaiseSeams(t, openErrand)
	if err := RaiseFromErrand(openErrand.ID, RaiseRequest{Pivots: []string{"FR: 3\nwrong"}, Critiques: []string{"ask"}}); err != nil {
		t.Fatalf("RaiseFromErrand: %v", err)
	}
	p, c := g.draft(t, "FR: 3\nwrong"), g.draft(t, "ask")
	if p.Kind != contract.KindPivot || !p.HasLabel(contract.DraftedBy("ws-errand")) || string(p.Metadata[RaiseCheckpointMeta]) != `"ws-cp"` || p.Parent != "" || p.Status != "deferred" || p.Priority != 2 {
		t.Errorf("pivot = %+v", p)
	}
	if !slices.Equal(p.DiscoveredFrom, []string{"ws-errand"}) {
		t.Errorf("pivot discovered-from = %v", p.DiscoveredFrom)
	}
	if c.Kind != contract.KindCritique || c.Parent != hostID || !slices.Equal(c.DiscoveredFrom, []string{"ws-errand", p.ID}) {
		t.Errorf("Ask Critique = %+v, want parented and discovered-from the Errand and the pivot", c)
	}
	// the publish finds the raise by these Drafts alone
	drafts, err := bd.Drafts(openErrand.ID)
	if err != nil {
		t.Fatal(err)
	}
	pivots, critiques := RaiseDrafts(g.f.Bead(openErrand.ID), drafts)
	if hosts, err := RaiseHosts(pivots, critiques); err != nil || !slices.Equal(hosts, []string{hostID}) {
		t.Errorf("RaiseHosts = %v, %v, want the host", hosts, err)
	}
	var rec []eventlogtest.Event
	for _, e := range *evs {
		if e.Name == "errand.raise" {
			rec = append(rec, e)
		}
	}
	if len(rec) != 1 {
		t.Fatalf("events = %+v, want one errand.raise", *evs)
	}
	a := rec[0].Attrs
	if a["checkpoint"] != hostID || fmt.Sprint(a["pivots"]) != "["+p.ID+"]" || fmt.Sprint(a["critiques"]) != "["+c.ID+"]" || fmt.Sprint(a["merges"]) != "[]" {
		t.Errorf("attrs = %+v", a)
	}
}

func TestRaiseFromErrandMergeRecordsMergeAndAsk(t *testing.T) {
	evs := eventlogtest.Capture(t)
	g := stubRaiseSeams(t, openErrand)
	g.gate(bd.Bead{ID: "ws-old", Kind: contract.KindPivot, Status: "open"})
	g.f.Mutate(openErrand.ID, func(b *bd.Bead) { b.Metadata = bd.Meta{"keep": json.RawMessage(`"me"`)} })
	m := RaiseMerge{Pivot: "ws-old", Evidence: "same FR"}
	if err := RaiseFromErrand(openErrand.ID, RaiseRequest{Critiques: []string{"ask"}, Merges: []RaiseMerge{m}}); err != nil {
		t.Fatalf("RaiseFromErrand: %v", err)
	}
	if n := len(g.spawned()); n != 1 || !slices.Equal(g.draft(t, "ask").DiscoveredFrom, []string{"ws-errand", "ws-old"}) {
		t.Errorf("created %d, Ask discovered-from %v, want one Ask Critique discovered-from the Errand and the merge target", n, g.draft(t, "ask").DiscoveredFrom)
	}
	if got := g.merges(t, openErrand.ID); len(got) != 1 || got[0] != m {
		t.Errorf("raise_merges = %v, want the merge recorded", g.f.Bead(openErrand.ID).Metadata)
	}
	if string(g.f.Bead(openErrand.ID).Metadata["keep"]) != `"me"` {
		t.Errorf("errand metadata = %v, want other keys kept", g.f.Bead(openErrand.ID).Metadata)
	}
	for _, e := range *evs {
		if e.Name == "errand.raise" && fmt.Sprint(e.Attrs["merges"]) == "[ws-old]" {
			return
		}
	}
	t.Errorf("events = %+v, want errand.raise naming the merge", *evs)
}

func TestRaiseFromErrandRefusalsWriteNothing(t *testing.T) {
	old := bd.Bead{ID: "ws-old", Kind: contract.KindPivot, Status: "open"}
	draftPivot := bdtest.Draft("ws-x", bd.Bead{ID: "ws-dp", Kind: contract.KindPivot})
	for name, c := range map[string]struct {
		req   RaiseRequest
		setup func(*raiseGraph)
		want  string
	}{
		"no flags":      {RaiseRequest{}, nil, "nothing to raise"},
		"pivot only":    {RaiseRequest{Pivots: []string{"p"}}, nil, "needs a --critique"},
		"merge only":    {RaiseRequest{Merges: []RaiseMerge{{Pivot: "ws-old", Evidence: "e"}}}, nil, "needs a --critique"},
		"two pivots":    {RaiseRequest{Pivots: []string{"a", "b"}, Critiques: []string{"c"}}, nil, "not several"},
		"pivot + merge": {RaiseRequest{Pivots: []string{"a"}, Critiques: []string{"c"}, Merges: []RaiseMerge{{Pivot: "ws-old", Evidence: "e"}}}, nil, "not several"},
		"two critiques": {RaiseRequest{Critiques: []string{"a", "b"}}, nil, "one --critique"},
		"empty body":    {RaiseRequest{Critiques: []string{" \n"}}, nil, "empty"},
		"merge a draft": {RaiseRequest{Critiques: []string{"c"}, Merges: []RaiseMerge{{Pivot: "ws-dp", Evidence: "e"}}}, func(g *raiseGraph) { g.gate(draftPivot) }, "not an open, published pivot"},
		"merge ungated": {RaiseRequest{Critiques: []string{"c"}, Merges: []RaiseMerge{{Pivot: "ws-old", Evidence: "e"}}}, func(g *raiseGraph) { g.seed(old) }, "not an open, published pivot"},
		"existing raise": {RaiseRequest{Critiques: []string{"c"}}, func(g *raiseGraph) {
			g.seed(bdtest.Draft("ws-errand", bd.Bead{ID: "ws-dc", Kind: contract.KindCritique, Parent: hostID}))
		}, "drop the session"},
		"landing":   {RaiseRequest{Critiques: []string{"c"}}, func(g *raiseGraph) { g.kid(bd.Bead{ID: "ws-l", Kind: contract.KindLanding, Status: "open"}) }, "landing"},
		"none held": {RaiseRequest{Critiques: []string{"c"}}, func(g *raiseGraph) { g.f.Mutate(hostID, func(b *bd.Bead) { b.BlockedBy = nil }) }, "offshoot Signal"},
	} {
		g := stubRaiseSeams(t, openErrand)
		if c.setup != nil {
			c.setup(g)
		}
		err := RaiseFromErrand(openErrand.ID, c.req)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
		if _, has := g.f.Bead(openErrand.ID).Metadata[RaiseMergesMeta]; has || len(g.spawned()) != 0 {
			t.Errorf("%s: wrote spawned=%d metadata=%v, want nothing", name, len(g.spawned()), g.f.Bead(openErrand.ID).Metadata)
		}
	}
}

func TestProbeRaiseReportsExistingDrafts(t *testing.T) {
	g := stubRaiseSeams(t, openErrand)
	g.seed(
		bdtest.Draft("ws-errand", bd.Bead{ID: "ws-dp", Kind: contract.KindPivot, Title: "FR: 3", Metadata: bd.Meta{RaiseCheckpointMeta: []byte(`"ws-cp"`)}}),
		bdtest.Draft("ws-errand", bd.Bead{ID: "ws-dc", Kind: contract.KindCritique, Title: "ask", Parent: hostID}))
	var out strings.Builder
	if err := ProbeRaise(openErrand.ID, &out); err != nil {
		t.Fatalf("ProbeRaise: %v", err)
	}
	for _, want := range []string{"ws-dp", "ws-dc", hostID} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output %q lacks %q", out.String(), want)
		}
	}
}

// A raise whose host Checkpoint another Device stamped refuses before any Draft; this
// Device's stamp, none, and a graph without a sync remote raise.
func TestRaiseFromErrandForeignDeviceStamp(t *testing.T) {
	for _, c := range []struct {
		name, stamp string
		sync, deny  bool
	}{{"other", "other", true, true}, {"mine", "here", true, false}, {"unstamped", "", true, false}, {"no remote", "other", false, false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Cleanup(bd.PinSyncRemote(c.sync))
			g := stubRaiseSeams(t, openErrand)
			t.Cleanup(bd.PinActor("me@here")) // after the graph: its stub pins its own actor
			if c.stamp != "" {
				g.f.Mutate(hostID, func(b *bd.Bead) { b.Labels = append(b.Labels, "device:"+c.stamp) })
			}
			err := RaiseFromErrand(openErrand.ID, RaiseRequest{Critiques: []string{"c"}})
			if c.deny {
				if err == nil || !strings.Contains(err.Error(), "branch on Device other") || len(g.spawned()) != 0 {
					t.Errorf("err %v, %d Drafts: want the refusal and none", err, len(g.spawned()))
				}
			} else if err != nil || len(g.spawned()) != 1 {
				t.Errorf("err %v, %d Drafts: want one", err, len(g.spawned()))
			}
		})
	}
}

// boundErrand is openErrand bound to boundID, a Checkpoint distinct from the held hostID.
const boundID = "ws-bound"

func bindRaiseGraph(t *testing.T, cp bd.Bead) *raiseGraph {
	t.Helper()
	e := openErrand
	e.Labels = []string{"checkpoint:" + boundID}
	g := stubRaiseSeams(t, e)
	cp.ID = boundID
	cp.Kind = contract.KindCheckpoint
	g.seed(cp)
	g.seed(bd.Bead{ID: "ws-spec-of-bound", Kind: contract.KindSpec, Status: "closed"})
	g.f.Mutate(boundID, func(b *bd.Bead) { b.CausedBy = "ws-spec-of-bound" })
	return g
}

func TestProbeRaiseBoundWinsOverHeld(t *testing.T) {
	bindRaiseGraph(t, bd.Bead{Status: "in_progress"})
	var out strings.Builder
	if err := ProbeRaise(openErrand.ID, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{boundID, "ws-spec-of-bound", "checkpoint/" + boundID} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output %q lacks %q", out.String(), want)
		}
	}
	if strings.Contains(out.String(), hostID+"\n") {
		t.Errorf("output %q names the held Checkpoint", out.String())
	}
}

func TestProbeRaiseBoundToClosedFallsBackToHeld(t *testing.T) {
	bindRaiseGraph(t, bd.Bead{Status: "closed"})
	var out strings.Builder
	if err := ProbeRaise(openErrand.ID, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "checkpoint: "+hostID+"\n") {
		t.Errorf("output %q does not name the held Checkpoint", out.String())
	}
}

func TestProbeRaiseBoundToLandedFallsBackToHeld(t *testing.T) {
	bindRaiseGraph(t, bd.Bead{Status: "in_progress"})
	swap(t, &repoLanded, func(_ git.Repo, tr string) (string, error) {
		if tr == "Checkpoint: "+boundID {
			return "landedsha", nil
		}
		return "", git.ErrNotLanded
	})
	var out strings.Builder
	if err := ProbeRaise(openErrand.ID, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "checkpoint: "+hostID+"\n") {
		t.Errorf("output %q does not name the held Checkpoint", out.String())
	}
}

func TestProbeRaiseBoundRefusals(t *testing.T) {
	g := bindRaiseGraph(t, bd.Bead{Status: "in_progress"})
	g.f.Mutate(boundID, func(b *bd.Bead) { b.CausedBy = "" })
	err := ProbeRaise(openErrand.ID, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "no Spec") || !strings.Contains(err.Error(), boundID) {
		t.Errorf("no-Spec: err = %v", err)
	}
	g = bindRaiseGraph(t, bd.Bead{Status: "in_progress"})
	g.seed(bd.Bead{ID: "ws-bl", Kind: contract.KindLanding, Status: "open", Parent: boundID})
	err = ProbeRaise(openErrand.ID, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "landing") || !strings.Contains(err.Error(), boundID) {
		t.Errorf("landing: err = %v", err)
	}
}
