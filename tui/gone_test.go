package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/session"
)

func claimedBy(a string) func(*bd.Bead) { return func(b *bd.Bead) { b.Assignee = a } }

// gone is one rule: an in_progress HITL leaf or Initiative with no session, not launching
// or held, claimed here or by nobody, and not a restsClaimed kind (ADR 0439 §1).
func TestGoneRuleThroughLeafState(t *testing.T) {
	t.Cleanup(bd.PinActor("me"))
	ip := func(k contract.Kind, mut ...func(*bd.Bead)) bd.Bead {
		return dbead("l", k, "in_progress", "c", 1, mut...)
	}
	blk := dbead("o", contract.KindResearch, "open", "c", 1)
	cases := []struct {
		name   string
		beads  []bd.Bead
		sess   session.Info
		launch bool
		held   bool
		want   lstate
	}{
		{"unclaimed", []bd.Bead{ip(contract.KindGrilling)}, session.Info{}, false, false, sGone},
		{"claimed here", []bd.Bead{ip(contract.KindGrilling, claimedBy("me"))}, session.Info{}, false, false, sGone},
		{"initiative head", []bd.Bead{dbead("l", contract.KindInitiative, "in_progress", "", 1)}, session.Info{}, false, false, sGone},
		{"exited stays exited", []bd.Bead{ip(contract.KindGrilling)}, session.Info{State: session.Exited}, false, false, sExited},
		{"claimed elsewhere", []bd.Bead{ip(contract.KindGrilling, claimedBy("them"))}, session.Info{}, false, false, sReady},
		{"surgery at rest", []bd.Bead{ip(contract.KindSurgery)}, session.Info{}, false, false, sReady},
		{"errand at rest", []bd.Bead{ip(contract.KindErrand)}, session.Info{}, false, false, sReady},
		{"launching", []bd.Bead{ip(contract.KindGrilling)}, session.Info{}, true, false, sLaunching},
		{"held after launch", []bd.Bead{ip(contract.KindGrilling)}, session.Info{}, false, true, sLaunching},
		{"open is not gone", []bd.Bead{dbead("l", contract.KindGrilling, "open", "c", 1)}, session.Info{}, false, false, sReady},
		{"dead beats blocked", []bd.Bead{ip(contract.KindGrilling, blockedBy("o")), blk}, session.Info{}, false, false, sGone},
		{"dead beats own pause", []bd.Bead{ip(contract.KindGrilling, labeled("paused:manual"))}, session.Info{}, false, false, sGone},
		{"dead beats inherited pause", []bd.Bead{dbead("c", contract.KindChart, "open", "", 1, labeled("paused:manual")), ip(contract.KindGrilling)}, session.Info{}, false, false, sGone},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := graphData{beads: c.beads, sessions: map[string]session.Info{"l": c.sess}, launching: map[string]bool{"l": c.launch}, launched: map[string]time.Time{}}
			if c.held {
				g.launched["l"] = epoch
			}
			if got := g.leafState(g.beadByID("l")); got != c.want {
				t.Errorf("state = %d, want %d", got, c.want)
			}
		})
	}
}

// A gone leaf reads "session gone" in the drawer and is not in Defog's frontier band.
func TestGoneLeafDrawerAndFrontier(t *testing.T) {
	t.Cleanup(bd.PinActor("me"))
	beads := []bd.Bead{
		dbead("c", contract.KindChart, "open", "", 1),
		dbead("gone", contract.KindGrilling, "in_progress", "c", 1),
		dbead("exit", contract.KindGrilling, "in_progress", "c", 1),
		dbead("ready", contract.KindGrilling, "open", "c", 1),
	}
	m := sized(t, 100, 30)
	m, _ = send(t, m, loadedMsg{beads: beads, live: map[string]bool{}, sessions: map[string]session.Info{"exit": {State: session.Exited}}})
	m = treesOpen(m)
	m = press(t, m, runeKey("2"))
	for id, want := range map[string]string{"gone": "session gone", "exit": "exited"} {
		d := ansi.Strip(defogAt(t, m, id).tabAt(tabDefog).(defogTab).detailText())
		if !strings.Contains(d, want) {
			t.Errorf("%s drawer lacks %q:\n%s", id, want, d)
		}
	}
	var ids []string
	for _, r := range m.tabAt(tabDefog).(defogTab).rows() {
		if r.kind == dAct {
			ids = append(ids, r.b.ID)
		}
	}
	if got := strings.Join(ids, ","); got != "gone,exit,ready" {
		t.Errorf("Actionable = %s, want gone,exit,ready", got)
	}
}
