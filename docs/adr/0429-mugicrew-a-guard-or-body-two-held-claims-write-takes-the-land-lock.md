# ADR 0429: a guard or body that two held claims write takes the land lock

Status: Accepted
Date: 2026-11-17

Amends: ADR 0430 (mugicrew-jinbe-s-multi-writer-bodies-take-the-land-lock…) §1,
widening it from bodies to spawn guards, and from writers under no claim on the
bead to writers under two different held claims.

Chart mc-5bg93.18 (jinbe reaches bd only through bd.Core, its tests seeding a
bdtest graph), settled by its grilling mc-5bg93.18.7. The research doc
`docs/research/jinbe-spawn-sites-and-the-claims-that-serialize-them.md` §6
items 1, 3 and 4 found guards and bodies written under two different held
claims. Naming either claim serializes neither pair.

## Context

The verdict does not keep these writers apart. A landed container is runnable
with its Landing still open: the Checkpoint arm returns its land action on the
trailer before it checks for an open Landing (`loop/verdict.go:497-499`), and
the Chart arm has the same shape (`:476-483`). A Landing is a paced leaf with
no gate on its container. The dispatcher's flock and the bd claim are both per
bead, and each handler runs in its own detached tree, so a container and its
Landing can run in the same tick.

## Decision

1. **A guard or body written under two different held claims is written under
   the land lock by every writer.** That is ADR 0430 §1's rule and helper, now
   applied to these:
   - **the Landing's body**, from the Landing and from its landed container's
     roll-forward (the `Rate limited:` marker on the Landing);
   - **the stale-pin offshoot Signal guard** on the Landing (the read of its
     up discovered-from Signals, then the create): `FlagStalePin`'s `signal`
     func runs inside `WithLandLock` in jinbe's `closeLanded` and
     `landedClose` and in nami's Chart land path;
   - **cp's MR Watch guard**: `spawnMRWatch`, from a Landing's pending land and
     from `OpenApprovalMR` under an Approval's claim;
   - **cp's Forge Review guard**: `forgeReviewArm`'s spawn, from a Landing and
     from an MR Watch that read no open Landing before the Landing was born.

   Each lock is taken only after `lg.land` and the other git operations have
   returned, never around them, so it never nests.
2. **nami's Chart land path takes the lock as well.** Its stale-pin `signal`
   func (`nami/nami.go:694`) and its `holdRateLimited` on the Landing change
   in this Spec. A lock only one side takes serializes nothing.

What remains duplicated is idempotent: `closeLandedMR`'s Forge close, the
`LandLanded` event, the Landing's close, and `finalCloseOut`'s
line-deduplicated notes append (which belongs to the offshoot Signal per ADR
0428 (mugicrew-jinbe-phase-five-stops-short…)).

## Considered options

- **The verdict's exclusion is enough.** It is not, once the trailer has
  landed, and the MR Watch's read-then-skip on open Landings leaves a one-tick
  window.
- **The container claims its Landing first** (`bd.Claim(l.ID)` as a CAS,
  deferring a tick when the claim is held). It excludes the whole segment, but
  it adds a new pattern (a container claiming its child) and makes the
  dispatcher log `claim.failed` noise. Locking each write keeps one rule.
- **The Landing yields to a landed container.** A Checkpoint can be blocked by
  an Errand its Landing filed (a pipeline hold), and then nothing would close
  the Landing.
- **The MR Watch re-reads the Landings before it spawns.** This only narrows
  the window.
