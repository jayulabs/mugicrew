# Instructions retired from a CGO-free Go test binary, on both core types, inside the nix sandbox

Status: Research (input to "Which ruler reads the same on the same tui commit across the gate host's power states and load: CPU-seconds, instructions retired, or a calibration ratio", mc-eopst)
Date: 2026-12-04
Bead: mc-eopst.2

## Purpose

The tui CPU guard (`apps/mugicrew/tui/cpuguard_test.go:21-30`) reads CPU-seconds
from `getrusage(RUSAGE_SELF)`. One alternative ruler is instructions retired. This doc
answers whether `TestMain` in `apps/mugicrew/tui`, built with `CGO_ENABLED=0`
(`apps/mugicrew/flake.nix:53`), can count its own user-space instructions retired,
across all its threads, on both the cpu_core and cpu_atom PMUs of the gate host, and
read the count inside the nix build sandbox at `perf_event_paranoid` 2. It covers
which syscalls and event encodings work, how a failed open shows up, and what the
sandbox takes away.

**Answer: yes, with two conditions.** (a) The binary must open one counter per core
type, using `PERF_TYPE_HARDWARE` with the PMU type in the high 32 bits, and must
cover threads that already exist (§4). (b) The sandbox has no `/sys`, so the
binary can't find the PMU type ids there (§5). The syscall itself is allowed in
the sandbox, and the counts in the sandbox match the counts outside it (§3, §4).

## 1. Host and toolchain the findings were measured on

- CPU `Intel(R) Core(TM) Ultra 7 258V`, 8 CPUs (`/proc/cpuinfo`, `nproc`). The host
  matches the epic's triage notes (battery, governor powersave): during the runs
  `/sys/class/power_supply/AC*/online` read `0`, `scaling_governor` read `powersave`,
  and load average was 9.01 / 11.27 / 14.16 (`uptime`).
- Kernel `7.2.11-200.fc44.x86_64` (`uname -r`). `/proc/sys/kernel/perf_event_paranoid`
  = `2`.
- Go `go1.26.7 linux/amd64`. `golang.org/x/sys v0.36.0` (`apps/mugicrew/go.mod`).
- Nix `2.34.8`, nix-daemon active, `sandbox = true`, `filter-syscalls = true`,
  `allow-new-privileges = false`, `sandbox-paths = /bin/sh=/usr/bin/busybox`, no
  `extra-sandbox-paths` (`nix config show`).
- Hybrid PMUs in sysfs (`/sys/bus/event_source/devices/`):

  | PMU | `type` | `cpus` | `events/instructions` | `caps/pmu_name` |
  |---|---|---|---|---|
  | `cpu_core` | `4` | `0-3` | `event=0xc0` | `lunarlake_hybrid` |
  | `cpu_atom` | `10` | `4-7` | `event=0xc0` | `lunarlake_hybrid` |

  Both PMUs have `format/event` = `config:0-7`.

## 2. Event encodings, from the ABI headers and x/sys

- `include/uapi/linux/perf_event.h` (kernel-headers-7.2.4,
  `/usr/include/linux/perf_event.h:40-56`): for `PERF_TYPE_HARDWARE` the `config` layout is
  `0xEEEEEEEE000000AA`, where AA is the hardware event id and EEEEEEEE is the PMU
  type id. `PERF_PMU_TYPE_SHIFT` = 32 and `PERF_HW_EVENT_MASK` = `0xffffffff`. "If the PMU
  type ID is 0, PERF_TYPE_RAW will be applied."
- On this host `PERF_TYPE_RAW` = 4 (`perf_event.h:34`), and 4 is also cpu_core's
  sysfs type. A raw event of type 4 is therefore a cpu_core event.
- x/sys v0.36.0 has everything needed without cgo:
  - `unix.PerfEventOpen` (`zsyscall_linux.go:1335`) is a plain `Syscall6(SYS_PERF_EVENT_OPEN, …)`.
  - The `PerfEventAttr` struct is at `ztypes_linux.go:1049`.
  - Also present: `PERF_TYPE_HARDWARE` (`ztypes_linux.go:1135`), `PERF_COUNT_HW_INSTRUCTIONS`
    (`:1143`), `PERF_FORMAT_TOTAL_TIME_ENABLED/RUNNING` (`:1278-1279`), `PERF_PMU_TYPE_SHIFT`
    (`zerrors_linux.go:2446`), `PERF_FLAG_FD_CLOEXEC` (`:2372`), and the bit masks
    `PerfBitDisabled`, `PerfBitInherit`, `PerfBitExcludeKernel`, `PerfBitExcludeHv`
    (`ztypes_linux.go:1104-1110`) and `PerfBitEnableOnExec` (`:1116`).
  - Missing: x/sys v0.36.0 has no constant for `inherit_thread`. That field is bit 35
    of the attr bitfield (`perf_event.h:464`, counted from `disabled` = bit 0), so
    the binary writes it as `1<<35`.
  - Also missing: `unix.SizeofPerfEventAttr`. The probe set `Size` to
    `unsafe.Sizeof(unix.PerfEventAttr{})`.

Probe results (§3 table, rows 2.x). A fixed integer loop of 100e6 iterations ran on
one thread pinned to CPUs 0-3, then on CPUs 4-7, and should retire about 700e6 user
instructions on either core type:

| Encoding | pinned to core 0-3 | pinned to atom 4-7 |
|---|---|---|
| `PERF_TYPE_HARDWARE`, config `1` (no PMU type) | 700,059,110 | 272 |
| `PERF_TYPE_HARDWARE`, config `4<<32 \| 1` | 700,031,063 | 272 |
| `PERF_TYPE_HARDWARE`, config `10<<32 \| 1` | 272 | 700,038,706 |
| type `4`, config `0xc0` | 700,031,362 | 272 |
| type `10`, config `0xc0` | 272 | 700,036,339 |

**Finding 2a.** The generic event without a PMU type counts only on cpu_core. A
thread running on an atom CPU goes uncounted. The ruler needs **two counters**, one
per PMU, and their sum. Either encoding works: extended `PERF_TYPE_HARDWARE` or the
raw sysfs type with `event=0xc0`.

**Finding 2b.** One user-space instruction stream retired the same number of
instructions on either core type, within 0.002% (700.03M against 700.04M). So
summing the two PMUs does not depend on where the scheduler put a thread, at least
for this loop.

**Finding 2c.** `time_running` is less than `time_enabled` on a per-PMU task
counter whenever the task spends time on the other core type. The reason is that
the event is scheduled only while the task is on that PMU's CPUs. Example: the
cpu_core counter during the atom-pinned run read run/en 252,472,369 / 567,360,448
ns. That gap does not mean the counter was multiplexed, so the ruler must not
scale the count by `enabled/running`.

## 3. Permission at paranoid 2 and how a failed open is told apart

- perf_event_open(2) (man-pages 6.13, section Files): paranoid `2` means "allow
  only user-space measurements". The EACCES entry under Errors lists "not setting
  exclude_kernel when the paranoid setting requires it". `pid == 0 and cpu == -1`
  "measures the calling process/thread on any CPU" (section Arguments) and needs no
  capability. When `pid > 0`, the call is governed by CAP_PERFMON or a ptrace
  read-access check. For a thread of the binary's own process, opened by the same
  uid, that check passed in every run.
- Observed, both outside and inside the sandbox:
  - Without `exclude_kernel`, the open fails `EACCES (13)`.
  - With `exclude_kernel|exclude_hv`, every encoding in §2 opens.
  - An unregistered type (999) fails `ENOENT (2)`.
- Every open that succeeded also read back the full 24 bytes (value,
  time_enabled, time_running).
- What each errno means for the guard:
  - `ENOENT` or `ENODEV`: no such PMU or type on this host. The man page lists
    ENOENT for "type setting is not valid" and ENODEV for "not supported by the
    current CPU".
  - `EACCES` or `EPERM`: paranoid or capability refusal, or `exclude_kernel` was
    not set.
  - `ENOSYS`: the syscall is unavailable.
  - `EINVAL`: a bad attr.

  `unix.ErrnoName` names each errno. The guard can report any of these as an
  unreadable ruler, the same way `cpuGuardVerdict` reports a failed getrusage
  (`cpuguard_test.go:41-45`).

## 4. inherit and a multithreaded Go process

- perf_event_open(2), `inherit`: it "applies only to new children, not to any existing
  children at the time the counter is created (nor to any new children of existing
  children)".
- `inherit_thread` (since Linux 5.13): "disables the inheritance of the event to a
  child process. Only new threads in the same process (which is cloned with
  CLONE_THREAD) will inherit the event."

The Go runtime already runs several threads by the time `TestMain` runs: the probe
counted 5 entries in `/proc/self/task` at `main` start. Any of those threads can
later clone more threads. The probe ran a workload of 8 goroutines × 50e6 loop
iterations, expected to retire about 2.80e9 instructions: 4 goroutines each locked
to a fresh OS thread, and 4 unlocked. Both PMUs were summed:

| Way of opening | outside sandbox | inside `nix build` |
|---|---|---|
| 3a. `pid=0`, inherit, opened in `main` (like `TestMain`) | 427,541,584 | 393,852,907 |
| 3b. one counter per tid in `/proc/self/task` (`pid=tid`), inherit | 2,800,389,934 | 2,800,374,944 |
| 3c. counters on a locked thread with inherit + `enable_on_exec`, then re-exec self as a child | 2,801,199,610 | 2,801,160,623 |

**Finding 4a.** Opening on the calling thread alone undercounts by about 85%. New
Ms are cloned from threads that existed before the counter (§4 man-page quote), so
they never inherit it. A plain `pid=0` counter in `TestMain` is **not** a usable
ruler.

**Finding 4b.** Both of these cover the whole process, to within 0.03% of the
expected count:
- (3b) open a pair of counters for every existing tid, with inherit.
- (3c) re-exec the test binary under counters armed with `enable_on_exec`.

3b has a race the probe did not exercise: a thread cloned between the read of
`/proc/self/task` and the opens goes uncounted. To close it, re-list the tids until
the list stops changing. 3c is free of the race, because the child's every thread
descends from the counted thread.

**Finding 4c.** Plain `inherit` also follows forked **child processes**: per-tid
counters went from 2,801,234,802 to 5,603,315,296 after the binary ran a
2.80e9-instruction child. With bit 35 (`inherit_thread`) set, they stayed at
2,801,045,507 → 2,801,198,805 (inside the sandbox: 2,800,683,386 → 2,800,769,583).
`inherit_thread` therefore keeps the scope of the current reading, which counts
this process only and leaves child processes out (`cpuguard_test.go:22-24`). 3c
can't use `inherit_thread`: the measured process is itself a forked child, so with
3c every process the tui tests spawn would be counted.

## 5. The nix build sandbox

The probe ran as a static `CGO_ENABLED=0` binary in a bare `derivation`, with the
binary itself as the builder. It reported, inside the sandbox:

- `/proc/self/status`:
  - `Seccomp: 2`, `Seccomp_filters: 1`, `NoNewPrivs: 1`, `CapEff: 0000000000000000`,
    `Uid: 1000`.
  - Outside, by contrast: `Seccomp: 0`, `NoNewPrivs: 0`.
- `/proc/sys/kernel/perf_event_paranoid` reads `2`. The sysctl is host-wide and
  visible inside the sandbox.
- **perf_event_open is not blocked by the sandbox's seccomp filter.** Every open that
  succeeded outside also succeeded inside, with the same errnos for the refusals and
  the same counts (tables in §2 and §4).
- **`/sys` does not exist in the sandbox.** `stat /sys` returned "no such file or
  directory", and `/sys/bus/event_source/devices/cpu_core/type` was unreadable. The
  binary therefore **can't discover the PMU type ids** (4, 10) the way perf does. The
  in-sandbox probe used ids copied from the host's sysfs.
- Probing for the type ids without sysfs is not reliable. A scan of types 0-63
  found the following, identical inside and outside the sandbox:
  - Extended `PERF_TYPE_HARDWARE` config `t<<32|1` opened for t = 0, 3, 4, 10 and
    every t from 34 to 63. An accepted open therefore does not show that `t` is a
    core PMU.
  - Raw config `0xc0` opened for t = 2, 4, 10 and failed with `EACCES`, `EINVAL` or
    `ENOENT` elsewhere.
  - Picking "the dynamic types ≥ 6 where raw `0xc0` opens as a task event" happens
    to pick out just cpu_atom (10) here. That is a heuristic tied to this host's PMU
    list, not an ABI.
- Ways to get the ids into the check phase:
  - Pin the ids as constants for the gate host, re-measured when the gate host
    changes, as `tuiCPUBudget` already is (`cpuguard_test.go:17-18`).
  - Have the host add `/sys` (or just `/sys/bus/event_source`) to the sandbox via
    nix `extra-sandbox-paths`. This makes the gate depend on host nix config.
  - Pass the ids in from outside the derivation. This is impure.

  This doc does not choose among them.

## 6. What the ruler prototype can use

On this host, inside the sandbox, the following reads the tui test binary's own
user-space instructions retired across both core types:
- Syscall: `unix.PerfEventOpen(attr, tid, -1, -1, unix.PERF_FLAG_FD_CLOEXEC)`, then
  `unix.Read` of 24 bytes per fd.
- Events: two per tid, `PERF_TYPE_HARDWARE` with config `4<<32|1` (cpu_core) and
  `10<<32|1` (cpu_atom). Raw type 4 and type 10 with config `0xc0` give equal
  counts (§2).
- Attr bits: `disabled|inherit|exclude_kernel|exclude_hv|inherit_thread(1<<35)`.
- `read_format`: `TOTAL_TIME_ENABLED|TOTAL_TIME_RUNNING`.
- Tids: every tid in `/proc/self/task`, opened in `TestMain`, re-listed until the
  list is stable, then enabled. Alternatively, re-exec the binary (3c) and accept
  that child processes are counted.
- Sum the counts. Don't scale by enabled/running (§2c).

A failed open is `ENOENT`/`ENODEV` (no PMU), `EACCES`/`EPERM` (paranoid or
`exclude_kernel`) or `ENOSYS`. The guard reports any of them as an unreadable ruler,
not as over budget.

Probe reproduction (throwaway, not committed): `/tmp/peprobe/main.go`, sha256
`488d49fa…`, built with `CGO_ENABLED=0 GOFLAGS=-mod=mod GOPROXY=off go build` against
x/sys v0.36.0. Inside the sandbox it ran as the `builder` of a bare
`derivation { system = "x86_64-linux"; builder = <probe>; … }` under
`nix build --impure -f`. The fixed workload is
`x = x*6364136223846793005 + 1442695040888963407` repeated n times, which retires
about 7 instructions per iteration.

## Open questions / gaps

- **PMU type ids in the sandbox.** Pin them, bind `/sys` through
  `extra-sandbox-paths`, or pass them in impurely? This is the open design choice
  for the prototype (§5).
- **Stability of the ids across boots.** No primary source was found that says
  whether the ids (cpu_core 4, cpu_atom 10) stay the same across boots or kernel
  updates. The kernel source that assigns dynamic PMU types was not available
  locally, so the ids were observed only on this boot.
- **The kernel behind the observations.** Three behaviours are observed, not cited
  from kernel source:
  - Reading an inherited counter includes still-running inherited threads (3b and
    3c read the full count before those threads exit).
  - The generic event with no PMU type binds to cpu_core alone.
  - Extended types 3 and 34-63 are accepted.
- **What extended types 3 and 34-63 count.** The open was accepted but these
  counters were not read.
- **Instructions on the real workload.** Whether instructions retired stay the same
  across power states for the real tui tests (scheduler- and timing-dependent
  paths, spin-waits, GC pacing) is the question of "Which ruler reads the same on
  the same tui commit across the gate host's power states and load: CPU-seconds,
  instructions retired, or a calibration ratio". This doc shows only that the
  counter is readable, and that it is the same on both core types for a fixed loop.
- **The real check phase.** The probe ran as a bare-derivation builder, not under
  stdenv's `buildGoModule` check phase with `go test`. The seccomp filter and
  mounts come from the nix daemon for every build, so the result should carry over,
  but it was not run through `apps/mugicrew/flake.nix` itself.
- **Gate host identity.** This machine was taken to be the gate host, based on the
  epic's triage notes (battery, powersave, load). If the gate runs elsewhere, the
  type ids and CPU lists in §1 must be re-read there.
