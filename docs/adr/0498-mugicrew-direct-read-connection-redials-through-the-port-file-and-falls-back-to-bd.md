# ADR 0498: the direct read connection redials through bd's port file, and a failed probe falls back to bd for that tick

Status: Accepted
Date: 2026-12-11
Builds on: ADR 0494 (mugicrew-gated-polling-reads-go-direct), which leaves how the connection finds and regains the server open. Finds the server from files alone, as ADR 0473 (mugicrew-doctor-s-bd-sql-server-row-grades…) does.

Chart mc-84ply (mugicrew's polling reads stop keeping the Bead Graph's dolt
server busy). The human settled it at prototype mc-84ply.8. The prototype is on
refs/mugicrew/prototypes/mc-84ply (`apps/mugicrew/prototypes/connlife/`): a
`CGO_ENABLED=0` harness on `go-sql-driver/mysql` v1.11.0 that holds one
connection while a scratch graph's server is stopped, killed and restarted
under it.

## Decision

1. **The database is read once, the port on every dial.** At open, the
   connection reads `dolt_database` from `.beads/metadata.json`. If
   `dolt_mode` is not `server`, there is no direct path and the process uses
   bd reads. The port is resolved inside a `driver.Connector`, which runs on
   every dial, in bd 1.3.0's order for an owned server:
   `BEADS_DOLT_SERVER_PORT`, then `.beads/dolt-server.port`, then
   `.beads/dolt/config.yaml` `listener.port`. So when `database/sql` replaces a
   dead connection, the new one goes wherever the server is now. The process
   keeps its one connection (`SetMaxOpenConns(1)`, no max lifetime).
2. **The DSN.** It uses user `root` with password `BEADS_DOLT_PASSWORD`,
   `tcp 127.0.0.1:<port>`, database `dolt_database`, `parseTime=true`,
   `loc=UTC`, `tls=false`, `timeout=500ms` and `readTimeout=5s`. That is
   bd's own DSN, apart from the timeouts. SQL that compares against the
   current time uses `UTC_TIMESTAMP()`, never `NOW()`.
3. **A failed probe falls back to bd for that tick.** If the probe fails, even
   after `database/sql`'s own redial, the process uses the ungated bd path
   for that tick's reads. Those are today's bd list / bd ready. They are a bd
   process, so they autostart a stopped server and rewrite the port file. At
   most one direct dial fails per tick. There is no retry loop and no backoff.
4. **The next tick tries direct first, and recovery forces a read.** In
   fallback, every tick probes direct before it falls back again. On the first
   success, the process resumes gated direct reads with one forced read. It
   never trusts a hash from before the outage.
5. **One warning per outage.** Losing the direct path warns once. A recovery
   logs one line and re-arms the warning, so a later outage warns again.

## Evidence

| run (80 s, probe 1 s, floor 10 s) | failed probes | bd reads | ticks with an old view | ends on |
|---|---|---|---|---|
| redial + bd fallback (chosen) | 3 (one per outage) | 3 | 0 | direct |
| redial + retry direct only | 33 | 0 | 33 | direct |
| port read once at open + bd fallback | 55 | 55 | 0 | bd, for good |

- Every restart moved the port. bd's stop removes the port file, and a crash
  leaves files that bd's next `IsRunning` removes; either way the next
  autostart takes an ephemeral port. The four ports seen were 34437, 40909,
  46633 and 35123. A port read once at open never comes back.
- If no other process runs bd, nothing restarts the server except the
  fallback's own bd read. With retry only, a lone TUI showed the last view
  until another process's bd autostarted the server.
- The change probe's hash was identical across restarts. The forced read on
  recovery costs about 0.06 s of server CPU per outage.
- Datetimes: on the live graph, all 49,180 issues and dependencies datetime
  values matched `bd list --all -n 0 --json` under `loc=UTC`. The bd dump was
  taken just before the read. Under `loc=Local`, all 49,180 were off by the
  zone offset. `parseTime=false`, with the bytes read as UTC, also matched. The
  columns are `datetime` at second precision. The server's `time_zone` is
  `SYSTEM`, so `NOW()` returns local wall time, 8 h off UTC here.

## Considered Options

- **Build the DSN once at open** (the mc-84ply.4 prototype). Rejected. The
  connection never finds a restarted server, which is on a new port in every
  case observed.
- **Retry direct only, and keep showing the last view.** Rejected. A stopped
  server stays stopped while no other process runs bd, and the view goes
  stale with only a warning.
- **Watch the port file (inotify) or stat it on each probe.** Not needed. A
  restart always kills the live connection, so the dial is the only moment
  the port matters.

## Consequences

- A TUI left alone can restart the Bead Graph's server through its fallback
  bd read, as today's ungated bd reads do.
- Port-file states that send bd itself to the wrong port (see
  `docs/research/bd-sql-server-pid-and-port-file-races.md`, case 4B) send the
  direct dial there too. The bd fallback then fails as today, and doctor's
  bd sql-server row is the repair (ADR 0473).
