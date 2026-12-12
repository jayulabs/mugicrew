# ADR 0501: A backup or sync remote's Dolt user holds SUPER ON *.* alone, which is admin-equivalent

Status: Accepted
Date: 2026-12-11
Amends ADR 0368 (a-backup-destination-is-seeded-by-hand…) §1.
Amended by ADR 0502 (a-backup-or-sync-remote-s-credential-is-isolated-by-the-network…) (§2: admin-equivalence holds only where the SQL port is reachable).

Chart "A backup and sync remote's Dolt user holds only the privileges a remotesapi
push, fetch and clone need". Settles grilling "How install.md, ADR 0368 and the
narrowing Errand present a SUPER-only grant that is still admin-equivalent". Rests on
docs/research/dolt-remotesapi-privilege-checks-per-operation.md (§1-§4 from source, §9
measured).

## Context

ADR 0368 §1 granted the push user SUPER on the strength of a research note that only
ever used a SUPER user. Dolt's remotesapi checks global `SUPER` on every write RPC and
global `CLONE_ADMIN` (or `SUPER`) on every read RPC. Neither can be granted per
database: Dolt refuses `SUPER` or `CLONE_ADMIN` on `<db>.*` with `Illegal GRANT/REVOKE
command`. Measured on Dolt 2.3.4; the source's authorization is unchanged through 2.8.0.

## Decision

1. **The one Dolt user of the backup and sync remotes holds `GRANT SUPER ON *.*` and
   nothing else.** No `WITH GRANT OPTION`, no `ALL`, no per-database grant. One global
   grant covers both the backup and the sync database.
2. **It is admin-equivalent, and the docs say so.** A SUPER-only user can still
   `DROP DATABASE`, `CREATE USER`, `GRANT` and `CREATE DATABASE`. install.md's
   "Seeding a remotesapi destination" says SUPER is what Dolt's code requires and warns
   that backup.env is an admin credential. It states the measured version as a note
   (measured on 2.3.4, unchanged through 2.8.0), not as a requirement.
3. **Narrowing is verified by grants, not by a denied operation.** No push-capable user
   can show a `DROP DATABASE` failing, so a narrowed user is checked by `SHOW GRANTS`
   matching exactly `USAGE` plus `SUPER ON *.*`, together with a green backup push and a
   green sync.
4. **install.md's Backup troubleshooting explains the grant errors** (ADR 0368 §4):
   `has not been granted CLONE_ADMIN access` (no grant), `has not been granted
   SuperUser access` (can read, cannot push), `Illegal GRANT/REVOKE command` (a
   per-database SUPER or CLONE_ADMIN was tried).

Isolating the remotes from a leaked credential is out of scope here; it is the Signal
"A Bead Graph's backup and sync remotes are isolated from a leaked remote credential".

## Considered Options

- **Per-database grants on the two databases.** Dolt refuses them for SUPER and
  CLONE_ADMIN, and `ALL ON <db>.*` passes no remotesapi RPC at all.
- **`CLONE_ADMIN ON *.*` alone.** Fetch and clone pass, but every push is refused.
- **Keep `ALL ON *.* WITH GRANT OPTION`.** Everything passes, but nothing a push needs
  depends on it; dropping it costs nothing.
