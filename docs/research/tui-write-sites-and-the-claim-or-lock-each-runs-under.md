# tui write sites: the claim each runs under, and which are a single call or a read-then-write

Status: Research (input to the grilling "What write class does each tui read-then-write site take?" and the Spec of Chart "tui reaches bd only through bd.Core, each keypress write naming its write class, its tests seeding a bdtest graph", mc-5bg93.26)
Date: 2026-11-29
Bead: mc-5bg93.26.3

## Purpose

This doc is the per-site write table for the tui package, in the shape
`docs/research/jinbe-spawn-sites-and-the-claims-that-serialize-them.md` (Workspace root)
used for jinbe. For every bd write tui makes through one of its bd re-export vars it
records:

- the claim the TUI holds on the written bead at that moment;
- whether the write is one store call in ADR 0070 (mugicrew-one-bd-write-rule) §1's
  commutative class, a CAS-guarded call, a single insert, or a read-then-write (from the
  helper's body, not its name);
- for a read-then-write, who else writes the same bead, field or guard, and under what;
- the write class the facts suggest. It rules nothing: the grilling does that.

Method: I read the code at this effort branch's tip (`e9110779`). All paths below are
relative to `apps/mugicrew/`. I ran nothing against bd and ran no test. The greps that
built the site list are quoted in §2.

## 1. The rule, the classes, and what tui holds

- ADR 0070 §1 sorts every bd mutation into three classes: a single store call that
  commutes or is idempotent ("`--add-label`, label remove, `dep add`, `close`"); a
  CAS-guarded single call ("`--if-status`/`--claim`, a `bd batch` publish, `bd create
  --graph`"); and a read-then-write that names its serializer. "A site with none is a
  defect."
- ADR 0380 (mugicrew-the-bd-core-types-its-write-class…) §1 types the class into the
  core's signatures. In `bd.Core`, `AddEdge`, `RemoveEdge`, `AddLabels`, `RemoveLabel`
  and `Close` take no class; `Claim` and `Unclaim` take their CAS guard; `SetField` takes
  a `Serializer` (`bd/core.go:24-48`). `Create` takes none, or the Serializer of its
  read-then-create in `CreateSpec.Serializer` (ADR 0413
  (mugicrew-create-is-a-single-insert-or-a-read-then-create…) §1; `bd/core.go:105-119`).
- The fake refuses a `SetField` with a nil Serializer, a `ClaimSer` whose bead is not
  `in_progress` and assigned to the fake's Actor, or a lock or hold token that is no
  longer live (`bd/bdtest/bdtest.go:864-887`). The real cli ignores the Serializer
  (`bd/core.go:433-436`).
- ADR 0423 (mugicrew-hand-run-verbs-and-the-initiative-ref-race…) names what sits outside
  the contract: §1 a verb a human runs from their own shell; §2 luffy's `refClash`
  check-then-create in `SeedInitiative`. §3 says a Launch invoker "is not a shell verb",
  and "launches a session the way the TUI does".
- ADR 0430 (mugicrew-jinbe-s-multi-writer-bodies-take-the-land-lock…) §1 and ADR 0429
  (mugicrew-a-guard-or-body-two-held-claims-write-takes-the-land-lock) §1 put a
  multi-writer body, and a guard two held claims write, under the land lock, taken "only
  after `lg.land` and the other git operations have returned, never around them, so it
  never nests".
- **The land lock is not reentrant.** `git.withLandLock` opens its own fd per call and
  polls `LOCK_EX|LOCK_NB` for `landLockTimeout` (60s): "Never nest it: each call opens
  its own fd, so a nested call waits on its own caller until the timeout"
  (`git/git.go:182-223`). `bd.WithLandLock` wraps it (`bd/core.go:183-189`).
- **The TUI's edit is already named last-write-wins twice.** ADR 0070 §2: "A human's TUI
  edit stays last-write-wins, and the human sees the result" (of the Chart body).
  `bd/chart.go:16-17`, on `EditChartBody`: "A human's TUI edit takes no lock and stays
  last-write-wins."
- **What tui holds.** The only bd claims tui itself takes are:
  - the HITL launch's `hitlClaim = bd.Claim` (`tui/live.go:78`; `tui/actions.go:199`);
  - run-now's `claimBead = dispatch.Claim` (`tui/live.go:85`; `tui/actions_io.go:223`),
    which is `liveness.Acquire` then `bd.Claim` (`dispatch/dispatch.go:604-614`);
  - a Surgery's filing claim, inside `bd.NewSurgery`/`bd.NewSurgeryOn`
    (`bd/bd.go:299,1128`).

  No non-test tui file names a Serializer or the land lock: a grep for
  `Serializer|UnderClaim|UnderHold|WithLandLock` over non-test `tui/*.go` finds nothing
  (the land lock's holders, by `grep -rn 'WithLandLock\|withLandLock'`, are `git`, `bd`,
  `nami` and `jinbe` only).
- **The per-key in-flight guard is process-local.** `startWrite` refuses a second write
  on a key already in `m.pending` (`tui/live.go:1141-1152`); `startAct` is `startWrite`
  plus Recents (`:1166-1172`). It is a field of one TUI's Model. It excludes a second
  keypress in the same TUI, not the loop, a session or another TUI.

## 2. The site list, and how it was built

`grep -nE '= bd\.[A-Z]\w*$'` over non-test `tui/*.go` (plus the commented
`listSubtree` line) finds 41 bd re-export vars in 12 files, the Chart's count. Twenty of
them write, or guard a write:

| Var | Bound to | Defined |
|---|---|---|
| `hitlClaim`, `hitlUnclaim` | `bd.Claim`, `bd.Unclaim` | `tui/live.go:78-79` |
| `pauseBead`, `unpauseBead` | `bd.Pause`, `bd.Unpause` | `tui/live.go:66-67` |
| `holdForeign` | `bd.HoldForeign` | `tui/live.go:91` |
| `newSignal`, `newInitiative`, `initiativesByRef` (the guard read), `newSurgery`, `newSurgeryOn`, `updateBead`, `closeBead`, `adoptChain`, `releaseChain`, `addBlocker`, `removeBlocker` | `bd.NewSignal`, `bd.NewInitiative`, `bd.InitiativesByRef`, `bd.NewSurgery`, `bd.NewSurgeryOn`, `bd.Update`, `bd.Close`, `bd.AdoptChain`, `bd.ReleaseChain`, `bd.AddBlocker`, `bd.RemoveBlocker` | `tui/graphforms.go:36-46` |
| `newRollback` | `bd.NewRollback` | `tui/history.go:38` |
| `openCheckupOn` (the guard read), `newCheckup` | `bd.OpenCheckupOn`, `bd.NewCheckup` | `tui/checkup.go:19-20` |
| `newDiscussion` | `bd.NewDiscussion` | `tui/discussion.go:27` |
| `newRetrospective` | `bd.NewRetrospective` | `tui/retro.go:19` |

A grep for each var's use in non-test `tui/*.go` gives the 30 rows of §3-§6, some of them two call sites (the
Chart counted "about 23"; the difference is the run-now sites, the Checkup closer's
inner writes, the Discussion create and the dead `bdUpdate`). No non-test tui file calls
a bd write function directly: the 78 direct `bd.X(` calls are all reads or pure
functions (`bd.PausedBy`, `bd.Render`, `bd.StateOf`, `bd.Show` and so on, by
`grep -oE '\bbd\.[A-Z]\w*\('`). tui also reaches bd writes through other packages'
seams (§7).

Columns in §3-§6: **Claim** is the claim the TUI's actor holds on the written bead when
the write runs. **Helper body** is what the bound bd function does. **Reaches** says
whether the helper goes through `bd.Core` (`core.…`) or the raw CLI (`run(…)`), which is
sealed under `bdtest.New` (`bd/core.go:209-220`; ADR 0380 §5).

## 3. Claims and their releases (CAS-guarded single calls)

| # | Site | Claim | Helper body | Class |
|---|---|---|---|---|
| 1 | `tui/actions.go:199` `hitlClaim(b.ID)` in `launchNow` | none before; this call takes it. Skipped for a Surgery ("A Surgery's filing already claimed it") and for an `in_progress` Errand, Discussion or Checkup being resumed (`:193-197`). | `core.Claim(id, "open")` (`bd/succession.go:1443`) = one `bd update --if-status open --status in_progress --assignee <actor>` (`bd/core.go:391-394`) | CAS-guarded claim. The gate before it (`launchWhy` at `:160`, `refuseLegacy`, `launchCtx`) is a refusal read; the CAS decides. |
| 2 | `tui/actions.go:213` `hitlUnclaim(b.ID)` after a failed `startSession` | the claim site 1 just took | `core.Unclaim(id, Mine())` (`bd/succession.go:1556`) = one `bd unclaim --if-assignee <actor>` (`bd/core.go:396-399`) | CAS-guarded release. Runs after `startSession`, which is a git and tmux operation (§8). |
| 3 | `tui/actions_io.go:85` `hitlUnclaim(id)` in `dropRun`, when the snapshot bead is `in_progress` and not a Surgery | the launch's claim, if this actor took it; the `Mine()` guard refuses otherwise | as site 2 | CAS-guarded release. Runs after `dropSession` (`:67`), a session seam. |
| 4 | `tui/actions_io.go:223` `claimBead(b)` in `claimRunNow` | none before; this takes the liveness hold, then the claim | `dispatch.Claim`: `liveness.Acquire`, then `bd.Claim` (`dispatch/dispatch.go:604-614`) | CAS-guarded claim. The pool count before it is the accepted check-then-claim of ADR 0070 §4 (the comment at `tui/actions_io.go:190-197` cites it). |
| 5 | `tui/actions_io.go:346` `hitlUnclaim(r.Bead.ID)` in `spawnRunHost`, on a failed host start | the run-now claim and its hold (`r.Hold` is released after, `:349`) | as site 2 | CAS-guarded release |

## 4. Single commutative or idempotent calls

| # | Site | Claim | Helper body | Class |
|---|---|---|---|---|
| 6 | `tui/actions.go:635` `write(id, bd.PausedManual)` in `togglePause`, `write` being `pauseBead` (`:609`) | none | `core.AddLabels(id, "paused:manual")` (`bd/bd.go:882`) = one `bd update --add-label` (`bd/core.go:377-384`) | commutes (ADR 0070 §1, §3). The add-or-lift choice reads the press-time snapshot (`:610`); a stale one makes the call a no-op add. |
| 7 | the same line, `write` being `unpauseBead` (`:611`) | none | one `bd label remove <id> paused:manual` (`bd/bd.go:987-990`) | commutes (label remove). Reaches the raw CLI, not `core.RemoveLabel`. Other `paused:manual` writer: `dispatch.Abort`'s add (`dispatch/dispatch.go:200`). |
| 8 | `tui/actions_io.go:204` `dispatch.Admit(ctx, b, pauseBead)` in `claimRunNow` | none (before the claim at `:223`) | `pause(b.ID, bd.PausedProfile)` when the profile is unrunnable (`dispatch/dispatch.go:712-725`) = one label add | commutes. The loop passes the same gate (`loop/loop.go:1291`). |
| 9 | `tui/actions_io.go:211` `unpauseBead(b.ID, bd.PausedProfile)` | none | one label remove. The decision reads `b.Labels` copied from this press's `readyFrontier` (`:141,154-156`) and Admit's verdict. | commutes. A decide-then-remove whose write is a single label remove; the loop's `resumeProfiles` does the same (`loop/loop.go:1207-1215`). |
| 10 | `tui/actions_io.go:77` `closeBead(id, "dropped")` in `dropRun`, a Discussion | the launch's claim if the Discussion was claimed; none if a failed start released it | `core.Close([]string{id}, reason, false)` (`bd/succession.go:1212`) = one `bd close` (`bd/core.go:401-411`) | commutes (close). Runs whatever the bead's status. |
| 11 | `tui/discussion.go:147,157` `closeBead(b.ID, "dropped")` in `discussionDrop`, a session-less Discussion | as site 10 | as site 10, after `dropDrafts(b)` (`:155`, a session seam, §7) | commutes (close) |
| 12 | `tui/graphforms.go:454` `closeBead(b.ID, reason)` in `reject` | none: `rejectable` requires an open, unclaimed Signal (`:67-71`), re-checked on the current snapshot (`:447-450`) | as site 10 | commutes (close). It is a check-then-close: a launch that claims the Signal between the snapshot and the close is closed under its session. Same shape as `ClearHolds`, which ADR 0430's Consequences place inside the contract as a close. |
| 13 | `tui/graphforms.go:341` `addBlocker(d.id, picked)` | none on either bead | one `bd dep add <blocked> <blocker> -t blocks` (`bd/succession.go:1215-1218`) | commutes (`dep add`, ADR 0070 §1). Reaches the raw CLI, not `core.AddEdge`. The picker's `pinned` checks are snapshot reads (`:332-338`). Another `blocks`-edge writer on the same pair shape: `rebase.Request` through `bd.Blocks` (`rebase/rebase.go:82,203`). |
| 14 | `tui/graphforms.go:364` `removeBlocker(d.id, picked)` | none | one `bd dep remove <blocked> <blocker>` (`bd/succession.go:1221-1224`) | a single store call. **`dep remove` is not in ADR 0070 §1's list**, and ADR 0380 §1's list of class-less calls names `AddLabels`, `RemoveLabel`, `Close`; but `Core.RemoveEdge` takes no Serializer (`bd/core.go:32`). See Open questions. Reaches the raw CLI. |

## 5. Creates

| # | Site | Claim | Helper body | Class |
|---|---|---|---|---|
| 15 | `tui/signalform.go:85` `newSignal(t, d)`, run from `createSignal` (`:339`) | none; the bead does not exist yet | one `bd create` (`bd/bd.go:143-145`), no read | single insert. Raw CLI. Other caller: `main.go:1825`. |
| 16 | `tui/discussion.go:119` `newDiscussion(title, …)` | none | one `bd create` (`bd/bd.go:175-177`), no read | single insert. Raw CLI. Runs in a bare `tea.Cmd`, outside `startWrite`'s guard (`:115-121`). |
| 17 | `tui/retro.go:70` `newRetrospective(target, spine)` | none on the new bead or the target | one `bd create --deps related:<target>` (`bd/bd.go:234-237,206-216`) | single insert. The "spine is closed" read ran earlier, in a separate Cmd (`:45-46`), and guards eligibility, not duplication: nothing reads for an existing Retrospective. Raw CLI. |
| 18 | `tui/history.go:430` `newRollback(title, body, target)` | none | optional `showBead(msg.id)` for the stamp (`:426-427`), then one `bd create --deps related:<target>` (`bd/bd.go:199-216`) | **read-then-create over a snapshot guard.** The only "no open Rollback of this land" check is `refusal(r, true)` on the History tab's rows (`:409-416`), whose `rollback pending` badge is derived from the loaded snapshot (`:71,138,231-232`). The helper itself reads no guard. Other writer of the guard: another TUI (no other non-test caller of `bd.NewRollback`). Raw CLI. |
| 19 | `tui/signalform.go:113-121` `initiativesByRef(ref)` then `newInitiative(t, desc, ref)` | none | `core.List(Query{ExternalRef, All})` (`bd/bd.go:323-335`), then one `bd create` (`bd/bd.go:182-188`) | **read-then-create.** Its own comment: "ponytail: check-then-create, no lock for the accepted race" (`:112`). The guard (Initiatives carrying the ref, any status) is also written by luffy's `refClash` then seed (`luffy/triage.go:843-844,915-916`), under a Signal's claim, which ADR 0423 §2 accepts as a race. ADR 0423 §2's text names luffy's site, not this one. Without a ref it is a single insert. Create is raw CLI. |
| 20 | `tui/checkup.go:49` `chopper.FileCheckup({… OpenOn: openCheckupOn, New: newCheckup, Fence: pauseBead}, target, problem)` | none on the target or the Checkup | `Refusal(target)`, then `OpenOn(target.ID)` (an `OpenSet` scan for an open Checkup related to the target, `bd/bd.go:241-257`), then `New` only when none is found (one `bd create --deps related:`, `bd/bd.go:220-226`), then `Fence` (one label add of `paused:checkup`) (`chopper/checkup.go:100-118`) | **read-then-create** on the guard "at most one open Checkup per target" (`bd/bd.go:239-240`, citing ADR 0272 §2), then a commutative label add. Other writer of the guard: `mugicrew checkup <bead>`, which runs the same `FileCheckup` and then launches the session (`checkup_verb.go:27-34,124-134`), holding no claim. Runs in a bare `tea.Cmd` (`tui/checkup.go:41`): `refusePending` is checked only when the dialog opens (`:35`). Create is raw CLI. |
| 21 | `tui/graphforms.go:422` `newSurgery(title, "", ini, required)` | none before; ends holding the Surgery's claim | (a) `requireOpenInitiative`: a `ListAll` read (`bd/bd.go:276`; `bd/initiative.go:67-81`); (b) `bd create` of the Checkpoint, `--parent <initiative>` when given (`bd/bd.go:280-284`); (c) `git.Head(git.Mainline())` and `cutBranch` (`:288,292`); (d) `SpawnChild(cp, Surgery)` = `core.Create` (`:295`; `bd/succession.go:1067-1073`); (e) `Claim(sg)` (`:299`) | **multi-step with a git operation in the middle.** (a)→(b) is a read-then-create on "the Initiative is open"; (b) and (d) are inserts on beads nobody else knows yet; (e) is a CAS on a bead born open one call earlier. Not atomic: "On a mid-sequence failure the ids already created come back too" (`bd/bd.go:268-269`). Other caller: `mugicrew surgery new` (`main.go:2123`). Other writers of the Initiative's open state: its closers (the `withdraw.Cancel` verb, §7). |
| 22 | `tui/graphforms.go:425` `newSurgeryOn(join, title, "")` | none on the joined Checkpoint; ends holding the Surgery's claim | `Show(cp)`, `childBeads(cp)`, `OpenPivots(cp)`, `JoinVerdict` (`bd/bd.go:1103-1123`), then `SpawnChild` (`core.Create`, `:1124`), then `Claim(sg)` (`:1128`) | **read-then-create** on the Checkpoint's children. The guard refuses on an open Landing, an open pivot gate, an open Conflict, a based-and-tipped Critique, an open Surgery, or a closed Checkpoint (`bd/bd.go:1065-1097`). Other writers of that guard: jinbe's Landing, Conflict and Critique spawns under the Checkpoint's or a Landing's claim (the jinbe doc §3-§4), pivot raises, another TUI, and the CLI's `newSurgeryOn` (`main.go:2096-2097`). The Checkpoint is unclaimed by the TUI. No git operation. |

## 6. Whole-field writes and chain moves (read-then-writes)

| # | Site | Claim | Helper body | Who else writes it | Class |
|---|---|---|---|---|---|
| 23 | `tui/actions.go:670` `updateBead(id, {"--priority", p})` in `bumpPriority` | none | one `bd update <id> --priority N` (`bd/bd.go:1012-1023`). `p` is the **snapshot's** `b.Priority + d` (`:662`), so the write is an absolute value computed from a read. | another TUI's bump or edit; site 28; a triage session's agent, whose prompt runs `bd update … --priority` on the Chart, Spec or Initiative it made (`luffy/prompts/triage.md:74,101,124`), under the Signal's claim. No Go code outside tui writes priority after birth (`bd/core.go:97-101`: `Priority` "has no production caller"). | **read-then-write, whole field, no serializer.** Reaches the raw CLI with raw argv; `SetField(id, Priority, …, s)` exists on the core but would need a Serializer (`bd/core.go:46,433-436`). |
| 24 | `tui/signalform.go:341` `updateBead(id, {"--priority", v.prio})` in `createSignal`, after the create returned `id` | none | one `bd update --priority` on the bead this Cmd created one call earlier | in principle anyone who has seen the new bead; in practice it is seconds old | whole-field write with no read behind it (the value is the form's). Two calls, not one insert: "filed … but its priority was not set" is a reachable state (`:342-345`). `CreateSpec.Priority` sets it at birth (`bd/core.go:117`). |
| 25 | `tui/signalform.go:368-395` `showBead(id)` then `updateBead(id, args)` in `editSignal` | none. `e` is bound on every selected bead (`tui/graphforms.go:173-175,271-272`), so the edited bead may be claimed by someone else. | re-read, refuse if closed, compare each changed field's current value with the form's snapshot ("title changed elsewhere", `:376-393`), then one `bd update` carrying any of `--title`, `--priority`, `--description` | every body writer of the bead's kind: jinbe's land-locked bodies (`jinbe/shared.go:32-42`), `EditChartBody` and `mugicrew chart append` under the land lock (`bd/chart.go:20-38`), nami's `EditBodyUnder(…, land)` (`nami/nami.go:1358-1359`), claim-serialized bodies (`zoro/dismiss.go:126`, `usopp/usopp.go:123`, `luffy/reapproval.go:113`, `jinbe/jinbe.go:1954`), `AppendLines` on a Remnant (`bd/remnant.go:64-65`), the backstop's `setDescription` (`session/backstop.go:434`), and any agent session's own `bd update` | **read-then-write, whole fields, optimistic compare, no serializer.** The compare narrows the window; it is not a CAS. ADR 0070 §2 and `bd/chart.go:16-17` already call the TUI's edit last-write-wins (§1). |
| 26 | `tui/graphforms.go:475` `adoptChain(d.id, ini)` | none on the head or the Initiative | `ListAll`, four refusals (closed head, Initiative head, member of a non-Initiative container, target not an open Initiative), then one `bd update <head> --parent <initiative>` (`bd/initiative.go:35-63`) | the `mugicrew initiative adopt|release` verbs through the same helpers (`main.go:2267-2268`); `withdraw`'s `releaseChain` (`withdraw/withdraw.go:196`), under its fence of liveness holds and CAS claims (`withdraw/withdraw.go:370-372,538-545`); another TUI; whoever closes the head or the Initiative between the read and the write | **read-then-write, whole field (parent), a snapshot-wide read as its guard, no serializer.** Raw CLI; `SetField(id, ParentField, …, s)` exists (`bd/core.go:95`). |
| 27 | `tui/graphforms.go:257` `releaseChain(id)` | none | `ListAll`, refusals (closed head, not an Initiative's member, Require Initiatives), then one `bd update <head> --parent ""` (`bd/initiative.go:86-107`) | as site 26 | as site 26. The TUI's own pre-check is on its snapshot (`:251-254`). |
| 28 | `tui/actions_io.go:174` `holdForeign(b, v.Foreign)` in `claimRunNow` | **none**: it runs before `claimBead` (`:223`), and on the path where the verdict is not runnable (`:179-181`) no claim is ever taken | `bd.HoldForeign` → `SpawnBlockingErrandIfAbsent` → `SpawnBlockingErrandUnder(…, nil)`: read the container's open Errand blockers for one whose body carries `Foreign: <sha>` (`bd/succession.go:961-969`), `errandPlacement` (`:970`), then one `core.Create` with an incoming `blocks` Dep (`:975-984`), then a `related` edge to a prior closed hold (`:990-993`) (`bd/bd.go:1139-1144`) | the loop tick, with no claim and a nil Serializer (`loop/loop.go:911,1002-1008`); nami under `UnderClaim(chart.ID)` (`nami/nami.go:803`); jinbe under `UnderClaim(cp.ID)` or `UnderClaim(l.ID)` (`jinbe/jinbe.go:228,515,716`); another TUI's run-now | **read-then-create under no claim.** Its guard has writers under three different serializers and two under none. On the core already (`core.Create`), so only the Serializer is missing. Git reads precede it (the `Judge` view, `:168-169`); none follows inside it. |
| 29 | `tui/actions_io.go:81` and `tui/discussion.go:149` → `closeCheckup(b)` → `chopper.CloseCheckup({Close: closeBead, OpenOn: openCheckupOn, Unpause: unpauseBead}, b, "dropped")` (`tui/checkup.go:72-78`) | the launch's claim on the Checkup if it was launched; none on the related targets | `Close(ck)`, then for each related target: `OpenOn(t)`, and if no other open Checkup holds it, `Unpause(t, "checkup")` (`chopper/checkup.go:152-167`) | `mugicrew checkup close`, which Chopper's session runs, through the same closer (`checkup_verb.go:72-75,117`); `FileCheckup`'s fence add from the TUI or the verb (site 20); chopper's recover, which lists `paused:checkup` as liftable (`chopper/recover.go:236`) | the close commutes. The lift is a **read-then-write whose write is a single label remove**: a Checkup filed and fenced on the same target between `OpenOn` and `Unpause` loses its fence. |
| 30 | `tui/graphforms.go:486` `updateBead(d.id, args)` in `bdUpdate` | — | — | — | **dead code.** `grep -rn 'bdUpdate\b' tui/` finds only its comment and definition (`:483-484`), tests included. |

## 7. bd writes tui reaches through other packages' seams

These are not bd re-export vars, so the Chart's "re-export vars are deleted" does not
reach them, and its Out-of-scope keeps "git, Forge/MR and session seams" as vars. They
are listed so the table is not read as tui's whole write surface. I did not trace their
bodies site by site.

| Seam var | Bound to | Fired from | Known bd write, if read |
|---|---|---|---|
| `startSession`, `resumeSession` | `session.Start`, `session.Resume` (`session/tmux.go:531,609`) | `tui/actions.go:211,122` | not traced |
| `dropSession`, `dropDrafts`, `dropOrphan`, `finishSession` | `session.Drop`, `session.DropDrafts`, `session.DropOrphan`, `session.Finish` (`session/tmux.go:714,661,796,680`) | `tui/actions_io.go:67,270`; `tui/discussion.go:155`; `tui/actions.go:326,414` | `Finish` writes only a tmux option (`session/tmux.go:680-691`); the rest not traced |
| `abortEffort` | `dispatch.Abort` | `tui/actions.go:366` | `bd.Pause(id, bd.PausedManual)`, one label add, after a status read (`dispatch/dispatch.go:192-202`, `Abort`) |
| `recoverBead` | `chopper.Recover` (`chopper/recover.go:271`) | `tui/actions.go:490` | not traced; its seams include `bd.Pause`/`bd.Unpause` (`chopper/recover.go:536-537`) |
| `requestRebase` | `rebase.Request(rebase.Real, id)` (`tui/graphforms.go:47`; `rebase/rebase.go:99`) | `tui/graphforms.go:504` | not traced; its seams include `bd.Blocks` and `bd.Unpause` (`rebase/rebase.go:82-83`) |
| `runRemnantDrop` | `remnant.Drop(remnant.Real, id)` (`tui/remnantrow.go:28-29`; `remnant/remnant.go:261`) | `tui/remnantrow.go:181` | not traced |
| `runWithdraw`, `runCancel` | `withdraw.Withdraw`, `withdraw.Cancel` (`tui/xdialog.go:89-91,105-112`; `tui/canceldialog.go:40-42`) | `tui/xdialog.go:228`; `tui/canceldialog.go:287` | not traced; the verb takes its own fence of liveness holds and CAS claims (`withdraw/withdraw.go:370-372,538-545`) |
| `intakeJira` | `jira.Intake` (`tui/newmenu.go:24`; `jira/intake.go:42`) | `tui/newmenu.go:93` | not traced |

## 8. The land lock at these sites: nesting, and git operations nearby

No tui site takes the land lock today (§1). If the grilling gives a site the land lock,
these are the facts about what it would wrap:

- **No site of §3-§6 runs inside a land lock already held.** Each runs in a `tea.Cmd`
  closure started by `startWrite`, `startAct`, `startLaunch` or a bare Cmd, and none of
  those callers holds the lock. So no site would nest by being *called* under it.
- **Sites that would wrap a git operation if the lock went around the whole helper:**
  - site 21, `bd.NewSurgery`: `git.Head` and `cutBranch` sit between its two creates
    (`bd/bd.go:288,292`). `git.CutBranch` takes no land lock itself
    (`git/git.go:1203-1211`), so it would not deadlock, but the lock would be held
    around a git write, against ADR 0429 §1's "never around them".
  - site 25's neighbours in jinbe and `EditChartBody` take the lock per body write
    (`bd/chart.go:27`), so a land-locked TUI edit would be lock → `Show` → compare →
    `update`, with no git inside.
- **Sites next to a git operation, but not around one:**
  - sites 1-3: the claim precedes `startSession` and the releases follow `startSession`
    or `dropSession`, which cut or remove worktrees. The bd calls are separate
    statements (`tui/actions.go:199,211,213`; `tui/actions_io.go:67,85`).
  - site 28: `holdForeign` follows the verdict's git reads and precedes `dropKeptTree`
    (`tui/actions_io.go:168-174,219`); nothing in `bd.HoldForeign` calls git.
  - site 4: `dropKeptTree` (a worktree drop) runs immediately before `claimBead`
    (`tui/actions_io.go:219-223`).
- **Helpers that take the land lock inside themselves** (so a caller already holding it
  would deadlock for 60s): `bd.EditChartBody` (`bd/chart.go:27,89`), `bd.AppendLines`
  (`bd/remnant.go:65`), `bd.SpawnOffshootSignalLocked` (`bd/pivot.go:323`), and git's
  `FetchMainline`, `LandLineage`, `Reapply`, `casLocked` and `AnchorIfAbsent`
  (`git/git.go:1383,1389,2011,2076,2435,2791,3216`). None of §3-§6's helpers calls any
  of them. The §7 seams were not traced for this.

## 9. Summary: the class the facts suggest

"Suggests" restates the facts above against the four classes the Chart names. It is not
a ruling.

| Sites | What the facts suggest |
|---|---|
| 1, 4 (claims); 2, 3, 5 (releases) | CAS-guarded single calls: inside ADR 0070 §1 as they stand. |
| 6, 7, 8, 9 (pause labels); 10, 11, 12 (closes); 13 (`dep add`) | commute under ADR 0070 §1. Sites 9 and 12 decide from a read, as `ClearHolds` does (ADR 0430 Consequences). |
| 14 (`dep remove`) | a single call the core types as class-less; ADR 0070 §1 does not list it. |
| 15, 16, 17 (Signal, Discussion, Retrospective) | single inserts, no guard read. |
| 24 (priority after create) | no race worth a serializer; `CreateSpec.Priority` would make it one insert. |
| 30 | dead code; nothing to class. |
| 18 (Rollback), 19 (Initiative with a ref), 20 (Checkup), 22 (Surgery on a join) | read-then-creates under no claim. Candidates: a claim on the guarded bead (the land's Checkpoint, the target, the joined Checkpoint), the land lock, or ADR 0423-style documentation. Site 19 already matches ADR 0423 §2's accepted race in shape, and its comment says so. |
| 21 (Surgery on a fresh Checkpoint) | read-then-create on the Initiative's open state, with git between its creates: the land lock would wrap git here. |
| 23 (priority bump), 25 (edit form), 26, 27 (adopt, release) | whole-field read-then-writes under no claim. ADR 0070 §2 already calls the TUI edit last-write-wins for the Chart body; nothing says so for priority or parent. |
| 28 (run-now's foreign hold) | read-then-create under no claim, on a guard that nami and jinbe write under held claims and the loop writes under none: the shape ADR 0429 §1 gives the land lock to, except that two of its writers hold no claim at all. |
| 29 (Checkup close's lift) | commutative writes after a guard read; a lost fence is the cost of the race. |

## Open questions / gaps

- **The eleven read-then-write sites (18, 19, 20, 21, 22, 23, 25, 26, 27, 28, 29) are unruled.** For each,
  the grilling "What write class does each tui read-then-write site take?" picks: takes
  a claim, takes the land lock, or is documented outside the Serializer contract.
- **Is a TUI keypress a "hand-run verb" under ADR 0423 §1?** §1's text covers "a verb a
  human runs from their own shell" and names `mugicrew reconcile` and `mugicrew pivot
  raise`. §3 says a Launch invoker is not one. No primary source says which a TUI
  keypress write is. Sites 20, 21 and 22 file a bead and then launch its session.
- **`dep remove`'s class (site 14).** `Core.RemoveEdge` takes no Serializer
  (`bd/core.go:32`), but neither ADR 0070 §1 nor ADR 0380 §1 lists it, and the `Core`
  doc comment's commutative list omits it (`bd/core.go:12-20`). No primary source I read
  states that it commutes.
- **Does the loop's `holdForeign` (site 28's other unclaimed writer) belong to this
  Chart's ruling?** It is in `loop`, outside tui, and writes the same guard under no
  claim (`loop/loop.go:1002-1008`). A lock only the TUI takes "serializes nothing" (ADR
  0429 §2's wording about nami).
- **Site 12's close on a just-claimed Signal.** Whether a triage session whose Signal a
  reject closed under it fails cleanly was not traced.
- **Site 21's window.** Between `SpawnChild` and `Claim` the Surgery is open and
  unclaimed (`bd/bd.go:295-299`). Whether anything can claim a Surgery in that window
  was not traced.
- **The §7 seams were not traced.** session, chopper, rebase, remnant, withdraw and jira
  each make bd writes on a tui keypress; their classes, and whether any takes the land
  lock, are not in this table.
- **Agent sessions' own `bd update` calls** are named as other writers from prompt text
  (`luffy/prompts/triage.md`) only. I did not survey every prompt and crew doc for bd
  writes.
- **Not exercised.** I ran no seeded test and nothing against bd. Each row comes from
  reading the code path only.
