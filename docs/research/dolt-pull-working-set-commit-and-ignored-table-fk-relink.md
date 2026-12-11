# What a bare DOLT_PULL needs before and after it on a bd graph

Status: Research (input to the Spec, mc-wuaek.2)
Date: 2026-11-29
Bead: mc-wuaek.2.7

## Purpose

`mugicrew sync` runs its own `DOLT_PULL` and `DOLT_PUSH` (see
`apps/mugicrew/docs/research/bd-sync-remote-auth-and-exit-code-states.md` §8). ADR
0437 (mugicrew-a-second-device-clones-the-sync-database…), Consequences, left two
things for the verb: bd leaves some writes uncommitted, so a bare pull refuses and
a push does not carry them; and a pull drops the foreign keys on the tables bd
lists in `dolt_ignore`. This doc finds the cause of each in source and says what
the verb runs before and after its pull.

**Answer.**

- **Before the pull (and so before the push):** one
  `CALL DOLT_COMMIT('-Am', <message>, '--author', <author>)`, as a single
  autocommit statement, with "nothing to commit" treated as success. It is what
  `bd dolt commit` runs (§3). It is data-safe beside live bd writers; the cost is
  that a concurrent writer's rows can land under the sync's message (§4). The pull
  can still refuse if a writer dirties the working set between the two statements,
  so the pair needs a bounded retry (§4).
- **After every pull that moved the branch, fast-forward included:** for each of
  the eight foreign keys bd lists, if it is missing, delete the orphaned rows and
  re-add the constraint. This is `bd doctor --fix`'s "Clone-Local FKs" fix and
  nothing else of it (§7). bd's own pull does not do this (§6).
- A fetch, a push, a commit and an up-to-date pull do not drop the keys (§5).

Sources. bd is the source tree of the pinned package, `rev refs/tags/v1.3.0`
(`bd version` prints `bd version 1.3.0 (dev)`). Dolt is `rev refs/tags/v2.3.4`
(`dolt version` prints `dolt version 2.3.4`). bd paths are relative to the bd repo
root, Dolt paths to the Dolt repo's `go/` directory. "Scratch run" means the
experiment in §5, run with the pinned `dolt` binary on a throwaway database with a
`file://` remote, without bd and away from this Workspace's graph.

## 1. Which bd writes stay uncommitted, and for how long

This graph runs in server mode with `dolt.auto-commit` on:
`bd config get dolt.auto-commit` prints `on`.

- In server mode with mode `on`, the storage layer makes one Dolt commit per write
  transaction; the post-command flush is embedded-only (bd `cmd/bd/main.go:1792-1803`,
  `cmd/bd/dolt_autocommit.go:112-117`).
- **Config writes get no Dolt commit at all.** `DoltStore.SetConfig` commits a SQL
  transaction and stops (bd `internal/storage/dolt/config.go:15-31`). `bd remember`,
  `bd kv set` and `bd config set` mark the command as a write
  (bd `cmd/bd/memory.go:74-78`, `cmd/bd/config.go:271-275`, `cmd/bd/kv.go:199`), but
  the epilogue that would commit it is `maybeAutoCommit`, which returns at once
  when the store is not embedded (bd `cmd/bd/main.go:302`, `1984-1988`,
  `cmd/bd/dolt_autocommit.go:112-117`).
- Even the plain store `Commit` skips the `config` table on purpose, so that an
  automatic commit never sweeps "a concurrent writer's half-applied issue_prefix
  change" (bd `internal/storage/dolt/store.go:3180-3183`, `3198-3211`,
  `3308-3313`). bd's own comment says the result: "those rows sit permanently
  uncommitted" (bd `store.go:3213-3219`).
- `SetMetadata` (the tracked `metadata` table) has the same shape: a SQL
  transaction and no Dolt commit (bd `internal/storage/dolt/config.go:87-91`).
- A write whose Dolt commit fails after its SQL commit also stays in the working
  set: the regular transaction commits first, then `StageAndCommit` runs
  (bd `internal/storage/dolt/transaction.go:260-273`).
- Under `--dolt-auto-commit batch` or `off`, every write stays uncommitted until an
  explicit commit (bd `cmd/bd/dolt_autocommit.go:25-47`,
  `internal/storage/dolt/store.go:3514-3519`). Not this graph's mode.

How long: until one of four things commits the working set.

| What | Call | Source |
|------|------|--------|
| `bd dolt commit`, `bd vc commit` | `CommitAll`: `DOLT_COMMIT('-Am', msg, '--author', …)` | bd `cmd/bd/dolt.go:729-749`, `store.go:3487-3506` |
| bd's own pull (`bd sync`, `bd dolt pull`) | `commitBeforePull` (§2) | bd `store.go:4228-4235` |
| bd stopping its sql-server | `DOLT_COMMIT('-Am', 'auto-flush: commit working set before server stop')`, no author | bd `internal/doltserver/doltserver.go:1658`, `1702-1721` |
| any other writer's `-Am` | sweeps it | §4 |

The live graph shows the state today. `bd sql "select * from dolt_status"` prints
one row, `config | 0 | modified`, and
`bd sql "select diff_type, coalesce(to_key,from_key) k from dolt_diff('HEAD','WORKING','config')"`
prints `modified | kv.memory.<memory-key>`: a `bd remember` that no commit
has picked up.

## 2. What bd's own pull commits first, and under which author

- `pullFromRemoteUnchecked` calls `commitBeforePull(ctx, "auto-commit before
  pull")` before the transport, and treats "nothing to commit" as fine
  (bd `store.go:4224-4235`).
- `commitBeforePull` is `commitWorkingSet` in mode `configIncludeUserKVOnly`
  (bd `store.go:3238-3240`). It does not use `-A`:
  - It reads `dolt_status`, minus every table matching a `dolt_ignore` pattern
    (bd `store.go:3289-3295`).
  - If `config` is dirty, it reads `dolt_diff('HEAD','WORKING','config')` and
    **refuses the whole commit** when any dirty key lacks the `kv.` prefix: "refusing
    to auto-commit N dirty internal config key(s) before pull … commit or revert
    these explicitly with `bd dolt commit` first" (bd `store.go:3325-3329`,
    `3414-3441`).
  - It then runs `CALL DOLT_ADD(?)` per table and
    `CALL DOLT_COMMIT('-m', ?, '--author', ?)` (bd `store.go:3345-3358`).
- The author is `committerName <committerEmail>` (bd `store.go:3170-3172`), which
  default to `GIT_AUTHOR_NAME` and `GIT_AUTHOR_EMAIL` from bd's environment, else
  `beads` and `beads@local` (bd `store.go:1448-1458`). On this graph
  `bd sql "select committer, email, message from dolt_log limit 4"` prints
  `beads | beads@local` on every row.
- It commits other writers' rows too. bd's sync loop says so: the pre-merge
  auto-commit "stages and commits whatever is dirty … committing that writer's
  already-SQL-committed rows under this sync's author. That is pre-existing
  behavior … and is data-safe" (bd `cmd/bd/sync.go:339-347`).
- No lock joins the commit to the pull: the commit is at bd `store.go:4229`, the
  transport at `4264`, with only a head read between them. bd covers the gap with
  its bounded retry loop (bd `cmd/bd/sync.go:336-347`).

## 3. Why the bare pull refuses, and what does not block it

- `DOLT_PULL`'s merge path returns `ErrUncommittedChanges` ("cannot merge with
  uncommitted changes") in two cases: the staged root differs from HEAD, or the
  working set holds a change to any table that is not ignored
  (Dolt `libraries/doltcore/sqle/dprocedures/dolt_pull.go:274-297`,
  `dolt_merge.go:56`).
- Changes to ignored tables alone do not block: "We allow changes to ignored
  tables" (Dolt `dolt_pull.go:288-290`). So `events`, `leases`, the `wisp` tables
  and the rest never need committing, and cannot be.
- Scratch run, with one tracked `config` row modified:
  `call dolt_pull('sync','main')` prints `cannot merge with uncommitted changes`;
  after `call dolt_commit('-Am', …)` the same pull prints `0,0,merge successful`.
- A push carries commits only, so an uncommitted `config` row is not pushed
  (ADR 0437, Consequences). The same pre-pull commit covers it, because the verb
  pulls before it pushes.

## 4. Is a DOLT_COMMIT -Am by mugicrew beside live writers safe

Safe for the data. It can misattribute a commit, and it is wider than bd's own
pre-pull commit in one way.

- **bd already runs `-Am` on a live server.** `bd dolt commit` and `bd vc commit`
  go through `CommitAll` (bd `cmd/bd/dolt.go:739-749`, `store.go:3487-3506`), and
  the server-stop flush is a bare `-Am` (bd `doltserver.go:1721`).
- **Sweeping a writer's rows is expected.** Sessions on one branch share the
  working set, so "a concurrent writer's DOLT_COMMIT can sweep this operation's
  rows under ITS message … The data is intact either way" (bd `store.go:3556-3567`).
  Every per-write commit helper treats the resulting "nothing to commit" as benign
  (bd `store.go:3552-3568`,
  `internal/storage/versioncontrolops/commit.go:86-100`,
  `internal/storage/dolt/ephemeral_routing.go:385-398`). The cost is a bd write
  whose `bd: update <id>` commit message is replaced by the sync's.
- **`-Am` does not stage ignored tables.** `CommitAll`'s comment says "'-A' skips
  those" (bd `store.go:3484-3486`). Scratch run: after `-Am` with an ignored
  `events` table present, `dolt_diff where commit_hash = hashof('HEAD')` lists only
  `config`, and the foreign key on `events` is still there.
- **The author can be set.** Scratch run on a sql-server:
  `call dolt_commit('-Am','am','--author','mugicrew <m@x>')` shows `mugicrew` as
  the committer in `dolt_log`. Without `--author` Dolt uses the SQL user (bd
  `store.go:3351-3352`).
- **Wider than bd's pull in one way:** it commits a dirty internal config key such
  as `issue_prefix`, which `commitBeforePull` refuses (§2). bd's reason is a
  concurrent prefix rename caught half way (bd `store.go:3180-3183`). The verb can
  copy bd's screen: read `dolt_diff('HEAD','WORKING','config')` first and refuse on
  a key without the `kv.` prefix. Nothing in mugicrew writes config today
  (`grep -rn '"config", "set"' apps/mugicrew --include='*.go'` finds only a `glab`
  call, `apps/mugicrew/doctor.go:903`).
- **Run it as one autocommit statement, not inside an open transaction.** bd
  records that `DOLT_ADD` and `DOLT_COMMIT` inside a still-open SQL transaction
  stage from the session's BEGIN-time root and can write concurrently changed rows
  back to their old values (bd `ephemeral_routing.go:340-359`). That hazard is bd's
  statement; it was not checked against Dolt's source here.
- **The commit and the pull are two statements.** A writer can dirty `config`
  between them and the pull refuses again. bd has the same gap and retries a
  bounded number of times (§2).

## 5. Which operations drop the foreign keys

**Every pull that moves the branch drops them, a fast-forward included.** ADR 0437
recorded the merging case only.

Why, from Dolt's source:

- A table's foreign keys are stored on the root value, not in the table
  (Dolt `libraries/doltcore/doltdb/root_val.go:1145-1177`).
- A merge builds the merged root from the three commit roots, and its foreign-key
  collection from those same roots (Dolt `libraries/doltcore/merge/merge.go:67-86`,
  `343-351`). An ignored table is in no commit, so its keys are in none of them.
- The new working root is the merged root with each working-only table put back by
  table hash (Dolt `dprocedures/dolt_merge.go:575-581`, `607-618`;
  `doltdb/root_val.go:486-499`). The fast-forward path does the same from the
  target commit's root (Dolt `dolt_merge.go:365-376`). The table and its rows
  return; the root-level keys do not.

Scratch run (Dolt 2.3.4; a tracked `issues` table, an ignored `events` table with
`fk_events_issue … on delete cascade on update cascade`; the count is
`information_schema.table_constraints` rows of type `FOREIGN KEY` on `events`):

| Operation | `dolt_pull` row | Keys after |
|-----------|-----------------|-----------|
| fast-forward pull | `1,0,merge successful` | 0 |
| merging pull | `0,0,merge successful` | 0 |
| up-to-date pull | `0,0,cannot fast forward from a to b. a is ahead of b already` | 1 |
| `dolt_fetch` | | 1 |
| `dolt_push` | | 1 |
| `dolt_commit('-Am', …)` | | 1 |
| `dolt_add` then `dolt_commit('-m', …)` | | 1 |
| `dolt_reset('--hard')` | | 0 |
| `dolt_checkout('<table>')` | | 0 |

The fast-forward and merging rows were repeated through a `dolt sql-server` on a
private port with the same result. Rows in the ignored table survive the pull
(`select count(*) from events` unchanged).

## 6. Does bd's own pull re-link them

No.

- The only code that re-adds these constraints outside migrations is
  `relinkSeveredCloneLocalFKs`, called by `fix.CloneLocalFKEnforcement`, whose one
  caller is the `"Clone-Local FKs"` case of `bd doctor --fix`
  (bd `cmd/bd/doctor/fix/clone_local_fks.go:115-133`, `cmd/bd/doctor_fix.go:329-330`;
  `grep -rn CloneLocalFKEnforcement` over the tree finds no other caller).
- The pull path has no such step: after the transport it verifies the pull landed
  and recomputes `is_blocked` (bd `store.go:4264-4282`).
- bd's own comment states the loss "survives server restarts, and nothing re-links
  it" (bd `clone_local_fks.go:11-17`). The comment names only hard resets; §5 shows
  pulls belong on the list.
- So wrapping `bd sync` would not have avoided this.

## 7. What breaks while they are severed

The eight keys (bd `clone_local_fks.go:34-43`), all `ON DELETE CASCADE ON UPDATE
CASCADE`: `events.fk_events_issue` to `issues`; and on the `wisp` tables
`fk_wisp_dep_issue`, `fk_wisp_dep_wisp_target`, `fk_wisp_dep_issue_target`,
`fk_wisp_labels_issue`, `fk_wisp_comments_issue`, `fk_wisp_events_issue`,
`fk_wisp_child_counters_parent`. On this graph all eight are present today
(`bd sql` over `information_schema.table_constraints` lists 8 rows), `events`
holds 25706 rows, and `wisps` and `leases` hold none.

- **Enforcement stops and orphans accumulate.** bd: "enforcement stays off across
  server restarts and orphaned rows accumulate until the constraint is re-added"
  (bd `cmd/bd/doctor/agent.go:466`). Scratch run, key severed: an `events` row for
  a missing issue inserts, and deleting an issue leaves its `events` row behind.
- **`events` cleanup on issue delete is the exposed case.** bd's delete counts the
  `events` rows (bd `internal/storage/issueops/delete.go:240-241`) and lists
  `events` among the tables the delete cascade fans out to, "invisible to the SQL
  we issue" (bd `internal/storage/dolt/transaction.go:815-819`,
  `internal/storage/issueops/wisp_routing.go:237-243`). No explicit delete of
  `events` rows was found in `delete.go`.
- **The wisp keys are not relied on.** bd deletes wisp auxiliary rows itself,
  because "some deployed stores enforce this via FK ON DELETE CASCADE and some do
  not" (bd `internal/storage/dolt/wisps.go:297-310`).
- **bd keeps working.** `bd doctor` reports the check as a warning that does not
  fail the run (bd `cmd/bd/doctor.go:965-968`). ADR 0437 found a second Device
  usable with these tables empty.
- **mugicrew reads none of these tables.** A grep of `apps/mugicrew` for the wisp,
  lease and event tables in non-test Go finds no SQL against them; its own SQL
  reads `dolt_commit_ancestors`, `dolt_remotes` and `dolt_log`
  (`apps/mugicrew/bd/bd.go:99`, `apps/mugicrew/backup/backup.go:34`, `44`).
- **A pull makes orphans even with the keys in place.** When the pulled commits
  delete an issue, the merge does not cascade into the ignored `events` table,
  because the table is put back whole (§5). So after a pull the repair must expect
  orphans, not only missing constraints.

## 8. A narrower repair than bd doctor --fix

No bd flag runs this one fix.

- `bd doctor --fix` applies every fixable check in one ordered pass
  (bd `cmd/bd/doctor_fix.go:258-266`). `--check` takes `artifacts`, `conventions`,
  `pollution` and `validate` (`bd doctor --help`), and `--check=validate --fix`
  covers duplicates and orphaned dependencies, not this check
  (bd `cmd/bd/doctor_validate.go:84-88`). `bd doctor --fix -i` confirms each fix
  by prompt, which a verb cannot drive.

The narrow repair is the fix's own SQL, per key in bd's list, when
`information_schema.TABLE_CONSTRAINTS` has no row for it
(bd `clone_local_fks.go:69-108`, `137-175`):

    DELETE FROM <table> WHERE <col> IS NOT NULL
      AND NOT EXISTS (SELECT 1 FROM <ref> r WHERE r.<refcol> = <table>.<col>);
    ALTER TABLE <table> ADD CONSTRAINT <name> FOREIGN KEY (<col>)
      REFERENCES <ref> (<refcol>) ON DELETE CASCADE ON UPDATE CASCADE;

- The delete must come first. Scratch run: with an orphan present the `ALTER`
  fails with `cannot add or update a child row - Foreign key violation on fk:
  fk_events_issue`; after the delete it succeeds and the key enforces again.
- The repair leaves the tracked working set clean. Scratch run: `dolt_status` is
  empty after the `ALTER`, so it needs no commit and does not block the next pull.
- bd skips a key whose table is absent (bd `clone_local_fks.go:72-81`).
- The list is bd's, pinned to its schema version; bd guards it with a drift test
  against a freshly migrated store (bd `clone_local_fks.go:26-33`). A copy in
  mugicrew drifts when bd's schema changes. Reading the keys from
  `information_schema` before the pull and re-adding the ones missing after it
  would not drift.

## 9. What mugicrew sync runs

In order, each over the SQL route `mugicrew backup push` already uses
(`apps/mugicrew/backup/backup.go:62-75`):

1. Optional screen: refuse if `dolt_diff('HEAD','WORKING','config')` shows a dirty
   key without the `kv.` prefix (§2, §4).
2. `CALL DOLT_COMMIT('-Am', <message>, '--author', <author>)`, autocommit, "nothing
   to commit" is success (§4).
3. `CALL DOLT_PULL('--user', <user>, 'sync', 'main')`. On `cannot merge with
   uncommitted changes`, go back to step 2, a bounded number of times (§2, §4).
4. If the pull moved `main`: the per-key orphan delete and `ADD CONSTRAINT` of §8.
   An up-to-date pull needs none (§5).
5. The `is_blocked` repair, already owed from
   `bd-sync-remote-auth-and-exit-code-states.md` §8.
6. `CALL DOLT_PUSH('--user', <user>, 'sync', 'main')`. Nothing is needed after it
   (§5).

## Open questions / gaps

- The scratch run used one ignored table with one key, a `file://` remote, and the
  `dolt` CLI plus a plain `dolt sql-server`. It was not run on a bd graph with all
  eight keys, nor against the remotesapi. ADR 0437's prototype saw the eight keys
  severed after a merging pull on a real bd graph; the fast-forward case on a bd
  graph is inferred from §5.
- Whether the orphan delete on `events` loses anything a human wants. On the first
  sync after another Device deleted issues it removes those issues' `events` rows,
  which is what the cascade would have done.
- `ALTER TABLE … ADD CONSTRAINT` beside live bd writers was not exercised. bd runs
  it from `bd doctor --fix` with no stated guard for concurrent writers.
- The in-transaction lost-update hazard of §4 is bd's comment, not read from Dolt.
- Whether mugicrew should set an author distinct from `beads <beads@local>` on its
  pre-pull commit, and what message, is a Spec choice. Who a bare `DOLT_PULL`'s
  merge commit names as committer on the bd server was not established (the
  scratch run's merge commit showed `t`, that database's configured user), nor
  whether the pull accepts `--author`.
- How often a live loop re-dirties the working set between steps 2 and 3 was not
  measured. Only config and metadata writes can (§1), and no mugicrew code path
  found here makes one.
- No source was found for bd deleting `events` rows explicitly on issue delete;
  the search covered `internal/storage/issueops/delete.go` only.
