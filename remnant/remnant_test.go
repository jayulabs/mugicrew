package remnant

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/git"
)

// gitRig scripts the git seams of an exit: refs, kept lines, moves and the stranded range.
// Every bd field of the Seams stays the production helper (Real), and runs on the test's fake.
type gitRig struct {
	moves    map[string][]string
	branches map[string]bool
	kept     map[string]string
	stranded func(tip, head string) (git.StrandedWork, error)
	onDelete func(name string)
	deleted  []string
}

func (r *gitRig) seams() Seams {
	s := Real
	s.Moves = func(sha string) ([]string, error) { return r.moves[sha], nil }
	s.HasBranch = func(n string) (bool, error) { return r.branches[n], nil }
	s.DeleteBranch = func(n string) error {
		if r.onDelete != nil {
			r.onDelete(n)
		}
		r.deleted = append(r.deleted, n)
		return nil
	}
	s.Kept = func(b bd.Bead) (string, error) { return r.kept[b.ID], nil }
	s.Stranded = func(tip, head string) (git.StrandedWork, error) {
		if r.stranded == nil {
			return git.StrandedWork{}, nil
		}
		return r.stranded(tip, head)
	}
	return s
}

// newGraph seeds a Remnant r related to its landed Checkpoint cp, and a carried Errand e1.
func newGraph(t *testing.T, remBody string) *bdtest.Fake {
	return bdtest.New(t,
		bd.Bead{ID: "r", Title: "Remnant of Cp", Kind: contract.KindRemnant, Status: "open", Description: remBody, Related: []string{"cp"}},
		bd.Bead{ID: "e1", Kind: contract.KindErrand, Status: "open"},
		bd.Bead{ID: "cp", Title: "Cp", Kind: contract.KindCheckpoint, Status: "closed"},
	)
}

const body = "Remnant of cp\nLanded-tip: abc\nStranded: abc..def\nKept: effort/k1 c1..h1\nChild: k1 build Do — obsolete: container landed; carried by r\nErrand: e1 Hold (a before-land hold)"

var exits = map[string]func(Seams, string) (Result, error){"drop": Drop, "offshoot": Offshoot}

func TestDropDeletesExactlyTheListedRefs(t *testing.T) {
	g := newGraph(t, body)
	r := &gitRig{branches: map[string]bool{"checkpoint/cp": true, "effort/k1": true, "effort/other": true}}
	res, err := Drop(r.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"checkpoint/cp", "effort/k1"}; !slices.Equal(r.deleted, want) {
		t.Fatalf("deleted %v want %v", r.deleted, want)
	}
	if g.Bead("r").CloseReason != "dropped" {
		t.Fatalf("remnant close %q", g.Bead("r").CloseReason)
	}
	if e := g.Bead("e1"); e.CloseReason != "obsolete: dropped by r" || len(g.CreatedByRun()) != 0 {
		t.Fatalf("errand close %q created %v", e.CloseReason, g.CreatedByRun())
	}
	if len(res.Deleted) != 2 {
		t.Fatalf("res %+v", res)
	}
}

func TestDropSkipsAMissingBranch(t *testing.T) {
	newGraph(t, body)
	r := &gitRig{branches: map[string]bool{"effort/k1": true}}
	if _, err := Drop(r.seams(), "r"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.deleted, []string{"effort/k1"}) {
		t.Fatalf("deleted %v", r.deleted)
	}
}

func TestOffshootFilesOneSignalNamingEverything(t *testing.T) {
	g := newGraph(t, body)
	g.Seed(
		bd.Bead{ID: "rn1", Title: "Renumber 0405 from cp", Kind: contract.KindCheckpoint, Status: "closed", CloseReason: "landed: s1", CausedBy: "cp", Description: "Renumber Checkpoint\n- docs/adr/0405-a.md clashes with docs/adr/0405-b.md\n"},
		bd.Bead{ID: "rn2", Title: "Renumber 0500 from cp", Kind: contract.KindCheckpoint, Status: "open", CausedBy: "cp", Description: "Renumber Checkpoint\n- docs/adr/0500-a.md clashes with docs/adr/0500-b.md\n"},
	)
	rig := &gitRig{moves: map[string][]string{"s1": {"docs/adr/0405-a.md → docs/adr/0410-a.md"}}}
	res, err := Offshoot(rig.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	made := g.CreatedByRun()
	if len(made) != 1 || res.Signal != made[0].ID {
		t.Fatalf("created %v, res %+v", made, res)
	}
	sig := made[0]
	if sig.Kind != contract.KindSignal || !slices.Equal(sig.DiscoveredFrom, []string{"r"}) {
		t.Errorf("signal = %+v, want a kind:signal discovered-from r", sig)
	}
	for _, want := range []string{"Child: k1 build Do", "Kept: effort/k1 c1..h1", "Stranded: abc..def", "Renumber Checkpoint: Renumber 0405 from cp", "Move: docs/adr/0405-a.md → docs/adr/0410-a.md", "Planned: docs/adr/0500-a.md clashes with docs/adr/0500-b.md"} {
		if !strings.Contains(sig.Description, want) {
			t.Errorf("signal lacks %q:\n%s", want, sig.Description)
		}
	}
	if strings.Contains(sig.Description, "Move: docs/adr/0405-a.md clashes") || strings.Contains(sig.Description, "Move: docs/adr/0500") {
		t.Errorf("a clash is mislabelled a move:\n%s", sig.Description)
	}
	if got := g.Bead("r").CloseReason; got != "offshoot: "+sig.ID || g.Bead("e1").CloseReason != "obsolete: offshoot by r" || len(rig.deleted) != 0 {
		t.Fatalf("remnant close %q errand %q deleted %v", got, g.Bead("e1").CloseReason, rig.deleted)
	}
}

// A Remnant written before appendMissing skipped repeats can hold two Kept: lines for a
// branch; the newer one is copied (last-wins keeps those parsing, FR16).
func TestOffshootCopiesTheLastKeptLineOfADuplicatedBranch(t *testing.T) {
	g := newGraph(t, body+"\nKept: effort/k1 c2..h2")
	if _, err := Offshoot((&gitRig{}).seams(), "r"); err != nil {
		t.Fatal(err)
	}
	d := g.CreatedByRun()[0].Description
	if !strings.Contains(d, "Kept: effort/k1 c2..h2") || strings.Contains(d, "c1..h1") {
		t.Fatalf("not last-wins:\n%s", d)
	}
}

func TestRefusals(t *testing.T) {
	for name, seed := range map[string]func(*bdtest.Fake){
		"blocked": func(g *bdtest.Fake) {
			g.Seed(bd.Bead{ID: "blk", Title: "Running", Kind: contract.KindBuild, Status: "in_progress"})
			g.Mutate("r", func(b *bd.Bead) { b.BlockedBy = []string{"blk"} })
		},
		"not remnant": func(g *bdtest.Fake) { g.Mutate("r", func(b *bd.Bead) { b.Kind = contract.KindBuild }) },
		"closed": func(g *bdtest.Fake) {
			g.Mutate("r", func(b *bd.Bead) { b.Status, b.CloseReason = "closed", "dropped" })
		},
	} {
		for exit, run := range exits {
			t.Run(name+"/"+exit, func(t *testing.T) {
				g := newGraph(t, body)
				seed(g)
				rig := &gitRig{branches: map[string]bool{"checkpoint/cp": true}}
				if _, err := run(rig.seams(), "r"); err == nil {
					t.Error("not refused")
				}
				if len(g.ClosedByRun())+len(g.CreatedByRun())+len(rig.deleted) != 0 || g.Bead("r").Description != body {
					t.Errorf("acted: closed %v created %v deleted %v", g.ClosedByRun(), g.CreatedByRun(), rig.deleted)
				}
			})
		}
	}
}

func TestLateUnstartedChildIsSweptAndListedFirst(t *testing.T) {
	g := newGraph(t, body)
	g.Seed(
		bd.Bead{ID: "late", Kind: contract.KindCritique, Title: "Defect", Status: "open", Parent: "cp"},
		bd.Bead{ID: "lnd", Kind: contract.KindLanding, Title: "Landing", Status: "open", Parent: "cp"},
	)
	if _, err := Offshoot((&gitRig{}).seams(), "r"); err != nil {
		t.Fatal(err)
	}
	late := g.Bead("late")
	if late.Status != "closed" || late.CloseReason != "obsolete: container landed; carried by r" {
		t.Fatalf("late = %s %q", late.Status, late.CloseReason)
	}
	if g.Bead("lnd").Status != "open" {
		t.Error("the Landing was swept")
	}
	if d := g.CreatedByRun()[0].Description; !strings.Contains(d, "Child: late critique Defect") {
		t.Fatalf("not listed:\n%s", d)
	}
}

func TestPausedUnassignedChildHoldsTheRemnantUnswept(t *testing.T) {
	g := newGraph(t, body)
	g.Seed(bd.Bead{ID: "paused", Kind: contract.KindBuild, Title: "Paused", Status: "open", Parent: "cp", Labels: []string{"paused:integrate-conflict"}})
	if _, err := Offshoot((&gitRig{}).seams(), "r"); err == nil {
		t.Fatal("not refused")
	}
	if len(g.ClosedByRun()) != 0 {
		t.Fatalf("swept %v", g.ClosedByRun())
	}
}

func TestRunningLateChildRefusesTheExitAndGainsTheHold(t *testing.T) {
	for exit, run := range exits {
		t.Run(exit, func(t *testing.T) {
			g := newGraph(t, body)
			g.Seed(bd.Bead{ID: "run", Kind: contract.KindBuild, Title: "Running", Status: "in_progress", Parent: "cp"})
			rig := &gitRig{branches: map[string]bool{"checkpoint/cp": true}}
			_, err := run(rig.seams(), "r")
			if err == nil || !strings.Contains(err.Error(), "blocked by Running") {
				t.Fatalf("err %v", err)
			}
			if !slices.Equal(g.Bead("r").BlockedBy, []string{"run"}) {
				t.Fatalf("blocked by %v", g.Bead("r").BlockedBy)
			}
			if len(rig.deleted)+len(g.CreatedByRun())+len(g.ClosedByRun()) != 0 {
				t.Fatal("acted")
			}
		})
	}
}

// A pivot raised on the landed Checkpoint after the Remnant was filed gains the hold
// fileRemnant gives its early pivots, and refuses every exit until it is resolved.
func TestOpenPivotRefusesEveryExitAndGainsTheHold(t *testing.T) {
	for exit, run := range exits {
		t.Run(exit, func(t *testing.T) {
			g := newGraph(t, body)
			g.Seed(bd.Bead{ID: "pv", Kind: contract.KindPivot, Title: "FR 3 is wrong", Status: "open"})
			g.Mutate("cp", func(b *bd.Bead) { b.BlockedBy = []string{"pv"} })
			rig := &gitRig{branches: map[string]bool{"checkpoint/cp": true}}
			_, err := run(rig.seams(), "r")
			if err == nil || !strings.Contains(err.Error(), "blocked by FR 3 is wrong") {
				t.Fatalf("err %v", err)
			}
			if !slices.Equal(g.Bead("r").BlockedBy, []string{"pv"}) {
				t.Fatalf("blocked by %v", g.Bead("r").BlockedBy)
			}
			if len(rig.deleted)+len(g.CreatedByRun())+len(g.ClosedByRun()) != 0 {
				t.Fatal("acted")
			}
		})
	}
}

func TestSweptChildWithAKeptBranchListsItsKeptLineFirstAndDropDeletesIt(t *testing.T) {
	g := newGraph(t, body)
	g.Seed(bd.Bead{ID: "late", Kind: contract.KindBuild, Title: "Do", Status: "open", Parent: "cp"})
	rig := &gitRig{kept: map[string]string{"late": "Kept: effort/late c9..h9"}, branches: map[string]bool{"effort/late": true, "refs/mugicrew/cut/late": true}}
	if _, err := Drop(rig.seams(), "r"); err != nil {
		t.Fatal(err)
	}
	if d := g.Bead("r").Description; !strings.Contains(d, "Kept: effort/late c9..h9\nChild: late build Do") {
		t.Fatalf("Kept: not listed before Child:\n%s", d)
	}
	if !slices.Contains(rig.deleted, "effort/late") {
		t.Fatalf("deleted %v lacks effort/late", rig.deleted)
	}
}

func TestOffshootRerunAfterAFailedCloseReusesTheSignal(t *testing.T) {
	g := newGraph(t, body)
	rig := &gitRig{}
	g.FailOn("Close", "e1", errors.New("bd down"))
	if _, err := Offshoot(rig.seams(), "r"); err == nil {
		t.Fatal("first run should fail")
	}
	g.Heal("Close", "e1")
	res, err := Offshoot(rig.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	made := g.CreatedByRun()
	if len(made) != 1 || res.Signal != made[0].ID || g.Bead("r").CloseReason != "offshoot: "+made[0].ID {
		t.Fatalf("created %v res %+v close %q", made, res, g.Bead("r").CloseReason)
	}
}

// A respin Draft a crashed respin left is stranded once its Remnant closes by another
// exit, so drop and offshoot refuse while one exists and name respin as the way out.
func TestDropAndOffshootRefuseWhileARespinDraftExists(t *testing.T) {
	for exit, run := range exits {
		t.Run(exit, func(t *testing.T) {
			g := newGraph(t, body)
			g.Seed(bdtest.Draft("test", bd.Bead{ID: "rsp", Kind: contract.KindCheckpoint, Title: "Cp respun", CausedBy: "r"}))
			rig := &gitRig{branches: map[string]bool{"checkpoint/cp": true}}
			_, err := run(rig.seams(), "r")
			if err == nil || !strings.Contains(err.Error(), "respin") {
				t.Fatalf("err = %v, want a refusal naming respin", err)
			}
			if len(g.ClosedByRun())+len(g.CreatedByRun())+len(rig.deleted) != 0 || g.Bead("r").Description != body {
				t.Errorf("refused exit had effects: closed %v created %v deleted %v", g.ClosedByRun(), g.CreatedByRun(), rig.deleted)
			}
		})
	}
}

// ChildLines puts the Kept: line before the Child: line, and leaves it out when empty.
func TestChildLinesPutsKeptBeforeChild(t *testing.T) {
	k := bd.Bead{ID: "mc-a", Kind: "build", Title: "T"}
	kept := func(bd.Bead) (string, error) { return "Kept: effort/mc-a c1..h1", nil }
	got, err := ChildLines(k, "r", kept)
	if err != nil || len(got) != 2 || got[0] != "Kept: effort/mc-a c1..h1" || got[1] != ChildLine(k, "r") {
		t.Fatalf("ChildLines = %q, %v", got, err)
	}
	got, err = ChildLines(k, "r", func(bd.Bead) (string, error) { return "", nil })
	if err != nil || len(got) != 1 || got[0] != ChildLine(k, "r") {
		t.Fatalf("empty kept: ChildLines = %q, %v", got, err)
	}
}

// A Chart's Remnant is a child of its Chart and never counts among the Chart's own
// stranded children; a Chart's open Approval is stranded work even with an MR: line,
// where a Checkpoint's is closeLanded's to un-draft (ADR 0434 point 1).
func TestStrandedChildrenSkipsRemnantAndApprovalSkipIsCheckpointOnly(t *testing.T) {
	kids := []bd.Bead{
		{ID: "rem", Kind: contract.KindRemnant, Status: "open"},
		{ID: "land", Kind: contract.KindLanding, Status: "open"},
		{ID: "ap", Kind: contract.KindApproval, Status: "open", Description: "MR: !7"},
		{ID: "b", Kind: contract.KindBuild, Status: "open"},
	}
	open := func(string) ([]bd.Bead, error) { return slices.Clone(kids), nil }
	ids := func(bs []bd.Bead) []string {
		var out []string
		for _, b := range bs {
			out = append(out, b.ID)
		}
		return out
	}
	got, err := StrandedChildren(open, bd.Bead{ID: "ch", Kind: contract.KindChart})
	if err != nil || !slices.Equal(ids(got), []string{"ap", "b"}) {
		t.Errorf("chart: %v, %v", ids(got), err)
	}
	got, err = StrandedChildren(open, bd.Bead{ID: "cp", Kind: contract.KindCheckpoint})
	if err != nil || !slices.Equal(ids(got), []string{"b"}) {
		t.Errorf("checkpoint: %v, %v", ids(got), err)
	}
}

// chartGraph is a Remnant whose landed container is a Chart (its parent), with its stranded
// range read through a fake git.
func chartGraph(t *testing.T, work git.StrandedWork) (*bdtest.Fake, *gitRig) {
	g := bdtest.New(t,
		bd.Bead{ID: "r", Title: "Remnant of Cp", Kind: contract.KindRemnant, Status: "open", Parent: "cp",
			Description: "Remnant of ch, which a Forge merge landed at s1.\nLanded-tip: abc\nStranded: abc..def\nKept: effort/k1 c1..h1\nChild: k1 build Do"},
		bd.Bead{ID: "e1", Kind: contract.KindErrand, Status: "open"},
		bd.Bead{ID: "cp", Title: "Cp", Kind: contract.KindChart, Status: "open"},
		bd.Bead{ID: "b1", Title: "Do it", Kind: contract.KindBuild},
	)
	rig := &gitRig{stranded: func(tip, head string) (git.StrandedWork, error) {
		if tip != "abc" || head != "def" {
			return git.StrandedWork{}, errors.New("read the wrong range " + tip + ".." + head)
		}
		return work, nil
	}}
	return g, rig
}

func TestChartDropRecordsTheStrandedWorkThenDeletesOnlyItsRefs(t *testing.T) {
	g, rig := chartGraph(t, chartWork)
	rig.branches = map[string]bool{"chart/cp": true, "checkpoint/cp": true, "effort/k1": true, "prototype/cp": true}
	rig.onDelete = func(n string) {
		if !strings.Contains(g.Bead("r").Description, "Stranded-bead: b1 build Do it") {
			t.Errorf("%s deleted before the stranded lines were written", n)
		}
	}
	if _, err := Drop(rig.seams(), "r"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"chart/cp", "effort/k1"}; !slices.Equal(rig.deleted, want) {
		t.Errorf("deleted %v want %v", rig.deleted, want)
	}
	rem := g.Bead("r")
	rb := bd.ParseRemnantBody(rem.Description)
	if !slices.Equal(rb.StrandedBeads(), []string{"b1 build Do it"}) || !slices.Equal(rb.StrandedPaths(), []string{"docs/a.md"}) {
		t.Errorf("body %q", rem.Description)
	}
	if closed := g.ClosedByRun(); len(closed) != 1 || closed[0].ID != "r" || rem.CloseReason != "dropped" {
		t.Errorf("closed %v, remnant reason %q", closed, rem.CloseReason)
	}
}

func TestChartOffshootFilesOneSignalKeepsRefsAndRecordsTheWork(t *testing.T) {
	g, rig := chartGraph(t, chartWork)
	rig.branches = map[string]bool{"chart/cp": true, "effort/k1": true}
	res, err := Offshoot(rig.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	made := g.CreatedByRun()
	if len(rig.deleted) != 0 || len(made) != 1 || res.Signal != made[0].ID || g.Bead("r").CloseReason != "offshoot: "+made[0].ID {
		t.Fatalf("deleted %v created %v res %+v", rig.deleted, made, res)
	}
	for _, want := range []string{"Stranded bead: b1 build Do it", "Stranded path: docs/a.md"} {
		if !strings.Contains(made[0].Description, want) {
			t.Errorf("signal lacks %q:\n%s", want, made[0].Description)
		}
	}
	// a re-run after a crash that left the Remnant open reuses the Signal and appends no line twice
	g.Mutate("r", func(b *bd.Bead) { b.Status, b.CloseReason = "open", "" })
	if _, err := Offshoot(rig.seams(), "r"); err != nil {
		t.Fatal(err)
	}
	if n := len(g.CreatedByRun()); n != 1 || strings.Count(g.Bead("r").Description, "Stranded-path: docs/a.md") != 1 {
		t.Errorf("re-run filed %d, body %q", n, g.Bead("r").Description)
	}
}

func TestChartExitWithTheTipGoneRecordsOneUnknownLine(t *testing.T) {
	g, rig := chartGraph(t, git.StrandedWork{})
	if _, err := Offshoot(rig.seams(), "r"); err != nil {
		t.Fatal(err)
	}
	rb := bd.ParseRemnantBody(g.Bead("r").Description)
	if rb.StrandedUnknown() == "" || len(rb.StrandedBeads())+len(rb.StrandedPaths()) != 0 {
		t.Errorf("body %q", g.Bead("r").Description)
	}
}

func TestChartExitsRefuseWhileABlockerFreezesTheChartOrAChildRuns(t *testing.T) {
	for exit, run := range exits {
		t.Run(exit+"/frozen", func(t *testing.T) {
			g, rig := chartGraph(t, chartWork)
			rig.branches = map[string]bool{"chart/cp": true}
			g.Seed(bd.Bead{ID: "e", Title: "Gate", Kind: contract.KindErrand, Status: "open"})
			g.Mutate("cp", func(b *bd.Bead) { b.BlockedBy = []string{"e"} })
			before := g.Bead("r").Description
			if _, err := run(rig.seams(), "r"); err == nil || !strings.Contains(err.Error(), "frozen") {
				t.Errorf("err = %v, want a frozen refusal", err)
			}
			if len(rig.deleted)+len(g.CreatedByRun())+len(g.ClosedByRun()) != 0 || g.Bead("r").Description != before {
				t.Error("a refusal wrote")
			}
		})
		t.Run(exit+"/running", func(t *testing.T) {
			g, rig := chartGraph(t, chartWork)
			g.Seed(bd.Bead{ID: "run", Title: "Running", Kind: contract.KindBuild, Status: "in_progress", Parent: "cp"})
			before := g.Bead("r").Description
			if _, err := run(rig.seams(), "r"); err == nil || g.Bead("r").Description != before || len(g.ClosedByRun()) != 0 {
				t.Errorf("a running child did not hold the exit: %v closed %v", err, g.ClosedByRun())
			}
		})
	}
}

var chartWork = git.StrandedWork{Known: true, Beads: []git.StrandedBead{{Kind: "build", ID: "b1"}}, Paths: []string{"docs/a.md"}}

// Drop closes a before-land Errand obsolete but leaves an after-build Errand open and
// lists it as released.
func TestDropReleasesAnAfterBuildErrand(t *testing.T) {
	g := newGraph(t, body+"\n"+bd.FormatAfterBuildErrand("e2", "Walk it"))
	g.Seed(bd.Bead{ID: "e2", Kind: contract.KindErrand, Title: "Walk it", Status: "open"})
	res, err := Drop((&gitRig{}).seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	if s := g.Bead("e2").Status; s != "open" {
		t.Errorf("e2 status %q, want open", s)
	}
	if !slices.Equal(res.Released, []string{"e2"}) {
		t.Errorf("released %v, want [e2]", res.Released)
	}
	if !slices.Equal(res.Errands, []string{"e1"}) {
		t.Errorf("closed %v, want [e1]", res.Errands)
	}
	if g.Bead("e1").CloseReason != "obsolete: dropped by r" {
		t.Errorf("e1 close %q", g.Bead("e1").CloseReason)
	}
}

// Offshoot blocks an after-build Errand by the Signal and still closes the before-land one.
func TestOffshootBlocksAnAfterBuildErrandBySignal(t *testing.T) {
	g := newGraph(t, body+"\n"+bd.FormatAfterBuildErrand("e2", "Walk it"))
	g.Seed(bd.Bead{ID: "e2", Kind: contract.KindErrand, Title: "Walk it", Status: "open"})
	res, err := Offshoot((&gitRig{}).seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	e := g.Bead("e2")
	if e.Status != "open" {
		t.Errorf("e2 status %q, want open", e.Status)
	}
	if !slices.Equal(e.BlockedBy, []string{res.Signal}) {
		t.Errorf("e2 blocked by %v, want [%s]", e.BlockedBy, res.Signal)
	}
	if g.Bead("e1").CloseReason != "obsolete: offshoot by r" {
		t.Errorf("e1 close %q", g.Bead("e1").CloseReason)
	}
}

// Drop records a remnant.drop event naming the closed before-land Errands and, under a
// separate key, the released after-build ones.
func TestDropEventNamesClosedAndReleasedErrandsSeparately(t *testing.T) {
	evs := eventlogtest.Capture(t)
	g := newGraph(t, body+"\n"+bd.FormatAfterBuildErrand("e2", "Walk it"))
	g.Seed(bd.Bead{ID: "e2", Kind: contract.KindErrand, Title: "Walk it", Status: "open"})
	if _, err := Drop((&gitRig{}).seams(), "r"); err != nil {
		t.Fatal(err)
	}
	var got *eventlogtest.Event
	for i, e := range *evs {
		if e.Name == "remnant.drop" {
			got = &(*evs)[i]
		}
	}
	if got == nil {
		t.Fatalf("no remnant.drop event: %v", eventlogtest.Names(*evs))
	}
	if !slices.Equal(got.Attrs["errands"].([]string), []string{"e1"}) || !slices.Equal(got.Attrs["released"].([]string), []string{"e2"}) {
		t.Errorf("attrs = %v", got.Attrs)
	}
}

// A Build running when the Remnant was filed but unstarted at the exit is force-closed by
// the exit's own sweep: the Errand it blocks is held on the Remnant first, so drop names it
// released and offshoot blocks it by the Signal, never a silent release.
func TestExitHoldsAnErrandBlockedByALateUnstartedBuildBeforeItsSweep(t *testing.T) {
	seed := func(g *bdtest.Fake) {
		g.Seed(
			bd.Bead{ID: "b2", Title: "Late", Kind: contract.KindBuild, Status: "open", Parent: "cp"},
			bd.Bead{ID: "e2", Kind: contract.KindErrand, Title: "Walk it", Status: "open", BlockedBy: []string{"b2"}},
		)
	}
	t.Run("drop", func(t *testing.T) {
		g := newGraph(t, body)
		seed(g)
		res, err := Drop((&gitRig{}).seams(), "r")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(res.Released, []string{"e2"}) {
			t.Errorf("released %v, want [e2]", res.Released)
		}
		if s := g.Bead("e2").Status; s != "open" {
			t.Errorf("e2 status %q, want open", s)
		}
		if !strings.Contains(g.Bead("r").Description, bd.FormatAfterBuildErrand("e2", "Walk it")) {
			t.Errorf("remnant lacks the after-build line:\n%s", g.Bead("r").Description)
		}
	})
	t.Run("offshoot", func(t *testing.T) {
		g := newGraph(t, body)
		seed(g)
		res, err := Offshoot((&gitRig{}).seams(), "r")
		if err != nil {
			t.Fatal(err)
		}
		if e := g.Bead("e2"); e.Status != "open" || !slices.Contains(e.BlockedBy, res.Signal) {
			t.Errorf("e2 = %+v, want open and blocked by %s", e, res.Signal)
		}
	})
}

// Offshoot and drop change no binding: the label keeps pointing at the stranded Checkpoint.
func TestOffshootAndDropLeaveABoundErrandsBinding(t *testing.T) {
	for name, run := range map[string]func(*bdtest.Fake) error{
		"offshoot": func(*bdtest.Fake) error { _, err := Offshoot((&gitRig{}).seams(), "r"); return err },
		"drop":     func(*bdtest.Fake) error { _, err := Drop((&gitRig{}).seams(), "r"); return err },
	} {
		t.Run(name, func(t *testing.T) {
			g := newGraph(t, body)
			g.Seed(bd.Bead{ID: "e9", Kind: contract.KindErrand, Title: "Bound", Status: "open", Labels: []string{"checkpoint:cp"}})
			if err := run(g); err != nil {
				t.Fatal(err)
			}
			if got := g.Bead("e9").Labels; !slices.Equal(got, []string{"checkpoint:cp"}) {
				t.Errorf("labels %v, want [checkpoint:cp]", got)
			}
		})
	}
}
