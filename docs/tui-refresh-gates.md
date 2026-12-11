# v2 TUI refresh gates: baseline vs now

Re-measure of the three pass gates of the tiered-refresh Spec (FR1–FR3, FR8,
FR20, FR31) with every fix of the Checkpoint landed. Baseline is the prototype
*Where the v2 TUI refresh spends its cost under load*
(`refs/mugicrew/prototypes/mc-wg4f`).

## Method

The prototype's counting (`MUGICREW_PROBE` exec/span/mark events; `lat.py`,
`cpu.sh`) was patched in temporarily onto the Checkpoint tip and built to a
scratch binary; that probe tooling is not committed. The `MUGICREW_PPROF` CPU
profile hook, by contrast, is committed and present in any mugicrew build:
launch mugicrew with `MUGICREW_PPROF` set to a file path (absolute recommended,
since the TUI runs in its own tmux pane) and the profile of the TUI's run is
complete once the TUI exits; unset means no profiling. Open it with
`go tool pprof`. The v2 TUI ran in a 200×50 tmux pane against the live host repo with the loop
on (~2,660 beads). Keys were `j`/`k` every 0.5 s, 40 per tab, matched to the
next completed `View` after the keypress. CPU is the TUI process's own plus
reaped children (`/proc/<pid>/stat`, dolt excluded) over 60 s idle.

**Load caveat:** the live crew during this run was 0 HITL and 2 AFK, lighter
than the reference's 1 HITL + 4–5 AFK, so the dolt server was less contended.
The TUI's own cost (CPU, subprocess counts, in-process work) does not depend on
that; the `bd` wall time does. Re-run under the full reference load if the
margin on Logs or Settings (below) matters.

## Results

| Gate | Baseline | Now | Gate | |
|---|---|---|---|---|
| keypress→redraw p95, Ideate | 71 ms | 40 ms | ≤ 150 ms | pass |
| Defog | – | 11 ms | ≤ 150 ms | pass |
| Execute | – | 26 ms | ≤ 150 ms | pass |
| Graph | 10,258 ms | 8 ms | ≤ 150 ms | pass |
| Initiatives | – | 8 ms | ≤ 150 ms | pass |
| History | – | 10 ms | ≤ 150 ms | pass |
| Stats | – | 8 ms | ≤ 150 ms | pass |
| Logs | – | 84 ms | ≤ 150 ms | pass |
| Settings | – | 110 ms | ≤ 150 ms | pass |
| focus mode | 165 ms | 10 ms | ≤ 150 ms | pass |
| TUI+children CPU, idle Ideate | 12.3 s/min | 3.24 s/min | ≤ 6 s/min | pass |
| TUI+children CPU, idle Graph | 53.5 s/min | 4.42 s/min | ≤ 6 s/min | pass |
| subprocesses per fast refresh | 16 | 4–5 | ≤ 8 | pass |
| subprocesses per slow refresh | 16 | 14 | ≤ 16 | pass |

Graph p50 went from 4,049 ms to 7 ms. Baseline p95 is only recorded for the
tabs the Spec names.

## Watch

Settings (110 ms) and Logs (84 ms) are the tightest tabs and are the only ones
above ~40 ms; Settings' p95 is the highest of the nine.

The slow tier now reads the default closed set in two bd processes (`bd sql`
for the id set, one `bd list --all --id`) instead of one `bd list --all`
(ADR 0232), so a slow refresh costs one more. With the direct path up (ADR 0497) it is no
bd process: the skeleton and the closed set are two direct reads in one transaction, run
only after a probe change, at most once per 60 s, with age-out worked out in memory. The two
bd processes and the 30 s cadence remain the fallback.

## After the scaling Checkpoint (mc-5yyk)

Graph and Logs now load, hold and format only what is shown. In-process, at 200×50
over the synthetic 10k beads / 100k events (`BenchmarkScaling`,
`docs/tui-scaling-baseline.md`), one keypress→redraw costs 0.8 ms (Logs), 11 ms
(Logs under a `/` filter, with its whole-log scan drained) and 13 ms (Graph under `s any`),
all inside the ≤ 150 ms gate with the tabs' bd/tmux/git reads stubbed.

Re-measured live after this Checkpoint: the TUI ran in a 200×50 tmux pane on the live
host repo with `MUGICREW_PPROF` set and `bd`/`git`/`tmux` shimmed to log every exec.
Counting every process the TUI itself spawns (bd's own `git` children excluded), a
steady-state slow refresh is **14** (3 bd, 4 tmux, 7 git) and a fast refresh 4–5, inside
the ≤ 16 / ≤ 8 gates. Before the fix below it was 20 slow / 10 fast: `git rev-parse
--git-common-dir` ran about six times per refresh (tmux socket path, event log, loop
lock), so `git.CommonDir` now memoizes a success per cwd. The TUI's own CPU over a 38 s
idle Ideate run was 1.2 s (about 1.9 s/min, children excluded), under the ≤ 6 s/min gate.

Keypress→redraw p95 and idle CPU were then re-measured live by the Method above (200×50
pane on the live host repo, loop on, 5 AFK, machine load average 10–14, `j`/`k` every
0.5 s, 40 per tab; Stats and Settings have no cursor, so `?` toggles the overlay as their
redraw): Ideate 33 ms, Defog 44 ms, Execute 47 ms, Graph 86 ms, Initiatives 46 ms,
History 31 ms, Stats 30 ms, Logs 23 ms, Settings 75 ms, all inside ≤ 150 ms. A first pass
read Defog 165 ms and Execute 196 ms on their first visit under load; a repeat of both
read 44 / 47 ms (p50 29 / 26 ms). The first-visit cost was not isolated; it is
likely a cold first build of each tab's rows under that load (the repeat is warm), so
treat the repeat as the steady figure and the first visit as unmeasured against the gate. Idle CPU over 60 s, TUI plus reaped children: Graph
4.35 s/min, Ideate 4.92 s/min, both under ≤ 6 s/min.

## dolt CPU gate for the polling reads (Chart mc-84ply)

The polling reads are gated by a change probe and read directly (ADR 0494
(mugicrew-gated-polling-reads-go-direct)). They must keep the Bead Graph's dolt
sql-server CPU, read from `/proc/<dolt pid>/stat`, within these limits:

| Gate | Limit |
|---|---|
| loop + 1 idle TUI | ≤ 1 s/min |
| each further idle TUI | ≤ 0.3 s/min more |

Both are measured idle. Figures under the reference crew's load (1 HITL +
4–5 AFK) are reported next to them, not gated. ADR 0495
(mugicrew-polling-gate-scales-per-tui) sets the margin. It also has the TUI
work out Ready from its OpenSet in memory, so each fire is one read. Prototype
baseline (mc-84ply.4), loop + 1 TUI with two reads per fire: 0.63 s/min idle,
0.80 s/min under load.

### Measured on the real build (mc-fsyf3.7)

2026-12-10, bd 1.3.4 (dolt 2.5.0 as bd 1.3.4 launches it), mugicrew built from
`effort/mc-fsyf3.7` (the Checkpoint's slices 1–6), `CGO_ENABLED=0`. These figures predate the
`bd undefer` wake and the defer clock (one indexed `SELECT` per 30 s window on the direct
connection, from the loop only); they have not been re-measured on the final build. Graph: a scratch
copy of the live Bead Graph, 9,265 beads (9,192 closed), 10.5k labels, 1.1k comments,
about 51.7k dolt commits, 2.2 GB; its open and in_progress beads parked as `deferred`
so the loop has nothing to dispatch (an idle crew).

| Phase (each 300 s, after warm-up) | dolt CPU | Gate | |
|---|---|---|---|
| loop + 1 idle TUI | 0.38 s/min | ≤ 1 | pass |
| loop + 2 idle TUIs | 0.43 s/min (+0.05) | ≤ 0.3 more | pass |
| loop + 3 idle TUIs | 0.57 s/min (+0.14 over two) | ≤ 0.3 more | pass |
| loop + 3 TUIs, synthetic write load | 7.79 s/min | reported | |
| the same writes alone, no mugicrew | 3.11 s/min | reported | |

Load is one `bd` write (comment, label add or notes update, in turn) every 2 s on
parked beads, 131 in 300 s. It is a synthetic stand-in for the reference crew, not a
replay of the live trace. The writes cost the server 3.1 s/min by themselves, so
mugicrew's share under that load is about 4.7 s/min: every write moves the probe, so
the loop and each TUI re-read on their next tick. The prototype's 0.80 s/min under
load was a different, lighter trace, so the two are not comparable.

**Method (re-run it).**
1. Copy `<graph>/.beads/dolt/<db>` to a scratch Workspace's `.beads/dolt/`, with
   `metadata.json`, `config.yaml`, `.local_version`, `.gitignore` and
   `dolt-server-config.yaml` (set `listener.port` and `cfg_dir` to the scratch paths);
   `git init` the Workspace and set `git config beads.role maintainer`.
2. **Remove the copy's Dolt remotes before any mugicrew runs** (`dolt remote remove`
   in the copied database for `backup`, `backup_relay`, `sync`, `sync_relay`). The copy
   carries them, and the loop's backup push and graph sync would push the scratch's
   history to the live remotes.
3. Put bd 1.3.4 first on `PATH` and set `BEADS_DIR` to the scratch `.beads`.
   `bd sql "update issues set status='deferred' where status in ('open','in_progress')"`
   so nothing is ready.
4. Start `mugicrew loop`. Start each TUI in a tmux session on the scratch Workspace's
   private socket (`tmux -S <scratch>/.git/mugicrew/tmux.sock new-session -d ...`),
   with the same `BEADS_DIR` and `PATH`.
5. Read `utime+stime` (fields 14 and 15 of `/proc/<pid from .beads/dolt-server.pid>/stat`,
   `getconf CLK_TCK` per second) before and after each 300 s phase, and discard a
   phase whose dolt pid changed. Allow 2 minutes of warm-up after the loop starts,
   and 30 s after each added TUI.
