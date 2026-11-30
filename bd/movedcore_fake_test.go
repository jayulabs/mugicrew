package bd_test

import (
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
)

// The thin wraps the TUI reaches run on the installed fake with the CLI sealed, and each
// effect reads back from the graph.

func TestUnpauseRemovesOnlyItsCauseOnFake(t *testing.T) {
	f := bdtest.New(t, bd.Bead{ID: "t-a", Status: "open", Labels: []string{"paused:a", "paused:b"}})
	if err := bd.Unpause("t-a", "a"); err != nil {
		t.Fatal(err)
	}
	if got := f.Bead("t-a").Labels; !slices.Equal(got, []string{"paused:b"}) {
		t.Errorf("labels = %v, want [paused:b]", got)
	}
}

func TestBlockerHelpersOnFake(t *testing.T) {
	f := bdtest.New(t, bd.Bead{ID: "t-x", Status: "open"}, bd.Bead{ID: "t-y", Status: "open"})
	if err := bd.AddBlocker("t-x", "t-y"); err != nil {
		t.Fatal(err)
	}
	if got := edgeTypeHeld(t, f, "t-x", "t-y"); got != "blocks" {
		t.Fatalf("edge = %q, want blocks", got)
	}
	if err := bd.RemoveBlocker("t-x", "t-y"); err != nil {
		t.Fatal(err)
	}
	if got := edgeTypeHeld(t, f, "t-x", "t-y"); got != "" {
		t.Errorf("edge after remove = %q, want none", got)
	}
}

func TestUnparentedCreatesOnFake(t *testing.T) {
	f := bdtest.New(t)
	p := 0
	for _, c := range []struct {
		make func() (string, error)
		kind contract.Kind
		prio int
	}{
		{func() (string, error) { return bd.NewSignalAt("Signal: s", "body", &p) }, contract.KindSignal, 0},
		{func() (string, error) { return bd.NewSignalAt("s2", "body", nil) }, contract.KindSignal, 2},
		{func() (string, error) { return bd.NewDiscussion("Discussion: d", "body") }, contract.KindDiscussion, 2},
		{func() (string, error) { return bd.NewInitiativeUnder("Initiative: i", "body", "PROJ-1", &p, nil) }, contract.KindInitiative, 0},
	} {
		id, err := c.make()
		if err != nil {
			t.Fatal(err)
		}
		b := f.Bead(id)
		if b.Kind != c.kind || b.Parent != "" || b.Priority != c.prio || strings.Contains(b.Title, ":") {
			t.Errorf("%s = kind %q parent %q prio %d title %q; want kind %q, no parent, prio %d, a stripped title", id, b.Kind, b.Parent, b.Priority, b.Title, c.kind, c.prio)
		}
	}
}

func TestRelatedCreatesOnFake(t *testing.T) {
	f := bdtest.New(t, bd.Bead{ID: "t-cp", Title: "T", Status: "open", Kind: contract.KindCheckpoint, Labels: []string{"kind:checkpoint"}})
	target := f.Bead("t-cp")
	rb, err := bd.NewRollback("Roll back T", "broke", target)
	if err != nil {
		t.Fatal(err)
	}
	ck, err := bd.NewCheckup(target, "odd")
	if err != nil {
		t.Fatal(err)
	}
	rt, err := bd.NewRetrospective(target, []string{"t-cp"})
	if err != nil {
		t.Fatal(err)
	}
	for id, kind := range map[string]contract.Kind{rb: contract.KindRollback, ck: contract.KindCheckup, rt: contract.KindDiscussion} {
		if b := f.Bead(id); b.Kind != kind || edgeTypeHeld(t, f, id, "t-cp") != "related" {
			t.Errorf("%s: kind %q, related edge %q; want %q and related", id, b.Kind, edgeTypeHeld(t, f, id, "t-cp"), kind)
		}
	}
}

func TestAdoptAndReleaseOnFake(t *testing.T) {
	f := bdtest.New(t,
		bd.Bead{ID: "t-ini", Status: "open", Kind: contract.KindInitiative},
		bd.Bead{ID: "t-head", Status: "open", Kind: contract.KindErrand},
		bd.Bead{ID: "t-holder", Status: "open"},
	)
	if err := f.Claim("t-holder", "open"); err != nil {
		t.Fatal(err)
	}
	s := bd.UnderClaim("t-holder")
	if err := bd.AdoptChainUnder("t-head", "t-ini", s); err != nil {
		t.Fatal(err)
	}
	if got := f.Bead("t-head").Parent; got != "t-ini" {
		t.Fatalf("parent after adopt = %q, want t-ini", got)
	}
	if err := bd.ReleaseChainUnder("t-head", s); err != nil {
		t.Fatal(err)
	}
	if got := f.Bead("t-head").Parent; got != "" {
		t.Errorf("parent after release = %q, want none", got)
	}
}

func TestRefuseLegacyTasksCwdOnFake(t *testing.T) {
	f := bdtest.New(t, bd.Bead{ID: "t-ok", Status: "open", Labels: []string{"kind:errand"}})
	if err := bd.RefuseLegacyTasks(""); err != nil {
		t.Fatalf("clean graph: %v", err)
	}
	f.Seed(bd.Bead{ID: "t-old", Status: "closed", Labels: []string{"kind:task"}})
	if err := bd.RefuseLegacyTasks(""); err == nil || !strings.Contains(err.Error(), "1 bead(s)") {
		t.Errorf("seeded legacy bead: %v, want a refusal naming 1", err)
	}
}
