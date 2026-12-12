<!-- hand-kept · summarises ADR 0005 (the pivot), ADR 0043 (pivot raise contract and Checkpoint gate), ADR 0044 (the amend outcome and its AMENDMENT comment), ADR 0045 (concurrent pivots: one FR, one pivot), ADR 0018 and ADR 0019 (critiques as Checkpoint members), ADR 0059 (Drafts), ADR 0088 (this doc's split), ADR 0499 (`after: build`), ADR 0507 (`before: build`) -->

# Checkpoint rules

Shared by every crewmate working a Checkpoint (review, build, conflict, pivot).
A Checkpoint is the container of a Spec's Builds on its branch
checkpoint/<checkpointID>; find its id from your bead's parent membership edge
unless your prompt names it. In the commands below, <your bead id> is the bead
your prompt names as yours. Every bead you create is a Draft, as your prompt's
Drafts block says.

## The effective Spec

The Spec a Checkpoint implements is its **effective** Spec: the Spec body plus
its comments (bd show <specID> prints both). A comment

    AMENDMENT (<pivot>): <FR> — <decision> — rejected: <options>

overrides the FR it names; with several for one FR, the latest wins. An amended
FR is settled: build, review and resolve it as amended. Code matching an amended
FR is conformant; never file or re-raise the stale FR's wording against it. A
Critique that copies an amended FR already carries the decision: build that.

A withdrawn Build's drop form is another Amendment:

    AMENDMENT (<build>): FR <n> — dropped: <why>

A dropped FR is settled and not required: never file or re-raise it as missing,
never flag code built for it as scope creep. Code already built for it stays.

## Filing a Critique

A Critique is a defect on the Checkpoint's code, fixed test-first by Franky. It
is a `kind:critique` member of the Checkpoint:

    bd create --type task --labels kind:critique,drafted-by:<your bead id> -s deferred --no-inherit-labels --parent <checkpointID> \
      --deps discovered-from:<your bead id> \
      --title "<what's wrong>" --description "<the defect, where it is, and how to fix it>"

If it fails with *already exists* or *1213*, re-run the same create: nothing was written, and the retry gets a fresh ID.

`--no-inherit-labels` is MANDATORY: without it the Critique inherits
kind:checkpoint and routes to the wrong owner. A Critique carrying a pivot's
refiled FR takes `--deps discovered-from:<pivotID>` instead: the pivot is its
raiser.

## Raising a pivot

A pivot says the **Spec itself is wrong** for one FR: following it as written
cannot yield a correct slice. Code that doesn't do what the effective Spec says
is a Critique, not a pivot. One FR maps to one pivot, so check the open pivots
first:

    bd dep list <your bead id> --direction=up -t discovered-from --json  # yours, if a prior run already raised
    bd dep list <checkpointID> --direction=down -t blocks --json  # open kind:pivot rows are the Checkpoint's pivots

- **Merge.** An open (or `deferred` Draft) pivot in either list already names
  the SAME FR → comment your evidence on it and mark yourself a raiser of it
  (Go keys on this edge):

      bd comments add <pivotID> "<your evidence>"
      bd dep add <pivotID> <your bead id> -t discovered-from

- **Raise.** None does → raise your own pivot, an offshoot (NOT a Checkpoint
  member):

      bd create --type task --labels kind:pivot,drafted-by:<your bead id> -s deferred --no-inherit-labels \
        --deps discovered-from:<your bead id> \
        --title "<FR>: <what's wrong>" \
        --description "FR: <the one FR it concerns>. Evidence: <why the Spec is wrong as written>"

Raise one pivot per distinct wrong FR. Go sees a pivot discovered-from your
bead, freezes the Checkpoint (the pivot blocks it until it closes) and closes
your bead `pivoted: <pivot>` in the same publish as your Drafts. Never
improvise a redesign for that FR; your prompt says what you do next.

A **Errand raiser** differs: an Errand stuck on a wrong FR stays stuck, claimed and
open, and is never closed `pivoted:`. It holds the Checkpoint's land, and its
step still has to happen. Its pivot is `discovered-from` the Errand, and the pivot
is paired with a Critique carrying the Ask, which is the refile that an effort
raiser's unfinished FR would otherwise get.

On a pivot's confirm or escalate, Zoro also puts to the human each open Errand
blocked by one of the Checkpoint's Builds (an `after: build` Errand), beside the
Errands that hold the Checkpoint's land. An adopted one is re-declared in the
corrected Spec with an `after: build <work>` line. The sweep releases it until the
corrected slice re-adds its edges.
A held Errand whose `blocks` dependents include a Build of the Checkpoint gated Builds
(`before: build`, which implies `before: land`, so it is listed with no new source):
an adopted one is written with `before: land` and `before: build <work>` naming the
corrected Spec's decision that now needs it, plus its `after: build` line if it had
one, and the escalate evidence names it. The sweep closes the old Builds obsolete and
their edges go with them. ADR 0507 (a-before-build-errand-gates-every-build-…) records
`before: build`.

A Signal reroute raises a pivot too, but Go closes the Signal `rerouted: <ids>`
in the publish (not `pivoted:`), and the pivot is caused-by the Signal. The
pivot's **Ask Critique**, the Critique discovered-from it, carries the Signal's
Ask. Zoro rewrites or closes it on dismiss (the dismiss refile), comments
`AMENDMENT (<pivot>): …` on it on amend, and the sweep closes it obsolete on
confirm or escalate. The Signal is never reopened.
