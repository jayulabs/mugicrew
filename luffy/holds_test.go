package luffy

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/registry"
)

func unreadErr() error {
	return fmt.Errorf("bd: read Bead Graph root (check): %w: %w", git.ErrGraphRootUnread, errors.New("dolt down"))
}

func graphUnreadCount(evs []eventlogtest.Event) (n int) {
	for _, e := range evs {
		if e.Name == "approval.graph_unread" {
			n++
		}
	}
	return n
}

// An AFK Approval whose MR open hits the unreadable root holds: nil, still open, no close,
// no fallback label, logged once per wait; the first run past the read drops the marker.
func TestRunApprovalHoldsOnUnreadableGraphRoot(t *testing.T) {
	r := &afkRun{body: afkPacket(afkPin, afkLine), out: "Approved: x"}
	stubAFK(t, r)
	evs := eventlogtest.Capture(t)
	swap(t, &git.LandStrategyName, func() (string, error) { return git.LandStrategyGitlab, nil })
	swap(t, &ApprovalMR.Open, func(bd.Bead, bd.Bead, bool) error { return unreadErr() })
	for i := 0; i < 2; i++ {
		if err := runAFK(r); err != nil {
			t.Fatalf("run %d: err = %v, want nil hold", i, err)
		}
		r.body = r.f.Bead("ws-appr").Description // the next session keeps the marker line in the body it rewrites
	}
	b := r.f.Bead("ws-appr")
	if !b.Open() || len(r.closes) != 0 || b.HasLabel(registry.AutoApproveFailedLabel) {
		t.Errorf("status %q closes %v labels %v, want open, no close, no fallback", b.Status, r.closes, b.Labels)
	}
	if n := graphUnreadCount(*evs); n != 1 || strings.Count(b.Description, bd.GraphUnreadLine) != 1 {
		t.Errorf("events %d, marker lines %d, want one each", n, strings.Count(b.Description, bd.GraphUnreadLine))
	}
	// the root reads again: the run goes through and the marker is dropped before the close
	r.f.Mutate("ws-appr", func(b *bd.Bead) { b.Description += "\n" + bd.GraphUnreadLine + "\n" })
	swap(t, &ApprovalMR.Open, func(bd.Bead, bd.Bead, bool) error { return errors.New("forge down") })
	if err := runAFK(r); err == nil {
		t.Fatal("a non-sentinel failure must still fail")
	}
	if strings.Contains(r.f.Bead("ws-appr").Description, bd.GraphUnreadLine) {
		t.Error("marker kept after a run past the read")
	}
}

// The re-approval arm (the un-drafted MR) holds the same way.
func TestReapprovalHoldsOnUnreadableGraphRoot(t *testing.T) {
	r := &afkRun{body: afkPacket(afkPin, ""), out: "Approved: x"}
	stubAFK(t, r)
	swap(t, &git.LandStrategyName, func() (string, error) { return git.LandStrategyGitlab, nil })
	swap(t, &ResolveApproval, fakeDecision(AutoApprove{Source: "default"}))
	swap(t, &ApprovalMR.Draft, func(bd.Bead) (bool, bool, error) { return false, false, unreadErr() })
	if err := runAFK(r); err != nil || !r.f.Bead("ws-appr").Open() {
		t.Errorf("err %v, want nil with the Approval open", err)
	}
}

// The HITL fallback's open keeps failing on the sentinel, and its error names the route.
func TestOpenFallbackMRNamesTheRootReadRoute(t *testing.T) {
	swap(t, &git.LandStrategyName, func() (string, error) { return git.LandStrategyGitlab, nil })
	bdtest.New(t, bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "open"},
		bd.Bead{ID: "ws-appr", Kind: contract.KindApproval, Status: "open", Parent: "ws-cp",
			Labels: []string{registry.AutoApproveFailedLabel}, Description: afkPacket(afkPin, "")})
	swap(t, &ApprovalMR.Open, func(bd.Bead, bd.Bead, bool) error { return unreadErr() })
	err := OpenFallbackMR("ws-appr")
	if !errors.Is(err, git.ErrGraphRootUnread) || !strings.Contains(err.Error(), "Bead Graph root (check)") {
		t.Errorf("err = %v, want the sentinel naming its (check) route", err)
	}
}
