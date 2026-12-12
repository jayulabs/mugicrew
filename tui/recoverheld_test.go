package tui

import (
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/chopper"
	"jayulabs.org/mugicrew/contract"
)

// x on a closed bead that is not stranded but holds its effort branch names the branch and its
// ways out, not a bare "nothing to recover" (Spec mc-lbs7a FR 9); one holding nothing stays plain.
func TestXOnClosedBeadNamesHeldBranch(t *testing.T) {
	t.Cleanup(bd.PinActor("me"))
	b := bd.Bead{ID: "crit.1", Kind: contract.KindCritique, Status: "closed", Title: "Closed critique"}
	for _, held := range []bool{true, false} {
		calls := stubActions(t)
		_ = calls
		seam(t, &assessRecover, func(string, chopper.Opts) (chopper.Inventory, string, error) {
			return chopper.Inventory{Bead: b, HeldBranch: held}, "", nil
		})
		m := sized(t, 160, 50)
		o, cmd := m.openRecover(graphData{}, b)
		got := statusOf(settle(t, o.(Model), cmd))
		want := "crit.1: nothing to recover"
		if held {
			want += "; " + bd.HeldHint([]bd.Bead{b})
		}
		if len(got) < len(want) { // the status line truncates a long hint
			want = want[:len(got)]
		}
		if got != want {
			t.Errorf("held=%v: status %q, want %q", held, got, want)
		}
		if held && !strings.Contains(got, "effort/crit.1") {
			t.Errorf("status does not name the branch: %q", got)
		}
	}
}
