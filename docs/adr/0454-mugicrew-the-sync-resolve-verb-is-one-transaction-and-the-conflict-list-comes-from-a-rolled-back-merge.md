# ADR 0454: The sync resolve verb is one transaction, and the conflict list comes from a rolled-back merge

Status: Accepted
Date: 2026-11-29

Chart mc-wuaek.2 (a Bead Graph cloned and synced between Devices through a
named Dolt remote). Decided with the human in the prototype session
mc-wuaek.2.9, from the measurements in
`docs/research/one-transaction-conflict-resolve-beside-writers.md`. Amends
ADR 0446 (mugicrew-a-sync-hold-stops-dispatch-only…) §4 and §7.

## Context

ADR 0446 decided that `mugicrew sync --ours <ids> --theirs <ids>` resolves a
sync hold in one transaction, unmeasured, with a fallback verb if Dolt could
not do it. Run on two scratch clones:

- With autocommit off, a merge, a row pick per bead and the commit succeed in
  about 0.2 s. While the transaction is open, other connections see no merge
  and no conflict, and their bd writes succeed.
- A write that lands mid-transaction fails the commit only when it touches a
  row the transaction also writes. The failure is `Error 1213 (40001)` and
  leaves the Device clean.
- The same merge, rolled back, lists the conflict exactly and leaves nothing.
  The list by diff from the merge base also names beads that merge clean.

## Decision

1. **The one-transaction verb stands; the fallback is dropped.** The verb runs
   the statement sequence of the research doc's §2. The conflict is never in
   the working set other connections read.
2. **The order is fixed.** One connection: commit the working set, fetch, then
   with autocommit off the merge, the picks and `DOLT_COMMIT`; then the
   foreign-key relink. Then `bd recompute-blocked`. Then the push. The relink
   cannot move inside the transaction, because its `ALTER TABLE` forces a
   commit. The push follows `bd recompute-blocked`, because that makes its own
   commit.
3. **A failure after the merge commit is class `repair`.** The hold is over,
   the push is withheld, and the next sync retries the repair, as ADR 0446 §6
   says.
4. **The conflicted beads come from a rolled-back merge, not a diff.** After a
   pull conflicts, the sync runs the merge once more with autocommit off, reads
   the conflict tables and rolls back. That set fills `sync.failed`'s `beads`
   and is what `mugicrew sync --conflicts` prints, with base, ours and theirs
   per field. `updated_at` and `row_lock` are hidden: they differ on every
   edit. This replaces "computed by diff" in ADR 0446 §7.
5. **The verb retries a commit lost to a concurrent write.** On `Error 1213` it
   lists again and re-runs, up to 3 times, while every conflicted bead is still
   named. If the write added a bead to the conflict, it stops, prints that bead
   and asks for a pick. This replaces "the human re-runs it" in ADR 0446 §4.
6. **The same dependency added on both Devices is settled without a pick.** A
   `dependencies` row added on both sides with the same bead, type and target
   keeps this Device's row. It is not listed. A pull whose only conflicts are
   such rows is settled by the sync itself in the same transaction and raises
   no hold. This is the one exception to "nothing is resolved by default".
7. **An id collision is recognised by its shape.** An `issues` conflict row
   with no base, added on both sides, is an id collision (ADR 0451,
   mugicrew-a-child-id-minted-on-two-devices-is-accepted…). The verb refuses
   before any SQL when one is listed.
8. **Their row is copied with foreign-key checks off.** A `REPLACE` with checks
   on cascade-deletes the bead's labels and dependencies.

## Considered Options

- **The fallback verb** (open the conflict only when no effort is in flight,
  then `bd conflicts resolve`). Rejected: the one-transaction path works and
  never breaks a running session's writes.
- **The bead set by diff.** No second merge. Rejected: it names beads that
  merge clean (blocked on one Device and retitled on the other), so the hold
  would over-count and the verb would demand picks Dolt does not need.
- **Report 1213 and stop.** Simpler. Rejected: the collision is transient and
  the same picks usually succeed on the next run.
- **List the same-dependency conflict and require a pick.** Keeps one rule.
  Rejected: the two rows differ only in `created_at` and `created_by`.

## Consequences

- A bead that halts only because a session wrote it mid-resolve joins the
  conflict. The human then picks it too.
- The retry in §5 reads the list again, so a resolve beside a busy Device costs
  up to four merges.
- mugicrew's SQL route sends one batch per connection and cannot branch
  mid-transaction. The verb therefore composes the whole batch from the list
  before it connects, and relies on `DOLT_COMMIT` refusing while any conflict
  is left.
- ADR 0445's ordinary cycle still pushes before `bd recompute-blocked`. Its
  correction commit reaches the remote one cycle late. Both Devices' corrections
  merge clean, so nothing depends on it.
- The merge inside the transaction was timed on a small graph only.
