package luffy

import (
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
)

func TestRespinSectionCarriesSeedLandedTipAndMembers(t *testing.T) {
	swap(t, &seedOf, func(string) (string, error) { return "seed123\n", nil })
	bdtest.New(t,
		bd.Bead{ID: "r", Kind: contract.KindRemnant, Status: "open"},
		bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open", CausedBy: "r"},
		bd.Bead{ID: "ws-b", Title: "Refiled build", Kind: contract.KindBuild, Parent: "cp"},
		bd.Bead{ID: "ws-r", Title: "A review", Kind: contract.KindReview, Parent: "cp"})
	cp := bd.Bead{ID: "cp", Description: "Respin of Old, which a Forge merge landed at abc; Remnant r.\nLanded-tip: tip999\n"}
	got, _ := respinSection(cp)
	for _, want := range []string{"Landed-tip: tip999", "seed123", "Refiled build", "A respin's Packet", "approval-body.md"} {
		if !strings.Contains(got, want) {
			t.Errorf("section missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "A review") {
		t.Errorf("non-member kinds listed:\n%s", got)
	}
}

func TestRespinSectionEmptyForOrdinaryCheckpoint(t *testing.T) {
	bdtest.New(t, bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open"})
	if got, _ := respinSection(bd.Bead{ID: "cp", Description: "Spec: x"}); got != "" {
		t.Errorf("non-respin section = %q, want empty", got)
	}
	if got, _ := withRespin("P", bd.Bead{ID: "cp", Description: "plain"}); got != "P" {
		t.Errorf("withRespin changed a non-respin prompt: %q", got)
	}
}

func TestRespinSectionForRespinChartReadsSeedOffChartBranch(t *testing.T) {
	swap(t, &chartSeedOf, func(id string) (string, error) {
		if id != "ch" {
			t.Errorf("seed read for %q, want the respin Chart", id)
		}
		return "chartseed1\n", nil
	})
	swap(t, &seedOf, func(string) (string, error) { t.Error("read a checkpoint/ seed for a Chart"); return "", nil })
	bdtest.New(t,
		bd.Bead{ID: "old", Title: "Old Chart", Kind: contract.KindChart, Status: "closed"},
		bd.Bead{ID: "r", Title: "Remnant of Old", Kind: contract.KindRemnant, Status: "closed", Parent: "old",
			Description: "Remnant of old, which a Forge merge landed at sha777.\nLanded-tip: tip999\n"},
		bd.Bead{ID: "ch", Kind: contract.KindChart, Status: "open", CausedBy: "r"},
		bd.Bead{ID: "g", Title: "Refiled grilling", Kind: contract.KindGrilling, Parent: "ch"},
		bd.Bead{ID: "cc", Title: "Replay it", Kind: contract.KindChartConflict, Parent: "ch"},
		bd.Bead{ID: "ap", Title: "An approval", Kind: contract.KindApproval, Parent: "ch"})
	got, err := respinSection(bd.Bead{ID: "ch", Kind: contract.KindChart})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"respin Chart", "A respin Chart's Packet", "Old Chart", "sha777", "Landed-tip: tip999", "chart/ch", "chartseed1", "Refiled grilling", "Replay it"} {
		if !strings.Contains(got, want) {
			t.Errorf("section missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "An approval") || strings.Contains(got, "A respin's Packet\"") {
		t.Errorf("section lists a non-member or the Checkpoint text:\n%s", got)
	}
}

func TestRespinSectionEmptyForOrdinaryChart(t *testing.T) {
	bdtest.New(t, bd.Bead{ID: "ch", Kind: contract.KindChart, Status: "open"})
	if got, _ := respinSection(bd.Bead{ID: "ch", Kind: contract.KindChart}); got != "" {
		t.Errorf("ordinary Chart section = %q, want empty", got)
	}
}
