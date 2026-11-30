package bd_test

import (
	"slices"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
)

func TestNewSignalWithRefFilesAKindSignalCarryingTheRef(t *testing.T) {
	f := bdtest.New(t)
	id, err := bd.NewSignalWithRef("ABC-1: t", "b", "jira-ABC-1", nil)
	if err != nil {
		t.Fatal(err)
	}
	got := f.CreatedByRun()
	if len(got) != 1 || got[0].ID != id {
		t.Fatalf("created = %+v, want the one Signal %s", got, id)
	}
	b := got[0]
	if b.ExternalRef != "jira-ABC-1" || b.Kind != contract.KindSignal || !slices.Equal(b.Labels, []string{"kind:signal"}) || b.Title != "ABC-1: t" || b.Description != "b" || b.Parent != "" {
		t.Errorf("bead = %+v", b)
	}
}

func TestCarrierOfPicksInitiativeThenSignalThenNothing(t *testing.T) {
	f := bdtest.New(t,
		bd.Bead{ID: "s", Kind: contract.KindSignal, Status: "open", ExternalRef: "jira-A-1"},
		bd.Bead{ID: "i", Kind: contract.KindInitiative, Status: "open", ExternalRef: "jira-A-1"},
		bd.Bead{ID: "o", Kind: contract.KindSignal, Status: "open", ExternalRef: "jira-B-1"})
	if b, ok, err := bd.CarrierOf("jira-A-1"); err != nil || !ok || b.ID != "i" {
		t.Errorf("both: %v %v %v, want the Initiative", b.ID, ok, err)
	}
	f.Mutate("i", func(b *bd.Bead) { b.Status = "closed" })
	if b, ok, _ := bd.CarrierOf("jira-A-1"); !ok || b.ID != "s" {
		t.Errorf("signal alone: %v %v", b.ID, ok)
	}
	if _, ok, _ := bd.CarrierOf("jira-none"); ok {
		t.Error("no live bead must find no carrier")
	}
}
