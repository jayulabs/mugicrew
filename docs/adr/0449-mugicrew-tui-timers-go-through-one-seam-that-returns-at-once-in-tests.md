# ADR 0449: tui's timers go through one seam that returns at once in tests, and a source scan keeps them there

Status: Accepted
Date: 2026-11-29

Chart mc-wvn4m (The tui package's test run stays far inside Go's 10-minute
timeout while other gates run on the host), settled by its grilling
mc-wvn4m.7 with the human. The facts are in
`docs/research/tui-tests-real-time-waits-and-the-refresh-tick-fence.md`.

## Context

Six tui tests waited 3s each on the refresh tick (21s in all) because the
helpers that walk a `tea.BatchMsg` (`flatten`, `runCmds`, `mouseSwitch`,
`runRead`) run every member of the batch, the tick included. A member is a
`func() tea.Msg`, so a helper can't pick the tick out of a batch without
running it. The Chart's target is "no test waiting on real time". The bd fence
in `TestMain` fails the binary when a test runs bd, so a fence that fails a
test which *runs* the tick would follow the same pattern.

## Decision

- **One seam, which returns at once.** tui gets one package-level var standing
  for `tea.Tick`. The refresh tick, the spinner frame, the usage tick and the
  priority flash build their commands through it. `TestMain` swaps it for a
  function that arms no timer and returns a command that yields its message at
  once. No test fails for running a tick. With this seam, `pinClock` no longer
  has to shorten `usageInterval`.
- **A source scan keeps new timers on the seam.** A tui test parses the
  package's non-test files and fails on any call to `tea.Tick`, `tea.Every`,
  `time.Sleep`, `time.After`, `time.NewTimer`, `time.NewTicker`,
  `time.AfterFunc` or `time.Tick` outside an allowlist of exactly two sites:
  the seam's own definition and the upgrade wait's `time.Sleep(upgradePoll)` in
  `tui/upgrade.go`. `TestNoStdlibLog` in `loop/loop_test.go` is the precedent.
- **The upgrade wait is zeroed in `TestMain`.** `TestMain` sets
  `upgradePoll = 0` once, replacing the assignment in `stubRelease`
  (`tui/upgrade_test.go`) that is never restored.
- **The test files' own bounded waits are exempt.** In this Chart, "waiting on
  real time" means running a tui timer's command. Two waits are exempt because
  each ends as soon as its event arrives and its bound only matters when
  something is already broken: `spinCmds`' 2s `time.After` timeout
  (`tui/shell_test.go`) and the 10ms poll, up to 500 tries, for the fake bd
  script's file (`tui/runhost_test.go`). The scan reads non-test files only.

## Considered Options

- **Fail a test that runs the refresh tick's command**, logging the run and
  failing the binary as `bdLeakVerdict` does for bd. Rejected: once the seam
  returns at once, running the tick costs nothing, and this option saves no
  CPU or wall time over it. It would turn six passing tests red, and four batch
  helpers would need a new way to leave the tick out of a batch. No such way
  exists today. The bd fence fails because running bd is harmful in itself.
  Running a defused tick is not.
- **No scan, relying on review and the CPU budget guard** (ADR 0448,
  the-tui-test-binary-fails-over-a-cpu-budget…). Rejected: a test that sleeps
  uses no CPU, so the budget guard can't see a wait.

## Consequences

- A test that puts the real `tea.Tick` back into the seam isn't caught. The
  Spec says so and leaves it uncovered.
- Every new timer in tui's non-test files must go through the seam, or be added
  to the scan's allowlist with a reason.
