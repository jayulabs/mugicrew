# Where bd sql's ~10 s read cutoff comes from, and whether one call can lift it

Status: Research (input to the Spec of "Reading the Bead Graph's identity stays fast and reliable at any history size", mc-9kmxj)
Date: 2026-12-08
Bead: mc-9kmxj.3

## Purpose

The reported Graph root reads (`bd sql --csv "SELECT commit_hash FROM dolt_commit_ancestors WHERE parent_hash IS NULL"`)
failed at about 10.3 s on bd 1.3.4 / Dolt 2.5.0. The Chart settled that the one cold scan runs "with its
timeout lifted if bd allows" and that a failure is classed retryable. This doc finds:

1. which layer imposes the cutoff;
2. whether a single `bd sql` call can lift it without changing it for every other bd read;
3. what a timeout looks like (stderr text, exit status) and whether mugicrew can tell it apart.

Sources: bd 1.3.4 source (`/nix/store/qd8cgi2szwi7fhbdgm015mlb9wq9k0iz-source`, the `src` of
`beads-1.3.4.drv`), its vendored go-sql-driver/mysql v1.10.0
(`/nix/store/w5ghjcg52jsv44hwks3bhkn9bg7zaxmv-beads-1.3.4-go-modules`), Dolt 2.5.0 source
(`/nix/store/jg91lbrib16pd85kj3hgwf4h4gipil94-source`), bd 1.3.0 source for cross-check
(`/nix/store/rsg0aksz51xvzxqfag1fxdzp7xzm8rjl-source`), and mugicrew's bd seam. Paths below
abbreviate these roots as `bd:`, `mysql:`, `dolt:` and `bd130:`.

## 1. The cutoff is the MySQL client's per-read deadline on bd's connection pool

- `bd sql` in server mode runs the query on the store's shared pool with `db.QueryContext(rootCtx, query)`
  (`bd:cmd/bd/sql.go:70,75,84`). No per-query `context.WithTimeout` is set on this path.
- That pool is opened by `openServerConnection`, which builds its DSN with `buildServerDSN`
  (`bd:internal/storage/dolt/store.go:2603-2606`).
- `buildServerDSN` sets `parsed.ReadTimeout = defaultPoolReadTimeout` and only replaces it if
  `cfg.PoolReadTimeout > 0` (`bd:internal/storage/dolt/store.go:2412-2415`).
- `defaultPoolReadTimeout = 10 * time.Second` (`bd:internal/storage/dolt/store.go:525`). The comment there
  says the default stays 10 s on purpose (bd-vz0y9) (`store.go:519-524`).
- The driver applies `ReadTimeout` as a deadline on each socket read: `SetReadDeadline(time.Now().Add(to))`
  before every `netConn.Read` (`mysql:github.com/go-sql-driver/mysql/connection.go:68-76`). So the cutoff
  is the longest the server may stay silent, not a cap on the whole query. The root query returns one
  row only after the full `dolt_commit_ancestors` scan, so the silence lasts as long as the scan.
- bd's own comment names this exact failure for long system-table scans: "the pooled 10s client timeout
  otherwise surfaces as an intermittent MySQL i/o timeout / invalid connection error"
  (`bd:internal/storage/dolt/store.go:1128-1139`).

**The other layers don't set this cutoff:**

- **mugicrew.** `execBd` runs `exec.Command("bd", args...)` with no context or deadline
  (`apps/mugicrew/bd/bd.go:59-70`). `readGraphRoot` calls `run("sql", "--csv", graphRootSQL)`
  (`bd.go:89-90`). `retrying` adds attempts and backoff but no timeout (`bd.go:41-54`, `retry.go:11-12,47-52`).
- **Dolt server.** The server-side `read_timeout_millis` defaults to `DefaultTimeout = 8 * 60 * 60 * 1000`
  (8 h) (`dolt:go/libraries/doltcore/servercfg/serverconfig.go:59,287`;
  `dolt:go/libraries/doltcore/servercfg/yaml_config.go:629-631`). The server config that bd writes for this
  Workspace (`.beads/dolt-server-config.yaml`) has only `log_level`, `behavior.auto_gc_behavior`,
  `listener.host/port`, `cfg_dir`, `user_session_vars`, `jwks`. It has no `read_timeout_millis`, so the 8 h
  default applies. The fields bd writes come from `buildDoltServerYAMLConfig`
  (`bd:internal/doltserver/doltserver.go:1290-1301`).
- **bd retry.** `bd sql` calls `db.QueryContext` directly and doesn't go through the store's `withRetry`
  (`bd:cmd/bd/sql.go:84-87`). On a read failure the driver returns `ErrInvalidConn`
  (`mysql:packets.go:52-59`), defined as `errors.New("invalid connection")` (`mysql:errors.go:20`).
  That isn't `driver.ErrBadConn`, so `database/sql` doesn't replay the query.

**Reproduction** (devShell bd 1.3.0, Dolt 2.3.4, this Workspace's server). bd 1.3.0 has the same constant
and DSN code (`bd130:internal/storage/dolt/store.go:512,2269-2271`):

```
$ bd sql --csv 'SELECT SLEEP(12) AS s'
[mysql] 2026/12/08 17:05:07 packets.go:58 read tcp 127.0.0.1:35490->127.0.0.1:41833: i/o timeout
Error: query error: invalid connection
exit=1 elapsed=10.196164082
```

The 10.2 s matches the reported ~10.3 s: the 10 s deadline plus process start and connection setup.

## 2. A single bd sql call can't lift it in bd 1.3.4: the documented override is never read on bd's CLI path

bd has an override, but its CLI path never reads it:

- The override chain is "caller override > env var > config.yaml > default". It reads
  `BEADS_DOLT_POOL_READ_TIMEOUT`, then the `dolt.pool-read-timeout` config key
  (`bd:internal/storage/dolt/open.go:335-344`; key allow-listed at `bd:internal/config/yaml_config.go:114`).
- That code is in `applyResolvedConfig` (`open.go:258`), and only `NewFromConfigWithCLIOptions` /
  `NewFromConfigWithOptions` call it (`open.go:131,161`).
- The root command's pre-run opens the store with `newDoltStore(rootCtx, doltCfg)`
  (`bd:cmd/bd/main.go:1875-1878`). In server mode that is `dolt.New(ctx, cfg)`
  (`bd:cmd/bd/store_factory.go:75-76`). `dolt.New` calls only `applyConfigDefaults`
  (`bd:internal/storage/dolt/store.go:1672-1677`), which doesn't read the pool timeouts. Nothing under
  `cmd/` sets `Config.PoolReadTimeout`: the only hit outside `internal/` is a test constant
  (`bd:cmd/bd/export_auto_test.go:1505-1520`).
- `bd sql` has no timeout flag. Its only flag is `--csv` (`bd:cmd/bd/sql.go:56`).

**Reproduction.** Setting the env var on the one call changed nothing. Each run was cut at 10.2 s:

```
$ BEADS_DOLT_POOL_READ_TIMEOUT=2s  bd sql --csv 'SELECT SLEEP(12) AS s'   -> i/o timeout, exit=1, elapsed=10.195905818
$ BEADS_DOLT_POOL_READ_TIMEOUT=30s bd sql --csv 'SELECT SLEEP(12) AS s'   -> i/o timeout, exit=1, elapsed=10.175281277
```

By the same code path, `dolt.pool-read-timeout` in `.beads/config.yaml` would also be ignored by `bd sql`.
That isn't run here, because it would change the shared config for every bd read. Either way, the env var is
the only per-process knob bd documents, and on this path it does nothing. **Conclusion:** bd 1.3.4 has no
supported way to lift the 10 s cutoff for one `bd sql` call. bd's own long-running reads avoid it internally
through `withReadTxLongTimeout` / `openLongTimeoutConn` (5 min) (`store.go:1128-1150`, `2423-2425`), and
`bd sql` doesn't use them.

## 3. What a timeout looks like, and whether mugicrew can tell it apart

- **Exit status:** 1. `HandleErrorRespectJSON` → `HandleError` prints `Error: <msg>` to stderr and returns
  `&exitError{Code: 1}` (`bd:cmd/bd/errors.go:138-148`). That is the same code as any other `bd sql`
  failure, so the exit status alone doesn't identify a timeout.
- **stderr:** two lines, both seen in the reproduction above:
  1. The driver's log line `[mysql] <date> <time> packets.go:58 read tcp <local>-><server>: i/o timeout`.
     The default logger writes it to stderr with the `[mysql] ` prefix (`mysql:errors.go:40`), and
     `mc.log(err)` writes it just before `ErrInvalidConn` is returned (`mysql:packets.go:58-59`). bd doesn't
     replace the driver logger: no `mysql.SetLogger` call outside tests.
  2. `Error: query error: invalid connection`, from `sql.go:84-86` when the deadline fires before the first
     result packet. If it fired while rows were streaming, the text would be `Error: reading rows: invalid
     connection` (`sql.go:121-122`).
- **What mugicrew sees:** `execBd` wraps the exit error with stderr, giving
  `bd sql --csv <query>: exit status 1: [mysql] ... i/o timeout\nError: query error: invalid connection`
  (`apps/mugicrew/bd/bd.go:63-66`). `readGraphRoot` wraps that as `bd: read Bead Graph root: ...`
  (`bd.go:91-92`).
- **Retry today:** none. `retryable` returns true only for an exit error whose text has a `retryOn` string:
  `1213 (40001)`, `already exists`, `connection refused`, `circuit breaker is open`
  (`apps/mugicrew/bd/retry.go:22,28-44`). A timeout has none of them, so it is one-shot.
- **Telling it apart:** `invalid connection` alone is ambiguous. bd also reports it for a pooled connection
  the server reaped (`bd:internal/storage/dolt/store.go:490-492`) and for a server-side read-timeout kill
  (`bd:cmd/bd/doctor/integrity.go:161-164`). The client-deadline case is marked by the driver's
  `i/o timeout` on a `read tcp` line (`mysql:packets.go:58` logging the `net` deadline error from
  `connection.go:71-75`). So `"i/o timeout"` in the wrapped error text, together with
  `"invalid connection"`, picks out this cutoff, and mugicrew could add it to `retryOn` or test for it
  separately. The test reads stderr text, not a typed error, so it only holds while bd keeps the driver's
  default logger.

## Open questions / gaps

- **bd version.** The reproduction ran on bd 1.3.0, the devShell's version, not 1.3.4. 1.3.4 wasn't run
  against the live graph, because a newer bd may reconcile versions or migrate on open. The 1.3.4 source
  paths cited (`store.go:2412-2415`, `open.go:335-344`, `store_factory.go:75-76`, `main.go:1875-1878`)
  match 1.3.0 on every point that matters, but the env-var no-op is shown only by reading 1.3.4's code.
- **Lifting it outside bd.** This doc didn't evaluate ways around bd for the cold scan: a direct MySQL
  connection to the server on `.beads/dolt-server.port`, or the `dolt` CLI as a client. Each would bypass
  the seam rule ("single shell-out choke point", `apps/mugicrew/bd/bd.go:1-4`). Whether that is acceptable
  is a Spec decision.
- **Fixing bd.** An upstream bd change could either read `PoolReadTimeout` on the `dolt.New` path or add a
  `bd sql` timeout flag. It is unknown whether that is wanted or planned. Neither is in 1.3.4.
- **Retry.** Retrying a timeout doesn't help a cold scan that always runs longer than 10 s: each retry hits
  the same deadline. It helps only near the boundary, as in the reported runs (6.5–9.4 s successes, 10.3 s
  failures). It is untested whether "retryable" in the Chart's settled failure clause should mean the
  Landing stays pending (an outer retry later), not an inner `retrying` replay.
- **Error text while streaming.** It is unverified whether the `dolt_commit_ancestors` root query fails as
  `query error:` or `reading rows:`. That depends on when go-mysql-server sends the result header for a
  one-row result after a long filter. Both texts contain `invalid connection`.
