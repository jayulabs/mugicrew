package jinbe

import (
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/git"
)

func pushRollback(t *testing.T, extra func(*rollbackRec)) *rollbackRec {
	t.Helper()
	r := &rollbackRec{target: "ws-cp", targetSt: "closed", onMain: true, body: "main broke because …"}
	r.push = true
	stubRollbackSeams(t, r)
	r.gated = true
	if extra != nil {
		extra(r)
	}
	return r
}

// Under push a Rollback tick fetches, then takes the push leg for its revert (never the
// local or MR leg), and its successor is cut at the revert sha.
func TestRollbackPushFetchesAndRevertsThroughThePushLeg(t *testing.T) {
	r := pushRollback(t, nil)
	if err := reconcileRollback(r.rollback()); err != nil {
		t.Fatal(err)
	}
	if r.pushFetches != 1 || r.pushReverts != 1 || r.built != 0 || len(r.pushes) != 0 {
		t.Errorf("fetches %d pushReverts %d built %d mrPushes %v", r.pushFetches, r.pushReverts, r.built, r.pushes)
	}
	assertHandedOff(t, r)
	if tip := r.branches["checkpoint/"+r.succ()]; tip != "seedsha" {
		t.Errorf("successor tip %q, want cut at the revert and seeded", tip)
	}
}

func rollbackNoAnswerEvents(evs []eventlogtest.Event) int {
	n := 0
	for _, e := range evs {
		if e.Name == "land.no_answer" {
			n++
		}
	}
	return n
}

// A remote that gives no answer, at the fetch or at the push, or a push killed at its
// deadline, waits quietly: nil every tick, one land.no_answer and one marker line, no
// revert handed off; the first tick that gets an answer drops the line and finishes.
func TestRollbackPushNoAnswerWaitsQuietly(t *testing.T) {
	na := &git.RemoteNoAnswer{Remote: "origin", Stage: "push", Stderr: "fatal: unable to access"}
	for name, set := range map[string]func(*rollbackRec){
		"fetch": func(r *rollbackRec) {
			r.pushFetchErr = &git.RemoteNoAnswer{Remote: "origin", Stage: "fetch", Stderr: "x"}
		},
		"push":    func(r *rollbackRec) { r.revertErr = na },
		"unknown": func(r *rollbackRec) { r.revertErr = &git.PushUnknown{Remote: "origin", Stderr: "killed"} },
	} {
		t.Run(name, func(t *testing.T) {
			evs := eventlogtest.Capture(t)
			r := pushRollback(t, set)
			for i := 0; i < 5; i++ {
				if err := reconcileRollback(r.rollback()); err != nil {
					t.Fatalf("tick %d: %v", i, err)
				}
			}
			if ok, _ := r.rbClosed(); ok || len(r.successors()) != 0 {
				t.Errorf("the waiting Rollback closed or handed off")
			}
			if loud := loudEvents(*evs); !slices.Equal(loud, []string{"land.no_answer"}) {
				t.Errorf("warn/error events %v, want only one land.no_answer", loud)
			}
			if n := rollbackNoAnswerEvents(*evs); n != 1 || strings.Count(r.rbBody(), "No answer: logged") != 1 {
				t.Errorf("%d land.no_answer events, body %q; want one each", n, r.rbBody())
			}
			r.pushFetchErr, r.revertErr = nil, nil
			if err := reconcileRollback(r.rollback()); err != nil {
				t.Fatal(err)
			}
			ok, reason := r.rbClosed()
			if !ok || !strings.HasPrefix(reason, "handed off") || r.reverts != 1 || len(r.successors()) != 1 {
				t.Errorf("closed %v %q reverts %d successors %d, want one revert handed off", ok, reason, r.reverts, len(r.successors()))
			}
			if strings.Contains(r.rbBody(), "No answer") || strings.Contains(r.builds()[0].Description, "No answer") {
				t.Errorf("body %q / Build %q keep the line after an answer", r.rbBody(), r.builds()[0].Description)
			}
		})
	}
}

// A push the remote refuses holds the Rollback on a Push refused: <remote> Errand carrying
// the remote's reason; the Rollback stays open and a second tick files no second hold.
func TestRollbackPushRefusedHoldsTheRollback(t *testing.T) {
	r := pushRollback(t, func(r *rollbackRec) { r.revertErr = refusedPush() })
	for i := 0; i < 2; i++ {
		if err := reconcileRollback(r.rollback()); err != nil {
			t.Fatal(err)
		}
	}
	if ok, _ := r.rbClosed(); ok {
		t.Error("a refused Rollback closed")
	}
	holds := r.holds()
	if len(holds) != 1 {
		t.Fatalf("holds %v, want one", holds)
	}
	for _, want := range []string{"Push refused: origin\n", "pre-receive hook declined", "hook said no"} {
		if !strings.Contains(holds[0].Description, want) {
			t.Errorf("hold body %q lacks %q", holds[0].Description, want)
		}
	}
	if k, ok := holdKeyLine(holds[0].Description); !ok || k.variant != keyPushRefused {
		t.Errorf("key %v ok %v", k, ok)
	}
	if slices.Contains(holds[0].DiscoveredFrom, "ws-rb") {
		t.Errorf("discovered-from %v names the Rollback itself", holds[0].DiscoveredFrom)
	}
}

// Under local the Rollback's revert stays the local leg: no fetch, no push leg.
func TestRollbackLocalIgnoresPushLeg(t *testing.T) {
	r := &rollbackRec{target: "ws-cp", targetSt: "closed", onMain: true}
	stubRollbackSeams(t, r)
	if err := reconcileRollback(r.rollback()); err != nil {
		t.Fatal(err)
	}
	if r.pushFetches != 0 || r.pushReverts != 0 || len(r.reverted) != 1 {
		t.Errorf("fetches %d pushReverts %d reverted %v", r.pushFetches, r.pushReverts, r.reverted)
	}
}
