# What Dolt 2.3.4 and 2.8.0 offer to bound a store's history without changing main's hashes

Status: Research (input to the prototype "A store bounded to a window keeps syncing, backing up to a full-history remote, restoring and reading its Graph id", mc-cnt48)
Date: 2026-12-10
Bead: mc-cnt48.2

## Purpose

The Chart "The Bead Graph's Dolt history stays bounded on each Device, in the
backup relay and on the backup remote, without losing the Work log's tamper
evidence" forbids rewriting main. This doc asks which Dolt mechanisms can still
limit how much history a store holds, on the pinned Dolt 2.3.4 and on the
current 2.8.0. For each candidate (shallow clone by depth; fetch, pull, merge
and push from a shallow store; making a full store shallow in place; `dolt_gc`
and `--full`; the archive storage format) it gives what the mechanism does, the
earliest version that has it, and its known limits. It also lists what no
source settles, which the prototype has to measure.

Sources, all primary:

- **Dolt source** at tags `v2.3.4` and `v2.8.0`, fetched with
  `git clone --depth 1 --branch <tag> https://github.com/dolthub/dolt.git`.
  Paths are cited from the repo root as `go/...:line`. A line cited without a
  version is from v2.3.4, and the file is unchanged in that region at v2.8.0
  unless the doc says otherwise.
- **Dolt release notes**: every release body, from
  `gh api --paginate repos/dolthub/dolt/releases`, 667 releases from v0.9.7 to
  past v2.8.0, cited as "release notes vX.Y.Z, PR #N".
- **The pinned binary**: `dolt version` prints `dolt version 2.3.4` from
  `/nix/store/60r5ccfk…-dolt-2.3.4/bin/dolt`, the devShell's dolt
  (`flake.nix:213-215`).

## 1. Shallow clone by depth (CLI and DOLT_CLONE)

**What it does.**

- `dolt clone --depth N` is documented as "Clone a single branch and limit
  history to the given commit depth" (`go/cmd/dolt/cli/arg_parser_helpers.go:154`,
  the same at v2.8.0).
- The CLI reads the flag and passes it to `actions.CloneRemote`
  (`go/cmd/dolt/commands/clone.go:163-172`).
- `CALL DOLT_CLONE(... '--depth', N)` reads the same flag and calls
  `CloneDatabaseFromRemote` with it
  (`go/libraries/doltcore/sqle/dprocedures/dolt_clone.go:74-79`). This file is
  identical at v2.8.0.

`CloneRemote` takes one of two paths: a depth of 0 or less runs `fullClone`, and
a positive depth runs `shallowCloneDataPull`
(`go/libraries/doltcore/env/actions/clone.go:256-259`). The shallow path works
as follows:

- It fetches one refspec, the chosen branch, through `ShallowFetchRefSpec`
  (`clone.go:394-410`). That branch is the only local branch the clone gets.
- It walks the source's commit graph `depth` levels down from the branch head
  and collects the parents at the cut into a skip list
  (`go/libraries/doltcore/env/actions/remotes.go:631-650`).
- It writes the skipped commit hashes as **ghost commits**
  (`remotes.go:661-665`, `PersistGhostCommits`). That ends in
  `GhostBlockStore.PersistGhostHashes`, which writes them to
  `.dolt/noms/ghostObjects.txt` (`go/store/nbs/ghost_store.go:44-45,106-128`).
- It then pulls only the chunks of the kept commits (`remotes.go:668`).
- A shallow clone pulls no tags: there is a TODO saying so (`remotes.go:734-745`).

**Hashes are preserved.** The clone copies the source's commit chunks by
address (`PullChunks`) and sets the local branch to the source's head hash
(`clone.go:412-429`). Nothing is re-hashed. The parents of the oldest kept
commits are recorded as ghosts, not rewritten.

**Earliest version.** The `--depth` flag for `dolt_clone` and the CLI came in
release notes v1.34.1, PR #7486 ("Shallow Clone"). The PR text calls it
"possibly an MVP" with "7 problems to address" marked "NM4". Release notes
v1.35.1 close issue #3403, "Support Shallow Clone". Both pins have it.

**Known limits, from source and release notes.**

- Only one branch, and no tags (`arg_parser_helpers.go:154`; `remotes.go:734-745`).
- The local root commit is a ghost. History walks stop at the boundary: v2.1.10,
  PR #11234 made `dolt_log` skip ghost commits "so it stops at the shallow
  boundary". It also made the row count inexact on shallow clones, through
  `DoltDB.IsShallow()` (`go/libraries/doltcore/doltdb/doltdb.go:2649-2658`;
  `go/libraries/doltcore/sqle/dtables/log_table.go:184`).
- Asking for a commit past the boundary fails with
  `ErrGhostCommitEncountered`: "Commit not found. You are using a shallow clone
  which does not contain the requested commit. Please do a full clone."
  (`go/libraries/doltcore/doltdb/commit.go:35`).
- Diffing the boundary commit against its missing parent is only defined after
  2.8.0: release notes v2.8.1 say such commits are now "diffed once against an
  empty table with `from_commit` … `NULL`".
- GC on a shallow clone panicked before v1.42.3, PR #8144.

## 2. Fetch and pull into a shallow store

**What it does.** `dolt fetch` has no `--depth`, `--deepen` or `--unshallow`
option. Its parser accepts only `--user`, `--prune` and `--silent`
(`arg_parser_helpers.go:219-225`, the same at v2.8.0). `dolt pull` has no depth
option either (`arg_parser_helpers.go:238-254`). In the whole tree, `DepthFlag`
is read only by `clone.go:163` and `dolt_clone.go:74`, at both versions.

A normal fetch calls the shared fetch routine with `depth = -1`
(`remotes.go:562`, `FetchRefSpecs`), so `shallowClone` is false and no skip
list is built (`remotes.go:631-634`). It pulls from the new remote heads, and
the puller asks the sink which addresses it already has (`HasManyer:
p.sinkDBCS`, `go/store/datas/pull/puller.go:369-373`; the sanity check at
`puller.go:86-92`). A shallow store's generational `Has`/`HasMany` also consults
the ghost store (`go/store/nbs/generational_chunk_store.go:214-215,237-241`),
which answers yes for every recorded ghost (`ghost_store.go:131-136,145-157`).

**Consequence.** Fetching new commits whose ancestry passes through kept or
ghost commits transfers only the new chunks, so a shallow store keeps syncing.
The boundary is fixed at clone time and history accrues above it from then on.
No fetch, pull or other verb moves the boundary up later, and
`PersistGhostHashes` runs only from the clone path (`remotes.go:661-665`, the
only caller of `PersistGhostCommits`). A window that stays bounded therefore
means re-cloning periodically. Fetching does not keep it bounded.

**Merge after pull.** A fast-forward pull only needs the ancestry check between
two kept commits (`remotes.go:704-718`, `CanFastForward`). A true merge needs a
merge base:

- **v2.3.4.** `merge.MergeBase` returns `ErrGhostCommitEncountered` when the
  ancestor it finds is a ghost
  (`go/libraries/doltcore/merge/merge_base.go:25-35`).
- **v2.5.0.** The release notes say "Behavior of merge-base with shallow clones
  (ghost commits) was incomplete, and errored in situations it should not
  have", and point to issue #12050.
- **v2.8.0.** A new `commitgraph` package returns a `GhostCommitError` only
  when the walk reaches a ghost whose unknown parents "could change the
  result". A ghost below a merge base already found is not an error
  (`go/libraries/doltcore/commitgraph/merge_bases.go:25-31,61-62,148-150`, new
  in 2.8.0).

So merges that stay above the boundary work on both versions, and v2.8.0
tolerates more boundary shapes than v2.3.4.

## 3. Push from a shallow store, to a full-history remote and to a shallow one

**What it does.** Push runs `destDB.PullChunks(srcDB → destDB)` from the pushed
head (`remotes.go:121`). The puller fetches only the addresses the destination
reports absent (§2). If a needed chunk on the source side is a ghost, the
puller fails with `ErrGhostChunkRequested` (`puller.go:431-433`). Push maps
that error to `ErrShallowPushImpossible`, "shallow repository missing chunks to
complete push" (`remotes.go:47,122-124`; v2.8.0 `remotes.go:47,122-123`).

**To a full-history remote.** The remote already holds every commit at and
below the boundary, so its `HasMany` reports them present and the walk never
asks the shallow source for a ghost. The push needs only the new commits and
succeeds. Release notes v1.42.5, PR #8162 say "Push from a shallow clone is
possible, but we should message better when it's not possible". That PR added
the custom error above.

**To an empty or behind remote.** Any commit the destination lacks that is a
ghost locally makes the push fail with `ErrShallowPushImpossible`. A fresh
backup destination cannot be seeded from a shallow store.

**To a shallow remote.**

- **What the code shows.** Every local file-backed store opens with a ghost
  store (`go/libraries/doltcore/dbfactory/file.go:262-267`), so a shallow
  database used as a `file://` remote would report its ghosts present through
  the same generational `Has` path. Pushing new commits above its boundary
  should then work.
- **Not covered by any source.** How a remotesapi server (the sync database
  served by `dolt sql-server`) answers `HasMany` and download requests for
  ghost chunks. `go/libraries/doltcore/remotesrv/` has no ghost or shallow
  handling at v2.3.4. Neither does any release note. Fetching or cloning from a
  shallow remote is covered by no source either.

**Force push.** `ForceUpdate` skips the ancestry check (`remotes.go:106-118`,
`mode == ref.FastForwardOnly` only). Chunk transfer is the same, so the ghost
rules above apply unchanged.

## 4. Making a full store shallow in place

No such operation exists in either version.

- The only writer of ghost hashes is `PersistGhostCommitIDs`
  (`go/store/datas/database_common.go:733-744`), called only from
  `PersistGhostCommits` (`doltdb.go:2645-2646`). That in turn is called only
  from the fetch path with a positive depth (`remotes.go:661-665`), and a
  positive depth comes only from `ShallowFetchRefSpec`, whose only caller is
  clone (`clone.go:410`). The search was
  `grep -rn "PersistGhostHashes\|PersistGhostCommits" go/`.
- `ghostObjects.txt` is opened `O_TRUNC` on every persist
  (`ghost_store.go:111`). Even a hypothetical second call would replace the
  ghost set, not extend it.
- No CLI or `dolt admin` verb writes ghosts. `go/cmd/dolt/commands/admin/` holds
  `archive_inspect`, `conjoin`, `createchunk`, `journal_inspect`,
  `newgen_to_oldgen`, `setref`, `showroot`, `storage` and `zstd` (listing at
  v2.3.4).
- GC never turns a present chunk into a ghost (§5).
- Side note: v2.3.4's `GenerationalNBS.PersistGhostHashes` has its nil check
  inverted (`generational_chunk_store.go:49-53`), and v2.8.0 fixes it. The
  clone path calls `GhostGen().PersistGhostHashes` directly
  (`database_common.go:741`), so it never reaches this method.

**Consequence.** The only way to get a bounded store is to re-clone it with
`--depth` from a store that has the full history, or at least enough of it, and
then swap it in for the full one.

## 5. `dolt_gc` and `--full` on oldgen

**What it does.** The documentation in `go/cmd/dolt/commands/gc.go:36-47` says:

> Dolt GC is generational. When a GC is run, everything reachable from any
> commit on any branch is put into the old generation. … By default, Dolt GC
> will only visit data in the new generation … If the `--full` flag is
> supplied, a more thorough garbage collection, fully collecting the old gen
> and new gen, will be performed.

The flags are `--shallow`/`-s` ("a fast, but incomplete garbage collection
pass"), `--full`/`-f`, `--archive-level` and an incremental file size
(`arg_parser_helpers.go:407-413`; v2.8.0 `:408-414`). `--shallow` and `--full`
cannot be combined (`gc.go:97-99`). The CLI runs `CALL DOLT_GC(...)`
(`gc.go:130`).

**Bounding.** GC keeps every chunk reachable from any branch commit. Main's
whole history is reachable from main, so no GC mode drops it. `--full` only
re-collects old-gen chunks that are *no longer* reachable, such as data from
deleted branches (release notes v1.43.7, PR #8462). Neither version has a flag
that limits history: the GC parser and procedure differ between 2.3.4 and 2.8.0
only in safepoint and system-variable plumbing (`diff` of
`go/libraries/doltcore/sqle/dprocedures/dolt_gc.go` and
`go/cmd/dolt/commands/gc.go`). `dolt gc --shallow` is a GC speed mode and has
nothing to do with shallow clones.

**On a shallow store.** The GC walk leaves ghost chunks alone: they "do not
bring their dependencies, and … will still be ghost chunks in the store after
the GC is finished" (`go/store/nbs/store.go:2531-2536`; v2.8.0 `store.go:2725`).
So GC keeps a shallow store shallow and leaves the boundary where it is.

**Earliest versions.**

- Online `dolt_gc` procedure, shallow only: v0.51.6, PR #4832.
- `--full`: v1.43.7, PR #8462. Its notes warn that peak disk use "can be up to
  2x the existing size of the database".
- Incremental GC mode: v1.86.6, PR #10750.
- Auto-GC on by default: v1.75.0, PR #9964.
- `DOLT_GC('--full')` panics with "gcAddChunk called while no GC is ongoing"
  when concurrent sessions are present: issue #12083, closed in the v2.7.6
  notes. Treat a full GC beside a running sql-server on 2.3.4 as unsafe until
  the prototype measures it.

**Role.** GC is what actually frees the disk once a store holds fewer reachable
commits, as after a re-clone or a deleted branch. It does not bound history by
itself.

## 6. The archive storage format

**What it does.** An archive is a container format for chunks: zstd-compressed
chunk data with shared dictionaries, plus an index at the end of the file
(`go/store/nbs/archive.go:26-45`). It changes how chunks are stored, not which
chunks are kept: the same addresses are kept and readable, so it has no effect
on how much history is retained. GC writes its output as archives by default:

- The CLI default level is `chunks.SimpleArchive` (`gc.go:132`).
- The levels are `NoArchive`, Snappy table files, and `SimpleArchive`, a single
  zstd dictionary. `GroupedArchive` exists but "Currently GroupedArchives are
  not supported in GC" (`go/store/chunks/chunk_store.go:218-228`; v2.8.0
  `:227`).

**Earliest versions.**

- Archive serialization: v1.37.0, PR #7799.
- `dolt admin archive`: v1.39.2, PR #7892. It was revealed as `dolt archive` in
  v1.42.7, PR #8172, and removed in v2.1.8, PR #11217.
- GC writes archives: v1.52.1, PR #9118.
- Archive format 3, for larger indexes: v1.55.4, PR #9387.
- Archives on by default: v1.75.0, PR #9964.

**Known limits.**

- Duplicated dictionaries pinned C memory after GC (issue #12177, fixed in
  v2.6.1, PR #12203).
- The v1.43.7 note that `--full` "unarchives" table files predates GC writing
  archives (v1.52.1), so it may no longer apply.
- At 2.3.4 the archive is already the default, so the 2.0 GB oldgen the Chart
  measured is presumably already compressed. This was not checked on disk.

**Role.** Archives only lower the cost per commit. They cannot bound the
history a store holds.

## 7. How mugicrew's stores are cut today (context for the prototype)

The backup relay is a full `dolt clone` of the live store (`apps/mugicrew/backup/relay.go:121`),
refreshed by `dolt pull origin <branch>` (`relay.go:134`), and it pushes to the
backup destination with `dolt push` (`relay.go:140-150`) or
`push --force origin` (`apps/mugicrew/backup/relayapi.go:47`). By §1–§4, the
relay could be re-cut as a `--depth` clone and still push to the full-history
backup remote (§3), but not seed a fresh one. The Graph id is the Dolt root
commit hash (`apps/mugicrew/docs/adr/0187-mugicrew-a-land-trailer-carries-its-graph-and-landedbase-refuses-a-foreign-one.md`
line 12). On a shallow store that root is a ghost and a `dolt_log` walk stops
before it (§1), so any read of the Graph id that walks history to its root
cannot work there.

## 8. Findings summary

| Mechanism | Bounds history keeping main's hashes? | 2.3.4 | 2.8.0 | Earliest |
|---|---|---|---|---|
| `dolt clone --depth N` / `DOLT_CLONE('--depth')` | Yes, at clone time only; single branch, no tags | yes | yes | v1.34.1 |
| fetch / pull into a shallow store | Keeps syncing; history grows above a fixed boundary; no deepen/re-shallow | yes | yes | v1.34.1 |
| merge in a shallow store | Works above the boundary; ghost merge-base errors | stricter | more tolerant (v2.5.0) | — |
| push shallow → full-history remote | Works if the remote already holds the boundary | yes | yes | v1.42.5 (error message) |
| push shallow → empty/behind remote | Fails `ErrShallowPushImpossible` | yes | yes | v1.42.5 |
| make a full store shallow in place | Not possible; only re-clone | — | — | — |
| `dolt_gc` / `--full` | No; keeps all reachable history; frees space after a re-cut | yes | yes | v0.51.6 / v1.43.7 |
| archive format | No; compression only | default | default | v1.37.0, default v1.75.0 |

No Dolt bump is needed for the core mechanism: shallow re-clone plus GC exists
on 2.3.4. 2.8.0 adds a merge-base that tolerates ghosts (v2.5.0) and an fsck
that understands ghosts (`go/cmd/dolt/commands/fsck.go:411,682-714` at v2.8.0).
Release notes for v2.6.2 and v2.7.6 mention fsck on shallow clones.

## Open questions / gaps

No primary source settles these. Each needs the prototype to measure it.

1. **Disk and time of a re-cut.** The size and wall time of a `--depth N` clone
   of the 48,828-commit graph, and whether GC on the new clone reaches a steady
   size. The time-window length maps to N at about 600 commits a day (the
   Chart's figure), but depth counts commits along parent edges, not wall time.
2. **Swapping a re-cut in.** How to replace a live store (`.beads/dolt` under a
   running sql-server) or the relay clone with a fresh shallow clone without
   losing writes made during the cut. No Dolt verb does this (§4).
3. **Remotesapi and ghosts.** Whether `dolt sql-server`'s remotesapi serves a
   shallow database correctly as a push target and as a clone/fetch source.
   This decides whether the sync database itself can be shallow (§3);
   `remotesrv/` has no ghost handling.
4. **Shallow clone over SQL.** Whether a shallow clone over the SQL path
   (`DOLT_CLONE('--depth', …)` against the sync relay, ADR 0437
   (mugicrew-a-second-device-clones-the-sync-database-over-sql…)) behaves like
   the CLI clone. Same code (`dolt_clone.go:74-79`), but untested here.
5. **Merges across the boundary on 2.3.4.** Whether bd's own pull/merge on a
   shallow store hits `ErrGhostCommitEncountered` in practice on 2.3.4
   (`merge_base.go:25-35`), given the v2.5.0 fix. This decides whether the
   bump to 2.8.0 is needed.
6. **bd and mugicrew on a shallow store.** Which bd and mugicrew reads walk
   history to the root (Graph id per ADR 0187 (mugicrew-a-land-trailer-carries-its-graph…),
   `dolt_log` counts, diffs at the boundary) and how they fail on a shallow
   store. v2.8.1 changed boundary diffs, after 2.8.0.
7. **Dolt-ignored tables.** Whether the dolt-ignored tables (for example
   `leases`) and the working set survive a re-clone. A clone copies only
   committed data. This is the same gap as the known restore gap recorded in
   the Workspace's graph-backup bd memory.
8. **Concurrent `--full`.** The concurrent-session `DOLT_GC('--full')` panic
   (issue #12083) on 2.3.4 beside a running sql-server.
