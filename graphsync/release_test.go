package graphsync

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/peerliveness"
)

// releaseRig is the claim rig with the release's bead, record and unclaim scripted.
type releaseRig struct {
	*claimRig
	bead    bd.Bead
	rec     peerliveness.Record
	unclaim []error // popped per unclaim; nil is a win
	cas     int
	holder  string
}

func newReleaseRig(t *testing.T) *releaseRig {
	c := newClaimRig(t)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	r := &releaseRig{claimRig: c, holder: "al@desk"}
	r.bead = bd.Bead{ID: "x-1", Status: "in_progress", Assignee: r.holder, Started: now.Add(-time.Hour)}
	r.rec = peerliveness.Record{Device: "desk", WrittenAt: now.Add(-time.Minute), DeadSince: map[string]time.Time{"x-1": now.Add(-20 * time.Minute)}}
	oldS, oldR, oldU, oldN := releaseShow, releaseRead, releaseUnclaim, releaseNow
	releaseNow = func() time.Time { return now }
	releaseShow = func(string) (bd.Bead, error) { return r.bead, nil }
	releaseRead = func() (map[string]peerliveness.Record, error) {
		return map[string]peerliveness.Record{"desk": r.rec}, nil
	}
	releaseUnclaim = func(id, holder string) error {
		r.cas++
		if len(r.unclaim) == 0 {
			return nil
		}
		e := r.unclaim[0]
		r.unclaim = r.unclaim[1:]
		return e
	}
	t.Cleanup(func() { releaseShow, releaseRead, releaseUnclaim, releaseNow = oldS, oldR, oldU, oldN })
	return r
}

func TestReleaseWonRunsTheGuardedCASBetweenMergeAndPush(t *testing.T) {
	r := newReleaseRig(t)
	out, info, err := ReleaseWith("b", "x-1", r.holder, ByLoop, false)
	if out != ReleaseWon || err != nil || r.cas != 1 {
		t.Fatalf("%v %v cas %d (events %q)", out, err, r.cas, r.events())
	}
	if info.Device != "desk" || info.DeadFor != 19*time.Minute || info.ReadingAge != time.Minute {
		t.Errorf("evidence: %+v", info)
	}
	if !strings.Contains(r.events(), "trigger=release") || strings.Count(r.events(), "sync.") != 1 {
		t.Errorf("one sync cycle under trigger release: %q", r.events())
	}
}

func TestReleaseLostCASIsLostWithNothingPutBack(t *testing.T) {
	r := newReleaseRig(t)
	r.unclaim = []error{fmt.Errorf("%w: assignee mismatch: x-1 is held by \"al@desk2\"", bd.ErrGuardRefused)}
	r.out["remote..main"] = "count(*)\n0\n"
	out, err := Release("b", "x-1", r.holder, false)
	if out != ReleaseLost || err == nil || r.putBacks() != 0 {
		t.Fatalf("%v %v put-backs %d", out, err, r.putBacks())
	}
}

// A bead closed between the guard's read and the CAS reads Lost; a plain error, even one that
// quotes bd's refusal wording, is not recognised by text and reads Failed.
func TestReleaseClosedBeadIsLostAndPlainErrorIsFailed(t *testing.T) {
	r := newReleaseRig(t)
	r.unclaim = []error{fmt.Errorf("%w: cannot unclaim closed issue x-1", bd.ErrGuardRefused)}
	r.out["remote..main"] = "count(*)\n0\n"
	if out, err := Release("b", "x-1", r.holder, false); out != ReleaseLost || err == nil {
		t.Errorf("closed: %v %v", out, err)
	}
	r = newReleaseRig(t)
	r.unclaim = []error{errors.New("assignee mismatch: x-1 is held by \"al@desk2\"")}
	r.out["remote..main"] = "count(*)\n0\n"
	if out, err := Release("b", "x-1", r.holder, false); out != ReleaseFailed || err == nil {
		t.Errorf("plain: %v %v", out, err)
	}
}

func TestReleaseGuardNoLongerNoSessionAfterPullIsLost(t *testing.T) {
	for name, mod := range map[string]func(r *releaseRig){
		"live again":    func(r *releaseRig) { r.rec.Claims = []string{"x-1"} },
		"not yet due":   func(r *releaseRig) { r.rec.DeadSince["x-1"] = r.rec.WrittenAt.Add(-time.Minute) },
		"no dead since": func(r *releaseRig) { r.rec.DeadSince = nil },
		"closed":        func(r *releaseRig) { r.bead.Status = "closed" },
		"new holder":    func(r *releaseRig) { r.bead.Assignee = "al@other" },
	} {
		r := newReleaseRig(t)
		mod(r)
		out, _ := Release("b", "x-1", r.holder, false)
		if out != ReleaseLost || r.cas != 0 {
			t.Errorf("%s: %v cas %d", name, out, r.cas)
		}
	}
}

func TestReleaseHumanPathNeedsNoWaitPastTheFreshNoSessionReading(t *testing.T) {
	r := newReleaseRig(t)
	r.rec.DeadSince = nil // not due, but a human waits for nothing
	out, _ := Release("b", "x-1", r.holder, true)
	if out != ReleaseWon || r.cas != 1 {
		t.Fatalf("%v cas %d", out, r.cas)
	}
}

func TestReleaseBehindOnceThenWonAndThreeTimesLostWithPutBack(t *testing.T) {
	r := newReleaseRig(t)
	r.relay.seq["outbound"] = []error{errBehind}
	if out, _ := Release("b", "x-1", r.holder, false); out != ReleaseWon || r.cas != 2 || r.putBacks() != 1 {
		t.Fatalf("behind once: %v cas %d put-backs %d", out, r.cas, r.putBacks())
	}
	r = newReleaseRig(t)
	r.relay.fail["outbound"] = errBehind
	out, err := Release("b", "x-1", r.holder, false)
	if out != ReleaseLost || err == nil || r.cas != 3 || r.putBacks() != 3 {
		t.Fatalf("behind thrice: %v %v cas %d put-backs %d", out, err, r.cas, r.putBacks())
	}
}

func TestReleaseConflictedPullFailsClosed(t *testing.T) {
	r := newReleaseRig(t)
	r.errs["child_counters (parent_id"] = []error{errors.New("Error 1105: Merge conflict detected, @autocommit transaction rolled back.")}
	r.out["FROM dolt_conflicts_issues"] = listHeader + "dolt_conflicts_issues,x-1,both\n"
	out, err := Release("b", "x-1", r.holder, false)
	var se *Error
	if out != ReleaseFailed || r.cas != 0 || !errors.As(err, &se) || se.Class != "conflict" {
		t.Fatalf("%v %v cas %d", out, err, r.cas)
	}
}

func TestReleaseHeldLockAFKAtOnceHumanAfterPolling(t *testing.T) {
	r := newReleaseRig(t)
	f, _ := backup.FlockNB(filepath.Join(r.dir, "mugicrew", "sync.lock"))
	defer f.Close()
	t0 := time.Now()
	if out, err := Release("b", "x-1", r.holder, false); out != ReleaseHeld || err != nil || r.events() != "" || time.Since(t0) > time.Second {
		t.Fatalf("afk: %v %v %q", out, err, r.events())
	}
	old := claimLockWait
	claimLockWait = 300 * time.Millisecond
	defer func() { claimLockWait = old }()
	t0 = time.Now()
	if out, _ := Release("b", "x-1", r.holder, true); out != ReleaseHeld || time.Since(t0) < 200*time.Millisecond || r.cas != 0 {
		t.Fatalf("human: %v after %v", out, time.Since(t0))
	}
}

func TestReleaseNoRemoteWritesNothing(t *testing.T) {
	r := newReleaseRig(t)
	r.out["from dolt_remotes"] = "url\n"
	out, err := Release("b", "x-1", r.holder, true)
	if out != ReleaseNoRemote || !errors.Is(err, ErrNoRemote) || r.cas != 0 || r.events() != "" {
		t.Fatalf("%v %v cas %d %q", out, err, r.cas, r.events())
	}
}

func TestReleaseOnARefusedGraphIsNoRemoteAndSilent(t *testing.T) {
	r := newReleaseRig(t)
	r.refuse(copied)
	out, err := Release("b", "x-1", r.holder, true)
	if out != ReleaseNoRemote || !errors.Is(err, ErrRefused) || r.cas != 0 || r.events() != "" {
		t.Fatalf("%v %v cas %d %q", out, err, r.cas, r.events())
	}
}
