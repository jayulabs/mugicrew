# ADR 0460: doctor reads beads through the Core from the cwd's graph

Status: Accepted
Date: 2026-11-29

Chart mc-5bg93.35 (the root main package reaches bd only through bd.Core, its
tests seeding a bdtest graph), settled by its grilling mc-5bg93.35.6. The
research doc `docs/research/bd-helpers-root-cli-paths-and-core-wrappers.md`
§3.3 found doctor's two bead reads, `doctorBareClaims` (`bd.InProgressAssignedTo`)
and `doctorLegacyTasks` (`bd.LegacyTaskBeads`), pass the repo root as the
directory bd runs in, which bd.Core cannot take.

## Decision

1. **Doctor's bead reads go through the Core and read the cwd's graph.** Both
   vars are deleted. The legacy-task check calls `LegacyTaskBeads("")`; the
   bare-claims check is `core.List` over `in_progress` plus the Go assignee
   filter `InProgressAssignedTo` already runs. `checkOldFormSpecs`'s
   `bd list --label kind:spec`, a bead read through `doctorBD`, moves too, to
   `core.List` with the label and bd's default open set. No new Core method or
   contract row.
2. **`doctorBD` stays a bootstrap seam** for its graph-level calls (`config get
   issue_prefix`, `where`, `context`), run from the root as today. Doctor still
   exports no `BEADS_DIR`: `graphSource` reads an ambient one as the user's.
3. **`RelabelLegacyTasks` loses its directory parameter** (its one caller,
   `errand relabel`, passes `""`) and makes two Core calls per bead: add
   `kind:errand` when absent, then remove `kind:task`. An interrupted run leaves
   a bead with both labels, which the next run lists and finishes. No Core
   label swap. `LegacyTaskBeads` keeps its directory branch while the loop's
   start check calls `RefuseLegacyTasks(".")`, out of this Chart's scope.

## Why the cwd is the root here

Checked against bd 1.3.0 in a scratch repo on 2026-11-29, `BEADS_DIR` unset:
from a subdirectory, `bd where` walks up and resolves the repo root's `.beads`;
from a nested git repo with no `.beads` of its own it reports
`no_beads_directory` rather than walking past the git boundary. Doctor's root is
`git.RepoRoot()`, that same boundary, so the cwd and the root resolve one graph
except where a `.beads` sits between them. Doctor's safe bare-claims fix already
runs its `bd update` from the cwd, so the read and its fix now agree.

## Considered options

- Export `BEADS_DIR` from the root before doctor's checks (the `requireGraph`
  step, non-refusing): rejected, since it would make `graphSource` always say
  BEADS_DIR and make `doctorBD`'s `bd where` stop testing the clone's own
  resolution, unless doctor saved and stripped the variable.
- Keep both reads as directory-taking CLI seams beside `graphDir` and
  `doctorActor`: rejected, as it leaves bead-level reads off the Core for a
  difference only a nested graph would show.
