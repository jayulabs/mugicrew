# Whether Dolt's sql-server can serve remotesapi on the network with its SQL listener local, and what the remotesapi port can do

Status: Research (input to the Chart "A leaked backup or sync credential can neither administer its Dolt server nor drop its own remote", mc-e7qcx)
Date: 2026-12-11
Bead: mc-e7qcx.2

## Purpose

The Chart rests isolation on the network. A leaked `backup.env` credential should reach
only the remotesapi port. The SQL listener should be reachable only locally. This doc
checks two facts on Dolt `v2.3.4` (the devShell's: `dolt version` prints `dolt version 2.3.4`)
and `v2.8.0`:

1. **Binding.** Where the remotesapi listener binds, and whether SQL can be kept local while remotesapi serves.
2. **RPC surface.** Whether anything on the remotesapi port can administer the server or a database.

Sources were cloned for this run:

- Dolt `v2.3.4` at commit `373301a56c9a82d42baadb7ee28c8892267268ca`.
- Dolt `v2.8.0` at commit `ceb751db2bb8154c7181ec03305d08a968466b35`.
- go-mysql-server at the versions each tag's `go/go.mod` pins:
  - `v0.20.1-0.20260911052513-3251df1dbb9f` for `v2.3.4` (`go/go.mod:68`).
  - `v0.20.1-0.20261204223742-c11ec7304103` for `v2.8.0` (`go/go.mod:33`).
  - Both fetched with `go mod download`.

Unless a line says otherwise, a citation is `v2.3.4`, then `v2.8.0`. Paths are relative to `go/`.

**Answer in short:**

- remotesapi always binds every interface on its own port, `":<remotesapi.port>"`. It never reads `listener.host`.
- The SQL listener binds `listener.host:listener.port` and can be set to `127.0.0.1`. It can't be turned off.
- So the Chart's layout is the default behaviour when `listener.host` is local.
- The remotesapi port serves only `ChunkStoreService` plus a table-file HTTP handler. Nothing on it runs SQL, creates, drops or renames a database, changes users or grants, or shuts down the server.
- A push can still rewrite or delete branches of a database that already exists. Section 2.4 covers this.

## 1. The remotesapi listener binds all interfaces on its own port

- The sql-server starts remotesapi only when `RemotesapiPort()` is non-nil (`cmd/dolt/commands/sqlserver/server.go:744` / `:782`).
- It builds the address as `listenaddr := fmt.Sprintf(":%d", port)` with no host part (`server.go:756` / `:794`).
- That same string is passed as both `HttpListenAddr` and `GrpcListenAddr` (`server.go:763-764` / `:801-802`).
- `remotesrv.Server.Listeners` calls `net.Listen("tcp", s.httpListenAddr)`, or `tls.Listen` when TLS is set (`libraries/doltcore/remotesrv/server.go:225-232` / `:244-251`). In Go, `":<port>"` means every local address.
- The YAML block `remotesapi:` has exactly two keys, `port` and `read_only` (`libraries/doltcore/servercfg/yaml_config.go:125-128` / `:131-134`). There is no host or address key.
- The CLI has the same two flags: `--remotesapi-port` and `--remotesapi-readonly` (`cmd/dolt/commands/sqlserver/sqlserver.go:55-56, 213-214`).
- `listener.host` feeds only the SQL listener (§2) and the session `ServerHost` (`server.go:277`). The `RunRemoteSrv` block reads neither `Host()` nor `ListenerConfig` (`server.go:742-810`).
- The `RunRemoteSrv` block is byte-identical between the two tags. A `diff` of the `RunRemoteSrv := … controller.Register(RunRemoteSrv)` span printed nothing.
- **Cluster mode is separate.** Only `cluster.remotesapi` has an `address` key (`yaml_config.go:275-282`), and its server is a second one (`server.go:812-848`). Cluster mode doesn't apply to a backup or sync remote.

**Result:** remotesapi can't be limited to one interface through Dolt config at either tag. If only some networks should reach it, that takes a host firewall or a network policy outside Dolt.

## 2. The SQL listener binds `listener.host` and can't be turned off

- `handleProtocolAndAddress` always sets `serverConf.Address = net.JoinHostPort(Host(), Port())` on `tcp` (`server.go:1277-1286` / `:1325-1334`).
- It adds a unix socket only as an extra listener (`server.go:1288-1293` / `:1336-1341`).
- go-mysql-server's `NewListener` always calls `newNetListener(protocol, address)` first. It opens the unix listener only "if 'unixSocketPath' is not empty", as a second listener (`server/listener.go:55-75` in both pinned GMS versions).
- So no setting gives a socket-only server.
- `ValidateConfig` requires `listener.port` in 1024-65535 (`libraries/doltcore/servercfg/serverconfig.go:322` / `:341`). Port 0 can't be used as an off switch.
- `listener.host` must be `localhost` or a value `net.ParseIP` accepts (`serverconfig.go:315-321` / `:334-340`).
- `CheckForUnixSocket` returns a socket in two cases (`serverconfig.go:548-560` / `:680-692`):
  - when `listener.socket` is set (`yaml_config.go:105` / `:109`; CLI `--socket`, `sqlserver.go:212`);
  - when `Host() == "localhost"`, in which case it uses `/tmp/mysql.sock` (`serverconfig.go:78` / `:81`).
- The default host is `localhost` (`serverconfig.go:55` / `:57`). By default, then, SQL is on loopback TCP plus `/tmp/mysql.sock`.
- **No shared port.** remotesapi always runs as its own `net.Listen` (§1). The only multiplexing is gRPC and HTTP sharing the remotesapi listener (`remotesrv/server.go:154-167, 192-200` / `:163-176, 201-209`). The MySQL protocol is never served on it.
- **Metrics** is its own listener at `metrics.host:metrics.port`. It runs only when both are set (`server.go:645-648` / `:683-686`).

**Config that binds SQL to loopback and remotesapi to every interface** (both tags):

```yaml
listener:
  host: 127.0.0.1     # or "localhost": same TCP bind plus /tmp/mysql.sock
  port: 3306
remotesapi:
  port: 50051         # binds ":50051", every interface, IPv4 and IPv6
```

This is equivalent to `dolt sql-server -H 127.0.0.1 -P 3306 --remotesapi-port 50051` (`sqlserver.go:190-191, 213` / `:195-196, 218`).

## 3. What the remotesapi port serves

### 3.1 One gRPC service, plus a table-file HTTP handler

- `remotesrv.NewServer` registers exactly one gRPC service, `RegisterChunkStoreServiceServer` (`remotesrv/server.go:141` / `:150`).
- It sets no reflection, health or admin service. A grep for `Register.*Server(` across `libraries/doltcore/remotesrv/` and `sqle/remotesrv.go` finds only that call at each tag.
- The cluster controller's extra gRPC services go only onto the cluster server (`server.go:841` / `:879`), never onto the plain remotesapi server.
- `ChunkStoreService` has twelve RPCs, the same at both tags (`proto/dolt/services/remotesapi/v1alpha1/chunkstore.proto:23-61` / `:29-92`): `GetRepoMetadata`, `HasChunks`, `GetDownloadLocations`, `StreamDownloadLocations`, `StreamChunkLocations`, `GetUploadLocations`, `Rebase`, `Root`, `Commit`, `ListTableFiles`, `RefreshTableFileUrl`, `AddTableFiles`.
- All twelve are chunk and table-file transfer plus a root-hash swap. None takes SQL, a user, a grant, a database name to create or drop, or a shutdown request.
- The other traffic on the port goes to `filehandler.ServeHTTP` (`remotesrv/http.go:78-138` / `:77-136`). It allows only:
  - `GET` of a table file whose last path part parses as a hash;
  - `POST`/`PUT` uploads, which are refused with 403 under `read_only` (`http.go:131` / `:129`).
- Every request URL must first unseal with a key `NewSingleSymmetricKeySealer` draws at random at server start (`http.go:83` / `:82`; `remotesrv/sealer.go:58-65`; `remotesrv/server.go:122` / `:131`). So the HTTP path accepts only URLs an authenticated RPC handed out.

### 3.2 Who may call each RPC

- Every gRPC call goes through `ServerInterceptor`, which `sqle.WithUserPasswordAuth` installs (`sqle/remotesrv.go:180-187`; `server.go:777-778` / `:815-816`).
- `requireSuperUser` sorts methods into two tables:
  - SUPER: `AddTableFiles`, `Commit`, `GetUploadLocations` (`remotesrv/interceptors.go:38-42`).
  - `CLONE_ADMIN`: the eight read RPCs (`interceptors.go:44-53`).
  - Any other method, `Rebase` included, fails with `unknown rpc method` (`interceptors.go:105-115`, same lines at both tags).
- `ApiAuthenticate` checks Basic credentials against the account for the request's source address (`server.go:1098-1129` / `:1143-1174`).
- `ApiAuthorize` checks `CLONE_ADMIN`, or `SUPER` on the current database (`server.go:1131-1155` / `:1176-1200`).
- `apps/mugicrew/docs/research/dolt-remotesapi-per-user-force-push-and-branch-delete-denial.md` §1 already covers this table.

### 3.3 No database is created, dropped or renamed

- The plain remotesapi server builds its store with `sqle.DoNotCreateUnknownDatabases` (`server.go:771` / `:809`; constant at `sqle/remotesrv.go:164`).
- `remotesrvStore.Get` calls `CreateDatabase` only when `s.createDBs` is true. Otherwise it returns the provider's not-found error (`sqle/remotesrv.go:41-61`, same lines at both tags).
- So a push to an unknown database name fails, and no RPC path reaches drop or rename.

### 3.4 A push can delete or rewrite a branch

- A SUPER-holding credential can `Commit` a new root hash for an existing database.
- The prior doc shows that a branch delete or force push from the client is just such a root swap. There is no per-ref check on the server, `branch_control` doesn't apply, and the only server-side switch is `read_only` for everyone (`dolt-remotesapi-per-user-force-push-and-branch-delete-denial.md` §2-§5).
- So a leaked SUPER credential can delete or rewind every branch of the remote database through remotesapi alone, with no SQL access.
- That is history loss within the database. It is not administration of the server.
- This is history protection, which is out of scope for this setup. The Chart's scoping call is settled: the isolated credential is meant to protect the server, not each branch. `remotesapi.read_only: true` is the only server-side switch, and it blocks every push (§4).

### 3.5 The `mysql` and `information_schema` names don't resolve to a pushable database

The question: can a remotesapi caller name `mysql` or `information_schema` in the URL path and reach the privilege tables or the catalog?

Source trace (`v2.3.4` / `v2.8.0`, paths relative to `go/`):

- `remotesrvStore.Get` takes the URL path as the database name and calls `sess.Provider().Database(sqlCtx, path)` (`libraries/doltcore/sqle/remotesrv.go:47`, same line at both tags). `sess.Provider()` returns a `dsess.DoltDatabaseProvider` (`libraries/doltcore/sqle/dsess/session.go:191` / `:292`), which is Dolt's own provider. It is not go-mysql-server's `Catalog`.
- `DoltDatabaseProvider.Database` calls `SessionDatabase` and returns `sql.ErrDatabaseNotFound` when its bool is false (`libraries/doltcore/sqle/database_provider.go:398-405` / `:422-429`).
- `SessionDatabase` reads only the provider's own map of Dolt-backed databases: `p.databases[baseName]` (`database_provider.go:1778` / `:1801`, where `v2.8.0` keys by `doltdb.ParseQualifiedDbName(name).DbKey()`).
- When the name is absent it calls `databaseForClone` and returns not-found if that gives nil (`database_provider.go:1784-1787` / `:1807-1810`). `databaseForClone` returns `nil, nil` unless read replication is active (`database_provider.go:1670-1672` / `:1696-1698`). A backup or sync remote's server has no read replication configured.
- `information_schema` and `mysql` are answered by go-mysql-server's catalog, not the provider. `Catalog.Database` returns `c.InfoSchema` for `information_schema` and wraps the provider in `mysql_db.NewPrivilegedDatabaseProvider` otherwise (`sql/analyzer/catalog.go:185-195` in both pinned GMS versions; `HasDatabase` at `:173-183`). That path is only for SQL name resolution; remotesapi never goes through it.
- Even a hit on a non-Dolt database would stop at `db.(dsess.SqlDatabase)` and return `ErrUnimplemented` (`sqle/remotesrv.go:63-66`).
- `DoNotCreateUnknownDatabases` (§3.3) stops `Get` from creating a database named `mysql` or `information_schema` when the lookup fails.

**Result:** remotesapi answers `database not found: <name>` for both names at both tags. The source trace is the same at both tags apart from the `v2.8.0` key type. The measured run (§5.1) confirms it on `v2.3.4`.

## 4. What this means for the Chart

- **Holds:** with `listener.host: 127.0.0.1` (or `localhost`) and `remotesapi.port` set, only the remotesapi port and its HTTP table-file handler are reachable off-host. Metrics is reachable only if `metrics.host`/`metrics.port` are set.
- **Holds:** nothing on that port runs SQL, changes users or grants, creates, drops or renames a database, or stops the server (§3.1-§3.3).
- **Does not hold through Dolt config alone:** limiting remotesapi to one interface or one subnet. It binds `":port"` (§1), so that needs a host firewall or a network policy.
- **Not covered by network isolation:** branch deletion and force rewinds by a SUPER pusher (§3.4). `remotesapi.read_only: true` blocks them, but it blocks every push, for every user.
- **Note:** SUPER over remotesapi is the same SUPER grant that would allow `DROP DATABASE` over SQL. Network isolation is the only thing that stops a pusher's credential from administering the server. The SQL listener must therefore stay off any address the credential's holder can reach, and the SQL account should be host-scoped (§3.2: authentication is per source address).

## 5. Measured: SQL on loopback, remotesapi reached from another address

Bead: mc-e7qcx.3 ("Measure a local sql-server whose SQL listener is local-only while a SUPER user pushes, fetches and clones over remotesapi from another address").
Harness: `apps/mugicrew/prototype-remotesapi-local-sql/measure.sh` on side ref `refs/mugicrew/prototypes/mc-e7qcx`, with `results.json` holding the full output.

**Setup.**

- Dolt `dolt version 2.3.4`.
- The harness runs inside an unprivileged user and network namespace (`unshare --user --map-root-user --net`).
  - The server namespace runs `dolt sql-server --config config.yaml`.
  - A nested namespace is the client. It reaches the server over a veth pair, from `10.77.0.2` to `10.77.0.1`, so every client op comes from a non-loopback address.
- Databases: two, named `<workspace>_backup` and `<workspace>_sync` after a Workspace's remotes, stand in for the remotes. A third, `victim`, is a database the client must not be able to drop.
- The one user is `pusher`@'%'. `SHOW GRANTS` printed exactly ``GRANT SUPER ON *.* TO `pusher`@`%` ``.
- Root has a password and connects only from `127.0.0.1` inside the server namespace.
- Two configs were measured. The control differs only in `host: 0.0.0.0`:

```yaml
listener:
  host: 127.0.0.1
  port: 3306
remotesapi:
  port: 50051
```

**Listening sockets** (`ss -ltnp` in the server namespace):

| Config | SQL | remotesapi |
|---|---|---|
| `listener.host: 127.0.0.1` | `127.0.0.1:3306` | `*:50051` |
| Control: `listener.host: 0.0.0.0` | `*:3306` | `*:50051` |

These match §1 and §2.

**Results from the client at `10.77.0.2`:**

| Op, as `pusher` | `127.0.0.1` config | Control `0.0.0.0` |
|---|---|---|
| `dolt push --force --user pusher` (seed), both databases | pass | pass |
| `dolt push --user pusher`, both databases | pass | pass |
| `dolt fetch --user pusher`, both databases | pass | pass |
| `dolt clone --user pusher http://10.77.0.1:50051/<db>`, both databases | pass | pass |
| `dolt --host 10.77.0.1 --port 3306 --no-tls -u pusher sql -q 'select 1'` | fails: connection refused | connects |
| `dolt --host 10.77.0.1 -u pusher sql -q 'select 1'` (no `--no-tls`) | fails: connection refused | **fails: TLS error** (see below) |
| `... --no-tls -u pusher sql -q 'DROP DATABASE victim'` | fails: connection refused; `victim` survives | **succeeds; `victim` dropped** |
| Raw TCP connect to `10.77.0.1:3306` | `Connection refused` | connects |
| MySQL protocol to the remotesapi port (`--port 50051 --no-tls`) | hangs; killed at 60 s | hangs; killed at 60 s |

**Exact error text of the install.md check** when SQL is local-only (`--no-tls`, and also without it):

```
failed to connect to the dolt sql-server at 10.77.0.1:3306: dial tcp 10.77.0.1:3306: connect: connection refused
```

**The bare check passes falsely.**

- Against the exposed control server, the check without `--no-tls` also fails, with this error:

  ```
  failed to connect to the dolt sql-server at 10.77.0.1:3306: TLS requested but server does not support TLS
  ```

- The `dolt` CLI requests TLS by default, and a default sql-server offers none.
- So a bare `dolt --host <host> -u <user> sql` failing does not show that SQL is unreachable.
- The check install.md gives must pass `--no-tls`. It passes only when the error ends in `connect: connection refused`. A timeout counts too, where a firewall drops packets. Any other error, the TLS one included, is not a pass.
- The human chose this form in the session.

**Verdict.**

- The config in §2 gives the isolation on Dolt 2.3.4.
- A SUPER-only credential from another address can seed, push, fetch and clone both remotes over remotesapi. It can't open a SQL session, so it can't run `DROP DATABASE`.
- The control shows that the harness detects an exposed SQL port: the same credential dropped `victim` there.

### 5.1 Measured: push and clone against `mysql` and `information_schema`

Harness: the same `measure.sh`, extended on the side ref (`refs/mugicrew/prototypes/mc-e7qcx`) by bead mc-32ha7.1. Same namespaces, same non-loopback client at `10.77.0.2`, same SUPER-only `pusher`@'%'. For both configs (`127.0.0.1` and the `0.0.0.0` control) the client ran, as `pusher`:

- `dolt push` and `dolt push --force` to `http://10.77.0.1:50051/mysql` and `/information_schema`;
- `dolt clone` of both URLs;
- `dolt push --force` to `/no_such_db`, a name that exists nowhere, for the create path.

| Op, as `pusher` | `127.0.0.1` config | Control `0.0.0.0` |
|---|---|---|
| push to `mysql`, forced and not | refused | refused |
| push to `information_schema`, forced and not | refused | refused |
| clone of `mysql` | refused | refused |
| clone of `information_schema` | refused | refused |
| forced push to `no_such_db` | refused | refused |

Every refusal ended in `rpc error: code = Unknown desc = database not found: <name>`, which is the answer §3.5 predicts.

After the ops, `SHOW DATABASES` (as root, over loopback) listed `information_schema`, `mysql`, `ws_backup` and `ws_sync`, plus `victim` in the `127.0.0.1` run. `no_such_db` was not created. The `mysql.user` rows were the same as before: `__dolt_local_user__`, `event_scheduler`, `pusher` and `root`.

The harness asserts these external results (exit codes, error text, databases and users afterwards), not Dolt internals. The stop rule did not fire: no push or clone succeeded. So install.md may say an isolated credential can't administer its server over remotesapi. Source and measurement agree at `v2.3.4`. `v2.8.0` rests on the source trace alone, which is identical for this path.

## Open questions / gaps

- Settled: "a SUPER pusher can delete or rewind every branch" (§3.4) is history protection, out of scope for this setup.
- Measured in §5: loopback SQL with remotesapi on another address, with push, fetch and clone from a second address.
- Closed in §3.5 and §5.1: remotesapi doesn't resolve `mysql` or `information_schema` to a database. Push and clone are refused with `database not found`.
- Not checked: `newNetListener` at the `v2.8.0` GMS pin. Its `NewListener` opens TCP before the socket at the same lines as `v2.3.4`'s (`server/listener.go:55-60`). The unix `SO_REUSEADDR` setup was read only at the `v2.3.4` pin (`server/net_listener_unix.go:17-22`).
- Not checked: whether the Dolt sql-server config docs on dolthub.com say anything different. This doc relies on code only.
