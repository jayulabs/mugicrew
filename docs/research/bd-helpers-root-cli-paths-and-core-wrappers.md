# bd helpers the root main package reaches: which still run the CLI, and the Core call each becomes

Status: Research (input to the Spec of Chart "The root main package reaches bd only through bd.Core, its tests seeding a bdtest graph", mc-5bg93.35)
Date: 2026-11-29
Bead: mc-5bg93.35.2

## Purpose

This doc lists every bd function the root main package's non-test files reach
(`apps/mugicrew/*.go`): the re-export vars and the direct `bd.X` calls. For each it
records whether it already reaches bd only through `bd.Core`, is a thin wrap over a
Core method that exists, or needs a Core behaviour that does not exist, and which
contract-suite rows it owes. The shape follows
`docs/research/bd-helpers-tui-cli-paths-and-core-wrappers.md`.

Method: I read the code at `a6e753bf` on `effort/mc-5bg93.35.2`, which is the tip of
`chart/mc-5bg93.35` (`git rev-parse --short HEAD` and
`git rev-parse --short chart/mc-5bg93.35` both print `a6e753bf`). bd is
`bd version 1.3.0 (dev)`. Paths are relative to `apps/mugicrew/`. A path counts as
CLI when it reaches one of the `run`/`runIn`/`runOnce`/`runBatchOnce`/`sqlRows` call
sites listed in §2. I ran no sealed-CLI probe test and no real-bd leg.

Out of scope by the Chart's ruling (Out-of-scope, Survey mc-5bg93.35.1): `initBD =
bd.RunIn` (`init.go:29`), `graphDir = bd.GraphDir` (`main.go:355`) and `doctorActor =
bd.Actor` (`doctor.go:366`). They are counted in §1.1 and not classified.

## 1. The bd functions the root reaches

### 1.1 Re-export vars: 34 in 10 files, 31 of them in scope in 9 files

Counted with
`grep -nE '^\s*(var\s+)?[a-zA-Z_]+\s*=\s*bd\.[A-Z]' *.go | grep -v _test.go`, which
prints 37 lines, less the three that are not package-level vars: `_ = bd.Unclaim(b.ID)`
(`checkup_verb.go:198`), `b = bd.Bead{ID: argv[0]}` (`run_verb.go:148`) and
`scope = bd.SpineScope(stages)` (`stats.go:107`). That is the Chart Notes' "37 lines
over 11 files" and its "34 vars"; the eleventh file is `checkup_verb.go`, which holds
no re-export var (its bd function values sit in two struct literals, §1.2).

| File | Count | Vars |
|---|---|---|
| `main.go` | 18 | `graphDir = bd.GraphDir` (`:355`, out of scope), `refuseLegacyTasks = bd.RefuseLegacyTasks` (`:998`), `showBead = bd.Show`, `latchOf = bd.LatchOf`, `newLatch = bd.NewLatch`, `blocksEdge = bd.Blocks` (`:1883-1886`), `newSurgeryOn = bd.NewSurgeryOn` (`:2108`), `editChart = bd.EditChartBody` (`:2220`), `finishChart = bd.FinishChart` (`:2223`), `reworkApproval = bd.ReworkApproval` (`:2239`), `adoptChain = bd.AdoptChain`, `releaseChain = bd.ReleaseChain` (`:2278-2279`), `retireBead = bd.Retire` (`:2308`), `carryBeads = bd.Carry` (`:2311`), `liveHeadOf = bd.LiveHead`, `endedSkips = bd.EndedSkips` (`:2315-2316`), `obsoleteBead = bd.Obsolete` (`:2377`), `supersedeBead = bd.SupersedeDefog` (`:2395`) |
| `run_verb.go:26-29` | 4 | `runShow = bd.Show`, `runUnclaim = bd.Unclaim`, `runPause = bd.Pause`, `runUnpause = bd.Unpause` |
| `doctor.go` | 3 | `doctorActor = bd.Actor` (`:366`, out of scope), `doctorBareClaims = bd.InProgressAssignedTo` (`:395`), `doctorLegacyTasks = bd.LegacyTaskBeads` (`:420`) |
| `errandnew.go` | 2 | `newErrand = bd.NewErrand` (`:13`), `relabelLegacyTasks = bd.RelabelLegacyTasks` (`:53`) |
| `probe_verb.go:24-25` | 2 | `probeShow = bd.Show`, `probeRollbackTarget = bd.RollbackTarget` |
| `init.go:29` | 1 | `initBD = bd.RunIn` (out of scope) |
| `offshoot.go:13` | 1 | `newOffshoot = bd.NewOffshoot` |
| `ps.go:20` | 1 | `inProgress = bd.InProgress` |
| `stats.go:23` | 1 | `statsLineage = bd.LoadLineage` |
| `triage_locate_verb.go:55` | 1 | `showSignal = bd.Show` |

The 31 in-scope vars bind 27 distinct bd functions: `bd.Show` is bound four times
(`showBead`, `runShow`, `probeShow`, `showSignal`). `refuseLegacyTasks` is a plain
re-export in the root (in tui it was a closure), so the grep counts it.

### 1.2 Direct `bd.X` references that reach bd, behind no re-export var

From `grep -nE '\bbd\.[A-Z][A-Za-z]*' <non-test root files>`, less the var lines of
§1.1, the types and the pure functions listed below.

| Site | bd function | Reached as |
|---|---|---|
| `checkup_verb.go:28` | `bd.Show` | function value in `checkupSeams.Show` |
| `checkup_verb.go:30,74` | `bd.OpenCheckupOn` | function value in `checkupSeams.OpenOn` and `chopper.CheckupClosing.OpenOn` |
| `checkup_verb.go:31` | `bd.NewCheckupUnder` | function value in `checkupSeams.New` |
| `checkup_verb.go:32` | `bd.Pause` | function value in `checkupSeams.Fence` |
| `checkup_verb.go:73` | `bd.ListByID` | function value in `checkupCloseSeams.ListByID` |
| `checkup_verb.go:74` | `bd.Close`, `bd.Unpause` | function values in `chopper.CheckupClosing` |
| `checkup_verb.go:140` | `bd.Show` | call, `launchCheckup` |
| `checkup_verb.go:188,198` | `bd.Claim`, `bd.Unclaim` | calls, `startCheckup` |
| `main.go:395` | `bd.Actor` | call, `requireGraph` (bootstrap, as `doctorActor`) |
| `main.go:612` | `bd.Show` | call, `runSignalTriage` |
| `main.go:669` | `bd.Claim` | call, `runInteractive` |
| `main.go:724,731` | `bd.Show`, `bd.Unclaim` | calls, `settleTriage` |
| `main.go:1512,1524` | `bd.Show` | calls, the reconcile verb |
| `main.go:1836` | `bd.NewSignal` | call, `signal new` |
| `main.go:2134` | `bd.NewSurgery` | call, `runSurgeryNew` |
| `main.go:2174` | `bd.Show` | call, the integrate verb |
| `run_verb.go:161` | `bd.ListAll` | function value handed to `loop.LiveAFK` |
| `triage_locate_verb.go:22` | `bd.OpenSet` | call, `locateDeps` |
| `offshoot.go:48` | `bd.OffshootPlacement(cause, showBead)` | call; its only bd reads are the `show` it is handed (`bd/offshootplace.go:17-46`), so it reads through the `showBead` var |

Fifteen distinct functions: `Show`, `OpenCheckupOn`, `NewCheckupUnder`, `Pause`,
`ListByID`, `Close`, `Unpause`, `Claim`, `Unclaim`, `Actor`, `NewSignal`,
`NewSurgery`, `ListAll`, `OpenSet`, `OffshootPlacement`. The Chart Notes' "about
16" also names `PausedBy`, `ContextOf`, `Titles` and `DoneWhen`, which are pure
(below).

Every other `bd.X` in the root's non-test files is a type, a const, an error value
or a function over beads already in hand (each definition read in `bd/`): types
`Bead`, `Stage`, `CarrySkip`, `HeldError`, `Serializer`, `ErrandFiling`; consts and
errors `DuplicateReason`, `JiraLatchRefPrefix`, `MRLatchRefPrefix`,
`PausedForeignHold`, `PausedFailing`, `ErrClaimedSince`; pure functions `Titles`
(`main.go:1364`; `bd/succession.go:284`), `PausedBy` (`run_verb.go:172,175`;
`bd/bd.go:786`), `ContextOf` (`main.go:2194`, `triage_locate_verb.go:82`),
`RepoStampOf` (`probe_verb.go:223`), `DoneWhen` (`offshoot.go:73`),
`CarrySkipReason` (`offshoot.go:80`; `bd/succession.go:832-843`), `SpineScope`
(`stats.go:107`), `IsNotFound` (`transcript_verb.go:114`).

### 1.3 Call sites of each in-scope var

| Var | Sites |
|---|---|
| `showBead` | `main.go:1894` (`checkLatchTargets`), `main.go:2334` (`runDuplicate`), `offshoot.go:43,48`, `transcript_verb.go:113` |
| `latchOf`, `newLatch`, `blocksEdge` | `main.go:1943,1950,1958` (`latch jira`), `main.go:2085,2091,2099` (`latch mr`) |
| `newSurgeryOn` | `main.go:2127` |
| `finishChart`, `editChart` | `main.go:2230`, `main.go:2235` |
| `reworkApproval` | `main.go:2258` |
| `adoptChain`, `releaseChain` | `main.go:2462`, `main.go:2464` |
| `liveHeadOf`, `carryBeads`, `endedSkips`, `retireBead` | `main.go:2345,2352,2354,2363` (`runDuplicate`) |
| `obsoleteBead`, `supersedeBead` | `main.go:2387`, `main.go:2405` |
| `refuseLegacyTasks` | `main.go:968`, called as `refuseLegacyTasks(".")` |
| `newErrand`, `relabelLegacyTasks` | `errandnew.go:38`, `errandnew.go:61` (called as `relabelLegacyTasks("")`) |
| `newOffshoot` | `offshoot.go:78,85` |
| `doctorBareClaims`, `doctorLegacyTasks` | `doctor.go:402` (`doctorBareClaims(root, bare)`), `doctor.go:430` (`doctorLegacyTasks(root)`) |
| `probeShow`, `probeRollbackTarget` | `probe_verb.go:130,204,223`, `probe_verb.go:214` |
| `inProgress` | `ps.go:46` |
| `runPause`, `runUnclaim`, `runShow`, `runUnpause` | `run_verb.go:102,120,147,166` |
| `statsLineage` | `stats.go:98` |
| `showSignal` | `triage_locate_verb.go:78`, `triage_member_verb.go:18` |

## 2. Where the bd package still runs the CLI

The seal: `runIn` returns `errSealed` while a non-cli Core is installed
(`bd/bd.go:30-33`, `bd/core.go:236-250`); `run` goes through it (`bd/bd.go:25`);
`runBatchOnce` checks the seal itself (`bd/draft.go:47-50`).

An awk pass over `bd/*.go` (non-test, `core.go` excluded) mapped each
`run(`/`runIn(`/`runOnce(`/`runBatchOnce(`/`sqlRows(` hit to its enclosing func. The
functions still shelling out, outside the `cli` Core itself:

- creates: `NewOffshoot` (`bd/bd.go:169,171`), `NewSignalWithRef` (`:182`),
  `NewLatch` (`:411`), `NewErrand` (`bd/errandnew.go:39`), `NewRemnantOffshoot`
  (`bd/remnant.go:143`)
- writes: `RemoveLabel` (`bd/bd.go:702`), `Reopen` (`:948`), `Update` (`:998`),
  `EditChartBody` (`bd/chart.go:36`), `FinishChart` (`bd/chart.go:143`),
  `RelabelLegacyTasks` (`bd/legacytask.go:52`), `ReworkApproval`
  (`bd/rework.go:124,145`)
- reads: `InProgressAssignedTo` (`bd/bareclaims.go:9`), `LegacyTaskBeads` when its
  `dir` is not `""` (`bd/legacytask.go:24`)
- plumbing: `init` (`bd/bd.go:74`), `readGraphRoot` (`:89`), `readActor`
  (`bd/succession.go:1510`), `GraphDir` (`bd/where.go:28`), and `cli.Skeleton`
  (`bd/skeleton.go:45`), which is the Core's own real leg

No other bd function calls `RemoveLabel(`, `Reopen(` or `Update(` (grep of
`bd/*.go` non-test for those callers prints only the three definitions and the Core
interface lines), so a helper outside this list reaches the CLI only through the
Core.

Since the tui doc was written, `NewSignal`, `NewDiscussion`, `NewInitiative`,
`newRelated`, `NewSurgery`'s Checkpoint create, `Unpause`, `AdoptChain`,
`ReleaseChain`, `AddBlocker`, `RemoveBlocker`, `LoadLineage` and the cwd case of
`LegacyTaskBeads` moved onto the Core (`bd/bd.go:140-157,228-241,308-336,953-955`,
`bd/initiative.go:39-66,93-112`, `bd/skeleton.go:235-241`, `bd/legacytask.go:20-21`).

The root's vars reach nine of the still-CLI functions: `NewOffshoot`, `NewLatch`,
`NewErrand`, `EditChartBody`, `FinishChart`, `RelabelLegacyTasks`, `ReworkApproval`,
`InProgressAssignedTo`, `LegacyTaskBeads` (dir form, through `doctorLegacyTasks` and
through `RefuseLegacyTasks(".")`). They sit behind 10 of the 31 vars. No direct call
of §1.2 reaches a still-CLI function except `bd.Actor` (`main.go:395`), whose
`readActor` probe is plumbing.

## 3. Function → Core calls → classification

"Core" means the function reaches bd only through `bd.Core` (`bd/core.go:24-62`).

### 3.1 Core-only already: 21 vars, and every direct call of §1.2 but `bd.Actor`

| Root var | bd helper | Core calls | Source |
|---|---|---|---|
| `showBead`, `runShow`, `probeShow`, `showSignal` | `Show` | `Show` | `bd/succession.go:1219` |
| `latchOf` | `LatchOf` | `List{ExternalRef, Limit}` then a kind filter | `bd/bd.go:381-392` |
| `blocksEdge` | `Blocks` | `addEdgeIfAbsent`: an `Edges` read, then `AddEdge` (`bd/pivot.go` holds no CLI call, §2) | `bd/pivot.go:125` |
| `newSurgeryOn` | `NewSurgeryOn` → `NewSurgeryOnUnder(…, nil)` | `Show`, `List` (`childBeads`), `Edges` (`OpenPivots`), `Create` (`SpawnChild`), `Claim` | `bd/bd.go:1079-1109`; `bd/succession.go:1256` |
| `adoptChain` | `AdoptChain` → `AdoptChainUnder(…, nil)` | `List{All}`, then `SetField(head, ParentField, initiative, nil)` | `bd/initiative.go:35-66` |
| `releaseChain` | `ReleaseChain` → `ReleaseChainUnder(…, nil)` | `List{All}`, then `SetField(head, ParentField, "", nil)` | `bd/initiative.go:90-112` |
| `retireBead` | `Retire` | `Show` twice, `Close(…, force)`, then `Supersede`: `Edges` twice, maybe `RemoveEdge`, `core.Supersede` | `bd/pivot.go:232-271` |
| `carryBeads` | `Carry` | `Edges(pred, Up, "")`, `AddEdge` per dependent; `Edges(pred, Down, "blocks")`, `Show(succ)`, `AddEdge` per open Latch | `bd/succession.go:741-825` |
| `liveHeadOf` | `LiveHead` | `Show`, `Edges` (caused-by up, supersedes down) | `bd/succession.go:1621-1626` |
| `endedSkips` | `EndedSkips` | `Edges(pred, Up, "")` | `bd/succession.go:1683-1695` |
| `obsoleteBead` | `Obsolete` | `Show` twice, `Edges` (`OpenChartConflict` → `Blocking`), `Close(…, force)` | `bd/defogclose.go:66-90` |
| `supersedeBead` | `SupersedeDefog` | `Show` twice, `Edges`, then `Retire` | `bd/defogclose.go:100-126` |
| `probeRollbackTarget` | `RollbackTarget` | `Edges(id, Down, "related")` via `kindAlong` | `bd/succession.go:506-508`; `bd/pivot.go:208-215` |
| `inProgress` | `InProgress` | `List{Status: in_progress, Limit}` | `bd/succession.go:1249-1251` |
| `runUnclaim` | `Unclaim` | `Unclaim(id, Mine())` | `bd/succession.go:1558` |
| `runPause` | `Pause` | `AddLabels(id, paused:<cause>)` | `bd/bd.go:848` |
| `runUnpause` | `Unpause` | `RemoveLabel([id], paused:<cause>)` | `bd/bd.go:953-955` |
| `statsLineage` | `LoadLineage` | `Skeleton` | `bd/skeleton.go:235-241` |

The direct calls: `Claim` is `core.Claim(id, "open")` (`bd/succession.go:1441`),
`Close` is `core.Close` (`:1222`), `ListAll` and `OpenSet` are `core.List`
(`bd/bd.go:417,508-510`), `ListByID` is `core.List` (`bd/bd.go:423`),
`OpenCheckupOn` is `OpenSet` plus a filter (`bd/bd.go:273-280`), `NewCheckupUnder`
and `NewSignal` are `core.Create` (`bd/bd.go:228-241,252-258`, `:140-157`), and
`NewSurgery` is `NewSurgeryUnder(…, nil)`: `List{All}` when an Initiative is named,
`core.Create`, a git branch cut, `SpawnChild`, `Claim` (`bd/bd.go:303-336`).

Five of the Signal's fourteen candidates are in this table and need no bd change:
`NewSurgeryOn`, `Retire`, `Obsolete`, `SupersedeDefog`, `RollbackTarget`.

Two of these rows fail on a bdtest fake as bound today, though they run no CLI:
`adoptChain` and `releaseChain` hand `SetField` a nil Serializer, which the fake
refuses and fails the test on (`bd/bdtest/bdtest.go:940-944,967-975`). See §5.

### 3.2 CLI-reaching, and a thin wrap over a Core method that exists: 8 vars

"Row" is the contract-suite row in `bd/bdtest/contract.go` that already covers the
Core behaviour.

| Root var (site) | CLI argv (source) | Becomes | Rows |
|---|---|---|---|
| `newErrand` (`errandnew.go:38`) | after `errandPlacement`'s `Show` reads (`bd/errandnew.go:49-123`): `bd create --type task --labels kind:errand,drafted-by:<by> --status deferred [--parent <initiative>] --no-inherit-labels --deps discovered-from:<by>[,blocked-by:<after>…][,blocks:<before>…] --title … --description … --silent` (`successorCreateArgs`, `bd/errandnew.go:30-39`; `bd/succession.go:318-343`) | `core.Create(successorSpec("", s, {discovered-from, by}, {blocks, after}…))` with `Incoming: [{From: before, Type: blocks}…]`. `depArg` renders a blocks Dep as `blocked-by:<to>` and `incomingArg` renders `blocks:<from>` (`bd/core.go:138-162`), Deps before Incoming (`bd/core.go:377-394`): the same `--deps` value in the same order. ADR 0425 (mugicrew-create-carries-metadata-and-one-reversed-incoming…) §4 says `NewErrand`, `NewLatch` and `NewOffshoot` "stay on `successorCreateArgs` until a phase whose callers reach them moves them". | "create with deps lays its typed edges" (`contract.go:693`), "create with an incoming blocks dep lays from-blocked-by-new" (`:742`). No row lays two Incoming edges in one create (§4). |
| `newOffshoot` (`offshoot.go:78,85`) | the same create with `kind:signal`, `--deps discovered-from:<cause>[,blocked-by:<id> \| ,blocks:<id>]`, parented or not (`bd/bd.go:162-178`) | the same `core.Create`. `NewOffshoot` takes the order edge as a string (`"blocked-by:<id>"` or `"blocks:<id>"`, built at `offshoot.go:66-68`), so either it parses that string into a Dep or an Incoming edge, or its signature changes; the root is its only caller outside bd (`grep -rnE 'bd\.NewOffshoot\b' --include='*.go' . \| grep -v _test.go`). | as above. The root retries unordered when `bd.CarrySkipReason(err)` classifies the create's refusal (`offshoot.go:79-86`); no row asserts the text of a refused create (§4). |
| `newLatch` (`main.go:1950,2091`) | `bd create --type task --labels kind:latch[,drafted-by:<by>] [--status deferred] --external-ref <ref> --no-inherit-labels --title … --description … --silent [--deps blocks:<id>,…]` (`bd/bd.go:396-412`; `unparentedArgs` `:109-121`) | `core.Create(unparentedSpec(Successor{Kind: latch, ExternalRef, DraftedBy}, …))` with one Incoming edge per `--blocks` (`unparentedSpec`, `bd/bd.go:129-137`) | as `newErrand`; `ExternalRef` is read back by "list filters by ids, label pattern and external ref" (`contract.go:94-107`). |
| `editChart` (`main.go:2235`) | under `git.WithLandLock`: `Show`, then `bd update <chart> --description <body>` (`bd/chart.go:27-38`) | `bd.WithLandLock(func(land Serializer) error { … SetDescription(chartID, body, land) })`: `bd.WithLandLock` wraps the same git lock and mints the `LockSer` (`bd/core.go:198-205`), and `cli.SetField` runs `bd update <id> --description <value>` (`bd/core.go:468-471`). `EditBodyUnder` is the same read and write (`bd/bd.go:1354-1361`) but cannot return `editSection`'s error or skip an unchanged body. | "SetField Description writes the whole body and Show reads it back" (`contract.go:311`). |
| `finishChart` (`main.go:2230`) | under the land lock, after its guard reads (`Show` twice, `ListChildren`): `bd update <chart> --add-label chart:defogged` (`bd/chart.go:88-145`) | `core.AddLabels(chartID, contract.LabelDefogged)`: the same argv (`bd/core.go:412-419`) | "labels add and remove" (`contract.go:536`). |
| `reworkApproval` (`main.go:2258`) | two CLI calls: `bd delete <stray…> --force` (`bd/rework.go:123-127`) and `bd label remove <chart> chart:defogged` (`:142-147`). The rest is core already: `ListAll`, `Drafts`, `DiscoveredFrom`, `SpawnChild`, `Publish` (`core.Batch`, `bd/draft.go:82-100`). | `core.Delete(stray, s)`, the same argv (`bd/core.go:453-456`), and `core.RemoveLabel([]string{ap.Parent}, contract.LabelDefogged)`, the same argv (`bd/core.go:421-424`). `Delete` is a read-then-write and takes a Serializer (`bd/core.go:20,48`); the fake refuses nil (`bdtest.go:1070`, `:940-944`). `ReworkApproval` takes none today, and its Approval may be `open`, not claimed (`bd/rework.go:89-90`). | "a read-then-write under a held claim sets a field, reopens and deletes" (`contract.go:280`); "labels add and remove" (`:536`). |
| `relabelLegacyTasks` (`errandnew.go:61`, with `""`) | per bead, one `bd update <id> --remove-label kind:task [--add-label kind:errand]` run from `dir` (`bd/legacytask.go:40-57`) | for the cwd graph: `core.AddLabels(id, "kind:errand")` when absent, then `core.RemoveLabel([]string{id}, LegacyTaskLabel)`. No Core method removes and adds a label in one call (`bd/core.go:42-43`), so one `bd update` becomes two bd calls per bead. Add-then-remove keeps a re-run safe: a bead left with both labels is still listed and "just loses kind:task" (`bd/legacytask.go:38-39`). | "labels add and remove" (`:536`). |
| `refuseLegacyTasks` (`main.go:968`, with `"."`) | `bd list --all -n 0 --label kind:task --json` run from `"."` (`bd/legacytask.go:22-27`) | pass `""`: `LegacyTaskBeads("")` is already `core.List(Query{All: true, Label: LegacyTaskLabel})` (`bd/legacytask.go:20-21`). `"."` and `""` both run bd in this process's cwd (`cmd.Dir = dir`, `bd/bd.go:60`). tui already passes `""` (`tui/actions.go:115`). | "list filters by an exact label" (`contract.go:126`). |

### 3.3 CLI-reaching, and no Core method takes what the root passes: 2 vars

| Root var (site) | CLI (source) | What a Core form needs |
|---|---|---|
| `doctorBareClaims` (`doctor.go:402`, `doctorBareClaims(root, bare)`) | `bd list --status in_progress --assignee <name> -n 0 --json` run from `root`, then a Go filter on status and assignee (`bd/bareclaims.go:8-18`) | The Core has no directory argument (`bd/core.go:24-62`; `bd/legacytask.go:22`) and `Query` has no assignee filter (`bd/core.go:66-75`). For the cwd graph it is `core.List(Query{Status: []string{"in_progress"}})` plus the Go filter the helper already runs: no new method. For `root` there is no Core form. |
| `doctorLegacyTasks` (`doctor.go:430`, `doctorLegacyTasks(root)`) | `bd list --all -n 0 --label kind:task --json` run from `root` (`bd/legacytask.go:22-27`) | For the cwd graph the helper is on the Core already. For `root` there is no Core form. |

`root` is `git.RepoRoot()` (`doctor.go:179`). `doctor` is not one of the verbs for
which `requireGraph` resolves the graph from the Workspace root and exports
`BEADS_DIR` (`main.go:372-400`), so today these two reads resolve the graph from
`root`, not from the cwd and not from an exported `BEADS_DIR` of this process. What
they become is a real choice (read the cwd graph through the Core, give doctor the
`requireGraph` step first, or keep them as dir-taking CLI seams like `graphDir`); I
raised it as a grilling on the Chart and do not decide it here.

## 4. Contract-suite rows owed

| Helper | Row owed | Why |
|---|---|---|
| `newErrand`, `newLatch` | "create with two incoming blocks deps lays both, and a refusal of the second leaves no bead and no edge from the first" | Both pass a list (`--before` and `--blocks` are repeatable: `errandnew.go:31`, `main.go:1914,2002`). ADR 0425 §2 renders "each" Incoming edge, and the fake loops and unlays on a refusal (`bdtest.go:621-634,547-551`), but the one row lays a single Incoming edge (`contract.go:742-751`). |
| `newOffshoot` | "a create refused for a blocks cycle or an ancestor/descendant edge carries bd's refusal text" (the texts `CarrySkipReason` matches, `bd/succession.go:832-843`) | `signal offshoot` branches on that text to retry unordered (`offshoot.go:79-86`). The fake returns `addEdge`'s texts from a refused create (`bdtest.go:622-631,509-521`), but the two create-refusal rows assert only `err != nil` (`contract.go:753-774`); the text rows are for `AddEdge` (`:788-840`). Real bd's text on `bd create --deps` is unpinned. |
| `reworkApproval` | none new | `Delete` under a Serializer and `RemoveLabel` are covered (§3.2). |
| `editChart`, `finishChart`, `relabelLegacyTasks`, `refuseLegacyTasks` | none new | covered (§3.2). |
| `doctorBareClaims`, `doctorLegacyTasks` | none new if they read the cwd graph: "list default status set is every non-closed status" filters on an explicit `Status` (`contract.go:74-77`), "list filters by an exact label" covers the label (`:126`) | depends on the grilling. |

No row is owed for the 21 core-only vars or the direct calls.

## 5. Old unserialized names the root still binds that have an Under form

The `…Under` forms in `bd/` (`grep -nE '^func [A-Za-z]+Under\(' bd/*.go`):
`NewInitiativeUnder`, `NewRollbackUnder`, `NewCheckupUnder`, `NewSurgeryUnder`,
`NewSurgeryOnUnder`, `EditBodyUnder` (`bd/bd.go:199,221,252,308,1085,1356`),
`AdoptChainUnder`, `ReleaseChainUnder` (`bd/initiative.go:39,93`),
`SpawnOffshootSignalUnder`, `CreateLoopOffshootUnder`,
`SpawnOffshootSignalTitledUnder` (`bd/pivot.go:305,370,399`), `SetMetadataUnder`,
`ClearMetadataUnder`, `SpawnBlockingErrandUnder` (`bd/succession.go:675,692,976`).

The root binds or calls four old names that have one:

| Root site | Old name | Under form | On a fake today |
|---|---|---|---|
| `adoptChain = bd.AdoptChain` (`main.go:2278`, called `:2462`) | `AdoptChain` | `AdoptChainUnder(head, initiative, s)` (`bd/initiative.go:39`) | fails: `SetField` with a nil Serializer (`bdtest.go:940-944`) |
| `releaseChain = bd.ReleaseChain` (`main.go:2279`, called `:2464`) | `ReleaseChain` | `ReleaseChainUnder(head, s)` (`bd/initiative.go:93`) | fails, as above |
| `newSurgeryOn = bd.NewSurgeryOn` (`main.go:2108`, called `:2127`) | `NewSurgeryOn` | `NewSurgeryOnUnder(cpID, title, problem, s)` (`bd/bd.go:1085`) | passes: a nil Serializer on `Create` is a plain insert (`bdtest.go:560-564`) |
| direct `bd.NewSurgery(…)` (`main.go:2134`) | `NewSurgery` | `NewSurgeryUnder(title, problem, initiative, required, s)` (`bd/bd.go:308`) | passes, as above |

`checkupSeams.New` already binds the Under form, `bd.NewCheckupUnder`
(`checkup_verb.go:31`). The root binds none of `HoldForeign`, `SetMetadata`,
`NewInitiative`, `NewRollback` or `NewCheckup`.

Unserialized read-then-writes the root reaches that have no Under twin:

- `EditChartBody` and `FinishChart` take the land lock inside (`bd/chart.go:27,89`).
- `ReworkApproval`'s delete (§3.2) has no Serializer parameter.
- `Blocks` (`blocksEdge`) reads `Edges` and then adds; `NewErrand` reads its
  placement and then creates; `NewLatch` follows the root's own `latchOf` read
  (`main.go:1943-1950`); `Retire`, `Obsolete` and `SupersedeDefog` read and then
  close with a forced, commutative `Close`. Which class each takes is the sibling
  beads' question, not this doc's.

## 6. Counts and size estimate

Counts, all at `a6e753bf`:

- 34 `name = bd.X` package vars in 10 non-test files; 3 out of scope (`initBD`,
  `graphDir`, `doctorActor`); **31 in scope in 9 files** (main.go 17, run_verb.go 4,
  doctor.go 2, errandnew.go 2, probe_verb.go 2, and one each in offshoot.go, ps.go,
  stats.go, triage_locate_verb.go), binding 27 distinct bd functions.
- 21 of the 31 are core-only already; 8 are thin wraps over a Core method that
  exists; 2 (`doctorBareClaims`, `doctorLegacyTasks`) pass a directory the Core
  cannot take.
- 9 bd functions move off the CLI for the root: `NewErrand`, `NewOffshoot`,
  `NewLatch`, `EditChartBody`, `FinishChart`, `ReworkApproval`,
  `RelabelLegacyTasks`, `InProgressAssignedTo`, and `LegacyTaskBeads`' dir form (or
  the root stops passing a dir).
- 15 distinct bd functions are reached directly with no var (§1.2): 14 core-only,
  and `bd.Actor`, which is bootstrap plumbing over `readActor`'s CLI probe
  (`bd/succession.go:1494,1509-1520`), like the out-of-scope `doctorActor`.
- 4 old names with an Under form (§5); 2 contract rows owed (§4); no new Core
  method.

Line estimate. These are estimates from the helper bodies read above and from phase
6's landed diff, not measurements of a patch:

- `bd/`, non-test files (`bd/bdtest/contract.go` included): about **+130 / -70**.
  The nine helpers are each a few changed lines (the three creates lose
  `offshootParentedArgs` and `newLatchArgs`, `bd/bd.go:174-178,396-406`, about -20,
  and gain spec building, about +35); the two contract rows are about +50 at the
  size of the neighbouring rows (`contract.go:742-775` is 34 lines for one row with
  two sub-rows). `successorCreateArgs` and `unparentedArgs` stay: `NewSignalWithRef`
  and `NewRemnantOffshoot` still use them (`bd/bd.go:182`, `bd/remnant.go:143`).
  bd's own tests that assert the three creates' argv change too; I did not size
  them.
- Root non-test files: about **+80 / -130**. 31 var declarations with their
  comments go (roughly 60 lines), about 45 call sites are edited in place, and the
  write sites gain a Serializer argument. The precedent: phase 6 removed 41 vars
  from tui and changed its non-test files by +112 / -181 over 17 files, and bd's
  non-test files by +772 / -235 over 12 files with three new Core methods
  (`git show --shortstat fbff2b76 -- 'tui/*.go' ':!tui/*_test.go'` and the same for
  `bd`). The root adds no Core method.

The root's test files are the tests research's estimate, not this doc's.

## Open questions / gaps

- **doctor's two dir-scoped reads** (§3.3): raised as the grilling "What do doctor's
  two bead reads from the repo root become when bd.Core takes no directory?" on the
  Chart. I did not establish from a primary source when bd run from `root` and bd
  run from the cwd resolve different graphs; bd's own resolution code is not in this
  repo. The only statements here are the comments at `bd/where.go:22-26` and
  `bd/bd.go:27-28`.
- **`RelabelLegacyTasks` becomes two bd calls per bead** (§3.2). The same grilling
  carries it as a second item, since the alternative is a new Core behaviour (a
  one-call label swap).
- **`LegacyTaskBeads`' dir branch is shared.** The loop's start check also calls
  `RefuseLegacyTasks(".")` (`loop/loop.go:209`, through `loop/loop.go:1377`), and
  the loop is out of this Chart's scope, so the CLI branch at `bd/legacytask.go:22-27`
  cannot be deleted in this phase unless the loop's call changes with it.
- **The Serializer for each root write** (`ReworkApproval`'s delete, `AdoptChain`,
  `ReleaseChain`, `NewSurgery`, `NewSurgeryOn`, `NewErrand`, the latch verbs): the
  sibling beads "Which root writes are a single commutative or guarded call, and
  which are a read-then-write under no claim?" and "What write class does each root
  read-then-write site under no claim take?" answer it. This doc names the sites.
- **Real bd's refusal text on `bd create --deps`** (§4) is not pinned by any source
  I read; `signal offshoot` already depends on it in production.
- **`NewOffshoot`'s string edge** (§3.2): parse it in bd or change the signature.
  The root is the only caller, so either is local; the Spec picks.
- **Other packages' functions the root binds** (`withdraw.Withdraw`,
  `withdraw.Cancel`, `session.Sessions`, `session.DropDrafts`,
  `session.PublishDrafts`, `dispatch.Dispatch`, `dispatch.Abort`,
  `chopper.Recover`, `chopper.List`, `rebase.Real`, `remnant.Real`,
  `remnant.RealRespin`, `loop.Orphans`, `contexts.RepoOf`: `main.go:80-81,417,
  438-439,2276-2280`, `run_verb.go:30`, `rebase_verb.go:13`, `remnant_verb.go:14,17`,
  `ps.go:21`, `probe_verb.go:26`) reach bd inside those packages. I did not trace
  them: the Chart's Out-of-scope leaves those packages to the Initiative's last
  phase. A root test that runs one for real under a sealed CLI would find any
  still-CLI helper below it (`bd.Update`, `bd.Reopen`, `bd.RemoveLabel`,
  `bd.NewSignalWithRef`, `bd.NewRemnantOffshoot`, §2).
- **Argv not probed.** Every CLI argv here is read from source, not captured under a
  sealed-CLI probe, and the real-bd contract leg was not run.
