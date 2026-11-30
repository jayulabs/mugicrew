# Counts that replace the wall-clock checks in the drawer-wheel test and the initStatsOf test

Status: Research (input to the Spec of Chart "The tui package's test run stays far inside Go's 10-minute timeout while other gates run on the host", mc-wvn4m)
Date: 2026-11-29
Bead: mc-wvn4m.6

## Purpose

Two tui tests pass or fail on wall-clock time: `TestDrawerWheelStaysUnderUncachedCost`
(`apps/mugicrew/tui/drawercache_test.go:95-140`) and
`TestInitStatsOfStaysCheapOnALargeGraph` (`apps/mugicrew/tui/initstab_test.go:390-420`).
The human settled that both become counts. This doc names, per test, the count, its
expected value and the production change it needs, and checks each count against the
bug the timing check was written to catch.

All paths are under `apps/mugicrew/`. Code is cited at mainline `6839c913`. The numbers
in sections 3 and 6 were measured there with `CGO_ENABLED=0`, `go1.26.7 linux/amd64`,
through throwaway counters that are not committed; each section says where the counters
sat.

**Answer in short.**

| Test | Count | Expected | Production change |
|---|---|---|---|
| Drawer wheel | Memo misses (calls of `memo.get`'s `build`) per wheel event through Update + View, for `mdMemo` and for `wrapMemo` | First event after clearing both memos: 1 miss in each. Next 50 events: 0 in each | One `misses int` field on `memo`, incremented in the miss branch. The existing `es` slice can't stand in for it (section 4) |
| initStatsOf | Steps: bead visits in `initStatsOf`'s loops plus ancestor hops in `subtree` | 189,080 on today's fixture (8 Initiatives, 3,208 beads); 377,880 with 800 members per Initiative, a ratio of 1.9985 | A step count out of `initStatsOf` and `subtree`. No existing seam shows it (section 7). It can't see an uncounted helper scan (section 8) |

## 1. What the drawer-wheel test does today and why it exists

- The test opens the Graph drawer on a 35 KB body, then runs `testing.Benchmark` over a
  wheel-down event plus `View()`, once with the memos warm and once clearing both memos
  before every event. It keeps the cheapest of 3 interleaved rounds and fails unless the
  warm event is 1.5 times cheaper (`tui/drawercache_test.go:84-89`, `:111-139`). It is
  skipped under `-short` (`:96-98`).
- Its own comment states the property: "a memo that misses on every frame fails here"
  (`tui/drawercache_test.go:91-94`).
- It was added for the Critique "Tests the Spec's Testing Decisions require are missing:
  the drawer-wheel benchmark asserts nothing, and the inert header segments and
  mouse-dead pickers go untested". That Critique names the bug to catch: "a regression
  that drops the cache (for example a key that misses on every frame) would pass"
  (`bd show mc-poxhu.10`, item 1). The landing packet of commit `70aff7d1` records the
  test as that Critique's fix.
- The rule it guards is ADR 0383 (the-drawer-body-is-cached…) decision 1: "The Markdown
  render and the wrapped drawer text are memoized, so a wheel event never re-renders an
  unchanged body" (`docs/adr/0383-mugicrew-the-drawer-body-is-cached-per-bead-and-width-and-queued-wheel-events-merge-into-one-scroll.md`).
- It has already failed on load, not on a defect. The landing packet of commit
  `4d78c7f6` records a gate build that failed at "11.36 ms cached against 16.10 ms
  uncached", the same test passing alone at "9 ms against 27 ms", and the fix (minimum of
  3 rounds) with the note "the test still compares wall-clock times, so a heavily loaded
  host can still fail it".
- The Chart measured it at 8.0 s of the package's 180 s (`bd show mc-wvn4m`, Notes).

## 2. The memos

- `memo` is a mutex-guarded slice of at most `memoCap` = 4 entries keyed on
  `(text, w)`; `get` returns a matching entry or calls `build`, drops the oldest entry
  when full and appends the new one (`tui/rows.go:172-208`). Eviction is first-in
  first-out: a hit does not move its entry (`tui/rows.go:193-198`).
- There are two process-wide instances, `mdMemo` and `wrapMemo` (`tui/rows.go:210-213`).
- `mdBody` is the only tui caller of `mdrender.Render`, inside `mdMemo.get`
  (`tui/rows.go:219-226`; `grep -rn "mdrender.Render" --include='*.go' .` finds
  `tui/rows.go:224`, `transcript/render.go:192` and `docpane.go:40` only).
- `drawerVP` is the only place that wraps drawer text to the viewport width, inside
  `wrapMemo.get` (`tui/rows.go:230-237`).
- Every surface's drawer builds through `drawerVP`: Graph, Defog, Execution, Ideas,
  Initiatives, Logs and focus (`tui/graphview.go:654`, `tui/defogdetail.go:19`,
  `tui/exectabdetail.go:20`, `tui/ideatab.go:1016`, `tui/initstab.go:314`,
  `tui/logs.go:527`, `tui/focus.go:547`).
- One wheel event builds the drawer twice: Update's `wheel` calls `detailVP()` to read
  the new offset (`tui/graphview.go:1130-1137`, `tui/listview.go:85-89`), and View
  builds it again.
- The Graph drawer calls `mdBody` once per non-empty section (DESCRIPTION, NOTES,
  DESIGN, ACCEPTANCE; `tui/graphview.go:768-779`) and once per comment
  (`tui/graphview.go:837-840`).
- No tui test calls `t.Parallel()` (`grep -rn "t.Parallel()" tui/*_test.go | wc -l`
  prints `0`), and the Chart puts making the tests parallel out of scope
  (`bd show mc-wvn4m`, Destination). So no other test touches the two memos while a
  counting test runs.

## 3. Measured: memo calls and misses per wheel event

Throwaway counters: `gets` incremented at the first lock of `memo.get`
(`tui/rows.go:192`), `misses` at the second (`tui/rows.go:201`). The scratch test used
the committed test's fixture (`tui/drawercache_test.go:99-110`) and the same event: a
wheel-down `tea.MouseMsg` at Y 30 through `send`, then `m.View()`.

| Step | `mdMemo` gets / misses | `wrapMemo` gets / misses |
|---|---|---|
| Both memos cleared, then 1 event | 2 / 1 | 2 / 1 |
| Next 50 events | 100 / 0 | 100 / 0 |
| One event, Update only | 1 / 0 | 1 / 0 |
| One event, View only | 1 / 0 | 1 / 0 |

- The cold event misses once per memo, not twice: Update's build fills the memo and
  View's build hits it.
- With NOTES, DESIGN and ACCEPTANCE also set (4 Markdown sections): the cold event is
  `mdMemo` 8 gets / 4 misses and `wrapMemo` 2 / 1; the next 50 events are 400 / 0 and
  100 / 0.
- The scratch test with both fixtures and the allocation samples below ran in 0.90 s
  (`--- PASS: TestZZWheelCounts (0.90s)`), against the timing test's 8.0 s.

## 4. Whether an existing seam can show the misses

- **`memo.es`, compared before and after: no.** The test already writes `mdMemo.es`
  under its mutex (`tui/drawercache_test.go:114-121`), so it could also read it. But an
  unchanged `es` does not mean zero misses. Measured on a bead with 4 sections and 1
  comment (5 `mdBody` keys against `memoCap` 4): 50 events made 505 `mdMemo` gets and
  505 misses, and `es` held the same entries in the same order before and after. Five
  keys cycling through four slots return to the same state every 5 misses.
- **Allocations per event: yes, but indirect.** `testing.AllocsPerRun(20, event)` gave
  11,580 warm and 27,980 cold (27,981 in one of three samples), a ratio of 2.4. This
  needs no production change, and the package already gates on allocations for this
  reason: "Allocations are deterministic where wall time on the dev box is not"
  (`tui/scaling_bench_test.go:20-22`, gate at `:215-216`). It is a ratio with a
  threshold, not the property itself, and the cold count varied by 1.
- **So the direct count needs a counter.** The smallest change is a `misses int` field
  on `memo` (`tui/rows.go:186-189`) and `c.misses++` inside the second locked section
  of `get` (`tui/rows.go:201-206`). No reader outside tests is needed.

## 5. Does the miss count still catch the wheel bug

- **A key that misses on every frame** (the Critique's example): the 50 warm events
  count more than 0 misses. Caught.
- **The memo removed from `mdBody` or `drawerVP`**: the warm count stays 0, so the
  warm assertion alone would pass. The cold assertion (exactly 1 miss per memo on the
  first event after clearing) fails at 0. Caught only if the test asserts both.
- **The drawer built without the offset shortcut** is not what either test measures:
  the landing packet of `70aff7d1` records that the seven `wheelDrawer` callers still
  build a viewport per event, as a concern and not a blocker.
- **Markdown rendered or text wrapped on a new path outside the two memos**: not
  caught by a miss count. The timing test catches it only when the path is costly
  enough to move the ratio. Today there is one render site and one wrap site
  (section 2).

## 6. What the initStatsOf test does today and why it exists

- The test builds 8 Initiatives, each with 400 members in chains 5 deep with every
  fifth a Checkpoint (3,208 beads), times one `initStatsOf` call and fails over 50 ms;
  it also checks `cpOpen` is 80 (`tui/initstab_test.go:388-420`).
- `initStatsOf` runs once per snapshot refresh on the Update goroutine
  (`tui/live.go:901`).
- It was asked for by the Critique "Initiatives line-2 counts stall every snapshot
  refresh for ~0.4s, freezing the whole TUI". The bug: "subtree is O(n·8·n) because
  every hop calls the linear beadIndex", two subtree walks per Initiative, and "scopeOf
  then calls waiters (another O(n) scan) per subtree Checkpoint"; 430 ms on 2,323 beads
  and 4 Initiatives. The Critique asked for a test "asserting the loadedMsg fold stays
  well under a frame budget, or at minimum that initStatsOf scales ~linearly"
  (`bd show mc-mr3m.7`).
- The 50 ms ceiling then failed on unchanged logic. The Critique "Initiatives
  large-graph timing test fails the v2 suite: initStatsOf runs ~50-60 ms against a 50 ms
  wall-clock ceiling" records 3 of 3 full-suite failures and calls the ceiling "flaky by
  construction". The cause left then was `graphData.waiters` scanned once per
  Checkpoint, "640 Checkpoints x 3208 beads" (`bd show mc-mr3m.10`). The landing packet
  of `d3c0f44a` records it cleared "by making the test robust and the fold cheaper".
- Today `initStatsOf`:
  - builds an id map and a Checkpoint-to-waiters map in two passes over `m.beads`
    (`tui/initstab.go:147-166`), and does not call `graphData.waiters` or `scopeOf`;
  - per Initiative, calls `subtree` once (`tui/initstab.go:172`) and makes three passes
    over `m.beads` (`tui/initstab.go:174-207`).
- `subtree` builds its own id-to-index map on every call and walks each bead up at most
  8 parents, one map lookup per hop (`tui/focus.go:411-432`).
- The per-bead calls are map reads: `isLive` through `lookOf` and `liveOf`
  (`tui/graphview.go:174-185`, `:229-238`, `:476-481`), `waiting` through `humanWait`
  (`tui/live.go:1269-1272`, `tui/graphview.go:217-225`).
- The two helpers that caused the stall still exist with a linear path: `beadIndex`
  (called at `tui/actions.go:38`, `tui/browser.go:87`) and `graphData.waiters`, which
  scans every bead when `g.idx` is nil (`tui/exectab.go:216-225`).

## 7. Measured: steps, and whether an existing seam shows them

Throwaway counters: one per iteration of each of the six loops over `m.beads` in
`initStatsOf` (`tui/initstab.go:149`, `:157`, `:167`, `:174`, `:181`, `:203`), and one per
iteration of the ancestor loop in `subtree` (`tui/focus.go:419`). Fixture as the
committed test, with the Initiative and member counts varied. Per single call:

| Initiatives | Members each | Beads n | `subtree` calls | Hops | Visits | Steps | Allocs |
|---|---|---|---|---|---|---|---|
| 1 | 400 | 401 | 1 | 1,601 | 2,406 | 4,007 | 27 |
| 4 | 400 | 1,604 | 4 | 25,616 | 24,060 | 49,676 | 103 |
| 8 | 400 | 3,208 | 8 | 102,464 | 86,616 | 189,080 | 235 |
| 8 | 800 | 6,408 | 8 | 204,864 | 173,016 | 377,880 | 323 |
| 16 | 400 | 6,416 | 16 | 409,856 | 327,216 | 737,072 | 601 |
| 16 | 800 | 12,816 | 16 | 819,456 | 653,616 | 1,473,072 | 904 |

- Visits are exactly `3n + 3·I·n` for I Initiatives: three passes outside the
  Initiative loop and three inside it.
- Hops are at most `8·n` per `subtree` call by the loop bound (`tui/focus.go:419`); on
  this fixture they are `I·(4·members + 1)` per call.
- Doubling the members at 8 Initiatives multiplies steps by 1.9985. Doubling the
  Initiatives at 400 members multiplies them by 3.90. So the function is linear in
  beads at a fixed Initiative count and grows with Initiatives times beads. The
  Critique that asked for the test already recorded that the cost "grows linearly with
  the Initiative count" (`bd show mc-mr3m.7`).
- One unloaded run on the committed fixture took 6.57 ms, against the 50 ms ceiling.
- **No existing seam shows the steps.** `initStatsOf` takes no function argument and
  reads plain fields: the `m.beads` slice and the maps `gateData` copies
  (`tui/initstab.go:142-143`, `tui/shell.go:151-156`). `subtree` returns only the set
  (`tui/focus.go:412`). A test cannot observe a slice iteration or a map read.
- **Allocations do not stand in here.** They grew by 1.37 for doubled members, and the
  two scans that caused the stall (section 6) read without allocating.
- So the count needs a production change: `subtree` reports its hops and `initStatsOf`
  reports its steps, for example through a counted variant that `initStatsOf` wraps.

## 8. Does the step count still catch the initStatsOf bug

- **Two subtree walks per Initiative** (first cause in `bd show mc-mr3m.7`): hops
  double. Caught by an exact count or by a bound of `8·n` hops per Initiative.
- **A walk deeper than the 8-level cap, or more passes per Initiative**: caught the
  same way.
- **A linear lookup per hop, or a full scan per Checkpoint** (the other two causes):
  caught only if the scan's own iterations are counted. Hops stay at 102,464 whether a
  hop costs one map read or a scan of 3,208 beads. A counter proves the loops it sits
  on, and nothing about a helper those loops call. The 50 ms ceiling covered any code,
  which is what a count gives up.
- The assertion that states the property is the ratio: steps at 800 members per
  Initiative are at most 2 times steps at 400 (measured 377,880 against 189,080). An
  exact 189,080 also works but breaks on any refactor of the loops.

## Open questions / gaps

- **A bead with five or more Markdown bodies misses `mdMemo` on every wheel event
  today.** Measured through the Model: DESCRIPTION, NOTES, DESIGN, ACCEPTANCE and one
  comment gave 505 misses in 505 gets over 50 events; `wrapMemo` still hit (101 gets, 0
  misses). At the `mdBody` level, 5 distinct bodies per frame missed 15 of 15 and 4
  missed 0 of 12. The cause is `memoCap` 4 with first-in first-out eviction
  (`tui/rows.go:174`, `:202-205`) against one `mdBody` call per section and per comment
  (`tui/graphview.go:768-779`, `:837-840`). Neither the timing test nor a miss count on
  the one-section fixture sees it. No bead records it (`bd search "memoCap"` and
  `bd search "drawer memo"` find none). No Signal was filed from this research: whether
  to file one, and whether the new test's fixture should carry five bodies, is open.
- Whether the wheel test should also keep an allocation ratio (section 4) to cover a
  render path added outside the memos, or accept that gap (section 5).
- Whether the initStatsOf count should extend into helpers it might call later, or the
  Spec accepts that a count can't see an uncounted scan (section 8).
- Whether "not quadratic" should hold as Initiatives grow too. Today steps grow by 3.90
  when Initiatives double (section 7), and the committed fixture holds them at 8.
- The shape of the step counter (a returned count, a pointer argument, a package
  variable) is a design choice for the Spec; no primary source settles it.
- The pre-fix `subtree` and `initStatsOf` are not in mainline's history (commit
  `d3c0f44a` is a squash), so the old algorithm's step counts were not measured; its
  cost is cited from the Critiques only.
