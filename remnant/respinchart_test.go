package remnant

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/nami"
)

const chartRemnantBody = "Remnant of ch, which a Forge merge landed at sq1.\nLanded-tip: tip1\nStranded: tip1..head1"

const landedChartBody = "## Destination\n- build it\nAnchor: abc123\nRate limited: logged\n\n## Notes\n- n\n\n## Decisions-so-far\n- d\n\n## Out-of-scope\n- x"

// chartGit scripts the Chart respin's extra git seams on top of the Checkpoint respin's: the
// prototype ref copy and the respin branch's head. Every bd field stays the production helper.
type chartGit struct {
	*respinGit
	copied   [][2]string
	head     string
	afterCut func() // runs when the branch is cut: the graph as a later reader finds it
}

func newChartGit() *chartGit { return &chartGit{respinGit: newRespinGit(), head: "main1"} }

func (c *chartGit) seams() RespinSeams {
	s := c.respinGit.seams()
	cut := s.Cut
	s.Cut = func(name, base string) (bool, error) {
		ok, err := cut(name, base)
		if err == nil && c.afterCut != nil {
			c.afterCut()
		}
		return ok, err
	}
	s.CopyRef = func(src, dst string) error { c.copied = append(c.copied, [2]string{src, dst}); return nil }
	s.Head = func(b string) (string, error) {
		if !strings.HasPrefix(b, "chart/") {
			return "", errors.New("head of " + b)
		}
		return c.head, nil
	}
	s.MergeBase = func(a, b string) (string, error) { return "mb1", nil }
	return s
}

// chartRespinGraph seeds the Remnant r (claimed, as a Remnant session holds it) of the
// landed Chart cp under the Initiative init1, plus the given beads.
func chartRespinGraph(t testing.TB, remBody string, more ...bd.Bead) *bdtest.Fake {
	beads := []bd.Bead{
		bdtest.Claimed(bd.Bead{ID: "r", Title: "Remnant of Cp", Kind: contract.KindRemnant, Description: remBody, Parent: "cp"}), // a Chart's Remnant is its child
		{ID: "cp", Title: "Cp", Kind: contract.KindChart, Status: "open", Container: true, Description: landedChartBody, Parent: "init1"},
		{ID: "init1", Title: "Init", Kind: contract.KindInitiative, Status: "open", Container: true},
	}
	return bdtest.New(t, append(beads, more...)...)
}

func hasLabel(b bd.Bead, l string) bool { return slices.Contains(b.Labels, l) }

func TestChartRespinCutsAChartFromMainlineAndRetiresTheLandedOne(t *testing.T) {
	g := chartRespinGraph(t, chartRemnantBody,
		bd.Bead{ID: "bk", Title: "Later", Kind: contract.KindErrand, Status: "open"},
		bd.Bead{ID: "dep", Title: "After Cp", Kind: contract.KindChart, Status: "open", BlockedBy: []string{"cp"}})
	cg := newChartGit()
	// the later blocker lands while the respin is being cut, so the second read of the Chart's blockers sees it
	cg.afterCut = func() {
		if err := g.AddEdge("cp", "bk", "blocks"); err != nil {
			t.Error(err)
		}
	}
	res, err := Respin(cg.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	nw := res.Checkpoint
	if res.Title != "Cp" || len(res.Refiled) != 0 {
		t.Fatalf("res %+v", res)
	}
	c := respinOfRun(t, g)
	if c.ID != nw || c.Kind != contract.KindChart || c.Title != "Cp" || c.Parent != "init1" {
		t.Fatalf("respin %+v", c)
	}
	want := "## Destination\n- build it\n\n## Notes\n- n\n" +
		"- Respin of Cp, which a Forge merge landed at sq1; Remnant r; Landed-tip tip1; Stranded tip1..head1.\n\n## Decisions-so-far\n- d\n\n## Out-of-scope\n- x"
	if c.Description != want {
		t.Errorf("body:\n%s\nwant:\n%s", c.Description, want)
	}
	if strings.Contains(c.Description, "Spec:") || strings.Contains(c.Description, "Anchor:") {
		t.Errorf("body keeps Anchor/Spec: %s", c.Description)
	}
	if got := g.Bead(nw); got.Status != "open" || !hasLabel(got, contract.LabelDefogged) {
		t.Errorf("respin after the publish: status %q labels %v", got.Status, got.Labels)
	}
	if cg.cut["chart/"+nw] != "seed1" || len(cg.seeds) != 1 {
		t.Errorf("cut %v seeds %v", cg.cut, cg.seeds)
	}
	if len(membersOf(g, nw)) != 0 {
		t.Errorf("a clean Chart replay filed members: %v", membersOf(g, nw))
	}
	if got := g.Bead(nw).BlockedBy; !slices.Equal(got, []string{"bk"}) {
		t.Errorf("blocker edges %v", got)
	}
	if want := [][2]string{{"refs/mugicrew/prototypes/cp", "refs/mugicrew/prototypes/" + nw}}; !slices.Equal(cg.copied, want) {
		t.Errorf("proto ref copy %v", cg.copied)
	}
	if got := g.Bead("dep").BlockedBy; !slices.Contains(got, nw) {
		t.Errorf("order not carried onto the respin: %v", got)
	}
	if r, c := g.Bead("r"), g.Bead("cp"); r.CloseReason != "respun: "+nw || c.CloseReason != "respun: "+nw || c.Status != "closed" {
		t.Errorf("remnant %q landed %q/%q", r.CloseReason, c.Status, c.CloseReason)
	}
	if got := supersededBy(t, "cp"); got != nw {
		t.Errorf("landed Chart superseded by %q", got)
	}
}

func TestChartRespinWaitsOnAnUnclosedRenumberWithNoSideEffects(t *testing.T) {
	g := chartRespinGraph(t, chartRemnantBody,
		bd.Bead{ID: "rn", Title: "Renumber", Kind: contract.KindCheckpoint, Status: "open", CausedBy: "cp"},
		bd.Bead{ID: "k", Kind: contract.KindGrilling, Status: "open", Parent: "cp"})
	if _, err := Respin(newChartGit().seams(), "r"); err == nil || !strings.Contains(err.Error(), "waits on Renumber") {
		t.Fatalf("err %v", err)
	}
	if len(g.CreatedByRun())+len(g.ClosedByRun()) != 0 || g.Bead("k").Status != "open" || g.Bead("r").CloseReason != "" {
		t.Errorf("a refusal touched the graph: created %v closed %v", g.CreatedByRun(), g.ClosedByRun())
	}
}

func TestChartRespinRerunAfterACrashConvergesOnOneRespinChart(t *testing.T) {
	g := chartRespinGraph(t, chartRemnantBody)
	cg := newChartGit()
	boom := errors.New("boom")
	g.FailOn("Batch", "r", boom) // the publish fails: the Draft and the Remnant stay open
	if _, err := Respin(cg.seams(), "r"); !errors.Is(err, boom) {
		t.Fatalf("err %v", err)
	}
	c := respinOfRun(t, g)
	if g.Bead(c.ID).Status != "deferred" || g.Bead("r").Status == "closed" || g.Bead("cp").Status == "closed" {
		t.Fatalf("crash left respin %q remnant %q landed %q", g.Bead(c.ID).Status, g.Bead("r").Status, g.Bead("cp").Status)
	}
	g.Heal("Batch", "r")
	res, err := Respin(cg.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	if res.Checkpoint != c.ID || len(cg.seeds) != 1 || g.Bead(c.ID).Status != "open" || g.Bead("r").CloseReason != "respun: "+c.ID || g.Bead("cp").CloseReason != "respun: "+c.ID {
		t.Errorf("res %+v seeds %d respin %q remnant %q landed %q", res, len(cg.seeds), g.Bead(c.ID).Status, g.Bead("r").CloseReason, g.Bead("cp").CloseReason)
	}
	for _, b := range g.CreatedByRun() {
		if b.Container && b.ID != c.ID {
			t.Errorf("a second respin container %s", b.ID)
		}
	}
}

func TestChartRespinWithAConflictingReplayCutsEmptyAndFilesAChartConflict(t *testing.T) {
	g, cg := refileGraph(t, map[string]bd.Bead{"g1": {Kind: contract.KindGrilling, Description: "Q?"}})
	cg.replay = git.Replay{Conflicts: []string{"a.md"}}
	res, err := Respin(cg.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	nw := res.Checkpoint
	if cg.cut["chart/"+nw] != "main1" || len(cg.seeds) != 0 {
		t.Fatalf("cut %v seeds %v", cg.cut, cg.seeds)
	}
	if res.Conflict != "Replay of stranded work of Cp" {
		t.Fatalf("res %+v", res)
	}
	conflict := ""
	for _, m := range membersOf(g, nw) {
		if m.Kind == contract.KindConflict {
			t.Fatalf("a Chart's replay filed a Franky conflict: %v", m)
		}
		if m.Kind != contract.KindChartConflict {
			continue
		}
		if conflict != "" {
			t.Fatalf("two replay chart-conflicts: %v", membersOf(g, nw))
		}
		conflict = m.ID
		for _, want := range []string{"branch: chart/" + nw, "Base: main1", "Tip: head1", "Replay-from: tip1", "variant: replay",
			"Seed-subject: replay: stranded work of Cp", "Seed-trailer: Replayed: tip1..head1", "Seed-trailer: Remnant: r", "Nami"} {
			if !strings.Contains(m.Description, want) {
				t.Errorf("body lacks %q:\n%s", want, m.Description)
			}
		}
		if strings.Contains(m.Description, "Franky") {
			t.Errorf("a Chart's replay body names Franky:\n%s", m.Description)
		}
	}
	if conflict == "" || len(res.Refiled) != 1 {
		t.Fatalf("conflict %q refiled %v", conflict, res.Refiled)
	}
	for _, id := range res.Refiled {
		if !slices.Contains(g.Bead(id).BlockedBy, conflict) {
			t.Errorf("member %s not blocked by the replay chart-conflict: %v", id, g.Bead(id).BlockedBy)
		}
	}
}

func TestChartRespinRerunCutsAtTheExistingReplayChartConflictsBase(t *testing.T) {
	g, cg := refileGraph(t, map[string]bd.Bead{"g1": {Kind: contract.KindGrilling, Description: "Q?"}})
	cg.replay = git.Replay{Conflicts: []string{"a.md"}}
	// a first run filed the respin and its chart-conflict at main1, then crashed before the cut
	g.Seed(
		bdtest.Draft("r", bd.Bead{ID: "new1", Kind: contract.KindChart, Title: "Cp", Container: true, CausedBy: "r", Parent: "init1"}),
		bd.Bead{ID: "m9", Kind: contract.KindChartConflict, Status: "open", Parent: "new1",
			Description: nami.ReplayChartConflictBody("r", "Cp", "new1", nami.ReplayRange{Mainline: "main1", Tip: "tip1", Head: "head1"})},
	)
	cg.mainline = "main2"
	s := cg.seams()
	s.Replay = func(tip, m, head string) (git.Replay, error) {
		t.Errorf("replayed against %s although the chart-conflict is already filed", m)
		return git.Replay{}, nil
	}
	if _, err := Respin(s, "r"); err != nil {
		t.Fatal(err)
	}
	if got := cg.cut["chart/new1"]; got != "main1" {
		t.Errorf("cut at %q, want the chart-conflict's Base main1", got)
	}
	n := 0
	for _, m := range membersOf(g, "new1") {
		if m.Kind == contract.KindChartConflict {
			n++
		}
	}
	if n != 0 { // m9 predates the run; none is filed again
		t.Errorf("%d replay chart-conflicts filed by the re-run", n)
	}
}

func TestExitsRefuseWhileAChartRespinDraftExists(t *testing.T) {
	g, rig := chartGraph(t, chartWork)
	g.Seed(bdtest.Draft("r", bd.Bead{ID: "new1", Kind: contract.KindChart, Title: "Cp", Container: true, CausedBy: "r"}))
	for name, err := range map[string]error{
		"drop":     errOf(Drop(rig.seams(), "r")),
		"offshoot": errOf(Offshoot(rig.seams(), "r")),
	} {
		if err == nil || !strings.Contains(err.Error(), "respin") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func errOf(_ Result, err error) error { return err }

// refileGraph is a Chart respin over a Remnant listing the given children, each already
// closed obsolete onto the Remnant.
func refileGraph(t testing.TB, children map[string]bd.Bead, kept ...string) (*bdtest.Fake, *chartGit) {
	body := chartRemnantBody
	var beads []bd.Bead
	for id, b := range children {
		b.ID = id
		if b.Title == "" {
			b.Title = "T" + id
		}
		b.Status = "closed"
		beads = append(beads, b)
		body += "\nChild: " + id + " " + string(b.Kind) + " " + b.Title + " — obsolete: x"
	}
	for _, k := range kept {
		body += "\nKept: effort/" + k + " c..h"
	}
	return chartRespinGraph(t, body, beads...), newChartGit()
}

func TestChartRespinRefilesGrillingResearchAndPrototypeAndLeavesTheRestClosed(t *testing.T) {
	g, cg := refileGraph(t, map[string]bd.Bead{
		"g1":  {Kind: contract.KindGrilling, Description: "Q?"},
		"r1":  {Kind: contract.KindResearch, Description: "look"},
		"p1":  {Kind: contract.KindPrototype, Description: "try"},
		"e1":  {Kind: contract.KindGrilling, Description: "esc", DiscoveredFrom: []string{"cf1"}},
		"cf1": {Kind: contract.KindChartConflict},
		"a1":  {Kind: contract.KindApproval},
		"fr":  {Kind: contract.KindReview},
		"sv":  {Kind: contract.KindSurvey},
		"b1":  {Kind: contract.KindBuild},
	})
	res, err := Respin(cg.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Refiled) != 3 {
		t.Fatalf("refiled %v", res.Refiled)
	}
	for _, id := range []string{"g1", "r1", "p1"} {
		old := g.Bead(id)
		m := g.Bead(supersededBy(t, id))
		if m.ID == "" || m.Kind != old.Kind || m.Title != "T"+id || m.Description != old.Description {
			t.Errorf("%s re-filed as %+v", id, m)
		}
	}
	for _, id := range []string{"e1", "cf1", "a1", "fr", "sv", "b1"} {
		if supersededBy(t, id) != "" {
			t.Errorf("%s was re-filed", id)
		}
	}
	if hasLabel(g.Bead(res.Checkpoint), contract.LabelDefogged) {
		t.Errorf("a respin Chart with open defog members was stamped")
	}
}

func TestChartRespinWithNoRefiledMemberIsStamped(t *testing.T) {
	g, cg := refileGraph(t, map[string]bd.Bead{"e1": {Kind: contract.KindGrilling, DiscoveredFrom: []string{"cf1"}}, "cf1": {Kind: contract.KindChartConflict}})
	res, err := Respin(cg.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	if !hasLabel(g.Bead(res.Checkpoint), contract.LabelDefogged) {
		t.Errorf("labels %v", g.Bead(res.Checkpoint).Labels)
	}
}

func TestChartRespinBodyDropsOnlyTheDecisionsLinesCitingARefiledBead(t *testing.T) {
	g, cg := refileGraph(t, map[string]bd.Bead{"g1": {Kind: contract.KindGrilling}})
	g.Mutate("cp", func(b *bd.Bead) {
		b.Description = "## Destination\nbuild g10 it\n## Decisions-so-far\n- g1: settled\n- g10: keep (docs/a.md)\n- other (g1).\n## Notes\nsee g1"
	})
	if _, err := Respin(cg.seams(), "r"); err != nil {
		t.Fatal(err)
	}
	b := respinOfRun(t, g).Description
	if strings.Contains(b, "- g1: settled") || strings.Contains(b, "other (g1)") {
		t.Errorf("citing lines kept:\n%s", b)
	}
	for _, want := range []string{"build g10 it", "- g10: keep", "see g1"} {
		if !strings.Contains(b, want) {
			t.Errorf("body lost %q:\n%s", want, b)
		}
	}
}

func TestChartRespinAdoptsAFinishedGrillingsBranchAndCopiesItsNotes(t *testing.T) {
	g, cg := refileGraph(t, map[string]bd.Bead{"g1": {Kind: contract.KindGrilling, Title: "Why", Description: "Q?", Notes: "found it\nSource: !4 d1 n1\nsee a.md"}}, "g1")
	s := cg.seams()
	if _, err := Respin(s, "r"); err != nil {
		t.Fatal(err)
	}
	m := supersededBy(t, "g1")
	if want := [][2]string{{"g1", m}}; !slices.Equal(cg.adopted, want) {
		t.Fatalf("adopted %v want %v", cg.adopted, want)
	}
	if want := "Adopted: effort/g1 (work of Why, finished; integrate and close)"; !strings.Contains(g.Bead(m).Description, want) {
		t.Errorf("body %q lacks %q", g.Bead(m).Description, want)
	}
	if want := "found it\nsee a.md"; g.Bead(m).Notes != want {
		t.Errorf("notes %q, want %q", g.Bead(m).Notes, want)
	}
	// a re-run after a crash files, adopts and copies nothing twice
	g.Mutate("r", func(b *bd.Bead) { b.Status, b.CloseReason = "in_progress", "" })
	g.Mutate("cp", func(b *bd.Bead) { b.Status, b.CloseReason = "open", "" })
	if _, err := Respin(s, "r"); err != nil {
		t.Fatal(err)
	}
	if n := len(membersOf(g, g.Bead(m).Parent)); n != 1 || len(cg.adopted) != 1 || strings.Count(g.Bead(m).Description, "Adopted:") != 1 || g.Bead(m).Notes != "found it\nsee a.md" {
		t.Errorf("rerun: members %d adopted %d body %q notes %q", n, len(cg.adopted), g.Bead(m).Description, g.Bead(m).Notes)
	}
}

// The notes copy runs under the Remnant's claim (ADR 0469 §3, row 22): the fake refuses the
// write of a session that does not hold it.
func TestChartRespinNotesCopyIsRefusedWithoutTheRemnantsClaim(t *testing.T) {
	q := &quietTB{TB: t}
	g := chartRespinGraph(q, chartRemnantBody,
		bd.Bead{ID: "g1", Kind: contract.KindGrilling, Status: "closed", Notes: "keep"},
		bd.Bead{ID: "g2", Kind: contract.KindGrilling, Status: "open"})
	g.Mutate("r", func(b *bd.Bead) { b.Status, b.Assignee = "open", "" })
	if err := copyNotes("r", "g1", "g2"); err == nil {
		t.Fatal("notes copied without the claim")
	}
	if len(q.errs) == 0 || !strings.Contains(q.errs[0], "the claim on r is not held") || g.Bead("g2").Notes != "" {
		t.Errorf("fake did not refuse on the claim: %v notes %q", q.errs, g.Bead("g2").Notes)
	}
}

func TestChartRespinRefilesASourceGrillingAsAPlainOneWithTheThreadQuoted(t *testing.T) {
	g, cg := refileGraph(t, map[string]bd.Bead{"g1": {Kind: contract.KindGrilling, Description: "Source: !4 d1 n1\nwhy this?"}})
	if _, err := Respin(cg.seams(), "r"); err != nil {
		t.Fatal(err)
	}
	got := g.Bead(supersededBy(t, "g1")).Description
	if _, ok := git.ParseLine(got, "Source:"); ok || strings.Contains(got, "Source:") || !strings.Contains(got, "why this?") {
		t.Errorf("body %q", got)
	}
}

func TestChartRefileAcceptsABlockerForEveryMember(t *testing.T) {
	g, cg := refileGraph(t, map[string]bd.Bead{"g1": {Kind: contract.KindGrilling}, "r1": {Kind: contract.KindResearch}})
	g.Seed(
		bdtest.Draft("r", bd.Bead{ID: "new1", Kind: contract.KindChart, Title: "Cp", Container: true, CausedBy: "r", Parent: "init1"}),
		bd.Bead{ID: "cfx", Kind: contract.KindChartConflict, Status: "open", Parent: "new1"})
	ids, err := refile(cg.seams(), g.Bead("r"), "new1", "cfx", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if !slices.Contains(g.Bead(id).BlockedBy, "cfx") {
			t.Errorf("%s not blocked: %v", id, g.Bead(id).BlockedBy)
		}
	}
	if len(ids) != 2 {
		t.Errorf("ids %v", ids)
	}
}

// chartSweepGraph is a conflicting-replay Chart respin whose landed Chart had a Renumber
// Checkpoint land one move.
func chartSweepGraph(t *testing.T) (*bdtest.Fake, *chartGit) {
	g, cg := refileGraph(t, map[string]bd.Bead{"g1": {Kind: contract.KindGrilling, Description: "Q?"}})
	cg.replay = git.Replay{Conflicts: []string{"a.md"}}
	g.Seed(bd.Bead{ID: "rn", Title: "Renumber", Kind: contract.KindCheckpoint, Status: "closed", CloseReason: "landed: rnsha", CausedBy: "cp"})
	cg.moves = map[string][]string{"rnsha": {"docs/adr/0405-a.md → docs/adr/0410-a.md"}}
	return g, cg // an empty cut: the head is the base
}

func TestChartRespinFilesOneSweepChartConflictBlockedByEveryOtherMember(t *testing.T) {
	g, cg := chartSweepGraph(t)
	s := cg.seams()
	res, err := Respin(s, "r")
	if err != nil {
		t.Fatal(err)
	}
	nw := res.Checkpoint
	sweep, replay := bd.Bead{}, bd.Bead{}
	for _, m := range membersOf(g, nw) {
		switch {
		case m.Kind == contract.KindChartConflict && strings.HasPrefix(m.Title, "Sweep references"):
			sweep = m
			for _, want := range []string{"variant: sweep", "branch: chart/" + nw, "Base: main1", "Tip: main1", "crew doc sequence-renumber.md", "step 5", "Move: docs/adr/0405-a.md → docs/adr/0410-a.md"} {
				if !strings.Contains(m.Description, want) {
					t.Errorf("sweep body lacks %q:\n%s", want, m.Description)
				}
			}
		case m.Kind == contract.KindChartConflict:
			replay = m
		case m.Kind == contract.KindBuild && strings.HasPrefix(m.Title, "Sweep references"):
			t.Errorf("a Chart respin filed the Checkpoint's sweep Build")
		}
	}
	if sweep.ID == "" || replay.ID == "" {
		t.Fatalf("sweep %q replay %q members %v", sweep.ID, replay.ID, membersOf(g, nw))
	}
	for _, m := range membersOf(g, nw) {
		if m.ID != sweep.ID && !slices.Contains(g.Bead(sweep.ID).BlockedBy, m.ID) {
			t.Errorf("sweep not blocked by %s: %v", m.ID, g.Bead(sweep.ID).BlockedBy)
		}
	}
	if slices.Contains(g.Bead(replay.ID).BlockedBy, sweep.ID) {
		t.Errorf("the replay waits on the sweep")
	}
	if hasLabel(g.Bead(nw), contract.LabelDefogged) {
		t.Errorf("stamped past the sweep")
	}
	n := len(membersOf(g, nw))
	g.Mutate("r", func(b *bd.Bead) { b.Status, b.CloseReason = "in_progress", "" })
	g.Mutate("cp", func(b *bd.Bead) { b.Status, b.CloseReason = "open", "" })
	if _, err := Respin(s, "r"); err != nil {
		t.Fatal(err)
	}
	if got := len(membersOf(g, nw)); got != n {
		t.Errorf("re-run filed a second sweep: %d -> %d", n, got)
	}
}

func TestChartRespinWithNoLandedMovesFilesNoSweep(t *testing.T) {
	g, cg := chartSweepGraph(t)
	g.Mutate("rn", func(b *bd.Bead) { b.CloseReason = "obsolete: x" }) // closed without landing
	res, err := Respin(cg.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range membersOf(g, res.Checkpoint) {
		if strings.HasPrefix(m.Title, "Sweep references") {
			t.Errorf("sweep filed with no landed move: %v", m)
		}
	}
}

func TestChartRespinBodyPutsItsLineLastInTheNotesSection(t *testing.T) {
	body := "## Destination\n- go\nAnchor: abc\nRate limited: logged\n\n## Notes\n- n1\n- n2\n\n" +
		"## Decisions-so-far\n- keep: fine\n- rf1: settled\n\n## Out-of-scope\n- nope"
	got := chartRespinBody(bd.Bead{ID: "r"}, bd.Bead{Title: "Cp", Description: body}, "sq1", "t1", "h1", []bd.Bead{{ID: "rf1"}})
	want := "## Destination\n- go\n\n## Notes\n- n1\n- n2\n" +
		"- Respin of Cp, which a Forge merge landed at sq1; Remnant r; Landed-tip t1; Stranded t1..h1.\n\n" +
		"## Decisions-so-far\n- keep: fine\n\n## Out-of-scope\n- nope"
	if got != want {
		t.Errorf("body:\n%s\nwant:\n%s", got, want)
	}
}

func TestChartRespinBodyCreatesANotesSectionWhenThereIsNone(t *testing.T) {
	got := chartRespinBody(bd.Bead{ID: "r"}, bd.Bead{Title: "Cp", Description: "## Destination\n- go\n\n## Out-of-scope\n- nope"}, "sq1", "t1", "", nil)
	want := "## Destination\n- go\n\n## Out-of-scope\n- nope\n\n## Notes\n" +
		"- Respin of Cp, which a Forge merge landed at sq1; Remnant r; Landed-tip t1; Stranded nothing."
	if got != want {
		t.Errorf("body:\n%s\nwant:\n%s", got, want)
	}
}

func TestChartRespinBodyDropsAWrappedDecisionEntryWithItsContinuationLines(t *testing.T) {
	landed := bd.Bead{Title: "t", Description: "## Decisions-so-far\n- g1: settled\n  and wrapped\n- other\n  kept wrap\n## Notes\nn"}
	got := chartRespinBody(bd.Bead{ID: "r"}, landed, "sha", "tip", "head", []bd.Bead{{ID: "g1"}})
	if strings.Contains(got, "wrapped") || !strings.Contains(got, "- other\n  kept wrap") {
		t.Errorf("body %q", got)
	}
}
