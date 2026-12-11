# The rebase and remnant tests, and their root and tui callers: which reach bd, through which rig, and what bdtest lacks to seed them

Status: Research (input to the Spec of Chart "rebase and remnant reach bd only through bd.Core, their tests on the floor, and the bd var scan catches bd funcs inside package-level literals", mc-5bg93.51)
Date: 2026-12-04
Bead: mc-5bg93.51.4

## Purpose

Phase 11 drops the bd fields of `rebase.Seams`, `remnant.Seams` and
`remnant.RespinSeams`. It moves the rebase and remnant tests onto the rig of ADR 0441
(mugicrew-tui-tests-run-on-a-per-test-bdtest-fake…), ADR 0461
(mugicrew-root-tests-run-on-a-sealed-floor-behind-a-shared-bd-fence), ADR 0465
(mugicrew-loop-chopper-brook-tests-run-on-the-floor…) and ADR 0467
(mugicrew-withdraw-jira-contexts-robin-sanji-tests-run-on-the-floor…): a per-test
`bdtest` fake over the sealed floor, behind the shared bd fence, installed in
`TestMain`. This doc answers these questions for each test file in rebase and remnant,
and for the root and tui callers:

- which bd seams it scripts, and through what rig;
- which non-bd seams (git, `Repo`, `Kept`, forge) the same rig scripts;
- whether any test re-execs the test binary;
- what bdtest would need for these tests to seed a fake instead: failure injection,
  `Calls()` order, `ClosedByRun()`, and anything missing;
- the Checkpoint's size against phase 3's ceiling.

The shape follows
`docs/research/withdraw-jira-contexts-robin-sanji-tests-bd-stubs-and-bdtest-gaps.md`.

Method. Everything ran on this tree at `0bf6cdaa` (`go version go1.26.7 linux/amd64`,
`bd version 1.3.0 (dev)`). Paths are relative to `apps/mugicrew/`. The tools were
throwaway and lived in `/tmp/w11probe` and `/tmp/w11scan`. Nothing but this doc is
committed.

- **Static scan.** A `go/ast` pass over each `*_test.go`. For each `Test*` func it
  lists the rig helpers and seam vars the func names, and counts the func's lines.
- **Runtime probe.** A `go test -overlay` build adds an `init` to rebase and remnant.
  Through `reflect` it wraps every non-nil func field of `rebase.Real`, `remnant.Real`
  and `remnant.RealRespin` (the embedded `Seams` too). Each wrapper logs
  `PROBE REAL <field> -> <bound func>` and then calls the original. So a test logs only
  when it reaches a production field.
  - The same overlay logs every bd CLI exec attempt at `bd/bd.go:29` (`runIn`) and
    `bd/draft.go:47` (`runBatchOnce`), before the seal check.
  - A sanity test called `rebase.Real.Show` and `remnant.RealRespin.SpecOf` once
    each, to show that the probe fires (§2).
  - rebase and remnant ran as whole packages under `-v`. tui (1,381 top-level tests)
    and root ran the same way. No test in these packages calls `t.Parallel()`
    (`grep -c 't.Parallel()'`), so each probe line belongs to the `=== RUN` above it.
- **Floor run.** A second overlay adds root's `TestMain` shape (`main_test.go:1172-1186`)
  to rebase and remnant: `bd.PinActor(bdtest.Actor)`, `bdtest.FenceBd(pkg)`,
  `bd.Use(bdtest.Floor())`, `m.Run()`, then `bdtest.LeakVerdict`. Both packages ran
  again with their rigs still in place.
- **Sealed-binding probe.** A throwaway `remnant_test` file calls every bd-backed
  field of `rebase.Real`, `remnant.Real` and `remnant.RealRespin` once. It does this on
  a seeded `bdtest.New` graph and again on the floor, both in `gittest.InScratchRepo(t)`
  (§6.2).

## 1. The bd seams, and the rigs that script them

| package | `Test*` funcs | test files | lines of `Test*` funcs (of the files) | `TestMain` |
|---|---|---|---|---|
| rebase | 6 | 1 | 191 (264) | none |
| remnant | 51 | 3 | 1,076 (1,481) | none |

The bead's file sizes hold (`wc -l`: `rebase_test.go` 264, `remnant_test.go` 463,
`respinchart_test.go` 485, `respin_test.go` 533). Neither package has a `TestMain`.
No test in either package names `TestMain`, `bdtest`, `os.Args` or `os.Executable`
(`grep` over `rebase/rebase_test.go remnant/*_test.go`). **No test is on a fake yet,
and none re-execs the test binary.**

Unlike phase 10's packages, **rebase and remnant stub no package vars.** Each
production entry point takes its seams as a value: `Request(s Seams, id)`
(`rebase/rebase.go:101`), `Drop(s Seams, id)` and `Offshoot(s Seams, id)`
(`remnant/remnant.go:261,295`), and `Respin(s RespinSeams, id)` (`remnant/respin.go:175`).
Each test builds a whole `Seams` literal from a rig and passes it in. No test reads
`Real` or `RealRespin` (`grep -n 'Real'` over the four test files matches only a test
name). The only package vars that hold the production wiring are in the callers (§1.2).

### 1.1 The bd fields, by struct

| struct | bd fields (bound in `Real`) | non-bd fields |
|---|---|---|
| `rebase.Seams` (`rebase/rebase.go:46-61`) | `Show` (`bd.Show`), `Spawn` (`bd.SpawnChildIfAbsent`), `Members` (`bd.ListChildren`), `AddBlocker` (`bd.Blocks`), `Unpause` (`bd.Unpause`) (`:66,82-85`) | `Repo` (`contexts.RepoDirOf`, which reads the label and config, not bd: `contexts/contexts.go:56-57`), `Strategy`, `Fetch`, `FetchPush`, `Landed`, `HasBranch`, `Base`, `Head`, `IsAncestor` (git), `FindOpenMR` (forge) |
| `remnant.Seams` (`remnant/remnant.go:18-37`) | `Show`, `Landed` (`bd.RemnantLanded`), `OpenBlockers`, `OpenChildren` (`bd.OpenChildBeads`), `OpenPivots`, `AppendLines`, `ForceCloseAll`, `Close`, `Block` (`bd.Blocks`), `Renumbers` (`bd.RenumberCheckpointsOf`), `NewOffshoot` (`bd.NewRemnantOffshoot`), `FindOffshoot` (`bd.RemnantOffshootTitled`) (`:41-53`); `HasRespin`, a func literal over `respinOf`, which runs `bd.RemnantLanded`, `bd.Show` and `bd.SuccessorOf` (`:62-65`, `remnant/respin.go:90-96`) | `Moves`, `HasBranch`, `DeleteBranch`, `Kept` (`KeptLiner(git.Head)`), `Stranded` (git) |
| `remnant.RespinSeams` (`remnant/respin.go:19-44`), beyond the embedded `Seams` | `SpecOf`, `Initiative` (`bd.InitiativeOf`), `Children` (`bd.ListChildren`), `NewMember` (`bd.SpawnChild`), `SupersededBy`, `Supersede` (`:49-50,60-63`); these func literals or package funcs over bd: `RespinOf` (`respinOf`), `SpawnRespin` (`bd.SpawnSuccessorIfAbsent`, `:134-137`), `Publish` (`bd.Publish`, `:141-144`), `Stamp` (`bd.AddLabel`, `:65`), `CarryOrder` (`bd.CarryOrdering`, then `eventlog.RecordCarry`, `:66-70`), `PublishChart` (`bd.Show` + `bd.PublishAll`, `:120-132`), `CopyNotes` (`bd.Show` + `bd.Update`, `:77-86`) | `Mainline`, `Replay`, `Seed`, `Cut`, `Adopt`, `CopyRef`, `Head`, `MergeBase` (git) |

That makes 5 bd fields in rebase, 13 in `remnant.Seams` and 13 more in `RespinSeams`.
Of these, 23 are bound as a bare `bd.X` value (rebase 5, `Real` 12, `RealRespin` 6). The
other 8 are func literals or package funcs that reach bd. Production code also calls
bd directly outside the seams, but only pure helpers: `bd.IsNotFound`,
`bd.PausedCauses`, `bd.ParseRemnantBody`, the `bd.Format*` helpers, `bd.FirstWord`,
`bd.ContextOf` and `bd.RepoStampOf` (`grep -n 'bd\.[A-Z][A-Za-z]*('` over the three
files; `bd/bd.go:791`, `bd/succession.go:443-462,1206`). The one exception is inside
`respinOf`, which builds its own function-local `Seams{Landed: bd.RemnantLanded, Show: bd.Show}`
(`remnant/respin.go:91`).

### 1.2 The callers' vars, and who stubs them

| var | where | stubbed by | what the stub scripts |
|---|---|---|---|
| `rebaseSeams = rebase.Real` | `rebase_verb.go:13` | root `TestRunRebaseExitCodes` (`main_test.go:3673-3712`), `TestRunRebaseRefusesCrewmate` (`:3722-3727`) | a whole `rebase.Seams` literal. bd: `Show` (`mc-gone` "not found", `mc-down` "dolt unreachable", otherwise an open Chart) and `Spawn` (`mc-new`). git: `Repo`, `Strategy`, `HasBranch`, `Landed`, `Base`, `Head`, `IsAncestor`. `Members`, `AddBlocker`, `Unpause`, `Fetch` and `FindOpenMR` stay nil: a Chart under the local strategy never reaches them (`rebase/rebase.go:124-133,178-192`). The crewmate test's `Show` fails the test if it is reached |
| `remnantSeams = remnant.Real`, `respinSeams = remnant.RealRespin` | `remnant_verb.go:14,17` | **no root test** | — |
| `requestRebase` (`func(id) { return rebase.Request(rebase.Real, id) }`) | `tui/graphforms.go:35` | `TestNewMenuRebaseRowOnlyOnOpenChartOrCheckpoint`, `TestNewMenuRebaseFlashPerOutcome`, `TestNewMenuRebaseRowOnBehindMainlineBuild` (`tui/graphforms_test.go:533,569,619`) | the whole act: an `Outcome` and an error |
| `remnantSeams = remnant.Real` (tui's own) | `tui/remnantrow.go:28` | `stubBranches` (`tui/remnantrow_test.go:140-145`) and `TestChartRemnantDropDialogAndStrandedDetail` (`tui/remnantchart_test.go:117-119`) | **only `HasBranch`, a git field**, for the drop dialog's ref list (`tui/remnantrow.go:168-172`) |
| `runRemnantDrop` (`func(id) { return remnant.Drop(remnantSeams, id) }`) | `tui/remnantrow.go:29` | `stubRemnantDrop` (`tui/remnantrow_test.go:129-136`): `TestDropDialogOmitsARefAlreadyGone`, `TestXOnRemnantOpensDropDialogAndYDrops`, `TestXOnRemnantRefusedWhileBlockedOrLive` | the whole act: the ids it is called with, and an error |

**The bead's premise needs one correction.** Root tests stub `rebaseSeams` only. No
root test names `remnantSeams`, `respinSeams` or `runRemnant`, and no root test
mentions `remnant` at all (`grep -n 'remnant' *_test.go` finds nothing). The tui stubs
replace whole acts (`requestRebase`, `runRemnantDrop`) or one git field (`HasBranch`).
**No tui test scripts a bd field of either struct.**

### 1.3 The rigs

| rig | where | tests reaching it | lines | bd fields it scripts | non-bd fields it scripts |
|---|---|---|---|---|---|
| rebase `fake` + `rec` | `rebase/rebase_test.go:15-62` | 6 | 48 | all 5. `Show` answers the one container and "not found" for anything else. `Spawn` logs parent and successor and returns `mc-new, created`. `Members` returns none. `AddBlocker` and `Unpause` log into `edges`/`unpaused` and into the shared `order` | `Repo`, `Strategy` (local), `Fetch` (logs `fetch` into `order`), `HasBranch`, `Landed`, `Base` (logs `base` into `order`), `Head` (records the repo), `IsAncestor`, `FindOpenMR`. `FetchPush` is left nil |
| remnant `fake` / `newFake` / `seams` | `remnant/remnant_test.go:14-93` | 12 directly; it is also the base of every rig below (45 in all) | 80 | all 13. `Show` reads the `beads` map with `closed` folded in. `Landed` → `cp`. `OpenBlockers`, `OpenChildren`, `OpenPivots` and `Renumbers` return slices. `AppendLines` mirrors `bd.AppendLines`' skip of a held line (`:56-66`). `ForceCloseAll`, `Close`, `Block` and `NewOffshoot` log. `FindOffshoot` matches on the last filed title. `HasRespin` returns a flag | `Moves`, `Kept`, `HasBranch`, `DeleteBranch` (logs into `deleted`). `Stranded` is left nil |
| `chartFake` | `remnant/remnant_test.go:361-373` | 5 | 13 | as `fake`, with the landed `cp` a Chart | `Stranded` (checks the range it is asked for) |
| `respinFake` / `newRespinFake` / `seams` | `remnant/respin_test.go:19-109` | 15 | 91 | `fake`'s, with `Block` logged into `blocks`, plus `SpecOf`, `Initiative`, `RespinOf`, `SpawnRespin` (once), `Publish` (closes `r`), `Children` (the members filed so far), `NewMember` (`m1`, `m2`, …), `SupersededBy`, `Supersede` | `Mainline`, `Replay`, `Seed`, `Cut`, `Adopt` (`ErrNoCutRef` for `b3`). `Stamp`, `CopyRef`, `CarryOrder`, `PublishChart`, `CopyNotes`, `Head` and `MergeBase` are left nil: the Checkpoint path does not reach them |
| `chartRespinFake` / `newChartRespinFake` / `seams` | `remnant/respinchart_test.go:21-58` | 3 directly, plus 10 through `refileFake` and `chartSweepFake` | 38 | `respinFake`'s, plus `OpenBlockers` on `cp` that **answers by call count** (none on the first call, `laterBlk` after), `Stamp`, `CopyNotes`, `CarryOrder`, `PublishChart` | `CopyRef` |
| `refileFake` | `remnant/respinchart_test.go:228-247` | 8 (2 also through `chartSweepFake`) | 20 | seeds closed children and `Child:`/`Kept:` lines into the Remnant body | — |
| `chartSweepFake` | `remnant/respinchart_test.go:375-398` | 2 | 24 | `Children` and `NewMember` over a shared `kids` slice; `renum` holds a closed Renumber | `Moves`, `Head` |

Per file (static):

| file | tests | reach a rig | lines of those |
|---|---|---|---|
| `rebase/rebase_test.go` | 6 | 6 | 191 |
| `remnant/remnant_test.go` | 18 | 16 | 286 |
| `remnant/respin_test.go` | 16 | 15 | 386 |
| `remnant/respinchart_test.go` | 17 | 14 | 332 |
| **both packages** | **57** | **51** | **1,195** |

The 6 that reach no rig test pure helpers: `TestChildLinesPutsKeptBeforeChild`,
`TestStrandedChildrenSkipsRemnantAndApprovalSkipIsCheckpointOnly`,
`TestChildLineMarksADraftByItsStatus`, and the three
`TestChartRespinBody*` tests.

**No rig is as large as `stubActions`.** tui's `stubActions` reached 420 tests in 66
files (`docs/research/tui-tests-bd-stubs-and-bdtest-gaps.md:187`). The base remnant
`fake` reaches 45 tests in 3 files. **No rig prototype is triggered.**

## 2. How many tests reach bd, and through what

| group | rebase | remnant | root | tui |
|---|---|---|---|---|
| script a bd field through a rig | 6 | 45 | 2 (`rebaseSeams`) | 0 |
| stub a whole act that wraps a struct with bd fields | — | — | — | 6 (`requestRebase` 3, `runRemnantDrop` 3) |
| read a production bd field (`PROBE REAL`, bd fields) | 0 | 0 | 0 | 0 |
| read a production non-bd field | 0 | 0 | 0 | 1: `TestXHintAvailabilityAndPressAgree` reads `remnant.Real.HasBranch` 3 times (git, in tui's scratch repo) |
| exec the bd CLI | 0 | 0 | 0 from these tests | 0 from these tests |
| on a `bdtest` fake | 0 | 0 | 0 | 0 |

- **No test in rebase or remnant reaches bd today.** The whole-package runs under the
  probe logged no `PROBE` line, with or without the floor TestMain. The probe does fire.
  In the sanity test, without a TestMain, `rebase.Real.Show("zz-1")` logged
  `PROBE REAL rebase.Real.Show -> jayulabs.org/mugicrew/bd.Show`, then
  `PROBE EXEC [show zz-1 --json] sealed= false`, and it reached the devShell's real bd
  (`Issue zz-1 not found`). `RealRespin.SpecOf` likewise ran
  `bd dep list zz-1 --direction=down --json -t caused-by` against the live graph.
  **Only the rigs keep these tests off the live graph.** Nothing structural stops a new
  test that passes `Real` from reaching it.
- In root, `TestRunRebaseExitCodes` and `TestRunRebaseRefusesCrewmate` passed under the
  probe with no `PROBE REAL` line: the stub covers every field the Chart path reaches.
- In tui, no test reached `rebase.Real` or a bd field of `remnant.Real`. So no test
  presses `r` or confirms a drop without its stub. The one production read is
  `HasBranch`, a git field (above).
- The other exec the tui log shows, `[update mc-r --if-status open --status in_progress …]`
  under `TestRunNowClaimHoldsTheLockFromBeforeTheClaim`, is that test's subject.
  It installs `bd.CLI()` over a fake bd on `PATH` (`tui/runhost_test.go:192,201`).
  It is not a rebase or remnant read.

## 3. Which tests' bd half is joined to another seam

- **One order assertion joins git and bd.** rebase's `rec.order` takes `fetch`,
  `pushfetch` and `base` from git seams, and `edge:<id>` and `lift:<id>` from the bd
  seams `AddBlocker` and `Unpause` (`rebase/rebase_test.go:36,39,53,58,256`).
  - `TestRequestEdgesBehindMainlineMembers` asserts `base,edge:mc-p,lift:mc-p`
    (`:242`). Its subject is "edge must precede lift" (`:243`), which is bd only. The
    leading `base` is git, and it is ordered before the spawn by data anyway: the base
    pin is written into the successor's body (`rebase/rebase.go:141-157`).
  - `TestFiledShape` (`fetch,base`, `:163`) and `TestPushFetchesBeforeLandedRead`
    (`pushfetch,base` / `base`, `:252-262`) are git only.
  - This is the case ADR 0463 item 1
    (`docs/adr/0463-mugicrew-session-tests-split-cross-seam-order…`) splits. The bd
    half reads from `Calls()` (`bd/bdtest/bdtest.go:122`): `AddEdge mc-p,<blocker>`
    before `RemoveLabel mc-p`, the shape the binding probe logged (§6.2). The git half
    stays on `rec.order`.
- **remnant keeps bd and git in separate lists.** `appended`, `closed`, `forced`,
  `filed` and `blocked` are bd, and `deleted` is git (`remnant/remnant_test.go:14-31`).
  `seeds`, `cut` and `adopted` are git, and `members`, `supersedes`, `spawned`,
  `published` and the Chart's `stamped`, `notes`, `carried` and `published` are bd
  (`remnant/respin_test.go:19-33`, `remnant/respinchart_test.go:21-29`). The tests
  assert end states or per-list contents, so none needs splitting.
- **One stub's answer changes with the call count.** `chartRespinFake`'s `OpenBlockers`
  on `cp` answers none on the first call and `laterBlk` after
  (`remnant/respinchart_test.go:37-45`). The first read is `take`'s freeze check. The
  later read is `respinChartLegs`' carry of the landed Chart's blockers onto the respin
  (`remnant/respin.go:354-356`). `TestChartRespinCutsAChartFromMainlineAndRetiresTheLandedOne`
  sets `laterBlk` (`:62`). Between the two reads, `Respin` runs `Mainline`, `Replay`,
  `SpawnRespin`, `Seed` and `Cut` (`remnant/respin.go:251-317`). `Seed` and `Cut` are
  git seams that stay. So a `Seed` from inside the test's `Cut` stub carries this
  without counting calls, as ADR 0467 item 5 seeded at the fence.
- **Crash-and-rerun tests rely on a write that fails once and then heals.** They:
  - fail `Close("e1")` once in `TestOffshootRerunAfterAFailedCloseReusesTheSignal`
    (`remnant/remnant_test.go:276-299`);
  - fail `Supersede`, or the git `Adopt` or `Cut`, and then re-run with `f.seams()`
    (`remnant/respin_test.go:390-445,498-519`);
  - simulate a crash before the publish landed by `delete(f.closed, "r")`
    (`remnant/respinchart_test.go:120-134`).

## 4. Installing the floor and fence today: nothing fails, nothing leaks

Floor run with the rigs still in place: **rebase 6/6 and remnant 51/51 pass**, and the
whole-package runs exit 0. Neither printed a leak verdict, and the exec hook logged
nothing. This follows from §2, since no test reaches bd. The floor changes nothing until
the rigs lose their bd halves.

Converting them changes one thing: **the fake path takes the real land lock.**
`AppendLines` runs under `bd.WithLandLock` (`bd/remnant.go:64-77`, `bd/core.go:203-209`).
That flocks `<git common dir>/mugicrew/land.lock` (`git/git.go:204-229`). remnant's
tests run in the package directory, inside the Workspace's own repo, so a converted
test would flock the live repo's land lock. The scripted `AppendLines`
(`remnant/remnant_test.go:56-66`) takes no lock today. tui's `TestMain` already enters
a scratch repo for this reason (`tui/live_test.go:50`, "a test that reaches a helper
taking the land lock locks a scratch repo"). So remnant's new `TestMain` wants
`gittest.EnterScratchRepo` too, or each converted test wants `gittest.InScratchRepo(t)`.
The binding probe ran `AppendLines` on the fake inside `InScratchRepo` and passed (§6.2).

## 5. Call order and re-exec

- No test in rebase or remnant re-execs (§1), so neither `TestMain` needs a re-exec
  branch before the floor.
- Root's `TestMain` has a re-exec branch (`MUGICREW_TEST_MAIN`, `main_test.go:1143-1151`)
  ahead of its floor. Its two rebase tests call `runRebase` in process, so they do not
  touch it.
- Neither package dispatches. The CREW.md backstop fork trap does not apply, and no
  `runEffort`-style default refusal is needed (contrast ADR 0465 item 5).
- tui's `TestMain` gives `planWithdraw`, `runWithdraw`, `planCancel` and `runCancel` a
  "not stubbed" default (`tui/live_test.go:69-78`). It gives none to `requestRebase` or
  `runRemnantDrop`. A tui test that pressed `r` unstubbed would run `rebase.Request`
  on the floor, read `Show` as not found, and flash a refusal; it would not write. One
  that confirmed a drop unstubbed would refuse at `Show`. No test does either today
  (§2).

## 6. What the floor and the fake lack for these tests

### 6.1 The floor's answers against today's rigs

On the floor, every read answers empty or not found, and every write refuses by name
(`bd/bdtest/floor.go:36-60`). Every rig in §1.3 scripts beads that exist, such as the
container, the Remnant and its children. So each of the 51 tests needs a seeded fake.
None is satisfied by the floor.

### 6.2 Which bound fields run under the fake today

Pinned output of the sealed-binding probe. The fake was seeded with:

- an Initiative `ws-in`;
- a Checkpoint `ws-cp` under it;
- an open Build `ws-b` under `ws-cp`, labelled `paused:behind-mainline`;
- a Remnant `ws-r`;
- an Errand `ws-e`;
- a closed Build `ws-cpn` with notes.

```
PROBE fake  rebase.Show                  core         ws-cp | <nil>
PROBE fake  rebase.Members               core         1 | <nil>
PROBE fake  rebase.Spawn                 core         ws-cp.1true | <nil>
PROBE fake  rebase.AddBlocker            core         <nil> | <nil>
PROBE fake  rebase.Unpause               core         <nil> | <nil>
PROBE fake  remnant.Landed               core         false | <nil>
PROBE fake  remnant.OpenBlockers         core         0 | <nil>
PROBE fake  remnant.OpenChildren         core         2 | <nil>
PROBE fake  remnant.OpenPivots           core         0 | <nil>
PROBE fake  remnant.Renumbers            core         0 | <nil>
PROBE fake  remnant.FindOffshoot         core         false | <nil>
PROBE fake  remnant.HasRespin            core         false | <nil>
PROBE fake  remnant.AppendLines          core         <nil> | <nil>
PROBE fake  remnant.Block                core         <nil> | <nil>
PROBE fake  remnant.NewOffshoot          SEALED        | bd create --type task --labels kind:signal --no-inherit-labels --title Offshoot --description body --silent --deps discovered-from:ws-r: refused: the
PROBE fake  remnant.Close                core         <nil> | <nil>
PROBE fake  remnant.ForceCloseAll        core         <nil> | <nil>
PROBE fake  respin.SpecOf                core         false | <nil>
PROBE fake  respin.Initiative            core         ws-in | <nil>
PROBE fake  respin.RespinOf              core         false | <nil>
PROBE fake  respin.Children              core         2 | <nil>
PROBE fake  respin.SupersededBy          core          | <nil>
PROBE fake  respin.SpawnRespin           core         bdct-2 | <nil>
PROBE fake  respin.NewMember             core         ws-cp.2 | <nil>
PROBE fake  respin.Supersede             core         <nil> | <nil>
PROBE fake  respin.Stamp                 core         <nil> | <nil>
PROBE fake  respin.CarryOrder            core         <nil> | <nil>
PROBE fake  respin.CopyNotes             SEALED       <nil> | bd update ws-cp --notes a note: refused: the bd CLI is sealed while a non-cli Core is installed (bdtest); route this helper through bd.Core
PROBE fake  respin.Publish               core         <nil> | <nil>
PROBE fake  respin.PublishChart          core-err     <nil> | bd batch: line 1: bd show x --json: exit status 1: Issue x not found
```

The fake logged its Core calls in this order, `Show ws-cp`, `List`, `List`, `Create`,
`Edges ws-b`, `AddEdge ws-b,ws-e`, `RemoveLabel ws-b`, …, ending in
`Batch ws-cp,ws-r,ws-cp`. The `PublishChart` error comes from the probe's seed, not
from a gap. The reason `respun: x` names a respin `x` that was never seeded, so the
fake's `Batch` refused the `supersedes` edge to it. The call reached the Core
(`Batch`). The floor rows matched the floor's contract: empty or not-found reads
(`bd show ws-cp --json: exit status 1: Issue ws-cp not found`), named write refusals
(`bdtest floor: AddEdge refused: this test seeded no graph (bdtest.New)`), and the same
two sealed rows. On the floor, `CopyNotes` stops at its `Show` before the `Update`.

**Two bound fields do not run on the fake. Both are bd-package work, not fake gaps:**

| field | what happens | rigs that script it | what it needs |
|---|---|---|---|
| `remnant.Real.NewOffshoot` = `bd.NewRemnantOffshoot` | **sealed**: it runs `run(append(unparentedArgs(…), "--deps", "discovered-from:"+remnantID)...)`, the raw CLI (`bd/remnant.go:141-145`) | `fake.NewOffshoot`: the 13 tests that call `Offshoot` reach it or refuse before it | a `Core.Create` form. Phase 10 gave `NewSignalWithRef` the same move, to `createUnparented` (`bd/bd.go:140-146,192-194`). `CreateSpec.Deps` already carries a typed edge from the new bead (`bd/core.go:130`), so `discovered-from:<remnant>` fits it |
| `remnant.RealRespin.CopyNotes` = `copyNotes` | **sealed**: after `bd.Show(old)` it runs `bd.Update(new, []string{"--notes", …})` (`remnant/respin.go:77-86`), and `Update` is the raw CLI (`bd/bd.go:1015-1027`) | `chartRespinFake.CopyNotes`: `TestChartRespinAdoptsAFinishedGrillingsBranchAndCopiesItsNotes` | **a Core surface that does not exist yet.** Core's whole-field set is `description`, `metadata`, `parent`, `title`, `priority` (`bd/core.go:105-115`), and the fake's `applyField` refuses any other (`bd/bdtest/bdtest.go:1042-1071`). Core's only notes write is the commutative `AppendNotes` (`bd/core.go:54-56`). `copyNotes` *replaces* the notes. So it needs a `notes` Field (cli, fake, contract) plus a write class, or a ruling that an append onto a fresh re-file is equivalent. That is for the write-site research |

All the other bd fields already run on the Core, including `AppendLines` under the land
lock's Serializer and `SpawnRespin`'s Draft create.

### 6.3 Gaps in the fake for these tests' assertions

| what the rigs express | where | on the fake |
|---|---|---|
| a bead, or a scripted not-found | rebase `Show` (`rebase/rebase_test.go:28-33`), remnant `Show` (`remnant/remnant_test.go:43-52`), root `mc-gone` | seed the bead. An unseeded id answers `notFound` (`bd/bdtest/bdtest.go:166-170`), which `bd.IsNotFound` accepts (`bd/succession.go:1206-1208`) |
| an infrastructure error from a read | `TestRequestShowOutageIsAnErrorNotARefusal` (`:184-190`), root `mc-down` | `FailOn("Show", id, err)` (`bd/bdtest/bdtest.go:100`) |
| a write that fails once, then a re-run that succeeds | `TestOffshootRerunAfterAFailedCloseReusesTheSignal`; `TestRespinCrashAfterNewMemberFilesNoSecondMember` (`Supersede`) | `FailOn("Close", "e1", err)`, then `Heal("Close", "e1")` (`bd/bdtest/bdtest.go:100-112`) before the re-run. A `FailOn` fails before any write (`enter`, `:144-155`), as the stubs do |
| a crash before the publish landed | `TestChartRespinRerunAfterACrashConvergesOnOneRespinChart`, `delete(f.closed, …)` (`remnant/respinchart_test.go:125-126`) | `FailOn("Batch", "r", err)` on the first run, then `Heal`. `PublishAll` is one `core.Batch` (`bd/draft.go:85-101`), so a failed batch leaves the Draft and the Remnant open |
| the landed container a Remnant belongs to | `Landed` → `cp` | seed a `related` edge to a Checkpoint, or make the Remnant a child of a Chart (`bd/remnant.go:121-126`). The fake models `related`, `parent-child`, `caused-by`, `discovered-from` and `supersedes` edges (`bd/bdtest/bdtest.go:547-566`) |
| Renumber Checkpoints, open pivots, open blockers and open children | `renum`, `pivots`, `blockers`, `children` | seed `caused-by` edges, pivots, blocking edges and children. These run on `Edges` and `List` (§6.2) |
| a blocker that appears between the two reads of the landed Chart's blockers | `chartRespinFake.OpenBlockers` (§3) | `Seed` the blocker edge from the test's git `Cut` (or `Seed`) stub, which runs between the two reads. No bdtest hook is needed |
| edge before lift | rebase `order` (§3) | `Calls()`: `AddEdge` before `RemoveLabel` for the member; the end state is `BlockedBy` set and the label gone |
| what got closed, and why | `closed`, `forced` (remnant) | `ClosedByRun()` and each bead's `CloseReason` (`bd/bdtest/bdtest.go:708-714`). Forced versus plain does not show in the end state. The fake's plain `Close` refuses a bead with an open child or blocker (`:684-698`), which tells the two apart when a test needs it |
| the offshoot Signal, members, the respin Draft | `filed`, `members`, `spawned` | `CreatedByRun()` (`bd/bdtest/bdtest.go:716-721`), once `NewRemnantOffshoot` has a Core form (§6.2) |
| the Supersede pairs, the Stamp label, the carried order | `supersedes`, `stamped`, `carried` | end state: `SupersededBy` reads the `supersedes` edge back (§6.2), the label is on the bead, and the moved edges are on the successor |
| the notes copied onto a re-file | `notes` (`remnant/respinchart_test.go:50`) | **blocked** on the `notes` Core surface (§6.2) |
| `AppendLines`' skip of a held line | `remnant/remnant_test.go:56-66` | the real `bd.AppendLines` runs on the fake (§6.2), so the skip is production code, not a stub's imitation. It needs a scratch repo for the land lock (§4) |

**bdtest needs no new hook for these tests.** Its failure injection (`FailOn`/`Heal`),
`Calls()`, `ClosedByRun()`, `CreatedByRun()` and `Seed` cover every row. What is
missing is in `bd` and in Core, not in the fake's test surface:

1. a `Core.Create` form for `NewRemnantOffshoot`;
2. a Core whole-field `notes` write, with its fake and contract-test arms, for
   `copyNotes`. Adding a Field to Core touches `bdtest`'s `applyField`, so bdtest gains a
   case, but not a test hook.

That is in line with ADR 0463, ADR 0465 and ADR 0467 item 7, which refused a bdtest hook
that only one package needs.

## 7. Size against the ceiling

ADR 0467 item 8 puts phase 3's ceiling at "about +4k / −3.3k". Measured with
`git show --numstat` on this tree:

| commit | total | `_test.go` | `bd/` |
|---|---|---|---|
| `a0d9eb7e` (phase 3) | +3,350 / −2,511 | +2,700 / −2,207 | +673 / −77 |
| `fbc04172` (phase 9) | +1,185 / −828 | +1,021 / −719 | +170 / −10 |
| `ce783c5d` (phase 10) | +989 / −666 | +946 / −603 | +61 / −40 |

Phase 10's research counted 117 bd-reaching tests
(`docs/research/withdraw-jira-contexts-robin-sanji-tests-bd-stubs-and-bdtest-gaps.md` §2).
So phase 10 ran at about 8.1 added and 5.2 removed test lines per test. Earlier phases
ranged from 4.4 to 15.3 added and 3.6 to 12.6 removed (that doc's §7).

Applied here. The counts are measured; the rates are assumptions, and no test was
converted:

| part | basis | added | removed |
|---|---|---|---|
| 51 rig-reaching tests in rebase and remnant (1,195 lines of test funcs), plus root's 2 | 53 tests at 4.4 to 15.3 added and 3.6 to 12.6 removed per test | 235 to 810 | 190 to 670 |
| rigs and `TestMain`s | The bd halves of the rigs go: about 15 of rebase `fake`'s 48 lines, 55 of remnant `fake`'s 80, 45 of `respinFake`'s 91 and 20 of `chartRespinFake`'s 38. Seeding helpers replace them. Two `TestMain`s at +15 to +25 each, remnant's with a scratch repo (§4) | 90 to 170 | 120 to 140 |
| tui | the stubs are act-level or git (§1.2), so tests do not change. `remnantSeams` keeps its git half | 0 to 10 | 0 to 10 |
| non-test outside `bd/` | 31 bd fields and their `Real`/`RealRespin` lines go (§1.1); 63 call sites are renamed in place (`grep -o` counts 6 in rebase and 57 in remnant) | 70 to 120 | 90 to 150 |
| `bd/` | a `Core.Create` form for `NewRemnantOffshoot`; a `notes` Field across Core, cli, fake and contract (§6.2); Serializers that the write-site ruling names | 30 to 150 | 5 to 30 |
| scan | `bdscan_test.go` learns value uses anywhere inside a package-level var initializer, the keyed form and a planted nested field (Chart Notes) | 60 to 150 | 10 to 40 |
| **whole Checkpoint** | | **about +0.5k to +1.4k** | **about −0.4k to −1.0k** |

At phase 10's own rate the Checkpoint is about +0.8k / −0.6k. **The estimate is under
the ceiling in every case.** The high end is about 35% of ADR 0467's +4k and about 42%
of the measured `a0d9eb7e` total of +3,350. One Checkpoint holds. Nothing here argues
for a split. If one were wanted, remnant's respin half (`respin_test.go` and
`respinchart_test.go`: 29 of the 51 tests, both sealed fields of §6.2, and every
crash-and-rerun case of §3) is the natural seam.

## Open questions / gaps

- **For the Chart's grilling.** No primary source decides:
  - how `copyNotes` reaches bd without the CLI (§6.2). The options are a new Core
    `notes` Field with a write class, or `AppendNotes` onto a re-file that is born
    with empty notes. Either way the write-site research owes the write class. The
    test move cannot finish for `TestChartRespinAdoptsAFinishedGrillingsBranchAndCopiesItsNotes`
    without it;
  - whether `requestRebase` and `runRemnantDrop` stay as tui act seams. They wrap a
    whole act, are not bd selectors, and the Chart's scan rule would not flag them
    (§1.2). If they stay, should tui's `TestMain` give them a "not stubbed" default
    like `runWithdraw` (§5)?
  - whether `TestRequestEdgesBehindMainlineMembers` keeps `base` in its order
    assertion or splits it per ADR 0463 item 1 (§3);
  - whether remnant's `TestMain` enters a scratch repo package-wide (tui's form) or
    each test that reaches `AppendLines` takes `InScratchRepo` (§4).
- **The `Cut`-stub seed point for the later-blocker test is traced but not run.**
  `respinChartLegs`' second `OpenBlockers` read follows `Cut` in `Respin`
  (`remnant/respin.go:317,354-356`). No converted test exercised it.
- **Per-field reader counts were not taken.** The probe wrapped production fields,
  not the rigs' scripted ones. Every rig installs all its bd fields, so §2 counts tests
  per rig, not per field read at runtime.
- **The estimate is not measured.** §7 scales earlier phases' per-test rates. No test
  was converted. The `bd/` work (`NewRemnantOffshoot`'s Core form, the `notes` Field)
  is sized by judgement.
- **Unrelated failure seen during the root run.** `TestPagesWorkflowShape` fails on
  `0bf6cdaa` without any overlay: `pages_workflow_test.go:74: pages.yml lacks "actions/upload-pages-artifact@v4"`
  and `… "actions/deploy-pages@v4"`. It is outside this question, and the root rebase
  tests pass.
