package jinbe

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/cfglayer"
	"jayulabs.org/mugicrew/contexts/cutsitetest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/forge"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/git/gittest"
	"jayulabs.org/mugicrew/looplock"
	"jayulabs.org/mugicrew/nami"
	"jayulabs.org/mugicrew/promptguard"
)

type stubCtx struct{}

func (stubCtx) Harness() contract.Harness { return nil }

// closedBeforeMR asserts no bead was closed when the MR was: forgeCloseMR reads the graph's
// closed count at the moment it runs, so the order is read off the graph, not a call list.
func (r *jinbeSeamRec) closedBeforeMR(t *testing.T) {
	t.Helper()
	if len(r.closedAtMR) != 1 || r.closedAtMR[0] != 0 {
		t.Errorf("beads closed when the MR was closed = %v, want the MR first: none", r.closedAtMR)
	}
}

// jinbeSeamRec captures the bd/git legs so the tests can assert the approvedAtHead
// gate, the land-trailer idempotency roll-forward, and the conflict-raise path
// without live bd/git. Mirrors usoppSeamRec.
type jinbeSeamRec struct {
	claimCheckpoint bool                // the rig seeds ws-cp Claimed: only Checkpoint-handler tests, never a Landing, MR Watch or Rollback leg's
	trailerLanded   bool                // landedBase(checkpointTrailer) succeeds → already landed
	foreign         *git.ForeignLanding // non-nil → landedBase refuses a foreign land
	landedErr       error               // non-nil → landedBase fails with it (not a miss)
	approvalBody    string              // one closed Approval's body; "" → no closed Approval (single-approval shorthand)
	approvalBodies  []string            // >1 closed Approval bodies in creation order; wins over approvalBody
	rewritten       bool                // the landed Tip: is not an ancestor of head
	head            string              // the checkpoint branch tip approvedAtHead compares the pin to
	landErr         error               // non-nil → git.Land failure (a *git.RebaseConflict raises a bead)
	landed          []string            // branches landBranch was called for
	strategyErr     error               // non-nil → landStrategy fails (an unusable land_strategy)
	landings        []bd.Bead           // the container's Landings landingsOf returns
	kids            []bd.Bead           // the Checkpoint's children ReviewDue reads; a spawn adds an open one
	efforts         *git.EffortSet      // ids holding effort/<id>
	pivots          []bd.Bead           // the Checkpoint's open pivots
	blockers        []bd.Bead           // the Checkpoint's open incoming blockers (the land hold)

	gated           bool               // land_strategy resolves to local (the gate applies to a Checkpoint)
	push            bool               // with gated: land_strategy resolves to push, not local
	pushFetches     int                // fetchPush calls
	pushFetchErr    error              // non-nil → fetchPush fails
	pushLands       int                // landBranch calls carrying the push strategy
	composeErr      error              // non-nil → composeLanding fails
	gateErr         error              // non-nil → gateBuild fails
	landErrs        []error            // gated: sameBaseLand outcomes per attempt, then success
	composes        int                // composeLanding calls
	composeSubjects []string           // the land subject composeLanding saw per call
	composePackets  []string           // the Decision Packet composeLanding saw per call
	composePins     []string           // composeLanding's pin per call (default r.head); a moved container
	gates           int                // gateBuild calls
	sbLands         int                // landBranch calls carrying the same-base strategy
	fetches         int                // fetchForge calls
	presentation    git.MRPresentation // the presentation pinnedGitlab last received (nestedGitlab)
	fetchRepos      []git.Repo         // the repo each fetchForge call named
	projects        []forge.Project    // the project each Forge seam call named, in order
	fetchErr        error              // non-nil → fetchForge fails
	fetchLands      bool               // a successful fetch brings the trailer onto main
	landsOnFetch    int                // the Nth fetch (1-based) brings the trailer onto main
	mr              *forge.MR          // forgeMR's snapshot
	mrErr           error              // non-nil → forgeMR fails
	mrReads         int                // forgeMR calls
	descAsserts     []string           // pins forgeAssertDesc was asked to assert
	jobReads        int                // forgeJobs calls
	assertErr       error              // non-nil → forgeAssertDesc fails
	retries         []int              // forgeRetry calls, one per POST
	jobs            []forge.Job
	retryErr        error // non-nil → forgeRetry fails
	jobsErr         error // non-nil → forgeJobs fails
	targetSHA       string
	sourceSHA       string // forgeSource: the merged-results commit's second parent
	landedTip       string // the Tip: of the landed squash; "" → none

	discussions     []forge.Discussion // forgeDiscussions' answer
	discussionsErr  error
	discussionsRead bool      // forgeDiscussions was called
	discussionGETs  int       // forgeDiscussions calls
	threadKids      []bd.Bead // the container's children of the asked kind, any status (Forge Reviews)
	sends           []string  // "reply <disc> <body>" / "resolve <disc>", in order
	replyErr        error
	resolveErr      error
	integrateSHA    string        // newestByTrailer's answer
	trailerRefs     []string      // the ref each newestByTrailer read was given
	branchGone      bool          // hasBranch answers false
	reachable       bool          // isReachable's answer in the late-pass tests
	awards          []string      // "<noteID> <emoji>" forgeAward was asked for, in order
	awardErrs       map[int]error // per-note forgeAward failure

	probeErr   error      // the pre-review conflict probe's verdict: nil clean, *RebaseConflict/*NumberClash, else a git failure
	probeCalls int        // conflict probes run
	probeRepos []git.Repo // the repo each probe's base was resolved in

	clashes   []git.PostLandClash // postLandClashes' answer: the landed container is the later side
	clashErr  error
	clashRead int // postLandClashes calls

	landedEmpty bool   // commitEmpty's answer: the landed commit is an empty trailer commit
	mergeSha    string // the merge sha the container's Hold Errand records; "" seeds none (stubRenumber)
	clashMerge  string // the merge sha postLandClashes was last passed

	openMR     *forge.MR // forgeFindOpenMR's answer: the MR open on the branch, nil when none
	findErr    error     // non-nil → forgeFindOpenMR fails
	closeMRErr error     // non-nil → forgeCloseMR fails
	mrsClosed  []int     // forgeCloseMR iids

	rem *remRec // the Remnant leg's recorder (stubRemnantSeams)

	rg         *bdtest.Fake // the rig's bdtest graph (stubJinbeBdSeams)
	closedAtMR []int        // the graph's closed-bead count each time forgeCloseMR ran
}

// stubJinbeSeams fakes jinbe's git, forge and session seams over a bdtest graph the rig seeds
// from r (rig_test.go), its writes recorded back onto r. A test with its own graph takes
// seedJinbe, stubJinbeSeamsOver or stubJinbeGitSeams.
func stubJinbeSeams(t *testing.T, r *jinbeSeamRec) {
	t.Helper()
	stubJinbeGitSeams(t, r)
	stubJinbeBdSeams(t, r)
}

// seedJinbe installs a bdtest graph seeded with the dispatched bead, claimed, plus any others,
// and stubs only the git, forge and session half of the rig.
func seedJinbe(t *testing.T, r *jinbeSeamRec, dispatched bd.Bead, rest ...bd.Bead) *bdtest.Fake {
	t.Helper()
	g := bdtest.New(t, append([]bd.Bead{bdtest.Claimed(dispatched)}, rest...)...)
	stubJinbeGitSeams(t, r)
	return g
}

// stubJinbeGitSeams fakes jinbe's git, forge, session, clock and config seams. It is usable on
// its own beside a seeded bdtest graph.
func stubJinbeGitSeams(t *testing.T, r *jinbeSeamRec) {
	t.Helper()
	oLand, oLandedBase, oApproved, oHead := landBranch, landedBase, approvedAtHead, branchHead
	oProbe, oProbeBase := probeConflict, probeBase
	t.Cleanup(func() { probeConflict, probeBase = oProbe, oProbeBase })
	oClash := postLandClashes
	t.Cleanup(func() { postLandClashes = oClash })
	postLandClashes = func(_, merge string) ([]git.PostLandClash, error) {
		r.clashRead++
		r.clashMerge = merge
		return r.clashes, r.clashErr
	}
	oEmpty := commitEmpty
	t.Cleanup(func() { commitEmpty = oEmpty })
	commitEmpty = func(string) (bool, error) { return r.landedEmpty, nil }
	probeBase = func(repo git.Repo) (string, error) { r.probeRepos = append(r.probeRepos, repo); return "basesha", nil }
	probeConflict = func(git.Repo, string, string) error { r.probeCalls++; return r.probeErr }
	oStrategy := landStrategy
	oMR := forgeMR
	oDisc, oClock := forgeDiscussions, clock
	oReply, oResolve, oUser, oNewest := forgeReply, forgeResolve, forgeUser, newestByTrailer
	graphName.name = ""
	t.Cleanup(func() {
		skippedAt.Clear()
		forgeDiscussions, clock = oDisc, oClock
		forgeReply, forgeResolve, forgeUser, newestByTrailer = oReply, oResolve, oUser, oNewest
	})
	forgeReply = func(p forge.Project, _ int, d, body string) error {
		r.projects = append(r.projects, p)
		r.sends = append(r.sends, "reply "+d+" "+body)
		return r.replyErr
	}
	forgeResolve = func(p forge.Project, _ int, d string) error {
		r.projects = append(r.projects, p)
		r.sends = append(r.sends, "resolve "+d)
		return r.resolveErr
	}
	oAward := forgeAward
	t.Cleanup(func() { forgeAward = oAward })
	forgeAward = func(p forge.Project, _ int, note int, emoji string) error {
		r.projects = append(r.projects, p)
		r.awards = append(r.awards, fmt.Sprintf("%d %s", note, emoji))
		return r.awardErrs[note]
	}
	forgeUser = func() (string, error) { return "jinbe", nil }
	newestByTrailer = func(_ git.Repo, ref, _ string) (string, error) {
		r.trailerRefs = append(r.trailerRefs, ref)
		return r.integrateSHA, nil
	}
	oBranch := hasBranch
	t.Cleanup(func() { hasBranch = oBranch })
	hasBranch = func(git.Repo, string) bool { return !r.branchGone }
	git.SetGraphID("g00d")
	forgeDiscussions = func(p forge.Project, _ int) ([]forge.Discussion, error) {
		r.projects = append(r.projects, p)
		r.discussionsRead = true
		r.discussionGETs++
		return r.discussions, r.discussionsErr
	}
	clock = func() time.Time { return testNow }
	oEfforts := effortRefs
	t.Cleanup(func() { effortRefs = oEfforts })
	effortRefs = func() (*git.EffortSet, error) { // the drain and review gates read only the set the test hands
		if r.efforts != nil {
			return r.efforts, nil
		}
		return git.NewEffortSet(), nil
	}
	oFind, oCloseMR, oNote := forgeFindOpenMR, forgeCloseMR, forgeNote
	t.Cleanup(func() { forgeFindOpenMR, forgeCloseMR, forgeNote = oFind, oCloseMR, oNote })
	forgeNote = func(p forge.Project, iid int, body string) error {
		r.projects = append(r.projects, p)
		r.sends = append(r.sends, fmt.Sprintf("note !%d %s", iid, body))
		return nil
	}
	forgeFindOpenMR = func(p forge.Project, _ string) (*forge.MR, error) {
		r.projects = append(r.projects, p)
		return r.openMR, r.findErr
	}
	forgeCloseMR = func(p forge.Project, iid int) error {
		r.projects = append(r.projects, p)
		if r.closeMRErr == nil {
			r.mrsClosed = append(r.mrsClosed, iid)
			if r.rg != nil {
				r.closedAtMR = append(r.closedAtMR, len(r.closed()))
			}
		}
		return r.closeMRErr
	}
	oRetry, oJobs, oTrace, oTarget := forgeRetry, forgeJobs, forgeTrace, forgeTarget
	t.Cleanup(func() {
		forgeMR, forgeRetry, forgeJobs, forgeTrace, forgeTarget = oMR, oRetry, oJobs, oTrace, oTarget
	})
	forgeRetry = func(p forge.Project, id int) error {
		r.projects = append(r.projects, p)
		r.retries = append(r.retries, id)
		return r.retryErr
	}
	forgeJobs = func(p forge.Project, _ int) ([]forge.Job, error) {
		r.projects = append(r.projects, p)
		r.jobReads++
		return r.jobs, r.jobsErr
	}
	oAssert := forgeAssertDesc
	t.Cleanup(func() { forgeAssertDesc = oAssert })
	forgeAssertDesc = func(_ git.Repo, _ *forge.MR, pin, _ string) error {
		r.descAsserts = append(r.descAsserts, pin)
		return r.assertErr
	}
	forgeTrace = func(p forge.Project, job int) (string, error) {
		r.projects = append(r.projects, p)
		return fmt.Sprintf("tail of job %d", job), nil
	}
	forgeTarget = func(p forge.Project, _ string) (string, error) {
		r.projects = append(r.projects, p)
		return r.targetSHA, nil
	}
	oSource := forgeSource
	t.Cleanup(func() { forgeSource = oSource })
	forgeSource = func(p forge.Project, _ string) (string, error) {
		r.projects = append(r.projects, p)
		return r.sourceSHA, nil
	}
	forgeMR = func(p forge.Project, iid int) (*forge.MR, error) {
		r.projects = append(r.projects, p)
		r.mrReads++
		if r.mr == nil && r.mrErr == nil {
			return &forge.MR{IID: iid, State: "opened"}, nil
		}
		return r.mr, r.mrErr
	}
	t.Cleanup(func() {
		landBranch, landedBase, approvedAtHead, branchHead = oLand, oLandedBase, oApproved, oHead
		landStrategy = oStrategy
	})
	oCompose, oGate, oSB, oAttr := composeLanding, gateBuild, sameBaseLand, gateSpec
	t.Cleanup(func() {
		composeLanding, gateBuild, sameBaseLand, gateSpec = oCompose, oGate, oSB, oAttr
	})
	gateSpec = func() cfglayer.GateSpec { return cfglayer.GateSpec{Kind: cfglayer.GateNix, Value: "mugicrew"} }
	landStrategy = func() (string, git.LandStrategy, error) {
		if r.gated && r.push {
			return "push", nil, r.strategyErr
		}
		if r.gated {
			return "local", git.LandLocal, r.strategyErr
		}
		return "gitlab", nil, r.strategyErr
	}
	composeLanding = func(_, _, packet, subject string) (string, string, string, error) {
		r.composes++
		r.composeSubjects = append(r.composeSubjects, subject)
		r.composePackets = append(r.composePackets, packet)
		pin := r.head
		if r.composes <= len(r.composePins) {
			pin = r.composePins[r.composes-1]
		}
		return fmt.Sprintf("composed%d", r.composes), fmt.Sprintf("base%d", r.composes), pin, r.composeErr
	}
	gateBuild = func(string, string, string) (string, error) {
		r.gates++
		return "/nix/store/out", r.gateErr
	}
	sameBaseLand = func(composed, _, _ string) git.LandStrategy {
		return func(string, string) (string, error) {
			i := r.sbLands
			r.sbLands++
			if i < len(r.landErrs) && r.landErrs[i] != nil {
				return "", r.landErrs[i]
			}
			return composed, nil
		}
	}
	oPush, oPushLand := fetchPush, pushLand
	t.Cleanup(func() { fetchPush, pushLand = oPush, oPushLand })
	fetchPush = func(git.Repo) (string, error) {
		r.pushFetches++
		return "pushtip", r.pushFetchErr
	}
	pushLand = func(composed, _, _ string) git.LandStrategy {
		return func(string, string) (string, error) {
			i := r.pushLands
			r.pushLands++
			if i < len(r.landErrs) && r.landErrs[i] != nil {
				return "", r.landErrs[i]
			}
			return composed, nil
		}
	}
	landBranch = func(branch, trailer string, st git.LandStrategy) (string, error) {
		r.landed = append(r.landed, branch)
		if r.gated {
			return st(branch, trailer)
		}
		return "landsha", r.landErr
	}
	oProj := projectOf
	t.Cleanup(func() { projectOf = oProj })
	projectOf = func(repo git.Repo) (forge.Project, error) {
		if repo != "" {
			return childProject, nil
		}
		return workspaceProject, nil
	}
	oFetch := fetchForge
	t.Cleanup(func() { fetchForge = oFetch })
	fetchForge = func(repo git.Repo) (string, error) {
		r.fetches++
		r.fetchRepos = append(r.fetchRepos, repo)
		if r.fetchErr == nil && (r.fetchLands || r.fetches == r.landsOnFetch) {
			r.trailerLanded = true
		}
		return "forgesha", r.fetchErr
	}
	landedBase = func(string) (string, error) {
		if r.foreign != nil {
			return "", r.foreign
		}
		if r.trailerLanded {
			return "landsha", nil
		}
		if r.landedErr != nil {
			return "", r.landedErr
		}
		return "", git.ErrNotLanded
	}
	oTip := landedTip
	t.Cleanup(func() { landedTip = oTip })
	landedTip = func(git.Repo, string) (string, bool) { return r.landedTip, r.landedTip != "" }
	// Stand in for git.ApprovedAtHead's pin==tip compare, reading the recorded tip so
	// the real git.Head shell-out is swapped out entirely.
	branchHead = func(string) (string, error) { return r.head, nil }
	oAnc := isAncestor
	t.Cleanup(func() { isAncestor = oAnc })
	isAncestor = func(string, string) bool { return !r.rewritten }
	approvedAtHead = func(body, _ string) bool {
		pin, ok := git.ParseCommit(body)
		return ok && pin == r.head
	}
}

// stubJinbeBdSeams is the rig's bd half: a bdtest graph seeded from r, its writes recorded on r.
func stubJinbeBdSeams(t *testing.T, r *jinbeSeamRec) {
	t.Helper()
	seedRigGraph(t, r)
	stubRemnantSeams(t, r)
}

// stubJinbeSeamsOver is stubJinbeSeams over a graph the test already seeded.
func stubJinbeSeamsOver(t *testing.T, r *jinbeSeamRec, g *bdtest.Fake) {
	t.Helper()
	stubJinbeGitSeams(t, r)
	seedRigOver(t, r, g)
	stubRemnantSeams(t, r)
}

func openCheckpoint() bd.Bead {
	return bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "in_progress", Title: "Ship the thing"}
}

func openLanding(pin string) bd.Bead {
	return bd.Bead{ID: "ws-land", Kind: contract.KindLanding, Status: "in_progress", Parent: "ws-cp", Description: git.CommitPin(pin)}
}

// Launch errors for every kind — the Checkpoint land is AFK, not launchable.
func TestLaunchErrorsForEveryKind(t *testing.T) {
	for _, k := range []contract.Kind{contract.KindCheckpoint, contract.KindApproval, contract.KindBuild} {
		if _, err := (Jinbe{}).Launch(stubCtx{}, contract.Bead{ID: "x", Kind: k}); err == nil {
			t.Errorf("Launch of AFK kind %q must error", k)
		}
	}
}

// The land trailer is "Checkpoint: <id>" (ADR 0010 §2), built from git/'s rule so
// LandedBase greps back the exact string Land stamped.
func TestCheckpointTrailer(t *testing.T) {
	if got := checkpointTrailer("ws-cp"); got != "Checkpoint: ws-cp" {
		t.Errorf("checkpointTrailer = %q, want %q", got, "Checkpoint: ws-cp")
	}
	if got := checkpointBranch("ws-cp"); got != "checkpoint/ws-cp" {
		t.Errorf("checkpointBranch = %q, want %q", got, "checkpoint/ws-cp")
	}
}

// landingsSpawned asserts exactly one Landing was spawned, pinned and in succession to
// the Approval, and returns it.
func landingsSpawned(t *testing.T, r *jinbeSeamRec, pin, approval string) bd.Bead {
	t.Helper()
	if len(r.spawned()) != 1 {
		t.Fatalf("want exactly one Landing spawned, got %v", r.spawned())
	}
	l := r.spawned()[0]
	if l.Kind != contract.KindLanding || l.Container {
		t.Errorf("must spawn a kind:landing leaf, got %+v", l)
	}
	if got, ok := git.ParseCommit(l.Description); !ok || got != pin {
		t.Errorf("Landing must copy the Approval's Commit: pin %q, got %q", pin, l.Description)
	}
	if l.CausedBy != approval || l.Title != "Ship the thing" {
		t.Errorf("Landing = %+v, want caused-by %s and the Checkpoint's title", l, approval)
	}
	return l
}

// The approvedAtHead gate (FR40): a closed Approval pinning the current tip spawns
// one Landing and never lands or closes the Checkpoint itself; a re-run spawns no
// second one.
func TestApprovedAtHeadGateSpawnsOneLanding(t *testing.T) {
	r := &jinbeSeamRec{approvalBody: "Clean pass.\nCommit: cafef00d", head: "cafef00d"}
	r.claimCheckpoint = true
	stubJinbeSeams(t, r)

	for range 2 {
		if err := reconcileCheckpoint(openCheckpoint()); err != nil {
			t.Fatalf("reconcileCheckpoint: %v", err)
		}
	}
	landingsSpawned(t, r, "cafef00d", "ws-appr0")
	if len(r.landed) != 0 || len(r.closed()) != 0 {
		t.Errorf("the Checkpoint never lands or closes itself, got landed=%v closed=%v", r.landed, r.closed())
	}
}

// The land hold (Spec FR 15): an Approval at head never spawns a Landing past an
// open incoming blocker; once the Errand closes, the same Approval spawns it.
func TestApprovedLandHeldByOpenBlocker(t *testing.T) {
	r := &jinbeSeamRec{approvalBody: "Clean pass.\nCommit: cafef00d", head: "cafef00d",
		blockers: []bd.Bead{{ID: "ws-errand", Kind: contract.KindErrand, Status: "open"}}}
	r.claimCheckpoint = true
	stubJinbeSeams(t, r)
	if err := reconcileCheckpoint(openCheckpoint()); err != nil {
		t.Fatalf("reconcileCheckpoint: %v", err)
	}
	if len(r.landed)+len(r.closed())+len(r.spawned()) != 0 {
		t.Fatalf("a held land must do nothing, landed %v closed %v spawned %v", r.landed, r.closed(), r.spawned())
	}
	r.rg.Mutate("ws-errand", func(b *bd.Bead) { b.Status = "closed" }) // the Errand closed
	if err := reconcileCheckpoint(openCheckpoint()); err != nil {
		t.Fatalf("reconcileCheckpoint: %v", err)
	}
	landingsSpawned(t, r, "cafef00d", "ws-appr0")
}

// Spec FR 28: an Approval at head never lands without a member's work. A
// closed member still holding effort/<id> (a Conflict whose integrate didn't
// publish) holds the Landing, silently (FR 47); with the ref gone it spawns.
func TestApprovedLandWaitsOnLiveEffortRef(t *testing.T) {
	kids := []bd.Bead{{ID: "ws-conf", Kind: contract.KindConflict, Status: "closed"}}
	for _, tc := range []struct {
		efforts *git.EffortSet
		lands   bool
	}{{&git.EffortSet{Branches: map[string]bool{"ws-conf": true}}, false}, {nil, true}} {
		r := &jinbeSeamRec{approvalBody: "Clean pass.\nCommit: cafef00d", head: "cafef00d", kids: kids, efforts: tc.efforts}
		r.claimCheckpoint = true
		stubJinbeSeams(t, r)
		evs := eventlogtest.Capture(t)

		if err := reconcileCheckpoint(openCheckpoint()); err != nil {
			t.Fatalf("reconcileCheckpoint: %v", err)
		}
		if got := len(r.spawned()) == 1; got != tc.lands {
			t.Errorf("efforts %v: spawned=%v, want a Landing %v", tc.efforts, r.spawned(), tc.lands)
		}
		if !tc.lands && (len(*evs) != 0 || len(r.spawned()) != 0) {
			t.Errorf("a held land waits silently, got events %v spawned %v", eventlogtest.Names(*evs), r.spawned())
		}
	}
}

func TestNoApprovalDoesNotLand(t *testing.T) {
	r := &jinbeSeamRec{approvalBody: ""} // no closed Approval
	stubJinbeSeams(t, r)

	if err := reconcileCheckpoint(openCheckpoint()); err != nil {
		t.Fatalf("reconcileCheckpoint: %v", err)
	}
	if len(r.landed) != 0 || len(r.closed()) != 0 {
		t.Errorf("no closed Approval must NOT land or close (fail safe), got landed=%v closed=%v", r.landed, r.closed())
	}
	for _, s := range r.spawned() {
		if s.Kind == contract.KindLanding {
			t.Errorf("no Approval at head must spawn no Landing, got %+v", s)
		}
	}
}

func TestStaleApprovalDoesNotLand(t *testing.T) {
	r := &jinbeSeamRec{approvalBody: "Clean pass.\nCommit: oldpin", head: "newtip"}
	stubJinbeSeams(t, r)

	if err := reconcileCheckpoint(openCheckpoint()); err != nil {
		t.Fatalf("reconcileCheckpoint: %v", err)
	}
	if len(r.landed) != 0 || len(r.closed()) != 0 {
		t.Errorf("a stale approval (pin behind tip) must NOT land, got landed=%v closed=%v", r.landed, r.closed())
	}
	for _, s := range r.spawned() {
		if s.Kind == contract.KindLanding {
			t.Errorf("a stale Approval must spawn no Landing, got %+v", s)
		}
	}
}

// After a stale-Approval self-heal a Checkpoint carries >=2 closed
// Approvals — the stale obsoleted one (created first, pin behind HEAD) AND the real at-head
// one (closed later by Luffy). The gate must scan ALL closed Approvals and spawn the Landing
// off the at-head one; a first-match read would hit the stale pin and strand the land forever.
func TestAnyAtHeadClosedApprovalLandsAfterSelfHeal(t *testing.T) {
	r := &jinbeSeamRec{
		approvalBodies: []string{
			"Obsoleted.\nCommit: oldpin",  // A1: stale, created first
			"Clean pass.\nCommit: newtip", // A2: real at-head, created later
		},
		head: "newtip",
	}
	r.claimCheckpoint = true
	stubJinbeSeams(t, r)

	if err := reconcileCheckpoint(openCheckpoint()); err != nil {
		t.Fatalf("reconcileCheckpoint: %v", err)
	}
	landingsSpawned(t, r, "newtip", "ws-appr1")
}

// Idempotency roll-forward (FR42): the land trailer already on mainline means the
// Checkpoint landed. A re-run lands nothing again, closes the open Landing landed:
// <sha>, and only then the Checkpoint.
func TestLandTrailerIdempotencyRollsForward(t *testing.T) {
	r := &jinbeSeamRec{trailerLanded: true, landings: []bd.Bead{openLanding("cafef00d")}}
	stubJinbeSeams(t, r)

	if err := reconcileCheckpoint(openCheckpoint()); err != nil {
		t.Fatalf("reconcileCheckpoint re-run: %v", err)
	}
	if len(r.landed) != 0 {
		t.Errorf("an already-landed Checkpoint must NOT re-land, got %v", r.landed)
	}
	if want := []string{"ws-land", "ws-cp"}; !slices.Equal(r.closed(), want) {
		t.Errorf("closed = %v, want the Landing then the Checkpoint %v", r.closed(), want)
	}
	if r.reasons()[0] != "landed: landsha" {
		t.Errorf("Landing close reason = %q, want landed: landsha", r.reasons()[0])
	}
	if r.reasons()[1] != "landed: landsha" {
		t.Errorf("Checkpoint close reason = %q, want landed: landsha, the Landing's", r.reasons()[1])
	}
}

// A re-run over an already-closed, already-landed Checkpoint closes nothing again.
func TestLandTrailerClosedCheckpointNoDoubleClose(t *testing.T) {
	r := &jinbeSeamRec{trailerLanded: true}
	stubJinbeSeams(t, r)
	cp := openCheckpoint()
	cp.Status = "closed"

	if err := reconcileCheckpoint(cp); err != nil {
		t.Fatalf("reconcileCheckpoint: %v", err)
	}
	if len(r.closed()) != 0 {
		t.Errorf("an already-closed Checkpoint must not be closed again, got %v", r.closed())
	}
}

// landingRun runs reconcileLanding over a Landing pinned at pin.
func landingRun(r *jinbeSeamRec, pin string) error {
	return reconcileLanding(r.landing(pin))
}

// A clean land closes the Landing landed: <sha>; the Checkpoint is left for its own pass.
func TestLandingLandsThenClosesLanded(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d"}
	stubJinbeSeams(t, r)
	if err := landingRun(r, "cafef00d"); err != nil {
		t.Fatalf("reconcileLanding: %v", err)
	}
	if len(r.landed) != 1 || r.landed[0] != "checkpoint/ws-cp" {
		t.Errorf("landed = %v, want the Checkpoint branch once", r.landed)
	}
	if !slices.Equal(r.closed(), []string{"ws-land"}) || r.reasons()[0] != "landed: landsha" {
		t.Errorf("closed %v %v, want only the Landing, landed: landsha", r.closed(), r.reasons())
	}
}

// The trailer already on mainline closes the Landing with no land call.
func TestLandingTrailerPresentClosesWithoutLanding(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", trailerLanded: true}
	stubJinbeSeams(t, r)
	if err := landingRun(r, "cafef00d"); err != nil {
		t.Fatalf("reconcileLanding: %v", err)
	}
	if len(r.landed) != 0 || !slices.Equal(r.closed(), []string{"ws-land"}) || r.reasons()[0] != "landed: landsha" {
		t.Errorf("landed %v closed %v %v, want a landed: close and no land", r.landed, r.closed(), r.reasons())
	}
}

// A pin behind the branch head closes the Landing obsolete, with no land call.
func TestLandingPinBehindHeadIsObsolete(t *testing.T) {
	r := &jinbeSeamRec{head: "newtip"}
	g := seedJinbe(t, r, openLanding("oldpin"), bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "in_progress"})
	if err := landingRun(r, "oldpin"); err != nil {
		t.Fatalf("reconcileLanding: %v", err)
	}
	if len(r.landed) != 0 {
		t.Errorf("landed %v, want no land call", r.landed)
	}
	if l, _ := g.Show("ws-land"); l.Status != "closed" || l.CloseReason != "obsolete: branch advanced without landing" {
		t.Errorf("Landing %s %q, want closed obsolete: branch advanced without landing", l.Status, l.CloseReason)
	}
}

// A rebase conflict files one Franky-owned kind:conflict member on the Checkpoint
// carrying the Base: and Tip: pins, then closes the Landing obsolete: conflict. The
// error does NOT propagate.
func TestRebaseConflictRaisesConflictBead(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", landErr: &git.RebaseConflict{Base: "basesha"}}
	stubJinbeSeams(t, r)

	if err := landingRun(r, "cafef00d"); err != nil {
		t.Fatalf("a rebase conflict must NOT propagate (it becomes a bead): %v", err)
	}
	if len(r.spawned()) != 1 {
		t.Fatalf("a conflict must raise exactly one member, got %v", r.spawned())
	}
	conf := r.spawned()[0]
	if conf.Kind != contract.KindConflict || conf.Container {
		t.Errorf("must raise a kind:conflict leaf (Franky-owned AFK), got %+v", conf)
	}
	if base, ok := git.ParseBase(conf.Description); !ok || base != "basesha" {
		t.Errorf("the conflict member must carry the Base: pin, got %q", conf.Description)
	}
	// The Tip the failed land pinned: Franky's effort is cut there and replace-CASes it.
	if tip, ok := git.ParseTip(conf.Description); !ok || tip != "cafef00d" {
		t.Errorf("the conflict member must carry the Checkpoint's Tip: pin, got %q", conf.Description)
	}
	if want := "Checkpoint ws-cp conflicts with main"; conf.Title != want {
		t.Errorf("conflict title = %q, want %q (no kind prefix)", conf.Title, want)
	}
	if !slices.Equal(conf.DiscoveredFrom, []string{"ws-land"}) {
		t.Errorf("DiscoveredFrom = %q, want the Landing ws-land", conf.DiscoveredFrom)
	}
	if !slices.Equal(r.closed(), []string{"ws-land"}) || r.reasons()[0] != "obsolete: conflict" {
		t.Errorf("closed %v %v, want the Landing obsolete: conflict, never the Checkpoint", r.closed(), r.reasons())
	}
}

// ADR 0030/0069: Land's *NumberClash files exactly one Franky-owned kind:conflict member
// with the clash-variant body (the colliding ADRs, the Base: pin), then closes the
// Landing obsolete: conflict; the error doesn't propagate.
func TestSequenceClashRaisesClashVariantConflictBead(t *testing.T) {
	clash := "db/migration/V12__cp.sql (rule db/migration/V{n}__*.sql) (vs mainline db/migration/V12__main.sql)"
	r := &jinbeSeamRec{head: "cafef00d", landErr: &git.NumberClash{Clashes: []string{clash}, Base: "basesha"}}
	stubJinbeSeams(t, r)

	if err := landingRun(r, "cafef00d"); err != nil {
		t.Fatalf("an ADR clash must NOT propagate (it becomes a bead): %v", err)
	}
	if len(r.spawned()) != 1 {
		t.Fatalf("a clash must raise exactly one member, got %v", r.spawned())
	}
	conf := r.spawned()[0]
	if conf.Kind != contract.KindConflict || conf.Container {
		t.Errorf("must raise a kind:conflict leaf (Franky-owned AFK), got %+v", conf)
	}
	if base, ok := git.ParseBase(conf.Description); !ok || base != "basesha" {
		t.Errorf("the conflict member must carry the Base: pin, got %q", conf.Description)
	}
	if bare := promptguard.BareADRCitations(conf.Description); len(bare) > 0 {
		t.Errorf("clash body cites %q by bare number: %q", bare, conf.Description)
	}
	if !strings.Contains(conf.Description, "numbered-file clash") || !strings.Contains(conf.Description, "ADR 0219 (") || !strings.Contains(conf.Description, "sequence-renumber.md") || !strings.Contains(conf.Description, clash) {
		t.Errorf("want the clash-variant body naming %q, got %q", clash, conf.Description)
	}
	if !slices.Equal(r.closed(), []string{"ws-land"}) || r.reasons()[0] != "obsolete: conflict" {
		t.Errorf("closed %v %v, want the Landing obsolete: conflict", r.closed(), r.reasons())
	}
}

// ADR 0069: a dirty main is not a conflict. *MainDirty from the land files no
// conflict member, leaves the Landing open, and is the returned error, recorded
// on land.failed for the next tick to retry.
func TestMainDirtyLandFilesNoBead(t *testing.T) {
	evs := eventlogtest.Capture(t)
	r := &jinbeSeamRec{head: "cafef00d", landErr: &git.MainDirty{Path: "/repo"}}
	stubJinbeSeams(t, r)

	err := landingRun(r, "cafef00d")
	var dirty *git.MainDirty
	if !errors.As(err, &dirty) {
		t.Fatalf("reconcileLanding = %v, want *MainDirty", err)
	}
	if len(r.spawned()) != 0 || len(r.closed()) != 0 {
		t.Errorf("a dirty main must file no bead and close nothing, spawned %v closed %v", r.spawned(), r.closed())
	}
	if len(*evs) != 1 || (*evs)[0].Name != "land.failed" || !strings.Contains(fmt.Sprint((*evs)[0].Attrs["err"]), "clean main, then re-run") {
		t.Errorf("events = %+v, want one land.failed carrying the *MainDirty", *evs)
	}
}

// ErrLandPending leaves the Landing open with a nil error; any other error is returned, files nothing and closes nothing.
func TestLandingPendingStaysOpenOtherErrorsReturn(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", landErr: git.ErrLandPending}
	stubJinbeSeams(t, r)
	if err := landingRun(r, "cafef00d"); err != nil || len(r.closed())+len(r.spawned()) != 0 {
		t.Errorf("pending: err %v closed %v spawned %v, want nil, open, nothing filed", err, r.closed(), r.spawned())
	}
	r.landErr = errors.New("git: the Forge is down")
	if err := landingRun(r, "cafef00d"); err == nil || !strings.Contains(err.Error(), "Forge") || len(r.closed())+len(r.spawned()) != 0 {
		t.Errorf("gitlab stub: err %v closed %v spawned %v, want the error, open, nothing filed", err, r.closed(), r.spawned())
	}
}

// A sequences config refusal is a plain land error: the Landing stays open on every
// retry and no Conflict is filed.
func TestSequenceConfigRefusalFilesNothing(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", landErr: errors.New(`sequences: .mugicrew/config.toml: sequence template "x": want exactly one {n}, found 0`)}
	stubJinbeSeams(t, r)
	for range 2 {
		if err := landingRun(r, "cafef00d"); err == nil || !strings.Contains(err.Error(), "config.toml") || len(r.closed())+len(r.spawned()) != 0 {
			t.Fatalf("err %v closed %v spawned %v, want the error, open, nothing filed", err, r.closed(), r.spawned())
		}
	}
}

// A foreign land of the Landing's trailer leaves it open, returns the refusal and
// files one blocking Errand naming both graphs, the sha and the fix, across ticks (FR 41);
// later ticks under the filed hold return nil (Spec D2).
func TestLandingForeignLandHoldsOnOneErrand(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", foreign: &git.ForeignLanding{Trailer: "Checkpoint: ws-cp", Ours: "ourgraph", Theirs: "theirgraph", Sha: "f00dbeef"}}
	g := seedJinbe(t, r, openLanding("cafef00d"), openCheckpoint())
	for i := range 3 {
		var fe *git.ForeignLanding
		if err := reconcileLanding(g.Bead("ws-land")); (i == 0) != errors.As(err, &fe) || (i > 0 && err != nil) { // refuses once, then pending (Spec D2)
			t.Fatalf("call %d err = %v, want the refusal once, then nil", i, err)
		}
	}
	holds, err := bd.OpenBlockers("ws-cp")
	if err != nil || len(holds) != 1 || len(r.landed) != 0 || !g.Bead("ws-land").Open() {
		t.Fatalf("holds %v err %v landed %v, want the Landing open and one Errand", holds, err, r.landed)
	}
	for _, want := range []string{"ourgraph", "theirgraph", "f00dbeef", "bd rename-prefix", "re-cut"} {
		if !strings.Contains(holds[0].Description, want) {
			t.Errorf("Errand body %q lacks %q", holds[0].Description, want)
		}
	}
	if strings.Contains(holds[0].Description, "`bd rename`") {
		t.Errorf("Errand body %q still offers a per-bead bd rename", holds[0].Description)
	}
}

// A gitlab Landing pending on an MR records MR: !<iid> on its body once (idempotent),
// stays open and logs land.pending with the iid (Spec FR 12, 49).
func TestLandingPendingRecordsTheMROnce(t *testing.T) {
	evs := eventlogtest.Capture(t)
	r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7, Pushed: true, Opened: true}}
	g := seedLandingRig(t, r, openLanding("cafef00d"), openCheckpoint())
	if err := reconcileLanding(g.Bead("ws-land")); err != nil || len(r.closed()) != 0 {
		t.Fatalf("pending: err %v closed %v", err, r.closed())
	}
	if want := "Commit: cafef00d\nMR: !7"; strings.TrimSpace(g.Bead("ws-land").Description) != want {
		t.Errorf("body = %q, want %q", g.Bead("ws-land").Description, want)
	}
	reconcileLanding(g.Bead("ws-land"))
	if body := g.Bead("ws-land").Description; strings.Count(body, "MR: !") != 1 { // the second tick's Checked: write is not this test's concern
		t.Errorf("body %q, want exactly one MR: line", body)
	}
	if e := (*evs)[0]; e.Name != "land.pending" || e.Attrs["mr"] != int64(7) && e.Attrs["mr"] != 7 {
		t.Errorf("event = %+v, want land.pending with mr 7", e)
	}
}

// A pending Landing records MR link: beside MR: when the land reported a web URL (a nested
// repo's included, never a derived one), and no MR link: line when it did not.
func TestLandingPendingRecordsTheMRLinkBesideTheMR(t *testing.T) {
	for _, tc := range []struct{ name, url, want string }{
		{"workspace", "https://gl.example.com/ns/p/-/merge_requests/7", "Commit: cafef00d\nMR: !7\nMR link: https://gl.example.com/ns/p/-/merge_requests/7"},
		{"empty url", "", "Commit: cafef00d\nMR: !7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7, WebURL: tc.url}}
			g := seedLandingRig(t, r, openLanding("cafef00d"), openCheckpoint())
			if err := reconcileLanding(g.Bead("ws-land")); err != nil {
				t.Fatal(err)
			}
			if got := g.Bead("ws-land").Description; strings.TrimSpace(got) != tc.want {
				t.Errorf("body = %q, want %q", got, tc.want)
			}
		})
	}
}

// Each gitlab pending tick re-reads the MR its body names and classifies the snapshot
// (Spec FR 13, 22, 26, 33–36): only a closed MR it recorded obsoletes the Landing and
// files one Errand; an opened MR (armed, unchecked, need_rebase, a stale conflict status
// with has_conflicts=false) asserts its description and skips the write leg (FR 36).
func TestLandingMirrorsItsMR(t *testing.T) {
	for _, c := range []struct {
		name       string
		mr         forge.MR
		obsolete   bool
		wantLanded int
	}{
		{"armed, CI running", forge.MR{IID: 7, State: "opened", DetailedMergeStatus: "ci_still_running", HeadPipeline: &forge.Pipeline{ID: 1, Status: "running"}}, false, 0},
		{"unchecked after force-push", forge.MR{IID: 7, State: "opened", DetailedMergeStatus: "unchecked"}, false, 0},
		{"need_rebase", forge.MR{IID: 7, State: "opened", DetailedMergeStatus: "need_rebase"}, false, 0},
		{"stale conflict status, has_conflicts=false", forge.MR{IID: 7, State: "opened", DetailedMergeStatus: "conflict"}, false, 0},
		{"closed, this Landing's iid", forge.MR{IID: 7, State: "closed"}, true, 0},
		{"locked, merge in progress", forge.MR{IID: 7, State: "locked"}, false, 0},
		{"unknown state", forge.MR{IID: 7, State: "weird"}, false, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7}, mr: &c.mr}
			l := openLanding("cafef00d")
			l.Description += "\nMR: !7\n"
			g := seedLandingRig(t, r, l, openCheckpoint())
			for range 2 {
				if err := reconcileLanding(g.Bead("ws-land")); err != nil {
					t.Fatalf("err = %v", err)
				}
			}
			holds := holdsOn(t, "ws-cp")
			wantClosed, wantReads := 0, 2
			if c.obsolete { // the first tick closes the Landing: the second finds it closed
				wantClosed, wantReads = 1, 1
			}
			if len(r.closed()) != wantClosed || len(r.landed) != 2*c.wantLanded || r.mrReads != wantReads {
				t.Errorf("closed %v landed %v reads %d", r.closed(), r.landed, r.mrReads)
			}
			if c.mr.State == "opened" && len(r.descAsserts) != 2 {
				t.Errorf("description asserts %v, want one per tick", r.descAsserts)
			}
			if c.obsolete {
				if r.reasons()[0] != "obsolete: merge request closed" || len(holds) != 1 {
					t.Fatalf("reason %q holds %v, want obsolete: merge request closed and one Errand across ticks", r.reasons()[0], holds)
				}
				if !slices.Equal(holds[0].DiscoveredFrom, []string{"ws-land"}) {
					t.Errorf("raisers %v, want the closed Landing", holds[0].DiscoveredFrom)
				}
				for _, want := range []string{"!7", "reopen", "merge", "withdraw"} {
					if !strings.Contains(holds[0].Description, want) {
						t.Errorf("Errand body %q lacks %q", holds[0].Description, want)
					}
				}
			} else if len(holds) != 0 {
				t.Errorf("holds %v, want none", holds)
			}
		})
	}
}

// The closed-MR Hold Errand body (Spec D5): lead, then the key line as a whole line and the
// MR link right after it, then one irreversible step checked by mugicrew probe, with no
// Fix: line and no bare "merged" pass.
func TestClosedMRErrandBodyCarriesStepsCheckedByProbe(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7}, mr: &forge.MR{IID: 7, State: "closed", WebURL: "https://gl/p/-/merge_requests/7"}}
	l := openLanding("cafef00d")
	l.Description += "\nMR: !7\n"
	g := seedLandingRig(t, r, l, openCheckpoint())
	if err := reconcileLanding(g.Bead("ws-land")); err != nil {
		t.Fatalf("err = %v", err)
	}
	holds := holdsOn(t, "ws-cp")
	if len(holds) != 1 {
		t.Fatalf("holds %v, want one Errand", holds)
	}
	errandBody := holds[0].Description
	lines := strings.Split(errandBody, "\n")
	idx := func(want string) int { return slices.Index(lines, want) }
	steps := idx("## Steps")
	key, link := idx("Closed MR: !7"), idx("MR link: https://gl/p/-/merge_requests/7")
	if !(key > 0 && link == key+1 && steps > link) {
		t.Fatalf("lead/key/link/steps order wrong (key %d link %d steps %d) in %q", key, link, steps, errandBody)
	}
	if !strings.HasPrefix(errandBody, "MR !7 for ws-cp was closed on the Forge") {
		t.Errorf("body %q does not open with the lead", errandBody)
	}
	for _, want := range []string{
		"[irreversible]",
		"git commit --allow-empty",
		"Graph: ",
		"needs Maintainer on p",
		"Check: `mugicrew probe mr '!7'` prints `opened`, or `mugicrew probe landed ws-cp` prints `landed`, or `bd show ws-cp` shows it closed.",
	} {
		if !strings.Contains(errandBody, want) {
			t.Errorf("body %q lacks %q", errandBody, want)
		}
	}
	if strings.Contains(errandBody, "Fix:") || strings.Contains(errandBody, "merged`") {
		t.Errorf("body %q carries a Fix: line or accepts a bare merged", errandBody)
	}
}

// A failed head pipeline that did not run on the MR's current head belongs to an earlier
// attempt: the Landing stays pending, with no retry, Critique or close.
func TestStaleHeadPipelineIsPending(t *testing.T) {
	for _, c := range []struct {
		name   string
		pl     forge.Pipeline
		source string
	}{
		{"branch pipeline on an old sha", forge.Pipeline{ID: 42, Status: "failed", SHA: "old"}, ""},
		{"merged results on an old source", forge.Pipeline{ID: 42, Status: "failed", Ref: "refs/merge-requests/7/merge", SHA: "m1"}, "old"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7}, sourceSHA: c.source,
				mr: &forge.MR{IID: 7, State: "opened", SHA: "new", HeadPipeline: &c.pl}}
			l := openLanding("cafef00d")
			l.Description += "\nMR: !7\n"
			g := seedLandingRig(t, r, l, openCheckpoint())
			if err := reconcileLanding(g.Bead("ws-land")); err != nil {
				t.Fatal(err)
			}
			if len(r.retries) != 0 || len(r.spawned()) != 0 || len(r.reasons()) != 0 {
				t.Errorf("retries %v spawned %d reasons %v, want none", r.retries, len(r.spawned()), r.reasons())
			}
		})
	}
}

// An infra-failed retried pipeline files its Errand once; later ticks find it open and
// read no jobs or traces (FR 36).
func TestInfraFailureReadsJobsOnce(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7},
		jobs: []forge.Job{{ID: 9, Name: "build", FailureReason: "runner_system_failure"}},
		mr:   &forge.MR{IID: 7, State: "opened", HeadPipeline: &forge.Pipeline{ID: 42, Status: "failed"}}}
	l := openLanding("cafef00d")
	l.Description += "\nMR: !7\nRetried: pipeline 42\n"
	g := seedLandingRig(t, r, l, openCheckpoint())
	if err := reconcileLanding(g.Bead("ws-land")); err != nil || r.jobReads != 1 {
		t.Fatalf("first tick err %v jobReads %d", err, r.jobReads)
	}
	r.blockers = holdsOn(t, "ws-cp")
	if len(r.blockers) != 1 {
		t.Fatalf("holds %v, want the infra Errand filed once", r.blockers)
	}
	if err := reconcileLanding(g.Bead("ws-land")); err != nil || r.jobReads != 1 {
		t.Errorf("second tick err %v jobReads %d, want no further read", err, r.jobReads)
	}
}

// A gitlab Landing keys conflict on facts (Spec FR 24–26): a trial rebase conflict, a
// trial ADR clash, has_conflicts or a merge_error file the Checkpoint's conflict member
// and close it obsolete: conflict with the MR left open (no Forge write); a stale
// conflict status with has_conflicts=false and a clean trial stays pending.
func TestLandingConflictFromTrialOrMR(t *testing.T) {
	for _, c := range []struct {
		name     string
		mr       forge.MR
		trialErr error
		conflict bool
	}{
		{"trial rebase conflict", forge.MR{IID: 7, State: "opened"}, &git.RebaseConflict{Base: "b"}, true},
		{"trial ADR clash", forge.MR{IID: 7, State: "opened"}, &git.NumberClash{Base: "b", Clashes: []string{"0030"}}, true},
		{"has_conflicts", forge.MR{IID: 7, State: "opened", HasConflicts: true}, nil, true},
		{"merge_error", forge.MR{IID: 7, State: "opened", MergeError: "Rebase failed"}, nil, true},
		{"stale conflict status, clean trial", forge.MR{IID: 7, State: "opened", DetailedMergeStatus: "conflict"}, nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7}, mr: &c.mr, composeErr: c.trialErr}
			l := openLanding("cafef00d")
			l.Description += "\nMR: !7\n"
			g := seedLandingRig(t, r, l, openCheckpoint())
			if err := reconcileLanding(g.Bead("ws-land")); err != nil {
				t.Fatalf("err = %v", err)
			}
			if c.conflict {
				if len(r.spawned()) != 1 || r.spawned()[0].Kind != contract.KindConflict || len(r.reasons()) != 1 || r.reasons()[0] != "obsolete: conflict" || len(r.landed) != 0 {
					t.Errorf("spawned %v reasons %v landed %v, want a conflict member and obsolete: conflict", r.spawned(), r.reasons(), r.landed)
				}
				if got := r.spawned()[0].DiscoveredFrom; !slices.Equal(got, []string{"ws-land"}) {
					t.Errorf("DiscoveredFrom = %q, want the Landing ws-land", got)
				}
			} else if len(r.spawned())+len(r.closed()) != 0 || len(r.landed) != 0 {
				t.Errorf("spawned %v closed %v landed %v, want pending", r.spawned(), r.closed(), r.landed)
			}
		})
	}
}

// The head pipeline arm (Spec FR 27–32, ADR 0188): a first failure is retried once and
// recorded, staying pending; a retried failure is an Errand when infra, else a Critique
// (Checkpoint) or Errand (Chart) and the Landing closes obsolete: pipeline failed.
func TestLandingMirrorsAFailedPipeline(t *testing.T) {
	failed := &forge.Pipeline{ID: 42, Status: "failed", WebURL: "https://gl/p/42"}
	infra := []forge.Job{{ID: 5, Name: "unit", WebURL: "https://gl/j/5", FailureReason: "runner_system_failure"}}
	real := []forge.Job{{ID: 6, Name: "lint", WebURL: "https://gl/j/6", FailureReason: "script_failure"}}
	for _, c := range []struct {
		name        string
		retried     bool
		jobs        []forge.Job
		kind        contract.Kind
		pipeline    *forge.Pipeline
		wantRetries int
		wantReason  string
		wantErrands int
		wantCrit    int
		wantBase    string
		held        bool
	}{
		{"failed first time", false, real, contract.KindCheckpoint, failed, 1, "", 0, 0, "", false},
		{"retried then infra", true, infra, contract.KindCheckpoint, failed, 0, "", 1, 0, "", false},
		{"retried then real, Checkpoint", true, real, contract.KindCheckpoint, failed, 0, "obsolete: pipeline failed", 0, 1, "", false},
		{"retried then real, merged results", true, real, contract.KindCheckpoint, &forge.Pipeline{ID: 42, Status: "failed", WebURL: "https://gl/p/42", Ref: "refs/merge-requests/7/merge", SHA: "m1"}, 0, "obsolete: pipeline failed", 0, 1, "Base: base9", false},
		{"retried then real, Chart", true, real, contract.KindChart, failed, 0, "obsolete: pipeline failed", 1, 0, "", false},
		{"infra Errand closed, pipeline unchanged", true, infra, contract.KindCheckpoint, failed, 0, "", 0, 0, "", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7}, jobs: c.jobs, targetSHA: "base9", rewritten: true,
				mr: &forge.MR{IID: 7, State: "opened", HeadPipeline: c.pipeline}}
			l := openLanding("cafef00d")
			l.Description += "\nMR: !7\n"
			if c.retried {
				l.Description += "Retried: pipeline 42\n"
			}
			if c.held {
				l.Description += "Held: pipeline 42\n"
			}
			g := seedLandingRig(t, r, l, bd.Bead{ID: "ws-cp", Kind: c.kind, Status: "in_progress", Title: "Ship"})
			ticks := 2
			if !c.retried {
				ticks = 1 // the next tick would see the retry recorded and file the failure
			}
			for range ticks {
				if err := reconcileLanding(g.Bead("ws-land")); err != nil {
					t.Fatalf("err = %v", err)
				}
			}
			l.Description = g.Bead("ws-land").Description
			holds := holdsOn(t, "ws-cp")
			if len(r.retries) != c.wantRetries || len(r.landed) != 0 {
				t.Errorf("retries %v landed %v, want %d retry and no land attempt", r.retries, r.landed, c.wantRetries)
			}
			if c.wantRetries == 1 && !strings.Contains(l.Description, "\nRetried: pipeline 42\n") {
				t.Errorf("body %q lacks Retried:", l.Description)
			}
			if len(holds) != c.wantErrands || len(r.spawned()) != c.wantCrit {
				t.Errorf("holds %v spawned %d, want %d and %d across two ticks", holds, len(r.spawned()), c.wantErrands, c.wantCrit)
			}
			if slices.ContainsFunc(holds, func(h bd.Bead) bool { return !slices.Equal(h.DiscoveredFrom, []string{"ws-land"}) }) {
				t.Errorf("holds %v, want the failed Landing raising each of %d hold(s)", holds, c.wantErrands)
			}
			if (c.wantReason == "") != (len(r.reasons()) == 0) || (c.wantReason != "" && r.reasons()[0] != c.wantReason) {
				t.Errorf("reasons %v, want %q", r.reasons(), c.wantReason)
			}
			var detail string
			if len(holds) == 1 {
				detail = holds[0].Description
			}
			if c.wantCrit == 1 {
				s := r.spawned()[0]
				detail = s.Description
				if s.Kind != contract.KindCritique || !slices.Equal(s.DiscoveredFrom, []string{"ws-land"}) || !strings.Contains(detail, "Tip: cafef00d\n") || !strings.Contains(detail, "Pipeline: 42\n") {
					t.Errorf("Critique = %+v", s)
				}
				if strings.Contains(detail, "Base: ") != (c.wantBase != "") || !strings.Contains(detail, c.wantBase) {
					t.Errorf("Critique body %q, want Base %q", detail, c.wantBase)
				}
			}
			if c.wantErrands+c.wantCrit == 1 {
				for _, want := range []string{"https://gl/p/42", c.jobs[0].Name, c.jobs[0].WebURL, c.jobs[0].FailureReason, fmt.Sprintf("tail of job %d", c.jobs[0].ID)} {
					if !strings.Contains(detail, want) {
						t.Errorf("body %q lacks %q", detail, want)
					}
				}
			}
		})
	}
}

// A Forge retry keeps the pipeline id but moves updated_at: Held: suppresses only the run
// it recorded (Spec FR 28–31, 33). The same run files nothing again; a re-run that fails
// for a real reason is classified; one that fails for infra again files one fresh Errand.
func TestLandingHeldPipelineIsPerRun(t *testing.T) {
	infra := []forge.Job{{ID: 5, Name: "unit", FailureReason: "runner_system_failure"}}
	real := []forge.Job{{ID: 6, Name: "lint", FailureReason: "script_failure"}}
	for _, c := range []struct {
		name        string
		updated     string
		jobs        []forge.Job
		wantErrands int
		wantCrit    int
		wantClose   bool
	}{
		{"same run", "t1", infra, 0, 0, false},
		{"re-run fails for real", "t2", real, 0, 1, true},
		{"re-run fails for infra again", "t2", infra, 1, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			pl := &forge.Pipeline{ID: 42, Status: "failed", UpdatedAt: c.updated}
			r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7}, jobs: c.jobs, mr: &forge.MR{IID: 7, State: "opened", HeadPipeline: pl}}
			l := openLanding("cafef00d")
			l.Description += "\nMR: !7\nRetried: pipeline 42\nHeld: pipeline 42 t1\n"
			g := seedLandingRig(t, r, l, openCheckpoint())
			for range 2 { // the second tick must not file again
				if err := reconcileLanding(g.Bead("ws-land")); err != nil {
					t.Fatalf("err = %v", err)
				}
			}
			if holds := holdsOn(t, "ws-cp"); len(holds) != c.wantErrands || len(r.spawned()) != c.wantCrit || (len(r.reasons()) > 0) != c.wantClose {
				t.Errorf("holds %v spawned %d reasons %v, want %d, %d, closed=%v", holds, len(r.spawned()), r.reasons(), c.wantErrands, c.wantCrit, c.wantClose)
			}
		})
	}
}

// The trial reruns only when the fetched mainline moved off the Landing's Checked: line,
// and records Checked: once.
func TestLandingTrialRerunsOnlyWhenMainMoves(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7}, mr: &forge.MR{IID: 7, State: "opened"}}
	l := openLanding("cafef00d")
	l.Description += "\nMR: !7\n"
	g := seedLandingRig(t, r, l, openCheckpoint())
	reconcileLanding(g.Bead("ws-land"))
	if body := g.Bead("ws-land").Description; r.composes != 1 || !strings.Contains(body, "\nChecked: forgesha") {
		t.Fatalf("composes %d body %q, want one trial and Checked: forgesha", r.composes, body)
	}
	reconcileLanding(g.Bead("ws-land"))
	if r.composes != 1 {
		t.Errorf("composes = %d after an unmoved main, want 1", r.composes)
	}
	g.Mutate("ws-land", func(b *bd.Bead) { b.Description = strings.Replace(b.Description, "forgesha", "older", 1) })
	reconcileLanding(g.Bead("ws-land"))
	if body := g.Bead("ws-land").Description; r.composes != 2 || !strings.Contains(body, "Checked: forgesha") || strings.Contains(body, "older") {
		t.Errorf("composes %d body %q, want a rerun and the line replaced", r.composes, body)
	}
}

// A 429 leaves the Landing open with no error and logs once; any other Forge error is
// returned; neither closes, files nor writes (Spec FR 35).
func TestLandingMirrorRateLimitedLogsOnceOtherErrorsReturn(t *testing.T) {
	evs := eventlogtest.Capture(t)
	r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7}, mrErr: forge.ErrRateLimited}
	l := openLanding("cafef00d")
	l.Description += "\nMR: !7\n"
	g := seedLandingRig(t, r, l, openCheckpoint())
	for range 3 {
		if err := reconcileLanding(g.Bead("ws-land")); err != nil {
			t.Fatalf("429: err = %v, want nil", err)
		}
	}
	limited := 0
	for _, e := range *evs {
		if e.Name == "land.rate_limited" {
			limited++
		}
	}
	if limited != 1 || len(r.closed())+len(r.landed)+len(holdsOn(t, "ws-cp")) != 0 {
		t.Errorf("limited events %d, closed %v landed %v, want one event and nothing else", limited, r.closed(), r.landed)
	}
	r.mrErr = &forge.Error{Status: 500, Msg: "down"}
	if err := reconcileLanding(g.Bead("ws-land")); err == nil || len(r.closed())+len(r.landed)+len(holdsOn(t, "ws-cp")) != 0 {
		t.Errorf("500: err %v closed %v landed %v, want the error and the Landing open", err, r.closed(), r.landed)
	}
}

// A 429 from any Forge call on a Landing — the write leg before or after MR: is
// recorded, the pipeline retry or the jobs read — is the same once-logged hold (FR 35).
func TestLandingForgeRateLimitAnywhereLogsOnce(t *testing.T) {
	failed := &forge.MR{IID: 7, State: "opened", HeadPipeline: &forge.Pipeline{ID: 42, Status: "failed"}}
	for _, c := range []struct {
		name    string
		r       jinbeSeamRec
		retried bool
		mr      bool
	}{
		{"write leg, no MR: yet", jinbeSeamRec{landErr: forge.ErrRateLimited}, false, false},
		{"description assert, MR: recorded", jinbeSeamRec{assertErr: fmt.Errorf("git: set description: %w", forge.ErrRateLimited), mr: &forge.MR{IID: 7, State: "opened"}}, false, true},
		{"pipeline retry", jinbeSeamRec{mr: failed, retryErr: forge.ErrRateLimited}, false, true},
		{"jobs read", jinbeSeamRec{mr: failed, jobsErr: forge.ErrRateLimited}, true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			evs := eventlogtest.Capture(t)
			r := c.r
			r.head = "cafef00d"
			l := openLanding("cafef00d")
			if c.mr {
				l.Description += "\nMR: !7\n"
			}
			if c.retried {
				l.Description += "Retried: pipeline 42\n"
			}
			g := seedLandingRig(t, &r, l, openCheckpoint())
			for range 3 {
				if err := reconcileLanding(g.Bead("ws-land")); err != nil {
					t.Fatalf("429: err = %v, want nil", err)
				}
			}
			limited := 0
			for _, e := range *evs {
				if e.Name == "land.rate_limited" {
					limited++
				}
				if e.Name == "land.failed" {
					t.Errorf("land.failed logged on a 429, want only land.rate_limited")
				}
			}
			if holds := holdsOn(t, "ws-cp"); limited != 1 || len(r.closed())+len(holds)+len(r.spawned()) != 0 {
				t.Errorf("limited %d closed %v holds %v spawned %v, want one event and nothing else", limited, r.closed(), holds, r.spawned())
			}
		})
	}
}

// An unusable land_strategy is an error naming it: nothing lands, files or closes.
func TestLandingUnusableStrategyErrors(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", strategyErr: errors.New(`land_strategy in config.toml is unusable`)}
	stubJinbeSeams(t, r)
	if err := landingRun(r, "cafef00d"); err == nil || !strings.Contains(err.Error(), "land_strategy") {
		t.Errorf("err = %v, want one naming land_strategy", err)
	}
	if len(r.landed)+len(r.closed())+len(r.spawned()) != 0 {
		t.Errorf("landed %v closed %v spawned %v, want nothing", r.landed, r.closed(), r.spawned())
	}
}

// The real resolver's error carries the rejected value and the layer, and returns no strategy.
func TestLandStrategyAtNamesRejectedValue(t *testing.T) {
	root := t.TempDir()
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	if err := os.MkdirAll(filepath.Join(root, ".mugicrew"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".mugicrew", "config.toml"), []byte("land_strategy = \"gitlb\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, s, err := landStrategyAt(root)
	if s != nil || err == nil || !strings.Contains(err.Error(), `"gitlb"`) || !strings.Contains(err.Error(), "config.toml") {
		t.Errorf("strategy %v err %v, want nil and an error naming \"gitlb\" and config.toml", s, err)
	}
}

// Run(checkpoint) re-reads the bead and spawns its Landing; Run(landing) lands; a kind
// Jinbe doesn't own is a loud error, mirroring Franky.Run.
func TestRunDrivesCheckpointAndLandingAndRejectsOtherKinds(t *testing.T) {
	r := &jinbeSeamRec{approvalBody: "Commit: cafef00d", head: "cafef00d"}
	r.claimCheckpoint = true
	stubJinbeSeams(t, r)

	if err := (Jinbe{}).Run(stubCtx{}, contract.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(r.spawned()) != 1 || len(r.landed) != 0 {
		t.Errorf("Run(checkpoint) must spawn the Landing, got spawned=%v landed=%v", r.spawned(), r.landed)
	}

	r.rg.Seed(bdtest.Claimed(openLanding("cafef00d")))
	if err := (Jinbe{}).Run(stubCtx{}, contract.Bead{ID: "ws-land", Kind: contract.KindLanding}); err != nil {
		t.Fatalf("Run(landing): %v", err)
	}
	if len(r.landed) != 1 || !slices.Equal(r.closed(), []string{"ws-land"}) {
		t.Errorf("Run(landing) must land then close it, got landed=%v closed=%v", r.landed, r.closed())
	}

	if err := (Jinbe{}).Run(stubCtx{}, contract.Bead{ID: "x", Kind: contract.KindBuild}); err == nil {
		t.Error("a kind Jinbe doesn't own must error")
	}
}

// TestMain keeps stderr quiet (slog's default handler); use eventlogtest.Capture
// to assert events.
func TestMain(m *testing.M) {
	eventlogtest.Discard()
	git.SetGraphID("testgraphroot") // Compose, Anchor and revert read the Graph id; never ask a live bd
	// The nix sandbox has no git identity; the land's own git commit needs one.
	for _, k := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		os.Setenv(k+"_NAME", "t")
		os.Setenv(k+"_EMAIL", "t@t")
	}
	cleanup := gittest.EnterScratchRepo("jinbe-test-*")
	code := m.Run()
	cleanup()
	os.Exit(code)
}

// The Landing's land records land.done with the Landing as bead, its Checkpoint as
// parent and the container branch, and a rebase conflict land.failed at Error.
func TestLandIsAnEvent(t *testing.T) {
	for _, tc := range []struct {
		landErr error
		want    string
		level   slog.Level
	}{
		{nil, "land.done", slog.LevelInfo},
		{&git.RebaseConflict{Base: "b"}, "land.failed", slog.LevelError},
	} {
		evs := eventlogtest.Capture(t)
		r := &jinbeSeamRec{head: "cafef00d", landErr: tc.landErr}
		stubJinbeSeams(t, r)
		reconcileLanding(r.landing("cafef00d"))
		if len(*evs) != 1 || (*evs)[0].Name != tc.want || (*evs)[0].Level != tc.level {
			t.Fatalf("events = %+v, want %s first", *evs, tc.want)
		}
		if a := (*evs)[0].Attrs; a["bead"] != "ws-land" || a["parent"] != "ws-cp" || a["branch"] != "checkpoint/ws-cp" || a["into"] != git.Mainline() {
			t.Errorf("%s attrs = %v", tc.want, a)
		}
	}
}

// rollbackRec drives the Rollback legs as a small stateful world. The bd half is a seeded
// bdtest graph (stubRollbackSeams): the Rollback Claimed, its related target Checkpoint, the
// target's Spec and Initiative, so a re-run sees what the last run wrote and a test asserts
// the graph's end state through the views below. The git and forge half is recorders: the
// revert on main, the successor's branch and seed. failAt names one leg to fail once (a
// crash there), for the resume tests; heal lifts a fault injected on the graph.
type rollbackRec struct {
	jinbeSeamRec
	target       string      // the Rollback's related Checkpoint; "" → none
	targetSt     string      // the target Checkpoint's status
	targetIn     string      // the target Checkpoint's parent (membership edge); an Initiative
	targetLabels []string    // the target Checkpoint's labels
	onMain       bool        // the target's Checkpoint: trailer is on main
	noSpec       bool        // the target resolves no Spec
	body         string      // the Rollback's seeded body (breakage evidence)
	preSucc      *string     // non-nil → the Rollback already has a successor Checkpoint with this body
	revertErr    error       // non-nil → git.Revert failure
	failAt       string      // revert|successor|cut|reapply|build|close: fail that leg once
	reverted     [][2]string // (squash, trailer) per Revert call

	g *bdtest.Fake // the seeded graph

	reverts  int               // revert commits written to main
	branches map[string]string // branch → tip
	seeds    int               // reapply commits written

	gitlab      bool       // land_strategy gitlab: the revert goes through an MR
	pushes      []string   // pushRevertMR pins, one per push
	mrURL       string     // pushRevertMR's MR web URL
	pushRepos   []git.Repo // the repo each pushRevertMR call named
	built       int        // revertOnto calls
	pushReverts int        // revertPushLeg calls (the push strategy's revert)
	mrClosed    []int      // forgeCloseMR iids
	mergedAt    string     // firstParent's answer: the normalised merge M
	closedAtSet []string   // successors existing when an MR was closed
}

func (r *rollbackRec) crash(leg string) error {
	if r.failAt == leg {
		r.failAt = ""
		return errors.New("crash at " + leg)
	}
	return nil
}

// stubRollbackSeams seeds the Rollback's graph and fakes its git and forge seams. The bd
// vars stay bound to bd, so every spawn, write and close lands on the seeded graph.
func stubRollbackSeams(t *testing.T, r *rollbackRec) {
	t.Helper()
	stubRollbackGitSeams(t, r)
	seedRollbackGraph(t, r)
}

// stubRollbackGitSeams fakes the Rollback leg's git and forge seams over the jinbe git half.
func stubRollbackGitSeams(t *testing.T, r *rollbackRec) {
	t.Helper()
	r.gated = !r.gitlab
	stubJinbeGitSeams(t, &r.jinbeSeamRec)
	oOnto, oPush, oFP, oCloseMR := revertOnto, pushRevertMR, firstParent, forgeCloseMR
	t.Cleanup(func() {
		revertOnto, pushRevertMR, firstParent, forgeCloseMR = oOnto, oPush, oFP, oCloseMR
	})
	revertOnto = func(base, squash, trailer string) (string, error) {
		r.built++
		r.reverted = append(r.reverted, [2]string{base + " " + squash, trailer})
		return "pinsha", nil
	}
	pushRevertMR = func(repo git.Repo, id, trailer, pin string) (*git.LandPending, error) {
		r.pushRepos = append(r.pushRepos, repo)
		r.pushes = append(r.pushes, id+" "+trailer+" "+pin)
		return &git.LandPending{MR: 9, WebURL: r.mrURL, Pushed: true, Opened: len(r.pushes) == 1}, nil
	}
	firstParent = func(x string) (string, error) { return cmp.Or(r.mergedAt, x), nil }
	forgeCloseMR = func(p forge.Project, iid int) error {
		r.projects = append(r.projects, p)
		r.mrClosed = append(r.mrClosed, iid)
		r.closedAtSet = append(r.closedAtSet, fmt.Sprint(len(r.successors())))
		return nil
	}
	oRevert, oCut, oReapply, oLanded, oRevertPush := revertCommit, cutBranch, reapply, landedBase, revertPushLeg
	t.Cleanup(func() {
		revertCommit, cutBranch, reapply, landedBase, revertPushLeg = oRevert, oCut, oReapply, oLanded, oRevertPush
	})
	r.branches = map[string]string{}
	landedBase = func(trailer string) (string, error) {
		if r.onMain && trailer == "Checkpoint: "+r.target {
			return "squashsha", nil
		}
		if r.trailerLanded && trailer == "Reverts-Checkpoint: "+r.target {
			return "mergedsha", nil
		}
		return "", git.ErrNotLanded
	}
	revertCommit = func(squash, trailer string) (string, error) {
		r.reverted = append(r.reverted, [2]string{squash, trailer})
		if r.revertErr != nil {
			return "", r.revertErr
		}
		if r.reverts == 0 { // trailer-idempotent, like git.Revert
			r.reverts++
		}
		return "revertsha", r.crash("revert")
	}
	revertPushLeg = func(squash, trailer string) (string, error) {
		r.pushReverts++
		return revertCommit(squash, trailer)
	}
	cutBranch = func(name, base string) (bool, error) {
		if _, ok := r.branches[name]; !ok {
			r.branches[name] = base
		}
		if r.failAt == "build" { // the successor exists and is cut: the Build spawn fails
			r.failAt = ""
			r.g.FailOn("Create", "*", errors.New("crash at build"))
		}
		return true, r.crash("cut")
	}
	reapply = func(branch, revert string) (string, error) {
		if r.branches[branch] == revert {
			r.branches[branch] = "seedsha"
			r.seeds++
		}
		return "seedsha", r.crash("reapply")
	}
}

// seedRollbackGraph installs a bdtest graph holding the Rollback, Claimed, its related
// target Checkpoint, the target's Spec and Initiative, and a pre-existing successor when
// preSucc says so.
func seedRollbackGraph(t *testing.T, r *rollbackRec) {
	t.Helper()
	rb := bd.Bead{ID: "ws-rb", Kind: contract.KindRollback, Description: r.body}
	var rest []bd.Bead
	if r.target != "" {
		rb.Related = []string{r.target}
		cp := bd.Bead{ID: r.target, Kind: contract.KindCheckpoint, Status: r.targetSt, Parent: r.targetIn, Labels: r.targetLabels}
		if !r.noSpec {
			cp.CausedBy = "ws-spec"
			rest = append(rest, bd.Bead{ID: "ws-spec", Kind: contract.KindSpec, Status: "closed"})
		}
		rest = append(rest, cp)
		if r.targetIn != "" {
			st := "open"
			if r.targetIn == "ws-closed-init" {
				st = "closed"
			}
			rest = append(rest, bd.Bead{ID: r.targetIn, Kind: contract.KindInitiative, Status: st, Container: true})
		}
	}
	if r.preSucc != nil {
		rest = append(rest, bd.Bead{ID: "ws-new", Kind: contract.KindCheckpoint, Status: "open", Container: true, CausedBy: "ws-rb", Description: *r.preSucc})
	}
	r.g = bdtest.New(t, append([]bd.Bead{bdtest.Claimed(rb)}, rest...)...)
	switch r.failAt {
	case "successor":
		r.g.FailOn("Create", "*", errors.New("crash at successor"))
	case "close":
		r.g.FailOn("Close", "ws-rb", errors.New("crash at close"))
	}
}

// heal lifts the faults a failAt injected on the graph: the resume after a crash.
func (r *rollbackRec) heal() {
	r.g.Heal("Create", "*")
	r.g.Heal("Close", "ws-rb")
}

// rbDone is whether the Rollback is closed.
func rbDone(r *rollbackRec) bool { c, _ := r.rbClosed(); return c }

// rollback is the Rollback bead as the graph holds it now.
func (r *rollbackRec) rollback() bd.Bead { return r.g.Bead("ws-rb") }

// rbBody is the Rollback's body as the graph holds it now.
func (r *rollbackRec) rbBody() string { return r.rollback().Description }

// rbClosed is whether the Rollback is closed and, once it is, why.
func (r *rollbackRec) rbClosed() (bool, string) {
	rb := r.rollback()
	return rb.Status == "closed", rb.CloseReason
}

// successors are the Checkpoints caused-by the Rollback.
func (r *rollbackRec) successors() []bd.Bead {
	rows, err := r.g.Edges("ws-rb", bd.Up, "caused-by")
	if err != nil {
		panic(err)
	}
	var out []bd.Bead
	for _, row := range rows {
		out = append(out, row.Bead)
	}
	return out
}

// succ is the successor Checkpoint's id, "" when there is none.
func (r *rollbackRec) succ() string {
	if s := r.successors(); len(s) > 0 {
		return s[0].ID
	}
	return ""
}

// builds are the Builds under the successor, open or closed.
func (r *rollbackRec) builds() []bd.Bead {
	var out []bd.Bead
	for _, s := range r.successors() {
		kids, err := r.g.List(bd.Query{Parent: s.ID, All: true})
		if err != nil {
			panic(err)
		}
		for _, k := range kids {
			if k.Kind == contract.KindBuild {
				out = append(out, k)
			}
		}
	}
	return out
}

// holds are the hold Errands blocking the Rollback, open or closed.
func (r *rollbackRec) holds() []bd.Bead {
	rows, err := r.g.Edges("ws-rb", bd.Down, "blocks")
	if err != nil {
		panic(err)
	}
	var out []bd.Bead
	for _, row := range rows {
		if row.Kind == contract.KindErrand {
			out = append(out, row.Bead)
		}
	}
	return out
}

// assertHandedOff checks the full clean-revert end state (ADR 0048): one revert,
// one successor caused-by the Rollback, its branch cut at the revert and seeded
// once, one Build carrying the evidence, and the Rollback closed once.
func assertHandedOff(t *testing.T, r *rollbackRec) {
	t.Helper()
	if r.reverts != 1 {
		t.Errorf("revert commits = %d, want 1", r.reverts)
	}
	succ, builds := r.successors(), r.builds()
	if len(succ) != 1 || succ[0].Kind != contract.KindCheckpoint || !succ[0].Container {
		t.Errorf("successors = %+v, want one container Checkpoint", succ)
	} else if bare := promptguard.BareADRCitations(succ[0].Description); len(bare) > 0 {
		t.Errorf("successor body %q cites %q by bare number", succ[0].Description, bare)
	} else if !strings.Contains(succ[0].Description, "ADR ") {
		t.Errorf("successor body %q must cite its ADR with a slug", succ[0].Description)
	} else if !strings.Contains(succ[0].Description, "Spec: ws-spec") {
		t.Errorf("successor body %q must state the Spec", succ[0].Description)
	}
	if tip := r.branches["checkpoint/"+r.succ()]; tip != "seedsha" || r.seeds != 1 {
		t.Errorf("checkpoint/%s tip %q seeds %d, want cut at the revert and seeded once", r.succ(), tip, r.seeds)
	}
	if len(builds) != 1 || builds[0].Kind != contract.KindBuild || builds[0].Description != r.body {
		t.Errorf("builds = %+v, want one Build carrying %q", builds, r.body)
	} else if want := "Fix what " + r.target + " broke on main"; builds[0].Title != want {
		t.Errorf("Build title = %q, want %q (no kind prefix)", builds[0].Title, want)
	}
	if closed, reason := r.rbClosed(); !closed || reason != bd.HandedOffReason(r.succ()) {
		t.Errorf("Rollback closed %v %q, want closed once, %q", closed, reason, bd.HandedOffReason(r.succ()))
	}
	if body := r.rbBody(); body != r.body {
		t.Errorf("Rollback body = %q, want it unrewritten %q", body, r.body)
	}
}

func openRollback() bd.Bead {
	return bd.Bead{ID: "ws-rb", Kind: contract.KindRollback, Status: "in_progress", Description: "main broke because …"}
}

// Invalid targets close the Rollback "invalid: <why>" and write nothing to main.
func TestRollbackInvalidTargetsCloseWithoutReverting(t *testing.T) {
	for _, tc := range []struct {
		name   string
		r      rollbackRec
		reason string
	}{
		{"no related", rollbackRec{}, "invalid: no related Checkpoint"},
		{"open target", rollbackRec{target: "ws-cp", targetSt: "open", onMain: true}, "invalid: ws-cp not landed"},
		{"no trailer", rollbackRec{target: "ws-cp", targetSt: "closed"}, "invalid: ws-cp has no land trailer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.r
			stubRollbackSeams(t, &r)
			if err := reconcileRollback(openRollback()); err != nil {
				t.Fatalf("reconcileRollback: %v", err)
			}
			if len(r.reverted) != 0 {
				t.Errorf("an invalid Rollback must not touch main, got reverts %v", r.reverted)
			}
			if closed, reason := r.rbClosed(); !closed || reason != tc.reason {
				t.Errorf("Rollback closed %v %q, want closed %q", closed, reason, tc.reason)
			}
			if body := r.rbBody(); body != r.body {
				t.Errorf("a closed Rollback keeps its body, got %q", body)
			}
		})
	}
}

// A landed target is reverted once, keyed on the Reverts-Checkpoint: trailer, then
// handed off to a seeded successor with its Build, and only then the Rollback closes.
func TestRollbackRevertsThenHandsOff(t *testing.T) {
	r := rollbackRec{target: "ws-cp", targetSt: "closed", onMain: true, body: "main broke because …"}
	stubRollbackSeams(t, &r)
	if err := reconcileRollback(r.rollback()); err != nil {
		t.Fatalf("reconcileRollback: %v", err)
	}
	if len(r.reverted) != 1 || r.reverted[0] != [2]string{"squashsha", "Reverts-Checkpoint: ws-cp"} {
		t.Fatalf("want one revert of the squash with the trailer, got %v", r.reverted)
	}
	assertHandedOff(t, &r)
}

// Rollback ignores Errands (Spec D9, FR 40): an Errand the target's land
// released is never read, reopened, closed or named in the handoff.
func TestRollbackIgnoresReleasedErrand(t *testing.T) {
	r := rollbackRec{target: "ws-cp", targetSt: "closed", onMain: true, body: "main broke because …"}
	stubRollbackSeams(t, &r)
	r.g.Seed(bd.Bead{ID: "ws-errand", Kind: contract.KindErrand, Status: "open"})
	r.g.FailOn("Show", "ws-errand", errors.New("the Rollback read the released Errand"))
	if err := reconcileRollback(r.rollback()); err != nil {
		t.Fatalf("reconcileRollback: %v", err)
	}
	assertHandedOff(t, &r)
	if got := fmt.Sprint(r.rollback(), r.successors(), r.builds()); strings.Contains(got, "ws-errand") {
		t.Errorf("the handoff names the released Errand: %s", got)
	}
	if e := r.g.Bead("ws-errand"); e.Status != "open" {
		t.Errorf("released Errand is %s, want untouched", e.Status)
	}
}

// ADR 0003/0048 §3: a crash at any leg resumes on re-dispatch with no duplicate
// revert, successor, seed or Build, and the Rollback stays open until the handoff
// is whole.
func TestRollbackResumesFromEveryLeg(t *testing.T) {
	for _, leg := range []string{"revert", "successor", "cut", "reapply", "build", "close"} {
		t.Run(leg, func(t *testing.T) {
			r := rollbackRec{target: "ws-cp", targetSt: "closed", onMain: true, body: "evidence", failAt: leg}
			stubRollbackSeams(t, &r)
			if err := reconcileRollback(r.rollback()); err == nil {
				t.Fatal("the crashed run must report its error")
			}
			if closed, _ := r.rbClosed(); closed {
				t.Fatal("a crash before the close must leave the Rollback open")
			}
			r.heal()
			for range 2 { // the resume, then a stray re-dispatch of the closed Rollback
				if err := reconcileRollback(r.rollback()); err != nil {
					t.Fatalf("resume: %v", err)
				}
			}
			assertHandedOff(t, &r)
		})
	}
}

// The Build body is the Rollback's evidence, or — empty — reproduce-then-fix at the
// target's land.
func TestBuildBody(t *testing.T) {
	tail := "\n\nTarget squash: sq\nConflicted paths: a.go, b.go" +
		"\nThe revert was skipped because later lands built on it (git log sq..HEAD -- <paths>)."
	for _, c := range []struct {
		name, got, want string
	}{
		{"clean/evidence", buildBody("main broke because x", "ws-cp", "sq"), "main broke because x"},
		{"clean/empty", buildBody(" \n", "ws-cp", "sq"), "Reproduce the breakage on main at ws-cp's land (sq), then fix it."},
		{"fix-forward/evidence", fixForwardBody("main broke because x", "sq", []string{"a.go", "b.go"}), "main broke because x" + tail},
		{"fix-forward/empty", fixForwardBody(" \n", "sq", []string{"a.go", "b.go"}), "Reproduce the breakage on main HEAD, then fix it." + tail},
	} {
		if c.got != c.want {
			t.Errorf("%s: body = %q\nwant %q", c.name, c.got, c.want)
		}
	}
}

// ADR 0069: a dirty main refusing the revert is not a conflict, so the Rollback
// does not fix forward: nothing is handed off, the Rollback stays open, and the
// *MainDirty is the returned error, recorded on revert.failed.
func TestRollbackRevertMainDirtyFilesNoBead(t *testing.T) {
	evs := eventlogtest.Capture(t)
	r := rollbackRec{target: "ws-cp", targetSt: "closed", onMain: true, body: "evidence", revertErr: &git.MainDirty{Path: "/repo"}}
	stubRollbackSeams(t, &r)
	err := reconcileRollback(r.rollback())
	var dirty *git.MainDirty
	if !errors.As(err, &dirty) {
		t.Fatalf("reconcileRollback = %v, want *MainDirty", err)
	}
	if closed, _ := r.rbClosed(); len(r.successors()) != 0 || len(r.builds()) != 0 || closed {
		t.Errorf("a dirty main must hand nothing off (no fix-forward): successors %v builds %v closed %v", r.successors(), r.builds(), closed)
	}
	if len(*evs) != 1 || (*evs)[0].Name != "revert.failed" || !strings.Contains(fmt.Sprint((*evs)[0].Attrs["err"]), "clean main, then re-run") {
		t.Errorf("events = %+v, want one revert.failed carrying the *MainDirty", *evs)
	}
}

// ADR 0049: a conflicting revert fixes forward — nothing reverted, the successor cut
// at main HEAD with no seed, one Build carrying the evidence, the squash, the
// conflicted paths and the skipped-revert line, and the Rollback closed
// "fix-forward: ws-new". A crash at any leg resumes (past the successor
// spawn the decision is pinned on it) with no duplicate successor or Build.
func TestRollbackRevertConflictFixesForward(t *testing.T) {
	for _, leg := range []string{"", "successor", "cut", "build", "close"} {
		for _, body := range []string{"evidence", ""} {
			t.Run(leg+"/"+body, func(t *testing.T) {
				r := rollbackRec{target: "ws-cp", targetSt: "closed", onMain: true, body: body, failAt: leg,
					revertErr: &git.RevertConflict{Base: "mainhead", Paths: []string{"a.go", "b.go"}}}
				stubRollbackSeams(t, &r)
				if err := reconcileRollback(r.rollback()); (err != nil) != (leg != "") {
					t.Fatalf("first run err = %v (crash at %q)", err, leg)
				}
				r.heal()
				for range 2 { // the resume (or a stray re-dispatch), then one more
					if err := reconcileRollback(r.rollback()); err != nil {
						t.Fatalf("resume: %v", err)
					}
				}
				if r.reverts != 0 || r.seeds != 0 {
					t.Errorf("reverts %d seeds %d, want nothing written to main and no seed", r.reverts, r.seeds)
				}
				succ, builds := r.successors(), r.builds()
				if len(succ) != 1 || r.branches["checkpoint/"+r.succ()] != "mainhead" {
					t.Errorf("successors %d branch %v, want one successor cut at main HEAD", len(succ), r.branches)
				}
				if len(succ) == 1 && !strings.Contains(succ[0].Description, "fixing forward") {
					t.Errorf("successor body %q must say it fixes forward, not reverted", succ[0].Description)
				}
				if len(builds) != 1 {
					t.Fatalf("builds = %+v, want one", builds)
				}
				d := builds[0].Description
				want := []string{"squashsha", "a.go, b.go", "revert was skipped because later lands built on it"}
				if body == "" {
					want = append(want, "Reproduce the breakage on main HEAD, then fix it.")
				} else {
					want = append(want, body)
				}
				for _, w := range want {
					if !strings.Contains(d, w) {
						t.Errorf("Build body %q missing %q", d, w)
					}
				}
				if closed, reason := r.rbClosed(); !closed || reason != bd.FixForwardCloseReason(r.succ()) {
					t.Errorf("Rollback closed %v %q, want closed fix-forward", closed, reason)
				}
			})
		}
	}
}

// Once a fix-forward pass has spawned its successor, the decision is pinned
// on it. If main then changes so the revert would apply cleanly (a human reverted the
// later land), the resume still fixes forward — no revert on main, the Build still
// carries the conflicted paths, and the Rollback closes "fix-forward: ws-new".
func TestRollbackFixForwardResumeStaysFixForward(t *testing.T) {
	for _, leg := range []string{"cut", "build", "close"} { // legs past the successor spawn: it is what pins the decision
		t.Run(leg, func(t *testing.T) {
			r := rollbackRec{target: "ws-cp", targetSt: "closed", onMain: true, body: "evidence", failAt: leg,
				revertErr: &git.RevertConflict{Base: "mainhead", Paths: []string{"a.go", "b.go"}}}
			stubRollbackSeams(t, &r)
			if err := reconcileRollback(r.rollback()); err == nil {
				t.Fatal("the crashed run must report its error")
			}
			r.heal()
			r.revertErr = nil // main changed: the revert would now apply cleanly
			if err := reconcileRollback(r.rollback()); err != nil {
				t.Fatalf("resume: %v", err)
			}
			if r.reverts != 0 || r.seeds != 0 {
				t.Errorf("reverts %d seeds %d, want the resume to keep fixing forward", r.reverts, r.seeds)
			}
			if r.branches["checkpoint/"+r.succ()] != "mainhead" {
				t.Errorf("branches %v, want the successor cut at the pinned main HEAD", r.branches)
			}
			if builds := r.builds(); len(builds) != 1 || !strings.Contains(builds[0].Description, "a.go, b.go") {
				t.Errorf("builds = %+v, want one fix-forward Build carrying the conflicted paths", builds)
			}
			if closed, reason := r.rbClosed(); !closed || reason != bd.FixForwardCloseReason(r.succ()) {
				t.Errorf("Rollback closed %v %q, want closed fix-forward", closed, reason)
			}
		})
	}
}

// A failed revert that is not a conflict is loud and leaves the Rollback open; a
// manual unclaim and re-dispatch converges (ADR 0052: no lease).
func TestRollbackRevertErrorLeavesOpen(t *testing.T) {
	r := rollbackRec{target: "ws-cp", targetSt: "closed", onMain: true, revertErr: errors.New("dirty tree")}
	stubRollbackSeams(t, &r)
	if err := reconcileRollback(openRollback()); err == nil {
		t.Fatal("a failed revert must propagate")
	}
	if closed, _ := r.rbClosed(); closed {
		t.Error("a failed revert must not close the Rollback")
	}
}

// The revert records revert.done / revert.failed (Spec FR42), the land.done twin —
// or revert.conflict for a planned fix-forward (ADR 0049) — and the handoff
// handoff.done with the successor.
func TestRevertIsAnEvent(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{{nil, "revert.done"}, {errors.New("x"), "revert.failed"}, {&git.RevertConflict{Base: "b", Paths: []string{"a.go"}}, "revert.conflict"}} {
		evs := eventlogtest.Capture(t)
		r := &rollbackRec{target: "ws-cp", targetSt: "closed", onMain: true, revertErr: tc.err}
		stubRollbackSeams(t, r)
		reconcileRollback(r.rollback())
		if len(*evs) < 1 || (*evs)[0].Name != tc.want {
			t.Fatalf("events = %+v, want %s first", *evs, tc.want)
		}
		if a := (*evs)[0].Attrs; a["bead"] != "ws-rb" || a["target"] != "ws-cp" || a["into"] != git.Mainline() {
			t.Errorf("%s attrs = %v", tc.want, a)
		}
		if tc.want != "revert.failed" && (len(*evs) != 2 || (*evs)[1].Name != "handoff.done" || (*evs)[1].Attrs["successor"] != r.succ()) {
			t.Errorf("a clean or fix-forward revert must then record handoff.done to ws-new, events = %+v", *evs)
		}
	}
}

// Run dispatches on kind: a Rollback reaches reconcileRollback.
func TestRunDispatchesRollback(t *testing.T) {
	r := rollbackRec{target: "ws-cp", targetSt: "closed", onMain: true}
	stubRollbackSeams(t, &r)
	if err := (Jinbe{}).Run(stubCtx{}, contract.Bead{ID: "ws-rb", Kind: contract.KindRollback}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if closed, _ := r.rbClosed(); len(r.reverted) != 1 || !closed {
		t.Errorf("Run(rollback) must revert then close, got %v %v", r.reverted, closed)
	}
}

// A closed Rollback is done (handed off, or invalid): a stray re-dispatch writes
// nothing — no revert, no second successor or Build, no second close.
func TestClosedRollbackIsNoop(t *testing.T) {
	r := rollbackRec{target: "ws-cp", targetSt: "closed", onMain: true}
	stubRollbackSeams(t, &r)
	r.g.Mutate("ws-rb", func(b *bd.Bead) { b.Status, b.CloseReason = "closed", "handed off: ws-old" })
	rb := r.rollback()
	if err := reconcileRollback(rb); err != nil {
		t.Fatalf("reconcileRollback: %v", err)
	}
	writes := slices.DeleteFunc(r.g.Calls(), func(c string) bool {
		return strings.HasPrefix(c, "Show ") || strings.HasPrefix(c, "List") || strings.HasPrefix(c, "Edges ")
	})
	if len(r.reverted) != 0 || len(r.successors()) != 0 || len(r.builds()) != 0 || len(writes) != 0 || r.rollback().Description != rb.Description {
		t.Errorf("a closed Rollback must write nothing, got reverts %v successors %v builds %v, graph writes %v", r.reverted, r.successors(), r.builds(), writes)
	}
}

// A drained Checkpoint with no Approval at head gets exactly one bare Review from
// Jinbe (Spec D8, FR 29), and a re-run spawns no second one.
func TestDrainedCheckpointGetsOneReview(t *testing.T) {
	r := &jinbeSeamRec{kids: []bd.Bead{{ID: "b1", Kind: contract.KindBuild, Status: "closed"}}}
	r.claimCheckpoint = true
	stubJinbeSeams(t, r)
	for range 2 {
		if err := reconcileCheckpoint(openCheckpoint()); err != nil {
			t.Fatalf("reconcileCheckpoint: %v", err)
		}
	}
	if len(r.spawned()) != 1 {
		t.Fatalf("spawned %d, want exactly one Review", len(r.spawned()))
	}
	rev := r.spawned()[0]
	if rev.Kind != contract.KindReview || rev.Container {
		t.Errorf("Review must be a kind:review leaf, got %+v", rev)
	}
	if want := "Built slice of checkpoint ws-cp"; rev.Title != want {
		t.Errorf("Review title = %q, want %q", rev.Title, want)
	}
	if _, hasPin := git.ParseCommit(rev.Description); hasPin {
		t.Errorf("Review must be spawned bare (Usopp pins HEAD), got %q", rev.Description)
	}
	if len(r.landed)+len(r.closed()) != 0 {
		t.Errorf("an unapproved Checkpoint must not land or close, got landed=%v closed=%v", r.landed, r.closed())
	}
}

// The pre-review conflict probe (Spec FR 1, 2, 6, 7, 9, 10, 12): a collision files the
// Checkpoint's Conflict instead of the Review, a re-run files no second one, and a
// probe failure spawns neither.
func TestPreReviewProbe(t *testing.T) {
	built := []bd.Bead{{ID: "b1", Kind: contract.KindBuild, Status: "closed"}}
	t.Run("clean spawns the Review", func(t *testing.T) {
		r := &jinbeSeamRec{kids: built, head: "tip1"}
		r.claimCheckpoint = true
		r.claimCheckpoint = true
		stubJinbeSeams(t, r)
		if err := reconcileCheckpoint(openCheckpoint()); err != nil {
			t.Fatal(err)
		}
		if len(r.spawned()) != 1 || r.spawned()[0].Kind != contract.KindReview || r.probeCalls != 1 {
			t.Errorf("spawned %v probes %d, want one Review after one probe", r.spawned(), r.probeCalls)
		}
	})
	for name, tc := range map[string]struct {
		err     error
		clashes []string
	}{
		"textual conflict": {err: &git.RebaseConflict{Base: "basesha"}},
		"adr clash":        {err: &git.NumberClash{Base: "basesha", Clashes: []string{"0042-a.md"}}, clashes: []string{"0042-a.md"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := &jinbeSeamRec{kids: built, head: "tip1", probeErr: tc.err}
			r.claimCheckpoint = true
			stubJinbeSeams(t, r)
			for range 2 { // the second pass finds the Conflict open
				if err := reconcileCheckpoint(openCheckpoint()); err != nil {
					t.Fatalf("a collision becomes a bead, not an error: %v", err)
				}
			}
			if len(r.spawned()) != 1 || r.spawned()[0].Kind != contract.KindConflict {
				t.Fatalf("want exactly one Conflict and no Review, got %v", r.spawned())
			}
			c := r.spawned()[0]
			if base, ok := git.ParseBase(c.Description); !ok || base != "basesha" {
				t.Errorf("Base: pin missing in %q", c.Description)
			}
			if tip, ok := git.ParseTip(c.Description); !ok || tip != "tip1" {
				t.Errorf("Tip: pin missing in %q", c.Description)
			}
			if want := "Checkpoint ws-cp conflicts with main"; c.Title != want {
				t.Errorf("title = %q, want %q", c.Title, want)
			}
			if !strings.Contains(c.Description, "before review") || strings.Contains(c.Description, "re-lands") || strings.Contains(c.Description, "Checkpoint-land") {
				t.Errorf("body must say found before review, not at a land: %q", c.Description)
			}
			for _, cl := range tc.clashes {
				if !strings.Contains(c.Description, "numbered-file clash") || !strings.Contains(c.Description, cl) {
					t.Errorf("clash variant must name %q: %q", cl, c.Description)
				}
			}
		})
	}
	t.Run("a repo = context probes the child", func(t *testing.T) {
		child := git.Repo("/ws/child")
		oRepo := repoDirOf
		t.Cleanup(func() { repoDirOf = oRepo })
		repoDirOf = func(bd.Bead) (git.Repo, string) { return child, "child" }
		r := &jinbeSeamRec{kids: built, head: "tip1", probeErr: &git.RebaseConflict{Base: "basesha"}}
		r.claimCheckpoint = true
		stubJinbeSeams(t, r)
		oChild := repoHead
		t.Cleanup(func() { repoHead = oChild })
		repoHead = func(repo git.Repo) func(string) (string, error) {
			if repo != child {
				t.Errorf("tip read in %q, want the child", repo)
			}
			return func(string) (string, error) { return "childtip", nil }
		}
		if err := reconcileCheckpoint(openCheckpoint()); err != nil {
			t.Fatal(err)
		}
		if len(r.probeRepos) != 1 || r.probeRepos[0] != child {
			t.Errorf("base resolved in %v, want the child", r.probeRepos)
		}
		if len(r.spawned()) != 1 {
			t.Fatalf("spawned %v", r.spawned())
		}
		if tip, _ := git.ParseTip(r.spawned()[0].Description); tip != "childtip" {
			t.Errorf("Tip pin %q, want the child's", tip)
		}
	})
	t.Run("probe error spawns neither", func(t *testing.T) {
		boom := errors.New("git broke")
		r := &jinbeSeamRec{kids: built, probeErr: boom}
		stubJinbeSeams(t, r)
		if err := reconcileCheckpoint(openCheckpoint()); !errors.Is(err, boom) {
			t.Errorf("err = %v, want the probe error", err)
		}
		if len(r.spawned()) != 0 {
			t.Errorf("spawned %v, want nothing", r.spawned())
		}
	})
	t.Run("review not due runs no probe", func(t *testing.T) {
		r := &jinbeSeamRec{kids: built, efforts: &git.EffortSet{Branches: map[string]bool{"b1": true}}, probeErr: errors.New("x")}
		stubJinbeSeams(t, r)
		if err := reconcileCheckpoint(openCheckpoint()); err != nil || r.probeCalls != 0 {
			t.Errorf("err %v probes %d, want none", err, r.probeCalls)
		}
	})
}

// A closed member still holding effort/<id>, or an open pivot, holds the Review
// (FRs 28–29): Jinbe spawns nothing and waits.
func TestReviewHeldByLiveRefOrPivot(t *testing.T) {
	built := []bd.Bead{{ID: "b1", Kind: contract.KindBuild, Status: "closed"}}
	for name, r := range map[string]*jinbeSeamRec{
		"live effort ref": {kids: built, efforts: &git.EffortSet{Branches: map[string]bool{"b1": true}}},
		"open pivot":      {kids: built, pivots: []bd.Bead{{ID: "p1", Kind: contract.KindPivot, Status: "open"}}},
	} {
		stubJinbeSeams(t, r)
		if err := reconcileCheckpoint(openCheckpoint()); err != nil {
			t.Fatalf("%s: reconcileCheckpoint: %v", name, err)
		}
		if len(r.spawned()) != 0 {
			t.Errorf("%s: spawned %v, want no Review", name, r.spawned())
		}
	}
}

// A tip moved past a stale Approval (a late integrate) gets a fresh Review (FR 31);
// one at head lands instead.
func TestStaleApprovalGetsFreshReview(t *testing.T) {
	r := &jinbeSeamRec{
		head:         "newtip",
		approvalBody: "Commit: oldpin",
		kids: []bd.Bead{
			{ID: "b1", Kind: contract.KindBuild, Status: "closed"},
			{ID: "a1", Kind: contract.KindApproval, Status: "closed", CloseReason: bd.ApprovedReason, Description: "Commit: oldpin"},
		},
	}
	r.claimCheckpoint = true
	stubJinbeSeams(t, r)
	stubVerify(t, git.RenumberVerdict{}, nil) // the stale pin is not a renumber of the head: a bare Review
	if err := reconcileCheckpoint(openCheckpoint()); err != nil {
		t.Fatalf("reconcileCheckpoint: %v", err)
	}
	if len(r.landed) != 0 || len(r.spawned()) != 1 || r.spawned()[0].Kind != contract.KindReview {
		t.Errorf("landed=%v spawned=%v; want no land and one fresh Review", r.landed, r.spawned())
	}
}

// Spec D2, FR32: a Rollback's successor Checkpoint joins the rolled-back
// Checkpoint's Initiative only while it is unclosed; the Rollback-born Build
// stays a plain member of the successor.
func TestRollbackSuccessorJoinsAnUnclosedInitiative(t *testing.T) {
	for _, tc := range []struct{ parent, want string }{{"ws-init", "ws-init"}, {"ws-closed-init", ""}, {"", ""}} {
		t.Run(tc.parent, func(t *testing.T) {
			r := rollbackRec{target: "ws-cp", targetSt: "closed", targetIn: tc.parent, onMain: true, body: "main broke"}
			stubRollbackSeams(t, &r)
			if err := reconcileRollback(r.rollback()); err != nil {
				t.Fatalf("reconcileRollback: %v", err)
			}
			if succ := r.successors(); len(succ) != 1 || succ[0].Parent != tc.want {
				t.Errorf("successors %+v, want one with Parent %q", succ, tc.want)
			}
			if builds := r.builds(); len(builds) != 1 || builds[0].Parent != r.succ() {
				t.Errorf("builds %+v, want one member Build of the successor %s", builds, r.succ())
			}
		})
	}
}

// chartLandingRun runs reconcileLanding over a Landing whose parent is a Chart.
func chartLandingRun(r *jinbeSeamRec, pin string) error {
	r.rg.Mutate("ws-cp", func(b *bd.Bead) {
		b.Kind, b.Status, b.Assignee, b.Title = contract.KindChart, "in_progress", bdtest.Actor, "a chart"
	})
	return landingRun(r, pin)
}

// A Chart-parent Landing lands chart/<id> and closes landed: <sha>.
func TestChartLandingLandsThenClosesLanded(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", rewritten: true}
	stubJinbeSeams(t, r)
	if err := chartLandingRun(r, "cafef00d"); err != nil {
		t.Fatalf("reconcileLanding: %v", err)
	}
	if !slices.Equal(r.landed, []string{"chart/ws-cp"}) || !slices.Equal(r.closed(), []string{"ws-land"}) || r.reasons()[0] != "landed: landsha" {
		t.Errorf("landed %v closed %v %v, want chart/ws-cp landed and the Landing closed landed: landsha", r.landed, r.closed(), r.reasons())
	}
}

// A Chart-parent rebase conflict files the chart-conflict (rebase variant, Base:/Tip:
// pins), an ADR clash the clash variant; each closes the Landing obsolete: conflict.
func TestChartLandingConflictFilesChartConflict(t *testing.T) {
	for name, tc := range map[string]struct {
		err     error
		variant string
	}{
		"rebase": {&git.RebaseConflict{Base: "basesha"}, nami.ConflictRebase},
		"clash":  {&git.NumberClash{Clashes: []string{"docs/adr/0031-a.md"}, Base: "basesha"}, nami.ConflictNumberClash},
	} {
		t.Run(name, func(t *testing.T) {
			r := &jinbeSeamRec{head: "cafef00d", landErr: tc.err, rewritten: true}
			stubJinbeSeams(t, r)
			if err := chartLandingRun(r, "cafef00d"); err != nil {
				t.Fatalf("a conflict must NOT propagate: %v", err)
			}
			if len(r.spawned()) != 1 || r.spawned()[0].Kind != contract.KindChartConflict || r.spawned()[0].Container {
				t.Fatalf("spawned %+v, want one chart-conflict leaf", r.spawned())
			}
			if got := r.spawned()[0].DiscoveredFrom; !slices.Equal(got, []string{"ws-land"}) {
				t.Errorf("DiscoveredFrom = %q, want the Landing ws-land", got)
			}
			d := r.spawned()[0].Description
			if base, _ := git.ParseBase(d); base != "basesha" {
				t.Errorf("body %q lacks Base: basesha", d)
			}
			if tip, _ := git.ParseTip(d); tip != "cafef00d" {
				t.Errorf("body %q lacks Tip: cafef00d", d)
			}
			if !strings.Contains(d, "variant: "+tc.variant) {
				t.Errorf("body %q lacks variant %s", d, tc.variant)
			}
			if want := "a chart conflicts with main"; r.spawned()[0].Title != want {
				t.Errorf("title = %q, want %q", r.spawned()[0].Title, want)
			}
			if !slices.Equal(r.closed(), []string{"ws-land"}) || r.reasons()[0] != "obsolete: conflict" {
				t.Errorf("closed %v %v, want the Landing obsolete: conflict", r.closed(), r.reasons())
			}
		})
	}
}

func gateRun(t *testing.T, r *jinbeSeamRec) (error, []eventlogtest.Event) {
	t.Helper()
	r.gated, r.head = true, "cafef00d"
	evs := eventlogtest.Capture(t)
	stubJinbeSeams(t, r)
	err := reconcileLanding(r.landing("cafef00d"))
	return err, *evs
}

func TestGatedLanding(t *testing.T) {
	moved := &git.BaseMoved{Base: "b", Now: "n"}
	infra := &looplock.InfraError{Err: errors.New("no nix"), Tail: "tail", Timeout: true}
	for _, tc := range []struct {
		name        string
		r           jinbeSeamRec
		wantErr     bool
		reason      string
		composes    int
		events      []string
		lastAttempt int
	}{
		{"pass lands the composed sha", jinbeSeamRec{}, false, "landed: composed1", 1, []string{"gate.started", "gate.passed", "land.done"}, 1},
		{"infra failure leaves it open", jinbeSeamRec{gateErr: infra}, true, "", 1, []string{"gate.started", "gate.infra"}, 1},
		{"base moved twice then landed is attempt 3", jinbeSeamRec{landErrs: []error{moved, moved}}, false, "landed: composed3", 3,
			[]string{"gate.started", "gate.passed", "gate.started", "gate.passed", "gate.started", "gate.passed", "land.done"}, 3},
		{"base moved 3 times is pending", jinbeSeamRec{landErrs: []error{moved, moved, moved}}, false, "", 3,
			[]string{"gate.started", "gate.passed", "gate.started", "gate.passed", "gate.started", "gate.passed", "gate.pending"}, 3},
		{"pin moved is obsolete", jinbeSeamRec{landErrs: []error{&git.PinMoved{Branch: "b", Pin: "p", Now: "n"}}}, false, "obsolete: branch advanced without landing", 1,
			[]string{"gate.started", "gate.passed", "land.failed"}, 1},
		{"compose conflict never builds", jinbeSeamRec{composeErr: &git.RebaseConflict{Base: "basesha"}}, false, "obsolete: conflict", 1, []string{"land.failed"}, 0},
		{"compose clash never builds", jinbeSeamRec{composeErr: &git.NumberClash{Base: "basesha", Clashes: []string{"x"}}}, false, "obsolete: conflict", 1, []string{"land.failed"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.r
			err, evs := gateRun(t, &r)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			var reason string
			if len(r.reasons()) > 0 {
				reason = r.reasons()[len(r.reasons())-1]
			}
			if reason != tc.reason || r.composes != tc.composes {
				t.Errorf("reason %q composes %d, want %q %d", reason, r.composes, tc.reason, tc.composes)
			}
			if got := eventlogtest.Names(evs); !slices.Equal(got, tc.events) && !(len(got) == 0 && len(tc.events) == 0) {
				t.Fatalf("events = %v, want %v", got, tc.events)
			}
			if tc.r.composeErr != nil {
				if r.gates != 0 {
					t.Errorf("gate build ran after a compose failure")
				}
				return
			}
			last := evs[len(evs)-1]
			if last.Name == "land.done" || last.Name == "land.failed" {
				last = evs[len(evs)-2]
			}
			a := last.Attrs
			if a["bead"] != "ws-land" || a["pin"] != "cafef00d" || fmt.Sprint(a["attempt"]) != fmt.Sprint(tc.lastAttempt) {
				t.Errorf("%s attrs = %v", last.Name, a)
			}
		})
	}
}

// FR6/FR9: a container that advanced off the Landing's pin since the pre-check, on
// the first compose or after a BaseMoved, closes it obsolete before any build or land.
func TestGatedLandingContainerMovedOffPin(t *testing.T) {
	moved := &git.BaseMoved{Base: "b", Now: "n"}
	for _, tc := range []struct {
		name            string
		r               jinbeSeamRec
		composes, gates int
	}{
		{"on the first compose", jinbeSeamRec{composePins: []string{"newtip"}}, 1, 0},
		{"on attempt 2 after BaseMoved", jinbeSeamRec{composePins: []string{"cafef00d", "newtip"}, landErrs: []error{moved}}, 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.r
			err, _ := gateRun(t, &r)
			if err != nil || !slices.Equal(r.reasons(), []string{"obsolete: branch advanced without landing"}) {
				t.Fatalf("err %v reasons %v", err, r.reasons())
			}
			if r.composes != tc.composes || r.gates != tc.gates || r.sbLands != tc.gates {
				t.Errorf("composes %d gates %d lands %d, want %d %d", r.composes, r.gates, r.sbLands, tc.composes, tc.gates)
			}
		})
	}
}

// The gate.infra event carries its tail and timeout at Error; gate.pending is Warn.
func TestGateEventFields(t *testing.T) {
	_, evs := gateRun(t, &jinbeSeamRec{gateErr: &looplock.InfraError{Err: errors.New("x"), Tail: "tail", Timeout: true}})
	e := evs[1]
	if e.Name != "gate.infra" || e.Level != slog.LevelError || e.Attrs["err"] != "tail" || e.Attrs["timeout"] != true || e.Attrs["composed"] != "composed1" || e.Attrs["base"] != "base1" {
		t.Errorf("gate.infra = %+v", e)
	}
	if s := evs[0]; s.Attrs["ref"] != "refs/mugicrew/gate/ws-land" {
		t.Errorf("gate.started = %+v", s)
	}
	_, evs = gateRun(t, &jinbeSeamRec{gateErr: &looplock.InfraError{Err: errors.New("update-ref failed")}})
	if e := evs[1]; e.Name != "gate.infra" || e.Attrs["err"] != "update-ref failed" {
		t.Errorf("empty-tail gate.infra = %+v", e)
	}
	moved := &git.BaseMoved{}
	_, evs = gateRun(t, &jinbeSeamRec{landErrs: []error{moved, moved, moved}})
	if p := evs[len(evs)-1]; p.Name != "gate.pending" || p.Level != slog.LevelWarn || p.Attrs["composed"] != "composed3" {
		t.Errorf("gate.pending = %+v", p)
	}
}

// A non-local strategy never composes or gates a Checkpoint's or a Chart's Landing.
func TestNonLocalStrategyNeverGates(t *testing.T) {
	for _, chart := range []bool{false, true} {
		r := &jinbeSeamRec{head: "cafef00d", rewritten: true}
		stubJinbeSeams(t, r)
		run := func() error { return reconcileLanding(r.landing("cafef00d")) }
		if chart {
			run = func() error { return chartLandingRun(r, "cafef00d") }
		}
		if err := run(); err != nil || r.composes+r.gates != 0 || len(r.landed) != 1 {
			t.Errorf("chart %v: err %v composes %d gates %d landed %v", chart, err, r.composes, r.gates, r.landed)
		}
	}
}

// A Chart's Landing under the local strategy composes and gates like a Checkpoint's (ADR 0443).
func TestChartLandingUnderLocalIsGated(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", gated: true, rewritten: true} // rewritten: the Chart has a commit ahead of main
	stubJinbeSeams(t, r)
	if err := chartLandingRun(r, "cafef00d"); err != nil || r.composes != 1 || r.gates != 1 || !slices.Equal(r.landed, []string{"chart/ws-cp"}) {
		t.Errorf("err %v composes %d gates %d landed %v", err, r.composes, r.gates, r.landed)
	}
	if got := r.reasons(); !slices.Equal(got, []string{"landed: composed1"}) {
		t.Errorf("reasons %v, want the composed sha landed", got)
	}
}

// Under the local strategy a Chart whose pinned head is an ancestor of main (nothing
// ahead) lands as an Anchor: pin at main's tip: no land, the Landing closes landed:
// <pin>, and a retry with the pin written closes it again without landing (ADR 0358).
func TestLocalChartWithNothingAheadLandsAsPin(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", gated: true}
	chart := bd.Bead{ID: "ws-cp", Kind: contract.KindChart, Status: "open", Description: "body\n"}
	g := seedJinbe(t, r, openLanding("cafef00d"), chart)
	landBranch = func(branch, _ string, _ git.LandStrategy) (string, error) {
		r.landed = append(r.landed, branch)
		return "landsha", nil
	}
	if err := reconcileLanding(g.Bead("ws-land")); err != nil {
		t.Fatalf("reconcileLanding: %v", err)
	}
	if len(r.landed) != 0 {
		t.Errorf("landed %v, want no squash for a Chart with nothing ahead", r.landed)
	}
	if got := g.Bead("ws-cp").Description; got != "body\nAnchor: basesha" && !strings.Contains(got, "\nAnchor: basesha") || strings.Count(got, "Anchor:") != 1 {
		t.Fatalf("Chart body %q, want its text with one Anchor: basesha", got)
	}
	if l := g.Bead("ws-land"); l.Open() || l.CloseReason != "landed: basesha" {
		t.Errorf("Landing %s %q, want closed landed: basesha", l.Status, l.CloseReason)
	}
	// Retry after the pin write: the pin is the landed fact, so nothing lands or is re-pinned.
	pinned := g.Bead("ws-cp").Description
	g.Seed(bdtest.Claimed(openLanding("cafef00d"))) // a fresh open Landing over the pinned Chart
	if err := reconcileLanding(g.Bead("ws-land")); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if l := g.Bead("ws-land"); len(r.landed) != 0 || g.Bead("ws-cp").Description != pinned || l.CloseReason != "landed: basesha" {
		t.Errorf("retry landed %v Chart %q Landing %q, want only the landed: basesha close", r.landed, g.Bead("ws-cp").Description, l.CloseReason)
	}
}

// Under gitlab a Chart whose pinned head is an ancestor of the fetched Forge main opens no
// Land MR: the pin is written at the fetched main, a stale open MR is noted and closed, and
// only then the Landing closes landed: <pin>; the Closed-MR hold is never filed (ADR 0358).
func TestGitlabChartWithNothingAheadLandsAsPin(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", openMR: &forge.MR{IID: 9, State: "opened"}}
	chart := bd.Bead{ID: "ws-cp", Kind: contract.KindChart, Status: "open", Description: "body\n"}
	l := openLanding("cafef00d")
	l.Description += "\nMR: !9\n"
	g := seedJinbe(t, r, l, chart)
	landBranch = func(branch, _ string, _ git.LandStrategy) (string, error) {
		r.landed = append(r.landed, branch)
		return "landsha", nil
	}
	if err := reconcileLanding(g.Bead("ws-land")); err != nil {
		t.Fatalf("reconcileLanding: %v", err)
	}
	holds, _ := bd.OpenBlockers("ws-cp")
	if len(r.landed) != 0 || len(holds) != 0 {
		t.Errorf("landed %v holds %v, want no land and no hold", r.landed, holds)
	}
	if got := g.Bead("ws-cp").Description; !strings.HasPrefix(got, "body\n") || strings.Count(got, "Anchor: forgesha") != 1 {
		t.Fatalf("Chart body %q, want its text with Anchor: forgesha once", got)
	}
	if !slices.Equal(r.mrsClosed, []int{9}) || len(r.sends) != 1 || !strings.Contains(r.sends[0], "note !9 ") || !strings.Contains(r.sends[0], "landed as a pin") {
		t.Errorf("MRs closed %v sends %q, want a pin note then MR 9 closed", r.mrsClosed, r.sends)
	}
	if l := g.Bead("ws-land"); l.Open() || l.CloseReason != "landed: forgesha" {
		t.Errorf("Landing %s %q, want closed landed: forgesha", l.Status, l.CloseReason)
	}
}

// A builder failure files exactly one base-pinned Critique and closes the Landing
// obsolete: build failed; a matching open Critique dedupes without building.
func TestGatedLandingBuilderFailure(t *testing.T) {
	fail := &looplock.BuilderError{Drv: "/nix/store/x.drv", Log: "boom"}
	t.Run("files a Critique", func(t *testing.T) {
		r := &jinbeSeamRec{gateErr: fail}
		err, evs := gateRun(t, r)
		if err != nil || len(r.spawned()) != 1 || r.gates != 1 {
			t.Fatalf("err %v spawned %v gates %d", err, r.spawned(), r.gates)
		}
		c := r.spawned()[0]
		base, _ := git.ParseBase(c.Description)
		tip, _ := git.ParseTip(c.Description)
		if c.Kind != contract.KindCritique || c.Container || c.Title != "Checkpoint ws-cp fails the pinned nix build" || !slices.Equal(c.DiscoveredFrom, []string{"ws-land"}) || base != "base1" || tip != "cafef00d" {
			t.Errorf("critique = %+v", c)
		}
		for _, want := range []string{"Drv: /nix/store/x.drv", "```\nboom\n```", "nix build .#mugicrew -L"} {
			if !strings.Contains(c.Description, want) {
				t.Errorf("body missing %q:\n%s", want, c.Description)
			}
		}
		if !slices.Equal(r.reasons(), []string{"obsolete: build failed"}) || !slices.Equal(r.closed(), []string{"ws-land"}) {
			t.Errorf("closed %v %v", r.closed(), r.reasons())
		}
		if got := eventlogtest.Names(evs); !slices.Equal(got, []string{"gate.started", "gate.failed"}) {
			t.Fatalf("events = %v", got)
		}
		e := evs[1]
		if e.Level != slog.LevelError || e.Attrs["drv"] != "/nix/store/x.drv" || e.Attrs["critique"] != "ws-cp.1" || e.Attrs["composed"] != "composed1" || e.Attrs["attempt"] != 1 {
			t.Errorf("gate.failed = %+v", e)
		}
		if _, ok := e.Attrs["dur_ms"]; !ok {
			t.Errorf("gate.failed lacks dur_ms: %v", e.Attrs)
		}
	})
	t.Run("matching open Critique dedupes without building", func(t *testing.T) {
		body := git.BasePin("base1") + "\n" + git.TipPin("cafef00d")
		r := &jinbeSeamRec{kids: []bd.Bead{{ID: "ws-crit", Kind: contract.KindCritique, Status: "open", Description: body}}}
		err, evs := gateRun(t, r)
		if err != nil || r.gates != 0 || len(r.spawned()) != 0 {
			t.Fatalf("err %v gates %d spawned %v", err, r.gates, r.spawned())
		}
		if !slices.Equal(r.reasons(), []string{"obsolete: build failed"}) {
			t.Errorf("reasons %v", r.reasons())
		}
		if len(evs) != 1 || evs[0].Name != "gate.failed" || evs[0].Attrs["critique"] != "deduped" || evs[0].Level != slog.LevelError {
			t.Errorf("events = %+v", evs)
		}
	})
	t.Run("a Critique on another base does not dedupe", func(t *testing.T) {
		body := git.BasePin("old") + "\n" + git.TipPin("cafef00d")
		r := &jinbeSeamRec{gateErr: fail, kids: []bd.Bead{{ID: "ws-crit", Kind: contract.KindCritique, Status: "open", Description: body}}}
		err, evs := gateRun(t, r)
		if err != nil || r.gates != 1 {
			t.Errorf("err %v gates %d", err, r.gates)
		}
		// the open-child guard absorbs the failure: nothing spawned, the event records it as absorbed
		if len(r.spawned()) != 0 || len(evs) == 0 || evs[len(evs)-1].Name != "gate.failed" || evs[len(evs)-1].Attrs["critique"] != "absorbed" {
			t.Errorf("spawned %v events %+v", r.spawned(), evs)
		}
	})
}

// The Rollback's successor Checkpoint is born with the rolled-back Checkpoint's
// context: label; an unlabelled target yields none.
func TestRollbackSuccessorCopiesTheTargetsContext(t *testing.T) {
	for _, tc := range []struct {
		labels []string
		want   string
	}{{[]string{"kind:checkpoint", "context:apps-x", "repo:vendor/x"}, "apps-x"}, {nil, ""}} {
		r := rollbackRec{target: "ws-cp", targetSt: "closed", targetLabels: tc.labels, onMain: true, body: "main broke"}
		stubRollbackSeams(t, &r)
		oLive := liveRepos
		liveRepos = func() map[string]string { return map[string]string{"apps-x": "vendor/x"} } // the stamp matches: no drift
		t.Cleanup(func() { liveRepos = oLive })
		if err := reconcileRollback(r.rollback()); err != nil {
			t.Fatalf("reconcileRollback: %v", err)
		}
		succ := r.successors()
		if len(succ) != 1 || bd.ContextOf(succ[0]) != tc.want || bd.RepoStampOf(succ[0]) != map[bool]string{true: "vendor/x"}[tc.want != ""] {
			t.Errorf("successors %+v, want one with Context %q and its Repo stamp", succ, tc.want)
		}
	}
}

// A Checkpoint Landing passes the at-head Approval's body with its Commit: pin line
// stripped (an empty packet for a pin-only Approval); a Chart Landing passes none.
func TestLandingPassesDecisionPacket(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"pin and packet", git.CommitPin("cafef00d") + "\n\n## Background\n\nwhy\n", "## Background\n\nwhy"},
		{"pin only", git.CommitPin("cafef00d"), ""},
		{"pre-packet spawn text", "Clean pass.\n" + git.CommitPin("cafef00d"), ""},
	} {
		for _, gated := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s gated=%v", tc.name, gated), func(t *testing.T) {
				r := &jinbeSeamRec{head: "cafef00d", gated: gated, approvalBody: tc.body}
				stubJinbeSeams(t, r)
				approvedAtHead = func(string, string) bool { return true }
				t.Cleanup(func() { approvedAtHead = git.ApprovedAtHead })
				if err := reconcileLanding(r.landing("cafef00d")); err != nil {
					t.Fatal(err)
				}
				if gated && (len(r.composePackets) != 1 || r.composePackets[0] != tc.want) {
					t.Errorf("compose packets = %q, want [%q]", r.composePackets, tc.want)
				}
			})
		}
	}
	t.Run("chart", func(t *testing.T) {
		r := &jinbeSeamRec{head: "cafef00d", approvalBody: git.CommitPin("cafef00d") + "\n\n## Background"}
		g := seedJinbe(t, r, openLanding("cafef00d"), bd.Bead{ID: "ws-cp", Kind: contract.KindChart, Status: "open"})
		if err := reconcileLanding(g.Bead("ws-land")); err != nil || r.composes != 0 {
			t.Errorf("err %v composes %d, want a Chart Landing that never composes a packet", err, r.composes)
		}
	})
}

// With no gate key the Landing lands ungated: no build, a gate.skipped event.
func TestNoGateKeySkipsBuild(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", gated: true}
	evs := eventlogtest.Capture(t)
	stubJinbeSeams(t, r)
	gateSpec = func() cfglayer.GateSpec { return cfglayer.GateSpec{} }
	err := reconcileLanding(r.landing("cafef00d"))
	if err != nil || r.gates != 0 || len(r.landed) != 1 {
		t.Errorf("err %v gates %d landed %v", err, r.gates, r.landed)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"gate.skipped", "land.done"}) {
		t.Errorf("events = %v", got)
	}
}

// Under gitlab the fetch runs before the trailer read: a trailer a human landed on
// the Forge closes the Landing landed: <sha>, with no land.
func TestGitlabLandingFetchesThenClosesOnAForgeTrailer(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", fetchLands: true}
	stubJinbeSeams(t, r)
	if err := landingRun(r, "cafef00d"); err != nil {
		t.Fatal(err)
	}
	if r.fetches != 1 || len(r.landed) != 0 || !slices.Equal(r.closed(), []string{"ws-land"}) || r.reasons()[0] != "landed: landsha" {
		t.Errorf("fetches %d landed %v closed %v %v, want one fetch and a landed: close", r.fetches, r.landed, r.closed(), r.reasons())
	}
}

// Under gitlab the Landing's tick closes the MR still open on the branch (even the one its
// own MR: line names) before closing landed, and logs it.
func TestGitlabLandedCloseClosesTheOpenMRFirst(t *testing.T) {
	for _, own := range []bool{false, true} {
		r := &jinbeSeamRec{head: "cafef00d", fetchLands: true, openMR: &forge.MR{IID: 9, State: "opened"}}
		stubJinbeSeams(t, r)
		evs := eventlogtest.Capture(t)
		l := openLanding("cafef00d")
		if own {
			l.Description += "\nMR: !9\n"
		}
		r.rg.Seed(bdtest.Claimed(l))
		if err := reconcileLanding(l); err != nil {
			t.Fatal(err)
		}
		var e eventlogtest.Event
		for _, ev := range *evs {
			if ev.Name == "land.mr_closed" {
				e = ev
			}
		}
		if !slices.Equal(r.mrsClosed, []int{9}) || len(r.closed()) != 1 || e.Attrs["mr"] == nil || e.Attrs["reason"] != "container landed" {
			t.Errorf("own=%v: MRs closed %v, beads %v, event %v; want MR 9, the Landing and an event", own, r.mrsClosed, r.closed(), e)
		}
		r.closedBeforeMR(t)
	}
}

// No open MR: no CloseMR call. A Forge error leaves the Landing open; a later tick closes both.
func TestGitlabLandedCloseNoMRAndErrors(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", fetchLands: true}
	stubJinbeSeams(t, r)
	if err := landingRun(r, "cafef00d"); err != nil || len(r.mrsClosed) != 0 || len(r.closed()) != 1 {
		t.Fatalf("err %v closed MRs %v beads %v, want no MR call and a close", err, r.mrsClosed, r.closed())
	}
	for name, c := range map[string]*jinbeSeamRec{
		"a 429 is held, not returned": {head: "cafef00d", fetchLands: true, findErr: forge.ErrRateLimited},
		"a close error is returned":   {head: "cafef00d", fetchLands: true, openMR: &forge.MR{IID: 9}, closeMRErr: errors.New("boom")},
	} {
		t.Run(name, func(t *testing.T) {
			stubJinbeSeams(t, c)
			err := landingRun(c, "cafef00d")
			if held := errors.Is(c.findErr, forge.ErrRateLimited); held && err != nil || !held && err == nil || len(c.closed()) != 0 {
				t.Fatalf("err %v closed %v, want an open Landing (held 429: no error; else the error)", err, c.closed())
			}
			c.findErr, c.closeMRErr, c.openMR = nil, nil, &forge.MR{IID: 9}
			if err := landingRun(c, "cafef00d"); err != nil || !slices.Equal(c.mrsClosed, []int{9}) || len(c.closed()) != 1 {
				t.Fatalf("retry: err %v MRs %v beads %v", err, c.mrsClosed, c.closed())
			}
		})
	}
}

// A non-gitlab strategy calls no Forge seam.
func TestLocalLandedCloseMakesNoForgeCall(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", trailerLanded: true, gated: true, openMR: &forge.MR{IID: 9}}
	stubJinbeSeams(t, r)
	if err := landingRun(r, "cafef00d"); err != nil || len(r.projects) != 0 || len(r.mrsClosed) != 0 {
		t.Errorf("err %v projects %v MRs %v, want no Forge call", err, r.projects, r.mrsClosed)
	}
}

// A nested Landing looks up and closes on the child's project, with the nested attrs.
func TestGitlabLandedCloseUsesTheLegsProject(t *testing.T) {
	r := &jinbeSeamRec{openMR: &forge.MR{IID: 9}}
	stubJinbeSeams(t, r)
	evs := eventlogtest.Capture(t)
	lg := legs{proj: childProject, attrs: []any{"context", "child"}}
	if err := landedClose(r.landing("x"), openCheckpoint(), "checkpoint/ws-cp", "landsha", "gitlab", lg); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.mrsClosed, []int{9}) || slices.ContainsFunc(r.projects, func(p forge.Project) bool { return p != childProject }) || eventNamed(*evs, "land.mr_closed").Attrs["context"] != "child" {
		t.Errorf("MRs %v projects %v, want 9 on the child's only with nested attrs", r.mrsClosed, r.projects)
	}
}

// A diverged local main leaves the Landing open and is returned.
func TestGitlabLandingDivergedMainStaysOpen(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", fetchErr: &git.MainDiverged{Local: "a", Forge: "b"}}
	stubJinbeSeams(t, r)
	var d *git.MainDiverged
	if err := landingRun(r, "cafef00d"); !errors.As(err, &d) {
		t.Fatalf("err = %v, want *git.MainDiverged", err)
	}
	if len(r.closed())+len(r.landed) != 0 {
		t.Errorf("closed %v landed %v, want nothing", r.closed(), r.landed)
	}
}

// An ahead local main leaves the Landing open like diverge does.
func TestGitlabLandingAheadMainStaysOpen(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", fetchErr: &git.MainAhead{Remote: "origin", Main: "main", Commits: []string{"x"}}}
	stubJinbeSeams(t, r)
	var a *git.MainAhead
	if err := landingRun(r, "cafef00d"); !errors.As(err, &a) {
		t.Fatalf("err = %v, want *git.MainAhead", err)
	}
	if len(r.closed())+len(r.landed) != 0 {
		t.Errorf("closed %v landed %v, want nothing", r.closed(), r.landed)
	}
}

// A local Landing performs no fetch.
func TestLocalLandingDoesNotFetch(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", gated: true}
	stubJinbeSeams(t, r)
	_ = landingRun(r, "cafef00d")
	if r.fetches != 0 {
		t.Errorf("fetches = %d, want 0 under local", r.fetches)
	}
}

// A merged MR is read after the fetch (Spec FR 18–21): a trailer on mainline closes the
// Landing landed; a trailerless merge leaves it open, errors and files one Errand across
// ticks; a stale-pin merge closes landed (the Remnant carries the stranded range),
// winning over "obsolete: branch advanced" for the same tick.
func TestLandingMergedMR(t *testing.T) {
	merged := &forge.MR{IID: 7, State: "merged", MergeCommitSHA: "m3rg3"}
	seed := func(r *jinbeSeamRec, pin string) *bdtest.Fake {
		l := openLanding(pin)
		l.Description += "\nMR: !7\n"
		return seedJinbe(t, r, l, openCheckpoint())
	}
	land := func(g *bdtest.Fake) error { return reconcileLanding(g.Bead("ws-land")) }
	filed := func(g *bdtest.Fake) (holds, signals int) {
		h, _ := bd.OpenBlockers("ws-cp")
		s, _ := g.Edges("ws-land", bd.Up, "discovered-from")
		return len(h), len(s)
	}
	t.Run("merged", func(t *testing.T) {
		r := &jinbeSeamRec{head: "cafef00d", fetchLands: true, landedTip: "cafef00d", mr: merged}
		g := seed(r, "cafef00d")
		holds, sigs := filed(g)
		if err := land(g); err != nil || g.Bead("ws-land").Open() || g.Bead("ws-land").CloseReason != "landed: landsha" {
			t.Errorf("err %v Landing %s %q, want closed landed: landsha", err, g.Bead("ws-land").Status, g.Bead("ws-land").CloseReason)
		}
		if h, s := filed(g); h+s+holds+sigs != 0 {
			t.Errorf("holds %d signals %d, want nothing filed", h, s)
		}
	})
	t.Run("merged-after-race", func(t *testing.T) { // the merge landed between the tick's fetch and the MR read
		r := &jinbeSeamRec{head: "cafef00d", landsOnFetch: 2, landedTip: "cafef00d", mr: merged}
		g := seed(r, "cafef00d")
		if err := land(g); err != nil || r.fetches != 2 || g.Bead("ws-land").CloseReason != "landed: landsha" {
			t.Errorf("err %v fetches %d reason %q, want a second fetch and landed", err, r.fetches, g.Bead("ws-land").CloseReason)
		}
		if h, _ := filed(g); h != 0 {
			t.Errorf("holds %d, want no Errand", h)
		}
	})
	t.Run("merged-trailerless", func(t *testing.T) {
		r := &jinbeSeamRec{head: "cafef00d", mr: merged}
		g := seed(r, "cafef00d")
		for i := range 3 { // errors once naming the sha, then pending under the filed hold (Spec D2)
			if err := land(g); (i == 0) != (err != nil && strings.Contains(err.Error(), "m3rg3")) || (i > 0 && err != nil) {
				t.Fatalf("call %d err = %v, want one naming the merge sha, then nil", i, err)
			}
		}
		holds, _ := bd.OpenBlockers("ws-cp")
		if !g.Bead("ws-land").Open() || len(holds) != 1 || !strings.Contains(holds[0].Description, "!7") || !strings.Contains(holds[0].Description, "m3rg3") {
			t.Fatalf("holds %v, want the Landing open and one Errand naming the MR and sha", holds)
		}
		if !slices.Contains(holds[0].DiscoveredFrom, "ws-land") {
			t.Errorf("Errand %+v, want it raised by the open Landing", holds[0])
		}
	})
	t.Run("merged-landedbase-fails", func(t *testing.T) { // a transient read failure is not a trailerless merge
		boom := errors.New("bd sql down")
		r := &jinbeSeamRec{head: "cafef00d", mr: merged, landedErr: boom}
		g := seed(r, "cafef00d")
		if h, _ := filed(g); !errors.Is(land(g), boom) || !g.Bead("ws-land").Open() || h != 0 {
			t.Errorf("want the read error, the Landing open and no Errand")
		}
	})
	t.Run("merged-stale-pin", func(t *testing.T) { // the Checkpoint's closeLanded files the Remnant, so no Signal here
		r := &jinbeSeamRec{head: "newhead", fetchLands: true, landedTip: "oldtip", mr: merged}
		g := seed(r, "oldtip")
		if err := land(g); err != nil || g.Bead("ws-land").CloseReason != "landed: landsha" {
			t.Fatalf("err %v reason %q, want landed", err, g.Bead("ws-land").CloseReason)
		}
		if _, sigs := filed(g); sigs != 0 {
			t.Errorf("signals %d, want none", sigs)
		}
	})
}

// Each gitlab Forge outcome is a land.* event carrying the MR iid (Spec FR 49).
func TestLandingForgeOutcomesRecordEventsWithMR(t *testing.T) {
	failed := &forge.Pipeline{ID: 42, Status: "failed"}
	real := []forge.Job{{ID: 6, Name: "lint", FailureReason: "script_failure"}}
	for _, c := range []struct {
		name  string
		mr    forge.MR
		body  string
		trial error
		trail bool
		want  string
	}{
		{"retried", forge.MR{IID: 7, State: "opened", HeadPipeline: failed}, "", nil, false, "land.retried"},
		{"pipeline failed", forge.MR{IID: 7, State: "opened", HeadPipeline: failed}, "Retried: pipeline 42\n", nil, false, "land.pipeline_failed"},
		{"conflict", forge.MR{IID: 7, State: "opened", HasConflicts: true}, "", nil, false, "land.conflict"},
		{"closed", forge.MR{IID: 7, State: "closed"}, "", nil, false, "land.closed"},
		{"landed", forge.MR{IID: 7, State: "merged"}, "", nil, true, "land.landed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			evs := eventlogtest.Capture(t)
			r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7}, mr: &c.mr, jobs: real, trailerLanded: c.trail}
			l := openLanding("cafef00d")
			l.Description += "\nMR: !7\n" + c.body
			g := seedLandingRig(t, r, l, openCheckpoint())
			if err := reconcileLanding(g.Bead("ws-land")); err != nil {
				t.Fatalf("err = %v", err)
			}
			for _, e := range *evs {
				if e.Name == c.want {
					if e.Attrs["mr"] != int64(7) && e.Attrs["mr"] != 7 {
						t.Errorf("%s mr = %v, want 7", c.want, e.Attrs["mr"])
					}
					return
				}
			}
			t.Errorf("events %v lack %s", eventlogtest.Names(*evs), c.want)
		})
	}
}

// A first failed pipeline on a moved mainline records Checked: and Retried: in one
// body, not the second over the first's stale copy.
func TestFailedPipelineKeepsCheckedLine(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7},
		mr: &forge.MR{IID: 7, State: "opened", HeadPipeline: &forge.Pipeline{ID: 42, Status: "failed"}}}
	l := openLanding("cafef00d")
	l.Description += "\nMR: !7\n"
	g := seedLandingRig(t, r, l, openCheckpoint())
	if err := reconcileLanding(g.Bead("ws-land")); err != nil {
		t.Fatalf("err %v, want Checked: then Retried: writes", err)
	}
	if body := g.Bead("ws-land").Description; !strings.Contains(body, "\nChecked: forgesha\n") || !strings.Contains(body, "\nRetried: pipeline 42\n") {
		t.Errorf("body %q lacks Checked: or Retried:", body)
	}
}

// Under local the whole Landing never runs glab, even when it is on PATH (Spec FR 2).
func TestLocalLandingNeverInvokesGlab(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "glab"), []byte("#!/bin/sh\ntouch "+dir+"/invoked\nexit 1\n"), 0o755)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	r := &jinbeSeamRec{head: "cafef00d", gated: true}
	stubJinbeSeams(t, r)
	if err := landingRun(r, "cafef00d"); err != nil {
		t.Errorf("landingRun: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "invoked")); err == nil {
		t.Error("glab was invoked by a local Landing")
	}
	if r.fetches+r.mrReads+r.jobReads+len(r.retries)+len(r.descAsserts) != 0 {
		t.Errorf("Forge seams called by a local Landing: fetches %d, mrReads %d, jobReads %d, retries %v, asserts %v",
			r.fetches, r.mrReads, r.jobReads, r.retries, r.descAsserts)
	}
}

// A stale-pin squash merged before the Landing's own tick: the Checkpoint's reconcile
// closes the Landing landed, and files the Remnant, not a stale-pin Signal (Spec FR 13).
func TestReconcileCheckpointStaleMergedPinFilesRemnant(t *testing.T) {
	r := &jinbeSeamRec{head: "newhead", landedTip: "oldtip", trailerLanded: true, landings: []bd.Bead{openLanding("oldtip")}}
	r.claimCheckpoint = true
	stubJinbeSeams(t, r)
	if err := reconcileCheckpoint(openCheckpoint()); err != nil {
		t.Fatalf("reconcileCheckpoint: %v", err)
	}
	if len(r.signals()) != 0 || r.rem.remnant() == nil || !strings.Contains(r.rem.remnant().Description, "Stranded: oldtip..newhead") {
		t.Errorf("signals = %v remnant %v, want a Remnant naming oldtip..newhead and no Signal", r.signals(), r.rem.remnant())
	}
}

// A branch rewritten after the landed pin gets the range-diff body, with no Range: line (Spec FR 39).
func TestFlagStalePinRewrittenPointsAtRangeDiff(t *testing.T) {
	r := &jinbeSeamRec{head: "newhead", landedTip: "oldtip", trailerLanded: true, rewritten: true, landings: []bd.Bead{openLanding("oldtip")}}
	r.claimCheckpoint = true
	stubJinbeSeams(t, r)
	if err := reconcileCheckpoint(openCheckpoint()); err != nil {
		t.Fatalf("reconcileCheckpoint: %v", err)
	}
	if r.rem.remnant() == nil || strings.Contains(r.rem.remnant().Description, "Stranded: oldtip..") || !strings.Contains(r.rem.remnant().Description, "git range-diff oldtip...newhead") {
		t.Errorf("remnant %v, want one with range-diff wording and no range", r.rem.remnant())
	}
}

// A transient head-read failure keeps the Landing open so the Signal is not lost.
func TestFlagStalePinHeadErrorIsReturned(t *testing.T) {
	r := &jinbeSeamRec{landedTip: "oldtip"}
	stubJinbeSeams(t, r)
	lg := legs{head: func(string) (string, error) { return "", errors.New("transient") }}
	if err := flagStalePin(r.landing("oldtip"), openCheckpoint(), "checkpoint/ws-cp", "landsha", lg); err == nil {
		t.Error("a head read failure must be returned")
	}
	lg.head = func(string) (string, error) {
		return "", git.ErrMissingRef
	}
	if err := flagStalePin(r.landing("oldtip"), openCheckpoint(), "checkpoint/ws-cp", "landsha", lg); err != nil || len(r.signals()) != 0 {
		t.Errorf("missing branch: err %v signals %v, want nothing", err, r.signals())
	}
}

// A second pipeline on the same Landing (a human re-ran it) is not retried again once
// its own "Retried:" line is recorded, even though an earlier pipeline's line comes first.
func TestLandingDoesNotRetryASecondPipelineTwice(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7},
		jobs: []forge.Job{{ID: 6, Name: "lint", WebURL: "https://gl/j/6", FailureReason: "script_failure"}}, targetSHA: "base9",
		mr: &forge.MR{IID: 7, State: "opened", HeadPipeline: &forge.Pipeline{ID: 43, Status: "failed", WebURL: "https://gl/p/43"}}}
	l := openLanding("cafef00d")
	l.Description += "\nMR: !7\nRetried: pipeline 42\nRetried: pipeline 43\n"
	g := seedLandingRig(t, r, l, openCheckpoint())
	if err := reconcileLanding(g.Bead("ws-land")); err != nil {
		t.Fatalf("err = %v", err)
	}
	if len(r.retries) != 0 {
		t.Errorf("retries %v, want none: pipeline 43 was already retried", r.retries)
	}
}

// The only Landing closed obsolete and its MR was merged afterwards: the container still
// closes landed and the Remnant hangs off the closed Landing.
func TestReconcileCheckpointStaleMergedPinFilesRemnantOffClosedLanding(t *testing.T) {
	l := openLanding("oldtip")
	l.Status, l.CloseReason = "closed", "obsolete: branch advanced without landing"
	r := &jinbeSeamRec{head: "newhead", landedTip: "oldtip", trailerLanded: true, landings: []bd.Bead{l}}
	r.claimCheckpoint = true
	stubJinbeSeams(t, r)
	if err := reconcileCheckpoint(openCheckpoint()); err != nil {
		t.Fatalf("reconcileCheckpoint: %v", err)
	}
	if len(r.signals()) != 0 || r.rem.remnant() == nil || r.rem.landing() != "ws-land" {
		t.Errorf("signals = %v remnant %v landing %q, want a Remnant discovered-from the closed Landing", r.signals(), r.rem.remnant(), r.rem.landing())
	}
}

// Under local, a full Landing never invokes glab (Spec FR 2), even with a failing one on PATH.
func TestLandingLocalNeverInvokesGlab(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "glab"), []byte("#!/bin/sh\ntouch "+dir+"/invoked\nexit 1\n"), 0o755)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	r := &jinbeSeamRec{head: "cafef00d"}
	stubJinbeSeams(t, r)
	if err := landingRun(r, "cafef00d"); err != nil || !slices.Equal(r.closed(), []string{"ws-land"}) {
		t.Fatalf("err %v closed %v, want the Landing closed", err, r.closed())
	}
	if _, err := os.Stat(filepath.Join(dir, "invoked")); err == nil {
		t.Error("glab was invoked under local")
	}
}

// reconcileCheckpoint on a foreign land files the hold Errand once even with no Landing
// (FR 41), and keeps returning the refusal.
func TestReconcileCheckpointForeignLandFilesHoldOnce(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", foreign: &git.ForeignLanding{Trailer: "Checkpoint: ws-cp", Ours: "ourgraph", Theirs: "theirgraph", Sha: "f00dbeef"}}
	g := seedJinbe(t, r, openCheckpoint())
	for i := range 3 {
		var fe *git.ForeignLanding
		if err := reconcileCheckpoint(openCheckpoint()); (i == 0) != errors.As(err, &fe) || (i > 0 && err != nil) { // refuses once, then pending (Spec D2)
			t.Fatalf("call %d err = %v, want the refusal once, then nil", i, err)
		}
	}
	holds, err := g.Edges("ws-cp", bd.Down, "blocks")
	if err != nil || len(holds) != 1 || holds[0].Kind != contract.KindErrand || !holds[0].Open() {
		t.Errorf("blockers %v err %v, want one open hold Errand", holds, err)
	}
	if kids, _ := bd.ChildrenOfKind("ws-cp", contract.KindLanding); len(kids) != 0 {
		t.Errorf("Landings %v, want none", kids)
	}
}

// checkpointApproval returns only an Approval closed exactly "approved" at the tip
// (ADR 0203 §5).
func TestCheckpointApprovalCountsOnlyApprovedClose(t *testing.T) {
	oa := approvedAtHead
	t.Cleanup(func() { approvedAtHead = oa })
	approvedAtHead = func(string, string) bool { return true }
	for _, tc := range []struct {
		reason string
		want   bool
	}{
		{"approved", true},
		{"rework: mc-1", false},
		{bd.ApprovalObsoletedReason, false},
		{"obsolete: x", false},
		{"", false},
	} {
		bdtest.New(t, bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint}, bd.Bead{ID: "ws-ap", Parent: "ws-cp", Kind: contract.KindApproval, Status: "closed", CloseReason: tc.reason, Description: "Commit: tip"})
		got, err := checkpointApproval(bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint})
		if err != nil || (got != nil) != tc.want {
			t.Errorf("close reason %q: approval = %v, %v; want found=%v", tc.reason, got, err, tc.want)
		}
	}
}

// A Rollback's revert MR records MR link: beside MR:, and no MR link: line when the land
// reported no URL.
func TestGitlabRollbackRecordsTheMRLink(t *testing.T) {
	for _, tc := range []struct{ url, want string }{
		{"https://gl.example.com/ns/p/-/merge_requests/9", "MR link: https://gl.example.com/ns/p/-/merge_requests/9"},
		{"", ""},
	} {
		r := gitlabRollback()
		r.mrURL = tc.url
		stubRollbackSeams(t, r)
		if err := reconcileRollback(r.rollback()); err != nil {
			t.Fatal(err)
		}
		body := r.rbBody()
		if !strings.Contains(body, "MR: !9") || git.RecordedMRLink(body) != strings.TrimPrefix(tc.want, "MR link: ") || (tc.url == "" && strings.Contains(body, "MR link:")) {
			t.Errorf("url %q: body = %q, want MR: !9 and %q", tc.url, body, tc.want)
		}
	}
}

// gitlabRollback is a landed target's Rollback under gitlab, as the graph holds it.
func gitlabRollback() *rollbackRec {
	return &rollbackRec{gitlab: true, target: "ws-cp", targetSt: "closed", onMain: true, body: "main broke because …"}
}

// First tick: the revert is built on the fetched main, pinned, pushed and opened as an
// MR recorded on the body; later ticks reuse the pin and push nothing (ADR 0213 §2).
func TestGitlabRollbackPinsPushesThenReusesThePin(t *testing.T) {
	r := gitlabRollback()
	stubRollbackSeams(t, r)
	evs := eventlogtest.Capture(t)
	for range 3 {
		if err := reconcileRollback(r.rollback()); err != nil {
			t.Fatal(err)
		}
	}
	if r.built != 1 || r.reverted[0] != [2]string{"forgesha squashsha", "Reverts-Checkpoint: ws-cp"} {
		t.Errorf("built %d %v, want one revert on the fetched main", r.built, r.reverted)
	}
	if want := []string{"ws-rb Reverts-Checkpoint: ws-cp pinsha"}; !slices.Equal(r.pushes, want) {
		t.Errorf("pushes = %q, want one: %q", r.pushes, want)
	}
	if body := r.rbBody(); !strings.Contains(body, "Commit: pinsha") || !strings.Contains(body, "MR: !9") || !strings.HasPrefix(body, "main broke") {
		t.Errorf("body = %q, want the evidence kept and Commit:/MR: pinned", body)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"revert.pending", "revert.pending", "revert.pending"}) {
		t.Errorf("events = %v", got)
	}
	if closed, _ := r.rbClosed(); closed || len(r.successors()) != 0 || r.fetches != 3 {
		t.Errorf("closed %v successors %v fetches %d, want an open Rollback with no successor", closed, r.successors(), r.fetches)
	}
	if n := len(r.descAsserts); n != 2 || r.descAsserts[0] != "" {
		t.Errorf("descAsserts = %q, want the tip-less block asserted on the two pending ticks", r.descAsserts)
	}
}

// Once the trailer is on the fetched main the successor is cut at the normalised merge,
// revert.done (sha=M) precedes handoff.done, and the MR closes after the successor exists.
func TestGitlabRollbackHandsOffOnTheMerge(t *testing.T) {
	r := gitlabRollback()
	r.trailerLanded, r.mergedAt = true, "msha"
	r.body += "\nCommit: pinsha\nMR: !9\n"
	r.mr = &forge.MR{IID: 9, State: forge.StateOpened, MergeCommitSHA: "mergesha"}
	stubRollbackSeams(t, r)
	evs := eventlogtest.Capture(t)
	if err := reconcileRollback(r.rollback()); err != nil {
		t.Fatal(err)
	}
	if got := r.branches["checkpoint/"+r.succ()]; got != "seedsha" || r.seeds != 1 {
		t.Errorf("successor tip %q seeds %d, want cut at the merge and seeded once", got, r.seeds)
	}
	if r.built != 0 || len(r.pushes) != 0 {
		t.Errorf("built %d pushes %v, want no revert work after the merge", r.built, r.pushes)
	}
	if !slices.Equal(r.mrClosed, []int{9}) || !slices.Equal(r.closedAtSet, []string{"1"}) {
		t.Errorf("MR closes %v with %v successors, want !9 closed after the successor", r.mrClosed, r.closedAtSet)
	}
	if closed, _ := r.rbClosed(); !closed {
		t.Error("want the Rollback closed")
	}
	var names []string
	for _, e := range *evs {
		names = append(names, e.Name)
		if e.Name == "revert.done" && (e.Attrs["sha"] != "msha" || e.Attrs["mr"] != 9) {
			t.Errorf("revert.done attrs = %v, want sha=msha mr=9", e.Attrs)
		}
	}
	if want := []string{"revert.done", "handoff.done", "revert.mr_closed"}; !slices.Equal(names, want) {
		t.Errorf("events = %v, want %v", names, want)
	}
	_, reason := r.rbClosed()
	if e := eventNamed(*evs, "revert.mr_closed"); e.Attrs["reason"] != bd.HandedOffReason(r.succ()) || reason != bd.HandedOffReason(r.succ()) {
		t.Errorf("revert.mr_closed reason = %v, bead reason %q, want both %s", e.Attrs["reason"], reason, bd.HandedOffReason(r.succ()))
	}

}

// An invalid Rollback closes its still-open MR; a closed MR is left alone.
func TestGitlabRollbackInvalidClosesItsOpenMR(t *testing.T) {
	r := gitlabRollback()
	r.targetSt, r.body = "open", "x\nMR: !9\n"
	stubRollbackSeams(t, r)
	if err := reconcileRollback(r.rollback()); err != nil {
		t.Fatal(err)
	}
	if _, reason := r.rbClosed(); !slices.Equal(r.mrClosed, []int{9}) || reason != "invalid: ws-cp not landed" {
		t.Errorf("MR closes %v reason %q, want !9 closed and the Rollback invalid", r.mrClosed, reason)
	}
}

// A 429 holds the Rollback: no error, no close, one rate_limited event across ticks.
func TestGitlabRollbackRateLimitedHolds(t *testing.T) {
	r := gitlabRollback()
	r.mrErr = fmt.Errorf("read: %w", forge.ErrRateLimited)
	r.body += "\nMR: !9\n"
	stubRollbackSeams(t, r)
	evs := eventlogtest.Capture(t)
	for range 2 {
		if err := reconcileRollback(r.rollback()); err != nil {
			t.Fatalf("err = %v, want the 429 held", err)
		}
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"revert.rate_limited"}) || rbDone(r) {
		t.Errorf("events %v, want one rate_limited and an open Rollback", got)
	}
	if body := r.rbBody(); strings.Count(body, "Rate limited: logged") != 1 {
		t.Errorf("body = %q, want one Rate limited: line", body)
	}
}

// The two projects the seam recorders tell apart: the Workspace's, and a nested child's.
var (
	workspaceProject = forge.Project{Host: "gitlab.test", ID: "ns%2Fp"}
	childProject     = forge.Project{Host: "gitlab.test", ID: "ns%2Fchild"}
)

// A nested Landing reads the landed Tip: through the child repo, where the sha lives.
func TestFlagStalePinReadsTheTipInTheChild(t *testing.T) {
	r := &jinbeSeamRec{}
	stubJinbeSeams(t, r)
	var readIn git.Repo
	landedTip = func(rp git.Repo, _ string) (string, bool) { readIn = rp; return "oldtip", true }
	lg := legs{repo: "/ws/kid", head: func(string) (string, error) { return "newhead", nil }}
	if err := flagStalePin(r.landing("oldtip"), openCheckpoint(), "checkpoint/ws-cp", "landsha", lg); err != nil {
		t.Fatal(err)
	}
	if readIn != "/ws/kid" || len(r.signals()) != 1 {
		t.Errorf("tip read in %q, signals %v; want the child and one Signal", readIn, r.signals())
	}
}

// A 429 on a no-context Workspace Landing or Rollback logs with no bead read past the
// attempt's own (Spec FR 33): holdRateLimited reads only the limited bead.
func TestRateLimitedHoldReadsNoBeadsOnWorkspace(t *testing.T) {
	// otherReads counts the graph reads past the limited bead's own Show: the marker write
	// re-reads that bead itself; any other read is the defect.
	otherReads := func(g *bdtest.Fake, from int, id string) int {
		n := 0
		for _, c := range g.Calls()[from:] {
			read := strings.HasPrefix(c, "Show ") || strings.HasPrefix(c, "List") || strings.HasPrefix(c, "Edges ")
			if read && c != "Show "+id {
				n++
			}
		}
		return n
	}
	t.Run("landing", func(t *testing.T) {
		r := &jinbeSeamRec{head: "cafef00d", landErr: &git.LandPending{MR: 7}, mrErr: forge.ErrRateLimited}
		l := openLanding("cafef00d")
		l.Description += "\nMR: !7\n"
		g := seedLandingRig(t, r, l, openCheckpoint())
		nested, err := reconcileLandingOnce(l)
		from := len(g.Calls())
		if herr := holdRateLimited(l, bd.UnderClaim(l.ID), "land.rate_limited", err, nested); herr != nil || otherReads(g, from, l.ID) != 0 {
			t.Errorf("err %v, %d bead reads after the attempt, want nil and 0", herr, otherReads(g, from, l.ID))
		}
	})
	t.Run("rollback", func(t *testing.T) {
		r := gitlabRollback()
		r.mrErr = fmt.Errorf("read: %w", forge.ErrRateLimited)
		r.body += "\nMR: !9\n"
		stubRollbackSeams(t, r)
		rb := r.rollback()
		nested, err := reconcileRollbackOnce(rb)
		from := len(r.g.Calls())
		if herr := holdRateLimited(rb, bd.UnderClaim(rb.ID), "revert.rate_limited", err, nested); herr != nil || otherReads(r.g, from, rb.ID) != 0 {
			t.Errorf("err %v, %d bead reads after the attempt, want nil and 0", herr, otherReads(r.g, from, rb.ID))
		}
	})
}

// A gitlab Landing's write leg presents the MR with the container's title and body: a
// Checkpoint's Decision Packet ("" for a pin-only Approval), a Chart's summary.
func TestGitlabLandingPresentsTheMR(t *testing.T) {
	chart := "## Destination\n\nGo here.\n\n## Decisions-so-far\n\n## Notes\nn\n"
	for _, tc := range []struct {
		name, kind, approval, want, jira string
	}{
		{"checkpoint packet", "checkpoint", git.CommitPin("cafef00d") + "\n\n## Background\n\nwhy\n", "## Background\n\nwhy", ""},
		{"packet-less approval", "checkpoint", git.CommitPin("cafef00d"), "", ""},
		{"chart summary", "chart", "", "Go here.", ""},
		{"chart packet", "chart", git.CommitPin("cafef00d") + "\nPatch-id: abc\n\n## Background\n\nwhy\n", "## Background\n\nwhy", ""},
		{"jira key", "chart", "", "Go here.", "ABC-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &jinbeSeamRec{head: "cafef00d", approvalBody: tc.approval, landErr: &git.LandPending{MR: 5}, rewritten: true}
			cp := bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "open", Title: "Ship it"}
			if tc.kind == "chart" {
				cp.Kind, cp.Description = contract.KindChart, chart
			}
			if tc.jira != "" {
				cp.ExternalRef = bd.JiraRefPrefix + tc.jira
			}
			g := seedLandingRig(t, r, openLanding("cafef00d"), cp)
			approvedAtHead = func(string, string) bool { return true }
			t.Cleanup(func() { approvedAtHead = git.ApprovedAtHead })
			var got git.MRPresentation
			o := pinnedGitlab
			t.Cleanup(func() { pinnedGitlab = o })
			pinnedGitlab = func(_ git.Repo, _ string, p git.MRPresentation) git.LandStrategy {
				got = p
				return func(string, string) (string, error) { return "", r.landErr }
			}
			if err := reconcileLanding(g.Bead("ws-land")); err != nil {
				t.Fatal(err)
			}
			typ := "feat"
			if tc.kind == "chart" {
				typ = "docs"
			}
			wantTitle := typ + ": Ship it"
			if tc.jira != "" {
				wantTitle += " (" + tc.jira + ")"
			}
			if want := (git.MRPresentation{Title: wantTitle, Body: tc.want}); got != want {
				t.Errorf("presentation = %+v, want %+v", got, want)
			}
		})
	}
}

// A local Chart land commit's body is the approved Approval's Chart Packet; a pre-change
// Chart Landing (no approved Approval at its pin) carries none; both are gated (ADR 0443).
func TestLocalChartLandBodyIsTheChartPacket(t *testing.T) {
	for _, tc := range []struct{ name, approval, want string }{
		{"packet", git.CommitPin("cafef00d") + "\nPatch-id: abc\n\n## Background\n\nwhy\n", "## Background\n\nwhy"},
		{"pre-change", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &jinbeSeamRec{head: "cafef00d", approvalBody: tc.approval, gated: true, rewritten: true}
			stubJinbeSeams(t, r)
			if err := chartLandingRun(r, "cafef00d"); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(r.composePackets, []string{tc.want}) || !slices.Equal(r.composeSubjects, []string{"docs: a chart"}) || r.gates != 1 || len(r.landed) != 1 {
				t.Errorf("packets %q subjects %q gates %d landed %v, want packet %q under subject %q", r.composePackets, r.composeSubjects, r.gates, r.landed, tc.want, "docs: a chart")
			}
		})
	}
}

// A merged trailer that beats the Landing's tick: the roll-forward closes the MR still open
// on the branch and logs it, only then the Landing and the container.
func TestGitlabRollForwardClosesTheOpenMRFirst(t *testing.T) {
	r := &jinbeSeamRec{trailerLanded: true, openMR: &forge.MR{IID: 9}, landings: []bd.Bead{openLanding("cafef00d")}}
	stubJinbeSeams(t, r)
	evs := eventlogtest.Capture(t)
	if err := reconcileCheckpoint(openCheckpoint()); err != nil {
		t.Fatal(err)
	}
	if e := eventNamed(*evs, "land.mr_closed"); !slices.Equal(r.mrsClosed, []int{9}) || len(r.closed()) != 2 || e.Attrs["reason"] != "container landed" {
		t.Errorf("MRs %v beads %v event %v, want MR 9, the Landing and the container, and an event", r.mrsClosed, r.closed(), e)
	}
	r.closedBeforeMR(t)
}

// No open MR: no close call. A Forge error leaves everything open; the next roll-forward retries.
func TestGitlabRollForwardNoMRAndErrors(t *testing.T) {
	r := &jinbeSeamRec{trailerLanded: true, landings: []bd.Bead{openLanding("cafef00d")}}
	stubJinbeSeams(t, r)
	if err := reconcileCheckpoint(openCheckpoint()); err != nil || len(r.mrsClosed) != 0 || len(r.closed()) != 2 {
		t.Fatalf("err %v MRs %v beads %v, want no MR call and both closed", err, r.mrsClosed, r.closed())
	}
	c := &jinbeSeamRec{trailerLanded: true, openMR: &forge.MR{IID: 9}, closeMRErr: errors.New("boom"), landings: []bd.Bead{openLanding("cafef00d")}}
	stubJinbeSeams(t, c)
	if err := reconcileCheckpoint(openCheckpoint()); err == nil || len(c.closed()) != 0 {
		t.Fatalf("err %v closed %v, want the error and everything open", err, c.closed())
	}
	c.closeMRErr = nil
	if err := reconcileCheckpoint(openCheckpoint()); err != nil || !slices.Equal(c.mrsClosed, []int{9}) || len(c.closed()) != 2 {
		t.Fatalf("retry: err %v MRs %v beads %v", err, c.mrsClosed, c.closed())
	}
}

// A Forge 429 on a landed container's roll-forward is held once, not returned each tick (ADR 0185
// §8), by a Rate limited: line written to the Landing's body under the land lock; the next tick
// retries and closes the Landing, then the container.
func TestGitlabRollForwardRateLimitIsHeldOnceThenRetried(t *testing.T) {
	rl := &jinbeSeamRec{trailerLanded: true, findErr: forge.ErrRateLimited}
	g := seedJinbe(t, rl, openCheckpoint(), openLanding("cafef00d"))
	evs := eventlogtest.Capture(t)
	for range 2 {
		if err := reconcileCheckpoint(g.Bead("ws-cp")); err != nil {
			t.Fatalf("err %v, want the 429 held", err)
		}
		if l, cp := g.Bead("ws-land"), g.Bead("ws-cp"); !l.Open() || !cp.Open() {
			t.Fatalf("Landing %s container %s, want everything open", l.Status, cp.Status)
		}
	}
	n := 0
	for _, name := range eventlogtest.Names(*evs) {
		if name == "land.rate_limited" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d land.rate_limited events over two ticks, want 1", n)
	}
	if l := g.Bead("ws-land"); !bd.HasBodyLine(l.Description, rateLimitedLine) {
		t.Errorf("Landing body %q, want the %q line", l.Description, rateLimitedLine)
	}
	rl.findErr, rl.openMR = nil, &forge.MR{IID: 9}
	if err := reconcileCheckpoint(g.Bead("ws-cp")); err != nil || !slices.Equal(rl.mrsClosed, []int{9}) {
		t.Fatalf("retry: err %v MRs %v", err, rl.mrsClosed)
	}
	if l, cp := g.Bead("ws-land"), g.Bead("ws-cp"); l.Open() || cp.Open() || l.CloseReason != "landed: landsha" {
		t.Errorf("Landing %s %q container %s, want both closed landed", l.Status, l.CloseReason, cp.Status)
	}
	if l := g.Bead("ws-land"); bd.HasBodyLine(l.Description, rateLimitedLine) {
		t.Errorf("Landing body %q, want the held line gone once the retry went through", l.Description)
	}
}

// A 429 on the roll-forward leaves an already-closed newest Landing's body as its own pass closed it
// (ADR 0430 §2): the marker is written to no closed bead.
func TestGitlabRollForwardRateLimitSkipsAClosedLanding(t *testing.T) {
	closedLanding := openLanding("cafef00d")
	closedLanding.Status, closedLanding.CloseReason = "closed", "landed: landsha"
	rl := &jinbeSeamRec{trailerLanded: true, findErr: forge.ErrRateLimited}
	g := seedJinbe(t, rl, openCheckpoint(), closedLanding)
	before := g.Bead("ws-land").Description
	if err := reconcileCheckpoint(g.Bead("ws-cp")); err != nil {
		t.Fatalf("err %v, want the 429 held", err)
	}
	if after := g.Bead("ws-land").Description; after != before {
		t.Errorf("closed Landing body %q, want it unchanged from %q", after, before)
	}
}

// A Checkpoint that lands by trailer while its Approval waits for the un-draft leaves no open Approval.
func TestGitlabRollForwardClosesAWaitingApproval(t *testing.T) {
	ap := bd.Bead{ID: "ws-ap", Kind: contract.KindApproval, Status: "open", Parent: "ws-cp", Description: "Commit: abc\nMR: !9\n\n### Approval History\n\nfirst.\n"}
	r := &jinbeSeamRec{trailerLanded: true, openMR: &forge.MR{IID: 9}, threadKids: []bd.Bead{ap}, landings: []bd.Bead{openLanding("cafef00d")}}
	g := bdtest.New(t, bdtest.Claimed(openCheckpoint()), ap)
	stubJinbeSeamsOver(t, r, g)
	if err := reconcileCheckpoint(g.Bead("ws-cp")); err != nil {
		t.Fatal(err)
	}
	body := g.Bead("ws-ap").Description
	i := slices.Index(r.closed(), "ws-ap")
	if i < 0 || i > slices.Index(r.closed(), "ws-cp") || r.reasons()[i] != "approved" || !strings.Contains(body, landedPastLine) {
		t.Errorf("closed %v %v body %q, want the Approval closed approved before the container", r.closed(), r.reasons(), body)
	}
}

// A nested container's roll-forward closes on the child's project.
func TestGitlabRollForwardUsesTheChildsProject(t *testing.T) {
	r := &jinbeSeamRec{trailerLanded: true, openMR: &forge.MR{IID: 9}}
	stubJinbeSeams(t, r)
	t.Chdir(t.TempDir()) // legsFor reads git.TopLevelOf("."): root it in a scratch repo, not the checkout
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	oRepo := repoDirOf
	t.Cleanup(func() { repoDirOf = oRepo })
	repoDirOf = func(bd.Bead) (git.Repo, string) { return "/child", "child" }
	r.landings = []bd.Bead{openLanding("cafef00d")}
	if err := closeLanded(openCheckpoint(), "checkpoint/ws-cp", "landsha"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.mrsClosed, []int{9}) || slices.ContainsFunc(r.projects, func(p forge.Project) bool { return p != childProject }) {
		t.Errorf("MRs %v projects %v, want 9 on the child's only", r.mrsClosed, r.projects)
	}
	if i := slices.Index(r.closed(), "ws-cp"); i < 0 || r.reasons()[i] != "landed: landsha" {
		t.Errorf("closed %v %v, want the Checkpoint closed landed: landsha on the gitlab path", r.closed(), r.reasons())
	}
}

// A nested Checkpoint first seen landed by closeLanded keeps the stale-pin Signal for its
// stranded range, and files no Remnant (Spec Out of Scope; FR 15).
func TestNestedCloseLandedFilesStalePinSignalNotRemnant(t *testing.T) {
	r := &jinbeSeamRec{head: "newhead", landedTip: "oldtip", trailerLanded: true}
	g := seedJinbe(t, r, openCheckpoint(), openLanding("oldtip"))
	root := t.TempDir()
	t.Chdir(root)
	child := filepath.Join(root, "child") // a real repo, so the legs' Head reads the checkpoint branch
	for _, args := range [][]string{{"init", "-q", root}, {"init", "-q", child},
		{"-C", child, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "x"},
		{"-C", child, "branch", "checkpoint/ws-cp"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	oRepo := repoDirOf
	t.Cleanup(func() { repoDirOf = oRepo })
	repoDirOf = func(bd.Bead) (git.Repo, string) { return git.Repo(child), "child" }
	if err := closeLanded(openCheckpoint(), "checkpoint/ws-cp", "landsha"); err != nil {
		t.Fatal(err)
	}
	sigs, err := g.Edges("ws-land", bd.Up, "discovered-from")
	if err != nil || len(sigs) != 1 || sigs[0].Kind != contract.KindSignal || sigs[0].Title != nami.StalePinTitle(openCheckpoint()) {
		t.Errorf("Signals %v err %v, want one stale-pin Signal", sigs, err)
	}
	if rem, have, _ := bd.RemnantOf("ws-cp"); have {
		t.Errorf("Remnant %v, want none", rem.ID)
	}
}

// Under a non-gitlab strategy the roll-forward makes no Forge call.
func TestLocalRollForwardMakesNoForgeCall(t *testing.T) {
	r := &jinbeSeamRec{trailerLanded: true, gated: true, openMR: &forge.MR{IID: 9}, landings: []bd.Bead{openLanding("cafef00d")}}
	stubJinbeSeams(t, r)
	if err := reconcileCheckpoint(openCheckpoint()); err != nil || len(r.projects) != 0 || len(r.mrsClosed) != 0 {
		t.Errorf("err %v projects %v MRs %v, want no Forge call", err, r.projects, r.mrsClosed)
	}
}

// An open Forge Review is a member: an Approval at head spawns no Landing past it, and
// once it closes the same Approval does.
func TestOpenForgeReviewHoldsAFreshLandingOverAnApprovalAtHead(t *testing.T) {
	r := &jinbeSeamRec{approvalBody: "Clean pass.\nCommit: cafef00d", head: "cafef00d",
		kids: []bd.Bead{{ID: "ws-fr", Kind: contract.KindForgeReview, Status: "open"}}}
	r.claimCheckpoint = true
	stubJinbeSeams(t, r)
	if err := reconcileCheckpoint(openCheckpoint()); err != nil {
		t.Fatalf("reconcileCheckpoint: %v", err)
	}
	if len(r.spawned()) != 0 {
		t.Fatalf("an open Forge Review must hold the Landing, spawned %v", r.spawned())
	}
	r.rg.Mutate("ws-fr", func(b *bd.Bead) { b.Status = "closed" })
	if err := reconcileCheckpoint(openCheckpoint()); err != nil {
		t.Fatalf("reconcileCheckpoint: %v", err)
	}
	landingsSpawned(t, r, "cafef00d", "ws-appr0")
}

// A local Checkpoint Landing composes its squash with the conventional land subject,
// the Jira key at the end.
func TestLocalLandingComposesWithTheConventionalSubject(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d", gated: true}
	stubJinbeSeams(t, r)
	r.rg.Mutate("ws-cp", func(b *bd.Bead) { b.ExternalRef = bd.JiraRefPrefix + "MC-9" })
	approvedAtHead = func(string, string) bool { return true }
	t.Cleanup(func() { approvedAtHead = git.ApprovedAtHead })
	if err := reconcileLanding(r.landing("cafef00d")); err != nil {
		t.Fatal(err)
	}
	if want := []string{"feat: Ship the thing (MC-9)"}; !slices.Equal(r.composeSubjects, want) {
		t.Errorf("compose subjects = %q, want %q", r.composeSubjects, want)
	}
}

func trailerlessBody(t *testing.T, r *jinbeSeamRec, trailer, kind string) string {
	t.Helper()
	seedJinbe(t, r, openCheckpoint())
	_ = holdTrailerless(bd.Bead{ID: "ws-cp", Title: "C"}, bd.UnderClaim("ws-cp"), "", "", mrNaming{webURL: "https://gl/grp/proj/-/merge_requests/7", noun: "merge request", label: "MR"}, trailer, 7, "m3rg3")
	return holdsOn(t, "ws-cp")[0].Description
}

// The land trailerless Errand body (Spec D6): lead, the key line whole before ## Steps with
// the MR link after it, one irreversible stamp step checked by mugicrew probe, no Fix:.
func TestTrailerlessLandBodyCarriesStampStepAndClash(t *testing.T) {
	clean := trailerlessBody(t, &jinbeSeamRec{}, "Checkpoint: ws-cp", "land")
	lines := strings.Split(clean, "\n")
	key, sha, link, clashAt, steps := slices.Index(lines, "Merged MR: !7"), slices.Index(lines, "Merge sha: m3rg3"),
		slices.Index(lines, "MR link: https://gl/grp/proj/-/merge_requests/7"), slices.Index(lines, "Sequence clash: none"), slices.Index(lines, "## Steps")
	if !(key > 0 && sha == key+1 && link == key+2 && clashAt == key+3 && steps > clashAt) {
		t.Fatalf("fact order wrong (key %d sha %d link %d clash %d steps %d) in %q", key, sha, link, clashAt, steps, clean)
	}
	for _, want := range []string{"[irreversible]", "Checkpoint: ws-cp\\nGraph: g00d", "`origin main`", "Maintainer on grp/proj",
		"Check: `mugicrew probe landed ws-cp` prints `landed`."} {
		if !strings.Contains(clean, want) {
			t.Errorf("body %q lacks %q", clean, want)
		}
	}
	for _, bad := range []string{"Fix:", "File a renumber", "2. "} {
		if strings.Contains(clean, bad) {
			t.Errorf("clean merge body carries %q: %q", bad, clean)
		}
	}
	clashed := trailerlessBody(t, &jinbeSeamRec{clashes: []git.PostLandClash{{Added: "docs/adr/0009-b.md"}}}, "Checkpoint: ws-cp", "land")
	if !strings.Contains(clashed, "Sequence clash: docs/adr/0009-b.md\n") {
		t.Errorf("clashing body %q lacks its clash line", clashed)
	}
	for _, bad := range []string{"File a renumber", "2. ", "Ask:"} {
		if strings.Contains(clashed, bad) {
			t.Errorf("clashing body carries %q: %q", bad, clashed)
		}
	}
}

func TestTrailerlessRevertBodyHasNoClashLine(t *testing.T) {
	r := &jinbeSeamRec{clashes: []git.PostLandClash{{Added: "docs/adr/0009-b.md"}}}
	body := trailerlessBody(t, r, "Reverts-Checkpoint: ws-cp", "revert")
	for _, want := range []string{"Reverts-Checkpoint: ws-cp\\nGraph: g00d", "Push before anything else lands on main", "[irreversible]",
		"Check: `mugicrew probe landed ws-cp` prints `landed`, or `bd show ws-cp` shows it closed."} {
		if !strings.Contains(body, want) {
			t.Errorf("body %q lacks %q", body, want)
		}
	}
	if strings.Contains(body, "Sequence clash") || strings.Contains(body, "Fix:") || r.clashRead != 0 {
		t.Errorf("revert body %q carries a clash line or Fix:, clash reads %d", body, r.clashRead)
	}
}

// OpenApprovalMR pushes the Approval's pin with the Packet as body, records MR:/MR link:
// once however often it runs, and spawns the MR Watch (the Landing's later spawn is a no-op).
func TestOpenApprovalMRRecordsTheMRAndSpawnsTheWatchOnce(t *testing.T) {
	r := &jinbeSeamRec{landErr: &git.LandPending{MR: 5, WebURL: "https://gl/ns/p/-/merge_requests/5", Opened: true}}
	approval := bd.Bead{ID: "ws-appr", Kind: contract.KindApproval, Status: "open", Parent: "ws-cp",
		Description: git.CommitPin("cafef00d") + "\n\n### Decision Packet\nWhy it ships.\n"}
	g := seedJinbe(t, r, approval, openCheckpoint())
	var got []git.MRPresentation
	o := pinnedGitlab
	t.Cleanup(func() { pinnedGitlab = o })
	pinnedGitlab = func(_ git.Repo, pin string, p git.MRPresentation) git.LandStrategy {
		got = append(got, p)
		if pin != "cafef00d" {
			t.Errorf("pin = %q, want the Approval's", pin)
		}
		return func(string, string) (string, error) { return "", r.landErr }
	}
	for i := 0; i < 2; i++ {
		if err := OpenApprovalMR(openCheckpoint(), g.Bead("ws-appr"), false); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range got {
		if p.Draft || !p.Undraft || !strings.Contains(p.Body, "Why it ships.") || !strings.HasSuffix(p.Title, "Ship the thing") {
			t.Errorf("presentation = %+v, want ready, un-drafting, Packet body, the Landing's subject", p)
		}
	}
	if ws := childrenOf(t, contract.KindMRWatch); len(ws) != 1 || strings.TrimSpace(ws[0].Description) != "MR: !5\nMR link: https://gl/ns/p/-/merge_requests/5" {
		t.Errorf("Watches %+v, want one MR Watch copying the MR lines", ws)
	}
	if body := g.Bead("ws-appr").Description; strings.Count(body, "MR: !5") != 1 || !strings.Contains(body, "MR link:") {
		t.Errorf("Approval body %q, want one MR: !5 and an MR link:", body)
	}
	if err := OpenApprovalMR(openCheckpoint(), g.Bead("ws-appr"), true); err != nil || !got[len(got)-1].Draft || got[len(got)-1].Undraft {
		t.Errorf("draft open: err %v presentation %+v, want Draft", err, got[len(got)-1])
	}
}

// The MR Watch is spawned before the MR: line is written: a failed spawn leaves the Approval
// without the line, so it stays re-dispatchable, and a failed line write leaves the Watch.
// A Chart's MR body is its Approval's Chart Packet too (pin lines dropped), never the
// mechanical ChartSummary of its body.
func TestOpenApprovalMRChartBodyIsTheChartPacket(t *testing.T) {
	r := &jinbeSeamRec{landErr: &git.LandPending{MR: 5, WebURL: "https://gl/ns/p/-/merge_requests/5", Opened: true}}
	chart := bd.Bead{ID: "ws-ch", Kind: contract.KindChart, Status: "open", Title: "Chart it",
		Description: "## Destination\nSummary-only text.\n"}
	approval := bd.Bead{ID: "ws-appr", Kind: contract.KindApproval, Status: "open", Parent: "ws-ch",
		Description: git.CommitPin("cafef00d") + "\n" + git.PatchIDPin("abc123") + "\n\n## Background\nThe Chart Packet.\n"}
	seedJinbe(t, r, approval, chart)
	var got []git.MRPresentation
	o := pinnedGitlab
	t.Cleanup(func() { pinnedGitlab = o })
	pinnedGitlab = func(_ git.Repo, _ string, p git.MRPresentation) git.LandStrategy {
		got = append(got, p)
		return func(string, string) (string, error) { return "", r.landErr }
	}
	if err := OpenApprovalMR(chart, approval, true); err != nil {
		t.Fatal(err)
	}
	b := got[0].Body
	if !strings.Contains(b, "The Chart Packet.") || strings.Contains(b, "Summary-only") || strings.Contains(b, "Commit:") || strings.Contains(b, "Patch-id:") {
		t.Errorf("body = %q, want the Chart Packet without pin lines", b)
	}
}

func TestOpenApprovalMRSpawnsTheWatchBeforeRecordingTheMRLine(t *testing.T) {
	approval := bd.Bead{ID: "ws-appr", Kind: contract.KindApproval, Status: "open", Parent: "ws-cp",
		Description: git.CommitPin("cafef00d") + "\n\n### Decision Packet\nWhy it ships.\n"}
	pending := &git.LandPending{MR: 5, WebURL: "https://gl/ns/p/-/merge_requests/5", Opened: true}
	t.Run("spawn fails", func(t *testing.T) {
		g := seedJinbe(t, &jinbeSeamRec{landErr: pending}, approval, openCheckpoint())
		g.FailOn("Create", "*", errors.New("1213 lock retry exhausted"))
		if err := OpenApprovalMR(openCheckpoint(), g.Bead("ws-appr"), true); err == nil {
			t.Fatal("a failed Watch spawn must fail OpenApprovalMR")
		}
		if body := g.Bead("ws-appr").Description; body != approval.Description {
			t.Errorf("Approval body %q, want no MR: line", body)
		}
	})
	t.Run("line write fails", func(t *testing.T) {
		g := seedJinbe(t, &jinbeSeamRec{landErr: pending}, approval, openCheckpoint())
		g.FailOn("SetField", "ws-appr", errors.New("write failed"))
		if err := OpenApprovalMR(openCheckpoint(), g.Bead("ws-appr"), true); err == nil {
			t.Fatal("a failed MR: write must fail OpenApprovalMR")
		}
		if ws := childrenOf(t, contract.KindMRWatch); len(ws) != 1 {
			t.Errorf("Watches %+v, want the MR Watch to exist", ws)
		}
	})
	t.Run("the land lock is named, not the Approval's claim", func(t *testing.T) {
		// The Approval's body has a second writer (the MR Watch's undraft close), so the MR:
		// lines take the land lock: an unclaimed Approval takes them, and the lines land.
		rec := &refusals{TB: t}
		g := bdtest.New(rec, approval, openCheckpoint()) // the Approval is not Claimed
		stubJinbeGitSeams(t, &jinbeSeamRec{landErr: pending})
		if err := OpenApprovalMR(openCheckpoint(), g.Bead("ws-appr"), true); err != nil {
			t.Fatal(err)
		}
		if body := g.Bead("ws-appr").Description; !strings.Contains(body, "MR: !5") || !strings.Contains(body, "MR link:") {
			t.Errorf("Approval body %q, want the MR: and MR link: lines", body)
		}
	})
}

// A Landing's pending land and OpenApprovalMR both reach cp's MR Watch guard, one under the
// Landing's claim and one under the Approval's: the land lock makes them spawn one Watch.
func TestLandingAndOpenApprovalMRSpawnOneMRWatchBetweenThem(t *testing.T) {
	pending := &git.LandPending{MR: 5, WebURL: "https://gl/ns/p/-/merge_requests/5", Opened: true}
	r := &jinbeSeamRec{head: "cafef00d", landErr: pending}
	approval := bdtest.Claimed(bd.Bead{ID: "ws-appr", Kind: contract.KindApproval, Status: "open", Parent: "ws-cp",
		Description: git.CommitPin("cafef00d") + "\n\n### Decision Packet\nWhy it ships.\n"})
	g := seedLandingRig(t, r, openLanding("cafef00d"), openCheckpoint(), approval)
	pinnedGitlab = func(git.Repo, string, git.MRPresentation) git.LandStrategy {
		return func(string, string) (string, error) { return "", pending }
	}
	t.Cleanup(func() { pinnedGitlab = git.Repo.PinnedGitlab })
	if err := OpenApprovalMR(openCheckpoint(), g.Bead("ws-appr"), true); err != nil {
		t.Fatal(err)
	}
	if err := reconcileLanding(g.Bead("ws-land")); err != nil {
		t.Fatal(err)
	}
	if ws := childrenOf(t, contract.KindMRWatch); len(ws) != 1 {
		t.Errorf("Watches %+v, want exactly one", ws)
	}
}

// Spec D2: the call that files a trailerless hold errors once; every later call, under
// the already-filed hold, returns nil so the held bead stays pending.
func TestTrailerlessHoldReturnsNilOnceAlreadyFiled(t *testing.T) {
	seedJinbe(t, &jinbeSeamRec{}, openCheckpoint())
	hold := func() error {
		return holdTrailerless(bd.Bead{ID: "ws-cp", Title: "C"}, bd.UnderClaim("ws-cp"), "", "", mrNaming{webURL: "https://gl/grp/proj/-/merge_requests/7", noun: "merge request", label: "MR"}, "Checkpoint: ws-cp", 7, "m3rg3")
	}
	if err := hold(); err == nil {
		t.Fatal("the call that files the hold returned nil")
	}
	for i := range 3 {
		if err := hold(); err != nil {
			t.Fatalf("call %d under the filed hold = %v, want nil", i+2, err)
		}
	}
}

// Spec D8, the Rollback site: the successor Checkpoint is stamped before its cut.
func TestRollbackCutStampsBeforeItCuts(t *testing.T) {
	cutsitetest.Run(t, func(t *testing.T, pin func(), cut func(string, string) (bool, error)) error {
		r := rollbackRec{target: "ws-cp", targetSt: "closed", onMain: true, body: "main broke because …"}
		stubRollbackSeams(t, &r)
		pin()
		cutBranch = cut
		return reconcileRollback(r.rollback())
	})
}
