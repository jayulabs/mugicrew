package jinbe

import (
	"slices"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/nami"
)

// requestedRig is a container's children as a seeded bdtest graph holds them; the Conflict
// filing, the close, the supersede edge and the moved blocks edges are read back from it
// (ADR 0261).
type requestedRig struct {
	g         *bdtest.Fake
	container string
	kind      contract.Kind
}

// rigRequested seeds container (claimed) with a Landing and one requested-rebase request of
// kind in status, plus the dependents blocked on the request.
func rigRequested(t *testing.T, container bd.Bead, kind contract.Kind, status string, deps ...bd.Bead) *requestedRig {
	t.Helper()
	req := bd.Bead{ID: "ws-req", Kind: kind, Status: status, Parent: container.ID, Description: "variant: " + nami.ConflictRequested}
	if status == "in_progress" {
		req.Assignee = "someone-else"
	}
	beads := []bd.Bead{req, bdtest.Claimed(bd.Bead{ID: "ws-land", Kind: contract.KindLanding, Status: "in_progress", Parent: container.ID})}
	for _, d := range deps {
		d.BlockedBy = []string{"ws-req"}
		beads = append(beads, d)
	}
	return &requestedRig{g: bdtest.New(t, append([]bd.Bead{container}, beads...)...), container: container.ID, kind: kind}
}

// conflicts are the container's children of the rig's kind other than the request.
func (r *requestedRig) conflicts() []bd.Bead {
	all, _ := r.g.List(bd.Query{All: true, Parent: r.container})
	return slices.DeleteFunc(all, func(b bd.Bead) bool { return b.Kind != r.kind || b.ID == "ws-req" })
}

// supersedes are the beads the request supersedes.
func (r *requestedRig) supersedes() []string {
	rows, _ := r.g.Edges("ws-req", bd.Down, "supersedes")
	var out []string
	for _, e := range rows {
		out = append(out, e.ID)
	}
	return out
}

// blocked are the beads, other than the request's own, blocked on id.
func (r *requestedRig) blocked(id string) []string {
	all, _ := r.g.List(bd.Query{All: true})
	var out []string
	for _, b := range all {
		if slices.Contains(b.BlockedBy, id) {
			out = append(out, b.ID)
		}
	}
	return out
}

func TestFileConflictSupersedesUnclaimedRequestedRebase(t *testing.T) {
	head := func(string) (string, error) { return "tip", nil }
	chart := bd.Bead{ID: "ws-ch", Kind: contract.KindChart, Status: "open", Title: "A chart"}
	for _, c := range []struct {
		bead bd.Bead
		kind contract.Kind
	}{{openCheckpoint(), contract.KindConflict}, {chart, contract.KindChartConflict}} {
		t.Run(string(c.kind), func(t *testing.T) {
			r := rigRequested(t, c.bead, c.kind, "open")
			for i := 0; i < 2; i++ { // the re-run converges
				if err := fileConflict(c.bead, "newbase", nil, head, "ws-land"); err != nil {
					t.Fatal(err)
				}
			}
			confs := r.conflicts()
			if len(confs) != 1 {
				t.Fatalf("filed %d conflicts, want 1", len(confs))
			}
			if req := r.g.Bead("ws-req"); req.Status != "closed" || req.CloseReason != "superseded: "+confs[0].Title {
				t.Errorf("request %s %q", req.Status, req.CloseReason)
			}
			if got := r.supersedes(); !slices.Equal(got, []string{confs[0].ID}) {
				t.Errorf("supersede edges %v, want the filed Conflict", got)
			}
		})
	}
}

func TestFileConflictRecoversMissingSupersedeEdge(t *testing.T) {
	r := rigRequested(t, openCheckpoint(), contract.KindConflict, "closed")
	title := "Checkpoint ws-cp conflicts with main"
	r.g.Mutate("ws-req", func(b *bd.Bead) { b.CloseReason, b.Closed = "superseded: "+title, time.Now() })
	r.g.Seed(bd.Bead{ID: "ws-conf", Kind: contract.KindConflict, Status: "open", Parent: "ws-cp", Created: time.Now().Add(time.Second)})
	if err := fileConflict(openCheckpoint(), "b", nil, func(string) (string, error) { return "tip", nil }, "ws-land"); err != nil {
		t.Fatal(err)
	}
	if got := r.supersedes(); !slices.Equal(got, []string{"ws-conf"}) {
		t.Errorf("supersede edges %v, want the missing edge added", got)
	}
}

func TestFileConflictLeavesClaimedRequestedRebase(t *testing.T) {
	r := rigRequested(t, openCheckpoint(), contract.KindConflict, "in_progress")
	if err := fileConflict(openCheckpoint(), "newbase", nil, func(string) (string, error) { return "tip", nil }, "ws-land"); err != nil {
		t.Fatal(err)
	}
	if req := r.g.Bead("ws-req"); req.Status != "in_progress" || len(r.conflicts()) != 0 || len(r.supersedes()) != 0 {
		t.Errorf("request %s conflicts %v edges %v, want the claimed request untouched", req.Status, r.conflicts(), r.supersedes())
	}
}

// ADR 0401 (mugicrew-a-landing-s-follow-up-is-born…): a Conflict or Chart-conflict a
// Landing raised is born discovered-from it, both kinds and both body variants; the
// pre-review probe's carries none and still leads Found before review:.
func TestFileConflictIsBornDiscoveredFromItsLanding(t *testing.T) {
	head := func(string) (string, error) { return "tip", nil }
	chart := bd.Bead{ID: "ws-ch", Kind: contract.KindChart, Status: "open", Title: "A chart"}
	for _, c := range []struct {
		name    string
		bead    bd.Bead
		clashes []string
		landing string
		want    []string
	}{
		{"checkpoint rebase", openCheckpoint(), nil, "ws-land", []string{"ws-land"}},
		{"checkpoint clash", openCheckpoint(), []string{"c"}, "ws-land", []string{"ws-land"}},
		{"chart rebase", chart, nil, "ws-land", []string{"ws-land"}},
		{"chart clash", chart, []string{"c"}, "ws-land", []string{"ws-land"}},
		{"pre-review probe", openCheckpoint(), nil, "", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			kind := contract.KindConflict
			if c.bead.Kind == contract.KindChart {
				kind = contract.KindChartConflict
			}
			r := rigRequested(t, c.bead, kind, "closed")
			if c.landing == "" {
				r.g.Seed(bdtest.Claimed(c.bead)) // the pre-review probe runs under the Checkpoint's claim
			}
			if err := fileConflict(c.bead, "base", c.clashes, head, c.landing); err != nil {
				t.Fatal(err)
			}
			confs := r.conflicts()
			if len(confs) != 1 || !slices.Equal(confs[0].DiscoveredFrom, c.want) {
				t.Fatalf("filed %+v, want one discovered-from %v", confs, c.want)
			}
			if probe := strings.HasPrefix(confs[0].Description, "Found before review:"); probe != (c.landing == "") {
				t.Errorf("Found before review lead = %v for landing %q", probe, c.landing)
			}
		})
	}
}

func TestRequestedRebaseSupersedeKeepsDiscoveredFromOnTheRealConflict(t *testing.T) {
	r := rigRequested(t, openCheckpoint(), contract.KindConflict, "open")
	if err := fileConflict(openCheckpoint(), "b", nil, func(string) (string, error) { return "tip", nil }, "ws-land"); err != nil {
		t.Fatal(err)
	}
	confs := r.conflicts()
	if len(confs) != 1 || !slices.Equal(confs[0].DiscoveredFrom, []string{"ws-land"}) || !slices.Equal(r.supersedes(), []string{confs[0].ID}) {
		t.Errorf("filed %+v supersedes %v, want the real one discovered-from ws-land and superseding the request", confs, r.supersedes())
	}
}

func TestFileConflictHandsOpenDependentsToTheConflict(t *testing.T) {
	head := func(string) (string, error) { return "tip", nil }
	deps := []bd.Bead{{ID: "ws-b1", Status: "open"}, {ID: "ws-b2", Status: "closed"}, {ID: "ws-b3", Status: "in_progress"}}
	check := func(t *testing.T, r *requestedRig, conf string) {
		t.Helper()
		if got := r.blocked(conf); !slices.Equal(got, []string{"ws-b1", "ws-b3"}) {
			t.Errorf("blocked on %s = %v, want the open dependents only (closed ones are not edged)", conf, got)
		}
	}

	r := rigRequested(t, openCheckpoint(), contract.KindConflict, "open", deps...)
	for i := 0; i < 2; i++ {
		if err := fileConflict(openCheckpoint(), "b", nil, head, "ws-land"); err != nil {
			t.Fatal(err)
		}
	}
	check(t, r, r.conflicts()[0].ID)

	// crash after the close: the request is closed, no Conflict filed yet
	r = rigRequested(t, openCheckpoint(), contract.KindConflict, "closed", deps...)
	r.g.Mutate("ws-req", func(b *bd.Bead) {
		b.CloseReason, b.Closed = "superseded: Checkpoint ws-cp conflicts with main", time.Now()
	})
	if err := fileConflict(openCheckpoint(), "b", nil, head, "ws-land"); err != nil {
		t.Fatal(err)
	}
	check(t, r, r.conflicts()[0].ID)

	// crash after the file: Conflict open, edges and supersede missing
	r = rigRequested(t, openCheckpoint(), contract.KindConflict, "closed", deps...)
	r.g.Mutate("ws-req", func(b *bd.Bead) {
		b.CloseReason, b.Closed = "superseded: Checkpoint ws-cp conflicts with main", time.Now()
	})
	r.g.Seed(bd.Bead{ID: "ws-conf", Kind: contract.KindConflict, Status: "open", Parent: "ws-cp", Created: time.Now().Add(time.Second)})
	if err := fileConflict(openCheckpoint(), "b", nil, head, "ws-land"); err != nil {
		t.Fatal(err)
	}
	check(t, r, "ws-conf")
}
