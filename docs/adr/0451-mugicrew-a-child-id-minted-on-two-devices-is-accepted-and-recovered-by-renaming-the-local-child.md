# ADR 0451: A child id minted on two Devices is accepted, made rare by syncing at launches, and recovered by renaming the local child

Status: Accepted
Date: 2026-11-29

Chart mc-wuaek.2 (a Bead Graph cloned and synced between Devices through a
named Dolt remote). Decided with the human in the grilling session
mc-wuaek.2.8. Amends ADR 0446 (mugicrew-a-sync-hold-stops-dispatch-only…) §4
and §8, and adds sync triggers to those the Chart's Survey settled.

## Context

bd mints a child's id from a per-parent counter (`child_counters`), so two
Devices that each create a child under one parent between syncs both mint
`<parent>.N` for two different beads. Every sync mechanism halts on it
(`docs/research/two-clone-sync-beside-writers-and-conflict-states.md` §3).
Top-level ids are random and never collide.

The human's goal for this phase is to work on several Devices at once, each in
a different region of the graph, with one Device running the loop. Facts found
in the session:

- The Device stamp keeps another Device's launches and dispatches off a
  stamped Chart or Checkpoint, and so off most of their children.
- An Initiative has no branch and is never stamped. Triage, offshoot and phase
  Signals, Errands, Pivot escalations, respins and the loop's own Specs and
  Checkpoints all take its next `<initiative>.N`. A loop on one Device and a
  triage on another is enough to collide.
- Some mugicrew verbs file a child under a stamped container without a launch:
  the rebase request, a Surgery joining a Checkpoint, `mugicrew pivot raise`,
  the triage reroute and a hand-run `mugicrew reconcile`.
- As the Survey left it, a Device that is not running the loop syncs only when
  the human types `mugicrew sync`.
- `bd rename <old> <new>` rewrites a bead's id together with its references,
  dependencies, labels, comments and events. The research doc's by-hand
  recovery did not use it.

## Decision

1. **The collision is accepted in this phase, not prevented.** It halts the
   sync and puts the Device under a sync hold. Nothing is lost.
2. **An Initiative stays shared.** It is never stamped, and any Device may file
   under it. A region that belongs to one Device is a stamped Chart or
   Checkpoint only.
3. **A Device syncs at the points where ids are minted, loop or not.** Beside
   the loop's start, stop and timer:
   - before every TUI HITL launch;
   - after a HITL session ends and its Drafts publish;
   - before each CLI verb that files a bead;
   - on the same timer of about 5 minutes whenever the TUI is open.

   A transient failure never blocks the launch or the verb. A conflict shows
   the hold; the launch still proceeds, as ADR 0446 §2 allows.
4. **The verbs that file a child under a container refuse on another Device's
   stamp,** with the launch refusal's one-line why: the rebase request (TUI and
   CLI), Surgery join, `mugicrew pivot raise`, the triage reroute and a
   hand-run `mugicrew reconcile`. A `bd create --parent` typed by hand is not
   guarded; install.md warns against it under a container another Device
   stamped.
5. **The Device under the hold renames its own child.** The other Device's
   child keeps the id, because it has already reached the remote.
   - `mugicrew sync --conflicts` lists a collision as its own kind, with both
     beads' titles.
   - `mugicrew sync --rename <id>` renames the local child, and its subtree if
     it has one, to the next id free on both sides, renames the local effort
     and container branches that carry the old id, then syncs.
   - It refuses while a session is live on the bead or its subtree.
   - This replaces ADR 0446 §4's "the verb refuses to resolve it and points to
     install.md's by-hand steps".
6. **The hold names the case separately.**
   - Tab bar: `sync held: 1 id minted on two Devices · mugicrew sync --conflicts`.
     A hold with both kinds gives both counts.
   - Doctor: `sync hold since 14:05: mc-x.5 names a different bead on this Device and another. Dispatch is held. List: mugicrew sync --conflicts. Rename this Device's: mugicrew sync --rename mc-x.5.`

## Considered Options

- **mugicrew mints child ids itself, partitioned per Device (`bd create --id`).**
  The only prevention by construction. Rejected: it changes the id shape across
  the graph and misses the raw `bd create --parent` lines in session prompts.
- **Create, push at once, and re-mint on a rejected push.** Prevents the
  collision before anything names the id. Deferred to phase 2 of the
  Initiative, where the remote-refereed claim builds the same rejected-push
  handling.
- **Stamp an Initiative to a Device.** Rejected: the human could not triage
  into it from another Device, a routine refusal traded for a rare hold.
- **Refuse filing under an Initiative on a Device not running the loop.**
  Rejected: it blocks triage on the second Device, which is the phase's point.
- **Recover by taking the other Device's child and re-creating the local one
  from the pre-merge commit.** The research doc's path. Kept only as the
  by-hand fallback: it drops the local child's events, and a container with
  children needs the whole subtree re-created.
- **The human picks which Device's child keeps the id.** Rejected: the remote's
  child may already be named by branches and beads on a third Device.
- **The rename only prints the branches that carry the old id.** Rejected: a
  leftover `chart/<old>` branch would silently attach to the other Device's
  bead of that id.

## Consequences

- Whether `bd rename` followed by a pull merges clean is not measured,
  including whether the two `child_counters` rows then conflict. A prototype
  decides between the rename verb and the by-hand fallback in install.md.
  (Measured by ADR 0453, mugicrew-sync-rename-wraps-bd-rename…: it merges clean
  once the counter row is taken from the remote, and the verb stands.)
- The syncs of §3 cannot be atomic with the create. A collision is still
  possible when two Devices file under one parent within the same second or
  while one is offline.
- An offline Device files children it cannot push. Each one under a shared
  parent may need a rename when it returns.
- A raw `bd create --parent` in a session prompt runs after that session's
  pre-launch sync and before its post-publish one, so a long HITL session is
  the widest window.
