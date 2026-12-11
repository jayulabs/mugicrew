# Two scratch clones syncing through one remote: a sync beside live writers, and what a cross-Device conflict leaves

Status: Measured (input to the Spec, mc-wuaek.2)
Date: 2026-11-29
Bead: mc-wuaek.2.3

## Purpose

`bd-sync-remote-auth-and-exit-code-states.md` read bd's and Dolt's source and
recommended that `mugicrew sync` run its own pull and push. Nothing there was
run. This doc is the run: what one sync cycle does beside concurrent bd
writers, what each kind of cross-Device edit collision leaves, and how a halted
Device is recovered by hand. The decision taken from it is ADR 0445
(mugicrew-sync-runs-its-own-commit-pull-and-push…).

## Setup

- Two scratch Bead Graphs in bd server mode ("Device A", "Device B"), bd 1.3.0,
  Dolt 2.3.4. Device A was seeded with an export of the real graph under a
  scratch prefix: 7,998 beads, 10,472 dependencies, 8,994 labels. Device B is a
  `dolt clone` of the remote plus the project_id fix.
- The remote, named `sync`, is a scratch `dolt sql-server` with a remotesapi
  port on localhost, a database seeded by hand and a user with a password, as
  install.md's Backup section seeds a backup destination. Each Device's
  sql-server had `DOLT_REMOTE_PASSWORD` in its environment.
- The real graph and its backup remote were read only (an export, and three
  `SELECT`s for its commit rate and working-set status).
- The harness, its raw result files and a click-through model of the outcomes
  are on the local side ref `refs/mugicrew/prototypes/mc-wuaek.2`, under
  `apps/mugicrew/prototype-sync-two-clones/`.

Three mechanisms were compared:

| Name here | What runs |
|-----------|-----------|
| own | `CALL DOLT_COMMIT('-A','--skip-empty',…)`, `CALL DOLT_PULL('--user',<user>,'sync','main')`, `CALL DOLT_PUSH('--user',<user>,'sync','main')` |
| bd sync, CLI route | `bd sync --remote sync` with `DOLT_REMOTE_*` in bd's environment, as the devShell has it (the research doc's route 3) |
| bd sync, SQL route | the same with `DOLT_REMOTE_*` removed from bd's environment (route 5) |

## 1. Caveats

- The scratch graphs have the real graph's rows but a short history (hundreds
  of commits against the real graph's 44,288). A merge over deep history was
  not measured.
- The remote was on localhost, so no network latency or outage is in any time.
- Each collision was run once per mechanism. The writer bursts were run once
  per row of §5.

## 2. Authentication

| Call | Result |
|------|--------|
| `CALL DOLT_PULL('--user','<user>','sync','main')`, and `DOLT_FETCH`, `DOLT_PUSH` | authenticates from the sql-server's `DOLT_REMOTE_PASSWORD` |
| the same with a user the host does not have | `rpc error: code = Unauthenticated … Access denied for user 'nobody'` |
| `bd sync --remote sync`, `bd dolt pull --remote sync`, `bd dolt push --remote sync`, both routes, host `root` has a password | exit 1, `Access denied for user 'root'`; no merge state, nothing dirty |
| `bd sync` after `"__DOLT__grpc_username": "<user>"` was written by hand into the remote's `params` in `.dolt/repo_state.json` (server stopped) | authenticates as that user on both routes; the param survived the syncs |

One credential file and one Dolt user serve the pull as they serve the backup
push. The research doc's open question is answered: the hand-set param does
make bd's userless calls authenticate.

## 3. What one sync does when both Devices edited between syncs

Device A syncs first. Each cell is what Device B's next sync does. Both bd sync
routes gave the same outcome in every row; they differ only in the halted state
(§4).

| Edits between syncs | own | bd sync |
|---------------------|-----|---------|
| Different beads | merged, exit 0 | merged, exit 0 |
| One bead, different fields (title on A, priority on B) | **halts**, exit 1 | merged, both kept |
| One bead, same field (title) | **halts**, exit 1 | exit 0, later edit wins |
| The same label added on both | merged | merged |
| A different label added on each | merged, both kept | merged, both kept |
| Closed on A, then claimed on B | **halts**, exit 1 | exit 0, bead is `in_progress` again: the close is undone |
| Claimed on A, then closed on B | **halts**, exit 1 | exit 0, closed, assignee still A's actor |
| Claimed on both | **halts**, exit 1 | exit 0, later claim wins, earlier dropped |
| Notes written on both | **halts**, exit 1 | **halts**, exit 2 |
| A child created under one parent on both | **halts**, exit 1 | **halts**, exit 2 (`issues` and `dependencies`) |
| A blocker added on A, an unrelated edit on B | merged | merged |
| A blocker added on A while B closes that blocker | exit 0, but the bead stays `is_blocked = 1` and missing from `bd ready` on both Devices until `bd recompute-blocked` | merged, `bd ready` correct |

- The own pull halts on any bead both Devices edited, whatever the fields,
  because bd stamps `issues.updated_at` on every edit. Its error is
  `Error 1105 (HY000): Merge conflict detected, @autocommit transaction rolled back`.
- Label-only edits do not move `updated_at`, so they merge under every
  mechanism.
- bd sync's overwrite leaves one stderr line and nothing in `--json`:
  `Notice: auto-merged issue [115 99 45 …]; assignee, updated_at, started_at settled last-write-wins (the older side's edit was superseded)`.
  The bead id is printed as a list of byte values.
- Child ids are counted per parent, so two Devices each creating the first
  child of one parent both mint `<parent>.1` for two different beads. No
  mechanism settles that.

## 4. The state a halted sync leaves

| | own (exit 1) | bd sync, SQL route (exit 2) | bd sync, CLI route (exit 2) |
|---|---|---|---|
| Merge | rolled back | rolled back | live: `dolt_merge_status.is_merging = 1`, rows in `dolt_conflicts` |
| `dolt_status` | clean | clean | the conflicted tables, status `conflict` |
| `bd list`, `bd ready`, `bd show` | work | work | work |
| `bd create`, `bd update` | work; the Device drifts further ahead | work | fail: `commit write tx: Error 1105 … Merge conflict detected, @autocommit transaction rolled back` |
| The next sync | halts the same way | halts the same way | exit 2 before pulling, `conflicts_preexisting: true` |
| `bd conflicts list` | "No merge conflicts." | "No merge conflicts." | lists the table and bead; `show` prints base, ours, theirs per field |

In every halted state both Devices' commits are intact: the Device is one or
more commits ahead of and behind `sync/main`, and nothing was pushed.

## 5. A sync beside concurrent writers

Device A ran 4 writers looping `bd create --parent <one epic>` then
`bd update --claim`, while a sync cycle ran every 3 s and Device B created a
bead and pushed every 5 s, so that A's pulls were real merges.

| Mechanism | Writes per minute on A | Sync cycles completed | Cycle time, median / worst | Writers |
|-----------|------------------------|-----------------------|----------------------------|---------|
| own, three separate SQL calls | 107 (no pause) | 0 of 18 | 1.4 s / 6.2 s | 7 of 86 creates `already exists` |
| own, one SQL connection | 96 (no pause) | 8 of 13 | 1.7 s / 2.9 s | 6 of 51 creates `already exists` |
| own, one SQL connection | 70 | 34 of 37 | 1.1 s / 2.7 s | no failure |
| own, one SQL connection | 17 | 15 of 17 | 0.9 s / 10.7 s | 1 create `already exists`, 1 create `1213 (40001)` |
| own, three separate SQL calls | 31 | 20 of 21 | 1.0 s / 1.9 s | 1 create `already exists` |
| bd sync, CLI route | 107 (no pause) | 0 of 15, all exit 1 | 2.5 s / 22.9 s | 10 of 94 creates `already exists` |
| bd sync, CLI route | 30 | 1 of 4 (exit 1 once, exit 3 twice) | 38 s / 51 s | 1 create `already exists` |
| bd sync, SQL route | 29 | 0 of 5 (exit 1 three times, exit 3 twice) | 28 s / 32 s | no failure |

- For scale, the real graph's busiest hour in the two days before the run had
  226 Dolt commits (about 4 a minute), and its busiest minute in a week had 54.
- Every failed cycle had one of two causes. `cannot merge with uncommitted
  changes`: a writer's row was SQL-committed but not yet Dolt-committed when the
  pull ran. Or the push was rejected because Device B had pushed since the pull.
  Both leave the Device clean and not merging.
- Every run's final sync, after the writers stopped, exited 0 with an empty
  `dolt_status` and the Device level with the remote.
- Of ADR 0153 (bd-runs-in-dolt-server-mode…) §3's strings, writers saw
  `already exists` (their own concurrent child creates; it appears with or
  without a sync) and `1213 (40001)` once (`serialization failure: this
  transaction conflicts with a committed transaction from another client`).
  That run also matched `indeterminate` once; its full text was not captured.
  `connection refused` and `circuit breaker is open` never appeared. No claim
  failed in any run.
- bd sync exits 1, not 3, when the working set is dirty at the pull: its
  "auto-commit before pull" and the `dolt pull` subprocess are far enough apart
  for a writer to land between them.

**A bare pull needs a commit first.** bd leaves some rows uncommitted in Dolt
after it returns: `bd dep add` leaves the `is_blocked` change on `issues`, and
the real graph showed `config` modified in `dolt_status` when checked. A
`DOLT_PULL` over that fails with `cannot merge with uncommitted changes` every
time, not transiently. `CALL DOLT_COMMIT('-A','--skip-empty',…)` before the
pull clears it, and `-A` honours `dolt_ignore`.

## 6. Cycle time on a graph the size of the real one

| | own | bd sync |
|---|---|---|
| Nothing to pull or push | 0.4 to 0.5 s | 25 s on Device A at 1.6 GB on disk; 11 to 16 s after Dolt's automatic GC shrank it to 268 MB |
| Merging the other Device's edits | 0.7 to 1.6 s | 6 to 10 s on Device B (139 MB) |
| First push of the whole graph | 10 s, 61 MB at the remote | |

The CLI route runs `dolt fsck --quiet` over the store before each push; on
Device A's store that alone took 9 s. The real graph's store is 1.8 GB.

## 7. Recovery by hand

Each path was run on a halted Device B and then synced to Device A. In each,
both Devices' pre-merge commits were still in `dolt_log` on both Devices
afterwards.

- **Rolled back to live.** In one SQL connection:
  `SET @@dolt_allow_commit_conflicts=1; SET @@dolt_force_transaction_commit=1; CALL DOLT_MERGE('sync/main')`.
  The conflict is then in the working set and `bd conflicts list` sees it.
- **Live, resolved.** `bd conflicts resolve <bead> --theirs` (or `--ours`) works
  in server mode. With two tables conflicted it resolves `issues`, reports
  "1 conflict(s) remain", and `bd conflicts resolve --all --table dependencies
  --theirs` finishes and commits the merge. Writes work again at once; the next
  sync pushes and the other Device fast-forwards. The losing side's text is
  still readable: `SELECT notes FROM issues AS OF '<its commit>' WHERE id = …`,
  or `bd history <bead>`.
- **Live, aborted.** `CALL DOLT_MERGE('--abort')` returns the Device to its own
  head, unchanged, with writes working and the divergence still there.
- **The same child id.** Resolve taking the other Device's child, read the
  local one from the pre-merge commit, and `bd create --parent` it again: it
  gets the next free id and both children then reach both Devices. Anything on
  the losing Device that named the old id now names the other Device's bead.

`bd conflicts resolve` picks a whole row. Used on a bead that halted only
because two Devices edited different fields, it discards the losing Device's
field edit; bd sync's own merge would have kept both.

## Open questions / gaps

- A merge across the real graph's 44,288-commit history, and a cycle over a
  real network link, were not timed.
- Equal `updated_at` values on the two Devices (bd declines these to the
  operator) were not produced.
- What a pull does when the two Devices run different bd versions and a schema
  migration travels with it is still the Chart's Not-yet-specified.
- The one `indeterminate` match on a writer during a sync was not captured in
  full, so whether a sync can make a writer's outcome uncertain is not settled.
