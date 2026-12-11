package history

import (
	"errors"
	"fmt"
	"path/filepath"
	"syscall"
	"time"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bdserver"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/location"
)

// Seams, vars so tests stub them.
var (
	graphRow   = bd.CheckGraphRow
	serverMode = bdserver.ServerMode
	now        = time.Now
	copies     = Copies
)

// Steps name where a Bounding run failed, in its record and its history.failed event.
const (
	StepPush    = "push"
	StepRecut   = "recut"
	StepRemotes = "remotes"
)

// failureRecord is the record for a failed run at step: a failed swap names its own step and,
// when its rollback failed too, where the old live store sits.
func failureRecord(at time.Time, step string, err error) Record {
	if err == nil {
		err = errors.New("failed with no error")
	}
	rec := Record{At: at.UTC(), Step: step, Err: firstLine(err.Error())}
	var se *swapError
	if errors.As(err, &se) {
		rec.Step, rec.SetAside = se.step, se.setAside
	}
	return rec
}

// Outcome is what one Bound did.
type Outcome int

const (
	Held    Outcome = iota // another Bounding, a backup push or a sync holds its lock; nothing done
	Bounded                // every copy is within the window
	Failed                 // a step failed and was recorded
	Refused                // a precondition failed (see *Refusal); nothing ran, nothing recorded
)

// Refusal is Bound's error when a precondition does not hold: nothing ran and nothing was recorded.
type Refusal struct{ Reason string }

func (r *Refusal) Error() string { return "history: refused: " + r.Reason }

// Bound is `mugicrew history bound` (ADR 0482, Spec D4): a backup push through the same code
// path as `mugicrew backup push`, then a re-cut of the backup relay from its own store and a
// swap of a live store re-cut from it (swapLive), both skipped when the graph's oldest commit
// is already within the History window, with the sync relay re-cut from its own store between
// them when the graph has a sync remote. It bounds whenever run, due or not. root is the
// Workspace root (the setting's), mugicrewDir the git common dir's mugicrew/ (the relays',
// locks' and record's), trigger one of eventlog's.
// Outcome Refused comes with a *Refusal: a precondition failed (no readable backup remote, not
// a server store, no committed Graph id row), nothing ran and nothing was recorded. Outcome
// Failed means a step failed and is recorded as history.failed.
func Bound(beadsDir, root, mugicrewDir, trigger string) (Outcome, error) {
	return BoundIdle(beadsDir, root, mugicrewDir, trigger, nil)
}

// BoundIdle is Bound with a guard the loop supplies: idle is asked right before the live swap
// stops the server, after the relay re-cuts that interrupt nobody, and a false answer (a session
// went live meanwhile) skips the swap and returns Held with the relays bounded and nothing
// recorded, so the next idle due tick takes the swap. nil asks no one: the human verb bounds
// whenever run (FR 7).
func BoundIdle(beadsDir, root, mugicrewDir, trigger string, idle func() bool) (Outcome, error) {
	url, ok, err := backup.Remote(beadsDir)
	switch {
	case err != nil:
		return Refused, &Refusal{"the backup remote cannot be read: " + firstLine(err.Error())}
	case !ok:
		return Refused, &Refusal{backup.InstallHint}
	}
	if server, err := serverMode(beadsDir); err != nil || !server {
		reason := "the bd store is not a server"
		if err != nil {
			reason += ": " + err.Error()
		}
		return Refused, &Refusal{reason}
	}
	_, state, err := graphRow(beadsDir)
	switch {
	case err != nil:
		return Refused, &Refusal{"the Graph id row cannot be read: " + firstLine(err.Error())}
	case state == bd.RowMismatch:
		return Refused, &Refusal{"the Graph id row is not this Bead Graph's root commit; see mugicrew doctor"}
	case state != bd.RowConfirmed && state != bd.RowShallow:
		return Refused, &Refusal{"the Graph id is not committed in the Bead Graph; run mugicrew doctor --fix to seed it"}
	}

	lock, err := backup.FlockNB(filepath.Join(mugicrewDir, "history.lock"))
	if err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return Held, nil
		}
		return Failed, err
	}
	defer lock.Close()
	blk, err := backup.TakeLock()
	if err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return Held, nil
		}
		return Failed, err
	}
	defer blk.Close() // held across the push and the re-cut

	start := now()
	fail := func(step string, err error) (Outcome, error) {
		rec := failureRecord(now(), step, err)
		rec.Err = firstLine(backup.Scrub(rec.Err))
		err = errors.New(backup.Scrub(err.Error()))
		if werr := WriteRecord(mugicrewDir, rec); werr != nil {
			err = fmt.Errorf("%w (and the record could not be written: %v)", err, werr)
		}
		eventlog.RecordHistoryFailed(trigger, rec.Step, err)
		return Failed, fmt.Errorf("history: %s: %w", rec.Step, err)
	}

	out, err := backup.SyncHolding(blk, beadsDir, trigger)
	if out == backup.Refused { // a copy never re-cuts on the strength of a backup it did not push
		reason := "the backup push was refused"
		if err != nil {
			reason = firstLine(err.Error())
		}
		return Refused, &Refusal{reason + "; " + location.OwnHint}
	}
	if out == backup.Failed || err != nil {
		if err == nil { // Failed carries an error by contract; never panic on one that does not
			err = errors.New("the backup push failed")
		}
		return fail(StepPush, err)
	}
	window := WindowSetting(root).Window()
	rl := backup.BackupRelayAt(mugicrewDir)
	// A sync cycle works in the sync relay's clone and against the server, so the re-cut and the
	// live swap below wait for it: held, the loop skips quietly and tries again.
	slk, err := backup.FlockNB(filepath.Join(mugicrewDir, "sync.lock"))
	if err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return Held, nil
		}
		return fail(StepRecut, err)
	}
	defer slk.Close()                                              // held through the re-cuts, the remotes and the live swap
	if err := ensureSyncClone(beadsDir, mugicrewDir); err != nil { // Copies reads the relay through its clone
		return fail(StepRecut, err)
	}
	cs, err := copies(beadsDir, mugicrewDir) // each copy is judged by its own oldest commit
	if err != nil {
		return fail(StepRecut, err)
	}
	winStart := now().Add(-window)
	if err := recutRelay(rl, url, winStart, cs, beadsDir); err != nil {
		return fail(StepRecut, err)
	}
	if err := recutSyncRelay(beadsDir, mugicrewDir, winStart, cs); err != nil {
		return fail(StepRecut, err)
	}
	if err := readdRelays(beadsDir, mugicrewDir); err != nil {
		return fail(StepRemotes, err)
	}
	if liveOld, ok := oldestOf(cs, CopyLive); ok && liveOld.Before(winStart) && rl.StoreExists() {
		// the live store is past the window: swap in one cut from the bounded relay
		depth, _, err := Depth(beadsDir, winStart)
		if err != nil {
			return fail(StepRecut, err)
		}
		if err := swap(beadsDir, mugicrewDir, rl, depth, idle); err != nil {
			if errors.Is(err, errBusy) {
				return Held, nil
			}
			var se *swapError
			step := StepRecut
			if errors.As(err, &se) {
				step = se.step
			}
			return fail(step, err)
		}
	}
	if err := WriteRecord(mugicrewDir, Record{At: now().UTC(), OK: true}); err != nil {
		return Failed, fmt.Errorf("history: write the record: %w", err)
	}
	eventlog.RecordHistoryBounded(trigger, time.Since(start))
	return Bounded, nil
}

// oldestOf is the oldest commit of the copy named name in cs; ok is false when cs has no such copy.
func oldestOf(cs []Copy, name string) (time.Time, bool) {
	for _, c := range cs {
		if c.Name == name {
			return c.Oldest, true
		}
	}
	return time.Time{}, false
}

// recutRelay re-cuts the backup relay's store from its own store to the window beginning at
// start, then rebuilds its clone and the pushed mark the push just set. A relay whose own
// oldest commit (in cs) is already within the window, or that has no store yet, is left alone.
func recutRelay(rl backup.Relay, url string, start time.Time, cs []Copy, beadsDir string) error {
	oldest, ok := oldestOf(cs, CopyBackupRelay)
	if !ok || !rl.StoreExists() || !oldest.Before(start) {
		return nil
	}
	depth, err := depthFrom(beadsDir, rl.Clone(), start) // from the relay's own head, as recutSyncRelay does
	if err != nil {
		return err
	}
	if err := rl.ResetClone(); err != nil { // the store is replaced under it
		return err
	}
	if err := RecutStore(rl.StoreURL(), rl.Store(), depth); err != nil {
		return err
	}
	if err := rl.EnsureClone(url); err != nil {
		return err
	}
	return rl.Mark()
}

// recutSyncRelay re-cuts the sync relay's store from its own store to the window beginning at
// start (Spec D4 step 3, FR 10), then rebuilds its clone. The sync database on the host keeps
// all history (ADR 0479), so the relay's next sync fetches only what is new, and a Device
// offline past its window still syncs. A graph with no sync remote, a relay with no store yet
// and a graph whose oldest commit (so the relay's) is already within the window are skipped.
func recutSyncRelay(beadsDir, mugicrewDir string, start time.Time, cs []Copy) error {
	url, ok, err := backup.RemoteByName(beadsDir, backup.SyncRemoteName)
	if err != nil || !ok {
		return err
	}
	sr := backup.SyncRelayAt(mugicrewDir)
	if !sr.StoreExists() {
		return nil // nothing synced yet: nothing to bound
	}
	if oldest, ok := oldestOf(cs, CopySyncRelay); !ok || !oldest.Before(start) {
		return nil
	}
	depth, err := depthFrom(beadsDir, sr.Clone(), start)
	if err != nil {
		return err
	}
	if err := sr.ResetClone(); err != nil { // the store is replaced under it
		return err
	}
	if err := RecutStore(sr.StoreURL(), sr.Store(), depth); err != nil {
		return err
	}
	return sr.EnsureClone(url)
}

// readdRelays re-adds the graph's backup_relay remote (and sync_relay when the graph has
// one), fetches them, so remotes/backup_relay/pushed reads again after a re-cut and
// Unpushed, sync and doctor keep working.
func readdRelays(beadsDir, mugicrewDir string) error {
	relays := []backup.Relay{backup.BackupRelayAt(mugicrewDir)}
	if _, ok, err := backup.RemoteByName(beadsDir, backup.SyncRemoteName); err != nil {
		return err
	} else if sr := backup.SyncRelayAt(mugicrewDir); ok && sr.StoreExists() {
		relays = append(relays, sr)
	}
	for _, x := range relays {
		if err := x.EnsureRemote(beadsDir); err != nil {
			return err
		}
		if _, err := backup.SQL(beadsDir, "CALL DOLT_FETCH("+backup.Quote(x.RemoteName())+")"); err != nil {
			return err
		}
	}
	return nil
}

// Due reports whether some Device-side copy's oldest commit is older than twice the History
// window, the loop's trigger for Bounding (ADR 0482 section 4). Each copy is read: a relay can
// hold older history than the live store (a bounded restore, a --depth clone).
func Due(beadsDir, root, mugicrewDir string) (bool, error) {
	window := WindowSetting(root).Window()
	cs, err := copies(beadsDir, mugicrewDir)
	if err != nil {
		return false, err
	}
	for _, c := range cs {
		if c.Oldest.Before(now().Add(-2 * window)) {
			return true, nil
		}
	}
	return false, nil
}

// ensureSyncClone makes sure the sync relay, when the graph has one with a store, has its
// working clone, which the relay's age and re-cut depth are read through.
func ensureSyncClone(beadsDir, mugicrewDir string) error {
	url, ok, err := backup.RemoteByName(beadsDir, backup.SyncRemoteName)
	if err != nil || !ok {
		return err
	}
	if sr := backup.SyncRelayAt(mugicrewDir); sr.StoreExists() {
		return sr.EnsureClone(url)
	}
	return nil
}
