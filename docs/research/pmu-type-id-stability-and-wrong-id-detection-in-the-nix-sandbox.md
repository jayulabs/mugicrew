# PMU type ids on the gate host: how stable they are, and how TestMain tells a wrong pinned id from a right one

Status: Research (input to "The tui CPU guard gives the same verdict on the same code whatever the gate host's load, clock speed or power state", mc-eopst)
Date: 2026-12-05
Bead: mc-eopst.4

## Purpose

ADR 0472 (mugicrew-the-tui-cpu-guard-reads-user-space-instructions…) makes the
tui CPU guard read user-space instructions retired on the cpu_core and cpu_atom
PMUs. It opens `PERF_TYPE_HARDWARE` counters with the PMU type id in config bits
32 and up. The nix sandbox has no `/sys`, so the prototype pinned cpu_core 4 and
cpu_atom 10. Those ids were read from sysfs on one boot
(`apps/mugicrew/docs/adr/0472-…md:115-118`). This doc answers two questions:

1. Does the kernel assign those ids the same way on every boot and across kernel
   updates on this host?
2. How would a wrong pinned id show up, and what cheap check can `TestMain` make
   without `/sys`, so that it stands down and logs instead of undercounting?

**Answers.**

1. **cpu_core is always 4.** The kernel hard-codes cpu_core at
   `PERF_TYPE_RAW` = 4 (§2). **cpu_atom is 10 only by position.** It gets the
   lowest free dynamic id at its registration. That is 10 because exactly four
   dynamic PMUs register before it on Linux 7.2 and 7.3 with this host's config
   (§2, §3). Boots of the same kernel give the same id. A kernel or config change
   that adds or removes one of those earlier registrations moves it (§3).
2. **Two kinds of wrong id behave differently.** An id that belongs to some other
   registered PMU fails the open with `ENOENT`, so the guard stands down as ADR
   0472 already requires. An id that belongs to no registered PMU (3, 34 and up,
   even 1000) opens without error and counts cpu_core instructions. The guard
   then reads cpu_core twice and cpu_atom never, with no error (§4).
   **A fixed instruction loop pinned to each allowed CPU in turn tells right from
   wrong.** It runs in about 22 ms inside the sandbox and needs no `/sys` and no
   CPU topology (§5). Comparing `time_running` across the PMUs is only a
   heuristic (§6). Binding `/sys` into the sandbox needs a host-wide nix.conf
   change by root (§7).

## 1. Sources and host

- **Kernel source: Linux 7.2.0.** The tarball is the nixpkgs fixed-output
  `linux-7.2.tar.xz`, `sha256-+f7z0UwN9TgZAm9L50RZg1wqCw3L9bW72eoZ8IKUArM=`
  (`nix derivation show /nix/store/98ypvz2si721jm85wlg5pki7jrr6anyc-linux-7.2.tar.xz.drv`).
  Its `Makefile:2-4` reads `VERSION = 7`, `PATCHLEVEL = 2`, `SUBLEVEL = 0`.
  Every `file:line` below without a version refers to this tree.
- **Next kernel: Linux 7.3.0.** The tarball is
  `sha256-hzY8JPEOBjIes2J2VSEJTpRHH2v/i84taz5A858ASVM=`. Lines from it are marked
  "7.3".
- **Running kernel: `7.2.11-200.fc44.x86_64`** (`uname -r`). Its
  `/boot/config-7.2.11-200.fc44.x86_64` has `CONFIG_CPU_SUP_INTEL=y`,
  `CONFIG_HAVE_HW_BREAKPOINT=y`, `CONFIG_KPROBE_EVENTS=y` and
  `CONFIG_UPROBE_EVENTS=y`. Fedora's patches on top of 7.2.0 were not inspected
  (see gaps).
- **CPU: `Intel(R) Core(TM) Ultra 7 258V`** (Lunar Lake). On this boot,
  `/sys/bus/event_source/devices/*/type` lists:

  | Type | PMU | | Type | PMU |
  |---|---|---|---|---|
  | 1 | software | | 11 | intel_bts |
  | 2 | tracepoint | | 12 | intel_pt |
  | 4 | cpu_core (cpus `0-3`) | | 13-15 | dmar0-2 |
  | 5 | breakpoint | | 16 | msr |
  | 8 | kprobe | | 17 | xe_0000_00_02.0 |
  | 9 | uprobe | | 18-30 | uncore_* |
  | 10 | cpu_atom (cpus `4-7`) | | 31, 32, 33 | cstate_core, cstate_pkg, power |

  Types 0, 3, 6 and 7 are not listed.
- **Toolchain:** Nix 2.34.8 (`nix --version`), Go 1.26.7, `golang.org/x/sys` v0.36.0.

## 2. How the kernel assigns a PMU type id

- **`perf_pmu_register(pmu, name, type)`** (`kernel/events/core.c:12847-12940`):
  - It sets `max = PERF_TYPE_MAX`. A caller that passes `type >= 0` gets
    `max = type` instead (`:12849`, `:12863-12864`).
  - It then calls `idr_alloc(&pmu_idr, NULL, max, 0, …)` (`:12866`).
  - It warns if a fixed type did not come back as asked (`:12870`).
  - It publishes the PMU in the idr (`:12933`) and at the **head** of the `pmus`
    list (`:12935`, `list_add_rcu` inserts after the head,
    `include/linux/rculist.h`).
- **`idr_alloc(idr, ptr, start, end, gfp)`** "Allocates an unused ID in the range
  specified by @start and @end" (`lib/idr.c:62-95`). It searches upward from
  `start` (`lib/idr.c:33-52`). Ids are therefore handed out lowest-free-first,
  starting at `PERF_TYPE_MAX`.
- **`PERF_TYPE_MAX` is 6.** The enum runs HARDWARE 0, SOFTWARE 1, TRACEPOINT 2,
  HW_CACHE 3, RAW 4, BREAKPOINT 5, then MAX
  (`include/uapi/linux/perf_event.h:30-37`).
- **Registration order up to cpu_atom:**
  1. `start_kernel` calls `perf_event_init()` (`init/main.c:1097`), which
     registers in turn:
     - `"software"` at `PERF_TYPE_SOFTWARE`, giving 1;
     - `"cpu_clock"` with type -1, giving **6**;
     - `"task_clock"` with type -1, giving **7**
       (`kernel/events/core.c:15335-15337`);
     - `perf_tp_register()`, which registers `"tracepoint"` at 2, then
       `"kprobe"` with type -1 under `CONFIG_KPROBE_EVENTS`, giving **8**, then
       `"uprobe"` with type -1 under `CONFIG_UPROBE_EVENTS`, giving **9**
       (`:11659-11668`);
     - `init_hw_breakpoint()` (`:15342`), which registers `"breakpoint"` at
       `PERF_TYPE_BREAKPOINT`, giving 5 (`kernel/events/hw_breakpoint.c:1022`).

     cpu_clock and task_clock carry `.dev = PMU_NULL_DEV`
     (`kernel/events/core.c:12434`, `:12519`). That keeps them out of sysfs
     (`:12818`), so 6 and 7 are taken but not listed in §1.
  2. `kernel_init_freeable` runs `do_pre_smp_initcalls()` before `smp_init()`
     (`init/main.c:1647-1650`). That function runs the `early` initcalls one
     after another on the boot CPU (`init/main.c:1448-1455`).
  3. `init_hw_perf_events` is an `early_initcall`
     (`arch/x86/events/core.c:2280`). On a hybrid CPU it registers each hybrid
     PMU in array order. It passes **`PERF_TYPE_RAW` for `hybrid_big` and -1 for
     the others** (`arch/x86/events/core.c:2243-2253`). Lunar Lake uses
     `intel_pmu_init_hybrid(hybrid_big_small)`
     (`arch/x86/events/intel/core.c:8666-8670`). The array follows bit order:
     index 0 is atom, `"cpu_atom"`; index 1 is core, `"cpu_core"`
     (`arch/x86/events/perf_event.h:717-719`,
     `arch/x86/events/intel/core.c:7667-7695`). So cpu_atom registers first and
     takes the lowest free id, **10**. cpu_core then takes **4**.
  4. In the whole 7.2 tree, `bts_init` is the only other `early_initcall` in a
     file that calls `perf_pmu_register` and can run on x86
     (`arch/x86/events/intel/bts.c:646`). It links after `core.o`
     (`arch/x86/events/Makefile:2,6`) and takes 11, as observed. That search
     covered every `*.c` file with both `perf_pmu_register` and
     `early_initcall`/`pure_initcall`; the rest are other architectures. Every
     other PMU in §1 registers at a later initcall level, for example
     `pt_init` (`arch_initcall`, `intel/pt.c:1893`) and `msr_init`
     (`device_initcall`, `msr.c:243`).

**Finding 2a.** This derivation gives exactly the ids observed on this boot:
1, 2, 4, 5, 8, 9, 10, 11, 12, with 6 and 7 hidden. The running Fedora kernel
therefore shows no deviation from upstream 7.2.0 in this path.

**Finding 2b.** cpu_core's 4 is fixed by code. A hybrid big-core PMU always
registers at `PERF_TYPE_RAW`. cpu_atom's 10 is 6 plus the number of dynamic
(`-1`) registrations that come before it: cpu_clock, task_clock, kprobe,
uprobe.

## 3. Stability across reboots and kernel updates

- **Across reboots of the same kernel and config: stable.** Every registration
  up to cpu_atom happens on the boot CPU, in a fixed order: `start_kernel`, then
  the early initcalls in link order, all before `smp_init()` (§2). No module can
  load that early. Nothing in that path depends on runtime state, apart from a
  failed registration (`arch/x86/events/core.c:2258-2264` unregisters the hybrid
  PMUs and returns an error).
- **Across kernel updates: stable only while the four earlier dynamic
  registrations stay.**
  - 7.3.0 keeps them: software, cpu_clock and task_clock in `perf_event_init`
    (7.3 `kernel/events/core.c:15338-15340`), and tracepoint, kprobe and uprobe
    in `perf_tp_register` (7.3 `:11650-11655`).
  - 7.3.0 also keeps the hybrid loop, big core at `PERF_TYPE_RAW` and the rest at
    -1 (7.3 `arch/x86/events/core.c:2274-2275`, `early_initcall` at `:2303`), and
    keeps atom at index 0 (7.3 `arch/x86/events/intel/core.c:7783`).
  - So 7.3 also gives cpu_atom 10 on this host.
- **What would move cpu_atom:**
  - a kernel that adds, removes or reorders a `-1` registration before the
    early initcalls (cpu_clock and task_clock are two such);
  - a kernel built with `CONFIG_KPROBE_EVENTS` or `CONFIG_UPROBE_EVENTS` off;
  - a change to the hybrid PMU array order;
  - another gate host. A CPU with a `hybrid_tiny` `"cpu_lowpower"` PMU
    (`intel/core.c:7670`) has a third core PMU that the pinned pair does not
    cover.

  No kernel ABI promises the number. Only types 0 to 5 are enumerated, and
  `PERF_TYPE_MAX` is marked `/* non-ABI */`
  (`include/uapi/linux/perf_event.h:37`).

## 4. What a wrong pinned id does

Extended-type resolution happens in `perf_init_event`
(`kernel/events/core.c:13194-13233`). For `PERF_TYPE_HARDWARE`:

- It sets `type = config >> 32` and masks the config to the low 32 bits. A type
  of 0 means `PERF_TYPE_RAW` (`:13194-13202`).
- If `idr_find(type)` finds a PMU, the open goes ahead only if that PMU has
  `PERF_PMU_CAP_EXTENDED_HW_TYPE` (or the type is RAW). Otherwise it returns
  `-ENOENT` (`:13207-13210`). On x86, only the hybrid PMUs set that capability
  (`arch/x86/events/core.c:2249`). The only other setter in the tree is
  `drivers/perf/arm_pmu.c:896`.
- If **no** PMU has that id, the kernel walks the whole `pmus` list and lets the
  first PMU that accepts the event take it (`:13224-13233`).
  - `x86_pmu_event_init` accepts any `PERF_TYPE_HARDWARE` event, whatever its
    PMU. It skips the per-CPU check when `cpu == -1`
    (`arch/x86/events/core.c:2517-2526`).
  - The list is newest-first (§2), and cpu_core registers after cpu_atom. So
    cpu_core is the first hybrid PMU the walk reaches.

Probe, measured. `/tmp/pmuprobe-mc-eopst4/main.go` is throwaway, not committed,
sha256 `ca3a3bcd…`, built `CGO_ENABLED=0` against x/sys v0.36.0.

- **Counters:** for each id t, one counter with `PERF_TYPE_HARDWARE`, config
  `t<<32 | PERF_COUNT_HW_INSTRUCTIONS`, `exclude_kernel|exclude_hv`, `pid=0`,
  `cpu=-1`.
- **Workload:** the §6 loop of the earlier research doc, 1e6 iterations, about
  7.0e6 user instructions. It ran once on each of CPUs 0-7 through
  `sched_setaffinity` on a locked thread, with the counters reset and enabled
  around each run.
- **Where it ran:** on the host, and inside the sandbox as the builder of a bare
  `derivation` (`nix build --impure -f probe.nix`). Inside the sandbox it read
  `Seccomp: 2`, `Cpus_allowed_list: 0-7`, `stat /sys: no such file or
  directory`.

Both runs gave the same pattern. These are the sandbox figures (`nix log` of the
probe derivation):

| id | open | cpu0 | cpu3 | cpu4 | cpu7 | counts as |
|---|---|---|---|---|---|---|
| 1, 2, 5-9, 11, 12, 33 | `ENOENT` | | | | | (refused) |
| 0 | ok | 7,004,909 | 7,013,098 | 0 | 0 | cpu_core |
| 3 | ok | 7,004,648 | 7,012,837 | 0 | 0 | cpu_core |
| **4** | ok | 7,004,387 | 7,012,576 | 0 | 0 | cpu_core |
| **10** | ok | 0 | 0 | 7,004,110 | 7,004,113 | cpu_atom |
| 34, 40, 63, 64, 1000 | ok | ≈7,003,000 | ≈7,011,000 | 0 | 0 | cpu_core |

CPUs 1-2 matched cpu0, and CPUs 5-6 matched cpu4.

**Finding 4a.** The prior doc's open question, "what extended types 3 and 34-63
count", has an answer. They count cpu_core, and so does every unregistered id,
not just those up to 63. This follows from the list walk above.

**Finding 4b.** Pinned ids can go wrong in three ways:

- **Wrong and registered** to a non-hybrid PMU: `ENOENT` at open. ADR 0472
  already makes the guard stand down. On this host every id from 1 to 33 except
  3 is registered. So after a shift of cpu_atom by a few places, as in §3, the
  pinned 10 would land on kprobe, uprobe, intel_bts or a similar PMU and fail
  loudly.
- **Wrong and unregistered:** opens, and silently reads cpu_core again. cpu_atom
  goes unread, so the sum is 2 × cpu_core instead of cpu_core + cpu_atom. That
  is wrong in either direction, depending on the E-core share, which ADR 0472
  measured at 18 to 43%.
- **Missing PMU** (a host with cpu_lowpower): opens fine and leaves those CPUs
  uncounted.

The second and third ways are not caught by the ADR 0472 rule. Neither is the
other silent case: both pinned ids resolving to the same PMU.

## 5. Candidate check: a fixed loop pinned to each CPU

What `TestMain` can do before it opens the ruler's per-tid counters:

1. Lock a goroutine to its thread and open one probe counter per pinned id on
   that thread (`pid=0`, `cpu=-1`, same type and config as the ruler).
2. For each CPU in `sched_getaffinity(0)`, do the following. Pin the thread to
   that CPU, reset and enable the counters, run a fixed loop of N iterations,
   disable the counters, and read them.
3. Pass only if both of these hold:
   - every allowed CPU is counted by **exactly one** probe counter, at about 7·N;
   - every probe counter is the one that counts on **at least one** CPU.

   Otherwise stand down and log the reading table.
4. Restore the thread's affinity, close the probe fds, then open the ruler.

**Finding 5a: it separates right from wrong.** In the §4 table, each wrong case
breaks a pass condition:
- A pinned id that falls back to cpu_core reads on cpus 0-3 alongside id 4. No
  counter reads on cpus 4-7, and that id never counts alone.
- A missing PMU leaves some CPUs read by no counter.
- With the right pair, 4 and 10, each CPU had exactly one reading of about
  7,004,000 (within 0.2% of 7·N) and a zero on the other counter.
- The check needs no knowledge of which CPUs are P-cores or E-cores, and no
  `/sys`.

**Finding 5b: it is cheap and works in the sandbox.**
- `sched_setaffinity` to each of CPUs 0-7 succeeded inside the sandbox. No pin
  error was logged, and `Cpus_allowed_list` was `0-7`.
- The 8 runs at N = 1e6 took 22.1 ms of loop wall time inside the sandbox
  (22.6 ms on the host). At N = 1e7 they took 409 ms.
- The tests' reading is about 412 G instructions (ADR 0472). Probe counters on a
  separate fd pair, closed before the ruler opens, add nothing to it.

**Limits.**
- If the sandbox's affinity mask ever excludes every CPU of one type, the second
  pass condition fails. The guard then stands down even though the ruler might
  be right. On this host the mask was `0-7`.
- The check proves where each counter counts. It does not prove what it counts.
  That rests on generic event 1 being instructions on each PMU, which the earlier
  research doc measured (its §2, table rows `4<<32|1` and `10<<32|1`).

## 6. Candidate check: comparing time_running across the PMUs

- A per-PMU task counter runs only while the task is on that PMU's CPUs. In the
  probe, the id-10 counter's `time_running` stayed at 0% while the thread was
  pinned to cpus 0-3. The id-4 counter's share fell on each atom run (78% → 47%
  cumulative). This agrees with the earlier research doc's Finding 2c.
- A wrong id that falls back to cpu_core has the same `time_running` and value as
  the real cpu_core counter (§4 table: each fallback row tracks id 4 to within
  about 1,600 instructions).
- **Finding 6a: this is only a heuristic.**
  - Against the tests' CPU time, the sum of the two `time_running` values is
    not a clean signal. `time_enabled` and `time_running` are summed over
    inherited threads, and `getrusage` also counts kernel time.
  - "The two counters read nearly identical values" flags a duplicate only
    after the run. It also confuses a duplicate with a run that happened to
    split evenly.
  - A run that never touched an E-core reads 0 on a correct cpu_atom counter.
    That is legitimate, so a zero is no proof either.
- The pinned loop in §5 decides up front and needs no workload assumption.

## 7. Candidate: binding sysfs into the sandbox

- `sandbox-paths` is "A list of paths bind-mounted into Nix sandbox environments"
  (`man nix.conf`, Nix 2.34.8, entry `sandbox-paths`). On this host it is
  `sandbox-paths = /bin/sh=/usr/bin/busybox` and `trusted-users = root`
  (`nix config show`).
- **Measured: a client can't add it.**
  `nix build --impure -f probe.nix --option extra-sandbox-paths /sys` printed
  `warning: ignoring the client-specified setting 'sandbox-paths', because it is
  a restricted setting and you are not a trusted user`. So the gate would depend
  on root editing the host's `/etc/nix/nix.conf`, for every build on the host.
  The repo's flake can't set it.
- **Binding only `/sys/bus/event_source` is not enough.** Its `devices/cpu_core`
  and `devices/cpu_atom` entries are symlinks to `../../../devices/cpu_core` and
  `../../../devices/cpu_atom` (`readlink`). A bind of the bus directory alone
  would leave them dangling, so `/sys/devices` (or all of `/sys`) has to be
  bound as well.
- **Finding 7a.** This is the only candidate that reads the true ids. It costs a
  host-level, root-owned nix.conf change and exposes sysfs to every derivation.
  The §5 check costs about 22 ms and changes nothing outside the repo.

## Open questions / gaps

- **Fedora's patches.** The running kernel is `7.2.11-200.fc44`. The source read
  was upstream 7.2.0, and the Fedora patch set was not inspected. The observed
  ids match the upstream derivation exactly (Finding 2a), but that is evidence
  from one boot, not a reading of Fedora's tree.
- **Kernels before 7.2.** The history of the cpu_clock and task_clock `-1`
  registrations was not traced, because no git history was available. It is not
  known whether cpu_atom had another id on earlier kernels. 7.3 is the only later
  kernel read.
- **Affinity under the real check phase.** The probe ran as a bare-derivation
  builder, not under `go test` in `buildGoModule`'s check phase. Whether the go
  test runner or stdenv narrows the CPU affinity mask was not measured. The §5
  check stands down if it does.
- **Thresholds for §5.** The probe read within 0.2% of 7·N, and 0 on the other
  counter. The tolerance the guard should use, and whether to require a strict
  zero on the other counter, are design choices left to the Spec.
- **Which design to take.** This doc compares the candidates but does not choose
  among them: the §5 self-check, the §7 host bind, or keeping the pinned ids
  without a check.
