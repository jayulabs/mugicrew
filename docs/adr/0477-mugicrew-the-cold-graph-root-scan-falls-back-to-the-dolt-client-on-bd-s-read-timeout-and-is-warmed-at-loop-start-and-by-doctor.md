# ADR 0477: The cold Graph root scan falls back to the dolt client on bd's read timeout, and is warmed at loop start and by doctor

Status: Accepted
Date: 2026-12-09

Chart mc-9kmxj (reading the Bead Graph's identity stays fast and reliable at any
history size), grilling mc-9kmxj.6.

## Context

The Bead Graph root is stored per clone in `<BEADS_DIR>/mugicrew-graph-root` and
checked once per process with a by-hash lookup. That lookup takes about 15 ms at
any history size. When nothing is stored, or the check misses, a full
`dolt_commit_ancestors` scan has to run, and the scan grows linearly with
history. It took about 3 s at 152.5k commits on this machine and 6.5–9.4 s on
the reporter's
(docs/research/graph-root-and-by-hash-read-timings-at-150k-commits.md). A warm
Dolt cache barely helps. bd's pool read timeout cuts any `bd sql` read off at
10 s, and in bd 1.3.4 no single call can lift it
(docs/research/bd-sql-read-timeout-source-and-per-call-override.md). The
sql-server's own read timeout is 8 h. A scan that always runs past 10 s would
leave a Landing pending, or a Draft MR retrying, forever.

## Decision

1. **The cold scan goes around bd only on a timeout.** The scan runs through
   `bd sql` first. If that fails with bd's pool read timeout (stderr carries
   `i/o timeout` or `invalid connection`), the same query runs again through
   the `dolt` CLI client against bd's sql-server port. That is the route the
   backup already takes, and there the server's limit applies instead of bd's.
   Any other `bd sql` failure, and any failure of the `dolt` client, returns
   the retryable root-read error. The by-hash check never falls back: it always
   goes through `bd sql`.
2. **One seam for the dolt client.** The "query bd's sql-server through the
   `dolt` client" function now private to `backup/` moves into `bd/`, and the
   backup and the root scan both call it. `bd/` stays the only package that
   reaches the Bead Graph's server. The rule "single shell-out choke point"
   gains this second way out, which only these two callers use.
3. **Lazy stays authoritative, with two warms.** `GraphID` reads, checks and
   fills the stored root on first use, as before. On top of that:
   - **Loop start** runs a best-effort warm that never blocks. A failure is
     logged and the loop carries on, so the cold scan usually runs before any
     Landing or Draft MR needs it.
   - **mugicrew doctor** reports when no root is stored or the stored root
     doesn't confirm, and `--fix` runs the scan (with the fallback) to fill it.
   - Nothing warms after a sync pull or a restore. The per-process check already
     catches a re-init, and a restore that loses the file rescans on the next
     read.

## Considered options

- **Rely on the loop tick and the retryable error alone.** Rejected: this only
  works when the scan sometimes finishes under 10 s. Past that, the Landing
  stays pending forever.
- **Accept the gap and document a manual scan.** Rejected: on a large graph,
  every new clone or re-init would need a human to step in.
- **Wait for an upstream bd fix** (read `PoolReadTimeout` on the CLI path, or a
  `bd sql` timeout flag). Out of our hands, so it isn't relied on. If it ships,
  the fallback can be retired.
- **Always scan through the dolt client.** Rejected: `bd sql` is the normal
  route and succeeds on most graphs, so the fallback covers only the case bd
  can't.

## Consequences

- The `dolt` CLI client sets no short read deadline of its own: the research doc
  `dolt-cli-client-read-deadline-on-long-queries.md` verified it at Dolt 2.3.4
  and 2.5.0, so the fallback's premise holds.
- The loop and doctor both need `dolt` on PATH for the fallback. doctor already
  checks for `dolt`.

## Amendment: the scan seeds a committed row, and the stored file is retired

ADR 0480 (mugicrew-the-graph-id-is-read-from-a-committed-row…) reads the Graph
id from a committed row in `mugicrew_graph`. The cold scan and its dolt-client
fallback (§1–2) now run only to seed that row on a store that holds the root.
The loop-start warm and `doctor --fix` (§3) seed the row. The per-clone file
`mugicrew-graph-root` and its by-hash confirmation give way to the row, checked
by hash against the root only where the store is not shallow.
