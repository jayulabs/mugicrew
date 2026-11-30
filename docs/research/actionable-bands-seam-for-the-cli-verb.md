# The seam for sharing the tabs' Actionable bands and Merge Requests rows with `mugicrew actionable`

Status: Research (input to the Spec of the Chart "A CLI verb prints the beads waiting on the human that the Ideate, Defog and Execute tabs show", mc-gufqi.9)
Date: 2026-11-29
Bead: mc-gufqi.9.2

## Purpose

The Chart settled that `mugicrew actionable` reaches its rows through the same
band functions the Ideate, Defog and Execute tabs use. Those functions are
private methods on `graphData` in package `tui`, over a snapshot the bubbletea
Model builds. This doc reads that code and answers five things: where the seam
goes; which reads the verb needs and what they cost; what the mode stamp writes
and what the rows look like without it; which rows differ because the launch
holds live in the TUI process; and what else in the band builders reads state
that is not in the snapshot.

Paths are relative to `apps/mugicrew/`, at commit `f7be33b8` (the tip of
`chart/mc-gufqi.9` when this was written). Package `launch` and the launch lock
are **not on this branch**: they are on `checkpoint/mc-gufqi.8` (tip `ec64e5a8`),
which has not landed; citations into it are marked `[cp8]`. Sections 1, 3, 4, 5
and 6 are findings from the code. Sections 2 and 7 contain a **proposal**; each
proposed item is marked.

**Answer in short.**

- **Seam: an exported function in package `tui`**, in a new file, that reads
  the snapshot, builds a `graphData` literal and calls `ideaBands`,
  `defogBands`, `actionBands` and `mrRows` as they are. Nothing moves and no
  existing test changes. A new package would have to take `graphData` itself.
- **Reads: three `bd` calls** (open set, skeleton, default set by id), at most
  one more for missing ancestors and one more for the actor; plus one tmux
  `list-sessions` and config-file reads. About 1.1 s on this Workspace.
- **`bd ready` and `loop.Orphans` are not needed.** No band builder reads the
  frontier, and the only path to the orphan reading is closed to an open bead.
- **The mode stamp is process-local** and safe to call. Without it, Approvals
  read HITL whenever auto-approve is on or the land strategy is gitlab.
- **The launch holds cost the verb one misreading**: a strandable HITL bead
  between its claim and its tmux session reads `session gone`. The launch lock
  `[cp8]` covers exactly that window, but has no non-blocking probe today.

## 1. What the band code is today

### 1.1 The four entry points

| Entry point | Where | Returns |
|---|---|---|
| `ideaBands` | `tui/ideatab.go:612-682` | `wait, dead, front, paused []ideaRow` |
| `defogBands` | `tui/defogtab.go:271-319` | `wait, dead, front, paused []dRow` |
| `actionBands` | `tui/exectab.go:286-351` | `wait, dead, front, paused []eRow` |
| `mrRows(cont)` | `tui/exectab.go:461-478` | `rows []eRow, shown bool` |

Each tab's Actionable section is the four bands concatenated in that order:
`ideaAct` (`tui/ideatab.go:685-688`), `defogAct` (`tui/defogtab.go:265-268`),
`actionable` (`tui/exectab.go:280-283`). The Merge Requests section calls
`mrRows(contract.KindChart)` on Defog (`tui/defogtab.go:394`) and
`mrRows(contract.KindCheckpoint)` on Execute (`tui/exectab.go:651`).

The tabs reach them through `gateData()`, which copies the Model's live fields
into a `graphData` on every call (`tui/shell.go:151-156`); `tabAt` hands that
copy to each tab (`tui/shell.go:116-127`).

The bands are not a function of folds: `ideaBands` says so
(`tui/ideatab.go:610`), and the fold set `flip` is a parameter of the section
builders (`defogActionable`, `tui/defogtab.go:350`; `ideaActionable`,
`tui/ideatab.go:691`), never of the band functions.

### 1.2 Their closure

Everything the four entry points call, directly or through a callee:

| Code | Where | Reads |
|---|---|---|
| `band` | `tui/rows.go:729-750` | `leafState`, `bd.Paused`, `rowCmp` |
| `leafState` | `tui/defogtab.go:156-185` | `sessions`, `launching`, `launched`; `done`, `humanWait`, `bd.AwaitingUndraft`, `gone`, `blocked`, `bd.Paused`, `inheritedPause` |
| `gone`, `goneBy` | `tui/defogtab.go:144-152` | `sessions`, `isHeld`; `isHITL`, `bd.ClaimedElsewhere`, `restsClaimed` |
| `isHeld` | `tui/ideatab.go:1317` | `launching`, `launched` |
| `humanWait` | `tui/graphview.go:217-225` | a `session.Info` only |
| `done` | `tui/graphview.go:252-254` | `sessions`, the bead's `Status` |
| `blocked`, `heldBy`, `openBlockers` | `tui/graphview.go:124-162` | `beads` (through `beadIndex`, `beadByID`) |
| `inheritedPause` | `tui/graphview.go:883-886` | `beads` through `beadByID`, into `bd.PausedAncestor` (`bd/bd.go:794-808`) |
| `ownPausedReady` | `tui/defogtab.go:260-262` | `blocked`, `running`, `sessions` |
| `running`, `isLive` | `tui/graphview.go:521-523`, `:498-503` | `launching`, `launched`, `sessions`; `lookOf`, `liveOf` |
| `lookOf`, `waitLook` | `tui/graphview.go:229-243` | `sessions`, and the package vars `sessionLooks`, `waitLooks`, `doneLook` |
| `liveOf` | `tui/graphview.go:174-185` | `live`, `orphans`, `loop.IsActiveAFKEffort` |
| `rowCmp`, `effectivePriority`, `effectivePriorityAncestor` | `tui/graph.go:219-228`, `tui/rows.go:95-97`, `:122-128` | `beads`, `ancestors` |
| `homeDead`, `homePaused` | `tui/defogtab.go:323-346` | `beads`, `leafState`, `ownPausedReady`, `homeTab` |
| `homeTab` | `tui/recents.go:172-193` | the bead's kind, its parent's kind, the constants `tabIdeate`, `tabDefog`, `tabExecute` (`tui/shell.go:42-44`) |
| `defogCharts`, `chartKids` | `tui/defogtab.go:190-232` | `beads`, `isHITL`, `rowCmp` |
| `execListed`, `execLive`, `cpKids`, `waiters` | `tui/exectab.go:194-275` | `beads`, `idx`, `rowCmp` |
| `errandRows`, `errandAt` | `tui/exectab.go:355-376` | `beads` |
| `remnants` | `tui/remnantrow.go:37-51` | `beads`: each live Remnant's `Related` Checkpoint must be in the snapshot |
| `ideaListed`, `isBacklog`, `backlogInit`, `triageInits` | `tui/ideatab.go:282-305`, `:369-371` | `beads`, `sessions`, the held test |
| `bd.StateOf` | `bd/initiative.go:209-218` | `beads`: an Initiative's unclosed children |
| `beadIndex`, `children`, `beadByID` | `tui/graph.go:446-469`, `:680-685` | `beads`; `idx` when set, a linear scan when nil |
| `isHITL` | `tui/graph.go:23-25` | `registry.IsMode`, so the mode stamps (§3) |

### 1.3 The `graphData` fields the closure reads

`graphData` has 29 fields (`tui/graph.go:384-413`). The closure reads ten, two
of them on a path no band row takes:

| Field | Read by |
|---|---|
| `beads` | every builder |
| `idx` | `beadIndex`, `children`, `waiters`; optional, nil is a linear scan (`tui/graph.go:447-449`, `:459-468`, `tui/exectab.go:218-225`) |
| `sessions` | `leafState`, `goneBy`, `done`, `ownPausedReady`, `ideaListed`, `ideaBands` |
| `launching`, `launched` | `leafState` (`tui/defogtab.go:161`, `:171`), `isHeld`, `running`, `ideaBands` (`tui/ideatab.go:637`) |
| `ancestors` | `effectivePriorityAncestor` only (`tui/rows.go:126`), so row order |
| `landName`, `landErr` | `mrRows` only (`tui/exectab.go:462-467`) |
| `live`, `orphans` | `liveOf` only; unreachable for a band row, §3.3 |

Not read by the closure: `frontier`, `efforts`, `cpTips`, `landed`,
`blockLanded`, `contains`, `strandCommits`, `behind`, `prioFlash`, `landEv`,
`pending`, `crew`, `comments`, `rollups`, `extRef`, `sessErr`, `actRow`, `w`,
`h`. `frontier` has one reader in package `tui`, `widened`
(`tui/snapview.go:100-102`), which serves run-now's `eligibility`
(`tui/snapview.go:94-97`). `actRow` is read by `actDead`
(`tui/graphview.go:269-280`), which words a drawn row.

### 1.4 The state word

A leaf row's state word is `leafWords[g.leafState(b)]`
(`tui/defogdetail.go:22-26`): `ready`, `blocked`, `paused`, `launching`, `live`,
`your turn`, `needs approval`, `done — /exit`, `exited`, `session gone`,
`awaiting un-draft`. The drawers print it (`tui/defogdetail.go:179`,
`tui/exectabdetail.go:205`, `tui/ideatab.go:1087-1088`).

An Initiative row in `ideaBands` takes no `leafState`
(`tui/ideatab.go:610-611`). Its state is the arm that placed it
(`tui/ideatab.go:641-652`): waiting when `humanWait` is set, dead when the cut
session is exited or `gone`, frontier when drained with no session, paused when
`ownPausedReady`. The row carries `drained`, `cut` and `dead` as booleans
(`tui/ideatab.go:640`, `:645`); no function maps them to one word.

Rows in the paused band that are not HITL leaves (an AFK child `dACA`, a Chart
`dACW`, a Checkpoint or its member) are placed by `ownPausedReady`, not by
`leafState` (`tui/defogtab.go:281-282`, `:291-292`; `tui/exectab.go:297-298`,
`:328-329`).

## 2. Where the seam goes

### 2.1 The two options against the code

**Option A: an exported function in package `tui`.**

- The entry points are methods on `graphData`, and a `graphData` is already
  built from a literal outside the Model in non-test code, for example
  `graphData{beads: beads}` at `tui/live.go:784`, `tui/defogtab.go:196` and
  `tui/ideatab.go:379` (the literal is on eleven non-test lines, §8). A function
  in package `tui` can build one the same way.
- The reads already have test seams as package vars in `tui`: `stampModes`,
  `readSessions`, `readOrphans` (`tui/live.go:48-53`), `readLandStrategy`
  (`tui/settings.go:54-56`).
- `main` already imports `tui` for non-TUI verbs: `tui.HumanAge` in `ps.go:60`,
  `tui.ApplyThemeName` and `tui.BeadDetail` (`main.go:2514-2516`),
  `tui.RefuseProfile` (`main.go:627`, `checkup_verb.go:153`). The package exports six functions today
  (`RefuseProfile`, `BeadDetail`, `HumanAge`, `MotionFilter`, `New`,
  `ApplyThemeName`).
- Nothing moves, so no existing test changes.

**Option B: a new package the tabs and the verb both call.**

- The closure of §1.2 is methods on `graphData`, which has 117 methods in
  non-test code and is written as a composite literal `graphData{…}` 151 times
  across the package's tests (counts in §8). The closure's methods are shared
  with rendering: `leafState` has nine non-test call sites, among them the
  drawers (`tui/defogdetail.go:179`), the row mark (`tui/graphview.go:273`) and
  the enter gate (`tui/graphview.go:1236`).
- So the new package must own the snapshot struct, or at least its nine fields.
  If `tui.graphData` embeds it, field reads still compile, but a Go composite
  literal cannot set a promoted field by name, so the 151 test lines and the
  eleven non-test ones that write the literal change.
- The row types are tab types. `dRow`, `eRow` and `ideaRow` carry the row kind
  the tabs switch on, the selection key (`"act:" + id`), `depth`, and the
  relation shown as a hint (`tui/defogtab.go:276`, `tui/exectab.go:298`,
  `tui/ideatab.go:621`). The band builders construct them directly. A new
  package returns either these (so they move too) or its own rows the tabs
  re-wrap, which changes the builders.
- `homeTab` returns the tab constants (`tui/recents.go:172-193`), and `isLive`
  reads the styled look tables `sessionLooks` and `waitLooks`
  (`tui/graphview.go:229-243`, set in `tui/theme.go:341-349`).

**Why package `launch` was different.** The launch gate became "one pure
function from the facts about a bead to a verdict" (`launch/gate.go:1-3` `[cp8]`)
over a four-field `Facts` struct (`launch/gate.go:44-51` `[cp8]`). The band
builders are whole-snapshot walks that return tab rows. The launch lift also
changed what the TUI does (every launch runs under a lock, ADR 0440
(mugicrew-every-hitl-launch…) Consequences); this Chart changes nothing in the
TUI.

### 2.2 Recommendation (**proposal**)

**Option A.** One new file in package `tui`, holding:

- an exported row type with the fields the Chart settled (bead id, title, kind,
  band, state word, session name) and whatever the Not-yet-specified item adds;
- an exported function that performs the reads of §3, builds
  `graphData{beads, idx, sessions, ancestors, landName, landErr}`, calls
  `ideaBands`, `defogBands`, `actionBands`, `mrRows(contract.KindChart)` and
  `mrRows(contract.KindCheckpoint)`, and maps each row to the exported type;
- the mapping from a row to its state word, which is new code: `leafWords` for a
  leaf, and a rule for the rows §1.4 lists as having no single word.

**What moves:** nothing. **What stays:** every band builder, `graphData`, the
row types, `loadTier`. **What is new:** the reader, the row mapping, the verb in
`main`. **The tabs' behaviour and tests:** unchanged, because no existing line
is edited.

What Option A does not give: the verb's reader is a second snapshot builder
beside `loadTier`, so the two can drift in *which beads they load* even though
they cannot drift in *how rows are banded*. §3.4 names the smallest shared piece
that closes it.

## 3. The reads the verb needs

### 3.1 What `loadTier` reads, and which of it the bands use

`loadTier` (`tui/live.go:263-421`), in order:

| Read | Where | Needed by the bands? |
|---|---|---|
| `stampModes()` | `tui/live.go:276` | Yes: `isHITL` (§4) |
| `bd.OpenSet()` | `tui/live.go:277` | Yes: every unclosed bead |
| `recordClient()` | `tui/live.go:289` | No: a tmux write for F6 (`tui/live.go:289` comment) |
| `readSessions()` | `tui/live.go:290` | Yes |
| `loadRecents` | `tui/live.go:291` | No: only widens the on-demand closed set (`tui/live.go:292-293`, `:318-322`) |
| `bd.DefaultIDs()` then `bd.ListByID` | `tui/live.go:309-333` | Yes: the closed lineage, §3.2 |
| `setBars` | `tui/live.go:378` | No: a tmux write |
| `readLoop()` | `tui/live.go:379` | No |
| `bd.Ready()` | `tui/live.go:384` | **No**: `frontier` is outside the closure (§1.3) |
| `readOrphans(inProgress)` | `tui/live.go:395` | **No**: §3.3 |
| slow tier: `readRefs`, `readLandedMap`, `readBehindBeads`, `readBehind`, `readStrandCommits`, `readKindProfiles`, `readMainline`, settings | `tui/live.go:403-412` | No, except the next row |
| `readLandStrategy()` | `tui/live.go:411` | Yes: `mrRows` |
| `readAncestors(beads)` | `tui/live.go:415` | Yes, for row order only (`tui/rows.go:126`) |

After the load, `fold` drops event beads before the tabs see the snapshot
(`tui/live.go:875-880`) and builds the index (`tui/live.go:882`). The band
builders guard `Event` in most walks (`tui/defogtab.go:210`, `:326`, `:338`;
`tui/exectab.go:195`, `:469`; `tui/ideatab.go:370`) but not in `defogCharts`
(`tui/defogtab.go:190-203`) or the Initiative arm of `ideaBands`
(`tui/ideatab.go:637`), so the verb's reader needs the same filter.

`fold` also appends on-demand beads (`withExtra`, `tui/demand.go:237-258`) and
`loadTier` fetches closed beads that Recents or a tmux session names
(`tui/live.go:292`, `:318-324`). Both add closed beads only. The closure skips
a closed bead everywhere except as a lookup target (a blocker counts only while
unclosed, `tui/graphview.go:157`; `homeDead` skips closed,
`tui/defogtab.go:338`; `ideaListed` needs open or in_progress,
`tui/ideatab.go:370`), and the lookup targets it needs are in the default set
(§3.2). So the verb does not need them.

### 3.2 Why the closed lineage is needed

`bd.DefaultIDs` is one skeleton read (`bd/skeleton.go:117-123`, `:40-46`) and a
Go walk. Three of its arms feed the bands:

- **the closed target of an open Remnant's `related` edge**
  (`bd/skeleton.go:205-208`). `remnants` lists a Remnant only when its related
  Checkpoint is in the snapshot (`tui/remnantrow.go:42-47`), and `actionBands`
  takes Remnant rows only from `remnants` (`tui/exectab.go:314-319`).
- **the closed parent of an open MR Watch** (`bd/skeleton.go:177-179`). `mrRows`
  lists a Watch only when its parent is in the snapshot and of the wanted kind
  (`tui/exectab.go:472-474`); a Watch outliving its closed container is a row
  (`tui/exectab.go:496`).
- **a closed Chart within 24 h, and closed Initiatives**
  (`bd/skeleton.go:131-133`, `:147`). `homeTab` reads the parent's kind for a
  Landing, MR Watch, Forge Review, Approval or Remnant
  (`tui/recents.go:174-181`); with the parent absent the bead's home is Execute.
  The TUI has the same answer for a parent outside the default set, so the verb
  matches it only by loading the same set.

`DefaultIDs` also returns every non-closed id (`bd/skeleton.go:143-146`), and
`loadTier` passes the whole list to `ListByID` (`tui/live.go:313`, `:333`), then
keeps the non-open rows as the closed lineage and lets the fresh open row win
(`tui/live.go:350-355`, `:370`).

### 3.3 Why `bd ready` and `loop.Orphans` are not needed

**`bd ready`.** `leafState` returns `sReady` as its fall-through, after blocked
and paused (`tui/defogtab.go:179-184`); `band` puts `sReady` in the ready band
(`tui/rows.go:736-737`). Blocked is derived from the snapshot's edges
(`tui/graphview.go:124-162`). Nothing in §1.2 reads `g.frontier`.

**`loop.Orphans`.** The only reader of `live` and `orphans` in the closure is
`liveOf` (`tui/graphview.go:174-185`), reached only through `isLive` from
`running` from `ownPausedReady`. `ownPausedReady` requires
`b.Status == "open"` first (`tui/defogtab.go:261`). `liveOf` returns `na` unless
`loop.IsActiveAFKEffort`, which requires `in_progress` (`loop/loop.go:1343-1345`).
So for every bead that reaches `running` from a band builder, `liveOf` is `na`
and `isLive` reduces to the session look. The paused band does not read the
orphan reading. (The Live section does, through `liveBeads`,
`tui/graphview.go:528-530`; the verb does not print it.)

### 3.4 The minimal set (**proposal**)

| # | Read | Call | Cost |
|---|---|---|---|
| 1 | mode stamps | `loop.StampModeSnapshots()` | no `bd`; config files and two git top-level reads (§4.1) |
| 2 | open set | `bd.OpenSet()` → `bd list -n 0 --status open,in_progress,blocked,deferred --json` (`bd/bd.go:508-510`, `bd/core.go:271-298`) | 1 `bd` |
| 3 | default ids | `bd.DefaultIDs()` → `bd sql --csv <skeletonSQL>` (`bd/skeleton.go:44-46`) | 1 `bd` |
| 4 | default set | `bd.ListByID(ids)` → `bd list --all -n 0 --id … --json` (`bd/bd.go:423-428`) | 1 `bd` |
| 5 | missing ancestors | `readAncestors` → `bd.ListByID` only when a parent chain leaves the set (`tui/live.go:563-598`) | 0 or 1 `bd` |
| 6 | sessions | `session.Sessions()` → one `tmux list-sessions -F` on the private socket (`session/tmux.go:1214-1252`) | no `bd` |
| 7 | land strategy | `loop.LandStrategyAt(repoRoot())` (`tui/settings.go:54-56`, `loop/config.go:140-146`) | no `bd`; config files |
| 8 | the actor | `bd.ClaimedElsewhere` → `bd create --dry-run --json`, once per process and only if a bead reaches the test (`bd/succession.go:1473-1479`, `:1499-1510`; §6.1) | 0 or 1 `bd` |

Three `bd` calls always, five at most. No `bd` write, no tmux write, no git
write. `recordClient` and `setBars` (`tui/live.go:289`, `:378`) write to tmux
and must stay out of the verb's reader.

A failed session read: `session.Sessions` returns an empty table when tmux or
its server is absent and an error otherwise (`session/tmux.go:1209-1220`).
`loadTier` keeps a failed read as an empty table plus `sessErr`
(`tui/live.go:290`). With an empty table every in_progress strandable HITL bead
reads `session gone` (`tui/defogtab.go:149-151`). Whether the verb prints that
or fails is a Spec decision (Open questions, item 3).

**The drift this leaves, and the smallest fix.** Rows 2 to 5 restate the
first-load path of `loadTier` (`prev` nil, `slow` true, no claims:
`tui/live.go:277`, `:309-333`, `:350-355`, `:370`, `:415`) plus `fold`'s event
filter (`tui/live.go:875-880`). A helper in package `tui` that returns the
default bead set from those four reads, called by the verb's reader, keeps the
set in one place if `loadTier` is later changed to call it too. Changing
`loadTier` is not required by this Chart and would touch the refresh's tests.

### 3.5 Measured cost

Pinned on this Workspace's Bead Graph (8275 issues; `bd version 1.3.0 (dev)`),
from a throwaway program calling the package functions, deleted after the run:

```
OpenSet 83 <nil> 280ms
DefaultIDs 635 <nil> 397ms
ListByID(default) 635 <nil> 385ms
closed lineage 552 parents missing from the set 0
Actor degraded: false named: true 94ms
Sessions 1 <nil> 7ms
```

So about 1.06 s for the three unconditional `bd` reads, 1.16 s with the actor
read, and no ancestor read on this graph. For scale, `bd ready -n 0 --json`,
which the verb skips, took `0.21s` in the same session.

## 4. The HITL mode snapshot write

### 4.1 What it writes and where

`loop.StampModeSnapshots` (`loop/config.go:527-531`):

```go
registry.SetAutoApprove(ReadAutoApprove().On)
name, err := git.LandStrategyName()
registry.SetGitlab(err == nil && name == git.LandStrategyGitlab)
```

`SetAutoApprove` and `SetGitlab` each store one `atomic.Bool` in package
`registry` (`registry/registry.go:103-117`). Both are "off until set"
(`registry/registry.go:102`, `:113`). That is the whole write: two booleans in
the calling process's memory. No file, no bead, no tmux option.

Its reads: `ReadAutoApprove` resolves the repo root and reads the layered
`[approvals] auto_approve` (`loop/config.go:513-519`); `git.LandStrategyName` is
wired to `git.TopLevelOf(".")` then `LandStrategyAt` (`loop/config.go:119-127`).
An unusable config value logs `config.unusable` through `slog`
(`loop/config.go:395`); a CLI verb's default logger is the event log
(`main.go:147`), so that warning is the one line a stamp can append, as it
already can from `ps`.

### 4.2 Can a read verb call it beside a running TUI and loop?

Yes. The stamps are per-process memory, so a verb's stamp cannot change what the
TUI or the loop reads; each stamps its own (`tui/live.go:276`,
`loop/loop.go:695`). One-shot verbs already stamp first: `ps`, which is
observe-only (`ps.go:36-45`), `run` (`run_verb.go:60`), `recover`, `withdraw`
and `initiative` (`main.go:448`, `:2288`, `:2458`). The doc comment names this
use: "at the start of a one-shot verb or TUI refresh that reaches a mode
predicate" (`loop/config.go:521-523`).

One difference to carry into the Spec: the stamp reads the land strategy through
the cwd-bound `git.LandStrategyName`, while `mrRows` reads `landName` from
`loop.LandStrategyAt(repoRoot())`, a choice `tui/settings.go:52-53` makes on
purpose. The TUI has the same split. A verb run from the Workspace root reads
one config through both.

### 4.3 What the rows look like without it

With both snapshots off, `ModeOf` returns the registry's static mode
(`registry/registry.go:122-131`). Only one kind's mode depends on the
snapshots: Approval, which is statically HITL (`registry/registry.go:61`) and
becomes AFK when either snapshot is on and the bead lacks `auto-approve:failed`
(`registry/registry.go:127-129`).

So an unstamped verb equals a stamped one when auto-approve is off and the land
strategy is local. Otherwise every Approval without `auto-approve:failed` reads
HITL, and the rows differ in four places:

- **Execute.** `actionBands` takes an Approval member as a candidate when
  `isHITL(m) || bd.AwaitingUndraft(*m)` (`tui/exectab.go:295`). Unstamped, every
  open Approval of a listed Checkpoint is a candidate; the TUI leaves an AFK one
  to the loop ("an AFK Approval is the loop's, not Actionable's", same line).
- **Defog.** `chartKids` splits a Chart's children by `isHITL`
  (`tui/defogtab.go:216-219`), and `defogBands` makes every HITL one a candidate
  (`tui/defogtab.go:275-277`). Unstamped, a Chart's AFK Approval is a candidate.
- **Banding of those extra candidates.** An open one falls through to `ready`
  (`tui/defogtab.go:184`). One the loop has claimed is `in_progress` with no
  tmux session, so `goneBy` holds (`tui/defogtab.go:149-151`) and it reads
  `session gone` in the dead band.
- **The dead sweep.** `homeDead` runs `leafState` over every unclosed bead of
  the tab (`tui/defogtab.go:335-345`), so a claimed AFK Approval appears as
  `session gone` even where it was no candidate.

Under the gitlab strategy this is every Approval the crew is working. The verb
must stamp.

## 5. The launching and launched holds

### 5.1 What they are

- `launching[id]` is set when a launch starts (`tui/live.go:1183-1187`) and
  cleared when it ends, whatever the outcome (`tui/actions.go:230-231`).
- `launched[id]` is set to the success time (`tui/actions.go:232-237`) and
  cleared by a snapshot that began after it and shows the bead alive, or by any
  snapshot 30 s on (`tui/live.go:802-803`, `:819-827`).
- Both are Model fields copied into `graphData` (`tui/shell.go:153`). Another
  process, a second TUI included, sees neither.

`launched` exists because the TUI's snapshot is up to one refresh (3 s,
`tui/live.go:39`) older than the launch: "held in Live until a later snapshot
shows it alive" (`tui/graph.go:403`). A verb reads tmux fresh each run, so once
a launch has succeeded its session is in the verb's table. The hold a fresh
reader lacks is `launching`.

### 5.2 Where the bands read them

| Site | With the hold (the launching TUI) | Without (the verb, or a second TUI) |
|---|---|---|
| `leafState` (`tui/defogtab.go:161`, `:171`) | `sLaunching`: in no band (`tui/rows.go:731-742`) | falls through to the rows below |
| `goneBy` (`tui/defogtab.go:150`) | never gone while held | gone as soon as the bead is `in_progress` with no session |
| `ideaListed` (`tui/ideatab.go:370`) | a claimed Signal is listed before its session shows | listed all the same, through `goneBy` |
| Initiative arm of `ideaBands` (`tui/ideatab.go:637`) | the Initiative is in no band | banded by its session and drained state |
| `backlogInit` (`tui/ideatab.go:292`) | a P3 or P4 Initiative with a held cut-session launch is not parked | parked until the session shows alive, so its member Signals are placed nowhere (`tui/ideatab.go:618-619`) |
| `running` in `ownPausedReady` (`tui/graphview.go:522`) | an own-paused bead being launched leaves the paused band | stays in the paused band until its session shows |

### 5.3 Which rows differ

A launch reads, claims, then starts the session (ADR 0440
(mugicrew-every-hitl-launch…) §1 lists that order). For a bead another process
is launching, the verb sees one of three states:

1. **Before the claim.** The bead is `open` with no session: `ready` (or
   `paused`, `blocked`). The launching TUI shows it under Live. The verb's row
   is the pre-launch truth and is short-lived.
2. **After the claim, before tmux has the session.** The bead is `in_progress`,
   HITL, sessionless and claimed by this device's actor. For a strandable kind
   `goneBy` holds and the verb prints it in the dead band as `session gone`
   (`tui/defogtab.go:149-151`, `:177-178`). That is wrong: a `session gone` row
   tells the consumer to recover the bead. For a kind that rests claimed
   (Surgery, Errand, Discussion, Checkup; `tui/graphtab.go:89-91`) `goneBy` is
   false and the row reads `ready`, `blocked` or `paused`.
3. **After the session exists.** The fresh tmux read shows it: `live`, `your
   turn` or `needs approval`. No difference.

State 2 is the one that matters. It applies to in-triage Signals, Chart leaves
(Survey, Grilling, Research, Prototype when HITL), HITL Approvals, and an
Initiative head whose cut session is being launched and is `in_progress`
(`tui/ideatab.go:644`).

A second TUI has the same misreading today. ADR 0440
(mugicrew-every-hitl-launch…) §7 accepts it for hints: "The TUI's row hints
still come from its snapshot and can lag another launcher's launch until the
next refresh; they are advisory".

### 5.4 Does the launch lock give the verb the same fact?

Partly, and not on this branch.

- **It covers the right window.** The lock is held "across the whole decision:
  the fresh read of the bead and of the session list, the choice of reattach,
  resume or launch, the claim, and the start or resume", and "released once the
  session is started or resumed" (ADR 0440 (mugicrew-every-hitl-launch…) §1-2).
  `launch.Run` takes it first and releases it on return (`launch/run.go:103-107`
  `[cp8]`). So the lock is held throughout states 1 and 2 of §5.3, which is the
  life of `launching`. It says nothing about `launched`, which §5.1 shows a
  fresh reader does not need.
- **It is a flock on a per-bead file**,
  `<git-common-dir>/mugicrew/launch-<id>.lock` (`session/launchlock.go:24-26`
  `[cp8]`). Release closes the fd and leaves the file
  (`session/launchlock.go:57` `[cp8]`), so the file existing means nothing; only
  the flock does.
- **There is no probe.** The only taker, `LockLaunchIn`, creates the file and
  polls `LOCK_EX|LOCK_NB` every 50 ms for up to 60 s
  (`session/launchlock.go:44-68` `[cp8]`). A read verb cannot call it: it would
  wait up to 60 s per held bead and create a lock file per probed bead. A probe
  would be new code: open without creating, try the flock once without
  blocking, release at once; a missing file is "not held".
- **A probe that takes the lock is seen by launchers.** While the verb holds a
  bead's flock, a real launcher's `LOCK_NB` fails and it sleeps one 50 ms poll
  (`session/launchlock.go:55-67` `[cp8]`). That delays a launch by at most one
  poll and cannot fail it.
- **Not every launcher takes it on this branch.** `checkpoint/mc-gufqi.8` is not
  an ancestor of `chart/mc-gufqi.9` (§8). Until it lands, no code here takes the
  lock.

So with a probe, the verb can tell state 2 from a real gone session for the rows
it would otherwise print as `session gone`, by probing only those beads. Without
one, the verb prints what a second TUI shows.

## 6. Other reads outside the snapshot

### 6.1 The current actor

`bd.ClaimedElsewhere` is called in `goneBy` (`tui/defogtab.go:151`) and compares
the bead's assignee with `actor()` (`bd/succession.go:1538`). The actor is read
once per process by `bd create --dry-run --json` and cached, a degraded read
included (`bd/succession.go:1466-1479`, `:1499-1510`). It resolves
`$BEADS_ACTOR`, `config.yaml`'s `actor:`, git `user.name`, then `$USER`
(`bd/succession.go:1488-1490`).

`goneBy` tests it after `in_progress`, `isHITL`, leaf-or-Initiative, no session
and not held (`tui/defogtab.go:149-151`), so the `bd` call happens only when
some bead is a gone candidate.

The consequence for the verb: it is run by an agent session, and its rows depend
on that session's actor. If the session's actor differs from the one the human's
TUI claims as (a different `$BEADS_ACTOR`), every bead the human's launches
claimed reads claimed elsewhere, `goneBy` is false, and a truly gone session
reads `ready`, `blocked` or `paused` in place of `session gone`
(`tui/defogtab.go:177-184`). The TUI gives the same answer for a bead another
device claimed; the difference is only that the verb's caller is more likely to
carry another actor. No code in the closure reads the actor any other way.

The other `ClaimedElsewhere` callers in package `tui` are outside the closure:
`tui/actions.go:373`, `tui/graphdraft.go:90`, `tui/graphtab.go:75`, `:134`.

### 6.2 Process-global state

- **Mode stamps**: §4.
- **The look tables.** `isLive` asks `lookOf` whether the bead has a session
  look (`tui/graphview.go:498-503`), which indexes `sessionLooks` by session
  state (`tui/graphview.go:236`). The table is filled by `applyTheme`
  (`tui/theme.go:341-349`), which package `tui`'s `init` calls
  (`tui/theme.go:266`). So it is set in any process that imports `tui`, the
  verb's included, and its keys (alive, exited) do not depend on the palette.
  This is one more reason the closure does not lift cleanly to a package without
  `tui`'s styles.
- **The process clock** is read by `DefaultIDs` for its 24 h windows
  (`bd/skeleton.go:96-100`, `:115-116`, `:122`), in the read, not in the band
  builders.

### 6.3 Model state

None beyond `launching` and `launched` (§5). Checked, by field:

- `pending` (writes in flight) is read by `busyWhy`, a launch gate, not by the
  closure (§1.3).
- Folds (`flip`) do not reach the band functions (§1.1).
- `actRow` is set "on a copy while drawing an Actionable row"
  (`tui/graph.go:385`) and read only by `actDead`.
- The Graph tab's search (`keepClosers`, `tui/search.go:158-176`; the `watch`
  list, `tui/live.go:266-273`) and Recents change only which closed beads are
  loaded (§3.1).
- `sessErr` is read by the Draft creator state (`tui/graph.go:390`), not by the
  closure.

### 6.4 The session's `Closing` and `AutoExit` bits

`humanWait` returns no wait while a session's close is running or its Auto-exit
is armed (`tui/graphview.go:218`). Both come from the same `session.Sessions`
read (`session/tmux.go:1166-1175`, `:1207`), so the verb has them with no
further read.

## 7. What the seam exposes for the Not-yet-specified item (**proposal**)

The Chart leaves open the fields of a Merge Requests row and of an Initiative
row, and whether a row names its container. What the existing rows already
carry, with no new read:

- **A Defog row** carries its Chart: `dRow.chart` (`tui/defogtab.go:276`,
  `:282`, `:292`); nil when the bead's parent is not a Chart
  (`tui/defogtab.go:300-301`).
- **An Execute row** carries its Checkpoint and relation: `eRow.cp` and
  `eRow.rel`, one of `member`, `gates`, `before land`, `after land`, `stranded`
  (`tui/exectab.go:246-251`, `:298`, `:310`, `:317`; `tui/remnantrow.go:23`). An
  Errand outside every listed Checkpoint has neither (`tui/exectab.go:355-362`).
- **An Ideate Signal row** carries only its bead; its Initiative is the bead's
  `Parent` (`tui/ideatab.go:351-362`).
- **An Initiative row** carries `init`, `drained`, `cut` and `dead`
  (`tui/ideatab.go:640-645`).
- **A Merge Requests row** carries the MR Watch as `b` and its container as `cp`
  (`tui/exectab.go:473`). The text the tab prints is `mrLine`: the MR ref, the
  container's title, then one status word (`closing out` with due and failing
  counts, `stabilizing`, `all green`, or the open Landing's MR status word;
  `tui/exectab.go:486-520`). `mrLine` reads the snapshot's beads and, for one
  cause of `stabilizing` (an open Landing that is retrying), `landEv`, the
  event-log index (`tui/exectab.go:540-565`, `tui/live.go:213-221`). A verb that
  calls it without reading the event log loses only that cause. `shown` is false under the local strategy and true with no
  rows under an unusable one, where the tab prints `landErr`
  (`tui/exectab.go:462-467`, `tui/defogtab.go:404-405`).

## 8. Pinned outputs

Run in `apps/mugicrew/` at `f7be33b8`.

Call sites and literals (the count of matching lines, tests then non-tests):

```
defogBands( tests:4 nontest:3
actionBands( tests:1 nontest:3
ideaBands( tests:0 nontest:3
mrRows( tests:0 nontest:3
leafState( tests:6 nontest:9
defogAct( tests:11 nontest:5
actionable() tests:20 nontest:5
ideaAct( tests:7 nontest:5
graphData{ tests:151 nontest:11
```

`ls tui/*.go | grep -v _test | xargs grep -h "^func (g graphData)" | wc -l`:

```
117
```

`git merge-base --is-ancestor checkpoint/mc-gufqi.8 HEAD && echo ANCESTOR || echo NOT-ANCESTOR`:

```
NOT-ANCESTOR
```

`git rev-parse checkpoint/mc-gufqi.8`:

```
ec64e5a85fe59eca9b784c4ff1cd6819ad21013c
```

`ls launch` on this branch:

```
ls: cannot access 'launch': No such file or directory
```

## Open questions / gaps

1. **The launch-lock probe.** Whether the verb probes the launch lock for the
   rows it would print as `session gone` (§5.4), or prints what a second TUI
   shows and documents it. A probe needs new code in package `session` and
   depends on the Checkpoint "mugicrew session launch starts, reattaches to or
   resumes a bead's HITL session through a launch path shared with the TUI,
   under a per-bead launch lock and with the launcher's CLAUDE* variables
   scrubbed" having landed.
2. **Ordering against that Checkpoint.** `checkpoint/mc-gufqi.8` edits
   `tui/graph.go`, `tui/graphview.go`, `tui/graphtab.go` and `tui/live.go`; for
   example `isHITL` becomes `launch.IsHITL` and `heldBy` becomes
   `launch.Blockers` `[cp8]`. Option A adds a file and edits none of these, so
   it does not conflict, but its citations here are to the pre-lift lines.
3. **A failed tmux read.** Whether the verb fails or prints rows over an empty
   session table (§3.4). An empty table turns every claimed strandable HITL bead
   into `session gone`. `mugicrew checkup` returns the error
   (`checkup_verb.go:144`).
4. **The caller's actor.** Whether the verb reports the actor it read, or warns
   when the read is degraded (`bd.Actor`, `bd/succession.go:1484`), since an
   agent session with another actor reads gone sessions as `ready` (§6.1). No
   primary source says which actor a driver session runs as.
5. **The Merge Requests status word without the event log** (§7): whether the
   verb reads the log for the retrying-Landing cause of `stabilizing`, prints
   the word without it, or prints no status word.
6. **The state word for rows with no `leafState`**: Initiative rows and the
   non-leaf paused rows (§1.4). The words exist only as row booleans and band
   membership; the mapping is new and needs a rule in the Spec.
7. **Sharing the bead-set read with `loadTier`** (§3.4): a helper used by the
   verb alone leaves two builders of the default bead set. Not measured: how
   often `loadTier`'s set rule changes.
8. **Cost on a larger graph.** §3.5 is one Workspace (8275 issues, 635 in the
   default set). The skeleton read scans every issue and edge
   (`bd/skeleton.go:40-42`); its growth was not measured.
9. **The stamp's cwd-bound land-strategy read** (§4.2) against `mrRows`'
   repo-root read, when the verb is run from a linked worktree whose checked-in
   config differs from the Workspace root's. Not exercised.
