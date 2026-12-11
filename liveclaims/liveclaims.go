// Package liveclaims reads which of this Device's in_progress claims read live here
// (ADR 0485 §1): the list its Liveness record carries. It is not package liveness,
// which is the local effort probe (ADR 0025).
package liveclaims

import (
	"fmt"
	"slices"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/launchlock"
	"jayulabs.org/mugicrew/loop"
	"jayulabs.org/mugicrew/registry"
	"jayulabs.org/mugicrew/session"
)

// Seams a test replaces.
var (
	inProgress  = func() ([]bd.Bead, error) { return bd.InProgress() }
	actor       = func() (string, bool) { return bd.Actor() }
	sessions    = session.Sessions
	launchHeld  = launchlock.Held
	sessionHeld = launchlock.SessionHeld // a running CLI triage (Spec D7)
	orphans     = loop.Orphans           // ADR 0391's reading, the one CountInflight, ps and Judge use
)

// Read is the sorted ids of the in_progress beads claimed by this Device's Bead actor
// that read live here: a HITL claim whose tmux session is listed (Alive or Exited, the
// local Has test) or whose launch or session lock is held, and an AFK claim ADR 0391's orphan
// reading does not call an orphan. Any failed read is an error and no list: a partial
// list would read as "no session" on the other Device.
func Read() ([]string, error) {
	live, _, err := Scan()
	return live, err
}

// Scan is Read's live ids and, beside them, this Device's other in_progress claims, the
// ones that do not read live, each with its started_at (the Liveness record's dead since
// never predates it, Spec D1). Any failed read is an error and neither.
func Scan() ([]string, map[string]time.Time, error) {
	me, _ := actor()
	beads, err := inProgress()
	if err != nil {
		return nil, nil, fmt.Errorf("liveclaims: listing in_progress beads: %w", err)
	}
	var mine []bd.Bead
	for _, b := range beads {
		if b.Assignee == me {
			mine = append(mine, b)
		}
	}
	live := []string{}
	if len(mine) == 0 {
		return live, map[string]time.Time{}, nil
	}
	table, err := sessions()
	if err != nil {
		return nil, nil, fmt.Errorf("liveclaims: reading tmux sessions: %w", err)
	}
	orphaned := orphans(mine)
	dead := map[string]time.Time{}
	for _, b := range mine {
		afk := registry.IsMode(b.ID, b.Kind, b.Labels, registry.AFK)
		if (afk && !orphaned[b.ID]) || (!afk && (table[b.ID].Has() || launchHeld(b.ID) || sessionHeld(b.ID))) {
			live = append(live, b.ID)
		} else {
			dead[b.ID] = b.Started
		}
	}
	slices.Sort(live)
	return live, dead, nil
}
