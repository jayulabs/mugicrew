# ADR 0441: tui's tests run on a per-test bdtest fake over a sealed floor, and `send` mirrors the Model into it

Status: Accepted
Date: 2026-11-29

Complements ADR 0395 (mugicrew-bd-core-and-its-process-default…), whose
`bdtest.New(t)` is the only install it names, and ADR 0438
(mugicrew-tui-keypress-writes-are-ruled-per-site…).

Chart mc-5bg93.26 (tui reaches bd only through bd.Core, each keypress write
naming its write class, its tests seeding a bdtest graph), settled by its
prototype mc-5bg93.26.5. The throwaway is on
`refs/mugicrew/prototypes/mc-5bg93.26`; its
`apps/mugicrew/tui/PROTOTYPE-bdtest-rigs/report.html` and `runs.txt` hold the
numbers quoted here.

## Context

tui's tests reach bd through two shared rigs. `TestMain` stubs 25 bd vars
package-wide, five of them reading a global `mirrorBeads` that `send`
overwrites with the Model's beads on every message. `stubActions` stubs six
more (claim, unclaim, pause, unpause, update, the run-now frontier read) beside
its session, dispatch and chopper stubs, and records all of them in one call
log. `bdtest.New` takes a `testing.TB` and `bd.Use` swaps a process default, so
it was open whether 1,349 tests could share one fake or needed one each, and
whether either would make tests depend on their order.

The prototype converted both rigs on a scratch tree and ran the package in file
order, under `-shuffle`, with `-count 2`, and one test at a time.

## Decision

1. **A floor in `TestMain`.** `TestMain` installs one empty fake that no test
   owns. It seals the CLI for the whole package, so a test that seeds nothing
   reads an empty graph and can never reach the live Bead Graph. bdtest gains a
   constructor that takes no `testing.TB` for it.
2. **A fake per test, installed on first use.** The rig's `graph(t)` calls
   `bdtest.New(t)` the first time a test, or a subtest, asks for its graph, and
   its cleanup hands the outer fake back. No test installs a fake by hand unless
   it seeds one before building a Model.
3. **`send` mirrors the Model into the graph.** Before it delivers a message,
   `send` replaces the test's graph with the Model's beads, or with a
   `loadedMsg`'s. It skips the replace when those are the beads it mirrored
   last, so what a keypress wrote survives until the test hands the Model new
   beads. The `loadedMsg` fixtures stay as they are. bdtest gains a replace-all
   for this (`Seed` only adds).
4. **A test that replays one press on one fixture reseeds between presses.**
   The graph carries the first press's write into the second; the stubs did
   not.
5. **A bd write is asserted on the graph, not on `stubActions`' log.** The log
   keeps the session, dispatch and chopper entries only.
   - Claim before launch is read inside the stubbed `startSession`, which
     records whether the graph held the claim when it was called.
   - Release on failure reads the fake's `Calls` (claim, then unclaim) and the
     bead left open and unassigned.
   - "No unclaim happened" seeds the bead as held by this process, so a stray
     unclaim would leave it open. `Calls` is not read to prove a write absent.
6. **Run-now's press ends at `newPressView`, not at a failing frontier read.**
   The press's first read and a refresh's frontier read are the same Core call,
   so a `FailOn("Ready")` fails every reload too. `stubActions` stubs the loop
   seam that follows the press's four bd reads, and `claimBead` after it.
7. **An inline stub that returns a made-up id seeds that bead**, for as long as
   the stub lives. The next bd call is real and looks the id up.
8. **`readRefs` stays a var.** It is `bd.RefsAcross`, which reads git branch
   refs and no bd. It is a git seam and keeps its `TestMain` stub. The Chart's
   Destination therefore deletes 40 bd re-exports, not 41.
9. **A test whose subject is the bd process puts the CLI back for itself**
   (`TestRunNowClaimHoldsTheLockFromBeforeTheClaim` runs a fake `bd` from
   PATH), through a restore that bd exports for tests.

## Considered options

- **One package-wide fake, reset when a new test first touches it.** It passed
  the same runs. Rejected: bdtest would also need a reset and the rig a
  hand-back of the parent's graph at each subtest's end; an unseeded read or an
  ADR 0070 (mugicrew-one-bd-write-rule) violation panics the binary instead of
  failing the test that caused it; and the 17 bd calls made by tests that never
  send a message read what the previous test left.
- **Every test seeds the graph and the Model loads from it, with no mirror.**
  Rejected: 221 `loadedMsg` literals in 65 files feed the Model today, and 450
  tests that changed by zero lines under the mirror would each change.

## Consequences

- **Measured.** With the per-test fake the package passed in file order, under
  three fresh shuffle seeds, with `-count 2`, and each of its 1,349 tests alone.
  The run made no `bd` exec; the unconverted suite makes 211.
- **One order dependence predates this.**
  `TestLoadReadsOpenContainerAncestorForEffectivePriority` fails under some
  shuffle seeds on the unconverted tree as well (three seeds tried, all three
  fail there). The conversion neither causes nor fixes it.
- **Size of the two rigs:** +245 / −118 in tui's tests over 18 files, of which
  the shared rig file is about 135 lines. The 145 tests that used only
  `TestMain`'s defaults and the 305 that install `stubActions` and use no bd var
  changed by zero lines. Of 39 call-log assertions that named a bd call, 37
  rewrote in place and two needed item 5's seeding.
- **The fixture frontier is more lenient than bd's.** In 184 tests the frontier
  `send` fills from `fixtureReady` lists an open member under a blocked
  container, which the fake's `Ready` hides. None of them failed when the fake's
  frontier was filled in instead, so the fill may move to the graph's.
- **Six tests lean on closed beads being in the default set**
  (`TestMenuListsQuestionOnlyVerbs`, `TestLogsRevealAndScopeFromEvent` and four
  Retrospective tests). The fake's `DefaultIDs` must reproduce the closed arms
  of the SQL, or those fixtures change.
- **The pause tripwire is gone.** The eight tests that passed through
  `TestMain`'s "pauseBead not stubbed" error still pass when the pause succeeds
  on the graph.
- Not measured: the 94 tests that assign a bd var inline and the 14 smaller
  rigs, tui's non-test files, and bd's six new Core behaviours. The prototype
  left production's bd vars in place and stubbed the still-CLI-only helpers in
  bd with the minimum that ran.
