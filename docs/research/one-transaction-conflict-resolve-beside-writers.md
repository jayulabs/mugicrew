# One SQL transaction that merges, resolves and commits a cross-Device conflict beside live writers

Status: Measured (input to the Spec, mc-wuaek.2)
Date: 2026-11-29
Bead: mc-wuaek.2.9

## Purpose

ADR 0446 (mugicrew-a-sync-hold-stops-dispatch-only…) decided that
`mugicrew sync --ours <ids> --theirs <ids>` resolves a sync hold in one
transaction, so the conflict is never live for other writers, and kept a
fallback verb in case Dolt could not do it. Nothing was run. This doc is the
run. The decisions taken from it are ADR 0454
(mugicrew-the-sync-resolve-verb-is-one-transaction…).

**Answer.** It can. §2 is the working statement sequence. The fallback is not
needed.

## Setup

- Two scratch Bead Graphs in bd server mode ("Device A", "Device B"), bd 1.3.0,
  Dolt 2.3.4, cloned by ADR 0437's procedure, syncing through a scratch
  `file://` Dolt remote named `sync`. The graphs are small (tens of beads).
- Device A syncs first in every case, so Device B is the Device that halts.
- SQL goes through the dolt CLI, one connection per batch, as `mugicrew backup`
  does. A batch is composed before the connection opens: nothing can branch on a
  result in the middle of a transaction.
- The harness, its raw results (`results.jsonl`) and a click-through model are
  on the local side ref `refs/mugicrew/prototypes/mc-wuaek.2`, under
  `apps/mugicrew/prototype-sync-resolve-one-tx/`.

## 1. Caveats

- A `file://` remote takes no `--user`. Authentication was measured in
  `two-clone-sync-beside-writers-and-conflict-states.md` §2 and is not repeated.
- The graphs are small and their history short. The merge inside the
  transaction was not timed on a graph of the real one's size.
- Each case ran once or twice. A mid-transaction write was produced by holding
  the transaction open with `SELECT SLEEP(6)`, not by load.
- `comments` and `labels` never conflicted in any case; their pick statements
  ran but picked nothing.

## 2. The statement sequence

Connection 1, one batch:

    CALL DOLT_COMMIT('-A','--skip-empty','-m','sync: commit before pull');
    CALL DOLT_FETCH('--user',<user>,'sync','main');
    SET autocommit=0;
    CALL DOLT_MERGE('sync/main');
    -- for each bead-keyed table T (see below):
    SET foreign_key_checks=0;
    REPLACE INTO T (<cols>) SELECT <their_cols> FROM dolt_conflicts_T c
      WHERE <bead> IN (<theirs ids>) AND c.their_diff_type <> 'removed';
    SET foreign_key_checks=1;
    DELETE x FROM T x JOIN dolt_conflicts_T c ON <x.pk = c.our_pk>
      WHERE <bead> IN (<theirs ids>) AND c.their_diff_type = 'removed';
    DELETE c FROM dolt_conflicts_T c WHERE <bead> IN (<ours ids>, <theirs ids>);
    -- end for
    CALL DOLT_COMMIT('-A','-m','sync: resolve …');
    SET autocommit=1;
    -- per foreign key of the eight: delete orphans, ALTER TABLE … ADD CONSTRAINT

Then `bd recompute-blocked`, then on a second connection
`CALL DOLT_PUSH('--user',<user>,'sync','main')`.

- `<bead>` is `coalesce(c.our_K, c.their_K, c.base_K)`, where K is the table's
  bead column: `issues.id`, `dependencies.issue_id`, `labels.issue_id`,
  `comments.issue_id`, `child_counters.parent_id`.
- With autocommit off, `DOLT_MERGE` returns `conflicts found` and the conflict
  rows live in that session only. No `dolt_allow_commit_conflicts` is set.
- Keeping ours is deleting the conflict row: the session's working set already
  holds our row.
- `dolt_conflicts_T` exists and is empty for a table with no conflict, so the
  same batch text serves any conflict.
- `DOLT_COMMIT` commits the SQL transaction and makes the merge commit. It
  refuses while any conflict row is left (§4).
- Measured end to end: 0.2 to 0.26 s. The commit has two parents. Both Devices'
  pre-merge commits are in `dolt_log` on both Devices after Device A's next
  sync, and the two heads are equal.
- A bead deleted on one Device and edited on the other conflicts as
  `modified/removed` or `removed/modified`; picking theirs worked in both
  directions (the row is deleted, or put back).

### Two traps in the pick

- **`REPLACE` cascades.** `REPLACE INTO issues` deletes the row first, and with
  foreign-key checks on that delete cascades: a bead lost 3 labels and 1
  dependency. With `foreign_key_checks=0` around the statement nothing else is
  touched. An `UPDATE` with one correlated subquery per column also works.
- **`UPDATE … JOIN` fails on `dependencies`.** It raises `Check constraint
  "ck_dep_one_target" violated` even when only `created_at` is set. It works on
  `issues`.

## 3. Other connections while the transaction is open

The transaction was held open 6 s after the picks. From other connections,
2.5 s in:

| Probe | Result |
|-------|--------|
| `dolt_merge_status.is_merging` | 0 |
| `dolt_conflicts` | empty |
| `dolt_status` | empty |
| `bd create` | succeeds |
| `bd update --claim` | succeeds |
| `bd dep add`, `bd kv set` | succeed |

The conflict is never visible outside the resolving session.

What a write that lands mid-transaction does to the commit:

| The write lands on | Bead picked | Commit | Left behind |
|--------------------|-------------|--------|-------------|
| another bead | either | commits; the write is kept, and the merge commit's first parent is the writer's commit | nothing |
| the conflicted bead | ours | commits; the write is kept (its claim and our notes are both on the row) | nothing |
| the conflicted bead | theirs | fails, `Error 1213 (40001): serialization failure: this transaction conflicts with a committed transaction from another client, try restarting transaction.` | Device clean, not merging, 16 foreign keys, the write kept; the same batch then succeeds |
| a bead only the other Device had edited | either | fails, the same 1213 | Device clean; that bead is now edited on both Devices, so the same batch fails with `the table(s) issues are in conflict` until it is picked too |
| `config` (`bd kv set`) | either | commits | `config` stays uncommitted, as bd leaves it anyway |
| `bd dep add` | either | commits | `issues` stays uncommitted (the `is_blocked` flip), as bd leaves it anyway |

A failed batch closes its connection, which rolls the transaction back.

## 4. A conflict the picks do not cover

`CALL DOLT_COMMIT` fails with `Error 1105 (HY000): error: the table(s)
dependencies are in conflict`, naming the tables still conflicted. The Device
is unchanged: same head, clean working set, not merging, 16 foreign keys.

## 5. The list

The same merge, read and rolled back:

    SET autocommit=0;
    CALL DOLT_MERGE('sync/main');
    SELECT * FROM dolt_conflicts;
    SELECT * FROM dolt_conflicts_<T>;   -- per bead-keyed table
    ROLLBACK;

- 0.18 s. The Device's head, working set, merge status and foreign-key count
  are identical before and after.
- Each `dolt_conflicts_issues` row carries `base_<col>`, `our_<col>`,
  `their_<col>` for all 56 columns, with `our_diff_type` and `their_diff_type`.
- Two columns differ on every row both Devices edited, whatever the edit:
  `updated_at` and `row_lock`. The list should hide them.

By diff from the merge base instead (`dolt_merge_base('main','sync/main')`, then
the ids in both `dolt_diff(base,'main',T)` and `dolt_diff(base,'sync/main',T)`):

| Staged edit | By merge | By diff |
|-------------|----------|---------|
| Notes written on both | listed | listed |
| Title on A, priority on B, a different label on each | listed (`issues`) | listed (`issues` and `labels`) |
| The same blocker added on both | listed (`dependencies`) | listed (`issues` and `dependencies`) |
| A blocker added on A, the blocked bead retitled on B | **not listed: merges clean** | **listed** |

The diff over-reports. `bd dep add` changes `is_blocked` without touching
`updated_at` or `row_lock`, so that row merges cell by cell. The set by diff is
a superset of the set the merge reports, not equal to it.

## 6. The repairs

| Step | Inside the transaction | After the commit |
|------|------------------------|------------------|
| Foreign-key relink (the eight `ALTER TABLE … ADD CONSTRAINT`) | With conflicts unresolved, the `ALTER` forces a commit, which fails (`Merge conflict detected, transaction rolled back`) and rolls everything back. With them resolved it runs, but it commits the transaction before `DOLT_COMMIT` does. | On the same connection: 16 of 16 keys, working set clean |
| `bd recompute-blocked` | Not possible: a separate process and connection | Corrects the stale row (`Recomputed is_blocked: 1 row(s) corrected.`) and makes its own Dolt commit, `bd: recompute is_blocked (full)` |

- The merge commit leaves 8 of 16 foreign keys until the relink runs.
- After a merge where A made a bead wait on a blocker that B closed, the bead
  arrives `is_blocked = 1` and is missing from `bd ready` until
  `bd recompute-blocked`.
- `bd recompute-blocked` leaves the Device one commit ahead of the remote. A
  push placed before it does not carry the correction.
- Its commit changes `is_blocked` only (`updated_at` and `row_lock` are
  untouched). Both Devices correcting the same row made two commits that merged
  clean on the next sync.
- A failure after the merge commit leaves: the merge committed, the sync hold's
  cause gone (the next pull does not conflict), the keys severed or `is_blocked`
  stale, and nothing pushed. This is ADR 0446's `repair` class.

## 7. Kinds of conflict the list shows

| What happened | `dolt_conflicts_issues` | Other tables |
|---------------|-------------------------|--------------|
| One bead edited on both | one row, `modified/modified`, base present | none |
| The same child id minted on both | one row, `added/added`, `base_id` NULL | `dependencies` `added/added` (the parent-child row); `child_counters` `added/added` under the parent when the two Devices' counts differ |
| The same blocker added on both | none | `dependencies` `added/added`; the rows differ in `created_at` and `created_by` only |
| Deleted on one, edited on the other | one row, `modified/removed` or `removed/modified` | none |

- The same child id is told apart by `base_id IS NULL` with both diff types
  `added`. Picking it is not safe: labels do not conflict, so the surviving
  bead would carry both Devices' labels, and `child_counters` blocks the commit
  unless the parent is named too.
- The same blocker can be settled without a pick: deleting conflict rows where
  both sides added a row with equal `issue_id`, `type` and target keeps ours.
  Run alone it committed in 0.18 s and Device A fast-forwarded. The same
  statement does not settle a same-child-id collision (its `issues` row still
  blocks the commit).

## Open questions / gaps

- The merge inside the transaction on a graph of the real one's size and
  history depth was not timed, so the window in which a write can collide is
  not known for it.
- A conflict in a table with no bead column (`config`, `metadata`) was not
  produced. The batch would fail at the commit as in §4.
- `comments` and `labels` conflicts were not produced.
- ADR 0445's ordinary cycle pushes before `bd recompute-blocked`, so its
  correction commit travels one cycle late. §6 shows that is harmless.
