# Withdraw, jira, contexts, robin and sanji write sites: the claim or lock each runs under, and which touch a bead other than the one held

Status: Research (input to the grilling "What write class does each withdraw, jira and contexts write to a bead other than its own take?" and the Spec of Chart "withdraw, jira, contexts, robin, sanji and the last tui and root bindings reach bd only through bd.Core, with a module-wide bd var scan", mc-5bg93.47)
Date: 2026-11-30
Bead: mc-5bg93.47.3

## Purpose

This is the per-site write table for the `withdraw`, `jira`, `contexts`, `robin` and
`sanji` packages (`apps/mugicrew/{withdraw,jira,contexts,robin,sanji}/*.go`, non-test),
in the shape of `docs/research/loop-chopper-brook-write-sites-and-the-claim-or-lock-each-runs-under.md`.
For each bd write these packages make, directly or through a bd helper, it records:

- the site (file:line) and the bd call;
- its caller: a CLI verb, a TUI keypress, or a crewmate running in a claimed session or
  dispatch;
- what is held when it runs: withdraw's fence (liveness holds plus status-CAS claims), a
  claim the caller's session or dispatcher holds, or nothing;
- the helper's body, and whether it reads first;
- which bead it touches: one the caller holds or fenced, or another one.

It also answers whether a liveness hold counts as a Serializer under ADR 0070
(mugicrew-one-bd-write-rule) and ADR 0438 (mugicrew-tui-keypress-writes-are-ruled-per-site…).

It rules nothing. The grilling rules each site.

Method: I read the code at this effort branch's tip, `f708e967`. Paths are relative to
`apps/mugicrew/`. I ran nothing against bd and ran no test.

## 1. The rule, the Serializer kinds, and the five packages' bd seams

- **The write classes.** `bd.Core`'s doc comment: "a commutative or idempotent write takes
  none either (AddEdge, RemoveEdge, Supersede, AddLabels, AddComment, Close)"; "a single
  insert takes none (Create), or the Serializer of its read-then-create (ADR 0413)"; "a CAS
  write takes its guard (Claim, Unclaim)"; "a read-then-write takes the Serializer it runs
  under (SetField, Delete, Reopen)" (`bd/core.go:14-21`). ADR 0070 §1: "a read-then-write
  that names its serializer … A site with none is a defect." ADR 0103 amends the list to
  "the claim on the container, the predecessor or the creator bead, or the land lock"
  (`docs/adr/0103-mugicrew-sibling-races-become-container-steps-and-locked-chart-edits.md:63-65`).
- **The four Serializer kinds.** ADR 0380 (mugicrew-the-bd-core-types-its-write-class…) §3:
  `bd.UnderClaim(id)`; a lock token minted by `bd.WithLandLock`; "the effort's dispatcher
  hold, ADR 0154 (mugicrew-the-dispatcher-holds…), minted from its `liveness.Hold`"; and
  ADR 0438 §3's accepted race. In code: `ClaimSer`, `LockSer`, `HoldSer`, `AcceptedRaceSer`
  (`bd/core.go:183-235`). The fake checks `ClaimSer` against an `in_progress` bead assigned to
  the test actor, `LockSer` and `HoldSer` by `Live()`, and accepts `AcceptedRaceSer` with no
  check; a nil Serializer fails (`bd/bdtest/bdtest.go:964-988`). The real cli ignores every
  Serializer (`bd/core.go:457,472`).
- **The helpers these packages reach:**
  - `bd.ListAll` = `core.List(Query{All: true})`, a read (`bd/bd.go:446`);
  - `bd.ForceCloseAll` = `core.Close(ids, reason, true)` (`bd/pivot.go:437`), one
    `bd close <ids…> --force --reason` (`bd/core.go:440-451`);
  - `bd.Claim` = `core.Claim(id, "open")` (`bd/succession.go:1433`), one
    `bd update --if-status open --status in_progress --assignee <actor>` (`bd/core.go:430-433`);
  - `bd.Unclaim` = `core.Unclaim(id, Mine())` (`bd/succession.go:1550`), one
    `bd unclaim --if-assignee` (`bd/core.go:435-438`);
  - `bd.ReleaseChain(head)` = `ReleaseChainUnder(head, nil)`: `ListAll`, refusal checks, then
    `core.SetField(head, ParentField, "", s)` with `s == nil` (`bd/initiative.go:90-113`);
  - `bd.Drafts(creator)`, a read (`bd/draft.go:64`);
  - `session.DropDraftsWith(b, s, …)`: `bd.DeleteDrafts(b.ID, s)` then
    `bd.ClearMetadataUnder(b.ID, luffy.RaiseMergesMeta, s)` (`session/tmux.go:686-696`);
  - `bd.CarrierOf(ref)` = `core.List(Query{ExternalRef: ref, …})`, a read (`bd/bd.go:359-373`);
  - `bd.NewSignalWithRef` = `run(unparentedArgs(…)...)` (`bd/bd.go:192-194`): **the raw CLI**,
    `var run` (`bd/bd.go:25`), one `bd create … --external-ref` (`bd/bd.go:109-122`), not
    `core.Create`;
  - `bd.Retire(old, newID, reason)`: `Show(newID)`, `Show(old)`, `core.Close([old], reason,
    true)` when old is unclosed, then `Supersede(old, newID)` (`bd/pivot.go:258-272`), which
    reads old's edges, may `core.RemoveEdge`, then `core.Supersede` (`bd/pivot.go:232-249`);
  - `bd.StampRepo(id, dir)` = `core.AddLabels(id, "repo:"+dir)` (`bd/succession.go:453`).
- **The seams the packages bind.** withdraw: `listAll`, `forceClose`, `acquire`
  (`liveness.Acquire`), `casClaim`, `unclaim`, `releaseChain`, `required`
  (`withdraw/withdraw.go:190-203`); `bd.Drafts` (`withdraw/inventory.go:177`); `dropDrafts`
  (`withdraw/cleanup.go:49-53`). jira: `NewSignalWithRef`, `CarrierOf`, `Retire`
  (`jira/intake.go:11-15`). contexts: `ShowBead = bd.Show` (`contexts/contexts.go:95`),
  `addStamp = bd.StampRepo` (`contexts/contexts.go:156`). robin: `showBead = bd.Show`
  (`robin/robin.go:100`). sanji: `showBead = bd.Show` (`sanji/sanji.go:22`).

## 2. The site list, and how it was built

`grep -nE 'bd\.[A-Z]\w*'` over the non-test files of the five packages, plus each seam of §1
followed to its call sites, gives 12 rows. Reads only, named so the list is closed:
withdraw's `PlanOf`/`plan`/`landingRefusals` ("Building one writes nothing", 
`withdraw/withdraw.go:70-72`), `takeInventory` (`withdraw/inventory.go:174-187`), `failed`'s
re-read (`withdraw/withdraw.go:620-637`); jira's `Open`/`View` (acli, no bd,
`jira/jira.go:28-47`); contexts' `Owner`, `RepoDirOf`, `Focus*`, `Drift`, `PauseNote`
(`contexts/contexts.go:56,101-113,199-231,296`).

**robin and sanji make no Go bd write.** robin's only bd call is the `showBead` read in
`launchPrompt` (`robin/robin.go:100-119`); sanji's is the `showBead` read behind the focus
line (`sanji/sanji.go:22,48`). The package docs agree: sanji "is pure-prompt — the launched
agent crafts every bd/git command" (`sanji/sanji.go:6-8`). Robin's prompt tells the agent to
run `bd update <id> --title … --notes …` and `bd close <id>` (`robin/robin.go:77-90`); those
are agent-session writes on the discussion's own bead, not Go sites, and are not traced here.

Not bd writes, so outside the table: cleanup's `killTmux`, `dropTree`, `repo.DeleteBranch`
(`withdraw/cleanup.go:93-96,126,163`) and the event-log records.

## 3. Callers and what each holds

- **withdraw.** `Withdraw` and `Cancel` both reach `run` (`withdraw/withdraw.go:338-349`).
  Callers: `mugicrew withdraw` (`main.go:2271,2280-2300`), `mugicrew initiative cancel`
  (`main.go:2272,2455-2460`), the TUI's withdraw dialog (`tui/xdialog.go:89-91,228`) and cancel
  dialog (`tui/canceldialog.go:40-41,287`). Every caller passes `LiveOpts` and holds no claim
  of its own (`main.go:2286`; `tui/xdialog.go:105-111`). The bead-lifecycle table calls the
  actor "the human" (`docs/bead-lifecycle.md:64`) — prose, cited only for the caller list.
- **The fence.** `run` takes `fence(p.Set)` after the plan's refusals and before any write
  (`withdraw/withdraw.go:370-385`): first `acquire(b.ID)` (`liveness.Acquire`) on every bead
  of the set, then `casClaim(b.ID)` on each bead that is `open` and HITL
  (`withdraw/withdraw.go:545-573`). A held bead (EWOULDBLOCK/EINTR) or a CAS mismatch
  (`bd.ErrClaimedSince`, `*bd.HeldError`) returns as `blocked` and refuses. Then `run`
  re-reads the graph and in-flight table and re-plans "under the fence"; a changed set fails
  (`withdraw/withdraw.go:386-409`). The holds are released only after close and cleanup:
  "D6: close → cleanup → release, so no claim lands on a bead mid-cleanup"
  (`withdraw/withdraw.go:478-479`). The CAS claims are never undone on success: "the CAS
  claims stay (their beads are closed)" (`withdraw/withdraw.go:575-580`).
- **What the hold is.** `liveness.Acquire` takes the exclusive flock on
  `<BEADS_DIR>/mugicrew-efforts/<id>.lock` and registers it, so `liveness.Holding(id)` reports
  it (`liveness/liveness.go:168-203,176-181`). It is the same call `dispatch.Claim` makes
  before `bd.Claim` (`dispatch/dispatch.go:603-613`), so a dispatcher cannot claim a fenced
  bead, and the fence cannot take a bead a dispatcher holds.
- **jira.** `Intake` runs from `mugicrew intake jira <KEY>` only (`main.go:1858-1868`), with no
  claim, no lock and no hold.
- **contexts.** `StampCut` is bound by luffy (`luffy/triage.go:982`) and zoro
  (`zoro/zoro.go:177`) and runs at three sites:
  - `reconcileSignal`, "under the Signal's claim (bd.UnderClaim), which the triage session
    holds" (`luffy/triage.go:604-607,691`); target is the Chart successor, a Draft by the
    Signal (`luffy/triage.go:579-588`);
  - `Escalate`, under the pivot's claim (the new Chart's create passes
    `Serializer: bd.UnderClaim(pivotID)`, `zoro/sweep.go:123-133,142`); target is the new
    Chart, `DraftedBy: pivotID`;
  - `reconcileSpec`, "under the Spec's claim, which its dispatcher takes"
    (`zoro/zoro.go:275-277,335`); target is the Checkpoint successor, which carries no
    `DraftedBy` (`zoro/zoro.go:152-161`).
  A hand-run `mugicrew reconcile` reaches the same code under no claim, outside the contract
  (ADR 0423 (mugicrew-hand-run-verbs-and-the-initiative-ref-race…) §1; `luffy/triage.go:606-607`;
  `zoro/zoro.go:276-277`).

Columns below: **Caller** is the CLI verb, TUI keypress or crewmate. **Held** is what is held
at the write. **Bead** is fenced/held (in the fence's set, or the caller's own) or other.

## 4. CAS-guarded single calls

| # | Site | Caller | Held | Helper body | Bead | Class |
|---|---|---|---|---|---|---|
| 1 | `fence`: `casClaim(b.ID)` on each open HITL bead of the set (`withdraw/withdraw.go:560-571`) | `mugicrew withdraw`, `initiative cancel`, TUI withdraw/cancel | the fence's liveness holds on every bead of the set, all taken first (`:550-559`) | `bd.Claim` = `core.Claim(id, "open")` (§1) | fenced: a set member | **CAS** on `status = open`. A mismatch refuses the verb, it does not retry (`:565-566`). |
| 2 | `dropExcept`: `unclaim(id)` for each CAS'd bead not in `skip`, "best effort" (`withdraw/withdraw.go:603-611`), reached from `drop` on every refusal or failure before the close (`:374,378,388,393,402,407,412,416,421`) | as row 1 | the fence's holds (released after, `:610`) | `bd.Unclaim` = `core.Unclaim(id, Mine())` (§1) | fenced: the beads row 1 claimed | **CAS-guarded release** (`--if-assignee`). The error is dropped: "a bead that did not revert is a bd fault to surface by hand" (`:608`). |
| 3 | `dropAfterClose`: `listAll()` re-read, then row 2's `unclaim` on each CAS'd bead the re-read finds **unclosed**; a failed re-read unclaims all (`withdraw/withdraw.go:585-601`), reached after a failed `forceClose` (`:447,457,463`) | as row 1 | the fence's holds | `ListAll`, then `bd.Unclaim` | fenced | **read-then-CAS**: the read only picks which beads skip the unclaim, because "bd close is not atomic and bd unclaim resets a bead to open, so a CAS'd bead a re-read finds closed stays closed" (`:585-587`). Each unclaim is still guarded by `--if-assignee`. |

## 5. Single commutative or idempotent calls

| # | Site | Caller | Held | Helper body | Bead | Class |
|---|---|---|---|---|---|---|
| 4 | `run`: `forceClose(errands, "withdrawn: "+target)` for a cancel's member Errands and a withdraw's swept and before-closed Errands (`withdraw/withdraw.go:437-450`) | as row 1 | the fence: holds on all, CAS claims on open HITL members | `bd.ForceCloseAll` = `core.Close(ids, reason, true)` | fenced | idempotent force close, one call over many ids. bd close "is not atomic" (`:585`), so a failure may leave some closed. |
| 5 | `run`: `forceClose(rest, reason)` for the rest of the set, the target last unless a cancel (`withdraw/withdraw.go:451-460`) | as row 1 | as row 4 | as row 4 | fenced | as row 4 |
| 6 | `run`: a cancel's `forceClose([]string{target}, "cancelled: "+o.Why)` on the Initiative, last and alone (`withdraw/withdraw.go:461-466`) | `initiative cancel`, TUI cancel | as row 4 | as row 4 | fenced: the Initiative | as row 4 |
| 7 | `StampCut`: `ShowBead(target)`, then `addStamp(target, dir)` when target carries no `repo:` stamp (`contexts/contexts.go:165-178`) | luffy `reconcileSignal`; zoro `Escalate`, `reconcileSpec` (§3) | the claim on the src bead (the Signal, the pivot, the Spec); none when hand-run | `bd.StampRepo` = `core.AddLabels(id, "repo:"+dir)` | **other: the target container**, a Draft of the claimed bead (Signal, Escalate) or a non-Draft Checkpoint successor (`reconcileSpec`) | a single label add, decided by a read. The read matters: "a second would hold it (bd adds, never replaces)" (`contexts/contexts.go:173`), so two racing stamps with different dirs would leave two `repo:` labels — not commutative in effect. Two racers with the same dir add the same label. Runs "BEFORE the cut" (`:161`). |

## 6. Read-then-writes and creates

| # | Site | Caller | Held | Helper body | Bead | Class |
|---|---|---|---|---|---|---|
| 8 | `run`: `releaseChain(h)` for each `--release` head of a cancel (`withdraw/withdraw.go:419-424`) | `initiative cancel --release`, TUI cancel | the fence's holds and CAS claims, **but on the set, which keeps released heads out** ("kept out of Set", `withdraw/withdraw.go:81`; `bd.CancelSet(target, all, p.Released...)`, `:234`) | `bd.ReleaseChain` = `ReleaseChainUnder(head, nil)`: `ListAll`, refusal checks (closed, not a member, Require Initiatives), `core.SetField(head, ParentField, "", nil)` (`bd/initiative.go:90-113`) | **other: the released head**, not fenced | **read-then-write with a nil Serializer.** The fake fails a nil (`bd/bdtest/bdtest.go:967-968`). ADR 0438 Consequences: "`AdoptChain` and `ReleaseChain` are shared with the shell verbs and with `withdraw`, which releases under its own fence. How the helpers take their Serializer is the Spec's to shape." The head itself is not under that fence. |
| 9 | `cleanup`: `dropDrafts(beads[b.ID], bd.AcceptedRace("0462", "3: withdraw cleanup"), …)` for each closed bead with Drafts (`withdraw/cleanup.go:136-146`), run before `f.release()` (`withdraw/withdraw.go:478-479`) | as row 1 | the fence's holds still taken; the creator is closed | `session.DropDraftsWith`: `bd.DeleteDrafts` (`core.Delete(ids, s)`) and `ClearMetadataUnder(…, RaiseMergesMeta, s)` (`session/tmux.go:686-696`) | Drafts of a fenced, now closed bead; the creator's `raise_merges` key | **already ruled: accepted race**, ADR 0462 (mugicrew-session-write-sites-are-ruled-per-site…) §3 rows 16, 18: "it runs over a closed set, where no claim exists and a closed creator has no other writer of its Drafts or that key." Pinned by `bd/accepted_race_test.go:46`. |
| 10 | `Intake`: `CarrierOf(ref)`, then `NewSignalWithRef(title, body, ref)` (`jira/intake.go:49-56`) | `mugicrew intake jira <KEY>` (`main.go:1868`) | nothing | `bd.CarrierOf` (a `core.List` read); `bd.NewSignalWithRef` = raw `run("create", …, "--external-ref", ref)` (`bd/bd.go:192-194`) | other: a new Signal | **a read, then an unguarded insert.** The read does not gate the create: the Signal is filed either way, and the read only decides row 11 (`jira/intake.go:49,58`). Two intakes of one key both file a Signal; each finds the carrier that existed before it filed. The create bypasses `bd.Core`, so the sealed floor refuses it (`bd/core.go:240-249`). |
| 11 | `Intake` → `Retire(id, carrier.ID, "duplicate: "+carrier.ID)` when row 10's read found a carrier (`jira/intake.go:58-63`) | as row 10 | nothing | `bd.Retire`: `Show(newID)`, `Show(old)`, `core.Close([old], reason, true)` if unclosed, then `Supersede` (edge reads, maybe `RemoveEdge`, `core.Supersede`) (`bd/pivot.go:232-272`) | the Signal row 10 just filed (closed), and a supersede edge to the carrier (other) | a **Show-then-force-close** plus an idempotent supersede. Every write is in ADR 0070's commutative class (Close, RemoveEdge, Supersede, `bd/core.go:17`); the reads only skip a write already done ("a re-run after a crash finds old closed and adds only the edge", `bd/pivot.go:253-255`). The decision it rests on, "a carrier exists", is row 10's unserialized read. |
| 12 | `run`'s re-plan under the fence (`withdraw/withdraw.go:386-409`), read as a pair with rows 4-6 | as row 1 | the fence | `listAll`, `plan`, `o.Reread` | the set | listed so the grilling can rule it: the fence turns the plan's read-then-close into a read under holds and CAS claims, then closes. No new write. |

## 7. Does a liveness hold count as a Serializer?

- **As a type, yes; as named, only for a dispatcher.** ADR 0380 §3 names "the effort's
  dispatcher hold, ADR 0154 (mugicrew-the-dispatcher-holds…), minted from its
  `liveness.Hold`", and its need came from dispatch's fail-path Draft delete "after that
  handler closed its own bead, so no claim is held by then"
  (`docs/adr/0380-…:39-44`). `bd.UnderHold(name, live)` mints it (`bd/core.go:224`); dispatch
  passes `bd.UnderHold(b.ID, func() bool { return liveness.Holding(b.ID) })` (ADR 0462 §2).
  The fake checks only `Live()` (`bd/bdtest/bdtest.go:978-980`).
- **withdraw's fence holds are the same lock.** `fence` calls `liveness.Acquire`
  (`withdraw/withdraw.go:194,551`), the call `dispatch.Claim` makes (`dispatch/dispatch.go:604`),
  and `Acquire` registers it so `liveness.Holding` reports it (`liveness/liveness.go:168-203`).
  So `bd.UnderHold(id, func() bool { return liveness.Holding(id) })` would be live for every
  fenced bead from the fence until `f.release()`. No file in `withdraw` mints one
  (`grep -nE 'UnderHold|UnderClaim|WithLandLock|AcceptedRace'` over `withdraw/*.go` non-test
  prints only `withdraw/cleanup.go:140`).
- **ADR 0070 does not name it.** ADR 0070 §1's serializer list, as ADR 0103 amends it, is
  "the claim on the container, the predecessor or the creator bead, or the land lock"
  (`docs/adr/0103-…:63-65`); the hold reaches the contract only through ADR 0380 §3, and only
  as the *dispatcher's*.
- **ADR 0438 does not rule withdraw.** Its §2 table rules eleven tui keypress sites; withdraw
  is not one of them. Its Consequences name withdraw once, as releasing "under its own fence",
  and leave the Serializer to the Spec (row 8). Its §1: "A new one is a defect until this list
  is amended."
- **The fence's hold does not cover what row 8 writes.** A released head is outside the set
  (§3), so no hold or claim is taken on it.
- **ADR 0423 §1** puts "a verb a human runs from their own shell" outside the contract; the CLI
  `mugicrew withdraw`, `initiative cancel` and `intake jira` are such verbs. The TUI dialogs
  reach the same `run`, and ADR 0438 §1 says a keypress is not a shell verb. Neither ADR says
  which of these two the withdraw act is.

No primary source says whether withdraw's fence hold is a Serializer for its own
read-then-writes.

## 8. Which writes touch a bead other than the one the caller holds

| Row | Bead | Caller | Held | Other writers | Class today |
|---|---|---|---|---|---|
| 7 | the target container's `repo:` label | luffy, zoro (claimed session or dispatch) | the src bead's claim | a re-run of the same cut; the stamp is also copied at create (`Repo: bd.RepoStampOf(…)`, `zoro/sweep.go:129`; `zoro/zoro.go:159`), which makes `StampCut` return early (`contexts/contexts.go:166`). Others not traced. | label add decided by a read; a second dir would leave two stamps |
| 8 | a released head's `parent` field | withdraw (CLI or TUI) | the fence, on other beads | `mugicrew initiative release`/`adopt`, the TUI adopt/release keypress (ADR 0438 §2: "accepted race") | read-then-write, nil Serializer |
| 10 | a new Signal carrying `jira-<KEY>` | `intake jira` | nothing | another intake of the same key; luffy's Initiative-ref create (ADR 0423 §2's accepted race spans "Initiatives across Signals") | read, then an unguarded raw-CLI insert |
| 11 | the carrier's incoming supersede edge | `intake jira` | nothing | not traced | idempotent supersede decided by row 10's read |

Rows 1-6, 9 and 12 write beads in the fence's set (or their Drafts); row 11's close writes the
Signal row 10 filed.

## 9. Row counts by class

| Class | Rows | Count |
|---|---|---|
| CAS-guarded single call (row 3 read-then-CAS) | 1, 2, 3 | 3 |
| single commutative or idempotent call | 4, 5, 6 | 3 |
| label add decided by a read, on another bead, under the src's claim | 7 | 1 |
| read-then-write, nil Serializer, on a bead outside the fence | 8 | 1 |
| already ruled: accepted race (ADR 0462 §3) | 9 | 1 |
| read then unguarded raw-CLI insert | 10 | 1 |
| Show-then-force-close and supersede, decided by an unserialized read | 11 | 1 |
| pair listed for the grilling (no new write) | 12 | 1 |

By package: withdraw 1-6, 8, 9, 12; contexts 7; jira 10, 11; robin and sanji none.

## Open questions / gaps

- **Is withdraw's fence hold a Serializer?** §7: it is the same flock as the dispatcher hold
  ADR 0380 §3 names, and `bd.UnderHold` would be live under it, but no ADR names a human
  verb's fence hold, and ADR 0438 §2 does not list withdraw. Unruled.
- **Row 8, `releaseChain` under the fence.** It passes a nil Serializer, which the fake
  refuses, and writes a head the fence does not hold. ADR 0438 leaves the Serializer to the
  Spec. Whether the cancel should fence the released heads, pass the land lock, or pass an
  accepted race is unanswered.
- **Row 10's duplicate intake.** Two concurrent `intake jira <KEY>` runs both file a Signal,
  and neither sees the other's as a carrier. No ADR accepts or rules this race; ADR 0423 §1
  places the verb outside the contract, and ADR 0459 §2 says "a hand-run site takes one class,
  whoever runs it".
- **Row 10's create bypasses `bd.Core`.** `NewSignalWithRef` calls the raw `run`
  (`bd/bd.go:192-194`), so a jira test on a bdtest fake hits the seal (`bd/core.go:240-249`).
  Moving it to `core.Create` with a `CreateSpec.ExternalRef` (the field exists,
  `bd/core.go:133`, rendered at `:407-409`) was not checked against the other `unparentedArgs` callers.
- **Row 7's read-then-add on another bead.** ADR 0459 §1 says a claim covers "its own bead,
  and the creates, deletes and publishes of its own Drafts". The Signal and Escalate targets
  are Drafts of the claimed bead; `reconcileSpec`'s Checkpoint is not (`zoro/zoro.go:152-161`).
  Whether a label add on the claimed bead's own Draft falls under its claim, and what covers
  the Checkpoint, is unruled.
- **Row 2's dropped error and `Mine()`.** The best-effort unclaim drops its error; whether
  `Mine()` always equals the `actor()` row 1 claimed with was not traced.
- **Rows 4-6 leave CAS'd beads with the withdrawer as assignee** after close
  (`withdraw/withdraw.go:575`); whether anything reads that assignee was not traced.
- **Robin's prompt-authored writes** (`robin/robin.go:79-89`) run in the agent session, not
  Go; under what claim the discussion session runs was not traced.
- **Not exercised.** I ran no seeded test and nothing against bd. Each row comes from reading
  the code path only.
