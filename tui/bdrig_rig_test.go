package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
)

func TestSendMirrorsTheModelsBeadsIntoTheTestsGraph(t *testing.T) {
	send(t, New(nil, nil), loadedMsg{beads: []bd.Bead{{ID: "mc-a", Status: "open", Title: "a"}}})
	if b, err := bd.Show("mc-a"); err != nil || b.Title != "a" {
		t.Errorf("Show = %+v, %v; want the mirrored bead", b, err)
	}
}

func TestAWrittenBeadSurvivesASecondSendWithTheSameBeadsAndNotNewOnes(t *testing.T) {
	m, _ := send(t, New(nil, nil), loadedMsg{beads: []bd.Bead{{ID: "mc-a", Status: "open"}}})
	graph(t).Seed(bd.Bead{ID: "mc-w", Status: "open"})
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if _, err := bd.Show("mc-w"); err != nil {
		t.Errorf("a bead written after a send was lost on a send of the same beads: %v", err)
	}
	m.beads = []bd.Bead{{ID: "mc-b", Status: "open"}}
	send(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if _, err := bd.Show("mc-w"); !bd.IsNotFound(err) {
		t.Errorf("Show(mc-w) = %v, want it replaced by the new beads", err)
	}
	if _, err := bd.Show("mc-b"); err != nil {
		t.Errorf("Show(mc-b) = %v, want mirrored", err)
	}
}

func TestASubtestGetsItsOwnGraphAndTheOuterOneComesBack(t *testing.T) {
	outer := graph(t)
	outer.Seed(bd.Bead{ID: "mc-out", Status: "open"})
	t.Run("inner", func(t *testing.T) {
		if graph(t) == outer {
			t.Fatal("subtest shares the outer graph")
		}
		if _, err := bd.Show("mc-out"); !bd.IsNotFound(err) {
			t.Errorf("subtest read the outer graph: %v", err)
		}
	})
	if graph(t) != outer {
		t.Error("outer graph not handed back")
	}
	if _, err := bd.Show("mc-out"); err != nil {
		t.Errorf("outer graph not installed after the subtest: %v", err)
	}
}

func TestAWriteByATestWithNoGraphFailsWithTheFloorsError(t *testing.T) {
	err := bd.AddComment("mc-a", "x")
	if err == nil || !strings.Contains(err.Error(), bdtest.FloorName) {
		t.Errorf("AddComment = %v, want the floor's error", err)
	}
}
