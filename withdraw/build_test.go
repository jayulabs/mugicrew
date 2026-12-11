package withdraw

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
)

// buildGraph is a Checkpoint cp with Builds b1 <- b2 <- b3 (each ordered after the
// previous); mutate edits the beads (spec, cp, b1, b2, b3 in order) before install.
func buildGraph(t *testing.T, mutate ...func([]bd.Bead)) *bdtest.Fake {
	t.Helper()
	cp := b("cp", contract.KindCheckpoint, "in")
	cp.CausedBy = "spec"
	g := []bd.Bead{
		b("spec", contract.KindSpec, "in"), cp,
		b("b1", contract.KindBuild, "cp"), b("b2", contract.KindBuild, "cp", "b1"), b("b3", contract.KindBuild, "cp", "b2"),
	}
	for _, m := range mutate {
		m(g)
	}
	return seeded(t, g...)
}

func noFR(why string) Opts { return Opts{NoFR: true, Why: why} }

// A Build withdraw plans the Build alone: no sweep, no ordered-after refusal, and the
// Builds ordered after it are listed as released.
func TestWithdrawBuildPlansAloneAndReleasesDependents(t *testing.T) {
	buildGraph(t)
	p, err := PlanOf("b1", noFR("redundant"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != KindWithdraw || !slices.Equal(bd.IDs(p.Set), []string{"b1"}) || len(p.Refusals) != 0 {
		t.Errorf("plan = %+v", p)
	}
	if !slices.Equal(p.BuildReleases, []string{"b2"}) {
		t.Errorf("released = %v", p.BuildReleases)
	}
}

func TestWithdrawBuildInputErrors(t *testing.T) {
	buildGraph(t)
	for name, o := range map[string]Opts{
		"no why":    {NoFR: true},
		"blank why": {NoFR: true, Why: " \t\n"},
		"neither":   {Why: "w"},
		"both":      {NoFR: true, FRs: []int{1}, Why: "w"},
	} {
		if _, err := PlanOf("b1", o); err == nil {
			t.Errorf("%s: want a plain error", name)
		} else if errors.As(err, new(*RefusedError)) {
			t.Errorf("%s: err is a refusal: %v", name, err)
		}
	}
}

func TestWithdrawChainAndErrandRefuseFRsAndNoFR(t *testing.T) {
	seeded(t, append(fixture(), b("er", contract.KindErrand, "in"))...)
	for _, id := range []string{"cp", "er"} {
		for _, o := range []Opts{{NoFR: true}, {FRs: []int{1}}} {
			if _, err := PlanOf(id, o); err == nil {
				t.Errorf("%s %+v: want refused", id, o)
			}
		}
	}
}

func TestWithdrawBuildRefusals(t *testing.T) {
	spec := func(g []bd.Bead) {}
	_ = spec
	cases := []struct {
		name   string
		mutate func([]bd.Bead)
		extra  []bd.Bead
		target string
		o      Opts
		want   RefusalKind
		fix    string
	}{
		{name: "landed checkpoint", mutate: func(g []bd.Bead) { g[1].Status = "closed" }, target: "b1", want: LandedCheckpoint},
		{name: "open pivot", mutate: func(g []bd.Bead) { g[1].BlockedBy = []string{"pv"} }, extra: []bd.Bead{b("pv", contract.KindPivot, "cp")}, target: "b1", want: OpenPivot, fix: "triage"},
		{name: "last unbuilt", mutate: func(g []bd.Bead) {
			g[2].Status, g[3].Status = "closed", "closed"
			g[2].CloseReason, g[3].CloseReason = "withdrawn", "withdrawn"
		}, target: "b3", want: LastUnbuiltBuild, fix: "mugicrew withdraw cp"},
		{name: "open landing", extra: []bd.Bead{b("ld", contract.KindLanding, "cp")}, target: "b1", want: OpenLanding},
		{name: "in flight", target: "b1", o: Opts{InFlight: func(x bd.Bead) bool { return x.ID == "b1" }}, want: InFlight},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := buildGraph(t, func(g []bd.Bead) {
				if c.mutate != nil {
					c.mutate(g)
				}
			})
			for _, x := range c.extra {
				f.Seed(x)
			}
			o := c.o
			o.NoFR, o.Why = true, "w"
			p, err := PlanOf(c.target, o)
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Refusals) != 1 || p.Refusals[0].Kind != c.want || !strings.Contains(p.Refusals[0].Fix, c.fix) {
				t.Errorf("refusals = %+v, want one %s", p.Refusals, c.want)
			}
			if _, err := Withdraw(c.target, o); !errors.As(err, new(*RefusedError)) || len(closedIDs(f)) != 0 {
				t.Errorf("run err = %v, closed = %v", err, closedIDs(f))
			}
		})
	}
}

// The last unclosed Build is allowed when another Build already closed built.
func TestWithdrawLastBuildAllowedAfterABuiltOne(t *testing.T) {
	buildGraph(t, func(g []bd.Bead) {
		g[2].Status, g[2].CloseReason = "closed", "built"
		g[3].Status = "closed"
		g[3].CloseReason = "withdrawn"
	})
	p, err := PlanOf("b3", noFR("w"))
	if err != nil || len(p.Refusals) != 0 {
		t.Errorf("plan = %+v, err = %v", p, err)
	}
}

func TestWithdrawBuildAllowedWhileReviewOpen(t *testing.T) {
	f := buildGraph(t)
	f.Seed(b("rv", contract.KindReview, "cp"))
	p, err := PlanOf("b1", noFR("w"))
	if err != nil || len(p.Refusals) != 0 {
		t.Errorf("plan = %+v, err = %v", p, err)
	}
}

// Running closes only the Build, withdrawn; the dependents are listed and untouched.
func TestWithdrawBuildClosesAlone(t *testing.T) {
	f := buildGraph(t)
	res, err := Withdraw("b1", noFR("redundant"))
	if err != nil {
		t.Fatal(err)
	}
	if got := f.ClosedByRun(); len(got) != 1 || got[0].ID != "b1" || got[0].CloseReason != "withdrawn" {
		t.Errorf("closed = %v", got)
	}
	if !slices.Equal(res.Closed, []string{"b1"}) || !slices.Equal(res.BuildReleases, []string{"b2"}) {
		t.Errorf("result = %+v", res)
	}
}

func TestWithdrawBuildDiscardGateFiresBeforeAnyWrite(t *testing.T) {
	f := buildGraph(t)
	takeInventory = func([]bd.Bead, Opts) (Inventory, error) {
		return Inventory{Beads: []BeadLeftovers{{ID: "b1", Branch: "effort/b1", Unintegrated: 2}}}, nil
	}
	_, err := Withdraw("b1", noFR("w"))
	if !errors.As(err, new(*DiscardRequiredError)) || len(closedIDs(f)) != 0 || !strings.Contains(err.Error(), "releasing b2") {
		t.Errorf("err = %v, closed = %v", err, closedIDs(f))
	}
}

// Spec-less Checkpoints (a Rollback successor, Renumber, Surgery) take --no-fr: the
// verb never reads a Spec for it.
func TestWithdrawBuildSpecLessCheckpointAcceptsNoFR(t *testing.T) {
	buildGraph(t, func(g []bd.Bead) { g[1].CausedBy = "rb" })
	if p, err := PlanOf("b1", noFR("w")); err != nil || len(p.Refusals) != 0 {
		t.Errorf("plan = %+v, err = %v", p, err)
	}
}

// withdraw.done carries the why and the released Builds beside closed.
func TestWithdrawBuildDoneRecordsWhyAndReleased(t *testing.T) {
	buildGraph(t)
	evs := eventlogtest.Capture(t)
	if _, err := Withdraw("b1", noFR("redundant")); err != nil {
		t.Fatal(err)
	}
	e := events(*evs, "withdraw.done")[0]
	if e.Attrs["why"] != "redundant" || !slices.Equal(e.Attrs["released"].([]string), []string{"b2"}) ||
		!slices.Equal(e.Attrs["closed"].([]string), []string{"b1"}) {
		t.Errorf("event = %+v", e)
	}
}

const frSpec = "## Goals\n1. not an FR\n## Functional Requirements\n1. a\n   1. nested\n2. b\n3. c\n## Other\n9. no\n"

// dropGraph is buildGraph whose Spec lists FRs 1-3.
func dropGraph(t *testing.T) *bdtest.Fake {
	return buildGraph(t, func(g []bd.Bead) { g[0].Description = frSpec })
}

func frOpts(why string, frs ...int) Opts { return Opts{FRs: frs, Why: why} }

func specComments(t *testing.T, f *bdtest.Fake) []string {
	t.Helper()
	cs, err := bd.Comments("spec")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range cs {
		out = append(out, c.Text)
	}
	return out
}

func TestWithdrawBuildFRPlan(t *testing.T) {
	f := dropGraph(t)
	p, err := PlanOf("b1", frOpts("gone", 3, 1, 3))
	if err != nil {
		t.Fatal(err)
	}
	wantA := []string{"AMENDMENT (b1): FR 1 — dropped: gone", "AMENDMENT (b1): FR 3 — dropped: gone"}
	if !slices.Equal(p.DroppedFRs, []int{1, 3}) || !slices.Equal(p.Amendments, wantA) {
		t.Errorf("plan = %+v", p)
	}
	if len(specComments(t, f)) != 0 {
		t.Error("plan wrote a comment")
	}
	for name, frs := range map[string][]int{"unknown": {4}, "outside section": {9}} {
		if _, err := PlanOf("b1", frOpts("w", frs...)); err == nil || errors.As(err, new(*RefusedError)) {
			t.Errorf("%s: err = %v, want plain error", name, err)
		}
	}
}

func TestWithdrawBuildFRAlreadyDroppedNamesBuild(t *testing.T) {
	f := dropGraph(t)
	if err := f.AddComment("spec", "AMENDMENT (b2): FR 2 — dropped: x"); err != nil {
		t.Fatal(err)
	}
	if _, err := PlanOf("b1", frOpts("w", 2)); err == nil || !strings.Contains(err.Error(), "b2") {
		t.Errorf("err = %v, want it to name b2", err)
	}
	// a pivot-form Amendment on the FR is not a drop
	f.AddComment("spec", "AMENDMENT (pv): FR 3 — changed — rejected: x")
	if _, err := PlanOf("b1", frOpts("w", 3)); err != nil {
		t.Errorf("err = %v", err)
	}
}

func TestWithdrawBuildFRSpecLessKindsRefused(t *testing.T) {
	for _, rel := range []string{"rb", "rn", ""} {
		buildGraph(t, func(g []bd.Bead) { g[1].CausedBy = rel })
		if _, err := PlanOf("b1", frOpts("w", 1)); err == nil || errors.As(err, new(*RefusedError)) {
			t.Errorf("caused-by %q: err = %v, want plain error", rel, err)
		}
	}
}

func TestWithdrawBuildFRWritesAmendmentsBeforeClose(t *testing.T) {
	f := dropGraph(t)
	evs := eventlogtest.Capture(t)
	res, err := Withdraw("b1", frOpts("gone", 1, 2))
	if err != nil {
		t.Fatal(err)
	}
	if got := specComments(t, f); !slices.Equal(got, res.Amendments) || len(got) != 2 {
		t.Errorf("comments = %v, result = %+v", got, res)
	}
	if !slices.Equal(res.DroppedFRs, []int{1, 2}) || f.Bead("b1").Status != "closed" {
		t.Errorf("result = %+v", res)
	}
	ac := f.CallIndex(func(c string) bool { return strings.HasPrefix(c, "AddComment") })
	cl := f.CallIndex(func(c string) bool { return strings.HasPrefix(c, "Close") })
	if ac < 0 || cl < 0 || ac > cl {
		t.Errorf("AddComment at %d, Close at %d: %v", ac, cl, f.Calls())
	}
	if e := events(*evs, "withdraw.done")[0]; !slices.Equal(e.Attrs["dropped_frs"].([]int), []int{1, 2}) {
		t.Errorf("event = %+v", e)
	}
}

// A run that fails at any leg and is re-run writes each Amendment once.
func TestWithdrawBuildFRRerunConverges(t *testing.T) {
	for _, leg := range []struct{ verb, id string }{{"AddComment", "spec"}, {"Close", "b1"}} {
		f := dropGraph(t)
		f.FailOn(leg.verb, leg.id, errors.New("boom"))
		if _, err := Withdraw("b1", frOpts("gone", 1, 2)); err == nil {
			t.Fatalf("%s: want failure", leg.verb)
		}
		if leg.verb == "AddComment" && len(closedIDs(f)) != 0 {
			t.Errorf("closed before the Amendment: %v", closedIDs(f))
		}
		f.Heal(leg.verb, leg.id)
		if _, err := Withdraw("b1", frOpts("gone", 1, 2)); err != nil {
			t.Fatalf("%s: re-run: %v", leg.verb, err)
		}
		if got := specComments(t, f); len(got) != 2 || f.Bead("b1").Status != "closed" {
			t.Errorf("%s: comments = %v", leg.verb, got)
		}
	}
}

// A run that fails after the Also Builds closed, on the target's close, converges on
// re-run: only the target closes, and the Amendments are written once.
func TestWithdrawBuildAlsoRerunAfterAlsoClosedConverges(t *testing.T) {
	f := dropGraph(t)
	o := func() Opts { o := frOpts("gone", 1); o.Also = []string{"b2"}; return o }
	f.FailOn("Close", "b1", errors.New("boom"))
	if _, err := Withdraw("b1", o()); err == nil {
		t.Fatal("want failure")
	}
	if f.Bead("b2").Status != "closed" || f.Bead("b1").Status == "closed" {
		t.Fatalf("b2 %s, b1 %s", f.Bead("b2").Status, f.Bead("b1").Status)
	}
	f.Heal("Close", "b1")
	before := len(closedIDs(f))
	if _, err := Withdraw("b1", o()); err != nil {
		t.Fatalf("re-run: %v", err)
	}
	if got := closedIDs(f)[before:]; !slices.Equal(got, []string{"b1"}) || f.Bead("b1").Status != "closed" {
		t.Errorf("re-run closed %v", got)
	}
	if got := specComments(t, f); len(got) != 1 {
		t.Errorf("comments = %v", got)
	}
}

// An Also Build closed any way but withdrawn is still refused.
func TestWithdrawBuildAlsoClosedBuiltRefused(t *testing.T) {
	f := buildGraph(t, func(g []bd.Bead) { g[3].Status = "closed"; g[3].CloseReason = bd.BuiltReason })
	if _, err := Withdraw("b1", alsoOpts("w", "b2")); err == nil || len(closedIDs(f)) != 0 {
		t.Errorf("err = %v closed = %v", err, closedIDs(f))
	}
}

func TestWithdrawBuildFRGateAndRefusalWriteNothing(t *testing.T) {
	f := dropGraph(t)
	takeInventory = func([]bd.Bead, Opts) (Inventory, error) {
		return Inventory{Beads: []BeadLeftovers{{ID: "b1", Branch: "effort/b1", Unintegrated: 2}}}, nil
	}
	_, err := Withdraw("b1", frOpts("w", 1))
	if !errors.As(err, new(*DiscardRequiredError)) || !strings.Contains(err.Error(), "AMENDMENT (b1): FR 1") || len(specComments(t, f)) != 0 {
		t.Errorf("err = %v, comments = %v", err, specComments(t, f))
	}
	o := frOpts("w", 1)
	o.InFlight = func(x bd.Bead) bool { return x.ID == "b1" }
	_, err = Withdraw("b1", o)
	if !errors.As(err, new(*RefusedError)) || !strings.Contains(err.Error(), "AMENDMENT (b1): FR 1") || len(specComments(t, f)) != 0 {
		t.Errorf("err = %v, comments = %v", err, specComments(t, f))
	}
}

func alsoOpts(why string, also ...string) Opts { return Opts{NoFR: true, Why: why, Also: also} }

func TestWithdrawBuildAlsoPlan(t *testing.T) {
	// b1 and b2 drop together: neither lists the other as released, b3 is released.
	buildGraph(t)
	p, err := PlanOf("b1", alsoOpts("w", "b2"))
	if err != nil || len(p.Refusals) != 0 {
		t.Fatalf("plan = %+v, err = %v", p, err)
	}
	if !slices.Equal(bd.IDs(p.Set), []string{"b2", "b1"}) || !slices.Equal(p.BuildReleases, []string{"b3"}) {
		t.Errorf("set %v released %v", bd.IDs(p.Set), p.BuildReleases)
	}
	// all three drop: nothing is released, and with none built the last-unbuilt rule counts the set.
	p, err = PlanOf("b1", alsoOpts("w", "b2", "b3"))
	if err != nil || len(p.BuildReleases) != 0 || len(p.Refusals) != 1 || p.Refusals[0].Kind != LastUnbuiltBuild {
		t.Errorf("plan = %+v, err = %v", p, err)
	}
}

func TestWithdrawBuildAlsoRefused(t *testing.T) {
	for name, c := range map[string]struct {
		mutate func([]bd.Bead)
		extra  []bd.Bead
		also   string
	}{
		"closed":           {mutate: func(g []bd.Bead) { g[3].Status = "closed" }, also: "b2"},
		"draft":            {mutate: func(g []bd.Bead) { g[3].Status = "deferred" }, also: "b2"},
		"other checkpoint": {extra: []bd.Bead{b("x", contract.KindBuild, "cp2")}, also: "x"},
		"not a build":      {extra: []bd.Bead{b("er", contract.KindErrand, "cp")}, also: "er"},
		"missing":          {also: "nope"},
	} {
		t.Run(name, func(t *testing.T) {
			f := buildGraph(t, func(g []bd.Bead) {
				if c.mutate != nil {
					c.mutate(g)
				}
			})
			for _, x := range c.extra {
				f.Seed(x)
			}
			if _, err := PlanOf("b1", alsoOpts("w", c.also)); err == nil {
				t.Error("want a plain error")
			}
			if _, err := Withdraw("b1", alsoOpts("w", c.also)); err == nil || len(closedIDs(f)) != 0 {
				t.Errorf("run err = %v closed = %v", err, closedIDs(f))
			}
		})
	}
}

func TestWithdrawBuildAlsoInFlightRefuses(t *testing.T) {
	buildGraph(t)
	o := alsoOpts("w", "b2")
	o.InFlight = func(x bd.Bead) bool { return x.ID == "b2" }
	p, err := PlanOf("b1", o)
	if err != nil || len(p.Refusals) != 1 || p.Refusals[0].Kind != InFlight {
		t.Errorf("plan = %+v, err = %v", p, err)
	}
}

func TestWithdrawBuildAlsoRunClosesAlsoFirstAndCleansEach(t *testing.T) {
	f := buildGraph(t)
	evs := eventlogtest.Capture(t)
	var dropped []string
	od := dropTree
	t.Cleanup(func() { dropTree = od })
	dropTree = func(host string) error { dropped = append(dropped, host); return nil }
	takeInventory = func(set []bd.Bead, _ Opts) (Inventory, error) {
		var inv Inventory
		for _, x := range set {
			inv.Beads = append(inv.Beads, BeadLeftovers{ID: x.ID, Trees: []TreeLeftover{{Host: "/t/" + x.ID, Branch: "effort/" + x.ID, Class: Removable}}})
		}
		return inv, nil
	}
	res, err := Withdraw("b1", alsoOpts("w", "b2"))
	if err != nil {
		t.Fatal(err)
	}
	if got := closedIDs(f); !slices.Equal(got, []string{"b2", "b1"}) {
		t.Errorf("closed = %v", got)
	}
	if b := closeBatches(f); len(b) != 2 || b[0].ids[0] != "b2" || b[1].ids[0] != "b1" {
		t.Errorf("batches = %+v", b)
	}
	if !slices.Equal(res.Closed, []string{"b2", "b1"}) || !slices.Equal(res.BuildReleases, []string{"b3"}) {
		t.Errorf("result = %+v", res)
	}
	slices.Sort(dropped)
	if !slices.Equal(dropped, []string{"/t/b1", "/t/b2"}) {
		t.Errorf("dropped = %v", dropped)
	}
	if e := events(*evs, "withdraw.done")[0]; !slices.Equal(e.Attrs["closed"].([]string), []string{"b2", "b1"}) {
		t.Errorf("event = %+v", e)
	}
}

func TestWithdrawChainRefusesAlso(t *testing.T) {
	seeded(t, fixture()...)
	if _, err := PlanOf("cp", Opts{Also: []string{"b1"}}); err == nil {
		t.Error("want a plain error")
	}
}

// critiqueGraph is dropGraph plus Critiques of cp, one naming FR 1, and the odd ones out.
func critiqueGraph(t *testing.T) *bdtest.Fake {
	f := dropGraph(t)
	mk := func(id, parent, status, desc string) {
		c := b(id, contract.KindCritique, parent)
		c.Status, c.Description = status, desc
		f.Seed(c)
	}
	mk("c1", "cp", "open", "bad\nFR: 1 — missing")
	mk("c2", "cp", "open", "FR: 2 — other")
	mk("cc", "cp", "closed", "FR: 1")
	mk("cd", "cp", "deferred", "FR: 1")
	mk("cx", "cp2", "open", "FR: 1")
	return f
}

func TestWithdrawBuildPlanSweepsMatchingOpenCritiques(t *testing.T) {
	critiqueGraph(t)
	p, err := PlanOf("b1", frOpts("w", 1))
	if err != nil || !slices.Equal(p.Critiques, []string{"c1"}) {
		t.Errorf("plan = %+v, err = %v", p.Critiques, err)
	}
	if p, err = PlanOf("b1", noFR("w")); err != nil || len(p.Critiques) != 0 {
		t.Errorf("--no-fr plan = %v, err = %v", p.Critiques, err)
	}
}

func TestWithdrawBuildClosesCritiquesBetweenAmendmentsAndBuild(t *testing.T) {
	f := critiqueGraph(t)
	evs := eventlogtest.Capture(t)
	res, err := Withdraw("b1", frOpts("w", 1))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Critiques, []string{"c1"}) || f.Bead("c1").Status != "closed" || f.Bead("c1").CloseReason != "withdrawn" ||
		f.Bead("c2").Status == "closed" || f.Bead("cx").Status == "closed" {
		t.Errorf("result = %+v", res)
	}
	ac := f.CallIndex(func(c string) bool { return strings.HasPrefix(c, "AddComment") })
	cc := f.CallIndex(func(c string) bool { return strings.HasPrefix(c, "Close") && strings.Contains(c, "c1") })
	cb := f.CallIndex(func(c string) bool { return strings.HasPrefix(c, "Close") && strings.Contains(c, "b1") })
	if !(ac >= 0 && ac < cc && cc < cb) {
		t.Errorf("AddComment %d, Critique close %d, Build close %d: %v", ac, cc, cb, f.Calls())
	}
	if e := events(*evs, "withdraw.done")[0]; !slices.Equal(e.Attrs["critiques"].([]string), []string{"c1"}) {
		t.Errorf("event = %+v", e)
	}
}

func TestWithdrawBuildCritiqueLegRerunConverges(t *testing.T) {
	f := critiqueGraph(t)
	f.FailOn("Close", "c1", errors.New("boom"))
	if _, err := Withdraw("b1", frOpts("w", 1)); err == nil {
		t.Fatal("want failure")
	}
	if f.Bead("b1").Status == "closed" {
		t.Error("Build closed before the Critique")
	}
	f.Heal("Close", "c1")
	if _, err := Withdraw("b1", frOpts("w", 1)); err != nil {
		t.Fatal(err)
	}
	if f.Bead("c1").Status != "closed" || f.Bead("b1").Status != "closed" || len(specComments(t, f)) != 1 {
		t.Errorf("c1 %s b1 %s comments %v", f.Bead("c1").Status, f.Bead("b1").Status, specComments(t, f))
	}
}

func TestWithdrawBuildRefusalAndDiscardListCritiques(t *testing.T) {
	critiqueGraph(t)
	o := frOpts("w", 1)
	o.InFlight = func(x bd.Bead) bool { return x.ID == "b1" }
	if _, err := Withdraw("b1", o); err == nil || !strings.Contains(err.Error(), "would close Critiques: c1") {
		t.Errorf("err = %v", err)
	}
	takeInventory = func([]bd.Bead, Opts) (Inventory, error) {
		return Inventory{Beads: []BeadLeftovers{{ID: "b1", Branch: "effort/b1", Unintegrated: 2}}}, nil
	}
	if _, err := Withdraw("b1", frOpts("w", 1)); err == nil || !strings.Contains(err.Error(), "would close Critiques: c1") {
		t.Errorf("err = %v", err)
	}
}

// rollbackSuccessorGraph is buildGraph whose Checkpoint cp is caused-by a real Rollback
// bead rb, whose target is a landed Checkpoint cp0 caused-by the Spec: bd.SpecOf walks
// through to that landed Spec, which the successor must never amend.
func rollbackSuccessorGraph(t *testing.T) *bdtest.Fake {
	f := buildGraph(t, func(g []bd.Bead) {
		g[0].Description = frSpec
		g[1].CausedBy = "rb"
	})
	cp0 := b("cp0", contract.KindCheckpoint, "in")
	cp0.CausedBy, cp0.Status = "spec", "closed"
	rb := b("rb", contract.KindRollback, "")
	rb.Related, rb.Status = []string{"cp0"}, "closed"
	f.Seed(cp0, rb)
	return f
}

func TestWithdrawBuildOnRollbackSuccessorRefusesFRAndWritesNothing(t *testing.T) {
	f := rollbackSuccessorGraph(t)
	if _, err := PlanOf("b1", frOpts("w", 1)); err == nil || errors.As(err, new(*RefusedError)) {
		t.Errorf("plan: err = %v, want plain error", err)
	}
	if _, err := Withdraw("b1", frOpts("w", 1)); err == nil {
		t.Error("withdraw: want error")
	}
	if got := specComments(t, f); len(got) != 0 || len(closedIDs(f)) != 0 {
		t.Errorf("wrote: comments = %v, closed = %v", got, closedIDs(f))
	}
}

func TestWithdrawBuildOnRollbackSuccessorPlansNoFR(t *testing.T) {
	rollbackSuccessorGraph(t)
	if p, err := PlanOf("b1", noFR("w")); err != nil || len(p.Refusals) != 0 {
		t.Errorf("plan = %+v, err = %v", p, err)
	}
}

// A refusal and a discard stop both name the closing Build, and 'releasing' only
// when there are releases.
func TestBuildErrorsNameTheClosingBuild(t *testing.T) {
	for _, err := range []error{
		&RefusedError{Verb: "withdraw", Target: "b1", DropPlan: DropPlan{Closing: []string{"b1"}}},
		&DiscardRequiredError{Verb: "withdraw", Target: "b1", DropPlan: DropPlan{Closing: []string{"b1"}}},
	} {
		got := err.Error()
		if !strings.Contains(got, "\nclosing b1") || strings.Contains(got, "releasing") {
			t.Errorf("%T: %q", err, got)
		}
	}
	got := (&DiscardRequiredError{Verb: "withdraw", Target: "b1", DropPlan: DropPlan{Closing: []string{"b1", "b2"}, Releases: []string{"b3"}}}).Error()
	if !strings.Contains(got, "\nclosing b1 b2\nreleasing b3") {
		t.Errorf("%q", got)
	}
}

// A withdrawn Build that blocks an Errand lists it among the released Errands, not
// the released Builds, and the Errand is released open, never closed.
func TestWithdrawBuildSortsReleasedErrandsApartAndLeavesThemOpen(t *testing.T) {
	f := seeded(t, append(buildGraphBeads(), b("er", contract.KindErrand, "cp", "b1"))...)
	p, err := PlanOf("b1", noFR("redundant"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.ErrandReleases, []string{"er"}) || !slices.Equal(p.BuildReleases, []string{"b2"}) {
		t.Errorf("errands %v builds %v", p.ErrandReleases, p.BuildReleases)
	}
	res, err := Withdraw("b1", noFR("redundant"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.ErrandReleases, []string{"er"}) || slices.Contains(res.BuildReleases, "er") {
		t.Errorf("result = %+v", res)
	}
	for _, c := range f.ClosedByRun() {
		if c.ID == "er" {
			t.Error("the Errand was closed")
		}
	}
}

func buildGraphBeads() []bd.Bead {
	cp := b("cp", contract.KindCheckpoint, "in")
	cp.CausedBy = "spec"
	return []bd.Bead{
		b("spec", contract.KindSpec, "in"), cp,
		b("b1", contract.KindBuild, "cp"), b("b2", contract.KindBuild, "cp", "b1"), b("b3", contract.KindBuild, "cp", "b2"),
	}
}
