package launch

import (
	"errors"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/graphsync"
	"jayulabs.org/mugicrew/hitlclaim"
)

func TestClaimRefusalLines(t *testing.T) {
	b := bd.Bead{ID: "b1"}
	cases := []struct {
		name   string
		out    graphsync.ClaimOutcome
		err    error
		hold   string
		want   string
		reload bool
	}{
		{"hold", graphsync.ClaimWon, nil, eventlog.SyncHoldConflictLine, eventlog.SyncHoldConflictLine, false},
		{"held lock", graphsync.ClaimHeld, nil, "", "held sync.lock for 60 s; try again", false},
		{"unreachable", graphsync.ClaimFailed, errors.New("dial refused"), "", "dial refused", false},
		{"lost", graphsync.ClaimLost, errors.New("cas"), "", "not launched", true},
	}
	for _, c := range cases {
		restore := hitlclaim.Pin(func(string) (graphsync.ClaimOutcome, error) { return c.out, c.err }, c.hold)
		msg := claimRefusal(IO{Claim: hitlclaim.Take}, b)
		restore()
		if msg == nil || !msg.Refused || msg.Reload != c.reload || !strings.Contains(msg.Err.Error(), c.want) {
			t.Fatalf("%s: %+v", c.name, msg)
		}
	}
	restore := hitlclaim.Pin(func(string) (graphsync.ClaimOutcome, error) { return graphsync.ClaimWon, nil }, "")
	defer restore()
	if msg := claimRefusal(IO{Claim: hitlclaim.Take}, b); msg != nil {
		t.Fatalf("won claim refused: %+v", msg)
	}
}
