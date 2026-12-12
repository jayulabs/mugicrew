package tui

import (
	"slices"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/session"
)

// A closed bead outside the default set, read by id, keeps its done row while its session is
// alive and gives none once the session has exited; only the missing ids are read.
func TestWithSessionBeadsClosedOutsideDefaultSet(t *testing.T) {
	closed := bd.Bead{ID: "cl", Status: "closed"}
	ev := bd.Bead{ID: "ev", Status: "closed", Event: true}
	open := bd.Bead{ID: "op", Status: "open"}
	store := map[string]bd.Bead{"cl": closed, "ev": ev}
	var asked []string
	read := func(ids []string) ([]bd.Bead, error) {
		asked = ids
		var out []bd.Bead
		for _, id := range ids {
			if b, ok := store[id]; ok {
				out = append(out, b)
			}
		}
		return out, nil
	}
	alive := map[string]session.Info{
		"op": {State: session.Alive, Session: "op"},
		"cl": {State: session.Alive, Session: "cl"},
		"ev": {State: session.Alive, Session: "ev"},
	}
	beads, err := withSessionBeads([]bd.Bead{open}, alive, read)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(asked, []string{"cl", "ev"}) {
		t.Errorf("read ids %v", asked)
	}
	rows := hitlSessionRows(beads, alive, nil)
	if got := rowIDs(rows); !slices.Contains(got, "cl") || slices.Contains(got, "ev") {
		t.Errorf("alive rows %v", got)
	}
	for _, r := range rows {
		if r.b.ID == "cl" && r.state != doneLook.word {
			t.Errorf("cl state %q", r.state)
		}
	}
	exited := map[string]session.Info{"cl": {State: session.Exited, Session: "cl"}}
	beads, _ = withSessionBeads(nil, exited, read)
	if got := rowIDs(hitlSessionRows(beads, exited, nil)); len(got) != 0 {
		t.Errorf("exited rows %v", got)
	}
}
