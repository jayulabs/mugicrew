# ADR 0430: jinbe's multi-writer bodies take the land lock, and a closed bead skips its marker cleanup

Status: Accepted
Date: 2026-11-17

Amends: ADR 0380 (mugicrew-the-bd-core-types-its-write-class…) §3. Its three
roles for a claim (predecessor, container, creator) say nothing about a
handler writing the body of a bead it does not hold: a child writing its
container, or a sibling writing a sibling.

Chart mc-5bg93.18 (jinbe reaches bd only through bd.Core, its tests seeding a
bdtest graph), settled by its grilling mc-5bg93.18.6. The research doc
`docs/research/jinbe-spawn-sites-and-the-claims-that-serialize-them.md` (§4-§7)
found jinbe writes that run under no claim on the bead they write.

## Decision

1. **A bead body that more than one jinbe handler writes is written under the
   land lock, whoever writes it, the owner included.** Each such write is a
   whole-description read-then-write, so the risk is a lost update, not just
   a stale line. The serializer is `bd.WithLandLock`'s token, which is also
   what `AppendLines` (Remnant) and `EditChartBody` (Chart) use. The bodies
   are:
   - the container (Checkpoint or Chart): its own `Rate limited:` marker,
     `Close-outs due/failing:` from a Landing or MR Watch, their clearing on
     a closed container, and a Landing's `Anchor:` pin;
   - an MR Watch: its own lines and the Landing's MR link and fact lines;
   - a closed Forge Review: mark and award lines from a Landing or a Watch;
   - an Approval waiting on undraft: `closeApprovalApproved` from a Watch or
     from the Checkpoint's `closeWaitingApprovals`.

   Every one of these writes goes through one jinbe helper, so the list
   above lives in one doc comment and tests assert the lock token in one
   place. A body with one writer stays `UnderClaim` on its own bead. The land
   lock is only taken inside git's own operations, never around a jinbe
   callback, so the helper never nests it.
2. **A closed bead's marker cleanup is skipped.** `holdRateLimited` runs on
   the tick-start copy after a pass that may have closed the bead (Landing,
   Rollback, MR Watch). The marker write's re-read returns without writing
   when the bead is `closed`: a closed bead's `Rate limited:` line is moot.
   So every remaining marker write runs while the bead's own claim counts.
   One rule covers all three kinds, though only the Rollback and the Watch
   could take the dispatcher hold, and the Landing's reconcile child never
   inherits it (ADR 0154).

## Consequences

- `ClearHolds` needs no Serializer. Its only bd write is a close, which is in
  ADR 0070 (mugicrew-one-bd-write-rule) §1's commutative class, so it sits
  inside the contract, not as an exclusion. Either close reason may win
  against a concurrent guide close. Both reasons say the hold is done.
- `OpenApprovalMR` derives `UnderClaim(approval.ID)` internally, because
  every caller holds the Approval's claim. Its signature and luffy's seam are
  unchanged. `ApprovalMRDraft` writes nothing to bd.
- A hand-run `mugicrew reconcile` on a jinbe kind is outside the contract per
  ADR 0423 (mugicrew-hand-run-verbs-and-the-initiative-ref-race…) §1.
  `Jinbe.Run` and its four reconcile entry points document this, noting that
  the dispatch child of a Checkpoint or Landing runs the same verb under its
  parent's claim and stays inside the contract.
- Races between two *held* claims are a separate question: a landed
  Checkpoint and its open Landing, a Landing and an Approval spawning the
  container's MR Watch, a Landing born mid-Watch-tick. The Checkpoint's
  writes to its Landing's body fall under it too.

## Considered options

- **Only the foreign write takes the land lock, and the owner keeps its
  claim.** The lock and the claim don't exclude each other, so the pair
  stays unserialized.
- **Last write wins, documented outside the contract.** It accepts a lost
  `Close-outs` or `Rate limited:` line, which the loop acts on.
- **A new "child" role naming the writer's own claim.** That claim doesn't
  exclude the container's other writers.
- **`UnderHold` for the post-close markers.** It works for the in-process
  Rollback and Watch but not for the Landing's child, which leaves two rules
  where one does.
