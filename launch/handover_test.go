package launch

import (
	"errors"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/graphsync"
	"jayulabs.org/mugicrew/peerliveness"
)

// handoverRefusal reloads the Graph only when the handover Lost the race; every other
// refusal leaves the snapshot alone, and the Held line carries the lock wait through the TUI door.
func TestHandoverRefusalFlagsReloadOnLostOnly(t *testing.T) {
	now := time.Now()
	peers := map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: now.Add(-3 * time.Minute)}}
	b := bd.Bead{ID: "er", Status: "in_progress", Assignee: "alice@desk", Started: now.Add(-time.Hour), Created: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	for _, c := range []struct {
		out        graphsync.HandoverOutcome
		reload     bool
		wantInLine string
	}{
		{graphsync.HandoverLost, true, "lost the race"},
		{graphsync.HandoverHeld, false, "held sync.lock for 60 s"},
		{graphsync.HandoverNoRemote, false, "no sync remote"},
		{graphsync.HandoverFailed, false, "could not referee"},
	} {
		io := IO{
			ReadPeers: func() (map[string]peerliveness.Record, error) { return peers, nil },
			Handover: func(bd.Bead, string) (graphsync.HandoverOutcome, error) {
				return c.out, errors.New("boom")
			},
		}
		o := handoverRefusal(io, b)
		if o == nil || !o.Refused || o.Reload != c.reload || !strings.Contains(o.Err.Error(), c.wantInLine) {
			t.Errorf("outcome %v: got %+v, want refused, reload %v, line containing %q", c.out, o, c.reload, c.wantInLine)
		}
	}
}
