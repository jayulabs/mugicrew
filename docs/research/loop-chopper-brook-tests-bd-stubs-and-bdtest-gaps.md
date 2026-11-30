# The loop, chopper and brook tests: which reach bd, through which rig, and what bdtest lacks to seed them

Status: Research (input to the Spec of Chart "loop, chopper and brook reach bd only through bd.Core, their tests seeding a bdtest graph", mc-5bg93.43)
Date: 2026-11-29
Bead: mc-5bg93.43.4

## Purpose

The Chart moves loop, chopper and brook onto the rig the root and session already use.
Their bd re-export vars go, their tests seed a per-test `bdtest` fake, and `TestMain`
installs the sealed floor and the shared bd fence of ADR 0461
(`docs/adr/0461-mugicrew-root-tests-run-on-a-sealed-floor-behind-a-shared-bd-fence.md`).
This doc answers these questions for each package:

- which tests reach bd at runtime, and through what: a stub, a `bdtest` fake, loop
  `TestMain`'s bd PATH strip, or the live graph;
- which tests assert a call order across a bd seam and a non-bd seam;
- which tests re-exec the test binary;
- what fails or leaks once `TestMain` installs the floor and fence;
- what bdtest lacks.

It also sizes loop's `stubLoopReads` against tui's `stubActions` and estimates the
Checkpoint's diff against phase 3's ceiling (a0d9eb7e, roughly +4k / −3.3k). The shape
follows `docs/research/session-tests-bd-stubs-and-bdtest-gaps.md`.

Method, all on this tree at `ef6c4b5c` (`go version go1.26.7 linux/amd64`,
`bd version 1.3.0 (dev)`, `CGO_ENABLED=0`). Paths are relative to `apps/mugicrew/`. The
tools were throwaway and lived in `/tmp/lcbscan`. Nothing but this doc is committed.

- **Static scan.** A `go/ast` pass over each package's `*.go`. It lists every
  package-level var in a non-test file whose initializer names a `bd.X` value. For each
  `Test*` func it follows same-package test helpers to the vars they assign, counting
  both `x = …` and `&x`. The `&x` form covers chopper's generic `set(t, &x, v)`
  (`chopper/recover_test.go:55`).
- **Runtime probe.** A `go test -overlay` build. Every production use of those vars
  became `probeSeam("x", line, x)`: 26 uses in loop, 11 in chopper and 8 in brook.
  `probeSeam` logs whether the value is one of three things:
  - the binding the var held at package init ("prod");
  - the value loop's `TestMain` installed ("testmain"), snapshotted just before `m.Run`;
  - anything else ("stub").
  A "prod" read is a read of the var, which may be a call or a pass by value.
  The same overlay logs three more things, each line carrying the calling chain and
  the installed Core's type:
  - every bd CLI exec attempt at `bd/bd.go:29` (`runIn`) and `bd/draft.go:47`
    (`runBatchOnce`), before the seal check;
  - every call the fake logs at `bd/bdtest/bdtest.go:142` (`enter`).
  Each test ran alone (`-test.run '^Name$'`) from its package directory. A `bd` was first
  on `PATH` that logs argv, cwd and `BEADS_DIR` and exits 1. Loop's own `TestMain` strip
  removes that shim's directory, so in loop the exec log is the only witness.
- **Floor run.** A second overlay installed the root's shape (`main_test.go:1177-1191`):
  `bd.PinActor(bdtest.Actor)`, `bdtest.FenceBd(pkg)`, `bd.Use(bdtest.Floor())`, then
  `m.Run()` and `bdtest.LeakVerdict`. In loop this replaced only the PATH strip
  (`loop/loop_test.go:273-280`) and kept every other line of `TestMain`. Chopper and brook,
  which have no `TestMain`, got a new one. Every test ran again, one process each, then
  once as a whole package (§6.1).
- **Sealed-CLI probe.** A throwaway loop test called each bd function the three packages
  bind once on a seeded `bdtest.New` graph and once on the floor. It also called
  `dispatch.Claim`, loop's `claimBead` (§6.2).
- **Dispatch probe.** A third overlay wrapped loop's non-bd seams `runEffort`,
  `claimBead` and `foreignHeld` (`loop/loop.go:1290,1296`) in the same way (§5.2).

## 1. The bd seams, and what `TestMain` does with them

| package | `Test*` funcs | test files | lines of `Test*` funcs | `TestMain` |
|---|---|---|---|---|
| loop | 174 (175 with `TestMain`, the bead's count) | 7 | 4,391 (5,866 in the files) | `loop/loop_test.go:246-282` |
| chopper | 42 | 5 | 1,000 (1,402) | none |
| brook | 19 | 1 | 325 (513) | none |

**Loop's `TestMain`** stubs seven bd seams for every test (`loop/loop_test.go:260-270`):
`pausedBeads`, `showBead` (an id-only bead), `listChildren`, `effortRefsAcross`,
`splitBlockers`, `openBeads` and `refuseLegacyTasks`. It also stubs non-bd reads:
`ReadAutoApprove`, `git.LandStrategyName`, `headOf`, `landedBase` and `backupSync`
(`:247-272`). It then drops from `PATH` every directory holding an entry named `bd`
(`:273-280`). It installs no Core, pins no actor, puts no fence up and enters no scratch
repo. **Chopper and brook have no `TestMain`**: any bd exec in them runs with the
devShell's `PATH` and `BEADS_DIR`.

The scan finds **34 seams** bound to bd. Three more vars name only `bd.Paused*`/`bd.Unmet*`
constants and are no seams: `retryable` (`loop/verdict.go:138`), `liftable`
(`chopper/recover.go:236`) and `unmetCase` (`brook/brook.go:248`). `newLiveView`
(`loop/view.go:63`) is a View adapter. It names only the `bd.Bead` type, and its reads
come from `listChildren` and `splitBlockers`.

| package | file | seams |
|---|---|---|
| loop | `loop/loop.go:1284-1297` | `readyBeads` (`bd.Ready`), `inProgressBeads` (`bd.InProgress`), `pausedBeads` (`bd.PausedList`), `showBead` (`bd.Show`), `openBeads` (`bd.OpenList`), `forceCloseBeads` (`bd.ForceCloseAll`), `gateTargets` (`bd.GateTargets`), `closeBead` (`bd.Close`), `pauseBead` (`bd.Pause`), `unpauseBead` (`bd.Unpause`), `markBead` (`bd.AddLabel`), `liveAFK` (`LiveAFK(bd.ListAll, liveness.Alive)`) |
| loop | `loop/loop.go:1377,1386,1520` | `refuseLegacyTasks` (`bd.RefuseLegacyTasks`), `effortRefsAcross` (`bd.EffortRefsAcross`), `reapBeads` (`bd.ListByID`) |
| loop | `loop/view.go:16,19` | `listChildren` (`bd.ListChildren`), `splitBlockers` (`bd.SplitBlockers`) |
| chopper | `chopper/recover.go:491-546` | `show` (`bd.Show`), `graphDir` (`bd.GraphDir`), `openCheckupOn` (`bd.OpenCheckupOn`), `drafts` (a literal over `bd.Drafts`), `pause` (`bd.Pause`), `unpause` (`bd.Unpause`), `deleteDrafts` (a literal over `bd.DeleteDrafts(creator, bd.UnderClaim(creator))`), `unclaim` (`bd.Unclaim`) |
| chopper | `chopper/list.go:213-216` | `inProgress` (`bd.InProgress`), `pausedList` (`bd.PausedList`) |
| brook | `brook/brook.go:31-38` | `showBead` (`bd.Show`), `closeBead` (`bd.Close`), `pauseBead` (`bd.Pause`), `unpauseBead` (`bd.Unpause`), `addLabel` (`bd.AddLabel`), `removeLabel` (`bd.RemoveLabel`), `hasOpenBlocked` (`bd.OpenBlocked`) |

Some production code reaches the Core directly, with no seam:

- `bd.HoldForeign` (`loop/loop.go:1004`, `bd/bd.go:1160-1180`) reads through the Core and
  takes the land lock.
- Chopper's `FileCheckup` and `CloseCheckup` run under `bd.WithLandLock`
  (`chopper/checkup.go:108,168`). Their bd calls are fields of the `CheckupFiling` and
  `CheckupClosing` structs, not package vars (`chopper/checkup_test.go:160-167`).

The other direct `bd.X` calls are pure helpers over a bead or a list: `bd.PausedBy`,
`bd.PausedCauses`, `bd.PausedAncestor` (over a passed `lookup`), `bd.DrainBlockersOver`,
`bd.RepoStampOf`, `bd.IDs`, `bd.ContextOf`, `bd.IsMember`, `bd.EffectivePriority`,
`bd.AwaitingUndraft` and `bd.UnmetLabel(s)`.

Per seam. The first column is static: tests that reach an assignment. The next three
are runtime: tests whose production code read the seam as a per-test stub, as `TestMain`'s
stub, or at its own binding. The last column is §6.2's verdict on the binding.

| package | seam | tests reaching an assignment | read as a stub | read as `TestMain`'s stub | read at its binding | under `bdtest` today |
|---|---|---|---|---|---|---|
| loop | `readyBeads` | 78 | 76 | — | 1 (exec'd, §2) | core |
| loop | `inProgressBeads` | 77 | 76 | — | 0 | core |
| loop | `pauseBead` | 74 | 40 | — | 8 (passed by value, never called) | core |
| loop | `openBeads` | 15 | 15 | 60 | 0 | core |
| loop | `pausedBeads` | 1 | 1 | 75 | 0 | core |
| loop | `effortRefsAcross` | 1 | 0 | 83 | 0 | core (a git read, `bd/succession.go:1268-1276`; no bd) |
| loop | `refuseLegacyTasks` | 1 | 1 | 54 | 0 | **sealed** (`bd list --label kind:task`, §6.2) |
| loop | `showBead` | 11 | 5 | 37 | 0 | core |
| loop | `liveAFK` | 1 | 1 | — | 39 (passed by value, never called) | core |
| loop | `listChildren` | 9 | 9 | 0 | 0 | core |
| loop | `unpauseBead` | 7 | 6 | — | 0 | core |
| loop | `splitBlockers` | 1 | 1 | 4 | 0 | core |
| loop | `forceCloseBeads`, `gateTargets` | 9 | 3 | — | 0 | core |
| loop | `markBead` | 2 | 2 | — | 0 | core |
| loop | `closeBead`, `reapBeads` | 9, 1 | 1 | — | 0 | core |
| chopper | `show` | 29 | 29 | — | 0 | core |
| chopper | `drafts` | 29 | 28 | — | 0 | core |
| chopper | `pause` | 28 | 18 | — | 0 | core |
| chopper | `unpause` | 28 | 17 | — | 0 | core |
| chopper | `unclaim` | 28 | 15 | — | 0 | core |
| chopper | `deleteDrafts` | 28 | 4 | — | 0 | core (the fake needs the creator claimed) |
| chopper | `graphDir` | 3 | 3 | — | 0 | **sealed** (`bd where --json`, §6.2) |
| chopper | `inProgress`, `pausedList` | 3 | 3 | — | 0 | core |
| chopper | `openCheckupOn` | 2 | 2 | — | 0 | core |
| brook | `showBead`, `hasOpenBlocked` | 11 | 11 | — | 0 | core |
| brook | `pauseBead` | 5 | 2 | — | **1 (TestMRLatch: called, live graph, §2)** | core |
| brook | `addLabel`, `removeLabel`, `unpauseBead` | 5 | 2 | — | 0 | core |
| brook | `closeBead` | 11 | 1 | — | 0 | core |

The "passed by value" reads are `pauseBead` handed to `dispatch.Admit`,
`dispatch.Abandon` and `l.tally` (`loop/loop.go:452,1030,1102,1132`), and `liveAFK`
handed to `dispatch`. The exec log shows none of them called bd at its binding: no test
but the three of §2 logged an exec.

## 2. How many tests reach bd, and through what

| group | loop | chopper | brook |
|---|---|---|---|
| reach a bd seam, a bd Core call or a bd exec | **107** (2,713 lines of `Test*` funcs) | **34** (818) | **11** (187) |
| of those, through a stub a test or helper installed | 103 (2,648) | 31 (767) | 11 (187) |
| through a `TestMain` stub | 90 (2 through nothing else) | — | — |
| on a `bdtest` fake already | 2 | 3 | 0 |
| exec the bd CLI in process | 2 | 0 | **1** |
| of those, reaching a real bd (the shim) | 0 | 0 | **1** |
| only in a re-exec'd child | 0 | 0 | 0 |
| reach none of the above | 67 | 8 | 8 |

A test can sit in several rows.

- **Already on a fake.**
  - Loop has two: `TestCandidatesSkipForeignLandedContainer` and
    `TestCandidatesForeignHoldErrandErrorFailsTick`. Both seed through `foreignHoldGraph`,
    which `git init`s a temp dir, enters it and calls `bdtest.New`
    (`loop/loop_test.go:2565-2575`). The probe logged their `Edges` calls from
    `bd.OpenErrandWithKey` under `HoldForeign`.
  - Chopper has three: `TestFileCheckupFindsUnderTheLandLock`,
    `TestFileCheckupCreatesUnderTheLandToken` and `TestCloseCheckupChecksUnderTheLandLock`
    (`chopper/checkup_test.go:227-272`). Each first takes `gittest.InScratchRepo(t)`.
- **The loop PATH strip is never what stops a bd exec.** Two loop tests exec bd in
  process, both with `BEADS_DIR` set to the live graph. Pinned probe lines:

  ```
  EXEC ready -n 0 --json cwd= BEADS_DIR=<repo>/.beads	core=bd.cli sealed=false	bd.runIn < … < bd.Ready < loop.(*Loop).tick < loop.(*Loop).poll
  EXEC create --dry-run --json --title actor probe --type chore cwd= BEADS_DIR=…/.beads	core=bd.cli sealed=false	bd.runIn < … < bd.readActor < …
  EXEC update mc-r --if-status open --status in_progress --assignee <actor> cwd= BEADS_DIR=…/.beads	core=bd.cli sealed=false	bd.runIn < … < bd.cli.Claim < bd.Claim < dispatch.Claim < loop.(*Loop).dispatch
  ```

  The tests are `TestTickFailureIsAnEvent` (`loop/loop_test.go:802-809`), with
  `readyBeads` at its binding, and `TestClaimFailureIsAnEvent` (`:829-838`), with
  `claimBead` at its binding (§5.2). Each calls `noBD(t)` first, which sets `PATH` to an
  empty temp dir (`:799`). So both fail to exec whatever the strip did, and their subject
  is that failure. No other loop test logged an exec. On this tree **no loop test relies
  on the strip alone**; it is a backstop.
- **Brook writes to the live graph today.** `TestMRLatch` (`brook/brook_test.go:275-325`)
  logged nine `bd update` execs, one per subtest. The shim shows them reaching real bd with
  the devShell's graph:

  ```
  update ws-l --add-label paused:unmet	cwd=…/apps/mugicrew/brook	BEADS_DIR=<repo>/.beads
  ```

  (nine identical lines), with the chain
  `bd.cli.AddLabels < bd.Pause < brook.pauseUnmet < brook.checkMR < brook.checkLatch < brook.Brook.Run < brook.latchRun < brook.mrRun`.
  The cause is in the helper:
  - `mrRun` first calls `latchRun(t, mrWatches, …)` "to install the bd fakes"
    (`brook/brook_test.go:254`). `latchRun` also *runs* `Brook{}.Run` (`:183`) over the MR
    body.
  - At that point `pauseBead` is still `bd.Pause` and `readMR` is still `forge.GetMR`
    (`forge/forge.go:304-305`). `mrRun` stubs both only afterwards (`:255-273`).
  - The MR read leads `checkMR` to `pauseUnmet` (`brook/brook.go:273-274`), and that writes
    `paused:unmet` on `ws-l` through real bd.

  The write fails because the live graph has no `ws-l`, and `latchRun`'s result is
  discarded, so the test passes. Each subtest takes about a second (pinned
  `go test -v -run 'TestMRLatch$'`: `TestMRLatch (9.65s)`, subtests 0.97–1.21 s), which is
  the production `forge.GetMR` read. `drRun` calls `latchRun` with the Jira body
  (`brook/brook_test.go:385`), which `latchRun` stubs fully, so it reaches neither.
- **Chopper reaches no bd at its binding.** The probe logged no exec, and the shim logged
  nothing. Its tests set `BEADS_DIR` to a temp dir or empty
  (`chopper/recover_test.go:63-67`, `chopper/list_test.go:23`) and stub `graphDir`
  wherever it is empty (`chopper/recover_test.go:579,620`, `chopper/list_test.go:191`).

### 2.1 Per file

| file | tests | reach bd | via a per-test stub | via a `TestMain` stub | a seam read at its binding | on a `bdtest` fake | exec bd in process | real bd (shim) |
|---|---|---|---|---|---|---|---|---|
| loop/loop_test.go | 121 | 88 | 84 | 71 | 43 | 2 | 2 | 0 |
| loop/upgrade_test.go | 15 | 15 | 15 | 15 | 0 | 0 | 0 | 0 |
| loop/swap_test.go | 5 | 3 | 3 | 3 | 2 | 0 | 0 | 0 |
| loop/view_test.go | 1 | 1 | 1 | 1 | 0 | 0 | 0 | 0 |
| loop/config_test.go, orphans_test.go, verdict_test.go | 32 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| chopper/recover_test.go | 27 | 25 | 25 | — | 0 | 0 | 0 | 0 |
| chopper/checkup_test.go | 9 | 4 | 1 | — | 0 | 3 | 0 | 0 |
| chopper/list_test.go | 3 | 3 | 3 | — | 0 | 0 | 0 | 0 |
| chopper/checkup_recover_test.go | 2 | 2 | 2 | — | 0 | 0 | 0 | 0 |
| chopper/lifts_test.go | 1 | 0 | 0 | — | 0 | 0 | 0 | 0 |
| brook/brook_test.go | 19 | 11 | 11 | — | 1 | 0 | 1 | 1 |

Three loop tests reach a seam assignment statically but read no seam at runtime.

## 3. The shared helpers, and `stubLoopReads` against `stubActions`

Static reach through same-package helper calls:

| helper | tests reaching it (files) | bd seams it stubs | non-bd seams it sets in the same helper |
|---|---|---|---|
| `blockingLoop` (`loop/loop_test.go:859-892`) | 55 (`loop_test`, `swap_test`, `upgrade_test`) | `readyBeads` (the bead on the first tick only, counting ticks), `inProgressBeads`, `pauseBead` (a no-op, "never reaches a live bd") | `git.RepoRoot`, `claimBead`, `runEffort` (blocks on `release`) |
| `idle` (`:1559-1562`) | 31 (3) | `readyBeads` → nil | — |
| `holdLoop` (`:1132-1150`) | 12 (1) | `pauseBead`, logged into `pauses` | `claimBead`, `runEffort` |
| `firstPoll` (`:1580-1589`) | 12 (`swap_test`, `upgrade_test`) | wraps `readyBeads` to close a channel on the first call | — |
| `stubStragglers` (`:1936-1947`) | 9 (1) | `readyBeads`, `inProgressBeads`, `openBeads`, and saves `showBead`, `forceCloseBeads`, `gateTargets`, `closeBead` for the test to set | `claimBead` (saved) |
| `stubLoopReads` (`:156-164`) | 8 (`loop_test`, `view_test`) | `listChildren` (one closed Build per container) | `landedBase` (`git.ErrNotLanded`) |
| `holdTick` (`:3781-3809`) | 2 (1) | `readyBeads`, `inProgressBeads`, `openBeads`, `pauseBead` | `claimBead`, `ClearHolds`, `now` |
| chopper `stub` (`chopper/recover_test.go:61-131`) | 27 (`recover_test`, `checkup_test`, `checkup_recover_test`) | `show`, `drafts`, `pause`, `unpause`, `deleteDrafts`, `unclaim`, **logged into `w.calls`** | `holderAcross`, `abortRebase`, `dirtyFiles`, `sessions`, `probe`, `inTree`, `loopState`, `lineage`, `dropTree`; `abort rebase`, `probe`, `lock` and `drop` are **logged into the same `w.calls`** |
| chopper `stubCheckup` (`chopper/checkup_recover_test.go`) | 1 | `openCheckupOn` | — |
| brook `latchRun` (`brook/brook_test.go:172-185`) | 11 (1) | `showBead`, `hasOpenBlocked`, `closeBead` (logged into `direct`) | `jiraSite`, `readJira`; **also runs `Brook.Run` (§2)** |
| brook `drRun` (`:383-…`), `mrRun` (`:252-273`) | 3 and 1 | `pauseBead`, `unpauseBead`, `addLabel`, `removeLabel`, `showBead`, all logged into `writes` | `readMR`, `landedCommit`, `readDeployed`, `containsCommit` (into a separate `f.reads`) |

**`stubLoopReads` is small next to `stubActions`.** It is 9 lines. It stubs one bd seam
and one git seam, and 8 tests in 2 files reach it. tui's `stubActions` reached 420 tests in 66
files (`docs/research/tui-tests-bd-stubs-and-bdtest-gaps.md:187`).

Loop's widest bd rig is not `stubLoopReads` but `TestMain` itself: 7 bd seams under 90
tests. `blockingLoop` comes next, at 55 tests in 3 files. Neither nears `stubActions`.
Of `TestMain`'s seven stubs, four answer what the floor answers: `pausedBeads`,
`listChildren`, `splitBlockers` and `openBeads` return empty, and so do the floor's
`List` and `Edges` (`bd/bdtest/floor.go:25,27`). The other three differ:

- `showBead` answers `Bead{ID: id}`, where the floor's `Show` returns not-found
  (`bd/bdtest/floor.go:24`);
- `refuseLegacyTasks` is sealed on the floor (§6.2);
- `effortRefsAcross` is a git read of the cwd repo, here the checkout
  (`bd/succession.go:1275-1276`), which no Core installs or seals.

## 4. Which tests' bd half is joined to another seam

- **Loop** mostly keeps separate lists per seam:
  - `pauses` (`holdLoop`), `acts` (`TestPauseContexts*`), `lifted` (`TestAutoClear*`),
    `closed` (`TestTickRetires…`) and `held` hold bd writes only;
  - `claimed`, `looked`, `probes`, `dels` and `ran` hold non-bd calls only.

  The cross-seam facts are expressed three other ways:
  - **A stub that reads another log when it is called.** `TestSecondStopForces`
    (`loop/loop_test.go:1018-1041`) records each pause with the event names seen so far
    and wants `mc-r abandoned after [loop.draining]`. That is the shape of ADR 0441
    item 5 already.
  - **A non-bd stub that fails the test if reached.** In
    `TestUnrunnableProfilePausesBeforeClaim` (`:1458-1477`), `claimBead` and `runEffort`
    call `t.Error`. The pause list plus "no claim" carries the order.
  - **A bd stub that drives the test's timing.** See §6.4: `blockingLoop`'s tick
    counter, `firstPoll`'s channel, `TestBuildInFlightKeepsDispatchingAndStopCancelsIt`'s
    `readyBeads` gated on `inBuild` (`:1758-1767`), and `TestForceWithFailedPause`'s
    hanging pause (`:1055-1090`).
- **Chopper's `stub`** joins the two halves in one list. `w.calls` interleaves
  `lock`, `probe`, `abort rebase …` and `drop …` with `pause recovering`,
  `unpause …`, `delete drafts` and `unclaim` (`chopper/recover_test.go:68-131`).
- **Brook** keeps `writes` (bd) apart from `f.reads` (forge).

## 5. Call order, and the tests that re-exec

### 5.1 Tests that assert a recorded call list

A regex shortlist (`slices.Equal`, `reflect.DeepEqual`, `strings.Join` in the three
packages' tests, 103 sites), read by hand, sorts the bd-reaching tests so:

| how the list is read | tests |
|---|---|
| **order across a bd write and a git, looplock, liveness or session seam** | 8 chopper tests: `TestRecoverRepairsInOrder` (`chopper/recover_test.go:219-221`, `lock, probe, pause recovering, lock, probe, drop /tmp/mugicrew-wt-1/wt, delete drafts, unclaim, unpause abandoned, unpause foreign-hold, unpause recovering`), `TestRecoverSkipsAbsentLeftovers` (`:261`), `TestRecoverFailedStepRollsForward` (`:296`), `TestRecoverRecheckRefusalLeavesFence` (`:323`), `TestRecoverHITLBySession` (`:466-471`), `TestRecoverAbortsAStoppedRebase` (`:489-491`, `… abort rebase …, drop …, unclaim …`), `TestRecoverDirtyAfterRebaseAbort` (`:519`), `TestRecoverStrandedInitiative` (`:764-765`) |
| a mixed list asserted to hold **no bd write** | chopper `TestRecoverDirtyTree` (`:361`), `TestAssess` (`:536`), `TestRecoverHITLBySession`'s first half (`:458`), each `[lock probe]`; `TestRecoverNothingToRecover` (`:245`) and `TestRecoverLeavesARemnantsDrafts` (`:802`), `len(w.calls) == 0`; `TestRecoverCheckupFence` (`chopper/checkup_recover_test.go:40`), last call `probe` |
| order across a bd write and an event | loop `TestSecondStopForces` (`loop/loop_test.go:1038`) |
| **order of two bd calls only** | brook `TestMRLatch` and `TestDeployReachLatch` (`brook/brook_test.go:305,463`), e.g. `pause unmet, remove unmet:environment, add unmet:mr`; chopper `TestCloseCheckup` (`chopper/checkup_test.go:191`, `close ck …;unpause a checkup`); loop `TestPauseContexts` (`loop/loop_test.go:2187`), `TestPauseContextsHoldsRepoStampDrift` (`:2430`), `TestPauseContextsHoldsRelabelledUnstampedContainer` (`:2460`), `TestAutoClearForeignHold` (`:1414`), `TestAutoClearProfile` (`:1525`), `TestTickRetiresStragglersOfObsoleteCheckpoint` (`:1974`) |
| one entry, or the arguments of one call | loop's `*pauses` checks (`:1160,1236,1304,1366,2703,3341`), `TestUnrunnableProfilePausesBeforeClaim` (`:1475`), `TestTickContextHoldIsEffectiveSameTick` (`:2229`), `TestLimitedEffortHoldsDispatchUntilReset` (`:2282`), `TestCandidatesSkipForeignLandedContainer`'s `held` (`:2599`) |
| a list that is not bd | loop `claimed`, `looked`, `probes`, `dels`, `ran`, state and event-name lists; brook `f.reads` (`brook/brook_test.go:466,501`) |

So **8 tests, all in chopper, assert one list that crosses from bd into another seam**.
In each, the order between the bd fence write (`pause recovering`) and the non-bd re-check
(`lock`, `probe`) is the behaviour under test. That is ADR 0127's check → fence →
re-check, as named in the comment at `chopper/recover_test.go:208-209`. ADR 0463 item 1
already rules this shape for session
(`docs/adr/0463-mugicrew-session-tests-split-cross-seam-order-re-exec-the-launcher-before-the-floor-and-refuse-an-unstubbed-integrate.md`):
keep the non-bd log, assert the bd half as the graph's end state, and where the order
matters have the non-bd stub read the graph when it is called. For chopper, the `lock`
and `probe` stubs would record whether the bead is already `paused:recovering`. The six
"no bd write" checks become an empty write set in the fake's `Calls()`.

Loop has **no** such list: §4's three shapes carry its cross-seam facts without one.

### 5.2 Tests that re-exec, and the backstop fork trap

- **No test in the three packages re-execs the test binary.** No test file names
  `os.Args[0]`, `os.Executable` or `selfexe.Path` (`grep -n` over
  `{loop,chopper,brook}/*_test.go`). The only `selfexe` use is a stub of
  `selfexe.Identify` (`loop/swap_test.go:28-41`). The loop's restart is a returned
  `*Restart` value, not an exec (`loop/loop_test.go:1838`).
- **No loop test runs `dispatch.Dispatch` for real.** In the dispatch probe, `runEffort`
  logged no "prod" read in any of the 174 tests. `claimBead` read "prod" only in
  `TestClaimFailureIsAnEvent`, whose claim fails (§2). `foreignHeld` read "prod" only in
  `TestLoopPassesLiveAFKReader`, with no exec. So the CREW.md trap is not reached today:
  `session.Backstop` runs `os.Executable() integrate` under a dispatched effort
  (`.mugicrew/CREW.md`, "Dispatch tests fork the test binary"). Every dispatching
  helper stubs `runEffort`: `blockingLoop` (`loop/loop_test.go:883-887`) and `holdLoop`
  (`:1138-1141`). Chopper and brook do not dispatch.
- **What the move changes.** `runEffort` and `claimBead` are dispatch seams, not bd
  re-exports. They are not on the list of vars to delete, so they stay. A converted loop
  test that seeds a ready bead and does not stub `runEffort` would run the real
  `dispatch.Dispatch`. Today `TestMain` gives `runEffort` no default.

## 6. What the floor and the fake lack for these packages

### 6.1 Installing the floor and fence today: one test fails, no leak

Floor run, one process per test, stubs still installed:

- loop: **173 pass, 1 fails**;
- chopper: **42 pass**;
- brook: **19 pass**.

Whole-package runs give the same result. **No package prints a leak verdict**: no
`… tests must not run bd` line, and the exit codes were loop 1, chopper 0, brook 0.
Pinned:

```
--- FAIL: TestTickFailureIsAnEvent (0.01s)
    loop_test.go:812: events = [], want one Error loop.tick_failed with err
FAIL
```

- `TestTickFailureIsAnEvent` relies on bd failing to exec. On the floor, `Ready` answers
  empty (`bd/bdtest/floor.go:26`), so the tick succeeds. It needs a fake with
  `FailOn("Ready", "*", err)` (`bd/bdtest/bdtest.go:98`) in place of `noBD`.
- `TestClaimFailureIsAnEvent` passes for a new reason. The floor refuses `Claim`
  (`bd/bdtest/floor.go:38`, `Claim refused: this test seeded no graph`), where before the
  exec failed. Its `err` attribute is non-empty either way. `noBD` is then dead in both
  tests (`loop/loop_test.go:799`).
- **Brook's live-graph write disappears.** Under the floor, `bd.Pause` reaches the floor's
  `AddLabels`, which refuses (`bd/bd.go:876`, `Pause` is `core.AddLabels`;
  `bd/bdtest/floor.go:36`). No exec runs, so the fence logs nothing. The production
  `forge.GetMR` read in `latchRun` stays (§2). It is not bd, and the floor does not touch
  it.
- Loop's `TestMain` stubs that differ from the floor (§3) were still installed in this
  run. Dropping them is not measured here.

### 6.2 Which bindings run under the fake today

Pinned output of the sealed-CLI probe. The fake rows come from a graph seeded with an open
Checkpoint `ws-cp`, a claimed Build `ws-b` under it, one Draft of `ws-b`, a Pivot `ws-pv`
and three open research beads. Both tests ran in `gittest.InScratchRepo(t)`.

```
PROBE fake  Ready                        core 5
PROBE fake  InProgress                   core 1
PROBE fake  PausedList                   core 0
PROBE fake  Show                         core ws-b
PROBE fake  OpenList                     core 7
PROBE fake  GateTargets                  core 0
PROBE fake  ListAll                      core 7
PROBE fake  ListByID                     core 1
PROBE fake  ListChildren                 core 1
PROBE fake  SplitBlockers                core 0/0
PROBE fake  EffortRefsAcross             core
PROBE fake  RefuseLegacyTasks(.)         SEALED    bd list --all -n 0 --label kind:task --json: refused: the bd CLI is sealed while a non-cli
PROBE fake  GraphDir                     SEALED    bd where --json: refused: the bd CLI is sealed while a non-cli Core is installed (bdtest);
PROBE fake  OpenCheckupOn                core false
PROBE fake  Drafts                       core 1
PROBE fake  OpenBlocked                  core false
PROBE fake  AddLabel                     core
PROBE fake  RemoveLabel                  core
PROBE fake  Pause                        core
PROBE fake  Unpause                      core
PROBE fake  DeleteDrafts(UnderClaim)     core [ws-d]
PROBE fake  Unclaim                      core
PROBE fake  Close                        core
PROBE fake  ForceCloseAll                core
PROBE fake  dispatch.Claim               core
```

The floor rows differ only in three ways: they answer empty or not-found
(`bd show ws-b --json: exit status 1: Issue ws-b not found`), or refuse a write by name
(`bdtest floor: AddLabels refused: this test seeded no graph (bdtest.New)`). The two
sealed rows are sealed there too.

**Two bindings are sealed. They are bd-package ports, not fake gaps:**

| sealed binding | seam | tests using the seam's stub | what the Core already has |
|---|---|---|---|
| `bd.RefuseLegacyTasks(".")`. With a non-empty dir, `LegacyTaskBeads` runs the CLI because "the Core has no directory argument" (`bd/legacytask.go:17-23`). Loop passes `"."` (`loop/loop.go:209`) | `refuseLegacyTasks` | 1 per-test (`TestRunRefusesLegacyTaskBeads`, `loop/loop_test.go:3438-3442`), 54 through `TestMain` | `LegacyTaskBeads("")` is `core.List(Query{All: true, Label: LegacyTaskLabel})` (`bd/legacytask.go:21`); doctor already reads the cwd graph through the Core (ADR 0460, doctor-reads-beads-through-the-core-from-the-cwd-graph) |
| `bd.GraphDir(dir)` runs `bd where --json` (`bd/where.go:27-28`), reached from chopper's `beadsDir` only when `BEADS_DIR` is empty (`chopper/recover.go:550-559`) | `graphDir` | 3 | **none**: the Core has no verb for the graph's location (`bd/bdtest/floor.go:24-48` lists every Core method). It is a location read, not a bead op |

All 32 other bindings run on the Core today, including `dispatch.Claim`. Of the 145
stub tests, 141 use neither sealed seam's stub. That is 145 less the 4 that stub
`refuseLegacyTasks` or `graphDir` per test. Those 141 could move before any bd work
lands, but 54 loop tests still read `TestMain`'s `refuseLegacyTasks` stub (§3).

### 6.3 The land lock and the cwd

- `bd.HoldForeign` takes the land lock (`bd/bd.go:1181`). Loop's two callers already
  seed in a `git init`'d temp dir (`loop/loop_test.go:2565-2575`).
- Chopper's `FileCheckup` and `CloseCheckup` take it too (`chopper/checkup.go:108,168`).
  Every test that reaches them already takes `gittest.InScratchRepo(t)`
  (`chopper/checkup_test.go:185,228,249,268`).
- No other binding of the three packages took a lock in the probe.
- Loop's `TestMain` maps `git.LandStrategyName` by cwd so that the package directory, the
  checkout, reads `local` (`loop/loop_test.go:252-259`). Some tests `t.Chdir` into their
  own repo (`loop/config_test.go:500,513,531`, `loop/loop_test.go:2538,2573`,
  `loop/orphans_test.go:91`). A package-wide scratch repo's effect on them was not checked.

### 6.4 Gaps in the fake for these packages' assertions

| what the stubs express | where | on the fake |
|---|---|---|
| **a bd write that blocks** until the test releases it | `TestForceWithFailedPause` "hangs" (`loop/loop_test.go:1067`), testing `dispatch.AbandonTimeout` | **no hook**: `FailOn` injects only an error (`bd/bdtest/bdtest.go:96-103`), and `enter` cannot block (`:142-153`). The pause reaches the Core through `dispatch.Abandon(in, pauseBead)` (`loop/loop.go:452`) |
| **a signal on a bd read**: close a channel on the first `Ready` | `firstPoll` (`loop/loop_test.go:1580-1589`), 12 tests | **no hook**. A test could poll `Calls()` for `Ready` with `waitFor`; `CallIndex` (`bd/bdtest/bdtest.go:127`) answers "has it happened", not "tell me when" |
| **a count of bd reads**: `blockingLoop`'s `ticks` | 5 tests read it (`loop/loop_test.go:988,994,2813-2814,3452,3485`) | countable from `Calls()` (the `Ready` entries) |
| **an answer that changes with time**: ready only on the first tick (`blockingLoop`), only once a build is under way (`TestBuildInFlight…`, `:1758-1767`) | 55 and 1 tests | `Seed`/`Mutate`/`Replace` from a non-bd stub (`bd/bdtest/bdtest.go:54-90`). Whether the loop re-dispatches an open, unclaimed bead every tick on the fake (`claimBead` stubbed to claim nothing) was not checked |
| a failed read or write (`noBD`, `"bd down"`, `errors.New("no")`) | `TestTickFailureIsAnEvent`, `TestForceWithFailedPause` "fails" (`:1066`), chopper `w.fail` (`chopper/recover_test.go:68-75`) | `FailOn(verb, id, err)` |
| chopper's in-memory bead: `pause`/`unpause` edit `w.bead.Labels`, `unclaim` sets `open`, `deleteDrafts` empties `w.drafts` (`chopper/recover_test.go:108-130`) | 27 tests | the fake's `AddLabels`, `RemoveLabel`, `Unclaim` and `Delete`. `DeleteDrafts(…, UnderClaim(creator))` needs the creator seeded `bdtest.Claimed` (`bd/bdtest/bdtest.go:77`), as the probe's `ws-b` was |
| chopper's `show` returning `w.bead` | 29 tests | `Show` on the seeded bead |
| brook's `hasOpenBlocked` true or false | 11 tests | seed or omit a bead that `blocks` the Latch, as `OpenBlocked` reads `Edges` |

The first two rows are gaps the fake cannot fill by seeding. Each concerns timing, not a
graph state, and each is a loop test only.

## 7. Size against the ceiling

Earlier phases, from `git show --numstat`:

| | total | `_test.go` | non-test `.go` | migrated tests |
|---|---|---|---|---|
| phase 3, a0d9eb7e (nami, luffy) | +3,350 / −2,511 | +2,700 / −2,207 | +611 / −303 | 276: at most 8.6 added, 8.0 removed per test |
| phase 6, fbff2b76 (tui) | +3,222 / −1,821 | +2,280 / −1,382 | +940 / −437 | 319: 4.4 added, 3.6 removed per test |
| root, c287e1b5 | +1,723 / −1,211 | +1,357 / −962 | +366 / −249 | 173: 7.8 added, 5.6 removed per test |
| session, ef6c4b5c | +1,135 / −991 | +1,013 / −834 | +122 / −157 (`bd/` +21 / −16 of it) | 66: 15.3 added, 12.6 removed per test |

The first three rows are from `docs/research/session-tests-bd-stubs-and-bdtest-gaps.md`
§8. The session row is measured here (`git show --numstat --format= ef6c4b5c`), over
that doc's count of 66 bd-reaching tests.

Applied here. The counts are measured; the rates are assumptions, and no test was
converted:

| part | basis | added | removed |
|---|---|---|---|
| 145 stub tests (103 loop, 31 chopper, 11 brook; 3,602 lines of test funcs) | 4.4 to 15.3 added and 3.6 to 12.6 removed per test | 640 to 2,220 | 520 to 1,830 |
| `TestTickFailureIsAnEvent`, `TestClaimFailureIsAnEvent` | `noBD` to a seeded fake with `FailOn` | 10 | 5 |
| the 8 chopper cross-seam order tests | split one list into a non-bd log plus end-state reads; inside the rate above, plus a margin | 0 to 60 | 0 to 30 |
| helpers and `TestMain`s | the bd half of `blockingLoop`, `holdLoop`, `holdTick`, `stubStragglers`, `stubLoopReads`, `idle`, `firstPoll`, chopper's `stub`, brook's `latchRun`/`mrRun`/`drRun` (about 120 of their ~250 lines); loop's 7 `TestMain` stubs and 8-line strip go; a floor, pin and fence in three `TestMain`s (+15 each, as `main_test.go:1177-1191`) | 60 to 150 | 130 to 160 |
| **tests** | | **about +0.7k to +2.4k** | **about −0.65k to −2.0k** |
| non-test | 34 seam vars and their comments go (§1's lines); 45 call sites renamed in place. Session's 29 seams and 54 sites cost +122 / −157 | about +100 to +150 | about −130 to −180 |
| `bd/` | `RefuseLegacyTasks` onto the Core for the cwd graph, and a home for `GraphDir` (§6.2); not sized by any research | about +20 to +150 | about −0 to −30 |
| **whole Checkpoint** | | **about +0.8k to +2.7k** | **about −0.8k to −2.2k** |

The hard upper bound for the test side would rewrite every line of the 152 bd-reaching
test funcs (3,718 lines). That is about +4.1k / −4.1k with the rest, over the ceiling,
but no phase has come near rewriting every line.

**The estimate is under the ceiling of roughly +4k / −3.3k in every case**, at about
two-thirds of it at the high end. The high end is set by session's per-test rate, the
highest of the five phases. At tui's or the root's rate the Checkpoint is about +0.9k to
+1.5k. One Checkpoint holds. Loop alone is 103 of the 145 stub tests. If the Chart wants
margin, loop is the natural split from chopper and brook.

## Open questions / gaps

- **Raised for the Chart's open grilling** "What do loop, chopper and brook tests do
  about bd once TestMain installs the floor and fence?" (it blocks on this research). No
  primary source decides:
  - whether the 8 chopper cross-seam order tests (§5.1) take ADR 0463 item 1's split
    as is, with the `lock`/`probe` stubs recording the fence state they see;
  - what loop's timing stubs become (§6.4). These are the hanging pause of
    `TestForceWithFailedPause`, `firstPoll`'s first-`Ready` signal and `blockingLoop`'s
    first-tick-only answer. Each needs a bdtest hook (block or notify on a call), a
    polled `Calls()`, or a non-bd seam that stays;
  - whether loop's `TestMain` keeps any of its seven bd stubs once the seams go. Three
    differ from the floor (§3): `showBead`, `refuseLegacyTasks` (sealed), and
    `effortRefsAcross`, a git read of the checkout that no Core covers;
  - whether `TestMain` should default `runEffort` (and `claimBead`) to a refusal, as ADR
    0463 item 3 did for session's `integrateIn`. Today every dispatching helper stubs
    `runEffort`. A converted test that seeds a ready bead without one would run the real
    `dispatch.Dispatch` and its Backstop (§5.2);
  - where `bd.GraphDir` goes. The Core has no location verb (§6.2).
- **Brook's `TestMRLatch` writes to the live Bead Graph on every `go test ./brook` today**
  (§2): nine `bd update ws-l --add-label paused:unmet`, after a production `forge.GetMR`
  read. It fails only because the live graph has no `ws-l`. It is a standing leak, closed
  by the floor and fence whatever the Chart decides, and it may warrant a Signal if the
  Checkpoint is far off. The `latchRun`-runs-`Run` cause in `mrRun` (`brook/brook_test.go:254`)
  also leaves the forge read, which no bd rig fixes.
- **Which Serializer** a ported `RefuseLegacyTasks` read needs: none, as it is a read.
  The write sites the three packages reach (`Pause`, `Unpause`, `Unclaim`,
  `DeleteDrafts(…, UnderClaim)`, `Close`) are not reviewed here for their write class.
- **The estimate is not measured.** §7 scales five phases' per-test rates. No test was
  converted, and bd's own tests for the ports are not sized.
- **Limits of the counts.**
  - Each test ran alone, so an effect of one test on the next is not observed. The
    whole-package floor runs gave the same single failure.
  - A "use" is a production read of the seam, counted once per test whatever the number
    of calls. A by-value read is not a call.
  - The static reach follows methods and helpers by bare name.
  - §5.1's sort was read by hand from a regex shortlist. A test that asserts order
    without `slices.Equal`, `reflect.DeepEqual` or a joined string would be missed.
  - In loop the logging shim was stripped from `PATH` by `TestMain`, so a real-bd reach
    there is witnessed only by the in-process exec log, which covers every bd exec in
    `bd/` but not a raw `exec.Command("bd")` elsewhere. The only one in non-test code is
    the root's `doctor.go:64`, outside these packages.
