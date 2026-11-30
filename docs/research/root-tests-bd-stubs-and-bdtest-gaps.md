# The root's tests: which reach bd, through which rig, and what bdtest lacks to seed them

Status: Research (input to the Spec of Chart "The root main package reaches bd only through bd.Core, its tests seeding a bdtest graph", mc-5bg93.35)
Date: 2026-11-29
Bead: mc-5bg93.35.4

## Purpose

The Chart settled that the root main package's bead-level bd re-export vars are deleted
and that its tests take tui's rig: a `bdtest` fake per test over `bdtest.Floor()` installed
in `TestMain`. This doc counts which of the root's tests reach bd at runtime and through
what, per file and per shared helper. It lists the tests that assert a call order, the
tests that re-exec the binary, what the floor and the fake lack for each group, and the
tests that touch git or the land lock. It closes with a line estimate against the ceiling
of roughly +4k / −3.3k. The shape follows
`docs/research/tui-tests-bd-stubs-and-bdtest-gaps.md`.

Method, all on this tree at `a6e753bf` (`go version go1.26.7 linux/amd64`,
`bd version 1.3.0 (dev)`). Paths are relative to `apps/mugicrew/`. The tools were
throwaway and lived in `/tmp/rootscan`; nothing but this doc is committed.

- **Static scan.** A `go/ast` pass over the root's `*.go`. It lists every package-level
  var bound to a `bd.X` function, and every package-level var whose initializer holds
  `bd.X` function values in a struct. For each `Test*` func it follows same-package test
  helpers to the vars they assign. It follows methods by bare name, so it over-reaches
  for a method named `run`; the affected counts were corrected by hand and are marked.
- **Runtime probe.** A `go test -overlay` build in which each of the 77 production uses
  of those vars, and each direct `bd.X` function reference, became `probeUse("X", X)`.
  The probe records the name, whether the value is bd's own function ("production
  binding"), a func literal of `TestMain` ("TestMain default") or any other value
  ("stub"), and the type of bd's installed Core. The same overlay logs every bd CLI exec
  attempt at `bd/bd.go:29` and `bd/draft.go:47` with its calling function, and every call
  the fake logs at `bd/bdtest/bdtest.go:142`. Each of the 385 tests ran alone
  (`-test.run '^Name$'`), so a re-exec'd child's lines land in its parent test's log.
- **Shim.** The probe ran with a `bd` first on `PATH` that logs its argv, cwd and
  `BEADS_DIR` and exits 1. 383 tests passed; the two that drive real bd failed on the
  shim and pass without it (§7).
- **Floor run.** A second overlay added `bd.PinActor(bdtest.Actor)` and
  `bd.Use(bdtest.Floor())` to `TestMain` just before `m.Run()`
  (`main_test.go:1149`), and all 385 tests ran again, one process each (§6.1).
- **Sealed-CLI probe.** A throwaway test called each bd function the root binds, once
  on a seeded `bdtest.New` graph and once on the floor (§6.2).

## 1. The root's bd seams and what `TestMain` does with them

The root has 385 `Test*` funcs plus `TestMain` in 38 test files (12,159 lines; the
funcs themselves total 8,763 lines).

The scan finds 34 `name = bd.X` vars, as the helpers research counts
(`docs/research/bd-helpers-root-cli-paths-and-core-wrappers.md` §1.1), and **two more
seams that grep misses**: `checkupSeams` (`checkup_verb.go:27-34`) and
`checkupCloseSeams` (`checkup_verb.go:72-75`) are struct vars holding eight bd function
values between them. Their tests replace the whole struct.

`TestMain` (`main_test.go:1118-1150`) installs no Core and no scratch repo. It stubs one
bd var, `refuseLegacyTasks = func(string) error { return nil }` (`main_test.go:1144`),
after its `MUGICREW_TEST_MAIN` branch has returned (`main_test.go:1119-1127`), so a
re-exec'd child never sees the stub. It also sets `git.LandStrategyName`,
`loop.ReadAutoApprove` and `loop.StopWindow` (`main_test.go:1141-1145`), which are not bd.

Per seam. "Assigned in" is static: the helper or inline site that re-assigns it and how
many tests reach that site. The three runtime columns count tests. The last column is
§6.2's verdict on the binding.

| seam | binding | assigned in (tests reaching) | tests using a stub | tests using the production binding | tests using TestMain's default | under `bdtest` today |
|---|---|---|---|---|---|---|
| `checkupSeams` (`checkup_verb.go:27`) | struct: `bd.Show`, `bd.OpenCheckupOn`, `bd.NewCheckupUnder`, `bd.Pause` (+ chopper, session) | `checkupWorld.wire` 5 | 4 | 0 | 0 | core (all four) |
| `checkupCloseSeams` (`checkup_verb.go:72`) | struct: `bd.ListByID`, `bd.Close`, `bd.OpenCheckupOn`, `bd.Unpause` | `closeWorld.run` 3 | 3 | 0 | 0 | core (all four) |
| `doctorActor` (`doctor.go:366`) | `bd.Actor` | `doctorWS` 66 | 61 | 0 | 0 | pinned by `bdtest.New`; bootstrap seam, stays |
| `doctorBareClaims` (`doctor.go:395`) | `bd.InProgressAssignedTo` | `stubBareClaims` 5 | 4 | 53 | 0 | sealed (any dir) |
| `doctorLegacyTasks` (`doctor.go:420`) | `bd.LegacyTaskBeads` | `doctorWS` 66 | 61 | 0 | 0 | core with `""`, sealed with a dir (the root passes the repo root) |
| `newErrand` (`errandnew.go:13`) | `bd.NewErrand` | `fakeNewErrand` 3, inline 1 | 2 | 0 | 0 | sealed (CLI create) |
| `relabelLegacyTasks` (`errandnew.go:53`) | `bd.RelabelLegacyTasks` | inline 1 | 1 | 0 | 0 | sealed (CLI update per bead) |
| `initBD` (`init.go:29`) | `bd.RunIn` | `initWS` 48 | 5 | 1 | 0 | sealed; bootstrap seam, stays |
| `graphDir` (`main.go:355`) | `bd.GraphDir` | `initWS` 48, inline 3 | 17 | 1 | 0 | sealed; bootstrap seam, stays |
| `refuseLegacyTasks` (`main.go:998`) | `bd.RefuseLegacyTasks` | inline 1 | 1 | 0 | 5 | core with `""`, sealed with a dir (the root passes `"."`) |
| `showBead` (`main.go:1883`) | `bd.Show` | `latchWorkspace` 24, `transcriptWorkspace` 6, `offshootWorld` 3, inline 3 | 33 | 1 | 0 | core |
| `latchOf` (`main.go:1884`) | `bd.LatchOf` | `latchWorkspace` 24, `deployWorkspace` 9 | 15 | 0 | 0 | core |
| `newLatch` (`main.go:1885`) | `bd.NewLatch` | `latchWorkspace` 24 | 13 | 0 | 0 | sealed (CLI create) |
| `blocksEdge` (`main.go:1886`) | `bd.Blocks` | `latchWorkspace` 24 | 3 | 0 | 0 | core |
| `newSurgeryOn` (`main.go:2108`) | `bd.NewSurgeryOn` | inline 1 | 1 | 0 | 0 | core |
| `editChart` (`main.go:2220`) | `bd.EditChartBody` | inline 1 | 1 | 0 | 0 | sealed (CLI update); takes the land lock |
| `finishChart` (`main.go:2223`) | `bd.FinishChart` | inline 1 | 1 | 0 | 0 | core, then a CLI label write (`bd/chart.go:143`); takes the land lock |
| `reworkApproval` (`main.go:2239`) | `bd.ReworkApproval` | inline 1 | 1 | 0 | 0 | CLI delete and label remove (`bd/rework.go:124,145`) |
| `adoptChain` (`main.go:2278`) | `bd.AdoptChain` | inline 1 | 1 | 0 | 0 | core; fails with no Serializer |
| `releaseChain` (`main.go:2279`) | `bd.ReleaseChain` | inline 1 | 1 | 0 | 0 | core |
| `retireBead` (`main.go:2308`) | `bd.Retire` | inline 3 | 2 | 1 | 0 | core |
| `carryBeads` (`main.go:2311`) | `bd.Carry` | inline 3 | 2 | 1 | 0 | core |
| `liveHeadOf` (`main.go:2315`) | `bd.LiveHead` | inline 3 | 2 | 1 | 0 | core |
| `endedSkips` (`main.go:2316`) | `bd.EndedSkips` | inline 2 | 1 | 1 | 0 | core |
| `obsoleteBead` (`main.go:2377`) | `bd.Obsolete` | inline 1 | 1 | 0 | 0 | core |
| `supersedeBead` (`main.go:2395`) | `bd.SupersedeDefog` | inline 1 | 1 | 0 | 0 | core |
| `newOffshoot` (`offshoot.go:13`) | `bd.NewOffshoot` | `offshootWorld` 3 | 2 | 0 | 0 | sealed (CLI create) |
| `probeShow` (`probe_verb.go:24`) | `bd.Show` | `fakeProbeForge` 3, `fakeProbeLand` 3 | 4 | 0 | 0 | core |
| `probeRollbackTarget` (`probe_verb.go:25`) | `bd.RollbackTarget` | `fakeProbeLand` 3 | 1 | 0 | 0 | core |
| `inProgress` (`ps.go:20`) | `bd.InProgress` | `stubPs` 5 | 5 | 0 | 0 | core |
| `runShow` (`run_verb.go:26`) | `bd.Show` | `runStub.install` 4 | 4 | 0 | 0 | core |
| `runUnclaim` (`run_verb.go:27`) | `bd.Unclaim` | `runStub.install` 4 | 3 | 0 | 0 | core |
| `runPause` (`run_verb.go:28`) | `bd.Pause` | `runStub.install` 4 | 1 | 0 | 0 | core |
| `runUnpause` (`run_verb.go:29`) | `bd.Unpause` | `runStub.install` 4 | 1 | 0 | 0 | core |
| `statsLineage` (`stats.go:23`) | `bd.LoadLineage` | `stubLineage` 17 | 10 | 0 | 0 | core |
| `showSignal` (`triage_locate_verb.go:55`) | `bd.Show` | `locateSignalWith` 3, inline 1 | 4 | 2 | 0 | core |

`closeWorld.run`'s reach is counted by hand (three tests build a `closeWorld`,
`checkup_verb_test.go:153-200`); the scan's bare-name match gave 54.

The root also references 15 bd functions directly with no var
(`bd-helpers-root-cli-paths-and-core-wrappers.md` §1.2). The probe saw these at runtime:

| direct reference | tests reaching it | Core installed at the time |
|---|---|---|
| `bd.Show` (`main.go:612,724,1512,1524,2174`, `checkup_verb.go:140`) | 13 | fake in 6, cli in 7 (the `fakeBd` script, §4) |
| `bd.Claim` (`main.go:669`, `checkup_verb.go:188`) | 7 | fake in all 7 |
| `bd.Unclaim` (`main.go:731`, `checkup_verb.go:198`) | 6 | fake in all 6 |
| `bd.ListAll`, handed to `loop.LiveAFK` (`run_verb.go:161`) | 3 | cli; never called (no exec logged) |
| `bd.Actor` (`main.go:395`) | 1 | cli |
| pure helpers over a `bd.Bead` or an error: `ContextOf`, `PausedBy`, `SpineScope`, `IsNotFound`, `OffshootPlacement`, `CarrySkipReason`, `Titles`, `DoneWhen`, `RepoStampOf` | 1 to 6 each | no bd read (`bd/succession.go:284,443,456,832,1214`, `bd/bd.go:786`, `bd/lineage.go:76`, `bd/initiative.go:195`, `bd/offshootplace.go:17`) |

No test reached `bd.NewSignal`, `bd.NewSurgery` or `bd.OpenSet`.

## 2. How many tests reach bd, and through what

| group | tests | files |
|---|---|---|
| reach an in-scope bd seam, a bd Core call or a bd exec (in process or in a child) | **173** | 20 |
| of those, through a stub a test or helper installed on an in-scope seam | 139 | 15 |
| … on a bead-level seam that takes no directory | 76 | 10 |
| … only on doctor's and the legacy-task check's directory-taking seams (§6.3) | 63 | 6 |
| through `TestMain`'s `refuseLegacyTasks` default | 5 | 1 |
| on a `bdtest` fake already | 10 | 4 |
| through the `fakeBd` PATH stub, exec'ing bd in process | 9 (of 21 that install it) | 1 |
| through a production binding that execs the bd CLI in process | 55 | 6 |
| only in a re-exec'd child | 8 | 3 |
| touch only a bootstrap seam (`initBD`, `graphDir`, `doctorActor`) | 16 | 2 |
| reach none of the above | 196 | — |

A test can sit in several rows. The 173 tests' funcs total 4,381 lines.

What the rows mean:

- **Stub.** 213 tests reach an assignment statically, 139 use the stub they installed.
  The gap is helpers that stub more than a test exercises (`initWS`, `latchWorkspace`,
  `stubLineage`, §3).
- **TestMain default.** Five loop-start tests pass through `refuseLegacyTasks(".")`
  (`main.go:968`): `TestRunLoopStart`, `TestRunLoopStartCancelsStopDrain`,
  `TestRunLoopStartLockUnreadable`, `TestLoopStartWatchSpawnsWatched` and
  `TestLoopUnstampedRunsAsItself`. `TestRunLoopStartRefusesLegacyTaskBeads`
  (`main_test.go:3938`) installs its own.
- **Already on a fake.** `TestRunDuplicateOnFake` (`duplicate_fake_test.go:32`),
  the three `TestSignalTriage*` tests (`signal_triage_claim_test.go`),
  the two `TestTriageMember*` tests (`triage_member_verb_test.go`), and in
  `main_test.go` `TestTriageResolvesSignalProfile` and the three `TestRunInteractive*`
  tests (seeded at `main_test.go:346`). Charting counted four files; the count holds.
  `TestRunDuplicateOnFake` re-points five vars at bd's own functions first
  (`duplicate_fake_test.go:33-37`), which is the shape every converted test gets for free
  once the vars are gone.
- **The bd CLI in process.** 53 doctor tests run
  `bd list --status in_progress --assignee alice -n 0 --json` in a scratch repo with
  `BEADS_DIR` empty, through `doctorBareClaims` at its production binding
  (`doctor.go:402`; `doctorWS` clears `BEADS_DIR` at `doctor_test.go:64` and stubs the
  other doctor seams but not this one). Pinned shim line:

  ```
  list --status in_progress --assignee alice -n 0 --json	cwd=/tmp/…/TestDoctorAllHealthy1227487259/001	BEADS_DIR=
  ```

  The other two are the real-bd tests of §7. In the shimmed run no test reached the live
  Bead Graph: every logged exec ran in a temp dir with `BEADS_DIR` empty or pointed at a
  temp dir.

### 2.1 Per file

Files with at least one test that reaches bd. "fakeBd" is tests installing the PATH stub,
with those that exec bd in process in brackets.

| file | tests | reach bd (not bootstrap only) | via an installed stub | via a production binding | via TestMain's default | on a `bdtest` fake | fakeBd (exec) | exec the bd CLI in process | child reaches bd | bootstrap seam only |
|---|---|---|---|---|---|---|---|---|---|---|
| checkup_verb_test.go | 9 | 7 | 7 | 0 | 0 | 0 | 0 (0) | 0 | 0 | 0 |
| doctor_actor_test.go | 9 | 9 | 9 | 1 | 0 | 0 | 0 (0) | 1 | 0 | 0 |
| doctor_fix_test.go | 10 | 8 | 7 | 7 | 0 | 0 | 0 (0) | 7 | 1 | 0 |
| doctor_legacytask_test.go | 5 | 5 | 4 | 3 | 0 | 0 | 0 (0) | 4 | 0 | 0 |
| doctor_mouse_test.go | 1 | 1 | 1 | 1 | 0 | 0 | 0 (0) | 1 | 0 | 0 |
| doctor_test.go | 46 | 41 | 41 | 41 | 0 | 0 | 0 (0) | 41 | 0 | 0 |
| duplicate_fake_test.go | 1 | 1 | 0 | 1 | 0 | 1 | 0 (0) | 0 | 0 | 0 |
| errandnew_test.go | 4 | 2 | 2 | 0 | 0 | 0 | 0 (0) | 0 | 0 | 0 |
| init_test.go | 17 | 1 | 0 | 0 | 0 | 0 | 0 (0) | 1 | 0 | 14 |
| main_test.go | 121 | 62 | 32 | 0 | 5 | 4 | 21 (9) | 0 | 4 | 2 |
| offshoot_test.go | 3 | 3 | 3 | 0 | 0 | 0 | 0 (0) | 0 | 0 | 0 |
| probe_verb_test.go | 6 | 4 | 4 | 0 | 0 | 0 | 0 (0) | 0 | 0 | 0 |
| ps_test.go | 5 | 5 | 5 | 0 | 0 | 0 | 0 (0) | 0 | 0 | 0 |
| release_notice_test.go | 7 | 3 | 0 | 0 | 0 | 0 | 0 (0) | 0 | 3 | 0 |
| run_verb_test.go | 6 | 4 | 4 | 0 | 0 | 0 | 0 (0) | 0 | 0 | 0 |
| signal_triage_claim_test.go | 3 | 3 | 0 | 0 | 0 | 3 | 0 (0) | 0 | 0 | 0 |
| stats_test.go | 17 | 10 | 10 | 0 | 0 | 0 | 0 (0) | 0 | 0 | 0 |
| transcript_verb_test.go | 7 | 6 | 6 | 0 | 0 | 0 | 0 (0) | 0 | 0 | 0 |
| triage_locate_verb_test.go | 5 | 4 | 4 | 0 | 0 | 0 | 0 (0) | 0 | 0 | 0 |
| triage_member_verb_test.go | 3 | 2 | 0 | 2 | 0 | 2 | 0 (0) | 0 | 0 | 0 |
| 18 other files | 100 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| **total** | **385** | **181** | **139** | **56** | **5** | **10** | **21 (9)** | **55** | **8** | **16** |

The second column also counts the 8 tests that install `fakeBd` and reach bd nowhere,
which is why it sums to 181, not 173.

## 3. The shared helpers and which half is bd

| helper | tests reaching it (files) | tests using its bd stubs | bd seams it stubs (tests using each) | what else it sets up |
|---|---|---|---|---|
| `doctorWS` (`doctor_test.go:23-66`) | 66 (5) | 61 | `doctorLegacyTasks` 61 (returns nil); `doctorActor` 61 (bootstrap, stays) | a `git init` scratch repo and `t.Chdir`; `lookPath`, `doctorBD`, `doctorToolVersion`, `doctorExe`, `doctorOS`, the two backup seams, `BEADS_DIR=""` |
| `initWS` (`init_test.go:28-64`) | 48 (2) | 14 | none in scope: `initBD` 5 and `graphDir` 14 are bootstrap seams and stay | a `git init` scratch repo and `t.Chdir`; `initIsTTY`, `forgeProject`, `forgeUserName` |
| `latchWorkspace` (`main_test.go:3008-3044`) | 24 (1) | 22 | `showBead` 22, `latchOf` 15, `newLatch` 13, `blocksEdge` 3, all over one `latchFake` record | `intakeWorkspace` (`main_test.go:2884`): a scratch repo, `git.RepoRoot`, two jira seams, an `acli` script on `PATH` |
| `stubLineage` (`stats_test.go:35-40`) | 17 (1) | 10 | `statsLineage` 10 | nothing |
| `deployWorkspace` (`main_test.go:3303-3334`) | 9 (1) | 6 | `latchOf` 6 (re-stubbed to record refs) | `mrWorkspace` and four Forge seams |
| `transcriptWorkspace` (`transcript_verb_test.go:20-51`) | 6 (1) | 6 | `showBead` 6 | a scratch repo, an event log, a `CLAUDE_CONFIG_DIR` |
| `checkupWorld.wire` (`checkup_verb_test.go:26-54`) | 5 (1) | 4 | `checkupSeams`: `Show`, `OpenOn`, `New`, `Fence` | `gittest.InScratchRepo`; `Refusal` (chopper) and `Launch` (session) in the same struct |
| `closeWorld.run` (`checkup_verb_test.go:127-147`) | 3 (1) | 3 | `checkupCloseSeams`: `ListByID`, `Close`, `OpenOn`, `Unpause` | `gittest.InScratchRepo` |
| `stubBareClaims` (`doctor_actor_test.go:56-60`) | 5 (1) | 4 | `doctorBareClaims` 4 | nothing |
| `stubPs` (`ps_test.go:22-39`) | 5 (1) | 5 | `inProgress` 5 | `orphans` (loop) |
| `runStub.install` (`run_verb_test.go:38-69`) | 4 (1) | 4 | `runShow` 4, `runUnclaim` 3, `runPause` 1, `runUnpause` 1 | `runDispatch`, `runAdopt`, `runCrew` |
| `fakeProbeLand` (`probe_verb_test.go:147-191`) | 3 (1) | 3 | `probeShow` 3, `probeRollbackTarget` 1 | eight git and Forge probe seams |
| `fakeProbeForge` (`probe_verb_test.go:21-73`) | 3 (1) | 1 | `probeShow` 1 | eight Forge and git seams |
| `offshootWorld` (`offshoot_test.go:16-39`) | 3 (1) | 3 | `showBead` 3, `newOffshoot` 2 | nothing |
| `fakeNewErrand` (`errandnew_test.go:13-20`) | 3 (1) | 2 | `newErrand` 2 | nothing |
| `locateSignalWith` (`triage_locate_verb_test.go:100-110`) | 3 (1) | 3 | `showSignal` 3 | a scratch repo |
| inline assignments | 14 tests | — | 17 seams, most in `main_test.go` (`retireBead`, `carryBeads`, `liveHeadOf`, `endedSkips`, `editChart`, `finishChart`, `reworkApproval`, `adoptChain`, `releaseChain`, `obsoleteBead`, `supersedeBead`, `newSurgeryOn`, `showBead`, `refuseLegacyTasks`, `relabelLegacyTasks`, `showSignal`, `newErrand`) | — |

**No helper is a rig the size of tui's `stubActions`.** That rig reached 420 tests in 66
files through 50 model builders and mixed bd writes with session calls in one log
(`tui-tests-bd-stubs-and-bdtest-gaps.md` §3-4). The root's widest helper is `doctorWS`:
66 tests in 5 files, with one in-scope bd line that returns nil
(`doctor_test.go:39-41`). The widest with a real bd half is `latchWorkspace`: 24 tests in
one file, four bd seams, no session seam. The two helpers that share one log across bd
and another seam are `checkupWorld.wire` (5 tests) and `runStub.install` (4 tests).

## 4. `fakeBd`: a rig the Chart's Notes do not list

`fakeBd` (`main_test.go:356-378`) writes a shell script named `bd` into a temp dir, puts
it first on `PATH`, and returns a log of every argv. `show` prints `FAKE_BD_SHOW`,
`dep` prints `FAKE_BD_DEPS`, a `kind:task` list prints `[]`, anything else exits 1. It
has 32 call sites in 21 tests, all in `main_test.go`.

| what the test does with it | tests |
|---|---|
| execs bd in process, through the real CLI core | 9 |
| only a re-exec'd child execs it (the four loop tests of §5.2) | 4 |
| installs it and never execs bd (usage errors caught before any read) | 8 |

The nine and what reaches bd in each (probe, entry function and argv):

| test | bd reached through |
|---|---|
| `TestRunReconcileFastLaneRefusals`, `TestRunReconcileInitiativeRefusals`, `TestRunReconcileRerouteFlagRefusals` | `bd.Show` at `main.go:1512,1524`; `bd.SuccessorOf` in `luffy.refuseBeside` (`dep list`); `bd.Drafts` in `luffy.rerouteDrafts` (`list -n 0`) |
| `TestRunPivotRaiseFlags`, `TestRunPivotRaiseRefusesNonErrand` | `bd.Show` in `luffy.raiseErrand`; `bd.Drafts` in `luffy.raiseDrafts` |
| `TestIntegrateFromTheHostIntegratesTheOneChild`, `TestIntegrateNoContextsRunsNoAncestorGit`, `TestIntegrateFromInsideTheChildRefuses`, `TestIntegrateFromInsideTheChildRefusesAnUnlabelledLeaf` | `bd.Show` at `main.go:2174,2189`; `bd.Show` in `session.subjectContext` |

Seven of the nine reach bd inside luffy or session, packages the Chart leaves to the
Initiative's last phase. Their assertion is on the argv log: empty
(`main_test.go:418-420`), or holding only `show`, `dep` and `list` lines
(`main_test.go:683-687,697-701`).

## 5. Call order, and the tests that re-exec

### 5.1 Tests that assert a recorded call list

33 of the bd-reaching tests compare a recorded list. Read by hand, they sort so:

| how the list is read | tests |
|---|---|
| **order of two or more bd calls is the assertion** | `TestRunDuplicateCarries` (`main_test.go:4086-4155`): `carry mc-d mc-h` then `retire mc-d mc-o`, and no retire after a failed carry. `TestCheckupCloseClosesAndLifts` (`checkup_verb_test.go:153-163`): `close mc-ck <reason>` then `unpause mc-t checkup` |
| **order across a bd write and a session seam** | `TestCheckupFilesFencesThenLaunches` (`checkup_verb_test.go:63-77`): `new`, `fence mc-t checkup`, `launch mc-ck`. `TestCheckupAttachesToAnOpenCheckup` (`:79-87`): `fence mc-t checkup`, `launch mc-old` |
| one entry, or two entries from two separate verb runs (no order) | `TestRunDuplicate`, `TestRunObsolete`, `TestRunSupersede`, `TestRunChartFinish`, `TestRunChart`, `TestRunInitiativeAdoptRelease`, `TestCheckupCloseKeepsHeldFence`, `TestCheckupFailedCreateLeavesTargetUnfenced` |
| the arguments of one call (`filed`, `filedBlocks`, `got`, the offshoot call) | the latch tests, `TestErrandNewPrintsIDThenPlacement`, `TestSignalOffshoot`, `TestRunApproval` |
| a list that is not bd (doctor's fix argv `ran`, Forge reads, an event's attrs, a loop sequence) | the rest |

So four tests assert an order, and two of them cross into the session seam `Launch`,
which the fake's `Calls` does not record (`bd/bdtest/bdtest.go:120-125`). Both orders of
the first row are already asserted as an end state elsewhere: `TestRunDuplicateOnFake`
runs the same carry-then-retire on a seeded graph and reads the edges and the close
(`duplicate_fake_test.go:41-90`). On the fake only one test reads `Calls()`:
`TestTriageMemberPrintsSectionForOpenInitiativeParent` (`triage_member_verb_test.go:33`),
as a no-write check.

### 5.2 Tests that re-exec the binary

17 tests name `os.Executable` or `MUGICREW_TEST_MAIN`, and `TestDetachedLoopSurvivesKillPane`
re-runs `os.Args[0]` in a tmux pane (`main_test.go:1186`). The child's bd reach, from the
probe (lines logged with `MUGICREW_TEST_MAIN` set):

| test | child runs | bd in the child | what answers it |
|---|---|---|---|
| `TestLoopStartDetachedEndToEnd` (`main_test.go:1747`), `TestUnstampedLoopChildPathLeadsWithSelf` (`:1825`), `TestLoopRestartDetachedEndToEnd` (`:1989`), `TestLoopRestartVerbEndToEnd` (`:3733`) | `mugicrew loop --detached` | `bd.RefuseLegacyTasks(".")` at `loop/loop.go:209` (`list --all -n 0 --label kind:task --json`), then `bd.Ready` at `loop/loop.go:698` each tick | the `fakeBd` script the parent put on `PATH` (`main_test.go:1753,1831`), with `BEADS_DIR` a temp dir (`:1760,1835`) |
| `TestReleaseNoticePrintsOneLine`, `TestReleaseNoticeConfigOptOut`, `TestReleaseNoticeSilentWhen` | `mugicrew ps` | `bd.InProgress` at `ps.go:46` (`list -n 50 --status in_progress --json`) | nothing: `noticeRun` gives the child a `PATH` with no bd and a temp `BEADS_DIR` (`release_notice_test.go:60-61`) |
| `TestDoctorFixRunsWithNoBeadGraph` (`doctor_fix_test.go:160-176`) | `mugicrew doctor fix`, twice through its re-check | bd's actor probe (`create --dry-run --json --title actor probe --type chore`), `bd.LegacyTaskBeads(root)` at `doctor.go:430`, and doctor's own `doctorBD` execs (`version`, `config get issue_prefix`, `where --json`, `context --json`, `list --label kind:spec -n 0 --json`) | **the ambient real bd**, in a scratch repo with `BEADS_DIR=` (`doctor_fix_test.go:168`) |
| the other ten (`TestDetachedLoopSurvivesKillPane`, `TestHelpPrintsUsage`, `TestUnknownCommandPointsAtHelp`, `TestGraphVerbIsUnknown`, `TestHitlHookAlwaysSilent`, `TestBareLaunchesTUI`, `TestLeadPathWithSelf`, `TestLoopUnstampedRunsAsItself`, `TestDoctorBogusPrintsUsage`, `TestReleaseNoticeSkipsVersionAndHelp`) | usage paths | none logged | — |

**Eight re-exec tests reach bd in the child.** An in-process fake cannot follow them: the
child is a new process whose `TestMain` returns from the `MUGICREW_TEST_MAIN` branch
(`main_test.go:1119-1127`) before any install. Under a floor installed after that branch
all eight passed unchanged in the floor run, and the probe shows the child still on
`bd.cli`. Deleting the root's vars does not change what the child runs, since the child
never held a stub. The one that runs real bd unasked is `TestDoctorFixRunsWithNoBeadGraph`.

## 6. What the floor and the fake lack for the root

### 6.1 Installing the floor today: ten tests fail

Floor run, 385 tests, one process each, the failing shim still on `PATH`: 375 pass, 10
fail.

- **Eight `fakeBd` tests** (the nine of §4 less `TestRunPivotRaiseFlags`). The read now
  answers from the floor, not the script. Pinned:

  ```
  --- FAIL: TestRunPivotRaiseRefusesNonErrand (0.00s)
      main_test.go:695: runPivotRaise = bd show ws-t --json: exit status 1: Issue ws-t not found, want a refusal naming the offshoot Signal
  --- FAIL: TestRunReconcileFastLaneRefusals (0.00s)
      main_test.go:426: --spec on a Chart = bd show mc-c --json: exit status 1: Issue mc-c not found, want a usage error
  --- FAIL: TestIntegrateFromTheHostIntegratesTheOneChild (0.11s)
      main_test.go:2694: runIntegrate = 1, want 0
  ```

- **The two real-bd tests** (§7), which the shim fails anyway. Without the shim and
  under the floor they still fail, because the CLI is sealed for the bootstrap seams too
  (`bd/bd.go:30-32`, `bd/core.go:241-245`):

  ```
  init_test.go:299: code 1: mugicrew init: bd init --server --non-interactive --stealth --prefix zq: refused: the bd CLI is sealed while a non-cli Core is installed (bdtest); route this helper through bd.Core
  doctor_legacytask_test.go:107: read closed: [] <nil>
  ```

  `bd.CLI()` returns the real core for a test that wants it back (`bd/pin.go:39`,
  used at `bd/bdtest/realbd_test.go:59`).

Everything else passes with the floor in place and the stubs still installed. The 53
doctor tests pass because `checkBareClaims` turns the sealed-CLI error into a quiet skip
row (`doctor.go:402-404`), as it does today with the shim's exit 1.

### 6.2 Which bindings run under the fake today

Pinned output of the sealed-CLI probe, the fake's rows (the floor's rows differ only in
answering empty or refusing a write by name):

```
PROBE fake  Show                       core          ws-sig
PROBE fake  ListAll                    core          11
PROBE fake  ListByID                   core          1
PROBE fake  OpenSet                    core          11
PROBE fake  InProgress                 core          4
PROBE fake  InProgressAssignedTo("")   SEALED        bd list --status in_progress --assignee bdtest -n 0 --json: refused: the bd CLI is sealed while a non-cli Core…
PROBE fake  InProgressAssignedTo(dir)  SEALED        bd list --status in_progress --assignee bdtest -n 0 --json: refused: the bd CLI is sealed while a non-cli Core…
PROBE fake  LegacyTaskBeads("")        core          1
PROBE fake  LegacyTaskBeads(dir)       SEALED        bd list --all -n 0 --label kind:task --json: refused: the bd CLI is sealed while a non-cli Core is installed (…
PROBE fake  RefuseLegacyTasks("")      core(err)     1 bead(s) still labelled kind:task, which mugicrew no longer reads: run `mugicrew doctor fix` to relabel them …
PROBE fake  RefuseLegacyTasks(dir)     SEALED        bd list --all -n 0 --label kind:task --json: refused: the bd CLI is sealed while a non-cli Core is installed (…
PROBE fake  RelabelLegacyTasks("")     SEALED        relabel ws-task: bd update ws-task --remove-label kind:task --add-label kind:errand: refused: the bd CLI is se…
PROBE fake  RelabelLegacyTasks(dir)    SEALED        bd list --all -n 0 --label kind:task --json: refused: the bd CLI is sealed while a non-cli Core is installed (…
PROBE fake  LatchOf                    core          false
PROBE fake  NewLatch                   SEALED        bd create --type task --labels kind:latch,drafted-by:ws-ch.2 --status deferred --external-ref mr:1 --no-inheri…
PROBE fake  Blocks                     core          <nil>
PROBE fake  NewSurgeryOn               core          ws-cp.2
PROBE fake  NewSurgery                 core          bdct-1.1 bdct-1
PROBE fake  NewSignal                  core          bdct-1
PROBE fake  NewErrand                  SEALED        bd create --type task --labels kind:errand,drafted-by:ws-cp.1 --status deferred --no-inherit-labels --deps dis…
PROBE fake  NewOffshoot                SEALED        bd create --type task --labels kind:signal,drafted-by:ws-cp.1 --status deferred --no-inherit-labels --title t …
PROBE fake  EditChartBody              SEALED        bd update ws-ch --description ## Destination  x  ## Notes  ## Decisions-so-far  - x  ## Not-yet-specified  ## …
PROBE fake  FinishChart                core(err)     chart finish: survey ws-ch.1 has no notes; write the settled decisions with bd update --notes first
PROBE fake  ReworkApproval             core(err)     approval rework: at least one --critique file (a Checkpoint) or --grilling/--research file (a Chart) is requir…
PROBE fake  AdoptChain                 core(err)     bdtest: ADR 0070 violation: SetField ws-sig runs under no Serializer
PROBE fake  ReleaseChain               core(err)     initiative release ws-sig refused: not a member of an Initiative:   ws-sig
PROBE fake  Retire                     core          <nil>
PROBE fake  Carry                      core          []
PROBE fake  LiveHead                   core          ws-sig
PROBE fake  EndedSkips                 core          0
PROBE fake  Obsolete                   core          <nil>
PROBE fake  SupersedeDefog             core          <nil>
PROBE fake  RollbackTarget             core          
PROBE fake  LoadLineage                core          true
PROBE fake  Claim                      core          <nil>
PROBE fake  Unclaim                    core          <nil>
PROBE fake  Pause                      core          <nil>
PROBE fake  Unpause                    core          <nil>
PROBE fake  Close                      core          <nil>
PROBE fake  OpenCheckupOn              core          false
PROBE fake  NewCheckupUnder            core          bdct-1
PROBE fake  GraphDir                   SEALED        bd where --json: refused: the bd CLI is sealed while a non-cli Core is installed (bdtest); route this helper t…
PROBE fake  RunIn                      SEALED        bd version: refused: the bd CLI is sealed while a non-cli Core is installed (bdtest); route this helper throug…
PROBE fake  Actor                      core          bdtest false
```

The probe confirms the helpers research's list by running it: `NewErrand`,
`NewOffshoot`, `NewLatch`, `EditChartBody`, `RelabelLegacyTasks`,
`InProgressAssignedTo` and the directory forms are sealed. `FinishChart` and
`ReworkApproval` stopped on an argument check before their CLI lines
(`bd/chart.go:143`, `bd/rework.go:124,145`), so the probe does not show them sealed; the
source does. These are bd-package ports, not fake gaps, but they gate tests:

| sealed binding | root seam | tests using the seam |
|---|---|---|
| `NewLatch` | `newLatch` | 13 (`main_test.go`) |
| `RefuseLegacyTasks(".")` | `refuseLegacyTasks` | 6 (`main_test.go`) |
| `NewErrand` | `newErrand` | 2 (`errandnew_test.go`) |
| `NewOffshoot` | `newOffshoot` | 2 (`offshoot_test.go`) |
| `EditChartBody`, `FinishChart`, `ReworkApproval`, `RelabelLegacyTasks` | `editChart`, `finishChart`, `reworkApproval`, `relabelLegacyTasks` | 1 each |
| `InProgressAssignedTo`, `LegacyTaskBeads(root)` | `doctorBareClaims`, `doctorLegacyTasks` | 57 and 61 (§6.3) |

56 of the 76 tests on a no-directory bead-level seam stub none of the six sealed
bindings above it in the table and could move before any bd work lands.

### 6.3 The directory-taking reads

Four root sites pass a directory: `doctorBareClaims(root, bare)` (`doctor.go:402`),
`doctorLegacyTasks(root)` (`doctor.go:430`), `refuseLegacyTasks(".")` (`main.go:968`)
and `relabelLegacyTasks("")` (`errandnew.go:61`). The Core has no directory argument
(`bd/legacytask.go:24`), so the first three are sealed under any non-cli core.

- 61 tests use `doctorLegacyTasks` through `doctorWS`'s nil stub and 53 use
  `doctorBareClaims` at its production binding. What they need depends on the open
  grilling "What do doctor's two bead reads from the repo root become when bd.Core takes
  no directory?". If both read the cwd's graph through the Core, the floor answers both
  with an empty list and `doctorWS` loses three lines; the 53 tests then see an empty
  claim list where today they see a failed read. If both stay directory-taking seams,
  the 66 doctor tests do not change.
- `refuseLegacyTasks(".")` is the root's own call and is not in that grilling's text,
  which names the loop's call at `loop/loop.go:209`. With the var gone and the argument
  unchanged, the five loop-start tests of §2 fail on the sealed error. With `""` the
  floor answers nil (probe: `PROBE floor RefuseLegacyTasks("") core <nil>`).

### 6.4 Failure injection

`FailOn(verb, id, err)` keys on a Core method and a bead id, `*` for any
(`bd/bdtest/bdtest.go:98-103,142-153`). The root's stubs inject these failures:

| stub failure | where | on the fake |
|---|---|---|
| a bead that does not exist (`showBead` returning "not found") | `latchWorkspace` (`main_test.go:3014-3016`), `transcriptWorkspace`, `offshootWorld`, `fakeProbeLand` | not seeding it: `Show` returns bd's not-found text (`bdtest.go:180-183`) |
| a failed create (`latchFake.createErr`, `checkupWorld.newErr`, `fakeNewErrand`'s `err`) | `main_test.go:3171,3176`, `checkup_verb_test.go:98`, `errandnew_test.go:13-20` | `FailOn("Create", "*", err)`; each test runs one create |
| a failed carry, and a failed live-head read with the first `Show` succeeding | `TestRunDuplicateCarries` (`main_test.go:4124,4131`) | `FailOn("AddEdge", …)` and `FailOn("Show", "<original>", …)`; `duplicate_fake_test.go:180` already does the second |
| a failed unclaim or unpause | `runStub` (`run_verb_test.go:27-28`) | `FailOn("Unclaim", id, …)`, `FailOn("RemoveLabel", id, …)` |
| **bd refusing an ordered create by class** (cycle, type clash, hierarchy) | `TestSignalOffshoot` (`offshoot_test.go:64-66,91-93`), scripted as three error strings that `bd.CarrySkipReason` classifies (`bd/succession.go:832-843`) | the fake refuses a bad `AddEdge` in bd's `dep add` wording (`bdtest.go:504`); whether its `Create` with `Deps` refuses in the wording `CarrySkipReason` reads is one of the two contract rows the helpers research says are owed (`bd-helpers-root-cli-paths-and-core-wrappers.md` §4) |

Only the last row is a gap, and the helpers research already carries it.

### 6.5 Fixtures a seeded graph must express

- **Lineage.** Ten `stats_test.go` tests hand `statsLineage` a `bd.NewLineage(rows)`
  built from raw edge rows (`stats_test.go:85-88,292,386,421`). `bd.LoadLineage` runs on
  the fake through `Skeleton`, which carries edges, kind and created time
  (`bdtest.go:364-402`, `bd/skeleton.go:17-34`). Each fixture becomes seeded beads with
  `Parent` and edges.
- **Serialized writes.** `AdoptChain` on the fake fails with no Serializer (probe
  above). `TestRunInitiativeAdoptRelease`, and the tests of the ten read-then-write
  sites the write-sites research lists
  (`docs/research/root-write-sites-and-the-claim-or-lock-each-runs-under.md`), must seed
  the bead `bdtest.Claimed` or run under the class the open research "What write class
  does each root read-then-write site under no claim take?" rules.
- **Cross-seam order.** The two checkup tests of §5.1 need the session `Launch` record
  and the graph's end state asserted separately, as tui's four did
  (`tui-tests-bd-stubs-and-bdtest-gaps.md` §6.6).

### 6.6 The bootstrap seams

`initBD`, `graphDir` and `doctorActor` stay vars. 78 tests use one through a stub and
nothing changes for those. Two facts follow from the floor:

- `bd.RunIn` and `bd.GraphDir` are sealed under the floor (§6.2), so a test that leaves
  either at its production binding fails. Only `TestInitRealBd` does (§7).
- `bdtest.New` pins the actor (`bdtest.go:49`); a floor in `TestMain` needs its own
  `bd.PinActor`, as tui's has (`tui/live_test.go:79`), or `bd.Actor()` runs its CLI
  probe. `TestRequireGraphPinsBeadsActor` already pins it itself (`main_test.go:197,211`).

## 7. Tests that touch git, the land lock or real bd

- **No root file takes the land lock** (`grep -n "WithLandLock\|LandLock\|bd\.Under"`
  over the root's non-test files finds nothing), and **the root's `TestMain` enters no
  scratch repo**: the package's tests run with the cwd in `apps/mugicrew/` of the
  checkout unless a test chdirs.
- **`gittest.InScratchRepo` is called in two places**, both because a chopper helper
  takes the real land lock (`chopper/checkup.go:108,168`):
  `checkupWorld.wire` (`checkup_verb_test.go:27`) and `closeWorld.run` (`:129`), 8 tests.
- **Helpers that already build their own scratch repo**: `doctorWS`
  (`doctor_test.go:25-33`), `initWS` (`init_test.go:30-36`), `intakeWorkspace` under
  `latchWorkspace` (`main_test.go:2886-2889`, no chdir; it stubs `git.RepoRoot`),
  `transcriptWorkspace` (`transcript_verb_test.go:22-26`), and
  `TestSignalTriageRunsLuffySiteUnderItsClaim`, which cuts `chart/bdct-1` in a temp repo
  (`signal_triage_claim_test.go:219-237`).

What needs a scratch repo after the move, because the var goes and bd's own function
runs:

| test | why |
|---|---|
| `TestRunChart` (`main_test.go:2145`), `TestRunChartFinish` (`:2172`) | `bd.EditChartBody` and `bd.FinishChart` take `git.WithLandLock` inside (`bd/chart.go:27,89`); both tests stub the var today and neither chdirs |
| any test of a site the open write-class research puts under the land lock | upper bound: the tests of the ten read-then-write sites, 23 tests (`newLatch` 13, `retireBead` 2, `newErrand` 2, `newOffshoot` 2, and one each for `newSurgeryOn`, `adoptChain`/`releaseChain`, `supersedeBead`, `reworkApproval`) |
| a test that reaches `bd.NewSurgery` | it cuts a `checkpoint/<id>` branch (`bd/bd.go:325-329`); no test reaches it today (§1) |

A package-wide `gittest.EnterScratchRepo` in `TestMain`, as tui has
(`tui/live_test.go:50`), covers all three rows. It also moves the cwd of every test that
reads a repo file by relative path; the 18 files with no bd reach (`site_test.go`,
`npm_manifests_test.go`, `pages_workflow_test.go` and others) were not checked for that.

**Real bd.** Two tests drive real bd on a scratch graph and pass today (3.3 s and 7.8 s):

- `TestInitRealBd` (`init_test.go:280`) unsets `BEADS_DIR` (`:289-290`) and runs
  `mugicrew init` through `initBD` and `graphDir` at their production bindings.
- `TestRelabelLegacyTasksRealBd` (`doctor_legacytask_test.go:75`) points `BEADS_DIR` at
  a temp dir (`:80`), seeds with `exec.Command("bd", …)` (`:83`) and runs
  `relabelLegacyTasks`.

Both fail under a floor (§6.1) unless they restore `bd.CLI()`.

## 8. Size against the ceiling

Earlier phases, from `git show --numstat`:

| | total | `_test.go` | non-test `.go` | migrated tests |
|---|---|---|---|---|
| phase 3, a0d9eb7e (nami, luffy) | +3,350 / −2,511 | +2,700 / −2,207 | +611 / −303 | 276: at most 8.6 added, 8.0 removed per test |
| phase 5, b3b7afe0 (jinbe, narrowed) | +3,339 / −2,103 | +2,764 / −1,832 | +573 / −269 | 245: 10.6 added, 7.3 removed per test |
| phase 6, fbff2b76 (tui) | +3,222 / −1,821 | +2,280 / −1,382 (tui +1,389 / −1,162; bd +796 / −219; other +95 / −1) | +940 / −437 (bd +772 / −235; tui +112 / −181; other +56 / −21) | 319 bd-using tui tests: 4.4 added, 3.6 removed per test |

The first two rows and their rates are from
`tui-tests-bd-stubs-and-bdtest-gaps.md` §8; the third is measured here
(`git show --numstat --format= fbff2b76`), over that doc's count of 319.

Applied to the root. The first row is counted; the rest are assumptions and none was
measured by converting a test:

| part | basis | added | removed |
|---|---|---|---|
| 76 tests that stub a no-directory bead-level seam (1,741 lines of test funcs in 10 files) | 4.4 to 10.6 added and 3.6 to 8.0 removed per test | 330 to 810 | 270 to 610 |
| 21 `fakeBd` tests (762 lines) | 9 convert at the same rates; the 12 others change a line or two each, or nothing if `fakeBd` stays for the loop children | 40 to 120 | 30 to 100 |
| 6 `refuseLegacyTasks` tests, 2 real-bd tests | a line or two each | 10 to 20 | 5 to 10 |
| 66 doctor tests | 0 if the two reads stay directory seams; `doctorWS` loses 3 lines and about 10 tests seed a claim or a `kind:task` bead if they move to the Core | 0 to 110 | 0 to 80 |
| the helpers | the bd half of the 16 helpers of §3 (about 150 lines), `fakeBd` and `bdLog` (31 lines), the `TestMain` stub line; a floor, a pin and perhaps a scratch repo in `TestMain`, and one or two shared seed helpers | 30 to 150 | 60 to 150 |
| 10 tests already on a fake | `deferStubs` (`duplicate_fake_test.go:33-37`) goes; nothing else | 0 | 5 |
| **the root's tests** | | **about +0.4k to +1.2k** | **about −0.4k to −1.0k** |
| `bd/` non-test, contract rows included | helpers research §6 | about +130 | about −70 |
| root non-test | helpers research §6 | about +80 | about −130 |
| **whole Checkpoint, bd's own tests not sized** | | **about +0.6k to +1.4k** | **about −0.6k to −1.2k** |

A hard upper bound for the test side: if every line of the 76 stub tests and the 21
`fakeBd` tests were rewritten, that is 2,503 lines each way. With the helpers research's
figures the Checkpoint would still be about +2.7k / −2.7k.

**The estimate is under the ceiling of roughly +4k / −3.3k in every case**, at about a
third of it at the high end. The root has a quarter of tui's bd-using tests, no new Core method
and no mirror. One Checkpoint holds.

## Open questions / gaps

- **Raised as a grilling on the Chart:** "What do the root's PATH-stub bd tests, its
  real-bd tests and its re-exec children do about bd once TestMain installs a floor?".
  It carries §4 (the eight `fakeBd` tests that fail under a floor), §7 (the two real-bd
  tests the sealed bootstrap seams fail) and §5.2 (the eight re-exec tests whose child
  reaches bd, one of them through the ambient real bd). No primary source decides any of
  the three.
- **No prototype is raised.** No shared helper approaches `stubActions` (§3).
- **No sizing grilling is raised.** The estimate is under the ceiling (§8).
- **`refuseLegacyTasks(".")` at `main.go:968`** is a fifth directory-passing site in
  scope. The grilling "What do doctor's two bead reads from the repo root become when
  bd.Core takes no directory?" names the loop's call, not the root's. Passing `""` runs
  on the Core today (§6.3); whether `.` and `""` can resolve different graphs is the same
  unanswered point that grilling records.
- **The estimate is not measured.** §8 scales three earlier phases' per-test rates. No
  root test was converted, and bd's own tests for the three ported creates are not sized
  here or in the helpers research.
- **Which tests need a scratch repo** depends on the open research "What write class
  does each root read-then-write site under no claim take?"; §7 gives two certain tests
  and an upper bound of 23 more.
- **A package-wide scratch repo's effect on the 196 tests that reach no bd** was not
  checked (§7).
- **What the 53 doctor tests assert about the bare-claims row** once the read succeeds
  with an empty list was not read test by test (§6.3).
- **Other packages under the floor.** The root's tests reach bd inside luffy, session,
  loop and chopper (§4, §5.2 and the fake rows of §2). The floor run found no failure
  there beyond the eight `fakeBd` tests, but it ran with every stub still installed.
- **Limits of the counts.**
  - Each test ran alone, so an effect of one test on the next is not observed.
  - A "use" is a production read of the seam, including handing it on as a value
    (`bd.ListAll` at `run_verb.go:161`).
  - A struct seam's use is counted when the struct is read, not per field called.
  - The static reach follows methods by bare name; `closeWorld.run` was corrected by
    hand, and "213 tests reach an assignment" still includes its 51 false reaches.
  - §5.1's sort was read by hand from a regex shortlist of 33 tests; a test that
    asserts order without `slices.Equal`, `reflect.DeepEqual` or a joined string would
    be missed.
  - The probe ran with a failing `bd` shim on `PATH`; the two real-bd tests were re-run
    without it.
