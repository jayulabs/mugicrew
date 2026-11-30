# Where the tui test binary's CPU goes, and what each candidate cut would save

Status: Research (input to the Spec of the Chart "The tui package's test run stays far inside Go's 10-minute timeout while other gates run on the host", mc-wvn4m)
Date: 2026-11-29
Bead: mc-wvn4m.2

## Purpose

The Chart sets a target of 45 CPU-seconds for the tui test binary
(`apps/mugicrew/tui/`). This doc records where the CPU goes inside the shared
hot path (`Model.View`, the hints bar, the tab strip, colour conversion, mouse
clicks), how often the 12 slowest tests repeat an identical render, a ranked
list of candidate cuts with an estimated saving each, and the same baseline on
the in-flight Checkpoint "tui reaches bd only through bd.Core over one Core
skeleton read, a closed-bead search and SetFields, each keypress write naming
its write class, its tests on a per-test bdtest fake over a sealed floor".

It decides nothing about which cuts the Spec takes.

All paths are relative to `apps/mugicrew/` unless they start with a module
name. All runs used `CGO_ENABLED=0`, go1.26.7 linux/amd64, 8 cores.

## 1. How it was measured

Three test binaries were built and run from the package directory `tui/`.

1. **HEAD baseline** (6839c913, the Chart branch's tip, same commit the Survey
   profiled):

   ```
   CGO_ENABLED=0 go test -c -o tui-main.test ./tui/
   /usr/bin/time -v tui-main.test -test.count=1 -test.v -test.cpuprofile main.prof
   ```

2. **Checkpoint baseline**: `git archive 0ffc050c apps/mugicrew` (the tip of
   `checkpoint/mc-5bg93.30` when the run started) into a scratch directory,
   built and run with the same two commands.

3. **Counting build**: a scratch copy of HEAD with call counters added to
   `Model.View`, `Model.Update`, `Model.frame`, `Model.hintsView`,
   `sectionedBar`, `sectionedView`, `shortHelpView`, `tabLayout`, `fit`,
   `Model.headerView`, `Model.mouseEvent`, `Model.caretAt`, `applyTheme` and
   the test helper `checkCoverage`. Each counter records calls and the number
   of distinct values of a hash: of the returned string for `(out)` counters,
   of the arguments (plus a theme generation number) for `(in)` counters. It
   was run once over the whole suite and once per slow test
   (`-test.run '^<name>$'`). Nothing from this copy is committed.

Profile figures are cumulative seconds from
`go tool pprof -top -cum` and `go tool pprof -peek <func>`. Per-test CPU is
`go tool pprof -top -cum -show='tui\.Test[A-Za-z0-9]*$'`, which counts only
samples on the test's own goroutine; garbage-collector workers are outside it
(§2).

"Distinct" for `View(out)` means distinct rendered frames. Two different
Models that draw the same frame count as one, so "repeat" below means "drew a
frame already drawn in this test", which is the population a render memo or a
hoisted render can reach.

## 2. The two baselines

| | HEAD 6839c913 | Checkpoint branch 0ffc050c |
|---|---|---|
| Wall | 182.52 s | 154.24 s |
| User + system CPU | 131.78 + 17.23 = **149.01 s** | 129.93 + 16.13 = **146.06 s** |
| CPU profile samples | 141.83 s over 182.45 s | 140.21 s over 154.19 s |
| Load average, start → end | 16.87 → 11.91 | 11.59 → 8.63 |
| Top-level tests passed | 1350 | 1350 |
| `tui.Model.View` | 86.00 s (60.6%) | 85.65 s (61.1%) |
| `tui.Model.frame` | 83.21 s | 82.66 s |
| `lipgloss.Style.Render` | 44.33 s | 41.30 s |
| `tui.checkCoverage` | 39.62 s | 38.23 s |
| `tui.Model.Update` | 35.59 s | 37.00 s |
| `tui.Model.hintsView` | 27.02 s | 27.13 s |
| `ansi.StringWidth` | 25.69 s | 25.50 s |
| `tui.Model.mouseEvent` | 24.60 s | 26.12 s |
| `tui.Model.strip` | 21.93 s | 21.33 s |
| `tui.tabLayout` | 19.78 s | 19.16 s |
| `tui.sectionedBar` | 16.72 s | 16.63 s |
| `tui.Model.caretAt` | 12.75 s | 13.70 s |
| `tui.press1` | 11.30 s | 11.45 s |
| `tui.shortHelpView` | 11.10 s | 11.30 s |
| `termenv.ansi256ToANSIColor` | 8.92 s | 9.03 s |
| `tui.Model.gotoOpts` | 8.46 s | 8.96 s |
| `runtime.gcBgMarkWorker` + `runtime.bgsweep` | 13.47 + 11.60 s | 14.71 + 10.11 s |

Source: `/usr/bin/time -v` output and `go tool pprof -top -cum` of each run,
both one run each.

Findings:

- The two baselines are the same within run-to-run noise. Wall differs by
  28 s while CPU differs by 3 s, which is the load difference, not the code.
- **The Checkpoint branch does not yet carry the mirroring rig.**
  `git diff --stat 6839c913 0ffc050c -- apps/mugicrew/tui` shows one changed
  line (`tui/live.go`), and `send` on that branch is byte-for-byte HEAD's
  (`tui/shell_test.go:27-39` in both trees). The Build that adds it, "The tui
  test binary gets a refusing floor Core, a per-test bdtest fake and a send
  that mirrors the Model's beads into it, in a scratch repo", is in progress
  and unintegrated (`bd show mc-5bg93.30`: 6/14 complete). The branch advanced
  to 6e06cfa6 during this research; that commit also adds no rig
  (`git diff --stat 0ffc050c checkpoint/mc-5bg93.30 -- apps/mugicrew/tui
  apps/mugicrew/bd/bdtest`: 8 files, 27 insertions, none in `shell_test.go`).
  So the cost of mirroring the Model on every send is still unmeasured (see
  Open questions). The suite makes 77,602 `Update` calls, nearly all through
  `send`, which is how many times the rig will run.
- About 25 s of the sampled CPU is garbage collection on background workers
  (`gcBgMarkWorker`, `bgsweep`), outside any test's own figure. It follows
  allocation, so it should fall with any cut that removes renders, but by an
  amount this research did not measure.

## 3. What each part of the hot path recomputes per frame

Whole-suite counts from the counting build (one run, 1350 tests):

| Counter | Calls | Distinct | Repeat share |
|---|---|---|---|
| `Model.View` (frames out) | 50,519 | 6,300 | 87.5% |
| `Model.frame` (out) | 50,513 | 4,541 | 91.0% |
| `Model.hintsView` (out) | 50,526 | 537 | 98.9% |
| `sectionedBar` (arguments in) | 42,960 | 798 | 98.1% |
| `sectionedView` | 222,630 | not hashed | |
| `shortHelpView` (bindings in) | 753,958 | 697 | 99.9% |
| `tabLayout` (arguments in) | 45,575 | 1,072 | 97.6% |
| `Model.headerView` (out) | 50,513 | 187 | 99.6% |
| `fit` (arguments in) | 108,649 | 9,328 | 91.4% |
| `Model.Update` | 77,602 | | |
| `Model.caretAt` | 6,695 | | |
| `applyTheme` | 222 | | |

### 3.1 `Model.frame` (83.21 s)

`frame` joins the header, the tab strip, the body, the status line and the
hints bar, and calls `fit` twice (`tui/shell.go:1010-1028`). Its children:
`hintsView` 25.07 s, `strip` 21.93 s, `defogTab.view` 11.51 s, `execTab.view`
6.41 s, `focusFrame` 5.30 s, `graphTab.view` 5.02 s, `fit` 2.47 s,
`ideaTab.view` 2.30 s, `headerView` 1.05 s (`pprof -peek 'tui\.Model\.frame$'`).
The hints bar and the tab strip together are 47.00 s, 56% of `frame`. Neither
depends on the body.

### 3.2 `hintsView` and `sectionedBar` (27.02 s)

`hintsView` builds the bar from scratch on every frame
(`tui/shell.go:1036-1044`). Its children: `sectionedBar` 16.70 s,
`gotoBindings` 7.39 s, `tabBindings` 2.31 s, `hintsBar` 0.38 s.

Recomputed each frame although the inputs rarely change:

- `sectionedBar` clones and filters the bindings, resolves each one's section
  and rank, sorts them, then loops "does the line fit?" (`tui/hints.go:118-175`).
  Every pass of the two loops (`hints.go:138-152`, `154-173`) and the final
  `line()` re-render the whole bar through `sectionedView`
  (`hints.go:129-130`, `207-216`), which calls `shortHelpView` once per
  non-empty section. That is 5.2 `sectionedView` calls and 17.5
  `shortHelpView` calls per bar on average (222,630 and 753,958 over 42,960).
  `fits` is 9.93 s and `line` 2.57 s of `sectionedBar`.
- `shortHelpView` renders every key and every label through
  `Style.Inline(true).Render` and renders the separator again on each call
  (`tui/shell.go:786-800`). It is the largest single caller of
  `lipgloss.Style.Render`: 10.38 s of 44.33 s.
- `gotoBindings` builds the full goto option list, closures included, only to
  test whether it is empty (`tui/goto.go:196-201`, `90-112`). `gotoOpts` costs
  8.46 s: `tabEdge` 3.27 s (which rebuilds the tab's row list, `defogTab.edge`
  1.87 s), `beadOpts` 1.79 s, `resolveInitiative` 1.65 s, `selection` 1.61 s.

`sectionedBar`'s arguments (bindings' help key, label and enabled flag, width,
`refLive`, theme generation) took 798 distinct values over 42,960 calls.

### 3.3 `strip` and `tabLayout` (21.93 s)

`strip` is called only from `frame` in the profile (21.93 s, 100% of its
callers). It builds each tab's label, badge included (`tabLabel` 1.46 s), and
hands them to `tabLayout` (`tui/shell.go:987-1006`).

`tabLayout` (`tui/shell.go:851-923`) recomputes on every frame:

- a bordered block per tab through `tabActive`/`tabInactive`/`tabHover.Render`
  (`shell.go:852-862`): 5.56 s of `Style.Render`;
- block widths, repeatedly: the `span` closure calls `lipgloss.Width` on every
  block in its range each time it is asked (`shell.go:863-868`), inside three
  loops (`shell.go:872-874`, `878-880`, `885-887`), and the span loop measures
  each visible block twice more (`shell.go:907-908`). `span` is 7.56 s;
- the rule fill and the two clip markers, a fresh `lipgloss.NewStyle()` each
  (`shell.go:869`, `890-896`);
- two `lipgloss.JoinHorizontal` calls (`shell.go:917-920`): 3.80 s.

Its arguments (labels, active, start, hover, width, theme generation) took
1,072 distinct values over 45,575 calls.

### 3.4 Colour conversion (8.92 s) is a test fixture's colour profile

The 8.92 s is `termenv.ansi256ToANSIColor`, reached only from
`termenv.Profile.Convert` (`pprof -peek`). `Convert` calls it only when the
profile is `ANSI`, the 16-colour profile
(`github.com/muesli/termenv@v0.16.0/profile.go:49-77`). Each call parses 17
hex strings and computes 16 HSLuv distances, with no cache
(`termenv@v0.16.0/color.go:143-159`: `colorful.Hex` 4.12 s,
`DistanceHSLuv` 4.78 s). `lipgloss.Color.color` runs it on every
`Style.Render` that has a colour
(`github.com/charmbracelet/lipgloss@v1.1.0/color.go:47-49`).

The only place the tui tests select the 16-colour profile is `settingsModel`
(`tui/settings_test.go:25-29`; the other two setters, `tui/priority_test.go:13-18`
and `tui/recents_test.go:120-122`, select `ANSI256`). By test
(`pprof -top -cum -focus='ansi256ToANSIColor' -show='tui\.Test[A-Za-z0-9]*$'`):
`TestSettingsClickMatchesDrawnLine` 6.34 s, `TestSettingsBindingCoverage`
1.70 s, four more Settings tests 0.35 s together.

So this cost is not shared by the heavy tests: it is 84% of
`TestSettingsClickMatchesDrawnLine`'s own 7.56 s and close to nothing
elsewhere.

### 3.5 Mouse clicks (24.60 s) re-render the frame; they do not call `tabLayout` directly

The Chart's Notes say `mouseEvent` "lays the tab out again through
`tabLayout`". The profile shows a different path. `mouseEvent`'s children:
`caretAt` 12.75 s, `Model.View` 5.12 s, `wheelEvent` 2.70 s, the tabs' `hit`
1.4 s together, `stripEvent` 0.01 s (`pprof -peek 'tui\.Model\.mouseEvent$'`).
`tabLayout` is reached through `View → frame → strip`.

- `caretAt` renders the whole frame with `m.View()`, splits it, and searches
  one line for `▾`/`▸` (`tui/mouse.go:601-612`). `mouseEvent` calls it for
  every left press that hits a row whose `hit` gave no caret column
  (`mouse.go:712-714`): 6,695 calls in the suite.
- The fold probe renders twice more: `before := m.View()`, send space,
  `next.View() != before` (`mouse.go:718-727`): 1,558 probes in the suite.

### 3.6 Two more repeats the profile shows

- `defogTab.rows` rebuilds the Defog row list on every call
  (`tui/defogtab.go:574`) and costs 12.08 s. `selRow` alone, which rebuilds the
  list to return one row (`defogtab.go:653-659`), is 7.88 s of that; `edge`
  1.87 s, `view` 0.87 s, `snap` 0.74 s.
- `lipgloss.Style.Render` (44.33 s) and `ansi.StringWidth` (25.69 s) are not
  separate targets: `Render`'s largest callers are `shortHelpView` 10.38 s,
  `tabLayout` 5.56 s and `sectionedBar` 3.83 s, and 77% of `StringWidth` is
  grapheme segmentation (`uniseg.FirstGraphemeClusterInString` 19.84 s) under
  the same callers.

## 4. The 12 slowest tests: View and Update calls, and which repeat

Counts are from the counting build, one test per run. "CPU" is the test's own
goroutine in the HEAD profile. Wall is from `-test.v` in each baseline run.

| Test | Update | View | Distinct frames | CPU | Wall HEAD / Checkpoint |
|---|---|---|---|---|---|
| `TestQueueTabClickMatchesDrawnLine` | 6,958 | 6,492 | 466 | 16.52 s | 20.09 / 21.84 s |
| `TestBeadVerbParity` | 6,541 | 5,885 | 1,945 | 11.34 s | 13.57 / 13.05 s |
| `TestListClickMatchesDrawnLine` | 15,560 | 5,028 | 278 | 7.47 s | 8.04 / 8.19 s |
| `TestDefogBindingCoverage` | 1,399 | 2,048 | 193 | 7.24 s | 8.05 / 8.99 s |
| `TestDefogVerbRowCoverage` | 1,199 | 2,034 | 230 | 6.86 s | 8.53 / 8.52 s |
| `TestSettingsClickMatchesDrawnLine` | 1,832 | 1,299 | 164 | 7.56 s | 8.00 / 9.00 s |
| `TestExecBindingCoverage` | 1,450 | 2,208 | 199 | 6.04 s | 12.70 / 6.07 s |
| `TestDrawerWheelStaysUnderUncachedCost` | 1,100 | 1,074 | 18 | 6.21 s (`testing.(*B).runN`) | 6.90 / 7.29 s |
| `TestInitSetsTmuxMouse` | 0 | 0 | 0 | none sampled | 6.00 / 6.01 s |
| `TestIdeateBindingCoverage` | 1,226 | 2,020 | 166 | 2.99 s | 4.77 / 2.67 s |
| `TestBindingCoverage` | 2,027 | 3,808 | 169 | 3.77 s | 4.21 / 3.76 s |
| `TestFocusBindingCoverage` | 1,813 | 3,100 | 230 | 3.55 s | 10.11 / 2.85 s |

`TestExecBindingCoverage` and `TestFocusBindingCoverage` show how far wall
moves with load while CPU does not: 12.70 s and 10.11 s wall at HEAD against
6.04 s and 3.55 s of CPU.

Which renders repeat:

- **The six coverage tests** (`TestDefogBindingCoverage`,
  `TestDefogVerbRowCoverage`, `TestExecBindingCoverage`,
  `TestIdeateBindingCoverage`, `TestBindingCoverage`,
  `TestFocusBindingCoverage`) go through
  `checkCoverage`, which evaluates `cmd != nil || next.View() != m.View()` for
  each of 116 candidate keys (`tui/shell_test.go:424-447`, line 434; the key
  list is `shell_test.go:369-382`). `m` does not change inside the loop, so
  `m.View()` is the same render every time it runs. It runs whenever the key
  returned no command. Per test, keys rendered twice / keys with a command:
  Defog binding 1,024 / 136 over 10 `checkCoverage` calls; Defog verb row
  1,017 / 143 over 10; Execute 1,104 / 172 over 11; Ideate 1,010 / 150 over
  10; shell 1,904 / 68 over 17; Focus 1,528 / 212 over 15. In each, View calls
  equal twice the "rendered twice" count (for example 2,048 = 2 × 1,024), so
  half of the test's renders are the unchanged base frame. Most of the other
  half also equal it, because most keys are unbound: 193 distinct frames in
  2,048.
- **`TestBeadVerbParity`** calls `press1` for every verb key on every row,
  once for the surface and once for the Graph reference. `press1` evaluates
  `cmd != nil || next.View() != m.View()` (`tui/beadverbs_test.go:98-111`,
  line 103) with `m` fixed across the keys of one row. View under `press1` is
  9.99 s of the test's 11.34 s.
- **`TestQueueTabClickMatchesDrawnLine`** clicks every body line of 252
  configurations (`tui/mouseclick_test.go:72-113`). Of its 6,492 renders,
  1,764 are `caretAt` and 2,012 are the fold probe (1,006 probes × 2), both
  inside `Update`; the rest are the test's own `queueBody` (once per
  configuration) and `selLine` (once per click that moved the selection).
  466 distinct frames.
- **`TestListClickMatchesDrawnLine`**: 1,845 `caretAt` renders and 952 fold
  probe renders (476 × 2) of 5,028; 278 distinct frames. It also rebuilds its
  model from scratch per configuration (`s.model(t, h)`,
  `tui/mouselists_test.go:120`), which is where its 15,560 `Update` calls come
  from.
- **`TestSettingsClickMatchesDrawnLine`**: 1,215 `caretAt` renders of 1,299,
  every one under the 16-colour profile (§3.4); 164 distinct frames, one
  distinct hints bar, one distinct tab strip.
- **`TestDrawerWheelStaysUnderUncachedCost`** runs `testing.Benchmark` six
  times (three warm/cold rounds, `tui/drawercache_test.go:86-131`). Its CPU is
  set by the benchmark's run time, not by a count of renders, so no render cut
  changes it. 18 distinct frames in 1,074.
- **`TestInitSetsTmuxMouse`** renders nothing and uses no sampled CPU. Its
  6.00 s is two rounds of running `Init`'s batch, which includes the 3 s
  refresh tick (`tui/settings_test.go:712-722`, `tui/shell.go:408-410`,
  `tui/live.go:39`, `live.go:824`).

## 5. Ranked candidate cuts

Each saving is a standalone estimate in CPU-seconds of the HEAD profile
(141.83 s sampled; 149.01 s user + system). They are not additive: items 1, 3
and 6 make every frame cheaper, which shrinks what items 2, 4, 7 and 9 can
save. Background GC time (§2) is not included in any figure.

| # | Cut | Side | Estimated saving | Basis |
|---|---|---|---|---|
| 1 | Memoise `tabLayout` on its arguments and the theme | production, behaviour-preserving | 19.3 s | 19.78 s × (1 − 1,072/45,575) |
| 2 | Hoist `m.View()` out of `checkCoverage`'s key loop | test | 18.2 s | 36.71 s of View under `checkCoverage`; 11,338 of its 22,676 renders are the base frame and 108 are needed |
| 3 | Memoise `sectionedBar` on its bindings, width, `refLive` and the theme | production, behaviour-preserving | 16.4 s | 16.72 s × (1 − 798/42,960) |
| 4 | `caretAt` finds the caret without rendering the whole frame | production, behaviour-preserving | up to 12.75 s | `caretAt` cumulative; 6,695 full renders to read one line |
| 5 | `settingsModel` selects the 256-colour profile instead of the 16-colour one | test | 8.9 s (measured 9.9 s on the Settings subset) | §3.4, and the run below |
| 6 | `gotoBindings` answers "is there any option" without building the option list | production, behaviour-preserving | up to 7.4 s | `gotoBindings` under `hintsView` |
| 7 | Cache the Defog row list across the calls of one frame or update | production, behaviour-preserving | up to 7.9 s | `defogTab.selRow` 7.88 s of `defogTab.rows`' 12.08 s |
| 8 | Hoist `m.View()` out of `press1`'s per-key call in `TestBeadVerbParity` | test | about 5.0 s | half of 9.99 s of View under `press1` |
| 9 | The fold probe compares fold state instead of two rendered frames | production, behaviour-preserving | up to 5.1 s | `Model.View` called directly from `mouseEvent`; 1,558 probes |

Notes on single items:

- **Item 1, smaller variant.** Measuring each tab block once per `tabLayout`
  call instead of on every `span` call saves up to 7.56 s with no cache to
  invalidate. It is contained in item 1.
- **Item 3, smaller variant.** Memoising only `shortHelpView` saves about
  11.1 s (11.10 s, 697 distinct inputs in 753,958 calls). It is contained in
  item 3.
- **Items 1 and 3, invalidation.** Both depend on package-level styles that
  `applyTheme` replaces (`tui/theme.go:293-360`), and on the lipgloss colour
  profile, which three test helpers switch (§3.4). `applyTheme` ran 222 times
  in the suite. A memo that ignores either would return bytes drawn in another
  theme or profile, so its key or its reset has to cover both. The counting
  build keyed on a theme generation number but not on the colour profile, so
  the true distinct counts may be slightly higher than 1,072 and 798.
- **Item 5 was run.** With `tui/settings_test.go:28` changed to
  `termenv.ANSI256` in the scratch copy, the whole suite passed (`PASS`, exit
  0, goldens included). On
  `-test.run 'Settings|Stepper|Theme|Mouse'`, user + system CPU went from
  11.64 + 0.70 s at HEAD to 2.08 + 0.38 s. The second figure is from the
  counting build, which is slower than HEAD, so the saving is not overstated.
  A production-side memo of colour conversion would reach the same 8.9 s, but
  `lipgloss.Color` has no hook for one and the cost only exists under a
  16-colour profile, which no other tui test selects.
- **Items 4 and 9 are not memos.** They replace a full render with a narrower
  computation, so "behaviour-preserving" has to be shown per tab: the caret
  column from the tab's own line must equal the one read off the drawn frame.
  This research did not check that.
- **Items 6 and 7** are upper bounds: the profile gives the cost of the
  repeated work, not how much of it a specific rewrite keeps.

What no cut in this list touches:

- `TestDrawerWheelStaysUnderUncachedCost`: 6.21 s of CPU set by benchmark
  time (§4). Its replacement by a count belongs to the sibling bead "What
  count replaces the wall-clock check in TestDrawerWheelStaysUnderUncachedCost
  and in the 50ms initStatsOf test".
- The refresh-tick waits: wall time with no sampled CPU (§4,
  `TestInitSetsTmuxMouse`). They belong to the sibling bead "Which tui tests
  wait on real time, through which command, and what one fence makes a test
  that waits on the refresh tick fail".
- The tab bodies (`defogTab.view` 11.51 s, `execTab.view` 6.41 s,
  `graphTab.view` 5.02 s, `focusFrame` 5.30 s) beyond item 7.

## 6. Corrections to the Chart's Notes

- "Mouse clicks are 25s: mouseEvent lays the tab out again through
  tabLayout." The 24.60 s is `caretAt`'s full-frame render (12.75 s), the fold
  probe's two renders (5.12 s) and `wheelEvent` (2.70 s). `tabLayout` is
  reached through `View`, not through a separate layout call in `mouseEvent`
  (§3.5).
- "termenv colour conversion 9s" reads as a cost of the shared path. It is
  the 16-colour profile one test fixture selects, and 6.34 s of it is one test
  (§3.4).
- "One shared hot path, the real View, explains most of the heavy tests"
  holds: `View` is 86.00 s of 141.83 s, and 87.5% of its 50,519 calls drew a
  frame already drawn in the same run (§3).

## Open questions / gaps

- **The mirroring rig's cost is unmeasured.** The Checkpoint branch had no
  rig at 0ffc050c or at 6e06cfa6; the Build that adds it is in progress in
  another effort's worktree and was not measured. The Checkpoint baseline in
  §2 is therefore a baseline of HEAD's rig on that branch's production code.
  It has to be repeated once that Build integrates; `send` runs 77,602 times.
- **Every figure is one run.** HEAD's sampled CPU was 141.83 s here and 140 s
  in the Survey's run, so run-to-run spread looks small, but it was not
  measured.
- **The savings are standalone and overlap.** No combination was built or
  timed, so this doc does not say whether 45 CPU-seconds is reachable. That is
  the question of the bead "Do the per-case cuts bring the tui test binary to
  45 CPU-seconds with every golden byte-identical, and if not which loops must
  lose cases".
- **How much GC time follows the cuts** (about 25 s of background workers) was
  not measured.
- **Byte-identity was checked for item 5 only** (the suite passed). For the
  memos in items 1 and 3 it depends on the key covering theme and colour
  profile; for items 4, 6, 7 and 9 it was not checked at all.
- **Repeats were counted by rendered frame, not by Model.** A hoist in a test
  does not need more. A production memo keyed on arguments was counted that
  way for `tabLayout`, `sectionedBar` and `shortHelpView` only; `Model.View`
  as a whole has no argument key (the Model holds maps, slices and funcs), so
  the 87.5% is an upper bound no single memo reaches.
- **Tests outside the 12** were not counted one by one. `checkCoverage` also
  runs under `TestSettingsBindingCoverage` (1.88 s),
  `TestBindingCoverageIdeateBeadRows` (1.71 s), `TestNewMenuRetrospectiveRow`
  (1.39 s), `TestGraphFilterBindingCoverage` (0.88 s),
  `TestBindingCoverageDraftRow` (0.85 s) and
  `TestLogsHintsAndBindingCoverage` (0.68 s); item 2 covers them.
  `TestGraphActionBindingCoverage` (2.66 s) and `TestGraphBindingCoverage`
  (1.12 s) call `View` directly rather than through `checkCoverage` and were
  not read.
