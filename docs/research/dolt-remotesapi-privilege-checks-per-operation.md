# Which SQL privileges Dolt's remotesapi checks for a push, a forced push, a fetch and a clone

Status: Research (input to the Spec of mc-0wavm and its grant-measuring prototype, mc-0wavm)
Date: 2026-12-11
Bead: mc-0wavm.2

## Purpose

A backup or sync remote's Dolt user should hold only the privileges that a remotesapi
push, forced push, fetch and clone need. This doc reads Dolt's source to find which
privilege sql-server's remotesapi checks for each request, whether that check is per
database or global (`*.*`), and whether any path still needs `SUPER`. It covers the
devShell's pinned Dolt (`v2.3.4`) and the latest release (`v2.8.0`), so the prototype
(the bead "Measure the least grant set a remotesapi push, forced push, fetch and clone
pass with on the homelab's Dolt version") knows which grants to try. It also settles
which of Dolt's two docs the code backs: the 2023 push-support post ("a Super User")
or the remote-authentication page (`CLONE_ADMIN` plus "appropriate write grants").

**Answer, the same for v2.3.4 and v2.8.0:**

| Operation | RPCs it sends | Privilege checked | Scope that passes |
|---|---|---|---|
| clone | reads only | `CLONE_ADMIN` (dynamic) | global only (`ON *.*`) |
| fetch / pull | reads only | `CLONE_ADMIN` (dynamic) | global only (`ON *.*`) |
| push | reads + `GetUploadLocations`, `AddTableFiles`, `Commit` | `SUPER` for the writes | global only (`ON *.*`) |
| forced push | same RPCs as push | `SUPER` for the writes | global only (`ON *.*`) |

A push still needs `SUPER`, and only a global grant passes. No per-database grant
satisfies any remotesapi check. Global `SUPER` also passes the read checks, so
`GRANT SUPER ON *.*` alone covers all four operations. That is what install.md grants
today (`apps/mugicrew/docs/install.md:345`). The 2023 push-support post matches the
code. The remote-authentication page's "appropriate write grants" matches nothing in
it: no `INSERT`/`UPDATE`/per-database grant is ever consulted.

Sources: Dolt, `https://github.com/dolthub/dolt`, at tag `v2.3.4` (commit
`373301a56c9a82d42baadb7ee28c8892267268ca`; `dolt version` in the devShell →
`dolt version 2.3.4`) and tag `v2.8.0` (commit
`ceb751db2bb8154c7181ec03305d08a968466b35`). go-mysql-server (GMS),
`https://github.com/dolthub/go-mysql-server`, at the commit each tag's `go/go.mod`
pins: `v2.3.4` → `v0.20.1-0.20260911052513-3251df1dbb9f`, `v2.8.0` →
`v0.20.1-0.20261204223742-c11ec7304103`. Line numbers are for `v2.8.0` and GMS
`c11ec7304103` unless marked otherwise.

## 1. Each RPC is classed as "super user" or "clone admin"; there is no third class

- `SUPER_USER_RPC_METHODS` lists the three write RPCs: `AddTableFiles`, `Commit` and
  `GetUploadLocations` (`go/libraries/doltcore/remotesrv/interceptors.go:38-42`).
- `CLONE_ADMIN_RPC_METHODS` lists the eight read RPCs: `GetDownloadLocations`,
  `GetRepoMetadata`, `HasChunks`, `ListTableFiles`, `RefreshTableFileUrl`, `Root`,
  `StreamDownloadLocations` and `StreamChunkLocations` (`interceptors.go:44-53`).
- `requireSuperUser` maps an RPC to `true` (super), `false` (clone admin) or an
  "unknown rpc method" error (`interceptors.go:105-115`). Both the unary and stream
  interceptors call it and then `authenticate` (`interceptors.go:68-96`), which calls
  `ApiAuthorize(ctx, needsSuperUser)` and returns `PermissionDenied` on failure
  (`interceptors.go:119-133`).
- The interface comment states the policy: "our resource policy is binary currently,
  a user either is a SuperUser (form Commit) or they have a CLONE_ADMIN grant for read
  operations" (`interceptors.go:61-65`).
- `ApiAuthorize` gets only the user (from the SQL context) and that boolean. The
  request's `repo_path` or `repo_id` never reaches the check (`interceptors.go:65`,
  `:127`).

## 2. sql-server's `ApiAuthorize`: SUPER for writes, CLONE_ADMIN for reads

`remotesapiAuth.ApiAuthorize` (`go/cmd/dolt/commands/sqlserver/server.go:1176-1198`;
`v2.3.4`: `:1131-1153`, same text):

- Reads build `sql.NewDynamicPrivilegedOperation(plan.DynamicPrivilege_CloneAdmin)`
  (`server.go:1182`).
- Writes build `sql.NewPrivilegedOperation(PrivilegeCheckSubject{Database:
  sqlCtx.GetCurrentDatabase()}, sql.PrivilegeType_Super)` (`server.go:1183-1187`).
- Both are decided by `r.rawDb.UserHasPrivileges(sqlCtx, privOp)` (`server.go:1189`).
  The errors are "has not been granted SuperUser access" and "has not been granted
  CLONE_ADMIN access" (`server.go:1192-1195`). The prototype can expect these strings.
- The user is the HTTP basic-auth user. It is resolved against the request's source
  address (`ApiAuthenticate`, `server.go:1143-1174`), so the `'user'@'host'` row that
  matches the client's address is the one checked.

## 3. The SUPER check's "database" is empty, and SUPER can only be held globally

The write check names a database subject, but no per-database grant can pass it:

- The SQL context comes from `sqlEngine.NewDefaultContext`
  (`server.go:795-797`, `:815`). That builds a session from
  `sql.NewBaseSessionWithVariables` (`go/cmd/dolt/commands/engine/sqlengine.go:499-505`),
  which starts with current database `""` (GMS `sql/base_session.go:746-748`,
  `newBaseSession("", ...)`). Nothing on the remotesapi path sets a current database:
  `SetCurrentDatabase` does not appear in `go/libraries/doltcore/remotesrv/` or
  `go/libraries/doltcore/sqle/remotesrv.go` (`git grep -n SetCurrentDatabase v2.8.0
  -- go/libraries/doltcore/remotesrv go/libraries/doltcore/sqle/remotesrv.go` → no
  output). So the subject is `Database: ""`, never the repo being pushed.
- GMS `UserHasPrivileges` returns true at once if the user's active set has global
  `SUPER` (`sql/mysql_db/mysql_db.go:752-758`). Otherwise, for a static privilege, it
  checks the global set, then `privSet.Database(database)` with `""` falling back to
  the (empty) current database (`mysql_db.go:765-795`).
- `SUPER` can't be stored per database anyway. `GRANT SUPER ON *.*` adds it as a global
  static privilege (GMS `sql/plan/grant.go:387-388`). `HandleDatabasePrivileges` has no
  `Super` case, so `GRANT SUPER ON db.*` falls to `default` and fails with "Illegal
  GRANT/REVOKE command" (`grant.go:408-470`, `:465-466`).
- Result: a write RPC passes only for a user with global `SUPER`.

## 4. CLONE_ADMIN is a dynamic privilege, and those are global-only

- For a dynamic privilege, `UserHasPrivileges` checks only `privSet.HasDynamic` on the
  global set. The code comments: "Dynamic privileges are only allowed at a global
  scope" (`mysql_db.go:798-806`).
- `GRANT CLONE_ADMIN ON *.*` adds a global dynamic privilege (`grant.go:395-399`).
  `GRANT CLONE_ADMIN ON db.*` fails with "Illegal GRANT/REVOKE command: dynamic
  privileges may only operate at a global scope" (`grant.go:462-464`).
- Global `SUPER` also passes the read check through the short-circuit at
  `mysql_db.go:756-758`. A `SUPER`-only user can therefore clone and fetch.

## 5. Which RPCs each operation sends

Client call sites (`go/libraries/doltcore/remotestorage/`):

- Reads (clone, fetch, and the read half of a push): `GetRepoMetadata`
  (`chunk_store.go:163`, `:787`), `Root` (`:821`), `HasChunks` (`:672`),
  `ListTableFiles` (`:1162`), `RefreshTableFileUrl` (`:573`, `:1258`),
  `StreamDownloadLocations` (`chunk_fetcher.go:287`) and `StreamChunkLocations`
  (`chunk_fetcher.go:376`). All are clone-admin RPCs (§1).
- Writes (push only): `GetUploadLocations` (`chunk_store.go:996`), `AddTableFiles`
  (`:1136`) and `Commit` (`:878`). All are super-user RPCs (§1). A push ends with
  `Commit`, so it can't succeed without passing the `SUPER` check.
- A forced push looks the same to the server. `CommitRequest` carries only `repo_id`,
  `current`, `last`, `chunk_table_info`, `client_repo_format` and `repo_path`. It has
  no ref, mode or force flag (`proto/dolt/services/remotesapi/v1alpha1/chunkstore.proto:345-352`).
  Force is decided in the client. See
  `apps/mugicrew/docs/research/dolt-remotesapi-per-user-force-push-and-branch-delete-denial.md`
  §2-§3, read at `v2.8.2`.
- Table-file bytes move over remotesapi's HTTP file server. It authorizes by
  unsealing a URL that a gRPC RPC issued, not by a SQL check
  (`go/libraries/doltcore/remotesrv/http.go:77-87`; the HTTP interceptor only creates
  a SQL context, `go/libraries/doltcore/sqle/remotesrv.go:243-265`). Its access
  therefore follows the RPC that issued the URL.

## 6. v2.3.4 vs v2.8.0: no difference in authorization

- `interceptors.go` is byte-identical between the tags (`git diff --quiet v2.3.4 v2.8.0
  -- go/libraries/doltcore/remotesrv/interceptors.go` → exit 0).
- `ApiAuthorize` and `ApiAuthenticate` read the same at both tags (`v2.3.4`
  `server.go:1096-1153`, `v2.8.0` `server.go:1141-1198`). In the `server.go` diff, the
  only changed line that mentions auth, privileges or remotesapi is a TLS-policy call
  for cluster remotesapi (`git diff v2.3.4 v2.8.0 -- go/cmd/dolt/commands/sqlserver/server.go`,
  filtered for `auth|priv|super|clone|remotesapi`).
- The other remotesrv changes are not about authorization: repo-path validation
  (`validate.go`, `http.go`), upload-body verification (`http.go`), shutdown handling
  (`server.go`) and a path separator fix (`grpc.go:162`). The `CommitRequest` message
  is the same.
- GMS's privilege code is unchanged between the two pins (`git diff --stat
  3251df1dbb9f c11ec7304103 -- sql/mysql_db/mysql_db.go sql/plan/grant.go
  sql/mysql_db/privilege_set.go sql/privileges.go` → no output).
- History: the `SUPER` check on `Commit` dates from `fb42db45e` (2023-12-08, "Add
  Super User permission check to Commit RPC"). The per-RPC table dates from
  `cdda72869` (2023-12-14, "List all RPC methods and their perms"). Neither file has a
  commit in `v2.3.4..v2.8.0` (`git log --oneline v2.3.4..v2.8.0 --
  go/libraries/doltcore/remotesrv/interceptors.go go/libraries/doltcore/sqle/remotesrv.go`
  → no output). This matches the 2023-12-29 push-support post's "Super User".

## 7. What a SUPER grant lets the user do beyond remotesapi

- In GMS, global `SUPER` short-circuits every privilege check, static and dynamic
  (`mysql_db.go:754-758`). A remotesapi push user therefore passes every SQL check on
  the server as well: `DROP DATABASE` on any database, `CREATE USER`, and the
  other privileged operations.
- Leaving out `WITH GRANT OPTION` doesn't narrow this much. Because of that
  short-circuit, a `SUPER` holder passes the authorization check of any statement
  that goes through `UserHasPrivileges`. For example, `GrantRole.CheckAuth` accepts a
  global `SUPER` holder outright (GMS `sql/plan/grant.go:617-622`). So the least set the source
  allows for a pushing user (global `SUPER`, nothing else) is still effectively admin
  on the whole server.
- Privilege checking is turned off entirely only when `ExternalDisableUsers` is set
  (`server.go:663-672`, `mysqlDb.SetEnabled(false)`; with checking off,
  `UserHasPrivileges` returns true at `mysql_db.go:760-762`). That is an embedding
  switch, not a grant, and does not help here.

## 8. What this leaves for the Chart

- Least set by source: a push-capable user (backup push, forced seed push, sync push)
  needs `GRANT SUPER ON *.*`. A read-only user (clone, fetch) needs only
  `GRANT CLONE_ADMIN ON *.*`. Neither can be scoped to `ws_backup` or
  `ws_sync`, so the Chart's "per-database grants on both databases" cannot be met
  on either version.
- Because one user must push to both remotes (Chart's Out-of-scope keeps one user),
  the measured set should come out as `SUPER ON *.*` alone. `GRANT OPTION`,
  `ALL`, and every other global privilege can be dropped, since none is consulted.
  install.md's existing seed (`install.md:345`) already matches. The amendment to
  ADR 0368 (a-backup-destination-is-seeded-by-hand…) can say the SUPER grant is what
  Dolt's code requires, citing §2-§3, and not a by-product of only testing a SUPER user.

## Open questions / gaps

- **Not measured.** This doc comes from reading source. The prototype should confirm
  on the homelab pod's Dolt version that (a) a `CLONE_ADMIN`-only user clones and
  fetches but a push fails with "has not been granted SuperUser access", (b) a
  `SUPER`-only user does all four, and (c) `GRANT SUPER ON ws_backup.*` and
  `GRANT CLONE_ADMIN ON ws_backup.*` are refused.
- **Pod version unknown.** The homelab pod's Dolt version wasn't read. The finding
  holds for `v2.3.4` and `v2.8.0` and, by the history in §6, for every tag since
  `cdda72869` (December 2023). A pod older than that would need its own read.
- **Role grants not traced.** `UserActivePrivilegeSet` merges active roles. Whether a
  remotesapi session has any active roles (no `SET ROLE` is possible on this path)
  wasn't checked. A `SUPER` granted only through a role might not pass.
- **Docs page not reconciled with DoltHub.** The remote-authentication page's "appropriate
  write grants" has no counterpart in the code at either tag. Whether it describes
  DoltHub/DoltLab, not sql-server, or is just out of date, wasn't researched.
- **Newer tags.** `v2.8.1` and `v2.8.2` exist. The earlier doc
  (`dolt-remotesapi-per-user-force-push-and-branch-delete-denial.md` §6) found the
  same authorization at `v2.8.2`. Recheck `interceptors.go` and `ApiAuthorize` on any
  upgrade.

## 9. Measured on Dolt 2.3.4 (prototype mc-0wavm.3)

Measured 2026-12-11 by the bead "Measure the least grant set a remotesapi push,
forced push, fetch and clone pass with on the homelab's Dolt version". The run
used a scratch local `dolt sql-server --remotesapi-port` at `dolt version 2.3.4`
(the devShell's). The homelab pod's image was not read: the human chose the
devShell version, because §6 found no authorization change from 2.3.4 to 2.8.0.
`root@localhost` had a password. The run created two empty databases,
`ws_backup` and `ws_sync` (`CREATE DATABASE`), and one user `'pusher'@'%'`.
For each grant set it re-created the user, then ran these operations as that
user against both databases:

- over remotesapi: `dolt push --force --user` (the seed), a plain
  `dolt push --user`, `dolt fetch --user` and `dolt clone --user`;
- over SQL: `DROP DATABASE`, `CREATE USER`, `GRANT SELECT ON *.* TO root` and
  `CREATE DATABASE`.

The harness (`measure.sh`, a results page and `results.json`) is on the local
side ref `refs/mugicrew/prototypes/mc-0wavm` under
`apps/mugicrew/prototype-remotesapi-grants/`.

| Grant set | GRANT accepted | forced push, push | fetch, clone | DROP DATABASE, CREATE USER, GRANT, CREATE DATABASE |
|---|---|---|---|---|
| none (`USAGE`) | — | denied | denied | denied |
| `ALL ON ws_backup.*` + `ALL ON ws_sync.*` | yes | denied | denied | denied |
| `CLONE_ADMIN ON *.*` | yes | denied | pass | denied |
| **`SUPER ON *.*`** | yes | **pass** | **pass** | **all succeed** |
| `SUPER, CLONE_ADMIN ON *.*` | yes | pass | pass | all succeed |
| `SUPER` through a role (`GRANT pushrole TO pusher`) | yes | pass | pass | all succeed |
| `SUPER ON ws_backup.*` | **refused** | — | — | — |
| `CLONE_ADMIN ON ws_backup.*` | **refused** | — | — | — |
| `ALL ON *.* WITH GRANT OPTION` (today's live user) | yes | pass | pass | all succeed |

Each result held for both databases. No grant behaved differently for
`ws_backup` and `ws_sync`.

**Measured least set:** `GRANT SUPER ON *.* TO '<user>'@'%';` and nothing else.
`CLONE_ADMIN` adds nothing, because `SUPER` passes the read checks (§4).
`GRANT OPTION`, `ALL` and every other privilege can be dropped. No remotesapi
operation fails without them.

**Why SUPER is needed:** the write RPCs check global `SUPER` and nothing else (§1-§3).
A forced push to an empty `CREATE DATABASE` fails without it. A plain push fails too,
because the database has no common ancestor until a forced push seeds it.

**What SUPER-only still allows:** dropping `WITH GRANT OPTION` does not narrow
much. A `SUPER`-only user could still `DROP DATABASE` any database,
`CREATE USER`, `GRANT` privileges to another account and `CREATE DATABASE`, as
§7 predicted. So no push-capable user can show "a denied op such as DROP
DATABASE fails". The least set is still admin-equivalent on the server.

**Exact error text** a too-narrow grant gives on the client (prefixes vary by verb):

- no `CLONE_ADMIN`/`SUPER`, any operation: `rpc error: code = PermissionDenied desc = API Authorization Failure: <user> has not been granted CLONE_ADMIN access`
  (push and forced push hit the read check first, after `could not access dolt url '<url>'`).
- `CLONE_ADMIN` but no `SUPER`, forced push: `unknown push error; rpc error: code = PermissionDenied desc = API Authorization Failure: <user> has not been granted SuperUser access`.
- Per-database `SUPER`: `Error 1105 (HY000): Illegal GRANT/REVOKE command`.
- Per-database `CLONE_ADMIN`: `Error 1105 (HY000): Illegal GRANT/REVOKE command: dynamic privileges may only operate at a global scope`.
- `USAGE`-only or per-database grants, SQL admin op: `Error 1105 (HY000): command denied to user '<user>'@'%'`.

Side finding: Dolt 2.3.4 does not parse `SET DEFAULT ROLE`, yet a role granted
with `GRANT <role> TO <user>` is active on remotesapi requests anyway. This
closes the "role grants not traced" gap above.
