# bd helpers withdraw, jira, contexts, robin, sanji and root graphDir reach: which still run the CLI, and the Core call each becomes

Status: Research (input to the Spec of Chart "withdraw, jira, contexts, robin, sanji and the last tui and root bindings reach bd only through bd.Core, with a module-wide bd var scan", mc-5bg93.47)
Date: 2026-11-29
Bead: mc-5bg93.47.2

## Purpose

This doc covers the 13 bead-level bindings in the Chart's Destination: withdraw 5
(`listAll`, `forceClose`, `casClaim`, `unclaim`, `releaseChain`), jira 3
(`NewSignalWithRef`, `CarrierOf`, `Retire`), contexts 2 (`ShowBead`, `addStamp`), robin
`showBead`, sanji `showBead`, and root `graphDir`. For each one it records the bd helper
it binds, whether that helper reaches bd only through `bd.Core` or still runs the CLI,
and the Core call it becomes. It also covers the direct `bd.X` calls in these packages
that reach bd, and lists the contract-suite rows owed. The shape follows
`docs/research/bd-helpers-loop-chopper-brook-cli-paths-and-core-wrappers.md`.

Method: I read the code at `f708e967` on `effort/mc-5bg93.47.2`, which is the tip of
`chart/mc-5bg93.47` (`git rev-parse --short HEAD` and
`git rev-parse --short chart/mc-5bg93.47` both print `f708e967`). Paths are relative to
`apps/mugicrew/`. A path counts as CLI when it reaches one of the
`run`/`runIn`/`runOnce`/`runBatchOnce`/`sqlRows` call sites listed in §2. I ran no
sealed-CLI probe test and no real-bd leg.

Out of scope by the Chart's rulings (Destination and Out-of-scope): the three sanctioned
non-bead bindings, withdraw `required = bd.RequireInitiativesOn`
(`withdraw/withdraw.go:197`), root `doctorActor = bd.Actor` (`doctor.go:382`) and tui
`readRefs`; root `initBD = bd.RunIn` (`init.go:29`); and the git and session seams. §1.3
lists the ones these packages touch without classifying them.

## 1. The bindings

### 1.1 The 13 vars

Found with
`grep -nE '= bd\.[A-Z][A-Za-z]*$' withdraw/*.go jira/*.go contexts/*.go robin/*.go sanji/*.go *.go | grep -v _test`.
I read each var block in full.

| File | Count | Vars |
|---|---|---|
| `withdraw/withdraw.go:191-196` | 5 | `listAll = bd.ListAll`, `forceClose = bd.ForceCloseAll`, `casClaim = bd.Claim`, `unclaim = bd.Unclaim`, `releaseChain = bd.ReleaseChain` (the same block holds `required = bd.RequireInitiativesOn` at `:197`, which is sanctioned, and the non-bd seams `acquire`, `strategyName`, `repoDirOf`, `projectOf`, `getMR` at `:193,199-202`) |
| `jira/intake.go:12-14` | 3 | `NewSignalWithRef = bd.NewSignalWithRef`, `CarrierOf = bd.CarrierOf`, `Retire = bd.Retire` (all exported) |
| `contexts/contexts.go:95,156` | 2 | `ShowBead = bd.Show` (exported), `addStamp = bd.StampRepo` |
| `robin/robin.go:100` | 1 | `showBead = bd.Show` |
| `sanji/sanji.go:22` | 1 | `showBead = bd.Show` |
| `main.go:355` | 1 | `graphDir = bd.GraphDir` |

5 + 3 + 2 + 1 + 1 + 1 = 13, which matches the Destination. The same grep also hits
`withdraw/withdraw.go:426` (`reason := bd.WithdrawnReason`, a local string) and the root
`stats.go:103` and `run_verb.go:145` lines (a local call and a struct literal). None of
these is a package-level func binding.

### 1.2 Call sites, and values that escape their package

| Binding | Call sites |
|---|---|
| withdraw `listAll` | `withdraw/withdraw.go:209` (`PlanOf`), `:352`, `:386` (the re-plan), `:589`, `:623` |
| withdraw `forceClose` | `withdraw/withdraw.go:446` (swept Errands), `:456` (the rest), `:462` (the target last) |
| withdraw `casClaim` | `withdraw/withdraw.go:564`; its refusals are read as `bd.ErrClaimedSince` or `*bd.HeldError` at `:565` |
| withdraw `unclaim` | `withdraw/withdraw.go:608`, best-effort (`_ = unclaim(id)`) |
| withdraw `releaseChain` | `withdraw/withdraw.go:420` |
| jira `CarrierOf`, `NewSignalWithRef`, `Retire` | `jira/intake.go:49`, `:53`, `:59` |
| contexts `ShowBead` | `contexts/contexts.go:109`, `:174`; outside the package at `main.go:2194` |
| contexts `addStamp` | `contexts/contexts.go:177` |
| robin `showBead` | `robin/robin.go:107` |
| sanji `showBead` | `sanji/sanji.go:48`, passed as a value into `contexts.FocusUnder(…, showBead)` (`contexts/contexts.go:311-316`) |
| root `graphDir` | `init.go:65`, `:89`; `main.go:387` (`requireGraph`), `:410` (`inheritGraph`) |

Three bindings are exported, and tests outside their package write them:

- `jira.NewSignalWithRef`, `jira.CarrierOf` and `jira.Retire` are stubbed by root tests
  at `main_test.go:3016-3021,3069-3071,3098-3103`.
- `contexts.ShowBead` is stubbed at `withdraw/inventory_test.go:43-46`,
  `tui/dropkept_test.go:18-29`, `session/nested_test.go:104-108` and
  `main_test.go:2844-2848`.

Removing one of these vars therefore touches the tests of withdraw, tui, session and
root, not only the owning package's tests.

### 1.3 Direct `bd.X` calls in these packages that reach bd

I found these with `grep -nE '\bbd\.[A-Z][A-Za-z]*\(' withdraw/*.go jira/*.go contexts/*.go robin/*.go sanji/*.go | grep -v _test`
and read each hit.

| Site | Call | Reaches bd through |
|---|---|---|
| `withdraw/inventory.go:176-179` | `draftsOf` closure: `bd.Drafts(id)`, then `bd.IDs` | `core.List{Label: drafted-by:<id>, Status: [deferred]}` (`bd/draft.go:64-66`) |
| `withdraw/cleanup.go:52,140` | `dropDrafts = session.DropDraftsWith`, called with `bd.AcceptedRace("0462", …)` | a session seam: `bd.DeleteDrafts` (`core.Delete`, then git branch deletes, `bd/draft.go:151-173`) and `bd.ClearMetadataUnder` (`Show`, then `core.UnsetMetadata`, `bd/succession.go:684-693`) (`session/tmux.go:686-695`) |

Every other hit in withdraw and contexts is a pure helper that reads only the beads or
values passed in (`bd.IDs`, `bd.Filter`, `bd.CancelSet`, `bd.WithdrawSet`,
`bd.SweepErrands`, `bd.OrderedAfter`, `bd.IsChainHead`, `bd.ReleaseRequiredWhy`,
`bd.NewestLanding`, `bd.IsWithdrawable`, `bd.IsDefogKind`, `bd.OpenChartConflictIn`,
`bd.ChartConflictRefusal`, `bd.RepoStampOf`, `bd.ContextOf`, `bd.PauseNote`), or else a
type or a constant. jira, robin and sanji make no direct `bd.X` call
(`sanji/sanji.go:76` reads only the constants `bd.ObsoleteReason` and
`bd.SupersededReason`).

The root package has two direct calls outside the Destination: `bd.Unclaim(b.ID)` at
`checkup_verb.go:180`, which is Core-only (§3.1), and `bd.Actor()` at `main.go:395`,
which is the process-identity read that the `doctorActor` sanction covers.

## 2. Where the bd package still runs the CLI at `f708e967`

The seal works like this: `runIn` returns `errSealed` while a non-cli Core is installed
(`bd/bd.go:29-31`, `bd/core.go:233-245`), and `run` goes through `runIn` (`bd/bd.go:25`).

I ran an awk pass over `bd/*.go` (non-test, `core.go` excluded) that maps each
`run(`/`runIn(`/`runOnce(`/`runBatchOnce(`/`sqlRows(` hit to its enclosing func. The
functions that still shell out are:

- creates: `NewSignalWithRef` (`bd/bd.go:193`), `NewRemnantOffshoot` (`bd/remnant.go:143`)
- writes: `Update` (`bd/bd.go:1024`)
- reads: `LegacyTaskBeads` (`bd/legacytask.go:24`, its `dir != ""` branch) and
  `cli.GraphDir` (`bd/where.go:31`), which is the cli Core's own method and not a
  package-level helper
- plumbing: `run`/`runIn` (`bd/bd.go:25,36`), `init` (`:74`), `readGraphRoot` (`:89`),
  `runBatch` (`bd/draft.go:35`), `readActor` (`bd/succession.go:1502`) and
  `cli.Skeleton` (`bd/skeleton.go:45`)

Since phase 9's doc (at `ef6c4b5c`), the package-level `bd.GraphDir` has left the list.
It is now `core.GraphDir(dir)` (`bd/where.go:24`), the Core interface carries
`GraphDir(root string) (string, error)` (`bd/core.go:39-42`), and the fake answers a
seeded dir (`bd/bdtest/bdtest.go:42,298-300`).

Two of the 13 bindings reach a function on this list:

- **jira `NewSignalWithRef`** runs
  `run(unparentedArgs(Successor{Kind: KindSignal, ExternalRef: ref}, title, description)...)`
  (`bd/bd.go:192-194`), which is a raw `bd create`. Under a sealed floor it fails with
  `errSealed`.
- **withdraw `unclaim`** reaches the CLI only indirectly, as in phase 9: `Unclaim` →
  `Mine()` → `actor()` → the cached `readActor` probe (`bd/succession.go:1550`;
  `bd/core.go:102`). `bdtest.New` pins the probe with `bd.PinActor`, so this is process
  plumbing, not a path to the bead store.

`Retire` reaches no CLI. Its `Supersede` leg uses `depTargets`, which is `core.Edges`
(`bd/pivot.go:25-35,232-249`).

## 3. Binding → helper → Core calls → classification

### 3.1 Core-only already: 12 of the 13

For each binding below, "becomes" is a direct `bd.X` call at the site with the var
removed. That is phase 9's shape: chopper's `graphDir` var became `return bd.GraphDir(root)`
at `chopper/recover.go:544`. No Core change is needed for any of them.

| Binding(s) | bd helper | Core calls | Source |
|---|---|---|---|
| withdraw `listAll` | `ListAll` | `List{All}` | `bd/bd.go:446` |
| withdraw `forceClose` | `ForceCloseAll` | `Close(ids, reason, true)` | `bd/pivot.go:437` |
| withdraw `casClaim` | `Claim` | `Claim(id, "open")`, a status CAS that refuses with `ErrClaimedSince` or `*HeldError` | `bd/succession.go:1425-1445` |
| withdraw `unclaim` | `Unclaim` | `Unclaim(id, Mine())` (actor plumbing, §2) | `bd/succession.go:1550`; `bd/core.go:102` |
| withdraw `releaseChain` | `ReleaseChain` → `ReleaseChainUnder(head, nil)` | `ListAll` (`List{All}`), then `SetField(head, Parent, "", nil)`. Its refusal also calls `RequireInitiativesOn` (git root plus a cfglayer read, no bd) | `bd/initiative.go:90-115,119-122` |
| jira `CarrierOf` | `CarrierOf` | `List{ExternalRef: ref, Limit: defaultListCap}`, then a Go scan that prefers `kind:initiative` over `kind:signal`, matching `c.ExternalRef == ref` | `bd/bd.go:359-372` |
| jira `Retire` | `Retire` | `Show(newID)`, `Show(old)`, `Close([old], reason, true)` if `old` is unclosed, then `Supersede`: `Edges(old, Down, "supersedes")`, `Edges(old, Down, "")`, `RemoveEdge(old, newID)` if an other-type edge exists, and `Supersede(old, newID)` | `bd/pivot.go:258-273`, `:232-249` |
| contexts `ShowBead`, robin `showBead`, sanji `showBead` | `Show` | `Show` | `bd/succession.go:1211` |
| contexts `addStamp` | `StampRepo` | `AddLabels(id, "repo:"+dir)` | `bd/succession.go:453` |
| root `graphDir` | `GraphDir` | `GraphDir(dir)` | `bd/where.go:24`; `bd/core.go:39-42` |

Notes on this table:

- **`Retire` reads `Show` twice and then force-closes**, as the bead body says. The first
  `Show(newID)` only checks that the target exists. The close is forced on purpose
  (`bd/pivot.go:252-257`): retiring a duplicate must not be refused because the bead
  has an open blocker. At the jira site `old` is the Signal filed one line earlier
  (`jira/intake.go:53-59`), so the open-old branch is the one that runs.
- **`releaseChain` passes a nil Serializer** to a read-then-write
  (`ReleaseChainUnder(head, nil)`, `bd/initiative.go:90`). Which write class it takes is
  for the sibling write-class beads, not this doc (§Open questions).
- **sanji's `showBead` is passed as a value** into `contexts.FocusUnder`. With the var
  removed, the site passes `bd.Show` directly, which has the `show` func type that
  `FocusUnder` takes.
- **robin's `showBead`** is read once at `robin/robin.go:107`.

### 3.2 CLI-reaching: jira `NewSignalWithRef`

| Binding | CLI argv (source) | Becomes | Rows |
|---|---|---|---|
| jira `NewSignalWithRef` (called at `jira/intake.go:53`) | `bd create --type task --labels kind:signal --external-ref <ref> --no-inherit-labels --title <stripped> --description <body> --silent` (`bd/bd.go:109-121,192-194`; `bd/succession.go:345-351`) | `createUnparented(Successor{Kind: KindSignal, ExternalRef: ref}, title, description, nil, nil)`, which is `unparentedSpec` → `successorSpec("", s)` → `core.Create` (`bd/bd.go:124-148`). The spec carries the same type (task), labels (`spawnLabels`: `kind:signal` alone), `ExternalRef`, `NoInherit: true` and kind-stripped title as the argv (`bd/succession.go:398-408`). The cli Core renders `ExternalRef` as `--external-ref` (`bd/core.go:407-409`), and the fake stores it (`bd/bdtest/bdtest.go:621`). This is the same move `NewInitiativeUnder` already made with a ref (`bd/bd.go:210-211`), and `NewOffshoot` and `NewErrand` made in phase 7 (`bd/bd.go:175-190`; `bd/errandnew.go:27`). `CreateSpec` already has every field it needs (`bd/core.go:124-139`), so **no Core change** is needed. | The ExternalRef read-back row (§4). |

Notes on this change:

- **Tests in bd move too.** `TestNewSignalWithRefFilesAKindSignalCarryingTheRef`
  (`bd/succession_test.go:1122-1133`) stubs `run` and asserts the argv, and it must move
  onto the fake or onto a spec assertion. `TestCarrierOfPicksInitiativeThenSignalThenNothing`
  (`:1135-…`) also stubs `run`, although `CarrierOf` is already `core.List`.
  `TestExternalRefEmittedOnlyWhenSet` (`:1107-1120`) checks `unparentedArgs` directly.
- **`unparentedArgs` keeps one caller afterwards:** `NewRemnantOffshoot`
  (`bd/remnant.go:142-143`), which is outside this Chart. So the helper is not dead after
  this change.

No other binding needs a new or extended Core method.

## 4. Contract-suite rows owed

The rows named are `t.Run` names in `bd/bdtest/contract.go`.

| Helper | Row owed | Why |
|---|---|---|
| `NewSignalWithRef` → `Create{ExternalRef}`, and `CarrierOf` → `List{ExternalRef}` | **"a create's external ref reads back on the bead through Show and List"** | `CarrierOf` matches on the field it reads back, `c.ExternalRef == ref` (`bd/bd.go:366`), not only on the filter. The existing row "list filters by ids, label pattern and external ref" (`contract.go:97-110`) creates with `ExternalRef` but compares ids only. No row asserts `b.ExternalRef` (`grep -n '\.ExternalRef' bd/bdtest/contract.go` prints nothing). The cli parses `external_ref` (`bd/succession.go:1104,1127`), and the fake copies it (`bdtest.go:621`), but nothing holds the two to the same answer. |
| `Retire` → forced `Close` + `Supersede` | none new | "a forced close closes an open bead that has an open blocker or an open child" (`contract.go:939`); "a second close of a closed bead leaves the first reason, plain and forced" (`:279`); the "supersede lays a supersedes edge …" family, including "an already-closed old keeps its reason and gets the edge", "an other-type edge refuses it and leaves old open" and "a repeat is a no-op success" (`:615-679`); "a plain close of a blocked bead is refused but supersede is not" (`:903`); "show of an unknown id is not found" (`:50`) for the `newID` check. |
| `forceClose` | none new | `:939` and `:279`. The row phase 9's doc said was owed has since landed. |
| `casClaim` | none new | "claim takes an open bead and refuses a second claim" (`ErrClaimedSince`, `:439`); "claim of a bead held by another is a HeldError" (`:537`). These are the two refusals `withdraw/withdraw.go:565` reads. |
| `unclaim` | none new | The unclaim rows (`:462-554`). |
| `releaseChain` | none new | "SetField Parent re-parents a bead and an empty value clears its parent, and Show reads both back" (`:344`). |
| `listAll` | none new | "list default status set is every non-closed status" / an `All` read (`:56`). |
| `ShowBead`, `showBead` ×2 | none new | "show reads a created bead", "show of an unknown id is not found" (`:42,50`). |
| `addStamp` | none new | "labels add and remove" (`:555`). |
| `graphDir` (root) | none new | "graph dir resolves an in-graph dir to the graph's path and outside one is a NoGraphError" (`:924`). The row phase 9's doc made conditional has since landed. |
| `draftsOf`, `dropDrafts` (§1.3) | none new | "list filters by an exact label" (`:129`); "a read-then-write under a held claim sets a field, reopens and deletes" (`:299`); "UnsetMetadata removes only that key" (`:403`). |

## 5. Counts

All counts are at `f708e967`:

- **The 13 bindings:** withdraw 5, jira 3, contexts 2, robin 1, sanji 1, root 1.
- **12 are Core-only:** each is a remove-the-var change to a direct `bd.X` call with no
  Core change. withdraw `unclaim` reaches the CLI only through the actor probe, which
  bdtest pins.
- **1 is CLI-reaching:** jira `NewSignalWithRef` runs a raw `bd create`. It becomes
  `createUnparented(...)` over the existing `Core.Create`, with no new Core method.
- **Exported seams written from other packages' tests:** 4 (`jira.NewSignalWithRef`,
  `jira.CarrierOf`, `jira.Retire`, `contexts.ShowBead`), stubbed in the root, withdraw,
  tui and session tests (§1.2).
- **Direct calls that reach bd:** 2 in withdraw (`draftsOf`'s `bd.Drafts`, and
  `dropDrafts` through `session.DropDraftsWith`) and 2 in root (`bd.Unclaim` and
  `bd.Actor`). All of them are Core-only or sanctioned.
- **Contract rows:** 1 owed (ExternalRef read-back). Both rows phase 9's doc called owed
  or conditional (forced close, graph dir) are now at `contract.go:939,924`.

## Open questions / gaps

- **Where `contexts.ShowBead`'s outside stubs go.** Four other packages' tests write the
  var (§1.2). The tests research (sibling bead "Which withdraw, jira, contexts, robin and
  sanji tests reach a bd var or bd itself…") owns which of them seed a fake instead.
- **Write classes** for `releaseChain`'s nil-Serializer read-then-write, withdraw's
  claim-less force-closes, and `Retire`'s Show-then-close-then-supersede on a bead other
  than the caller's own. These belong to the sibling write-site and write-class beads,
  not to this doc.
- **bd's own `run`-stubbing tests** for `NewSignalWithRef` and `CarrierOf`
  (`bd/succession_test.go:1122-1150`) need a new home once the create moves. I did not
  check whether the root `bdvars_test.go` or the planned module scan reads bd's test
  files. The scan is ruled to read non-test files only (Chart Notes).
- **`session.DropDraftsWith` and `contexts.RepoDirOf`** are seams that withdraw holds
  into other packages. I traced `DropDraftsWith` to Core-only helpers. I did not trace
  every other package withdraw calls (`liveness`, `forge`, `git`).
- **Argv not probed.** I read every CLI argv here from source. None was captured under a
  sealed-CLI probe, and I did not run the real-bd contract leg.
