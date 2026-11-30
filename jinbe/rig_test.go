package jinbe

import (
	"fmt"
	"slices"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
)

// The rig seeds a bdtest graph from its input fields (r.landings, r.kids, r.blockers, ...) and
// the tests read the graph back: its beads, close reasons and edges are the end state.

// seedRigGraph installs a bdtest graph holding the Checkpoint ws-cp, claimed, and the rig's
// children, blockers, pivots and closed Approvals, and wraps it so the writes land on r.
func seedRigGraph(t *testing.T, r *jinbeSeamRec) *bdtest.Fake {
	t.Helper()
	return seedRigOver(t, r, bdtest.New(t))
}

// seedRigOver is seedRigGraph over a graph the test already seeded: the rig's inputs fill in
// only the beads that graph lacks, so what the test seeded wins.
func seedRigOver(t *testing.T, r *jinbeSeamRec, g *bdtest.Fake) *bdtest.Fake {
	t.Helper()
	r.rg = g
	r.resync(false)
	return g
}

// resync seeds the graph from the rig's input fields, the beads it lacks only unless force.
// Call it with force after a test edits one mid-run.
func (r *jinbeSeamRec) resync(force bool) {
	cp := openCheckpoint()
	var seeded []bd.Bead
	add := func(parent string, bs ...bd.Bead) {
		for _, b := range bs {
			if b.Parent == "" {
				b.Parent = parent
			}
			seeded = append(seeded, b)
		}
	}
	add("ws-cp", r.landings...)
	add("ws-cp", r.kids...)
	add("ws-cp", r.threadKids...)
	for _, b := range append(slices.Clone(r.blockers), r.pivots...) {
		cp.BlockedBy = append(cp.BlockedBy, b.ID)
		seeded = append(seeded, b)
	}
	bodies := r.approvalBodies
	if bodies == nil && r.approvalBody != "" {
		bodies = []string{r.approvalBody}
	}
	for i, body := range bodies {
		add("ws-cp", bd.Bead{ID: fmt.Sprintf("ws-appr%d", i), Kind: contract.KindApproval, Status: "closed", CloseReason: bd.ApprovedReason, Description: body})
	}
	if cur, err := r.rg.Show("ws-cp"); err == nil && !force { // a graph the test seeded: it lacks the rig's blocks edges
		r.rg.Mutate("ws-cp", func(b *bd.Bead) {
			for _, id := range cp.BlockedBy {
				if !slices.Contains(cur.BlockedBy, id) {
					b.BlockedBy = append(b.BlockedBy, id)
				}
			}
		})
	}
	if r.claimCheckpoint { // only a Checkpoint-handler test holds the container's claim
		cp = bdtest.Claimed(cp)
	}
	for _, b := range append([]bd.Bead{cp}, seeded...) {
		if _, err := r.rg.Show(b.ID); force || err != nil {
			r.rg.Seed(b)
		}
	}
}

// closedBeads is the beads the run closed, oldest close first: the fake stamps Closed on each
// close, so a bead seeded closed (an Approval) is not among them.
func (r *jinbeSeamRec) closedBeads() []bd.Bead {
	return r.rg.ClosedByRun()
}

// closed is the ids the run closed, in close order.
func (r *jinbeSeamRec) closed() []string {
	var out []string
	for _, b := range r.closedBeads() {
		out = append(out, b.ID)
	}
	return out
}

// reasons is the close reasons of closed(), parallel to it.
func (r *jinbeSeamRec) reasons() []string {
	var out []string
	for _, b := range r.closedBeads() {
		out = append(out, b.CloseReason)
	}
	return out
}

// created is the beads the run created, in creation order; a seeded bead is not among them.
func (r *jinbeSeamRec) created() []bd.Bead {
	return r.rg.CreatedByRun()
}

// createdOf is the created beads whose kind keep accepts.
func (r *jinbeSeamRec) createdOf(keep func(contract.Kind) bool) []bd.Bead {
	return slices.DeleteFunc(r.created(), func(b bd.Bead) bool { return !keep(b.Kind) })
}

// spawned is the members the run spawned: Landings, Conflicts, Reviews, not Signals, Forge
// Reviews or Errands.
func (r *jinbeSeamRec) spawned() []bd.Bead {
	return r.createdOf(func(k contract.Kind) bool {
		return k != contract.KindSignal && k != contract.KindForgeReview && k != contract.KindErrand
	})
}

// reviewSpawned is the Forge Reviews the run spawned.
func (r *jinbeSeamRec) reviewSpawned() []bd.Bead {
	return r.createdOf(func(k contract.Kind) bool { return k == contract.KindForgeReview })
}

// signals is the offshoot Signal bodies the run filed.
func (r *jinbeSeamRec) signals() []string {
	var out []string
	for _, b := range r.createdOf(func(k contract.Kind) bool { return k == contract.KindSignal }) {
		out = append(out, b.Description)
	}
	return out
}

// landing seeds the Landing openLanding(pin) on the rig's graph, claimed, and returns it as the
// graph holds it.
func (r *jinbeSeamRec) landing(pin string) bd.Bead {
	if r.rg != nil {
		r.rg.Seed(bdtest.Claimed(openLanding(pin)))
	}
	b, err := bd.Show("ws-land")
	if err != nil {
		panic(err)
	}
	return b
}
