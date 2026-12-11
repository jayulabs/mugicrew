package graphsync

import (
	"fmt"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/eventlog"
)

// HandoverOutcome is what one Handover did; it mirrors ClaimOutcome.
type HandoverOutcome int

const (
	HandoverWon      HandoverOutcome = iota // the CAS and its push reached the sync remote
	HandoverLost                            // the guard or CAS refused after the pull, or the push stayed behind
	HandoverHeld                            // sync.lock stayed held; nothing written, no event
	HandoverNoRemote                        // no sync remote: no handover is offered
	HandoverFailed                          // the cycle failed before the handover counted; fails closed
)

// Seams a test replaces.
var (
	handoverReassign = bd.HandOver
	handoverStamp    = stampStarted
)

// stampStarted sets started_at of id to now and commits it, in the cycle's own working set.
// bd's update has no started_at flag and leaves it when only the assignee changes, so the
// reset that makes the old holder read the taken claim as liveness unknown is this one write,
// carried by the cycle's push (ADR 0484's put-back restores the column when the push is lost).
func stampStarted(beadsDir, id string) error {
	_, err := backup.SQL(beadsDir, "UPDATE issues SET started_at = UTC_TIMESTAMP() WHERE id = "+backup.Quote(id)+
		";\nCALL DOLT_COMMIT('-a', '--skip-empty', '-m', 'handover: restart the claim clock')")
	return err
}

// Handover is a refereed take of the claim holder has on bead id for this actor: one sync
// cycle under trigger handover, sharing Release's (Spec mc-wuaek.26 D6). After the merge it
// re-reads the bead and the holder's record and goes on only if the bead is in_progress under
// holder and the reading is still NoSession; the CAS is bd's reassign guarded on that holder
// and in_progress, then restarts started_at (stampStarted) so the holder's Device reads the taken claim
// as liveness unknown until this Device's next record. wait false tries sync.lock once; true
// polls it under claimLockWait. A lost handover puts its row back (ADR 0484).
func Handover(beadsDir, id, holder string, wait bool) (HandoverOutcome, error) {
	cs := &claimState{id: id}
	cs.op = func() error {
		if _, err := postMergeGuard(id, holder); err != nil {
			return err
		}
		err := handoverReassign(id, holder)
		if err == nil {
			if serr := handoverStamp(beadsDir, id); serr != nil {
				if perr := cs.putBack(beadsDir); perr != nil {
					serr = fmt.Errorf("%w; putting the claim's row back: %v", serr, perr)
				}
				return fmt.Errorf("restarting the claim clock of %s: %w", id, serr)
			}
		}
		return casRefusal(err)
	}
	out, err := refereed(beadsDir, eventlog.SyncHandover, cs, wait)
	hout := verbOutcome(out, outcomes[HandoverOutcome]{Won: HandoverWon, Lost: HandoverLost, Held: HandoverHeld, NoRemote: HandoverNoRemote, Failed: HandoverFailed})
	if hout == HandoverWon || hout == HandoverHeld {
		return hout, nil
	}
	return hout, err
}

// HandoverRefusal is the one line a human reads when a handover of id from holder did not
// win: the CLI's Checkup takeover and the TUI's handover both say it. It is nil for
// HandoverWon, and err's text rides the lines that carry it.
func HandoverRefusal(out HandoverOutcome, err error, id, holder string) error {
	switch out {
	case HandoverWon:
		return nil
	case HandoverHeld:
		return fmt.Errorf("%s not taken over — another sync of this Device's graph held sync.lock for 60 s; try again", id)
	case HandoverLost:
		return fmt.Errorf("%s not taken over — the handover lost the race to the sync remote: %v", id, err)
	case HandoverNoRemote:
		return fmt.Errorf("%s is claimed by %s — there is no sync remote to hand it over through", id, holder)
	}
	return fmt.Errorf("%s not taken over — the sync remote could not referee the handover: %v", id, err)
}
