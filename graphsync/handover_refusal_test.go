package graphsync

import (
	"errors"
	"testing"
)

func TestHandoverRefusalMapsEveryOutcome(t *testing.T) {
	cause := errors.New("boom")
	for _, c := range []struct {
		name string
		out  HandoverOutcome
		err  error
		want string
	}{
		{"won", HandoverWon, nil, ""},
		{"held", HandoverHeld, nil, "mc-x not taken over — another sync of this Device's graph held sync.lock for 60 s; try again"},
		{"lost", HandoverLost, cause, "mc-x not taken over — the handover lost the race to the sync remote: boom"},
		{"no remote", HandoverNoRemote, nil, "mc-x is claimed by dev/a — there is no sync remote to hand it over through"},
		{"failed", HandoverFailed, cause, "mc-x not taken over — the sync remote could not referee the handover: boom"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := HandoverRefusal(c.out, c.err, "mc-x", "dev/a")
			if c.want == "" {
				if err != nil {
					t.Fatalf("got %v, want nil", err)
				}
				return
			}
			if err == nil || err.Error() != c.want {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}
