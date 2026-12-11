# What a bd sql-server holding the database looks like on disk and in the process table, and which recovery bd accepts

Status: Research (input to the Spec of Chart "mugicrew doctor names a bd sql-server holding the database that bd's pid and port files don't point at, and says how to recover", mc-hi5ac)
Date: 2026-11-30
Bead: mc-hi5ac.3

## Purpose

The Chart's doctor row must name a sql-server that holds the Workspace's
database while `.beads/dolt-server.pid` and `.beads/dolt-server.port` point
elsewhere, and it must do this **without calling bd** (Chart Notes, mc-hi5ac.1).
This doc establishes, for bd 1.3.0 and dolt 2.3.4:

- what bd and dolt write for a running server;
- which facts identify the holder (Linux `/proc`, darwin `lsof`);
- what "holds the database" means;
- how each mismatch shape plays out in bd's code;
- which recoveries bd accepts, and whether rewriting the pid and port files to
  name the holder could meet the safe-fix test of ADR 0302
  (mugicrew-doctor-s-to-fix-items-carry-the-fix…).

The root cause of the mismatch is out of scope: that question belongs to the
sibling research "How bd 1.3.0 can leave its pid and port files pointing away…".

**Sources.** All are pinned:

- **bd:** the Nix store source the devShell builds bd from,
  `/nix/store/rsg0aksz51xvzxqfag1fxdzp7xzm8rjl-source`. The pinned binary
  `/nix/store/d8q57kjnhp8n3kqjkh7zs82snbxwngqv-beads-1.3.0/bin/bd` is built from
  it (its `.drv` names that source), and `cmd/bd/version.go:19` reads
  `Version = "1.3.0"`. bd paths below are relative to that root.
- **dolt:** `/nix/store/k0j9zmy5wq51mrwn9g6nv3ildp4hz28v-source`. Its
  `go/cmd/dolt/doltversion` reads `Version = "2.3.4"`, matching `dolt version`
  → `dolt version 2.3.4`. Dolt paths are prefixed `dolt:`.
- **Live observation:** the main Workspace's `.beads/` and its running server
  (PID 2222273), read on 2026-11-30 with `ls`, `cat`, `/proc/<pid>/*` and
  `/proc/locks`. In this state the pid file and the holder agree.

## 1. What bd writes under `.beads/` for a running server

These are bd's own server files, all inside the beads dir:

| File | Written by | Content |
|---|---|---|
| `dolt-server.pid` | `Start` after spawn (`internal/doltserver/doltserver.go:1575`), or the adopt branch (`:1459`) | decimal PID, no newline |
| `dolt-server.port` | `writePortFile`, temp-file-then-rename (`:499-519`), from `Start` (`:1581`), the adopt branch (`:1460`) and `EnsurePortFile` (`:524-536`) | decimal port |
| `dolt-server.lock` | `Start` opens it and `flock`s it exclusively for the whole start (`:1327-1355`) | empty |
| `dolt-server.log` | spawned server's stdout and stderr (`:1439`, `:1519-1520`) | dolt log |
| `dolt-server-config.yaml` | `Start` rewrites it on **every spawn attempt**, when dolt supports `archive_level` (`:1484-1512`) | `listener.host/port`, `log_level`, `cfg_dir`, `auto_gc_behavior.archive_level: 0` (`:1282-1302`) |

The filenames are defined at `:85-86` and `:370-373`; the config file's name
is at `:1173-1177`. `StateFilePaths` lists all of them (`:1809-1819`).

**The spawned argv** is either
`dolt sql-server --config <abs .beads/dolt-server-config.yaml>`
(`:1311-1318`, `:1497`) or, with an older dolt,
`dolt sql-server -H <host> -P <port> --loglevel=warning` (`:1151-1167`). The
child's working directory is the Dolt data dir: `cmd.Dir = doltDir`
(`:1518`). It is detached (`:1522`).

**Proxied mode** writes different files. The dbproxy spawn path keeps its own
`proxy-child.pid` and `proxy-child.lock` under the proxied server root
(`internal/storage/dbproxy/server/doltserver.go:35-36`, `:223`, `:240`, `:250`).
This Workspace is not proxied:

- `.beads/metadata.json` reads `"dolt_mode": "server"`;
- the live holder's cmdline is the direct `--config` form, not the dbproxy one;
- no `proxy-child.*` file exists in `.beads/`.

**Live `.beads/`** (2026-11-30):

- `ls -la .beads/` shows `dolt-server.pid`, `dolt-server.port`,
  `dolt-server.lock` (0 bytes), `dolt-server.log` and `dolt-server-config.yaml`.
- `cat .beads/dolt-server.pid` → `2222273`.
- `cat .beads/dolt-server.port` → `41833`.
- `dolt-server-config.yaml` reads `listener: host: 127.0.0.1, port: 41833` and
  `cfg_dir: <workspace>/.beads/dolt/.doltcfg`.

**Dolt's own record of a running server.** dolt writes a second file, inside
the data dir: `<doltDir>/.dolt/sql-server.info`, formatted `pid:port:secret`.
The code is `dolt:go/cmd/dolt/commands/sqlserver/creds.go:32` (name),
`:59-61` (path) and `:75-97` (format). The live copy reads
`2222273:41833:a01d1c77-…`.

Dolt registers the service that writes this file (`InitServerLocalCreds`,
`dolt:.../sqlserver/server.go:915-925`) after the lock check (`:206-220`) and
after the SQL listener service. Its stop hook removes the file (`:920-922`).
Two consequences:

- A server that lost the lock never writes `sql-server.info`.
- A SIGKILLed server leaves the file behind, naming a dead PID. Dolt's own
  reader treats a dead PID as stale and deletes the file
  (`creds.go:110-116`).

bd never reads `sql-server.info`: grepping the bd source for `sql-server.info`
in non-test `.go` files finds nothing.

## 2. What "holds the database" means

**The lock.** Dolt's journaling store takes an exclusive file lock on
`<db>/.dolt/noms/LOCK`, using `github.com/dolthub/fslock`:

- `dolt:go/store/nbs/journal.go:695-720`, with the lock filename at
  `dolt:go/store/nbs/file_manifest.go:46`;
- the lock timeout is 100 ms (`file_manifest.go:47`);
- on timeout the store opens **read-only** (`journal.go:712-718`).

**A second server refuses to start.** `sql-server` runs
`AssertNoDatabasesInAccessModeReadOnly` over every database. It fails with
`ErrCouldNotLockDatabase` (`dolt:.../sqlserver/server.go:79`, `:206-220`):

> database "%s" is locked by another dolt process; either clone the database to run a second server, or stop the dolt process which currently holds an exclusive write lock on the database

That service is registered at `:220`, before `InitSQLServer` (`:915`). So a
losing second server exits **before it listens on any port** and before it
writes `sql-server.info`.

**On Linux the lock is a `flock`**, and `/proc/locks` shows it. For the live
holder:

```
42: FLOCK  ADVISORY  WRITE 2222273 00:24:25372 0 EOF   # .beads/dolt/.dolt/noms/LOCK (inode 25372)
59: FLOCK  ADVISORY  WRITE 2222273 00:24:25945 0 EOF   # .beads/dolt/<db>/.dolt/noms/LOCK (inode 25945)
```

The holder takes one lock per Dolt database under the data dir:

- the data dir itself (`.beads/dolt/.dolt`), which dolt names database "dolt";
- `<dolt_database>`, here `<db>` from `metadata.json`;
- its stats store (`.beads/dolt/.dolt/stats/.dolt/noms/LOCK`, open as fd 32).

`ls -l /proc/2222273/fd` shows these LOCK files open read-write: fds 7, 12
and 32.

**Precise definition.** The holder is the process whose `flock` WRITE lock
covers the inode of `<doltDir>/<dolt_database>/.dolt/noms/LOCK`. At most one
process can hold it. `.beads/dolt-server.lock` is a different lock: bd's
start mutex. It is held only while `Start` runs, and the live `/proc/locks`
shows no lock on its inode (24534).

**Field evidence that the lock decides who serves.** The live
`.beads/dolt-server.log` holds 24 lines with that refusal text
(`grep -c 'is locked by another'` → `24`). Lines 196-213 show 9 consecutive
pairs of:

- `Starting server with Config HP="127.0.0.1:<ephemeral>"`
- `database "dolt" is locked by another dolt process…`

each on a different ephemeral port, followed by a successful start on
`127.0.0.1:41833`. This is bd's ephemeral-port retry loop
(`doltserver.go:1473-1556`, `maxEphemeralPortAttempts = 10` at `:91`) spawning
losers while another process held the lock.

## 3. Facts that identify the holder without calling bd

The facts below are listed in order of reliability, and a probe needs no bd
to read any of them. `<doltDir>` is the Workspace's Dolt data dir (here
`.beads/dolt`), and `<cfg>` is `.beads/dolt-server-config.yaml`.

1. **The lock owner (decisive, Linux).** Find the `/proc/locks` FLOCK WRITE
   line whose `dev:inode` matches
   `stat <doltDir>/<dolt_database>/.dolt/noms/LOCK`. The PID column is the
   holder. This reads one file, with no per-process scan.
   - Live: inode 25945, then line 59, then PID 2222273.
   - The `dev` field is printed as major:minor in hex (`00:24`), so a probe
     must compare it to the file's `st_dev`, not only to the inode.
2. **The listening port (Linux).** Every socket of the holder appears as a
   `socket:[inode]` link in `/proc/<pid>/fd`. The port comes from the
   `/proc/net/tcp` (and `tcp6`) row in state `0A` (LISTEN) with that inode.
   - Live: `0100007F:A369 … 0A … 38927292`, which is 127.0.0.1:41833 (0xA369).
   - The host column also matters: bd dials `cfg.Host`, 127.0.0.1
     (`doltserver.go:884`).
3. **The working directory.** `readlink /proc/<pid>/cwd` equals `<doltDir>`.
   - Live: `<workspace>/.beads/dolt`.
   - bd itself uses the cwd as its "this is our server" test: `isProcessInDir`
     via `lsof -a -p <pid> -d cwd -Fn` (`doltserver_unix.go:106-125`), and
     `readProcCwd` in the sweep (`sweep_linux.go:149-159`).
4. **The command line.** `/proc/<pid>/cmdline` contains `dolt` followed by
   `sql-server`, which is bd's own test (`doltserver_unix.go:83-86`,
   `sweep_linux.go:100-107`). A bd-spawned server also carries
   `--config <abs .beads/dolt-server-config.yaml>`.
   - Live: `/nix/store/…-dolt-2.3.4/bin/dolt sql-server --config <workspace>/.beads/dolt-server-config.yaml`.
   - The `--config` path ties the process to this beads dir, as opposed to a
     systemd or hand-run server over the same data dir.
5. **`<doltDir>/.dolt/sql-server.info`** names `pid:port` (§1). It is a
   corroborating fact, not a decisive one: after a SIGKILL it can be stale
   (§1), so it must agree with fact 1 or 2.

**Two facts must not be used to find the holder's port:**

- **`<cfg>`'s `listener.port`.** `Start` rewrites `<cfg>` before every spawn
  attempt with the candidate's port (`doltserver.go:1485-1512`). After a lost
  race it names the last loser's port, not the holder's, even though the
  holder's cmdline still names `<cfg>`.
- **`<doltDir>/config.yaml`.** bd's "Dolt server config.yaml" port source is
  a different file in the data dir (`configYamlPort`, `:701-702`), not `<cfg>`.

**darwin.** There is no `/proc`. bd's own darwin probes use
`ps -p <pid> -o command=` and `lsof -a -p <pid> -d cwd -Fn`
(`sweep_darwin.go:92-123`), and `lsof -ti :<port> -sTCP:LISTEN` for the
listener (`doltserver_unix.go:31-43`). `lsof <doltDir>/<db>/.dolt/noms/LOCK`
lists the processes that have the file open. The Chart has already settled the
darwin fallback (lsof, else skip); this doc did not verify on darwin which
lsof flag shows a flock.

## 4. How bd 1.3.0 reads its files, and each mismatch shape

Every bd command's store open dials the configured port. On failure it calls
`ensureRunningDetailed` (`internal/storage/dolt/store.go:1726`, `:1798`),
which is `doltserver.EnsureRunningDetailed` (`doltserver.go:1043-1108`).
`IsRunning` (`:964-1023`) is the only judge of the files:

- no pid file: not running, and the port file is left alone (`:967-968`);
- a corrupt, dead, or non-`dolt…sql-server` PID: **both files are deleted**
  and the result is not running (`:973-995`). Membership is tested by the
  `ps -axo` command-name match (`:472-479`, `doltserver_unix.go:48-89`);
- a live dolt PID: running, at whatever port the port file names (`:998`).
  There is **no check that this PID holds the lock or listens on that port**.

Each mismatch shape then follows from the code:

| Shape | `IsRunning` | What follows (per code) |
|---|---|---|
| **A.** pid file names a dead PID | deletes both files, not running | `Start`. With no port file, `DefaultConfig` gives port 0, which means ephemeral (`:888-895`, `:1447-1448`). `KillStaleServers` reads **no pid file, so kills nothing** (`:1868-1877`). bd spawns up to 10 losers; each hits dolt's lock refusal (§2) and dies, so the attempt fails with "exited immediately" (`:1545-1552`) or with a ready timeout (10 s default, `:229-243`; kill and delete files at `:1590-1601`). The result is `failed to start dolt server after N attempts` (`:1569`). It repeats on every command, and the files stay absent. |
| **B.** pid file names a live non-dolt PID (PID reuse) | same as A | same as A |
| **C.** pid file names a live dolt sql-server that is not the holder (another project's, or a hung loser) | running at the port-file port | `EnsurePortFile` is a no-op (`:1056`). The store dials that port: either another server answers, or nobody does and the open fails again. bd never reaches `Start`, so it never kills anything. |
| **D.** pid file names the holder, port file names a port nobody listens on | running at the dead port | as C: the open fails, and there is no self-repair, because `IsRunning` trusts the port file (`:998`) |
| **E.** port file names a port another process listens on | running (if the PID is a live dolt) | bd talks to whatever answers on that port |

**`KillStaleServers` in `Start` is a no-op in practice.** It can only kill
when a pid file names a canonical PID (`:1868-1877`). But `Start` calls it
right after `IsRunning` returned not-running (`:1358-1367`), and `IsRunning`
only returns not-running after deleting the pid file or finding none (or, at
`:1014`, after stopping a dolt with an unknown port and deleting its pid
file). The orphan cleanup that the triage notes credited with preventing this
state therefore never sees a canonical PID on the auto-start path.

**`bd dolt killall`** (`cmd/bd/dolt.go:1345-1385`) calls `KillStaleServers`
directly, without going through `IsRunning`. It reads the pid file's PID with
**no liveness check** (`doltserver.go:1868-1873`). It then SIGKILLs every
other `dolt…sql-server` whose cwd is `<doltDir>` (`:1886-1899`, `:1919-1924`),
unless auto-start is disabled or the mode is External (`:1858`, `:1911`).

## 5. Recovery: which steps bd 1.3.0 accepts

"Accepts" here means: after the step, `IsRunning` reports Running for a PID
and port that are the holder's, so bd commands connect.

### (a) Stop the holder, delete the files, let the next call auto-start

This works:

- after the holder exits, its flocks are released, so no lock refusal (§2);
- with no pid or port file, the next open's `EnsureRunningDetailed` runs
  `Start`, which spawns a fresh server and writes both files (`:1574-1588`).

How to stop the holder:

- **`bd dolt stop` cannot do it.** It signals the PID in the pid file
  (`:1749-1771`), which in shapes A to C is not the holder. In A and B,
  `IsRunning` deletes the files and `Stop` returns `ErrServerNotRunning`
  (`:1753-1760`).
- **Hand `kill -TERM <holder>`** works. dolt's stop hooks run, which removes
  `sql-server.info` (`server.go:920-922`).
- **`bd dolt killall` while the pid file still names a dead PID** also works.
  The SIGKILL leaves `sql-server.info` stale.

Costs:

- Every session's open connection drops.
- Neither the hand kill nor killall runs bd's `FlushWorkingSet`, which
  `StopWithForce` runs before stopping (`:1762-1767`). Uncommitted
  working-set changes on the holder are not flushed first.
- SIGKILL (killall, or `gracefulStop`'s fallback at
  `doltserver_unix.go:158-160`) is the unclean-shutdown path that bd's
  corrupt-manifest detection exists for (`doltserver.go:1560-1567`).

So (a) changes this machine only, but it kills a process that other sessions
depend on, and its safety depends on the holder's in-flight state.

### (b) Rewrite the pid and port files to name the holder

bd accepts this. With `dolt-server.pid` = holder PID and `dolt-server.port` =
holder's listening port:

- `IsRunning` passes all three checks (alive, `dolt…sql-server`, port file
  > 0) and returns Running (`:1017-1022`);
- `EnsureRunningDetailed` returns that port (`:1055-1057`);
- `ManagesLiveServerOnPort` answers owned (`:619-637`);
- a later `bd dolt stop` stops the right process.

**bd already does (b) itself.** When `Start` resolves an explicit port, it
goes through `reclaimPort` (`:1450-1463`). If the port is busy,
`reclaimPort` finds the listener with `lsof` (`:422`). If that listener is a
dolt sql-server (`:434`) whose cwd is `ResolveDoltDir` (`:442-445`),
`reclaimPort` **adopts** it: it writes the listener's PID to the pid file
(`:1459`) and the port to the port file (`:1460`), and returns Running
(`:1461`). bd's own commentary calls this "Adopted server" and notes it
applies even to a server bd did not launch (`:572-592`).

The port file counts as an explicit port: it is the second port source,
after the environment variable (`:804-813`). So bd's own adoption can be
triggered without writing the pid file by hand. This is variant (b′):

1. delete `dolt-server.pid`;
2. write `dolt-server.port` = holder's port;
3. run any bd command, or `bd dolt start`.

Then `IsRunning` sees no pid file (`:967-968`) and `Start` sees port-file
port P (`:1447-1452`). `reclaimPort` runs bd's own checks (dolt process, cwd
== data dir) and writes both files. If the listener on P fails those checks,
bd refuses with an error and spawns nothing (`:430-448`, `:1453-1455`).
Caveats:

- it needs `lsof` on PATH; without it `findPIDOnPort` returns 0 and bd errors
  "busy but cannot identify the process" (`:422-431`);
- `isProcessInDir` is false on Windows (`:605-607`).

**When (b) is correct.** It is correct when the PID it writes is the holder
(the §3 fact 1 lock owner) and the port it writes is the holder's 127.0.0.1
LISTEN port. Then bd's files name the one server that can serve the database,
because §2 rules out any other.

Two other things to check:

1. **The same data dir.** Holding the LOCK of
   `<doltDir>/<dolt_database>/.dolt/noms` implies this. The cwd check
   (§3 fact 3) is what bd's adopt branch uses.
2. **A bd-spawned server.** The cmdline names this beads dir's
   `--config <cfg>` (§3 fact 4), so the holder runs with bd's `cfg_dir` and
   log target.

   A holder that is a systemd or hand-run server over the same data dir is
   adopted by bd anyway (`:572-592`), but bd would then own its lifecycle.
   For doctor, "bd-spawned" is the extra condition that keeps (b) from
   handing a foreign server to bd. The holder's config is not re-read: dolt
   parsed `<cfg>` at launch, and a later rewrite of `<cfg>` (§3) does not
   affect it.

### Could (b) meet ADR 0302's safe-fix test?

The test is ADR 0302 (mugicrew-doctor-s-to-fix-items-carry-the-fix…) §2.
Taking its criteria in turn:

- **Changes only this machine or clone.** Yes: two gitignored files in
  `.beads/`.
- **No prompt, credential or sudo.** Yes, given the files are user-owned
  (mode 0600, §1) and the probes read only `/proc` entries of the user's own
  processes.
- **Idempotent.** Yes: rewriting the same two values is a no-op, the same
  property `EnsurePortFile` relies on (`:528-531`).
- **Values doctor can derive unambiguously.** Only if exactly one process
  holds the FLOCK on the database's LOCK inode, and that PID has exactly one
  127.0.0.1 LISTEN socket. §2 guarantees at most one holder; the single
  listener has to be checked. On darwin, where §3 left the lock owner
  unverified, the value is not derived unambiguously, so (b) fails this
  criterion there.

The remaining risk is **concurrency**: a bd auto-start in another session
(shape A spawns repeatedly) may rewrite or delete the files between doctor's
read and its write. Two ways to remove that race:

- take bd's own start mutex: an exclusive `flock` on `.beads/dolt-server.lock`,
  the same lock `Start` holds for its whole run (`:1327-1355`);
- use (b′), which lets bd write the files under that lock.

So on Linux, when it is gated on the five conditions (lock owner = PID,
single LISTEN port, cwd = `<doltDir>`, cmdline `dolt … sql-server --config
<this .beads>/dolt-server-config.yaml`, write under `dolt-server.lock`), (b)
is the same state bd's own adopt branch produces, and it reads as Safe under
ADR 0302 §2. (a) cannot be Safe: it kills a shared process with unflushed
state, and it is not something doctor can derive is harmless.

## Open questions / gaps

- **Not run on a hand-built mismatch.** §4's per-shape behaviour is read from
  code, not observed. The sibling bead "A hand-built mismatch between bd's pid
  and port files and the sql-server holding the database…" should confirm:
  - shape A's 10-attempt failure, and how long a bd command blocks in it;
  - that (b) and (b′) recover.
- **The darwin lock owner.** Which `lsof` output (if any) distinguishes the
  flock holder from a process that merely has `noms/LOCK` open was not
  verified on darwin.
- **Whether a loser outlives bd's 200 ms alive check** (`doltserver.go:1544`)
  decides whether shape A fails fast or after the 10 s ready timeout. This
  depends on dolt's startup time before `AssertNoDatabasesInAccessModeReadOnly`,
  which was not measured.
- **bd 1.3.4 was not read.** Everything here is 1.3.0. Whether 1.3.4 changes
  `IsRunning`, the adopt branch, or `KillStaleServers` belongs to the sibling
  research on root cause.
- **Shape C's exact symptom** (a wrong-database connection or an error when
  another project's server answers) was not traced through the store's
  database-name handling.
