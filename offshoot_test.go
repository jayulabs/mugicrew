package main

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
)

// seedWorld is a fresh bdtest graph holding beads (the map's order is irrelevant).
func seedWorld(t *testing.T, beads map[string]bd.Bead) *bdtest.Fake {
	t.Helper()
	f := bdtest.New(t)
	for _, b := range beads {
		f.Seed(b)
	}
	return f
}

// filedOffshoot is the one bead a run created, failing the test unless exactly one exists.
func filedOffshoot(t *testing.T, f *bdtest.Fake) bd.Bead {
	t.Helper()
	made := f.CreatedByRun()
	if len(made) != 1 {
		t.Fatalf("created %d beads, want 1: %+v", len(made), made)
	}
	return made[0]
}

func TestSignalOffshoot(t *testing.T) {
	cp := bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open", Title: "The Checkpoint", Parent: "init"}
	ch := bd.Bead{ID: "ch", Kind: contract.KindChart, Status: "open", Title: "The Chart"}
	world := map[string]bd.Bead{
		"cp": cp, "ch": ch, "init": {ID: "init", Kind: contract.KindInitiative, Status: "open", Title: "Init"},
		"closed":       {ID: "closed", Kind: contract.KindCheckpoint, Status: "closed", Title: "Done CP", Parent: "init"},
		"build":        {ID: "build", Kind: contract.KindBuild, Parent: "cp", Title: "A Build"},
		"defog":        {ID: "defog", Kind: contract.KindPrototype, Parent: "ch", Title: "A defog"},
		"survey":       {ID: "survey", Kind: contract.KindSurvey, Parent: "ch", Title: "A Survey"},
		"errand":       {ID: "errand", Kind: contract.KindErrand, Parent: "init", Title: "An Errand"},
		"disc":         {ID: "disc", Kind: contract.KindDiscussion, Parent: "init", Title: "A Discussion"},
		"orphan":       {ID: "orphan", Kind: contract.KindBuild, Title: "Orphan"},
		"inclosed":     {ID: "inclosed", Kind: contract.KindBuild, Parent: "closed", Title: "Child of closed"},
		"cinit":        {ID: "cinit", Kind: contract.KindInitiative, Status: "closed", Title: "Old Init"},
		"cpc":          {ID: "cpc", Kind: contract.KindCheckpoint, Status: "open", Title: "CP in closed Init", Parent: "cinit"},
		"buildc":       {ID: "buildc", Kind: contract.KindBuild, Parent: "cpc", Title: "Build in closed Init"},
		"cpo":          {ID: "cpo", Kind: contract.KindCheckpoint, Status: "open", Title: "CP outside"},
		"buildo":       {ID: "buildo", Kind: contract.KindBuild, Parent: "cpo", Title: "Build outside"},
		"closederrand": {ID: "closederrand", Kind: contract.KindErrand, Status: "closed", Parent: "init", Title: "Done Errand"},
		"outerrand":    {ID: "outerrand", Kind: contract.KindErrand, Title: "Outside Errand"},
		"memsig":       {ID: "memsig", Kind: contract.KindSignal, Status: "open", Parent: "init", Title: "A member Signal"},
		"member":       {ID: "member", Kind: contract.KindBuild, Parent: "cp", Title: "Member"},
	}
	const in = "Initiative: Init"
	none := func(t string) string { return "Initiative: outside (" + t + " has no Initiative)" }
	cases := []struct {
		name, from, order string
		outside           string
		wantEdge, wantOrd string
		wantParent        string
		wantPlace         string
	}{
		{"build follow-up", "build", "follow-up", "", "blocked-by:cp", "Order: follow-up of The Checkpoint", "init", in},
		{"build prerequisite", "build", "prerequisite", "", "blocks:cp", "Order: prerequisite of The Checkpoint", "init", in},
		{"defog under chart", "defog", "follow-up", "", "blocked-by:ch", "Order: follow-up of The Chart", "", none("The Chart")},
		{"survey under chart", "survey", "follow-up", "", "blocked-by:ch", "Order: follow-up of The Chart", "", none("The Chart")},
		{"member errand follow-up is a type clash", "errand", "follow-up", "", "", "Order: unordered (type-clash)", "init", in},
		{"member errand prerequisite", "errand", "prerequisite", "", "blocks:errand", "Order: prerequisite of An Errand", "init", in},
		{"closed errand joins", "closederrand", "follow-up", "", "", "Order: unordered (Done Errand has no container)", "init", in},
		{"member signal joins", "memsig", "follow-up", "", "", "Order: unordered (A member Signal has no container)", "init", in},
		{"outside errand", "outerrand", "follow-up", "", "", "Order: unordered (Outside Errand has no container)", "", none("Outside Errand")},
		{"discussion stays outside", "disc", "prerequisite", "", "", "Order: unordered (A Discussion has no container)", "", none("A Discussion")},
		{"unparented", "orphan", "follow-up", "", "", "Order: unordered (Orphan has no container)", "", none("Orphan")},
		{"closed container joins", "inclosed", "follow-up", "", "", "Order: unordered (Done CP is closed)", "init", in},
		{"closed initiative", "buildc", "follow-up", "", "blocked-by:cpc", "Order: follow-up of CP in closed Init", "", "Initiative: outside (Old Init is closed)"},
		{"checkpoint outside initiative", "buildo", "prerequisite", "", "blocks:cpo", "Order: prerequisite of CP outside", "", none("CP outside")},
		{"none joins", "build", "none", "", "", "Order: none", "init", in},
		{"none of errand", "errand", "none", "", "", "Order: none", "init", in},
		{"none under chart", "defog", "none", "", "", "Order: none", "", none("The Chart")},
		{"none of discussion", "disc", "none", "", "", "Order: none", "", none("A Discussion")},
		{"outside open initiative", "build", "none", "unrelated", "", "Order: none", "", "Initiative: outside (filer: unrelated)"},
		{"outside keeps edge", "build", "follow-up", "unrelated", "blocked-by:cp", "Order: follow-up of The Checkpoint", "", "Initiative: outside (filer: unrelated)"},
		{"outside closed initiative", "buildc", "none", "unrelated", "", "Order: none", "", "Initiative: outside (Old Init is closed)"},
		{"outside no initiative", "orphan", "none", "unrelated", "", "Order: none", "", none("Orphan")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := seedWorld(t, world)
			var out strings.Builder
			argv := []string{"--from", c.from, "--drafted-by", "mc-me", "--order", c.order, "--title", "T", "--description", "D"}
			if c.outside != "" {
				argv = append(argv, "--outside", c.outside)
			}
			if err := runSignalOffshoot(argv, &out); err != nil {
				t.Fatal(err)
			}
			got := filedOffshoot(t, f)
			wantBody := "D\n\n" + c.wantOrd + "\n" + c.wantPlace
			if got.Title != "T" || got.Description != wantBody || got.Parent != c.wantParent || got.Kind != contract.KindSignal || got.Status != "deferred" ||
				!slices.Contains(got.Labels, "drafted-by:mc-me") {
				t.Errorf("filed %+v, want body %q parent %q", got, wantBody, c.wantParent)
			}
			if heldType(t, f, got.ID, c.from) != "discovered-from" {
				t.Errorf("no discovered-from edge to %s", c.from)
			}
			wantBlocked, wantBlocks := "", ""
			if to, ok := strings.CutPrefix(c.wantEdge, "blocked-by:"); ok {
				wantBlocked = to
			} else if to, ok := strings.CutPrefix(c.wantEdge, "blocks:"); ok {
				wantBlocks = to
			}
			for _, id := range []string{"cp", "ch", "errand", "cpc", "cpo", "init"} {
				if (heldType(t, f, got.ID, id) == "blocks") != (id == wantBlocked) {
					t.Errorf("new -> %s blocks edge, want it only toward %q", id, wantBlocked)
				}
				if (heldType(t, f, id, got.ID) == "blocks") != (id == wantBlocks) {
					t.Errorf("%s -> new blocks edge, want it only from %q", id, wantBlocks)
				}
			}
			if out.String() != got.ID+"\n"+c.wantOrd+"\n"+c.wantPlace+"\n" {
				t.Errorf("stdout %q", out.String())
			}
		})
	}
}

func TestSignalOffshootFailures(t *testing.T) {
	world := map[string]bd.Bead{
		"cp":    {ID: "cp", Kind: contract.KindCheckpoint, Status: "open", Title: "CP"},
		"build": {ID: "build", Kind: contract.KindBuild, Parent: "cp", Title: "B"},
	}
	good := []string{"--from", "build", "--drafted-by", "mc-me", "--order", "follow-up", "--title", "T", "--description", "D"}
	t.Run("unknown cause", func(t *testing.T) {
		f := seedWorld(t, world)
		if err := runSignalOffshoot([]string{"--from", "nope", "--drafted-by", "x", "--order", "none", "--title", "T", "--description", "D"}, &strings.Builder{}); err == nil || len(f.CreatedByRun()) != 0 {
			t.Errorf("err %v, %d creates", err, len(f.CreatedByRun()))
		}
	})
	t.Run("unclassified create error files nothing and does not retry", func(t *testing.T) {
		f := seedWorld(t, world)
		f.FailOn("Create", "*", errors.New("dolt exploded"))
		if err := runSignalOffshoot(good, &strings.Builder{}); err == nil || !strings.Contains(err.Error(), "dolt exploded") {
			t.Errorf("err %v, want dolt exploded", err)
		}
		if n := len(f.CreatedByRun()); n != 0 {
			t.Errorf("%d beads filed", n)
		}
		creates := 0
		for _, c := range f.Calls() {
			if strings.HasPrefix(c, "Create") {
				creates++
			}
		}
		if creates != 1 {
			t.Errorf("%d create calls, want 1 (no unordered retry for an unclassified error)", creates)
		}
	})
	t.Run("empty outside", func(t *testing.T) {
		f := seedWorld(t, world)
		err := runSignalOffshoot(append(append([]string{}, good...), "--outside", ""), &strings.Builder{})
		if err == nil || !strings.Contains(err.Error(), "usage") || !strings.Contains(err.Error(), "--outside") || len(f.CreatedByRun()) != 0 {
			t.Errorf("err %v, %d creates", err, len(f.CreatedByRun()))
		}
	})
	t.Run("unreadable parent", func(t *testing.T) {
		seedWorld(t, map[string]bd.Bead{"x": {ID: "x", Kind: contract.KindBuild, Parent: "gone", Title: "X"}})
		if err := runSignalOffshoot([]string{"--from", "x", "--drafted-by", "m", "--order", "none", "--title", "T", "--description", "D"}, &strings.Builder{}); err == nil {
			t.Error("want error")
		}
	})
	t.Run("usage", func(t *testing.T) {
		seedWorld(t, world)
		bad := [][]string{{}, good[2:], {"--from", "build", "--drafted-by", "x", "--order", "sideways", "--title", "T", "--description", "D"}, good[:8]}
		for _, argv := range bad {
			if err := runSignalOffshoot(argv, &strings.Builder{}); err == nil || !strings.Contains(err.Error(), "usage") {
				t.Errorf("%v: err %v, want usage", argv, err)
			}
		}
	})
}

func TestSignalOffshootDryRun(t *testing.T) {
	world := map[string]bd.Bead{
		"cp":     {ID: "cp", Kind: contract.KindCheckpoint, Status: "open", Title: "The Checkpoint", Parent: "init"},
		"init":   {ID: "init", Kind: contract.KindInitiative, Status: "open", Title: "Init", Description: "## Done when\n\nUsers can ship.\n\n## Phases\n- one"},
		"build":  {ID: "build", Kind: contract.KindBuild, Parent: "cp", Title: "A Build"},
		"orphan": {ID: "orphan", Kind: contract.KindBuild, Title: "Orphan"},
	}
	run := func(from string) (string, *bdtest.Fake) {
		f := seedWorld(t, world)
		var out strings.Builder
		argv := []string{"--from", from, "--drafted-by", "mc-me", "--order", "follow-up", "--title", "T", "--description", "D", "--dry-run"}
		if err := runSignalOffshoot(argv, &out); err != nil {
			t.Fatal(err)
		}
		return out.String(), f
	}
	out, f := run("build")
	if n := len(f.CreatedByRun()); n != 0 {
		t.Errorf("dry run created %d beads", n)
	}
	for _, want := range []string{"Order: follow-up of The Checkpoint\n", "Initiative: Init\n", "Users can ship."} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "- one") {
		t.Errorf("Done when must stop at the next section:\n%s", out)
	}
	out, f = run("orphan")
	if len(f.CreatedByRun()) != 0 || strings.Contains(out, "Done when") || !strings.Contains(out, "Initiative: outside (Orphan has no Initiative)") {
		t.Errorf("no-Initiative dry run: %q", out)
	}
}
