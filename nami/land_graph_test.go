package nami

import (
	"errors"
	"fmt"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contexts/contextstest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/forge"
	"jayulabs.org/mugicrew/git"
)

const landingID = "ws-chart.9"

// landedGraph is a landed gitlab Chart (labels added) with an open Landing, under a
// closed-over Initiative so an offshoot has a place to go.
func landedGraph(t *testing.T, labels ...string) (*bdtest.Fake, bd.Bead) {
	t.Helper()
	f, chart := renumberGraph(t, nil, nil)
	chart.Labels = append(chart.Labels, labels...)
	f.Seed(bd.Bead{ID: "ws-init", Kind: contract.KindInitiative, Labels: []string{"kind:initiative"}, Status: "open", Container: true})
	f.Mutate("ws-chart", func(b *bd.Bead) { b.Parent = "ws-init"; b.Labels = chart.Labels })
	return f, chart
}

// A drained Chart whose child is closed but still holds effort/<child> waits: no land
// read, no session, no write (Spec D7, FR 27).
func TestReconcileChartWaitsOnAClosedChildWithAnEffortRef(t *testing.T) {
	held := git.NewEffortSet()
	held.Branches["ws-chart.2"] = true
	swap(t, &effortRefs, func() (*git.EffortSet, error) { return held, nil })
	chart := defoggedChart("open")
	f := chartGraph(t, chart, bd.Bead{ID: "ws-chart.1", Status: "closed", Parent: "ws-chart"}, bd.Bead{ID: "ws-chart.2", Status: "closed", Parent: "ws-chart"})
	swap(t, &landedBase, func(string) (string, error) {
		t.Fatal("a Chart with a held child must not look at the land")
		return "", nil
	})
	h := &recordingHarness{}
	if err := reconcileChart(stubCtx{h}, chart); err != nil {
		t.Fatalf("reconcileChart: %v", err)
	}
	if all, _ := f.List(bd.Query{All: true}); len(h.invs) != 0 || len(all) != 3 {
		t.Errorf("a held child ran %d sessions and the graph holds %d beads, want none and the three seeded", len(h.invs), len(all))
	}
}

// Spec D6: in a dispatched effort reconcileChart spawns the Spec as a Draft by the
// Chart and hands the Chart's close to the publish instead of closing it itself.
func TestReconcileChartHandsCloseToPublish(t *testing.T) {
	chart := defoggedChart("open")
	f := chartGraph(t, chart)
	ctx := &publishingCtx{stubCtx: stubCtx{&authoringHarness{f: f}}}
	if err := reconcileChart(ctx, chart); err != nil {
		t.Fatalf("reconcileChart: %v", err)
	}
	specs := allOf(t, f, contract.KindSpec)
	if len(specs) != 1 || specs[0].Status != "deferred" {
		t.Fatalf("Specs %+v, want one Draft", specs)
	}
	if f.Bead("ws-chart").Status == "closed" {
		t.Error("reconcileChart must not close the Chart itself in an effort")
	}
	if len(ctx.closes) != 1 {
		t.Errorf("the Chart's close must be handed to the publish once, got %d", len(ctx.closes))
	}
}

// The trailer on mainline with a Landing still open closes the Landing landed: <sha>
// first, then spawns the Spec, which the Chart's close carries (Spec FR 41).
func TestReconcileChartTrailerClosesLandingThenSpecs(t *testing.T) {
	chart := defoggedChart("open")
	f := chartGraph(t, chart,
		bd.Bead{ID: landingID, Kind: contract.KindLanding, Labels: []string{"kind:landing"}, Status: "open", Parent: "ws-chart"},
		bd.Bead{ID: "ws-old", Kind: contract.KindLanding, Labels: []string{"kind:landing"}, Status: "closed", Parent: "ws-chart"})
	if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err != nil {
		t.Fatal(err)
	}
	if l := f.Bead(landingID); l.Status != "closed" || l.CloseReason != "landed: landsha" {
		t.Errorf("Landing %s %q, want closed landed: landsha", l.Status, l.CloseReason)
	}
	if len(allOf(t, f, contract.KindSpec)) != 1 {
		t.Error("want the Spec spawned once the Landing closed")
	}
}

// A Chart carrying an Anchor: pin counts as landed with sha = the pin: its Landing
// closes landed: <pin>, the Spec spawns, and no stale-pin or renumber check runs.
func TestReconcileChartPinLandedClosesLandingThenSpecs(t *testing.T) {
	for _, strat := range []string{git.LandStrategyLocal, git.LandStrategyGitlab} {
		t.Run(strat, func(t *testing.T) {
			chart := defoggedChart("open")
			chart.Description += "\nAnchor: pinsha\n"
			f := chartGraph(t, chart, bd.Bead{ID: landingID, Kind: contract.KindLanding, Labels: []string{"kind:landing"}, Status: "open", Parent: "ws-chart"})
			swap(t, &git.LandStrategyName, func() (string, error) { return strat, nil })
			swap(t, &landedBase, func(string) (string, error) { t.Fatal("trailer read for a pin-landed Chart"); return "", nil })
			swap(t, &landedTip, func(string) (string, bool) { t.Fatal("stale-pin read for a pin-landed Chart"); return "", false })
			if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err != nil {
				t.Fatal(err)
			}
			if l := f.Bead(landingID); l.CloseReason != "landed: pinsha" || len(allOf(t, f, contract.KindSpec)) != 1 || len(allOf(t, f, contract.KindSignal)) != 0 {
				t.Errorf("Landing %q, %d Specs, want landed: pinsha and the Spec", l.CloseReason, len(allOf(t, f, contract.KindSpec)))
			}
		})
	}
}

// Spec D2, Chart→Spec: the Chart's Ordering edges carry to the Spec before the Chart's
// close; a closed Chart carries and closes nothing again.
func TestReconcileChartCarriesToSpecBeforeClose(t *testing.T) {
	chart := defoggedChart("open")
	f := chartGraph(t, chart, bd.Bead{ID: "ws-after", Kind: contract.KindErrand, Status: "open", BlockedBy: []string{"ws-chart"}})
	if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err != nil {
		t.Fatal(err)
	}
	specs := allOf(t, f, contract.KindSpec)
	if len(specs) != 1 || f.Bead("ws-chart").CloseReason != bd.SpeccedReason+" "+specs[0].ID {
		t.Fatalf("Specs %+v, Chart %q, want the Spec and the Chart closed specced", specs, f.Bead("ws-chart").CloseReason)
	}
	if !slices.Contains(f.Bead("ws-after").BlockedBy, specs[0].ID) {
		t.Errorf("ws-after blocked by %v, want the edge carried to the Spec", f.Bead("ws-after").BlockedBy)
	}
	before := len(f.Calls())
	if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, f.Bead("ws-chart")); err != nil {
		t.Fatal(err)
	}
	if got := f.Calls()[before:]; slices.ContainsFunc(got, func(c string) bool { return strings.HasPrefix(c, "Close") || strings.HasPrefix(c, "Create") }) {
		t.Errorf("a closed Chart wrote again: %v", got)
	}
}

// Under gitlab a stale-pin trailer found by the Chart's reconcile (no Jinbe filing ahead of
// it) files the Chart's one Remnant, a child of the Chart discovered-from the Landing, in
// place of the stale-pin Signal, before the Landing closes landed: (ADR 0434).
func TestReconcileChartStalePinFilesRemnantFromTheLanding(t *testing.T) {
	f, chart := landedGraph(t)
	swap(t, &landedTip, func(string) (string, bool) { return "oldtip", true })
	if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err != nil {
		t.Fatal(err)
	}
	if sigs := allOf(t, f, contract.KindSignal); len(sigs) != 0 {
		t.Errorf("Signals %+v, want no stale-pin Signal", sigs)
	}
	rems := allOf(t, f, contract.KindRemnant)
	if len(rems) != 1 {
		t.Fatalf("%d Remnants, want one", len(rems))
	}
	if rems[0].Parent != "ws-chart" || !edgeTo(t, f, rems[0].ID, landingID, "discovered-from") || !strings.Contains(rems[0].Description, "Landed-tip: oldtip") {
		t.Errorf("Remnant %+v, want a child of the Chart discovered-from the Landing with the landed Tip:", rems[0])
	}
	if f.Bead(landingID).Status != "closed" {
		t.Error("the Landing must close after the Remnant is filed")
	}
	if n := len(allOf(t, f, contract.KindSpec)); n != 0 || f.Bead("ws-chart").Status == "closed" {
		t.Errorf("%d Specs, Chart %q: a pass that filed an open Remnant must neither spec nor close the Chart", n, f.Bead("ws-chart").Status)
	}
	if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, f.Bead("ws-chart")); err != nil || len(allOf(t, f, contract.KindRemnant)) != 1 {
		t.Errorf("a rerun filed another Remnant (err %v)", err)
	}
}

// A stale-pin MR merged after its Landing closed obsolete: the Remnant is discovered-from
// the newest (closed) Landing.
func TestReconcileChartStalePinRemnantNamesClosedLanding(t *testing.T) {
	f, chart := landedGraph(t)
	f.Mutate(landingID, func(b *bd.Bead) { b.Status = "closed"; b.CloseReason = "obsolete: branch advanced without landing" })
	swap(t, &landedTip, func(string) (string, bool) { return "oldtip", true })
	if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err != nil {
		t.Fatal(err)
	}
	rems := allOf(t, f, contract.KindRemnant)
	if len(rems) != 1 || !edgeTo(t, f, rems[0].ID, landingID, "discovered-from") {
		t.Errorf("Remnants %+v, want one discovered-from the closed Landing", rems)
	}
}

// A Chart whose Remnant is closed (dropped or offshoot) earns neither a second Remnant nor
// a stale-pin Signal from the reconcile.
func TestReconcileChartClosedRemnantFilesNothingMore(t *testing.T) {
	f, chart := landedGraph(t)
	f.Seed(bd.Bead{ID: "ws-rem", Kind: contract.KindRemnant, Labels: []string{"kind:remnant"}, Status: "closed", CloseReason: "dropped", Parent: "ws-chart"})
	swap(t, &landedTip, func(string) (string, bool) { return "oldtip", true })
	if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err != nil {
		t.Fatal(err)
	}
	if rems, sigs := allOf(t, f, contract.KindRemnant), allOf(t, f, contract.KindSignal); len(rems) != 1 || len(sigs) != 0 {
		t.Errorf("Remnants %d Signals %d, want the closed Remnant only and no Signal", len(rems), len(sigs))
	}
	if n := len(allOf(t, f, contract.KindSpec)); n != 1 {
		t.Errorf("%d Specs, want the closed-Remnant Chart to spec", n)
	}
}

// A Chart landed on time with only an open Errand blocking it files no Remnant and no Signal.
func TestReconcileChartOnTimeLandWithBlockerFilesNothing(t *testing.T) {
	f, chart := landedGraph(t)
	f.Seed(bd.Bead{ID: "ws-er", Kind: contract.KindErrand, Labels: []string{"kind:errand"}, Status: "open"})
	f.Mutate("ws-chart", func(b *bd.Bead) { b.BlockedBy = []string{"ws-er"} })
	swap(t, &landedTip, func(string) (string, bool) { return "newhead", true })
	swap(t, &branchHead, func(string) (string, error) { return "newhead", nil })
	if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, f.Bead("ws-chart")); err != nil {
		t.Fatal(err)
	}
	_ = chart
	if rems, sigs := allOf(t, f, contract.KindRemnant), allOf(t, f, contract.KindSignal); len(rems)+len(sigs) != 0 {
		t.Errorf("Remnants %d Signals %d, want neither", len(rems), len(sigs))
	}
}

// The stale-pin Signal is filed under the land lock, so it is born with the Chart unclaimed.
func TestStalePinSignalLandsUnderTheLockWithTheChartUnclaimed(t *testing.T) {
	f, _ := landedGraph(t)
	f.Mutate("ws-chart", func(b *bd.Bead) { b.Status = "open"; b.Assignee = "" })
	f.Seed(bd.Bead{ID: landingID, Kind: contract.KindLanding, Labels: []string{"kind:landing"}, Status: "open", Parent: "ws-chart"})
	if _, created, err := bd.SpawnOffshootSignalLocked(landingID, "stale pin", "body"); err != nil || !created {
		t.Fatalf("created %v err %v, want the Signal filed", created, err)
	}
	if sigs := allOf(t, f, contract.KindSignal); len(sigs) != 1 || !edgeTo(t, f, sigs[0].ID, landingID, "discovered-from") {
		t.Errorf("Signals %+v, want one discovered-from the Landing", sigs)
	}
}

// A nested Chart's stale-pin check reads the landed tip in the child, never the
// Workspace's (Spec FR 11).
func TestReconcileChartStalePinReadsTheNestedChild(t *testing.T) {
	for _, nested := range []bool{true, false} {
		if nested {
			contextstest.Workspace(t)
		} else {
			t.Chdir(initRepo(t))
		}
		var labels []string
		if nested {
			labels = append(labels, contextstest.Label)
		}
		f, chart := landedGraph(t, labels...)
		wsReads := 0
		swap(t, &landedTip, func(string) (string, bool) { wsReads++; return "oldtip", true })
		if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err != nil {
			t.Fatalf("nested=%v: reconcileChart: %v", nested, err)
		}
		if (wsReads > 0) == nested {
			t.Errorf("nested=%v: Workspace tip reads = %d", nested, wsReads)
		}
		if rems := allOf(t, f, contract.KindRemnant); nested == (len(rems) != 0) {
			t.Errorf("nested=%v: Remnants %+v, want one for a Workspace Chart, none for a nested one (ADR 0434)", nested, rems)
		}
	}
}

// A nested Chart's land.landed carries context=/repo=/into= (Spec FR 30); a Workspace
// Chart's carries none.
func TestReconcileChartLandedEventNestedAttrs(t *testing.T) {
	for _, nested := range []bool{true, false} {
		f, chart := landedGraph(t, "context:a")
		swap(t, &repoDirOf, func(bd.Bead) (git.Repo, string) {
			if nested {
				return git.Repo("/nonexistent/apps/a"), "apps/a"
			}
			return "", ""
		})
		evs := eventlogtest.Capture(t)
		if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err != nil {
			t.Fatalf("reconcileChart: %v", err)
		}
		var got *eventlogtest.Event
		for i, e := range *evs {
			if e.Name == "land.landed" {
				got = &(*evs)[i]
			}
		}
		if got == nil {
			t.Fatalf("nested=%v: no land.landed event in %v", nested, eventlogtest.Names(*evs))
		}
		if nested && (got.Attrs["context"] != "a" || got.Attrs["repo"] != "apps/a" || got.Attrs["into"] != "main") {
			t.Errorf("nested attrs = %v, want context=a repo=apps/a into=main", got.Attrs)
		}
		if _, has := got.Attrs["repo"]; !nested && has {
			t.Errorf("Workspace land.landed carries nested attrs: %v", got.Attrs)
		}
	}
}

// A drained Chart whose trailer another graph landed files the hold Errand blocking the
// Chart in one insert, related to a closed hold with the same key (FR 41).
func TestReconcileChartForeignLandFilesHoldBlockingTheChart(t *testing.T) {
	chart := defoggedChart("open")
	chart.BlockedBy = []string{"ws-oldhold"}
	f := chartGraph(t, chart, bd.Bead{ID: "ws-oldhold", Kind: contract.KindErrand, Labels: []string{"kind:errand"}, Status: "closed", Description: "Foreign: f00d\nold"})
	foreign := &git.ForeignLanding{Trailer: "Chart: ws-chart", Ours: "a", Theirs: "b", Sha: "f00d"}
	swap(t, &landedBase, func(string) (string, error) { return "", foreign })
	var fe *git.ForeignLanding
	if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); !errors.As(err, &fe) {
		t.Fatalf("err = %v, want *ForeignLanding", err)
	}
	var hold bd.Bead
	for _, e := range allOf(t, f, contract.KindErrand) {
		if e.ID != "ws-oldhold" {
			hold = e
		}
	}
	if hold.ID == "" || !strings.Contains(hold.Description, "Foreign: f00d\n") {
		t.Fatalf("no hold Errand for the foreign sha filed: %+v", hold)
	}
	if !edgeTo(t, f, "ws-chart", hold.ID, "blocks") || !edgeTo(t, f, hold.ID, "ws-oldhold", "related") {
		t.Errorf("hold %s blocks the Chart=%v related to the closed hold=%v, want both", hold.ID,
			edgeTo(t, f, "ws-chart", hold.ID, "blocks"), edgeTo(t, f, hold.ID, "ws-oldhold", "related"))
	}
	// The filed hold is idempotent: the next tick returns nil and files no second.
	if err := reconcileChart(stubCtx{&recordingHarness{}}, f.Bead("ws-chart")); err != nil || len(allOf(t, f, contract.KindErrand)) != 2 {
		t.Errorf("rerun err = %v, %d Errands, want nil and the two", err, len(allOf(t, f, contract.KindErrand)))
	}
}

// The foreign-land hold Errand needs no claim on the Chart: it is filed under the land lock.
func TestReconcileChartForeignHoldFilesWithoutTheChartsClaim(t *testing.T) {
	ft := faulty(t)
	chart := defoggedChart("open")
	f := bdtest.New(ft, chart)
	foreign := &git.ForeignLanding{Trailer: "Chart: ws-chart", Ours: "a", Theirs: "b", Sha: "f00d"}
	swap(t, &landedBase, func(string) (string, error) { return "", foreign })
	if err := reconcileChart(stubCtx{&recordingHarness{}}, chart); err == nil || len(ft.errs) != 0 {
		t.Errorf("err = %v, violations = %v, want the refusal and no violation", err, ft.errs)
	}
	if n := len(allOf(t, f, contract.KindErrand)); n != 1 {
		t.Errorf("%d hold Errands, want 1", n)
	}
}

// The landed MR is closed before the Landing closes, on the strategy that has one; a
// failed MR close leaves the Landing open; local makes no Forge call (Spec FR 3-11).
func TestReconcileChartClosesLandedMR(t *testing.T) {
	for _, tc := range []struct {
		name, strategy string
		open           *forge.MR
		closeErr       error
		wantClosed     []int
		landingClosed  bool
		wantFind       bool
	}{
		{"open MR", git.LandStrategyGitlab, &forge.MR{IID: 7}, nil, []int{7}, true, true},
		{"none open", git.LandStrategyGitlab, nil, nil, nil, true, true},
		{"close fails", git.LandStrategyGitlab, &forge.MR{IID: 7}, errors.New("boom"), []int{7}, false, true},
		{"local", git.LandStrategyLocal, &forge.MR{IID: 7}, nil, nil, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, chart := landedGraph(t)
			swap(t, &git.LandStrategyName, func() (string, error) { return tc.strategy, nil })
			var order []string
			finds, mrClosed := 0, []int(nil)
			swap(t, &forgeFindOpenMR, func(forge.Project, string) (*forge.MR, error) { finds++; return tc.open, nil })
			swap(t, &forgeCloseMR, func(_ forge.Project, iid int) error {
				mrClosed = append(mrClosed, iid)
				order = append(order, fmt.Sprintf("mr %s", f.Bead(landingID).Status))
				return tc.closeErr
			})
			evs := eventlogtest.Capture(t)
			err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart)
			if (err != nil) != (tc.closeErr != nil) {
				t.Fatalf("err = %v", err)
			}
			if !reflect.DeepEqual(mrClosed, tc.wantClosed) {
				t.Errorf("closed MRs %v, want %v", mrClosed, tc.wantClosed)
			}
			if (finds > 0) != tc.wantFind {
				t.Errorf("find calls = %d", finds)
			}
			if got := f.Bead(landingID).Status == "closed"; got != tc.landingClosed {
				t.Errorf("Landing closed = %v, want %v", got, tc.landingClosed)
			}
			if len(order) > 0 && order[0] != "mr open" {
				t.Errorf("the MR closed with the Landing %q, want it closed first", order[0])
			}
			if got := slices.Contains(eventlogtest.Names(*evs), "land.mr_closed"); got != (tc.closeErr == nil && len(tc.wantClosed) > 0) {
				t.Errorf("land.mr_closed = %v", got)
			}
		})
	}
}

// A nested Chart's MR is found and closed on the child's project (Spec FR 8).
func TestReconcileChartClosesLandedMRNested(t *testing.T) {
	f, chart := landedGraph(t, "context:a")
	swap(t, &repoDirOf, func(bd.Bead) (git.Repo, string) { return git.Repo("/nonexistent/apps/a"), "apps/a" })
	var asked git.Repo
	swap(t, &forgeProject, func(r git.Repo) (forge.Project, error) { asked = r; return forge.Project{ID: "g%2Fchild"}, nil })
	var found, closedOn forge.Project
	swap(t, &forgeFindOpenMR, func(p forge.Project, _ string) (*forge.MR, error) { found = p; return &forge.MR{IID: 3}, nil })
	swap(t, &forgeCloseMR, func(p forge.Project, _ int) error { closedOn = p; return nil })
	evs := eventlogtest.Capture(t)
	if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err != nil {
		t.Fatal(err)
	}
	if asked != "/nonexistent/apps/a" || found.ID != "g%2Fchild" || closedOn.ID != "g%2Fchild" {
		t.Errorf("project asked %q found %v closed %v", asked, found, closedOn)
	}
	for _, e := range *evs {
		if e.Name == "land.mr_closed" && e.Attrs["repo"] == "apps/a" {
			return
		}
	}
	t.Errorf("no nested land.mr_closed in %v", eventlogtest.Names(*evs))
}

// A Forge 429 on the landed MR close is held once: nil error, nothing closes, one
// land.rate_limited and no land.landed, the marker on the Landing; the next tick that
// clears closes the MR, then the Landing, and drops the line.
func TestReconcileChartHoldsRateLimitedMRClose(t *testing.T) {
	f, chart := landedGraph(t)
	findErr := error(forge.ErrRateLimited)
	var order []string
	swap(t, &forgeFindOpenMR, func(forge.Project, string) (*forge.MR, error) {
		if findErr != nil {
			return nil, fmt.Errorf("read: %w", findErr)
		}
		return &forge.MR{IID: 7}, nil
	})
	swap(t, &forgeCloseMR, func(_ forge.Project, iid int) error { order = append(order, "mr"); return nil })
	evs := eventlogtest.Capture(t)
	for range 2 {
		if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err != nil {
			t.Fatalf("err = %v, want the 429 held", err)
		}
	}
	l := f.Bead(landingID)
	if len(order) != 0 || l.Status != "open" || !slices.Equal(eventlogtest.Names(*evs), []string{"land.rate_limited"}) || strings.Count(l.Description, "Rate limited: logged") != 1 {
		t.Fatalf("order %v Landing %s %q events %v, want one held 429 marked once", order, l.Status, l.Description, eventlogtest.Names(*evs))
	}
	findErr = nil
	if err := reconcileChart(stubCtx{&authoringHarness{f: f}}, chart); err != nil {
		t.Fatal(err)
	}
	if l := f.Bead(landingID); strings.Contains(l.Description, "Rate limited:") || l.Status != "closed" || !slices.Equal(order, []string{"mr"}) {
		t.Errorf("Landing %s %q order %v, want the line dropped, the MR closed, then the Landing", l.Status, l.Description, order)
	}
}

func TestHoldRateLimitedMarker(t *testing.T) {
	rl := fmt.Errorf("read: %w", forge.ErrRateLimited)
	other := errors.New("boom")
	for _, c := range []struct {
		name       string
		body       string
		err        error
		wantErr    error
		wantEvents int
		wantLine   bool
	}{
		{"a: no line, 429", "Go.\n", rl, nil, 1, true},
		{"b: line, 429", "Go.\nRate limited: logged\n", rl, nil, 0, true},
		{"c: line, success", "Go.\nRate limited: logged\n", nil, nil, 0, false},
		{"d: line, other error", "Go.\nRate limited: logged\n", other, other, 0, false},
		{"e: no line, success", "Go.\n", nil, nil, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := bdtest.New(t, bdtest.Claimed(bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Description: c.body}))
			evs := eventlogtest.Capture(t)
			if err := holdRateLimited(f.Bead("ws-chart"), c.err, nil); err != c.wantErr {
				t.Errorf("err = %v, want %v", err, c.wantErr)
			}
			if n := countEvents(*evs, "land.rate_limited"); n != c.wantEvents {
				t.Errorf("%d events, want %d", n, c.wantEvents)
			}
			body := f.Bead("ws-chart").Description
			if got := strings.Count(body, "Rate limited: logged") == 1; got != c.wantLine || !strings.Contains(body, "Go.") {
				t.Errorf("body = %q, want line present=%v exactly once and Go. kept", body, c.wantLine)
			}
		})
	}
}

// The marker lands on an unclaimed Landing when that is the event bead, under the land lock.
func TestHoldRateLimitedMarkerWritesTheUnclaimedLandingUnderTheLock(t *testing.T) {
	f := bdtest.New(t, bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Description: "Go.\n"},
		bd.Bead{ID: landingID, Kind: contract.KindLanding, Status: "open", Parent: "ws-chart", Description: "MR: !7\n"})
	eventlogtest.Capture(t)
	if err := holdRateLimited(f.Bead(landingID), forge.ErrRateLimited, nil); err != nil {
		t.Fatal(err)
	}
	if got := f.Bead(landingID).Description; got != "MR: !7\nRate limited: logged\n" || f.Bead("ws-chart").Description != "Go.\n" {
		t.Errorf("Landing body %q, Chart body %q, want only the Landing marked", got, f.Bead("ws-chart").Description)
	}
}

// The marker lands on an unclaimed Chart, under the land lock.
func TestHoldRateLimitedMarkerWritesTheUnclaimedChartUnderTheLock(t *testing.T) {
	f := bdtest.New(t, bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Description: "Go.\n"})
	eventlogtest.Capture(t)
	if err := holdRateLimited(f.Bead("ws-chart"), forge.ErrRateLimited, nil); err != nil {
		t.Fatal(err)
	}
	if got := f.Bead("ws-chart").Description; got != "Go.\nRate limited: logged\n" {
		t.Errorf("Chart body %q, want the marker written", got)
	}
}

func TestHoldRateLimitedMarkerWriteFailureWarns(t *testing.T) {
	for name, verb := range map[string]string{"write": "SetField", "re-read": "Show"} {
		t.Run(name, func(t *testing.T) {
			f := bdtest.New(t, bdtest.Claimed(bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Description: "Go.\n"}))
			b := f.Bead("ws-chart")
			f.FailOn(verb, "ws-chart", errors.New("bd down"))
			evs := eventlogtest.Capture(t)
			if err := holdRateLimited(b, forge.ErrRateLimited, nil); err != nil {
				t.Errorf("err = %v, want nil", err)
			}
			if countEvents(*evs, "land.dedup_write_failed") != 1 || countEvents(*evs, "land.rate_limited") != 1 {
				t.Errorf("events = %v", eventlogtest.Names(*evs))
			}
		})
	}
}

// The marker builds on the bead as it is now: a line an earlier arm wrote survives.
func TestHoldRateLimitedMarkerKeepsAnEarlierArmsLine(t *testing.T) {
	f := bdtest.New(t, bdtest.Claimed(bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Description: "Go.\nMR status: mergeable\n"}))
	eventlogtest.Capture(t)
	if err := holdRateLimited(bd.Bead{ID: "ws-chart", Description: "Go.\n"}, forge.ErrRateLimited, nil); err != nil {
		t.Fatal(err)
	}
	if want, got := "Go.\nMR status: mergeable\nRate limited: logged\n", f.Bead("ws-chart").Description; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
}

// initRepo is a fresh empty git repo.
func initRepo(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", d).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return d
}
