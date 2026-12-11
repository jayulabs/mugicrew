package bd

import (
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/contexts/contextstest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/git/gittest"
)

// TestMain stubs the effort-ref read to none, so the drain checks stay hermetic
// outside a git checkout and blind to the host repo's effort/* branches; a test
// that wants refs sets its own.
func TestMain(m *testing.M) {
	effortRefs = func() (*git.EffortSet, error) { return nil, nil }
	os.Exit(m.Run())
}

// countOpenKind is the open-tail-of-kind filter: open AND kind==k.
// A closed build, and an open bead of another kind, must both be excluded.
func TestCountOpenKind(t *testing.T) {
	kids := []Bead{
		{Kind: contract.KindBuild, Status: "open"},
		{Kind: contract.KindBuild, Status: "in_progress"},
		{Kind: contract.KindBuild, Status: "closed"}, // closed → excluded
		{Kind: contract.KindReview, Status: "open"},  // other kind → excluded
	}
	if got := countOpenKind(kids, contract.KindBuild); got != 2 {
		t.Errorf("countOpenKind(build) = %d, want 2 (open + in_progress)", got)
	}
	if got := countOpenKind(kids, contract.KindReview); got != 1 {
		t.Errorf("countOpenKind(review) = %d, want 1", got)
	}
	if got := countOpenKind(nil, contract.KindBuild); got != 0 {
		t.Errorf("countOpenKind(nil) = %d, want 0", got)
	}
}

// closedChildrenOfKind is Jinbe's closed-Approval read: ALL CLOSED
// children of the wanted kind, with their bodies. An open Approval (not yet approved) and a
// closed bead of another kind are both excluded. Returning ALL (not the first) matters:
// a stale-Approval self-heal leaves >=2 closed Approvals and the gate must
// see the at-head one even when the stale obsoleted one comes first in creation order.
func TestClosedChildrenOfKind(t *testing.T) {
	kids := []Bead{
		{ID: "a", Kind: contract.KindApproval, Status: "open"},                                  // open → excluded (not approved)
		{ID: "b", Kind: contract.KindReview, Status: "closed"},                                  // other kind → excluded
		{ID: "stale", Kind: contract.KindApproval, Status: "closed", Description: "Commit: p1"}, // obsoleted, pin behind HEAD
		{ID: "head", Kind: contract.KindApproval, Status: "closed", Description: "Commit: p2"},  // the at-head one, created later
	}
	got := closedChildrenOfKind(kids, contract.KindApproval)
	if len(got) != 2 || got[0].ID != "stale" || got[1].ID != "head" {
		t.Errorf("closedChildrenOfKind(approval) = %+v, want [stale, head] in creation order", got)
	}
	if got := closedChildrenOfKind(kids, contract.KindConflict); got != nil {
		t.Errorf("no closed child of a kind must be nil, got %+v", got)
	}
	if got := closedChildrenOfKind(nil, contract.KindApproval); got != nil {
		t.Errorf("closedChildrenOfKind(nil) must be nil, got %+v", got)
	}
}

// The paused seam (ADR 0070 §3): pause adds its own label, unpause removes only
// its own, and the causes read back off the bead's labels, manual first.
func TestPausedState(t *testing.T) {
	var argv []string
	orun := run
	t.Cleanup(func() { run = orun })
	run = func(args ...string) (string, error) { argv = args; return "", nil }

	if err := Pause("mc-1", PausedManual); err != nil {
		t.Fatal(err)
	}
	if want := []string{"update", "mc-1", "--add-label", "paused:manual"}; !reflect.DeepEqual(argv, want) {
		t.Errorf("pause argv = %v, want %v", argv, want)
	}
	if err := Unpause("mc-1", PausedForeignHold); err != nil {
		t.Fatal(err)
	}
	if want := []string{"label", "remove", "mc-1", "paused:foreign-hold"}; !reflect.DeepEqual(argv, want) {
		t.Errorf("unpause argv = %v, want %v", argv, want)
	}

	both := []string{"paused:foreign-hold", "kind:build", "paused:manual"}
	for _, c := range []struct {
		labels []string
		want   []string
	}{
		{nil, nil},
		{[]string{"kind:build"}, nil},
		{[]string{"kind:build", "paused:manual"}, []string{PausedManual}},
		{[]string{"paused:foreign-hold"}, []string{PausedForeignHold}},
		{both, []string{PausedManual, PausedForeignHold}},
	} {
		b := Bead{Labels: c.labels}
		if got := PausedCauses(b); !reflect.DeepEqual(got, c.want) || Paused(b) != (c.want != nil) {
			t.Errorf("PausedCauses(%v) = %q, Paused %v; want %q", c.labels, got, Paused(b), c.want)
		}
	}
	// Lifting foreign-hold off a doubly paused bead leaves it manually paused.
	b := Bead{Labels: slices.DeleteFunc(slices.Clone(both), func(l string) bool { return l == "paused:foreign-hold" })}
	if !Paused(b) || !PausedBy(b, PausedManual) {
		t.Errorf("after lifting foreign-hold: %v, want still manually paused", b.Labels)
	}
}

// PausedAncestor (ADR 0081): the nearest manual-paused ancestor over Parent, at
// any depth; other causes and caused-by lineage never cascade; a cycle ends.
func TestPausedAncestor(t *testing.T) {
	manual, failing := []string{"paused:manual"}, []string{"paused:failing", "paused:foreign-hold", "paused:abandoned"}
	for _, c := range []struct {
		name, parent string
		beads        []Bead
		want         string
	}{
		{"none", "p", []Bead{{ID: "p"}}, ""},
		{"no parent", "", []Bead{{ID: "p", Labels: manual}}, ""},
		{"direct parent", "p", []Bead{{ID: "p", Labels: manual}}, "p"},
		{"grandparent", "p", []Bead{{ID: "p", Parent: "g"}, {ID: "g", Labels: manual}}, "g"},
		{"nearest of two", "p", []Bead{{ID: "p", Parent: "g", Labels: manual}, {ID: "g", Labels: manual}}, "p"},
		{"other causes stay local", "p", []Bead{{ID: "p", Labels: failing}}, ""},
		// A caused-by predecessor is no Parent: Bead carries no lineage pointer for
		// the walk to follow, so a manual predecessor in the lookup never matches.
		{"caused-by predecessor", "", []Bead{{ID: "pred", Labels: manual}}, ""},
		// Spec FR29–30: membership carried at spawn puts a whole chain under its
		// Initiative, so a manual Initiative brakes the deepest member; a member's
		// own failing pause stays local.
		{"Initiative → Chart → defog", "ch", []Bead{{ID: "ch", Kind: contract.KindChart, Parent: "in"}, {ID: "in", Kind: contract.KindInitiative, Labels: manual}}, "in"},
		{"Initiative → Checkpoint → Build", "cp", []Bead{{ID: "cp", Kind: contract.KindCheckpoint, Parent: "in"}, {ID: "in", Kind: contract.KindInitiative, Labels: manual}}, "in"},
		{"member failing stays local", "cp", []Bead{{ID: "cp", Kind: contract.KindCheckpoint, Parent: "in", Labels: failing}, {ID: "in", Kind: contract.KindInitiative}}, ""},
		{"cycle", "p", []Bead{{ID: "p", Parent: "g"}, {ID: "g", Parent: "p"}}, ""},
		{"cycle back to self", "p", []Bead{{ID: "p", Parent: "b"}}, ""},
	} {
		byID := map[string]Bead{}
		for _, x := range c.beads {
			byID[x.ID] = x
		}
		b := Bead{ID: "b", Parent: c.parent}
		got, err := PausedAncestor(b, func(id string) (Bead, error) { return byID[id], nil })
		if err != nil || got != c.want {
			t.Errorf("%s: PausedAncestor = %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	boom := errors.New("bd show: boom")
	if _, err := PausedAncestor(Bead{ID: "b", Parent: "p"}, func(string) (Bead, error) { return Bead{}, boom }); err != boom {
		t.Errorf("a failed lookup must surface, got %v", err)
	}
}

// EffectivePriority (ADR 0410 §1): the most urgent of own and open container
// ancestors; own wins ties, the nearest ancestor is the source, and a broken
// chain uses what it saw.
func TestEffectivePriority(t *testing.T) {
	cp := func(id string, pri int, parent string) Bead {
		return Bead{ID: id, Kind: contract.KindCheckpoint, Priority: pri, Parent: parent, Status: "open"}
	}
	for _, c := range []struct {
		name      string
		own       int
		parent    string
		beads     []Bead
		wantLevel int
		wantSrc   string
	}{
		{"own wins", 0, "p", []Bead{cp("p", 2, "")}, 0, ""},
		{"no parent", 2, "", nil, 2, ""},
		{"Checkpoint parent wins", 2, "p", []Bead{cp("p", 0, "")}, 0, "p"},
		{"Initiative grandparent through a Chart wins", 2, "ch", []Bead{
			{ID: "ch", Kind: contract.KindChart, Priority: 2, Parent: "in", Status: "open"},
			{ID: "in", Kind: contract.KindInitiative, Priority: 1, Status: "open"},
		}, 1, "in"},
		{"closed ancestor ignored", 2, "p", []Bead{{ID: "p", Kind: contract.KindCheckpoint, Priority: 0, Status: "closed"}}, 2, ""},
		{"Draft ancestor counts", 2, "p", []Bead{{ID: "p", Kind: contract.KindCheckpoint, Priority: 0, Status: "deferred"}}, 0, "p"},
		{"paused ancestor counts", 2, "p", []Bead{{ID: "p", Kind: contract.KindCheckpoint, Priority: 1, Status: "open", Labels: []string{"paused:manual"}}}, 1, "p"},
		{"non-container parent ignored", 2, "p", []Bead{{ID: "p", Kind: contract.KindBuild, Priority: 0, Status: "open"}}, 2, ""},
		{"non-container does not stop the walk", 2, "p", []Bead{
			{ID: "p", Kind: contract.KindBuild, Priority: 0, Status: "open", Parent: "g"}, cp("g", 1, ""),
		}, 1, "g"},
		{"tie keeps own as source", 1, "p", []Bead{cp("p", 1, "")}, 1, ""},
		{"nearer of two equal ancestors is the source", 2, "p", []Bead{cp("p", 0, "g"), cp("g", 0, "")}, 0, "p"},
		{"farther, more urgent ancestor wins", 2, "p", []Bead{cp("p", 1, "g"), cp("g", 0, "")}, 0, "g"},
		{"missing parent", 2, "gone", nil, 2, ""},
		{"missing grandparent keeps what it saw", 2, "p", []Bead{cp("p", 1, "gone")}, 1, "p"},
		{"cycle", 2, "p", []Bead{cp("p", 1, "g"), cp("g", 0, "p")}, 0, "g"},
		{"cycle back to self", 2, "p", []Bead{cp("p", 1, "b")}, 1, "p"},
	} {
		byID := map[string]Bead{}
		for _, x := range c.beads {
			byID[x.ID] = x
		}
		b := Bead{ID: "b", Priority: c.own, Parent: c.parent}
		level, src := EffectivePriority(b, func(id string) (Bead, bool) { x, ok := byID[id]; return x, ok })
		if level != c.wantLevel || src != c.wantSrc {
			t.Errorf("%s: EffectivePriority = %d, %q; want %d, %q", c.name, level, src, c.wantLevel, c.wantSrc)
		}
	}
}

// PausedList reads every paused bead, closed included, in one uncapped list.
func TestPausedListArgv(t *testing.T) {
	var argv []string
	orun := run
	t.Cleanup(func() { run = orun })
	run = func(args ...string) (string, error) {
		argv = args
		return `[{"id":"mc-1","parent":"mc-0","labels":["paused:manual"]}]`, nil
	}
	got, err := PausedList()
	if err != nil || len(got) != 1 || got[0].Parent != "mc-0" {
		t.Fatalf("PausedList = %+v, %v", got, err)
	}
	if want := []string{"list", "--all", "-n", "0", "--label-pattern", "paused:*", "--json"}; !reflect.DeepEqual(argv, want) {
		t.Errorf("argv = %v, want %v", argv, want)
	}
}

// Ready reads the whole frontier: -n 0 lifts bd's silent 100-row default cap.
func TestReadyArgv(t *testing.T) {
	var argv []string
	orun := run
	t.Cleanup(func() { run = orun })
	run = func(args ...string) (string, error) {
		argv = args
		return `[{"id":"mc-1"},{"id":"mc-2"}]`, nil
	}
	got, err := Ready()
	if err != nil || len(got) != 2 || got[1].ID != "mc-2" {
		t.Fatalf("Ready = %+v, %v", got, err)
	}
	if want := []string{"ready", "-n", "0", "--json"}; !reflect.DeepEqual(argv, want) {
		t.Errorf("argv = %v, want %v", argv, want)
	}
}

// unmet ranks below not-built and above failing.
func TestPausedUnmetRank(t *testing.T) {
	b := Bead{Labels: []string{"paused:failing", "paused:unmet", "paused:not-built"}}
	if got, want := PausedCauses(b), []string{PausedNotBuilt, PausedUnmet, PausedFailing}; !slices.Equal(got, want) {
		t.Errorf("PausedCauses = %q, want %q", got, want)
	}
}

// The unmet pause line prints only the case the unmet:<case> label records, then the Watches value.
func TestPausedUnmetNote(t *testing.T) {
	const mrW, drW = "Watches: mr gitlab.com/grp/sub/proj!7\n\ntitle", "Watches: mr gitlab.com/grp/sub/proj!7 deployed:prod\nEnvironment: 12\n\ntitle"
	mrWords := "watched MR is closed or missing — reopen it and run-now, or withdraw the latch"
	envWords := "environment gone — withdraw and re-file"
	lcWords := "landed commit unnameable — withdraw"
	for _, tc := range []struct {
		name, desc string
		labels     []string
		want       string
		absent     []string
	}{
		{"mr", drW, []string{"paused:unmet", "unmet:mr"}, "unmet (" + mrWords + "): mr gitlab.com/grp/sub/proj!7 deployed:prod", []string{envWords, lcWords}},
		{"environment", drW, []string{"paused:unmet", "unmet:environment"}, "unmet (" + envWords + "): mr gitlab.com/grp/sub/proj!7 deployed:prod", []string{mrWords, lcWords}},
		{"landed-commit", drW, []string{"paused:unmet", "unmet:landed-commit"}, "unmet (" + lcWords + "): mr gitlab.com/grp/sub/proj!7 deployed:prod", []string{mrWords, envWords}},
		{"no label, no condition", mrW, []string{"paused:unmet"}, "unmet (" + mrWords + "): mr gitlab.com/grp/sub/proj!7", []string{envWords, lcWords}},
		{"no label, deploy-reach", drW, []string{"paused:unmet"}, "unmet (" + mrWords + "; " + envWords + "; " + lcWords + "): mr gitlab.com/grp/sub/proj!7 deployed:prod", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := PauseNote(Bead{Description: tc.desc, Labels: tc.labels}, PausedUnmet)
			if n != tc.want {
				t.Errorf("PauseNote = %q, want %q", n, tc.want)
			}
			for _, w := range tc.absent {
				if strings.Contains(n, w) {
					t.Errorf("PauseNote = %q has %q", n, w)
				}
			}
		})
	}
	// An unmet:* label without paused:unmet prints nothing: the line only renders for a pause cause.
	if got := PausedCauses(Bead{Labels: []string{"unmet:mr"}}); got != nil {
		t.Errorf("PausedCauses = %q, want none", got)
	}
}

// PausedCauses ranks manual > failing > the rest (ADR 0078), whatever the label order.
func TestPausedCausesRanking(t *testing.T) {
	m, f, h := "paused:manual", "paused:failing", "paused:foreign-hold"
	want := []string{PausedManual, PausedFailing, PausedForeignHold}
	for _, labels := range [][]string{{m, f, h}, {m, h, f}, {f, m, h}, {f, h, m}, {h, m, f}, {h, f, m}} {
		if got := PausedCauses(Bead{Labels: labels}); !reflect.DeepEqual(got, want) {
			t.Errorf("PausedCauses(%v) = %q, want %q", labels, got, want)
		}
	}
	for _, c := range []struct{ labels, want []string }{
		{[]string{f, h}, []string{PausedFailing, PausedForeignHold}},
		{[]string{h, "kind:build", f}, []string{PausedFailing, PausedForeignHold}},
		// Unranked causes keep their label order behind the ranked ones.
		{[]string{"paused:z", h, f, "paused:a"}, []string{PausedFailing, "z", PausedForeignHold, "a"}},
	} {
		if got := PausedCauses(Bead{Labels: c.labels}); !reflect.DeepEqual(got, c.want) {
			t.Errorf("PausedCauses(%v) = %q, want %q", c.labels, got, c.want)
		}
	}
	// Every subset of these causes, in every label order, ranks manual >
	// abandoned > failing > profile > foreign-hold (ADR 0082, ADR 0123 §3).
	ranked := []string{PausedManual, PausedAbandoned, PausedFailing, PausedProfile, PausedForeignHold}
	var perms func(pre, rest []string)
	perms = func(pre, rest []string) {
		if len(rest) == 0 {
			var labels []string
			for _, c := range pre {
				labels = append(labels, "paused:"+c)
			}
			want := slices.DeleteFunc(slices.Clone(ranked), func(c string) bool { return !slices.Contains(pre, c) })
			if len(want) == 0 {
				want = nil
			}
			if got := PausedCauses(Bead{Labels: labels}); !reflect.DeepEqual(got, want) {
				t.Errorf("PausedCauses(%v) = %q, want %q", labels, got, want)
			}
			return
		}
		for i := range rest {
			perms(append(slices.Clone(pre), rest[i]), slices.Delete(slices.Clone(rest), i, i+1))
		}
	}
	for mask := range 1 << len(ranked) {
		var subset []string
		for i, c := range ranked {
			if mask&(1<<i) != 0 {
				subset = append(subset, c)
			}
		}
		perms(nil, subset)
	}
	if b := (Bead{Labels: []string{"kind:build", f}}); !Paused(b) || !PausedBy(b, PausedFailing) {
		t.Errorf("only paused:failing: Paused %v, PausedBy(failing) %v; want both true", Paused(b), PausedBy(b, PausedFailing))
	}
	if PausedBy(Bead{Labels: []string{h}}, PausedFailing) {
		t.Error("only paused:foreign-hold: PausedBy(failing) = true, want false")
	}
}

// bd writes closed event children (state-change history); drain checks count
// open children only, so a container whose only extra children are event beads
// still reads as drained (ADR 0055 Consequences). The blob is bd's real shape.
func TestEventChildrenDoNotUndrain(t *testing.T) {
	orun := run
	t.Cleanup(func() { run = orun })
	run = func(...string) (string, error) {
		return `[{"id":"mc-1.1","title":"State change: paused → manual","status":"closed","issue_type":"event","parent":"mc-1"},
		         {"id":"mc-1.2","title":"done","status":"closed","labels":["kind:build"],"parent":"mc-1"}]`, nil
	}
	if n, err := OpenChildren("mc-1", nil); err != nil || n != 0 {
		t.Errorf("OpenChildren = %d, %v; want 0 (event child is closed)", n, err)
	}
	for _, k := range []contract.Kind{contract.KindConflict, contract.KindCritique, contract.KindBuild} {
		if n, err := OpenChildrenOfKind("mc-1", k); err != nil || n != 0 {
			t.Errorf("OpenChildrenOfKind(%s) = %d, %v; want 0", k, n, err)
		}
	}
}

// A closed child still holding effort/<child> keeps its container undrained
// (Spec D7, FR 27): it counts in OpenChildren, and DrainBlockers names it
// so a press-time refusal can say which bead holds unintegrated work. A closed
// child without a ref still drains.
func TestClosedChildWithEffortRefUndrains(t *testing.T) {
	orun, orefs := run, effortRefs
	t.Cleanup(func() { run, effortRefs = orun, orefs })
	run = func(...string) (string, error) {
		return `[{"id":"mc-1.1","title":"landed","status":"closed","labels":["kind:research"],"parent":"mc-1"},
		         {"id":"mc-1.2","title":"unintegrated","status":"closed","labels":["kind:research"],"parent":"mc-1"}]`, nil
	}
	effortRefs = func() (*git.EffortSet, error) {
		return &git.EffortSet{Branches: map[string]bool{"mc-1.2": true, "mc-9": true}}, nil
	}
	if n, err := OpenChildren("mc-1", nil); err != nil || n != 1 {
		t.Errorf("OpenChildren = %d, %v; want 1 (mc-1.2 holds effort/mc-1.2)", n, err)
	}
	open, held, err := DrainBlockers("mc-1", nil)
	if err != nil || open != 0 || !slices.Equal(IDs(held), []string{"mc-1.2"}) {
		t.Errorf("DrainBlockers = %d, %v, %v; want 0 open, held [mc-1.2]", open, IDs(held), err)
	}
	hint := HeldHint(held)
	for _, want := range []string{"mc-1.2", "mugicrew integrate", "git branch -D effort/mc-1.2"} {
		if !strings.Contains(hint, want) {
			t.Errorf("HeldHint = %q, want it to name %q", hint, want)
		}
	}
}

// NewRollback (ADR 0047 §3): one unparented kind:rollback create carrying the
// related edge to the target Checkpoint (--deps), and no dep add.
func TestNewRollbackArgs(t *testing.T) {
	var calls [][]string
	orun := run
	t.Cleanup(func() { run = orun })
	run = func(args ...string) (string, error) {
		calls = append(calls, args)
		return "ws-rb", nil
	}

	id, err := NewRollback("Rollback: Roll back X", "broke prod", Bead{ID: "ws-cp"})
	if err != nil || id != "ws-rb" {
		t.Fatalf("NewRollback = %q, %v", id, err)
	}
	want := [][]string{
		{"create", "--type", "task", "--labels", "kind:rollback", "--no-inherit-labels",
			"--deps", "related:ws-cp", "--title", "Roll back X", "--description", "broke prod", "--silent"},
	}
	if !reflect.DeepEqual(calls, want) {
		t.Errorf("argv = %v\nwant %v", calls, want)
	}
}

// A nested target's context: and repo: labels ride onto the Rollback so the tick
// scan can hold it on drift.
func TestNewRollbackCopiesNestedLabels(t *testing.T) {
	var created []string
	orun := run
	t.Cleanup(func() { run = orun })
	run = func(args ...string) (string, error) {
		if args[0] == "create" {
			created = args
		}
		return "ws-rb", nil
	}
	target := Bead{ID: "ws-cp", Labels: []string{"kind:checkpoint", "context:vendor", "repo:vendor/x"}}
	if _, err := NewRollback("Roll back X", "broke", target); err != nil {
		t.Fatal(err)
	}
	if got := created[slices.Index(created, "--labels")+1]; got != "kind:rollback,context:vendor,repo:vendor/x" {
		t.Errorf("labels = %q", got)
	}
	if got := created[slices.Index(created, "--deps")+1]; got != "related:ws-cp" {
		t.Errorf("deps = %q", got)
	}
}

// A failed create files nothing: no id, an error.
func TestNewRollbackFailedCreate(t *testing.T) {
	orun := run
	t.Cleanup(func() { run = orun })
	run = func(args ...string) (string, error) { return "", errors.New("boom") }
	if id, err := NewRollback("Roll back X", "broke", Bead{ID: "ws-cp"}); err == nil || id != "" {
		t.Errorf("failed create = %q, %v; want no id and an error", id, err)
	}
}

// surgeryHarness fakes NewSurgery's bd and git legs: each create returns the next
// id, failAt names the step that errors: "cp-create", "label", "sg-create", "cut",
// "publish" or "delete" (the cleanup).
func surgeryHarness(t *testing.T, failAt string) (calls *[][]string, cuts *[][2]string) {
	t.Helper()
	orun, ocut, ohead, oactor, obatch := run, cutBranch, git.Head, actor, runBatch
	t.Cleanup(func() { run, cutBranch, git.Head, actor, runBatch = orun, ocut, ohead, oactor, obatch })
	actor = func() string { return "alice" }
	git.Head = func(string) (string, error) { return "abc123", nil }
	calls, cuts = &[][]string{}, &[][2]string{}
	ids := []string{"ws-cp", "ws-sg"}
	nth := 0
	run = func(args ...string) (string, error) {
		*calls = append(*calls, args)
		switch args[0] {
		case "create":
			nth++
			if failAt == []string{"", "cp-create", "sg-create"}[min(nth, 2)] && failAt != "" {
				return "", errors.New("boom")
			}
			id := ids[0]
			ids = ids[1:]
			return id, nil
		case "update":
			if failAt == "label" {
				return "", errors.New("boom")
			}
		case "delete":
			if failAt == "delete" {
				return "", errors.New("boom")
			}
		}
		return "[]", nil
	}
	runBatch = func(script string) error {
		*calls = append(*calls, []string{"batch", script})
		if failAt == "publish" {
			return errors.New("boom")
		}
		return nil
	}
	cutBranch = func(name, base string) (bool, error) {
		*cuts = append(*cuts, [2]string{name, base})
		if failAt == "cut" {
			return false, errors.New("boom")
		}
		return true, nil
	}
	return calls, cuts
}

// NewSurgery (Spec D3): both beads are Drafts labelled drafted-by:<cp>, the branch is cut
// at main HEAD's SHA with no caused-by edge, and one id-list batch opens the Checkpoint
// and claims the Surgery.
func TestNewSurgery(t *testing.T) {
	calls, cuts := surgeryHarness(t, "")
	sg, cp, err := NewSurgery("Surgery: Tweak colour", "rows too dim", "", false)
	if err != nil || sg != "ws-sg" || cp != "ws-cp" {
		t.Fatalf("NewSurgery = %q, %q, %v", sg, cp, err)
	}
	want := [][]string{
		{"create", "--type", "epic", "--labels", "kind:checkpoint", "-s", "deferred", "--no-inherit-labels",
			"--title", "Tweak colour", "--description", "", "--silent"},
		{"update", "ws-cp", "--add-label", "drafted-by:ws-cp"},
		{"create", "--type", "task", "--labels", "kind:surgery,drafted-by:ws-cp", "-s", "deferred", "--no-inherit-labels",
			"--parent", "ws-cp", "--title", "Tweak colour", "--description", "rows too dim", "--silent"},
	}
	if len(*calls) < len(want)+1 || !reflect.DeepEqual((*calls)[:len(want)], want) {
		t.Fatalf("argv = %v\nwant prefix %v", *calls, want)
	}
	batch := (*calls)[len(want)]
	if batch[0] != "batch" || !strings.Contains(batch[1], "update ws-cp status=open") || !strings.Contains(batch[1], "update ws-sg status=open") ||
		!strings.Contains(batch[1], "update ws-sg status=in_progress assignee=\"alice\"") {
		t.Errorf("publish = %v, want one batch opening both and claiming the Surgery", batch)
	}
	if wantCut := [][2]string{{"checkpoint/ws-cp", "abc123"}}; !reflect.DeepEqual(*cuts, wantCut) {
		t.Errorf("cuts = %v, want %v", *cuts, wantCut)
	}
	// No caused-by edge, so the surgery Checkpoint serves no Spec.
	if spec, ok, err := SpecOf(cp); err != nil || ok {
		t.Errorf("SpecOf(%s) = %q, %v, %v; want not-found", cp, spec, ok, err)
	}
}

// A non-empty initiative files the Checkpoint with --parent; a closed or
// non-Initiative target, or an empty one under required, is refused with no create.
func TestNewSurgeryInitiative(t *testing.T) {
	calls, _ := surgeryHarness(t, "")
	orun := run
	run = func(args ...string) (string, error) {
		if args[0] == "list" {
			return `[{"id":"ini","status":"open","labels":["kind:initiative"]},{"id":"old","status":"closed","labels":["kind:initiative"]},{"id":"ch","status":"open","labels":["kind:chart"]}]`, nil
		}
		return orun(args...)
	}
	if _, _, err := NewSurgery("T", "", "ini", true); err != nil {
		t.Fatal(err)
	}
	want := []string{"create", "--type", "epic", "--labels", "kind:checkpoint", "-s", "deferred", "--no-inherit-labels",
		"--parent", "ini", "--title", "T", "--description", "", "--silent"}
	if got := (*calls)[0]; !reflect.DeepEqual(got, want) {
		t.Errorf("argv = %v\nwant %v", got, want)
	}
	*calls = nil
	for _, c := range []struct {
		ini      string
		required bool
	}{{"old", false}, {"ch", false}, {"nope", true}, {"", true}} {
		if _, _, err := NewSurgery("T", "", c.ini, c.required); err == nil {
			t.Errorf("NewSurgery(%q, required=%v) = nil, want a refusal", c.ini, c.required)
		}
	}
	for _, c := range *calls {
		if c[0] == "create" {
			t.Errorf("a refused NewSurgery created: %v", c)
		}
	}
}

// A failure at each step from the Checkpoint create onward deletes what was made: no ids
// come back and the error says nothing was filed. A failing delete returns the leftovers.
func TestNewSurgeryFailureLeavesNothing(t *testing.T) {
	for failAt, deleted := range map[string]string{
		"cp-create": "", "label": "ws-cp", "sg-create": "ws-cp", "cut": "ws-cp ws-sg", "publish": "ws-cp ws-sg",
	} {
		calls, _ := surgeryHarness(t, failAt)
		sg, cp, err := NewSurgeryUnder("T", "", "", false, AcceptedRace("test", "0: x"))
		if err == nil || sg != "" || cp != "" || !strings.Contains(err.Error(), "nothing filed") {
			t.Errorf("fail at %s: = %q, %q, %v; want nothing filed", failAt, sg, cp, err)
		}
		got := ""
		for _, c := range *calls {
			if c[0] == "delete" {
				got = strings.Join(c[1:len(c)-1], " ")
			}
		}
		if got != deleted {
			t.Errorf("fail at %s: deleted %q, want %q", failAt, got, deleted)
		}
	}
	// the cleanup delete failing too: the ids that remain come back
	for _, failAt := range []string{"delete"} {
		surgeryHarness(t, failAt)
		run0 := run
		run = func(args ...string) (string, error) {
			if args[0] == "update" && len(args) > 2 && args[2] == "--add-label" {
				return "", errors.New("boom") // force a failure at the label step
			}
			return run0(args...)
		}
		sg, cp, err := NewSurgeryUnder("T", "", "", false, AcceptedRace("test", "0: x"))
		if err == nil || cp != "ws-cp" || sg != "" || !strings.Contains(err.Error(), "cleanup failed") {
			t.Errorf("failing delete: = %q, %q, %v; want the leftover Checkpoint", sg, cp, err)
		}
	}
}

// SurgeriesOf returns every Surgery child, closed and abandoned included, in
// creation order whatever order bd lists them in, ignoring other kinds.
func TestSurgeriesOf(t *testing.T) {
	orun := run
	t.Cleanup(func() { run = orun })
	run = func(args ...string) (string, error) {
		if args[0] != "children" || args[1] != "ws-cp" {
			t.Fatalf("SurgeriesOf ran %v, want a bd children read of ws-cp", args)
		}
		return `[{"id":"mc-b","status":"open","labels":["kind:build"],"created_at":"2026-01-01T00:00:00Z"},
{"id":"sg-2","title":"second","status":"open","labels":["kind:surgery"],"created_at":"2026-01-03T00:00:00Z"},
{"id":"sg-1","title":"first","status":"closed","close_reason":"abandoned: none","labels":["kind:surgery"],"created_at":"2026-01-02T00:00:00Z"}]`, nil
	}
	got, err := SurgeriesOf("ws-cp")
	if err != nil || len(got) != 2 || got[0].ID != "sg-1" || got[1].ID != "sg-2" || got[0].Title != "first" {
		t.Errorf("SurgeriesOf = %+v, %v; want sg-1, sg-2 in creation order", got, err)
	}
}

// A Checkpoint's Review is due when it is drained (Spec D8, FRs 28–31):
// no Build, Critique, Conflict, Surgery or Review open or holding a live effort
// ref, no open pivot, and no Approval at head. A stale Approval doesn't hold it.
func TestReviewDue(t *testing.T) {
	orun, orefs := run, effortRefs
	t.Cleanup(func() { run, effortRefs = orun, orefs })
	kid := func(id, status string, kind contract.Kind, body string) string {
		return `{"id":"` + id + `","status":"` + status + `","labels":["kind:` + string(kind) + `"],"parent":"ws-cp","description":"` + body + `"}`
	}
	kidReason := func(id string, kind contract.Kind, body, reason string) string {
		return `{"id":"` + id + `","status":"closed","close_reason":"` + reason + `","labels":["kind:` + string(kind) + `"],"parent":"ws-cp","description":"` + body + `"}`
	}
	atHead := func(body, branch string) bool { return body == "Commit: tip" && branch == "checkpoint/ws-cp" }
	for _, tc := range []struct {
		name    string
		kids    []string
		efforts *git.EffortSet
		pivots  string
		want    bool
	}{
		{"drained", []string{kid("b1", "closed", contract.KindBuild, ""), kid("c1", "closed", contract.KindCritique, "")}, nil, "[]", true},
		{"open build", []string{kid("b1", "closed", contract.KindBuild, ""), kid("b2", "in_progress", contract.KindBuild, "")}, nil, "[]", false},
		{"open surgery", []string{kid("s1", "open", contract.KindSurgery, "")}, nil, "[]", false},
		{"open review", []string{kid("b1", "closed", contract.KindBuild, ""), kid("r1", "open", contract.KindReview, "")}, nil, "[]", false},
		{"open forge review", []string{kid("b1", "closed", contract.KindBuild, ""), kid("f1", "open", contract.KindForgeReview, "")}, nil, "[]", false},
		{"closed forge review", []string{kid("b1", "closed", contract.KindBuild, ""), kid("f1", "closed", contract.KindForgeReview, "")}, nil, "[]", true},
		{"closed child with live ref", []string{kid("b1", "closed", contract.KindBuild, "")}, &git.EffortSet{Branches: map[string]bool{"b1": true}}, "[]", false},
		{"closed child with integrated ref", []string{kid("b1", "closed", contract.KindBuild, "")}, &git.EffortSet{Branches: map[string]bool{"b1": true}, Integrated: map[string]bool{"b1": true}}, "[]", true},
		{"open pivot", []string{kid("b1", "closed", contract.KindBuild, "")}, nil,
			`[{"id":"p1","status":"open","labels":["kind:pivot"]}]`, false},
		{"approved approval at head", []string{kid("b1", "closed", contract.KindBuild, ""), kidReason("a1", contract.KindApproval, "Commit: tip", "approved")}, nil, "[]", false},
		{"rework approval at head", []string{kid("b1", "closed", contract.KindBuild, ""), kidReason("a1", contract.KindApproval, "Commit: tip", "rework: mc-1")}, nil, "[]", true},
		{"obsoleted approval at head", []string{kid("b1", "closed", contract.KindBuild, ""), kidReason("a1", contract.KindApproval, "Commit: tip", ApprovalObsoletedReason)}, nil, "[]", true},
		{"obsolete: approval at head", []string{kid("b1", "closed", contract.KindBuild, ""), kidReason("a1", contract.KindApproval, "Commit: tip", "obsolete: x")}, nil, "[]", true},
		{"empty-reason approval at head", []string{kid("b1", "closed", contract.KindBuild, ""), kid("a1", "closed", contract.KindApproval, "Commit: tip")}, nil, "[]", true},
		{"open approval at head", []string{kid("b1", "closed", contract.KindBuild, ""), kid("a1", "open", contract.KindApproval, "Commit: tip")}, nil, "[]", false},
		{"stale approval", []string{kid("b1", "closed", contract.KindBuild, ""), kid("a1", "closed", contract.KindApproval, "Commit: old")}, nil, "[]", true},
		{"no members yet", nil, nil, "[]", false},
	} {
		run = func(args ...string) (string, error) {
			if args[0] == "children" {
				return "[" + strings.Join(tc.kids, ",") + "]", nil
			}
			return tc.pivots, nil
		}
		effortRefs = func() (*git.EffortSet, error) { return tc.efforts, nil }
		if got, err := ReviewDue("ws-cp", nil, atHead); err != nil || got != tc.want {
			t.Errorf("%s: ReviewDue = %v, %v; want %v", tc.name, got, err, tc.want)
		}
	}
}

// joinFake fakes bd for NewSurgeryOn: show returns cp, children kids, dep list pivots.
func joinFake(t *testing.T, show, kids, pivots string) *[][]string {
	t.Helper()
	orun, oactor := run, actor
	t.Cleanup(func() { run, actor = orun, oactor })
	actor = func() string { return "alice" }
	calls := &[][]string{}
	run = func(args ...string) (string, error) {
		*calls = append(*calls, args)
		switch args[0] {
		case "show":
			if show == "" {
				return "", errors.New("bd show: exit 1: Issue x not found")
			}
			return show, nil
		case "children":
			return kids, nil
		case "dep":
			return pivots, nil
		case "create":
			return "ws-sg", nil
		}
		return "[]", nil
	}
	return calls
}

// NewSurgeryOn (Spec D2): each refusal text, the refusal order when several apply,
// and a success that spawns+claims a child with no Checkpoint create or branch cut.
func TestNewSurgeryOn(t *testing.T) {
	cp := func(kind, status string) string {
		return `[{"id":"ws-cp","status":"` + status + `","labels":["kind:` + kind + `"]}]`
	}
	landing := `{"id":"ws-l","status":"open","labels":["kind:landing"]}`
	conflict := `{"id":"ws-c","status":"open","labels":["kind:conflict"]}`
	baseTip := `{"id":"ws-k","status":"open","labels":["kind:critique"],"description":"Base: aaa\nTip: bbb"}`
	baseOnly := `{"id":"ws-k","status":"open","labels":["kind:critique"],"description":"Base: aaa"}`
	surgery := `{"id":"ws-s","status":"in_progress","labels":["kind:surgery"]}`
	closedSurgery := `{"id":"ws-s","status":"closed","labels":["kind:surgery"]}`
	pivot := `[{"id":"ws-p","status":"open","labels":["kind:pivot"]}]`
	for _, tc := range []struct {
		name, show, kids, pivots, want string
	}{
		{"missing", "", "[]", "[]", "no such bead ws-cp"},
		{"not a checkpoint", cp("build", "open"), "[]", "[]", "ws-cp is not a Checkpoint"},
		{"landing", cp("checkpoint", "open"), "[" + landing + "]", "[]", "ws-cp is landing — no surgery while a Landing is live"},
		{"pivot", cp("checkpoint", "open"), "[]", pivot, "ws-cp is frozen at a pivot gate — resolve the pivot first"},
		{"conflict", cp("checkpoint", "open"), "[" + conflict + "]", "[]", "ws-cp has an open Conflict Critique rewriting its branch — wait for it to publish"},
		{"base+tip", cp("checkpoint", "open"), "[" + baseTip + "]", "[]", "ws-cp has an open Base+Tip Critique rewriting its branch — wait for it to publish"},
		{"open surgery", cp("checkpoint", "open"), "[" + surgery + "]", "[]", "ws-cp already has open Surgery ws-s — l to resume"},
		{"closed", cp("checkpoint", "closed"), "[]", "[]", "ws-cp is closed — file on a new Checkpoint instead"},
		// order: landing > pivot > rewriting > surgery > closed
		{"landing beats pivot", cp("checkpoint", "closed"), "[" + landing + "," + surgery + "]", pivot, "ws-cp is landing — no surgery while a Landing is live"},
		{"pivot beats rewriting", cp("checkpoint", "closed"), "[" + conflict + "," + surgery + "]", pivot, "ws-cp is frozen at a pivot gate — resolve the pivot first"},
		{"rewriting beats surgery", cp("checkpoint", "closed"), "[" + baseTip + "," + surgery + "]", "[]", "ws-cp has an open Base+Tip Critique rewriting its branch — wait for it to publish"},
		{"surgery beats closed", cp("checkpoint", "closed"), "[" + surgery + "]", "[]", "ws-cp already has open Surgery ws-s — l to resume"},
	} {
		joinFake(t, tc.show, tc.kids, tc.pivots)
		id, err := NewSurgeryOn("ws-cp", "T", "")
		var r JoinRefusal
		if !errors.As(err, &r) || string(r) != tc.want || id != "" {
			t.Errorf("%s: got %q, %v; want refusal %q", tc.name, id, err, tc.want)
		}
	}

	// Not refusing: a Base-only Critique, a closed Surgery, an open Build.
	batches := &[]string{}
	defer swapBatch(func(sc string) error { *batches = append(*batches, sc); return nil })()
	calls := joinFake(t, cp("checkpoint", "open"), "["+baseOnly+","+closedSurgery+`,{"id":"ws-b","status":"open","labels":["kind:build"]},{"id":"ws-other","status":"deferred","labels":["kind:build","drafted-by:ws-cp"]}]`, "[]")
	id, err := NewSurgeryOn("ws-cp", "Tweak", "dim")
	if err != nil || id != "ws-sg" {
		t.Fatalf("NewSurgeryOn = %q, %v", id, err)
	}
	var creates int
	for _, c := range *calls {
		switch {
		case c[0] == "create" && slices.Contains(c, "--parent") && slices.Contains(c, "kind:surgery,drafted-by:ws-cp") && slices.Contains(c, "deferred"):
			creates++
		case c[0] == "create":
			t.Errorf("unexpected create %v", c)
		case c[0] == "update" && c[1] == "ws-sg":
			t.Errorf("separate claim %v: the batch claims", c)
		case c[0] == "delete":
			t.Errorf("unexpected delete %v", c)
		}
	}
	if b := (*batches)[0]; strings.Contains(b, "ws-other") {
		t.Errorf("batch %q names the sibling Draft", b)
	}
	if creates != 1 {
		t.Errorf("creates=%d, want 1 Draft (calls %v)", creates, *calls)
	}
	if len(*batches) != 1 || !strings.Contains((*batches)[0], "update ws-sg status=open") || !strings.Contains((*batches)[0], "update ws-sg status=in_progress assignee=\"alice\"") {
		t.Errorf("batches = %q, want one opening and claiming ws-sg", *batches)
	}
}

// A failed publish deletes only the join's own Draft: a sibling Draft of the same
// Checkpoint is never named, and a failed delete names the leftover id.
func TestNewSurgeryOnFailedPublish(t *testing.T) {
	cpJSON := `[{"id":"ws-cp","status":"open","labels":["kind:checkpoint"]}]`
	sibling := `[{"id":"ws-other","status":"deferred","labels":["kind:build","drafted-by:ws-cp"]}]`
	for _, delErr := range []bool{false, true} {
		calls := joinFake(t, cpJSON, sibling, "[]")
		defer swapBatch(func(string) error { return errors.New("boom") })()
		inner := run
		run = func(args ...string) (string, error) {
			if args[0] == "delete" && delErr {
				*calls = append(*calls, args)
				return "", errors.New("no delete")
			}
			return inner(args...)
		}
		id, err := NewSurgeryOn("ws-cp", "T", "")
		if err == nil {
			t.Fatalf("delErr=%v: want an error", delErr)
		}
		if (id != "") != delErr {
			t.Errorf("delErr=%v: id = %q; want the leftover id only when the delete failed", delErr, id)
		}
		var dels []string
		for _, c := range *calls {
			if c[0] == "delete" {
				dels = append(dels, strings.Join(c, " "))
			}
		}
		if len(dels) != 1 || !strings.Contains(dels[0], "ws-sg") || strings.Contains(dels[0], "ws-other") {
			t.Errorf("deletes = %q, want exactly ws-sg", dels)
		}
	}
}
// A nested leaf's closed-but-unintegrated effort lives in its child repo: the
// union EffortRefsAcross reads holds the container from draining (Spec FR 45).
func TestNestedClosedEffortHoldsTheContainer(t *testing.T) {
	ws := t.TempDir()
	g := func(dir string, args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e.com", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	child := filepath.Join(ws, "child")
	os.MkdirAll(child, 0o755)
	os.MkdirAll(filepath.Join(ws, ".mugicrew"), 0o755)
	os.WriteFile(filepath.Join(ws, ".mugicrew", "config.toml"), []byte("[context.child]\nrepo = \"child\"\n"), 0o644)
	g(ws, "init", "-q", "-b", "main")
	g(child, "init", "-q", "-b", "main")
	g(child, "commit", "-q", "--allow-empty", "-m", "root")
	g(child, "branch", "effort/mc-1.2")
	t.Chdir(ws)

	refs, err := EffortRefsAcross()
	if err != nil || !refs.Branches["mc-1.2"] {
		t.Fatalf("EffortRefsAcross = %v, %v; want mc-1.2 from the child", refs, err)
	}
	orun := run
	t.Cleanup(func() { run = orun })
	run = func(...string) (string, error) {
		return `[{"id":"mc-1.2","title":"unintegrated","status":"closed","labels":["kind:build"],"parent":"mc-1"}]`, nil
	}
	if n, err := OpenChildren("mc-1", refs); err != nil || n != 1 {
		t.Errorf("OpenChildren over the union = %d, %v; want 1", n, err)
	}
}

// A declared child that is not checked out contributes no refs and no error: the
// Workspace's own efforts still come back so its containers can drain.
func TestEffortRefsAcrossSkipsAbsentChild(t *testing.T) {
	ws := t.TempDir()
	g := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", ws, "-c", "user.email=t@e.com", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	os.MkdirAll(filepath.Join(ws, ".mugicrew"), 0o755)
	os.WriteFile(filepath.Join(ws, ".mugicrew", "config.toml"), []byte("[context.child]\nrepo = \"child\"\n"), 0o644)
	g("init", "-q", "-b", "main")
	g("commit", "-q", "--allow-empty", "-m", "root")
	g("branch", "effort/mc-1.1")
	t.Chdir(ws)

	refs, err := EffortRefsAcross()
	if err != nil || !refs.Branches["mc-1.1"] {
		t.Fatalf("EffortRefsAcross = %v, %v; want mc-1.1 from the Workspace", refs, err)
	}
}

// A caller-given effort set is the only effort read: DrainBlockers reaches neither
// git nor the declared-repo table (Spec FR 46).
func TestDrainBlockersWithAGivenSetReadsNoRefs(t *testing.T) {
	orun, orefs := run, effortRefs
	t.Cleanup(func() { run, effortRefs = orun, orefs })
	run = func(...string) (string, error) {
		return `[{"id":"mc-1.1","title":"x","status":"closed","labels":["kind:build"],"parent":"mc-1"}]`, nil
	}
	effortRefs = func() (*git.EffortSet, error) { t.Error("effortRefs read despite a given set"); return nil, nil }
	if open, held, err := DrainBlockers("mc-1", git.NewEffortSet()); err != nil || open != 0 || len(held) != 0 {
		t.Errorf("DrainBlockers = %d, %v, %v; want none", open, held, err)
	}
}

// NewInitiative is an unparented kind:initiative epic: no drafted-by, status, parent
// or deps; Signal and Rollback stay tasks.
func TestNewInitiativeArgs(t *testing.T) {
	var got []string
	orun := run
	t.Cleanup(func() { run = orun })
	run = func(args ...string) (string, error) { got = args; return "mc-9", nil }

	id, err := NewInitiative("Initiative: seed", "the body", "")
	if err != nil || id != "mc-9" {
		t.Fatalf("NewInitiative = %q, %v", id, err)
	}
	if i := slices.Index(got, "--type"); i < 0 || got[i+1] != "epic" {
		t.Errorf("want --type epic: %v", got)
	}
	if i := slices.Index(got, "--labels"); i < 0 || got[i+1] != "kind:initiative" {
		t.Errorf("want only kind:initiative: %v", got)
	}
	for _, f := range []string{"--parent", "--deps", "--status"} {
		if slices.Contains(got, f) {
			t.Errorf("unexpected %s: %v", f, got)
		}
	}
	for _, a := range got {
		if strings.Contains(a, "drafted-by") {
			t.Errorf("drafted-by in %v", got)
		}
	}
	if !slices.Contains(got, "--no-inherit-labels") || titleArg(got) != "seed" || !slices.Contains(got, "the body") {
		t.Errorf("argv %v", got)
	}
	for _, a := range [][]string{successorCreateArgs("", Successor{Kind: contract.KindRollback, Title: "t", Description: "b"})} {
		if i := slices.Index(a, "--type"); a[i+1] != "task" {
			t.Errorf("want --type task: %v", a)
		}
	}
}

// RefsAcross reads checkpoint/<id> tips beside efforts, a nested Checkpoint's from the
// repo that declares it, in the same for-each-ref.
func TestRefsAcrossReadsCheckpointTipsPerRepo(t *testing.T) {
	ws := t.TempDir()
	child := filepath.Join(ws, "child")
	os.MkdirAll(child, 0o755)
	os.MkdirAll(filepath.Join(ws, ".mugicrew"), 0o755)
	os.WriteFile(filepath.Join(ws, ".mugicrew", "config.toml"), []byte("[context.child]\nrepo = \"child\"\n"), 0o644)
	g := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e.com", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	g(ws, "init", "-q", "-b", "main")
	g(ws, "commit", "-q", "--allow-empty", "-m", "root")
	g(ws, "branch", "checkpoint/mc-1")
	g(ws, "branch", "effort/mc-1.1")
	g(child, "init", "-q", "-b", "main")
	g(child, "commit", "-q", "--allow-empty", "-m", "root")
	g(child, "branch", "checkpoint/mc-2.1")
	t.Chdir(ws)

	efforts, tips, err := RefsAcross()
	if err != nil || !efforts.Branches["mc-1.1"] || len(efforts.Branches) != 1 {
		t.Fatalf("efforts = %v, %v", efforts, err)
	}
	want := map[string]string{"mc-1": g(ws, "rev-parse", "checkpoint/mc-1"), "mc-2.1": g(child, "rev-parse", "checkpoint/mc-2.1")}
	if !maps.Equal(tips, want) {
		t.Errorf("tips = %v, want %v", tips, want)
	}
}

// The Initiative constructor carries the ref in its one create.
func TestNewInitiativeCarriesRef(t *testing.T) {
	var got []string
	orun := run
	t.Cleanup(func() { run = orun })
	run = func(args ...string) (string, error) { got = args; return "mc-9", nil }
	if _, err := NewInitiative("Initiative: seed", "b", "PROJ-1"); err != nil {
		t.Fatal(err)
	}
	if i := slices.Index(got, "--external-ref"); i < 0 || got[i+1] != "PROJ-1" {
		t.Errorf("want --external-ref PROJ-1: %v", got)
	}
}

// The by-ref lookup spans every status and keeps only exact kind:initiative matches.
func TestInitiativesByRef(t *testing.T) {
	var got []string
	orun := run
	t.Cleanup(func() { run = orun })
	run = func(args ...string) (string, error) {
		got = args
		return `[{"id":"a","status":"closed","labels":["kind:initiative"],"external_ref":"PROJ-1"},
{"id":"b","status":"open","labels":["kind:signal"],"external_ref":"PROJ-1"},
{"id":"c","status":"open","labels":["kind:initiative"],"external_ref":"proj-1"}]`, nil
	}
	hits, err := InitiativesByRef("PROJ-1")
	if err != nil || len(hits) != 1 || hits[0].ID != "a" {
		t.Fatalf("hits = %+v, %v; want only a", hits, err)
	}
	if want := []string{"list", "--all", "-n", "0", "--external-ref", "PROJ-1", "--json"}; !slices.Equal(got, want) {
		t.Errorf("argv = %v, want %v", got, want)
	}
}

// LatchOf lists without --all (a closed latch must not count), keeps a Draft
// kind:latch with the exact ref, and skips other kinds carrying the same ref.
func TestLatchOfIgnoresClosedAndOtherKinds(t *testing.T) {
	var argv []string
	orun := run
	t.Cleanup(func() { run = orun })
	run = func(args ...string) (string, error) {
		argv = args
		return `[{"id":"mc-s","labels":["kind:signal"],"external_ref":"jira-latch-ABC-1"},
{"id":"mc-x","labels":["kind:latch"],"external_ref":"jira-latch-ABC-10"},
{"id":"mc-l","status":"deferred","labels":["kind:latch"],"external_ref":"jira-latch-ABC-1"}]`, nil
	}
	got, ok, err := LatchOf("jira-latch-ABC-1")
	if err != nil || !ok || got.ID != "mc-l" {
		t.Fatalf("LatchOf = %+v, %v, %v", got, ok, err)
	}
	if want := []string{"list", "-n", "50", "--external-ref", "jira-latch-ABC-1", "--json"}; !reflect.DeepEqual(argv, want) {
		t.Errorf("argv = %v, want %v", argv, want)
	}
	run = func(...string) (string, error) {
		return `[{"id":"mc-s","labels":["kind:signal"],"external_ref":"jira-latch-ABC-1"}]`, nil
	}
	if _, ok, _ := LatchOf("jira-latch-ABC-1"); ok {
		t.Error("a kind:signal bead counted as the latch")
	}
}

// Fetch-by-id always passes --all (closed ids silently return nothing without it)
// and never --brief (Approvals read Description).
func TestListByIDFlags(t *testing.T) {
	orun := run
	t.Cleanup(func() { run = orun })
	var argv []string
	run = func(args ...string) (string, error) {
		argv = args
		return `[{"id":"a","status":"closed","description":"body"}]`, nil
	}
	got, err := ListByID([]string{"a", "b"})
	if err != nil || len(got) != 1 || got[0].Description != "body" {
		t.Fatalf("ListByID = %v, %v", got, err)
	}
	if j := strings.Join(argv, " "); j != "list --all -n 0 --id a,b --json" {
		t.Errorf("argv = %q", j)
	}
	argv = nil
	if got, _ := ListByID(nil); got != nil || argv != nil {
		t.Error("no ids must not shell out")
	}
}

// The ancestor walk sends the id with its dotted prefixes, then follows a parent
// that is not a prefix (mc-t72m.6's parent is mc-8ymw).
func TestListWithAncestorsFollowsNonDottedParent(t *testing.T) {
	orun := run
	t.Cleanup(func() { run = orun })
	var calls []string
	run = func(args ...string) (string, error) {
		ids := args[5]
		calls = append(calls, ids)
		switch ids {
		case "mc-t72m.6,mc-t72m":
			return `[{"id":"mc-t72m.6","status":"closed","parent":"mc-8ymw"}]`, nil
		case "mc-8ymw":
			return `[{"id":"mc-8ymw","status":"closed"}]`, nil
		}
		return "[]", nil
	}
	got, err := ListWithAncestors("mc-t72m.6")
	if err != nil || len(got) != 2 {
		t.Fatalf("got %v, %v", got, err)
	}
	if want := []string{"mc-t72m.6,mc-t72m", "mc-8ymw"}; !reflect.DeepEqual(calls, want) {
		t.Errorf("calls = %v, want %v", calls, want)
	}
}

// Closed word search sends the longest word to bd search, matches the rest
// client-side, and fetches the survivors in full by id.
func TestSearchClosedFiltersRemainingWordsAndFetchesByID(t *testing.T) {
	orun := run
	t.Cleanup(func() { run = orun })
	var calls [][]string
	run = func(args ...string) (string, error) {
		calls = append(calls, args)
		if args[0] == "search" {
			return `[{"id":"mc-1","title":"Fix login bug","status":"closed"},{"id":"mc-2","title":"Fix logout","status":"closed"}]`, nil
		}
		return `[{"id":"mc-1","title":"Fix login bug","status":"closed","parent":"mc-0"}]`, nil
	}
	got, err := SearchClosed("fix BUG login")
	if err != nil || len(got) != 1 || got[0].Parent != "mc-0" {
		t.Fatalf("got %v, %v", got, err)
	}
	if want := []string{"search", "login", "-s", "closed", "-n", "0", "--json"}; !reflect.DeepEqual(calls[0], want) {
		t.Errorf("search call = %v", calls[0])
	}
	if c := calls[1]; c[0] != "list" || !slices.Contains(c, "--all") || !slices.Contains(c, "mc-1") || slices.Contains(c, "--brief") {
		t.Errorf("fetch call = %v", c)
	}
}

func TestRationaleFrom(t *testing.T) {
	cs := []Comment{{Text: "Rationale: first"}, {Text: "Not built: x"}, {Text: "  Rationale:  newest \n"}, {Text: "hi"}}
	if got := rationaleFrom(cs); got != "newest" {
		t.Errorf("rationaleFrom = %q, want newest", got)
	}
	if got := rationaleFrom([]Comment{{Text: "Not built: x"}}); got != "" {
		t.Errorf("rationaleFrom with none = %q, want empty", got)
	}
}

func TestNotBuiltFrom(t *testing.T) {
	cs, _ := parseComments([]byte(`[{"text":"Not built: old"},{"text":"hi"},{"text":"  Not built:  no repo \n"}]`))
	if got := notBuiltFrom(cs); got != "no repo" {
		t.Errorf("got %q", got)
	}
	if got := notBuiltFrom([]Comment{{Text: "hi"}}); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestParseComments(t *testing.T) {
	js := `[{"id":"1","issue_id":"mc-x","author":"Franky","text":"first **b**","created_at":"2026-10-17T09:00:00Z"},{"id":"2","issue_id":"mc-x","author":"Alice","text":"second","created_at":"2026-10-17T10:00:00Z"}]`
	cs, err := parseComments([]byte(js))
	if err != nil || len(cs) != 2 {
		t.Fatalf("%v %v", cs, err)
	}
	if c := cs[0]; c.Author != "Franky" || c.Text != "first **b**" || !c.Created.Equal(time.Date(2026, 10, 17, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("got %+v", c)
	}
	if _, err := parseComments([]byte(`nope`)); err == nil {
		t.Error("want a decode error")
	}
}

// anchorRig stubs AnchorSeams over one Spec bead; calls logs every seam touched
// ("tip <repo>", "fetch <repo>") and body is the bead's description as written.
func anchorRig(strategy, body string, landedErr error) (AnchorSeams, *[]string, *string) {
	var calls []string
	return AnchorSeams{
		Strategy: func() (string, error) { return strategy, nil },
		Show:     func(string) (Bead, error) { return Bead{Description: body}, nil },
		SetDescription: func(_, b string, _ Serializer) error {
			body = b
			return nil
		},
		Fetch:     func() (string, error) { calls = append(calls, "fetch ws"); return "forge", nil },
		RepoFetch: func(r git.Repo) (string, error) { calls = append(calls, "fetch "+string(r)); return "kidforge", nil },
		Landed: func(git.Repo, string) (string, error) {
			if landedErr != nil {
				return "", landedErr
			}
			return "legacy", nil
		},
		Tip: func(r git.Repo) (string, error) {
			calls = append(calls, "tip "+string(r))
			return "tip" + string(r), nil
		},
	}, &calls, &body
}

// Anchor is one path under every strategy: an existing pin wins untouched, a legacy
// trailer wins unpinned, else the strategy's tip is pinned.
func TestAnchor(t *testing.T) {
	notLanded := git.ErrNotLanded
	for _, tc := range []struct {
		name, strategy, body string
		r                    git.Repo
		landedErr            error
		wantSha, wantBody    string
		wantCalls            []string
		wantErr              bool
	}{
		{"existing pin", git.LandStrategyLocal, "b\nAnchor: abc\n", "", notLanded, "abc", "b\nAnchor: abc\n", nil, false},
		{"legacy trailer", git.LandStrategyLocal, "b\n", "", nil, "legacy", "b\n", nil, false},
		{"local workspace tip", git.LandStrategyLocal, "b\n", "", notLanded, "tip", "b\nAnchor: tip\n", []string{"tip "}, false},
		{"local child tip", git.LandStrategyLocal, "b\n", "kid", notLanded, "tipkid", "b\nAnchor: tipkid\n", []string{"tip kid"}, false},
		{"gitlab fetched", git.LandStrategyGitlab, "b\n", "", notLanded, "forge", "b\nAnchor: forge\n", []string{"fetch ws"}, false},
		{"gitlab child fetched", git.LandStrategyGitlab, "b\n", "kid", notLanded, "kidforge", "b\nAnchor: kidforge\n", []string{"fetch kid"}, false},
		{"trailer error", git.LandStrategyLocal, "b\n", "", errors.New("git broke"), "", "b\n", nil, true},
	} {
		s, calls, body := anchorRig(tc.strategy, tc.body, tc.landedErr)
		sha, err := Anchor(s, tc.r, "x", "Spec: x")
		if (err != nil) != tc.wantErr || sha != tc.wantSha || *body != tc.wantBody || !slices.Equal(*calls, tc.wantCalls) {
			t.Errorf("%s: sha=%q err=%v body=%q calls=%v, want sha=%q body=%q calls=%v", tc.name, sha, err, *body, *calls, tc.wantSha, tc.wantBody, tc.wantCalls)
		}
	}
}

// NewCheckup (ADR 0272 §2): an unparented kind:checkup create carrying the target's
// context and repo stamp and the related edge in that one call (no dep add); the
// body names the target and the --problem line; a failed create returns no id.
func TestNewCheckup(t *testing.T) {
	var calls [][]string
	orun := run
	t.Cleanup(func() { run = orun })
	fail := ""
	run = func(args ...string) (string, error) {
		calls = append(calls, args)
		if args[0] == fail {
			return "", errors.New("boom")
		}
		return "ws-ck", nil
	}
	target := Bead{ID: "ws-t", Title: "Odd bead", Labels: []string{"kind:build", "context:vendor", "repo:vendor/x"}}
	id, err := NewCheckup(target, "wrong edge")
	if err != nil || id != "ws-ck" {
		t.Fatalf("NewCheckup = %q, %v", id, err)
	}
	want := [][]string{
		{"create", "--type", "task", "--labels", "kind:checkup,context:vendor,repo:vendor/x", "--no-inherit-labels",
			"--deps", "related:ws-t", "--title", "Repair Odd bead", "--description", "Target: ws-t (Odd bead)\n\nProblem: wrong edge", "--silent"},
	}
	if !reflect.DeepEqual(calls, want) {
		t.Errorf("argv = %v\nwant %v", calls, want)
	}
	calls, fail = nil, "create"
	if id, err = NewCheckup(Bead{ID: "ws-t", Title: "T"}, ""); err == nil || id != "" {
		t.Errorf("failed create = %q, %v; want no id and an error", id, err)
	}
	if got := calls[0][slices.Index(calls[0], "--description")+1]; got != "Target: ws-t (T)" {
		t.Errorf("no --problem body = %q", got)
	}
}

// NewRetrospective: an unparented kind:discussion create carrying the related edge in
// that one call and no context/repo stamp even from a stamped target; a failed create
// returns no id.
func TestNewRetrospective(t *testing.T) {
	var calls [][]string
	orun := run
	t.Cleanup(func() { run = orun })
	fail := ""
	run = func(args ...string) (string, error) {
		calls = append(calls, args)
		if args[0] == fail {
			return "", errors.New("boom")
		}
		return "ws-rt", nil
	}
	target := Bead{ID: "ws-t", Title: "Done spec", Labels: []string{"kind:spec", "context:vendor", "repo:vendor/x"}}
	id, err := NewRetrospective(target, []string{"ws-t", "ws-x"})
	if err != nil || id != "ws-rt" {
		t.Fatalf("NewRetrospective = %q, %v", id, err)
	}
	want := [][]string{
		{"create", "--type", "task", "--labels", "kind:discussion", "--no-inherit-labels",
			"--deps", "related:ws-t", "--title", "Retrospective Done spec", "--description", "A Robin retrospective on ws-t, started from the TUI.\nTarget: ws-t\nSpine: ws-t ws-x", "--silent"},
	}
	if !reflect.DeepEqual(calls, want) {
		t.Errorf("argv = %v\nwant %v", calls, want)
	}
	calls, fail = nil, "create"
	if id, err = NewRetrospective(target, nil); err == nil || id != "" {
		t.Errorf("failed create = %q, %v; want no id and an error", id, err)
	}
}

// An open Checkup is found by its related edge to the target, whatever else is open.
func TestOpenCheckupOn(t *testing.T) {
	beads := []Bead{
		{ID: "a", Kind: contract.KindCheckup, Status: "open", Related: []string{"other"}},
		{ID: "b", Kind: contract.KindErrand, Status: "open", Related: []string{"t"}},
		{ID: "c", Kind: contract.KindCheckup, Status: "closed", Related: []string{"t"}},
		{ID: "d", Kind: contract.KindCheckup, Status: "in_progress", Related: []string{"t"}},
	}
	if got, ok := openCheckupIn(beads, "t"); !ok || got.ID != "d" {
		t.Errorf("openCheckupIn = %v, %v; want d", got.ID, ok)
	}
	if _, ok := openCheckupIn(beads, "none"); ok {
		t.Error("found a Checkup on a target with none")
	}
}

func TestPausedCheckupRanksAfterRecovering(t *testing.T) {
	b := Bead{Labels: []string{"paused:integrate-conflict", "paused:checkup", "paused:recovering"}}
	if got := PausedCauses(b); !slices.Equal(got, []string{"recovering", "checkup", "integrate-conflict"}) {
		t.Errorf("PausedCauses = %v", got)
	}
}

// ErrandChildren counts a Spec's kind:errand dependents over discovered-from in every
// status, and ignores a non-errand row (a Signal) on the same edge.
func TestErrandChildrenCountsErrandsInEveryStatus(t *testing.T) {
	old := run
	t.Cleanup(func() { run = old })
	var got []string
	run = func(args ...string) (string, error) {
		got = args
		return `[
			{"id":"t1","status":"deferred","labels":["kind:errand"]},
			{"id":"t2","status":"open","labels":["kind:errand"]},
			{"id":"t3","status":"closed","labels":["kind:errand"]},
			{"id":"s1","status":"open","labels":["kind:signal"]}]`, nil
	}
	n, err := ErrandChildren("spec-1")
	if err != nil || n != 3 {
		t.Fatalf("ErrandChildren = %d, %v; want 3", n, err)
	}
	if want := []string{"dep", "list", "spec-1", "--direction=up", "--json", "-t", "discovered-from"}; !slices.Equal(got, want) {
		t.Errorf("argv = %v, want %v", got, want)
	}
}

func TestErrandChildrenPropagatesListError(t *testing.T) {
	old := run
	t.Cleanup(func() { run = old })
	run = func(...string) (string, error) { return "", errors.New("boom") }
	if _, err := ErrandChildren("spec-1"); err == nil {
		t.Error("a failing dep list must error")
	}
}

func TestNewLatchCreateArgvCarriesBlocksRefAndDraftedBy(t *testing.T) {
	gittest.InScratchRepo(t)
	file := func(draftedBy string, blocks ...string) []string {
		var created []string
		old := run
		t.Cleanup(func() { run = old })
		run = func(args ...string) (string, error) {
			switch args[0] {
			case "list":
				return "[]", nil
			case "create":
				created = args
				return "ws-new", nil
			}
			return "", errors.New("unexpected bd call " + strings.Join(args, " "))
		}
		id, found, err := NewLatch("t", "b", "jira-latch-ABC-1", draftedBy, blocks)
		if err != nil || found || id != "ws-new" {
			t.Fatalf("NewLatch = %q %v %v, want a fresh Latch", id, found, err)
		}
		return created
	}
	args := file("ws-me", "ws-a", "ws-b")
	i := slices.Index(args, "--deps")
	if i < 0 || args[i+1] != "blocks:ws-a,blocks:ws-b" {
		t.Errorf("args = %v, want --deps blocks:ws-a,blocks:ws-b", args)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"--external-ref jira-latch-ABC-1", "drafted-by:ws-me", "kind:latch", "-s deferred", "--no-inherit-labels"} {
		if !strings.Contains(joined, want) {
			t.Errorf("args missing %q: %v", want, args)
		}
	}
	if plain := strings.Join(file("", "ws-a"), " "); strings.Contains(plain, "drafted-by") {
		t.Errorf("no draftedBy still labelled: %s", plain)
	}
}

// A Checkup read in the list row shape carries its related target; the verb
// `mugicrew checkup close` reads that shape, since bd show's dependency shape
// (id + dependency_type) does not parse into Related.
func TestParseBeadsListRowCarriesRelated(t *testing.T) {
	blob := `[{"id":"mc-ck","status":"open","labels":["kind:checkup"],"dependencies":[{"issue_id":"mc-ck","depends_on_id":"mc-t","type":"related"}]}]`
	beads, err := parseBeads([]byte(blob))
	if err != nil || len(beads) != 1 || !slices.Equal(beads[0].Related, []string{"mc-t"}) {
		t.Errorf("beads %+v, err %v; want Related [mc-t]", beads, err)
	}
}

// behind-mainline ranks after not-built and before unmet (ADR 0420 amending ADR 0248 §2).
func TestPausedBehindMainlineRank(t *testing.T) {
	if i, j, k := slices.Index(PauseRank, PausedNotBuilt), slices.Index(PauseRank, PausedBehindMainline), slices.Index(PauseRank, PausedUnmet); !(i < j && j == k-1) {
		t.Errorf("PauseRank = %q", PauseRank)
	}
	b := Bead{Labels: []string{"paused:unmet", "paused:behind-mainline", "paused:not-built"}}
	if got, want := PausedCauses(b), []string{PausedNotBuilt, PausedBehindMainline, PausedUnmet}; !slices.Equal(got, want) {
		t.Errorf("PausedCauses = %q, want %q", got, want)
	}
}

func TestBehindMainlineFrom(t *testing.T) {
	cs, _ := parseComments([]byte(`[{"text":"Behind mainline: old"},{"text":"hi"},{"text":"  Behind mainline:  no helper \n"}]`))
	if got := behindMainlineFrom(cs); got != "no helper" {
		t.Errorf("got %q", got)
	}
	if got := behindMainlineFrom([]Comment{{Text: "Not built: x"}}); got != "" {
		t.Errorf("got %q", got)
	}
}

// The report counts only while no Not built: comment sits after it.
func TestBehindMainlineReportFrom(t *testing.T) {
	for name, c := range map[string]struct {
		cs   []Comment
		want string
	}{
		"behind newest":   {[]Comment{{Text: "Not built: a"}, {Text: "Behind mainline: b"}, {Text: "hi"}}, "b"},
		"not built newer": {[]Comment{{Text: "Behind mainline: b"}, {Text: "Not built: a"}}, ""},
		"none":            {[]Comment{{Text: "hi"}}, ""},
	} {
		if got := behindMainlineReportFrom(c.cs); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

// Under push the anchor pins the tip fetched from the remote's main (a second clone
// advanced it) with no gitlab seam; with the remote gone it pins local main.
func TestAnchorPushPinsFetchedTip(t *testing.T) {
	g := func(dir string, a ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e.com", "-c", "user.name=t"}, a...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	base := t.TempDir()
	bare, ws, other := filepath.Join(base, "r.git"), filepath.Join(base, "ws"), filepath.Join(base, "other")
	g(base, "init", "-q", "--bare", "-b", "main", bare)
	g(base, "init", "-q", "-b", "main", ws)
	g(ws, "commit", "--allow-empty", "-q", "-m", "init")
	g(ws, "remote", "add", "origin", bare)
	g(ws, "push", "-q", "origin", "main")
	g(base, "clone", "-q", bare, other)
	g(other, "commit", "--allow-empty", "-q", "-m", "ahead")
	g(other, "push", "-q", "origin", "main")
	want := g(other, "rev-parse", "HEAD")
	t.Chdir(ws)

	s, calls, body := anchorRig(git.LandStrategyPush, "b\n", git.ErrNotLanded)
	sha, err := Anchor(s, "", "x", "Spec: x")
	if err != nil || sha != want || *body != "b\nAnchor: "+want+"\n" || len(*calls) != 0 {
		t.Fatalf("sha=%q err=%v body=%q calls=%v; want the fetched tip %s and no gitlab seam", sha, err, *body, *calls, want)
	}

	g(ws, "remote", "set-url", "origin", filepath.Join(base, "gone.git"))
	s, _, body = anchorRig(git.LandStrategyPush, "b\n", git.ErrNotLanded)
	if sha, err = Anchor(s, "", "x", "Spec: x"); err != nil || sha != want {
		t.Fatalf("offline: sha=%q err=%v, want local main %s", sha, err, want)
	}
}

// Under push a Surgery fetches before anything is created or cut; a refused fetch
// files no Checkpoint and cuts no branch.
func TestNewSurgeryFetchesBeforeTheCut(t *testing.T) {
	calls, cuts := surgeryHarness(t, "")
	ofetch := fetchBeforeCut
	t.Cleanup(func() { fetchBeforeCut = ofetch })
	fetchBeforeCut = func() error { return errors.New("main is ahead") }
	if _, _, err := NewSurgery("Tweak", "p", "", false); err == nil || len(*calls) != 0 || len(*cuts) != 0 {
		t.Errorf("err = %v, calls = %v, cuts = %v; want the fetch error and no write", err, *calls, *cuts)
	}
	fetched := false
	fetchBeforeCut = func() error { fetched = len(*cuts) == 0; return nil }
	if _, _, err := NewSurgery("Tweak", "p", "", false); err != nil || !fetched || len(*cuts) != 1 {
		t.Errorf("err = %v, fetched before cut = %v, cuts = %v", err, fetched, *cuts)
	}
}

// A Surgery join on a Checkpoint another Device stamped refuses with the one line before
// anything is created or claimed; this Device's stamp, none and no sync remote join.
func TestNewSurgeryOnForeignDeviceStamp(t *testing.T) {
	t.Cleanup(PinActor("me@here"))
	for _, c := range []struct {
		name, stamp string
		sync, deny  bool
	}{{"other", "other", true, true}, {"mine", "here", true, false}, {"unstamped", "", true, false}, {"no remote", "other", false, false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Cleanup(PinSyncRemote(c.sync))
			labels := `"kind:checkpoint"`
			if c.stamp != "" {
				labels += `,"device:` + c.stamp + `"`
			}
			t.Cleanup(swapBatch(func(string) error { return nil }))
			calls := joinFake(t, `[{"id":"ws-cp","status":"open","labels":[`+labels+`]}]`, "[]", "[]")
			id, err := NewSurgeryOn("ws-cp", "T", "")
			var writes int
			for _, call := range *calls {
				if call[0] == "create" || call[0] == "update" {
					writes++
				}
			}
			if c.deny {
				var r JoinRefusal
				if !errors.As(err, &r) || string(r) != "branch on Device other" || id != "" || writes != 0 {
					t.Errorf("got %q, %v, %d writes; want the refusal and none", id, err, writes)
				}
			} else if err != nil || id == "" {
				t.Errorf("got %q, %v; want a join", id, err)
			}
		})
	}
}

// titleArg is the argv element after --title (Spec D3).
func titleArg(args []string) string {
	if i := slices.Index(args, "--title"); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

// Spec D5, D6: a repo = context stamps context: and repo: on the Checkpoint create, fetches
// in the child, reads the child's head and cuts there; the root repo is never fetched or cut.
func TestNewSurgeryInRepoContext(t *testing.T) {
	calls, cuts := surgeryHarness(t, "")
	ofetch, ochild, ofc := fetchBeforeCut, childRepoFor, fetchChildBeforeCut
	t.Cleanup(func() { fetchBeforeCut, childRepoFor, fetchChildBeforeCut = ofetch, ochild, ofc })
	fetchBeforeCut = func() error { t.Error("root fetch for a repo = context"); return nil }
	childRepoFor = func(dir string) (git.Repo, error) { return git.Repo("/ws/" + dir), nil }
	var fetched []git.Repo
	fetchChildBeforeCut = func(r git.Repo) error { fetched = append(fetched, r); return errors.New("main is ahead") }
	if _, _, err := NewSurgeryIn("T", "", "", "app", "apps/app", false, nil); err == nil || len(*calls) != 0 {
		t.Fatalf("refused child fetch: err = %v, calls = %v; want the error and no write", err, *calls)
	}
	fetchChildBeforeCut = func(r git.Repo) error { fetched = append(fetched, r); return nil }
	// /ws/apps/app is no real repo, so the child head read fails after the Drafts exist:
	// the failure path must clean up and never touch the root repo.
	if _, _, err := NewSurgeryIn("T", "", "", "app", "apps/app", false, nil); err == nil {
		t.Fatal("want the child head read to fail")
	}
	if got := (*calls)[0]; !slices.Contains(got, "kind:checkpoint,context:app,repo:apps/app") {
		t.Errorf("checkpoint create = %v, want context: and repo: labels", got)
	}
	if len(fetched) != 2 || fetched[1] != "/ws/apps/app" || len(*cuts) != 0 {
		t.Errorf("fetched = %v, root cuts = %v", fetched, *cuts)
	}
	last := (*calls)[len(*calls)-1]
	if last[0] != "delete" {
		t.Errorf("last call = %v, want the Drafts deleted after the failed child cut", last)
	}
}

// realChild points the harness's git legs at a real nested Workspace: the child repo is
// read, fetched and cut for real (git.Head and cutBranch stay stubs, so a root read or cut
// would show), and `bd show` of the Checkpoint Draft returns its context: label as bd would.
func realChild(t *testing.T, failAt string) (calls *[][]string, ws, kid string) {
	t.Helper()
	calls, _ = surgeryHarness(t, failAt)
	ws, kid = contextstest.Workspace(t)
	cutBranch = func(string, string) (bool, error) { t.Error("root cut for a repo = context"); return false, nil }
	git.Head = func(string) (string, error) { t.Error("root head read for a repo = context"); return "", nil }
	inner := run
	run = func(args ...string) (string, error) {
		if args[0] == "show" && args[1] == "ws-cp" {
			return `[{"id":"ws-cp","status":"open","labels":["kind:checkpoint","context:kid","repo:kid"]}]`, nil
		}
		return inner(args...)
	}
	return calls, ws, kid
}

// Spec FR 9, FR 10: a repo = context's Checkpoint is created with context: and repo:, its
// branch is cut in the child at the child's mainline head (none in the root), and one
// publish opens the Checkpoint and claims the Surgery.
func TestNewSurgeryInRepoContextCutsInChild(t *testing.T) {
	calls, ws, kid := realChild(t, "")
	sg, cp, err := NewSurgeryIn("T", "", "", "kid", "kid", false, nil)
	if err != nil || sg != "ws-sg" || cp != "ws-cp" {
		t.Fatalf("NewSurgeryIn = %q, %q, %v", sg, cp, err)
	}
	if got := (*calls)[0]; !slices.Contains(got, "kind:checkpoint,context:kid,repo:kid") {
		t.Errorf("checkpoint create = %v, want context: and repo: labels", got)
	}
	if got, want := contextstest.Git(t, kid, "rev-parse", "checkpoint/ws-cp"), contextstest.Git(t, kid, "rev-parse", "main"); got != want {
		t.Errorf("child branch at %s, want child main %s", got, want)
	}
	if got := contextstest.Git(t, ws, "branch", "--list", "checkpoint/ws-cp"); got != "" {
		t.Errorf("root repo has branch %q, want none", got)
	}
	batch := []string{"none", ""}
	for _, c := range *calls {
		if c[0] == "batch" {
			batch = c
		}
	}
	if batch[0] != "batch" || !strings.Contains(batch[1], "update ws-cp status=open") ||
		!strings.Contains(batch[1], "update ws-sg status=in_progress assignee=\"alice\"") {
		t.Errorf("publish = %v, want one batch opening the Checkpoint and claiming the Surgery", batch)
	}
}

// A failed publish deletes the Drafts and the branch from the child repo (found via the
// Checkpoint Draft's context: label), leaving nothing behind.
func TestNewSurgeryInRepoContextPublishFailureCleansChild(t *testing.T) {
	calls, ws, kid := realChild(t, "publish")
	sg, cp, err := NewSurgeryIn("T", "", "", "kid", "kid", false, nil)
	if err == nil || sg != "" || cp != "" || !strings.Contains(err.Error(), "nothing filed") {
		t.Fatalf("NewSurgeryIn = %q, %q, %v; want nothing filed", sg, cp, err)
	}
	if got := contextstest.Git(t, kid, "branch", "--list", "checkpoint/ws-cp"); got != "" {
		t.Errorf("child still has branch %q", got)
	}
	if got := contextstest.Git(t, ws, "branch", "--list", "checkpoint/ws-cp"); got != "" {
		t.Errorf("root repo has branch %q", got)
	}
	if last := (*calls)[len(*calls)-1]; last[0] != "delete" {
		t.Errorf("last call = %v, want the Drafts deleted", last)
	}
}

// A path = context puts only context: and cuts in the root repo.
func TestNewSurgeryInPathContext(t *testing.T) {
	calls, cuts := surgeryHarness(t, "")
	if _, _, err := NewSurgeryIn("T", "", "", "docs", "", false, nil); err != nil {
		t.Fatal(err)
	}
	if got := (*calls)[0]; !slices.Contains(got, "kind:checkpoint,context:docs") {
		t.Errorf("checkpoint create = %v, want context: only", got)
	}
	if len(*cuts) != 1 {
		t.Errorf("cuts = %v, want one root cut", *cuts)
	}
}
