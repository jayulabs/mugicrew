package chopper

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/graphsync"
	"jayulabs.org/mugicrew/luffy"
	"jayulabs.org/mugicrew/peerliveness"
)

// AfterRelease is what follows a won release of another Device's claim (Spec mc-wuaek.26
// D3), shared by the loop, x and recover: it deletes the bead's Drafts, clears its
// raise_merges and lifts its liftable pauses, only now that the release's push has won, so a
// lost release never destroys the holder's session state. There is no tree to drop and no
// claim to take: the claim is already released. A failure is a *Failed, as Recover's; a
// re-run of Recover on the now-open bead rolls the rest forward.
func AfterRelease(id string) (drafts, lifted []string, err error) {
	b, err := bd.Show(id)
	if err != nil {
		return nil, nil, failed(bd.Bead{ID: id}, "re-read", err)
	}
	if ds, derr := bd.Drafts(id); derr != nil {
		return nil, nil, failed(b, "delete Drafts", derr)
	} else if len(ds) > 0 {
		if drafts, _, err = bd.DeleteDrafts(id, draftsRace()); err != nil {
			return nil, nil, failed(b, "delete Drafts", err)
		}
	}
	if err = bd.ClearMetadataUnder(id, luffy.RaiseMergesMeta, draftsRace()); err != nil {
		return drafts, nil, failed(b, "clear raise_merges", err)
	}
	for _, c := range liftable {
		if !bd.PausedBy(b, c) {
			continue
		}
		if err = bd.Unpause(id, c); err != nil {
			return drafts, lifted, failed(b, "lift "+c, err)
		}
		lifted = append(lifted, c)
	}
	return drafts, lifted, nil
}

// ReleaseClaim releases the claim holder has on b through graphsync.Release, then runs
// AfterRelease after a win, and records one claim.released (or claim.release_failed) event.
// by is ByLoop (the automatic path, which also needs the record's dead since due) or
// ByHuman; wait only polls sync.lock. The outcome is Release's; a follow-up failure is the returned error
// beside ReleaseWon.
func ReleaseClaim(beadsDir string, b bd.Bead, holder string, by graphsync.ReleaseBy, wait bool) (graphsync.ReleaseOutcome, graphsync.ReleaseInfo, error) {
	out, info, _, _, err := releaseClaim(beadsDir, b, holder, by, wait)
	return out, info, err
}

// releaseClaim is ReleaseClaim plus what the follow-up deleted and lifted.
func releaseClaim(beadsDir string, b bd.Bead, holder string, by graphsync.ReleaseBy, wait bool) (graphsync.ReleaseOutcome, graphsync.ReleaseInfo, []string, []string, error) {
	out, info, err := graphsync.ReleaseWith(beadsDir, b.ID, holder, by, wait)
	switch out {
	case graphsync.ReleaseWon:
		drafts, lifted, ferr := AfterRelease(b.ID)
		attrs := append(eventlog.BeadAttrs(b), "holder", holder, "device", info.Device, "reading_age", info.ReadingAge.String(),
			"by", by.String(), "drafts", drafts, "lifted", lifted)
		if by == graphsync.ByLoop {
			attrs = append(attrs, "dead_for", info.DeadFor.String())
		}
		slog.Info("claim.released", attrs...)
		return out, info, drafts, lifted, ferr
	case graphsync.ReleaseLost, graphsync.ReleaseFailed:
		slog.Error("claim.release_failed", append(eventlog.BeadAttrs(b), "holder", holder, "by", by.String(), "err", fmt.Sprint(err))...)
	}
	return out, info, nil, nil, err
}

// Seams a test replaces.
var (
	readPeers  = peerliveness.Read
	releaseNow = time.Now
	releaseBy  = releaseClaim
)

// ReleaseAssessment is the press-time read of a claim another Device holds, with no write
// (Spec mc-wuaek.26 D5), shared by `mugicrew recover` and the TUI's x. Offer is whether a
// release is offered; when not, Refusal is the one line why.
type ReleaseAssessment struct {
	Bead    bd.Bead
	Holder  string
	Device  string
	Reading peerliveness.Result
	Offer   bool
	Refusal string
	// Charts are the holder's leftover Draft Chart branches ("chart/<id> on <device>"):
	// zero-commit debris, not lost work.
	Charts []string
	// Lose are the published beads parented to one of the bead's Drafts, which the Draft
	// drop leaves with no Initiative.
	Lose []string
}

// Confirmation is the text shown before the y/N: the reading and its age, the holder's
// leftover Draft Charts, and each bead that will lose its Initiative.
func (a ReleaseAssessment) Confirmation() []string {
	lines := []string{fmt.Sprintf("%s is claimed by %s (%s)", a.Bead.ID, a.Holder, a.Reading.Text())}
	for _, c := range a.Charts {
		lines = append(lines, "  leftover on the holder: "+c+" (zero-commit debris, not lost work)")
	}
	for _, id := range a.Lose {
		lines = append(lines, "  "+id+" will lose its Initiative")
	}
	return append(lines, "Release the claim from "+a.Device+" and delete its Drafts?")
}

// AssessRelease reads id fresh and judges a claim another Bead actor holds. It returns nil
// when there is nothing to judge here: no sync remote, a bead not in_progress, or a claim
// that is this actor's or nobody's (recover's own path). Otherwise a Signal or Initiative
// whose reading is NoSession is offered; a Live or Unknown reading, or any other kind,
// carries a Refusal.
func AssessRelease(id string) (*ReleaseAssessment, error) {
	if !bd.SyncRemote() {
		return nil, nil
	}
	b, err := bd.Show(id)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", id, err)
	}
	if b.Status != "in_progress" || !bd.ClaimedElsewhere(b.Assignee) {
		return nil, nil
	}
	recs, err := readPeers()
	if err != nil {
		return nil, fmt.Errorf("reading Liveness records: %w", err)
	}
	res := peerliveness.Reading(b, recs, releaseNow())
	a := &ReleaseAssessment{Bead: b, Holder: b.Assignee, Device: res.Device, Reading: res}
	switch {
	case res.State != peerliveness.NoSession:
		a.Refusal = fmt.Sprintf("%s is claimed by %s (%s); nothing releases it", id, b.Assignee, res.Text())
		return a, nil
	case b.Kind != contract.KindSignal && b.Kind != contract.KindInitiative:
		a.Refusal = fmt.Sprintf("%s is claimed by %s (%s); %s claim is not released from here", id, b.Assignee, res.Text(), kindClaim(b.Kind))
		return a, nil
	}
	a.Offer = true
	drafts, err := bd.Drafts(id)
	if err != nil {
		return nil, fmt.Errorf("reading Drafts of %s: %w", id, err)
	}
	for _, d := range drafts {
		if d.Kind == contract.KindChart && bd.DeviceStampOf(d) == res.Device {
			a.Charts = append(a.Charts, "chart/"+d.ID+" on "+res.Device)
		}
		kids, err := bd.ListChildren(d.ID)
		if err != nil {
			return nil, fmt.Errorf("reading children of %s: %w", d.ID, err)
		}
		for _, k := range kids {
			if !k.Draft() {
				a.Lose = append(a.Lose, k.ID)
			}
		}
	}
	return a, nil
}

// ReleaseAssessed releases the claim a assessed, waiting only for sync.lock, and returns
// recover's step lines. A release that lost, or found sync.lock held, is a *Refused
// (nothing changed here); a follow-up failure is a *Failed, rolled forward by a re-run.
func ReleaseAssessed(a *ReleaseAssessment) (Report, error) {
	var r Report
	out, _, drafts, lifted, err := releaseBy(os.Getenv("BEADS_DIR"), a.Bead, a.Holder, graphsync.ByHuman, true)
	switch out {
	case graphsync.ReleaseWon:
		r.Lines = append(r.Lines, "released from "+a.Device)
	case graphsync.ReleaseHeld:
		return r, &Refused{Reason: a.Bead.ID + ": sync.lock is held; try again"}
	case graphsync.ReleaseNoRemote:
		return r, &Refused{Reason: a.Bead.ID + ": no sync remote; nothing releases it"}
	case graphsync.ReleaseLost:
		return r, &Refused{Reason: fmt.Sprintf("%s: not released: %v", a.Bead.ID, err)}
	default:
		return r, failed(a.Bead, "release", err)
	}
	if len(drafts) > 0 {
		r.Lines = append(r.Lines, "deleted Drafts "+strings.Join(drafts, ", "))
	}
	if len(lifted) > 0 {
		r.Lines = append(r.Lines, "lifted "+strings.Join(lifted, ", "))
	}
	return r, err
}

// kindClaim words a bead kind's claim with the right article ("an errand", "a latch").
func kindClaim(kind contract.Kind) string {
	k := string(kind)
	if k != "" && strings.ContainsRune("aeiou", rune(k[0])) {
		return "an " + k
	}
	return "a " + k
}
