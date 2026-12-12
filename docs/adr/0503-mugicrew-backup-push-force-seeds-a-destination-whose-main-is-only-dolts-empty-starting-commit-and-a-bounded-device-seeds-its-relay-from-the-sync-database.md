# ADR 0503: `backup push --force` seeds a destination whose main is only Dolt's empty starting commit, and a bounded Device seeds its relay from the sync database

Status: Accepted
Date: 2026-12-11
Amended by ADR 0504 (backup-push-force-seed-from-seeds-a-bounded…) (§3: with no sync remote, `--force --seed-from <url>` seeds the relay from a named full-history source).
Amends ADR 0496 (backup-push-force-only-seeds-a-backup-remote…) §1. Records an exception to ADR 0482 (a-device-s-copies-keep-a-30-day-history-window…) §1.

Chart "mugicrew backup push --force seeds a remotesapi database whose main is only
Dolt's empty initial commit". Rests on
docs/research/dolt-cli-reads-of-an-empty-initial-commit-on-a-fetched-remote-ref.md,
docs/research/backup-relay-seed-from-a-destination-holding-only-dolts-empty-starting-commit.md
and docs/research/backup-relay-seeded-from-a-whole-clone-of-the-sync-database.md.

## Context

install.md's recipe for a new remotesapi destination is `CREATE DATABASE`, a user,
then `mugicrew backup push --force`. `CREATE DATABASE` leaves a `main` holding
Dolt's empty starting commit: one parentless commit, no tables. ADR 0496 §1
refused any destination with a `main`, so the recipe could not seed any new
destination. On a bounded Device the backup relay's seed adopted that commit as
the relay store, and every later push failed with no common ancestor.

## Decision

1. **`--force` seeds a destination with no `main`, or whose `main` is only Dolt's
   empty starting commit.** It refuses anything else before any push to the
   destination. This amends ADR 0496 §1.
2. **The commit is recognized by structure, never by message or author.** The
   head has no parent and its root is the empty root. Only `main` is checked;
   other branches neither block nor allow a seed. The guard stays a guard against
   mugicrew's own mistakes (ADR 0496 §3), not against a holder of the credential.
3. **A bounded Device's relay never adopts the empty starting commit.** Without
   `--force` the push fails saying what was found and the one next step. Under
   `--force` with a sync remote, the relay is seeded from a whole clone of the
   sync database (ADR 0479 (the-sync-database-keeps-full-history…)), and only the
   first server push to the relay in that run is forced. With no sync remote it
   refuses, and the human makes a fresh destination's first push before the
   graph's first Bounding.
4. **Exception to ADR 0482 §1.** The whole-relay seed is temporary: the relay
   holds full history beside the whole store, about twice full history on disk
   (about 3.2 GB at this Workspace's scale), until the next idle Bounding re-cuts
   the relay to the History window.
5. **The loop never seeds and never forces.** ADR 0368 §2 and ADR 0496 §5 stand.
6. **The verb prints one line naming the overwritten commit's hash.** No event
   field is added.

## Considered Options

- **Matching the message (`Initialize data repository`).** Rejected: the
  structure already proves nothing is lost, the author varies by server, and a
  message match adds no safety.
- **Treating the empty starting commit as no data.** Rejected: a shallow
  repository missing chunks, so the push from a bounded store fails.
- **A `--seed-from <url>` option** for a bounded Device with no sync remote. Left
  for an offshoot Signal.

## Consequences

- A seed on a bounded Device downloads full history once and briefly doubles the
  disk the graph uses.
- ADR 0496 and ADR 0482 keep their text as history, each with an Amended-by line.
