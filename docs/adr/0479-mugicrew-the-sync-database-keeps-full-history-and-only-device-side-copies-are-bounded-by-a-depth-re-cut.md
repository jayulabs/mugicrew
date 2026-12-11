# ADR 0479: The sync database keeps full history; only Device-side copies are bounded, by a `--depth` re-cut

Status: Accepted
Date: 2026-12-10

Chart mc-cnt48 (The Bead Graph's Dolt history stays bounded on each Device, in
the backup relay and on the backup remote, without losing the Work log's tamper
evidence). Decided with the human in the prototype session mc-cnt48.5. The
harness, the raw results for both Dolt versions and the report are on the side
ref `refs/mugicrew/prototypes/mc-cnt48`.

## Decision

The sync database on the host (ADR 0437, mugicrew-a-second-device-clones-the-sync-database-over-sql…)
keeps all of main's history, as the backup remote does. Only the Device-side
copies are bounded to a time window: each Device's live store, its backup relay
and its sync relay (ADR 0455, mugicrew-a-backup-push-reads-backup-env-itself…;
ADR 0471, mugicrew-a-sync-dials-its-remote-through-a-sync-relay…). The Chart's
first framing, a bounded sync database too, is withdrawn.

A copy is bounded by a **re-cut**, the only mechanism that keeps main's hashes
(mc-cnt48.2). A re-cut is a `dolt clone --depth N` from a store that holds the
window, swapped in for the old copy. N comes from walking `dolt_log` from main
to the first commit older than the window. Dolt 2.3.4 is enough; nothing
measured differs on 2.5.0.

## Context

Measured on bd 1.3.0 with Dolt 2.3.4 and 2.5.0. The setup was scratch bd
servers for two Devices, mugicrew's relay hops driven by the dolt CLI as
relay.go does, a `file://` backup remote, and a `dolt sql-server` serving the
sync database over remotesapi. History was 30 days of dated commits, with a
7-day window.

What a **shallow sync database** did, on both versions:

- It can't be cloned over remotesapi. `dolt clone --depth` fails with
  `GetCommitParents: Did not find parent Commit in ValueReader`. A plain clone
  succeeds, but the clone's `dolt_log` then fails with the same error. So no
  second Device and no sync relay can be cut from it.
- A Device that was offline longer than its window can't sync back: the relay's
  fetch fails with `fetch failed: early shutdown before all chunks fetched`,
  and the two Devices diverge.
- Syncs inside its window did work: fast-forward, true merge and a held
  conflict.

What a **full sync database** did with bounded Devices and bounded relays, on
both versions:

- A second Device cut with `--depth` from it over remotesapi works, and so do
  sync relay stores cut the same way.
- Fast-forward, a true merge and a conflict hold all work, and both Devices
  converge on one main. The hold's merge rolls back, and its conflict row
  carries `base_id`, so it is classified as an edit on both Devices, not a
  collision.
- A Device offline longer than the other Device's window comes back, merges
  and converges. The bounded Device took in only the 2 commits it lacked, not
  the deep history below its boundary.

## Consequences

Constraints the Spec inherits, all measured:

- **The re-cut is a quiesced, server-stopped swap**, done the way install.md's
  restore drill swaps a clone in: keep `project_id`, start the server, run
  `bd migrate schema`, then `dolt gc`. bd's writes under load, its reads and
  migrate all work on the bounded store. The `dolt_ignore`'d tables (`leases`
  among them) come back empty.
- **A re-cut drops the remotes.** The new clone has only `origin`. The
  `backup_relay` and `sync_relay` remotes and `remotes/backup_relay/pushed`
  must be re-added and fetched. Until then, Unpushed falls back to counting the
  window: an undercount, not a failure.
- **A bounded relay store must be seeded, then gc'd.** Seed it with a `--depth`
  clone of the full-history remote, run `dolt gc`, and use that clone's
  `.dolt/noms` as the store. Without the gc, Dolt refuses it as a `file://`
  remote: `cannot create NBS store for directory containing chunk journal`. A
  server push into an empty store can't seed it from a shallow live store
  (`shallow repository missing chunks`).
- **Both of today's Graph id reads fail on any bounded copy** (ADR 0187,
  mugicrew-a-land-trailer-carries-its-graph…). The stored-root check finds no
  row, and the cold scan errors "shallow clone". A committed row holding the
  Graph id read correctly on every bounded copy. Which read the Spec uses is
  open on the Chart.
- **A re-cut can only be as deep as its source.** Asking for more depth than a
  bounded store holds fails cleanly with `Commit not found ... shallow clone`.
  So a Device re-cuts from its own bounded backup relay store, which the
  measurement confirmed works.
- **The backup remote keeps every commit.** Through a bounded live store and a
  bounded relay, the remote still held all commits and the root. A restore into
  a bounded clone also works, with an equal `bd count`.

## Measured at real scale (2026-12-10)

Prototype mc-cnt48.8 re-cut a reflink copy of this Workspace's backup relay
store on Dolt 2.3.4: 49,389 commits from 2026-09-19 to 2026-12-10, with no merge
commits. The source was a local `file://` store on a btrfs disk. Harness,
raw rows and report are on the same side ref, under
`apps/mugicrew/prototypes/recut-at-scale/`.

| Copy | Commits | `clone --depth` | Peak | Settled | `dolt gc` |
|---|---|---|---|---|---|
| Full history | 49,389 | (plain clone 1.5 s) | | 1.60 GB | 40 s, 3.2 GB peak |
| 7-day window | 1,890 | 15 s | 91 MB | 91 MB | 2 s |
| 14-day window | 5,746 | 41 s | 465 MB | 233 MB | 5 s |
| 30-day window | 7,100 | 54 s | 284 MB | 284 MB | 7 s |

- **The re-cut is cheap.** It takes under a minute for any window up to 30
  days. The copy comes out already compact: `dolt gc` doesn't shrink it.
  Peak disk is at most twice the settled size.
- **Seeding a relay store costs nothing extra.** The gc'd clone's `.dolt/noms`
  is the bounded relay store. A second re-cut from it at the same depth works
  and takes about as long (17, 46 and 65 s).
- **Cost tracks commits, not days.** Each commit costs about 40 to 48 KB, and a
  `--depth` clone takes about 7.5 to 9 ms per commit. This graph's commits are
  bursty: from 1 to 5,159 a day. A 7-day window in mid-October would have held
  about 20,000 commits, about 0.8 GB. A window set in days bounds age, not
  size. The window stays in days anyway, as the Chart's Survey settled: even a
  burst week is half of today's full copy.
- **Regrowth between re-cuts** is about 10 MB a day for a copy fed by fetch (a
  relay, or a synced Device's store), measured as the real 7 days since a cut
  7 days back, and `dolt gc` doesn't change it. A live store written through
  bd grows about three times faster before gc: its chunk journal reached 96 MB
  over 834 commits, about 115 KB a commit. Its auto-gc then moves that into
  oldgen, which keeps it, so a bounded live store regrows at about one day's
  real history a day until the next re-cut.
- **Counting `dolt_log` gets faster.** It takes 1.5 to 2.3 s on full history
  and 0.3 to 0.6 s on any bounded copy.

Not measured: a restore over the network from the backup remote, and
Dolt 2.8.0.
