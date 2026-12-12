# ADR 0505: An Errand bound to a Checkpoint runs in a detached tree of its branch

Status: Accepted
Date: 2026-12-11
Amends ADR 0113 (mugicrew-task-production-and-ordering-against-checkpoint-lands) §2 (a free-standing Errand may now carry a binding to a Checkpoint, still never as a member) and ADR 0499 (mugicrew-an-errand-ordered-after-build-waits-on-every-build…) §6–7 (the pivot and respin re-point the binding).

Chart "An Errand can run on a Checkpoint's branch".

## Context

Errands were kept out of Checkpoints because they change the external world, not the code. Yet a human wants to do manual validation or a dry run of a new procedure against a Checkpoint's integrated work before it lands. Done by hand, that means checking out `checkpoint/<id>` in a worktree, which makes integrate **Held**. Brook's guide runs at the repo root and reads the Checkpoint's code only through `git show`.

## Decision

1. **Binding is an opt-in link, not membership.** A `checkpoint:<id>` label on the Errand binds it to that Checkpoint. The Errand stays free-standing (ADR 0113 §2): a member could not be ordered `after: land` or `after: build` (bd forbids an edge to its parent), and an open member would keep the Checkpoint from draining. Ordering is not read as binding: an unbound `before: land` Errand keeps running at the repo root.
2. **Binding and ordering are independent.** Any combination of `before: land`, `after: land`, `after: build` and `after: <Errand>` may sit beside a binding, or none at all.
3. **Filing.** A Spec `## Errands` entry may carry `on: checkpoint`, which Zoro resolves to his own Checkpoint at slicing. The line is stripped like the ordering lines, and it is allowed on an adopted `errand: <id>` entry. `mugicrew errand new` gains `--on <checkpoint>`, which refuses a bead that is not an open Checkpoint. Charting sessions file before the Checkpoint exists, so they bind only through the Spec line.
4. **The tree.** At each launch or resume of a bound Errand, Go cuts a detached tree at the Checkpoint branch's current tip, using the land-tree cut so a `repo =` child is covered. The guide runs there, is told the path and the sha, makes no commits, and the tree is removed with `--force` when the session ends. A detached tree holds no branch, so integrate is never Held. A resume after more Builds have integrated sees the newer tip; the guide re-runs every Check anyway.
5. **The bound Checkpoint is gone at launch.** If it landed, the guide runs at the repo root and one note says so. If it closed without landing, the launch is refused, naming the Checkpoint and its close reason.
6. **Pivot and strand re-point the binding.** A confirmed or escalated pivot re-declares a bound Errand in the corrected Spec with `on: checkpoint`, as it re-declares `after: build` (ADR 0499 §6). A respin re-binds it to the respin Checkpoint. An offshoot or a drop leaves the binding pointing at a closed Checkpoint, so the launch refuses it (§5).
7. **Stuck raise.** The guide's pivot/Critique raise targets the bound Checkpoint, else the held one (the Checkpoint blocked by the Errand). When they differ, the bound one wins: the failing code is in its tree.

## Considered Options

- **Membership.** Rejected for the reasons in §1, which ADR 0113 already gave.
- **Binding derived from ordering** (a held Checkpoint, or one whose Builds block the Errand). Rejected: it silently changes every existing before-land Errand, including pure external steps.
- **A body fact line or a `related` edge as the carrier.** Rejected for a label: Go reads labels everywhere and never reads an Errand's body, and re-pointing is a remove plus an add.
