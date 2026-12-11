# Device stamp: where it would be written and where its refusal would be computed

Status: Research (input to the Spec of the Chart "A Bead Graph cloned and synced between Devices through a named Dolt remote, with a Device stamp that refuses claims on containers whose branch another Device cut", mc-wuaek.2)
Date: 2026-11-29
Bead: mc-wuaek.2.5

## Purpose

The Chart settled that a `device:<name>` label is set at a container's first
branch cut, and that every launch or dispatch of a bead whose work needs that
branch is refused locally on another Device. This doc lists, from the code, the
sites that cut a container branch, the sites that dispatch or launch a bead, the
kinds whose work needs the branch, the unclaimed mechanical paths that touch
one, how the Device name is read, and where the loop already holds dispatch for
the whole Workspace.

All paths are relative to `apps/mugicrew/`. Line numbers are at commit
`988e0754` (`git rev-parse --short HEAD`). No `device:` label exists in Go code
today: `grep -rnE '"device:|device:<' --include='*.go' .` prints nothing.

## 1. Sites that cut a container branch for the first time

Every cut ends in one argv, `git branch <name> <base>`
(`cutBranchArgs`, `git/git.go:1003`), reached through two functions only:
`git.CutBranch` for the cwd's repo (`git/git.go:1203-1211`) and
`Repo.CutBranch` for a child repo (`git/git.go:3327-3335`). Both are
branch-if-absent: an existing branch is a no-op returning `created=false`.
Effort branches are cut elsewhere (`git worktree add -b`, `git/git.go:360`,
`:3598`) and are not container cuts.

Seven call sites cut `chart/<id>` or `checkpoint/<id>`:

| # | Function | File:line of the cut | Branch | Base | Who runs it | Repo stamp today |
|---|---|---|---|---|---|---|
| 1 | `luffy.reconcileSignal` (`luffy/triage.go:599`) | `luffy/triage.go:666-672` | `chart/<id>` | mainline | the triage session's `mugicrew reconcile` (`luffy/triage.go:558-563`, `main.go:199`), under the Signal's claim (`luffy/triage.go:595-598`) | `stampCut` before the cut, nested only (`:667`) |
| 2 | `zoro.reconcileSpec` (`zoro/zoro.go:272`) | `zoro/zoro.go:328-333` | `checkpoint/<id>` | the Spec's landed base | the loop's Spec dispatch, `Zoro.Reconcile` (`zoro/zoro.go:132-135`) | `stampCut` before the cut, nested only (`:329`) |
| 3 | `zoro.Escalate` (`zoro/sweep.go:82`) | `zoro/sweep.go:136-143` | `chart/<new>` | mainline | `mugicrew pivot escalate` in a pivot session (`main.go:181`, `:1683`) | copied at create (`zoro/sweep.go:125`), plus `stampCut` (`:138`) |
| 4 | `nami.MintRenumber` (`nami/renumber.go:70`) | `nami/renumber.go:95` | `checkpoint/<cp>` (Renumber) | fetched Forge main | Nami's Chart land (`nami/nami.go:845`, `:1068-1080`) and Jinbe's land (`jinbe/jinbe.go:299`, `:631`, `:334-346`) | copied at create (`nami/renumber.go:90`); no `stampCut` |
| 5 | `jinbe.handOff` (`jinbe/jinbe.go:2150`) | `jinbe/jinbe.go:2191` | `checkpoint/<new>` (Rollback successor) | the revert commit, or main HEAD when fixing forward | the loop's Rollback dispatch (`jinbe/jinbe.go:1758`, `:1810`, `:1987`) | copied at create (`jinbe/jinbe.go:2180`); no `stampCut` |
| 6 | `remnant.Respin` (`remnant/respin.go:175`) | `remnant/respin.go:317` | `chart/<id>` or `checkpoint/<id>` (respin; kind chosen at `:196-199`) | mainline, or a replay seed commit | `mugicrew remnant` in a Remnant session (`remnant_verb.go:34`) | copied at create (`remnant/respin.go:272`); no `stampCut` |
| 7 | `bd.NewSurgery` (`bd/bd.go:271`) | `bd/bd.go:292` | `checkpoint/<cp>` (Surgery's fresh Checkpoint) | main HEAD | `mugicrew surgery new` (`main.go:2123`) and the TUI's Surgery form (`tui/graphforms.go:39`) | none: the create passes only `kind:checkpoint` (`bd/bd.go:280`) |

How the Repo stamp of ADR 0167 (one-workspace-many-repos…) is written:

- At the cut: `contexts.StampCut` (`contexts/contexts.go:156-169`) calls
  `addStamp`, a seam over `bd.StampRepo` (`contexts/contexts.go:147`,
  `bd/succession.go:453`), which is `core.AddLabels(id, "repo:"+dir)`. It has
  exactly two callers, each through a package var: `luffy/triage.go:957` and
  `zoro/zoro.go:177` (the second serves sites 2 and 3).
- At create: `bd.Successor.Repo` (`bd/succession.go:37`) becomes a
  `repo:<dir>` label in `spawnLabels` (`bd/succession.go:370-371`). Sites 3 to
  6 copy it from the predecessor this way.

`StampCut` returns before writing in three cases: the source already carries a
stamp or the branch already exists (`contexts/contexts.go:157`), the source's
context names no `repo =` dir (`:160-163`), or the target is already stamped
(`:165-167`). The `r.HasBranch(branch)` test at `:157` is the first-cut
detector. It runs before the cut on purpose, so a crash leaves no unstamped
branch (`contexts/contexts.go:151-153`).

**One seam does not cover them all.**

- `StampCut` covers sites 1 to 3 only, and writes nothing in a Workspace with
  no `repo =` context (`contexts/contexts.go:160-163`).
- The create-time copy covers sites 3 to 6, but the Chart settled that the
  Device stamp is not copied to successors, so that path does not apply.
- The only code all seven share is `git.CutBranch` / `Repo.CutBranch`, which
  take a branch name and a base and know no bead. Package `bd` imports `git`
  (`bd/bd.go:260`), so the cut cannot call back into `bd` to write a label.
- Site 7 does not go through `bd.Successor` at all.

A Device stamp therefore needs either a call at each of the seven sites, or a
new bead-aware cut function that all seven call. `contexts` already imports
both `bd` and `git` (`contexts/contexts.go:15-18`).

## 2. Sites that dispatch or launch a bead

### 2.1 The paths

| Path | Chain (file:line) | Claim |
|---|---|---|
| Loop tick | `Loop.tick` (`loop/loop.go:694`) → `candidates` (`:896`) → `Judge` (`loop/verdict.go:143`) → `selectDispatch` (`loop/loop.go:1481`) → `Loop.dispatch` (`:1024`) → `dispatch.Admit` (`:1030`) → `claimBead` (`:1037`) → `dispatch.Dispatch` (`dispatch/dispatch.go:282`) | `dispatch.Claim`, before the goroutine |
| TUI run-now (enter on an AFK row) | `actionKey` (`tui/actions.go:55`) → `runNow` (`:517`) → `runNowGo` (`:573`) → `claimRunNow` (`tui/actions_io.go:132`; `Judge` at `:169`, `Admit` at `:204`, claim at `:223`) → detached `mugicrew run` (`tui/actions_io.go:310-316`, `:322`) → `hostWork` (`run_verb.go:113`) → `dispatch.Dispatch` (`run_verb.go:161`) | `claimBead` in the TUI; the host adopts the hold |
| TUI HITL launch (enter or b) | `actionKey` (`tui/actions.go:53`, `:58`) → `launchAs` (`:104`; `launchWhy` at `:105`) → `launchNow` (`:171`) → `hitlClaim` (`:199`, which is `bd.Claim`, `tui/live.go:78`) → `startSession` (`:211`, which is `session.Start`, `tui/live.go:71`, `session/tmux.go:531`) | `hitlClaim`, except a Surgery and a resumed Errand, Discussion or Checkup (`tui/actions.go:196-197`) |
| TUI resume of an exited session | `launchAs` (`tui/actions.go:112-123`) → `resumeSession` | none: it reuses the kept worktree and claim |
| CLI Signal triage | `runSignalTriage` (`main.go:597`) → `runInteractive` (claim at `main.go:658`) | `bd.Claim` |
| Hand-run `mugicrew reconcile` | `main.go:199` | none (`jinbe/jinbe.go:59-62`, `luffy/triage.go:597-598`) |

Other callers reach the same two TUI functions: `launchAs` from
`tui/surgeryform.go:239`, `tui/sessions.go:110`, `tui/ideatab.go:942`,
`tui/discussion.go:85` and `tui/checkup.go:66`; `launchNow` from
`tui/graphforms.go:439`, `tui/discussion.go:132`, `tui/actions.go:164` and
`:332`; `runNow` from `tui/sessions.go:112` and `tui/defogtab.go:798`.

### 2.2 The two shared seams below the claim

- `route.Route` (`route/route.go:78`) is the pure per-kind decision of where a
  session runs. Its doc says both launch paths share it (`route/route.go:1-10`).
- `session.CutTree` (`session/session.go:59`) is "the one cut both launch paths
  share" (`session/session.go:54-58`). AFK reaches it from `worktreeRun`
  (`dispatch/dispatch.go:447`), HITL from `placeTree` (`session/session.go:47`).
  Every placement other than repo-root passes through it, and the container id
  is in hand there: parsed from `d.Branch` for a Detached step
  (`session/session.go:65`) and from `d.Container` for a Worktree
  (`session/session.go:95`).

`CutTree` reads the container bead only when a `repo =` is declared or the bead
is a Chart's own land (`session/session.go:63-71`, `:94-99`). In a no-context
Workspace it reads no bead, by ADR 0157's rule quoted at `session/session.go:60-61`.
A Device check there needs the container's labels, so it would add one bead
read per cut unless it is gated on the graph having a sync remote.

`CutTree` runs after the claim on both paths (`loop/loop.go:1037` then
`dispatch/dispatch.go:447`; `tui/actions.go:199` then `:211`). A refusal there
is a claim taken and released, not a refusal before the claim.

Above the claim, the AFK paths share `loop.Judge` (`loop/verdict.go:143`): the
loop calls it in `candidates` (`loop/loop.go:906`), run-now at press time
(`tui/actions_io.go:169`), and the TUI rows for their hints
(`tui/snapview.go:94-96`). Its causes are a closed list
(`loop/verdict.go:32-62`), and it "never writes" (`loop/verdict.go:140-142`).
HITL launches do not call `Judge`; their gate is `launchWhy` (§3).

### 2.3 Which kinds need the container's branch

"Needs" below means the routed tree is cut from the container's branch, or the
Go path or prompt reads or moves that branch. Route arms are in
`route/route.go:79-137`; registry rows in `registry/registry.go:41-72`.

| Kind | Mode, owner | Route arm | Needs the container's branch? | Evidence |
|---|---|---|---|---|
| Survey | HITL, nami | Worktree on `effort/<id>`, onto `chart/<parent>` (`route/route.go:114-131`) | yes | effort cut at the container tip (`session/session.go:54-56`) |
| Grilling | HITL, nami | same arm | yes | same |
| Research | AFK, nami | same arm | yes | same |
| Prototype | HITL, sanji | same arm, plus a side ref (`route/route.go:127-129`) | yes | same |
| Chart-conflict | AFK, nami | same arm; replace mode at the pinned Tip (`route/route.go:151-170`) | yes | same |
| Chart (not defogged) | AFK container, nami | Worktree on `effort/<chart>`, onto its own `chart/<id>` (`route/route.go:80-88`) | yes | same |
| Chart (defogged) | AFK container, nami | Detached at `chart/<id>` (`route/route.go:85-87`) | yes until landed; after the land the tree is cut at the landed sha on mainline (`session/session.go:72-86`) | `CutTree` |
| Spec | AFK, zoro | repo root (default arm, `route/route.go:133-136`) | no existing branch; it reads the landed base on mainline and makes the first cut of `checkpoint/<id>` (§1 site 2) | `zoro/zoro.go:328-333` |
| Build | AFK, franky | Worktree onto `checkpoint/<parent>` (`route/route.go:104-113`) | yes | effort cut at the container tip |
| Critique | AFK, franky | same arm | yes | same |
| Conflict | AFK, franky | same arm, replace mode | yes | same |
| Surgery | HITL, franky | same arm | yes; a fresh Surgery also makes the first cut (§1 site 7), one joining an existing Checkpoint does not (`bd/bd.go:1098`) | `route/route.go:104` |
| Review | AFK, usopp | repo root | yes: it pins the tip of `checkpoint/<parent>` | `usopp/usopp.go:117-118`, `:168-178` |
| Forge Review | AFK, usopp | repo root | yes: the prompt is given the container branch | `usopp/forgereview.go:120-121` |
| Approval | HITL, or AFK by `registry.ModeOf` (`registry/registry.go:122-131`), luffy | repo root | yes: the prompt diffs mainline against the branch and reads its tip | `luffy/prompts/approval_core.md:17-18`, `:30`; `luffy/prompts/approval_chart_core.md:8` |
| Checkpoint | AFK container, jinbe, Mechanical | Detached at `checkpoint/<id>` (`route/route.go:89-92`) | yes | `jinbe/jinbe.go:225-232` |
| Landing | AFK, jinbe, Mechanical | Detached at the parent container's branch (`route/route.go:93-103`) | yes: this is the land | `jinbe/jinbe.go:482-493` |
| MR Watch | AFK, jinbe, Mechanical | repo root | names the container branch for close-out | `jinbe/mrwatch.go:124`, `:240` |
| Rollback | AFK, jinbe, Mechanical | repo root | not the rolled-back container's branch; it reverts on mainline and makes the first cut of the successor (§1 site 5) | `jinbe/jinbe.go:1682-1716`, `:2191` |
| Remnant | HITL, zoro or nami (`registry/registry.go:89-94`) | repo root | yes, the stranded work: respin replays the stranded head and adopts old effort refs, then makes a first cut (§1 site 6) | `remnant/respin.go:241-258`, `:57`, `:64`, `:317` |
| Pivot | HITL, zoro | repo root | its verbs do: escalate cuts a fresh Chart (§1 site 3) and the sweep deletes the Checkpoint branch | `zoro/sweep.go:136-143`, `zoro/zoro.go:172`, `:422-426` |
| Signal | HITL, luffy | repo root | no existing branch; ACCEPT makes the first cut of `chart/<id>` (§1 site 1). The reroute leg reads in-flight `checkpoint/<id>` branches | `luffy/triage.go:666-672`; `locate/locate.go:130`, `:140`, `:186`, `:201` |
| Initiative | HITL container, luffy | repo root | no: "branchless, no land" | `route/route.go:134`, `registry/registry.go:71` |
| Errand | HITL, brook | repo root | no Go path names a container branch | `grep -nE 'BranchName\(|checkpointBranch\(|chartBranch|git\.Head\(' brook/*.go` prints nothing |
| Latch | AFK, brook, Mechanical | repo root | no | same grep |
| Discussion | HITL, robin, read-only | repo root | no | same grep over `robin/*.go` prints nothing |
| Checkup | HITL, chopper | repo root | no Go path in `chopper/checkup.go`; its session may run `mugicrew recover` (§4) | same grep over `chopper/*.go` prints nothing |

**Kinds that need no container branch:** Initiative, Errand, Latch, Discussion,
Checkup, and a Signal on its ACCEPT, fast-lane and Initiative legs. Spec and
Rollback need no *existing* container branch but cut a new one and read
mainline, so they fall under the first-cut stamp (§1) and the
main-behind-the-graph hold (§6), not under the refusal.

The repo-root arm is not a proxy for "needs no branch": Review, Forge Review,
Approval, MR Watch, Remnant and Pivot all route to the repo root
(`route/route.go:133-136`) and still read or move a container branch.

**Jinbe's mechanical steps.**

- Land: `reconcileLandingOnce` (`jinbe/jinbe.go:482`), under the Landing's
  claim. It already carries the Repo stamp guard: `legsFor` returns `ok=false`
  on drift and the caller acts on nothing (`jinbe/jinbe.go:1383-1388`).
- Revert: `reconcileRollbackOnce` (`jinbe/jinbe.go:1682`), with the same guard
  on the deciding bead (`jinbe/jinbe.go:1704-1709`).
- Integrate: `session.IntegrateIn` (`session/integrate.go:54`), which moves the
  container named by `route.Route` (`:55`, `:83-86`). It is covered in §4.

## 3. Where the launch why-line and preview are computed

- `graphData.launchWhy` (`tui/graphtab.go:56-70`) returns "" when enter may
  launch, attach or resume, else one line. Its arms in order: a write or launch
  in flight (`:58`), a session exists (`:60`, always allowed), closed (`:62`),
  a strandable claim (`:64`), not a HITL leaf (`:66`).
- `claimLine` (`tui/graphtab.go:74-79`) is the cross-actor line of ADR 0240
  (a-claim-held-elsewhere-refuses-launch…) §2 and §3. It is computed from
  `bd.ClaimedElsewhere(b.Assignee)` alone and writes nothing.
- `graphTab.launchPreview` (`tui/graphview.go:869-905`) is the drawer note. It
  calls `claimLine` for a strandable bead (`:881-883`) so "the preview agrees"
  with enter. It is static and runs no subprocess (`:866-868`).
- Callers of `launchWhy`: `launchAs` (`tui/actions.go:105`) and its confirm
  dialog re-check (`:160`), `enterVerb` (`tui/graphtab.go:107`), the b hint
  (`tui/graphtab.go:175`), `rowEnterWhy` (`tui/graphview.go:1210`, `:1226`),
  `tui/focus.go:563`, `:576`, and `tui/ideatab.go:862`. Callers of
  `launchPreview`: `tui/graphview.go:662` and `tui/ideatab.go:1045`.
- The AFK twin is `runNowWhy` (`tui/graphview.go:987-1004`), whose words come
  from `causeHint` over a `loop.Verdict` (`tui/causehint.go:63`).
- The x key uses the same line: `xLabel` offers nothing for another actor's
  claim (`tui/graphtab.go:134`) and `dropKey` answers with `claimLine`
  (`tui/actions.go:373-375`).

A local Device refusal fits beside the cross-actor one as a new arm in
`launchWhy` next to `:64`, with the same line shown by `launchPreview` next to
`:881`. Both functions take only the bead, and `graphData` can resolve the
parent from the loaded snapshot (`g.beadByID`, used at `tui/graphview.go:862`),
so the container's labels are reachable with no I/O. The AFK rows would get it
from a new `Cause` in `Judge`, which `runNowWhy` and the loop both already read.

`launchNow` holds the press-time refusals that come before the claim: the
legacy-task check (`tui/actions.go:174`) and the profile check (`:177-180`),
each returned as `refused: true`. A Device refusal at press time belongs with
them, before `hitlClaim` at `:199`.

## 4. Mechanical paths that touch a container branch with no claim of their own

| Path | File:line | What it does to a container branch | Claim held? |
|---|---|---|---|
| Tick: context scan | `pauseContexts` (`loop/loop.go:1230-1281`) | reads whether `<kind>/<id>` exists in the root repo (`:1255`, `rootHasBranch` at `:1295`) and writes or lifts `paused:context` | none |
| Tick: verdict reads | `liveView.Landed` (`loop/view.go:147-164`), `CheckpointTip` (`:169-190`), `Contains` (`:194-199`) | reads the land trailer on mainline, the `checkpoint/<id>` tip and ancestry | none |
| Tick: foreign-hold lift | `resume` (`loop/loop.go:1183-1201`) | reads who holds the effort's branch, lifts `paused:foreign-hold` | none |
| Tick: effort reap | `reapIntegrated` (`loop/loop.go:1530`, delete at `:1557`) | deletes `effort/<id>` of closed beads; not a container branch | none |
| Tick: hold clearing | `Loop.clearHolds` (`loop/loop.go:930-954`) → `jinbe.ClearHolds` (`jinbe/holds.go:297`, wired at `main.go:90`) | Jinbe's hold checks over the open list | none |
| Integrate backstop | `session.Backstop` (`session/backstop.go:67`) → `integrateIn` (`:81`) → `mugicrew integrate` | squashes `effort/<id>` onto the container, or replaces it | runs inside the effort: after an AFK effort under the dispatcher's claim (`dispatch/dispatch.go:492`), or at a HITL session's clean exit (`session/hitlrun.go:372`) |
| `mugicrew integrate` by hand or by an agent | `runIntegrate` (`main.go:2139-2197`) → `session.IntegrateIn` (`session/integrate.go:54`) | same move of the container | none taken by the verb; it reads the bead from the cwd's effort branch (`main.go:2145`, `:2163`) |
| Landed-container delete | `effort.deleteLanded` (`dispatch/dispatch.go:392-409`) | deletes the container's own branch once landed and closed | end of the land effort |
| Chart branch delete at session exit | `session/hitlrun.go:389-391` | deletes `chart/<id>` | end of the HITL session |
| `mugicrew recover` and x recover | `chopper.Recover` (`chopper/recover.go:271`); TUI `recoverRun` (`tui/actions.go:487-493`) | aborts a stopped rebase, drops the tree, unclaims (`chopper/recover.go:263-266`, `:341-346`) | none; it releases one |
| x drop | `session.Drop` (`session/tmux.go:714-738`) → `dropEmptyEffort` (`:746-758`) | removes the session's tree; deletes `effort/<id>` when nothing is ahead of the container (reads `CommitsAhead(d.Container, d.Branch)`, `:755`) | the session's, which it ends |
| Orphan drop | `session.DropOrphan` (`session/tmux.go:796`), from `onBusy` (`tui/actions.go:326`) and `dropKeptTree` (`tui/actions_io.go:236`) | frees the branch an orphaned worktree holds | none |
| Withdraw cleanup | `withdraw/cleanup.go:58`, delete at `:163` | deletes branches of the withdrawn set | none |
| Pivot sweep | `zoro/zoro.go:172`, `:422-426` | deletes `checkpoint/<id>` | the pivot session's |
| `mugicrew remnant`, `mugicrew rebase`, `mugicrew surgery new|end`, `mugicrew pivot …`, hand-run `mugicrew reconcile` | `main.go:221`, `:223`, `:175-177`, `:179-187`, `:199` | each cuts, moves or deletes a container branch (§1 sites 1, 3, 6, 7; `franky/franky.go:405-420` for surgery end) | the session's when run inside one; none when run from a human shell |

Precedents for a guard on these paths already exist for the Repo stamp:

- `chopper.drift` refuses a recover when the container's stamp disagrees with
  the live dir, reading the stamp off the parent for a leaf
  (`chopper/recover.go:389-403`, called at `:280`).
- `legsFor` refuses a land (`jinbe/jinbe.go:1383-1388`) and
  `reconcileRollbackOnce` a revert (`jinbe/jinbe.go:1704-1709`).
- The withdraw plan reads the same deciding bead (`withdraw/withdraw.go:716-719`).
- ADR 0167 (one-workspace-many-repos…) states that `integrate` refuses under an
  undeclared context and the backstop leaves `effort/<id>` intact.

A hand-run `mugicrew integrate` on the wrong Device is self-limiting in one
respect: it resolves the bead from the cwd's `effort/<id>` branch
(`main.go:2145`), which exists only on the Device that cut it. The container
branch it moves is still looked up by name (`session/integrate.go:55`, `:86`).

## 5. How the Device name is read

- `bd.readActor` asks bd once: `bd create --dry-run --json --title "actor
  probe" --type chore`, and takes `created_by` (`bd/succession.go:1511-1522`).
  The reason for that surface is at `bd/succession.go:1498-1510`.
- The result is cached for the process by `sync.OnceValues`
  (`bd/succession.go:1485-1487`). `bd.Actor()` returns the name and whether the
  read degraded to the bare-name fallback (`bd/succession.go:1493-1496`,
  `bareActor` at `:1526-1535`).
- `requireGraph` exports that value as `BEADS_ACTOR` for the whole process
  tree unless the shell set one (`main.go:383-386`), so the loop, its efforts
  and tmux sessions all see one actor (`main.go:351-355`).
- No function splits out the `@<device>` part. The only split today is inline
  in the doctor row: `strings.Cut(name, "@")` at `doctor.go:379`, which treats
  an actor with a non-empty user and device as carrying a Device. A bare actor
  is a warning there, never a refusal (`doctor.go:366-390`).
- `bd.ClaimedElsewhere` compares the whole actor string, not the Device part
  (`bd/succession.go:1546`).

The stamp's value is therefore the text after the first `@` of `bd.Actor()`.
Two cases need a rule in the Spec: a degraded read (`degraded == true`), where
the name is a guess, and a bare actor with no `@`. The Chart already settled
that the sync verb refuses on a bare actor for graphs with a sync remote.

## 6. Where the loop holds dispatch for the whole Workspace

| Hold | File:line | Shape |
|---|---|---|
| Legacy-task refusal | `Loop.Run` (`loop/loop.go:208-210`); also the loop verb (`main.go:957`) and the TUI before a launch or run (`tui/actions.go:174`, `:576`, `tui/live.go:105`) | the loop refuses to start; the TUI refuses each press with the error's text (`bd/legacytask.go:55-59`) |
| Claude limit hold | `Loop.tick` (`loop/loop.go:737-742`), state in `limitHeld` (`:491-504`) | in-tick filter: housekeeping has run, then candidates are cut down to Mechanical kinds; the state is reported as `looplock.Limited` with `ResetsAt` (`loop/loop.go:476`, `looplock/looplock.go:47-67`) and the TUI renders it (`tui/loop.go:337-338`) |
| Stop or restart drain | `Loop.tick` (`loop/loop.go:745-747`) | "claims nothing more" mid-tick |

The limit hold is the closest existing seam for the conflict hold and the
main-behind-the-graph hold: it sits after the tick's housekeeping and before
`selectDispatch`, it survives across ticks in `Loop` state, and it already has
a status-file state the TUI shows. It differs in one way that matters: it lets
Mechanical kinds through (`loop/loop.go:738-741`), and those are exactly the
land, revert and MR-watch steps (`registry/registry.go:54`, `:63-65`) that a
sync conflict or a stale main should also stop. A new hold needs its own
filter, not the limit hold's.

The limit hold does not reach the TUI's own dispatch: run-now and HITL launch
never read `limitHeld`. The only whole-Workspace refusal the TUI applies per
press is `refuseLegacy` (`tui/actions.go:174`, `:576`). A hold that must stop
launches as well needs a check there too.

The hourly backup shows where a recurring sync could run: `runBackups` is a
goroutine started in `Loop.Run` (`loop/loop.go:229`), pushing once at start and
then on a ticker, "independent of the tick and of dispatch"
(`loop/loop.go:160-181`).

**Checking a closed Landing's sha against local main.**

- The sha is in the graph: a landed Landing closes `landed: <sha>`
  (`bd.CloseLandings`, `bd/succession.go:1575-1584`; `jinbe/jinbe.go:639`,
  `:652`, `:1458`), and the same reason closes its Checkpoint
  (`jinbe/jinbe.go:321`, `bd/succession.go:241-246`). Existing readers parse it
  with `strings.TrimPrefix(…, "landed: ")` (`tui/defogtab.go:442-443`,
  `jinbe/mrwatch.go:243-245`, `remnant/remnant.go:382`).
- The cheap git reads exist: `Repo.HasCommit` is `git cat-file -e
  <sha>^{commit}` (`git/git.go:3475-3478`), and `Repo.Contains(tip, sha)` is
  `git merge-base --is-ancestor <sha> <tip>`, keeping a failed read apart from
  "no" (`git/git.go:3466-3472`). `git.IsAncestor` is the cwd form
  (`git/git.go:648-651`).
- A nested container's land is on the child repo's trunk, resolved by
  `contexts.RepoOf` (`contexts/contexts.go:44-47`) as `contexts.LandedBase`
  does (`:335-340`).
- No code today lists closed Landings for the tick: the tick reads ready,
  in-progress, paused and open beads only (`loop/loop.go:698-713`).

One `merge-base --is-ancestor` per landed sha is one git subprocess each. The
check only has to cover Landings closed since the last pass, since ancestry of
an older sha in main does not change while main only moves forward.

## Open questions / gaps

- Which shape the stamp write takes: a call at each of the seven cut sites, or
  one bead-aware cut function that replaces them. The code offers no existing
  seam (§1). Site 7 (`bd.NewSurgery`) lives in package `bd`, below `contexts`,
  so a `contexts`-level function cannot be called from it without moving the
  cut.
- Sites 4 to 6 cut with `git.CutBranch` on the cwd's repo even for a container
  that copied a `repo:` stamp (`nami/nami.go:662`, `remnant/respin.go:59`). Not
  checked here whether those paths ever run for a nested container; Nami skips
  the renumber for one (`nami/nami.go:844`).
- Whether the refusal for a leaf is read off its parent container at every
  site. `chopper.drift` does that for the Repo stamp (`chopper/recover.go:390-394`),
  but `Judge` and `launchWhy` today read only the bead's own labels plus the
  inherited-pause walk (`loop/verdict.go:161-169`, `tui/graphtab.go:56-70`).
- An Approval, Review, Forge Review, MR Watch, Remnant or Pivot routes to the
  repo root, so a check placed only in `session.CutTree` misses them (§2.3).
  The refusal needs a per-kind rule that is not `route.Route`'s placement. No
  such table exists in the code.
- Whether a Signal's reroute leg, which reads other containers' `checkpoint/<id>`
  branches (`locate/locate.go:186-201`), should refuse or skip a container
  another Device cut. `locate/locate.go:201` already skips a Checkpoint whose
  branch is absent locally.
- What the stamp's value is on a degraded actor read (`bd/succession.go:1521`).
- Whether a hand-run `mugicrew reconcile`, `remnant`, `rebase` or `surgery`
  from a human shell is guarded. Each holds no claim and ADR 0423 (cited at
  `jinbe/jinbe.go:59-62`) keeps hand-run verbs outside the claim contract.
- Jinbe's `ClearHolds` step (`jinbe/holds.go:297`) was located but not read
  through; which container branches its checks touch is not established here.
- The cost of the main-behind-the-graph check per tick was not measured, and
  no existing query returns "Landings closed since X".
