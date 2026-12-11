package bd

import (
	"errors"
	"testing"

	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/registry"
)

// Every kind in Spec D9's table, under a container stamped by this Device, by another,
// and unstamped, with and without a sync remote.
func TestBranchOwnerEveryKind(t *testing.T) {
	needs := map[contract.Kind]bool{}
	for _, k := range []contract.Kind{contract.KindSurvey, contract.KindGrilling, contract.KindResearch, contract.KindPrototype,
		contract.KindChartConflict, contract.KindChart, contract.KindBuild, contract.KindCritique, contract.KindConflict,
		contract.KindSurgery, contract.KindReview, contract.KindForgeReview, contract.KindApproval, contract.KindCheckpoint,
		contract.KindLanding, contract.KindMRWatch, contract.KindRemnant, contract.KindPivot} {
		needs[k] = true
	}
	for _, k := range []contract.Kind{contract.KindInitiative, contract.KindErrand, contract.KindLatch, contract.KindDiscussion,
		contract.KindCheckup, contract.KindSpec, contract.KindRollback, contract.KindSignal} {
		needs[k] = false
	}
	for kind, need := range needs {
		for _, c := range []struct {
			stamp string
			sync  bool
			want  string
		}{{"mine", true, ""}, {"other", true, "other"}, {"", true, ""}, {"mine", false, ""}, {"other", false, ""}, {"", false, ""}} {
			t.Cleanup(PinSyncRemote(c.sync))
			cont := Bead{ID: "c", Kind: contract.KindCheckpoint, Container: true}
			if c.stamp != "" {
				cont.Labels = []string{"device:" + c.stamp}
			}
			b := Bead{ID: "b", Kind: kind, Parent: "c"}
			switch registry.BranchOf(kind) {
			case registry.BranchSelf:
				b = cont
				b.Kind = kind
			case registry.BranchHost:
				b.Parent = ""
			}
			r := BranchResolver{
				Get:   func(id string) (Bead, error) { return cont, nil },
				Gates: func(Bead) (string, error) { return "c", nil },
			}
			got, err := BranchOwner(b, "mine", r)
			want := c.want
			if !need {
				want = ""
			}
			if err != nil || got != want {
				t.Errorf("%s stamp=%q sync=%v: got %q,%v want %q", kind, c.stamp, c.sync, got, err, want)
			}
		}
	}
}

func TestBranchOwnerEdges(t *testing.T) {
	t.Cleanup(PinSyncRemote(true))
	cp := Bead{ID: "cp", Labels: []string{"device:other"}}
	r := BranchResolver{Get: func(id string) (Bead, error) {
		if id == "cp" {
			return cp, nil
		}
		return Bead{}, errors.New("gone")
	}}
	rem := Bead{ID: "r", Kind: contract.KindRemnant, Related: []string{"cp"}}
	if got, _ := BranchOwner(rem, "me", r); got != "other" {
		t.Errorf("remnant related = %q", got)
	}
	pv := Bead{ID: "p", Kind: contract.KindPivot, Metadata: Meta{"raise_checkpoint": []byte(`"cp"`)}}
	if got, _ := BranchOwner(pv, "me", r); got != "other" {
		t.Errorf("pivot metadata = %q", got)
	}
	if _, err := BranchOwner(Bead{Kind: contract.KindBuild, Parent: "zz"}, "me", r); err == nil {
		t.Error("failed read must error, not pass")
	}
	if got, _ := BranchOwner(Bead{Kind: contract.KindBuild}, "me", r); got != "" {
		t.Errorf("parentless = %q", got)
	}
	if BranchOnLine("other") != "branch on Device other" {
		t.Error(BranchOnLine("other"))
	}
}
