# Whether the dolt CLI client sets a read deadline of its own on a long query

Status: Research (input to the Spec for the cold Graph root scan fallback, mc-9kmxj)
Date: 2026-12-09
Bead: mc-9kmxj.7

## Purpose

ADR 0477 (mugicrew-the-cold-graph-root-scan-falls-back…) reruns a cold Graph
root scan through the `dolt` CLI client when bd's 10 s pool read timeout cuts
off `bd sql`. Its Consequences section says the decision rests on one fact that
hadn't been checked: that the `dolt` client sets no short read deadline of its
own
(`apps/mugicrew/docs/adr/0477-mugicrew-the-cold-graph-root-scan-falls-back-to-the-dolt-client-on-bd-s-read-timeout-and-is-warmed-at-loop-start-and-by-doctor.md`,
Consequences). This doc checks that fact in the Dolt source and with a timed
run.

**Finding:** the client has no read deadline. Run as
`dolt --host … --port … --no-tls -u root -p '' --use-db <db> sql -r csv -q …`,
it builds a go-sql-driver DSN with no `readTimeout`, so the driver sets no
socket read deadline. The command's context is `context.Background()` with only
a cancel attached. This holds at both 2.3.4 and 2.5.0, and nothing on the
command line can raise or set a deadline. A 12 s query and a 70 s query both
finished with exit 0. The only limit on this route is the server's own read
timeout, which defaults to 8 h.

## 1. The invocation under question

`backup.doltSQL` runs
`dolt --host 127.0.0.1 --port <dolt-server.port> --no-tls -u root -p "" --use-db <dolt_database> sql -r csv -q <q>`
with no context or timeout on the `exec.Command`
(`apps/mugicrew/backup/backup.go:133-138`). ADR 0477 Decision 1–2 reuses this
exact route for the scan fallback.

Versions in scope: doctor's floor is `2.3.0`, warning from `2.6.0`
(`apps/mugicrew/doctor_tools.go:67`), and the install hint pins a 2.5.0 tarball
(`apps/mugicrew/doctor_render_test.go:95`). The dolt on PATH here reports
`dolt version 2.3.4` (`dolt version`, run 2026-12-09). Source read: tag
`v2.3.4` (commit `373301a5`) and tag `v2.5.0` (commit `ea6ad5e1`) of
github.com/dolthub/dolt. Line numbers below are from v2.3.4 unless a line says
otherwise.

## 2. How the client builds its connection

- `--host`/`--port` go to `sqlserver.BuildConnectionStringQueryist`
  (`dolt:go/cmd/dolt/dolt.go:674`).
- That function parses a DSN from `servercfg.ConnectionString(clientConfig, dbName)`.
  It then overrides only `DBName`, `Addr` and (by TLS mode) `TLS`/`AllowFallbackToPlaintext`,
  and opens the connection through `mysql.NewConnector` → `sql.OpenDB`
  (`dolt:go/cmd/dolt/commands/sqlserver/queryist_utils.go:80-108`). It doesn't
  set `ReadTimeout`, `WriteTimeout` or `Timeout`.
- `ConnectionString` writes `user:pass@tcp(host:port)/db`, or the unix-socket
  form. The only parameter it ever appends is `?allowCleartextPasswords=1`
  (`dolt:go/libraries/doltcore/servercfg/serverconfig.go:456-471`). So the DSN
  carries no `readTimeout`.
- Each query runs as `c.connection.QueryContext(ctx, query)` with the
  caller's context (`queryist_utils.go:146-148`).
- In v2.5.0, `queryist_utils.go` is byte-identical to v2.3.4, and so is the
  `ConnectionString` function body (`diff` of both, run 2026-12-09: no output).
- `grep -rn 'readTimeout\|ReadTimeout' go/cmd/dolt` (v2.5.0, tests excluded)
  finds only server-side sites: `sqlserver.go:197` (the `sql-server -t`
  flag), `server.go:1239,1257` and `command_line_config.go:254-255,476`. None
  of them is on the client path.

## 3. What the MySQL driver does with no readTimeout

Dolt v2.3.4 and v2.5.0 both pin `github.com/go-sql-driver/mysql v1.9.3`, with no
`replace` directive (`dolt:go/go.mod:20` at v2.3.4, `:19` at v2.5.0). Source
read: driver tag `v1.9.3` (commit `62984ada`).

- `NewConfig()` leaves `ReadTimeout` at zero. Its defaults set only `Loc`,
  `MaxAllowedPacket`, `Logger`, `AllowNativePasswords` and `CheckConnLiveness`
  (`go-sql-driver:dsn.go:91-99`). `ReadTimeout` changes only when the DSN carries
  `readTimeout=` (`dsn.go:609-610`).
- Every packet read goes through `readWithTimeout`. It calls
  `SetReadDeadline` only `if to > 0` (`go-sql-driver:connection.go:67-74`). The
  liveness check does the same, `if mc.cfg.ReadTimeout != 0`
  (`connection.go:699-701`).
- So with Dolt's DSN, the driver never puts a read deadline on the socket.
  This is the reverse of bd, which sets `parsed.ReadTimeout = defaultPoolReadTimeout`
  (10 s) on the same driver
  (`apps/mugicrew/docs/research/bd-sql-read-timeout-source-and-per-call-override.md`,
  citing `bd:internal/storage/dolt/store.go:525,2412-2415`).

## 4. The command's context

- `main` starts from `ctx := context.Background()` (`dolt:go/cmd/dolt/dolt.go:434`)
  and adds only a cancel: `ctx, stop := context.WithCancel(ctx)`. It passes
  that to `doltCommand.Exec` (`dolt.go:571-572`).
- `-q` sends the query straight to `queryMode(queryist.Context, …)`
  (`dolt:go/cmd/dolt/commands/sql.go:244-248`). No `context.WithTimeout` or
  `WithDeadline` call appears in `dolt.go`, `commands/sql.go` or `cli/`
  (grep, run 2026-12-09). The only `signal.NotifyContext` sites, at
  `sql.go:853,1074`, cancel on SIGINT/SIGTERM and don't set a deadline.

## 5. The run

The run used dolt 2.3.4 against a throwaway `dolt sql-server -H 127.0.0.1 -P 33977`
on a fresh `dolt init` repo, so bd's server was not touched. The client was
invoked with backup.go's exact flags:

```
$ dolt --host 127.0.0.1 --port 33977 --no-tls -u root -p '' --use-db probe sql -r csv -q "select sleep(12) as s"
s
0
exit=0 elapsed=12s
$ dolt --host 127.0.0.1 --port 33977 --no-tls -u root -p '' --use-db probe sql -r csv -q "select sleep(70) as s"
s
0
exit=0 elapsed=70s
```

Both queries returned their row with exit 0, past bd's 10 s and past 60 s.

## 6. The limit that does apply on this route

The server's connection read timeout is the only limit: `DefaultTimeout = 8 * 60 * 60 * 1000`
ms, "8 hours, same as MySQL" (`dolt:go/libraries/doltcore/servercfg/serverconfig.go:59`).
The sql-server passes it into `ConnReadTimeout` (`dolt:go/cmd/dolt/commands/sqlserver/server.go:1239,1257`
at v2.5.0). bd's server runs with this default; the earlier research doc
records that bd's server config sets no `read_timeout_millis`
(`apps/mugicrew/docs/research/bd-sql-read-timeout-source-and-per-call-override.md:48-51`).

## 7. Answer to the bead's question

- **Client-side timeout:** none. No read, write or dial deadline is set on this
  route, and the command's context has no deadline (§2–§4).
- **Its default / how to raise it:** nothing to raise. The CLI has no client
  flag for it, and the DSN it builds can't be given extra parameters from the
  command line (§2).
- **Consequence for ADR 0477:** the unverified fact in its Consequences holds
  at 2.3.4 and 2.5.0. The `dolt` client fallback finishes a scan that runs
  longer than 10 s, or longer than 60 s (§5). It is bounded only by the
  server's 8 h read timeout (§6), or by the caller if it puts a context on
  the `exec.Command`. A direct MySQL connection from Go isn't needed for this
  reason.

## Open questions / gaps

- Dolt 2.6.0 and later weren't read. Doctor only warns from 2.6.0
  (`doctor_tools.go:67`), so a later Dolt could add a client deadline unnoticed.
  The run in §5 would catch that if it were kept as a check.
- The run used dolt 2.3.4 only. For 2.5.0 the finding rests on the identical
  source (§2–§3), not on a run.
- `backup.doltSQL` runs with no caller-side timeout
  (`backup/backup.go:133-138`). If that seam moves into `bd/` as ADR 0477
  Decision 2 says, a wedged server would hang the scan for up to the server's
  8 h. Whether the shared seam should take a context with a bound is a Spec
  question, not a Dolt one.
