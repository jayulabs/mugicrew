# ADR 0445: mugicrew sync runs its own commit, pull and push, and halts on any bead both Devices edited

Status: Accepted
Date: 2026-11-29

Chart mc-wuaek.2 (a Bead Graph cloned and synced between Devices through a
named Dolt remote). Decided with the human in the prototype session
mc-wuaek.2.3, from the measurements in
`docs/research/two-clone-sync-beside-writers-and-conflict-states.md`.

## Context

The Chart's Survey left the mechanism of `mugicrew sync` open: wrap
`bd sync --remote sync` if it authenticates and runs beside a live loop,
otherwise run our own `DOLT_PULL` and `DOLT_PUSH`. Run on two scratch clones of
a real-sized graph, the two behave very differently:

- Our own cycle takes about 1 s and completed 34 of 37 times beside writers at
  17 times the real graph's busiest hourly rate. `bd sync` takes 11 to 50 s on
  a store that size and completed 1 of 9 times at a lower rate.
- Our own pull halts whenever both Devices edited the same bead, even in
  different fields, because bd stamps `updated_at` on every edit. The halt is
  rolled back: the Device is clean and keeps working.
- `bd sync` merges field by field and settles a contested field
  last-write-wins. A close is undone by a later claim made on the other Device,
  and one of two claims is dropped, with exit 0 and one stderr line.
- `bd sync` sends no remote user. It authenticates only if a user param is
  written by hand into the remote's entry in Dolt's `repo_state.json`.
- On this graph `bd sync` leaves a conflict live in the working set, where
  every `bd create` and `bd update` on the Device fails until it is resolved.

## Decision

1. **`mugicrew sync` does not wrap `bd sync`.** One cycle is, in a single SQL
   connection to the graph's sql-server: `CALL DOLT_COMMIT('-A','--skip-empty',…)`,
   `CALL DOLT_PULL('--user',<user>,'sync','main')`,
   `CALL DOLT_PUSH('--user',<user>,'sync','main')`. The user comes from
   `DOLT_REMOTE_USER` and the password from the sql-server's environment, as
   for the backup push (ADR 0367, a-bead-graph-backs-up-off-machine-by-dolt-push…).
   (Amended by ADR 0453, mugicrew-sync-rename-wraps-bd-rename…: a `DOLT_FETCH`
   and a write of the remote's changed `child_counters` rows come first.)
2. **The commit comes first.** bd leaves rows uncommitted in Dolt (`bd dep add`,
   config writes), and a pull refuses to merge over them.
3. **A pull that merged anything is followed by `bd recompute-blocked`.**
   Without it a bead whose blocker closed on the other Device stays hidden from
   `bd ready` on both.
4. **A merge conflict is the conflict hold.** The pull runs without
   `dolt_allow_commit_conflicts`, so Dolt rolls the merge back. mugicrew never
   leaves a conflict live in the working set and never settles one by
   last-write-wins in this phase.
5. **Two failures are transient, not holds:** `cannot merge with uncommitted
   changes` (a writer landed between the commit and the pull) and a push
   rejected as behind (the other Device pushed first). Both leave nothing
   behind and are retried on the next tick.

## Considered Options

- **Wrap `bd sync` with the hand-set user param.** Fewest holds. Rejected: it
  overwrites silently, which is worse than a hold while one person works two
  Devices; it rarely completes while sessions write; and it depends on a file
  bd does not manage.
- **Our own cycle, falling back to bd's merge when it halts.** Fast, with few
  holds. Rejected for this phase: it inherits the silent overwrites and the
  hand-set param, and it is the most code. The cross-Device merge policy is
  phase 4 of the Initiative.

## Consequences

- Editing one bead on two Devices between syncs holds dispatch on the Device
  that syncs second, even when the edits do not overlap. Labels are the
  exception: label-only edits merge.
- Two Devices that each create a child under the same parent mint the same
  child id for different beads. This halts, and recovery re-creates one child
  under a new id.
- A halted Device keeps accepting writes, so it drifts further from the remote
  until the human recovers it.
- Recovery by hand is possible with existing tools and keeps both Devices'
  commits: re-run the merge with conflicts allowed, then `bd conflicts
  resolve`. That verb picks a whole row, so it discards the losing Device's
  edit to that bead.
