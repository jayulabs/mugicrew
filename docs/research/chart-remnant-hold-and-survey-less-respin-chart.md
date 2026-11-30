# How an open Remnant holds a landed Chart unspecced, and what a Survey-less respin Chart breaks

Status: Research (input to the Spec of Chart "A Forge merge that strands in-flight Chart work files a Remnant that asks the human how to recover it", mc-74yw1)
Date: 2026-11-25
Bead: mc-74yw1.2

## Purpose

The Survey of the Chart settled (Chart Notes, Survey Q2, Q3, Q7, Q9) that an open Remnant holds the landed Chart's speccing, that the Remnant is filed when the merge is seen, that under respin the landed Chart closes `respun: <respin Chart id>`, and that the respin Chart is born without a Survey. This doc establishes from the code what each of those needs:

1. which edge or membership makes an open Remnant hold a landed Chart with the least new gating, and every reader that must agree;
2. what Jinbe's Landing leg and Nami's reconcile must each do so the Remnant is filed once with children still open, and where `session/stranded.go` must change;
3. every place that assumes a Chart has a Survey, or that a closed Chart has a Spec successor, and what each needs.

Each section ends with a recommended mechanism. No code was changed. Paths are relative to `apps/mugicrew/`. The bd facts in §1c were read from a scratch Bead Graph (`BEADS_DIR` pointed at a temp dir, `bd version 1.3.0 (dev)`), never the real one.

## 1. The hold: which edge or membership

### 1a. The three drain readers and what each reads today

ADR 0201 (a-landed-container-s-child-closes-obsolete…) names the readers that decide whether a landed Chart specs: "loop candidacy, nami's `reconcileChart` and TUI run-now" (Context paragraph), and its Decision 2 routes all three through `bd.DrainBlockersOver`. The code agrees:

| Reader | Where | What it reads |
| --- | --- | --- |
| Loop candidacy | `loop/verdict.go:461-486` (`chartArm`) | `bd.DrainBlockersOver(kids, efforts)`; any open child or held closed child returns `CauseUndrained` (`:470-472`). Only then does it read the landed trailer (`:473`) and return `ActionSpec` (`:485`). |
| Loop candidacy, blockers | `loop/verdict.go:175-189` (`Judge`) | A bead off the `bd ready` frontier is `CauseBlocked` (`:183-189`). The "landed is past every blocker" exemption is Checkpoint-only (`:176-182`). `loop.Readmit` re-admits only Checkpoints and Rollbacks (`loop/loop.go:846-870`, the kind test at `:867`). |
| `reconcileChart` | `nami/nami.go:648-654` | `openChildren(chart.ID)` (`bd.OpenChildren`, `nami/nami.go:1188-1194`, `bd/succession.go:1197-1200`); `open > 0` returns nil before the landed read. |
| `reconcileChart`, blockers | `nami/nami.go:722-724` | `bd.OpenBlockers(chart.ID)` is read only in the **not-landed** branch. The landed branch (`:674-715`) and the Spec spawn, speccing session and close after it (`:727-763`) read no blocker. |
| TUI run-now hint | `tui/snapview.go:94-97` (`eligibility`) | `loop.Judge(..., loop.ModeRunNow, ...)` over the snapshot: the same `chartArm`. |
| TUI run-now press | `tui/actions_io.go:140-175` | A fresh `loop.Judge` (`:164`). A confirmed "Run blocked bead now?" (`tui/actions.go:536-541`) sets `Force`, which appends the bead to the frontier (`tui/actions_io.go:145-147`) and skips the `CauseBlocked` return (`loop/verdict.go:183`). `tui/graphview.go:974-981` (`confirmed`) pre-judges the same way. Force never waives `CauseUndrained`. |
| TUI Chart word | `tui/chartword.go:28-30, 148` | `unclosed` counts every unclosed non-paced child; `drained := unclosed == 0`. An open blocker of the Chart reads `blocked on <kind>` at rank 6 (`:93-101, :170`), below `landed` at rank 2 (`:166`). |
| TUI Defog tab listing | `tui/defogtab.go:170-183` (`defogCharts`) | A stamped Chart with no open HITL or AFK **child** (`chartKids`, by `Parent`, `:187-201`) is left off the tab. |

`DrainBlockersOver` (`bd/succession.go:1275-1286`) counts a child that is `Open()` and not a paced leaf (`contract/contract.go:102`: Landing, MR Watch). `Open()` is status open, in_progress or deferred (`bd/succession.go:267-269`). A closed child still holding `effort/<id>` counts as held unless its close reason starts `obsolete: container landed` (`bd/succession.go:1281`, `:188`).

### 1b. What the Checkpoint Remnant is today

- `bd.SpawnRemnantIfAbsent` files "an unparented kind:remnant leaf related to the container and, when landingID is set, discovered-from that Landing" (`bd/remnant.go:25-42`; the deps string at `:32-35`).
- `bd.RemnantOf` finds it by the `related` edge, any status (`bd/remnant.go:13-23`).
- `bd.RemnantLanded` resolves the other way and accepts only a Checkpoint (`bd/remnant.go:104-106`); `remnant.take` then refuses "related to no Checkpoint" (`remnant/remnant.go:131-137`).
- A running stranded child holds the Remnant by a `blocks` edge child → Remnant (`jinbe/remnant.go:75-81`; ADR 0409 (mugicrew-a-remnant-row-waits-in-its-initiative…) §4).
- `contract/contract.go:49` documents the kind as "no parent, related to the landed Checkpoint"; `registry/registry.go:49` gives it to Zoro, HITL.

A related edge holds nothing: none of the readers in §1a follows `related`.

### 1c. What bd 1.3.0 allows between a Chart and a Remnant

Scratch graph: an epic `scr-ocf` (the Chart), child tasks `scr-ocf.1` (a defog child) and `scr-ocf.3` (a child Remnant), and an unparented task `scr-yx9` (a Remnant `related` to the Chart). Exact output:

```
$ bd create ... --parent scr-ocf --deps related:scr-ocf
Error: validation failed: dependency  -> scr-ocf already exists with type "parent-child" (requested "related"); remove it first with 'bd dep remove' then re-add
$ bd dep add scr-ocf.3 scr-ocf -t related
Error: cannot add dependency: scr-ocf.3 is already a child of scr-ocf. Children inherit dependency on parent completion via hierarchy. Adding an explicit dependency would create a deadlock
$ bd dep add scr-ocf scr-ocf.3 -t blocks          # the Chart blocked by its child Remnant
Error: scr-ocf cannot be blocked by its descendant scr-ocf.3: blocked status cascades to descendants, so scr-ocf.3 would inherit the block and never close
$ bd dep add scr-ocf.3 scr-ocf.1 -t blocks        # a child Remnant blocked by a sibling
✓ Added dependency: scr-ocf.3 (remnant2) depends on scr-ocf.1 (kid) (blocks)
$ bd dep add scr-ocf scr-yx9 -t blocks            # the Chart blocked by an unparented Remnant
✓ Added dependency: scr-ocf (chart) depends on scr-yx9 (remnant3) (blocks)
$ bd dep add scr-yx9 scr-ocf.1 -t blocks          # that Remnant blocked by the Chart's running child
Error: adding dependency would create a cycle
$ bd close scr-ocf --reason "respun: x"           # children open
cannot close scr-ocf: 2 open child issue(s); close children first or use --force to override
$ bd close scr-ocf --reason "specced: x"          # children closed, scr-yx9 open
cannot close blocked issue: scr-ocf is blocked by [scr-yx9] (use --force to override)
```

With the Chart blocked by `scr-yx9`, `bd ready` listed only `scr-yx9`, and `bd blocked` listed a fresh child as `scr-ocf.4 ... Blocked by 1 open dependencies: [scr-ocf]`. A dependency-blocked bead keeps stored status `open` (`bd show --json`: `"status": "open"`), so `Bead.Open()` still counts it.

### 1d. The three candidate mechanisms against the readers

**A. A `blocks` edge, Remnant → landed Chart (Remnant stays unparented and `related`).**

- Loop candidacy holds with no change: the blocked Chart leaves `bd ready`, and `Judge` returns `CauseBlocked` (`loop/verdict.go:183-189`).
- `reconcileChart` does not hold: its landed branch reads no blocker (`nami/nami.go:674-763`). A confirmed forced run-now reaches it (`tui/actions_io.go:145-147`). ADR 0268 (a-chart-level-prerequisite-gates-the-whole-chart…) says the widened guard exists so "a forced run-now on a held, already-landed Chart cannot publish its Spec ungated and close"; in the code that guard sits only in the not-landed branch (`nami/nami.go:722-724`).
- bd refuses the Checkpoint Remnant's own running-child hold: child → Remnant `blocks` is a cycle once Remnant → Chart exists (§1c). `jinbe/remnant.go:77` and `remnant/remnant.go:150` would both fail.
- The edge freezes every member of the Chart: `blockedBy` returns the Chart's blocker for any descendant (`loop/verdict.go:296-314`, the Chart arm at `:308`), and `bd ready` hides them (§1c). A stranded child paused for its Remnant (`session/stranded.go:129-130`: "Resume this child once the Remnant exists") could then be re-dispatched only by a forced run-now.

**B. Membership: the Remnant is a child of the landed Chart.**

- All drain readers hold with no change: an open child counts in `DrainBlockersOver` (`bd/succession.go:1279-1280`), so `chartArm` returns `CauseUndrained`, `reconcileChart` returns at `nami/nami.go:652-654`, and `chartWord` reads not drained (`tui/chartword.go:28-30`). Force does not waive it (§1a).
- The Defog tab keeps the held Chart listed and shows the Remnant as a HITL row under it: `chartKids` takes any open non-container HITL child (`tui/defogtab.go:196-197`; `registry/registry.go:49`), which is Survey Q10's placement. Without a child the stamped, swept Chart drops off the tab (`tui/defogtab.go:175-179`).
- The running-child hold still works: sibling → sibling `blocks` is accepted (§1c).
- bd itself refuses to close the Chart while the Remnant is open (§1c).
- Cost 1: a child cannot be `related` to its parent (§1c), so every reader keyed on that edge needs a parent arm: `bd.RemnantOf` (`bd/remnant.go:13-23`), `bd.RemnantLanded` (`bd/remnant.go:104-106`), `Lineage.Spine`'s Remnant hop (`bd/lineage.go:200-202`, see §3d), the TUI's `remnants()` and `respinWait` (`tui/remnantrow.go:42-47, 106-112`).
- Cost 2: `remnant.StrandedChildren` (`remnant/remnant.go:78-86`) returns every open child bar Landings, MR Watches and waiting Approvals, so it would list the Remnant itself; `SweepUnstarted` (`jinbe/remnant.go:82`) would then force-close it. It must skip `kind:remnant`.
- Cost 3: the kind's doc comment and the glossary say "no parent" (`contract/contract.go:49`; `GLOSSARY.md` Remnant entry, _Structure_).
- `route.Route` sends a Remnant to the repo root whatever its parent (`route/route.go:133-136`), so membership gives it no effort branch to integrate.
- A withdraw of the held Chart closes the Remnant with it: `bd.WithdrawSet` closes each chain bead's unclosed subtree (`bd/chainhead.go:44-62`).

**C. No new edge; each reader asks `RemnantOf`.** `chartArm`, `reconcileChart`, `chartWord` and `defogCharts` each gain a Remnant read, and the TUI's must be I/O-free off `Bead.Related`. This is the most new gating, and ADR 0201 rejected the same shape for the landed short-circuit ("it needs a landed read in the TUI's I/O-free gate").

### 1e. Recommendation

**Membership (B).** It is the only candidate where every reader in §1a agrees with no new gate, where bd accepts the running-child hold, and where Survey Q10's row placement falls out of `chartKids`. Its price is a parent arm in the Remnant lookups and one more kind in `StrandedChildren`'s skip list. The edge option (A) is refused by bd as a cycle the moment a running child must hold the Remnant, and leaves `reconcileChart`'s landed branch ungated.

Two smaller points follow from the table:

- `reconcileChart`'s landed branch has no blocker guard at all (`nami/nami.go:674-763`). Under membership the open-children return at `:652-654` covers the Remnant, so no new guard is needed for it.
- The Checkpoint Remnant keeps its unparented, `related` shape (the Chart puts "Any change to the Checkpoint Remnant itself" out of scope). The lookups therefore branch on the landed container's kind.

## 2. Filing the Remnant once, with children still open

### 2a. Who sees a Chart's Forge merge today

- **Jinbe's Landing leg.** `reconcileLandingOnce` reads the trailer on the fetched Forge mainline before the pin check and calls `landedClose` (`jinbe/jinbe.go:453-454`; the comment: "a stale pin merged is landed, not obsolete"). `mirrorMR` calls it too when the MR reads merged (`jinbe/jinbe.go:636-643`). `landedClose` (`jinbe/jinbe.go:553-569`) files the stale-pin Signal for any container that is not a Workspace Checkpoint (`:555-559`), runs `finalCloseOut` and `closeLandedMR`, and closes the Landing `landed: <sha>` (`:568`). It runs on the Landing's tick, with the Chart's other children untouched.
- **Jinbe's container leg does not apply.** `closeLanded` (`jinbe/jinbe.go:260-317`), which mints the renumber (`:293-297`), files the Remnant (`:298`), closes waiting Approvals (`:305`) and MR Watches (`:308`), is called only from `reconcileCheckpoint` (`jinbe/jinbe.go:228`).
- **Nami's reconcile.** `reconcileChart`'s landed leg calls `FlagStalePin` (`nami/nami.go:689-697`), `closeLandedMR` (`:699`), `mintRenumber` (`:707-711`) and `bd.CloseLandings` (`:713`). It is reached only past the open-children return (`:648-654`), and the loop dispatches the Chart only when `chartArm` finds it drained (`loop/verdict.go:470-472`).

So today the Landing leg is the only code that sees the merge while children are open. Nami's leg runs after every stranded child has finished and been refused at integrate, which is the "stranded children run first" fact the Survey read.

### 2b. What the stranded child does at integrate today

A child refused as landed (`session/backstop.go:124-139`, `code == ExitLanded`) calls `carryStranded` (`session/stranded.go:135-150`), which tries `carryToRemnant` first (`:78-104`):

- `:79-81` returns not-carried for a nested child or an unparented bead;
- `:82` reads `remnantOf(b.Parent)`, the `related` lookup;
- `:86-88` with no Remnant returns `remnantPending(b.Parent)`;
- `remnantPending` (`:111-121`) returns nil unless the container is an open **Checkpoint** (`:113`) under gitlab (`:116-119`). This is the Chart-member skip: a Chart member falls through to the per-child Signal (`:139-149`).

When `remnantPending` does return its error, the child is paused (`session/backstop.go:136-139`) with the note "Held, not conflicted" (`session/stranded.go:129-130`). A paused child counts as `remnant.Running` (`remnant/remnant.go:104-106`), so the next `fileRemnant` pass blocks the Remnant on it.

### 2c. What `fileRemnant` assumes that a Chart does not give it

`fileRemnant` (`jinbe/remnant.go:33-96`) is kind-neutral in its signature (`cp bd.Bead, branch, sha, landing, hasLanding, lg`) and its legs are idempotent in a crash-convergent order (`:27-32`). Against a Chart:

- **The renumber mint.** `closeLanded` mints before it files (`jinbe/jinbe.go:293-298`). For a Chart the only mint is in `reconcileChart` (`nami/nami.go:707-711`), which a held Chart does not reach. `remnant.Respin` reads the landed container's Renumber Checkpoints first and waits on an open one (`remnant/respin.go:99-111`; ADR 0408 (mugicrew-a-respin-waits-for-the-same-land-s-renumber…) §1). With the mint left in `reconcileChart`, a respin would see none, and a landed Chart closed `respun:` would never mint at all. Jinbe already holds a kind-neutral `mintRenumber(container, sha)` (`jinbe/jinbe.go:323-336`), and `nami.MintRenumber` is "Idempotent at every leg" (`nami/renumber.go:64-70`).
- **Waiting Approvals.** `StrandedChildren` skips an Approval awaiting un-draft because "closeLanded closes those itself" (`remnant/remnant.go:76-86`). `closeWaitingApprovals` has one caller, `jinbe/jinbe.go:305`, which a Chart never passes. A Chart's open Approval at a later head would be neither swept nor closed, and as an open child it would hold the drain for good.
- **The stranded range.** `strandedRange` (`jinbe/remnant.go:106-122`) reads the branch through `lg.head` and is kind-neutral. It is the same read as `FlagStalePin` (`nami/nami.go:1161-1184`).
- **Pivots.** `openPivots(cp.ID)` (`jinbe/remnant.go:49-52`) is the container's open `blocks` targets of kind pivot (`bd/pivot.go:134-140`), a read that is kind-neutral. Whether anything files a pivot that blocks a Chart was not traced.
- **The nested skip** (`jinbe/remnant.go:34-36`) already matches the Chart's Out-of-scope.

### 2d. What still files the old Signals once a Remnant exists

- `landedClose`'s `flagStalePin` (`jinbe/jinbe.go:555-559`) runs for every Chart.
- `reconcileChart`'s `FlagStalePin` (`nami/nami.go:689-697`) runs again when the hold releases. After an offshoot the refs are kept ("keeps every ref", `remnant/remnant.go:245-249`), so `chart/<id>` still sits past the landed Tip and the stale-pin Signal would be filed on top of the Remnant's one offshoot Signal.
- `carryStranded`'s per-child Signal (`session/stranded.go:139-149`) runs for any Chart member (§2b).

### 2e. A drop that deletes `chart/<landed>` breaks the landed Chart's own dispatch

`remnant.Drop` deletes the container branch first, named with `contract.KindCheckpoint` (`remnant/remnant.go:225`). A stamped Chart is dispatched into a tree detached at `chart/<id>` (`route/route.go:84-87`; `session/session.go:72`, `git/git.go:338-340`: `worktree add --detach <wt> <ref>`). With the ref gone that fails:

```
$ git worktree add --detach <wt> chart/gone
fatal: invalid reference: chart/gone        (exit 128, git version 2.55.0)
```

A landed Checkpoint is closed before its Remnant's exit (`jinbe/jinbe.go:311-316`), so the Checkpoint drop never meets this. A landed Chart is still open and still has to be dispatched to spec.

### 2f. Recommendation

1. **Jinbe's Landing leg files it.** In `landedClose`, for a Workspace Chart under gitlab (`cp.Kind == contract.KindChart && lg.repo == ""`), replace `flagStalePin` with `mintRenumber(cp, sha)` then `fileRemnant(cp, branch, sha, l, true, lg)`, before the Landing closes at `:568`. That is `closeLanded`'s order (`jinbe/jinbe.go:293-298`), it runs when the merge is seen, and an error leaves the Landing open to retry. A nested Chart keeps `flagStalePin`, as a nested Checkpoint does (`jinbe/jinbe.go:276-280`).
2. **An open Landing is the "filing leg may still run" marker.** `remnantPending` should hold a Chart member only while the Chart is open, the strategy is gitlab, and the Chart has an open Landing. With no open Landing (none filed, or every one closed `landed:` or `obsolete:`), no Remnant can come from one, and the child takes today's per-child Signal; Nami's late Remnant collects what is left. Without this bound a Chart would pause such a child for good, because a landed Chart stays open where a landed Checkpoint closes (`session/stranded.go:113`, `!cp.Open()`).
3. **`session/stranded.go` changes in two places.** `carryToRemnant:82` must find a child Remnant (the parent arm of `RemnantOf`, §1d cost 1), and `remnantPending:113` must admit a Chart under rule 2.
4. **Nami's reconcile is a re-run, not a second filer.** `reconcileChart`'s landed leg should call the same filing function in place of `FlagStalePin` at `:689-697`, with `SpawnRemnantIfAbsent`'s guard making it a no-op when Jinbe filed. It still cannot file "with children still open": it runs only on a drained Chart (§2a). Making it do so means a landed read ahead of the drain check in both `chartArm` and `reconcileChart`, the shape `checkpointArm` pays for on every verdict (`loop/verdict.go:493-500`) and ADR 0201 rejected for a Chart. Recommended: do not add it. The fallback then covers only a merge seen with no open Landing, and in that case the children have already filed their own Signals.
5. **Both `FlagStalePin` call sites skip a Chart that has a Remnant, any status** (§2d).
6. **The Chart filing leg closes or sweeps waiting Approvals itself** (§2c). Survey Q6 leaves an Approval closed under respin, so sweeping it onto the Remnant as a `Child:` line fits; `StrandedChildren`'s Approval skip must then be Checkpoint-only.
7. **A Chart drop keeps `chart/<landed>`** and deletes only the `Kept:` effort refs, or the landed Chart's dispatch fails (§2e).
8. **Under respin the landed Chart closes before, or in the same batch as, the Remnant.** `remnant.Respin`'s commit point is one publish that closes the Remnant (`remnant/respin.go:222`, `publishRespin` at `:62-65`). If the Remnant closes first and the run dies, the Chart is drained and unheld, and the next tick specs it. `bd.Publish` takes one `*Closing` but builds a plain op list (`bd/draft.go:74-112`), so a second `CloseOp` for the Chart after the Remnant's is a small widening. Whether one `bd batch` accepts closing a parent right after its last open child was not run (see Open questions).

## 3. Assumptions a Survey-less respin Chart and a `respun:` Chart break

### 3a. "Every Chart has a Survey"

| Site | What it does | Survey-less respin Chart |
| --- | --- | --- |
| `bd/succession.go:973-994` `SpawnSurveyIfAbsent` | Seeds the Survey; "Both Chart creators (ACCEPT triage, pivot escalate) call it" (`luffy/triage.go:615`, `zoro/sweep.go:133`). | The respin is a third Chart creator and simply does not call it. No reader requires one to exist. |
| `loop/loop.go:1352-1353` (comment on `IsDrainedChartCandidate`) | "a fresh Chart is born with an open Survey, which counts as an open child, so the open-children count is the one gate (ADR 0140)". | Misbehaves if born on the placeholder body or memberless and unstamped: nothing holds it off the loop. A respin Chart is born with the landed Chart's body (Survey Q7), so `reconcileChart`'s un-charted gate (`nami/nami.go:632-634`) does not apply. Born as a Draft it is not a candidate until published (`loop/verdict.go:148`, status must be `open`), as the respin Checkpoint is (`remnant/respin.go:176`). |
| `nami/nami.go:635-647` | A drained, unstamped Chart gets the promote-or-stamp judge. | Works unchanged: this is Survey Q7's "otherwise promote-or-stamp judges it". With no open member and no stamp the judge runs at once, so the stamp-at-birth rule in Q7 is what keeps a memberless respin Chart off the judge. |
| `nami/nami.go:716-726`, `gateChart` `:779-880` | A drained, stamped, unlanded Chart gets its Approval, then its Landing. | Works unchanged: the respin Chart "gets its own Approval, lands and writes the one Spec" (Survey Q1). |
| `bd/chart.go:93-122` (`chart finish`) | Requires a claimed in-progress Survey child. | Not reachable without a Survey session; nothing to change. |
| `session/hitlrun.go:171-200` `surveyDone`, `:224-234` | Run only for a Survey bead's session. | Not reachable. |
| `nami/nami.go:262-270` | Launches the charting session from a Survey bead. | Not reachable: the respin Chart has no charting session. |
| `tui/chartword.go:44-48, 108-115` | `survey due` / `charting` only when a Survey child is unclosed. | Works unchanged: no Survey, no word; the waterfall falls to the member and judge rules. |
| `tui/defogtab.go:203-208` | Sorts the Survey first among HITL children. | Works unchanged. |
| `nami/prompts/speccing.md:20-30` | Reads "the closed kind:survey child's notes" as a decision source. | Runs, but finds no Survey and none of the landed Chart's closed defog beads: they are children of the landed Chart. What speccing reads across the two Charts is the sibling research bead "How the speccing session learns a Remnant's exit and reads a respin Chart's two Charts". |
| `nami/prompts/promote-or-stamp.md:27-34` | Skips "the kind:survey child (the charting session)". | Works unchanged. |

No check that a Chart has a Survey was found: `grep -rn KindSurvey --include='*.go'` lists only the sites above plus theme, recents, route and registry entries and `bd/defogclose.go:84`, which lets a Survey be the `--by` decider of an obsoleted defog bead.

### 3b. "A Chart is caused-by a Signal"

| Site | What it does | Respin Chart caused-by its Remnant |
| --- | --- | --- |
| `zoro/sweep.go:90-104` (`Escalate`) | From a Spec's Chart, `bd.CausedBy(from, contract.KindSignal)`; none is the error "has no caused-by Signal to hang the fresh Chart on". | **Misbehaves**: a pivot escalated on a Checkpoint of the respin Chart's Spec fails here. Needs a Remnant → landed Chart → Signal hop, as `specOf` has for a Checkpoint (`bd/succession.go:503-514`). |
| `bd/jirakey.go:28-51` (`jiraKeyOf`) | Walks `caused-by` Spec, Chart, Signal for a `jira-` external ref. | **Misbehaves silently**: the walk stops at the respin Chart, so a key on the original Signal is not found; only the Initiative fallback (`:52-60`) remains. Needs the same hop. |
| `zoro/sweep.go:238-249` (`spawnCorrectedSpec`) | A corrected Spec hangs on the old Spec's Chart when it has one. | Works unchanged: it finds the respin Chart. |
| `zoro/zoro.go:195-215` (`checkpointBase`) | A Chart-backed Spec's Checkpoint is cut from that Chart's landed base (Anchor: pin or `Chart: <id>` trailer). | Works unchanged, and correctly: the one Spec is caused-by the respin Chart, whose land sits after the landed Chart's. |
| `bd/succession.go:531-540` `InitiativeOf` | A successor joins its predecessor's unclosed Initiative parent. | Works for the Checkpoint respin by reading the landed container (`remnant/respin.go:164`). Under membership the Chart Remnant's parent is the landed Chart, so the respin Chart's Initiative must likewise be read off the landed Chart, never off the Remnant. |
| `bd/chainhead.go:23-39` `IsChainHead`, `:44-62` `WithdrawSet` | A head is unparented or an Initiative's child with no unclosed bead caused-by it; withdraw walks `CausedBy` back. | Works: the respin Chart is a head; the walk reaches the closed Remnant and stops. |

### 3c. "A closed Chart has a Spec successor"

`bd.SpeccedReason` is written in two places and parsed nowhere (`grep -rn 'SpeccedReason' --include='*.go'`: `bd/succession.go:212`, `nami/nami.go:763`, `session/hitlrun.go:157`). The assumption lives in walks, not in reason parsing:

| Site | What it does | Landed Chart closed `respun: <respin Chart>` |
| --- | --- | --- |
| `bd/succession.go:1551-1608` `LiveHead` | From a closed bead: its unclosed `caused-by` successor, else its `supersedes` target, else closed successors. A dead end is "chain ended". | **Misbehaves**: from the original Signal the walk reaches the landed Chart, whose only `caused-by` successors are Renumber Checkpoints (`nami/renumber.go:83-91`), and ends. A duplicate of the Signal would release its dependents as `ended` (GLOSSARY Carry entry) while the work lives on the respin Chart. |
| `nami/nami.go:482-485` `carryOrdering` → `bd.Carry` (`bd/succession.go:707-754`) | Copies the predecessor's outgoing ordering onto the successor; any successor kind. | Works for Survey Q9 ("its ordering carries to the respin Chart") when the respin calls `bd.Carry(landed, respinChart)`. It also carries an open Latch onto the successor (`bd/succession.go:762-794`). Nothing calls it for a `respun:` close today. |
| `tui/defogtab.go:434-456` `chartOutcome` | `landed` when a Spec is caused-by the Chart; else by reason prefix `handed back:`, `rejected`, duplicate or superseded; else `closed`. | Reads `closed` (`:455`). Needs a `respun` word, and a landed sha, since this Chart did land (`:437-441` read it only inside the Spec arm). |
| `session/hitlrun.go:224-234` | After a closed Survey's session, a closed Chart with no Spec successor has its `chart/<id>` deleted (`:390`). | Reachable only from a Survey session ending after the Chart closed; the landed Chart's Survey closed long before. Not reached, but the predicate "closed and no Spec successor ⇒ pushed back" is now false for a `respun:` Chart. |
| `bd/spine.go:58-68` `spineOf` (Retrospective spine, ADR 0281) | Follows `caused-by` and `parent-child` everywhere, `related` from a Rollback, Pivot or Remnant. | Works unchanged under membership: landed Chart —parent-child— Remnant —caused-by— respin Chart. |
| `bd/lineage.go:196-214` (`Lineage.Spine`, back to the root) | From a bead, follow `caused-by`; through a Rollback or Remnant take its first `related` target (`:200-202`); else a same-kind `supersedes` (`:203-209`). | Under membership the Remnant has no `related` edge (§1c), so the hop returns "" and the respin Chart becomes its own root: the landed Chart, its Signal and its defog cost fall off the stats spine. |
| `bd/lineage.go:233-262` (forward) | Adds `caused-by` dependents, same-kind `supersedes` targets, and, **for a Checkpoint only** (`:243`), the respins of its related Remnants (`:255-262`). | From the Signal the walk reaches the landed Chart and stops: the Chart has no Remnant arm, whatever the edge. |
| `remnant/respin.go:39` `RespinOf`, `remnant/remnant.go:62-65` `HasRespin` | `bd.SuccessorOf(remnant, contract.KindCheckpoint)`. | Misses a respin Chart; `refuseRespin` (`remnant/remnant.go:202-211`) would then let drop or offshoot close a Remnant that holds a crashed respin's Chart Draft. Needs the kind of the landed container. |
| `luffy/respin.go:23-49` `respinSection`, via `withRespin` (`luffy/respin.go:53-56`) from both Approval prompts (`luffy/luffy.go:98, 429`) | Gated only on the Approval's parent being caused-by a Remnant (`:25`); then reads the seed off `checkpoint/<parent id>` (`seedOf`, `luffy/respin.go:15-17`) and appends "This Checkpoint is a respin" (`:49`). | **Misbehaves**: a respin Chart's Approval passes the gate, so the Checkpoint Packet text is appended and the seed read names a `checkpoint/<chart id>` branch that does not exist (the read's result on a missing branch was not run). Needs a Chart arm; what that arm says is the Chart's first Not-yet-specified patch. |
| `bd/bd.go:392-421` `defaultIDsSQL` (the TUI's default snapshot) | Loads the closed `related` target of an unclosed Remnant (`:409-410`), and, for an unclosed **Checkpoint** caused-by a Remnant, that closed Remnant, its landed container and the container's cause (`:411-421`, each arm `lc.label='kind:checkpoint'`). | Under membership the `:409-410` arm finds nothing, but an unclosed landed Chart and its child Remnant load as open beads anyway. Once the landed Chart is closed `respun:` for more than the 24 h window (`:396-400`), an open respin Chart's closed Remnant and landed Chart are not loaded: the respin arms need a Chart twin. |
| `zoro/zoro.go:94-106` `launchRemnant`; `tui/remnantrow.go:147-148` (the X drop dialog's ref list) | Resolve the landed container through `bd.RemnantLanded` / a `Related` Checkpoint; a miss is "related to no landed Checkpoint". | Misbehaves for a Chart Remnant under either edge: both need the landed-container lookup of §1d cost 1. Who launches it is Survey Q4. |
| `tui/chartword.go:165` | A Chart with a `landed:` Landing and a live effort reads `speccing`, "Spec session holds the Chart". | Works for the held Chart (no effort runs on it); a live effort on a landed Chart is always the speccing dispatch, since the respin close runs from the Remnant's session. |

### 3d. Recommendation

1. **Close the landed Chart through the `bd.Retire` shape**: force-close `respun: <respin Chart>` and record landed Chart `supersedes` respin Chart (`bd/pivot.go:252-272`). `Escalate` already retires an old Chart onto a fresh one this way (`zoro/sweep.go:147-151`). That one edge repairs `LiveHead` (`bd/succession.go:1582-1593`) and both directions of `Lineage.Spine` (`bd/lineage.go:203-209, 238-242`, same-kind `supersedes`) with no new arm, under either hold mechanism. ADR 0407 (mugicrew-a-respin-checkpoint-is-caused-by-its-remnant…) §1 rejects `supersedes` for a landed **Checkpoint** because it "is history"; a Chart closed unspecced is the escalate case instead. This is a real choice for the grilling.
2. **Carry explicitly**: `bd.Carry(landed, respinChart)` before the close, recorded through `eventlog.RecordCarry` as `carryOrdering` does (`nami/nami.go:482-485`).
3. **Two walks need a Remnant hop from a Chart to its Signal**: `Escalate` (`zoro/sweep.go:98-104`) and `jiraKeyOf` (`bd/jirakey.go:34-46`). One shared helper, shaped like `specOf`'s Remnant leg, serves both.
4. **`RespinOf`/`HasRespin` take the successor kind from the landed container** (`remnant/respin.go:39`, `remnant/remnant.go:62-65`).
5. **`chartOutcome` gains `respun`** ahead of the generic `closed` (`tui/defogtab.go:446-455`).
6. **Nothing is needed for the missing Survey itself.** Every Survey reader is either launched from a Survey bead or tolerates none (§3a). The only birth rule is the existing Draft-until-publish one.

## Open questions / gaps

- **One batch closing a parent after its last child.** Not run: whether `bd batch` accepts `close <remnant>` then `close <landed chart>` in one script when the Remnant is the Chart's last open child (§2f.8). If it does not, the respin must force-close the Chart first and rely on `refuseRespin` to make the re-run converge.
- **ADR 0268's guard versus the code.** The ADR says the widened blocker guard stops a forced run-now on an already-landed Chart; the code reads blockers only when the Chart has not landed (`nami/nami.go:722-724`). Not resolved here; under membership it does not matter for the Remnant.
- **Does a Chart's Approval ever wait on an un-draft?** `bd.AwaitingUndraft` is kind-and-body only (`bd/succession.go:1541-1543`) and `gateChart` spawns plain Approvals (`nami/nami.go:873-878`); which path writes the `MR:` line on a Chart's Approval was not traced. §2c's stuck-Approval case depends on it.
- **A merge seen with no open Landing.** Recommendation §2f.4 leaves that case on today's per-child Signals plus a late Remnant from Nami. How often a Chart's stale MR is merged after its Landing closed `obsolete: branch advanced without landing` (`jinbe/jinbe.go:463-465`) was not measured.
- **Who owns a Chart Remnant's session.** `registry/registry.go:49` maps `kind:remnant` to Zoro; Survey Q4 gives a Chart's to Nami. The registry is keyed by kind alone. Out of this bead's three questions; not traced.
- **Stats and History readers beyond the two spines.** `bd/spine.go` and `bd/lineage.go` were read in full for the Remnant legs. The TUI History and Retrospective tabs' own rendering of a closed Chart (`tui/history.go`, `tui/retro.go`) was read only for `KindChart` references (`tui/history.go:227`, `tui/retro.go:27`), neither of which keys on a Spec successor.
- **Doctor.** No doctor check that reads a Chart's Survey, close reason or Spec successor was found by `grep -rln doctor --include='*.go'` followed by the `KindSurvey`, `SpeccedReason` and `SuccessorOf(.*KindSpec` greps; a check phrased another way would have been missed.
- **TUI graph ordering and goto.** `tui/graph.go` (member chain order by `CausedBy`) and `tui/goto.go` (a bead's "successor" rows) were not read; a respin Chart caused-by a Remnant is no `CausedBy` successor of the landed Chart, so both may show the two Charts as unlinked.
- **Before-land Errands on a landed Chart, the respin Chart's Approval body, and the Remnant row's counts** stay the Chart's Not-yet-specified patches; this doc only locates the code each touches (`jinbe/remnant.go:53-62, 90-94`; `nami/nami.go:770-772`; `tui/remnantrow.go:71-81`).
