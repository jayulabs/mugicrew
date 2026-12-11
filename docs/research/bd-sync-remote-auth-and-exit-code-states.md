# bd sync against a credentialed remotesapi: who it authenticates as, and what each exit code leaves

Status: Research (input to the Spec, mc-wuaek.2)
Date: 2026-11-29
Bead: mc-wuaek.2.2

## Purpose

The Chart "A Bead Graph cloned and synced between Devices through a named Dolt
remote, with a Device stamp that refuses claims on containers whose branch another
Device cut" settled that `mugicrew sync` wraps `bd sync --remote sync` only if bd
authenticates to a password-protected remotesapi as a named user and runs beside a
live loop; otherwise mugicrew runs its own `DOLT_PULL` and `DOLT_PUSH`. This doc
answers the authentication half from source, and records what bd's source says each
`bd sync` exit code leaves in the database.

**Answer: do not wrap `bd sync`. Run our own pull and push with `--user`.** At the
pinned versions `bd sync --remote sync`, `bd dolt pull --remote sync` and
`bd dolt push --remote sync` never pass a remote user to Dolt, on any route, so
against a credentialed remotesapi they authenticate as `root` with an empty
password (§2, §3). The price of not wrapping is in §7: bd's pull carries a
field-level auto-merge and an `is_blocked` repair that a bare `DOLT_PULL` lacks.

Sources. bd is the source tree of the pinned package, `rev refs/tags/v1.3.0`
(`nix derivation show` of the `beads-1.3.0` source derivation; `bd version` prints
`bd version 1.3.0 (dev)`). Dolt is `rev refs/tags/v2.3.4` (`dolt version` prints
`dolt version 2.3.4`). bd paths below are relative to the bd repo root, Dolt paths
to the Dolt repo's `go/` directory. Nothing here was run against a remote: every
claim is read from source, and the scratch-clone prototype on this Chart is where
they get exercised.

## 1. What `bd sync --remote <name>` calls

- `bd sync` runs `runSyncLoop` with four store operations. With `--remote` set,
  pull is `st.PullRemote(ctx, remote)` and push is `st.PushRemote(ctx, remote,
  false)`; without it, `st.Pull` and `st.Push` (bd `cmd/bd/sync.go:808-842`).
- `bd dolt pull --remote` and `bd dolt push --remote` call the same two methods
  (bd `cmd/bd/dolt.go:671`, `cmd/bd/dolt.go:559`). Everything in §2 and §3
  therefore holds for all three verbs.
- `PullRemote` and `PushRemote` go to `pullFromRemote` and `pushToRemote`, the same
  internals the default-remote calls use (bd `internal/storage/dolt/store.go:4105-4107`,
  `4202-4204`).
- `bd sync` refuses proxied-server mode outright (bd `cmd/bd/sync.go:733-735`).

## 2. bd passes no remote user for a remote that is not the default

- The store's default remote name is `origin`. Nothing sets `cfg.Remote` except the
  default (bd `internal/storage/dolt/store.go:1460-1462`; a search of the tree for
  an assignment or struct field `Remote:` finds only `federation.remote` in
  `internal/config/config.go:1076`, a different struct).
- The store reads `DOLT_REMOTE_USER` and `DOLT_REMOTE_PASSWORD` from bd's own
  environment into `remoteUser` and `remotePassword` (bd `store.go:1550-1556`).
- Credentials apply only to the default remote: `credentialsForRemote` returns nil
  when `remote != s.remote`, "to avoid sending the wrong credentials to the wrong
  host" (bd `store.go:3870-3878`). `PullRemote`'s and `PushRemote`'s doc comments
  say the same (bd `store.go:4101-4104`, `4198-4201`).
- The only `--user` calls bd makes, `CALL DOLT_PULL('--user', ?, ?, ?)` and
  `CALL DOLT_PUSH('--user', ?, ?, ?)`, are guarded by
  `s.remoteUser != "" && remote == s.remote` (bd `store.go:4517-4520`, `4158-4165`).
  A remote named `sync` never satisfies it.
- The CLI routes pass no user either. `doltCLIPull` runs `dolt pull <remote>
  <branch>` and `doltCLIPush` runs `dolt push [--force] <remote> <branch>`, with no
  `--user` argument (bd `store.go:4047-4052`, `4077`). Credentials reach the
  subprocess only as the env vars `DOLT_REMOTE_USER` and `DOLT_REMOTE_PASSWORD`
  (bd `internal/storage/dolt/credentials.go:450-469`), and Dolt never reads
  `DOLT_REMOTE_USER` (§3).
- So the same holds for a default remote on a layout with a CLI database directory:
  with credentials set, the credential CLI route fires before the `--user` SQL
  branch is reached (bd `store.go:4502-4506`, `credentials.go:681-704`), and it
  passes no user. Naming the sync remote `origin` would not fix this, and would
  also make `bd dolt remote add` write `sync.remote` (§6).
- The post-pull check `verifyPullLanded` refreshes the tracking ref with
  `CALL DOLT_FETCH(?, ?)`, also without a user; a failure is logged as a warning and
  the check fails open (bd `store.go:4381-4383`, `4461-4470`).

ADR 0367 (a-bead-graph-backs-up-off-machine-by-dolt-push…), Considered Options,
found `bd backup sync` "plain, … authenticates as root". The same holds for
`bd sync`, `bd dolt pull` and `bd dolt push`.

## 3. Dolt: `--user` on pull, fetch and push, and where the password is read

- `DOLT_PULL`, `DOLT_FETCH` and `DOLT_PUSH` all accept `--user`
  (Dolt `cmd/dolt/cli/arg_parser_helpers.go:128-130`, `221`, `249`).
- Each procedure, when `--user` is present, sets the remote param
  `__DOLT__grpc_username` (Dolt `libraries/doltcore/sqle/dprocedures/dolt_pull.go:145-149`,
  `dolt_fetch.go:78-82`, `dolt_push.go:87-92`; the param name is at
  `libraries/doltcore/dbfactory/grpc.go:35`).
- That param becomes `UserIdForOsEnvAuth` (Dolt `dbfactory/grpc.go:103-114`), and
  the dialer then builds basic-auth credentials from that user and
  `os.LookupEnv("DOLT_REMOTE_PASSWORD")`, failing with "must set
  DOLT_REMOTE_PASSWORD environment variable to use --user param" when it is unset
  (Dolt `libraries/doltcore/env/grpc_dial_provider.go:133-140`, `201-217`). The
  lookup runs in the process executing the procedure, so for a `CALL` it is the
  sql-server's environment. Pull and fetch therefore authenticate exactly as the
  backup's push does.
- Dolt has no `DOLT_REMOTE_USER`. A search of the Dolt tree finds
  `DOLT_REMOTE_PASSWORD` only (Dolt `libraries/doltcore/dconfig/envvars.go:23`) and
  no occurrence of `DOLT_REMOTE_USER`.
- Without `--user`, the dialer uses stored `dolt login` credentials if any, else
  sends none (Dolt `env/grpc_dial_provider.go:141-149`, `231-254`).
- The remotesapi server treats a request with no authorization header as "root with
  an empty password", then validates that pair against the SQL users (Dolt
  `libraries/doltcore/remotesrv/http.go:445-457`,
  `cmd/dolt/commands/sqlserver/server.go:1098-1118`). On a host whose `root` has a
  password or does not exist, this fails authentication.

## 4. The pull routes, and which one server mode takes

`pullTransportReporting` tries routes in this order (bd `store.go:4486-4537`); the
push side mirrors it (bd `store.go:4124-4183`).

| # | Route | Fires when | Mechanism |
|---|-------|-----------|-----------|
| 1 | git-protocol CLI | remote URL is ssh, `git+https://`, `git+http://`, `git+file://` or `git://` (bd `internal/storage/doltutil/remotes.go:74-80`) | `dolt pull` subprocess, then `finishCLIPull` |
| 2 | credential CLI | creds non-nil (default remote only), server mode, CLI database dir exists (bd `credentials.go:681-704`) | same |
| 3 | cloud-auth CLI | server mode, CLI database dir exists, and bd's environment holds any variable with the prefix mapped to the URL scheme; for `https://` and `http://` that prefix is `DOLT_REMOTE_` (bd `credentials.go:737-746`, `805-841`) | same |
| 4 | SQL with `--user` | `remoteUser` set and remote is the default (bd `store.go:4517-4527`) | `CALL DOLT_PULL('--user', …)` in a transaction, then `settleMergeInTx` |
| 5 | SQL plain | otherwise (bd `store.go:4528-4536`) | `CALL DOLT_PULL(?, ?)` in a transaction, then `settleMergeInTx` |

For this Workspace's graph and a remote `sync` with an `https://` URL:

- The store is always in server mode (bd `store.go:1980`), and the CLI database
  directory exists: `ls -a $BEADS_DIR/dolt/<database>` lists `.dolt`, which is what
  `hasCLIDatabase` tests (bd `store.go:3741-3748`).
- The devShell exports both credential variables into bd's environment
  (`env | grep '^DOLT_'` prints `DOLT_REMOTE_PASSWORD=…` and
  `DOLT_REMOTE_USER=<backup-user>`), so **route 3, cloud-auth CLI, fires**.
- If mugicrew ran bd with every `DOLT_REMOTE_*` variable removed from its
  environment, route 5 would fire instead. Neither passes a user.

What the CLI route does beside a live sql-server, from Dolt's source:

- `dolt pull` run in a directory whose database is held read-only looks for a
  running server by walking up parent directories for `.dolt/sql-server.info`
  (Dolt `cmd/dolt/dolt.go:738-796`, `cmd/dolt/commands/sqlserver/creds.go:105-136`);
  `ls $BEADS_DIR/dolt/.dolt` lists `sql-server.info`. It then sends
  `call dolt_pull(…)` to that server, adding `'--user'` only if it was given one
  (Dolt `cmd/dolt/commands/pull.go:300-342`). So the subprocess's own
  `DOLT_REMOTE_PASSWORD` is not what the transfer reads; the server's is.
- Before the call it sets `@@dolt_force_transaction_commit = 1` and
  `@@dolt_allow_commit_conflicts = 1` (Dolt `cmd/dolt/commands/pull.go:149-155`),
  which is why this route leaves conflicts in the working set.
- The CLI push route first runs `dolt fsck --quiet` in the database directory
  (bd `store.go:3897-3919`, `4043-4046`).

## 5. What each `bd sync` exit code leaves

The loop is: pre-flight conflict check, then per attempt pull, conflict check,
`RecomputeAllBlocked`, push (bd `cmd/bd/sync.go:239-414`). Default attempts: 3
(bd `cmd/bd/sync.go:50`). Every pull first commits whatever is dirty in the working
set as "auto-commit before pull" (bd `store.go:4228-4235`); on a shared sql-server
that includes other writers' already SQL-committed rows, committed under this
sync's author (bd `cmd/bd/sync.go:339-347`). That commit survives every exit code
below except a pre-flight halt.

| Exit | `--json` status | Merge | Pushed | Left behind |
|------|-----------------|-------|--------|-------------|
| 0 | `ok` (also `disabled`, `no-remote`) | merged and committed | yes; `push_skipped` under `no-push: true` | `rows_corrected`, `attempts` (bd `sync.go:391-395`, `852-855`) |
| 1 | none: an error object from `jsonStdoutError`, not a `syncOutcome` (bd `cmd/bd/errors.go:115-131`, `sync.go:873`) | depends on the failing step | no | see below |
| 2 | `conflict` | aborted or live, by route | no | `conflicts` (table names), `conflicts_live`, `conflicts_preexisting`, `pulled`, `last_recompute_error`, `discarded_pull_error` (bd `sync.go:73-104`) |
| 3 | `retries-exhausted` | merged locally if any attempt's pull succeeded | no | `last_push_error` or `last_recompute_error`, `transients`, `dirty_graph_fingerprint`; `.beads/sync-state.json` when the dirty graph blocked it (bd `sync.go:411-413`, `1144`, `1214-1231`) |
| 4 | `dirty-stuck` | merged locally | no | `constraint_violations`, or `dirty_graph_stuck_ticks` at 3 or more (bd `sync.go:367-372`, `1138`, `1162-1179`) |

Exit 1 by failing step (bd `sync.go:249-252`, `318`, `321`, `328`, `398`):

- Conflict check fails: nothing done.
- Pull fails (transport, **authentication**, divergence): the auto-commit before
  pull has already run; on the SQL routes the pull transaction is rolled back
  (bd `store.go:4724-4728`). An unauthenticated pull lands here.
- Recompute fails for a reason other than a dirty graph: the pull's merge is
  committed locally and not pushed.
- Push fails for a reason that is not a push race: merge and repair are committed
  locally and not pushed.

Exit 2, the two halted states (the help's "depends on the pull route"):

- **SQL routes (4, 5): aborted.** `settleMergeInTx` reads the conflict rows, rolls
  the transaction back, and returns them inside a `MergeConflictsError`
  (bd `store.go:4692-4703`). `conflicts_live` is false and `bd conflicts list`
  shows nothing; the same conflict recurs on every run
  (bd `cmd/bd/sync.go:985-993`).
- **CLI routes (1, 2, 3): live.** `finishCLIPull` leaves conflicts it cannot
  auto-resolve in the working set (bd `store.go:4952-4956`). `conflicts_live` is
  true, and every later run halts in pre-flight with `conflicts_preexisting`
  because Dolt refuses to merge over them (bd `cmd/bd/sync.go:246-261`,
  `977-984`). **This is the state this Workspace would get**, since route 3 fires.
- `pulled: true` on a conflict means an earlier attempt in the same run merged and
  repaired, lost a push race, and the retry conflicted; that earlier merge stays
  local and unpublished (bd `cmd/bd/sync.go:384-387`, `998-1003`).

Exit 3 causes: a push race, a dirty working set blocking the `is_blocked` repair,
or a pull that landed behind a fast-forwardable remote tip (bd `sync.go:62-67`,
`311-317`, `373-374`, `404-408`).

## 6. Does `bd sync --remote` write `sync.remote` or adopt git origin

No.

- Git-origin adoption runs only `if remote == ""` (bd `cmd/bd/sync.go:789-801`);
  the help states "Passing --remote never adopts anything" (bd `sync.go:696-699`).
- The exit-0 `no-remote` path is also default-remote only (bd `sync.go:861`).
- `bd dolt remote add <name> <url>` writes `sync.remote` to `config.yaml`, and
  commits it to git, only when `name == "origin"` (bd `cmd/bd/dolt.go:1646-1653`).
  Adding a remote named `sync` writes neither. ADR 0300
  (bead-graph-data-never-goes-to-a-project-remote) is not disturbed by a remote
  named `sync`.
- The CLI routes do write one thing outside the SQL database: they materialize the
  remote into the CLI directory's Dolt config when its URL is missing or differs
  (bd `store.go:3753-3771`, `internal/storage/doltutil/remotes.go:205-236`).

## 7. Conflict classes the pull auto-settles, and the claim case

`TryAutoResolveMergeConflicts` settles all conflicts or none: any table it cannot
settle makes it resolve nothing (bd
`internal/storage/versioncontrolops/mergesettle.go:457-519`). Both pull routes use
it (bd `store.go:4683`, `4998`).

- `metadata`: always, with "theirs" (bd `mergesettle.go:370-371`, `464-465`).
- `dependencies`: only when the two sides differ in audit columns alone
  (bd `mergesettle.go:373-380`, `466-474`).
- `schema_migrations` (NULL versus recorded hash) and `config` (`kv.memory.*` keys
  only) (bd `mergesettle.go:382-397`, `475-492`).
- `labels`, `comments`, `events`: union, when both sides hold identical rows
  (bd `internal/storage/versioncontrolops/automerge.go:48-63`).
- `issues`: a field-level three-way merge (bd `automerge.go:26-46`,
  `mergeIssuesConflictRow` at `333-505`). A cell one side changed keeps that side's
  value. A cell both changed differently is last-write-wins by `updated_at`.
  `status`, `closed_at`, `close_reason` and `closed_by_session` move as one group
  (bd `automerge.go:269-277`). A contested `notes` or `metadata` declines to the
  operator (bd `automerge.go:279-289`), as do add/add, delete/modify, and equal or
  unparseable timestamps (bd `automerge.go:334-339`, `363`, `441-443`).
- Any other table declines (bd `mergesettle.go:516-518`).

Why this matters when not wrapping: bd stamps `issues.updated_at` on every
mutation, so two Devices editing the same issue between syncs always conflict on
that cell, even when their edits are otherwise disjoint (bd `automerge.go:15-24`).
A bare `CALL DOLT_PULL` has none of this settling.

**Last-write-wins can drop a claim silently.** `assignee` is an ordinary scalar
column: it is neither in the close group nor in the declined set
(bd `automerge.go:277`, `286-289`). If two Devices each claim the same bead between
syncs, both set `status` to the same value (the cell agrees) and `assignee` to
different values, so `assignee` is settled by `updated_at` and the earlier claim is
overwritten. The pull succeeds, `bd sync` exits 0, and the only trace is a stderr
line, "Notice: auto-merged issue … settled last-write-wins (the older side's edit
was superseded)" (bd `automerge.go:573-581`). Nothing in `--json` carries it. A
contested `status` (one Device closes, the other claims) is settled the same way,
as a group. This is the exposure the Device stamp and the one-loop-at-a-time limit
exist to bound in this phase.

## 8. Wrap `bd sync`, or run our own pull and push

Run our own, as `mugicrew backup push` already does for the push
(`apps/mugicrew/backup/backup.go:62-75` builds `CALL DOLT_PUSH('--user', …)` from
`DOLT_REMOTE_USER`, `apps/mugicrew/backup/sync.go:34-38`, `65`).

- `CALL DOLT_PULL('--user', <user>, 'sync', 'main')` and
  `CALL DOLT_FETCH('--user', <user>, 'sync', 'main')` authenticate the same way the
  push does, from the sql-server's `DOLT_REMOTE_PASSWORD` (§3). One credential file
  and one Dolt user can serve both remotes, as the Survey proposed.
- `bd sync --remote sync` cannot: it sends no user on either route this Workspace
  can reach (§2, §4).

What our own pull must then supply, because `bd sync` would have:

- The conflict settling of §7, or an explicit decision to halt on every
  same-issue edit from two Devices.
- The `is_blocked` repair after a merge. bd exposes it as `bd recompute-blocked`
  (bd `cmd/bd/recompute_blocked.go:12`, `store.go:4777-4792`), which refuses to run
  over a dirty graph.
- The aborted-versus-live choice on a conflict. A `CALL DOLT_PULL` inside a
  transaction that is rolled back gives the aborted state; bd's SQL route shows the
  session variables it needs (bd `store.go:4620-4634`).

## Open questions / gaps

- Whether a hand-set `__DOLT__grpc_username` param on the `sync` remote would make
  bd's userless calls authenticate, and so let `bd sync` be wrapped after all. Dolt
  reads a remote's persisted params on every open (Dolt
  `libraries/doltcore/env/remotes.go:79-84`, `105-121`) and bd re-adds a CLI remote
  only when its URL differs (bd `doltutil/remotes.go:217-226`), but no source read
  here shows which copy of the remote the server uses, or whether any bd verb
  rewrites the param. ADR 0367 (a-bead-graph-backs-up-off-machine-by-dolt-push…)
  rejected the same trick for backups because `bd backup init` wipes it.
- Not run: no pull or push was made against a credentialed remotesapi. That
  route 3 fires for this graph, and that the `dolt pull` subprocess attaches to the
  live server rather than failing on the database lock, are read from source and
  from the directory listing only.
- Whether a live loop's writes leave the working set dirty long enough to drive
  `bd sync` to exit 3 or 4, and how often. The source says a dirty graph blocks the
  repair (bd `cmd/bd/sync.go:499-517`); only the prototype can measure it.
- Whether mugicrew's claim writes always move `issues.updated_at` far enough apart
  for last-write-wins to pick a winner. Equal timestamps decline to the operator
  (bd `automerge.go:363`).
- bd's SQL pull route merges into the connection's default branch, not the store's
  branch; bd's own comment marks it unfixed (bd `store.go:4589-4609`). Harmless
  while the graph's only branch is `main`, unverified otherwise.
- What a pull does to the tables bd lists in `dolt_ignore` was not examined; the
  seeding research on this Chart owns that.
