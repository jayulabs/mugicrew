# How a respin Chart re-files defog beads, adopts their kept branches and seeds through a replay chart-conflict

Status: Research (input to the Spec of Chart "A Forge merge that strands in-flight Chart work files a Remnant that asks the human how to recover it", mc-74yw1)
Date: 2026-11-25
Bead: mc-74yw1.3

## Purpose

The Survey settled that a Chart's respin is a respin Chart: a new Chart caused by the Remnant, cut from fresh mainline with a replay seed. It re-files unstarted grillings, research and prototypes, lets a finished defog bead refused at integrate adopt its kept effort branch, and files a replay variant of the chart-conflict when the replay conflicts (Chart Notes, Survey Q1, Q6, Q8). This doc reads the Checkpoint respin as built and answers four questions:

1. which parts of the Checkpoint respin apply to a Chart branch unchanged;
2. how each defog kind integrates today, and what adoption needs for each;
3. how a chart-conflict is routed, resolved and escalated, and what a replay variant needs;
4. whether ADR 0408 (mugicrew-a-respin-waits-for-the-same-land-s-renumber…) holds unchanged for a Chart.

Each section ends with a recommended mechanism. No code was changed. Paths are relative to `apps/mugicrew/`, read at commit `3d5afd12`. A statement marked "inference" was traced through the code but not run. The earlier doc `docs/research/respin-checkpoint-cut-replay-and-cross-container-integrate.md` is cited as "the Checkpoint research".

## 1. What the Checkpoint respin does, and what a Chart can reuse

`remnant.Respin` (`remnant/respin.go:96-223`) runs these legs in order. The table says whether each works for a Chart as written.

| Leg | Code | For a Chart |
|---|---|---|
| Renumber hold | `respin.go:99-111`, via `s.Landed` and `s.Renumbers` | **Changes.** `bd.RemnantLanded` looks only for a `kind:checkpoint` along `related` (`bd/remnant.go:104-106`), so a Remnant related to a Chart reads as "related to no Checkpoint" (`remnant/remnant.go:135-137`). `bd.RenumberCheckpointsOf` is container-agnostic (`bd/remnant.go:110-116`). See §4 for the timing problem. |
| Take: open, unblocked, sweep late children | `remnant/remnant.go:114-178` | **Mostly unchanged.** `StrandedChildren` drops Landings, MR Watches and Approvals awaiting undraft (`remnant.go:78-86`); a Chart's other open Approval or Forge Review is not dropped. `OpenPivots` reads pivot blockers (`bd/pivot.go:138-140`) and finds none on a Chart. |
| Read `Landed-tip:`, head, `Stranded:` from the Remnant body | `respin.go:121-126` | **Unchanged.** Body parsing does not read the container kind. |
| `SpecOf(landed)` and the `Spec:` body line | `respin.go:127`, `:82-84` | **Does not apply.** A Chart has no Spec yet; the respin Chart writes it (Survey Q1). |
| Find or spawn the respin | `respin.go:131`, `:168-177`; `RespinOf` is `SuccessorOf(r, KindCheckpoint)` (`respin.go:39`) | **Changes kind only.** `SpawnSuccessorIfAbsent(remnant, …)` is generic; the kind becomes `chart` in both `RespinOf` and the spawn. `Parent` (the Initiative), `Context`, `Repo` and `DraftedBy: rem.ID` carry over as written. |
| Respin body | `respinBody`, `respin.go:80-87` | **Changes.** Survey Q7 gives the respin Chart the landed Chart's body. A verbatim copy would carry any `Anchor:` line, which `reconcileChart` reads as "already landed" (`nami/nami.go:663-664`), and any `Rate limited:` marker Nami wrote on the Chart (`nami/nami.go:681`, `:1107-1121`). |
| Fetch mainline | `respin.go:42-44`, `:153` | **Unchanged.** |
| Three-way replay | `git.Repo.ReplayOnto`, `git/replay.go:26-37` | **Unchanged.** It is `merge-tree --write-tree --merge-base=<tip> <mainline> <head>` over three shas and writes no ref. |
| Seed commit and trailers | `git.Repo.SeedCommit`, `git/replay.go:41-47`; `nami.ReplaySeedSubject`, `ReplaySeedTrailers` (`nami/nami.go:1046-1054`) | **Unchanged.** Subject `replay: stranded work of <title>`, trailers `Replayed: <Tip>..<head>` and `Remnant: <id>`. The one reader of the `Remnant:` key looks on `checkpoint/<id>` (`luffy/respin.go:16`); a Chart's Approval body is listed under the Chart's Not-yet-specified. |
| Cut the branch | `respin.go:201`, `git.CutBranch` | **Changes name only**: `chart/<id>` instead of `checkpoint/<id>` (`respin.go:137`, `:201`). |
| Replay Conflict when the replay conflicts | `respin.go:189-194`, `replayConflict` `:351-360` | **Changes.** It files `kind:conflict`, which routes to `checkpoint/<parent>` (`route/route.go:104-113`). See §3. |
| Re-file members | `refile`, `respin.go:229-280` | **Changes the kind filter.** It keeps only Builds and Critiques (`respin.go:248`). `memberFor`, the `supersedes` edge, the blocker edge and the `[draft]` skip are generic. See §2. |
| Drop `Base:`/`Tip:` pins | `dropPins`, `respin.go:364-373`, Critiques only (`:296-298`) | **Does not apply.** Of a Chart's members only a chart-conflict carries pins (`nami/nami.go:981-996`), and it stays closed (Survey Q6). |
| Adopt the kept effort and cut ref | `adopt`, `respin.go:304-317`; `git.Repo.AdoptEffort`, `git/replay.go:57-77` | **Unchanged.** See §2c. |
| Carry before-land Errands | `carryErrands`, `respin.go:377-391` | Open on the Chart (Not-yet-specified); not studied here. |
| Sweep Build for landed Renumber moves | `sweepMoves`, `respin.go:399-441` | **Changes.** A Build cannot be a Chart member. See §4. |
| Publish the Draft with the Remnant's close | `publishRespin`, `respin.go:62-65` | **Unchanged.** |

**Recommendation.** Keep one `Respin` and branch on the landed container's kind for: the related-container lookup, the respin's kind and branch name, the body, the member kinds, the conflict kind, and the sweep member. `ReplayOnto`, `SeedCommit`, the seed subject and trailers, `CutBranch`, `AdoptEffort` and the publish need no change. When copying the landed Chart's body, drop its `Anchor:` and `Rate limited:` lines.

## 2. How each defog kind integrates today, and what adoption needs

### 2a. The shared path

- `route.Route` sends a grilling, Survey, research, prototype and chart-conflict to `effort/<id>`, integrating onto `chart/<parent>` (`route/route.go:114-132`). Mode is Squash for the three defog kinds and Replace for a chart-conflict (`route.go:151-163`).
- `mugicrew integrate` routes the bead and runs `git.Repo.Integrate` for Squash (`session/integrate.go:55`, `:86`). It replays the effort's own commits with `rebase --onto <container tip> <start>` and squashes them (`git/git.go:2585-2640`).
- A landed container refuses under the land lock (`integrateRefusal`, `git/git.go:2826-2840`), which is exit 3 (`session/integrate.go:96-98`).
- The backstop's exit-3 arm calls `carryStranded` (`session/backstop.go:124-138`). `carryToRemnant` looks up the Remnant by the container's `related` edge (`session/stranded.go:82`, `bd/remnant.go:13-23`), so it will find a Chart's Remnant once one exists. With none, a Chart member gets its own Signal and closes `obsolete: container landed; carried by <signal>` (`stranded.go:135-150`, `bd/succession.go:192`). `effort/<id>` is kept.
- `remnantPending`, which pauses a child whose container landed before its Remnant was filed, returns nil for anything but a Checkpoint (`stranded.go:113`).

### 2b. Per kind

| Kind | Mode, owner | What the session leaves, and where | Order of Chart edits against integrate |
|---|---|---|---|
| grilling | HITL, Nami (`registry/registry.go:43`) | Docs commits on `effort/<id>` (`nami/prompts/grilling.md:17-19`) | Chart body lines and Draft defog beads are written at step 4, **before** integrate at step 5 (`grilling.md:20`, `:46`). The bead closes `answered:` only after exit 0 (`grilling.md:51`). |
| research | AFK, Nami (`registry.go:44`) | One doc commit on `effort/<id>` | The agent integrates first, then appends the Decisions-so-far line (`nami/prompts/research.md:45`, `:58`). Nami closes on the pointer line (`nami/nami.go:81-84`). |
| prototype | HITL, Sanji (`registry.go:55`) | ADR and glossary commits on `effort/<id>`; the throwaway on a side ref | Throwaway pushed at step 3, Chart tended at step 5, integrate at step 6 (`sanji/prompts/prototype.md:28`, `:88`, `:107`). |

Three facts follow.

1. **A HITL defog bead refused at integrate reaches the carry.** A clean HITL exit publishes the session's Drafts and then runs the backstop with `failed=false` (`session/hitlrun.go:347`, `:372`). The bead is still open because the prompt closes only after exit 0, so the exit-3 arm carries it.
2. **A research bead refused at integrate does not reach the carry.** On exit 3 the agent stops without its pointer line (`research.md:51-53`). `runResearch` then returns an error (`nami/nami.go:81-83`). Dispatch passes `err != nil` as `failed` (`dispatch/dispatch.go:492`), and a failed effort skips the backstop's integrate (`session/backstop.go:70-73`). The bead stays open and is re-dispatched until the failure pause. A paused child counts as running and holds the Remnant (`remnant/remnant.go:104-106`).
3. **A grilling's and a prototype's Chart edits outlive the refusal.** Their Decisions-so-far lines are already on the landed Chart's body, and their Drafts publish as open children of the landed Chart. `take` sweeps those children onto the Remnant on the next exit (`remnant/remnant.go:141-172`).

### 2c. Adoption

- `AdoptEffort(old, new)` creates `effort/<new>` at `effort/<old>`'s head and `refs/mugicrew/cut/<new>` at the old cut, in one ref transaction. It refuses with `ErrNoCutRef` when the old cut ref is missing (`git/replay.go:57-77`). It reads no bead and no kind.
- With both refs, `Integrate` on the new id takes its start from `OwnWorkStart` (`git/git.go:2650-2668`) and replays only the effort's own commits onto the respin tip (`git/git.go:2608`). The Checkpoint research §3c traced this as container-agnostic. Nothing in it reads the branch prefix.
- `NewEffortWorktree` checks out an existing `effort/<new>` and leaves a branch with own commits alone (`git/git.go:349-407`).
- The squash subject and trailer come from the **new** bead (`session/integrate.go:86`), so the adopted commits land under the new id.

Adoption therefore needs no git change for any defog kind. What differs from a Build is what happens next:

- **research.** The re-filed bead is AFK, so a new session runs on the adopted branch. Its prompt says to update "a docs/research/ doc for this bead" in place (`research.md:18-20`), but the adopted doc's header names the old bead id, and its commit subject does too. Nothing tells the new session that the doc is its own (inference from the prompt text).
- **grilling and prototype.** The re-filed bead is HITL, so the adopted commits integrate only when a human launches the session. ADR 0402 (mugicrew-a-remnant-s-respin-carries-builds-and-critiques…) point 1 says a finished Build's commits "integrate without a rerun"; for a HITL kind that is not true without a human.
- **A hand integrate exists.** `mugicrew integrate` run by a human prints "integrated; bead still open: bd close <id>" (`session/integrate.go:129-130`).

### 2d. A prototype's side ref

- The throwaway is committed in a detached tree cut at `chart/<chart-id>` and written with `git update-ref refs/mugicrew/prototypes/<chart-id> HEAD` (`sanji/prompts/prototype.md:25-28`). The ref is keyed on the **Chart** id, not the bead id (`route/route.go:174-176`, `sanji/sanji.go:55-60`). It is never integrated (`prototype.md:15-16`), and no code deletes it (`dispatch/dispatch.go:390`).
- The speccing session reads the ref of the Chart it specs (`nami/prompts/speccing.md:40-41`).
- So a respin Chart has no `refs/mugicrew/prototypes/<respin id>`. The landed Chart's throwaway stays at `refs/mugicrew/prototypes/<landed id>`, where the respin Chart's speccing session does not look.

A prototype's re-file therefore carries:

- **unstarted:** title and body only. Nothing of it is on any ref.
- **finished and refused at integrate:** its ADR and glossary commits through the adopted `effort/<old>`, exactly as a grilling's. Its throwaway is already on the landed Chart's side ref, written before the integrate ran.

### 2e. Which defog beads must not be re-filed

- **An escalation grilling.** It is drafted by a chart-conflict and blocks it (`nami/nami.go:213-226`). Its launch prompt is chosen by whether an open chart-conflict waits on it (`nami/nami.go:254-260`, `bd/defogclose.go:14-21`). The chart-conflict stays closed (Survey Q6), so a re-filed copy would open as a plain grilling about a conflict that no longer exists.
- **A grilling with a `Source:` line.** It answers a review thread on the landed Chart's Merge Request (`nami/nami.go:251-253`, `:333-338`). That MR is merged.

### 2f. Recommendation

- **Kinds.** `refile` re-files `grilling`, `research` and `prototype` Child: lines, and skips an escalation grilling (discovered-from a chart-conflict) and a `Source:` grilling. Everything else stays closed, as Survey Q6 says.
- **Adoption.** Reuse `adopt` and `AdoptEffort` unchanged, including the cherry-pick note for a missing cut ref (`respin.go:312-316`).
- **Body.** A re-filed member that adopts a branch gains one line naming the bead it supersedes and that its work is already committed, for example `Adopted: effort/<old> (work of <old id>, finished; integrate and close)`. This lets a research session treat the existing doc as its own, and tells a grilling or prototype session not to interview again.
- **Research refused at integrate.** Make exit 3 reach the carry: either `runResearch` treats an exit-3 stop as a clean, unclosed finish so the backstop runs, or the Remnant sweep lists a failure-paused research bead with its kept branch. Without one of these, the bead holds the Remnant until a human unpauses or closes it.
- **Prototype side ref.** At respin, copy `refs/mugicrew/prototypes/<landed id>` to `refs/mugicrew/prototypes/<respin id>` when it exists (create-only, as `AdoptEffort` creates its refs). The respin Chart's speccing session then finds the validated throwaway where its prompt looks. Drop deletes the landed ref with the other kept refs; offshoot names it in its Signal.
- **`remnantPending`.** Extend it to a landed Chart under gitlab, so a child refused before the Remnant is filed waits for it instead of filing its own Signal (`session/stranded.go:113`).

## 3. A chart-conflict today, and what a replay variant needs

### 3a. Filing

- Jinbe's Landing files it for a Chart parent: `kind:chart-conflict`, titled `<Chart title> conflicts with main`, discovered-from the Landing (`jinbe/jinbe.go:2340-2350`).
- The body is `ChartConflictBody`: `branch:`, `Base:`, `Tip:`, `variant:` and, for a clash, `clashes:` (`nami/nami.go:981-1001`). The variants are `rebase-conflict`, `number-clash` and `requested` (`nami/nami.go:963-968`). A requested rebase is filed by `rebase/rebase.go:152`.
- `ConflictReplay = "replay"` already exists as a constant, with `ReplayConflictBody` and `ReplayConflictTitle`, and none of them reads the container kind (`nami/nami.go:969-973`, `:1016-1033`).

### 3b. Routing

- A chart-conflict is a Replace leaf on `chart/<parent>` with `d.Tip` set from its `Tip:` line (`route/route.go:114-132`, `:151-157`).
- The replay arm that sets `d.Tip = base` is guarded by `b.Kind == contract.KindConflict` (`route.go:158-162`). A chart-conflict with `variant: replay` does not match it, so `d.Tip` stays the stranded branch's old head, which the respin Chart never held.
- `NewEffortWorktree` cuts the effort at the pin only while the container descends from it, else at the container tip (`git/git.go:357-360`). For an old head that is the container tip, which is the empty cut (inference).

### 3c. Resolution

`runChartConflict` (`nami/nami.go:125-185`):

1. reads the pins with `chartConflictPins`; a missing base is an error (`nami.go:1072-1084`);
2. runs the headless session on `prompts/chart-conflict.md`;
3. on `Resolved: <summary>`, runs `checkResolved(repo, base, tip)`; a failure restores the session-start tip and fails the effort (`nami.go:161-163`);
4. runs `mugicrew integrate` itself; exits 2, 4 and 5 return nil for the backstop to settle (`nami.go:167-177`);
5. closes the bead `resolved: <summary>` with the publish (`nami.go:181-183`).

A Chart has no Review, so the close alone re-drains it (`nami.go:113-114`).

`CheckResolved` (`git/git.go:3046-3134`) asserts: (1) no rebase in progress, a clean tree, base an ancestor of HEAD; (2) no numbered-file clash against base; (3) when tip is set, every path HEAD changes against base lies in `merge-base(base, tip)..tip`, or is a renumbered file, or a path mainline renamed from a Chart path.

### 3d. Escalation

- On `Escalate: <title>` Go files a grilling Draft as a Chart child, drafted-by and discovered-from the conflict, and adds `conflict blocks→grilling` in the same publish (`escalateChartConflict`, `nami/nami.go:202-227`). An open grilling blocker already on the conflict files nothing (`nami.go:203-206`).
- The human answers in the grilling's notes through its launch; the next AFK run applies answers closed `answered` (`prompts/chart-conflict.md:40-50`).
- While the conflict is open, obsolete, supersede and withdraw refuse that grilling (`bd/defogclose.go:41-53`).

### 3e. Where a replay variant misfires against the code as written

1. **The prompt has no replay leg.** It names three variants (`prompts/chart-conflict.md:10-13`) and its legs all rebase (`:52-73`).
2. **The roll-forward check passes on the empty cut.** The prompt's "inspect first" block ends `Resolved: already resolved` when base is an ancestor of HEAD, the tree is clean, no number clashes, and no path outside the Chart's diff differs from base (`chart-conflict.md:24-38`). An effort cut at mainline with no seed meets all of these. `CheckResolved` then passes too, since HEAD equals base. `IntegrateReplace` returns "" for a head equal to the tip (`git/git.go:2697-2699`), which is exit 0, and the bead closes `resolved` with no seed on the branch (inference; not run).
3. **Check 3 can reject a correct seed.** With `Tip:` the old head, the allowed paths are `merge-base(mainline, old head)..old head`. A stranded commit that returns a landed file to its pre-Chart content changes that file in the seed, but the file is identical at both ends of that range, so it reads as stray (inference from `git/git.go:3081-3131`).
4. **The route arm is Conflict-only** (§3b).
5. **Nothing checks that a seed commit exists.** Franky's replay leg is prompt-only (`franky/prompts/conflict.md:18-31`); no Go code on either side looks for the `Remnant:` trailer before closing.
6. **`existingReplayConflict` and `existingReplayBase` match `KindConflict`** (`respin.go:326`, `:341`), so a re-run would not find a chart-conflict it filed and would not cut at its `Base:`.

### 3f. Blocks edges

`refile` adds `member blocked-by conflict` for each member it files when a blocker id is passed (`respin.go:264-268`), using `bd.Blocks` (`remnant/remnant.go:48`). It is kind-agnostic. A blocked defog bead is not ready, and the chart-conflict's close releases it. An escalation grilling filed by the replay chart-conflict is a new child the conflict itself is blocked by, so it is not caught by those edges.

### 3g. Recommendation

- **Kind and body.** File `kind:chart-conflict` with `ReplayConflictBody` (it already carries `variant: replay`, `Base:`, `Tip:`, `Replay-from:`, `Seed-subject:` and `Seed-trailer:` lines), titled with `ReplayConflictTitle`. Add the `branch:` line the chart-conflict prompt expects.
- **Route.** Widen the replay arm at `route/route.go:160` to `KindChartConflict`, so the Replace pin is the `Base:` the respin Chart was cut at.
- **Respin lookups.** `existingReplayConflict` and `existingReplayBase` match the conflict kind of the landed container's kind.
- **Prompt.** Add a `replay` leg to `prompts/chart-conflict.md` modelled on Franky's (`franky/prompts/conflict.md:18-31`): no rebase; three-way `merge-tree`; one seed commit with the body's subject and trailers. Its roll-forward test must be "HEAD carries the `Remnant:` trailer", not the rebase test. Escalation stays as it is, since two contradictory sides in a replay hunk are the case the prompt already escalates (`chart-conflict.md:75-86`).
- **Go check.** For `variant: replay`, `runChartConflict` requires a seed commit carrying the `Remnant:` trailer before it integrates, and runs `CheckResolved` with check 3 anchored on `Replay-from:..Tip:` rather than `merge-base(base, tip)..tip`, or skips check 3 for this variant.
- **Blocks edges.** Keep `refile`'s edges as they are.

## 4. Whether ADR 0408 holds for a Chart

ADR 0408 has five points. Each is checked against how a Chart's Renumber Checkpoint is minted.

### 4a. Who mints, and when

- **Checkpoint.** Jinbe's `closeLanded` mints the Renumber Checkpoint and then files the Remnant in the same call (`jinbe/jinbe.go:293-298`). The Renumber therefore exists before any Remnant can be taken. ADR 0408's context states this premise.
- **Chart.** Jinbe's Landing only closes itself for a Chart: `landedClose` flags the stale pin, closes the MR and closes the Landing (`jinbe/jinbe.go:553-568`). It mints nothing. The mint is Nami's, inside `reconcileChart` (`nami/nami.go:707-711`, `mintRenumber` `:914-931`).
- `reconcileChart` reaches that line only when the Chart is `chart:defogged` (`nami.go:635`) and has **no open child** (`nami.go:648-654`). Stranded children that are still running hold it off.
- `MintRenumber` itself is container-agnostic: it spawns the Checkpoint caused-by the landed container (`nami/renumber.go:83-91`), and `RenumberPred` recognises a Chart predecessor (`renumber.go:27-34`).

So for a Chart, the Remnant (filed when the merge is seen, Survey Q3) can exist before the Renumber Checkpoint does. Two consequences:

1. **The hold can miss.** `Respin` refuses only when it finds an open Renumber Checkpoint caused-by the landed container (`respin.go:99-111`). If the human takes the Remnant after the last child closes but before Nami's next pass, no Renumber exists yet and the respin goes first.
2. **The mint can be skipped.** Survey Q2 has an open Remnant hold the landed Chart's speccing, and Q9 closes the landed Chart `respun: <id>` under respin. If that hold stops `reconcileChart` before line 707, or the Chart closes before Nami's pass, `mintRenumber` never runs and the landed clash stays on mainline. Where the hold sits is the question of the sibling research "How a landed Chart is held unspecced by its Remnant, and what a Survey-less respin Chart breaks".

### 4b. Point by point

| ADR 0408 point | Holds for a Chart? |
|---|---|
| 1. The respin goes second | **Only if the mint is made to precede the Remnant** (§4a). The check itself works once `s.Landed` resolves a Chart (§1). |
| 2. The replay needs nothing new | **Holds.** `ReplayOnto` is the same call. The Renumber Build's bead scope is the landed container and its subtree (`RenumberScope`, `renumber.go:41-62`), which includes the landed Chart's own body and its defog children. A respin Chart that copies that body after the Renumber closes copies swept text. |
| 3. The dry-run flags it | Holds in substance; the session owner is Nami (Survey Q4), not Zoro. |
| 4. A sweep Build runs last | **Does not hold as written.** A `kind:build` routes to `checkpoint/<parent>` (`route/route.go:104-113`); under a Chart parent that branch does not exist. |
| 5. `RenumberScope` and `RenumberPred` unchanged | **Holds**, with one caveat. A respin Chart is caused-by its Remnant, so it is outside both. But the Renumber Checkpoint and the landed Chart's Spec are both caused-by the landed Chart; `RenumberCheckpointsOf` filters to `kind:checkpoint` (`bd/remnant.go:110-116`), so the Spec is not mistaken for one. |

### 4c. What can do the sweep on a Chart

- The chart-conflict's `number-clash` leg already runs crew doc sequence-renumber.md on a Chart branch, and names the sweep's beads as "the Chart body and its defog beads" (`prompts/chart-conflict.md:68-73`). Step 5 of that doc scopes the file sweep to files the branch changed (crew doc sequence-renumber.md, step 5).
- A chart-conflict is a Replace leaf pinned at a `Tip:`. `IntegrateReplace` replays onto the effort any commits the Chart gained since the pin (`git/git.go:2700-2714`), so a sweep filed before later members integrate still publishes.
- `CheckResolved`'s check 3 allows only paths in the Chart's own diff (`git/git.go:3071-3131`), which is the sweep's file scope.

### 4d. Recommendation

- **Mint with the Remnant.** Whichever leg files a Chart's Remnant (Jinbe's `landedClose` for a Chart, Nami's reconcile as fallback) calls `MintRenumber` first, as `closeLanded` does for a Checkpoint. Both callers already own a `mintRenumber` over the shared function (`jinbe/jinbe.go:323-337`, `nami/nami.go:914-931`), and every leg of it is idempotent (`renumber.go:64-69`). Nami's later call then finds the Checkpoint and files nothing.
- **Keep ADR 0408 points 1, 2, 3 and 5** for a Chart, with Nami as the session owner in point 3.
- **Replace point 4's Build** with a chart-conflict of a new `sweep` variant on the respin Chart: body in sequence-renumber.md step 5 wording, naming each landed move; bead scope the respin Chart's body and its defog beads; blocked by every other member, including a replay chart-conflict, as `sweepMoves` does today (`respin.go:433-439`). This needs a `sweep` leg in `prompts/chart-conflict.md` and a pin: `Base:` the mainline the respin was cut at, `Tip:` the respin Chart's head when filed.
- **Record the Chart difference in the new ADR** next to ADR 0408, rather than amending it: the hold, the replay and the scope rules are unchanged; the mint timing and the sweep member differ.

## Open questions / gaps

- **Where the Remnant's hold sits in `reconcileChart`.** §4a's second consequence depends on it. The sibling research on the unspecced hold owns the answer; this doc only shows that a hold placed before `nami/nami.go:707` skips the mint.
- **Jinbe and Nami minting concurrently.** Jinbe's Landing pass and Nami's Chart pass run under different claims (`nami/nami.go:915`, `jinbe/jinbe.go:332-335`). `SpawnSuccessorIfAbsent` is the only guard against a double mint. Not tested.
- **§3e points 2 and 3 are inferences.** Neither the empty-cut "already resolved" path nor the check-3 rejection was run. A throwaway repo with a conflicting replay would confirm both.
- **A finished HITL defog bead still needs a human.** §2c shows the adopted commits of a grilling or prototype integrate only on launch. Whether respin should instead integrate them itself (it has no effort tree to rebase in) or leave a hand `mugicrew integrate` step is undecided.
- **A sweep chart-conflict filed before late members.** The promote-or-stamp judge can add defog children to the respin Chart after the sweep is filed (`nami/nami.go:635-646`). `sweepMoves` re-adds edges only on a respin re-run (`respin.go:396-398`), so a later child is not behind the sweep. A Checkpoint has the same gap for a late Critique.
- **Side ref overwrite.** One ref per Chart means a re-filed prototype's new throwaway replaces the copied one (`sanji/prompts/prototype.md:28`). Whether the old commit should stay reachable was not decided.
- **Approval body and Errands.** How a respin Chart's Approval separates replayed from landed work, and whether before-land Errands carry, are the Chart's own Not-yet-specified items and were not studied.
- **Nested Charts.** Child-repo legs (`childTreeOfID`, `nami/nami.go:543-556`) were not traced; the Chart puts nested-repo Charts out of scope.
