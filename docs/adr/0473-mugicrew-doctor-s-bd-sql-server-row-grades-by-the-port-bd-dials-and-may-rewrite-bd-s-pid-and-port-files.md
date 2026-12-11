# ADR 0473: doctor's bd sql-server row grades by the port bd dials, and may rewrite bd's pid and port files

Status: Accepted
Date: 2026-12-09

Chart mc-hi5ac (prototype mc-hi5ac.4). Builds on ADR 0301
(mugicrew-doctor-prints-a-one-line-roll-call…) and ADR 0302
(mugicrew-doctor-s-to-fix-items-carry-the-fix…). Evidence:
apps/mugicrew/docs/research/bd-sql-server-holder-on-disk-and-recovery.md,
bd-sql-server-pid-and-port-file-races.md, and the prototype's measured matrix
(side ref refs/mugicrew/prototypes/mc-hi5ac).

## Context

When `.beads/dolt-server.pid`/`.port` disagree with the dolt sql-server that holds
the database's lock, bd 1.3.0 does not hang forever. Its behaviour, measured on
hand-built mismatches:

- **No usable port** (files absent, or a dead or non-dolt pid with a dead port):
  each bd command starts one rival server, which loses the lock. bd waits its own
  10 s ready timeout and exits 1 at about 10.5 s. Calls queue on
  `.beads/dolt-server.lock`, so N concurrent sessions finish at about N × 10.5 s;
  that queue is the observed "hang". `bd dolt status` reports "not running".
- **A dead or foreign port** with a live dolt pid: bd fails in about 0.1 s, every
  time. A foreign server's port earns the wrong advice "run bd bootstrap".
- **The port names the holder:** bd works whatever the pid file says, because it
  dials first and never checks the pid.

A probe that reads only files and `/proc` named the holder in every shape, with no
false positive on a healthy or stopped server. It finds the FLOCK WRITE owner of
`<doltDir>/<db>/.dolt/noms/LOCK` in `/proc/locks`, then that process's LISTEN
sockets. It runs in under 0.1 s. Rewriting both files to name the holder, bd's
own adopt via `bd dolt start` with only the port file set, and killing the holder
then deleting the files all restored bd. After a rewrite, `bd dolt stop` stops the
holder.

## Decision

1. **The bd sql-server row probes without bd** (Linux `/proc`; darwin `lsof`, else
   skip) and runs before every row that calls bd.
2. **Severity follows the port bd will dial, not the pid file.** That port is the
   port file's, or else `<doltDir>/config.yaml`'s `listener.port`. If it is one of
   the holder's 127.0.0.1 LISTEN ports, bd works and the row is **warn**: the pid
   file is wrong, so `bd dolt stop` would miss the holder. Later bd rows still run.
   Any other mismatch is **FAIL**, and later bd rows skip with
   "bd sql-server mismatch". A healthy server, or no holder at all (stopped), is ok.
3. **The rewrite is Safe under ADR 0302** only when the holder is bd-spawned and
   listens on exactly one 127.0.0.1 port. Bd-spawned means its cwd is `<doltDir>`
   and its cmdline carries `--config <this .beads>/dolt-server-config.yaml`.
   `mugicrew doctor fix` writes `dolt-server.pid` = holder and `dolt-server.port` =
   that port, while holding an exclusive flock on `.beads/dolt-server.lock` (bd's
   start mutex). The flock wait is capped, because each queued bd start holds the
   lock for about 10 s. Every other case is **Manual**:
   - a hand-run or systemd holder: stop it, or adopt it on purpose with
     `rm .beads/dolt-server.pid`, the port in `dolt-server.port`, then
     `bd dolt start`;
   - a holder on several ports: as above with its chosen port, or
     `kill -TERM <holder>` and delete both files. Killing drops every session's
     connection and skips bd's working-set flush, so doctor never does it.
4. **doctorBD gets a 15 s timeout.** That is above bd's own 10.5 s failure, so a
   lone failing bd still shows its own error. A timed-out row reads
   `FAIL <row>: bd did not answer in 15s`, and its To-fix item points at the bd
   sql-server row.

## Considered Options

- **Grade by the pid file** (any pid mismatch is FAIL): rejected. bd works in those
  states, and a FAIL would skip rows that can still report.
- **Rewrite for any holder in the data dir:** rejected. It hands a server bd did
  not start to bd's lifecycle (`bd dolt stop` would then stop it).
- **A timeout below 10.5 s:** rejected. It would replace bd's specific error with
  a generic timeout in the common single-session case.
