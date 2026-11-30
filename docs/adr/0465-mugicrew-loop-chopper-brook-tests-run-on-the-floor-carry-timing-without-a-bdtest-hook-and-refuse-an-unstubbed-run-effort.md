# ADR 0465: loop, chopper and brook tests run on the floor, carry timing without a bdtest hook, and refuse an unstubbed runEffort

Status: Accepted
Date: 2026-11-30

This ADR comes from Chart mc-5bg93.43 (loop, chopper and brook reach bd only
through bd.Core, their tests seeding a bdtest graph). Its grilling mc-5bg93.43.6
settled it. The three packages take the rig of ADR 0441
(mugicrew-tui-tests-run-on-a-per-test-bdtest-fake…), ADR 0461
(mugicrew-root-tests-run-on-a-sealed-floor-behind-a-shared-bd-fence) and ADR
0463 (mugicrew-session-tests-split-cross-seam-order…). Each test runs on a
per-test fake over the sealed floor, behind the shared bd fence, installed in
`TestMain`. The research doc
`docs/research/loop-chopper-brook-tests-bd-stubs-and-bdtest-gaps.md` (§3 to §7)
left questions this rig does not answer for these packages. Its section numbers
are cited below.

## Decision

1. **Every package gets the floor and fence in `TestMain`.** Loop's `TestMain`
   replaces its bd PATH strip with `bd.PinActor(bdtest.Actor)`,
   `bdtest.FenceBd("loop")`, `bd.Use(bdtest.Floor())` and the leak verdict.
   Chopper and brook gain a `TestMain` of the same shape. None of the three
   re-execs the test binary (§5.2), so there is no branch to place it after.
2. **Chopper's recover order splits as in ADR 0463 item 1.** The 8 tests that
   assert one `w.calls` list across bd and the `lock`, `probe`, `abort rebase`
   and `drop` seams (§5.1) keep only the non-bd log. They assert the bd half as
   the fake's end state. The `lock` and `probe` stubs record whether the bead
   is already `paused:recovering` when they are called. That carries ADR
   0127's check → fence → re-check order. The six "no bd write" checks become
   an empty write set in `Calls()`.
3. **Loop's timing stubs get no bdtest hook** (§6.4).
   - `firstPoll` becomes a `waitFor` until a `Ready` appears in `Calls()`.
   - `blockingLoop`'s first-tick-only ready answer comes from its `claimBead`
     stub. That stub is a dispatch seam, not a bd var, so it stays. It calls
     `Mutate` to mark the bead claimed, so later ticks do not see it as ready.
     Tick counts are the `Ready` entries in `Calls()`.
   - The "hangs" case of `TestForceWithFailedPause` moves into a new dispatch
     test of `dispatch.Abandon`'s timeout. `Abandon` already takes the pause
     func, so a hanging func needs no bd. Loop keeps the "fails" case through
     `FailOn`.
4. **Loop's `TestMain` drops six of its seven bd stubs.**
   - `pausedBeads`, `listChildren`, `splitBlockers` and `openBeads` already
     answer what the floor answers.
   - Tests that relied on `showBead`'s `Bead{ID: id}` seed the bead or accept
     not-found.
   - `refuseLegacyTasks` passes `""`, which makes it a Core `List` that the
     floor answers empty.
   - `effortRefsAcross` stays: as a var, as the package's one `bd.X` binding,
     and as a `TestMain` stub. `bd.EffortRefsAcross` is a git read of the cwd
     repo, not a bead op, and no Core stands in for it. It is a git seam of the
     kind ADR 0064 (mugicrew-loop-restart-test-seams) allows. The Destination's
     "no package-level bd.X binding" carves it out. A scan for `bd.X` bindings
     (phase 10) must allow it.
5. **Loop's `TestMain` defaults `runEffort` to a refusal.** Once tests seed real
   ready beads, a test that seeds one without stubbing `runEffort` would run the
   real `dispatch.Dispatch`, whose Backstop forks the test binary (CREW.md's
   backstop fork trap). The default panics, naming the stub to install, as ADR
   0463 item 3 did for `integrateIn`. `claimBead` gets no default: it can't
   fork. On the floor it refuses, and on a fake it claims.
6. **No real bd, and failures come from `FailOn`.**
   `TestTickFailureIsAnEvent` and `TestClaimFailureIsAnEvent` seed a fake with
   `FailOn("Ready", …)` and `FailOn("Claim", …)`, and `noBD` goes. No test in
   the three packages takes `bdtest.RealBd`.
7. **Brook's `latchRun` splits into installing the seams and running.**
   `mrRun` now stubs `readMR` and `pauseBead` before `Brook.Run` runs. Today it
   stubs them only afterwards (§2). That ends `TestMRLatch`'s live-graph
   `paused:unmet` write and its real `forge.GetMR` read, about 1 s per subtest.
   The floor alone would stop only the write.
8. **bd.Core gains one method, `GraphDir(root)`.** Chopper's `beadsDir`
   fallback calls `bd where --json`, which has no Core form (§6.2). The CLI
   Core keeps `bd where`. The floor and the fake answer a seeded directory, and
   the bdtest contract suite proves the method against real bd. It is the only
   thing bdtest gains. Phase 10's root `graphDir` can reuse it.

No rig prototype is raised: `stubLoopReads` reaches 8 tests, against
`stubActions`' 420 (§3). No sizing grilling is raised: the estimate of about
+0.8k to +2.7k / −0.8k to −2.2k is under phase 3's ceiling (§7), so this stays
one Checkpoint.

## Considered options

- **A bdtest hook that blocks or notifies on a call**, for the three timing
  stubs: rejected. Polling `Calls()`, a `Mutate` from the stub that stays, and
  dispatch's own test cover all three. ADR 0463 already rejected a bdtest
  surface that only one package needs.
- **`effortRefsAcross` removed, with a package-wide scratch repo in
  `TestMain`:** rejected. Tests that `t.Chdir` into their own repo, and the
  pkgDir mapping of `LandStrategyName`, would both need rework, and it would
  still be a git read that no fake can seed.
- **Moving `EffortRefsAcross` out of bd:** rejected. Its callers outside loop
  (the TUI's `RefsAcross`) would move too, which is beyond this Chart.
- **Deferring chopper's `graphDir` to phase 10:** rejected. It would leave a
  `bd.X` binding against the Destination.
- **Testing only the `BEADS_DIR` path:** rejected. It drops coverage of the
  fallback.
- **An offshoot Signal for brook's forge read:** rejected. The helper is being
  rewritten in this Checkpoint anyway.
