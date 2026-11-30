# ADR 0462: session write sites are ruled per site, and the backstop takes its caller's hold or an accepted race

Status: Accepted
Date: 2026-11-30

Amends:
- ADR 0459 (mugicrew-root-read-then-write-sites-are-ruled-per-site…) §5, whose
  accepted-race pin accepts this ADR's literal and keys each site by its ADR;
- ADR 0438 (mugicrew-tui-keypress-writes-are-ruled-per-site…) §4, the same pin.

Chart mc-5bg93.39 (session reaches bd only through bd.Core, its tests seeding a
bdtest graph), settled by its grilling mc-5bg93.39.5. The research doc
`docs/research/session-write-sites-and-the-claim-or-lock-each-runs-under.md`
lists 22 bd writes in `session`. Six touch a bead other than the session's own
bead or its Drafts, and five name no serializer. Row numbers below are that
doc's.

## Context

ADR 0459 §1 holds here unchanged: a session's claim serializes only its own
bead and its own Drafts. Two facts shape the own-bead rows. First, `HitlRun`
runs `settle`, which releases the claim, before it runs `Backstop`, so a HITL
effort's backstop writes run under no claim. Second, the backstop often writes
a bead its tail has already closed, and `UnderClaim` cannot name a claim on a
closed bead (the fake requires `in_progress`). An AFK effort's dispatcher hold
(ADR 0154) stays live across that close.

`bd.Core`'s `AddEdge`, `RemoveLabel`, `AddComment`, `AppendNotes` and `Close`
take no Serializer, so a commutative ruling passes nothing in code. Only the
`Create`, `SetField`, `Reopen`, `Delete` and `UnsetMetadata` sites name a class.

## Decision

1. **Every session write is ruled in §3**, whichever bead it writes. A new
   session read-then-write is a defect until this table is amended.
2. **`Backstop` takes a Serializer from its caller**, and its own-bead
   read-then-writes run under it. AFK dispatch passes
   `bd.UnderHold(b.ID, func() bool { return liveness.Holding(b.ID) })`, the
   hold it already passes to its Draft delete (`dispatch/dispatch.go`).
   `HitlRun` passes `bd.AcceptedRace("0462", "3: hitl backstop after settle")`.
   The claim is released by then, and the only competing writer of a HITL
   effort bead's status is a human's hand close or reopen.
3. **The rulings.**

   | Row | Site | Class |
   |---|---|---|
   | 2 | `PublishDrafts`' batch: the host Checkpoint's `blocks` edge, the pivot's `related` edge, a merged-into pivot's lineage edge | atomic batch (ADR 0070 (mugicrew-one-bd-write-rule) §1), each edge filtered by a `HasEdge` read. A racing duplicate fails the batch, and a retry converges. Nothing is passed. |
   | 5 | `surveyDone`'s `chart:defogged` remove on the parent Chart | commutative single call decided by a read, moved from the raw `bd update --remove-label` to `Core.RemoveLabel`. While the Survey's fog Drafts are unclosed the Chart cannot drain, so `FinishChart`'s add cannot interleave. `ReworkApproval`'s remove gives the same end state. |
   | 6 | `postMerges`' evidence comment on a merged-into pivot | commutative single call decided by a marker read. The marker names the creator, so only that creator's publish writes it. Nothing is passed. |
   | 14 | `waitOnRewrite`'s `blocks` edge to a Checkpoint's Conflict | commutative add-if-absent. A Conflict that closes meanwhile leaves the edge on a closed bead, which blocks nothing. |
   | 15 | `carryStranded`'s stranded-commits Signal create (title guard, then placement) | accepted race, `AcceptedRace("0462", "3: stranded signal placement")`, passed by `session/stranded.go` to `SpawnOffshootSignalTitledUnder`. This is `signal offshoot`'s shape (ADR 0459 §3). The title guard's other writers (any `signal offshoot` from the bead) take no lock, and a HITL backstop holds no claim. The worst case is one duplicate Signal, which triage sees. |
   | 16, 18 | `DropDraftsWith`'s Draft `Delete` and `raise_merges` `UnsetMetadata` | one Serializer from the caller, used by both calls. `Start`, `Drop`, the TUI discussion drop and `signal triage` pass `UnderClaim(b.ID)`. Withdraw's cleanup passes `AcceptedRace("0462", "3: withdraw cleanup")`: it runs over a closed set, where no claim exists and a closed creator has no other writer of its Drafts or that key. This ends row 18's nil. |
   | 17 | `carryToRemnant`'s `AppendLines` on the Remnant | the land lock, inside `bd.AppendLines` (`bd.WithLandLock`). The session passes nothing and never wraps it, because the lock is not reentrant. |
   | 19 | `surveyDone`'s `stamp removed at settle` notes line | `Core.AppendNotes`, a single commutative call. The `HasBodyLine` read only skips a duplicate. The whole-field notes rewrite over the raw CLI goes, and with it the risk of losing a line the agent appended. |
   | 20 | `offPin`'s repin of the bead's description | `Core.SetField(id, Description, body, s)` under §2's Serializer. It is AFK only, so it is the hold. |
   | 21 | `reopenIfClosed` and the backstop's other reopens | `Core.Reopen(id, s)` under §2's Serializer, no longer the raw CLI. |

   Row 22 is not a session site. `OpenFallbackMR`'s Approval lines are
   jinbe's, written under the land lock through `editShared` (ADR 0430
   (mugicrew-jinbe-s-multi-writer-bodies-take-the-land-lock…) §1).

   The other rows need no ruling. Row 1 is a CAS. Rows 3, 4 and 7–13 are
   commutative single calls on the session's own bead or its Drafts.
4. **The accepted-race pin widens and names its ADRs.** The test in `bd`
   (`accepted_race_test.go`) checks the ADR argument against a list of
   accepting ADRs (`0438`, `0459`, `0462`) instead of two hard-coded literals.
   Each site is keyed `<file>: <adr> <section>`, so two ADRs' `"3: …"`
   sections cannot stand in for each other. The list gains this ADR's three
   sites, in `session/stranded.go`, `withdraw/cleanup.go` and
   `session/hitlrun.go`. A new use still fails until an ADR and that list are
   amended.

## Considered options

- **Row 15 under `UnderClaim(b)`.** It fails for a HITL backstop, whose claim is
  released, and for a closed bead.
- **Row 15 under the land lock inside the helper.** The title guard's other
  writers do not take the lock, so it would close only the
  backstop-against-backstop half.
- **Reorder `HitlRun` to run the backstop before `settle`, under the claim.** It
  still fails on a bead the session already closed, and it changes a settled
  exit order.
- **An accepted race for every backstop write, AFK included.** It would throw
  away a hold that really serializes the AFK case.
- **Only the minimal widening of the pin.** With three ADRs naming `"3: …"`
  sections, a key without the ADR could let one ADR's site pass for
  another's.

## Consequences

- `session` no longer reaches the raw CLI for rows 5, 19, 20 and 21, so its
  tests can run on the sealed floor.
- `Backstop`'s signature gains a Serializer. Dispatch's `backstop` seam and its
  stub in dispatch's `TestMain` change with it.
- `DropDraftsWith` (and `DropDrafts`) take a Serializer, and their callers in
  `tui`, `withdraw` and the root pass one.
- The unserialized `bd.ClearMetadata` loses its last caller and drops, as the
  Chart's Destination says.
