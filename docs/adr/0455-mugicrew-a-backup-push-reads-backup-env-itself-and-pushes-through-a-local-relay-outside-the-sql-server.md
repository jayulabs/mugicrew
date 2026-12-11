# ADR 0455: A backup push reads backup.env itself and pushes through a local relay, outside the sql-server

Status: Accepted
Amended by ADR 0496 (backup-push-force-only-seeds-a-backup-remote…) (§7: --force only seeds a backup remote with no main and refuses otherwise; a diverged backup moves to a fresh destination).
Date: 2026-11-29

Chart mc-cqhju (A backup push authenticates with the credential currently in
backup.env, whichever process started the bd sql-server). Settles grilling
mc-cqhju.4. Amends ADR 0367 (a-bead-graph-backs-up-off-machine-by-dolt-push…)
§1, §3 and §4, ADR 0368 (a-backup-destination-is-seeded-by-hand…) §2, and
ADR 0370 (an-off-machine-backup-recurs-hourly…) §1 and §3.

## Context

Dolt reads `DOLT_REMOTE_PASSWORD` from the environment of the process that dials
the remote. ADR 0367 §1 made that process the bd-managed sql-server, which bd
starts from any caller with that caller's environment. After a credential
rotation, the next server start by a process still holding the old value broke
the backup until someone restarted the server from the right shell. Nothing
passes a password per push through the server
(docs/research/bd-and-dolt-cli-push-routing-under-a-running-sql-server.md), and a
`dolt push` run in the server's database directory is handed back to the server.
A push from a separate clone dials from its own process (measured on Dolt 2.3.4
and 2.5.0 by the prototype bead 'Does a dolt push run outside the bd sql-server
authenticate with its own environment's credential while that server runs with a
stale one?').

## Decision

1. **Every backup push goes through a backup relay.** The relay is a bare
   `file://` Dolt store and a CLI clone of it, under
   `$(git rev-parse --git-common-dir)/mugicrew/`, beside the push lock. One push
   is: the server runs `CALL DOLT_PUSH('backup_relay', 'main')` to the bare store
   (no credential); in the clone, `dolt pull`, then
   `dolt push [--user <user>] backup main` with the password in that child's
   environment only. The process that dials the destination is the verb's child,
   so the server's environment no longer matters. Every destination kind takes
   this path, `file://` included (ADR 0367 §1's one mechanism stands; its
   `CALL DOLT_PUSH` to `backup` from the server does not).
2. **The verb builds the relay and rebuilds it.** `mugicrew backup push` creates
   the bare store, the clone and the graph's `backup_relay` remote on first use,
   and again whenever one is missing or broken, so an existing install migrates
   with no hand step and deleting the relay loses nothing. The graph's `backup`
   remote stays the one place the destination URL is set; the verb copies it into
   the clone on every push. The verb does no garbage collection on the relay:
   deleting it is the reclaim. The push lock covers the whole sequence, and a run
   that dies partway is repaired by the next.
3. **The verb reads `~/.config/mugicrew/backup.env` on every push.** The path is
   literal; `XDG_CONFIG_HOME` is not consulted. It parses a strict subset and
   runs nothing from the file: `KEY=VALUE` lines, blank lines, `#` comments, an
   optional `export ` prefix, optional matching single or double quotes, no
   expansion. It reads `DOLT_REMOTE_USER` and `DOLT_REMOTE_PASSWORD` and ignores
   other keys.
4. **The file wins as a whole.** When the file exists, both values come from it
   and the verb's environment is ignored. A file that cannot be read or parsed
   fails the push with `backup.failed`, naming the line number and never the
   content; it never falls back. Only a missing file falls back to
   `DOLT_REMOTE_*` in the verb's own environment. The file's password is
   scrubbed from any recorded error.
5. **A file readable by group or others does not stop the push.** Doctor's
   backup row warns about the mode.
6. **Unpushed is read from a `pushed` mark.** After the destination push
   succeeds, the clone pushes `main` as the branch `pushed` to the bare store
   and the verb has the server fetch `backup_relay`. The unpushed count, for the
   verb and for doctor, is `dolt_log('remotes/backup_relay/pushed..main')`. Only
   the verb fetches; doctor reads. With no mark, all of `main` is unpushed: the
   verb pushes and doctor's staleness rule applies. ADR 0367 §4's 24 h rule and
   its "no `backup` remote means not configured" stand.
7. **`mugicrew backup push --force` is the human's forced push.** It passes
   `--force` to the destination push from the clone. The loop and the scheduler
   recipes never pass it (ADR 0368 §2 stands: only a human forces). A
   destination that shares history, or an empty `file://` one, needs no hand
   push: the first `mugicrew backup push` does it. `--force` is for a fresh
   remotesapi database with no common ancestor, and for a deliberate overwrite
   of a diverged backup.
8. **Nothing else loads `backup.env` for the push.** The Workspace devShell hook
   that sourced it is removed, and with it the password from every devShell
   process. install.md's systemd unit drops `EnvironmentFile=`, and its cron line
   drops the sourcing. The restore drill loads the file in its own shell.
9. **Rotation needs no restart.** install.md's procedure: change the password at
   the destination, replace `backup.env` in one `mv`, run `mugicrew backup push`.
   A push that lands between the two changes fails once and the next succeeds.
   There is no stale-server-credential hint, because that state no longer exists.
10. **The verb still never starts or restarts the sql-server** (ADR 0370 §1). A
    down server fails the push, and that is reported.

## Considered Options

- **A symlink to the database directory outside `.beads/dolt`.** The CLI then
  misses the running server, opens the store read-only and dials itself. One
  symlink and no extra disk, but it rests on undocumented Dolt behaviour, and the
  forced push exits 1 after uploading. Rejected: a backup must survive a Dolt
  upgrade.
- **Every server start reads the current file, with a hint for a stale server.**
  The charting fallback. Still needs a restart after a rotation, and bd 1.3.0
  gives no hook that overrides a stale inherited value. Dropped once the relay
  was measured to work.
- **`file://` keeps the direct server push.** Saves a `file://` user the relay's
  disk, at the cost of two mechanisms and two unpushed reads, which ADR 0367
  already rejected.
- **Shell out to `sh` to source the file.** Accepts anything the shell does, but
  runs code from a credential file.
- **Refuse to push when the file's mode is wider than 0600.** Reopens the backup
  gap over a file mode.
- **A local proxy that adds the auth header so the server keeps pushing.** Not
  tried; would need its own prototype.

## Consequences

- The relay holds two more local copies of what `main` reaches. On a 1.9 GB
  database directory that is at most about 4 GB; the real figure was not
  measured.
- The graph carries a second remote, `backup_relay`, and the server's
  `remotes/backup/main` no longer advances.
- An existing install shows one stale warning in doctor until its first push
  with the new verb writes the `pushed` mark.
- A rotation can cost one failed push, visible in the event log and the TUI
  status bar and cleared by the next success.
