# ADR 0453: mugicrew sync --rename wraps bd rename with a subtree walk and repairs, and every sync takes the remote's child counter

Status: Accepted
Date: 2026-11-29

Chart mc-wuaek.2 (a Bead Graph cloned and synced between Devices through a
named Dolt remote). Decided with the human in the prototype session
mc-wuaek.2.10. Confirms ADR 0451 (mugicrew-a-child-id-minted-on-two-devices-is-accepted…)
§5 and adds a step to the cycle of ADR 0445 (mugicrew-sync-runs-its-own-commit-pull-and-push…) §1.

## Context

ADR 0451 decided `mugicrew sync --rename <id>` on the untested assumption that
`bd rename` of the local child followed by a pull merges clean. It was run on
two scratch clones of one Dolt remote (bd 1.3.0, Dolt 2.3.4). The harness, its
results and a demo are on `refs/mugicrew/prototypes/mc-wuaek.2`, under
`apps/mugicrew/prototype-sync-rename/`.

Measured:

- **The base case merges clean.** Both Devices mint `<parent>.1`; the halted
  Device runs `bd rename <parent>.1 <parent>.2` and syncs. Both children reach
  both Devices with their own title, labels, dependencies and comments.
- **Unequal child counts still halt.** bd keeps one `child_counters` row per
  parent. When the two Devices filed a different number of children under the
  parent, that row conflicts after the rename, and no bead is in conflict. It
  did so in all four unequal cases tried. Writing the remote's value over the
  local row before the pull merged clean in every case.
- **A low counter is harmless.** `bd create` mints one past the higher of the
  counter and the highest existing child (counter 2 with children up to `.5`
  minted `.6`; counter 40 minted `.41`).
- **`bd rename` renames one bead.** A container's children keep `<old>.N`,
  though their parent edge follows. The merge is still clean, and the children
  then read as children of the other Device's bead. Renaming bead by bead
  converges in either order, and each bead's own counter row follows it.
- **`bd rename` rewrites** the id, the bead's own labels, comments and
  dependencies, dependencies pointing at it, its lease, a wisp's dependency on
  it, and the id in other beads' title and description, `<old>.N` prefixes
  included.
- **It misses** labels on other beads (`drafted-by:<old>`), the id in any
  comment text, in any close reason, in the bead's own description and notes,
  and the bead's earlier rows in `events`. Events are local to a Device, so
  after the merge they show as the other Device's bead's history.
- **It does not check the new id.** It accepts an id under another parent or a
  top-level id and leaves the parent edge where it was.
- **It cannot share a transaction with the sync.** It is its own process and
  leaves `labels`, `dependencies` and `comments` uncommitted in Dolt. Beside
  four live writers it succeeded first time; the sync after it took six tries
  on the known `cannot merge with uncommitted changes` transient.
- **The collision can be told apart by diff.** After a fetch, a bead that
  `dolt_diff` from the merge base shows as added on both local main and
  `remotes/sync/main` is an id minted twice. One shown as modified on both is a
  bead both Devices edited.

## Decision

1. **The verb stands.** `mugicrew sync --rename <id>` is the recovery, and
   install.md keeps the by-hand steps only as a fallback.
2. **Every sync takes the remote's child counter.** The cycle of ADR 0445 §1
   gains two steps in front, in the same connection: `DOLT_FETCH`, then for each
   `child_counters` row that `remotes/sync/main` changed since the merge base,
   write the remote's value over the local one. A counter never holds a sync by
   itself, and a rename that stopped before its sync is finished by any later
   sync.
3. **A conflict in `child_counters` alone is transient,** not a hold. It means a
   writer filed a child between the counter write and the pull. The next tick
   retries.
4. **The verb computes the new id.** It is the parent's id and one past the
   highest direct child on local main and on `remotes/sync/main`, and past both
   counters. The verb refuses an id that the diff of the Context does not show
   as minted twice.
5. **The verb renames the subtree bead by bead, deepest first, the collided
   bead last,** one `bd rename` each. The collision stays listed until the last
   step, so a re-run after an interruption picks up the same id and the beads
   still to rename.
6. **The verb repairs what `bd rename` leaves,** for each renamed bead:
   - labels on other beads that end in the old id;
   - the old id in comment text, close reasons and the bead's own description,
     notes, design and acceptance criteria, matched as a whole id (not followed
     by a letter or digit);
   - the bead's rows in the local `events` table.
7. **Then it renames the local branches and syncs,** as ADR 0451 §5 says. If
   beads edited on both Devices are also in conflict, the rename is kept, the
   sync hold stands on those beads alone, and the verb says so.
8. **`mugicrew sync --conflicts` lists a collided container once,** by its top
   id, with the count of beads under it.

## Considered Options

- **By-hand steps only.** Rejected: a container needs one rename per bead plus
  the repairs, and a missed child merges clean and silently wrong.
- **The counter write only inside `--rename`.** Rejected: a rename interrupted
  before its sync would leave a hold that lists no bead, which needs a third
  hold wording and a verb that runs with no collision to name.
- **Raise the counter to the higher of the two sides after the merge.** Not
  needed: `bd create` already mints past the highest existing child. A raise
  written before the merge brings the conflict back.
- **Repair only the labels and events.** Rejected: a close reason or comment
  naming the old id would point a reader at the other Device's bead.
- **Rename the collided bead first.** Works too. Rejected because the collision
  then leaves the list after the first step, and an interrupted run has
  children that no list names.

## Consequences

- A Device's counter can sit below its highest child after a sync. An id is
  reused only if every child at or above the remote's counter was deleted.
- The repairs write to `labels`, `comments` and `issues` in SQL, since bd has
  no verb for them. They add no bd event.
- Not measured: an interruption between two renames of one subtree; a collided
  container whose other-Device twin also has children; the counter write beside
  live writers under the same parent.
- Text outside the graph that names the old id is not repaired: mugicrew's own
  event log, commit messages, and notes on other Devices' unsynced beads.
