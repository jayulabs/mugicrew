# A cheap change probe for mugicrew's gated polling reads

Status: Research (input to the Spec of "mugicrew's polling reads stop keeping the Bead Graph's dolt server busy", mc-84ply)
Date: 2026-12-10
Bead: mc-84ply.2

## Purpose

The Chart settles change-gating for mugicrew's polling bd reads: one probe per
process over a direct read-only connection, a 30 s forced floor (Survey D2, D4,
D8). This note answers which single query that probe should be. It must change
whenever a row that `OpenSet`, `OpenList`, `InProgress`, `PausedList` or `Ready`
would return changes, it must not need a bd process, and it must be cheap. The
note also records what the probe cannot see.

Pinned versions: `bd version 1.3.0 (dev)` at
`/nix/store/d8q57kjnhp8n3kqjkh7zs82snbxwngqv-beads-1.3.0/bin/bd`. Its source is
the derivation's `src`, `/nix/store/rsg0aksz51xvzxqfag1fxdzp7xzm8rjl-source`
(written `<beads>/` below). `dolt version 2.3.4`. The live store is
`<workspace>/.beads` (`bd where --json`): `"dolt_mode": "server"`,
`"dolt_database": "<db>"` (`.beads/metadata.json`), server port 41833
(`.beads/dolt-server.port`).

## 1. The reads being gated and what they ask bd for

- `OpenSet` is `bd list --status open,in_progress,blocked,deferred -n 0 --json`
  (`apps/mugicrew/bd/bd.go:688-690`, argv built at `apps/mugicrew/bd/core.go:270-305`).
  The TUI's fast tier calls it (`apps/mugicrew/tui/live.go:287`).
- `OpenList` is `bd list --status open,in_progress,deferred`
  (`apps/mugicrew/bd/succession.go:1291-1293`).
- `InProgress` is `bd list --status in_progress` with `defaultListCap`
  (`apps/mugicrew/bd/succession.go:1298-1300`).
- `PausedList` is `bd list --all --label-pattern paused:*`
  (`apps/mugicrew/bd/bd.go:1021-1023`).
- `Ready` is `bd ready -n 0 --json` (`apps/mugicrew/bd/succession.go:1286`,
  `apps/mugicrew/bd/core.go:308-313`). Callers: the loop tick
  (`apps/mugicrew/loop/loop.go:766-778`, all four list reads) and the TUI
  (`apps/mugicrew/tui/live.go:395`).

mugicrew decodes these fields from each row: id, title, description, status,
labels, parent, priority, created/updated/started/closed timestamps, assignee,
issue_type, close_reason, created_by, external_ref, metadata, notes, design,
acceptance_criteria, comment_count, dependency_type and dependencies
(`apps/mugicrew/bd/succession.go:1129-1155`). It decodes no lease field. Grepping
`apps/mugicrew/bd` (non-test) for `lease|heartbeat|wisp|ephemeral` finds no
lease or wisp use.

## 2. Does bd commit every write, or leave writes in the working set?

**Every bd write in server mode mints its own Dolt commit.**

- `dolt.auto-commit` defaults to `"on"`
  (`<beads>/internal/config/config.go:260`). The live store does not override it:
  `bd config get dolt.auto-commit --json` gives `"value": "on"`.
- `writesCommitNow` is true for mode `on`
  (`<beads>/cmd/bd/dolt_autocommit.go:55-64`). In server mode the storage layer
  makes the version commit itself (`dolt_autocommit.go:66-75`, `:81-92`).
- The server-mode unit of work commits with `CALL DOLT_COMMIT('-Am', ?)`
  (`<beads>/internal/storage/uow/doltserver_tx.go:40`). It falls back to a plain
  SQL `COMMIT` with no Dolt commit only when the working set has no pending
  versioned change. Pending changes are measured by `HasPendingChanges`, which
  "excludes dolt_ignore'd tables" (`doltserver_tx.go:51-58`, `:74-89`). It also
  uses a plain `COMMIT` for the ephemeral form, which touches only ignored state
  such as the leases table (`doltserver_tx.go:33-43`).
- Live `dolt_log` shows one commit per bd verb: `bd: update mc-4s8wj`,
  `bd: close mc-zyxn5`, `bd: create issue`, `bd: dep add mc-msjcv.3 mc-msjcv.4`,
  and so on, each a few seconds apart (query
  `SELECT commit_hash, committer, message, date FROM dolt_log LIMIT 8`, run
  2026-12-10 22:09 UTC). `SELECT * FROM dolt_status` returned no rows: no
  versioned change was waiting in the working set.

So the versioned tables' working set equals HEAD between bd writes. These all
move on a bd write: `dolt_log` head, `@@<db>_head` / `DOLT_HASHOF('HEAD')`, the
working root (`@@<db>_working` / `DOLT_HASHOF_DB()`), and the hash of each
written table.

## 3. Which tables the reads join

- **Issue rows** come from `issues`, and from `wisps` for ephemeral beads. The
  search builder has merged issues and wisps legs
  (`<beads>/internal/storage/issueops/search.go:56-70`). The ready query has a
  wisp leg (`<beads>/internal/storage/issueops/ready_work.go:227-240`).
- **Labels** come from `labels` / `wisp_labels`
  (`<beads>/internal/storage/issueops/labels.go:20`, `:110`).
- **Dependencies** come from `dependencies` / `wisp_dependencies`. They carry
  the parent, the blocks edges, and readiness and deferred-parent exclusion
  (`<beads>/internal/storage/issueops/dependencies.go:498`, `:558`;
  `ready_work.go:543-560`). `bd ready` hydrates them with
  `GetDependencyRecordsForIssues` (`<beads>/cmd/bd/ready.go:380`, `:486`).
- **comment_count** comes from `comments` / `wisp_comments`
  (`<beads>/internal/storage/issueops/comments.go:154-175`). `bd list --json`
  emits `IssueWithCounts` (`<beads>/cmd/bd/list.go:265-285`).
- **Leases** are LEFT JOINed into every hydrated row
  (`<beads>/internal/storage/sqlbuild/sqlbuild.go:76-100`; the overlay columns
  are at `<beads>/internal/storage/issueops/scan.go:20-40`).

Dolt ignores these tables: `leases`, `wisps`, `wisp_%`, `events`,
`bd_events_journal`, `bd_events_seq`, `local_metadata`, `repo_mtimes` and
`ignored_schema_migrations` (live `SELECT * FROM dolt_ignore`). A write to them
never reaches `dolt_log`.

- **Leases.** bd's migration moved claim leases out of `issues` so that
  "heartbeats mint none" (commits), while "claim VISIBILITY still rides
  status/assignee on issues"
  (`<beads>/internal/storage/schema/migrations/0055_move_leases_to_table.up.sql`,
  header). A claim writes its versioned status/assignee change and also upserts
  a lease (`<beads>/internal/storage/domain/db/issue.go:516-522`). A heartbeat
  writes only the lease (`issue.go:1238-1250`;
  `<beads>/internal/storage/dolt/issues.go:447-448`). mugicrew decodes no lease
  column (§1), so lease-only changes are invisible to these reads as mugicrew
  consumes them. The probe need not cover `leases`. Live: `COUNT(*) FROM leases`
  is 0.
- **Wisps.** A write to a wisp would not reach `dolt_log`. Waking a wisp-only
  defer "mint[s] no version commit"
  (`<beads>/internal/storage/dolt/queries.go:67-71`). mugicrew creates no wisps:
  grepping `apps/mugicrew` `*.go` for `--ephemeral|"wisp"|mol wisp|"--wisp` finds
  0 matches. Live: `COUNT(*) FROM wisps` is 0.
- **mugicrew-owned table `mugicrew_liveness`.** It is not dolt_ignored
  (`apps/mugicrew/graphsync/sync.go:430-438`, "It is not in dolt_ignore"). Each
  graph sync cycle REPLACEs this Device's row and commits it with
  `CALL DOLT_COMMIT('-A', '--skip-empty', '-m', 'sync: commit before pull')`
  (`graphsync/sync.go:440-458`, `:405-418`, `:150`). No bd read joins it. It
  feeds none of the five reads, but it does move HEAD and the working root.

## 4. The probe

```sql
SELECT DOLT_HASHOF_TABLE('issues'),
       DOLT_HASHOF_TABLE('labels'),
       DOLT_HASHOF_TABLE('dependencies'),
       DOLT_HASHOF_TABLE('comments')
```

Run it on the direct connection to database `<db>`, branch `main`. Re-read when
the 4-tuple differs from the last one.

These four tables are every versioned table that feeds the decoded rows (§3).
Each hash is the table's content in the session's working set, so it moves on a
bd commit, on a merge pulled in by graph sync, and on any versioned write left
uncommitted (for example under `dolt.auto-commit` off/batch, or a raw `bd sql`).

Live trace: one sample per second for 90 s, 2026-12-10 22:09:36–22:11:09 UTC,
rows deduplicated on change. Columns are short hashes of head, working,
issues, labels, dependencies, comments, mugicrew_liveness, events and leases.

```
22:09:36  pn1oo1 vthntu  rqm69q tj215e kfj1e5 b8d0fq  ogv9p4 bq7c97 kfa2eq
22:09:39  ig3g9q uuh5om  rqm69q tj215e kfj1e5 b8d0fq  h27h55 bq7c97 kfa2eq
22:10:11  addbdd sjoto0  qvnstl tj215e kfj1e5 b8d0fq  h27h55 l66mfo kfa2eq
22:10:20  atgt0q crakub  cip9he tj215e kfj1e5 b8d0fq  h27h55 ai691f kfa2eq
```

Matched against `dolt_log`:

- `ig3g9q 22:09:38 sync: commit before pull` moved HEAD and the working root,
  and changed only `mugicrew_liveness`. The four-table probe held.
- `addbdd 22:10:10 bd: close mc-wuaek.34.2` and
  `atgt0q 22:10:20 bd: update mc-84ply.3` each moved `issues`, and the probe
  fired.

Why the other candidates lose:

- **`dolt_log` head / `@@<db>_head` / `DOLT_HASHOF('HEAD')`** catch every bd
  write in mode `on`. They also fire on every graph sync cycle's liveness commit
  (above), where no polled row changed. They miss uncommitted versioned writes.
- **`@@<db>_working` / `DOLT_HASHOF_DB()`** cover everything, including dolt_ignored
  tables. Live, `DOLT_HASHOF_DB()` equalled `@@<db>_working` (`6b0jj8fp…` both).
  They fire on liveness commits, and on `events` and lease heartbeats, none of
  which mugicrew decodes. They are a correct but noisier fallback.

## 5. Cost

Measured with the MariaDB client over one TCP connection to the live server.
Each figure is 200 calls in one session divided by 200, so it includes the round
trip and client overhead. Two runs, idle:

| query | run 1 | run 2 |
|---|---|---|
| `SELECT 1` | 1.82 ms | 2.11 ms |
| `@@<db>_head` | 2.08 ms | 2.37 ms |
| `DOLT_HASHOF('HEAD')` | 1.36 ms | 3.63 ms |
| `DOLT_HASHOF_DB()` | 2.47 ms | 3.26 ms |
| `@@<db>_working` | 1.80 ms | 3.67 ms |
| **four-table probe (§4)** | **1.97 ms** | **2.41 ms** |
| same plus four `wisp*` tables | 3.14 ms | 2.97 ms |
| `SELECT commit_hash FROM dolt_log LIMIT 1` | 1.61 ms | 2.01 ms |

Under load, with three concurrent loops of
`bd list --status open,in_progress,blocked,deferred -n 0 --json` running: the
four-table probe took 1.71 ms and 2.33 ms, and `SELECT 1` took 1.38 ms and
1.74 ms. The probe stays within noise of `SELECT 1`.

It does not scan. `EXPLAIN` of the probe shows a single row with `table NULL`,
`rows NULL` and no table access. Dolt answers it from table root hashes, as the
unchanged `labels`/`dependencies`/`comments` hashes across unrelated commits in
§4 show. A cold `mariadb` process plus connect plus probe took 21 ms. A
long-lived connection (D8) avoids that cost.

## 6. Changes that are not writes (time-driven)

- **`defer_until` passing.** The ready query excludes a bead deferred into the
  future, and a child whose parent's `defer_until` is in the future, by
  comparing against `UTC_TIMESTAMP()`
  (`<beads>/internal/storage/issueops/ready_work.go:235`, `:394-400`,
  `:510-560`). Nothing is written when the time passes, so no probe sees it.
  This is the one time-driven change in these reads.
  - bd turns it into a write lazily. Every `GetReadyWork` first runs
    `wakeExpiredDefers`, which flips each expired `deferred` row to `open`, sets
    `defer_until` to NULL, and commits
    (`<beads>/internal/storage/dolt/queries.go:57-80`, `:98-100`;
    `<beads>/internal/storage/issueops/wake_defers.go:37-40`, `:82-83`,
    `:109-119`).
  - `bd list` does not wake defers: the only callers are queries.go `:99`,
    `:110`, `:125` and `ready_claimer.go:50`.
  - So the first `bd ready` after the time passes writes a commit, which fires
    the probe and refreshes `OpenSet` / `OpenList` too. Survey D2's 30 s forced
    floor (it re-runs `Ready`) bounds the lag at about one floor interval.
- **Ready ordering.** The `hybrid` sort's 48 h "recent" cutoff is time-driven
  (`ready_work.go:445-463`), but `bd ready` defaults to `priority`
  (`<beads>/cmd/bd/ready.go:709`, also `:453`). mugicrew passes no `--sort`
  (`apps/mugicrew/bd/core.go:309`), so ordering is not time-driven.
- **Lease expiry** is time-driven, but only in `leases` columns that mugicrew
  does not decode (§3).

No other time-driven input to these five reads was found.

## 7. Blind spots

1. **Defer wake on a direct-SQL `Ready`.** If the hot reads move to direct SQL
   (route (d); the research beads "What SQL reproduces bd ready and the polled
   bd list reads row for row" and "Do the hot reads need the direct path once
   the probe gates them"), nothing runs `wakeExpiredDefers` from
   mugicrew any more. An expired defer then stays `status='deferred'` until some
   other bd ready runs. A direct `Ready` must reproduce the
   `defer_until <= UTC_TIMESTAMP()` predicate itself, or keep a periodic real
   `bd ready`, so the wake commit still happens.
2. **Wisps.** They are excluded from the probe because mugicrew makes none and
   the table is empty. A wisp created by a human `bd` call would show in
   `OpenSet` but would not fire the probe until the 30 s floor. Adding
   `wisps`/`wisp_labels`/`wisp_dependencies`/`wisp_comments` costs about 1 ms
   more (§5). But `DOLT_HASHOF_TABLE` on a missing table errors
   (`ERROR 1146 (HY000): table not found: no_such_table`). A graph restored from
   backup lacks the dolt_ignored tables (the Workspace's
   graph-backup Persistent Memory), so including them needs a fallback.
3. **bd config or custom statuses/types.** The `config`, `custom_statuses` and
   `custom_types` tables can change how bd filters rows without touching the
   four tables. This is rare; the floor covers it.
4. **Lease-only changes.** These are invisible by design (§3).

## Open questions / gaps

- The Spec should decide whether the probe adds `config`/`custom_statuses`/
  `custom_types`, and the wisp tables guarded against "table not found", or
  leaves both to the 30 s floor.
- Load figures are from a lightly loaded server: one TUI, one loop and three
  bd list loops. They do not show the probe's cost when the server is pinned
  near two cores (the Signal's original state).
- This note did not measure how often graph sync's liveness commit runs. That
  rate is how many extra re-reads a HEAD-based probe would cost.
- Whether the probe connection sees bd's commits without a new transaction,
  given the Go driver's autocommit default and Dolt's per-transaction snapshot,
  is unverified from Go. The MariaDB client trace in §4 used a fresh
  autocommit session per sample. The connection-lifecycle part of the Spec
  should pin this.
