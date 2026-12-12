package bd

import (
	"testing"

	"jayulabs.org/mugicrew/contract"
)

// The shared pause decision words p's status suffix for every bead shape, and a direction
// the label does not imply is a no-op the verbs report instead of writing.
func TestDecidePause(t *testing.T) {
	manual := []string{"paused:" + PausedManual}
	foreign := []string{"paused:" + PausedForeignHold}
	for _, c := range []struct {
		name    string
		b       Bead
		anc     string
		dir     PauseDir
		unpause bool // Unpause direction of the write
		noop    bool
		refuse  string
		suffix  string
	}{
		{"leaf pause", Bead{ID: "a"}, "", PauseToggle, false, false, "", ""},
		{"leaf unpause by label", Bead{ID: "a", Labels: manual}, "", PauseToggle, true, false, "", ""},
		{"container pause", Bead{ID: "a", Container: true}, "", PausePause, false, false, "", " — its open members are out of dispatch too"},
		{"running container pause", Bead{ID: "a", Container: true, Status: "in_progress"}, "", PausePause, false, false, "", " — its open members are out of dispatch too; the running effort continues"},
		{"initiative pause", Bead{ID: "a", Container: true, Kind: contract.KindInitiative}, "", PausePause, false, false, "", " — its open member chains are out of dispatch too"},
		{"in-progress pause", Bead{ID: "a", Status: "in_progress"}, "", PausePause, false, false, "", " — the running effort continues"},
		{"foreign-hold pause", Bead{ID: "a", Labels: foreign}, "", PausePause, false, false, "", " — foreign-hold stays until the loop lifts it"},
		{"container unpause", Bead{ID: "a", Container: true, Labels: manual}, "", PauseUnpause, true, false, "", " — its members resume"},
		{"initiative unpause", Bead{ID: "a", Container: true, Kind: contract.KindInitiative, Labels: manual}, "", PauseUnpause, true, false, "", " — its member chains resume"},
		{"inherited unpause", Bead{ID: "a", Labels: manual}, "anc", PauseUnpause, true, false, "", " — still paused via anc"},
		{"already paused", Bead{ID: "a", Labels: manual}, "", PausePause, false, true, "", ""},
		{"already unpaused", Bead{ID: "a", Labels: foreign}, "", PauseUnpause, true, true, "", ""},
		{"closed", Bead{ID: "a", Status: "closed"}, "", PauseToggle, false, false, "a: closed beads are never dispatched", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := DecidePause(c.b, c.anc, c.dir)
			if d.Refused != c.refuse || d.Noop != c.noop || d.Suffix != c.suffix || (c.refuse == "" && !c.noop && d.Unpause != c.unpause) {
				t.Errorf("DecidePause = %+v", d)
			}
		})
	}
}
