# ADR 0486: A claim is one sync cycle won by its push, a release syncs after it, and each Device publishes its Liveness record in the cycle

Status: Accepted
Date: 2026-12-10

Chart mc-wuaek.20, Spec mc-wuaek.21 (D1, D3-D7, D12). Amends ADR 0446
(mugicrew-a-sync-hold-stops-dispatch-only…) §2 and ADR 0471
(mugicrew-a-sync-dials-its-remote-through-a-sync-relay…) §5. The put-back of a
lost claim is ADR 0484 and the readings are ADR 0485.

## Context

Two Devices that share one Bead Graph could both claim one open bead between
syncs: a claim was bd's local status CAS (ADR 0052), checked against each
Device's own copy. A release reached the other Device only on the timer, and a
Device could not tell whether a claim held elsewhere had a live session. The
"one Device at a time runs the loop" limit only asked the human to keep it.

## Decision

1. **On a graph with a sync remote a claim is one sync cycle** under
   `sync.lock`: pull, bd's status CAS, push. It counts only when its push wins
   (a **Refereed claim**), and dispatch or launch follows only a won claim.
   Outcomes: won, lost, held (lock), no remote, failed.
2. **A lost CAS** (bd exit 13, or exit 1 with "cannot reassign ... held by")
   leaves the cycle running to its end. **A push rejected as behind** puts the
   row back (ADR 0484), then re-runs pull, CAS and push, three tries in all
   inside one lock hold; the third rejection is lost and ends `sync.failed`,
   class transient.
3. **Fail closed.** An unreachable remote, a conflicted pull or a failed repair
   takes no claim: AFK skips to the next tick, a HITL launch refuses with one
   line. A graph with no sync remote keeps bd's local CAS, unchanged.
4. **Lock waiting.** An AFK claim and the timer try `sync.lock` once and skip;
   a HITL claim and a release poll it every 50 ms (HITL up to 60 s, then
   refuse; a release under Auto's bound). This amends ADR 0471 §5: a held lock
   no longer always does nothing.
5. **Claim sites.** Loop and TUI run-now (after the per-effort hold), the TUI
   launch, the triage verb and `mugicrew checkup` take the one seam. Withdraw's
   and cancel's claim-before-close and a Surgery's filing claim do not. A
   claiming HITL launch refuses under a sync hold with the hold's one-line why;
   reattach and resume do not check it. This amends ADR 0446 §2.
6. **Release sync and stamp.** `bd.Close` and `bd.Unclaim` run a best-effort,
   bounded sync after bd returns (trigger release), dropping its outcome. Every
   cycle that ends Synced writes its start time to `sync.stamp` beside
   `sync.lock`, under the lock. A release skips once it holds the lock if the
   stamp is not before the release's write; a burst collapses into one cycle.
   The loop's and the TUI's timers skip when the stamp is under 150 s old. A
   claim never reads the stamp.
7. **The Liveness record's store.** A mugicrew-owned table
   `mugicrew_liveness(device, written_at, claims)` beside the Work log, created
   lazily from one frozen DDL, outside `dolt_ignore`, with no foreign key. Only
   its own Device writes its row, so every merge is clean.
8. **The writer.** Every sync cycle upserts the row in its pre-pull commit, so
   it rides that cycle's push. The claims listed are this Device's HITL claims
   with a listed tmux session or a held per-bead launch lock (ADR 0440), and its
   AFK claims ADR 0391's orphan reading does not call orphans. A cycle that
   cannot read local liveness writes no row, never a partial list. Graphsync
   takes the reader as an injected function.

## Consequences

- Both Devices may run the loop. install.md and doctor drop the one-loop limit;
  doctor's Devices row warns when another Device's record is stale while it holds
  claims.
- An idle Device makes at most 288 sync cycles a day, each committing once.
- Releasing another Device's claim stays the human's call (ADR 0240 §4). (Amended by ADR 0492 (mugicrew-another-device-s-claim-on-a-bead-with-no-branch…): a no-session claim on a bead with no branch is released or handed over, refereed and reading-gated.)
