# bd helpers loop, chopper and brook reach: which still run the CLI, and the Core call each becomes

Status: Research (input to the Spec of Chart "loop, chopper and brook reach bd only through bd.Core, their tests seeding a bdtest graph", mc-5bg93.43)
Date: 2026-11-29
Bead: mc-5bg93.43.2

## Purpose

This doc covers the 34 bd bindings in scope for the Chart: the 31 `name = bd.X` vars in
loop (16), chopper (8) and brook (7), plus loop's `liveAFK = LiveAFK(bd.ListAll, …)`
argument and chopper's `drafts` and `deleteDrafts` closures (Chart Notes, "Settled with
the human at charting", Survey mc-5bg93.43.1). For each binding it records three things:
the bd helper it binds, whether that helper reaches bd only through `bd.Core` or still
runs the CLI, and which Core method serves it (one that exists, or a thin wrap over one).
It flags any binding that needs a new or extended Core method, and lists the
contract-suite rows owed. The shape follows
`docs/research/bd-helpers-session-cli-paths-and-core-wrappers.md`.

Method: I read the code at `ef6c4b5c` on `effort/mc-5bg93.43.2`, which is the tip of
`chart/mc-5bg93.43` (`git rev-parse --short HEAD` and
`git rev-parse --short chart/mc-5bg93.43` both print `ef6c4b5c`). Paths are relative to
`apps/mugicrew/`. A path counts as CLI when it reaches one of the
`run`/`runIn`/`runOnce`/`runBatchOnce`/`sqlRows` call sites listed in §2. I ran no
sealed-CLI probe test and no real-bd leg.

Out of scope by the Chart's rulings (Notes and Out-of-scope): pure `bd.Bead` helpers,
bd types and reason constants, `bd.HoldForeign` (`loop/loop.go:1004`) and chopper's
`bd.WithLandLock` (`chopper/checkup.go:108,168`). §1.3 lists them without classifying
them.

## 1. The bindings

### 1.1 The 31 re-export vars

Found with `grep -nE '\bbd\.[A-Z][A-Za-z]*' loop/*.go chopper/*.go brook/*.go | grep -v _test`.
I read each var block in full:

| File | Count | Vars |
|---|---|---|
| `loop/loop.go:1285-1298` | 11 | `readyBeads = bd.Ready`, `inProgressBeads = bd.InProgress`, `pausedBeads = bd.PausedList`, `showBead = bd.Show`, `openBeads = bd.OpenList`, `forceCloseBeads = bd.ForceCloseAll`, `gateTargets = bd.GateTargets`, `closeBead = bd.Close`, `pauseBead = bd.Pause`, `unpauseBead = bd.Unpause`, `markBead = bd.AddLabel` |
| `loop/loop.go:1377` | 1 | `refuseLegacyTasks = bd.RefuseLegacyTasks` |
| `loop/loop.go:1386` | 1 | `effortRefsAcross = bd.EffortRefsAcross` |
| `loop/loop.go:1520` | 1 | `reapBeads = bd.ListByID` |
| `loop/view.go:16,19` | 2 | `listChildren = bd.ListChildren`, `splitBlockers = bd.SplitBlockers` |
| `chopper/list.go:214,216` | 2 | `inProgress = bd.InProgress`, `pausedList = bd.PausedList` |
| `chopper/recover.go:492-545` | 6 | `show = bd.Show`, `graphDir = bd.GraphDir`, `openCheckupOn = bd.OpenCheckupOn`, `pause = bd.Pause`, `unpause = bd.Unpause`, `unclaim = bd.Unclaim` |
| `brook/brook.go:32-38` | 7 | `showBead = bd.Show`, `closeBead = bd.Close`, `pauseBead = bd.Pause`, `unpauseBead = bd.Unpause`, `addLabel = bd.AddLabel`, `removeLabel = bd.RemoveLabel`, `hasOpenBlocked = bd.OpenBlocked` |

The counts are 16 + 8 + 7 = 31, which matches the Chart's Destination.

### 1.2 The three other bindings

| Site | Binding |
|---|---|
| `loop/loop.go:1297` | `liveAFK = LiveAFK(bd.ListAll, liveness.Alive)`: `bd.ListAll` is passed as `LiveAFK`'s `list` argument (`loop/loop.go:1304`) |
| `chopper/recover.go:502-505` | `drafts = func(creator) { ds, err := bd.Drafts(creator); return bd.IDs(ds), err }` |
| `chopper/recover.go:541-544` | `deleteDrafts = func(creator) { ids, _, err := bd.DeleteDrafts(creator, bd.UnderClaim(creator)); … }` |

### 1.3 Direct `bd.X` calls not bound to a var

The rest of the grep hits are pure helpers, which take a bead or a value in hand and read
no bd: `bd.IDs`, `bd.PausedBy`, `bd.PausedCauses`, `bd.ContextOf`, `bd.RepoStampOf`,
`bd.UnmetLabel(s)`, `bd.IsMember`, `bd.DrainBlockersOver` (`bd/succession.go:1333-1344`,
a loop over `kids` and an `EffortSet` in hand), `bd.AwaitingUndraft`
(`bd/succession.go:1603-1605`, which calls `git.RecordedMR`, a string parse at
`git/git.go:862-874`), `bd.PausedAncestor` and `bd.EffectivePriority` (`bd/bd.go:822,844`,
which read only through the `lookup` the caller passes). Two more reach bd but are out of
scope by the Chart's ruling: `bd.HoldForeign` (`loop/loop.go:1004`) and
`bd.WithLandLock` (`chopper/checkup.go:108,168`). Every other hit is a type or a constant.

### 1.4 Values that escape their package

Several vars are passed on as function values, so removing the var means passing the
bd function at that site instead:

- `pauseBead` goes to `dispatch.Abandon` (`loop/loop.go:452`), `dispatch.Admit` (`:1030`)
  and `l.tally` (`:1102,1132`).
- `showBead` goes into `LiveReads.Show` (`loop/view.go:48`).
- `listChildren`, `splitBlockers` and `effortRefsAcross` go into `LiveReads`
  (`loop/view.go:41,44,49`).
- `liveAFK` goes to `foreignHeld` (`loop/loop.go:1188`) and `runEffort`'s `live`
  (`:1050`).

## 2. Where the bd package still runs the CLI at `ef6c4b5c`

The seal: `runIn` returns `errSealed` while a non-cli Core is installed
(`bd/bd.go:29-31`, `bd/core.go:233-245`), and `run` goes through `runIn`
(`bd/bd.go:25`).

I ran an awk pass over `bd/*.go` (non-test, `core.go` excluded) that maps each
`run(`/`runIn(`/`runOnce(`/`runBatchOnce(`/`sqlRows(` hit to its enclosing func. The
functions that still shell out are:

- creates: `NewSignalWithRef` (`bd/bd.go:193`), `NewRemnantOffshoot` (`bd/remnant.go:143`)
- writes: `Update` (`bd/bd.go:1024`)
- reads: `LegacyTaskBeads` when its `dir` is not `""` (`bd/legacytask.go:24`), and
  `GraphDir` (`bd/where.go:28`)
- plumbing: `init` (`bd/bd.go:74`), `readGraphRoot` (`:89`), `readActor`
  (`bd/succession.go:1502`), and `cli.Skeleton` (`bd/skeleton.go:45`)

Compared with the session doc's §2 (at `c287e1b5`), `RemoveLabel` and `Reopen` have left
the list. `RemoveLabel` is now `core.RemoveLabel([]string{id}, label)`
(`bd/bd.go:730-732`), and `ReopenUnder(id, s)` is `core.Reopen` (`bd/bd.go:977`).

Three of the 34 bindings reach a function on this list:

- **`graphDir`**: `bd.GraphDir` runs `bd where --json` from `dir`.
- **`refuseLegacyTasks`**: called as `refuseLegacyTasks(".")` (`loop/loop.go:209`), so it
  takes `LegacyTaskBeads`' dir branch.
- **`unclaim`**: only indirectly. `Mine()` → `actor()` → the cached `readActor` probe
  (`bd/core.go:98`; `bd/succession.go:1475-1481,1501-1512`). The probe is pinned under a
  fake: `bdtest.New` calls `bd.PinActor(Actor)` (`bd/bdtest/bdtest.go:44-49`), so this is
  process plumbing, not a path to the bead store. The session doc classed `Unclaim` the
  same way (its §3.1).

## 3. Binding → helper → Core calls → classification

### 3.1 Core-only already: 31 of the 34

| Binding(s) | bd helper | Core calls | Source |
|---|---|---|---|
| loop `readyBeads` | `Ready` | `Ready` | `bd/succession.go:1229` |
| loop `inProgressBeads`, chopper `inProgress` | `InProgress` | `List{Status: [in_progress], Limit: 50}` | `bd/succession.go:1241-1243`; `bd/core.go:522` |
| loop `pausedBeads`, chopper `pausedList` | `PausedList` | `List{All, LabelPattern: "paused:*"}` | `bd/bd.go:870-872` |
| loop `showBead`, chopper `show`, brook `showBead` | `Show` | `Show` | `bd/succession.go:1211` |
| loop `openBeads` | `OpenList` | `List{Status: [open, in_progress, deferred]}` | `bd/succession.go:1234-1236` |
| loop `forceCloseBeads` | `ForceCloseAll` | `Close(ids, reason, true)` | `bd/pivot.go:437` |
| loop `gateTargets` | `GateTargets` → `depTargets(id, "up", "blocks")` | `Edges(id, Up, "blocks")` | `bd/pivot.go:201`, `:25-35` |
| loop `closeBead`, brook `closeBead` | `Close` | `Close([id], reason, false)` | `bd/succession.go:1214` |
| loop `pauseBead`, chopper `pause`, brook `pauseBead` | `Pause` | `AddLabels(id, "paused:"+cause)` | `bd/bd.go:876` |
| loop `unpauseBead`, chopper `unpause`, brook `unpauseBead` | `Unpause` | `RemoveLabel([id], "paused:"+cause)` | `bd/bd.go:979-981` |
| loop `markBead`, brook `addLabel` | `AddLabel` | `AddLabels(id, label)` | `bd/bd.go:880` |
| brook `removeLabel` | `RemoveLabel` | `RemoveLabel([id], label)` | `bd/bd.go:730-732` |
| loop `reapBeads` | `ListByID` | `List{All, IDs}` (nil, no call, when `ids` is empty) | `bd/bd.go:452-457` |
| loop `listChildren` | `ListChildren` → `childBeads` | `List{Parent: id, All}` | `bd/bd.go:517`; `bd/succession.go:1248` |
| loop `splitBlockers` | `SplitBlockers` → `depTargets(id, "down", "blocks")` | `Edges(id, Down, "blocks")`, then an open/closed split | `bd/pivot.go:163-177` |
| chopper `openCheckupOn` | `OpenCheckupOn` → `OpenSet` + `openCheckupIn` | `List{Status: [open, in_progress, blocked, deferred]}`, then a Go scan for an open `kind:checkup` whose `Related` holds the target | `bd/bd.go:284-300`, `:537-539` |
| chopper `unclaim` | `Unclaim` | `Unclaim(id, Mine())` (actor plumbing, §2) | `bd/succession.go:1550`; `bd/core.go:98` |
| brook `hasOpenBlocked` | `OpenBlocked` | `Edges(id, Up, "")`, then a scan for an unclosed `blocks` or `conditional-blocks` row | `bd/succession.go:1191-1202` |
| loop `liveAFK`'s argument | `ListAll` | `List{All}` | `bd/bd.go:446` |
| chopper `drafts` closure | `Drafts` | `List{Label: drafted-by:<c>, Status: [deferred]}` | `bd/draft.go:64-66` |
| chopper `deleteDrafts` closure | `DeleteDrafts(creator, UnderClaim(creator))` | `Drafts`, then `Delete(ids, ClaimSer{creator})`; then git branch deletes, not bd | `bd/draft.go:151-162`, `:186-207`; `bd/core.go:185` |
| loop `effortRefsAcross` | `EffortRefsAcross` → `RefsAcross` | **none: no bd at all.** It reads `git.Repo("").BranchRefs()`, `cfglayer.Repos(".")` and each declared child's refs | `bd/succession.go:1268-1299` |

I counted `effortRefsAcross` here because it reaches no CLI. It is not a Core read
either: it is a git-and-config read that happens to live in package bd. It works
unchanged under a sealed floor because it runs no bd. Removing the var means
`LiveReads.EffortRefs` takes `bd.EffortRefsAcross` directly (`loop/view.go:49`). No Core
method serves it, and it needs none.

### 3.2 CLI-reaching: `refuseLegacyTasks` and `graphDir`

| Binding | CLI argv (source) | Becomes | Rows |
|---|---|---|---|
| loop `refuseLegacyTasks` (called `refuseLegacyTasks(".")`, `loop/loop.go:209`) | `bd list --all -n 0 --label kind:task --json`, run from `"."` (`bd/legacytask.go:23-27`) | Pass `""`. `LegacyTaskBeads("")` is already `core.List(Query{All: true, Label: LegacyTaskLabel})` (`bd/legacytask.go:20-21`). `Run` chdirs to the repo root just before this call (`loop/loop.go:204`), so `"."` and `""` name the same cwd. Every other caller already passes `""`: `main.go:983`, `doctor.go:439`, and the six tui sites (`tui/actions.go:115,174,576`, `tui/loop.go:273`, `tui/graphforms.go:399`, `tui/discussion.go:113`). After this change `LegacyTaskBeads`' dir branch has no non-test caller in the module (`grep -rnE 'RefuseLegacyTasks\|LegacyTaskBeads\(' --include='*.go' .` outside `bd/`). No Core change. | "list filters by an exact label" (`bd/bdtest/contract.go:126`). |
| chopper `graphDir` (called `graphDir(root)` in `beadsDir`, `chopper/recover.go:550-558`, only when `$BEADS_DIR` is unset; `beadsDir` feeds `loopState` and `held`, `:508-532`) | `bd where --json`, run from `root` (`bd/where.go:27-40`) | **Needs a new Core method if it moves onto the Core**, because the Core has no where read (`bd/core.go:24-60`). Under a sealed floor it fails with `errSealed`. The exception is a test that sets `$BEADS_DIR`, which returns before `graphDir` (`chopper/recover.go:551-553`). The same `bd.GraphDir` binding at root (`main.go:355`) is phase 10's per the Chart's Out-of-scope. | If it is added to the Core (say `GraphDir(dir string) (string, error)`), the row owed is that it resolves an in-graph dir to the graph's absolute path and returns a `*NoGraphError` outside one (the two outcomes of `bd/where.go:29-31`). |

No other binding needs a new or extended Core method.

## 4. Contract-suite rows owed

| Helper | Row owed | Why |
|---|---|---|
| `forceCloseBeads` → `Close(ids, reason, true)` | **"a forced close closes a bead with an open blocker or an open child"** | `retireStragglers` force-closes the open children of an obsolete-closed Checkpoint (`loop/loop.go:781-797`), and those children can still be blocked or have open children of their own. The fake skips its open-child and open-blocker refusals only when `force` is set (`bd/bdtest/bdtest.go:663-672`). The contract pins the plain refusal of a blocked bead (`contract.go:900-919`) and a forced second close of an already-closed bead (`:276-294`). No row pins that `--force` closes an open bead that is blocked or has an open child. |
| `closeBead` (loop, brook) → plain `Close` | **"a plain close of a bead with an open child is refused"** (optional) | The fake refuses this (`bdtest.go:663-668`, the text "open child issue(s)"), but only the blocker half is pinned (`contract.go:900`). Loop's pivot close (`loop/loop.go:826`) and brook's latch close (`brook/brook.go:318`) close beads that are normally childless, so this is a fidelity gap, not a path either one relies on. |
| `hasOpenBlocked` → `Edges(id, Up, "")` | none new | "edges list both directions with their type" reads `Edges(a, Up, "")` (`contract.go:208-210`); "a conditional-blocks edge reads back as conditional-blocks" covers the second type `OpenBlocked` matches (`contract.go:692`). |
| `inProgress*`, `pausedList`/`pausedBeads`, `openBeads`, `openCheckupOn`, `reapBeads`, `liveAFK`, `drafts` | none new | "list default status set …" with an explicit `Status` (`contract.go:53`), "list limit caps and zero is unlimited" (`:79`), "list filters by ids, label pattern and external ref" (`:94`), "list filters by an exact label" (`:126`). |
| `listChildren` | none new | "children equal list --parent --all" (`contract.go:177`). |
| `gateTargets`, `splitBlockers` | none new | "edges list both directions with their type" (`contract.go:194`). |
| `readyBeads` | none new | "ready hides a blocked child until its blocker closes", "ready is uncapped past 100 rows" (`contract.go:135,160`). |
| `pause*`, `unpause*`, `markBead`, `addLabel`, `removeLabel` | none new | "labels add and remove" (`contract.go:552`). |
| `unclaim` | none new | The unclaim rows (`contract.go:459-551`). |
| `deleteDrafts` | none new | "a read-then-write under a held claim sets a field, reopens and deletes" (`contract.go:296`). |
| `refuseLegacyTasks` | none new | §3.2. |
| `graphDir` | one, if it moves onto the Core | §3.2. |

## 5. Counts

All counts are at `ef6c4b5c`:

- **The 34 bindings:** the 31 vars are loop 16, chopper 8 and brook 7. The other 3 are
  `liveAFK`'s `bd.ListAll` and chopper's `drafts` and `deleteDrafts` closures.
- **31 Core-only:** 31 of the 34 reach bd only through the Core, or not at all (one,
  `effortRefsAcross`, reaches no bd).
- **3 CLI-reaching:**
  - `refuseLegacyTasks` is a one-argument fix (`"."` → `""`) onto an existing Core path.
  - `graphDir` has no Core form; it is the only binding that needs a new Core method.
  - `unclaim` reaches the CLI only through the actor probe, which bdtest pins.
- **Contract rows:** 1 owed (forced close of an open blocked or parented bead), 1
  optional (plain close refused on an open child), and 1 conditional on `GraphDir`
  moving onto the Core.

## Open questions / gaps

- **Is `graphDir` moved onto the Core, or deferred with root's `graphDir` to phase 10?**
  It is one of the 31 vars, but its root twin is phase 10's (Chart Out-of-scope). `bd
  where` is a graph-location read, not a bead-level one: ADR 0395 frames the Core as
  "bead-level", and `bd/core.go:24-60` holds no location method. The other option keeps
  the bd call and removes only the var, with tests setting `$BEADS_DIR` so the call is
  never reached. The Spec decides.
- **Whether `LegacyTaskBeads`' `dir` parameter should drop** once loop passes `""`. I
  checked only non-test callers; bd's own tests may still exercise the dir branch.
- **Write classes** for the claim-less loop and brook writes (`forceCloseBeads`,
  `closeBead`, `pauseBead`, `markBead`, `removeLabel`) belong to the sibling write-class
  beads of this Chart, not this doc. Every helper named here is a commutative label
  write, a `Close`, or a held-claim `Delete`; none takes a Serializer argument except
  `deleteDrafts`.
- **Functions in other packages that these packages call** (`dispatch.*`, `route.Route`,
  `liveness.*`, `session.Sessions`/`DropOrphan`, `contexts.*`, `jira`, `forge`) may reach
  bd from inside those packages. I did not trace them.
- **Argv not probed.** I read every CLI argv here from source; none was captured under a
  sealed-CLI probe, and I did not run the real-bd contract leg.
