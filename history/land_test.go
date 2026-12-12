package history

import (
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
)

// One case per refusal of the shared Rollback table, plus the pass.
func TestRollbackRefusalTable(t *testing.T) {
	cs := []git.MainlineCommit{
		{SHA: "9", Reverts: "cp-rolled"},
		{SHA: "8", Kind: "checkpoint", Lands: "cp-rolled"},
		{SHA: "7", Kind: "checkpoint", Lands: "cp-pending"},
		{SHA: "6", Kind: "checkpoint", Lands: "cp-ff"},
		{SHA: "5", Kind: "chart", Lands: "ch"},
		{SHA: "4", Kind: "spec", Lands: "sp"},
		{SHA: "3", Subject: "plain"},
		{SHA: "2", Kind: "checkpoint", Lands: "cp-ok"},
	}
	beads := []bd.Bead{
		{ID: "rb1", Kind: contract.KindRollback, Status: "open", Related: []string{"cp-pending"}},
		{ID: "rb2", Kind: contract.KindRollback, Status: "closed", CloseReason: bd.FixForwardCloseReason("cp-new"), Related: []string{"cp-ff"}},
	}
	badges := Badges(cs, beads)
	for _, tc := range []struct {
		name string
		sha  string
		want string
	}{
		{"revert", "9", "a revert can't be rolled back"},
		{"rolled back", "8", "cp-rolled: already rolled back"},
		{"pending", "7", "cp-pending: rollback pending"},
		{"fixed forward", "6", "cp-ff: already fixed forward"},
		{"chart", "5", "a Chart land can't be rolled back"},
		{"spec", "4", "a Spec anchor can't be rolled back"},
		{"plain", "3", "not a land"},
		{"ok", "2", ""},
	} {
		for _, c := range cs {
			if c.SHA == tc.sha {
				if got := RollbackRefusal(Classify(c, badges), true); got != tc.want {
					t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
				}
			}
		}
	}
	if got := RollbackRefusal(Class{}, false); got != "nothing to roll back" {
		t.Errorf("no commit: %q", got)
	}
	if _, ok := FindLand(cs, "cp-ok"); !ok {
		t.Error("FindLand missed cp-ok")
	}
	if _, ok := FindLand(cs, "cp-nope"); ok {
		t.Error("FindLand found a missing land")
	}
}
