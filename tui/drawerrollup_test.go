package tui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"jayulabs.org/mugicrew/eventlog"
)

// rollupModel is a Graph-tab Model selecting a bead, the lineage read off the graph and the
// event log read stubbed and counted.
func rollupModel(t *testing.T, reads *int) Model {
	t.Helper()
	origE := rollupEvents
	t.Cleanup(func() { rollupEvents = origE })
	rollupEvents = func() ([]eventlog.Event, error) { *reads++; return nil, nil }
	return selectBead(t, graphModel(t, 120, 44), "long")
}

// runCmds runs a Cmd and folds its message (a batch included), as the loop would.
func runCmds(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			m = runCmds(t, m, c)
		}
	case rollupMsg:
		m, _ = send(t, m, msg)
	}
	return m
}

func TestSyncRollupOneCmdPerUncachedBeadAndLineageReused(t *testing.T) {
	var reads int
	m := rollupModel(t, &reads)
	m, cmd := send(t, m, runeKey("d"))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "subtree     loading…") {
		t.Fatalf("not loading until the result lands:\n%s", v)
	}
	if reads != 0 {
		t.Fatal("opening the drawer ran the reads on the event loop")
	}
	if _, c := m.syncRollup(); c != nil {
		t.Fatal("a second fetch started while one is in flight")
	}
	m = runCmds(t, m, cmd)
	if reads != 1 {
		t.Fatalf("reads=%d, want 1", reads)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "subtree     no sessions") || !strings.Contains(v, "spine       no sessions") {
		t.Fatalf("result not rendered:\n%s", v)
	}
	if _, c := m.syncRollup(); c != nil {
		t.Fatal("a cached bead refetched")
	}
	// the next bead, same snapshot: a new fetch over the lineage the first read left, so a graph that
	// can no longer give one still answers
	graph(t).FailOn("Skeleton", "*", errors.New("bd down"))
	m, cmd = send(t, m, runeKey("j"))
	m = runCmds(t, m, cmd)
	if reads != 2 {
		t.Fatalf("second bead: reads=%d, want 2", reads)
	}
	if v := ansi.Strip(m.View()); strings.Contains(v, "couldn't load") {
		t.Fatalf("second bead re-read the lineage:\n%s", v)
	}
	// a fast-tier load keeps the cache
	m, cmd = send(t, m, loadedMsg{beads: m.beads, live: map[string]bool{}})
	m = runCmds(t, m, cmd)
	if reads != 2 {
		t.Fatalf("fast-tier load refetched: reads=%d", reads)
	}
	// a slow-tier snapshot drops the lineage cache: the read runs again, and finds the graph down
	m, cmd = send(t, m, loadedMsg{beads: m.beads, live: map[string]bool{}, slowTier: true})
	m = runCmds(t, m, cmd)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "couldn't load: bd: read lineage: bd down") {
		t.Fatalf("lineage not re-read after a snapshot:\n%s", v)
	}
}

func TestF5RetriesRollupError(t *testing.T) {
	var reads int
	m := rollupModel(t, &reads)
	graph(t).FailOn("Skeleton", "*", errors.New("bd down\nhint: retry"))
	m, cmd := send(t, m, runeKey("d"))
	m = runCmds(t, m, cmd)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "couldn't load: bd: read lineage: bd down hint: retry") {
		t.Fatalf("error line missing:\n%s", v)
	}
	graph(t).Heal("Skeleton", "*")
	m, cmd = send(t, m, tickMsg{})
	m = runCmds(t, m, cmd)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "couldn't load") {
		t.Fatalf("error entry refetched without f5:\n%s", v)
	}
	m, cmd = send(t, m, tea.KeyMsg{Type: tea.KeyF5})
	m = runCmds(t, m, cmd)
	if v := ansi.Strip(m.View()); strings.Contains(v, "couldn't load") || !strings.Contains(v, "subtree     no sessions") {
		t.Errorf("f5 did not retry:\n%s", v)
	}
}
