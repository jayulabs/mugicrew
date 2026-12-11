package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/withdraw"
)

type buildCall struct {
	in      buildInput
	discard bool
	run     bool
}

// stubBuildWithdraw scripts the Build door's reads, plans and act; each plan and run is recorded.
func stubBuildWithdraw(t *testing.T, form buildForm, plan func(buildInput) (withdraw.Plan, error), run func() (withdraw.Result, error)) *[]buildCall {
	t.Helper()
	var calls []buildCall
	oR, oP, oX := readBuildForm, planBuildWithdraw, runBuildWithdraw
	t.Cleanup(func() { readBuildForm, planBuildWithdraw, runBuildWithdraw = oR, oP, oX })
	readBuildForm = func(string) (buildForm, error) { return form, nil }
	planBuildWithdraw = func(_ string, in buildInput) (withdraw.Plan, error) {
		calls = append(calls, buildCall{in: in})
		return plan(in)
	}
	runBuildWithdraw = func(_ string, in buildInput, d bool) (withdraw.Result, error) {
		calls = append(calls, buildCall{in: in, discard: d, run: true})
		return run()
	}
	return &calls
}

func buildFormOf() buildForm {
	return buildForm{
		FRs:     []bd.FRItem{{N: 1, Text: "As a human, I want one"}, {N: 2, Text: "As a human, I want two"}, {N: 3, Text: "As a human, I want three"}},
		Dropped: map[int]string{3: "bb9"},
	}
}

func buildBeads() []bd.Bead {
	mk := func(id, title string, k contract.Kind, parent string, blocked ...string) bd.Bead {
		return bd.Bead{ID: id, Kind: k, Status: "open", Title: title, Parent: parent, BlockedBy: blocked, Created: epoch}
	}
	return []bd.Bead{mk("cp", "The Checkpoint", contract.KindCheckpoint, ""), mk("bb1", "Target build", contract.KindBuild, "cp"),
		mk("bb2", "Next build", contract.KindBuild, "cp", "bb1"), mk("bb3", "Last build", contract.KindBuild, "cp", "bb2"),
		mk("bb9", "Earlier dropper", contract.KindBuild, "cp"), mk("cr", "A critique", contract.KindCritique, "cp"), mk("spm", "A Spec member", contract.KindSpec, "cp"), mk("er", "An errand", contract.KindErrand, "cp", "bb1")}
}

func buildPlanOf(in buildInput) (withdraw.Plan, error) {
	bs := buildBeads()
	p := withdraw.Plan{Kind: withdraw.KindWithdraw, Target: "bb1", Set: []bd.Bead{bs[1]}, BuildReleases: []string{"bb2"}}
	if slices.Contains(in.Also, "bb2") {
		p.Set, p.BuildReleases = []bd.Bead{bs[2], bs[1]}, []string{"bb3"}
	}
	for _, n := range in.FRs {
		p.DroppedFRs = append(p.DroppedFRs, n)
		p.Amendments = append(p.Amendments, bd.DropAmendment("bb1", n, in.Why))
	}
	if len(in.FRs) > 0 {
		p.Critiques = []string{"cr"}
	}
	return p, nil
}

// actModelWith is actModel over extra beads too.
func actModelWith(t *testing.T, extra []bd.Bead) Model {
	t.Helper()
	stubActions(t)
	m := sized(t, 160, 40)
	m.crew = map[string]contract.Crewmate{"luffy": fakeCrew{}, "nami": fakeCrew{}, "franky": fakeCrew{}}
	m, _ = send(t, m, loadedMsg{beads: append(actionBeads(), extra...), live: map[string]bool{}, sessions: actionSessions()})
	m, _ = send(t, m, runeKey("4"))
	if sel(m) == unparentedSel {
		m, _ = send(t, m, tea.KeyMsg{Type: tea.KeySpace})
	}
	return m
}

func buildOpenAt(t *testing.T, form buildForm, plan func(buildInput) (withdraw.Plan, error), run func() (withdraw.Result, error)) (Model, *[]buildCall) {
	t.Helper()
	calls := stubBuildWithdraw(t, form, plan, run)
	m := actModelWith(t, buildBeads())
	return press(t, selectBead(t, m, "bb1"), runeKey("X")), calls
}

func okRun() (withdraw.Result, error) { return withdraw.Result{Closed: []string{"bb1"}}, nil }

func spaceKey() tea.KeyMsg { return tea.KeyMsg{Type: tea.KeySpace} }

func typeWhy(t *testing.T, m Model, s string) Model {
	t.Helper()
	m = press(t, m, tabKey())
	for _, r := range s {
		m = press(t, m, runeKey(string(r)))
	}
	return press(t, m, tabKey())
}

func TestXOnBuildOpensDropFormAndPlansNothingYet(t *testing.T) {
	m, calls := buildOpenAt(t, buildFormOf(), buildPlanOf, okRun)
	if len(m.modals) != 1 || m.modals[0].xs.build == nil {
		t.Fatalf("X on a Build did not open the form (status %q)", statusOf(m))
	}
	v := viewOf(m)
	for _, want := range []string{"Withdraw Target build?", "none, redundant Build", "FR 1  As a human, I want one", "FR 2", "Why: "} {
		if !strings.Contains(v, want) {
			t.Errorf("form lacks %q:\n%s", want, v)
		}
	}
	if len(*calls) != 0 {
		t.Errorf("the form planned before Enter: %v", *calls)
	}
}

func TestBuildFormFocusMovesBetweenListAndWhy(t *testing.T) {
	m, _ := buildOpenAt(t, buildFormOf(), buildPlanOf, okRun)
	m = press(t, m, runeKey("j"))
	if m.modals[0].cur != 1 {
		t.Fatalf("j did not move the cursor: %d", m.modals[0].cur)
	}
	m = press(t, m, tabKey())
	if !m.modals[0].xs.build.whyOn {
		t.Fatal("tab did not focus the why line")
	}
	m = press(t, m, runeKey("j")) // typed, not a move
	if m.modals[0].cur != 1 || m.modals[0].xs.build.why.text != "j" {
		t.Errorf("a focused why line did not take j: cur %d, why %q", m.modals[0].cur, m.modals[0].xs.build.why.text)
	}
	m = press(t, m, enterKey()) // enter leaves the why line, as the cancel dialog's
	if m.modals[0].xs.build.whyOn || len(m.modals) != 1 {
		t.Errorf("enter did not return focus to the list")
	}
}

func TestBuildFormEnterRefusedWithoutWhyOrChoice(t *testing.T) {
	m, calls := buildOpenAt(t, buildFormOf(), buildPlanOf, okRun)
	m = press(t, press(t, m, runeKey("j")), spaceKey()) // FR 1 picked, no why
	m = press(t, m, enterKey())
	if !strings.Contains(viewOf(m), "needs a why") || len(*calls) != 0 {
		t.Errorf("Enter with an empty why was not refused (%v):\n%s", *calls, viewOf(m))
	}
	m, _ = buildOpenAt(t, buildFormOf(), buildPlanOf, okRun)
	m = press(t, typeWhy(t, m, "because"), enterKey()) // a why, but nothing chosen
	if !strings.Contains(viewOf(m), "Pick the FRs") {
		t.Errorf("Enter with no choice was not refused:\n%s", viewOf(m))
	}
}

func TestBuildFormNoneAndFRsExcludeEachOther(t *testing.T) {
	m, _ := buildOpenAt(t, buildFormOf(), buildPlanOf, okRun)
	m = press(t, press(t, m, runeKey("j")), spaceKey()) // FR 1
	m = press(t, press(t, m, runeKey("j")), spaceKey()) // FR 2
	bs := m.modals[0].xs.build
	if !bs.picked[1] || !bs.picked[2] || bs.none {
		t.Fatalf("FR picks: %v none %v", bs.picked, bs.none)
	}
	m = press(t, press(t, press(t, m, runeKey("k")), runeKey("k")), spaceKey()) // none
	bs = m.modals[0].xs.build
	if !bs.none || len(bs.picked) != 0 && (bs.picked[1] || bs.picked[2]) {
		t.Errorf("none did not clear the FRs: %v none %v", bs.picked, bs.none)
	}
	m = press(t, press(t, m, runeKey("j")), spaceKey()) // FR 1 again
	if bs = m.modals[0].xs.build; bs.none || !bs.picked[1] {
		t.Errorf("an FR did not clear none: %v none %v", bs.picked, bs.none)
	}
}

func TestBuildFormSpecLessShowsOnlyNone(t *testing.T) {
	m, _ := buildOpenAt(t, buildForm{SpecLess: true}, buildPlanOf, okRun)
	v := viewOf(m)
	if !strings.Contains(v, "[x] none, redundant Build") || strings.Contains(v, "FR ") && !strings.Contains(v, "FRs this") {
		t.Errorf("a Spec-less form is not none alone:\n%s", v)
	}
	if strings.Contains(v, "FR 1") {
		t.Errorf("FR rows on a Spec-less form:\n%s", v)
	}
	m = press(t, press(t, m, runeKey("j")), spaceKey()) // the only row stays chosen
	if !m.modals[0].xs.build.none {
		t.Error("none could be unchosen on a Spec-less Checkpoint")
	}
}

func TestBuildFormDroppedFRNotSelectable(t *testing.T) {
	m, _ := buildOpenAt(t, buildFormOf(), buildPlanOf, okRun)
	for range 3 {
		m = press(t, m, runeKey("j"))
	}
	m = press(t, m, spaceKey()) // FR 3, dropped by bb9
	if m.modals[0].xs.build.picked[3] {
		t.Error("an already-dropped FR was picked")
	}
	v := viewOf(m)
	if !strings.Contains(v, "dropped by Earlier dropper") || !strings.Contains(v, "FR 3 is already dropped by Earlier dropper") {
		t.Errorf("the dropped FR is not drawn not selectable:\n%s", v)
	}
}

// planned fills the form with FR 1, the why "because" and plans.
func planned(t *testing.T, m Model) Model {
	t.Helper()
	m = press(t, press(t, m, runeKey("j")), spaceKey())
	return press(t, typeWhy(t, m, "because"), enterKey())
}

func TestBuildEnterPlansAndPreviewListsEveryEffect(t *testing.T) {
	m, calls := buildOpenAt(t, buildFormOf(), buildPlanOf, okRun)
	m = planned(t, m)
	if want := (buildInput{FRs: []int{1}, Why: "because"}); len(*calls) != 1 || !slices.Equal((*calls)[0].in.FRs, want.FRs) || (*calls)[0].in.Why != want.Why || (*calls)[0].in.NoFR {
		t.Fatalf("calls %+v", *calls)
	}
	v := viewOf(m)
	for _, want := range []string{"Closes 1 Build as withdrawn", "Target build", "Writes 1 Amendment", "AMENDMENT (bb1): FR 1 — dropped: because", "Closes 1 Critique", "A critique", "Releases 1 Build", "⚑ Next build"} {
		if !strings.Contains(v, want) {
			t.Errorf("preview lacks %q:\n%s", want, v)
		}
	}
}

func TestBuildPreviewShowsReleasedErrandsMarkedAndNotToggleable(t *testing.T) {
	plan := func(in buildInput) (withdraw.Plan, error) {
		p, err := buildPlanOf(in)
		p.ErrandReleases = []string{"er"}
		return p, err
	}
	m, calls := buildOpenAt(t, buildFormOf(), plan, okRun)
	m = planned(t, m)
	v := viewOf(m)
	for _, want := range []string{"Releases 1 Errand, left open", "An errand", "its work is dropped: withdraw it too?", "Releases 1 Build"} {
		if !strings.Contains(v, want) {
			t.Errorf("preview lacks %q:\n%s", want, v)
		}
	}
	before := len(*calls)
	m = press(t, m, runeKey("j"))
	m = press(t, m, runeKey("j"))
	m = press(t, m, spaceKey())
	for _, c := range (*calls)[before:] {
		if slices.Contains(c.in.Also, "er") {
			t.Errorf("an Errand was toggled into Also: %+v", c.in.Also)
		}
	}
}

func TestBuildPlanErrorFlashesOnTheForm(t *testing.T) {
	m, _ := buildOpenAt(t, buildFormOf(), func(buildInput) (withdraw.Plan, error) { return withdraw.Plan{}, errors.New("FR 1 is already dropped") }, okRun)
	m = planned(t, m)
	if m.modals[0].xs.build.preview || !strings.Contains(viewOf(m), "FR 1 is already dropped") {
		t.Errorf("a plain plan error did not stay on the form:\n%s", viewOf(m))
	}
}

func TestBuildPreviewTogglingAReleasedBuildReplansWithItAlso(t *testing.T) {
	m, calls := buildOpenAt(t, buildFormOf(), buildPlanOf, okRun)
	m = planned(t, m)
	m = press(t, m, spaceKey()) // the cursor is on the released bb2
	if n := len(*calls); n != 2 || !slices.Equal((*calls)[1].in.Also, []string{"bb2"}) {
		t.Fatalf("calls %+v", *calls)
	}
	v := viewOf(m)
	if !strings.Contains(v, "Closes 2 Builds as withdrawn") || !strings.Contains(v, "⚑ Last build") {
		t.Errorf("the toggled Build is not closing:\n%s", v)
	}
	m = press(t, m, spaceKey()) // toggled back out: the cursor is on bb2 in the closing list
	if n := len(*calls); n != 3 || len((*calls)[2].in.Also) != 0 {
		t.Errorf("toggling back did not re-plan without it: %+v", *calls)
	}
	m = press(t, m, spaceKey())
	m = press(t, m, enterKey())
	last := (*calls)[len(*calls)-1]
	if !last.run || !slices.Equal(last.in.Also, []string{"bb2"}) || !slices.Equal(last.in.FRs, []int{1}) || last.in.Why != "because" {
		t.Errorf("the withdraw did not run with the toggled Build: %+v", last)
	}
}

func TestBuildEscFromPreviewReturnsToTheForm(t *testing.T) {
	m, _ := buildOpenAt(t, buildFormOf(), buildPlanOf, okRun)
	m = press(t, planned(t, m), escKey())
	if len(m.modals) != 1 || m.modals[0].xs.build.preview || !m.modals[0].xs.build.picked[1] {
		t.Errorf("esc did not return to the filled form")
	}
}

func TestBuildResultSummaryListsAmendmentsCritiquesAndReleases(t *testing.T) {
	res := withdraw.Result{Closed: []string{"bb1"}, DroppedFRs: []int{1}, Amendments: []string{"a"}, Critiques: []string{"cr"}, BuildReleases: []string{"bb2"}}
	m, calls := buildOpenAt(t, buildFormOf(), buildPlanOf, func() (withdraw.Result, error) { return res, nil })
	m = press(t, planned(t, m), enterKey())
	if last := (*calls)[len(*calls)-1]; !last.run || last.discard {
		t.Fatalf("calls %+v", *calls)
	}
	if len(m.modals) != 0 {
		t.Errorf("the dialog stayed open")
	}
	for _, want := range []string{"withdrawn bb1", "1 Amendment (FR 1)", "1 Critique closed: A critique", "released: Next build"} {
		if !strings.Contains(m.status, want) {
			t.Errorf("status %q lacks %q", m.status, want)
		}
	}
}

func TestBuildConfirmRefusalReplansBarred(t *testing.T) {
	refused := &withdraw.RefusedError{Verb: "withdraw", Target: "bb1", Refusals: []withdraw.Refusal{{Kind: withdraw.OpenPivot, Beads: []string{"bb9"}, Fix: "triage the pivot first"}}}
	m, calls := buildOpenAt(t, buildFormOf(), func(in buildInput) (withdraw.Plan, error) {
		p, _ := buildPlanOf(in)
		if len(*callsRef) > 1 { // the re-plan after the refusal
			p.Refusals = refused.Refusals
		}
		return p, nil
	}, func() (withdraw.Result, error) { return withdraw.Result{}, refused })
	callsRef = calls
	m = press(t, planned(t, m), enterKey())
	if len(m.modals) != 1 || !m.modals[0].xs.barred || !m.modals[0].xs.build.preview {
		t.Fatalf("a refusal did not reopen the preview barred (status %q)", statusOf(m))
	}
	if v := viewOf(m); !strings.Contains(v, "Refused") || !strings.Contains(v, "triage the pivot first") {
		t.Errorf("barred preview lacks the refusal:\n%s", v)
	}
}

var callsRef *[]buildCall

func lossyBuildPlan(in buildInput) (withdraw.Plan, error) {
	p, _ := buildPlanOf(in)
	p.Inventory = withdraw.Inventory{Beads: []withdraw.BeadLeftovers{{ID: "bb1", Unintegrated: 2}}}
	return p, nil
}

func TestBuildDiscardKeyOnlyWhenTheInventoryLosesWork(t *testing.T) {
	m, calls := buildOpenAt(t, buildFormOf(), buildPlanOf, okRun)
	m = planned(t, m)
	if strings.Contains(hintsOfModal(m), "discard") {
		t.Errorf("D offered with nothing to lose: %s", hintsOfModal(m))
	}
	m = press(t, m, runeKey("D"))
	if len(m.modals) != 1 || (*calls)[len(*calls)-1].run {
		t.Error("D ran the withdraw with nothing to lose")
	}

	m, calls = buildOpenAt(t, buildFormOf(), lossyBuildPlan, okRun)
	m = planned(t, m)
	if !strings.Contains(hintsOfModal(m), "discard") {
		t.Errorf("D not offered with work to lose: %s", hintsOfModal(m))
	}
	m = press(t, m, enterKey())
	if !strings.Contains(viewOf(m), "Press D to discard") || (*calls)[len(*calls)-1].run {
		t.Errorf("enter did not warn:\n%s", viewOf(m))
	}
	press(t, m, runeKey("D"))
	if last := (*calls)[len(*calls)-1]; !last.run || !last.discard {
		t.Errorf("D did not discard and withdraw: %+v", last)
	}
}

func hintsOfModal(m Model) string {
	var hs []string
	for _, b := range m.modals[len(m.modals)-1].bindings() {
		h := b.Help()
		hs = append(hs, h.Key+" "+h.Desc)
	}
	return strings.Join(hs, " · ")
}

// A Checkpoint caused-by a real Rollback whose target is a landed Checkpoint on a Spec reads
// SpecLess: the landed Spec's FRs are never offered.
func TestLoadBuildFormRollbackSuccessorIsSpecLess(t *testing.T) {
	mk := func(id string, k contract.Kind, status string) bd.Bead {
		return bd.Bead{ID: id, Kind: k, Status: status, Created: epoch}
	}
	cp, cp0, rb, spec := mk("cp", contract.KindCheckpoint, "open"), mk("cp0", contract.KindCheckpoint, "closed"), mk("rb", contract.KindRollback, "closed"), mk("spec", contract.KindSpec, "closed")
	spec.Description = "## Functional Requirements\n1. a\n"
	cp.CausedBy, cp0.CausedBy, rb.Related = "rb", "spec", []string{"cp0"}
	bdtest.New(t, cp, cp0, rb, spec)
	f, err := loadBuildForm("cp")
	if err != nil || !f.SpecLess || len(f.FRs) != 0 {
		t.Errorf("form = %+v, err = %v", f, err)
	}
}

// A barred preview lets space take a toggled-in Build back out of the drop.
func TestBuildBarredPreviewUntoggles(t *testing.T) {
	refused := []withdraw.Refusal{{Kind: withdraw.OpenPivot, Beads: []string{"bb9"}, Fix: "triage the pivot first"}}
	m, _ := buildOpenAt(t, buildFormOf(), func(in buildInput) (withdraw.Plan, error) {
		p, _ := buildPlanOf(in)
		if len(in.Also) > 0 {
			p.Refusals = refused
		}
		return p, nil
	}, okRun)
	m = planned(t, m)
	m = press(t, m, spaceKey()) // toggle the released Build in: the plan is barred
	if !m.modals[0].xs.barred {
		t.Fatalf("not barred (status %q)", statusOf(m))
	}
	m = press(t, m, spaceKey()) // and out again
	if bs := m.modals[0].xs.build; len(bs.also) != 0 || m.modals[0].xs.barred {
		t.Errorf("space did not untoggle: also %v barred %v", bs.also, m.modals[0].xs.barred)
	}
}
