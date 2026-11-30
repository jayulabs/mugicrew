package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
)

// A Chart's Remnant (ADR 0434): a child of its landed Chart, found where the Chart lives.

func chartRemnantFixture(mut ...func(*bd.Bead)) []bd.Bead {
	rm := dbead("rm", contract.KindRemnant, "open", "ch", 1, func(b *bd.Bead) {
		b.Title, b.Description = "Remnant of Chart", remnantBody
	})
	for _, f := range mut {
		f(&rm)
	}
	return []bd.Bead{
		dbead("ch", contract.KindChart, "open", "", 1, func(b *bd.Bead) { b.Title = "Chart" }),
		dbead("l", contract.KindLanding, "closed", "ch", 1, func(b *bd.Bead) { b.CloseReason = "landed: abc" }),
		rm,
	}
}

func defogRows(g graphData, kind int, id string) (n int) {
	for _, r := range g.defogList(openChart) {
		if r.kind == kind && r.b != nil && r.b.ID == id {
			n++
		}
	}
	return n
}

func TestChartRemnantRowSitsUnderItsChartAndIsActionableWhileTakeable(t *testing.T) {
	g := graphData{beads: chartRemnantFixture()}
	if defogRows(g, dLeaf, "rm") != 1 || defogRows(g, dAct, "rm") != 1 {
		t.Errorf("want one tree row and one Actionable row: %v", crKeys(g))
	}
	rows := g.defogList(openChart)
	for i, r := range rows {
		if r.kind == dLeaf && r.b.ID == "rm" && (i == 0 || rows[i-1].b == nil || rows[i-1].b.ID != "ch") {
			t.Errorf("the Remnant's row is not directly under its Chart: %v", crKeys(g))
		}
	}
	for _, r := range execList(g.beads, nil) {
		if r.b != nil && r.b.ID == "rm" {
			t.Errorf("a Chart Remnant has an Execute row: kind %d", r.kind)
		}
	}
	if homeTab(g.beads[2], g.beads) != tabDefog {
		t.Error("a Chart Remnant's home is not the Defog tab")
	}

	held := chartRemnantFixture(blockedBy("run"))
	held = append(held, dbead("run", contract.KindBuild, "in_progress", "ch", 1))
	if g := (graphData{beads: held}); defogRows(g, dAct, "rm") != 0 || defogRows(g, dLeaf, "rm") != 1 {
		t.Errorf("a running child holds the Remnant out of Actionable: %v", crKeys(g))
	}
	frozen := chartRemnantFixture()
	frozen[0].BlockedBy = []string{"sig"}
	frozen = append(frozen, dbead("sig", contract.KindSignal, "open", "", 1))
	if g := (graphData{beads: frozen}); defogRows(g, dAct, "rm") != 0 {
		t.Errorf("a frozen Chart's Remnant is takeable: %v", crKeys(g))
	}
}

func TestChartRemnantRowTextAndDetail(t *testing.T) {
	beads := chartRemnantFixture(blockedBy("run"))
	beads = append(beads, dbead("run", contract.KindBuild, "in_progress", "ch", 1),
		dbead("rn", contract.KindCheckpoint, "open", "", 2, isContainer, func(b *bd.Bead) { b.Title, b.CausedBy = "Respun", "ch" }))
	g := graphData{beads: beads, strandCommits: map[string]int{"rm": 3}, w: 120, h: 40}
	tab := defogTab{g: g, w: 120, h: 40}
	var row dRow
	for _, r := range g.defogList(openChart) {
		if r.kind == dLeaf && r.b.ID == "rm" {
			row = r
		}
	}
	left, right := tab.line(row, 10, "", "", nil)
	left, right = ansi.Strip(left), ansi.Strip(right)
	for _, want := range []string{"held by 1 running", "respin waits on Renumber Respun"} {
		if !strings.Contains(left, want) {
			t.Errorf("hint lacks %q: %q", want, left)
		}
	}
	if strings.Contains(left, "stranded from") {
		t.Errorf("hint names a stranded checkpoint: %q", left)
	}
	if !strings.Contains(right, "3 commits · 2 kept · 3 children") {
		t.Errorf("summary = %q", right)
	}
	d := ansi.Strip(tab.rowText(row))
	for _, want := range []string{"stranded    t1..h1", "kept        effort/k1 c1..h1", "kept        effort/k2 c2..h2", "child       k1 build Do — obsolete: container landed; carried by rm", "child       k3 critique Three — y"} {
		if !strings.Contains(d, want) {
			t.Errorf("detail lacks %q:\n%s", want, d)
		}
	}
}

func crKeys(g graphData) (out []string) {
	for _, r := range g.defogList(openChart) {
		out = append(out, r.key)
	}
	return
}

// openChart opens the loose Charts' header and the Chart.
var openChart = map[string]bool{"i:": true, "ch": true}

// X on a Chart Remnant lists chart/<landed> and each kept ref and says the Chart then specs
// without the stranded work; the detail pane lists the stranded beads and paths after an exit.
func TestChartRemnantDropDialogAndStrandedDetail(t *testing.T) {
	orig := remnantSeams
	t.Cleanup(func() { remnantSeams = orig })
	remnantSeams.HasBranch = func(string) (bool, error) { return true, nil }
	g := graphData{beads: chartRemnantFixture(func(b *bd.Bead) {
		b.Description += "\nStranded-bead: b9 build Late work\nStranded-path: docs/late.md\nStranded-unknown: why"
	})}
	rm := g.beadByID("rm")
	m, _ := sized(t, 120, 40).dropRemnantKey(g, *rm)
	d := ansi.Strip(m.(Model).View())
	for _, want := range []string{"chart/ch", "effort/k1", "The landed Chart then specs without the stranded work"} {
		if !strings.Contains(d, want) {
			t.Errorf("dialog lacks %q:\n%s", want, d)
		}
	}
	if strings.Contains(d, "checkpoint/") {
		t.Errorf("dialog names a checkpoint ref:\n%s", d)
	}
	var h strings.Builder
	remnantFields(&h, rm, "")
	for _, want := range []string{"stranded bead", "b9 build Late work", "stranded path", "docs/late.md", "stranded list"} {
		if !strings.Contains(ansi.Strip(h.String()), want) {
			t.Errorf("detail lacks %q:\n%s", want, h.String())
		}
	}
}
