package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/chopper"
	"jayulabs.org/mugicrew/contract"
)

func checkupModel(t *testing.T) (Model, *[]string) {
	t.Helper()
	calls := stubActions(t)
	m := sized(t, 160, 40)
	m.crew = map[string]contract.Crewmate{"chopper": fakeCrew{}}
	m, _ = send(t, m, loadedMsg{beads: []bd.Bead{
		{ID: "tk", Kind: contract.KindErrand, Status: "open", Title: "An errand", Created: epoch},
		{ID: "cl", Kind: contract.KindErrand, Status: "closed", Title: "Done errand", Created: epoch},
		{ID: "ck", Kind: contract.KindCheckup, Status: "open", Title: "Repair An errand", Created: epoch, Related: []string{"tk"}},
	}})
	m, _ = send(t, m, runeKey("4"))
	if sel(m) == unparentedSel {
		m, _ = send(t, m, tea.KeyMsg{Type: tea.KeySpace})
	}
	return m, calls
}

func TestCheckupHintOnEveryRowButCheckup(t *testing.T) {
	m, _ := checkupModel(t)
	for id, want := range map[string]bool{"tk": true, "ck": false} {
		if got := strings.Contains(hintsOf(selectBead(t, m, id)), "c checkup"); got != want {
			t.Errorf("%s: c checkup shown = %v, want %v", id, got, want)
		}
	}
	closed := bd.Bead{Kind: contract.KindErrand, Status: "closed"}
	if len(formBindings(nil, &closed)) == 0 || !canCheckup(&closed) {
		t.Error("c must be offered on a closed bead")
	}
}

func TestCheckupRefusalIsErrorLine(t *testing.T) {
	m, calls := checkupModel(t)
	seam(t, &checkupRefusal, func(bd.Bead) error { return errors.New("stranded by a dead effort: recover it (x)") })
	m, _ = at(t, m, "tk", runeKey("c"))
	m, cmd := send(t, m, enterKey())
	settle(t, m, cmd)
	m, _ = send(t, m, cmd())
	if got := statusOf(m); !strings.Contains(got, "recover it (x)") || pausedOn(t, "tk", "checkup") {
		t.Errorf("status %q calls %v", got, *calls)
	}
}

// checkupsOn is the open Checkups on target as the graph holds them.
func checkupsOn(t *testing.T, g *bdtest.Fake, target string) []bd.Bead {
	t.Helper()
	all, err := g.List(bd.Query{All: true})
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(all, func(b bd.Bead) bool {
		return b.Kind != contract.KindCheckup || !b.Open() || !slices.Contains(b.Related, target)
	})
}

func TestCheckupFilesFencesAndLaunches(t *testing.T) {
	m, calls := checkupModel(t)
	g := graph(t)
	seam(t, &checkupRefusal, func(bd.Bead) error { return nil })
	g.Mutate("ck", func(b *bd.Bead) { b.Status = "closed" }) // no open Checkup on tk
	m, _ = at(t, m, "tk", runeKey("c"))
	m = typeText(t, m, "no edge")
	m, cmd := send(t, m, enterKey())
	m, cmd = send(t, m, cmd())
	settle(t, m, cmd)
	made := checkupsOn(t, g, "tk")
	if len(made) != 1 {
		t.Fatalf("Checkups on tk %v, want one", made)
	}
	ck := made[0]
	if ck.Kind != contract.KindCheckup || !slices.Contains(ck.Related, "tk") || !strings.Contains(ck.Description, "no edge") {
		t.Errorf("Checkup = %+v", ck)
	}
	if !bd.PausedBy(g.Bead("tk"), bd.PausedCheckup) || !has(*calls, "startSession "+ck.ID) {
		t.Errorf("tk labels %v calls %v", g.Bead("tk").Labels, *calls)
	}
	// a second launch on the same target finds the open Checkup and files no second
	if msg := fileCheckup(g.Bead("tk"), ""); msg.err != nil || msg.ck.ID != ck.ID || len(checkupsOn(t, g, "tk")) != 1 {
		t.Errorf("second launch = %+v", msg)
	}
}

func TestCheckupAttachesToOpenOne(t *testing.T) {
	m, calls := checkupModel(t)
	g := graph(t)
	seam(t, &checkupRefusal, func(bd.Bead) error { return nil })
	m, _ = at(t, m, "tk", runeKey("c"))
	m, cmd := send(t, m, enterKey())
	m, cmd = send(t, m, cmd())
	settle(t, m, cmd)
	if !has(*calls, "startSession ck") || len(checkupsOn(t, g, "tk")) != 1 || !bd.PausedBy(g.Bead("tk"), bd.PausedCheckup) {
		t.Errorf("calls %v", *calls)
	}
}

func TestCheckupDropClosesAndLiftsFence(t *testing.T) {
	m, calls := checkupModel(t)
	g := graph(t)
	seam(t, &dropDrafts, func(b bd.Bead, _ bd.Serializer) error { *calls = append(*calls, "dropDrafts "+b.ID); return nil })
	g.Mutate("tk", func(b *bd.Bead) { b.Labels = append(b.Labels, "paused:"+bd.PausedCheckup) })
	m, _ = at(t, m, "ck", runeKey("x"))
	m, cmd := send(t, m, runeKey("y"))
	settle(t, m, cmd)
	if ck := g.Bead("ck"); ck.Status != "closed" || ck.CloseReason != chopper.ReasonDropped || bd.PausedBy(g.Bead("tk"), bd.PausedCheckup) {
		t.Errorf("ck %+v, tk labels %v", ck, g.Bead("tk").Labels)
	}
	if pausedOn(t, "tk", "checkup") {
		t.Error("the target's fence stayed on after the Checkup dropped")
	}
}

func TestCheckupDropKeepsFenceAnotherCheckupHolds(t *testing.T) {
	m, _ := checkupModel(t)
	g := graph(t)
	seam(t, &dropDrafts, func(b bd.Bead, _ bd.Serializer) error { return nil })
	g.Mutate("tk", func(b *bd.Bead) { b.Labels = append(b.Labels, "paused:"+bd.PausedCheckup) })
	g.Seed(bd.Bead{ID: "other", Kind: contract.KindCheckup, Status: "open", Title: "Repair An errand", Created: epoch, Related: []string{"tk"}})
	m, _ = at(t, m, "ck", runeKey("x"))
	m, cmd := send(t, m, runeKey("y"))
	settle(t, m, cmd)
	if g.Bead("ck").Status != "closed" || !bd.PausedBy(g.Bead("tk"), bd.PausedCheckup) {
		t.Errorf("ck %+v, tk labels %v", g.Bead("ck"), g.Bead("tk").Labels)
	}
}
