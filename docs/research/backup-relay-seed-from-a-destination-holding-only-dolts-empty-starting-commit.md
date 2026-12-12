# Backup relay seed from a destination holding only Dolt's empty starting commit

Status: Research (input to the Spec for "mugicrew backup push --force seeds a remotesapi database whose main is only Dolt's empty initial commit", mc-o54p9)
Date: 2026-12-11
Bead: mc-o54p9.2

## Purpose

Find out whether the backup relay's seed (`relay.seed`) breaks when the backup
destination's main holds only the empty starting commit that `dolt init` or
`CREATE DATABASE` leaves, and the live store is a `--depth` (shallow) copy. If it
breaks, find the step of `syncUnder` where it fails. Then say what a fresh Device
with a shallow graph needs instead, and whether a whole (non-shallow) live store is
affected.

All Dolt behaviour below is from **dolt 2.3.4** (`dolt version` →
`dolt version 2.3.4`, `/nix/store/60r5ccfkw8k6q31f8g8qzab72kjjqhkx-dolt-2.3.4/bin/dolt`),
run in a scratch directory with the scripts described in §2.

## 1. The code path under test

- `syncUnder` runs in this order (`apps/mugicrew/backup/sync.go:98-169`):
  1. `ensureRemote` (`:117`).
  2. If the relay store has no chunks, it runs `seed` (`:120-130`). It reads
     credentials only when `LiveShallow` (`:122-126`).
  3. The **server's push** `CALL DOLT_PUSH('backup_relay','main')` (`:131-133`,
     `pushCall` at `backup.go:80-82`).
  4. `Unpushed` (`:134-140`).
  5. `ensureClone` (`:146`).
  6. With `--force`, the `destHasBranch` guard (`:149-157`).
  7. `pushDestination` (`:158`), then `mark` (`:161`) and the fetch (`:164`).
- `seed` (`relay.go:227-257`):
  - It returns at once when the store has a `manifest` (`hasChunks`, `relay.go:139-142`).
  - A whole live store gets an empty directory and nothing else (`:231-232`).
  - A shallow live store gets a `dolt clone --depth <liveDepth>` of the
    **destination** (`:242-247`). `liveDepth` is `count(*) from dolt_log('main')`
    on the live server (`:297-310`). The clone is then adopted as the store
    (`AdoptClone`, `:253`; gc, rename `.dolt/noms`, write `oldest`, `:263-292`).
  - The only fallback to an empty store is a clone error containing `contains no Dolt data` (`:248-249`).
- `shallow()` checks for `ghostObjects.txt` in the store (`relay.go:145-148`).
  `ensureClone` uses a `--depth 1` clone only when the store is shallow (`:125-130`).

## 2. Reproduction

The scratch graph is a `dolt init` repo plus `c1`…`c5`, pushed whole to a `file://`
remote `full`. `live` is `dolt clone --depth 2` of `full`:
- `dolt log --oneline` shows `c5`, `c4` only.
- `live/.dolt/noms` holds `ghostObjects.txt`.

There are two kinds of destination:
- **file://** (`dest`): a separate `dolt init` repo pushed to an empty `file://` path.
  - `dolt log --oneline` → `2pvtlf7… Initialize data repository`.
- **remotesapi** (`graphdb`): `CREATE DATABASE graphdb` on a `dolt sql-server --remotesapi-port`.
  - `select commit_hash, parents, message from dolt_log` → `dic77lko…,"",Initialize data repository`.
  - `information_schema.tables` count for `graphdb` → `0`.

The scripts replay the `syncUnder` steps by hand with the dolt CLI. They run in this order:
- `relay.seed`'s exact clone args.
- `dolt gc` and the `noms` rename.
- `dolt remote add backup_relay file://<store>`.
- The server push as `dolt sql -q "CALL DOLT_PUSH('backup_relay','main')"`.

The server push ran in-process (`dolt sql`), not through a running sql-server for
the live store (see Open questions).

## 3. Finding: a shallow live store breaks at the server's push (sync.go:131)

**The seed clone succeeds.** For both destination kinds, `dolt clone --depth 2 <dest> store.seed`
exits 0:
- file://: `cloning file:///…/dest`, exit 0.
- remotesapi: `DOLT_REMOTE_PASSWORD=pw dolt clone --depth 2 --user mb http://127.0.0.1:50917/graphdb store.seed`, exit 0.

The clone's log is the one commit, `Initialize data repository`. The error text is
not `contains no Dolt data`, so `relay.go:248` does not take the fallback, and
`AdoptClone` makes this unrelated commit the relay store. The adopted store has
`LOCK manifest oldgen <x>.darc` and no `ghostObjects.txt`. A depth greater than
the destination's history yields the whole one-commit history, so the store is
not shallow by `relay.go:145-148`.

**The server's push then fails.** The command and its output, verbatim:

```
CALL DOLT_PUSH('backup_relay','main')
error on line 1 for query CALL DOLT_PUSH('backup_relay','main'): unknown push error; no common ancestor
```

Both destination kinds give the same output. In `syncUnder` this is step 3
(`sync.go:131-133`). It returns `failed(trigger, err)`, which records
`backup.failed`. Steps 4 to 7 never run.

Two further results:
- **`--force` doesn't reach its guard.** With `mugicrew backup push --force` the
  same step fails first, because `force` only applies from `sync.go:138` on. The
  `destHasBranch` guard that the sibling Survey changes (`:149-157`) is never
  reached on a shallow Device. Changing the guard alone does not make the
  install.md recipe work for a bounded graph.
- **Forcing the relay push doesn't help either.**
  `CALL DOLT_PUSH('--force','backup_relay','main')` gives
  `shallow repository missing chunks to complete push`. The store lacks every
  commit below the live boundary, and those commits are ghosts in the live store.

## 4. Finding: the failure is sticky

After the failed push the store still has its `manifest`, and its only commit is
`Initialize data repository` (a clone of the store shows `2pvtlf7… Initialize data repository`).

On the next run `hasChunks()` is true, so `sync.go:120` skips the seed and the
server push fails again with the same `no common ancestor` (rerun output identical).
Every hourly loop push records `backup.failed` until a human deletes the relay.

Deleting the relay is the documented reclaim (`apps/mugicrew/docs/install.md:454`).
The next push then re-seeds from the same destination and fails the same way.

## 5. Finding: treating "only the empty starting commit" like "no Dolt data" does not work either

The bead suggested this fix. It would send `relay.go:249` to an empty store
directory. The results:
- A shallow live store pushing into an empty `file://` store:
  `CALL DOLT_PUSH('emptyrelay','main')` →
  `shallow repository missing chunks to complete push`.
- The `contains no Dolt data` fallback is exactly this case. `dolt clone --depth 2`
  of an empty dir prints `clone failed; remote at that url contains no Dolt data`,
  and the same push then fails.

This matches ADR 0479 (the-sync-database-keeps-full-history…), which says that a
server push into an empty store "can't seed it from a shallow live store
(`shallow repository missing chunks`)". It also matches
`docs/research/dolt-shallow-clone-gc-and-archive-for-a-bounded-store.md` §3
("A fresh backup destination cannot be seeded from a shallow store") and §9.2.
install.md:454 already says "a backup remote with no data yet has nothing to
seed from".

So today, on a shallow Device, neither an empty destination nor one holding only
the empty starting commit can be seeded through the relay. They fail at
different messages but at the same step (`sync.go:131`).

## 6. Finding: even a well-seeded relay can't seed the destination from a shallow pipeline

**Case C.** The relay store was seeded from the full-history remote instead:
`dolt clone --depth 2 file://…/full`, gc'd, adopted. The store then has
`ghostObjects.txt`. The steps after that:
- The live store got a new commit `c6`. The server push succeeded:
  `vlmn3v03…..l9q9gt3h…  main -> main`.
- `ensureClone`'s `dolt clone --depth 1` of that store holds only `c6`.
- `dolt push --force backup main` to a `dolt init`-only `file://` destination fails with
  `shallow repository missing chunks to complete push`.

**Case D**, the only route that worked. The relay store was a **whole** clone of the
full-history remote (`dolt clone file://…/full`, gc'd, adopted). The steps after that:
- The shallow live store's server push succeeded (`vlmn3v03…..l9q9gt3h… main -> main`).
- A whole `dolt clone` of the store held `c6 c5 c4 …`.
- `dolt push --force backup main` to a `dolt init`-only destination succeeded:
  `+ 1gitih18…...l9q9gt3h… main -> main (forced update)`.

So to seed a destination, the relay's clone needs the graph's **full history**:
- The destination lacks every ancestor, so any ghost in the pushing clone fails the push.
- A full-history copy comes only from a full-history source, never from the
  shallow live store or from the destination being seeded.
- ADR 0479's title says the sync database keeps full history, and the experiment
  used a `file://` full-history remote in the sync database's place.

Not tried: a whole clone of a remotesapi sync database used as the relay store.

## 7. Finding: a whole live store is not affected by the seed

For a whole live store, `seed` only creates an empty directory (`relay.go:231-232`)
and never clones the destination. Replayed against a `dolt init`-only destination:
1. The server push into the empty store succeeded: `* [new branch] main -> main`.
2. `ensureClone`'s whole clone and `dolt pull origin main` succeeded: `Everything up-to-date`.
3. `dolt fetch backup` then `dolt branch -r` listed `remotes/backup/main` and
   `remotes/origin/main`. So `destHasBranch` returns true, and `--force` stops at
   `ErrForceRefused` (`sync.go:154-155`). That is the guard the Spec changes.
4. Without `--force`, `dolt push backup main` gives
   `unknown push error; no common ancestor` at `pushDestination` (`sync.go:158`).

So on a whole Device the only blocker is the `destHasBranch` guard (mc-o54p9.1's
scope). Once the guard accepts the empty starting commit, the forced push from the
whole clone is the same kind of push that succeeded in case D.

## 8. What a fresh shallow Device needs instead

These are the options the evidence leaves open. None was chosen here, per the
Chart's "Not-yet-specified".

- **Never adopt the destination's empty starting commit as the relay store.** The
  seed must detect it (structurally, as the Chart settled: one parentless commit
  with no tables) and refuse with a clear error. The alternative is the sticky
  `no common ancestor` failure (§3, §4).
- **Re-routing to an empty store is not a fix.** It fails at the same step with
  `shallow repository missing chunks` (§5).
- **A shallow Device can seed the destination only if the relay holds full history.**
  That means a whole clone of a full-history source (case D, §6). On a Device with a
  sync remote that would be the sync database (ADR 0479). This contradicts the
  relay's bounded shape: `seed` cuts the relay at the live depth, and the History
  window bounds copies (ADR 0482, a-device-s-copies-keep-a-30-day-history-window…).
- **Or document the limit instead of seeding.** The first push to a fresh
  destination is then made from a whole graph, by the restore-drill style hand
  steps or on a whole Device. A shallow Device's relay is then seeded from that
  destination as today. install.md:454 already says an empty backup remote has
  "nothing to seed from"; the "Seeding a remotesapi destination" and "First push"
  sections (install.md:338-389) say nothing about bounded Devices.

## Open questions / gaps

- The server push ran in-process (`dolt sql -q "CALL DOLT_PUSH(...)"` in the live
  directory), not through the bd-managed sql-server. It is the same stored
  procedure, but the experiment does not prove the server gives byte-identical
  error text.
- Whether a sync remote (remotesapi, full history per ADR 0479) works as the relay's
  full-history seed source over remotesapi was not tested, and neither was how
  much disk a whole relay costs at the graph's real size.
- Whether a fresh shallow Device without a sync remote should get any seeding route
  at all, or a refusal plus documentation, is a Spec decision.
- Only dolt 2.3.4 was tested. The prior research notes v2.8.0 tolerates more
  boundary shapes (`dolt-shallow-clone-gc-and-archive-for-a-bounded-store.md` §2).
  `no common ancestor` and `ErrShallowPushImpossible` were not re-checked on 2.8.0.
