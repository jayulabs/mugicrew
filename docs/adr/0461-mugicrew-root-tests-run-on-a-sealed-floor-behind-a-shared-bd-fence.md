# ADR 0461: the root's tests run on a sealed floor behind a shared bd fence, real bd only when asked

Status: Accepted
Date: 2026-11-29

Chart mc-5bg93.35 (the root main package reaches bd only through bd.Core, its
tests seeding a bdtest graph), settled by its grilling mc-5bg93.35.7. The
research doc `docs/research/root-tests-bd-stubs-and-bdtest-gaps.md` (§4, §5.2,
§6.1, §7) found three groups of root tests that a per-test fake over a floor
installed in `TestMain` (ADR 0441, tui-tests-run-on-a-per-test-bdtest-fake…)
does not cover: the `fakeBd` PATH-script tests, two tests that drive real bd,
and eight re-exec tests whose child reaches bd.

## Decision

1. **The in-process `fakeBd` tests move to a seeded fake.** The nine that exec bd
   in process (three reconcile refusals, two pivot raise, four integrate) seed a
   bdtest graph with the beads they read and assert the fake's `Calls()` holds no
   write. They seed even where the read is inside luffy or session, since those
   reach the installed Core already. The eight that install `fakeBd` but never
   exec bd drop it. `fakeBd` stays only for the four loop end-to-end tests,
   whose re-exec'd child runs it.
2. **No root test runs real bd by default.** `TestRelabelLegacyTasksRealBd`
   becomes a fake test: after ADR 0460 (doctor-reads-beads-through-the-core…)
   relabel is Core calls, which the bdtest contract suite proves against real bd.
   `TestInitRealBd` (bootstrap seams no fake stands in for) and
   `TestDoctorFixRunsWithNoBeadGraph` (doctor fix outside a graph, a real-bd
   behaviour) run only with `MUGICREW_BD_TEST=1`, the gate bdtest's own real-bd
   suite uses.
3. **The other seven re-exec tests stay as they are.** The floor is installed
   after `TestMain`'s `MUGICREW_TEST_MAIN` branch, so a child keeps the CLI core
   and runs against the loop's `fakeBd` script or, for `ps`, no bd on PATH.
4. **The root takes tui's package-wide fence, moved to `bd/bdtest`.** tui's
   `fenceBd` and `bdLeakVerdict` become bdtest helpers (a failing bd first on
   PATH logging every call; a leak verdict naming the package), called from both
   tui's and the root's `TestMain`. The root installs the fence after the
   re-exec branch, beside the floor and a `bd.PinActor`.
5. **One bdtest helper is the way past the fence.** A helper such as
   `bdtest.RealBd(t)` skips unless `MUGICREW_BD_TEST` is set, restores the
   unfenced PATH, points `BEADS_DIR` at a scratch graph, and returns the CLI-core
   restore separately, so the doctor-fix test (whose child keeps the CLI core)
   takes only the skip and the PATH.

## Why

The floor seals only calls routed through bd's helpers. A raw `exec.Command("bd")`
or a seam left at its production binding still reaches whatever graph the
devShell's `BEADS_DIR` names, the real one. The fence makes such a leak fail
the package, and with the three real-bd tests gated the default run logs no bd
call. Restoring `bd.CLI()` per test (the rejected option for the `fakeBd` tests)
would keep the CLI core live in the unit tests this phase takes it out of.

## Considered options

- Each `fakeBd` test restores `bd.CLI()` and keeps the script: rejected, see Why.
- Real-bd tests restore `bd.CLI()` and run by default: rejected, as an 11 s
  real-bd run in every `go test` and a second copy of what the contract suite
  covers for relabel.
- Fence the doctor-fix child with a stub bd: rejected, as the stub would guess
  bd's answers outside a graph, the behaviour under test.
- Copy the fence into the root: rejected, as the Initiative's last phase brings
  more packages that need it.
