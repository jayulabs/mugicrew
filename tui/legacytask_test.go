package tui

import (
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
)

func failingResearch() bd.Bead {
	return bd.Bead{ID: "fail", Kind: contract.KindResearch, Status: "open", Title: "Failing research", Labels: []string{"paused:failing"}, Created: epoch}
}

// legacyTask seeds the test's graph with a bead still labelled kind:task, the one the
// dispatch guard refuses on. Seed it after the Model's last load: a send of new beads
// replaces the graph.
func legacyTask(t *testing.T) {
	t.Helper()
	graph(t).Seed(bd.Bead{ID: "old-task", Status: "closed", Title: "Old task", Labels: []string{"kind:task"}})
}

// While a kind:task bead remains, enter on a HITL row shows the refusal and claims,
// starts and switches nothing; with none it launches (ADR 0355).
func TestLegacyTaskRefusesHITLLaunch(t *testing.T) {
	m, calls := actModel(t)
	legacyTask(t)
	m, cmd := at(t, m, "sig", enterKey())
	m = settle(t, m, cmd)
	if s := statusOf(m); !strings.Contains(s, "mugicrew doctor fix") {
		t.Errorf("status = %q; want the refusal naming mugicrew doctor fix", s)
	}
	if claimedByMe(t, "sig") || has(*calls, "startSession") || has(*calls, "switchSession") {
		t.Errorf("calls=%v; want a refusal that acted on nothing", *calls)
	}

	m, calls = actModel(t) // a send of new beads replaces the graph: no kind:task bead

	m, cmd = at(t, m, "sig", enterKey())
	settle(t, m, cmd)
	if !has(*calls, "startSession sig") {
		t.Errorf("calls = %v; want the launch to proceed with no kind:task bead", *calls)
	}
}

// The loop menu's start shows the same refusal and runs no loop verb; with none it starts.
func TestLegacyTaskRefusesLoopStart(t *testing.T) {
	calls := fakeLoopVerb(t)
	m := sized(t, 100, 30)
	legacyTask(t)
	m.loop = loopOff
	m, _ = send(t, m, runeKey("o"))
	m, cmd := send(t, m, runeKey("s"))
	m = settle(t, m, cmd)
	if s := statusOf(m); !strings.Contains(s, "mugicrew doctor fix") {
		t.Errorf("status = %q; want the refusal naming mugicrew doctor fix", s)
	}
	if len(*calls) != 0 || m.loopStarting {
		t.Errorf("verbs = %v starting=%v; want nothing started", *calls, m.loopStarting)
	}

	calls = fakeLoopVerb(t)
	m = sized(t, 100, 30)
	graph(t).Replace() // no kind:task bead
	m.loop = loopOff
	m, _ = send(t, m, runeKey("o"))
	m, cmd = send(t, m, runeKey("s"))
	settle(t, m, cmd)
	if len(*calls) != 1 {
		t.Errorf("verbs = %v; want one start", *calls)
	}
}

// Dispatching an AFK row refuses before claiming or forking the run host.
func TestLegacyTaskRefusesRunNow(t *testing.T) {
	beads := append(actionBeads(), failingResearch())
	m, _ := actModel(t)
	m, _ = send(t, m, loadedMsg{beads: beads, live: map[string]bool{"live": true}, sessions: actionSessions()})
	legacyTask(t)
	m, cmd := at(t, m, "fail", enterKey())
	m = settle(t, m, cmd)
	if s := statusOf(m); !strings.Contains(s, "mugicrew doctor fix") {
		t.Errorf("status = %q; want the refusal naming mugicrew doctor fix", s)
	}
}
