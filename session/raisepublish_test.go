package session

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/luffy"
)

// rr is a per-test graph for a raise's publish: the creator ws-sig (a Signal), a host
// Checkpoint ws-cp serving the Spec ws-spec, and the Drafts a test seeds. The publish runs
// through bd.Core on the fake, so a test asserts the graph it leaves.
type rr struct {
	*bdtest.Fake
	creator string
	landed  bool // what the host-landed git check answers
}

func swapSeam[T any](t *testing.T, p *T, v T) {
	t.Helper()
	old := *p
	t.Cleanup(func() { *p = old })
	*p = v
}

func newRR(t *testing.T) *rr {
	t.Helper()
	eventlogtest.Capture(t)
	g := &rr{creator: "ws-sig"}
	g.Fake = bdtest.New(t,
		bd.Bead{ID: "ws-sig", Kind: contract.KindSignal, Status: "open"},
		bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "open", CausedBy: "ws-spec"},
		bd.Bead{ID: "ws-spec", Kind: contract.KindSpec, Status: "closed"},
	)
	swapSeam(t, &landedOnMainline, func(bd.Bead, string) (bool, error) { return g.landed, nil })
	return g
}

// draft seeds Drafts of the creator.
func (g *rr) draft(bs ...bd.Bead) {
	for _, b := range bs {
		g.Seed(bdtest.Draft(g.creator, b))
	}
}

// has reports whether the graph holds from → to of typ.
func (g *rr) has(from, to, typ string) bool {
	b := g.Bead(from)
	switch typ {
	case "blocks":
		return slices.Contains(b.BlockedBy, to)
	case "related":
		return slices.Contains(b.Related, to)
	case "caused-by":
		return b.CausedBy == to
	case "discovered-from":
		return slices.Contains(b.DiscoveredFrom, to)
	}
	return false
}

// evidence is the comments on id, in order.
func (g *rr) evidence(id string) []string {
	cs, _ := bd.Comments(id)
	var out []string
	for _, c := range cs {
		out = append(out, c.Text)
	}
	return out
}

func pivotDraft(id string) bd.Bead {
	return bd.Bead{ID: id, Kind: contract.KindPivot, CausedBy: "ws-sig", Metadata: bd.Meta{luffy.RaiseCheckpointMeta: json.RawMessage(`"ws-cp"`)}}
}

func critiqueDraft(id string) bd.Bead {
	return bd.Bead{ID: id, Kind: contract.KindCritique, CausedBy: "ws-sig", Parent: "ws-cp"}
}

func (g *rr) merge(pivot string) {
	raw, _ := json.Marshal([]luffy.RaiseMerge{{Pivot: pivot, Evidence: "same FR"}})
	g.Mutate(g.creator, func(b *bd.Bead) { b.Metadata = bd.Meta{luffy.RaiseMergesMeta: raw} })
	g.Seed(bd.Bead{ID: pivot, Kind: contract.KindPivot, Status: "open"})
}

// openedDrafts reports whether every id is open and has lost its drafted-by label.
func (g *rr) published(ids ...string) bool {
	for _, id := range ids {
		b := g.Bead(id)
		if b.Status != "open" || slices.Contains(b.Labels, "drafted-by:"+g.creator) {
			return false
		}
	}
	return true
}

func TestPublishRerouteHandsGateMergeAndClose(t *testing.T) {
	g := newRR(t)
	g.draft(pivotDraft("ws-p1"), critiqueDraft("ws-c1"))
	g.merge("ws-old")
	if err := PublishDrafts("ws-sig", nil); err != nil {
		t.Fatal(err)
	}
	for _, e := range [][3]string{{"ws-cp", "ws-p1", "blocks"}, {"ws-p1", "ws-spec", "related"}, {"ws-old", "ws-sig", "caused-by"}} {
		if !g.has(e[0], e[1], e[2]) {
			t.Errorf("edge %v missing", e)
		}
	}
	if !g.published("ws-p1", "ws-c1") {
		t.Error("Drafts not opened and unlabelled")
	}
	if sig := g.Bead("ws-sig"); sig.Status != "closed" || sig.CloseReason != "rerouted: ws-c1, ws-old, ws-p1" {
		t.Errorf("signal = %s %q, want closed rerouted: ws-c1, ws-old, ws-p1", sig.Status, sig.CloseReason)
	}
	if ev := g.evidence("ws-old"); len(ev) != 1 || !strings.HasPrefix(ev[0], "Rerouted from ws-sig\n") || !strings.Contains(ev[0], "same FR") {
		t.Errorf("comments = %q, want the marker and evidence once on ws-old", ev)
	}
}

func TestPublishCritiqueOnlyRerouteHandsOnlyTheClose(t *testing.T) {
	g := newRR(t)
	g.draft(critiqueDraft("ws-c1"))
	if err := PublishDrafts("ws-sig", nil); err != nil {
		t.Fatal(err)
	}
	if cp := g.Bead("ws-cp"); len(cp.BlockedBy) != 0 {
		t.Errorf("host blocked by %v, want none", cp.BlockedBy)
	}
	if sig := g.Bead("ws-sig"); sig.Status != "closed" || sig.CloseReason != "rerouted: ws-c1" {
		t.Errorf("signal = %s %q, want closed rerouted: ws-c1", sig.Status, sig.CloseReason)
	}
}

// An edge the graph already holds is not handed again: the one batch would fail on it.
func TestPublishRerouteFiltersPresentEdges(t *testing.T) {
	g := newRR(t)
	g.draft(pivotDraft("ws-p1"), critiqueDraft("ws-c1"))
	g.merge("ws-old")
	g.Mutate("ws-old", func(b *bd.Bead) { b.CausedBy = "ws-sig" })
	g.Mutate("ws-cp", func(b *bd.Bead) { b.BlockedBy = []string{"ws-p1"} })
	if err := PublishDrafts("ws-sig", nil); err != nil {
		t.Fatalf("a present edge failed the batch: %v", err)
	}
	if !g.has("ws-cp", "ws-p1", "blocks") || !g.has("ws-p1", "ws-spec", "related") || !g.published("ws-p1", "ws-c1") {
		t.Error("the gate or the Drafts did not land")
	}
}

func TestPublishRerouteRecheckFailuresKeepTheSignalOpen(t *testing.T) {
	for name, break_ := range map[string]func(g *rr){
		"host closed":   func(g *rr) { g.Mutate("ws-cp", func(b *bd.Bead) { b.Status = "closed" }) },
		"no Spec":       func(g *rr) { g.Mutate("ws-cp", func(b *bd.Bead) { b.CausedBy = "" }) },
		"open Landing":  func(g *rr) { g.Seed(bd.Bead{ID: "ws-l", Kind: contract.KindLanding, Status: "open", Parent: "ws-cp"}) },
		"landed":        func(g *rr) { g.landed = true },
		"two hosts":     func(g *rr) { g.Mutate("ws-c1", func(b *bd.Bead) { b.Parent = "ws-other" }) },
		"not a checkpt": func(g *rr) { g.Mutate("ws-cp", func(b *bd.Bead) { b.Kind = contract.KindErrand }) },
	} {
		t.Run(name, func(t *testing.T) {
			g := newRR(t)
			g.draft(pivotDraft("ws-p1"), critiqueDraft("ws-c1"))
			break_(g)
			// RecordDrafts returns the failure it recorded
			if err := PublishDrafts("ws-sig", nil); err == nil {
				t.Error("publish succeeded, want a failure")
			}
			if g.Bead("ws-sig").Status != "open" || g.Bead("ws-p1").Status != "deferred" || g.Bead("ws-c1").Status != "deferred" {
				t.Error("the batch ran; the Signal must stay open and the Drafts deferred")
			}
		})
	}
}

// Merges with no reroute Drafts are a failed reroute's leftover (Spec decision 4): the
// Signal publishes as a plain Chart close, with no caused-by edge and no comment.
func TestPublishLeftoverMergesHandNoEdgeNorComment(t *testing.T) {
	g := newRR(t)
	g.merge("ws-old")
	g.Seed(bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Status: "open", CausedBy: "ws-sig"})
	if err := PublishDrafts("ws-sig", nil); err != nil {
		t.Fatal(err)
	}
	if sig := g.Bead("ws-sig"); sig.Status != "closed" || sig.CloseReason != "charted: ws-chart" {
		t.Errorf("signal = %s %q, want closed charted: ws-chart", sig.Status, sig.CloseReason)
	}
	if g.has("ws-old", "ws-sig", "caused-by") || len(g.evidence("ws-old")) != 0 {
		t.Error("leftover merges wrote an edge or a comment")
	}
}

// The evidence comment is posted once. A comment lost after the batch opened the Drafts
// is posted again by the re-publish, though that sees no Drafts, and never doubled.
func TestPublishMergeCommentPostedOnceAndReposted(t *testing.T) {
	g := newRR(t)
	g.draft(critiqueDraft("ws-c1"))
	g.merge("ws-old")
	g.FailOn("AddComment", "ws-old", errors.New("1213"))
	if err := PublishDrafts("ws-sig", nil); err == nil {
		t.Fatal("first publish: want the comment failure")
	}
	if !g.published("ws-c1") || g.Bead("ws-sig").Status != "closed" {
		t.Fatalf("batch did not land: %+v", g.Bead("ws-sig"))
	}
	if n := len(g.evidence("ws-old")); n != 0 {
		t.Fatalf("comments = %d after the failed post, want 0", n)
	}
	g.Heal("AddComment", "ws-old")
	for i := 0; i < 2; i++ {
		if err := PublishDrafts("ws-sig", nil); err != nil {
			t.Fatal(err)
		}
		if n := len(g.evidence("ws-old")); n != 1 {
			t.Errorf("comments = %d after publish %d, want 1", n, i+2)
		}
	}
	// A longer Signal id carrying this one as a prefix is not this Signal's marker.
	g.Replace(g.Bead("ws-sig"), g.Bead("ws-old"), g.Bead("ws-c1"), g.Bead("ws-cp"), g.Bead("ws-spec"))
	if err := bd.AddComment("ws-old", "Rerouted from ws-sig2\n\nother"); err != nil {
		t.Fatal(err)
	}
	if err := PublishDrafts("ws-sig", nil); err != nil {
		t.Fatal(err)
	}
	if ev := g.evidence("ws-old"); len(ev) != 2 || !strings.HasPrefix(ev[1], "Rerouted from ws-sig\n") {
		t.Errorf("comments = %q, want the lost marker posted after the other Signal's", ev)
	}
}

// A publish whose batch fails lands nothing; the retry converges to one set of edges and
// one evidence comment.
func TestPublishBatchFailureLandsNothingAndRetryConverges(t *testing.T) {
	g := newRR(t)
	g.draft(pivotDraft("ws-p1"), critiqueDraft("ws-c1"))
	g.merge("ws-old")
	g.FailOn("Batch", "*", errors.New("1213"))
	if err := PublishDrafts("ws-sig", nil); err == nil {
		t.Fatal("want the batch failure")
	}
	if g.Bead("ws-p1").Status != "deferred" || g.Bead("ws-c1").Status != "deferred" || g.Bead("ws-sig").Status != "open" {
		t.Error("Drafts opened or the Signal closed past a failed batch")
	}
	if g.has("ws-cp", "ws-p1", "blocks") || g.has("ws-p1", "ws-spec", "related") || g.has("ws-old", "ws-sig", "caused-by") || len(g.evidence("ws-old")) != 0 {
		t.Error("an edge or a comment landed past a failed batch")
	}
	g.Heal("Batch", "*")
	for i := 0; i < 2; i++ {
		if err := PublishDrafts("ws-sig", nil); err != nil {
			t.Fatal(err)
		}
	}
	if !g.has("ws-cp", "ws-p1", "blocks") || !g.has("ws-p1", "ws-spec", "related") || !g.has("ws-old", "ws-sig", "caused-by") {
		t.Error("the retry did not land the edges")
	}
	if cp := g.Bead("ws-cp"); len(cp.BlockedBy) != 1 {
		t.Errorf("host blocked by %v, want exactly ws-p1", cp.BlockedBy)
	}
	if n := len(g.evidence("ws-old")); n != 1 {
		t.Errorf("comments = %d, want 1", n)
	}
}

func TestPublishReroutedSignalAlreadyClosedClosesNothing(t *testing.T) {
	g := newRR(t)
	g.Mutate("ws-sig", func(b *bd.Bead) { b.Status, b.CloseReason = "closed", "kept" })
	g.draft(critiqueDraft("ws-c1"))
	if err := PublishDrafts("ws-sig", nil); err != nil {
		t.Fatal(err)
	}
	if sig := g.Bead("ws-sig"); sig.CloseReason != "kept" || !g.published("ws-c1") {
		t.Errorf("close reason = %q, published = %v, want the old close kept and the Draft opened", sig.CloseReason, g.published("ws-c1"))
	}
}

// A drop deletes the Drafts and clears the Signal's raise_merges, leaving it open.
func TestDropDraftsClearsRerouteMerges(t *testing.T) {
	eventlogtest.Capture(t)
	g := dropGraph(t, "ws-sig")
	sig := bd.Bead{ID: "ws-sig", Kind: contract.KindSignal}
	if err := DropDrafts(sig, bd.UnderClaim("ws-sig")); err != nil {
		t.Fatal(err)
	}
	dropped(t, g, "ws-sig")
	if g.Bead("ws-sig").Status != "in_progress" {
		t.Errorf("the drop changed the Signal's status to %q", g.Bead("ws-sig").Status)
	}
	// the passed copy may predate the reconcile: a key that is already gone still drops cleanly
	if err := DropDrafts(sig, bd.UnderClaim("ws-sig")); err != nil {
		t.Errorf("a repeat drop failed: %v", err)
	}
	// a failed delete must not clear the merges
	g.Seed(bdtest.Draft("ws-sig", bd.Bead{ID: "d2", Kind: contract.KindCritique}))
	g.Mutate("ws-sig", func(b *bd.Bead) { b.Metadata = bd.Meta{luffy.RaiseMergesMeta: json.RawMessage(`[]`)} })
	g.FailOn("Delete", "*", errors.New("locked"))
	if err := DropDrafts(sig, bd.UnderClaim("ws-sig")); err == nil {
		t.Error("a failed delete succeeded")
	}
	if _, ok := g.Bead("ws-sig").Metadata[luffy.RaiseMergesMeta]; !ok {
		t.Error("a failed delete cleared the merges")
	}
}

// errandRaise fakes an Errand creator ws-errand whose raise Drafts carry no caused-by edge: the
// gate keys on the pivot's raise_checkpoint metadata alone (ADR 0326 §4).
func errandRaise(t *testing.T) *rr {
	g := newRR(t)
	g.Seed(bd.Bead{ID: "ws-errand", Kind: contract.KindErrand, Status: "in_progress"})
	g.creator = "ws-errand"
	return g
}

func errandPivot(id string) bd.Bead {
	p := pivotDraft(id)
	p.CausedBy = ""
	return p
}

func errandCritique(id string) bd.Bead {
	c := critiqueDraft(id)
	c.CausedBy = ""
	return c
}

func TestPublishErrandRaiseHandsGateAndNoClose(t *testing.T) {
	g := errandRaise(t)
	g.draft(errandPivot("ws-p1"), errandCritique("ws-c1"))
	if err := PublishDrafts("ws-errand", nil); err != nil {
		t.Fatal(err)
	}
	if !g.has("ws-cp", "ws-p1", "blocks") || !g.has("ws-p1", "ws-spec", "related") || !g.published("ws-p1", "ws-c1") {
		t.Error("the gate or the Drafts did not land")
	}
	if g.Bead("ws-errand").Status != "in_progress" {
		t.Errorf("status = %s, want the Errand left in_progress", g.Bead("ws-errand").Status)
	}
}

func TestPublishErrandCritiqueOnlyRaiseHandsNoGate(t *testing.T) {
	g := errandRaise(t)
	g.draft(errandCritique("ws-c1"))
	if err := PublishDrafts("ws-errand", nil); err != nil {
		t.Fatal(err)
	}
	if !g.published("ws-c1") || len(g.Bead("ws-cp").BlockedBy) != 0 || g.Bead("ws-errand").Status != "in_progress" {
		t.Error("want a bare open of the Critique")
	}
}

func TestPublishErrandMergeIsDiscoveredFromAndCommentedOnce(t *testing.T) {
	g := errandRaise(t)
	g.draft(errandCritique("ws-c1"))
	g.merge("ws-old")
	if err := PublishDrafts("ws-errand", nil); err != nil {
		t.Fatal(err)
	}
	if !g.has("ws-old", "ws-errand", "discovered-from") {
		t.Error("lineage edge missing")
	}
	if g.Bead("ws-errand").Status != "in_progress" {
		t.Errorf("status = %s, want the Errand left in_progress", g.Bead("ws-errand").Status)
	}
	if ev := g.evidence("ws-old"); len(ev) != 1 || !strings.HasPrefix(ev[0], "Raised by Errand ws-errand\n") {
		t.Errorf("comments = %q, want the Raised by Errand marker once", ev)
	}
	if err := PublishDrafts("ws-errand", nil); err != nil {
		t.Fatal(err)
	}
	if n := len(g.evidence("ws-old")); n != 1 {
		t.Errorf("comments = %d across two publishes, want 1", n)
	}
}

func TestPublishErrandRaiseRecheckFailureKeepsDraftsDeferred(t *testing.T) {
	g := errandRaise(t)
	g.draft(errandPivot("ws-p1"), errandCritique("ws-c1"))
	g.Seed(bd.Bead{ID: "ws-l", Kind: contract.KindLanding, Status: "open", Parent: "ws-cp"})
	if err := PublishDrafts("ws-errand", nil); err == nil {
		t.Error("publish succeeded, want the Landing failure")
	}
	if g.Bead("ws-p1").Status != "deferred" || g.Bead("ws-errand").Status != "in_progress" {
		t.Error("want Drafts deferred and the Errand in_progress")
	}
}

func TestDropDraftsClearsErrandRaiseMerges(t *testing.T) {
	eventlogtest.Capture(t)
	g := bdtest.New(t, bdtest.Claimed(bd.Bead{ID: "ws-errand", Kind: contract.KindErrand, Metadata: bd.Meta{luffy.RaiseMergesMeta: json.RawMessage(`[]`)}}))
	if err := DropDrafts(bd.Bead{ID: "ws-errand", Kind: contract.KindErrand}, bd.UnderClaim("ws-errand")); err != nil {
		t.Fatal(err)
	}
	if _, ok := g.Bead("ws-errand").Metadata[luffy.RaiseMergesMeta]; ok {
		t.Error("raise_merges survived the drop")
	}
}

// A Signal's clean-exit close names the successor the publish found: Chart, Spec or Initiative.
func TestSignalClosingNamesSuccessor(t *testing.T) {
	for _, c := range []struct {
		kind contract.Kind
		want string
	}{
		{contract.KindChart, "charted: ws-s"},
		{contract.KindSpec, "specced: ws-s"},
		{contract.KindInitiative, "initiative: ws-s"},
	} {
		g := newRR(t)
		g.Seed(bd.Bead{ID: "ws-s", Kind: c.kind, Status: "open", CausedBy: "ws-sig"})
		if err := PublishDrafts("ws-sig", nil); err != nil {
			t.Fatal(err)
		}
		if sig := g.Bead("ws-sig"); sig.Status != "closed" || sig.CloseReason != c.want {
			t.Errorf("%s: signal = %s %q, want closed %s", c.kind, sig.Status, sig.CloseReason, c.want)
		}
	}
}
