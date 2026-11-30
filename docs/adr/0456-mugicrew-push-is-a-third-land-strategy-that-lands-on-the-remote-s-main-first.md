# ADR 0456: push is a third land strategy that lands on the remote's main first, and a Landing whose remote gives no answer waits quietly

Status: Accepted
Date: 2026-11-29

Amends:
- ADR 0147 (mugicrew-a-land-is-a-landing-bead-behind-a-land-strategy-seam) §3: the
  `land_strategy` value set is `"local" | "push" | "gitlab"`, and the no-fallback
  rule covers a nested repo;
- ADR 0145's Landing outcomes, by one: _push refused_.

Builds on ADR 0452 (mugicrew-a-push-land-reads-its-outcome…), which fixes how a
push's outcome is read and left "what a Landing in refused or no answer shows,
logs and whether it holds its container" to this ADR.

Chart "Mainline's source of truth is the git remote: a land reaches the remote's
main and a Device brings main current before a branch cut". One person runs
mugicrew on several Devices against a git remote that is not GitLab, so the
`gitlab` strategy cannot serve it and `local` never touches a remote. The site
list this ADR leans on is
`docs/research/land-strategy-branch-sites-and-local-main-reads-under-push.md`.

## Decision

### 1. The strategy

1. **A third value, `push`.** It composes and gates like `local`, then lands by a
   plain, non-force `git push` of the squash to the remote's main, with no Merge
   Request. `local` keeps meaning that no path touches a remote. `gitlab` is
   unchanged. The default stays `local`.
2. **Push-first invariant.** Under `push` local main is never ahead of the
   remote's main. Every move of main goes: fetch, build on the fetched tip, push,
   then fast-forward local main only after the remote accepts. That covers
   Checkpoint and Chart lands, Rollback reverts and `mugicrew land-lineage`.
   mugicrew never pushes a commit it did not just compose. A nested repo pushes
   to its own remote, and one Landing still moves one repo's main.
3. **`push` and `gitlab` are the remote-truth strategies.** The remote's main is
   mainline's source of truth under both. `push` reaches its remote only through
   git and needs no Forge: a bare repository over ssh serves.
4. **A rejected, non-fast-forward push is a moved base.** The Landing fetches,
   fast-forwards local main, re-composes, re-runs the land gate and pushes again,
   inside the existing gated sequence and its 3 attempts, then stays open for the
   next tick. A real conflict on the new tip takes the existing conflict outcome.
   A Chart's land takes the same sequence (ADR 0443,
   mugicrew-a-chart-s-local-land-is-gated…).
5. **The credential is the user's git config.** `push` runs git with prompts
   disabled, injects no credential helper and ships none. The fetch leg takes its
   helper from the strategy, so glab's is injected under `gitlab` only.
6. **A nested repo with no remote is refused at loop start**, naming its context,
   as `gitlab` refuses it. Landing that child locally would be a per-repo silent
   fallback to `local`, which ADR 0147 §3 forbids.

### 2. A remote that gives no answer

ADR 0452's outcomes _no answer_ and _unknown_ (exit 128 from a fetch or push, or
a push killed at its deadline) cover an unreachable remote and a refused
credential alike.

1. **The Landing waits quietly.** The tick returns clean, the Landing stays open
   and retries every tick with no limit. It never counts toward the failing
   pause: an offline Device builds and integrates but does not land, and must
   resume landing by itself when the remote returns.
2. **One event per wait.** `land.no_answer` (warn) carries the remote, the stage
   (`fetch` or `push`), git's stderr verbatim, and `killed` for a push that
   passed its deadline. It is logged once when the Landing enters the wait,
   deduplicated by the body line `No answer: logged` on the Landing as a Forge
   429's marker is (ADR 0185 §8). The line drops at the first tick that gets an
   answer. There is no per-tick event and no recovery event.
3. **One class.** A refused credential is not told from an unreachable remote.
   stderr is carried to the human and never parsed, not even for a hint.
4. **TUI.** The container's row keeps the word `landing` with the qualifier
   `remote not answering` in place of `retrying`, read from the body line, not
   from the latest event. The detail line names the Landing and the remote.
   There is no status-bar mark.
5. **A Rollback's revert push waits the same way.** `mugicrew land-lineage`, a
   by-hand verb, prints the failure and exits non-zero.

### 3. A push the remote refuses

ADR 0452's outcome _refused by the remote_ (a hook, a protected branch, no write
permission): the remote answered no and its main is still the base, so no retry
cures it.

1. **A new Landing outcome, _push refused_.** The Landing closes
   `obsolete: push refused` and holds the container on a Hold Errand whose key
   line is `Push refused: <remote>` and whose body carries the remote's reason.
   A Rollback is held the same way.
2. **The hold is guide-only for clearing.** Nothing can probe a remote's hook
   without pushing. Its close lets a new Landing spawn; if the fix was not real,
   that Landing is refused again and files a fresh hold with a `related` edge to
   the closed one. Go closes the hold `obsolete:` when the bead it blocks closes.

### 4. Fetches away from the Landing

1. **Fetch sites.** Under `push` a Device brings main current where `gitlab`
   does (loop start, every Landing and Rollback tick, anchors, the Chart gate, a
   nested Checkpoint's cut, `mugicrew rebase`, `land-lineage`), and also before
   the three cuts that fetch under no strategy today: Signal accept, pivot
   escalate and Surgery. The Replace-mode integrate does not fetch under `push`:
   its `gitlab` fetch exists to see a Forge merge (ADR 0263), which `push` does
   not have. There is no fetch on every loop tick.
2. **No answer at a fetch site is not an error.** The site proceeds on local
   main and logs one `mainline.fetch_failed` warn per loop run. Local main is
   never ahead, and a stale base is cured at land time.
3. **Local main ahead of or diverged from the remote is an error at every
   site**, as under `gitlab`: loop start refuses naming the by-hand push, and a
   Landing takes the ordinary `land.failed` and failing pause.
4. **The dispatch hold for a main behind the graph**, laid by the Chart "A Bead
   Graph cloned and synced between Devices through a named Dolt remote, with a
   Device stamp that refuses claims on containers whose branch another Device
   cut", keeps its `git pull` wording under `local`. Under `push` the fetch sites cure its condition,
   so it shows only when the fetch got no answer, reads `main is behind the
   graph and <remote> did not answer: <stderr>; retrying`, and lifts at the
   first fetch that succeeds.

### 5. The other strategy-keyed sites

- **Another Bead Graph's lands.** `push` takes the `gitlab` leg: both landed
  reads ignore a trailer stamped with another `Graph:` id, a foreign-only match
  holds the container on a foreign-land Errand, and loop start runs the foreign
  scan (ADR 0187). Devices sharing one graph share one Graph id.
- **`mugicrew probe` and `locate`** read the fetched tracking ref, falling back
  to local main with a warning when the fetch fails.
- **A Chart's `Anchor:` pin land** records its land as `local` does and pushes
  nothing: a pin adds no commit.
- **No post-land Renumber and no Remnant.** The compose on the fetched tip sees
  the remote's files, so a number clash is caught before the land.
- **Everything Merge Request shaped takes the non-`gitlab` leg**: Approval mode
  and prompt, MR Watch, `latch mr`, the Forge project probe, stale-MR close.

### 6. Doctor

A push group, shown only under `land_strategy=push`. It is read-only: it may
fetch the tracking ref but never moves main.

1. FAIL when the Workspace or a declared repo has no resolvable remote.
2. A credential probe per distinct remote: `git ls-remote <remote>
   refs/heads/<main>`, prompts disabled, 30 s deadline. FAIL with stderr
   verbatim on no answer. It proves reach and read; the OK line says write
   permission is not probed.
3. FAIL when local main is ahead of the remote's main, naming the one by-hand
   `git push`, or diverged from it.
4. WARN for each open Landing in the no-answer wait.

## Considered Options

- **Let a no-answer Landing take the failing pause after 3 ticks, or after a set
  time.** Rejected: every spell offline would need a pause lifted by hand.
- **Match stderr patterns to label a refused credential.** Rejected: both cases
  get the same treatment, and stderr is translated and worded by curl, ssh or
  the forge.
- **Pause a refused Landing as failing, or retry it each tick.** Rejected: the
  pause carries no reason or steps and needs a by-hand lift, and a retry pushes
  against a hook that will not change.
- **Refuse at a fetch site that gets no answer, as `gitlab` does.** Rejected: it
  stops an offline Device from building.
- **Add the Signal accept, pivot escalate and Surgery fetches under `gitlab`
  too.** Deferred to its own Signal: the same staleness, but a change to a
  strategy this Spec does not touch.

## Consequences

- First adoption on a Device whose main is ahead of the remote is one by-hand
  `git push`, documented in `install.md`.
- A sync remote does not require `push`; doctor may advise it.
- A wrong credential never escalates by itself. It shows as a waiting Landing in
  the TUI and as doctor's FAIL.
- A Workspace that switches strategy with an old Merge Request or Pipeline hold
  open still fetches when that hold is checked; under `push` that is harmless.
