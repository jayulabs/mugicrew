# ADR 0480: The Graph id is read from a committed row, checked against the root where present

Status: Accepted
Date: 2026-12-10

Chart mc-cnt48 (The Bead Graph's Dolt history stays bounded on each Device…),
grilling mc-cnt48.7. Amends ADR 0187
(mugicrew-a-land-trailer-carries-its-graph…) and ADR 0477
(mugicrew-the-cold-graph-root-scan-falls-back…).

## Context

A Device-side copy bounded by a `--depth` re-cut (ADR 0479,
mugicrew-the-sync-database-keeps-full-history…) does not hold the root commit.
On every bounded copy the prototype mc-cnt48.5 measured (a re-cut live store, a
second Device cut from the sync db, a bounded restore; Dolt 2.3.4 and 2.5.0),
both of today's reads fail. The by-hash check of the stored root finds no row.
The cold scan errors `You are using a shallow clone which does not contain the
requested commit`. A failed read holds every land and MR check. A row holding the
Graph id read correctly on every one of those copies.

## Decision

1. **The Graph id is a committed row.** It is still the root commit hash
   (ADR 0187), but it is stored once as a single row in `mugicrew_graph`, a
   mugicrew-owned table beside bd's tables. Not bd's `metadata` table: that is
   bd's namespace, and what bd does to keys it doesn't know is unmeasured. The
   table is created lazily from one frozen DDL, as the Work log is (ADR 0478,
   mugicrew-the-work-log-is-its-own-insert-only-table…). Every clone, sync,
   backup and restore carries it.
2. **`GraphID` seeds the row when it is absent and the root is present.** It
   runs the cold scan, keeping ADR 0477's dolt-client fallback, then inserts the
   row and commits it as `mugicrew: graph id`. Two Devices that seed at once
   write the identical row under one key, which merges clean. The loop-start
   warm and `mugicrew doctor --fix` (ADR 0477 §3) now seed the row.
3. **A re-cut refuses a store with no committed row.** So every install is
   seeded on a full store before its first bound.
4. **The row is checked against the root where the root is present.** The check
   runs once per process, by the ~15 ms by-hash lookup, and only when the store
   is not shallow (no `ghostObjects.txt`). On a shallow store the row is
   trusted: there, a by-hash miss cannot be told apart from a wrong root.
5. **A mismatch is a hard error, not retryable.** It names both hashes. A wrong
   id would write wrong `Graph:` trailers, so nothing retries it. Doctor
   reports it as a failure with no `--fix`: a human decides which is right.
6. **A bounded copy with no row** (a `--depth` clone of an unseeded source, or a
   restore of an old backup) returns the retryable `ErrGraphRootUnread`, so
   lands and MR checks hold as on any failed read. Doctor names the fix: sync
   from a copy that has the row, or re-cut from a full copy.
7. **The per-clone file `mugicrew-graph-root` is retired.** Reading the row is
   cheap on any copy, so the cache earns nothing. ADR 0477's cold scan and
   fallback survive only to seed the row.

## Considered Options

- **Trust the per-clone stored root when the store is shallow.** Rejected: the
  file travels with no clone, sync, backup or restore, so a second Device cut
  with `--depth` and a bounded restore have nothing to learn the id from.
- **Carry the stored root across the re-cut and confirm it against a
  full-history copy.** Rejected: it puts network I/O on a read that lands and MR
  checks make, and still leaves a fresh bounded clone with nothing.
