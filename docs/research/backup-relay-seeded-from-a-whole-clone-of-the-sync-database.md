# Backup relay seeded from a whole clone of the remotesapi sync database

Status: Research (input to the Spec for "mugicrew backup push --force seeds a remotesapi database whose main is only Dolt's empty initial commit", mc-o54p9)
Date: 2026-12-11
Bead: mc-o54p9.4

## Purpose

The sibling research `backup-relay-seed-from-a-destination-holding-only-dolts-empty-starting-commit.md`
(§6, case D) found that a shallow Device can seed a fresh destination only
through a relay store that holds the graph's full history. It tested this with a
`file://` full-history remote. This doc tests the same route with the real
source: a **whole `dolt clone` of a remotesapi sync database** (ADR 0479,
the-sync-database-keeps-full-history…) used as the backup relay's store. It
answers four questions:

1. Does the chain work end to end? The chain is: seed, then the live store's
   server push (`apps/mugicrew/backup/sync.go:131`), then the forced push to a
   destination made by `CREATE DATABASE` only.
2. What credentials and remote config does the relay need for it?
3. How much disk does a whole relay cost next to the bounded one (ADR 0482,
   a-device-s-copies-keep-a-30-day-history-window…)?
4. Is the server push's error text through a running sql-server the same as in
   the in-process `dolt sql` run? This was the sibling doc's first open question.

## 1. Setup

All results are from **dolt 2.3.4**
(`/nix/store/60r5ccfkw8k6q31f8g8qzab72kjjqhkx-dolt-2.3.4/bin/dolt`,
`dolt version` → `dolt version 2.3.4`). Everything ran in a scratch directory
with its own `DOLT_ROOT_PATH`, and the directory was deleted afterwards.

- **Host.** One `dolt sql-server` with `listener` on port 33061 and
  `remotesapi: {port: 50917}`. It serves two databases:
  - `syncdb`, standing in for the sync database. It is a `dolt init` repo with
    commits `c1`…`c5` made over SQL. `dolt_log` shows
    `c5 8jhndqo…`, `c4`, `c3`, `c2`, `c1`, then `Initialize data repository kjf8ukl…`.
  - `graphdb`, standing in for the destination. It was made by `CREATE DATABASE graphdb`.
    `select commit_hash,parents,message from dolt_log` →
    `9t0kq4ko…,"",Initialize data repository`.
  - The user is `mb`/`pw` with `GRANT ALL ON *.*`.
- **Live store.** A shallow Device, cut the way ADR 0482 §6 cuts a second Device:
  - `DOLT_REMOTE_PASSWORD=pw dolt clone --depth 2 --user mb http://127.0.0.1:50917/syncdb live`.
  - Its `.dolt/noms` holds `ghostObjects.txt`.
  - It runs under **its own `dolt sql-server`** on port 33062.
  - Every live-store statement below went through that server. The client
    invocation is the one `bd.DoltSQL` uses (`apps/mugicrew/bd/doltclient.go:59-60`):
    `dolt --host 127.0.0.1 --port 33062 --no-tls -u root -p "" --use-db live sql -r csv -q …`.
- **New commit.** One commit `c6` (`b9tds1u5…`) was made on the live server.
  `dolt_log('main')` then reads `c6, c5, c4`, so `liveDepth`
  (`apps/mugicrew/backup/relay.go:297-310`) would be 3.

The relay steps replay `syncUnder` (`apps/mugicrew/backup/sync.go:98-169`) with
the CLI arguments that `relay.go` builds:
- the seed clone (`relay.go:246-247`)
- `AdoptClone`'s `dolt gc` and the `noms` rename (`relay.go:263-292`)
- `ensureRemote`'s `DOLT_REMOTE('add', …)` (`relay.go:107`)
- the server push `pushCall` (`apps/mugicrew/backup/backup.go:80-82`)
- `ensureClone` (`relay.go:113-135`)
- `destHasBranch` (`relay.go:178-194`)
- `pushDestination` (`relay.go:163-173`)
- `mark` (`relay.go:197-200`)

The only change from today's code is the seed's source and depth. It is a whole
clone of `syncdb`, where today's code makes a `--depth <liveDepth>` clone of the
destination.

## 2. Finding: error text through a running sql-server (the sibling's open question)

Today's seed was replayed with the server push going through the live
sql-server. The seed was `dolt clone --depth 3 --user mb http://…/graphdb`, then
`gc`, then adopt. The seeded store's log is one commit,
`9t0kq4ko… Initialize data repository`. The two outputs, verbatim:

```
error on line 1 for query CALL DOLT_PUSH('backup_relay','main'): Error 1105 (HY000): unknown push error; no common ancestor
error on line 1 for query CALL DOLT_PUSH('--force','backup_relay','main'): Error 1105 (HY000): shallow repository missing chunks to complete push
```

Both exited 1. Dolt's message is the same as in the in-process run
(sibling doc §3). The only difference is that the sql-server client adds the
MySQL error prefix `Error 1105 (HY000): `. `bd.DoltSQL` returns this text as is
(`doltclient.go:68-69`), and `failed` records it after `Scrub`
(`sync.go:172-176`). So what `backup.failed` records holds the prefix. A
matcher keyed on `no common ancestor` or `shallow repository missing chunks`
works for both paths. A matcher keyed on the whole in-process line does not.

## 3. Finding: a whole clone of the sync database as the relay store works end to end

The steps in order, with their output:

1. **Seed.** `DOLT_REMOTE_PASSWORD=pw dolt clone --user mb http://127.0.0.1:50917/syncdb store.seed`
   printed `104 of 104 chunks complete.` and exited 0.
   - `dolt log` in the clone shows `c5 … c1, Initialize data repository`, the full history.
   - The clone's only remote is `origin http://127.0.0.1:50917/syncdb`.
2. **Adopt.** `dolt gc`, then `.dolt/noms` was renamed to `store`. The store
   holds `LOCK manifest oldgen <x>.darc` and **no `ghostObjects.txt`**, so
   `shallow()` (`relay.go:145-148`) is false for it.
3. **Server push through the live sql-server.**
   `CALL DOLT_PUSH('backup_relay','main')` returned
   `0,"To file:///…/relayW/store   8jhndqoc…..b9tds1u5…  main -> main"` and exited 0.
   - The shallow live store fast-forwards the whole store from `c5` to `c6`.
     It sends only `c6`'s chunks, because the store already holds the history
     below.
4. **ensureClone.** The store is not shallow, so this is a plain
   `dolt clone file://…/store clone` (`relay.go:125`).
   - `dolt remote add backup http://127.0.0.1:50917/graphdb`, then
     `dolt pull origin main` printed `Everything up-to-date`.
   - The clone's log is `c6 c5 c4 c3 c2 c1 Initialize data repository`.
5. **destHasBranch.** `DOLT_REMOTE_PASSWORD=pw dolt fetch --user mb backup`,
   then `dolt branch -r`, listed `remotes/backup/main` and `remotes/origin/main`.
   So today's guard (`sync.go:149-156`) **returns `ErrForceRefused` here**. That
   guard is the scope of the sibling Survey (mc-o54p9.1). The forced push below
   is the step after a fixed guard.
6. **Forced push.** `DOLT_REMOTE_PASSWORD=pw dolt push --force --user mb backup main`
   exited 0 with
   `+ 9t0kq4ko…...b9tds1u5… main -> main (forced update)`.
7. **mark.** `dolt push origin main:pushed` printed `* [new branch] main -> pushed`.
8. **Destination check.** The destination's `dolt_log` now reads `c6, c5, c4,
   c3, c2, c1, Initialize data repository (kjf8ukl…)`. That is the sync
   database's full history with the Device's new commit on top. `CREATE
   DATABASE`'s own `9t0kq4ko…` is gone.

So with a whole clone of the remotesapi sync database as its store, the relay
seeds a `CREATE DATABASE`-only destination from a shallow Device. The only
prerequisite is the `destHasBranch` guard change. This is the same result as
the sibling's `file://` case D, now over remotesapi.

## 4. Finding: the route breaks when the sync database is ahead of this Device

The sync database is shared, and another Device may have pushed commits that
this Device has not pulled yet. That case was reproduced as follows:

- `c7 from another Device` (`bli2pr0c…`) was committed on `syncdb`, as a sibling of `c6`.
- A fresh relay store was seeded whole from `syncdb` and adopted as in §3.
  Its `main` is `c7`.
- The live server's push failed, exit 1, with:

```
error on line 1 for query CALL DOLT_PUSH('backup_relay','main'): Error 1105 (HY000): To file:///…/relayV/store
 ! [rejected]            main -> main (non-fast-forward)
error: failed to push some refs to 'file:///…/relayV/store'
hint: Updates were rejected because the tip of your current branch is behind
```

- `CALL DOLT_PUSH('--force','backup_relay','main')` then succeeded:
  `+ bli2pr0c…...b9tds1u5… main -> main (forced update)`. The store's log
  afterwards is `c6 c5 … c1 Initialize data repository`, and `c7` is no longer
  on main.

`syncUnder` makes the plain push (`pushCall`, `backup.go:80-82`). It never
forces the relay push: `SyncForce` forces only the destination push
(`sync.go:67-74`). So this seed fails at `sync.go:131` whenever the sync database
is ahead. The failure is sticky in the same way as the sibling's §4:
`hasChunks()` (`relay.go:139-142`) skips the seed on every later run, so the
store keeps the other Device's main.

Ways to avoid this, none of them chosen here:
- After the seed, reset the store's `main` to the live main's ancestor.
- Force the first server push after a seed. The forced push above shows the
  store accepts it, because the shallow live store and the whole store share
  `c5`.
- Seed only after this Device has synced, so that live main contains sync main.

## 5. Finding: credentials and remote config the relay needs

- **One credential file serves both remotes.** The seed clone dials the *sync*
  database, but `syncUnder` passes `relay.seed` the credentials from `ReadCreds`
  (`sync.go:121-127`). These are `~/.config/mugicrew/backup.env`
  (`apps/mugicrew/backup/creds.go:17-41`). The sync also reads that file
  (`apps/mugicrew/graphsync/sync.go:88`, `:278`), and install.md says the sync
  uses "the backup's `~/.config/mugicrew/backup.env` and the same Dolt user"
  (`apps/mugicrew/docs/install.md:606`). So the one user in `backup.env` needs
  read-to-clone rights on the sync database and push rights on the backup
  destination. If those databases sit on different hosts or under different
  users, the file has no second slot for them.
- **The grant cloning needs** was probed on the scratch host:
  - A user with only `GRANT SELECT ON syncdb.*` failed with
    `rpc error: code = PermissionDenied desc = API Authorization Failure: ro has not been granted CLONE_ADMIN access`.
  - A user with only `GRANT ALL ON graphdb.*` failed the same way (`bk has not been granted CLONE_ADMIN access`).
  - After `GRANT CLONE_ADMIN ON *.* TO ro`, the clone succeeded. `show grants for ro`
    listed `GRANT SELECT ON \`syncdb\`.*` and `GRANT CLONE_ADMIN ON *.*`.
  - A wrong password failed with
    `rpc error: code = Unauthenticated desc = API Authentication Failure: Access denied for user 'mb' (errno 1045)`.
- **Anonymous access is a scratch artifact.** A clone without `--user` succeeded
  only while `root@localhost` had no password. With `ALTER USER root@localhost
  IDENTIFIED BY …` in place it failed with
  `Access denied for user 'root' (errno 1045)`. A real host needs `--user`, and
  `userArgs` (`relay.go:203-208`) already adds it when `backup.env` names one.
- **The seed source's URL.** The seed must get the sync remote's URL, not the
  backup URL that `syncUnder` passes today (`sync.go:99`, `:127`). The graph
  holds it as the Dolt remote `sync`: `SyncRemoteName`
  (`apps/mugicrew/backup/relayapi.go:14`), read with `RemoteByName`
  (`backup.go:37-45`), as `recutSyncRelay` does (`apps/mugicrew/history/bound.go:242`).
- **No new remote on the relay.** The adopted store is bare. The clone's
  `origin` is left behind in the scratch `.dolt/config` that the adopt discards,
  so the store remembers no URL or credential. The relay clone's `backup` remote
  is still set by `pull` (`relay.go:152-158`). The password stays in a child's
  environment only (`passwordEnvOf`, `relay.go:211-216`).

## 6. Finding: disk cost of a whole relay against the bounded one

The scratch graph is too small to measure. `du -sk` gave 32 KB for the whole
store, 64 KB for its clone and 16 KB for the bounded store. So the cost here
comes from the real-scale measures in the ADRs, plus the relay's shape in code:

- **Store.** For this Workspace's graph, ADR 0479 ("Measured at real scale")
  gives full history (49,389 commits) as **1.60 GB** settled, against
  **284 MB** for a 30-day window (7,100 commits). That is about 5.6× more.
  Its `dolt gc` of the full copy peaked at 3.2 GB.
- **Clone.** A whole store is not shallow, so `ensureClone` makes a **plain,
  whole** working clone (`relay.go:125`). The bounded relay makes a
  `--depth 1` clone instead (`relay.go:126-130`). So a whole relay holds the full
  history twice, store plus clone. That is about 3.2 GB against about 0.3 GB
  plus a one-commit clone. This matches ADR 0482 §7, which counts today's
  unbounded install as "2.0 GB store and 3.0 GB relay".
- **Seed traffic.** The seed downloads the full history once over remotesapi.
  The bounded seed takes only `liveDepth` commits.
- **How long it lasts.**
  - Bounding re-cuts the backup relay from its own store whenever its oldest
    commit is older than the window start (`recutRelay`, `history/bound.go:212-234`).
  - The loop runs Bounding when idle and when some copy's oldest commit is
    older than twice the window (ADR 0482 §4).
  - A whole relay's oldest commit is the root, so the relay is due at once. The
    first idle Bounding cuts it back to a shallow 30-day store and a
    `--depth 1` clone.
  - So the extra ~3 GB is held from the seed until the first idle Bounding.
  - After that re-cut the relay is shallow again. That does not matter by then:
    the destination already holds the full history, and later pushes need only
    the new commits.

## Open questions / gaps

- **The sync-ahead case (§4) needs a Spec decision.** The options are: reset the
  store's main after the seed, force the first relay push, or require a sync
  first. No variant was tested with mugicrew's own code, only with the CLI replay.
- **Different hosts or users for the sync and backup databases.** `backup.env`
  carries one user (`creds.go:13`). Whether a live Workspace's real sync database accepts
  the backup user's `CLONE_ADMIN` was not checked, because its host was not
  touched.
- **The real seed time over the network.** It was not measured for a whole clone
  of a ~1.6 GB sync database over remotesapi. ADR 0479 measured only a local
  `file://` plain clone (1.5 s).
- **A Device with no sync remote.** It has no full-history source on hand, and
  this route does not apply to it. The sibling doc's open question on refusing
  or documenting that case stands.
- Only dolt 2.3.4 was tested.
- The `destHasBranch` guard was not changed for this run (§3 step 5). The end to
  end result assumes the sibling Survey's fix.
