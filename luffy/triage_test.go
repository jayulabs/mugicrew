package luffy

import (
	"errors"
	"fmt"
	"io"
	"jayulabs.org/mugicrew/cfglayer"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contexts"
	"jayulabs.org/mugicrew/contexts/contextstest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/forge"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/promptguard"
)

// TestMain keeps stderr quiet (slog's default handler); use eventlogtest.Capture
// to assert events.
func TestMain(m *testing.M) {
	eventlogtest.Discard()
	initiativesSetting = func() cfglayer.Initiatives { return cfglayer.Initiatives{} }
	os.Exit(m.Run())
}

// The Chart reconcileSignal seeds carries the shared placeholder body the prompts
// reference, and is a Draft by the Signal (ADR 0059 §7).
func TestChartSuccessorSeedsPlaceholderBody(t *testing.T) {
	c := chartSuccessor(bd.Bead{ID: "s", Title: "a signal"})
	if c.Kind != contract.KindChart || !c.Container {
		t.Errorf("Chart successor must be a kind:chart container, got kind=%q container=%v", c.Kind, c.Container)
	}
	if c.Title != "a signal" {
		t.Errorf("Chart title = %q, want the Signal's title verbatim", c.Title)
	}
	if c.Description != contract.ChartPlaceholderBody {
		t.Errorf("Chart seed body = %q, want the shared placeholder constant %q", c.Description, contract.ChartPlaceholderBody)
	}
	// ADR 0059 §7, Spec mc-r832 D4: the Chart is a Draft by the Signal until
	// triage's hitl-run publishes it together with its Survey.
	if c.DraftedBy != "s" {
		t.Errorf("Chart successor DraftedBy = %q, want the Signal's id", c.DraftedBy)
	}
}

// fakeSignalGraph is the bdtest graph reconcileSignal and SeedSpec drive (ADR 0035
// §10), seeded with the triaged Signal claimed as the TUI launch leaves it (ADR 0423
// §3), plus the git seams they still stub: the trailers on mainline and the branches
// cut. So leg choice, the refusal to mix legs, and crash-rerun idempotence are
// checkable through f.Bead and Edges with no live bd or git. There is no close seam:
// reconcile never closes the Signal (ADR 0096), the publish does.
type fakeSignalGraph struct {
	f        *bdtest.Fake
	trailers map[string]bool // legacy "Spec: <id>" commits already on mainline
	seeded   map[string]bool // beads the test seeded, so spawned() is what the leg created
	cuts     []string        // branches cut, in order
	failAt   string          // "anchor": crash there once
}

// drop deletes the Signal's successor Draft of kind k, and the Chart's Survey with it
// (both carry the Signal's drafted-by), as a session drop's DeleteDrafts does.
func (g *fakeSignalGraph) drop(t testing.TB, k contract.Kind) {
	t.Helper()
	id, ok := g.succ(k)
	if !ok {
		t.Fatalf("drop: no %s successor", k)
	}
	ids := []string{id}
	kids, err := bd.ChildrenOfKind(id, contract.KindSurvey)
	if err != nil {
		t.Fatal(err)
	}
	ids = append(ids, bd.IDs(kids)...)
	if err := g.f.Delete(ids, bd.UnderClaim("ws-sig")); err != nil {
		t.Fatal(err)
	}
}

// seed adds beads the test, not the leg, owns.
func (g *fakeSignalGraph) seed(bs ...bd.Bead) {
	for _, b := range bs {
		g.seeded[b.ID] = true
	}
	g.f.Seed(bs...)
}

// setSucc seeds a caused-by successor of kind k of the Signal, as a leg that ran before.
func (g *fakeSignalGraph) setSucc(k contract.Kind, id string) {
	g.seed(bd.Bead{ID: id, Kind: k, Status: "open", Title: "seeded", CausedBy: "ws-sig", Labels: []string{"kind:" + string(k)}})
}

// succ is the Signal's caused-by successor of kind k, as the legs read it.
func (g *fakeSignalGraph) succ(k contract.Kind) (string, bool) {
	id, ok, err := bd.SuccessorOf("ws-sig", k)
	if err != nil {
		panic(err)
	}
	return id, ok
}

// spawned is the beads the legs created, by id.
func (g *fakeSignalGraph) spawned() []bd.Bead {
	all, err := bd.ListAll()
	if err != nil {
		panic(err)
	}
	return slices.DeleteFunc(all, func(b bd.Bead) bool { return g.seeded[b.ID] })
}

// spawnedOf is the one bead of kind k the legs created; zero when none.
func (g *fakeSignalGraph) spawnedOf(k contract.Kind) bd.Bead {
	for _, b := range g.spawned() {
		if b.Kind == k {
			return b
		}
	}
	return bd.Bead{}
}

// pin is the Anchor: sha pinned on the Spec's body, "" when none.
func (g *fakeSignalGraph) pin(specID string) string {
	sha, _ := git.ParseAnchor(g.f.Bead(specID).Description)
	return sha
}

// dependent seeds an open bead ordered after the Signal, for a carry to move.
func (g *fakeSignalGraph) dependent(id string) {
	g.seed(bd.Bead{ID: id, Kind: contract.KindSpec, Status: "open", Title: "after", BlockedBy: []string{"ws-sig"}})
}

// carried lists the beads that wait on succ, in id order.
func (g *fakeSignalGraph) carried(succ string) []string {
	rows, err := g.f.Edges(succ, bd.Up, "blocks")
	if err != nil {
		panic(err)
	}
	var ids []string
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return ids
}

func stubSignalSeams(t *testing.T) *fakeSignalGraph { return newSignalGraph(t, t, true) }

// newSignalGraph seeds the Signal on a bdtest graph (claimed, or not to watch the fake
// refuse a write) and stubs the git seams. ft is the TB the fake reports violations to.
func newSignalGraph(t *testing.T, ft testing.TB, claimed bool) *fakeSignalGraph {
	t.Helper()
	swap[io.Writer](t, &stdout, io.Discard) // SeedInitiative prints the Initiative's id
	sig := openSignal()
	if claimed {
		sig = bdtest.Claimed(sig)
	}
	g := &fakeSignalGraph{trailers: map[string]bool{}, seeded: map[string]bool{"ws-sig": true, "ws-init": true, "ws-closed-init": true}}
	g.f = bdtest.New(ft, sig,
		bd.Bead{ID: "ws-init", Kind: contract.KindInitiative, Status: "open", Title: "effort", Container: true},
		bd.Bead{ID: "ws-closed-init", Kind: contract.KindInitiative, Status: "closed", Title: "done effort", Container: true})
	swap(t, &landStrategy, func() (string, error) { return git.LandStrategyLocal, nil })
	swap(t, &repoLanded, func(_ git.Repo, tr string) (string, error) {
		if g.trailers[tr] {
			return "landedsha", nil
		}
		return "", git.ErrNotLanded
	})
	swap(t, &repoTip, func(git.Repo) (string, error) {
		if g.failAt == "anchor" {
			g.failAt = ""
			return "", errors.New("crash")
		}
		return "tipsha", nil
	})
	swap(t, &cutBranch, func(b, _ string) (bool, error) {
		if slices.Contains(g.cuts, b) {
			return false, nil
		}
		g.cuts = append(g.cuts, b)
		return true, nil
	})
	return g
}

// faultT is a testing.TB that records Errorf instead of failing the test, so a test
// can watch the fake refuse a write that runs under an unheld claim.
type faultT struct {
	testing.TB
	errs []string
}

func (f *faultT) Errorf(format string, args ...any) {
	f.errs = append(f.errs, fmt.Sprintf(format, args...))
}

// swap points a package seam at v for the rest of the test.
func swap[T any](t *testing.T, seam *T, v T) {
	old := *seam
	t.Cleanup(func() { *seam = old })
	*seam = v
}

func openSignal() bd.Bead {
	return bd.Bead{ID: "ws-sig", Kind: contract.KindSignal, Status: "open", Title: "sharp fix"}
}

// triageEvents is the triage.* events of a capture: a carry records its own besides.
func triageEvents(evs *[]eventlogtest.Event) []eventlogtest.Event {
	return slices.DeleteFunc(slices.Clone(*evs), func(e eventlogtest.Event) bool { return !strings.HasPrefix(e.Name, "triage.") })
}

// draftBySignal is whether b is a Draft by the Signal, so the session's publish and
// drop take it.
func draftBySignal(b bd.Bead) bool {
	return b.Status == "deferred" && slices.Contains(b.Labels, contract.DraftedBy("ws-sig"))
}

// ADR 0035 §10: --spec seeds one kind:spec leaf successor with the body verbatim
// and the defaulted title; reconcile then anchors once, carries,
// emits one triage.fastlane, and never takes the Chart leg. It leaves the Signal
// open: the session's clean-exit publish closes it (ADR 0096).
func TestFastLaneSeedsAnchorsAndLeavesSignalForPublish(t *testing.T) {
	evs := eventlogtest.Capture(t)
	g := stubSignalSeams(t)
	g.dependent("ws-after")
	sig := openSignal()
	if err := SeedSpec(sig, "", "the spec body", ""); err != nil {
		t.Fatalf("SeedSpec: %v", err)
	}
	if err := reconcileSignal(sig, ""); err != nil {
		t.Fatalf("reconcileSignal: %v", err)
	}
	s := g.spawnedOf(contract.KindSpec)
	if n := len(g.spawned()); n != 1 || s.Container || !strings.HasPrefix(s.Description, "the spec body") || s.Title != "sharp fix" || s.CausedBy != "ws-sig" || !draftBySignal(s) {
		t.Errorf("spawned %d, spec=%+v, want one leaf kind:spec Draft by the Signal, caused-by it, with the body and defaulted title", n, s)
	}
	if got := g.pin(s.ID); got != "tipsha" || len(g.trailers) != 0 {
		t.Errorf("pin = %q trailers=%v, want one Anchor: pin at the tip and no Spec: commit", got, g.trailers)
	}
	if want := []string{"ws-after"}; !slices.Equal(g.carried(s.ID), want) {
		t.Errorf("carried = %v, want %v", g.carried(s.ID), want)
	}
	if _, chart := g.succ(contract.KindChart); chart || len(g.cuts) != 0 {
		t.Errorf("fast lane must not take the Chart leg (chart=%v cuts=%v)", chart, g.cuts)
	}
	if got := g.f.Bead("ws-sig"); got.Status != "in_progress" {
		t.Errorf("Signal status = %q, want it left for the publish", got.Status)
	}
	if ev := triageEvents(evs); len(ev) != 1 || ev[0].Name != "triage.fastlane" || ev[0].Attrs["spec"] != s.ID || ev[0].Attrs["anchor"] != "tipsha" {
		t.Errorf("events = %+v, want one triage.fastlane naming the spec and anchor", *evs)
	}
}

// A re-run over a pre-change Spec (legacy "Spec: <id>" commit, no pin) logs the
// trailer sha and writes no pin.
func TestFastLaneLegacyRerunLogsTrailerSha(t *testing.T) {
	evs := eventlogtest.Capture(t)
	g := stubSignalSeams(t)
	g.setSucc(contract.KindSpec, "ws-spec")
	g.trailers["Spec: ws-spec"] = true
	if err := reconcileSignal(openSignal(), ""); err != nil {
		t.Fatalf("reconcileSignal: %v", err)
	}
	if ev := triageEvents(evs); g.pin("ws-spec") != "" || len(ev) != 1 || ev[0].Attrs["anchor"] != "landedsha" {
		t.Errorf("pin=%q events=%+v, want no pin and one triage.fastlane with anchor=landedsha", g.pin("ws-spec"), *evs)
	}
}

// Spec D6: every fast-lane failure — anchor read, anchor write, carry — logs one
// triage.failed at Error with spec and err.
func TestFastLaneFailureLogsTriageFailed(t *testing.T) {
	for _, crash := range []string{"read", "anchor", "carry"} {
		evs := eventlogtest.Capture(t)
		g := stubSignalSeams(t)
		g.setSucc(contract.KindSpec, "ws-spec")
		switch crash {
		case "read":
			repoLanded = func(git.Repo, string) (string, error) { return "", errors.New("git broke") }
		case "carry":
			g.dependent("ws-after")
			g.f.FailOn("AddEdge", "*", errors.New("bd down"))
		default:
			g.failAt = crash
		}
		if err := reconcileSignal(openSignal(), ""); err == nil {
			t.Fatalf("crash at %s: want an error", crash)
		}
		triage := triageEvents(evs)
		if len(triage) != 1 || triage[0].Name != "triage.failed" || triage[0].Level != slog.LevelError ||
			triage[0].Attrs["spec"] != "ws-spec" || triage[0].Attrs["err"] == nil {
			t.Errorf("crash at %s: events = %+v, want one triage.failed with spec and err", crash, *evs)
		}
	}
}

// An explicit --title wins over the default.
func TestSeedSpecExplicitTitle(t *testing.T) {
	g := stubSignalSeams(t)
	if err := SeedSpec(openSignal(), "custom", "body", ""); err != nil {
		t.Fatalf("SeedSpec: %v", err)
	}
	if got := g.spawnedOf(contract.KindSpec).Title; got != "custom" {
		t.Errorf("title = %q, want the explicit one", got)
	}
}

// A crash at any step converges on re-run — with or without --spec: no second
// Spec, no second anchor, no Chart; the carry re-runs idempotently and nothing
// closes the Signal (the publish does, ADR 0096).
func TestFastLaneRerunAfterCrashConverges(t *testing.T) {
	for _, crash := range []string{"anchor", "carry"} {
		for _, reseed := range []bool{true, false} {
			g := stubSignalSeams(t)
			g.dependent("ws-after")
			if crash == "carry" {
				g.f.FailOn("AddEdge", "*", errors.New("bd down"))
			} else {
				g.failAt = crash
			}
			sig := openSignal()
			if err := SeedSpec(sig, "", "body", ""); err != nil {
				t.Fatalf("SeedSpec: %v", err)
			}
			if err := reconcileSignal(sig, ""); err == nil {
				t.Fatalf("crash at %s: want an error", crash)
			}
			g.f.Heal("AddEdge", "*")
			if reseed {
				if err := SeedSpec(sig, "", "body", ""); err != nil {
					t.Fatalf("re-SeedSpec: %v", err)
				}
			}
			if err := reconcileSignal(sig, ""); err != nil {
				t.Fatalf("re-run after %s crash: %v", crash, err)
			}
			specID := g.spawnedOf(contract.KindSpec).ID
			pinned := g.f.Bead(specID).Description
			// A third run once the publish closed the Signal is a pure no-op.
			g.dependent("ws-late")
			sig.Status = "closed"
			if err := reconcileSignal(sig, ""); err != nil {
				t.Fatalf("re-run on closed Signal: %v", err)
			}
			if n := len(g.spawned()); n != 1 || g.pin(specID) != "tipsha" || g.f.Bead(specID).Description != pinned || len(g.cuts) != 0 {
				t.Errorf("crash=%s reseed=%v: spawned %d pin=%q cuts=%v, want one Spec pinned once and no cut", crash, reseed, n, g.pin(specID), g.cuts)
			}
			if want := []string{"ws-after"}; !slices.Equal(g.carried(specID), want) {
				t.Errorf("crash=%s reseed=%v: carried = %v, want %v (a closed Signal carries nothing)", crash, reseed, g.carried(specID), want)
			}
		}
	}
}

// Refusal to mix legs: --spec on a Signal that already has a Chart successor fails
// loudly and writes nothing.
func TestSeedSpecRefusesChartedSignal(t *testing.T) {
	g := stubSignalSeams(t)
	g.setSucc(contract.KindChart, "ws-chart")
	if err := SeedSpec(openSignal(), "", "body", ""); err == nil {
		t.Fatal("--spec on a charted Signal must error")
	}
	if n := len(g.spawned()); n != 0 {
		t.Errorf("refusal must change nothing: spawned %d", n)
	}
}

// --spec on a Jira Signal refuses before any write, so no Draft Spec is left to publish.
func TestSeedSpecRefusesJiraSignal(t *testing.T) {
	g := stubSignalSeams(t)
	err := SeedSpec(jiraSignal(), "", "body", "")
	if err == nil || !strings.Contains(err.Error(), "INITIATIVE") {
		t.Fatalf("err = %v, want a refusal naming INITIATIVE", err)
	}
	if n := len(g.spawned()); n != 0 {
		t.Errorf("refusal must change nothing: spawned %d", n)
	}
}

// The fast-lane Spec (ADR 0035 §10, Spec D2) is a leaf kind:spec carrying
// Luffy's body verbatim; the title defaults to exactly the Signal's title.
func TestSpecFastLaneSuccessorShape(t *testing.T) {
	sig := bd.Bead{ID: "s", Title: "a signal"}
	s := specFastLaneSuccessor(sig, "", "the body")
	if s.Kind != contract.KindSpec || s.Container {
		t.Errorf("fast-lane Spec must be a kind:spec leaf, got kind=%q container=%v", s.Kind, s.Container)
	}
	if s.Title != "a signal" || s.Description != "the body" {
		t.Errorf("got title=%q body=%q, want the defaulted title and the body verbatim", s.Title, s.Description)
	}
	if s.Serializer != bd.UnderClaim("s") {
		t.Errorf("Serializer = %v, want the Signal's claim", s.Serializer)
	}
	if s := specFastLaneSuccessor(sig, "custom", "b"); s.Title != "custom" {
		t.Errorf("explicit title overridden: %q", s.Title)
	}
}

// A closed Signal with no Spec (REJECT/DUPLICATE) never takes the fast lane; one
// already fast-laned and published (its Spec exists) re-runs as a no-op.
func TestSeedSpecClosedSignal(t *testing.T) {
	g := stubSignalSeams(t)
	sig := openSignal()
	sig.Status = "closed"
	if err := SeedSpec(sig, "", "body", ""); err == nil || len(g.spawned()) != 0 {
		t.Errorf("closed un-seeded Signal: err=%v spawned=%d, want an error and no spawn", err, len(g.spawned()))
	}
	g.setSucc(contract.KindSpec, "ws-spec")
	if err := SeedSpec(sig, "", "body", ""); err != nil || len(g.spawned()) != 0 {
		t.Errorf("closed fast-laned Signal: err=%v spawned=%d, want a no-op", err, len(g.spawned()))
	}
}

// --spec is valid only on a Signal, and needs a body.
func TestSeedSpecUsageErrors(t *testing.T) {
	g := stubSignalSeams(t)
	if err := SeedSpec(bd.Bead{ID: "mc-c", Kind: contract.KindChart}, "", "body", ""); err == nil {
		t.Error("--spec on a non-Signal must be a usage error")
	}
	if err := SeedSpec(openSignal(), "", "  \n", ""); err == nil {
		t.Error("--spec with an empty body must error")
	}
	if n := len(g.spawned()); n != 0 {
		t.Errorf("usage errors must spawn nothing, spawned %d", n)
	}
}

// A bare reconcile on a Signal with no successor takes the Chart leg: one Chart,
// its branch cut, the carry, no anchor — and the Signal left open for the publish.
func TestBareReconcileTakesChartLeg(t *testing.T) {
	g := stubSignalSeams(t)
	g.dependent("ws-after")
	if err := reconcileSignal(openSignal(), ""); err != nil {
		t.Fatalf("reconcileSignal: %v", err)
	}
	chart := g.spawnedOf(contract.KindChart)
	if chart.ID == "" || chart.CausedBy != "ws-sig" || !chart.Container || !draftBySignal(chart) ||
		!slices.Equal(g.cuts, []string{"chart/" + chart.ID}) || !slices.Equal(g.carried(chart.ID), []string{"ws-after"}) {
		t.Errorf("chart=%+v cuts=%v carried=%v, want the Chart leg", chart, g.cuts, g.carried(chart.ID))
	}
	if s := g.spawnedOf(contract.KindSpec); s.ID != "" {
		t.Error("the Chart leg must not spawn a Spec")
	}
}

// Spec mc-r832 D4, FR1/FR4: ACCEPT's reconcile seeds the Chart's Survey under it,
// titled with the Signal's title, the shared pointer body, a Draft by the Signal
// so triage's clean exit publishes it with the Chart (and a drop deletes both).
func TestAcceptSeedsSurveyUnderChart(t *testing.T) {
	g := stubSignalSeams(t)
	if err := reconcileSignal(openSignal(), ""); err != nil {
		t.Fatalf("reconcileSignal: %v", err)
	}
	chart := g.spawnedOf(contract.KindChart)
	kids, err := bd.ChildrenOfKind(chart.ID, contract.KindSurvey)
	if err != nil || len(kids) != 1 {
		t.Fatalf("surveys under the Chart = %+v, %v, want one", kids, err)
	}
	if s := kids[0]; s.Title != "sharp fix" || s.Description != contract.SurveyBody || s.Parent != chart.ID || !draftBySignal(s) {
		t.Errorf("survey = %+v, want the Signal's title, the shared body, a Draft by the Signal under the Chart", s)
	}
}

// Spec mc-r832 D4, FR5/FR6: a crash re-run, a manual re-run once the Survey has
// closed, and a re-run on the published (closed) Signal spawn no second Survey;
// a dropped triage takes the Survey with the Chart, so a re-triage seeds afresh.
func TestAcceptRerunSeedsNoSecondSurvey(t *testing.T) {
	g := stubSignalSeams(t)
	g.dependent("ws-after")
	g.f.FailOn("AddEdge", "*", errors.New("bd down")) // crash after the Chart and its Survey exist
	sig := openSignal()
	if err := reconcileSignal(sig, ""); err == nil {
		t.Fatal("carry crash: want an error")
	}
	g.f.Heal("AddEdge", "*")
	if err := reconcileSignal(sig, ""); err != nil {
		t.Fatalf("re-run after crash: %v", err)
	}
	chart := g.spawnedOf(contract.KindChart)
	kids, _ := bd.ChildrenOfKind(chart.ID, contract.KindSurvey)
	if len(kids) != 1 {
		t.Fatalf("Surveys under the Chart = %d, want 1", len(kids))
	}
	if err := g.f.Close([]string{kids[0].ID}, "charted", false); err != nil { // the Survey's charting session closed it
		t.Fatal(err)
	}
	sig.Status = "closed" // published
	if err := reconcileSignal(sig, ""); err != nil {
		t.Fatalf("re-run on closed Signal: %v", err)
	}
	if kids, _ = bd.ChildrenOfKind(chart.ID, contract.KindSurvey); len(kids) != 1 {
		t.Errorf("Surveys under the Chart = %d after re-runs, want 1", len(kids))
	}
	g.drop(t, contract.KindChart)
	if err := reconcileSignal(openSignal(), ""); err != nil {
		t.Fatalf("re-triage after drop: %v", err)
	}
	chart2 := g.spawnedOf(contract.KindChart)
	if old, _ := bd.ChildrenOfKind(chart.ID, contract.KindSurvey); len(old) != 0 || chart2.ID == chart.ID {
		t.Errorf("dropped Chart's Surveys = %v, new Chart %q, want none and a fresh Chart", old, chart2.ID)
	}
	if kids, _ = bd.ChildrenOfKind(chart2.ID, contract.KindSurvey); len(kids) != 1 {
		t.Errorf("Surveys under the new Chart = %d, want 1", len(kids))
	}
}

// FR18 / Spec D1: a Signal with both a Spec and a Chart successor is a loud
// error that mutates nothing — no anchor read or write, no spawn, cut, or carry.
func TestReconcileSignalBothSuccessorsErrorsWithoutMutation(t *testing.T) {
	g := stubSignalSeams(t)
	g.dependent("ws-after")
	g.setSucc(contract.KindSpec, "ws-spec")
	g.setSucc(contract.KindChart, "ws-chart")
	repoLanded = func(git.Repo, string) (string, error) {
		t.Error("landed base read with both successors")
		return "", git.ErrNotLanded
	}
	if err := reconcileSignal(openSignal(), ""); err == nil {
		t.Fatal("both successors present must error")
	}
	if len(g.spawned()) != 0 || g.pin("ws-spec") != "" || len(g.cuts) != 0 || len(g.carried("ws-spec"))+len(g.carried("ws-chart")) != 0 {
		t.Errorf("spawned=%d cuts=%v, want nothing written", len(g.spawned()), g.cuts)
	}
}

// A Chart successor present means the Chart leg: no "Spec:" anchor is written.
func TestReconcileSignalChartedWritesNoAnchor(t *testing.T) {
	g := stubSignalSeams(t)
	g.setSucc(contract.KindChart, "ws-chart")
	if err := reconcileSignal(openSignal(), ""); err != nil {
		t.Fatalf("reconcileSignal: %v", err)
	}
	if s := g.spawnedOf(contract.KindSpec); s.ID != "" || len(g.cuts) != 1 {
		t.Errorf("spec=%+v cuts=%v, want the Chart leg with no Spec or anchor", s, g.cuts)
	}
}

// A failed LandedBase read is not absence: the leg errors and writes no anchor,
// so a transient git failure can't stamp a second "Spec: <id>" commit.
func TestFastLaneFailedAnchorReadWritesNothing(t *testing.T) {
	g := stubSignalSeams(t)
	g.dependent("ws-after")
	g.setSucc(contract.KindSpec, "ws-spec")
	repoLanded = func(git.Repo, string) (string, error) { return "", errors.New("git log: boom") }
	if err := reconcileSignal(openSignal(), ""); err == nil {
		t.Fatal("a failed anchor read must error")
	}
	if g.pin("ws-spec") != "" || len(g.carried("ws-spec")) != 0 {
		t.Errorf("pin=%q carried=%v, want nothing written", g.pin("ws-spec"), g.carried("ws-spec"))
	}
}

// Spec D1 (ADR 0096), Signal→Chart and Signal→Spec: reconcile of an open
// Signal carries its Ordering edges to the successor and never closes it — the
// clean-exit publish does; a carry error fails the reconcile; a re-run on the open
// Signal re-carries without a second successor; a closed Signal carries nothing.
func TestReconcileSignalCarriesAndLeavesCloseToPublish(t *testing.T) {
	for _, leg := range []contract.Kind{contract.KindChart, contract.KindSpec} {
		g := stubSignalSeams(t)
		g.dependent("ws-after")
		if leg == contract.KindSpec {
			if err := SeedSpec(openSignal(), "", "body", ""); err != nil {
				t.Fatalf("SeedSpec: %v", err)
			}
		}
		if err := reconcileSignal(openSignal(), ""); err != nil {
			t.Fatalf("%s leg: reconcileSignal: %v", leg, err)
		}
		succ, _ := g.succ(leg)
		if want := []string{"ws-after"}; !slices.Equal(g.carried(succ), want) {
			t.Errorf("%s leg: carried = %v, want %v", leg, g.carried(succ), want)
		}

		g.dependent("ws-again") // a re-run re-carries what arrived since, without a second successor
		if err := reconcileSignal(openSignal(), ""); err != nil {
			t.Fatalf("%s leg: re-run: %v", leg, err)
		}
		if want := []string{"ws-after", "ws-again"}; !slices.Equal(g.carried(succ), want) || len(g.spawned()) != 1+btoi(leg == contract.KindChart) || len(g.cuts) > 1 {
			t.Errorf("%s leg: re-run carried=%v spawned=%d cuts=%v, want a re-carry and no second successor or branch",
				leg, g.carried(succ), len(g.spawned()), g.cuts)
		}

		g.dependent("ws-late")
		g.f.FailOn("AddEdge", "*", errors.New("bd down"))
		if err := reconcileSignal(openSignal(), ""); err == nil {
			t.Errorf("%s leg: a carry error must fail the reconcile", leg)
		}
		g.f.Heal("AddEdge", "*")

		sig := openSignal()
		sig.Status = "closed"
		if err := reconcileSignal(sig, ""); err != nil {
			t.Fatalf("%s leg: re-entrant reconcileSignal: %v", leg, err)
		}
		if slices.Contains(g.carried(succ), "ws-late") {
			t.Errorf("%s leg: a closed Signal must not carry again, got %v", leg, g.carried(succ))
		}
	}
}

// Spec FR 18–19: a re-run after a drop deleted the Draft, on the still-open
// Signal, spawns a successor with a new id — on the Chart leg with a new
// chart/<newID>, on the fast lane (re-seeded) with a fresh Anchor: pin.
func TestReconcileSignalRerunAfterDropSpawnsFreshSuccessor(t *testing.T) {
	t.Run("chart", func(t *testing.T) {
		g := stubSignalSeams(t)
		g.dependent("ws-after")
		if err := reconcileSignal(openSignal(), ""); err != nil {
			t.Fatalf("reconcileSignal: %v", err)
		}
		first, _ := g.succ(contract.KindChart)
		g.drop(t, contract.KindChart)
		if err := reconcileSignal(openSignal(), ""); err != nil {
			t.Fatalf("re-run after drop: %v", err)
		}
		second, ok := g.succ(contract.KindChart)
		if !ok || second == first || !slices.Equal(g.cuts, []string{"chart/" + first, "chart/" + second}) ||
			!slices.Equal(g.carried(second), []string{"ws-after"}) {
			t.Errorf("chart %q then %q cuts=%v carried=%v, want a new Chart, branch and carry", first, second, g.cuts, g.carried(second))
		}
	})
	t.Run("fast lane", func(t *testing.T) {
		evs := eventlogtest.Capture(t)
		g := stubSignalSeams(t)
		var ids, pins []string
		for range 2 {
			if err := SeedSpec(openSignal(), "", "body", ""); err != nil {
				t.Fatalf("SeedSpec: %v", err)
			}
			if err := reconcileSignal(openSignal(), ""); err != nil {
				t.Fatalf("reconcileSignal: %v", err)
			}
			id, _ := g.succ(contract.KindSpec)
			ids, pins = append(ids, id), append(pins, g.pin(id))
			g.drop(t, contract.KindSpec)
		}
		if ids[0] == ids[1] || pins[0] != "tipsha" || pins[1] != "tipsha" {
			t.Errorf("specs %v pins %v, want a new Spec and a fresh pin (the old one inert)", ids, pins)
		}
		if ev := triageEvents(evs); len(ev) != 2 || ev[1].Name != "triage.fastlane" || ev[1].Attrs["spec"] != ids[1] || ev[1].Attrs["anchor"] != "tipsha" {
			t.Errorf("events = %+v, want a triage.fastlane per run, the last naming the new Spec and anchor", *evs)
		}
	})
}

// ADR 0070: the triaged Signal's claim serializes the Chart's and the Survey's spawns
// and the fast-lane Anchor pin; with the Signal unclaimed the fake refuses each.
func TestSignalWritesRefusedWithoutTheSignalsClaim(t *testing.T) {
	violations := func(ft *faultT) bool {
		return len(ft.errs) > 0 && strings.Contains(ft.errs[0], "ADR 0070 violation")
	}
	t.Run("chart", func(t *testing.T) {
		ft := &faultT{TB: t}
		g := newSignalGraph(t, ft, false)
		if err := reconcileSignal(openSignal(), ""); err == nil || !violations(ft) || len(g.spawned()) != 0 {
			t.Errorf("err=%v errs=%v spawned=%d, want the Chart spawn refused", err, ft.errs, len(g.spawned()))
		}
	})
	t.Run("survey", func(t *testing.T) {
		ft := &faultT{TB: t}
		g := newSignalGraph(t, ft, false)
		g.seed(bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Status: "deferred", CausedBy: "ws-sig", Container: true})
		if err := reconcileSignal(openSignal(), ""); err == nil || !violations(ft) || len(g.spawned()) != 0 {
			t.Errorf("err=%v errs=%v spawned=%d, want the Survey spawn refused", err, ft.errs, len(g.spawned()))
		}
	})
	t.Run("anchor", func(t *testing.T) {
		ft := &faultT{TB: t}
		g := newSignalGraph(t, ft, false)
		g.setSucc(contract.KindSpec, "ws-spec")
		if err := reconcileSignal(openSignal(), ""); err == nil || !violations(ft) || g.pin("ws-spec") != "" {
			t.Errorf("err=%v errs=%v pin=%q, want the Anchor pin refused", err, ft.errs, g.pin("ws-spec"))
		}
	})
	t.Run("initiative", func(t *testing.T) {
		ft := &faultT{TB: t}
		g := newSignalGraph(t, ft, false)
		if err := SeedInitiative(openSignal(), "", "body", ""); err == nil || !violations(ft) || len(g.spawned()) != 0 {
			t.Errorf("err=%v errs=%v spawned=%d, want the Initiative spawn refused", err, ft.errs, len(g.spawned()))
		}
	})
	t.Run("spec", func(t *testing.T) {
		ft := &faultT{TB: t}
		g := newSignalGraph(t, ft, false)
		if err := SeedSpec(openSignal(), "", "body", ""); err == nil || !violations(ft) || len(g.spawned()) != 0 {
			t.Errorf("err=%v errs=%v spawned=%d, want the Spec spawn refused", err, ft.errs, len(g.spawned()))
		}
	})
}

// ADR 0129 (Spec D2, D4): Launch(signal) → one agent session anchored to the
// Signal whose prompt offers the four outcomes, the accept and fast-lane verbs,
// the priority call, and leaves the fog to Nami.
func TestLaunchSignalComposesTriageSession(t *testing.T) {
	h := &stubHarness{}
	lc, err := Luffy{}.Launch(stubCtx{h}, contract.Bead{ID: "ws-sig", Kind: contract.KindSignal})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	if _, ok := lc.(contract.AgentCommand); !ok || h.inv.BeadID != "ws-sig" {
		t.Fatalf("Launch = %T anchored to %q, want an agent session on the Signal", lc, h.inv.BeadID)
	}
	p := h.inv.Prompt
	for _, want := range []string{
		"You are Luffy",
		"### ACCEPT", "### FAST LANE", "### REJECT", "### DUPLICATE",
		"mugicrew reconcile ws-sig\n", `mugicrew reconcile ws-sig --spec <body-file> --title "<what is built>"`,
		"bd close ws-sig --reason", "mugicrew duplicate ws-sig <original-id>",
		`--title "<Destination name>"`, "--priority <P0-P4>", "bd update <specID> --priority <P0-P4>",
		"No kind prefix", "Do not seed defog beads", "Inbox",
		contract.DraftInstruction("ws-sig"),
	} {
		if !strings.Contains(p, want) {
			t.Errorf("triage prompt missing %q", want)
		}
	}
	// A duplicate closes through the door; raw bd supersede survives only in the park warning.
	if n := strings.Count(p, "bd supersede"); n > 1 {
		t.Errorf("triage prompt names bd supersede %d times, want only the park warning", n)
	}
	// The fast-laned Spec takes the standard template, so Zoro slices it like any Spec.
	_, fastLane, _ := strings.Cut(p, "### FAST LANE")
	fastLane, _, _ = strings.Cut(fastLane, "\n### ")
	if !slices.Contains(promptguard.CrewDocRefs(fastLane), "spec-template.md") {
		t.Errorf("FAST LANE must read the spec-template Crew doc:\n%s", fastLane)
	}
	// Luffy maps no fog: no defog-child create, no Not-yet-specified to write.
	_, accept, _ := strings.Cut(p, "### ACCEPT")
	accept, _, _ = strings.Cut(accept, "\n### ")
	if strings.Contains(accept, "bd create") || strings.Contains(p, "kind:<grilling|research|prototype>") {
		t.Errorf("triage prompt must not seed defog beads:\n%s", p)
	}
}

// Spec mc-r832 D4, FR4/FR7/FR8: ACCEPT's steps 1-4 say reconcile seeds the Survey
// beside the Chart (both Drafts, published together, never a second), find it,
// retitle it to the Destination leaving its body alone, and send the human to it.
func TestTriageAcceptSeedsAndTendsSurvey(t *testing.T) {
	_, accept, _ := strings.Cut(triagePrompt("ws-sig", "", "", "", nil, nil), "### ACCEPT")
	accept, _, _ = strings.Cut(accept, "\n### ")
	accept = strings.Join(strings.Fields(accept), " ")
	for _, want := range []string{
		"This spawns the Signal's one Chart (kind:chart, in succession to the Signal) as a Draft, seeds a Survey under it (kind:survey, the Chart's HITL charting leaf, also a Draft by the Signal), and cuts the chart/<id> branch; it does NOT close the Signal.",
		"It is idempotent — safe to re-run; it never makes a second Chart or Survey. Both stay Drafts until this session exits cleanly, when they are published together.",
		"bd list --parent <chartID> -l kind:survey --all --json",
		`Retitle the Survey to the same Destination name: bd update <surveyID> --title "<Destination name>"`, "Leave its body alone.",
		"Stop. Do not seed defog beads and do not sketch the fog: mapping it is Nami's. Tell the human the Chart's Survey now waits in the Inbox for Nami's charting session.",
	} {
		if !strings.Contains(accept, want) {
			t.Errorf("ACCEPT missing %q:\n%s", want, accept)
		}
	}
}

// Spec mc-0zvln FR1-FR5: fog-free external-world work is offered as an
// Errand-only Spec through FAST LANE, not rejected.
func TestTriagePromptOffersErrandOnlySpec(t *testing.T) {
	p := triagePrompt("ws-sig", "", "", "", nil, nil)
	section := func(from, to string) string {
		_, s, _ := strings.Cut(p, from)
		s, _, _ = strings.Cut(s, to)
		return strings.Join(strings.Fields(s), " ")
	}
	pre := section("## Triage", "## Before FAST LANE")
	if !strings.Contains(pre, "Errand-only Spec") {
		t.Errorf("preamble must mention the Errand-only Spec:\n%s", pre)
	}
	fast := section("### FAST LANE", "\n### ")
	for _, want := range []string{"## Errands", "no Builds", "None: no Builds; this Spec lays Errands only"} {
		if !strings.Contains(fast, want) {
			t.Errorf("FAST LANE missing %q:\n%s", want, fast)
		}
	}
	reject := section("### REJECT", "\n### ")
	if !strings.Contains(reject, "Errand-only Spec") {
		t.Errorf("REJECT must point to the Errand-only Spec:\n%s", reject)
	}
	if strings.Contains(p, "no code change") || !strings.Contains(p, "not wanted, by design") {
		t.Errorf("REJECT sub-reasons must read \"not wanted, by design\", never \"no code change\":\n%s", reject)
	}
}

// ADR 0096: no reconcile closes the Signal; mugicrew does at the clean-exit publish.
func TestTriagePromptSaysSignalClosesAtPublish(t *testing.T) {
	got := strings.Join(strings.Fields(triagePrompt("ws-sig", "", "", "", nil, nil)), " ")
	if strings.Count(got, "does NOT close the Signal") != 4 || !strings.Contains(got, "mugicrew closes it when this session exits cleanly") {
		t.Errorf("triage prompt must say, on every reconcile leg, that mugicrew closes the Signal at publish:\n%s", got)
	}
}

// Spec D6 (ADR 0088) over the triage prompt as rendered: no skill call, no ADR
// citation, every crew-doc reference resolves, and it renders cleanly.
func TestTriagePromptSkillFree(t *testing.T) {
	p := triagePrompt("mc-x", "", "", "", nil, nil)
	promptguard.Check(t, "triage", p)
	refs := promptguard.CrewDocRefs(p)
	for _, d := range []string{"grilling.md", "domain-modeling.md", "chart-body.md", "spec-template.md"} {
		if !slices.Contains(refs, d) {
			t.Errorf("triage prompt reads no crew doc %s (refs %q)", d, refs)
		}
	}
	if strings.Contains(p, "%!") {
		t.Errorf("triage prompt has a stray %%:\n%s", p)
	}
}

// Reconcile has only a Signal arm.
func TestReconcileNonSignalErrors(t *testing.T) {
	if err := (Luffy{}).Reconcile(nil, bd.Bead{ID: "c", Kind: contract.KindChart}); err == nil {
		t.Error("reconcile of a non-Signal kind must error")
	}
}

// Spec D2, FR11: the accept leg's Chart and the fast lane's Spec are born inside
// the Signal's Initiative, and outside one when the Signal has none.
func TestSignalSuccessorsJoinTheSignalsInitiative(t *testing.T) {
	for _, parent := range []string{"ws-init", "ws-closed-init", ""} {
		want := ""
		if parent == "ws-init" {
			want = parent
		}
		t.Run("accept/"+parent, func(t *testing.T) {
			g := stubSignalSeams(t)
			sig := openSignal()
			sig.Parent = parent
			if err := reconcileSignal(sig, ""); err != nil {
				t.Fatalf("reconcileSignal: %v", err)
			}
			chart := g.spawnedOf(contract.KindChart)
			if chart.Parent != want {
				t.Errorf("Chart Parent = %q, want %q", chart.Parent, want)
			}
			if kids, _ := bd.ChildrenOfKind(chart.ID, contract.KindSurvey); len(kids) != 1 {
				t.Errorf("Surveys under the Chart = %d, want 1", len(kids))
			}
		})
		t.Run("fastlane/"+parent, func(t *testing.T) {
			g := stubSignalSeams(t)
			sig := openSignal()
			sig.Parent = parent
			if err := SeedSpec(sig, "", "the spec body", ""); err != nil {
				t.Fatalf("SeedSpec: %v", err)
			}
			if got := g.spawnedOf(contract.KindSpec).Parent; got != want {
				t.Errorf("Spec Parent = %q, want %q", got, want)
			}
		})
	}
}

// Spec D3, FR6: reconcile --initiative spawns the Signal's one caused-by
// Initiative — a container Draft by the Signal, never parented — carries the
// Signal's Ordering edges to it and logs triage.initiative; a re-run spawns
// nothing more, and none of it takes the Chart or fast-lane leg.
func TestSeedInitiativeSpawnsOneAndIsIdempotent(t *testing.T) {
	evs := eventlogtest.Capture(t)
	g := stubSignalSeams(t)
	g.dependent("ws-after")
	sig := openSignal()
	sig.Parent = "ws-init" // a member Signal triaged INITIATIVE still births a top-level Initiative
	for range 2 {
		if err := SeedInitiative(sig, "the effort", "## Done when\n", ""); err != nil {
			t.Fatalf("SeedInitiative: %v", err)
		}
	}
	ini := g.spawnedOf(contract.KindInitiative)
	if n := len(g.spawned()); n != 1 || ini.CausedBy != "ws-sig" || !ini.Container || ini.Title != "the effort" ||
		ini.Description != "## Done when\n" || !draftBySignal(ini) || ini.Parent != "" {
		t.Errorf("spawned %d, initiative=%+v, want one unparented kind:initiative container Draft by the Signal", n, ini)
	}
	if want := []string{"ws-after"}; !slices.Equal(g.carried(ini.ID), want) {
		t.Errorf("carried = %v, want %v", g.carried(ini.ID), want)
	}
	if len(g.cuts) != 0 {
		t.Errorf("cuts=%v, want no branch", g.cuts)
	}
	if ev := triageEvents(evs); len(ev) != 2 || ev[0].Name != "triage.initiative" || ev[0].Attrs["initiative"] != ini.ID {
		t.Errorf("events = %+v, want triage.initiative naming the Initiative per run", *evs)
	}
}

// The title defaults to the Signal's.
func TestSeedInitiativeDefaultTitle(t *testing.T) {
	g := stubSignalSeams(t)
	if err := SeedInitiative(openSignal(), "", "body", ""); err != nil {
		t.Fatalf("SeedInitiative: %v", err)
	}
	if got := g.spawnedOf(contract.KindInitiative).Title; got != "sharp fix" {
		t.Errorf("title = %q, want the Signal's", got)
	}
}

// Spec D3: --initiative refuses a non-Signal, an empty body, a closed Signal, and
// a Signal beside a Chart or Spec successor, writing nothing; a closed Signal
// whose Initiative is already published re-runs as a no-op.
func TestSeedInitiativeRefusals(t *testing.T) {
	closed := openSignal()
	closed.Status = "closed"
	for name, tc := range map[string]struct {
		sig  bd.Bead
		body string
		succ contract.Kind
	}{
		"non-signal":    {bd.Bead{ID: "c", Kind: contract.KindChart}, "body", ""},
		"empty body":    {openSignal(), " \n", ""},
		"closed signal": {closed, "body", ""},
		"beside chart":  {openSignal(), "body", contract.KindChart},
		"beside spec":   {openSignal(), "body", contract.KindSpec},
	} {
		g := stubSignalSeams(t)
		if tc.succ != "" {
			g.setSucc(tc.succ, "ws-"+string(tc.succ))
		}
		if err := SeedInitiative(tc.sig, "", tc.body, ""); err == nil {
			t.Errorf("%s: want a refusal", name)
		}
		if n := len(g.spawned()); n != 0 {
			t.Errorf("%s: spawned %d, want nothing written", name, n)
		}
	}
	g := stubSignalSeams(t)
	g.setSucc(contract.KindInitiative, "ws-initiative")
	if err := SeedInitiative(closed, "", "body", ""); err != nil || len(g.spawned()) != 0 {
		t.Errorf("closed Signal with its Initiative: err=%v spawned=%d, want a no-op", err, len(g.spawned()))
	}
}

// Spec D3: the accept and fast-lane legs refuse a Signal that already has an
// Initiative successor, writing nothing.
func TestAcceptAndFastLaneRefuseBesideInitiative(t *testing.T) {
	g := stubSignalSeams(t)
	g.dependent("ws-after")
	g.setSucc(contract.KindInitiative, "ws-initiative")
	if err := reconcileSignal(openSignal(), ""); err == nil {
		t.Error("accept beside an Initiative must error")
	}
	if err := SeedSpec(openSignal(), "", "body", ""); err == nil {
		t.Error("fast lane beside an Initiative must error")
	}
	if n := len(g.spawned()); n != 0 || len(g.cuts) != 0 || len(g.carried("ws-initiative")) != 0 {
		t.Errorf("spawned=%d cuts=%v, want nothing written", n, g.cuts)
	}
}

// Spec D3, D4, FR2–FR8: the triage prompt offers INITIATIVE as a proposal awaiting
// the human's yes, with its reconcile verb, the three-section body, the priority
// call, and phase 1's member Signal filed as a Draft child of the Initiative.
func TestTriagePromptOffersInitiative(t *testing.T) {
	p := triagePrompt("ws-sig", "", "", "", nil, nil)
	_, ini, ok := strings.Cut(p, "### INITIATIVE")
	if !ok {
		t.Fatalf("triage prompt has no ### INITIATIVE outcome:\n%s", p)
	}
	ini, _, _ = strings.Cut(ini, "\n### ")
	for _, want := range []string{
		"yes",
		`mugicrew reconcile ws-sig --initiative <body-file> --title "<effort>"`,
		"## Done when", "## Phases", "## Notes",
		"bd update <initiativeID> --priority <P0-P4>",
		"crew doc signal-filing.md",
		"Initiative member form",
	} {
		if !strings.Contains(ini, want) {
			t.Errorf("INITIATIVE section missing %q:\n%s", want, ini)
		}
	}
	if !strings.Contains(p, "ACCEPT, FAST LANE, INITIATIVE, REJECT, DUPLICATE, or REROUTE") {
		t.Errorf("triage prompt must close on all six outcomes:\n%s", p)
	}
}

// Spec mc-6qokc decision 10 (FRs 31, 51-52): the prompt checks the code's location
// before FAST LANE with the locate verb and offers REROUTE as a sixth outcome.
func TestTriagePromptOffersRerouteAfterLocate(t *testing.T) {
	p := triagePrompt("ws-sig", "", "", "", nil, nil)
	locate, _, _ := strings.Cut(p, "### ACCEPT")
	for _, want := range []string{
		"Before FAST LANE: is the Signal's code only on one open Checkpoint?",
		"--token", "--path", "mugicrew triage locate --signal ws-sig",
		"only <id>", "main, several and none keep the other outcomes",
	} {
		if !strings.Contains(locate, want) {
			t.Errorf("locate section missing %q:\n%s", want, locate)
		}
	}
	_, reroute, ok := strings.Cut(p, "### REROUTE — the defect or wrong FR is on one in-flight Checkpoint")
	if !ok {
		t.Fatalf("prompt has no REROUTE section:\n%s", p)
	}
	reroute, _, _ = strings.Cut(reroute, "\n### ")
	for _, want := range []string{
		"mugicrew reconcile ws-sig --checkpoint <cp>", "--pivot <body-file>", "--critique <body-file>", "--merge-into <pivot> <evidence-file>",
		"## Triage (ws-sig)", "FR judged wrong:", "Report:", "Why this Checkpoint:", "Settled with the human:", "Ask:",
		"Ask Critique", "bd dep list <cp> --direction=down -t blocks",
		"body ends with this fixed section",
		"FR judged wrong: <FR id and verbatim text>",
		"Report: <the Signal's claim, quoted>",
		"Why this Checkpoint: <the locate verdict>",
		"Settled with the human: <what triage decided, or \"none\">",
		"Ask: <the change the Signal wants>",
		"evidence file is that same ## Triage (ws-sig) section",
		"the session's clean-exit publish closes the Signal; do not close it yourself",
	} {
		if !strings.Contains(reroute, want) {
			t.Errorf("REROUTE section missing %q:\n%s", want, reroute)
		}
	}
	if strings.Contains(p, "five ways") {
		t.Errorf("prompt still says five ways:\n%s", p)
	}
}

// Spec D3, D5, FR9: with the human's yes, INITIATIVE triage may adopt existing
// open chains as the first phases instead of filing a new member Signal.
func TestTriagePromptAdoptsChainsOnYes(t *testing.T) {
	_, ini, _ := strings.Cut(triagePrompt("ws-sig", "", "", "", nil, nil), "### INITIATIVE")
	ini, _, _ = strings.Cut(ini, "\n### ")
	for _, want := range []string{"mugicrew initiative adopt <head> <initiativeID>", "instead of filing", "yes"} {
		if !strings.Contains(ini, want) {
			t.Errorf("INITIATIVE section missing %q:\n%s", want, ini)
		}
	}
}

// A Signal labelled for a nested context cuts its Chart in the child from the child's
// trunk, and its fast-lane Anchor pin is read at the child's tip (Spec FR11, D3).
func TestNestedSignalChartAndAnchorGoToTheChild(t *testing.T) {
	g := stubSignalSeams(t)
	// git.RepoRoot below needs a repo: a scratch one, so the test needs no checkout.
	t.Chdir(t.TempDir())
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	// A real unlabelled Signal; only its successors carry context:kid (no repoOf stub).
	if err := os.MkdirAll(".mugicrew", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".mugicrew/config.toml", []byte("[context.kid]\nrepo = \"child\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, err := git.RepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(root, "child")
	if err := os.MkdirAll(filepath.Join(child, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	var cuts, anchors []string
	swap(t, &repoCut, func(r git.Repo, name, base string) (bool, error) {
		cuts = append(cuts, string(r)+" "+name+" "+base)
		return true, nil
	})
	swap(t, &repoTip, func(r git.Repo) (string, error) {
		anchors = append(anchors, string(r))
		return "childsha", nil
	})
	var stamped []string
	swap(t, &stampCut, func(_ bd.Bead, id string, _ git.Repo, _ string) error {
		stamped = append(stamped, id)
		return nil
	})
	if err := reconcileSignal(openSignal(), "kid"); err != nil {
		t.Fatal(err)
	}
	chartID, _ := g.succ(contract.KindChart)
	if want := []string{chartID}; !slices.Equal(stamped, want) {
		t.Errorf("stamped = %v, want %v", stamped, want)
	}
	if want := []string{child + " chart/" + chartID + " main"}; !slices.Equal(cuts, want) || len(g.cuts) != 0 {
		t.Errorf("child cuts = %v, workspace cuts = %v, want %v and none", cuts, g.cuts, want)
	}
	g.drop(t, contract.KindChart)
	g.seed(bd.Bead{ID: "ws-spec", Kind: contract.KindSpec, Status: "open", Title: "kid spec", CausedBy: "ws-sig", Labels: []string{"kind:spec", "context:kid"}})
	if err := reconcileSignal(openSignal(), ""); err != nil {
		t.Fatal(err)
	}
	if want := []string{child}; !slices.Equal(anchors, want) || g.pin("ws-spec") != "childsha" {
		t.Errorf("child tips = %v, pin = %q, want %v and a pin at the child's tip", anchors, g.pin("ws-spec"), want)
	}
}

// Spec mc-dbxb FR2-FR10: the FAST LANE and INITIATIVE outcomes show their draft in
// the shared sibling doc pane and pass the shown body file to reconcile.
func TestTriageDraftsShowInGlowPane(t *testing.T) {
	p := triagePrompt("ws-sig", "", "", "", nil, nil)
	if strings.Contains(p, "%!") {
		t.Fatalf("triage prompt has a format artifact:\n%s", p)
	}
	for outcome, verb := range map[string]string{"### FAST LANE": "--spec <body-file>", "### INITIATIVE": "--initiative <body-file>"} {
		_, sec, _ := strings.Cut(p, outcome)
		sec, _, _ = strings.Cut(sec, "\n### ")
		sec = strings.Join(strings.Fields(sec), " ")
		for _, want := range []string{
			`tmux -S "${MUGICREW_HITL_PANE%%,*}" split-window -t "${MUGICREW_HITL_PANE#*,}" -h -l 40% -P -F '#{pane_id}' "${MUGICREW_MD_RENDERER:-mugicrew doc-pane} '<body-file>'"`,
			`tmux -S "${MUGICREW_HITL_PANE%%,*}" respawn-pane -k -t <doc-pane-id> "${MUGICREW_MD_RENDERER:-mugicrew doc-pane} '<body-file>'"`,
			"If MUGICREW_HITL_PANE is empty or unset, run no tmux at all",
			"If the renderer is not on PATH, skip the pane and say so in one line naming the renderer you looked for",
			"pass the body file you showed",
			verb,
		} {
			if !strings.Contains(sec, want) {
				t.Errorf("%s section missing %q", outcome, want)
			}
		}
	}
	if n := strings.Count(p, strings.TrimSpace(paneProcedure)); n != 2 {
		t.Errorf("pane procedure appears %d times, want 2 (FAST LANE, INITIATIVE)", n)
	}
}

func jiraSignal() bd.Bead {
	s := openSignal()
	s.ExternalRef = "jira-ABC-1"
	return s
}

// A Jira Signal never charts or fast-lanes: reconcileSignal refuses on both legs
// with no write, while a ref-less Signal still accepts.
func TestReconcileRefusesJiraSignal(t *testing.T) {
	g := stubSignalSeams(t)
	err := reconcileSignal(jiraSignal(), "")
	if err == nil || !strings.Contains(err.Error(), "INITIATIVE") {
		t.Errorf("Chart leg err = %v, want a refusal naming INITIATIVE", err)
	}
	g.setSucc(contract.KindSpec, "ws-spec") // after a seeded Spec
	if err := reconcileSignal(jiraSignal(), ""); err == nil {
		t.Error("fast-lane leg must refuse a Jira Signal")
	}
	if len(g.spawned()) != 0 || g.pin("ws-spec") != "" || len(g.cuts) != 0 {
		t.Errorf("spawned=%d pin=%q cuts=%v, want no write", len(g.spawned()), g.pin("ws-spec"), g.cuts)
	}
	g.drop(t, contract.KindSpec)
	if err := reconcileSignal(openSignal(), ""); err != nil {
		t.Errorf("ref-less Signal: %v", err)
	}
}

// The Initiative from a Jira Signal carries its ref and title over a passed --title.
func TestSeedInitiativeCarriesJiraRefAndTitle(t *testing.T) {
	g := stubSignalSeams(t)
	if err := SeedInitiative(jiraSignal(), "other", "body", ""); err != nil {
		t.Fatalf("SeedInitiative: %v", err)
	}
	if ini := g.spawnedOf(contract.KindInitiative); ini.ExternalRef != "jira-ABC-1" || ini.Title != "sharp fix" {
		t.Errorf("initiative = %+v, want the Signal's ref and title", ini)
	}
}

func TestTriagePromptJiraSectionOnlyForJiraRef(t *testing.T) {
	if strings.Contains(triagePrompt("ws-sig", "", "", "", nil, nil), "A Jira Signal") {
		t.Error("ref-less Signal must not get the Jira section")
	}
	if strings.Contains(triagePrompt("ws-sig", "other-1", "", "", nil, nil), "A Jira Signal") {
		t.Error("non-jira ref must not get the Jira section")
	}
	if !strings.Contains(triagePrompt("ws-sig", "jira-ABC-1", "", "", nil, nil), "## A Jira Signal") {
		t.Error("jira- ref Signal must get the Jira section")
	}
}

// ADR 0212: under gitlab the fast lane pins Anchor: <fetched sha> on the Spec, writes
// no anchor commit, and a re-run with the pin set makes no fetch.
func TestFastLaneGitlabPinsFetchedMainline(t *testing.T) {
	evs := eventlogtest.Capture(t)
	g := stubSignalSeams(t)
	g.seed(bd.Bead{ID: "ws-spec", Kind: contract.KindSpec, Status: "open", Title: "spec", CausedBy: "ws-sig", Description: "the spec body\n"})
	fetches := 0
	swap(t, &landStrategy, func() (string, error) { return git.LandStrategyGitlab, nil })
	swap(t, &fetchForge, func() (string, error) { fetches++; return "forgesha", nil })
	for i := 0; i < 2; i++ {
		if err := reconcileSignal(openSignal(), ""); err != nil {
			t.Fatalf("reconcileSignal: %v", err)
		}
	}
	if got := g.pin("ws-spec"); got != "forgesha" || fetches != 1 {
		t.Errorf("pin=%q fetches=%d, want forgesha and one fetch", got, fetches)
	}
	for _, e := range triageEvents(evs) {
		if e.Attrs["anchor"] != "forgesha" {
			t.Errorf("event %+v, want anchor=forgesha", e)
		}
	}
}

func TestFastLaneNestedGitlabPinsChildTip(t *testing.T) {
	g := stubSignalSeams(t)
	g.seed(bd.Bead{ID: "ws-spec", Kind: contract.KindSpec, Status: "open", Title: "spec", CausedBy: "ws-sig", Description: "the spec body\n"})
	swap(t, &landStrategy, func() (string, error) { return git.LandStrategyGitlab, nil })
	swap(t, &repoOf, func(bd.Bead) git.Repo { return "kid" })
	swap(t, &fetchForge, func() (string, error) { t.Fatal("workspace fetch"); return "", nil })
	swap(t, &repoFetch, func(r git.Repo) (string, error) { return "kid-tip", nil })
	if err := reconcileSignal(openSignal(), ""); err != nil {
		t.Fatal(err)
	}
	if got := g.pin("ws-spec"); got != "kid-tip" {
		t.Errorf("pin=%q, want kid-tip and no commit", got)
	}
}

// Spec mc-3cnhf.12 FR4: reconcile --initiative names each Latch Carry skipped with
// reason initiative by id, verb and key, after the Initiative's id; other skip
// reasons add nothing.
func TestSeedInitiativePrintsSkippedLatches(t *testing.T) {
	latch := func(id, ref string) bd.Bead {
		return bd.Bead{ID: id, Kind: contract.KindLatch, Status: "open", ExternalRef: ref}
	}
	for name, tc := range map[string]struct {
		latches []bd.Bead
		closed  bool // a closed dependent, which Carry skips for a reason that prints nothing
		want    string
	}{
		"latches": {[]bd.Bead{latch("lt-j", "jira-latch-PROJ-1"), latch("lt-m", "gitlab-mr-latch-gl.example.com/grp/proj!7")}, true,
			"ID\nlatch lt-j jira PROJ-1\nlatch lt-m mr https://gl.example.com/grp/proj/-/merge_requests/7\n"},
		"none":  {nil, false, "ID\n"},
		"other": {nil, true, "ID\n"},
	} {
		t.Run(name, func(t *testing.T) {
			g := stubSignalSeams(t)
			g.seed(tc.latches...)
			if tc.closed {
				g.seed(bd.Bead{ID: "ws-x", Kind: contract.KindSpec, Status: "closed", BlockedBy: []string{"ws-sig"}})
			}
			g.f.Mutate("ws-sig", func(b *bd.Bead) { b.BlockedBy = bd.IDs(tc.latches) })
			var buf strings.Builder
			swap[io.Writer](t, &stdout, &buf)
			if err := SeedInitiative(openSignal(), "", "body", ""); err != nil {
				t.Fatalf("SeedInitiative: %v", err)
			}
			if want := strings.ReplaceAll(tc.want, "ID", g.spawnedOf(contract.KindInitiative).ID); buf.String() != want {
				t.Errorf("output = %q, want %q", buf.String(), want)
			}
		})
	}
}

// Spec mc-3cnhf.12 FR5-FR7: the INITIATIVE outcome asks which member waits on each
// skipped Latch and re-latches through the verb, never a raw dep add.
func TestTriagePromptRelatchesSkippedLatches(t *testing.T) {
	_, ini, _ := strings.Cut(triagePrompt("ws-sig", "", "", "", nil, nil), "### INITIATIVE")
	ini, _, _ = strings.Cut(ini, "\n### ")
	for _, want := range []string{"mugicrew latch <verb> <key> --blocks <member> --drafted-by ws-sig", "none waits", "Never use a raw bd dep add"} {
		if !strings.Contains(ini, want) {
			t.Errorf("INITIATIVE section missing %q:\n%s", want, ini)
		}
	}
}

// The key printed for an MR Latch reads back through latch mr's parser to the same
// canonical ref the Latch carries, so re-latching reuses it.
func TestLatchVerbKeyMRRoundTrips(t *testing.T) {
	ref := "gitlab-mr-latch-gl.example.com/grp/sub/proj!7"
	verb, key := latchVerbKey(ref)
	if verb != "mr" {
		t.Fatalf("verb = %q", verb)
	}
	p, iid, err := forge.ParseMRRef(key, forge.Project{Host: "gl.example.com", ID: "x"})
	if err != nil {
		t.Fatalf("ParseMRRef(%q): %v", key, err)
	}
	if got := "gitlab-mr-latch-" + forge.MRCanonical(p, iid); got != ref {
		t.Errorf("round trip = %q, want %q", got, ref)
	}
}

// A deploy-reach Latch's ref tail splits on @: the MR prints as its URL and the
// condition rides back as --until, so re-latching keeps it; a plain MR ref prints as today.
func TestLatchVerbKeyDeployReachCarriesUntil(t *testing.T) {
	verb, key := latchVerbKey("gitlab-mr-latch-gl.example.com/grp/proj!7@deployed:prod")
	if want := "https://gl.example.com/grp/proj/-/merge_requests/7 --until deployed:prod"; verb != "mr" || key != want {
		t.Errorf("got %q %q, want mr %q", verb, key, want)
	}
	if verb, key := latchVerbKey("gitlab-mr-latch-gl.example.com/grp/proj!7"); verb != "mr" || key != "https://gl.example.com/grp/proj/-/merge_requests/7" {
		t.Errorf("plain MR: %q %q", verb, key)
	}
	if verb, key := latchVerbKey("jira-latch-PROJ-1"); verb != "jira" || key != "PROJ-1" {
		t.Errorf("jira: %q %q", verb, key)
	}
}

// deviceAStamper makes every bead the reconcile creates carry another Device's stamp.
type deviceAStamper struct{ bd.Core }

func (d deviceAStamper) Create(s bd.CreateSpec) (string, error) {
	s.Labels = append(slices.Clone(s.Labels), "device:A")
	return d.Core.Create(s)
}

// A hand-run reconcile over a Draft Chart another Device stamped (branch absent here, sync
// remote on) refuses before it cuts, names the Device and the remedy, and carries nothing.
func TestReconcileSignalRefusesAnotherDevicesChartWithTheRemedy(t *testing.T) {
	g := stubSignalSeams(t)
	g.dependent("ws-after")
	root := t.TempDir()
	contextstest.Git(t, root, "init", "-q", "-b", "main")
	contextstest.Git(t, root, "commit", "-q", "--allow-empty", "-m", "root")
	t.Chdir(root)
	t.Cleanup(bd.PinActor("me@laptop"))
	t.Cleanup(bd.PinSyncRemote(true))
	t.Cleanup(bd.Use(deviceAStamper{bd.CurrentCore()})) // every bead created carries device:A
	err := reconcileSignal(openSignal(), "")
	want := bd.BranchOnLine("A") + ": run reconcile on Device A, or drop ws-sig's Drafts here first"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
	if !errors.Is(err, contexts.ErrForeignStamp) {
		t.Errorf("err %v does not match the sentinel", err)
	}
	chart, _ := g.succ(contract.KindChart)
	if len(g.cuts) != 0 || len(g.carried(chart)) != 0 {
		t.Errorf("cuts = %v, carried = %v, want neither", g.cuts, g.carried(chart))
	}
}

// Any other stamp-step error reaches the caller unwrapped.
func TestReconcileSignalPassesOtherStampErrorsThrough(t *testing.T) {
	g := stubSignalSeams(t)
	g.dependent("ws-after")
	boom := errors.New("stamp boom")
	swap(t, &stampCut, func(bd.Bead, string, git.Repo, string) error { return boom })
	if err := reconcileSignal(openSignal(), ""); err != boom {
		t.Fatalf("err = %v, want the stamp error unwrapped", err)
	}
	chart, _ := g.succ(contract.KindChart)
	if len(g.cuts) != 0 || len(g.carried(chart)) != 0 {
		t.Errorf("cuts = %v, carried = %v, want neither", g.cuts, g.carried(chart))
	}
}
