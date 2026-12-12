package loop

import (
	"context"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"jayulabs.org/mugicrew/liveness"
	"jayulabs.org/mugicrew/looplock"
	"jayulabs.org/mugicrew/registry"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"jayulabs.org/mugicrew/agentprofile"
	"jayulabs.org/mugicrew/approvalmode"
	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/bddirect"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/dispatch"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/graphsync"
	"jayulabs.org/mugicrew/history"
	"jayulabs.org/mugicrew/peerliveness"
	"jayulabs.org/mugicrew/session"
)

// The loop resolves its cwd to the repo root via git.RepoRoot (FR8/FR21), so the
// in-process leaf crew.Run inherits repo-root cwd regardless of the invocation
// dir — not just when a human launches mugicrew from the root. Asserted through
// the git.RepoRoot var seam: override it to a temp dir and confirm chdirRepoRoot
// lands the process there. EvalSymlinks makes /tmp-vs-realpath honest.
func TestChdirRepoRootUsesGitSeam(t *testing.T) {
	orig := git.RepoRoot
	cwd, _ := os.Getwd()
	defer func() { git.RepoRoot = orig; os.Chdir(cwd) }()

	root, _ := filepath.EvalSymlinks(t.TempDir())
	git.RepoRoot = func() (string, error) { return root, nil }
	if err := chdirRepoRoot(); err != nil {
		t.Fatalf("chdirRepoRoot: %v", err)
	}
	got, _ := os.Getwd()
	if got, _ = filepath.EvalSymlinks(got); got != root {
		t.Errorf("cwd = %q, want repo root %q from the git.RepoRoot seam", got, root)
	}
}

// The scope fence (spec §6.1/§6.3): only mode:afk registry leaves dispatch.
// HITL, unowned, container, and non-mugicrew kinds are not leaves.
func TestIsAFKLeafFencesToRegistry(t *testing.T) {
	cases := []struct {
		kind contract.Kind
		want bool
	}{
		{contract.KindResearch, true},      // afk leaf
		{contract.KindChartConflict, true}, // afk leaf since ADR 0080
		{contract.KindSpec, true},          // registered afk leaf — dispatched to Zoro (FR1)
		{contract.KindChart, false},        // afk but container, not a leaf
		{contract.KindSignal, false},       // hitl — the TUI owns it
		{contract.KindGrilling, false},     // hitl
		{contract.KindSurvey, false},       // hitl — the Chart's charting leaf, only a human launches it
		{contract.KindBuild, true},         // Franky's afk leaf — a candidate; the crew-lookup skip (no franky package yet) is dispatch's job, not the fence's
		{contract.KindApproval, false},     // hitl tail (Luffy) — surfaced, not looped
		{contract.KindPivot, false},        // hitl (Zoro) — a pivot is only ever settled by a human (FR26)
		{contract.KindCheckpoint, false},   // registered afk container, not a leaf
		{contract.KindLatch, true},         // Brook's in-process Jira check
		{contract.KindRollback, true},      // Jinbe's afk leaf (ADR 0047) — the loop runs it, t triggers it
		{contract.KindErrand, false},       // HITL (brook) — only a human launches an Errand (FR19)
		{contract.KindInitiative, false},   // HITL container (luffy) — inert to the loop (FR45)
		{"", false},                        // non-mugicrew planning bead (no kind)
	}
	for _, c := range cases {
		if got := IsAFKLeaf(bd.Bead{Kind: c.kind}); got != c.want {
			t.Errorf("IsAFKLeaf(%q) = %v, want %v", c.kind, got, c.want)
		}
	}
}

// The effort liveness view's row fence (ADR 0032 §4): in_progress AFK kinds,
// containers included; HITL claims, open beads, and unregistered kinds get no verdict.
func TestIsActiveAFKEffort(t *testing.T) {
	cases := []struct {
		kind   contract.Kind
		status string
		want   bool
	}{
		{contract.KindBuild, "in_progress", true},      // afk leaf
		{contract.KindCheckpoint, "in_progress", true}, // afk container (land) runs as an effort too
		{contract.KindChart, "in_progress", true},      // afk container (drain/speccing)
		{contract.KindBuild, "open", false},            // not claimed
		{contract.KindSignal, "in_progress", false},    // hitl claim — no verdict
		{"", "in_progress", false},                     // non-mugicrew bead
	}
	for _, c := range cases {
		if got := IsActiveAFKEffort(bd.Bead{Kind: c.kind, Status: c.status}); got != c.want {
			t.Errorf("IsActiveAFKEffort(%q,%q) = %v, want %v", c.kind, c.status, got, c.want)
		}
	}
}

// A charted Chart is a drain candidate regardless of chart:defogged:
// candidacy is (kind:chart AFK container), so both the promote-fog and
// stamp-defogged flows route through this one path and reconcileChart
// discriminates downstream. A non-chart bead (research leaf, or the sibling
// Checkpoint container) is excluded.
func TestIsDrainedChartCandidate(t *testing.T) {
	charted := bd.Bead{Kind: contract.KindChart, Status: "open", Description: "Destination: ship it"}
	if !IsDrainedChartCandidate(charted) {
		t.Error("a charted, not-defogged Chart must be a drain candidate")
	}
	defogged := bd.Bead{Kind: contract.KindChart, Status: "open", Description: "Destination: ship it", Labels: []string{"chart:defogged"}}
	if !IsDrainedChartCandidate(defogged) {
		t.Error("a drained defogged Chart must still be a candidate — both flows route through one path")
	}
	// The placeholder gate is retired (ADR 0059 §7): Drafts are the one gate, so a
	// published Chart whose body is still the placeholder IS a candidate.
	placeholder := bd.Bead{Kind: contract.KindChart, Status: "open", Description: contract.ChartPlaceholderBody}
	if !IsDrainedChartCandidate(placeholder) {
		t.Error("a published Chart with the placeholder body must be a candidate — the body gate is retired")
	}
	if IsDrainedChartCandidate(bd.Bead{Kind: contract.KindResearch, Status: "open", Description: "Destination: ship it"}) {
		t.Error("a non-chart leaf kind is never a drain-chart candidate")
	}
	if IsDrainedChartCandidate(bd.Bead{Kind: contract.KindCheckpoint, Status: "open", Description: "Destination: ship it"}) {
		t.Error("a Checkpoint container is not a drain-chart candidate — the kind:chart guard separates them")
	}
}

// A Checkpoint is a drain candidate purely on being a registered AFK container of
// kind checkpoint — no chart:defogged-style label (FR43). The approvedAtHead /
// landed-trailer readiness is the I/O half CheckpointReady adds.
func TestIsCheckpointCandidate(t *testing.T) {
	if !IsCheckpointCandidate(bd.Bead{Kind: contract.KindCheckpoint}) {
		t.Error("a Checkpoint container must be a candidate")
	}
	if IsCheckpointCandidate(bd.Bead{Kind: contract.KindChart, Status: "open", Labels: []string{"chart:defogged"}}) {
		t.Error("a Chart is not a Checkpoint candidate")
	}
	if IsCheckpointCandidate(bd.Bead{Kind: contract.KindBuild}) {
		t.Error("a leaf kind is never a Checkpoint candidate")
	}
}

// stubLoopReads seeds a per-test graph of beads and stubs the git reads, so every container
// among them has one closed member, its trailer is not landed, and nothing blocks it. It
// returns the fake for a test that asserts the graph's end state or Calls().
func stubLoopReads(t *testing.T, beads ...bd.Bead) *bdtest.Fake {
	t.Helper()
	oLanded := landedBase
	t.Cleanup(func() { landedBase = oLanded })
	landedBase = func(string) (string, error) { return "", git.ErrNotLanded }
	g := bdtest.New(t, beads...)
	for _, b := range beads {
		if e, err := registry.Lookup(b.Kind); err == nil && e.Container {
			g.Seed(bd.Bead{ID: b.ID + ".1", Kind: contract.KindBuild, Status: "closed", Parent: b.ID})
		}
	}
	return g
}

// A paused bead is out of candidacy for every candidate kind, whatever its cause,
// and only the bead itself is read — an unpaused sibling still dispatches (ADR
// 0055 §3).
func TestCandidatesSkipPausedBeads(t *testing.T) {
	body := "Destination: ship it"
	var ready, want []bd.Bead
	for _, k := range []contract.Kind{contract.KindResearch, contract.KindChart, contract.KindCheckpoint} {
		for _, cause := range []string{bd.PausedForeignHold, bd.PausedManual, bd.PausedFailing} {
			ready = append(ready, bd.Bead{ID: string(k) + "-" + cause, Kind: k, Status: "open", Description: body, Labels: []string{"paused:" + cause}})
		}
		ready = append(ready, bd.Bead{ID: string(k) + "-both", Kind: k, Status: "open", Description: body, Labels: []string{"paused:foreign-hold", "paused:manual"}})
		live := bd.Bead{ID: string(k) + "-live", Kind: k, Status: "open", Description: body}
		ready, want = append(ready, live), append(want, live)
	}
	stubLoopReads(t, ready...)
	got, err := (&Loop{}).candidates(ready, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(bd.IDs(got), bd.IDs(want)) {
		t.Errorf("candidates = %v, want only the unpaused %v", bd.IDs(got), bd.IDs(want))
	}
}

// An open surgery Checkpoint whose only member is an in_progress Surgery yields no
// candidate (ADR 0092): the Surgery is a HITL leaf, never an AFK one, and the
// Checkpoint has no at-head Approval nor a landed trailer, and the open Surgery
// keeps its Review from being due, so Jinbe's arm reads false.
func TestCandidatesSkipOpenSurgeryCheckpoint(t *testing.T) {
	surgery := bd.Bead{ID: "ws-surg", Kind: contract.KindSurgery, Status: "in_progress", Parent: "ws-cp"}
	ready := []bd.Bead{
		{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "open"},
		surgery,
	}
	stubLoopReads(t, ready...)
	if got, err := (&Loop{}).candidates(ready, nil); err != nil || len(got) != 0 {
		t.Errorf("candidates = %v, %v; want none, no error", bd.IDs(got), err)
	}
}

// An open Critique is held while its Checkpoint has an open Surgery, running or
// idle (ADR 0160); it is admitted once the Surgery closes. A Critique already in
// progress is not in the ready frontier, so it is never re-read.
func TestCandidatesHoldCritiqueWhileSurgeryOpen(t *testing.T) {
	critique := bd.Bead{ID: "ws-crit", Kind: contract.KindCritique, Status: "open", Parent: "ws-cp"}
	g := stubLoopReads(t, bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "open"}, critique)
	for _, status := range []string{"open", "in_progress"} {
		g.Seed(bd.Bead{ID: "ws-surg", Kind: contract.KindSurgery, Status: status, Parent: "ws-cp"})
		if got, err := (&Loop{}).candidates([]bd.Bead{critique}, nil); err != nil || len(got) != 0 {
			t.Errorf("%s Surgery: candidates = %v, %v; want none", status, bd.IDs(got), err)
		}
	}
	g.Seed(bd.Bead{ID: "ws-surg", Kind: contract.KindSurgery, Status: "closed", Parent: "ws-cp"})
	if got, err := (&Loop{}).candidates([]bd.Bead{critique}, nil); err != nil || len(got) != 1 {
		t.Errorf("Surgery closed: candidates = %v, %v; want the Critique", bd.IDs(got), err)
	}
}

// A Surgery Draft (a filing between its create and its publish, ADR 0487) is invisible to
// the tick: its Checkpoint dispatches nothing for it and it holds no Critique.
func TestCandidatesIgnoreSurgeryDraft(t *testing.T) {
	critique := bd.Bead{ID: "ws-crit", Kind: contract.KindCritique, Status: "open", Parent: "ws-cp"}
	draft := bd.Bead{ID: "ws-surg", Kind: contract.KindSurgery, Status: "deferred", Parent: "ws-cp"}
	stubLoopReads(t, bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "open"}, critique, draft)
	if got, err := (&Loop{}).candidates([]bd.Bead{critique}, nil); err != nil || len(got) != 1 {
		t.Errorf("candidates = %v, %v; want the Critique, not held by a Surgery Draft", bd.IDs(got), err)
	}
	if got, err := (&Loop{}).candidates([]bd.Bead{draft}, nil); err != nil || len(got) != 0 {
		t.Errorf("candidates = %v, %v; want the Draft never dispatched", bd.IDs(got), err)
	}
}

// An open Initiative is a HITL container with no effort (FR45): never a
// candidate, and an in_progress one takes no pool slot.
func TestInitiativeIsInertToTheLoop(t *testing.T) {
	initiative := bd.Bead{ID: "ws-init", Kind: contract.KindInitiative, Status: "open"}
	if got, err := (&Loop{}).candidates([]bd.Bead{initiative}, nil); err != nil || len(got) != 0 {
		t.Errorf("candidates = %v, %v; want none, no error", bd.IDs(got), err)
	}
	initiative.Status = "in_progress"
	if n := CountInflight([]bd.Bead{initiative}, nil); n != 0 {
		t.Errorf("CountInflight = %d, want 0: an Initiative takes no pool slot", n)
	}
}

// No test reaches a live bd for the inherited-pause reads: nothing is paused and
// an unknown parent is an unpaused root. A test that cares stubs them.
func TestMain(m *testing.M) {
	warmGraph = func() (string, error) { select {} } // no test reaches the real bd, and the warm logs nothing into a test's events
	StopWindow = 0                                   // tests send stop and force back to back; window tests set their own
	// The tick's mode stamp must not read the machine's auto_approve or land_strategy.
	// land_strategy is read from the cwd's repo: inside the package dir (the checkout
	// under test) it reads local; tests that chdir into their own repo get the real read.
	ReadAutoApprove = func() AutoApprove { return AutoApprove{Source: "default"} }
	realStrategy := git.LandStrategyName
	pkgDir, _ := os.Getwd()
	git.LandStrategyName = func() (string, error) {
		if wd, err := os.Getwd(); err == nil && wd == pkgDir || strings.HasPrefix(wd, pkgDir+string(os.PathSeparator)) {
			return git.LandStrategyLocal, nil
		}
		return realStrategy()
	}
	effortRefsAcross = func() (*git.EffortSet, error) { return git.NewEffortSet(), nil }
	sweepRepos = func() []git.Repo { return nil } // no tick sweeps the real repo's branches
	headOf = func(string) (string, error) { return "", errors.New("headOf reached unstubbed") }
	landedBase = func(string) (string, error) {
		return "", errors.New("landedBase reached unstubbed: it would read the real repo")
	}
	// Run starts a backup push at once: never take the repo's backup lock or reach a live bd sql-server.
	backupSync = func(_, _ string) (backup.Outcome, error) { return backup.NoRemote, nil }
	// Bounding follows the push: never read a live graph's history or run the verb.
	historyDue = func(_, _, _ string) (bool, error) { return false, nil }
	historyBound = func(_, _, _, _ string, _ func() bool) (history.Outcome, error) {
		return history.Bounded, errors.New("historyBound reached unstubbed")
	}
	// The land hold reads the shared git dir's land-pending file: never the machine's.
	landHold = func() string { return "" }
	retryLandFetch = func() {}
	// Likewise the sync job: never reach a live graph's sync remote.
	syncGraph = func(_, _ string) (graphsync.Outcome, graphsync.Result, error) {
		return graphsync.NoRemote, graphsync.Result{}, graphsync.ErrNoRemote
	}
	// A test that seeds a ready bead without stubbing runEffort would run the real dispatch.Dispatch,
	// whose Backstop forks this binary as `loop.test integrate` and runs the suite as a child
	// (CREW.md's backstop fork trap): refuse and fail the test instead. claimBead has no default.
	runEffort = func(_ contract.Ctx, _ contract.Crewmate, b bd.Bead, _ io.Writer, _ string, _ dispatch.InflightFunc) (dispatch.Outcome, error) {
		panic("runEffort called unstubbed for " + b.ID + ": install a runEffort stub")
	}
	// Every test runs on the sealed floor behind the failing-bd fence (ADR 0465): none reaches the
	// live Bead Graph, and one that runs bd fails the binary with the leak verdict.
	startGate = func(string) *bddirect.Gate { return nil }
	bd.PinActor(bdtest.Actor)
	guardDir, guardLog, restorePath := bdtest.FenceBd("loop")
	restoreCore := bd.Use(bdtest.Floor())
	code := m.Run()
	restoreCore()
	restorePath()
	logged, _ := os.ReadFile(guardLog)
	if msg := bdtest.LeakVerdict("loop", string(logged)); msg != "" {
		fmt.Fprintln(os.Stderr, msg)
		code = 1
	}
	os.RemoveAll(guardDir)
	os.Exit(code)
}

// Inherited pause (ADR 0081): a member under a manual-paused container is skipped
// in every arm, at any depth, reaching the paused ancestor through the known rows
// or one show; a container's failing pause stays local.
func TestCandidatesSkipInheritedPause(t *testing.T) {
	known := []bd.Bead{
		{ID: "mc-paused", Kind: contract.KindChart, Labels: []string{"paused:manual"}},
		{ID: "mc-failing", Kind: contract.KindChart, Labels: []string{"paused:failing"}},
		{ID: "mc-init", Kind: contract.KindInitiative, Labels: []string{"paused:manual"}},
	}
	body := "Destination: ship it"
	var ready, want []bd.Bead
	for _, k := range []contract.Kind{contract.KindResearch, contract.KindChart, contract.KindCheckpoint} {
		for _, parent := range []string{"mc-paused", "ws-mid"} {
			ready = append(ready, bd.Bead{ID: string(k) + "-under-" + parent, Kind: k, Status: "open", Description: body, Parent: parent})
		}
		live := bd.Bead{ID: string(k) + "-under-failing", Kind: k, Status: "open", Description: body, Parent: "mc-failing"}
		ready, want = append(ready, live), append(want, live)
	}
	ready = append(ready,
		bd.Bead{ID: "defog-under-initiative", Kind: contract.KindResearch, Status: "open", Description: body, Parent: "ws-ichart"},
		bd.Bead{ID: "build-under-initiative", Kind: contract.KindBuild, Status: "open", Description: body, Parent: "ws-icp"})
	// ws-mid is in no set the tick holds, so the walk shows it; ws-ichart and ws-icp are member
	// chain heads under the paused Initiative (Spec FR29).
	stubLoopReads(t, append(append(slices.Clone(ready), known...),
		bd.Bead{ID: "ws-mid", Parent: "mc-paused"},
		bd.Bead{ID: "ws-ichart", Parent: "mc-init"},
		bd.Bead{ID: "ws-icp", Parent: "mc-init"})...)
	got, err := (&Loop{}).candidates(ready, known)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(bd.IDs(got), bd.IDs(want)) {
		t.Errorf("candidates = %v, want only those under the failing parent %v", bd.IDs(got), bd.IDs(want))
	}
}

// An own-paused bead is skipped before any ancestor walk: a show that would fail
// on its walk never fails the tick for a bead skipped anyway.
func TestCandidatesOwnPauseSkipsWalk(t *testing.T) {
	known := []bd.Bead{{ID: "mc-paused", Labels: []string{"paused:manual"}}}
	ready := []bd.Bead{{ID: "ws-own", Kind: contract.KindResearch, Parent: "mc-unknown", Labels: []string{"paused:manual"}}}
	g := stubLoopReads(t, ready...)
	g.FailOn("Show", "*", errors.New("unexpected show"))
	if got, err := (&Loop{}).candidates(ready, known); err != nil || len(got) != 0 {
		t.Errorf("candidates = %v, %v; want none, no error", bd.IDs(got), err)
	}
	if shows := slices.DeleteFunc(g.Calls(), func(c string) bool { return !strings.HasPrefix(c, "Show") }); len(shows) != 0 {
		t.Errorf("an own-paused bead walked its ancestors: %v", shows)
	}
}

// A failed paused-list read fails the tick — never a silent "nothing paused" —
// and nothing is claimed.
func TestTickFailsOnPausedListError(t *testing.T) {
	oClaim := claimBead
	t.Cleanup(func() { claimBead = oClaim })
	g := bdtest.New(t, bd.Bead{ID: "mc-r", Kind: contract.KindResearch, Status: "open"})
	boom := errors.New("bd list: boom")
	g.FailOn("List", "*", boom) // the in-progress and paused lists are Lists; the tick fails on the first
	claimBead = func(bd.Bead) (*liveness.Hold, error) {
		t.Error("a failed paused read must claim nothing")
		return nil, nil
	}
	if err := (&Loop{}).tick(); !errors.Is(err, boom) {
		t.Errorf("tick = %v, want the paused-list error", err)
	}
}

// The land-only hold (Spec D6, FR 16): bd ready hides a blocked
// Checkpoint and its members, so the frontier re-admits a Checkpoint whose every
// open blocker is an Errand, plus its open, otherwise-unblocked members. Any other
// open blocker (a pivot's gate) keeps it, and its members, hidden.
func TestReadmitErrandHeldCheckpoint(t *testing.T) {
	errand := bd.Bead{ID: "ws-errand", Kind: contract.KindErrand, Status: "open"}
	pivot := bd.Bead{ID: "ws-pivot", Kind: contract.KindPivot, Status: "open"}
	held := bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "open", Container: true, BlockedBy: []string{"ws-errand", "mc-doneerrand"}}
	build := bd.Bead{ID: "ws-cp.1", Kind: contract.KindBuild, Status: "open", Parent: "ws-cp"}
	open := []bd.Bead{
		errand, pivot, held, build,
		{ID: "mc-doneerrand", Kind: contract.KindErrand, Status: "closed"},
		{ID: "ws-cp.2", Kind: contract.KindBuild, Status: "open", Parent: "ws-cp", BlockedBy: []string{"ws-cp.1"}},
		{ID: "ws-cp.3", Kind: contract.KindBuild, Status: "in_progress", Parent: "ws-cp"},
		{ID: "ws-cp.4", Kind: contract.KindBuild, Status: "deferred", Parent: "ws-cp"},
		{ID: "ws-gated", Kind: contract.KindCheckpoint, Status: "open", Container: true, BlockedBy: []string{"ws-errand", "ws-pivot"}},
		{ID: "ws-gated.1", Kind: contract.KindBuild, Status: "open", Parent: "ws-gated"},
		{ID: "ws-after", Kind: contract.KindErrand, Status: "open", BlockedBy: []string{"ws-errand"}},
	}
	ready := []bd.Bead{errand, pivot}
	got := Readmit(ready, open)
	if want := []string{"ws-errand", "ws-pivot", "ws-cp", "ws-cp.1"}; !reflect.DeepEqual(bd.IDs(got), want) {
		t.Errorf("Readmit = %v, want %v", bd.IDs(got), want)
	}
	// Already in the frontier: no duplicate.
	if got := Readmit([]bd.Bead{held, build}, open); !reflect.DeepEqual(bd.IDs(got), []string{"ws-cp", "ws-cp.1"}) {
		t.Errorf("Readmit over a frontier already holding them = %v, want no duplicates", bd.IDs(got))
	}
}

// Offshoot-shaped blockers (ADR 0269) hold only the land; a pivot or unknown kind
// freezes the whole Checkpoint.
func TestReadmitLandOnlyHolds(t *testing.T) {
	mk := func(kinds ...contract.Kind) []bd.Bead {
		open := []bd.Bead{}
		cp := bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open", Container: true}
		for i, k := range kinds {
			id := fmt.Sprintf("b%d", i)
			open = append(open, bd.Bead{ID: id, Kind: k, Status: "open"})
			cp.BlockedBy = append(cp.BlockedBy, id)
		}
		return append(open, cp, bd.Bead{ID: "cp.1", Kind: contract.KindBuild, Status: "open", Parent: "cp"})
	}
	for _, c := range []struct {
		name  string
		kinds []contract.Kind
		want  bool
	}{
		{"signal", []contract.Kind{contract.KindSignal}, true},
		{"chart", []contract.Kind{contract.KindChart}, true},
		{"spec", []contract.Kind{contract.KindSpec}, true},
		{"errand+signal", []contract.Kind{contract.KindErrand, contract.KindSignal}, true},
		{"pivot", []contract.Kind{contract.KindPivot}, false},
		{"pivot+signal", []contract.Kind{contract.KindPivot, contract.KindSignal}, false},
		{"unknown", []contract.Kind{contract.Kind("mystery")}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := bd.IDs(Readmit(nil, mk(c.kinds...)))
			if c.want != reflect.DeepEqual(got, []string{"cp", "cp.1"}) || (!c.want && len(got) != 0) {
				t.Errorf("Readmit = %v, want admitted=%v", got, c.want)
			}
		})
	}
	rb := []bd.Bead{
		{ID: "sig", Kind: contract.KindSignal, Status: "open"},
		{ID: "rb", Kind: contract.KindRollback, Status: "open", BlockedBy: []string{"sig"}},
	}
	if got := Readmit(nil, rb); len(got) != 0 {
		t.Errorf("Signal-held Rollback re-admitted: %v", bd.IDs(got))
	}
}

// A Rollback held only on an open Errand (a revert MR's HITL hold) is re-admitted so
// Jinbe still ticks it and sees the human's merge or close; any other blocker keeps it hidden.
func TestReadmitErrandHeldRollback(t *testing.T) {
	errand := bd.Bead{ID: "ws-errand", Kind: contract.KindErrand, Status: "open"}
	pivot := bd.Bead{ID: "ws-pivot", Kind: contract.KindPivot, Status: "open"}
	open := []bd.Bead{
		errand, pivot,
		{ID: "ws-rb", Kind: contract.KindRollback, Status: "open", BlockedBy: []string{"ws-errand"}},
		{ID: "ws-rb2", Kind: contract.KindRollback, Status: "open", BlockedBy: []string{"ws-errand", "ws-pivot"}},
	}
	got := Readmit([]bd.Bead{errand, pivot}, open)
	if want := []string{"ws-errand", "ws-pivot", "ws-rb"}; !reflect.DeepEqual(bd.IDs(got), want) {
		t.Errorf("Readmit = %v, want %v", bd.IDs(got), want)
	}
}

// A re-admitted Checkpoint's open members are loop candidates, and so is the
// drained Checkpoint itself for its Review spawn (FR 16): only the land waits.
func TestReadmittedCheckpointMembersAreCandidates(t *testing.T) {
	open := []bd.Bead{
		{ID: "ws-errand", Kind: contract.KindErrand, Status: "open"},
		{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "open", Container: true, BlockedBy: []string{"ws-errand"}},
		{ID: "ws-cp.1", Kind: contract.KindBuild, Status: "open", Parent: "ws-cp"},
	}
	stubLoopReads(t, open...)
	got, err := (&Loop{}).candidates(Readmit(nil, open), nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"ws-cp", "ws-cp.1"}; !reflect.DeepEqual(bd.IDs(got), want) {
		t.Errorf("candidates = %v, want %v", bd.IDs(got), want)
	}
}

// The AFK pool's in-flight total is re-derived from bd's in_progress beads,
// whatever their owner. Only mode:afk beads take a slot: non-mugicrew beads (no
// kind) and HITL beads — even nami-owned ones a human is working — must not
// shrink the pool (Spec FR5/FR10; spec §6.3).
func TestCountInflightCountsOnlyAFK(t *testing.T) {
	got := CountInflight([]bd.Bead{
		{Kind: contract.KindResearch}, // nami afk → counts
		{Kind: contract.KindChart},    // nami afk container → counts
		{Kind: contract.KindBuild},    // franky afk → counts
		{Kind: contract.KindGrilling}, // hitl, nami-owned → must NOT count
		{Kind: ""},                    // non-mugicrew → ignored
	}, nil)
	if got != 3 {
		t.Errorf("afk inflight = %d, want 3 (every owner's AFK counts; HITL grilling must not take a pool slot)", got)
	}
}

// An Orphaned claim holds no pool slot (ADR 0391); a live AFK bead (a held flock
// with no child yet reads non-orphan) still does, and HITL still counts nothing.
func TestCountInflightSkipsOrphans(t *testing.T) {
	got := CountInflight([]bd.Bead{
		{ID: "o1", Kind: contract.KindBuild},
		{ID: "o2", Kind: contract.KindChart},
		{ID: "live", Kind: contract.KindBuild},
		{ID: "h", Kind: contract.KindGrilling},
	}, map[string]bool{"o1": true, "o2": true, "live": false})
	if got != 1 {
		t.Errorf("inflight = %d, want 1 (orphans hold no slot, the live claim does)", got)
	}
}

// CountOrphaned is CountInflight's complement over AFK beads; HITL counts in neither.
func TestCountOrphanedIsCountInflightsComplement(t *testing.T) {
	beads := []bd.Bead{
		{ID: "o1", Kind: contract.KindBuild},
		{ID: "o2", Kind: contract.KindChart},
		{ID: "live", Kind: contract.KindBuild},
		{ID: "h", Kind: contract.KindGrilling},
	}
	orphans := map[string]bool{"o1": true, "o2": true, "h": true}
	if got := CountOrphaned(beads, orphans); got != 2 {
		t.Errorf("orphaned = %d, want 2", got)
	}
	if got := CountInflight(beads, orphans); got != 1 {
		t.Errorf("inflight = %d, want 1", got)
	}
}

// The Zoro wiring proof — a registered kind:spec resolves to owner
// "zoro" via the registry row (FR1); the tail kind:build now resolves to "franky",
// while an unregistered kind (errand) stays ownerless and is left
// sitting. Leaf-vs-worktree dispatch moved to the dispatch package
// (dispatch.TestRunEffortRoutesPerKind); not re-spelled here.
func TestSpecOwnedByZoro(t *testing.T) {
	if got := ownerOf(bd.Bead{Kind: contract.KindSpec}); got != "zoro" {
		t.Errorf("kind:spec owner = %q, want zoro", got)
	}
	if got := ownerOf(bd.Bead{Kind: contract.KindBuild}); got != "franky" {
		t.Errorf("kind:build owner = %q, want franky", got)
	}
	if got := ownerOf(bd.Bead{Kind: contract.Kind("unowned")}); got != "" {
		t.Errorf("an unregistered kind must have no owner (left sitting); got %q", got)
	}
}

// The AFK pool (Spec FR5/FR6/FR8/FR11): picks stop once in-flight plus
// picked reach the pool, in any mix of owners, the same owner more than once.
func TestSelectDispatchPool(t *testing.T) {
	r1 := bd.Bead{ID: "r1", Kind: contract.KindResearch, Status: "open", Parent: "ws-c1"} // nami, chart/ws-c1
	r2 := bd.Bead{ID: "r2", Kind: contract.KindResearch, Status: "open", Parent: "ws-c2"} // nami, chart/ws-c2
	r3 := bd.Bead{ID: "r3", Kind: contract.KindResearch, Status: "open", Parent: "ws-c3"} // nami, chart/ws-c3
	f1 := bd.Bead{ID: "f1", Kind: contract.KindBuild, Status: "open", Parent: "mc-k"}     // franky, checkpoint/mc-k
	ids := func(bs []bd.Bead) string { return strings.Join(bd.IDs(bs), ",") }
	for _, c := range []struct {
		name           string
		cands          []bd.Bead
		pool, inflight int
		want           string
	}{
		{"same owner more than once", []bd.Bead{r1, r2}, 3, 0, "r1,r2"},
		{"mix of owners up to the pool", []bd.Bead{r1, f1, r2, r3}, 3, 0, "r1,f1,r2"},
		{"pool already full", []bd.Bead{r1, f1}, 3, 3, ""},
		{"lowered pool drains: over-full picks nothing", []bd.Bead{r1}, 1, 3, ""},
		{"partly full", []bd.Bead{r1, r2, f1}, 3, 2, "r1"},
		{"unowned kind skipped", []bd.Bead{{ID: "x", Kind: contract.Kind("unowned")}, r1}, 1, 0, "r1"},
	} {
		if got := ids(selectDispatch(c.cands, c.pool, c.inflight, nil)); got != c.want {
			t.Errorf("%s: picked %q, want %q", c.name, got, c.want)
		}
	}
}

// Container-level steps stay one per container (ADR 0102, Spec D11): a
// Chart or Checkpoint step whose container an in-flight step holds, or a pick
// earlier this tick took, is skipped and selection falls through without spending
// a pool slot. Leaves never skip: each works its own effort/<id> and integrates
// under the land lock, so siblings in one container dispatch concurrently (FR 54).
func TestSelectDispatchSkipsHeldContainer(t *testing.T) {
	r := bd.Bead{ID: "r", Kind: contract.KindResearch, Status: "open", Parent: "mc-c"}                            // nami, onto chart/mc-c
	f1 := bd.Bead{ID: "f1", Kind: contract.KindBuild, Status: "open", Parent: "mc-k"}                             // franky, onto checkpoint/mc-k
	f2 := bd.Bead{ID: "f2", Kind: contract.KindBuild, Status: "open", Parent: "mc-k"}                             // franky, onto checkpoint/mc-k
	k := bd.Bead{ID: "mc-k", Kind: contract.KindCheckpoint}                                                       // jinbe, lands checkpoint/mc-k
	c := bd.Bead{ID: "mc-c", Kind: contract.KindChart}                                                            // nami, charting chart/mc-c
	cl := bd.Bead{ID: "mc-c", Kind: contract.KindChart, Status: "open", Labels: []string{contract.LabelDefogged}} // nami, lands chart/mc-c
	j := bd.Bead{ID: "mc-j", Kind: contract.KindCheckpoint}                                                       // jinbe, lands checkpoint/mc-j
	ids := func(bs []bd.Bead) string { return strings.Join(bd.IDs(bs), ",") }
	for _, tc := range []struct {
		name           string
		cands          []bd.Bead
		pool, inflight int
		held           map[string]bool
		want           string
	}{
		{"sibling Builds both pick at Cap 2", []bd.Bead{f1, f2}, 2, 0, nil, "f1,f2"},
		{"a leaf ignores a held container", []bd.Bead{r, f1}, 3, 0, map[string]bool{"chart/mc-c": true, "checkpoint/mc-k": true}, "r,f1"},
		{"two container steps on one Chart, one tick", []bd.Bead{c, cl}, 3, 0, nil, "mc-c"},
		{"in-flight holds the container", []bd.Bead{k, j}, 3, 0, map[string]bool{"checkpoint/mc-k": true}, "mc-j"},
		{"partly full plus held: held spends no slot", []bd.Bead{k, f1, j}, 3, 1, map[string]bool{"checkpoint/mc-k": true}, "f1,mc-j"},
	} {
		if got := ids(selectDispatch(tc.cands, tc.pool, tc.inflight, tc.held)); got != tc.want {
			t.Errorf("%s: picked %q, want %q", tc.name, got, tc.want)
		}
	}
}

// Candidates dispatch by (effective priority, own priority), both ascending,
// where effective is the most urgent of own and every open container ancestor's;
// input order breaks full ties.
func TestByEffectivePriority(t *testing.T) {
	open := []bd.Bead{
		{ID: "k0", Kind: contract.KindCheckpoint, Priority: 0},
		{ID: "k4", Kind: contract.KindCheckpoint, Priority: 4},
		{ID: "c1", Kind: contract.KindChart, Priority: 1},
		{ID: "i0", Kind: contract.KindInitiative, Priority: 0},
		{ID: "ki", Kind: contract.KindCheckpoint, Priority: 3, Parent: "i0"},
		{ID: "loopA", Kind: contract.KindCheckpoint, Priority: 3, Parent: "loopB"},
		{ID: "loopB", Kind: contract.KindCheckpoint, Priority: 3, Parent: "loopA"},
	}
	mk := func(id, parent string, p int) bd.Bead {
		return bd.Bead{ID: id, Kind: contract.KindBuild, Status: "open", Parent: parent, Priority: p}
	}
	for _, c := range []struct {
		name  string
		cands []bd.Bead
		want  string
	}{
		{"a P2 member of a P0 Checkpoint beats an unparented P1", []bd.Bead{mk("s", "", 1), mk("a", "k0", 2)}, "a,s"},
		{"an Initiative's P0 lifts a Build under a Checkpoint inside it", []bd.Bead{mk("s", "", 1), mk("a", "ki", 2)}, "a,s"},
		{"own priority ranks siblings within one effective level", []bd.Bead{mk("a", "k0", 2), mk("b", "k0", 0), mk("c", "k0", 1)}, "b,c,a"},
		{"own priority beats a lower-priority container", []bd.Bead{mk("a", "k4", 2), mk("b", "k4", 0)}, "b,a"},
		{"a Chart is a container", []bd.Bead{mk("a", "k4", 2), mk("b", "c1", 2)}, "b,a"},
		{"full ties keep input order", []bd.Bead{mk("a", "k0", 2), mk("b", "k0", 2), mk("c", "k0", 2)}, "a,b,c"},
		{"a missing parent uses own priority", []bd.Bead{mk("a", "k4", 2), mk("b", "gone", 1)}, "b,a"},
		{"a parent cycle neither stalls nor errors", []bd.Bead{mk("a", "loopA", 2), mk("b", "k0", 2)}, "b,a"},
	} {
		if got := strings.Join(bd.IDs(byEffectivePriority(c.cands, open)), ","); got != c.want {
			t.Errorf("%s: order %q, want %q", c.name, got, c.want)
		}
	}
}

// With one free pool slot the tick dispatches a P2 slice of a P0 Checkpoint
// ahead of a P2 slice of a P4 Checkpoint, whatever bd ready's order.
func TestTickDispatchesHigherPriorityContainerFirst(t *testing.T) {
	oClaim, oRun, oOrph, oTrees := claimBead, runEffort, readOrphans, effortTrees
	effortTrees = func() (map[string]string, bool) { return nil, true }
	t.Cleanup(func() {
		effortTrees = oTrees
		claimBead, runEffort, readOrphans = oClaim, oRun, oOrph
	})
	readOrphans = func([]liveness.Effort, []int) map[string]bool { return nil } // every busy claim is hosted
	k0 := bd.Bead{ID: "k0", Kind: contract.KindCheckpoint, Status: "open", Priority: 0}
	k4 := bd.Bead{ID: "k4", Kind: contract.KindCheckpoint, Status: "open", Priority: 4}
	low := bd.Bead{ID: "low", Kind: contract.KindBuild, Status: "open", Parent: "k4", Priority: 2}
	high := bd.Bead{ID: "high", Kind: contract.KindBuild, Status: "open", Parent: "k0", Priority: 2}
	busy := []bd.Bead{{ID: "kx", Kind: contract.KindInitiative, Status: "open"}}
	for i := range Pool(".") - 1 {
		busy = append(busy, bd.Bead{ID: fmt.Sprintf("busy%d", i), Kind: contract.KindBuild, Status: "in_progress", Parent: "kx"})
	}
	stubLoopReads(t, append([]bd.Bead{k0, k4, low, high}, busy...)...)
	var claimed []string
	claimBead = func(b bd.Bead) (*liveness.Hold, error) {
		claimed = append(claimed, b.ID)
		return nil, errors.New("stop")
	}
	l := &Loop{Crew: map[string]contract.Crewmate{"franky": nil}}
	if err := l.tick(); err != nil {
		t.Fatal(err)
	}
	l.wg.Wait()
	if !slices.Equal(claimed, []string{"high"}) {
		t.Errorf("claimed %v, want only the P0 Checkpoint's slice", claimed)
	}
}

// A dead loop's claims stop holding pool slots: with the whole pool in_progress
// but orphaned, the tick fills every slot, and writes nothing for the orphans.
func TestTickFillsSlotsOrphansFree(t *testing.T) {
	oClaim, oRun, oOrph, oTrees := claimBead, runEffort, readOrphans, effortTrees
	effortTrees = func() (map[string]string, bool) { return nil, true }
	t.Cleanup(func() {
		effortTrees = oTrees
		claimBead, runEffort, readOrphans = oClaim, oRun, oOrph
	})
	k := bd.Bead{ID: "k", Kind: contract.KindCheckpoint, Status: "open"}
	busy, cands := []bd.Bead{{ID: "kx", Kind: contract.KindInitiative, Status: "open"}}, []bd.Bead(nil)
	orphaned := map[string]bool{}
	for i := range Pool(".") {
		id := fmt.Sprintf("dead%d", i)
		busy = append(busy, bd.Bead{ID: id, Kind: contract.KindBuild, Status: "in_progress", Parent: "kx"})
		orphaned[id] = true
		cands = append(cands, bd.Bead{ID: fmt.Sprintf("new%d", i), Kind: contract.KindBuild, Status: "open", Parent: "k"})
	}
	reads := 0
	readOrphans = func([]liveness.Effort, []int) map[string]bool { reads++; return orphaned }
	g := stubLoopReads(t, append(append([]bd.Bead{k}, cands...), busy...)...)
	var claimed []string
	claimBead = func(b bd.Bead) (*liveness.Hold, error) {
		claimed = append(claimed, b.ID)
		return nil, errors.New("stop")
	}
	l := &Loop{Crew: map[string]contract.Crewmate{"franky": nil}}
	if err := l.tick(); err != nil {
		t.Fatal(err)
	}
	l.wg.Wait()
	if len(claimed) != len(cands) {
		t.Errorf("claimed %v, want all %d slots the orphans free", claimed, len(cands))
	}
	if reads != 1 {
		t.Errorf("orphan reading ran %d times, want once per tick", reads)
	}
	for _, b := range busy {
		if got := g.Bead(b.ID); !reflect.DeepEqual(got, b) {
			t.Errorf("orphan %s was touched: %+v", b.ID, got)
		}
	}
}

// LiveAFK keeps only the active AFK efforts the probe finds alive, asking it about
// nothing else (ADR 0068 §5).
func TestLiveAFK(t *testing.T) {
	bdtest.New(t,
		bd.Bead{ID: "live", Kind: contract.KindBuild, Status: "in_progress"},
		bd.Bead{ID: "dead", Kind: contract.KindBuild, Status: "in_progress"},
		bd.Bead{ID: "hitl", Kind: contract.KindGrilling, Status: "in_progress"},
		bd.Bead{ID: "open", Kind: contract.KindBuild, Status: "open"})
	var asked []string
	alive := func(ids []string) map[string]bool { asked = ids; return map[string]bool{"live": true} }
	got, err := LiveAFK(bd.ListAll, alive)()
	if err != nil || strings.Join(bd.IDs(got), ",") != "live" || !slices.Equal(slices.Sorted(slices.Values(asked)), []string{"dead", "live"}) {
		t.Errorf("LiveAFK = %v, %v (asked %v); want [live], asked [live dead]", bd.IDs(got), err, asked)
	}
}

// The loop passes its live-AFK reader to Dispatch and to resume's ForeignHeld (ADR
// 0068 §5). A sibling's live TUI run-now tree, fed through LiveAFK into the real
// ForeignHeld, is on its own effort branch (Spec D1), so it never accounts
// for a hold on p's effort/p: resume keeps paused:foreign-hold up. Dispatch gets the
// same reader for its effort.busy classification.
func TestLoopPassesLiveAFKReader(t *testing.T) {
	captureEvents(t)
	oClaim, oRun, oOn := claimBead, runEffort, git.WorktreeOn
	t.Cleanup(func() { claimBead, runEffort, git.WorktreeOn = oClaim, oRun, oOn })
	git.WorktreeOn = func(string) (git.Holder, bool, error) { return git.Holder{Path: "/tmp/mugicrew-wt-7/wt"}, true, nil }
	runNow := bd.Bead{ID: "tui", Kind: contract.KindChartConflict, Parent: "mc-c", Status: "in_progress"}
	// The run-now tree is alive through its held effort lock.
	t.Setenv("BEADS_DIR", t.TempDir())
	hold, err := liveness.Acquire("tui")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hold.Release)
	g := bdtest.New(t, runNow, bd.Bead{ID: "mc-c", Kind: contract.KindChart, Status: "open"},
		bd.Bead{ID: "p", Kind: contract.KindChartConflict, Status: "open", Parent: "mc-c", Labels: []string{"paused:" + bd.PausedForeignHold}},
		bd.Bead{ID: "r", Kind: contract.KindChartConflict, Status: "open", Parent: "mc-c"})
	claimBead = func(bd.Bead) (*liveness.Hold, error) { return nil, nil }
	var runOK bool
	runEffort = func(_ contract.Ctx, _ contract.Crewmate, _ bd.Bead, _ io.Writer, _ string, in dispatch.InflightFunc) (dispatch.Outcome, error) {
		got, err := in()
		runOK = err == nil && len(got) == 1 && got[0].ID == "tui"
		return dispatch.Outcome{Cut: dispatch.CutBusy}, nil
	}
	l := &Loop{Crew: map[string]contract.Crewmate{"nami": nil}}
	if err := l.tick(); err != nil {
		t.Fatal(err)
	}
	l.wg.Wait()
	if got := pausesOf(g, "p"); !slices.Equal(got, []string{"p foreign-hold"}) {
		t.Errorf("pauses on p = %v; a sibling's run-now tree must not account for p's held effort branch, so the hold stays", got)
	}
	if !runOK {
		t.Error("dispatch did not pass the live-AFK reader to Dispatch")
	}
}

// captureEvents captures events (eventlogtest.Capture), and fails the test if
// anything reaches stderr meanwhile.
// seedParents seeds a graph holding each distinct parent of bs, as an open container: the
// tick's inherited-pause walk shows a candidate's parent, and a bead absent from the graph is an error.
func seedParents(t *testing.T, bs ...bd.Bead) *bdtest.Fake {
	t.Helper()
	var parents []bd.Bead
	seen := map[string]bool{}
	for _, b := range bs {
		if b.Parent != "" && !seen[b.Parent] {
			seen[b.Parent] = true
			parents = append(parents, bd.Bead{ID: b.Parent, Kind: contract.KindCheckpoint, Status: "open"})
		}
	}
	return bdtest.New(t, parents...)
}

func captureEvents(t *testing.T) *[]eventlogtest.Event {
	stderr, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	origStderr := os.Stderr
	os.Stderr = stderr
	t.Cleanup(func() {
		os.Stderr = origStderr
		if b, _ := os.ReadFile(stderr.Name()); len(b) > 0 {
			t.Errorf("stderr = %q, want nothing", b)
		}
	})
	return eventlogtest.Capture(t)
}

// A failed tick is a loop.tick_failed event at Error carrying err.
func TestTickFailureIsAnEvent(t *testing.T) {
	evs := captureEvents(t)
	bdtest.New(t).FailOn("Ready", "*", errors.New("bd ready: outage"))
	(&Loop{}).poll()
	if len(*evs) != 1 || (*evs)[0].Name != "loop.tick_failed" || (*evs)[0].Level != slog.LevelError || (*evs)[0].Attrs["err"] == "" {
		t.Errorf("events = %+v, want one Error loop.tick_failed with err", *evs)
	}
}

// A bead whose owner has no crewmate is loop.no_owner at Warn, and nothing is claimed.
func TestNoOwnerIsAnEvent(t *testing.T) {
	evs := captureEvents(t)
	(&Loop{Crew: map[string]contract.Crewmate{}}).dispatch(bd.Bead{ID: "mc-r", Kind: contract.KindResearch, Status: "open", Parent: "mc-c"})
	if len(*evs) != 1 || (*evs)[0].Name != "loop.no_owner" || (*evs)[0].Level != slog.LevelWarn || (*evs)[0].Attrs["bead"] != "mc-r" {
		t.Errorf("events = %+v, want one Warn loop.no_owner for mc-r", *evs)
	}
}

type idleCrew struct{}

func (idleCrew) Run(contract.Ctx, contract.Bead) error { return nil }
func (idleCrew) Launch(contract.Ctx, contract.Bead) (contract.LaunchCommand, error) {
	return nil, nil
}

// A failed claim is claim.failed at Error (by, err) and dispatches nothing — no
// effort.* from the loop, which no longer reports a Run itself.
func TestClaimFailureIsAnEvent(t *testing.T) {
	t.Cleanup(dispatch.PinNoSyncRemote())
	evs := captureEvents(t)
	b := bd.Bead{ID: "mc-r", Kind: contract.KindResearch, Status: "open", Parent: "mc-c"}
	bdtest.New(t, b).FailOn("Claim", b.ID, errors.New("bd update: outage"))
	(&Loop{Crew: map[string]contract.Crewmate{ownerOf(b): idleCrew{}}}).dispatch(b)
	if len(*evs) != 1 || (*evs)[0].Name != "claim.failed" || (*evs)[0].Level != slog.LevelError ||
		(*evs)[0].Attrs["by"] != ownerOf(b) || (*evs)[0].Attrs["err"] == "" {
		t.Errorf("events = %+v, want one Error claim.failed by %s with err", *evs, ownerOf(b))
	}
}

// Loop and dispatch write nothing via stdlib log: their outcomes are events, and
// stderr would clobber the TUI alt-screen.
func TestNoStdlibLog(t *testing.T) {
	for _, p := range []string{"loop.go", "../dispatch/dispatch.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			if im.Path.Value == `"log"` {
				t.Errorf("%s imports stdlib log", p)
			}
		}
	}
}

// polls is the seeded graph a blockingLoop runs on; Load counts the loop's polls, the
// Ready calls the fake has logged.
type polls struct{ *bdtest.Fake }

func (p polls) Load() int32 {
	n := int32(0)
	for _, c := range p.Calls() {
		if c == "Ready" {
			n++
		}
	}
	return n
}

// blockingLoop is a Loop whose first tick dispatches one research leaf to an effort
// that blocks until release closes; polls counts the loop's reads of the ready list. The
// graph is a seeded fake: b is its one ready bead, and the claimBead stub claims it
// there, so only the first tick sees it ready. The claim and dispatch seams are stubbed.
func blockingLoop(t *testing.T) (l *Loop, b bd.Bead, started chan string, release chan struct{}, p polls) {
	t.Helper()
	cwd, _ := os.Getwd()
	oRoot, oClaim, oRun := git.RepoRoot, claimBead, runEffort
	release = make(chan struct{})
	t.Cleanup(func() {
		os.Chdir(cwd)
		git.RepoRoot, claimBead, runEffort = oRoot, oClaim, oRun
	})
	t.Cleanup(func() { // an effort the test left blocked is released; one it already released is not closed twice
		defer func() { recover() }()
		close(release)
	})
	git.RepoRoot = func() (string, error) { return cwd, nil }
	b = bd.Bead{ID: "mc-r", Title: "Research: r", Kind: contract.KindResearch, Status: "open", Parent: "mc-c"}
	p = polls{bdtest.New(t, bd.Bead{ID: "mc-c", Kind: contract.KindChart, Status: "open"}, b)} // the ancestor walk shows b's parent
	claimBead = func(c bd.Bead) (*liveness.Hold, error) {
		p.Mutate(c.ID, func(x *bd.Bead) { *x = bdtest.Claimed(*x) })
		return nil, nil
	}
	started = make(chan string, 1)
	runEffort = func(_ contract.Ctx, _ contract.Crewmate, _ bd.Bead, _ io.Writer, id string, _ dispatch.InflightFunc) (dispatch.Outcome, error) {
		started <- id
		<-release
		return dispatch.Outcome{}, nil
	}
	l = &Loop{Crew: map[string]contract.Crewmate{ownerOf(b): idleCrew{}}, Interval: time.Millisecond, Rev: "0123456"}
	return
}

// run starts l.Run in a goroutine, returning its error and the State sequence it
// reports (buffered, so onState never blocks the loop). Run is stopped and joined
// when t ends (see stopAtEnd).
func run(t *testing.T, l *Loop, sig chan os.Signal) (<-chan error, <-chan State) {
	t.Helper()
	errc, states, done := make(chan error, 1), make(chan State, 16), make(chan struct{})
	stopAtEnd(t, sig, states, done)
	go func() {
		defer close(done)
		r, err := l.Run(sig, func(s State) { states <- s })
		if r != nil {
			err = fmt.Errorf("Run returned Restart %+v", r)
		}
		errc <- err
	}()
	return errc, states
}

// stopAtEnd registers the cleanup that keeps a loop from outliving its test: it
// force-stops the loop (an abandoning stop, not a drain), reads States so Run never
// blocks on a channel nobody reads, and waits for done, which closes when Run has
// returned. It is a no-op for a loop the test already stopped or drained, and it
// leaves Run's result on the helper's channel. Registered at loop start, it runs
// before the cleanups of the seam stubs installed earlier.
func stopAtEnd(t *testing.T, sig chan<- os.Signal, states <-chan State, done <-chan struct{}) {
	t.Cleanup(func() {
		quit := make(chan struct{})
		defer close(quit)
		go func() { // the first TERM stops, the next forces (StopWindow is 0)
			for {
				select {
				case <-quit:
					return
				case <-done:
					return
				case sig <- syscall.SIGTERM:
				}
			}
		}()
		go func() {
			for {
				select {
				case <-quit:
					return
				case <-states:
				}
			}
		}()
		<-done // go test's own timeout is the backstop
	})
}

// A loop a test starts through run is stopped and joined when the test ends, and an
// effort the test left blocked is released, even when the test never stopped it.
func TestLoopStoppedAndEffortReleasedWhenTestEnds(t *testing.T) {
	var errc <-chan error
	released := make(chan struct{})
	t.Run("leaks", func(t *testing.T) {
		l, _, started, _, _ := blockingLoop(t)
		inner := runEffort
		runEffort = func(c contract.Ctx, m contract.Crewmate, b bd.Bead, w io.Writer, id string, f dispatch.InflightFunc) (dispatch.Outcome, error) {
			defer close(released)
			return inner(c, m, b, w, id, f)
		}
		errc, _ = run(t, l, make(chan os.Signal, 2))
		<-started // the effort is blocked; the subtest ends without stopping the loop
	})
	select {
	case err := <-errc:
		if !errors.Is(err, ErrForced) {
			t.Errorf("Run = %v; want ErrForced", err)
		}
	default:
		t.Error("Run had not returned when the subtest ended")
	}
	<-released
}

// The first stop signal ends polling at once, reports the in-flight beads as
// draining, and Run returns only once the in-flight effort has finished (ADR 0050).
// The State sequence is on, draining [b], draining [], each carrying the Rev.
func TestStopDrainsInflight(t *testing.T) {
	evs := captureEvents(t)
	l, b, started, release, ticks := blockingLoop(t)
	sig := make(chan os.Signal, 2)
	errc, states := run(t, l, sig)
	if s := <-states; !reflect.DeepEqual(s, State{State: "on", Rev: l.Rev}) {
		t.Fatalf("first State = %+v; want on @%s", s, l.Rev)
	}
	<-started
	sig <- syscall.SIGTERM
	if s := <-states; !reflect.DeepEqual(s, State{State: "draining", Inflight: []bd.Bead{b}, Rev: l.Rev}) {
		t.Fatalf("State = %+v; want draining [%s] @%s", s, b.ID, l.Rev)
	}
	n := ticks.Load()
	select {
	case err := <-errc:
		t.Fatalf("Run returned %v with an effort in flight", err)
	case <-time.After(20 * time.Millisecond):
	}
	if ticks.Load() != n {
		t.Fatal("loop kept polling after the stop signal")
	}
	close(release)
	if err := <-errc; err != nil {
		t.Fatalf("drained Run = %v; want nil", err)
	}
	if s := <-states; s.State != "draining" || len(s.Inflight) != 0 || s.Rev != l.Rev {
		t.Fatalf("State after the effort finished = %+v; want draining, none in flight", s)
	}
	if len(states) != 0 {
		t.Fatalf("extra States: %+v", <-states)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"loop.draining"}) {
		t.Fatalf("events = %v; want loop.draining", got)
	}
	if a := (*evs)[0].Attrs; a["inflight"] != 1 || !reflect.DeepEqual(a["beads"], []string{b.ID}) {
		t.Fatalf("loop.draining attrs = %v; want inflight=1 beads=[%s]", a, b.ID)
	}
}

// A second stop signal while draining forces: paused:abandoned on each in-flight
// bead, then its effort.abandoned (claim not released, paused=true), then
// loop.forced, and Run returns without waiting (ADR 0050, 0082).
func TestSecondStopForces(t *testing.T) {
	evs := captureEvents(t)
	l, b, started, release, g := blockingLoop(t)
	defer close(release)
	sig := make(chan os.Signal, 2)
	errc, states := run(t, l, sig)
	id := <-started
	sig <- syscall.SIGINT
	sig <- syscall.SIGINT
	if err := <-errc; !errors.Is(err, ErrForced) {
		t.Fatalf("forced Run = %v; want ErrForced", err)
	}
	if got := []State{<-states, <-states}; !reflect.DeepEqual(got, []State{{State: "on", Rev: l.Rev}, {State: "draining", Inflight: []bd.Bead{b}, Rev: l.Rev}}) || len(states) != 0 {
		t.Fatalf("States = %+v (+%d more); want on, draining [%s]", got, len(states), b.ID)
	}
	if !g.Bead(b.ID).HasLabel("paused:" + bd.PausedAbandoned) {
		t.Fatalf("labels = %v; want paused:%s on the abandoned bead", g.Bead(b.ID).Labels, bd.PausedAbandoned)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"loop.draining", "effort.abandoned", "loop.forced"}) {
		t.Fatalf("events = %v; want draining, abandoned, forced", got)
	}
	ab := (*evs)[1]
	if ab.Level != slog.LevelWarn || ab.Attrs["effort"] != id || ab.Attrs["bead"] != b.ID || ab.Attrs["crewmate"] != ownerOf(b) || ab.Attrs["paused"] != true || ab.Attrs["error"] != nil {
		t.Fatalf("effort.abandoned = %+v; want Warn effort=%s bead=%s crewmate=%s paused=true, no error", ab, id, b.ID, ownerOf(b))
	}
	if f := (*evs)[2]; f.Level != slog.LevelWarn || f.Attrs["inflight"] != 1 {
		t.Fatalf("loop.forced = %+v; want Warn inflight=1", f)
	}
}

// A failing abandon pause never blocks the force: ErrForced still comes back, and
// effort.abandoned says paused=false with the error (ADR 0082 §3). A hung pause is
// dispatch's Abandon test.
func TestForceWithFailedPause(t *testing.T) {
	evs := captureEvents(t)
	l, b, started, release, g := blockingLoop(t)
	defer close(release)
	g.FailOn("AddLabels", b.ID, errors.New("bd down"))
	sig := make(chan os.Signal, 2)
	errc, _ := run(t, l, sig)
	<-started
	sig <- syscall.SIGINT
	sig <- syscall.SIGINT
	if err := <-errc; !errors.Is(err, ErrForced) {
		t.Fatalf("forced Run = %v; want ErrForced", err)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"loop.draining", "effort.abandoned", "loop.forced"}) {
		t.Fatalf("events = %v; want draining, abandoned, forced", got)
	}
	if a := (*evs)[1].Attrs; a["paused"] != false || a["error"] != "bd down" {
		t.Fatalf("effort.abandoned attrs = %v; want paused=false error=%q", a, "bd down")
	}
	if g.Bead(b.ID).HasLabel("paused:" + bd.PausedAbandoned) {
		t.Fatal("the failed pause left a paused:abandoned label")
	}
}

// A stop that lands mid-tick claims nothing more: the tick's remaining candidates
// stay unclaimed.
func TestStopMidTickClaimsNoMore(t *testing.T) {
	captureEvents(t)
	l, b, _, release, g := blockingLoop(t)
	defer close(release)
	build := bd.Bead{ID: "mc-s", Kind: contract.KindBuild, Status: "open", Parent: "mc-c"} // after b in the ready order
	g.Seed(build)
	l.Crew[ownerOf(build)] = idleCrew{}
	sig := make(chan os.Signal, 2)
	var claimed []string
	claimBead = func(c bd.Bead) (*liveness.Hold, error) {
		claimed = append(claimed, c.ID)
		g.Mutate(c.ID, func(x *bd.Bead) { *x = bdtest.Claimed(*x) })
		sig <- syscall.SIGTERM // stop…
		sig <- syscall.SIGTERM // …and force, so Run returns without waiting on the effort
		<-l.gen.Load().force   // the signal goroutine has acted on both, before the next candidate
		return nil, nil
	}
	errc, states := run(t, l, sig)
	if err := <-errc; !errors.Is(err, ErrForced) {
		t.Fatalf("Run = %v; want ErrForced", err)
	}
	if got := []State{<-states, <-states}; !reflect.DeepEqual(got, []State{{State: "on", Rev: l.Rev}, {State: "draining", Inflight: []bd.Bead{b}, Rev: l.Rev}}) || len(states) != 0 {
		t.Fatalf("States = %+v (+%d more); want on, draining [%s]", got, len(states), b.ID)
	}
	if !slices.Equal(claimed, []string{b.ID}) {
		t.Fatalf("claimed = %v; want only %s", claimed, b.ID)
	}
}

// holdLoop stubs the claim and effort seams so each l.dispatch(b) reports the next
// scripted cut outcome, on a graph seeded with b and its parent: the loop's pause writes land
// as paused:* labels there (read them with pausesOf, count the writes with labelWrites).
func holdLoop(t *testing.T, cuts ...dispatch.Cut) (l *Loop, b bd.Bead, g *bdtest.Fake) {
	t.Helper()
	oClaim, oRun := claimBead, runEffort
	t.Cleanup(func() { claimBead, runEffort = oClaim, oRun })
	b = bd.Bead{ID: "mc-r", Kind: contract.KindResearch, Status: "open", Parent: "mc-c"}
	g = bdtest.New(t, b, bd.Bead{ID: "mc-c", Kind: contract.KindChart, Status: "open"})
	claimBead = func(bd.Bead) (*liveness.Hold, error) { return nil, nil }
	i := 0
	runEffort = func(contract.Ctx, contract.Crewmate, bd.Bead, io.Writer, string, dispatch.InflightFunc) (dispatch.Outcome, error) {
		i++
		return dispatch.Outcome{Cut: cuts[i-1], Branch: "chart/mc-c", Holder: git.Holder{Path: "/home/u/stray"}}, nil
	}
	l = &Loop{Crew: map[string]contract.Crewmate{ownerOf(b): idleCrew{}}}
	return
}

// pausesOf is the paused:* causes on ids' beads in the graph, as "id cause", in id then rank order.
func pausesOf(g *bdtest.Fake, ids ...string) []string {
	var out []string
	for _, id := range ids {
		for _, c := range bd.PausedCauses(g.Bead(id)) {
			out = append(out, id+" "+c)
		}
	}
	return out
}

// labelWrites is how many AddLabels calls the graph saw on id: a repeated pause is one more
// write that leaves the same labels, so only the call count tells it from a single one.
func labelWrites(g *bdtest.Fake, id string) int {
	n := 0
	for _, c := range g.Calls() {
		if c == "AddLabels "+id {
			n++
		}
	}
	return n
}

// 3 consecutive foreign holds pause the bead once: paused:foreign-hold, and
// effort.paused at Warn {cause foreign-hold, branch, holder, skips=3}
// (ADR 0055 §2/§4). The count then restarts.
func TestThreeHoldsPause(t *testing.T) {
	evs := captureEvents(t)
	h := dispatch.CutHeld
	l, b, g := holdLoop(t, h, h, h, h, h)
	play(l, b, 5)
	if want := []string{"mc-r foreign-hold"}; !slices.Equal(pausesOf(g, b.ID), want) || labelWrites(g, b.ID) != 1 {
		t.Fatalf("pauses = %q in %d writes, want %q in one", pausesOf(g, b.ID), labelWrites(g, b.ID), want)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"effort.paused"}) {
		t.Fatalf("events = %v, want one effort.paused", got)
	}
	if e := (*evs)[0]; e.Level != slog.LevelWarn || e.Attrs["branch"] != "chart/mc-c" || e.Attrs["holder"] != "/home/u/stray" || e.Attrs["skips"] != 3 || e.Attrs["cause"] != bd.PausedForeignHold || e.Attrs["bead"] != b.ID || e.Attrs["effort"] == nil {
		t.Errorf("effort.paused = %+v", e)
	}
}

// Any non-held cut outcome (success, own contention, failed cut) resets the count,
// so only an unbroken run of 3 holds pauses (ADR 0055 §4).
func TestHoldCountResets(t *testing.T) {
	h := dispatch.CutHeld
	for _, reset := range []dispatch.Cut{dispatch.CutOK, dispatch.CutBusy, dispatch.CutFailed} {
		l, b, g := holdLoop(t, h, h, reset, h, h)
		play(l, b, 5)
		if got := pausesOf(g, b.ID); len(got) != 0 {
			t.Errorf("cut %v between holds: pauses = %q, want none", reset, got)
		}
	}
}

// step is one scripted effort return: its cut outcome and Dispatch's error.
type step struct {
	cut      dispatch.Cut
	err      error
	manual   bool // the release re-read showed paused:manual (an abort)
	stranded bool // the integrate backstop hit a conflict
	limited  bool // the effort hit the Plan usage limit
}

var (
	stepOK     = step{cut: dispatch.CutOK, err: nil}
	stepFailed = step{cut: dispatch.CutOK, err: errors.New("handler exploded")}
	stepCutErr = step{cut: dispatch.CutFailed, err: errors.New("cut failed")}
	stepBusy   = step{cut: dispatch.CutBusy, err: errors.New("unclaim failed")}
	stepHeld   = step{cut: dispatch.CutHeld, err: errors.New("unclaim failed")}
	stepAbort  = step{cut: dispatch.CutOK, err: errors.New("exit status -1"), manual: true}
	stepStrand = step{cut: dispatch.CutOK, err: nil, stranded: true}
	stepLimit  = step{cut: dispatch.CutOK, err: errors.New("usage limit"), limited: true}
)

// failLoop is holdLoop with each l.dispatch(b) returning the next scripted step,
// errors included.
func failLoop(t *testing.T, steps ...step) (l *Loop, b bd.Bead, g *bdtest.Fake) {
	t.Helper()
	l, b, g = holdLoop(t)
	i := 0
	runEffort = func(contract.Ctx, contract.Crewmate, bd.Bead, io.Writer, string, dispatch.InflightFunc) (dispatch.Outcome, error) {
		i++
		o := dispatch.Outcome{Cut: steps[i-1].cut, Branch: "chart/mc-c", Aborted: steps[i-1].manual, Stranded: steps[i-1].stranded}
		if steps[i-1].limited {
			o.Limit = &contract.Limit{Source: "fallback"}
		}
		return o, steps[i-1].err
	}
	return
}

// play dispatches b n times, waiting out each effort.
func play(l *Loop, b bd.Bead, n int) {
	for range n {
		l.dispatch(b)
		l.wg.Wait()
	}
}

// 3 consecutive failed efforts — a failed cut or a CutOK effort that returned an
// error — pause the bead once: paused:failing, and effort.paused at Warn {cause
// failing, failures 3, the last error} (ADR 0078 §2). The count then restarts.
func TestThreeFailuresPause(t *testing.T) {
	evs := captureEvents(t)
	l, b, g := failLoop(t, stepCutErr, stepCutErr, stepFailed, stepCutErr, stepFailed)
	play(l, b, 5)
	if want := []string{"mc-r failing"}; !slices.Equal(pausesOf(g, b.ID), want) || labelWrites(g, b.ID) != 1 {
		t.Fatalf("pauses = %q in %d writes, want %q in one", pausesOf(g, b.ID), labelWrites(g, b.ID), want)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"effort.paused"}) {
		t.Fatalf("events = %v, want one effort.paused", got)
	}
	if e := (*evs)[0]; e.Level != slog.LevelWarn || e.Attrs["cause"] != bd.PausedFailing || e.Attrs["failures"] != 3 || e.Attrs["error"] != "handler exploded" || e.Attrs["bead"] != b.ID || e.Attrs["effort"] == nil {
		t.Errorf("effort.paused = %+v", e)
	}
}

// An Approval reaching PauseAfter failures gets auto-approve:failed instead of
// paused:failing, and its count restarts; limits, aborts and held cuts don't
// count (Spec D6, ADR 0341).
func TestThreeApprovalFailuresWriteFallbackMarker(t *testing.T) {
	for _, c := range []struct {
		name  string
		steps []step
		mark  bool
	}{
		{"three failures", []step{stepFailed, stepCutErr, stepFailed}, true},
		{"clean return resets", []step{stepFailed, stepFailed, stepOK, stepFailed}, false},
		{"limits don't count", []step{stepLimit, stepLimit, stepLimit}, false},
		{"aborts don't count", []step{stepAbort, stepAbort, stepAbort}, false},
		{"held doesn't count", []step{stepHeld, stepHeld, stepHeld}, false},
	} {
		l, b, g := failLoop(t, c.steps...)
		b.Kind = contract.KindApproval
		g.Seed(b)
		l.Crew = map[string]contract.Crewmate{ownerOf(b): idleCrew{}}
		play(l, b, len(c.steps))
		if got := g.Bead(b.ID).HasLabel(registry.AutoApproveFailedLabel); got != c.mark {
			t.Errorf("%s: labels = %q, want marker %v", c.name, g.Bead(b.ID).Labels, c.mark)
		}
		if got := pausesOf(g, b.ID); slices.Contains(got, b.ID+" failing") {
			t.Errorf("%s: pauses = %q, want no failing pause for an Approval", c.name, got)
		}
	}
}

// The Approval fallback logs effort.fell_back at Warn with the last error, so a
// human can see why the Approval came back.
func TestApprovalFallbackLogsLastError(t *testing.T) {
	evs := captureEvents(t)
	l, b, g := failLoop(t, stepFailed, stepCutErr, stepFailed)
	b.Kind = contract.KindApproval
	g.Seed(b)
	l.Crew = map[string]contract.Crewmate{ownerOf(b): idleCrew{}}
	play(l, b, 3)
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"effort.fell_back"}) {
		t.Fatalf("events = %v, want one effort.fell_back", got)
	}
	if e := (*evs)[0]; e.Level != slog.LevelWarn || e.Attrs["cause"] != registry.AutoApproveFailedLabel || e.Attrs["failures"] != 3 || e.Attrs["error"] != "handler exploded" || e.Attrs["bead"] != b.ID {
		t.Errorf("effort.fell_back = %+v", e)
	}
}

// notLanded stubs landedBase to report every Checkpoint unlanded, as the real repo does for one
// still being built: a graph with an open Checkpoint in its ready list reads it each tick.
func notLanded(t *testing.T) {
	t.Helper()
	oLanded := landedBase
	t.Cleanup(func() { landedBase = oLanded })
	landedBase = func(string) (string, error) { return "", git.ErrNotLanded }
}

// writesSince is the label writes the graph saw after its first from calls, as "pause id" (an
// add) or "unpause id" (a remove), in call order.
func writesSince(g *bdtest.Fake, from int) []string {
	var out []string
	for _, c := range g.Calls()[from:] {
		if id, ok := strings.CutPrefix(c, "AddLabels "); ok {
			out = append(out, "pause "+id)
		} else if id, ok := strings.CutPrefix(c, "RemoveLabel "); ok {
			out = append(out, "unpause "+id)
		}
	}
	return out
}

// A latch whose Jira read keeps failing is paused like any bead (Spec mc-8ymw.9 D5).
func TestThreeFailedLatchChecksPause(t *testing.T) {
	l, b, g := failLoop(t, stepCutErr, stepCutErr, stepFailed)
	b.Kind = contract.KindLatch
	g.Seed(b)
	l.Crew = map[string]contract.Crewmate{ownerOf(b): idleCrew{}}
	play(l, b, 3)
	if want := []string{b.ID + " failing"}; !slices.Equal(pausesOf(g, b.ID), want) {
		t.Fatalf("pauses = %q, want %q", pausesOf(g, b.ID), want)
	}
}

// A latch check that paused itself unmet returned nil (stepOK), so it resets the
// failing tally rather than adding to it: two failures, an unmet check, two more
// failures write no paused:failing.
func TestUnmetLatchCheckResetsFailingCount(t *testing.T) {
	l, b, g := failLoop(t, stepFailed, stepFailed, stepOK, stepFailed, stepFailed)
	b.Kind = contract.KindLatch
	g.Seed(b)
	l.Crew = map[string]contract.Crewmate{ownerOf(b): idleCrew{}}
	play(l, b, 5)
	if got := pausesOf(g, b.ID); len(got) != 0 {
		t.Fatalf("pauses = %q, want none", got)
	}
}

// A clean return resets the failure count; busy and held skips (even ones whose
// unclaim errored) neither add nor reset, so a held/failed alternation pauses on
// the 3rd failure (ADR 0078 §2).
func TestFailureCount(t *testing.T) {
	for _, c := range []struct {
		name  string
		steps []step
		pause bool
	}{
		{"success resets", []step{stepFailed, stepFailed, stepOK, stepFailed, stepFailed}, false},
		{"busy skips", []step{stepFailed, stepBusy, stepFailed, stepBusy, stepBusy, stepBusy}, false},
		{"busy then fail", []step{stepFailed, stepBusy, stepFailed, stepBusy, stepFailed}, true},
		{"held alternation", []step{stepHeld, stepFailed, stepHeld, stepFailed, stepHeld, stepFailed}, true},
		{"aborts skip", []step{stepFailed, stepAbort, stepFailed, stepAbort, stepAbort}, false}, // ADR 0083 §8
		{"abort then fail", []step{stepFailed, stepAbort, stepFailed, stepFailed}, true},
		// A backstop conflict neither counts nor resets (Spec FR 43).
		{"stranded doesn't reset", []step{stepFailed, stepFailed, stepStrand, stepFailed}, true},
		{"stranded doesn't count", []step{stepStrand, stepStrand, stepStrand}, false},
		// A limited effort neither counts nor resets (Spec FR 11).
		{"limited doesn't count", []step{stepLimit, stepLimit, stepLimit}, false},
		{"limited doesn't reset", []step{stepFailed, stepFailed, stepLimit, stepFailed}, true},
	} {
		l, b, g := failLoop(t, c.steps...)
		play(l, b, len(c.steps))
		if got := slices.Contains(pausesOf(g, b.ID), "mc-r failing"); got != c.pause {
			t.Errorf("%s: pauses = %q, want failing pause %v", c.name, pausesOf(g, b.ID), c.pause)
		}
	}
}

// A failed pause write logs loop.tick_failed and keeps the count, so the next
// failure retries the write.
func TestFailingPauseWriteRetries(t *testing.T) {
	evs := captureEvents(t)
	l, b, g := failLoop(t, stepFailed, stepFailed, stepFailed, stepFailed)
	g.FailOn("AddLabels", b.ID, errors.New("bd down"))
	play(l, b, 3) // the third failure's pause write fails: logged, the count kept
	if got := pausesOf(g, b.ID); len(got) != 0 {
		t.Fatalf("pauses = %q after a failed write, want none", got)
	}
	g.Heal("AddLabels", b.ID)
	play(l, b, 1)
	if want := []string{"mc-r failing"}; labelWrites(g, b.ID) != 2 || !slices.Equal(pausesOf(g, b.ID), want) {
		t.Fatalf("writes = %d, pauses = %q; want 2 writes, %q", labelWrites(g, b.ID), pausesOf(g, b.ID), want)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"loop.tick_failed", "effort.paused"}) {
		t.Fatalf("events = %v, want loop.tick_failed then effort.paused", got)
	}
	if e := (*evs)[1]; e.Attrs["failures"] != 4 {
		t.Errorf("effort.paused failures = %v, want 4", e.Attrs["failures"])
	}
}

// Each tick lifts paused:foreign-hold off a bead whose branch is no longer
// foreign-held and logs effort.resumed {cause foreign-hold, branch}; a still-held
// bead stays paused and a manual or failing pause is never looked at (ADR 0055 §5,
// ADR 0078). A bead with both labels loses only foreign-hold, staying paused by the
// other. No claim is touched.
func TestAutoClearForeignHold(t *testing.T) {
	evs := captureEvents(t)
	oClaim, oHeld := claimBead, foreignHeld
	t.Cleanup(func() { claimBead, foreignHeld = oClaim, oHeld })
	paused := func(id string, causes ...string) bd.Bead {
		b := bd.Bead{ID: id, Kind: contract.KindResearch, Status: "open", Parent: "mc-c"}
		for _, c := range causes {
			b.Labels = append(b.Labels, "paused:"+c)
		}
		return b
	}
	g := bdtest.New(t, bd.Bead{ID: "mc-c", Kind: contract.KindChart, Status: "open"},
		paused("free", bd.PausedForeignHold), paused("held", bd.PausedForeignHold), paused("man", bd.PausedManual),
		paused("both", bd.PausedForeignHold, bd.PausedManual), paused("fail", bd.PausedFailing),
		paused("fboth", bd.PausedForeignHold, bd.PausedFailing))
	claimBead = func(b bd.Bead) (*liveness.Hold, error) { t.Errorf("claimed %s", b.ID); return nil, nil }
	var looked []string
	foreignHeld = func(b bd.Bead, _ dispatch.InflightFunc) (string, bool, error) {
		looked = append(looked, b.ID)
		return "chart/mc-c", b.ID == "held", nil
	}

	l := &Loop{}
	if err := l.tick(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(looked, []string{"both", "fboth", "free", "held"}) {
		t.Errorf("looked up %v, want only the foreign-hold pauses", looked)
	}
	want := []string{"both manual", "fail failing", "fboth failing", "held foreign-hold", "man manual"}
	if got := pausesOf(g, "both", "fail", "fboth", "free", "held", "man"); !slices.Equal(got, want) {
		t.Errorf("pauses left %v, want only the freed beads' foreign-hold lifted: %v", got, want)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"effort.resumed", "effort.resumed", "effort.resumed"}) {
		t.Fatalf("events = %v, want three effort.resumed", got)
	}
	if e := (*evs)[0]; e.Level != slog.LevelInfo || e.Attrs["branch"] != "chart/mc-c" || e.Attrs["cause"] != bd.PausedForeignHold || e.Attrs["bead"] != "both" {
		t.Errorf("effort.resumed = %+v", e)
	}
}

// profiledCtx is a dispatch.Profiled Ctx whose kinds in bad resolve unrunnable
// (kind → reason) on the "deepseek" profile, every other kind runnable.
type profiledCtx struct {
	bad map[contract.Kind]string
	err error // returned instead of the bad reason, when set
}

func (profiledCtx) Harness() contract.Harness { return nil }
func (c profiledCtx) ForKind(k contract.Kind) (contract.Ctx, string, error) {
	if r, ok := c.bad[k]; ok {
		if c.err != nil {
			return nil, "deepseek", c.err
		}
		return nil, "deepseek", errors.New(r)
	}
	return c, "deepseek", nil
}

// A refusal that carries its file logs it as profile.unusable's path attr.
func TestAdmitLogsPathAttr(t *testing.T) {
	evs := captureEvents(t)
	b := bd.Bead{ID: "mc-r", Kind: contract.KindResearch}
	ctx := profiledCtx{bad: map[contract.Kind]string{b.Kind: "x"}}
	ctx.err = &agentprofile.FileError{Path: "/w/c.toml", Err: errors.New("bad (from c.toml)")}
	if _, err := dispatch.Admit(ctx, b, func(string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if e := (*evs)[0]; e.Attrs["path"] != "/w/c.toml" || e.Attrs["reason"] != "bad (from c.toml)" {
		t.Errorf("profile.unusable = %+v", e)
	}
}

// An unrunnable Agent Profile pauses the bead paused:profile before any claim or
// effort (ADR 0123 §3, §6): profile.unusable at Warn {bead, kind, profile,
// reason, launch afk}, then effort.paused {cause profile}, and no effort.failed.
func TestUnrunnableProfilePausesBeforeClaim(t *testing.T) {
	evs := captureEvents(t)
	oClaim, oRun := claimBead, runEffort
	t.Cleanup(func() { claimBead, runEffort = oClaim, oRun })
	b := bd.Bead{ID: "mc-r", Kind: contract.KindResearch, Status: "open", Parent: "mc-c"}
	g := bdtest.New(t, b, bd.Bead{ID: "mc-c", Kind: contract.KindChart, Status: "open"})
	claimBead = func(bd.Bead) (*liveness.Hold, error) { t.Error("claimed an unrunnable bead"); return nil, nil }
	runEffort = func(contract.Ctx, contract.Crewmate, bd.Bead, io.Writer, string, dispatch.InflightFunc) (dispatch.Outcome, error) {
		t.Error("ran an effort on an unrunnable profile")
		return dispatch.Outcome{}, nil
	}
	l := &Loop{Ctx: profiledCtx{bad: map[contract.Kind]string{b.Kind: "not declared"}}, Crew: map[string]contract.Crewmate{ownerOf(b): idleCrew{}}}
	l.dispatch(b)
	l.wg.Wait()
	if got := pausesOf(g, b.ID); !slices.Equal(got, []string{"mc-r profile"}) {
		t.Fatalf("pauses = %q, want mc-r profile", got)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"profile.unusable", "effort.paused"}) {
		t.Fatalf("events = %v, want profile.unusable then effort.paused", got)
	}
	if e := (*evs)[0]; e.Level != slog.LevelWarn || e.Attrs["bead"] != "mc-r" || e.Attrs["kind"] != string(b.Kind) || e.Attrs["profile"] != "deepseek" || e.Attrs["reason"] != "not declared" || e.Attrs["launch"] != "afk" {
		t.Errorf("profile.unusable = %+v", e)
	} else if _, ok := e.Attrs["path"]; ok {
		t.Errorf("undeclared profile.unusable carries path %v", e.Attrs["path"])
	}
	if e := (*evs)[1]; e.Level != slog.LevelWarn || e.Attrs["cause"] != bd.PausedProfile || e.Attrs["bead"] != "mc-r" {
		t.Errorf("effort.paused = %+v", e)
	}
}

// Each tick lifts paused:profile off a ready bead whose kind resolves runnable
// again, logging effort.resumed {cause profile} (ADR 0123 §3); a still-unrunnable
// kind stays paused, and manual or failing pauses are never touched. A bead
// carrying profile and manual loses only profile.
func TestAutoClearProfile(t *testing.T) {
	evs := captureEvents(t)
	oClaim := claimBead
	t.Cleanup(func() { claimBead = oClaim })
	paused := func(id string, k contract.Kind, causes ...string) bd.Bead {
		b := bd.Bead{ID: id, Kind: k, Status: "open", Parent: "mc-c"}
		for _, c := range causes {
			b.Labels = append(b.Labels, "paused:"+c)
		}
		return b
	}
	r, s := contract.KindResearch, contract.KindSpec
	g := bdtest.New(t, bd.Bead{ID: "mc-c", Kind: contract.KindChart, Status: "open"},
		paused("fixed", r, bd.PausedProfile),
		paused("broken", s, bd.PausedProfile),
		paused("man", r, bd.PausedManual),
		paused("fail", r, bd.PausedFailing),
		paused("both", r, bd.PausedProfile, bd.PausedManual))
	claimBead = func(b bd.Bead) (*liveness.Hold, error) { t.Errorf("claimed %s", b.ID); return nil, nil }

	l := &Loop{Ctx: profiledCtx{bad: map[contract.Kind]string{s: "claude not on PATH"}}}
	if err := l.tick(); err != nil {
		t.Fatal(err)
	}
	want := []string{"both manual", "broken profile", "fail failing", "man manual"}
	if got := pausesOf(g, "both", "broken", "fail", "fixed", "man"); !slices.Equal(got, want) {
		t.Errorf("pauses left %v, want only the fixed kinds' profile pause lifted: %v", got, want)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"effort.resumed", "effort.resumed"}) {
		t.Fatalf("events = %v, want two effort.resumed", got)
	}
	if e := (*evs)[0]; e.Level != slog.LevelInfo || e.Attrs["cause"] != bd.PausedProfile || e.Attrs["bead"] != "both" {
		t.Errorf("effort.resumed = %+v", e)
	}
}

// nix stubs the mainline seams for a watched pinned loop at l.Rev "r0" whose store
// dir is /nix/store/old-mugicrew: the source's main reads the returned setter's
// last value, and eval and build count their calls before running the given funcs.
func nix(t *testing.T, l *Loop, eval, build func(ctx context.Context, rev string) (string, error)) (setMain func(string), evals, builds *atomic.Int32) {
	t.Helper()
	oMain, oEval, oBuild := mainRev, evalOutPath, buildRev
	t.Cleanup(func() { mainRev, evalOutPath, buildRev = oMain, oEval, oBuild })
	l.Rev, l.Bin, l.SourceDir, l.CommonDir, l.Watch = "r0", "/nix/store/old-mugicrew/bin/mugicrew", "/source", "/common", true
	var main atomic.Value
	main.Store("r0")
	evals, builds = &atomic.Int32{}, &atomic.Int32{}
	mainRev = func(dir string) (string, error) {
		if dir != l.SourceDir {
			t.Errorf("mainRev(%q); want the loop's source dir", dir)
		}
		return main.Load().(string), nil
	}
	evalOutPath = func(ctx context.Context, _, rev string) (string, error) { evals.Add(1); return eval(ctx, rev) }
	buildRev = func(ctx context.Context, _, _, rev string) (string, error) { builds.Add(1); return build(ctx, rev) }
	return func(r string) { main.Store(r) }, evals, builds
}

// idle empties the graph, so the loop ticks with nothing ready.
func idle(g polls, l *Loop) *Loop {
	g.Replace()
	return l
}

// buildEvents are evs' build.* events.
func buildEvents(evs []eventlogtest.Event) []eventlogtest.Event {
	var out []eventlogtest.Event
	for _, e := range evs {
		if strings.HasPrefix(e.Name, "build.") {
			out = append(out, e)
		}
	}
	return out
}

// firstPoll's channel closes once the loop has read the ready list on g. Run reads
// the watched binary's identity and runs the first checkUpgrade before it first polls,
// so a closed channel means both are done. (The first State is no such sign: it is
// reported before the identity is read.)
func firstPoll(t *testing.T, g polls) <-chan struct{} {
	first, quit := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(quit) })
	go func() {
		for g.Load() == 0 {
			select {
			case <-quit:
				return
			case <-time.After(time.Millisecond):
			}
		}
		close(first)
	}()
	return first
}

// waitFor spins until cond holds; a loaded host only slows it, and go test's own
// timeout is the backstop.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for !cond() {
		time.Sleep(time.Millisecond)
	}
}

// stopAfterTicks runs l for a few ticks, then stops it.
func stopAfterTicks(t *testing.T, l *Loop) {
	t.Helper()
	sig := make(chan os.Signal, 2)
	errc, _ := run(t, l, sig)
	time.Sleep(20 * time.Millisecond)
	sig <- syscall.SIGTERM
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
}

// An unwatched pinned loop never checks for a new build: no mainline read, eval or
// build, however the source's main moves (Spec FR22, ADR 0090 §4).
func TestUnwatchedPinnedLoopNeverChecks(t *testing.T) {
	evs := captureEvents(t)
	l, _, _, release, g := blockingLoop(t)
	close(release)
	setMain, evals, builds := nix(t, idle(g, l), newOutPath, noBuild)
	l.Watch = false
	setMain("r1")
	var reads atomic.Int32
	mainRev = func(string) (string, error) { reads.Add(1); return "r1", nil }
	stopAfterTicks(t, l)
	if reads.Load() != 0 || evals.Load() != 0 || builds.Load() != 0 || len(buildEvents(*evs)) != 0 {
		t.Fatalf("reads=%d evals=%d builds=%d build events=%v; want none", reads.Load(), evals.Load(), builds.Load(), buildEvents(*evs))
	}
}

// A watched loop follows its source repo, never the Workspace: the Workspace's
// mainline moving (a land, a fetch) triggers no eval or build (Spec FR21).
func TestWorkspaceMainlineMovingTriggersNothing(t *testing.T) {
	evs := captureEvents(t)
	l, _, _, release, g := blockingLoop(t)
	close(release)
	_, evals, builds := nix(t, idle(g, l), newOutPath, noBuild)
	mainRev = func(dir string) (string, error) {
		if dir == l.CommonDir {
			return "workspace-moved", nil
		}
		return "r0", nil
	}
	stopAfterTicks(t, l)
	if evals.Load() != 0 || builds.Load() != 0 || len(buildEvents(*evs)) != 0 {
		t.Fatalf("evals=%d builds=%d build events=%v; want none", evals.Load(), builds.Load(), buildEvents(*evs))
	}
}

var noBuild = func(context.Context, string) (string, error) { return "", errors.New("unexpected build") }

// Main moved but its outPath is this image's store dir: Rev is rewritten to main,
// with no build and no event (ADR 0062 §2), and the loop doesn't re-eval.
func TestUnchangedOutPathRewritesRev(t *testing.T) {
	evs := captureEvents(t)
	l, _, _, release, g := blockingLoop(t)
	defer close(release)
	setMain, evals, builds := nix(t, idle(g, l), func(context.Context, string) (string, error) { return "/nix/store/old-mugicrew", nil }, noBuild)
	setMain("r1")
	sig := make(chan os.Signal, 2)
	errc, states := run(t, l, sig)
	if got := []State{<-states, <-states}; !reflect.DeepEqual(got, []State{{State: "on", Rev: "r0"}, {State: "on", Rev: "r1"}}) {
		t.Fatalf("States = %+v; want on @r0, on @r1", got)
	}
	time.Sleep(20 * time.Millisecond)
	sig <- syscall.SIGTERM
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
	if s := <-states; s.State != "draining" || s.Rev != "r1" {
		t.Fatalf("draining State = %+v; want @r1", s)
	}
	if evals.Load() != 1 || builds.Load() != 0 || len(buildEvents(*evs)) != 0 {
		t.Fatalf("evals=%d builds=%d build events=%v; want 1, 0, none", evals.Load(), builds.Load(), buildEvents(*evs))
	}
}

// A failed build is build.started then build.failed (rev, dur_ms, the last 4 KiB
// of nix's stderr from a line boundary), reported as FailedRev on an on loop, and
// not retried until main moves (ADR 0062 §3).
func TestFailedBuildIsStaleUntilMainMoves(t *testing.T) {
	evs := captureEvents(t)
	l, _, _, release, g := blockingLoop(t)
	defer close(release)
	stderr := strings.Repeat("error: long nix log line\n", 400) + "error: builder failed"
	setMain, evals, builds := nix(t, idle(g, l),
		func(context.Context, string) (string, error) { return "/nix/store/new-mugicrew", nil },
		func(context.Context, string) (string, error) { return "", errors.New(stderr) })
	setMain("r1")
	sig := make(chan os.Signal, 2)
	errc, states := run(t, l, sig)
	if got := []State{<-states, <-states}; !reflect.DeepEqual(got, []State{{State: "on", Rev: "r0"}, {State: "on", Rev: "r0", FailedRev: "r1"}}) {
		t.Fatalf("States = %+v; want on @r0, on @r0 failed r1", got)
	}
	time.Sleep(20 * time.Millisecond)
	if evals.Load() != 1 || builds.Load() != 1 {
		t.Fatalf("evals=%d builds=%d; want a failed rev never retried", evals.Load(), builds.Load())
	}
	setMain("r2")
	if s := <-states; !reflect.DeepEqual(s, State{State: "on", Rev: "r0", FailedRev: "r2"}) {
		t.Fatalf("State = %+v; want on @r0 failed r2", s)
	}
	sig <- syscall.SIGTERM
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
	got := buildEvents(*evs)
	if names := eventlogtest.Names(got); !slices.Equal(names, []string{"build.started", "build.failed", "build.started", "build.failed"}) {
		t.Fatalf("events = %v; want started, failed per rev", names)
	}
	if got[0].Attrs["rev"] != "r1" || got[1].Attrs["rev"] != "r1" || got[3].Attrs["rev"] != "r2" || got[1].Level != slog.LevelError {
		t.Fatalf("events = %+v; want r1, r1 (Error), …, r2", got)
	}
	msg, _ := got[1].Attrs["err"].(string)
	if len(msg) > 4<<10 || !strings.HasPrefix(msg, "error: long") || !strings.HasSuffix(msg, "builder failed") {
		t.Fatalf("build.failed err = %d bytes %q…; want ≤4 KiB tail from a line boundary", len(msg), msg[:min(40, len(msg))])
	}
	if _, ok := got[1].Attrs["dur_ms"]; !ok {
		t.Fatal("build.failed has no dur_ms")
	}
}

// A failed eval is build.failed too, with no build.started (ADR 0062 §8).
func TestFailedEvalIsBuildFailed(t *testing.T) {
	evs := captureEvents(t)
	l, _, _, release, g := blockingLoop(t)
	defer close(release)
	setMain, _, builds := nix(t, idle(g, l), func(context.Context, string) (string, error) { return "", errors.New("error: flake has no mugicrew") }, noBuild)
	setMain("r1")
	sig := make(chan os.Signal, 2)
	errc, states := run(t, l, sig)
	if got := []State{<-states, <-states}; !reflect.DeepEqual(got, []State{{State: "on", Rev: "r0"}, {State: "on", Rev: "r0", FailedRev: "r1"}}) {
		t.Fatalf("States = %+v; want on @r0, on @r0 failed r1", got)
	}
	sig <- syscall.SIGTERM
	<-errc
	got := buildEvents(*evs)
	if len(got) != 1 || got[0].Name != "build.failed" || got[0].Attrs["rev"] != "r1" || got[0].Attrs["err"] != "error: flake has no mugicrew" || builds.Load() != 0 {
		t.Fatalf("events = %+v builds=%d; want one build.failed r1 with nix's error, no build", got, builds.Load())
	}
}

// A build still running doesn't block dispatch, and a stop cancels it (the nix
// child's ctx) without waiting for it to return (ADR 0064 §5): no build.done or
// build.failed follows.
func TestBuildInFlightKeepsDispatchingAndStopCancelsIt(t *testing.T) {
	evs := captureEvents(t)
	l, b, started, release, g := blockingLoop(t)
	g.Mutate(b.ID, func(x *bd.Bead) { x.Status = "deferred" }) // not ready until the build is under way
	inBuild, cancelled, never := make(chan struct{}), make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(never) })
	setMain, _, _ := nix(t, l,
		func(context.Context, string) (string, error) { return "/nix/store/new-mugicrew", nil },
		func(ctx context.Context, _ string) (string, error) {
			close(inBuild)
			<-ctx.Done()
			close(cancelled)
			<-never // a nix child that never exits on its own
			return "", ctx.Err()
		})
	go func() { // b turns ready once, when the build is under way
		select {
		case <-inBuild:
			g.Mutate(b.ID, func(x *bd.Bead) { x.Status = "open" })
		case <-never:
		}
	}()
	setMain("r1")
	sig := make(chan os.Signal, 2)
	errc, _ := run(t, l, sig)
	<-started
	sig <- syscall.SIGTERM
	<-cancelled
	close(release)
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
	if got := eventlogtest.Names(buildEvents(*evs)); !slices.Equal(got, []string{"build.started"}) {
		t.Fatalf("build events = %v; want only build.started", got)
	}
}

// tail keeps whole lines of the last n bytes, including one starting exactly at the cut.
func TestTailCutsAtLineBoundary(t *testing.T) {
	for _, c := range []struct{ s, want string }{
		{"short", "short"},
		{"aaaa\nbb\ncc", "bb\ncc"}, // last 5 = "\nbb\ncc"[1:]: "bb\ncc" starts right after a newline
		{"aaaa\nbbbcc", "bbbcc"},
		{"aaaaabbbcc", "bbbcc"}, // no newline: a raw cut
	} {
		if got := tail(c.s, 5); got != c.want {
			t.Errorf("tail(%q, 5) = %q; want %q", c.s, got, c.want)
		}
	}
}

// result is one Run's return.
type result struct {
	r   *Restart
	err error
}

// runFull is run, keeping Run's *Restart.
func runFull(t *testing.T, l *Loop, sig chan os.Signal) (<-chan result, <-chan State) {
	t.Helper()
	res, states, done := make(chan result, 1), make(chan State, 16), make(chan struct{})
	stopAtEnd(t, sig, states, done)
	go func() {
		defer close(done)
		r, err := l.Run(sig, func(s State) { states <- s })
		res <- result{r, err}
	}()
	return res, states
}

const newBin = "/nix/store/new-mugicrew/bin/mugicrew"

// newOutPath evaluates every rev to a store dir other than the loop's.
func newOutPath(context.Context, string) (string, error) { return "/nix/store/new-mugicrew", nil }

// Main moving mid-build still restarts onto the build already made, once: Run
// drains for it with nothing in flight and returns Restart{r1} at once, logging
// build.started, build.done, loop.draining restart_to=r1 (ADR 0062 §4–5).
func TestMainMovingMidBuildRestartsOntoFirst(t *testing.T) {
	evs := captureEvents(t)
	l, _, _, release, g := blockingLoop(t)
	defer close(release)
	var setMain func(string)
	setMain, evals, builds := nix(t, idle(g, l), newOutPath, func(_ context.Context, rev string) (string, error) {
		setMain("r2") // main moves again while r1 builds
		time.Sleep(20 * time.Millisecond)
		return newBin, nil
	})
	setMain("r1")
	res, states := runFull(t, l, make(chan os.Signal, 2))
	got := <-res
	if got.err != nil || !reflect.DeepEqual(got.r, &Restart{Rev: "r1", Bin: newBin}) {
		t.Fatalf("Run = %+v, %v; want Restart{r1 %s}", got.r, got.err, newBin)
	}
	if evals.Load() != 1 || builds.Load() != 1 {
		t.Fatalf("evals=%d builds=%d; want one of each", evals.Load(), builds.Load())
	}
	var last State
	for len(states) > 0 {
		last = <-states
	}
	if !reflect.DeepEqual(last, State{State: "draining", Inflight: []bd.Bead{}, Rev: "r0", RestartTo: "r1"}) {
		t.Fatalf("last State = %+v; want draining @r0 restart_to r1", last)
	}
	if names := eventlogtest.Names(*evs); !slices.Equal(names, []string{"build.started", "build.done", "loop.draining"}) {
		t.Fatalf("events = %v; want build.started, build.done, loop.draining", names)
	}
	if d := (*evs)[1].Attrs; d["rev"] != "r1" || d["store_path"] != "/nix/store/new-mugicrew" {
		t.Fatalf("build.done = %v; want r1 at the new store dir", d)
	}
	if a := (*evs)[2].Attrs; a["restart_to"] != "r1" || a["inflight"] != 0 {
		t.Fatalf("loop.draining = %v; want restart_to=r1 inflight=0", a)
	}
}

// restartDraining starts a pinned loop that dispatches b, then builds main r1 and
// drains for a restart onto it with b in flight; it returns once the restart
// drain is reported.
func restartDraining(t *testing.T) (l *Loop, b bd.Bead, sig chan os.Signal, res <-chan result, states <-chan State, release chan struct{}, setMain func(string), evals *atomic.Int32) {
	t.Helper()
	l, b, started, release, _ := blockingLoop(t)
	dispatched := make(chan struct{})
	setMain, evals, _ = nix(t, l, newOutPath, func(context.Context, string) (string, error) {
		<-dispatched
		return newBin, nil
	})
	setMain("r1")
	sig = make(chan os.Signal, 2)
	res, states = runFull(t, l, sig)
	<-started
	close(dispatched)
	want := State{State: "draining", Inflight: []bd.Bead{b}, Rev: "r0", RestartTo: "r1"}
	for s := range states {
		if reflect.DeepEqual(s, want) {
			return
		}
		if s.State != "on" {
			t.Fatalf("State = %+v; want on until %+v", s, want)
		}
	}
	return
}

// Main moving mid-drain runs no new eval, and the drain still ends in Restart{r1}
// once the in-flight effort finishes (ADR 0062 §4).
func TestMainMovingMidDrainRunsNoEval(t *testing.T) {
	captureEvents(t)
	l, _, _, res, states, release, setMain, evals := restartDraining(t)
	setMain("r2")
	time.Sleep(20 * time.Millisecond)
	if evals.Load() != 1 {
		t.Fatalf("evals = %d; want none while restart-draining", evals.Load())
	}
	close(release)
	if got := <-res; got.err != nil || got.r == nil || got.r.Rev != "r1" {
		t.Fatalf("Run = %+v, %v; want Restart{r1}", got.r, got.err)
	}
	if s := <-states; !reflect.DeepEqual(s, State{State: "draining", Inflight: []bd.Bead{}, Rev: l.Rev, RestartTo: "r1"}) {
		t.Fatalf("State = %+v; want draining, none in flight, restart_to r1", s)
	}
}

// A stop during a restart drain clears RestartTo and the drain ends as a stop's
// (nil, nil); a second stop forces (ADR 0062 §6).
func TestStopDuringRestartDrain(t *testing.T) {
	captureEvents(t)
	l, b, sig, res, states, release, _, _ := restartDraining(t)
	sig <- syscall.SIGTERM
	if s := <-states; !reflect.DeepEqual(s, State{State: "draining", Inflight: []bd.Bead{b}, Rev: l.Rev}) {
		t.Fatalf("State after a stop = %+v; want draining [%s], no restart_to", s, b.ID)
	}
	close(release)
	if got := <-res; got.r != nil || got.err != nil {
		t.Fatalf("Run = %+v, %v; want nil, nil", got.r, got.err)
	}

	captureEvents(t)
	_, _, sig, res, states, release, _, _ = restartDraining(t)
	defer close(release)
	sig <- syscall.SIGTERM
	<-states
	sig <- syscall.SIGTERM
	if got := <-res; got.r != nil || !errors.Is(got.err, ErrForced) {
		t.Fatalf("Run = %+v, %v; want ErrForced", got.r, got.err)
	}
}

// stubStragglers seeds the tick's graph: every bead in beads, as the fake's Ready and open
// listings then derive them. It returns the fake, whose end state the sweep's closes are read from.
func stubStragglers(t *testing.T, beads ...bd.Bead) *bdtest.Fake {
	t.Helper()
	oClaim := claimBead
	t.Cleanup(func() { claimBead = oClaim })
	return bdtest.New(t, beads...)
}

// obsoleteCP is a Checkpoint the sweep closed obsolete, with reason.
func obsoleteCP(reason string) bd.Bead {
	return bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "closed", CloseReason: reason}
}

// callsTo counts the fake's calls whose verb is one of verbs.
func callsTo(g *bdtest.Fake, verbs ...string) (n int) {
	for _, c := range g.Calls() {
		if v, _, _ := strings.Cut(c, " "); slices.Contains(verbs, v) {
			n++
		}
	}
	return n
}

// Every listed child of an obsolete:-closed Checkpoint (open Critique, Approval,
// deferred Draft) is force-closed with the Checkpoint's reason before any
// dispatch, as one sweep.straggler at Warn (Spec FR11/12/15, D4).
func TestTickRetiresStragglersOfObsoleteCheckpoint(t *testing.T) {
	critique := bd.Bead{ID: "ws-crit", Kind: contract.KindCritique, Status: "open", Parent: "ws-cp"}
	approval := bd.Bead{ID: "ws-appr", Kind: contract.KindApproval, Status: "open", Parent: "ws-cp"}
	draft := bd.Bead{ID: "ws-draft", Kind: contract.KindCritique, Status: "deferred", Parent: "ws-cp"}
	reason := bd.ObsoleteReason + " Spec ws-s superseded"
	g := stubStragglers(t, obsoleteCP(reason), critique, approval, draft)
	evs := captureEvents(t)
	claimBead = func(b bd.Bead) (*liveness.Hold, error) {
		t.Errorf("claimed straggler %s", b.ID)
		return nil, errors.New("no")
	}
	crew := map[string]contract.Crewmate{ownerOf(critique): idleCrew{}, ownerOf(approval): idleCrew{}}

	if err := (&Loop{Crew: crew}).tick(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"ws-crit", "ws-appr", "ws-draft"} {
		if got := g.Bead(id); got.Status != "closed" || got.CloseReason != reason {
			t.Errorf("%s = %s %q, want closed with %q", id, got.Status, got.CloseReason, reason)
		}
	}
	var hits []eventlogtest.Event
	for _, e := range *evs {
		if e.Name == "sweep.straggler" {
			hits = append(hits, e)
		}
	}
	if len(hits) != 1 || hits[0].Level != slog.LevelWarn || hits[0].Attrs["checkpoint"] != "ws-cp" {
		t.Errorf("events = %+v, want one Warn sweep.straggler for ws-cp", *evs)
	}
}

// An open MR Watch child of an obsolete:-closed Checkpoint outlives the sweep to
// answer the MR's reviewers; every other straggler is still retired.
func TestTickSparesMRWatchOfObsoleteCheckpoint(t *testing.T) {
	critique := bd.Bead{ID: "ws-crit", Kind: contract.KindCritique, Status: "open", Parent: "ws-cp"}
	watch := bd.Bead{ID: "ws-watch", Kind: contract.KindMRWatch, Status: "open", Parent: "ws-cp"}
	g := stubStragglers(t, obsoleteCP(bd.ObsoleteReason+" x"), critique, watch)
	if err := (&Loop{Crew: map[string]contract.Crewmate{ownerOf(critique): idleCrew{}}}).tick(); err != nil {
		t.Fatal(err)
	}
	if got := g.Bead("ws-crit").Status; got != "closed" {
		t.Errorf("ws-crit = %s, want closed", got)
	}
	if got := g.Bead("ws-watch").Status; got != "open" {
		t.Errorf("ws-watch = %s, want the open Watch spared", got)
	}
}

// A child of a land-closed Checkpoint is left alone (Spec FR17).
func TestTickLeavesChildOfLandedCheckpoint(t *testing.T) {
	kid := bd.Bead{ID: "ws-crit", Kind: contract.KindCritique, Status: "deferred", Parent: "ws-cp"}
	g := stubStragglers(t, obsoleteCP("landed"), kid)
	if err := (&Loop{}).tick(); err != nil {
		t.Fatal(err)
	}
	if got := g.Bead("ws-crit").Status; got != "deferred" {
		t.Errorf("ws-crit = %s, want deferred, left alone", got)
	}
}

// A quiet tick (every parent listed) makes no extra bd read (Spec FR14).
func TestTickQuietMakesNoStragglerReads(t *testing.T) {
	cp := bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "in_progress"}
	kid := bd.Bead{ID: "ws-crit", Kind: contract.KindCritique, Status: "deferred", Parent: "ws-cp"}
	g := stubStragglers(t, cp, kid)
	if err := (&Loop{}).tick(); err != nil {
		t.Fatal(err)
	}
	if n := callsTo(g, "Show", "Close"); n != 0 {
		t.Errorf("a quiet tick made %d show or close calls: %v", n, g.Calls())
	}
}

// A backstop bd error fails the tick and dispatches nothing (Spec FR16).
func TestTickFailsOnStragglerError(t *testing.T) {
	r := bd.Bead{ID: "mc-r", Kind: contract.KindResearch, Status: "open"}
	kid := bd.Bead{ID: "ws-crit", Kind: contract.KindCritique, Status: "deferred", Parent: "ws-cp"}
	g := stubStragglers(t, obsoleteCP(bd.ObsoleteReason+" x"), r, kid)
	boom := errors.New("bd close: boom")
	g.FailOn("Show", "ws-cp", boom)
	claimBead = func(b bd.Bead) (*liveness.Hold, error) {
		t.Errorf("claimed %s past a failed backstop", b.ID)
		return nil, errors.New("no")
	}
	if err := (&Loop{Crew: map[string]contract.Crewmate{ownerOf(r): idleCrew{}}}).tick(); !errors.Is(err, boom) {
		t.Errorf("tick = %v, want the backstop error", err)
	}
}

// A failed force close of the stragglers fails the tick too, and nothing is claimed.
func TestTickFailsOnStragglerCloseError(t *testing.T) {
	r := bd.Bead{ID: "mc-r", Kind: contract.KindResearch, Status: "open"}
	kid := bd.Bead{ID: "ws-crit", Kind: contract.KindCritique, Status: "deferred", Parent: "ws-cp"}
	g := stubStragglers(t, obsoleteCP(bd.ObsoleteReason+" x"), r, kid)
	boom := errors.New("bd close: boom")
	g.FailOn("Close", "ws-crit", boom)
	claimBead = func(b bd.Bead) (*liveness.Hold, error) {
		t.Errorf("claimed %s past a failed backstop", b.ID)
		return nil, errors.New("no")
	}
	if err := (&Loop{Crew: map[string]contract.Crewmate{ownerOf(r): idleCrew{}}}).tick(); !errors.Is(err, boom) {
		t.Errorf("tick = %v, want the backstop error", err)
	}
	if got := g.Bead("ws-crit").Status; got != "deferred" {
		t.Errorf("ws-crit = %s, want deferred after the failed close", got)
	}
}

// A live pivot whose only gate target is closed is closed superseded:, naming
// the Checkpoint, with a Warn sweep.straggler (Spec FR13/15, D4).
func TestTickSupersedesPivotGatingClosedCheckpoint(t *testing.T) {
	pivot := bd.Bead{ID: "ws-pv", Kind: contract.KindPivot, Status: "open"}
	cp := bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "closed", BlockedBy: []string{"ws-pv"}}
	g := stubStragglers(t, pivot, cp)
	evs := captureEvents(t)
	claimBead = func(b bd.Bead) (*liveness.Hold, error) {
		t.Errorf("claimed straggler %s", b.ID)
		return nil, errors.New("no")
	}
	if err := (&Loop{Crew: map[string]contract.Crewmate{ownerOf(pivot): idleCrew{}}}).tick(); err != nil {
		t.Fatal(err)
	}
	if got := g.Bead("ws-pv"); got.Status != "closed" || !strings.HasPrefix(got.CloseReason, "superseded:") || !strings.Contains(got.CloseReason, "ws-cp") {
		t.Errorf("ws-pv = %s %q, want closed superseded: naming ws-cp", got.Status, got.CloseReason)
	}
	var hits int
	for _, e := range *evs {
		if e.Name == "sweep.straggler" && e.Level == slog.LevelWarn && e.Attrs["checkpoint"] == "ws-cp" {
			hits++
		}
	}
	if hits != 1 {
		t.Errorf("events = %+v, want one Warn sweep.straggler for ws-cp", *evs)
	}
}

// An orphan pivot (no gate target) is left alone (Spec D6).
func TestTickLeavesOrphanPivot(t *testing.T) {
	pivot := bd.Bead{ID: "ws-pv", Kind: contract.KindPivot, Status: "open"}
	g := stubStragglers(t, pivot)
	if err := (&Loop{}).tick(); err != nil {
		t.Fatal(err)
	}
	if got := g.Bead("ws-pv").Status; got != "open" {
		t.Errorf("ws-pv = %s, want the orphan left open", got)
	}
}

// A pivot still gating a listed open bead triggers no gate-target read (FR14).
func TestTickLiveGatedPivotMakesNoTargetRead(t *testing.T) {
	pivot := bd.Bead{ID: "ws-pv", Kind: contract.KindPivot, Status: "open"}
	cp := bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "open", BlockedBy: []string{"ws-pv"}}
	g := stubStragglers(t, cp, pivot)
	if err := (&Loop{}).tick(); err != nil {
		t.Fatal(err)
	}
	if i := g.CallIndex(func(c string) bool { return c == "Edges ws-pv" }); i >= 0 {
		t.Errorf("read the gate targets of a live gated pivot: %v", g.Calls())
	}
	if got := g.Bead("ws-pv").Status; got != "open" {
		t.Errorf("ws-pv = %s, want open", got)
	}
}

// A bd error reading gate targets fails the tick and dispatches nothing (FR16).
func TestTickFailsOnGateTargetError(t *testing.T) {
	r := bd.Bead{ID: "mc-r", Kind: contract.KindResearch, Status: "open"}
	pivot := bd.Bead{ID: "ws-pv", Kind: contract.KindPivot, Status: "open"}
	g := stubStragglers(t, r, pivot)
	boom := errors.New("bd dep list: boom")
	g.FailOn("Edges", "ws-pv", boom)
	claimBead = func(b bd.Bead) (*liveness.Hold, error) {
		t.Errorf("claimed %s past a failed backstop", b.ID)
		return nil, errors.New("no")
	}
	if err := (&Loop{Crew: map[string]contract.Crewmate{ownerOf(r): idleCrew{}}}).tick(); !errors.Is(err, boom) {
		t.Errorf("tick = %v, want the backstop error", err)
	}
}

// The loop holds the effort's lock from claim until its goroutine is done: the
// bead reads alive while the effort runs and dead once the loop has drained (ADR 0154).
func TestDispatchHoldsEffortLockUntilGoroutineEnds(t *testing.T) {
	t.Setenv("BEADS_DIR", t.TempDir())
	l, b, started, release, _ := blockingLoop(t)
	claimBead = func(b bd.Bead) (*liveness.Hold, error) { return liveness.Acquire(b.ID) }
	sig := make(chan os.Signal, 2)
	errc, _ := run(t, l, sig)
	<-started
	if !liveness.Held(b.ID) {
		t.Error("claimed bead reads dead while its effort runs")
	}
	sig <- syscall.SIGTERM
	close(release)
	if err := <-errc; err != nil {
		t.Fatalf("Run = %v", err)
	}
	if liveness.Held(b.ID) {
		t.Error("lock still held after the effort's goroutine ended")
	}
}

// An undeclared context: label holds its container with paused:context, whose
// children are then skipped; each of the three fixes (relabel, unlabel, declare)
// lifts the hold next tick, logging effort.resumed {cause context} (ADR 0158).
func TestPauseContexts(t *testing.T) {
	evs := captureEvents(t)
	oDecl := declaredContexts
	t.Cleanup(func() { declaredContexts = oDecl })
	var reads int
	var declared map[string]string
	declaredContexts = func(string) map[string]string { reads++; return declared }
	g := bdtest.New(t)
	ctxp := func(id, label string, paused bool) bd.Bead {
		b := bd.Bead{ID: id, Status: "open", Labels: []string{"kind:checkpoint"}}
		if label != "" {
			b.Labels = append(b.Labels, "context:"+label)
		}
		if paused {
			b.Labels = append(b.Labels, "paused:context")
		}
		g.Seed(b)
		return b
	}

	// No context: label anywhere: no config read, no write.
	pauseContexts([]bd.Bead{ctxp("plain", "", false)})
	if acts := writesSince(g, 0); reads != 0 || len(acts) != 0 {
		t.Fatalf("no-label tick: reads=%d acts=%v", reads, acts)
	}

	// Undeclared label pauses once (a held duplicate in two lists is not re-paused).
	declared = map[string]string{"app": "apps/x"}
	held := ctxp("held", "gone", true)
	pauseContexts([]bd.Bead{ctxp("bad", "gone", false), ctxp("ok", "app", false), held}, []bd.Bead{held})
	if acts := writesSince(g, 0); !slices.Equal(acts, []string{"pause bad"}) || reads != 1 {
		t.Fatalf("undeclared: acts=%v reads=%d", acts, reads)
	}
	if got := pausesOf(g, "bad", "ok", "held"); !slices.Equal(got, []string{"bad context", "held context"}) {
		t.Fatalf("pauses = %v, want bad paused:context and held's kept", got)
	}

	// The three fixes each lift the hold.
	from := len(g.Calls())
	pauseContexts([]bd.Bead{ctxp("relabelled", "app", true), ctxp("unlabelled", "", true)})
	declared = map[string]string{"gone": "apps/y"}
	pauseContexts([]bd.Bead{ctxp("declared", "gone", true)})
	if want := []string{"unpause relabelled", "unpause unlabelled", "unpause declared"}; !slices.Equal(writesSince(g, from), want) {
		t.Errorf("lifted %v, want %v", writesSince(g, from), want)
	}
	if got := pausesOf(g, "relabelled", "unlabelled", "declared"); len(got) != 0 {
		t.Errorf("pauses left %v, want the three holds lifted", got)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"effort.resumed", "effort.resumed", "effort.resumed"}) {
		t.Fatalf("events = %v", got)
	}
	if e := (*evs)[0]; e.Attrs["cause"] != bd.PausedContext || e.Attrs["bead"] != "relabelled" {
		t.Errorf("effort.resumed = %+v", e)
	}
}

// A context-paused container cascades to its children like a manual pause.
func TestCandidatesSkipContextPausedChildren(t *testing.T) {
	known := []bd.Bead{{ID: "cp", Kind: contract.KindCheckpoint, Labels: []string{"paused:context"}}}
	ready := []bd.Bead{{ID: "kid", Kind: contract.KindResearch, Description: "Destination: x", Parent: "cp"}}
	got, err := (&Loop{}).candidates(ready, known)
	if err != nil || len(got) != 0 {
		t.Errorf("candidates = %v, %v; want none under a context-paused container", bd.IDs(got), err)
	}
}

// The tick that first holds an undeclared-context container makes the hold
// effective at once: neither the container nor its AFK child is claimed (FR 30).
func TestTickContextHoldIsEffectiveSameTick(t *testing.T) {
	oClaim, oDecl := claimBead, declaredContexts
	t.Cleanup(func() { claimBead, declaredContexts = oClaim, oDecl })
	cp := bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open", Labels: []string{"context:gone"}}
	kid := bd.Bead{ID: "kid", Kind: contract.KindResearch, Status: "open", Description: "Destination: x", Parent: "cp"}
	g := bdtest.New(t, cp, kid)
	declaredContexts = func(string) map[string]string { return map[string]string{} }
	claimBead = func(b bd.Bead) (*liveness.Hold, error) { t.Errorf("claimed %s", b.ID); return nil, nil }

	if err := (&Loop{}).tick(); err != nil {
		t.Fatal(err)
	}
	if got := pausesOf(g, "cp", "kid"); !slices.Equal(got, []string{"cp context"}) {
		t.Errorf("paused %v, want the container held", got)
	}
}

// A limited effort holds claude dispatch until its reset + 1m, with every
// housekeeping step still running; a later reset extends the hold; past the hold
// the loop logs loop.resumed {cause limit}, writes on and dispatches in that same
// tick (Spec D5).
func TestLimitedEffortHoldsDispatchUntilReset(t *testing.T) {
	g := seedParents(t, bd.Bead{Parent: "mc-c"})
	notLanded(t)
	evs := captureEvents(t)
	oClaim, oRun, oHeld, oNow := claimBead, runEffort, foreignHeld, now
	t.Cleanup(func() { claimBead, runEffort, foreignHeld, now = oClaim, oRun, oHeld, oNow })
	t0 := time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC)
	clock := t0
	now = func() time.Time { return clock }
	freed := bd.Bead{ID: "free", Kind: contract.KindChartConflict, Status: "open", Parent: "mc-c", Labels: []string{"paused:" + bd.PausedForeignHold}}
	work := bd.Bead{ID: "r", Kind: contract.KindChartConflict, Status: "open", Parent: "mc-c"}
	g.Seed(freed, work)
	claimBead = func(bd.Bead) (*liveness.Hold, error) { return nil, nil }
	foreignHeld = func(bd.Bead, dispatch.InflightFunc) (string, bool, error) { return "chart/mc-c", false, nil }
	runs := 0
	var limit *contract.Limit
	runEffort = func(contract.Ctx, contract.Crewmate, bd.Bead, io.Writer, string, dispatch.InflightFunc) (dispatch.Outcome, error) {
		runs++
		if limit == nil {
			return dispatch.Outcome{Cut: dispatch.CutOK}, nil
		}
		return dispatch.Outcome{Cut: dispatch.CutOK, Limit: limit}, errors.New("usage limit")
	}
	var states []State
	l := &Loop{Crew: map[string]contract.Crewmate{"nami": nil}, onState: func(s State) { states = append(states, s) }}
	var lifted []string // the beads the last tick lifted a hold off
	tick := func(at time.Duration) {
		t.Helper()
		clock = t0.Add(at)
		g.Seed(freed) // held again, so each tick has a hold to lift
		from := len(g.Calls())
		if err := l.tick(); err != nil {
			t.Fatal(err)
		}
		l.wg.Wait()
		lifted = nil
		for _, w := range writesSince(g, from) {
			if id, ok := strings.CutPrefix(w, "unpause "); ok {
				lifted = append(lifted, id)
			}
		}
	}

	limit = &contract.Limit{ResetsAt: t0.Add(10 * time.Minute), Source: "message"}
	tick(0)
	if last := states[len(states)-1]; runs != 1 || last.State != looplock.Limited || !last.ResetsAt.Equal(limit.ResetsAt) || last.LimitSource != "message" {
		t.Fatalf("runs = %d, last state = %+v; want one run and a limited State at the reset", runs, last)
	}
	tick(5 * time.Minute)
	if runs != 1 || !slices.Equal(lifted, []string{"free"}) {
		t.Fatalf("held tick: runs = %d, lifted = %v; want no dispatch with housekeeping still running", runs, lifted)
	}

	// A later limited effort (still in flight when the first hit) extends the hold.
	limit = &contract.Limit{ResetsAt: t0.Add(30 * time.Minute), Source: "usage"}
	clock = t0.Add(6 * time.Minute)
	play(l, work, 1)
	if last := states[len(states)-1]; last.State != looplock.Limited || !last.ResetsAt.Equal(limit.ResetsAt) || last.LimitSource != "usage" {
		t.Fatalf("last state = %+v; want the hold at the later reset", last)
	}
	tick(20 * time.Minute)
	tick(30*time.Minute + 30*time.Second)
	if runs != 2 {
		t.Fatalf("runs = %d; want no dispatch before the later reset + 1m", runs)
	}

	limit = nil
	*evs = (*evs)[:0]
	tick(31*time.Minute + time.Second)
	if runs != 3 {
		t.Fatalf("runs = %d; want dispatch in the resuming tick", runs)
	}
	if last := states[len(states)-1]; last.State != looplock.On {
		t.Errorf("last state = %+v; want on", last)
	}
	var resumed []eventlogtest.Event
	for _, e := range *evs {
		if e.Name == "loop.resumed" {
			resumed = append(resumed, e)
		}
	}
	if len(resumed) != 1 || resumed[0].Level != slog.LevelInfo || resumed[0].Attrs["cause"] != "limit" {
		t.Errorf("loop.resumed events = %+v; want one {cause limit}", resumed)
	}
}

func TestLimitedHoldDispatchesOnlyMechanicalCandidates(t *testing.T) {
	g := seedParents(t, bd.Bead{Parent: "mc-c"})
	notLanded(t)
	oClaim, oRun, oNow := claimBead, runEffort, now
	t.Cleanup(func() { claimBead, runEffort, now = oClaim, oRun, oNow })
	t0 := time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return t0 }
	landing := bd.Bead{ID: "land", Kind: contract.KindLanding, Status: "open", Parent: "mc-c"}
	build := bd.Bead{ID: "build", Kind: contract.KindBuild, Status: "open", Parent: "mc-c"}
	g.Seed(landing, build)
	claimBead = func(bd.Bead) (*liveness.Hold, error) { return nil, nil }
	var ran []string
	runEffort = func(_ contract.Ctx, _ contract.Crewmate, b bd.Bead, _ io.Writer, _ string, _ dispatch.InflightFunc) (dispatch.Outcome, error) {
		ran = append(ran, b.ID)
		return dispatch.Outcome{Cut: dispatch.CutOK}, nil
	}
	l := &Loop{Crew: map[string]contract.Crewmate{"nami": nil, "jinbe": nil, "franky": nil}}
	l.mu.Lock()
	l.holdLocked(contract.Limit{ResetsAt: t0.Add(10 * time.Minute), Source: "message"})
	l.mu.Unlock()
	if err := l.tick(); err != nil {
		t.Fatal(err)
	}
	l.wg.Wait()
	if !slices.Equal(ran, []string{"land"}) {
		t.Fatalf("ran = %v; want only the Mechanical landing during the hold", ran)
	}
}

// An early resume dispatches at most one pool of limited efforts: with more
// candidates than the pool, the first limited return re-holds and later ticks
// dispatch no claude candidates until the new reset + 1m (Spec FR 19).
func TestEarlyResumeCostsAtMostOnePoolOfLimitedEfforts(t *testing.T) {
	notLanded(t)
	oClaim, oRun, oNow := claimBead, runEffort, now
	t.Cleanup(func() { claimBead, runEffort, now = oClaim, oRun, oNow })
	t0 := time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC)
	clock := t0
	now = func() time.Time { return clock }
	var cands []bd.Bead
	for i := range Pool(".") + 2 {
		cands = append(cands, bd.Bead{ID: fmt.Sprintf("r%d", i), Kind: contract.KindChartConflict, Status: "open", Parent: fmt.Sprintf("mc-c%d", i)})
	}
	seedParents(t, cands...).Seed(cands...)
	claimBead = func(bd.Bead) (*liveness.Hold, error) { return nil, nil }
	var mu sync.Mutex
	runs := 0
	var limit contract.Limit
	runEffort = func(contract.Ctx, contract.Crewmate, bd.Bead, io.Writer, string, dispatch.InflightFunc) (dispatch.Outcome, error) {
		mu.Lock()
		defer mu.Unlock()
		runs++
		return dispatch.Outcome{Cut: dispatch.CutOK, Limit: &limit}, errors.New("usage limit")
	}
	l := &Loop{Crew: map[string]contract.Crewmate{"nami": nil}}
	tick := func(at time.Duration) {
		t.Helper()
		clock = t0.Add(at)
		if err := l.tick(); err != nil {
			t.Fatal(err)
		}
		l.wg.Wait()
	}

	l.mu.Lock()
	l.holdLocked(contract.Limit{ResetsAt: t0.Add(10 * time.Minute), Source: "message"}) // a wrong, early reset
	l.mu.Unlock()
	limit = contract.Limit{ResetsAt: t0.Add(2 * time.Hour), Source: "message"}
	tick(11*time.Minute + time.Second) // resumes and dispatches one pool
	if want := Pool("."); runs != want {
		t.Fatalf("runs = %d after the early resume; want one pool (%d)", runs, want)
	}
	tick(12 * time.Minute)
	tick(2*time.Hour + 30*time.Second)
	if want := Pool("."); runs != want {
		t.Fatalf("runs = %d while re-held; want still %d", runs, want)
	}
}

// A stamped container whose repo: disagrees with the live repo = is held with
// paused:context, and the hold lifts when the stamp matches again (ADR 0167); a
// Workspace with no stamped bead reads no repo table.
func TestPauseContextsHoldsRepoStampDrift(t *testing.T) {
	oDecl, oRepos := declaredContexts, declaredRepos
	t.Cleanup(func() { declaredContexts, declaredRepos = oDecl, oRepos })
	declaredContexts = func(string) map[string]string { return map[string]string{"x": "vendor/x"} }
	var reads int
	live := map[string]string{"x": "vendor/x"}
	declaredRepos = func() map[string]string { reads++; return live }
	g := bdtest.New(t)
	cp := func(id, stamp string, paused bool) bd.Bead {
		b := bd.Bead{ID: id, Kind: contract.KindCheckpoint, Status: "open", Labels: []string{"kind:checkpoint", "context:x"}}
		if stamp != "" {
			b.Labels = append(b.Labels, "repo:"+stamp)
		}
		if paused {
			b.Labels = append(b.Labels, "paused:context")
		}
		g.Seed(b)
		return b
	}

	oRoot := rootHasBranch
	t.Cleanup(func() { rootHasBranch = oRoot })
	rootHasBranch = func(string) bool { return false }
	pauseContexts([]bd.Bead{cp("unstamped", "", false)})
	if acts := writesSince(g, 0); reads != 1 || len(acts) != 0 { // an unstamped labelled container reads the repo table; no root branch, no hold
		t.Fatalf("unstamped tick: reads=%d acts=%v", reads, acts)
	}
	reads = 0
	from := len(g.Calls())
	pauseContexts([]bd.Bead{cp("same", "vendor/x", false), cp("moved", "vendor/old", false), cp("back", "vendor/x", true)})
	if want := []string{"pause moved", "unpause back"}; !slices.Equal(writesSince(g, from), want) || reads != 1 {
		t.Errorf("acts = %v reads = %d, want %v and one read", writesSince(g, from), reads, want)
	}
	if got := pausesOf(g, "same", "moved", "back"); !slices.Equal(got, []string{"moved context"}) {
		t.Errorf("pauses = %v, want only moved held", got)
	}
}

// A container cut in the Workspace repo and then labelled with a repo = context is held
// (Checkpoint or Chart); the hold lifts on removing the label or on a stamp; no root
// branch (Zoro's stamp window) holds nothing; path = and no-context cost no git read.
func TestPauseContextsHoldsRelabelledUnstampedContainer(t *testing.T) {
	oDecl, oRepos, oRoot := declaredContexts, declaredRepos, rootHasBranch
	t.Cleanup(func() { declaredContexts, declaredRepos, rootHasBranch = oDecl, oRepos, oRoot })
	declaredContexts = func(string) map[string]string { return map[string]string{"x": "vendor/x", "p": "apps/p"} }
	declaredRepos = func() map[string]string { return map[string]string{"x": "vendor/x"} }
	var probes []string
	inRoot := true
	rootHasBranch = func(b string) bool { probes = append(probes, b); return inRoot }
	g := bdtest.New(t)
	var acts []string
	mk := func(id, kind string, extra ...string) bd.Bead {
		b := bd.Bead{ID: id, Kind: contract.Kind(kind), Status: "open", Labels: append([]string{"kind:" + kind}, extra...)}
		g.Seed(b)
		return b
	}
	run := func(bs ...bd.Bead) {
		from := len(g.Calls())
		probes = nil
		pauseContexts(bs)
		acts = writesSince(g, from)
	}

	run(mk("cp", "checkpoint", "context:x"), mk("ch", "chart", "context:x"))
	if want := []string{"pause cp", "pause ch"}; !slices.Equal(acts, want) {
		t.Errorf("acts = %v, want %v", acts, want)
	}
	if want := []string{"checkpoint/cp", "chart/ch"}; !slices.Equal(probes, want) {
		t.Errorf("probes = %v, want %v", probes, want)
	}
	run(mk("cp", "checkpoint", "context:x", "paused:context")) // still held: no churn
	if len(acts) != 0 {
		t.Errorf("held again acts = %v", acts)
	}
	run(mk("cp", "checkpoint", "paused:context")) // label removed
	run(mk("cp", "checkpoint", "context:x", "repo:vendor/x", "paused:context"))
	if want := []string{"unpause cp"}; !slices.Equal(acts, want) { // stamped: the drift arm judges, it matches
		t.Errorf("stamped acts = %v, want %v", acts, want)
	}
	inRoot = false
	run(mk("cp", "checkpoint", "context:x"))
	if len(acts) != 0 || len(probes) != 1 {
		t.Errorf("no root branch: acts %v probes %v, want no hold", acts, probes)
	}
	run(mk("cp", "checkpoint", "context:p"))
	if len(acts) != 0 || len(probes) != 0 {
		t.Errorf("path = context: acts %v probes %v, want no hold and no probe", acts, probes)
	}
	run(mk("cp", "checkpoint"))
	if len(acts) != 0 || len(probes) != 0 {
		t.Errorf("no context: acts %v probes %v", acts, probes)
	}
}

// The per-tick effort set is read at most once per tick however many gates ask, and a
// new tick reads afresh (Spec FR 46).
func TestTickEffortsReadOncePerTick(t *testing.T) {
	orig := effortRefsAcross
	t.Cleanup(func() { effortRefsAcross = orig; effortSet.Store(nil) })
	reads := 0
	effortRefsAcross = func() (*git.EffortSet, error) {
		reads++
		return &git.EffortSet{Branches: map[string]bool{"b1": true}}, nil
	}
	effortSet.Store(nil)
	if tickEfforts() != nil {
		t.Error("tickEfforts outside a tick = non-nil, want nil (the gates read for themselves)")
	}
	effortSet.Store(memoEfforts(effortRefsAcross))
	for range 3 {
		if !tickEfforts().Branches["b1"] {
			t.Fatal("tickEfforts missing b1")
		}
	}
	if reads != 1 {
		t.Errorf("reads in one tick = %d, want 1", reads)
	}
}

// A nested Chart or Checkpoint whose trailer is on the child's main (not the
// Workspace's) reads as landed: its Landed read and verdict look at the
// child, so a landed nested Chart never re-spawns Landings (Spec FR 35).
func TestLandedNestedContainerIsSeenInTheChild(t *testing.T) {
	oLanded := landedBase
	t.Cleanup(func() { landedBase = oLanded })
	ws := t.TempDir()
	g := func(dir string, args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e.com", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	g(ws, "init", "-q", "-b", "main")
	os.MkdirAll(filepath.Join(ws, ".mugicrew"), 0o755)
	os.WriteFile(filepath.Join(ws, ".mugicrew", "config.toml"), []byte("[context.child]\nrepo = \"child\"\n"), 0o644)
	g(ws, "add", ".")
	g(ws, "commit", "-q", "-m", "root")
	child := filepath.Join(ws, "child")
	os.Mkdir(child, 0o755)
	g(child, "init", "-q", "-b", "main")
	g(child, "commit", "-q", "--allow-empty", "-m", "land\n\nChart: ch1")
	g(child, "commit", "-q", "--allow-empty", "-m", "land\n\nCheckpoint: cp1")
	t.Chdir(ws)

	landedBase = func(string) (string, error) {
		return "", fmt.Errorf("not on the Workspace's main: %w", git.ErrNotLanded)
	}
	// each container has an open Landing, no conflict or critique
	bdtest.New(t,
		bd.Bead{ID: "ld-ch", Kind: contract.KindLanding, Status: "open", Parent: "ch1"},
		bd.Bead{ID: "ld-cp", Kind: contract.KindLanding, Status: "open", Parent: "cp1"})
	labels := []string{"context:child"}

	chart := bd.Bead{ID: "ch1", Kind: contract.KindChart, Status: "open", Labels: labels}
	if v, err := Judge(chart, ModeLoop, []bd.Bead{chart}, Inputs{}, newLive(nil)); err != nil || v.Cause == CauseLandingOpen {
		t.Errorf("landed nested Chart: verdict = (%+v, %v), want not landing-open", v, err)
	}
	cp := bd.Bead{ID: "cp1", Kind: contract.KindCheckpoint, Status: "open", Labels: labels}
	if v, err := Judge(cp, ModeLoop, []bd.Bead{cp}, Inputs{}, newLive(nil)); err != nil || !v.Runnable {
		t.Errorf("landed nested Checkpoint: verdict = (%+v, %v)", v, err)
	}
	// the same ids, unlabelled, are not seen: the Workspace's main has no trailer
	bare := bd.Bead{ID: "ch1", Kind: contract.KindChart, Status: "open"}
	if v, _ := Judge(bare, ModeLoop, []bd.Bead{bare}, Inputs{}, newLive(nil)); v.Cause != CauseLandingOpen {
		t.Errorf("an unlabelled Chart read the child: verdict = %+v", v)
	}
}

// foreignHoldGraph gives HoldForeign's unlocked read a graph holding beads and its land lock a
// scratch repo; the create itself stays the test's bd.SpawnBlockingErrand stub.
func foreignHoldGraph(t *testing.T, beads ...bd.Bead) {
	t.Helper()
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	t.Chdir(dir)
	bdtest.New(t, beads...)
}

// One container whose trailer another Bead Graph landed is skipped, not a tick failure:
// the other ready bead is still a candidate (FR 42, ADR 0187).
func TestCandidatesSkipForeignLandedContainer(t *testing.T) {
	stubLoopReads(t)
	foreign := &git.ForeignLanding{Trailer: "Checkpoint: ws-cp", Ours: "a", Theirs: "b", Sha: "f00d"}
	landedBase = func(string) (string, error) { return "", foreign }
	body := "Destination: ship it"
	cp := bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "open", Description: body}
	chart := bd.Bead{ID: "ws-ch", Kind: contract.KindChart, Status: "open", Description: body}
	other := bd.Bead{ID: "ws-other", Kind: contract.KindResearch, Status: "open", Description: body}
	foreignHoldGraph(t, cp, chart, other)
	oErrand := bd.SpawnBlockingErrand
	t.Cleanup(func() { bd.SpawnBlockingErrand = oErrand })
	var held []string
	bd.SpawnBlockingErrand = func(container, key, _, _, _ string, _ bd.Serializer) (string, bool, error) {
		held = append(held, container+" "+strings.TrimSpace(key))
		return "t", true, nil
	}
	got, err := (&Loop{}).candidates([]bd.Bead{cp, chart, other}, nil)
	if err != nil {
		t.Fatalf("candidates err = %v, want the foreign land skipped", err)
	}
	if want := []string{"ws-cp Foreign: f00d", "ws-ch Foreign: f00d"}; !reflect.DeepEqual(held, want) {
		t.Errorf("hold Errands = %v, want %v", held, want)
	}
	if want := []string{"ws-other"}; !reflect.DeepEqual(bd.IDs(got), want) {
		t.Errorf("candidates = %v, want %v", bd.IDs(got), want)
	}
}

// A failing hold Errand is not a skip: the tick fails rather than losing the refusal.
func TestCandidatesForeignHoldErrandErrorFailsTick(t *testing.T) {
	stubLoopReads(t)
	foreign := &git.ForeignLanding{Trailer: "Checkpoint: ws-cp", Ours: "a", Theirs: "b", Sha: "f00d"}
	landedBase = func(string) (string, error) { return "", foreign }
	foreignHoldGraph(t, bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "open"})
	oErrand := bd.SpawnBlockingErrand
	t.Cleanup(func() { bd.SpawnBlockingErrand = oErrand })
	boom := errors.New("bd down")
	bd.SpawnBlockingErrand = func(_, _, _, _, _ string, _ bd.Serializer) (string, bool, error) { return "", false, boom }
	cp := bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "open", Description: "Destination: ship it"}
	if _, err := (&Loop{}).candidates([]bd.Bead{cp}, nil); !errors.Is(err, boom) {
		t.Errorf("candidates err = %v, want the Errand-filing error", err)
	}
}

// Two stop signals inside StopWindow are one stop (npx forwards Ctrl-C on top of
// the terminal's): Run drains and returns nil. One after the window forces.
func TestStopWindowDebouncesDuplicate(t *testing.T) {
	defer func(w time.Duration) { StopWindow = w }(StopWindow)
	StopWindow = 300 * time.Millisecond
	captureEvents(t)
	l, _, started, release, _ := blockingLoop(t)
	sig := make(chan os.Signal, 3)
	errc, _ := run(t, l, sig)
	<-started
	sig <- syscall.SIGINT
	sig <- syscall.SIGINT // duplicate inside the window
	select {
	case err := <-errc:
		t.Fatalf("Run returned %v on a duplicate stop; want it still draining", err)
	case <-time.After(100 * time.Millisecond):
	}
	time.Sleep(300 * time.Millisecond)
	sig <- syscall.SIGINT // after the window: force
	if err := <-errc; !errors.Is(err, ErrForced) {
		t.Fatalf("Run = %v; want ErrForced", err)
	}
	close(release)
}

// A latch is a candidate only when due: unstamped, or last checked over JiraPoll
// ago. Non-latch AFK leaves ignore the stamps (Spec mc-8ymw.9 D5).
func TestCandidatesLatchDueOnlyAfterInterval(t *testing.T) {
	seedParents(t, bd.Bead{Parent: "mc-c"})
	oNow := now
	t.Cleanup(func() { now = oNow })
	t0 := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return t0 }
	l := &Loop{JiraPoll: 15 * time.Minute}
	l.checked = map[string]time.Time{
		"fresh": t0.Add(-5 * time.Minute),
		"stale": t0.Add(-16 * time.Minute),
		"build": t0, // stamped, but not a latch
		"gone":  t0, // no longer ready
	}
	ready := []bd.Bead{
		{ID: "new", Kind: contract.KindLatch, Status: "open"},
		{ID: "fresh", Kind: contract.KindLatch, Status: "open"},
		{ID: "stale", Kind: contract.KindLatch, Status: "open"},
		{ID: "build", Kind: contract.KindLanding, Status: "open", Parent: "mc-c"},
	}
	got, err := l.candidates(ready, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"new", "stale", "build"}; !slices.Equal(bd.IDs(got), want) {
		t.Errorf("candidates = %v, want %v", bd.IDs(got), want)
	}
	if _, ok := l.checked["gone"]; ok || len(l.checked) != 3 {
		t.Errorf("checked = %v, want only ready ids kept", l.checked)
	}
}

// Three failed latch dispatches, each due again after the interval, pause it
// paused:failing; the not-due ticks between them never reset the count.
func TestLatchFailuresAcrossIntervalsPause(t *testing.T) {
	seedParents(t, bd.Bead{Parent: "mc-c"})
	oNow := now
	t.Cleanup(func() { now = oNow })
	t0 := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)
	clock := t0
	now = func() time.Time { return clock }
	l, b, g := failLoop(t, stepCutErr, stepCutErr, stepFailed)
	b.Kind = contract.KindLatch
	g.Seed(b)
	l.Crew = map[string]contract.Crewmate{ownerOf(b): idleCrew{}}
	l.JiraPoll = 15 * time.Minute
	for _, step := range []time.Duration{0, 5, 11, 5, 11} { // minutes: due, not due, due, not due, due
		clock = clock.Add(step * time.Minute)
		cands, err := l.candidates([]bd.Bead{b}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cands {
			l.dispatch(c)
			l.wg.Wait()
		}
	}
	if want := []string{b.ID + " failing"}; !slices.Equal(pausesOf(g, b.ID), want) {
		t.Fatalf("pauses = %q, want %q", pausesOf(g, b.ID), want)
	}
}

// A latch's not-due decision uses its watched system's interval: mr by GitlabPoll,
// jira by JiraPoll, an unparseable body by JiraPoll.
func TestLatchNotDueUsesWatchedSystemInterval(t *testing.T) {
	oNow := now
	t.Cleanup(func() { now = oNow })
	t0 := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return t0 }
	l := &Loop{JiraPoll: 15 * time.Minute, GitlabPoll: 2 * time.Minute}
	for _, tc := range []struct {
		name, body string
		age        time.Duration
		want       bool
	}{
		{"mr inside gitlab", "Watches: mr gitlab.com/g/p!1", time.Minute, true},
		{"mr deploy-reach inside gitlab", "Watches: mr gitlab.com/g/p!1 deployed:prod", time.Minute, true},
		{"mr deploy-reach past gitlab", "Watches: mr gitlab.com/g/p!1 deployed:prod", 3 * time.Minute, false},
		{"mr past gitlab", "Watches: mr gitlab.com/g/p!1", 3 * time.Minute, false},
		{"jira inside jira", "Watches: jira ABC-1", 10 * time.Minute, true},
		{"jira past gitlab only", "Watches: jira ABC-1", 3 * time.Minute, true},
		{"unparseable uses jira", "junk", 10 * time.Minute, true},
	} {
		l.checked = map[string]time.Time{"x": t0.Add(-tc.age)}
		b := bd.Bead{ID: "x", Kind: contract.KindLatch, Status: "open", Description: tc.body}
		if got := l.paceNotDue(b); got != tc.want {
			t.Errorf("%s: paceNotDue = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// An MR Watch is paced on LandingPoll, counted from its last effort's end, and a
// stamp-less one is due at once.
func TestMRWatchPacedOnLandingPoll(t *testing.T) {
	oNow := now
	t.Cleanup(func() { now = oNow })
	t0 := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return t0 }
	l := &Loop{JiraPoll: 15 * time.Minute, GitlabPoll: 2 * time.Minute, LandingPoll: time.Minute}
	b := bd.Bead{ID: "w", Kind: contract.KindMRWatch, Status: "open", Parent: "mc-c"}
	for _, tc := range []struct {
		name string
		age  time.Duration
		want bool
	}{
		{"inside landing poll", 30 * time.Second, true},
		{"past landing poll", 2 * time.Minute, false},
	} {
		l.checked = map[string]time.Time{"w": t0.Add(-tc.age)}
		if got := l.paceNotDue(b); got != tc.want {
			t.Errorf("%s: paceNotDue = %v, want %v", tc.name, got, tc.want)
		}
	}
	l.checked = nil
	if l.paceNotDue(b) {
		t.Error("unstamped MR Watch must be due")
	}
	l.stampChecked(b)
	if !l.paceNotDue(b) {
		t.Error("stampChecked must pace an MR Watch")
	}
}

// stateNames drains states, returning the name of each.
func stateNames(states <-chan State) (names []string) {
	for len(states) > 0 {
		names = append(names, (<-states).State)
	}
	return
}

// waitState reads states until one named name arrives and returns it.
func waitState(t *testing.T, states <-chan State, name string) State {
	t.Helper()
	for s := range states {
		if s.State == name {
			return s
		}
	}
	panic("unreachable: states is never closed")
}

// resumedCauses lists the cause of each loop.resumed event.
func resumedCauses(evs []eventlogtest.Event) (causes []any) {
	for _, e := range evs {
		if e.Name == "loop.resumed" {
			causes = append(causes, e.Attrs["cause"])
		}
	}
	return
}

// SIGUSR1 in a stop drain puts the loop back on with its effort still running
// and logs loop.resumed {cause cancel}; the next stop is a fresh drain, never a
// force even with no StopWindow, and finishes once the effort does (ADR 0236).
func TestCancelStopDrainResumesPolling(t *testing.T) {
	evs := captureEvents(t)
	l, b, started, release, ticks := blockingLoop(t)
	sig := make(chan os.Signal, 4)
	errc, states := run(t, l, sig)
	<-started
	sig <- syscall.SIGTERM
	waitState(t, states, "draining")
	sig <- syscall.SIGUSR1
	if s := waitState(t, states, "on"); s.Rev != l.Rev {
		t.Fatalf("State after a cancel = %+v; want on @%s", s, l.Rev)
	}
	n := ticks.Load()
	waitFor(t, "the loop to poll again after the cancel", func() bool { return ticks.Load() > n })
	select {
	case err := <-errc:
		t.Fatalf("Run returned %v after a cancel with an effort in flight", err)
	default:
	}
	sig <- syscall.SIGTERM // StopWindow is 0: a force if the cancel left the stop spent
	if s := waitState(t, states, "draining"); !reflect.DeepEqual(s.Inflight, []bd.Bead{b}) {
		t.Fatalf("State = %+v; want a fresh drain of [%s]", s, b.ID)
	}
	select {
	case err := <-errc:
		t.Fatalf("Run returned %v; the stop after a cancel must drain, not force", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	if err := <-errc; err != nil {
		t.Fatalf("drained Run = %v; want nil", err)
	}
	if got := resumedCauses(*evs); !reflect.DeepEqual(got, []any{"cancel"}) {
		t.Fatalf("loop.resumed causes = %v; want [cancel]", got)
	}
}

// SIGUSR1 while polling is dropped.
func TestCancelWhilePollingIsDropped(t *testing.T) {
	evs := captureEvents(t)
	l, _, started, release, _ := blockingLoop(t)
	sig := make(chan os.Signal, 4)
	errc, states := run(t, l, sig)
	<-started
	sig <- syscall.SIGUSR1
	sig <- syscall.SIGTERM // still the first stop: a dropped cancel left nothing armed
	waitState(t, states, "draining")
	select {
	case err := <-errc:
		t.Fatalf("Run returned %v; want a drain", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	if err := <-errc; err != nil {
		t.Fatalf("Run = %v; want nil", err)
	}
	if got := resumedCauses(*evs); len(got) != 0 {
		t.Fatalf("loop.resumed causes = %v; want none", got)
	}
}

// A stop that converted a restart drain, once cancelled, puts the loop back in
// that restart drain (restart_to set again, not polling) and it still finishes
// by returning the Restart (FR10). SIGUSR1 in the unconverted restart drain is dropped.
func TestCancelConvertedRestartDrainRestoresRestart(t *testing.T) {
	evs := captureEvents(t)
	l, b, sig, res, states, release, _, _ := restartDraining(t)
	sig <- syscall.SIGUSR1 // unconverted: dropped; the signal goroutine reads sig in order, so the stop follows it
	sig <- syscall.SIGTERM
	if s := <-states; s.State != "draining" || s.RestartTo != "" {
		t.Fatalf("State after a stop = %+v; want draining without restart_to", s)
	}
	sig <- syscall.SIGUSR1
	want := State{State: "draining", Inflight: []bd.Bead{b}, Rev: l.Rev, RestartTo: "r1"}
	if s := <-states; !reflect.DeepEqual(s, want) {
		t.Fatalf("State after a cancel = %+v; want %+v", s, want)
	}
	close(release)
	if got := <-res; got.err != nil || got.r == nil || got.r.Rev != "r1" {
		t.Fatalf("Run = %+v, %v; want Restart{r1}", got.r, got.err)
	}
	if got := resumedCauses(*evs); !reflect.DeepEqual(got, []any{"cancel"}) {
		t.Fatalf("loop.resumed causes = %v; want [cancel]", got)
	}
}

// A cancel that loses the race to the last effort finishing leaves a stop: Run
// returns nil, nil, and the signal goes unread.
func TestCancelLosingRaceExitsAsStop(t *testing.T) {
	captureEvents(t)
	l, _, started, release, _ := blockingLoop(t)
	sig := make(chan os.Signal, 2)
	errc, states := run(t, l, sig)
	<-started
	sig <- syscall.SIGTERM
	waitState(t, states, "draining")
	close(release)
	if err := <-errc; err != nil {
		t.Fatalf("Run = %v; want nil, nil", err)
	}
	sig <- syscall.SIGUSR1
}

// Ctrl-C after a cancel: TERM, USR1, then TERM, TERM inside StopWindow is one
// fresh stop, a drain and not a force.
func TestStopAfterCancelDebouncesInsideWindow(t *testing.T) {
	defer func(w time.Duration) { StopWindow = w }(StopWindow)
	StopWindow = 300 * time.Millisecond
	captureEvents(t)
	l, _, started, release, _ := blockingLoop(t)
	sig := make(chan os.Signal, 4)
	errc, states := run(t, l, sig)
	<-started
	sig <- syscall.SIGTERM
	waitState(t, states, "draining")
	sig <- syscall.SIGUSR1
	waitState(t, states, "on")
	sig <- syscall.SIGTERM
	sig <- syscall.SIGTERM
	select {
	case err := <-errc:
		t.Fatalf("Run returned %v; two stops inside the window are one drain", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if err := <-errc; err != nil {
		t.Fatalf("Run = %v; want nil", err)
	}
}

// A limited hold survives a cancel: the resumed loop reports limited again.
func TestCancelKeepsLimitedHold(t *testing.T) {
	captureEvents(t)
	l, _, started, release, _ := blockingLoop(t)
	reset := time.Now().Add(time.Hour)
	sig := make(chan os.Signal, 4)
	errc, states := run(t, l, sig)
	<-started
	l.mu.Lock()
	l.limitedUntil, l.limit = reset, contract.Limit{ResetsAt: reset, Source: "message"}
	l.mu.Unlock()
	sig <- syscall.SIGTERM
	waitState(t, states, "draining")
	sig <- syscall.SIGUSR1
	if s := waitState(t, states, "limited"); !s.ResetsAt.Equal(reset) || s.LimitSource != "message" {
		t.Fatalf("State after a cancel = %+v; want limited at %v", s, reset)
	}
	sig <- syscall.SIGTERM
	close(release)
	if err := <-errc; err != nil {
		t.Fatalf("Run = %v; want nil", err)
	}
}

// Stop, cancel, stop, then a later second stop forces; a dispatch between the
// cancel and the second drain must not trip the WaitGroup (run under -race).
func TestCancelThenStopThenForce(t *testing.T) {
	defer func(w time.Duration) { StopWindow = w }(StopWindow)
	StopWindow = 100 * time.Millisecond
	captureEvents(t)
	l, _, started, release, g := blockingLoop(t)
	defer close(release)
	b2 := bd.Bead{ID: "mc-r2", Title: "Research: r2", Kind: contract.KindResearch, Status: "open", Parent: "mc-c"}
	sig := make(chan os.Signal, 4)
	errc, states := run(t, l, sig)
	<-started
	sig <- syscall.SIGTERM
	waitState(t, states, "draining")
	sig <- syscall.SIGUSR1
	waitState(t, states, "on")
	g.Seed(b2)
	<-started // the resumed tick dispatched a second effort
	sig <- syscall.SIGTERM
	waitState(t, states, "draining")
	time.Sleep(150 * time.Millisecond)
	sig <- syscall.SIGTERM
	if err := <-errc; !errors.Is(err, ErrForced) {
		t.Fatalf("Run = %v; want ErrForced", err)
	}
}

// reqEvents are evs' restart.* and build.* events as "name" or "name:outcome", in order.
func reqEvents(evs []eventlogtest.Event) (out []string) {
	for _, e := range evs {
		switch {
		case e.Name == "restart.requested":
			out = append(out, fmt.Sprintf("%s:%v", e.Name, e.Attrs["outcome"]))
		case strings.HasPrefix(e.Name, "restart.") || strings.HasPrefix(e.Name, "build."):
			out = append(out, e.Name)
		}
	}
	return
}

// asked is an unwatched pinned loop whose main has moved to r1: it builds only on SIGUSR2.
func asked(t *testing.T, eval, build func(context.Context, string) (string, error)) (l *Loop, setMain func(string), builds *atomic.Int32) {
	l, _, _, release, g := blockingLoop(t)
	t.Cleanup(func() { close(release) })
	setMain, _, builds = nix(t, idle(g, l), eval, build)
	l.Watch = false
	setMain("r1")
	return
}

// waitReq blocks until n restart.* / build.* events have been logged.
// It retries eventlogtest.Wait's 2 s windows, so a loaded host only slows it; go
// test's own timeout is the backstop.
func waitReq(t *testing.T, evs *[]eventlogtest.Event, n int) {
	t.Helper()
	for !waitedOnce(t, evs, func(e []eventlogtest.Event) bool { return len(reqEvents(e)) >= n }) {
	}
}

// expired is the panic value of a waitedOnce window that ran out.
type expired struct{}

// windowTB is a testing.TB whose Fatal ends only the window, not the test.
type windowTB struct{ testing.TB }

func (windowTB) Fatal(...any) { panic(expired{}) }

// waitedOnce is one eventlogtest.Wait window: whether done held within it.
func waitedOnce(t testing.TB, evs *[]eventlogtest.Event, done func([]eventlogtest.Event) bool) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			if _, is := r.(expired); !is {
				panic(r)
			}
		}
	}()
	eventlogtest.Wait(windowTB{t}, evs, done)
	return true
}

// waitRes is Run's result; a loaded host only slows it, and go test's own timeout is the backstop.
func waitRes(t *testing.T, res <-chan result) result {
	t.Helper()
	return <-res
}

// SIGUSR2 on an unwatched loop builds main and drains for a restart onto it,
// leaving the watch setting off (ADR 0289).
func TestSigusr2RestartsUnwatchedLoop(t *testing.T) {
	evs := captureEvents(t)
	l, _, builds := asked(t, newOutPath, func(context.Context, string) (string, error) { return newBin, nil })
	sig := make(chan os.Signal, 2)
	res, states := runFull(t, l, sig)
	if s := <-states; s.State != "on" {
		t.Fatalf("State = %+v; want on", s)
	}
	time.Sleep(20 * time.Millisecond)
	if builds.Load() != 0 {
		t.Fatal("an unwatched loop built without being asked")
	}
	sig <- syscall.SIGUSR2
	if got := waitRes(t, res); got.err != nil || !reflect.DeepEqual(got.r, &Restart{Rev: "r1", Bin: newBin}) {
		t.Fatalf("Run = %+v, %v; want Restart{r1}", got.r, got.err)
	}
	if want := []string{"restart.requested:building", "build.started", "build.done"}; !slices.Equal(reqEvents(*evs), want) {
		t.Fatalf("events = %v; want %v", reqEvents(*evs), want)
	}
	if a := (*evs)[0].Attrs; a["joined"] != false {
		t.Fatalf("restart.requested = %v; want joined false", a)
	}
	var last State
	for len(states) > 0 {
		last = <-states
	}
	if last.State != "draining" || last.RestartTo != "r1" || l.Watch {
		t.Fatalf("last State = %+v watch=%v; want a restart drain onto r1, still unwatched", last, l.Watch)
	}
}

// The same outPath rewrites Rev with no drain, and says so when asked.
func TestSigusr2SameOutPathLogsCurrent(t *testing.T) {
	evs := captureEvents(t)
	l, _, builds := asked(t, func(context.Context, string) (string, error) { return "/nix/store/old-mugicrew", nil }, nil)
	sig := make(chan os.Signal, 2)
	res, states := runFull(t, l, sig)
	<-states
	sig <- syscall.SIGUSR2
	for state := (State{}); state.Rev != "r1"; {
		state = <-states
		if state.State == "draining" {
			t.Fatalf("State = %+v; want no drain", state)
		}
	}
	sig <- syscall.SIGTERM
	if got := waitRes(t, res); got.r != nil || got.err != nil {
		t.Fatalf("Run = %+v; want nil", got)
	}
	if want := []string{"restart.requested:building", "restart.current"}; !slices.Equal(reqEvents(*evs), want) {
		t.Fatalf("events = %v; want %v", reqEvents(*evs), want)
	}
	if (*evs)[1].Attrs["rev"] != "r1" || builds.Load() != 0 {
		t.Fatalf("restart.current = %v builds=%d; want rev r1, no build", (*evs)[1].Attrs, builds.Load())
	}
}

// A watched tick's own same-outPath stays silent.
func TestWatchedSameOutPathLogsNothing(t *testing.T) {
	evs := captureEvents(t)
	l, _, _, release, g := blockingLoop(t)
	defer close(release)
	setMain, _, _ := nix(t, idle(g, l), func(context.Context, string) (string, error) { return "/nix/store/old-mugicrew", nil }, nil)
	setMain("r1")
	sig := make(chan os.Signal, 2)
	res, states := runFull(t, l, sig)
	waitState(t, states, "on")
	if s := waitState(t, states, "on"); s.Rev != "r1" {
		t.Fatalf("State = %+v; want Rev r1", s)
	}
	sig <- syscall.SIGTERM
	waitRes(t, res)
	if got := reqEvents(*evs); len(got) != 0 {
		t.Fatalf("events = %v; want none", got)
	}
}

// Main equal to the running rev: current, nothing built.
func TestSigusr2AlreadyCurrent(t *testing.T) {
	evs := captureEvents(t)
	l, setMain, builds := asked(t, newOutPath, nil)
	setMain("r0")
	sig := make(chan os.Signal, 2)
	res, _ := runFull(t, l, sig)
	sig <- syscall.SIGUSR2
	waitReq(t, evs, 1)
	sig <- syscall.SIGTERM
	waitRes(t, res)
	if got := reqEvents(*evs); !slices.Equal(got, []string{"restart.requested:current"}) || builds.Load() != 0 {
		t.Fatalf("events = %v builds=%d; want only requested:current", got, builds.Load())
	}
}

// A failed asked build sets FailedRev on an unwatched loop, and the next SIGUSR2
// for the same rev builds again.
func TestSigusr2FailedBuildIsStaleAndRetried(t *testing.T) {
	captureEvents(t)
	l, _, builds := asked(t, newOutPath, func(context.Context, string) (string, error) { return "", errors.New("boom") })
	sig := make(chan os.Signal, 2)
	res, states := runFull(t, l, sig)
	<-states
	for i := int32(1); i <= 2; i++ {
		sig <- syscall.SIGUSR2
		for s := waitState(t, states, "on"); s.FailedRev != "r1"; s = waitState(t, states, "on") {
		}
		if builds.Load() != i {
			t.Fatalf("builds = %d; want %d", builds.Load(), i)
		}
	}
	sig <- syscall.SIGTERM
	waitRes(t, res)
}

// A request during a watched tick's build joins it; back-to-back requests are one build.
func TestSigusr2JoinsBuildInFlight(t *testing.T) {
	evs := captureEvents(t)
	l, _, _, release, g := blockingLoop(t)
	defer close(release)
	inBuild, go_ := make(chan struct{}), make(chan struct{})
	setMain, _, builds := nix(t, idle(g, l), newOutPath, func(context.Context, string) (string, error) {
		close(inBuild)
		<-go_
		return newBin, nil
	})
	setMain("r1")
	sig := make(chan os.Signal, 4)
	res, _ := runFull(t, l, sig)
	<-inBuild
	sig <- syscall.SIGUSR2
	sig <- syscall.SIGUSR2
	waitReq(t, evs, 2) // build.started + a request; repeats merge in the one-slot asks
	close(go_)
	if got := waitRes(t, res); got.r == nil {
		t.Fatal("want a restart")
	}
	if builds.Load() != 1 {
		t.Fatalf("builds = %d; want 1", builds.Load())
	}
	if got := reqEvents(*evs); got[0] != "build.started" || got[1] != "restart.requested:building" || (*evs)[1].Attrs["joined"] != true {
		t.Fatalf("events = %v; want build.started then a joined request", got)
	}
}

// Back-to-back requests on an idle loop: one build.
func TestSigusr2RequestsMerge(t *testing.T) {
	evs := captureEvents(t)
	gate := make(chan struct{})
	l, _, builds := asked(t, newOutPath, func(context.Context, string) (string, error) { <-gate; return newBin, nil })
	sig := make(chan os.Signal, 4)
	res, _ := runFull(t, l, sig)
	sig <- syscall.SIGUSR2
	sig <- syscall.SIGUSR2
	waitReq(t, evs, 2) // a request and the one build.started; repeats merge
	close(gate)
	waitRes(t, res)
	if builds.Load() != 1 {
		t.Fatalf("builds = %d; want 1", builds.Load())
	}
}

// Without a source dir: unsourced.
func TestSigusr2Unsourced(t *testing.T) {
	evs := captureEvents(t)
	l, _, builds := asked(t, newOutPath, nil)
	l.SourceDir = ""
	sig := make(chan os.Signal, 2)
	res, _ := runFull(t, l, sig)
	sig <- syscall.SIGUSR2
	waitReq(t, evs, 1)
	sig <- syscall.SIGTERM
	waitRes(t, res)
	if got := reqEvents(*evs); !slices.Equal(got, []string{"restart.requested:unsourced"}) || builds.Load() != 0 {
		t.Fatalf("events = %v builds=%d; want only unsourced", got, builds.Load())
	}
}

// In a stop drain a request is answered stopping; in a restart drain, draining.
func TestSigusr2DuringDrains(t *testing.T) {
	evs := captureEvents(t)
	l, _, started, release, _ := blockingLoop(t)
	sig := make(chan os.Signal, 4)
	errc, states := run(t, l, sig)
	<-started
	sig <- syscall.SIGTERM
	waitState(t, states, "draining")
	sig <- syscall.SIGUSR2
	waitReq(t, evs, 1)
	close(release)
	<-errc
	if got := reqEvents(*evs); !slices.Equal(got, []string{"restart.requested:stopping"}) {
		t.Fatalf("stop drain events = %v; want stopping", got)
	}

	evs = captureEvents(t)
	_, _, sig, res, _, release, _, _ := restartDraining(t)
	sig <- syscall.SIGUSR2
	waitReq(t, evs, 3) // build.started, build.done, restart.requested
	close(release)
	waitRes(t, res)
	if got := reqEvents(*evs); !slices.Equal(got, []string{"build.started", "build.done", "restart.requested:draining"}) {
		t.Fatalf("restart drain events = %v; want draining", got)
	}
}

// A stop beats an asked build: it cancels the build and Run returns nil.
func TestStopCancelsAskedBuild(t *testing.T) {
	captureEvents(t)
	inBuild := make(chan struct{})
	l, _, _ := asked(t, newOutPath, func(ctx context.Context, _ string) (string, error) {
		close(inBuild)
		<-ctx.Done()
		return "", ctx.Err()
	})
	sig := make(chan os.Signal, 2)
	res, _ := runFull(t, l, sig)
	sig <- syscall.SIGUSR2
	<-inBuild
	sig <- syscall.SIGTERM
	if got := waitRes(t, res); got.r != nil || got.err != nil {
		t.Fatalf("Run = %+v; want nil, nil", got)
	}
}

// landingLoop is a Loop with a faked clock and a stub effort for one Landing.
func landingLoop(t *testing.T, clock *time.Time, steps ...step) (*Loop, bd.Bead, *bdtest.Fake) {
	t.Helper()
	oNow := now
	t.Cleanup(func() { now = oNow })
	now = func() time.Time { return *clock }
	l, b, g := failLoop(t, steps...)
	b.Kind = contract.KindLanding
	g.Seed(b)
	l.Crew = map[string]contract.Crewmate{ownerOf(b): idleCrew{}}
	l.LandingPoll = time.Minute
	return l, b, g
}

// dispatched is the ids a tick would dispatch from ready.
func dispatched(t *testing.T, l *Loop, ready ...bd.Bead) []string {
	t.Helper()
	cands, err := l.candidates(ready, nil)
	if err != nil {
		t.Fatal(err)
	}
	return bd.IDs(cands)
}

// A Landing is a candidate when unstamped, or when its last effort ended over
// LandingPoll ago; the stamp is taken at effort end, pass or fail.
func TestLandingPacedFromEffortEnd(t *testing.T) {
	seedParents(t, bd.Bead{Parent: "mc-c"})
	for name, st := range map[string]step{"passed": stepFailed, "failed": stepCutErr} {
		t0 := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
		clock := t0
		l, b, _ := landingLoop(t, &clock, st)
		if got := dispatched(t, l, b); !slices.Equal(got, []string{b.ID}) {
			t.Fatalf("%s: unstamped Landing candidates = %v, want it dispatched", name, got)
		}
		// the effort runs a long time: the clock moves while it runs
		runEffort = func(contract.Ctx, contract.Crewmate, bd.Bead, io.Writer, string, dispatch.InflightFunc) (dispatch.Outcome, error) {
			clock = clock.Add(10 * time.Minute)
			return dispatch.Outcome{Cut: st.cut}, st.err
		}
		l.dispatch(b)
		l.wg.Wait()
		clock = clock.Add(30 * time.Second)
		if got := dispatched(t, l, b); len(got) != 0 {
			t.Errorf("%s: 30s after effort end candidates = %v, want none", name, got)
		}
		clock = clock.Add(31 * time.Second)
		if got := dispatched(t, l, b); !slices.Equal(got, []string{b.ID}) {
			t.Errorf("%s: 61s after effort end candidates = %v, want the Landing", name, got)
		}
	}
}

// Paced-out ticks never advance the failure count: three failed efforts, each
// separated by skipped ticks, pause the Landing exactly once.
func TestLandingPacedSkipLeavesFailureCount(t *testing.T) {
	seedParents(t, bd.Bead{Parent: "mc-c"})
	t0 := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	clock := t0
	l, b, g := landingLoop(t, &clock, stepCutErr, stepCutErr, stepFailed)
	for _, step := range []time.Duration{0, 15, 15, 31, 15, 46} { // seconds: due, skip, skip, due, skip, due
		clock = clock.Add(step * time.Second)
		for _, id := range dispatched(t, l, b) {
			if id != b.ID {
				t.Fatalf("unexpected candidate %s", id)
			}
			l.dispatch(b)
			l.wg.Wait()
		}
	}
	if want := []string{b.ID + " failing"}; !slices.Equal(pausesOf(g, b.ID), want) {
		t.Fatalf("pauses = %q, want %q", pausesOf(g, b.ID), want)
	}
}

// Landing pacing leaves latches (own interval) and other kinds unpaced.
func TestLandingPacingLeavesOtherKinds(t *testing.T) {
	seedParents(t, bd.Bead{Parent: "mc-c"})
	oNow := now
	t.Cleanup(func() { now = oNow })
	t0 := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return t0 }
	l := &Loop{LandingPoll: time.Hour, JiraPoll: time.Second}
	l.checked = map[string]time.Time{
		"latch": t0.Add(-time.Minute),
		"res":   t0,
	}
	got := dispatched(t, l,
		bd.Bead{ID: "latch", Kind: contract.KindLatch, Status: "open"},
		bd.Bead{ID: "res", Kind: contract.KindResearch, Status: "open", Parent: "mc-c"},
	)
	if want := []string{"latch", "res"}; !slices.Equal(got, want) {
		t.Errorf("candidates = %v, want %v", got, want)
	}
}

func stubAutoApprove(t *testing.T, on *bool) {
	t.Helper()
	o := ReadAutoApprove
	t.Cleanup(func() { ReadAutoApprove = o; registry.ResetModeSnapshots() })
	ReadAutoApprove = func() AutoApprove { return AutoApprove{On: *on} }
}

// An open Approval is a loop candidate only while the tick's auto-approve stamp is
// on and the bead lacks auto-approve:failed; a flip between ticks moves it in or
// out of candidacy, and a claimed one counts in the pool (ADR 0346).
func TestTickDispatchesApprovalOnlyWhileAutoApproveIsOn(t *testing.T) {
	oClaim, oRun := claimBead, runEffort
	t.Cleanup(func() { claimBead, runEffort = oClaim, oRun })
	on := false
	stubAutoApprove(t, &on)
	cp := bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "in_progress"} // a claimed container is no candidate
	plain := bd.Bead{ID: "plain", Kind: contract.KindApproval, Status: "open", Parent: "cp"}
	marked := bd.Bead{ID: "marked", Kind: contract.KindApproval, Status: "open", Parent: "cp", Labels: []string{registry.AutoApproveFailedLabel}}
	bdtest.New(t, cp, plain, marked)
	var claimed []string
	claimBead = func(b bd.Bead) (*liveness.Hold, error) {
		claimed = append(claimed, b.ID)
		return nil, errors.New("stop")
	}
	l := &Loop{Crew: map[string]contract.Crewmate{"luffy": nil}}
	tick := func() []string {
		claimed = nil
		if err := l.tick(); err != nil {
			t.Fatal(err)
		}
		l.wg.Wait()
		return claimed
	}
	if got := tick(); len(got) != 0 {
		t.Errorf("off: claimed %v, want none", got)
	}
	on = true
	if got := tick(); !slices.Equal(got, []string{"plain"}) {
		t.Errorf("on: claimed %v, want only the unmarked Approval", got)
	}
	on = false
	if got := tick(); len(got) != 0 {
		t.Errorf("flipped off: claimed %v, want none", got)
	}
}

func TestCountInflightCountsClaimedApprovalOnlyWhileAutoApproveIsOn(t *testing.T) {
	on := false
	stubAutoApprove(t, &on)
	claimed := bd.Bead{ID: "ap", Kind: contract.KindApproval, Status: "in_progress"}
	StampModeSnapshots([]bd.Bead{claimed})
	if n := CountInflight([]bd.Bead{claimed}, nil); n != 0 {
		t.Errorf("off: CountInflight = %d, want 0 (a HITL Approval takes no slot)", n)
	}
	on = true
	StampModeSnapshots([]bd.Bead{claimed})
	if n := CountInflight([]bd.Bead{claimed}, nil); n != 1 {
		t.Errorf("on: CountInflight = %d, want 1", n)
	}
	if !IsActiveAFKEffort(claimed) {
		t.Error("on: a claimed Approval should be an active AFK effort")
	}
	claimed.Labels = []string{registry.AutoApproveFailedLabel}
	if n := CountInflight([]bd.Bead{claimed}, nil); n != 0 || IsAFKLeaf(claimed) {
		t.Errorf("marked: CountInflight = %d, IsAFKLeaf = %v; want 0, false", n, IsAFKLeaf(claimed))
	}
}

// Run refuses to start while any kind:task bead remains, naming mugicrew doctor fix,
// and takes no work: no tick reads the graph (ADR 0355).
func TestRunRefusesLegacyTaskBeads(t *testing.T) {
	l, _, _, _, ticks := blockingLoop(t)
	ticks.Seed(bd.Bead{ID: "mc-old", Status: "closed", Labels: []string{"kind:task"}})
	errc, states := run(t, l, make(chan os.Signal, 1))
	err := <-errc
	if err == nil || !strings.Contains(err.Error(), "mugicrew doctor fix") {
		t.Fatalf("Run error = %v; want one naming mugicrew doctor fix", err)
	}
	if len(states) != 0 {
		t.Errorf("Run reported %d state(s); want none", len(states))
	}
	if n := ticks.Load(); n != 0 {
		t.Errorf("ticks = %d; want no work taken", n)
	}
}

// The backup job fires every BackupInterval while the loop is on and through a
// stop drain, hands Sync the loop trigger, and stops when Run returns. A push
// that fails is the job's own (Sync records backup.failed): the loop writes no
// loop.tick_failed and keeps polling.
func TestBackupJobRunsOnAndDrainingAndStopsWithRun(t *testing.T) {
	evs := captureEvents(t)
	l, _, started, release, ticks := blockingLoop(t)
	var calls atomic.Int32
	var trigger atomic.Value
	oSync, oEvery := backupSync, BackupInterval
	t.Cleanup(func() { backupSync, BackupInterval = oSync, oEvery })
	BackupInterval = 5 * time.Millisecond
	backupSync = func(_, tr string) (backup.Outcome, error) {
		trigger.Store(tr)
		calls.Add(1)
		return backup.Failed, errors.New("dolt: push refused")
	}
	waitCalls := func(n int32) {
		t.Helper()
		waitFor(t, fmt.Sprintf("%d backup calls", n), func() bool { return calls.Load() >= n })
	}
	sig := make(chan os.Signal, 2)
	errc, _ := run(t, l, sig)
	<-started
	waitCalls(2)
	if got := trigger.Load(); got != eventlog.BackupLoop {
		t.Errorf("trigger = %v, want %q", got, eventlog.BackupLoop)
	}
	if ticks.Load() < 2 {
		waitTicks := time.Now().Add(5 * time.Second)
		for ticks.Load() < 2 && time.Now().Before(waitTicks) {
			time.Sleep(time.Millisecond)
		}
		if ticks.Load() < 2 {
			t.Fatal("loop stopped polling after a failed backup push")
		}
	}
	sig <- syscall.SIGTERM // draining: the effort is still in flight
	<-l.gen.Load().stop    // the signal goroutine has acted: the calls counted next are during the drain
	n := calls.Load()
	waitCalls(n + 2)
	close(release)
	if err := <-errc; err != nil {
		t.Fatalf("Run = %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	stopped := calls.Load()
	time.Sleep(30 * time.Millisecond)
	if calls.Load() != stopped {
		t.Error("backup job kept running after Run returned")
	}
	for _, e := range *evs {
		if e.Name == "loop.tick_failed" {
			t.Errorf("a failed backup push became %+v", e)
		}
	}
}

// The backup job keeps firing while the loop is limited: a Plan usage hold stops
// dispatch, not the backup.
func TestBackupJobRunsWhileLimited(t *testing.T) {
	captureEvents(t)
	l, _, started, release, _ := blockingLoop(t)
	var calls atomic.Int32
	oSync, oEvery := backupSync, BackupInterval
	t.Cleanup(func() { backupSync, BackupInterval = oSync, oEvery })
	BackupInterval = 5 * time.Millisecond
	backupSync = func(_, _ string) (backup.Outcome, error) {
		calls.Add(1)
		return backup.Pushed, nil
	}
	reset := time.Now().Add(time.Hour)
	sig := make(chan os.Signal, 4)
	errc, states := run(t, l, sig)
	<-started
	l.mu.Lock()
	l.limitedUntil, l.limit = reset, contract.Limit{ResetsAt: reset, Source: "message"}
	l.mu.Unlock()
	sig <- syscall.SIGTERM
	waitState(t, states, "draining")
	sig <- syscall.SIGUSR1
	waitState(t, states, "limited")
	n := calls.Load()
	waitFor(t, "backup calls while limited", func() bool { return calls.Load() >= n+2 })
	sig <- syscall.SIGTERM
	close(release)
	if err := <-errc; err != nil {
		t.Fatalf("Run = %v", err)
	}
}

// The backup job pushes when it starts, not only after a full BackupInterval: a
// loop that restarts onto each landed build starts a fresh job every time, and
// waiting an hour from each start would never push.
func TestBackupJobPushesOnStartWithoutWaitingAnInterval(t *testing.T) {
	var calls atomic.Int32
	oSync, oEvery := backupSync, BackupInterval
	t.Cleanup(func() { backupSync, BackupInterval = oSync, oEvery })
	BackupInterval = time.Hour
	backupSync = func(_, _ string) (backup.Outcome, error) {
		calls.Add(1)
		return backup.Pushed, nil
	}
	quit := make(chan struct{})
	done := make(chan struct{})
	go runBackups(quit, done)
	waitFor(t, "a fresh backup job's first push", func() bool { return calls.Load() >= 1 })
	close(quit)
	<-done
}

// Run joins the backup job: a push in flight when the stop completes holds Run
// open, so it cannot outlive Run into the exec of a restart.
func TestRunWaitsForInFlightBackupPush(t *testing.T) {
	l, _, started, release, _ := blockingLoop(t)
	inPush, finish := make(chan struct{}), make(chan struct{})
	var once sync.Once
	oSync, oEvery := backupSync, BackupInterval
	t.Cleanup(func() { backupSync, BackupInterval = oSync, oEvery })
	BackupInterval = time.Hour
	backupSync = func(_, _ string) (backup.Outcome, error) {
		once.Do(func() { close(inPush) })
		<-finish
		return backup.Pushed, nil
	}
	sig := make(chan os.Signal, 2)
	errc, _ := run(t, l, sig)
	<-started
	<-inPush
	sig <- syscall.SIGTERM
	close(release)
	select {
	case err := <-errc:
		t.Fatalf("Run returned %v with a backup push in flight", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(finish)
	if err := <-errc; err != nil {
		t.Fatalf("Run = %v", err)
	}
}

// An Approval is an AFK leaf under gitlab, except while it waits on its MR's un-draft.
func TestIsAFKLeafRefusesAnApprovalAwaitingUndraft(t *testing.T) {
	registry.SetGitlab(true)
	t.Cleanup(registry.ResetModeSnapshots)
	fresh := bd.Bead{Kind: contract.KindApproval, Status: "open", Description: "Commit: abc"}
	waiting := fresh
	waiting.Description += "\nMR: !7\nMR link: https://gl/x/-/merge_requests/7"
	if !IsAFKLeaf(fresh) {
		t.Error("an Approval without an MR: line is an AFK leaf under gitlab")
	}
	if IsAFKLeaf(waiting) {
		t.Error("an Approval with an MR: line is waiting, not a leaf")
	}
}

// A Rollback with a recorded revert MR is paced on LandingPoll from its last effort's
// end; one with no MR: line, or no stamp, is always due.
func TestRollbackPacedOnLandingPoll(t *testing.T) {
	oNow := now
	t.Cleanup(func() { now = oNow })
	t0 := time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return t0 }
	l := &Loop{LandingPoll: time.Minute}
	withMR := bd.Bead{ID: "rb", Kind: contract.KindRollback, Description: "Revert.\n\nMR: !7\n"}
	noMR := bd.Bead{ID: "rb", Kind: contract.KindRollback, Description: "Revert."}
	for _, tc := range []struct {
		name string
		b    bd.Bead
		age  time.Duration
		want bool
	}{
		{"MR inside poll", withMR, 30 * time.Second, true},
		{"MR past poll", withMR, 2 * time.Minute, false},
		{"no MR, fresh stamp", noMR, time.Second, false},
	} {
		l.checked = map[string]time.Time{"rb": t0.Add(-tc.age)}
		if got := l.paceNotDue(tc.b); got != tc.want {
			t.Errorf("%s: paceNotDue = %v, want %v", tc.name, got, tc.want)
		}
	}
	l.checked = nil
	if l.paceNotDue(withMR) {
		t.Error("unstamped Rollback must be due")
	}
	l.stampChecked(noMR) // the effort that wrote the MR: line started without it
	if !l.paceNotDue(withMR) {
		t.Error("stamped Rollback with an MR must not be due")
	}
}

// An Errand-held Rollback readmitted by Readmit is skipped as paced inside its interval,
// and the skip leaves its consecutive-failure count alone.
func TestReadmittedRollbackSkippedWhilePaced(t *testing.T) {
	oNow := now
	t.Cleanup(func() { now = oNow })
	t0 := time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return t0 }
	errand := bd.Bead{ID: "ws-errand", Kind: contract.KindErrand, Status: "open"}
	rb := bd.Bead{ID: "ws-rb", Kind: contract.KindRollback, Status: "open", BlockedBy: []string{"ws-errand"}, Description: "MR: !7\n"}
	got := Readmit([]bd.Bead{errand}, []bd.Bead{errand, rb})
	if !slices.Contains(bd.IDs(got), "ws-rb") {
		t.Fatalf("Readmit = %v, want the Rollback", bd.IDs(got))
	}
	l := &Loop{LandingPoll: time.Minute, failing: map[string]int{"ws-rb": 2}}
	l.checked = map[string]time.Time{"ws-rb": t0.Add(-10 * time.Second)}
	cands, err := l.candidates(got, nil)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(bd.IDs(cands), "ws-rb") {
		t.Errorf("candidates = %v, want the paced Rollback skipped", bd.IDs(cands))
	}
	if l.failing["ws-rb"] != 2 {
		t.Errorf("failing = %v, want unchanged", l.failing)
	}
}

// The reap deletes a closed integrated bead's branch (in its owning repo) and logs it; it
// keeps an open bead's, a checked-out one, and one ahead of its cut ref; a failing delete
// is logged and nothing else fails.
func TestReapIntegrated(t *testing.T) {
	origC, origD := reapCheckedOut, reapDelete
	t.Cleanup(func() { reapCheckedOut, reapDelete = origC, origD })
	status := map[string]string{"done": "closed", "kid": "closed", "open": "open", "tree": "closed", "ahead": "closed", "bad": "closed"}
	var graph []bd.Bead
	for id, st := range status {
		graph = append(graph, bd.Bead{ID: id, Status: st})
	}
	bdtest.New(t, graph...)
	reads := map[git.Repo]int{}
	reapCheckedOut = func(r git.Repo) (map[string]bool, error) {
		reads[r]++
		return map[string]bool{"effort/tree": true}, nil
	}
	type del struct {
		repo   git.Repo
		branch string
	}
	var dels []del
	reapDelete = func(r git.Repo, b string) error {
		dels = append(dels, del{r, b})
		if b == "effort/bad" {
			return errors.New("boom")
		}
		return nil
	}
	evs := captureEvents(t)
	set := git.NewEffortSet()
	for _, id := range []string{"done", "kid", "open", "tree", "ahead", "bad"} {
		set.Branches[id] = true
		if id != "ahead" {
			set.Integrated[id] = true
		}
	}
	set.Owner["kid"] = git.Repo("/ws/child")
	reapIntegrated(set)
	want := []del{{"", "effort/bad"}, {"", "effort/done"}, {"/ws/child", "effort/kid"}}
	slices.SortFunc(dels, func(a, b del) int { return strings.Compare(a.branch, b.branch) })
	if !slices.Equal(dels, want) {
		t.Errorf("deletes = %v, want %v", dels, want)
	}
	if reads[""] != 1 || reads["/ws/child"] != 1 {
		t.Errorf("worktree reads = %v, want one per repo", reads)
	}
	var deleted, kept int
	for _, e := range *evs {
		switch e.Name {
		case "branch.deleted":
			deleted++
		case "branch.kept":
			kept++
		}
	}
	if deleted != 2 || kept != 1 {
		t.Errorf("events = %+v, want 2 branch.deleted and 1 branch.kept", *evs)
	}
	reapIntegrated(nil) // no set: nothing to do
}

func TestClearHoldsPacedOnLandingPollAndPruned(t *testing.T) {
	oNow, oStep := now, ClearHolds
	t.Cleanup(func() { now, ClearHolds = oNow, oStep })
	t0 := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return t0 }
	var asked []string
	ClearHolds = func(open []bd.Bead, due func(string) bool, checked func(string)) {
		for _, b := range open {
			if due(b.ID) {
				asked = append(asked, b.ID)
				checked(b.ID) // a failed check stamps too
			}
		}
	}
	l := &Loop{LandingPoll: time.Minute}
	open := []bd.Bead{{ID: "h1"}, {ID: "h2"}}
	l.clearHolds(open)
	if len(asked) != 2 {
		t.Fatalf("a newly seen hold is due at once: %v", asked)
	}
	asked = nil
	now = func() time.Time { return t0.Add(30 * time.Second) }
	l.clearHolds(open)
	if len(asked) != 0 {
		t.Fatalf("a hold checked within the poll is not re-read: %v", asked)
	}
	now = func() time.Time { return t0.Add(2 * time.Minute) }
	l.clearHolds(open[:1])
	if len(asked) != 1 || asked[0] != "h1" {
		t.Fatalf("past the poll h1 is due: %v", asked)
	}
	if _, ok := l.holdChecked["h2"]; ok {
		t.Fatal("an Errand that left the open set must be pruned")
	}
	if len(l.checked) != 0 {
		t.Fatal("hold checks must not feed the latch pacing map")
	}
}

// holdTick runs n ticks over a graph seeded with open (all unclosed), with the step recording
// the Errands it was asked to check, and returns them with the paused:* causes the graph ends
// with; a claim fails the test.
func holdTick(t *testing.T, n int, open []bd.Bead) (checked []string, pauses []string) {
	t.Helper()
	notLanded(t)
	oClaim, oStep, oNow := claimBead, ClearHolds, now
	t.Cleanup(func() { claimBead, ClearHolds, now = oClaim, oStep, oNow })
	t0 := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)
	g := bdtest.New(t, open...)
	claimBead = func(b bd.Bead) (*liveness.Hold, error) { t.Errorf("claimed %s", b.ID); return nil, nil }
	ClearHolds = func(open []bd.Bead, due func(string) bool, stamp func(string)) {
		for _, b := range open {
			if b.Kind == contract.KindErrand && due(b.ID) {
				checked = append(checked, b.ID)
				stamp(b.ID)
			}
		}
	}
	l := &Loop{LandingPoll: time.Minute}
	for i := range n {
		now = func() time.Time { return t0.Add(time.Duration(i) * 2 * time.Minute) }
		if err := l.tick(); err != nil {
			t.Fatal(err)
		}
	}
	return checked, pausesOf(g, bd.IDs(open)...)
}

// A hold under a held Chart is absent from bd ready yet still checked each period.
func TestHoldUnderHeldChartIsStillChecked(t *testing.T) {
	hold := bd.Bead{ID: "h1", Kind: contract.KindErrand, Status: "open", Parent: "mc-c"}
	chart := bd.Bead{ID: "mc-c", Kind: contract.KindChart, Status: "open", BlockedBy: []string{"h1"}, Labels: []string{"hold"}}
	checked, pauses := holdTick(t, 2, []bd.Bead{hold, chart})
	if !slices.Equal(checked, []string{"h1", "h1"}) || len(pauses) != 0 {
		t.Fatalf("checked %v pauses %v", checked, pauses)
	}
}

// Repeated checks of a hold never write paused:failing on the Errand or its container, a
// Landing under an already-filed hold included (Spec D2: after three ticks still not paused).
func TestHoldChecksNeverPause(t *testing.T) {
	hold := bd.Bead{ID: "h1", Kind: contract.KindErrand, Status: "open", Parent: "mc-cp"}
	cp := bd.Bead{ID: "mc-cp", Kind: contract.KindCheckpoint, Status: "open"}
	landing := bd.Bead{ID: "mc-l", Kind: contract.KindLanding, Status: "open", Parent: "mc-cp", BlockedBy: []string{"h1"}}
	checked, pauses := holdTick(t, 4, []bd.Bead{hold, cp, landing})
	if len(checked) != 4 || len(pauses) != 0 {
		t.Fatalf("checked %v pauses %v, want 4 checks and no pause", checked, pauses)
	}
}

// An adopted grilling or prototype waits for the human's launch: neither is an AFK leaf.
func TestAdoptedGrillingAndPrototypeAreNotAFKLeaves(t *testing.T) {
	for _, k := range []contract.Kind{contract.KindGrilling, contract.KindPrototype} {
		if IsAFKLeaf(bd.Bead{Kind: k, Status: "open", Description: "Adopted: effort/x (work of y, finished; integrate and close)"}) {
			t.Errorf("%s is dispatched AFK", k)
		}
	}
}

// The sync job syncs at start (loop-start), on the interval (timer) and once at stop
// after the drain (loop-stop); a failed sync is the job's own and the loop keeps polling.
func TestSyncJobStartsTicksAndSyncsAtStopAfterDrain(t *testing.T) {
	captureEvents(t)
	l, _, started, release, _ := blockingLoop(t)
	var mu sync.Mutex
	var triggers []string
	var drained atomic.Bool
	var stopAfterDrain atomic.Bool
	oSync, oEvery := syncGraph, SyncInterval
	t.Cleanup(func() { syncGraph, SyncInterval = oSync, oEvery })
	SyncInterval = 5 * time.Millisecond
	syncGraph = func(_, tr string) (graphsync.Outcome, graphsync.Result, error) {
		mu.Lock()
		defer mu.Unlock()
		triggers = append(triggers, tr)
		if tr == eventlog.SyncLoopStop {
			stopAfterDrain.Store(drained.Load())
		}
		return graphsync.Failed, graphsync.Result{}, errors.New("offline")
	}
	snap := func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(triggers) }
	sig := make(chan os.Signal, 2)
	errc, _ := run(t, l, sig)
	<-started
	waitFor(t, "start and two timer syncs", func() bool { return len(snap()) >= 3 })
	if got := snap(); got[0] != eventlog.SyncLoopStart || got[1] != eventlog.SyncTimer {
		t.Errorf("triggers = %v, want loop-start then timer", got)
	}
	sig <- syscall.SIGTERM
	<-l.gen.Load().stop
	if slices.Contains(snap(), eventlog.SyncLoopStop) {
		t.Fatal("loop-stop synced before the drain finished")
	}
	drained.Store(true)
	close(release)
	if err := <-errc; err != nil {
		t.Fatalf("Run = %v", err)
	}
	got := snap()
	if got[len(got)-1] != eventlog.SyncLoopStop || !stopAfterDrain.Load() {
		t.Errorf("triggers = %v: want loop-stop last, after the drain", got)
	}
	n := len(got)
	time.Sleep(30 * time.Millisecond)
	if len(snap()) != n {
		t.Error("sync job kept running after Run returned")
	}
}

// A sync hold stops every dispatch, a Mechanical landing included, while housekeeping
// runs; the next clean sync lifts it (Spec mc-wuaek.10 D3).
func TestSyncHoldStopsAllDispatchUntilACleanSync(t *testing.T) {
	g := seedParents(t, bd.Bead{Parent: "mc-c"})
	notLanded(t)
	oClaim, oRun, oStatus := claimBead, runEffort, eventlog.CurrentSyncStatus
	t.Cleanup(func() { claimBead, runEffort, eventlog.CurrentSyncStatus = oClaim, oRun, oStatus })
	g.Seed(bd.Bead{ID: "land", Kind: contract.KindLanding, Status: "open", Parent: "mc-c"},
		bd.Bead{ID: "build", Kind: contract.KindBuild, Status: "open", Parent: "mc-c"})
	claimBead = func(bd.Bead) (*liveness.Hold, error) { return nil, nil }
	var ran []string
	var ranMu sync.Mutex
	runEffort = func(_ contract.Ctx, _ contract.Crewmate, b bd.Bead, _ io.Writer, _ string, _ dispatch.InflightFunc) (dispatch.Outcome, error) {
		ranMu.Lock()
		defer ranMu.Unlock()
		ran = append(ran, b.ID)
		return dispatch.Outcome{Cut: dispatch.CutOK}, nil
	}
	held := eventlog.SyncStatus{Failed: true, Class: eventlog.SyncConflict}
	eventlog.CurrentSyncStatus = func() eventlog.SyncStatus { return held }
	housekept := 0
	oClear := ClearHolds
	t.Cleanup(func() { ClearHolds = oClear })
	ClearHolds = func([]bd.Bead, func(string) bool, func(string)) { housekept++ }
	l := &Loop{Crew: map[string]contract.Crewmate{"nami": nil, "jinbe": nil, "franky": nil}}
	if err := l.tick(); err != nil {
		t.Fatal(err)
	}
	l.wg.Wait()
	if len(ran) != 0 || housekept == 0 {
		t.Fatalf("under the hold ran = %v, housekeeping runs = %d; want no dispatch and housekeeping", ran, housekept)
	}
	held = eventlog.SyncStatus{} // a clean sync.done is the latest event
	if err := l.tick(); err != nil {
		t.Fatal(err)
	}
	l.wg.Wait()
	slices.Sort(ran)
	if !slices.Equal(ran, []string{"build", "land"}) {
		t.Fatalf("after the clean sync ran = %v", ran)
	}
}

// A held Device stays held across an offline timer tick: the pre-merge transient that
// follows a conflict is the latest attempt but leaves the hold standing.
func TestSyncHoldSurvivesAPreMergeTransient(t *testing.T) {
	at := time.Unix(1, 0)
	conflict := eventlog.Event{Msg: "sync.failed", Time: at, Raw: map[string]any{"class": eventlog.SyncConflict, "kind": "edit", "beads": "a", "reached_merge": true}}
	offline := eventlog.Event{Msg: "sync.failed", Time: at.Add(time.Minute), Raw: map[string]any{"class": eventlog.SyncTransient, "err": "offline", "reached_merge": false}}
	st := eventlog.SyncStatusOf([]eventlog.Event{conflict, offline})
	if !st.Held() || st.HoldReason() == "" {
		t.Fatalf("status after an offline tick = %+v", st)
	}
}

// A land hold stops every dispatch, a Mechanical landing included, while housekeeping
// runs; it lifts once main holds the sha (Spec mc-wuaek.10 D10). HITL launches do not
// pass through the tick.
func TestLandHoldStopsAllDispatchUntilMainHoldsTheSha(t *testing.T) {
	g := seedParents(t, bd.Bead{Parent: "mc-c"})
	notLanded(t)
	oClaim, oRun, oHold, oClear := claimBead, runEffort, landHold, ClearHolds
	t.Cleanup(func() { claimBead, runEffort, landHold, ClearHolds = oClaim, oRun, oHold, oClear })
	g.Seed(bd.Bead{ID: "land", Kind: contract.KindLanding, Status: "open", Parent: "mc-c"},
		bd.Bead{ID: "build", Kind: contract.KindBuild, Status: "open", Parent: "mc-c"})
	claimBead = func(bd.Bead) (*liveness.Hold, error) { return nil, nil }
	var ran []string
	var ranMu sync.Mutex
	runEffort = func(_ contract.Ctx, _ contract.Crewmate, b bd.Bead, _ io.Writer, _ string, _ dispatch.InflightFunc) (dispatch.Outcome, error) {
		ranMu.Lock()
		defer ranMu.Unlock()
		ran = append(ran, b.ID)
		return dispatch.Outcome{Cut: dispatch.CutOK}, nil
	}
	reason := "main is behind the graph: the land abc is not in it; run `git pull`"
	landHold = func() string { return reason }
	housekept := 0
	ClearHolds = func([]bd.Bead, func(string) bool, func(string)) { housekept++ }
	l := &Loop{Crew: map[string]contract.Crewmate{"nami": nil, "jinbe": nil, "franky": nil}}
	if err := l.tick(); err != nil {
		t.Fatal(err)
	}
	l.wg.Wait()
	if len(ran) != 0 || housekept == 0 {
		t.Fatalf("under the hold ran = %v, housekeeping runs = %d", ran, housekept)
	}
	reason = ""
	if err := l.tick(); err != nil {
		t.Fatal(err)
	}
	l.wg.Wait()
	slices.Sort(ran)
	if !slices.Equal(ran, []string{"build", "land"}) {
		t.Fatalf("after the lift ran = %v", ran)
	}
}

// Under push the hold shows only after a fetch got no answer, and no dispatch fetches
// while it is up: the tick re-tries the fetch itself, and the hold lifts with no
// dispatch having run before it (Spec mc-wuaek.10 D10).
func TestLandHoldLiftsWhenTheTickRetriedFetchSucceeds(t *testing.T) {
	g := seedParents(t, bd.Bead{Parent: "mc-c"})
	notLanded(t)
	oClaim, oRun, oHold, oRetry := claimBead, runEffort, landHold, retryLandFetch
	t.Cleanup(func() { claimBead, runEffort, landHold, retryLandFetch = oClaim, oRun, oHold, oRetry })
	g.Seed(bd.Bead{ID: "build", Kind: contract.KindBuild, Status: "open", Parent: "mc-c"})
	claimBead = func(bd.Bead) (*liveness.Hold, error) { return nil, nil }
	var ran []string
	runEffort = func(_ contract.Ctx, _ contract.Crewmate, b bd.Bead, _ io.Writer, _ string, _ dispatch.InflightFunc) (dispatch.Outcome, error) {
		ran = append(ran, b.ID)
		return dispatch.Outcome{Cut: dispatch.CutOK}, nil
	}
	held := true
	landHold = func() string {
		if held {
			return "main is behind the graph and origin did not answer; retrying"
		}
		return ""
	}
	retries := 0
	retryLandFetch = func() { retries++; held = false }
	l := &Loop{Crew: map[string]contract.Crewmate{"nami": nil, "jinbe": nil, "franky": nil}}
	if err := l.tick(); err != nil {
		t.Fatal(err)
	}
	l.wg.Wait()
	if retries != 1 || !slices.Equal(ran, []string{"build"}) {
		t.Fatalf("retries = %d, ran = %v", retries, ran)
	}
}

// With auto-approve on, a paths = ["**/*.rs"] hitl rule keeps a Rust-touching Approval out
// of AFK dispatch while a non-Rust Approval still dispatches; the next stamp sees an edit.
func TestApprovalRuleKeepsRustApprovalOutOfAFKDispatch(t *testing.T) {
	oAuto, oRules, oPaths := ReadAutoApprove, ReadApprovalRules, changedPaths
	t.Cleanup(func() {
		ReadAutoApprove, ReadApprovalRules, changedPaths = oAuto, oRules, oPaths
		registry.ResetModeSnapshots()
	})
	ReadAutoApprove = func() AutoApprove { return AutoApprove{On: true, Source: "local"} }
	rules := ApprovalRules{Shared: []approvalmode.ApprovalRule{{Paths: []string{"**/*.rs"}, Mode: registry.HITL}}}
	ReadApprovalRules = func() ApprovalRules { return rules }
	changedPaths = func(_, pin string) ([]string, error) {
		return map[string][]string{"rs": {"src/a.rs"}, "md": {"docs/a.md"}}[pin], nil
	}
	cp := bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open"}
	rust := bd.Bead{ID: "ap1", Kind: contract.KindApproval, Status: "open", Parent: "cp", Description: "Commit: rs"}
	docs := bd.Bead{ID: "ap2", Kind: contract.KindApproval, Status: "open", Parent: "cp", Description: "Commit: md"}
	StampModeSnapshots([]bd.Bead{cp, rust, docs})
	if IsAFKLeaf(rust) {
		t.Error("a Rust-touching Approval dispatched AFK past its hitl rule")
	}
	if !IsAFKLeaf(docs) {
		t.Error("a non-Rust Approval should still dispatch AFK")
	}
	rules = ApprovalRules{} // a rule edit lands on the next stamp, no restart
	StampModeSnapshots([]bd.Bead{cp, rust, docs})
	if !IsAFKLeaf(rust) {
		t.Error("the rule edit did not take effect on the next stamp")
	}
}

// Run reaches its first poll while the loop-start warm's read is still blocked.
func TestRunPollsWhileWarmReadBlocks(t *testing.T) {
	l, _, started, release, _ := blockingLoop(t)
	block := make(chan struct{})
	o := warmGraph
	t.Cleanup(func() { warmGraph = o })
	warmGraph = func() (string, error) { <-block; return "", nil }
	sig := make(chan os.Signal, 2)
	errc, _ := run(t, l, sig)
	<-started // the first poll dispatched
	sig <- syscall.SIGTERM
	close(release)
	if err := <-errc; err != nil {
		t.Fatalf("Run = %v with the warm still blocked", err)
	}
	close(block)
}

func TestWarmLogsWarmedOnSuccess(t *testing.T) {
	evs := captureEvents(t)
	o := warmGraph
	t.Cleanup(func() { warmGraph = o })
	warmGraph = func() (string, error) { return "id", nil }
	runWarm()
	if len(*evs) != 1 || (*evs)[0].Name != "graph.warmed" || (*evs)[0].Level != slog.LevelInfo {
		t.Fatalf("events = %+v", *evs)
	}
}

func TestWarmLogsWarmFailedOnFailure(t *testing.T) {
	evs := captureEvents(t)
	o := warmGraph
	t.Cleanup(func() { warmGraph = o })
	warmGraph = func() (string, error) { return "", errors.New("dolt down") }
	runWarm()
	if len(*evs) != 1 || (*evs)[0].Name != "graph.warm_failed" || (*evs)[0].Level != slog.LevelError || (*evs)[0].Attrs["err"] != "dolt down" {
		t.Fatalf("events = %+v", *evs)
	}
}

// A timer tick skips its cycle while a Synced cycle's stamp is fresh and runs otherwise;
// the loop-start and loop-stop syncs never consult it (Spec mc-wuaek.21 D5).
func TestSyncTimerSkipsOnAFreshStamp(t *testing.T) {
	captureEvents(t)
	l, _, started, release, _ := blockingLoop(t)
	var mu sync.Mutex
	var triggers []string
	var fresh atomic.Bool
	fresh.Store(true)
	oSync, oEvery, oFresh := syncGraph, SyncInterval, syncFresh
	t.Cleanup(func() { syncGraph, SyncInterval, syncFresh = oSync, oEvery, oFresh })
	SyncInterval = 5 * time.Millisecond
	syncFresh = fresh.Load
	syncGraph = func(_, tr string) (graphsync.Outcome, graphsync.Result, error) {
		mu.Lock()
		defer mu.Unlock()
		triggers = append(triggers, tr)
		return graphsync.Synced, graphsync.Result{}, nil
	}
	snap := func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(triggers) }
	sig := make(chan os.Signal, 2)
	errc, _ := run(t, l, sig)
	<-started
	waitFor(t, "loop-start sync", func() bool { return len(snap()) >= 1 })
	time.Sleep(40 * time.Millisecond)
	if got := snap(); len(got) != 1 || got[0] != eventlog.SyncLoopStart {
		t.Fatalf("fresh stamp: triggers = %v, want only loop-start", got)
	}
	fresh.Store(false)
	waitFor(t, "a timer sync", func() bool { return slices.Contains(snap(), eventlog.SyncTimer) })
	sig <- syscall.SIGTERM
	<-l.gen.Load().stop
	close(release)
	if err := <-errc; err != nil {
		t.Fatalf("Run = %v", err)
	}
	if got := snap(); got[len(got)-1] != eventlog.SyncLoopStop {
		t.Errorf("triggers = %v: loop-stop must run regardless", got)
	}
}

func TestReleaseStrandedLatches(t *testing.T) {
	t.Cleanup(bd.PinActor("me@here"))
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	oNow, oRead, oRel, oHeld := now, peerRecords, releaseLatch, syncHeld
	t.Cleanup(func() { now, peerRecords, releaseLatch, syncHeld = oNow, oRead, oRel, oHeld })
	now = func() time.Time { return t0 }
	syncHeld = func() bool { return false }
	started := t0.Add(-time.Hour)
	rec := func(dead time.Duration, claims ...string) map[string]peerliveness.Record {
		return map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: t0.Add(-time.Minute), Claims: claims,
			DeadSince: map[string]time.Time{"l": t0.Add(-time.Minute - dead)}}}
	}
	latch := bd.Bead{ID: "l", Kind: contract.KindLatch, Status: "in_progress", Assignee: "al@desk", Started: started}
	for _, c := range []struct {
		name    string
		remote  bool
		held    bool
		recs    map[string]peerliveness.Record
		b       bd.Bead
		release bool
	}{
		{"due", true, false, rec(17 * time.Minute), latch, true},
		{"below T", true, false, rec(5 * time.Minute), latch, false},
		{"unknown (stale record)", true, false, map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: t0.Add(-time.Hour), DeadSince: map[string]time.Time{"l": t0.Add(-3 * time.Hour)}}}, latch, false},
		{"live", true, false, rec(17*time.Minute, "l"), latch, false},
		{"own latch", true, false, rec(17 * time.Minute), func() bd.Bead { b := latch; b.Assignee = "me@here"; return b }(), false},
		{"not a latch", true, false, rec(17 * time.Minute), func() bd.Bead { b := latch; b.Kind = contract.KindSignal; return b }(), false},
		{"sync hold", true, true, rec(17 * time.Minute), latch, false},
		{"no remote", false, false, rec(17 * time.Minute), latch, false},
	} {
		restore := bd.PinSyncRemote(c.remote)
		peerRecords = func() (map[string]peerliveness.Record, error) { return c.recs, nil }
		syncHeld = func() bool { return c.held }
		var got []string
		releaseLatch = func(_ string, b bd.Bead, holder string, by graphsync.ReleaseBy, wait bool) (graphsync.ReleaseOutcome, graphsync.ReleaseInfo, error) {
			if by != graphsync.ByLoop || wait || holder != "al@desk" {
				t.Errorf("%s: wait %v holder %q", c.name, wait, holder)
			}
			got = append(got, b.ID)
			return graphsync.ReleaseWon, graphsync.ReleaseInfo{Device: "desk", DeadFor: 16 * time.Minute}, nil
		}
		evs := eventlogtest.Capture(t)
		releaseStranded([]bd.Bead{c.b})
		restore()
		if (len(got) == 1) != c.release {
			t.Errorf("%s: released %v, want %v", c.name, got, c.release)
		}
		names := eventlogtest.Names(*evs)
		if c.release && (len(names) != 1 || names[0] != "loop.released" || (*evs)[0].Attrs["line"] != "released Latch l from desk (no session 16m)") {
			t.Errorf("%s: events %v %v", c.name, names, *evs)
		}
		if !c.release && len(names) != 0 {
			t.Errorf("%s: events %v", c.name, names)
		}
	}
}

// stubBounding stubs the idle Bounding step's seams; the returned counter counts Bound calls.
func stubBounding(t *testing.T, sessions map[string]session.Info, sessErr error, due bool, dueErr error, out history.Outcome, boundErr error) *atomic.Int32 {
	t.Helper()
	oS, oD, oB, oR, oC := sessionTable, historyDue, historyBound, boundRepoRoot, boundCommonDir
	t.Cleanup(func() { sessionTable, historyDue, historyBound, boundRepoRoot, boundCommonDir = oS, oD, oB, oR, oC })
	boundRepoRoot = func() (string, error) { return t.TempDir(), nil } // no repo under the cwd in the nix sandbox
	boundCommonDir = func() (string, error) { return t.TempDir(), nil }
	var calls atomic.Int32
	sessionTable = func() (map[string]session.Info, error) { return sessions, sessErr }
	historyDue = func(_, _, _ string) (bool, error) { return due, dueErr }
	historyBound = func(_, _, _, trigger string, _ func() bool) (history.Outcome, error) {
		if trigger != eventlog.BackupLoop {
			t.Errorf("trigger = %q", trigger)
		}
		calls.Add(1)
		return out, boundErr
	}
	return &calls
}

func TestBoundIfDueRunsOnlyWhenIdleAndDue(t *testing.T) {
	alive := map[string]session.Info{"b": {State: session.Alive}}
	cases := []struct {
		name     string
		sessions map[string]session.Info
		sessErr  error
		due      bool
		dueErr   error
		want     int32
	}{
		{"idle and due", nil, nil, true, nil, 1},
		{"a session is live", alive, nil, true, nil, 0},
		{"no copy past 2x", nil, nil, false, nil, 0},
		{"session table unreadable", nil, errors.New("tmux"), true, nil, 0},
		{"due unreadable", nil, nil, true, errors.New("no server"), 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			calls := stubBounding(t, c.sessions, c.sessErr, c.due, c.dueErr, history.Bounded, nil)
			boundIfDue()
			if calls.Load() != c.want {
				t.Errorf("Bound calls = %d, want %d", calls.Load(), c.want)
			}
		})
	}
}

// A held lock, a refusal (no remote, not a server) and a failure are quiet: the loop writes no
// tick failure and keeps backing up.
func TestBoundIfDueQuietOnHeldRefusedAndFailed(t *testing.T) {
	evs := captureEvents(t)
	for name, c := range map[string]struct {
		out history.Outcome
		err error
	}{
		"held":    {history.Held, nil},
		"refused": {history.Refused, &history.Refusal{Reason: "no backup remote"}},
		"failed":  {history.Failed, errors.New("history: recut: boom")},
	} {
		t.Run(name, func(t *testing.T) {
			calls := stubBounding(t, nil, nil, true, nil, c.out, c.err)
			boundIfDue()
			if calls.Load() != 1 {
				t.Errorf("Bound calls = %d, want 1", calls.Load())
			}
		})
	}
	for _, e := range *evs {
		if e.Name == "loop.tick_failed" {
			t.Errorf("a Bounding outcome became %+v", e)
		}
	}
}

// The backup job bounds after its push, on the same tick.
func TestBackupJobBoundsAfterPush(t *testing.T) {
	calls := stubBounding(t, nil, nil, true, nil, history.Bounded, nil)
	oSync, oEvery := backupSync, BackupInterval
	t.Cleanup(func() { backupSync, BackupInterval = oSync, oEvery })
	BackupInterval = time.Hour
	var pushed atomic.Int32
	backupSync = func(_, _ string) (backup.Outcome, error) {
		pushed.Add(1)
		if calls.Load() != 0 {
			t.Error("Bounded before the push")
		}
		return backup.Pushed, nil
	}
	quit, done := make(chan struct{}), make(chan struct{})
	go runBackups(quit, done)
	waitFor(t, "a Bounding after the push", func() bool { return calls.Load() >= 1 })
	close(quit)
	<-done
	if pushed.Load() < 1 {
		t.Error("no push")
	}
}

// The idle guard the loop hands Bounding re-reads the session table, so a session dispatched
// after the start check (during the re-cuts) stops the live swap.
func TestBoundIfDueGuardsTheSwapWithAFreshSessionRead(t *testing.T) {
	stubBounding(t, nil, nil, true, nil, history.Bounded, nil)
	var guard func() bool
	historyBound = func(_, _, _, _ string, idle func() bool) (history.Outcome, error) {
		guard = idle
		return history.Bounded, nil
	}
	table := map[string]session.Info{}
	sessionTable = func() (map[string]session.Info, error) { return table, nil }
	boundIfDue()
	if guard == nil {
		t.Fatal("Bound got no idle guard")
	}
	if !guard() {
		t.Error("guard busy with no session live")
	}
	table = map[string]session.Info{"b": {State: session.Alive}}
	if guard() {
		t.Error("guard idle with a session live")
	}
	sessionTable = func() (map[string]session.Info, error) { return nil, errors.New("tmux") }
	if guard() {
		t.Error("guard idle with the session table unreadable")
	}
}

// A Critique on a Base-pinned Checkpoint is Replace-integrated, then paused with no
// teardown (branch and cut ref left) and closed by hand: it no longer holds the
// Checkpoint's drain, the re-review is due, and the reap deletes both refs
// (ADR 0394 §3, §5).
func TestReplaceIntegratedThenClosedCritiqueDrainsAndIsReaped(t *testing.T) {
	origC, origD := reapCheckedOut, reapDelete
	t.Cleanup(func() { reapCheckedOut, reapDelete = origC, origD })
	// git.IntegrateReplace runs its own git commit --amend, which a -c flag on
	// the test's helper cannot reach; a sandbox has no global identity.
	for _, kv := range [][2]string{{"GIT_AUTHOR_NAME", "t"}, {"GIT_AUTHOR_EMAIL", "t@t"}, {"GIT_COMMITTER_NAME", "t"}, {"GIT_COMMITTER_EMAIL", "t@t"}} {
		t.Setenv(kv[0], kv[1])
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "commit.gpgsign=false"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "-b", "main")
	run("commit", "-q", "--allow-empty", "-m", "root")
	run("branch", "checkpoint/cp")
	pin := run("rev-parse", "HEAD")
	run("checkout", "-q", "-b", "effort/crit", "checkpoint/cp")
	run("update-ref", git.CutRef("crit"), pin)
	run("commit", "-q", "--allow-empty", "-m", "fix")
	t.Chdir(dir)
	sha, _, err := git.IntegrateReplace("checkpoint/cp", pin, "Critique: crit")
	if err != nil || sha == "" {
		t.Fatalf("IntegrateReplace = (%q, %v)", sha, err)
	}
	run("checkout", "-q", "main") // paused with no teardown: branch and cut ref stay, no tree on it

	set, err := git.Repo("").EffortRefs()
	if err != nil || !set.Integrated["crit"] {
		t.Fatalf("EffortRefs = %+v, %v; want crit Integrated", set, err)
	}
	kids := []bd.Bead{
		{ID: "crit", Kind: contract.KindCritique, Status: "closed", CloseReason: "Closed"},
		{ID: "b", Kind: contract.KindBuild, Status: "closed", CloseReason: "Closed"},
	}
	set.Branches["b"], set.Integrated["b"] = true, true
	if !bd.MembersDrainedOver(kids, set) {
		t.Error("MembersDrainedOver = false, want the Checkpoint drained")
	}
	if !bd.ReviewDueOver(kids, set, nil, func(string) bool { return false }) {
		t.Error("ReviewDueOver = false, want the re-review due")
	}
	delete(set.Branches, "b")
	delete(set.Integrated, "b")

	bdtest.New(t, kids...)
	reapCheckedOut = func(git.Repo) (map[string]bool, error) { return map[string]bool{}, nil }
	reapDelete = func(r git.Repo, b string) error { return r.DeleteBranch(b) }
	reapIntegrated(set)
	if out := run("for-each-ref", "refs/heads/effort", "refs/mugicrew/cut"); out != "" {
		t.Errorf("refs left after the reap: %q", out)
	}
}
