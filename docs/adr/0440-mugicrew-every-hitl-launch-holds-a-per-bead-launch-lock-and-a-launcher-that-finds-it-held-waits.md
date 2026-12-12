# Every HITL launch holds a per-bead launch lock, and a launcher that finds it held waits

Status: Accepted
Date: 2026-11-29

Chart mc-gufqi.2 ("A CLI verb launches, reattaches to or resumes a bead's HITL
session on mugicrew's tmux server, with or without attaching, with a clean
environment for the crew session"), grilling bead mc-gufqi.2.5. The research
`docs/research/two-launchers-racing-for-one-bead.md` found that bd's claim and
tmux's duplicate-name refusal do not guard a launch that takes no claim: the
loser of a race for an `in_progress` Errand, Discussion or Checkup deletes the
winner's Drafts before tmux refuses it, and the loser of a race for a Surgery
can read the winner's half-built tree as an orphaned worktree and drop it. Both
races exist between two TUIs; `mugicrew session launch` makes a second launcher
ordinary, and its `--drop-orphan` flag answers the orphan question up front.

## Decision

1. **One per-bead launch lock.** The shared launch package takes it for every
   launch, of every kind, and holds it across the whole decision: the fresh
   read of the bead and of the session list, the choice of reattach, resume or
   launch, the claim, and the start or resume. It has its own lock file, held
   by flock so a launcher that dies releases it. It is not the per-effort
   flock, which means "an AFK effort is live" to its readers.
2. **Released before attaching.** The lock is released once the session is
   started or resumed. An attached verb blocks for the life of the session and
   never holds the lock that long.
3. **A launcher that finds it held waits**, in the verb and in the TUI alike.
   When the holder releases, the waiter re-reads and reports reattached or
   already running. This is what makes the verb idempotent under a race.
4. **The wait is bounded at 60 seconds**, as the land lock's is (ADR 0069
   (mugicrew-one-land-lock…)). Past it the launcher refuses, exit 1 from the
   verb, naming the lock file and that a launch of the bead is still in
   progress. It leaves nothing behind.
5. **`mugicrew checkup` takes the same lock** around its own read, claim and
   start, although it stays off the shared launch path. It launches an
   `in_progress` Checkup without a claim, which is the Draft-deleting race.
6. **An orphaned worktree is dropped only under the lock, after a fresh
   session read**, and only if it is still an orphan. This is one operation of
   the shared package: the verb's `--drop-orphan` and the `y` of the TUI's
   "Drop orphaned worktree?" (ADR 0041 (mugicrew-gone-session…) §3) both call
   it. A tree that is no longer an orphan is not dropped, and the caller
   reports its holder. This replaces the TUI's drop of the tree it read when
   the prompt opened.
7. **The stranded-claim refusal stays.** Under the lock, a bead read
   `in_progress` with no session really has no session here, so the verb
   refuses it as the TUI does. The TUI's row hints still come from its
   snapshot and can lag another launcher's launch until the next refresh; they
   are advisory, and the launch decides on the read under the lock.

8. **A drop holds the lock too.** The shared drop of a HITL session, from the
   TUI's `x` or `mugicrew session drop`, takes the same lock for the whole
   drop and re-reads the bead and its session under it, so a drop and a launch
   of one bead never race.

## Considered options

- **`Start` refuses an existing session name before it deletes Drafts.**
  Smaller, but it only narrows the Draft-loss window and leaves the Surgery
  orphan misread open, the race `--drop-orphan` makes worse.
- **No guard, the gap filed as a Signal.** Rejected: the verb would ship with a
  flag that can force-remove a live session's tree.
- **Refuse when the lock is held.** Rejected: a second call of the verb would
  end in a refusal its caller must retry, not in "already running, exit 0".
- **An unbounded wait.** Rejected: a hung holder would hang every later
  launcher of the bead, and a driver session must never hang forever.

## Consequences

- The TUI's launch changes too: it waits on the lock, and ADR 0107
  (mugicrew-tui-in-flight-bead-actions…) §5's in-flight exemption, which sees
  only one TUI's own launches, is no longer the only thing standing between a
  half-built tree and an orphan prompt.
- `mugicrew checkup`'s behaviour changes only when it races another launcher.
