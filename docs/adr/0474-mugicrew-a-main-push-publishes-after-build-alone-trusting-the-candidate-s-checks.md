# ADR 0474: A push to main publishes after build alone, trusting the candidate's checks

Status: Accepted
Date: 2026-12-09

This ADR comes from Chart mc-opr4t (A main push's publish waits only on build,
trusting the candidate's checks), settled in its Survey mc-opr4t.1. It builds
on the Workspace's root ADR 0098 (lineage-publish-may-push-an-opt-in-candidate-branch)
and partly replaces the "and again on main" in root ADR 0099
(lineage-site-only-publish-runs-the-full…).

The public repo's ruleset on `main` ("main pre-publish gate": no bypass
actors, 13 required test/smoke checks from GitHub Actions) admits a push only
for a SHA whose `push`-triggered run on the candidate branch already passed
those checks. Running the same matrix again on the main push re-proves nothing,
and it starved publish of macOS arm64 hosted runners (run 46512013382 needed
two manual re-runs). So `apps/mugicrew/.github/workflows/publish.yml` skips
the test and smoke jobs on a push to `main`, and `publish` runs once that
run's own `build` passes. It publishes the tarballs that this `build` made.
They come from the same SHA, built with the same pinned Go and `-trimpath`. A
push to the candidate branch, and a `workflow_dispatch` on `main`, still run
every job, and publish on a dispatch still needs all of them.

## Considered options

- **Run the matrix on main without waiting for it.** Rejected: it still uses
  the scarce darwin arm64 runners, and a capacity cancel still turns main's
  run red. That red means nothing, because the SHA is already admitted.
- **Publish the candidate run's smoke-tested tarballs.** Rejected: it needs a
  cross-run artifact download, a lookup of the candidate run's ID, and
  `actions: read` on the token. That is the same kind of moving part and token
  scope triage rejected for an automatic re-run workflow.
- **Have the publish job check the SHA's check runs itself** as a second
  line of defense. Rejected for the same reason, since ADR 0098 already makes
  the ruleset the gate.
- **Move `test` to macos-15-intel**, or **auto re-run capacity-cancelled
  jobs.** Rejected at triage: the first is only a partial fix on a pool that
  is winding down, and the second adds moving parts and a token scope.

## Consequences

- The ruleset is the only thing between an untested SHA and npm. If it is
  disabled, or a required check is dropped from it, a main push publishes
  after `build` alone. Anyone editing the ruleset has to keep that in mind.
- Darwin jobs now run only on the candidate's run (and on a dispatch). A
  capacity cancel there ("not acquired by Runner … capacity constraints")
  leaves the push to main refused. The fix is `gh run rerun --failed <candidate
  run>`, then `lineage publish` again. A re-run keeps the `push` event, so its
  checks still count. `docs/release.md` documents this next to the *Flake*
  case.
- `build` is not a required check. When the candidate's `build` fails, its
  smoke jobs are skipped and may count as passing. That is still harmless,
  because the main push's own `build` of the same SHA fails, so nothing is
  published.
