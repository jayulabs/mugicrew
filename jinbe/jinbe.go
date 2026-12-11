// Package jinbe holds Jinbe, the pure-Go Checkpoint land. He is the Checkpoint
// handler (the container kind:checkpoint): his Run spawns the bare Review once the
// Checkpoint drains with no Approval at head (Spec D8), and spawns the Landing
// of an approved one; the Landing (his kind:landing leaf, ADR 0145/0147) lands it by
// rebase+squash onto mainline through the land_strategy seam — no agent session runs
// to land — the reconcileChart twin, but AFK-Franky-flavored for the Checkpoint tail.
// He lands ONLY behind the approvedAtHead gate (a closed Approval whose
// Commit: pin still equals checkpoint/<id>'s tip, FR40) so a stuck or unreviewed
// Checkpoint fails safe — visible, never landed. A clean land closes the Landing, then the Checkpoint
// (the merged state, FR41); a rebase conflict becomes a Franky-owned kind:conflict
// member carrying the Base: pin (FR42). Idempotency keys on the land trailer: a
// post-land crash rolls forward and never strands. Land is AFK, so Launch errors
// loudly, mirroring Franky/Usopp.
//
// He also owns his first leaf kind, the human-filed kind:rollback (ADR 0047): a
// pure-Go forward revert of a landed Checkpoint's squash on main, then the handoff
// of the reverted work to a successor Checkpoint he seeds and stewards (ADR 0048).
package jinbe

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/cfglayer"
	"jayulabs.org/mugicrew/contexts"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/forge"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/loop"
	"jayulabs.org/mugicrew/looplock"
	"jayulabs.org/mugicrew/nami"
)

// Jinbe is the concrete Checkpoint-land crewmate. It carries no state; bd access
// and the harness arrive on the ctx (spec §4), mirroring Nami/Zoro/Franky/Usopp.
type Jinbe struct{}

// Jinbe satisfies the crewmate contract.
var _ contract.Crewmate = Jinbe{}

// Run is the AFK path the loop dispatches. It re-reads the bead's current graph
// neighborhood (the loop hands only ID+Kind) and lands the Checkpoint or reverts
// the Rollback's target — no harness call, both are pure Go. An unowned kind is a
// loud error, mirroring Franky.Run.
//
// It runs under the dispatched bead's claim, which serializes the spawns and writes it names
// (bd.UnderClaim). A hand-run mugicrew reconcile from a human shell holds no claim and is
// outside that contract: it neither refuses nor claims, so an operator repair is never
// blocked. The dispatch child of a Checkpoint or Landing runs the same verb under its
// parent's claim and stays inside it (ADR 0423, mugicrew-hand-run-verbs-and-the-initiative-
// ref-race…, §1).
func (Jinbe) Run(_ contract.Ctx, bead contract.Bead) error {
	b, err := bd.Show(bead.ID)
	if err != nil {
		return err
	}
	switch b.Kind {
	case contract.KindCheckpoint:
		return reconcileCheckpoint(b)
	case contract.KindRollback:
		return reconcileRollback(b)
	case contract.KindLanding:
		return reconcileLanding(b)
	case contract.KindMRWatch:
		return reconcileMRWatch(b)
	}
	return fmt.Errorf("jinbe.Run: kind %q has no handler", b.Kind)
}

// Launch composes the HITL command a human opens — but the Checkpoint land and the
// Rollback are AFK (loop-only), so this must never be reached: it errors loudly rather than compose
// a bad command, mirroring Franky's/Usopp's Launch guard.
func (Jinbe) Launch(_ contract.Ctx, bead contract.Bead) (contract.LaunchCommand, error) {
	return nil, fmt.Errorf("jinbe.Launch: kind %q is AFK (checkpoint land / rollback), not launchable — dispatched via Run", bead.Kind)
}

// Seams over the git legs reconcileCheckpoint and reconcileRollback drive, so the approvedAtHead gate,
// the land-trailer idempotency roll-forward, and the conflict-raise path are testable
// with no live bd/git (mirrors franky/usopp's var seam). These alias the real package
// funcs; the jinbe test swaps them.
var (
	landBranch     = git.Land
	landStrategy   = resolveLandStrategy
	composeLanding = git.Compose
	gateSpec       = func() cfglayer.GateSpec {
		root, err := git.RepoRoot()
		if err != nil {
			return cfglayer.GateSpec{}
		}
		return cfglayer.ResolveGate(root)
	}
	gateCommand   = func(dir, cmd string) error { return looplock.RunGateCommand(context.Background(), dir, cmd) }
	resetLandTree = func(dir string) error { return git.Repo(dir).ResetTree() }
	gateBuild     = func(landingID, rev, attr string) (string, error) {
		common, err := git.CommonDir()
		if err != nil {
			return "", &looplock.InfraError{Err: err}
		}
		return looplock.GateBuild(context.Background(), common, landingID, rev, attr)
	}
	gateBuildAt     = looplock.GateBuild
	contextGateSpec = cfglayer.ResolveContextGate
	repoDirOf       = contexts.RepoDirOf
	liveRepos       = contexts.Repos
	pinnedGitlab    = git.Repo.PinnedGitlab
	sameBaseLand    = git.LandSameBase
	pushLand        = git.LandPush
	landedBase      = git.LandedBase
	landedTip       = git.Repo.LandedTip
	projectOf       = git.Repo.ForgeProject
	forgeMR         = forge.GetMR
	forgeAssertDesc = func(r git.Repo, mr *forge.MR, pin, trailer string) error {
		return r.AssertMRDescription(mr, pin, trailer)
	}
	forgeRetry     = forge.RetryPipeline
	forgeJobs      = forge.FailedJobs
	forgeTrace     = func(p forge.Project, job int) (string, error) { return forge.TraceTail(p, job, traceLines) }
	forgeTarget    = forge.TargetOf
	forgeSource    = forge.SourceOf
	fetchForge     = git.Repo.FetchMainline
	fetchPush      = func(r git.Repo) (string, error) { return r.FetchMainlineFor(git.LandStrategyPush) }
	approvedAtHead = git.ApprovedAtHead
	branchHead     = git.Head
	isAncestor     = git.IsAncestor
	revertCommit   = git.Revert
	revertPushLeg  = git.RevertPush // the push strategy's revert (ADR 0456 §1.2)
	revertOnto     = git.RevertOnto
	pushRevertMR   = func(r git.Repo, id, trailer, pin string) (*git.LandPending, error) {
		return r.PushRevertMR(id, trailer, pin)
	}
	firstParent     = git.FirstParentOnMain
	forgeCloseMR    = forge.CloseMR
	forgeFindOpenMR = forge.FindOpenMR
	cutBranch       = git.CutBranch
	reapply         = git.Reapply
	probeBase       = git.Repo.ResolveProbeBase
	probeConflict   = git.Repo.ProbeConflict
	verifyRenumber  = git.Repo.VerifyRenumber
	sequenceRules   = git.SequenceRules
	repoHead        = func(r git.Repo) func(string) (string, error) { return r.Head }
	effortRefs      = git.EffortRefs // the git read of effort refs the drain and review gates take, so they never read the worktree's refs under a test
	postLandClashes = git.PostLandClashesAt
	commitEmpty     = git.IsEmptyCommit
)

// Seams of the Forge Review arm (forgereview.go) and the close leg (threads.go).
var (
	forgeDiscussions = forge.Discussions
	forgeReply       = forge.Reply
	forgeNote        = forge.CommentMR
	forgeResolve     = forge.Resolve
	forgeAward       = forge.AwardEmoji
	forgeUser        = func() (string, error) {
		p, err := git.ForgeProject() // the reply-marker account is the Workspace's
		if err != nil {
			return "", err
		}
		return forge.CurrentUser(p)
	}
	newestByTrailer = git.Repo.NewestByTrailer
	hasBranch       = git.Repo.HasBranch
	clock           = time.Now
)

// reviewDue is bd.ReviewDue over the effort refs effortRefs reads.
func reviewDue(id string, atHead func(string, string) bool) (bool, error) {
	efforts, err := effortRefs()
	if err != nil {
		return false, err
	}
	return bd.ReviewDue(id, efforts, atHead)
}

// membersDrained is bd.MembersDrained over the effort refs effortRefs reads.
func membersDrained(id string) (bool, error) {
	efforts, err := effortRefs()
	if err != nil {
		return false, err
	}
	return bd.MembersDrained(id, efforts)
}

// checkpointBranch is the branch a Checkpoint lands from (ADR 0010 §3: checkpoint/<id>)
// and checkpointTrailer the land trailer its squash commit carries (ADR 0010 §2:
// "Checkpoint: <id>"), both via git/'s naming rules so the same kind const names both
// and LandedBase greps back the exact string Land stamped. Pure, checkable without git.
func checkpointBranch(id string) string  { return git.BranchName(string(contract.KindCheckpoint), id) }
func checkpointTrailer(id string) string { return git.TrailerFor(string(contract.KindCheckpoint), id) }

// reconcileCheckpoint is the Checkpoint's container step, the reconcileChart twin,
// with two outcomes: spawn the Landing that lands an approved Checkpoint
// (FR40–FR42, ADR 0145), otherwise spawn the bare Review once drained (Spec D8,
// FR 29). It never lands itself. In fixed order, each leg idempotent so a re-run
// (or a crash mid-way) converges:
//
//  1. Roll-forward idempotency (FR42): if the land trailer is already on mainline the
//     Checkpoint has landed — close any Landing still open (landed: <sha>, a crash
//     between its land and close), then the Checkpoint if still open, and return.
//     The trailer is the durable landed fact, so a crash never strands.
//  2. The approvedAtHead gate (FR40): spawn the Landing ONLY when a closed Approval's
//     Commit: pin equals the live tip of checkpoint/<id> — NOT "0 open children". No
//     approval at head ⇒ never land unreviewed: spawn the Review if one is due
//     (spawnReviewIfDue), else leave the Checkpoint open and visible. Approved but
//     members not drained (one still open or holding effort/<id>, e.g. a Conflict
//     whose integrate didn't publish) ⇒ wait silently (Spec FR 28, FR 47). So does an
//     open incoming blocker, e.g. a before-land Errand (the land hold, Spec FR 15).
//  3. Spawn the Landing (SpawnChildIfAbsent: one open at a time), in succession to
//     the at-head Approval and carrying its pin, and leave the Checkpoint open. The
//     Landing lands it (reconcileLanding) and the next pass closes it (step 1).
//
// It runs under the Checkpoint's claim: every spawn it makes (the Landing, the Review,
// the Conflict, the carried Approval, the Remnant) names bd.UnderClaim(<the Checkpoint>)
// as container, predecessor or creator. The foreign-land hold Errand is filed through
// bd.HoldForeign under the land lock instead (ADR 0450, mugicrew-the-foreign-land-hold-
// errand-guard…). A hand-run mugicrew
// reconcile holds no claim and is outside that contract (see Jinbe.Run).
func reconcileCheckpoint(cp bd.Bead) error {
	if sha, landed, err := contexts.Landed(cp, checkpointTrailer(cp.ID), landedBase); err != nil {
		if foreign := (*git.ForeignLanding)(nil); errors.As(err, &foreign) {
			return bd.HoldForeign(cp, foreign) // the hold exists even with no Landing (ADR 0187 §3)
		}
		return holdGraphUnread(writeUnclosedSharedMarker, cp, "checkpoint.graph_unread", err, nil)
	} else if landed {
		return closeLanded(cp, checkpointBranch(cp.ID), sha)
	} else {
		_ = holdGraphUnread(writeUnclosedSharedMarker, cp, "checkpoint.graph_unread", nil, nil) // the read succeeded: drop the line
	}
	approval, err := checkpointApproval(cp)
	if err != nil {
		return err
	}
	if approval == nil {
		return spawnReviewIfDue(cp)
	}
	if drained, err := membersDrained(cp.ID); err != nil || !drained {
		return err
	}
	if held, err := bd.OpenBlockers(cp.ID); err != nil || len(held) > 0 {
		return err
	}
	pin, _ := git.ParseCommit(approval.Description)
	_, _, err = bd.SpawnChildIfAbsent(cp.ID, bd.Successor{
		Kind:        contract.KindLanding,
		Title:       cp.Title,
		Description: git.CommitPin(pin),
		CausedBy:    approval.ID,
		Serializer:  bd.UnderClaim(cp.ID),
	})
	return err
}

// closeLanded rolls a landed container forward: under gitlab it first runs the final
// close-out and closes any MR still open on the branch, then mints the renumber and
// files the Remnant of any work the early merge stranded (force-closing the container
// over its running children and pivot when it has one); its open Landings close
// landed: <sha> through the Open() guard, its MR Watches close, then the container
// itself, force-closed over any open blocker — always the Landing first (ADR 0145 §3),
// so a container never closes over an open Landing.
func closeLanded(container bd.Bead, branch, sha string) error {
	landings, err := bd.LandingsOf(container.ID)
	if err != nil {
		return err
	}
	if name, _, err := landStrategy(); err != nil {
		return err
	} else if name == git.LandStrategyGitlab { // a merged trailer can beat the Landing's own tick (FR 20)
		lg, ok, err := legsFor(container, true)
		if err != nil || !ok { // drift: the tick scan holds it (as in reconcileLanding), so the Landing stays unclosed
			return err
		}
		l, hasLanding := bd.NewestLanding(landings)
		evBead := container
		if hasLanding {
			evBead = l
			if lg.repo != "" { // a nested container has no Remnant, so its stranded range keeps the stale-pin Signal
				if err := flagStalePin(l, container, branch, sha, lg); err != nil {
					return err
				}
			}
			if err := finalCloseOut(l, container, branch, sha, lg); err != nil {
				return holdRateLimitedWith(writeUnclosedSharedMarker, evBead, "land.rate_limited", err, lg.attrs)
			}
		}
		err = closeLandedMR(evBead, branch, lg) // before any bead closes, so a failure retries
		if herr := holdRateLimitedWith(writeUnclosedSharedMarker, evBead, "land.rate_limited", err, lg.attrs); err != nil {
			// a held 429 returns nil before anything closes; the next tick retries (ADR 0185 §8)
			return herr
		}
		if hasLanding && l.Open() { // CloseLandings below closes it
			landOutcome(lg, l, eventlog.LandLanded, git.RecordedMR(l.Description), "sha", sha)
		}
		if lg.repo == "" { // a nested container skips the post-land renumber (out of scope: it has no child-scoped clash read)
			if err := mintRenumber(container, sha); err != nil {
				return err
			}
		}
		if err = fileRemnant(container, branch, sha, l, hasLanding, container.ID, lg); err != nil {
			return err
		}
	}
	if err := bd.CloseLandings(landings, sha, bd.Close); err != nil {
		return err
	}
	if err := closeWaitingApprovals(container.ID); err != nil {
		return err
	}
	if err := closeMRWatches(container.ID, reasonContainerClosed); err != nil {
		return err
	}
	if !container.Open() {
		return nil
	}
	// a landed container closes over any open blocker: a Remnant's running children
	// and pivot, or a Hold Errand whose guide session is live
	return bd.ForceClose(container.ID, bd.LandedReason+" "+sha)
}

// mintRenumber files the renumber Checkpoint when container, landed at sha on the
// fetched Forge mainline, is the later side of an ADR-number clash (ADR 0225); the
// earlier side files nothing. Run before the container closes, so a closed landed
// container implies its check ran.
func mintRenumber(container bd.Bead, sha string) error {
	return mintRenumberUnder(container, sha, container.ID)
}

// mintRenumberUnder is mintRenumber with its spawns serialized by the claim on claimID: the
// dispatched bead's, which is the Landing's when its leg mints for a landed Chart.
func mintRenumberUnder(container bd.Bead, sha, claimID string) error {
	merge, err := mergeBehindEmptyLand(container, sha)
	if err != nil {
		return err
	}
	clashes, err := postLandClashes(sha, merge)
	if err != nil {
		return err
	}
	claim := bd.UnderClaim(claimID)
	_, err = nami.MintRenumber(container, sha, clashes, nami.RenumberSeams{
		SpawnSuccessor: nami.UnderClaim(claim, bd.SpawnSuccessorIfAbsent),
		CutBranch:      cutBranch, BuildChildren: bd.BuildChildren,
		SpawnBuild: nami.UnderClaim(claim, bd.SpawnChildIfAbsent), InitiativeOf: bd.InitiativeOf, SubtreeIDs: bd.SubtreeIDs, CausedBy: bd.CausedBy,
	})
	return err
}

// mergeBehindEmptyLand is the MR merge sha post-land clash detection diffs when sha, the
// landed commit, is an empty trailer commit (a human stamped the trailer the merge
// dropped), else "". When the empty land has no recorded merge sha it logs one warning
// and returns "": detection runs as for any land and never holds the container open.
func mergeBehindEmptyLand(container bd.Bead, sha string) (string, error) {
	empty, err := commitEmpty(sha)
	if err != nil || !empty {
		return "", err
	}
	merge, why, err := bd.MergeShaOf(container.ID)
	if err != nil {
		return "", err
	}
	if merge == "" {
		slog.Warn("land.merge_sha_missing", append(eventlog.BeadAttrs(container), "sha", sha, "why", why)...)
	}
	return merge, nil
}

// reconcileLanding is a Landing's one land attempt at one pinned commit (ADR 0145),
// for its Checkpoint or Chart parent. Idempotent: every leg re-derives from git, so a re-run
// converges. In fixed order:
//
//  0. Under gitlab, fetch the Forge's main and fast-forward local main to it first
//     (a nested repo fetches its own Forge remote; a diverged main is *git.MainDiverged,
//     the Landing left open), so a trailer a human landed on the Forge is seen below.
//  1. Trailer already on mainline ⇒ close landed: <sha>, no land.
//  2. Branch head ≠ the Commit: pin ⇒ close obsolete: branch advanced without
//     landing; the Checkpoint falls back to its Approval gate (a new Review).
//  3. Land through the configured land_strategy (a Checkpoint under local is first
//     built and landed by gatedLand, ADR 0150). A rebase conflict or ADR clash files
//     the parent's conflict member (a Checkpoint's, or a Chart's chart-conflict) and closes the Landing obsolete: conflict;
//     ErrLandPending leaves it open, nil; *MainDirty or any other error files nothing,
//     leaves it open and is returned for the next tick.
//  4. Landed ⇒ close landed: <sha>. The Checkpoint closes on its own next pass.
//
// A Forge 429 anywhere in the attempt (the MR read, the write leg, the pipeline retry,
// jobs or trace reads) leaves the Landing open and is logged once per Landing, not
// returned each tick (Spec FR 35).
//
// Claim contract: the dispatched Landing's claim serializes the spawns only it makes (the
// trailerless hold Errand, the Conflicts and the gate Critiques), as creator
// (bd.UnderClaim(<the Landing>)). The foreign-land hold Errand is filed through
// bd.HoldForeign under the land lock instead (ADR 0450, mugicrew-the-foreign-land-hold-
// errand-guard…). The bodies a landed container and its open
// Landing both write (the container's Anchor: pin, the stale-pin offshoot Signal's guard)
// run under the land lock instead, through editShared and bd.SpawnOffshootSignalLocked, taken only after
// lg.land and the other git operations have returned. The Landing's own body (its MR: and
// MR link: lines, MR status:, Checked:, Retried:, Held: and Rate limited:) and an MR Watch's
// body the Landing writes (MR link:, the MR facts) take the same route, and cp's MR Watch is
// spawned inside the land lock under its token. A hand-run mugicrew reconcile on a
// Landing holds no claim and is outside the contract (ADR 0423, mugicrew-hand-run-verbs-
// and-the-initiative-ref-race…, §1).
func reconcileLanding(l bd.Bead) error {
	nested, err := reconcileLandingOnce(l)
	if err, handled := holdNoAnswer(l, err, nested); handled {
		return err
	}
	if herr := holdGraphUnread(writeUnclosedSharedMarker, l, "land.graph_unread", err, nested); herr == nil && errors.Is(err, git.ErrGraphRootUnread) {
		return nil
	}
	return holdRateLimitedWith(writeUnclosedSharedMarker, l, "land.rate_limited", err, nested)
}

// landsThroughGate is whether a land strategy lands through the gated sequence: local and push.
// gitlab lands through its MR, so a new strategy falls out of both until it is placed here.
func landsThroughGate(name string) bool {
	return name == git.LandStrategyLocal || name == git.LandStrategyPush
}

// holdNoAnswer is the push strategy's wait (ADR 0456 §2): a remote that gives no answer at the
// tick's fetch or at the push, or a push killed at its deadline (unknown), leaves the Landing
// open and returns nil, so it retries every tick and never feeds the failing pause. It logs one
// land.no_answer per wait, deduped by the Landing's No answer: line, which the first tick that
// gets any answer drops. handled is false when err is not a push no-answer (err is then the
// caller's to return, the line already dropped); git's stderr is never parsed.
func holdNoAnswer(l bd.Bead, err error, nested []any) (_ error, handled bool) {
	return holdNoAnswerWith(writeUnclosedSharedMarker, l, err, nested)
}

// isPushNoAnswer reports whether err is a push's no-answer or killed-unknown outcome.
func isPushNoAnswer(err error) bool {
	var na *git.RemoteNoAnswer
	var unk *git.PushUnknown
	return errors.As(err, &na) || errors.As(err, &unk)
}

// holdNoAnswerWith is holdNoAnswer writing its marker through write: a Landing's multi-writer
// body takes writeUnclosedSharedMarker, a Rollback's own body its claim's writeMarker.
func holdNoAnswerWith(write func(bd.Bead, func(string) string), l bd.Bead, err error, nested []any) (_ error, handled bool) {
	logged := bd.HasBodyLine(l.Description, noAnswerLine)
	var attrs []any
	var na *git.RemoteNoAnswer
	var unk *git.PushUnknown
	switch {
	case errors.As(err, &na):
		attrs = []any{"remote", na.Remote, "stage", na.Stage, "stderr", na.Stderr, "killed", false}
	case errors.As(err, &unk):
		attrs = []any{"remote", unk.Remote, "stage", git.StagePush, "stderr", unk.Stderr, "killed", true}
	}
	if attrs != nil {
		if name, _, serr := landStrategy(); serr != nil || name != git.LandStrategyPush {
			attrs = nil // gitlab's fetch keeps its ordinary land.failed
		}
	}
	if attrs == nil {
		if logged {
			write(l, func(body string) string { return bd.RemoveBodyLine(body, noAnswerPrefix) })
		}
		return err, false
	}
	if !logged {
		slog.Warn("land.no_answer", append(append(eventlog.BeadAttrs(l), attrs...), nested...)...)
		write(l, func(body string) string { return setBodyLine(body, noAnswerPrefix, noAnswerLine) })
	}
	return nil, true
}

// holdRateLimited returns err unless it is a Forge 429, which it logs once per bead
// under event and swallows, so the bead stays open and the next tick retries (ADR 0185 §8).
// "Once" is the bead's Rate limited: line, set on the first 429 and dropped by the first
// outcome that isn't one, so it holds across ticks' processes. nested is the
// context/repo/into attrs the attempt resolved (Spec FR 30), nil for a Workspace one (FR 33).
func holdRateLimited(b bd.Bead, ser bd.Serializer, event string, err error, nested []any) error {
	return holdRateLimitedWith(func(b bd.Bead, edit func(string) string) { writeMarker(b, ser, edit) }, b, event, err, nested)
}

// holdRateLimitedWith is holdRateLimited writing its marker through write: writeMarker for a
// bead one handler writes, writeSharedMarker for a multi-writer body.
func holdRateLimitedWith(write func(bd.Bead, func(string) string), b bd.Bead, event string, err error, nested []any) error {
	logged := bd.HasBodyLine(b.Description, rateLimitedLine)
	if !errors.Is(err, forge.ErrRateLimited) {
		if logged {
			write(b, func(body string) string { return bd.RemoveBodyLine(body, rateLimitedPrefix) })
		}
		return err
	}
	if logged {
		return nil
	}
	attrs := append(eventlog.BeadAttrs(b), "mr", git.RecordedMR(b.Description))
	slog.Warn(event, append(attrs, nested...)...)
	write(b, func(body string) string { return setBodyLine(body, rateLimitedPrefix, rateLimitedLine) })
	return nil
}

// holdGraphUnread is bd.HoldGraphUnread on b's event attrs and the nested ones.
func holdGraphUnread(write func(bd.Bead, func(string) string), b bd.Bead, event string, err error, nested []any) error {
	return bd.HoldGraphUnread(write, b, event, err, append(eventlog.BeadAttrs(b), nested...))
}

// The dedup markers: body lines of the bead an event names, so "logged once" holds across
// the fresh process of each tick (graph state, ADR 0033).
const (
	rateLimitedPrefix = "Rate limited: "
	rateLimitedLine   = "Rate limited: logged"
	noAnswerPrefix    = bd.NoAnswerPrefix
	noAnswerLine      = bd.NoAnswerLine
	strandedPrefix    = "Stranded: "
	strandedLine      = "Stranded: logged"
)

// writeMarker applies edit to b's current body, not the tick-start copy earlier arms may
// have made stale. A failed read or write only warns: the next tick logs again and retries.
//
// A Rollback passes UnderClaim(<itself>), its body's one writer: the re-read
// writes nothing once the Rollback is closed, so a cleanup after its close leaves the body
// as the pass closed it (ADR 0430, mugicrew-jinbe-s-multi-writer-bodies-take-the-land-lock…, §2).
func writeMarker(b bd.Bead, ser bd.Serializer, edit func(body string) string) {
	if err := editMarker(b.ID, ser, edit); err != nil {
		slog.Warn("land.dedup_write_failed", append(eventlog.BeadAttrs(b), "err", err)...)
	}
}

// editMarker is writeMarker's read-then-write: a Show and a SetDescription under ser that
// skips a closed bead and an edit that changes nothing.
func editMarker(id string, ser bd.Serializer, edit func(body string) string) error {
	cur, err := bd.Show(id)
	if err != nil || !cur.Unclosed() {
		return err
	}
	next := edit(cur.Description)
	if next == cur.Description {
		return nil
	}
	return bd.SetDescription(id, next, ser)
}

// writeSharedMarker is writeMarker for a multi-writer body (the container's): the edit runs
// through editShared, under the land lock. The Landing's and an MR Watch's bodies go through
// writeUnclosedSharedMarker instead. A failed lock, read
// or write only warns, as writeMarker's does.
func writeSharedMarker(b bd.Bead, edit func(body string) string) {
	if _, err := editShared(b.ID, changed(edit)); err != nil {
		slog.Warn("land.dedup_write_failed", append(eventlog.BeadAttrs(b), "err", err)...)
	}
}

// reconcileLandingOnce returns the legs' nested attrs once resolved (nil for a Workspace land).
func reconcileLandingOnce(l bd.Bead) (nested []any, _ error) {
	if !l.Open() {
		return nil, nil
	}
	cp, err := bd.Show(l.Parent)
	if err != nil {
		return nested, err
	}
	if cp.Kind != contract.KindCheckpoint && cp.Kind != contract.KindChart {
		return nested, fmt.Errorf("jinbe.reconcileLanding: parent %s is a %s; only a Checkpoint's or Chart's Landing is handled", cp.ID, cp.Kind)
	}
	branch, trailer := git.BranchName(string(cp.Kind), cp.ID), git.TrailerFor(string(cp.Kind), cp.ID)
	name, strategy, err := landStrategy()
	if err != nil {
		return nested, err
	}
	lg, ok, err := legsFor(cp, name == git.LandStrategyGitlab)
	if err != nil || !ok { // drift: the tick scan holds it, and a land is the one irreversible step
		return nested, err
	}
	nested = lg.attrs
	var base string // the fetched mainline, gitlab and push (local fetches nothing)
	switch name {
	case git.LandStrategyGitlab:
		if base, err = fetchForge(lg.repo); err != nil {
			return nested, err
		}
	case git.LandStrategyPush: // helper-free: the user's own git config is the credential
		if base, err = fetchPush(lg.repo); err != nil {
			return nested, err
		}
	}
	if sha, ok := git.ParseAnchor(cp.Description); ok && cp.Kind == contract.KindChart { // landed as a pin (ADR 0358)
		return nested, pinLandedClose(l, branch, sha, name, lg)
	}
	if sha, err := lg.landedBase(trailer); err == nil {
		return nested, landedClose(l, cp, branch, sha, name, lg) // before step 2: a stale pin merged is landed, not obsolete
	} else if foreign := (*git.ForeignLanding)(nil); errors.As(err, &foreign) {
		return nested, bd.HoldForeign(cp, foreign) // the Landing stays open (ADR 0187 §3)
	}
	pin, _ := git.ParseCommit(l.Description)
	head, err := lg.head("refs/heads/" + branch)
	if err != nil {
		return nested, err
	}
	if pin != head {
		return nested, closeIfOpen(l, "obsolete: branch advanced without landing")
	}
	if cp.Kind == contract.KindChart {
		// A Chart with nothing ahead lands as an Anchor: pin on its bead, never an empty
		// squash or a Land MR GitLab cannot merge (ADR 0358); one with any commit ahead
		// lands through the trailer squash / its MR below. The pin is written first, then
		// the stale MR closes, then the Landing, so a partial failure retries cleanly.
		tip := base // the fetched mainline under gitlab and push
		if name == git.LandStrategyLocal {
			if tip, err = probeBase(lg.repo); err != nil {
				return nested, err
			}
		}
		if contexts.AncestorIn(lg.repo, isAncestor)(pin, tip) {
			if err := setLineShared(&cp, "Anchor:", git.AnchorPin(tip)); err != nil {
				return nested, err
			}
			if landsThroughGate(name) { // local and push record the pin land; push pushes nothing
				eventlog.RecordLand(l, branch, tip, nil, lg.attrs...)
			}
			return nested, pinLandedClose(l, branch, tip, name, lg)
		}
	}
	key, err := bd.JiraKeyOf(cp) // computed per Landing, never stored
	if err != nil {
		return nested, err
	}
	subject := git.LandSubject(string(cp.Kind), cp.Title, bd.ContextOf(cp), key, branch)
	// A Checkpoint's Decision Packet is the at-head Approval's body (empty for a pin-only
	// or pre-packet Approval); a Chart's Chart Packet is its approved Approval's body at the
	// Landing's pin. A Chart Landing with no such Approval is pre-change: ChartSummary under
	// gitlab and no body under local.
	var body string
	if cp.Kind == contract.KindCheckpoint {
		approval, err := checkpointApproval(cp)
		if err != nil {
			return nested, err
		}
		if approval != nil {
			body = git.DecisionPacket(approval.Description)
		}
	} else {
		approval, err := ChartApproval(cp)
		if err != nil {
			return nested, err
		}
		if approval != nil {
			body = git.DecisionPacket(approval.Description)
		} else if name == git.LandStrategyGitlab {
			body = contract.ChartSummary(cp.Description)
		}
	}
	if name == git.LandStrategyGitlab {
		if done, err := mirrorMR(l, cp, branch, trailer, lg, base); done || err != nil {
			return nested, err
		}
	}
	if landsThroughGate(name) { // local and push: a Checkpoint's and a Chart's land alike (ADR 0443)
		write, freshen := lg.sameBase, func() error { return nil }
		if name == git.LandStrategyPush {
			write = lg.push
			freshen = func() error { _, err := fetchPush(lg.repo); return err }
		}
		return nested, gatedLand(l, cp, branch, trailer, pin, body, subject, lg, write, freshen)
	}
	if name == git.LandStrategyGitlab {
		// push and stamp the Landing's pin, not whatever the branch is by the lock (FR 9)
		strategy = pinnedGitlab(lg.repo, pin, git.MRPresentation{Title: subject, Body: body})
	}
	sha, err := lg.land(branch, trailer, strategy)
	var pending *git.LandPending
	if errors.As(err, &pending) {
		eventlog.RecordLandPending(l, branch, pending.MR, pending.Pushed, pending.Opened, lg.attrs...)
		if err := recordMR(l, lg.mrPath, pending.MR, pending.WebURL); err != nil {
			return nested, err
		}
		if name == git.LandStrategyGitlab {
			return nested, spawnMRWatch(cp, lg, pending.MR, pending.WebURL)
		}
		return nested, nil
	}
	if !errors.Is(err, forge.ErrRateLimited) && !errors.Is(err, git.ErrGraphRootUnread) { // held once by reconcileLanding, not an error per tick (FR 35)
		eventlog.RecordLand(l, branch, sha, err, lg.attrs...)
	}
	return nested, landed(l, cp, sha, err, lg)
}

// landedClose closes a Landing whose trailer is on mainline at sha. Under gitlab a
// Workspace Chart first mints its Renumber Checkpoint and files its Remnant of any work
// the early merge stranded (ADR 0434), before the Landing closes landed:, so an error in
// either leaves it open to retry; a nested Chart keeps its stale-pin offshoot Signal,
// and a Checkpoint's strand check is closeLanded's Remnant.
func landedClose(l, cp bd.Bead, branch, sha, strategy string, lg legs) error {
	if strategy == git.LandStrategyGitlab {
		chart := cp.Kind == contract.KindChart
		if lg.repo != "" || !chart && cp.Kind != contract.KindCheckpoint {
			if err := flagStalePin(l, cp, branch, sha, lg); err != nil {
				return err
			}
		}
		if err := finalCloseOut(l, cp, branch, sha, lg); err != nil {
			return err
		}
		if err := closeLandedMR(l, branch, lg); err != nil {
			return err
		}
		landOutcome(lg, l, eventlog.LandLanded, git.RecordedMR(l.Description), "sha", sha)
		if chart && lg.repo == "" {
			if err := mintRenumberUnder(cp, sha, l.ID); err != nil {
				return err
			}
			if err := fileRemnant(cp, branch, sha, l, true, l.ID, lg); err != nil {
				return err
			}
		}
	}
	return closeIfOpen(l, landedReason+" "+sha)
}

// pinLandedClose closes a Landing whose Chart carries an Anchor: pin at sha: the Chart
// landed as a pin and added no commit, so under gitlab only a stale open MR needs closing.
func pinLandedClose(l bd.Bead, branch, sha, strategy string, lg legs) error {
	if strategy == git.LandStrategyGitlab {
		note := "Closed by mugicrew: this Chart landed as a pin at " + sha + " (nothing ahead of main), so no merge is needed."
		if err := closeLandedMRNoted(l, branch, lg, note); err != nil {
			return err
		}
		landOutcome(lg, l, eventlog.LandLanded, git.RecordedMR(l.Description), "sha", sha)
	}
	return closeIfOpen(l, landedReason+" "+sha)
}

// closeLandedMR closes whatever MR is still open on a landed container's branch: GitLab
// allows one open MR per source branch and the merged one is no longer open, so any
// open one is stale (a fetch/push race's orphan, ADR 0185 §6). No iid comparison. It
// runs before the bead closes, so a failure leaves the bead open and the next tick retries.
func closeLandedMR(b bd.Bead, branch string, lg legs) error {
	return closeLandedMRNoted(b, branch, lg, "")
}

// closeLandedMRNoted is closeLandedMR that first posts note on the MR it is about to close.
func closeLandedMRNoted(b bd.Bead, branch string, lg legs, note string) error {
	iid, err := forge.CloseOpenMR(lg.proj, branch, forgeFindOpenMR, func(p forge.Project, iid int) error {
		if note != "" {
			if err := forgeNote(p, iid, note); err != nil {
				return err
			}
		}
		return forgeCloseMR(p, iid)
	})
	if err != nil || iid == 0 {
		return err
	}
	eventlog.RecordLandMRClosed(b, iid, "container landed", lg.attrs...)
	return nil
}

// pruneClosed drops the entries of m, keyed by bead id, whose bead is no longer open.
func pruneClosed(m *sync.Map) {
	m.Range(func(k, _ any) bool {
		if b, err := bd.Show(k.(string)); err == nil && !b.Open() {
			m.Delete(k)
		}
		return true
	})
}

// mirrorMR is a pending gitlab Landing's per-tick read of the MR it recorded: one MR
// read, no backoff. The fixed order merged → closed → conflict → pipeline-failed →
// pending (Spec FR 33). The MR read is by the Landing's own recorded iid, so a closed
// one is this Landing's and closes it obsolete; an opened one asserts its description
// from the snapshot and is done (the write leg runs only before MR: is recorded, FR 36).
// Any Forge error is returned. An obsolete Landing makes no Forge write (FR 34).
func mirrorMR(l, cp bd.Bead, branch, trailer string, lg legs, base string) (done bool, err error) {
	iid := git.RecordedMR(l.Description)
	if iid == 0 {
		return false, nil
	}
	mr, err := forgeMR(lg.proj, iid)
	if err != nil {
		return true, err // a 429 is held by reconcileLanding
	}
	backfillMRLink(&l, cp, iid, mr)
	lg.disc = &discussionsRead{}
	if mr.State == forge.StateMerged {
		// LandedBase missed at the tick's fetch, but the merge may have landed since: fetch
		// again, and only a second miss is trailerless
		if _, err := fetchForge(lg.repo); err != nil {
			return true, err
		}
		if sha, err := lg.landedBase(trailer); err == nil {
			return true, landedClose(l, cp, branch, sha, git.LandStrategyGitlab, lg)
		} else if foreign := (*git.ForeignLanding)(nil); errors.As(err, &foreign) {
			return true, bd.HoldForeign(cp, foreign)
		} else if !errors.Is(err, git.ErrNotLanded) {
			return true, err // a failed read says nothing about the trailer
		}
		return true, holdTrailerless(cp, bd.UnderClaim(l.ID), l.ID, lg.repo, mrNaming{lg.mrPath, mr.WebURL, "merge request", "MR"}, git.TrailerFor(string(cp.Kind), cp.ID), iid, cmp.Or(mr.MergeCommitSHA, mr.SquashCommitSHA))
	}
	if mr.State == forge.StateOpened {
		if err := forgeReviewArm(cp, &l, lg, mr); err != nil { // first: an open Forge Review holds the land, and a 429 is held by reconcileLanding
			return true, err
		}
		if err := closeOutArm(cp, lg, mr, branch, closeOutTarget{head: mr.SHA}); err != nil { // a 429 is held by reconcileLanding
			return true, err
		}
		if done, err := conflictArm(&l, cp, branch, trailer, mr, lg, base); done || err != nil {
			return done, err
		}
		recordMRStatus(&l, mr.DetailedMergeStatus)
		recordMRFactsOnWatches(l, cp, iid, lg, mr)
		if mr.HeadPipeline != nil && mr.HeadPipeline.Status == forge.StatusFailed {
			// a head pipeline that ran on an older head (a force-push whose new pipeline is
			// not created yet, or skipped) is a previous attempt's failure: pending
			if heldPipeline(l.Description, *mr.HeadPipeline) { // checked first: a held run costs no Forge read
				return true, nil
			}
			if ran, err := ranOnHead(lg.proj, mr); err != nil {
				return true, err
			} else if ran {
				return pipelineFailed(l, cp, lg, *mr.HeadPipeline)
			}
			landOutcome(lg, l, eventlog.LandStalled, iid, "pipeline", mr.HeadPipeline.ID)
			return true, nil
		}
		// the pin cannot change during a Landing's life, so the push and re-list are redundant
		pin, _ := git.ParseCommit(l.Description)
		return true, forgeAssertDesc(lg.repo, mr, pin, trailer)
	}
	if mr.State != forge.StateClosed {
		return true, nil // locked (merge in progress) or unknown: pending, never the write leg (FR 26)
	}
	ref := git.MRRef(lg.mrPath, iid)
	stamp, err := stampDo(cp, lg.repo, lg.mrPath, mr.WebURL, git.TrailerFor(string(cp.Kind), cp.ID))
	if err != nil {
		return true, err
	}
	lead := fmt.Sprintf("MR %s for %s was closed on the Forge, so its Landing was closed obsolete.", ref, cp.ID)
	do := fmt.Sprintf("reopen or merge MR %s on the Forge at the MR link, or run `mugicrew withdraw %s`. "+
		"If it was already merged and the Check fails, stamp the trailer: %s "+
		"The next Landing reuses a reopened MR or opens a fresh one.", ref, cp.ID, stamp)
	if err := holdClosedMR(cp, l.ID, bd.UnderClaim(l.ID), lg, mr, lead, do); err != nil {
		return true, err
	}
	landOutcome(lg, l, eventlog.LandClosed, iid)
	return true, closeIfOpen(l, "obsolete: merge request closed")
}

// holdClosedMR is the closed-MR arm's Hold (ADR 0185 §4): one Brook Task, idempotent on
// (container, MR iid), blocking cp until a human reopens the closed MR mr or withdraws cp.
// lead opens the Errand body and do is its step's instruction. raiser is the closed
// Landing that files it ("" for the MR Watch's closed Draft, which has none). ser is the
// Landing's or MR Watch's claim, which serializes the create.
func holdClosedMR(cp bd.Bead, raiser string, ser bd.Serializer, lg legs, mr *forge.MR, lead, do string) error {
	ref := git.MRRef(lg.mrPath, mr.IID)
	body := bd.ErrandBody(lead,
		[]string{fmt.Sprintf("Closed MR: !%d", mr.IID), git.MRLinkLine(mr.WebURL)},
		[]bd.ErrandStep{{
			Title:   fmt.Sprintf("Reopen or merge MR %s, or withdraw %s.", ref, cp.ID),
			Markers: []string{"irreversible"},
			Do:      do,
			Check:   fmt.Sprintf("`mugicrew probe mr '%s'` prints `opened`, or `mugicrew probe landed %s` prints `landed`, or `bd show %s` shows it closed.", ref, cp.ID, cp.ID),
		}}, "")
	_, _, err := holdErrand(cp, ser, fmt.Sprintf("Closed MR: !%d\n", mr.IID), "merge request "+ref+" was closed", body, raiser)
	return err
}

// conflictArm keys conflict on facts, never detailed_merge_status (Spec FR 24–26): the
// MR's has_conflicts or a merge_error, else a local Compose trial against the fetched
// base (ADR-number clash, then rebase) whenever that base moved off the Landing's
// "Checked:" line. A conflict files the container's conflict member at the base and
// closes the Landing obsolete: conflict, the MR left open and untouched (FR 34).
func conflictArm(l *bd.Bead, cp bd.Bead, branch, trailer string, mr *forge.MR, lg legs, base string) (bool, error) {
	var fileErr error
	switch {
	case mr.HasConflicts || mr.MergeError != "":
		fileErr = fileConflict(cp, base, nil, lg.head, l.ID)
	case checkedBase(l.Description) != base:
		_, _, _, err := lg.compose(branch, trailer, "", "")
		var conflict *git.RebaseConflict
		var clash *git.NumberClash
		switch {
		case errors.As(err, &conflict):
			fileErr = fileConflict(cp, conflict.Base, nil, lg.head, l.ID)
		case errors.As(err, &clash):
			fileErr = fileConflict(cp, clash.Base, clash.Clashes, lg.head, l.ID)
		case err != nil:
			return true, err
		default:
			return false, recordChecked(l, sharedForm, base)
		}
	default:
		return false, nil
	}
	if fileErr != nil {
		return true, fileErr
	}
	landOutcome(lg, *l, eventlog.LandConflict, mr.IID)
	return true, closeIfOpen(*l, "obsolete: conflict")
}

// backfillMRLink gives a Landing that predates "MR link:" the line from the MR just read, and
// likewise the container's open MR Watch on the same MR: reconcileMRWatch skips behind a
// pending Landing, so this is the Watch's only route. A failed write only warns and the
// next tick retries, as recordMRStatus does; a link never blocks a land.
func backfillMRLink(l *bd.Bead, cp bd.Bead, iid int, mr *forge.MR) {
	if mr.WebURL == "" {
		return
	}
	line := git.MRLinkLine(mr.WebURL)
	if err := setLineShared(l, git.MRLinkKey, line); err != nil {
		slog.Warn("land.mr_link_write_failed", append(eventlog.BeadAttrs(*l), "err", err)...)
	}
	watches, err := bd.ChildrenOfKind(cp.ID, contract.KindMRWatch)
	if err != nil {
		slog.Warn("land.mr_link_write_failed", append(eventlog.BeadAttrs(*l), "err", err)...)
		return
	}
	for _, w := range watches {
		if w.Open() && git.RecordedMR(w.Description) == iid {
			if err := setLineShared(&w, git.MRLinkKey, line); err != nil {
				slog.Warn("land.mr_link_write_failed", append(eventlog.BeadAttrs(w), "err", err)...)
			}
		}
	}
}

// recordMRStatus sets the Landing's display-only "MR status: <raw>" line (ADR 0227), skipping
// GitLab's transient statuses and a value already recorded. A failed write only warns: the
// next tick sees the body unchanged and retries, and a failed reconcile would read as retrying.
func recordMRStatus(l *bd.Bead, raw string) {
	switch raw {
	case "", "preparing", "checking", "unchecked", "approvals_syncing":
		return
	}
	if old, _ := git.ParseLine(l.Description, "MR status:"); old == raw {
		return
	}
	err := sharedForm(l, func(body string) string { return setBodyLine(body, "MR status: ", "MR status: "+raw) })
	if err != nil {
		slog.Warn("land.mr_status_write_failed", append(eventlog.BeadAttrs(*l), "err", err)...)
	}
}

// checkedBase is the sha of the Landing's "Checked: <base sha>" line, "" when it has none.
func checkedBase(body string) string {
	sha, _ := git.ParseLine(body, "Checked:")
	return sha
}

// recordChecked sets the Landing's "Checked: <base>" line, replacing a stale one.
//
// form writes it; l's body is kept current, so later arms of this tick (the retry record)
// build on it, not the stale body.
func recordChecked(l *bd.Bead, form bodyForm, base string) error {
	return form(l, func(body string) string { return setBodyLine(body, "Checked: ", "Checked: "+base) })
}

// traceLines is how much of a failed job's trace a Critique or Errand carries (ADR 0188 §6).
const traceLines = 80

// retriedLine and pipelineLine are the body lines naming a pipeline by id.
func retriedLine(id int) string  { return fmt.Sprintf("Retried: pipeline %d", id) }
func pipelineLine(id int) string { return fmt.Sprintf("Pipeline: %d", id) }

// retriedPipeline is whether b's body records "Retried: pipeline <id>".
func retriedPipeline(body string, id int) bool {
	return hasBodyLine(body, retriedLine(id))
}

// retryPipeline is the first-failure leg of ADR 0188 for b, a Landing or a Rollback: retry
// the pipeline, run record (its event), then record the retry on b's body. The retry POST
// precedes the record, so a crash between them retries twice at worst, never zero times.
func retryPipeline(p forge.Project, b *bd.Bead, form bodyForm, pl forge.Pipeline, record func()) error {
	if err := forgeRetry(p, pl.ID); err != nil {
		return err
	}
	record()
	return form(b, func(body string) string {
		if retriedPipeline(body, pl.ID) {
			return body
		}
		return bd.AppendBodyLine(body, retriedLine(pl.ID))
	})
}

// hasBodyLine is whether the body holds line as a whole line, wherever it sits.
func hasBodyLine(body, line string) bool {
	return strings.Contains("\n"+body+"\n", "\n"+line+"\n")
}

// heldLine is the Landing's "Held:" line for this run of the pipeline: a Forge retry keeps
// the id but moves updated_at, so a re-run is classified afresh.
func heldLine(pl forge.Pipeline) string {
	return strings.TrimSpace(fmt.Sprintf("Held: pipeline %d %s", pl.ID, pl.UpdatedAt))
}

// heldPipeline is whether the Landing's body records this run of the pipeline as held: the
// failure's Errand is filed, so a closed Errand must not re-file it for the same run.
func heldPipeline(body string, pl forge.Pipeline) bool {
	return hasBodyLine(body, heldLine(pl))
}

func holdPipeline(l bd.Bead, form bodyForm, pl forge.Pipeline) error {
	return form(&l, func(body string) string { return setBodyLine(body, "Held: ", heldLine(pl)) })
}

// setBodyLine is body with every line starting prefix replaced by line, appended when
// none was there.
func setBodyLine(body, prefix, line string) string {
	return bd.SetBodyLine(body, prefix, line)
}

// infraReason is whether a job's failure_reason is the runner's or the scheduler's,
// not the code's (ADR 0188 §3).
func infraReason(reason string) bool {
	switch reason {
	case "runner_system_failure", "runner_unsupported", "scheduler_failure", "data_integrity_failure", "api_failure":
		return true
	}
	return strings.HasPrefix(reason, "stuck_")
}

// infraErrandLead opens the body of the Errand a retried pipeline's infra failure files.
const infraErrandLead = "The retried pipeline failed again for an infra reason;"

// ranOnHead is whether the MR's head pipeline ran on the MR's current head: its sha for
// a branch pipeline, the merge commit's second parent for a merged-results one.
func ranOnHead(p forge.Project, mr *forge.MR) (bool, error) {
	pl := mr.HeadPipeline
	if !pl.MergedResults() {
		return pl.SHA == mr.SHA, nil
	}
	src, err := forgeSource(p, pl.SHA)
	return src == mr.SHA, err
}

// pipelineFailed is the head-pipeline arm of mirrorMR (ADR 0188): the first failure
// is retried once and recorded (the Landing stays pending); a retried pipeline that
// fails again for an infra reason files an Errand and stays pending; a real failure files
// a Critique (Checkpoint) or an Errand (Chart) and closes the Landing obsolete, the MR
// left open. The retry POST precedes the record, so a crash between them retries twice
// at worst, never silently zero times.
func pipelineFailed(l, cp bd.Bead, lg legs, pl forge.Pipeline) (bool, error) {
	if !retriedPipeline(l.Description, pl.ID) {
		return true, retryPipeline(lg.proj, &l, sharedForm, pl, func() {
			landOutcome(lg, l, eventlog.LandRetried, git.RecordedMR(l.Description), "pipeline", pl.ID)
		})
	}
	if heldPipeline(l.Description, pl) {
		return true, nil // its Errand was filed; a Forge retry moves updated_at and resumes the arm
	}
	pipelineKey := pipelineLine(pl.ID) + "\n"
	held, err := bd.OpenBlockers(cp.ID) // an infra Errand already filed for this pipeline: skip the jobs and traces
	if err != nil {
		return true, err
	}
	if slices.ContainsFunc(held, func(b bd.Bead) bool {
		return b.Kind == contract.KindErrand && strings.Contains(b.Description, infraErrandLead) && strings.Contains(b.Description+"\n", pipelineKey)
	}) {
		return true, nil
	}
	jobs, err := forgeJobs(lg.proj, pl.ID)
	if err != nil {
		return true, err
	}
	infra := slices.ContainsFunc(jobs, func(j forge.Job) bool { return infraReason(j.FailureReason) })
	facts, tails, err := pipelineParts(lg.proj, pl, jobs)
	if err != nil {
		return true, err
	}
	iid := git.RecordedMR(l.Description)
	title := failedTitle(pl.ID, lg.mrPath, iid) // holdErrand prefixes the container
	ref := git.MRRef(lg.mrPath, iid)
	errandFacts := pipelineErrandFacts(ref, git.RecordedMRLink(l.Description), facts)
	if infra {
		if _, _, err := holdErrand(cp, bd.UnderClaim(l.ID), pipelineKey, title, bd.ErrandBody(
			infraErrandLead+" the runner, not the code, failed.", errandFacts,
			[]bd.ErrandStep{infraRetryStep(ref, pl.ID, cp.ID, false)}, tails), l.ID); err != nil {
			return true, err
		}
		landOutcome(lg, l, eventlog.LandPipelineFailed, git.RecordedMR(l.Description), "pipeline", pl.ID, "infra", true)
		return true, holdPipeline(l, sharedForm, pl)
	}
	if cp.Kind == contract.KindChart {
		if _, _, err := holdErrand(cp, bd.UnderClaim(l.ID), pipelineKey, title, bd.ErrandBody(
			"The retried pipeline failed on this Chart's branch; main or the CI config is likely broken.", errandFacts,
			chartPipelineSteps(ref, pl), tails), l.ID); err != nil {
			return true, err
		}
	} else if err := fileCritique(l, cp, lg.proj, pl, cp.Title+": "+title, mrLead(lg.mrPath, iid)+joinPipelineParts(facts, tails)); err != nil {
		return true, err
	}
	landOutcome(lg, l, eventlog.LandPipelineFailed, git.RecordedMR(l.Description), "pipeline", pl.ID)
	return true, closeIfOpen(l, "obsolete: pipeline failed")
}

// pipelineParts is a pipeline-failure body's two halves: the Pipeline: / Pipeline URL:
// fact lines, and the failing jobs' Job, Job URL, failure_reason and fenced trace tail
// blocks, one per job, for ## Diagnostics.
func pipelineParts(p forge.Project, pl forge.Pipeline, jobs []forge.Job) (facts []string, diagnostics string, err error) {
	facts = []string{pipelineLine(pl.ID), "Pipeline URL: " + pl.WebURL}
	var tails []string
	for _, j := range jobs {
		tail, err := forgeTrace(p, j.ID)
		if err != nil && !errors.Is(err, forge.ErrNotFound) {
			return nil, "", err
		}
		tails = append(tails, fmt.Sprintf("Job: %s\nJob URL: %s\nfailure_reason: %s\n```\n%s\n```\n", j.Name, j.WebURL, j.FailureReason, tail))
	}
	return facts, strings.Join(tails, "\n"), nil
}

// joinPipelineParts is the pipeline URL and the failing jobs' trace tails the Critique
// carries, the two parts recombined the way they always read.
func joinPipelineParts(facts []string, diagnostics string) string {
	details := strings.Join(facts, "\n") + "\n"
	if diagnostics != "" {
		details += "\n" + diagnostics
	}
	return details
}

// pipelineErrandFacts is a pipeline-failure Errand's fact lines: the always-present Merge
// request: <ref>, the MR link, then the pipeline's own.
func pipelineErrandFacts(ref, link string, pipeline []string) []string {
	return append([]string{"Merge request: " + ref, git.MRLinkLine(link)}, pipeline...)
}

// infraRetryStep is the one step an infra pipeline failure asks of Brook: fix the runner
// named under Diagnostics, then retry. A revert MR's Check also accepts the MR merged or
// closed.
func infraRetryStep(ref string, id int, container string, revert bool) bd.ErrandStep {
	check := fmt.Sprintf("`mugicrew probe pipeline '%s' %d` prints `success`, or `mugicrew probe landed %s` prints `landed`.", ref, id, container)
	if revert {
		check = fmt.Sprintf("`mugicrew probe pipeline '%s' %d` prints `success`, or `mugicrew probe landed %s` prints `landed`, or `mugicrew probe mr '%s'` prints `merged` or `closed`.", ref, id, container, ref)
	}
	return bd.ErrandStep{
		Title: "Fix the runner, then retry the pipeline.",
		Do:    "fix the runner named under Diagnostics, then Retry the pipeline at the Pipeline URL.",
		Check: check,
	}
}

// chartPipelineSteps are a Chart's real pipeline failure: land a fix for the breakage,
// and, for a branch pipeline (not merged-results), rebase the Chart onto the green main.
func chartPipelineSteps(ref string, pl forge.Pipeline) []bd.ErrandStep {
	steps := []bd.ErrandStep{{
		Title: "Fix the breakage on main.",
		Do:    "file a Signal for the breakage and land its fix.",
		Check: fmt.Sprintf("`mugicrew probe pipeline '%s' --main` prints `success`.", ref),
	}}
	if !strings.HasSuffix(pl.Ref, "/merge") {
		steps = append(steps, bd.ErrandStep{
			Title: "Rebase the Chart onto the green main.",
			Do:    "press r on the Chart's row in the TUI.",
			Ask:   "is the Chart rebased onto a green main?",
		})
	}
	return steps
}

// mrLead names a nested MR at the head of a pipeline-failure Errand or Critique body; a
// Workspace's is "" (ADR 0230).
func mrLead(path string, iid int) string {
	if path == "" {
		return ""
	}
	return "Merge Request: " + git.MRRef(path, iid) + "\n"
}

// failedTitle is "pipeline <id> failed", plus " on merge request <group/proj>!<iid>" for a nested MR.
func failedTitle(id int, path string, iid int) string {
	t := fmt.Sprintf("pipeline %d failed", id)
	if path != "" {
		t += " on merge request " + git.MRRef(path, iid)
	}
	return t
}

// fileCritique files the Checkpoint's pipeline-failure Critique like a failed gate
// build (ADR 0152): Tip: and, for a merged-results pipeline, Base: = its target sha.
// Idempotent on (Tip, Pipeline: <id>).
func fileCritique(l, cp bd.Bead, p forge.Project, pl forge.Pipeline, title, details string) error {
	tip, _ := git.ParseCommit(l.Description)
	open, err := bd.OpenChildrenOfKindBeads(cp.ID, contract.KindCritique)
	if err != nil {
		return err
	}
	for _, c := range open {
		if t, ok := git.ParseTip(c.Description); ok && t == tip && strings.Contains(c.Description+"\n", pipelineLine(pl.ID)+"\n") {
			return nil
		}
	}
	pins := git.TipPin(tip) + "\n"
	if pl.MergedResults() {
		base, err := forgeTarget(p, pl.SHA)
		if err != nil {
			return err
		}
		pins += git.BasePin(base) + "\n"
	}
	_, _, err = bd.SpawnChildIfAbsent(cp.ID, bd.Successor{
		Kind:           contract.KindCritique,
		Title:          title,
		Description:    "The Merge Request pipeline failed after one retry. Franky fixes it test-first; the tip moves and a fresh Review, Approval and Landing follow.\n" + pins + details,
		DiscoveredFrom: l.ID,
		Serializer:     bd.UnderClaim(l.ID),
	})
	return err
}

// holdErrand files the Brook-owned Errand blocking cp, idempotent on key, titled
// "<container>: <what>". raiser is the Landing whose failure files it ("" for none; ADR 0401).
// created is false when the hold was already filed.
func holdErrand(cp bd.Bead, ser bd.Serializer, key, what, body, raiser string) (id string, created bool, err error) {
	return bd.SpawnBlockingErrandUnder(cp.ID, key, cp.Title+": "+what, body, raiser, ser)
}

// mrNaming is how holdTrailerless names and links the MR it holds on: its nested project
// path ("" for a Workspace's), web link, and the running-text and sentence-start nouns.
type mrNaming struct{ path, webURL, noun, label string }

// holdTrailerless is the merged arm's miss: the MR is merged and fetched, yet no
// trailer is on mainline (a hand-edited squash message dropped it). The Landing stays
// open; one Brook-owned Errand blocks the container, idempotent on (container, MR iid)
// (Spec FR 19, ADR 0185 §5). noun and label name the MR in running text and at a sentence
// start: "merge request"/"MR" for a land's, "revert merge request"/"Revert MR" for a
// Rollback's. raiser is the open Landing under the merged MR ("" on a Rollback, which has
// none; ADR 0401). Returns the error that fails the tick once, on the call that files the hold; an
// already-filed hold returns nil.
func holdTrailerless(cp bd.Bead, ser bd.Serializer, raiser string, repo git.Repo, mr mrNaming, trailer string, iid int, sha string) error {
	path, webURL, noun, label := mr.path, mr.webURL, mr.noun, mr.label
	ref := git.MRRef(path, iid)
	revert := strings.HasPrefix(trailer, "Reverts-")
	main := repo.Mainline()
	// The key stays the bare "Merged MR: !<iid>" on purpose (Spec FR 29, ADR 0230): a nested MR must not re-key.
	facts := []string{fmt.Sprintf("Merged MR: !%d", iid), "Merge sha: " + sha, git.MRLinkLine(webURL)}
	var clash []string
	if !revert {
		if repo == "" { // a nested container skips the post-land renumber, so its clash is none
			clashes, err := postLandClashes(sha, "")
			if err != nil {
				return err
			}
			for _, c := range clashes {
				clash = append(clash, c.Added)
			}
		}
		// context only: Jinbe mints the renumber itself once the stamp lands (closeLanded → mintRenumber)
		facts = append(facts, "Sequence clash: "+cmp.Or(strings.Join(clash, ", "), "none"))
	}
	do, err := stampDo(cp, repo, path, webURL, trailer)
	if err != nil {
		return err
	}
	check := fmt.Sprintf("`mugicrew probe landed %s` prints `landed`.", cp.ID)
	if revert {
		do += " Push before anything else lands on " + main + "."
		check = fmt.Sprintf("`mugicrew probe landed %s` prints `landed`, or `bd show %s` shows it closed.", cp.ID, cp.ID)
	}
	steps := []bd.ErrandStep{{Title: "Stamp the trailer on the Forge's " + main + ".", Markers: []string{"irreversible"}, Do: do, Check: check}}
	body := bd.ErrandBody(fmt.Sprintf("%s %s for %s was merged at %s, but no %q trailer reached mainline.", label, ref, cp.ID, sha, trailer), facts, steps, "")
	_, created, err := holdErrand(cp, ser, fmt.Sprintf("Merged MR: !%d\n", iid), fmt.Sprintf("%s %s merged without its trailer", noun, ref), body, raiser)
	if err != nil {
		return err
	}
	if !created {
		return nil // already filed: the bead stays pending under its hold (Spec D2)
	}
	return fmt.Errorf("jinbe: %s %s for %s is merged but its trailer is not on mainline (merge sha %s)", noun, ref, cp.ID, sha)
}

// stampDo is the Do that stamps trailer on the Forge's mainline: an empty commit carrying
// git.TrailerBlock's exact block (our Graph: included), pushed to the Forge remote, which
// needs Maintainer on the MR link's project. The trailerless step and the closed-MR
// fallback share it.
func stampDo(cp bd.Bead, repo git.Repo, path, webURL, trailer string) (string, error) {
	graph, err := git.GraphID()
	if err != nil {
		return "", err
	}
	remote, main, project := repo.ForgeRemote(), repo.Mainline(), projectOfMRLink(webURL, path)
	stamp := strings.ReplaceAll(git.TrailerBlock("", trailer, graph), "\n", "\\n")
	return fmt.Sprintf("on the Forge at the MR link, on a checkout of the Forge's %s (not local main, which would diverge), commit an empty commit stamped with the trailer block "+
		"(`git commit --allow-empty -m 'stamp %s' -m \"$(printf '%s')\"`) and push it to `%s %s`, which needs Maintainer on %s.",
		main, cp.ID, stamp, remote, main, project), nil
}

// projectOfMRLink is the project path an MR web URL names (".../<project>/-/merge_requests/N"),
// else fallback.
func projectOfMRLink(webURL, fallback string) string {
	if u, err := url.Parse(webURL); err == nil {
		if p, _, ok := strings.Cut(strings.Trim(u.Path, "/"), "/-/"); ok && p != "" {
			return p
		}
	}
	return fallback
}

// flagStalePin is nami.FlagStalePin over Jinbe's seams. It files the Signal under the land
// lock, the guard a landed container and its open Landing both reach (bd.SpawnOffshootSignalLocked).
func flagStalePin(l, cp bd.Bead, branch, sha string, lg legs) error {
	return nami.FlagStalePin(l, cp, branch, sha, func(sha string) (string, bool) { return landedTip(lg.repo, sha) }, lg.head, contexts.AncestorIn(lg.repo, isAncestor), bd.SpawnOffshootSignalLocked)
}

// finalCloseOut is the landed Landing's last close-out pass (ADR 0319 (a-filed-comment-is-closed-out…)), before its
// container closes: against the commit the MR landed (the squash's Tip: when it has one),
// a bead whose integrate commit that lacks is stranded. A Landing with no recorded MR has
// nothing to close out.
func finalCloseOut(l, cp bd.Bead, branch, sha string, lg legs) error {
	iid := git.RecordedMR(l.Description)
	if iid == 0 {
		return nil
	}
	head := landedHead(lg.repo, sha)
	return closeOutArm(cp, lg, &forge.MR{IID: iid}, branch, closeOutTarget{head: head, merged: true, landing: l})
}

// landedReason prefixes the close reason of a Landing that landed: "landed: <sha>".
const landedReason = bd.LandedReason

// landedHead is the commit a landed container's close-outs read trailers from: the squash's
// Tip when it resolves, else the merge sha.
func landedHead(repo git.Repo, sha string) string {
	if tip, ok := landedTip(repo, sha); ok {
		return tip
	}
	return sha
}

// recordMR appends "MR: !<iid>" (or "MR: <group/proj>!<iid>" for a nested repo's project, ADR 0230) to the Landing's body unless it already carries an
// MR: line, so later ticks and Landings know which MR this attempt was (Spec FR 12). A
// non-empty webURL is recorded beside it as "MR link:", likewise once.
func recordMR(l bd.Bead, path string, iid int, webURL string) error {
	return setMRLines(&l, setLineShared, path, iid, webURL)
}

// setMRLines sets b's "MR:" line and, for a non-empty webURL, its "MR link:" line, each
// through set: the write form is the caller's (the Landing's is setLineShared).
func setMRLines(b *bd.Bead, set lineSetter, path string, iid int, webURL string) error {
	if err := set(b, "MR:", git.MRLine(path, iid)); err != nil {
		return err
	}
	if webURL == "" {
		return nil
	}
	return set(b, git.MRLinkKey, git.MRLinkLine(webURL))
}

// OpenApprovalMR opens container's MR for its Approval under gitlab (Spec FR 7, 31): it
// pushes the Approval's Commit: pin, opens or reuses the branch's MR with the container's
// Packet (a Checkpoint's Decision Packet, a Chart's Chart Packet) as body and the trailer block, records MR:/MR link: on the Approval and spawns
// the container's MR Watch. draft opens it as a GitLab Draft; otherwise a reused Draft MR
// is un-drafted. Idempotent: a re-run reuses the same MR and the same MR: line.
func OpenApprovalMR(container, approval bd.Bead, draft bool) error {
	pin, ok := git.ParseCommit(approval.Description)
	if !ok {
		return fmt.Errorf("jinbe.OpenApprovalMR: approval %s carries no Commit: pin", approval.ID)
	}
	lg, ok, err := legsFor(container, true)
	if err != nil {
		return err
	}
	if !ok { // a nil here reads as success: the Approval would publish with no MR: line and be re-run every tick
		return fmt.Errorf("jinbe.OpenApprovalMR: %s's repo stamp has drifted from the live repos (ADR 0157): no MR opened", container.ID)
	}
	key, err := bd.JiraKeyOf(container)
	if err != nil {
		return err
	}
	branch, trailer := git.BranchName(string(container.Kind), container.ID), git.TrailerFor(string(container.Kind), container.ID)
	subject := git.LandSubject(string(container.Kind), container.Title, bd.ContextOf(container), key, branch)
	pres := git.MRPresentation{Title: subject, Body: git.DecisionPacket(approval.Description), Draft: draft, Undraft: !draft}
	_, err = lg.land(branch, trailer, pinnedGitlab(lg.repo, pin, pres))
	var pending *git.LandPending
	if !errors.As(err, &pending) {
		if err == nil {
			err = fmt.Errorf("jinbe.OpenApprovalMR: %s's MR open reported no pending MR", container.ID)
		}
		return err
	}
	// The Watch first: the MR: line fences the Approval from re-dispatch (bd.AwaitingUndraft), so an
	// Approval carrying it must already have a Watch to see the un-draft. A Watch with no waiting
	// Approval yet does nothing. Residual window: a failure between the MR: line and the publish
	// still deletes the session's offshoot Drafts, and no re-run recreates them.
	if err := spawnMRWatch(container, lg, pending.MR, pending.WebURL); err != nil {
		return err
	}
	// The Approval's body has a second writer, the MR Watch's closeApprovalApproved once the MR:
	// line makes it AwaitingUndraft, so the lines go through the land lock (ADR 0430 §1) rather
	// than the Approval's claim: two serializers on one body would let one write lose the other.
	// spawnMRWatch has released the lock by here; the lock is not reentrant.
	return setMRLines(&approval, setLineShared, lg.mrPath, pending.MR, pending.WebURL)
}

// ApprovalMRDraft reads container's open MR for the re-approval rule (Spec FR 19–24): open is
// whether the branch has one, draft its GitLab draft flag.
func ApprovalMRDraft(container bd.Bead) (open, draft bool, err error) {
	lg, ok, err := legsFor(container, true)
	if err != nil || !ok {
		return false, false, err
	}
	mr, err := forgeFindOpenMR(lg.proj, git.BranchName(string(container.Kind), container.ID))
	if err != nil || mr == nil {
		return false, false, err
	}
	return true, mr.Draft, nil
}

// landOutcome is eventlog.RecordLandOutcome with the legs' nested attrs (context=/repo=/into=), none for a Workspace land.
func landOutcome(lg legs, b bd.Bead, outcome eventlog.LandOutcome, mr int, extra ...any) {
	eventlog.RecordLandOutcome(b, outcome, mr, append(extra, lg.attrs...)...)
}

// legs are the git/gate legs a land drives, each the Workspace's (through the
// package seams) or, for a repo = container, the child's (Spec D7).
type legs struct {
	repo       git.Repo // the child's main checkout; "" for a Workspace land
	tree       git.Repo // the child inside this land tree (<tree>/<dir>), where Compose runs
	landedBase func(trailer string) (string, error)
	head       func(ref string) (string, error)
	compose    func(branch, trailer, packet, subject string) (composed, base, pin string, err error)
	sameBase   func(composed, base, pin string) git.LandStrategy
	push       func(composed, base, pin string) git.LandStrategy // the push strategy's write leg
	land       func(branch, trailer string, st git.LandStrategy) (string, error)
	gate       func() cfglayer.GateSpec // read only on the gated path
	gateBuild  func(landingID, rev, attr string) (string, error)
	gateCmd    func(cmd string) error // runs a command gate at the landed repo's root
	resetTree  func() error           // clears a command gate's leftovers from the landed repo's root
	dir        string                 // the child's dir from the Workspace root; "" for a Workspace land
	attrs      []any                  // context=/repo=/into= on a nested land's events
	proj       forge.Project          // the GitLab project of repo's Forge remote; zero unless legsFor ran under gitlab
	mrPath     string                 // the project path an MR line names: "" for the Workspace's, else proj's path (ADR 0230)
	disc       *discussionsRead       // the tick's one shared discussions read; nil reads afresh every call
}

// discussionsRead is a tick's lazily-filled read of one MR's discussions, shared by the
// Forge Review arm, the close-out arm and the open-thread recorder so a tick never GETs
// them twice (Spec D4). A failed read is remembered too, and so returned to each caller.
type discussionsRead struct {
	done bool
	list []forge.Discussion
	err  error
}

// discussions is the MR's discussions: read once through lg.disc when it is set.
func (lg legs) discussions(iid int) ([]forge.Discussion, error) {
	if lg.disc == nil {
		return forgeDiscussions(lg.proj, iid)
	}
	if !lg.disc.done {
		lg.disc.list, lg.disc.err = forgeDiscussions(lg.proj, iid)
		lg.disc.done = true
	}
	return lg.disc.list, lg.disc.err
}

// legsFor resolves cp's land legs. ok is false when cp's repo: stamp disagrees with
// the live repo = (Spec FR 17): the caller returns without acting. Under gitlab it
// resolves the repo's Forge project once, so no Forge seam falls back to the cwd's.
func legsFor(cp bd.Bead, gitlab bool) (lg legs, ok bool, err error) {
	if bd.RepoStampOf(cp) != "" { // ADR 0157 zero-cost guard: unstamped pays no drift read
		if _, _, drifted := contexts.Drift(cp, liveRepos()); drifted {
			return legs{}, false, nil
		}
	}
	r, dir := repoDirOf(cp)
	var proj forge.Project
	if gitlab {
		if proj, err = resolveProject(r); err != nil {
			return legs{}, false, err
		}
	}
	if r == "" {
		return legs{landedBase: landedBase, head: branchHead, compose: composeLanding, sameBase: sameBaseLand,
			land: landBranch, push: pushLand, gate: gateSpec, gateBuild: gateBuild, proj: proj,
			gateCmd: func(cmd string) error {
				top, err := git.TopLevelOf(".")
				if err != nil {
					return &looplock.InfraError{Err: err}
				}
				return gateCommand(top, cmd)
			},
			resetTree: func() error {
				top, err := git.TopLevelOf(".")
				if err != nil {
					return err
				}
				return resetLandTree(top)
			}}, true, nil
	}
	root, err := git.TopLevelOf(".")
	if err != nil {
		return legs{}, false, err
	}
	tree := git.Repo(filepath.Join(root, dir))
	return legs{proj: proj, mrPath: proj.Path(),
		repo: r, dir: dir, tree: tree, landedBase: r.LandedBase, head: r.Head,
		compose: tree.Compose, sameBase: tree.LandSameBase, push: tree.LandPush, land: r.Land,
		gate:      func() cfglayer.GateSpec { return contextGateSpec(root, bd.ContextOf(cp)) },
		gateCmd:   func(cmd string) error { return gateCommand(string(tree), cmd) },
		resetTree: func() error { return resetLandTree(string(tree)) },
		gateBuild: func(landingID, rev, attr string) (string, error) {
			common, err := git.CommonDirOf(string(r))
			if err != nil {
				return "", &looplock.InfraError{Err: err}
			}
			return gateBuildAt(context.Background(), common, landingID, rev, attr)
		},
		attrs: contexts.NestedAttrs(cp, r, dir),
	}, true, nil
}

// landed closes l for the outcome of a land: a conflict or clash files the
// parent's conflict member and closes it obsolete: conflict, ErrLandPending leaves
// it open, any other error is returned, success closes it landed: <sha>.
func landed(l, cp bd.Bead, sha string, err error, lg legs) error {
	if err != nil {
		var conflict *git.RebaseConflict
		var clash *git.NumberClash
		switch {
		case errors.As(err, &conflict):
			err = fileConflict(cp, conflict.Base, nil, lg.head, l.ID)
		case errors.As(err, &clash):
			err = fileConflict(cp, clash.Base, clash.Clashes, lg.head, l.ID)
		case errors.Is(err, git.ErrLandPending):
			return nil
		default:
			return err
		}
		if err != nil {
			return err
		}
		return closeIfOpen(l, "obsolete: conflict")
	}
	return closeIfOpen(l, landedReason+" "+sha)
}

// maxGateAttempts bounds how often a gated Landing re-composes after mainline
// moves under it before it gives up for this tick (ADR 0150).
const maxGateAttempts = 3

// gatedLand lands a Checkpoint or a Chart (ADR 0443) under the local strategy only after its composed
// squash passed the nix build, and moves main to exactly that commit (ADR 0150,
// 0151). Per attempt: compose; gate build; same-base land. A moved base re-runs the
// attempt; a moved pin closes the Landing obsolete; an infra failure is returned
// with the Landing open. Nothing is remembered across ticks.
//
// write is the strategy's write leg (lg.sameBase under local, lg.push under push, ADR 0456
// §5, which pushes the squash before local main moves). freshen fetches and fast-forwards
// local main so a retry composes and gates on the fetched tip; the caller's own fetch just
// made attempt 1's, so attempt 1 skips it. A moved base (the remote's, or the fetch's)
// re-runs the attempt under the same bound.
func gatedLand(l, cp bd.Bead, branch, trailer, pin, packet, subject string, lg legs,
	write func(composed, base, pin string) git.LandStrategy, freshen func() error) error {
	var lastBase, lastComposed string
	spec := lg.gate()
	fu := gateFollowUpFor(cp)
	ranCmd := false
	for attempt := 1; attempt <= maxGateAttempts; attempt++ {
		if ranCmd { // a command gate may have dirtied the tree; the nix gate never writes it
			if err := lg.resetTree(); err != nil {
				eventlog.RecordGate("gate.infra", l, pin, lastBase, lastComposed, attempt,
					"dur_ms", int64(0), "err", "cannot prepare the land tree: "+err.Error(), "timeout", false)
				return &looplock.InfraError{Err: err}
			}
		}
		if attempt > 1 { // a retry composes on a fresh fetched tip
			if err := freshen(); err != nil {
				return err
			}
		}
		composed, base, composedPin, err := lg.compose(branch, trailer, packet, subject)
		lastBase, lastComposed = base, composed
		if err != nil {
			if !errors.Is(err, git.ErrGraphRootUnread) { // held once by reconcileLanding
				eventlog.RecordLand(l, branch, "", err, lg.attrs...)
			}
			return landed(l, cp, "", err, lg)
		}
		if composedPin != pin { // the container advanced past what Review and Approval saw (FR6, FR9)
			return closeIfOpen(l, "obsolete: branch advanced without landing")
		}
		gate := func(event string, extra ...any) {
			eventlog.RecordGate(event, l, pin, base, composed, attempt, extra...)
		}
		if spec.Err != nil { // a land that can't tell what to enforce refuses rather than skips
			gate("gate.infra", "dur_ms", int64(0), "err", spec.Err.Error(), "timeout", false)
			return spec.Err
		}
		if dup, err := fu.open(cp, base, pin); err != nil {
			return err
		} else if dup {
			if spec.Kind == cfglayer.GateCommand {
				gate("gate.failed", "dur_ms", int64(0), fu.key, "deduped")
			} else {
				gate("gate.failed", "dur_ms", int64(0), "drv", "", fu.key, "deduped")
			}
			return closeIfOpen(l, "obsolete: build failed")
		}
		switch spec.Kind {
		case cfglayer.GateNone: // no gate key: this Workspace lands ungated, visibly
			gate("gate.skipped")
		case cfglayer.GateCommand:
			gate("gate.started", "cmd", spec.Value)
			ranCmd = true
			start := time.Now()
			err := lg.gateCmd(spec.Value)
			ms := time.Since(start).Milliseconds()
			if err != nil {
				return gateOutcome(l, cp, fu, err, base, pin, spec, lg, ms, gate)
			}
			gate("gate.passed", "dur_ms", ms)
		default:
			gate("gate.started", "ref", "refs/mugicrew/gate/"+l.ID)
			start := time.Now()
			out, err := lg.gateBuild(l.ID, composed, spec.Value)
			ms := time.Since(start).Milliseconds()
			if err != nil {
				return gateOutcome(l, cp, fu, err, base, pin, spec, lg, ms, gate)
			}
			gate("gate.passed", "dur_ms", ms, "out", out)
		}
		sha, err := lg.land(branch, trailer, write(composed, base, pin))
		var baseMoved *git.BaseMoved
		var pinMoved *git.PinMoved
		var refused *git.PushRefused
		switch {
		case isPushNoAnswer(err):
			return err // holdNoAnswer logs the one land.no_answer; no land.failed per tick
		case errors.As(err, &baseMoved):
			continue
		case errors.As(err, &pinMoved):
			eventlog.RecordLand(l, branch, "", err, lg.attrs...)
			return closeIfOpen(l, "obsolete: branch advanced without landing")
		case errors.As(err, &refused):
			eventlog.RecordLand(l, branch, "", err, lg.attrs...)
			return holdPushRefused(l, cp, refused)
		}
		if !errors.Is(err, git.ErrGraphRootUnread) { // held once by reconcileLanding
			eventlog.RecordLand(l, branch, sha, err, lg.attrs...)
		}
		return landed(l, cp, sha, err, lg)
	}
	eventlog.RecordGate("gate.pending", l, pin, lastBase, lastComposed, maxGateAttempts)
	return nil
}

// holdPushRefused is the push refused outcome (ADR 0456 §3): a remote that answered and
// refused the push (a hook, a protected branch, no write permission) is not pushed again
// each tick. The container is held on one Push refused: <remote> Hold Errand, born
// discovered-from the Landing, its body carrying the remote's reason verbatim; the
// Landing then closes obsolete. A refusal after a closed hold files a fresh hold related
// to the closed one. The hold is filed before the close, so a failed close retries into
// the same open hold.
func holdPushRefused(l, cp bd.Bead, e *git.PushRefused) error {
	if err := filePushRefusedHold(cp, l.ID, bd.UnderClaim(l.ID), e); err != nil {
		return err
	}
	return closeIfOpen(l, "obsolete: push refused")
}

// filePushRefusedHold files the Push refused: <remote> Hold Errand blocking container,
// idempotent on the key, born discovered-from raiser ("" for none: a Rollback is its own
// container). Landing and Rollback share it.
func filePushRefusedHold(container bd.Bead, raiser string, ser bd.Serializer, e *git.PushRefused) error {
	cp := container
	key := keyPushRefused + e.Remote + "\n"
	diag := "```\n" + strings.TrimRight(e.Reason, "\n") + "\n```"
	if s := strings.TrimRight(e.Stderr, "\n"); s != "" {
		diag += "\n\ngit's stderr:\n\n```\n" + s + "\n```"
	}
	body := bd.ErrandBody(
		fmt.Sprintf("Remote %s refused the push of %s; the land is held, not retried.", e.Remote, cp.ID),
		[]string{keyPushRefused + e.Remote},
		[]bd.ErrandStep{{
			Title: "Fix what the remote refused.",
			Do:    fmt.Sprintf("read the remote's reason below and change %s so it accepts the push: a hook, a protected branch or your write permission.", e.Remote),
			Ask:   "can the remote now accept a push to its main?",
		}}, diag)
	_, _, err := bd.SpawnBlockingErrandUnder(cp.ID, key, cp.Title+": remote "+e.Remote+" refused the push", body, raiser, ser)
	return err
}

// gateOutcome handles a failed gate build: an infra failure is logged and
// returned (the Landing stays open); a builder failure files its follow-up (a
// Checkpoint's Critique, a Chart's gate-failed chart-conflict) and closes the
// Landing obsolete.
func gateOutcome(l, cp bd.Bead, fu gateFollowUp, err error, base, pin string, spec cfglayer.GateSpec, lg legs, ms int64, gate func(string, ...any)) error {
	var infra *looplock.InfraError
	if errors.As(err, &infra) {
		why := infra.Tail // already capped by looplock
		if why == "" {
			why = infra.Err.Error()
		}
		gate("gate.infra", "dur_ms", ms, "err", why, "timeout", infra.Timeout)
	}
	var builder *looplock.BuilderError
	if !errors.As(err, &builder) {
		return err
	}
	// ponytail: SpawnChildIfAbsent dedupes on ANY open Critique, so one pinned to another
	// base absorbs this failure and no base-pinned Critique is filed. Accepted: a
	// held Checkpoint (the verdict's land-held cause) is not re-gated while Critiques are open;
	// spawn with a pin match if that proves reachable.
	cmdGate := spec.Kind == cfglayer.GateCommand
	id, created, cerr := fu.file(l, cp, builder, base, pin, spec, lg)
	if cerr != nil {
		return cerr
	}
	if !created { // an open follow-up of another pin swallowed this failure: no bead was filed
		id = gateAbsorbed
	}
	if cmdGate {
		gate("gate.failed", "dur_ms", ms, "exit", builder.Exit, fu.key, id)
	} else {
		gate("gate.failed", "dur_ms", ms, "drv", builder.Drv, fu.key, id)
	}
	return closeIfOpen(l, "obsolete: build failed")
}

// gateAbsorbed is the gate.failed follow-up field's value when an open follow-up
// already on the container swallowed the failure, so the gate filed no bead.
const gateAbsorbed = "absorbed"

// gateFollowUp is what a failed gate files for a container kind: a Checkpoint's
// Critique or a Chart's gate-failed chart-conflict (ADR 0443). key names the
// gate.failed event field; open reports an open follow-up at (base, tip); file files
// one and reports whether it was created.
type gateFollowUp struct {
	key  string
	open func(cp bd.Bead, base, tip string) (bool, error)
	file func(l, cp bd.Bead, e *looplock.BuilderError, base, tip string, spec cfglayer.GateSpec, lg legs) (string, bool, error)
}

func gateFollowUpFor(cp bd.Bead) gateFollowUp {
	if cp.Kind == contract.KindChart {
		return gateFollowUp{key: "chart_conflict", open: chartGateFailureOpen, file: fileChartGateFailure}
	}
	return gateFollowUp{key: "critique", open: gateCritiqueOpen, file: fileCheckpointGateFailure}
}

// chartGateFailureOpen reports whether the Chart already has an open gate-failed
// chart-conflict at this base and tip.
func chartGateFailureOpen(cp bd.Bead, base, tip string) (bool, error) {
	open, err := bd.OpenChildrenOfKindBeads(cp.ID, contract.KindChartConflict)
	if err != nil {
		return false, err
	}
	for _, c := range open {
		b, bok := git.ParseBase(c.Description)
		t, tok := git.ParseTip(c.Description)
		if nami.BodyVariant(c.Description) == nami.ConflictGateFailed && bok && tok && b == base && t == tip {
			return true, nil
		}
	}
	return false, nil
}

// fileChartGateFailure files the Chart's gate-failed chart-conflict through
// spawnConflict, so the unclaimed-requested-rebase supersede applies; its open-child
// guard yields to any open chart-conflict, whatever its variant (ADR 0443).
func fileChartGateFailure(l, cp bd.Bead, e *looplock.BuilderError, base, tip string, spec cfglayer.GateSpec, lg legs) (string, bool, error) {
	return spawnConflict(cp.ID, bd.Successor{
		Kind:           contract.KindChartConflict,
		Title:          nami.GateFailedChartConflictTitle(cp.Title),
		Description:    nami.GateFailedChartConflictBody(cp.ID, base, tip, gateEvidence(gateRan(e, spec, lg))),
		DiscoveredFrom: l.ID,
		Serializer:     bd.UnderClaim(l.ID),
	})
}

func fileCheckpointGateFailure(l, cp bd.Bead, e *looplock.BuilderError, base, tip string, spec cfglayer.GateSpec, lg legs) (string, bool, error) {
	title := "Checkpoint " + cp.ID + " fails the pinned nix build"
	if spec.Kind == cfglayer.GateCommand {
		title = "Checkpoint " + cp.ID + " fails the pinned gate command"
	}
	return bd.SpawnChildIfAbsent(cp.ID, bd.Successor{
		Kind:           contract.KindCritique,
		Title:          title,
		Description:    gateCritiqueBody(e, base, tip, spec, lg),
		DiscoveredFrom: l.ID,
		Serializer:     bd.UnderClaim(l.ID), // the Landing's claim serializes its Critique, as creator
	})
}

// gateRanInfo is the gate a failed land ran and how it failed, for the evidence both a
// Checkpoint's gate Critique and a Chart's gate-failed chart-conflict carry. Pure data.
type gateRanInfo struct {
	Command string // the gate command; "" for a nix gate
	Attr    string // the nix attr built; "" for a command gate
	Exit    int    // a command gate's non-zero exit code
	Drv     string // the failing .drv of a nix gate, "" if stderr names none
	Log     string // the last 80 lines of the failing output
	Dir     string // a nested repo's dir from the Workspace root; "" for a Workspace land
}

// gateEvidence is the Exit:/Drv: line, the fenced log tail and the Repro: line of a
// failed land gate: rebase the tip onto the base in a scratch tree, then rerun the gate
// at the repo root, or the nested repo's root for a nested land. Pure.
func gateEvidence(g gateRanInfo) string {
	where := "the repo root"
	if g.Dir != "" {
		where = "the root of the nested repo `" + g.Dir + "` (git -C " + g.Dir + ")"
	}
	log := "\n```\n" + strings.TrimRight(g.Log, "\n") + "\n```\n"
	if g.Command != "" {
		return "Exit: " + strconv.Itoa(g.Exit) + log +
			"Repro: rebase the tip onto the base in a scratch tree, then run `sh -c '" + g.Command + "'` at " + where + ", in the loop's environment.\n"
	}
	return "Drv: " + g.Drv + log +
		"Repro: rebase the tip onto the base in a scratch tree, then run `nix build .#" + g.Attr + " -L` at " + where + ".\n"
}

// gateRan is the failed gate's evidence for a body: the gate that ran, how it failed,
// and, for a nested land, the child's dir.
func gateRan(e *looplock.BuilderError, spec cfglayer.GateSpec, lg legs) gateRanInfo {
	g := gateRanInfo{Exit: e.Exit, Drv: e.Drv, Log: e.Log, Dir: lg.dir}
	if spec.Kind == cfglayer.GateCommand {
		g.Command = spec.Value
	} else {
		g.Attr = spec.Value
	}
	return g
}

// gateCritiqueOpen reports whether cp already has an open Critique pinned to this
// base and tip: the same failing build, already fix work for Franky.
func gateCritiqueOpen(cp bd.Bead, base, tip string) (bool, error) {
	open, err := bd.OpenChildrenOfKindBeads(cp.ID, contract.KindCritique)
	if err != nil {
		return false, err
	}
	for _, c := range open {
		b, bok := git.ParseBase(c.Description)
		t, tok := git.ParseTip(c.Description)
		if bok && tok && b == base && t == tip {
			return true, nil
		}
	}
	return false, nil
}

// gateCritiqueBody is the Critique a failed gate build files (ADR 0152): the
// Base:/Tip: pins Franky rebases onto and cuts from, the failing derivation, the
// log tail and a repro. spec is the gate that ran; lg names, for a nested land,
// the child's dir.
func gateCritiqueBody(e *looplock.BuilderError, base, tip string, spec cfglayer.GateSpec, lg legs) string {
	what := "The gate build of #" + spec.Value + " failed"
	if spec.Kind == cfglayer.GateCommand {
		what = "The gate command `" + spec.Value + "` exited " + strconv.Itoa(e.Exit)
	}
	return what + " on the composed squash of this Checkpoint. Franky rebases onto the pinned base, then fixes test-first.\n" +
		git.BasePin(base) + "\n" + git.TipPin(tip) + "\n" + gateEvidence(gateRan(e, spec, lg))
}

// resolveLandStrategy reads land_strategy from the cwd's repo root. An unusable
// value is an error naming it, never a fallback to local (ADR 0147).
func resolveLandStrategy() (string, git.LandStrategy, error) {
	root, err := git.TopLevelOf(".")
	if err != nil {
		return "", nil, err
	}
	return landStrategyAt(root)
}

func landStrategyAt(root string) (string, git.LandStrategy, error) {
	name, err := loop.LandStrategyAt(root)
	if err != nil {
		return "", nil, fmt.Errorf("jinbe: %w", err)
	}
	st, err := git.LandStrategyByName(name)
	return name, st, err
}

// reconcileRollback undoes a landed Checkpoint on main (ADR 0047), in fixed order:
//
//  1. Resolve the target over the Rollback's related edge, and reject an invalid
//     one — none, still open, or no Checkpoint: trailer on main — by closing the
//     Rollback "invalid: <why>" with nothing written.
//  2. Revert the target's squash forward on main with a Reverts-Checkpoint: <id>
//     trailer. git.Revert is idempotent on that trailer, so a crash resume or a
//     second Rollback against the same target writes no second revert (it still
//     hands off its own successor — succession is per Rollback, ADR 0048 §2). A
//     conflict fixes forward instead (ADR 0049): nothing written to main. Any other
//     failure is loud and leaves the Rollback open; a manual unclaim and
//     re-dispatch converges by idempotency (ADR 0052: no lease).
//  3. Hand the work off (ADR 0048, handOff): successor Checkpoint, its branch cut
//     at the revert and seeded with a reapply — or, fixing forward, cut at main HEAD
//     with no seed — and its one Build.
//  4. Close the Rollback — only once the handoff exists (ADR 0048 §6), reason
//     "handed off: <successor>", or "fix-forward: <successor>" when fixing forward. A fix-forward leaves no
//     Reverts-Checkpoint: trailer, so its resume keys on the successor instead: once
//     spawned it pins the decision (pinnedFixForward) and the revert is not retried.
//
// Claim contract: the dispatched Rollback's claim is its one serializer. Every spawn (the
// successor Checkpoint and its Build, the hold Errands) and every write to the Rollback's
// own body (the Commit:, Checked:, MR: and Rebuilt-from: lines, Retried:, Held:, and the
// Rate limited: and Stranded: markers) runs under bd.UnderClaim(<the Rollback>); the body
// has no other writer, so it takes no land lock. A hand-run mugicrew reconcile on a
// Rollback is outside the contract (ADR 0423, mugicrew-hand-run-verbs-and-the-initiative-ref-race…).
// A Rollback closed by its pass keeps its body: the marker cleanup skips a closed bead.
func reconcileRollback(rb bd.Bead) error {
	nested, err := reconcileRollbackOnce(rb)
	claim := bd.UnderClaim(rb.ID)
	if bd.HasBodyLine(rb.Description, noAnswerLine) { // reconcileRollbackOnce may have dropped it: read the body it left
		if cur, serr := bd.Show(rb.ID); serr == nil {
			rb = cur
		}
	}
	if err, handled := holdNoAnswerWith(func(b bd.Bead, edit func(string) string) { writeMarker(b, claim, edit) }, rb, err, nested); handled {
		return err
	}
	var refused *git.PushRefused
	if errors.As(err, &refused) {
		return filePushRefusedHold(rb, "", claim, refused) // held, not failed: the Errand's close retries
	}
	if herr := holdGraphUnread(func(b bd.Bead, edit func(string) string) { writeMarker(b, claim, edit) }, rb, "revert.graph_unread", err, nested); herr == nil && errors.Is(err, git.ErrGraphRootUnread) {
		return nil
	}
	return holdRateLimited(rb, bd.UnderClaim(rb.ID), "revert.rate_limited", err, nested)
}

// reconcileRollbackOnce returns the legs' nested attrs once resolved (nil for a Workspace target).
func reconcileRollbackOnce(rb bd.Bead) ([]any, error) {
	if !rb.Open() {
		return nil, nil // closed only at handoff (or as invalid): done, never re-hand-off
	}
	target, ok, err := bd.RollbackTarget(rb.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return closeInvalidRollback(rb, rb, "invalid: no related Checkpoint")
	}
	cp, err := bd.Show(target)
	if err != nil {
		return nil, err
	}
	if cp.Open() {
		return closeInvalidRollback(rb, decidingBead(rb, cp), "invalid: "+target+" not landed")
	}
	// A nested target reverts and reapplies in its child (Spec FR 13, 17, 49); a stamp
	// that disagrees with the live repo = acts on nothing and the tick scan holds it.
	// One deciding bead drives drift, address and successor: the Rollback when it carries
	// a stamp (the copy the tick scan holds it on, so a relabel lifts the hold), else the target.
	dec := decidingBead(rb, cp)
	if bd.RepoStampOf(dec) != "" { // ADR 0157 zero-cost guard: unstamped pays no drift read
		if _, _, drifted := contexts.Drift(dec, liveRepos()); drifted {
			return nil, nil
		}
	}
	lg := rbLeg{landedBase: landedBase, revertOnto: revertOnto, firstParent: firstParent, cut: cutBranch, seed: reapply}
	revert := revertCommit
	r, dir := repoDirOf(dec)
	if r != "" {
		lg = rbLeg{repo: r, landedBase: r.LandedBase, revertOnto: r.RevertOnto, firstParent: r.FirstParentOnMain, cut: r.CutBranch, seed: r.Reapply}
		revert = r.Revert
		lg.attrs = contexts.NestedAttrs(dec, r, dir)
	}
	name, _, err := landStrategy()
	if err != nil {
		return lg.attrs, err
	}
	var base string // the fetched Forge mainline, gitlab only
	var proj forge.Project
	if name == git.LandStrategyPush { // before the landed read, so it sees a land another clone made
		if _, err := fetchPush(lg.repo); err != nil {
			return lg.attrs, err
		}
		revert = revertPushLeg
		if r != "" {
			revert = r.RevertPush
		}
	}
	if name == git.LandStrategyGitlab {
		if proj, err = resolveProject(r); err != nil {
			return lg.attrs, err
		}
		if base, err = fetchForge(r); err != nil {
			return lg.attrs, err
		}
	}
	squash, err := lg.landedBase(checkpointTrailer(target))
	if errors.Is(err, git.ErrNotLanded) {
		return lg.attrs, closeRollback(rb, proj, "invalid: "+target+" has no land trailer", lg.attrs...)
	}
	if err != nil {
		return lg.attrs, err
	}
	if name == git.LandStrategyGitlab {
		lg.proj = proj
		if r != "" {
			lg.mrPath = proj.Path()
		}
		return lg.attrs, reconcileGitlabRollback(rb, cp, lg, squash, base)
	}
	conflict, err := pinnedFixForward(rb.ID)
	if err != nil {
		return lg.attrs, err
	}
	var sha string
	if conflict == nil {
		sha, err = revert(squash, git.RevertsTrailer(string(contract.KindCheckpoint), target))
		if !isPushNoAnswer(err) { // a wait's no-answer is logged once by holdNoAnswer, not per tick
			eventlog.RecordRevert(rb, target, squash, sha, err, lg.attrs...)
		}
		if err != nil && !errors.As(err, &conflict) {
			return lg.attrs, err
		}
	}
	if bd.HasBodyLine(rb.Description, noAnswerLine) { // the remote answered: the wait ends before the Build copies the body
		writeMarker(rb, bd.UnderClaim(rb.ID), func(body string) string { return bd.RemoveBodyLine(body, noAnswerPrefix) })
		if cur, err := bd.Show(rb.ID); err == nil {
			rb = cur
		}
	}
	successor, err := handOff(rb, cp, squash, sha, conflict, lg.cut, lg.seed)
	eventlog.RecordHandoff(rb, successor, err)
	if err != nil {
		return lg.attrs, err
	}
	if conflict != nil {
		return lg.attrs, closeRollback(rb, proj, bd.FixForwardCloseReason(successor), lg.attrs...)
	}
	return lg.attrs, closeRollback(rb, proj, bd.HandedOffReason(successor), lg.attrs...)
}

// reconcileGitlabRollback is a gitlab Rollback's tick past the validity checks, on the
// fetched Forge main base (ADR 0213). It never moves local main and never merges:
//
//  1. The Reverts-Checkpoint: trailer is on main ⇒ a human merged the revert MR. Hand
//     off at its first-parent commit M (ADR 0211), keyed on that merge, not the Commit:
//     pin a Forge squash may have rewritten. M comes from the recorded revert MR's merge
//     sha when one is recorded (a hand-pushed stamp carrying the trailer is not the
//     merge), else from the trailer commit; revert.done before handoff.done (a handoff
//     that errors re-logs revert.done on each tick until it succeeds).
//  2. An MR: !<iid> is recorded ⇒ read it; while open, assert its description and
//     log revert.pending; its close, conflict and pipeline arms are revertMRArms.
//  3. Else build the revert on base (or reuse the Commit: pin), push it to
//     rollback/<id>, open or reuse the MR and record it.
func reconcileGitlabRollback(rb, cp bd.Bead, lg rbLeg, squash, base string) error {
	claim := bd.UnderClaim(rb.ID) // the Rollback's claim serializes every write of this pass
	target := cp.ID
	reverts := git.RevertsTrailer(string(contract.KindCheckpoint), target)
	iid := git.RecordedMR(rb.Description)
	switch x, err := lg.landedBase(reverts); {
	case err == nil:
		conflict, err := pinnedFixForward(rb.ID)
		if err != nil {
			return err
		}
		if conflict != nil {
			return fixForwardRevert(rb, cp, lg, squash, iid, conflict) // a merged revert whose rebuild conflicted: finish the fix-forward
		}
		if iid != 0 {
			mr, err := forgeMR(lg.proj, iid)
			if err != nil {
				return err
			}
			if x = cmp.Or(mr.MergeCommitSHA, mr.SquashCommitSHA, mr.SHA); x == "" {
				return fmt.Errorf("rollback %s: revert MR !%d has no merge, squash or head sha", rb.ID, iid)
			}
		}
		m, err := lg.firstParent(x)
		if err != nil {
			return err
		}
		eventlog.RecordRevert(rb, target, squash, m, nil, lg.revertAttrs(iid)...)
		successor, err := handOff(rb, cp, squash, m, nil, lg.cut, lg.seed)
		eventlog.RecordHandoff(rb, successor, err)
		if err != nil {
			return err
		}
		return closeRollback(rb, lg.proj, bd.HandedOffReason(successor), lg.attrs...)
	case !errors.Is(err, git.ErrNotLanded):
		return err
	}
	pin, _ := git.ParseCommit(rb.Description)
	if iid != 0 {
		return revertMRArms(rb, cp, lg, squash, base, reverts, iid, pin)
	}
	if pin == "" {
		var err error
		pin, err = lg.revertOnto(base, squash, reverts)
		var rc *git.RevertConflict
		if errors.As(err, &rc) {
			return fixForwardRevert(rb, cp, lg, squash, 0, rc) // no MR yet: closeRollback makes no Forge call
		}
		if err != nil {
			return err
		}
		if err := setLine(&rb, claim, "Commit:", git.CommitPin(pin)); err != nil {
			return err
		}
		if err := setLine(&rb, claim, "Checked:", "Checked: "+base); err != nil { // the base the pin was built on: no trial until main moves
			return err
		}
	}
	p, err := pushRevertMR(lg.repo, rb.ID, reverts, pin)
	if err != nil {
		return err
	}
	if err := setMRLines(&rb, lineVia(claim), lg.mrPath, p.MR, p.WebURL); err != nil {
		return err
	}
	eventlog.RecordRevertPending(rb, target, p.MR, p.Pushed, p.Opened, pin, lg.attrs...)
	return nil
}

// revertMRArms is a recorded revert MR's tick (ADR 0208, 0209): merged without its trailer
// holds on an Errand; a human close abandons (or, with a successor already spawned, resumes
// the fix-forward); an open MR rebuilds on a conflict, retries a red pipeline once and
// holds on an Errand for a real failure. The Landing-shaped mirrorMR arms are not reused.
func revertMRArms(rb, cp bd.Bead, lg rbLeg, squash, base, reverts string, iid int, pin string) error {
	claim := bd.UnderClaim(rb.ID) // the Rollback's claim serializes every write of this pass
	mr, err := forgeMR(lg.proj, iid)
	if err != nil {
		return err
	}
	switch mr.State {
	case forge.StateMerged:
		// the merge may have landed since the tick's fetch: only a second miss is trailerless
		if _, err := fetchForge(lg.repo); err != nil {
			return err
		}
		if _, err := lg.landedBase(reverts); !errors.Is(err, git.ErrNotLanded) {
			return err // landed: the next tick hands off
		}
		return holdTrailerless(rb, claim, "", lg.repo, mrNaming{lg.mrPath, mr.WebURL, "revert merge request", "Revert MR"}, reverts, iid, cmp.Or(mr.MergeCommitSHA, mr.SquashCommitSHA))
	case forge.StateClosed:
		conflict, err := pinnedFixForward(rb.ID)
		if err != nil {
			return err
		}
		if conflict != nil {
			return fixForwardRevert(rb, cp, lg, squash, iid, conflict) // Jinbe's own crash between spawn and close
		}
		if _, ok, err := bd.SuccessorOf(rb.ID, contract.KindCheckpoint); err != nil || ok {
			if ok {
				if !bd.HasBodyLine(rb.Description, strandedLine) {
					eventlog.RecordRevertStranded(rb, iid, lg.attrs...)
					writeMarker(rb, claim, func(body string) string { return setBodyLine(body, strandedPrefix, strandedLine) })
				}
			}
			return err // a successor without a fix-forward pin is not ours to abandon
		}
		eventlog.RecordRevertClosed(rb, iid, lg.attrs...)
		return closeRollback(rb, lg.proj, "abandoned: revert MR closed", lg.attrs...)
	case forge.StateOpened:
	default:
		return nil // locked or unknown: pending
	}
	if err := forgeAssertDesc(lg.repo, mr, "", reverts); err != nil {
		return err
	}
	conflicted := mr.HasConflicts || mr.MergeError != ""
	built := checkedBase(rb.Description) == base
	var next string
	var rc *git.RevertConflict
	if conflicted || !built {
		// one trial serves every arm: a pin already on this main has a stale Forge flag until
		// GitLab recomputes, so only a local conflict rebuilds it (rebuilding a clean pin
		// loops every tick); a moved main is tried before the Forge flags it
		var err error
		next, err = lg.revertOnto(base, squash, reverts)
		switch {
		case errors.As(err, &rc):
			conflicted = true
		case err != nil:
			return err
		case built:
			conflicted = false
		case !conflicted:
			if err := recordChecked(&rb, viaSer(claim), base); err != nil {
				return err
			}
		}
	}
	if conflicted {
		return rebuildRevert(rb, cp, lg, squash, base, reverts, iid, pin, next, rc)
	}
	if from, _ := git.ParseLine(rb.Description, "Rebuilt-from:"); from != "" && mr.SHA == from {
		// a rebuild re-pinned Commit: but its push failed: the MR head is still the replaced
		// pin. Any other head is a human's Forge-side Rebase and stays pending (ADR 0189).
		p, err := pushRevertMR(lg.repo, rb.ID, reverts, pin)
		if err != nil {
			return err
		}
		return closeStrayMR(rb, lg, p.MR, iid)
	}
	if pl := mr.HeadPipeline; pl != nil && pl.Status == forge.StatusFailed && !heldPipeline(rb.Description, *pl) {
		// a pipeline that ran on an older head is a previous attempt's failure: pending
		if ran, err := ranOnHead(lg.proj, mr); err != nil {
			return err
		} else if ran {
			if err := revertPipelineFailed(&rb, lg, iid, *pl); err != nil {
				return err
			}
		}
	}
	eventlog.RecordRevertPending(rb, cp.ID, iid, false, false, pin, lg.attrs...)
	return nil
}

// rebuildRevert rebuilds the pinned revert on the fetched main (ADR 0208 §3): clean ⇒
// re-pin Commit: and force-push to the same MR; conflicted ⇒ fix forward. next and rc are
// the caller's trial of revertOnto on base.
func rebuildRevert(rb, cp bd.Bead, lg rbLeg, squash, base, reverts string, iid int, pin, next string, rc *git.RevertConflict) error {
	if rc != nil {
		return fixForwardRevert(rb, cp, lg, squash, iid, rc)
	}
	body := setBodyLine(setBodyLine(setBodyLine(rb.Description, "Commit:", git.CommitPin(next)), "Checked:", "Checked: "+base), "Rebuilt-from:", "Rebuilt-from: "+pin)
	if err := bd.SetDescription(rb.ID, body, bd.UnderClaim(rb.ID)); err != nil {
		return err
	}
	rb.Description = body
	p, err := pushRevertMR(lg.repo, rb.ID, reverts, next)
	if err != nil {
		return err
	}
	if p.MR != iid {
		return closeStrayMR(rb, lg, p.MR, iid)
	}
	eventlog.RecordRevertRebuilt(rb, iid, pin, next, lg.attrs...)
	return nil
}

// closeStrayMR is the re-push's miss: a human closed the recorded MR (iid) under us and
// the push opened another (got). Close the new one and keep MR:, so the next tick
// abandons (FR 32) with none left open. A push onto the recorded MR is a no-op.
func closeStrayMR(rb bd.Bead, lg rbLeg, got, iid int) error {
	if got == iid {
		return nil
	}
	if err := forgeCloseMR(lg.proj, got); err != nil {
		return err
	}
	eventlog.RecordRevertMRClosed(rb, got, "recorded MR closed", lg.attrs...)
	return nil
}

// fixForwardRevert is ADR 0049 for a revert MR (ADR 0208 §3): the successor is spawned
// at the conflict's base, then closeRollback closes the MR and the Rollback.
func fixForwardRevert(rb, cp bd.Bead, lg rbLeg, squash string, iid int, conflict *git.RevertConflict) error {
	eventlog.RecordRevert(rb, cp.ID, squash, "", conflict, lg.revertAttrs(iid)...)
	successor, err := handOff(rb, cp, squash, "", conflict, lg.cut, lg.seed)
	eventlog.RecordHandoff(rb, successor, err)
	if err != nil {
		return err
	}
	return closeRollback(rb, lg.proj, bd.FixForwardCloseReason(successor), lg.attrs...)
}

// revertPipelineFailed is ADR 0188 for a revert MR (ADR 0208 §4): retry once and record
// it; a failure after the retry, infra or real, files a HITL Errand blocking the Rollback
// with the pipeline URL and failing jobs' tails, and records Held: so a closed Errand does
// not re-file for the same run.
func revertPipelineFailed(rb *bd.Bead, lg rbLeg, iid int, pl forge.Pipeline) error {
	claim := bd.UnderClaim(rb.ID) // the Rollback's claim serializes every write of this pass
	if !retriedPipeline(rb.Description, pl.ID) {
		return retryPipeline(lg.proj, rb, viaSer(claim), pl, func() { eventlog.RecordRevertRetried(*rb, iid, pl.ID, lg.attrs...) })
	}
	jobs, err := forgeJobs(lg.proj, pl.ID)
	if err != nil {
		return err
	}
	infra := slices.ContainsFunc(jobs, func(j forge.Job) bool { return infraReason(j.FailureReason) })
	facts, tails, err := pipelineParts(lg.proj, pl, jobs)
	if err != nil {
		return err
	}
	ref := git.MRRef(lg.mrPath, iid)
	link := git.RecordedMRLink(rb.Description)
	var body string
	if infra {
		body = bd.ErrandBody(infraErrandLead+" the runner, not the code, failed on the revert MR.", pipelineErrandFacts(ref, link, facts),
			[]bd.ErrandStep{infraRetryStep(ref, pl.ID, rb.ID, true)}, tails)
	} else {
		body = bd.ErrandBody("The retried pipeline failed on the revert MR; main may be red for the very breakage being rolled back.",
			pipelineErrandFacts(ref, link, facts), []bd.ErrandStep{{
				Title:   "Merge the revert MR to hand off, or close it to abandon this Rollback.",
				Markers: []string{"irreversible"},
				Do:      fmt.Sprintf("merge or close the revert MR %s on the Forge at the MR link (a closed MR makes this Errand moot).", ref),
				Check:   fmt.Sprintf("`mugicrew probe mr '%s'` prints `merged` or `closed`.", ref),
			}}, tails)
	}
	errand, _, err := holdErrand(*rb, claim, pipelineLine(pl.ID)+"\n", failedTitle(pl.ID, lg.mrPath, iid), body, "")
	if err != nil {
		return err
	}
	eventlog.RecordRevertPipelineFailed(*rb, iid, pl.ID, infra, errand, lg.attrs...)
	return holdPipeline(*rb, viaSer(claim), pl)
}

// setLineShared is setLine for a multi-writer body (the container's, the Landing's, an MR
// Watch's): the line is added through editShared, under the land lock, over the body re-read
// inside it, so a line another handler wrote since b was read survives. b's body is kept
// current. It is never called while the land lock is held.
func setLineShared(b *bd.Bead, key, line string) error {
	body, err := editShared(b.ID, func(cur string) (string, bool) {
		if _, ok := git.ParseLine(cur, key); ok {
			return cur, false
		}
		return bd.AppendBodyLine(cur, line), true
	})
	if err == nil {
		b.Description = body
	}
	return err
}

// setLine is bd.SetLineIfUnset on b, keeping b's body current so a second pin written
// in the same tick does not drop the first.
func setLine(b *bd.Bead, ser bd.Serializer, key, line string) error {
	body, err := bd.SetLineIfUnset(b.ID, b.Description, key, line, ser)
	if err == nil {
		b.Description = body
	}
	return err
}

// resolveProject is r's Forge project; a child's refuses another host than the
// Workspace's before any push or MR call (D10).
func resolveProject(r git.Repo) (forge.Project, error) { return git.SameHostProject(r, projectOf) }

// closeRollback closes rb, first closing a still-open revert MR it recorded (ADR 0208 §6):
// after any successor exists, before the bead, so a crash between them retries the MR.
func closeRollback(rb bd.Bead, p forge.Project, reason string, attrs ...any) error {
	if iid := git.RecordedMR(rb.Description); iid != 0 && rb.Open() {
		mr, err := forgeMR(p, iid)
		if err != nil {
			return err
		}
		if mr.State == forge.StateOpened {
			if err := forgeCloseMR(p, iid); err != nil {
				return err
			}
			eventlog.RecordRevertMRClosed(rb, iid, cmp.Or(reason, "handed off"), attrs...)
		}
	}
	return closeIfOpen(rb, reason)
}

// closeInvalidRollback closes rb before the tick resolved its project: a recorded revert
// MR is closed on dec's project (the Workspace's or its child's), never an empty one.
// It returns the nested attrs it resolved, so a 429 still logs them (Spec FR 30).
func closeInvalidRollback(rb, dec bd.Bead, reason string) (attrs []any, _ error) {
	var p forge.Project
	if git.RecordedMR(rb.Description) != 0 {
		if name, _, err := landStrategy(); err != nil {
			return nil, err
		} else if name == git.LandStrategyGitlab {
			r, dir := repoDirOf(dec)
			if p, err = resolveProject(r); err != nil {
				return nil, err
			}
			if r != "" {
				attrs = contexts.NestedAttrs(dec, r, dir)
			}
		}
	}
	return attrs, closeRollback(rb, p, reason, attrs...)
}

// rbLeg is a Rollback's repo-bound legs: the Workspace's (zero repo, nil attrs) or a
// nested child's, so no step of a nested Rollback reads or writes the Workspace's main.
type rbLeg struct {
	repo        git.Repo      // the child; "" for a Workspace Rollback
	attrs       []any         // context=/repo=/into= on a nested Rollback's revert events
	proj        forge.Project // the project every MR leg acts on: the Workspace's or the child's
	mrPath      string        // the child's project path an MR line names; "" for the Workspace's
	landedBase  func(trailer string) (string, error)
	revertOnto  func(base, squash, trailer string) (string, error)
	firstParent func(x string) (string, error)
	cut         func(name, base string) (bool, error)
	seed        func(branch, revert string) (string, error)
}

// revertAttrs is a revert event's into= (the repo's trunk) plus the MR iid when recorded.
func (lg rbLeg) revertAttrs(iid int) []any {
	attrs := slices.Clone(lg.attrs)
	if attrs == nil {
		attrs = []any{"into", git.Mainline()}
	}
	if iid != 0 {
		attrs = append(attrs, "mr", iid)
	}
	return attrs
}

// decidingBead is the one bead a nested Rollback's context and repo stamp are read
// from together: the Rollback when stamped, else the rolled-back Checkpoint.
func decidingBead(rb, cp bd.Bead) bd.Bead {
	if bd.RepoStampOf(rb) != "" {
		return rb
	}
	return cp
}

// handOff brings the reverted work back as a successor Checkpoint (ADR 0048), each
// leg skip-if-done so a crash anywhere resumes cleanly (ADR 0003): spawn it caused-by
// the Rollback (idempotent per Rollback; no supersedes edge — the target is history),
// cut checkpoint/<new> at the revert commit, seed it with the reapply commit, and
// spawn its one Build carrying the breakage evidence. Fixing forward (conflict
// non-nil, ADR 0049) the branch is cut at main HEAD with no seed — the code is still
// on main — and the Build also carries the conflict. The successor joins the
// rolled-back Checkpoint's Initiative only while it is unclosed (Spec D2, FR32).
// Returns the successor's id.
func handOff(rb, rolledBack bd.Bead, squash, revert string, conflict *git.RevertConflict,
	cutBranch func(name, base string) (bool, error), reapply func(branch, revert string) (string, error)) (string, error) {
	target := rolledBack.ID
	dec := decidingBead(rb, rolledBack)
	claim := bd.UnderClaim(rb.ID) // the Rollback's claim serializes the successor and its Build
	desc := "Successor of " + target + ", reverted on main by Rollback " + rb.ID + " (ADR 0048 (mugicrew-rollback-successor))."
	if conflict != nil {
		desc = "Successor of " + target + ", fixing forward for Rollback " + rb.ID + ": its revert conflicted, main is unchanged (ADR 0049 (mugicrew-rollback-revert…)).\n" +
			git.ConflictPin(conflict)
	}
	// The Spec line is required by Spec §4 ("its body states the Spec") for a
	// human or agent reading the body; Go readers still derive it with bd.SpecOf.
	spec, ok, err := bd.SpecOf(target)
	if err != nil {
		return "", err
	}
	if ok {
		desc += "\nSpec: " + spec
	}
	parent, err := bd.InitiativeOf(rolledBack)
	if err != nil {
		return "", err
	}
	cp, _, err := bd.SpawnSuccessorIfAbsent(rb.ID, bd.Successor{
		Kind:        contract.KindCheckpoint,
		Container:   true,
		Title:       "Rollback of " + target,
		Description: desc,
		Parent:      parent,
		Context:     cmp.Or(bd.ContextOf(dec), bd.ContextOf(rb)),
		Repo:        bd.RepoStampOf(dec),
		Serializer:  claim,
	})
	if err != nil {
		return "", err
	}
	branch := checkpointBranch(cp)
	base, body := revert, buildBody(rb.Description, target, squash)
	if conflict != nil {
		base, body = conflict.Base, fixForwardBody(rb.Description, squash, conflict.Paths)
	}
	if _, err := contexts.CutStamped(dec, cp, "", branch, base, cutBranch); err != nil {
		return cp, err
	}
	if conflict == nil {
		if _, err := reapply(branch, revert); err != nil {
			return cp, err
		}
	}
	// Any Build, open or closed: SpawnChildIfAbsent alone guards only an OPEN one, and
	// Franky may finish the Build before a crashed pass resumes.
	if n, err := bd.BuildChildren(cp); err != nil || n > 0 {
		return cp, err
	}
	_, _, err = bd.SpawnChildIfAbsent(cp, bd.Successor{
		Kind:        contract.KindBuild,
		Title:       "Fix what " + target + " broke on main",
		Description: body,
		Serializer:  claim,
	})
	return cp, err
}

// buildBody is the successor Build's body (ADR 0048 §5): the Rollback's breakage
// evidence, or — filed with an empty body — the concrete first step.
func buildBody(rollbackBody, target, squash string) string {
	if strings.TrimSpace(rollbackBody) != "" {
		return rollbackBody
	}
	return "Reproduce the breakage on main at " + target + "'s land (" + squash + "), then fix it."
}

// fixForwardBody is a fix-forward successor Build's body (ADR 0049 §3): the evidence
// (or reproduce-then-fix on main HEAD), the target squash, the conflicted paths, and
// why the revert was skipped. The later lands are left for Franky to derive.
func fixForwardBody(rollbackBody, squash string, paths []string) string {
	if strings.TrimSpace(rollbackBody) == "" {
		rollbackBody = "Reproduce the breakage on main HEAD, then fix it."
	}
	return rollbackBody + "\n\nTarget squash: " + squash +
		"\n" + git.PathsPin(paths) +
		"\nThe revert was skipped because later lands built on it (git log " + squash + "..HEAD -- <paths>)."
}

// pinnedFixForward reads back a fix-forward decision a prior pass already acted on:
// the Rollback's successor Checkpoint exists and its body carries the
// ConflictPin (Fix-forward: base, conflicted paths) handOff stamped. Once that
// successor is spawned the decision is final, so a resume never retries the revert —
// main may have changed so it now applies cleanly, which would revert under a
// successor cut for fixing forward.
// No successor, or a clean-revert one (no Fix-forward: pin), returns nil: decide afresh.
func pinnedFixForward(rbID string) (*git.RevertConflict, error) {
	succ, ok, err := bd.SuccessorOf(rbID, contract.KindCheckpoint)
	if err != nil || !ok {
		return nil, err
	}
	b, err := bd.Show(succ)
	if err != nil {
		return nil, err
	}
	c, _ := git.ParseConflict(b.Description)
	return c, nil
}

// spawnReviewIfDue spawns the bare Review of a drained Checkpoint with no Approval
// at head (bd.ReviewDue). Jinbe re-derives it every tick under the Checkpoint's
// status-CAS claim, so no member has to decide it is last and a crash between a
// member's close and the spawn strands nothing; SpawnChildIfAbsent plus the
// open-Review leg of ReviewDue make a re-run spawn no second one (ADR 0103). An
// open Approval at head waits for the human; a stale one gets a fresh Review,
// whose pass obsoletes it.
func spawnReviewIfDue(cp bd.Bead) error {
	due, err := reviewDue(cp.ID, contexts.AtHead(cp, approvedAtHead))
	if err != nil {
		return err
	}
	if !due {
		return healCarried(cp)
	}
	// the probe runs where a Landing would: the child for a repo = context (ADR 0166)
	repo, _ := repoDirOf(cp)
	head := branchHead
	if repo != "" {
		head = repoHead(repo)
	}
	base, err := probeBase(repo)
	if err != nil {
		return err
	}
	var conflict *git.RebaseConflict
	var clash *git.NumberClash
	switch err := probeConflict(repo, checkpointBranch(cp.ID), base); {
	case errors.As(err, &conflict):
		return fileConflict(cp, base, nil, head, "")
	case errors.As(err, &clash):
		return fileConflict(cp, base, clash.Clashes, head, "")
	case err != nil:
		return err
	}
	carried, note, err := carryRenumber(cp, repo, base, head)
	if err != nil || carried {
		return err
	}
	rev := reviewSuccessor(cp.ID)
	rev.Serializer = bd.UnderClaim(cp.ID)
	if note != "" {
		rev.Description += "\n" + note
	}
	_, _, err = bd.SpawnChildIfAbsent(cp.ID, rev)
	return err
}

// carryRenumber is the renumber-only check (ADR 0398 §1) between the clean probe and the
// bare Review: when the head is the newest approved Approval's squash replayed modulo a
// renumber (git.VerifyRenumber, ADR 0397), it writes the carried Approval closed approved
// at birth, caused-by the one it carries, and reports carried, so the at-head gate spawns
// the Landing next tick. A reject returns the not-carried note for the Review instead,
// never a partial carry; no prior approved Approval, or an open Approval still pinned
// elsewhere (the Review's pass obsoletes it), is today's Review with no note. A git
// failure is an error with nothing spawned: the check keeps no memo, and the next tick
// retries.
func carryRenumber(cp bd.Bead, repo git.Repo, base string, head func(string) (string, error)) (carried bool, note string, err error) {
	kids, err := bd.ChildrenOfKind(cp.ID, contract.KindApproval)
	if err != nil {
		return false, "", err
	}
	var last *bd.Bead
	for i, k := range kids {
		if k.Open() {
			return false, "", nil
		}
		if _, ok := git.ParseCommit(k.Description); k.ApprovedClosed() && ok && (last == nil || !k.Closed.Before(last.Closed)) {
			last = &kids[i]
		}
	}
	if last == nil {
		return false, "", nil
	}
	oldPin, _ := git.ParseCommit(last.Description)
	newHead, err := head("refs/heads/" + checkpointBranch(cp.ID))
	if err != nil {
		return false, "", err
	}
	rules, err := sequenceRules(repo)
	if err != nil {
		return false, "", err
	}
	v, err := verifyRenumber(repo, rules, oldPin, newHead, base)
	if err != nil {
		return false, "", err
	}
	if !v.Accept {
		return false, bd.NotCarriedNote(v.Point, v.File), nil
	}
	renames := make([]bd.Rename, len(v.Renames))
	for i, r := range v.Renames {
		renames[i] = bd.Rename{Path: r.Path, Old: r.Old, New: r.New}
	}
	id, _, err := bd.SpawnChildIfAbsent(cp.ID, bd.Successor{
		Kind:        contract.KindApproval,
		Title:       cp.Title,
		Description: bd.CarriedApprovalBody(last.Title, newHead, "", oldPin, renames),
		CausedBy:    last.ID,
		Serializer:  bd.UnderClaim(cp.ID),
	})
	if err != nil {
		return false, "", err
	}
	return true, "", bd.Close(id, bd.ApprovedReason)
}

// healCarried closes a carried Approval left open at head by a crash between its spawn and
// its close: it is born carried, so no human is ever asked for it, and an open Approval at
// head would otherwise make the Review not due and wait forever.
// ponytail: reads the Approval children each tick a Checkpoint is not due.
func healCarried(cp bd.Bead) error {
	kids, err := bd.ChildrenOfKind(cp.ID, contract.KindApproval)
	if err != nil {
		return err
	}
	atHead := contexts.AtHead(cp, approvedAtHead)
	for _, k := range kids {
		if k.Open() && bd.IsCarriedApproval(k.Description) && atHead(k.Description, checkpointBranch(cp.ID)) {
			if err := bd.Close(k.ID, bd.ApprovedReason); err != nil {
				return err
			}
		}
	}
	return nil
}

// reviewSuccessor is the one Review member a drained Checkpoint spawns: a bare
// kind:review leaf with NO Commit: pin, because Usopp writes git.Head onto the
// Review at review start. Pure, so the emitted shape is checkable without a DB.
func reviewSuccessor(checkpointID string) bd.Successor {
	return bd.Successor{
		Kind:        contract.KindReview,
		Container:   false,
		Title:       "Built slice of checkpoint " + checkpointID,
		Description: "Review the built Checkpoint slice — Usopp writes the Commit: pin onto this bead at review start.",
	}
}

// checkpointApproval is the approvedAtHead gate (FR40): the first Approval closed approved
// child whose Commit: pin still equals checkpoint/<id>'s live tip, or nil. It scans ALL closed
// Approvals, not the first: after a stale-Approval self-heal a
// Checkpoint carries the stale obsoleted Approval (pin behind HEAD) AND the real at-head
// one, and a first-match read hits the stale pin and strands the land. No closed Approval
// at the tip (all pins behind it, a post-approval commit moved HEAD) is nil, and
// a drained Checkpoint then gets a fresh Review (Spec FR 31).
func checkpointApproval(cp bd.Bead) (*bd.Bead, error) {
	approvals, err := bd.ClosedChildrenOfKindBeads(cp.ID, contract.KindApproval)
	if err != nil {
		return nil, err
	}
	atHead := contexts.AtHead(cp, approvedAtHead)
	for _, a := range approvals {
		if a.ApprovedClosed() && atHead(a.Description, checkpointBranch(cp.ID)) {
			return &a, nil
		}
	}
	return nil, nil
}

// ChartApproval is the Chart's twin of checkpointApproval: the closed Approval whose close is
// approved and whose Commit: pin is chart/<id>'s live tip, or nil. It scans ALL closed Approvals
// (an obsoleted stale one carries an old pin) and reads the tip in the Chart's repo through
// contexts.AtHead. A Landing lands only at its pin, so at the land this is the Landing's Approval.
func ChartApproval(chart bd.Bead) (*bd.Bead, error) {
	approvals, err := bd.ClosedChildrenOfKindBeads(chart.ID, contract.KindApproval)
	if err != nil {
		return nil, err
	}
	return contexts.ApprovedAtHead(chart, approvals, approvedAtHead, git.BranchName(string(chart.Kind), chart.ID)), nil
}

// fileConflict raises the one open kind:conflict member that undrains the Checkpoint
// on a rebase collision (mirrors fileChartConflict — but Franky-owned AFK, unlike the
// HITL chart-conflict): idempotent via SpawnChildIfAbsent's open-child guard, so a
// re-run with the conflict still open files no second bead. The undrain is what keeps
// the loop off it: the eligibility verdict refuses a Checkpoint (defect-open) with an open conflict/
// critique child, so this bead being open drops it from land-candidacy until
// Franky resolves it. The member carries the Base: pin (git.BasePin) Franky's runConflict
// greps back to rebase onto, and the Tip: pin (git.TipPin) of the Checkpoint tip the
// failed land saw: Land never writes the branch (ADR 0102 §8), so the tip read now is
// it, and Franky's effort is cut there and replace-CASes it (Spec D3).
// Non-empty clashes is the number-clash variant: the body names the colliding
// numbered files to renumber instead. landing "" words the body for a collision the probe found
// before the first Review (no Landing failed, nothing re-lands yet); the pins, kind and
// title stay the same so Franky's procedure is one.
// landing is the raising Landing's id, which the Conflict is born discovered-from (ADR 0401
// (mugicrew-a-landing-s-follow-up-is-born…)); "" is the pre-review probe, which no Landing raised. Returns nil on success — the
// conflict is now a bead, not a propagated error.
func fileConflict(cp bd.Bead, base string, clashes []string, head func(string) (string, error), landing string) error {
	preReview := landing == ""
	ser := bd.UnderClaim(landing) // the raising Landing's claim serializes its Conflict, as creator
	if preReview {
		ser = bd.UnderClaim(cp.ID) // the pre-review probe runs under the Checkpoint's claim
	}
	tip, err := head("refs/heads/" + git.BranchName(string(cp.Kind), cp.ID))
	if err != nil {
		return err
	}
	if cp.Kind == contract.KindChart {
		variant := nami.ConflictRebase
		if len(clashes) > 0 {
			variant = nami.ConflictNumberClash
		}
		_, _, err := spawnConflict(cp.ID, bd.Successor{
			Kind:           contract.KindChartConflict,
			Title:          cp.Title + " conflicts with main",
			Description:    nami.ChartConflictBody(cp.ID, base, tip, variant, clashes),
			DiscoveredFrom: landing,
			Serializer:     ser,
		})
		return err
	}
	where, after := "Checkpoint-land ", "the Checkpoint re-lands"
	if preReview {
		where, after = "", "the Checkpoint is probed again and the Review follows"
	}
	body := where + "rebase conflict: checkpoint/" + cp.ID + " would not rebase cleanly onto mainline. Franky re-runs the rebase onto the pinned base, then this bead closes and " + after + ".\n"
	if len(clashes) > 0 {
		// a renumber Checkpoint's own beads widen to the container it was minted for (ADR 0225 §5)
		// only a renumber Checkpoint (caused-by a container) widens; skip the subtree reads otherwise
		var beads []string
		_, _, widened, err := nami.RenumberPred(cp.ID, bd.CausedBy)
		if err == nil && widened {
			beads, _, err = nami.RenumberScope(cp, bd.SubtreeIDs, bd.CausedBy)
		}
		if err != nil {
			return err
		}
		body = where + "numbered-file clash (ADR 0219 (mugicrew-the-adr…)): checkpoint/" + cp.ID + " adds a numbered file whose number mainline already holds in its sequence under another filename. Franky rebases onto the pinned base, then reads crew doc sequence-renumber.md and renumbers the branch's file to the next free number (fixing references to it), then this bead closes and " + after + ".\nclashes:\n- " + strings.Join(clashes, "\n- ") + "\n"
		if widened {
			body += "own beads: " + strings.Join(beads, ", ") + "\n"
		}
	}
	if preReview {
		body = "Found before review: " + body
	}
	_, _, err = spawnConflict(cp.ID, bd.Successor{
		Kind:           contract.KindConflict,
		Container:      false,
		Title:          "Checkpoint " + cp.ID + " conflicts with main",
		Description:    body + git.BasePin(base) + "\n" + git.TipPin(tip),
		DiscoveredFrom: landing,
		Serializer:     ser,
	})
	return err
}

// spawnConflict files a real Conflict (s.Kind: conflict or chart-conflict) under the
// container. An open requested rebase on it yields (ADR 0261): unclaimed, it is closed
// superseded: <title> before the filing, then linked to the new Conflict by bd's supersede
// edge, and the new Conflict inherits the request's open blocks dependents; claimed, the open-child guard swallows the Conflict and the request finishes.
// Re-runs converge: a crash between close and file leaves no open child; one between
// file and edges is repaired from the closed request, the latest superseded for this title
// with no other Conflict filed after it. ponytail: that scan reads the kind's children each call.
func spawnConflict(containerID string, s bd.Successor) (string, bool, error) {
	kids, err := bd.ChildrenOfKind(containerID, s.Kind)
	if err != nil {
		return "", false, err
	}
	reason := "superseded: " + s.Title
	var old *bd.Bead
	closedNow := false
	for i, k := range kids {
		if nami.BodyVariant(k.Description) != nami.ConflictRequested {
			continue
		}
		switch {
		case k.Status == "open":
			if err := bd.Close(k.ID, reason); err != nil {
				return "", false, err
			}
			kids[i].Status, kids[i].CloseReason, kids[i].Closed = "closed", reason, time.Now()
			old, closedNow = &kids[i], true
		case !k.Open() && k.CloseReason == reason && (old == nil || k.Closed.After(old.Closed)):
			old = &kids[i]
		}
	}
	if s.Serializer == nil { // a Landing's Conflict keeps the Landing's claim
		s.Serializer = bd.UnderClaim(containerID)
	}
	id, created, err := bd.SpawnChildIfAbsent(containerID, s)
	if err != nil || old == nil {
		return id, created, err
	}
	if !created && !filedRightAfter(*old, id, kids) {
		return id, created, nil
	}
	if created && !closedNow && !noneSince(*old, id, kids) { // an older request: its edges were handed on long ago
		return id, created, nil
	}
	// the Builds a human's rebase request held keep waiting for the rewrite that will happen
	deps, err := bd.GateTargets(old.ID)
	if err != nil {
		return "", false, err
	}
	for _, d := range deps {
		if !d.Open() {
			continue
		}
		if err := bd.Blocks(d.ID, id); err != nil {
			return "", false, err
		}
	}
	return id, created, bd.Supersede(old.ID, id)
}

// filedRightAfter reports whether id, an open Conflict the open-child guard returned, is
// the real Conflict filed right after the closed request old: no other child was created
// since old closed, and id is not itself a (claimed) requested rebase.
func filedRightAfter(old bd.Bead, id string, kids []bd.Bead) bool {
	if !noneSince(old, id, kids) {
		return false
	}
	i := slices.IndexFunc(kids, func(k bd.Bead) bool { return k.ID == id })
	return i >= 0 && nami.BodyVariant(kids[i].Description) != nami.ConflictRequested
}

// noneSince reports whether no child other than id and old was created since old closed.
func noneSince(old bd.Bead, id string, kids []bd.Bead) bool {
	for _, k := range kids {
		if k.ID != id && k.ID != old.ID && !k.Created.Before(old.Closed) {
			return false
		}
	}
	return true
}

// closeIfOpen closes b with reason behind the Open() guard so a re-dispatch after a
// committed-but-not-closed crash converges without a double close (mirrors the reconcile
// close guards).
func closeIfOpen(b bd.Bead, reason string) error {
	if b.Open() {
		return bd.Close(b.ID, reason)
	}
	return nil
}
