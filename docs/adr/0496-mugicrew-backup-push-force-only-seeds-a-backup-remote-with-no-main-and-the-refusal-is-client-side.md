# ADR 0496: `backup push --force` only seeds a backup remote with no main, and the refusal is client-side

Status: Accepted
Date: 2026-12-11
Amended by ADR 0503 (backup-push-force-seeds-a-destination-whose-main-is-only…) (§1: a destination whose main is only Dolt's empty starting commit is seeded too).
Amends ADR 0455 (a-backup-push-reads-backup-env-itself…) §7 and ADR 0368 (a-backup-destination-is-seeded-by-hand…) §3.

Chart "The Bead Graph's Dolt history stays bounded on each Device, in the backup
relay and on the backup remote, without losing the Work log's tamper evidence".
Rests on docs/research/dolt-remotesapi-per-user-force-push-and-branch-delete-denial.md.

## Context

ADR 0455 §7 made `mugicrew backup push --force` the human's unconditional forced
push, for a fresh remotesapi database and for "a deliberate overwrite of a
diverged backup". ADR 0368 §3 told the human to `--force` once over a diverged
backup. The backup remote is also the tamper evidence for the Work log (ADR 0478
(the-work-log-is-its-own-insert-only-table…)): a forced overwrite rewrites the
history that evidence lives in. The research found that no Dolt version can deny
one remotesapi user force pushes, so the server cannot enforce this.

## Decision

1. **`--force` only seeds.** `mugicrew backup push --force` seeds a backup remote
   that has no `main`. When the destination has a `main`, it refuses before any
   push to the destination.
2. **The refusal lives in the client.** The backup remote is the Work log's
   tamper evidence, and no Dolt version can deny one remotesapi user force
   pushes, so the guard sits in mugicrew's backup package.
3. **The guard is not a tamper denial.** It protects against mugicrew's own
   mistakes, not against someone who holds the backup credential.
4. **A diverged backup moves to a fresh destination.** The human switches the
   graph to a fresh destination database (a new URL) and keeps the old backup as
   evidence. A `--force` overwrite is no longer the way out.
5. **The loop and the scheduler recipes still never pass `--force`.** ADR 0368 §2
   stands: only a human forces, and only to seed.

## Considered Options

- **Deny force pushes on the server through remotesapi per-user permissions.**
  Ruled out: Dolt has no per-ref or per-user write restriction, so a user that
  can push can force push and delete branches.
- **An admin-created ref on the destination.** It survives a well-behaved force
  push, so it helps recovery. It is a recovery aid, not a denial.

## Consequences

- The credential's holder can still overwrite or delete the backup directly.
- A real tamper anchor needs a copy the backup credential cannot write. This is
  a pointer only; no decision is made here.
- ADR 0455 §7 and ADR 0368 §3 keep their text as history, each with an
  Amended by line.
