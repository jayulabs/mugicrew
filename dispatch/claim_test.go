package dispatch

import (
	"errors"
	"fmt"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/graphsync"
	"jayulabs.org/mugicrew/liveness"
)

// The dispatch tests run on graphs with no sync remote: bd's local CAS, as before.
func init() {
	claimRefereed = func(string) (graphsync.ClaimOutcome, error) { return graphsync.ClaimNoRemote, graphsync.ErrNoRemote }
}

func refereed(t *testing.T, out graphsync.ClaimOutcome, err error) {
	t.Helper()
	orig := claimRefereed
	claimRefereed = func(string) (graphsync.ClaimOutcome, error) { return out, err }
	t.Cleanup(func() { claimRefereed = orig })
}

func TestClaimRefereedOnlyWonDispatches(t *testing.T) {
	t.Setenv("BEADS_DIR", t.TempDir())
	b := bd.Bead{ID: "mc-ref", Kind: contract.KindResearch, Status: "open"}
	f := bdtest.New(t, b)
	local := func() (n int) {
		for _, c := range f.Calls() {
			if c == "Claim mc-ref" {
				n++
			}
		}
		return n
	}

	for name, c := range map[string]struct {
		out  graphsync.ClaimOutcome
		err  error
		skip bool
	}{
		"held":   {graphsync.ClaimHeld, nil, true},
		"failed": {graphsync.ClaimFailed, errors.New("sync: unreachable"), true},
		"lost":   {graphsync.ClaimLost, errors.New("held by al@desk"), false},
	} {
		refereed(t, c.out, c.err)
		h, err := Claim(b)
		if h != nil || err == nil || errors.Is(err, ErrClaimSkipped) != c.skip {
			t.Errorf("%s: %v %v (skip want %v)", name, h, err, c.skip)
		}
		if liveness.Alive([]string{b.ID})[b.ID] {
			t.Errorf("%s: the per-effort hold leaked", name)
		}
	}
	if local() != 0 {
		t.Error("no refereed outcome but NoRemote may take bd's local CAS")
	}

	refereed(t, graphsync.ClaimWon, nil)
	h, err := Claim(b)
	if err != nil || h == nil {
		t.Fatalf("won: %v %v", h, err)
	}
	h.Release()
	if local() != 0 {
		t.Error("a won refereed claim is not claimed again locally")
	}

	refereed(t, graphsync.ClaimNoRemote, graphsync.ErrNoRemote)
	h, err = Claim(b)
	if err != nil || local() != 1 {
		t.Fatalf("no remote: %v local CAS %d", err, local())
	}
	h.Release()

	refereed(t, graphsync.ClaimNoRemote, fmt.Errorf("%w (no location record)", graphsync.ErrRefused))
	// The fake already holds the bead from the no-remote claim, so bd's CAS refuses
	// the second one; what matters is that a refused sync reached it.
	if h, _ = Claim(b); h != nil {
		h.Release()
	}
	if local() != 2 {
		t.Fatalf("a refused graph's claim must reach bd.Claim: local CAS %d", local())
	}
}
