# Whether a Dolt remotesapi server can deny one user force pushes and branch deletes

Status: Research (input to the Spec of mc-cnt48, mc-cnt48)
Date: 2026-12-09
Bead: mc-cnt48.4

## Purpose

The backup remote is the Work log's tamper anchor and keeps all history. `mugicrew
backup push --force` will refuse a destination that already has `main`. This doc asks
whether the Dolt sql-server that serves remotesapi (as the Workspace's backup host does)
can also refuse, on the server, a force push, branch delete or reset of `main` by the
backup user, while still accepting its fast-forwards. If it can, the question is from
which version and by what means (grants, `branch_control`, server config).

**Answer: no Dolt version up to v2.8.2 can do this.** The remotesapi write path is
authorized by one global privilege (`SUPER`), not per database or per branch. The
server receives a push as a compare-and-swap of the whole store root, with no ref or
ancestry information, so it has nothing to check fast-forward against. The
fast-forward check, the force mode and the branch-delete workspace check all run in
the pushing client. `branch_control` covers only the SQL layer and is never consulted
on this path. Commit hooks run after the swap and can't veto it. The only server
switch is all-or-nothing `remotesapi.read_only`.

Sources: Dolt's Git repository, `https://github.com/dolthub/dolt`, read at tag
`v2.8.2` (commit `3f72a7627a211f95c558bfd55b69903f86e92a20`, the newest tag when this
was written). It was compared with `v2.3.4`, the local client
(`dolt version` → `dolt version 2.3.4`). Paths below are relative to that repo.

## 1. Remotesapi authorization is one global privilege per RPC

- Each remotesapi RPC is either "super user" or "clone admin". The write RPCs
  `AddTableFiles`, `Commit` and `GetUploadLocations` need super user, and any RPC not
  listed is rejected as unknown (`go/libraries/doltcore/remotesrv/interceptors.go:38-53`,
  `:105-115`).
- The interface comment says so directly: "our resource policy is binary currently,
  a user either is a SuperUser (form Commit) or they have a CLONE_ADMIN grant for read
  operations" (`interceptors.go:61-65`).
- sql-server's implementation checks `PrivilegeType_Super` for writes and the dynamic
  `CLONE_ADMIN` privilege for reads, against the user and source address from HTTP
  basic auth (`go/cmd/dolt/commands/sqlserver/server.go:1143-1198`). No branch,
  ref or operation type reaches this check: its only input is `superUserRequired`
  (`server.go:1176`).
- This is why install.md's seed grants `SUPER ON *.*` to the backup user
  (`apps/mugicrew/docs/install.md:340-346`). Without it, that user can't push at all.

## 2. A push reaches the server as a whole-root swap with no refs

- The `CommitRequest` message has only `repo_id`, `current` and `last` root hashes,
  `chunk_table_info`, `client_repo_format` and `repo_path`. It carries no ref name,
  no update mode and no force flag (`proto/dolt/services/remotesapi/v1alpha1/chunkstore.proto:345-352`).
- The server's `Commit` handler adds the uploaded table files to the manifest, then
  calls `cs.Commit(ctx, currHash, lastHash)` (`go/libraries/doltcore/remotesrv/grpc.go:655-703`).
  That call is the store's optimistic root swap (`go/store/nbs/store.go:1659-1665`).
  The only content check is the dangling-reference check (`nbs.refCheck`, `store.go:1664`;
  failure maps to `FailedPrecondition`, `grpc.go:678-680,695-697`).
- The client builds the new root itself. It reads the current root, loads the
  datasets (refs) map, edits it locally, writes the new root and tries the swap
  (`go/store/datas/database_common.go:768-809`). A branch delete takes the same route
  (`database_common.go:764-766`). On a remotesapi destination, the swap is the
  `DoltChunkStore.Commit` RPC (`go/libraries/doltcore/remotestorage/chunk_store.go:835`,
  request built at `:866-870`).

## 3. Fast-forward, force and delete checks are client-side only

- `actions.Push` checks ancestry only when `mode == ref.FastForwardOnly` and returns
  `ErrCantFF` itself (`go/libraries/doltcore/env/actions/remotes.go:107-118`).
  `ref.ForceUpdate` calls `destDB.SetHeadAndWorkingSetToCommit` with no ancestry check
  (`remotes.go:129-134`). Both run in the pushing process against a `DoltDB` whose
  store is the remote.
- A remote branch delete calls `remoteDB.DeleteBranchWithWorkspaceCheck`. The
  workspace check is skipped when `force` is set (`remotes.go:385-397`).
- sql-server's remotesapi tells clients to use
  `PUSH_CONCURRENCY_CONTROL_ASSERT_WORKING_SET` (`server.go:803`). The client enforces
  that too (`remotestorage/chunk_store.go:805`).
- So a credential holder can rewrite or delete `main` by any client that sends a
  `Commit` with a valid `last`: `dolt push --force`, `dolt push origin :main`, or a
  hand-built root. The server can't tell these apart from a fast-forward (§2).

## 4. `branch_control` never sees remotesapi writes

- Every `branch_control.CheckAccess`, `CheckAccessForBranch` and `CanDeleteBranch`
  call is in the SQL layer: `sqle/dsess/branch_control.go`, `sqle/dtables/*`,
  `sqle/dprocedures/*` (for example `dprocedures/dolt_push.go:61` and
  `dprocedures/dolt_branch.go:134`). Command: `grep -rn
  'branch_control\.\(CheckAccess\|CanCreateBranch\|CanDeleteBranch\)' --include=*.go go/`.
- `branch_control` appears nowhere in `go/libraries/doltcore/remotesrv/`, in
  `go/libraries/doltcore/sqle/remotesrv.go` or in `go/store/nbs/`. In
  `cmd/dolt/commands/sqlserver/` it appears only for the `branch_control_file` path
  option (`sqlserver.go:110,215`).
- The remotesapi store wrapper `hooksFiringRemoteSrvStore.Commit` runs the inner
  swap first. It then fires the DoltDB's commit hooks for every changed or deleted
  ref and discards their errors (`go/libraries/doltcore/sqle/remotesrv.go:95-151`,
  `_ = executeHooks(...)` at `:136,146`). A hook observes a force push or delete
  after it has happened and can't refuse it.

## 5. The only server switch is read-only for everyone

- `remotesapi.read_only` (or a read-only sql-server) wraps the store in
  `ReadOnlyChunkStore`, which refuses `GetUploadLocations`, `AddTableFiles` and
  `Commit` for every user (`server.go:789-800`; `remotesrv/server.go:147-148`;
  `remotesrv/grpc.go:924-938`). That blocks fast-forwards too, so the backup can't
  use it.
- No other remotesapi option controls writes: the `ServerArgs` fields that
  sql-server sets are at `server.go:798-806`.

## 6. Version range

- Between `v2.3.4` and `v2.8.2`, `interceptors.go` and `sqle/remotesrv.go` are
  unchanged (`git diff --stat v2.3.4 v2.8.2` on those paths lists neither). The
  `grpc.go` change only resolves symlinks in the store path (`grpc.go:158-170`). The
  proto change only adds `idempotency_level` options, and `CommitRequest` is the same.
  `ApiAuthorize` is the same in `v2.3.4` (`git show v2.3.4:go/cmd/dolt/commands/sqlserver/server.go`,
  lines 1131-1143).
- The per-RPC SUPER/CLONE_ADMIN table dates from commit `cdda72869` (2023-12-14,
  "List all RPC methods and their perms"), found with
  `git log -S'SUPER_USER_RPC_METHODS'`. No later tag up to `v2.8.2` adds a branch or
  ref dimension.

## 7. What this leaves for mugicrew

- Server-side denial is not available, so the guard stays client-side: `mugicrew
  backup push --force` refuses a destination that has `main` (settled at charting).
  It protects against mugicrew's own mistakes, not against someone who holds the
  backup credential.
- An admin-created ref on the destination (a tag or branch pinned to an earlier
  `main`) survives a well-behaved client's force push of `main`. The client edits only
  its target ref in the datasets map it read (`database_common.go:768-809`, §2), so
  the old history stays reachable. A hostile holder of the SUPER credential can send
  a root without that ref (§2, §3), so this is a recovery aid, not a denial.
- For a real tamper anchor, the server-side copy has to be one the backup credential
  can't write: for example, a second database or host that the admin side pulls into.
  Dolt has no per-user write restriction on remotesapi to rely on.

## Open questions / gaps

- **Server version not measured.** The Dolt version running on
  the Workspace's backup host wasn't read. The finding holds for every tag from
  `v2.3.4` through `v2.8.2` and probably back to `cdda72869` (§6), but a server
  outside that range should be checked.
- **Not exercised live.** This doc is from reading source. A measurement would
  confirm it: as the SUPER backup user, against a scratch database on a remotesapi
  sql-server, `dolt push --force` a diverged `main` and `dolt push <remote> :main`,
  and see whether either is accepted. Repeat with a `branch_control` row that denies
  that user on `main`. The source predicts both are accepted.
- **Retention after a forced rewrite.** This wasn't checked: whether chunks orphaned
  by a forced root swap stay recoverable on the server until a `dolt_gc`, and
  whether sql-server's automatic GC (if enabled) collects them. That decides how much
  the admin has to work with after a rewrite.
- **Dolt's published docs weren't consulted.** The source was taken as the owning
  authority. A future version could add ref-aware remotesapi authorization. Recheck
  `interceptors.go` `ApiAuthorize` on upgrade.
