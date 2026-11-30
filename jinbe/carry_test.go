package jinbe

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
)

// stubVerify swaps the renumber-only verifier and its rules, recording each call's pins.
func stubVerify(t *testing.T, v git.RenumberVerdict, err error) *[][3]string {
	t.Helper()
	oV, oR := verifyRenumber, sequenceRules
	t.Cleanup(func() { verifyRenumber, sequenceRules = oV, oR })
	var calls [][3]string
	sequenceRules = func(git.Repo) ([]git.Rule, error) { return []git.Rule{git.ADRRule}, nil }
	verifyRenumber = func(_ git.Repo, _ []git.Rule, oldPin, newHead, mainline string) (git.RenumberVerdict, error) {
		calls = append(calls, [3]string{oldPin, newHead, mainline})
		return v, err
	}
	return &calls
}

func approvedOld() bd.Bead {
	return bd.Bead{ID: "ws-old", Kind: contract.KindApproval, Title: "Ship the thing", Status: "closed", CloseReason: bd.ApprovedReason, Description: "Clean.\nCommit: oldpin"}
}

// carryGraph seeds the Checkpoint (claimed) with a closed Build and kids, all its children, and
// stubs jinbe's git, forge and session half.
func carryGraph(t *testing.T, kids ...bd.Bead) (*jinbeSeamRec, *bdtest.Fake) {
	t.Helper()
	r := &jinbeSeamRec{head: "tip1"}
	seed := []bd.Bead{{ID: "b1", Kind: contract.KindBuild, Status: "closed", Parent: "ws-cp"}}
	for _, k := range kids {
		k.Parent = "ws-cp"
		seed = append(seed, k)
	}
	return r, seedJinbe(t, r, openCheckpoint(), seed...)
}

// childrenOf is the kind's children of ws-cp on the seeded graph, newest last.
func childrenOf(t *testing.T, kind contract.Kind) []bd.Bead {
	t.Helper()
	kids, err := bd.ChildrenOfKind("ws-cp", kind)
	if err != nil {
		t.Fatal(err)
	}
	return kids
}

var accepted = git.RenumberVerdict{Accept: true, Renames: []git.Renamed{{Path: "docs/adr/0395-x.md", OldPath: "docs/adr/0394-x.md", Old: "0394", New: "0395"}}}

// A renumber-only head carries the newest approved Approval: Go writes a carried Approval
// closed approved at birth, caused-by the one it carries, instead of the Review, and the
// next tick's at-head gate spawns the Landing.
func TestRenumberOnlyHeadCarriesApproval(t *testing.T) {
	r, g := carryGraph(t, approvedOld())
	calls := stubVerify(t, accepted, nil)
	if err := reconcileCheckpoint(g.Bead("ws-cp")); err != nil {
		t.Fatal(err)
	}
	if got := childrenOf(t, contract.KindReview); len(got) != 0 {
		t.Fatalf("want no Review, got %v", got)
	}
	var carried bd.Bead
	for _, a := range childrenOf(t, contract.KindApproval) {
		if a.ID != "ws-old" {
			carried = a
		}
	}
	if carried.ID == "" {
		t.Fatal("want one carried Approval")
	}
	want := bd.CarriedApprovalBody("Ship the thing", "tip1", "", "oldpin", []bd.Rename{{Path: "docs/adr/0395-x.md", Old: "0394", New: "0395"}})
	if carried.Title != "Ship the thing" || carried.Description != want || carried.Open() || carried.CloseReason != bd.ApprovedReason {
		t.Errorf("carried Approval %q %s %q body %q, want closed approved at birth with the carried body", carried.Title, carried.Status, carried.CloseReason, carried.Description)
	}
	if edges, _ := g.Edges(carried.ID, bd.Down, "caused-by"); len(edges) != 1 || edges[0].ID != "ws-old" {
		t.Errorf("caused-by edges %v, want the carried Approval", edges)
	}
	if len(*calls) != 1 || (*calls)[0] != [3]string{"oldpin", "tip1", "basesha"} {
		t.Errorf("verifier calls %v", *calls)
	}
	// next tick: the carried Approval is at head, closed approved, so the Landing follows
	if err := reconcileCheckpoint(g.Bead("ws-cp")); err != nil {
		t.Fatal(err)
	}
	ls := childrenOf(t, contract.KindLanding)
	if len(ls) != 1 || ls[0].Title != "Ship the thing" || ls[0].Description != git.CommitPin("tip1") {
		t.Fatalf("Landings %+v, want one carrying the pin", ls)
	}
	if edges, _ := g.Edges(ls[0].ID, bd.Down, "caused-by"); len(edges) != 1 || edges[0].ID != carried.ID {
		t.Errorf("Landing caused-by %v, want the carried Approval", edges)
	}
	_ = r
}

func TestRenumberRejectSpawnsReviewWithNote(t *testing.T) {
	_, g := carryGraph(t, approvedOld())
	stubVerify(t, git.RenumberVerdict{Point: git.PointCompare, File: "bd/bd.go"}, nil)
	if err := reconcileCheckpoint(g.Bead("ws-cp")); err != nil {
		t.Fatal(err)
	}
	rs := childrenOf(t, contract.KindReview)
	if len(rs) != 1 || !strings.HasSuffix(rs[0].Description, "\nnot carried: compare (bd/bd.go)") {
		t.Fatalf("want one Review carrying the note, got %+v", rs)
	}
	if as := childrenOf(t, contract.KindApproval); len(as) != 1 {
		t.Errorf("a reject carries nothing, Approvals %v", as)
	}
}

func TestNoApprovedApprovalSpawnsPlainReview(t *testing.T) {
	obsolete := approvedOld()
	obsolete.CloseReason = bd.ApprovalObsoletedReason
	for name, kids := range map[string][]bd.Bead{"none": nil, "only obsoleted": {obsolete}} {
		t.Run(name, func(t *testing.T) {
			_, g := carryGraph(t, kids...)
			calls := stubVerify(t, accepted, nil)
			if err := reconcileCheckpoint(g.Bead("ws-cp")); err != nil {
				t.Fatal(err)
			}
			rs := childrenOf(t, contract.KindReview)
			if len(rs) != 1 || strings.Contains(rs[0].Description, "not carried") || rs[0].Description != reviewSuccessor("ws-cp").Description {
				t.Errorf("want today's bare Review, got %+v", rs)
			}
			if len(*calls) != 0 {
				t.Errorf("no approved Approval, nothing to verify against: %v", *calls)
			}
		})
	}
}

func TestRenumberGitErrorSpawnsNothing(t *testing.T) {
	_, g := carryGraph(t, approvedOld())
	stubVerify(t, git.RenumberVerdict{}, errors.New("merge-tree boom"))
	if err := reconcileCheckpoint(g.Bead("ws-cp")); err == nil {
		t.Fatal("a git error must surface so the next tick retries")
	}
	if as, rs := childrenOf(t, contract.KindApproval), childrenOf(t, contract.KindReview); len(as) != 1 || len(rs) != 0 {
		t.Errorf("nothing spawned on a git error, got Approvals %v Reviews %v", as, rs)
	}
}

// A crash between the carried Approval's spawn and its close leaves it open at head; the
// re-run closes it and writes no second one.
func TestCarriedApprovalCrashHeals(t *testing.T) {
	open := bd.Bead{ID: "ws-car", Kind: contract.KindApproval, Status: "open", Description: bd.CarriedApprovalBody("Ship the thing", "tip1", "", "oldpin", nil)}
	_, g := carryGraph(t, approvedOld(), open)
	calls := stubVerify(t, accepted, nil)
	if err := reconcileCheckpoint(g.Bead("ws-cp")); err != nil {
		t.Fatal(err)
	}
	if as := childrenOf(t, contract.KindApproval); len(as) != 2 || len(*calls) != 0 {
		t.Errorf("no second carried Approval, got %v (verifier %v)", as, *calls)
	}
	if c := g.Bead("ws-car"); c.Open() || c.CloseReason != bd.ApprovedReason {
		t.Errorf("carried Approval %s %q, want closed approved", c.Status, c.CloseReason)
	}
}

// Every spawn under the Checkpoint's handler names its claim: on an unclaimed Checkpoint the
// fake refuses the carried Approval's and the Review's create.
func TestCheckpointSpawnsOnAnUnclaimedCheckpointAreRefused(t *testing.T) {
	r := &jinbeSeamRec{head: "tip1"}
	rec := &refusals{TB: t}
	g := bdtest.New(rec, openCheckpoint(), bd.Bead{ID: "b1", Kind: contract.KindBuild, Status: "closed", Parent: "ws-cp"}, approvedOldUnder())
	stubJinbeGitSeams(t, r)
	for name, v := range map[string]git.RenumberVerdict{"carry": accepted, "review": {Point: git.PointCompare, File: "x"}} {
		stubVerify(t, v, nil)
		if err := reconcileCheckpoint(g.Bead("ws-cp")); err == nil {
			t.Errorf("%s: a spawn on an unclaimed Checkpoint must be refused", name)
		}
	}
	if as, rs := childrenOf(t, contract.KindApproval), childrenOf(t, contract.KindReview); len(as) != 1 || len(rs) != 0 {
		t.Errorf("Approvals %v Reviews %v, want nothing born", as, rs)
	}
	if len(rec.errs) != 2 {
		t.Errorf("fake refusals %q, want one per refused spawn", rec.errs)
	}
}

// refusals records the fake's ADR 0070 violations instead of failing the test, so a test can
// drive a refused write and assert it.
type refusals struct {
	testing.TB
	errs []string
}

func (r *refusals) Errorf(format string, args ...any) {
	r.errs = append(r.errs, fmt.Sprintf(format, args...))
}

func approvedOldUnder() bd.Bead {
	a := approvedOld()
	a.Parent = "ws-cp"
	return a
}
