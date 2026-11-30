package bd_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git/gittest"
)

func reworkFile(t *testing.T, title string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f.md")
	if err := os.WriteFile(p, []byte("# "+title+"\n\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func hasBead(f *bdtest.Fake, id string) bool {
	all, err := f.List(bd.Query{All: true})
	if err != nil {
		return false
	}
	return slices.ContainsFunc(all, func(b bd.Bead) bool { return b.ID == id })
}

// A Checkpoint's rework with the Approval Claimed deletes the stray Draft, files the new
// Critiques as the Approval's Drafts and publishes them.
func TestReworkApprovalOnAFakeDeletesStraysAndPublishesNewCritiques(t *testing.T) {
	gittest.InScratchRepo(t)
	f := bdtest.New(t,
		bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open"},
		bdtest.Claimed(bd.Bead{ID: "ap", Kind: contract.KindApproval, Parent: "cp"}),
		bdtest.Draft("ap", bd.Bead{ID: "stray", Kind: contract.KindCritique, Parent: "cp", Title: "stray"}))
	ids, err := bd.ReworkApproval("ap", []string{reworkFile(t, "New one")}, nil, nil)
	if err != nil || len(ids) != 1 {
		t.Fatalf("ReworkApproval = %v, %v", ids, err)
	}
	if hasBead(f, "stray") {
		t.Error("the stray Draft survived the rework")
	}
	if b := f.Bead(ids[0]); b.Kind != contract.KindCritique || b.Status != "open" || b.Parent != "cp" || b.Title != "New one" {
		t.Errorf("new Critique = %+v, want an open published Critique under the Checkpoint", b)
	}
	if slices.Contains(f.Bead(ids[0]).Labels, "drafted-by:ap") {
		t.Errorf("Critique %+v still carries the Approval's Draft label after the publish", f.Bead(ids[0]))
	}
	if rows, _ := f.Edges(ids[0], bd.Down, "discovered-from"); len(rows) != 1 || rows[0].Bead.ID != "ap" {
		t.Errorf("Critique discovered-from %v, want the Approval", rows)
	}
	if ap := f.Bead("ap"); ap.Status != "closed" {
		t.Errorf("approval = %+v, want closed", ap)
	}
}

// A Chart's rework takes chart:defogged off the Chart, so it owes defog again.
func TestReworkApprovalOnAFakeRemovesChartDefogged(t *testing.T) {
	gittest.InScratchRepo(t)
	f := bdtest.New(t,
		bd.Bead{ID: "ch", Kind: contract.KindChart, Status: "open", Labels: []string{contract.LabelDefogged}},
		bdtest.Claimed(bd.Bead{ID: "ap", Kind: contract.KindApproval, Parent: "ch"}))
	ids, err := bd.ReworkApproval("ap", nil, []string{reworkFile(t, "Grill it")}, nil)
	if err != nil || len(ids) != 1 {
		t.Fatalf("ReworkApproval = %v, %v", ids, err)
	}
	if f.Bead("ch").HasLabel(contract.LabelDefogged) {
		t.Errorf("chart = %+v, want chart:defogged removed", f.Bead("ch"))
	}
	if b := f.Bead(ids[0]); b.Kind != contract.KindGrilling || b.Status != "open" {
		t.Errorf("grilling = %+v, want an open published Grilling", b)
	}
}

// failTB records the fake's serializer violations instead of failing the test.
type failTB struct {
	testing.TB
	errs []string
}

func (f *failTB) Errorf(format string, a ...any) { f.errs = append(f.errs, fmt.Sprintf(format, a...)) }

// Without the Approval's claim the stray delete is refused, and nothing else changes.
func TestReworkApprovalOnAFakeRefusesTheDeleteWithoutTheApprovalsClaim(t *testing.T) {
	gittest.InScratchRepo(t)
	rec := &failTB{TB: t}
	f := bdtest.New(rec,
		bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open"},
		bd.Bead{ID: "ap", Kind: contract.KindApproval, Parent: "cp", Status: "open"},
		bdtest.Draft("ap", bd.Bead{ID: "stray", Kind: contract.KindCritique, Parent: "cp", Title: "stray"}))
	before, _ := f.List(bd.Query{All: true})
	if _, err := bd.ReworkApproval("ap", []string{reworkFile(t, "New one")}, nil, nil); err == nil {
		t.Fatal("ReworkApproval succeeded on an unclaimed Approval")
	}
	if len(rec.errs) == 0 || !strings.Contains(rec.errs[0], "claim on ap") {
		t.Errorf("fake violations %q, want the missing claim on ap", rec.errs)
	}
	after, _ := f.List(bd.Query{All: true})
	if len(after) != len(before) || !hasBead(f, "stray") || f.Bead("stray").Status != "deferred" || f.Bead("ap").Status != "open" {
		t.Errorf("graph changed: before %d beads, after %d", len(before), len(after))
	}
}
