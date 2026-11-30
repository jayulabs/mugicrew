package tui

import (
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/session"
)

// A Signal whose triage session is gone is listed in Ideate's tree, counted as in triage.
func TestIdeaListsGoneTriageSignal(t *testing.T) {
	t.Cleanup(bd.PinActor("me"))
	open := map[string]bool{backlogKey: true, "i:": true, "i:p": true}
	list := func(bs []bd.Bead, sess map[string]session.Info) string {
		return strings.Join(shape(ideaListHeld(graphData{beads: bs, sessions: sess}, sess, nil, open)), ",")
	}
	gone := func(id, parent string, prio int, mut ...func(*bd.Bead)) bd.Bead {
		b := sig(id, "in_progress", prio, parent)
		for _, f := range mut {
			f(&b)
		}
		return b
	}
	if g := list([]bd.Bead{ini("p", "open", "Park", 1), gone("s", "p", 1)}, nil); g != "+,# Park,s" {
		t.Errorf("under Initiative: %s", g)
	}
	if g := list([]bd.Bead{gone("s", "", 1)}, nil); g != "+,# "+noInitiative+",s" {
		t.Errorf("no Initiative: %s", g)
	}
	// a P3 Initiative with a gone-triage member keeps its group out of the Backlog
	if g := list([]bd.Bead{ini("p", "open", "Park", 3), gone("s", "p", 3)}, nil); g != "+,# Park,s" {
		t.Errorf("P3 group: %s", g)
	}
	// a P3 gone-triage Signal with no Initiative is not Backlog
	if g := list([]bd.Bead{gone("s", "", 4)}, nil); strings.Contains(g, "backlog") {
		t.Errorf("P4 Signal in Backlog: %s", g)
	}
	if g := list([]bd.Bead{gone("s", "", 1, claimedBy("them"))}, nil); g != "+" {
		t.Errorf("claimed elsewhere listed: %s", g)
	}
	// only a dead cut session: the group stays in the Backlog
	ex := ini("p", "in_progress", "Park", 3)
	if g := list([]bd.Bead{ex, sig("m", "open", 3, "p")}, map[string]session.Info{"p": {State: session.Exited}}); !strings.Contains(g, "backlog") {
		t.Errorf("exited cut: %s", g)
	}
	if g := list([]bd.Bead{ex, sig("m", "open", 3, "p")}, nil); !strings.Contains(g, "backlog") {
		t.Errorf("gone cut: %s", g)
	}
}
