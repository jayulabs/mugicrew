# The root's tests and the cwd: what a package-wide scratch repo breaks, and the per-test alternative

Status: Research (input to the Spec of Chart "The root main package reaches bd only through bd.Core, its tests seeding a bdtest graph", mc-5bg93.35)
Date: 2026-11-29
Bead: mc-5bg93.35.8

## Purpose

Once the root's bd vars go, `TestRunChart` and `TestRunChartFinish` run
`bd.EditChartBody` and `bd.FinishChart`, which take `git.WithLandLock` inside
(`bd/chart.go:27,89`). The `newLatch` tests run `bd.NewLatch`, which ADR 0459
(mugicrew-root-read-then-write-sites-are-ruled-per-site…) §3 row 16 puts under the land
lock. The root's `TestMain` enters no scratch repo
(`root-tests-bd-stubs-and-bdtest-gaps.md` §7). This doc finds which root tests depend on
the cwd being `apps/mugicrew/`, by reading them and by running the whole package in a
scratch repo. It then compares a package-wide `gittest.EnterScratchRepo` in `TestMain`,
as tui has (`tui/live_test.go:50`), with a per-test `gittest.InScratchRepo` for the
land-lock tests.

Method, on this tree at `847b2a5c` (`go version go1.26.7 linux/amd64`,
`git version 2.55.0`). Paths are relative to `apps/mugicrew/`. The tools were throwaway
and lived in `/tmp/scratchprobe`; nothing but this doc is committed.

- **Static scan.** A grep over the root's 38 `*_test.go` for `os.ReadFile`, `os.Open`,
  `os.ReadDir`, `os.Stat`, `os.DirFS`, `os.Getwd`, `filepath.Abs`, `filepath.Walk*`,
  relative path literals, `exec.Command("git"|"sh"|…)` with no `-C` and no `cmd.Dir`,
  `t.Chdir` and `os.Chdir`. Each hit was read in context (§2).
- **Runtime comparison.** `go test -count=1 -json .` ran twice: once as the tree stands,
  and once with `-overlay` replacing `main_test.go`. The overlay changed only the end of
  `TestMain` (`main_test.go:1149-1150`): `os.Exit(m.Run())` became
  `clean := gittest.EnterScratchRepo("root-test-*"); code := m.Run(); clean(); os.Exit(code)`,
  after the `MUGICREW_TEST_MAIN` and `spawnBin` branches (`main_test.go:1119-1133`). The
  per-test pass, fail and skip actions of the two JSON streams were then diffed (§1).

## 1. What a package-wide scratch repo does to the root's tests

`gittest.EnterScratchRepo` runs `git init -q` in a fresh temp dir and `os.Chdir`s into
it (`git/gittest/gittest.go:14-26`). Run results:

| run | pass | skip | fail | wall |
|---|---|---|---|---|
| as the tree stands | 385 | 0 | 0 | 52 s (`ok … 43.861s`) |
| `EnterScratchRepo` in `TestMain` | 363 | 21 | 1 | 32 s (`FAIL … 29.793s`) |

The 22 tests whose outcome changed, all in files with no bd reach:

| test | file:line | outcome | what it reads by relative path |
|---|---|---|---|
| `TestBeadLifecycleReferenceMatchesCode` | `bead_lifecycle_test.go:184` | **fail** | `os.ReadFile(lifecycleDoc)` (`:185`; `lifecycleDoc = "docs/bead-lifecycle.md"`, `:15`) then `t.Fatal`; and `os.DirFS(".")` (`:165`) |
| `TestFlakeExcludesSite` | `site_test.go:12` | skip | `os.Stat("site")` (`:13`), `os.ReadFile("flake.nix")` (`:16`) |
| `TestLearnVerbsPageListsEveryUsageVerb` | `site_test.go:81` | skip | `os.Stat("site")` (`:82`), `site/learn/cli-verbs.mdx` (`:85`) |
| `TestFlakeVendorHashStampMatchesGoSum` | `vendorstamp_test.go:16` | skip | `flake.nix` (`:17`), `go.sum` (`:24`) |
| `TestNpmPlatformBinariesIgnored`, `TestNpmLauncherNotIgnored`, `TestNpmReadmeShips` | `npmignore_test.go:24,35,43` | skip | `requireGitNpmTree` (`:13-21`): `os.Stat("npm")` and `git rev-parse --is-inside-work-tree` in the cwd; then `git check-ignore` in the cwd (`:28,37`) and `npm/mugicrew/…` (`:45,56`) |
| `TestNpmManifestsAgree`, `TestNpmManifestsDisagreementIsNamed` | `npm_manifests_test.go:48,57` | skip | `os.Stat("npm/mugicrew/package.json")` (`:49,58`), `npmManifestProblems(t, ".")` (`:52`), `readNpmManifest(t, ".", …)` (`:61`), `filepath.Join("npm", pkg, "package.json")` (`:75`) |
| `TestPublishWorkflowRunsEveryCandidateAndMainPush`, `TestPagesWorkflowShape` | `pages_workflow_test.go:41,55` | skip | `readWorkflow` (`:9-16`) on `.github/workflows/publish.yml` (`:42`) and `pages.yml` (`:56`) |
| the 11 `TestPublish*` funcs | `publish_npm_test.go` | skip | `runPublish` (`:19-31`): `os.Stat(publishScript)` and `filepath.Abs(publishScript)` (`publishScript = ".github/publish-npm.sh"`, `:12`) |

**21 of the 22 turn into a skip, not a failure.** Each guards its read with a
`t.Skip("no … in this tree")` written for the Nix check sandbox, whose src excludes
`site/`, `npm/` and the workflow tree (`npmignore_test.go:11-12`,
`publish_npm_test.go:17-18`, `vendorstamp_test.go:18-19`). In a scratch repo those guards
fire, so `go test` still reports the 21 as passing package-wide.

**Two more pass vacuously.** They do not change outcome, and the diff above does not
show them:

- `TestNoTaskKindLeftovers` walks `os.DirFS(".")` (`noleftovers_test.go:73`).
- `TestNoXDGOnlyIsolation` walks `os.DirFS(".")` (`xdgisolation_test.go:61`).

Both keep only non-test `.go` files, crew docs, prompts or `_test.go` files
(`noleftovers_test.go:28-36`, `xdgisolation_test.go:34-35`). A fresh `git init -q` holds
18 files and none ends in `.go` or `.md` (`find . -type f` in a fresh `git init` dir:
`0` matching, `18` total). Over a scratch repo they scan nothing and find nothing.

**Every other test is cwd-indifferent.** The other 361 tests passed in both runs. That
includes every test that reaches bd, all 24 that run through `latchWorkspace`, and
`TestRunChart` and `TestRunChartFinish`. The tests that re-exec the binary passed too:
the scratch repo is entered after the `MUGICREW_TEST_MAIN` branch, so a child runs in
its parent's cwd or its `cmd.Dir`.

## 2. Static scan: no other cwd dependency

The scan found no other test that depends on the cwd being `apps/mugicrew/`. Every
other hit is one of these:

- **It chdirs first.** Each of these chdirs into a temp or scratch repo before reading
  by relative path:
  - helpers: `doctorWS` (`doctor_test.go:33`), `initWS` (`init_test.go:36`),
    `transcriptWorkspace` (`transcript_verb_test.go:26`), the backup repo
    (`backup_verb_test.go:35`);
  - tests: the triage-locate tests (`triage_locate_verb_test.go:36,80`), the sequence
    tests (`sequence_verb_test.go:49,113,124,143`),
    `TestSignalTriageRunsLuffySiteUnderItsClaim` (`signal_triage_claim_test.go:219`), and
    the many `t.Chdir` sites in `main_test.go` (e.g. `:110`, `:1611`, `:1752`, `:2197`,
    `:2587`, `:3756`).
- **It uses an absolute path.** The git helpers pass `-C <dir>` or set `cmd.Dir`
  (`main_test.go:92-93`, `triage_locate_verb_test.go:19-20`,
  `publish_npm_test.go:149-150`). File reads join a `t.TempDir()` path (e.g.
  `init_test.go:115`, `pprof_test.go:11-16`).
- **The relative read runs inside a chdir'd helper.** `checkOldFormSpecs(".")`
  (`doctor_test.go:1174`) runs in `doctorWS`'s repo. `os.Stat(".git/mugicrew")`
  (`doctor_fix_test.go:143`) runs after `fixWS` (`doctor_fix_test.go:17-19`) has chdir'd through `doctorWS`.

No root test calls `t.Parallel()` (`grep -c "t.Parallel()" *_test.go` finds none), so a
`t.Chdir` in any test or helper is safe.

## 3. Which tests take the land lock once the vars go

`git.WithLandLock` resolves its lock through `git.CommonDir()` (`git/git.go:202-207`).
That is a var whose default runs `git rev-parse --git-common-dir` in the cwd
(`git/git.go:577-590`), so the lock lands in whatever repo the cwd is in. Without a
scratch repo the root's tests run in `apps/mugicrew/` of the checkout
(`main_test.go:1117-1150` enters none). Two things follow:

- A land-lock test locks the live checkout's `.git/mugicrew/land.lock`, and it can wait
  up to `landLockTimeout = 60 * time.Second` (`git/git.go:182`) behind a real land.
- It fails in the Nix check sandbox, which has no repo (`git/gittest/gittest.go:11-12`).

ADR 0459 §3 narrows §7's upper bound of 23 read-then-write tests. Only three rows take
the land lock:

- row 16, `latch jira|mr`: "the land lock, inside `bd.NewLatch`";
- rows 19 and 20, `chart append|drop` and `chart finish`: "the land lock stays inside
  `EditChartBody` and `FinishChart`".

The other rows use something other than the land lock:

- an accepted race: rows 14, 15, 17, 18, 23 and 24;
- `UnderClaim`: row 27;
- commutative single calls: rows 9, 25 and 26.

That leaves these tests needing a git repo in the cwd:

| test(s) | reached through | count |
|---|---|---|
| `TestRunChart` (`main_test.go:2145`), `TestRunChartFinish` (`:2172`) | inline `editChart` / `finishChart` stubs (`:2146-2149`, `:2173-2176`); neither chdirs (the first `t.Chdir` after them is at `:2197`) | 2 |
| the `newLatch` tests | `latchWorkspace` (`main_test.go:3008`), which wraps `intakeWorkspace` (`:2884`). That helper `git init`s a temp `ws` (`:2886-2889`) and stubs `git.RepoRoot` to it (`:2895`) but never chdirs | 13 use the stub; 24 reach the helper |

## 4. Package-wide or per-test: size of each

**Package-wide** (`gittest.EnterScratchRepo` in `TestMain`, with a saved `srcDir` as tui
keeps, `tui/live_test.go:33-37,49-50`):

- `TestMain`: a `srcDir` var, an `os.Getwd()`, the enter call and its cleanup around
  `m.Run()`. That is about 5 lines.
- The 24 tests of §1 in 9 files must read from `srcDir`. There are about 20 relative-path
  sites. Some sit in shared helpers: `readWorkflow`, `runPublish`'s `publishScript`,
  `requireGitNpmTree`'s two git calls in the cwd, and `lifecycleCorpus`. Other sites
  are inline (§1 table). Each can instead get a one-line `t.Chdir(srcDir)` in its test or
  helper: about 9 lines (`requireGitNpmTree`, `readWorkflow`, `runPublish`, the two
  site tests, `vendorstamp`, the two npm-manifest tests, `lifecycleCorpus` /
  `TestBeadLifecycleReferenceMatchesCode`, the two corpus scanners).
- Risk: a missed site fails silently. Only `TestBeadLifecycleReferenceMatchesCode`
  fails loudly. 21 tests turn into skips and 2 pass vacuously, and `go test` stays green
  (§1).

**Per-test** (`gittest.InScratchRepo(t)`, `git/gittest/gittest.go:31-38`):

- One line in `latchWorkspace` covers all 24 tests that reach it, the 13 `newLatch` ones
  among them. One line each goes in `TestRunChart` and `TestRunChartFinish`. That is 3
  lines.
- An alternative for the latch tests: `intakeWorkspace` already `git init`s `ws`, so a
  `t.Chdir(ws)` there works too. But `intakeWorkspace` has callers beyond
  `latchWorkspace`, so that widens the chdir.
- All 26 chdir'd tests passed in the package-wide scratch run (§1), so moving their cwd
  breaks none of them.
- No file of §1 is touched.
- Risk: a later root test that reaches a land-lock helper with no `InScratchRepo` locks
  the live checkout and fails in the sandbox (§3). This is the case tui's package-wide
  call guards against (`tui/live_test.go:50`: "a test that reaches a helper taking the
  land lock locks a scratch repo"). The root's chopper tests already use the per-test
  form (`checkup_verb_test.go:27,129`).

**By line count the per-test scratch repo is the smaller change:** about 3 lines against
about 5 plus 9 to 20. It also leaves the 24 source-tree tests of §1 untouched.

## Open questions / gaps

- **Which form to take is a judgment no primary source makes.** Per-test is smaller and
  touches no source-tree test. Package-wide guards future land-lock tests, as tui chose,
  at the cost of rewriting 24 tests whose miss is silent. No ADR rules on how a
  package's tests isolate the land lock. tui's choice is a comment
  (`tui/live_test.go:50`), not a decision record.
- **A package-wide scratch repo with no `srcDir` rewrite would pass the gate.** If that
  form is taken, nothing today catches a skip that should not have happened. A
  skip-count or "this tree has `npm/`" guard is not in the tree.
- **Each run used the whole package in one process.** Test-to-test effects inside one run
  are as the tree has them. No test was run alone in the scratch configuration.
- **The vars were still in place for both runs.** The land-lock tests passed in the
  scratch run with their stubs installed. That they pass once `bd.NewLatch`,
  `bd.EditChartBody` and `bd.FinishChart` actually run over a `bdtest` fake was not run.
- **`git.CommonDir` is a var** (`git/git.go:580`). Stubbing it to a temp dir per test is
  a third option that needs no chdir. It was not tried, and no root test stubs it today.
