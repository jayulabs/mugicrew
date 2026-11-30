# tui's tests: which reach a bd var, through which rig, and what bdtest lacks to seed them

Status: Research (input to the Spec of Chart "tui reaches bd only through bd.Core, each keypress write naming its write class, its tests seeding a bdtest graph", mc-5bg93.26)
Date: 2026-11-29
Bead: mc-5bg93.26.4

## Purpose

The Chart settled that tui's bd re-export vars are deleted and that its tests seed a
bdtest graph and assert its end state. This doc counts which of tui's tests actually
depend on a bd var, per rig and per file. It splits each mixed rig into its bd half and
the half that stays a var, lists the tests that assert a recorded call list, names what
`bd/bdtest` lacks for each group, lists the tests that would need a git scratch repo, and
sizes the package against phase 3's Checkpoint (a0d9eb7e). The shape follows
`docs/research/jinbe-tests-bd-stubs-and-bdtest-gaps.md` (Workspace root).

Method, all on this tree at `e9110779` (`go version go1.26.7 linux/amd64`,
`bd version 1.3.0 (dev)`). Paths are relative to `apps/mugicrew/`. The tools were
throwaway and lived in `/tmp/tuiscan`; nothing but this doc is committed.

- **Static scan.** A `go/ast` pass over `tui/*.go`. It lists every package-level seam var
  by the package its initializer names. For each `Test*` func it follows same-package
  helpers (calls, function values and tables of helpers) to the vars they assign, where
  "assign" is `X = …` or `&X` (the generic `seam(t, &X, v)` helper,
  `tui/graphforms_test.go:52-57`).
- **Runtime probe.** A `go test -overlay` build in which each of the 150 production uses
  of a seam var `X` became `probeUse("X", X)`. The probe records the var, the test on the
  calling stack, and whether the value is the one in place when `TestMain` reached
  `m.Run()` ("default") or one a test installed since ("stub"). A "use" is a read of the
  var in production code: a call, or handing it to another package as a seam value. All
  1,349 tests ran; one failed, a timing assertion under a load average near 90
  (`initstab_test.go:415: initStatsOf over 3208 beads took 135.011227ms, want < 50ms`).
  One load ran off its test's stack (`tui.spinCmds.func1`) and is not attributed.
- **Shim.** The probe ran with a `bd` on `PATH` that logs its argv and exits 1, so a test
  that escapes to the real CLI shows up by name.
- **Sealed-CLI probe.** A throwaway test package installed `bdtest.New` and called every
  bd function tui binds (§6.1).

## 1. tui's bd seam vars and what `TestMain` does with them

The scan finds 108 seam vars in tui's non-test files. 42 bind bd: the 41 re-exports plus
the `refuseLegacy` closure (`tui/live.go:105`). That matches the count in
`docs/research/bd-helpers-tui-cli-paths-and-core-wrappers.md` §1.1-1.2 (on
`chart/mc-5bg93.26`). `readContains` (`tui/live.go:63`) names `bd.Bead` only in its
signature and is a contexts seam.

`TestMain` (`tui/live_test.go:29-81`) re-assigns 26 of the 42 before `m.Run()`:

- 15 read stubs: `listAll`, `listOpen`, `defaultIDs`, `listByID`, `listComments`,
  `rollupLineage`, `listChildren`, `listDependents`, `listWithAncestors`, `listSubtree`,
  `searchClosed`, `readKinds`, `readRefs`, `readReady`, `refuseLegacy`
  (`live_test.go:34-47,53-54,60`). Five of them read the global `mirrorBeads`
  (`listAll`, `defaultIDs`, `listByID`, `listSubtree` through `mirrorSubtree`
  at `live_test.go:861-880`, and `readReady` through `fixtureReady`). The rest return
  nil.
- 11 tripwires that return `errors.New("<name> not stubbed")`: `pauseBead`, `newSignal`,
  `newInitiative`, `newSurgery`, `showBead`, `updateBead`, `closeBead`, `adoptChain`,
  `releaseChain`, `addBlocker`, `removeBlocker` (`live_test.go:62-74`).

`mirrorBeads` (`tui/shell_test.go:25`) is not a seeded graph. The `send` helper
overwrites it with the Model's own beads on every message, or with a `loadedMsg`'s beads
(`shell_test.go:27-40`). 221 `loadedMsg{` literals in 65 test files feed it. `send`
also fills an empty `loadedMsg.frontier` from `fixtureReady` (`shell_test.go:33-36`);
that is a message fixture, not a bd var.

16 bd vars keep their production binding through `TestMain`: `hitlClaim`, `hitlUnclaim`,
`holdForeign`, `inProgressBeads`, `initiativesByRef`, `newCheckup`, `newDiscussion`,
`newRetrospective`, `newRollback`, `newSurgeryOn`, `openBeads`, `openCheckupOn`,
`pausedBeads`, `readSpine`, `readyFrontier`, `unpauseBead`.

Per var. "Assignments" are AST counts outside `TestMain`: 174 in `Test*` funcs and 44 in
helpers. Charting's "51 per-test re-assignments in 9 files" undercounts: 94 tests in 28
files assign a bd var inline, most through `seam(t, &X, …)` (147 such calls on bd vars in
22 files; 38 plain `X = …` lines in 13 files). The last column is §6.1's verdict on the
binding.

| var | binding | TestMain default | assignments (in tests / in helpers) | tests using a test-installed stub | tests using TestMain's default | under `bdtest` today |
|---|---|---|---|---|---|---|
| `openCheckupOn` (`checkup.go:19`) | `bd.OpenCheckupOn` | — | 5 / 0 | 5 | 1 (production binding) | core |
| `newCheckup` (`checkup.go:20`) | `bd.NewCheckup` | — | 2 / 0 | 2 | 1 (production binding) | sealed (CLI) |
| `listComments` (`comments.go:12`) | `bd.Comments` | stub (`live_test.go:39`) | 9 / 2 | 7 | 0 | core |
| `listWithAncestors` (`demand.go:16`) | `bd.ListWithAncestors` | stub (`live_test.go:44`) | 0 / 1 | 4 | 1 | core |
| `listSubtree` (`demand.go:17`) | `bd.ListSubtree` | stub (`live_test.go:45`) | 1 / 1 | 16 | 8 | sealed (CLI) |
| `listChildren` (`demand.go:18`) | `bd.ListChildren` | stub (`live_test.go:42`) | 1 / 1 | 9 | 21 | core |
| `listDependents` (`demand.go:19`) | `bd.DependentIDs` | stub (`live_test.go:43`) | 2 / 0 | 2 | 36 | core |
| `newDiscussion` (`discussion.go:27`) | `bd.NewDiscussion` | — | 6 / 0 | 4 | 0 | sealed (CLI) |
| `rollupLineage` (`drawerrollup.go:18`) | `bd.LoadLineage` | stub (`live_test.go:40`) | 1 / 2 | 2 | 56 | sealed (CLI) |
| `newSignal` (`graphforms.go:36`) | `bd.NewSignal` | error "not stubbed" | 7 / 0 | 4 | 0 | sealed (CLI) |
| `newInitiative` (`graphforms.go:37`) | `bd.NewInitiative` | error "not stubbed" | 5 / 0 | 3 | 0 | sealed (CLI) |
| `initiativesByRef` (`graphforms.go:38`) | `bd.InitiativesByRef` | — | 2 / 0 | 2 | 0 | core |
| `newSurgery` (`graphforms.go:39`) | `bd.NewSurgery` | error "not stubbed" | 3 / 1 | 4 | 0 | sealed (CLI) |
| `newSurgeryOn` (`graphforms.go:40`) | `bd.NewSurgeryOn` | — | 1 / 1 | 2 | 0 | core |
| `updateBead` (`graphforms.go:41`) | `bd.Update` | error "not stubbed" | 13 / 3 | 17 | 0 | sealed (CLI) |
| `closeBead` (`graphforms.go:42`) | `bd.Close` | error "not stubbed" | 14 / 0 | 11 | 0 | core |
| `adoptChain` (`graphforms.go:43`) | `bd.AdoptChain` | error "not stubbed" | 4 / 0 | 2 | 0 | sealed (CLI) |
| `releaseChain` (`graphforms.go:44`) | `bd.ReleaseChain` | error "not stubbed" | 5 / 0 | 4 | 1 | sealed (CLI) |
| `addBlocker` (`graphforms.go:45`) | `bd.AddBlocker` | error "not stubbed" | 2 / 0 | 1 | 0 | sealed (CLI) |
| `removeBlocker` (`graphforms.go:46`) | `bd.RemoveBlocker` | error "not stubbed" | 2 / 0 | 1 | 0 | sealed (CLI) |
| `newRollback` (`history.go:38`) | `bd.NewRollback` | — | 7 / 0 | 4 | 0 | sealed (CLI) |
| `listAll` (`live.go:48`) | `bd.ListAll` | stub (`live_test.go:34`) | 4 / 4 | 7 | 30 | core |
| `listByID` (`live.go:49`) | `bd.ListByID` | stub (`live_test.go:38`) | 17 / 4 | 40 | 84 | core |
| `defaultIDs` (`live.go:50`) | `bd.DefaultIDs` | stub (`live_test.go:37`) | 8 / 2 | 67 | 58 | sealed (CLI) |
| `listOpen` (`live.go:51`) | `bd.OpenSet` | stub (`live_test.go:35`) | 18 / 2 | 71 | 76 | core |
| `readRefs` (`live.go:58`) | `bd.RefsAcross` | stub (`live_test.go:53`) | 1 / 1 | 5 | 123 | git, no bd |
| `readReady` (`live.go:59`) | `bd.ReadyAll` | stub (`live_test.go:54`) | 4 / 0 | 2 | 145 | sealed (CLI) |
| `pauseBead` (`live.go:66`) | `bd.Pause` | error "not stubbed" | 2 / 2 | 23 | 8 | core |
| `unpauseBead` (`live.go:67`) | `bd.Unpause` | — | 1 / 2 | 12 | 1 (production binding) | sealed (CLI) |
| `hitlClaim` (`live.go:78`) | `bd.Claim` | — | 2 / 2 | 22 | 0 | core |
| `hitlUnclaim` (`live.go:79`) | `bd.Unclaim` | — | 2 / 4 | 7 | 0 | core |
| `readyFrontier` (`live.go:84`) | `bd.Ready` | — | 1 / 3 | 7 | 0 | core |
| `inProgressBeads` (`live.go:86`) | `bd.InProgress` | — | 1 / 1 | 3 | 0 | core |
| `pausedBeads` (`live.go:87`) | `bd.PausedList` | — | 1 / 1 | 3 | 0 | core |
| `showBead` (`live.go:88`) | `bd.Show` | error "not stubbed" | 6 / 0 | 6 | 0 | core |
| `openBeads` (`live.go:89`) | `bd.OpenList` | — | 1 / 1 | 3 | 0 | core |
| `holdForeign` (`live.go:91`) | `bd.HoldForeign` | — | 3 / 0 | 2 | 0 | core |
| `refuseLegacy` (`live.go:105`) | `bd.RefuseLegacyTasks("")` (closure) | stub (`live_test.go:60`) | 0 / 2 | 3 | 31 | sealed (CLI) |
| `readKinds` (`logsscan.go:72`) | `bd.Kinds` | stub (`live_test.go:47`) | 1 / 0 | 1 | 1 | sealed (CLI) |
| `readSpine` (`retro.go:18`) | `bd.Spine` | — | 7 / 0 | 4 | 0 | sealed (CLI) |
| `newRetrospective` (`retro.go:19`) | `bd.NewRetrospective` | — | 2 / 0 | 2 | 0 | sealed (CLI) |
| `searchClosed` (`search.go:17`) | `bd.SearchClosed` | stub (`live_test.go:46`) | 0 / 1 | 8 | 28 | sealed (CLI) |

## 2. How many tests depend on a bd var

tui has 1,349 `Test*` funcs in 159 test files (37,634 lines), plus `TestMain`.

| group | tests | files |
|---|---|---|
| use a bd var at runtime | **319** | 69 |
| of those, through a stub a test or rig installed | 174 | 44 |
| of those, only through `TestMain`'s defaults (a refresh through `load`, a drawer read) | 145 | 46 |
| install a bd stub (inline or through a rig) but use no bd var | 305 | 63 |
| neither install nor use one | 725 | — |

In the per-var table of §1, a "test-installed stub" on a var `TestMain` leaves alone
means any value other than the production binding.

Three numbers frame the work:

- **Installing is not using.** 544 tests reach a bd assignment statically, yet only 239
  of them use a bd var. The other 305 take a model builder that calls `stubActions` and
  then only render or route keys.
- **80 tests use a bd var without assigning one.** They are invisible to a grep for
  re-assignments and depend wholly on `TestMain`.
- **Writes are the smaller part.** 93 tests in 32 files use a bd write var (85 through a
  stub); 226 use reads only. The 319 tests' funcs total 6,889 lines of the 27,092 lines
  inside test funcs.

Two tests read a bd var still at its production binding, without calling it (the shim
logged no matching argv): `TestCheckupRefusalIsErrorLine` (`newCheckup`, `openCheckupOn`,
handed to chopper as seam values at `tui/checkup.go:49`) and
`TestDefogActionablePausedAFK` (`unpauseBead`).

One test already seeds a bdtest graph: `TestLaunchForRemnantResolvesTheOwnerByLandedKind`
(`tui/remnantowner_test.go:24-39`). It works without touching a var because
`remnantLaunchOwner` calls `bd.RemnantLanded` and `bd.Show` directly
(`tui/actions_io.go:458,461`).

### 2.1 The tui suite reads the live Bead Graph today

Outside the Chart's scope, but it changes what a package-wide fake buys. The shim logged
211 real `bd` execs in one full run:

```
    210 SHIM bd list --all -n 0 --json
      1 SHIM bd create --dry-run --json --title actor probe --type chore
```

By test: `TestBeadVerbParity` 170, `TestMenuItemRunsLikeItsKey` 40,
`TestDraftDrawerNamesCreatorState` 1. The list is `planWithdraw` at its production
binding (`tui/xdialog.go:86-88`), which reaches withdraw's `listAll = bd.ListAll`
(`withdraw/withdraw.go:191,209`). `planWithdraw` is a withdraw seam and stays a var. The
third exec is bd's actor probe. Without the shim the same run spawned the real
`bd list --all -n 0 --json` against this Workspace's graph (329 process samples of that
argv and no other), and `TestBeadVerbParity` was still running 14 minutes into the run.
Under an installed fake both paths read the fake instead: `bd.ListAll` is on the core
(`bd/bd.go:380`) and `bdtest.New` pins the actor (`bd/bdtest/bdtest.go:49`).

## 3. Per rig

"Reach" is static: the tests whose helper chain arrives at the rig. "Use" is runtime: of
those, the tests that used one of the rig's own bd stubs (a var the test did not also
assign inline).

| rig | tests reaching it (files) | tests using its bd stubs | bd vars it stubs (tests using each) | non-bd vars it stubs |
|---|---|---|---|---|
| `TestMain` defaults (`live_test.go:29-81`) | all 1,349 | 145 use only these; 262 use at least one | §1 | 13 others, plus `fenceTmux` |
| `stubActions` (`actions_test.go:34-93`) | 420 (66) | 47 | `hitlClaim` 21, `pauseBead` 23, `unpauseBead` 11, `updateBead` 8, `hitlUnclaim` 5, `readyFrontier` 4 | §4 |
| `claimStubs` (`claims_test.go:15-42`) | 48 (5) | 46 | `defaultIDs` 46, `listOpen` 46, `listByID` 11, `listAll` 3 | `recentsPath` |
| `tierStubs` (`tier_test.go:18-26`) | 16 (2) | 16 | `defaultIDs` 15, `listByID` 15, `listOpen` 15, `listAll` 1 | — |
| `landModel` (`goland_test.go:16-43`) | 16 (1) | 16 | `listSubtree` 16, `listAll` 0 | — |
| `searchModel` (`search_test.go:16-43`) | 9 (1) | 8 | `searchClosed` 8, `listChildren` 8, `listByID` 5 | — |
| `subtreeModel` (`graphsubtree_test.go:14-42`) | 7 (1) | 4 | `listByID` 4, `listAll` 0 | — |
| `stubAncestors` (`demand_test.go:22-27`) | 5 (2) | 4 | `listWithAncestors` 4 | — |
| `slowReads` (`tier_test.go:203-216`) | 4 (2) | 4 | `readRefs` 4 | `readAutoExit`, `readKindProfiles`, `readLandStrategy`, `readPool` (loop), `readMainline` (git) |
| `refusing` (`legacytask_test.go:17-24`) | 3 (1) | 3 | `refuseLegacy` 3 | — |
| `commentModel` (`comments_test.go:19-32`) | 4 (2) | 2 | `listComments` 2 | — |
| `pressNow` (`runnow_verdict_test.go:49-61`) | 2 (1) | 2 | `inProgressBeads`, `openBeads`, `pausedBeads`, `readyFrontier` 2 each | `newPressView` (loop) |
| `rollupModel` (`drawerrollup_test.go:17-24`) | 2 (1) | 1 | `rollupLineage` 1 | `rollupEvents` (eventlog) |
| `fileModel` (`surgeryform_test.go:209-224`) | 6 (2) | 1 | `newSurgery` 1, `newSurgeryOn` 1 | — |
| `newSpawnFixture` (`runhost_test.go:28-45`) | 3 (1) | 1 | `hitlUnclaim` 1 | `commonDir` (git), `startHost` (exec) |
| `reprio` (`ideatab_test.go:523-533`) | 1 (1) | 1 | `updateBead` 1 | — |
| inline assignments | 94 (28) | 77 | 39 of the 42 vars | — |

121 tests use a rig's bd stub and 77 use one they assigned inline; 24 do both, which gives
the 174 of §2.

`stubActions` has 32 call sites in 18 files (`grep -c "stubActions(t)"`), as charting
counted, but 50 model builders sit on top of it (`actModel`, `execModel`, `focusModel`,
`defaultFocus`, `initsModel`, `headerFixture`, `modalFixture`, `queueFixtures`,
`listSurfaces`, `xOpen` and others). That is how it reaches 420 tests in 66 files.

### 3.1 Per file

Files with at least one test that uses a bd var.

| file | tests | use a bd var | of which via a test-installed stub | TestMain defaults only | install a bd stub, use no bd var |
|---|---|---|---|---|---|
| actions_test.go | 29 | 11 | 11 | 0 | 16 |
| autoapprove_test.go | 6 | 1 | 0 | 1 | 0 |
| beaddetail_test.go | 4 | 4 | 4 | 0 | 0 |
| beadverbs_test.go | 14 | 3 | 2 | 1 | 11 |
| bodyless_test.go | 7 | 1 | 0 | 1 | 3 |
| checkup_test.go | 6 | 5 | 5 | 0 | 1 |
| claims_test.go | 3 | 3 | 3 | 0 | 0 |
| comments_test.go | 6 | 5 | 4 | 1 | 0 |
| ctxmenu_test.go | 22 | 18 | 2 | 16 | 4 |
| defogtab_test.go | 27 | 4 | 1 | 3 | 6 |
| demand_test.go | 14 | 13 | 13 | 0 | 1 |
| discussion_test.go | 17 | 9 | 8 | 1 | 5 |
| drawerbody_test.go | 2 | 2 | 2 | 0 | 0 |
| drawercache_test.go | 4 | 2 | 0 | 2 | 0 |
| drawerrollup_test.go | 2 | 2 | 2 | 0 | 0 |
| dropkept_test.go | 1 | 1 | 1 | 0 | 0 |
| exectab_test.go | 20 | 2 | 1 | 1 | 11 |
| exectabdetail_test.go | 5 | 1 | 0 | 1 | 3 |
| explorer_test.go | 7 | 3 | 0 | 3 | 0 |
| focus_test.go | 24 | 13 | 3 | 10 | 11 |
| focusverbs_test.go | 1 | 1 | 0 | 1 | 0 |
| formstep_test.go | 5 | 1 | 1 | 0 | 0 |
| goland_test.go | 17 | 16 | 16 | 0 | 0 |
| goto_test.go | 20 | 18 | 0 | 18 | 1 |
| graph_test.go | 22 | 7 | 0 | 7 | 0 |
| graphdraft_test.go | 14 | 3 | 0 | 3 | 0 |
| graphfilter_test.go | 27 | 18 | 0 | 18 | 0 |
| graphfoldfile_test.go | 8 | 1 | 0 | 1 | 0 |
| graphforms_test.go | 28 | 10 | 8 | 2 | 5 |
| graphlive_test.go | 3 | 1 | 0 | 1 | 0 |
| graphsubtree_test.go | 7 | 7 | 7 | 0 | 0 |
| hints_test.go | 7 | 1 | 0 | 1 | 0 |
| history_test.go | 21 | 6 | 4 | 2 | 3 |
| ideaact_test.go | 9 | 1 | 1 | 0 | 8 |
| ideadrained_test.go | 11 | 6 | 3 | 3 | 4 |
| ideatab_test.go | 38 | 13 | 10 | 3 | 6 |
| initstab_test.go | 23 | 7 | 3 | 4 | 13 |
| legacytask_test.go | 3 | 3 | 3 | 0 | 0 |
| live_test.go | 33 | 5 | 4 | 1 | 1 |
| logs_test.go | 20 | 4 | 1 | 3 | 0 |
| mdbody_test.go | 8 | 1 | 0 | 1 | 1 |
| mouseclick_test.go | 4 | 3 | 0 | 3 | 1 |
| mouselists_test.go | 3 | 2 | 0 | 2 | 1 |
| mousetabs_test.go | 7 | 1 | 0 | 1 | 6 |
| mousewheel_test.go | 8 | 3 | 0 | 3 | 2 |
| mrsection_test.go | 13 | 1 | 1 | 0 | 0 |
| newmenu_test.go | 11 | 2 | 1 | 1 | 0 |
| noref_test.go | 3 | 2 | 2 | 0 | 1 |
| pausedband_test.go | 13 | 3 | 1 | 2 | 2 |
| pausekey_test.go | 4 | 2 | 2 | 0 | 2 |
| prioinherit_test.go | 3 | 2 | 1 | 1 | 0 |
| recents_test.go | 11 | 4 | 0 | 4 | 0 |
| recentsacts_test.go | 1 | 1 | 1 | 0 | 0 |
| recentsjump_test.go | 10 | 3 | 0 | 3 | 0 |
| retro_test.go | 8 | 5 | 4 | 1 | 1 |
| runhost_test.go | 7 | 1 | 1 | 0 | 2 |
| runnow_verdict_test.go | 6 | 3 | 3 | 0 | 0 |
| search_test.go | 9 | 9 | 9 | 0 | 0 |
| sessions_test.go | 19 | 2 | 1 | 1 | 1 |
| settings_test.go | 36 | 2 | 0 | 2 | 0 |
| shell_test.go | 30 | 2 | 1 | 1 | 1 |
| signalform_test.go | 16 | 5 | 5 | 0 | 3 |
| stats_test.go | 10 | 2 | 0 | 2 | 0 |
| surgeryform_test.go | 12 | 3 | 2 | 1 | 2 |
| theme_test.go | 11 | 1 | 1 | 0 | 0 |
| tier_test.go | 16 | 15 | 15 | 0 | 0 |
| upgrade_test.go | 9 | 5 | 0 | 5 | 1 |
| watch_test.go | 5 | 1 | 0 | 1 | 4 |
| yank_test.go | 8 | 1 | 0 | 1 | 1 |
| 89 other files | 511 | 0 | 0 | 0 | 160 |
| **total** | **1349** | **319** | **174** | **145** | **305** |

## 4. The mixed rigs: which half is bd

**`stubActions`** (`tui/actions_test.go:34-93`) records every call into one `[]string`.

| half | vars | lines |
|---|---|---|
| bd (becomes the seeded graph) | `hitlClaim`, `hitlUnclaim` | `:48-49` |
| | `pauseBead`, `unpauseBead`, `updateBead` | `:57-59` |
| | `readyFrontier`, which records and returns `errors.New("stop here")` | `:73` |
| session (stays) | `startSession`, `switchSession`, `dropSession`, `dropOrphan` | `:47,50-52` |
| | `readSessions`, returning `actionSessions()` | `:78` |
| dispatch (stays) | `abortEffort` | `:64` |
| chopper (stays) | `assessRecover`, `recoverBead` | `:65-72` |
| loop and registry (stays) | `loop.ReadAutoApprove`, `registry.ResetModeSnapshots` | `:82-84` |

It stubs no git or Forge seam. Of the 420 tests that reach it, 50 use a var of its bd
half, 75 use a var of its non-bd half, 33 use both, and 328 use neither. The most used
vars are `readSessions` (58 tests), `switchSession` (28), `startSession` and `pauseBead`
(23 each) and `hitlClaim` (22). Because the two halves share one log, a test that asserts
`*calls` reads bd writes and session calls in one sequence (§5).

**The other mixed rigs:**

- `claimStubs` (`claims_test.go:15-42`): four bd reads, plus `recentsPath`, which is
  tui's own file path.
- `rollupModel` (`drawerrollup_test.go:17-24`): `rollupLineage` is bd; `rollupEvents`
  is eventlog and stays.
- `newSpawnFixture` (`runhost_test.go:28-45`): `hitlUnclaim` is bd; `commonDir` (git)
  and `startHost` (exec) stay.
- `pressNow` (`runnow_verdict_test.go:49-61`): `inProgressBeads`, `openBeads`,
  `pausedBeads` and `readyFrontier` are bd; `newPressView` is loop and stays.
- `slowReads` (`tier_test.go:203-216`): `readRefs` is a bd re-export that reads git
  (§6.5); the other five are loop, cfglayer and git settings reads and stay.
- `TestMain`: 26 bd vars; the 13 others stay (`commonDir`, `loopVerb`, `readLanded`,
  `readLoop`, `readSessions`, `recentsPath`, `recordClient`, `rollupEvents`, `setBars`,
  `setTUIMouse`, `stampModes`, `startHost`, `startSession`), as do the eight session
  seams of `fenceTmux` (`live_test.go:88-100`).

## 5. Tests that assert a recorded call list

115 tests mention a `calls` log. A regex pass over each test's body sorts them:

| how the log is read | tests |
|---|---|
| membership (`has(*calls, …)`, `slices.Contains`, `strings.Contains` of the join) | 48 |
| count only (`len(*calls)`) | 27 |
| whole list compared (`strings.Join(*calls, ";") != "…"`, `fmt.Sprint`, `slices.Equal`, an index) | 14 |
| passed on or printed only | 26 |

38 of the 115 name a bd call in an expected string. 31 of those are membership tests and
6 compare the whole list. `has` is a prefix match on any entry
(`actions_test.go:155`), so it does not see order.

**Order is asserted in four tests**, each over a list that mixes a session seam with bd
writes:

| test | expected list |
|---|---|
| `TestCheckupDropClosesAndLiftsFence` (`checkup_test.go:86-97`) | `dropDrafts ck;closeBead ck dropped;unpauseBead tk` |
| `TestDiscussionDropClosesAsDropped` (`discussion_test.go:68-83`) | `dropSession d;closeBead d dropped` and `dropSession d;hitlUnclaim d` |
| `TestDiscussionRowDropSessionlessDeletesDrafts` (`discussion_test.go:277-288`) | `dropDrafts dop;closeBead dop dropped` |
| `TestCheckupLiveDropLiftsFenceUnlessAnotherHolds` (`discussion_test.go:334-355`) | `dropSession ck;closeBead ck dropped;unpauseBead tk checkup` and the same without the unpause |

The first step of each list is a session seam (`dropSession`, `dropDrafts`), which
`bdtest`'s `Calls` does not record (§6.6). The other two whole-list tests that name a bd
call hold a single entry and so test no order: `TestCheckupDropKeepsFenceAnotherCheckupHolds`
(`checkup_test.go:107`, `closeBead ck dropped`) and `TestIdeateNestedBacklogInitiativeView`
(`ideatab_test.go:1031`, `updateBead p [--priority 2]`).

**The Chart's two named orders are asserted as membership today, not as order.**

- Claim before launch: `TestEnterOnInitiativeHeadClaimsIt` checks
  `has(*calls, "hitlClaim ini")` and `has(*calls, "startSession ini")`
  (`actions_test.go:522-529`). The code claims at `tui/actions.go:199`.
- Release on failure: `TestFailedInitiativeStartUnclaims` checks `has(…, "hitlClaim ini")`
  and `has(…, "hitlUnclaim ini")` (`actions_test.go:552-560`). The code releases at
  `tui/actions.go:213`.
- `TestPausedInitiativeClaimsAfterY` (`actions_test.go:532-549`) asserts "no claim before
  the answer" by reading the log between two key presses, which is an intermediate state
  and not a call order.

All three convert to an end state: the bead is `in_progress` and assigned to `bdtest.Actor`,
or it is `open` and unassigned.

Two parity tests compare whole outcomes that include the call list, one surface against
another: `TestBeadVerbParity` (`beadverbs_test.go:399-402`) and
`TestIdeateUnhintedXAnswers` (`beadverbs_test.go:507`). Both read it through `press1`,
which resets `*calls` and returns it as `writes` (`beadverbs_test.go:98-111`). They need
"what this key press wrote" as a value to compare.

The 77 tests that use an inline stub mostly capture its arguments in a local (for
example `upd` at `formstep_test.go:96`, `filed` at `runnow_verdict_test.go:120`) and
assert that. Each such assertion becomes a read of the bead it names. They were not
read one by one.

## 6. What each group needs from bdtest that the fake lacks

### 6.1 Which bindings run under the fake today

A throwaway test seeded one graph with `bdtest.New` and called every binding. `bd.Use`
seals the CLI while a non-cli core is installed (`bd/core.go:207-223`). Pinned output:

```
PROBE ListAll                core 10
PROBE ListByID               core [ws-done ws-sig]
PROBE DefaultIDs             SEALED bd sql --csv select id from issues where status!='closed'
PROBE OpenSet                core 9
PROBE ReadyAll               SEALED bd ready --json -n 0 []
PROBE Ready                  core [ws-cp ws-ini ws-pz ws-dep ws-sig]
PROBE InProgress             core [ws-cp.1]
PROBE PausedList             core [ws-pz]
PROBE OpenList               core 9
PROBE Show                   core ws-sig
PROBE ListWithAncestors      core [ws-ch ws-ch.1 ws-ini]
PROBE ListSubtree            SEALED bd sql --csv select id, issue_type from issues where id=coalesce((sele… [] false
PROBE ListChildren           core [ws-ch.1]
PROBE DependentIDs           core [ws-blk ws-ch]
PROBE Comments               core 0
PROBE LoadLineage            SEALED bd: read lineage: bd sql --csv SELECT 'e', issue_id, depends_on_issue_…
PROBE Kinds                  SEALED bd: read kinds: bd sql --csv SELECT issue_id, label FROM labels WHERE … 0
PROBE SearchClosed           SEALED bd search done -s closed -n 0 --json []
PROBE Spine                  SEALED bd: read spine edges: bd sql --csv SELECT d.issue_id, d.depends_on_iss… [] false
PROBE InitiativesByRef       core [ws-ini]
PROBE OpenCheckupOn          core false
PROBE RefuseLegacyTasks      SEALED bd list --all -n 0 --label kind:task --json
PROBE RemnantLanded          core false
PROBE Pause                  core [paused:manual]
PROBE Unpause                SEALED bd label remove ws-sig paused:manual [paused:manual]
PROBE Claim                  core in_progress bdtest
PROBE Unclaim                core open
PROBE Update --priority      SEALED bd update ws-sig --priority 1
PROBE Close                  core closed dropped
PROBE AddBlocker             SEALED bd dep add ws-pz ws-dep -t blocks
PROBE RemoveBlocker          SEALED bd dep remove ws-blk ws-dep
PROBE AdoptChain             SEALED bd update ws-cp --parent ws-ini
PROBE ReleaseChain           SEALED bd update ws-ch --parent
PROBE NewSignal              SEALED bd create --type task --labels kind:signal --no-inherit-labels --title…
PROBE NewInitiative          SEALED bd create --type epic --labels kind:initiative --external-ref r --no-i…
PROBE NewDiscussion          SEALED bd create --type task --labels kind:discussion --no-inherit-labels --t…
PROBE NewSurgery             SEALED bd create --type epic --labels kind:checkpoint --no-inherit-labels --p…
PROBE NewSurgeryOn           core ws-cp.2
PROBE NewCheckup             SEALED bd create --type task --labels kind:checkup --no-inherit-labels --titl…
PROBE NewRetrospective       SEALED bd create --type task --labels kind:discussion --no-inherit-labels --t…
PROBE NewRollback            SEALED bd create --type task --labels kind:rollback --no-inherit-labels --tit…
```

21 of the 42 vars are sealed, the same 21 the helper inventory found by reading
(`docs/research/bd-helpers-tui-cli-paths-and-core-wrappers.md` §2). `bd.HoldForeign`
reaches only the core (`bd/bd.go:1139-1144`); the probe passed it a nil landing, so it
has no output row.

These are bd-package ports, not fake gaps, but they gate the tests: **278 of the 319
bd-using tests use at least one sealed binding**, and 205 use one of the six that need
new Core behaviour. `defaultIDs` is the reason: it is on the slow-tier load path and 125
tests in 25 files use it. Only 41 tests could move to a seeded graph before the bd work
lands.

| new Core behaviour (sibling inventory) | tui var | tests using it | files |
|---|---|---|---|
| `DefaultIDs` | `defaultIDs` | 125 | 25 |
| `LoadLineage` | `rollupLineage` | 58 | 24 |
| `SearchClosed` | `searchClosed` | 36 | 11 |
| `ListSubtree` | `listSubtree` | 24 | 4 |
| `Spine` | `readSpine` | 4 | 1 |
| `Kinds` | `readKinds` | 2 | 1 |

The fake has no model for any of the six: no SQL, no lineage, subtree or spine read, and
no search (`bd/bdtest/bdtest.go` method list, `:161-977`).

### 6.2 A package-wide install

145 tests rely only on `TestMain`'s defaults and 305 more run under them. The fake cannot
take that role as it stands:

- `bdtest.New` takes a `testing.TB` and uses it three ways: `t.Cleanup` to restore the
  core and the actor (`bdtest.go:48-49`), `t.Fatalf` when a test reads an unseeded bead
  (`:142-148`), and `t.Errorf` on an ADR 0070 (mugicrew-one-bd-write-rule) violation
  (`:885`). `TestMain` has only a `*testing.M` (`live_test.go:29`).
- There is no other constructor, and `Fake`'s fields are unexported (`bdtest.go:29-41`),
  so a test package cannot build one without `New`.
- A package-wide fake would be one graph shared by 1,349 tests. Nothing resets it: `Seed`
  adds or replaces (`bdtest.go:53-61`), and the only removal is `Delete`, a Core write
  that needs a Serializer (`:955-974`).

### 6.3 The mirror

`TestMain`'s reads follow the Model: `send` replaces `mirrorBeads` wholesale on every
message (`shell_test.go:27-33`). A fake that plays this role needs the same replace-all
step, which `Seed` is not (a bead dropped from the Model stays in the graph). Installing a
fresh fake inside `send` is possible in form, since `send` has a `*testing.T`, but each
`New` stacks two cleanups and discards whatever the previous fake recorded. Whether that
converts without order dependence is the question of "Do TestMain's read stubs and the
stubActions rig convert to a seeded bdtest graph without order dependence, and at what
size?".

### 6.4 Readiness

- `readReady = bd.ReadyAll` is sealed (`bd ready --json -n 0`,
  `bd/succession.go:1233-1239`). The core's own `Ready` runs the same argv
  (`ready -n 0 --json`, `bd/core.go:274-280`), so this is a re-point onto `bd.Ready`, not
  a new behaviour. 147 tests use `readReady`, 145 through `TestMain`'s default.
- `readyFrontier = bd.Ready` already runs on the fake. `stubActions` makes it fail with
  "stop here" to end run-now early (`actions_test.go:73`); `FailOn("Ready", "*", err)`
  does the same.
- **The fake's readiness is stricter than the fixture's.** `fixtureReady`
  (`shell_test.go:42-56`) passes every open bead with no unclosed blocker of its own. The
  fake's `Ready` also hides a bead whose ancestor is blocked, and sorts by priority
  (`bdtest.go:233-262`). In the probe above, `ws-ch.1` (open, unblocked, child of the
  blocked `ws-ch`) is absent from `Ready`; `fixtureReady` would list it. The contract
  suite pins the fake's rule to real bd (`bd/bdtest/contract.go:117-146`), so the fixture
  is the lenient one. A test whose fixture has an open member under a blocked container
  sees a different frontier after the move.
- `send`'s fill of `loadedMsg.frontier` (`shell_test.go:33-36`) keeps using
  `fixtureReady` unless it is changed too, so the two rules would then coexist.

### 6.5 Refs across repos

`readRefs = bd.RefsAcross` reads no bd. It runs `git.Repo("").BranchRefs()` on the cwd's
repo and on each repo `cfglayer.Repos(".")` declares (`bd/succession.go:1285-1308`).
128 tests use it, 123 through `TestMain`'s nil stub (`live_test.go:53`). A seeded graph
cannot supply it. It is counted among the 41 re-exports the Destination deletes, yet under
a fake with the var gone every `load` would read this checkout's real branch refs. This
is jinbe's gap 4 again (`docs/research/jinbe-tests-bd-stubs-and-bdtest-gaps.md` §5).

### 6.6 Failure injection and the 'not stubbed' tripwires

`FailOn(verb, id, err)` keys on a Core method name and a bead id, with `*` for any id
(`bdtest.go:83-89,128-140`). Pinned from the probe:

```
FAILON Show *             showBead not stubbed
FAILON Close ws-sig       closeBead not stubbed | other id: <nil>
FAILON AddLabels * (Pause) pauseBead not stubbed
FAILON List * hits ListAll and OpenList alike: list down | list down
```

What it does not cover:

- **One list read failing while another succeeds.** `List` logs no id
  (`bdtest.go:179`), so `FailOn("List", "*")` fails every helper built on it: `ListAll`,
  `ListByID`, `OpenSet`, `ListChildren` (`bd/succession.go:1258`), `PausedList`,
  `OpenList`, `InProgress`, `InitiativesByRef`. Tests that fail exactly one of them:
  `TestBeadDetailErrors` (`listOpen`, `beaddetail_test.go:58`) and
  `TestFailedReadKeepsLastGoodBeads` (`listOpen` in one case and `defaultIDs` in the
  other, `tier_test.go:191-193`).
- **One create among several.** `Create` logs no id either (`bdtest.go:481`). The
  create-failure tests each run a single create (`newRollback` at `history_test.go:285`,
  `newRetrospective` at `retro_test.go:82`), so `FailOn("Create", "*")` is enough there.
- **The tripwires.** Eleven vars fail by default (§1), so an unexpected write surfaces as
  an error status. Nine tests reach one and pass with the error: `pauseBead` in
  `TestBindingCoverage`, `TestBindingCoverageDraftRow`, `TestDefogActionablePausedAFK`,
  `TestDefogActionablePausedHomeTab`, `TestDraftChildKeysStillAct`,
  `TestGraphBindingCoverage`, `TestGraphFilterBindingCoverage` and
  `TestRunNowPoolSkipsOrphans`; `releaseChain` in `TestBeadVerbParity`. Under a fake those
  writes succeed and change the graph. Keeping the tripwire means a `FailOn` per verb on
  the package-wide fake of §6.2; dropping it means those nine tests assert something
  else.
- **A cross-seam sequence.** `Calls` holds Core calls only (`bdtest.go:105-116`). The four
  order tests of §5 interleave `dropSession` or `dropDrafts` with `closeBead`. To keep
  them, the session stub and the fake need one shared sequence, or the test asserts the
  session log and the graph's end state separately, as the Chart's "plus the session log
  where a session seam is involved" allows.

### 6.7 Serialized writes

`SetField` refuses a write with no live Serializer and fails the test
(`bdtest.go:864-898`). It models `Description`, `TitleField`, `ParentField`, `Priority`
and `Metadata` (`:903-930`), which covers what `updateBead`, `adoptChain` and
`releaseChain` become. Each test of those must then seed the bead `bdtest.Claimed`
(`:63-67`) or run under the lock its site names. Which one is the question of "What write
class does each tui read-then-write site take?". 44 tests in 21 files use a var behind
one of the read-then-write rows of
`docs/research/tui-write-sites-and-the-claim-or-lock-each-runs-under.md`:

| var | tests | files |
|---|---|---|
| `updateBead` | 17 | actions, beadverbs, ctxmenu, formstep, ideatab, initstab, prioinherit, recentsacts, signalform |
| `unpauseBead` | 13 | actions, beadverbs, checkup, ctxmenu, defogtab, discussion, focus, ideatab, pausedband, pausekey, shell |
| `releaseChain` | 5 | beadverbs, graphforms, ideatab, recentsacts |
| `newRollback` | 4 | history |
| `newSurgery` | 4 | graphforms, recentsacts, surgeryform |
| `newInitiative` | 3 | initstab, noref |
| `newCheckup` | 3 | checkup |
| `newSurgeryOn` | 2 | surgeryform |
| `adoptChain` | 2 | graphforms, recentsacts |
| `holdForeign` | 2 | runnow_verdict |

## 7. Tests that touch git or the land lock

- **No tui code takes the land lock today.** `grep -n "WithLandLock\|LandLock\|bd\.Under"`
  over tui's non-test files finds nothing, which agrees with the write-site inventory
  ("no tui site takes or nests the land lock").
- **tui's `TestMain` enters no scratch repo.** `gittest.EnterScratchRepo`
  (`git/gittest/gittest.go:13-25`) is called only by nami and jinbe
  (`nami/nami_test.go:1196`, `jinbe/jinbe_test.go:1302`). The lock lives in the cwd's git
  common dir (`gittest.go:9-11`).
- **Real git already runs in the suite**, through a git seam that stays a var.
  `readMainline` (`tui/history.go:33`, `git.MainlineLogAcross`) is not stubbed by
  `TestMain`, and 124 tests use it at its production binding. The other git seams are
  fenced: `commonDir` returns an error (`live_test.go:50`), `readLanded` and `readRefs`
  return nil (`:53,55`), and `treeDirty`, `readContains` and `readStrandRange` are used
  only under a test's stub.

What would need the scratch repo after the move:

- **`newSurgery`, 4 tests** (graphforms, recentsacts, surgeryform). `bd.NewSurgery` runs
  `git.Head(git.Mainline())` and cuts a `checkpoint/<id>` branch between its two creates
  (`bd/bd.go:288-294`). Every test stubs the var today, so none runs that git. With the
  var gone a seeded test cuts a real branch in whatever repo is the cwd.
- **Any site the write-class grilling puts under the land lock.** The upper bound is the
  44 tests of §6.7. `bd.WithLandLock` takes git's real lock (`bd/core.go:183-189`).
- **`readRefs`, 128 tests**, if it does not stay a var (§6.5). It reads refs; it takes no
  lock.

## 8. Size against phase 3 (a0d9eb7e)

The two earlier phases, from `git show <sha> --numstat`:

| | files | total | `_test.go` | non-test `.go` | of which `bd/` |
|---|---|---|---|---|---|
| phase 3, a0d9eb7e (nami, luffy) | 36 | +3,350 / −2,511 | +2,700 / −2,207 | +611 / −303 | +673 / −77 |
| phase 5, b3b7afe0 (jinbe, narrowed) | 43 | +3,339 / −2,103 | +2,764 / −1,832 | +573 / −269 | +203 / −50 |

Two rates come out of them:

- Phase 5 moved 245 tests (ADR 0428 (mugicrew-jinbe-phase-five-stops-short…): 239 plus
  Requested Conflict's 6) for +2,607 / −1,784 in jinbe's test files: **10.6 lines added
  and 7.3 removed per migrated test**. It also added a 145-line `jinbe/rig_test.go`.
- Phase 3 changed +2,373 / −2,217 in nami's and luffy's tests over 276 tests
  (`docs/research/jinbe-tests-bd-stubs-and-bdtest-gaps.md` §6): at most 8.6 added and 8.0
  removed per test.

Applied to tui. Every row but the first is an assumption and none was measured by
converting a rig:

| part | basis | added | removed |
|---|---|---|---|
| 174 tests that use a test-installed stub | the two rates above | 1,500 to 1,850 | 1,270 to 1,400 |
| 145 tests on `TestMain`'s defaults only | 0 lines each if the fake mirrors the Model inside `send` (§6.3); 1 to 3 seed lines each if every test seeds | 0 to 435 | 0 |
| 305 tests that install a stub and use no bd var | 0 if the rigs keep their names and signatures | 0 | 0 |
| the rigs themselves | `TestMain`'s 26 bd lines, `mirrorSubtree` (20 lines), `stubActions`' bd half (about 14 lines), the bd part of the 14 smaller rigs (230 lines in all); one new shared rig the size of jinbe's | 150 to 250 | 150 to 300 |
| tui non-test | 42 var declarations and 69 use sites in 17 files, plus a Serializer at 11 read-then-write rows; nami and luffy changed +265 / −252 in phase 3, and phase 5's non-test Go changed +573 / −269 | 250 to 450 | 200 to 300 |
| `bd/` | 15 thin wraps and 6 new Core behaviours, each new one a cli method, a fake method and a contract row; phase 3 added +673 / −77 for two behaviours | 800 to 1,600 | 200 to 400 |
| **whole package** | | **about +2.7k to +4.6k** | **about −1.8k to −2.4k** |

Against the ceiling of roughly +4k / −3.3k:

- **Removals are under the ceiling in every case.** tui's tests mostly render a Model, so
  there is less stub code to delete than in jinbe.
- **Additions straddle it.** The test side alone is about +1.7k to +2.5k. What moves the
  total is `bd/`: six new Core behaviours where phase 3 carried two and phase 5 carried
  none after its cut.
- The sizes of the code those six replace are a floor for the cli side, not an estimate of
  the whole: `bd/lineage.go` 323 lines, `bd/subtree.go` 122, `bd/spine.go` 108,
  `SearchClosed` 23, `Kinds` 17, `DefaultIDs` 11.

If a cut is needed, these are the facts it has to work with:

- **A cut by rig cannot leave `TestMain`'s defaults behind.** 262 of the 319 tests use at
  least one of them, across 61 files.
- **`DefaultIDs` cannot be deferred** without keeping `defaultIDs` a var: 125 tests use
  it. `LoadLineage` (58 tests, 56 through the default) is similar.
- **Three new behaviours are separable by test count:** `Spine` (4 tests, `retro_test.go`),
  `Kinds` (2 tests, `logs_test.go`) and `ListSubtree` (24 tests in 4 files, 16 of them
  `landModel`'s). `SearchClosed` sits between: 8 tests in `search_test.go` through
  `searchModel`, but 28 more through the default.
- **The write half is small and concentrated:** 93 tests in 32 files, of which the 44 of
  §6.7 also wait on a write-class ruling.

## Open questions / gaps

- **The size is not measured.** §8 scales two earlier phases' rates and assumes the
  mirror converts inside `send`. Converting `TestMain`'s read stubs and `stubActions` is
  the prototype of "Do TestMain's read stubs and the stubActions rig convert to a seeded
  bdtest graph without order dependence, and at what size?". The `bd/` row has the widest
  range and no primary source sizes six new Core behaviours.
- **How a fake is installed package-wide.** No primary source says whether `bdtest` gains
  a constructor without a `testing.TB`, a reset, or neither (a fresh fake per `send`).
  §6.2 and §6.3 only show that today's API has none of them.
- **`readRefs`.** Whether it stays a var as a git seam, though it is counted among the 41
  re-exports the Destination deletes, is undecided (§6.5).
- **The tripwires.** Whether the nine tests that pass through a "not stubbed" error keep
  an injected failure or assert a real write is undecided (§6.6).
- **`fixtureReady` against the fake's readiness.** No test was run on a seeded graph, so
  how many fixtures hold an open member under a blocked container is not counted (§6.4).
- **Cross-seam order.** Whether the four order tests of §5 keep one sequence across the
  session stub and the fake, or split into a session log plus an end state, is a Spec
  decision.
- **Scratch repo.** Which tests need `gittest.EnterScratchRepo` depends on the rulings of
  "What write class does each tui read-then-write site take?"; §7 gives only the upper
  bound of 44 tests and the 4 `newSurgery` tests.
- **The live-graph reads of §2.1** are out of this Chart's scope (`planWithdraw` is a
  withdraw seam). The Signal "tui's test suite reads the live Bead Graph through
  planWithdraw's production binding" carries them.
- **Limits of the counts.**
  - The probe attributes a use by the calling stack; one load on a background goroutine
    is unattributed.
  - A "use" includes handing a var to another package as a seam value.
  - The static reach follows helpers by name, so a local variable named like a helper
    over-counts slightly.
  - The run used a failing `bd` shim on `PATH`, so the two tests of §2.1 saw an error
    where an unshimmed run reads the live graph.
  - §5's sort of call-list assertions is a regex over test bodies; only the four order
    tests and the two single-entry ones were read by hand.
