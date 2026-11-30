package jinbe

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/forge"
	"jayulabs.org/mugicrew/git"
)

// pendingRevert is a gitlab Rollback whose revert is pinned, pushed and open as !9.
func pendingRevert(mr forge.MR) *rollbackRec {
	r := gitlabRollback()
	r.body += "\nCommit: pinsha\nMR: !9\nChecked: forgesha\n"
	mr.IID = 9
	r.mr = &mr
	return r
}

func tick(t *testing.T, r *rollbackRec) {
	t.Helper()
	if err := reconcileRollback(r.rollback()); err != nil {
		t.Fatal(err)
	}
}

func eventNamed(evs []eventlogtest.Event, name string) eventlogtest.Event {
	for _, e := range evs {
		if e.Name == name {
			return e
		}
	}
	return eventlogtest.Event{}
}

func TestRevertMergedWithoutTrailerHoldsOnAErrand(t *testing.T) {
	r := pendingRevert(forge.MR{State: "merged", MergeCommitSHA: "m1"})
	stubRollbackSeams(t, r)
	if err := reconcileRollback(r.rollback()); err == nil {
		t.Fatal("want the tick to fail while the trailer is missing")
	}
	holds := r.holds()
	if len(holds) != 1 || !strings.Contains(holds[0].Description, "Merged MR: !9\n") || !strings.Contains(holds[0].Description, "Reverts-Checkpoint: ws-cp") {
		t.Fatalf("holds %+v, want one Errand blocking the Rollback naming the trailer", holds)
	}
	if len(holds[0].DiscoveredFrom) != 0 {
		t.Errorf("raisers %q, want none for the revert MR's trailerless hold", holds[0].DiscoveredFrom)
	}
	if rbDone(r) || r.fetches != 2 {
		t.Errorf("closed %v fetches %d, want an open Rollback after a second fetch", rbDone(r), r.fetches)
	}
}

func TestRevertHumanCloseAbandons(t *testing.T) {
	r := pendingRevert(forge.MR{State: "closed"})
	stubRollbackSeams(t, r)
	evs := eventlogtest.Capture(t)
	tick(t, r)
	if _, reason := r.rbClosed(); reason != "abandoned: revert MR closed" || len(r.successors()) != 0 {
		t.Errorf("reason %q successors %v, want abandoned with no successor", reason, r.successors())
	}
	if e := eventNamed(*evs, "revert.closed"); e.Attrs["mr"] != 9 {
		t.Errorf("revert.closed = %v, want mr=9", e)
	}
}

func TestRevertCloseAfterSuccessorResumesFixForward(t *testing.T) {
	r := pendingRevert(forge.MR{State: "closed"})
	pin := git.ConflictPin(&git.RevertConflict{Base: "forgesha", Paths: []string{"a.go"}})
	r.preSucc = &pin
	stubRollbackSeams(t, r)
	tick(t, r)
	if _, reason := r.rbClosed(); reason != bd.FixForwardCloseReason("ws-new") {
		t.Errorf("close reason %q, want the fix-forward close, not an abandon", reason)
	}
}

func TestRevertCleanRebuildRepinsAndForcePushes(t *testing.T) {
	r := pendingRevert(forge.MR{State: "opened", HasConflicts: true})
	r.body = strings.Replace(r.body, "Checked: forgesha", "Checked: oldbase", 1) // pin built on an older main
	stubRollbackSeams(t, r)
	revertOnto = func(string, string, string) (string, error) { return "newsha", nil }
	evs := eventlogtest.Capture(t)
	tick(t, r)
	if want := []string{"ws-rb Reverts-Checkpoint: ws-cp newsha"}; !slices.Equal(r.pushes, want) {
		t.Errorf("pushes = %q, want %q", r.pushes, want)
	}
	if body := r.rbBody(); !strings.Contains(body, "Commit: newsha") || strings.Contains(body, "Commit: pinsha") {
		t.Errorf("body = %q, want the pin replaced", body)
	}
	if e := eventNamed(*evs, "revert.rebuilt"); e.Attrs["mr"] != 9 || e.Attrs["old"] != "pinsha" || e.Attrs["new"] != "newsha" {
		t.Errorf("revert.rebuilt = %v", e)
	}
	if rbDone(r) || len(r.successors()) != 0 {
		t.Errorf("closed %v successors %v, want the Rollback pending", rbDone(r), r.successors())
	}
}

// A lingering Forge flag on a pin already built on the fetched main is pending, not a
// rebuild: no new SHA, no push, however many ticks.
func TestRevertLingeringFlagOnCurrentPinDoesNotRebuild(t *testing.T) {
	for name, mr := range map[string]forge.MR{
		"has_conflicts": {State: "opened", HasConflicts: true},
		"merge_error":   {State: "opened", MergeError: "boom"},
	} {
		t.Run(name, func(t *testing.T) {
			r := pendingRevert(mr)
			stubRollbackSeams(t, r)
			revertOnto = func(string, string, string) (string, error) { return "newsha", nil }
			evs := eventlogtest.Capture(t)
			tick(t, r)
			tick(t, r)
			if len(r.pushes) != 0 || strings.Contains(r.rbBody(), "newsha") || rbDone(r) || len(r.successors()) != 0 {
				t.Errorf("pushes %v body %q, want no rebuild", r.pushes, r.rbBody())
			}
			if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"revert.pending", "revert.pending"}) {
				t.Errorf("events = %v", got)
			}
		})
	}
}

func TestRevertConflictedRebuildFixesForwardThenClosesMR(t *testing.T) {
	for name, mr := range map[string]forge.MR{
		"forge has_conflicts": {State: "opened", HasConflicts: true},
		"merge_error":         {State: "opened", MergeError: "boom"},
	} {
		t.Run(name, func(t *testing.T) {
			r := pendingRevert(mr)
			stubRollbackSeams(t, r)
			revertOnto = func(string, string, string) (string, error) {
				return "", &git.RevertConflict{Base: "forgesha", Paths: []string{"a.go"}}
			}
			evs := eventlogtest.Capture(t)
			tick(t, r)
			if r.branches["checkpoint/"+r.succ()] != "forgesha" || r.seeds != 0 {
				t.Errorf("branches %v seeds %d, want the successor cut at the fetched main unseeded", r.branches, r.seeds)
			}
			if !slices.Equal(r.mrClosed, []int{9}) || !slices.Equal(r.closedAtSet, []string{"1"}) {
				t.Errorf("MR closes %v with %v successors, want !9 closed after the successor", r.mrClosed, r.closedAtSet)
			}
			if _, reason := r.rbClosed(); reason != bd.FixForwardCloseReason(r.succ()) {
				t.Errorf("close reason %q", reason)
			}
			if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"revert.conflict", "handoff.done", "revert.mr_closed"}) {
				t.Errorf("events = %v", got)
			}
			if e := eventNamed(*evs, "revert.conflict"); e.Attrs["paths"] != "a.go" || e.Attrs["mr"] != 9 {
				t.Errorf("revert.conflict = %v, want paths and mr", e)
			}
		})
	}
}

// A moved main with no Forge conflict flag is tried locally: a conflict fixes forward, a
// clean trial records the base and touches nothing.
func TestRevertMovedMainTrial(t *testing.T) {
	moved := func() *rollbackRec {
		r := pendingRevert(forge.MR{State: "opened"})
		r.body = strings.Replace(r.body, "Checked: forgesha", "Checked: oldbase", 1)
		return r
	}
	r := moved()
	stubRollbackSeams(t, r)
	revertOnto = func(string, string, string) (string, error) { return "", &git.RevertConflict{Base: "forgesha"} }
	tick(t, r)
	if _, reason := r.rbClosed(); reason != bd.FixForwardCloseReason(r.succ()) {
		t.Errorf("close reason %q, want a fix-forward", reason)
	}
	r = moved()
	stubRollbackSeams(t, r)
	tick(t, r)
	if len(r.pushes) != 0 || !strings.Contains(r.rbBody(), "Checked: forgesha") || rbDone(r) {
		t.Errorf("pushes %v body %q closed %v, want a clean trial to record the base only", r.pushes, r.rbBody(), rbDone(r))
	}
}

func TestRevertRedPipelineRetriesOnceThenHolds(t *testing.T) {
	for _, infra := range []bool{false, true} {
		reason := "script_failure"
		if infra {
			reason = "runner_system_failure"
		}
		r := pendingRevert(forge.MR{State: "opened", SHA: "pinsha", HeadPipeline: &forge.Pipeline{ID: 42, Status: "failed", SHA: "pinsha", WebURL: "https://gl/p/42", UpdatedAt: "t1"}})
		r.jobs = []forge.Job{{ID: 5, Name: "test", FailureReason: reason}}
		stubRollbackSeams(t, r)
		evs := eventlogtest.Capture(t)
		tick(t, r) // retry
		if !slices.Equal(r.retries, []int{42}) || !strings.Contains(r.rbBody(), "Retried: pipeline 42") || len(r.holds()) != 0 {
			t.Fatalf("retries %v body %q holds %v, want one retry recorded", r.retries, r.rbBody(), r.holds())
		}
		tick(t, r) // failed again: hold
		tick(t, r) // held: nothing new
		holds := r.holds()
		if !slices.Equal(r.retries, []int{42}) || len(holds) != 1 || !strings.Contains(holds[0].Description, "Pipeline: 42\n") {
			t.Fatalf("infra=%v retries %v holds %+v, want one retry and one Errand", infra, r.retries, holds)
		}
		if len(holds[0].DiscoveredFrom) != 0 {
			t.Errorf("raisers %q, want none for a Rollback's revert-pipeline hold", holds[0].DiscoveredFrom)
		}
		if d := holds[0].Description; !strings.Contains(d, "https://gl/p/42") || !strings.Contains(d, "tail of job 5") {
			t.Errorf("errand body = %q, want the URL and the job tail", d)
		}
		if e := eventNamed(*evs, "revert.pipeline_failed"); e.Attrs["infra"] != infra || e.Attrs["pipeline"] != 42 || e.Attrs["mr"] != 9 || e.Attrs["errand"] != holds[0].ID {
			t.Errorf("revert.pipeline_failed = %v", e)
		}
		if body := r.rbBody(); !strings.Contains(body, "Held: pipeline 42 t1") {
			t.Errorf("body = %q, want the Held: line", body)
		}
		if e := eventNamed(*evs, "revert.retried"); e.Attrs["pipeline"] != 42 || e.Attrs["mr"] != 9 {
			t.Errorf("revert.retried = %v", e)
		}
		if rbDone(r) {
			t.Error("want the Rollback held open")
		}
	}
}

// A held Rollback hands off once the merge shows, and abandons when the MR is closed.
func TestRevertHeldRollbackResolves(t *testing.T) {
	held := func() *rollbackRec {
		r := pendingRevert(forge.MR{State: "opened"})
		r.body += "Retried: pipeline 42\nHeld: pipeline 42 t1\n"
		return r
	}
	r := held()
	r.trailerLanded, r.mergedAt = true, "msha"
	r.mr.State, r.mr.MergeCommitSHA = "merged", "mergesha"
	stubRollbackSeams(t, r)
	tick(t, r)
	if _, reason := r.rbClosed(); len(r.successors()) != 1 || reason != bd.HandedOffReason(r.succ()) {
		t.Errorf("successors %v reason %q, want a handoff", r.successors(), reason)
	}
	r = held()
	r.mr.State = "closed"
	stubRollbackSeams(t, r)
	tick(t, r)
	if _, reason := r.rbClosed(); reason != "abandoned: revert MR closed" {
		t.Errorf("close reason %q, want abandoned", reason)
	}
}

// A first build that conflicts has no MR to rebuild: it fixes forward like a rebuild would.
func TestRevertFirstBuildConflictFixesForward(t *testing.T) {
	r := gitlabRollback()
	stubRollbackSeams(t, r)
	revertOnto = func(string, string, string) (string, error) {
		return "", &git.RevertConflict{Base: "forgesha", Paths: []string{"a.go"}}
	}
	evs := eventlogtest.Capture(t)
	tick(t, r)
	if r.branches["checkpoint/"+r.succ()] != "forgesha" || r.seeds != 0 {
		t.Errorf("branches %v seeds %d, want the successor cut at the fetched main unseeded", r.branches, r.seeds)
	}
	if _, reason := r.rbClosed(); reason != bd.FixForwardCloseReason(r.succ()) {
		t.Errorf("close reason %q", reason)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"revert.conflict", "handoff.done"}) {
		t.Errorf("events = %v", got)
	}
	if len(r.pushes) != 0 || len(r.mrClosed) != 0 {
		t.Errorf("pushes %v mrClosed %v, want none", r.pushes, r.mrClosed)
	}
}

// A human closing the revert MR mid-rebuild makes the push open a second MR: that one is
// closed and the Rollback keeps the old MR:, so the next tick abandons with none open.
func TestRevertRebuildOpeningFreshMRClosesItAndAbandonsNextTick(t *testing.T) {
	r := pendingRevert(forge.MR{State: "opened", HasConflicts: true})
	r.body = strings.Replace(r.body, "Checked: forgesha", "Checked: oldbase", 1)
	stubRollbackSeams(t, r)
	revertOnto = func(string, string, string) (string, error) { return "newsha", nil }
	pushRevertMR = func(git.Repo, string, string, string) (*git.LandPending, error) {
		return &git.LandPending{MR: 12, Pushed: true, Opened: true}, nil
	}
	evs := eventlogtest.Capture(t)
	tick(t, r)
	if !slices.Equal(r.mrClosed, []int{12}) || !strings.Contains(r.rbBody(), "MR: !9") {
		t.Errorf("closed %v body %q, want the fresh !12 closed and MR: !9 kept", r.mrClosed, r.rbBody())
	}
	if e := eventNamed(*evs, "revert.mr_closed"); e.Attrs["mr"] != 12 {
		t.Errorf("revert.mr_closed = %v, want mr=12", e)
	}
	r.mr.State = "closed"
	tick(t, r)
	if _, reason := r.rbClosed(); reason != "abandoned: revert MR closed" {
		t.Errorf("close reason %q, want abandoned", reason)
	}
}

// A rebuild whose push failed after re-pinning leaves Commit: ahead of the MR head, with
// Checked: already on the fetched main: the next tick pushes the pin, it does not rebuild.
func TestRevertUnpushedPinIsPushedToTheSameMR(t *testing.T) {
	r := pendingRevert(forge.MR{State: "opened", HasConflicts: true, SHA: "pinsha"})
	r.body = strings.Replace(r.body, "Commit: pinsha", "Commit: newsha\nRebuilt-from: pinsha", 1)
	stubRollbackSeams(t, r)
	tick(t, r)
	if want := []string{"ws-rb Reverts-Checkpoint: ws-cp newsha"}; !slices.Equal(r.pushes, want) {
		t.Errorf("pushes = %q, want %q", r.pushes, want)
	}
	if strings.Contains(r.rbBody(), "Commit: pinsha") || len(r.mrClosed) != 0 {
		t.Errorf("body %q closed %v, want no rebuild", r.rbBody(), r.mrClosed)
	}
}

// A human's Forge-side Rebase moves the MR head off the pin; that is not a stranded push
// (ADR 0189): the pending tick neither pushes nor rebuilds.
func TestRevertForgeRebaseStaysPending(t *testing.T) {
	r := pendingRevert(forge.MR{State: "opened", SHA: "rebasedsha"})
	stubRollbackSeams(t, r)
	evs := eventlogtest.Capture(t)
	tick(t, r)
	if len(r.pushes) != 0 || len(r.mrClosed) != 0 || !strings.Contains(r.rbBody(), "Commit: pinsha") {
		t.Errorf("pushes %v closed %v body %q, want none", r.pushes, r.mrClosed, r.rbBody())
	}
	if eventNamed(*evs, "revert.pending").Name == "" {
		t.Errorf("events = %v, want revert.pending", eventlogtest.Names(*evs))
	}
}

// handedOffAt runs one tick of a gitlab Rollback whose trailer is on main at stamp, with the
// recorded revert MR as mr, and returns the sha handed to firstParent (the normalisation
// input), the sha revert.done logged and the tick's error.
func handedOffAt(t *testing.T, r *rollbackRec) (fpArg, done string, err error) {
	t.Helper()
	stubRollbackSeams(t, r)
	firstParent = func(x string) (string, error) {
		fpArg = x
		if x == "unreachable" {
			return "", errors.New("not on main")
		}
		return "m-of-" + x, nil
	}
	evs := eventlogtest.Capture(t)
	err = reconcileRollback(r.rollback())
	done, _ = eventNamed(*evs, "revert.done").Attrs["sha"].(string)
	return fpArg, done, err
}

func stampedRevert(mr *forge.MR) *rollbackRec {
	r := gitlabRollback()
	r.trailerLanded = true
	r.body += "\nCommit: pinsha\nMR: !9\n"
	r.mr = mr
	return r
}

// A hand-stamped trailer is not the merge: the successor is cut at the MR's merge, however
// many commits sit between the two, and revert.done logs it; the sha fallback is
// merge_commit_sha, squash_commit_sha, then sha.
func TestRevertHandoffKeysOnTheRecordedMRMerge(t *testing.T) {
	for name, tc := range map[string]struct {
		mr   forge.MR
		want string
	}{
		"merge commit":  {forge.MR{MergeCommitSHA: "mc", SquashCommitSHA: "sq", SHA: "head"}, "mc"},
		"squash commit": {forge.MR{SquashCommitSHA: "sq", SHA: "head"}, "sq"},
		"fast-forward":  {forge.MR{SHA: "head"}, "head"},
	} {
		t.Run(name, func(t *testing.T) {
			tc.mr.State = forge.StateMerged
			r := stampedRevert(&tc.mr)
			fp, done, err := handedOffAt(t, r)
			if err != nil {
				t.Fatal(err)
			}
			if fp != tc.want || done != "m-of-"+tc.want {
				t.Errorf("firstParent(%q) revert.done sha %q, want the MR's %q", fp, done, tc.want)
			}
			if r.branches["checkpoint/"+r.succ()] != "seedsha" || r.seeds != 1 || !rbDone(r) {
				t.Errorf("branches %v seeds %d closed %v, want a handoff", r.branches, r.seeds, rbDone(r))
			}
		})
	}
}

// A failed MR read, an MR with no sha, or a sha off main fails the tick: no successor, the
// Rollback stays open.
func TestRevertHandoffFailsLoudlyOnABadMRSha(t *testing.T) {
	for name, r := range map[string]*rollbackRec{
		"read error": func() *rollbackRec {
			r := stampedRevert(nil)
			r.mrErr = errors.New("503")
			return r
		}(),
		"all shas empty":  stampedRevert(&forge.MR{State: forge.StateMerged}),
		"sha not on main": stampedRevert(&forge.MR{State: forge.StateMerged, MergeCommitSHA: "unreachable"}),
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := handedOffAt(t, r)
			if err == nil {
				t.Fatal("tick succeeded, want an error")
			}
			if name == "all shas empty" && (!strings.Contains(err.Error(), "ws-rb") || !strings.Contains(err.Error(), "!9")) {
				t.Errorf("err = %v, want it to name the Rollback and the MR", err)
			}
			if len(r.successors()) != 0 || rbDone(r) || r.mrReads != 1 {
				t.Errorf("successors %d closed %v reads %d, want an open Rollback with one MR read", len(r.successors()), rbDone(r), r.mrReads)
			}
		})
	}
}

// No recorded MR: the trailer commit keys the handoff, with no Forge call.
func TestRevertHandoffWithoutAnMRKeysOnTheTrailerCommit(t *testing.T) {
	r := gitlabRollback()
	r.trailerLanded = true
	fp, _, err := handedOffAt(t, r)
	if err != nil {
		t.Fatal(err)
	}
	if fp != "mergedsha" || r.mrReads != 0 { // landedBase's fake answers the trailer commit, mergedsha
		t.Errorf("firstParent(%q) with %d MR reads, want the trailer commit and none", fp, r.mrReads)
	}
}

// A pinned fix-forward finishes at the conflict's base and never keys on the MR: its
// snapshot has no sha, which would fail the tick if the arm read one.
func TestRevertPinnedFixForwardNeverKeysOnTheMR(t *testing.T) {
	r := stampedRevert(&forge.MR{State: forge.StateMerged})
	pin := git.ConflictPin(&git.RevertConflict{Base: "forgesha", Paths: []string{"a.go"}})
	r.preSucc = &pin
	fp, _, err := handedOffAt(t, r)
	if err != nil {
		t.Fatal(err)
	}
	if fp != "" || !rbDone(r) {
		t.Errorf("firstParent(%q) closed %v, want no normalisation and the fix-forward close", fp, rbDone(r))
	}
}
