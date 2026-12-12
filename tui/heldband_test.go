package tui

import (
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/session"
)

// Spec mc-gufqi.13 FR 1-7: a Build held behind mainline joins Actionable's paused band once.
func TestExecPausedBandHeldBehindMainline(t *testing.T) {
	for _, c := range []struct {
		name string
		mut  []func(*bd.Bead)
		sess session.Info
		tip  string
		in   bool
		want bool
	}{
		{"held", nil, session.Info{}, "abc", false, true},
		{"labelled", []func(*bd.Bead){labeled("paused:behind-mainline")}, session.Info{}, "abc", false, true},
		{"contained", nil, session.Info{}, "abc", true, false},
		{"unknown tip", nil, session.Info{}, "", false, false},
		{"blocked", []func(*bd.Bead){blockedBy("other")}, session.Info{}, "abc", false, false},
		{"live", nil, session.Info{State: session.Alive}, "abc", false, false},
		{"exited", nil, session.Info{State: session.Exited}, "abc", false, false},
	} {
		beads := []bd.Bead{
			dbead("cp", contract.KindCheckpoint, "open", "", 1, isContainer),
			dbead("ocp", contract.KindCheckpoint, "closed", "", 1, isContainer),
			dbead("dep", contract.KindBuild, "closed", "ocp", 1),
			dbead("other", contract.KindBuild, "open", "cp", 1),
			dbead("b", contract.KindBuild, "open", "cp", 1, append([]func(*bd.Bead){func(b *bd.Bead) { b.BlockedBy = []string{"dep"} }}, c.mut...)...),
		}
		g := graphData{beads: beads, cpTips: map[string]string{"cp": c.tip}, blockLanded: map[string]string{"ocp": "land1"},
			contains: map[string]bool{"land1@abc": c.in}, sessions: map[string]session.Info{"b": c.sess}}
		_, _, _, paused := g.actionBands()
		n := 0
		for _, r := range paused {
			if r.b.ID == "b" {
				n++
				if r.rel != "member" || r.cp == nil || r.cp.ID != "cp" {
					t.Errorf("%s: row %+v", c.name, r)
				}
			}
		}
		if (n == 1) != c.want || n > 1 {
			t.Errorf("%s: listed %d times, want in=%v", c.name, n, c.want)
		}
	}
}

// A blocker whose container landed inside the Build's own Checkpoint never holds.
func TestExecPausedBandOwnCheckpointBlockerNeverHolds(t *testing.T) {
	beads := []bd.Bead{
		dbead("cp", contract.KindCheckpoint, "open", "", 1, isContainer),
		dbead("dep", contract.KindBuild, "closed", "cp", 1),
		dbead("b", contract.KindBuild, "open", "cp", 1, func(b *bd.Bead) { b.BlockedBy = []string{"dep"} }),
	}
	g := graphData{beads: beads, cpTips: map[string]string{"cp": "abc"}, blockLanded: map[string]string{"cp": "land1"}, contains: map[string]bool{"land1@abc": false}}
	_, _, _, paused := g.actionBands()
	if slices.ContainsFunc(paused, func(r eRow) bool { return r.b.ID == "b" }) {
		t.Errorf("own-checkpoint blocker held: %v", paused)
	}
}

// The Actionable row's hint is the Checkpoints-section row's, and r is offered.
func TestHeldRowHintAndRebase(t *testing.T) {
	beads := []bd.Bead{
		dbead("cp", contract.KindCheckpoint, "open", "", 1, isContainer),
		dbead("ocp", contract.KindCheckpoint, "closed", "", 1, isContainer),
		dbead("dep", contract.KindBuild, "closed", "ocp", 1),
		dbead("b", contract.KindBuild, "open", "cp", 1, func(b *bd.Bead) { b.BlockedBy = []string{"dep"} }),
	}
	g := graphData{beads: beads, frontier: fixtureReady(beads), cpTips: map[string]string{"cp": "abc"}, blockLanded: map[string]string{"ocp": "land1"}, contains: map[string]bool{"land1@abc": false}}
	_, _, _, paused := g.actionBands()
	if len(paused) != 1 || paused[0].b.ID != "b" {
		t.Fatalf("paused = %v", paused)
	}
	if h := causeHint(*paused[0].b, g.eligibility(paused[0].b)); !strings.Contains(h, "behind mainline") || !strings.Contains(h, "r requests a rebase") {
		t.Errorf("hint %q", h)
	}
	if g.rebaseTarget(paused[0].b) != "cp" {
		t.Errorf("r not offered")
	}
}
