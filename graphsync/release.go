package graphsync

import (
	"fmt"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/peerliveness"
)

// ReleaseOutcome is what one Release did; it mirrors ClaimOutcome.
type ReleaseOutcome int

const (
	ReleaseWon      ReleaseOutcome = iota // the CAS and its push reached the sync remote
	ReleaseLost                           // the guard or CAS refused after the pull, or the push stayed behind
	ReleaseHeld                           // sync.lock stayed held; nothing written, no event
	ReleaseNoRemote                       // no sync remote: no release is offered
	ReleaseFailed                         // the cycle failed before the release counted; fails closed
)

// ReleaseBy is who is releasing: the policy, apart from whether to poll sync.lock.
type ReleaseBy int

const (
	ByLoop  ReleaseBy = iota // the loop's automatic release: also needs peerliveness.Due
	ByHuman                  // a human's x or recover: skips Due
)

func (b ReleaseBy) String() string {
	if b == ByHuman {
		return "human"
	}
	return "loop"
}

// ReleaseInfo is the evidence a Release acted on, read from the merged graph.
type ReleaseInfo struct {
	Bead       bd.Bead
	Device     string
	ReadingAge time.Duration // the holder's record's age
	DeadFor    time.Duration // its dead since, on the holder's clock; zero when the record has none
}

// Seams a test replaces. releaseShow, releaseRead and releaseNow are shared: postMergeGuard
// reads them for Handover as well as Release.
var (
	releaseShow    = bd.Show
	releaseRead    = peerliveness.Read
	releaseUnclaim = bd.UnclaimFrom
	releaseNow     = time.Now
)

// Release is a refereed release of the claim holder has on bead id: one sync cycle under
// trigger release whose guard and bd's CAS sit between the merge and the push (Spec
// mc-wuaek.26 D2). After the merge it re-reads the bead and the holder's record and goes on
// only if the bead is in_progress under holder and the reading is still NoSession; wait false
// (the loop's automatic release) also needs peerliveness.Due. wait false tries sync.lock
// once; wait true (a human's x or recover) polls it under claimLockWait. A lost or behind
// release puts its row back as a lost claim does.
func Release(beadsDir, id, holder string, wait bool) (ReleaseOutcome, error) {
	by := ByLoop
	if wait {
		by = ByHuman
	}
	out, _, err := ReleaseWith(beadsDir, id, holder, by, wait)
	return out, err
}

// ReleaseWith is Release with the policy by (ByLoop also needs Due) apart from wait
// (poll sync.lock), plus the evidence its guard read (zero unless the guard ran).
func ReleaseWith(beadsDir, id, holder string, by ReleaseBy, wait bool) (ReleaseOutcome, ReleaseInfo, error) {
	var info ReleaseInfo
	cs := &claimState{id: id}
	cs.op = func() error {
		info = ReleaseInfo{}
		g, err := postMergeGuard(id, holder)
		if err != nil {
			return err
		}
		b, rec := g.bead, g.rec
		info = ReleaseInfo{Bead: b, Device: g.device, ReadingAge: g.reading.Age}
		if by == ByLoop {
			due, dead := peerliveness.Due(b, rec, g.now)
			if !due {
				info = ReleaseInfo{}
				return fmt.Errorf("%w: %s's no session is not yet due", errLost, id)
			}
			info.DeadFor = dead
		} else if since, ok := rec.DeadSince[id]; ok {
			info.DeadFor = rec.WrittenAt.Sub(since)
		}
		err = releaseUnclaim(id, holder)
		return casRefusal(err)
	}
	out, err := refereed(beadsDir, eventlog.SyncRelease, cs, wait)
	rout := verbOutcome(out, outcomes[ReleaseOutcome]{Won: ReleaseWon, Lost: ReleaseLost, Held: ReleaseHeld, NoRemote: ReleaseNoRemote, Failed: ReleaseFailed})
	switch rout {
	case ReleaseWon:
		return rout, info, nil
	case ReleaseHeld:
		return rout, ReleaseInfo{}, nil
	}
	return rout, ReleaseInfo{}, err
}
