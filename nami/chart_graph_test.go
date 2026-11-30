package nami

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/forge"
	"jayulabs.org/mugicrew/git"
)

// chartGraph seeds a bdtest graph holding chart (claimed, as the dispatch that runs
// reconcileChart holds it) and extra, and stubs only the non-bd seams reconcileChart
// reaches: git, forge and contexts. Every bd read and write goes through the fake, so
// a test asserts the graph the reconcile leaves. It returns the fake.
func chartGraph(t *testing.T, chart bd.Bead, extra ...bd.Bead) *bdtest.Fake {
	t.Helper()
	f := bdtest.New(t, append([]bd.Bead{bdtest.Claimed(chart)}, extra...)...)
	swap(t, &landedBase, func(string) (string, error) { return "landsha", nil })
	swap(t, &branchHead, func(string) (string, error) { return "chartsha", nil })
	swap(t, &postLandClashes, func(string, string) ([]git.PostLandClash, error) { return nil, nil })
	swap(t, &commitEmpty, func(string) (bool, error) { return false, nil })
	swap(t, &forgeProject, func(git.Repo) (forge.Project, error) { return forge.Project{}, nil })
	swap(t, &forgeFindOpenMR, func(forge.Project, string) (*forge.MR, error) { return nil, nil })
	swap(t, &fetchMainline, func(git.Repo) (string, error) { return "mainsha", nil })
	swap(t, &probeBase, func(git.Repo) (string, error) { return "mainsha", nil })
	swap(t, &isAncestor, func(string, string) bool { return true }) // nothing ahead unless a test says otherwise
	swap(t, &chartPatchID, func(git.Repo, string, string) (string, error) { return "pid", nil })
	swap(t, &sequenceRules, func(git.Repo) ([]git.Rule, error) { return []git.Rule{git.ADRRule}, nil })
	swap(t, &verifyRenumber, func(git.Repo, []git.Rule, string, string, string) (git.RenumberVerdict, error) {
		return git.RenumberVerdict{Point: git.PointCompare, File: "f"}, nil
	})
	swap(t, &approvedAtHead, func(body, _ string) bool { pin, _ := git.ParseCommit(body); return pin == "chartsha" })
	swap(t, &cutBranch, func(string, string) (bool, error) { return true, nil })
	swap(t, &landedTip, func(string) (string, bool) { return "", false })
	return f
}

// gateGraph is chartGraph for a drained, stamped, unlanded Chart with commits ahead of
// mainline: reconcile runs the land gate.
func gateGraph(t *testing.T, extra ...bd.Bead) (*bdtest.Fake, bd.Bead) {
	t.Helper()
	chart := defoggedChart("open")
	chart.Title = "a chart"
	f := chartGraph(t, chart, extra...)
	swap(t, &landedBase, func(string) (string, error) { return "", git.ErrNotLanded })
	swap(t, &isAncestor, func(string, string) bool { return false })
	return f, chart
}

// kids lists the children of parent of one kind, every status, oldest first.
func kids(t *testing.T, f *bdtest.Fake, parent string, kind contract.Kind) []bd.Bead {
	t.Helper()
	all, err := f.List(bd.Query{Parent: parent, All: true})
	if err != nil {
		t.Fatal(err)
	}
	var out []bd.Bead
	for _, b := range all {
		if b.Kind == kind {
			out = append(out, b)
		}
	}
	return out
}

// edgeTo reports whether from has an edge of typ to to.
func edgeTo(t *testing.T, f *bdtest.Fake, from, to, typ string) bool {
	t.Helper()
	rows, err := f.Edges(from, bd.Down, typ)
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(rows, func(r bd.EdgeRow) bool { return r.ID == to })
}

// faulty reports the fake's violation as a recorded error rather than a test failure,
// so a test can watch it refuse a write made without the claim.
func faulty(t *testing.T) *faultT { return &faultT{TB: t} }

// faultT is a testing.TB that records Errorf instead of failing the test.
type faultT struct {
	testing.TB
	errs []string
}

func (f *faultT) Errorf(format string, args ...any) { f.errs = append(f.errs, format) }

// authoringHarness mimics the speccing session: it writes the authored body onto the
// Spec the invocation is anchored to.
type authoringHarness struct {
	f    *bdtest.Fake
	invs []contract.Invocation
	err  error
	skip bool // a clean run that writes nothing
}

func (h *authoringHarness) Run(_ contract.Ctx, inv contract.Invocation) (contract.Result, error) {
	h.invs = append(h.invs, inv)
	if h.err != nil {
		return contract.Result{}, h.err
	}
	if !h.skip {
		h.f.Mutate(inv.BeadID, func(b *bd.Bead) { b.Description = "the authored spec body" })
	}
	return contract.Result{}, nil
}
func (h *authoringHarness) LaunchCommand(contract.Invocation) (contract.LaunchCommand, error) {
	return nil, nil
}
func (h *authoringHarness) ResumeCommand(string, bool) (contract.AgentCommand, error) {
	return contract.AgentCommand{}, nil
}

// The Spec a drained Chart spawns is caused by the Chart, joins its Initiative, copies
// its context and priority, and the Chart closes specced: once the body is authored.
func TestReconcileChartSpawnsSpecIntoTheGraph(t *testing.T) {
	chart := defoggedChart("open")
	chart.Priority, chart.Parent = 0, "ws-init"
	chart.Labels = append(chart.Labels, "context:apps-x")
	f := chartGraph(t, chart, bd.Bead{ID: "ws-init", Kind: contract.KindInitiative, Status: "open", Container: true})
	h := &authoringHarness{f: f}
	if err := reconcileChart(stubCtx{h}, chart); err != nil {
		t.Fatalf("reconcileChart: %v", err)
	}
	specs := kids(t, f, "ws-init", contract.KindSpec)
	if len(specs) != 1 {
		t.Fatalf("Initiative holds %d Specs, want one", len(specs))
	}
	spec := specs[0]
	if spec.Priority != 0 || !spec.HasLabel("context:apps-x") || !edgeTo(t, f, spec.ID, "ws-chart", "caused-by") {
		t.Errorf("Spec %+v caused-by chart=%v, want the Chart's P0, context and a caused-by edge", spec, edgeTo(t, f, spec.ID, "ws-chart", "caused-by"))
	}
	if len(h.invs) != 1 || h.invs[0].BeadID != spec.ID || !strings.Contains(h.invs[0].Prompt, "ws-chart") {
		t.Errorf("session invocations %+v, want one anchored to the Spec naming the Chart", h.invs)
	}
	if c := f.Bead("ws-chart"); c.Status != "closed" || c.CloseReason != bd.SpeccedReason+" "+spec.ID {
		t.Errorf("Chart %s %q, want closed specced after the body is authored", c.Status, c.CloseReason)
	}
}

// A Chart outside an Initiative spawns its Spec outside one.
func TestReconcileChartSpecOutsideAnInitiative(t *testing.T) {
	chart := defoggedChart("open")
	f := chartGraph(t, chart)
	if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err != nil {
		t.Fatal(err)
	}
	id, ok, err := bd.SuccessorOf("ws-chart", contract.KindSpec)
	if err != nil || !ok || f.Bead(id).Parent != "" {
		t.Errorf("Spec %q parent %q ok %v err %v, want a parentless Spec", id, f.Bead(id).Parent, ok, err)
	}
}

// A session failure, or a clean run that writes nothing, leaves the Chart open on the
// placeholder Spec.
func TestReconcileChartSessionFailureOrNoWriteLeavesChartOpen(t *testing.T) {
	for name, mk := range map[string]func(f *bdtest.Fake) *authoringHarness{
		"failure":  func(f *bdtest.Fake) *authoringHarness { return &authoringHarness{f: f, err: errors.New("crashed")} },
		"no-write": func(f *bdtest.Fake) *authoringHarness { return &authoringHarness{f: f, skip: true} },
	} {
		t.Run(name, func(t *testing.T) {
			chart := defoggedChart("open")
			f := chartGraph(t, chart)
			h := mk(f)
			if err := reconcileChart(stubCtx{h}, chart); err == nil {
				t.Fatal("want the effort to fail")
			}
			if len(h.invs) != 1 || f.Bead("ws-chart").Status == "closed" {
				t.Errorf("sessions %d, Chart %s, want one session and the Chart left open", len(h.invs), f.Bead("ws-chart").Status)
			}
		})
	}
}

// A re-run over an already-specced, already-closed Chart runs no session, spawns no
// second Spec and closes nothing.
func TestReconcileChartRerunSpawnsNoSecondSpec(t *testing.T) {
	chart := defoggedChart("open")
	f := chartGraph(t, chart)
	h := &authoringHarness{f: f}
	if err := reconcileChart(stubCtx{h}, chart); err != nil {
		t.Fatal(err)
	}
	if err := reconcileChart(stubCtx{h}, f.Bead("ws-chart")); err != nil {
		t.Fatalf("re-run: %v", err)
	}
	all, _ := f.List(bd.Query{All: true})
	specs := 0
	for _, b := range all {
		if b.Kind == contract.KindSpec {
			specs++
		}
	}
	if specs != 1 || len(h.invs) != 1 {
		t.Errorf("%d Specs, %d sessions, want one each", specs, len(h.invs))
	}
}

// ADR 0070: the dispatched Chart's claim serializes the Spec spawn; unclaimed, the
// fake refuses it.
func TestReconcileChartSpecSpawnRefusedWithoutTheChartsClaim(t *testing.T) {
	ft := faulty(t)
	chart := defoggedChart("open")
	f := bdtest.New(ft, chart) // the Chart is seeded open, not claimed
	_ = f
	swap(t, &landedBase, func(string) (string, error) { return "landsha", nil })
	if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err == nil || len(ft.errs) == 0 {
		t.Errorf("err = %v, violations = %v, want the Spec spawn refused", err, ft.errs)
	}
	if all, _ := f.List(bd.Query{All: true}); len(all) != 1 {
		t.Errorf("graph holds %d beads, want only the Chart", len(all))
	}
}

// The gate spawns an Approval at the head carrying both pins, under the Chart.
func TestGateSpawnsApprovalWithBothPins(t *testing.T) {
	f, chart := gateGraph(t)
	if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err != nil {
		t.Fatal(err)
	}
	appr := kids(t, f, "ws-chart", contract.KindApproval)
	want := "Approval of the defogged Chart at the pinned commit.\nCommit: chartsha\nPatch-id: pid"
	if len(appr) != 1 || appr[0].Title != "a chart" || appr[0].Description != want {
		t.Fatalf("Approvals = %+v, want one with %q", appr, want)
	}
	if rows, _ := f.Edges(appr[0].ID, bd.Down, "caused-by"); len(rows) != 0 {
		t.Errorf("a Chart's Approval has no cause, got %v", rows)
	}
	if len(kids(t, f, "ws-chart", contract.KindLanding)) != 0 {
		t.Error("commits ahead of mainline must not spawn a Landing")
	}
}

// Nothing ahead of mainline: a plain Landing pinned at the head, no Approval. The same
// empty net diff spawns the Landing too.
func TestGateNothingAheadAndEmptyNetDiffSpawnPlainLandings(t *testing.T) {
	for name, setup := range map[string]func(){
		"ancestor":    func() { isAncestor = func(string, string) bool { return true } },
		"empty-patch": func() { chartPatchID = func(git.Repo, string, string) (string, error) { return "", nil } },
	} {
		t.Run(name, func(t *testing.T) {
			f, chart := gateGraph(t)
			setup()
			if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err != nil {
				t.Fatal(err)
			}
			l := kids(t, f, "ws-chart", contract.KindLanding)
			if len(l) != 1 || l[0].Description != git.CommitPin("chartsha") || len(kids(t, f, "ws-chart", contract.KindApproval)) != 0 {
				t.Fatalf("Landings = %+v, want one plain Landing and no Approval", l)
			}
			if rows, _ := f.Edges(l[0].ID, bd.Down, "caused-by"); len(rows) != 0 {
				t.Errorf("a plain Landing has no cause, got %v", rows)
			}
		})
	}
}

func approval(id, status, pin string) bd.Bead {
	b := bd.Bead{ID: id, Kind: contract.KindApproval, Labels: []string{"kind:approval"}, Status: status, Parent: "ws-chart", Title: "a chart", Description: git.CommitPin(pin)}
	if status == "closed" {
		b.CloseReason = bd.ApprovedReason
	}
	return b
}

// An approved Approval pinned at the head spawns a Landing caused by it.
func TestGateApprovedAtHeadSpawnsCausedLanding(t *testing.T) {
	f, chart := gateGraph(t, approval("ws-chart.9", "closed", "chartsha"))
	if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err != nil {
		t.Fatal(err)
	}
	l := kids(t, f, "ws-chart", contract.KindLanding)
	if len(l) != 1 || l[0].Description != git.CommitPin("chartsha") || !edgeTo(t, f, l[0].ID, "ws-chart.9", "caused-by") {
		t.Fatalf("Landings = %+v, want one caused by the approved Approval", l)
	}
}

// An approved Approval behind the head is not a land: a fresh Approval is spawned.
func TestGateApprovedBehindHeadSpawnsFreshApproval(t *testing.T) {
	f, chart := gateGraph(t, approval("ws-chart.9", "closed", "old"))
	if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err != nil {
		t.Fatal(err)
	}
	if len(kids(t, f, "ws-chart", contract.KindLanding)) != 0 || len(kids(t, f, "ws-chart", contract.KindApproval)) != 2 {
		t.Errorf("want the old Approval plus one fresh one and no Landing")
	}
}

// An open Approval off the head is obsoleted; the at-head one is reused, not respawned.
func TestGateObsoletesOffHeadApprovalAndKeepsTheAtHeadOne(t *testing.T) {
	// Open Approvals count as open children, so reconcileChart returns before the gate; the
	// gate's defensive branch for one is driven directly.
	f, chart := gateGraph(t, approval("ws-chart.8", "open", "old"), approval("ws-chart.9", "open", "chartsha"))
	if err := gateChart(chart); err != nil {
		t.Fatal(err)
	}
	if s := f.Bead("ws-chart.8"); s.Status != "closed" || s.CloseReason != bd.ApprovalObsoletedReason {
		t.Errorf("off-head Approval %s %q, want closed %q", s.Status, s.CloseReason, bd.ApprovalObsoletedReason)
	}
	if s := f.Bead("ws-chart.9"); s.Status != "open" || len(kids(t, f, "ws-chart", contract.KindApproval)) != 2 {
		t.Errorf("at-head Approval %s, %d Approvals, want it kept open and none respawned", s.Status, len(kids(t, f, "ws-chart", contract.KindApproval)))
	}
}

// An open Landing lands the Chart; an open blocker freezes it: the gate spawns nothing.
func TestGateOpenLandingOrBlockerSpawnsNothing(t *testing.T) {
	for name, extra := range map[string][]bd.Bead{
		"landing": {{ID: "ws-chart.9", Kind: contract.KindLanding, Labels: []string{"kind:landing"}, Status: "open", Parent: "ws-chart"}},
		"blocker": {{ID: "ws-err", Kind: contract.KindErrand, Status: "open"}},
	} {
		t.Run(name, func(t *testing.T) {
			f, chart := gateGraph(t, extra...)
			if name == "blocker" {
				if err := f.AddEdge("ws-chart", "ws-err", "blocks"); err != nil {
					t.Fatal(err)
				}
			}
			if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err != nil {
				t.Fatal(err)
			}
			if all, _ := f.List(bd.Query{All: true}); len(all) != 2 {
				t.Errorf("graph holds %d beads, want the two seeded", len(all))
			}
		})
	}
}

// gitlab: the fetch precedes the nothing-ahead read, against the fetched mainline.
func TestGateFetchesBeforeNothingAheadReadUnderGitlab(t *testing.T) {
	f, chart := gateGraph(t)
	var order []string
	swap(t, &git.LandStrategyName, func() (string, error) { return git.LandStrategyGitlab, nil })
	swap(t, &fetchMainline, func(git.Repo) (string, error) { order = append(order, "fetch"); return "forgesha", nil })
	swap(t, &isAncestor, func(_, b string) bool { order = append(order, "ancestor:"+b); return false })
	if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err != nil {
		t.Fatal(err)
	}
	if len(order) < 2 || order[0] != "fetch" || order[1] != "ancestor:forgesha" || len(kids(t, f, "ws-chart", contract.KindApproval)) != 1 {
		t.Errorf("order %v, want fetch then the ancestor read against the fetched mainline, and an Approval", order)
	}
}

// The patch id is computed in the child repo against the fetched mainline.
func TestGatePatchIDComputedInChildRepo(t *testing.T) {
	_, chart := gateGraph(t)
	var gotRepo git.Repo
	var gotMain string
	swap(t, &repoDirOf, func(bd.Bead) (git.Repo, string) { return git.Repo("/child"), "apps/a" })
	swap(t, &chartPatchID, func(r git.Repo, m, _ string) (string, error) { gotRepo, gotMain = r, m; return "pid", nil })
	if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err != nil {
		t.Fatal(err)
	}
	if gotMain != "mainsha" || gotRepo != "/child" {
		t.Errorf("patch-id repo %q mainline %q, want /child and mainsha", gotRepo, gotMain)
	}
}

// carriedGraph is gateGraph with one approved Approval pinned at "oldpin" behind the
// head, the verifier answering v.
func carriedGraph(t *testing.T, v git.RenumberVerdict, verr error) (*bdtest.Fake, bd.Bead) {
	t.Helper()
	f, chart := gateGraph(t, approval("ws-old", "closed", "oldpin"))
	swap(t, &verifyRenumber, func(_ git.Repo, _ []git.Rule, pin, head, main string) (git.RenumberVerdict, error) {
		if pin != "oldpin" || head != "chartsha" || main != "mainsha" {
			t.Errorf("verifier saw pin %q head %q mainline %q", pin, head, main)
		}
		return v, verr
	})
	return f, chart
}

// A renumber-only verdict spawns an Approval caused by the old one, born approved.
func TestGateRenumberOnlyCarriesApproval(t *testing.T) {
	renames := []git.Renamed{{Path: "docs/adr/0395-x.md", Old: "0394", New: "0395"}}
	f, chart := carriedGraph(t, git.RenumberVerdict{Accept: true, Renames: renames}, nil)
	if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err != nil {
		t.Fatal(err)
	}
	want := bd.CarriedApprovalBody("a chart", "chartsha", "pid", "oldpin", []bd.Rename{{Path: "docs/adr/0395-x.md", Old: "0394", New: "0395"}})
	var carried []bd.Bead
	for _, a := range kids(t, f, "ws-chart", contract.KindApproval) {
		if a.ID != "ws-old" {
			carried = append(carried, a)
		}
	}
	if len(carried) != 1 || carried[0].Description != want || carried[0].Status != "closed" || carried[0].CloseReason != bd.ApprovedReason || !edgeTo(t, f, carried[0].ID, "ws-old", "caused-by") {
		t.Fatalf("carried = %+v, want one Approval caused by ws-old, closed approved, with %q", carried, want)
	}
}

// A reject verdict spawns a plain Approval whose body carries the not-carried note.
func TestGateRenumberRejectSpawnsApprovalWithNote(t *testing.T) {
	f, chart := carriedGraph(t, git.RenumberVerdict{Point: git.PointSweep, File: "docs/adr/0395-x.md"}, nil)
	if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err != nil {
		t.Fatal(err)
	}
	want := chartApprovalBody("chartsha", "pid") + "\n\nnot carried: sweep (docs/adr/0395-x.md)"
	open := 0
	for _, a := range kids(t, f, "ws-chart", contract.KindApproval) {
		if a.Status == "open" {
			open++
			if a.Description != want || edgeTo(t, f, a.ID, "ws-old", "caused-by") {
				t.Errorf("Approval %+v, want body %q and no cause", a, want)
			}
		}
	}
	if open != 1 {
		t.Errorf("%d open Approvals, want one", open)
	}
}

// A git error from the verifier spawns nothing.
func TestGateRenumberGitErrorSpawnsNothing(t *testing.T) {
	f, chart := carriedGraph(t, git.RenumberVerdict{}, errors.New("boom"))
	if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err == nil {
		t.Fatal("want the git error returned")
	}
	if all, _ := f.List(bd.Query{All: true}); len(all) != 2 {
		t.Errorf("graph holds %d beads, want the two seeded", len(all))
	}
}

// With no approved Approval to carry the verifier is never asked.
func TestGateNoApprovedApprovalSpawnsPlainApprovalWithoutNote(t *testing.T) {
	f, chart := gateGraph(t)
	swap(t, &verifyRenumber, func(git.Repo, []git.Rule, string, string, string) (git.RenumberVerdict, error) {
		t.Error("verifier ran with no approved Approval to carry")
		return git.RenumberVerdict{}, nil
	})
	if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err != nil {
		t.Fatal(err)
	}
	if a := kids(t, f, "ws-chart", contract.KindApproval); len(a) != 1 || a[0].Description != chartApprovalBody("chartsha", "pid") {
		t.Fatalf("Approvals = %+v, want today's body", a)
	}
}

// A carried Approval left open at the head by a crash is closed approved, not respawned.
func TestGateOpenCarriedApprovalAtHeadIsClosedNotRespawned(t *testing.T) {
	// Open Approvals count as open children, so reconcileChart returns before the gate; the
	// gate's defensive branch for one is driven directly.
	half := approval("ws-half", "open", "chartsha")
	half.Description = bd.CarriedApprovalBody("a chart", "chartsha", "pid", "oldpin", nil)
	f, chart := gateGraph(t, half)
	if err := gateChart(chart); err != nil {
		t.Fatal(err)
	}
	if h := f.Bead("ws-half"); h.Status != "closed" || h.CloseReason != bd.ApprovedReason || len(kids(t, f, "ws-chart", contract.KindApproval)) != 1 {
		t.Errorf("half-written Approval %s %q, want closed approved with none respawned", h.Status, h.CloseReason)
	}
}

// The next tick lands the closed carried Approval through a caused Landing.
func TestGateCarriedApprovalLandsOnNextTick(t *testing.T) {
	carried := approval("ws-carried", "closed", "chartsha")
	carried.Description = bd.CarriedApprovalBody("a chart", "chartsha", "pid", "oldpin", nil)
	f, chart := gateGraph(t, carried)
	if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err != nil {
		t.Fatal(err)
	}
	l := kids(t, f, "ws-chart", contract.KindLanding)
	if len(l) != 1 || !edgeTo(t, f, l[0].ID, "ws-carried", "caused-by") {
		t.Fatalf("Landings = %+v, want one caused by the carried Approval", l)
	}
}

// A fault after the Approval spawn leaves the rerun to reuse it: no duplicate spawn.
func TestGateRerunAfterAnInjectedFaultDoesNotDuplicate(t *testing.T) {
	f, chart := gateGraph(t, approval("ws-old", "closed", "oldpin"))
	swap(t, &verifyRenumber, func(git.Repo, []git.Rule, string, string, string) (git.RenumberVerdict, error) {
		return git.RenumberVerdict{Accept: true}, nil
	})
	f.FailOn("Close", "ws-chart.1", errors.New("bd down")) // the carried Approval's approved close
	if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err == nil {
		t.Fatal("want the injected close fault")
	}
	f.Heal("Close", "ws-chart.1")
	for range 2 {
		if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err != nil {
			t.Fatalf("rerun: %v", err)
		}
	}
	if n := len(kids(t, f, "ws-chart", contract.KindApproval)); n != 2 {
		t.Errorf("%d Approvals, want the old one plus one carried", n)
	}
}

// ADR 0070: the Chart's claim serializes the Approval and Landing spawns; unclaimed,
// the fake refuses each.
func TestGateSpawnsRefusedWithoutTheChartsClaim(t *testing.T) {
	for name, ahead := range map[string]bool{"approval": false, "landing": true} {
		t.Run(name, func(t *testing.T) {
			ft := faulty(t)
			chart := defoggedChart("open")
			f := bdtest.New(ft, chart)
			swap(t, &landedBase, func(string) (string, error) { return "", git.ErrNotLanded })
			swap(t, &branchHead, func(string) (string, error) { return "chartsha", nil })
			swap(t, &probeBase, func(git.Repo) (string, error) { return "mainsha", nil })
			swap(t, &isAncestor, func(string, string) bool { return !ahead })
			swap(t, &chartPatchID, func(git.Repo, string, string) (string, error) { return "pid", nil })
			if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err == nil || len(ft.errs) == 0 {
				t.Errorf("err = %v, violations = %v, want the spawn refused", err, ft.errs)
			}
			if all, _ := f.List(bd.Query{All: true}); len(all) != 1 {
				t.Errorf("graph holds %d beads, want only the Chart", len(all))
			}
		})
	}
}

// renumberGraph is a landed gitlab Chart with an open Landing, over a clash check
// answering clashes/clashErr.
func renumberGraph(t *testing.T, clashes []git.PostLandClash, clashErr error) (*bdtest.Fake, bd.Bead) {
	t.Helper()
	chart := defoggedChart("open")
	f := chartGraph(t, chart, bd.Bead{ID: "ws-chart.9", Kind: contract.KindLanding, Labels: []string{"kind:landing"}, Status: "open", Parent: "ws-chart"})
	swap(t, &git.LandStrategyName, func() (string, error) { return git.LandStrategyGitlab, nil })
	swap(t, &postLandClashes, func(string, string) ([]git.PostLandClash, error) { return clashes, clashErr })
	return f, chart
}

var oneClash = []git.PostLandClash{{Added: "docs/adr/0009-x.md", Others: []string{"docs/adr/0009-y.md"}, Mainline: "tip"}}

// allOf lists every bead of kind in the graph.
func allOf(t *testing.T, f *bdtest.Fake, kind contract.Kind) []bd.Bead {
	t.Helper()
	all, err := f.List(bd.Query{All: true})
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(all, func(b bd.Bead) bool { return b.Kind != kind })
}

// The later side's landed Chart files one renumber Checkpoint with one Build before its
// Landing closes and its Spec spawns.
func TestReconcileChartLaterSideMintsRenumberFirst(t *testing.T) {
	f, chart := renumberGraph(t, oneClash, nil)
	if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err != nil {
		t.Fatalf("reconcileChart: %v", err)
	}
	cps := allOf(t, f, contract.KindCheckpoint)
	if len(cps) != 1 || cps[0].Title != "Renumber docs/adr/0009-x.md from ws-chart" || !edgeTo(t, f, cps[0].ID, "ws-chart", "caused-by") {
		t.Fatalf("Checkpoints = %+v, want one renumber Checkpoint caused by the Chart", cps)
	}
	builds := kids(t, f, cps[0].ID, contract.KindBuild)
	if len(builds) != 1 {
		t.Errorf("renumber Checkpoint holds %d Builds, want one", len(builds))
	}
	if l := f.Bead("ws-chart.9"); l.Status != "closed" || !strings.HasPrefix(l.CloseReason, "landed") {
		t.Errorf("Landing %s %q, want closed landed", l.Status, l.CloseReason)
	}
	if len(allOf(t, f, contract.KindSpec)) != 1 {
		t.Error("want the Spec spawned after the mint")
	}
}

// The earlier side (no clashes) and land_strategy=local file no renumber.
func TestReconcileChartEarlierSideAndLocalFileNoRenumber(t *testing.T) {
	for name, local := range map[string]bool{"earlier": false, "local": true} {
		t.Run(name, func(t *testing.T) {
			f, chart := renumberGraph(t, oneClash, nil)
			if !local {
				postLandClashes = func(string, string) ([]git.PostLandClash, error) { return nil, nil }
			} else {
				swap(t, &git.LandStrategyName, func() (string, error) { return git.LandStrategyLocal, nil })
			}
			if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err != nil {
				t.Fatal(err)
			}
			if n := len(allOf(t, f, contract.KindCheckpoint)) + len(allOf(t, f, contract.KindBuild)); n != 0 || len(allOf(t, f, contract.KindSpec)) != 1 {
				t.Errorf("%d renumber beads, want none and one Spec", n)
			}
		})
	}
}

// A Chart landed behind an empty trailer commit reads its clashes from the MR's merge.
func TestReconcileChartEmptyLandPassesResolvedMergeSha(t *testing.T) {
	f, chart := renumberGraph(t, nil, nil)
	var got string
	swap(t, &commitEmpty, func(string) (bool, error) { return true, nil })
	f.Mutate("ws-chart.9", func(b *bd.Bead) { b.Description = "MR: !7" })
	f.Seed(bd.Bead{ID: "ws-hold", Kind: contract.KindErrand, Labels: []string{"kind:errand"}, Status: "closed", Description: "Merged MR: !7\nMerge sha: mergesha"})
	f.Mutate("ws-chart", func(b *bd.Bead) { b.BlockedBy = append(b.BlockedBy, "ws-hold") })
	swap(t, &postLandClashes, func(_, merge string) ([]git.PostLandClash, error) { got = merge; return nil, nil })
	evs := eventlogtest.Capture(t)
	if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err != nil {
		t.Fatal(err)
	}
	if n := countEvents(*evs, "land.merge_sha_missing"); got != "mergesha" || n != 0 || len(allOf(t, f, contract.KindSpec)) != 1 {
		t.Errorf("merge %q, %d warnings, want the resolved sha, no warning, and the Spec", got, n)
	}
}

// An empty land with no recorded merge sha warns once, reads as today, and still closes.
func TestReconcileChartEmptyLandWithoutMergeShaWarnsOnce(t *testing.T) {
	f, chart := renumberGraph(t, nil, nil)
	got := "unset"
	swap(t, &commitEmpty, func(string) (bool, error) { return true, nil })
	swap(t, &postLandClashes, func(_, merge string) ([]git.PostLandClash, error) { got = merge; return nil, nil })
	evs := eventlogtest.Capture(t)
	if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err != nil {
		t.Fatal(err)
	}
	if n := countEvents(*evs, "land.merge_sha_missing"); got != "" || n != 1 || f.Bead("ws-chart.9").Status != "closed" || len(allOf(t, f, contract.KindSpec)) != 1 {
		t.Errorf("merge %q, %d warnings, want a plain read, one warning, close and Spec", got, n)
	}
}

// A check error leaves the Chart open (no close, no Spec); the re-runs, with the
// Checkpoint and Build filed once, add no second of either.
func TestReconcileChartCheckErrorLeavesChartOpenAndRerunDoesNotDuplicate(t *testing.T) {
	f, chart := renumberGraph(t, nil, errors.New("git down"))
	if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err == nil {
		t.Fatal("want the check error")
	}
	if f.Bead("ws-chart.9").Status != "open" || len(allOf(t, f, contract.KindSpec)) != 0 {
		t.Error("a check error must close and spawn nothing")
	}
	postLandClashes = func(string, string) ([]git.PostLandClash, error) { return oneClash, nil }
	f.FailOn("Close", "ws-chart.9", errors.New("bd down")) // a fault after the mint, before the Landing closes
	if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err == nil {
		t.Fatal("want the injected close fault")
	}
	f.Heal("Close", "ws-chart.9")
	for range 2 {
		if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err != nil {
			t.Fatalf("reconcileChart: %v", err)
		}
	}
	if cp, b := len(allOf(t, f, contract.KindCheckpoint)), len(allOf(t, f, contract.KindBuild)); cp != 1 || b != 1 {
		t.Errorf("%d renumber Checkpoints and %d Builds, want one each", cp, b)
	}
}

// ADR 0070: the Chart's claim serializes the renumber Checkpoint and Build; unclaimed,
// the fake refuses the Checkpoint.
func TestReconcileChartRenumberRefusedWithoutTheChartsClaim(t *testing.T) {
	ft := faulty(t)
	chart := defoggedChart("open")
	f := bdtest.New(ft, chart, bd.Bead{ID: "ws-chart.9", Kind: contract.KindLanding, Labels: []string{"kind:landing"}, Status: "open", Parent: "ws-chart"})
	swap(t, &landedBase, func(string) (string, error) { return "landsha", nil })
	swap(t, &git.LandStrategyName, func() (string, error) { return git.LandStrategyGitlab, nil })
	swap(t, &commitEmpty, func(string) (bool, error) { return false, nil })
	swap(t, &postLandClashes, func(string, string) ([]git.PostLandClash, error) { return oneClash, nil })
	swap(t, &forgeProject, func(git.Repo) (forge.Project, error) { return forge.Project{}, nil })
	swap(t, &forgeFindOpenMR, func(forge.Project, string) (*forge.MR, error) { return nil, nil })
	swap(t, &landedTip, func(string) (string, bool) { return "", false })
	if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err == nil || len(ft.errs) == 0 {
		t.Errorf("err = %v, violations = %v, want the Checkpoint refused", err, ft.errs)
	}
	if len(allOf(t, f, contract.KindCheckpoint)) != 0 {
		t.Error("an unserialized Checkpoint must not be born")
	}
}

// reconcileChart's drain read goes through nami's effort-ref seam, never a live git
// read: a failing seam surfaces, so the check passes with no repo in the cwd.
func TestReconcileChartDrainReadUsesTheEffortSeam(t *testing.T) {
	chart := defoggedChart("open")
	f := chartGraph(t, chart)
	called := false
	swap(t, &effortRefs, func() (*git.EffortSet, error) { called = true; return git.NewEffortSet(), nil })
	if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Error("drain read bypassed the effort-ref seam")
	}
}

// push: the helper-free fetch precedes the nothing-ahead read, against the fetched mainline.
func TestGateFetchesBeforeNothingAheadReadUnderPush(t *testing.T) {
	_, chart := gateGraph(t)
	var order []string
	swap(t, &git.LandStrategyName, func() (string, error) { return git.LandStrategyPush, nil })
	swap(t, &fetchMainline, func(git.Repo) (string, error) { t.Fatal("gitlab fetch under push"); return "", nil })
	swap(t, &fetchPush, func(git.Repo) (string, error) { order = append(order, "fetch"); return "pushsha", nil })
	swap(t, &isAncestor, func(_, b string) bool { order = append(order, "ancestor:"+b); return false })
	if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err != nil {
		t.Fatal(err)
	}
	if len(order) < 2 || order[0] != "fetch" || order[1] != "ancestor:pushsha" {
		t.Errorf("order %v, want fetch then the ancestor read against the fetched mainline", order)
	}
}
