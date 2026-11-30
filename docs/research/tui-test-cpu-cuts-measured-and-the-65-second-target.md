# The tui test CPU cuts, measured in sequence, and the 65 CPU-second target

Status: Prototype finding (input to the Spec of the Chart "The tui package's test run stays far inside Go's 10-minute timeout while other gates run on the host", mc-wvn4m)
Date: 2026-11-29
Bead: mc-wvn4m.3
Throwaway: `refs/mugicrew/prototypes/mc-wvn4m` (one commit per cut; `apps/mugicrew/tui/prototype-test-cpu-cuts/` holds the results page, the raw runs and the measuring script). Never merged.

## Answer

Applying the cuts ranked in `tui-test-cpu-hot-path-and-candidate-cuts.md` does
**not** bring the tui test binary to 45 CPU-seconds. The ranked cuts that were
built reach about 79. Two further test-side changes reach about 56. No test
case was dropped and no golden changed.

The human set the target at **65 CPU-seconds or less, with no loop thinned**
(2026-11-29, in the prototype session), replacing the Chart's 45.

## How it was measured

Each step is one commit on top of the last, starting from the chart branch tip
119c0543. Per step: `git archive` of the commit, `CGO_ENABLED=0 go test -c
./tui/`, then the binary run three times from `tui/` with `-test.count=1
-test.v` under `time`. The figure is user plus system CPU-seconds of the
binary. go1.26.7 linux/amd64, 8 cores. Host load average ranged from 5 to 94
across the runs; the last two steps ran at load 72 to 94.

## Results

| Step (cumulative) | Side | Three runs (CPU-s) | Mean | Step saving |
|---|---|---|---|---|
| Baseline | | 166.6, 163.8, 168.4 | 166.3 | |
| 1. `tabLayout` memo | production | 123.6, 132.5, 136.4 | 130.8 | 35.5 |
| 2. `checkCoverage` renders the unchanged frame once per call, not once per key | test | 119.0, 115.8, 124.0 | 119.6 | 11.2 |
| 3. `sectionedBar` memo | production | 96.3, 98.6, 97.8 | 97.6 | 22.0 |
| 4. `caretAt` renders the body only | production | 92.6, 105.6, 103.0 | 100.4 | none measurable |
| 5. `settingsModel` on the 256-colour profile | test | 91.5, 95.5, 100.8 | 95.9 | 4.5 |
| 6. `gotoBindings` asks whether any option applies without building the list | production | 77.9, 85.2, 87.1 | 83.4 | 12.5 |
| 8. `TestBeadVerbParity` renders each row's base frame once | test | 76.2, 80.6, 80.4 | 79.1 | 4.3 |
| 10. `TestMain` sets the GC percent to 400 | test | 59.1, 61.3, 58.8 | 59.7 | 19.4 |
| 11. Drawer-wheel benchmark not run (stand-in for its count replacement) | test | 54.7, 55.8, 57.5 | 56.0 | 3.7 |

All tests passed in every run: 1350, or 1349 in step 11 where
`TestDrawerWheelStaysUnderUncachedCost` was skipped with `-test.skip`.

Notes on the table:

- **The baseline is 166, not 149.** The research doc's single run measured
  149.0 CPU-seconds on the same code. Three runs here gave 163.8 to 168.4.
  The difference was not investigated.
- **Run-to-run spread is up to about 13 CPU-seconds within a step** (step 1:
  123.6 to 136.4; step 4: 92.6 to 105.6), so a step saving under about 5 is
  inside the noise. Steps 4, 5 and 8 are in that range. Step 4's mean is above
  step 3's.
- **Step savings are smaller than the research doc's standalone estimates
  where cuts overlap** and larger for cut 1, which also removes the garbage
  its renders made.
- **Step 10 is new.** It is not in the research doc's list. About 15
  CPU-seconds of the profile after step 8 was garbage collection on background
  workers. On the step 8 binary, one run each: `GOGC=100` 92.2 CPU-seconds and
  86 MB peak resident memory, `GOGC=400` 62.3 and 204 MB, `GOGC=800` 60.0 and
  329 MB. The prototype sets 400 in `TestMain` unless `GOGC` is set in the
  environment.
- **Step 11 is a stand-in.** The Chart already decided the benchmark becomes a
  count (Decisions-so-far, "What count replaces the wall-clock check in
  TestDrawerWheelStaysUnderUncachedCost and in the 50ms initStatsOf test").
  Skipping the test approximates that; the count itself was not built here.

## How behaviour preservation was checked

- Every test passed at every step, and the diff from the chart tip to the
  throwaway's tip touches no file under a `testdata` directory.
- The throwaway has a verify mode (`PROTO_VERIFY=1`) that runs each shortcut
  beside the computation it replaces and panics on the first difference:
  the `tabLayout` memo against a fresh layout, the `sectionedBar` memo against
  a fresh bar, the body-only `caretAt` against the full-frame one, the
  `gotoBindings` predicate against `len(gotoOpts()) != 0`, and the hoisted
  base frames in `checkCoverage` and `TestBeadVerbParity` against a fresh
  `m.View()`. One full run of the suite in that mode passed.

What the Spec's production changes have to carry over from the throwaway:

- **Memo keys (cuts 1 and 3)** include a theme generation number bumped in
  `applyTheme`, `lipgloss.ColorProfile()` and `lipgloss.HasDarkBackground()`.
  The `sectionedBar` key is each binding's help key, label and enabled bit,
  the width and `refLive`. The throwaway's memo maps grow without bound; a
  production memo needs a bound.
- **`tabLayout` returns a slice** (`spans`); the throwaway clones it on every
  return so a caller cannot change the cached value.
- **`caretAt` (cut 4)** takes the body-only path only when the row is a body
  row, there is no load error, the mouse is live (no dialog, no `?`, size at
  or above the floor) and no context menu is open. Anything else takes the
  full frame. It leans on the header being one line and the tab strip filling
  the rows down to `bodyTop`.
- **`gotoBindings` (cut 6)** tests the same four conditions `gotoOpts` appends
  on: a selection, an Initiative to focus (outside the focus view), a first
  row and a last row. A new unconditional or differently conditioned option in
  `gotoOpts` has to be added to the predicate too.

## Not built

- **Cut 7, the Defog row list cached within a frame.** After step 8,
  `graphData.defogList` still costs about 10.5 s, about 8 s of it under
  `defogTab.rows`. A sound cache needs an invalidation rule over the snapshot
  and the fold set, which the throwaway did not design. Upper bound about 8 s.
- **Cut 9, the fold probe without two full frames.** At most 2.9 s remains
  after cuts 1 and 3, and "the view changed" was not shown to equal "the fold
  state changed".
- **Loop thinning.** No case was dropped and no case was shown redundant. The
  largest loop left after step 8 is `TestQueueTabClickMatchesDrawnLine` at
  about 9.7 s of its own CPU.

Neither cut 7 nor thinning is needed for the 65 target.

## What remains at about 56

From the profile after step 8 (before the GC change): `Model.frame` 25.5 s,
which is now mostly tab bodies (`defogTab.view` 6.3 s, `graphTab.view` 5.1 s,
`execTab.view` 3.6 s) spread over many tests with no single large item;
`mouseEvent` 11.9 s (`wheelEvent` 4.0 s, the fold probe's frames 2.9 s,
`caretAt` 2.8 s); system time of 8 to 10 s per run at GC percent 400.

## Open questions / gaps

- The baseline gap between this doc (166) and the research doc (149) is
  unexplained.
- Every figure is from the chart branch tip, not from the in-flight Checkpoint
  whose test rig mirrors the Model on every `send`; that rig's cost is still
  unmeasured.
- The GC percent of 400 was picked from three single runs; its effect on a
  memory-constrained gate host was not looked at.
- The margin between the measured 56 to 61 and the 65 target is about the
  size of the run-to-run spread seen in the earlier steps. The last two steps'
  own spread was 3 CPU-seconds.
