# ADR 0471: A sync dials its remote through a sync relay outside the sql-server

Status: Accepted
Date: 2026-12-05

Chart mc-wuaek (one Bead Graph shared across a person's Devices), Spec D1.
Amends ADR 0445 (mugicrew-sync-runs-its-own-commit-pull-and-push…) §1: the
cycle's pull and push no longer run on the sql-server with the password in its
environment; they go through a sync relay.

## Context

ADR 0445 assumed the sql-server holds `DOLT_REMOTE_PASSWORD` and runs
`DOLT_PULL`/`DOLT_PUSH` with `--user` itself. ADR 0455 (a-backup-push-reads-
backup-env-itself…), accepted the same day, removed the password from the
server's environment and every devShell process, and the backup now dials its
destination only from a CLI clone. A sync through the server would therefore
authenticate with no password.

The pull direction was unmeasured. Measured on Dolt 2.3.4 with two sql-servers and
a `file://` sync remote: a clone of the relay's store that fetches the sync
remote can push the fetched main to the store as a branch, the server's
`DOLT_FETCH('sync_relay')` then yields `remotes/sync_relay/remote`, and a
`DOLT_MERGE` of it behaves as a direct pull does: it fast-forwards or merges, and
a conflict is refused with "Merge conflict detected, @autocommit transaction
rolled back" leaving the working set clean. A remote-tracking ref cannot be
pushed by name (`unsupported mapping`), so the clone makes a local branch from it
first.

## Decision

1. **The sync relay is the backup relay's mechanics under other names.** A bare
   `file://` store and a CLI clone of it under `$(git rev-parse --git-common-dir)/
   mugicrew/sync-relay/`, a graph remote `sync_relay` to the store, the graph's
   `sync` remote staying the one place the URL is set. The two relays share one
   implementation and differ only in remote name, store path and branch names.
2. **Inbound.** The server pushes `main` to `sync_relay` (no credential; it makes
   sure the store has a `main` to clone). In the clone, `dolt fetch [--user <user>]
   sync` runs with the password in that child's environment only; the clone makes
   the branch `remote` from `remotes/sync/main` and force-pushes it to the store.
   The server runs `DOLT_FETCH('sync_relay')`; `remotes/sync_relay/remote` is "the
   remote's main" for every step after.
3. **Outbound.** The server pushes `main` to `sync_relay`; the clone pulls it and
   runs `dolt push [--user <user>] sync main`. A push rejected as behind is a
   transient failure.
4. **Credentials and upkeep follow ADR 0455 §2–4.** The verb builds and rebuilds
   the relay, reads `~/.config/mugicrew/backup.env` on every sync (the file wins as
   a whole; only a missing file falls back to the verb's own environment), and
   scrubs the password from every recorded error.
5. **One lock per Device.** `sync.lock` beside the backup's lock; a held lock does
   nothing and writes no event.
   (Amended by ADR 0486: a HITL claim and a release wait on `sync.lock`, polling
   it; an AFK claim and the timer still skip.)
6. **Repairs are owed until done.** After a merge that moved `main` (fast-forward
   included) the cycle re-adds the foreign keys of the tables `dolt_ignore` lists
   that the merge dropped, then runs `bd recompute-blocked` as its own process. A
   failure is class repair, withholds the push, and leaves a marker file
   (`sync-repair.json`, beside the lock) of the keys owed, so every later sync
   retries even when it pulls nothing.

## Consequences

- A second relay directory per clone, holding a copy of the graph; deleting it
  loses nothing.
- A sync costs two extra local pushes and one CLI clone fetch beyond a direct pull.
- This build records any merge conflict as a failed sync of class `conflict` that
  leaves the Device clean; listing and resolving it is a later build.
