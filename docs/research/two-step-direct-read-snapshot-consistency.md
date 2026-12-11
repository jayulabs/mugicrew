# Does the two-step direct read see one snapshot of the Bead Graph

Status: Research (input to the Spec of "mugicrew's polling reads stop keeping the Bead Graph's dolt server busy", mc-84ply)
Date: 2026-12-11
Bead: mc-84ply.9

## Purpose

ADR 0494 (mugicrew-gated-polling-reads-go-direct) makes every gated polling read
the two-step direct SQL of
`docs/research/direct-sql-reproducing-bd-ready-and-polled-bd-list-reads.md` (§3).
Step 1 fetches ids. Step 2 hydrates labels, comments, parent and dependencies
with a literal `IN` list. That doc left one gap open (Open questions, "Snapshot
consistency"): bd runs both steps in one transaction, so a write between the
steps cannot split them, but nobody had tested what the direct path sees.

This note answers four questions for Dolt sql-server as bd 1.3.0 runs it:

1. Does one read-only transaction around both steps give a consistent snapshot?
2. Does `AS OF` the probe's commit do the same?
3. What does it cost per read?
4. Can the probe hash and the read come from the same snapshot, so that no
   change is ever missed?

Pinned versions:

- `dolt version 2.3.4`, at `/nix/store/60r5ccfkw8k6q31f8g8qzab72kjjqhkx-dolt-2.3.4`.
  Its source is the derivation's `src`, `/nix/store/k0j9zmy5wq51mrwn9g6nv3ildp4hz28v-source`
  (written `<dolt>/` below, from `nix derivation show`).
- `bd version 1.3.0 (dev)`, with source at `/nix/store/rsg0aksz51xvzxqfag1fxdzp7xzm8rjl-source`
  (written `<beads>/`).
- `github.com/go-sql-driver/mysql v1.11.0`, the driver the prototype pins
  (`apps/mugicrew/prototypes/pollgate/go.mod` on `refs/mugicrew/prototypes/mc-84ply`).
  Its source is in the Go module cache (written `<driver>/`).

The Dolt docs site could not be fetched in this session: WebFetch was denied.
Every Dolt claim below is therefore cited to the Dolt 2.3.4 source and to
measurements, not to the docs.

## 1. What bd does, and what the prototype did

- **bd.** `withReadTx` opens `s.db.BeginTx(ctx, nil)`, runs the read body, and
  always rolls back (`<beads>/internal/storage/dolt/store.go:1024-1036`).
  `SearchIssuesWithCounts` (behind `bd list`) and the ready read both go through
  it (`<beads>/internal/storage/dolt/queries.go:40-48`; the ready path is at
  `queries.go:109-118`, per the sibling doc §2). So each bd read is one
  transaction.
- **The prototype's direct reads already ran in a transaction.** This corrects
  the bead's premise. `viaSQL` opens `db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})`,
  runs step 1 and step 2 on that `tx`, and defers `tx.Rollback()`
  (`apps/mugicrew/prototypes/pollgate/main.go:164-207` on `refs/mugicrew/prototypes/mc-84ply`).
  The slow tier does the same (`main.go:500-503`). What ran in autocommit was
  the **probe**: `probe` calls `db.QueryRow(probeSQL)` with no transaction
  (`main.go:210-219`). That is the "long-lived Go connection in autocommit"
  that ADR 0494's Evidence section describes.
- **Probe and read order in the prototype.** `tick` probes first, then runs
  each read in its own transaction, then stores the probe value it took
  *before* the reads (`main.go:246`, `:250`, `:262-272`). §5 explains why that
  order never misses a change.
- **The driver.** With `ReadOnly: true`, `BeginTx` sends
  `START TRANSACTION READ ONLY`; otherwise it sends `START TRANSACTION`
  (`<driver>/connection.go:149-163`, called from `BeginTx` at `:621-643`). With
  the default isolation it sends no `SET TRANSACTION ISOLATION LEVEL`
  (`connection.go:631-640`).

## 2. How Dolt 2.3.4 snapshots a transaction

- **Isolation level.** Both servers report `REPEATABLE-READ`. On the live server
  (port 41833, db `<db>`), `select @@transaction_isolation, @@autocommit,
  @@global.autocommit, @@dolt_transaction_commit, @@dolt_transactions_disabled`
  returned `REPEATABLE-READ 1 1 0 0`. A fresh `dolt sql-server` on 2.3.4
  returned the same isolation level and autocommit value. The live
  `dolt-server-config.yaml` sets only `log_level`, `auto_gc_behavior`, the
  listener, `cfg_dir`, `user_session_vars` and `jwks`. It does not change
  isolation or transactions.
- **The snapshot is the noms root at transaction start.** `StartTransaction`
  clears session state. Then, for every Dolt database under management, it
  takes "a snapshot of the current noms root" and builds the
  `DoltTransaction` from those roots
  (`<dolt>/go/libraries/doltcore/sqle/dsess/session.go:400-453`).
  `NewDoltTransaction` records `Ddb.NomsRoot(ctx)` per database as
  `dbStartPoints` (`dsess/transactions.go:103-127`).
- **All reads resolve from that root.** `TransactionRoot` returns the
  transaction's initial root (`dsess/session.go:2154-2168`). A branch's session
  state, meaning its HEAD commit and its working set, is resolved at that root:
  `ResolveCommitRefAtRoot` and `ResolveWorkingSetAtRoot` with
  `rootHash = TransactionRoot(...)` (`sqle/database_provider.go:1970-1995`).
  The snapshot is a single root for the whole database. So `issues`, `labels`,
  `comments` and `dependencies` all come from the same state; there is no
  per-table snapshot.
- **The snapshot starts at `START TRANSACTION`, not at the first read.**
  Scenario S3 in §4 shows this. A write committed after `BeginTx` returned, but
  before the transaction's first statement, was not seen.
- **Read-only is enforced.** An `UPDATE` inside a `ReadOnly` transaction failed
  with `Error 1792 (HY000): cannot execute statement in a READ ONLY transaction`
  (S6). `DoltTransaction.IsReadOnly` reports the characteristic
  (`dsess/transactions.go:156-158`). Inside that transaction,
  `SELECT @@transaction_read_only` still returned `0` (S8), so code cannot use
  that variable to check the mode.

## 3. What `AS OF` reads, and what the probe hashes

- **`AS OF '<commit>'` reads a committed root, never the working set.** Apart
  from the literals `WORKING` and `STAGED`, `resolveAsOfCommitRef` resolves the
  commit spec against `TransactionRoot` and returns `cm.GetRootValue(ctx)`, the
  commit's root (`sqle/database.go:1434-1474`; the dispatch is at `:1364-1377`).
- **The probe hashes the working set.** `DOLT_HASHOF_TABLE` reads
  `ds.GetRoots(ctx, dbName)` and hashes `roots.Working.GetTable(...)`
  (`sqle/dfunctions/hashof_table.go:60-80`). The session's roots are the
  transaction-scoped branch state of §2.
- So the probe and an `AS OF HEAD` read describe different states whenever a
  versioned change is uncommitted. S7 shows this: after a SQL write with no
  `DOLT_COMMIT`, the probe moved, `AS OF <HEAD hash>` still returned the old
  title, and the plain read returned the new one. bd in mode `on` commits
  every write (`docs/research/bead-graph-change-probe-for-gated-polling-reads.md`
  §2), so the two usually agree. The probe doc lists the cases where they do
  not: `dolt.auto-commit` off or batch, and a raw `bd sql` (§4 there).
- `AS OF` also needs one more query to learn the HEAD hash, and it must rewrite
  every table reference in both steps. Seven `FROM` clauses carry it in the
  measured shape. It is not cheaper (§6).

## 4. Measured: what a write between the two steps does

Throwaway harness at `/tmp/snaptest/prog/main.go`, outside the repo, built with
`CGO_ENABLED=0` against `go-sql-driver/mysql v1.11.0`. It ran against a scratch
`dolt sql-server` (2.3.4, port 41999, db `t`). The scratch database holds the
live graph's `issues`, `labels`, `dependencies` and `comments` schema, copied
with `SHOW CREATE TABLE` from the live server. Reader and writer are separate
`*sql.DB`s, each with `SetMaxOpenConns(1)` and the prototype's DSN options
`parseTime=true&loc=UTC` (prototype `main.go:328-335`).

The writer mirrors bd's server-mode unit of work: `BEGIN`, the statements,
`CALL DOLT_COMMIT('-Am', msg)`, `COMMIT`
(`<beads>/internal/storage/uow/doltserver_tx.go:40`). Its statements close
`a2`, retitle `a3`, delete `a4` and create `a5`. The reads are the real OpenSet
id query and hydration from the sibling doc §3. Output, verbatim:

```
S1 autocommit, two steps, bd-shaped write between them
  step1 ids: [a1 a2 a3 a4]  step2: {a1=open/one a2=closed/two a3=open/three-v2}
S2 BeginTx(ReadOnly), write between the two steps
  step1 ids: [a1 a2 a3 a4]  step2: {a1=open/one a2=open/two a3=open/three a4=open/four}
  after rollback, fresh step1: [a1 a3 a5]
S3 BeginTx(ReadOnly), write BEFORE the first statement in the tx
  step1 ids: [a1 a2 a3 a4]  step2: {a1=open/one a2=open/two a3=open/three a4=open/four}
S4 probe inside the same tx as both steps
  probe before tx: g7kr8l.rtd82r.koc13e.e9kcqc  in tx: g7kr8l.rtd82r.koc13e.e9kcqc  in tx after write: g7kr8l.rtd82r.koc13e.e9kcqc  read: [a1 a2 a3 a4] {a1=open/one a2=open/two a3=open/three a4=open/four}
  next autocommit probe: v9jkav.rtd82r.koc13e.e9kcqc  changed vs the tx's: true
S5 long-lived autocommit connection: does the probe see a commit without a new tx?
  before: g7kr8l.rtd82r.koc13e.e9kcqc  after: v9jkav.rtd82r.koc13e.e9kcqc  moved: true
S6 write in a ReadOnly tx
  error: Error 1792 (HY000): cannot execute statement in a READ ONLY transaction
S7 AS OF HEAD vs an uncommitted working-set write
  probe moved on working-set write: true
  AS OF HEAD read: {a1=open/one a2=open/two a3=open/three a4=open/four}
  working-set read: {a1=open/one-uncommitted a2=open/two a3=open/three a4=open/four}
S8 what a ReadOnly BeginTx sends (check @@transaction_read_only inside)
  inside: 0  after: 0
```

Reading the results:

- **In autocommit, the two steps tear (S1).** Each step sees the latest state.
  `a4` was in step 1 but was deleted before step 2, so the read silently
  dropped it. `a2` passed step 1's `status IN (open,…)` filter but was
  hydrated as `closed`, so the read returned a row its own filter excludes.
  `a3` came back with the new title next to the old rows. These are the
  "drop a row" and "hydrate a stale one" cases the bead names.
- **In one read-only transaction, the two steps agree (S2, S3).** Both steps
  saw the pre-write state, even when the write landed between `BeginTx` and
  the first statement. The next transaction saw the write (`[a1 a3 a5]`).
- **A probe in the same transaction matches the read exactly (S4).** Inside
  the transaction, the probe hash did not move across the write, and the read
  matched it. The next autocommit probe moved, so the change was picked up on
  the following tick.
- **The autocommit probe sees commits on a long-lived connection (S5).** No new
  transaction is needed. This closes the probe doc's open question ("Whether
  the probe connection sees bd's commits without a new transaction…") for
  `go-sql-driver/mysql v1.11.0` against Dolt 2.3.4.

## 5. Probe and read from one snapshot, so a change is never missed

The probe gates a read. A change is missed only if the stored "last seen" hash
describes a state *newer* than the data the read returned. Then a later probe
equals the stored hash, and the change never triggers a read. That happens
only if the probe is taken **after** the read's snapshot. The orders compare
like this:

| order | missed change? | redundant read? |
|---|---|---|
| probe (autocommit), then read in its own tx, store that probe (prototype `main.go:246-272`) | no: a write between probe and read is in the data, and the next probe differs from the stored one | yes, one per such write |
| `BEGIN RO`; probe; step 1; step 2; `ROLLBACK`; store the in-tx probe (S4) | no | no: the stored hash is exactly the data's state |
| read, then probe, store that probe | **yes**: a write between read and probe is never re-read | — |
| `AS OF <HEAD>` read, gated by the working-set probe | data and hash describe different roots (§3) | — |

So yes: the probe and the read can come from the same snapshot by running the
probe as the first statement of the read's read-only transaction. That is the
only order where the stored hash is exactly the state the read returned.

A cheap shape that keeps the idle tick in autocommit:

1. Each tick: autocommit probe. If it equals the stored hash and the floor has
   not expired, stop.
2. Otherwise: `BEGIN READ ONLY`; probe again; run every read this tick needs;
   `ROLLBACK`. Store the in-transaction probe.

The read pays one extra ~1 ms probe, and the idle path pays no `BEGIN` or
`ROLLBACK`.

Two traps follow from §2:

- **A transaction left open freezes the probe.** In S4 the probe inside the
  transaction did not move across a committed write. On a single-connection
  pool (`SetMaxOpenConns(1)`, prototype `main.go:334`), a transaction that is
  never closed also blocks every other query on that pool. Every read
  transaction must end on all paths (`defer tx.Rollback()`, as `viaSQL` and
  bd's `withReadTx` do).
- **Separate transactions are separate snapshots.** The prototype runs each
  of a tick's reads in its own transaction (`main.go:262-270`, one `viaSQL`
  per read). So the loop's OpenList, InProgress, PausedList and Ready, or the
  TUI's OpenSet and Ready, can each come from a different state of the graph.
  Each read is internally consistent. Reads that are mutually consistent need
  all of a tick's reads in one transaction.

## 6. Cost per read

**Bare transaction overhead, on a quiet server.** Scratch server, 2,000 calls
per row, two rounds, using the server's own `/proc/<pid>/stat` utime+stime:

```
round 1  SELECT 1, autocommit             wall  0.771 ms/call  server CPU  0.785 ms/call
round 1  BEGIN RO; SELECT 1; ROLLBACK     wall  1.111 ms/call  server CPU  0.995 ms/call
round 1  probe, autocommit                wall  0.863 ms/call  server CPU  0.850 ms/call
round 1  BEGIN RO; probe; ROLLBACK        wall  1.176 ms/call  server CPU  1.115 ms/call
round 2  SELECT 1, autocommit             wall  0.733 ms/call  server CPU  0.650 ms/call
round 2  BEGIN RO; SELECT 1; ROLLBACK     wall  1.123 ms/call  server CPU  0.940 ms/call
round 2  probe, autocommit                wall  0.949 ms/call  server CPU  0.885 ms/call
round 2  BEGIN RO; probe; ROLLBACK        wall  1.342 ms/call  server CPU  1.180 ms/call
```

Wrapping a statement in `START TRANSACTION READ ONLY … ROLLBACK` costs about
0.2–0.3 ms of server CPU and 0.3–0.4 ms of wall time. That is two more
statements on the connection.

**The real OpenSet read, on the live graph.** Port 41833, db `<db>`, 74
OpenSet rows, 100 calls per row, three rounds, started 2026-12-11T01:34:16Z.
Read-only queries only, while the crew was writing:

```
round 1  V0 probe, autocommit                       wall    0.73 ms/call  server CPU    1.60 ms/call
round 1  V1 probe in BEGIN RO..ROLLBACK             wall    1.31 ms/call  server CPU    1.90 ms/call
round 1  V2 two-step, autocommit                    wall   18.83 ms/call  server CPU   41.20 ms/call
round 1  V3 two-step in BEGIN RO..ROLLBACK          wall   21.67 ms/call  server CPU   76.20 ms/call
round 1  V4 probe+two-step in one RO tx             wall   23.00 ms/call  server CPU   72.70 ms/call
round 1  V5 two-step AS OF <HEAD hash>, autocommit  wall   22.20 ms/call  server CPU   62.60 ms/call
round 2  V0 probe, autocommit                       wall    1.00 ms/call  server CPU    5.00 ms/call
round 2  V1 probe in BEGIN RO..ROLLBACK             wall    2.38 ms/call  server CPU   12.50 ms/call
round 2  V2 two-step, autocommit                    wall   19.78 ms/call  server CPU   49.70 ms/call
round 2  V3 two-step in BEGIN RO..ROLLBACK          wall   20.82 ms/call  server CPU   67.20 ms/call
round 2  V4 probe+two-step in one RO tx             wall   22.48 ms/call  server CPU   60.60 ms/call
round 2  V5 two-step AS OF <HEAD hash>, autocommit  wall   22.07 ms/call  server CPU   81.50 ms/call
round 3  V0 probe, autocommit                       wall    1.04 ms/call  server CPU    1.40 ms/call
round 3  V1 probe in BEGIN RO..ROLLBACK             wall    2.15 ms/call  server CPU    8.60 ms/call
round 3  V2 two-step, autocommit                    wall   22.70 ms/call  server CPU   87.20 ms/call
round 3  V3 two-step in BEGIN RO..ROLLBACK          wall   20.78 ms/call  server CPU   65.50 ms/call
round 3  V4 probe+two-step in one RO tx             wall   24.32 ms/call  server CPU   85.30 ms/call
round 3  V5 two-step AS OF <HEAD hash>, autocommit  wall   22.12 ms/call  server CPU   71.90 ms/call
```

- **Wall time.** The transaction adds about 1–3 ms to a ~19–23 ms read.
  Autocommit ran 18.8–22.7 ms and the transaction 20.8–21.7 ms. Adding the
  probe inside brought it to 22.5–24.3 ms.
- **Server CPU on the live server is noise-bound.** Crew writes land on the
  same process. The autocommit variant ranged 41–87 ms and the transaction
  variant 65–76 ms per call, so the rounds overlap. The quiet-server figure
  (~0.25 ms) is the overhead to use. It is under 1% of a direct read.
- **`AS OF` is not cheaper.** It ran 22.1–22.2 ms wall, the same as or more than
  the transaction, before counting the extra `DOLT_HASHOF('HEAD')` query.
- **ADR 0494's gate figures already include the transaction.** The prototype's
  direct reads ran in `BeginTx(ReadOnly)` (§1), so the measured "gated direct"
  0.63 / 0.80 s/min already pays for it. Moving the probe into the read's
  transaction adds one ~1 ms probe per *fired* read, not per tick (§5 shape).
  At ADR 0494's ~10 fired reads a minute that is about 10 ms/min, against a
  1 s/min gate.

## 7. Answer

- **Snapshot.** Yes. One `START TRANSACTION READ ONLY` (Go:
  `BeginTx(ctx, &sql.TxOptions{ReadOnly: true})`) around step 1 and step 2
  gives both steps one snapshot of the whole database. The snapshot is Dolt's
  noms root taken at `START TRANSACTION` (§2). In autocommit the two steps tear
  (S1).
- **`AS OF`.** Not recommended. It reads a commit root, while the probe hashes
  the working set. It misses uncommitted versioned writes that the probe sees
  (S7). It costs an extra query and a rewrite of every table reference, and it
  is no cheaper (§3, §6).
- **Cost.** About 0.25 ms of server CPU and 0.3–0.4 ms of wall time per read on
  a quiet server. Under 1% of a ~20 ms direct read. ADR 0494's measured gate
  figures already include it.
- **Probe.** Run the probe as the first statement of the read's transaction,
  and store that value. Hash and data then come from the same snapshot, and no
  change is missed or read twice (§5). The prototype's order, probe first in
  autocommit and then the read, also never misses a change; it can re-read
  once. Never store a probe taken after the read.

## Open questions / gaps

- **Dolt docs not consulted.** WebFetch was denied this session, so Dolt's own
  documentation on transaction isolation and `AS OF` was not read. The findings
  rest on the Dolt 2.3.4 source and on the measurements above. A later bead
  with web access could check them against
  `docs.dolthub.com` (concepts/dolt/sql/transaction; querying-history).
- **The autocommit path in go-mysql-server was not read.** Its source is not in
  the local Nix store. That an autocommit statement gets a fresh
  `StartTransaction`, and so the latest root, is shown by S5 only, not by a
  source citation.
- **Do a tick's reads need to agree with each other?** The prototype runs one
  transaction per read (§5). Whether the loop's four reads, or the TUI's OpenSet
  and Ready, must come from one snapshot depends on how mugicrew combines them.
  This note does not settle that; the Spec should. Putting them in one
  transaction costs nothing extra (§6).
- **Server CPU under load is unresolved.** The live per-call server CPU figures
  overlap across variants (§6). Only the quiet-server overhead is clean.
- **`bd` writes under `dolt.auto-commit` off or batch** were not exercised
  against a live bd. S7 stands in for them with a raw SQL write that has no
  `DOLT_COMMIT`.
