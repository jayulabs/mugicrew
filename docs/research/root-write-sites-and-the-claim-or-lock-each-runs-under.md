# Root write sites: the claim or lock each runs under, and which are a single call or a read-then-write

Status: Research (input to the grilling "What write class does each root read-then-write site under no claim take?" and the Spec of Chart "The root main package reaches bd only through bd.Core, its tests seeding a bdtest graph", mc-5bg93.35)
Date: 2026-11-29
Bead: mc-5bg93.35.3

## Purpose

This doc is the per-site write table for the root main package (`apps/mugicrew/*.go`,
non-test), in the shape `docs/research/tui-write-sites-and-the-claim-or-lock-each-runs-under.md`
used for tui. For every bd write the root makes, directly or through a bd helper, it
records:

- the verb, the file and line, and the bd call;
- who runs the verb: a human from a shell, a crewmate session, or another mugicrew process;
- the claim or lock held when the write runs;
- whether the write is one commutative or idempotent store call, a CAS-guarded call, a
  plain insert, or a read-then-write (from the helper's body, not its name);
- for a read-then-write, who else writes the same body, field or guard;
- whether the helper already takes the land lock inside itself.

It rules nothing. The grilling rules each read-then-write site that names no serializer.

Method: I read the code at this effort branch's tip (`a6e753bf`). All paths below are
relative to `apps/mugicrew/`. I ran nothing against bd and ran no test. The greps that
built the site list are quoted in §2.

## 1. The rule, the classes, and what the root holds

- ADR 0070 (mugicrew-one-bd-write-rule) §1 sorts every bd mutation into three classes: a
  single store call that commutes or is idempotent ("`--add-label`, label remove,
  `dep add`, `close`"); a CAS-guarded single call ("`--if-status`/`--claim`, a `bd batch`
  publish, `bd create --graph`"); and a read-then-write that names its serializer ("the
  container's branch hold (ADR 0068), or the claim on the predecessor or creator bead").
  "A site with none is a defect."
- ADR 0380 (mugicrew-the-bd-core-types-its-write-class…) §1 types the class into the
  core's signatures. In `bd.Core`, `AddEdge`, `RemoveEdge`, `Supersede`, `AddLabels`,
  `RemoveLabel`, `Close`, `AddComment` and `AppendNotes` take no class; `Claim` and
  `Unclaim` take their CAS guard; `SetField`, `SetFields`, `Delete` and `Reopen` take a
  `Serializer`; `Batch` is atomic (`bd/core.go:12-62`). `Create` takes none, or the
  Serializer of its read-then-create in `CreateSpec.Serializer` (`bd/core.go:133`).
- There are four Serializer kinds: `UnderClaim`, a lock token minted by `WithLandLock`,
  `UnderHold`, and `AcceptedRace` (`bd/core.go:173-231`; ADR 0438
  (mugicrew-tui-keypress-writes-are-ruled-per-site…) §3).
- The fake refuses a `SetField`, `SetFields`, `Delete`, `Reopen` or `UnsetMetadata` whose
  Serializer is nil ("no Serializer"), and a `Create` only when its Serializer is non-nil
  and not held: "a create without one is a plain single insert"
  (`bd/bdtest/bdtest.go:560-564,940-944,973,991,1056,1076,1098`). The real cli ignores the
  Serializer (`bd/core.go:453,468,473`).
- While a non-cli core is installed, `run` and `runIn` are sealed (`bd/bd.go:29-32`;
  `bd/core.go:237-251`): a helper that still reaches the raw CLI fails under `bdtest`.
- ADR 0423 (mugicrew-hand-run-verbs-and-the-initiative-ref-race…) names what sits outside
  the contract. §1: "A verb a human runs from their own shell holds no claim and is
  outside the serializer contract. This covers hand-run `mugicrew reconcile` on any kind
  […] and `mugicrew pivot raise` on an Errand that no TUI launch has claimed." And: "The
  same verb run by an agent inside a launched, claimed session […] is inside the
  contract, serialized by that session's claim." §3: "A Launch invoker is not a shell
  verb. `mugicrew signal triage` launches a session the way the TUI does".
- ADR 0429 (mugicrew-a-guard-or-body-two-held-claims-write-takes-the-land-lock) §1: "A
  guard or body written under two different held claims is written under the land lock by
  every writer", each lock "taken only after `lg.land` and the other git operations have
  returned, never around them, so it never nests". ADR 0450
  (mugicrew-the-foreign-land-hold-errand-guard…) §1 extends it to "a claim by some writers
  and none by others". ADR 0430 (mugicrew-jinbe-s-multi-writer-bodies-take-the-land-lock…)
  §1 gives the same lock to a body more than one handler writes, and its Consequences
  place a claim-less close inside the contract as commutative.
- **The land lock is not reentrant.** "Never nest it: each call opens its own fd, so a
  nested call waits on its own caller until the timeout" (`git/git.go:196-197`); the
  timeout is 60s (`git/git.go:182`). `bd.WithLandLock` wraps `git.WithLandLock` and mints
  the token (`bd/core.go:199-205`; `git/git.go:235-238`).
- **What the root holds.** The only bd claims the root itself takes are:
  - `signal triage`'s `bd.Claim(b.ID)` (`main.go:669`);
  - `checkup <bead>`'s `bd.Claim(b.ID)` on the Checkup (`checkup_verb.go:188`);
  - a Surgery's filing claim, inside `bd.NewSurgery` and `bd.NewSurgeryOn`
    (`bd/bd.go:336,1111`).

  No root file takes the land lock or names a Serializer value. The grep
  `WithLandLock|withLandLock|Serializer|UnderClaim|UnderHold|LandSer|UnderLand` over
  non-test root files prints one line, the seam's type: `checkup_verb.go:22:	New     func(target bd.Bead, problem string, land bd.Serializer) (string, error)`.
- **A session's claim is on its own bead, not on what the verb writes.** A HITL launch
  claims the launched bead (`tui/actions.go:199`); an AFK effort claims the dispatched bead
  (`dispatch/dispatch.go:602-612`). A defog session running `mugicrew chart append` writes
  its parent Chart; one running `mugicrew obsolete` writes a sibling. The "Claim" column
  below says which bead the claim is on.
- **How the root knows an agent called it.** `session.CalledByAgent` is "an AFK effort
  (eventlog.EffortEnv set) or a HITL pane (InPane)" (`session/hitlhook.go:23-26`). Only
  `rebase` (`rebase_verb.go:21`) and `integrate` (`main.go:2200-2206`) read it. No other
  root verb distinguishes a human from a session.

## 2. The site list, and how it was built

- `grep -nE '= bd\.[A-Z]\w*$'` over the non-test root files prints 34 vars in 11 files,
  the Chart's count: `doctor.go` 3, `errandnew.go` 2, `init.go` 1, `main.go` 18,
  `offshoot.go` 1, `probe_verb.go` 2, `ps.go` 1, `run_verb.go` 4, `stats.go` 1,
  `triage_locate_verb.go` 1.
- `grep -noE '\bbd\.[A-Z]\w*\('` over the same files gives the direct calls: `Show` 6,
  `Unclaim` 2, `PausedBy` 2, `ContextOf` 2, `Claim` 2, `Actor` 2, and one each of `Titles`,
  `SpineScope`, `RepoStampOf`, `OpenSet`, `OffshootPlacement`, `NewSurgery`, `NewSignal`,
  `IsNotFound`, `DoneWhen`, `CarrySkipReason`.
- `checkup_verb.go` also passes bd functions as struct fields with no var:
  `bd.OpenCheckupOn`, `bd.NewCheckupUnder`, `bd.Pause` (`:28-32`) and `bd.ListByID`,
  `bd.Close`, `bd.Unpause` (`:73-74`).
- `doctor.go` runs the `bd` binary directly, outside the bd package: `doctorBD`
  (`:63-64`) for reads, and the argv `bd update … --if-assignee … --assignee …`
  (`:409-413`) that `doctor fix` executes (row 6).

Writers among the vars and direct calls:

| Var or call | Bound to | Defined |
|---|---|---|
| direct | `bd.Claim`, `bd.Unclaim` | `main.go:669,731`; `checkup_verb.go:188,198` |
| `runUnclaim`, `runPause`, `runUnpause` | `bd.Unclaim`, `bd.Pause`, `bd.Unpause` | `run_verb.go:27-29` |
| direct | `bd.NewSignal` | `main.go:1836` |
| `newOffshoot` | `bd.NewOffshoot` | `offshoot.go:13` |
| `newErrand`, `relabelLegacyTasks` | `bd.NewErrand`, `bd.RelabelLegacyTasks` | `errandnew.go:13,53` |
| `latchOf` (the guard read), `newLatch`, `blocksEdge` | `bd.LatchOf`, `bd.NewLatch`, `bd.Blocks` | `main.go:1884-1886` |
| `newSurgeryOn`; direct | `bd.NewSurgeryOn`; `bd.NewSurgery` | `main.go:2108,2134` |
| `editChart`, `finishChart` | `bd.EditChartBody`, `bd.FinishChart` | `main.go:2220,2223` |
| `reworkApproval` | `bd.ReworkApproval` | `main.go:2239` |
| `adoptChain`, `releaseChain` | `bd.AdoptChain`, `bd.ReleaseChain` | `main.go:2278-2279` |
| `retireBead`, `carryBeads`, `liveHeadOf` (read), `endedSkips` (read) | `bd.Retire`, `bd.Carry`, `bd.LiveHead`, `bd.EndedSkips` | `main.go:2308-2316` |
| `obsoleteBead`, `supersedeBead` | `bd.Obsolete`, `bd.SupersedeDefog` | `main.go:2377,2395` |
| struct fields | `bd.NewCheckupUnder`, `bd.Pause`, `bd.Close`, `bd.Unpause` | `checkup_verb.go:31-32,74` |

The other vars only read (`showBead`, `showSignal`, `runShow`, `probeShow`,
`probeRollbackTarget`, `inProgress`, `statsLineage`, `doctorBareClaims`,
`doctorLegacyTasks`, `refuseLegacyTasks`) or are the bootstrap seams the Chart keeps
(`initBD`, `graphDir`, `doctorActor`).

That gives the 27 rows of §3-§6. The root also reaches bd writes through other packages'
functions (§7).

Columns: **Who runs it** cites the usage text, a prompt or a crew doc. **Claim or lock**
is what is held when the write runs. **Helper body** is what the bound bd function does,
and whether it goes through `bd.Core` (`core.…`) or the raw CLI (`run(…)`, sealed under
`bdtest`).

## 3. Claims, releases and the reassign (CAS-guarded single calls)

| # | Verb | Site | Who runs it | Claim or lock | Helper body | Class |
|---|---|---|---|---|---|---|
| 1 | `signal triage <id>` | `main.go:669` `bd.Claim(b.ID)` in `runInteractive` | a human, from a shell (`main.go:262`). A Launch invoker, not a shell verb (ADR 0423 §3). | none before; this call takes the Signal's claim | `core.Claim(id, "open")` (`bd/succession.go:1441`) = one `bd update --if-status open --status in_progress --assignee <actor>` (`bd/core.go:426-429`) | CAS-guarded claim. It runs "before it writes any bd state or starts anything" (`main.go:605-607`). |
| 2 | `signal triage <id>` | `main.go:724-731` `bd.Show` then `bd.Unclaim(b.ID)` in `settleTriage` | as row 1, on every exit after the claim (`main.go:679`) | the claim row 1 took | `core.Unclaim(id, Mine())` (`bd/succession.go:1558`) = one `bd unclaim --if-assignee <actor>` (`bd/core.go:431-434`) | CAS-guarded release. The `Show` only skips the call when the Signal left `in_progress`; the `--if-assignee` guard decides. |
| 3 | `checkup <bead>` | `checkup_verb.go:188` `bd.Claim(b.ID)` in `startCheckup` | a human (`main.go:269`). It starts a HITL session and attaches the terminal (`checkup_verb.go:136-138`), so it launches as row 1 does. | none before; takes the Checkup's claim. Skipped for an idle `in_progress` Checkup being rejoined (`:186`). | as row 1 | CAS-guarded claim |
| 4 | `checkup <bead>` | `checkup_verb.go:198` `bd.Unclaim(b.ID)` after a failed `session.Start` | as row 3 | the claim row 3 took | as row 2 | CAS-guarded release. Runs after `session.Start`, a git and tmux seam. Its error is dropped ("a failed release strands the claim"). |
| 5 | `run <id> --lock-fd=N` (hidden) | `run_verb.go:120` `runUnclaim(b.ID)` in `hostWork`'s `fail` | the TUI's run-now, which starts it detached (`tui/actions_io.go:308-311`). Not in `usage` (`main.go:205`). | the run-now claim the TUI took before the spawn ("hosts one already-claimed effort", `run_verb.go:57-58`) and the adopted liveness hold (`:141`) | as row 2 | CAS-guarded release, on a failure before dispatch. The hold is released after it (`:124-126`). |
| 6 | `doctor fix` | `doctor.go:409-413` builds `bd update <id>… --if-assignee <bare> --assignee <actor>`; `doctorExec` runs it (`doctor.go:88-93,113`) | a human (`main.go:293`) | none | one `bd update` over every listed id, guarded by `--if-assignee`. It is **not a bd-package call**: `exec.Command(argv[0], …)` on the `bd` binary. The id list comes from `doctorBareClaims` = `bd.InProgressAssignedTo` (`doctor.go:395,402`). | CAS-guarded reassign: "a bead whose assignee changed meanwhile is left alone on purpose" (`doctor.go:416`). Neither `bdtest`'s seal nor `bd.Core` reaches it. |

## 4. Single commutative or idempotent calls

| # | Verb | Site | Who runs it | Claim or lock | Helper body | Class |
|---|---|---|---|---|---|---|
| 7 | `run` (hidden) | `run_verb.go:173,176` `lift(…)` → `runUnpause(b.ID, cause)` (`:166`) for `paused:foreign-hold` and `paused:failing` | as row 5 | the bead's run-now claim, unless the handler closed the bead; the liveness hold until `:178` ("after the last bd write (ADR 0154)") | `core.RemoveLabel([]string{id}, "paused:"+cause)` (`bd/bd.go:953-955`) = one `bd label remove` (`bd/core.go:421-424`) | commutes (label remove). The choice reads `bd.PausedBy(b, …)` on the `runShow` snapshot taken before dispatch (`:147`) and the dispatch result. |
| 8 | `run` (hidden) | `run_verb.go:102` `dispatch.Abandon(…, runPause)` on a second signal | as row 5 | as row 7; the hold is released after it (`:104-106`) | `pause(id, bd.PausedAbandoned)` (`dispatch/dispatch.go:156-159`) → `core.AddLabels` (`bd/bd.go:848`) = one `bd update --add-label` (`bd/core.go:412-419`) | commutes (ADR 0070 §1, §3) |
| 9 | `obsolete <bead> --by <decider>` | `main.go:2387` `obsoleteBead(target, decider)` | a deciding defog session (`nami/prompts/grilling.md:43`, `nami/prompts/charting.md:80`, `sanji/prompts/prototype.md:111`, `crewdocs/defog-session.md:71`). No usage line. | the session's claim on its own bead (the decider), not on the target | `Show(target)`, `Show(decider)`, `refuseOpenEscalation` (a `Blocking` read), then `core.Close([]string{target}, ObsoleteBy(decider), true)` (`bd/defogclose.go:66-91`) | commutes (close). A check-then-close: "Every refusal comes before the write". The refusals read the target's kind and status, the decider's kind, and "an escalation grilling with its chart-conflict still open". Same shape as `ClearHolds` (ADR 0430 Consequences) and the TUI's reject (ADR 0438 §6). On the core already. |
| 10 | `errand relabel` (internal; `doctor fix` execs it, `doctor.go:444`) | `errandnew.go:61` `relabelLegacyTasks("")` | a human, through `doctor fix`; "help does not list it" (`errandnew.go:55-56`) | none | `LegacyTaskBeads` (a list read), then per bead one `bd update <id> --remove-label kind:task [--add-label kind:errand]` through `runIn` (`bd/legacytask.go:40-58`) | commutes: label ops only, one call per bead. The add is chosen from the list read (`HasLabel`), and re-adding a label is idempotent. **Raw CLI** (`runIn`), one update carrying a remove and an add. |
| 11 | `latch jira\|mr … --blocks`, when the Latch exists | `main.go:1958,2099` `blocksEdge(target, id)` | a triage session (`luffy/prompts/triage.md:138`, with `--drafted-by <signal>`), or a human (`main.go:260-261`) | session: the Signal's claim, not the target's. Human: none. | `addEdgeIfAbsent`: a `depTargets` read, then `core.AddEdge(from, to, "blocks")` when absent (`bd/pivot.go:47-56,125`) | commutes (`dep add`, ADR 0070 §1). The read saves a call; the add is idempotent. On the core already. |
| 12 | `checkup close <checkup> --reason R` | `checkup_verb.go:117` → `chopper.CloseCheckup` → `x.Close(ck.ID, reason)` (`chopper/checkup.go:164`) | Chopper's session (`chopper/prompts/checkup.md:87,93`; "Chopper's one Checkup close", `checkup_verb.go:80`) | the session's claim on the Checkup | `bd.Close` = `core.Close([]string{id}, reason, false)` (`bd/succession.go:1222`) | commutes (close). "the close is commutative and stays outside" the lock (`chopper/checkup.go:161-162`). The verb's own refusals (`checkup_verb.go:99-111`) are reads before it. |

## 5. Creates

| # | Verb | Site | Who runs it | Claim or lock | Helper body | Other writers of the guard | Class |
|---|---|---|---|---|---|---|---|
| 13 | `signal new` | `main.go:1836` `bd.NewSignal(title, description)` | a human (`main.go:256`); Chopper's session lists it among its crew verbs (`chopper/prompts/checkup.md:61-62`) | none on the new bead | `createUnparented` → `core.Create(spec)` with a nil Serializer (`bd/bd.go:140-157`) | — | **plain insert.** No read. On the core already. |
| 14 | `signal offshoot --from <cause> --drafted-by <bead> …` | `offshoot.go:78`, and the unordered retry at `:85`, `newOffshoot(…)` | a crewmate session (`crewdocs/signal-filing.md:21`, `nami/prompts/charting.md:99,106`, `chopper/prompts/checkup.md:62`). No usage line names a human, but nothing refuses one. | the session's claim on its own bead, which is `--drafted-by`: the new Signal is born that bead's Draft | `showBead(cause)` (`offshoot.go:43`), `bd.OffshootPlacement` (reads the cause's parent and the container's Initiative, `bd/offshootplace.go:17-44`), then one `bd create` through `run(…)` with `--deps discovered-from:<cause>[,<edge>]` and `--parent <initiative>` when placed (`bd/bd.go:162-172`) | the guards are "the Initiative is open" (`bd/errandnew.go:95-103`) and "the container is not closed" (`offshoot.go:61-62`). Their writers: `withdraw.Cancel` (the Initiative's close), a land or withdraw (the container's close), `initiative adopt\|release` (rows 23-24, the container's parent). | **read-then-create.** One atomic create ("in one atomic create (ADR 0267)"); the reads decide `--parent` and the order edge. The creator's claim covers the Draft, not the Initiative or the container. A stale read births the Signal under a closed Initiative, or orders it against a closed container. **Raw CLI.** |
| 15 | `errand new --drafted-by <bead> …` | `errandnew.go:38` `newErrand(bd.ErrandFiling{…})` | a crewmate session (`crewdocs/errand-body.md:32`, `zoro/prompts/slicing.md:89`, `nami/prompts/charting.md:38`, `nami/prompts/grilling.md:52`, `nami/prompts/promote-or-stamp.md:85`) | as row 14: the claim on the `--drafted-by` bead | `errandPlacement`: per order target a `Show`, a Rollback's target and the parent Initiative (`bd/errandnew.go:50-134`); then one `bd create` through `run(successorCreateArgs(…))` with the `blocked-by:`/`blocks:` deps and `--parent` (`:31-39`) | "exactly one open Initiative across them joins" (`bd/errandnew.go:46-49`). Writers as row 14: the Initiative's closers, and adopt or release of a target. | **read-then-create**, same shape as row 14. "A refused order edge returns bd's error and files nothing". **Raw CLI.** |
| 16 | `latch jira\|mr … --blocks`, when no Latch carries the ref | `main.go:1943,1950` and `main.go:2085,2091`: `latchOf(ref)` then `newLatch(title, body, ref, draftedBy, blocks)` | as row 11 | as row 11 | `checkLatchTargets` (a `Show` per target: it exists and is not an Initiative, `main.go:1892-1903`); Jira or Forge reads; `core.List(Query{ExternalRef: ref})` (`bd/bd.go:381-392`); then one `bd create` through `run(newLatchArgs(…))`, "born blocking every target in the one create" (`bd/bd.go:396-412`) | the guard is "the one latch for a Jira key" or MR (`main.go:1905,1993`). Its only creators are these two verbs: no other non-test file calls `bd.NewLatch` or `bd.LatchOf` (`grep -rnE 'bd\.NewLatch\|bd\.LatchOf'` prints `main.go:1884-1885` only). Two sessions triaging different Signals hold different claims. | **read-then-create** on a guard no single claim covers: the shape of luffy's `refClash`, which ADR 0423 §2 accepts for Initiatives. A lost race is two Latches on one ref. The Forge and Jira reads run before the guard read; none runs between the read and the create. **Raw CLI** for the create. |
| 17 | `surgery new --title T [--initiative ID]` | `main.go:2134` `bd.NewSurgery(title, problem, initiative, required)` | a human (`main.go:265`); "It launches nothing" (`main.go:2112-2113`). No prompt names it. | none before; ends holding the Surgery's claim | `NewSurgeryUnder(…, nil)` (`bd/bd.go:303-305`): `requireOpenInitiative` (a `ListAll` read, `:313`); `core.Create` of the Checkpoint (`:320`); `git.Head` and `cutBranch` (`:325,329`); `SpawnChild` = `core.Create` (`:332`); `Claim(sg)` (`:336`) | "the Initiative is open": its closers. The TUI's `S` runs the same helper with `bd.AcceptedRace("0438", "2: surgery fresh checkpoint")` (`tui/graphforms.go:409`). | **read-then-create with a git write between its creates**, nil Serializer. Without `--initiative` no guard is read and it is two plain inserts and a CAS ("no guard read was made, so there is nothing to serialize against", `bd/bd.go:317-319`). On the core already. |
| 18 | `surgery new --title T --checkpoint ID` | `main.go:2127` `newSurgeryOn(checkpoint, title, problem)` | as row 17 | none on the joined Checkpoint; ends holding the Surgery's claim | `NewSurgeryOnUnder(…, nil)` (`bd/bd.go:1079-1081`): `Show(cp)`, `childBeads`, `OpenPivots`, `JoinVerdict` (`:1086-1106`), `SpawnChild` (`:1107`), `Claim(sg)` (`:1111`) | the `JoinVerdict` guard: an open Landing, pivot, Conflict, based-and-tipped Critique or Surgery, or a closed Checkpoint (`bd/bd.go:1042-1073`). Written by jinbe's spawns under their claims, pivot raises, and the TUI's `S` with `bd.AcceptedRace("0438", "2: surgery joins checkpoint")` (`tui/graphforms.go:412`). | **read-then-create**, nil Serializer. No git inside. On the core already. |

## 6. Whole-field writes, land-locked helpers and multi-call acts (read-then-writes)

| # | Verb | Site | Who runs it | Claim or lock | Helper body | Other writers of the body or guard | Class |
|---|---|---|---|---|---|---|---|
| 19 | `chart append\|drop <chart> <section> <line>` | `main.go:2235` `editChart(…)` | a defog session: research (`nami/prompts/research.md:68`), grilling (`nami/prompts/grilling.md:30`), charting (`nami/prompts/charting.md:52,67,92-93,117`), prototype (`sanji/prompts/prototype.md:97`), Chopper (`chopper/prompts/checkup.md:61`); "a defog session's one-line Chart-body edit" (`main.go:2225-2226`) | the session's claim on its own defog bead, not on the Chart. **The land lock, taken inside the helper.** | `git.WithLandLock` around `Show(chart)`, `editSection`, and one `bd update <chart> --description <body>` through `run(…)` (`bd/chart.go:20-39`) | the Chart body's other writers: the TUI edit form under `bd.WithLandLock` (`tui/signalform.go:371`), jinbe's shared-body helper (`jinbe/shared.go:32`), nami (`nami/nami.go:1427`), an agent session's own `bd update` | **read-then-write under the land lock**, the serializer ADR 0430 §1 names for it. The helper calls `git.WithLandLock`, so it mints no `LockSer` token, and its write is the **raw CLI**. |
| 20 | `chart finish <chart> --survey <survey>` | `main.go:2230` `finishChart(…)` | a charting session (`nami/prompts/charting.md:119`). Not in `usage`. | the session's claim on the Survey, which the helper itself checks (`bd/chart.go:103-104`). **The land lock, taken inside the helper.** | `git.WithLandLock` around `Show(chart)`, `Show(survey)`, `ListChildren`, the refusals, then one `bd update <chart> --add-label chart:defogged` through `run(…)` unless the label is there (`bd/chart.go:88-145`) | `chart:defogged`'s other writers: `ReworkApproval`'s remove (row 27, `bd/rework.go:145`, no lock), `session/hitlrun.go:196` (remove), `remnant/respin.go:65` (add), and the promote-or-stamp prompt (`nami/nami.go:615-622`) | **guard reads then a commutative label add, under the land lock.** The guard spans the Chart's children and body, which are written under other claims. **Raw CLI** for the write; `git.WithLandLock`, no token. |
| 21 | `checkup <bead> [--problem P]` | `checkup_verb.go:129` → `chopper.FileCheckup({Refusal, OpenOn: bd.OpenCheckupOn, New: bd.NewCheckupUnder, Fence: bd.Pause}, target, problem)` | a human (`main.go:269`) | none on the target. **The land lock, taken inside the helper.** | `Refusal(target)` before the lock; then under `bd.WithLandLock`: `OpenOn(target)`, `New(target, problem, land)` when none is found (`core.Create` carrying the land token, `bd/bd.go:252-258`), and `Fence` = one label add of `paused:checkup` (`chopper/checkup.go:103-128`) | the TUI's `c` through the same helper (`tui/checkup.go:46`); row 22 | **read-then-create under the land lock**, ruled by ADR 0438 §2. "The refusal runs before the lock, which is not reentrant: nothing inside may take it." On the core already. |
| 22 | `checkup close <checkup> --reason R` | `checkup_verb.go:117` → `chopper.CloseCheckup`, after row 12's close | Chopper's session (row 12) | the session's claim on the Checkup; none on the targets. **The land lock, taken inside the helper, once per related target.** | per target, under `bd.WithLandLock`: `OpenOn(t)`, then `Unpause(t, "checkup")` unless another open Checkup holds it (`chopper/checkup.go:167-179`) | row 21; the TUI's Checkup drop through the same closer; `mugicrew recover`, which "also lifts `paused:checkup`, with no guard read" (ADR 0438 Consequences) | **read-then-write under the land lock** whose write is a label remove; ruled by ADR 0438 §2 and §5. On the core already. |
| 23 | `initiative adopt <head> <initiative>` | `main.go:2462` `adoptChain(head, initiative)` | a human (`main.go:280`); also a triage session "only on the human's explicit yes" (`luffy/prompts/triage.md:132`) and a Discussion session (`robin/prompts/discussion.md:37,63`) | human: none. Session: its claim on the Signal or Discussion, not on the head or the Initiative. | `AdoptChainUnder(head, initiative, nil)`: `ListAll`, four refusals (closed head, Initiative head, member of a non-Initiative container, target not an open Initiative), then `core.SetField(head, ParentField, initiative, nil)` (`bd/initiative.go:35-68`) | the TUI's `a` with `bd.AcceptedRace("0438", "2: adopt")` (`tui/graphforms.go:462`); row 24; `withdraw`'s `releaseChain` (`withdraw/withdraw.go:196,420`); whoever closes the head or the Initiative | **read-then-write, whole field (parent), nil Serializer.** "the shell verb and withdraw's seam pass none" (`bd/initiative.go:37-38`). The fake refuses a nil-Serializer `SetField` (`bd/bdtest/bdtest.go:944,973`). ADR 0438 §2 says of the TUI's site: "The same helpers back `mugicrew initiative adopt` and `release`, which are outside the contract already (ADR 0423 §1)". On the core already. |
| 24 | `initiative release <head>` | `main.go:2464` `releaseChain(head)` | a human (`main.go:280`). No prompt names it. | none | `ReleaseChainUnder(head, nil)`: `ListAll`, refusals (no such bead, closed head, not an Initiative's member, Require Initiatives), then `core.SetField(head, ParentField, "", nil)` (`bd/initiative.go:90-115`) | the TUI's release with `bd.AcceptedRace("0438", "2: release")` (`tui/graphforms.go:244`); rows 23; `withdraw` | as row 23 |
| 25 | `duplicate <dup> <original>` | `main.go:2334-2363`: `showBead(dup)`, `liveHeadOf(original)`, `carryBeads(dup, head)` or `endedSkips(dup)`, then `retireBead(dup, original, "duplicate: …")` | a human (`main.go:277`); a triage session (`luffy/prompts/triage.md:180`), a charting session (`nami/prompts/charting.md:128,130`), a Discussion session (`robin/prompts/discussion.md:59,61`) | human: none. Session: its own bead's claim; `dup` is that bead only when the session closes its own bead as the duplicate. | `LiveHead`: a walk of `Show` and `depTargets` reads (`bd/succession.go:1621-1675`). `Carry`: `core.Edges(pred, Up, "")` then one `core.AddEdge` per unclosed dependent, then the same for open Latch blockers (`:741-827`). `Retire`: `Show(newID)`, `Show(old)`, `core.Close([]string{old}, reason, true)` when unclosed, then `Supersede` = two `depTargets` reads, an optional `core.RemoveEdge(old, newID)`, and `core.Supersede(old, newID)` (`bd/pivot.go:232-272`) | the dup's dependents' edges: `bd.Carry` from zoro, nami and luffy under their beads' claims (`zoro/zoro.go:388,405`; `zoro/sweep.go:321`; `nami/nami.go:657`; `luffy/triage.go:696`). The original's liveness: its closers. `bd.Retire` from zoro's sweep and `jira/intake.go:14`. | **several reads, then single calls each commutative or idempotent**: `dep add` ("Add-only […] and idempotent"), a forced close, a `dep remove`, a `bd supersede`. Not atomic: "A read or carry error returns before any write that closes the bead" (`main.go:2324`), and `Retire` is re-runnable ("a re-run after a crash finds old closed and adds only the edge"). A stale `LiveHead` carries the dependents onto a bead that closed meanwhile. On the core already. |
| 26 | `supersede <bead> --with <new>` | `main.go:2405` `supersedeBead(target, with)` | a deciding defog session (`nami/prompts/grilling.md:44`, `nami/prompts/charting.md:81`, `sanji/prompts/prototype.md:112`, `crewdocs/defog-session.md:74`). No usage line. | the session's claim on its own bead, not on the target | `Show(target)`, `Show(with)`, `refuseOpenEscalation`, then `Retire(target, with, "superseded: <with>")` (`bd/defogclose.go:100-125`; `Retire` as row 25) | as row 9 for the refusals; another deciding session of the same Chart closing the same target | as row 25 without the carry: **guard reads, then a forced close and the supersedes edge**, each a single call. "A target already closed superseded: <with> passes through". On the core already. |
| 27 | `approval rework <approval> --critique… \| --grilling… --research…` | `main.go:2258` `reworkApproval(…)` | an Approval's HITL session (`luffy/prompts/approval_rework_checkpoint.md:19`, `luffy/prompts/approval_rework_chart.md:21`, `luffy/prompts/approval_hitl_tail.md:34`) | the session's claim on the Approval. The helper accepts "an open or in_progress" Approval and does not check the claim (`bd/rework.go:87-90`). | `ListAll` and the refusals; `Drafts(approval)`; `bd delete <stray>… --force` through `run(…)` (`:124`); per file `DiscoveredFrom` (an add-if-absent edge, `:132`) or `SpawnChild` = `core.Create` of a Draft child of the Approval's parent (`:138`); for a Chart, `bd label remove <chart> chart:defogged` through `run(…)` (`:145`); then `Publish` = one `bd batch` that opens the Drafts and closes the Approval (`:149`; `bd/draft.go:74-80`) | the Approval's Drafts: `session.DropDrafts` on a relaunch; another run of the same verb. `chart:defogged`: row 20's writers. | **a multi-call act over the creator's own Drafts**: a read-then-delete (the class `Core.Delete` gives a Serializer), read-then-creates adopted by title, a commutative label remove, and an atomic batch. Re-runnable ("A re-run after a crash before the publish adopts and finishes"). Every Draft it reads, deletes, creates and publishes is drafted-by the Approval, whose claim is "the claim on the […] creator bead" (ADR 0070 §1). The delete and the label remove are **raw CLI**. |

## 7. bd writes the root reaches through other packages' functions

These are not bd re-export vars and not direct `bd.` calls, and the Chart's Out-of-scope
leaves "the session callers, chopper, withdraw, loop, brook, jira, contexts, robin, sanji
and rebase" to the Initiative's last phase. They are listed so the table is not read as
the root's whole write surface. I did not trace their bodies.

| Verb | Root site | Reaches | Who runs it, where a primary source says |
|---|---|---|---|
| `signal triage` | `main.go:680,710` | `session.DropDrafts`, `session.PublishDrafts` (`main.go:80-81`), under the claim of row 1 | a human |
| `reconcile <id> …` | `main.go:1541,1543,1557,1621` | `luffy.SeedInitiative`, `luffy.SeedSpec`, `luffy.SeedReroute`, `dispatch.Reconcile` | the triage session (`luffy/prompts/triage.md:60,95,119,164`); the dispatch child; a human, outside the contract (ADR 0423 §1) |
| `pivot confirm\|escalate\|dismiss\|amend` | `main.go:1661,1694,1735,1769` | `zoro.Confirm`, `zoro.Escalate`, `zoro.Dismiss`, `zoro.Amend` | "the pivot triage session calls" them (`main.go:1640,1675,1697,1747`; `zoro/prompts/pivot.md:167,180,212,236`) |
| `pivot raise <errand> …` | `main.go:1819` | `luffy.RaiseFromErrand` | Brook's session (`brook/prompts/errand.md:97,132-133`); a human, outside the contract (ADR 0423 §1) |
| `intake jira <KEY>` | `main.go:1856` | `jira.Intake` | a human (`main.go:259`) |
| `withdraw`, `initiative withdraw`, `initiative cancel` | `main.go:2298,2485` | `withdraw.Withdraw`, `withdraw.Cancel` | "human-run" (`main.go:2283-2284`); Brook's prompt names `mugicrew withdraw` (`brook/prompts/errand.md:161`) |
| `abort <bead>` | `main.go:426` | `dispatch.Abort` | a human; Chopper's crew verbs (`chopper/prompts/checkup.md:61`) |
| `recover <bead>` | `main.go:470` | `chopper.Recover` | a human; Chopper's crew verbs (`chopper/prompts/checkup.md:61`) |
| `remnant <id> drop\|offshoot\|respin` | `remnant_verb.go:30-34` | `remnant.Drop`, `remnant.Offshoot`, `remnant.Respin` | a Remnant session (`nami/prompts/remnant.md:75-80`, `zoro/prompts/remnant.md:75-80`) |
| `rebase <container>` | `rebase_verb.go:30` | `rebase.Request` | a human only: an agent is refused (`rebase_verb.go:21-25`) |
| `integrate` | `main.go:2207` | `session.IntegrateIn` | a crewmate session, the backstop, or a human (`main.go:2200-2206`) |
| `surgery end <id>` | `main.go:2502` | `franky.EndSurgery` | Franky's surgery session (`franky/prompts/surgery.md:93`) |
| `checkup <bead>` | `checkup_verb.go:156,196` | `session.Resume`, `session.Start` | a human |
| `run` (hidden) | `run_verb.go:161` | `dispatch.Dispatch`, and through it the dispatched crewmate | the TUI's run-now |
| `loop …` | `main.go:1321-1323` | `loop.Loop.Run` | the loop process |
| bare `mugicrew` | `main.go:593` | `tui.New(…)` | a human; tui's own table covers it |
| `hitl-run` (hidden) | `main.go:232` | `session.HitlRun` | the tmux pane's wrapper |

Root verbs that write no bead:

- `probe` reads only: "a read-only read of Forge state" (`probe_verb.go:38-40`); its bd
  calls are `probeShow` and `probeRollbackTarget` (`:24-25,204,214,223`).
- `ps`, `stats`, `triage locate`, `triage member`, `transcript`, `sequence`, `bead-detail`,
  bare `doctor`, and `loop start`'s `refuseLegacyTasks` (`main.go:968`) read only.
- `init` runs `bd init` and `bd config get` through `initBD` (`init.go:68,85`), `backup
  push` runs `backup.Sync` (`backup_verb.go:23`), and `land-lineage` runs
  `git.LandLineage` (`main.go:500`): each acts around the Bead Graph or on git, not on a
  bead.

## 8. The land lock at these sites: nesting, and git operations nearby

- **No root file takes the land lock** (§1). Each row of §3-§6 runs from `main`'s verb
  switch (`main.go:148-239`) or `runDoctorCmd` (`main.go:136-137`), and none of those
  callers holds the lock. So no row runs inside a lock already held.
- **Helpers the root reaches that take the land lock inside themselves.** A caller that
  wrapped any of them in the lock would wait 60s on itself:
  - `bd.EditChartBody` (`bd/chart.go:27`), row 19;
  - `bd.FinishChart` (`bd/chart.go:89`), row 20;
  - `chopper.FileCheckup` (`chopper/checkup.go:108`), row 21;
  - `chopper.CloseCheckup`, once per related target (`chopper/checkup.go:168`), row 22.
- **`bd.HoldForeign`** takes the lock inside `holdForeign` after an unlocked read
  (`bd/bd.go:1146-1158`): "call it after every git and Forge read and outside any
  WithLandLock closure" (`bd/bd.go:1132-1133`). No root file calls it: a grep for
  `HoldForeign` over the non-test root files prints nothing. The root reaches it only
  through §7's seams (`run` → `dispatch.Dispatch`, the loop, the TUI), which I did not
  trace.
- **Two of the four lock-taking helpers use `git.WithLandLock`, not `bd.WithLandLock`.**
  `EditChartBody` and `FinishChart` hold the lock but have no `LockSer` token to hand a
  `core.SetField` (`bd/chart.go:27,89` against `bd/core.go:199-205`). Their writes are raw
  `run("update", …)` calls (`bd/chart.go:36,143`).
- **Rows that would wrap a git operation if the lock went around the whole helper:**
  - row 17, `bd.NewSurgery`: `git.Head` and `cutBranch` sit between its two creates
    (`bd/bd.go:325,329`). ADR 0438 §2 gave the TUI's same site an accepted race for this
    reason: "the land lock never wraps a git write".
- **Rows next to a git or session operation, but not around one:**
  - rows 3-4: the claim precedes `session.Start` and the release follows it
    (`checkup_verb.go:188,196,198`);
  - rows 1-2: the claim precedes the worktree resolve and the exec, and the release
    follows the publish (`main.go:669-687,706-710`);
  - rows 7-8: the lifts follow `runDispatch` (`run_verb.go:161-177`);
  - row 16: the Jira and Forge reads precede the guard read (`main.go:1931,2032`).
- **Rows whose guard is the Jira or Forge state**, not bd state: row 16 skips filing when
  the ticket is done or the MR merged (`main.go:1938-1941,2079-2081`). That check is
  outside bd and outside any lock.

## 9. Row counts by class, and who runs each verb

Counts over the 27 rows of §3-§6:

| Class | Rows | Count |
|---|---|---|
| CAS-guarded single call | 1, 2, 3, 4, 5, 6 | 6 |
| single commutative or idempotent call (two of them decided from a read: 7, 9) | 7, 8, 9, 10, 11, 12 | 6 |
| plain insert, no guard read | 13 | 1 |
| read-then-write or read-then-create already under the land lock, inside the helper | 19, 20, 21, 22 | 4 |
| read-then-write or read-then-create that names no serializer | 14, 15, 16, 17, 18, 23, 24, 25, 26, 27 | 10 |

The ten rows that name no serializer, by what is held when they run:

| Rows | Held | Shape |
|---|---|---|
| 14 (`signal offshoot`), 15 (`errand new`) | the claim on the `--drafted-by` bead, the new Draft's creator | read-then-create; the guard read (an open Initiative, an unclosed container) is on beads that claim does not cover |
| 27 (`approval rework`) | the claim on the Approval, the creator of every Draft it touches | multi-call act on the creator's Drafts, plus a label remove on the parent Chart |
| 26 (`supersede`) | the claim on the deciding session's own bead, not the target | guard reads, a forced close, a supersedes edge |
| 16 (`latch`), 23 (`initiative adopt`), 25 (`duplicate`) | a session's claim on its Signal, Discussion or Survey when a prompt runs it; nothing when a human does | 16 read-then-create on a per-ref guard; 23 whole-field write with a nil Serializer; 25 reads then commutative calls |
| 17, 18 (`surgery new`), 24 (`initiative release`) | nothing: no prompt names these verbs | 17 read-then-create around git; 18 read-then-create; 24 whole-field write with a nil Serializer |

Who runs each verb with a row, against the bead's two lists:

| Verb | Rows | The bead's list | What the primary sources say |
|---|---|---|---|
| `chart append\|drop`, `chart finish` | 19, 20 | crewmate | crewmate (prompts cited in rows 19-20) |
| `obsolete`, `supersede` | 9, 26 | crewmate | crewmate |
| `errand new`, `signal offshoot` | 15, 14 | crewmate | crewmate |
| `latch` | 11, 16 | crewmate | crewmate (`luffy/prompts/triage.md:138`) and human (`main.go:260-261`) |
| `approval rework`, `checkup close` | 27; 12, 22 | not listed | crewmate |
| `run` | 5, 7, 8 | hand-run | hidden; started by the TUI's run-now with the claim already taken (`run_verb.go:57-58`; `tui/actions_io.go:308-311`) |
| `probe` | none | hand-run | read-only; a Hold Errand's Check line names it (`jinbe/jinbe.go:782,1054`; `bd/bd.go:1161-1173`) |
| `doctor fix` (the bead writes `doctor --fix`) | 6, 10 | hand-run | human |
| `initiative adopt`, `initiative release` | 23, 24 | hand-run | adopt: human, and two prompts (`luffy/prompts/triage.md:132`, `robin/prompts/discussion.md:63`); release: human only |
| "retire" | 25, 26 | hand-run | there is no `retire` verb. `bd.Retire` is reached by `duplicate` (`main.go:2363`) and, inside `SupersedeDefog`, by `supersede`. |
| `duplicate` | 25 | hand-run | human (`main.go:277`), and three prompts (`luffy/prompts/triage.md:180`, `nami/prompts/charting.md:128`, `robin/prompts/discussion.md:59`) |
| `checkup <bead>` | 3, 4, 21 | hand-run | human; it launches a session |
| `signal triage` | 1, 2 | not listed | human; a Launch invoker (ADR 0423 §3) |
| `signal new`, `surgery new` | 13; 17, 18 | not listed | human; Chopper's prompt also lists `signal new` |

Doc path: `apps/mugicrew/docs/research/root-write-sites-and-the-claim-or-lock-each-runs-under.md`.

## Open questions / gaps

- **The ten rows that name no serializer (14, 15, 16, 17, 18, 23, 24, 25, 26, 27) are
  unruled.** For each, the grilling "What write class does each root read-then-write site
  under no claim take?" picks a claim, the land lock, an accepted race, or ADR 0423 §1's
  exclusion.
- **Is a verb a session runs under its own claim "inside the contract" when it writes a
  bead that claim is not on?** ADR 0423 §1 says the same verb run "inside a launched,
  claimed session […] is inside the contract, serialized by that session's claim". Rows
  9, 14, 15, 19, 20, 23, 25 and 26 write a sibling, a parent, an Initiative member or a
  new bead's guard, not the claimed bead. No primary source says whether that claim
  serializes them.
- **Does ADR 0423 §1 cover `initiative adopt` when a session runs it?** ADR 0438 §2 calls
  `mugicrew initiative adopt` and `release` "outside the contract already (ADR 0423 §1)",
  but ADR 0423 §1 lists only `reconcile` and `pivot raise`, and two prompts tell a session
  to run adopt (row 23). The same question holds for `duplicate` (row 25).
- **Rows 23 and 24 pass a nil Serializer to `core.SetField`**, which the fake refuses
  (`bd/bdtest/bdtest.go:944,973`). No primary source says what the shell verbs pass once
  the root's tests seed a `bdtest` graph.
- **Is `bd supersede` in the commutative class?** `Core.Supersede` takes no Serializer
  (`bd/core.go:40`), but the `Core` doc comment's commutative list names "AddEdge,
  RemoveEdge, AddLabels, AddComment, Close" (`bd/core.go:17`) and neither ADR 0070 §1 nor
  ADR 0380 §1 lists it. Rows 25 and 26 rest on it.
- **Row 6 is outside the bd package entirely.** `doctor fix` executes the `bd` binary
  (`doctor.go:88-93,409-413`). Whether the Chart's "the root reaches bd only through
  bd.Core" covers it, and `doctorBD`'s reads (`doctor.go:63-64`), is not answered by the
  Chart body: it names `doctorActor` as a bootstrap seam and says nothing of these.
- **Row 20's guard is wider than its lock's other holders.** `FinishChart` reads the
  Chart's children under the land lock, but those children close under their own claims
  with no lock. Whether a child opened between the read and the stamp matters was not
  traced.
- **Row 27's `chart:defogged` remove runs with no lock** while row 20's add runs under the
  land lock (`bd/rework.go:145`; `bd/chart.go:143`). Both are commutative label calls; I
  did not trace whether an add and a remove can race on one Chart.
- **The §7 seams were not traced.** `luffy`, `zoro`, `jira`, `withdraw`, `dispatch`,
  `chopper`, `remnant`, `rebase`, `session`, `franky`, `loop` and `tui` each make bd
  writes on a root verb; their classes, and whether any takes the land lock, are not in
  this table. The Chart's Out-of-scope leaves most of them to the Initiative's last phase.
- **Agent sessions' own `bd update` calls** are named as other writers from prompt text
  only. I did not survey every prompt and crew doc for bd writes.
- **Who runs a verb is read from prompts and usage text.** Nothing in the code stops a
  human running a "crewmate" verb or a session running a "hand-run" one, except `rebase`'s
  refusal (`rebase_verb.go:21-25`).
- **Not exercised.** I ran no seeded test and nothing against bd. Each row comes from
  reading the code path only.
