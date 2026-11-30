package tui

import (
	"slices"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/session"
)

func keysOf[R any](rs []R, k func(R) string) (out []string) {
	for _, r := range rs {
		out = append(out, k(r))
	}
	return
}

// Dead rows (exited and gone) sit after the alive waiting rows and before the frontier, mixed
// in bead order, on Defog and Execute alike; a blocked or own-paused dead bead is dead, not
// paused; amber counts the alive waiting slice only (ADR 0439 §2-3, §7).
func TestDeadBandOnDefogAndExecute(t *testing.T) {
	t.Cleanup(bd.PinActor("me"))
	sess := map[string]session.Info{
		"turn":  {State: session.Alive, Waiting: session.WaitTurn},
		"exit":  {State: session.Exited},
		"exit2": {State: session.Exited},
	}
	defog := []bd.Bead{
		dbead("c", contract.KindChart, "open", "", 1),
		dbead("ready", contract.KindGrilling, "open", "c", 1),
		dbead("gone", contract.KindGrilling, "in_progress", "c", 1, blockedBy("o")),
		dbead("o", contract.KindResearch, "open", "c", 1),
		dbead("exit", contract.KindGrilling, "in_progress", "c", 1),
		dbead("gp", contract.KindGrilling, "in_progress", "c", 1, labeled("paused:manual")),
		dbead("turn", contract.KindGrilling, "in_progress", "c", 1),
		dbead("orph", contract.KindSurvey, "in_progress", "", 1), // outside any listed Chart
	}
	exec := []bd.Bead{
		dbead("cp", contract.KindCheckpoint, "open", "", 1),
		dbead("ready", contract.KindSurgery, "open", "cp", 1),
		dbead("gone", contract.KindApproval, "in_progress", "cp", 1),
		dbead("exit", contract.KindApproval, "in_progress", "cp", 1),
		dbead("gp", contract.KindApproval, "in_progress", "cp", 1, labeled("paused:manual")),
		dbead("turn", contract.KindApproval, "in_progress", "cp", 1),
		dbead("orph", contract.KindApproval, "in_progress", "", 1),
	}
	// Defog: dead rows after the turn, before ready; "orph" is a Survey, home Defog.
	g := graphData{beads: defog, sessions: sess}
	got := keysOf(g.defogAct(), func(r dRow) string { return r.key })
	want := []string{"act:turn", "act:gone", "act:exit", "act:gp", "act:orph", "act:ready"}
	if !slices.Equal(got, want) {
		t.Errorf("Defog Actionable = %v, want %v", got, want)
	}
	if g.defogBadge() != 1 {
		t.Errorf("Defog amber = %d, want 1", g.defogBadge())
	}
	if n := (defogTab{g: g}).actN(); n != len(want) {
		t.Errorf("Defog actN = %d, want %d", n, len(want))
	}
	if _, _, _, p := g.defogBands(); len(p) != 0 {
		t.Errorf("Defog paused band = %v, want none", keysOf(p, func(r dRow) string { return r.key }))
	}
	// Execute: "orph" is an Approval with no listed parent, home Execute.
	g = graphData{beads: exec, sessions: sess}
	got = keysOf(g.actionable(), func(r eRow) string { return r.key })
	for _, k := range []string{"act:gone", "act:exit", "act:gp", "act:orph"} {
		if !slices.Contains(got, k) {
			t.Errorf("Execute Actionable %v lacks %s", got, k)
		}
	}
	if i, j := slices.Index(got, "act:turn"), slices.Index(got, "act:gone"); i != 0 || j < 1 {
		t.Errorf("Execute order = %v, want turn first and dead after", got)
	}
	if n := len(slices.Compact(slices.Clone(got))); n != len(got) {
		t.Errorf("a bead is listed twice: %v", got)
	}
	if g.execBadge() != 1 || (execTab{g: g}).actN() != len(got) {
		t.Errorf("Execute amber = %d, actN = %d, rows = %d", g.execBadge(), (execTab{g: g}).actN(), len(got))
	}
}

// With only dead rows the amber count is 0 while Actionable still counts them.
func TestDeadOnlyHasNoAmber(t *testing.T) {
	t.Cleanup(bd.PinActor("me"))
	g := graphData{
		beads:    []bd.Bead{dbead("c", contract.KindChart, "open", "", 1), dbead("gone", contract.KindGrilling, "in_progress", "c", 1)},
		sessions: map[string]session.Info{},
	}
	if g.defogBadge() != 0 || (defogTab{g: g}).actN() != 1 {
		t.Errorf("amber = %d, actN = %d, want 0, 1", g.defogBadge(), (defogTab{g: g}).actN())
	}
}
