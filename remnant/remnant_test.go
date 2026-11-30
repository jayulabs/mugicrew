package remnant

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
)

type fake struct {
	beads      map[string]bd.Bead
	blockers   []bd.Bead
	children   []bd.Bead
	renum      []bd.Bead
	moves      map[string][]string
	branches   map[string]bool
	appended   []string
	closed     map[string]string
	forced     []string
	deleted    []string
	filed      []string // title\nbody
	filedTitle string
	blocked    [][2]string
	pivots     []bd.Bead
	kept       map[string]string
	hasRespin  bool
}

func newFake(body string) *fake {
	f := &fake{beads: map[string]bd.Bead{}, branches: map[string]bool{}, closed: map[string]string{}}
	f.beads["r"] = bd.Bead{ID: "r", Title: "Remnant of Cp", Kind: contract.KindRemnant, Status: "open", Description: body}
	f.beads["e1"] = bd.Bead{ID: "e1", Kind: contract.KindErrand, Status: "open"}
	f.beads["cp"] = bd.Bead{ID: "cp", Title: "Cp", Kind: contract.KindCheckpoint, Status: "closed"}
	return f
}

func (f *fake) seams() Seams {
	return Seams{
		Show: func(id string) (bd.Bead, error) {
			b, ok := f.beads[id]
			if !ok {
				return b, errors.New("no " + id)
			}
			if r, ok := f.closed[id]; ok {
				b.Status, b.CloseReason = "closed", r
			}
			return b, nil
		},
		Landed:       func(string) (string, bool, error) { return "cp", true, nil },
		OpenBlockers: func(string) ([]bd.Bead, error) { return f.blockers, nil },
		OpenChildren: func(string) ([]bd.Bead, error) { return f.children, nil },
		OpenPivots:   func(string) ([]bd.Bead, error) { return f.pivots, nil },
		AppendLines: func(id string, ls ...string) error {
			b := f.beads[id]
			for _, l := range ls { // as bd.AppendLines: a line already in the body is skipped
				if slices.Contains(strings.Split(b.Description, "\n"), l) {
					continue
				}
				f.appended = append(f.appended, l)
				b.Description += "\n" + l
			}
			f.beads[id] = b
			return nil
		},
		ForceCloseAll: func(ids []string, reason string) error {
			f.forced = append(f.forced, ids...)
			for _, id := range ids {
				f.closed[id] = reason
			}
			return nil
		},
		Close:     func(id, reason string) error { f.closed[id] = reason; return nil },
		Renumbers: func(string) ([]bd.Bead, error) { return f.renum, nil },
		Moves:     func(sha string) ([]string, error) { return f.moves[sha], nil },
		NewOffshoot: func(title, body, rem string) (string, error) {
			f.filed = append(f.filed, title+"\n"+body)
			f.filedTitle = title
			return "sig1", nil
		},
		FindOffshoot: func(rem, title string) (string, bool, error) {
			return "sig1", f.filedTitle == title, nil
		},
		Kept:         func(b bd.Bead) (string, error) { return f.kept[b.ID], nil },
		Block:        func(rem, kid string) error { f.blocked = append(f.blocked, [2]string{rem, kid}); return nil },
		HasBranch:    func(n string) (bool, error) { return f.branches[n], nil },
		HasRespin:    func(string) (bool, error) { return f.hasRespin, nil },
		DeleteBranch: func(n string) error { f.deleted = append(f.deleted, n); return nil },
	}
}

const body = "Remnant of cp\nLanded-tip: abc\nStranded: abc..def\nKept: effort/k1 c1..h1\nChild: k1 build Do — obsolete: container landed; carried by r\nErrand: e1 Hold (a before-land hold)"

func TestDropDeletesExactlyTheListedRefs(t *testing.T) {
	f := newFake(body)
	f.branches = map[string]bool{"checkpoint/cp": true, "effort/k1": true, "effort/other": true}
	f.beads["e1"] = bd.Bead{ID: "e1", Kind: contract.KindErrand, Status: "open"}
	res, err := Drop(f.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"checkpoint/cp", "effort/k1"}; !slices.Equal(f.deleted, want) {
		t.Fatalf("deleted %v want %v", f.deleted, want)
	}
	if f.closed["r"] != "dropped" {
		t.Fatalf("remnant close %q", f.closed["r"])
	}
	if f.closed["e1"] != "obsolete: dropped by r" || len(f.filed) != 0 {
		t.Fatalf("errand close %q filed %v", f.closed["e1"], f.filed)
	}
	if len(res.Deleted) != 2 {
		t.Fatalf("res %+v", res)
	}
}

func TestDropSkipsAMissingBranch(t *testing.T) {
	f := newFake(body)
	f.branches = map[string]bool{"effort/k1": true}
	if _, err := Drop(f.seams(), "r"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.deleted, []string{"effort/k1"}) {
		t.Fatalf("deleted %v", f.deleted)
	}
}

func TestOffshootFilesOneSignalNamingEverything(t *testing.T) {
	f := newFake(body)
	f.beads["e1"] = bd.Bead{ID: "e1", Kind: contract.KindErrand, Status: "open"}
	f.moves = map[string][]string{"s1": {"docs/adr/0405-a.md → docs/adr/0410-a.md"}}
	f.renum = []bd.Bead{
		{Title: "Renumber 0405 from cp", CloseReason: "landed: s1", Description: "Renumber Checkpoint\n- docs/adr/0405-a.md clashes with docs/adr/0405-b.md\n"},
		{Title: "Renumber 0500 from cp", Description: "Renumber Checkpoint\n- docs/adr/0500-a.md clashes with docs/adr/0500-b.md\n"},
	}
	res, err := Offshoot(f.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	if len(f.filed) != 1 || res.Signal != "sig1" {
		t.Fatalf("filed %v", f.filed)
	}
	for _, want := range []string{"Child: k1 build Do", "Kept: effort/k1 c1..h1", "Stranded: abc..def", "Renumber Checkpoint: Renumber 0405 from cp", "Move: docs/adr/0405-a.md → docs/adr/0410-a.md", "Planned: docs/adr/0500-a.md clashes with docs/adr/0500-b.md"} {
		if !strings.Contains(f.filed[0], want) {
			t.Errorf("signal lacks %q:\n%s", want, f.filed[0])
		}
	}
	if strings.Contains(f.filed[0], "Move: docs/adr/0405-a.md clashes") || strings.Contains(f.filed[0], "Move: docs/adr/0500") {
		t.Errorf("a clash is mislabelled a move:\n%s", f.filed[0])
	}
	if f.closed["r"] != "offshoot: sig1" || f.closed["e1"] != "obsolete: offshoot by r" || len(f.deleted) != 0 {
		t.Fatalf("closed %v deleted %v", f.closed, f.deleted)
	}
}

// A Remnant written before appendMissing skipped repeats can hold two Kept: lines for a
// branch; the newer one is copied (last-wins keeps those parsing, FR16).
func TestOffshootCopiesTheLastKeptLineOfADuplicatedBranch(t *testing.T) {
	f := newFake(body + "\nKept: effort/k1 c2..h2")
	if _, err := Offshoot(f.seams(), "r"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.filed[0], "Kept: effort/k1 c2..h2") || strings.Contains(f.filed[0], "c1..h1") {
		t.Fatalf("not last-wins:\n%s", f.filed[0])
	}
}

func TestRefusals(t *testing.T) {
	for name, tc := range map[string]func(*fake){
		"blocked":     func(f *fake) { f.blockers = []bd.Bead{{Title: "Running"}} },
		"not remnant": func(f *fake) { b := f.beads["r"]; b.Kind = contract.KindBuild; f.beads["r"] = b },
		"closed":      func(f *fake) { f.closed["r"] = "dropped" },
	} {
		for exit, run := range map[string]func(Seams, string) (Result, error){"drop": Drop, "offshoot": Offshoot} {
			f := newFake(body)
			tc(f)
			if _, err := run(f.seams(), "r"); err == nil {
				t.Errorf("%s/%s: not refused", name, exit)
			}
			if len(f.deleted)+len(f.filed)+len(f.forced) != 0 || (f.closed["r"] != "" && name != "closed") {
				t.Errorf("%s/%s: acted", name, exit)
			}
		}
	}
}

func TestLateUnstartedChildIsSweptAndListedFirst(t *testing.T) {
	f := newFake(body)
	f.children = []bd.Bead{
		{ID: "late", Kind: contract.KindCritique, Title: "Defect", Status: "open"},
		{ID: "lnd", Kind: contract.KindLanding, Title: "Landing", Status: "open"},
	}
	if _, err := Offshoot(f.seams(), "r"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.forced, []string{"late"}) {
		t.Fatalf("forced %v", f.forced)
	}
	if f.closed["late"] != "obsolete: container landed; carried by r" {
		t.Fatalf("reason %q", f.closed["late"])
	}
	if !strings.Contains(f.filed[0], "Child: late critique Defect") {
		t.Fatalf("not listed:\n%s", f.filed[0])
	}
}

func TestPausedUnassignedChildHoldsTheRemnantUnswept(t *testing.T) {
	f := newFake(body)
	f.children = []bd.Bead{
		{ID: "paused", Kind: contract.KindBuild, Title: "Paused", Status: "open", Labels: []string{"paused:integrate-conflict"}},
	}
	if _, err := Offshoot(f.seams(), "r"); err == nil {
		t.Fatal("not refused")
	}
	if len(f.forced) != 0 {
		t.Fatalf("swept %v", f.forced)
	}
}

func TestRunningLateChildRefusesTheExitAndGainsTheHold(t *testing.T) {
	f := newFake(body)
	f.children = []bd.Bead{{ID: "run", Kind: contract.KindBuild, Title: "Running", Status: "in_progress"}}
	for exit, run := range map[string]func(Seams, string) (Result, error){"drop": Drop, "offshoot": Offshoot} {
		f.blocked = nil
		_, err := run(f.seams(), "r")
		if err == nil || !strings.Contains(err.Error(), "blocked by Running") {
			t.Fatalf("%s: err %v", exit, err)
		}
		if len(f.blocked) != 1 || f.blocked[0] != [2]string{"r", "run"} {
			t.Fatalf("%s: blocked %v", exit, f.blocked)
		}
		if len(f.deleted)+len(f.filed) != 0 || f.closed["r"] != "" {
			t.Fatalf("%s: acted", exit)
		}
	}
}

// A pivot raised on the landed Checkpoint after the Remnant was filed gains the hold
// fileRemnant gives its early pivots, and refuses every exit until it is resolved.
func TestOpenPivotRefusesEveryExitAndGainsTheHold(t *testing.T) {
	f := newFake(body)
	f.pivots = []bd.Bead{{ID: "pv", Kind: contract.KindPivot, Title: "FR 3 is wrong", Status: "open"}}
	for exit, run := range map[string]func(Seams, string) (Result, error){"drop": Drop, "offshoot": Offshoot} {
		f.blocked = nil
		_, err := run(f.seams(), "r")
		if err == nil || !strings.Contains(err.Error(), "blocked by FR 3 is wrong") {
			t.Fatalf("%s: err %v", exit, err)
		}
		if len(f.blocked) != 1 || f.blocked[0] != [2]string{"r", "pv"} {
			t.Fatalf("%s: blocked %v", exit, f.blocked)
		}
		if len(f.deleted)+len(f.filed) != 0 || f.closed["r"] != "" {
			t.Fatalf("%s: acted", exit)
		}
	}
}

func TestSweptChildWithAKeptBranchListsItsKeptLineFirstAndDropDeletesIt(t *testing.T) {
	f := newFake(body)
	f.kept = map[string]string{"late": "Kept: effort/late c9..h9"}
	f.branches["effort/late"], f.branches["refs/mugicrew/cut/late"] = true, true
	f.children = []bd.Bead{{ID: "late", Kind: contract.KindBuild, Title: "Do", Status: "open"}}
	if _, err := Drop(f.seams(), "r"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.beads["r"].Description, "Kept: effort/late c9..h9\nChild: late build Do") {
		t.Fatalf("Kept: not listed before Child:\n%s", f.beads["r"].Description)
	}
	if !slices.Contains(f.deleted, "effort/late") {
		t.Fatalf("deleted %v lacks effort/late", f.deleted)
	}
}

func TestOffshootRerunAfterAFailedCloseReusesTheSignal(t *testing.T) {
	f := newFake(body)
	s := f.seams()
	fail := true
	closeFn := s.Close
	s.Close = func(id, reason string) error {
		if id == "e1" && fail {
			fail = false
			return errors.New("bd down")
		}
		return closeFn(id, reason)
	}
	if _, err := Offshoot(s, "r"); err == nil {
		t.Fatal("first run should fail")
	}
	res, err := Offshoot(s, "r")
	if err != nil {
		t.Fatal(err)
	}
	if len(f.filed) != 1 || res.Signal != "sig1" || f.closed["r"] != "offshoot: sig1" {
		t.Fatalf("filed %v res %+v closed %v", f.filed, res, f.closed)
	}
}

// A respin Draft a crashed respin left is stranded once its Remnant closes by another
// exit, so drop and offshoot refuse while one exists and name respin as the way out.
func TestDropAndOffshootRefuseWhileARespinDraftExists(t *testing.T) {
	for name, exit := range map[string]func(Seams, string) (Result, error){"drop": Drop, "offshoot": Offshoot} {
		f := newFake(body)
		f.hasRespin = true
		f.branches = map[string]bool{"checkpoint/cp": true}
		_, err := exit(f.seams(), "r")
		if err == nil || !strings.Contains(err.Error(), "respin") {
			t.Fatalf("%s: err = %v, want a refusal naming respin", name, err)
		}
		if len(f.closed) != 0 || len(f.deleted) != 0 || len(f.filed) != 0 || len(f.appended) != 0 {
			t.Errorf("%s: refused exit had effects: closed %v deleted %v filed %v appended %v", name, f.closed, f.deleted, f.filed, f.appended)
		}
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

// chartFake is a Remnant whose landed container is a Chart, with its stranded range read
// through a fake git.
func chartFake(work git.StrandedWork) (*fake, Seams) {
	f := newFake("Remnant of ch, which a Forge merge landed at s1.\nLanded-tip: abc\nStranded: abc..def\nKept: effort/k1 c1..h1\nChild: k1 build Do")
	f.beads["cp"] = bd.Bead{ID: "cp", Title: "Cp", Kind: contract.KindChart, Status: "open"}
	f.beads["b1"] = bd.Bead{ID: "b1", Title: "Do it", Kind: contract.KindBuild}
	s := f.seams()
	s.Stranded = func(tip, head string) (git.StrandedWork, error) {
		if tip != "abc" || head != "def" {
			return git.StrandedWork{}, errors.New("read the wrong range " + tip + ".." + head)
		}
		return work, nil
	}
	return f, s
}

var chartWork = git.StrandedWork{Known: true, Beads: []git.StrandedBead{{Kind: "build", ID: "b1"}}, Paths: []string{"docs/a.md"}}

func TestChartDropRecordsTheStrandedWorkThenDeletesOnlyItsRefs(t *testing.T) {
	f, s := chartFake(chartWork)
	f.branches = map[string]bool{"chart/cp": true, "checkpoint/cp": true, "effort/k1": true, "prototype/cp": true}
	del := s.DeleteBranch
	s.DeleteBranch = func(n string) error {
		if !strings.Contains(f.beads["r"].Description, "Stranded-bead: b1 build Do it") {
			t.Errorf("%s deleted before the stranded lines were written", n)
		}
		return del(n)
	}
	if _, err := Drop(s, "r"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"chart/cp", "effort/k1"}; !slices.Equal(f.deleted, want) {
		t.Errorf("deleted %v want %v", f.deleted, want)
	}
	rb := bd.ParseRemnantBody(f.beads["r"].Description)
	if !slices.Equal(rb.StrandedBeads(), []string{"b1 build Do it"}) || !slices.Equal(rb.StrandedPaths(), []string{"docs/a.md"}) {
		t.Errorf("body %q", f.beads["r"].Description)
	}
	if f.closed["r"] != "dropped" || len(f.closed) != 1 {
		t.Errorf("closed %v", f.closed)
	}
}

func TestChartOffshootFilesOneSignalKeepsRefsAndRecordsTheWork(t *testing.T) {
	f, s := chartFake(chartWork)
	f.branches = map[string]bool{"chart/cp": true, "effort/k1": true}
	res, err := Offshoot(s, "r")
	if err != nil {
		t.Fatal(err)
	}
	if len(f.deleted) != 0 || len(f.filed) != 1 || f.closed["r"] != "offshoot: sig1" || res.Signal != "sig1" {
		t.Errorf("deleted %v filed %v closed %v", f.deleted, f.filed, f.closed)
	}
	for _, want := range []string{"Stranded bead: b1 build Do it", "Stranded path: docs/a.md"} {
		if !strings.Contains(f.filed[0], want) {
			t.Errorf("signal lacks %q:\n%s", want, f.filed[0])
		}
	}
	// a re-run after a crash that left the Remnant open reuses the Signal and appends no line twice
	delete(f.closed, "r")
	if _, err := Offshoot(s, "r"); err != nil {
		t.Fatal(err)
	}
	if len(f.filed) != 1 || strings.Count(f.beads["r"].Description, "Stranded-path: docs/a.md") != 1 {
		t.Errorf("re-run filed %d, body %q", len(f.filed), f.beads["r"].Description)
	}
}

func TestChartExitWithTheTipGoneRecordsOneUnknownLine(t *testing.T) {
	f, s := chartFake(git.StrandedWork{})
	if _, err := Offshoot(s, "r"); err != nil {
		t.Fatal(err)
	}
	rb := bd.ParseRemnantBody(f.beads["r"].Description)
	if rb.StrandedUnknown() == "" || len(rb.StrandedBeads())+len(rb.StrandedPaths()) != 0 {
		t.Errorf("body %q", f.beads["r"].Description)
	}
}

func TestChartExitsRefuseWhileABlockerFreezesTheChartOrAChildRuns(t *testing.T) {
	for name, run := range map[string]func(Seams) error{
		"drop":     func(s Seams) error { _, err := Drop(s, "r"); return err },
		"offshoot": func(s Seams) error { _, err := Offshoot(s, "r"); return err },
	} {
		f, s := chartFake(chartWork)
		f.branches = map[string]bool{"chart/cp": true}
		s.OpenBlockers = func(id string) ([]bd.Bead, error) {
			if id == "cp" {
				return []bd.Bead{{ID: "e", Title: "Gate"}}, nil
			}
			return nil, nil
		}
		if err := run(s); err == nil || !strings.Contains(err.Error(), "frozen") {
			t.Errorf("%s: err = %v, want a frozen refusal", name, err)
		}
		if len(f.deleted)+len(f.appended)+len(f.filed)+len(f.closed) != 0 {
			t.Errorf("%s: a refusal wrote: %+v", name, f)
		}
		f, s = chartFake(chartWork)
		f.children = []bd.Bead{{ID: "run", Title: "Running", Kind: contract.KindBuild, Status: "in_progress"}}
		if err := run(s); err == nil || len(f.appended) != 0 || len(f.closed) != 0 {
			t.Errorf("%s: a running child did not hold the exit: %v %+v", name, err, f.closed)
		}
	}
}
