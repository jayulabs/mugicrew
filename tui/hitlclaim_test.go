package tui

import (
	"testing"

	"jayulabs.org/mugicrew/bd"
)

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
