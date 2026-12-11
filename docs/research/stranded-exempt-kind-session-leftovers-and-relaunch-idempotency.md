# What a stranded exempt-kind session leaves behind, and whether a relaunch on another Device converges

Status: Research (input to the Spec of the Chart "Releasing another Device's claim on a bead with no branch after its holder reads no session for a set time", mc-wuaek.23)
Date: 2026-12-10
Bead: mc-wuaek.23.2

## Purpose

The Spec will let Device B release Device A's claim on a bead of a kind the
Device stamp exempts, once A's Liveness record reads *no session on A*, and
then relaunch that bead on B. Before it can state the release's
preconditions, it needs three things from the code, for each exempt kind:

1. what a session that died part-way may already have written outside its own
   bead;
2. whether a relaunch on B converges from that state;
3. which of those leftovers B can see in the Bead Graph alone.

This doc decides nothing. §8 lists the precondition options the code leaves
open.

All paths are relative to `apps/mugicrew/`. Line numbers are at commit
`b42a5bc8` (`git rev-parse --short HEAD`). The exempt kinds are the
`BranchNone` rows of `registry/registry.go:202-205`: Signal, Initiative,
Errand, Latch, Discussion, Checkup, plus Spec and Rollback, which get a first
cut instead. Latch is AFK and Mechanical, so it is out of scope here. Each of
these kinds routes to the repo root, so its session has no worktree
(`route/route.go:133-136`).

## 1. What *no session on A* can mean for each kind

A's Liveness record lists a HITL claim as live only when one of two things is
true on A: a tmux session for the bead is listed, Alive or Exited, or the
bead's launch lock is held (`liveclaims/liveclaims.go:26-30`, `:54`). B's
reader returns NoSession only when A's record is fresh, was written after the
claim's `started_at`, and does not list the bead
(`peerliveness/peerliveness.go:64-72`).

A's record rides the same sync commit and push as the rest of A's working set.
`livenessSQL` heads the pre-pull batch "so the row rides the cycle's commit and
push" (`graphsync/sync.go:440-456`, `:150`). So once B has pulled a record
that reads NoSession, B also has every graph write A made before that record.

Three cases follow:

- **A crashed tmux session still reads live.** On a non-zero exit, hitl-run
  keeps the pane (remain-on-exit) and the session stays listed as Exited
  (`session/hitlrun.go:245-247`), and Exited counts as live. *No session* for a
  tmux-launched Signal or Initiative therefore means the tmux session is gone
  altogether, for example a dead tmux server or a reboot, while the claim
  stayed in_progress.
- **A live CLI triage reads NoSession.** `mugicrew signal triage <id>`
  (`main.go:164`, `:673`) runs `runInteractive`. That function takes the claim
  and deletes leftover Drafts under the launch lock, then releases the lock
  before it execs the agent, "which blocks for the life of the session"
  (`main.go:733-736`, `:742-762`). No tmux session exists either. So a CLI
  triage that is still running on A has neither a tmux session nor a held lock,
  and its claim reads NoSession on B.
- **An idle Errand, Discussion or Checkup reads NoSession.** On a clean exit,
  `settle` leaves these three kinds in_progress (`session/hitlrun.go:213-216`),
  and hitl-run then kills the session's tmux session (`:406-411`). Their normal
  idle state is therefore a claim with no session. For them NoSession is not a
  crash signal.

## 2. Signal triage: writes in order, and the crash points

### 2.1 The two launch doors delete leftover Drafts before the session starts

- **TUI launch.** `launchLocked` claims the bead (`tui/actions.go:240-244`),
  then `startSession` runs `session.Start` (`:246`). Start calls
  `DropDrafts(b, …)` before tmux starts (`session/tmux.go:591-598`). Its
  comment reads: "any Drafts are a dead session's, and the new one's
  idempotency guards must not adopt them (ADR 0059 §6)".
- **CLI launch.** `runInteractive` claims, then runs `dropDrafts` under the
  launch lock (`main.go:743-759`).

`DropDrafts` calls `bd.DeleteDrafts` and then clears the `raise_merges`
metadata on the bead (`session/tmux.go:702-709`). `DeleteDrafts` deletes every
`deferred` bead labelled `drafted-by:<id>` (`bd/draft.go:64-66`, `:151-161`)
with `bd delete --force` (`bd/core.go:460-463`). Pinned `bd delete --help`
(bd 1.3.0) says that command does three things:

- "Remove all dependency links (any type, both directions) involving the
  issues";
- "Update text references to "[deleted:ID]" in directly connected issues";
- "Permanently delete the issues".

After that, `deleteDraftBranches` deletes a Chart or Checkpoint Draft's branch
in the local repo only, and only when its tip is on mainline. A branch that is
absent locally is skipped silently (`bd/draft.go:187-210`, skip at `:197-199`).

### 2.2 ACCEPT leg (`luffy.reconcileSignal`, `luffy/triage.go:608-707`)

The agent runs `mugicrew reconcile <sig>` (`luffy/prompts/triage.md:60`). In
order:

| # | Write | Where | Crash after it leaves |
|---|---|---|---|
| 1 | Clears a stale `raise_merges` on the Signal | `luffy/triage.go:643-648` | nothing (the clear is converged) |
| 2 | Fetches mainline before the cut (push or gitlab strategy) | `:674`, `:991` | A's remote-tracking ref only |
| 3 | Spawns the Chart: a Draft (`DraftedBy: sig.ID`), caused-by the Signal, with a `context:` label and the Initiative as parent | `:677`, `chartSuccessor` `:579-588` | a Draft Chart |
| 4 | Spawns the Survey: a Draft by the Signal | `:682` | a Draft Survey |
| 5 | `stampCut` writes `device:A` (and `repo:<dir>`) on the Chart Draft, when `chart/<id>` is absent on A | `:691`, `:695`; `contexts/contexts.go:163-191` | a Draft Chart stamped `device:A` with no branch |
| 6 | Cuts `chart/<id>` in A's git (or A's child repo) | `:692`, `:696` | a branch in A's git only; nothing pushes it (`git.CutBranch`, `git/git.go:1217-1225`) |
| 7 | `carryOrdering`: each blocks-dependent of the Signal gains an edge onto the Chart Draft | `:702-705`; `bd/succession.go:794-819` | edges from non-Draft beads onto a Draft |
| 8 | The agent writes the Chart body, title and priority, and retitles the Survey | `luffy/prompts/triage.md:70-77` | Draft-only edits |
| 9 | Clean exit: one `bd batch` opens every Draft and closes the Signal `charted: <id>` | `session/hitlrun.go:358`, `:146-158`; `bd/draft.go:74-100` | atomic: all or nothing |
| 10 | Syncs the published beads, then `settle` unclaims | `session/hitlrun.go:359-360`, `:213-217` | after step 9 the Signal is closed, so nothing is left to release |

The only crash points that leave something to release are between steps 1 and
9. After step 9 the Signal is closed. If A's push of that close has not reached
B yet, B still sees the claim in_progress. §1 shows that a NoSession reading on
B implies B already holds A's earlier writes.

### 2.3 Fast-lane leg

- `SeedSpec` spawns a Spec Draft by the Signal (`luffy/triage.go:768-808`).
- `reconcileFastLane` writes an `Anchor:` pin into the Spec Draft's description
  through `bd.Anchor` (`:733-753`, `:1010-1013`). No commit is written (`:717-719`).
- It then carries ordering onto the Spec Draft (`:748`).

Every graph write in this leg is either a Draft or an edge onto one.

### 2.4 Initiative leg

- `SeedInitiative` spawns an Initiative Draft by the Signal and carries
  ordering onto it (`luffy/triage.go:840-893`).
- The prompt then has the agent take three further steps
  (`luffy/prompts/triage.md:123-141`):
  - set the Draft's priority;
  - file a phase-1 member Signal as a Draft child, through the raw `bd create`
    of crew doc `signal-filing.md`, Initiative member form;
  - on the human's yes, run `mugicrew initiative adopt <head> <initiativeID>`.
    This re-parents a real (published) chain head onto the Draft Initiative:
    one `bd update --parent`, which replaces any prior parent
    (`bd/initiative.go:29-69`, write at `:63`). The prior parent is recorded
    only in A's local log (`slog.Info("initiative.adopt", … "from", h.Parent)`,
    `:66`), never in the graph.
- It may also run `mugicrew latch … --drafted-by <sig>` (`triage.md:138`).

### 2.5 Reroute leg

`SeedReroute` (`luffy/reroute.go:59-157`) writes in this order:

1. `raise_merges` metadata on the Signal, "before any Draft, so a crash cannot
   lose them" (`:113-120`);
2. pivot and Critique Drafts by the Signal (`:124-150`). A Critique Draft's
   parent is the real host Checkpoint (`:146`);
3. `carryReroute`, which moves the Signal's ordering dependents onto the
   **host Checkpoint**, a published bead, and its open Latches onto the first
   Draft (`:152-154`, `:172-179`; `bd/succession.go:784-790`).

### 2.6 Relaunch on B after a plain release

A plain release is `bd unclaim --force`, the command `claimLine` names today
(`tui/graphtab.go:77-86`). B's relaunch runs `DropDrafts` before reconcile
(§2.1). So reconcile never runs over A's partial state: it runs over a graph
with the Drafts gone, and spawns a new Chart id, stamps `device:B` and cuts
`chart/<new>` on B. For the parts held in Drafts, this converges just like a
same-Device drop and relaunch.

These leftovers survive the relaunch:

| Leftover | Why it survives | Evidence |
|---|---|---|
| `chart/<old-id>` in A's git (or A's child repo), at a mainline tip, naming a deleted bead | B's `deleteDraftBranches` looks only in B's repo and skips an absent branch. No sweep on A deletes a `chart/*` branch with no bead: the only reader of all `chart/*` refs is `SequenceNext` (`git/sequence_next.go:94-131`), which only counts adds. The tick reads branches per bead (`loop/loop.go:1230-1281`) | `bd/draft.go:197-199` |
| Reroute carry edges from the Signal's dependents onto the host Checkpoint | the host is not a Draft, so `bd delete` of the Drafts leaves those edges | `luffy/reroute.go:172-179` |
| Chains adopted into a Draft Initiative | `bd delete` removes the parent-child link, so each head ends up with no Initiative, not back in its old one. The prior parent is not in the graph | `bd/initiative.go:63-66`; `robin/prompts/discussion.md:63` states the same effect for a Discussion's Draft Initiative |
| `[deleted:<id>]` in text of beads connected to a deleted Draft | `bd delete` rewrites them | pinned `bd delete --help` |
| The Signal's original blocks edges | Carry never removes them (lineage) | vocabulary *Carry* |

### 2.7 A reconcile on B that skips the Draft drop is not idempotent across Devices

A hand-run `mugicrew reconcile <sig>` on B holds no claim and drops no Drafts
(`luffy/triage.go:604-607`). The verb's only Device guard is
`bd.RefuseForeignBranch(bead)` on the Signal (`main.go:1611`), and that guard
never refuses a Signal (`BranchNone`; `bd/branchdevice.go:64-66`). Run over A's
partial ACCEPT state, the steps behave as follows:

- `SpawnSuccessorIfAbsent` and `SpawnSurveyIfAbsent` find A's Drafts and write
  nothing (`luffy/triage.go:677`, `:682`).
- `StampCut` sees `chart/<id>` absent on B and calls `Stamp`. `Stamp` reads the
  target, finds `device:A` already there, and writes no stamp
  (`contexts/contexts.go:180-186`).
- The cut then creates `chart/<id>` on B (`luffy/triage.go:692`, `:696`).

The result is one Chart stamped `device:A`, with a branch on both Devices.
Once published, its Survey is refused on B with "branch on Device A"
(`BranchParent`, `registry/registry.go:209`; `bd/branchdevice.go:69-70`,
`:100-106`). On A, the Survey would work from A's own `chart/<id>`. This path
converges only when the Drafts are dropped first.

## 3. Initiative cut session

The session is launched by the TUI. Its prompt is `cutPrompt`
(`luffy/luffy.go:119-139`, `luffy/prompts/cut.md`), and it claims the bead
like any HITL launch (`tui/actions.go:212-213`, `:240-244`). Its writes:

| Write | Draft? | Evidence |
|---|---|---|
| Member Signal(s): a raw `bd create … -s deferred … drafted-by:<initiative> --parent <initiative>` | Draft | `cut.md:44-48`; crew doc `signal-filing.md`, Initiative member form |
| On a bodyless Initiative, the body written before any member is filed | no | `luffy/luffy.go:156-160` (`firstbody.md`) |
| The Initiative body rewritten whole: `## Phases` marked with the member Signal's title, `## Notes` lines added | no | `cut.md:52-55`; `placingMembers` `luffy/luffy.go:144-154` |
| `bd close <initiative> --reason "done: …"` on the human's "done" | no; terminal | `cut.md:32-37` |
| Clean exit: publish the member Drafts, then `settle` unclaims | — | `session/hitlrun.go:358-360`, `:213-217` |

What a relaunch on B does with each write:

- **Member Drafts.** `session.Start` deletes them (§2.1), and the new session
  files them again. The raw `bd create` is not idempotent by itself
  (`signal-filing.md`, Retry), so this convergence depends on the drop.
- **The body rewrite.** It survives. If A crashed after the rewrite but before
  publishing, `## Phases` names a member title whose Draft B's launch then
  deletes. The cut session reads the body again (`cut.md:11-12`), so it may
  take the phase as already cut. Nothing in the code checks a Phases line
  against a bead.
- **The close.** After `bd close`, the Initiative is closed, so nothing is left
  to release.

## 4. Errand

Errands rest claimed (§1). B's launch of an in_progress Errand counts as a
**resume** and takes no claim at all: `resume := (Errand|Discussion|Checkup) &&
in_progress`, `claim := … && !resume` (`tui/actions.go:212-213`). `launchWhy`
does not stop it either. Its strandable arm excludes the `restsClaimed` kinds
(`tui/graphtab.go:67-68`, `:90-98`), and the row reads "idle — enter to
resume" (`tui/graphview.go:361-362`). No step in `launchLocked`'s path reads
`b.Assignee` (`tui/actions.go:205-255`). So today **B can already relaunch A's
idle Errand without any release**. The session then runs on B while the
assignee is still A's actor.

That session is then invisible to both records. B's record lists only claims
whose assignee is B's actor (`liveclaims/liveclaims.go:38-41`), and A's record
omits the bead because A has no session for it. So the claim keeps reading
*no session on A* while B's session is running.

The Errand session's writes (`brook/prompts/errand.md`):

- `bd comments add` step records: "passed" (`:62`), "amended" (`:84`), "stuck"
  (`:91`). These are append-only, and the prompt has the session read them back
  (`:6`).
- A whole-body rewrite (`:81`).
- `mugicrew pivot raise`, which creates pivot and Critique Drafts by the Errand
  plus `raise_merges` (`:132-133`; `luffy/raise.go:194-266`, foreign-branch
  guard at `:215`).
- Its own close (`:173`).

When `Start` runs on B, it drops the raise Drafts and `raise_merges` (§2.1). A
"stuck … raised pivot <id> + Critique <id>" comment written after the raise
(`errand.md:134-137`) then names deleted ids. A step whose side effect landed
before its "passed" comment will run again.

## 5. Discussion

A Discussion also rests claimed and resumes on B with no claim (§4). Its
writes (`robin/prompts/discussion.md:34-41`, `:59-74`) fall into two groups:

- Signal and Initiative Drafts by the Discussion. `Start` on B drops them.
- Edits to *eligible published Signals*, each on the human's yes: a
  `rejected:` close, `mugicrew duplicate`, `mugicrew initiative adopt`, and
  title, description or priority updates. These are durable, and a relaunch
  does not undo them. An adopt into the Discussion's own Draft Initiative has
  the same orphaning effect as §2.6, which the prompt itself warns about
  (`:63`).

## 6. Checkup

A Checkup also rests claimed and resumes on B with no claim (§4). On the
human's yes, its session may change fields, labels, edges and status of any
bead. It may also run `mugicrew recover`, `abort`, `rebase`, `chart
append|drop`, `signal new|offshoot` and `checkup close`
(`chopper/prompts/checkup.md:55-62`). It may never touch git, delete a bead,
or "Publish, edit or delete another session's Drafts" (`:66-70`). Each of
these writes is a durable graph write on another bead, and none is undone by a
relaunch. `mugicrew rebase` refuses another Device's container
(`rebase/rebase.go:106`).

## 7. What B can detect from the Bead Graph alone

| Leftover | Visible to B? | How |
|---|---|---|
| Unpublished Drafts of the bead | yes | `bd.Drafts(id)`: `deferred` beads with `drafted-by:<id>` (`bd/draft.go:64-66`) |
| A cut on A's git | partly | a Chart Draft carrying `device:A` (`bd.DeviceStampOf`, `bd/succession.go:475-482`). `Stamp` runs before the cut, so the stamp shows the cut was attempted, not that it happened (`contexts/contexts.go:155-160`) |
| Whether `chart/<id>` exists on A, and whether it was pushed | no | the branch is local to A (`git/git.go:1217-1225`); the container-cut paths read in this doc (`git.CutBranch`, `luffy/triage.go:692-696`) push nothing |
| Leftover `raise_merges` | yes | metadata on the Signal or Errand (`luffy/reroute.go:113-117`) |
| Reroute carry edges onto a host | no | the edges carry no marker; `RecordCarry` writes only to A's local event log (`luffy/reroute.go:178`) |
| Heads adopted into a Draft Initiative | yes | published beads whose parent is a Draft. Their prior parent is not in the graph (`bd/initiative.go:66`) |
| Initiative body naming a Draft's title | only by matching titles against Drafts | no structural link (§3) |
| Errand step comments | yes | `bd comments <id>` |
| Whether a CLI triage on A is still running | no | it reads NoSession (§1) |
| Whether an Errand, Discussion or Checkup crashed or is just idle | no | both read NoSession (§1) |

## 8. Precondition options the code leaves open (not decided here)

1. **Unclaim only; rely on the launch's Draft drop.** This is what the code
   already provides (§2.1, §2.6). Its residues are the same as a same-Device
   drop's, plus an orphan `chart/<old-id>` in A's git.
2. **Release also drops the Drafts.** The release would run `DropDrafts`
   itself, so the graph is clean whether or not B relaunches. A's branch still
   survives, because `deleteDraftBranches` is local (`bd/draft.go:197`).
3. **Warn, or refuse, when the bead has a Chart Draft stamped with the holder's
   Device.** The warning would name `chart/<id>` for A to delete. This is the
   one graph-visible sign of a ref on the holder (§7).
4. **Warn when published beads are parented to one of the bead's Drafts.** This
   covers the adopted heads that a drop would orphan (§2.6, §5).
5. **Refuse the release for a Signal whose claim may be a CLI triage.** Or
   change the record writer so that `runInteractive` keeps the launch lock held
   for the whole session. Today a live CLI triage reads NoSession (§1).
6. **Treat Errand, Discussion and Checkup apart from the others.** For them,
   NoSession is their rest state, not a sign of a dead session (§1). B can
   resume them today with no release, under A's assignee (§4). Options:
   - exclude them from the expiry;
   - make their resume claim when the assignee is another actor's;
   - refuse their resume on such a claim.
7. **Make the stamp refuse a foreign Draft Chart.** `StampCut`/`Stamp` would
   refuse when the target carries another Device's stamp and the branch is
   absent here. That would turn the non-converging hand-run reconcile of §2.7
   into a refusal.

## Open questions / gaps

- Whether Dolt merges cleanly when B's release of a claim races with A's
  publish batch, which closed the same Signal but had not yet pushed. Both
  write `status`. This was not run here, and §1 only shows that B has A's
  writes up to A's last record.
- Whether anything outside mugicrew's Go code (a git hook, bd itself) pushes
  `chart/*` branches. The cut paths read here push nothing.
- How `bd delete --force` rewrites `[deleted:ID]` text in practice: which
  fields, and whether the change syncs as an edit on the connected beads. Only
  the help text was read.
- The Errand, Discussion and Checkup write lists come from their prompts. The
  sessions are agent-driven, so no Go code bounds them beyond each verb's own
  guards.
- Whether the Spec's release would also cover a stranded Exited pane on A.
  That pane reads *live*, so it never reaches NoSession (§1).
