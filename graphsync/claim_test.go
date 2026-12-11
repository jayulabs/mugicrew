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
)

// claimRig is the rig plus a scripted bd CAS and the issues columns the put-back reads.
type claimRig struct {
	*rig
	casErrs []error // popped per CAS call; nil is a win
	cas     int
}

func newClaimRig(t *testing.T) *claimRig {
	r := newRig(t)
	r.out["information_schema.columns"] = "column_name\nid\ntitle\nstatus\nassignee\nstarted_at\nupdated_at\nrow_lock\n"
	r.out["remote..main"] = "count(*)\n1\n" // a won claim pushes its own commit
	r.out["NOT (i."] = "count(*)\n0\n"
	r.relay.seq = map[string][]error{}
	c := &claimRig{rig: r}
	orig := claimBD
	claimBD = func(string) error {
		c.cas++
		if len(c.casErrs) == 0 {
			return nil
		}
		e := c.casErrs[0]
		c.casErrs = c.casErrs[1:]
		return e
	}
	t.Cleanup(func() { claimBD = orig })
	return c
}

var errBehind = errors.New("dolt push: ! [rejected] main -> main (non-fast-forward): the tip of your current branch is behind")

func (c *claimRig) putBacks() int { return c.ran("UPDATE issues i JOIN") }

func TestClaimWonRunsTheCASBetweenMergeAndPush(t *testing.T) {
	c := newClaimRig(t)
	out, err := Claim("b", "x-1", false)
	if out != ClaimWon || err != nil {
		t.Fatalf("%v %v (events %q)", out, err, c.events())
	}
	if got := strings.Join(c.relay.calls, ","); got != "ensure,inbound,outbound" {
		t.Errorf("legs: %s", got)
	}
	if c.cas != 1 || c.putBacks() != 0 {
		t.Errorf("one CAS, no put-back: %d, %d", c.cas, c.putBacks())
	}
	if !strings.Contains(c.events(), "sync.done") || !strings.Contains(c.events(), "trigger=claim") || !strings.Contains(c.events(), "duration_ms=") || strings.Count(c.events(), "sync.") != 1 {
		t.Errorf("one sync.done under trigger claim: %q", c.events())
	}
	var merge, push, hash int
	for i, q := range c.seen {
		switch {
		case strings.Contains(q, "DOLT_MERGE"):
			merge = i
		case strings.Contains(q, "DOLT_PUSH"):
			push = i
		}
	}
	hash = -1
	for i := merge; i < push; i++ {
		if strings.Contains(c.seen[i], "hashof('main')") {
			hash = i
		}
	}
	if hash < 0 {
		t.Errorf("the pre-claim commit is read between the merge and the push: %v", c.seen)
	}
}

func TestClaimLostCASStillEndsTheCycle(t *testing.T) {
	for name, refusal := range map[string]error{
		"exit 13": fmt.Errorf("%w: status mismatch", bd.ErrClaimedSince),
		"held by": &bd.HeldError{Holder: "al@desk", Err: errors.New("cannot reassign")},
	} {
		c := newClaimRig(t)
		c.casErrs = []error{refusal}
		c.out["remote..main"] = "count(*)\n0\n"
		out, err := Claim("b", "x-1", false)
		if out != ClaimLost || !errors.Is(err, refusal) {
			t.Errorf("%s: %v %v", name, out, err)
		}
		if !strings.Contains(c.events(), "sync.done") || strings.Contains(c.events(), "sync.failed") || c.putBacks() != 0 {
			t.Errorf("%s: the cycle ends sync.done with nothing to put back: %q", name, c.events())
		}
	}
}

func TestClaimBehindOnceThenWon(t *testing.T) {
	c := newClaimRig(t)
	c.relay.seq["outbound"] = []error{errBehind}
	out, err := Claim("b", "x-1", false)
	if out != ClaimWon || err != nil || c.cas != 2 {
		t.Fatalf("%v %v cas %d (events %q)", out, err, c.cas, c.events())
	}
	if c.putBacks() != 1 {
		t.Errorf("the row is put back before the retry: %d", c.putBacks())
	}
	if got := strings.Join(c.relay.calls, ","); got != "ensure,inbound,outbound,inbound,outbound" {
		t.Errorf("the retry re-runs the inbound leg: %s", got)
	}
	if strings.Count(c.events(), "sync.") != 1 || !strings.Contains(c.events(), "sync.done") {
		t.Errorf("a retried rejection records nothing: %q", c.events())
	}
}

func TestClaimBehindThreeTimesIsLostAndTransient(t *testing.T) {
	c := newClaimRig(t)
	c.relay.fail["outbound"] = errBehind
	out, err := Claim("b", "x-1", false)
	var se *Error
	if out != ClaimLost || !errors.As(err, &se) || se.Class != "transient" {
		t.Fatalf("%v %v", out, err)
	}
	if c.cas != 3 || c.putBacks() != 3 {
		t.Errorf("3 tries, a put-back after each: cas %d, put-backs %d", c.cas, c.putBacks())
	}
	if strings.Count(c.events(), "sync.failed") != 1 || !strings.Contains(c.events(), "class=transient") {
		t.Errorf("one sync.failed transient: %q", c.events())
	}
}

func TestClaimPutBackOnlyTheClaimColumnsWhenTheBeadWasEdited(t *testing.T) {
	c := newClaimRig(t)
	c.relay.fail["outbound"] = errBehind
	c.out["NOT (i."] = "count(*)\n1\n"
	Claim("b", "x-1", false)
	for _, q := range c.seen {
		if !strings.Contains(q, "UPDATE issues i JOIN") {
			continue
		}
		if !strings.Contains(q, "AS OF 'head0'") || !strings.Contains(q, "SET i.`status` = p.`status`, i.`assignee` = p.`assignee`, i.`started_at` = p.`started_at`") || strings.Contains(q, "title") || strings.Contains(q, "updated_at") {
			t.Fatalf("a mid-claim edit keeps its columns: %s", q)
		}
		return
	}
	t.Fatal("no put-back")
}

func TestClaimPutBackRestoresEveryColumnButID(t *testing.T) {
	c := newClaimRig(t)
	c.relay.fail["outbound"] = errBehind
	Claim("b", "x-1", false)
	for _, q := range c.seen {
		if strings.Contains(q, "UPDATE issues i JOIN") {
			for _, col := range []string{"title", "status", "assignee", "started_at", "updated_at", "row_lock"} {
				if !strings.Contains(q, "i.`"+col+"` = p.`"+col+"`") {
					t.Errorf("column %s not put back: %s", col, q)
				}
			}
			if strings.Contains(q, "i.`id`") || strings.Contains(q, "DOLT_COMMIT") || strings.Contains(q, "DOLT_RESET") {
				t.Errorf("no id, commit or reset: %s", q)
			}
			return
		}
	}
	t.Fatal("no put-back")
}

func TestClaimConflictedPullTakesNoClaim(t *testing.T) {
	c := newClaimRig(t)
	c.errs["child_counters (parent_id"] = []error{errors.New("Error 1105: Merge conflict detected, @autocommit transaction rolled back.")}
	c.out["FROM dolt_conflicts_issues"] = listHeader + "dolt_conflicts_issues,x-1,both\n"
	out, err := Claim("b", "x-1", false)
	var se *Error
	if out != ClaimFailed || c.cas != 0 {
		t.Fatalf("%v %v cas %d (events %q)", out, err, c.cas, c.events())
	}
	if !errors.As(err, &se) || se.Class != "conflict" || !strings.Contains(c.events(), "class=conflict") {
		t.Errorf("sync.failed conflict (the hold): %v %q", err, c.events())
	}
}

func TestClaimUnreachableRemoteFailsClosed(t *testing.T) {
	c := newClaimRig(t)
	c.relay.fail["inbound"] = errors.New("dial: unreachable")
	out, err := Claim("b", "x-1", false)
	if out != ClaimFailed || err == nil || c.cas != 0 || !strings.Contains(c.events(), "sync.failed") {
		t.Fatalf("%v %v cas %d %q", out, err, c.cas, c.events())
	}
}

func TestClaimOtherPushFailureAfterTheCASPutsTheRowBackAndFails(t *testing.T) {
	c := newClaimRig(t)
	c.relay.fail["outbound"] = errors.New("dial: unreachable")
	out, _ := Claim("b", "x-1", false)
	if out != ClaimFailed || c.putBacks() != 1 || c.cas != 1 {
		t.Fatalf("%v put-backs %d cas %d", out, c.putBacks(), c.cas)
	}
}

func TestClaimHeldLockReturnsAtOnceWithNoEvent(t *testing.T) {
	c := newClaimRig(t)
	f, err := backup.FlockNB(filepath.Join(c.dir, "mugicrew", "sync.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	t0 := time.Now()
	out, err := Claim("b", "x-1", false)
	if out != ClaimHeld || err != nil || c.events() != "" || c.cas != 0 || time.Since(t0) > time.Second {
		t.Fatalf("%v %v %q cas %d", out, err, c.events(), c.cas)
	}
}

func TestClaimWaitPollsAHeldLockThenGivesUp(t *testing.T) {
	c := newClaimRig(t)
	f, _ := backup.FlockNB(filepath.Join(c.dir, "mugicrew", "sync.lock"))
	defer f.Close()
	oldW := claimLockWait
	claimLockWait = 300 * time.Millisecond
	defer func() { claimLockWait = oldW }()
	t0 := time.Now()
	out, err := Claim("b", "x-1", true)
	if out != ClaimHeld || err != nil || time.Since(t0) < 200*time.Millisecond {
		t.Fatalf("%v %v after %v", out, err, time.Since(t0))
	}
	go func() { time.Sleep(50 * time.Millisecond); f.Close() }()
	if out, err := Claim("b", "x-1", true); out != ClaimWon {
		t.Fatalf("the lock freed mid-wait: %v %v", out, err)
	}
}

func TestClaimNoRemoteWritesNothingAndTakesNoClaim(t *testing.T) {
	c := newClaimRig(t)
	c.out["from dolt_remotes"] = "url\n"
	out, err := Claim("b", "x-1", false)
	if out != ClaimNoRemote || !errors.Is(err, ErrNoRemote) || c.cas != 0 || c.events() != "" {
		t.Fatalf("%v %v cas %d %q", out, err, c.cas, c.events())
	}
}

func asError(err error, target **Error) bool { return errors.As(err, target) }

func TestClaimOnARefusedGraphIsNoRemoteAndSilent(t *testing.T) {
	c := newClaimRig(t)
	c.refuse(copied)
	out, err := Claim("b", "x-1", false)
	if out != ClaimNoRemote || !errors.Is(err, ErrRefused) || c.cas != 0 || c.events() != "" || len(c.relay.calls) != 0 {
		t.Fatalf("%v %v cas %d %q", out, err, c.cas, c.events())
	}
}
