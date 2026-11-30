# Land-strategy branch sites and local-main reads under push

Status: Research (input to the Spec of the Chart "Mainline's source of truth is the git remote: a land reaches the remote's main and a Device brings main current before a branch cut", mc-wuaek.4)
Date: 2026-11-29
Bead: mc-wuaek.4.2

## Purpose

The Chart settled a third `land_strategy` value, `push`, that reuses the gitlab
strategy's `FetchMainline` sites. This doc lists, with file and line, every site in
`apps/mugicrew` that tests the land strategy, every site that cuts a branch or reads
local main by name, and the choice each one poses under `push`. It decides nothing.

All paths are relative to `apps/mugicrew/`. Line numbers are at commit `d77737e4`
(`git rev-parse --short HEAD` on `effort/mc-wuaek.4.2`). Test files are left out.

The site list comes from these searches, run in `apps/mugicrew/`:

- `rg -n --glob '*.go' --glob '!*_test.go' 'LandStrategy(Gitlab|Local)|ErrNestedGitlab|land_strategy'`
- `rg -n --glob '*.go' --glob '!*_test.go' 'FetchMainline|fetchFF\(|FetchTracking\(|runForge\('`
- `rg -n --glob '*.go' --glob '!*_test.go' 'CutBranch\(|cutBranch\(|repoCut\(|s\.Cut\('`
- `rg -n --glob '*.go' --glob '!*_test.go' 'git\.Mainline\(\)|r\.Mainline\(\)|ResolveProbeBase|probeBase\('`
- `rg -n --glob '*.go' --glob '!*_test.go' '"push"|"fetch"|"ls-remote"|"pull"'`

## 1. The value set and how a site learns the strategy

| Site | What it does | Under push |
|---|---|---|
| `git/git.go:1271-1274` | The two constants `LandStrategyLocal`, `LandStrategyGitlab`. | A third constant. |
| `git/git.go:1278-1286` `LandStrategyByName` | Maps a name to the write leg (`LandLocal`, `landGitlab`); any other name errors `want local or gitlab`. | A third case and the error text. |
| `git/git.go:1291-1299` `LandStrategyFor` | The same seam taking the repo, subject and body: `r.landLocal(subject, body)` or `r.landGitlab(subject)`. | A third case: the push write leg per repo. |
| `git/git.go:3231` `LandStrategyName` | A package var, `local` until `loop`'s init wires it to the layered config. | No change; every site below reads through it or through `jinbe.landStrategy`. |
| `loop/config.go:80` | `DefaultLandStrategy = git.LandStrategyLocal`. | Default stays local (the Chart keeps `local` meaning). |
| `loop/config.go:118-124` `LandStrategyAt` | The one reader; an unusable value errors `want local or gitlab`, never local (ADR 0147 (mugicrew-a-land-is-a-landing-bead-behind-a-land-strategy-seam) §3, `docs/adr/0147-…md:32-35`). | Error text. |
| `loop/config.go:416-431` `readLandStrategy` | Validates a config value by calling `git.LandStrategyByName`; a miss is `Unusable`. | Follows `LandStrategyByName`. |
| `jinbe/jinbe.go:1632-1648` `resolveLandStrategy`, `landStrategyAt` | Jinbe's reader: returns the name and the bare `LandStrategyByName` leg. | Follows `LandStrategyByName`. |
| `init_check.go:19-24` `checkLandStrategy` | `init workspace` accepts `local` or `gitlab` only. | Accept `push`; the rule text. |
| `init_workspace.go:74-86` | The prompt `land strategy (local|gitlab)`, default local. | The prompt text. |

How each site is written matters for a third value. A site written
`name == LandStrategyGitlab` sends push down the non-gitlab leg with no edit. A site
written `name == LandStrategyLocal` sends push down neither leg. The `== local`
sites are all in `reconcileLandingOnce` and `luffy.Launch`: `jinbe/jinbe.go:531`,
`:540`, `:575`, `:585`, and `luffy/luffy.go:99` (a fallback assignment, not a test).
Section 3.2 says what each skips.

## 2. FetchMainline and every caller

`FetchMainline` (`git/git.go:1382-1390`) takes the land lock and runs `fetchFF`
(`git/git.go:1395-1425`): `FetchTracking` fetches the remote's main into
`refs/remotes/<remote>/<main>` (`git/locate.go:21-27`), then local main is
fast-forwarded through `ffMainline` when it is behind, left alone when equal, and
refused with `*MainAhead` (`:1415-1420`) or `*MainDiverged` (`:1421-1422`) otherwise.
The remote is `branch.<main>.remote`, else `origin` (`git/git.go:1347-1352`).

`FetchTracking` runs through `runForge` (`git/git.go:3274-3284`), which adds
`GlabHelperEnv` for an http(s) remote URL: a `credential.<scheme>://<host>.helper =
!glab auth git-credential` config entry (`git/git.go:3761-3769`), none for ssh.
**Choice:** the Chart settled that push injects no credential helper. Reusing
`FetchMainline` as it stands injects glab's. Either the fetch leg takes the helper as
a parameter, or push gets its own fetch leg.

| Caller | Gate on the strategy | When it runs |
|---|---|---|
| `git/git.go:1762` `preflightProject`, from `PreflightGitlab` (`:1696-1713`) | `name != gitlab` returns early (`:1697`) | `loop start` and bare `loop` (`main.go:951`, `main.go:1054`), once per distinct project |
| `jinbe/jinbe.go:505` via `fetchForge` (`:132`) | `name == gitlab` (`:504`) | every Landing tick, before the landed read |
| `jinbe/jinbe.go:710` `mirrorMR` | reached only from `:580-581` under gitlab | a merged MR's second fetch |
| `jinbe/jinbe.go:1729` `reconcileRollbackOnce` | `name == gitlab` (`:1724`) | every Rollback tick |
| `jinbe/jinbe.go:1864` `revertMRArms` | reached only from `reconcileGitlabRollback` (`:1744`) | a merged revert MR's second fetch |
| `jinbe/holds.go:143` `holdLanded` | **no strategy test**; reached from `checkHold` (`holds.go:268`) for an Errand whose body carries a key line `Closed MR: !`, `Merged MR: !` or `Pipeline: ` (`holds.go:30`, `:108-133`) | hold clearing, each paced check |
| `nami/nami.go:941` `gateChart` via `fetchMainline` (`:666`) | `name == gitlab` (`:940`), else `probeBase` (`:943`) | a drained, stamped Chart with no open Landing |
| `bd/bd.go:1215-1220` `Anchor` via `s.Fetch` / `s.RepoFetch` | `name == gitlab` | a direct Spec's anchor: Luffy's fast lane (`luffy/triage.go:723`, seams `:990-993`) and Zoro's pivot Confirm (`zoro/sweep.go:272`) |
| `zoro/zoro.go:232` `checkpointBase` via `repoFetch` (`:181`) | `r != "" && gitlab` (`:231`): nested only | before a nested Checkpoint's cut |
| `rebase/rebase.go:124` `Request` via `s.Fetch` (`:68`) | `gitlab` (`:122-123`) | `mugicrew rebase <container>` |
| `session/integrate.go:79` via `fetchMainline` (`:27`) | `name == gitlab` (`:78`), and only in `route.Replace` mode (`:72`) | a Conflict's rewrite integrate |
| `git/git.go:2080` `landLineageGitlab` (`fetchFF` under the lock) | reached from `LandLineage` only under gitlab (`:2008-2009`) | `mugicrew land-lineage` |
| `remnant/respin.go:54-56` `RealRespin.Mainline` | **none** (section 5) | `mugicrew remnant <id> respin` (`respin.go:251`, `:758`) |

Findings against the Chart's "Facts found in the Survey":

1. "Every caller but remnant respin is gated on the gitlab strategy" holds for the
   strategy test, with one more exception: `holdLanded` (`jinbe/holds.go:143`) has no
   strategy test. It is gated by data. The key lines that reach it are written only
   by gitlab flows: `Closed MR:` at `jinbe/jinbe.go:779-786`, `Merged MR:` at
   `jinbe/jinbe.go:1160-1186`, `Pipeline:` at `jinbe/jinbe.go:886`. A `Foreign:` key
   returns before the fetch (`holds.go:109-111`).
2. "Before cuts" is narrower than it reads. Under gitlab the only cut preceded by a
   fetch is a nested Checkpoint's (`zoro/zoro.go:231-235`). A Workspace Chart-backed
   Checkpoint returns the landed base before the strategy is even read
   (`zoro/zoro.go:219-221`), and a Chart's own cut at Signal accept fetches under
   neither strategy (section 4).
3. "Before integrates" is the Replace mode only (`session/integrate.go:72-83`); a
   squash integrate (`:86`) fetches under neither strategy.

Two more gitlab-only remote reads never move local main:
`locate/locate.go:113-118` (`FetchTracking`, a failed fetch warns and reads local
main) and `probe_verb.go:185-198` `probeMainRef` (`FetchTracking`; local main with no
fetch otherwise). `git/git.go:3487-3491` `FetchCommit` has no caller outside tests
(`rg -n 'FetchCommit\(' --glob '!*_test.go'` prints only its definition).

## 3. Every site that tests the strategy

### 3.1 The git package

| Site | gitlab leg | non-gitlab leg | Choice under push |
|---|---|---|---|
| `git/git.go:1327-1339` `refuseNestedGitlab`, called only at `:2331` (`Repo.revert`) | A nested repo's local revert returns `ErrNestedGitlab` (`:1323`). | nil: the revert moves the child's main. | No edit sends push down the local leg, a child revert that moves only local main. The Chart settled a nested repo pushes to its own remote, so the choice is in `revert` (below), not here. ADR 0235 (mugicrew-err-nested-gitlab-no-longer-fires…) point 3 says the refusal fires on no loop path (`docs/adr/0235-…md:19-21`). |
| `git/git.go:2330-2347` `Repo.revert` (no strategy test of its own beyond the refusal) | not reached | reads local main (`:2337`), builds the revert on it (`:2341`), `ffMainline` (`:2344`). | New leg: fetch, build on the fetched tip, push, then `ffMainline`. |
| `git/git.go:1697` `PreflightGitlab` | glab auth, `FetchMainline`, squash settings, foreign-Graph scan (`:1758-1769`). | no-op. | New leg wanted for "loop start" fetch: `FetchMainline` only, without `forge.CheckAuth` (`:1759`) and `checkForgeProject` (`:1765`). Whether the foreign scan (`:1768`) runs is open. |
| `git/git.go:2006-2031` `LandLineage` | `landLineageGitlab` (`:2067-2110`): fetch-ff under the lock, then push the branch and open an MR. | under the lock: main clean, read local main, `checkLineage`, `ffMainline`, delete the branch. | New leg: `fetchFF` under the lock as gitlab does, then push the one commit to the remote's main, then `ffMainline`. |
| `git/git.go:3346-3389` `LandedBaseOn` | a trailer match must carry our `Graph:` or none; a foreign-only match is `*ForeignLanding` (`:3361-3388`). | first trailer match wins, `--first-parent`-free `-n 1` log (`:3351-3359`, args at `:1193-1195`). | Local or gitlab leg. Under push a remote's main can hold another Bead Graph's lands, the case ADR 0187 guards. `Compose` already stamps `Graph:` under local (`git/git.go:1891-1897`). |
| `git/git.go:3396-3419` `LandedTrailers` | drops a record carrying another graph's `Graph:` (`:3404-3409`). | no Graph filter. | Same choice as `LandedBaseOn`; the two must agree. |

### 3.2 Jinbe (Landing, Rollback, close-out)

`reconcileLandingOnce` (`jinbe/jinbe.go:482-624`):

| Line | Test | What the leg does | Choice under push |
|---|---|---|---|
| `:498` | `legsFor(cp, name == gitlab)` | gitlab resolves the Forge project (`:1391-1395`). | Non-gitlab leg fits: no project. |
| `:504-508` | `== gitlab` | `fetchForge` sets `base`. | Push takes this leg (settled: every Landing tick fetches). As written push skips it. |
| `:529-545` | `== local` twice | A Chart with nothing ahead lands as an `Anchor:` pin. `tip := base` (`:530`), and only local re-reads it with `probeBase` (`:531-534`). Local also logs `RecordLand` (`:540-542`). | **Trap:** under a third value `tip` stays `""` unless `:504` also ran. With the fetch at `:504` taken, push takes the gitlab shape here (tip is the fetched main). Whether push logs `RecordLand` like local is a choice. No push is needed: a pin adds no commit (ADR 0358). |
| `:571-573` | `== gitlab` | A Chart Landing with no Approval gets `ChartSummary` as its MR body. | Non-gitlab leg (no body), as local. |
| `:575-579` | `== local` | Rebuilds `strategy` with the subject and Packet body through `strategyFor` (`git.LandStrategyFor`). | **Trap:** push skips it and keeps the bare `LandStrategyByName` leg from `:494`, with no subject or body. Push needs this leg with its own `LandStrategyFor` case. |
| `:580-584` | `== gitlab` | `mirrorMR`. | Skip. |
| `:585-587` | Checkpoint `&& == local` | `gatedLand` (`:1470-1546`): compose, land gate, same-base land, up to `maxGateAttempts = 3` (`:1463`) on `*BaseMoved` (`:1535-1536`). | **Trap:** push skips the land gate as written. Settled: push composes and gates like local, so push takes this leg. The push itself belongs at `lg.sameBase` (`git/git.go:1928-1946`), which runs under the land lock and today ends in `ffMainline` (`:1941`). |
| `:588-591` | `== gitlab` | `pinnedGitlab`. | Skip. |
| `:592` | none | `lg.land(branch, trailer, strategy)`: a Chart's local land, `landLocal` = `Compose` + `LandSameBase` in one locked call (`git/git.go:1304-1312`). | A Chart's push land runs here. This path has no `*BaseMoved` retry loop; the loop is in `gatedLand` only. ADR 0443 (mugicrew-a-chart-s-local-land-is-gated…) point 1 moves a Chart's local land into the gated sequence (`docs/adr/0443-…md:22-28`), but no Go code does that yet: `:585` still tests `cp.Kind == contract.KindCheckpoint`. |
| `:593-602` | `== gitlab` inside `*LandPending` | spawns the MR Watch. | Not reached: the Chart settled no new outcome and no pending. |

`gatedLand` reads the base inside `Compose` with `ResolveProbeBase`, a plain
`rev-parse` of local main (`git/git.go:1862`, `:2943`), and `LandSameBase` re-reads it
under the lock (`git/git.go:1937-1939`). Under push the Chart's "rejected push is a
moved base" needs the fetch inside the attempt loop, before each `lg.compose`
(`jinbe/jinbe.go:1482`); the tick's one fetch at `:504` is outside it.

Other Jinbe sites:

| Site | gitlab leg | non-gitlab leg | Choice under push |
|---|---|---|---|
| `jinbe/jinbe.go:270-306` `closeLanded` | final close-out, close a stale MR, `mintRenumber` (`:298-301`), `fileRemnant` (`:303`). | none of them. | Non-gitlab leg. See number clashes below. |
| `jinbe/jinbe.go:615-640` `landedClose` | stale-pin flag, close-out, MR close, Chart Renumber mint and Remnant. | close the Landing. | Non-gitlab leg. |
| `jinbe/jinbe.go:644-653` `pinLandedClose` | close a stale MR with a note. | close the Landing. | Non-gitlab leg. |
| `jinbe/jinbe.go:714` | `landedClose(…, git.LandStrategyGitlab, …)`: a literal, inside `mirrorMR`. | n/a | Not reached. |
| `jinbe/jinbe.go:1719-1744` `reconcileRollbackOnce` | resolve the project, `fetchForge`, then `reconcileGitlabRollback` (`:1744`, defined at `:1782`): a revert MR, never a move of local main. | `revert` = `git.Revert` / `r.Revert` (`:1711-1715`, `:1752`): one forward revert on local main. | New leg, or the local leg with `Repo.revert` changed (section 3.1). The fetch at `:1729` is inside the gitlab test, so push skips it as written. |
| `jinbe/jinbe.go:2091-2101` `closeInvalidRollback` | resolves the project to close a recorded revert MR. | none. | Non-gitlab leg. |
| `jinbe/mrwatch.go:74-79` `reconcileMRWatch` | the MR Watch's work. | closes the Watch once its container is closed. | Non-gitlab leg. |

Number clashes. Under local a clash is caught before the land: `Compose` runs
`numberClashes(pin, base)` and returns `*NumberClash` (`git/git.go:1868-1874`), which
`landed` turns into a Conflict (`jinbe/jinbe.go:1446-1447`). The post-land Renumber
Checkpoint exists because a Forge merges with no compose (ADR 0225, mint at
`jinbe/jinbe.go:334-349`, cut at `nami/renumber.go:95`); its three call sites are all
inside gitlab tests (`jinbe/jinbe.go:298`, `:630`; `nami/nami.go:844-847`). Under push
the compose runs on the fetched tip, so the pre-land check sees the remote's files.
**Choice:** push takes the local leg (no post-land mint) unless the Spec finds a way
for a push land to add a clashing number that `Compose` did not see.

Remnants. The only spawn is `strand.File` (`strand/file.go:81`), reached only through
`jinbe.fileRemnant` (`jinbe/remnant.go:20-33`), whose two callers are inside gitlab
tests (`jinbe/jinbe.go:303`, `:634`), and `nami/nami.go:849-852` inside `:813`. A
Remnant records a Forge merge at an earlier approved pin (ADR 0434,
`docs/adr/0434-…md:6`). A push land runs `LandSameBase`'s pin check under the lock
(`git/git.go:1934-1936`), so push takes the non-gitlab leg.

### 3.3 Nami (Chart)

| Site | gitlab leg | non-gitlab leg | Choice under push |
|---|---|---|---|
| `nami/nami.go:813-853` `reconcileChart`, landed and not pin-landed | stale-pin flag (nested), MR close, Renumber mint, Chart Remnant. | none. | Non-gitlab leg. |
| `nami/nami.go:935-946` `gateChart` | `fetchMainline(repo)` is the mainline the head is tested against. | `probeBase(repo)`: local main, no fetch. | Push takes the gitlab leg (settled: before gates). The result decides between a direct Landing (nothing ahead, `:954-960`) and an Approval. |

The landed read before it, `contexts.Landed(chart, …, landedBase)` (`nami/nami.go:801`),
reads local main with no fetch under both strategies.

"The Chart gate" also names ADR 0443's land gate for a Chart's local land. That ADR
is Accepted (`docs/adr/0443-…md:3`) and is not implemented at this commit
(`rg -n 'gate-failed' --glob '*.go'` prints nothing; the Checkpoint-only test is
`jinbe/jinbe.go:585`). Push inherits whatever lands there if it composes and gates
like local.

### 3.4 Anchors: bd.Anchor and the bead pins

| Site | gitlab leg | non-gitlab leg | Choice under push |
|---|---|---|---|
| `bd/bd.go:1209-1222` `Anchor` | the pin is the fetched Forge tip (`s.Fetch`, or `s.RepoFetch(r)` for a child). | the pin is `s.Tip(r)` = `ResolveProbeBase`: local main, no fetch, no lock (`:1199`, `:1214`). | Push takes the gitlab leg (settled: before anchors). An existing pin or a legacy `Spec:` trailer returns before any tip read under every strategy (`:1231-1240`). |
| `zoro/zoro.go:226-235` `checkpointBase` | a nested Spec fetches the child before its pin or Chart base is read. | no fetch. | Gitlab leg, by the same settlement. A Workspace direct Spec reads its pin with no fetch under both (`:236-238`); a Workspace Chart-backed Spec returns at `:219-221` before the strategy is read. |
| `jinbe/jinbe.go:529-545` | the Chart's `Anchor:` pin at land (section 3.2). | | |

Readers of an `Anchor:` pin (`git.ParseAnchor`) do not test the strategy:
`jinbe/jinbe.go:509`, `nami/nami.go:797`, `zoro/zoro.go:214`, `:229`, `bd/bd.go:1231`.

### 3.5 Session and verbs

| Site | gitlab leg | non-gitlab leg | Choice under push |
|---|---|---|---|
| `session/integrate.go:76-83` | Replace mode fetches first so the landed check sees a Forge merge (ADR 0263). | no fetch. | Push takes the gitlab leg if "before integrates" stands. Under push only this Device lands its own containers (the Device stamp of the phase 1 Chart), so what the fetch protects against is open. |
| `session/stranded.go:116-135` `remnantPending` | an open Checkpoint, or a Chart with an open Landing, pauses the stranded child for its Remnant. | nil. | Non-gitlab leg (no Remnant under push). |
| `rebase/rebase.go:118-127` `Request` | `s.Fetch(repo)` before the landed read and `s.Base` (`:77`, local main). | no fetch. | Push takes the gitlab leg (settled: before rebases). |
| `main.go:2008-2012` `latch mr` | allowed. | refused: `needs land_strategy=gitlab`. | Refused leg. |
| `probe_verb.go:66-74` `probeForgeProject` | the Forge project. | refused: `no Forge`. | Refused leg. |
| `probe_verb.go:185-198` `probeMainRef` | fetches the tracking ref and reads it; never moves local main. | local main, no fetch. | Either. The gitlab leg makes `probe landed` and `probe foreign` read the remote's truth; `probeFetch` is `FetchTracking` (`probe_verb.go:28`) with glab's helper. |
| `locate/locate.go:113-119` | reads the fetched tracking ref; a failed fetch warns. | local main. | Either, the same trade as `probeMainRef`. |
| `withdraw/withdraw.go:673-679` | asks the Forge whether a recorded MR is still open. | skips. | Non-gitlab leg. |

### 3.6 Mode, prompts, TUI and doctor

| Site | gitlab leg | non-gitlab leg | Choice under push |
|---|---|---|---|
| `loop/config.go:486-490` `StampModeSnapshots` → `registry.SetGitlab` (`registry/registry.go:116-117`, read at `:127`) | an Approval is AFK. | AFK only with auto-approve. | Non-gitlab leg: there is no MR un-draft to approve by. |
| `luffy/luffy.go:96-101` `Launch` | the Approval prompt's gitlab variant. An unreadable strategy "reads as local" (`:98-99`). | local prompt. | Non-gitlab leg. |
| `luffy/luffy.go:365-368` `OpenFallbackMR` | opens a Draft MR. | nothing. | Non-gitlab leg. |
| `luffy/luffy.go:427`, `:450` `Run` | the wait-for-un-draft Approval. | History-line Approval. | Non-gitlab leg. |
| `tui/exectab.go:461-467` `mrRows` | MR Watch rows. | hidden. | Non-gitlab leg. |
| `doctor_tools.go:54-57` `gitlabGate`, used at `doctor_tools.go:76` (glab prerequisite) and `doctor.go:834` (`checkGitlab`) | glab present, glab user, per-project squash settings, credential (`doctor.go:830-900`). | no lines. | Non-gitlab leg for these. Push needs its own doctor group (settled: a credential probe, and a line for local main ahead of or diverged from the remote). `checkGitlab`'s comment says doctor never calls `PreflightGitlab` because it fetches and moves main (`doctor.go:827-829`, comment); a push doctor check has the same constraint. |

## 4. Branch cuts and reads of local main by name

`git.Mainline()` is a branch **name**: `origin/HEAD`'s branch, else `main`
(`git/git.go:40-46`, `:54-66`). A cut `CutBranch(name, git.Mainline())` therefore
resolves local `refs/heads/<main>` at the moment of the cut (`git/git.go:1003`,
`:1203-1212`). `ResolveProbeBase` is `rev-parse <main>` with no lock and no fetch
(`git/git.go:2943`).

Container branch cuts:

| Site | Base | Fetch before it today | Stale under push? | Where a fetch would go |
|---|---|---|---|---|
| Signal accept: `luffy/triage.go:675-681` (`reconcileSignal`, from `:608`) | `git.Mainline()`, or `r.Mainline()` in a child | none, under either strategy | Yes: `chart/<id>` is cut from whatever local main is. | Before `:675`; `fetchForge` and `repoFetch` are already package seams (`luffy/triage.go:970-972`). |
| Pivot escalate: `zoro/sweep.go:137-143` (`Escalate`, from `:82`) | `git.Mainline()` / `r.Mainline()` | none | Yes, the same shape. | Before `:137`; seams at `zoro/zoro.go:170`, `:181`. |
| Surgery: `bd/bd.go:288-294` (`NewSurgery`) | `git.Head(git.Mainline())` | none | Yes. A human verb, not a loop path; it runs in the `bd` package, which today calls no fetch. | Before `:288`, or in the verb that calls `NewSurgery`. |
| Checkpoint from a Spec: `zoro/zoro.go:327-333` | `checkpointBase` (`:201-247`): a Chart's `Anchor:` pin or landed trailer sha, or a direct Spec's pin | nested gitlab only (`:231-235`) | Not from a stale tip: the base is a recorded sha, not `main`. It can only be older than the remote's main, which a later Landing's rebase absorbs. The trailer lookup reads local main (`:220`, `:241-243`). | At `:231`, by widening the test from nested gitlab. |
| Rollback successor: `jinbe/jinbe.go:2186-2193` (`handOff`) | the revert sha just made, or `conflict.Base` | the Rollback tick's fetch, gitlab only (`:1729`) | Follows the revert: stale only if the revert was built on a stale main (section 3.1 `Repo.revert`). | Covered by the revert leg's fetch. |
| Renumber: `nami/renumber.go:95` | `clashes[0].Mainline`, the tip `PostLandClashesAt` read with `rev-parse <main>` (`git/git.go:3814`) | the Landing tick's fetch, gitlab only | Not reached unless push mints (section 3.2). | n/a |
| Remnant respin: `remnant/respin.go:317` | `s.Mainline()` (the fetch) plus an optional seed commit | `FetchMainline`, ungated (`:54-56`, `:251`) | No: it is the one cut that always fetches. | n/a; not reached without a Remnant. |

An effort branch is cut from its container branch, not from main, so it is not in
this table.

Other reads of local main by name with no fetch before them:

| Site | What it reads | Note under push |
|---|---|---|
| `jinbe/jinbe.go:2275` `spawnReviewIfDue` | `probeBase(repo)` for the pre-Review conflict probe | A stale main can miss a conflict the Landing then finds. No fetch under gitlab either. |
| `git/git.go:1862` `Compose` | the land base | Section 3.2: the fetch belongs before it. |
| `session/session.go:128`, `:147` `cutNestedLand`, `cutNested` | the host worktree detached at Workspace main | Only the host of a nested repo's tree; the child is at its own branch. |
| `usopp/usopp.go:203` | `changedPaths(git.Mainline(), a.Pin)` for the Review scope line | Diff base only. |
| `remnant/remnant.go:72` | `StrandedWork(tip, head, git.Mainline(), …)` | Remnant only. |
| `zoro/zoro.go:431` `deleteCheckpointBranch` | deletes a branch only if it is an ancestor of local main | A stale main keeps a branch, never deletes one wrongly. |
| `withdraw/inventory.go:311-316` `mainlineOf` | the trunk name for the inventory | Read-only. |
| `nami/nami.go:801`, `zoro/zoro.go:220`, `:243` | `LandedBase` trailer reads on local main | A land made on this Device is on local main once the push leg fast-forwards it. |
| `contract/contract.go:275`, `crewdocs/crewdocs.go:43`, `contexts/contexts.go:51`, `:235`, `eventlog/eventlog.go:367`, `:469`, `jinbe/jinbe.go:2124` | the trunk's **name** in prompts, event attrs and crew doc materialization | Not a tip read, except `crewdocs.materialize`, which reads crew docs at main. |

The dispatch hold that names `git pull` is not in this tree: `rg -n 'git pull' --glob
'*.go'` prints nothing at `d77737e4`. It belongs to the phase 1 Chart, which has not
landed here.

## 5. Remnant respin's ungated fetch

`RealRespin.Mainline` calls `git.FetchMainline(git.Repo("").ForgeRemote())` with no
strategy test (`remnant/respin.go:54-56`). `remnant_verb.go:20-36` and
`remnant.Respin` add none.

The primary sources say the fetch is intended, and that it cannot run under local in
a Workspace that was always local:

- ADR 0407 (mugicrew-a-respin-checkpoint-is-caused-by-its-remnant…) says the respin
  "cuts a new Checkpoint … from fresh mainline" (`docs/adr/0407-…md:6`), and its
  title context is "A Forge merge that strands in-flight Checkpoint work".
- The line was added by commit `40f95781` "A Remnant collects a gitlab Checkpoint's
  stranded work at land and offers drop, offshoot or respin"
  (`git log --format='%h %s' -S'git.FetchMainline(git.Repo("").ForgeRemote())' -- remnant/respin.go`).
- A Remnant is filed only under gitlab (section 3.2, "Remnants").

So under local the fetch is reachable only when a Workspace switched from gitlab to
local with a Remnant still open. There it would fetch the old Forge remote and
fast-forward local main, or refuse with `*MainAhead` once a local land made local
main ahead (`git/git.go:1415-1420`). No ADR or test covers that case; no primary
source calls it a bug or intended. Under push the same reasoning applies: no Remnant
is born under push, and the fetch is what push wants anyway.

## 6. A nested repo with no remote

It can exist today. A `repo =` context is live when its dir holds a `.git`
(`contexts/contexts.go:175-187`, `git/git.go:2232-2235`); `cfglayer.Contexts` checks
only that `repo` and `path` are not both set (`cfglayer/cfglayer.go:130-145`).
`docs/configuration.md:21-31` lists the rules (own `.git`, in the Workspace's
`.gitignore`) and none asks for a remote. A child with no `origin/HEAD` has trunk
`main` (`git/git.go:40-46`).

Under local nothing touches a child's remote, so such a repo lands, anchors and rolls
back normally (`Repo.landLocal`, `git/git.go:1304-1312`; `Repo.revert`,
`:2330-2347`).

Under gitlab it is refused, in three places:

1. Loop start. `GitlabProjects` calls `child.ForgeProject()` (`git/git.go:1741`),
   which runs `git config --get remote.<remote>.url` (`:1432`); with no remote that
   errors, and the error is wrapped `context <name>: …` (`:1745-1747`).
   `PreflightGitlab` returns it (`:1700-1703`) and `loop start` logs `loop.failed`
   (`main.go:951-954`). `docs/gitlab.md:29-32` says the same: `loop start` "refuses
   with the context's name when a child … has no parseable remote".
2. Doctor. `checkGitlab` reports FAIL `gitlab projects` with that error
   (`doctor.go:841-845`).
3. At Landing and Rollback time. `legsFor` → `resolveProject(r)` →
   `git.SameHostProject` errors (`jinbe/jinbe.go:1391-1395`, `:2065`,
   `git/git.go:1461-1470`), so the Landing tick returns the error and the Landing
   stays open. Anchors and gates fail at `r.FetchMainline()`, whose `FetchTracking`
   fetches from the default `origin` (`git/git.go:1347-1352`, `git/locate.go:21-27`).

`ErrNestedGitlab` is not what such a repo gets: it is returned only by `Repo.revert`
(`git/git.go:2331`), which gitlab's Rollback never calls (`jinbe/jinbe.go:1739-1744`
returns into `reconcileGitlabRollback` first).

**Choice under push:** `land_strategy` is read from the Workspace only
(`docs/gitlab.md:28-29`), so under push every declared child must fetch and push too.
A child with no remote then either refuses like gitlab (at loop start, naming the
context) or lands locally. The second is a per-repo fallback to local, the thing ADR
0147 §3 forbids for the Workspace (`docs/adr/0147-…md:32-35`); no source says whether
that rule extends to a child.

## Open questions / gaps

- Does push reuse `FetchMainline` unchanged, given `runForge` injects glab's
  credential helper for an http(s) remote (`git/git.go:3274-3284`, `:3761-3769`)
  and the Chart settled that push injects none?
- Do `LandedBaseOn` and `LandedTrailers` apply the `Graph:` filter under push
  (`git/git.go:3351`, `:3405`)? A shared remote can hold another Bead Graph's lands.
- Does the push loop-start preflight run the foreign-Graph scan
  (`git/git.go:1768`)?
- A Chart's push land goes through `lg.land` at `jinbe/jinbe.go:592`, which has no
  moved-base retry. ADR 0443 moves a Chart's local land into `gatedLand`, but that
  code is not on this branch. The Spec must say which lands first, or write the push
  leg so it holds either way.
- Signal accept, pivot escalate and Surgery cut from local main with no fetch under
  gitlab too (section 4). Is adding a fetch there under push also a change to gitlab,
  which the Chart puts out of scope only for its Merge Request flow?
- Do `probeMainRef` and `locate` read the fetched tracking ref under push, as under
  gitlab, or local main?
- Does the Replace-mode integrate fetch under push (`session/integrate.go:76-83`)?
  The source for the gitlab fetch (ADR 0263) is about a Forge merge, which push does
  not have.
- A nested repo with no remote under push: refuse at loop start as gitlab does, or
  another rule (section 6).
- No primary source says whether remnant respin's ungated fetch is a bug or intended
  in a Workspace that switched from gitlab to local with a Remnant open (section 5).
- `holdLanded` fetches with no strategy test (`jinbe/holds.go:143`). After a switch
  from gitlab to push or local, an old MR or Pipeline hold still fetches; harmless
  under push, the same open case as the respin under local.
- Not checked here: whether a rejected push can be told from an unreachable remote,
  and whether the push fits under the 60 s land lock (`git/git.go:182`). The sibling
  research bead "A push land against a scratch remote: can git tell a rejected push
  from an unreachable or unauthorised one, and does it fit under the land lock" owns
  that.
