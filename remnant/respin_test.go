package remnant

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/nami"
)

// respinGit scripts the git seams of a Checkpoint respin: the mainline, the replay, the seed,
// the cut and the adoption. Every bd field of RespinSeams stays the production helper
// (RealRespin) and runs on the test's fake graph.
type respinGit struct {
	gitRig
	mainline string
	replay   git.Replay
	cut      map[string]string
	noCut    map[string]bool // old ids whose cut ref is gone
	adopted  [][2]string
	seeds    []string
	cutErr   error // a failing Cut until healed
	adoptErr error // a failing Adopt until healed
}

func newRespinGit() *respinGit {
	return &respinGit{
		gitRig:   gitRig{branches: map[string]bool{}},
		mainline: "main1",
		replay:   git.Replay{Tree: "tree1"},
		cut:      map[string]string{},
		noCut:    map[string]bool{"b3": true},
	}
}

func (r *respinGit) seams() RespinSeams {
	s := RealRespin
	s.Seams = r.gitRig.seams()
	s.Mainline = func() (string, error) { return r.mainline, nil }
	s.Replay = func(tip, m, head string) (git.Replay, error) { return r.replay, nil }
	s.Seed = func(m, tree, subj string, tr ...string) (string, error) {
		r.seeds = append(r.seeds, subj+"|"+strings.Join(tr, "|"))
		return "seed1", nil
	}
	s.Cut = func(name, base string) (bool, error) {
		if r.cutErr != nil {
			return false, r.cutErr
		}
		if _, ok := r.cut[name]; ok {
			return false, nil
		}
		r.cut[name] = base
		r.branches[name] = true
		return true, nil
	}
	s.Adopt = func(old, new string) error {
		if r.adoptErr != nil {
			return r.adoptErr
		}
		if r.noCut[old] {
			return fmt.Errorf("adopt: %w", git.ErrNoCutRef)
		}
		r.adopted = append(r.adopted, [2]string{old, new})
		r.branches["effort/"+new] = true
		return nil
	}
	// the Chart respin's git seams; a Checkpoint respin reaches none
	s.CopyRef = func(string, string) error { return errors.New("a Checkpoint respin copies no ref") }
	s.Head = func(string) (string, error) { return "", errors.New("a Checkpoint respin reads no head") }
	s.MergeBase = func(string, string) (string, error) { return "", errors.New("a Checkpoint respin reads no merge base") }
	return s
}

const remnantBody = "Remnant of cp, which a Forge merge landed at sq1.\nLanded-tip: tip1\nStranded: tip1..head1\n" +
	"Kept: effort/b2 c..h\nKept: effort/b3 c..h\nKept: effort/c1 c..h\n" +
	"Child: b1 build Plan — obsolete: x\nChild: b2 build Refused — obsolete: x\nChild: b3 build Old — obsolete: x\n" +
	"Child: c1 critique Defect — obsolete: x\nChild: cf conflict Rebase — obsolete: x\nChild: rv review Review — obsolete: x\n" +
	"Errand: e1 Hold (a before-land hold)"

// respinGraph seeds the Remnant r (claimed by this process, as a Remnant session holds it) of
// the landed Checkpoint cp, whose Spec is spec1 and Initiative init1, with its closed
// children and a before-land Errand e1.
func respinGraph(t testing.TB, remBody string) *bdtest.Fake {
	beads := []bd.Bead{
		bdtest.Claimed(bd.Bead{ID: "r", Title: "Remnant of Cp", Kind: contract.KindRemnant, Description: remBody, Related: []string{"cp"}}),
		{ID: "cp", Title: "Cp", Kind: contract.KindCheckpoint, Status: "closed", CausedBy: "spec1", Parent: "init1"},
		{ID: "spec1", Title: "Spec", Kind: contract.KindSpec, Status: "closed"},
		{ID: "init1", Title: "Init", Kind: contract.KindInitiative, Status: "open", Container: true},
		{ID: "e1", Kind: contract.KindErrand, Status: "open"},
	}
	for id, k := range map[string]contract.Kind{"b1": contract.KindBuild, "b2": contract.KindBuild, "b3": contract.KindBuild, "c1": contract.KindCritique, "cf": contract.KindConflict, "rv": contract.KindReview} {
		beads = append(beads, bd.Bead{ID: id, Kind: k, Status: "closed", Title: "T" + id, Description: "body " + id + "\nBase: aaa\nTip: bbb\nkeep"})
	}
	return bdtest.New(t, beads...)
}

// respinOfRun is the respin container the run created: the one Draft of the Remnant.
func respinOfRun(t *testing.T, g *bdtest.Fake) bd.Bead {
	t.Helper()
	var found []bd.Bead
	for _, b := range g.CreatedByRun() {
		if b.Container {
			found = append(found, b)
		}
	}
	if len(found) != 1 {
		t.Fatalf("respin containers created: %v", found)
	}
	return found[0]
}

// membersOf is the beads the run created under the respin cp, in creation order.
func membersOf(g *bdtest.Fake, cp string) []bd.Bead {
	var out []bd.Bead
	for _, b := range g.CreatedByRun() {
		if b.Parent == cp {
			out = append(out, b)
		}
	}
	return out
}

func supersededBy(t *testing.T, old string) string {
	t.Helper()
	id, err := bd.SupersededBy(old)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRespinSpawnsOnceAndRefilesBuildsAndCritiques(t *testing.T) {
	g := respinGraph(t, remnantBody)
	rg := newRespinGit()
	res, err := Respin(rg.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	cp := res.Checkpoint
	if res.Title != "Respin of Cp" || g.Bead("r").CloseReason != "respun: "+cp {
		t.Fatalf("res %+v remnant close %q", res, g.Bead("r").CloseReason)
	}
	c := respinOfRun(t, g)
	if c.ID != cp || c.Title != "Respin of Cp" || c.Parent != "init1" || c.Kind != contract.KindCheckpoint {
		t.Fatalf("respin %+v", c)
	}
	if c.Status != "open" {
		t.Errorf("respin status %q after the publish", c.Status)
	}
	for _, want := range []string{"Respin of cp, which a Forge merge landed at sq1; Remnant r.", "Spec: spec1", "Landed-tip: tip1", "Stranded: tip1..head1"} {
		if !strings.Contains(c.Description, want) {
			t.Errorf("body lacks %q:\n%s", want, c.Description)
		}
	}
	if strings.Contains(c.Description, "Base:") || strings.Contains(c.Description, "Tip:") {
		t.Errorf("body has a pin:\n%s", c.Description)
	}
	if rg.cut["checkpoint/"+cp] != "seed1" || len(rg.seeds) != 1 ||
		rg.seeds[0] != "replay: stranded work of Cp|Replayed: tip1..head1|Remnant: r" {
		t.Fatalf("cut %v seeds %v", rg.cut, rg.seeds)
	}
	sup := map[string]string{}
	for _, id := range []string{"b1", "b2", "b3", "c1", "cf", "rv"} {
		sup[id] = supersededBy(t, id)
	}
	if len(res.Refiled) != 4 || sup["b1"] == "" || sup["b2"] == "" || sup["b3"] == "" || sup["c1"] == "" || sup["cf"] != "" || sup["rv"] != "" {
		t.Fatalf("supersedes %v refiled %v", sup, res.Refiled)
	}
	if d := g.Bead(sup["b1"]).Description; d != "body b1\nBase: aaa\nTip: bbb\nkeep" {
		t.Errorf("build body altered: %q", d)
	}
	if d := g.Bead(sup["c1"]).Description; d != "body c1\nkeep" {
		t.Errorf("critique body keeps pins: %q", d)
	}
	if want := [][2]string{{"b2", sup["b2"]}, {"c1", sup["c1"]}}; !slices.Equal(rg.adopted, want) {
		t.Errorf("adopted %v want %v", rg.adopted, want)
	}
	if d := g.Bead(sup["b3"]).Description; !strings.Contains(d, "Cherry-pick source: effort/b3 c..h (its cut ref is gone, so the effort was not adopted)") || strings.Contains(d, "Cherry-pick source: Kept:") {
		t.Errorf("unadopted body lacks cherry-pick source: %q", d)
	}
	if !slices.Contains(g.Bead(cp).BlockedBy, "e1") {
		t.Errorf("errand edge not copied: %v", g.Bead(cp).BlockedBy)
	}
	if _, err := Respin(rg.seams(), "r"); err != nil && !strings.Contains(err.Error(), "not open") {
		t.Fatal(err)
	}
}

// A hand-run respin and the Remnant session pass the same token: every create the respin
// makes runs under the Remnant's claim, which the fake checks on each (ADR 0469 §3).
func TestRespinCreatesRunUnderTheRemnantsClaim(t *testing.T) {
	g := respinGraph(t, remnantBody)
	rg := newRespinGit()
	rg.replay = git.Replay{Conflicts: []string{"a.txt"}}
	g.Seed(bd.Bead{ID: "rn", Title: "Renumber 0405-a.md from cp", Kind: contract.KindCheckpoint, Status: "closed", CloseReason: "landed: rnsha", CausedBy: "cp"})
	rg.moves = map[string][]string{"rnsha": {"docs/adr/0405-a.md → docs/adr/0410-a.md"}}
	res, err := Respin(rg.seams(), "r") // a violation fails the test inside the fake
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[contract.Kind]int{}
	for _, m := range membersOf(g, res.Checkpoint) {
		kinds[m.Kind]++
	}
	// 4 re-filed, the replay Conflict and the sweep Build
	if kinds[contract.KindBuild] != 3+1 || kinds[contract.KindCritique] != 1 || kinds[contract.KindConflict] != 1 {
		t.Errorf("members by kind %v", kinds)
	}
}

// quietTB records the fake's violation reports instead of failing the test, so a test can
// assert that the fake refused.
type quietTB struct {
	testing.TB
	errs []string
}

func (q *quietTB) Errorf(format string, args ...any) {
	q.errs = append(q.errs, fmt.Sprintf(format, args...))
}

func TestRespinRefusedWithoutTheRemnantsClaimCreatesNothing(t *testing.T) {
	q := &quietTB{TB: t}
	g := respinGraph(q, remnantBody)
	g.Mutate("r", func(b *bd.Bead) { b.Status, b.Assignee = "open", "" }) // the claim is not held
	if _, err := Respin(newRespinGit().seams(), "r"); err == nil {
		t.Fatal("respin ran without the Remnant's claim")
	}
	if len(q.errs) == 0 || !strings.Contains(q.errs[0], "the claim on r is not held") {
		t.Errorf("fake did not refuse on the claim: %v", q.errs)
	}
	if made := g.CreatedByRun(); len(made) != 0 {
		t.Errorf("created %v", made)
	}
}

func TestRespinRerunFilesNothingTwice(t *testing.T) {
	g := respinGraph(t, remnantBody)
	rg := newRespinGit()
	s := rg.seams()
	res, err := Respin(s, "r")
	if err != nil {
		t.Fatal(err)
	}
	g.Mutate("r", func(b *bd.Bead) { b.Status, b.CloseReason = "in_progress", "" }) // a crash before the close
	made := len(g.CreatedByRun())
	if _, err := Respin(s, "r"); err != nil {
		t.Fatal(err)
	}
	if got := len(g.CreatedByRun()); got != made || len(rg.seeds) != 1 {
		t.Fatalf("created %d -> %d seeds %d (respin %s)", made, got, len(rg.seeds), res.Checkpoint)
	}
}

func TestRespinRefusals(t *testing.T) {
	for name, body := range map[string]string{
		"no tip":     "Remnant of cp, which a Forge merge landed at sq1.\nLanded-tip: unknown\nStranded: unknown (the landed squash carries no Tip:)",
		"absent tip": "Remnant of cp, which a Forge merge landed at sq1.",
	} {
		g := respinGraph(t, body)
		if _, err := Respin(newRespinGit().seams(), "r"); err == nil || len(g.CreatedByRun()) != 0 || g.Bead("r").CloseReason != "" {
			t.Errorf("%s: err %v created %v closed %q", name, err, g.CreatedByRun(), g.Bead("r").CloseReason)
		}
	}
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestRespinCutsMainlinePlusSeedCommitInARealRepo(t *testing.T) {
	// The nix sandbox has no git identity; the seed's own git commit-tree needs one.
	for _, k := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		t.Setenv(k+"_NAME", "t")
		t.Setenv(k+"_EMAIL", "t@t")
	}
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	write := func(name, s string) { os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644) }
	write("a.txt", "one\n")
	write("b.txt", "b\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-qm", "base")
	tip := gitIn(t, dir, "rev-parse", "HEAD")
	gitIn(t, dir, "checkout", "-qb", "stranded")
	write("a.txt", "ONE\n")
	gitIn(t, dir, "commit", "-qam", "stranded")
	head := gitIn(t, dir, "rev-parse", "HEAD")
	gitIn(t, dir, "checkout", "-q", "main")
	write("b.txt", "bb\n")
	gitIn(t, dir, "commit", "-qam", "mainline")
	main := gitIn(t, dir, "rev-parse", "HEAD")

	r := git.Repo(dir)
	g := respinGraph(t, "Remnant of cp, which a Forge merge landed at sq1.\nLanded-tip: "+tip+"\nStranded: "+tip+".."+head)
	s := newRespinGit().seams()
	s.Mainline = func() (string, error) { return main, nil }
	s.Replay, s.Seed, s.Cut = r.ReplayOnto, r.SeedCommit, r.CutBranch
	res, err := Respin(s, "r")
	if err != nil {
		t.Fatal(err)
	}
	_ = g
	cut := gitIn(t, dir, "rev-parse", "checkpoint/"+res.Checkpoint)
	if gitIn(t, dir, "rev-parse", cut+"^") != main {
		t.Fatal("seed is not one commit on mainline")
	}
	msg := gitIn(t, dir, "log", "-1", "--format=%B", cut)
	for _, want := range []string{"replay: stranded work of Cp", "Replayed: " + tip + ".." + head, "Remnant: r"} {
		if !strings.Contains(msg, want) {
			t.Errorf("seed lacks %q:\n%s", want, msg)
		}
	}
	if got := gitIn(t, dir, "show", cut+":a.txt") + gitIn(t, dir, "show", cut+":b.txt"); got != "ONEbb" {
		t.Errorf("tree %q", got)
	}
}

func TestRespinConflictingReplayCutsEmptyAndFilesReplayConflict(t *testing.T) {
	g := respinGraph(t, remnantBody)
	rg := newRespinGit()
	rg.replay = git.Replay{Conflicts: []string{"a.txt"}}
	res, err := Respin(rg.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	cp := res.Checkpoint
	if rg.cut["checkpoint/"+cp] != "main1" || len(rg.seeds) != 0 {
		t.Fatalf("cut %v seeds %v", rg.cut, rg.seeds)
	}
	if res.Conflict != "Replay of stranded work of Cp" || g.Bead("r").CloseReason != "respun: "+cp {
		t.Fatalf("res %+v remnant close %q", res, g.Bead("r").CloseReason)
	}
	var conflict string
	for _, m := range membersOf(g, cp) {
		if m.Kind != contract.KindConflict {
			continue
		}
		if conflict != "" {
			t.Fatalf("two replay Conflicts: %v", membersOf(g, cp))
		}
		conflict = m.ID
		for _, want := range []string{"Base: main1", "Tip: head1", "Replay-from: tip1", "variant: replay",
			"Seed-subject: replay: stranded work of Cp", "Seed-trailer: Replayed: tip1..head1", "Seed-trailer: Remnant: r"} {
			if !strings.Contains(m.Description, want) {
				t.Errorf("conflict body lacks %q:\n%s", want, m.Description)
			}
		}
	}
	if conflict == "" || len(res.Refiled) != 4 {
		t.Fatalf("conflict %q refiled %v", conflict, res.Refiled)
	}
	for _, id := range res.Refiled {
		if !slices.Contains(g.Bead(id).BlockedBy, conflict) {
			t.Errorf("member %s not blocked by the replay Conflict: %v", id, g.Bead(id).BlockedBy)
		}
	}
	// a re-run after a crash before the close files no second Conflict
	g.Mutate("r", func(b *bd.Bead) { b.Status, b.CloseReason = "in_progress", "" })
	n := len(membersOf(g, cp))
	if _, err := Respin(rg.seams(), "r"); err != nil {
		t.Fatal(err)
	}
	if got := len(membersOf(g, cp)); got != n {
		t.Errorf("re-run filed members: %d -> %d", n, got)
	}
}

func TestRespinWaitsForAnOpenRenumberCheckpoint(t *testing.T) {
	g := respinGraph(t, remnantBody)
	g.Seed(
		bd.Bead{ID: "rn", Title: "Renumber 0405-a.md from cp", Kind: contract.KindCheckpoint, Status: "open", CausedBy: "cp"},
		bd.Bead{ID: "late", Kind: contract.KindCritique, Title: "Defect", Status: "open", Parent: "cp"},
	)
	rg := newRespinGit()
	_, err := Respin(rg.seams(), "r")
	if err == nil || !strings.Contains(err.Error(), "Renumber 0405-a.md from cp") {
		t.Fatalf("err %v", err)
	}
	if len(g.ClosedByRun()) != 0 || g.Bead("late").Status != "open" {
		t.Fatalf("refused respin swept a late child: closed %v", g.ClosedByRun())
	}
	if len(g.CreatedByRun()) != 0 || g.Bead("r").CloseReason != "" || len(rg.cut) != 0 {
		t.Fatalf("refused respin wrote: created %v remnant close %q cut %v", g.CreatedByRun(), g.Bead("r").CloseReason, rg.cut)
	}
	g.Mutate("rn", func(b *bd.Bead) { b.Status = "closed" }) // for any reason
	g.Mutate("late", func(b *bd.Bead) { b.Status = "closed" })
	res, err := Respin(rg.seams(), "r")
	if err != nil {
		t.Fatalf("hold did not lift: %v", err)
	}
	if n := len(membersOf(g, res.Checkpoint)); n != 4 {
		t.Errorf("a Renumber closed without landing files no sweep, members %d", n)
	}
}

func TestRespinSweepsLandedMovesLastBlockedByEveryMember(t *testing.T) {
	g := respinGraph(t, remnantBody)
	g.Seed(bd.Bead{ID: "rn", Title: "Renumber 0405-a.md from cp", Kind: contract.KindCheckpoint, Status: "closed", CloseReason: "landed: rnsha", CausedBy: "cp"})
	rg := newRespinGit()
	rg.moves = map[string][]string{"rnsha": {"docs/adr/0405-a.md → docs/adr/0410-a.md"}}
	res, err := Respin(rg.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	cp := res.Checkpoint
	var sweep bd.Bead
	for _, m := range membersOf(g, cp) {
		if strings.HasPrefix(m.Title, "Sweep references") {
			sweep = m
		}
	}
	if sweep.ID == "" {
		t.Fatalf("no sweep member: %v", membersOf(g, cp))
	}
	for _, want := range []string{"crew doc sequence-renumber.md", "step 5", "docs/adr/0405-a.md → docs/adr/0410-a.md", cp} {
		if !strings.Contains(sweep.Description, want) {
			t.Errorf("sweep body lacks %q:\n%s", want, sweep.Description)
		}
	}
	if sweep.Kind != contract.KindBuild {
		t.Errorf("sweep kind %v", sweep.Kind)
	}
	members := membersOf(g, cp)
	if blockers := g.Bead(sweep.ID).BlockedBy; len(blockers) != len(members)-1 || slices.Contains(blockers, sweep.ID) {
		t.Errorf("sweep blocked by %v, members %v", blockers, members)
	}
	g.Mutate("r", func(b *bd.Bead) { b.Status, b.CloseReason = "in_progress", "" })
	n := len(members)
	if _, err := Respin(rg.seams(), "r"); err != nil {
		t.Fatal(err)
	}
	if got := len(membersOf(g, cp)); got != n {
		t.Errorf("re-run filed a second sweep: %d -> %d", n, got)
	}
}

// A Draft the sweep closed with the other unstarted children carries a draft mark on
// its Child: line; the respin leaves it closed rather than publishing it as a member.
func TestRespinDoesNotRefileDraftChild(t *testing.T) {
	body := strings.NewReplacer("Child: b1 build Plan — obsolete: x", "Child: b1 build Plan — obsolete: x"+draftMark,
		"Child: c1 critique Defect — obsolete: x", "Child: c1 critique Defect — obsolete: x"+draftMark).Replace(remnantBody)
	respinGraph(t, body)
	res, err := Respin(newRespinGit().seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	if supersededBy(t, "c1") != "" || supersededBy(t, "b1") != "" || len(res.Refiled) != 2 {
		t.Fatalf("draft re-filed: refiled %v", res.Refiled)
	}
}

func TestRespinCrashAfterNewMemberFilesNoSecondMember(t *testing.T) {
	g := respinGraph(t, remnantBody)
	rg := newRespinGit()
	boom := errors.New("boom")
	g.FailOn("Supersede", "*", boom)
	if _, err := Respin(rg.seams(), "r"); !errors.Is(err, boom) {
		t.Fatalf("err %v", err)
	}
	c := respinOfRun(t, g)
	first := membersOf(g, c.ID)
	if len(first) != 1 {
		t.Fatalf("members after crash %v", first)
	}
	g.Heal("Supersede", "*")
	if _, err := Respin(rg.seams(), "r"); err != nil {
		t.Fatal(err)
	}
	if got := membersOf(g, c.ID); len(got) != 4 || supersededBy(t, "b1") != first[0].ID {
		t.Errorf("re-run refiled: members %v b1 superseded by %q", got, supersededBy(t, "b1"))
	}
}

func TestRespinCrashAfterSupersedeStillAdopts(t *testing.T) {
	g := respinGraph(t, remnantBody)
	rg := newRespinGit()
	boom := errors.New("boom")
	rg.adoptErr = boom
	if _, err := Respin(rg.seams(), "r"); !errors.Is(err, boom) {
		t.Fatalf("err %v", err)
	}
	if supersededBy(t, "b2") == "" || len(rg.adopted) != 0 {
		t.Fatalf("b2 superseded by %q adopted %v", supersededBy(t, "b2"), rg.adopted)
	}
	rg.adoptErr = nil
	if _, err := Respin(rg.seams(), "r"); err != nil {
		t.Fatal(err)
	}
	b2, c1 := supersededBy(t, "b2"), supersededBy(t, "c1")
	if want := [][2]string{{"b2", b2}, {"c1", c1}}; !slices.Equal(rg.adopted, want) {
		t.Errorf("adopted %v want %v", rg.adopted, want)
	}
	if n := strings.Count(g.Bead(supersededBy(t, "b3")).Description, "Cherry-pick source"); n != 1 {
		t.Errorf("cherry-pick note count %d", n)
	}
}

func TestRespinAdoptErrorOtherThanMissingCutRefPropagates(t *testing.T) {
	g := respinGraph(t, remnantBody)
	rg := newRespinGit()
	boom := errors.New("git exploded")
	rg.adoptErr = boom
	if _, err := Respin(rg.seams(), "r"); !errors.Is(err, boom) {
		t.Fatalf("err %v", err)
	}
	if g.Bead("r").CloseReason != "" || g.Bead("r").Status == "closed" {
		t.Error("Remnant closed over a failed adoption")
	}
	if b3 := supersededBy(t, "b3"); b3 != "" && strings.Contains(g.Bead(b3).Description, "Cherry-pick") {
		t.Error("error was reduced to a note")
	}
}

func TestRespinTwoStrandedCritiquesSharingATitleGetOwnMembers(t *testing.T) {
	body := "Remnant of cp, which a Forge merge landed at sq1.\nLanded-tip: tip1\nStranded: tip1..head1\n" +
		"Kept: effort/c1 c..h\nKept: effort/c2 c..h\n" +
		"Child: c1 critique Nits — obsolete: x\nChild: c2 critique Nits — obsolete: x"
	g := respinGraph(t, body)
	g.Seed(bd.Bead{ID: "c2", Kind: contract.KindCritique, Status: "closed", Title: "Tc1", Description: "body c2"})
	rg := newRespinGit()
	res, err := Respin(rg.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	a, b := supersededBy(t, "c1"), supersededBy(t, "c2")
	if a == "" || b == "" || a == b || len(membersOf(g, res.Checkpoint)) != 2 {
		t.Fatalf("c1 -> %q c2 -> %q members %v", a, b, membersOf(g, res.Checkpoint))
	}
	if want := [][2]string{{"c1", a}, {"c2", b}}; !slices.Equal(rg.adopted, want) {
		t.Errorf("adopted %v want %v", rg.adopted, want)
	}
}

func TestChildLineMarksADraftByItsStatus(t *testing.T) {
	k := bd.Bead{ID: "d", Kind: contract.KindBuild, Title: "T", Status: "deferred"}
	if l := ChildLine(k, "x"); !strings.HasSuffix(l, draftMark) {
		t.Errorf("draft unmarked: %q", l)
	}
	k.Status = "open"
	if l := ChildLine(k, "x"); strings.HasSuffix(l, draftMark) {
		t.Errorf("published child marked: %q", l)
	}
}

func TestRespinRerunCutsAtTheExistingReplayConflictsBase(t *testing.T) {
	g := respinGraph(t, remnantBody)
	rg := newRespinGit()
	rg.replay = git.Replay{Conflicts: []string{"a.txt"}}
	// a first run filed the respin and its Conflict at main1, then crashed before the cut
	g.Seed(
		bdtest.Draft("r", bd.Bead{ID: "new1", Kind: contract.KindCheckpoint, Title: "Respin of Cp", Container: true, CausedBy: "r", Parent: "init1"}),
		bd.Bead{ID: "m9", Kind: contract.KindConflict, Status: "open", Parent: "new1",
			Description: nami.ReplayConflictBody("r", "Cp", nami.ReplayRange{Mainline: "main1", Tip: "tip1", Head: "head1"})},
	)
	rg.mainline = "main2"
	s := rg.seams()
	s.Replay = func(tip, m, head string) (git.Replay, error) {
		t.Errorf("replayed against %s although the Conflict is already filed", m)
		return git.Replay{Conflicts: []string{"a.txt"}}, nil
	}
	if _, err := Respin(s, "r"); err != nil {
		t.Fatal(err)
	}
	if got := rg.cut["checkpoint/new1"]; got != "main1" {
		t.Errorf("cut at %q, want the Conflict's Base main1", got)
	}
}

func TestRespinCrashAfterSpawnLeavesADraftAndRerunPublishesItWithTheClose(t *testing.T) {
	g := respinGraph(t, remnantBody)
	rg := newRespinGit()
	boom := errors.New("boom")
	rg.cutErr = boom
	if _, err := Respin(rg.seams(), "r"); !errors.Is(err, boom) {
		t.Fatalf("err %v", err)
	}
	c := respinOfRun(t, g)
	if c.Status != "deferred" || !slices.Contains(c.Labels, "drafted-by:r") {
		t.Fatalf("respin not a Draft of the Remnant: %+v", c)
	}
	if g.Bead("r").Status == "closed" || g.Bead("r").CloseReason != "" {
		t.Fatalf("remnant %+v closed after crash", g.Bead("r"))
	}
	rg.cutErr = nil
	res, err := Respin(rg.seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	if res.Checkpoint != c.ID || len(g.CreatedByRun()) == 0 || g.Bead(c.ID).Status != "open" || g.Bead("r").CloseReason != "respun: "+c.ID {
		t.Errorf("res %+v respin %+v remnant close %q", res, g.Bead(c.ID), g.Bead("r").CloseReason)
	}
	for _, b := range g.CreatedByRun() {
		if b.Container && b.ID != c.ID {
			t.Errorf("a second respin container %s", b.ID)
		}
	}
}

func TestRespinRefusedByRenumberHoldCreatesNoDraft(t *testing.T) {
	g := respinGraph(t, remnantBody)
	g.Seed(bd.Bead{ID: "rn", Title: "Renumber", Kind: contract.KindCheckpoint, Status: "open", CausedBy: "cp"})
	if _, err := Respin(newRespinGit().seams(), "r"); err == nil {
		t.Fatal("respin not refused")
	}
	if len(g.CreatedByRun()) != 0 || len(g.ClosedByRun()) != 0 || g.Bead("r").CloseReason != "" {
		t.Errorf("created %v closed %v remnant close %q", g.CreatedByRun(), g.ClosedByRun(), g.Bead("r").CloseReason)
	}
}

// Spec D8, the Remnant respin site: the Checkpoint is stamped (by the real stamp) before
// its cut; an existing branch is never stamped; a Bead actor with no @<device> cuts bare.
func TestRespinCutStampsBeforeItCuts(t *testing.T) {
	for _, c := range []struct {
		name, actor   string
		branchExists  bool
		wantAtCut     bool // device:laptop on the respin when the cut runs
		wantAfterAny  bool // a device label on the respin afterwards
		wantCutCalled bool
	}{
		{"stamps before it cuts", "me@laptop", false, true, true, true},
		{"writes nothing when the branch exists", "me@laptop", true, false, false, false},
		{"cuts unstamped with no Device name", "bare", false, false, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := respinGraph(t, remnantBody)
			t.Cleanup(bd.PinActor(c.actor)) // after the graph: its stub pins its own actor
			rg := newRespinGit()
			if c.branchExists {
				g.Seed(bdtest.Draft("r", bd.Bead{ID: "new1", Kind: contract.KindCheckpoint, Title: "Respin of Cp", Container: true, CausedBy: "r", Parent: "init1"}))
				rg.branches["checkpoint/new1"] = true
			}
			s := rg.seams()
			var atCut []string
			cut := s.Cut
			s.Cut = func(name, base string) (bool, error) {
				if strings.HasPrefix(name, "checkpoint/") {
					atCut = g.Bead(strings.TrimPrefix(name, "checkpoint/")).Labels
				}
				return cut(name, base)
			}
			res, err := Respin(s, "r")
			if err != nil {
				t.Fatal(err)
			}
			b := g.Bead(res.Checkpoint)
			if got := slices.Contains(atCut, "device:laptop"); got != c.wantAtCut {
				t.Errorf("labels at the cut %v; device stamped = %v, want %v", atCut, got, c.wantAtCut)
			}
			if got := bd.DeviceStampOf(b) != ""; got != c.wantAfterAny {
				t.Errorf("labels after %v; stamped = %v, want %v", b.Labels, got, c.wantAfterAny)
			}
			if got := rg.cut["checkpoint/"+res.Checkpoint] != ""; got != c.wantCutCalled {
				t.Errorf("cut = %v, want %v", rg.cut, c.wantCutCalled)
			}
		})
	}
}

// Respin blocks an open after-build Errand by the respin once, and carries the before-land one as before.
func TestRespinBlocksAnAfterBuildErrandByTheRespin(t *testing.T) {
	g := respinGraph(t, remnantBody+"\n"+bd.FormatAfterBuildErrand("e2", "Walk it"))
	g.Seed(bd.Bead{ID: "e2", Kind: contract.KindErrand, Title: "Walk it", Status: "open"})
	res, err := Respin(newRespinGit().seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	cp := res.Checkpoint
	if got := g.Bead("e2").BlockedBy; !slices.Equal(got, []string{cp}) {
		t.Errorf("e2 blocked by %v, want [%s]", got, cp)
	}
	if slices.Contains(g.Bead(cp).BlockedBy, "e2") || !slices.Contains(g.Bead(cp).BlockedBy, "e1") {
		t.Errorf("respin blocked by %v, want e1 only", g.Bead(cp).BlockedBy)
	}
	if err := holdAfterBuildErrands(g.Bead("r"), cp); err != nil {
		t.Fatal(err)
	}
	if got := g.Bead("e2").BlockedBy; !slices.Equal(got, []string{cp}) {
		t.Errorf("re-run: e2 blocked by %v", got)
	}
}

// A respin re-binds each open Errand bound to the stranded Checkpoint, ordered or not; a
// closed one is untouched and a re-run leaves one checkpoint: label.
func TestRespinRebindsBoundErrands(t *testing.T) {
	g := respinGraph(t, remnantBody+"\n"+bd.FormatAfterBuildErrand("e2", "Walk it"))
	g.Seed(bd.Bead{ID: "e2", Kind: contract.KindErrand, Title: "Walk it", Status: "open", Labels: []string{"checkpoint:cp"}})
	g.Seed(bd.Bead{ID: "e3", Kind: contract.KindErrand, Title: "Free", Status: "open", Labels: []string{"checkpoint:cp"}})
	g.Seed(bd.Bead{ID: "e4", Kind: contract.KindErrand, Title: "Done", Status: "closed", Labels: []string{"checkpoint:cp"}})
	res, err := Respin(newRespinGit().seams(), "r")
	if err != nil {
		t.Fatal(err)
	}
	want := "checkpoint:" + res.Checkpoint
	for _, id := range []string{"e2", "e3"} {
		if got := g.Bead(id).Labels; !slices.Equal(got, []string{want}) {
			t.Errorf("%s labels %v, want [%s]", id, got, want)
		}
	}
	if got := g.Bead("e4").Labels; !slices.Equal(got, []string{"checkpoint:cp"}) {
		t.Errorf("closed e4 labels %v, want untouched", got)
	}
	if err := rebindBoundErrands("cp", res.Checkpoint); err != nil {
		t.Fatal(err)
	}
	if got := g.Bead("e3").Labels; !slices.Equal(got, []string{want}) {
		t.Errorf("re-run: e3 labels %v", got)
	}
}
