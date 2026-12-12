package bd

import (
	"testing"

	"jayulabs.org/mugicrew/contract"
)

func TestRejectReason(t *testing.T) {
	for in, want := range map[string]string{
		"": "rejected", "  ": "rejected", "dup": "rejected: dup",
		"rejected: x": "rejected: x", "Rejected: X": "Rejected: X", "REJECTED": "REJECTED",
	} {
		if got := RejectReason(in); got != want {
			t.Errorf("RejectReason(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRejectable(t *testing.T) {
	sig := Bead{ID: "a", Kind: contract.KindSignal, Status: "open"}
	if !Rejectable(sig) {
		t.Error("an open unclaimed Signal is rejectable")
	}
	for name, b := range map[string]Bead{
		"claimed":     {ID: "a", Kind: contract.KindSignal, Status: "open", Assignee: "x"},
		"in progress": {ID: "a", Kind: contract.KindSignal, Status: "in_progress"},
		"closed":      {ID: "a", Kind: contract.KindSignal, Status: "closed"},
		"not signal":  {ID: "a", Kind: contract.KindBuild, Status: "open"},
	} {
		if Rejectable(b) {
			t.Errorf("%s must not be rejectable", name)
		}
	}
}
