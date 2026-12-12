# ADR 0482: A Device's copies keep a 30-day History window, bounded by one verb that the loop runs only when idle

Status: Accepted
Date: 2026-12-10
Amended by ADR 0503 (backup-push-force-seeds-a-destination-whose-main-is-only…) (§1: a --force seed on a bounded Device holds the relay whole until the next idle Bounding).

Chart mc-cnt48 (The Bead Graph's Dolt history stays bounded on each Device, in
the backup relay and on the backup remote, without losing the Work log's tamper
evidence). Decided with the human in the grilling session mc-cnt48.6. Builds on
ADR 0479 (mugicrew-the-sync-database-keeps-full-history…), whose mechanism is a
`dolt clone --depth N` swapped in for the old copy.

## Decision

1. **One window, 30 days by default.** The live store, the backup relay and the
   sync relay all keep the same History window, a Workspace setting that
   defaults to 30 days. The backup remote and the sync database keep all
   history. At about 600 commits a day and 41 KB each, a copy settles near
   0.7 GB, against 2.0 GB today and about 9 GB more a year. ADR 0479
   (mugicrew-the-sync-database-keeps-full-history…), section "Measured at real
   scale", has since measured it: a 30-day window held about 7,100 commits and
   settled at 284 MB, against 1.60 GB for full history. Commits are bursty, from
   1 to 5,159 a day, so a window set in days limits a copy's age, not its size.
   The window is long enough to read a month of
   history locally (`bd history`, `dolt_diff`); sync needs none of it, because
   the full sync database serves a Device back from past its window.
2. **One verb does Bounding: `mugicrew history bound`.** In order, it runs a
   backup push, re-cuts the backup relay and the sync relay (when configured)
   from their own stores, then swaps in a re-cut live store cut from the
   backup relay, with the server stopped. The relays go first because a re-cut
   can only be as deep as its source.
3. **The live-store swap can be rolled back.** The old store is moved aside,
   not deleted. The new one starts, passes `bd migrate schema`, matches the old
   `bd count`, and gets its relay remotes and pushed mark back. Only then is the
   old store deleted. On any failure the old store is swapped back and the
   failure is recorded for doctor.
4. **The loop runs it, only when idle and due.** On the same tick as the hourly
   backup push, the loop runs the verb when no session is live and some copy's
   oldest commit is older than twice the window. Each copy therefore varies
   between one and two windows. The loop never pauses dispatch to make room. An
   overdue copy is doctor's to report, and a human may run the verb at any time.
5. **No Dolt bump.** Everything measured works on 2.3.4.
6. **A restore and a second Device clone bounded from the start.** The restore
   drill (ADR 0369, mugicrew-the-restore-drill-clones-the-pushed-backup…) and
   the second-Device clone (ADR 0437, mugicrew-a-second-device-clones-the-sync-database…)
   take `--depth`. The source may not be walkable over SQL, so the depth starts
   as a generous guess (the window times 1,000 commits a day). The clone is then
   walked, and if its oldest commit is newer than the window's start it is
   re-cloned at double the depth. The next due Bounding trims it to the window.
   How such a copy reads its Graph id is decided separately, in the grilling
   "How the Graph id is read on a store bounded to a window".
7. **No one-time reclaim.** An existing install's first due Bounding is the
   reclaim of its 2.0 GB store and 3.0 GB relay. It runs at once and takes one
   longer server stop, which the release notes say.

## Considered Options

- **Bounding inside backup push or sync.** Those verbs could bound their own
  relays, but they run while sessions are live and can't stop the server for
  the live store. Rejected for one code path.
- **A verb only, run by hand.** Rejected: bounding would depend on someone
  remembering, and the store would grow back.
- **A fixed calendar cadence.** Rejected for 2× hysteresis, which paces itself
  from the window.
- **A relay window longer than the live store's.** It buys nothing, because the
  backup remote holds everything.
- **A restore or second Device that clones full and is bounded afterwards.**
  Rejected: it pulls a year's 9 GB onto a laptop only to drop most of it.
- **Forcing Bounding on a busy loop by draining dispatch.** Rejected: a late
  Bounding costs a few hundred MB, and a drain costs the crew's throughput.
