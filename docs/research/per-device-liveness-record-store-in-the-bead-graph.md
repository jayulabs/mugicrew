# Where a per-Device liveness record lives so it syncs without ever conflicting

Status: Research (input to the Spec of the refereed-claim Chart, mc-wuaek.20)
Date: 2026-12-10
Bead: mc-wuaek.20.3

## Purpose

The Chart wants each Device to publish one liveness record: its last-written time
plus the ids of the claims it holds that read live locally. Only that Device writes
it, on every sync. It must travel with `mugicrew sync`, merge between Devices
without a both-edited conflict, and never touch a bead row. This doc settles which
store in the Bead Graph can hold it, from bd source, Dolt source, the repo's sync
code and its ADRs.

**Answer.** Use a **mugicrew-owned table beside the Work log**, one row per
Device, keyed by the Device name, upserted only by its own Device, created lazily
from one frozen DDL as ADR 0478 (the-work-log-is-its-own-insert-only-table…) §2
does, and written in the same SQL batch as the sync's pre-pull commit. A `kv.`
key in bd's `config` table would merge just as cleanly (§3), but `config` is bd's
namespace: bd's migrations delete config keys by pattern, bd has already moved its
own per-clone keys out of `config`, and every bd config and kv listing would show
the record (§4). Neither store grows in rows; both cost history, about one commit
per sync per Device, because the write makes a sync commit that is skipped today (§6).

Sources. bd is the pinned source tree `bd version 1.3.0 (dev)`
(`/nix/store/rsg0aksz51xvzxqfag1fxdzp7xzm8rjl-source`, whose `cmd/bd/version.go:19`
reads `Version = "1.3.0"`). Dolt is the tree whose
`go/cmd/dolt/doltversion/version.go:18` reads `Version = "2.3.4"`
(`/nix/store/k0j9zmy5wq51mrwn9g6nv3ildp4hz28v-source`). bd paths are relative to
the bd root, Dolt paths to Dolt's `go/` directory, mugicrew paths to
`apps/mugicrew/`. "Live graph" means a read-only `bd sql` `SELECT` on this
Workspace's graph on 2026-12-10.

## 1. What the sync carries, and what it leaves behind

- **Only tracked tables on `main` travel.** The cycle's first statement is
  `CALL DOLT_COMMIT('-A', '--skip-empty', '-m', 'sync: commit before pull')`, then
  a fetch and `DOLT_MERGE` of the relay's ref (`graphsync/sync.go:333-343`). The
  relay moves `main` only: it fetches `remotes/sync/main` into the branch `remote`
  and pushes `main` outbound (ADR 0471, a-sync-dials-its-remote-through-a-sync-relay…,
  §2-3). A per-Device Dolt branch would not travel without changing the relay.
- **An ignored table never travels.** `-A` does not stage ignored tables, and a
  pull puts them back whole (`docs/research/dolt-pull-working-set-commit-and-ignored-table-fk-relink.md`
  §4, §5). On the live graph `bd sql "select * from dolt_ignore"` prints nine
  patterns: `bd_events_journal`, `bd_events_seq`, `events`,
  `ignored_schema_migrations`, `leases`, `local_metadata`, `repo_mtimes`, `wisp_%`,
  `wisps`, all `ignored = 1`. So bd's own `leases` table (`issue_id`, `holder`,
  `granted_at`, `lease_expires_at`, `heartbeat_at`; bd
  `internal/storage/schema/migrations/ignored/0012_create_leases.up.sql:12-19`) and
  `local_metadata` are Device-local and **cannot** hold the record.
- **Neither `config` nor a `mugicrew_` table is ignored.** No pattern above matches
  `config` or a name starting `mugicrew_`. The Work log's table travels through sync,
  backup and restore for that reason (ADR 0478, Context and Consequences).
- **A dirty tracked row is swept into the sync's own commit.** `-A` stages every
  tracked table, so a row written before that statement rides the
  `sync: commit before pull` commit. bd config writes in server mode get no Dolt
  commit of their own and sit in the working set until such an `-Am`
  (fk-relink doc §1, citing bd `internal/storage/dolt/config.go:15-31` and
  `store.go:3213-3219`).

## 2. The foreign-key relink of ADR 0471 §6 never touches either candidate

- The relink reads only keys of tables `dolt_ignore` lists:
  `keysQuery` filters `exists (select 1 from dolt_ignore i where i.ignored = 1 and
  tc.TABLE_NAME like i.pattern)` (`graphsync/sync.go:396-404`). `repair` re-adds
  only those keys, after deleting orphans (`graphsync/sync.go:457-481`,
  `507-517`).
- Neither `config` nor a `mugicrew_` table is ignored (§1), so neither is read,
  pruned or re-keyed by the relink. The record must also carry **no foreign key to
  `issues`**: its claim ids are a list, and a list cannot be a key. That keeps it
  clear of bead rows and of any cascade.

## 3. Concurrent writes on each Device to different keys merge clean

From Dolt's three-way row merge:

- The differ walks the left and right diffs against the merge base by primary key.
  A key edited on one side only is a `dsNewLeft` or `dsNewRight` edit; only a key
  edited on **both** sides reaches `dsMatch`, where a conflict can arise
  (Dolt `store/prolly/tree/three_way_differ.go:113-119`, `153-196`).
- One-sided edits merge without conflict: `DiffOpLeftAdd`/`DiffOpLeftModify` keep
  ours, `DiffOpRightAdd`/`DiffOpRightModify` take theirs. Only
  `DiffOpDivergentModifyConflict` and `DiffOpDivergentDeleteConflict` count a data
  conflict (Dolt `libraries/doltcore/merge/merge_prolly_rows.go:363-414`).
- **The table needs a primary key.** On a keyless table even identical changes on
  both sides count as a conflict (Dolt `merge_prolly_rows.go:427-433`). bd's
  `config` has `` `key` VARCHAR(255) PRIMARY KEY `` (bd
  `internal/storage/schema/migrations/0006_create_config.up.sql:1-4`); a mugicrew
  table must declare one too.
- ADR 0478's measurement agrees: distinct keys inserted on both Devices between
  syncs always merge; a differing row under one key leaves a `dolt_conflicts` row
  (ADR 0478, Context).

So a row per Device, keyed by the Device name and written only by that Device, is
edited on one side per merge and never conflicts. The one way to break this is two
Devices writing the same key, that is, two Devices with the same Device name. The
sync already refuses to run without one: it reads the Device from the bd actor's
`@<device>` and fails when there is none (`graphsync/sync.go:173-181`). Whether two
Devices can share a name is not checked here (Open questions).

If such a conflict ever happens, both candidates are classed alike. Any conflicted
table outside the bead tables falls into the `other` arm of the conflict query and
becomes `KindTable`, a sync hold naming the table (`graphsync/classify.go:19`,
`120-131`; `graphsync/sync.go:306-307`).

## 4. Does bd's schema migration or bd doctor touch it

**A mugicrew table: no.** Measured for the Work log's table: `bd doctor`,
`bd doctor --fix --yes`, `bd export`/`bd import` and a forced
`bd migrate schema --force` never name, flag or alter it, and bd's JSONL export
leaves it out (ADR 0478, Context). bd's migrations are a fixed list of numbered SQL
files over bd's own tables (bd `internal/storage/schema/migrations/`).

**A bd `config` key: bd owns the table and has rewritten it before.**

- Migration 0030 copies "clone-local keys" out of `config` and `metadata` into the
  ignored `local_metadata` and **deletes them from `config` by pattern**
  (`DELETE FROM config WHERE `key` LIKE '%.last\_sync'`), "so they no longer
  generate merge conflicts" (bd
  `internal/storage/schema/migrations/0030_migrate_local_metadata_keys.up.sql:1-5`,
  `20-27`). That is bd's precedent for per-Device facts: it moves them out of
  `config`, and it makes them local, the opposite of what this record needs. A later
  migration could match a mugicrew key the same way.
- The `kv.` prefix is the user-reserved part of `config` (bd
  `internal/storage/kvkeys/kvkeys.go:18`; `cmd/bd/kv.go:15-16`, `196`). bd's
  doctor only counts `kv.` keys and reports them as OK (bd
  `cmd/bd/doctor/kv.go:31-63`). bd's export emits only `kv.memory.` keys, and only
  on request (bd `cmd/bd/export.go:270-285`). bd's merge settle auto-resolves only
  `kv.memory.` rows; "any other key … is left for the operator" (bd
  `internal/storage/versioncontrolops/mergesettle.go:16-23`). Writing a key does not
  trigger any table sync unless it is `status.custom` or `types.custom` (bd
  `internal/storage/issueops/config_helpers.go:452-466`).
- So a `kv.mugicrew.liveness.<device>` key would survive bd 1.3.0 untouched. It
  would also show in `bd kv list` and `bd config list`, where a human or another
  tool can overwrite it, and it would sit in a table whose future shape bd decides.
- mugicrew writes no `config` row today (fk-relink doc §4; `grep -rn "INTO config"`
  over `apps/mugicrew` Go finds none). The only mugicrew table is
  `mugicrew_worklog` (`worklog/worklog.go:36`).

## 5. Does a mugicrew table fit ADR 0478's rules

- **Lazy creation is safe** if every Device runs the same
  `CREATE TABLE IF NOT EXISTS` before its first write. Identical DDL created on both
  Devices merges clean; differing DDL fails with `added in 2 commits can't be
  merged`, which sync classes as a schema conflict (ADR 0478 §2-3;
  `graphsync/classify.go:177-181`). The Work log does this from one constant
  (`worklog/worklog.go:34-36`, `147`).
- **It cannot be insert-only.** ADR 0478 §1 makes the Work log insert-only, keyed by
  session and kind. A liveness record is one row per Device that is overwritten on
  every sync (`REPLACE INTO` or `INSERT … ON DUPLICATE KEY UPDATE`). Only its own
  Device ever edits it, so §3 still holds. That is a different rule from ADR 0478's,
  so it is its own table and its own decision, not new rows in `mugicrew_worklog`.
- **It needs no commit of its own.** The Work log commits each row at once
  (`DOLT_ADD('mugicrew_worklog')` then `DOLT_COMMIT`, `worklog/worklog.go:128-147`).
  The liveness write can be the first statement of the sync's batch, ahead of the
  `-A` commit, so it rides `sync: commit before pull` (`graphsync/sync.go:333`) and
  reaches the remote on that same cycle's push (`graphsync/sync.go:235-250`).

## 6. Growth against the 30-day History window

- **Rows: bounded.** One row per Device, whichever store holds it.
- **History: about one commit per sync per Device.** Today the pre-pull commit is
  `--skip-empty` (`graphsync/sync.go:333`), and bd commits its own writes, so most
  syncs make no commit. On the live graph,
  `select count(*), sum(message like 'sync: commit before pull%') from dolt_log
  where date > now() - interval 1 day` printed `1390 | 3`. A record whose time
  changes on every sync makes every sync commit non-empty. The loop and the TUI
  sync every 5 minutes (`loop/loop.go:184-186`, `tui/sync.go:10-12`), so that is up
  to 288 commits a day per Device, each carrying one changed row. Each Device's
  commits also travel to every other Device.
- **Bounded on Devices, not on the sync database.** The live store and both relays
  keep the 30-day window, trimmed when a copy's oldest commit is older than twice
  the window (ADR 0482, a-device-s-copies-keep-a-30-day-history-window…, §1, §4).
  The sync database and the backup remote keep all history (ADR 0482 §1;
  ADR 0479, the-sync-database-keeps-full-history…). So the record adds about
  288 × Devices commits a day there, for good, against ADR 0482's working estimate
  of about 600 commits a day.
- This is the same for both candidates: it comes from how often the record is
  written, not from where it is kept.

## 7. Recommendation

A mugicrew-owned table, one row per Device:

- Primary key the Device name (the bd actor's `@<device>`, `graphsync/sync.go:173-181`);
  columns for the last-written time and the list of live claim ids; no foreign key.
- Not in `dolt_ignore`, so it travels with sync, backup and restore (§1).
- Created lazily from one frozen DDL, changed later only by additive nullable
  `ALTER`, as ADR 0478 §2 does (§5).
- Upserted only by its own Device, as the first statement of the sync's batch, so
  it rides the sync's own commit (§5).
- Clean merges follow from one writer per key and a primary key (§3). Out of reach
  of the relink (§2) and of bd's migrations and doctor (§4).

The `kv.` config key is the runner-up. It meets every requirement on bd 1.3.0, but
it lives in a table bd owns and has rewritten by pattern before (§4).

## Open questions / gaps

- **Write cadence.** Writing on every sync costs up to 288 commits a day per Device
  that last for good on the sync database (§6). Writing only when the claim set
  changes, or keeping the time coarser, would cut that. But a reader then cannot
  tell a quiet Device from a dead one by the time alone. That is for the Spec.
- **Device name uniqueness.** §3 needs no two Devices to share a Device name. This
  doc did not check whether anything stops two machines being given the same
  `@<device>` in their bd actor.
- **Not measured.** The upsert-per-Device merge was reasoned from Dolt source and
  ADR 0478's insert-only measurement. No two-server scratch run of repeated
  one-sided `REPLACE INTO` under `mugicrew sync` was made here.
- **Per-commit size.** ADR 0482 sizes a commit at about 41 KB on average. The size
  of a one-row commit to a small table was not measured, so §6 counts commits, not
  bytes.
- **Restore.** A restored graph lacks the `dolt_ignore`d tables (the
  Workspace's graph-backup memory). The record's table is not ignored, so a restore
  should bring it back, as it does the Work log (ADR 0478, Context). This was not
  re-checked for the new table.
