package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/session"
)

const (
	exitedWord = "exited — enter resumes"
	goneWord   = "session gone — x recovers"
)

// deadRowCase builds a model on one tab with an exited and a gone bead, both in Actionable,
// and moves the cursor to the Actionable row of the bead id.
type deadRowCase struct {
	name string
	// build returns the model on its tab, the calls log and a mover to the act row of id.
	build func(t *testing.T) (m Model, calls *[]string, to func(Model, string) Model)
}

func deadRowCases() []deadRowCase {
	exitedSess := map[string]session.Info{"exit": {State: session.Exited}}
	return []deadRowCase{
		{"Defog", func(t *testing.T) (Model, *[]string, func(Model, string) Model) {
			calls := stubActions(t)
			beads := []bd.Bead{
				dbead("c", contract.KindChart, "open", "", 1),
				dbead("gone", contract.KindGrilling, "in_progress", "c", 1),
				dbead("exit", contract.KindGrilling, "in_progress", "c", 1),
			}
			m := sized(t, 160, 50)
			m, _ = send(t, m, loadedMsg{beads: beads, live: map[string]bool{}, sessions: exitedSess})
			m = press(t, treesOpen(m), runeKey("2"))
			return m, calls, func(m Model, id string) Model { return defogAt(t, m, "act:"+id) }
		}},
		{"Execute", func(t *testing.T) (Model, *[]string, func(Model, string) Model) {
			beads := []bd.Bead{
				dbead("cp", contract.KindCheckpoint, "open", "", 1),
				dbead("gone", contract.KindApproval, "in_progress", "cp", 1),
				dbead("exit", contract.KindApproval, "in_progress", "cp", 1),
			}
			m, calls := execModelFresh(t, beads)
			m, _ = send(t, m, loadedMsg{beads: beads, live: map[string]bool{}, sessions: exitedSess})
			m = press(t, treesOpen(m), runeKey("3"))
			return m, calls, func(m Model, id string) Model { return execAt(t, m, "act:"+id) }
		}},
		{"Ideate Signal", func(t *testing.T) (Model, *[]string, func(Model, string) Model) {
			beads := []bd.Bead{sig("gone", "in_progress", 1, ""), sig("exit", "in_progress", 1, "")}
			m, calls := drainedModel(t, beads, exitedSess)
			return m, calls, func(m Model, id string) Model { return ideaAt(t, m, "act:"+id) }
		}},
		{"Ideate Initiative", func(t *testing.T) (Model, *[]string, func(Model, string) Model) {
			mem := func(p string) bd.Bead {
				return bd.Bead{ID: "m" + p, Kind: "build", Status: "open", Parent: p, Created: epoch}
			}
			beads := []bd.Bead{
				ini("gone", "in_progress", "Gone", 1), mem("gone"),
				ini("exit", "in_progress", "Exit", 1), mem("exit"),
			}
			m, calls := drainedModel(t, beads, exitedSess)
			return m, calls, func(m Model, id string) Model { return ideaAt(t, m, "act:"+id) }
		}},
	}
}

// An exited Actionable row reads the red ✕ and "exited — enter resumes"; a gone one "session
// gone — x recovers"; the tree row of the same bead keeps its look; the hints offer only
// the keys that act on the row (ADR 0439 §4).
func TestDeadRowsNameTheirKeyAndHint(t *testing.T) {
	t.Cleanup(bd.PinActor("me"))
	for _, c := range deadRowCases() {
		t.Run(c.name, func(t *testing.T) {
			m, _, to := c.build(t)
			v := ansi.Strip(m.View())
			if n := strings.Count(v, exitedWord); n != 1 {
				t.Errorf("%q appears %d times, want 1 (tree rows are not restyled):\n%s", exitedWord, n, v)
			}
			if n := strings.Count(v, goneWord); n != 1 {
				t.Errorf("%q appears %d times, want 1:\n%s", goneWord, n, v)
			}
			for _, l := range lines(v) {
				if strings.Contains(l, exitedWord) || strings.Contains(l, goneWord) {
					if !strings.Contains(l, "✕") {
						t.Errorf("dead row lacks ✕: %q", l)
					}
				}
			}
			ex := hintsOf(to(m, "exit"))
			if !strings.Contains(ex, "enter resume") || !strings.Contains(ex, "x ") || strings.Contains(ex, "recover") ||
				strings.Contains(ex, "launch") || strings.Contains(ex, "attach") {
				t.Errorf("exited hints = %q", ex)
			}
			gn := hintsOf(to(m, "gone"))
			if !strings.Contains(gn, "x recover") || strings.Contains(gn, "enter") || strings.Contains(gn, "resume") ||
				strings.Contains(gn, "launch") || strings.Contains(gn, "attach") {
				t.Errorf("gone hints = %q", gn)
			}
		})
	}
}

// enter on an exited Actionable row resumes it, x opens the drop dialog; x on a gone row
// opens recover, and enter on it sets the stranded-claim refusal and launches nothing.
func TestDeadRowsKeys(t *testing.T) {
	t.Cleanup(bd.PinActor("me"))
	for _, c := range deadRowCases() {
		t.Run(c.name, func(t *testing.T) {
			m, calls, to := c.build(t)
			seam(t, &resumeSession, func(b bd.Bead, s session.Info, h contract.Harness) error {
				*calls = append(*calls, "resume "+b.ID)
				return nil
			})
			m.ctx = harnessCtx{}
			o, cmd := send(t, to(m, "exit"), enterKey())
			if cmd == nil {
				t.Fatal("exited: enter made no resume command")
			}
			settle(t, o, cmd)
			if !has(*calls, "resume exit") {
				t.Errorf("exited enter: calls %v", *calls)
			}
			*calls = nil
			o, _ = send(t, to(m, "exit"), runeKey("x"))
			if len(o.modals) != 1 || !strings.Contains(strings.ToLower(o.modals[0].title), "drop") {
				t.Errorf("exited x: modals %+v", o.modals)
			}
			o, cmd = send(t, to(m, "gone"), enterKey())
			if want := "gone's claim has no session here — x recovers it if it's stranded"; statusOf(o) != want || len(*calls) != 0 || len(o.modals) != 0 {
				t.Errorf("gone enter: status %q calls %v modals %d", statusOf(o), *calls, len(o.modals))
			}
			o, cmd = send(t, to(m, "gone"), runeKey("x"))
			o = settle(t, o, cmd)
			if !has(*calls, "assessRecover gone") {
				t.Errorf("gone x: calls %v modals %+v", *calls, o.modals)
			}
		})
	}
}

// The drawer opened from a dead Actionable row reads the state the row shows.
func TestDeadRowsDetailState(t *testing.T) {
	t.Cleanup(bd.PinActor("me"))
	for _, c := range deadRowCases() {
		t.Run(c.name, func(t *testing.T) {
			m, _, to := c.build(t)
			for id, want := range map[string]string{"exit": "exited", "gone": "session gone"} {
				o := press(t, to(m, id), runeKey("d"))
				d := ansi.Strip(o.View())
				ok := false
				for _, l := range lines(d) {
					if strings.Contains(l, "state") && strings.Contains(l, want) {
						ok = true
					}
				}
				if !ok {
					t.Errorf("%s: detail lacks state %q:\n%s", id, want, d)
				}
			}
		})
	}
}
