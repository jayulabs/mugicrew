# Dolt CLI reads of an empty initial commit on a fetched remote ref

Status: Research (input to the `backup push --force` structural guard Spec, mc-o54p9)
Date: 2026-12-11
Bead: mc-o54p9.3

## Purpose

`mugicrew backup push --force` refuses when the destination has a `main`
(ADR 0496 (backup-push-force-only-seeds…) §1). The guard is
`relay.destHasBranch` (`apps/mugicrew/backup/relay.go:175-194`), called from
`sync.go:149-156`. It fetches the destination into the relay clone and checks
`dolt branch -r` for `remotes/<dest>/main`. A remotesapi database made by
`CREATE DATABASE` already has a `main` holding Dolt's initial commit, so the
guard refuses to seed it. The Chart settled on a structural replacement: `main`
has exactly one commit, that commit has no parent, and its tree holds no tables.
The message is not consulted and only `main` is checked.

This doc covers four questions about the dolt CLI, run in the relay clone after
`dolt fetch <dest>`:

- which commands read the parent count of the remote `main` and whether its root
  holds any table;
- which spelling of the ref each command accepts;
- whether those reads are stable across the Dolt versions the Workspace pins;
- whether `dolt init`'s starting commit matches `CREATE DATABASE`'s, so that
  tests can build the destination with `dolt init`.

## 1. Pinned Dolt version

- The root `flake.nix:223-225` puts `dolt` in the devShell from the same nixpkgs
  as beads. The root `flake.lock:77-83` pins nixpkgs at rev
  `e554fab72f81915600f3f449b786fd9af40439a5`.
- `apps/mugicrew/flake.lock:23-27` pins the same rev. `apps/mugicrew/flake.nix`
  does not mention a dolt package.
- The pinned output:
  - `dolt version` gives `dolt version 2.3.4` (binary
    `/nix/store/60r5ccfkw8k6q31f8g8qzab72kjjqhkx-dolt-2.3.4/bin/dolt`).
  - `nix eval --raw github:NixOS/nixpkgs/e554fab7…#dolt.version` gives `2.3.4`.
- **Finding:** the Workspace pins one Dolt version, 2.3.4. Every result below
  comes from that binary, so "stable across the pinned versions" means stable on
  2.3.4. Nothing here was run against any other version.

## 2. Experimental setup

These are scratch reproductions with dolt 2.3.4 in `/tmp`, none in the repo.

- The server was `dolt sql-server --port 33911 --remotesapi-port 50071 --host 127.0.0.1`.
  On it ran `CREATE DATABASE nb; CREATE DATABASE nb2;`, then
  `CREATE USER bk IDENTIFIED BY 'pw'; GRANT ALL ON *.* TO bk;`.
- The clone stood in for the relay clone:
  - `dolt init`, a table `t`, and commit `c1`;
  - `dolt remote add dest http://127.0.0.1:50071/nb`;
  - `DOLT_REMOTE_PASSWORD=pw dolt fetch --user bk dest`, which exits 0. This is
    the same fetch shape as `relay.go:179-180`.
- After the fetch, `dolt branch -r` prints `remotes/dest/main`. That is why
  today's guard refuses a fresh `CREATE DATABASE` destination.
- `dolt log remotes/dest/main` shows one commit with message
  `Initialize data repository`.

## 3. Ref spelling: `remotes/<dest>/main` vs `<dest>/main`

Each read accepts a different set of spellings:

| Read | `remotes/dest/main` | `dest/main` |
|---|---|---|
| `dolt_log('…')` table function | works | works |
| `SHOW TABLES AS OF '…'` | works | works |
| `hashof('…')` | `invalid ref spec` | works |
| `dolt_hashof_db('…')` | `invalid ref spec` | works |
| `dolt ls <ref>` | `invalid ref spec` | works |
| `dolt log <ref>` (CLI) | works | — |

- **Finding:** a guard that mixes these reads should spell the ref
  `<dest>/main`. The `remotes/` prefix fails in `hashof`, `dolt_hashof_db` and
  `dolt ls`.
- `dolt_remote_branches` lists the ref by its full name, `remotes/dest/main`,
  along with its hash, committer and message.

## 4. Parent count

Run with `dolt sql -r csv -q` in the clone (a full, non-shallow clone):

- `select count(*) from dolt_log('dest/main')` gives `1`.
- `select parents from dolt_log('dest/main','--parents')` gives `""` (empty: no
  parent).
  - For comparison, `dolt_log('main','--parents')` on the clone's own two-commit
    `main` gives `d1aq7hk5…` and then `""`.
- `select * from dolt_commit_ancestors where commit_hash = hashof('dest/main')`
  gives one row with `parent_hash` NULL and `parent_index` 0. It returns NULL,
  not `''`: `select parent_hash is null, parent_hash='' …` gives `true,` (a NULL
  comparison).

### 4a. A shallow relay clone hides the parent from `count(*)`

The relay clone is a `--depth 1` clone whenever the relay store is shallow
(`relay.go:126-130`). To test that case, the destination `nb` was given two more
commits (`a`, `b`). Then a `dolt clone --depth 1` of it was taken, `dest` was
added, and the clone fetched:

- `select count(*) from dolt_log('dest/main')` gives `1`, although `main` has
  three commits.
- `dolt log --oneline -n 3 dest/main` prints only `nkv2cp51… b`.
- `select parents from dolt_log('dest/main','--parents')` gives
  `s1hf5be1t2p8p1irktnjii9d3hke8csu`. The parent hash is reported even though the
  commit is a ghost.
- `dolt_commit_ancestors … where commit_hash=hashof('dest/main')` errors:
  `Commit not found. You are using a shallow clone which does not contain the
  requested commit. Please do a full clone.`

**Finding:** "exactly one commit" cannot be read as
`count(*) from dolt_log(...) = 1`. In a shallow relay clone that count is 1 for
any `main` whose history is cut at the clone's depth, so the guard would wrongly
treat a real backup as a seedable one. The read that works in both full and
shallow clones is the `parents` column of `dolt_log('<dest>/main','--parents')`:
one row with `parents = ''` means one commit with no parent. A `main` with one
parentless commit has a log of exactly one row, so "one commit" and "no parent"
are then the same check. `dolt_commit_ancestors` fails outright in a shallow
clone, so it is not usable here.

## 5. Whether the root holds any table

These ran on the `CREATE DATABASE` destination after the fetch:

- `SHOW TABLES AS OF 'dest/main'` returns only the header (no rows).
- `dolt ls dest/main` prints `No tables in sq279ubjolagid3ugdi6lsnkd821ptv7`.
- `select dolt_hashof_db('dest/main')` gives `vt5n73lho7q40t91ucetlr9qv4eqhasl`.
- `information_schema.tables AS OF …` errors:
  `AS OF not supported for database information_schema`.

`SHOW TABLES` and `dolt ls` miss system tables stored in the root. In a
`dolt init` repo:

- After `create table z` + commit, then `drop table z` + commit,
  `dolt_hashof_db('main')` gives `vt5n73lho7q40t91ucetlr9qv4eqhasl`, the same as
  an empty root.
- After `insert into dolt_ignore values ('foo%', true)` + commit:
  - `dolt_hashof_db('main')` gives `9nq5hq3n7j8shudtudmehccclr9pvbcu`, which is
    different;
  - `SHOW TABLES AS OF 'main'` is empty;
  - `dolt ls main` prints `No tables in r1fbhnj5…`;
  - only `dolt ls -a main` lists `System tables: dolt_ignore`.

**Finding:** two reads answer "no tables":

- `SHOW TABLES AS OF '<dest>/main'` returning no rows (or `dolt ls`) covers user
  tables only. A root that holds only system-table rows (`dolt_ignore`, and by
  the same mechanism presumably `dolt_schemas`/`dolt_procedures`, not tested)
  passes as empty.
- `dolt_hashof_db('<dest>/main') = 'vt5n73lho7q40t91ucetlr9qv4eqhasl'` is
  stricter. It matches only a root whose content equals the empty root, and that
  includes a root whose tables were all dropped.

The hash comparison relies on a constant whose stability across Dolt versions is
untested (see gaps). It worked in the shallow clone too:
`dolt_hashof_db('dest/main')` gives `vtmb3jie…` (non-empty, with table `k`).

## 6. `dolt init` vs `CREATE DATABASE` starting commit

| Origin | commits on `main` | message | root `dolt_hashof_db` | commit hash |
|---|---|---|---|---|
| `CREATE DATABASE nb` (remotesapi server) | 1, parents `""` | `Initialize data repository` | `vt5n73lho7q40t91ucetlr9qv4eqhasl` | `sq279ubj…` |
| `CREATE DATABASE nb2` (same server) | 1 | (same) | `vt5n73lho7q40t91ucetlr9qv4eqhasl` | `228rc9nu…` |
| `dolt init` (`init1`) | 1 | `Initialize data repository` | `vt5n73lho7q40t91ucetlr9qv4eqhasl` | `b5ufgfe6…` |
| `dolt init --name x --email x@y` (`init2`) | 1 | (same) | `vt5n73lho7q40t91ucetlr9qv4eqhasl` | `gr59uvic…` |

**Finding:** on 2.3.4 the two starting commits are structurally the same: one
commit, no parent, the same empty root hash, and the same message. Only the
commit hash differs, because it covers author and time. A test can therefore
build the "fresh destination" with `dolt init` and the guard's structural checks
will see it exactly as they see a `CREATE DATABASE` database. Tests must not
compare commit hashes.

The `CREATE DATABASE` commit's author is the server process's global dolt config
user (`beads <beads@localhost>` here), not a fixed identity. This is one more
reason the message and author are not part of the check.

## 7. Absent destination branch

In the clone, `select count(*) from dolt_log('nope/main')` errors with
`branch not found: nope/main`. When the destination has no `main`, the
structural reads fail instead of returning zero rows. The guard should keep
today's `dolt branch -r` or `dolt_remote_branches` presence check first
(`relay.go:183-193`) and run the structural reads only when `main` is present.

## Open questions / gaps

- **Version stability:** only dolt 2.3.4 is pinned (§1), and only 2.3.4 was run.
  Whether the empty-root hash `vt5n73lho7q40t91ucetlr9qv4eqhasl` and the
  `--parents` column shape hold in other Dolt versions (or after a storage-format
  change) is not established by any primary source here. A guard that relies on
  the constant should get a test that derives it from a fresh `dolt init` on the
  pinned binary, rather than hard-coding it untested.
- Whether `dolt_schemas` / `dolt_procedures` rows, like `dolt_ignore` rows, leave
  `SHOW TABLES` empty was inferred from the same mechanism and was not run.
- The choice between `SHOW TABLES AS OF` (user tables only) and the
  `dolt_hashof_db` empty-root compare (exact) is a Spec decision. The Chart says
  "holds no tables", and both satisfy that literally.
- A pushed destination fetched into a shallow relay clone was the only shallow
  shape tested. A destination with an unrelated history (no shared commits with
  the relay store) fetched into a shallow clone was not tested.
