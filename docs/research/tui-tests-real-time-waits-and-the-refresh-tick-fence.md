# tui's tests: which wait on real time, through which command, and what fence stops them

Status: Research (input to the Spec of Chart "The tui package's test run stays far inside Go's 10-minute timeout while other gates run on the host", mc-wvn4m)
Date: 2026-11-29
Bead: mc-wvn4m.4

## Purpose

The Chart settled that its Spec fences the refresh tick in tests, so that a test which
waits on it fails. This doc lists every test in `apps/mugicrew/tui/` that spends wall time
on a real clock and the command each waits on. It lists every timer in tui's non-test
files a test can reach, and says what one seam in `TestMain` covers and what it does not.

Method, all on this tree at `6839c913` (`go version go1.26.7 linux/amd64`,
`github.com/charmbracelet/bubbletea v1.3.10`, `go.mod:8`). Paths are relative to
`apps/mugicrew/`. The probe files lived in `/tmp/tui-wvn4m4-overlay`; nothing but this
doc is committed.

- **Baseline run.** `CGO_ENABLED=0 go test -json -count=1 ./tui/`: pass, 1350 top-level
  tests, package `Elapsed` 154.938s, load average 8.10 at the end.
- **Probe run.** The same command with `-overlay`. In the overlay each of the four
  `tea.Tick` sites returned a command that logs its goroutine stack and yields its message
  at once, and the one `time.Sleep` site logged its stack before sleeping. Pass, 1350
  tests, package `Elapsed` 192.637s, load average 13.53 at the end. Wall time is not
  compared between the two runs, because host load differed.
- **No-message run.** The six tests of section 2 again, with the refresh tick's command
  yielding `nil` instead of `tickMsg{}`.
- **Static read.** Every test helper that executes the members of a `tea.BatchMsg`, and
  every `tea.Tick`, `time.Sleep`, `time.After` and timer in `tui/*.go`.

## 1. The timers in tui's non-test files

A grep of `tui/*.go` (non-test) for `tea.Tick`, `tea.Every`, `time.After`, `time.Sleep`,
`time.NewTimer`, `time.NewTicker`, `time.AfterFunc`, `time.Tick`, `WithTimeout` and
`WithDeadline` finds five sites and no others.

| Site | Wait | Built by | Run by a test? (probe run) |
|---|---|---|---|
| `tick()`, `tui/live.go:823-825` | `refreshInterval`, 3s, a const (`tui/live.go:39`) | `Init` (`tui/shell.go:409`); the `tickMsg` fold, both branches (`tui/live.go:958`, `:961`) | 7 times, by 6 tests |
| `spinTick()`, `tui/live.go:178-180` | `spinInterval`, 100ms, a const (`tui/live.go:176`) | `Init` (`tui/shell.go:409`); the `spinMsg` fold (`tui/live.go:954`); `rearmSpin` (`tui/shell.go:405`), which f5 batches (`tui/shell.go:489`, `:561`) | 4 times, by 3 tests |
| `usageTick()`, `tui/usage.go:72-74` | `usageInterval`, 300s, a var "so tests don't wait on its tick" (`tui/usage.go:33`) | `pollUsage` (`tui/usage.go:83`, `:85`), which `Init` and the `usageTickMsg` fold call (`tui/shell.go:409`, `tui/live.go:1021`) | 11 times, by 4 tests |
| priority flash, `tui/actions.go:684` | `prioFlashFor`, 1.5s, a const (`tui/actions.go:643`) | the `writeDoneMsg` closure of a priority bump that leaves the effective priority unchanged (`tui/actions.go:671-688`) | never |
| upgrade wait, `tui/upgrade.go:116` | `time.Sleep(upgradePoll)`, 1s, a var (`tui/upgrade.go:22`), in a loop bounded by `upgradeWaitMax`, 10 minutes (`tui/upgrade.go:23`, `:104`) | the stop-loop command (`tui/upgrade.go:98-118`) | once, by 1 test, with `upgradePoll` set to 0 |

`tea.Tick` arms its timer when it is called, and the returned command blocks until the
timer fires (bubbletea `commands.go:154-164`: `t := time.NewTimer(d)` on line 155, the
receive on line 157). So building a tick costs no wall time, and running one costs what
is left of its interval. The stubs between a tick's build and its run are fast, which is
why each wait below is almost exactly 3s.

`pollUsage` returns `nil` when the Model has no usage reader (`tui/usage.go:79-81`), so
only a test that calls `WithUsage` builds a usage tick.

Other blocking calls in tui's non-test files are not timers. `waitScan` blocks on a
channel or a context (`tui/logsscan.go:143-153`), and the run-now host's `cmd.Wait()`
blocks on a child process (`tui/actions_io.go:360`). No test in the baseline run spent
visible time in either: `TestLogsHintsAndBindingCoverage` is the slowest Logs test at
0.83s and it is a coverage loop.

## 2. The tests that wait on the refresh tick

The probe's stacks name six tests, seven runs of the tick. Each walks a batch with a
helper that runs every member, the tick included.

| Test | Baseline | Probe run | Batch | Helper that runs the tick |
|---|---|---|---|---|
| `TestInitSetsTmuxMouse` (`tui/settings_test.go:712`) | 6.01s | 0.09s | `m.Init()`, twice in a loop (`:713-717`) | `mouseSwitch` (`tui/settings_test.go:681-708`) |
| `TestSAnyDuringInFlightSlowLoadStillReadsAll` (`tui/demand_test.go:272`) | 3.12s | 0.19s | the `tickMsg` fold (`:292-293`) | `flatten` (`tui/live_test.go:505-516`) |
| `TestGraphEntryDuringInFlightLoadKeepsCursorParkedUntilEntryLoad` (`tui/demand_test.go:239`) | 3.06s | 0.16s | the `tickMsg` fold (`:261-262`) | `flatten` |
| `TestGraphEntryDuringFastLoadReadsLineageNextTick` (`tui/tier_test.go:86`) | 3.06s | 0.10s | the `tickMsg` fold (`:99`, `:103`) | `flatten` |
| `TestF5RetriesRollupError` (`tui/drawerrollup_test.go:86`) | 3.00s | 0.05s | the `tickMsg` fold (`:95-96`) | `runCmds` (`tui/drawerrollup_test.go:27-41`) |
| `TestStatsUsageBandAndHeaderWarning` (`tui/stats_test.go:123`) | 3.00s | 0.04s | `m.Init()` (`:133`) | `runRead` (`tui/stats_test.go:92-111`) |

The six sum to 21.25s of the baseline's 154.9s.

`TestWindowedTabsGolden` (`tui/windowed_test.go:90`) is not one of them. The Chart's Notes
infer the tick from its elapsed time. It took 1.94s in the baseline and 2.19s in the probe
run, the probe log holds no stack from it, and its body renders frames and compares
hashes without building a command (`tui/windowed_test.go:90-148`). Its time is CPU.

None of the six needs the tick's message. With the tick's command yielding `nil`, all six
pass:

    $ CGO_ENABLED=0 go test -overlay /tmp/tui-wvn4m4-overlay/overlay3.json -count=1 -v -run '^(…the six…)$' ./tui/
    --- PASS: TestGraphEntryDuringInFlightLoadKeepsCursorParkedUntilEntryLoad (0.08s)
    --- PASS: TestSAnyDuringInFlightSlowLoadStillReadsAll (0.10s)
    --- PASS: TestF5RetriesRollupError (0.00s)
    --- PASS: TestInitSetsTmuxMouse (0.07s)
    --- PASS: TestStatsUsageBandAndHeaderWarning (0.03s)
    --- PASS: TestGraphEntryDuringFastLoadReadsLineageNextTick (0.07s)
    ok  	jayulabs.org/mugicrew/tui	0.356s

Each wants another member of the batch: the load (`flatten` callers fold the
`loadedMsg`), the rollup read, the usage read, or the tmux mouse call.

Only eight test sites build a refresh tick at all: six `send(t, m, tickMsg{})` calls
(`tui/comments_test.go:54`, `:83`; `tui/demand_test.go:261`, `:292`;
`tui/drawerrollup_test.go:95`; `tui/tier_test.go:99`) and two `m.Init()` calls
(`tui/settings_test.go:717`, `tui/stats_test.go:133`). The two in `comments_test.go` drop
the command.

## 3. The tests that wait on the other timers

- **Spinner frame, 100ms.** `TestSpinnerFramesAnimateThenStopAtFirstSnapshot`
  (`tui/shell_test.go:745`) runs the frame command through `spinCmds`
  (`tui/shell_test.go:720-743`) and took 0.10s in the baseline, 0s in the probe run.
  `TestInitSetsTmuxMouse` (twice) and `TestStatsUsageBandAndHeaderWarning` also run the
  frame command inside `Init`'s batch. Their 100ms is hidden under the 3s tick, because
  both timers were armed together.
- **Usage tick.** Eleven runs, all through `runRead`, in
  `TestStatsUsageFloorAndBackoff` (4), `TestGoodReadEmitsUsageRead` (3),
  `TestFailedReadEmitsNothing` (3) and `TestStatsUsageBandAndHeaderWarning` (1). Each of
  these tests calls `pinClock`, which sets `usageInterval` to 1ms
  (`tui/stats_test.go:114-121`; calls at `tui/stats_test.go:125`, `:168`,
  `tui/usageread_test.go:36`, `:61`). So each run waits 1ms. A test that called
  `WithUsage` and ran `pollUsage`'s batch without `pinClock` would wait 300s.
- **Upgrade wait.** `TestUpgradeConfirmStopsLoopWaitsThenUpgrades` reaches the sleep once
  through `drive` (`tui/upgrade_test.go:38-51`). `stubRelease` sets `upgradePoll` to 0 and
  never restores it (`tui/upgrade_test.go:31`), so the sleep is zero. The test took 0.01s.
- **Priority flash.** No test runs its command.

## 4. Waits written in the test files themselves

- `tui/runhost_test.go:215`: `TestRunNowClaimHoldsTheLockFromBeforeTheClaim` polls every
  10ms, up to 500 times, for a file a fake `bd` shell script touches
  (`tui/runhost_test.go:195-216`). It took 0.02s in both runs. It waits on a child process
  starting, not on a tui timer.
- `tui/shell_test.go:729`: `spinCmds` runs each command on its own goroutine and gives up
  after `time.After(2 * time.Second)`. A command that blocks longer counts as zero frames
  and its goroutine is left running. Neither caller hits the timeout today
  (`tui/shell_test.go:749`, `:765`; 0.10s and 0.04s in the baseline).
- `tui/initstab_test.go:414` asserts on `time.Since`. It measures time and does not wait.
  The Chart already settled that this check becomes a count.

No tui test file calls `tea.NewProgram`, so no test runs bubbletea's own loop.

## 5. The helpers that run a batch's members

Twelve places in the test files execute the members of a `tea.BatchMsg`. A member is a
`func() tea.Msg`, so none of them can tell the tick from a load without running it.

| Helper | Site | Ran a timer in the probe run |
|---|---|---|
| `flatten` | `tui/live_test.go:505-516` | refresh tick, 3 tests |
| `runCmds` | `tui/drawerrollup_test.go:27-41` | refresh tick, 1 test |
| `mouseSwitch` (also walks `tea.sequenceMsg`) | `tui/settings_test.go:681-708` | refresh tick and spinner, 1 test |
| `runRead` | `tui/stats_test.go:92-111` | refresh tick, spinner and usage tick |
| `spinCmds` | `tui/shell_test.go:720-743` | spinner |
| `drive` | `tui/upgrade_test.go:38-51` | upgrade sleep |
| `settle` | `tui/live_test.go:181-200` | none |
| `drain` | `tui/recentsacts_test.go:15-28` | none |
| `scaleDrain` | `tui/scaling_bench_test.go:111-127` | none |
| `batchSearch` | `tui/search_test.go:83-96` | none |
| inline `walk` | `tui/actions_test.go:838-851` | none |
| inline loop | `tui/xdialog_test.go:335-340` | none |

The six that ran no timer are not safe by construction. Each would wait if a test handed
it `Init`'s batch or a `tickMsg` fold's.

## 6. What one fence in TestMain covers

**All four `tea.Tick` sites can go through one seam, and a `TestMain` that swaps it for a
command with no timer removes every wait of sections 2 and 3.** The probe run is that
swap: with the four sites yielding their message at once, all 1350 tests passed and the
six 3s tests took 0.04s to 0.19s. `TestMain` already sets the package's seams once
(`tui/live_test.go:32-92`), and `usageInterval` is already a var for this purpose
(`tui/usage.go:33`).

**The fence's shape.** tui gets one package-level var that stands for `tea.Tick`. The
refresh tick, the spinner frame, the usage tick and the priority flash build their
command through it. `TestMain` replaces it with a function that arms no timer and returns
a command yielding the message at once. Under it no test can wait on any of the four,
whichever helper runs the batch. `pinClock` no longer needs to shorten `usageInterval`.
A fence that fails when a test builds a tick is not possible, because eight test sites
build one through `Update` or `Init` (section 2). A fence that fails when a test runs the
refresh tick's command is possible: the fake can log the run, and `TestMain` can turn a
non-empty log into exit 1, as `fenceBd` and `bdLeakVerdict` do for bd
(`tui/live_test.go:91-99`, `:110-138`). That fence turns six passing tests red, and four
helpers have no way to skip the member (section 5). The no-message run shows the six
would still pass once they stop running it.

**What the seam does not cover.**

- `tui/upgrade.go:116` is a `time.Sleep` inside a command, not a `tea.Tick`. It needs
  `upgradePoll` set to 0 in `TestMain`, in place of the unrestored assignment in
  `stubRelease`. The 10-minute `upgradeWaitMax` bounds a loop that only ends when
  `readLoop` reports the loop off, and `TestMain`'s `readLoop` reports it off
  (`tui/live_test.go:52`).
- A new timer in a non-test file that calls `tea.Tick`, `time.Sleep` or `time.After`
  directly bypasses the seam. So does a test that puts the real `tea.Tick` back. No test
  in the package scans its own source today (no tui test file imports `go/parser` or
  `go/ast`).
- The two waits in the test files (section 4) are not reached through any production
  seam.

## Open questions / gaps

- Whether the Spec's guard is "no test can wait" (the seam returns at once and nothing
  fails) or "a test that runs the refresh tick's command fails". The Chart's wording is
  the second. It costs a rewrite of six tests and a way for `flatten`, `runCmds`,
  `mouseSwitch` and `runRead` to leave the member out, and no such way exists today.
- What stops a new direct `tea.Tick`, `time.Sleep` or `time.After` in tui's non-test
  files. The seam does not. A source scan would be new to this package.
- Whether `spinCmds`' 2s `time.After` and the 10ms poll in `tui/runhost_test.go:215`
  count as "waiting on real time" for the Spec's target. Both are bounded and took under
  0.11s here.
- The probe ran once. It shows which tests ran a timer in that run, in file order. A
  `-shuffle` run was not made.
- Timers in packages tui calls (bd, session, eventlog and the rest) were not searched.
  The bead asked for tui's non-test files.
- The probe run's package time (192.6s) was higher than the baseline's (154.9s) at a
  higher load, so the two runs do not measure the saving. Section 2's per-test times do:
  21.25s for the six.
