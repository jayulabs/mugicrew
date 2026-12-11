package hitlclaim

import (
	"errors"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/graphsync"
	"jayulabs.org/mugicrew/peerliveness"
)

func seam(t *testing.T, out graphsync.ClaimOutcome, err error, hold string) *int {
	t.Helper()
	n := 0
	oc, oh, ol, os_, op := claim, holdReason, local, show, readPeers
	t.Cleanup(func() { claim, holdReason, local, show, readPeers = oc, oh, ol, os_, op })
	claim = func(string) (graphsync.ClaimOutcome, error) { n++; return out, err }
	holdReason = func() string { return hold }
	local = func(string) error { return nil }
	readPeers = func() (map[string]peerliveness.Record, error) { return nil, nil }
	return &n
}

func TestWonClaims(t *testing.T) {
	seam(t, graphsync.ClaimWon, nil, "")
	if err := Take("x"); err != nil {
		t.Fatal(err)
	}
}

func TestNoRemoteTakesLocalCAS(t *testing.T) {
	seam(t, graphsync.ClaimNoRemote, graphsync.ErrNoRemote, "")
	want := &bd.HeldError{Holder: "a", Err: errors.New("held")}
	local = func(string) error { return want }
	if err := Take("x"); err != want {
		t.Fatalf("local refusal must pass through unmapped: %v", err)
	}
}

func TestHoldRefusesBeforeClaiming(t *testing.T) {
	n := seam(t, graphsync.ClaimWon, nil, eventlog.SyncHoldConflictLine)
	var r *Refusal
	if err := Take("x"); !errors.As(err, &r) || r.Line != eventlog.SyncHoldConflictLine || *n != 0 {
		t.Fatalf("err=%v claims=%d", err, *n)
	}
}

func TestLostNamesWinnerWithReading(t *testing.T) {
	seam(t, graphsync.ClaimLost, errors.New("cas"), "")
	now = func() time.Time { return time.Date(2026, 1, 1, 0, 10, 0, 0, time.UTC) }
	t.Cleanup(func() { now = time.Now })
	show = func(string) (bd.Bead, error) {
		return bd.Bead{ID: "x", Assignee: "me@other", Started: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}, nil
	}
	readPeers = func() (map[string]peerliveness.Record, error) {
		return map[string]peerliveness.Record{"other": {Device: "other", WrittenAt: time.Date(2026, 1, 1, 0, 9, 0, 0, time.UTC), Claims: []string{"x"}}}, nil
	}
	var r *Refusal
	err := Take("x")
	if !errors.As(err, &r) || !r.Reload || r.Line != "x is claimed by me@other (live on other, record 1m old) — not launched" {
		t.Fatalf("%v", err)
	}
}

func TestHeldLockRefuses(t *testing.T) {
	seam(t, graphsync.ClaimHeld, nil, "")
	err := Take("x")
	if err == nil || !strings.Contains(err.Error(), "held sync.lock for 60 s; try again") {
		t.Fatal(err)
	}
}

func TestConflictedPullRefusesWithHold(t *testing.T) {
	seam(t, graphsync.ClaimFailed, &graphsync.Error{Class: eventlog.SyncConflict, Err: errors.New("c")}, "")
	var r *Refusal
	if err := Take("x"); !errors.As(err, &r) || r.Line != eventlog.SyncHoldConflictLine {
		t.Fatal(err)
	}
}

func TestUnreachableRemoteFailsClosed(t *testing.T) {
	seam(t, graphsync.ClaimFailed, errors.New("dial tcp: refused"), "")
	err := Take("x")
	if err == nil || !strings.Contains(err.Error(), "dial tcp: refused") || !strings.Contains(err.Error(), "not launched") {
		t.Fatal(err)
	}
}

func TestLostNoSessionNamesReleaseDoors(t *testing.T) {
	seam(t, graphsync.ClaimLost, errors.New("cas"), "")
	now = func() time.Time { return time.Date(2026, 1, 1, 0, 10, 0, 0, time.UTC) }
	t.Cleanup(func() { now = time.Now })
	show = func(string) (bd.Bead, error) {
		return bd.Bead{ID: "x", Kind: contract.KindSignal, Assignee: "me@other", Started: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}, nil
	}
	readPeers = func() (map[string]peerliveness.Record, error) {
		return map[string]peerliveness.Record{"other": {Device: "other", WrittenAt: time.Date(2026, 1, 1, 0, 9, 0, 0, time.UTC)}}, nil
	}
	var r *Refusal
	err := Take("x")
	if want := "x is claimed by me@other (no session on other, record 1m old) — not launched; x releases it from other, or mugicrew recover x"; !errors.As(err, &r) || r.Line != want {
		t.Fatalf("%v", err)
	}
}
