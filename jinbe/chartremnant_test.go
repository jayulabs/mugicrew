package jinbe

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
)

func landedChart() bd.Bead {
	return bd.Bead{ID: "ws-cp", Kind: contract.KindChart, Title: "Ship", Status: "in_progress"}
}

func chartKid(id string, kind contract.Kind, status string) bd.Bead {
	return bd.Bead{ID: id, Kind: kind, Status: status, Title: id + " title", Parent: "ws-cp"}
}

// chartLegs is a Workspace Chart's legs with the branch head at head.
func chartLegs(head string) legs {
	return legs{head: func(string) (string, error) { return head, nil }}
}

func landChart(g *bdtest.Fake, lg legs) error {
	return landedClose(g.Bead("ws-land"), g.Bead("ws-cp"), "chart/ws-cp", "landsha", git.LandStrategyGitlab, lg)
}

func chartRemnant(t *testing.T) (bd.Bead, bool) {
	t.Helper()
	rem, ok, err := bd.RemnantOf("ws-cp")
	if err != nil {
		t.Fatal(err)
	}
	return rem, ok
}

// A Workspace Chart's Landing seeing the merge at an earlier pin files one Remnant, a
// child of the Chart discovered-from the Landing, no stale-pin Signal, and closes landed:.
func TestChartLandingFilesRemnantInPlaceOfStalePinSignal(t *testing.T) {
	r := &jinbeSeamRec{head: "newhead", landedTip: "oldtip"}
	g := seedJinbe(t, r, openLanding("oldtip"), landedChart())
	if err := landChart(g, chartLegs("newhead")); err != nil {
		t.Fatal(err)
	}
	rem, ok := chartRemnant(t)
	if !ok || rem.Parent != "ws-cp" || !slices.Equal(rem.DiscoveredFrom, []string{"ws-land"}) || len(rem.Related) != 0 ||
		!strings.Contains(rem.Description, "Landed-tip: oldtip") || !strings.Contains(rem.Description, "Stranded: oldtip..newhead") {
		t.Errorf("Remnant %+v, want a child of the Chart discovered-from the Landing with the range", rem)
	}
	if sigs := ofKind(t, g, contract.KindSignal); len(sigs) != 0 {
		t.Errorf("Signals %v, want no stale-pin Signal", sigs)
	}
	if l := g.Bead("ws-land"); l.Open() || l.CloseReason != "landed: landsha" {
		t.Errorf("Landing %s %q, want closed landed: landsha", l.Status, l.CloseReason)
	}
}

// The Chart's Renumber Checkpoint exists before its Remnant: the Remnant is filed only
// once the mint has run, so a mint error leaves the Landing open with no Remnant, and the
// retry converges on one Renumber and one Remnant.
func TestChartLandingMintsRenumberBeforeRemnantAndRetryConverges(t *testing.T) {
	r := &renumberRec{}
	r.head, r.landedTip, r.clashes = "newhead", "oldtip", clash()
	chart := landedChart()
	chart.Labels = []string{"context:ctx"}
	g := seedJinbe(t, &r.jinbeSeamRec, openLanding("oldtip"), chart)
	r.branches = map[string]string{}
	oCut := cutBranch
	t.Cleanup(func() { cutBranch = oCut })
	cutBranch = func(name, base string) (bool, error) {
		r.branches[name] = base
		return true, r.crash("cut")
	}
	r.failAt = "cut"
	if err := landChart(g, chartLegs("newhead")); err == nil {
		t.Fatal("want the mint error returned")
	}
	if _, ok := chartRemnant(t); ok || !g.Bead("ws-land").Open() {
		t.Errorf("Remnant filed %v, Landing open %v; want no Remnant and the Landing open after a mint error", ok, g.Bead("ws-land").Open())
	}
	if err := landChart(g, chartLegs("newhead")); err != nil {
		t.Fatal(err)
	}
	if n := len(ofKind(t, g, contract.KindCheckpoint)); n != 1 {
		t.Errorf("%d Checkpoints, want the one Renumber Checkpoint", n)
	}
	if n := len(ofKind(t, g, contract.KindRemnant)); n != 1 || g.Bead("ws-land").Open() {
		t.Errorf("%d Remnants, Landing open %v; want one Remnant and the Landing closed", n, g.Bead("ws-land").Open())
	}
}

// A filer error leaves the Landing open; the retry converges on one Remnant.
func TestChartLandingFilerErrorLeavesLandingOpen(t *testing.T) {
	r := &jinbeSeamRec{head: "newhead", landedTip: "oldtip"}
	g := seedJinbe(t, r, openLanding("oldtip"), landedChart())
	g.FailOn("Create", "*", errors.New("crash at remnant"))
	if err := landChart(g, chartLegs("newhead")); err == nil || !g.Bead("ws-land").Open() {
		t.Fatalf("err %v, Landing open %v; want the error returned and the Landing open", err, g.Bead("ws-land").Open())
	}
	g.Heal("Create", "*")
	if err := landChart(g, chartLegs("newhead")); err != nil {
		t.Fatal(err)
	}
	if n := len(ofKind(t, g, contract.KindRemnant)); n != 1 || g.Bead("ws-land").Open() {
		t.Errorf("%d Remnants, Landing open %v; want one and closed", n, g.Bead("ws-land").Open())
	}
}

// An unstarted grilling is closed onto the Remnant; a running research holds it by a
// blocks edge; an open Approval, Forge Review and chart-conflict are swept as Child:
// lines; the Remnant itself is never swept, and a re-run changes nothing.
func TestChartRemnantSweepsChildrenAndHoldsOnRunning(t *testing.T) {
	r := &jinbeSeamRec{head: "oldtip", landedTip: "oldtip"}
	running := chartKid("ws-res", contract.KindResearch, "in_progress")
	g := seedJinbe(t, r, openLanding("oldtip"), landedChart(),
		chartKid("ws-gr", contract.KindGrilling, "open"), running,
		chartKid("ws-ap", contract.KindApproval, "open"), chartKid("ws-fr", contract.KindForgeReview, "open"),
		chartKid("ws-cc", contract.KindChartConflict, "open"))
	stubRemnantSeams(t, r)
	for range 2 {
		if err := landChart(g, chartLegs("oldtip")); err != nil {
			t.Fatal(err)
		}
	}
	rem, ok := chartRemnant(t)
	if !ok {
		t.Fatal("want a Remnant")
	}
	for _, id := range []string{"ws-gr", "ws-ap", "ws-fr", "ws-cc"} {
		b := g.Bead(id)
		if b.Open() || b.CloseReason != "obsolete: container landed; carried by "+rem.ID || !strings.Contains(rem.Description, "Child: "+id+" ") {
			t.Errorf("%s %s %q; Remnant body %q; want it closed onto the Remnant with a Child: line", id, b.Status, b.CloseReason, rem.Description)
		}
	}
	if !g.Bead("ws-res").Open() || !slices.Contains(g.Bead(rem.ID).BlockedBy, "ws-res") || strings.Contains(rem.Description, "Child: ws-res") {
		t.Errorf("research %s, Remnant blocked by %v; want it running and holding the Remnant", g.Bead("ws-res").Status, g.Bead(rem.ID).BlockedBy)
	}
	if !g.Bead(rem.ID).Open() || strings.Contains(rem.Description, "Child: "+rem.ID) {
		t.Errorf("Remnant %s, body %q; want it open and not swept", g.Bead(rem.ID).Status, rem.Description)
	}
}

// A Chart landed on time with only an open Errand or Latch blocking it gets no Remnant
// and no Signal.
func TestChartLandingBlockerAloneFilesNothing(t *testing.T) {
	for _, kind := range []contract.Kind{contract.KindErrand, contract.KindLatch} {
		t.Run(string(kind), func(t *testing.T) {
			r := &jinbeSeamRec{head: "oldtip", landedTip: "oldtip"}
			chart := landedChart()
			chart.BlockedBy = []string{"ws-blk"}
			g := seedJinbe(t, r, openLanding("oldtip"), chart, bd.Bead{ID: "ws-blk", Kind: kind, Status: "open", Title: "gate"})
			if err := landChart(g, chartLegs("oldtip")); err != nil {
				t.Fatal(err)
			}
			if _, ok := chartRemnant(t); ok || len(ofKind(t, g, contract.KindSignal)) != 0 || g.Bead("ws-land").Open() {
				t.Errorf("Remnant %v Signals %v, Landing open %v; want none, none and the Landing closed", ok, ofKind(t, g, contract.KindSignal), g.Bead("ws-land").Open())
			}
		})
	}
}

// A Chart whose Remnant is closed (dropped or offshoot) never earns a stale-pin Signal or
// a second Remnant from either the Landing's leg or the guard.
func TestChartWithClosedRemnantEarnsNoSignal(t *testing.T) {
	r := &jinbeSeamRec{head: "newhead", landedTip: "oldtip"}
	rem := bd.Bead{ID: "ws-rem", Kind: contract.KindRemnant, Status: "closed", CloseReason: "dropped", Parent: "ws-cp"}
	g := seedJinbe(t, r, openLanding("oldtip"), landedChart(), rem)
	if err := landChart(g, chartLegs("newhead")); err != nil {
		t.Fatal(err)
	}
	if err := flagStalePin(g.Bead("ws-land"), g.Bead("ws-cp"), "chart/ws-cp", "landsha", chartLegs("newhead")); err != nil {
		t.Fatal(err)
	}
	if n, s := len(ofKind(t, g, contract.KindRemnant)), len(ofKind(t, g, contract.KindSignal)); n != 1 || s != 0 {
		t.Errorf("Remnants %d Signals %d, want the closed Remnant only", n, s)
	}
}

// A nested Chart keeps the stale-pin Signal and files no Remnant.
func TestNestedChartLandingKeepsStalePinSignal(t *testing.T) {
	r := &jinbeSeamRec{head: "newhead", landedTip: "oldtip"}
	g := seedJinbe(t, r, openLanding("oldtip"), landedChart())
	lg := chartLegs("newhead")
	lg.repo = "/ws/kid"
	if err := landChart(g, lg); err != nil {
		t.Fatal(err)
	}
	if sigs, err := g.Edges("ws-land", bd.Up, "discovered-from"); err != nil || len(sigs) != 1 || sigs[0].Kind != contract.KindSignal {
		t.Errorf("up-edges %v err %v, want the stale-pin Signal", sigs, err)
	}
	if _, ok := chartRemnant(t); ok {
		t.Error("a nested Chart gets no Remnant")
	}
}
