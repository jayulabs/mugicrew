# ADR 0502: A backup or sync remote's credential is isolated by the network, not by grants

Status: Accepted
Date: 2026-12-11
Amends ADR 0368 (a-backup-destination-is-seeded-by-hand…) §1.
Amends ADR 0501 (a-backup-or-sync-remote-s-dolt-user-holds-super…) §2.

Chart "A leaked backup or sync credential can neither administer its Dolt server nor
drop its own remote". Rests on
docs/research/dolt-remotesapi-bind-address-and-rpc-surface.md (§1-§2 bind, §3.5 and §5.1
`mysql` and `information_schema`).

## Context

ADR 0501 settled that the remotes' Dolt user holds `SUPER ON *.*` and that this is
admin-equivalent over SQL. Dolt can't scope `SUPER` per database, so grants can't make a
leaked `backup.env` harmless. What can: keep the SQL port out of the credential's reach.
Dolt's remotesapi binds every interface on its own port and ignores `listener.host`; the
SQL listener binds `listener.host` and can be set to loopback. The remotesapi port serves
only `ChunkStoreService` and a table-file handler. It creates, drops and renames no
database, changes no user or grant, and resolves neither `mysql` nor `information_schema`
to a database (push and clone are refused with `database not found`, measured in §5.1).

## Decision

1. **The remotes' sql-server binds SQL to loopback and exposes only remotesapi** to the
   credential's networks. Admin (seeding, grants, `DROP DATABASE`) runs locally on the host.
2. **The server hosts only one Bead Graph's remotes**: its backup and sync databases.
   `SUPER` reaches every database on the server over remotesapi, so any other database
   there is exposed to the credential.
3. **One shared credential for backup and sync stays.** ADR 0471
   (a-sync-dials-its-remote-through-a-sync-relay…) is not amended: a per-remote user would
   reach the same two databases.
4. **No doctor probe** (ADR 0368 §4 stands). install.md's by-hand check, run from the
   Device with `--no-tls` against the SQL port, passes only on connection refused or a
   timeout.
5. **install.md's guidance is generic**: the requirement plus one example `config.yaml`.
   Deployment manifests belong to a Workspace's Errands.
6. **Branch deletion and rewinds through remotesapi are history protection**, out of scope
   here. The credential can still rewrite or delete branches of the two databases.

## Amends

- ADR 0368 §1: the seeding SQL runs locally on the host, on a server that is dedicated to
  this graph's remotes and whose SQL is isolated.
- ADR 0501 §2: the credential is admin-equivalent only where the SQL port is reachable.
  With SQL on loopback it can't administer the server.

## Considered Options

- **A separate Dolt server per remote.** Isolates nothing the network doesn't already, and
  doubles the hosts to run.
- **A proxy in front of remotesapi.** Adds a component to filter an RPC surface that
  already has no administrative calls.
- **SQL grants.** Dolt can't scope `SUPER` or `CLONE_ADMIN` per database (ADR 0501).
- **A read-only `CLONE_ADMIN` user for restore drills.** Narrows a different credential,
  not the push one.
