package main

import (
	"bytes"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
)

func memberVerbGraph(t *testing.T, parent bd.Bead) *bdtest.Fake {
	t.Helper()
	return bdtest.New(t, parent,
		bd.Bead{ID: "ws-sig", Kind: contract.KindSignal, Status: "open", Title: "me", Parent: parent.ID},
		bd.Bead{ID: "ws-sib", Kind: contract.KindSignal, Status: "open", Title: "signal sib", Parent: parent.ID})
}

func TestTriageMemberPrintsSectionForOpenInitiativeParent(t *testing.T) {
	f := memberVerbGraph(t, bd.Bead{ID: "ws-ini", Kind: contract.KindInitiative, Status: "open", Title: "Big effort",
		Description: "## Done when\n\nEverything ships.\n\n## Phases\n\n1. first (under way)\n"})
	var out bytes.Buffer
	if err := runTriageMember([]string{"ws-sig"}, &out); err != nil {
		t.Fatalf("runTriageMember: %v", err)
	}
	got := out.String()
	for _, want := range []string{"## Member of an Initiative", "ws-ini — Big effort", "Everything ships.", "1. first (under way)", "- ws-sib — signal sib"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
	for _, c := range f.Calls() {
		if !strings.HasPrefix(c, "Show") && !strings.HasPrefix(c, "List") && !strings.HasPrefix(c, "Edges") && !strings.HasPrefix(c, "Comments") {
			t.Errorf("verb must not write; call %q", c)
		}
	}
}

func TestTriageMemberNoOpenInitiativeParentErrorsAndPrintsNothing(t *testing.T) {
	cases := map[string]bd.Bead{
		"closed initiative": {ID: "ws-ini", Kind: contract.KindInitiative, Status: "closed", Title: "x"},
		"non-initiative":    {ID: "ws-ini", Kind: contract.KindChart, Status: "open", Title: "x"},
	}
	for name, parent := range cases {
		t.Run(name, func(t *testing.T) {
			memberVerbGraph(t, parent)
			var out bytes.Buffer
			err := runTriageMember([]string{"ws-sig"}, &out)
			if err == nil || !strings.Contains(err.Error(), "ws-sig") || !strings.Contains(err.Error(), "no open Initiative parent") || strings.Contains(err.Error(), "\n") {
				t.Errorf("err = %v, want one-line reason naming ws-sig", err)
			}
			if out.Len() != 0 {
				t.Errorf("stdout = %q, want empty", out.String())
			}
		})
	}
	t.Run("no parent", func(t *testing.T) {
		bdtest.New(t, bd.Bead{ID: "ws-sig", Kind: contract.KindSignal, Status: "open"})
		var out bytes.Buffer
		err := runTriageMember([]string{"ws-sig"}, &out)
		if err == nil || !strings.Contains(err.Error(), "no open Initiative parent") || out.Len() != 0 {
			t.Errorf("err = %v out = %q", err, out.String())
		}
	})
}

func TestTriageMemberUsageErrors(t *testing.T) {
	for _, argv := range [][]string{nil, {"a", "b"}} {
		err := runTriageMember(argv, &bytes.Buffer{})
		if err == nil || !strings.HasPrefix(err.Error(), "usage: mugicrew triage member") {
			t.Errorf("argv %v: err = %v, want usage", argv, err)
		}
	}
}
