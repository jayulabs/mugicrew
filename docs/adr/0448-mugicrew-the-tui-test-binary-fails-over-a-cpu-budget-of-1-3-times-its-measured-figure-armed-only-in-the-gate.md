# ADR 0448: the tui test binary fails over a CPU budget of 1.3 times its measured figure, armed only in the gate

Status: Accepted
Date: 2026-11-29

Chart mc-wvn4m (The tui package's test run stays far inside Go's 10-minute
timeout while other gates run on the host), settled by its prototype
mc-wvn4m.5 with the human. The throwaway is on
`refs/mugicrew/prototypes/mc-wvn4m` (first parent of its tip);
`apps/mugicrew/tui/prototype-cpu-guard/` there holds the recorder, the runners,
`results.jsonl` (every run quoted here) and the page `cpu-guard.html`.

## Context

The Chart cuts the tui test binary from about 150 CPU-seconds to 65 or less
(`docs/research/tui-test-cpu-cuts-measured-and-the-65-second-target.md`
reaches about 56). Nothing then stops the exhaustive loops growing back until
a loaded host turns the growth into a 10-minute timeout. A guard in `TestMain`
that fails the binary over a CPU budget would stop it, but the human ruled it
in only if it cannot itself fail on unchanged code: a flaking guard recreates
the failure the Chart ends.

## Decision

`TestMain` in `apps/mugicrew/tui` reads the process's own user plus system
CPU time after `m.Run` and fails the binary when it is over a budget.

- **The budget is 1.3 times the built code's measured figure.** The Build
  fixes the number in CPU-seconds from the guard's own reading of the built
  code: the median of at least five runs inside the gate. At about 56 that is
  about 73. The figure is not taken from the 65 target, nor from a reading
  made with `time`, which also counts child processes. (Amended by ADR 0472 (mugicrew-the-tui-cpu-guard-reads-user-space-instructions…): the
  figure is in user-space instructions retired, not CPU-seconds; still 1.3
  times the median of at least five gate readings.)
- **It arms only in the gate.** The flake's check phase sets an environment
  variable; without it the guard does not fail the binary. The budget is
  absolute CPU-seconds on the gate's host, so a plain `go test` on a slower
  machine must not fail on it.
- **It reads `getrusage(RUSAGE_SELF)`**, not `runtime/metrics`. (Amended by ADR 0472 (mugicrew-the-tui-cpu-guard-reads-user-space-instructions…): it
  reads the process's own user-space instructions retired, summed over the
  cpu_core and cpu_atom PMUs, and stands down when the counters cannot be read.
  CPU-seconds follow the clock: the same code read 36.6 s on AC and 85.9 s on
  battery under load.)
- **It stands down under `-race`.**

## Why

Measured on the unchanged tests (1350 tests, chart branch at 119c0543, Go
1.26.7, 8 cores), user plus system CPU-seconds of the test binary:

| Condition | Runs | Min | Max | Max ÷ min | Wall, median |
|---|---|---|---|---|---|
| Quiet host, load 6 to 15 | 5 | 149.8 | 159.0 | 1.06 | 154 s |
| Eight binaries side by side, load about 20 | 8 | 156.5 | 162.1 | 1.04 | 271 s |
| Eight binaries starved by 50 burner threads, load 72 to 95 | 8 | 150.9 | 156.6 | 1.04 | 855 s |
| Inside the gate (`nix build`, check phase) | 5 | 145.7 | 157.7 | 1.08 | 144 s |
| All four | 26 | 145.7 | 162.1 | 1.11 | |

- **CPU time does not follow load.** Wall time stretched 5.6 times in the
  starved runs; CPU time stayed in the quiet band. (Amended by ADR 0472 (mugicrew-the-tui-cpu-guard-reads-user-space-instructions…): true only at
  a fixed clock; on AC, load pulls the shared clock down and CPU time
  goes 1.7 times.) The worst of the 26 runs is
  3% over the quiet median (157.2).
- **1.3 times leaves 26% over the worst run seen**, catches a regrowth of
  about 40% on every run (some runs from about 26%), and a run sitting at the
  budget takes about 405 s when starved as above, against Go's 600 s, which
  corresponds to about 108 CPU-seconds at that stretch. (Amended by ADR 0472 (mugicrew-the-tui-cpu-guard-reads-user-space-instructions…): the
  budget no longer bounds wall time; ADR 0472 records about 140 s at the
  budget in the slowest power state and load measured.)
- **1.5 times was chosen first, against the earlier 45 target, and dropped**
  when the target moved to 65: at 56 it is 84 CPU-seconds, about 467 s
  starved. **1.2 times was rejected**: 16% headroom, against three-run steps
  in the cuts prototype that spread 14% from lowest to highest.
- **Flags.** `-cover` 160.9 to 163.4 and `-cpuprofile` 143.5 to 145.1 stay
  inside the budget. `-race` is 746.9, about five times the figure, and needs
  cgo, which the gate turns off; no budget covers it.
- **The garbage collector is part of the figure.** `GOGC=off` gives 108.0 to
  116.0 and `GOMAXPROCS=1` 118.3 to 123.7, so the budget holds only for the
  collector setting and processor count it was measured at. The runtime's own
  collector metric is a wall-time estimate: it read 361 CPU-seconds in starved
  runs whose whole process used 153.

## Consequences

- The budget number is re-measured, not scaled, whenever the collector
  setting `TestMain` uses, the gate's host or the Go version changes.
- The spread and the 5.6 stretch were measured on the uncut code at the
  default collector setting. The cut code sets the collector percent to 400
  and was not measured here; the last two steps of the cuts prototype, run at
  load 72 to 94, spread 1.04 and 1.05 over three runs each.
- The starved runs put the burners at nice 19 and the measured binaries at
  nice 15, so other sessions' gates kept their CPU. An un-niced load of 50 to
  70 was not run.
- In the starved runs 4 of 8 binaries failed
  `TestInitStatsOfStaysCheapOnALargeGraph` on its 50 ms wall-clock check (53
  to 101 ms), the check the Chart already replaces with a count.
- Child processes of the test binary (4 to 7 CPU-seconds per run) are outside
  the guard's reading.
