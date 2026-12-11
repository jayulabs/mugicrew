package jinbe

import (
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
)

// remRec reads the Remnant leg's bd writes back off the rig's graph.
type remRec struct {
	*jinbeSeamRec
}

// keptBy is the Kept: line the stubbed keptLine returns for each child id.
var keptBy = map[string]string{}

// stubRemnantSeams is stubJinbeSeams' Remnant leg: the rig's graph of r.kids with no Remnant.
func stubRemnantSeams(t *testing.T, r *jinbeSeamRec) *remRec {
	t.Helper()
	rr := &remRec{jinbeSeamRec: r}
	r.rem = rr
	oKept := keptLine
	keptLine = func(b bd.Bead) (string, error) { return keptBy[b.ID], nil }
	t.Cleanup(func() { keptLine = oKept })
	return rr
}

// remnant is the container's Remnant, nil when none was filed.
func (rr *remRec) remnant() *bd.Bead {
	b, ok, err := bd.RemnantOf("ws-cp")
	if err != nil || !ok {
		return nil
	}
	return &b
}

// spawns is how many Remnants were created.
func (rr *remRec) spawns() int {
	n := 0
	for _, s := range rr.spawned() {
		if s.Kind == contract.KindRemnant {
			n++
		}
	}
	return n
}

// landing is the Landing the Remnant was filed discovered-from.
func (rr *remRec) landing() string {
	if b := rr.remnant(); b != nil && len(b.DiscoveredFrom) > 0 {
		return b.DiscoveredFrom[0]
	}
	return ""
}

// forced is the unstarted children closed obsolete: container landed, in order.
func (rr *remRec) forced() []string {
	var out []string
	for _, b := range rr.closedBeads() {
		if b.ID != "ws-cp" && strings.HasPrefix(b.CloseReason, "obsolete: container landed") {
			out = append(out, b.ID)
		}
	}
	return out
}

// forceClosed is the containers closed, as "<id> <reason>".
func (rr *remRec) forceClosed() []string {
	var out []string
	for _, b := range rr.closedBeads() {
		if b.ID == "ws-cp" {
			out = append(out, b.ID+" "+b.CloseReason)
		}
	}
	return out
}

// blocks is the Remnant's blocks edges, as "<blocked> <- <blocker>".
func (rr *remRec) blocks() []string {
	b := rr.remnant()
	if b == nil {
		return nil
	}
	var out []string
	for _, id := range rr.rg.Bead(b.ID).BlockedBy {
		out = append(out, b.ID+" <- "+id)
	}
	return out
}

func kid(id string, kind contract.Kind, status string) bd.Bead {
	return bd.Bead{ID: id, Kind: kind, Status: status, Title: id + " title"}
}

func TestFileRemnant(t *testing.T) {
	landing := openLanding("oldtip")
	for _, c := range []struct {
		name     string
		rec      jinbeSeamRec
		wantRem  bool
		contains []string
		absent   []string
		forced   []string
		blocks   []string
		landing  string
		keep     map[string]string
	}{
		{name: "on-time land files nothing", rec: jinbeSeamRec{head: "oldtip", landedTip: "oldtip", landings: []bd.Bead{landing},
			kids: []bd.Bead{kid("ws-w", contract.KindMRWatch, "open"), kid("ws-ap", contract.KindApproval, "closed")}}},
		{name: "Tip..head only", rec: jinbeSeamRec{head: "newhead", landedTip: "oldtip"}, wantRem: true,
			contains: []string{"Remnant of ws-cp, which a Forge merge landed at landsha.", "Landed-tip: oldtip", "Stranded: oldtip..newhead"}, absent: []string{"Child:"}},
		{name: "rewritten branch", rec: jinbeSeamRec{head: "newhead", landedTip: "oldtip", rewritten: true}, wantRem: true,
			contains: []string{"git range-diff oldtip...newhead"}, absent: []string{"Stranded: oldtip.."}},
		{name: "unstarted children only", rec: jinbeSeamRec{head: "oldtip", landedTip: "oldtip", landings: []bd.Bead{landing},
			kids: []bd.Bead{kid("ws-b1", contract.KindBuild, "open"), kid("ws-b2", contract.KindBuild, "deferred"), kid("ws-ld", contract.KindLanding, "open")}},
			wantRem: true, contains: []string{"Child: ws-b1 build ws-b1 title — obsolete: container landed; carried by ws-rem", "Child: ws-b2 build"},
			absent: []string{"Stranded:", "ws-ld"}, forced: []string{"ws-b1", "ws-b2"}, landing: "ws-land"},
		{name: "unstarted child with a kept effort branch lists its Kept: line before its Child: line", rec: jinbeSeamRec{head: "oldtip", landedTip: "oldtip",
			kids: []bd.Bead{kid("ws-b1", contract.KindBuild, "open")}}, keep: map[string]string{"ws-b1": "Kept: effort/ws-b1 c1..h1"},
			wantRem: true, contains: []string{"Kept: effort/ws-b1 c1..h1\nChild: ws-b1 build"}, forced: []string{"ws-b1"}},
		{name: "running child holds the Remnant", rec: jinbeSeamRec{head: "oldtip", landedTip: "oldtip",
			kids: []bd.Bead{kid("ws-b1", contract.KindBuild, "in_progress"), {ID: "ws-b2", Kind: contract.KindCritique, Status: "open", Assignee: "me"}}},
			wantRem: true, absent: []string{"Child:"}, blocks: []string{"ws-rem <- ws-b1", "ws-rem <- ws-b2"}},
		{name: "paused unassigned child holds the Remnant", rec: jinbeSeamRec{head: "oldtip", landedTip: "oldtip",
			kids: []bd.Bead{{ID: "ws-b1", Kind: contract.KindBuild, Status: "open", Labels: []string{"paused:integrate-conflict"}}}},
			wantRem: true, absent: []string{"Child:"}, blocks: []string{"ws-rem <- ws-b1"}},
		{name: "open pivot holds the Remnant", rec: jinbeSeamRec{head: "newhead", landedTip: "oldtip", pivots: []bd.Bead{kid("ws-pv", contract.KindPivot, "open")}},
			wantRem: true, blocks: []string{"ws-rem <- ws-pv"}},
		{name: "open pivot alone is stranded work", rec: jinbeSeamRec{head: "oldtip", landedTip: "oldtip", pivots: []bd.Bead{kid("ws-pv", contract.KindPivot, "open")}},
			wantRem: true, blocks: []string{"ws-rem <- ws-pv"}, absent: []string{"Stranded:", "Child:"}},
		{name: "before-land Errand is recorded, a Hold Errand is not", rec: jinbeSeamRec{head: "newhead", landedTip: "oldtip",
			blockers: []bd.Bead{kid("ws-er", contract.KindErrand, "open"), {ID: "ws-hold", Kind: contract.KindErrand, Status: "open", Description: "Closed MR: !7"}}},
			wantRem: true, contains: []string{"Errand: ws-er ws-er title"}, absent: []string{"ws-hold"}},
		{name: "before-land Errand alone is stranded work", rec: jinbeSeamRec{head: "oldtip", landedTip: "oldtip",
			blockers: []bd.Bead{kid("ws-er", contract.KindErrand, "open"), {ID: "ws-hold", Kind: contract.KindErrand, Status: "open", Description: "Closed MR: !7"}}},
			wantRem: true, contains: []string{"Errand: ws-er ws-er title"}, absent: []string{"ws-hold", "Stranded:", "Child:"}},
		{name: "a Hold Errand alone files nothing", rec: jinbeSeamRec{head: "oldtip", landedTip: "oldtip",
			blockers: []bd.Bead{{ID: "ws-hold", Kind: contract.KindErrand, Status: "open", Description: "Closed MR: !7"}}}},
		{name: "no Tip: records the range unknown", rec: jinbeSeamRec{head: "newhead", kids: []bd.Bead{kid("ws-b1", contract.KindBuild, "open")}},
			wantRem: true, forced: []string{"ws-b1"}, contains: []string{"Landed-tip: unknown", "Stranded: unknown"}},
		{name: "no Tip: and nothing else files nothing", rec: jinbeSeamRec{head: "newhead"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := c.rec
			r.trailerLanded = true
			r.claimCheckpoint = true
			stubJinbeSeams(t, &r)
			rr := r.rem
			keptBy = c.keep
			t.Cleanup(func() { keptBy = map[string]string{} })
			if err := reconcileCheckpoint(openCheckpoint()); err != nil {
				t.Fatalf("reconcileCheckpoint: %v", err)
			}
			if len(r.signals()) != 0 {
				t.Errorf("signals = %v, want no stale-pin Signal", r.signals())
			}
			if c.wantRem != (rr.remnant() != nil) {
				t.Fatalf("remnant filed = %v, want %v", rr.remnant() != nil, c.wantRem)
			}
			if c.wantRem {
				if rr.remnant().Title != "Remnant of Ship the thing" || rr.landing() != c.landing {
					t.Errorf("title %q landing %q, want the landed title and Landing %q", rr.remnant().Title, rr.landing(), c.landing)
				}
			}
			if len(rr.forceClosed()) != 1 || rr.forceClosed()[0] != "ws-cp landed: landsha" {
				t.Errorf("forceClosed %v closed %v, want the container force-closed landed", rr.forceClosed(), r.closed())
			}
			body := ""
			if rem := rr.remnant(); rem != nil {
				body = rem.Description
			}
			for _, w := range c.contains {
				if rem := rr.remnant(); rem != nil {
					w = strings.ReplaceAll(w, "ws-rem", rem.ID)
				}
				if !strings.Contains(body, w) {
					t.Errorf("body %q lacks %q", body, w)
				}
			}
			for _, w := range c.absent {
				if strings.Contains(body, w) {
					t.Errorf("body %q has %q", body, w)
				}
			}
			if rem := rr.remnant(); rem != nil {
				c.blocks = slices.Clone(c.blocks)
				for i := range c.blocks {
					c.blocks[i] = strings.ReplaceAll(c.blocks[i], "ws-rem", rem.ID)
				}
			}
			if !slices.Equal(rr.forced(), c.forced) || !slices.Equal(rr.blocks(), c.blocks) {
				t.Errorf("forced %v blocks %v, want %v and %v", rr.forced(), rr.blocks(), c.forced, c.blocks)
			}
		})
	}
}

// A re-run (crash, retry) converges on the one Remnant with no duplicate lines.
func TestFileRemnantRerunConverges(t *testing.T) {
	r := &jinbeSeamRec{head: "newhead", landedTip: "oldtip", trailerLanded: true,
		kids: []bd.Bead{kid("ws-b1", contract.KindBuild, "open"), kid("ws-b2", contract.KindBuild, "in_progress")}}
	r.claimCheckpoint = true
	stubJinbeSeams(t, r)
	rr := r.rem
	for range 2 {
		if err := reconcileCheckpoint(openCheckpoint()); err != nil {
			t.Fatal(err)
		}
	}
	if rr.spawns() != 1 || strings.Count(rr.remnant().Description, "Child: ws-b1") != 1 || strings.Count(rr.remnant().Description, "Stranded:") != 1 {
		t.Errorf("spawns %d body %q, want one Remnant and no duplicate lines", rr.spawns(), rr.remnant().Description)
	}
}

// A nested Chart's Landing keeps the stale-pin Signal; a Checkpoint's does not.
func TestLandedCloseStalePinSignalIsChartOnly(t *testing.T) {
	for kind, want := range map[contract.Kind]int{contract.KindChart: 1, contract.KindCheckpoint: 0} {
		r := &jinbeSeamRec{head: "newhead", landedTip: "oldtip"}
		cp := bd.Bead{ID: "ws-cp", Kind: kind, Title: "Ship", Status: "in_progress"}
		g := seedJinbe(t, r, openLanding("oldtip"), cp)
		lg := legs{head: func(string) (string, error) { return "newhead", nil }}
		if kind == contract.KindChart {
			lg.repo = "/ws/kid"
		}
		if err := landedClose(g.Bead("ws-land"), cp, "checkpoint/ws-cp", "landsha", git.LandStrategyGitlab, lg); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if sigs, err := g.Edges("ws-land", bd.Up, "discovered-from"); err != nil || len(sigs) != want {
			t.Errorf("%s: signals = %v err %v, want %d", kind, sigs, err, want)
		}
	}
}

// A nested Checkpoint (Out of Scope: nested respins) keeps today's strand handling: the
// stale-pin Signal and a plain close, with no Remnant filed.
func TestNestedCheckpointLandFilesStalePinNotRemnant(t *testing.T) {
	r := &jinbeSeamRec{head: "newhead", landedTip: "oldtip"}
	cp := bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Title: "Ship", Status: "in_progress"}
	g := seedJinbe(t, r, openLanding("oldtip"), cp)
	lg := legs{repo: "/ws/kid", head: func(string) (string, error) { return "newhead", nil }}
	if err := landedClose(g.Bead("ws-land"), cp, "checkpoint/ws-cp", "landsha", git.LandStrategyGitlab, lg); err != nil {
		t.Fatal(err)
	}
	if sigs, err := g.Edges("ws-land", bd.Up, "discovered-from"); err != nil || len(sigs) != 1 {
		t.Errorf("signals = %v err %v, want the stale-pin Signal", sigs, err)
	}
	if err := fileRemnant(cp, "checkpoint/ws-cp", "landsha", g.Bead("ws-land"), true, "ws-cp", lg); err != nil {
		t.Fatal(err)
	}
	if rem, ok, err := bd.RemnantOf("ws-cp"); err != nil || ok {
		t.Errorf("Remnant %v %v %v; want none for a nested container", rem.ID, ok, err)
	}
}

// A landed Checkpoint with nothing stranded still closes landed: <sha> over an open
// blocking Hold Errand (its guide session is live), its Landing first; the Errand stays open.
func TestCloseLandedForceClosesOverHoldErrand(t *testing.T) {
	for _, gated := range []bool{false, true} {
		name := "gitlab"
		if gated {
			name = "local"
		}
		t.Run(name, func(t *testing.T) {
			hold := bd.Bead{ID: "ws-hold", Kind: contract.KindErrand, Status: "open", Description: "Closed MR: !7"}
			r := &jinbeSeamRec{head: "oldtip", landedTip: "oldtip", trailerLanded: true, gated: gated,
				landings: []bd.Bead{openLanding("oldtip")}, blockers: []bd.Bead{hold}}
			stubJinbeSeams(t, r)
			rr := r.rem
			cp := openCheckpoint()
			cp.BlockedBy = []string{hold.ID}
			if err := reconcileCheckpoint(cp); err != nil {
				t.Fatal(err)
			}
			if rr.remnant() != nil {
				t.Errorf("Remnant filed %q, want none", rr.remnant().Description)
			}
			if want := []string{"ws-land", "ws-cp"}; !slices.Equal(r.closed(), want) {
				t.Errorf("closed %v, want the Landing then the Checkpoint %v", r.closed(), want)
			}
			if len(r.reasons()) != 2 || r.reasons()[0] != "landed: landsha" || r.reasons()[1] != "landed: landsha" {
				t.Errorf("reasons %v, want landed: landsha for both", r.reasons())
			}
			if slices.Contains(r.closed(), "ws-hold") {
				t.Errorf("closed %v, want the Hold Errand left open", r.closed())
			}
		})
	}
}

// An Errand blocked by an unstarted Build the early land sweeps is held on the Remnant: its
// after-build Errand: line and the Remnant's blocks edge land before the Build's force-close,
// a re-run adds neither twice, a Hold Errand is ignored, and an Errand that is also a
// before-land hold is recorded once, as before-land, and still gets the edge.
func TestFileRemnantHoldsAfterBuildErrand(t *testing.T) {
	setup := func(t *testing.T, before bool) (*jinbeSeamRec, *remRec) {
		r := &jinbeSeamRec{head: "oldtip", landedTip: "oldtip", trailerLanded: true,
			kids: []bd.Bead{kid("ws-b1", contract.KindBuild, "open")}}
		r.claimCheckpoint = true
		if before {
			r.blockers = []bd.Bead{kid("ws-er", contract.KindErrand, "open")}
		}
		stubJinbeSeams(t, r)
		er := kid("ws-er", contract.KindErrand, "open")
		er.BlockedBy = []string{"ws-b1"}
		hold := bd.Bead{ID: "ws-hold", Kind: contract.KindErrand, Status: "open", Description: "Closed MR: !7", BlockedBy: []string{"ws-b1"}}
		if before {
			r.rg.Mutate("ws-er", func(b *bd.Bead) { b.BlockedBy = append(b.BlockedBy, "ws-b1") })
			r.rg.Seed(hold)
		} else {
			r.rg.Seed(er, hold)
		}
		return r, r.rem
	}
	t.Run("after-build", func(t *testing.T) {
		r, rr := setup(t, false)
		for range 2 {
			if err := reconcileCheckpoint(openCheckpoint()); err != nil {
				t.Fatal(err)
			}
		}
		body := rr.remnant().Description
		if line := bd.FormatAfterBuildErrand("ws-er", "ws-er title"); strings.Count(body, line) != 1 {
			t.Errorf("body %q, want the after-build line once", body)
		}
		if strings.Contains(body, "ws-hold") {
			t.Errorf("body %q names the Hold Errand", body)
		}
		if !slices.Contains(r.rg.Bead("ws-er").BlockedBy, rr.remnant().ID) || slices.Contains(r.rg.Bead("ws-hold").BlockedBy, rr.remnant().ID) {
			t.Errorf("ws-er blocked by %v, ws-hold by %v; want the Remnant edge on ws-er only", r.rg.Bead("ws-er").BlockedBy, r.rg.Bead("ws-hold").BlockedBy)
		}
		if !slices.Equal(r.rg.Bead("ws-er").BlockedBy, []string{"ws-b1", rr.remnant().ID}) {
			t.Errorf("edges %v, want one Remnant edge", r.rg.Bead("ws-er").BlockedBy)
		}
		if r.rg.Bead("ws-er").Status != "open" {
			t.Errorf("Errand status %q, want open", r.rg.Bead("ws-er").Status)
		}
		// both writes precede the Build's force-close
		line := r.rg.CallIndex(func(c string) bool { return strings.Contains(c, "ws-er") && strings.Contains(c, rr.remnant().ID) })
		cl := r.rg.CallIndex(func(c string) bool { return strings.Contains(c, "Close") && strings.Contains(c, "ws-b1") })
		if line < 0 || cl < 0 || line > cl {
			t.Errorf("edge call at %d, force-close at %d; want the edge first (calls %v)", line, cl, r.rg.Calls())
		}
	})
	t.Run("also before-land", func(t *testing.T) {
		r, rr := setup(t, true)
		if err := reconcileCheckpoint(openCheckpoint()); err != nil {
			t.Fatal(err)
		}
		body := rr.remnant().Description
		if strings.Count(body, "Errand: ws-er") != 1 || strings.Contains(body, bd.AfterBuildMarker) {
			t.Errorf("body %q, want one before-land Errand: line", body)
		}
		if !slices.Contains(r.rg.Bead("ws-er").BlockedBy, rr.remnant().ID) {
			t.Errorf("ws-er blocked by %v, want the Remnant edge", r.rg.Bead("ws-er").BlockedBy)
		}
	})
}
