package jinbe

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contexts/cutsitetest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/git"
)

// renumberRec records the renumber mint's git writes, failing once at failAt; the graph
// writes land on the seeded bdtest graph.
type renumberRec struct {
	jinbeSeamRec
	failAt   string
	parent   string // the container's Initiative ("" → none)
	branches map[string]string
}

func (r *renumberRec) crash(leg string) error {
	if r.failAt == leg {
		r.failAt = ""
		return errors.New("crash at " + leg)
	}
	return nil
}

// stubRenumber seeds a bdtest graph with the container claimed, its Initiative when r names
// one, and fakes only the git cut.
func stubRenumber(t *testing.T, r *renumberRec) *bdtest.Fake {
	t.Helper()
	cp := openCheckpoint()
	cp.Labels = []string{"context:ctx"}
	rest := []bd.Bead(nil)
	if r.parent != "" {
		cp.Parent = r.parent
		rest = append(rest, bd.Bead{ID: r.parent, Kind: contract.KindInitiative, Status: "open", Container: true})
	}
	if r.mergeSha != "" { // the Landing's MR and the trailerless Hold Errand keyed on it that records the merge sha
		cp.BlockedBy = []string{"ws-mhold"}
		rest = append(rest,
			bd.Bead{ID: "ws-mland", Kind: contract.KindLanding, Status: "closed", Parent: "ws-cp", Description: "MR: !9\n"},
			bd.Bead{ID: "ws-mhold", Kind: contract.KindErrand, Status: "closed", Description: "Merged MR: !9\nMerge sha: " + r.mergeSha + "\n"})
	}
	g := seedJinbe(t, &r.jinbeSeamRec, cp, rest...)
	oCut := cutBranch
	t.Cleanup(func() { cutBranch = oCut })
	r.branches = map[string]string{}
	cutBranch = func(name, base string) (bool, error) {
		if _, ok := r.branches[name]; !ok {
			r.branches[name] = base
		}
		if r.failAt == "build" { // the Build spawn is the next graph write
			g.FailOn("Create", "*", errors.New("crash at build"))
			r.failAt = ""
		}
		return true, r.crash("cut")
	}
	if r.failAt == "mint" {
		g.FailOn("Create", "*", errors.New("crash at mint"))
	}
	return g
}

// ofKind is every bead of kind in g, closed included, in id order.
func ofKind(t *testing.T, g *bdtest.Fake, kind contract.Kind) []bd.Bead {
	t.Helper()
	all, err := g.List(bd.Query{All: true})
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(all, func(b bd.Bead) bool { return b.Kind != kind })
}

func closedWith(g *bdtest.Fake, id string) bool { return g.Bead(id).Status == "closed" }

func clash() []git.PostLandClash {
	return []git.PostLandClash{{Added: "docs/adr/0009-b.md", Others: []string{"docs/adr/0009-a.md"}, Mainline: "forgesha"}}
}

func landedCheckpoint(t *testing.T, r *renumberRec) error {
	r.trailerLanded = true
	cp, err := bd.Show("ws-cp")
	if err != nil {
		return err
	}
	return reconcileCheckpoint(cp)
}

// The later side of a clash files one renumber Checkpoint before the container closes.
func TestLandedLaterSideMintsRenumberCheckpoint(t *testing.T) {
	r := &renumberRec{parent: "ws-init"}
	r.clashes = clash()
	g := stubRenumber(t, r)
	if err := landedCheckpoint(t, r); err != nil {
		t.Fatal(err)
	}
	cps := ofKind(t, g, contract.KindCheckpoint)
	if len(cps) != 2 {
		t.Fatalf("checkpoints %v, want the container and one renumber Checkpoint", cps)
	}
	ren := cps[1]
	if ren.ID == "ws-cp" {
		ren = cps[0]
	}
	if !slices.Contains(ren.Labels, "context:ctx") || ren.Parent != "ws-init" || !ren.Container ||
		ren.Title != "Renumber docs/adr/0009-b.md from ws-cp" || strings.Contains(ren.Description, "Spec:") ||
		!strings.Contains(ren.Description, "docs/adr/0009-a.md") {
		t.Errorf("successor = %+v", ren)
	}
	if pred, ok, err := bd.CausedBy(ren.ID, contract.KindCheckpoint); err != nil || !ok || pred != "ws-cp" {
		t.Errorf("caused-by %q %v %v, want ws-cp", pred, ok, err)
	}
	if r.branches["checkpoint/"+ren.ID] != "forgesha" {
		t.Errorf("branches = %v, want the renumber branch cut at the fetched main", r.branches)
	}
	builds := ofKind(t, g, contract.KindBuild)
	if len(builds) != 1 || builds[0].Parent != ren.ID ||
		!strings.Contains(builds[0].Description, "sequence-renumber.md") ||
		!strings.Contains(builds[0].Description, "landsha^1") {
		t.Errorf("builds = %+v", builds)
	}
	if !closedWith(g, "ws-cp") {
		t.Errorf("container %+v, want closed after the filing", g.Bead("ws-cp"))
	}
}

// The renumber Checkpoint and its Build are serialized by the container's claim: the fake
// refuses a spawn made while the container is unclaimed.
func TestRenumberSpawnOnAnUnclaimedContainerIsRefused(t *testing.T) {
	r := &renumberRec{}
	r.clashes = clash()
	rt := &recordT{TB: t}
	g := bdtest.New(rt, openCheckpoint())
	stubJinbeGitSeams(t, &r.jinbeSeamRec)
	oCut := cutBranch
	t.Cleanup(func() { cutBranch = oCut })
	cutBranch = func(string, string) (bool, error) { return true, nil }
	err := mintRenumber(g.Bead("ws-cp"), "landsha")
	if err == nil || len(rt.errs) == 0 || !strings.Contains(rt.errs[0], "claim on ws-cp") {
		t.Errorf("err %v violations %v, want the spawn refused over the unheld claim", err, rt.errs)
	}
	if got := ofKind(t, g, contract.KindCheckpoint); len(got) != 1 {
		t.Errorf("checkpoints %v, want none filed", got)
	}
}

// recordT turns the fake's ADR 0070 violation report into data instead of a test failure.
type recordT struct {
	testing.TB
	errs []string
}

func (r *recordT) Errorf(f string, a ...any) { r.errs = append(r.errs, fmt.Sprintf(f, a...)) }

// A Checkpoint landed behind an empty trailer commit reads its clashes from the MR's
// merge, the sha its trailerless hold recorded.
func TestEmptyLandedCommitPassesTheResolvedMergeSha(t *testing.T) {
	r := &renumberRec{parent: "ws-init"}
	r.clashes = clash()
	r.landedEmpty, r.mergeSha = true, "mergesha"
	g := stubRenumber(t, r)
	evs := eventlogtest.Capture(t)
	if err := landedCheckpoint(t, r); err != nil {
		t.Fatal(err)
	}
	if n := len(ofKind(t, g, contract.KindCheckpoint)); r.clashMerge != "mergesha" || n != 2 || !closedWith(g, "ws-cp") {
		t.Errorf("merge %q checkpoints %d, want the resolved sha, a renumber and a close", r.clashMerge, n)
	}
	if n := countEvents(*evs, "land.merge_sha_missing"); n != 0 {
		t.Errorf("%d warnings, want none when the sha resolves", n)
	}
}

// With no recorded merge sha, detection runs as today, one warning is logged, and the
// Checkpoint still closes.
func TestEmptyLandedCommitWithoutMergeShaWarnsOnceAndCloses(t *testing.T) {
	r := &renumberRec{}
	r.landedEmpty = true
	g := stubRenumber(t, r)
	evs := eventlogtest.Capture(t)
	if err := landedCheckpoint(t, r); err != nil {
		t.Fatal(err)
	}
	if r.clashRead != 1 || r.clashMerge != "" || !closedWith(g, "ws-cp") {
		t.Errorf("clash reads %d merge %q, want one plain read and a close", r.clashRead, r.clashMerge)
	}
	if n := countEvents(*evs, "land.merge_sha_missing"); n != 1 {
		t.Errorf("%d warnings, want exactly one", n)
	}
}

// A non-empty landed commit is read as itself and never reaches the resolver.
func TestNonEmptyLandedCommitSkipsTheResolver(t *testing.T) {
	r := &renumberRec{}
	r.mergeSha = "mergesha"
	stubRenumber(t, r)
	if err := landedCheckpoint(t, r); err != nil {
		t.Fatal(err)
	}
	if r.clashMerge != "" {
		t.Errorf("merge %q, want the resolver never called", r.clashMerge)
	}
}

func TestLandedEarlierSideFilesNothing(t *testing.T) {
	r := &renumberRec{}
	g := stubRenumber(t, r)
	if err := landedCheckpoint(t, r); err != nil {
		t.Fatal(err)
	}
	if n := len(ofKind(t, g, contract.KindCheckpoint)) + len(ofKind(t, g, contract.KindBuild)); n != 1 || !closedWith(g, "ws-cp") {
		t.Errorf("%d checkpoint/build beads, want only the closed container", n)
	}
}

// A crash at any leg leaves the container open; the resume converges with no duplicate.
func TestRenumberResumesFromEveryLeg(t *testing.T) {
	for _, leg := range []string{"mint", "cut", "build"} {
		t.Run(leg, func(t *testing.T) {
			r := &renumberRec{failAt: leg}
			r.clashes = clash()
			g := stubRenumber(t, r)
			if err := landedCheckpoint(t, r); err == nil {
				t.Fatal("the crashed pass must report its error")
			}
			if closedWith(g, "ws-cp") {
				t.Fatal("the container must stay open after a crash")
			}
			g.Heal("Create", "*")
			if err := landedCheckpoint(t, r); err != nil {
				t.Fatal(err)
			}
			cps, builds := ofKind(t, g, contract.KindCheckpoint), ofKind(t, g, contract.KindBuild)
			if len(cps) != 2 || len(builds) != 1 || len(r.branches) != 1 || !closedWith(g, "ws-cp") {
				t.Errorf("checkpoints %d builds %d branches %v, want one each and a close", len(cps), len(builds), r.branches)
			}
		})
	}
}

func TestLandedClashReadErrorKeepsContainerOpen(t *testing.T) {
	r := &renumberRec{}
	r.clashErr = errors.New("git down")
	g := stubRenumber(t, r)
	if err := landedCheckpoint(t, r); err == nil || closedWith(g, "ws-cp") {
		t.Errorf("err %v, want the error and no close", err)
	}
}

// Under land_strategy=local nothing new runs.
func TestLocalLandedRunsNoClashRead(t *testing.T) {
	r := &renumberRec{}
	r.gated = true
	r.clashes = clash()
	g := stubRenumber(t, r)
	if err := landedCheckpoint(t, r); err != nil {
		t.Fatal(err)
	}
	if n := len(ofKind(t, g, contract.KindCheckpoint)); r.clashRead != 0 || n != 1 {
		t.Errorf("clash reads %d checkpoints %d, want none under local", r.clashRead, n)
	}
}

// A landed renumber Checkpoint that re-clashes mints the next carrier whose Build sweeps
// the original container's subtree too; a clash conflict on an open one names them as its own beads.
func TestRenumberCheckpointReclashWidensBeadScope(t *testing.T) {
	r := &renumberRec{}
	r.clashes = clash()
	g := stubRenumber(t, r)
	// ws-cp is a renumber Checkpoint caused-by the original container ws-orig
	g.Seed(bd.Bead{ID: "ws-orig", Kind: contract.KindChart, Status: "closed"},
		bd.Bead{ID: "ws-orig.1", Kind: contract.KindBuild, Status: "closed", Parent: "ws-orig"},
		bd.Bead{ID: "ws-cp.1", Kind: contract.KindBuild, Status: "closed", Parent: "ws-cp"})
	if err := g.AddEdge("ws-cp", "ws-orig", "caused-by"); err != nil {
		t.Fatal(err)
	}
	if err := landedCheckpoint(t, r); err != nil {
		t.Fatal(err)
	}
	builds := slices.DeleteFunc(ofKind(t, g, contract.KindBuild), func(b bd.Bead) bool { return b.Parent == "ws-orig" || b.Parent == "ws-cp" })
	if len(builds) != 1 || !strings.Contains(builds[0].Description, "ws-cp, ws-cp.1, ws-orig, ws-orig.1") {
		t.Errorf("builds = %+v, want the original container's subtree in scope", builds)
	}

	g.Mutate("ws-cp", func(b *bd.Bead) {
		b.Status, b.Assignee, b.Closed, b.CloseReason = "in_progress", bdtest.Actor, time.Time{}, ""
	})
	g.Seed(bdtest.Claimed(bd.Bead{ID: "ws-land", Kind: contract.KindLanding, Status: "in_progress", Parent: "ws-cp"}))
	head := func(string) (string, error) { return "tip", nil }
	if err := fileConflict(openCheckpoint(), "base", []string{"c"}, head, "ws-land"); err != nil {
		t.Fatal(err)
	}
	confs := ofKind(t, g, contract.KindConflict)
	if len(confs) != 1 || !strings.Contains(confs[0].Description, "own beads: ws-cp, ws-cp.1, ws-land, ws-orig, ws-orig.1") {
		t.Errorf("conflicts = %+v", confs)
	}

	// an ordinary Checkpoint (no caused-by container) names no own beads
	g2 := bdtest.New(t, bd.Bead{ID: "ws-plain", Kind: contract.KindCheckpoint, Status: "in_progress", Title: "Plain"},
		bdtest.Claimed(bd.Bead{ID: "ws-land", Kind: contract.KindLanding, Status: "in_progress", Parent: "ws-plain"}))
	if err := fileConflict(g2.Bead("ws-plain"), "base", []string{"c"}, head, "ws-land"); err != nil {
		t.Fatal(err)
	}
	if confs := ofKind(t, g2, contract.KindConflict); len(confs) != 1 || strings.Contains(confs[0].Description, "own beads") {
		t.Errorf("ordinary Checkpoint conflicts %+v, want no own beads", confs)
	}
}

// Spec D8, the Renumber site: the renumber Checkpoint is stamped before its cut.
func TestRenumberCutStampsBeforeItCuts(t *testing.T) {
	cutsitetest.Run(t, func(t *testing.T, pin func(), cut func(string, string) (bool, error)) error {
		r := &renumberRec{parent: "ws-init"}
		r.clashes = clash()
		stubRenumber(t, r)
		pin()
		cutBranch = cut
		return landedCheckpoint(t, r)
	})
}
