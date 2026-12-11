package graphsync

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/eventlog"
)

// ClaimOutcome is what one Claim did.
type ClaimOutcome int

const (
	ClaimWon      ClaimOutcome = iota // bd's CAS won and its push reached the sync remote
	ClaimLost                         // the CAS was refused after the pull, or the push stayed behind
	ClaimHeld                         // sync.lock stayed held; no claim, no event
	ClaimNoRemote                     // no sync remote: the caller takes today's local bd.Claim
	ClaimFailed                       // the cycle failed before the claim counted; the caller fails closed
)

// claimTries bounds the pull, CAS and push a push rejected as behind re-runs.
const claimTries = 3

// claimLockWait is how long a claiming HITL launch polls a held sync.lock (every
// lockPoll) before Claim answers Held.
var claimLockWait = 60 * time.Second

// claimBD is bd's status CAS (ADR 0052); a test replaces it.
var claimBD = bd.Claim

// errRetry is afterMerge's answer to a claim whose push was rejected as behind with
// tries left: nothing is recorded, Claim runs the cycle again.
var errRetry = errors.New("graphsync: claim push rejected as behind")

// claimState is a claim cycle's CAS between the merge and the push.
type claimState struct {
	id        string
	try       int
	pre       string // main's commit before the CAS (ADR 0484 §2)
	won       bool   // the CAS won locally; the push has not carried it yet
	casLost   error  // the CAS's refusal after the pull
	exhausted bool   // the push stayed behind after the last try
	// op is the CAS itself: nil runs bd's claim of id; a release runs its guard and bd's
	// guarded unclaim, and answers errLost for a refusal that is a lost race.
	op func() error
}

// errLost marks an op's refusal as a lost CAS, not a failure: the cycle runs on.
var errLost = errors.New("graphsync: the CAS no longer holds")

// cas records the pre-claim commit and runs bd's claim. A refusal (the status moved,
// or another actor holds the bead) is a lost CAS, not an error: the cycle runs on.
func (c *claimState) cas(beadsDir string) error {
	pre, err := scalar(beadsDir, "select hashof('main')")
	if err != nil {
		return err
	}
	c.pre, c.won, c.casLost = pre, false, nil
	op := c.op
	if op == nil {
		op = func() error { return claimBD(c.id) }
	}
	err = op()
	var held *bd.HeldError
	switch {
	case err == nil:
		c.won = true
	case errors.Is(err, bd.ErrClaimedSince) || errors.Is(err, errLost) || errors.As(err, &held):
		c.casLost = err
	default:
		return fmt.Errorf("claiming %s: %w", c.id, err)
	}
	return nil
}

// claimedCols are the issues columns a bd claim writes (ADR 0484 §3).
var claimedCols = []string{"status", "assignee", "started_at", "updated_at", "row_lock"}

// putBack sets the claimed row back as it was at the pre-claim commit (ADR 0484): every
// column but id, or only status, assignee and started_at when another session edited
// any other column since. Nothing is committed here: the retry's pre-pull commit, or
// the next cycle's, carries it.
func (c *claimState) putBack(beadsDir string) error {
	rows, err := backup.Query(beadsDir, "select column_name from information_schema.columns where table_schema = database() and table_name = 'issues' order by ordinal_position")
	if err != nil {
		return err
	}
	var other, all []string
	for _, r := range rows {
		if len(r) == 0 || r[0] == "id" {
			continue
		}
		all = append(all, r[0])
		if !slices.Contains(claimedCols, r[0]) {
			other = append(other, r[0])
		}
	}
	if len(all) == 0 {
		return errors.New("sync: no issues columns to put back")
	}
	asOf := "(SELECT * FROM issues AS OF " + backup.Quote(c.pre) + " WHERE id = " + backup.Quote(c.id) + ") p"
	cols := all
	if len(other) > 0 {
		var diff []string
		for _, col := range other {
			diff = append(diff, "NOT (i."+ident(col)+" <=> p."+ident(col)+")")
		}
		n, err := scalar(beadsDir, "SELECT count(*) FROM issues i JOIN "+asOf+" ON i.id = p.id WHERE "+strings.Join(diff, " OR "))
		if err != nil {
			return err
		}
		if n != "0" {
			cols = []string{"status", "assignee", "started_at"}
		}
	}
	var sets []string
	for _, col := range cols {
		sets = append(sets, "i."+ident(col)+" = p."+ident(col))
	}
	_, err = backup.SQL(beadsDir, "UPDATE issues i JOIN "+asOf+" ON i.id = p.id SET "+strings.Join(sets, ", "))
	return err
}

// isBehind is whether a push failed because the remote moved ahead.
func isBehind(err error) bool {
	e := strings.ToLower(err.Error())
	for _, w := range []string{"behind", "non-fast-forward", "fast forward"} {
		if strings.Contains(e, w) {
			return true
		}
	}
	return false
}

// Claim is a refereed claim of bead id: one sync cycle under trigger claim whose bd
// status CAS sits between the merge (and its repairs) and the push (Spec mc-wuaek.21
// D1). The claim counts only when the push wins. wait false (AFK) answers a held
// sync.lock at once; true (a HITL launch) polls it up to claimLockWait first.
//
// ClaimLost's error is why: bd's refusal, or the push rejected as behind after the
// third try. ClaimFailed's is an *Error (class conflict under a conflicted pull); the
// caller fails closed and takes no local claim. ClaimNoRemote carries ErrNoRemote and
// ClaimHeld nothing. Held and NoRemote write no event; every other end writes one
// sync.* event, whose duration_ms is the whole cycle's, and no deadline cuts a cycle
// short once it holds the lock, because the put-back must run.
func Claim(beadsDir, id string, wait bool) (ClaimOutcome, error) {
	return refereed(beadsDir, eventlog.SyncClaim, &claimState{id: id}, wait)
}

// refereed is the one cycle a claim and a release share: open, then pull, the CAS cs
// holds and push, re-run while the push is behind.
func refereed(beadsDir, trigger string, cs *claimState, wait bool) (ClaimOutcome, error) {
	start := time.Now()
	var w time.Duration
	if wait {
		w = claimLockWait
	}
	s, out, err := openGated(beadsDir, trigger, true, gate{deadline: time.Now().Add(w)})
	if s == nil {
		switch out {
		case Held:
			return ClaimHeld, nil
		case NoRemote, Refused: // a refused graph claims through bd's local CAS, as one with no remote
			return ClaimNoRemote, err
		}
		return ClaimFailed, err
	}
	defer s.lock.Close()
	s.claim = cs
	for s.claim.try = 1; ; s.claim.try++ {
		if s.claim.try > 1 { // the retry's inbound leg takes what the other Device pushed
			if err := s.rl.Inbound(s.url, s.creds); err != nil {
				_, _, err = failedBefore(s.trigger, eventlog.SyncTransient, err, s.creds.Password)
				return ClaimFailed, err
			}
		}
		head, keys, end := s.pull()
		if end != nil {
			return ClaimFailed, end.err
		}
		_, _, err := s.afterMerge(start, head, keys, eventlog.SyncTransient)
		switch {
		case errors.Is(err, errRetry):
			continue
		case s.claim.casLost != nil: // the CAS already said who won, whatever the push did
			return ClaimLost, s.claim.casLost
		case err != nil && s.claim.exhausted:
			return ClaimLost, err
		case err != nil:
			return ClaimFailed, err
		}
		return ClaimWon, nil
	}
}

// NoRemoteClaim is the Claim answer of a graph with no sync remote: the shared seam
// value for a test outside this package that pins its referee away.
func NoRemoteClaim(string) (ClaimOutcome, error) { return ClaimNoRemote, ErrNoRemote }
