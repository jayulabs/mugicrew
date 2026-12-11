# ADR 0470: rebase and remnant tests run on the floor, drop every bd field, and keep tui's act seams with a loud default

Status: Accepted
Date: 2026-12-04

This ADR comes from Chart mc-5bg93.51 (rebase and remnant reach bd only through
bd.Core, their tests on the floor, and the bd var scan catches bd funcs inside
package-level literals). Its grilling mc-5bg93.51.6 settled it. rebase and
remnant take the rig of ADR 0441 (mugicrew-tui-tests-run-on-a-per-test-bdtest-fake…),
ADR 0461 (mugicrew-root-tests-run-on-a-sealed-floor-behind-a-shared-bd-fence),
ADR 0465 (mugicrew-loop-chopper-brook-tests-run-on-the-floor…) and ADR 0467
(mugicrew-withdraw-jira-contexts-robin-sanji-tests-run-on-the-floor…). Each test
runs on a per-test fake over the sealed floor, behind the shared bd fence, all
installed in `TestMain`. The accepted-race pin is the module-wide
`bd/accepted_race_test.go`, and ADR 0469
(mugicrew-rebase-remnant-write-sites-are-ruled-per-site…) already extends it, so
these `TestMain`s add nothing for it. The research doc
`docs/research/rebase-remnant-tests-bd-stubs-and-bdtest-gaps.md` left the open
points below. Its section numbers are cited.

## Decision

1. **Both packages get the floor and fence in `TestMain`.** Each gets the
   withdraw shape: `bd.PinActor(bdtest.Actor)`, `bdtest.FenceBd(pkg)`,
   `bd.Use(bdtest.Floor())`, `m.Run()`, then `bdtest.LeakVerdict`. Neither
   package re-execs the test binary or dispatches (§5).
   - rebase takes nothing more.
   - remnant enters a scratch repo package-wide with `gittest.EnterScratchRepo`
     (tui's form, `tui/live_test.go:50`). The real `bd.AppendLines` and
     `bd.NewRemnantOffshoot` take the land lock, which is a flock under the git
     common dir. Without the scratch repo, a converted test would lock the live
     Workspace (§4).
   - remnant also calls `eventlogtest.Discard()`, because `CarryOrdering`'s
     event record now runs inside tests (item 2).
2. **All 31 bd fields go:** rebase's 5, `remnant.Seams`' 13 (including
   `HasRespin`) and `RespinSeams`' 13 (§1.1). Production code calls the bd helper
   or Core inline instead.
   - `CarryOrder` goes too. Its `bd.CarryOrdering` and `eventlog.RecordCarry`
     run inline, and tests read the moved edges off the fake. It is a bd call
     plus a log line, not a session func, so withdraw's `dropDrafts` exception
     (ADR 0467 item 4) does not apply.
   - `respinOf`'s function-local `Seams{Landed, Show}` (`remnant/respin.go:91`)
     becomes direct calls.
3. **Every non-bd seam stays, and so do the three root vars.** The git, forge
   and contexts fields stay, per the Chart's Out-of-scope ruling:
   - rebase: `Repo`, `Strategy`, `Fetch`, `FetchPush`, `Landed`, `HasBranch`,
     `Base`, `Head`, `IsAncestor`, `FindOpenMR`;
   - `remnant.Seams`: `Moves`, `HasBranch`, `DeleteBranch`, `Kept`, `Stranded`;
   - `RespinSeams`: `Mainline`, `Replay`, `Seed`, `Cut`, `Adopt`, `CopyRef`,
     `Head`, `MergeBase`.

   Root's `rebaseSeams`, `remnantSeams` and `respinSeams` stay. Each now holds a
   `Real` or `RealRespin` with only git fields. Root's two rebase tests drop their
   `Show` and `Spawn` stubs and seed root's existing fake: `mc-gone` is left
   unseeded, `mc-down` takes `FailOn("Show", …)`, and the crewmate test reads
   from `Calls()` that `Show` was never reached.
4. **tui's `requestRebase` and `runRemnantDrop` stay as act seams.** tui's
   `TestMain` gives each a "not stubbed" error default, as it already does for
   `runWithdraw` and `runCancel` (`tui/live_test.go:69-78`). They wrap a whole
   act and are not bd selectors, so the scan does not flag them. With the
   default, a test that presses `r` or confirms a drop without stubbing fails
   loudly instead of refusing quietly on the floor (§5). tui's `remnantSeams`
   keeps only its git half (`HasBranch`), and the six tui tests do not change.
5. **No test-side wrapper Core.** The fake expresses every rig (§6.3):
   - The crash-and-rerun tests use `FailOn`, then `Heal` before the re-run.
   - The crash before the Chart publish fails the `Batch` on the Remnant.
   - The blocker that appears between the two reads of the landed Chart's
     blockers is `Seed`ed from the test's git `Cut` stub, which runs between
     them. This is the seed-at-the-fence move of ADR 0467 item 5.
   - What closed, and why, is read from `ClosedByRun()` and each bead's close
     reason. Creates are read from `CreatedByRun()`.
6. **`TestRequestEdgesBehindMainlineMembers` splits its order assertion.** This
   follows ADR 0463 (mugicrew-session-tests-split-cross-seam-order…) item 1. The
   bd half reads `AddEdge mc-p,…` before `RemoveLabel mc-p` from `Calls()`.
   `base` stays on the git `rec.order` (§3).
7. **bdtest gains no hook.** Its only addition is the `notes` case in
   `applyField`, which ADR 0469's `Notes` Field brings along with its cli arm and
   contract row. No rig prototype is raised: the largest rig, remnant's `fake`,
   reaches 45 tests, against `stubActions`' 420 (§1.3).
8. **One Checkpoint, and remnant's respin half does not split.** The estimate of
   about +0.5k to +1.4k / −0.4k to −1.0k is under phase 3's ceiling of about
   +4k / −3.3k in every case (§7). Splitting respin off would hold back phase 11,
   whose "Done when" needs every binding and the scan to land together.

## Considered options

- **`gittest.InScratchRepo(t)` per test that takes the land lock:** rejected.
  Every test that later comes to reach a land-locked helper would also have to
  remember the call. The package-wide form makes that impossible to forget.
- **Keeping `CarryOrder` as a seam, as `dropDrafts` was kept:** rejected (item 2).
- **Dropping tui's act seams so the six tests run the real act on the fake:**
  rejected. It would pull the git half of both acts into tui's tests for no gain
  in bd coverage. rebase and remnant's own tests already cover the acts.
- **Keeping the act seams with no default:** rejected. A test that forgets its
  stub would refuse silently on the floor and could pass by accident.
- **A wrapper Core or a call-counting `OpenBlockers`:** rejected. Either breaks
  if a read is added. The git `Cut` stub is the real step between the two reads.
