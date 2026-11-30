package luffy

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
)

func TestTriagePromptAdoptionOffer(t *testing.T) {
	base := triagePrompt("ws-sig", "", "", "", nil, nil)
	if got := triagePrompt("ws-sig", "", "", "", nil, []bd.Bead{}); got != base {
		t.Error("no offers must leave the prompt byte-identical")
	}
	ini := bd.Bead{ID: "ws-ini", Title: "Ship it", Description: "## Done when\n\nUsers can ship.\n\n## Phases\n- one"}
	rest, ok := strings.CutPrefix(triagePrompt("ws-sig", "", "", "", nil, []bd.Bead{ini}), base)
	if !ok {
		t.Fatal("the offer must be appended")
	}
	for _, want := range []string{"## Adoption offer", "ws-ini — Ship it", "Users can ship.", "mugicrew initiative adopt ws-sig <initiativeID>", "BEFORE any mugicrew reconcile", "mutually exclusive", "mugicrew triage member ws-sig", "Settle REROUTE", "On no, write nothing", "In the first round, alongside the frontier"} {
		if !strings.Contains(rest, want) {
			t.Errorf("offer missing %q:\n%s", want, rest)
		}
	}
	if !strings.Contains(rest, "it is outside it.") || strings.Contains(rest, "starts outside it") {
		t.Errorf("no Initiative: line must say outside without a reason:\n%s", rest)
	}
	with := triagePrompt("ws-sig", "", "", "Order: none\nInitiative: outside (filer: unrelated)\n", nil, []bd.Bead{ini})
	if !strings.Contains(with, `its body says "Initiative: outside (filer: unrelated)".`) {
		t.Errorf("the Initiative: line must be quoted:\n%s", with)
	}
	if strings.Contains(rest, "- one") {
		t.Error("Done when must stop at the next section")
	}
}

func TestLaunchOffersAdoptionOnlyForOffshootOfInitiativeMember(t *testing.T) {
	f := bdtest.New(t,
		bd.Bead{ID: "ws-sig", Kind: contract.KindSignal, DiscoveredFrom: []string{"ws-kid"}},
		bd.Bead{ID: "ws-kid", Parent: "ws-ini"},
		bd.Bead{ID: "ws-ini", Kind: contract.KindInitiative, Status: "open", Title: "T", Description: "## Done when\nx"},
		bd.Bead{ID: "ws-plain", Parent: "ws-other"},
		bd.Bead{ID: "ws-other", Kind: contract.KindChart, Status: "open"},
		bd.Bead{ID: "ws-plain-sig", DiscoveredFrom: []string{"ws-plain"}},
		bd.Bead{ID: "ws-none"})

	if got := adoptionOffers("ws-sig"); len(got) != 1 || got[0].ID != "ws-ini" {
		t.Errorf("offshoot offers = %v, want ws-ini", got)
	}
	f.Mutate("ws-sig", func(b *bd.Bead) { b.Parent = "ws-ini" })
	if got := adoptionOffers("ws-sig"); got != nil {
		t.Errorf("parented Signal offers = %v, want none", got)
	}
	if got := adoptionOffers("ws-plain-sig"); got != nil {
		t.Errorf("non-offshoot offers = %v, want none", got)
	}
	if got := adoptionOffers("ws-none"); got != nil {
		t.Errorf("sourceless Signal offers = %v, want none", got)
	}
}

func TestAdoptionOffersClimbDedupeAndSurviveErrors(t *testing.T) {
	f := bdtest.New(t,
		bd.Bead{ID: "ws-sig"},
		bd.Bead{ID: "ws-a", Kind: contract.KindInitiative, Status: "open", Description: "## Done when\nx"},
		bd.Bead{ID: "ws-b", Kind: contract.KindInitiative, Status: "open", Description: "## Done when\nx"},
		bd.Bead{ID: "ws-done", Kind: contract.KindInitiative, Status: "closed", Description: "## Done when\nx"},
		bd.Bead{ID: "ws-bodyless", Kind: contract.KindInitiative, Status: "open", Description: "seed"},
		bd.Bead{ID: "ws-bl-kid", Parent: "ws-bodyless"},
		bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Parent: "ws-b"},
		bd.Bead{ID: "ws-defog", Parent: "ws-chart"},
		bd.Bead{ID: "ws-direct", Parent: "ws-a"},
		bd.Bead{ID: "ws-twin", Parent: "ws-a"},
		bd.Bead{ID: "ws-closed", Parent: "ws-done"},
		bd.Bead{ID: "ws-deep", Parent: "ws-defog"},
		bd.Bead{ID: "ws-bad", Parent: "ws-missing"})
	ids := func() (out []string) {
		for _, o := range adoptionOffers("ws-sig") {
			out = append(out, o.ID)
		}
		return
	}
	for _, c := range []struct {
		name string
		srcs []string
		want []string
	}{
		{"defog source", []string{"ws-defog"}, []string{"ws-b"}},
		{"drained open Initiative offered", []string{"ws-direct"}, []string{"ws-a"}},
		{"bodyless not offered", []string{"ws-bl-kid"}, nil},
		{"closed not offered", []string{"ws-closed"}, nil},
		{"two sources one offer", []string{"ws-direct", "ws-twin"}, []string{"ws-a"}},
		{"two initiatives sorted", []string{"ws-defog", "ws-direct"}, []string{"ws-a", "ws-b"}},
		{"too deep", []string{"ws-deep"}, nil},
		{"source read error skips source", []string{"ws-gone", "ws-direct"}, []string{"ws-a"}},
		{"read error skips source", []string{"ws-bad", "ws-direct"}, []string{"ws-a"}},
	} {
		f.Mutate("ws-sig", func(b *bd.Bead) { b.DiscoveredFrom = c.srcs })
		if got := ids(); !slices.Equal(got, c.want) {
			t.Errorf("%s: offers = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestLaunchSurvivesFailingOfferSeam(t *testing.T) {
	f := bdtest.New(t, bd.Bead{ID: "ws-sig", Kind: contract.KindSignal})
	f.FailOn("Show", "ws-sig", errors.New("read failed"))
	h := &stubHarness{}
	if _, err := (Luffy{}).Launch(stubCtx{h}, contract.Bead{ID: "ws-sig", Kind: contract.KindSignal}); err != nil {
		t.Fatalf("Launch: %v", err)
	}
	if !strings.HasSuffix(h.inv.Prompt, triagePrompt("ws-sig", "", "", "", declaredContexts(), nil)) {
		t.Error("a failing offer read must yield the base triage prompt")
	}
}
