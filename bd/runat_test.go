package bd

import (
	"strings"
	"testing"
)

// RunAt is the seam a verb that must name its graph's dir uses: the bdtest seal and
// the PinGraph guard refuse it like any other bd exec.
func TestRunAtIsRefusedBySealAndPin(t *testing.T) {
	restore := Use(nil)
	_, err := RunAt("/g/.beads", "rename", "a", "b")
	restore()
	if err == nil || !strings.Contains(err.Error(), "sealed") {
		t.Errorf("RunAt while sealed = %v, want the seal's refusal", err)
	}
	t.Cleanup(PinGraph("/scratch/.beads"))
	if _, err := RunAt("/live/.beads", "recompute-blocked"); err == nil || !strings.Contains(err.Error(), "pinned") {
		t.Errorf("RunAt off the pinned graph = %v, want a refusal", err)
	}
}
