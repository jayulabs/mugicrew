# Session write sites: the claim or lock each runs under, and which touch a bead other than the session's own

Status: Research (input to the grilling "What write class does each session write to a bead other than its own take?" and the Spec of Chart "session reaches bd only through bd.Core, its tests seeding a bdtest graph", mc-5bg93.39)
Date: 2026-11-30
Bead: mc-5bg93.39.3

## Purpose

This doc is the per-site write table for the `session` package (`apps/mugicrew/session/*.go`,
non-test), in the shape of `docs/research/root-write-sites-and-the-claim-or-lock-each-runs-under.md`.
For every bd write the package makes, directly or through a bd helper, it records:

- the entry point, the file and line, and the bd call;
- who runs it, and the claim or lock held when the write runs;
- the helper's body, from the code, and whether it goes through `bd.Core` or the raw CLI;
- the write's class: CAS-guarded, single commutative call, plain insert, already
  serialized (the land lock or `UnderClaim`), or a read-then-write naming no serializer;
- which bead it touches: the session's own bead, one of its Drafts (what ADR 0459
  (mugicrew-root-read-then-write-sites-are-ruled-per-site…) §1 says its claim covers), or
  another bead (a Chart, a pivot, a host Checkpoint, a Remnant, a Conflict child, a new
  Signal);
- for another bead, who else writes it.

It rules nothing. The grilling rules each site.

Method: I read the code at this effort branch's tip (`c287e1b5`). Paths are relative to
`apps/mugicrew/`. I ran nothing against bd and ran no test.

## 1. The rule and what the session package holds

- ADR 0070 (mugicrew-one-bd-write-rule) §1's three classes and ADR 0380's typing of them
  are as the root doc's §1 records. `bd.Core`'s doc comment: "a commutative or idempotent
  write takes none either (AddEdge, RemoveEdge, Supersede, AddLabels, AddComment, Close)";
  "a CAS write takes its guard (Claim, Unclaim)"; "a read-then-write takes the Serializer
  it runs under (SetField, Delete, Reopen)"; "Batch is atomic" (`bd/core.go:14-21`).
  `Reopen`, `Delete`, `SetField`, `SetFields` and `UnsetMetadata` take a Serializer in the
  interface (`bd/core.go:47-60`).
- ADR 0459 §1: "A session's claim serializes only what its holder alone writes: its own
  bead, and the creates, deletes and publishes of its own Drafts (ADR 0070 §1's creator
  role). A verb run in a claimed session that writes a Chart, a sibling, or a guard on
  beads other writers touch is not serialized by that claim".
- The fake's check: a nil Serializer is refused ("no Serializer"); a `ClaimSer` passes only
  when the bead is `in_progress` and assigned to the test actor; `AcceptedRaceSer` is not
  checked (`bd/bdtest/bdtest.go:940-965`). `UnsetMetadata`, `Delete` and `Reopen` call that
  check (`bd/bdtest/bdtest.go:1051-1057,1071-1077,1093-1099`). The real cli ignores the
  Serializer (`bd/core.go:448-451,453-456,490-493`).
- **The package's only Serializer.** `grep -nE 'WithLandLock|Serializer|UnderClaim|UnderHold|AcceptedRace'`
  over the non-test session files prints one line:
  `session/tmux.go:679:	return bd.DeleteDrafts(creator, bd.UnderClaim(creator))`.
  No session file takes the land lock; the one helper it reaches that takes it inside
  itself is `bd.AppendLines` (row 17).
- **The package takes no claim.** It releases one (row 1). The claims it runs under are
  taken by its callers:
  - a HITL launch: the TUI claims before `startSession` = `session.Start`
    (`tui/actions.go:198-211`; `tui/live.go:64`), and `checkup <bead>` claims before
    `session.Start` (`checkup_verb.go:178,188`); `signal triage` claims before it
    publishes through `session.PublishDrafts` (`main.go:81,684`);
  - an AFK effort: `dispatch.Claim` takes the claim and the liveness hold
    (`dispatch/dispatch.go:602-612`).
- **When the claim is still held.**
  - AFK: `worktreeRun` runs the backstop (`dispatch/dispatch.go:479,492`) inside
    `Dispatch`'s call at `:294`, before `e.release(b)` (`:331,346`), which unclaims only a
    bead still `in_progress` (`:416-425`). So the backstop runs under the claim, unless the
    effort's tail already closed the bead.
  - HITL: `HitlRun` publishes, then `settle` releases a bead still `in_progress`
    (`session/hitlrun.go:347-349,218-222`), and only then runs `Backstop` for a tree on an
    effort branch (`session/hitlrun.go:358-372`). So a HITL effort's backstop writes run
    after the claim was released, or on a bead the session already closed.

## 2. The site list, and how it was built

`grep -nE '= bd\.\w+$'` over the non-test session files gives the bound vars:
`backstop.go:417-428,434` (`bd.NotBuiltNote`, `BehindMainlineReport`, `ChildrenOfKind`,
`Blocks`, `Pause`, `AddComment`, `SpawnOffshootSignalTitledIfAbsent`, `Close`, `Reopen`; and
`setDescription` over `bd.Update`), `hitlrun.go:60-66` (`Publish`, `Show`, `SuccessorOf`,
`Drafts`, `Unclaim`, `Update`, `TieDrafts`), `integrate.go:26` (`Unpause`),
`raisepublish.go:16-22` (`SpecOf`, `ChildrenOfKind`, `GateEdges`, `HasEdge`, `Comments`,
`AddComment`, `ClearMetadata`), `stranded.go:68-72` (`RemnantOf`, `AppendLines`,
`LandingsOf`). `tmux.go:678-680` wraps `bd.DeleteDrafts`. `hitlhook.go`, `follow.go`,
`nestedprefix.go` make no `bd.` reference (`grep -c` prints 0); `session.go`'s four are
reads and types.

Writers among them, and the package's one write through another package
(`luffy.OpenFallbackMR`, `hitlrun.go:143`), give the 22 rows below. The entry points and
their callers:

| Entry point | Callers |
|---|---|
| `PublishDrafts` (`hitlrun.go:86`), `settle` (`:213`) | `HitlRun`'s clean exit (`hitlrun.go:347-348`); `signal triage` (`main.go:81`) |
| `DropDrafts` / `DropDraftsWith` (`tmux.go:687-700`) | `Start` (`tmux.go:581`), `Drop` (`tmux.go:748`), the TUI's discussion drop (`tui/discussion.go:152`), `signal triage` (`main.go:80`), withdraw's cleanup (`withdraw/cleanup.go:52`) |
| `IntegrateIn` (`integrate.go:54`) | `mugicrew integrate`, run by an agent, the backstop's child or a human (`main.go:2205-2212`); `surgery end` (`franky/franky.go:107-111`) |
| `Backstop` (`backstop.go:67`) | AFK dispatch (`dispatch/dispatch.go:479,492`); `HitlRun` (`hitlrun.go:372`) |

Columns: **Held** is what is held when the write runs. **Bead** is own (the session's or
effort's bead), Drafts (drafted-by it), or other.

## 3. CAS-guarded single calls

| # | Site | Held | Helper body | Bead | Class |
|---|---|---|---|---|---|
| 1 | `settle`: `releaseClaim(bead)` (`hitlrun.go:218-222`) when the bead is still `in_progress` and not an Errand, Surgery, Discussion or Checkup | the launch's claim | `bd.Unclaim` = `core.Unclaim(id, Mine())` (`bd/succession.go:1558`) = one `bd unclaim --if-assignee` (`bd/core.go:431-434`) | own | **CAS-guarded release.** The status read only skips the call. |

## 4. The atomic publish batch

| # | Site | Held | Helper body | Bead | Class |
|---|---|---|---|---|---|
| 2 | `PublishDrafts`: `publish(bead, plan.edges, plan.closing)` (`hitlrun.go:87-90`) | HITL: the launch's claim. `signal triage`: its claim (`main.go:684`). | `bd.Publish` → `PublishAll`: `Drafts(creator)` read, then one `core.Batch(ops)`: the edges, an open per Draft, the closing (`bd/draft.go:74-100,116-131`) | **Drafts**, opened; **own**, the closing (`charted:`/`specced:`/`initiative:`, `pushed back:`/`seeded:`/`defogged:`, or `rerouted:`; `hitlrun.go:148,153-163,171-199`; `raisepublish.go:89-93`). **Other**, through the edges of a raise: `GateEdges` adds `<host Checkpoint> blocks <pivot>` and `<pivot> related <spec>` (`bd/pivot.go:99-112`), and each recorded merge adds `<merged-into pivot> caused-by\|discovered-from <creator>` on an existing pivot (`raisepublish.go:79-88`). | **atomic batch** (ADR 0070 §1's "a `bd batch` publish"). Every edge is filtered by a `HasEdge` read first (`bd/pivot.go:114-121`; `raisepublish.go:81-87`) because "one failing batch line rolls back the whole publish". The plan's reads (`sessionPlan`, `luffy.CheckHost`) run before the batch with no lock (`hitlrun.go:117-149`; `raisepublish.go:57-61,130-132`). The host Checkpoint's and the existing pivot's other writers were not traced. |

## 5. Single commutative or idempotent calls

| # | Site | Held | Helper body | Bead | Class |
|---|---|---|---|---|---|
| 3 | `sessionPlan`: `tieDrafts(bead, grilling, research, prototype)` for a Survey, Grilling or Prototype (`hitlrun.go:124-130`) | as row 2 | `bd.TieDrafts`: `Drafts(id)`, then per matching Draft `DiscoveredFrom(d.ID, id)` = `addEdgeIfAbsent`: a `depTargets` read, then `core.AddEdge` when absent (`bd/draft.go:241-256`; `bd/pivot.go:47-56,132`) | Drafts | commutative (`dep add`); the read saves a call. |
| 4 | `Publish`'s tail: `core.RemoveLabel(ids, drafted-by:<creator>)` (`bd/draft.go:98-100`) | as row 2 | one `bd label remove` (`bd/core.go:421-424`); its error is dropped ("best-effort — a leftover label is harmless", `bd/draft.go:71-72`) | Drafts (now published) | commutative (label remove) |
| 5 | `surveyDone`: `updateBead(chart.ID, --remove-label chart:defogged)` when fog was Drafted under a stamped Chart (`hitlrun.go:183-198`) | the Survey's claim; **none on the Chart** | `bd.Update` = one `bd update <chart> --remove-label` through `run(…)` (`bd/bd.go:1018-1029`): **raw CLI**, not `core.RemoveLabel` | **other: the parent Chart** | commutative label call decided by a read (the Chart's stamp, `listDrafts`). Its comment calls the notes write and the unstamp "both idempotent" and orders them so "a retry … converges" (`hitlrun.go:166-170`). `chart:defogged`'s other writers: `bd.FinishChart`'s add under the land lock (`bd/chart.go:87,141`), `bd.ReworkApproval`'s remove (`bd/rework.go:143-146`), the Respin's `Stamp` add (`remnant/respin.go:65`), and the promote-or-stamp prompt (`nami/nami.go:622`). |
| 6 | `postMerges`: per merge, `commentsOf(m.Pivot)` then `addComment(m.Pivot, marker+…)` unless the marker is there (`raisepublish.go:138-156`), after the batch (`hitlrun.go:92-94`) | as row 2 | `bd.AddComment` = `core.AddComment` (`bd/bd.go:926`) | **other: each merged-into pivot** | commutative (`comments add`) decided by a read. Two publishes racing past the marker read post the comment twice. No other non-test file writes the "Rerouted from"/"Raised by Errand" marker (`grep` prints `raisepublish.go:135-141` only); the pivots' other commenters were not surveyed. |
| 7 | `IntegrateIn`: `unpause(b.ID, integrate-conflict)` after a clean integrate, decided by `bd.PausedBy(b, …)` on the caller's snapshot (`integrate.go:112-120`) | agent or backstop child: the bead's claim (AFK) or none (HITL, §1); `surgery end`: Franky's claim on the Surgery; a human: none | `bd.Unpause` = `core.RemoveLabel` (`bd/bd.go:982-984`) | own | commutative (label remove) |
| 8 | `Backstop`: `unpause(b.ID, not-built\|behind-mainline)` on a counted integrate (`backstop.go:112-121`) | AFK: the claim and the liveness hold, unless the tail closed the bead. HITL: none (§1). | as row 7 | own | commutative |
| 9 | `liftStaleNotBuilt`: `unpause(b.ID, not-built)` (`backstop.go:304-313`), after a behind-mainline pause or edge | as row 8 | as row 7 | own | commutative |
| 10 | `pauseBead(b.ID, behind-mainline\|not-built\|integrate-conflict)` (`backstop.go:319,338,348`) | as row 8 | `bd.Pause` = `core.AddLabels` (`bd/bd.go:877`) = one `bd update --add-label` (`bd/core.go:412-419`) | own | commutative (label add) |
| 11 | `commentBead(b.ID, remnantPendingNote)` on a Remnant hold (`backstop.go:136-138`) | as row 8 | `bd.AddComment` (row 6) | own | commutative |
| 12 | `offPin`: `closeBead(b.ID, "moot: …")` when the container already holds the Base (`backstop.go:181-187`) | as row 8 | `bd.Close` = `core.Close([]string{id}, reason, false)` (`bd/succession.go:1222`) | own | commutative (close), decided by a `showBead` and git reads (`backstop.go:165-181`) |
| 13 | `carryToRemnant` / `carryStranded`: `closeBead(b.ID, carried by <remnant\|signal>)` (`stranded.go:105,163`) | as row 8 | as row 12 | own | commutative (close); preceded by row 21's reopen "for the marker to land" (`stranded.go:159-162`) |
| 14 | `waitOnRewrite`: `addBlocker(b.ID, rewrite)` (`backstop.go:288-292`), the rewrite found by `standingRewrite`'s read of the Checkpoint's open Conflict children (`backstop.go:269-284`) | as row 8 | `bd.Blocks` = `addEdgeIfAbsent(b, rewrite, "blocks")` (`bd/pivot.go:125,47-56`) | own (the edge is `b`'s), pointing at **another bead: a Conflict child of the Checkpoint** | commutative (`dep add`). A Conflict that closed between the read and the add leaves `b` blocked by a closed bead, i.e. free. The Conflict's own writers were not traced. |

## 6. Creates

| # | Site | Held | Helper body | Bead and guard | Class |
|---|---|---|---|---|---|
| 15 | `carryStranded`: `fileStranded(b.ID, info.Title, info.Body)` when the container landed and no open Remnant takes `b` (`stranded.go:149-157`) | as row 8: on the effort bead `b` (the cause), none on the new Signal or its Initiative | `SpawnOffshootSignalTitledIfAbsent` = `…TitledUnder(…, nil)`: `depTargets(b, up, discovered-from)`, return the Signal already titled so; else `CreateLoopOffshootUnder`: `Show(b)`, `OffshootPlacement` (reads `b`'s parent and that container's Initiative), one `core.Create` with discovered-from `b` and the Initiative as parent, Serializer **nil** (`bd/pivot.go:392-409,370-387`; `bd/offshootplace.go:17`) | **other: a new Signal**, born open, not a Draft (no `DraftedBy`, so not `Deferred`: `bd/pivot.go:380-381`; `bd/succession.go:407`). Guards: "one Signal with this title discovered-from `b`", and the placement ("the Initiative is open"). The only other caller of the titled form is jinbe's MR Watch, under `UnderClaim(w.ID)` on its own Watch (`jinbe/mrwatch.go:311`), so no other writer shares this origin through it. The placement guard's writers are those ADR 0459 §3 names for `signal offshoot` ("an Initiative's close, a container's land or withdraw"). | **read-then-create naming no serializer.** The fake accepts it: a nil-Serializer create is "a plain single insert" (root doc §1). Same placement shape as `signal offshoot`, which ADR 0459 §3 ruled an accepted race (`"3: signal offshoot placement"`). |

## 7. Read-then-writes

| # | Site | Held | Helper body | Bead | Class |
|---|---|---|---|---|---|
| 16 | `DropDraftsWith`: `deleteDrafts(b.ID)` (`tmux.go:678-680,693`) | `Start`: the launch's claim (§1). `Drop`, the discussion drop, `signal triage`'s settle, withdraw's cleanup: not traced beyond the call sites (§2). | `bd.DeleteDrafts(creator, bd.UnderClaim(creator))`: `Drafts(creator)`, then one `core.Delete(ids, s)` (`bd/draft.go:151-160`), then git deletes of each Chart or Checkpoint Draft's branch on mainline (`bd/draft.go:187-209`) | Drafts | **already serialized: `UnderClaim(creator)`**, ADR 0459 §1's creator role. The fake proves it only when the creator is `in_progress` and the actor's (`bd/bdtest/bdtest.go:946-948`). |
| 17 | `carryToRemnant`: `appendLines(rem.ID, lines...)` (`stranded.go:80-100`), after `remnantOf` and `remnantPending` reads (`stranded.go:84-93,116-135`) | as row 8; **the land lock, taken inside the helper** | `bd.AppendLines`: under `bd.WithLandLock`, `Show(id)`, `appendMissing`, then `SetDescription(id, body, land)` = `core.SetField` with the token (`bd/remnant.go:58-76`; `bd/bd.go:1008-1010`) | **other: the landed container's Remnant** | **already serialized: the land lock**, "the way a Chart body edit does" (`bd/remnant.go:59-62`). The body's other writers, all through `AppendLines`: `strand/file.go:101,238`, `remnant/respin.go:610,619`, `remnant/remnant.go:187,197,213`. No session file holds the lock (§1), and the backstop's integrate is a child process that has exited by then (`backstop.go:81,395-411`), so it does not nest. |
| 18 | `DropDraftsWith`: `clearMetadata(b.ID, raise_merges)` after a clean delete (`tmux.go:694-696`) | as row 16 | `bd.ClearMetadata` = `ClearMetadataUnder(id, key, nil)`: `Show(id)`, then `core.UnsetMetadata(id, key, nil)` when the key is present (`bd/succession.go:688-700`) | own | **read-then-write naming no serializer**: nil, though `bd.UnderClaim` would name the claim ADR 0459 §1 says covers it. The fake refuses it whenever the key is present (`bd/bdtest/bdtest.go:943-945,1057`). The key's other writers pass the claim: luffy's reroute and raise (`luffy/reroute.go:110,112`; `luffy/raise.go:228,230`) and triage's stale clear (`luffy/triage.go:643-645`, `UnderClaim(sig.ID)`). |
| 19 | `surveyDone`: `updateBead(s.ID, --notes AppendBodyLine(s.Notes, line))` unless the line is there (`hitlrun.go:190-195`), on the snapshot `sessionPlan` read (`hitlrun.go:118`) | the Survey's claim | `bd.Update` = one `bd update --notes` through `run(…)` (`bd/bd.go:1018-1029`): **raw CLI**, sealed under `bdtest` (root doc §1) | own | **read-then-write of a whole field naming no serializer.** ADR 0459 §1 says the Survey's claim covers it; the code names none. Its other writer is the Survey's own agent; the prompts were not surveyed. |
| 20 | `offPin`: `setDescription(b.ID, repin(cur.Description, tip))` (`backstop.go:188-197`), on the re-read at `:165` | AFK only: "only AFK kinds route Replace" (`tmux.go:770-771`), so the effort's claim and liveness hold | `bd.Update(id, --description body)` (`backstop.go:434`) through `run(…)`: **raw CLI** | own | **read-then-write of a whole field naming no serializer**; the claim covers it under ADR 0459 §1. Converges: `repin` refuses a body already re-pinned (`backstop.go:206-209`). The body's other writers were not traced. |
| 21 | `reopenIfClosed(b.ID)` (`backstop.go:382-388`), reached at `:153,200,348` and `stranded.go:102,160`; the unconditional `reopenBead(b.ID)` at `backstop.go:293,320,338` | as row 8, but the bead is often closed: the guard exists because "its tail already closed it" | `bd.Reopen` = one `bd reopen` through `run(…)` (`bd/bd.go:976-979`): **raw CLI**, bypassing `Core.Reopen(id, s)`, which takes a Serializer (`bd/core.go:47`) | own | **read-then-write naming no serializer** (the status read gates the reopen). On a closed bead the claim is not `in_progress`, so `UnderClaim(b.ID)` would fail the fake's check (`bd/bdtest/bdtest.go:946-948`). The bead's status has other writers: its own tail's close, dispatch's handed close (`dispatch/dispatch.go:492-495`), a confirm sweep (`Swept`, `backstop.go:366-376`). |
| 22 | `sessionPlan`: `luffy.OpenFallbackMR(bead)` for an Approval (`hitlrun.go:142-143`) | the Approval's claim | `bd.Show` of the Approval and its container, then `ApprovalMR.Open(container, a, true)` (`luffy/luffy.go:361-389`), a port wired to jinbe by main (`luffy/luffy.go:285-293`); it "records MR:/MR link:" (`luffy/luffy.go:356-360`) | own (the Approval), per the doc comment | **not traced**: jinbe's `Open` body was not read. |

## 8. Which writes touch a bead other than the session's own or its Drafts

| Row | Bead | Held | Other writers | Class today |
|---|---|---|---|---|
| 2 | the host Checkpoint (`blocks` edge) and an existing merged-into pivot (lineage edge) | the creator's claim | not traced | inside the atomic batch, each edge filtered by `HasEdge` |
| 5 | the parent Chart's `chart:defogged` | the Survey's claim | `FinishChart` (land lock), `ReworkApproval`, Respin's `Stamp`, the promote-or-stamp prompt | single commutative label call decided by a read; raw CLI |
| 6 | each merged-into pivot's comments | the creator's claim | not surveyed | single commutative call decided by a marker read |
| 14 | the edge is the effort bead's; it names a Conflict child | the effort's claim, or none (HITL) | not traced | commutative add-if-absent |
| 15 | a new stranded-commits Signal; guards on `b`'s discovered-from Signals and the Initiative | the effort's claim, or none (HITL) | jinbe's MR Watch uses the same helper on another origin; the placement guard's writers per ADR 0459 §3 | read-then-create, nil |
| 17 | the landed container's Remnant body | the effort's claim, or none (HITL); the land lock | `strand`, `remnant` | read-then-write under the land lock |

Every other row writes the session's own bead (1, 7-13, 18-22) or its Drafts (2's opens,
3, 4, 16).

## 9. Row counts by class

| Class | Rows | Count |
|---|---|---|
| CAS-guarded single call | 1 | 1 |
| atomic batch | 2 | 1 |
| single commutative or idempotent call (decided by a read: 5, 6, 12, 14) | 3-14 | 12 |
| plain insert, no guard read | — | 0 |
| already serialized: `UnderClaim` | 16 | 1 |
| already serialized: the land lock, inside the helper | 17 | 1 |
| read-then-write or read-then-create naming no serializer | 15, 18, 19, 20, 21 | 5 |
| not traced | 22 | 1 |

Of the five that name no serializer, four (18-21) write the session's own bead, which ADR
0459 §1 says its claim covers; one (15) creates a bead that is not a Draft, under guards on
beads other writers touch. Of these, 19, 20 and 21 still reach the raw CLI, as do row 5
(`bd.Update`), so they fail under a sealed `bdtest` floor.

## Open questions / gaps

- **HITL backstop writes run after the claim is released.** `HitlRun` calls `settle`
  (which unclaims an `in_progress` bead) before `Backstop` (`hitlrun.go:347-372`). Rows 8-15,
  17 and 21 then run under no claim for a HITL effort. No primary source says whether ADR
  0459 §1's "own bead" coverage holds for them.
- **Own-bead writes to a closed bead.** Rows 12, 13 and 21 write the effort bead after its
  tail may have closed it. `UnderClaim` cannot name them in the fake (it requires
  `in_progress`, `bd/bdtest/bdtest.go:946-948`). Which Serializer `Reopen` (row 21) passes
  once it goes through `Core.Reopen` is unanswered.
- **Row 15's class.** It is the shape ADR 0459 §3 ruled an accepted race for `signal
  offshoot`, but that ruling names root sites; no primary source rules the backstop's
  stranded-Signal create.
- **Row 5 writes the parent Chart under no lock**, while `FinishChart`'s add of the same
  label runs under the land lock (`bd/chart.go:87,141`). Both are commutative label calls; I
  did not trace whether an add and a remove can race on one Chart to a wrong end state.
- **Row 18 passes nil to `UnsetMetadata`**, which the fake refuses when the key is present.
  No primary source says whether it should pass `UnderClaim(b.ID)`, and whether each
  `DropDraftsWith` caller (`Drop`, withdraw's cleanup, the discussion drop) holds that claim
  when it runs.
- **Row 16's callers' claims were not traced** beyond `Start` and `signal triage`. Withdraw's
  cleanup runs over a closed set (`withdraw/cleanup.go:44-60`), where `UnderClaim` would fail
  the fake's `in_progress` check; not verified.
- **Rows 2, 6, 14: the other writers of the host Checkpoint, the pivots and the Conflict
  child were not traced.**
- **Row 22: jinbe's `ApprovalMR.Open` body was not read**, so its bd writes and their class
  are unknown.
- **Raw CLI sites.** Rows 5, 19, 20 and 21 go through `run(…)` (`bd.Update`, `bd.Reopen`), not
  `bd.Core`; the Chart's goal ("session reaches bd only through bd.Core") needs a core
  method for each.
- **Not exercised.** I ran no seeded test and nothing against bd. Each row comes from
  reading the code path only.
