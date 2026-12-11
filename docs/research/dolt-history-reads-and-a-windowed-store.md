# Dolt history reads and a store bounded to a window

Status: Research (input to the Spec "A store bounded to a window keeps syncing, backing up to a full-history remote, restoring and reading its Graph id", mc-cnt48)
Date: 2026-12-09
Bead: mc-cnt48.3

## Purpose

What in mugicrew and in bd 1.3.0 reads a Bead Graph's local Dolt history, and how
far back must each read reach? For each read: does it still work when only the
last N days of commits are present, and what breaks if not?

Sources: mugicrew at `effort/mc-cnt48.3` (cut from `chart/mc-cnt48`, 25ebd27b);
bd 1.3.0 source at `/nix/store/rsg0aksz51xvzxqfag1fxdzp7xzm8rjl-source` (its
`cmd/bd/version.go:19` reads `Version = "1.3.0"`; it is the source of the devShell's
`bd version 1.3.0 (dev)`); `dolt version 2.3.4` (the devShell's, bd's own
package set per `flake.nix:213`). Paths below written `bd:<path>` are relative to
that bd source tree. Experiments ran in scratch dirs with plain `dolt`; §9 records
each script and its output.

## 1. Two ways a store gets a window, and what each does to the history

Dolt 2.3.4 and bd 1.3.0 offer two ways to bound a store's history. They behave
very differently, so every later section answers for both.

- **A. Shallow clone.** `dolt clone --help` lists
  `--depth=<depth>  Clone a single branch and limit history to the given commit depth.`
  `dolt fetch --help` and `dolt pull --help` list no depth, shallow or since flag
  (§9.1). The window is a count of commits, not days, and it is set only at
  clone time. Dolt 2.3.4 cannot re-trim an existing store in place. Hashes are
  unchanged.
- **B. `bd compact --days N`** (bd:cmd/bd/compact_dolt.go:18-50). It "Squash[es]
  Dolt commits older than N days into a single commit", cherry-picking the recent
  ones on top. The recipe (bd:internal/storage/versioncontrolops/compact.go:44-80)
  branches at the boundary, `DOLT_RESET('--soft', initialHash)`, commits the
  squashed base, `DOLT_CHERRY_PICK('--allow-empty', …)` for each recent commit,
  and hard-resets `main` onto the result. `initialHash` is the oldest `dolt_log`
  entry (compact_dolt.go:106). The command then prunes remote-tracking refs and
  runs a full GC (compact_dolt.go:186-196). `bd flatten` is the same recipe with
  no recent window (bd:internal/storage/versioncontrolops/flatten.go:24-62).
  Consequences:
  - **The root commit survives.** The squashed base's parent is the initial
    commit, and after compact `SELECT commit_hash FROM dolt_commit_ancestors WHERE parent_hash IS NULL`
    returns the same hash as before (§9.3).
  - **Every kept commit gets a new hash.** After compact, c5 and c6 have new
    hashes (§9.3). Local `main` no longer descends from any commit a peer, the
    sync remote or the backup holds above the root.
  - **Compact fails on a window that holds a merge commit.**
    `DOLT_CHERRY_PICK` answers `cherry-picking a merge commit is not supported`
    (§9.4). Every mugicrew sync that pulls while both Devices have commits
    writes a merge commit (`CALL DOLT_MERGE(...)`, apps/mugicrew/graphsync/sync.go:336-337),
    so on a synced Device a window holding a sync merge cannot be compacted.

mugicrew runs neither of these. No mugicrew Go source outside tests calls
`bd compact`, `bd flatten`, `bd gc` or `DOLT_GC`: `grep -rn -E '"compact"|"flatten"|"gc"|DOLT_GC' --include='*.go'`
over apps/mugicrew, excluding `_test`, matches nothing.

## 2. The Graph id's root commit (ADR 0187, a-land-trailer-carries-its-graph…; per-clone stored root)

**What reads it.** `git.GraphID` (apps/mugicrew/git/git.go:775-790) is the Bead
Graph's Dolt root hash, wired from bd (git.go:754-763, apps/mugicrew/bd/bd.go:110-118).
Its consumers are the land trailer written by `landGitlabAt` (git.go:1617-1623)
and the MR check `AssertMRDescription` (git.go:1736-1741), as ADR 0187 has it.
`readGraphRoot` (bd.go:205-219) runs in this order:

1. `CheckStoredGraphRoot` (bd.go:164-191) reads `<BEADS_DIR>/mugicrew-graph-root`
   and runs `SELECT parent_hash FROM dolt_commit_ancestors WHERE commit_hash = '<root>'`
   (bd.go:133-136). Only the single row `<nil>` confirms the root. Any other
   answer is `RootMiss`.
2. On a miss, or when nothing is stored, `FillGraphRoot` → `scanGraphRoot`
   (bd.go:236-256) runs `SELECT commit_hash FROM dolt_commit_ancestors WHERE parent_hash IS NULL`
   (bd.go:123) through `bd sql`. Only when bd's pool read timeout cuts that off
   does it retry through the dolt client. It requires exactly one row.

Doctor runs the same pair (apps/mugicrew/doctor_graphroot.go:20-21).

**How far back.** To the root commit, which is the oldest commit there is.

**Window A (shallow): breaks.** On a `--depth 3` clone (§9.2):
- The stored-root check returns the header and no row, because the root commit
  is not in the store. That is `RootMiss` (bd.go:184-190), which leads to the
  cold scan.
- The cold scan fails with `Commit not found. You are using a shallow clone which does not contain the requested commit. Please do a full clone.`
  `dolt_commit_ancestors` cannot be read at all on a shallow clone.
- `scanGraphRoot` returns `ErrGraphRootUnread` with route "scan" (bd.go:237-240).
  The error message does not contain both "i/o timeout" and "invalid connection",
  so the dolt-client fallback does not run (bd.go:223-230).
- Result: every `GraphID` call fails retryably, forever. Every land and every MR
  check holds. The failure is not transient.

**Window B (compact): works.** The root is unchanged (§1, §9.3), so the stored
root still confirms by hash and a cold scan still finds exactly one root.

## 3. Sync: commit counts, merge base and the counters diff (ADR 0445, sync-runs-its-own-commit-pull-and-push…)

Reads in apps/mugicrew/graphsync:

| Read | Site | Reaches back to |
|---|---|---|
| `select hashof('main')` (pre-merge head) | sync.go:94; resolve.go:545 | tip only |
| `dolt_diff(DOLT_MERGE_BASE('main', remoteMain), remoteMain, 'child_counters')` | sync.go:330-331 (`prepareBatch`, run by every sync, `listConflicts` and the resolve verb, resolve.go:330, 480) | the merge base of local and remote `main` |
| `CALL DOLT_MERGE(remoteMain)` | sync.go:336-337; classify.go:139, 147; resolve.go:105, 480 | merge base |
| `count(head..remoteMain)` = pulled | sync.go:205 | pre-merge head |
| `count(remoteMain..main)` = pushed / ahead | sync.go:229, 293; resolve.go:332 | merge base |
| `count(main..remoteMain)` = behind | sync.go:293; resolve.go:336 | merge base |
| `count` = `select count(*) from dolt_log('<range>')` | sync.go:371-381 | the range's lower end |

**How far back.** To the merge base of local `main` and the sync remote's `main`.
That is the newest commit both Devices share: normally the last sync that
reached both, so it is recent while syncs succeed.

**Window A (shallow): works while the merge base is inside the window.** On a
depth-3 clone, the source and the clone each made one commit. Then (§9.2):
- `dolt_merge_base` returned the in-window shared tip.
- Ahead and behind were each 1.
- The child_counters-shaped `dolt_diff(DOLT_MERGE_BASE(...), remote, ...)` read 1 row.
- `dolt merge` merged cleanly.
- `dolt push` to the full-history remote succeeded.

A `dolt_log` range whose lower end is below the window fails with the same
"shallow clone" error (§9.2). A `dolt_diff` from a below-window commit fails with
`runtime failure: Ghost commit encountered unexpectedly`. So a merge base below
the window would fail every sync. In a pure shallow clone that cannot happen: the
clone's history below the window is exactly what the remote held at clone time,
and every later local commit sits on top. Dolt 2.3.4 has no in-place re-trim
(§1), so the boundary never moves past an unsynced merge base. Whether a future
re-trim keeps the merge base inside the window is an open question (§10).

**Window B (compact): breaks.** After compacting a linear window on Device A, with
remote `main` un-compacted (§9.3):
- `dolt_merge_base('main', remoteMain)` is the **root commit**.
- Ahead read 3 and behind read 9, against a true divergence of 1.
- The counters diff from the merge base reads every row since the root as `added`.

When the peer has edited a bead since the window boundary (§9.5):
- `dolt merge` reports `CONFLICT (content)`.
- The `dolt_conflicts_issues` row has `base_id` empty, ours `t2`, theirs `edited`.

When the peer has not, the merge succeeds (§9.3). But it re-imports the whole
pre-compact chain as the merge's second parent, and the next push uploads it,
so compaction is undone by the next sync. Concretely:
- **Classification is wrong.** mugicrew classifies an `issues` conflict with no
  base and both sides `added` as a **collision** (classify.go:120-123, 69-74).
  A compacted Device's ordinary edit-on-both is therefore reported as
  ids minted on both Devices.
- **Rename is unsafe.** `mintedTwice` (rename.go:253-258) diffs from
  `DOLT_MERGE_BASE` and so answers true for every bead. The rename verb
  (rename.go:88) would then accept renaming a bead that was never minted twice.
- **Counts are wrong.** The sync event's ahead/behind (sync.go:293) and `pulled`
  (sync.go:205) report commit counts since the root.

## 4. Sync: the landed-bead diff (land hold)

`recordLanded` (apps/mugicrew/graphsync/landhold.go:131-170) stores the pre-merge
head as `set.Since` in a file. It then runs `landedDiff`:
`select to_id, to_close_reason from dolt_diff('<since>', 'main', 'issues') …`
(landhold.go:108-126). On failure it keeps `Since`, "so a failed read is retried
by the next sync" (landhold.go:128-130). While `Since` is set, the sync fails at
"reading the lands the pull brought in" (sync.go:215-217).

**How far back.** To the `Since` head, which is the newest pre-merge head of a
sync whose diff has not yet been read. That is normally one sync ago.

**Window A: works** as long as `Since` stays inside the window. It is one sync
old, and a shallow store's boundary never moves (§1).

**Window B: breaks** if a compact runs while `Since` is set:
- The compact rewrites `main`, and its GC drops the old hash.
- From then on `dolt_diff('<since>', 'main', …)` cannot resolve.
- The file is never cleared, so every later sync fails on this step.

This failure is inferred from §9.2's errors for an absent commit. A diff from a
GC'd hash was not run (§10).

## 5. Doctor's unpushed and staleness reads, and the backup push (ADR 0455 §6, a-backup-push-reads-backup-env-itself…)

`backup.Unpushed` (apps/mugicrew/backup/backup.go:51-77) works as follows:
- If the relay's `remotes/backup_relay/pushed` mark exists, it reads
  `select count(*), min(date) from dolt_log('remotes/backup_relay/pushed..main')`.
  Otherwise it reads the same over `dolt_log('main')`, counting all of main.
- Doctor shows the count, and its staleness row warns when the oldest is past
  24 h (apps/mugicrew/doctor.go:437-452).
- The push verb uses the count to decide whether to push (apps/mugicrew/backup/sync.go:79-84).

**How far back.** To the `pushed` mark, which is the last successful backup
push, normally under an hour old (hourly push per the Workspace's
graph-backup memory in bd). With no mark, the read covers all of `main` as present.

**Window A (shallow): reads work. Re-creating the relay does not.**
- On the shallow clone, `dolt_log('main')` counted the 3 present commits, and
  `min(date)` was the oldest present one (§9.2). So the no-mark fallback
  undercounts but does not fail.
- `dolt push` from the shallow clone to its full-history origin succeeded.
- `dolt push` to an **empty** remote failed with `shallow repository missing chunks to complete push`,
  and a later `dolt clone` of that remote failed with `remote at that url contains no Dolt data` (§9.2).
- The backup relay is a bare `file://` store, and the verb recreates it whenever
  it is missing (ADR 0455 §2: "deleting it is the reclaim"). So the first push
  into a fresh relay from a shallow Device fails. So does a push to an empty
  `file://` destination, which ADR 0455 §7 says "needs no hand push".
- A push into a relay or destination that already holds the full history works.

**Window B (compact): breaks the mark and the push.**
- Compact prunes remote-tracking refs (compact_dolt.go:186-190), which removes
  the `pushed` mark. Unpushed then counts all of the compacted `main`, and the
  squashed base's date is the time the compact ran.
- `main` is no longer a descendant of the relay's `main`, so
  `CALL DOLT_PUSH('backup_relay', 'main')` is a non-fast-forward. This is
  inferred from §9.3's merge base and was not run against the relay (§10).
- Only `--force` overwrites, and ADR 0455 §7 reserves `--force` for a human.

## 6. Hold classification and version skew (ADR 0446, a-sync-hold-stops-dispatch-only…; ADR 0468, a-version-skew-across-a-sync…)

`meetConflict` (apps/mugicrew/graphsync/classify.go:201-238) reads the open
merge's `dolt_conflicts_*` tables (classify.go:117-132, `conflictQuery`).
`isSkew` (classify.go:189) matches the error text of bd's refusal after a pull.
`listConflicts` (resolve.go:325-340) reads ahead and behind (§3), then a
rolled-back merge's conflicts.

- None of these reads goes further back than the merge itself. They inherit
  exactly §3's reach: the merge base.
- The skew classification reads no history: it reads bd's refusal text, and bd
  reads current schema tables (§8). It works under both windows.
- Under window B, classification is wrong as §3 describes: the edits are
  classified as collisions.

## 7. The restore drill (ADR 0369, the-restore-drill-clones-the-pushed-backup…; ADR 0384, a-restored-graph-runs-bd-migrate-schema…)

The drill is a documented procedure, not code (ADR 0369 Decision; apps/mugicrew/docs/install.md:440-505):
1. `dolt clone [--user …] <backup url>` with no `--depth`.
2. `bd dolt start`, then `bd migrate schema`.
3. Compare `bd count`, then check `bd show`, `bd ready` and `bd list`.

Its history needs:
- **The clone** brings over whatever the backup holds. From a full-history
  backup it is a full clone.
- **`bd count`, `show`, `ready`, `list`** read current tables only.
- **`bd migrate schema`**:
  - It reads `schema_migrations` at HEAD, or `AS OF` a remote tip
    (bd:internal/storage/schema/migration_content_hashes.go:32-60). Both are tips.
  - Its fresh-bootstrap identity check requires `SELECT COUNT(*) FROM dolt_log`
    to be exactly 1 (bd:internal/storage/schema/lock.go:130-136). That check
    applies only to a freshly bootstrapped store, and it reads the count of
    commits present, not their age.

**Under either window: works**, provided the backup remote can be cloned. For
window A that means the destination was seeded from a full-history store (§5).
For window B, a compacted Device can't push to a non-compacted backup at all
without `--force` (§5).

## 8. bd's own history reads (bd 1.3.0)

| bd read | Source | Reaches back to | With only the last N days present |
|---|---|---|---|
| `bd history <id>` | `SELECT * FROM dolt_history_issues WHERE id = ?` (bd:internal/storage/issueops/history.go:20-37) | every commit present | Works, but only shows the window. On the shallow clone, `dolt_history_issues` returned rows for the 3 present commits only (§9.1). Under B, older states collapse into the squashed base. |
| `bd diff <from> <to>` | `dolt_diff('%s','%s','issues')` (bd:internal/storage/issueops/diff.go:33) | `<from>` | Fails when `<from>` is below the window or was rewritten away: "shallow clone" or "Ghost commit" error (§9.2). |
| `bd show --as-of <ref>` | `FROM issues AS OF '%s'` (bd:internal/storage/issueops/as_of.go:50; bd:cmd/bd/show.go:54, 91-92) | `<ref>` | Fails below the window (§9.2). |
| `bd restore <id>` without a snapshot | falls back to `store.History` (bd:cmd/bd/restore.go:33-35, 115-128) | when the issue was compacted (semantic compaction) | Loses any pre-window state. |
| auto-export deletion proof | `CommitExists(anchor)` over `dolt_log`, then `dolt_diff(anchor, WORKING)` (bd:cmd/bd/export_auto.go:435-460, 560-580; bd:internal/storage/versioncontrolops/version_control.go:74-86) | the last export's anchor | Fails closed: an anchor off HEAD's history "fall[s] through to P3" (export_auto.go:447-450). Safe. |
| dirty / pending checks | `dolt_diff('HEAD','WORKING',…)` (bd:internal/storage/issueops/commit_pending.go:68; bd:internal/storage/dolt/store.go:3416, 3647; bd:internal/storage/schema/schema.go:987; bd:internal/storage/issueops/blocked_consistency.go:149) | HEAD | Works. |
| blocked merge recompute | `dolt_diff('<from>','WORKING',…)` (bd:internal/storage/issueops/blocked_merge.go:223, 257) | `<from>` = a recent HEAD (blocked_merge.go:125) | Works while that HEAD is in the window. |
| federation / fast-forward ahead and behind | `dolt_log` vs `dolt_log AS OF '<remote>'` (bd:internal/storage/dolt/federation.go:287-290; bd:internal/storage/versioncontrolops/fastforward.go:38-41) | the whole log on both sides | A: works over the present commits. B: counts since the root (§3). Used by bd's own sync, not mugicrew's (ADR 0445). |
| bd pull containment | `DOLT_MERGE_BASE(branch, trackingRef)` (bd:internal/storage/dolt/store.go:4397-4403) | merge base | As §3. bd's own pull, not mugicrew's. |
| `bd compact` / `bd flatten` / `bd vc log` | `dolt_log ORDER BY date` (compact_dolt.go:74; flatten.go:27-37; version_control.go:52-55) | every commit present | Works over the present commits. |
| `bd gc`, `bd doctor` perf | `SELECT COUNT(*) FROM dolt_log` (bd:cmd/bd/gc_proxied_server.go:121; bd:cmd/bd/doctor/perf_dolt.go:229) | count only | Works. |
| `bd audit` | append-only JSONL (bd:cmd/bd/audit.go:30-31) | — | No Dolt history read: `grep -c -i dolt` on audit.go returns 0. |

## 9. Experiments (dolt 2.3.4, scratch `DOLT_ROOT_PATH`, never `BEADS_DIR`)

The fixture: a `src` repo with commits init, c1 (create `issues`) and c2..c6
(insert b2..b6), pushed to `file://<scratch>/rem`.

### 9.1 Flags

The `--help` output quoted in §1. A depth-3 clone holds c6, c5 and c4.
`select id, commit_hash from dolt_history_issues` on it returns rows only for
those 3 commits.

### 9.2 Shallow clone (`dolt clone --depth 3`)

Reads:
- `SELECT parent_hash FROM dolt_commit_ancestors WHERE commit_hash = '<root>'`
  → header only, no row.
- The same with `<c4>` → `Commit not found. You are using a shallow clone which does not contain the requested commit. Please do a full clone.`
- `SELECT commit_hash FROM dolt_commit_ancestors WHERE parent_hash IS NULL` → the same error.
- `select count(*) from dolt_log` → `3`.
- `select count(*), min(date) from dolt_log('main')` → `3,<c4's date>`.
- `dolt_log('<c2>..main')` → the shallow-clone error.
- `dolt_log('<c4>..main')` → `2`.
- `dolt_diff('<c2>','main','issues')` → `runtime failure: Ghost commit encountered unexpectedly`.
- `dolt_diff('<c4>','main','issues')` → `2`.
- `issues as of '<c2>'` → the shallow-clone error.

Sync, after the source commits r7, pushes it, and the clone commits l7:
- `dolt fetch` runs.
- `dolt_merge_base('main','remotes/origin/main')` → c6.
- Ahead 1, behind 1.
- The diff from the merge base → 1.
- `dolt merge` → `1 rows added`.

Pushes:
- `dolt push origin main` → `main -> main`.
- `dolt push empty main` (an empty file:// remote) → `shallow repository missing chunks to complete push`.
- `dolt clone` of that remote → `clone failed; remote at that url contains no Dolt data`.

### 9.3 bd compact's recipe on a linear window

A full clone with `main` reset to c6. Then:

```
CALL DOLT_BRANCH('compact-tmp','<c4>'); CALL DOLT_CHECKOUT('compact-tmp'); CALL DOLT_RESET('--soft','<init>');
CALL DOLT_COMMIT('-Am','compact: squash'); CALL DOLT_CHERRY_PICK('--allow-empty','<c5>');
CALL DOLT_CHERRY_PICK('--allow-empty','<c6>'); CALL DOLT_CHECKOUT('main'); CALL DOLT_RESET('--hard','compact-tmp');
CALL DOLT_BRANCH('-D','compact-tmp');
```

This is compact.go:44-80's sequence. After it:
- `dolt log`: c6 and c5 have new hashes; old c6 was `a6210dot…`, new c6 is `ma8told5…`. Below them sit `compact: squash` and `Initialize data repository`.
- The root query returns the same root `unr6k8h4…` as before.
- `dolt_merge_base('main','remotes/origin/main')` → `unr6k8h4…`, the root.
- Ahead 3, behind 9.
- The diff from the merge base to the remote → `added,7`.
- `dolt merge` → clean, `2 rows added`.
- `dolt push` → `main -> main`, which uploads the merge holding the old chain.

### 9.4 The same recipe with a merge commit in the window

`CALL DOLT_CHERRY_PICK('--allow-empty','<merge>')` → `cherry-picking a merge commit is not supported`.

### 9.5 Compact, then sync against a peer's edit

Devices A and B share a linear `main`. B sets `b2.title='edited'` and pushes. A
compacts (keeping c5 and c6), fetches and merges:
- `dolt_merge_base` → A's root.
- `dolt merge` → `CONFLICT (content): Merge conflict in issues`.
- `dolt_conflicts_issues` → `b2,b2,,t2,edited` (our_id, their_id, base_id empty, our_title, their_title).

## 10. Summary

| Read | Reaches back to | A: shallow `--depth` | B: `bd compact --days` |
|---|---|---|---|
| Graph id root (stored check, cold scan, dolt-client fallback) | the root commit | **Breaks**: miss, then scan error, then ErrGraphRootUnread forever | Works: root kept |
| Sync merge, counters diff, ahead/behind, pulled | the merge base | Works while the base is in the window, which a shallow clone guarantees | **Breaks**: base becomes the root; edits conflict and are classed as collisions; next sync re-imports all history |
| Land-hold `landedDiff` from `Since` | one sync ago | Works | **Breaks** if a compact runs while `Since` is set (inferred) |
| Unpushed / staleness | the `pushed` mark | Works; the no-mark case undercounts | **Breaks**: the mark is pruned, and the push is a non-fast-forward |
| Backup relay rebuild / push to an empty destination | needs all chunks | **Breaks**: "shallow repository missing chunks" | Not tested |
| Restore drill | whatever the backup holds | Works from a full backup | Works if the backup was pushed |
| `bd history`, `bd restore` fallback | every commit present | Degrades to the window | Degrades to the window |
| `bd diff`, `bd show --as-of` | the given ref | Fails below the window | Fails on rewritten or old refs |

## Open questions / gaps

- **GC'd hashes.** Not run: `dolt_diff`, `dolt_log` or `AS OF` against a commit
  hash removed by `bd compact`'s prune and full GC. §4 and §5 infer failure from
  §9.2's absent-commit errors. Also not run: a real `CALL DOLT_PUSH('backup_relay','main')`
  of a compacted `main` (the non-fast-forward in §5).
- **Re-trimming.** Dolt 2.3.4 has no in-place re-trim (no fetch or pull depth,
  §9.1). A bounded store that stays bounded needs either a periodic re-clone or
  a newer Dolt. Under a re-trim, it is unanswered whether the merge base with
  the sync remote, or `Since`, could fall below the boundary when a Device has
  not synced for longer than the window.
- **bd against a shallow clone.** Not exercised: bd 1.3.0's sql-server opening a
  shallow clone as a Bead Graph, including the `bd migrate schema` and
  fresh-bootstrap paths, which count `dolt_log`.
- **Ghost-commit error.** `Ghost commit encountered unexpectedly` is a Dolt
  runtime error that asks to be reported upstream. Whether a later Dolt maps it
  to the shallow-clone message is unknown.
- **Pushing a shallow store.** The backup relay and remote were not tested
  receiving pushes from a shallow Device onto an already-full-history relay over
  many cycles. Only one push onto a full file:// remote was tested.
- **Work log tamper evidence.** Not covered: what reads the parent Initiative
  needs to keep the Work log tamper-evident. No mugicrew Go source reads
  `dolt_history_*` or `AS OF` for it. The grep in §1 found history reads only in
  graphsync, backup and bd.go.
