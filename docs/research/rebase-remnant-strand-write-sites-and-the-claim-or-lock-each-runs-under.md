# Rebase, remnant and strand write sites: the claim or lock each runs under, and which touch a bead other than the one held

Status: Research (input to the grilling "What write class does each rebase and remnant write to a bead other than its own take?" and the Spec of Chart "rebase and remnant reach bd only through bd.Core, their tests on the floor, and the bd var scan catches bd funcs inside package-level literals", mc-5bg93.51)
Date: 2026-12-04
Bead: mc-5bg93.51.3

## Purpose

This is the per-site write table for `rebase.Request`, `remnant.Drop`, `remnant.Offshoot`
and `remnant.Respin`, laid out like
`docs/research/withdraw-jira-contexts-write-sites-and-the-claim-or-lock-each-runs-under.md`,
the research behind ADR 0466 (mugicrew-withdraw-jira-contexts-write-sites-are-ruled-per-site…).
It covers respin.go's direct bd calls and the strand helpers remnant reuses
(`SweepUnstarted`, `StrandedChildren`). For each bd write it records:

- the site (file:line) and the bd call;
- whether it is one call, or a read followed by a write;
- the bead it writes, and the bead its deciding read reads;
- what is held when it runs, for each caller: the root verbs (`rebase_verb.go`,
  `remnant_verb.go`) and the TUI (`requestRebase` in `tui/graphforms.go`,
  `runRemnantDrop` in `tui/remnantrow.go`). The tui research doc lists those two as "not
  traced" (`docs/research/tui-write-sites-and-the-claim-or-lock-each-runs-under.md:168-169`).

§8 also covers `strand.File`, which jinbe and nami call, and asks whether an ADR already
rules each of its writes.

It rules nothing. The grilling does that.

Method: I read the code at this effort branch's tip, `0bf6cdaa`. Paths are relative to
`apps/mugicrew/`. I ran nothing against bd and ran no test.

## 1. The rule, and the bd helpers these packages reach

- **The write classes.** From `bd.Core`'s doc comment: "a commutative or idempotent write
  takes none either (AddEdge, RemoveEdge, Supersede, AddLabels, AddComment, Close)"; "a
  single insert takes none (Create), or the Serializer of its read-then-create (ADR 0413)";
  "a CAS write takes its guard"; "a read-then-write takes the Serializer it runs under
  (SetField, Delete, Reopen)"; "Batch is atomic" (`bd/core.go:14-21`). ADR 0070
  (mugicrew-one-bd-write-rule) §1 lists the commutative store calls as "`--add-label`, label
  remove, `dep add`, `close`" (`docs/adr/0070-…:24-25`). ADR 0103 amends the serializer list
  to "the claim on the container, the predecessor or the creator bead, or the land lock"
  (`docs/adr/0103-…:63-64`). ADR 0380 §3 gives `bd.UnderClaim(id)` the same three roles
  (`docs/adr/0380-…:36`).
- **A nil Serializer on Create.** ADR 0413 §1: "`CreateSpec.Serializer` is optional. nil is
  a plain single insert". The fake checks a Serializer only when one is given
  (`bd/bdtest/bdtest.go:584-585`). `Successor.Serializer` is copied onto the CreateSpec
  (`bd/succession.go:41,407,425`).
- **A session's claim.** ADR 0459 (mugicrew-root-read-then-write-sites-are-ruled-per-site…)
  §1: "A session's claim serializes only what its holder alone writes: its own bead, and the
  creates, deletes and publishes of its own Drafts". §2: "A hand-run site takes one class,
  whoever runs it."
- **The helpers reached, and their bodies:**
  - `bd.SpawnChildIfAbsent(parent, s)`: reads `childBeads`. For a chart-conflict it also sets
    aside blocked sweeps. If an open child of `s.Kind` exists it returns it; otherwise
    `core.Create(childSpec)`, then `core.AddEdge(sweep, id, "blocks")` for each set-aside
    sweep (`bd/succession.go:884-916`);
  - `bd.SpawnSuccessorIfAbsent(pred, s)`: `SuccessorOf` read, then `core.Create`
    (`bd/succession.go:580-598`);
  - `bd.SpawnChild(parent, s)`: `core.Create`, with "the caller owns idempotency"
    (`bd/succession.go:1066-1075`);
  - `bd.SpawnRemnantIfAbsent(container, …, s)`: `RemnantOf` read, then `core.Create` under
    `s` (`bd/remnant.go:33-58`);
  - `bd.Blocks(blocked, blocker)` = `addEdgeIfAbsent`: a `depTargets` read, then
    `core.AddEdge` (`bd/pivot.go:47-56,125`);
  - `bd.Unpause(id, cause)` = `core.RemoveLabel` (`bd/bd.go:979-981`);
  - `bd.AddLabel` = `core.AddLabels` (`bd/bd.go:880`);
  - `bd.AppendLines(id, lines…)`: `WithLandLock`, then `Show` and `appendMissing`, then
    `SetDescription(id, body, land)` (`bd/remnant.go:60-77`). Its doc comment: "The body has
    independent writers (a carrying child, jinbe's sweep, an exit), so the read-then-write
    runs under the land lock as its Serializer". The token is a `LockSer`
    (`bd/core.go:203-209`);
  - `bd.ForceCloseAll` = `core.Close(ids, reason, true)` (`bd/pivot.go:437`); `bd.Close` =
    `core.Close([id], reason, false)` (`bd/succession.go:1214`);
  - `bd.Supersede(old, new)`: reads edges, may `core.RemoveEdge`, then `core.Supersede`
    (`bd/pivot.go:232-249`);
  - `bd.CarryOrdering(pred, succ)`: a `core.Edges` read, then `core.AddEdge(d.ID, succ, type)`
    on each unclosed `blocks`/`conditional-blocks` dependent (`bd/succession.go:754-780`);
  - `bd.Publish` / `bd.PublishAll(creator, edges, closings)`: a `Drafts(creator)` read, one
    `core.Batch` (the edges, every Draft to open, then the closes), then a best-effort
    `core.RemoveLabel` of `drafted-by` (`bd/draft.go:74-107`);
  - `bd.NewRemnantOffshoot`: `run(…create… --deps discovered-from:<remnant>)`, **the raw
    CLI**, not `core.Create` (`bd/remnant.go:141-145`);
  - `bd.Update(id, args)`: `run("update", id, args…)`, **the raw CLI** (`bd/bd.go:1015-1029`).

## 2. The site list, and how it was built

I read every non-test line of `rebase/rebase.go`, `remnant/remnant.go`,
`remnant/respin.go` and `strand/file.go`. I followed each `Seams`/`RespinSeams` field to
its `Real`/`RealRespin` binding (`rebase/rebase.go:65-93`; `remnant/remnant.go:40-74`;
`remnant/respin.go:47-75`) and each bd helper to its body (§1). That gives rows 1-29 below,
plus S1-S6 for `strand.File` (§8).

These are reads only, named so the list is closed: `Request`'s `Show`, `HasBranch`,
`Landed`, `Base`, `Head`, `IsAncestor`, `Members`, `FindOpenMR`
(`rebase/rebase.go:102-156,186,201`); `take`'s `Show`, `OpenBlockers`, `Landed`,
`OpenChildren` via `StrandedChildren`, `OpenPivots` (`remnant/remnant.go:97-149,173`);
`refuseRespin`/`HasRespin` (`remnant/remnant.go:247-256`); `Renumbers`, `Moves`, `SpecOf`,
`InitiativeOf`, `RespinOf`, `SupersededBy`, `Children` (`remnant/respin.go:178-262,511,538,576`).

These are not bd writes, so they are outside the table: `Drop`'s `DeleteBranch`
(`remnant/remnant.go:279`); respin's `Seed`, `Cut`, `Adopt`, `CopyRef`
(`remnant/respin.go:312,317,602,365`); `eventlog.RecordCarry` (`remnant/respin.go:69`); and
the fetches (`rebase/rebase.go:126,131`; `remnant/respin.go:55`).

## 3. Callers and what each holds

- **`rebase.Request`.** There are two callers:
  - `mugicrew rebase <container>` (`rebase_verb.go:30`). It refuses any agent session first:
    "a requested rebase is human-only" (`rebase_verb.go:21-25`). It runs from a human's shell
    with no claim, no lock and no hold.
  - The TUI's New-menu `r` row, `rebaseRequest` (`tui/graphforms.go:470-486`). It calls
    `requestRebase` = `rebase.Request(rebase.Real, id)` (`tui/graphforms.go:35`) inside
    `startAct` → `startWrite` (`tui/live.go:1123-1134,1148-1154`). Its only guard is
    `refusePending`, an in-process map of this TUI's pending writes (`tui/live.go:1167-1173`).
    No claim, lock or hold is taken.
- **`remnant.Drop`.** There are two callers:
  - `mugicrew remnant <id> drop` (`remnant_verb.go:29-30`). Nothing in the verb refuses an
    agent (`remnant_verb.go:21-37`), but both Remnant prompts say "**Never run `drop`**"
    (`nami/prompts/remnant.md:80`, `zoro/prompts/remnant.md:80`). So by prompt it is a human's
    shell verb, under no claim.
  - The TUI's `X` on a Remnant row, `dropRemnantKey`, a confirm dialog that calls
    `runRemnantDrop` = `remnant.Drop(remnantSeams, id)` (`tui/remnantrow.go:27-29,154-185`). It
    is refused while the Remnant is closed, blocked, or "has a live session"
    (`tui/remnantrow.go:141-151`; ADR 0409 (mugicrew-a-remnant-row-waits…) point 6: "so a drop
    can't race an offshoot or respin the session is running"). It also has `startWrite`'s
    in-process guard. No claim is taken, and a Remnant claimed by a dead session is not
    refused by any of these checks.
- **`remnant.Offshoot`, `remnant.Respin`.** The only caller is `mugicrew remnant <id>
  offshoot|respin` (`remnant_verb.go:31-34`). The TUI has no binding for either
  (`grep 'remnant\.(Drop|Offshoot|Respin)\('` over non-test Go prints only
  `remnant_verb.go:30,32,34` and `tui/remnantrow.go:29`). The Remnant's HITL session (Nami's
  for a Chart Remnant, Zoro's otherwise, ADR 0434 (mugicrew-a-chart-remnant-is-a-child…) point
  2) runs it on the human's yes (`nami/prompts/remnant.md:72-78`;
  `zoro/prompts/remnant.md:72-78`). That session was launched under the Remnant's claim: the
  TUI launch does `bd.Claim(b.ID)` for every kind but a Surgery or a resumed Errand,
  Discussion or Checkup (`tui/actions.go:193-199`). A human can also run these from a shell
  under no claim; per ADR 0459 §2 the class is the same either way.

Columns below: **Shape** is "one call" or "read → write". **Writes** is the bead the write
lands on. **Reads** is the bead the deciding read reads. **Held** is what is held at the
write, per caller (§3). **Own** means the bead the caller holds (the Remnant, for a session
exit); **other** means any other bead.

## 4. `rebase.Request`

All four rows run with **nothing held**, from either caller (§3).

| # | Site | Shape | Writes | Reads | Class today |
|---|---|---|---|---|---|
| 1 | `Spawn(c.ID, succ)` = `bd.SpawnChildIfAbsent`: the requested Conflict (Checkpoint) or chart-conflict (Chart) (`rebase/rebase.go:157-165`) | read → create. The open-child-of-kind read (`bd/succession.go:885-897`) decides whether to create. The git reads before it decide whether to file at all (`rebase/rebase.go:135-156`). | **other**: a new child of container `c` | `c`'s children | **read-then-create with nil Serializer**: `succ` sets none (`rebase/rebase.go:157-160`), so it is a plain insert under ADR 0413 §1. The guard has another writer: jinbe's `spawnConflict` spawns a container's rebase Conflict under `UnderClaim(containerID)` (`jinbe/jinbe.go:2755,2778-2781`). Request does not hold that claim. |
| 2 | inside row 1 for a chart-conflict: `core.AddEdge(sweep, id, "blocks")` on each open sweep chart-conflict that still has an open blocker (`bd/succession.go:893-897,909-913`) | read → write. The set-aside read picks the sweeps. | **other**: a respin Chart's sweep chart-conflict | `c`'s children and their blockers | commutative `dep add` (ADR 0070 §1). |
| 3 | `edgeBehindMainline`: `AddBlocker(k.ID, rebaseID)` = `bd.Blocks` for each member that is open and labelled `paused:behind-mainline` (`rebase/rebase.go:200-212`), Checkpoint only (`:180-184`) | read → write: the `Members` read and the label filter, then `addEdgeIfAbsent`'s own edge read | **other**: a Checkpoint member. `Open()` is open, in_progress or deferred (`bd/succession.go:272-274`). | the Checkpoint's children | commutative `dep add`. The comment fixes the order as "edge before lift, so a crash between the two leaves the Build held, never free" (`rebase/rebase.go:197-199`). |
| 4 | `Unpause(k.ID, behind-mainline)` = `core.RemoveLabel` (`rebase/rebase.go:213`; `bd/bd.go:979-981`) | read → write, decided by row 3's read | **other**: the same member | as row 3 | commutative label remove (ADR 0070 §1, §3: "Each unpause removes only its own cause"). |

## 5. `take` / `takeFor`: shared by Drop, Offshoot and Respin

`take` runs first in every exit (`remnant/remnant.go:265,299`; `remnant/respin.go:191`).
**Held:** for a session exit, the Remnant's claim (§3). For a CLI drop, TUI drop, or a
hand-run offshoot or respin, nothing.

| # | Site | Shape | Writes | Reads | Class today |
|---|---|---|---|---|---|
| 5 | `Block(rem.ID, k.ID)` for each stranded child that is `Running` (`remnant/remnant.go:137-148`) | read → write. `StrandedChildren(OpenChildren, landed)` (`:133`) and `Running` (status in_progress, an assignee, or paused, `strand/file.go:175-177`) decide it. | the Remnant (own) gains a `blocks` edge on child `k` | the landed container's children (other) | commutative `dep add` |
| 6 | `Block(rem.ID, p.ID)` for each open pivot on the landed container (`remnant/remnant.go:149-160`) | read → write (`OpenPivots`) | the Remnant (own) | the landed container's pivots (other) | commutative `dep add` |
| 7 | `SweepUnstarted` → `AppendLines(rem.ID, lines…)` for each non-running child (`remnant/remnant.go:161`; `strand/file.go:227-242`) | read → write, inside the helper | the Remnant's body (own) | the Remnant's body, and row 5's children read | **read-then-write under the land lock**, taken inside `bd.AppendLines` (`bd/remnant.go:64-77`) |
| 8 | `SweepUnstarted` → `ForceCloseAll(swept, "obsolete: … carried by <remnant>")` (`strand/file.go:243-246`) | read → write: one force close over the ids that row 5's read found not running | **other**: the landed container's unstarted children | the landed container's children | commutative close in one call (ADR 0070 §1). The `Running` filter comes from the earlier `OpenChildren` read. Whether anything can claim a child of a landed container between that read and this close was not traced. |
| 9 | `recordStranded` → `AppendLines(rem.ID, …)`, only when `record` and the landed container is a Chart (`remnant/remnant.go:168-171,183-214`). Drop and Offshoot pass `record = true` (`:91`); Respin passes `false` (`remnant/respin.go:191`). | read → write | the Remnant's body (own) | the Remnant body's `Landed-tip`/`Stranded` lines, git, and `Show` of each stranded bead (`:202`) | read-then-write under the land lock, inside `AppendLines` |

## 6. Drop and Offshoot

**Held:** for Drop, nothing from either caller (§3). For Offshoot, the Remnant's claim when
the session runs it, and nothing when it is hand-run.

| # | Site | Shape | Writes | Reads | Class today |
|---|---|---|---|---|---|
| 10 | `closeErrands(s, rem, "dropped"\|"offshoot")`: for each `Errand:` id on the Remnant, `Show(e)`, then `Close(id, "obsolete: … by <remnant>")` if unclosed (`remnant/remnant.go:225-242`), from Drop (`:284`) and Offshoot (`:322`) | read → write | **other**: a before-land Errand | the Remnant body, and the Errand's status | commutative close (`bd.Close`, non-force, `bd/succession.go:1214`). The read only skips a close that is already done. |
| 11 | Drop: `Close(rem.ID, "dropped")` (`remnant/remnant.go:287`) | one call | the Remnant (own) | none | commutative close |
| 12 | Offshoot: `FindOffshoot(rem.ID, title)`, then `NewOffshoot(title, body, rem.ID)` if none (`remnant/remnant.go:312-321`) | read → create. The title guard is `RemnantOffshootTitled` (`bd/remnant.go:148-157`). | **other**: a new Signal, discovered-from the Remnant, and "no Draft" (`bd/remnant.go:139-140`) | Signals discovered-from the Remnant | **read then an unguarded raw-CLI insert**: `bd.NewRemnantOffshoot` calls `run`, not `core.Create` (`bd/remnant.go:141-145`), so it carries no Serializer and bypasses the core seal. The guard's only writer found is another offshoot of the same Remnant. The Signal is not a Draft, so ADR 0459 §1's creator role does not cover it. |
| 13 | Offshoot: `Close(rem.ID, "offshoot: <signal>")` (`remnant/remnant.go:325`), the commit point ("the close is the commit point", `:293-294`) | one call | the Remnant (own) | none | commutative close |

## 7. Respin (respin.go)

**Held:** the Remnant's claim when the session runs it, and nothing when it is hand-run
(§3). Rows 5-8 run first, through `takeFor(…, false)`. The respin container `cpID` is born
a Draft of the Remnant (`DraftedBy: rem.ID`, `remnant/respin.go:273`). Its members are
created by `SpawnChild` with no `DraftedBy`, so they are not Drafts
(`bd/succession.go:424`, `Deferred: s.DraftedBy != ""`).

| # | Site | Shape | Writes | Reads | Class today |
|---|---|---|---|---|---|
| 14 | `SpawnRespin(rem.ID, succ)` = `bd.SpawnSuccessorIfAbsent`, when `RespinOf` found none (`remnant/respin.go:229,261-284,134-137`) | read → create (`SuccessorOf` caused-by read, `bd/succession.go:581-587`) | a new respin Checkpoint or Chart, a **Draft of the Remnant** | the Remnant's caused-by successors | **read-then-create with nil Serializer**: `succ` sets none (`remnant/respin.go:266-274`). The bead is a Draft the Remnant creates, which is the creator role ADR 0459 §1 gives a session's claim. No `UnderClaim` is passed. |
| 15 | `Stamp(cpID)` = `bd.AddLabel(id, chart:defogged)`, Chart only, when nothing is re-filed and no moves landed (`remnant/respin.go:65,292-296`) | read → write, decided by `chartRefileSet` and `landedRenumberMoves` | the respin Chart (a Draft of the Remnant) | the old children, and the Renumbers | commutative label add |
| 16 | `replayConflict`: `existingReplayConflict` read, then `NewMember` = `bd.SpawnChild` (`remnant/respin.go:665-680`) | read → create | **other**: a new member of `cpID`, not a Draft | `cpID`'s children | **read-then-create with nil Serializer** |
| 17 | `refile` → `memberFor`: `Children(cpID)` read and a title/kind match, else `NewMember` (`remnant/respin.go:575-593`), reached only when `SupersededBy(old)` is empty (`:538-543`) | read → create | **other**: a new member of `cpID` | `cpID`'s children, and the old child's supersedes edge | **read-then-create with nil Serializer** |
| 18 | `refile`: `Block(newID, blocker)` when a replay conflict exists (`remnant/respin.go:548-552`) | read → write (`addEdgeIfAbsent`) | **other**: the new member | its edges | commutative `dep add` |
| 19 | `refile`: `Supersede(oldID, newID)` (`remnant/respin.go:553`) | read → write inside `bd.Supersede` (edge reads, maybe `RemoveEdge`, then `core.Supersede`) | **other**: the old, closed child of the landed container | the old child's edges | idempotent supersede (`bd/core.go:17`) |
| 20 | `adopt`: on `git.ErrNoCutRef`, `AppendLines(newID, "Cherry-pick source: …")` (`remnant/respin.go:598-611`) | read → write | **other**: the new member's body | its body | read-then-write under the land lock, inside `AppendLines` |
| 21 | `chartAdoptLegs`: `AppendLines(newID, "Adopted: …")` when adopted, Chart only (`remnant/respin.go:616-622`) | read → write | **other**: the new member's body | its body | land lock, inside `AppendLines` |
| 22 | `chartAdoptLegs` → `CopyNotes(old, new)` = `copyNotes`: `bd.Show(old)`, then `bd.Update(new, --notes …)` (`remnant/respin.go:79-86,623`) | read → write, where the read is of a **different** bead from the one written | **other**: the new member's notes field | the old, closed child's notes | **a whole-field write through the raw CLI** (`bd update --notes`, `bd/bd.go:1015-1029`) with no Serializer, bypassing `core.SetField`. The comment says "Setting the same text twice changes nothing, so a re-run after a crash is safe" (`remnant/respin.go:77-78`). |
| 23 | `respinChartLegs`: `Block(cpID, b.ID)` for each open blocker of the landed Chart (`remnant/respin.go:354-364`) | read → write (`OpenBlockers`) | the respin Chart (a Draft of the Remnant) | the landed Chart's blockers (other) | commutative `dep add`. "reachable only for a blocker added after take" (`:359`). |
| 24 | `respinChartLegs` → `CarryOrder` = `bd.CarryOrdering(landed, cpID)` (`remnant/respin.go:67-70,368`; `bd/succession.go:754-780`) | read → write | **other**: each unclosed `blocks`/`conditional-blocks` dependent of the landed Chart gains an edge onto `cpID` | the landed Chart's dependents | commutative `dep add`. Each AddEdge refusal that bd classifies is skipped (`bd/succession.go:770-775`). |
| 25 | `carryErrands`: `Show(e)`, then `Block(cpID, e)` for each unclosed `Errand:` (`remnant/respin.go:697-711`), Checkpoint only (`:341`) | read → write | the respin Checkpoint (a Draft of the Remnant) | the Errand's status (other) | commutative `dep add` |
| 26 | `fileSweep` (from `sweepMoves`, Checkpoint, or `sweepChart`, Chart): `Children(cpID)` read, `NewMember` of the sweep if none, a re-read, then `Block(sweep, k)` on every other member (`remnant/respin.go:776-807`) | read → create, then read → write | **other**: a new sweep member, and its edges | `cpID`'s children | **read-then-create with nil Serializer**, then commutative `dep add`s |
| 27 | Checkpoint: `Publish(rem.ID, "respun: <cp>")` = `bd.Publish(rem, nil, &Closing{rem})` (`remnant/respin.go:139-144,347`) | read → batch: `Drafts(rem)`, then one `core.Batch`, then a best-effort `RemoveLabel` (`bd/draft.go:85-107`) | the Remnant's Drafts (the respin), opened, and the Remnant (own), closed | the Remnant's Drafts | **atomic batch** (`bd/core.go:21`), the commit point (`remnant/respin.go:139-140`). Everything it writes is the Remnant or its own Drafts. |
| 28 | Chart: `PublishChart(rem.ID, landed.ID, "respun: <cp>")` = `publishChartRespin`: `bd.Show(landed)`, then `bd.PublishAll(rem, [landed supersedes cp], [close rem, close landed if unclosed])` (`remnant/respin.go:115-132,339`) | read → batch | the Remnant's Drafts, the Remnant (own), and **other**: the landed Chart (closed, and given a supersedes edge) | the landed Chart's status | atomic batch. The read only decides whether the landed Chart's close joins the batch. |
| 29 | `RemoveLabel(ids, drafted-by:<rem>)` after rows 27 and 28 (`bd/draft.go:102-104`) | one call, error dropped | the just-published beads | none | commutative label remove. Its doc says "a leftover label is harmless" (`bd/draft.go:70-71`). |

## 8. `strand.File` (jinbe and nami)

**Callers and the claim each passes.** `strand.File` takes the Serializer as a parameter
and uses it only for the spawn. Its doc comment says "claim serializes the spawn: the
dispatched bead's" (`strand/file.go:39-41,81`). It runs in three places:

- jinbe's landed-container leg passes `container.ID` (`jinbe/jinbe.go:307`), wrapped as
  `bd.UnderClaim(claimID)` (`jinbe/remnant.go:20-24`);
- jinbe's Landing leg for a Workspace Chart passes `l.ID`, the Landing (`jinbe/jinbe.go:704`);
- nami's late Chart re-run passes `bd.UnderClaim(chart.ID)` (`nami/nami.go:899,1457-1458`).

Where the claimed bead stands relative to the Remnant:

- A Checkpoint's Remnant is "an unparented kind:remnant leaf related to it". It is
  discovered-from the Landing when there is one, and it has no caused-by edge
  (`bd/remnant.go:26-32,38-47`; `successorSpec("", …)`).
- A Chart's Remnant is a child of the Chart (ADR 0434 point 1).

| # | Site | Shape | Writes | Reads | Held | Ruled by an ADR? |
|---|---|---|---|---|---|---|
| S1 | `bd.SpawnRemnantIfAbsent(cp, Title(cp), header, raiser, claim)` when there is no Remnant yet and work is stranded (`strand/file.go:42-84`; `bd/remnant.go:33-58`) | read → create (`RemnantOf`) | a new Remnant (other) | the container's related and child Remnants | the claim the caller passes: the Checkpoint's, the Landing's, or the Chart's | **No per-site ruling.** No ADR names `strand.File`, `fileRemnant`, `fileChartRemnant` or `SpawnRemnantIfAbsent` (`grep -rln` over `docs/` finds them only in `docs/bead-lifecycle.md` and three research docs). Against ADR 0103's roles (container, predecessor, creator): nami's Chart claim is the Remnant's container, since the Remnant is the Chart's child. jinbe's Landing claim fits none of the roles: the Remnant is not the Landing's child, successor or Draft. jinbe's Checkpoint claim is a `related` edge only, so it fits none either. ADR 0413 §5 adds `Successor.Serializer` but names only `SpawnSurveyIfAbsent`. |
| S2 | `bd.Blocks(rem.ID, k.ID)` for each `Running` stranded child (`strand/file.go:85-91`) | read → write | the Remnant | the container's children | as S1 (not passed) | **By class only**: commutative `dep add`, ADR 0070 §1. ADR 0409's Consequences describe the behaviour ("Jinbe's Remnant filing adds blocks edges from running children", `docs/adr/0409-…:46`), not a write class. |
| S3 | `SweepUnstarted(bd.AppendLines, …)` → `AppendLines(rem.ID, …)` (`strand/file.go:92`) | read → write | the Remnant's body | its body | the land lock, inside `bd.AppendLines` | **By the helper's own Serializer.** ADR 0430 (mugicrew-jinbe-s-multi-writer-bodies-take-the-land-lock…) §1 names the land lock as "what `AppendLines` (Remnant) … use[s]" (`docs/adr/0430-…:21-22`). ADR 0462 (mugicrew-session-write-sites-are-ruled-per-site…) §3 row 17 rules session's `carryToRemnant` `AppendLines` as "the land lock, inside `bd.AppendLines`". Neither lists strand's call, but the lock is in the helper, so every caller takes it. |
| S4 | `SweepUnstarted` → `bd.ForceCloseAll(swept, reason)` (`strand/file.go:92`; `:246`) | read → write | **other**: the container's unstarted children | the container's children | as S1 (not passed) | **By class only**: commutative close, ADR 0070 §1 |
| S5 | `bd.Blocks(rem.ID, p.ID)` for each open pivot (`strand/file.go:95-99`) | read → write | the Remnant | the container's pivots | as S1 (not passed) | By class only, as S2 |
| S6 | `bd.AppendLines(rem.ID, "Errand: …")` for each before-land Errand, Checkpoint only (`strand/file.go:61-72,100-104`) | read → write | the Remnant's body | the container's blockers, and the Remnant's body | the land lock, inside `AppendLines` | as S3 |

**Unruled strand write: S1 only.** S2-S6 are commutative calls (ADR 0070 §1's list) or go
through `AppendLines`, whose land lock ADR 0430 §1 and ADR 0462 §3 row 17 already name. S1
is a read-then-create under a caller-chosen claim, and no ADR rules that site. Of its three
callers, only nami's Chart claim matches one of ADR 0103's roles (the container).

## 9. Which writes touch a bead other than the one the caller holds

"Own" is the Remnant for a session exit. rebase and drop hold nothing, so every bead they
write is "other" to them. The table below lists the rows whose written bead is neither the
Remnant nor one of the Remnant's own Drafts.

| Row | Bead written | Caller | Held | Class today |
|---|---|---|---|---|
| 1 | a new Conflict / chart-conflict under an open container | `rebase` (human), TUI `r` | nothing | read-then-create, nil Serializer. The guard's other writer (jinbe `spawnConflict`) takes the container's claim. |
| 2 | a parked sweep chart-conflict's `blocks` edge | as row 1 | nothing | commutative |
| 3, 4 | a paused Checkpoint member's edge and `paused:` label | as row 1 | nothing | commutative |
| 8 | the landed container's unstarted children (force-closed) | drop (CLI, TUI), offshoot, respin | the Remnant's claim for a session exit, else nothing | commutative close, decided by an earlier read |
| 10 | a before-land Errand (closed) | drop, offshoot | as row 8 | commutative close |
| 12 | a new offshoot Signal | offshoot | the Remnant's claim, or nothing | read then a raw-CLI insert with no Serializer |
| 16, 17, 26 | new members of the respin container (not Drafts) | respin | as row 12 | read-then-create, nil Serializer |
| 18 | a new member's `blocks` edge | respin | as row 12 | commutative |
| 19 | the old closed child's supersedes edge | respin | as row 12 | idempotent |
| 20, 21 | a new member's body | respin | as row 12, plus the land lock | read-then-write under the land lock |
| 22 | a new member's notes | respin | as row 12 | raw-CLI whole-field write, read of another bead, no Serializer |
| 24 | the landed Chart's dependents' edges | respin (Chart) | as row 12 | commutative |
| 28 | the landed Chart (closed, and given a supersedes edge) | respin (Chart) | as row 12 | atomic batch, decided by a read |
| 29 | the published beads' `drafted-by` label | respin | as row 12 | commutative |

Rows 5, 6, 7, 9, 11, 13 write the Remnant. Rows 14, 15, 23, 25 write the respin container
(a Draft of the Remnant). Row 27 writes the Remnant and its Drafts only.

## 10. Row counts by class

| Class | Rows | Count |
|---|---|---|
| single commutative or idempotent call, possibly decided by a read | 2, 3, 4, 5, 6, 8, 10, 11, 13, 15, 18, 19, 23, 24, 25, 29 | 16 |
| read-then-write under the land lock (inside `AppendLines`) | 7, 9, 20, 21 | 4 |
| read-then-create with nil Serializer | 1, 14, 16, 17, 26 | 5 |
| read then raw-CLI insert, no Serializer | 12 | 1 |
| raw-CLI whole-field write, no Serializer | 22 | 1 |
| atomic batch | 27, 28 | 2 |

By function: `rebase.Request` 1-4; `take` 5-9 (9 only for Drop and Offshoot); Drop 10, 11;
Offshoot 10, 12, 13; Respin 14-29. `strand.File` S1-S6, of which S1 is unruled.

## Open questions / gaps

- **Row 1, rebase's nil spawn against jinbe's claimed one.** jinbe spawns a container's
  Conflict under the container's claim (`jinbe/jinbe.go:2778-2781`). Request spawns it with
  nil while holding nothing. I did not trace whether nami or another site spawns a Chart's
  chart-conflict under a claim, so I cannot say whether the Chart side has the same split.
  No ADR rules this site. ADR 0262 (mugicrew-a-requested-rebase-is-a-human-filed-conflict-variant…)
  makes it human-only, and ADR 0423 §1 puts shell verbs outside the contract. The TUI `r`
  row is a keypress, which ADR 0438 (mugicrew-tui-keypress-writes-are-ruled-per-site…) Context says is not a shell verb, and its §2 does not
  list it.
- **Rows 3-4 write members a dispatcher may hold.** `Open()` includes in_progress
  (`bd/succession.go:272-274`). Both writes are commutative, but I did not trace whether a
  member paused behind-mainline can be claimed at the same time.
- **Row 8 / S4's force close after a stale `Running` read.** If a child is claimed between
  `StrandedChildren` and `ForceCloseAll`, it is force-closed under its claimant. I did not
  trace whether the loop can dispatch a child of a landed container.
- **TUI drop on a claimed Remnant with no live session.** `remnantXWhy` refuses on a live
  session (`tui/remnantrow.go:147`), not on a claim. A crashed session's claim does not stop
  `X`.
- **Rows 12 and 22 bypass `bd.Core`.** `NewRemnantOffshoot` and `bd.Update` call the raw
  `run`. Moving row 12 to `core.Create` (with a discovered-from Dep) and row 22 to
  `core.SetField(Notes, …)` was not checked against their other callers.
- **Rows 14, 16, 17, 26: does the Remnant's claim cover the respin's members?** Row 14's
  respin is a Draft of the Remnant, which is ADR 0459 §1's creator role. The members are
  non-Draft children of that Draft, and ADR 0459 §1 does not say whether they count. A
  hand-run respin holds no claim at all.
- **Row 28 closes the landed Chart**, a bead outside the Remnant's claim, inside an atomic
  batch. I did not trace the Chart's other closers at that moment.
- **S1, strand's spawn claim.** jinbe passes the Landing's or the Checkpoint's claim, and
  neither is one of ADR 0103's roles for the Remnant. Per the charting ruling that strand
  enters the Spec only through an unruled write, S1 is that write.
- **Not exercised.** I ran no seeded test and nothing against bd. Each row comes from
  reading the code path only.
