package tui

import (
	"errors"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/graphsync"
	"jayulabs.org/mugicrew/hitlclaim"
)

func TestClaimRefusalLines(t *testing.T) {
	b := bd.Bead{ID: "b1"}
	cases := []struct {
		name   string
		out    graphsync.ClaimOutcome
		err    error
		hold   string
		want   string
		reload bool
	}{
		{"hold", graphsync.ClaimWon, nil, eventlog.SyncHoldConflictLine, eventlog.SyncHoldConflictLine, false},
		{"held lock", graphsync.ClaimHeld, nil, "", "held sync.lock for 60 s; try again", false},
		{"unreachable", graphsync.ClaimFailed, errors.New("dial refused"), "", "dial refused", false},
		{"lost", graphsync.ClaimLost, errors.New("cas"), "", "not launched", true},
	}
	for _, c := range cases {
		restore := hitlclaim.Pin(func(string) (graphsync.ClaimOutcome, error) { return c.out, c.err }, c.hold)
		msg := claimRefusal(b)
		restore()
		if msg == nil || !msg.refused || msg.reload != c.reload || !strings.Contains(msg.err.Error(), c.want) {
			t.Fatalf("%s: %+v", c.name, msg)
		}
	}
	restore := hitlclaim.Pin(func(string) (graphsync.ClaimOutcome, error) { return graphsync.ClaimWon, nil }, "")
	defer restore()
	if msg := claimRefusal(b); msg != nil {
		t.Fatalf("won claim refused: %+v", msg)
	}
}

func TestSlowClaimShowsLaunchInFlight(t *testing.T) {
	m := formModel(t)
	b := bd.Bead{ID: "b1", Title: "t"}
	gate := make(chan struct{})
	next, cmd := m.startLaunch(b, true, func() launchDoneMsg {
		<-gate
		return launchDoneMsg{b: b}
	})
	if !next.(Model).launching[b.ID] {
		t.Fatal("no in-flight mark while the claim runs")
	}
	if next.(Model).status == "" || cmd == nil {
		t.Fatal("no launching status or launch cmd")
	}
	close(gate)
}
