# ADR 0478: The Work log is mugicrew's own insert-only table in the Bead Graph, created lazily from one frozen DDL

Status: Accepted
Date: 2026-12-09

Chart mc-tvqak (Work log of human HITL activity, recorded in the Bead Graph).
Decided with the human in the prototype session mc-tvqak.2. The harness, raw
results and demo are on the side ref `refs/mugicrew/prototypes/mc-tvqak`.

## Context

mugicrew wrote no table of its own in the graph before this decision. The
Survey wanted Work log rows that are inserted only and committed at once,
and left open whether a foreign table beside bd's tables survives the graph's
life. Measured on bd 1.3.0 and Dolt 2.3.4, with two scratch sql-servers, a
`file://` sync remote and a `file://` backup remote, and ADR 0445's sync cycle
(mugicrew-sync-runs-its-own-commit-pull-and-push…):

- A table created on one Device merges onto a Device that lacks it, with or
  without a bd edit there. If both Devices create it with **identical** DDL
  before syncing, it also merges clean, with both sides' rows.
- If both Devices create it with **differing** DDL, the pull fails with
  `table with same name '<t>' added in 2 commits can't be merged`. The working
  set stays clean and bd still writes, but graphsync would class the failure
  `transient` and retry it on every tick.
- Once the table exists on both Devices, one Device can add a nullable column
  by `ALTER`. That merges clean, and an older binary that names its columns
  still inserts after the pull.
- Distinct keys (session id plus row kind) inserted on both Devices between
  syncs always merge. An identical row under one key merges. A differing row
  under one key leaves a `dolt_conflicts` row, which graphsync already classes
  as kind `table`, a hold.
- A per-row commit (`DOLT_ADD('mugicrew_worklog')`, then `DOLT_COMMIT('-m',
  'worklog: …')`) was run 360 times while bd created 160 beads on the shared
  sql-server. There were no errors, no lost rows and no lock waits, at about
  0.27 s a row. Three `worklog:` commits also carried an `issues` row that bd
  had staged and not yet committed. No bd commit ever carried a Work log row.
- The backup push carries the table, because it is not in `dolt_ignore`. The
  restore drill of ADR 0384 (a-restored-graph-runs-bd-migrate-schema…) brings
  back every row.
- `bd doctor`, `bd doctor --fix --yes`, `bd export`/`bd import` and a forced bd
  migration (main lane rolled back to v62, then `bd migrate schema --force`)
  never name, flag or alter the table. bd's JSONL export leaves it out.
  mugicrew doctor and graphsync list no tables.

## Decision

1. **The Work log is the table `mugicrew_worklog`** in the Bead Graph's Dolt
   database, beside bd's tables. Rows are inserted, never updated or deleted,
   and keyed by session id plus row kind. This replaces the Survey's fallback
   of one closed `kind:worklog` bead per session.
2. **Created lazily from one frozen DDL.** Every Device's writer runs `CREATE
   TABLE IF NOT EXISTS` with the same DDL before its first insert. There is no
   creation step, no migration verb, and no wait for a pull. The first DDL
   never changes. Any later shape change is an additive nullable `ALTER`, run by
   one Device as bd's one-migrator rule asks (ADR 0468,
   mugicrew-a-version-skew-across-a-sync-is-classified…, §4). Every insert
   names its columns.
3. **Sync classes the two-creates error as a schema conflict.** The
   `added in 2 commits can't be merged` text joins the schema merge errors of
   ADR 0468 §3, so a version-skewed create holds instead of retrying forever.
4. **Each row is committed at once, with message `worklog: <kind> <session>`,
   staging only this table.** A `worklog:` commit that also carries a row bd
   staged is accepted. The record is the table's rows and Dolt's history, not
   the commit messages, and no row is lost either way.

## Considered Options

- **One closed `kind:worklog` bead per session** (the Survey's fallback).
  Rejected: every bead view would have to hide it, and a bead is editable
  through bd.
- **One Device creates the table** (for example through `mugicrew doctor
  fix`), and others pull it. Rejected: a Device that writes before its first
  pull would have nowhere to put its row.
- **Lazy creation with no sync change.** Rejected: a version-skewed create
  would retry as `transient` on every tick.
- **Isolating `worklog:` commits from bd's staged rows.** Not found possible on
  one branch's shared working set, and not needed for point 4's reason.

## Consequences

- Changing the table's shape is a two-step, one-migrator release, never an
  edit of the `CREATE`.
- The table travels everywhere the graph's commits do: sync, backup, restore.
  It is never in bd's JSONL export.
- Each Work log row adds one commit to the graph's history.
