package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/loop"
)

func branchBeads(stamp string) []bd.Bead {
	cont := bd.Bead{ID: "cx", Kind: contract.KindChart, Container: true, Status: "open", Title: "A chart", Created: epoch}
	if stamp != "" {
		cont.Labels = []string{"device:" + stamp}
	}
	return []bd.Bead{cont, {ID: "sv", Kind: contract.KindSurvey, Status: "open", Title: "Survey it", Parent: "cx", Created: epoch}}
}

// On a synced graph a HITL bead whose container another Device stamped refuses on every
// surface with the one line; nothing is claimed.
func TestBranchOnDeviceSurfaces(t *testing.T) {
	want := "branch on Device other"
	for _, c := range []struct {
		name  string
		sync  bool
		stamp string
		deny  bool
	}{{"other", true, "other", true}, {"mine", true, "here", false}, {"unstamped", true, "", false}, {"no remote", false, "other", false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Cleanup(bd.PinSyncRemote(c.sync)) // the press-time read
			m, calls := actModel(t)
			t.Cleanup(bd.PinActor("me@here")) // after actModel: its stub pins its own actor
			bs := append(actionBeads(), branchBeads(c.stamp)...)
			graph(t).Seed(branchBeads(c.stamp)...)
			m, _ = send(t, m, loadedMsg{beads: bs, live: map[string]bool{"live": true}, sessions: actionSessions(), syncRemote: c.sync, device: "here"})
			g := m.gateData()
			sv := g.beadByID("sv")
			if why := g.launchWhy(sv); (why == want) != c.deny || (!c.deny && why != "") {
				t.Errorf("launchWhy = %q", why)
			}
			if prev := ansi.Strip(selectBead(t, m, "sv").tabAt(m.tab).(graphTab).detailText()); strings.Contains(prev, want) != c.deny {
				t.Errorf("preview:\n%s", prev)
			}
			if !c.deny {
				return
			}
			// press time: refused before hitlClaim, whatever the snapshot said
			_, cmd := m.launchNow(*sv, true)
			var done launchDoneMsg
			var walk func(tea.Cmd)
			walk = func(c tea.Cmd) {
				if c == nil {
					return
				}
				switch msg := c().(type) {
				case tea.BatchMsg:
					for _, sub := range msg {
						walk(sub)
					}
				case launchDoneMsg:
					done = msg
				}
			}
			walk(cmd)
			if done.err == nil || done.err.Error() != want || !done.refused {
				t.Errorf("launchNow = %+v", done)
			}
			if has(*calls, "startSession") || graph(t).Bead("sv").Assignee != "" {
				t.Errorf("claimed or started: %v", *calls)
			}
		})
	}
}

func TestBranchOnDeviceVerdictHint(t *testing.T) {
	if h := causeHint(bd.Bead{ID: "b"}, loop.Verdict{Cause: loop.CauseBranchOnDevice, Device: "other"}); h != "branch on Device other" {
		t.Errorf("hint = %q", h)
	}
}

// x on an in-progress HITL bead whose branch another Device holds says why, beside claimLine.
func TestXOnBranchOnDeviceSaysWhy(t *testing.T) {
	t.Cleanup(bd.PinSyncRemote(true))
	m, _ := actModel(t)
	t.Cleanup(bd.PinActor("me@here"))
	bs := branchBeads("other")
	bs[1].Status = "in_progress"
	m, _ = send(t, m, loadedMsg{beads: append(actionBeads(), bs...), sessions: actionSessions(), syncRemote: true, device: "here"})
	m, cmd := at(t, m, "sv", runeKey("x"))
	m = settle(t, m, cmd)
	if s := statusOf(m); s != "branch on Device other" {
		t.Errorf("status = %q", s)
	}
}
