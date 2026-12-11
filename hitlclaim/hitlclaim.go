// Package hitlclaim is the one claim seam every claiming HITL launch takes (Spec
// mc-wuaek.21 D4): the TUI's enter and b, the triage verb and mugicrew checkup. On a
// graph with a sync remote the claim is refereed by it, and the session starts only
// after Take returns nil. A graph with no sync remote takes bd's local CAS, whose
// refusals the caller maps as before.
package hitlclaim

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/graphsync"
	"jayulabs.org/mugicrew/peerliveness"
)

// Refusal is a launch's refusal: Error is its one line. Nothing ran and nothing
// changed on this Device; Reload is whether the caller's snapshot is stale.
type Refusal struct {
	Line   string
	Reload bool
}

func (r *Refusal) Error() string { return r.Line }

// Seams a test replaces.
var (
	claim      = func(id string) (graphsync.ClaimOutcome, error) { return graphsync.Claim(beadsDir(), id, true) }
	local      = bd.Claim
	holdReason = func() string { return eventlog.CurrentSyncStatus().HoldReason() }
	show       = bd.Show
	readPeers  = peerliveness.Read
	now        = time.Now
	beadsDir   = func() string { return os.Getenv("BEADS_DIR") }
)

// Take claims bead id for a HITL launch. nil is a won claim (or a won local CAS on a
// graph with no sync remote, whose bd refusals come back unmapped). A *Refusal is a
// refused launch; any other error is a failure to name.
func Take(id string) error {
	if why := holdReason(); why != "" { // before the claim: a claim never adds a bead to a conflict
		return &Refusal{Line: why}
	}
	out, err := claim(id)
	switch out {
	case graphsync.ClaimNoRemote:
		return local(id)
	case graphsync.ClaimWon:
		return nil
	case graphsync.ClaimHeld:
		return &Refusal{Line: id + " not launched — another sync of this Device's graph held sync.lock for 60 s; try again"}
	case graphsync.ClaimLost:
		return &Refusal{Line: lostLine(id, err), Reload: true}
	}
	var se *graphsync.Error
	if errors.As(err, &se) && se.Class == eventlog.SyncConflict {
		if why := holdReason(); why != "" { // the conflicted pull started the hold
			return &Refusal{Line: why, Reload: true}
		}
		return &Refusal{Line: eventlog.SyncHoldConflictLine, Reload: true}
	}
	return &Refusal{Line: fmt.Sprintf("%s not launched — the sync remote could not referee the claim: %s", id, oneLine(err))}
}

// lostLine is ADR 0240 §1's refusal with the winner's liveness reading, off the row the
// claim's own pull took in; a claim lost to a push that stayed behind names that instead.
func lostLine(id string, why error) string {
	cur, err := show(id)
	if err != nil || !bd.ClaimedElsewhere(cur.Assignee) {
		return id + " not launched — the claim lost the race to the sync remote: " + oneLine(why)
	}
	who, doors := cur.Assignee, ""
	if peers, err := readPeers(); err == nil {
		res := peerliveness.Reading(cur, peers, now())
		if r := res.Text(); r != "" {
			who += " (" + r + ")"
		}
		doors = peerliveness.ReleaseDoors(cur, res)
	}
	if doors != "" {
		return id + " is claimed by " + who + " — not launched; " + doors
	}
	return id + " is claimed by " + who + " — not launched"
}

func oneLine(err error) string {
	if err == nil {
		return "no detail"
	}
	return strings.Join(strings.Fields(err.Error()), " ")
}

// Pin replaces the refereed claim for a test outside this package; it returns the restore.
func Pin(c func(id string) (graphsync.ClaimOutcome, error), hold string) (restore func()) {
	oc, oh := claim, holdReason
	claim, holdReason = c, func() string { return hold }
	return func() { claim, holdReason = oc, oh }
}

// PinNoSyncRemote makes Take see a graph with no sync remote, so it takes bd's local
// CAS, for a test outside this package whose subject is not the referee.
func PinNoSyncRemote() (restore func()) {
	return Pin(graphsync.NoRemoteClaim, "")
}
