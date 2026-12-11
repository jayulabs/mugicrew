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

// handoverRig is the release rig with the handover's reassign scripted in place of the unclaim.
type handoverRig struct {
	*releaseRig
	reassign []error // popped per reassign; nil is a win
	cas      int
}

func newHandoverRig(t *testing.T) *handoverRig {
	r := &handoverRig{releaseRig: newReleaseRig(t)}
	old := handoverReassign
	handoverReassign = func(id, holder string) error {
		r.cas++
		if len(r.reassign) == 0 {
			return nil
		}
		e := r.reassign[0]
		r.reassign = r.reassign[1:]
		return e
	}
	t.Cleanup(func() { handoverReassign = old })
	return r
}

func TestHandoverWonRunsTheGuardedReassignBetweenMergeAndPush(t *testing.T) {
	r := newHandoverRig(t)
	out, err := Handover("b", "x-1", r.holder, true)
	if out != HandoverWon || err != nil || r.cas != 1 || r.releaseRig.cas != 0 {
		t.Fatalf("%v %v cas %d (events %q)", out, err, r.cas, r.events())
	}
	if !strings.Contains(r.events(), "trigger=handover") || strings.Count(r.events(), "sync.") != 1 {
		t.Errorf("one sync cycle under trigger handover: %q", r.events())
	}
}

func TestHandoverLostCASIsLost(t *testing.T) {
	for name, e := range map[string]error{
		"assignee": fmt.Errorf("%w: assignee mismatch: x-1 is held by \"al@desk2\"", bd.ErrGuardRefused),
		"status":   fmt.Errorf("%w: status mismatch: x-1 has status \"open\"", bd.ErrGuardRefused),
		"closed":   fmt.Errorf("%w: cannot unclaim closed issue x-1", bd.ErrGuardRefused),
	} {
		r := newHandoverRig(t)
		r.reassign = []error{e}
		r.out["remote..main"] = "count(*)\n0\n"
		out, err := Handover("b", "x-1", r.holder, true)
		if out != HandoverLost || err == nil || r.putBacks() != 0 {
			t.Errorf("%s: %v %v put-backs %d", name, out, err, r.putBacks())
		}
	}
}

func TestHandoverGuardNoLongerNoSessionAfterPullIsLost(t *testing.T) {
	for name, mod := range map[string]func(r *handoverRig){
		"live again": func(r *handoverRig) { r.rec.Claims = []string{"x-1"} },
		"stale":      func(r *handoverRig) { r.rec.WrittenAt = r.rec.WrittenAt.Add(-time.Hour) },
		"closed":     func(r *handoverRig) { r.bead.Status = "closed" },
		"new holder": func(r *handoverRig) { r.bead.Assignee = "al@other" },
	} {
		r := newHandoverRig(t)
		mod(r)
		out, _ := Handover("b", "x-1", r.holder, true)
		if out != HandoverLost || r.cas != 0 {
			t.Errorf("%s: %v cas %d", name, out, r.cas)
		}
	}
}

func TestHandoverBehindOnceThenWonAndThreeTimesLostWithPutBack(t *testing.T) {
	r := newHandoverRig(t)
	r.relay.seq["outbound"] = []error{errBehind}
	if out, _ := Handover("b", "x-1", r.holder, true); out != HandoverWon || r.cas != 2 || r.putBacks() != 1 {
		t.Fatalf("behind once: %v cas %d put-backs %d", out, r.cas, r.putBacks())
	}
	r = newHandoverRig(t)
	r.relay.fail["outbound"] = errBehind
	out, err := Handover("b", "x-1", r.holder, true)
	if out != HandoverLost || err == nil || r.cas != 3 || r.putBacks() != 3 {
		t.Fatalf("behind thrice: %v %v cas %d put-backs %d", out, err, r.cas, r.putBacks())
	}
}

func TestHandoverHeldLockAnswersHeldAfterPolling(t *testing.T) {
	r := newHandoverRig(t)
	f, _ := backup.FlockNB(filepath.Join(r.dir, "mugicrew", "sync.lock"))
	defer f.Close()
	old := claimLockWait
	claimLockWait = 200 * time.Millisecond
	defer func() { claimLockWait = old }()
	if out, err := Handover("b", "x-1", r.holder, true); out != HandoverHeld || err != nil || r.cas != 0 || r.events() != "" {
		t.Fatalf("%v %v cas %d %q", out, err, r.cas, r.events())
	}
}

func TestHandoverNoRemoteWritesNothing(t *testing.T) {
	r := newHandoverRig(t)
	r.out["from dolt_remotes"] = "url\n"
	out, err := Handover("b", "x-1", r.holder, true)
	if out != HandoverNoRemote || !errors.Is(err, ErrNoRemote) || r.cas != 0 || r.events() != "" {
		t.Fatalf("%v %v cas %d %q", out, err, r.cas, r.events())
	}
}

func TestHandoverRestartsTheClaimClockAfterTheReassign(t *testing.T) {
	r := newHandoverRig(t)
	var stamped []string
	old := handoverStamp
	handoverStamp = func(_, id string) error {
		if r.cas != 1 {
			t.Errorf("stamped before the reassign: cas %d", r.cas)
		}
		stamped = append(stamped, id)
		return nil
	}
	defer func() { handoverStamp = old }()
	if out, err := Handover("b", "x-1", r.holder, true); out != HandoverWon || err != nil || len(stamped) != 1 {
		t.Fatalf("%v %v %v", out, err, stamped)
	}
	r = newHandoverRig(t)
	r.reassign = []error{fmt.Errorf("%w: assignee mismatch", bd.ErrGuardRefused)}
	r.out["remote..main"] = "count(*)\n0\n"
	if Handover("b", "x-1", r.holder, true); len(stamped) != 1 {
		t.Errorf("a refused reassign stamps nothing: %v", stamped)
	}
	handoverStamp = func(string, string) error { return errors.New("sql down") }
	r = newHandoverRig(t)
	if out, err := Handover("b", "x-1", r.holder, true); out != HandoverFailed || err == nil || r.putBacks() != 1 {
		t.Errorf("a failed stamp puts the row back: %v %v put-backs %d", out, err, r.putBacks())
	}
}

func TestHandoverPlainErrorIsFailed(t *testing.T) {
	r := newHandoverRig(t)
	r.reassign = []error{errors.New("assignee mismatch: x-1 is held by \"al@desk2\"")}
	r.out["remote..main"] = "count(*)\n0\n"
	if out, err := Handover("b", "x-1", r.holder, true); out != HandoverFailed || err == nil {
		t.Errorf("%v %v", out, err)
	}
}

func TestHandoverOnARefusedGraphIsNoRemoteAndSilent(t *testing.T) {
	r := newHandoverRig(t)
	r.refuse(copied)
	out, err := Handover("b", "x-1", r.holder, true)
	if out != HandoverNoRemote || !errors.Is(err, ErrRefused) || r.cas != 0 || r.events() != "" {
		t.Fatalf("%v %v cas %d %q", out, err, r.cas, r.events())
	}
}
