# ADR 0483: mugicrew A Build withdraws alone, and the FRs it drops become Amendments on its Spec

Status: Accepted
Date: 2026-12-09
Amends: ADR 0044 (mugicrew-pivot-amend-outcome), which said an Amendment keeps the FR's intent and comes only from an amended pivot.
Extends: ADR 0417 (mugicrew-every-defog-close-names-its-outcome…) §4 and ADR 0389 (mugicrew-a-latch-whose-mr-is-closed-or-missing…), which drop a single leaf alone, to a Build.

## Context

Chart mc-3cnhf.83, finished in place by its Survey mc-3cnhf.83.1. Closes bead
lifecycle Gaps entry 13: no door closes a single Build whose work is no longer
wanted, and `withdraw` refuses one. If a Build were simply withdrawn alone, as
a defog bead or a Latch is, the Spec would still ask for its work, and Usopp
judges the effective Spec. The missing FR would come back as a blocking
finding, Usopp would file it as a Critique, and Franky would build it anyway.
A Build does not record which FRs it covers, so the Build alone can't say what
was dropped. Raising a pivot whose `correct` sweep retires the Build would
freeze the Checkpoint and send a plain "we no longer want this" through
Zoro's triage.

## Decision

1. **`mugicrew withdraw <build>` is the one human door**, from the CLI and the
   TUI's withdraw action. The Build closes alone with reason `withdrawn`.
   Builds ordered after it are released (left open, unblocked) and listed in
   the plan before the human confirms, as a Latch withdraw does. The human can
   drop any of them in the same call. The existing in-flight guards apply
   unchanged: a live session refuses, unintegrated commits need `--discard`,
   and the effort tree and branch are removed.
2. **The human names what is dropped.** Either one or more whole FRs by number
   (`--fr <n>`, each checked against the Spec's numbered Functional
   Requirements), or `--no-fr` for a redundant Build whose FRs are covered
   elsewhere. `--why` is required. Dropping part of an FR is a change of
   mechanism and still goes through pivot amend.
3. **Each dropped FR becomes an Amendment on the Spec**:
   `AMENDMENT (<build>): FR <n> — dropped: <why>`. The Amendment is widened to
   "a decision appended to a Spec that overrides one FR: it replaces the FR's
   mechanism while keeping its intent (from an amended pivot), or drops the FR
   (from a Build's withdraw)". Every reader of the effective Spec already reads
   AMENDMENT comments with "latest wins", and a superseding Spec folds them
   in. A new sibling record would have needed teaching to every one of those
   readers.
4. **A dropped FR is neither required nor scope creep.** Code already on the
   branch for it stays. Removing that code is a new FR-level change (a pivot or
   a Signal), not this door.
5. **Open Critiques whose `FR:` line names a dropped FR close in the same call**
   with `withdrawn`, and the plan lists them before confirmation.
6. **Refusals.** The door refuses on an open Landing, a landed Checkpoint, or an
   open pivot (pivot triage owns Spec changes while the Checkpoint is frozen).
   It also refuses when the Build is the last unclosed Build on a Checkpoint
   none of whose Builds was built, and points at `withdraw <checkpoint>`. It is
   allowed while a Review is open. On a Spec-less Checkpoint (Rollback
   successor, Renumber, Surgery) only `--no-fr` is accepted.

## Considered Options

- Withdraw alone with the Spec untouched: defeats itself through the review loop.
- A Build drops only through a pivot's sweep: freezes the Checkpoint and sends
  a human scope call through triage.
- A new `DROPPED` record beside AMENDMENT: same meaning, but every reader of
  the effective Spec would have to learn it.
