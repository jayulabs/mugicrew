package chopper

import (
	"slices"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/peerliveness"
)

// After a won release the follow-up deletes the Drafts and lifts the liftable pauses, and
// leaves the pauses that stay (Spec mc-wuaek.26 D3); it never touches the claim.
func TestAfterReleaseDeletesDraftsAndLiftsPauses(t *testing.T) {
	w := &world{bead: bd.Bead{ID: "mc-a", Kind: contract.KindSignal, Status: "open",
		Labels: []string{"paused:abandoned", "paused:manual"}}, drafts: []string{"mc-d1"}}
	stub(t, w)
	drafts, lifted, err := AfterRelease("mc-a")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(drafts, []string{"mc-d1"}) || !slices.Equal(lifted, []string{"abandoned"}) {
		t.Errorf("drafts %v lifted %v", drafts, lifted)
	}
	if ds, _ := bd.Drafts("mc-a"); len(ds) != 0 {
		t.Errorf("Drafts left: %v", bd.IDs(ds))
	}
	if b := w.now(); !slices.Equal(bd.PausedCauses(b), []string{"manual"}) {
		t.Errorf("pauses = %v, want only manual", bd.PausedCauses(b))
	}
}

func TestAfterReleaseWithNothingToDoIsQuiet(t *testing.T) {
	w := &world{bead: bd.Bead{ID: "mc-a", Kind: contract.KindLatch, Status: "open"}}
	stub(t, w)
	if d, l, err := AfterRelease("mc-a"); err != nil || len(d) != 0 || len(l) != 0 {
		t.Errorf("%v %v %v", d, l, err)
	}
}

// AssessRelease offers a Signal or Initiative that reads no session, naming the holder's
// Draft Chart and the published beads parented to a Draft; Live, Unknown and other kinds
// refuse; the same actor's claim or no sync remote is no business of the release (Spec D5).
func TestAssessRelease(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	held := func(kind contract.Kind) bd.Bead {
		return bd.Bead{ID: "mc-a", Kind: kind, Status: "in_progress", Assignee: "me@desk", Started: t0.Add(-time.Hour)}
	}
	rec := func(claims ...string) map[string]peerliveness.Record {
		return map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: t0.Add(-3 * time.Minute), Claims: claims}}
	}
	for _, c := range []struct {
		name   string
		remote bool
		bead   bd.Bead
		recs   map[string]peerliveness.Record
		nil_   bool
		offer  bool
		refuse string
	}{
		{"no session signal", true, held(contract.KindSignal), rec(), false, true, ""},
		{"no session initiative", true, held(contract.KindInitiative), rec(), false, true, ""},
		{"live", true, held(contract.KindSignal), rec("mc-a"), false, false, "live on desk, record 3m old"},
		{"unknown", true, held(contract.KindSignal), map[string]peerliveness.Record{}, false, false, "liveness unknown"},
		{"other kind", true, held(contract.KindErrand), rec(), false, false, "no session on desk, record 3m old); an errand claim"},
		{"no remote", false, held(contract.KindSignal), rec(), true, false, ""},
	} {
		w := &world{bead: c.bead, drafts: nil}
		stub(t, w)
		t.Cleanup(bd.PinSyncRemote(c.remote))
		set(t, &readPeers, func() (map[string]peerliveness.Record, error) { return c.recs, nil })
		set(t, &releaseNow, func() time.Time { return t0 })
		w.g.Seed(bdtest.Draft("mc-a", bd.Bead{ID: "mc-ch", Kind: contract.KindChart, Labels: []string{"device:desk"}}))
		w.g.Seed(bd.Bead{ID: "mc-kid", Kind: contract.KindBuild, Status: "open", Parent: "mc-ch"})
		w.g.Seed(bdtest.Draft("mc-a", bd.Bead{ID: "mc-other", Kind: contract.KindChart, Labels: []string{"device:laptop"}}))
		a, err := AssessRelease("mc-a")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if c.nil_ {
			if a != nil {
				t.Errorf("%s: assessed %+v, want nil", c.name, a)
			}
			continue
		}
		if a.Offer != c.offer || !strings.Contains(a.Refusal, c.refuse) {
			t.Errorf("%s: offer %v refusal %q", c.name, a.Offer, a.Refusal)
		}
		if c.offer {
			if !slices.Equal(a.Charts, []string{"chart/mc-ch on desk"}) || !slices.Equal(a.Lose, []string{"mc-kid"}) {
				t.Errorf("%s: charts %v lose %v", c.name, a.Charts, a.Lose)
			}
		}
	}
}
