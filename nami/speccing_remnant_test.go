package nami

import (
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
)

const remnantBodyWithList = `Remnant of ws-chart, which a Forge merge landed at abc123.
Landed-tip: oldtip
Stranded: oldtip..newhead
Stranded-bead: ws-d1 grilling Pick the cache
Stranded-path: docs/adr/0900-cache.md
Child: ws-c1 open grilling Still open`

func closedRemnant(reason, body string) bd.Bead {
	return bd.Bead{ID: "ws-rem", Kind: contract.KindRemnant, Status: "closed", CloseReason: reason, Description: body}
}

func TestSpeccingPromptWithoutRemnantIsUnchanged(t *testing.T) {
	if got := speccingPromptWith("mc-x", remnantParagraph(bd.Bead{}, "")); got != speccingPrompt("mc-x") {
		t.Error("an empty Remnant paragraph changed the prompt")
	}
}

func TestRemnantParagraphDropped(t *testing.T) {
	p := remnantParagraph(closedRemnant("dropped", remnantBodyWithList), "")
	for _, want := range []string{"closed dropped", "Stranded: oldtip..newhead", "ws-d1 grilling Pick the cache", "docs/adr/0900-cache.md", "Child: ws-c1", "not decisions for this Spec", "not on mainline"} {
		if !strings.Contains(p, want) {
			t.Errorf("dropped paragraph lacks %q:\n%s", want, p)
		}
	}
}

func TestRemnantParagraphOffshootNamesSignal(t *testing.T) {
	p := remnantParagraph(closedRemnant("offshoot: ws-sig", remnantBodyWithList), "Chart the cache work")
	if !strings.Contains(p, "offshoot: ws-sig (Chart the cache work)") || !strings.Contains(p, "docs/adr/0900-cache.md") {
		t.Errorf("offshoot paragraph:\n%s", p)
	}
}

func TestRemnantParagraphUnknownListCarriesRuleOnly(t *testing.T) {
	body := "Remnant of ws-chart, which a Forge merge landed at abc123.\nLanded-tip: gone\nStranded-unknown: tip commit is gone\nStranded-bead: ws-d1 grilling X\nStranded-path: a/b"
	p := remnantParagraph(closedRemnant("dropped", body), "")
	if !strings.Contains(p, "closed after the last Approval") || strings.Contains(p, "ws-d1") || strings.Contains(p, "a/b") {
		t.Errorf("unknown paragraph:\n%s", p)
	}
}

func TestRemnantParagraphIgnoresOtherExits(t *testing.T) {
	for _, r := range []string{"", "respun: ws-r"} {
		if p := remnantParagraph(closedRemnant(r, remnantBodyWithList), ""); p != "" {
			t.Errorf("exit %q rendered %q", r, p)
		}
	}
}

// The dispatched speccing session's prompt carries the Chart's Remnant paragraph.
func TestReconcileChartSpeccingPromptCarriesRemnant(t *testing.T) {
	f, chart := landedGraph(t)
	f.Seed(bd.Bead{ID: "ws-rem", Kind: contract.KindRemnant, Labels: []string{"kind:remnant"}, Status: "closed", CloseReason: "dropped", Parent: "ws-chart", Description: remnantBodyWithList})
	h := &authoringHarness{f: f}
	if err := reconcileChart(stubCtx{h}, chart); err != nil {
		t.Fatal(err)
	}
	if len(h.invs) != 1 || !strings.Contains(h.invs[0].Prompt, "ws-d1 grilling Pick the cache") {
		t.Errorf("invocations %+v, want one whose prompt names the stranded bead", h.invs)
	}
}

func TestRespinParagraphNamesLandedChartAndListsNothingAbsent(t *testing.T) {
	p := respinParagraph("ws-old", "Cache the lookups")
	for _, want := range []string{"Cache the lookups", "closed defog beads and Survey", "as your own", "ws-old", "bd dep list ws-old --direction=up --json", "bd show ws-old"} {
		if !strings.Contains(p, want) {
			t.Errorf("respin paragraph lacks %q:\n%s", want, p)
		}
	}
	for _, absent := range []string{"Stranded", "Child:", "not on mainline"} {
		if strings.Contains(p, absent) {
			t.Errorf("respin paragraph lists %q:\n%s", absent, p)
		}
	}
}

func respinGraph(t *testing.T) *bdtest.Fake {
	t.Helper()
	f, _ := landedGraph(t)
	f.Seed(bd.Bead{ID: "ws-rem0", Kind: contract.KindRemnant, Labels: []string{"kind:remnant"}, Status: "closed", CloseReason: "respun: ws-respin", Parent: "ws-chart"})
	f.Seed(bd.Bead{ID: "ws-respin", Kind: contract.KindChart, Labels: []string{"kind:chart"}, Status: "open", Title: "Chart A", CausedBy: "ws-rem0", Container: true})
	return f
}

// A respin Chart's paragraph names the landed Chart by id, reached through the Remnant.
func TestChartRemnantParagraphRespinNamesLandedChartID(t *testing.T) {
	respinGraph(t)
	p, err := chartRemnantParagraph(bd.Bead{ID: "ws-respin"})
	if err != nil || !strings.Contains(p, "ws-chart") || !strings.Contains(p, "bd show ws-chart") {
		t.Errorf("paragraph %q, err %v", p, err)
	}
}

// A respin Chart that itself has a closed Remnant gets both paragraphs.
func TestChartRemnantParagraphRespinWithOwnRemnantRendersBoth(t *testing.T) {
	f := respinGraph(t)
	f.Seed(bd.Bead{ID: "ws-rem1", Kind: contract.KindRemnant, Labels: []string{"kind:remnant"}, Status: "closed", CloseReason: "dropped", Parent: "ws-respin", Description: remnantBodyWithList})
	p, err := chartRemnantParagraph(bd.Bead{ID: "ws-respin"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"bd show ws-chart", "What landed before", "closed dropped", "ws-d1 grilling Pick the cache"} {
		if !strings.Contains(p, want) {
			t.Errorf("paragraph lacks %q:\n%s", want, p)
		}
	}
}
