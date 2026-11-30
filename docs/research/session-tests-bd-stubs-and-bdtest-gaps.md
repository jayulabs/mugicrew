# The session package's tests: which reach bd, through which rig, and what bdtest lacks to seed them

Status: Research (input to the Spec of Chart "session reaches bd only through bd.Core, its tests seeding a bdtest graph", mc-5bg93.39)
Date: 2026-11-29
Bead: mc-5bg93.39.4

## Purpose

The Chart moves the session package onto the rig the root just took: its bead-level bd
re-export vars are deleted, its tests seed a per-test `bdtest` fake, and `TestMain`
installs the sealed floor and the shared bd fence of ADR 0461
(`docs/adr/0461-mugicrew-root-tests-run-on-a-sealed-floor-behind-a-shared-bd-fence.md`).
This doc counts which of session's tests reach bd at runtime, and through what. It
reports which tests fail once `TestMain` installs the floor and fence. It shows how
the tmux and HITL-run tests split their bd half from their tmux, git and process half.
It lists the tests that assert a call order, the shared helpers, what bdtest lacks, and
how the CREW.md backstop fork trap applies here. It closes with a size estimate against
phase 3's ceiling of roughly +4k / −3.3k. The shape follows
`docs/research/root-tests-bd-stubs-and-bdtest-gaps.md`.

Method, all on this tree at `c287e1b5` (`go version go1.26.7 linux/amd64`,
`bd version 1.3.0 (dev)`, `CGO_ENABLED=0`). Paths are relative to `apps/mugicrew/`. The
tools were throwaway and lived in `/tmp/sessscan`. Nothing but this doc is committed.

- **Static scan.** A `go/ast` pass over `session/*.go`. It lists every package-level var
  whose initializer names a `bd.X` value. For each `Test*` func it follows same-package
  test helpers to the vars they assign, counting both `x = …` and `&x` (the generic
  `swapSeam(t, &x, v)`, `session/raisepublish_test.go:34-39`). Methods are followed by
  bare name.
- **Runtime probe.** A `go test -overlay` build. Each of the 54 production uses of those
  vars in `session/*.go` became `probeSeam("x", x)(…)`. That includes the three passed as
  values at `session/raisepublish.go:131`. `probeSeam` logs whether the value is the
  binding the var held at package init ("prod") or anything else ("stub"). The same
  overlay logs every bd CLI exec attempt at `bd/bd.go:29` (`runIn`) and `bd/draft.go:47`
  (`runBatchOnce`), and every call the fake logs at `bd/bdtest/bdtest.go:142` (`enter`).
  Each line carries the calling chain and the installed Core's type, and lines from a
  re-exec'd child are marked. Each of the 161 tests ran alone (`-test.run '^Name$'`) with
  a `bd` first on `PATH` that logs argv, cwd and `BEADS_DIR` and exits 1.
- **Floor run.** A second overlay replaced `TestMain` with the root's shape
  (`main_test.go:1177-1191`): `bd.PinActor(bdtest.Actor)`, `bdtest.FenceBd("session")`,
  `bd.Use(bdtest.Floor())`, then `m.Run()` and `bdtest.LeakVerdict`. All 161 tests ran
  again, one process each, and then once as a whole package (§6.1).
- **Sealed-CLI probe.** A throwaway test called each bd function session binds, plus
  `session.Swept`, once on a seeded `bdtest.New` graph and once on the floor (§6.2).

## 1. Session's bd seams and what `TestMain` does with them

The package has 161 `Test*` funcs plus `TestMain` (the bead's "162") in 19 test files
(6,175 lines; the `Test*` funcs total 4,735 lines).

`TestMain` (`session/main_test.go:11-15`) sets `SHELL=/bin/sh` and runs. It installs no
Core, pins no actor, puts no fence on `PATH` and enters no scratch repo. The package has
no re-exec branch in `TestMain`. Its one re-exec'd child is the test binary itself,
running `TestLauncherHelper` (§5.2).

The scan finds **29 seams** bound to bd:

| file | seams |
|---|---|
| `session/hitlrun.go:60-66` | `publish` (`bd.Publish`), `showBead` (`bd.Show`), `successorOf` (`bd.SuccessorOf`), `listDrafts` (`bd.Drafts`), `releaseClaim` (`bd.Unclaim`), `updateBead` (`bd.Update`), `tieDrafts` (`bd.TieDrafts`) |
| `session/backstop.go:417-434` | `notBuiltNote` (`bd.NotBuiltNote`), `behindReport` (`bd.BehindMainlineReport`), `conflictKids` (`bd.ChildrenOfKind`), `addBlocker` (`bd.Blocks`), `pauseBead` (`bd.Pause`), `commentBead` (`bd.AddComment`), `fileStranded` (`bd.SpawnOffshootSignalTitledIfAbsent`), `closeBead` (`bd.Close`), `reopenBead` (`bd.Reopen`), `setDescription` (a literal over `bd.Update`, `:434`) |
| `session/integrate.go:26` | `unpause` (`bd.Unpause`) |
| `session/raisepublish.go:16-22` | `specOf` (`bd.SpecOf`), `childrenOfKind` (`bd.ChildrenOfKind`), `gateEdges` (`bd.GateEdges`), `hasEdge` (`bd.HasEdge`), `commentsOf` (`bd.Comments`), `addComment` (`bd.AddComment`), `clearMetadata` (`bd.ClearMetadata`) |
| `session/stranded.go:68-72` | `remnantOf` (`bd.RemnantOf`), `appendLines` (`bd.AppendLines`), `landingsOf` (`bd.LandingsOf`) |
| `session/tmux.go:678-680` | `deleteDrafts` (a literal over `bd.DeleteDrafts(creator, bd.UnderClaim(creator))`) |

The other direct `bd.X` references in session's non-test files are pure helpers over a
bead, a comment list or an error. These are `bd.PausedBy` (`session/backstop.go:113,305`,
`session/integrate.go:113`), `bd.ContextOf` (`session/integrate.go:141,148`), `bd.HasBodyLine` and
`bd.AppendBodyLine` (`session/hitlrun.go:191-192`), `bd.IDs` (`session/raisepublish.go:77`) and
`bd.CarriedByReason` (`session/stranded.go:94,163`). They read no graph.

Per seam. "Tests reaching an assignment" is static. The two runtime columns count tests
whose production code read the seam as a stub and as its own binding. The last column is
§6.2's verdict on the binding.

| seam | tests reaching an assignment | tests using a stub | tests using the production binding | under `bdtest` today |
|---|---|---|---|---|
| `showBead` | 59 | 49 | 5 | core |
| `publish` | 38 | 27 | 1 | core |
| `listDrafts` | 39 | 17 | 1 | core |
| `tieDrafts` | 27 | 16 | 1 | core |
| `childrenOfKind` | 12 | 10 | 0 | core |
| `specOf` | 12 | 10 | 0 | core |
| `pauseBead` | 18 | 10 | 0 | core |
| `deleteDrafts` | 28 | 9 | 0 | core (fake needs the creator claimed) |
| `clearMetadata` | 28 | 8 | 0 | core |
| `reopenBead` | 18 | 8 | 0 | **sealed** (`bd reopen`, `bd/bd.go:976-979`) |
| `successorOf` | 38 | 6 | 0 | core |
| `closeBead` | 18 | 6 | 0 | core |
| `releaseClaim` | 5 | 5 | 0 | core |
| `remnantOf` | 18 | 5 | 0 | core |
| `hasEdge` | 12 | 5 | 0 | core |
| `unpause` | 9 | 5 | 0 | core |
| `addComment` | 12 | 4 | 0 | core |
| `commentsOf` | 12 | 4 | 0 | core |
| `conflictKids` | 18 | 4 | 0 | core |
| `behindReport` | 4 | 4 | 2 | core |
| `addBlocker` | 3 | 3 | 0 | core |
| `fileStranded` | 18 | 3 | 0 | core |
| `gateEdges` | 12 | 3 | 0 | core |
| `notBuiltNote` | 18 | 3 | 0 | core |
| `appendLines` | 3 | 2 | 0 | core; **takes the real land lock** (§6.3) |
| `updateBead` | 2 | 2 | 0 | **sealed** (`bd update`, `bd/bd.go:1018-1029`) |
| `landingsOf` | 18 | 1 | 0 | core |
| `commentBead` | 1 | 1 | 0 | core |
| `setDescription` | 1 | 1 | 0 | **sealed** (`bd update --description`, `session/backstop.go:434`) |

The gap between the first and second columns comes from helpers that stub more than a
test exercises: `stubDrafts`, `stubBackstop` and `newRR`, §3.

## 2. How many tests reach bd, and through what

| group | tests | files |
|---|---|---|
| reach a session bd seam, a bd Core call or a bd exec (in process or in a child) | **66** | 13 |
| of those, through a stub a test or helper installed | 60 | 9 |
| on a `bdtest` fake already | 3 | 2 |
| through a PATH-stub `bd` script, exec'ing bd in process | 1 | 1 |
| **through a production binding that execs the bd CLI against the live graph** | **5** | 4 |
| only in a re-exec'd child | **0** | — |
| reach none of the above | 95 | — |

A test can sit in several rows. The 66 tests' funcs total 2,317 lines. The 60 stub
tests' funcs total 2,120 lines.

- **Already on a fake.** `TestSweptRoutesThroughFake` (`session/swept_fake_test.go:12`), and
  `TestDefogTailsTieDraftsToTheirSession` and `TestDefogDiscoveredFromIsNoPivotNorCarrier`
  (`session/tiedefog_test.go:17,64`). They seed `bdtest.New` and leave every seam at its
  binding. `TestDefogTailsTieDraftsToTheirSession` is the one test that reads the
  fake's `Calls()` (`session/tiedefog_test.go:37,53-58`), to count `AddEdge` writes.
- **The PATH stub.** `TestHITLLaunchByteBudget` (`session/budget_test.go:29-35`) writes a
  `bd` script that prints one fixed JSON list for every command, and puts it first on
  `PATH`. The reads it answers are in luffy, nami and zoro's `Launch`, not in session.
  The probe logged eleven of them (`show ws-rwch.12`, `dep list … -t blocks|related|discovered-from|caused-by`,
  `list --all -n 0`), with chains such as
  `bd.Show < luffy.Luffy.Launch < session.TestHITLLaunchByteBudget` and
  `bd.PivotCheckpoint < zoro.pivotTargets < zoro.Zoro.Launch`.
- **The live graph, today.** Five tests reach the bd CLI in process through a seam left
  at its production binding. They run with the devShell's `BEADS_DIR`, which is the real
  Bead Graph. Pinned shim lines:

  ```
  show mc-x --json	cwd=…/apps/mugicrew/session	BEADS_DIR=<repo>/.beads
  comments mc-b --json	cwd=…/apps/mugicrew/session	BEADS_DIR=<repo>/.beads
  show ws-cp --json	cwd=…/apps/mugicrew/session	BEADS_DIR=<repo>/.beads
  show ws-cp --json	cwd=/tmp/…/TestIntegrateInNestedReplaysFromTheCutRef2004801166/001	BEADS_DIR=<repo>/.beads
  ```

  | test | seam at its binding | call site |
  |---|---|---|
  | `TestAutoExitClock` (`session/session_test.go:173`) | `showBead` | `autoExitClock` restoring the bar (`session/hitlrun.go:487`) |
  | `TestBackstopLiftsNotBuilt` (`session/backstop_test.go:170`), `TestBackstopPausesNotBuilt` | `behindReport` (`bd.Comments`) | `behindMainline` (`session/backstop.go:246-247`); `stubBackstop` stubs `notBuiltNote` but not `behindReport` (`session/backstop_test.go:160-163`) |
  | `TestIntegrateByHumanPrintsTheCloseHint` (`session/integrate_test.go`), `TestIntegrateInNestedReplaysFromTheCutRef` (`session/nested_test.go`) | `showBead` | `subjectContext` reading the parent (`session/integrate.go:140-149`) |

  All five are reads, and every one passes with the shim's exit 1. Each turns a failed
  read into a default. The `mc-` ids are the live graph's own prefix, so a real `mc-x`
  or `mc-b` in it would feed these tests real data.

### 2.1 Per file

| file | tests | reach bd | via an installed stub | via a production binding | on a `bdtest` fake | PATH stub | exec the bd CLI in process (live graph) | stubs installed, no bd reached |
|---|---|---|---|---|---|---|---|---|
| backstop_test.go | 14 | 14 | 14 | 2 | 0 | 0 | 2 | 0 |
| budget_test.go | 1 | 1 | 0 | 0 | 0 | 1 | 0 | 0 |
| chartland_test.go | 1 | 1 | 1 | 0 | 0 | 0 | 0 | 0 |
| hitlhook_test.go | 10 | 0 | 0 | 0 | 0 | 0 | 0 | 1 |
| integrate_test.go | 9 | 3 | 3 | 1 | 0 | 0 | 1 | 3 |
| nested_test.go | 6 | 2 | 1 | 1 | 0 | 0 | 1 | 1 |
| raisepublish_test.go | 14 | 14 | 14 | 0 | 0 | 0 | 0 | 0 |
| session_test.go | 9 | 3 | 2 | 1 | 0 | 0 | 1 | 0 |
| stranded_test.go | 2 | 1 | 1 | 0 | 0 | 0 | 0 | 0 |
| swept_fake_test.go | 1 | 1 | 0 | 1 | 1 | 0 | 0 | 0 |
| tiedefog_test.go | 2 | 2 | 0 | 1 | 2 | 0 | 0 | 0 |
| tmux_test.go | 64 | 24 | 24 | 0 | 0 | 0 | 0 | 1 |
| f1menu_tmux_test.go, follow_test.go, launcheronly_test.go, main_test.go, nestedprefix_test.go, selfexe_test.go, tui_tmux_test.go | 29 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| **total** | **161** | **66** | **60** | **7** | **3** | **1** | **5** | **6** |

The last column is tests that install a stub and reach no bd: `TestHitlRunExportsPane`,
`TestHitlRunArgvFileFailure`, three integrate refusal tests, and
`TestCutTreeWithNoReposReadsOneConfigAndNoBead`. The last asserts the stub is *never*
called (`session/nested_test.go:25-27`), a no-read check that becomes an empty `Calls()` on
a fake.

## 3. The shared helpers and which half is bd

| helper | tests reaching it (files) | tests using its bd stubs | bd seams it stubs | what else it sets up |
|---|---|---|---|---|
| `stubDrafts` (`session/tmux_test.go:152-187`) | 26 (3: tmux, session, hitlhook) | 24 | `publish`, `deleteDrafts`, `showBead` (a parentless grilling), `successorOf`, `listDrafts`, `tieDrafts`, `clearMetadata` | tmux seams `markClosing`, `returnViewers`, `endSession`, and `hupGrace` (`:164-168`), **logged into the same `calls` list as `publish` and `delete`** (`:166-167,172-176,183`) |
| `stubBackstop` (`session/backstop_test.go:95-165`) | 18 (2: backstop, tmux) | 18 | `pauseBead`, `showBead`, `reopenBead`, `fileStranded`, `closeBead`, `remnantOf`, `landingsOf`, `conflictKids`, `notBuiltNote` | the process seam `integrateIn` (`:138-144`), git seams `abortRebase`, `deleteBranch`, `trailerCount`, `landStrategy`, and `landedFacts`, **all logged into the caller's `did` list** beside the bd writes |
| `newRR` (`session/raisepublish_test.go:41-93`) | 12 (1) | 12 | `showBead`, `listDrafts`, `successorOf`, `specOf`, `childrenOfKind`, `hasEdge`, `gateEdges`, `publish`, `commentsOf`, `addComment` | `landedOnMainline` (`luffy.HostLanded`, not bd, `session/raisepublish.go:23`). Its `publish` stub already mirrors a graph: it opens the Drafts, lands the edges and closes the Signal (`:69-81`) |
| `stubIntegrate` (`session/integrate_test.go:16-27`) | 6 (1) | 3 | `unpause` | `integrateGit` |
| inline assignments | about 42 tests (by a regex over test bodies) | — | most in `backstop_test.go` (12) and `tmux_test.go` (17) | — |

**No helper is a rig the size of tui's `stubActions`.** That rig reached 420 tests in 66
files (`docs/research/tui-tests-bd-stubs-and-bdtest-gaps.md` §3-4). Session's widest is
`stubDrafts`: 26 tests in 3 files, seven bd seams, 36 lines. The two that mix bd with
another half in one log are `stubDrafts` (tmux) and `stubBackstop` (process and git).
Together they reach 40 tests (§5.1).

## 4. How the tmux and HITL-run tests split their bd half

- **The real-tmux tests reach no bd.** `tui_tmux_test.go` (10), `f1menu_tmux_test.go`
  (4), `nestedprefix_test.go` (4), `launcheronly_test.go` (4), the four `*RealTmux` tests
  in `hitlhook_test.go` and `TestThrowawayServerDefaultShell` (`session/main_test.go:18`) logged
  no seam read, no fake call and no bd exec. Their non-tmux half is a script standing in
  for the binary through `beadExe` (`session/f1menu_tmux_test.go:86-88`,
  `session/tui_tmux_test.go:399-401,548-550`) or the re-exec'd `TestLauncherHelper` (§5.2).
  Nothing in them changes when the seams go.
- **`hitlhook_test.go`** has 10 tests. Only `TestHitlRunExportsPane` installs a bd stub
  (`stubDrafts`, `session/hitlhook_test.go:165`), and its agent exits non-zero, so no bd
  call runs.
- **The HitlRun tests** are in `tmux_test.go` (`TestHitlRun*`, `TestEnvFileHandoff`,
  `TestArgvFileRoundTrip`, `TestResume`, `TestSurveyDoneRetryConverges`) and
  `session_test.go` (`TestHitlRunAutoExitCleanClose`, `TestAutoExitClockBar`). There are
  19 of them that reach bd, plus 7 `Drop*`/`Start*`/`TestTmuxFailureLeavesNoHandoffFiles`
  tests on `deleteDrafts` and `clearMetadata`. Their
  bd half is `stubDrafts` with per-test overrides of `showBead`, `listDrafts`,
  `releaseClaim` and `updateBead`. Their tmux half is `markClosing`, `returnViewers`,
  `endSession` and `runAgent`, and their git half is `removeWorktree`, all as non-bd vars.
  The two halves are split by var but **joined in one assertion**: `steps` holds
  `"closing …", "return …", "publish …", "remove"` in order (§5.1).
- **The HitlRun-to-Backstop path.** `TestHitlRunBackstopsEffortTree`
  (`session/tmux_test.go:1700-1735`) and three others take both `stubDrafts` and `stubBackstop`.
  They compare `append(*steps, did...)`, which interleaves `publish`, `release`,
  `integrate`, `abort`, `pause` and `delete effort/…` (`:1704-1714,1732`).
- **The backstop tests** (`backstop_test.go`, 14) each call `Backstop` directly with
  `stubBackstop`. Their `did` lists interleave the process step (`integrate`), the tree
  step (`teardown`), git (`abort /wt`, `delete effort/mc-b`) and bd (`pause`, `reopen`,
  `close`, `signal`, `unpause`, `describe`, `edge`).

## 5. Call order, and the tests that re-exec

### 5.1 Tests that assert a recorded call list

A regex shortlist (`slices.Equal`, `reflect.DeepEqual`, `strings.Join` over a recorded
list), read by hand, sorts the bd-reaching tests so:

| how the list is read | tests |
|---|---|
| **order across a bd write and a tmux, git or process seam** | 9 backstop tests: `TestBackstopMapsIntegrateOutcome`, `…LiftsNotBuilt`, `…PausesNotBuilt`, `…OffPin`, `…PausesBehindMainline`, `…WaitsOnStandingRewrite`, `…PausesWhenRewriteEdgeFails`, `…LiftsBehindMainline`, `…LiftsStaleNotBuiltOnBehindMainline` (`session/backstop_test.go:77,189,247,342,588,644,684,699,740`), e.g. `integrate, abort /wt, signal mc-b, close mc-b …, teardown`. 8 HitlRun tests: `TestHitlRunPublishesDrafts`, `…ClosesChartedSignalOnPublish`, `…ClosesSurveyOnPublish`, `…SettlesChartOnCleanExit`, `…SettlesOnCleanExit`, `…BackstopsEffortTree`, `…DiscussionPublishesInitiativeDraft` (`session/tmux_test.go:225,373,450,553,631,1732,2105`) and `TestHitlRunAutoExitCleanClose` (`session/session_test.go:333`), e.g. `closing /s,1,2 %7, return /s,1,2 %7, publish grl.1, remove`. `TestDropOrder` (`session/tmux_test.go:1405-1423`): `kill-session -t =mc-a_2, delete-drafts mc-a.2, remove /wt` |
| **order of two bd calls only** | `TestSurveyDoneRetryConverges` (`session/tmux_test.go:498`): `notes` then `unstamp`. Within the cross-seam lists, bd pairs such as `signal` before `close` and `pause` before `reopen` |
| one entry, or the arguments of one call | `TestStartDeletesGoneSessionDrafts` (`session/tmux_test.go:1148`), `raisepublish_test.go`'s `cleared` and `edgeStrings(g.edges)` (`:279,284,354,388`), `TestIntegrateExitCodesAndPauseLift`'s `unpaused` |
| a list that is not bd | `integrate_test.go:218-228` (`fetch,replace`), `TestDropOrphanNested` (`session/tmux_test.go:1873`), event names, tmux argv |

So **18 tests assert an order that crosses from bd into another seam**. The fake's
`Calls()` records only Core calls (`bd/bdtest/bdtest.go:120-125`), and its order helpers
are bd-only: `CallIndex` (`:127`) and `EdgeBeforeClose` (`:133`). None of these 18 can
keep its assertion as one list after the move. Each would split into the non-bd log plus
the graph's end state, as tui's four did (`root-tests-bd-stubs-and-bdtest-gaps.md` §6.5,
citing `tui-tests-bd-stubs-and-bdtest-gaps.md` §6.6). Or it would keep the cross-seam
order through a hook bdtest does not have (§6.4).

### 5.2 Tests that re-exec

| test | child | bd in the child |
|---|---|---|
| `TestLaunchTUIRealTmux` (`session/tui_tmux_test.go:40-67`) and the `nestedprefix_test.go` cases (`:104-107`) | `os.Args[0] -test.run=^TestLauncherHelper$` in a tmux pane, running `launchTUI` (`session/tui_tmux_test.go:26-33`) | none logged |
| `TestIntegrateInRunsStartupPath` (`session/selfexe_test.go:16-27`) | a shell stub at `selfexe.Stub(stub)` recording argv | none: the stub is a script |
| `TestTmuxLaunchesRunStartupPath` (`session/selfexe_test.go:30-35`) | none; it reads `beadExe()` | — |

**No session test reaches bd only in a child**, and no child logged any probe line. Two
facts differ from the root:

- The child is the test binary going through **the same `TestMain`**. The root's child
  returns from a `MUGICREW_TEST_MAIN` branch before any install (`main_test.go:1148-1156`).
  Session's has no such branch (`session/main_test.go:11-15`). A floor and fence installed in
  `TestMain` would hold in the child too.
- `TestLauncherHelper` ends with `os.Exit(0)` inside the test
  (`session/tui_tmux_test.go:32`). So the child's `m.Run` never returns, and the child skips
  both a `LeakVerdict` and the `os.RemoveAll(guardDir)` that would follow it. Each
  launcher child would leave one `bdguard*` temp dir (`bd/bdtest/realbd.go:29`). A leak
  in the child could not fail the parent either way: the child's stderr is a tmux pane.

## 6. What the floor and the fake lack for session

### 6.1 Installing the floor and fence today: one test fails

Floor run, 161 tests, one process each, with the stubs still installed: **160 pass, 1
fails**. A whole-package run gives the same result and **no leak verdict**
(`bdtest.LeakVerdict("session", …)` printed nothing). Pinned:

```
--- FAIL: TestHITLLaunchByteBudget (0.04s)
    budget_test.go:64: signal: 7188 bytes
    budget_test.go:64: grilling: 7191 bytes
    budget_test.go:55: pivot Launch: zoro.Launch: pivot ws-rwch.12 blocks no Checkpoint
```

The CLI is sealed under the floor (`bd/bd.go:30-32`, `bd/core.go:241-245`), so the PATH
script is never exec'd. The floor's empty `Edges` give zoro no Checkpoint. The test needs
a seeded fake with `ws-rwch.12` blocking a `kind:checkpoint` bead and related to a
`kind:spec` one, and it can drop the script.

The five live-graph tests of §2 pass under the floor. The floor's `Show` returns bd's
not-found text (`bd/bdtest/floor.go:24`) and its `Comments` returns empty (`:28`). Each
of those tests already treats that as its default.

### 6.2 Which bindings run under the fake today

Pinned output of the sealed-CLI probe. The fake rows come from a graph seeded with a
claimed Checkpoint `ws-cp`, a claimed Build `ws-b` under it, a Spec, a Remnant and one
Draft of `ws-b`:

```
PROBE fake  Publish                            core      [ws-d]
PROBE fake  Show                               core      ws-b
PROBE fake  SuccessorOf                        core      false
PROBE fake  Drafts                             core      1
PROBE fake  Unclaim                            core
PROBE fake  Update                             SEALED    bd update ws-b --notes x: refused: the bd CLI is sealed while a non-cli Core is installed (bdtest); route this…
PROBE fake  TieDrafts                          core
PROBE fake  Unpause                            core
PROBE fake  SpecOf                             core      false
PROBE fake  ChildrenOfKind                     core      1
PROBE fake  GateEdges                          core      2
PROBE fake  HasEdge                            core      false
PROBE fake  Comments                           core      0
PROBE fake  AddComment                         core
PROBE fake  ClearMetadata                      core
PROBE fake  RemnantOf                          core      ws-remtrue
PROBE fake  AppendLines(no repo)               core
PROBE fake  AppendLines(scratch repo)          core
PROBE fake  LandingsOf                         core      0
PROBE fake  NotBuiltNote                       core
PROBE fake  BehindMainlineReport               core
PROBE fake  Blocks                             core
PROBE fake  Pause                              core
PROBE fake  SpawnOffshootSignalTitledIfAbsent  core      bdct-1true
PROBE fake  Close                              core
PROBE fake  Reopen                             SEALED    bd reopen ws-d: refused: the bd CLI is sealed while a non-cli Core is installed (bdtest); route this helper th…
PROBE fake  DeleteDrafts(UnderClaim)           core      [ws-d]
PROBE fake  session.Swept                      core      false
```

The floor rows differ only in answering empty or not-found, or refusing a write by name
(`bdtest floor: AddLabels refused: this test seeded no graph (bdtest.New)`). `Update` and
`Reopen` are sealed there too.

**Two bindings are sealed. They are bd-package ports, not fake gaps:**

| sealed binding | session seam | tests using the seam's stub | what the Core already has |
|---|---|---|---|
| `bd.Update(id, args)` runs `bd update` (`bd/bd.go:1018-1029`) | `updateBead` (the Survey's `--notes` append, `session/hitlrun.go:191-192`); `setDescription` (`session/backstop.go:434`) | 2 and 1 | `AppendNotes`, `SetField` / `SetFields` under a Serializer (`bd/bdtest/floor.go:44-46`); `bd.SetDescription(id, body, s)` is already used by `AppendLines` (`bd/remnant.go:75`) |
| `bd.Reopen(id)` runs `bd reopen` (`bd/bd.go:976-979`) | `reopenBead` (`session/backstop.go:428`) | 8 | `Core.Reopen(id, Serializer)` (`bd/bdtest/floor.go:41`), which `bd.Reopen` does not call |

All 27 other bindings run on the Core today. Of the 60 stub tests, 50 use neither sealed
seam's stub and could move before any bd work lands.

### 6.3 The land lock and the cwd

- `bd.AppendLines` takes `git.WithLandLock` (`bd/remnant.go:64-65`, `bd/core.go:199-205`).
  Run on the fake from the package directory ("no repo" row above), it **took the live
  checkout's land lock**, because session's `TestMain` enters no scratch repo and the test
  cwd is `apps/mugicrew/session` of the checkout. Today two tests reach `appendLines`, both
  through a stub. A converted test reaching it needs `gittest.InScratchRepo(t)`
  (`git/gittest/gittest.go:31-38`), or a package-wide `gittest.EnterScratchRepo` in
  `TestMain` as tui has (`root-tests-bd-stubs-and-bdtest-gaps.md` §7). No other session
  binding took a lock in the probe.
- Tests that already build their own repo: `chartland_test.go:22`, `nested_test.go:49`,
  `TestDropKeepsEffortBranch` (`session/tmux_test.go:1763-1790`, git in cwd), and the
  `t.TempDir` of `TestIntegrateInNestedReplaysFromTheCutRef` (shim cwd above). A
  package-wide scratch repo's effect on them was not checked.

### 6.4 Gaps in the fake for session's assertions

| what session's stubs express | where | on the fake |
|---|---|---|
| **an order across bd and a non-bd seam** | the 18 tests of §5.1 | **no hook**: `Calls()` is bd-only (`bd/bdtest/bdtest.go:120-125`), and the `Core` cannot be wrapped short of re-implementing it. The 18 split into a non-bd log plus a graph end state |
| a failed publish (`stubDrafts(t, err)`, `session/tmux_test.go:180,184`), a failed lookup (`errors.New("bd: locked")`, `:353`) | HitlRun tests | `FailOn("Batch", "*", err)` and `FailOn("Show", id, err)` (`bd/bdtest/bdtest.go:98-103`) |
| `stubBackstop`'s `"signal"`, `"close"` and `"bd down"` failures (`session/backstop_test.go:117-130`) | backstop tests | `FailOn("Create", "*", …)`, `FailOn("Close", id, …)` |
| a bead whose parent Checkpoint is closed as swept (`stubBackstop`'s `cpStatus`, `cpReason`, `:131-157`), changed **during** the integrate (`sweep == "during"`, `:140-142`) | `TestBackstopMapsIntegrateOutcome` | `Mutate(id, …)` (`bd/bdtest/bdtest.go:90`) called from the `integrateIn` stub, which stays a non-bd seam |
| `newRR`'s graph mirror: deferred Drafts opened by the batch, edges landed, the Signal closed (`session/raisepublish_test.go:69-81`) | 12 raise tests | the fake's `Batch` does this already (the `Publish` row above opened `ws-d`). `landedOnMainline` stays a luffy seam |
| `deleteDrafts` under `UnderClaim(creator)` (`session/tmux.go:679`) | 9 tests | seed the creator `bdtest.Claimed` (`bd/bdtest/bdtest.go:77`), or the fake refuses the Serializer |

Only the first row is a gap the fake cannot fill by seeding.

## 7. The CREW.md backstop fork trap

`.mugicrew/CREW.md` (apps/mugicrew) records it: `session.Backstop` runs
`os.Executable()` `integrate`, a runaway fork inside a test that re-execs the test
binary. In session:

- `integrateIn` runs `selfexe.Path()` with the one argument `integrate`
  (`session/backstop.go:395-402`). `selfexe.Path` is `os.Executable()` captured at package
  init (`selfexe/selfexe.go:17,20`), so in `go test` it is `session.test`. Pinned:
  `session.test integrate -test.list=.` ignored the flag after the positional argument
  and **ran the whole suite** (it ended `FAIL` on `TestHITLLaunchByteBudget` under the
  floor overlay). A real `integrateIn` in a test is therefore a full-suite child, and
  recursive if any test in it reaches `integrateIn` unstubbed again.
- `HitlRun` calls `Backstop` only when the bead is on an effort tree: a worktree was
  passed, there was no drop, and `onEffort` holds (`session/hitlrun.go:357-372`).
  `onEffort` reads the bead through `showBead`, then `route.OnEffort`
  (`session/hitlrun.go:511-521`, `route/route.go:143-146`). A grilling, Survey, research
  or prototype bead with no parent is no effort (`route/route.go:114,125-126`).
- Today's guard is twofold. `stubDrafts`' `showBead` answers a **parentless** grilling
  (`session/tmux_test.go:169`), so HitlRun tests that pass `--worktree` never reach
  `Backstop`. The four HitlRun tests that route to a Worktree install `stubBackstop`, whose
  `integrateIn` only logs (`session/tmux_test.go:531,605,1722,2092`; `session/backstop_test.go:138-144`). Ten
  HitlRun tests pass `--worktree=/tmp/mugicrew-wt-x/wt`, a path that does not exist, so
  an unstubbed `integrateIn` would fail its `cmd.Dir` rather than fork.
- **What the move changes.** When `showBead` goes, a HitlRun test that seeds a bead with
  a parent of an effort kind (a Build, a grilling under a Chart) and passes a worktree
  reaches `Backstop` unless it keeps `stubBackstop`. `integrateIn` is a process seam, not
  a bd seam, and is not on the list of vars to delete. It stays and stays stubbed. The
  converted tests must keep calling `stubBackstop` (or its non-bd half) wherever the seed
  routes to a Worktree. A `TestMain` default for `integrateIn`, as CREW.md's fix gives
  dispatch, would make that hold for every test.

## 8. Size against the ceiling

Earlier phases, from `git show --numstat`:

| | total | `_test.go` | non-test `.go` | migrated tests |
|---|---|---|---|---|
| phase 3, a0d9eb7e (nami, luffy) | +3,350 / −2,511 | +2,700 / −2,207 | +611 / −303 | 276: at most 8.6 added, 8.0 removed per test |
| phase 5, b3b7afe0 (jinbe, narrowed) | +3,339 / −2,103 | +2,764 / −1,832 | +573 / −269 | 245: 10.6 added, 7.3 removed per test |
| phase 6, fbff2b76 (tui) | +3,222 / −1,821 | +2,280 / −1,382 | +940 / −437 | 319: 4.4 added, 3.6 removed per test |
| root, c287e1b5 | +1,723 / −1,211 | +1,357 / −962 | +366 / −249 (`bd/` +568 / −119 of the total) | 173 bd-reaching: 7.8 added, 5.6 removed per test |

The first three rows are from `root-tests-bd-stubs-and-bdtest-gaps.md` §8. The fourth is
measured here (`git show --numstat --format= c287e1b5`) over that doc's count of 173.

Applied to session. The counts are measured; the rates are assumptions, and no test was
converted:

| part | basis | added | removed |
|---|---|---|---|
| 60 stub tests (2,120 lines of test funcs) | 4.4 to 10.6 added and 3.6 to 8.0 removed per test | 260 to 640 | 220 to 480 |
| `TestHITLLaunchByteBudget` | drop the script, seed four beads | 10 | 6 |
| 5 live-graph tests, 3 fake tests | nothing, or a seed line or two | 0 to 15 | 0 |
| the 18 cross-seam order tests | split one list into a non-bd log and end-state reads; inside the per-test rate above, plus a margin | 0 to 90 | 0 to 40 |
| helpers | the bd half of `stubDrafts`, `stubBackstop`, `newRR`, `stubIntegrate` (about 110 of their 172 lines), one or two seed helpers, and a `TestMain` floor, pin and fence (+15, as `main_test.go:1177-1191`) | 40 to 120 | 100 to 120 |
| **session's tests** | | **about +0.3k to +0.9k** | **about −0.3k to −0.65k** |
| session non-test | 29 seam vars and their comments go (`session/hitlrun.go:56-67`, `session/backstop.go:412-434`, `session/raisepublish.go:13-22`, `session/stranded.go:67-72`, `session/integrate.go:21-27`, `session/tmux.go:676-680`); 54 call sites renamed in place | about +60 | about −100 |
| `bd/` | port `Update`'s two uses and `Reopen` onto the Core (§6.2), with contract and unit tests; not sized by any research | about +50 to +200 | about −10 to −30 |
| **whole Checkpoint** | | **about +0.4k to +1.2k** | **about −0.4k to −0.8k** |

The hard upper bound for the test side: rewriting every line of the 66 bd-reaching test
funcs is 2,317 lines each way, about +2.7k / −2.5k with the rest.

**The estimate is under the ceiling of roughly +4k / −3.3k in every case**, at about a
third of it at the high end. Session has fewer bd-reaching tests than the root (66
against 173) and no rig the size of `stubActions`. Its two sealed bindings already have
Core methods to land on. One Checkpoint holds.

## Open questions / gaps

- **Raised for the Chart's open grilling** "What do session's tmux, HITL-run and re-exec
  tests do about bd once TestMain installs the floor and fence?" (it blocks on this
  research). No primary source decides:
  - the 18 cross-seam order tests (§5.1): whether to split each into a non-bd log plus
    graph end state, or give bdtest a hook that interleaves its calls with a test's own
    log (§6.4);
  - whether `TestLauncherHelper`'s child should get the floor and fence it would inherit
    through `TestMain`, given that it exits inside the test and so skips the verdict and
    the guard-dir removal (§5.2);
  - whether `TestMain` should default `integrateIn` to a refusal, so that a converted
    HitlRun test routing to a Worktree cannot fork the suite (§7).
- **The five live-graph reads** (§2) run against the devShell's real Bead Graph on every
  `go test ./session` today. That is a standing leak, fixed by the fence and floor
  whatever the Chart decides. It may warrant a Signal if the Checkpoint is far off.
- **Which Serializer** `Reopen` (backstop), the Survey notes append and the backstop's
  description write take once ported is not ruled here. The root's write-class research
  covers the root only (`docs/research/root-write-sites-and-the-claim-or-lock-each-runs-under.md`).
- **The estimate is not measured.** §8 scales four earlier phases' per-test rates. No
  session test was converted, and bd's own tests for the two ports are not sized.
- **A package-wide scratch repo's effect** on the tests that build their own repo, or
  that read the package directory by relative path, was not checked (§6.3).
- **Limits of the counts.**
  - Each test ran alone, so an effect of one test on the next is not observed. The
    whole-package floor run gave the same single failure.
  - A "use" is a production read of the seam, counted once per test whatever the number
    of calls.
  - The static reach follows methods by bare name, and the inline-assignment count is a
    regex over test bodies, so both are approximate.
  - §5.1's sort was read by hand from a regex shortlist. A test that asserts order
    without `slices.Equal`, `reflect.DeepEqual` or a joined string would be missed.
  - The probe ran with a failing `bd` shim on `PATH`. `TestHITLLaunchByteBudget`'s own
    script sat ahead of it, so its calls appear in the probe log, not the shim log.
