package luffy

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/git"
)

// rerouteGraph extends the bdtest signal graph with what the reroute leg reads and
// writes: the host Checkpoint and its children seeded in the graph, the Drafts the leg
// files, and the metadata recorded on the Signal, all read back through f.Bead and Edges.
type rerouteGraph struct {
	*fakeSignalGraph
	landed bool
	notes  []string
}

const (
	hostID   = "ws-cp"
	waiterID = "ws-waiter"
)

func stubRerouteSeams(t *testing.T) *rerouteGraph { return newRerouteGraph(t, t, true) }

// newRerouteGraph seeds the host Checkpoint beside the Signal (claimed, or not to watch
// the fake refuse a write). ft is the TB the fake reports violations to.
func newRerouteGraph(t *testing.T, ft testing.TB, claimed bool) *rerouteGraph {
	t.Helper()
	g := &rerouteGraph{fakeSignalGraph: newSignalGraph(t, ft, claimed)}
	g.seed(bd.Bead{ID: hostID, Kind: contract.KindCheckpoint, Status: "in_progress", Title: "host"})
	g.dependent(waiterID) // the Signal's ordering dependent, for a carry to move
	g.seed(bd.Bead{ID: "ws-spec-of-host", Kind: contract.KindSpec, Status: "closed"})
	g.f.Mutate(hostID, func(b *bd.Bead) { b.CausedBy = "ws-spec-of-host" })
	swap(t, &repoLanded, func(_ git.Repo, tr string) (string, error) {
		if g.landed && tr == "Checkpoint: "+hostID {
			return "landedsha", nil
		}
		return "", git.ErrNotLanded
	})
	swap(t, &notify, func(_, format string, a ...any) { g.notes = append(g.notes, fmt.Sprintf(format, a...)) })
	swap(t, &mrURL, func(bd.Bead) string { return "https://gl/mr/7" })
	return g
}

// noSpec cuts the host off its Spec, so SpecOf finds none.
func (g *rerouteGraph) noSpec() {
	g.f.Mutate(hostID, func(b *bd.Bead) { b.CausedBy = "" })
}

// carries are the beads that wait on the host: the Signal's ordering dependents once carried.
func (g *rerouteGraph) carries() []string { return g.carried(hostID) }

// kid seeds a child of the host.
func (g *rerouteGraph) kid(b bd.Bead) {
	b.Parent = hostID
	g.seed(b)
}

// gate seeds bs as beads the host depends on by blocks: the pivots that gate it.
func (g *rerouteGraph) gate(bs ...bd.Bead) {
	g.seed(bs...)
	g.f.Mutate(hostID, func(h *bd.Bead) {
		for _, b := range bs {
			h.BlockedBy = append(h.BlockedBy, b.ID)
		}
	})
}

// draft is the one Draft the leg filed with this body.
func (g *rerouteGraph) draft(t testing.TB, body string) bd.Bead {
	t.Helper()
	for _, b := range g.spawned() {
		if b.Description == body {
			return b
		}
	}
	t.Fatalf("no filed Draft with body %q in %+v", body, g.spawned())
	return bd.Bead{}
}

// merges reads the raise_merges metadata off id, nil when absent.
func (g *rerouteGraph) merges(t testing.TB, id string) []RaiseMerge {
	t.Helper()
	raw, ok := g.f.Bead(id).Metadata[RaiseMergesMeta]
	if !ok {
		return nil
	}
	var ms []RaiseMerge
	if err := json.Unmarshal(raw, &ms); err != nil {
		t.Fatalf("raise_merges on %s: %v", id, err)
	}
	return ms
}

func (g *rerouteGraph) nothingWritten(t *testing.T, what string) {
	t.Helper()
	if _, has := g.f.Bead("ws-sig").Metadata[RaiseMergesMeta]; has || len(g.spawned()) != 0 || len(g.carries()) != 0 {
		t.Errorf("%s: metadata=%v spawned=%d carries=%v, want nothing written", what, g.f.Bead("ws-sig").Metadata, len(g.spawned()), g.carries())
	}
}

func pivotItem(body string) RerouteItem    { return RerouteItem{Pivot: true, Body: body} }
func critiqueItem(body string) RerouteItem { return RerouteItem{Body: body} }

// Spec FR 14–16: each pivot is a kind:pivot Draft by the Signal, caused-by it, with
// raise_checkpoint metadata; each Critique is a Draft by the Signal parented to the
// host and caused-by the Signal; the first --critique after a --pivot is its Ask
// Critique, discovered-from the pivot. The Drafts take bd's default priority, not the
// Signal's.
func TestSeedRerouteDraftShape(t *testing.T) {
	g := stubRerouteSeams(t)
	g.f.Mutate("ws-sig", func(b *bd.Bead) { b.Priority = 0 })
	items := []RerouteItem{pivotItem("pivot A"), critiqueItem("ask A"), critiqueItem("plain"), pivotItem("pivot B"), critiqueItem("ask B")}
	if err := SeedReroute(openSignal(), hostID, items, nil); err != nil {
		t.Fatalf("SeedReroute: %v", err)
	}
	if n := len(g.spawned()); n != 5 {
		t.Fatalf("created %d, want 5", n)
	}
	pA, pB := g.draft(t, "pivot A"), g.draft(t, "pivot B")
	type shape struct {
		kind           contract.Kind
		parent, meta   string
		discoveredFrom []string
	}
	want := map[string]shape{
		"pivot A": {contract.KindPivot, "", `"ws-cp"`, nil},
		"ask A":   {contract.KindCritique, hostID, "", []string{pA.ID}},
		"plain":   {contract.KindCritique, hostID, "", nil},
		"pivot B": {contract.KindPivot, "", `"ws-cp"`, nil},
		"ask B":   {contract.KindCritique, hostID, "", []string{pB.ID}},
	}
	for body, w := range want {
		b := g.draft(t, body)
		meta := ""
		if raw, ok := b.Metadata[RaiseCheckpointMeta]; ok {
			meta = string(raw)
		}
		if b.Kind != w.kind || b.Status != "deferred" || !b.HasLabel(contract.DraftedBy("ws-sig")) || !b.HasLabel("kind:"+string(w.kind)) ||
			b.CausedBy != "ws-sig" || b.Parent != w.parent || meta != w.meta || !slices.Equal(b.DiscoveredFrom, w.discoveredFrom) || b.Container {
			t.Errorf("%s = %+v, want %+v as a leaf Draft by the Signal, caused-by it", body, b, w)
		}
		if b.Priority != 2 {
			t.Errorf("%s priority = %d, want bd's default, not the Signal's", body, b.Priority)
		}
	}
	rows, err := g.f.Edges(hostID, bd.Up, "parent-child")
	if err != nil || len(rows) != 3 {
		t.Errorf("host children = %v, %v, want the 3 Critiques", rows, err)
	}
}

// With the Signal's claim unheld the fake refuses the raise_merges write and, with no
// merges to record, the Draft create: nothing is filed.
func TestSeedRerouteUnheldClaimIsRefused(t *testing.T) {
	for name, merges := range map[string][]RaiseMerge{"metadata write": {{Pivot: "ws-old", Evidence: "e", After: 1}}, "draft create": nil} {
		ft := &faultT{TB: t}
		g := newRerouteGraph(t, ft, false)
		g.gate(bd.Bead{ID: "ws-old", Kind: contract.KindPivot, Status: "open"})
		err := SeedReroute(openSignal(), hostID, []RerouteItem{critiqueItem("c"), critiqueItem("ask")}, merges)
		if err == nil || len(ft.errs) == 0 {
			t.Errorf("%s: err = %v, violations = %v, want the fake to refuse the write", name, err, ft.errs)
		}
		if n := len(g.spawned()); n != 0 {
			t.Errorf("%s: filed %d Drafts, want none", name, n)
		}
		if _, has := g.f.Bead("ws-sig").Metadata[RaiseMergesMeta]; has {
			t.Errorf("%s: raise_merges written without the claim", name)
		}
	}
}

// Spec FR 30: one triage.reroute record, naming the host and the pivot, Critique and
// merge ids; nothing is carried here and the Signal is not closed.
func TestSeedRerouteRecordsTriageReroute(t *testing.T) {
	evs := eventlogtest.Capture(t)
	g := stubRerouteSeams(t)
	g.gate(bd.Bead{ID: "ws-old", Kind: contract.KindPivot, Status: "open"})
	if err := SeedReroute(openSignal(), hostID, []RerouteItem{pivotItem("p"), critiqueItem("c"), critiqueItem("ask")}, []RaiseMerge{{Pivot: "ws-old", Evidence: "same FR", After: 2}}); err != nil {
		t.Fatalf("SeedReroute: %v", err)
	}
	again := g.f.Bead("ws-sig")
	if err := reconcileSignal(again, ""); err != nil {
		t.Fatalf("flagless re-run: %v", err)
	}
	var re []eventlogtest.Event
	for _, e := range *evs {
		if e.Name == "triage.reroute" {
			re = append(re, e)
		}
	}
	if len(re) != 2 {
		t.Fatalf("events = %+v, want a triage.reroute per run", *evs)
	}
	a := re[0].Attrs
	pivots, crit, ask := g.draft(t, "p").ID, g.draft(t, "c").ID, g.draft(t, "ask").ID
	if a["host"] != hostID || fmt.Sprint(a["pivots"]) != "["+pivots+"]" || fmt.Sprint(a["critiques"]) != "["+crit+" "+ask+"]" || fmt.Sprint(a["merges"]) != "[ws-old]" {
		t.Errorf("attrs = %+v, want host, pivots, critiques and merges", a)
	}
	if fmt.Sprint(re[1].Attrs["merges"]) != "[ws-old]" || re[1].Attrs["host"] != hostID {
		t.Errorf("re-run attrs = %+v, want the host and merges read back from the Signal's metadata", re[1].Attrs)
	}
}

// Spec FR 41–42, decision 7: reconcile carries the Signal's ordering dependents onto
// the host and its Latches onto the first pivot Draft, else the first Critique Draft;
// a flagless re-run re-asks the idempotent carry rather than stacking another.
func TestSeedRerouteCarries(t *testing.T) {
	// seedCarry gives the Signal an open Latch to carry (newRerouteGraph seeds its ordering dependent).
	seedCarry := func(g *rerouteGraph) {
		g.seed(bd.Bead{ID: "ws-latch", Kind: contract.KindLatch, Status: "open", Title: "jira wait"})
		g.f.Mutate("ws-sig", func(b *bd.Bead) { b.BlockedBy = append(b.BlockedBy, "ws-latch") })
	}
	g := stubRerouteSeams(t)
	seedCarry(g)
	if err := SeedReroute(openSignal(), hostID, []RerouteItem{critiqueItem("c1"), pivotItem("p"), critiqueItem("ask")}, nil); err != nil {
		t.Fatal(err)
	}
	p := g.draft(t, "p").ID
	if got := g.carried(hostID); !slices.Equal(got, []string{waiterID}) {
		t.Errorf("host waited on by %v, want the Signal's ordering dependent", got)
	}
	if got := g.f.Bead(p).BlockedBy; !slices.Equal(got, []string{"ws-latch"}) {
		t.Errorf("first pivot Draft blocked by %v, want the Latch (Latches go to the first pivot)", got)
	}
	if got := g.f.Bead(g.draft(t, "c1").ID).BlockedBy; len(got) != 0 {
		t.Errorf("Critique Draft blocked by %v, want nothing carried", got)
	}
	if err := reconcileSignal(g.f.Bead("ws-sig"), ""); err != nil {
		t.Fatal(err)
	}
	if got := g.carried(hostID); !slices.Equal(got, []string{waiterID}) || !slices.Equal(g.f.Bead(p).BlockedBy, []string{"ws-latch"}) {
		t.Errorf("after the re-run host waited on by %v, pivot blocked by %v, want the same carry once", got, g.f.Bead(p).BlockedBy)
	}

	g2 := stubRerouteSeams(t)
	seedCarry(g2)
	if err := SeedReroute(openSignal(), hostID, []RerouteItem{critiqueItem("c1"), critiqueItem("c2")}, nil); err != nil {
		t.Fatal(err)
	}
	if got := g2.f.Bead(g2.draft(t, "c1").ID).BlockedBy; !slices.Equal(got, []string{"ws-latch"}) {
		t.Errorf("first Critique Draft blocked by %v, want the Latch", got)
	}
	if got := g2.f.Bead(g2.draft(t, "c2").ID).BlockedBy; len(got) != 0 {
		t.Errorf("second Critique Draft blocked by %v, want nothing carried", got)
	}
}

// A failed carry fails the reconcile, leaving the Drafts for the next run to carry.
func TestSeedRerouteCarryErrorFails(t *testing.T) {
	g := stubRerouteSeams(t)
	g.f.FailOn("AddEdge", "*", errors.New("bd down"))
	if err := SeedReroute(openSignal(), hostID, []RerouteItem{critiqueItem("c")}, nil); err == nil {
		t.Fatal("want the carry error")
	}
	if len(g.spawned()) != 1 {
		t.Errorf("spawned %d beads, want the Critique Draft left for the next run", len(g.spawned()))
	}
}

// Spec FR 23, decision 4: a merge writes nothing to its target; the targets and
// evidence ride on the Signal's own metadata for the publish. The Signal's own
// Critique carries the Ask and is what the publish closes the Signal on.
func TestSeedRerouteRecordsMergesOnSignal(t *testing.T) {
	g := stubRerouteSeams(t)
	g.f.Mutate("ws-sig", func(b *bd.Bead) { b.Metadata = bd.Meta{"keep": json.RawMessage(`"me"`)} })
	g.gate(bd.Bead{ID: "ws-old", Kind: contract.KindPivot, Status: "open"})
	if err := SeedReroute(openSignal(), hostID, []RerouteItem{critiqueItem("ask")}, []RaiseMerge{{Pivot: "ws-old", Evidence: "same FR"}}); err != nil {
		t.Fatalf("SeedReroute: %v", err)
	}
	got := g.merges(t, "ws-sig")
	if len(got) != 1 || got[0].Pivot != "ws-old" || got[0].Evidence != "same FR" {
		t.Errorf("signal metadata = %v, want raise_merges naming ws-old with its evidence", g.f.Bead("ws-sig").Metadata)
	}
	if string(g.f.Bead("ws-sig").Metadata["keep"]) != `"me"` {
		t.Errorf("signal metadata = %v, want its other keys kept", g.f.Bead("ws-sig").Metadata)
	}
	if n := len(g.spawned()); n != 1 {
		t.Errorf("created %d, want only the Ask Critique", n)
	}
	if ask := g.draft(t, "ask"); !slices.Equal(ask.DiscoveredFrom, []string{"ws-old"}) {
		t.Errorf("Ask Critique discovered-from = %v, want the merged pivot (Spec FR 16)", ask.DiscoveredFrom)
	}
	if old := g.f.Bead("ws-old"); old.Status != "open" || len(old.Metadata) != 0 || len(old.Labels) != 0 {
		t.Errorf("merge target = %+v, want nothing written to it", old)
	}
}

// A merge's Ask Critique is the first --critique after its argv position that no
// earlier pivot or merge took, as for a --pivot.
func TestSeedRerouteMergeAskPairsByArgvPosition(t *testing.T) {
	g := stubRerouteSeams(t)
	g.gate(bd.Bead{ID: "ws-old", Kind: contract.KindPivot, Status: "open"})
	items := []RerouteItem{critiqueItem("plain"), pivotItem("p"), critiqueItem("ask p"), critiqueItem("ask merge")}
	if err := SeedReroute(openSignal(), hostID, items, []RaiseMerge{{Pivot: "ws-old", Evidence: "e", After: 2}}); err != nil {
		t.Fatalf("SeedReroute: %v", err)
	}
	want := map[string][]string{"plain": nil, "p": nil, "ask p": {g.draft(t, "p").ID}, "ask merge": {"ws-old"}}
	for body, w := range want {
		if got := g.draft(t, body).DiscoveredFrom; !slices.Equal(got, w) {
			t.Errorf("%q discovered-from = %v, want %v", body, got, w)
		}
	}
}

// Whole: every recorded merge needs an Ask Critique discovered-from its pivot.
func TestReconcileRerouteRefusesMergeWithoutAsk(t *testing.T) {
	stubRerouteSeams(t)
	sig := openSignal()
	raw, _ := json.Marshal([]RaiseMerge{{Pivot: "ws-old", Evidence: "e"}})
	sig.Metadata = bd.Meta{"raise_merges": raw}
	drafts := []bd.Bead{{ID: "c", Kind: contract.KindCritique, CausedBy: sig.ID, Parent: hostID}}
	if err := reconcileReroute(sig, drafts); err == nil || !strings.Contains(err.Error(), "ws-old") {
		t.Errorf("err = %v, want a refusal naming the merge", err)
	}
	drafts[0].DiscoveredFrom = []string{"ws-old"}
	if err := reconcileReroute(sig, drafts); err != nil {
		t.Errorf("whole reroute: %v", err)
	}
}

// Spec FR 17–19, 24, 27, 29, 23 and the Ask rule: every refusal writes nothing.
func TestSeedRerouteRefusals(t *testing.T) {
	ok := []RerouteItem{pivotItem("p"), critiqueItem("c")}
	oldPivot := bd.Bead{ID: "ws-old", Kind: contract.KindPivot, Status: "open"}
	cases := map[string]struct {
		setup func(g *rerouteGraph, sig *bd.Bead)
		items []RerouteItem
		merge []RaiseMerge
		want  string
	}{
		"signal closed":     {func(_ *rerouteGraph, s *bd.Bead) { s.Status = "closed" }, ok, nil, "not open"},
		"initiative member": {func(_ *rerouteGraph, s *bd.Bead) { s.Parent = "ws-init" }, ok, nil, "Initiative"},
		"jira":              {func(_ *rerouteGraph, s *bd.Bead) { s.ExternalRef = "jira-PROJ-1" }, ok, nil, "Jira"},
		"chart successor":   {func(g *rerouteGraph, _ *bd.Bead) { g.setSucc(contract.KindChart, "c") }, ok, nil, "chart"},
		"spec successor":    {func(g *rerouteGraph, _ *bd.Bead) { g.setSucc(contract.KindSpec, "s") }, ok, nil, "spec"},
		"initiative succ.":  {func(g *rerouteGraph, _ *bd.Bead) { g.setSucc(contract.KindInitiative, "i") }, ok, nil, "initiative"},
		"existing drafts": {func(g *rerouteGraph, _ *bd.Bead) {
			g.seed(bdtest.Draft("ws-sig", bd.Bead{ID: "ws-x", Kind: contract.KindPivot, CausedBy: "ws-sig"}))
		}, ok, nil, "drop and re-triage to change the reroute"},
		"host missing": {func(g *rerouteGraph, _ *bd.Bead) {
			if err := g.f.Delete([]string{hostID}, bd.UnderClaim("ws-sig")); err != nil {
				t.Fatal(err)
			}
		}, ok, nil, hostID},
		"host closed": {func(g *rerouteGraph, _ *bd.Bead) { g.f.Mutate(hostID, func(b *bd.Bead) { b.Status = "closed" }) }, ok, nil, "not an open"},
		"host not cp": {func(g *rerouteGraph, _ *bd.Bead) {
			g.f.Mutate(hostID, func(b *bd.Bead) { b.Kind = contract.KindChart })
		}, ok, nil, "not an open"},
		"no spec": {func(g *rerouteGraph, _ *bd.Bead) { g.noSpec() }, ok, nil, "no Spec"},
		"open landing": {func(g *rerouteGraph, _ *bd.Bead) {
			g.kid(bd.Bead{ID: "ws-l", Kind: contract.KindLanding, Status: "open"})
		}, ok, nil, "landing"},
		"trailer on main":  {func(g *rerouteGraph, _ *bd.Bead) { g.landed = true }, ok, nil, "landed"},
		"pivot w/o ask":    {nil, []RerouteItem{pivotItem("p")}, nil, "Ask Critique"},
		"ask before pivot": {nil, []RerouteItem{critiqueItem("c"), pivotItem("p")}, nil, "Ask Critique"},
		"empty body":       {nil, []RerouteItem{pivotItem("  "), critiqueItem("c")}, nil, "empty"},
		"merge draft": {func(g *rerouteGraph, _ *bd.Bead) {
			g.gate(bdtest.Draft("ws-x", bd.Bead{ID: "ws-old", Kind: contract.KindPivot}))
		}, []RerouteItem{critiqueItem("c")}, []RaiseMerge{{Pivot: "ws-old", Evidence: "e"}}, "ws-old"},
		"merge not gating": {func(g *rerouteGraph, _ *bd.Bead) { g.seed(oldPivot) },
			[]RerouteItem{critiqueItem("c")}, []RaiseMerge{{Pivot: "ws-old", Evidence: "e"}}, "ws-old"},
		"merge not pivot": {func(g *rerouteGraph, _ *bd.Bead) {
			g.gate(bd.Bead{ID: "ws-old", Kind: contract.KindCritique, Status: "open"})
		}, []RerouteItem{critiqueItem("c")}, []RaiseMerge{{Pivot: "ws-old", Evidence: "e"}}, "ws-old"},
		"merge w/o ask": {func(g *rerouteGraph, _ *bd.Bead) { g.gate(oldPivot) },
			[]RerouteItem{critiqueItem("c")}, []RaiseMerge{{Pivot: "ws-old", Evidence: "e", After: 1}}, "Ask Critique"},
		"nothing asked": {nil, nil, nil, "at least one --pivot or --critique"},
		"merge only": {func(g *rerouteGraph, _ *bd.Bead) { g.gate(oldPivot) },
			nil, []RaiseMerge{{Pivot: "ws-old", Evidence: "e"}}, "needs a --critique carrying the Ask"},
	}
	for name, tc := range cases {
		g := stubRerouteSeams(t)
		sig := openSignal()
		if tc.setup != nil {
			tc.setup(g, &sig)
		}
		err := SeedReroute(sig, hostID, tc.items, tc.merge)
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.want)) {
			t.Errorf("%s: err = %v, want one mentioning %q", name, err, tc.want)
		}
		g.nothingWritten(t, name)
	}
}

// Spec FR 18: the landing refusal tells the human to triage again after the land.
func TestSeedRerouteLandingMessage(t *testing.T) {
	g := stubRerouteSeams(t)
	g.kid(bd.Bead{ID: "ws-l", Kind: contract.KindLanding, Status: "in_progress"})
	err := SeedReroute(openSignal(), hostID, []RerouteItem{critiqueItem("c")}, nil)
	if err == nil || !strings.Contains(err.Error(), "is landing") || !strings.Contains(err.Error(), "triage") {
		t.Errorf("err = %v, want the host-is-landing message", err)
	}
}

// Spec FR 22, 31: open pivots on other FRs and Require Initiatives on an unparented
// Signal do not refuse.
func TestSeedRerouteIgnoresOtherPivotsAndRequireInitiatives(t *testing.T) {
	g := stubRerouteSeams(t)
	g.gate(bd.Bead{ID: "ws-other", Kind: contract.KindPivot, Status: "open"})
	if err := SeedReroute(openSignal(), hostID, []RerouteItem{critiqueItem("c")}, nil); err != nil {
		t.Errorf("SeedReroute: %v", err)
	}
	if n := len(g.spawned()); n != 1 {
		t.Errorf("created %d, want the one Critique", n)
	}
}

// Spec FR 20, 21: an MR warning with the URL when the host has an open MR Watch and
// no open Landing; a note naming an open Surgery. Neither refuses.
func TestSeedRerouteWarnsOfMRAndNotesSurgery(t *testing.T) {
	g := stubRerouteSeams(t)
	g.kid(bd.Bead{ID: "ws-w", Kind: contract.KindMRWatch, Status: "open"})
	g.kid(bd.Bead{ID: "ws-sg", Kind: contract.KindSurgery, Status: "open", Title: "fix by hand"})
	g.kid(bd.Bead{ID: "ws-old-sg", Kind: contract.KindSurgery, Status: "closed"})
	if err := SeedReroute(openSignal(), hostID, []RerouteItem{critiqueItem("c")}, nil); err != nil {
		t.Fatalf("SeedReroute: %v", err)
	}
	all := strings.Join(g.notes, "\n")
	if !strings.Contains(all, "https://gl/mr/7") || !strings.Contains(all, "ws-sg") || strings.Contains(all, "ws-old-sg") {
		t.Errorf("notes = %q, want the MR URL and only the open Surgery", all)
	}
	g2 := stubRerouteSeams(t)
	if err := SeedReroute(openSignal(), hostID, []RerouteItem{critiqueItem("c")}, nil); err != nil || len(g2.notes) != 0 {
		t.Errorf("err=%v notes=%v, want a quiet reroute with neither MR nor Surgery", err, g2.notes)
	}
}

// Spec decision 3, FR 28: a crash mid-reconcile leaves some Drafts; a flagless
// reconcile takes the reroute leg and writes no second set.
// A flagged re-run with no --merge-into replaces leftover merges (clears the key), and
// a Chart or fast-lane reconcile clears them too: no merges survive without Drafts.
func TestLeftoverRerouteMergesAreCleared(t *testing.T) {
	leftover := bd.Meta{RaiseMergesMeta: json.RawMessage(`[{"pivot":"ws-old"}]`), "keep": json.RawMessage(`"me"`)}
	g := stubRerouteSeams(t)
	g.f.Mutate("ws-sig", func(b *bd.Bead) { b.Metadata = leftover })
	if err := SeedReroute(openSignal(), hostID, []RerouteItem{critiqueItem("c")}, nil); err != nil {
		t.Fatal(err)
	}
	meta := g.f.Bead("ws-sig").Metadata
	if _, left := meta[RaiseMergesMeta]; left || string(meta["keep"]) != `"me"` {
		t.Errorf("reroute re-run left metadata %v, want %s cleared and the other key kept", meta, RaiseMergesMeta)
	}

	g = stubRerouteSeams(t)
	g.f.Mutate("ws-sig", func(b *bd.Bead) { b.Metadata = leftover })
	if err := reconcileSignal(g.f.Bead("ws-sig"), ""); err != nil {
		t.Fatal(err)
	}
	if _, left := g.f.Bead("ws-sig").Metadata[RaiseMergesMeta]; left {
		t.Errorf("chart leg left %s on the Signal", RaiseMergesMeta)
	}
}

func TestRerouteRerunAfterCrashConverges(t *testing.T) {
	g := stubRerouteSeams(t)
	// a crash left the pivot, but not its Ask Critique: the flagless run cannot invent a body.
	g.seed(bdtest.Draft("ws-sig", bd.Bead{ID: "ws-p", Kind: contract.KindPivot, CausedBy: "ws-sig", Metadata: bd.Meta{RaiseCheckpointMeta: json.RawMessage(`"ws-cp"`)}}))
	err := reconcileSignal(g.f.Bead("ws-sig"), "")
	if err == nil || !strings.Contains(err.Error(), "Ask Critique") {
		t.Errorf("flagless re-run over a half-filed pivot = %v, want a drop-and-re-triage error", err)
	}
	if n := len(g.spawned()); n != 0 || len(g.cuts) != 0 {
		t.Errorf("spawned=%d cuts=%v, a flagless run must write no Draft and no Chart", n, g.cuts)
	}

	// A complete set converges: the flagless run takes the reroute leg, not the Chart leg.
	g2 := stubRerouteSeams(t)
	items := []RerouteItem{pivotItem("p"), critiqueItem("ask")}
	if err := SeedReroute(openSignal(), hostID, items, nil); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := reconcileSignal(g2.f.Bead("ws-sig"), ""); err != nil {
			t.Fatalf("flagless reconcile: %v", err)
		}
	}
	if n := len(g2.spawned()); n != 2 || len(g2.cuts) != 0 {
		t.Errorf("spawned=%d cuts=%v, want the 2 Drafts and no Chart", n, g2.cuts)
	}
}

// Spec FR 25 and the mix guard: the Chart and fast-lane legs, SeedSpec and
// SeedInitiative refuse beside reroute Drafts, writing nothing.
func TestOtherLegsRefuseBesideRerouteDrafts(t *testing.T) {
	g := stubRerouteSeams(t)
	g.seed(bdtest.Draft("ws-sig", bd.Bead{ID: "ws-p", Kind: contract.KindPivot, CausedBy: "ws-sig"}),
		bdtest.Draft("ws-sig", bd.Bead{ID: "ws-c", Kind: contract.KindCritique, CausedBy: "ws-sig", Parent: hostID, DiscoveredFrom: []string{"ws-p"}}))
	g.setSucc(contract.KindSpec, "ws-spec") // a fast-lane leg beside reroute Drafts
	if err := reconcileSignal(openSignal(), ""); err == nil {
		t.Error("fast-lane leg beside reroute Drafts must error")
	}
	g.drop(t, contract.KindSpec)
	g.setSucc(contract.KindChart, "ws-chart")
	if err := reconcileSignal(openSignal(), ""); err == nil {
		t.Error("Chart leg beside reroute Drafts must error")
	}
	g.drop(t, contract.KindChart)
	if err := SeedSpec(openSignal(), "", "body", ""); err == nil {
		t.Error("SeedSpec beside reroute Drafts must error")
	}
	if err := SeedInitiative(openSignal(), "", "body", ""); err == nil {
		t.Error("SeedInitiative beside reroute Drafts must error")
	}
	if len(g.spawned()) != 0 || len(g.cuts) != 0 || len(g.carries()) != 0 {
		t.Errorf("spawned=%d cuts=%v carries=%v, want nothing written", len(g.spawned()), g.cuts, g.carries())
	}
}

// Beside a published reroute (a pivot or Critique caused-by the Signal, no longer a
// Draft) the Chart leg refuses too.
func TestChartLegRefusesBesidePublishedReroute(t *testing.T) {
	for _, k := range []contract.Kind{contract.KindPivot, contract.KindCritique} {
		g := stubRerouteSeams(t)
		g.setSucc(k, "ws-succ")
		if err := reconcileSignal(openSignal(), ""); err == nil {
			t.Errorf("Chart leg beside a %s successor must error", k)
		}
		if n := len(g.spawned()); n != 0 {
			t.Errorf("spawned=%d, want nothing written", n)
		}
	}
}

// A crash between Drafts must not lose the merges: they are on the Signal before the
// first Draft exists.
func TestSeedRerouteRecordsMergesBeforeFirstDraft(t *testing.T) {
	g := stubRerouteSeams(t)
	g.gate(bd.Bead{ID: "ws-old", Kind: contract.KindPivot, Status: "open"})
	g.f.FailOn("Create", "*", errors.New("bd down"))
	items := []RerouteItem{pivotItem("p"), critiqueItem("ask"), critiqueItem("merge ask")}
	if err := SeedReroute(openSignal(), hostID, items, []RaiseMerge{{Pivot: "ws-old", Evidence: "same FR", After: 2}}); err == nil {
		t.Fatal("want the crash error")
	}
	if got := g.merges(t, "ws-sig"); len(got) != 1 || got[0].Pivot != "ws-old" {
		t.Errorf("signal metadata = %v, want raise_merges written before the crash", g.f.Bead("ws-sig").Metadata)
	}
}

// Each Draft is titled from its own body, not the Signal's: a pivot by its FR line
// ("<FR>: <what's wrong>"), a Critique by its first heading.
func TestSeedRerouteTitlesDraftsFromTheirBodies(t *testing.T) {
	g := stubRerouteSeams(t)
	items := []RerouteItem{
		pivotItem("FR: 12 index choice\nEvidence: the index is not on prod"),
		critiqueItem("# most_cited drives from the wrong index\n\nbody"),
		critiqueItem("no heading here\nsecond line"),
	}
	if err := SeedReroute(openSignal(), hostID, items, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{"FR: 12 index choice", "most_cited drives from the wrong index", "no heading here"}
	for i, it := range items {
		if got := g.draft(t, it.Body).Title; got != want[i] {
			t.Errorf("title of %q = %q, want %q", it.Body, got, want[i])
		}
	}
}

// A flagless re-run checks the pivots' recorded host against the Critiques' host, as
// the publish recheck does.
func TestReconcileRerouteRefusesPivotHostDisagreement(t *testing.T) {
	stubRerouteSeams(t)
	sig := openSignal()
	drafts := []bd.Bead{
		{ID: "p", Kind: contract.KindPivot, CausedBy: sig.ID, Metadata: bd.Meta{RaiseCheckpointMeta: json.RawMessage(`"ws-other"`)}},
		{ID: "c", Kind: contract.KindCritique, CausedBy: sig.ID, Parent: hostID, DiscoveredFrom: []string{"p"}},
	}
	err := reconcileReroute(sig, drafts)
	if err == nil || !strings.Contains(err.Error(), "more than one host") {
		t.Errorf("err = %v, want a more-than-one-host refusal", err)
	}
}

// A blocked Landing is as much a Landing as an open one: the host refuses.
func TestCheckHostRefusesBlockedLanding(t *testing.T) {
	reads := NewHostReads(
		func(string) (bd.Bead, error) {
			return bd.Bead{ID: hostID, Kind: contract.KindCheckpoint, Status: "in_progress"}, nil
		},
		func(string) (string, bool, error) { return "ws-spec", true, nil },
		func(string, contract.Kind) ([]bd.Bead, error) { return []bd.Bead{{ID: "ws-l", Status: "blocked"}}, nil },
		func(bd.Bead, string) (bool, error) { return false, nil },
	)
	if _, _, err := CheckHost(hostID, reads); err == nil || !strings.Contains(err.Error(), "landing") {
		t.Errorf("err = %v, want a landing refusal", err)
	}
}

// A pivot Draft naming no host is refused at reconcile as at publish.
func TestRerouteHostRefusesPivotWithoutHost(t *testing.T) {
	_, err := RerouteHost([]bd.Bead{{ID: "p", Kind: contract.KindPivot}}, nil)
	if err == nil || !strings.Contains(err.Error(), "names no host") {
		t.Errorf("err = %v, want a names-no-host refusal", err)
	}
}

// A reroute onto a host another Device stamped refuses before any Draft or metadata write.
func TestSeedRerouteForeignDeviceStamp(t *testing.T) {
	for _, c := range []struct {
		name, stamp string
		sync, deny  bool
	}{{"other", "other", true, true}, {"mine", "here", true, false}, {"unstamped", "", true, false}, {"no remote", "other", false, false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Cleanup(bd.PinSyncRemote(c.sync))
			g := stubRerouteSeams(t)
			t.Cleanup(bd.PinActor("me@here")) // after the graph: its stub pins its own actor
			if c.stamp != "" {
				g.f.Mutate(hostID, func(b *bd.Bead) { b.Labels = append(b.Labels, "device:"+c.stamp) })
			}
			err := SeedReroute(openSignal(), hostID, []RerouteItem{critiqueItem("c")}, nil)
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
