package jinbe

import (
	"errors"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/forge"
	"jayulabs.org/mugicrew/git"
)

// mrStatusTick is one reconcile of a gitlab Landing whose body is body (Checked: already at
// the fetched base, so the trial writes nothing); it returns the Landing's body after the
// tick, read off the seeded graph, whether the tick changed it, and the error.
func mrStatusTick(t *testing.T, mr forge.MR, body string, r *jinbeSeamRec) (after string, wrote bool, err error) {
	t.Helper()
	r.head, r.landErr, r.mr = "cafef00d", &git.LandPending{MR: 7}, &mr
	l := openLanding("cafef00d")
	l.Description += "\nMR: !7\nChecked: forgesha\n" + body
	g := seedLandingRig(t, r, l, openCheckpoint())
	err = reconcileLanding(g.Bead("ws-land"))
	after = g.Bead("ws-land").Description
	return after, after != l.Description, err
}

func TestMRStatusRecordedOnceAndReplaced(t *testing.T) {
	after, wrote, err := mrStatusTick(t, forge.MR{IID: 7, State: "opened", DetailedMergeStatus: "need_rebase"}, "", &jinbeSeamRec{})
	if err != nil {
		t.Fatal(err)
	}
	if !wrote || strings.Count(after, "MR status:") != 1 || !strings.Contains(after, "\nMR status: need_rebase\n") {
		t.Fatalf("body = %q, want one MR status: need_rebase", after)
	}
	if _, wrote, _ := mrStatusTick(t, forge.MR{IID: 7, State: "opened", DetailedMergeStatus: "need_rebase"}, "MR status: need_rebase\n", &jinbeSeamRec{}); wrote {
		t.Error("an unchanged status wrote the body")
	}
	after, wrote, _ = mrStatusTick(t, forge.MR{IID: 7, State: "opened", DetailedMergeStatus: "mergeable"}, "MR status: need_rebase\n", &jinbeSeamRec{})
	if !wrote || strings.Count(after, "MR status:") != 1 || !strings.Contains(after, "MR status: mergeable") {
		t.Errorf("change left %q, want the line replaced", after)
	}
}

func TestMRStatusTransientsAndLockedWriteNothing(t *testing.T) {
	for _, st := range []string{"unchecked", "checking", "preparing", "approvals_syncing", ""} {
		if after, wrote, _ := mrStatusTick(t, forge.MR{IID: 7, State: "opened", DetailedMergeStatus: st}, "MR status: need_rebase\n", &jinbeSeamRec{}); wrote {
			t.Errorf("%q wrote %q", st, after)
		}
	}
	if after, wrote, _ := mrStatusTick(t, forge.MR{IID: 7, State: "locked", DetailedMergeStatus: "mergeable"}, "", &jinbeSeamRec{}); wrote {
		t.Errorf("locked wrote %q", after)
	}
}

func TestMRStatusPendingPipelineExitsStillRecord(t *testing.T) {
	for name, c := range map[string]struct {
		pl   *forge.Pipeline
		body string
	}{
		"held":    {&forge.Pipeline{ID: 42, Status: "failed", UpdatedAt: "t1"}, "Retried: pipeline 42\nHeld: pipeline 42 t1\n"},
		"stalled": {&forge.Pipeline{ID: 42, Status: "failed", SHA: "old"}, ""},
	} {
		mr := forge.MR{IID: 7, State: "opened", SHA: "new", DetailedMergeStatus: "ci_still_running", HeadPipeline: c.pl}
		after, _, err := mrStatusTick(t, mr, c.body, &jinbeSeamRec{})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(after, "\nMR status: ci_still_running\n") {
			t.Errorf("%s: body %q, want one MR status:", name, after)
		}
	}
}

func TestMRStatusNotWrittenWhenTheTickClosesTheLanding(t *testing.T) {
	for name, mr := range map[string]forge.MR{
		"conflict": {IID: 7, State: "opened", HasConflicts: true, DetailedMergeStatus: "need_rebase"},
		"closed":   {IID: 7, State: "closed", DetailedMergeStatus: "need_rebase"},
	} {
		if after, wrote, _ := mrStatusTick(t, mr, "", &jinbeSeamRec{}); wrote {
			t.Errorf("%s: wrote %q", name, after)
		}
	}
	if after, wrote, _ := mrStatusTick(t, forge.MR{IID: 7, State: "merged", DetailedMergeStatus: "mergeable"}, "", &jinbeSeamRec{trailerLanded: true}); wrote {
		t.Errorf("merged: wrote %q", after)
	}
}

func TestMRStatusWriteFailureDoesNotFailTheTick(t *testing.T) {
	r := &jinbeSeamRec{}
	r.head, r.landErr, r.mr = "cafef00d", &git.LandPending{MR: 7}, &forge.MR{IID: 7, State: "opened", DetailedMergeStatus: "mergeable"}
	l := openLanding("cafef00d")
	l.Description += "\nMR: !7\nChecked: forgesha\n"
	g := seedLandingRig(t, r, l, openCheckpoint())
	g.FailOn("SetField", "ws-land", errors.New("bd down"))
	if err := reconcileLanding(g.Bead("ws-land")); err != nil || len(r.descAsserts) != 1 {
		t.Errorf("err %v asserts %v, want nil and the description assert run", err, r.descAsserts)
	}
}

func TestRecordedMRIgnoresMRStatus(t *testing.T) {
	if got := git.RecordedMR("Commit: x\nMR status: need_rebase\nMR: !7\n"); got != 7 {
		t.Errorf("RecordedMR = %d, want 7", got)
	}
}
