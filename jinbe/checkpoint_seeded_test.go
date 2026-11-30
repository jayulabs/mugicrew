package jinbe

import (
	"slices"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/nami"
)

func approvalAt(pin string) bd.Bead {
	return bd.Bead{ID: "ws-ap", Kind: contract.KindApproval, Status: "closed", CloseReason: bd.ApprovedReason, Parent: "ws-cp", Description: "Clean pass.\nCommit: " + pin}
}

// An Approval at head spawns one Landing under the Checkpoint's claim, caused-by the Approval
// and carrying its pin; a re-run spawns no second one.
func TestApprovedAtHeadSpawnsOneLandingOnTheGraph(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d"}
	g := seedJinbe(t, r, openCheckpoint(), approvalAt("cafef00d"))
	for range 2 {
		if err := reconcileCheckpoint(g.Bead("ws-cp")); err != nil {
			t.Fatal(err)
		}
	}
	ls := childrenOf(t, contract.KindLanding)
	if len(ls) != 1 || ls[0].Title != "Ship the thing" || ls[0].Description != git.CommitPin("cafef00d") || !ls[0].Open() {
		t.Fatalf("Landings %+v, want one open carrying the pin", ls)
	}
	if edges, _ := g.Edges(ls[0].ID, bd.Down, "caused-by"); len(edges) != 1 || edges[0].ID != "ws-ap" {
		t.Errorf("caused-by %v, want the Approval", edges)
	}
	if cp := g.Bead("ws-cp"); !cp.Open() {
		t.Errorf("Checkpoint %s, want it left open", cp.Status)
	}
}

// A spawn on an unclaimed Checkpoint is refused by the fake: the Landing's create names the
// Checkpoint's claim, which nobody holds.
func TestLandingSpawnOnAnUnclaimedCheckpointIsRefused(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d"}
	rec := &refusals{TB: t}
	g := bdtest.New(rec, openCheckpoint(), approvalAt("cafef00d"))
	stubJinbeGitSeams(t, r)
	if err := reconcileCheckpoint(g.Bead("ws-cp")); err == nil {
		t.Error("want the refusal returned")
	}
	if ls := childrenOf(t, contract.KindLanding); len(ls) != 0 || len(rec.errs) != 1 {
		t.Errorf("Landings %v refusals %q, want none born and one refusal", ls, rec.errs)
	}
}

// The drain and review gates read only the effort set the test hands the seam: a live effort
// ref on a closed Build holds the Review back, and the same Build with no ref lets it spawn.
func TestDrainAndReviewGatesReadOnlyTheEffortSetTheSeamHands(t *testing.T) {
	for held, wantReviews := range map[bool]int{true: 0, false: 1} {
		r := &jinbeSeamRec{head: "tip1"}
		g := seedJinbe(t, r, openCheckpoint(), bd.Bead{ID: "b1", Kind: contract.KindBuild, Status: "closed", Parent: "ws-cp"})
		stubVerify(t, git.RenumberVerdict{}, nil)
		set := git.NewEffortSet()
		if held {
			set.Branches["b1"] = true
		}
		effortRefs = func() (*git.EffortSet, error) { return set, nil }
		if err := reconcileCheckpoint(g.Bead("ws-cp")); err != nil {
			t.Fatal(err)
		}
		if got := childrenOf(t, contract.KindReview); len(got) != wantReviews {
			t.Errorf("effort held=%v: Reviews %v, want %d", held, got, wantReviews)
		}
	}
}

// A rebase conflict found before review files one Conflict under the Checkpoint's claim.
func TestPreReviewConflictIsBornUnderTheCheckpointsClaim(t *testing.T) {
	r := &jinbeSeamRec{head: "tip1", probeErr: &git.RebaseConflict{}}
	g := seedJinbe(t, r, openCheckpoint(), bd.Bead{ID: "b1", Kind: contract.KindBuild, Status: "closed", Parent: "ws-cp"})
	for range 2 {
		if err := reconcileCheckpoint(g.Bead("ws-cp")); err != nil {
			t.Fatal(err)
		}
	}
	cs := childrenOf(t, contract.KindConflict)
	if len(cs) != 1 || cs[0].Title != "Checkpoint ws-cp conflicts with main" || !cs[0].Open() {
		t.Fatalf("Conflicts %+v, want one open", cs)
	}
	if len(cs[0].DiscoveredFrom) != 0 || len(childrenOf(t, contract.KindReview)) != 0 {
		t.Errorf("Conflict %+v, want no discovered-from and no Review", cs[0])
	}
}

// fileRemnant files the Remnant unparented, kind:remnant, related to the container and
// discovered-from the Landing, with no priority; a second pass files none.
func TestFileRemnantBirthsTheRemnantOnTheGraph(t *testing.T) {
	r := &jinbeSeamRec{landedTip: "oldtip"}
	g := seedJinbe(t, r, openCheckpoint(), openLanding("oldtip"))
	lg := legs{head: func(string) (string, error) { return "newhead", nil }}
	land := g.Bead("ws-land")
	for range 2 {
		if err := fileRemnant(g.Bead("ws-cp"), "checkpoint/ws-cp", "landsha", land, true, "ws-cp", lg); err != nil {
			t.Fatal(err)
		}
	}
	rem, ok, err := bd.RemnantOf("ws-cp")
	if err != nil || !ok {
		t.Fatalf("Remnant %v %v %v, want one", rem.ID, ok, err)
	}
	if rem.Kind != contract.KindRemnant || rem.Parent != "" || rem.Title != "Remnant of Ship the thing" || !slices.Equal(rem.Related, []string{"ws-cp"}) || !slices.Equal(rem.DiscoveredFrom, []string{"ws-land"}) {
		t.Errorf("Remnant %+v, want unparented kind:remnant related to the container, discovered-from the Landing, kind prefix stripped", rem)
	}
	if rel, _ := g.Edges("ws-cp", bd.Up, "related"); len(rel) != 1 {
		t.Errorf("related Remnants %v, want one", rel)
	}
}

// A landed container and its open Landing both reach the stale-pin guard, under the land lock:
// they file one offshoot Signal between them.
func TestLandedContainerAndItsLandingFileOneStalePinSignal(t *testing.T) {
	r := &jinbeSeamRec{head: "newhead", landedTip: "oldtip"}
	g := seedJinbe(t, r, openCheckpoint(), openLanding("oldtip"))
	lg := legs{head: func(string) (string, error) { return "newhead", nil }}
	l, cp := g.Bead("ws-land"), g.Bead("ws-cp")
	if err := flagStalePin(l, cp, "checkpoint/ws-cp", "landsha", lg); err != nil {
		t.Fatal(err)
	}
	if err := flagStalePin(l, cp, "checkpoint/ws-cp", "landsha", lg); err != nil {
		t.Fatal(err)
	}
	sigs, err := g.Edges("ws-land", bd.Up, "discovered-from")
	if err != nil || len(sigs) != 1 || sigs[0].Title != nami.StalePinTitle(cp) {
		t.Errorf("Signals %v err %v, want one stale-pin Signal", sigs, err)
	}
}
