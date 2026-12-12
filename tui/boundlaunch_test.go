package tui

import (
	"errors"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/launch"
	"jayulabs.org/mugicrew/session"
)

// recordCrew records the bead Launch is handed.
type recordCrew struct{ got *contract.Bead }

func (recordCrew) Run(contract.Ctx, contract.Bead) error { return nil }
func (c recordCrew) Launch(_ contract.Ctx, b contract.Bead) (contract.LaunchCommand, error) {
	*c.got = b
	return contract.AgentCommand{Argv: []string{"agent"}}, nil
}

// A bound Errand's launch cuts its tree first and hands Launch the path and sha; it
// neither reads as busy on the Checkpoint's branch nor is refused as holding it, and
// a launch that never reaches Start releases the cut tree.
func TestBoundErrandLaunchCutsTheTreeAndNeverHoldsTheBranch(t *testing.T) {
	m, _ := actModel(t)
	graph(t).Seed(bd.Bead{ID: "er", Kind: contract.KindErrand, Status: "open", Title: "Walk it", Labels: []string{"checkpoint:cp"}})
	var got contract.Bead
	m.crew["brook"] = recordCrew{&got}
	origPlace, origRelease := placeBound, releaseBound
	t.Cleanup(func() { placeBound, releaseBound = origPlace, origRelease })
	placeBound = func(b bd.Bead) (session.BoundTree, bool, error) {
		return session.BoundTree{Path: "/tmp/mugicrew-wt-x/wt", Sha: "abc123"}, true, nil
	}
	released := 0
	releaseBound = func(string) { released++ }

	msg := doneMsg(launch.SessionAfter(launchIO(), m.ctx, m.crew, bd.Bead{ID: "er", Kind: contract.KindErrand, Status: "open", Labels: []string{"checkpoint:cp"}}, false, nil))
	if msg.err != nil || msg.refused {
		t.Fatalf("launch = %+v, want it to start", msg)
	}
	if got.Tree != "/tmp/mugicrew-wt-x/wt" || got.Sha != "abc123" {
		t.Errorf("Launch got tree %q sha %q, want the cut tree and its sha", got.Tree, got.Sha)
	}
	if msg.branch != "" || msg.busy != nil {
		t.Errorf("launch reads branch %q busy %+v, want a reader of checkpoint/cp holding nothing", msg.branch, msg.busy)
	}
	if released != 1 {
		t.Errorf("releaseBound ran %d times, want 1 (a no-op once Start took the cut)", released)
	}
}

// An exited bound Errand's enter is a fresh launch, not a transcript resume: the old
// transcript's prompt names the tree that session's end removed and the sha it was cut
// at, so the session is dropped and the guide launched again with the new placement.
func TestExitedBoundErrandEnterRelaunchesWithTheNewPlacement(t *testing.T) {
	t.Cleanup(bd.PinActor("me"))
	m, calls := actModel(t)
	er := bd.Bead{ID: "er", Kind: contract.KindErrand, Status: "in_progress", Title: "Walk it", Labels: []string{"checkpoint:cp"}}
	graph(t).Seed(er)
	var got contract.Bead
	m.crew["brook"] = recordCrew{&got}
	m.ctx = harnessCtx{}
	seam(t, &placeBound, func(bd.Bead) (session.BoundTree, bool, error) {
		return session.BoundTree{Path: "/tmp/new-tree", Sha: "def456"}, true, nil
	})
	seam(t, &releaseBound, func(string) {})
	seam(t, &resumeSession, func(b bd.Bead, _ session.Info, _ contract.Harness) error {
		*calls = append(*calls, "resume "+b.ID)
		return nil
	})
	var started []string
	seam(t, &startSession, func(b bd.Bead, _ contract.AgentCommand) error { started = append(started, b.ID); return nil })
	m, _ = send(t, m, loadedMsg{beads: append(actionBeads(), er), live: map[string]bool{"live": true},
		sessions: map[string]session.Info{"er": {State: session.Exited, Session: "old", Worktree: "/tmp/old-tree"}}})
	m, cmd := send(t, selectBead(t, m, "er"), enterKey())
	settle(t, m, cmd)
	if has(*calls, "resume er") {
		t.Errorf("a bound Errand resumed its old transcript: %v", *calls)
	}
	if !has(*calls, "resetSession er") || has(*calls, "dropSession") || len(started) != 1 {
		t.Errorf("calls %v, started %v; want the exited session dropped and one fresh start", *calls, started)
	}
	if got.Tree != "/tmp/new-tree" || got.Sha != "def456" {
		t.Errorf("Launch got tree %q sha %q, want the new placement", got.Tree, got.Sha)
	}
}

// A refused relaunch of an exited bound Errand (its Checkpoint closed without landing)
// acts on nothing: the session, and so its raise Drafts, are untouched.
func TestExitedBoundErrandRefusedRelaunchKeepsSession(t *testing.T) {
	t.Cleanup(bd.PinActor("me"))
	m, calls := actModel(t)
	er := bd.Bead{ID: "er", Kind: contract.KindErrand, Status: "in_progress", Title: "Walk it", Labels: []string{"checkpoint:cp"}}
	graph(t).Seed(er)
	m.crew["brook"] = recordCrew{new(contract.Bead)}
	m.ctx = harnessCtx{}
	seam(t, &placeBound, func(bd.Bead) (session.BoundTree, bool, error) {
		return session.BoundTree{}, false, errors.New("checkpoint cp closed without landing")
	})
	seam(t, &releaseBound, func(string) {})
	var started []string
	seam(t, &startSession, func(b bd.Bead, _ contract.AgentCommand) error { started = append(started, b.ID); return nil })
	m, _ = send(t, m, loadedMsg{beads: append(actionBeads(), er), live: map[string]bool{"live": true},
		sessions: map[string]session.Info{"er": {State: session.Exited, Session: "old", Worktree: "/tmp/old-tree"}}})
	m, cmd := send(t, selectBead(t, m, "er"), enterKey())
	settle(t, m, cmd)
	if has(*calls, "resetSession") || has(*calls, "dropSession") || len(started) != 0 {
		t.Errorf("calls %v, started %v; want a refusal that touched nothing", *calls, started)
	}
}

// An exited bound Errand whose bead is closed has nothing left to walk: enter takes no
// claim and cuts no tree, but publishes the Drafts its guide wrote and drops the session
// without deleting them, whether or not its Checkpoint is still open.
func TestExitedClosedBoundErrandEnterPublishesItsDrafts(t *testing.T) {
	for name, place := range map[string]error{
		"open checkpoint":   nil,
		"closed checkpoint": errors.New("checkpoint cp closed without landing"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Cleanup(bd.PinActor("me"))
			m, calls := actModel(t)
			er := bd.Bead{ID: "er", Kind: contract.KindErrand, Status: "closed", Title: "Walk it", Labels: []string{"checkpoint:cp"}}
			graph(t).Seed(er)
			m.crew["brook"] = recordCrew{new(contract.Bead)}
			m.ctx = harnessCtx{}
			seam(t, &placeBound, func(bd.Bead) (session.BoundTree, bool, error) {
				t.Error("a tree was cut for a closed Errand")
				return session.BoundTree{}, false, place
			})
			seam(t, &releaseBound, func(string) {})
			seam(t, &publishDrafts, func(id string, _ []any) error { *calls = append(*calls, "publish "+id); return nil })
			var started []string
			seam(t, &startSession, func(b bd.Bead, _ contract.AgentCommand) error { started = append(started, b.ID); return nil })
			m, _ = send(t, m, loadedMsg{beads: append(actionBeads(), er), live: map[string]bool{"live": true},
				sessions: map[string]session.Info{"er": {State: session.Exited, Session: "old", Worktree: "/tmp/old-tree"}}})
			m, cmd := send(t, selectBead(t, m, "er"), enterKey())
			settle(t, m, cmd)
			if !has(*calls, "publish er") || !has(*calls, "resetSession er") || has(*calls, "dropSession") || len(started) != 0 {
				t.Errorf("calls %v, started %v; want the Drafts published, the session reset, nothing started", *calls, started)
			}
		})
	}
}

// A failed publish keeps the session: the Drafts stay for another enter.
func TestExitedClosedBoundErrandFailedPublishKeepsSession(t *testing.T) {
	t.Cleanup(bd.PinActor("me"))
	m, calls := actModel(t)
	er := bd.Bead{ID: "er", Kind: contract.KindErrand, Status: "closed", Title: "Walk it", Labels: []string{"checkpoint:cp"}}
	graph(t).Seed(er)
	m.ctx = harnessCtx{}
	seam(t, &publishDrafts, func(string, []any) error { return errors.New("boom") })
	m, _ = send(t, m, loadedMsg{beads: append(actionBeads(), er), live: map[string]bool{"live": true},
		sessions: map[string]session.Info{"er": {State: session.Exited, Session: "old"}}})
	m, cmd := send(t, selectBead(t, m, "er"), enterKey())
	settle(t, m, cmd)
	if has(*calls, "resetSession") {
		t.Errorf("calls %v; a failed publish must keep the session", *calls)
	}
}
