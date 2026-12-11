package graphsync

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/peerliveness"
)

// guardRead is what postMergeGuard read from the merged graph for a verb to decide on.
// device and rec are read only by Release; Handover uses only the refusal postMergeGuard returns.
type guardRead struct {
	bead    bd.Bead
	device  string
	rec     peerliveness.Record // the holder Device's record; zero when it has none
	reading peerliveness.Result
	now     time.Time
}

// postMergeGuard is the guard Release and Handover share after the merge: it re-reads the
// bead and refuses (errLost) unless it is in_progress under holder, then reads the peer
// records and refuses unless the reading is still NoSession.
func postMergeGuard(id, holder string) (guardRead, error) {
	b, err := releaseShow(id)
	if err != nil {
		return guardRead{}, fmt.Errorf("reading %s: %w", id, err)
	}
	if b.Status != "in_progress" || b.Assignee != holder {
		return guardRead{}, fmt.Errorf("%w: %s is no longer in_progress under %s", errLost, id, holder)
	}
	recs, err := releaseRead()
	if err != nil {
		return guardRead{}, err
	}
	now := releaseNow()
	_, dev, _ := strings.Cut(holder, "@")
	res := peerliveness.Reading(b, recs, now)
	if res.State != peerliveness.NoSession {
		return guardRead{}, fmt.Errorf("%w: %s now reads %s", errLost, id, res.Text())
	}
	return guardRead{bead: b, device: dev, rec: recs[dev], reading: res, now: now}, nil
}

// casRefusal is the CAS-refusal rule Release and Handover share: bd's guard refusing the
// CAS reads as errLost, any other error passes through (nil stays nil).
func casRefusal(err error) error {
	if errors.Is(err, bd.ErrGuardRefused) {
		return fmt.Errorf("%w: %v", errLost, err)
	}
	return err
}

// outcomes names a verb's outcome values, so a call site cannot misorder them.
type outcomes[T ~int] struct{ Won, Lost, Held, NoRemote, Failed T }

// verbOutcome maps the refereed cycle's ClaimOutcome onto a verb's outcome type: Won, Lost,
// Held, NoRemote, else Failed.
func verbOutcome[T ~int](out ClaimOutcome, o outcomes[T]) T {
	switch out {
	case ClaimWon:
		return o.Won
	case ClaimLost:
		return o.Lost
	case ClaimHeld:
		return o.Held
	case ClaimNoRemote:
		return o.NoRemote
	}
	return o.Failed
}
