# Where a Bead Graph's location record can live across copies and clones

Status: Research (input to the Spec of Chart 'A copied Bead Graph refuses every outbound Dolt push to remotes it does not own', mc-5cepf)
Date: 2026-12-10
Bead: mc-5cepf.2

## Purpose

The Chart settled that a push refuses when a location record "beside the graph's Dolt
database", naming that database's absolute real path, does not match the graph's own
real path, and that a graph with no record refuses until a human owns it (Chart
mc-5cepf, Notes, Survey mc-5cepf.1). This doc finds where that record can live so that:

1. every copy carries it: `cp -r` of the Dolt database dir, `cp -r` of a whole
   Workspace, a git worktree;
2. bd, bd's sql-server, `bd migrate` and bd's own writes never rewrite or drop it;
3. the second-Device clone (ADR 0437, mugicrew-a-second-device-clones-the-sync-database…)
   and the restore drill's clone (ADR 0369, mugicrew-the-restore-drill-clones-the-pushed-backup…)
   do not inherit it.

It also lists every place a `backup` or `sync` remote is added today, and says how a
real-path comparison behaves through symlinks and bind mounts.

**Answer in one line:** a file inside the database's own `.dolt` dir, beside
`repo_state.json` (`.beads/dolt/<db>/.dolt/<record>`). It sits in the same directory
as the remotes it guards, so a copy carries it exactly when it carries the remotes; no
clone path inherits it; bd and Dolt left it alone through every write measured. The one
mugicrew path that drops it is the history re-cut's store swap, which must carry it.

Measured on bd 1.3.0 and Dolt 2.3.4 (`bd version` → `bd version 1.3.0 (dev)`,
`dolt version` → `dolt version 2.3.4`), the binaries in this devShell. Doctor pins
bd 1.3.4 and Dolt 2.5.0 (doctor_tools.go:66, doctor_tools.go:68). The scratch graph
was `bd init --server -p locrec --non-interactive` under a scratch `BEADS_DIR`,
guarded by `bd config get issue_prefix` → `locrec` (per the Workspace Crew brief).

## 1. Where the remotes themselves live

- A Dolt remote is not a committed row. `CALL DOLT_REMOTE('add','backup','file://…/dest')`
  on the scratch server wrote it into the database dir's `.dolt/repo_state.json`:

  ```
  "remotes": {
    "backup": {
      "name": "backup",
      "url": "file:///tmp/locrec.cvU5/dest",
  ```

  So whatever copies `.beads/dolt/<db>/.dolt/` copies the remotes, and with them the
  ability to push to the original's destinations. That is the incident on Chart
  mc-5cepf: a `cp -r` of the Workspace carried `backup`.
- mugicrew reads the remote from that store over SQL: `select url from dolt_remotes
  where name = …` (backup/backup.go:39-40), for the backup (`Remote`,
  backup/backup.go:33) and the sync (`RemoteByName(beadsDir, backup.SyncRemoteName)`,
  graphsync/sync.go:200).
- The process that dials the destination is a relay clone under the git common dir,
  not the graph: `relayIn` roots it at `<mugicrewDir>/<dir>` (backup/relay.go:66-70),
  `takeLock` puts `mugicrewDir` at `git.CommonDir()/mugicrew` (backup/sync.go:157-164),
  and the clone's `backup`/`sync` remote is re-pointed from the graph's URL on every
  push (backup/relay.go:150-158; ADR 0455 §1-2, ADR 0471 §1). The relay's own state is
  therefore not the thing to guard: it is rebuilt from the graph's remote each time.

## 2. Candidate locations, measured

Four records were planted in the scratch graph (`A` = `.beads/mugicrew-location`,
`B` = `.beads/dolt/locrec/.dolt/mugicrew-location`, `C` =
`.beads/dolt/locrec/mugicrew-location`), then the graph was put through the writes below.

### 2.1 bd and Dolt writes (criterion 2)

| Write | A (`.beads/`) | B (`<db>/.dolt/`) | C (`<db>/`) |
|---|---|---|---|
| `CALL DOLT_REMOTE('add'…)`, `('remove'…)`, re-add | kept | kept | kept |
| `bd create` ×2 | kept | kept | kept |
| `bd dolt stop`; `bd dolt start` | kept | kept | kept |
| `bd migrate schema` (→ `✓ Schema already at v66`) | kept | kept | kept |
| `bd doctor`; `bd doctor --fix --yes` (exit 0) | kept | kept | kept |
| `CALL DOLT_GC()`; `CALL DOLT_PUSH('backup','main')` | kept | kept | kept |
| CLI `dolt gc` in the stopped db dir | n/a | kept | kept |

After every row, `cat` printed `A`, `B`, `C` unchanged; `ls <db>/.dolt` listed
`config.json mugicrew-location noms repo_state.json temptf`. Dolt rewrites
`repo_state.json` on a remote change but leaves sibling files alone.

### 2.2 Copies (criterion 1)

- **`cp -r` of the database dir** (`cp -r .beads/dolt/locrec dbcopy`): `B` and `C`
  arrive (`dbcopy: .dolt mugicrew-location`, `dbcopy/.dolt: … mugicrew-location …`),
  and so does the remote (`"url": "file:///tmp/locrec.cvU5/dest"`). `A` does not.
- **`cp -r` of the whole Workspace** (`cp -r ws ws2`): `A`, `B` and `C` all arrive, with
  the remote.
- **git worktree** (`git worktree add …/wt1`): not a copy of the graph. `bd where --json`
  run in the worktree with `BEADS_DIR` unset resolves the main checkout's graph
  (`"path": "/tmp/locrec.cvU5/ws/.beads"`). mugicrew's push verbs take the same
  answer: `requireGraph` sets `BEADS_DIR` from `bd where` for `backup` and `sync`
  (main.go:402, main.go:410-414; `GraphDir` runs `bd where --json`, bd/where.go:30-42).
  The worktree therefore pushes from the original database at its original real path,
  and the record matches, as it should.
- **Git-tracked files are a trap for `A` only.** In a repo bd initialised itself, `.beads/`
  is tracked apart from bd's ignore list. After `git add -A` in the scratch Workspace,
  `git ls-files .beads` listed `.beads/mugicrew-location`, and the worktree checkout
  held a copy. bd's `.beads/.gitignore` ignores `dolt/` as a whole (line 2), so `B` and
  `C` are never tracked. In this Workspace the root `.gitignore:16` ignores `.beads/`
  (`git check-ignore -v .beads/mugicrew-location` → `.gitignore:16:.beads/`), so `A`
  is untracked here but not in every Workspace.

### 2.3 Sanctioned clones (criterion 3)

- **Restore drill** (`dolt clone file://…/dest clone`, the shape of install.md:485):
  the clone holds `.dolt: config.json noms repo_state.json temptf` and no record. Its
  only remote is `origin` → the backup URL. mugicrew pushes only `backup` and `sync`
  (`RemoteName = "backup"`, backup/backup.go:24; `SyncRemoteName = "sync"`,
  backup/relayapi.go:13), so the drill's graph reads `NoRemote` anyway. Its
  `.beads/` is a fresh `bd init` (install.md restore drill step 3), so it holds no `A`.
- **Second-Device clone** (`CALL DOLT_CLONE('--remote','sync','file://…/dest','dev2')`
  on the scratch server, the shape of install.md:672): `dev2/.dolt` holds `config.json
  noms repo_state.json temptf` and no record, and there is no `C`. The Device's
  `.beads/` comes from its own `mugicrew init` (install.md second-Device step 1; ADR 0437,
  Clone step 1), so it holds no `A`.

Neither clone inherits `A`, `B` or `C`, so each lands in "no record, refused until owned",
which the Chart already settled as the once-per-clone way out.

### 2.4 mugicrew's own history re-cut drops `B` and `C`

`swapLive` clones a fresh store from the backup relay (history/swap.go:165), renames
the live database dir aside and the fresh clone into the live path
(history/swap.go:247-253), then deletes the aside dir (history/swap.go:277-280). Only
the remotes are carried across (`remotesOf` before, `readdRemotes` after,
history/swap.go:151, history/swap.go:268). So a record inside `<db>/` or `<db>/.dolt/`
is gone after every re-cut, at the same real path. `A` survives, since the swap moves
only `.beads/dolt/<db>` (`liveStore`, history/swap.go:61). If the record lives in
`<db>/.dolt/`, the swap must copy it into the fresh store before the rename, as it
already does for the remotes. It must not simply re-own the store, because the
re-cut is not a human.

### 2.5 A dolt_ignore'd table and a committed row (from sources; not run)

- **A dolt_ignore'd table.** `dolt_ignore` is a set of patterns (`select * from dolt_ignore`
  on the scratch graph listed bd's nine: `bd_events_journal … wisps`). A mugicrew table
  would need its own pattern row. A row in `dolt_ignore` is a committed edit that rides
  every sync to every Device. Ignored tables never travel by clone (ADR 0437
  Consequences; install.md restore drill step 3, "A push never carries the
  `dolt_ignore`'d tables"). That meets criterion 3, but the re-cut is a clone too
  (history/swap.go:165), so the table is lost on every bound, the same way bd's
  `leases` are (the Workspace's graph-backup bd memory, "a restored graph lacks dolt_ignore'd
  tables"). Writing into bd's own ignored `local_metadata` would put mugicrew keys in
  bd's namespace, which ADR 0480 §1 declines for `metadata` ("what bd does to keys it
  doesn't know is unmeasured"). Reading it also needs the server up and a SQL round
  trip, where a file read does not.
- **A committed row.** It rides sync and backup (ADR 0480 §1: "Every clone, sync, backup
  and restore carries it"), so the second Device and the restore drill inherit the
  original's path. With the same home layout on two Devices (the live graph is at
  `/home/<user>/src/<workspace>/.beads`), the inherited path matches. That would
  silently own the clone, which fails criterion 3.

## 3. Recommendation

**Put the record in the database's `.dolt` dir, beside `repo_state.json`:**
`<BEADS_DIR>/dolt/<dolt_database>/.dolt/<name>`, where `<dolt_database>` comes from
`metadata.json` (`bd.DoltDatabase`, bd/doltclient.go:25). It holds the database dir's
real path.

| Criterion | `<db>/.dolt/` file (recommended) | `.beads/` file | dolt_ignore'd table | committed row |
|---|---|---|---|---|
| cp -r db dir carries it | yes (§2.2) | **no** | yes (working set) | yes |
| cp -r Workspace carries it | yes | yes | yes | yes |
| git worktree (same graph) | n/a, shares it (§2.2) | n/a; **can be git-tracked** | n/a | n/a |
| bd / server / migrate keep it | yes (§2.1) | yes (§2.1) | unmeasured | yes |
| clones don't inherit | yes (§2.3) | yes | yes | **no** (§2.5) |
| history re-cut keeps it | **no, swap must carry it** (§2.4) | yes | **no** | yes |

Why it beats `.beads/`:

- It travels with the remotes. Both live in `<db>/.dolt/` (§1), so any copy that can
  push to the original's destinations also holds the original's record.
- A `.beads/` file misses the one copy shape where the database moves alone: a
  `<db>` dir dropped into another, already-owned `.beads/`, the way the restore drill
  does `mv $scratch/clone $BEADS_DIR/dolt/<db>` (install.md restore drill step 3).
  That store keeps its `repo_state.json` remotes and would sit under a matching
  `.beads/` record.
- A `.beads/` file can also be committed in a Workspace that does not ignore `.beads/`.

What it costs: one change in `swapLive`, which copies the file from the old store into
the fresh one before the rename at history/swap.go:247-253. The path is unchanged
across the swap, so the copied record still matches.

**What it should name:** the real path of `<BEADS_DIR>/dolt/<db>` (Go
`filepath.EvalSymlinks` + `filepath.Abs`), compared with the same computation at push
time. A record in `<db>/.dolt/` already names its own database, so a `.beads`-level
path would add nothing.

**An existing near-check, for the Spec's notice:** `ensureRemote` already re-points
`backup_relay` when its URL is not this checkout's relay store, and drops the clone
(backup/relay.go:92-106). In a whole-Workspace copy the copied `repo_state.json` names
the original's relay store, so this branch is where a copy first shows itself today,
and it repairs silently. The guard has to sit before `rl.ensureRemote`
(backup/sync.go:96; graphsync/sync.go:245) and before the server's first relay push
(backup/sync.go:110; graphsync/sync.go:252).

## 4. Every place a `backup` or `sync` remote is added today

No mugicrew verb adds `backup` or `sync`. `grep "DOLT_REMOTE('add'"` over the non-test
Go finds only the relay remotes and the re-cut's re-add. Every human site is a doc
procedure.

| # | Site | Remote | By | Needs the record? |
|---|---|---|---|---|
| 1 | install.md:353-360, Backup "Adding the remote": `CALL DOLT_REMOTE('add','backup','<url>')` (ADR 0367 §1) | `backup` | human | yes: add "own" step |
| 2 | install.md:612-617, "Seeding the sync remote" step 2: `CALL DOLT_REMOTE('add','sync','<url>')` (ADR 0437, Seed step 2) | `sync` | human | yes: add "own" step |
| 3 | install.md:668-673, second Device step 3: `CALL DOLT_CLONE('--remote','sync',…)` adds `sync` implicitly (ADR 0437, Clone step 3) | `sync` | human | yes: the once-per-clone own |
| 4 | history/swap.go:84-121 `readdRemotesTo`: re-adds the old store's remotes after a re-cut, at the same path | `backup`, `sync` | mugicrew | carry the record (§2.4); not a new own |
| 5 | backup/relay.go:83-109 `ensureRemote` (+ history/bound.go:260 `readdRelays`): adds `backup_relay`/`sync_relay` (local `file://` stores) | relay remotes | mugicrew | no (local, never outbound) |
| 6 | backup/relay.go:152-158 `pull`: the relay clone's `backup`/`sync`, re-pointed every push | in the relay clone | mugicrew | no (guard the graph, §1) |
| 7 | install.md:485, restore drill `dolt clone`: adds `origin` | `origin` | human | no (mugicrew never pushes `origin`) |

One push to a destination goes around mugicrew altogether: install.md:635-641, the sync
seed's forced first push, run by hand as `dolt push --force … sync main` inside the
sync relay's clone. No in-process guard sees it. The procedure should run the "own"
step before it, so that the `mugicrew sync` right after it (install.md:643, "Then run `mugicrew sync` on this Device") is not
refused.

## 5. Real-path comparison through symlinks and bind mounts

- **Symlinks resolve; no false refusal.** With `ln -s ws link`, `bd where --json` gave
  `"path": "/tmp/locrec.cvU5/ws/.beads"` both from `cd link` and with
  `BEADS_DIR=link/.beads`. `realpath link/.beads/dolt/locrec` →
  `/tmp/locrec.cvU5/ws/.beads/dolt/locrec`. bd already hands mugicrew the resolved
  path (§2.2), and `EvalSymlinks` at both write and check keeps it stable however the
  Workspace is reached.
- **Bind mounts do not resolve, so they cause a false refusal.** Under `unshare -rm`,
  `mount --bind ws bind; cd bind`: `bd where` gave `"path": "/tmp/locrec.cvU5/bind/.beads"`
  and `realpath` gave `/tmp/locrec.cvU5/bind/.beads/dolt/locrec`. `stat -c '%d:%i'`
  printed `54:104846840` for both paths, so it is the same directory with two real
  paths. A graph owned through one mount point is refused through the other. The way
  out (re-own) fixes it, but flips the record each time if both paths are used.
  Comparing device and inode instead would see through bind mounts, but `cp -r` and
  the re-cut both mint a new inode, and inodes are reused after a delete, so it cannot
  replace the path.
- **The same path on another machine is a false match.** A real path is only unique on
  one host. A `cp -r`/rsync of a Workspace to another machine at the same path (the
  same home layout) carries a matching record and would push. The sanctioned
  second-Device route never carries the record (§2.3), so only an unsanctioned
  cross-machine copy slips through.

## Open questions / gaps

- Measured on bd 1.3.0 / Dolt 2.3.4. The doctor pins are bd 1.3.4 / Dolt 2.5.0
  (doctor_tools.go:66, doctor_tools.go:68). That bd and Dolt leave a foreign file in
  `<db>/.dolt/` alone should be re-checked on the pins, and on any Dolt bump.
- Not measured: Dolt's `DROP DATABASE` / undrop, `dolt backup restore`, and
  `bd backup restore --force` against a store holding the record.
- The dolt_ignore'd-table candidate was judged from sources (§2.5), not run.
- Cross-machine copies at an identical path pass the check (§5). Whether the record
  should also name the host (for example `/etc/machine-id` or the Bead actor's
  `@<device>`) is for the Spec.
- Bind-mounted Workspaces flip-flop ownership (§5). The Spec may accept this or
  document "own through one path".
- The file's name and format (plain path vs. a small JSON with path and owned-at) are
  for the Spec. The Chart lists it under Not-yet-specified.
