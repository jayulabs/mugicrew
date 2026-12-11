# How a land, its reconcile and a fallback Draft MR handle a failed Graph id read today

Status: Research (input to the Spec of "Reading the Bead Graph's identity stays fast and reliable at any history size", mc-9kmxj)
Date: 2026-12-08
Bead: mc-9kmxj.4

## Purpose

The Chart settled that a root read that still fails is an error classed
retryable: a Landing stays pending and a Draft MR is retried rather than failed.
This doc traces every caller of `git.GraphID` on the land, reconcile and
`luffy.OpenFallbackMR` paths on the code as of this branch (cut from `main` at
`a3a638d8`), records what a `GraphID` error does on each today, names the
existing "leave it pending, retry next tick" mechanisms, and names the seam where
a retryable class would be checked and the callers where a retry follows a side
effect. All paths are under `apps/mugicrew/`.

## 1. GraphID itself: what fails, and what is cached

- `git.GraphID` (`git/git.go:771-784`) returns the cached id, or calls
  `readGraphRoot`; a failed read returns the error and **caches nothing**, so the
  next call in the same process reads again. Only a success is cached
  (`graphCache.id = id`, `git/git.go:781`). "A failed read is an error, never an
  empty Graph: line" (`git/git.go:770`).
- `readGraphRoot` is wired by `bd`'s `init` (`bd/bd.go:73-74`, through
  `git.SetBdReads`, `git/git.go:762`). It runs
  `bd sql --csv "SELECT commit_hash FROM dolt_commit_ancestors WHERE parent_hash IS NULL"`
  (`bd/bd.go:83,89-99`). Two failure shapes:
  - the `bd` subprocess fails: `fmt.Errorf("bd: read Bead Graph root: %w", err)`
    wrapping `bd.run`'s `"bd <args>: %w: <stderr>"` around an `*exec.ExitError`
    (`bd/bd.go:64-69,92`);
  - not exactly one root row: a plain `fmt.Errorf("bd: returned %d Dolt root commits, want exactly 1: …")`
    (`bd/bd.go:95-96`).
- Neither shape carries a type or sentinel today; nothing downstream can tell a
  `GraphID` failure from any other error with `errors.Is`/`errors.As`.

## 2. Every GraphID caller

`grep -rn "GraphID(" apps/mugicrew --include=*.go | grep -v _test.go` lists
eight call sites:

| # | Caller | Site | Reached from |
|---|---|---|---|
| a | `Repo.landGitlabAt` | `git/git.go:1619` | gitlab Landing write leg (`PinnedGitlab`, `git/git.go:1603-1607`), `landGitlab` (`:1570-1577`), the rollback revert MR (`:1697`), and `jinbe.OpenApprovalMR` (fallback / AFK Approval MR) |
| b | `Repo.AssertMRDescription` | `git/git.go:1737` | pending gitlab Landing tick (`jinbe/jinbe.go:124-126,820`), revert MR tick (`jinbe/jinbe.go:2140`) |
| c | `Repo.foreignScan` | `git/git.go:1859` | `PreflightGitlab` at loop start (`main.go:991,1091`), `probe` verb (`probe_verb.go:288`) — not a land/reconcile path |
| d | `Repo.Compose` | `git/git.go:1970` | gated land under local/push (`jinbe/jinbe.go:1566`), `landPush` (`git/push.go:84`) |
| e | `Repo.RevertOnto` | `git/git.go:2482` | Rollback reconcile (`jinbe/jinbe.go:2071,2152`), `git/push.go:307` |
| f | `Repo.LandedBaseOn` (via `LandedBase`) | `git/git.go:3583` | only under gitlab/push (`readsGraph`, `git/git.go:3562`) and only once a trailer match exists (`:3578-3581`); reached from Landing reconcile, Checkpoint reconcile, `AnchorIfAbsent` under the land lock, Rollback reconcile |
| g | `Repo.LandedTrailers` | `git/git.go:3619` | `git/git.go:2385,2401` batch landed read — not on the paths below |
| h | `jinbe.stampDo` | `jinbe/jinbe.go:1271` | closed-MR arm of `mirrorMR` (`jinbe/jinbe.go:826`), `holdTrailerless` (`jinbe/jinbe.go:1245`) |

## 3. Land path: a Landing's reconcile

A Landing is AFK; `Jinbe.Run` routes it to `reconcileLanding`
(`jinbe/jinbe.go:64-80`). Under the loop it runs as a reconcile child process:
`dispatch.worktreeRun` → `reconcileInWorktree` (`dispatch/dispatch.go:486`) execs
`mugicrew reconcile <id>` (`dispatch/dispatch.go:646-664`), whose
`dispatch.Reconcile` records `reconcile.done` / `reconcile.failed`
(`dispatch/dispatch.go:619-639`). The parent sees only the child's exit, records
`effort.ended` / `effort.failed` (`dispatch/dispatch.go:262-270`), and the loop's
`countFailure` adds one (`loop/loop.go:1163-1184`); at `PauseAfter = 3`
(`loop/loop.go:1142`) it writes `paused:failing` (`loop/loop.go:1182`,
ADR 0078 (mugicrew-failure-pause) §2). That label never clears itself
(ADR 0078 §3).

So today any `GraphID` error on a Landing: the Landing stays **open** (nothing
closes it, `landed` returns the error unchanged, `jinbe/jinbe.go:1510-1527`; the
glossary's "any error other than conflict or pending … leaves it open and the
effort fails", `GLOSSARY.md` Landing mechanics), logs `reconcile.failed` (child)
and `effort.failed` (parent), and three in a row pause it `paused:failing`.
Between ticks it is paced by `LandingPoll` (`loop/loop.go:1022-1044`).

Per site on this path:

- **(f) `lg.landedBase` at the top** (`jinbe/jinbe.go:582`): a GraphID error is
  neither nil nor `*ForeignLanding`, so it falls through the `if/else if` and the
  reconcile goes on (`jinbe/jinbe.go:582-586`) — it is *not* returned here. It is
  read again inside the land lock by `AnchorIfAbsent` (`git/git.go:3339-3346`),
  where an error other than `ErrNotLanded` is returned without running the write
  leg. On the merged-MR arm (`jinbe/jinbe.go:783-790`) a non-`ErrNotLanded` error
  is returned ("a failed read says nothing about the trailer"). No side effect
  precedes any of these reads beyond the tick's fetch.
- **(a) gitlab write leg** `landGitlabAt` (`git/git.go:1613-1622`): GraphID is
  read after `ForgeProject` and before `ls-remote`, the force-push, and any MR
  create/reuse. A failure returns before any Forge write; the Landing records no
  `MR:` line and the next tick re-runs the whole write leg.
  `eventlog.RecordLand(... err ...)` logs `land.failed` first
  (`jinbe/jinbe.go:673-675`).
- **(b) pending tick** `AssertMRDescription` (`jinbe/jinbe.go:820`): reached only
  on an opened MR, after `forgeReviewArm`, `closeOutArm`, `conflictArm`,
  `recordMRStatus`, `recordMRFactsOnWatches` and the pipeline checks
  (`jinbe/jinbe.go:796-818`) have run and may have written. GraphID is read
  before the Forge PUT (`git/git.go:1733-1741`). The Landing is already pending
  (`MR:` recorded); the error just fails this tick.
- **(h) closed-MR arm** `stampDo` (`jinbe/jinbe.go:826`): GraphID is read before
  `holdClosedMR` files the Errand and before the Landing closes
  `obsolete: merge request closed` (`jinbe/jinbe.go:826-838`); a failure writes
  nothing. Same in `holdTrailerless` (`jinbe/jinbe.go:1245`), which only reads
  (`postLandClashes`) before it.
- **(d) local/push gated land** `Compose` (`jinbe/jinbe.go:1566-1570`): GraphID
  is read *after* `mainClean`, `ResolveProbeBase`, the detach at the pin, the
  rebase onto base and the soft reset (`git/git.go:1941-1973`), all in the
  land tree (the reconcile worktree for a Workspace land, `<tree>/<dir>` for a
  nested one, `jinbe/jinbe.go:1466-1494`); no ref moves, mainline is untouched
  (`git/git.go:1928-1931`). The error is logged `land.failed` and returned
  through `landed`'s default arm (`jinbe/jinbe.go:1568-1570`), ending the tick's
  `gatedLand` loop; the next tick gets a fresh tree. The same holds for
  `landPush` (`git/push.go:79-90`).

## 4. Reconcile path: Checkpoint and Rollback

- **Checkpoint**: `reconcileCheckpoint` calls `contexts.Landed(cp, …, landedBase)`
  first (`jinbe/jinbe.go:230-236`); an error other than `*ForeignLanding` is
  returned, so the Checkpoint's reconcile fails (`reconcile.failed` →
  `effort.failed` → `paused:failing` after 3) before any spawn.
- **Rollback**: `reconcileRollbackOnce` reads `lg.landedBase` (`jinbe/jinbe.go:1970,2033,2113`)
  and `lg.revertOnto` (`jinbe/jinbe.go:2071,2152`). In `RevertOnto` GraphID is
  read after `git merge-tree --write-tree` builds the tree (`git/git.go:2420-2421`)
  and before `git commit-tree` creates the commit (`git/git.go:2423-2424`); no
  ref moves (`git/git.go:2471-2492`). `reconcileRollback` passes the error through
  `holdNoAnswerWith`, the `*git.PushRefused` hold and `holdRateLimited`
  (`jinbe/jinbe.go:1892-1908`); a GraphID error matches none, so it is returned
  and counts toward `paused:failing`.

## 5. Fallback Draft MR: `luffy.OpenFallbackMR`

- `OpenFallbackMR` (`luffy/luffy.go:356-386`) runs on the clean exit of a gitlab
  `auto-approve:failed` Approval's HITL session: `session.HitlRun` →
  `PublishDrafts` → `sessionPlan`'s `KindApproval` arm (`session/hitlrun.go:81-91,137-138,342`).
  It calls `ApprovalMR.Open` = `jinbe.OpenApprovalMR` (`main.go:103`), which calls
  `lg.land(branch, trailer, pinnedGitlab(...))` (`jinbe/jinbe.go:1366`) → `AnchorIfAbsent`
  (f under the land lock) → `landGitlabAt` (a). Before that it only reads
  (`bd.Show`, `LandStrategyName`, `ParseCommit`, `checkPacket`, `legsFor`,
  `JiraKeyOf`, `jinbe/jinbe.go:1348-1365`). So a GraphID error occurs before the
  push, MR create, MR Watch spawn and `MR:`/`MR link:` write
  (`jinbe/jinbe.go:1366-1388`).
- What it does today: `OpenFallbackMR` wraps it
  (`"luffy.OpenFallbackMR: approval %s: open MR: %w"`, `luffy/luffy.go:382-383`);
  `PublishDrafts` records `draft.failed` (`session/hitlrun.go:91`,
  `eventlog/eventlog.go:288`); `HitlRun` skips `settle`, records `hitl.failed`
  and exits non-zero, keeping the pane, worktree and Drafts "for a resume (which
  publishes on its own clean exit) or a drop" (`session/hitlrun.go:339-347,389-396`).
  **There is no automatic retry**: only a human resume re-runs the publish.
- The AFK twin: `luffy.runApproval` calls `ApprovalMR.Open` directly
  (`luffy/luffy.go:466-470`, and `reapprove`, `luffy/reapproval.go:99`). A
  GraphID error there fails the effort, and the loop's `countFailure` treats an
  Approval specially: at 3 consecutive failures it adds the sticky
  `auto-approve:failed` label instead of `paused:failing` (`loop/loop.go:1170-1180`),
  i.e. a run of transient GraphID failures hands the Approval to the human's
  fallback HITL session. In `reapprove`, `appendHistory` writes before
  `ApprovalMR.Open` (`luffy/reapproval.go:84-98`), but it is idempotent on
  re-dispatch ("a re-dispatch after a crash writes it once",
  `luffy/reapproval.go:106-110`).

## 6. Existing "stay pending, retry next tick" mechanisms

Two exist, both on `reconcileLanding` and both in the reconcile child:

- `holdNoAnswer` / `holdNoAnswerWith` (`jinbe/jinbe.go:409-474`, ADR 0456
  (mugicrew-push-is-a-third-land-strategy…) §2): a `*git.RemoteNoAnswer` or
  `*git.PushUnknown` under push "leaves the Landing open and returns nil, so it
  retries every tick and never feeds the failing pause"; it logs one
  `land.no_answer` per wait, deduped by a `No answer:` body line.
- `holdRateLimited` / `holdRateLimitedWith` (`jinbe/jinbe.go:476-504`, ADR 0185 §8):
  `forge.ErrRateLimited` (`errors.Is`) is logged once (`Rate limited:` line) and
  swallowed; `reconcileLandingOnce` also skips `RecordLand` for it
  (`jinbe/jinbe.go:673`).

Both classify on a typed/sentinel error and return nil, so the child exits 0,
`effort.ended` resets the count (`loop/loop.go:1167`), and the paced Landing is
due again after `LandingPoll`. The `Landing` glossary entry already names
"pending" as "an unmerged Merge Request, or a push land whose remote gave no
answer" (`GLOSSARY.md` Landing).

`reconcileRollback` reuses both, plus a push-refused hold
(`jinbe/jinbe.go:1892-1908`). No such mechanism exists for
`PublishDrafts`/`OpenFallbackMR`, for `runApproval`, or for
`reconcileCheckpoint`.

## 7. Seams for a retryable class

1. **Error class at the source.** `bd.readGraphRoot` (`bd/bd.go:89-99`) or
   `git.GraphID` (`git/git.go:773-784`) is the one place to wrap a failed read in
   a typed/sentinel error; every caller returns the error unwrapped or `%w`-wrapped
   (`git/git.go:1619-1622,1737-1740,1970-1973,2482-2485,3583-3586`,
   `jinbe/jinbe.go:1271-1274`, `luffy/luffy.go:382-383`), so `errors.Is` would
   survive to every seam below.
2. **Landing: `reconcileLanding`** (`jinbe/jinbe.go:409-415`), beside
   `holdNoAnswer` and `holdRateLimitedWith`. It must be checked **in the child**:
   the parent sees only the exit status (`dispatch/dispatch.go:486`), so a
   classification in `countFailure` cannot see the type. `reconcileLandingOnce`'s
   `RecordLand` guard (`jinbe/jinbe.go:673`) is the analogous place to skip
   `land.failed` per tick. `landed`'s default arm (`jinbe/jinbe.go:1523-1524`)
   already leaves the Landing open, so no close needs changing.
3. **Fallback Draft MR: `sessionPlan`'s `KindApproval` arm / `PublishDrafts`**
   (`session/hitlrun.go:137-138,81-91`). Today an error there fails the HITL
   session (§5); "retried rather than failed" needs either a hold there that lets
   the publish succeed and leaves the Approval for a later MR open, or a
   loop-side retrier — none exists. `OpenApprovalMR`'s idempotence ("a re-run
   reuses the same MR and the same MR: line", `jinbe/jinbe.go:1347`) is what makes
   a later retry safe.
4. **AFK Approval: `countFailure`'s Approval arm** (`loop/loop.go:1170-1180`) —
   but again only via a child-side classification, since the loop sees an
   `effort.failed` without the type.

## 8. Callers where a retry follows a side effect

- **(d) `Compose`**: GraphID is read after detach, rebase and soft reset in the
  land tree (`git/git.go:1960-1973`). A retry *within the same tick* (e.g. an
  in-process re-read loop wrapped around `Compose`, or `gatedLand`'s attempt loop
  `continue`-ing on it) would start from a soft-reset tree; `gatedLand` only resets
  the tree after a command gate ran (`jinbe/jinbe.go:1554-1560`). Across ticks it
  is safe (fresh tree). Reading GraphID before the detach would remove the hazard.
- **(b) pending tick**: the opened-MR arms (`jinbe/jinbe.go:796-818`) run their
  writes before `AssertMRDescription`; a retry repeats them. Their idempotence
  was not verified here (see gaps).
- **(e) `RevertOnto`**: read after the tree object is built, before the commit;
  only loose objects precede it — safe.
- **(a), (f), (h)**: no write precedes the read on these paths (§3, §5) — safe.

## Open questions / gaps

- Whether `forgeReviewArm`, `closeOutArm`, `conflictArm`, `recordMRStatus` and
  `recordMRFactsOnWatches` (`jinbe/jinbe.go:796-806`) are idempotent on a repeat
  tick was not traced; a retryable hold on the pending tick relies on it.
- Whether a second `Compose` in a tree left soft-reset by a failed one would
  fail at the detach was inferred from the order of operations, not run.
- Which bd/Dolt failures should count as retryable (a busy SQL server, a missing
  DB, a non-1 root count) is not decided by any source; `readGraphRoot`'s two
  shapes (§1) are the only distinctions today. A "want exactly 1" root count is
  plausibly not transient.
- No ADR or Spec section names what a held fallback Draft MR looks like on the
  Approval (a body marker like `No answer:` / `Rate limited:`, or none).
- `paused:failing` on a Landing never clears itself (ADR 0078 §3); a retryable
  class keeps a Landing off it, but a Landing already paused by past GraphID
  failures still needs a run-now or human lift.
