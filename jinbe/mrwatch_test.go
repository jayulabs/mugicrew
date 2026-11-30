package jinbe

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/forge"
	"jayulabs.org/mugicrew/git"
)

func openWatch() bd.Bead {
	return bd.Bead{ID: "ws-watch", Kind: contract.KindMRWatch, Status: "in_progress", Parent: "ws-cp", Description: "MR: !7\n"}
}

// watchTick is one MR Watch tick over an MR in state with count user notes.
func watchTick(t *testing.T, r *jinbeSeamRec, state string, count int, kids ...bd.Bead) error {
	t.Helper()
	r.mr = &forge.MR{IID: 7, State: state, Title: "Ship it", UserNotesCount: count}
	g := seedJinbe(t, r, openWatch(), append([]bd.Bead{openCheckpoint()}, r.landings...)...)
	r.rg = g
	for _, k := range kids {
		k.Parent = "ws-cp"
		g.Seed(k)
	}
	return reconcileMRWatch(g.Bead("ws-watch"))
}

func TestPendingLandingSpawnsOneMRWatchCopyingItsMR(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7, WebURL: "https://gl.example.com/ns/p/-/merge_requests/7"}}
	g := seedLandingRig(t, r, openLanding("cafef00d"), openCheckpoint())
	for range 2 {
		if err := reconcileLanding(g.Bead("ws-land")); err != nil {
			t.Fatal(err)
		}
	}
	var watches []bd.Bead
	for _, s := range r.spawned() {
		if s.Kind == contract.KindMRWatch {
			watches = append(watches, s)
		}
	}
	if len(watches) != 1 || !strings.HasPrefix(watches[0].Description, "MR: !7\nMR link: https://gl.example.com/ns/p/-/merge_requests/7") {
		t.Errorf("spawned %+v, want one mr-watch carrying MR: !7 and its MR link:", watches)
	}
}

func TestMRWatchSpawnsAForgeReviewForANoteBetweenLandings(t *testing.T) {
	r := &jinbeSeamRec{discussions: []forge.Discussion{plain("p1", note(20, 7, "why X?"))}}
	if err := watchTick(t, r, "opened", 1); err != nil {
		t.Fatal(err)
	}
	if got := spawnedReviews(t); len(got) != 1 || len(got[0].DiscoveredFrom) != 0 {
		t.Errorf("spawned %+v, want one Forge Review discovered from no Landing", got)
	}
}

func TestMRWatchSkipsWhileALandingIsPending(t *testing.T) {
	r := &jinbeSeamRec{landings: []bd.Bead{openLanding("cafef00d")}, discussions: []forge.Discussion{plain("p1", note(20, 7, "why X?"))}}
	if err := watchTick(t, r, "opened", 1); err != nil {
		t.Fatal(err)
	}
	if r.mrReads != 0 || len(spawnedReviews(t)) != 0 {
		t.Errorf("reads %d spawned %v, want none: mirrorMR reads the MR then", r.mrReads, spawnedReviews(t))
	}
}

func TestMRWatchHoldsAForgeRateLimit(t *testing.T) {
	r := &jinbeSeamRec{mrErr: forge.ErrRateLimited}
	g := seedLandingRig(t, r, openWatch(), openCheckpoint())
	if err := reconcileMRWatch(g.Bead("ws-watch")); err != nil {
		t.Errorf("err = %v, want the 429 held", err)
	}
	if body := g.Bead("ws-watch").Description; !strings.Contains(body, rateLimitedLine) {
		t.Errorf("Watch body %q, want the Rate limited: marker", body)
	}
	r2 := &jinbeSeamRec{mrErr: errors.New("boom")}
	g2 := seedLandingRig(t, r2, openWatch(), openCheckpoint())
	if err := reconcileMRWatch(g2.Bead("ws-watch")); err == nil {
		t.Error("other Forge errors must be returned")
	}
}

// A Watch whose pass closed it keeps its body: the Rate limited: cleanup after the close
// writes nothing (ADR 0430, mugicrew-jinbe-s-multi-writer-bodies-take-the-land-lock…, §2).
func TestClosedMRWatchKeepsItsBodyUnrewritten(t *testing.T) {
	w := openWatch()
	w.Description += "Rate limited: logged\n"
	g := seedLandingRig(t, &jinbeSeamRec{}, w, openCheckpoint())
	if err := bd.Close("ws-watch", "completed: merge request closed"); err != nil {
		t.Fatal(err)
	}
	before := g.Bead("ws-watch").Description
	if err := holdWatchRateLimited(g.Bead("ws-watch"), nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := g.Bead("ws-watch").Description; got != before {
		t.Errorf("closed Watch body %q, want it unrewritten %q", got, before)
	}
}

func TestLandedContainerClosesItsMRWatch(t *testing.T) {
	r := &jinbeSeamRec{threadKids: []bd.Bead{openWatch()}}
	stubJinbeSeams(t, r)
	if err := closeLanded(openCheckpoint(), "checkpoint/ws-cp", "landsha"); err != nil {
		t.Fatal(err)
	}
	i := slices.Index(r.closed(), "ws-watch")
	if i < 0 {
		t.Fatalf("closed %v, want the Watch", r.closed())
	}
	if r.reasons()[i] != "completed: container closed" {
		t.Errorf("reason %q, want completed: container closed", r.reasons()[i])
	}
}

func TestMRWatchClosesOutAFiledBeadBetweenLandings(t *testing.T) {
	r := &jinbeSeamRec{discussions: []forge.Discussion{thread(disc1, note(1, 5, "why X?"))}}
	if err := watchTick(t, r, "opened", 1, filed("ws-a", "closed", "not needed: by design", disc1+" 1")); err != nil {
		t.Fatal(err)
	}
	want := []string{"reply " + disc1 + " 🤖 mugicrew — ☑️ Closed · **Fix ws-a** (ws-a@jinbe)\n\n**Rationale:** not needed: by design\n" + marker("ws-a", "g00d", "jinbe"), "resolve " + disc1}
	if got := slices.DeleteFunc(slices.Clone(r.sends), func(s string) bool { return !strings.HasPrefix(s, "reply ") && !strings.HasPrefix(s, "resolve ") }); !slices.Equal(got, want) {
		t.Errorf("sends %q, want %q", got, want)
	}
	if got := r.rg.Bead("ws-a").Notes; got != "Closed out: "+disc1 {
		t.Errorf("ws-a notes %q, want its ledger line", got)
	}
}

const mrLinkURL = "https://gl.example.com/ns/p/-/merge_requests/7"

// A pending Landing's tick backfills MR link: on itself and on the open Watch, and a second
// tick (bodies now current) makes no write.
func TestPendingLandingBackfillsMRLinkOnItselfAndItsWatch(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7}, mr: &forge.MR{IID: 7, State: "opened", WebURL: mrLinkURL}, threadKids: []bd.Bead{openWatch()}}
	l := openLanding("cafef00d")
	l.Description += "\nMR: !7\n"
	g := seedLandingRig(t, r, l, openCheckpoint(), openWatch())
	if err := reconcileLanding(g.Bead("ws-land")); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"ws-land", "ws-watch"} {
		if got := git.RecordedMRLink(g.Bead(id).Description); got != mrLinkURL {
			t.Errorf("%s MR link = %q, want %q", id, got, mrLinkURL)
		}
	}
	// the same bodies, now carrying the line: no further write
	r.threadKids = []bd.Bead{g.Bead("ws-watch")}
	before := len(g.Calls())
	if err := reconcileLanding(g.Bead("ws-land")); err != nil {
		t.Fatal(err)
	}
	for _, c := range g.Calls()[before:] {
		if strings.Contains(c, "SetField") && (strings.Contains(c, "ws-land") || strings.Contains(c, "ws-watch")) {
			t.Errorf("second tick wrote: %s", c)
		}
	}
}

// A Watch with no pending Landing backfills its own MR link: on an open MR.
func TestMRWatchBackfillsMRLinkWithoutAPendingLanding(t *testing.T) {
	r := &jinbeSeamRec{}
	r.mr = &forge.MR{IID: 7, State: "opened", WebURL: mrLinkURL}
	g := seedLandingRig(t, r, openWatch(), openCheckpoint())
	if err := reconcileMRWatch(g.Bead("ws-watch")); err != nil {
		t.Fatal(err)
	}
	if got := git.RecordedMRLink(g.Bead("ws-watch").Description); got != mrLinkURL {
		t.Errorf("Watch MR link = %q, want %q", got, mrLinkURL)
	}
}

// A failed backfill write warns and neither fails the Watch's nor the Landing's reconcile.
func TestMRLinkBackfillWriteFailureDoesNotFailTheReconcile(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7}, mr: &forge.MR{IID: 7, State: "opened", WebURL: mrLinkURL}, threadKids: []bd.Bead{openWatch()}}
	l := openLanding("cafef00d")
	l.Description += "\nMR: !7\nChecked: forgesha\n" // the trial has nothing to record: the link write is the only one that fails
	g := seedLandingRig(t, r, l, openCheckpoint(), openWatch())
	g.FailOn("SetField", "ws-land", errors.New("bd down"))
	g.FailOn("SetField", "ws-watch", errors.New("bd down"))
	if err := reconcileLanding(g.Bead("ws-land")); err != nil {
		t.Errorf("Landing reconcile = %v, want nil", err)
	}
	if err := reconcileMRWatch(g.Bead("ws-watch")); err != nil {
		t.Errorf("Watch reconcile = %v, want nil", err)
	}
}

// lateWatch runs one Watch tick over a container in status (a closed one with landings),
// an MR in state, and the filed kids; closed-out notes land on the kids as they are written.
func lateWatch(t *testing.T, r *jinbeSeamRec, status, state string, kids ...bd.Bead) error {
	t.Helper()
	cp := openCheckpoint()
	cp.Status = status
	return lateWatchOf(t, r, cp, state, kids...)
}

// lateWatchSeed is appended to the Watch's body before a late tick (lines it already holds).
var lateWatchSeed string

// bodies is the description each bead holds, rewritten as lateWatchOf's updateBody stand-in is called.
type bodies map[string]string

// lateWatchOf is lateWatch over the container cp itself.
func lateWatchOf(t *testing.T, r *jinbeSeamRec, cp bd.Bead, state string, kids ...bd.Bead) error {
	t.Helper()
	_, err := lateWatchBodies(t, r, cp, state, kids...)
	return err
}

// lateWatchBodies is lateWatchOf that also returns the container's and the Watch's description as the tick leaves them.
func lateWatchBodies(t *testing.T, r *jinbeSeamRec, cp bd.Bead, state string, kids ...bd.Bead) (bodies, error) {
	t.Helper()
	g, err := lateWatchGraph(t, r, cp, state, kids...)
	return bodies{cp.ID: g.Bead(cp.ID).Description, "ws-watch": g.Bead("ws-watch").Description}, err
}

// lateWatchGraph is lateWatchOf that also returns the graph the tick ran over.
func lateWatchGraph(t *testing.T, r *jinbeSeamRec, cp bd.Bead, state string, kids ...bd.Bead) (*bdtest.Fake, error) {
	t.Helper()
	return lateWatchGraphWith(t, r, cp, state, nil, kids...)
}

// lateWatchGraphWith is lateWatchGraph with arm run on the seeded graph before the tick, to inject a fault.
func lateWatchGraphWith(t *testing.T, r *jinbeSeamRec, cp bd.Bead, state string, arm func(*bdtest.Fake), kids ...bd.Bead) (*bdtest.Fake, error) {
	t.Helper()
	r.mr = &forge.MR{IID: 7, State: state, SHA: "pushed", UserNotesCount: 1, WebURL: mrLinkURL}
	r.threadKids = kids
	w := openWatch()
	w.Description += lateWatchSeed
	// the container and the Claimed Watch live on a seeded graph: the Watch's lines, the
	// container's clearing and the abandoned-MR Signal reach it, the legs still on updateBody
	// write onto the same graph
	g := seedLandingRig(t, r, w, cp)
	oHas, oFetch, oReach := hasCommit, fetchCommit, isReachable
	t.Cleanup(func() {
		hasCommit, fetchCommit, isReachable = oHas, oFetch, oReach
	})
	hasCommit = func(git.Repo, string) bool { return true }
	fetchCommit = func(git.Repo, string) error { return nil }
	isReachable = func(git.Repo, string, string) bool { return r.reachable }
	if arm != nil {
		arm(g)
	}
	return g, reconcileMRWatch(g.Bead("ws-watch"))
}

func landedLanding(sha string) bd.Bead {
	l := openLanding("cafef00d")
	l.Status, l.CloseReason, l.Closed = "closed", "landed: "+sha, testNow
	return l
}

func TestMRWatchStaysOpenWhileAFiledBeadIsOwedThenClosesWithItsReason(t *testing.T) {
	for _, c := range []struct{ status, state, reason string }{
		{"closed", "opened", "completed: container closed"},
		{"open", "merged", "completed: merge request merged"},
		{"open", "closed", "completed: merge request closed"},
	} {
		open := filed("ws-a", "open", "", disc1+" 1")
		r := &jinbeSeamRec{discussions: []forge.Discussion{thread(disc1, note(1, 5, "x"))}}
		if err := lateWatch(t, r, c.status, c.state, open); err != nil {
			t.Fatal(err)
		}
		if len(r.closed()) != 0 || len(r.reviewSpawned()) != 0 {
			t.Errorf("%+v: closed %v spawned %v, want the Watch open and no Forge Review", c, r.closed(), r.reviewSpawned())
		}
		done := filed("ws-a", "closed", "not needed: by design", disc1+" 1")
		r = &jinbeSeamRec{discussions: []forge.Discussion{thread(disc1, note(1, 5, "x"))}}
		if err := lateWatch(t, r, c.status, c.state, done); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(r.closed(), []string{"ws-watch"}) || r.reasons()[0] != c.reason {
			t.Errorf("%+v: closed %v %v, want the Watch closed %q once closed out", c, r.closed(), r.reasons(), c.reason)
		}
		if len(replies(r)) != 1 || len(r.reviewSpawned()) != 0 {
			t.Errorf("%+v: replies %q spawned %v, want one reply and no Forge Review", c, replies(r), r.reviewSpawned())
		}
	}
}

func TestMRWatchLandedLatePassReadsTrailersFromTheTip(t *testing.T) {
	r := &jinbeSeamRec{landedTip: "tip5678", reachable: true, integrateSHA: "abcdef123456", landings: []bd.Bead{landedLanding("merge1234")}, discussions: []forge.Discussion{thread(disc1, note(1, 5, "x"))}}
	if err := lateWatch(t, r, "closed", "merged", filed("ws-a", "closed", "renamed", disc1+" 1")); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.trailerRefs, []string{"tip5678"}) {
		t.Errorf("trailer read from %q, want the Tip, the container branch being gone", r.trailerRefs)
	}
	if got := replies(r); len(got) != 1 || !strings.Contains(got[0], "fixed in abcdef12") {
		t.Errorf("replies %q, want one naming the fix", got)
	}
	if !slices.Equal(r.closed(), []string{"ws-watch"}) {
		t.Errorf("closed %v, want the Watch", r.closed())
	}
}

func TestMRWatchSweptLatePassMakesAnUnpushedCommitDueAtOnce(t *testing.T) {
	r := &jinbeSeamRec{integrateSHA: "abcdef123456", discussions: []forge.Discussion{thread(disc1, note(1, 5, "x"))}}
	if err := lateWatch(t, r, "closed", "opened", filed("ws-a", "closed", "renamed", disc1+" 1")); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.trailerRefs, []string{"checkpoint/ws-cp"}) {
		t.Errorf("trailer read from %q, want the kept container branch", r.trailerRefs)
	}
	if got := replies(r); len(got) != 1 {
		t.Errorf("replies %q, want one reply though the commit was never pushed", got)
	}
}

func TestMRWatchSweptLatePassWithTheBranchGoneClosesOutWithNoFix(t *testing.T) {
	r := &jinbeSeamRec{branchGone: true, integrateSHA: "abcdef123456", discussions: []forge.Discussion{thread(disc1, note(1, 5, "x"))}}
	if err := lateWatch(t, r, "closed", "opened", filed("ws-a", "closed", "renamed", disc1+" 1")); err != nil {
		t.Fatal(err)
	}
	if len(r.trailerRefs) != 0 {
		t.Errorf("trailer read from %q, want no read of a deleted branch", r.trailerRefs)
	}
	if got := replies(r); len(got) != 1 || strings.Contains(got[0], "abcdef12") {
		t.Errorf("replies %q, want one reply showing no sha", got)
	}
}

// brokenReply is a late pass's one filed child whose reply the Forge refuses.
func brokenReply() *jinbeSeamRec {
	return &jinbeSeamRec{replyErr: errors.New("403 locked"), discussions: []forge.Discussion{thread(disc1, note(1, 5, "x"))}}
}

func closedContainer(closedAgo time.Duration) bd.Bead {
	cp := openCheckpoint()
	cp.Status, cp.Closed = "closed", testNow.Add(-closedAgo)
	cp.Description = contract.CloseOutsDuePrefix + "1\n" + contract.CloseOutsFailingPrefix + "1: old\nSpec: ws-spec\n"
	return cp
}

func TestMRWatchLatePassWritesTheCloseOutLinesOnTheWatchAndClearsTheContainers(t *testing.T) {
	held, err := lateWatchBodies(t, brokenReply(), closedContainer(time.Hour), "opened", filed("ws-a", "closed", "done", disc1+" 1"))
	if err != nil {
		t.Fatalf("a late failure is recorded and retried, not returned: %v", err)
	}
	if !strings.Contains(held["ws-watch"], contract.CloseOutsFailingPrefix+"1: 403 locked") {
		t.Errorf("Watch body %q, want the failing line", held["ws-watch"])
	}
	if held["ws-cp"] != "Spec: ws-spec\n" {
		t.Errorf("container body %q, want its close-out lines removed", held["ws-cp"])
	}
}

func TestMRWatchLateFailureUnderALandedContainerIsRecordedNotReturned(t *testing.T) {
	r := brokenReply()
	r.landings = []bd.Bead{landedLanding("merge1234")}
	held, err := lateWatchBodies(t, r, closedContainer(time.Hour), "merged", filed("ws-a", "closed", "done", disc1+" 1"))
	if err != nil || !strings.Contains(held["ws-watch"], contract.CloseOutsFailingPrefix+"1:") || len(r.closed()) != 0 {
		t.Errorf("err %v body %q closed %v, want the failure on the Watch, nothing returned, the Watch open", err, held["ws-watch"], r.closed())
	}
}

func TestMRWatchLateRateLimitIsHeldNotReturned(t *testing.T) {
	r := brokenReply()
	r.replyErr = forge.ErrRateLimited
	if err := lateWatchOf(t, r, closedContainer(time.Hour), "opened", filed("ws-a", "closed", "done", disc1+" 1")); err != nil {
		t.Errorf("err = %v, want the 429 held", err)
	}
}

func TestMRWatchOpenContainerStillReturnsAMergedFailure(t *testing.T) {
	r := brokenReply()
	r.landings = []bd.Bead{landedLanding("merge1234")}
	cp := openCheckpoint()
	if err := lateWatchOf(t, r, cp, "merged", filed("ws-a", "closed", "done", disc1+" 1")); !errors.Is(err, r.replyErr) {
		t.Errorf("err = %v, want the failure returned to hold the open container", err)
	}
}

func TestMRWatchAbandonsAfterSevenDaysFilingOneSignal(t *testing.T) {
	r := brokenReply()
	cp := closedContainer(7 * 24 * time.Hour)
	kid := filed("ws-a", "closed", "done", disc1+" 1")
	g, err := lateWatchGraph(t, r, cp, "opened", kid)
	if err != nil {
		t.Fatal(err)
	}
	sigs, err := g.Edges("ws-watch", bd.Up, "discovered-from")
	if err != nil || len(sigs) != 1 {
		t.Fatalf("Signals %v err %v, want one", sigs, err)
	}
	sig := g.Bead(sigs[0].ID)
	carried := "abandoned: close-outs still failing; carried by " + sig.ID
	if !slices.Equal(r.closed(), []string{"ws-watch"}) || r.reasons()[0] != carried {
		t.Errorf("closed %v %v, want the Watch closed carried by the Signal", r.closed(), r.reasons())
	}
	if sig.Title != "Ship the thing: close-outs abandoned on !7" || sig.Parent != "" || sig.Kind != contract.KindSignal {
		t.Errorf("Signal %q parent %q kind %q, want the titled, unparented Signal", sig.Title, sig.Parent, sig.Kind)
	}
	for _, want := range []string{"swept", "!7", mrLinkURL, "ws-a", disc1, "403 locked", "Fix:"} {
		if !strings.Contains(sig.Description, want) {
			t.Errorf("body %q lacks %q", sig.Description, want)
		}
	}
	if w := g.Bead("ws-watch").Description; !strings.Contains(w, contract.CloseOutsFailingPrefix+"1:") {
		t.Errorf("Watch body %q, want its lines kept beside the close reason", w)
	}
	// a retry (the close failed after filing) dedups by title
	g.Mutate("ws-watch", func(b *bd.Bead) { b.Status, b.CloseReason = "in_progress", "" })
	if err := reconcileMRWatch(g.Bead("ws-watch")); err != nil {
		t.Fatal(err)
	}
	if sigs, _ := g.Edges("ws-watch", bd.Up, "discovered-from"); len(sigs) != 1 || len(r.reasons()) != 1 || r.reasons()[0] != carried {
		t.Errorf("Signals %v reasons %v, want still one Signal and the same carrier", sigs, r.reasons())
	}
}

// The abandoned-MR Signal is born under the Watch's claim: under an unheld Watch the fake
// refuses it and the Watch stays open.
func TestMRWatchAbandonUnderAnUnheldWatchIsRefused(t *testing.T) {
	rec := &refusals{TB: t}
	r := brokenReply()
	r.mr = &forge.MR{IID: 7, State: "opened", SHA: "pushed", UserNotesCount: 1, WebURL: mrLinkURL}
	r.threadKids = []bd.Bead{filed("ws-a", "closed", "done", disc1+" 1")}
	g := bdtest.New(rec, openWatch(), closedContainer(8*24*time.Hour)) // the Watch is not Claimed
	stubJinbeSeamsOver(t, r, g)
	hasCommit, fetchCommit = func(git.Repo, string) bool { return true }, func(git.Repo, string) error { return nil }
	t.Cleanup(func() { hasCommit, fetchCommit = git.Repo.HasCommit, git.Repo.FetchCommit })
	if err := reconcileMRWatch(g.Bead("ws-watch")); err == nil || len(rec.errs) == 0 || len(r.closed()) != 0 {
		t.Errorf("err %v refusals %q closed %v, want the refusal returned and the Watch open", err, rec.errs, r.closed())
	}
}

func TestMRWatchDoesNotAbandonBeforeSevenDays(t *testing.T) {
	r := brokenReply()
	g, err := lateWatchGraph(t, r, closedContainer(7*24*time.Hour-time.Minute), "opened", filed("ws-a", "closed", "done", disc1+" 1"))
	if err != nil {
		t.Fatal(err)
	}
	if sigs, _ := g.Edges("ws-watch", bd.Up, "discovered-from"); len(sigs) != 0 || len(r.closed()) != 0 {
		t.Errorf("Signals %v closed %v, want the Watch left polling", sigs, r.closed())
	}
}

func TestMRWatchStaysOpenWhenFilingTheAbandonSignalFails(t *testing.T) {
	r := brokenReply()
	notFiled := errors.New("bd down")
	r.mr = &forge.MR{IID: 7, State: "opened", SHA: "pushed", UserNotesCount: 1, WebURL: mrLinkURL}
	cp := closedContainer(8 * 24 * time.Hour)
	g, err := lateWatchGraphWith(t, r, cp, "opened", func(g *bdtest.Fake) { g.FailOn("Create", "*", notFiled) }, filed("ws-a", "closed", "done", disc1+" 1"))
	if sigs, _ := g.Edges("ws-watch", bd.Up, "discovered-from"); err == nil || len(r.closed()) != 0 || len(sigs) != 0 {
		t.Errorf("err %v closed %v, want the failure returned before the close", err, r.closed())
	}
}

func TestMRWatchNothingOwedCloseClearsItsLines(t *testing.T) {
	r := &jinbeSeamRec{discussions: []forge.Discussion{thread(disc1, note(1, 5, "x"))}}
	cp := closedContainer(time.Hour)
	lateWatchSeed = contract.CloseOutsFailingPrefix + "1: 403 locked\n"
	t.Cleanup(func() { lateWatchSeed = "" })
	held, err := lateWatchBodies(t, r, cp, "opened", filed("ws-a", "closed", "done", disc1+" 1"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.closed(), []string{"ws-watch"}) || strings.Contains(held["ws-watch"], "Close-outs") {
		t.Errorf("closed %v body %q, want the Watch closed with no lines", r.closed(), held["ws-watch"])
	}
}

const waitingPacket = "Commit: abc\nMR: !7\n\n### Approval History\n\nfirst Approval.\n\n## The advisory note\n\nok\n"

// waitingBody is the body waitingApproval carries; a test swaps it for another packet.
var waitingBody = waitingPacket

func waitingApproval() bd.Bead {
	return bd.Bead{ID: "ws-ap", Kind: contract.KindApproval, Status: "open", Parent: "ws-cp", Description: waitingBody}
}

// undraftTick is one Watch tick over an opened MR whose draft flag is draft, with the container's
// waiting Approval; it returns the Approval's body as last written.
func undraftTick(t *testing.T, r *jinbeSeamRec, draft bool, kids ...bd.Bead) (*jinbeSeamRec, string) {
	t.Helper()
	r.mr = &forge.MR{IID: 7, State: "opened", Title: "Ship it", Draft: draft}
	return watchOverApproval(t, r, openCheckpoint(), kids...)
}

// watchOverApproval is one Watch tick over cp with its waiting Approval, on a seeded graph; it
// returns the Approval's body as the tick leaves it.
func watchOverApproval(t *testing.T, r *jinbeSeamRec, cp bd.Bead, kids ...bd.Bead) (*jinbeSeamRec, string) {
	t.Helper()
	ap := waitingApproval()
	r.threadKids = append([]bd.Bead{ap}, kids...)
	g := seedLandingRig(t, r, openWatch(), cp, ap)
	if err := reconcileMRWatch(g.Bead("ws-watch")); err != nil {
		t.Fatal(err)
	}
	return r, g.Bead(ap.ID).Description
}

func TestMRWatchLeavesAnApprovalWaitingWhileItsMRIsDraft(t *testing.T) {
	r, body := undraftTick(t, &jinbeSeamRec{}, true)
	if len(r.closed()) != 0 || body != waitingPacket {
		t.Errorf("closed %v body %q, want the Approval left waiting", r.closed(), body)
	}
}

func TestMRWatchClosesAWaitingApprovalApprovedOnceItsMRIsUndrafted(t *testing.T) {
	r, body := undraftTick(t, &jinbeSeamRec{}, false)
	if !slices.Equal(r.closed(), []string{"ws-ap"}) || r.reasons()[0] != "approved" {
		t.Errorf("closed %v %v, want the Approval closed approved", r.closed(), r.reasons())
	}
	want := "Commit: abc\nMR: !7\n\n### Approval History\n\nfirst Approval.\napproved (un-drafted on GitLab)\n\n## The advisory note\n\nok\n"
	if body != want {
		t.Errorf("body %q, want %q", body, want)
	}
}

func TestMRWatchDoesNotCreditTheHumanWithAnAutoApprovedApprovalsUndraft(t *testing.T) {
	autoBody := "Commit: abc\nMR: !7\n\n### Approval History\n\nauto-approved (AFK, Workspace auto-approve on)\nMR: !7\n"
	o := waitingBody
	waitingBody = autoBody
	t.Cleanup(func() { waitingBody = o })
	r, body := undraftTick(t, &jinbeSeamRec{}, false)
	if !slices.Equal(r.closed(), []string{"ws-ap"}) || body != autoBody {
		t.Errorf("closed %v body %q, want the Approval closed with its History untouched", r.closed(), body)
	}
}

func TestMRWatchHoldsAnUndraftApprovalWhileAPivotIsOpen(t *testing.T) {
	r := &jinbeSeamRec{pivots: []bd.Bead{{ID: "p1", Kind: contract.KindPivot, Status: "open"}}}
	r, body := undraftTick(t, r, false)
	if len(r.closed()) != 0 || body != waitingPacket {
		t.Errorf("closed %v body %q, want the close held by the pivot", r.closed(), body)
	}
}

// mergedTick is one Watch tick over a merged MR with the container's waiting Approval.
func mergedTick(t *testing.T, r *jinbeSeamRec) (*jinbeSeamRec, string) {
	t.Helper()
	r.mr = &forge.MR{IID: 7, State: forge.StateMerged, Title: "Ship it"}
	return watchOverApproval(t, r, openCheckpoint())
}

func TestMRWatchClosesAWaitingApprovalApprovedWhenItsMRIsMerged(t *testing.T) {
	r, body := mergedTick(t, &jinbeSeamRec{})
	if !slices.Contains(r.closed(), "ws-ap") || r.reasons()[slices.Index(r.closed(), "ws-ap")] != "approved" {
		t.Errorf("closed %v %v, want the Approval closed approved", r.closed(), r.reasons())
	}
	if !strings.Contains(body, "first Approval.\napproved (un-drafted on GitLab)\n") {
		t.Errorf("body %q, want the History ended", body)
	}
}

func TestMRWatchClosesAWaitingApprovalOfAMergedMRPastAnOpenPivot(t *testing.T) {
	r, body := mergedTick(t, &jinbeSeamRec{pivots: []bd.Bead{{ID: "p1", Kind: contract.KindPivot, Status: "open"}}})
	if !slices.Contains(r.closed(), "ws-ap") || !strings.Contains(body, mergedPastPivotLine) {
		t.Errorf("closed %v body %q, want the Approval closed with the past-pivot line", r.closed(), body)
	}
}

func TestMRWatchStillTurnsACommentOnADraftMRIntoACritique(t *testing.T) {
	r := &jinbeSeamRec{discussions: []forge.Discussion{plain("p1", note(20, 7, "why X?"))}}
	r.mr = &forge.MR{IID: 7, State: "opened", Title: "Ship it", Draft: true, UserNotesCount: 1}
	g := seedJinbe(t, r, openWatch(), openCheckpoint())
	if err := reconcileMRWatch(g.Bead("ws-watch")); err != nil {
		t.Fatal(err)
	}
	if got := spawnedReviews(t); len(got) != 1 {
		t.Errorf("spawned %+v, want one Forge Review for the Draft MR's comment", got)
	}
}

func TestEndApprovalHistoryIsIdempotent(t *testing.T) {
	once := bd.EndApprovalHistory(waitingPacket, undraftedLine)
	if twice := bd.EndApprovalHistory(once, undraftedLine); twice != once {
		t.Errorf("second write %q, want %q", twice, once)
	}
}

// closedDraftTick is one Watch tick over a closed Draft MR with the container's waiting Approval,
// on the graph g, which it seeds when nil.
func closedDraftTick(t *testing.T, r *jinbeSeamRec, g *bdtest.Fake, cp bd.Bead) *bdtest.Fake {
	t.Helper()
	ap := waitingApproval()
	r.mr = &forge.MR{IID: 7, State: "closed", Draft: true, WebURL: "https://gl/p/-/merge_requests/7"}
	r.threadKids = []bd.Bead{ap}
	if g == nil {
		g = seedLandingRig(t, r, openWatch(), cp, ap)
	} else {
		stubJinbeGitSeams(t, r)
	}
	if err := reconcileMRWatch(g.Bead("ws-watch")); err != nil {
		t.Fatal(err)
	}
	return g
}

func TestMRWatchHoldsTheCheckpointOnceWhenAWaitingApprovalsDraftMRIsClosed(t *testing.T) {
	r := &jinbeSeamRec{}
	g := closedDraftTick(t, r, nil, openCheckpoint())
	closedDraftTick(t, r, g, openCheckpoint())
	holds := holdsOn(t, "ws-cp")
	if len(holds) != 1 || holds[0].Parent != "" || !strings.Contains(holds[0].Description, "Closed MR: !7") {
		t.Fatalf("holds %+v, want one Brook Task keyed on the closed MR", holds)
	}
	if !strings.Contains(holds[0].Description, "the waiting Approval resumes on a reopened MR, or the Checkpoint is abandoned") {
		t.Errorf("body %q lacks the Approval wording", holds[0].Description)
	}
	if len(r.closed()) != 0 {
		t.Errorf("closed %v, want the Approval and the Watch left open", r.closed())
	}
}

func TestMRWatchResumesTheWaitOnAReopenedDraftMR(t *testing.T) {
	r, _ := undraftTick(t, &jinbeSeamRec{}, false)
	if !slices.Equal(r.closed(), []string{"ws-ap"}) {
		t.Errorf("closed %v, want the Approval closed approved after reopen and un-draft", r.closed())
	}
}

func chartContainer() bd.Bead {
	return bd.Bead{ID: "ws-cp", Kind: contract.KindChart, Title: "Chart it", Status: "open"}
}

func TestMRWatchClosesAChartsWaitingApprovalApprovedOnceItsMRIsUndrafted(t *testing.T) {
	r := &jinbeSeamRec{mr: &forge.MR{IID: 7, State: forge.StateOpened, Draft: false}}
	r, body := watchOverApproval(t, r, chartContainer())
	if !slices.Equal(r.closed(), []string{"ws-ap"}) || r.reasons()[0] != "approved" || !strings.Contains(body, "first Approval.\napproved (un-drafted on GitLab)\n") {
		t.Errorf("closed %v %v body %q, want the Chart's Approval closed approved", r.closed(), r.reasons(), body)
	}
}

func TestMRWatchHoldsAChartWithChartWordingWhenItsDraftMRIsClosed(t *testing.T) {
	r := &jinbeSeamRec{}
	closedDraftTick(t, r, nil, chartContainer())
	holds := holdsOn(t, "ws-cp")
	if len(holds) != 1 || !strings.Contains(holds[0].Description, "or the Chart is abandoned") || strings.Contains(holds[0].Description, "Checkpoint") {
		t.Errorf("holds %+v, want one Brook Task in Chart wording", holds)
	}
	if len(r.closed()) != 0 {
		t.Errorf("closed %v, want the Approval and the Watch left open", r.closed())
	}
}

// bd refuses a plain close of a landed Checkpoint over a running child; the Remnant it files
// holds on that child and the container force-closes landed over it.
func TestLandedContainerWithARunningChildClosesLandedOverIt(t *testing.T) {
	r := &jinbeSeamRec{kids: []bd.Bead{{ID: "ws-run", Kind: contract.KindBuild, Status: "in_progress", Parent: "ws-cp"}}}
	g := bdtest.New(t,
		bdtest.Claimed(bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint}),
		bd.Bead{ID: "ws-run", Kind: contract.KindBuild, Status: "in_progress", Parent: "ws-cp"})
	stubJinbeSeamsOver(t, r, g)
	if err := closeLanded(openCheckpoint(), "checkpoint/ws-cp", "landsha"); err != nil {
		t.Fatalf("closeLanded = %v, want a force close over the running child", err)
	}
	if b, _ := g.Show("ws-cp"); b.Status != "closed" || b.CloseReason != "landed: landsha" {
		t.Errorf("container %s %q, want closed landed: landsha", b.Status, b.CloseReason)
	}
	if !slices.Equal(r.rem.blocks(), []string{r.rem.remnant().ID + " <- ws-run"}) {
		t.Errorf("blocks %v, want the Remnant held on the running child", r.rem.blocks())
	}
}
