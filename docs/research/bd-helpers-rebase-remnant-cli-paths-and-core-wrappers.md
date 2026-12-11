# bd helpers rebase and remnant reach: which still run the CLI, and the Core call each becomes

Status: Research (input to the Spec of Chart "rebase and remnant reach bd only through bd.Core, their tests on the floor, and the bd var scan catches bd funcs inside package-level literals", mc-5bg93.51)
Date: 2026-12-04
Bead: mc-5bg93.51.2

## Purpose

This doc covers the bd halves of `rebase.Real`, `remnant.Real` and `remnant.RealRespin`,
plus the direct `bd.X` calls in `remnant/respin.go`. For each bd helper they reach it
records whether that helper reaches bd only through `bd.Core` or still runs the CLI, the
Core calls it makes, and the call it becomes. It ends with the contract-suite rows owed so
that the cli Core and the bdtest fake agree on what these packages read back. The shape
follows `docs/research/bd-helpers-withdraw-jira-contexts-robin-sanji-cli-paths-and-core-wrappers.md`
(phase 10).

Method: I read the code at `0bf6cdaa` on `effort/mc-5bg93.51.2`, which is the tip of
`chart/mc-5bg93.51` (`git rev-parse --short HEAD` and
`git rev-parse --short chart/mc-5bg93.51` both print `0bf6cdaa`). Paths are relative to
`apps/mugicrew/`. A path counts as CLI when it reaches one of the
`run`/`runIn`/`runOnce`/`runBatchOnce`/`runBatch`/`sqlRows` call sites listed in §2. I ran
no sealed-CLI probe test and no real-bd leg.

Out of scope by the Chart's rulings (Destination and Out-of-scope): the git, forge and
eventlog seams of the three structs (`Repo`, `Strategy`, `Fetch`, `FetchPush`, `Landed` in
rebase, `HasBranch`, `Base`, `Head`, `IsAncestor`, `FindOpenMR`, and in remnant `Moves`,
`HasBranch`, `DeleteBranch`, `Kept`, `Stranded`, `Mainline`, `Replay`, `Seed`, `Cut`,
`Adopt`, `CopyRef`, `Head`, `MergeBase`), and `strand.File`, which remnant does not call.
Write classes belong to the sibling write-site and write-class beads.

## 1. The bindings

### 1.1 The bd fields of the three structs

I read each var block in full.

| Struct | Field | bd value | Source |
|---|---|---|---|
| `rebase.Real` | `Show` | `bd.Show` | `rebase/rebase.go:66` |
| | `Spawn` | `bd.SpawnChildIfAbsent` | `rebase/rebase.go:82` |
| | `Members` | `bd.ListChildren` | `rebase/rebase.go:83` |
| | `AddBlocker` | `bd.Blocks` | `rebase/rebase.go:84` |
| | `Unpause` | `bd.Unpause` | `rebase/rebase.go:85` |
| `remnant.Real` | `Show` | `bd.Show` | `remnant/remnant.go:41` |
| | `Landed` | `bd.RemnantLanded` | `remnant/remnant.go:42` |
| | `OpenBlockers` | `bd.OpenBlockers` | `remnant/remnant.go:43` |
| | `OpenChildren` | `bd.OpenChildBeads` | `remnant/remnant.go:44` |
| | `OpenPivots` | `bd.OpenPivots` | `remnant/remnant.go:45` |
| | `AppendLines` | `bd.AppendLines` | `remnant/remnant.go:46` |
| | `ForceCloseAll` | `bd.ForceCloseAll` | `remnant/remnant.go:47` |
| | `Close` | `bd.Close` | `remnant/remnant.go:48` |
| | `Block` | `bd.Blocks` | `remnant/remnant.go:49` |
| | `Renumbers` | `bd.RenumberCheckpointsOf` | `remnant/remnant.go:50` |
| | `NewOffshoot` | `bd.NewRemnantOffshoot` | `remnant/remnant.go:52` |
| | `FindOffshoot` | `bd.RemnantOffshootTitled` | `remnant/remnant.go:53` |
| | `HasRespin` | closure over `respinOf` (§1.2) | `remnant/remnant.go:63-66` |
| `remnant.RealRespin` | `Seams` | `Real`, copied by value at init | `remnant/respin.go:48` |
| | `SpecOf` | `bd.SpecOf` | `remnant/respin.go:49` |
| | `Initiative` | `bd.InitiativeOf` | `remnant/respin.go:50` |
| | `RespinOf` | closure over `respinOf` | `remnant/respin.go:51` |
| | `SpawnRespin` | `spawnRespin` → `bd.SpawnSuccessorIfAbsent` | `remnant/respin.go:52,134-137` |
| | `Publish` | `publishRespin` → `bd.Publish` | `remnant/respin.go:53,141-144` |
| | `Children` | `bd.ListChildren` | `remnant/respin.go:60` |
| | `NewMember` | `bd.SpawnChild` | `remnant/respin.go:61` |
| | `SupersededBy` | `bd.SupersededBy` | `remnant/respin.go:62` |
| | `Supersede` | `bd.Supersede` | `remnant/respin.go:63` |
| | `Stamp` | closure: `bd.AddLabel(id, contract.LabelDefogged)` | `remnant/respin.go:65` |
| | `CarryOrder` | closure: `bd.CarryOrdering`, then `eventlog.RecordCarry` | `remnant/respin.go:67-70` |
| | `PublishChart` | `publishChartRespin` → `bd.Show`, `bd.PublishAll` | `remnant/respin.go:71,120-132` |
| | `CopyNotes` | `copyNotes` → `bd.Show`, `bd.Update` | `remnant/respin.go:72,79-86` |

`rebase.Real.Repo` is `contexts.RepoDirOf` (`rebase/rebase.go:67`). It reads
`bd.ContextOf(b)` off the bead already in hand and then config and git
(`contexts/contexts.go:56-58,66-71`), so it makes no bd store call.
`eventlog.RecordCarry` only logs (`eventlog/eventlog.go:316-326`).

`RealRespin.Seams` is `Real` copied when the package initializes
(`remnant/respin.go:48`), so a test that writes `remnant.Real` afterwards does not
change `RealRespin.Seams`.

### 1.2 Direct `bd.X` calls in remnant/respin.go and remnant/remnant.go that reach bd

I found these with `grep -nE '\bbd\.[A-Z][A-Za-z]*\(' rebase/rebase.go remnant/remnant.go remnant/respin.go`
and read each hit.

| Site | Call | Inside |
|---|---|---|
| `remnant/respin.go:65` | `bd.AddLabel` | the `Stamp` closure |
| `remnant/respin.go:68` | `bd.CarryOrdering` | the `CarryOrder` closure |
| `remnant/respin.go:80,85` | `bd.Show`, `bd.Update` | `copyNotes` |
| `remnant/respin.go:91,95` | `bd.RemnantLanded` and `bd.Show` passed as values in a function-local `Seams{…}`, then `bd.SuccessorOf` | `respinOf` |
| `remnant/respin.go:123,130` | `bd.Show`, `bd.PublishAll` | `publishChartRespin` |
| `remnant/respin.go:135` | `bd.SpawnSuccessorIfAbsent` | `spawnRespin` |
| `remnant/respin.go:142` | `bd.Publish` | `publishRespin` |

Every other hit is a pure helper over values already in hand: `bd.IsNotFound`,
`bd.PausedCauses` (`rebase/rebase.go:104,207`), `bd.ParseRemnantBody`,
`bd.FormatStranded*`, `bd.FormatTipLines`, `bd.FormatChildLine`, `bd.FormatKept`,
`bd.FirstWord`, `bd.ContextOf`, `bd.RepoStampOf` (`remnant/remnant.go:184-386`;
`remnant/respin.go:164,209,271-272,508,698`).

The strand helpers remnant re-exports (`remnant/remnant.go:394-402`) take their bd reads
and writes as parameters: `StrandedChildren(open, …)` (`strand/strand.go:148`),
`SweepUnstarted(appendLines, forceCloseAll, kept, …)` (`strand/strand.go:227`),
`KeptLiner(head)` (`strand/strand.go:205`). remnant passes them its own `Seams` fields
(`remnant/remnant.go:133,161`), so they add no helper beyond §1.1.

### 1.3 Where the structs escape their package

| Value | Read at |
|---|---|
| `rebase.Real` | `rebase_verb.go:13` (`rebaseSeams`), `tui/graphforms.go:35` (`requestRebase`) |
| `remnant.Real` | `remnant_verb.go:14` (`remnantSeams`), `tui/remnantrow.go:28` |
| `remnant.RealRespin` | `remnant_verb.go:17` (`respinSeams`) |

## 2. Where the bd package still runs the CLI at `0bf6cdaa`

I ran an awk pass over `bd/*.go` (non-test, `core.go` excluded) that maps each
`run(`/`runIn(`/`runOnce(`/`runBatchOnce(`/`runBatch(`/`sqlRows(` hit to its enclosing
func. The functions that still shell out are:

- creates: `NewRemnantOffshoot` (`bd/remnant.go:143`)
- writes: `Update` (`bd/bd.go:1024`)
- reads: `LegacyTaskBeads` (`bd/legacytask.go:24`) and `cli.GraphDir` (`bd/where.go:31`)
- plumbing: `run`/`runIn` (`bd/bd.go:25,36`), `init` (`:74`), `readGraphRoot` (`:89`),
  `runBatch` (`bd/draft.go:35`), `readActor` (`bd/succession.go:1502`) and
  `cli.Skeleton` (`bd/skeleton.go:45`)

That is phase 10's list without `NewSignalWithRef`, which phase 10 moved onto
`core.Create`.

Two helpers on that list are reached from these packages:

- **`NewRemnantOffshoot`** (`remnant.Real.NewOffshoot`) runs
  `run(append(unparentedArgs(Successor{Kind: KindSignal}, title, body), "--deps", "discovered-from:"+remnantID)...)`
  (`bd/remnant.go:141-144`), which is a raw `bd create`.
- **`Update`** (reached from `copyNotes`, `RealRespin.CopyNotes`) runs
  `run("update", id, "--notes", …)` (`bd/bd.go:1015-1026`; `remnant/respin.go:85`).

Under a sealed floor both fail with `errSealed`; `bd/bdtest/bdtest_test.go:84` already
checks this for `bd.Update`.

`PublishAll` does not shell out itself. It calls `core.Batch` (`bd/draft.go:96`), and only
the cli Core's `Batch` reaches `runBatch` (`bd/core.go:499-522`). The other candidates the
bead names (`RemnantLanded`, `RemnantOffshootTitled`, `RenumberCheckpointsOf`,
`CarryOrdering`, `SpawnChildIfAbsent`, `SupersededBy`) are Core-only (§3.1).

## 3. Helper → Core calls → classification

### 3.1 Core-only already: 25 of the 27 helpers

"Becomes" for each of these is a direct `bd.X` call at the site with the field removed,
phase 9's and phase 10's shape. None needs a Core change.

| Helper | Reached from | Core calls | Source |
|---|---|---|---|
| `Show` | rebase `Show`; remnant `Show`; `respinOf`, `copyNotes`, `publishChartRespin` | `Show` | `bd/succession.go:1211` |
| `SpawnChildIfAbsent` | rebase `Spawn` | `List{Parent, All}`; for a chart-conflict, `OpenBlockers` (Edges) on each open sweep chart-conflict child; then `Create(childSpec)` unless an open child of the kind stands | `bd/succession.go:884-905,920-932,1248`; `childSpec` `:411-427` |
| `ListChildren` | rebase `Members`; respin `Children` | `List{Parent, All}` | `bd/bd.go:517`; `bd/succession.go:1248` |
| `Blocks` | rebase `AddBlocker`; remnant `Block` | `Edges(blocked, Down, "blocks")`, then `AddEdge(blocked, blocker, "blocks")` if absent | `bd/pivot.go:125,47-56` |
| `Unpause` | rebase `Unpause` | `RemoveLabel([id], "paused:"+cause)` | `bd/bd.go:979-981` |
| `RemnantLanded` | remnant `Landed`; `respinOf` | `Edges(rem, Down, "related")` keeping a Checkpoint, else `Edges(rem, Down, "parent-child")` keeping a Chart | `bd/remnant.go:121-126`; `kindAlong` `bd/pivot.go:208-215` |
| `OpenBlockers` | remnant `OpenBlockers` | `Edges(id, Down, "blocks")`, filtered to `Open()` | `bd/pivot.go:152-158` |
| `OpenChildBeads` | remnant `OpenChildren` | `List{Parent, All}`, filtered to `Open()` | `bd/pivot.go:414-426` |
| `OpenPivots` | remnant `OpenPivots` | `Edges(cp, Down, "blocks")`, filtered to open `kind:pivot` | `bd/pivot.go:138-147,185-191` |
| `AppendLines` | remnant `AppendLines` | git's land lock, then `Show`, then `SetField(id, Description, body, LockSer{"land"})` if a line is missing | `bd/remnant.go:64-76`; `bd/bd.go:1005-1007`; `bd/core.go:203-209` |
| `ForceCloseAll` | remnant `ForceCloseAll` | `Close(ids, reason, true)` | `bd/pivot.go:437` |
| `Close` | remnant `Close` | `Close([id], reason, false)` | `bd/succession.go:1214` |
| `RenumberCheckpointsOf` | remnant `Renumbers` | `Edges(container, Up, "caused-by")`, keeping Checkpoints | `bd/remnant.go:130-136` |
| `RemnantOffshootTitled` | remnant `FindOffshoot` | `Edges(rem, Up, "discovered-from")` keeping Signals (`SignalsFrom`), then a title match | `bd/remnant.go:148-155`; `bd/pivot.go:333-339,359-366` |
| `SuccessorOf` | `respinOf` | `Edges(id, Up, "caused-by")`, first of the kind | `bd/succession.go:557-559` |
| `SpecOf` | respin `SpecOf` | a walk of `Edges(id, Down, "caused-by")` for a Spec, Rollback or Remnant, then `Edges(via, Down, "related")` for the Checkpoint, repeated | `bd/succession.go:525-551,471-473,506-508` |
| `InitiativeOf` | respin `Initiative` | `Show(b.Parent)` when `b.Parent` is set | `bd/succession.go:565-574` |
| `SpawnSuccessorIfAbsent` | `spawnRespin` | `Edges(pred, Up, "caused-by")` (`SuccessorOf`); if absent, `Show(pred)` for the birth priority (`stampedPriority`), then `Create` with `caused-by` pred, `Parent`, labels `kind:`, `context:`, `repo:`, `drafted-by:`, `Deferred: true` and `Priority` | `bd/succession.go:580-608,609-623,394-408,365-377` |
| `Publish` → `PublishAll` | `publishRespin` | as `PublishAll`, with one closing | `bd/draft.go:74-81` |
| `PublishAll` | `publishChartRespin`, `Publish` | `List{Label: drafted-by:<creator>, Status: [deferred]}` (`Drafts`), then `Batch` of edge ops, an open op per Draft and the close ops in order, then best-effort `RemoveLabel(ids, drafted-by:<creator>)` | `bd/draft.go:64-66,85-101,113-130` |
| `SpawnChild` | respin `NewMember` | `Create(childSpec)`, unguarded | `bd/succession.go:1069-1075` |
| `SupersededBy` | respin `SupersededBy` | `Edges(old, Down, "supersedes")`, first row | `bd/remnant.go:159-165` |
| `Supersede` | respin `Supersede` | `Edges(old, Down, "supersedes")`, `Edges(old, Down, "")`, `RemoveEdge(old, new)` if another type's edge stands, then `Supersede(old, new)` | `bd/pivot.go:232-249` |
| `AddLabel` | respin `Stamp` | `AddLabels(id, label)` | `bd/bd.go:880` |
| `CarryOrdering` | respin `CarryOrder` | `Edges(pred, Up, "")`, then `AddEdge(dep, succ, type)` for each unclosed blocks or conditional-blocks dependent. A refusal that `CarrySkipReason` classifies is skipped, and any other refusal fails the carry | `bd/succession.go:754-781` |

Notes on this table:

- **`SpawnChildIfAbsent` is not plain List-then-Create for a chart-conflict.** It sets
  aside an open sweep chart-conflict that has open blockers (`setAsideBlockedSweeps`,
  `bd/succession.go:920-932`), which costs one `Edges` read per such child. rebase files a
  chart-conflict for a Chart (`rebase/rebase.go:158-162`), so it takes this branch.
- **`AppendLines` is the only helper here that runs under a Serializer**, the land lock
  (`bd/remnant.go:65`). The fake refuses a `LockSer` that is no longer live
  (`bd/bdtest/bdtest.go:974-977`). The lock itself is git's (`bd/core.go:203-209`), so a
  floor test of an exit takes the land lock for real.
- **`publishChartRespin` closes the Remnant and then its parent Chart in one batch**,
  and its doc comment says the landed Chart's own open blocker does not refuse it either
  (`remnant/respin.go:115-119,121-131`). That claim is about what `bd batch close` does,
  and no contract row checks it (§4).
- **`respinOf` builds a function-local `Seams{Landed: bd.RemnantLanded, Show: bd.Show}`**
  (`remnant/respin.go:91`). It is inside a func, so the Chart's scan rule (package-level
  initializers only) does not see it. It still reaches bd directly and can't be stubbed
  through `Real`.
- **`SpawnSuccessorIfAbsent` takes its birth priority from the Remnant** when the
  Successor names no `PrioritySource` (`bd/succession.go:613-623`); respin's Successor
  names none (`remnant/respin.go:266-274`).

### 3.2 CLI-reaching: 2 helpers

| Helper | CLI argv (source) | Becomes | Core change |
|---|---|---|---|
| `NewRemnantOffshoot` (remnant `NewOffshoot`, called at `remnant/remnant.go:319`) | `bd create --type task --labels kind:signal --no-inherit-labels --title <stripped> --description <body> --silent --deps discovered-from:<remnant>` (`bd/remnant.go:141-144`; `bd/bd.go:109-121`) | `successorSpec("", Successor{Kind: KindSignal, Title: stripTitle(title, "kind", "signal"), Description: body}, Edge{Type: "discovered-from", To: remnantID})` → `core.Create`. That is the shape `CreateLoopOffshootUnder` already uses (`bd/pivot.go:370-387`), without its Show, its Initiative parent and its `Order:` line, which the offshoot exit doesn't carry today. `successorSpec` gives the same type (task), labels (`kind:signal` alone, `bd/succession.go:365-377`), `NoInherit: true` and title as the argv, and the edge rides `Deps` (`bd/succession.go:394-408`). `createUnparented` does not fit as is, because it takes no extra edge (`bd/bd.go:140-147`). | none: `CreateSpec.Deps` already carries the edge (`bd/core.go:124-139`) |
| `Update` (from `copyNotes`, `remnant/respin.go:85`) | `bd update <new> --notes <old notes without Source: lines>` (`bd/bd.go:1015-1026`) | `bd.SetField(new, Notes, text, s)`. The cli's `SetField` renders `--<field> <value>` (`bd/core.go:472-475`), so a `Notes Field = "notes"` gives the same argv. `AppendNotes` (`bd/core.go:54-56`) does not fit. `copyNotes` sets the whole field so that a re-run is a no-op (`remnant/respin.go:77-78`), and an append would add the text again on every re-run. | **yes**: a `Notes` constant among the `Field` consts (`bd/core.go:105-115`) and a `bd.Notes` case in the fake's `applyField` (`bd/bdtest/bdtest.go:1042-1066`), which today refuses an unmodelled field. The Serializer `s` is for the write-class bead to settle. |

Notes on these changes:

- **Both become dead CLI paths.** `NewRemnantOffshoot` is the last non-test caller of
  `unparentedArgs` apart from `newSignalArgs` (`bd/bd.go:102-103`), and `newSignalArgs`
  has only test callers (`bd/bd_test.go:400,423,883`). `copyNotes` is the only non-test
  caller of `bd.Update` (grep of `bd\.Update\(` over `*.go`). Whether to delete
  `Update`, `unparentedArgs` and `newSignalArgs` is left to the Spec.
- **`CopyNotes` has a test stub** (`remnant/respinchart_test.go:49`). Its fate belongs
  to the tests research bead.

No other helper needs a new or extended Core method.

## 4. Contract-suite rows owed

The rows named are `t.Run` names in `bd/bdtest/contract.go`, listed with
`grep -nE 't\.Run\("' bd/bdtest/contract.go`.

| Helper(s) | Row owed | Why |
|---|---|---|
| `copyNotes` → `SetField(Notes)` | **"SetField Notes writes the whole notes, replacing any, and Show reads it back"** | This is a new Field (§3.2). The notes rows that exist cover only `AppendNotes` (`contract.go:261-288`). |
| `publishChartRespin` → `PublishAll` → `Batch` | **"a batch closes a child and then its open parent, and closes a bead that has an open blocker"** | The fake's batch close goes through `closeIDs` and never refuses (`bdtest.go:950-951,745-760`). Its plain `Close` refuses an open child or open blocker (`bdtest.go:687-701`). The cli renders a batch `close` line with no force flag (`core.go:511-516`). The two batch rows (`contract.go:598-624`) close a lone bead, and fail only on an unknown id. So nothing holds the fake's never-refusing batch close to what real `bd batch` does. |
| `OpenBlockers`, `OpenPivots`, `RemnantLanded`, `RenumberCheckpointsOf`, `RemnantOffshootTitled`, `SuccessorOf`, `SpecOf`, `CarryOrdering`, `setAsideBlockedSweeps` | **"an edge row carries the far bead's kind, status and title as Show reads them"** | Every one of these filters `Edges` rows on `Kind`, `Open()`/`Unclosed()` or `Title` (§3.1). The edge rows (`contract.go:208-246,626-690,706-722,723-760`) assert only `ID` and `Type`: `grep -n '\.Kind\b' contract.go` hits only the skeleton row (`:1000-1006`). The fake clones the far bead whole into the row (`bdtest.go:354-357`). |
| `RemnantLanded` (Chart arm) | **"Edges(child, Down, parent-child) reads back its parent"** | `RemnantLanded` reads a Chart's Remnant's parent through `Edges(rem, Down, "parent-child")` (`bd/remnant.go:125`). The row that exists reads only the Up direction (`contract.go:232-246`). The fake answers Down from `b.Parent` (`bdtest.go:321-325,366-372`). |
| `SpawnSuccessorIfAbsent` → `Create{Priority}` | **"a create's priority reads back through Show, and an unset one is P2"** | The fake sets `Priority = 2`, or the spec's value (`bdtest.go:622-625`). The cli renders `--priority` (`core.go:410-411`). No row creates with `Priority`: the priority rows are `SetField`/`SetFields` (`contract.go:320,330,381,388`). This helper is shared with phases already landed, so the row would serve them too. |
| `NewRemnantOffshoot` → `Create{Deps: discovered-from}` | none new | "create with deps lays its typed edges", including discovered-from (`contract.go:723-760`). |
| `SpawnChildIfAbsent`, `SpawnChild`, `ListChildren`, `OpenChildBeads` | none new | "children equal list --parent --all" (`:191`). |
| `Blocks` | none new | "edges list both directions with their type" (`:208`); "a same-type edge re-add succeeds and Edges still reads one row" (`:691`). |
| `Unpause`, `AddLabel` | none new | "labels add and remove" (`:566`). |
| `AppendLines` | none new | "SetField Description writes the whole body and Show reads it back" (`:341`). |
| `ForceCloseAll`, `Close` | none new | "a forced close closes an open bead that has an open blocker or an open child" (`:950`); "a plain close of a blocked bead is refused but supersede is not" (`:914`); "a second close of a closed bead leaves the first reason, plain and forced" (`:290`). |
| `Supersede`, `SupersededBy` | none new | The "supersede lays a supersedes edge …" family (`:626-690`). |
| `CarryOrdering` | none new beyond the edge-row row | "a conditional-blocks edge reads back as conditional-blocks, not blocks" (`:706`); "AddEdge refuses a cycle, a type clash and an ancestor/descendant blocking edge with bd's text" (`:859`). |
| `PublishAll`'s Draft read | none new | "list default status set is every non-closed status", which includes `Status: [deferred]` (`:56-80`); "list filters by an exact label" (`:140`); "batch applies all its ops" (`:598`). |
| `Show`, `InitiativeOf` | none new | "show reads a created bead", "show of an unknown id is not found" (`:42,50`). |

## 5. Counts

All counts are at `0bf6cdaa`:

- **bd fields:** rebase 5, remnant 12 plus the `HasRespin` closure, RealRespin 13 of its own
  (§1.1). Together with the direct calls of §1.2 they reach **27 distinct bd helpers**.
- **25 are Core-only:** each is a remove-the-field change to a direct `bd.X` call, with no
  Core change.
- **2 are CLI-reaching:** `NewRemnantOffshoot` becomes a `successorSpec` + `core.Create`
  with no Core change. `Update` (from `copyNotes`) becomes `SetField(Notes)`, which needs
  **one new Field** in the Core and the fake.
- **Contract rows owed:** 5 (Notes read-back, batch close of a child then its parent and
  of a blocked bead, edge-row far-bead fields, `Edges(child, Down, parent-child)`, create
  priority read-back). Of the bead's candidates, only `NewRemnantOffshoot` still runs the
  CLI. `RemnantLanded`, `RemnantOffshootTitled`, `RenumberCheckpointsOf`, `CarryOrdering`,
  `PublishAll`, `SpawnChildIfAbsent` and `SupersededBy` are Core-only.

## Open questions / gaps

- **What real `bd batch close` does** with a blocked bead, or with a parent whose last
  open child closes earlier in the same batch. I read only the claim in the comment at
  `remnant/respin.go:117-119`. The owed row settles it on the real-bd leg, and if bd
  refuses, the fake's batch close must refuse too.
- **Write classes** for `copyNotes`'s new `SetField(Notes)` (a write to a respin member,
  not the caller's own bead), `AppendLines`' land lock, `Blocks` and `Supersede` on other
  beads, and `PublishAll`'s close of the landed Chart. These belong to the sibling beads
  "Which rebase and remnant writes are a single commutative or guarded call…" and "What
  write class does each rebase and remnant write to a bead other than its own take?".
- **`respinOf`'s function-local `Seams` literal** (`remnant/respin.go:91`) reaches bd
  directly and can't be stubbed through `Real`. The scan rule doesn't cover it. Whether
  it becomes plain `bd.RemnantLanded`/`bd.Show` calls is for the Spec.
- **Deleting the dead CLI helpers** `Update`, `unparentedArgs` and `newSignalArgs` once
  §3.2 lands, along with their tests (`bd/bd_test.go:400,423,883`;
  `bd/succession_test.go:1107-1120`; `bd/bdtest/bdtest_test.go:84`). I did not check
  whether the root `bdscan_test.go` sanctioned set names any of them.
- **The tui and root callers** (§1.3) are listed but not traced past the struct they read.
  Their tests belong to the tests research bead.
- **Argv not probed.** I read every CLI argv here from source. None was captured under a
  sealed-CLI probe, and I did not run the real-bd contract leg.
