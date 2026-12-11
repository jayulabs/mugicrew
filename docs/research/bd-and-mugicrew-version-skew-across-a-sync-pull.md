# What a sync pull does when the two Devices run different bd or mugicrew versions

Status: Research (input to the Spec, mc-wuaek.2)
Date: 2026-11-29
Bead: mc-wuaek.2.11

## Purpose

The Chart "A Bead Graph cloned and synced between Devices through a named Dolt
remote…" has one Not-yet-specified bullet left: what happens when two Devices run
different bd or mugicrew versions and a schema migration travels through the sync.
Its Destination requires that a pull never loses or corrupts the graph. This doc
answers from bd's and Dolt's source, mugicrew's code and a scratch run, and states
what each skew case leaves: safe, halted clean, or damaged.

**Answer.** No case measured or read here damages the graph. Every case is either
safe or halted clean, and the halts are bd's own refusals.

| # | Skew case | What it leaves |
|---|-----------|----------------|
| 1 | A Device's bd is older than the schema its pull brought | **Halted clean.** The pull merges. Then every bd command on that Device, read or write, exits 1 until its bd is upgraded (§3) |
| 2 | A Device's bd is newer than its database, and the pull has not yet brought the migration | **Halted clean.** bd does not migrate on its own, because the graph has a remote. Reads work, every write exits 1, until the Device pulls the migration or a human runs `bd migrate schema --force` (§4) |
| 3 | Both Devices ran the same migrations, same bd version, before syncing | **Safe.** The pull merges clean (§5) |
| 4 | Both Devices recorded the same migration version with different content | **Halted clean** on a `schema_migrations` row conflict. It raises the sync hold with no bead to pick (§6) |
| 5 | The two sides' table definitions cannot be merged | **Halted clean**, in one of two shapes: a schema conflict (sync hold, no bead listed) or a plain merge error that ADR 0446 would class `transient` and retry forever (§6) |
| 6 | The foreign-key relink list is from another bd version than the pulled schema | No source for a later list. On bd 1.3.0 the list is version-pinned by bd itself; the exposure is narrow (§7) |
| 7 | The two Devices run different mugicrew versions | mugicrew keeps no version in the graph. A format change travels as ordinary rows. The one precedent (ADR 0355) leaves both Devices **halted clean** or idle, not damaged (§8) |

Two facts cut across the table. First, case 2 already applies to this graph today:
it has the `backup` remote, so the next bd upgrade refuses every write until
`bd migrate schema --force` (§4). Second, `mugicrew sync` runs its pull and push
over SQL, so bd's refusals do not stop the sync's pull; they stop the
`bd recompute-blocked` that follows it (§3, §4).

Sources. bd is the source tree of the pinned package, `rev refs/tags/v1.3.0`
(`bd version` prints `bd version 1.3.0 (dev)`). Dolt is `rev refs/tags/v2.3.4`
(`dolt version` prints `dolt version 2.3.4`). bd paths are relative to the bd repo
root, Dolt paths to the Dolt repo's `go/` directory. mugicrew paths are relative
to this Workspace. "Live graph" means a read-only `bd sql` `SELECT` against this
Workspace's graph. "Scratch run" means §2's experiment.

## 1. How bd records its schema version, and what travels

bd has two migration lanes, each with a cursor table (bd
`internal/storage/schema/schema.go:284-315`).

| Record | Where | Travels through a push and a pull |
|--------|-------|-----------------------------------|
| Main lane cursor: one row per applied migration, `(version, content_hash)` | `schema_migrations`, a tracked table | Yes |
| Ignored lane cursor, for the tables bd lists in `dolt_ignore` | `ignored_schema_migrations`, itself listed in `dolt_ignore` (bd `schema.go:332-345`) | No |
| `bd_version`, `bd_version_max` (which bd last opened the store) | `local_metadata`, listed in `dolt_ignore` (bd `internal/workapi/versionreconcile.go:24-25`, `internal/workapi/storeversionreconciler/versionreconciler.go:66-71`, `cmd/bd/version_tracking.go:287-288`) | No |
| `.beads/.local_version` | a file beside the store (scratch run: `bd init` writes it) | No |
| `dolt_ignore` rows | a table bd stages and commits (bd `schema.go:495-503`) | Yes |

- The cursor row is written by `INSERT IGNORE INTO schema_migrations (version,
  content_hash)`, the hash being the SHA-256 of the migration file (bd
  `schema.go:1821-1823`). Each main-lane migration is committed on its own as
  `schema: apply migration <file>` (bd `schema.go:1876-1903`).
- The schema version is `MAX(version)` of the cursor (bd `schema.go:1356`). The
  binary's version is its highest embedded migration (bd `schema.go:505-510`).
- Live graph: `schema_migrations` is `(version int, content_hash char(64))` with
  no `applied_at` column (migration 0032 dropped it), 66 rows, `MAX(version)` 66,
  no NULL hash. `ignored_schema_migrations` has 26 rows. bd 1.3.0's latest main
  migration is 0066 and latest ignored is 0026.
- Live graph: the tracked `metadata` table holds `_project_id`, `clone_id`,
  `repo_id` and `last_import_time`. No row there names a bd or schema version.

So the only version fact a pull carries is the main cursor, with the table
definitions its migrations made. The ignored lane and the bd version stamps stay
on each Device.

A main-lane migration that changes a `dolt_ignore`'d table changes it only on the
Device that ran it. bd ships each such migration with an ignored-lane twin for
clones that receive the cursor without running the file (bd
`internal/storage/schema/migrations/0064_create_events_journal.up.sql:26-30`,
`0065_widen_wisp_comments_text.up.sql:25-30`,
`0066_add_events_journal_actor.up.sql:19-23`).

## 2. The scratch run

Two scratch Bead Graphs in bd server mode ("Device A", "Device B"), bd 1.3.0, Dolt
2.3.4, prefix `sc`, every bd call with `BEADS_DIR` pinned to the scratch store and
checked with `bd config get issue_prefix`. Device A by `bd init --server`, a
`file://` remote named `sync`, then Device B by the clone steps of ADR 0437
(mugicrew-a-second-device-clones-the-sync-database…). One sync cycle is ADR 0445's
(mugicrew-sync-runs-its-own-commit-pull-and-push…): `CALL DOLT_COMMIT('-A',
'--skip-empty',…)`, `CALL DOLT_PULL('sync','main')`, `CALL DOLT_PUSH('sync',
'main')` in one connection.

Only bd 1.3.0 was at hand, so skew was simulated, not run with two bd binaries:

- **Database behind the binary:** `DROP TABLE provenance_events; DELETE FROM
  schema_migrations WHERE version >= 63`, committed and synced to both. bd 1.3.0
  then sees a v62 database with four pending migrations (0063 to 0066).
- **Database ahead of the binary:** `ALTER TABLE issues ADD COLUMN skew_probe
  VARCHAR(16) DEFAULT ''` and a cursor row for version 67, committed as a newer bd
  would.

Caveats: a `file://` remote takes no `--user`; the graphs held two to four beads;
each case was run once. The scratch stores were stopped and are not kept.

## 3. Case 1: bd older than the schema the pull brought

bd checks for this on every open, read-only or writable, before anything else
runs. `CheckForwardDrift` returns a `SchemaSkewError` when the cursor is above the
binary's latest version (bd `schema.go:133-153`), and the server-mode store calls
it for both kinds of open (bd `internal/storage/dolt/store.go:1985-1993`). The
comment gives the reason: `MigrateUp` treats "cursor at or past latest" as nothing
to do (bd `schema.go:1329-1335`), so without the guard a stale binary would run and
fail later on missing columns.

Scratch run, Device A at v67, Device B on v66 with a bead edited and a bead
created since its last sync:

| Step on Device B | Result |
|------------------|--------|
| Sync cycle | `merge successful`, pushed. B's rows have the new column at its default |
| `bd list`, `bd update`, `bd migrate schema` | each exits 1: `schema version mismatch: database is at v67, binary knows up to v66 (1 migration ahead)`, then "Your bd binary is stale" |
| `bd --ignore-schema-skew update`, `create` | exit 0 with `Warning: schema skew ignored`; the rows synced to A intact |

- The escape hatch is `BD_IGNORE_SCHEMA_SKEW=1` or `--ignore-schema-skew` (bd
  `schema.go:146-151`, `cmd/bd/main.go:1118-1121`). bd's own text says queries for
  dropped or renamed columns will fail under it (bd `schema.go:104-105`). mugicrew
  never sets it: a grep of `apps/mugicrew` non-test Go for `BD_IGNORE_SCHEMA_SKEW`
  and `ignore-schema-skew` finds nothing.
- What `mugicrew sync` does on that Device follows from its ADRs, not from a run:
  the pull is SQL and succeeds; the `bd recompute-blocked` after it (ADR 0445 §3)
  is a bd command and exits 1; ADR 0446
  (mugicrew-a-sync-hold-stops-dispatch-only…) §6 classes a failed
  `bd recompute-blocked` as `repair`, which withholds the push and retries on every
  sync. Every other bd call mugicrew makes on that Device fails the same way.
- The merge itself is the risk bd does not cover. It was clean here because the
  simulated migration added a nullable column with a default. §6 lists the
  definitions Dolt refuses to merge.

Leaves: halted clean. Nothing is written by the stale bd, and the Device recovers
by upgrading bd.

## 4. Case 2: bd newer than the database, migration not yet pulled

bd does not migrate on its own here. Before a writable open migrates, a gate
refuses when the database has a recorded version, has pending migrations and has
any Dolt remote (bd `internal/storage/schema/remote_migrate_gate.go:521-566`,
`798-806`). The reason is in the type's comment: two clones that each migrate in
place fork the schema, and "the supported flow is only ONE machine migrates the
database; every other client adopts the migrated database from the remote" (bd
`remote_migrate_gate.go:58-68`).

- The gate runs on every writable server-mode open (bd `store.go:2041-2047`,
  `2934-2941`). A read-only open skips migration and the gate, and server mode has
  no behind-drift check: `CheckBehindDrift` is called only from the embedded store
  (bd `internal/storage/embeddeddolt/store.go:203`).
- Consent is `bd migrate --force`, `bd migrate schema --force` or
  `BD_ALLOW_REMOTE_MIGRATE=1` (bd `remote_migrate_gate.go:725-748`). Typing
  `bd migrate schema` without `--force` is consent only when there is no remote (bd
  `remote_migrate_gate.go:769-777`).
- bd's "smart gate" can let a first mover through without consent, but it compares
  against the cached ref of one remote, `origin` unless configured (bd
  `internal/storage/schema/smart_remote_migrate_gate.go:279-299`, `store.go:1460-1461`).
  With a remote named `sync` it found no ref and fell back to the plain refusal
  (scratch run, last line of the message below).
- One class of command passes the gate without migrating: bd's working-set
  reconcile commands open leniently and continue at the old schema with a warning
  (bd `store.go:2041-2047`, `2099-2119`).

Scratch run, both Devices at v62, bd 1.3.0 (latest v66):

| Step | Result |
|------|--------|
| B: `bd list` | exit 0, lists the beads |
| B: `bd update <id> --title …` | exit 1: `refusing to auto-apply 4 pending schema migrations to a remote-backed database (v62 -> v66): migrating clones independently forks the schema (#4259)` … `Smart gate (#4516): it could not read the remote's cached schema state` |
| B: `bd migrate schema` | exit 1, the same message |
| A: `bd migrate schema --force` | `Warning: applying 4 pending schema migration(s) to a remote-backed database (bd migrate --force); only one clone should migrate, then bd dolt push`; four commits `schema: apply migration 0063…` to `0066…`; working set clean |
| A syncs, then B syncs | B fast-forwards |
| B: `bd update <id> --title …` | exit 0, with no `--force`; main cursor 66, working set clean |

- bd's refusal tells the second machine to adopt by re-cloning (`bd bootstrap`) and
  warns that unpushed local issues are lost. The scratch run shows the sync's pull
  is that adoption without the re-clone.
- After the pull, main has nothing pending, so the gate allows the open
  (bd `remote_migrate_gate.go:532-538`) and `MigrateUp` runs whatever the ignored
  lane still owes (bd `schema.go:868-871`). Scratch run: with the ignored cursor
  cut back to 24 and a column dropped from `bd_events_journal`, `bd list` left the
  cursor at 24, and the next `bd update` exited 0 with the cursor at 26 and the
  column back, on a store with a remote.
- **This graph is already in this case.** Live graph: `dolt_remotes` holds
  `backup`. So after the next bd upgrade every bd write on this Device will refuse
  until `bd migrate schema --force`, with or without a sync remote.
- For `mugicrew sync` on a Device waiting for the other's migration, by the same
  reading as §3: the pull is SQL and runs; if `bd recompute-blocked` needs a
  writable open, it is refused and the sync is class `repair` until the migration
  arrives. Not run.

Leaves: halted clean. The Device reads but cannot write through bd, and nothing is
migrated unasked.

## 5. Case 3: both Devices ran the same migrations before syncing

bd's claim is that this converges on a database already past migration 43: every
later migration is deterministic, "two clones migrating the same deterministic
batch independently reach byte-identical tables", and a CI guard forbids a new
non-deterministic one without review (bd `smart_remote_migrate_gate.go:34-49`).
The live graph is at 66. The cursor row is `(version, content_hash)` with no
timestamp, so the same bd writes the same row on both Devices (§1).

Scratch run, both Devices at v62, each ran `bd migrate schema --force` on its own,
then each edited a different bead:

- Both recorded the same four hashes (`1ef173be07ca…`, `25ea9ad8e849…`,
  `c7341bb977da…`, `a524d42ba0ec…`). The last three equal the live graph's rows
  for 64 to 66.
- A synced. B's sync reported `merge successful` with a merge commit, and A then
  fast-forwarded. Both ended on one commit hash with both edits, the
  `provenance_events` table (created on both sides by migration 0063's
  `CREATE TABLE IF NOT EXISTS`) and a clean working set.

The auto-settle that bd's own pull carries for `schema_migrations` covers a
different mix: one side recorded a NULL hash (a bd from before content hashes) and
the other a hash (bd `internal/storage/versioncontrolops/mergesettle.go:382-389`).
A bare `DOLT_PULL` lacks it, but that mix cannot arise on this graph while both
Devices run bd 1.3.0 or later: the live graph has no NULL hash, and bd 1.3.0
always records one (bd `schema.go:1821-1823`).

Leaves: safe. bd still warns against it, because it cannot know the two bd builds
are the same.

## 6. Cases 4 and 5: the two sides do not merge

Three shapes, each run on the scratch pair. In all three Device B's `main` hash was
unchanged after the failed pull, `dolt_status` was empty, `dolt_merge_status`
showed no merge, and the next `bd update` on B exited 0. The rollback is as clean
as the data conflict's in
`apps/mugicrew/docs/research/two-clone-sync-beside-writers-and-conflict-states.md`.

| Shape | How it was made | What the pull returned | What a rolled-back merge lists |
|-------|-----------------|------------------------|-------------------------------|
| Cursor row conflict | both migrated to v66; A's row 66 then given another hash | `Merge conflict detected, @autocommit transaction rolled back…` | `dolt_conflicts`: `schema_migrations, 1`. `dolt_conflicts_schema_migrations`: our hash, their hash, no base |
| Schema conflict | A added `issues.skew_probe INT`, B added it as `VARCHAR(10)` | the same `Merge conflict detected…` text | `dolt_conflicts`: `issues, 0`. `dolt_schema_conflicts`: `issues`, `incompatible column types for column 'skew_probe'…` |
| Merge error | A added `issues.skew_nn INT NOT NULL` with no default; B had edited a bead | `Error 1105: Unable to merge new column … because it is not-nullable and has no default value…` | nothing: the merge does not start |

From source:

- Two different non-empty hashes for one version are what bd calls the schema
  fork. Its own pull leaves them for the operator, and `bd doctor` reports them
  as Migration Content Skew (bd `mergesettle.go:387-389`,
  `internal/storage/schema/content_skew.go:4-16`).
- A SQL merge keeps schema conflicts in the merge state (Dolt
  `libraries/doltcore/merge/merge.go:82-87`), and the transaction commit treats
  them as it treats data conflicts: rolled back unless
  `dolt_allow_commit_conflicts` is set (Dolt
  `libraries/doltcore/sqle/dsess/transactions.go:656-671`). That is why the error
  text is the same.
- Some differences are errors, not conflicts: a new column that is not nullable
  and has no default (Dolt `libraries/doltcore/merge/merge_schema.go:47`,
  `361-387`) and differing primary keys (Dolt `merge_schema.go:162-163`,
  `189-195`).

What this means for the decided sync:

- **The sync hold is raised with no bead.** Shapes 1 and 2 return the conflict
  error, so by ADR 0446 §6 they are class `conflict`. ADR 0454
  (mugicrew-the-sync-resolve-verb-is-one-transaction…) §4 fills the bead list from
  the conflict tables of a rolled-back merge; here those hold a `schema_migrations`
  row or no row at all. The resolve verb picks a whole row per bead, so it has
  nothing to pick. A schema conflict is visible only in `dolt_schema_conflicts`.
- **Shape 3 is not a conflict to ADR 0446.** Its error is not the conflict error,
  so it falls under "everything else": class `transient`, retried on every tick,
  no hold, and it never clears by itself.
- Whether a future bd migration is one Dolt can merge against the other Device's
  unpulled edits is not something bd checks. Its guard is about determinism, not
  mergeability (bd `smart_remote_migrate_gate.go:40-45`).

Leaves: halted clean in all three.

## 7. The foreign-key relink against another schema version

`apps/mugicrew/docs/research/dolt-pull-working-set-commit-and-ignored-table-fk-relink.md`
has `mugicrew sync` re-add eight foreign keys after a pull. bd's list is tied to
named migrations and bd says to "keep in sync with the migrations that define
them"; a bd test asserts the list matches a freshly migrated store (bd
`cmd/bd/doctor/fix/clone_local_fks.go:26-43`).

- The eight keys sit on `dolt_ignore`'d tables, which do not travel (§1). Their
  shape on a Device follows that Device's own bd and its ignored lane, not the
  pulled schema.
- Six of the eight reference `wisps`, also local. Two reference `issues.id`, the
  one tracked column a pulled migration could change under them:
  `fk_events_issue` and `fk_wisp_dep_issue_target` (bd
  `clone_local_fks.go:35-42`).
- bd's scan skips a key whose table is absent and counts orphans only for a
  missing constraint (bd `clone_local_fks.go:71-100`).
- So a list copied from bd 1.3.0 goes wrong only when the Device's own bd is
  another version: a later bd that adds a key leaves it unlinked (bd doctor warns
  and bd keeps working, per the relink doc §7), and a later bd that drops or
  renames one makes the re-add fail or put back a key bd removed. A failed relink
  is class `repair` (ADR 0446 §6).

No primary source says what a later bd's list is. Scratch run: after its pulls
Device A's `bd doctor` printed `Clone-Local FKs: 8 severed FK(s)`, the same eight.

## 8. Case 7: different mugicrew versions

mugicrew keeps no version record and no migration state in the graph.

- A grep of `apps/mugicrew` non-test Go for `migrat` finds one file, `doctor.go`,
  and no `bd config set`, `bd kv` or `bd remember` call. What mugicrew stores is
  labels, body lines and close reasons, whose meaning is in the binary.
- mugicrew does not install bd or Dolt. It checks floors: bd 1.3.0, Dolt 2.3.0
  with a warning from 2.6.0 (`apps/mugicrew/doctor_tools.go:65-68`). So a mugicrew
  upgrade does not move the bd schema.
- mugicrew versions can diverge with nobody acting: an opted-in loop upgrades an
  npm global install unattended, and holds back at a release marked as needing a
  human step (ADR 0411, mugicrew-an-opted-in-loop-upgrades-an-npm-global-install…,
  §1, §3).

The one format change so far is the precedent. ADR 0355
(mugicrew-task-beads-are-relabelled-errand-by-doctor-fix…) relabels `kind:task`
beads `kind:errand` through `mugicrew doctor fix`; no reader accepts the old
label; the loop and the TUI's dispatch refuse to start while one remains
(`apps/mugicrew/bd/legacytask.go:55-67`, `apps/mugicrew/loop/loop.go:209`,
`apps/mugicrew/main.go:957`, `apps/mugicrew/tui/live.go:105`). Read across two
Devices:

- The relabel is label rows, which travel, and label-only edits merge (the two-clone
  doc §3).
- The older mugicrew then meets a kind it does not know. An unknown kind has no
  registry entry, reads as HITL and is never a dispatch candidate
  (`apps/mugicrew/registry/registry.go:74-82`, `119-131`,
  `apps/mugicrew/loop/loop.go:887-889`). ADR 0355's Context lists what an unknown
  kind does to a binary: silent failures in the TUI, withdraw and five readers of
  closed beads.
- A bead the older mugicrew files with the old label travels back, and the newer
  Device's loop refuses to start until `doctor fix`: the check "has no version
  flag, so a bead an old binary files after the cutover is caught too"
  (`apps/mugicrew/bd/legacytask.go:57-58`).

Leaves: no row is lost or rewritten wrongly by the sync. The newer Device halts
clean; the older one runs degraded until upgraded. A later format change would
behave this way only if it ships the same refusal.

## 9. How ADR 0384 and ADR 0437 bear on it

- ADR 0384 (mugicrew-a-restored-graph-runs-bd-migrate-schema…) relies on
  `bd migrate schema` being a writable open that rebuilds the ignored lane while
  main is current. That holds with a remote configured, because the gate lets an
  open through when main has nothing pending (§4, scratch run).
- ADR 0437's step 5 is the same command on a clone that already has the `sync`
  remote. It works only when the joining Device's bd has the same latest migration
  as the cloned database. An older bd is refused as in §3. A newer bd is refused as
  in §4, and `--force` there makes the joining Device the one migrator and puts
  the first Device in case 1 after its next pull.
- Neither ADR names a bd version match as a precondition.

## Open questions / gaps

- No second bd version was run. Cases 1, 2 and 4 used a hand-edited cursor and a
  hand-made column on bd 1.3.0. What a real later bd migration does in a merge
  against unpulled edits is unknown until that bd exists.
- Whether `bd recompute-blocked` takes a writable open, and so is refused in case
  2, was read from ADR 0445's description, not run.
- The effect on the sync of bd's refusals (class `repair`, push withheld) is
  derived from ADR 0446 §6; `mugicrew sync` is not built yet.
- Shape 3 of §6 (a merge error that is not a conflict) has no class of its own in
  ADR 0446. Whether it should hold is for the Spec.
- A `schema_migrations` or schema conflict raises a sync hold that
  `mugicrew sync --conflicts` and the resolve verb cannot show or settle. What the
  hold says then is for the Spec.
- Two Devices on different Dolt versions were not examined. Dolt refuses to read a
  root written at a higher feature version than its own (Dolt
  `libraries/doltcore/doltdb/root_val.go:166-175`; 2.3.4's is 7, `root_val.go:56`).
  install.md pins Dolt 2.5.0 while this devShell runs 2.3.4, and no 2.5.0 source
  was at hand to compare.
- Which bd verbs count as working-set reconcile commands, and so pass the gate at
  the old schema (§4), was not enumerated.
- The older mugicrew's behaviour on an unknown kind (§8) is read from today's
  registry and ADR 0355's Context, not from a run of a pre-rename binary.
