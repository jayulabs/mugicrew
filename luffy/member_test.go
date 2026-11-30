package luffy

import (
	"errors"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
)

// memberFixture seeds the Initiative and its members; sigBody is ws-sig's description.
func memberFixture(t *testing.T, sigBody string) *bdtest.Fake {
	t.Helper()
	ini := bd.Bead{ID: "ws-ini", Kind: contract.KindInitiative, Status: "open", Title: "Big effort",
		Description: "## Done when\n\nEverything ships.\n\n## Phases\n\n1. first (under way)\n2. second\n\n## Notes\n\nnote\n"}
	all := []bd.Bead{ini,
		{ID: "ws-sig", Kind: contract.KindSignal, Status: "open", Title: "me", Parent: "ws-ini", Description: sigBody},
		{ID: "ws-b", Kind: contract.KindChart, Status: "open", Title: "chart sib", Parent: "ws-ini", Labels: []string{"context:api"}},
		{ID: "ws-a", Kind: contract.KindSignal, Status: "open", Title: "signal sib", Parent: "ws-ini"},
		{ID: "ws-z", Kind: contract.KindSpec, Status: "closed", Title: "closed sib", Parent: "ws-ini"},
		{ID: "ws-other", Kind: contract.KindSignal, Status: "open", Title: "elsewhere", Parent: "ws-x"},
	}
	return stubRequire(t, false, "ws-ini", all...)
}

func TestLaunchMemberSectionForInitiativeParentedSignal(t *testing.T) {
	memberFixture(t, "")
	got := launchPrompt(t)
	rest := got[strings.Index(got, "## Member of an Initiative"):]
	for _, want := range []string{"ws-ini — Big effort", "Everything ships.", "1. first (under way)", "2. second",
		"- ws-a — signal sib [undecided] (signal)", "- ws-b — chart sib [api] (chart)",
		`bd close ws-sig --reason "later:`, "mugicrew duplicate ws-sig <sibling>"} {
		if !strings.Contains(rest, want) {
			t.Errorf("section missing %q:\n%s", want, rest)
		}
	}
	for _, bad := range []string{"ws-z", "ws-other", "- ws-sig", "note\n"} {
		if strings.Contains(rest, bad) {
			t.Errorf("section must not contain %q", bad)
		}
	}
	if !strings.Contains(rest, "Never `mugicrew duplicate <signal> <initiative>`") {
		t.Error("section must forbid superseding with the Initiative")
	}
	if strings.Index(rest, "ws-a —") > strings.Index(rest, "ws-b —") {
		t.Error("siblings sorted by ID")
	}
}

func TestLaunchLooseSignalHasNoMemberSection(t *testing.T) {
	memberFixture(t, "")
	stubRequire(t, false, "")
	if strings.Contains(launchPrompt(t), "Member of an Initiative") {
		t.Error("loose Signal must render today's prompt")
	}
}

func TestLaunchMemberSectionDroppedOnFailingRead(t *testing.T) {
	f := memberFixture(t, "")
	f.FailOn("List", "*", errors.New("boom"))
	if strings.Contains(launchPrompt(t), "Member of an Initiative") {
		t.Error("a failing read drops the section, not the launch")
	}
}

func TestLaunchMemberSectionBelongOffer(t *testing.T) {
	f := memberFixture(t, "")
	off := launchPrompt(t)
	off = off[strings.Index(off, "## Member of an Initiative"):]
	if !strings.Contains(off, "mugicrew initiative release ws-sig") || strings.Contains(off, "initiative adopt") {
		t.Errorf("setting off offers release only:\n%s", off)
	}

	other := bd.Bead{ID: "ws-ini2", Kind: contract.KindInitiative, Status: "open", Title: "Other", Description: "## Done when\n\nOther done.\n"}
	setRequire(t, f, true, "ws-ini")
	f.Seed(other)
	on := launchPrompt(t)
	rest := on[strings.Index(on, "## Member of an Initiative"):]
	for _, want := range []string{"mugicrew initiative adopt ws-sig <initiativeID>", "ws-ini2 — Other", "Other done.", "REJECT", "mugicrew triage member ws-sig"} {
		if !strings.Contains(rest, want) {
			t.Errorf("missing %q:\n%s", want, rest)
		}
	}
	if strings.Contains(rest, "against that Initiative's body") {
		t.Error("the move offer must send Luffy to triage member")
	}
	if strings.Contains(rest, "initiative release") {
		t.Error("release must not be offered under the setting")
	}
	if strings.Contains(rest[strings.Index(rest, "Open Initiatives"):], "ws-ini —") {
		t.Error("current parent excluded from the move list")
	}
}

// A member Signal is not open to REROUTE: it has Initiative-placement rules to follow.
func TestMemberSectionExcludesReroute(t *testing.T) {
	got := memberSection("ws-sig", bd.Bead{ID: "ws-ini"}, nil, false, nil)
	if !strings.Contains(got, "REROUTE is not open to a member") {
		t.Errorf("member section must exclude REROUTE:\n%s", got)
	}
}

// orderedFixture: ws-sig is ordered against container ws-ctr, a Checkpoint that is a
// direct Initiative child, named on Phases line 1. after lists the beads ws-sig is blocked
// by, before the beads blocked by ws-sig (blocks edges, both ways).
func orderedFixture(t *testing.T, body string, after, before []string) *bdtest.Fake {
	t.Helper()
	f := memberFixture(t, body)
	f.Seed(bd.Bead{ID: "ws-ctr", Kind: contract.KindCheckpoint, Status: "open", Title: "cause container", Parent: "ws-ini"})
	f.Mutate("ws-ini", func(b *bd.Bead) {
		b.Description = "## Done when\n\nEverything ships.\n\n## Phases\n\n1. cause container [api] (under way)\n2. second\n"
	})
	f.Mutate("ws-sig", func(b *bd.Bead) { b.BlockedBy = after })
	for _, id := range before {
		f.Mutate(id, func(b *bd.Bead) { b.BlockedBy = append(b.BlockedBy, "ws-sig") })
	}
	return f
}

func TestMemberSectionOrderedFollowUp(t *testing.T) {
	orderedFixture(t, "Order: follow-up of cause container", []string{"ws-ctr"}, nil)
	got := launchPrompt(t)
	for _, want := range []string{"Ordered: follow-up of cause container (phase: 1. cause container [api] (under way))",
		"leave it blocked", "Never park it", "closed same-context sibling does not count"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
}

func TestMemberSectionOrderedPrerequisite(t *testing.T) {
	orderedFixture(t, "Order: prerequisite of cause container", nil, []string{"ws-ctr"})
	got := launchPrompt(t)
	for _, want := range []string{"Ordered: prerequisite of cause container (phase: 1. cause container [api] (under way))",
		"<title> [<context>, prerequisite of cause container]", "exception to ADR 0252 §3"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
}

func TestMemberSectionUnorderedByteIdentical(t *testing.T) {
	f := memberFixture(t, "")
	// edges to non-containers
	f.Mutate("ws-sig", func(b *bd.Bead) { b.BlockedBy = []string{"ws-a"} })
	f.Mutate("ws-b", func(b *bd.Bead) { b.BlockedBy = []string{"ws-sig"} })
	want := memberSection("ws-sig", f.Bead("ws-ini"), []bd.Bead{f.Bead("ws-a"), f.Bead("ws-b")}, false, nil)
	if got := launchPrompt(t); !strings.Contains(got, want) || strings.Contains(got, "Ordered:") {
		t.Errorf("an unordered member's section must be unchanged:\n%s", got)
	}
}

// An unclosed member Errand is its own container (FR23): an offshoot ordered against
// it still renders the Ordered: line, and the phase falls back when none names it.
func TestMemberSectionOrderedAgainstMemberErrand(t *testing.T) {
	f := orderedFixture(t, "Order: follow-up of member errand", []string{"ws-errand"}, nil)
	f.Seed(bd.Bead{ID: "ws-errand", Kind: contract.KindErrand, Status: "closed", Title: "member errand", Parent: "ws-ini"})
	got := launchPrompt(t)
	for _, want := range []string{"Ordered: follow-up of member errand (phase: not named on Phases)", "Never park it"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
}
