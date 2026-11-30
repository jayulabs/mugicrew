package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/key"

	"jayulabs.org/mugicrew/bd"
)

// p on a Defog, Execute or focus-view bead row runs Graph's pause toggle: the same
// writes, and the hints bar offers it just before x on open rows.
// pauseWritten reads a "pauseBead <id>" or "unpauseBead <id>" want off the graph: paused:manual
// on the bead, or off it.
func pauseWritten(t *testing.T, want string) bool {
	t.Helper()
	verb, id, _ := strings.Cut(want, " ")
	return pausedOn(t, id, "manual") == (verb == "pauseBead")
}

func TestQueueRowPauseKey(t *testing.T) {
	defog := func(t *testing.T) Model { m, _ := defogActModel(t); return m }
	exec := func(t *testing.T) Model { m, _ := execModel(t, execFixture()); return m }
	for _, c := range []struct {
		name string
		m    func(t *testing.T) Model
		at   func(t *testing.T, m Model) Model
		want string
	}{
		{"defog leaf", defog, func(t *testing.T, m Model) Model { return defogAt(t, m, "ready") }, "pauseBead ready"},
		{"defog paused leaf", defog, func(t *testing.T, m Model) Model { return defogAt(t, m, "paused") }, "unpauseBead paused"},
		{"defog afk", defog, func(t *testing.T, m Model) Model { return defogAt(t, m, "afk") }, "pauseBead afk"},
		{"defog chart", defog, func(t *testing.T, m Model) Model { return defogAt(t, m, "c") }, "pauseBead c"},
		{"exec afk", exec, func(t *testing.T, m Model) Model { return execAt(t, unfolded(t, m), "sg") }, "pauseBead sg"},
		{"exec hitl", exec, func(t *testing.T, m Model) Model { return execAt(t, unfolded(t, m), "pz") }, "unpauseBead pz"},
		{"exec checkpoint", exec, func(t *testing.T, m Model) Model { return execAt(t, m, "cs") }, "pauseBead cs"},
		{"focus defog", func(t *testing.T) Model {
			var m Model
			m, _ = defaultFocus(t)
			return ideaFocus(t, m)
		}, func(t *testing.T, m Model) Model { return focusAt(t, m, "t g") }, "pauseBead g"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := c.at(t, c.m(t))
			h := hintsOf(m)
			verb := strings.Fields(c.want)[0]
			label := map[string]string{"pauseBead": "p pause", "unpauseBead": "p unpause"}[verb]
			if i, j := strings.Index(h, label), strings.Index(h, "x "); i < 0 || (j >= 0 && i > j) {
				t.Errorf("hints = %q, want %q before x", h, label)
			}
			n, cmd := send(t, m, runeKey("p"))
			settle(t, n, cmd)
			if !pauseWritten(t, c.want) {
				t.Errorf("the graph does not show %q", c.want)
			}
		})
	}
}

// A closed bead row is refused with Graph's status, writes nothing and hints p under ? only.
func TestQueueRowPauseClosed(t *testing.T) {
	m, calls := defogActModel(t)
	m = defogAt(t, press(t, defogAt(t, m, "c/closed"), runeKey(" ")), "closed")
	if h := hintsOf(m); strings.Contains(h, "p pause") {
		t.Errorf("closed row hints p: %q", h)
	}
	if !slices.ContainsFunc(m.tabExtra(), func(b key.Binding) bool { return b.Keys()[0] == "p" }) {
		t.Errorf("? does not list p on a closed row")
	}
	n, cmd := send(t, m, runeKey("p"))
	if !strings.Contains(statusOf(n), "closed beads are never dispatched") {
		t.Errorf("status %q", statusOf(n))
	}
	settle(t, n, cmd)
	if len(*calls) != 0 {
		t.Errorf("wrote %v", *calls)
	}
}

// Rows without a bead leave p alone.
func TestQueueRowPauseNoBead(t *testing.T) {
	m, calls := defogActModel(t)
	at := defogAt(t, m, "c/closed")
	if n, cmd := send(t, at, runeKey("p")); cmd != nil || statusOf(n) != "nothing selected" {
		t.Errorf("c/closed: p did something")
	}
	if len(*calls) != 0 {
		t.Errorf("wrote %v", *calls)
	}
}

// p on an Actionable row pauses its tree twin's bead, with the hint; Ideate's combined
// Initiative row leaves p alone, as the Initiative header does.
func TestActionableRowPauseKey(t *testing.T) {
	for _, c := range []struct {
		name string
		m    func(t *testing.T) (Model, *[]string)
		at   func(t *testing.T, m Model) Model
		want string
	}{
		{"defog", defogActModel, func(t *testing.T, m Model) Model { return defogAt(t, m, "act:ready") }, "pauseBead ready"},
		{"exec", func(t *testing.T) (Model, *[]string) { return execModel(t, execFixture()) }, func(t *testing.T, m Model) Model { return execAt(t, m, "act:ap") }, "pauseBead ap"},
		{"ideate", func(t *testing.T) (Model, *[]string) {
			return drainedModel(t, []bd.Bead{sig("r", "open", 1, "")}, nil)
		}, func(t *testing.T, m Model) Model { return ideaAt(t, m, "act:r") }, "pauseBead r"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, _ := c.m(t)
			m = c.at(t, m)
			if h := hintsOf(m); !strings.Contains(h, "p pause") {
				t.Errorf("hints = %q, want p pause", h)
			}
			n, cmd := send(t, m, runeKey("p"))
			settle(t, n, cmd)
			if !pauseWritten(t, c.want) {
				t.Errorf("the graph does not show %q", c.want)
			}
		})
	}
	m, _ := drainedModel(t, drainedBeads(), nil)
	m = ideaAt(t, m, "act:d")
	if h := hintsOf(m); !strings.Contains(h, "p pause") {
		t.Errorf("combined Initiative row lacks p: %q", h)
	}
	n, cmd := send(t, m, runeKey("p"))
	settle(t, n, cmd)
	if !pauseWritten(t, "pauseBead d") {
		t.Errorf("paused:manual is not on d on the graph")
	}
}
