package bd_test

import (
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
)

func TestBdReaderReadsThroughCore(t *testing.T) {
	const id = "x-1"
	bdtest.New(t, bd.Bead{ID: id, Title: "one", Status: "open"})
	r := bd.BdReader()
	open, err := r.OpenSet()
	if err != nil || len(open) != 1 || open[0].ID != id {
		t.Fatalf("OpenSet = %v, %v", open, err)
	}
}
