# bd helpers the session package reaches: which still run the CLI, and the Core call each becomes

Status: Research (input to the Spec of Chart "session reaches bd only through bd.Core, its tests seeding a bdtest graph", mc-5bg93.39)
Date: 2026-11-29
Bead: mc-5bg93.39.2

## Purpose

This doc lists every bd function the session package's non-test files reach
(`apps/mugicrew/session/*.go`): the `name = bd.X` re-export vars, the `deleteDrafts`
closure in `tmux.go`, and the direct `bd.X` calls that bind no var. For each it records
whether it already reaches bd only through `bd.Core`, is a thin wrap over a Core method
that exists, or is CLI-only, and which Core method (or `…Under` form) serves it. It also
checks that `ClearMetadata`'s only caller is session, so it and `SetMetadata` can drop,
and lists the contract-suite rows owed. The shape follows
`docs/research/bd-helpers-root-cli-paths-and-core-wrappers.md`.

Method: I read the code at `c287e1b5` on `effort/mc-5bg93.39.2`, which is the tip of
`chart/mc-5bg93.39` (`git rev-parse --short HEAD` and
`git rev-parse --short chart/mc-5bg93.39` both print `c287e1b5`). bd is
`bd version 1.3.0 (dev)`. Paths are relative to `apps/mugicrew/`. A path counts as CLI
when it reaches one of the `run`/`runIn`/`runOnce`/`runBatchOnce`/`sqlRows` call sites
listed in §2. I ran no sealed-CLI probe test and no real-bd leg.

Out of scope by the Chart's ruling (Notes, "Settled with the human at charting", Survey
mc-5bg93.39.1): bd types and reason constants (`bd.Bead`, `bd.Paused*`, `bd.*Reason`).
They are listed in §1.2 and not classified.

## 1. The bd functions session reaches

### 1.1 Re-export vars: 27 in 5 files

Counted from the five `var (…)` blocks (each read in full) and cross-checked with
`grep -nE '\bbd\.[A-Z][A-Za-z]*' session/*.go | grep -v _test`:

| File | Count | Vars |
|---|---|---|
| `backstop.go:417-428` | 9 | `notBuiltNote = bd.NotBuiltNote`, `behindReport = bd.BehindMainlineReport`, `conflictKids = bd.ChildrenOfKind`, `addBlocker = bd.Blocks`, `pauseBead = bd.Pause`, `commentBead = bd.AddComment`, `fileStranded = bd.SpawnOffshootSignalTitledIfAbsent`, `closeBead = bd.Close`, `reopenBead = bd.Reopen` |
| `hitlrun.go:60-66` | 7 | `publish = bd.Publish`, `showBead = bd.Show`, `successorOf = bd.SuccessorOf`, `listDrafts = bd.Drafts`, `releaseClaim = bd.Unclaim`, `updateBead = bd.Update`, `tieDrafts = bd.TieDrafts` |
| `raisepublish.go:16-22` | 7 | `specOf = bd.SpecOf`, `childrenOfKind = bd.ChildrenOfKind`, `gateEdges = bd.GateEdges`, `hasEdge = bd.HasEdge`, `commentsOf = bd.Comments`, `addComment = bd.AddComment`, `clearMetadata = bd.ClearMetadata` |
| `stranded.go:68,69,72` | 3 | `remnantOf = bd.RemnantOf`, `appendLines = bd.AppendLines`, `landingsOf = bd.LandingsOf` |
| `integrate.go:26` | 1 | `unpause = bd.Unpause` |

That is the Chart Notes' 27. The 27 vars bind 25 distinct functions: `ChildrenOfKind`
(`conflictKids`, `childrenOfKind`) and `AddComment` (`commentBead`, `addComment`) are
bound twice. `backstop.go:434` also binds a closure seam over a bd call,
`setDescription = func(id, body string) error { return bd.Update(id, []string{"--description", body}) }`;
it is not a `name = bd.X` line, so it is counted in §1.2 with the `deleteDrafts`
closure.

The vars are package-wide: `showBead` (hitlrun.go) is called from `backstop.go`,
`integrate.go`, `session.go` and `stranded.go`; `unpause` (integrate.go) from
`backstop.go`; `clearMetadata` (raisepublish.go) only from `tmux.go:695` (§1.3).

### 1.2 Closure seams and direct `bd.X` calls behind no re-export var

`grep -nE '\bbd\.[A-Z][A-Za-z]*' session/*.go | grep -v _test | grep -oE 'bd\.[A-Z][A-Za-z]*' | sort | uniq -c`
prints 49 identifiers. Less the 25 functions of §1.1, the rest are:

| Site | bd function | Reaches bd? |
|---|---|---|
| `tmux.go:678-680` | `bd.DeleteDrafts(creator, bd.UnderClaim(creator))` in the `deleteDrafts` closure | yes: `Drafts` (`core.List`), `core.Delete(ids, s)`, then git branch deletes (`bd/draft.go:151-162`, `:186-207`) |
| `backstop.go:434` | `bd.Update(id, ["--description", body])` in the `setDescription` closure | yes, CLI (§2) |
| `tmux.go:679` | `bd.UnderClaim` | no: builds a `ClaimSer` (`bd/core.go:185`) |
| `backstop.go:113,305`, `integrate.go:113` | `bd.PausedBy` | no: a label test on a bead in hand (`bd/bd.go:815`) |
| `integrate.go:141,148` | `bd.ContextOf` | no: a label scan (`bd/succession.go:456-463`) |
| `hitlrun.go:191` | `bd.HasBodyLine` | no: a string test (`bd/bd.go:1388-1390`) |
| `hitlrun.go:192` | `bd.AppendBodyLine` | no: a string join (`bd/bd.go:1327-1329`) |
| `raisepublish.go:77` | `bd.IDs` (twice) | no: maps beads to ids (`bd/succession.go:293-299`) |
| `stranded.go:94,163` | `bd.CarriedByReason` | no: builds a reason string (`bd/succession.go:192`) |

So of the Chart's "~20 direct bd.X calls", there are 14 call sites of 9 functions; two
reach bd (`DeleteDrafts`, `Update`), both inside a closure seam, and the other 12 are
pure. Every other identifier is a type (`Bead`, `BranchOutcome`, `Closing`, `Comment`,
`Edge`) or a reason/cause constant (`PausedNotBuilt`, `PausedBehindMainline`,
`PausedIntegrateConflict`, `ChartedReason`, `SpeccedReason`, `InitiativeReason`,
`PushedBackReason`, `DefoggedReason`, `SeededReason`, `ObsoleteReason`), out of scope.

Session holds no `bd.Core` reference and calls no `bd.Use` in its non-test files (no
`bd.Core` or `bd.Use` in the identifier count above).

### 1.3 Call sites of each var and closure

| Var | Sites |
|---|---|
| `showBead` | `backstop.go:165,231,367,374,384`, `hitlrun.go:118,172,214,227,487,515`, `integrate.go:144`, `session.go:69,96`, `stranded.go:117` |
| `notBuiltNote`, `behindReport` | `backstop.go:335`, `backstop.go:247` |
| `conflictKids` | `backstop.go:270` |
| `addBlocker` | `backstop.go:290` |
| `pauseBead` | `backstop.go:319,338,348` |
| `commentBead` | `backstop.go:137` |
| `fileStranded` | `stranded.go:156` |
| `closeBead` | `backstop.go:182`, `stranded.go:105,163` |
| `reopenBead` | `backstop.go:293,320,338,385` (`:385` is `reopenIfClosed`, called from `backstop.go:153,200,348`, `stranded.go:102,160`) |
| `setDescription` | `backstop.go:195` (the re-pin of a Description's pinned tip) |
| `unpause` | `backstop.go:116,308`, `integrate.go:114` |
| `publish` | `hitlrun.go:90` |
| `successorOf` | `hitlrun.go:158,231` |
| `listDrafts` | `hitlrun.go:179`, `raisepublish.go:36` |
| `releaseClaim` | `hitlrun.go:222` |
| `updateBead` | `hitlrun.go:192` (`--notes <whole notes + line>` on the Survey `s`), `hitlrun.go:196` (`--remove-label chart:defogged` on the Chart) |
| `tieDrafts` | `hitlrun.go:127` |
| `specOf`, `childrenOfKind` | `raisepublish.go:131`, handed as values with `showBead` to `luffy.NewHostReads` for `luffy.CheckHost` (`recheckHost`) |
| `gateEdges` | `raisepublish.go:71` |
| `hasEdge` | `raisepublish.go:81,117` |
| `commentsOf`, `addComment` | `raisepublish.go:144`, `raisepublish.go:151` |
| `clearMetadata` | `tmux.go:695` (`DropDraftsWith`, after `deleteDrafts`) |
| `remnantOf`, `appendLines`, `landingsOf` | `stranded.go:84`, `stranded.go:99`, `stranded.go:126` |
| `deleteDrafts` | `tmux.go:693` |

## 2. Where the bd package still runs the CLI

The seal: `runIn` returns `errSealed` while a non-cli Core is installed
(`bd/bd.go:30-33`, `bd/core.go:236-250`); `run` goes through it (`bd/bd.go:25`);
`runBatchOnce` checks the seal itself (`bd/draft.go:47-50`), and its one caller is
`cli.Batch` (`bd/core.go:517`), the Core's own real leg.

An awk pass over `bd/*.go` (non-test, `core.go` excluded) mapped each
`run(`/`runIn(`/`runOnce(`/`runBatchOnce(`/`sqlRows(` hit to its enclosing func. The
functions still shelling out, outside the `cli` Core itself:

- creates: `NewSignalWithRef` (`bd/bd.go:193`), `NewRemnantOffshoot` (`bd/remnant.go:143`)
- writes: `RemoveLabel` (`bd/bd.go:730-733`), `Reopen` (`bd/bd.go:976-979`), `Update`
  (`bd/bd.go:1018-1029`)
- reads: `LegacyTaskBeads` when its `dir` is not `""` (`bd/legacytask.go:24`)
- plumbing: `init` (`bd/bd.go:74`), `readGraphRoot` (`:89`), `readActor`
  (`bd/succession.go:1510`), `GraphDir` (`bd/where.go:28`), and `cli.Skeleton`
  (`bd/skeleton.go:45`)

Phase 7 moved `NewOffshoot`, `NewLatch`, `NewErrand`, `EditChartBody`, `FinishChart`,
`RelabelLegacyTasks`, `ReworkApproval` and `InProgressAssignedTo` off this list (compare
the root doc's §2; none of them appears in today's awk output).

No bd function calls `RemoveLabel(`, `Reopen(` or `Update(` (the package-level ones):
`grep -nE '[^.a-zA-Z](RemoveLabel|Reopen|Update|NewSignalWithRef|NewRemnantOffshoot|LegacyTaskBeads)\(' bd/*.go | grep -v _test`
prints only their definitions, the Core interface lines (`bd/core.go:43,47`), the `cli`
methods (`:421,448`) and `LegacyTaskBeads`' own callers (`bd/legacytask.go:41,66`). So a
helper outside the list reaches the CLI only through the Core.

Session reaches two of the still-CLI functions: `Reopen` (behind `reopenBead`) and
`Update` (behind `updateBead` and the `setDescription` closure). It reaches none of
`RemoveLabel`, `NewSignalWithRef`, `NewRemnantOffshoot`, `LegacyTaskBeads` or the
plumbing.

## 3. Function → Core calls → classification

"Core" means the function reaches bd only through `bd.Core` (`bd/core.go:24-60`).

### 3.1 Core-only already: 25 of the 27 vars, and the `deleteDrafts` closure

All eleven of the Signal's CLI-only candidates are here: none of them reaches the CLI.

| Session var | bd helper | Core calls | Source |
|---|---|---|---|
| `showBead` | `Show` | `Show` | `bd/succession.go:1219` |
| `notBuiltNote` | `NotBuiltNote` | `Comments`, then a Go scan for the newest `Not built:` | `bd/bd.go:886-892`, `:923` |
| `behindReport` | `BehindMainlineReport` | `Comments`, then `behindMainlineReportFrom` | `bd/bd.go:896-902`, `:949-960` |
| `conflictKids`, `childrenOfKind` | `ChildrenOfKind` | `List{Parent, All}` (`childBeads`), then a kind filter | `bd/succession.go:1030-1036`, `:1256` |
| `landingsOf` | `LandingsOf` → `ChildrenOfKind(id, landing)` | as above | `bd/succession.go:1561` |
| `addBlocker` | `Blocks` → `addEdgeIfAbsent` | `Edges(blocked, Down, "blocks")`, then `AddEdge` | `bd/pivot.go:125`, `:47-56` |
| `pauseBead` | `Pause` | `AddLabels(id, paused:<cause>)` | `bd/bd.go:877` |
| `commentBead`, `addComment` | `AddComment` | `AddComment` | `bd/bd.go:926` |
| `commentsOf` | `Comments` | `Comments` | `bd/bd.go:923` |
| `fileStranded` | `SpawnOffshootSignalTitledIfAbsent` → `SpawnOffshootSignalTitledUnder(…, nil)` | `Edges(origin, Up, "discovered-from")`; if no Signal of that title, `CreateLoopOffshootUnder`: `Show(cause)`, `OffshootPlacement` (reads through `Show`), `Create(successorSpec(…, {discovered-from, cause}))` with a nil Serializer | `bd/pivot.go:392-411`, `:370-385`; `bd/offshootplace.go:17-46` |
| `closeBead` | `Close` | `Close([id], reason, false)` | `bd/succession.go:1222` |
| `unpause` | `Unpause` | `RemoveLabel([id], paused:<cause>)` | `bd/bd.go:982-984` |
| `publish` | `Publish` → `PublishAll` | `Drafts` (`List{Label: drafted-by:<c>, Status: deferred}`), one `Batch` of edge, open and close ops, then a best-effort `RemoveLabel(ids, drafted-by:<c>)` | `bd/draft.go:64-66`, `:74-101` |
| `successorOf` | `SuccessorOf` → `kindAlong(id, Up, "caused-by", want)` | `Edges` | `bd/succession.go:557-559`; `bd/pivot.go:208-215` |
| `listDrafts` | `Drafts` | `List{Label, Status: deferred}` | `bd/draft.go:64-66` |
| `releaseClaim` | `Unclaim` | `Unclaim(id, Mine())` | `bd/succession.go:1558` |
| `tieDrafts` | `TieDrafts` | `Drafts`, then per Draft of the kinds `DiscoveredFrom` → `addEdgeIfAbsent`: `Edges`, maybe `AddEdge` | `bd/draft.go:241-255`; `bd/pivot.go:132` |
| `specOf` | `SpecOf` → `specOf(id, CausedBy, RollbackTarget)` | `Edges` only: `CausedBy` and `RollbackTarget` are both `kindAlong` | `bd/succession.go:525-551`, `:471-473`, `:506-508` |
| `gateEdges` | `GateEdges` | `HasEdge` per edge: `Edges(from, Down, typ)` | `bd/pivot.go:99-121`, `:61-64` |
| `hasEdge` | `HasEdge` | `Edges` | `bd/pivot.go:61-64` |
| `clearMetadata` | `ClearMetadata` → `ClearMetadataUnder(…, nil)` | `Show`, then `UnsetMetadata(id, key, nil)` if the key is set | `bd/succession.go:688`, `:692-701` |
| `remnantOf` | `RemnantOf` | `Edges(container, Up, "related")`, then `Edges(container, Up, "parent-child")` | `bd/remnant.go:13-25` |
| `appendLines` | `AppendLines` | under `WithLandLock`: `Show`, then `SetDescription(id, body, land)` → `SetField(Description)` | `bd/remnant.go:64-77`; `bd/bd.go:1008-1010`; `bd/core.go:198-205` |
| (closure) `deleteDrafts` | `DeleteDrafts(creator, UnderClaim(creator))` | `Drafts`, `Delete(ids, s)`; then git, not bd | `bd/draft.go:151-162` |

Three of these run no CLI but fail on a bdtest fake as bound today:

- `clearMetadata` hands `UnsetMetadata` a nil Serializer; the fake's `serialized` fails
  the test and refuses on `nil` (`bd/bdtest/bdtest.go:941-964`, `:1051-1059`). It runs
  only when the creator's Drafts had a `luffy.RaiseMergesMeta` key, and on every
  `DropDraftsWith` after a clean `deleteDrafts` (`tmux.go:693-696`).
- `fileStranded` creates with a nil Serializer, which the fake accepts as a plain single
  insert (`bdtest.go:554-563`); it passes, but its guard read (`Edges`) and the create
  are an unserialized read-then-create, for which the Under form exists (§5).
- `deleteDrafts` passes `UnderClaim(creator)`, which the fake checks: the creator must be
  `in_progress` and assigned to the fake's actor (`bdtest.go:945-948`). A test that
  drops a session whose bead is not claimed fails there. That is a write-class fact,
  not a CLI path.

### 3.2 CLI-reaching: `reopenBead`, `updateBead` and the `setDescription` closure

| Session site | CLI argv (source) | Becomes | Rows |
|---|---|---|---|
| `reopenBead` (`backstop.go:293,320,338,385`) | `bd reopen <id>` (`bd/bd.go:976-979`) | `core.Reopen(id, s)`: the same argv (`bd/core.go:448-451`). No exported bd helper reaches `core.Reopen` today (grep of `core\.Reopen` over `bd/*.go` non-test prints nothing), so bd gains a thin wrapper (for instance a `Reopen(id, s Serializer)` or `ReopenUnder`), not a Core method. The Core types `Reopen` as a read-then-write that takes a Serializer (`bd/core.go:19`, `:47`) and the fake refuses nil (`bdtest.go:1093-1101`), so each of the four sites names one. | "a read-then-write under a held claim sets a field, reopens and deletes" (`bd/bdtest/contract.go:280-309`), which reopens a closed bead under another bead's claim. |
| `setDescription` (`backstop.go:195`) | `bd update <id> --description <body>` (`backstop.go:434`; `bd/bd.go:1018-1029`) | `bd.SetDescription(id, body, s)` → `core.SetField(id, Description, body, s)`, whose cli leg is the same argv (`bd/bd.go:1008-1010`; `bd/core.go:468-471`). Its body is `repin(cur.Description, tip)` of a `showBead` read at `backstop.go:165`, so it is a read-then-write and needs a Serializer the fake accepts (`bdtest.go:968-977`). | "SetField Description writes the whole body and Show reads it back" (`contract.go:311`). |
| `updateBead` `--notes` (`hitlrun.go:192`) | `bd update <survey> --notes <AppendBodyLine(s.Notes, line)>`: a whole-notes write of the in-hand notes plus one line, guarded by `HasBodyLine` (`hitlrun.go:190-194`) | `bd.AppendNotes(s.ID, line)` → `core.AppendNotes`, `bd update <id> --append-notes <line>` (`bd/bd.go:929`; `bd/core.go:463-466`): "a single commutative store call, so no Serializer" (`bd/core.go:50-52`). The `HasBodyLine` guard stays, so a rerun appends once. The Core has no Notes whole-field (`Field` is description, metadata, parent, title, priority: `bd/core.go:103-112`), so the alternative of keeping a whole-notes write has no Core form. The two differ in whitespace: `AppendBodyLine` writes `<notes>\n<line>\n` (`bd/bd.go:1327-1329`), the fake's `AppendNotes` writes `line` on empty notes and `<notes>\n<line>` otherwise (`bdtest.go:777-792`); `HasBodyLine` matches either (`bd/bd.go:1388-1390`). | "AppendNotes onto empty notes writes the line", "a second AppendNotes reads back as two lines in order" (`contract.go:231,241`). |
| `updateBead` `--remove-label chart:defogged` (`hitlrun.go:196`) | `bd update <chart> --remove-label chart:defogged` | `core.RemoveLabel([]string{chart.ID}, contract.LabelDefogged)`, `bd label remove <chart> chart:defogged` (`bd/core.go:421-424`), the same call `ReworkApproval` makes for the same label (`bd/rework.go:146`). A commutative label remove, no Serializer (`bd/core.go:43`). bd needs an exported helper over it: the package-level `RemoveLabel(id, label)` is itself still CLI (`bd/bd.go:730-733`) and has no caller (§2; `grep -rnE '\bbd\.RemoveLabel\(' --include='*.go' .` outside `bd/` prints nothing), so it can be rewritten onto `core.RemoveLabel` in place. | "labels add and remove" (`contract.go:536`). |

With these, `updateBead`'s two uses split into two different helpers, and `bd.Update`
loses its session callers. It keeps one caller outside bd,
`remnant/respin.go:85` (`bd.Update(new, ["--notes", …])`), which is not session's.

No new Core method is needed for session.

## 4. Contract-suite rows owed

| Helper | Row owed | Why |
|---|---|---|
| `remnantOf` | "Edges(parent, Up, \"parent-child\") lists the parent's children" | `RemnantOf`'s Chart arm finds a Chart's Remnant only through that read (`bd/remnant.go:14-21`). The fake answers it from `Parent` (`bdtest.go:296-300`, `:323`), but no contract row reads a parent-child edge through `Edges`: the Edges row lays only blocks and related (`contract.go:194-216`), and the parent-child mentions are an `AddEdge` refusal exception and a Skeleton row (`contract.go:874-875`, `:937`). bd's own `bd/remnant_chart_test.go:42` checks `RemnantOf` for a Chart container, but on whatever Core that test installs, not on both legs. |
| `updateBead` `--notes` → `AppendNotes` | none new, unless the Spec wants real bd's whitespace pinned | The AppendNotes rows cover empty and non-empty notes (`contract.go:231-262`). |
| `reopenBead`, `setDescription`, `updateBead` `--remove-label` | none new | covered (§3.2). |
| `clearMetadata` (as `ClearMetadataUnder`) | none new | "UnsetMetadata removes only that key" (`contract.go:384`). |
| `publish`, `tieDrafts`, `deleteDrafts`, the rest of §3.1 | none new | `Batch` (`contract.go:568,586`), `Edges` (`:194`), `List` by label and status (`:94,126`, `:74-77`), the held-claim `Delete` (`:280`), labels (`:536`) and comments (`:218`) are covered. |

## 5. `ClearMetadata`, `SetMetadata` and the other old unserialized names

`ClearMetadata`'s only caller in the repo is session:
`grep -rnE '\bbd\.(ClearMetadata|SetMetadata)\b|[^.A-Za-z](ClearMetadata|SetMetadata)\(' --include='*.go' .`
over the whole of `apps/mugicrew` (tests included) prints three lines: the
`clearMetadata = bd.ClearMetadata` bind (`session/raisepublish.go:22`) and the two
definitions (`bd/succession.go:671,688`). The bind's only call is `tmux.go:695`.
`SetMetadata` has no caller at all. So once `tmux.go:695` calls
`bd.ClearMetadataUnder(b.ID, luffy.RaiseMergesMeta, s)`, both old names can drop,
leaving `SetMetadataUnder` and `ClearMetadataUnder` (`bd/succession.go:675,692`). What
`s` is there is the write-class question; `deleteDrafts`, the call just before it, already
runs `UnderClaim(b.ID)` (`tmux.go:679`).

Other old names session binds that have an Under form:

| Session site | Old name | Under form | On a fake today |
|---|---|---|---|
| `fileStranded = bd.SpawnOffshootSignalTitledIfAbsent` (`backstop.go:426`, called `stranded.go:156`) | `SpawnOffshootSignalTitledIfAbsent` | `SpawnOffshootSignalTitledUnder(origin, title, body, s)` (`bd/pivot.go:399`) | passes: a nil Serializer on `Create` is a plain insert (`bdtest.go:560-564`) |
| `clearMetadata = bd.ClearMetadata` (`raisepublish.go:22`, called `tmux.go:695`) | `ClearMetadata` | `ClearMetadataUnder(id, key, s)` (`bd/succession.go:692`) | fails: `UnsetMetadata` with a nil Serializer (`bdtest.go:1051-1059`) |

Unserialized read-then-writes session reaches with no Serializer parameter today:
`reopenBead` (every site reads `showBead` first, e.g. `reopenIfClosed`,
`backstop.go:383-387`), the `setDescription` re-pin (`backstop.go:165-195`), and
`addBlocker` (`Blocks` reads `Edges` then adds). `AppendLines` serializes itself under the
land lock (`bd/remnant.go:61-77`). Which class each session write takes is the Chart's
first open question (ADR 0459,
`docs/adr/0459-mugicrew-root-read-then-write-sites-are-ruled-per-site-and-a-session-s-claim-covers-only-its-own-bead-and-drafts.md`,
and its siblings), not this doc's.

## 6. Counts

All at `c287e1b5`:

- 27 `name = bd.X` vars in 5 non-test files (backstop.go 9, hitlrun.go 7,
  raisepublish.go 7, stranded.go 3, integrate.go 1), binding 25 distinct bd functions;
  plus 2 closure seams (`deleteDrafts`, `setDescription`).
- 25 of the 27 vars, and `deleteDrafts`, are Core-only already, all eleven named
  candidates among them. 2 vars (`reopenBead`, `updateBead`) and the `setDescription`
  closure reach the CLI, through `bd.Reopen` and `bd.Update`; each is a thin wrap over a
  Core method that exists (`Reopen`, `SetField`, `AppendNotes`, `RemoveLabel`).
- 14 direct `bd.X` call sites of 9 functions: 2 reach bd (inside the two closures), 12
  are pure.
- bd changes for session: a thin exported wrapper over `core.Reopen` with a Serializer;
  `RemoveLabel` rewritten onto `core.RemoveLabel` (or a new helper beside it); the old
  `SetMetadata` and `ClearMetadata` dropped. No new Core method.
- 1 contract row owed (§4); 2 old names with an Under form (§5).

## Open questions / gaps

- **Write class of each session write** (`reopenBead`'s four sites, the `setDescription`
  re-pin, `clearMetadata` after a drop, `fileStranded`, `addBlocker`): the Chart's first
  open question; this doc names the sites only.
- **The `--notes` rewrite as `AppendNotes`** (§3.2) changes the stored whitespace of the
  Survey's notes. Real bd's `--append-notes` separator is not pinned by any source I read;
  the fake's is (`bdtest.go:777-792`). Whether any reader of a Survey's notes depends on
  the trailing newline I did not trace.
- **Reopen's wrapper name** (`Reopen(id, s)` changing the existing signature, or a new
  `ReopenUnder`): `bd.Reopen` has no caller outside session
  (`grep -rnE '\bbd\.Reopen\(' --include='*.go' .` prints none; session binds it as a value
  at `backstop.go:428`), so either is local; the Spec picks.
- **`specOf`, `childrenOfKind` and `showBead` cross into luffy as values**
  (`raisepublish.go:131`): `luffy.NewHostReads` takes bd read functions, so deleting the
  vars means passing `bd.SpecOf`, `bd.ChildrenOfKind` and `bd.Show` there directly (all
  Core-only, §3.1). I did not read luffy's side of that seam.
- **Other packages' functions session calls** (`route.Route`, `luffy.HostLanded`,
  `remnant.KeptLiner`, `git.*`, `eventlog`, `nami`, `registry`, `contexts`) may reach bd
  inside those packages. A grep of `luffy route remnant nami registry contexts eventlog`
  for the still-CLI `bd.Update`/`bd.Reopen`/`bd.RemoveLabel`/`bd.NewSignalWithRef`/`bd.NewRemnantOffshoot`
  prints only `remnant/respin.go:85`, which session does not call; I did not trace their
  Core-only paths further.
- **Argv not probed.** Every CLI argv here is read from source, not captured under a
  sealed-CLI probe, and the real-bd contract leg was not run.
