package remnant

import (
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/nami"
)

const chartRemnantBody = "Remnant of ch, which a Forge merge landed at sq1.\nLanded-tip: tip1\nStranded: tip1..head1"

const landedChartBody = "## Destination\n- build it\nAnchor: abc123\nRate limited: logged\n\n## Notes\n- n\n\n## Decisions-so-far\n- d\n\n## Out-of-scope\n- x"

// chartRespinFake is a respinFake whose landed container is the Chart ch.
type chartRespinFake struct {
	*respinFake
	stamped   []string
	copied    [][2]string
	carried   [][2]string
	published [][3]string
	notes     [][2]string
	laterBlk  []bd.Bead // open blockers of ch seen only after take
	blkCalls  int
}

func newChartRespinFake() *chartRespinFake {
	f := &chartRespinFake{respinFake: newRespinFake(chartRemnantBody)}
	f.beads["cp"] = bd.Bead{ID: "cp", Title: "Cp", Kind: contract.KindChart, Status: "open", Description: landedChartBody, Parent: "init1"}
	return f
}

func (f *chartRespinFake) seams() RespinSeams {
	s := f.respinFake.seams()
	s.OpenBlockers = func(id string) ([]bd.Bead, error) {
		if id == "cp" { // the Chart's own blockers: none at take, the later ones after it
			f.blkCalls++
			if f.blkCalls > 1 {
				return f.laterBlk, nil
			}
		}
		return nil, nil
	}
	s.Stamp = func(id string) error { f.stamped = append(f.stamped, id); return nil }
	s.CopyRef = func(src, dst string) error { f.copied = append(f.copied, [2]string{src, dst}); return nil }
	s.CopyNotes = func(old, new string) error { f.notes = append(f.notes, [2]string{old, new}); return nil }
	s.CarryOrder = func(pred, succ string) error { f.carried = append(f.carried, [2]string{pred, succ}); return nil }
	s.PublishChart = func(rem, landed, reason string) error {
		f.published = append(f.published, [3]string{rem, landed, reason})
		f.closed[rem] = reason
		f.closed[landed] = reason
		return nil
	}
	return s
}

func TestChartRespinCutsAChartFromMainlineAndRetiresTheLandedOne(t *testing.T) {
	f := newChartRespinFake()
	f.laterBlk = []bd.Bead{{ID: "bk", Status: "open"}}
	res, err := Respin(f.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	if res.Checkpoint != "new1" || res.Title != "Cp" || len(res.Refiled) != 0 {
		t.Fatalf("res %+v", res)
	}
	s := f.spawned[0]
	if s.Kind != contract.KindChart || !s.Container || s.Title != "Cp" || s.Parent != "init1" || s.DraftedBy != "r" {
		t.Fatalf("spawn %+v", s)
	}
	want := "## Destination\n- build it\n\n## Notes\n- n\n" +
		"- Respin of Cp, which a Forge merge landed at sq1; Remnant r; Landed-tip tip1; Stranded tip1..head1.\n\n## Decisions-so-far\n- d\n\n## Out-of-scope\n- x"
	if s.Description != want {
		t.Errorf("body:\n%s\nwant:\n%s", s.Description, want)
	}
	if strings.Contains(s.Description, "Spec:") || strings.Contains(s.Description, "Anchor:") {
		t.Errorf("body keeps Anchor/Spec: %s", s.Description)
	}
	if !slices.Equal(f.stamped, []string{"new1"}) {
		t.Errorf("stamped %v", f.stamped)
	}
	if f.cut["chart/new1"] != "seed1" || len(f.seeds) != 1 {
		t.Errorf("cut %v seeds %v", f.cut, f.seeds)
	}
	if len(f.members) != 0 {
		t.Errorf("a clean Chart replay filed members: %v", f.members)
	}
	if !slices.Contains(f.blocks, [2]string{"new1", "bk"}) || len(f.blocks) != 1 {
		t.Errorf("blocker edges %v", f.blocks)
	}
	if len(f.copied) != 1 || f.copied[0] != [2]string{"refs/mugicrew/prototypes/cp", "refs/mugicrew/prototypes/new1"} {
		t.Errorf("proto ref copy %v", f.copied)
	}
	if len(f.carried) != 1 || f.carried[0] != [2]string{"cp", "new1"} {
		t.Errorf("carry %v", f.carried)
	}
	if len(f.published) != 1 || f.published[0] != [3]string{"r", "cp", "respun: new1"} {
		t.Errorf("publish %v", f.published)
	}
	if f.closed["r"] != "respun: new1" || f.closed["cp"] != "respun: new1" {
		t.Errorf("closed %v", f.closed)
	}
}

func TestChartRespinWaitsOnAnUnclosedRenumberWithNoSideEffects(t *testing.T) {
	f := newChartRespinFake()
	f.renum = []bd.Bead{{ID: "rn", Title: "Renumber", Kind: contract.KindCheckpoint, Status: "open"}}
	f.children = []bd.Bead{{ID: "k", Kind: contract.KindGrilling, Status: "open"}}
	if _, err := Respin(f.seams(), "r"); err == nil || !strings.Contains(err.Error(), "waits on Renumber") {
		t.Fatalf("err %v", err)
	}
	if len(f.spawned)+len(f.forced)+len(f.appended)+len(f.closed)+len(f.published) != 0 {
		t.Errorf("a refusal touched the graph: %+v", f)
	}
}

func TestChartRespinRerunAfterACrashConvergesOnOneRespinChart(t *testing.T) {
	f := newChartRespinFake()
	s := f.seams()
	if _, err := Respin(s, "r"); err != nil {
		t.Fatal(err)
	}
	delete(f.closed, "r") // a crash before the publish landed
	delete(f.closed, "cp")
	if _, err := Respin(s, "r"); err != nil {
		t.Fatal(err)
	}
	if len(f.spawned) != 1 || len(f.seeds) != 1 || len(f.published) != 2 {
		t.Errorf("spawned %d seeds %d published %d", len(f.spawned), len(f.seeds), len(f.published))
	}
}

func TestChartRespinWithAConflictingReplayCutsEmptyAndFilesAChartConflict(t *testing.T) {
	f := refileFake(map[string]bd.Bead{"g1": {Kind: contract.KindGrilling, Description: "Q?"}})
	f.replay = git.Replay{Conflicts: []string{"a.md"}}
	res, err := Respin(f.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	if f.cut["chart/new1"] != "main1" || len(f.seeds) != 0 {
		t.Fatalf("cut %v seeds %v", f.cut, f.seeds)
	}
	if res.Conflict != "Replay of stranded work of Cp" || len(f.published) != 1 {
		t.Fatalf("res %+v published %v", res, f.published)
	}
	conflict := ""
	for id, m := range f.members {
		if m.Kind == contract.KindConflict {
			t.Fatalf("a Chart's replay filed a Franky conflict: %v", m)
		}
		if m.Kind != contract.KindChartConflict {
			continue
		}
		if conflict != "" {
			t.Fatalf("two replay chart-conflicts: %v", f.members)
		}
		conflict = id
		for _, want := range []string{"branch: chart/new1", "Base: main1", "Tip: head1", "Replay-from: tip1", "variant: replay",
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
		if !slices.Contains(f.blocks, [2]string{id, conflict}) {
			t.Errorf("member %s not blocked by the replay chart-conflict: %v", id, f.blocks)
		}
	}
}

func TestChartRespinRerunCutsAtTheExistingReplayChartConflictsBase(t *testing.T) {
	f := refileFake(map[string]bd.Bead{"g1": {Kind: contract.KindGrilling, Description: "Q?"}})
	f.replay = git.Replay{Conflicts: []string{"a.md"}}
	s := f.seams()
	f.respin = "new1" // a first run filed the chart-conflict at main1, then crashed before the cut
	f.members["m9"] = bd.Successor{Kind: contract.KindChartConflict}
	f.beads["m9"] = bd.Bead{ID: "m9", Kind: contract.KindChartConflict, Status: "open",
		Description: nami.ReplayChartConflictBody("r", "Cp", "new1", nami.ReplayRange{Mainline: "main1", Tip: "tip1", Head: "head1"})}
	s.Mainline = func() (string, error) { return "main2", nil }
	s.Replay = func(tip, m, head string) (git.Replay, error) {
		t.Errorf("replayed against %s although the chart-conflict is already filed", m)
		return git.Replay{}, nil
	}
	if _, err := Respin(s, "r"); err != nil {
		t.Fatal(err)
	}
	if got := f.cut["chart/new1"]; got != "main1" {
		t.Errorf("cut at %q, want the chart-conflict's Base main1", got)
	}
	n := 0
	for _, m := range f.members {
		if m.Kind == contract.KindChartConflict {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d replay chart-conflicts", n)
	}
}

func TestExitsRefuseWhileAChartRespinDraftExists(t *testing.T) {
	f, s := chartFake(chartWork)
	f.hasRespin = true
	for name, err := range map[string]error{
		"drop":     errOf(Drop(s, "r")),
		"offshoot": errOf(Offshoot(s, "r")),
	} {
		if err == nil || !strings.Contains(err.Error(), "respin") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func errOf(_ Result, err error) error { return err }

// refileFake is a Chart respin over a Remnant listing the given children, each already
// closed obsolete onto the Remnant.
func refileFake(children map[string]bd.Bead, kept ...string) *chartRespinFake {
	f := newChartRespinFake()
	body := chartRemnantBody
	for id, b := range children {
		b.ID = id
		if b.Title == "" {
			b.Title = "T" + id
		}
		b.Status = "closed"
		f.beads[id] = b
		body += "\nChild: " + id + " " + string(b.Kind) + " " + b.Title + " — obsolete: x"
	}
	for _, k := range kept {
		body += "\nKept: effort/" + k + " c..h"
	}
	rem := f.beads["r"]
	rem.Description = body
	f.beads["r"] = rem
	return f
}

func TestChartRespinRefilesGrillingResearchAndPrototypeAndLeavesTheRestClosed(t *testing.T) {
	f := refileFake(map[string]bd.Bead{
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
	res, err := Respin(f.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Refiled) != 3 {
		t.Fatalf("refiled %v", res.Refiled)
	}
	for _, id := range []string{"g1", "r1", "p1"} {
		m, ok := f.members[f.supersedes[id]]
		if !ok || m.Kind != f.beads[id].Kind || m.Title != "T"+id || m.Description != f.beads[id].Description {
			t.Errorf("%s re-filed as %+v", id, m)
		}
	}
	for _, id := range []string{"e1", "cf1", "a1", "fr", "sv", "b1"} {
		if f.supersedes[id] != "" {
			t.Errorf("%s was re-filed", id)
		}
	}
	if len(f.stamped) != 0 {
		t.Errorf("a respin Chart with open defog members was stamped: %v", f.stamped)
	}
}

func TestChartRespinWithNoRefiledMemberIsStamped(t *testing.T) {
	f := refileFake(map[string]bd.Bead{"e1": {Kind: contract.KindGrilling, DiscoveredFrom: []string{"cf1"}}, "cf1": {Kind: contract.KindChartConflict}})
	if _, err := Respin(f.seams(), "r"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.stamped, []string{"new1"}) {
		t.Errorf("stamped %v", f.stamped)
	}
}

func TestChartRespinBodyDropsOnlyTheDecisionsLinesCitingARefiledBead(t *testing.T) {
	f := refileFake(map[string]bd.Bead{"g1": {Kind: contract.KindGrilling}})
	cp := f.beads["cp"]
	cp.Description = "## Destination\nbuild g10 it\n## Decisions-so-far\n- g1: settled\n- g10: keep (docs/a.md)\n- other (g1).\n## Notes\nsee g1"
	f.beads["cp"] = cp
	if _, err := Respin(f.seams(), "r"); err != nil {
		t.Fatal(err)
	}
	b := f.spawned[0].Description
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
	f := refileFake(map[string]bd.Bead{"g1": {Kind: contract.KindGrilling, Title: "Why", Description: "Q?"}}, "g1")
	var adopted [][2]string
	s := f.seams()
	s.Adopt = func(old, new string) error {
		adopted = append(adopted, [2]string{old, new})
		f.branches["effort/"+new] = true
		return nil
	}
	if _, err := Respin(s, "r"); err != nil {
		t.Fatal(err)
	}
	m := f.supersedes["g1"]
	if len(adopted) != 1 || adopted[0] != [2]string{"g1", m} {
		t.Fatalf("adopted %v", adopted)
	}
	if want := "Adopted: effort/g1 (work of Why, finished; integrate and close)"; !strings.Contains(f.beads[m].Description, want) {
		t.Errorf("body %q lacks %q", f.beads[m].Description, want)
	}
	if len(f.notes) != 1 || f.notes[0] != [2]string{"g1", m} {
		t.Errorf("notes %v", f.notes)
	}
	// a re-run after a crash files and adopts nothing twice
	delete(f.closed, "r")
	delete(f.closed, "cp")
	if _, err := Respin(s, "r"); err != nil {
		t.Fatal(err)
	}
	if len(f.members) != 1 || len(adopted) != 1 || strings.Count(f.beads[m].Description, "Adopted:") != 1 {
		t.Errorf("rerun: members %d adopted %d body %q", len(f.members), len(adopted), f.beads[m].Description)
	}
}

func TestChartRespinRefilesASourceGrillingAsAPlainOneWithTheThreadQuoted(t *testing.T) {
	f := refileFake(map[string]bd.Bead{"g1": {Kind: contract.KindGrilling, Description: "Source: !4 d1 n1\nwhy this?"}})
	if _, err := Respin(f.seams(), "r"); err != nil {
		t.Fatal(err)
	}
	got := f.members[f.supersedes["g1"]].Description
	if _, ok := git.ParseLine(got, "Source:"); ok || strings.Contains(got, "Source:") || !strings.Contains(got, "why this?") {
		t.Errorf("body %q", got)
	}
}

func TestChartRefileAcceptsABlockerForEveryMember(t *testing.T) {
	f := refileFake(map[string]bd.Bead{"g1": {Kind: contract.KindGrilling}, "r1": {Kind: contract.KindResearch}})
	ids, err := refile(f.seams(), f.beads["r"], "new1", "cfx", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if !slices.Contains(f.blocks, [2]string{id, "cfx"}) {
			t.Errorf("%s not blocked: %v", id, f.blocks)
		}
	}
	if len(ids) != 2 {
		t.Errorf("ids %v", ids)
	}
}

// chartSweepFake is a conflicting-replay Chart respin whose landed Chart had a Renumber
// Checkpoint land one move; the members filed so far are visible to Children.
func chartSweepFake(t *testing.T) (*chartRespinFake, RespinSeams) {
	f := refileFake(map[string]bd.Bead{"g1": {Kind: contract.KindGrilling, Description: "Q?"}})
	f.replay = git.Replay{Conflicts: []string{"a.md"}}
	f.renum = []bd.Bead{{ID: "rn", Title: "Renumber", Kind: contract.KindCheckpoint, Status: "closed", CloseReason: "landed: rnsha"}}
	s := f.seams()
	s.Moves = func(string) ([]string, error) { return []string{"docs/adr/0405-a.md → docs/adr/0410-a.md"}, nil }
	s.Head = func(b string) (string, error) {
		if b != "chart/new1" {
			t.Errorf("head of %q", b)
		}
		return "main1", nil // an empty cut: the head is the base
	}
	var kids []bd.Bead
	s.Children = func(string) ([]bd.Bead, error) { return kids, nil }
	s.NewMember = func(parent string, sc bd.Successor) (string, error) {
		f.n++
		id := "m" + string(rune('0'+f.n))
		f.members[id] = sc
		f.beads[id] = bd.Bead{ID: id, Kind: sc.Kind, Status: "open", Description: sc.Description}
		kids = append(kids, bd.Bead{ID: id, Title: sc.Title, Kind: sc.Kind, Status: "open", Description: sc.Description})
		return id, nil
	}
	return f, s
}

func TestChartRespinFilesOneSweepChartConflictBlockedByEveryOtherMember(t *testing.T) {
	f, s := chartSweepFake(t)
	if _, err := Respin(s, "r"); err != nil {
		t.Fatal(err)
	}
	sweep, replay := "", ""
	for id, m := range f.members {
		switch {
		case m.Kind == contract.KindChartConflict && strings.HasPrefix(m.Title, "Sweep references"):
			sweep = id
			for _, want := range []string{"variant: sweep", "branch: chart/new1", "Base: main1", "Tip: main1", "crew doc sequence-renumber.md", "step 5", "Move: docs/adr/0405-a.md → docs/adr/0410-a.md"} {
				if !strings.Contains(m.Description, want) {
					t.Errorf("sweep body lacks %q:\n%s", want, m.Description)
				}
			}
		case m.Kind == contract.KindChartConflict:
			replay = id
		case m.Kind == contract.KindBuild && strings.HasPrefix(m.Title, "Sweep references"):
			t.Errorf("a Chart respin filed the Checkpoint's sweep Build")
		}
	}
	if sweep == "" || replay == "" {
		t.Fatalf("sweep %q replay %q members %v", sweep, replay, f.members)
	}
	for id := range f.members {
		if id != sweep && !slices.Contains(f.blocks, [2]string{sweep, id}) {
			t.Errorf("sweep not blocked by %s: %v", id, f.blocks)
		}
	}
	if slices.Contains(f.blocks, [2]string{replay, sweep}) {
		t.Errorf("the replay waits on the sweep")
	}
	if len(f.stamped) != 0 {
		t.Errorf("stamped past the sweep: %v", f.stamped)
	}
	n := len(f.members)
	delete(f.closed, "r")
	if _, err := Respin(s, "r"); err != nil {
		t.Fatal(err)
	}
	if len(f.members) != n {
		t.Errorf("re-run filed a second sweep")
	}
}

func TestChartRespinWithNoLandedMovesFilesNoSweep(t *testing.T) {
	f, s := chartSweepFake(t)
	f.renum[0].CloseReason = "obsolete: x" // closed without landing
	if _, err := Respin(s, "r"); err != nil {
		t.Fatal(err)
	}
	for _, m := range f.members {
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
