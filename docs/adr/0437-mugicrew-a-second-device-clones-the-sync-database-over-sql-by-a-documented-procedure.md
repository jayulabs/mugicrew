# ADR 0437: A second Device clones the sync database over SQL, by a documented procedure

Status: Accepted
Date: 2026-11-29

Chart mc-wuaek.2 (A Bead Graph cloned and synced between Devices through a named
Dolt remote, with a Device stamp that refuses claims on containers whose branch
another Device cut). Settles prototype mc-wuaek.2.4. Builds on ADR 0368
(a-backup-destination-is-seeded-by-hand…) and ADR 0384
(a-restored-graph-runs-bd-migrate-schema…).

## Decision

install.md alone carries how a second Device gets its clone. There is no verb.
The procedure is three seed steps, once per graph, and five steps on the second
Device. All of it was run on bd 1.3.0 and Dolt 2.3.4 against a password-protected
remotesapi.

**Seed, once per graph.** The sync database is its own database on the host, apart
from the backup's.

1. The Dolt host's admin runs `CREATE DATABASE <sync-db>`. A push never creates it
   (`database not found`).
2. The first Device adds the remote: `CALL DOLT_REMOTE('add','sync','<url>')`.
3. The first Device makes one forced first push by hand:
   `CALL DOLT_PUSH('--force','--user','<user>','sync','main')`. A plain push is
   refused with `no common ancestor`. Only a human forces, as ADR 0368 §2 says of
   the backup.

**Clone, on the second Device.** Its shell holds the credential before its server
starts, and its Bead actor is set (ADR 0376, each-device-s-bd-actor…).

1. `mugicrew init --prefix <the graph's prefix>`: an empty server-mode store.
2. Check `bd count` prints 0, then `DROP DATABASE <db>` on the Device's own
   server, where `<db>` is `dolt_database` in its `metadata.json`.
3. `CALL DOLT_CLONE('--remote','sync','--user','<user>','<url>','<db>')` on the
   same server. The remote is named `sync` from the start.
4. Copy the graph's project id (`select value from metadata where key =
   '_project_id'`) into `project_id` in `.beads/metadata.json`. Until then bd
   refuses every command with a project identity mismatch.
5. `bd migrate schema`, before any other bd command (ADR 0384).

After that `bd show`, `bd ready`, `bd list`, a claim and a push back to `sync` all
work, and both Devices hold the same Graph id, since a clone keeps the root commit.

Two steps are fragile and the doc must say so: the drop destroys a graph if typed
on a Device that has one (hence the `bd count` guard), and step 4 is a hand edit of
a JSON file.

## Considered Options

- **A verb for the clone half** that guards the drop and writes the project id.
  Rejected by the human: five steps done once per Device do not earn code, and the
  guard is one line of the doc.
- **The restore drill's route** (`bd dolt stop`, `dolt clone --remote sync`, `rm
  -rf` and `mv` in the store, the project id, `bd dolt start`, `bd migrate
  schema`). Same result in eight steps, with a server stop and an `rm -rf`.
- **Fetch and hard reset** onto `remotes/sync/main` in the empty store. Five steps
  and no `bd migrate schema`, but the reset drops the eight foreign keys on the
  tables bd lists in `dolt_ignore`; `bd doctor` warns, and its fix
  (`bd doctor --fix`) applies unrelated fixes too.
- **`bd init --remote <url>`.** It does authenticate, given `DOLT_REMOTE_USER` and
  `DOLT_REMOTE_PASSWORD` in bd's environment, and it adopts the project id itself.
  Rejected because it adds a "bd init" commit that rewrites `clone_id` and
  `repo_id` in the shared `metadata` table, so two Devices that join from the same
  commit conflict on their first bare `DOLT_PULL`. It also names the remote
  `origin`, writes the `sync.remote` key that ADR 0300
  (bead-graph-data-never-goes-to-a-project-remote) removed, and a first try
  without the credential leaves a half-made `.beads` that fails the retry with
  "legacy Dolt workspace detected" until it is deleted.
- **Seeding the sync database from the backup database.** Not needed: the first
  Device's forced push is the seed. A Device cloned from the backup shares the
  graph's history, so it can add `sync` and pull and push normally.

## Consequences

- Nothing in `.beads/` besides the database and `metadata.json` needs to travel.
  The issue prefix is in the database's `config` table, and `config.yaml` carries
  no setting. The server port, the mugicrew event log and the loop lock are per
  Device.
- The tables bd lists in `dolt_ignore` (events, leases, wisps and the rest) come
  back empty on the second Device. mugicrew reads none of them and a claim needs
  none of their rows.
- `bd doctor` on the second Device may print a Repo Fingerprint notice. bd calls it
  cosmetic on a synced clone; leave it, and do not run `bd migrate
  --update-repo-id`.
- A push carries commits only. A fresh `bd remember` sits uncommitted in the
  working set, so it does not reach the seed, and a bare `DOLT_PULL` refuses with
  `cannot merge with uncommitted changes` until the working set is committed. A
  merging pull also drops the same eight foreign keys the hard reset does. Both
  are for `mugicrew sync` to handle, not this procedure.
