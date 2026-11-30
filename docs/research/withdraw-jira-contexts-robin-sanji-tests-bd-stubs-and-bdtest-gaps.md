# The withdraw, jira, contexts, robin and sanji tests: which reach bd, through which rig, and what bdtest lacks to seed them

Status: Research (input to the Spec of Chart "withdraw, jira, contexts, robin, sanji and the last tui and root bindings reach bd only through bd.Core, with a module-wide bd var scan", mc-5bg93.47)
Date: 2026-11-29
Bead: mc-5bg93.47.4

## Purpose

Phase 10 removes the last 13 bead-level `bd.X` bindings and moves the five packages'
tests onto phase 9's rig. That rig is a per-test `bdtest` fake over the sealed floor,
behind the shared bd fence, installed in `TestMain` (ADR 0441
(mugicrew-tui-tests-run-on-a-per-test-bdtest-fake…), ADR 0461
(mugicrew-root-tests-run-on-a-sealed-floor-behind-a-shared-bd-fence), ADR 0465
(mugicrew-loop-chopper-brook-tests-run-on-the-floor…)). This doc answers these
questions for each package:

- which tests reach bd, and through what: a stub, a `bdtest` fake, or the real CLI;
- which stub rig each uses, how large it is, and whether any is as large as tui's
  `stubActions` (the trigger for a rig prototype);
- what fails or leaks once `TestMain` installs the floor and fence;
- what bdtest lacks for these tests;
- the Checkpoint's size against phase 3's ceiling (a0d9eb7e, roughly +4k / −3.3k), and
  which package to split off if it runs past;
- whether deleting root `bdvars_test.go` for the module-wide scan loses any coverage.

The shape follows `docs/research/loop-chopper-brook-tests-bd-stubs-and-bdtest-gaps.md`.

Method. Everything ran on this tree at `f708e967` (`go version go1.26.7 linux/amd64`,
`bd version 1.3.0 (dev)`, `CGO_ENABLED=0`). Paths are relative to `apps/mugicrew/`.
The tools were throwaway and lived in `/tmp/w5scan`. Nothing but this doc is
committed.

- **Static scan.** A `go/ast` pass over each package's `*_test.go`. For each `Test*`
  func it follows same-package helpers by bare name to the seam vars they assign (`x = …`
  or `&x`). It counts the lines of each `Test*` func.
- **Runtime probe.** A `go test -overlay` build. Every production read of a seam became
  `probeSeam("x", x)`. That logs "prod" if the value's code pointer equals the binding's
  at package init, and "stub" otherwise.
  - The seams probed: withdraw's 6 `bd.X` vars, plus `draftsOf`, `dropDrafts` and
    `takeInventory`; jira's 3; contexts' 2; robin's and sanji's `showBead`.
  - The same overlay logs every bd CLI exec attempt at `bd/bd.go:29` (`runIn`) and
    `bd/draft.go:47` (`runBatchOnce`), before the seal check.
  - A `bd` shim first on `PATH` logs argv, cwd and `BEADS_DIR`, then exits 1.
  - Each test ran alone (`-test.run '^Name$'`) from its package directory, then once as
    a whole package.
- **Floor run.** A second overlay added the root's `TestMain` shape (`main_test.go:1177-1191`)
  to each package: `bd.PinActor(bdtest.Actor)`, `bdtest.FenceBd(pkg)`,
  `bd.Use(bdtest.Floor())`, `m.Run()`, then `bdtest.LeakVerdict`. Every test ran again,
  alone and as a whole package, with its stubs still installed.
- **Sealed-binding probe.** A throwaway withdraw test called each bound helper once on a
  seeded `bdtest.New` graph and once on the floor, both in `gittest.InScratchRepo(t)`
  (§6.2).
- **Module scan prototype.** A `go/ast` pass over every non-test `.go` file outside
  `bd/`. It lists each package-level `var` or `const` whose value is a `bd.X` selector,
  marked as a func or not by parsing package `bd` (§8).

## 1. The bd seams, and the rigs that stub them

| package | `Test*` funcs | test files | lines of `Test*` funcs (of the files) | `TestMain` |
|---|---|---|---|---|
| withdraw | 93 | 8 | 1,563 (2,143) | none |
| jira | 15 | 2 | 190 (281) | none |
| contexts | 16 | 1 | 276 (361) | none |
| robin | 21 | 3 | 317 (410) | none |
| sanji | 14 | 1 | 213 (296) | none |

The bead's figures hold: withdraw has 93 tests in 2,143 file lines, and no package has a
`TestMain` (`grep -l 'func TestMain'` over the five packages finds none). No test in the
five names `bdtest`, `os.Args[0]`, `os.Executable` or `selfexe` (`grep -l` over their
`*_test.go`). **No test is on a fake yet, and none re-execs the test binary.**

The bindings (`bd.X` vars):

| package | file | bindings |
|---|---|---|
| withdraw | `withdraw/withdraw.go:191-197` | `listAll` (`bd.ListAll`), `forceClose` (`bd.ForceCloseAll`), `casClaim` (`bd.Claim`), `unclaim` (`bd.Unclaim`), `releaseChain` (`bd.ReleaseChain`); `required` (`bd.RequireInitiativesOn`, sanctioned, stays) |
| jira | `jira/intake.go:12-14` | `NewSignalWithRef`, `CarrierOf`, `Retire` (exported) |
| contexts | `contexts/contexts.go:95,156` | `ShowBead` (`bd.Show`, exported), `addStamp` (`bd.StampRepo`) |
| robin | `robin/robin.go:100` | `showBead` (`bd.Show`) |
| sanji | `sanji/sanji.go:22` | `showBead` (`bd.Show`), passed by value to `contexts.FocusUnder` (`sanji/sanji.go:48`) |

Withdraw has two more vars that reach bd but are not `bd.X` selectors:

- `draftsOf`, a func literal over `bd.Drafts` (`withdraw/inventory.go:176-179`);
- `dropDrafts = session.DropDraftsWith` (`withdraw/cleanup.go:52`). That runs
  `bd.DeleteDrafts` and `bd.ClearMetadataUnder` (`session/tmux.go:686-690`).

Neither is in the Chart's 13, and neither the root scan nor the module scan sees them (§8).
Withdraw's only direct Core read with no seam is `bd.Drafts` inside `draftsOf` itself.

**Three of the bindings are stubbed from other packages' tests**, so removing them reaches
beyond the five packages. Static and runtime counts:

| binding | stubbed in | tests reaching the assignment | tests that read the stub |
|---|---|---|---|
| `contexts.ShowBead` | withdraw `newWorld` (`withdraw/inventory_test.go:43-46`) | 25 | 16 |
| `contexts.ShowBead` | `tui/dropkept_test.go:18-29` | 1 | 1 (`TestDropKeptTreeRefusesDirtyChildTree`) |
| `contexts.ShowBead` | `session/nested_test.go:104-108` | 1 | 1 (`TestDropEmptyEffortActsInTheChild`) |
| `contexts.ShowBead` | `main_test.go:2844-2848` | 1 | **0** (`TestIntegrateFromInsideTheChildRefusesAnUnlabelledLeaf`; it already seeds `bdtest.New`, `:2843`) |
| `jira.NewSignalWithRef`, `jira.CarrierOf` (and `jira.Retire` in one test) | root `intakeWorkspace` (`main_test.go:3007-3029`) and `:3098-3103` | 28 | 4 (`TestIntakeJira*`) |

The other 24 root tests reach `intakeWorkspace` through `latchWorkspace`
(`main_test.go:3125-3133`), which already seeds a fake. They never read the jira stubs:
the runtime probe logged no jira seam read in any of them. tui, session and root already
run on the floor and fence (ADR 0441, ADR 0463, ADR 0461), so their 6 stub readers move
to a seeded bead and do not change rig.

### 1.1 The rigs

| rig | where | tests reaching it (files) | lines | bd seams it stubs | non-bd seams it sets |
|---|---|---|---|---|---|
| withdraw `graph` | `withdraw/withdraw_test.go:30-49` | 67 (7) | 20 | `listAll` (the passed beads), `forceClose` (logged into `calls`), `casClaim` and `unclaim` (logged in order into the package var `cas`, errors from `casErr`); `required` → false | `takeInventory` → empty; `BEADS_DIR` → a temp dir "the real liveness holds" (`:36`) |
| withdraw `newWorld` | `withdraw/inventory_test.go:30-50` | 25 (4) | 21 | `contexts.ShowBead` (labels from `w.labels`), `draftsOf` → none | `readSessions`; a real two-repo Workspace (`contextstest.Workspace`) and `t.Chdir` |
| withdraw `stubDrops` | `withdraw/cleanup_test.go:15-23` | 12 (3) | 9 | `dropDrafts` (logged into `drafted`) | `killTmux` (logged into a separate `killed`) |
| withdraw `stubRelease` | `withdraw/withdraw_test.go:183-191` | 8 (2) | 9 | `releaseChain` (logged), `required` → false | — |
| jira `intakeWorkspace` | `jira/intake_test.go:24-46` | 10 (1) | 23 | `CarrierOf` → none, `Retire` → `t.Error`, `NewSignalWithRef` (logged) | a fake `acli` first on `PATH` |
| robin `launchTitled` | `robin/robin_test.go:40-47` | 12 (2) | 8 | `showBead` (title, body, error) | — |
| contexts, sanji | inline in each test | 2 and 1 | — | `ShowBead`, `addStamp`; `showBead` | — |

**No rig is as large as `stubActions`.** tui's `stubActions` reached 420 tests in 66 files
(`docs/research/tui-tests-bd-stubs-and-bdtest-gaps.md:187`). The largest rig here is
withdraw's `graph`: 20 lines, 67 tests in 7 files. **No rig prototype is triggered.**

## 2. How many tests reach bd, and through what

| group | withdraw | jira | contexts | robin | sanji | all |
|---|---|---|---|---|---|---|
| reach a bd seam (static assignment or a runtime read) | **91** (1,540 lines) | **10** (114) | **2** (63) | **12** (228) | **2** (78) | **117** (2,023) |
| of those, read a stub at runtime | 86 | 6 | 2 | 11 | 1 | 106 |
| assign a stub but read none | 5 | 4 | 0 | 1 | 0 | 10 |
| read a seam at its binding | 0 | 0 | 0 | 0 | 1 (by value, never called) | 1 |
| on a `bdtest` fake | 0 | 0 | 0 | 0 | 0 | 0 |
| exec the bd CLI in process | 0 | 0 | 0 | 0 | 0 | 0 |
| reach real bd (the shim) | 0 | 0 | 0 | 0 | 0 | 0 |
| reach none of the above | 2 | 5 | 14 | 9 | 12 | 42 |

- **No test in the five packages runs bd today.** The exec hook at `bd/bd.go:29` logged
  nothing, and neither did the shim, in any per-test or whole-package run. The hook does
  fire: a throwaway `bd.Show("zz-1")` in robin logged
  `EXEC show zz-1 --json | cwd= BEADS_DIR=<repo>/.beads sealed=false`, and the shim logged
  it reaching real bd with the devShell's graph. The tests are kept off bd only by their
  stubs. Nothing structural stops a new test from reaching the live graph.
- The sanji prod read is `TestLaunchPrototypeComposesSession`. It hands `showBead` at its
  binding to `contexts.FocusUnder` (`sanji/sanji.go:48`), which does not call it, because
  the test's Workspace declares no context. No exec was logged.
- Withdraw's 86 stub readers, per seam: `listAll` 65, `takeInventory` 36,
  `forceClose` 27, `casClaim` 22, `draftsOf` 19, `required` 19, `contexts.ShowBead` 16,
  `unclaim` 9, `dropDrafts` 5, `releaseChain` 4. Static reach is 67 for each seam `graph`
  sets, 25 for `newWorld`'s, 14 for `dropDrafts` and 9 for `releaseChain`.
- Jira's 6 stub readers each read `CarrierOf` and `NewSignalWithRef`. Two of them also
  read `Retire`. jira_test.go's 5 tests (`acli` only) reach no bd.
- Contexts: `TestOwnerResolvesThroughTheContainer` (`ShowBead`) and
  `TestStampCutStampsBeforeTheCutAndRetries` (`ShowBead`, `addStamp`).
- Robin: 11 of `launchTitled`'s 12 read `showBead`. Sanji: `TestLaunchPrototypeFocus`.

### 2.1 Per file (withdraw)

| file | tests | reach bd | lines of those | read a stub |
|---|---|---|---|---|
| withdraw_test.go | 31 | 30 | 491 | 29 |
| errand_test.go | 13 | 13 | 257 | 13 |
| inventory_test.go | 13 | 12 | 215 | 11 |
| landing_test.go | 10 | 10 | 147 | 10 |
| events_test.go | 9 | 9 | 142 | 7 |
| cleanup_test.go | 6 | 6 | 146 | 5 |
| defog_test.go | 6 | 6 | 92 | 6 |
| latch_test.go | 5 | 5 | 50 | 5 |

## 3. Which tests' bd half is joined to another seam

- **Order lists are bd-only.** Withdraw's `cas` interleaves only `claim` and `unclaim`.
  Five tests assert it as a joined string, for example
  `claim s2,claim in,unclaim s2` (`withdraw/withdraw_test.go:350,372,399,411`) and
  `unclaim s2` in `TestRefusalUnderFence` (`:433`). `calls` holds only `forceClose`. The
  order across batches is asserted on `calls` alone (`withdraw/errand_test.go:30,71,183`,
  `withdraw/withdraw_test.go:101,623`). `stubDrops` keeps the bd list `drafted` apart from
  the tmux list `killed` (`withdraw/cleanup_test.go:65`). `stubRelease`'s `rel` is checked
  apart from `calls` (`withdraw/withdraw_test.go:120,623-624`). So no test asserts one list
  across bd and a non-bd seam. ADR 0463 item 1's split
  (`docs/adr/0463-mugicrew-session-tests-split-cross-seam-order…`) has no work here. The
  bd-only orders read from `Calls()` (`bd/bdtest/bdtest.go:122`), or as end state.
- **Two stubs check the liveness fence when they are called.**
  `TestFenceHoldsDuringClose`'s `forceClose` fails the test if any member is acquirable
  (`withdraw/withdraw_test.go:324-335`). `TestFenceHeldDuringCleanup`'s `dropDrafts` does
  the same for `b1` (`:509-526`). This is the shape ADR 0441 item 5 names: a stub that
  reads another seam when it is called. `dropDrafts` is a session seam, not a `bd.X`
  binding, so it can stay. `forceClose` is a binding and goes (§6.3).
- **Stubs whose answer changes with the call count.** In `TestCloseFailureSparesClosedHITL`
  the third `listAll` read shows `s2` closed after a failed close
  (`withdraw/withdraw_test.go:381-392`). In `TestRefusalUnderFence` the second read adds a
  blocker `far` (`:421-428`). In `TestWithdrawErrandFailureBetweenBatches`, `forceClose`
  succeeds once and then fails, while `listAll` shows the first batch closed
  (`withdraw/errand_test.go:91-106`). `TestCancelFailedAtReleaseNamesHeadAndReleased`'s
  `releaseChain` fails on the second head (`withdraw/events_test.go:61-69`).

## 4. Installing the floor and fence today: nothing fails, nothing leaks

Floor run, one process per test, with the stubs still installed: **withdraw 93/93, jira
15/15, contexts 16/16, robin 21/21, sanji 14/14 pass**. The whole-package runs exit 0 in
all five. No package printed a leak verdict (`… tests must not run bd`), and the exec hook
logged nothing. This follows from §2, since no test reaches bd. The floor changes nothing
until the stubs go.

One fence detail matters for withdraw. `FenceBd` changes only `PATH`
(`bd/bdtest/realbd.go:28-46`), not `BEADS_DIR`. Withdraw's liveness holds are real file
locks under `$BEADS_DIR/mugicrew-efforts` (`liveness/liveness.go:131-139,187-190`). Only
`graph`'s `t.Setenv("BEADS_DIR", t.TempDir())` (`withdraw/withdraw_test.go:36`) keeps
them off the live graph's directory. A converted test that drops `graph` must keep that
line.

## 5. Call order and re-exec

- No test re-execs (§1), so no `TestMain` needs a re-exec branch before the floor.
- No package here dispatches. The CREW.md backstop fork trap (`.mugicrew/CREW.md`,
  "Dispatch tests fork the test binary") does not apply, and no `runEffort`-style default
  refusal is needed (contrast ADR 0465 item 5).

## 6. What the floor and the fake lack for these packages

### 6.1 The floor's answers against today's stubs

On the floor, every read answers empty or not-found and every write refuses by name
(`bd/bdtest/floor.go:36-60`). The stub readers in §2 all script beads, so each needs a
seeded fake. No stub answers what the floor answers.

### 6.2 Which bindings run under the fake today

Pinned output of the sealed-binding probe. The fake was seeded with an Initiative
`ws-in`, a Checkpoint `ws-cp` under it, a claimed Build `ws-b` under `ws-cp` with one
Draft `ws-d`, Signals `ws-s` (`jira:K-1`) and `ws-old`, and an Errand `ws-x`:

```
PROBE fake  ListAll                    core   7 <nil>
PROBE fake  CarrierOf                  core   ws-strue <nil>
PROBE fake  Show                       core   ws-b <nil>
PROBE fake  Drafts (draftsOf)          core   1 <nil>
PROBE fake  RequireInitiativesOn       core   false <nil>
PROBE fake  NewSignalWithRef           SEALED  bd create --type task --labels kind:signal --external-ref jira:K-2 --no-inherit-labels --title t --description body --silent: refused: the bd CLI is sealed while a non-cli Core is installed (bdtest); route this he
PROBE fake  StampRepo (addStamp)       core    <nil>
PROBE fake  Claim (casClaim)           core    <nil>
PROBE fake  Unclaim                    core    <nil>
    bdtest.go:987: ADR 0070 violation: SetField ws-cp runs under no Serializer
PROBE fake  ReleaseChain               core    bdtest: ADR 0070 violation: SetField ws-cp runs under no Serializer
PROBE fake  DropDraftsWith (dropDrafts) core    <nil>
PROBE fake  ForceCloseAll              core    <nil>
PROBE fake  Retire                     core    <nil>
--- FAIL: TestZZSealedFake (0.01s)
```

(`ws-strue` is `fmt.Sprint("ws-s", true)`.) The floor rows matched: empty or not-found
reads (`bd show ws-b --json: exit status 1: Issue ws-b not found`), named write refusals
(`bdtest floor: Claim refused: this test seeded no graph (bdtest.New)`), and the same
sealed `NewSignalWithRef`.

Two bindings do not run on the fake as they are. **Both are bd-package or write-class
work, not fake gaps:**

| binding | what happens | tests that read the stub | what it needs |
|---|---|---|---|
| `bd.NewSignalWithRef` | **sealed**: it runs `run(unparentedArgs(…))`, the raw CLI (`bd/bd.go:192-194`) | 6 jira, 4 root | a `Core.Create` form, as the Chart's charting note says |
| `bd.ReleaseChain` | **the fake fails the test**: `ReleaseChain(head)` is `ReleaseChainUnder(head, nil)` (`bd/initiative.go:90`), whose `core.SetField(head, ParentField, "", s)` (`:109`) reaches the fake's ADR 0070 check with no Serializer (`bd/bdtest/bdtest.go:965-988`) | 4 withdraw | a Serializer at withdraw's call (`withdraw/withdraw.go:420`): the write-class ruling the Chart's sibling research on withdraw's write classes owes. The two other callers already pass one: `bd.AcceptedRace("0438", "2: release")` (`tui/graphforms.go:244`) and `bd.AcceptedRace("0459", "3: initiative release")` (`main.go:2439`). Withdraw is the only nil-Serializer caller (`grep -rn 'ReleaseChain(' --include='*.go'`, non-test) |

Every other binding, plus `draftsOf`'s `bd.Drafts` and `dropDrafts`'s
`session.DropDraftsWith`, already runs on the Core. `DropDraftsWith` runs under the
`bd.AcceptedRace("0462", …)` that withdraw passes (`withdraw/cleanup.go:140`).

### 6.3 Gaps in the fake for these packages' assertions

| what the stubs express | where | on the fake |
|---|---|---|
| **a check of non-bd state when a bd write is called**: holds live during the close | `TestFenceHoldsDuringClose` (`withdraw/withdraw_test.go:324-335`) | **no bdtest hook, and none needed.** dispatch already wraps the fake in a test Core: `aliveCore` embeds `*bdtest.Fake`, probes `liveness.Alive` in `Show`, `List`, `Batch` and `Unclaim`, and is installed with `bd.Use` (`dispatch/dispatch_test.go:1694-1723`). A `Close` override of the same shape carries this test |
| a CAS mismatch on one bead | `casErr["in"] = …ErrClaimedSince` (`withdraw/withdraw_test.go:344`) | seed `in` as this actor's `in_progress`: the fake's `Claim` then returns `ErrClaimedSince` (`bd/bdtest/bdtest.go:774-779`) |
| a CAS fault that is no mismatch (`"dolt down"`) | `TestCASFaultFailsFence` (`:364`) | `FailOn("Claim", "in", err)` (`bd/bdtest/bdtest.go:100`) |
| the claim and unclaim order | `cas` (§3) | `Calls()`: `Claim s2`, `Claim in`, `Unclaim s2`; the end state shows `s2` back to `open` |
| a write that fails on its Nth call: the second close batch, the second released head | `withdraw/errand_test.go:100-106`, `withdraw/events_test.go:64-69` | `FailOn` by the id only that call carries: `enter` fails a call naming any failed id (`bd/bdtest/bdtest.go:144-155`). Release is `SetField(head, …)` (§6.2) |
| **a close that fails after closing part of its batch** (`s2` closed, error returned) | `TestCloseFailureSparesClosedHITL` (`withdraw/withdraw_test.go:377-401`) | **not by seeding**: the fake's `Close` is all or none (`closeIDs`, `bd/bdtest/bdtest.go:744-759`), and `FailOn` fails before any write. A wrapper Core like `aliveCore` whose `Close` calls `Mutate` on `s2` and then returns the error carries it |
| an answer that changes between the plan read and the re-read under the fence (`far` appears) | `TestRefusalUnderFence` (`:418-436`) | `Seed` from a stub that runs in between. Withdraw's `acquire = liveness.Acquire` (`withdraw/withdraw.go:193`) is a non-bd seam that stays. Whether `acquire` runs between the two reads was not checked; a wrapper Core counting `List` calls is the fallback |
| what got closed, and the reasons | `calls` (67 tests) | `ClosedByRun()` and each bead's `CloseReason` (`bd/bdtest/bdtest.go:708`, `:756`) |
| the Signal filed and its ref | jira `filed`, root `filed` | `CreatedByRun()` (`bd/bdtest/bdtest.go:716`), once `NewSignalWithRef` has a Core form |
| `contexts.ShowBead` and robin's and sanji's `showBead` answering a scripted bead or error | 19 tests across 5 packages | seed the bead; `FailOn("Show", id, err)` for `showErr` |

**bdtest needs no new surface for these packages.** Two rows need a test-side wrapper Core,
which dispatch already uses. That is in line with ADR 0465's and ADR 0463's refusal of a
bdtest hook that only one package needs.

## 7. Size against the ceiling

Phase 9 landed as `fbc04172` (`git show --numstat`): **+1,185 / −828** in total, of which
`_test.go` is +1,021 / −719 and `bd/` is +170 / −10. Its research counted 152 bd-reaching
tests (`docs/research/loop-chopper-brook-tests-bd-stubs-and-bdtest-gaps.md` §2). So phase 9
ran at about 6.7 added and 4.7 removed per test. The five earlier phases ranged from
4.4 to 15.3 added and 3.6 to 12.6 removed per test (that doc's §7).

Applied here. The counts are measured; the rates are assumptions, and no test was
converted:

| part | basis | added | removed |
|---|---|---|---|
| 117 bd-reaching tests (2,023 lines of test funcs) | 4.4 to 15.3 added, 3.6 to 12.6 removed per test | 515 to 1,790 | 420 to 1,475 |
| the 6 outside stub readers (tui 1, session 1, root 4) and root's `intakeWorkspace` | seed the bead; file through `Core.Create` | 30 to 90 | 20 to 60 |
| helpers and `TestMain`s | the bd half of `graph`, `newWorld`, `stubDrops`, `stubRelease`, `intakeWorkspace`, `launchTitled` (about 40 of their 90 lines); five new `TestMain`s at +15 each (`main_test.go:1177-1191`) | 105 to 135 | 30 to 40 |
| module scan | one new test with its planted-name self-test; delete `bdvars_test.go` (77 lines) | 80 to 150 | 77 |
| non-test outside `bd/` | 13 binding lines and their comments go; about 21 call sites renamed in place | 40 to 80 | 40 to 80 |
| `bd/` | a `Core.Create` form for `NewSignalWithRef`; a Serializer at `ReleaseChain`'s withdraw call | 20 to 150 | 0 to 30 |
| **whole Checkpoint** | | **about +0.8k to +2.4k** | **about −0.6k to −1.8k** |

At phase 9's own rate the Checkpoint is about +1.1k / −0.8k. **The estimate is under the
ceiling of roughly +4k / −3.3k in every case**, at about 60% of it at the high end, which
session's per-test rate sets. One Checkpoint holds. If the Chart wants margin, **withdraw
is the package to split off**: it holds 91 of the 117 bd-reaching tests (78%), all 4
wrapper-Core or call-count cases of §6.3, and the `ReleaseChain` Serializer, as the
Chart's Notes expected.

## 8. Deleting root `bdvars_test.go` for the module-wide scan

What the root test checks:

- `bdBoundVars` scans the root package's non-test files only (`bdvars_test.go:20`).
- It takes package-level `var` decls only (`:36`), and only a `bd.X` selector whose
  receiver ident is literally `bd` (`:43-48`), func or not.
- `TestRootBindsOnlyBootstrapBdVars` pins the exact set `doctorActor = bd.Actor`,
  `graphDir = bd.GraphDir`, `initBD = bd.RunIn` (`:59-65`).
- `TestBdVarScanFailsOnPlantedName` self-tests the scanner (`:67-77`).

The prototype module scan on `f708e967` (pinned, sorted):

```
func contexts/contexts.go:156 var addStamp = bd.StampRepo
func contexts/contexts.go:95 var ShowBead = bd.Show
func doctor.go:382 var doctorActor = bd.Actor
func init.go:29 var initBD = bd.RunIn
func jira/intake.go:12 var NewSignalWithRef = bd.NewSignalWithRef
func jira/intake.go:13 var CarrierOf = bd.CarrierOf
func jira/intake.go:14 var Retire = bd.Retire
func loop/loop.go:1378 var effortRefsAcross = bd.EffortRefsAcross
func main.go:355 var graphDir = bd.GraphDir
func robin/robin.go:100 var showBead = bd.Show
func sanji/sanji.go:22 var showBead = bd.Show
func tui/live.go:54 var readRefs = bd.RefsAcross
func withdraw/withdraw.go:191 var listAll = bd.ListAll
func withdraw/withdraw.go:192 var forceClose = bd.ForceCloseAll
func withdraw/withdraw.go:194 var casClaim = bd.Claim
func withdraw/withdraw.go:195 var unclaim = bd.Unclaim
func withdraw/withdraw.go:196 var releaseChain = bd.ReleaseChain
func withdraw/withdraw.go:197 var required = bd.RequireInitiativesOn
nonfunc:const jinbe/jinbe.go:1313 const landedReason = bd.LandedReason
nonfunc:const jinbe/jinbe.go:504 const noAnswerPrefix = bd.NoAnswerPrefix
nonfunc:const jinbe/jinbe.go:505 const noAnswerLine = bd.NoAnswerLine
nonfunc:const luffy/triage.go:175 const jiraRefPrefix = bd.JiraRefPrefix
nonfunc:const nami/nami.go:1184 const ConflictSweep = bd.ConflictSweepVariant
nonfunc:const tui/graphforms.go:38 const rejectDefault = bd.RejectedReason
```

That is 18 func bindings: the Chart's 13 plus its sanctioned 5 (`initBD`,
`effortRefsAcross`, `readRefs`, `required`, `doctorActor`). No file imports
`jayulabs.org/mugicrew/bd` under an alias (the prototype prints `ALIAS` for one, and printed
none).

Coverage, check by check:

| root check | under the module scan | lost? |
|---|---|---|
| a new root `var x = bd.F`, F a func | flagged, as any package's | no |
| a new root `var x = bd.V`, V a bd var or const | skipped by design (funcs only) | **nothing today**: bd exports no func-valued package var (`grep` for `^var [A-Z]… = func` and exported names in `var (…)` blocks over `bd/*.go` finds none), and the root has no such binding |
| the planted-name self-test | kept, per the Chart | no |
| **a sanctioned binding removed or retargeted** (e.g. `doctorActor` rebound to another `bd` func) | the exact-set equality at `bdvars_test.go:61-63` fails today. A scan that only refuses names outside its list does not | **yes, unless** the scan keys each sanctioned entry by package, var and target (`doctorActor = bd.Actor`, as the root pins it) and fails on an entry it no longer finds |
| a sanctioned name reused in another package (e.g. a new `required = bd.X` in tui) | passes if the list keys by var name alone | **only if** the list keys by name alone; keying by package path closes it |
| bd-reaching vars that are not `bd.X` selectors (`draftsOf`, `dropDrafts`, §1) | not seen | no: the root scan misses them too (`bdvars_test.go:14-16`: "nothing nested in a composite or a func literal") |

So the module scan strictly widens the root's func check. Deleting `bdvars_test.go` loses
coverage only in one case: when the sanctioned list is a bare name set that never reports
a stale or retargeted entry.

## Open questions / gaps

- **For the Chart's grilling.** No primary source decides:
  - the write class of withdraw's `ReleaseChain` call (§6.2). The fake refuses it with
    no Serializer, so the test move cannot finish without that ruling. It is the sibling
    research on withdraw's, jira's and contexts' write classes;
  - whether `TestFenceHoldsDuringClose` and `TestCloseFailureSparesClosedHITL` take a
    test-side wrapper Core in the shape of dispatch's `aliveCore` (§6.3), or another
    form;
  - whether withdraw's `draftsOf` and `dropDrafts` stay as non-bd-selector seams. Neither
    is in the 13 and the scan does not see them (§1, §8). On a seeded fake both run on the
    Core today (§6.2);
  - the module scan's sanctioned-list key (name, or package and name and target) and
    whether it fails on a stale entry (§8).
- **The `acquire` seam as the `Seed` point for `TestRefusalUnderFence`** is unverified:
  whether `acquire` runs between the plan read and the re-read was not traced (§6.3).
- **Nothing stops a new test in these packages from reaching the live graph today.** Each
  is kept off bd only by its stubs (§2). Withdraw's liveness locks stay off the live
  graph's directory only through `graph`'s `BEADS_DIR` (§4).
- **The estimate is not measured.** §7 scales earlier phases' per-test rates. No test was
  converted, and the `bd/` work (`Core.Create` for `NewSignalWithRef`) is sized by
  judgement, not research.
- **Limits of the counts.**
  - Each test ran alone and then as a whole package; both gave the same result.
  - A "read" is a production read of the seam, counted once per test. sanji's by-value
    pass counts as a read but is not a call.
  - The static reach follows helpers by bare name. It counts an assignment anywhere in a
    reached helper, even one the test's path does not execute.
  - Seam reads outside the five packages were probed only for the 31 tests that assign
    `contexts.ShowBead` or a `jira.*` var (§1). A test elsewhere that reaches those
    bindings without assigning them would read them at their binding, on that package's
    floor or fake. It was not looked for.
