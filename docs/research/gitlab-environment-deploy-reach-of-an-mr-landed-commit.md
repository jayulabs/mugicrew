# GitLab reads that tell whether an environment's latest successful deployment contains an MR's landed commit

Status: Research (input to the Spec for the deploy-reach Latch, mc-plef8)
Date: 2026-11-04
Bead: mc-plef8.2

## Purpose

The Survey "Latch watch model" settled a deploy-reach Latch. `mugicrew latch mr <ref> --until deployed:<env>`
completes when the named environment's latest successful deployment contains
the MR's landed commit: the squash commit, else the merge commit (Survey notes 4–6, `bd show mc-plef8.1`).
This doc pins the GitLab REST reads behind that check. It covers five things: looking an environment up
by name; reading its latest successful deployment's SHA; which SHA an MR landed
under each merge method; the containment test, with its cost and its unknown-SHA behaviour; and token scope.

**Sources and pins.** Every claim cites one of these:

- **G** = GitLab source and docs at `gitlab-org/gitlab@e5b99e58e8fbfe667b17b962fef846201e9a9e65`
  (`master` on 2026-11-04, `VERSION` = `19.6.0-pre`). Each file was read through
  `glab api projects/gitlab-org%2Fgitlab/repository/files/<path>/raw?ref=e5b99e58…`.
- **CLI** = `glab 1.124.0 (d43ccacec)` against gitlab.com, observed 2026-11-04, on the
  public project `gitlab-org/gitlab`. Its environment `gprd` has id 1178942. Output is quoted as observed.
- **M** = this repo at `effort/mc-plef8.2` (cut from `chart/mc-plef8`), as `apps/mugicrew/<path>:<line>`.

## 1. Looking up an environment by name

- **The endpoint.** `GET /projects/:id/environments?name=<name>` returns the environment with exactly
  that name. `name` is mutually exclusive with `search` (G `doc/api/environments.md:35-36`).
  It is an exact match: `EnvironmentsFinder#by_name` calls `for_name`
  (G `app/finders/environments/environments_finder.rb:34-40`), which is `where(name: name)`
  (G `app/models/environment.rb:159`). `search` is a fuzzy union and needs at least 3 characters
  (G `environments_finder.rb:42-50`, `doc/api/environments.md:36`), so it is the wrong read here.
- **A missing environment is an empty list, not a 404.** CLI:
  `glab api -i "projects/gitlab-org%2Fgitlab/environments?name=no-such-env-zz"` returned `HTTP/2.0 200 OK`
  with body `[]`. A hit, `?name=gprd`, returned `200` and
  `[{"id":1178942,"name":"gprd","state":"available",…}]`.
  - The Survey's "environment 404" outcome therefore has two forms. At filing, `[]` is how GitLab
    says the environment is unknown. Later, `GET /projects/:id/environments/:environment_id` on a deleted
    id is a real 404: `user_project.environments.find(...)` (G `lib/api/environments.rb:308`). CLI on
    `environments/999999999` returned `HTTP/2.0 404 Not Found`, `{"message":"404 Not found"}`. mugicrew's
    `forge.call` already maps 404 to `forge.ErrNotFound` (M `forge/forge.go:612-613`).
- **The list omits `last_deployment`.** `Entities::Environment` exposes `last_deployment` only
  `if: { last_deployment: true }` (G `lib/api/entities/environment.rb:10`). The list endpoint presents
  without that option (G `lib/api/environments.rb:53`). The single-environment GET passes
  `last_deployment: true` (G `lib/api/environments.rb:305-311`). CLI: on the list, `has("last_deployment")`
  was `false` for `gprd`. On `environments/1178942` it was present.
- **Names don't change.** The update endpoint takes no `name` parameter
  (G `lib/api/environments.rb:113-121`, and `update_params` at `:141`). So the id that a name resolves
  to at filing stays valid for that name until the environment is deleted.
- **States.** An environment can be `available`, `stopping` or `stopped`
  (G `doc/api/environments.md:37`). A stopped environment is still returned by `?name=` when no
  `states` filter is given (`by_states` is a no-op, G `environments_finder.rb:52-58`).

## 2. Reading the latest successful deployment's SHA

- **`last_deployment` is the latest *successful* deployment by finish time.** It is
  `has_one :last_deployment, -> { success.ordered }` (G `app/models/environment.rb:42`), and
  `ordered` is `order(finished_at: :desc)` (G `app/models/deployment.rb:67`). Its `sha` is the deployed
  commit. CLI, `environments/1178942`, gave `last_deployment` keys
  `["created_at","deployable","id","iid","ref","sha","status","updated_at","user"]`, with
  `"sha":"db0f0ac2…","status":"success","ref":"master"`.
  - Running and failed deployments never show here. Only `success` qualifies (G `environment.rb:42`).
    The statuses are `created, running, success, failed, canceled, skipped, blocked`
    (G `deployment.rb:168-176`). So a failed or in-progress deployment leaves `last_deployment` on the
    previous success. That fits the Survey's "failed or in-progress deployment means keep waiting".
  - `finished_at` is set when a deployment enters any finished status (G `deployment.rb:71,107-109`).
    A later redeploy of an older commit (a rollback) that succeeds therefore becomes `last_deployment`,
    and its older SHA may no longer contain the landed commit. The Survey's "once completed it never
    reopens" makes that harmless for a Latch that has already completed.
    Before completion it simply keeps waiting.
  - `deployment.finished_at` is not exposed at the top level of the deployment entity (CLI key list
    above). It appears only under `deployable`.
- **The equivalent list read.** `GET /projects/:id/deployments?environment=<name>&status=success&order_by=finished_at&sort=desc&per_page=1`
  returns the same deployment. The parameters are documented at G `doc/api/deployments.md:28,34-35`, and `DeploymentsFinder` filters
  by environment name and status (G `app/finders/deployments_finder.rb:111-127`). CLI returned
  deployment id `1662399655`, sha `db0f0ac2…`, the same as `last_deployment`. Three traps:
  - **The default order is `id asc`** (G `deployments_finder.rb:28-32`). Without `order_by`/`sort`, the
    first row is the *oldest*. CLI without them returned deployment `38639947`, iid `147571`.
  - **`order_by=finished_at` needs a finished-status filter**, or the call returns 400
    (G `deployments_finder.rb:68-71`). CLI without `status` returned `HTTP/2.0 400 Bad Request`,
    "`finished_at` sort requires `finished_at` filter or a filter with at least one of the finished statuses."
  - **An unknown environment name is `200 []`**, because `for_environment_name` is a subquery on the
    name (G `deployment.rb:41-44`). CLI on `environment=no-such-env-zz` returned `HTTP/2.0 200 OK`, `[]`.
    That is indistinguishable from an environment that has never had a successful deployment. On its own,
    this read can't support the Survey's "environment 404 pauses unmet".
- **What this means for the check.** Resolve `name → id` once at filing with `?name=` (an empty list
  refuses the filing). Then each check reads `GET environments/:id` (§1). A 404 means the environment
  was deleted, so the Latch pauses unmet. `last_deployment.sha` is the deployed SHA. An environment with no
  successful deployment has no `last_deployment` row (`has_one` with nothing matching), so the check
  keeps waiting. The exact JSON shape of that case (key absent vs `null`) was not observed; see Open questions.

## 3. Which commit an MR landed, for each merge method

The REST MR entity exposes three SHAs: `sha` (the source head, `diff_head_sha`), `merge_commit_sha` and
`squash_commit_sha` (G `lib/api/entities/merge_request_basic.rb:87-89`). The docs say
`merge_commit_sha` "Returns `null` until merged" and `squash_commit_sha` is "Empty until merged"
(G `doc/api/merge_requests.md:180,221`). mugicrew already decodes all three (M `forge/forge.go:158-159,162`).

Where they are written, under `MergeStrategies::FromSourceBranch`:

| merge_method | squash | `merge_commit_sha` | `squash_commit_sha` | Commit on the target branch |
|---|---|---|---|---|
| `merge` (merge commit) | no | the merge commit | — | the merge commit |
| `merge` | yes | the merge commit | the squash commit (merge commit's 2nd parent) | the merge commit |
| `rebase_merge` (semi-linear) | no / yes | same as `merge` | same as `merge` | the merge commit |
| `ff` (fast-forward) | yes | — | the squash commit, which *is* the new tip | the squash commit |
| `ff` | no | — | — | the source head (or its rebase, see below) |

- Without automatic rebase, a project with `merge_requests_ff_only_enabled` fast-forwards to `source_sha`.
  Any other project calls `merge_commit!`, which returns `{commit_sha:, merge_commit_sha: commit_sha}`.
  Squash on merge then sets `squash_commit_sha = source_sha`
  (G `app/services/merge_requests/merge_strategies/from_source_branch.rb:74-82,162-173`).
  `source_sha` is the squash commit when squashing and `diff_head_sha` otherwise (`:99-106`).
  `MergeService#commit` writes `merged_commit_sha: commit_sha`, `merge_commit_sha` and `squash_commit_sha`
  (G `app/services/merge_requests/merge_service.rb:94-101`).
- **Automatic rebase (ff and semi-linear, when the branch is behind).** `use_create_ref_service?` is true
  when `automatic_rebase_enabled?`, `ff_merge_must_be_possible?` and `should_be_rebased?` all hold
  (G `from_source_branch.rb:92-97`). `CreateRefService` then rebases. It carries `squash_commit_sha` across the
  rebase ("rebase rewrites commit SHAs", G `app/services/merge_requests/create_ref_service.rb:160-180`),
  and sets `merge_commit_sha` when it makes a merge commit (`:185-205`). Without a squash, an ff merge on this
  path lands a *rebased* tip that is neither `merge_commit_sha` nor `squash_commit_sha`. Whether it is the
  MR's later `sha` is not settled by these sources.
- **Merge trains** fast-forward the target to the train ref and return the SHAs recorded in
  `merge_params['train_ref']` (G `ee/app/services/merge_requests/merge_strategies/from_train_ref.rb:41-66`).
  They refuse a squash MR whose train params lack `squash_commit_sha` (`:31-33,70-73`).
- **When both are null.** GitLab's own fallback is the model's `merged_commit_sha`, which is
  `super || merge_commit_sha || squash_commit_sha || diff_head_sha` (G `app/models/merge_request.rb:2577-2582`).
  `super` is the column `MergeService` writes as the landed `commit_sha`. **That column is not exposed by REST**
  (absent from G `merge_request_basic.rb:87-89`), and the GraphQL type exposes only `merge_commit_sha`,
  `in_progress_merge_commit_sha`, `rebase_commit_sha` and `diff_head_sha` (G `app/graphql/types/merge_request_type.rb:35,124-126,166`).
  The REST fallback is `sha`. It is exact for a plain ff merge without auto-rebase (`fast_forward!(source_sha)`
  with `source_sha = diff_head_sha`). It is not guaranteed after an auto-rebase. GitLab's revert target
  has the same gap: it falls back to `diff_head_sha` only when `commits_count == 1` (G `merge_request.rb:2591-2604`).
- **Mugicrew's own landings always squash.** `CreateMR` sends `squash=true` (M `forge/forge.go:459`), and
  `Settings` refuses a project unless Squash commits is set to Require (M `forge/forge.go:557`). So
  `squash_commit_sha` is always set on a mugicrew-landed MR. A Latch on an outside MR can hit the both-null case.
- **The Survey's order** (squash, else merge) differs from GitLab's model order (merge, else squash).
  Under `merge` or semi-linear with squash, the squash commit is the merge commit's second parent
  (`merge_commit!` merges `source_sha`, which is the squash SHA, G `from_source_branch.rb:162-170`). Any deployed
  commit that contains the merge commit therefore also contains the squash commit, and the two orders agree on every target-branch SHA.

## 4. Telling whether the deployed SHA contains the landed commit

**`GET /projects/:id/repository/merge_base?refs[]=<landed>&refs[]=<deployed>`** is the cheapest REST test.
`landed` is contained in `deployed` exactly when the returned `id == landed`.

- The endpoint takes 2 or more refs, commit SHAs included, and returns the common ancestor as a commit entity
  (G `doc/api/repositories.md:558-571`, `lib/api/repositories.rb:398-425`).
- CLI on master (`e5b99e58`) and its first parent (`f0d21816`):
  - `refs[]=f0d21816…&refs[]=e5b99e58…` returned `HTTP/2.0 200 OK`, `id` `f0d21816…`. The parent is contained.
  - The reversed order returned the same id, `f0d21816…`. The read is symmetric, so the test is
    "`id` equals the landed SHA", whatever the argument order.
- **An unknown SHA is a 400, not a 404.** `unknown_refs` are the refs that `list_commits_by_ref_name` can't resolve
  (G `lib/gitlab/git/merge_base.rb:33-45`). The API answers
  `render_api_error!("Could not find ref: …", 400)` (G `lib/api/repositories.rb:414-418`). CLI with a made-up
  SHA returned `HTTP/2.0 400 Bad Request`, `{"message":"Could not find ref: 0123456789abcdef…"}`.
  mugicrew's `forge.call` turns a 400 into a generic `*forge.Error{Status:400}` (M `forge/forge.go:606-623`).
  Under Survey note 6 that counts toward the failing pause, not an unmet pause.
  - Two refs with no common ancestor give `not_found!("Merge Base")`, a 404 (G `repositories.rb:420-424`).
    That would map to `ErrNotFound`, so the check must not read every 404 here as "environment gone".
- **Cost per check:** one `GET environments/:id`, plus one `merge_base` when the deployed SHA has changed since
  the last check. Both are bounded by git ancestry, with no diff. The MR's landed SHA is fixed once it is merged,
  so it can be recorded and needs no re-read. Until the merge, the Latch needs the `GET merge_requests/:iid` it already makes
  (M `main.go:1987`).

**Rejected alternatives.**

- **`GET …/repository/compare?from=<landed>&to=<deployed>`** returns the commits *and diffs* between the two refs
  (G `doc/api/repositories.md:378-420`), runs through `CompareService` (G `app/services/compare_service.rb:15-21`)
  and is cached for 1 minute (G `repositories.rb:329-331`). Telling containment from it is indirect: with
  `straight=false` the compare is from the merge base, so an empty `commits` list from `to=<landed>`,
  `from=<deployed>` would mean contained. It also costs a diff, and a missing ref yields `not_found!("Ref")`, a 404
  (`repositories.rb:334-338`), which is ambiguous with a missing environment. It is strictly worse than `merge_base`.
- **`GET …/repository/diverging_commits`** would answer the question directly (`behind`/`ahead`). But it is Beta,
  added in 19.3 behind the flag `repository_diverging_commits_api`, which is disabled by default
  (G `doc/api/repositories.md:716-740`). It can't be relied on.
- **`GET …/deployments/:id/merge_requests`** lists the MRs *newly* shipped by one deployment, and "not all
  deployments can be associated with merge requests" (G `doc/api/deployments.md:509-520`). That is a per-deployment
  delta, not a containment test, so a rollback-and-redeploy or a skipped tracking would miss the MR.
- **A local `git merge-base --is-ancestor <landed> <deployed>`** exits 0 when the commit is an ancestor and 1 when
  it isn't ("Errors are signaled by a non-zero status that is not 1", `git help merge-base`, git 2.55.0). Observed:
  `HEAD~1 HEAD` exited 0, `HEAD HEAD~1` exited 1, and an unknown SHA printed
  `fatal: Not a valid commit name …` and exited 128. It costs no API call, but it needs both commits fetched
  locally. The MR ref may name another project than the Workspace's Forge remote
  (`ParseMRRef` builds a `Project` from any `<group/project>!<iid>`, M `forge/forge.go:111-114`; the
  Workspace remote is `git.ForgeProject`, M `git/git.go:1428-1437`). The deployed SHA can also be on a
  ref that is never fetched. So it would need a fetch per check, or a REST fallback anyway.

## 5. Token scope

- Every read above is a GET. `read_api` "Grants read access to the API", and `api` grants read and write
  (G `doc/security/tokens/access_token_scopes.md:41-42`). The glab login mugicrew uses already writes
  (`CreateMR`, `RetryPipeline`, M `forge/forge.go:192-196,459`), so it holds `api`, which covers these
  reads. **No scope beyond what `latch mr` uses today is needed.**
- The role needed is also low. "View environments" is ✓ for every role and footnoted for non-members/guests
  (G `doc/user/permissions.md:472`). The API authorizes `:read_environment` (G `lib/api/environments.rb:45,306`)
  and `:read_deployment` (G `lib/api/deployments.rb:78`).
- Fine-grained PATs name per-endpoint permissions: `read_environment`, `read_repository_merge_base`, and
  `read_repository_comparison` for compare (G `lib/api/environments.rb:302`, `repositories.rb:404,317`).
  A fine-grained token would need `read_environment` and `read_repository_merge_base` added next to whatever
  permission `GET merge_requests/:iid` needs.

## Open questions / gaps

- **The JSON for an environment with no successful deployment** (is `last_deployment` absent or `null`?) was not
  observed. It is only inferred from `has_one` (G `environment.rb:42`). The check should treat both as "keep waiting".
- **The landed SHA of an ff merge without squash after an automatic rebase.** REST exposes neither the
  `merged_commit_sha` column nor the rebased tip, and no source read here says whether the MR's `sha` is updated
  to the rebased head after merge. Options for the Spec: refuse `deployed:` on an MR whose `merge_commit_sha` and
  `squash_commit_sha` are both null; fall back to `sha` and accept the gap; or find the commit on the target
  branch another way (for example a commit's MRs via `GET repository/commits/:sha/merge_requests`, not
  researched here).
- **Read-error mapping.** `merge_base`'s 400 for an unknown SHA, and its 404 for no common ancestor, both
  differ from the environment's 404. The Spec has to say which of these is "unmet" and which is "failing".
- **Cross-project deployments**, where an environment in another project deploys this MR's project, are out of
  scope. The Survey fixes `<env>` to the MR's own project (Survey note 5).
- **Fine-grained PAT permission names** were read only from the route settings above. Their user-facing docs
  (`doc/auth/tokens/fine_grained_access_tokens.md`) were not read.
