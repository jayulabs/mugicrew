package nami

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contexts"
	"jayulabs.org/mugicrew/contexts/contextstest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/git/gittest"
	"jayulabs.org/mugicrew/promptguard"
)

// stubHarness records the Invocation each path composes so we can assert the
// prompt without spawning claude: inv for LaunchCommand (HITL), runInv for Run (AFK).
type stubHarness struct {
	inv    contract.Invocation
	runInv contract.Invocation
	out    string // Result.Output the AFK Run path returns
	err    error  // non-nil → the AFK Run errors
	onRun  func() // runs during Run, e.g. to close the bead under it
}

func (h *stubHarness) Run(_ contract.Ctx, inv contract.Invocation) (contract.Result, error) {
	h.runInv = inv
	if h.onRun != nil {
		h.onRun()
	}
	return contract.Result{Output: h.out}, h.err
}
func (h *stubHarness) LaunchCommand(inv contract.Invocation) (contract.LaunchCommand, error) {
	h.inv = inv
	return contract.AgentCommand{Argv: []string{"claude", inv.Prompt}}, nil
}

func (h *stubHarness) ResumeCommand(string, bool) (contract.AgentCommand, error) {
	return contract.AgentCommand{}, nil
}

type stubCtx struct{ h contract.Harness }

func (c stubCtx) Harness() contract.Harness { return c.h }

// ADR 0129: Signal triage is Luffy's, so Nami keeps no Signal arm — Launch and
// Reconcile on a Signal are loud errors.
func TestSignalIsNoLongerNamis(t *testing.T) {
	if _, err := (Nami{}).Launch(stubCtx{&stubHarness{}}, contract.Bead{ID: "ws-sig", Kind: contract.KindSignal}); err == nil {
		t.Error("Launch of a Signal must error")
	}
	if err := (Nami{}).Reconcile(nil, bd.Bead{ID: "ws-sig", Kind: contract.KindSignal, Status: "open"}); err == nil {
		t.Error("Reconcile of a Signal must error")
	}
}

// Grilling is agent-variety: the harness formats a session whose prompt names
// the bead and closes it once answered (spec §9.3).
func TestLaunchGrillingIsAgentSession(t *testing.T) {
	bdtest.New(t, bd.Bead{ID: "ws-grl", Kind: contract.KindGrilling, Status: "open"})
	h := &stubHarness{}
	lc, err := Nami{}.Launch(stubCtx{h}, contract.Bead{ID: "ws-grl", Kind: contract.KindGrilling})
	if err != nil {
		t.Fatalf("Launch grilling: %v", err)
	}
	if _, ok := lc.(contract.AgentCommand); !ok {
		t.Fatalf("grilling Launch must be agent variety, got %T", lc)
	}
	if h.inv.BeadID != "ws-grl" || !strings.Contains(h.inv.Prompt, "bd close ws-grl") {
		t.Errorf("grilling prompt must anchor+resolve the bead, got %q / %q", h.inv.BeadID, h.inv.Prompt)
	}
}

// Run(research) takes the agentic Harness.Run path (not the Reconcile fallback),
// anchors the session to the bead (BeadID), and carries the landing + close-with-
// pointer contract in the prompt — the AFK/Run mirror of the HITL/Launch tests.
func TestRunResearchComposesAFKResearchInvocation(t *testing.T) {
	f := bdtest.New(t, openResearch())
	h := &stubHarness{out: "Wrote docs/research/x.md: done"}
	if err := (Nami{}).Run(stubCtx{h}, contract.Bead{ID: "mc-r", Kind: contract.KindResearch}); err != nil {
		t.Fatalf("Run research: %v", err)
	}
	if h.runInv.BeadID != "mc-r" {
		t.Errorf("research Invocation must anchor to the bead, got %q", h.runInv.BeadID)
	}
	p := h.runInv.Prompt
	for _, want := range []string{"mc-r", "docs/research/", "bd close mc-r", "primary source"} {
		if !strings.Contains(p, want) {
			t.Errorf("research prompt missing %q", want)
		}
	}
	if got := f.Bead("mc-r"); got.Open() || got.CloseReason != "Wrote docs/research/x.md: done" {
		t.Errorf("research bead = %s %q, want closed with the pointer line", got.Status, got.CloseReason)
	}
}

// openResearch is an open kind:research bead, as the loop dispatches it.
func openResearch() bd.Bead {
	return bd.Bead{ID: "mc-r", Kind: contract.KindResearch, Status: "open"}
}

// An exit-0 Run whose final line is NOT the "Wrote docs/research/" pointer (a stray
// line such as "Unable to find primary sources", or none at all) fails the effort: it
// returns an error naming the bead and quoting the line, and never closes the bead, so
// the failure pause (ADR 0078) counts it.
func TestRunResearchNonPointerOutputFailsTheEffort(t *testing.T) {
	cases := map[string]struct{ out, quoted string }{
		"stray line": {"Unable to find primary sources", "Unable to find primary sources"},
		"empty":      {"\n  \n", ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := bdtest.New(t, openResearch())
			err := (Nami{}).Run(stubCtx{&stubHarness{out: c.out}}, contract.Bead{ID: "mc-r", Kind: contract.KindResearch})
			if err == nil {
				t.Fatal("non-pointer exit-0 Run must return an error")
			}
			if want := fmt.Sprintf("%q", c.quoted); !strings.Contains(err.Error(), "mc-r") || !strings.Contains(err.Error(), want) {
				t.Errorf("error %q must name the bead and quote the last line %s", err, want)
			}
			if !f.Bead("mc-r").Open() {
				t.Error("a failed effort must leave the bead open")
			}
		})
	}
}

// A research bead whose Chart landed while it ran is refused at integrate (exit 3) and
// its agent stops without the pointer line: that is a clean, unclosed finish, not a failed
// effort, so the backstop's landed arm can carry it onto the Chart's Remnant.
func TestRunResearchRefusedForALandedChartFinishesClean(t *testing.T) {
	for name, c := range map[string]struct {
		landed  bool
		wantErr bool
	}{"chart landed": {true, false}, "chart not landed": {false, true}} {
		t.Run(name, func(t *testing.T) {
			f := bdtest.New(t, bd.Bead{ID: "mc-c", Kind: contract.KindChart, Status: "open"},
				bd.Bead{ID: "mc-r", Kind: contract.KindResearch, Status: "open", Parent: "mc-c"})
			swap(t, &landedBase, func(trailer string) (string, error) {
				if trailer != "Chart: mc-c" || !c.landed {
					return "", git.ErrNotLanded
				}
				return "landsha", nil
			})
			err := (Nami{}).Run(stubCtx{&stubHarness{out: "Integrate refused: the container already landed."}}, contract.Bead{ID: "mc-r", Kind: contract.KindResearch})
			if (err != nil) != c.wantErr {
				t.Errorf("err = %v, want error %v", err, c.wantErr)
			}
			if !f.Bead("mc-r").Open() {
				t.Error("the bead must stay unclosed")
			}
		})
	}
}

// The research prompt tells the agent what to do when no primary source answers the
// question, and keeps exactly one pointer emit line.
func TestResearchPromptCoversNegativeFinding(t *testing.T) {
	p := researchPrompt("mc-r")
	for _, want := range []string{"no primary source answers", "still write the doc", "## Open questions / gaps", "Never guess"} {
		if !strings.Contains(p, want) {
			t.Errorf("research prompt missing %q", want)
		}
	}
	if n := strings.Count(p, researchDocPointer); n != 1 {
		t.Errorf("research prompt must emit exactly one pointer line, got %d", n)
	}
	for _, want := range []string{"<docs-root>/docs/research/", "apps/mugicrew/docs/research/", "docs/research/<slug>.md", "git add <path>"} {
		if !strings.Contains(p, want) {
			t.Errorf("research prompt missing landing choice %q", want)
		}
	}
	if strings.Contains(p, "git add docs/research/<slug>.md") {
		t.Error("research prompt must not git add the root path unconditionally")
	}
}

// The research close guard matches the runner's final line against researchDocPointer:
// a multi-line Output ending in the pointer (prose before it) closes the bead, while a
// non-pointer final line or empty output leaves it open and fails the run.
func TestRunResearchClosesOnPointerFinalLine(t *testing.T) {
	cases := map[string]struct {
		out    string
		closes bool
		reason string // the agent's final line exactly as written; the close reason must equal it
	}{
		"pointer behind prose":   {"Investigated the sources.\n\nWrote docs/research/tail-seams.md: two seams found.\n", true, "Wrote docs/research/tail-seams.md: two seams found."},
		"non-pointer final line": {"Wrote docs/research/tail-seams.md: found it.\nUnable to verify one claim", false, ""},
		"empty":                  {"\n  \n", false, ""},
		"context path":           {"Wrote apps/mugicrew/docs/research/tail-seams.md: two seams found.", true, "Wrote apps/mugicrew/docs/research/tail-seams.md: two seams found."},
		"root path":              {"Wrote docs/research/tail-seams.md: two seams found.", true, "Wrote docs/research/tail-seams.md: two seams found."},
		"non-research path":      {"Wrote notes.md: done", false, ""},
		"adr path":               {"Wrote apps/mugicrew/docs/adr/x.md: done", false, ""},
		"prose":                  {"All done, see the doc.", false, ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := bdtest.New(t, openResearch())
			err := (Nami{}).Run(stubCtx{&stubHarness{out: c.out}}, contract.Bead{ID: "mc-r", Kind: contract.KindResearch})
			if (err != nil) == c.closes {
				t.Fatalf("err = %v, want error only when the bead stays open (closes=%v)", err, c.closes)
			}
			if got := f.Bead("mc-r"); got.Open() == c.closes {
				t.Errorf("bead status %s, want closed=%v", got.Status, c.closes)
			} else if c.closes && got.CloseReason != c.reason {
				t.Errorf("close reason = %q, want the agent's line exactly %q", got.CloseReason, c.reason)
			}
		})
	}
}

// A research or chart-conflict bead closed during the run (swept, or by the agent) is
// done, whether the Run failed or succeeded: no error, no close, no check, no integrate.
func TestRunClosedDuringRunIsDone(t *testing.T) {
	for _, runErr := range []error{nil, errors.New("claude killed")} {
		t.Run(fmt.Sprintf("research err=%v", runErr), func(t *testing.T) {
			f := bdtest.New(t, openResearch())
			h := &stubHarness{out: "Wrote docs/research/x.md: done", err: runErr, onRun: func() {
				f.Mutate("mc-r", func(b *bd.Bead) { b.Status, b.CloseReason = "closed", "swept" })
			}}
			if err := (Nami{}).Run(stubCtx{h}, contract.Bead{ID: "mc-r", Kind: contract.KindResearch}); err != nil {
				t.Fatalf("closed research bead must be done, got %v", err)
			}
			if got := f.Bead("mc-r").CloseReason; got != "swept" {
				t.Errorf("a closed bead must not be closed again, reason %q", got)
			}
		})
		t.Run(fmt.Sprintf("chart-conflict err=%v", runErr), func(t *testing.T) {
			r := chartConflictSeams(t, nil)
			h := &stubHarness{out: "Resolved: x", err: runErr, onRun: func() {
				r.f.Mutate("ws-cf", func(b *bd.Bead) { b.Status, b.CloseReason = "closed", "swept" })
			}}
			if err := (Nami{}).Run(stubCtx{h}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict}); err != nil {
				t.Fatalf("closed chart-conflict must be done, got %v", err)
			}
			if got := r.f.Bead("ws-cf").CloseReason; got != "swept" || len(r.checks)+len(r.integrates) != 0 {
				t.Errorf("no check, integrate or close, got reason %q / %+v", got, r)
			}
		})
	}
}

// A non-launchable kind (AFK research, containers) is a loud error, not a bad
// command (spec §9.3).
func TestLaunchRejectsNonHITL(t *testing.T) {
	if _, err := (Nami{}).Launch(stubCtx{&stubHarness{}}, contract.Bead{ID: "x", Kind: contract.KindResearch}); err == nil {
		t.Error("Launch of an AFK/non-HITL kind must error")
	}
}

// The reconcile switch: an unowned kind is a loud error. The signal/chart bd legs
// touch bd, so they're covered by bd's argv/parse tests and specSuccessor below.

// Acceptance #1/#4/#5: a drained, charted, NOT-defogged Chart dispatches the
// promote-or-stamp judge anchored to the Chart, then returns thin: no write of its own
// and no close. The judge stamps or spawns itself.
func TestReconcileChartNotDefoggedDispatchesPromoteOrStamp(t *testing.T) {
	h := &recordingHarness{}
	chart := bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Status: "open", Description: "Destination: ship it"}
	f := chartGraph(t, chart)
	if err := reconcileChart(stubCtx{h}, chart); err != nil {
		t.Fatalf("reconcileChart: %v", err)
	}
	if len(h.invs) != 1 {
		t.Fatalf("promote-or-stamp session must run exactly once, ran %d", len(h.invs))
	}
	if h.invs[0].BeadID != "ws-chart" {
		t.Errorf("session must anchor to the Chart, got %q", h.invs[0].BeadID)
	}
	if !strings.Contains(h.invs[0].Prompt, "ws-chart") {
		t.Errorf("promote-or-stamp prompt must name the Chart, got %q", h.invs[0].Prompt)
	}
	if all, _ := f.List(bd.Query{All: true}); len(all) != 1 || f.Bead("ws-chart").Status == "closed" {
		t.Errorf("the promote-or-stamp path must write nothing and not close the Chart, graph holds %d", len(all))
	}
}

// ADR 0021: an un-charted Chart (placeholder body) is a silent no-op: reconcile returns
// before any dispatch or bd I/O, whatever the label.
func TestReconcileChartUnchartedIsNoop(t *testing.T) {
	h := &recordingHarness{}
	chart := bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Status: "open", Description: contract.ChartPlaceholderBody}
	f := chartGraph(t, chart)
	if err := reconcileChart(stubCtx{h}, chart); err != nil {
		t.Errorf("un-charted Chart must be a silent no-op, got %v", err)
	}
	if len(h.invs) != 0 || len(f.Calls()) != 0 {
		t.Errorf("un-charted Chart ran %d sessions and made calls %v", len(h.invs), f.Calls())
	}
}

// The emitted Spec is exactly one leaf kind:spec bead seeded with the placeholder
// body (§8.4/§8.6). specSuccessor fixes that shape; SpawnSuccessorIfAbsent (bd)
// guarantees the "exactly one" on re-run. The placeholder body IS the close gate
// (see reconcileChart), so it must match the constant exactly.
func TestSpecSuccessorIsPlaceholderSpecLeaf(t *testing.T) {
	s := specSuccessor(bd.Bead{ID: "c", Title: "a chart"})
	if s.Context != "" {
		t.Errorf("unlabelled Chart yields Context %q, want none", s.Context)
	}
	if s.Kind != contract.KindSpec {
		t.Errorf("successor kind = %q, want spec", s.Kind)
	}
	if s.Container {
		t.Error("a Spec is a leaf (bd task), not a container")
	}
	if s.Description != placeholderSpecBody {
		t.Errorf("Spec body must be the placeholder close-gate marker, got %q", s.Description)
	}
	if s.Title != "a chart" {
		t.Errorf("Spec title = %q, want the Chart's title verbatim", s.Title)
	}
	if s.DraftedBy != "c" {
		t.Errorf("Spec must be a Draft by the Chart (FR 21), got DraftedBy %q", s.DraftedBy)
	}
}

// publishingCtx is a dispatched effort's Ctx: it carries the contract.Publisher.
type publishingCtx struct {
	stubCtx
	closes []string
	edges  int
}

func (c *publishingCtx) CloseOnPublish(reason string) { c.closes = append(c.closes, reason) }
func (c *publishingCtx) EdgeOnPublish(bd.Edge)        { c.edges++ }

// The Chart's branch name reconcileChart lands is chart/<chartID>, built from git/'s naming rule (ADR
// 0010 §3). The real cut behavior is git/ Seam B's; here we fix only the name
// the handler computes.
func TestChartBranchName(t *testing.T) {
	if got := chartBranch("mc-x"); got != "chart/mc-x" {
		t.Errorf("chart branch = %q, want chart/mc-x", got)
	}
}

// The pure part of the drained-Chart retrofit: the trailer reconcileChart
// stamps its land with is "Chart: <chartID>", built from git/'s trailer rule (ADR
// 0010 §2) so LandedBase greps back the exact same string. The real land behavior is
// git/ Seam B's; here we fix only the trailer the handler computes.
func TestChartTrailer(t *testing.T) {
	if got := chartTrailer("mc-x"); got != "Chart: mc-x" {
		t.Errorf("chart trailer = %q, want %q", got, "Chart: mc-x")
	}
}

// A Chart-land conflict becomes a chart-conflict member carrying the base SHA
// payload (ADR 0011, ADR 0030): the bead body names the branch, the exact base
// commit to rebase onto (Base:), the Chart tip the failed land saw (Tip:, Spec
// D4), the variant the resolve session runs and any clashing ADRs. Pure — the
// spawn itself (idempotency, parent edge) is bd.SpawnChildIfAbsent's contract.
func TestChartConflictBodyCarriesBranchAndBase(t *testing.T) {
	body := ChartConflictBody("mc-x", "deadbeef42", "t1psha", ConflictNumberClash, []string{"docs/adr/0031-a.md (rule **/docs/adr/{n:4}-*.md) (vs mainline docs/adr/0031-b.md)"})
	for _, want := range []string{"numbered-file clash", "ADR 0219", "branch: chart/mc-x", git.BasePin("deadbeef42"), git.TipPin("t1psha"),
		"variant: " + ConflictNumberClash, "clashes:\n- docs/adr/0031-a.md (rule **/docs/adr/{n:4}-*.md)"} {
		if !strings.Contains(body, want) {
			t.Errorf("conflict body payload missing %q, got %q", want, body)
		}
	}
	// Resolved AFK now, not a launched session (Spec D4).
	if strings.Contains(body, "Launch this bead") {
		t.Errorf("conflict body must not ask to launch the bead, got %q", body)
	}
	// A session payload, not a hand-run checklist (ADR 0030 §3).
	if strings.Contains(body, "git checkout") {
		t.Errorf("conflict body must be a payload, not checklist steps, got %q", body)
	}
}

// Chart-conflict is AFK (ADR 0080): Launch refuses it like any other AFK kind,
// so no human can start a resolve that races the loop.
func TestLaunchRejectsChartConflict(t *testing.T) {
	if _, err := (Nami{}).Launch(stubCtx{&stubHarness{}}, contract.Bead{ID: "x", Kind: contract.KindChartConflict}); err == nil {
		t.Error("Launch of an AFK chart-conflict must error")
	}
}

// The AFK prompt pins only its contract tokens (Spec D7): the two outcomes,
// Go closes (no bd close), the roll-forward stanza, binding grilling answers read
// off the blocks edges, and the rebase abort on escalate.
func TestChartConflictPromptContract(t *testing.T) {
	p := chartConflictPrompt("ws-cf")
	for _, want := range []string{"bd show ws-cf", "Resolved: <one-line summary>", "Escalate: <title>",
		"Do NOT run `bd close`", "Resolved: already resolved", "binding", "bd dep list ws-cf", "git rebase --abort"} {
		if !strings.Contains(p, want) {
			t.Errorf("chart-conflict prompt missing %q", want)
		}
	}
	if strings.Contains(p, "bd close ws-cf") {
		t.Error("the AFK agent must not close its own bead (ADR 0080 §1)")
	}
}

// chartConflictRecord logs runChartConflict's checks, restores and integrates; f is
// the seeded graph its bd legs run against.
type chartConflictRecord struct {
	f        *bdtest.Fake
	checks   [][2]string
	restores []string
	// integrates logs each Go integrate as "after <n> checks";
	// integrateRC is its exit.
	integrates  []string
	integrateRC int
}

// chartConflictGit stubs runChartConflict's git legs and its integrate: the check
// returns checkErr. It seeds no graph.
func chartConflictGit(t *testing.T, checkErr error) *chartConflictRecord {
	t.Helper()
	r := &chartConflictRecord{}
	swap(t, &branchHead, func(string) (string, error) { return "startsha", nil })
	swap(t, &checkResolved, func(_ git.Repo, base, tip string) error {
		r.checks = append(r.checks, [2]string{base, tip})
		return checkErr
	})
	swap(t, &restoreResolved, func(_ git.Repo, start string) error { r.restores = append(r.restores, start); return nil })
	swap(t, &integrate, func(w io.Writer) int {
		r.integrates = append(r.integrates, fmt.Sprintf("after %d checks", len(r.checks)))
		fmt.Fprintf(w, "integrate exited %d", r.integrateRC)
		return r.integrateRC
	})
	return r
}

// chartConflictGraph seeds the Chart (carrying labels) and its chart-conflict, claimed as
// the loop's dispatch holds it, on tb.
func chartConflictGraph(tb testing.TB, labels ...string) *bdtest.Fake {
	return bdtest.New(tb, bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Status: "open", Labels: labels},
		bdtest.Claimed(openChartConflict()))
}

// chartConflictSeams is chartConflictGit over a graph holding the claimed chart-conflict.
func chartConflictSeams(t *testing.T, checkErr error, chartLabels ...string) *chartConflictRecord {
	t.Helper()
	r := chartConflictGit(t, checkErr)
	r.f = chartConflictGraph(t, chartLabels...)
	return r
}

func openChartConflict() bd.Bead {
	return bd.Bead{ID: "ws-cf", Kind: contract.KindChartConflict, Status: "open", Parent: "ws-chart",
		Description: ChartConflictBody("ws-chart", "b4se", "t1p", ConflictRebase, nil)}
}

// Resolved: + a passing check → one Open()-guarded close through the publish,
// carrying the summary; the check runs against the pinned Base:/Tip:.
func TestRunChartConflictResolvedClosesThroughPublish(t *testing.T) {
	r := chartConflictSeams(t, nil)
	h := &stubHarness{out: "Rebased onto base.\n\nResolved: kept both GLOSSARY.md entries\n"}
	if err := (Nami{}).Run(stubCtx{h}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if h.runInv.BeadID != "ws-cf" || !strings.Contains(h.runInv.Prompt, "ws-cf") {
		t.Errorf("session must anchor to the bead, got %q", h.runInv.BeadID)
	}
	if len(r.checks) != 1 || r.checks[0] != [2]string{"b4se", "t1p"} {
		t.Errorf("checks = %v, want one against (b4se, t1p)", r.checks)
	}
	if got := r.f.Bead("ws-cf"); got.Open() || got.CloseReason != "resolved: kept both GLOSSARY.md entries" {
		t.Errorf("conflict = %s %q, want closed with the summary", got.Status, got.CloseReason)
	}
	if len(r.restores) != 0 {
		t.Errorf("a passing check must restore nothing, got %v", r.restores)
	}
	if want := []string{"after 1 checks"}; !reflect.DeepEqual(r.integrates, want) {
		t.Errorf("integrates = %q, want Go's one integrate after the check (Spec ws-vsq9 FR 13)", r.integrates)
	}

	// A re-run on the now-closed bead: no double close.
	batches := func() (n int) {
		for _, c := range r.f.Calls() {
			if strings.HasPrefix(c, "Batch ") || strings.HasPrefix(c, "Close ") {
				n++
			}
		}
		return n
	}
	before := batches()
	if err := (Nami{}).Run(stubCtx{h}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict}); err != nil {
		t.Fatalf("re-run: %v", err)
	}
	if batches() != before {
		t.Errorf("an already closed bead must not be closed again, calls %q", r.f.Calls())
	}
}

// The close reason is Go's resolved: prefix on the trimmed summary; an empty or blank
// summary closes bare resolved (ADR 0400 §1).
func TestRunChartConflictResolvedReason(t *testing.T) {
	for out, want := range map[string]string{
		"Resolved: done":             "resolved: done",
		"Resolved: already resolved": "resolved: already resolved",
		"Resolved:   x    ":          "resolved: x",
		"Resolved:":                  "resolved",
		"Resolved:   ":               "resolved",
	} {
		r := chartConflictSeams(t, nil)
		if err := (Nami{}).Run(stubCtx{&stubHarness{out: out}}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict}); err != nil {
			t.Fatalf("%q: Run: %v", out, err)
		}
		if got := r.f.Bead("ws-cf"); got.Open() || got.CloseReason != want {
			t.Errorf("%q: conflict = %s %q, want closed %q", out, got.Status, got.CloseReason, want)
		}
	}
}

// finalLine is the last non-blank line of s, trimmed: the test's own expectation.
func finalLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// Anything but a Resolved: or well-formed Escalate: final line — prose, empty
// output, an Escalate: with no Blocks: payload, or a harness error — fails the
// effort and leaves the bead open, running no check.
func TestRunChartConflictNonResolvedErrors(t *testing.T) {
	cases := map[string]*stubHarness{
		"prose":                {out: "Resolved: done\nI could not finish the rebase"},
		"empty":                {out: "\n  \n"},
		"escalate, no payload": {out: "I am unsure.\nEscalate: which ADR 0031?"},
		"harness error":        {err: errors.New("claude crashed")},
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			r := chartConflictSeams(t, nil)
			err := (Nami{}).Run(stubCtx{h}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict})
			if err == nil {
				t.Fatal("want an error")
			}
			if h.err != nil && !errors.Is(err, h.err) {
				t.Errorf("harness error must be returned as-is, got %v", err)
			}
			if want := finalLine(h.out); want != "" && !strings.Contains(err.Error(), want) {
				t.Errorf("error must name the final line, got %v", err)
			}
			if len(r.checks) != 0 || !r.f.Bead("ws-cf").Open() || len(grillingsOfChart(t)) != 0 {
				t.Errorf("no check, close or grilling on a failed outcome, got %+v", r)
			}
		})
	}
}

// grillingsOfChart is the grilling children of ws-chart, whatever their status.
func grillingsOfChart(t *testing.T) []bd.Bead {
	t.Helper()
	gs, err := bd.ChildrenOfKind("ws-chart", contract.KindGrilling)
	if err != nil {
		t.Fatalf("grillings of ws-chart: %v", err)
	}
	return gs
}

const escalateOut = "Rebased; one hunk is contradictory.\n\nBlocks: ws-cf\nVariant: rebase-conflict\n\n" +
	"1. GLOSSARY.md:12\n   Mainline: a\n   Chart: b\nEscalate: Which Chart-conflict definition stands?\n"

// Escalate: files a grilling Draft child of the Chart, drafted-by and discovered-from
// the conflict, carrying the Blocks: payload, and hands conflict blocks→grilling to the
// publish — no check, no restore, no close (ADR 0079, Spec D6).
func TestRunChartConflictEscalateFilesGrilling(t *testing.T) {
	r := chartConflictSeams(t, nil)
	ctx := &publishingCtx{stubCtx: stubCtx{&stubHarness{out: escalateOut}}}
	if err := (Nami{}).Run(ctx, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	gs := grillingsOfChart(t)
	if len(gs) != 1 {
		t.Fatalf("grillings = %v, want exactly one", gs)
	}
	g := r.f.Bead(gs[0].ID)
	if g.Title != "Which Chart-conflict definition stands?" || g.Parent != "ws-chart" || g.Status != "deferred" ||
		!slices.Contains(g.Labels, "drafted-by:ws-cf") || !slices.Contains(g.Labels, "kind:grilling") {
		t.Errorf("grilling = %+v, want a deferred Draft child of the Chart drafted-by ws-cf", g)
	}
	if !slices.Equal(g.DiscoveredFrom, []string{"ws-cf"}) {
		t.Errorf("grilling born discovered-from %q, want ws-cf (FR4)", g.DiscoveredFrom)
	}
	if bare := promptguard.BareADRCitations(g.Description); len(bare) > 0 {
		t.Errorf("grilling body cites %q by bare number: %q", bare, g.Description)
	}
	if body := g.Description; !strings.HasPrefix(body, "Blocks: ws-cf\nVariant: rebase-conflict") ||
		!strings.Contains(body, "Chart: b") || !strings.Contains(body, "under the same number") ||
		strings.Contains(body, "Escalate:") || strings.Contains(body, "contradictory.") {
		t.Errorf("grilling body must be the Blocks: payload alone, got %q", body)
	}
	if ctx.edges != 1 {
		t.Errorf("handed %d edges to the publish, want conflict blocks→grilling", ctx.edges)
	}
	if got := r.f.Bead("ws-cf"); !got.Open() || len(got.BlockedBy) != 0 {
		t.Errorf("before the publish the conflict stays open and unblocked, got %+v", got)
	}
	if len(r.checks)+len(r.restores)+len(r.integrates)+len(ctx.closes) != 0 {
		t.Errorf("Escalate: must run no check, restore, integrate or close, got %+v / %q", r, ctx.closes)
	}
}

// A gate-failed escalation publishes nothing: the effort tree is restored to the session
// start, so the backstop's integrate has no rebase or doc commit to move the Chart
// branch with (ADR 0443 §12). Other variants keep their finished-rebase progress.
func TestRunChartConflictEscalateOnGateFailedRestoresTheSessionStart(t *testing.T) {
	r := chartConflictSeams(t, nil)
	r.f.Seed(bdtest.Claimed(bd.Bead{ID: "ws-cf", Kind: contract.KindChartConflict, Status: "open", Parent: "ws-chart",
		Description: GateFailedChartConflictBody("ws-chart", "b4se", "t1p", "")}))
	if err := (Nami{}).Run(stubCtx{&stubHarness{out: escalateOut}}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(r.restores) != 1 || r.restores[0] != "startsha" {
		t.Errorf("restores = %v, want one to the session start", r.restores)
	}
	if gs := grillingsOfChart(t); len(gs) != 1 {
		t.Errorf("grillings = %v, want the escalation still filed", gs)
	}
	if len(r.checks)+len(r.integrates) != 0 {
		t.Errorf("checks %v integrates %v: Escalate: runs neither", r.checks, r.integrates)
	}
}

// Without a Publisher the escalation publishes itself: the grilling opens and the
// conflict, still open, now waits on it.
func TestRunChartConflictEscalatePublishes(t *testing.T) {
	r := chartConflictSeams(t, nil)
	if err := (Nami{}).Run(stubCtx{&stubHarness{out: escalateOut}}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	gs := grillingsOfChart(t)
	if len(gs) != 1 {
		t.Fatalf("grillings = %v, want exactly one", gs)
	}
	g := r.f.Bead(gs[0].ID)
	if g.Status != "open" || slices.Contains(g.Labels, "drafted-by:ws-cf") {
		t.Errorf("published grilling = %s %v, want open and no longer a Draft", g.Status, g.Labels)
	}
	rows, err := r.f.Edges("ws-cf", bd.Down, "blocks")
	if err != nil || len(rows) != 1 || rows[0].Bead.ID != g.ID {
		t.Errorf("conflict blocks edges = %v (%v), want just the grilling", rows, err)
	}
	if !r.f.Bead("ws-cf").Open() {
		t.Error("an escalation must not close the conflict")
	}
}

// A re-run while an open grilling blocker stands files nothing and returns nil,
// so escalations never stack.
func TestRunChartConflictEscalateWithOpenGrillingFilesNothing(t *testing.T) {
	r := chartConflictSeams(t, nil)
	r.f.Seed(bd.Bead{ID: "ws-old", Kind: contract.KindGrilling, Status: "open"})
	if err := r.f.AddEdge("ws-cf", "ws-old", "blocks"); err != nil {
		t.Fatal(err)
	}
	ctx := &publishingCtx{stubCtx: stubCtx{&stubHarness{out: escalateOut}}}
	if err := (Nami{}).Run(ctx, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if n := len(grillingsOfChart(t)); n != 0 || ctx.edges != 0 {
		t.Errorf("an open grilling blocker must file nothing, got %d grillings, %d edges", n, ctx.edges)
	}
}

// A closed grilling still holding its blocks edge does not stop a fresh escalation: the
// new grilling is filed and only its own edge is handed over (one failing batch line
// rolls the whole publish back).
func TestRunChartConflictEscalateHeldEdge(t *testing.T) {
	r := chartConflictSeams(t, nil)
	r.f.Seed(bd.Bead{ID: "ws-old", Kind: contract.KindGrilling, Status: "closed"})
	if err := r.f.AddEdge("ws-cf", "ws-old", "blocks"); err != nil {
		t.Fatal(err)
	}
	if err := (Nami{}).Run(stubCtx{&stubHarness{out: escalateOut}}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	gs := grillingsOfChart(t)
	rows, err := r.f.Edges("ws-cf", bd.Down, "blocks")
	if err != nil || len(gs) != 1 || len(rows) != 2 {
		t.Errorf("want the Draft filed and blocks edges to the old and new grilling, got %d grillings, edges %v (%v)", len(gs), rows, err)
	}
}

// With the conflict unclaimed the fake refuses the grilling spawn, and nothing is filed.
func TestRunChartConflictEscalateRefusedWithTheClaimUnheld(t *testing.T) {
	rec := &faultT{TB: t}
	chartConflictGit(t, nil)
	f := bdtest.New(rec, bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Status: "open"}, openChartConflict())
	err := (Nami{}).Run(stubCtx{&stubHarness{out: escalateOut}}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict})
	if err == nil || len(rec.errs) != 1 || !strings.Contains(rec.errs[0], "ADR 0070 violation") {
		t.Errorf("err %v violations %v, want the spawn refused", err, rec.errs)
	}
	if n := len(grillingsOfChart(t)); n != 0 || !f.Bead("ws-cf").Open() {
		t.Errorf("a refused spawn files nothing, got %d grillings", n)
	}
}

// A failing read of the conflict is the effort's error: no session runs.
func TestRunChartConflictShowFailureErrors(t *testing.T) {
	r := chartConflictSeams(t, nil)
	boom := errors.New("dolt down")
	r.f.FailOn("Show", "ws-cf", boom)
	h := &stubHarness{out: "Resolved: x"}
	if err := (Nami{}).Run(stubCtx{h}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict}); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the read failure", err)
	}
	if h.runInv.BeadID != "" {
		t.Error("no session may run when the conflict cannot be read")
	}
}

// A body with no readable base pin fails loudly, before any session runs.
func TestRunChartConflictMissingBaseErrors(t *testing.T) {
	r := chartConflictSeams(t, nil)
	r.f.Mutate("ws-cf", func(b *bd.Bead) { b.Description = "branch: chart/ws-chart\nvariant: rebase-conflict" })
	h := &stubHarness{out: "Resolved: x"}
	if err := (Nami{}).Run(stubCtx{h}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict}); err == nil {
		t.Fatal("a missing base pin must be an error")
	}
	if h.runInv.BeadID != "" {
		t.Error("no session may run against a missing base")
	}
}

// A failed post-resolve check restores the session-start tip and fails the
// effort with the check's error (naming the assertion); nothing is closed.
func TestRunChartConflictFailedCheckRestores(t *testing.T) {
	checkErr := &git.ResolveCheckFailed{Assertion: 3, Reason: "mainline-only paths changed", Paths: []string{"GLOSSARY.md"}}
	r := chartConflictSeams(t, checkErr)
	err := (Nami{}).Run(stubCtx{&stubHarness{out: "Resolved: done"}}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict})
	var failed *git.ResolveCheckFailed
	if !errors.As(err, &failed) || !strings.Contains(err.Error(), "check 3") {
		t.Errorf("err = %v, want the check's *ResolveCheckFailed naming its assertion", err)
	}
	if len(r.restores) != 1 || r.restores[0] != "startsha" {
		t.Errorf("restores = %v, want one to the session-start tip", r.restores)
	}
	if !r.f.Bead("ws-cf").Open() {
		t.Error("a failed check must close nothing")
	}
	if len(r.integrates) != 0 {
		t.Errorf("a failed check must publish nothing onto the Chart, got %q", r.integrates)
	}
}

// A passing check whose integrate exits 1 (transient) fails the effort naming
// the exit; one exiting 2 (a replay conflict, a held or landed Chart) returns nil
// for the backstop's re-run to pause it integrate-conflict (ADR 0102 §6). Neither
// closes.
func TestRunChartConflictFailedIntegrateClosesNothing(t *testing.T) {
	for rc, wantErr := range map[int]bool{1: true, 2: false} {
		r := chartConflictSeams(t, nil)
		r.integrateRC = rc
		err := (Nami{}).Run(stubCtx{&stubHarness{out: "Resolved: done"}}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict})
		if (err != nil) != wantErr || (wantErr && !strings.Contains(err.Error(), "exited 1")) {
			t.Errorf("exit %d: err = %v, want error %v naming the exit", rc, err, wantErr)
		}
		if !r.f.Bead("ws-cf").Open() {
			t.Errorf("exit %d: a failed integrate must close nothing", rc)
		}
	}
}

// The chart-conflict agent rewrites on its effort branch but never runs mugicrew
// integrate: Go publishes the rewrite only after its post-resolve check passes.
func TestChartConflictPromptLeavesIntegrateToGo(t *testing.T) {
	p := chartConflictPrompt("mc-x")
	if !strings.Contains(p, "effort/mc-x") {
		t.Error("chart-conflict prompt must say the session works on its effort branch")
	}
	if strings.Contains(p, "run `mugicrew integrate`") || strings.Contains(p, "re-run `mugicrew integrate`") {
		t.Error("the chart-conflict agent must not integrate: Go does, after its check")
	}
}

// Spec mc-r832 D6–D7 (FR 2, 11–13): launching a Survey opens Nami's charting
// session anchored on the Survey. The prompt claims and drafts as the Survey, but
// parents, appends to, links and pushes back on its parent Chart; hand-back and
// reject close the Chart with --force (the open Survey is still its child).
func TestLaunchSurveyRendersChartingPromptWithBothIDs(t *testing.T) {
	bdtest.New(t, bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Status: "open", Container: true},
		bd.Bead{ID: "ws-srv", Kind: contract.KindSurvey, Status: "open", Parent: "ws-chart"})
	h := &stubHarness{}
	if _, err := (Nami{}).Launch(stubCtx{h}, contract.Bead{ID: "ws-srv", Kind: contract.KindSurvey}); err != nil {
		t.Fatalf("Launch Survey: %v", err)
	}
	got := strings.Join(strings.Fields(h.inv.Prompt), " ")
	if h.inv.BeadID != "ws-srv" {
		t.Errorf("Invocation anchored on %q, want the Survey", h.inv.BeadID)
	}
	for _, want := range []string{
		"Survey: ws-srv (your bead — read it with: bd show ws-srv)",
		"Chart: ws-chart (its parent — read it with: bd show ws-chart)",
		"bd update ws-srv --claim",
		"-l kind:<grilling|research|prototype>,drafted-by:ws-srv",
		"--parent ws-chart --no-inherit-labels --deps discovered-from:ws-srv",
		"signal-filing.md",
		"mugicrew signal offshoot --from ws-srv --drafted-by ws-srv",
		"--order none",
		`bd close ws-chart --force --reason "handed back:`,
		`bd close ws-chart --force --reason "rejected: <why>"`,
		"mugicrew duplicate ws-chart <original-id>",
		"never a prefix of its own",
		"mugicrew chart drop ws-chart Destination",
		"mugicrew chart append ws-chart Destination",
		"mugicrew errand new --drafted-by ws-srv --after ws-chart",
		"mugicrew chart finish ws-chart --survey ws-srv",
		`bd update ws-srv --notes "<decisions>"`,
		`mugicrew chart append ws-chart Decisions-so-far "<gist> (ws-srv)"`,
		"keep the Chart with its fog seeded, finish it in place, hand it back, reject it, or mark it a duplicate",
		"handed back",
		"still no fog?",
		strings.Join(strings.Fields(contract.DraftInstruction("ws-srv")), " "),
	} {
		if !strings.Contains(got, want) {
			t.Errorf("charting prompt missing %q:\n%s", want, h.inv.Prompt)
		}
	}
	for _, gone := range []string{
		"bd update ws-chart --claim", "drafted-by:ws-chart", "--parent ws-srv",
		"discovered-from ws-chart", "--from ws-chart", "bd close ws-srv", "Signal under triage", "mugicrew reconcile", "FAST LANE",
		"so Luffy fast-lanes the new Signal", "Spawn at least one defog bead", "bd supersede",
	} {
		if strings.Contains(got, gone) {
			t.Errorf("charting prompt carries %q", gone)
		}
	}
}

// Spec mc-r832 D6 (FR 3): a Chart is a container, so launching one is refused
// like any other; a Survey with no parent Chart, or an unreadable one, errors.
func TestLaunchRefusesChart(t *testing.T) {
	if _, err := (Nami{}).Launch(stubCtx{&stubHarness{}}, contract.Bead{ID: "ws-chart", Kind: contract.KindChart}); err == nil {
		t.Error("Launch of a Chart must error")
	}
	for name, seed := range map[string]func(*bdtest.Fake){
		"no parent":  func(*bdtest.Fake) {},
		"read fails": func(f *bdtest.Fake) { f.FailOn("Show", "ws-srv", errors.New("bd: locked")) },
	} {
		seed(bdtest.New(t, bd.Bead{ID: "ws-srv", Kind: contract.KindSurvey, Status: "open"}))
		if _, err := (Nami{}).Launch(stubCtx{&stubHarness{}}, contract.Bead{ID: "ws-srv", Kind: contract.KindSurvey}); err == nil {
			t.Errorf("%s: Launch of the Survey must error", name)
		}
	}
}

// Spec mc-oeibm (FR 1–7), mc-65hpp FR 19–20: promote-or-stamp reads only the
// closed defog children and skips the Survey, Landings (obsoleted ones too) and
// chart-conflicts.
func TestJudgeReadsOnlyClosedDefogChildren(t *testing.T) {
	k := func(kind contract.Kind) string { return "kind:" + string(kind) }
	read := k(contract.KindGrilling) + ", " + k(contract.KindResearch) + " and " + k(contract.KindPrototype) + " children"
	flat := strings.Join(strings.Fields(promoteOrStampPrompt("mc-x")), " ")
	for _, want := range []string{
		"Read only the closed " + read,
		"skip every other child",
		k(contract.KindSurvey) + " child",
		k(contract.KindLanding) + " children, including obsoleted ones",
		k(contract.KindChartConflict) + " children",
		"None of them records a defog decision",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("promote-or-stamp prompt must contain %q:\n%s", want, flat)
		}
	}
}

// Spec mc-65hpp FR 18–19: speccing reads the closed Survey's notes as a decision
// source beside the closed defog children, and still skips Landings and
// chart-conflicts.
func TestSpeccingReadsClosedSurveyNotes(t *testing.T) {
	k := func(kind contract.Kind) string { return "kind:" + string(kind) }
	flat := strings.Join(strings.Fields(speccingPrompt("mc-x")), " ")
	for _, want := range []string{
		"closed " + k(contract.KindGrilling) + ", " + k(contract.KindResearch) + " and " + k(contract.KindPrototype) + " children",
		"closed " + k(contract.KindSurvey) + " child",
		"notes",
		"skip every other child",
		k(contract.KindLanding) + " children, including obsoleted ones",
		k(contract.KindChartConflict) + " children",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("speccing prompt must contain %q:\n%s", want, flat)
		}
	}
	if strings.Contains(flat, "for example the "+k(contract.KindSurvey)+" child (the charting session)") {
		t.Errorf("speccing prompt must not skip the Survey:\n%s", flat)
	}
}

// Spec D11 row 7: the grilling session drafts its graduated fog by the grilling
// bead (the shared block, not a re-phrasing) BEFORE it closes that bead, so the
// close can never drain the Chart ahead of the fog it graduates.
func TestGrillingPromptDraftsFogBeforeClose(t *testing.T) {
	got := grillingPrompt("ws-grl")
	if !strings.Contains(got, contract.DraftInstruction("ws-grl")) {
		t.Errorf("grilling prompt must embed contract.DraftInstruction(grilling):\n%s", got)
	}
	draft := strings.Index(got, "-s deferred -l kind:<grilling|research|prototype>,drafted-by:ws-grl")
	closeAt := strings.Index(got, "bd close ws-grl")
	if draft < 0 || closeAt < 0 || draft > closeAt {
		t.Errorf("grilling prompt must create the fog Drafts (at %d) before the close (at %d):\n%s", draft, closeAt, got)
	}
}

// Spec D9: the defog prompts that tend the Chart body do it one line at
// a time through the locked verb, never a whole-description bd update.
func TestDefogPromptsTendChartThroughVerb(t *testing.T) {
	for name, got := range map[string]string{"charting": chartingPrompt("mc-srv", "mc-x"), "grilling": grillingPrompt("mc-x"), "research": researchPrompt("mc-x")} {
		if !strings.Contains(got, "mugicrew chart append") || strings.Contains(got, "bd update <chartID>") {
			t.Errorf("%s prompt must tend the Chart through mugicrew chart append:\n%s", name, got)
		}
	}
}

// The TUI claims a grilling bead on launch (Spec FR13), so the prompt
// never tells the session to claim it again.
func TestGrillingPromptDoesNotClaim(t *testing.T) {
	if got := grillingPrompt("ws-grl"); strings.Contains(got, "--claim") || !strings.Contains(got, "skipping its Claim step") {
		t.Errorf("grilling prompt must skip the claim:\n%s", got)
	}
}

// Spec D6 over the HITL charting and grilling prompts as rendered: no
// skill call, no ADR citation, every crew-doc reference resolves, and the docs
// each session runs on are named.
func TestChartingGrillingPromptsSkillFree(t *testing.T) {
	for name, c := range map[string]struct {
		got  string
		docs []string
	}{
		"charting": {chartingPrompt("mc-srv", "mc-x"), []string{"grilling.md", "domain-modeling.md", "chart-body.md"}},
		"grilling": {grillingPrompt("mc-x"), []string{"grilling.md", "domain-modeling.md", "defog-session.md"}},
	} {
		promptguard.Check(t, name, c.got)
		refs := promptguard.CrewDocRefs(c.got)
		for _, d := range c.docs {
			if !slices.Contains(refs, d) {
				t.Errorf("%s prompt reads no crew doc %s (refs %q)", name, d, refs)
			}
		}
	}
}

// Spec D6 over the four AFK nami prompts as rendered: no
// skill call, no ADR citation, every crew-doc reference resolves, and each reads
// the docs it runs on; research keeps its discipline inline and reads none.
func TestAFKPromptsSkillFree(t *testing.T) {
	for name, c := range map[string]struct {
		got  string
		docs []string
	}{
		"speccing":         {speccingPrompt("mc-x"), []string{"spec-template.md", "chart-body.md"}},
		"promote-or-stamp": {promoteOrStampPrompt("mc-x"), []string{"chart-body.md"}},
		"research":         {researchPrompt("mc-x"), nil},
		"chart-conflict":   {chartConflictPrompt("mc-x"), []string{"sequence-renumber.md"}},
	} {
		promptguard.Check(t, name, c.got)
		refs := promptguard.CrewDocRefs(c.got)
		for _, d := range c.docs {
			if !slices.Contains(refs, d) {
				t.Errorf("%s prompt reads no crew doc %s (refs %q)", name, d, refs)
			}
		}
	}
}

// Spec FR 1-4, 6, 11, 12: every rendered Nami prompt dictates only
// Conventional-Commits types and states the rule wherever it tells Nami to
// commit; prompts that commit nothing pass unchanged.
func TestNamiPromptsConventionalCommits(t *testing.T) {
	for name, got := range map[string]string{
		"charting":         chartingPrompt("mc-srv", "mc-x"),
		"grilling":         grillingPrompt("mc-x"),
		"grilling-source":  sourceGrillingPrompt("mc-x"),
		"speccing":         speccingPrompt("mc-x"),
		"promote-or-stamp": promoteOrStampPrompt("mc-x"),
		"research":         researchPrompt("mc-x"),
		"chart-conflict":   chartConflictPrompt("mc-x"),
	} {
		if v := promptguard.CommitRuleViolations(got); len(v) > 0 {
			t.Errorf("%s prompt breaks the conventional-commit rule: %q", name, v)
		}
	}
}

// Spec D6.5 / FR 35: promote-or-stamp splices the stamp label from
// contract.LabelDefogged, so it can't drift from the loop's dispatch gate.
func TestPromoteOrStampSplicesLabelDefogged(t *testing.T) {
	if strings.Contains(promoteOrStampTmpl, "chart:defogged") {
		t.Error("promote-or-stamp template must not write chart:defogged as a literal")
	}
	if !strings.Contains(promoteOrStampPrompt("mc-x"), "bd update mc-x --add-label "+contract.LabelDefogged) {
		t.Error("promote-or-stamp prompt must carry contract.LabelDefogged in its stamp command")
	}
}

func TestReconcileUnknownKindErrors(t *testing.T) {
	if err := (Nami{}).Reconcile(nil, bd.Bead{ID: "s", Kind: contract.Kind("spec")}); err == nil {
		t.Error("reconcile of a kind with no handler must error")
	}
}

// TestPromptsRender guards the go:embed'd prompt templates: a broken embed path
// or a stray literal % (which fmt.Sprintf turns into %!(...)) fails here.
func TestPromptsRender(t *testing.T) {
	for _, got := range []string{chartingPrompt("mc-srv", "mc-x"), grillingPrompt("mc-x"), chartConflictPrompt("mc-x"), speccingPrompt("mc-x"), promoteOrStampPrompt("mc-x")} {
		if !strings.Contains(got, "mc-x") || strings.Contains(got, "%!") {
			t.Fatalf("bad prompt render: %q", got)
		}
	}
}

// The speccing prompt (forked from to-spec): it embeds and formats the
// chart id in, and pins the fork specifics an edit must not silently drop — read
// the Chart body + closed defog beads + prototype side-refs, author the existing
// Spec bead via bd update (no new bead, no triage label), and carry all seven
// template sections in the Spec template order.
func TestSpeccingPromptCarriesForkSpecifics(t *testing.T) {
	p := speccingPrompt("mc-x")
	// The prototype side-ref path must format the chart id in (per-chart artifact).
	for _, want := range []string{
		"refs/mugicrew/prototypes/mc-x",                // prototype side-refs, per chart
		"bd dep list mc-x --direction=up",              // gather the closed defog children (dependents), not the upstream dep
		"defog bead",                                   // read every closed defog bead
		`bd update <specID> --title "<what is built>"`, // author into the existing bead, retitled...
		"No kind prefix",
		"do NOT create a bead", // ...not a new one
		"triage label",         // and no triage label
	} {
		if !strings.Contains(p, want) {
			t.Errorf("speccing prompt missing fork specific %q", want)
		}
	}
	// The seven sections moved to the one Spec template Crew doc (FR 30).
	if !slices.Contains(promptguard.CrewDocRefs(p), "spec-template.md") {
		t.Error("speccing prompt must read crew doc spec-template.md")
	}
	assertSpecSections(t, "spec-template.md", promptguard.Docs(t)["spec-template.md"])
}

// FR 43: speccing an escalated Chart reads the evidence's held Errands into
// adopted ## Errands entries.
func TestSpeccingPromptAdoptsHeldErrands(t *testing.T) {
	flat := strings.Join(strings.Fields(speccingPrompt("mc-x")), " ")
	for _, want := range []string{"held Errands", "errand: <id>", "adopted entry"} {
		if !strings.Contains(flat, want) {
			t.Errorf("speccing prompt missing %q", want)
		}
	}
}

// assertSpecSections pins all seven standard Spec template sections, in the
// template order, somewhere in p.
// Spec D5: the template's optional ## Errands section follows Further
// Notes, leaving the seven sections and their order unchanged.
func TestSpecTemplateOptionalErrandsAfterFurtherNotes(t *testing.T) {
	doc := promptguard.Docs(t)["spec-template.md"]
	assertSpecSections(t, "spec-template.md", doc)
	i, j := strings.Index(doc, "## Further Notes"), strings.Index(doc, "## Errands")
	if j < 0 || j < i {
		t.Fatalf("spec-template.md: ## Errands must follow ## Further Notes")
	}
	tasks := doc[j:]
	for _, want := range []string{"optional", "errand-body.md", "after: land", "before: land", "after: <Errand title>", "errand: <id>", "no Steps body", "files nothing"} {
		if !strings.Contains(tasks, want) {
			t.Errorf("spec-template.md ## Errands missing %q", want)
		}
	}
}

// Spec decision C (FR14–FR17): charting, grilling and promote-or-stamp file a
// Errand through mugicrew errand new, ordered after the Chart, never a Chart child.
func TestChartSessionsFileErrandThroughErrandNew(t *testing.T) {
	for name, c := range map[string]struct{ p, drafter, chart string }{
		"charting":         {chartingPrompt("mc-srv", "mc-x"), "mc-srv", "mc-x"},
		"grilling":         {grillingPrompt("mc-x"), "mc-x", "<chartID>"},
		"promote-or-stamp": {promoteOrStampPrompt("mc-x"), "mc-x", "mc-x"},
	} {
		flat := strings.Join(strings.Fields(c.p), " ")
		for _, want := range []string{"mugicrew errand new --drafted-by " + c.drafter + " --after " + c.chart, "never a Chart child", "Carry copies"} {
			if !strings.Contains(flat, want) {
				t.Errorf("%s prompt missing %q", name, want)
			}
		}
		for _, bad := range []string{"free-standing", "-l kind:errand,", "bd dep add <errand>"} {
			if strings.Contains(flat, bad) {
				t.Errorf("%s prompt still carries %q", name, bad)
			}
		}
	}
}

// Spec mc-3cnhf.70 FR1, FR2, FR7, FR8, FR10: the charting and grilling creates are born
// discovered-from the session bead and gate in the same create; promote-or-stamp's
// drafter is the Chart (already the parent), so its create carries no discovered-from.
func TestDefogCreatesCarryDiscoveredFrom(t *testing.T) {
	for name, c := range map[string]struct{ p, id string }{
		"charting": {chartingPrompt("mc-srv", "mc-x"), "mc-srv"},
		"grilling": {grillingPrompt("mc-g"), "mc-g"},
	} {
		flat := strings.Join(strings.Fields(c.p), " ")
		for _, want := range []string{"--deps discovered-from:" + c.id + " --title", "blocked-by:<blocking-bead>"} {
			if !strings.Contains(flat, want) {
				t.Errorf("%s prompt missing %q", name, want)
			}
		}
		if strings.Contains(flat, "bd dep add") {
			t.Errorf("%s prompt still prescribes bd dep add", name)
		}
	}
	if p := promoteOrStampPrompt("mc-x"); strings.Contains(p, "discovered-from") {
		t.Errorf("promote-or-stamp prompt must carry no discovered-from:\n%s", p)
	}
}

func assertSpecSections(t *testing.T, what, p string) {
	t.Helper()
	sections := []string{
		"## Problem Statement",
		"## Solution",
		"## Functional Requirements",
		"## Build-sliceable Implementation Decisions",
		"## Testing Decisions",
		"## Out of Scope",
		"## Further Notes",
	}
	last := 0
	for _, s := range sections {
		i := strings.Index(p, s)
		if i < 0 {
			t.Errorf("%s missing section %q", what, s)
			continue
		}
		if i < last {
			t.Errorf("%s: section %q is out of ws-plx order", what, s)
		}
		last = i
	}
}

// The promote-or-stamp judge prompt (ADR 0021/0022): it embeds the Chart
// id and the shared section names, and pins the judge contract an edit must not
// silently drop — the closed-children-required input, the never-derive-from-0-open
// rule, the three actions, the mandatory spawn flags, and the verbatim output block.
func TestPromoteOrStampPromptCarriesJudgeContract(t *testing.T) {
	p := promoteOrStampPrompt("mc-x")
	if !strings.Contains(p, wayfinderMapFields) {
		t.Errorf("prompt must name the shared Chart-body sections, got %q", p)
	}
	for _, want := range []string{
		"mc-x",                            // anchored to the Chart
		"bd dep list mc-x --direction=up", // gather the closed children (dependents) itself
		"closed children",                 // ...required, authoritative input (ADR 0022)
		"advisory",                        // Decisions-so-far is advisory only
		"NEVER derived from",              // the one rule: not from 0 open children
		"PROMOTE",                         // the three actions
		"STAMP",
		"ESCALATE",
		"bd update mc-x --add-label chart:defogged", // the stamp command
		"--parent mc-x", // spawn flags
		"--no-inherit-labels",
		contract.DraftInstruction("mc-x"),      // promoted children are Drafts by the Chart (FR 26)
		"DECISION: PROMOTE | STAMP | ESCALATE", // the output contract, verbatim
		"CONFIDENCE:",
		"PROMOTE_BEADS:",
		"REASONING:",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("promote-or-stamp prompt missing %q", want)
		}
	}
}

// recordingHarness is the fake contract.Harness the reconcileChart tests dispatch
// through: it records every AFK invocation, can be made to
// fail, and — like the real speccing session — flips `authored` on a successful Run
// so the stubbed showBead can report the Spec body as written. No live Claude Code.
type recordingHarness struct {
	invs     []contract.Invocation
	err      error // non-nil → the speccing session failed
	authored *bool // set true on a successful Run to mimic the session writing the body
}

func (h *recordingHarness) Run(_ contract.Ctx, inv contract.Invocation) (contract.Result, error) {
	h.invs = append(h.invs, inv)
	if h.err != nil {
		return contract.Result{}, h.err
	}
	if h.authored != nil {
		*h.authored = true
	}
	return contract.Result{}, nil
}
func (h *recordingHarness) LaunchCommand(contract.Invocation) (contract.LaunchCommand, error) {
	return nil, nil
}

func (h *recordingHarness) ResumeCommand(string, bool) (contract.AgentCommand, error) {
	return contract.AgentCommand{}, nil
}

func defoggedChart(status string) bd.Bead {
	return bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Status: status, Labels: []string{contract.LabelDefogged}}
}

// TestMain keeps stderr quiet (slog's default handler); use eventlogtest.Capture
// to assert events.
func TestMain(m *testing.M) {
	eventlogtest.Discard()
	effortRefs = func() (*git.EffortSet, error) { return git.NewEffortSet(), nil }
	cleanup := gittest.EnterScratchRepo("nami-test-*")
	code := m.Run()
	cleanup()
	os.Exit(code)
}

// The AFK arm's pin reader (Spec FR 36–38): a new body yields base and tip; a
// legacy body (lowercase base:, no Tip:) yields its base, an empty tip and a
// check-3-skipped warning; a body with no base is an error, not a guess.
func TestChartConflictPins(t *testing.T) {
	evs := eventlogtest.Capture(t)
	base, tip, err := chartConflictPins(bd.Bead{ID: "mc-n", Description: ChartConflictBody("mc-x", "b4se", "t1p", ConflictRebase, nil)})
	if err != nil || base != "b4se" || tip != "t1p" || len(*evs) != 0 {
		t.Errorf("new body = (%q, %q, %v) events %+v; want (b4se, t1p, nil), no events", base, tip, err, *evs)
	}
	legacy := "Chart-land conflict. Launch this bead.\n\nbranch: chart/mc-x\nbase: 01dbase\nvariant: rebase-conflict"
	base, tip, err = chartConflictPins(bd.Bead{ID: "mc-l", Description: legacy})
	if err != nil || base != "01dbase" || tip != "" {
		t.Errorf("legacy body = (%q, %q, %v), want (01dbase, \"\", nil)", base, tip, err)
	}
	if len(*evs) != 1 || (*evs)[0].Level != slog.LevelWarn || (*evs)[0].Attrs["bead"] != "mc-l" {
		t.Errorf("events = %+v, want one warning on mc-l", *evs)
	}
	if _, _, err := chartConflictPins(bd.Bead{ID: "mc-z", Description: "branch: chart/mc-x\nvariant: rebase-conflict"}); err == nil {
		t.Error("a body with no base pin must be an error")
	}
}

// Spec FR 56, D14: Nami's committing sessions (research, grilling on the
// defog-session skeleton, the Chart's promote-or-stamp) work on their own effort
// branch and name mugicrew integrate before any bd close. Chart-conflict's
// integrate is Go's, after its post-resolve check (TestChartConflictPromptLeavesIntegrateToGo).
func TestCommittingPromptsIntegrateEffortBranch(t *testing.T) {
	for name, got := range map[string]string{
		"research":         researchPrompt("mc-x"),
		"grilling":         grillingPrompt("mc-x"),
		"promote-or-stamp": promoteOrStampPrompt("mc-x"),
		"defog-session.md": promptguard.Docs(t)["defog-session.md"],
	} {
		if !promptguard.IntegratesBeforeClose(got) {
			t.Errorf("%s must name mugicrew integrate before bd close", name)
		}
		if !strings.Contains(got, "effort/") {
			t.Errorf("%s must say the session works on its effort branch", name)
		}
	}
}

// swap points a package seam at v for the rest of the test.
func swap[T any](t *testing.T, seam *T, v T) {
	old := *seam
	t.Cleanup(func() { *seam = old })
	*seam = v
}

func TestSpecSuccessorCopiesTheChartsContext(t *testing.T) {
	s := specSuccessor(bd.Bead{ID: "c", Labels: []string{"kind:chart", "context:apps-x"}})
	if s.Context != "apps-x" {
		t.Errorf("Spec Context = %q, want apps-x", s.Context)
	}
	if s := specSuccessor(bd.Bead{ID: "c", Labels: []string{"context:apps-x", "repo:vendor/x"}}); s.Repo != "vendor/x" {
		t.Errorf("Spec Repo = %q, want vendor/x", s.Repo)
	}
}

// Grilling's focus line comes from its parent Chart; a no-context Workspace never reads it.
func TestLaunchGrillingFocus(t *testing.T) {
	launch := func(label string, noShow bool) string {
		f := bdtest.New(t, bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Status: "open", Labels: []string{label}},
			bd.Bead{ID: "ws-grl", Kind: contract.KindGrilling, Status: "open", Parent: "ws-chart"})
		h := &stubHarness{}
		if _, err := (Nami{}).Launch(stubCtx{h}, contract.Bead{ID: "ws-grl", Kind: contract.KindGrilling}); err != nil {
			t.Fatal(err)
		}
		if noShow && slices.Contains(f.Calls(), "Show ws-chart") { // the grilling's own body read is the Source: probe
			t.Error("bd show of a container on a no-context Workspace")
		}
		return h.inv.Prompt
	}
	repo := func(cfg string) {
		d := t.TempDir()
		exec.Command("git", "init", "-q", d).Run()
		os.MkdirAll(d+"/.mugicrew", 0o755)
		os.WriteFile(d+"/.mugicrew/config.toml", []byte(cfg), 0o644)
		t.Chdir(d)
	}
	repo("")
	plain := launch("context:a", true)
	repo("[context.a]\npath = \"apps/a\"\n")
	if got := launch("kind:chart", false); got != plain {
		t.Error("unlabelled container changed the prompt")
	}
	if got := launch("context:a", false); got != plain+"\n\n"+contexts.FocusLine(map[string]string{"a": "apps/a"}, bd.Bead{Labels: []string{"context:a"}}) {
		t.Errorf("labelled prompt is not old + focus line")
	}
}

// ADR 0157: every Nami prompt that gains a focus line is the old render with no
// [context] table, still the old render under an unlabelled container, and the old
// render plus exactly the focus line under a labelled one. With no table, no
// container is read through the bd show seam.
func TestNamiFocusLineByteIdentity(t *testing.T) {
	chartBead := func(label string, defogged bool) bd.Bead {
		c := bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Status: "open", Description: "Destination: ship it", Labels: []string{label}}
		if defogged {
			c.Labels = append(c.Labels, contract.LabelDefogged)
		}
		return c
	}
	// noRead fails when a no-context Workspace read the container through bd show.
	noRead := func(t *testing.T, f *bdtest.Fake, noShow bool, what string) {
		t.Helper()
		if noShow && slices.Contains(f.Calls(), "Show ws-chart") {
			t.Errorf("bd show for %s on a no-context Workspace", what)
		}
	}
	runs := map[string]func(label string, noShow bool) string{
		"speccing": func(label string, noShow bool) string {
			chart := chartBead(label, true)
			f := chartGraph(t, chart)
			h := &authoringHarness{f: f}
			if err := reconcileChart(stubCtx{h}, chart); err != nil {
				t.Fatal(err)
			}
			return h.invs[0].Prompt
		},
		"promote-or-stamp": func(label string, noShow bool) string {
			h := &recordingHarness{}
			chart := chartBead(label, false)
			f := chartGraph(t, chart)
			if err := reconcileChart(stubCtx{h}, chart); err != nil {
				t.Fatal(err)
			}
			noRead(t, f, noShow, "a container")
			return h.invs[0].Prompt
		},
		"charting": func(label string, noShow bool) string {
			f := bdtest.New(t, chartBead(label, false), bd.Bead{ID: "ws-survey", Kind: contract.KindSurvey, Status: "open", Parent: "ws-chart"})
			h := &stubHarness{}
			if _, err := (Nami{}).Launch(stubCtx{h}, contract.Bead{ID: "ws-survey", Kind: contract.KindSurvey}); err != nil {
				t.Fatal(err)
			}
			noRead(t, f, noShow, "a container")
			return h.inv.Prompt
		},
		"research": func(label string, noShow bool) string {
			f := bdtest.New(t, bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Labels: []string{label}},
				bd.Bead{ID: "ws-leaf", Kind: contract.KindResearch, Status: "open", Parent: "ws-chart"})
			h := &stubHarness{}
			h.onRun = func() { // the session reads no container on a no-context Workspace; then it closes the bead
				if noShow && slices.ContainsFunc(f.Calls(), func(c string) bool { return strings.HasPrefix(c, "Show ") }) {
					t.Errorf("bd show on a no-context Workspace: %q", f.Calls())
				}
				f.Mutate("ws-leaf", func(b *bd.Bead) { b.Status = "closed" })
			}
			if err := (Nami{}).Run(stubCtx{h}, contract.Bead{ID: "ws-leaf", Kind: contract.KindResearch}); err != nil {
				t.Fatal(err)
			}
			return h.runInv.Prompt
		},
		"chart-conflict": func(label string, noShow bool) string {
			r := chartConflictSeams(t, nil, label)
			h := &stubHarness{}
			(Nami{}).Run(stubCtx{h}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict}) // the empty Output errors; the prompt is what is under test
			if noShow && slices.Contains(r.f.Calls(), "Show ws-chart") {
				t.Errorf("bd show for a container on a no-context Workspace: %q", r.f.Calls())
			}
			return h.runInv.Prompt
		},
	}
	repo := func(cfg string) {
		d := t.TempDir()
		exec.Command("git", "init", "-q", d).Run()
		os.MkdirAll(d+"/.mugicrew", 0o755)
		os.WriteFile(d+"/.mugicrew/config.toml", []byte(cfg), 0o644)
		t.Chdir(d)
	}
	focus := "\n\n" + contexts.FocusLine(map[string]string{"a": "apps/a"}, bd.Bead{Labels: []string{"context:a"}})
	for name, run := range runs {
		repo("")
		plain := run("context:a", true)
		repo("[context.a]\npath = \"apps/a\"\n")
		if got := run("kind:chart", false); got != plain {
			t.Errorf("%s: unlabelled container changed the prompt", name)
		}
		if got := run("context:a", false); got != plain+focus {
			t.Errorf("%s: labelled prompt is not old + focus line", name)
		}
	}
}

// A nested Chart's conflict resolves in the child: the session-start head, the
// post-resolve check and the restore all act on the child repo, against the pinned
// base (Spec FR 30). A no-context Workspace reads nothing about the Chart.
func TestRunChartConflictActsOnTheNestedChild(t *testing.T) {
	for _, nested := range []bool{true, false} {
		var checkedIn, restoredIn []git.Repo
		var kid string
		if nested {
			_, kid = contextstest.Workspace(t)
		} else {
			t.Chdir(t.TempDir())
		}
		checkErr := &git.ResolveCheckFailed{Assertion: 2, Reason: "ADR-number clash"}
		r := chartConflictSeams(t, checkErr, contextstest.Label)
		swap(t, &checkResolved, func(r git.Repo, base, tip string) error { checkedIn = append(checkedIn, r); return checkErr })
		swap(t, &restoreResolved, func(r git.Repo, start string) error { restoredIn = append(restoredIn, r); return nil })
		err := (Nami{}).Run(stubCtx{&stubHarness{out: "Resolved: done"}}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict})
		var failed *git.ResolveCheckFailed
		if !errors.As(err, &failed) {
			t.Fatalf("nested=%v: err = %v, want the child's clash", nested, err)
		}
		want := git.Repo("")
		if nested {
			want = git.Repo(kid)
		}
		if !reflect.DeepEqual(checkedIn, []git.Repo{want}) || !reflect.DeepEqual(restoredIn, []git.Repo{want}) {
			t.Errorf("nested=%v: check in %q, restore in %q, want both in %q", nested, checkedIn, restoredIn, want)
		}
		if !nested && slices.Contains(r.f.Calls(), "Show ws-chart") {
			t.Errorf("a no-context Workspace read the Chart: %q", r.f.Calls())
		}
	}
}

// The restore lands in the effort tree's child, never the human's main checkout of it.
func TestRunChartConflictRestoresInTheEffortTreeChild(t *testing.T) {
	ws, kid := contextstest.Workspace(t)
	effort := filepath.Join(t.TempDir(), "effort")
	contextstest.Git(t, ws, "worktree", "add", "-q", "-b", "effort/x", effort)
	tree := filepath.Join(effort, "kid")
	contextstest.Git(t, effort, "clone", "-q", kid, tree)
	startKid := contextstest.Git(t, tree, "rev-parse", "HEAD")
	contextstest.Git(t, kid, "commit", "-q", "--allow-empty", "-m", "human work")
	humanHead := contextstest.Git(t, kid, "rev-parse", "HEAD")
	t.Chdir(effort)

	chartConflictSeams(t, nil, contextstest.Label)
	swap(t, &checkResolved, func(git.Repo, string, string) error { return &git.ResolveCheckFailed{Assertion: 2, Reason: "x"} })
	swap(t, &restoreResolved, git.Repo.RestoreResolved)
	ctx := stubCtx{&commitHarness{stubHarness{out: "Resolved: done"}, func() {
		contextstest.Git(t, tree, "commit", "-q", "--allow-empty", "-m", "agent work")
	}}}
	if err := (Nami{}).Run(ctx, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict}); err == nil {
		t.Fatal("want the failed check")
	}
	if got := contextstest.Git(t, tree, "rev-parse", "HEAD"); got != startKid {
		t.Errorf("effort child head = %s, want restored to %s", got, startKid)
	}
	if got := contextstest.Git(t, kid, "rev-parse", "HEAD"); got != humanHead {
		t.Errorf("main checkout of the child moved to %s, want %s", got, humanHead)
	}
}

// An unusable sequences config fails the post-resolve check like any refusal: the
// session restores and the error surfaces.
func TestChartConflictUnusableSequenceConfigRestores(t *testing.T) {
	r := chartConflictSeams(t, errors.New("sequences: .mugicrew/config.toml: unusable"))
	err := (Nami{}).Run(&stubCtx{&stubHarness{out: "Resolved: done"}}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict})
	if err == nil || !strings.Contains(err.Error(), "config.toml") || len(r.restores) != 1 || len(r.integrates) != 0 {
		t.Errorf("err %v restores %v integrates %v, want the error, one restore, no integrate", err, r.restores, r.integrates)
	}
}

// commitHarness runs a side effect during the session, as the agent's commits would.
type commitHarness struct {
	stubHarness
	during func()
}

func (h *commitHarness) Run(c contract.Ctx, inv contract.Invocation) (contract.Result, error) {
	h.during()
	return h.stubHarness.Run(c, inv)
}

// A grilling whose body carries a "Source:" key line launches the Source:
// variant; a quoted "> Thread:" or no line keeps the plain prompt byte-for-byte.
func TestLaunchGrillingSourceVariant(t *testing.T) {
	for name, c := range map[string]struct {
		body    string
		variant bool
	}{
		"key line":   {"Source: !12 d1 n1\nwhy", true},
		"later line": {"intro\nSource: !12 d1 n1", true},
		"quoted":     {"> Source: !12 d1 n1", false},
		"old thread": {"Thread: abc123", false},
		"none":       {"plain question", false},
	} {
		bdtest.New(t, bd.Bead{ID: "ws-grl", Kind: contract.KindGrilling, Status: "open", Description: c.body})
		h := &stubHarness{}
		if _, err := (Nami{}).Launch(stubCtx{h}, contract.Bead{ID: "ws-grl", Kind: contract.KindGrilling}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		p := h.inv.Prompt
		if got := strings.Contains(p, "A reviewer left this on the Chart"); got != c.variant {
			t.Errorf("%s: variant=%v want %v", name, got, c.variant)
		}
		if c.variant {
			if !strings.Contains(p, contract.DraftInstruction("ws-grl")) || !strings.Contains(p, "bd close ws-grl") {
				t.Errorf("%s: variant must keep Draft instruction and close:\n%s", name, p)
			}
		} else if !strings.HasSuffix(p, grillingPrompt("ws-grl")) || strings.Contains(p, "reviewer asked") {
			t.Errorf("%s: plain prompt changed:\n%s", name, p)
		}
	}
}

func TestSourceGrillingPromptRendersCleanly(t *testing.T) {
	got := sourceGrillingPrompt("mc-y")
	if strings.Contains(got, "%!") {
		t.Errorf("stray format error in prompt:\n%s", got)
	}
	if !strings.HasPrefix(got, sourceGrillingTmpl+"\n") {
		t.Errorf("prompt lacks the Source preamble:\n%s", got)
	}
}

// Spec FR 4, 15, 31: a Source: grilling may be answered or closed as not needed
// with no edit, and its close reason is relayed whole, not as one line.
func TestSourceGrillingPromptRules(t *testing.T) {
	got := sourceGrillingPrompt("mc-y")
	for _, want := range []string{"answer it in the close reason", "Already fixed", "Edit only when a change is asked", "relayed whole"} {
		if !strings.Contains(got, want) {
			t.Errorf("source grilling prompt lacks %q", want)
		}
	}
	for _, bad := range []string{"write it, not only", "one-line reason"} {
		if strings.Contains(got, bad) {
			t.Errorf("source grilling prompt still says %q", bad)
		}
	}
}

// Spec FR 28: the chart-conflict prompt routes number-clash and the legacy
// adr-number-clash token to the one renumber section.
func TestChartConflictPromptRoutesBothClashTokens(t *testing.T) {
	got := chartConflictPrompt("mc-x")
	for _, want := range []string{"`number-clash` (legacy: `adr-number-clash`", "## Variant: number-clash (or legacy adr-number-clash)", "sequence-renumber.md"} {
		if !strings.Contains(got, want) {
			t.Errorf("chart-conflict prompt lacks %q", want)
		}
	}
}

// ADR 0262: a requested rebase is a variant of the existing conflict bodies; both
// shapes round-trip through the pins and the variant read, and Route sends them
// to Replace at Tip: like any conflict.
func TestRequestedBodiesRoundTrip(t *testing.T) {
	for name, body := range map[string]string{
		"chart":      ChartConflictBody("mc-x", "b4se", "t1p", ConflictRequested, nil),
		"checkpoint": RequestedCheckpointBody("mc-cp", "b4se", "t1p"),
	} {
		base, _ := git.ParseBase(body)
		tip, _ := git.ParseTip(body)
		if base != "b4se" || tip != "t1p" || BodyVariant(body) != ConflictRequested {
			t.Errorf("%s: base %q tip %q variant %q", name, base, tip, BodyVariant(body))
		}
		if strings.Contains(body, "clashes:") {
			t.Errorf("%s: requested body must carry no clashes:", name)
		}
	}
	if !strings.Contains(ChartConflictBody("mc-x", "b", "t", ConflictRequested, nil), "not a land conflict") {
		t.Error("chart header must name a requested rebase")
	}
	if BodyVariant("Checkpoint-land rebase conflict\nBase: b\nTip: t") != "" {
		t.Error("a body without variant: reads as none")
	}
	if RequestedChartTitle("Foo") != "Foo rebases onto main" || RequestedCheckpointTitle("mc-cp") != "Checkpoint mc-cp rebases onto main" {
		t.Error("titles")
	}
}

func TestChartConflictPromptHasRequestedArm(t *testing.T) {
	if p := chartConflictPrompt("mc-x"); !strings.Contains(p, "## Variant: requested") {
		t.Error("chart-conflict prompt lacks a requested arm")
	}
}

func TestChartConflictBodyRequestedHeaderNamesTheRebase(t *testing.T) {
	body := ChartConflictBody("mc-x", "b4se", "t1p", ConflictRequested, nil)
	if !strings.HasPrefix(body, "Requested rebase") || strings.Contains(body, "reconcileChart re-lands") {
		t.Errorf("requested body = %q, want its own header with no land-conflict text", body)
	}
}

func countEvents(evs []eventlogtest.Event, name string) int {
	return strings.Count(strings.Join(eventlogtest.Names(evs), " ")+" ", name+" ")
}

// Bead text Go renders cites each ADR with its slug, never by bare number.
func TestChartConflictAndRenumberBodiesCiteADRsWithSlug(t *testing.T) {
	clash := []string{"docs/adr/0031-a.md (rule **/docs/adr/{n:4}-*.md) (vs mainline docs/adr/0031-b.md)"}
	bodies := map[string]string{
		"rebase":    ChartConflictBody("mc-x", "b4se", "t1p", ConflictRebase, nil),
		"clash":     ChartConflictBody("mc-x", "b4se", "t1p", ConflictNumberClash, clash),
		"requested": ChartConflictBody("mc-x", "b4se", "t1p", ConflictRequested, nil),
		"renumber":  renumberBody("mc-l", "sha", []git.PostLandClash{{Added: "docs/adr/0009-b.md", Others: []string{"docs/adr/0009-a.md"}}}),
	}
	for name, body := range bodies {
		if !regexp.MustCompile(`ADR \d{4} \(`).MatchString(body) {
			t.Errorf("%s body cites no ADR with a slug:\n%s", name, body)
		}
		if bare := promptguard.BareADRCitations(body); len(bare) > 0 {
			t.Errorf("%s body cites %q by bare number:\n%s", name, bare, body)
		}
	}
}

// Every Nami prompt that runs mugicrew integrate carries the exit block spliced
// from the session exit constants (ADR 0328).
func TestPromptsCarryIntegrateExits(t *testing.T) {
	for name, got := range map[string]string{
		"research":         researchPrompt("mc-x"),
		"grilling":         grillingPrompt("mc-x"),
		"promote-or-stamp": promoteOrStampPrompt("mc-x"),
	} {
		if !strings.Contains(got, contract.IntegrateExits()) {
			t.Errorf("%s prompt lacks the integrate exit block", name)
		}
	}
}

// Spec D7: a filed grilling carries exactly one close instruction, with the
// four verdict prefixes; the plain grilling keeps its answered: line.
func TestFiledGrillingPromptCarriesVerdictClose(t *testing.T) {
	got := sourceGrillingPrompt("ws-grl")
	for _, want := range []string{`"answered: <the answer>"`, `"accepted: `, `"rejected: `, `"deferred: `, "signal-filing.md's Offshoot form"} {
		if !strings.Contains(got, want) {
			t.Errorf("filed grilling prompt must contain %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "answered: <one-line summary>") {
		t.Errorf("filed grilling prompt must not carry the plain close line:\n%s", got)
	}
	if !strings.Contains(got, contract.DraftInstruction("ws-grl")) {
		t.Errorf("Draft instruction must carry over to the Source variant:\n%s", got)
	}
	draft := strings.Index(got, "drafted-by:ws-grl")
	if closeAt := strings.Index(got, "bd close ws-grl"); draft < 0 || draft > closeAt {
		t.Errorf("fog Drafts (at %d) must precede the close (at %d)", draft, closeAt)
	}
	if plain := grillingPrompt("ws-grl"); !strings.Contains(plain, `bd close ws-grl --reason "answered: <one-line summary>"`) || strings.Contains(plain, "rejected:") {
		t.Errorf("plain grilling prompt must keep its answered: line only:\n%s", plain)
	}
}

// Spec D4, FR 17–18: a grilling an open chart-conflict blocks on launches with the
// escalation close block: answers in the notes, closed answered:, no Chart edits.
func TestLaunchEscalationGrilling(t *testing.T) {
	bdtest.New(t, bd.Bead{ID: "ws-grl", Kind: contract.KindGrilling, Status: "open", Description: "Blocks: ws-cf"},
		bd.Bead{ID: "ws-cf", Kind: contract.KindChartConflict, Status: "open", BlockedBy: []string{"ws-grl"}})
	h := &stubHarness{}
	if _, err := (Nami{}).Launch(stubCtx{h}, contract.Bead{ID: "ws-grl", Kind: contract.KindGrilling}); err != nil {
		t.Fatal(err)
	}
	p := h.inv.Prompt
	for _, want := range []string{"chart-conflict escalation", "same number as its question", "Decisions-so-far line", `bd close ws-grl --reason "answered: <one-line summary>"`, "withdraws the Chart"} {
		if !strings.Contains(p, want) {
			t.Errorf("escalation prompt lacks %q:\n%s", want, p)
		}
	}
	if strings.Count(p, "bd close ws-grl") != 1 || strings.Contains(p, "%!") {
		t.Errorf("escalation prompt must carry exactly one close and render cleanly:\n%s", p)
	}
}

// The escalation body sends the human to the launch key, not to a hand close.
func TestEscalationBodyNamesLaunchKey(t *testing.T) {
	r := chartConflictSeams(t, nil)
	if err := (Nami{}).Run(stubCtx{&stubHarness{out: escalateOut}}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict}); err != nil {
		t.Fatal(err)
	}
	body := r.f.Bead(grillingsOfChart(t)[0].ID).Description
	if !strings.Contains(body, "TUI launch key") || strings.Contains(body, "then close it.") || !strings.Contains(body, "Do not close it by hand, commit to the Chart branch or close ws-cf") {
		t.Errorf("escalation body = %q", body)
	}
}

// The chart-conflict prompt routes the human's answers through the launch door.
func TestChartConflictPromptNamesLaunchDoor(t *testing.T) {
	p := chartConflictPrompt("ws-cf")
	if !strings.Contains(p, "TUI launch key") || strings.Contains(p, "numbers and closes it") {
		t.Errorf("chart-conflict prompt escalation door:\n%s", p)
	}
}

// Spec mc-3cnhf.74 FR 22–25: the readers of closed defog children name the
// completed-reason filter, the skipped reasons and the legacy case, all from bd
// constants.
func TestDefogReadersNameCompletedReasonFilter(t *testing.T) {
	completed := bd.AnsweredReason + ", " + bd.ResearchedReason + "<…>docs/research/<slug>.md or " + bd.PrototypedReason
	skipped := bd.ObsoleteReason + ", " + bd.SupersededReason + " or " + bd.WithdrawnReason
	for name, p := range map[string]string{"speccing": speccingPrompt("mc-x"), "promote-or-stamp": promoteOrStampPrompt("mc-x")} {
		flat := strings.Join(strings.Fields(p), " ")
		for _, want := range []string{completed, "closed " + skipped + " is skipped", "any other reason is legacy"} {
			if !strings.Contains(flat, want) {
				t.Errorf("%s prompt must contain %q:\n%s", name, want, flat)
			}
		}
	}
	flat := strings.Join(strings.Fields(chartConflictPrompt("mc-x")), " ")
	for _, want := range []string{"closed with reason `" + bd.AnsweredReason + "`", "only"} {
		if !strings.Contains(flat, want) {
			t.Errorf("chart-conflict prompt must contain %q:\n%s", want, flat)
		}
	}
}

// Spec mc-3cnhf.74 FR 30: the obsolete and superseded reasons the deciding
// sessions' prompts name are the bd constants, never typed literals.
func TestDefogDecidersNameBdBuiltCloseReasons(t *testing.T) {
	for name, p := range map[string]string{"grilling": grillingPrompt("mc-x"), "charting": chartingPrompt("mc-s", "mc-c")} {
		flat := strings.Join(strings.Fields(p), " ")
		for _, want := range []string{`(closes "` + bd.ObsoleteReason + ` <id>")`, `(closes "` + bd.SupersededReason + ` <new id>")`} {
			if !strings.Contains(flat, want) {
				t.Errorf("%s prompt must contain %q:\n%s", name, want, flat)
			}
		}
	}
}

// Launching a Chart's Remnant opens Nami's walk-through over the landed Chart (ADR 0434
// point 2): the same dry-run and exits as Zoro's, never offering drop.
func TestLaunchRemnantComposesNamisSessionOverTheLandedChart(t *testing.T) {
	bdtest.New(t, bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Status: "open", Container: true},
		bd.Bead{ID: "ws-rem", Kind: contract.KindRemnant, Status: "open", Parent: "ws-chart"})
	h := &stubHarness{}
	if _, err := (Nami{}).Launch(stubCtx{h}, contract.Bead{ID: "ws-rem", Kind: contract.KindRemnant}); err != nil {
		t.Fatalf("Launch Remnant: %v", err)
	}
	if h.inv.BeadID != "ws-rem" {
		t.Errorf("Invocation anchored on %q, want the Remnant", h.inv.BeadID)
	}
	got := strings.Join(strings.Fields(h.inv.Prompt), " ")
	for _, want := range []string{
		"You are Nami", "bd update ws-rem --claim", "bd show ws-chart", "chart/ws-chart",
		"git merge-tree --write-tree --merge-base=<Tip>", "Renumber-wait variant", "respin waits",
		"mugicrew remnant ws-rem offshoot", "only on the human's yes", "Never run `drop`", "press X",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Chart Remnant prompt lacks %q", want)
		}
	}
	for _, l := range strings.Split(h.inv.Prompt, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "mugicrew remnant ws-rem drop") {
			t.Errorf("prompt runs drop: %q", l)
		}
	}
}

func TestLaunchRemnantOfNoChartErrors(t *testing.T) {
	bdtest.New(t, bd.Bead{ID: "ws-rem", Kind: contract.KindRemnant, Status: "open"})
	if _, err := (Nami{}).Launch(stubCtx{&stubHarness{}}, contract.Bead{ID: "ws-rem", Kind: contract.KindRemnant}); err == nil {
		t.Error("a Remnant of no Chart must not launch under Nami")
	}
}

// An adopted re-file carries an Adopted: leg: the research session integrates and
// closes on its pointer line, the grilling does not interview again.
func TestAdoptedLegInResearchAndGrillingPrompts(t *testing.T) {
	if p := researchPrompt("mc-r"); !strings.Contains(p, "Adopted: line") || !strings.Contains(p, "the existing doc is your own") || !strings.Contains(p, "Do not redo the research") {
		t.Errorf("research prompt lacks the Adopted: leg:\n%s", p)
	}
	if p := grillingPrompt("mc-g"); !strings.Contains(p, "Adopted: line") || !strings.Contains(p, "Do NOT interview again") {
		t.Errorf("grilling prompt lacks the Adopted: leg:\n%s", p)
	}
}

// A replay chart-conflict (a respin Chart's conflicting seed replay) integrates only a
// seed carrying the Remnant: trailer past Base:, and anchors the check on Replay-from.
func TestRunReplayChartConflictNeedsTheSeedTrailerAndAnchorsOnTheStrandedRange(t *testing.T) {
	replay := bd.Bead{ID: "ws-cf", Kind: contract.KindChartConflict, Status: "open", Parent: "ws-chart",
		Description: ReplayChartConflictBody("rem", "Cp", "ws-chart", ReplayRange{Mainline: "m41n", Tip: "fr0m", Head: "0ldhead"})}
	for name, seed := range map[string]string{"empty cut": "", "seeded": "seed1"} {
		r := chartConflictGit(t, nil)
		r.f = bdtest.New(t, bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Status: "open"}, bdtest.Claimed(replay))
		var seedRange string
		var anchored []string
		swap(t, &seedCommit, func(_ git.Repo, rng, key string) (string, error) { seedRange = rng + " " + key; return seed, nil })
		swap(t, &checkReplayResolved, func(_ git.Repo, base, tip, from string) error {
			anchored = append(anchored, base+" "+tip+" "+from)
			return nil
		})
		err := (Nami{}).Run(stubCtx{&stubHarness{out: "Resolved: merged"}}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict})
		if seedRange != "m41n..HEAD Remnant" {
			t.Errorf("%s: seed read over %q", name, seedRange)
		}
		if len(r.checks) != 0 {
			t.Errorf("%s: the Chart-wide check ran for a replay: %v", name, r.checks)
		}
		if seed == "" {
			var failed *git.ResolveCheckFailed
			if !errors.As(err, &failed) || len(r.integrates) != 0 || len(r.restores) != 1 || !r.f.Bead("ws-cf").Open() {
				t.Errorf("%s: err %v integrates %v restores %v: an empty cut must not integrate or close", name, err, r.integrates, r.restores)
			}
			continue
		}
		if err != nil || !slices.Equal(anchored, []string{"m41n 0ldhead fr0m"}) || len(r.integrates) != 1 || r.f.Bead("ws-cf").Open() {
			t.Errorf("%s: err %v anchored %v integrates %v", name, err, anchored, r.integrates)
		}
	}
}

func TestChartConflictPromptHasAReplayLegWithoutARebase(t *testing.T) {
	p := chartConflictPrompt("ws-cf")
	for _, want := range []string{"Variant: replay", "git merge-tree --write-tree --merge-base=<Replay-from>", "Seed-trailer:",
		"ONE seed commit", "HEAD carries the `Remnant:` trailer", "Do NOT `git rebase <base>`", "git log -1 --format=%B"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
}

// A sweep chart-conflict is checked against the Chart as the session found it, since
// the Chart's head moved past the pinned Tip: as its members integrated.
func TestRunSweepChartConflictChecksAgainstTheSessionStartHead(t *testing.T) {
	sweep := bd.Bead{ID: "ws-cf", Kind: contract.KindChartConflict, Status: "open", Parent: "ws-chart",
		Description: SweepChartConflictBody("ws-chart", "m41n", "pinned", []string{"a → b"})}
	r := chartConflictGit(t, nil)
	r.f = bdtest.New(t, bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Status: "open"}, bdtest.Claimed(sweep))
	err := (Nami{}).Run(stubCtx{&stubHarness{out: "Resolved: swept"}}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict})
	if err != nil || !slices.Equal(r.checks, [][2]string{{"m41n", "startsha"}}) || len(r.integrates) != 1 || r.f.Bead("ws-cf").Open() {
		t.Errorf("err %v checks %v integrates %v", err, r.checks, r.integrates)
	}
}

func TestChartConflictPromptHasASweepLegWithoutARebase(t *testing.T) {
	p := chartConflictPrompt("ws-cf")
	for _, want := range []string{"Variant: sweep", "step 5", "`Move:` line", "do NOT `git rebase`", "never any other bead"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
}

// A gate-failed chart-conflict runs the gate-failed check (assertion 3 relaxed to
// Markdown), not the plain or replay one, then integrates and closes resolved:. The
// handler runs no gate: the stubbed harness and checks are all it touches.
func TestRunChartConflictGateFailedUsesTheRelaxedCheck(t *testing.T) {
	r := chartConflictSeams(t, nil)
	var gate [][2]string
	swap(t, &checkGateFailedResolved, func(_ git.Repo, base, tip string) error {
		gate = append(gate, [2]string{base, tip})
		return nil
	})
	f := bdtest.New(t, bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Status: "open"}, bdtest.Claimed(bd.Bead{
		ID: "ws-cf", Kind: contract.KindChartConflict, Status: "open", Parent: "ws-chart",
		Description: GateFailedChartConflictBody("ws-chart", "b4se", "t1p", "")}))
	r.f = f
	h := &stubHarness{out: "Fixed the doc.\n\nResolved: dropped the host paths from the note\n"}
	if err := (Nami{}).Run(stubCtx{h}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(gate) != 1 || gate[0] != [2]string{"b4se", "t1p"} || len(r.checks) != 0 {
		t.Errorf("gate-failed checks %v, plain checks %v: want one gate-failed check on (b4se, t1p) only", gate, r.checks)
	}
	if got := f.Bead("ws-cf"); got.Open() || got.CloseReason != "resolved: dropped the host paths from the note" {
		t.Errorf("conflict = %s %q, want closed resolved", got.Status, got.CloseReason)
	}
	if len(r.integrates) != 1 {
		t.Errorf("integrates = %v, want one", r.integrates)
	}
}

// A failed gate-failed check restores the session start and integrates nothing.
func TestRunChartConflictGateFailedCheckFailureRestores(t *testing.T) {
	r := chartConflictSeams(t, nil)
	swap(t, &checkGateFailedResolved, func(git.Repo, string, string) error {
		return &git.ResolveCheckFailed{Assertion: 3, Reason: "x", Paths: []string{"main.go"}}
	})
	r.f = bdtest.New(t, bd.Bead{ID: "ws-chart", Kind: contract.KindChart, Status: "open"}, bdtest.Claimed(bd.Bead{
		ID: "ws-cf", Kind: contract.KindChartConflict, Status: "open", Parent: "ws-chart",
		Description: GateFailedChartConflictBody("ws-chart", "b4se", "t1p", "")}))
	err := (Nami{}).Run(stubCtx{&stubHarness{out: "Resolved: x"}}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict})
	var failed *git.ResolveCheckFailed
	if !errors.As(err, &failed) || len(r.integrates) != 0 || len(r.restores) != 1 || !r.f.Bead("ws-cf").Open() {
		t.Errorf("err %v integrates %v restores %v: a failed check must restore and not integrate", err, r.integrates, r.restores)
	}
}

func TestChartConflictPromptHasAGateFailedLeg(t *testing.T) {
	p := chartConflictPrompt("ws-cf")
	for _, want := range []string{"## Variant: gate-failed", "`gate-failed`", "Docs only", "repro passes",
		"Never code", "Crew brief"} {
		if !strings.Contains(p, want) {
			t.Errorf("chart-conflict prompt missing %q", want)
		}
	}
}

// gateFailedMootGraph is a graph holding a claimed gate-failed chart-conflict, with an answered
// grilling blocker when answered.
func gateFailedMootGraph(t *testing.T, body string, answered bool) *chartConflictRecord {
	t.Helper()
	r := chartConflictGit(t, nil)
	swap(t, &checkGateFailedResolved, func(git.Repo, string, string) error {
		t.Error("Moot: must run no check")
		return nil
	})
	beads := []bd.Bead{{ID: "ws-chart", Kind: contract.KindChart, Status: "open"}, bdtest.Claimed(bd.Bead{
		ID: "ws-cf", Kind: contract.KindChartConflict, Status: "open", Parent: "ws-chart", Description: body})}
	r.f = bdtest.New(t, beads...)
	if answered {
		r.f.Seed(bd.Bead{ID: "ws-g", Kind: contract.KindGrilling, Status: "closed", Parent: "ws-chart", CloseReason: "answered: a Signal blocks the Chart"})
		if err := r.f.AddEdge("ws-cf", "ws-g", "blocks"); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func runMoot(r *chartConflictRecord) error {
	return (Nami{}).Run(stubCtx{&stubHarness{out: "Nothing to commit.\n\nMoot: the fix is the lineage Signal's\n"}}, contract.Bead{ID: "ws-cf", Kind: contract.KindChartConflict})
}

func TestRunChartConflictMootClosesAGateFailedOneWithAnAnsweredGrilling(t *testing.T) {
	r := gateFailedMootGraph(t, GateFailedChartConflictBody("ws-chart", "b4se", "t1p", ""), true)
	if err := runMoot(r); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := r.f.Bead("ws-cf"); got.Open() || got.CloseReason != "moot: the fix is the lineage Signal's" {
		t.Errorf("conflict = %s %q, want closed moot", got.Status, got.CloseReason)
	}
	if len(r.checks) != 0 || len(r.integrates) != 0 {
		t.Errorf("checks %v integrates %v: Moot: runs neither", r.checks, r.integrates)
	}
	if len(r.restores) != 1 || r.restores[0] != "startsha" {
		t.Errorf("restores = %v, want one to the session start", r.restores)
	}
}

func TestRunChartConflictMootWithoutAnAnsweredGrillingFails(t *testing.T) {
	r := gateFailedMootGraph(t, GateFailedChartConflictBody("ws-chart", "b4se", "t1p", ""), false)
	if err := runMoot(r); err == nil || !r.f.Bead("ws-cf").Open() {
		t.Errorf("err %v: Moot: with no answered grilling must fail and leave the bead open", err)
	}
	if len(r.integrates) != 0 {
		t.Errorf("integrates = %v, want none", r.integrates)
	}
}

func TestRunChartConflictMootOnAnotherVariantFails(t *testing.T) {
	r := gateFailedMootGraph(t, ChartConflictBody("ws-chart", "b4se", "t1p", ConflictRebase, nil), true)
	if err := runMoot(r); err == nil || !r.f.Bead("ws-cf").Open() {
		t.Errorf("err %v: Moot: on a rebase-conflict must fail and leave the bead open", err)
	}
	if len(r.integrates) != 0 {
		t.Errorf("integrates = %v, want none", r.integrates)
	}
}

func TestChartConflictPromptHasAMootOutcome(t *testing.T) {
	p := chartConflictPrompt("ws-cf")
	for _, want := range []string{"Moot: <one-line why>", "binding answer", "committing nothing", "Moot —"} {
		if !strings.Contains(p, want) {
			t.Errorf("chart-conflict prompt missing %q", want)
		}
	}
}

// Charting prompts file before any Checkpoint exists, so they bind only through the
// Spec's `on: checkpoint` line and never pass --on.
func TestChartingPromptsBindOnlyThroughSpecLine(t *testing.T) {
	for name, prompt := range map[string]string{
		"charting":         chartingPrompt("ws-srv", "ws-chart"),
		"grilling":         grillingPrompt("ws-grl"),
		"promote-or-stamp": promoteOrStampPrompt("ws-chart"),
	} {
		p := strings.Join(strings.Fields(prompt), " ")
		if !strings.Contains(p, "Never pass `--on`") || !strings.Contains(p, "`on: checkpoint` line on the Spec's `## Errands` entry") {
			t.Errorf("%s prompt must say binding is via the Spec line only", name)
		}
	}
}
