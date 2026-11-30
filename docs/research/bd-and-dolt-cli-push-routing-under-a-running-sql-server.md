# How bd 1.3.0 and Dolt route a credentialed CLI push while a sql-server holds the database

Status: Research (input to the backup-push credential Spec, mc-cqhju)
Date: 2026-11-29
Bead: mc-cqhju.3

## Purpose

The Chart 'A backup push authenticates with the credential currently in
backup.env, whichever process started the bd sql-server' wants a push whose
credential does not come from the sql-server's start-time environment. This
note extends
`docs/research/dolt-backup-and-push-remote-user-auth-under-bd-server-mode.md`
(the "earlier note") with four answers from source:

1. what bd 1.3.0's CLI push route does and where it runs;
2. what the `dolt` CLI's push does when a sql-server holds the same data
   directory, and which process reads `DOLT_REMOTE_PASSWORD`;
3. whether any other path lets a client supply the remote password per push;
4. whether bd gives a hook to set or refresh the environment of the server it
   auto-starts.

Sources (all pinned):

- bd **1.3.0**: `/nix/store/rsg0aksz51xvzxqfag1fxdzp7xzm8rjl-source`, the `src`
  of the devShell's `beads-1.3.0` derivation (`bd version` → `bd version 1.3.0
  (dev)`). Paths are relative to that root.
- Dolt **v2.3.4**: `git clone --depth 1 --branch v2.3.4
  https://github.com/dolthub/dolt` → `373301a56c9a82d42baadb7ee28c8892267268ca`.
  Paths are relative to `go/`. Line numbers are v2.3.4.
- Dolt **v2.5.0**: same repo, tag `v2.5.0` →
  `ea6ad5e1b7731e0c0df5a3252fef8e32dde4d26e`. Section 5 lists the diff.
- gotenv **v1.6.0** (bd's `go.mod:237`): `git clone --depth 1 --branch v1.6.0
  https://github.com/subosito/gotenv` → `14a05352a5cf0f66fd7cbce114374f56065891f0`.
- Sibling measurements: the prototype bead 'Does a dolt push run outside the bd
  sql-server authenticate with its own environment's credential while that
  server runs with a stale one?', whose throwaway is at
  `refs/mugicrew/prototypes/mc-cqhju`,
  `apps/mugicrew/backup/prototype-out-of-server-push/` (`measure.sh`,
  `results-2.3.4.jsonl`, `results-2.5.0.jsonl`). Cited as "the prototype".

## 1. bd 1.3.0's CLI push route

**When it is taken.** `pushToRemote` tries four CLI routes before SQL: git
protocol, credentials, cloud auth, and a matching local remote
(`internal/storage/dolt/store.go:4130-4157`). The credential route,
`prepareCLIRouteForCredentials`, returns true only when credentials are
non-empty, the store is in server mode, `hasCLIDatabase()` holds, the remote is
in the server's `dolt_remotes`, and `ensureMatchingCLIRemote` succeeds
(`internal/storage/dolt/credentials.go:681-704`).
`shouldUseCLIForCredentials` is a wrapper that logs the error and returns false
(`credentials.go:672-679`).

**Whose credentials.** `credentialsForRemote` returns credentials only when
the target is the store's default remote, and nil for any other
(`store.go:3873-3878`). The credentials are `DOLT_REMOTE_USER` and
`DOLT_REMOTE_PASSWORD` read from the bd process (`store.go:1552`, `:1555`). So
the credential route never fires for a separate backup remote.

**Directory.** The subprocess runs with `cmd.Dir = s.CLIDir()`
(`store.go:3773-3784`). `CLIDir` is `<dbPath>/<database>`, or
`<shared dolt dir>/<database>` in shared-server mode (`store.go:3066-3074`).
`hasCLIDatabase` only checks that `<CLIDir>/.dolt` is a directory
(`store.go:3741-3748`). In this Workspace that is `.beads/dolt/<db>`, the
directory the running sql-server serves:

```
$ ls -la $BEADS_DIR/dolt/ $BEADS_DIR/dolt/.dolt     (BEADS_DIR=<repo>/.beads)
.beads/dolt/:       .bd-dolt-ok  .dolt  .doltcfg  <db>
.beads/dolt/.dolt/: config.json  noms  repo_state.json  sql-server.info  stats  temptf  tmp
```

bd starts the server with `cmd.Dir = doltDir`
(`internal/doltserver/doltserver.go:1517-1518`), and Dolt writes
`sql-server.info` under that directory's `.dolt`
(`cmd/dolt/commands/sqlserver/server.go:916-919`, `creds.go:59-61`).

**What it runs there.** In order:

1. `dolt remote -v` in CLIDir, to compare the CLI's URL for the remote with
   the SQL one (`hasMatchingCLIRemote`, `store.go:3724-3736`;
   `internal/storage/doltutil/remotes.go:117-125`, `:189-200`).
2. On a mismatch, `dolt remote remove <name>` and `dolt remote add <name>
   <url>` in CLIDir (`ensureMatchingCLIRemote`, `store.go:3753-3771`;
   `EnsureCLIRemote`, `remotes.go:205-236`). This is the only write bd itself
   asks for.
3. `dolt fsck --quiet` in CLIDir (`prePushFSCK`, `store.go:3897-3919`, called
   from `doltCLIPush`, `store.go:4044`).
4. `dolt push [--force] <remote> <branch>` in CLIDir (`store.go:4047-4055`).

**The child's environment.** `applyToCmd` copies the bd process's environment,
drops any existing `DOLT_REMOTE_USER` and `DOLT_REMOTE_PASSWORD`, and appends
the store's values (`credentials.go:450-469`). Stderr-directed git tracing is
scrubbed and git hooks are disabled (`store.go:3791-3795`, `:4054`).

**No `--user`.** The push argv is `push`, optional `--force`, remote, branch
(`store.go:4047-4051`). `--user` appears in bd only on SQL `CALL`s and on the
clone paths (`grep -rn "'--user'\|\"--user\"" internal cmd` over non-test
files: `internal/remotecache/cache.go:213`,
`internal/storage/dolt/bootstrap.go:150`, `store.go:4161`, `:4165`, `:4520`,
`internal/storage/versioncontrolops/clone.go:18`, `remotes.go:50`, `:69`,
`:86`, `:121`). Dolt never reads `DOLT_REMOTE_USER` (earlier note §1), and
`dolt_push` sets the user param only from `--user`
(`libraries/doltcore/sqle/dprocedures/dolt_push.go:87-92`). So bd's CLI push
to a remotesapi remote dials with no named user, whichever process dials. By
the earlier note §1 case 2 and §2 that is no authorization header, read by a
sql-server remotesapi as `root` with an empty password.

**How the result gets back to the server.** bd does nothing after the
subprocess: `pushToRemote` returns `doltCLIPush`'s error as is
(`store.go:4139-4143`, `:4055-4059`). No fetch or ref write follows. The push
path has no counterpart to the pull path's `verifyPullLanded`
(`store.go:4273`, `:4360-4387`). The server's remote-tracking ref moves only
because, with the server running, the subprocess is a client of that server
(section 2), and the server's own `dolt_push` writes the ref.

**Verdict.** bd's route does not dial from the child while the server holds
the database. Every `dolt` command above goes through the CLI's late binding
(section 2), so with the server up they are SQL calls on the server, and the
credentials bd put in the child's environment are not read by anything. The
comment that the CLI route makes "the child process [inherit] the current
environment" (`credentials.go:790-795`) holds only when no server holds the
store. This answers the prototype's open point ("bd's own CLI push … runs in
the same database directory, so by measurement 1 it proxies too").

## 2. What the dolt CLI's push does beside a running sql-server

**The push command is a SQL call.** `PushCmd.Exec` gets a queryist from
`cliCtx.QueryEngine`, builds `call dolt_push(...)` from its flags and
arguments, and runs it there (`cmd/dolt/commands/push.go:91-104`,
`:152-183`). `--user` becomes a `'--user', ?` argument (`push.go:156-160`).
The CLI has no dial of its own. `dolt remote` is the same shape
(`cmd/dolt/commands/remote.go:120-128`).

**Which engine the queryist is** is decided by `buildLateBinder`
(`cmd/dolt/dolt.go:636-818`):

1. It asks whether the target database is open read-only
   (`dolt.go:737`; `libraries/doltcore/env/environment.go:1376-1386`). A store
   is read-only when the CLI could not take the journal's file lock:
   `newJournalLock` falls back to `ExclusiveAccessMode_ReadOnly` on a lock
   timeout (`store/nbs/journal.go:695-724`). A running sql-server holds that
   lock.
2. If read-only, `lookForServer` is set (`dolt.go:745-748`), and
   `FindAndLoadLocalCreds` walks from the database directory up through its
   parents looking for `.dolt/sql-server.info`
   (`cmd/dolt/commands/sqlserver/creds.go:105-136`).
3. If the file is found and its pid is alive, the CLI connects to
   `localhost:<port>` as the local connection user with the file's secret and
   uses that connection as the queryist: "starting remote mode"
   (`dolt.go:788-810`). The push command is not blocked in this mode; only an
   explicit `--host` is refused for fetch, pull and push (`dolt.go:643-648`).
4. If no file is found, the CLI falls through to a local engine over the
   read-only store: "starting local mode" (`dolt.go:814-817`).

**Which process reads `DOLT_REMOTE_PASSWORD`.** The only reads in Dolt are
`getRPCCredsFromOSEnv` (`libraries/doltcore/env/grpc_dial_provider.go:207`)
and the CLI clone (`cmd/dolt/commands/clone.go:293`); the other hits of
`grep -rn 'DOLT_REMOTE_PASSWORD\|EnvDoltRemotePassword'` are the constant
(`dconfig/envvars.go:23`), a comment and help strings.
`getRPCCredsFromOSEnv` runs inside `dolt_push`'s `GetRemoteDB`
(`dolt_push.go:94`), in the process that executes the procedure:

| Case | Engine | Process that dials and reads the password |
|---|---|---|
| sql-server holds the store, `sql-server.info` on the path up from cwd | the server, over SQL | **the sql-server**. The CLI sends only the query text; its own environment is not transmitted. |
| store locked, no `sql-server.info` on the path up | local, read-only store | **the CLI process** |
| no server | local, read-write | **the CLI process** |

The prototype measured the first row on both pins: the push in
`.beads/dolt/<db>` fails with SQL Error 1105 and "Access denied" from the
server's stale credential, not "must set DOLT_REMOTE_PASSWORD" (prototype
notes, measurement 1). Its symlink route is the second row.

**The tracking ref in each case.** `actions.Push` updates the destination and
then sets the source database's remote ref with `srcDB.SetHeadToCommit`
(`libraries/doltcore/env/actions/remotes.go:130-151`). In the first row the
source is the server's own database, so `remotes/<remote>/<branch>` advances
there. In the second row the source is a read-only store. On the
fast-forward branch `roots, err := …` at `remotes.go:140` declares a new `err`
inside the `case`, so the result of `SetHeadToCommit` at `:151` is assigned to
that inner variable and the check at `:153` sees the outer one: a failed
tracking-ref write is dropped and the push reports success. On the force
branch (`:131-135`) no variable is shadowed, so the same failure is returned.
This matches the prototype: plain pushes exit 0 and write no tracking ref, the
`--force` push uploads and exits 1 with "cannot update manifest: database is
read only" (prototype notes, measurement 2a).

## 3. Other ways to supply the remote password per push with the server running

Each was checked in v2.3.4 source. None works.

- **Userinfo in the remote URL.** The remotesapi factory dials
  `urlObj.Host` and passes `urlObj.Path`; it never reads `urlObj.User`
  (`libraries/doltcore/dbfactory/grpc.go:102-128`). `urlObj.User` is read only
  by the ssh and s3 factories (`dbfactory/ssh.go:233-234`, `dbfactory/s3.go:97`;
  `grep -rn 'urlObj.User'` over `dbfactory`, `env`, `utils/earl`,
  `remotestorage`). `net/url` keeps userinfo out of `Host`, so a
  `https://user:pass@host/db` remote would dial `host` with the same
  credential choice as before. **Refuted.**
- **A remote param.** A stored or per-call param can carry only the user name
  (`GRPCUsernameAuthParam`, `grpc.go:104-107`). The password for a named user
  has one source, the process environment (`grpc_dial_provider.go:136-139`,
  `:202-217`). **Refuted.**
- **`grpcendpoint.Config.Creds`.** The dial provider prefers explicit `Creds`
  (`grpc_dial_provider.go:131-132`), but only `dolt login` and `dolt creds
  import`/`check` set it (`cmd/dolt/commands/login.go:266-268`,
  `credcmds/import.go:165-167`, `credcmds/check.go:150-152`). The remotesapi
  factory sets `WithEnvCreds` and never `Creds` (`grpc.go:109-114`).
  **Refuted.**
- **`dEnv.UserPassConfig`.** Used when no user is named
  (`grpc_dial_provider.go:238-240`), but written only by the CLI `dolt clone
  --user` (`cmd/dolt/commands/clone.go:121`; `grep -rn UserPassConfig`).
  **Refuted.**
- **Server config.** The sql-server YAML has `password` only for the server's
  own SQL user and the MCP server
  (`libraries/doltcore/servercfg/yaml_config.go:76-80`, `:139-144`). No field
  carries a remote credential or an environment (`grep -n 'yaml:"'` filtered
  for `pass|user|cred|remote|env`). **Refuted.**
- **A system or session variable.** Of the 81 `Name:` entries in
  `libraries/doltcore/sqle/system_variables.go`, those matching
  `pass|cred|auth|user` are the three AWS credential variables and
  `dolt_author_*` (`:174-190`, `:304-318`). None feeds the remotesapi dial.
  This confirms the earlier note's §4 ("nothing in the SQL session can pass
  it"). **Refuted.**
- **The credential helper.** `remotesapi.credential_helper` in the dialing
  process's global config names an executable
  (`grpc_dial_provider.go:168-197`). It is run at request time by gRPC
  interceptors and may be re-run when its answer expires
  (`libraries/doltcore/credentialhelper/credential_helper.go:104-112`,
  `:171-205`), so it could read a file per push. But `authorization` is a
  reserved header it may not set (`credential_helper.go:43-55`, `:255-257`),
  and a sql-server remotesapi authenticates from the `authorization` header
  alone (`libraries/doltcore/remotesrv/http.go:445-461`). It confirms the
  earlier note's §1. **Refuted for a Dolt sql-server destination.**

What remains is where the dial happens, not what the client passes: the push
must be executed by a process whose own environment holds the password. With
the server running that means a CLI in local mode (section 2, second row) or
a second store the CLI owns (the prototype's relay route).

## 4. bd 1.3.0 and the environment of the server it auto-starts

**Start sites.** `doltserver.Start` is called from `bd dolt start`
(`cmd/bd/dolt.go:798`), a config-apply path (`cmd/bd/config_apply.go:448`),
`bd init` in shared mode (`cmd/bd/init.go:1440`), and auto-start through
`EnsureRunningDetailed` (`internal/doltserver/doltserver.go:1043-1107`), which
the store open calls (`internal/storage/dolt/store.go:1726`, `:1798`). All of
them spawn with `cmd.Env = ServerSpawnEnv()` (`doltserver.go:1523`), which is
the caller's `os.Environ()` minus stderr git tracing and with git hooks
disabled (`doltserver.go:1130-1132`). The proxied spawn uses the same function
(`internal/storage/dbproxy/server/doltserver.go:259`). `bd dolt start` and
`bd dolt stop` take no environment flag; the only flag registered is `stop
--force` (`cmd/bd/dolt.go:766-769`, `:823-826`, `:1803`).

**`.beads/.env` is the one hook, and it cannot override.** `loadBeadsEnvFile`
calls `gotenv.Load` (`cmd/bd/main.go:437-446`). `Load` passes
`override=false`, and `setenv` then sets a key only when `os.LookupEnv` says
it is absent (gotenv v1.6.0 `gotenv.go:41`, `:67`, `:102-108`). `OverLoad` is
the overriding variant (`gotenv.go:45-46`) and bd never calls it
(`grep -rn 'gotenv\|godotenv'` over non-test `cmd` and `internal`:
`main.go:24`, `:445`, `:470` only). So a value inherited from the caller's
shell always beats the file. bd's own comment says the same: "existing shell
env vars always take precedence" (`main.go:434-435`).

**It is loaded when `BEADS_DIR` is set.** The earlier note's §5 says the file
is "skipped when BEADS_DIR is set". That is true only of the extra
`loadEnvironment()` call (`main.go:1249-1250`). On the same path,
`prepareSelectedNoDBContext(selectedNoDBBeadsDir(cmd))` runs first
(`main.go:1246-1247`), `selectedNoDBBeadsDir` returns `beads.FindBeadsDir()`
when `BEADS_DIR` is set (`main.go:616-620`), and
`prepareSelectedCommandContext(…, true)` loads the file
(`main.go:683-690`, `:705-707`). Store-init commands load it too
(`main.go:1328`, `:1426`). **This part of the earlier note is corrected:** a
bd command loads `.beads/.env` before it can start the server, with or without
`BEADS_DIR`, but only into variables the caller left unset.

**No other bd code sets a remote credential in the process.** The non-test
`os.Setenv` calls in `cmd/bd`, `internal/doltserver`,
`internal/storage/dbproxy` and `internal/config` set `BEADS_*`, `BD_*` and
restore snapshots (`grep -rn 'os.Setenv('`). The store's
`setFederationCredentials` sets `DOLT_REMOTE_*` around one SQL call and
restores the prior values (`credentials.go:542-555`, `:563-591`); it is for the
embedded engine, and bd's comments note the external server cannot see it
(`credentials.go:664-665`).

**Auto-start can be turned off.** `BEADS_DOLT_AUTO_START` falsy in the
caller, or `dolt.auto-start: false` in config.yaml, makes
`EnsureRunningDetailed` return an error instead of spawning
(`doltserver.go:171-176`, `:1086-1102`). `bd dolt start` still starts the
server (`cmd/bd/dolt.go:798`). This is not a refresh hook, but it narrows
"whichever process starts the server" to the processes that run `bd dolt
start`.

**Verdict.** bd 1.3.0 has no hook that overrides a stale inherited
`DOLT_REMOTE_PASSWORD` for the server it starts. `.beads/.env` fills the
variable only for a caller that does not carry it. For the fallback this
means: a caller with no `DOLT_REMOTE_PASSWORD` gets the file's value into the
server, and a caller with a stale one keeps the stale one, unless that caller
drops the variable before running bd.

## 5. Dolt 2.3.4 against 2.5.0

`diff` of the two tags, per cited file:

- Byte-identical: `cmd/dolt/dolt.go`, `cmd/dolt/commands/push.go`,
  `remote.go`, `clone.go`, `sqlserver/creds.go`, `sqlserver/server.go`,
  `libraries/doltcore/env/grpc_dial_provider.go`, `env/environment.go`,
  `dbfactory/grpc.go`, `dbfactory/ssh.go`, `dbfactory/s3.go`,
  `sqle/dprocedures/dolt_push.go`, `dolt_fetch.go`,
  `credentialhelper/credential_helper.go`, `servercfg/yaml_config.go`,
  `dconfig/envvars.go`.
- `store/nbs/journal.go`: the lock library is renamed
  (`github.com/dolthub/fslock` → `github.com/dolthub/file-locks`) and
  `ChunkJournal.Open` gains a parameter. `newJournalLock`'s read-only
  fallback is unchanged.
- `libraries/doltcore/env/actions/remotes.go`: one error message at line 898.
  The shadowed `err` at `:140`/`:151` is unchanged.
- `libraries/doltcore/sqle/system_variables.go`: adds
  `dolt_multi_branch_commit` only.
- `libraries/doltcore/remotesrv/http.go`: URL-path validation only;
  `ExtractBasicAuthCreds` is unchanged.
- `libraries/doltcore/dbfactory/file.go`: one comment.

Every finding above holds on both pins. The prototype's 63 measurements per
pin agree (prototype notes, measurement 7).

## 6. Findings

1. bd's CLI push runs `dolt` in `<data dir>/<database>`, the directory the
   server serves. It asks for no write there except aligning the remote URL.
   It passes no `--user`, and it applies credentials only for the default sync
   remote.
2. With a sql-server holding the store and `sql-server.info` in a parent
   directory, every `dolt` CLI command bd runs there is a SQL call on that
   server. The server dials, and the server reads `DOLT_REMOTE_PASSWORD`. bd's
   route therefore does not carry a fresh credential past a running server.
3. The CLI process dials, and reads its own `DOLT_REMOTE_PASSWORD`, only in
   local mode: no server, or a locked store with no `sql-server.info` on the
   path up from the working directory.
4. A local-mode push over a read-only store cannot write the tracking ref.
   The plain push hides that failure through a shadowed variable; the force
   push returns it.
5. No URL form, remote param, server config field, system variable or
   credential helper lets a client hand a Dolt sql-server destination a
   password per push through the running server.
6. bd has no override hook for the auto-started server's environment.
   `.beads/.env` is loaded on every path, `BEADS_DIR` or not, and never
   replaces a variable the caller already carries.

## Open questions / gaps

- **Why the symlink route hides `sql-server.info`.** `FindAndLoadLocalCreds`
  walks up with `fs.Abs(".")` and `fs.WithWorkingDir("..")` (`creds.go:106-133`).
  How those resolve a symlinked working directory was not traced; the route
  is known to work only from the prototype's measurement.
- **Where the read-only tracking-ref write fails.** The error text "cannot
  update manifest: database is read only" was measured, not traced to its
  source line; `store/nbs/journal.go` returns `errReadOnlyManifest` at
  `:341-424`, and the link from `SetHeadToCommit` to it is inferred.
- **The plain push's exit 0 depends on a shadowed variable.** A Dolt release
  that fixes `remotes.go:140-151` would make the symlink route's plain push
  fail the way its force push does. Releases after 2.5.0 were not read.
- **A header-rewriting proxy in front of the destination** (the helper sets a
  non-reserved header, a proxy turns it into Basic auth) was not examined. It
  needs destination-side change and `remotesapi.credential_helper` in the
  server's global config; whether a running server picks up a changed global
  config was not traced.
- **`dolt fsck --quiet` beside a running server.** Whether bd's pre-push fsck
  also binds to the server or reads the locked store directly was not traced.
- **bd releases after 1.3.0** were not read for a server-environment hook or a
  `--user` on the CLI push.
- **Not run end to end here.** Sections 1, 3 and 4 are from source. The only
  executions are the `ls` in section 1 and the prototype's measurements.
