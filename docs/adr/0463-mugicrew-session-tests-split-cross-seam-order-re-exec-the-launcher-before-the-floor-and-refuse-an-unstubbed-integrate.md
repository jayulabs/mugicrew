# ADR 0463: session's tests split cross-seam call order, re-exec the launcher before the floor, and refuse an unstubbed integrate

Status: Accepted
Date: 2026-11-29

Chart mc-5bg93.39 (session reaches bd only through bd.Core, its tests seeding a
bdtest graph), settled by its grilling mc-5bg93.39.6. Session takes the rig of
ADR 0441 (mugicrew-tui-tests-run-on-a-per-test-bdtest-fake…) and ADR 0461
(mugicrew-root-tests-run-on-a-sealed-floor-behind-a-shared-bd-fence): a
per-test fake over a sealed floor behind the shared bd fence, installed in
`TestMain`. The research doc
`docs/research/session-tests-bd-stubs-and-bdtest-gaps.md` (§5, §6, §7) left
three questions the rig does not answer for session, plus which tests seed.

## Decision

1. **Cross-seam call order splits; bdtest gets no order hook.** The 18 tests that
   assert one list across bd and a tmux, git or process seam (9 backstop tests,
   8 HitlRun tests, `TestDropOrder`) keep their non-bd log and assert the bd half
   as the graph's end state. Where the order between a bd write and a non-bd step
   is the behaviour under test (Drafts published before the worktree is removed,
   Drafts deleted after kill-session), the non-bd stub reads the graph when it is
   called and records what it saw (ADR 0441 item 5). Order between two bd calls
   reads the fake's `Calls()`, `CallIndex` or `EdgeBeforeClose`.
2. **The launcher child re-execs before the floor.** `TestMain` gains a branch:
   with `MUGICREW_TEST_LAUNCHER_SOCK` set it runs `launchTUI` and exits before the
   actor pin, the fence and the floor are installed, as the root's
   `MUGICREW_TEST_MAIN` branch does (ADR 0461 item 3). `TestLauncherHelper` goes.
   The child keeps the CLI core behind the fenced PATH it inherits through the
   tmux server's environment, and reaches no bd.
3. **`TestMain` defaults `integrateIn` to a refusal.** An unstubbed `integrateIn`
   runs `session.test integrate`, which runs the whole suite as a child (the
   CREW.md backstop fork trap). Today only `stubDrafts`' parentless grilling keeps
   HitlRun tests off `Backstop`; once tests seed real parents, a test that seeds
   an effort-kind bead and passes a worktree would reach it. The default fails the
   test; a test that means to integrate installs `stubBackstop`'s logging stub.
4. **Who seeds, and no real bd.** `TestHITLLaunchByteBudget`, the one test that
   fails under the floor, drops its PATH `bd` script and seeds a fake. The five
   tests that read the live graph through a seam at its production binding stay
   on the floor unseeded: their subject is the not-found fallback. No session test
   takes `bdtest.RealBd`. The real-tmux and selfexe tests reach no bd and do not
   change. A test that reaches `AppendLines` takes `gittest.InScratchRepo(t)`, so
   it locks a scratch repo, not the checkout's land lock.

## Considered options

- **A bdtest hook that writes each fake call into the test's own log**, keeping
  one interleaved list: rejected. It adds a bdtest surface no other package
  needs, and pins incidental order that the end state already proves.
- **Split and drop every cross-seam order:** rejected. Publish-before-remove and
  delete-after-kill are the behaviours those tests exist for.
- **Let the launcher child inherit the floor and fence:** rejected. It exits
  inside the test, so it skips the leak verdict and leaves a `bdguard*` temp dir
  per launch.
- **Leave `integrateIn` at its binding and rely on each test to stub it:**
  rejected. One forgotten stub forks the suite.
