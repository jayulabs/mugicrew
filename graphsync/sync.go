// Package graphsync is the single seam for one sync of a Bead Graph with its sync
// remote (a Dolt remote named sync): mugicrew's own commit, fetch, merge and push
// cycle (ADR 0445), not bd sync. SQL goes over the route the backup uses, and the
// remote is dialed outside the sql-server through the sync relay (ADR 0471), the
// backup relay's mechanics under another remote name and store.
package graphsync

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contexts"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/location"
	"jayulabs.org/mugicrew/peerliveness"
)

// Outcome is what one Sync did.
type Outcome int

const (
	Held     Outcome = iota // another sync holds the lock; nothing done, no event
	NoRemote                // no sync remote configured; no event
	Synced                  // the cycle ran to its end (possibly with nothing to move)
	Failed                  // an attempt failed and was recorded
	Skipped                 // a release sync found a cycle that started after the release had already carried it; no event
	Refused                 // the graph does not own its remotes here: no cycle ran, no lock, no relay; sync.refused for a sync-verb, timer or loop-start trigger only
)

// Result is what a Synced cycle moved: the commits pulled in and pushed out.
type Result struct{ Pulled, Pushed int }

// Error is a Failed sync's error with its class (eventlog.SyncConflict, SyncSkew,
// SyncRepair or SyncTransient); Err is already scrubbed of credentials.
type Error struct {
	Class string
	Err   error
}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

// ErrNoRemote is Sync's error when the graph has no sync remote.
var ErrNoRemote = errors.New("no sync remote: see install.md's second-Device section")

// ErrRefused is the error of a Refused cycle: the graph does not own its sync remote
// from this path and Device (ADR 0500). It wraps the reason and names the fix.
var ErrRefused = errors.New("sync refused: this Bead Graph does not own its remotes here")

// refusal is ErrRefused wrapping v's reason, with the fix.
func refusal(v location.Verdict) error {
	return fmt.Errorf("%w (%s); %s", ErrRefused, v.Reason(), location.OwnHint)
}

// refusalRecorded is the triggers a human or the timer's cadence can hear a refusal
// from; every other trigger is refused silently, as NoRemote is, so a busy scratch
// loop writes about one sync.refused per interval.
func refusalRecorded(trigger string) bool {
	switch trigger {
	case eventlog.SyncCLI, eventlog.SyncTimer, eventlog.SyncLoopStart:
		return true
	}
	return false
}

// maxMerges bounds the commit-and-merge re-runs a re-dirtied working set costs.
const maxMerges = 3

// Seams a test replaces.
var (
	commonDir = git.CommonDir
	actor     = bd.Actor
	// freshActor reads the bd actor uncached, only to explain a Device-less cached one.
	freshActor    = bd.ReadActorFresh
	readCreds     = backup.ReadCreds
	recompute     = runRecompute
	unstamped     = contexts.UnstampedContainers
	checkLocation = location.Check
	newRelay      = func(mugicrewDir string) relayer { return backup.SyncRelayAt(mugicrewDir) }
)

// relayer is the sync relay as the cycle drives it.
type relayer interface {
	EnsureRemote(beadsDir string) error
	Seed(beadsDir, url string, c backup.Creds) error
	Inbound(url string, c backup.Creds) error
	Outbound(url string, c backup.Creds) error
}

// remoteMain is what every step after the inbound leg calls the remote's main.
const remoteMain = "remotes/" + backup.SyncRelayRemote + "/" + backup.SyncInboundBranch

// Sync is one sync of the graph at beadsDir under trigger (an eventlog.Sync* trigger):
// lock, the sync remote, the actor check, the relay's inbound leg, commit, fetch,
// counters and merge, the foreign-key relink and bd recompute-blocked after a merge
// that moved main, then the outbound leg. A held lock and a missing remote write no
// event; every other end writes exactly one (sync.done or sync.failed). A Failed
// outcome's err is an *Error.
func Sync(beadsDir, trigger string) (Outcome, Result, error) {
	return syncGated(beadsDir, trigger, gate{})
}

// gate is how a release sync differs from a timer's: it waits for sync.lock until
// deadline (zero: never waits), and once holding it skips when the stamp is not before
// since (zero: never skips).
type gate struct{ deadline, since time.Time }

// lockPoll is how often a waiting release polls sync.lock.
const lockPoll = 50 * time.Millisecond

// lockFor takes sync.lock without blocking, or, with a deadline, polls for it until then.
func lockFor(path string, deadline time.Time) (*os.File, error) {
	for {
		f, err := backup.FlockNB(path)
		if err == nil || !errors.Is(err, syscall.EWOULDBLOCK) || !time.Now().Add(lockPoll).Before(deadline) {
			return f, err
		}
		time.Sleep(lockPoll)
	}
}

func syncGated(beadsDir, trigger string, g gate) (Outcome, Result, error) {
	start := time.Now()
	s, out, err := openGated(beadsDir, trigger, true, g)
	if s == nil {
		return out, Result{}, err
	}
	defer s.lock.Close() // closing drops the flock
	head, keys, end := s.pull()
	if end != nil {
		return end.o, Result{}, end.err
	}
	return s.afterMerge(start, head, keys, eventlog.SyncTransient)
}

// ended is a cycle's Failed end, recorded already.
type ended struct {
	o   Outcome
	err error
}

// pull is the cycle from the relay's inbound leg to a committed merge (or a quiet
// one): the keys the relink owes, main's head before the merge, the merge itself and
// a conflict's rollback. head and keys feed afterMerge; a non-nil end is the cycle's
// recorded failure.
func (s *session) pull() (head string, keys []FK, end *ended) {
	beadsDir, trigger, pw := s.beadsDir, s.trigger, s.creds.Password
	fail := func(o Outcome, _ Result, err error) (string, []FK, *ended) { return "", nil, &ended{o, err} }
	keys, err := keysBeforeMerge(beadsDir, s.pending)
	if err != nil {
		return fail(failedBefore(trigger, eventlog.SyncTransient, err, pw))
	}
	head, err = scalar(beadsDir, "select hashof('main')")
	if err != nil {
		return fail(failedBefore(trigger, eventlog.SyncTransient, err, pw))
	}
	// The keys the relink owes are marked before the merge drops them: any failure or
	// crash between the committed merge and the relink leaves the marker for the next sync.
	if err := s.markOwed(keys); err != nil {
		return fail(failedBefore(trigger, eventlog.SyncTransient, err, pw))
	}
	if err := mergeRemote(beadsDir, s.livenessSQL()); err != nil {
		settled, info, cerr := meetConflict(beadsDir, err)
		if !settled && !s.owedBefore {
			_ = os.Remove(s.pending) // a merge that did not commit dropped no keys
		}
		switch {
		case info != nil:
			return fail(failedConflict(trigger, beadsDir, info, err, pw))
		case cerr != nil:
			return fail(failedBefore(trigger, eventlog.SyncTransient, cerr, pw))
		case !settled:
			return fail(failedBefore(trigger, eventlog.SyncTransient, err, pw))
		}
	}
	return head, keys, nil
}

// session is one cycle past its preconditions: the lock held, the remote read, the
// actor and credentials checked, the relay's inbound leg done.
type session struct {
	beadsDir, trigger, url, pending string
	owedBefore                      bool   // a failed sync's marker was already there
	device                          string // this Device's name, the key of its Liveness record
	creds                           backup.Creds
	rl                              relayer
	lock                            *os.File
	claim                           *claimState // a claim cycle's CAS between merge and push; nil for every other cycle
}

// open runs the cycle's steps up to the merge: the lock, the sync remote, the actor
// check, the credentials and the relay's inbound leg. A nil session is the cycle's
// end: Held and NoRemote write no event, a failure is recorded and returned as an
// *Error, or with record false returned without an event: the resolve verbs run under
// a sync hold, and a failed attempt before their transaction must not lift it. The
// caller closes the lock.
func open(beadsDir, trigger string, record bool) (*session, Outcome, error) {
	return openGated(beadsDir, trigger, record, gate{})
}

func openGated(beadsDir, trigger string, record bool, g gate) (*session, Outcome, error) {
	failed := failedBefore
	if !record {
		failed = unrecorded
	}
	end := func(o Outcome, _ Result, err error) (*session, Outcome, error) { return nil, o, err }
	// Whether a sync remote exists is answered before anything can record a failure:
	// a graph with no remote pays nothing. Only the bare mugicrew sync, which a person ran, hears
	// of a failed read.
	url, ok, err := backup.RemoteByName(beadsDir, backup.SyncRemoteName)
	if err != nil {
		f := unrecorded
		if trigger == eventlog.SyncCLI {
			f = failed
		}
		return end(f(trigger, eventlog.SyncTransient, err))
	} else if !ok {
		return nil, NoRemote, ErrNoRemote
	}
	// A graph that does not own its remotes runs no cycle at all (ADR 0500 §6): no
	// lock, no credentials, no relay, no pull, and no stamp or hold either way. An
	// owner that cannot be worked out fails closed.
	v, err := checkLocation(beadsDir)
	if err != nil {
		v = location.Verdict{Kind: location.Unowned}
		err = fmt.Errorf("%w (%v); %s", ErrRefused, err, location.OwnHint)
	} else if !v.Owned() {
		err = refusal(v)
	}
	if err != nil {
		if refusalRecorded(trigger) {
			eventlog.RecordSyncRefused(trigger, v.Reason(), v.RecordedPath, v.CurrentPath)
		}
		return nil, Refused, err
	}
	common, err := commonDir()
	if err != nil {
		return end(failed(trigger, eventlog.SyncTransient, fmt.Errorf("sync: %w", err)))
	}
	mugicrewDir := filepath.Join(common, "mugicrew")
	lock, err := lockFor(filepath.Join(mugicrewDir, "sync.lock"), g.deadline)
	if err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, Held, nil
		}
		return end(failed(trigger, eventlog.SyncTransient, err))
	}
	if !g.since.IsZero() && stampAtOrAfter(mugicrewDir, g.since) {
		lock.Close()
		return nil, Skipped, nil
	}
	fail := func(class string, err error, pw ...string) (*session, Outcome, error) {
		lock.Close()
		return end(failed(trigger, class, err, pw...))
	}
	name, degraded := actor()
	if bd.DeviceNameOf(name, degraded) == bd.NoDevice {
		if fresh, freshDegraded := freshActor(); bd.DeviceNameOf(fresh, freshDegraded) != bd.NoDevice {
			return fail(eventlog.SyncTransient, fmt.Errorf(
				"sync: this process's Bead actor %q was read before the bd actor changed to %q; restart this mugicrew process (the TUI, or the session's hitl-run) to pick it up", name, fresh))
		}
		return fail(eventlog.SyncTransient, fmt.Errorf(
			"sync: this Device's Bead actor %q carries no @<device> (or bd could not be read); add `actor: <user>@<device>` to ~/.config/bd/config.yaml", name))
	}
	creds, err := readCreds()
	if err != nil {
		return fail(eventlog.SyncTransient, err, creds.Password)
	}
	pw := creds.Password
	rl := newRelay(mugicrewDir)
	if err := rl.EnsureRemote(beadsDir); err != nil {
		return fail(eventlog.SyncTransient, err, pw)
	}
	if err := rl.Seed(beadsDir, url, creds); err != nil { // a shallow live store cannot push into an empty store
		return fail(eventlog.SyncTransient, err, pw)
	}
	// The server's credential-free push makes sure the store holds a main to clone.
	if _, err := backup.SQL(beadsDir, pushCall()); err != nil {
		return fail(eventlog.SyncTransient, err, pw)
	}
	if err := rl.Inbound(url, creds); err != nil {
		return fail(eventlog.SyncTransient, err, pw)
	}
	return &session{beadsDir: beadsDir, trigger: trigger, url: url, creds: creds, rl: rl, lock: lock,
		device:  bd.DeviceNameOf(name, degraded),
		pending: filepath.Join(mugicrewDir, "sync-repair.json")}, Synced, nil
}

// afterMerge is the cycle from a committed merge (or a quiet one) to its event: the
// foreign-key relink and bd recompute-blocked when main moved or a repair is owed,
// the stamp gate, the outbound leg, then sync.done. head is main before the merge and
// keys the foreign keys present before it. pushClass is the class of a failure on the
// push side (the pushed count, the stamp gate, the push, the outbound leg): the plain
// sync owes no repair there, so it passes transient; a resolve, whose commit is
// already made, passes repair.
func (s *session) afterMerge(start time.Time, head string, keys []FK, pushClass string) (Outcome, Result, error) {
	beadsDir, trigger, pw := s.beadsDir, s.trigger, s.creds.Password
	pulled, err := count(beadsDir, head+".."+remoteMain)
	if err != nil {
		// The pending marker survives, so a repair owed is caught by the next sync.
		return failed(trigger, pushClass, err, pw)
	}
	moved := pulled > 0 || s.owedBefore // repair is the class only when main moved or one is owed
	landedClass := pushClass
	if moved {
		landedClass = eventlog.SyncRepair
	}
	if err := recordLanded(beadsDir, head, pulled > 0); err != nil {
		return failed(trigger, landedClass, fmt.Errorf("sync: reading the lands the pull brought in: %w", err), pw)
	}
	if moved {
		if err := repair(beadsDir, s.pending, keys); err != nil {
			if isSkew(err) {
				return failed(trigger, eventlog.SyncSkew, err, pw)
			}
			return failed(trigger, eventlog.SyncRepair, err, pw)
		}
	}
	if pulled == 0 && !s.owedBefore {
		_ = os.Remove(s.pending) // main did not move: the keys were never at risk
	}
	if s.claim != nil {
		if err := s.claim.cas(beadsDir); err != nil {
			return failed(trigger, pushClass, err, pw)
		}
	}
	// pushFailed ends the cycle on a push-side failure: a claim the push did not carry
	// puts its row back first, and a push rejected as behind with tries left re-runs
	// the cycle instead of recording anything (errRetry).
	pushFailed := func(err error) (Outcome, Result, error) {
		if s.claim == nil || !s.claim.won {
			return failed(trigger, pushClass, err, pw)
		}
		if perr := s.claim.putBack(beadsDir); perr != nil {
			err = fmt.Errorf("%w; putting the claim's row back: %v", err, perr)
		} else if isBehind(err) && s.claim.try < claimTries {
			return Failed, Result{}, errRetry
		}
		s.claim.exhausted = isBehind(err)
		return failed(trigger, pushClass, err, pw)
	}
	pushed, err := count(beadsDir, remoteMain+"..main")
	if err != nil {
		return pushFailed(err)
	}
	if pushed > 0 {
		// The pull is done; the other Device must never receive a container it could dispatch into unstamped.
		if err := stampGate(); err != nil {
			return pushFailed(err)
		}
		if _, err := backup.SQL(beadsDir, pushCall()); err != nil {
			return pushFailed(err)
		}
		if err := s.rl.Outbound(s.url, s.creds); err != nil {
			return pushFailed(err)
		}
	}
	eventlog.RecordSyncDone(trigger, pulled, pushed, time.Since(start))
	writeStamp(filepath.Dir(s.pending), start) // under the lock, after sync.done
	return Synced, Result{Pulled: pulled, Pushed: pushed}, nil
}

// stampGate is nil when every open container cut on this Device carries a Device stamp.
func stampGate() error {
	bs, err := unstamped()
	if err != nil {
		return fmt.Errorf("sync: reading the containers' Device stamps: %w", err)
	}
	if len(bs) == 0 {
		return nil
	}
	ids := make([]string, len(bs))
	for i, b := range bs {
		ids[i] = b.ID
	}
	return fmt.Errorf("sync: push withheld: %d open container(s) cut on this Device have no Device stamp (%s); run `mugicrew doctor fix`", len(bs), strings.Join(ids, ", "))
}

// failed records err, scrubbed, as sync.failed of class and returns it as Failed. The
// attempt reached the merge: it sets or lifts the sync hold.
func failed(trigger, class string, err error, passwords ...string) (Outcome, Result, error) {
	return record(true, trigger, class, err, passwords...)
}

// failedBefore is failed for an attempt that failed before the merge returned a clean or
// conflicted result: the event says so, and the sync hold stays as it was.
func failedBefore(trigger, class string, err error, passwords ...string) (Outcome, Result, error) {
	return record(false, trigger, class, err, passwords...)
}

func record(reachedMerge bool, trigger, class string, err error, passwords ...string) (Outcome, Result, error) {
	err = errors.New(backup.Scrub(err.Error(), passwords...))
	eventlog.RecordSyncFailed(trigger, class, err, reachedMerge)
	return Failed, Result{}, &Error{Class: class, Err: err}
}

// unrecorded is failed without the event: the error, scrubbed, as a Failed outcome.
func unrecorded(_, class string, err error, passwords ...string) (Outcome, Result, error) {
	err = errors.New(backup.Scrub(err.Error(), passwords...))
	return Failed, Result{}, &Error{Class: class, Err: err}
}

// failedConflict records a merge that conflicted as sync.failed of class conflict,
// with the kind, the beads and how far each side is from the other (-1 when unreadable), and returns it as
// Failed. The merge was rolled back: this Device is clean and writable.
func failedConflict(trigger, beadsDir string, info *conflictInfo, mergeErr error, pw string) (Outcome, Result, error) {
	ahead, behind := countOrUnknown(beadsDir, remoteMain+"..main"), countOrUnknown(beadsDir, "main.."+remoteMain)
	msg := "sync: the graph was edited on both Devices and the merge conflicted; this Device is unchanged"
	switch info.Kind {
	case KindSchema:
		msg = "sync: the two Devices' schemas differ and cannot merge; this Device is unchanged (install.md's re-clone recovery)"
	case KindCollision:
		msg = "sync: an id was minted on two Devices; this Device is unchanged (mugicrew sync --rename)"
	case KindTable:
		msg = "sync: rows of " + strings.Join(info.Beads, ", ") + " were edited on both Devices; this Device is unchanged (install.md's resolve SQL)"
	}
	err := errors.New(backup.Scrub(msg+" ("+mergeErr.Error()+")", pw))
	eventlog.RecordSyncConflict(trigger, info.Kind, info.Beads, info.Collisions, ahead, behind, err)
	return Failed, Result{}, &Error{Class: eventlog.SyncConflict, Err: err}
}

// countOrUnknown is count, or -1 when the read failed: an event must not record a failed
// read as a side that is level with the other.
func countOrUnknown(beadsDir, rng string) int {
	n, err := count(beadsDir, rng)
	if err != nil {
		return -1
	}
	return n
}

func pushCall() string {
	return "CALL DOLT_PUSH(" + backup.Quote(backup.SyncRelayRemote) + ", 'main')"
}

// prepareBatch is one connection's commit, fetch and counter step; mergeBatch adds the
// merge. The remote's
// changed child_counters rows go over the local ones since the merge base (their
// parents may not be here yet, so the foreign key is off for that one statement), and
// the merge runs without dolt_allow_commit_conflicts, so a conflict rolls back.
const prepareBatch = `CALL DOLT_COMMIT('-A', '--skip-empty', '-m', 'sync: commit before pull');
CALL DOLT_FETCH('` + backup.SyncRelayRemote + `');
SET foreign_key_checks = 0;
REPLACE INTO child_counters (parent_id, last_child) SELECT to_parent_id, to_last_child
  FROM dolt_diff(DOLT_MERGE_BASE('main', '` + remoteMain + `'), '` + remoteMain + `', 'child_counters')
  WHERE to_parent_id IS NOT NULL;
SET foreign_key_checks = 1;
CALL DOLT_COMMIT('-A', '--skip-empty', '-m', 'sync: take remote counters')`

const mergeBatch = prepareBatch + `;
CALL DOLT_MERGE('` + remoteMain + `')`

// LiveClaims is the sorted ids of this Device's in_progress claims that read live here
// (package liveclaims, ADR 0485 §1) and, beside them, its other in_progress claims with
// their started_at (Spec D1), wired in main so graphsync imports no tui or session code.
// nil, or a read that fails, writes no Liveness record that cycle.
var LiveClaims func() ([]string, map[string]time.Time, error)

// now is the holder's clock, a seam for a test.
var now = time.Now

// livenessDDL is the Liveness record table's one frozen shape (Spec D6, ADR 0485), never
// edited once shipped; created lazily in every cycle as ADR 0478 §2 does the work log's.
// It is not in dolt_ignore and has no foreign key; a later change is an additive nullable ALTER.
const livenessDDL = `CREATE TABLE IF NOT EXISTS mugicrew_liveness (
  device     VARCHAR(255) NOT NULL PRIMARY KEY,
  written_at DATETIME(6)  NOT NULL,
  claims     JSON         NOT NULL
);
`

// livenessSQL is the first statements of the pre-pull batch: the table's CREATE, the
// lazy dead_since column, and a REPLACE of this Device's row, so the row rides the cycle's
// commit and push. A failed read of the live claims leaves the CREATE alone: the previous
// row stands.
func (s *session) livenessSQL() string {
	if LiveClaims == nil {
		return livenessDDL
	}
	ids, notLive, err := LiveClaims()
	if err != nil {
		slog.Warn("graphsync.liveness_read_failed", "err", err.Error())
		return livenessDDL
	}
	ids = slices.Sorted(slices.Values(ids))
	// A fresh non-nil slice: a nil ids would marshal as null, not [].
	raw, _ := json.Marshal(append([]string{}, ids...))
	at := backup.Quote(now().UTC().Format("2006-01-02 15:04:05.000000"))
	cols, vals, alter := "device, written_at, claims", backup.Quote(s.device)+", "+at+", "+backup.Quote(string(raw)), ""
	hasCol, prev, ok := s.deadSinceColumn()
	if ok {
		if !hasCol {
			alter = livenessAddDeadSince
		}
		dead, _ := json.Marshal(s.carryDeadSince(prev, notLive))
		cols += ", dead_since"
		vals += ", " + backup.Quote(string(dead))
	}
	return livenessDDL + alter + "REPLACE INTO mugicrew_liveness (" + cols + ") VALUES (" + vals + ");\n"
}

// livenessAddDeadSince is the additive nullable column (Spec D1), run only when the column
// is absent: the check is in deadSinceColumn.
const livenessAddDeadSince = "ALTER TABLE mugicrew_liveness ADD COLUMN dead_since JSON NULL;\n"

// deadSinceColumn is whether the table already has dead_since and, if so, this Device's
// previous entries. ok is false when the schema could not be read: the row is then written
// without the column, so a failed read never advances a dead since.
func (s *session) deadSinceColumn() (hasCol bool, prev map[string]time.Time, ok bool) {
	rows, err := backup.Query(s.beadsDir, "select column_name from information_schema.columns where table_schema = database() and table_name = 'mugicrew_liveness' and column_name = 'dead_since'")
	if err != nil {
		return false, nil, false
	}
	if len(rows) == 0 {
		return false, nil, true
	}
	rows, err = backup.Query(s.beadsDir, "select cast(dead_since as char) from mugicrew_liveness where device = "+backup.Quote(s.device))
	if err != nil {
		return false, nil, false
	}
	if len(rows) > 0 && len(rows[0]) > 0 {
		prev = peerliveness.ParseDeadSince(rows[0][0])
	}
	return true, prev, true
}

// carryDeadSince is the new dead_since map: each not-live claim keeps its previous entry
// while that is not before the claim's started_at, else it starts at this cycle's now. Live
// claims and claims no longer in_progress are not in notLive, so they drop out.
func (s *session) carryDeadSince(prev map[string]time.Time, notLive map[string]time.Time) map[string]string {
	t := now().UTC()
	out := make(map[string]string, len(notLive))
	for id, started := range notLive {
		since := t
		if p, ok := prev[id]; ok && !p.Before(started) {
			since = p
		}
		out[id] = since.Format(time.RFC3339Nano)
	}
	return out
}

// mergeRemote runs mergeBatch, re-running it up to maxMerges times while the working
// set is re-dirtied between the commit and the merge.
func mergeRemote(beadsDir, liveness string) error {
	var err error
	for i := 0; i < maxMerges; i++ {
		if _, err = backup.SQL(beadsDir, liveness+mergeBatch); err == nil || !isDirty(err) {
			return err
		}
	}
	return fmt.Errorf("sync: the working set kept changing under the merge (%d tries): %w", maxMerges, err)
}

func isDirty(err error) bool {
	return strings.Contains(strings.ToLower(err.Error()), "cannot merge with uncommitted changes")
}

func isConflict(err error) bool {
	return strings.Contains(strings.ToLower(err.Error()), "merge conflict detected")
}

func scalar(beadsDir, q string) (string, error) {
	rows, err := backup.Query(beadsDir, q)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 || len(rows[0]) == 0 {
		return "", fmt.Errorf("sync: no answer to %q", q)
	}
	return rows[0][0], nil
}

// count is the number of commits in the Dolt revision range rng.
func count(beadsDir, rng string) (int, error) {
	s, err := scalar(beadsDir, "select count(*) from dolt_log("+backup.Quote(rng)+")")
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("sync: commit count %q: %w", s, err)
	}
	return n, nil
}

// FK is one foreign key of a table bd lists in dolt_ignore: a merge drops them.
type FK struct {
	Table, Name   string
	Cols, RefCols []string
	RefTable      string
}

// keysQuery reads the foreign keys of the tables dolt_ignore lists (its patterns are
// SQL LIKE patterns, as bd writes them), one row per column in key order.
const keysQuery = `select k.TABLE_NAME, k.CONSTRAINT_NAME, k.COLUMN_NAME, k.REFERENCED_TABLE_NAME, k.REFERENCED_COLUMN_NAME
from information_schema.TABLE_CONSTRAINTS tc
join information_schema.KEY_COLUMN_USAGE k on k.CONSTRAINT_NAME = tc.CONSTRAINT_NAME
  and k.TABLE_NAME = tc.TABLE_NAME and k.TABLE_SCHEMA = tc.TABLE_SCHEMA
where tc.CONSTRAINT_TYPE = 'FOREIGN KEY' and tc.TABLE_SCHEMA = database()
  and exists (select 1 from dolt_ignore i where i.ignored = 1 and tc.TABLE_NAME like i.pattern)
order by k.TABLE_NAME, k.CONSTRAINT_NAME, k.ORDINAL_POSITION`

// readKeys is the graph's foreign keys on its ignored tables now.
func readKeys(beadsDir string) ([]FK, error) {
	rows, err := backup.Query(beadsDir, keysQuery)
	if err != nil {
		return nil, err
	}
	var out []FK
	for _, r := range rows {
		if len(r) < 5 {
			return nil, fmt.Errorf("sync: unreadable foreign key row %v", r)
		}
		if n := len(out); n > 0 && out[n-1].Table == r[0] && out[n-1].Name == r[1] {
			out[n-1].Cols = append(out[n-1].Cols, r[2])
			out[n-1].RefCols = append(out[n-1].RefCols, r[4])
			continue
		}
		out = append(out, FK{Table: r[0], Name: r[1], Cols: []string{r[2]}, RefTable: r[3], RefCols: []string{r[4]}})
	}
	return out, nil
}

// keysBeforeMerge is the keys the relink must restore: those present now, plus
// those a repair that failed earlier still owes (its marker file).
func keysBeforeMerge(beadsDir, pending string) ([]FK, error) {
	keys, err := readKeys(beadsDir)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(pending)
	if err != nil {
		return keys, nil
	}
	var owed []FK
	if json.Unmarshal(raw, &owed) != nil {
		return keys, nil
	}
	have := map[string]bool{}
	for _, k := range keys {
		have[k.Table+"."+k.Name] = true
	}
	for _, k := range owed {
		if !have[k.Table+"."+k.Name] {
			keys = append(keys, k)
		}
	}
	return keys, nil
}

// repair re-adds every key in want that is missing now, orphans deleted first, then
// runs bd recompute-blocked as its own process. The pending marker is written first
// and removed only when both succeed, so a failure is retried on every later sync.
func repair(beadsDir, pending string, want []FK) error {
	if err := writeOwed(pending, want); err != nil {
		return err
	}
	have, err := readKeys(beadsDir)
	if err != nil {
		return err
	}
	present := map[string]bool{}
	for _, k := range have {
		present[k.Table+"."+k.Name] = true
	}
	for _, k := range want {
		if present[k.Table+"."+k.Name] {
			continue
		}
		if _, err := backup.SQL(beadsDir, relinkSQL(k)); err != nil {
			return fmt.Errorf("sync: relinking %s.%s: %w", k.Table, k.Name, err)
		}
	}
	if err := recompute(beadsDir); err != nil {
		return fmt.Errorf("sync: bd recompute-blocked: %w", err)
	}
	return os.Remove(pending)
}

// markOwed notes whether a failed sync's marker is already there, then writes it.
func (s *session) markOwed(keys []FK) error {
	_, err := os.Stat(s.pending)
	s.owedBefore = err == nil
	return writeOwed(s.pending, keys)
}

// writeOwed writes the pending marker: the keys a relink must restore.
func writeOwed(pending string, want []FK) error {
	raw, _ := json.Marshal(want)
	return os.WriteFile(pending, raw, 0o644)
}

func ident(s string) string { return "`" + strings.ReplaceAll(s, "`", "``") + "`" }

func idents(ss []string) string {
	q := make([]string, len(ss))
	for i, s := range ss {
		q[i] = ident(s)
	}
	return strings.Join(q, ", ")
}

// relinkSQL deletes the rows of k's table whose key has no target, then adds the key.
func relinkSQL(k FK) string {
	var match, notNull []string
	for i, c := range k.Cols {
		match = append(match, "r."+ident(k.RefCols[i])+" = "+ident(k.Table)+"."+ident(c))
		notNull = append(notNull, ident(c)+" IS NOT NULL")
	}
	return "DELETE FROM " + ident(k.Table) + " WHERE " + strings.Join(notNull, " AND ") +
		" AND NOT EXISTS (SELECT 1 FROM " + ident(k.RefTable) + " r WHERE " + strings.Join(match, " AND ") + ");\n" +
		"ALTER TABLE " + ident(k.Table) + " ADD CONSTRAINT " + ident(k.Name) + " FOREIGN KEY (" + idents(k.Cols) +
		") REFERENCES " + ident(k.RefTable) + " (" + idents(k.RefCols) + ") ON DELETE CASCADE ON UPDATE CASCADE"
}

// runRecompute runs bd recompute-blocked against the graph as its own process.
func runRecompute(beadsDir string) error {
	_, err := bd.RunAt(beadsDir, "recompute-blocked")
	return err
}

// inflight counts the cycles Auto has running, timed out or not.
var inflight sync.WaitGroup

// Drain waits up to grace for the cycles Auto left running past their timeout, so a
// short-lived process's exit does not kill one before its sync.done or sync.failed.
func Drain(grace time.Duration) {
	done := make(chan struct{})
	go func() { inflight.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(grace):
	}
}

// syncOnce is the cycle Auto runs; a var so a test replaces it.
var syncOnce = Sync

// releaseOnce is the cycle AutoRelease runs; a var so a test replaces it.
var releaseOnce = func(beadsDir string, t, deadline time.Time) (Outcome, Result, error) {
	return syncGated(beadsDir, eventlog.SyncRelease, gate{deadline: deadline, since: t})
}

// releases coalesces AutoRelease's cycles in this process: at most one runs, and releases
// made while it runs queue as a single follow-up carrying the newest release time.
var releases struct {
	sync.Mutex
	running bool
	pending bool
	t       time.Time
}

// AutoRelease is the best-effort sync after a close or unclaim whose bd write returned
// at t (trigger release, Spec mc-wuaek.21 D5). It never blocks its caller: the cycle runs
// in the background, outcome dropped, the process exit held by Drain. timeout bounds only
// the cycle's wait for sync.lock. Once holding it the cycle skips when one that started
// at or after t already carried the release. A release made while a cycle runs queues one
// follow-up, so a burst, even of sequential closes, costs at most two cycles.
func AutoRelease(beadsDir string, t time.Time, timeout time.Duration) {
	releases.Lock()
	defer releases.Unlock()
	if releases.running {
		releases.pending = true
		if t.After(releases.t) {
			releases.t = t
		}
		return
	}
	releases.running = true
	inflight.Add(1)
	go func() {
		defer inflight.Done()
		for {
			var deadline time.Time
			if timeout > 0 {
				deadline = time.Now().Add(timeout)
			}
			releaseOnce(beadsDir, t, deadline)
			releases.Lock()
			if !releases.pending {
				releases.running = false
				releases.Unlock()
				return
			}
			t, releases.pending, releases.t = releases.t, false, time.Time{}
			releases.Unlock()
		}
	}()
}

// Auto is a sync for a caller it must never fail or block for long: the loop's and
// the TUI's timers, a HITL launch, a filing verb. It runs one Sync under trigger and
// drops its outcome, since Sync records its own event and a graph with no sync remote
// is a silent no-op. A timeout above zero bounds the wait: a sync still running then
// carries on in the background and the caller proceeds.
func Auto(beadsDir, trigger string, timeout time.Duration) {
	boundedCycle(timeout, func() { syncOnce(beadsDir, trigger) })
}

func boundedCycle(timeout time.Duration, cycle func()) {
	done := make(chan struct{})
	inflight.Add(1)
	go func() {
		defer inflight.Done()
		defer close(done)
		cycle()
	}()
	if timeout <= 0 {
		<-done
		return
	}
	select {
	case <-done:
	case <-time.After(timeout):
	}
}
