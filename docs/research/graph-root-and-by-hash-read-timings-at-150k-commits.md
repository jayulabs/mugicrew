# Which Bead Graph root and by-hash reads stay cheap at about 150k commits

Status: Research (input to the Spec of "Reading the Bead Graph's identity stays fast and reliable at any history size", mc-9kmxj)
Date: 2026-12-09
Bead: mc-9kmxj.2 (prototype; harness and raw results on `refs/mugicrew/prototypes/mc-9kmxj`, under
`apps/mugicrew/bd/PROTOTYPE-graph-root-timing/`)

## Question

On Dolt 2.5.0 through bd 1.3.4's `bd sql`, how long does each candidate read of the Bead Graph's root
commit take on a graph of about 150k commits, and which grow with history? The Chart settled on a
persisted root confirmed by a by-hash lookup; this picks that lookup and checks whether any read with
nothing stored is cheap enough to replace it.

## Setup

- Dolt 2.5.0 and bd 1.3.4 (the reported versions, from the Nix store), bd in server mode, on a throwaway
  graph that was wiped afterwards.
- Synthetic linear history. Each commit inserts a ~300-byte row and updates one of 5k rows. Measured at
  1,076 / 10k / 50k / 100k / 152.5k commits (30 MB / 0.3 / 1.6 / 3.2 / 5.2 GB under `.beads/dolt`).
- **Cold**: the sql-server was just restarted (the OS page cache was not dropped; that needs root).
  **Uncapped**: mariadb client, no read deadline. **Via bd sql**: what mugicrew runs, subject to bd's 10 s
  pool read deadline (docs/research/bd-sql-read-timeout-source-and-per-call-override.md).
- 3 cold and 3 warm uncapped runs, plus 5 warm `bd sql` runs, for each read at each size. One 8-core
  machine with a local disk.

## Results (median seconds)

| Read | 1k | 10k | 50k | 100k | 152.5k |
|---|---|---|---|---|---|
| Today's scan, `dolt_commit_ancestors WHERE parent_hash IS NULL`, cold | 0.038 | 0.16 | 0.86 | 1.85 | **2.74** |
| same, warm via bd sql | 0.19 | 0.22 | 0.39 | 0.59 | **3.09** |
| `dolt_log ORDER BY date LIMIT 1`, cold | 0.036 | 0.19 | 0.95 | 2.14 | **3.41** |
| same, warm via bd sql | 0.19 | 0.21 | 0.31 | 0.45 | 0.60 |
| `dolt_commits WHERE commit_hash = '<root>'`, cold | 0.015 | 0.015 | 0.014 | 0.015 | 0.014 |
| `dolt_commit_ancestors WHERE commit_hash = '<root>'`, cold | 0.015 | 0.016 | 0.016 | 0.014 | 0.015 |
| `HASHOF('<root>')`, cold | 0.017 | 0.014 | 0.016 | 0.014 | 0.019 |
| `dolt_log('<root>')`, cold | 0.015 | 0.019 | 0.014 | 0.014 | 0.018 |
| any by-hash read above, warm via bd sql | 0.17–0.21 | 0.18–0.21 | 0.19–0.21 | 0.18–0.20 | 0.18–0.34 |

The `bd sql` floor of ~0.2 s is bd's process start and connection setup, not the query.

**A hash that is no commit of this graph** (what a re-init or a different graph looks like) is also flat at about
15 ms for all four by-hash reads, but each answers it differently:

- `dolt_commits` / `dolt_commit_ancestors WHERE commit_hash = ...`: zero rows, exit 0.
- `HASHOF(...)`: exit 1, `Error 1105 (HY000): invalid ref spec`. That's the same text a malformed hash gets.
- `dolt_log('...')`: exit 1, `Error 1105 (HY000): target commit not found`.

## Findings

1. **Every read with nothing stored grows linearly with history.** Both today's scan and `dolt_log ORDER BY
   date LIMIT 1` reached about 3 s cold at 152.5k commits here. The report saw 6.5–9.4 s for the scan on its
   own 3.2 GB graph, so the gap is the machine and disk, not the query. `dolt_log ORDER BY date` is no
   cheaper than the scan (slower cold) and also trusts commit dates. **No read with nothing stored holds
   at this size**, so the persisted root stays, as the Survey settled.
2. **Every by-hash read is flat**: about 15 ms server-side from 1k to 152.5k commits, cold or warm, hit or
   miss. The one fixed cost through `bd sql` is bd's ~0.2 s startup.
3. **The check to name in the Spec:**

       SELECT parent_hash FROM dolt_commit_ancestors WHERE commit_hash = '<stored root>'

   - exactly one row with a NULL `parent_hash`: the stored hash is a commit of this graph *and* its root;
     use it.
   - zero rows (exit 0): not a commit of this graph (a re-init), so rescan.
   - a non-zero exit: the read failed; that's a different case from a miss.

   It's preferred over `dolt_commits` by hash, which proves the commit is in this graph but not that it's the root. It's also preferred over
   `HASHOF` and `dolt_log(<hash>)`, which report a miss as a failed query (exit 1), so the caller would have to
   match error text to tell "different graph" from "read failed".
4. **The cold scan stays the risk.** It's linear in history, so it has no fixed bound under bd sql's 10 s
   cutoff. The one scan that runs when nothing is stored still needs the lifted timeout or retry the
   Survey settled.

## Limits

- Linear history only. A real graph synced between Devices has merge commits, which add rows to
  `dolt_commit_ancestors` and make the scan longer. The by-hash point lookups shouldn't change.
- Cold means a fresh server process, not a cold OS page cache. Absolute times are this machine's; the shape
  (linear vs flat) is the result that carries over.
