# ADR 0472: The tui CPU guard reads user-space instructions retired on both core types, with a budget of 1.3 times the gate median

Status: Accepted
Date: 2026-12-05

Chart mc-eopst (the tui CPU guard gives the same verdict on the same code
whatever the gate host's load, clock speed or power state). Decided with the
human in the prototype session mc-eopst.3. Amends ADR 0448
(mugicrew-the-tui-test-binary-fails-over-a-cpu-budget…): its ruler, its
figure and its timeout reasoning. Its other rules stand: the guard is armed
only in the gate, stands down under `-race`, and stands down with `GOGC` set.

The throwaway is on `refs/mugicrew/prototypes/mc-eopst`.
`apps/mugicrew/tui/prototype-rulers/` there holds:

- the recorder (`../proto_ruler_test.go`);
- the runners;
- `results.jsonl`, every run quoted here;
- the page `rulers.html`.

How the counters are opened is in
`docs/research/instructions-retired-counter-from-a-cgo-free-go-test-binary-in-the-nix-sandbox.md`.

## Context

The guard read `getrusage` CPU-seconds against a 63.2 s budget. On battery,
the same code read 82 to 91 s and failed every gate. ADR 0448 measured load,
but never clock speed or power state. The gate host is this laptop alone: an
Intel Core Ultra 7 258V with 4 P-cores and 4 LP E-cores, and no SMT.

## Decision

- **The ruler is user-space instructions retired by the tui test binary's own
  process.** It is summed over the cpu_core and cpu_atom PMUs. `TestMain` opens
  the counters on every existing thread, with `inherit` and `inherit_thread`,
  and reads them after `m.Run`. Child processes stay outside the reading, as
  before.
- **The budget is 1.3 times the figure.** The figure is the median of at least
  five of the guard's own readings inside the gate (`nix build`, check phase),
  never standalone ones. On the prototype commit the gate median was 412.0 G,
  so the budget would be about 536 G.
- **When the counters cannot be read, the armed guard stands down and logs
  that it did.** That includes a refused open, a missing PMU, or a short read.
  It never fails the gate on a missing reading (settled at the Survey).
- **No calibration workload and no CPU-seconds budget.** CPU-seconds may still
  be logged beside the instruction count.

## Why

One fixed commit (Chart branch at 21d4224d plus the recorder), Go 1.26.7. A
2×2 grid of power state and load. Each cell ran 5 standalone runs and 5 gate
runs, 40 in all.

Power states:

- **Battery:** tuned `powersave`, no_turbo=1, energy preference `power`, capped
  at 2.2 GHz.
- **AC:** tuned `balanced`, turbo on, P-cores up to 4.7 GHz.

Load levels:

- **Quiet:** the loop paused, load 1 to 4.
- **Loaded:** 2 to 4 back-to-back un-niced `nix build`s of mugicrew, load 6
  to 28.

| Ruler | Max ÷ min, all 40 | Gate runs only | Worst cell |
|---|---|---|---|
| CPU-seconds (getrusage) | 2.52 (36.2 to 91.3 s) | 2.39 | 1.08 |
| Instructions retired | **1.013** (411.9 to 417.2 G) | **1.006** | 1.008 |
| CPU ÷ calibration, eight threads | 1.22 | 1.22 | 1.11 |
| CPU ÷ calibration, one thread | 1.40 | 1.29 | 1.20 |
| CPU ÷ calibration, 32 MiB walk | 1.57 | 1.56 | 1.17 |

- **CPU-seconds follow the clock and nothing else measured.** Every cell
  retired about 413 G instructions in 129 to 135 G user cycles, at 3.05 to
  3.19 instructions per cycle. Gate medians:
  - AC quiet: 36.6 s, P-cores at 3.9 GHz.
  - AC loaded: 63.6 s. Package power is shared, so busy neighbours pull the
    clock to about 2.0 GHz.
  - Battery: 79.7 to 85.9 s, at 1.5 to 1.6 GHz.

  So load moves CPU-seconds 1.7 times on AC, through the clock. Instructions
  per cycle stayed flat under un-niced load, which refutes the contention
  hypothesis on this host. The E-core share of running time ranged from 18 to
  43% with no effect on the instruction count. ADR 0448's "CPU time does not
  follow load" held only at the clock it was measured at.
- **A calibration ratio does not cancel the clock.** A one-thread workload
  lands on a P-core or an E-core, and the two scale differently: 3.9 against
  3.1 GHz on AC, 1.6 against 1.5 on battery. Eight threads average that out but
  still spread 1.22, which is most of a 30% margin.
- **1.3 times catches a regrowth of about 30% on every run** (1.3 ÷ 1.006). The
  noise is about 1%, so the multiplier is the regrowth promise itself. That
  promise is about 30 to 40% (settled at the Survey). 1.2 times would catch
  about 20%. ADR 0448 rejected 1.2 against 14% noise; this ruler doesn't have
  that noise, but the human kept 1.3 as the promise.
- **The gate reads about 0.25% fewer instructions than standalone** (412.0
  against 413.1 G, quiet), and load adds 0.3 to 1%. That is why the figure
  comes from gate readings only.

## Timeout headroom

The budget no longer bounds wall time; this is recorded instead, as the Survey
settled. The slowest cell measured is the loaded battery gate, at a median of
0.26 s wall per G instructions. The worst single run was 0.29, standalone at
load 9. A run sitting at a 536 G budget therefore takes about 140 s there, and
about 156 s at worst, against Go's 600 s timeout. This grid's load went up to
28. The starved runs of ADR 0448 (burners at load 72 to 95, a 5.6 times wall
stretch) were not repeated.

## Consequences

- The figure is re-measured, never scaled, when any of these change: the Go
  version, the collector setting `TestMain` uses, or the gate host. That rule
  carries over from ADR 0448. Clock speed and power state no longer count.
- The PMU type ids (cpu_core 4, cpu_atom 10 on this host) cannot be read
  inside the sandbox, which has no `/sys`, so they are pinned in the test
  package. A pinned-loop self-check in `TestMain` proves, before the counters
  open, that each id counts on the CPUs it claims and no others (see
  `docs/research/pmu-type-id-stability-and-wrong-id-detection-in-the-nix-sandbox.md`,
  §5). A failed check is a logged stand-down of the guard, never a failed gate.
  An affinity mask excluding every CPU of one core type also fails it.
- With AC plugged in, tuned stayed on `powersave` (turbo off) until the
  profile was switched by hand. Under this ruler that no longer changes the
  verdict.
