package jinbe

import (
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/cfglayer"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/forge"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/looplock"
	"jayulabs.org/mugicrew/nami"
)

// The foreign-land hold Errand needs no claim on the Landing: it is filed under the land lock.
func TestLandingForeignLandHoldFilesWithoutTheLandingsClaim(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", foreign: &git.ForeignLanding{Trailer: "Checkpoint: ws-cp", Ours: "a", Theirs: "b", Sha: "f00d"}}
	rec := &refusals{TB: t}
	g := bdtest.New(rec, openLanding("cafef00d"), openCheckpoint())
	stubJinbeGitSeams(t, r)
	if err := reconcileLanding(g.Bead("ws-land")); err == nil {
		t.Error("want the refusal returned")
	}
	if holds, _ := bd.OpenBlockers("ws-cp"); len(holds) != 1 || len(rec.errs) != 0 {
		t.Errorf("holds %v refusals %q, want one hold and no refusal", holds, rec.errs)
	}
}

// A failed gate build files its Critique under the Landing's claim, discovered-from the
// Landing, and closes the Landing obsolete; the same Critique open dedupes.
func TestGateCritiqueIsBornUnderTheLandingsClaim(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d"}
	g := seedJinbe(t, r, openLanding("cafef00d"), openCheckpoint())
	fail := &looplock.BuilderError{Drv: "/nix/store/x.drv", Log: "boom"}
	err := gateOutcome(g.Bead("ws-land"), g.Bead("ws-cp"), gateFollowUpFor(g.Bead("ws-cp")), fail, "basesha", "cafef00d", cfglayer.GateSpec{Kind: cfglayer.GateNix, Value: "check"}, legs{}, 5, func(string, ...any) {})
	if err != nil {
		t.Fatal(err)
	}
	cs := childrenOf(t, contract.KindCritique)
	if len(cs) != 1 || !cs[0].Open() || len(cs[0].DiscoveredFrom) != 1 || cs[0].DiscoveredFrom[0] != "ws-land" || !strings.Contains(cs[0].Description, "Base: basesha") {
		t.Fatalf("Critiques %+v, want one open, discovered-from the Landing, pinned to the base", cs)
	}
	if l := g.Bead("ws-land"); l.Open() || l.CloseReason != "obsolete: build failed" {
		t.Errorf("Landing %s %q, want closed obsolete: build failed", l.Status, l.CloseReason)
	}
}

// A landed nested Chart's Landing and the Chart's own stale-pin guard file one offshoot
// Signal between them, whichever side reaches it first.
func TestLandingAndLandedContainerFileOneStalePinSignal(t *testing.T) {
	r := &jinbeSeamRec{head: "newhead", landedTip: "oldtip"}
	chart := bd.Bead{ID: "ws-cp", Kind: contract.KindChart, Title: "Ship", Status: "in_progress"}
	g := seedJinbe(t, r, openLanding("oldtip"), chart)
	lg := legs{repo: "/ws/kid", head: func(string) (string, error) { return "newhead", nil }}
	if err := landedClose(g.Bead("ws-land"), g.Bead("ws-cp"), "chart/ws-cp", "landsha", git.LandStrategyGitlab, lg); err != nil {
		t.Fatal(err)
	}
	if err := flagStalePin(g.Bead("ws-land"), g.Bead("ws-cp"), "chart/ws-cp", "landsha", lg); err != nil {
		t.Fatal(err)
	}
	sigs, err := g.Edges("ws-land", bd.Up, "discovered-from")
	if err != nil || len(sigs) != 1 || sigs[0].Title != nami.StalePinTitle(g.Bead("ws-cp")) {
		t.Errorf("Signals %v err %v, want one stale-pin Signal", sigs, err)
	}
}

// seedLandingRig seeds a bdtest graph with the Landing Claimed, plus rest (its container, an
// MR Watch), and stubs the git, forge and session half of the rig. Every write reaches the
// graph and is recorded on r as well.
func seedLandingRig(t *testing.T, r *jinbeSeamRec, l bd.Bead, rest ...bd.Bead) *bdtest.Fake {
	t.Helper()
	beads := []bd.Bead{bdtest.Claimed(l)}
	for _, b := range rest {
		beads = append(beads, b)
	}
	g := bdtest.New(t, beads...)
	stubJinbeSeamsOver(t, r, g)
	return g
}

// holdsOn is the open Errands blocking the container, read through the graph.
func holdsOn(t *testing.T, id string) []bd.Bead {
	t.Helper()
	holds, err := bd.OpenBlockers(id)
	if err != nil {
		t.Fatal(err)
	}
	return holds
}

// A Landing the pass closed keeps its body: the Rate limited: cleanup after the close writes
// nothing (ADR 0430, mugicrew-jinbe-s-multi-writer-bodies-take-the-land-lock…, §2).
func TestClosedLandingKeepsItsBodyUnrewritten(t *testing.T) {
	l := openLanding("cafef00d")
	l.Description += "\nRate limited: logged\n"
	g := seedJinbe(t, &jinbeSeamRec{head: "cafef00d"}, l, openCheckpoint())
	if err := bd.Close("ws-land", "obsolete: x"); err != nil {
		t.Fatal(err)
	}
	before := g.Bead("ws-land").Description
	writeUnclosedSharedMarker(g.Bead("ws-land"), func(body string) string { return bd.RemoveBodyLine(body, rateLimitedPrefix) })
	if got := g.Bead("ws-land").Description; got != before {
		t.Errorf("closed Landing body %q, want it unrewritten %q", got, before)
	}
}

// A line another writer put on the Landing's body mid-pass survives the pass's next body write.
func TestLandingBodyWriteKeepsALineMutatedOntoItMidPass(t *testing.T) {
	l := openLanding("cafef00d")
	l.Description += "\nMR: !7\nChecked: forgesha\n"
	r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7}, mr: &forge.MR{IID: 7, State: "opened", DetailedMergeStatus: "need_rebase"}}
	g := seedLandingRig(t, r, l, openCheckpoint())
	stale := g.Bead("ws-land")
	g.Mutate("ws-land", func(b *bd.Bead) { b.Description += "Awarded: 3\n" })
	if err := reconcileLanding(stale); err != nil {
		t.Fatal(err)
	}
	if got := g.Bead("ws-land").Description; !strings.Contains(got, "\nAwarded: 3\n") || !strings.Contains(got, "\nMR status: need_rebase\n") {
		t.Errorf("Landing body %q, want the mutated line kept beside MR status:", got)
	}
}

// A Conflict the Landing raises is serialized by the Landing's claim: with only the Landing
// Claimed (the Checkpoint is not), the filing still lands, born discovered-from the Landing.
func TestLandingRaisedConflictRunsUnderTheLandingsClaim(t *testing.T) {
	for name, clashes := range map[string][]string{"rebase": nil, "number clash": {"c"}} {
		t.Run(name, func(t *testing.T) {
			g := seedLandingRig(t, &jinbeSeamRec{head: "cafef00d"}, openLanding("cafef00d"), openCheckpoint())
			head := func(string) (string, error) { return "tip", nil }
			if err := fileConflict(g.Bead("ws-cp"), "base", clashes, head, "ws-land"); err != nil {
				t.Fatal(err)
			}
			confs, err := g.Edges("ws-land", bd.Up, "discovered-from")
			if err != nil || len(confs) != 1 {
				t.Fatalf("Conflicts %v err %v, want one discovered-from the Landing", confs, err)
			}
		})
	}
}
