# How bd 1.3.0 leaves its pid and port files pointing away from the sql-server holding the database, and what 1.3.4 changes

Status: Research (input to the Spec for the mugicrew doctor bd sql-server mismatch row and the upstream-report Errand, mc-hi5ac)
Date: 2026-11-30
Bead: mc-hi5ac.2

## Purpose

The Chart "mugicrew doctor names a bd sql-server holding the database that
bd's pid and port files don't point at, and says how to recover" needs to know
which bd code paths produce that state. Triage read only the start path. This
doc reads the stop path (`bd dolt stop`), auto-start from a second process, and
the proxied spawn path. It names the interleavings that produce the state, then
diffs those paths between v1.3.0 and v1.3.4 and records what upstream
(gastownhall/beads) already has filed.

Sources: the upstream repo cloned at tags `v1.3.0` (551e8b27c) and `v1.3.4`
(a60c4c3a0, release dated 2026-11-04 per `gh release list`). All `file:line`
citations below are at **v1.3.0** unless marked otherwise. The Workspace's
pinned bd is `/nix/store/d8q57kjn…-beads-1.3.0`. Its derivation's `src`
(`/nix/store/rsg0aksz…-source`) is byte-identical to the `v1.3.0` tag for
`internal/doltserver/`, `cmd/bd/dolt.go` and `internal/storage/dolt/store.go`
(`diff -rq`, no output). The pinned dolt is `dolt version 2.3.4`.

## 1. Which path this Workspace runs

- `.beads/metadata.json` has `"dolt_mode": "server"` and no port. So bd uses
  the direct-managed server in `internal/doltserver`, not the proxy:
  `usesProxiedServer()` is true only for `dolt_mode: proxied-server`
  (`cmd/bd/main.go:1660`, `internal/configfile/configfile.go:327,418`).
- `ResolveServerMode` returns `ServerModeOwned` when there's no explicit port,
  no shared mode and no external host (`internal/doltserver/servermode.go:61-111`).
  So auto-start and orphan-kill are both armed.
- With no configured port, the port comes from the port file first
  (`doltserver.go:804-813`, second in `portSources`). If there's no port file
  the port is 0, and `Start` picks an ephemeral port (`doltserver.go:897-899`,
  `1469-1481`).

## 2. The writers of `.beads/dolt-server.pid` / `.port`, and which hold the start lock

Only `Start` takes `.beads/dolt-server.lock` (`doltserver.go:1326-1355`). Every
other writer or remover acts without it:

| Writer / remover | Lock? | Citation |
|---|---|---|
| `Start`: writes pid then port after spawn | yes | `doltserver.go:1574-1587` |
| `Start`: adopt branch (explicit or port-file port held by our-dir dolt) | yes | `doltserver.go:1450-1462`, `reclaimPort` `416-455` |
| `Start`: removes both after a failed `waitForReady` | yes | `doltserver.go:1589-1595` |
| `IsRunning`: removes both on corrupt, dead, or "not a dolt process" pid | **no** | `doltserver.go:973-995` |
| `IsRunning`: stops a live server and removes pid when no port is known | **no** | `doltserver.go:1003-1016` |
| `EnsureRunningDetailed`: `EnsurePortFile(serverDir, state.Port)` | **no** | `doltserver.go:1051-1058`, `524-536` |
| `StopWithForce` (`bd dolt stop`): `cleanupStateFiles` removes both | **no** | `doltserver.go:1748-1782`, `1798-1807` |

`IsRunning` is called before the lock by `EnsureRunningDetailed`
(`doltserver.go:1051`) and `StopWithForce` (`1749`). `EnsureRunningDetailed`
runs on every bd open whose first 500 ms dial fails (`internal/storage/dolt/store.go:1764-1798`).

None of these removers compares the files with what it read or wrote. They
remove whatever the files hold at that moment.

## 3. Two facts that turn a lost file into a stuck Workspace

**3a. An untracked holder is never killed.** `Start` kills orphans under the
lock (`doltserver.go:1362-1369`). But `killStaleServersForDir` returns early
when no pid file exists: "No valid PID file → no beads-owned server to compare
against" (`doltserver.go:1868-1878`). So when the files are gone and a live
dolt still serves `.beads/dolt`, the orphan-kill that triage relied on does
nothing.

**3b. A second sql-server over the same data dir exits within bd's 200 ms check
(measured).** Pinned dolt 2.3.4, two `dolt sql-server` processes in one data
directory (scratch dir, database `<db>`). The second logs:

    database "<db>" is locked by another dolt process; either clone the database to run a second server, or stop the dolt process which currently holds an exclusive write lock on the database

It exits rc=1 after 129–153 ms over 8 trials on an idle machine. `Start` sleeps
200 ms and then checks the pid is alive (`doltserver.go:1542-1552`). So on an
idle machine `Start` fails with "dolt sql-server exited immediately", and the
files stay absent. On a loaded machine the exit can land after 200 ms. Then
`Start` writes pid and port naming the doomed server (`1574-1587`) and waits.
`waitForReady` never checks the pid; it only probes the port for up to
`readyTimeout()` = 10 s (`doltserver.go:229-243`, `1938-1951`). After that it
removes both files (`1589-1595`). For those 10 s the files name a dead process
and a port nothing listens on. If the `Start` caller is killed in that window
(Ctrl-C, a wrapper timeout), they stay until the next `IsRunning` sees the dead
pid and removes them (`982-986`).

Together: once the holder S2 loses its files, every later bd auto-start spawns
another doomed server and fails, and `bd dolt start` fails the same way. That
matches the one observation, "bd dolt stop then bd dolt start lost a race twice
to another process's auto-start".

## 4. Interleavings that produce the state

### 4A. `bd dolt stop` deletes the files of a server another process just auto-started

P1 runs `bd dolt stop`. P2 is any bd command (a crewmate session, the loop).

1. P1 `StopWithForce`: `IsRunning` gives (S1, p1). It flushes, then
   `gracefulStop(S1)` (`doltserver.go:1749-1769`). `gracefulStop` sends
   SIGTERM and polls every 500 ms for up to 5 s, then SIGKILLs
   (`doltserver_unix.go:139-162`). P1 holds no lock.
2. S1 exits. Before P1's next poll (up to 500 ms), P2's dial to p1 fails, so it
   calls `EnsureRunningDetailed`. Its `IsRunning` sees S1 dead and removes both
   files (`982-986`). Then `Start` takes the lock (free, since Stop doesn't take
   it). The re-check finds no pid. `KillStaleServers` does nothing (no pid
   file, §3a). It spawns S2 on ephemeral p2 and writes pid S2 and port p2 about
   200 ms after the spawn (`1544`, `1574-1587`).
3. P1 wakes, sees S1 gone, and calls `cleanupStateFiles` (`1781`). That
   removes **S2's** pid and port files.
4. Result: S2 serves `.beads/dolt` with no pid or port file. The next bd
   resolves port 0, auto-starts, and fails (§3b), every time. A `bd dolt start`
   from P1 fails the same way.

Variants, from how steps 2 and 3 interleave:
- P1 removes pid → P2 writes pid → P2 writes port → P1 removes port. Pid names
  S2 and there's no port file. The next `IsRunning` takes the "port unknown"
  branch and stops S2 (`1003-1016`). That kills the holder; the next start
  recovers.
- P2 writes pid → P1 removes pid and port → P2 writes port. Port names p2 and
  there's no pid. The next `Start` resolves p2 from the port file as an
  explicit port and adopts S2 through `reclaimPort` (`1450-1462`, `449-451`).
  This one heals itself.

### 4B. A stale `EnsurePortFile` makes the port file name a dead port

1. P3's `EnsureRunningDetailed` calls `IsRunning` and reads (S1, p1) while S1
   is still alive, for example during P1's stop in 4A step 1 (`1051-1055`).
2. S1 dies, and P2 starts S2 and writes pid S2 and port p2 (4A step 2).
3. P3 runs `EnsurePortFile(serverDir, p1)`. The file holds p2 ≠ p1, so P3
   rewrites it to p1 (`doltserver.go:533-535`, stderr
   `Info: updating port file p2 → p1`).
4. Result: the pid file names the live holder S2 and the port file names p1,
   where nothing listens. `IsRunning` now reports `Running{S2, p1}`: alive,
   dolt, port known (`997-1022`). No remover fires, so this state is
   **persistent**. Every bd dials p1, fails, auto-start returns p1 again
   unchanged, and the open fails. How long that takes is not read here (see
   Open questions).

### 4C. A narrow `COLUMNS` makes `IsRunning` delete a healthy server's files (no stop needed)

`isDoltProcess` scans `ps -axo pid=,state=,command=` for `dolt…sql-server`
(`doltserver.go:472-479`, `doltserver_unix.go:48-54`, `83-85`). procps-ng `ps`
cuts the last column at an exported `COLUMNS`. Measured with procps-ng 4.0.6:
the longest row is 22751 chars unset and 55 chars with `COLUMNS=55`. On the
Workspace's live server, `sql-server` ends at column 84 of its ps row, because
of the long `/nix/store/…-dolt-2.3.4/bin/dolt` path. So any bd process with
`COLUMNS` ≤ 83 exported (an 80-column terminal, for one) reads the healthy S1
as "PID was reused". If its first dial fails for any reason (a stall under
load), its `IsRunning` removes both files (`990-994`). The result is the 4A
state: S1 untracked, files absent, and every auto-start fails (§3b). Upstream
reproduced this on 1.3.4 as gastownhall/beads#8663 (open, filed 2026-11-30). A
related case, `ps` failing to exec, returns `nil` and has the same effect
(`doltserver_unix.go:49-52`). That was gastownhall/beads#7214, fixed by #7864
in `v1.4.0-rc.*` only (`git tag --contains c1eadaeba`).

### 4D. A start killed during the readiness wait (transient)

See §3b: files naming a dead server and a dead port for up to 10 s, left in
place if the caller dies. They self-heal at the next `IsRunning` (`982-986`).

## 5. The proxied spawn path (not this Workspace's path)

- The proxy's backend uses its own files: `proxy-child.pid` and
  `proxy-child.lock` under the proxy root dir
  (`internal/storage/dbproxy/server/doltserver.go:34-37`). It never writes
  `.beads/dolt-server.pid` or `.port`.
- Its lock is held for the child's whole life. It's taken before the spawn
  (`:223`) and released only when `cmd.Wait` returns (`:304-307`). The pid file
  carries a birth identity and root ID (`:288-295`). Stop removes it only when
  this `DoltServer` started the child (`:376-380`). The stop race in 4A has no
  counterpart here.
- The one crossover: at v1.3.0, `bd dolt start` calls `doltserver.Start` with
  no proxied-mode guard (`cmd/bd/dolt.go:786-798`). The proxied-mode `bd dolt
  stop` goes to `proxy.Shutdown` instead (`:859-878`). So in a proxied
  Workspace, `bd dolt start` writes classic pid and port files for an
  unsupervised server, or adopts the proxy's child into them. The v1.3.4 code
  comment says exactly this (`cmd/bd/dolt.go` v1.3.4, the hunk at `@@ -783,6
  +809,26 @@`).

## 6. What v1.3.4 changes

- `git diff --quiet v1.3.0 v1.3.4 -- internal/doltserver` prints nothing and
  exits 0. **`IsRunning`, `Start`, `StopWithForce`, `cleanupStateFiles`,
  `EnsurePortFile`, `killStaleServersForDir`, `waitForReady` and the ps-based
  `isDoltProcess` are byte-identical in 1.3.4.** Interleavings 4A–4D are
  unchanged.
- `internal/storage/dolt/store.go`: the 1.3.0→1.3.4 hunks in `newServerMode`
  only add `createdDatabase` and a `RemoteSyncOpen` schema tolerance (diff
  hunks `@@ -1980` and `@@ -2041`). The auto-start call and its port handling
  are unchanged.
- `cmd/bd/dolt.go` v1.3.4: `bd dolt start` is refused in proxied mode
  (`usesProxiedServer() || fileCfg.IsDoltProxiedServerMode()` →
  `HandleProxyCapabilityError`). That closes the §5 crossover only. Stop is
  unchanged for server mode.
- `internal/storage/dbproxy/server/doltserver.go` v1.3.4 (+491/−82): adds a
  port-conflict policy, a runtime config file for a moved port, proof of
  readiness from the child's own "ready" log line, and `errBackendExited` so a
  cleanly exited backend stops reading as running. All of it is proxied-path
  only.
- Verdict: **1.3.4 neither fixes nor changes the server-mode paths that
  produce the state.** Bumping the pin to 1.3.4 doesn't remove the need for
  the doctor row. The fixes nearest to these paths (#7864, and #7902 "require
  proof the server serves the workspace's Dolt directory", commit c153e3b9c)
  are in `v1.4.0-rc.1`…`rc.4` only, and the v1.3.0→v1.4.0-rc.4 diff of
  `internal/doltserver` is large (49 files, +10759/−548). Whether 1.4.0 closes
  4A/4B was not read.

## 7. Upstream (gastownhall/beads), searched 2026-11-30

`gh search issues --repo gastownhall/beads --include-prs` for "dolt stop race
auto-start", "cleanupStateFiles", "pid file port file mismatch", "orphan dolt
sql-server untracked", "bd dolt stop lock", "EnsurePortFile" and "locked by
another dolt process":

- **#8663** (open, 2026-11-30): "IsRunning deletes a live server's pid/port
  files when COLUMNS is narrow…". This is 4C, reproduced on 1.3.4. It also
  lists `Start`'s non-compare-and-delete cleanup (a 4A ingredient) and the
  port-unknown kill (the first 4A variant). It suggests adopting the holder from
  `.dolt/sql-server.info` and making cleanup compare-and-delete. PR #8668
  (open) fixes only the ps column width.
- **#3392** (open, 2026-04-21, bd 1.0.2): "auto-start is nondeterministic +
  stale-lock races". Same symptom ("locked by another dolt process", status
  reports not running while a dolt listener is live), no root cause.
- **#7214** (closed by #7864, `v1.4.0-rc.*`): the ps-can't-run variant of 4C.
- Nothing found for 4A (`bd dolt stop` taking no start lock and removing a
  newer server's files) or 4B (stale `EnsurePortFile` overwrite). As far as
  this search reaches, those two are unreported upstream and belong in the
  upstream-report Errand. That Errand can cite #8663 rather than re-file 4C.

## Open questions / gaps

- 4A and 4B are read from code. Neither has been reproduced. A forced
  reproduction (pausing P1 between `gracefulStop` and `cleanupStateFiles`)
  belongs to the hand-built-mismatch research bead.
- In the 4B state, what bd does when auto-start returns the same dead port, and
  whether that's a fast failure or the "hang" seen at triage, was not traced
  past `store.go:1813`.
- Whether mugicrew's sessions (tmux panes, Claude Code hooks) export `COLUMNS`
  ≤ 83 to bd was not checked. This Bash tool's environment has no exported
  `COLUMNS` (`env | grep ^COLUMNS=` printed nothing).
- For the doctor's "Safe fix" question: rewriting pid and port to the holder is
  what bd itself does on the adopt branch (`doltserver.go:1457-1461`). That fits
  4A and 4C (holder alive, files absent) and 4B (pid right, port wrong).
  Whether the holder's port can be read reliably from `.dolt/sql-server.info`
  (as #8663 suggests) was not checked against dolt 2.3.4's source.
- The dolt lock-out timing (129–153 ms) was measured on an idle machine. How
  often it crosses bd's 200 ms check under load is unmeasured.
- Whether v1.4.0 closes 4A/4B is unread.
