# bd helpers tui reaches: which still run the CLI, and the Core method or new Core behaviour each becomes

Status: Research (input to the Spec of Chart "tui reaches bd only through bd.Core, each keypress write naming its write class, its tests seeding a bdtest graph", mc-5bg93.26)
Date: 2026-11-29
Bead: mc-5bg93.26.2

## Purpose

This doc lists every bd function that the tui package's non-test files reach
(`apps/mugicrew/tui`): the re-export vars, the direct `bd.X` calls that do I/O, and
the vars that reach bd inside another package. For each bd function it records
whether it reaches bd only through `bd.Core` or still runs the bd CLI. Each CLI path
gets the existing Core method it reduces to, or the new Core behaviour it needs and
that behaviour's contract-suite row. The shape follows
`docs/research/bd-helpers-jinbe-cli-paths-and-core-wrappers.md` (Workspace root).

Method: I read the code at `e9110779` on `effort/mc-5bg93.26.2`, which is the tip of
`chart/mc-5bg93.26` (`git rev-parse --short HEAD chart/mc-5bg93.26` prints
`e9110779` twice). bd is `bd version 1.3.0 (dev)`. Paths are relative to
`apps/mugicrew/` unless they start with `docs/research/bd-`. A path counts as CLI
when it reaches one of the `run`/`runIn`/`runOnce`/`runBatchOnce`/`sqlRows` call
sites listed in §2. I ran no sealed-CLI probe test and no real-bd leg.

## 1. The bd functions tui reaches

### 1.1 Re-export vars: 41 in 11 files

Counted with
`grep -nE '^\s*(var\s+)?[a-zA-Z_]+\s*=\s*bd\.[A-Z]' tui/*.go | grep -v _test.go`,
less the four hits that are not package-level vars (`ctxName = bd.ContextOf(…)` at
`tui/browser.go:74,88`, `tui/exectab.go:481`, `tui/rollup.go:181`, and
`r = bd.DefaultCloseReason` at `tui/graphview.go:760`).

| File | Count | Vars |
|---|---|---|
| `tui/live.go:48-91` | 16 | `listAll = bd.ListAll`, `listByID = bd.ListByID`, `defaultIDs = bd.DefaultIDs`, `listOpen = bd.OpenSet`, `readRefs = bd.RefsAcross`, `readReady = bd.ReadyAll`, `pauseBead = bd.Pause`, `unpauseBead = bd.Unpause`, `hitlClaim = bd.Claim`, `hitlUnclaim = bd.Unclaim`, `readyFrontier = bd.Ready`, `inProgressBeads = bd.InProgress`, `pausedBeads = bd.PausedList`, `showBead = bd.Show`, `openBeads = bd.OpenList`, `holdForeign = bd.HoldForeign` |
| `tui/graphforms.go:36-46` | 11 | `newSignal = bd.NewSignal`, `newInitiative = bd.NewInitiative`, `initiativesByRef = bd.InitiativesByRef`, `newSurgery = bd.NewSurgery`, `newSurgeryOn = bd.NewSurgeryOn`, `updateBead = bd.Update`, `closeBead = bd.Close`, `adoptChain = bd.AdoptChain`, `releaseChain = bd.ReleaseChain`, `addBlocker = bd.AddBlocker`, `removeBlocker = bd.RemoveBlocker` |
| `tui/demand.go:16-19` | 4 | `listWithAncestors = bd.ListWithAncestors`, `listSubtree = bd.ListSubtree`, `listChildren = bd.ListChildren`, `listDependents = bd.DependentIDs` |
| `tui/checkup.go:19-20` | 2 | `openCheckupOn = bd.OpenCheckupOn`, `newCheckup = bd.NewCheckup` |
| `tui/retro.go:18-19` | 2 | `readSpine = bd.Spine`, `newRetrospective = bd.NewRetrospective` |
| `tui/comments.go:12` | 1 | `listComments = bd.Comments` |
| `tui/discussion.go:27` | 1 | `newDiscussion = bd.NewDiscussion` |
| `tui/drawerrollup.go:18` | 1 | `rollupLineage = bd.LoadLineage` |
| `tui/history.go:38` | 1 | `newRollback = bd.NewRollback` |
| `tui/logsscan.go:72` | 1 | `readKinds = bd.Kinds` |
| `tui/search.go:17` | 1 | `searchClosed = bd.SearchClosed` |

The count matches the Chart's Destination (41). The file count does not: I find 11,
the Destination says 12. A twelfth file appears only if one counts
`tui/graphview.go:760` (a const assignment, not a var) or `tui/actions_io.go` (the
direct calls of §1.2). Charting's "38 in 10" is short by `listComments`,
`searchClosed` and `readKinds`: the bead names those three as reaching bd "inside
another package", but each is a direct bd re-export (lines above).

### 1.2 One closure var and the direct `bd.X` calls that do I/O

- `refuseLegacy = func() error { return bd.RefuseLegacyTasks("") }`
  (`tui/live.go:105`): a var, but a closure, so the grep above misses it. Called at
  `tui/actions.go:115,174,576`, `tui/discussion.go:116`, `tui/graphforms.go:412`,
  `tui/loop.go:272`.
- `bd.RemnantLanded(b.ID)` then `bd.Show(id)` in `remnantLaunchOwner`
  (`tui/actions_io.go:458,461`): two direct reads behind no var.
- `bd.EffortRefsAcross`, passed as a function value to `memoEfforts`
  (`tui/actions_io.go:168`). It reaches no bd: `EffortRefsAcross` is `RefsAcross`
  (`bd/succession.go:1278-1281`), which reads git branch refs and `cfglayer.Repos`
  (`bd/succession.go:1285-1300`).

Every other `bd.X(` call in tui's non-test files is a function over beads already in
hand, a type, a const or an error value. The list is from
`grep -nE '\bbd\.[A-Z][A-Za-z]*\(' tui/*.go | grep -v _test.go`, each definition read
in `bd/`: `ContextOf`, `Paused`, `PausedBy`, `PausedCauses`, `PausedAncestor` (takes a
lookup over the snapshot, `tui/graphview.go:862`), `AwaitingUndraft`, `IsDraft`,
`Render`, `StateOf`, `IsMember`, `Titles`, `IDs`, `IsCarriedApproval`,
`EffectivePriority`, `ParseRemnantBody`, `HasDoneWhen`, `ClaimedElsewhere`,
`HeldHint`, `BehindMainlineRemedy`, `BehindMainlineNoteOf`, `SpineScope`,
`ReleaseRequiredWhy`, `MembersDrainedOver`, `DrainBlockersOver`, `RollbackTargetIn`,
`ApprovalHistoryLast`, `JoinVerdict`, `IsWithdrawable`. `bd.SpecOf`,
`bd.ReviewDueOver` and `bd.DrainBlockers` appear only in comments
(`tui/exectabdetail.go:23`, `tui/graphview.go:1018,1041`).

### 1.3 Vars that are not bd re-exports but reach bd inside another package

"First hop" is the bd function the callee itself calls; I did not classify every
transitive path below it (see Open questions).

| tui var or call (site) | Callee | bd functions at the first hop | CLI at the first hop? |
|---|---|---|---|
| `claimBead = dispatch.Claim` (`tui/live.go:85`) | `dispatch/dispatch.go:604-614` | `bd.Claim` (`:609`) | no (`core.Claim`) |
| `abortEffort = dispatch.Abort` (`tui/live.go:80`) | `dispatch/dispatch.go:192-200` | `bd.Show` (`:193`), `bd.Pause` (`:200`) | no |
| `dispatch.Admit(ctx, b, pauseBead)` (`tui/actions_io.go:204`) | `dispatch/dispatch.go:712-725` | none of its own: it calls the `pause` seam tui hands it (`:720`) | via tui's `pauseBead` only |
| `assessRecover = chopper.Assess`, `recoverBead = chopper.Recover` (`tui/live.go:81-82`) | chopper's seam block `chopper/recover.go:491-546` | `bd.Show`, `bd.GraphDir`, `bd.OpenCheckupOn`, `bd.Drafts`, `bd.Pause`, `bd.Unpause`, `bd.DeleteDrafts(…, bd.UnderClaim(creator))`, `bd.Unclaim`; `bd.InProgress` (`chopper/list.go:214`) | **yes**: `bd.Unpause` (`bd/bd.go:987-990`), `bd.GraphDir` (`bd/where.go:28`) |
| `checkupRefusal = chopper.CheckupRefusal` (`tui/checkup.go:18`); `chopper.FileCheckup(chopper.CheckupFiling{OpenOn: openCheckupOn, New: newCheckup, Fence: pauseBead}, …)` (`tui/checkup.go:49`); `chopper.CheckupClosing{Close: closeBead, OpenOn: openCheckupOn, Unpause: unpauseBead}` (`tui/checkup.go:74-76`) | chopper | the bd writes are tui's own vars, handed in as seams | via tui's `newCheckup` and `unpauseBead` |
| `newPressView = loop.NewLiveView` (`tui/live.go:90`) | `loop/view.go:69` | loop's read seams, among them `bd.ListChildren` and `bd.SplitBlockers` (`loop/view.go:16,19`) | not traced past these two |
| `requestRebase` → `rebase.Request(rebase.Real, id)` (`tui/graphforms.go:47`) | `rebase.Real` (`rebase/rebase.go:65-83`) | `bd.Show`, `bd.SpawnChildIfAbsent`, `bd.ListChildren`, `bd.Blocks`, `bd.Unpause` | **yes**: `bd.Unpause` |
| `runRemnantDrop` → `remnant.Drop(remnant.Real, id)` (`tui/remnantrow.go:28-29`) | remnant package | remnant's seams; the package also calls `bd.Update` (`remnant/respin.go:85`, in `copyNotes`) | `Drop`'s own path not traced |
| `planWithdraw`, `runWithdraw`, `runCancel` → `withdraw.PlanOf` / `withdraw.Withdraw` / `withdraw.Cancel` (`tui/xdialog.go:86-106`, `tui/canceldialog.go:40-41`) | withdraw's seam block `withdraw/withdraw.go:191-197` | `bd.ListAll`, `bd.ForceCloseAll`, `bd.Claim`, `bd.Unclaim`, `bd.ReleaseChain`, `bd.RequireInitiativesOn`; `bd.Drafts` (`withdraw/inventory.go:177`) | **yes**: `bd.ReleaseChain` (`bd/initiative.go:103`) |
| `intakeJira = jira.Intake` (`tui/newmenu.go:24`) | `jira/intake.go:12-14` | `bd.NewSignalWithRef`, `bd.CarrierOf`, `bd.Retire` | **yes**: `bd.NewSignalWithRef` (`bd/bd.go:170`) |
| `startSession`, `resumeSession`, `dropSession`, `dropDrafts`, `finishSession`, `dropOrphan` (`tui/live.go:71-76`) | session package | session's seam blocks: `bd.Publish`, `bd.Show`, `bd.SuccessorOf`, `bd.Drafts`, `bd.Unclaim`, `bd.Update`, `bd.TieDrafts` (`session/hitlrun.go:60-66`); `bd.DeleteDrafts(…, bd.UnderClaim(…))` (`session/tmux.go:653`) | **yes** in the package (`bd.Update`, `session/hitlrun.go:65`); which tui var reaches it not traced |
| `route.Route(b)`, `route.OnEffort(b)` (`tui/actions.go:210,306`, `tui/actions_io.go:110,237`) | route | `bd.Show` (`route/route.go:68`) | no |
| `readContains` → `contexts.RepoOf(cp).Contains` (`tui/live.go:63`); `contexts.Owner`, `Busy`, `WorktreeOn`, `ChildTree`, `PauseNote` | contexts | none on these paths: `RepoOf` and `PauseNote` use only the pure `bd.ContextOf`/`bd.RepoStampOf`/`bd.PauseNote` (`contexts/contexts.go:44-57,205-222`) | no |
| `readOrphans = loop.Orphans` (`tui/live.go:57`) | `loop/orphans.go:32-44` | none: liveness and route over the beads passed in | no |
| `stampModes = loop.StampModeSnapshots` (`tui/live.go:52`) | `loop/config.go:486-490` | none: config and git reads | no |
| `eventlog.RecordClaim(r.Bead, "claim.released", hitlUnclaim(r.Bead.ID), …)` (`tui/actions_io.go:346`) | eventlog | none: it records the error tui's own `hitlUnclaim` returned | no |

All of these are session, dispatch, chopper, loop or other-package seams, which the
Chart's Out-of-scope keeps as vars. The rows marked **yes** matter to tui's tests
only: a tui test that seeds a bdtest graph seals the CLI (`bd/core.go:209-218`), so a
test that lets one of these callees run for real fails at its `bd.Unpause`,
`bd.ReleaseChain`, `bd.NewSignalWithRef`, `bd.Update` or `bd.GraphDir` unless that
helper has moved too or the test still stubs the var.

## 2. Where the bd package still runs the CLI

The seal: `runIn` returns `errSealed` whenever a non-cli Core is installed
(`bd/bd.go:30-33`, `bd/core.go:209-224`); `run` and `sqlRows` both go through it
(`bd/bd.go:26,60-61`).

An awk pass over `bd/*.go` (non-test, `core.go` excluded) mapped each
`run(`/`runIn(`/`runOnce(`/`runBatchOnce(`/`sqlRows(` hit to its enclosing func. The
functions still shelling out:

- creates: `NewSignal` (`bd/bd.go:144`), `NewOffshoot` (`:157,159`),
  `NewSignalWithRef` (`:170`), `NewDiscussion` (`:176`), `NewInitiative` (`:183`),
  `newRelated` (`:210`), `NewSurgery` (`:284`), `NewLatch` (`:374`), `NewErrand`
  (`bd/errandnew.go:39`), `NewRemnantOffshoot` (`bd/remnant.go:143`)
- writes: `RemoveLabel` (`bd/bd.go:736`), `Reopen` (`:982`), `Unpause` (`:988`),
  `Update` (`:1021`), `EditChartBody` (`bd/chart.go:36`), `FinishChart`
  (`bd/chart.go:143`), `AdoptChain` (`bd/initiative.go:59`), `ReleaseChain`
  (`bd/initiative.go:103`), `RelabelLegacyTasks` (`bd/legacytask.go:47`),
  `ReworkApproval` (`bd/rework.go:124,145`), `AddBlocker`
  (`bd/succession.go:1216`), `RemoveBlocker` (`bd/succession.go:1222`), and the
  draft batch (`bd/draft.go:35`)
- reads: `InProgressAssignedTo` (`bd/bareclaims.go:9`), `DefaultIDs`
  (`bd/bd.go:438`), `SearchClosed` (`:472`), `Kinds` (`:1365`), `LegacyTaskBeads`
  (`bd/legacytask.go:18`), `LoadLineage` (`bd/lineage.go:34`), `Spine`
  (`bd/spine.go:29`), `ListSubtree` (`bd/subtree.go:49`), `ReadyAll`
  (`bd/succession.go:1234`)
- plumbing: `init` (`bd/bd.go:88`), `readGraphRoot` (`:103`), `readActor`
  (`bd/succession.go:1512`), `GraphDir` (`bd/where.go:28`)

tui's own vars reach 19 of these functions: `NewSignal`, `NewDiscussion`,
`NewInitiative`, `newRelated` (through `NewRollback`, `NewCheckup` and
`NewRetrospective`), `NewSurgery`, `Unpause`, `Update`, `AdoptChain`, `ReleaseChain`,
`AddBlocker`, `RemoveBlocker`, `DefaultIDs`, `SearchClosed`, `Kinds`,
`LegacyTaskBeads` (through `RefuseLegacyTasks`), `LoadLineage`, `Spine`,
`ListSubtree`, `ReadyAll`. They sit behind 21 of the 42 vars (the 41 plus `refuseLegacy`).

## 3. Function → Core calls → classification

"Core" means the function reaches bd only through `bd.Core` (`bd/core.go:24-51`).

### 3.1 Core-only already (21 vars, plus the two direct reads)

| tui var | bd helper | Core calls | Source |
|---|---|---|---|
| `listAll` | `ListAll` | `List{All}` | `bd/bd.go:380` |
| `listByID` | `ListByID` | `List{All, IDs}`; none for an empty id list | `bd/bd.go:453-458` |
| `listOpen` | `OpenSet` | `List{Status: open, in_progress, blocked, deferred}` | `bd/bd.go:542-544` |
| `openBeads` | `OpenList` | `List{Status: open, in_progress, deferred}` | `bd/succession.go:1244-1246` |
| `inProgressBeads` | `InProgress` | `List{Status: in_progress, Limit: 50}` | `bd/succession.go:1251-1253`; `bd/core.go:470` |
| `pausedBeads` | `PausedList` | `List{All, LabelPattern: paused:*}` | `bd/bd.go:876-878` |
| `readyFrontier` | `Ready` | `Ready` | `bd/succession.go:1229` |
| `showBead`; direct `bd.Show` (`tui/actions_io.go:461`) | `Show` | `Show` | `bd/succession.go:1209` |
| `listComments` | `Comments` | `Comments` | `bd/bd.go:928` |
| `listWithAncestors` | `ListWithAncestors` | `ListByID` in a loop | `bd/bd.go:494-519` |
| `listChildren` | `ListChildren` | `List{Parent, All}` via `childBeads` | `bd/bd.go:522`; `bd/succession.go:1260` |
| `listDependents` | `DependentIDs` | `Edges(id, Up, "")` via `depTargets` | `bd/bd.go:527-537`; `bd/pivot.go:25-35` |
| `initiativesByRef` | `InitiativesByRef` | `List{ExternalRef, All}` | `bd/bd.go:323-335` |
| `openCheckupOn` | `OpenCheckupOn` | `OpenSet`, then a filter | `bd/bd.go:241-257` |
| direct `bd.RemnantLanded` (`tui/actions_io.go:458`) | `RemnantLanded` | `Edges` via `kindAlong` (`bd/pivot.go` holds no CLI call, §2) | `bd/remnant.go:121-126`; `bd/pivot.go:208` |
| `pauseBead` | `Pause` | `AddLabels(id, paused:<cause>)` | `bd/bd.go:882` |
| `closeBead` | `Close` | `Close([id], reason, false)` | `bd/succession.go:1212` |
| `hitlClaim` | `Claim` | `Claim(id, "open")` | `bd/succession.go:1443` |
| `hitlUnclaim` | `Unclaim` | `Unclaim(id, Mine())` | `bd/succession.go:1556` |
| `newSurgeryOn` | `NewSurgeryOn` | `Show`, `List` (`childBeads`), `Edges` (`OpenPivots`), `Create` (`SpawnChild`), `Claim` | `bd/bd.go:1102-1127`; `bd/succession.go:1067-1073`; `bd/pivot.go:138-146` |
| `holdForeign` | `HoldForeign` → `SpawnBlockingErrand` (= `SpawnBlockingErrandIfAbsent`) | core-only: `bd/succession.go` holds no CLI call besides `AddBlocker`, `RemoveBlocker`, `ReadyAll` and `readActor` (§2) | `bd/bd.go:1131-1144` |
| `readRefs` | `RefsAcross` | none: git branch refs and config | `bd/succession.go:1285-1300` |

### 3.2 CLI-reaching, and a thin wrap over a Core method that exists (14 vars, counting `refuseLegacy`)

"Row" is the contract-suite row in `bd/bdtest/contract.go` that already covers the
Core behaviour.

| tui var (sites) | CLI argv (source) | Becomes | New Core behaviour? |
|---|---|---|---|
| `readReady` (`tui/live.go:402`) | `bd ready --json -n 0` (`ReadyAll`, `bd/succession.go:1233-1239`) | `bd.Ready()`: `cli.Ready` already runs `bd ready -n 0 --json` (`bd/core.go:274-280`), so `ReadyAll` and `Ready` are the same read today | No. Row "ready is uncapped past 100 rows" (`contract.go:134`). |
| `unpauseBead` (`tui/actions.go:611`, `tui/actions_io.go:211`, `tui/checkup.go:76`) | `bd label remove <id> paused:<cause>` (`bd/bd.go:987-990`) | `core.RemoveLabel([]string{id}, pausedPrefix+cause)`: the same argv (`bd/core.go:386-389`). `RemoveLabel` takes no Serializer (`bd/core.go:36`). | No. Row "labels add and remove" (`contract.go:472-488`); fake at `bd/bdtest/bdtest.go:775-791`. |
| `addBlocker` (`tui/graphforms.go:341`) | `bd dep add <blocked> <blocker> -t blocks` (`bd/succession.go:1215-1218`) | `core.AddEdge(blocked, blocker, "blocks")`: the same argv (`bd/core.go:310-313`). Not `bd.Blocks`, which reads `Edges` first (see the jinbe doc §3.1). | No. Rows "AddEdge refuses a cycle, a type clash and an ancestor/descendant blocking edge with bd's text" (`contract.go:724`) and "a same-type edge re-add succeeds…" (`:597`). |
| `removeBlocker` (`tui/graphforms.go:364`) | `bd dep remove <blocked> <blocker>` (`bd/succession.go:1221-1224`) | `core.RemoveEdge(blocked, blocker)`: the same argv (`bd/core.go:315-318`) | No. Row "remove edge drops a blocker" (`contract.go:490`); fake at `bdtest.go:719-726`. |
| `newSignal` (`tui/signalform.go:85`) | `bd create --type task --labels kind:signal --no-inherit-labels --title <stripped> --description <d> --silent` (`bd/bd.go:120-145`; `bd/succession.go:356-377`) | `core.Create(CreateSpec{Type: task, Labels: [kind:signal], NoInherit: true, Title: stripTitle(title, "kind", "signal"), Description})`. `successorSpec("", Successor{…})` builds that spec but does not strip the kind prefix when the pred is empty (`bd/succession.go:394-408`), so the caller strips, as `unparentedArgs` does (`bd/bd.go:135`). | No: a plain single insert (`bd/core.go:18`). |
| `newDiscussion` (`tui/discussion.go:119`) | the same create with `kind:discussion` (`bd/bd.go:175-177`) | the same `Create` | No. |
| `newInitiative` (`tui/signalform.go:121`) | `bd create --type epic --labels kind:initiative --external-ref <ref> --no-inherit-labels …` (`bd/bd.go:182-188`; `externalRefArgs` `bd/succession.go:346`) | `Create(CreateSpec{Type: epic, Labels: [kind:initiative], ExternalRef: ref, NoInherit: true, …})` | No. `ExternalRef` is a `CreateSpec` field (`bd/core.go:114`). tui reads `initiativesByRef` before it (`tui/signalform.go:113-121`), a check-then-create that ADR 0423 (mugicrew-hand-run-verbs-and-the-initiative-ref-race…) §2 accepts as a race for luffy's twin of it. |
| `newRollback` (`tui/history.go:430`), `newCheckup` (`tui/checkup.go:49`, through chopper), `newRetrospective` (`tui/retro.go:70`) | `newRelated`: the unparented create plus `--deps related:<target>`; Rollback and Checkup add `context:`/`repo:` labels copied from a stamped target (`bd/bd.go:199-239`; `spawnLabels` `bd/succession.go:365-377`) | `Create(CreateSpec{…, Labels: spawnLabels(s), Deps: [{Type: related, To: target.ID}]})` | No. Row "create with deps lays its typed edges" (`contract.go:629`). |
| `newSurgery` (`tui/graphforms.go:422`) | only the Checkpoint create: `bd create --type epic --labels kind:checkpoint --no-inherit-labels [--parent <initiative>] --title <stripped> --description "" --silent` (`bd/bd.go:280-284`). The rest is core already: `requireOpenInitiative` (`ListAll`, `bd/initiative.go:67-81`), `SpawnChild` (`Create`), `Claim` (`bd/bd.go:271-300`). | `Create(CreateSpec{Type: epic, Labels: [kind:checkpoint], NoInherit: true, Parent: initiative, Title: stripped})` | No. With an Initiative named it is a read-then-create (the open-Initiative check, then the create). |
| `adoptChain` (`tui/graphforms.go:475`) | after `ListAll` and the refusals: `bd update <head> --parent <initiative>` (`bd/initiative.go:35-64`) | `core.SetField(head, ParentField, initiative, s)`: `cli.SetField` runs `bd update <id> --parent <value>` (`bd/core.go:433-436`) | No new method. It is a read-then-write, so it takes a Serializer; the fake refuses nil (`bdtest.go:864-898`). The contract suite sets `ParentField` only as set-up for an edge-refusal row (`contract.go:750-757`); no row asserts that `Show` reads the new parent back. A row is owed (§5). |
| `releaseChain` (`tui/graphforms.go:257`) | after `ListAll` and the refusals: `bd update <head> --parent ""` (`bd/initiative.go:86-108`) | `core.SetField(head, ParentField, "", s)` | As above, and no row sets `ParentField` to `""`. The fake stores `""` (`bdtest.go:908-909`); that real bd 1.3.0 clears the parent on `--parent ""` is shown only by this production call, not by a contract row. A row is owed (§5). |
| `refuseLegacy` (6 sites, §1.2) | `bd list --all -n 0 --label kind:task --json`, run from `dir` (`LegacyTaskBeads`, `bd/legacytask.go:17-27`) | for `dir == ""`: `core.List(Query{All: true, Label: LegacyTaskLabel})`, which renders the same argv (`bd/core.go:236-272`). `Core` has no dir argument, and `LegacyTaskBeads` is shared with doctor and the loop's start check (`bd/legacytask.go:14-16`), so a dir-taking caller keeps the CLI path. | No new method. The fake filters on `Label` (`bdtest.go:190`), but the list-filter row covers only `IDs`, `LabelPattern` and `ExternalRef` (`contract.go:94-107`): no row pins an exact `Label` filter. A row is owed (§5). |

### 3.3 CLI-reaching, and no Core method covers it (7 vars)

| tui var (sites) | CLI (source) | What a Core form needs |
|---|---|---|
| `updateBead` (`tui/actions.go:670`, `tui/signalform.go:341,395`, `tui/graphforms.go:486`) | `bd update <id> <args…>` (`bd/bd.go:1012-1023`) | See §4. The fields exist on `Core.SetField`; the first production caller of `Priority` is new. |
| `defaultIDs` (`tui/live.go:327`) | `bd sql --csv <defaultIDsSQL>` (`bd/bd.go:437-447`): a UNION over `issues`, `dependencies` and `labels`, with 24-hour `closed_at` windows on Dolt's clock (`bd/bd.go:393-431`) | **New.** No Core method runs SQL (`bd/core.go:24-51`). |
| `listSubtree` (`tui/goland.go:65`) | `bd sql --csv <subtreeQuery(id)>`, then `ListByID` (`bd/subtree.go:48-57`) | **New**, for the SQL half. `buildSubtree` already takes the rows and a fetch func (`bd/subtree.go:59`). |
| `rollupLineage` (`tui/beaddetail.go:32`, `tui/drawerrollup.go:102`) | `bd sql --csv <lineageSQL>` (`bd/lineage.go:16-39`) | **New.** `NewLineage(rows)` is already the pure half (`bd/lineage.go:42-64`). |
| `readKinds` (`tui/logsscan.go:92`) | `bd sql --csv "SELECT issue_id, label FROM labels WHERE label LIKE 'kind:%'"` (`bd/bd.go:1360-1379`) | **New**, or `List{All}` mapped to `id → Kind`: every `Bead` carries `Kind` (`bd/succession.go:53`). |
| `readSpine` (`tui/retro.go:46`) | `bd sql --csv <spineEdgesSQL>` (`bd/spine.go:15-42`) | **New.** `spineOf(target, rows)` is already the pure half (`bd/spine.go:45`). |
| `searchClosed` (`tui/search.go:69`) | `bd search <longest word> -s closed -n 0 --json`, a client-side filter, then `ListByID` (`bd/bd.go:466-487`) | **New.** No Core method searches. |

`docs/research/bd-package-cli-call-inventory-and-primitive-core.md` §4 item 1 already
recorded that the SQL reads depend on bd's internal tables, that a bead-level graph
can answer `DefaultIDs`, `Kinds`, `LoadLineage`, `Spine` and `ListSubtree` from Bead
fields and typed edges, and that "each needs a pure Go reference that the fake runs
and that the contract suite checks against the SQL"; item 5 lists `SearchClosed`'s
`bd search` phrase matching as a bd semantic a fake must reimplement. No ADR I read
picks between a new Core method per read and a Go reference over `List`/`Edges`
(Open questions).

## 4. `updateBead`: every argv shape and its typed Core call

`updateBead = bd.Update` (`tui/graphforms.go:41`). `bd.Update` strips a kind prefix
from a `--title` value, then runs `bd update <id> <args…>` (`bd/bd.go:1012-1023`).
`bd.SetField` strips a `TitleField` value the same way before `core.SetField`
(`bd/bd.go:992-999`), and `cli.SetField` runs `bd update <id> --<field> <value>`
(`bd/core.go:433-436`).

| Site | argv | Typed call | Read before the write |
|---|---|---|---|
| `bumpPriority`, the +/- edit (`tui/actions.go:659-670`) | `["--priority", "<N>"]`, `N = b.Priority + d` from the snapshot bead | `bd.SetField(id, bd.Priority, strconv.Itoa(p), s)` | the snapshot bead's priority: a read-then-write over the TUI's last load |
| `createSignal`, the Signal and Initiative form's priority (`tui/signalform.go:339-341`) | `["--priority", "<N>"]`, only when `v.prio != defaultPrio`, on the id the create just returned | `bd.SetField(id, bd.Priority, …, s)`, or no second call at all: `CreateSpec.Priority` sets it at birth (`bd/core.go:117`; `cli.Create` renders `--priority`, `bd/core.go:371-373`) | none: the bead is the one this call created |
| `editSignal` (`tui/signalform.go:360-395`) | any non-empty subset, in this order, in **one** `bd update`: `["--title", t]`, `["--priority", "<N>"]`, `["--description", d]`. Each is added only when the form value differs from the snapshot, after `showBead(id)` confirms the live value still equals the snapshot (`:368-394`). `submit` returns before this when nothing changed (`v == f.snap`, `tui/signalform.go:326-327`). | one `bd.SetField` per changed field: `TitleField`, `Priority`, `Description` | `showBead(id)`: a read-then-write |
| `bdUpdate` (`tui/graphforms.go:483-494`) | whatever its caller passes | none | `bdUpdate` has no caller in tui's non-test files (`grep -n 'bdUpdate' tui/*.go \| grep -v _test.go` prints only its definition and comment). The "graph forms' edits" the bead names do not pass through `updateBead`: adopt, release, block and unblock have their own vars (§3.2). |

So tui passes three flags and no others: `--priority`, `--title`, `--description`.
All three are `Field` consts (`bd/core.go:88-102`), the fake models all three
(`bdtest.go:904-915`), and the row "a read-then-write under a held claim sets a
field, reopens and deletes" sets `TitleField` and `Priority` and reads both back
(`contract.go:254-283`); "SetField Description writes the whole body and Show reads
it back" covers the third (`contract.go:285`).

What is new:

- **The `Priority` Field's first production caller.** Its doc comment says it "has no
  production caller: the TUI's +/- edit and Luffy's triage run bd update --priority
  directly" (`bd/core.go:97-101`). No new method and no new row: the row above exists.
- **A Serializer at every site.** `SetField` is a read-then-write and takes the
  Serializer it runs under (`bd/core.go:20,46`); the fake fails a nil one
  (`bdtest.go:864-898`). tui passes none today, and a keypress holds no claim on the
  bead it edits. Which Serializer, or the ADR 0423 exclusion, is the question the
  Chart's sibling bead "What write class does each tui read-then-write site take?"
  answers.
- **`editSignal`'s multi-field write stops being one bd call.** Today title, priority
  and description land in one `bd update`. Three `SetField` calls are three bd calls,
  so a failure between them leaves a partial edit. `Core.Batch` has no field-write
  verb (`Op.Verb` is "dep add", "open" or "close", `bd/core.go:150-153`). Keeping it
  one call needs a new Core behaviour: a multi-field write. See Open questions.

## 5. Summary: which rows are new Core behaviour

| Still-CLI path | Becomes | New Core behaviour / row |
|---|---|---|
| `readReady` | `bd.Ready()` | none |
| `unpauseBead` | `core.RemoveLabel` | none |
| `addBlocker`, `removeBlocker` | `core.AddEdge(…, "blocks")`, `core.RemoveEdge` | none |
| `newSignal`, `newDiscussion`, `newInitiative`, `newRollback`, `newCheckup`, `newRetrospective`, `newSurgery`'s Checkpoint create | `core.Create(CreateSpec{…})` | none |
| `adoptChain`, `releaseChain` | `SetField(ParentField, initiative \| "", s)` | no new method; **new row**: "SetField Parent re-parents a bead and an empty value clears its parent, and Show reads both back" (real-bd leg needed for `""`) |
| `refuseLegacy` | `List{All, Label: kind:task}` for the cwd graph | no new method; **new row**: "list filters by an exact label" |
| `updateBead` (3 live sites) | `SetField(Priority \| TitleField \| Description, …, s)` | no new method or row for single-field writes; `Priority` gains its first production caller. **New behaviour only if** `editSignal` must stay one atomic write. |
| `defaultIDs`, `listSubtree`, `rollupLineage`, `readKinds`, `readSpine` | **new**: five SQL-backed reads | **new Core behaviour**, each with a contract row checking the Go reference the fake runs against the SQL on real bd (the form the primitive-core doc §4 item 1 proposed), or a rewrite over `List`/`Edges` that needs no new method |
| `searchClosed` | **new**: a closed-bead search | **new Core behaviour** and row: "search finds closed beads whose title or id contains the word, and no open bead" (the helper filters `Status == "closed"` and matches title plus id, `bd/bd.go:480-484`) |

The 22 rows of §3.1 are core-only today. Of the 21 CLI-reaching vars (counting
`refuseLegacy`), 14 are wrappers over a Core method that exists, three of them owing
a contract row (`adoptChain`, `releaseChain`, `refuseLegacy`); `updateBead` maps onto
`SetField` for every shape tui passes; six need a Core behaviour that does not exist
(the five SQL reads and the search).

## 6. Old unserialized names tui binds, and their Under forms

The `…Under` forms in `bd/` are `HoldForeignUnder`, `EditBodyUnder`,
`SpawnOffshootSignalUnder`, `CreateLoopOffshootUnder`,
`SpawnOffshootSignalTitledUnder`, `SetMetadataUnder`, `ClearMetadataUnder` and
`SpawnBlockingErrandUnder`
(`grep -nE '^func [A-Za-z]+Under\(' bd/*.go`: `bd/bd.go:1148,1351`,
`bd/pivot.go:305,370,399`, `bd/succession.go:675,692,960`).

tui binds exactly one name that has an Under form:

- `holdForeign = bd.HoldForeign` (`tui/live.go:91`; called at
  `tui/actions_io.go:174`, in the run-now press). Its Under form is
  `bd.HoldForeignUnder(cp, foreign, s)` (`bd/bd.go:1146-1153`), which reaches
  `SpawnBlockingErrandUnder` and not the `SpawnBlockingErrand` test seam
  (`bd/bd.go:1131-1132`).

Other unserialized writes tui binds have no Under twin; their serialized form is the
Core method itself:

- `updateBead = bd.Update` → `bd.SetField(…, s)` / `bd.SetDescription(…, s)` (§4).
- `adoptChain`, `releaseChain` → `SetField(ParentField, …, s)` (§3.2). Both read
  `ListAll` and then write inside bd, with no Serializer parameter today
  (`bd/initiative.go:35,86`).
- `newSurgery`, `newSurgeryOn`: read-then-creates (`requireOpenInitiative`, or
  `Show` + `childBeads` + `OpenPivots` + `JoinVerdict`) that end in `SpawnChild`,
  which takes no Serializer argument; `Successor.Serializer` is the field that would
  carry one (`bd/succession.go:405-407`).
- `newInitiative` after `initiativesByRef` (§3.2).

## Open questions / gaps

- **New Core method or Go reference for the five SQL reads.** `DefaultIDs`,
  `ListSubtree`, `LoadLineage`, `Kinds` and `Spine` have no Core form. No primary
  source decides between (a) a Core method per read, the fake running a Go reference
  and a contract row checking it against the SQL, and (b) rewriting each over
  `List`/`Edges` and dropping the SQL, which the SQL's comments say is kept for speed
  (ADR 0232 and ADR 0286 are cited at `bd/bd.go:435`, `bd/lineage.go:15`; I did not
  read those two ADRs). `DefaultIDs` windows on Dolt's `utc_timestamp()`
  (`bd/bd.go:397-407`), so a fake needs a clock.
- **`SearchClosed` on the fake.** What `bd search` matches (title only, or body too;
  word or substring) is not pinned by any source I read: the helper narrows the hits
  itself to title plus id (`bd/bd.go:480-484`). I did not run `bd search` against
  real bd.
- **`editSignal` atomicity** (§4): three `SetField` calls or one new multi-field
  write. I did not verify that `bd update` with several flags is one store
  transaction in bd 1.3.0; only that tui sends them in one argv.
- **`createSignal`'s priority**: fold it into `CreateSpec.Priority`, or keep the
  follow-up write. Folding changes `NewSignal`'s and `NewInitiative`'s signatures,
  which other packages may call; I did not list their callers outside tui. Today a
  failed follow-up leaves the bead filed at P2 with a status line saying so
  (`tui/signalform.go:341-346`).
- **The Serializer for each tui write** (§4, §6) is the sibling bead "What write
  class does each tui read-then-write site take?"; this doc names the sites, not the
  class.
- **`SetField(ParentField, "")` against real bd.** The fake clears the parent
  (`bdtest.go:908-909`); the only evidence that bd 1.3.0 does is `ReleaseChain`'s
  production argv. No contract row, no real-bd leg run here.
- **`LegacyTaskBeads` takes a dir** (`bd/legacytask.go:17`). Moving the cwd case onto
  `core.List` leaves doctor's dir-scoped call on the CLI or splits the helper. The
  Spec picks; the root main package and doctor are outside this Chart.
- **§1.3 is first-hop only.** I did not trace `loop.NewLiveView`'s reads,
  `remnant.Drop`'s path, or which session entry point reaches `session/hitlrun.go`'s
  `bd.Update` seam. A tui test that runs one of those callees for real under a
  sealed CLI would find the rest.
- **The Destination's "12 files".** I count 41 vars in 11 files (§1.1) and cannot
  reproduce 12 from the code at `e9110779`.
- **Argv not probed.** Every CLI argv here is read from source, not captured under a
  sealed-CLI probe.
