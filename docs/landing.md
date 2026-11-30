# Rebasing and landing

## Rebasing an open Chart or Checkpoint

```bash
mugicrew rebase <chart-or-checkpoint-id>
```

Files a requested rebase that puts the open container's branch onto current
mainline (pinned at filing; under gitlab or push, the fetched remote main). It refuses
(exit 1, files nothing) on a missing, closed, landed or branchless target or
another kind. It files nothing and exits 0 when the container is already on
mainline or a rebase is already open. Under gitlab it warns about an open MR.

## Landing lineage branches

`lineage sync` and `lineage install` print a `lineage/<src>-<hash>` branch cut
from `main`. Land it with:

```bash
mugicrew land-lineage <branch>
```

It fast-forwards `main` onto the branch under the same land lock every other
land takes, so it never races one, and keeps the branch's `Lineage:` trailer,
which the next merge takes its base from. It prints the landed sha and deletes
the spent branch. It refuses a dirty `main` checkout and any branch that isn't
one `Lineage:` commit on top of `main`. Don't land a lineage branch with a
bare `git merge --ff-only`.

Under `land_strategy = "gitlab"` it lands through the Forge instead: it checks
the project's squash settings, fetches the Forge's `main`, runs the same
refusals against it, pushes the branch and opens a squash MR whose title and
description are the commit's own subject and body (no `Tip:` or `Graph:`), then
prints the MR's URL and exits. A re-run reuses the open MR. A human merges it;
nothing watches it, and the local branch is kept. "Byte-for-byte" holds only
when the Forge's `main` doesn't move and nobody edits the squash message;
otherwise only the `Lineage:` value survives (amends ADR 0119 per ADR 0210).
lineage's own `git merge --ff-only` hint would diverge local `main` here, so
land through mugicrew.

On a lineage merge conflict, follow lineage's README resolve recipe, but
replace its final `git merge --ff-only lineage/resolve-<app>` (keep the
`git switch main` before it, so the branch isn't checked out when it's deleted):

```bash
git switch main && mugicrew land-lineage lineage/resolve-<app>
```

### Before a Publish

Overlay built up on `main` doesn't reach the published Stock until it is
Promoted (root ADR 0095). Before `lineage publish mugicrew`, run:

```bash
lineage promote mugicrew        # prints stock/mugicrew and "next: lineage sync mugicrew"
lineage sync mugicrew           # prints a lineage/stock/mugicrew-<hash> branch
mugicrew land-lineage <branch>
```

`promote` prints `nothing to promote` and writes nothing when the Stock is
already current, so the routine is safe to repeat. If it says
`stock/mugicrew is ahead of its last sync`, run `lineage sync mugicrew` and
land that branch first, then promote.

## The push strategy

Under `land_strategy = "push"` a Landing composes and gates like `local`, then
lands on the git remote's main without a Merge Request (ADR 0456,
mugicrew-push-is-a-third-land-strategy…). Local main is never ahead of the
remote's. Each tick:

1. fetch the remote's main and build on the fetched tip;
2. compose the squash and run the land gate on that tip;
3. `git push` the squash, plain and never forced, with prompts disabled;
4. only after the remote accepts, fast-forward local main.

mugicrew never pushes a commit it did not just compose. A nested repo pushes to
its own remote. The push is read from git's exit code and porcelain status, under
the land lock with a 30 s deadline (ADR 0452,
mugicrew-a-push-land-reads-its-outcome…).

| Outcome | What happens |
| --- | --- |
| accepted | local main fast-forwards, the Landing closes `landed: <sha>` |
| moved base (remote main moved) | fetch, fast-forward, re-compose, re-gate and push again, within the gated sequence's 3 attempts; then the Landing stays open for the next tick. A real conflict on the new tip is the ordinary `obsolete: conflict` |
| no answer (unreachable remote or refused credential, or a push killed at its deadline) | the Landing waits, see below |
| refused by the remote (hook, protected branch, no write permission) | `obsolete: push refused` and a hold, see below |

### A remote that gives no answer

The Landing stays open, retries every tick with no limit, and never counts toward
the failing pause: an offline Device builds and integrates but does not land, and
lands again by itself when the remote returns. It logs one `land.no_answer` warn
when it enters the wait (the remote, the stage `fetch` or `push`, git's stderr
verbatim, and `killed` for a push past its deadline) and marks the Landing's body
with the line `No answer: logged`; the first tick that gets an answer drops the
line. An unreachable remote and a refused credential read the same, and stderr is
never parsed. The TUI row keeps `landing` with the qualifier `remote not
answering`, and doctor WARNs for each such Landing. A Rollback's revert push waits
the same way; `mugicrew land-lineage` prints the failure and exits non-zero.

### A push the remote refuses

The Landing closes `obsolete: push refused` and holds its container on a Hold
Errand whose key line is `Push refused: <remote>` and whose body carries the
remote's reason and git's stderr. A Rollback is held the same way. Nothing can
probe a remote's hook without pushing, so the hold has no clearing check: fix what
the remote refused, then close the Errand and a new Landing spawns. If the fix was
not real, that Landing is refused again and files a fresh hold related to the
closed one. The hold closes `obsolete:` when the container closes.

### Rollback and lineage

A Rollback builds its revert on the fetched tip and pushes it before local main
moves, waiting or held as a Landing is. `mugicrew land-lineage` fetches, pushes its
one commit to the remote's main, then fast-forwards local main; it prints the
failure and exits non-zero rather than waiting.

### Where main is brought current

Under `push` a Device fetches main at the loop start, every Landing and Rollback
tick, a direct Spec's anchor, the Chart gate, a nested Checkpoint's cut,
`mugicrew rebase`, `land-lineage`, and before Signal accept, pivot escalate and
Surgery cut a branch. A fetch site that gets no answer carries on with local main
and logs one `mainline.fetch_failed` warn per loop run; a stale base is cured at
land time. Local main ahead of or diverged from the remote is an error at every
site: loop start refuses and names the by-hand push (see
[install](install.md#push)), and a Landing takes the ordinary `land.failed`.
`mugicrew probe` and `locate` read the fetched tracking ref and fall back to
local main with a warning. Another Bead Graph's lands are ignored as under
gitlab (a trailer stamped with another `Graph:` id), and a foreign-only match holds
the container on a foreign-land Errand. There is no post-land Renumber and no
Remnant: the compose on the fetched tip sees the remote's files.

Under `gitlab`, Signal accept, pivot escalate and a fresh Surgery fetch the
Forge's `main` before they spawn or cut, in the child's repo for a nested
container, and fail when the fetch fails (no answer, a refused credential, main
ahead or diverged), spawning and cutting nothing; `local` fetches nowhere.
