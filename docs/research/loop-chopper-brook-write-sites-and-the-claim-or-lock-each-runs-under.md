# Loop, chopper and brook write sites: the claim or lock each runs under, and which touch a bead other than the one held

Status: Research (input to the grilling "What write class does each loop, chopper and brook write to a bead other than its own take?" and the Spec of Chart "loop, chopper and brook reach bd only through bd.Core, their tests seeding a bdtest graph", mc-5bg93.43)
Date: 2026-11-30
Bead: mc-5bg93.43.3

## Purpose

This is the per-site write table for the `loop`, `chopper` and `brook` packages
(`apps/mugicrew/{loop,chopper,brook}/*.go`, non-test), in the shape of
`docs/research/session-write-sites-and-the-claim-or-lock-each-runs-under.md`. For each bd
write these packages make, directly or through a bd helper, it records:

- the site (file:line) and the bd call;
- where it runs: the loop daemon's tick, an effort goroutine the loop started, hand-run
  `mugicrew recover` (or the TUI's `x`), brook's latch check, or the `checkup` verb and TUI;
- what is held when it runs: the loop lock (looplock), a claim, the effort's dispatcher
  hold, the land lock, `UnderClaim`, or nothing;
- the helper's body, and whether it reads first;
- which bead it touches: the bead the caller holds (the claimed or fenced bead), or
  another one.

It rules nothing. The grilling rules each site.

Method: I read the code at this effort branch's tip, `ef6c4b5c`. Paths are relative to
`apps/mugicrew/`. I ran nothing against bd and ran no test.

## 1. The rule and the locks these packages run under

- **The write classes.** `bd.Core`'s doc comment: "a commutative or idempotent write takes
  none either (AddEdge, RemoveEdge, Supersede, AddLabels, AddComment, Close)"; "a CAS write
  takes its guard (Claim, Unclaim)" (`bd/core.go:17,19`). ADR 0070
  (mugicrew-one-bd-write-rule) §3: "Pauses are additive labels … Each unpause removes only
  its own cause … A loop foreign-hold pause racing a manual pause leaves both labels, a
  valid state."
- **The helpers these packages reach**, every one a single `bd.Core` call:
  - `bd.Pause` = `core.AddLabels(id, "paused:"+cause)` (`bd/bd.go:876`);
  - `bd.AddLabel` = `core.AddLabels` (`bd/bd.go:880`);
  - `bd.Unpause` = `core.RemoveLabel([]string{id}, "paused:"+cause)` (`bd/bd.go:979-981`);
  - `bd.RemoveLabel` = `core.RemoveLabel` (`bd/bd.go:730-732`);
  - `bd.Close` = `core.Close([]string{id}, reason, false)` (`bd/succession.go:1214`);
  - `bd.ForceCloseAll` = `core.Close(ids, reason, true)` (`bd/pivot.go:437`);
  - `bd.Unclaim` = `core.Unclaim(id, Mine())` (`bd/succession.go:1550`), one
    `bd unclaim --if-assignee` (`bd/core.go:431-432`);
  - `bd.Claim` = `core.Claim(id, "open")` (`bd/succession.go:1433`), one
    `bd update --if-status open --status in_progress --assignee <actor>` (`bd/core.go:426-428`).
  Through these, none of the three packages calls the raw `run(…)` CLI: the bd seams they bind
  are listed at `loop/loop.go:1286-1297,1377,1386,1520`, `loop/view.go:16,19`,
  `chopper/recover.go:492-545`, `chopper/list.go:214,216`, `brook/brook.go:32-38`.
- **The loop lock.** `looplock` is "the single-loop lock (ADR 0053 §1): every dispatch
  loop takes flock(LOCK_EX|LOCK_NB) … so at most one loop runs per Bead Graph"
  (`looplock/looplock.go:1-3`). main acquires or adopts it before `loop.Run` and holds it
  until Run returns (`main.go:1358-1360,1371,1374`). So every tick write and every effort
  goroutine runs under it. It serializes the loop only against another loop: the TUI's
  run-now, `mugicrew recover`, `checkup` and the backstop child take no loop lock. No file in
  the three packages names it as a `bd.Serializer` (`grep -nE 'WithLandLock|UnderClaim|UnderHold|Serializer'`
  over the non-test files prints only `chopper/checkup.go:93,108,168` and
  `chopper/recover.go:542`).
- **The claim and the hold on a dispatched bead.** `l.dispatch` passes `dispatch.Admit`
  (`loop/loop.go:1030`), then `claimBead` = `dispatch.Claim` (`loop/loop.go:1037,1290`),
  which takes the per-effort liveness hold, then `bd.Claim` (`dispatch/dispatch.go:603-613`).
  The effort goroutine defers `hold.Release()` "after every bd write on b (ADR 0154)"
  (`loop/loop.go:1060`). `dispatch.Dispatch` releases the claim itself before it returns:
  `e.release(b)` unclaims a bead still `in_progress` (`dispatch/dispatch.go:331,416-425`),
  and `e.fail` does the same (`:338-350`). So the loop's post-run writes
  (`countHold`, `countFailure`, `loop/loop.go:1063-1064`) run under the hold, **not the
  claim**.
- **Where each package's writes run.**
  - loop: the tick (`loop/loop.go:693-751`), every write but rows 9-11; rows 9-11 in the
    effort goroutine after `run` returns (`loop/loop.go:1061-1064`).
  - chopper: `Recover` runs only when a human asks, from `mugicrew recover` (`main.go:438`)
    or the TUI's `x` (`tui/live.go:73`), never in the tick (`chopper/recover.go:1-8`).
    `FileCheckup` and `CloseCheckup` run from the `checkup` verb (`checkup_verb.go:99,111`)
    and the TUI (`tui/checkup.go:46,70`).
  - brook: a Latch is AFK and Mechanical (`registry/registry.go:66`) at RepoRoot
    (`brook/brook.go:9-10`), so the loop dispatches it in-process: `Dispatch` calls
    `crew.Run(publishCtx{…})` before `release` (`dispatch/dispatch.go:294-302`). Brook's
    writes run there, under the latch's claim and hold. A hand-run `mugicrew reconcile <latch>`
    reaches `dispatch.Reconcile` with no claim and, with no `PublishEnv`, no Publisher
    (`main.go:1566-1569`; `dispatch/dispatch.go:618-623`). An Errand (`Launch`) makes no Go
    write (`brook/brook.go:323-332`).

## 2. The site list, and how it was built

`grep -nE '\bbd\.[A-Z]\w*'` over the non-test files of the three packages gives the bd seams of
§1 and the reads. Their writers, followed to every call site
(`grep -nE '\b(pauseBead|unpauseBead|markBead|closeBead|forceCloseBeads|holdForeign|…)\('`),
give the 25 rows below. Reads only, and named here so the list is closed:
`refuseLegacyTasks` ("It only reads", `bd/legacytask.go:61-63`; `loop/loop.go:209`),
`StampModeSnapshots` (registry snapshots, no bd write, `loop/config.go:527-531`),
`loop/view.go`, `loop/verdict.go`, `loop/orphans.go`, `chopper/list.go`, chopper's `Take`
and `Assess` ("no write and no event", `chopper/recover.go:371-382`).

Outside the table: the reap deletes git branches only; its one bd call is the
`reapBeads` = `bd.ListByID` read (`loop/loop.go:1520-1558`). `runBackups` pushes the Dolt
backup, not a bead (`loop/loop.go:160-180`). `ClearHolds` runs in the tick but is Jinbe's
(`main.go:90`; `loop/loop.go:925,941`) and is not traced here. `runEffort` =
`dispatch.Dispatch` (`loop/loop.go:1290`) is dispatch's, not traced beyond §1.

Columns: **Runs in** is tick, effort goroutine, recover, checkup, or brook. **Held** is what is
held when the write runs. **Bead** is held (the bead the caller claims, holds or fenced) or
other.

## 3. CAS-guarded single calls

| # | Site | Runs in | Held | Helper body | Bead | Class |
|---|---|---|---|---|---|---|
| 1 | `l.dispatch`: `claimBead(b)` (`loop/loop.go:1037`) | tick | loop lock; the liveness hold, taken first (`dispatch/dispatch.go:604`) | `dispatch.Claim` → `bd.Claim` = `core.Claim(id, "open")` (§1) | the candidate, which becomes held | **CAS** on `status = open` |
| 2 | `Recover`: `unclaim(id)` when the inventory read `in_progress` (`chopper/recover.go:341-347`) | recover | none of its own: the dead holder's claim is not recover's; the `paused:recovering` fence (row 15) is set | `bd.Unclaim` = `core.Unclaim(id, Mine())` (§1) | the recovered bead | **CAS-guarded release** (`--if-assignee`). The status read only skips the call. Whether `Mine()` matches the dead holder's assignee when recover runs as the human was not traced. |

## 4. Single commutative or idempotent calls

| # | Site | Runs in | Held | Helper body | Bead | Class |
|---|---|---|---|---|---|---|
| 3 | `resume`: `unpauseBead(b.ID, foreign-hold)` when `foreignHeld` reads the branch free (`loop/loop.go:1183-1200`) | tick | loop lock only | `bd.Unpause` | other: a ready bead not held | commutative label remove, decided by a git/liveness read |
| 4 | `resumeProfiles`: `unpauseBead(b.ID, profile)` when the profile now runs (`loop/loop.go:1207-1220`) | tick | loop lock only | `bd.Unpause` | other: a ready bead | commutative, decided by a config read |
| 5 | `pauseContexts`: `pauseBead(b.ID, context)` on an undeclared context or drifted repo stamp, when the tick's copy lacks the label (`loop/loop.go:1258-1271`) | tick | loop lock only | `bd.Pause` | other: any non-closed container in the tick's lists (ready, open, paused, in-progress, `:723`), so possibly one another dispatcher holds | commutative label add, decided by the tick's labels and config/git reads |
| 6 | `pauseContexts`: `unpauseBead(b.ID, context)` once fixed (`loop/loop.go:1273-1278`) | tick | loop lock only | `bd.Unpause` | other, as row 5 | commutative, decided by a read |
| 7 | `l.dispatch` → `dispatch.Admit(l.Ctx, b, pauseBead)`: `pause(b.ID, profile)` on an unrunnable profile (`loop/loop.go:1030`; `dispatch/dispatch.go:711-724`) | tick | loop lock only: Admit runs **before** the claim (`loop/loop.go:1030-1037`) | `bd.Pause` | other: the candidate, not yet claimed | commutative label add |
| 8 | `retireStragglers`: `closeBead(b.ID, "superseded: gated Checkpoint … closed")` for an open pivot whose every gate target reads closed (`loop/loop.go:810-831`) | tick | loop lock only | `bd.Close` | other: a pivot | commutative close, decided by `gateTargets(b.ID)`'s read of other beads' status. The pivot's other closers were not traced; the comment says an `in_progress` pivot "is the lead mid-sweep, closed by its own caller" (`loop/loop.go:812-813`). |
| 9 | `countHold` → `tally`: `pauseBead(b.ID, foreign-hold)` at the third held cut (`loop/loop.go:1097-1103,1162`) | effort goroutine | loop lock; the effort's hold; **no claim** (Dispatch released it, §1) | `bd.Pause` | the dispatched bead | commutative. The count is in-memory, reset "under the same lock it reaches PauseAfter in" (`l.mu`, `loop/loop.go:1143-1160`). |
| 10 | `countFailure` → `tally`: `pauseBead(b.ID, failing)` at the third failure (`loop/loop.go:1131-1133,1162`) | effort goroutine | as row 9 | `bd.Pause` | the dispatched bead | commutative; decided by `o.Aborted`, which `release` set from a re-read (`dispatch/dispatch.go:419-421`) |
| 11 | `countFailure` → `fellBack`: `markBead(id, auto-approve:failed)` for an Approval (`loop/loop.go:1120-1129`) | effort goroutine | as row 9 | `bd.AddLabel` | the dispatched Approval | commutative label add |
| 12 | `retireStragglers`: `forceCloseBeads(kids[p], cp.CloseReason)` for every listed child but an open MR Watch of an `obsolete:`-closed parent (`loop/loop.go:779-798`) | tick | loop lock only | `bd.ForceCloseAll` = `core.Close(ids, reason, true)` | other: a swept Checkpoint's children, Drafts included (ADR 0124 (mugicrew-swept-publish-guard…) §2: "every non-closed child, deferred Drafts included, is force-closed") | idempotent force close in one call, decided by `showBead(p)`'s close reason. A child may be a Draft another effort's claim or hold covers (ADR 0459 §1's creator role); Dispatch's `retire` guards that effort's publish against it (ADR 0124 §1). |
| 13 | `CloseCheckup`: `x.Close(ck.ID, reason)` (`chopper/checkup.go:164`), `Close: bd.Close` (`checkup_verb.go:99`) | checkup | none; "the close is commutative and stays outside" the land lock (`chopper/checkup.go:161-162`) | `bd.Close` | the Checkup (the session's own bead) | commutative |
| 14 | `Recover`: `unpause(id, c)` for each of `abandoned`, `foreign-hold`, `recovering`, `checkup`, plus `failing` after an aborted rebase, that the bead carries (`chopper/recover.go:236,305-357`) | recover | the fence (row 15) | `bd.Unpause` | the recovered bead | commutative label removes, decided by the inventory's labels. ADR 0438 (mugicrew-tui-keypress-writes…) Consequences: "`mugicrew recover` also lifts `paused:checkup`, with no guard read. It stays a plain commutative label remove." |
| 15 | `Recover`: `pause(id, recovering)` (the fence) when the bead does not carry it (`chopper/recover.go:287-293`) | recover | none | `bd.Pause` | the recovered bead | commutative; ADR 0127 (mugicrew-recover-repairs-every-leftover…) §6: "The fence uses a new cause, `paused:recovering`". |
| 16 | `pauseUnmet`: `pauseBead(b.ID, unmet)` on a missing or closed MR, a gone environment, an unnameable landed commit (`brook/brook.go:273-276`, reached at `:133,144,199,208,218,222`) | brook | the latch's claim and hold (loop dispatch); none (hand-run reconcile) | `bd.Pause` | the latch (held) | commutative |
| 17 | `markUnmetCase`: `removeLabel(b.ID, l)` for each other `unmet:*`, then `addLabel(b.ID, unmet:<case>)` unless present (`brook/brook.go:256-269`) | brook | as row 16 | `bd.RemoveLabel`, `bd.AddLabel` | the latch | a sequence of commutative label calls decided by `showBead`'s snapshot at `brook/brook.go:79` |
| 18 | `liftUnmet`: `unpauseBead(b.ID, unmet)`, then `removeLabel` of each `unmet:*` (`brook/brook.go:151-165`, reached at `:142,206,233,239`) | brook | as row 16 | `bd.Unpause`, `bd.RemoveLabel` | the latch | commutative, decided by the snapshot |
| 19 | `closeLatch`: with a Publisher, `p.CloseOnPublish(reason)`; else `closeBead(id, reason)` (`brook/brook.go:313-319`, reached at `:90,95,98,118,140,236`) | brook | loop dispatch: the claim and hold; the close rides dispatch's publish batch (`dispatch/dispatch.go:84-86,317,353-356`). Hand-run reconcile: none, direct `bd.Close`. | `bd.Close`, or the batch's close op | the latch | commutative close (or a close inside the atomic publish batch). The orphan closes are decided by `hasOpenBlocked` = `bd.OpenBlocked`'s edge read of other beads (`brook/brook.go:84-98`; `bd/succession.go:1191-1203`). |

## 5. Creates and finds-or-files

| # | Site | Runs in | Held | Helper body | Bead and guard | Class |
|---|---|---|---|---|---|---|
| 20 | `candidates` → `holdForeign(b, v.Foreign)` when the verdict reads a foreign landing (`loop/loop.go:910-915,1002-1008`) | tick | loop lock; **the land lock, taken inside the helper** | `bd.HoldForeign`: an unlocked `holdFiled` read returns when an open blocking Errand carries `Foreign: <sha>`; else under `WithLandLock` `fileHold` re-reads "(that read decides)" and creates through `SpawnBlockingErrand(…, land)` (`bd/bd.go:1160-1190`) | **other: a new Errand** blocking the container; guard "one open blocking Errand per (container, foreign sha)" | **already serialized: the land lock**, ADR 0450 (mugicrew-the-foreign-land-hold-errand-guard…). The helper's doc: "the loop, Nami, Jinbe and the TUI's run-now all call it" (`bd/bd.go:1152-1154`). |
| 21 | `FileCheckup`: `x.OpenOn(target)`, then `x.New(target, problem, land)` when none (`chopper/checkup.go:108-118`); `New: bd.NewCheckupUnder` (`checkup_verb.go:111`; `tui/checkup.go:46`) | checkup | **the land lock** | `bd.OpenCheckupOn` reads the open set (`bd/bd.go:284-292`); `NewCheckupUnder` = `newRelated(…, s)` (`bd/bd.go:263-269`) | **other: a new Checkup**, related to the target; guard "at most one open Checkup per target" (ADR 0438 §2's Checkup row) | **already serialized: the land lock, inside the helper** (ADR 0438 §2: "Every writer of 'at most one open Checkup per target' goes through this helper or the next"). |
| 22 | `FileCheckup`: `x.Fence(target.ID, checkup)` (`chopper/checkup.go:119`), `Fence: bd.Pause` | checkup | the land lock | `bd.Pause` | other: the target | commutative label add, run under the land lock so "a lift never races the fence" (`chopper/checkup.go:100-101`) |

## 6. Read-then-writes

| # | Site | Runs in | Held | Helper body | Bead | Class |
|---|---|---|---|---|---|---|
| 23 | `CloseCheckup`: per related target, `x.OpenOn(t)`, then `x.Unpause(t, checkup)` when no other open Checkup holds it (`chopper/checkup.go:167-178`; `Unpause: bd.Unpause`, `checkup_verb.go:99`) | checkup | **the land lock**, around each check and lift | `bd.OpenCheckupOn`, then `bd.Unpause` | other: each target | **already serialized: the land lock** (ADR 0438 §2: "Unlocked, a lift can remove the fence a new Checkup just set"). Row 14's recover lift of the same label takes no lock. |
| 24 | `Recover`: `deleteDrafts(id)` when the inventory lists Drafts (`chopper/recover.go:334-340`) | recover | the fence; the dead holder's claim, if still `in_progress` (row 2 runs after) | `bd.DeleteDrafts(creator, bd.UnderClaim(creator))` (`chopper/recover.go:541-544`): `Drafts(creator)`, one `core.Delete(ids, s)`, git deletes (`bd/draft.go:151-160`) | Drafts of the recovered bead | **names `UnderClaim(creator)`**, but the claim is the dead holder's, not recover's. The fake proves `ClaimSer` only for an `in_progress` bead assigned to the test actor (session doc §1, `bd/bdtest/bdtest.go:946-948`); an `open` bead fenced `paused:abandoned` with Drafts would fail it. Not exercised. |
| 25 | `retireStragglers` (row 12) and the pivot close (row 8), read as a pair: each reads another bead (`showBead(p)`, `gateTargets`) before writing the children or the pivot | tick | loop lock only | rows 8 and 12 | other | the writes are commutative closes, so the read only decides; listed so the grilling can rule whether "decided by another bead's read" needs a serializer. |

## 7. Which writes touch a bead other than the one the caller holds

| Row | Bead | Runs in | Held | Other writers | Class today |
|---|---|---|---|---|---|
| 3, 4 | a ready bead's `paused:foreign-hold` / `paused:profile` | tick | loop lock | the same causes' adds: rows 7, 9 (this loop), the TUI's run-now Admit (`tui/actions_io.go:204`); lifts: row 14 (foreign-hold) | commutative label remove |
| 5, 6 | a container's `paused:context` | tick | loop lock | not traced beyond this file | commutative, decided by a read |
| 7 | the candidate's `paused:profile`, before its claim | tick | loop lock | the TUI's run-now Admit, row 4 | commutative |
| 8 | a pivot | tick | loop lock | the sweep lead's own close (`loop/loop.go:812-813`); not traced further | commutative close decided by other beads' status |
| 12 | a swept Checkpoint's children, Drafts included | tick | loop lock | each child's own effort, its creator's Drafts publish (guarded by Dispatch's `retire`, ADR 0124 §1) | idempotent force close in one call |
| 20 | a new hold Errand on the container | tick | loop lock + land lock | Nami, Jinbe, the TUI run-now, through the same helper | find-or-file under the land lock |
| 21, 22 | a new Checkup; the target's `paused:checkup` | checkup | land lock | each other through the same helper; row 14's unlocked lift | find-or-file and fence under the land lock |
| 23 | each target's `paused:checkup` | checkup | land lock | row 21-22's fence (locked); row 14 (unlocked) | check-and-lift under the land lock |

Rows 1-2, 9-11, 14-19 and 24 write the bead the caller claims, holds or fenced (or its
Drafts); 13 writes the Checkup's own bead.

## 8. Row counts by class

| Class | Rows | Count |
|---|---|---|
| CAS-guarded single call | 1, 2 | 2 |
| single commutative or idempotent call (decided by a read: 3-6, 8, 10, 12, 14, 17-19) | 3-19 | 17 |
| already serialized: the land lock, inside the helper | 20, 21-22, 23 | 4 |
| names `UnderClaim`, on a claim the caller does not hold | 24 | 1 |
| pair listed for the grilling (no new write) | 25 | 1 |
| read-then-write naming no serializer | — | 0 |

By where it runs: the tick, rows 1, 3-8, 12, 20; the effort goroutine, 9-11; recover, 2,
14, 15, 24; brook's latch check, 16-19; the checkup verb and TUI, 13, 21-23.

## Open questions / gaps

- **Tick writes to beads the loop does not hold.** Rows 3-8 and 12 write ready, open or
  swept beads under the loop lock alone, and the loop lock serializes only against another
  loop (§1). No primary source says whether a single commutative label or close call decided
  by the tick's read needs a write class beyond ADR 0070 §3's.
- **Post-run writes after the claim is released.** Rows 9-11 run after `Dispatch` unclaimed
  (§1), under only the effort's hold (ADR 0154). `bd.UnderHold` exists (used at
  `dispatch/dispatch.go:341`); no primary source says these label adds should name it.
- **Recover's `UnderClaim` (row 24) names a claim recover does not hold**, and the bead may
  not be `in_progress` (a `paused:abandoned` open bead). Whether the fence (`paused:recovering`)
  should be its own Serializer is unanswered.
- **Row 2's `Mine()` guard** against the dead holder's assignee when recover runs as the human
  was not traced.
- **Row 14 lifts `paused:checkup` with no lock** while rows 22-23 set and lift it under the
  land lock. ADR 0438 accepts it as "a plain commutative label remove"; whether a recover lift
  can remove a fence a concurrent `FileCheckup` just set is accepted, not ruled out.
- **Row 19's hand-run path** (`mugicrew reconcile <latch>` with no `PublishEnv`) closes the
  latch directly under no claim; whether any caller does this in practice was not traced.
- **`ClearHolds` (Jinbe) and `dispatch.Dispatch`** run inside the tick or its effort goroutine
  but are not these packages' code; their writes are not in this table.
- **Not exercised.** I ran no seeded test and nothing against bd. Each row comes from reading
  the code path only.
