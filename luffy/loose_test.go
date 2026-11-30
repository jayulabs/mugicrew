package luffy

import (
	"errors"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
)

func looseInis() []bd.Bead {
	return []bd.Bead{
		{ID: "ws-b", Kind: contract.KindInitiative, Status: "open", Title: "B", Description: "## Done when\n\nB done.\n\n## Phases\n1. phase-b-secret\n"},
		{ID: "ws-a", Kind: contract.KindInitiative, Status: "open", Title: "A", Description: "## Done when\n\nA done."},
		{ID: "ws-bodyless", Kind: contract.KindInitiative, Status: "open", Title: "Bodyless", Description: "seed"},
		{ID: "ws-closed", Kind: contract.KindInitiative, Status: "closed", Title: "Closed", Description: "## Done when\n\nx"},
	}
}

func TestLaunchLooseSignalListsOpenInitiatives(t *testing.T) {
	stubRequire(t, false, "", looseInis()...)
	got := launchPrompt(t)
	i := strings.Index(got, "## Loose Signal")
	if i < 0 {
		t.Fatalf("loose section missing:\n%s", got)
	}
	rest := got[i:]
	for _, want := range []string{"- ws-a — A\n  Done when: A done.", "- ws-b — B\n  Done when: B done.",
		"mugicrew initiative adopt ws-sig <initiativeID>", "mugicrew triage member ws-sig", "bd show <initiativeID>",
		"REROUTE", "INITIATIVE", "explicit yes", "BEFORE any mugicrew reconcile"} {
		if !strings.Contains(rest, want) {
			t.Errorf("section missing %q:\n%s", want, rest)
		}
	}
	for _, bad := range []string{"ws-bodyless", "ws-closed", "phase-b-secret", "## Phases", "later:", "close"} {
		if strings.Contains(rest, bad) {
			t.Errorf("section must not contain %q:\n%s", bad, rest)
		}
	}
	if strings.Index(rest, "ws-a —") > strings.Index(rest, "ws-b —") {
		t.Error("Initiatives sorted by ID")
	}
}

func TestLaunchLooseSectionAbsentWithoutListableInitiative(t *testing.T) {
	stubRequire(t, false, "", looseInis()[2:]...)
	if strings.Contains(launchPrompt(t), "## Loose Signal") {
		t.Error("no listable Initiative: prompt must be today's")
	}
}

func TestLaunchLooseSectionAbsentForParentedAndRequire(t *testing.T) {
	stubRequire(t, false, "ws-b", looseInis()...)
	if strings.Contains(launchPrompt(t), "## Loose Signal") {
		t.Error("parented Signal gets no loose section")
	}
	stubRequire(t, true, "", looseInis()...)
	if strings.Contains(launchPrompt(t), "## Loose Signal") {
		t.Error("Require Initiatives gets no loose section")
	}
}

func TestLaunchLooseSectionAbsentWithAdoptionOffers(t *testing.T) {
	f := stubRequire(t, false, "", looseInis()...)
	f.Seed(bd.Bead{ID: "ws-src", Parent: "ws-a"})
	f.Mutate("ws-sig", func(b *bd.Bead) { b.DiscoveredFrom = []string{"ws-src"} })
	p := launchPrompt(t)
	if !strings.Contains(p, "## Adoption offer") || strings.Contains(p, "## Loose Signal") {
		t.Errorf("offshoot gets the Adoption offer only:\n%s", p)
	}
}

func TestLaunchLooseSectionDroppedOnFailingRead(t *testing.T) {
	f := stubRequire(t, false, "", looseInis()...)
	f.FailOn("List", "*", errors.New("boom"))
	if strings.Contains(launchPrompt(t), "## Loose Signal") {
		t.Error("a failing read drops the section, not the launch")
	}
}
