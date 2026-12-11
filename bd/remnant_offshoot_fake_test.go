package bd_test

import (
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git/gittest"
)

// NewRemnantOffshoot files one kind:signal discovered-from the Remnant in one create under the
// land lock (the fake refuses a create whose token is dead), and a second call returns it.
func TestNewRemnantOffshootFilesOnceUnderTheLandLock(t *testing.T) {
	gittest.InScratchRepo(t)
	g := bdtest.New(t, bd.Bead{ID: "t-rem", Kind: contract.KindRemnant, Status: "open"})
	id, err := bd.NewRemnantOffshoot("signal: carry the rest", "body", "t-rem")
	if err != nil {
		t.Fatal(err)
	}
	b := g.Bead(id)
	if b.Kind != contract.KindSignal || b.Title != "carry the rest" || b.Description != "body" || b.Parent != "" || b.Status != "open" {
		t.Errorf("offshoot = %+v", b)
	}
	rows, _ := g.Edges(id, bd.Down, "discovered-from")
	if len(rows) != 1 || rows[0].Bead.ID != "t-rem" {
		t.Errorf("discovered-from = %v, want t-rem", rows)
	}
	again, err := bd.NewRemnantOffshoot("carry the rest", "other", "t-rem")
	if err != nil || again != id {
		t.Errorf("second call = %q, %v; want %q", again, err, id)
	}
}
