# ADR 0467: withdraw, jira, contexts, robin and sanji tests run on the floor, carry the close on a wrapper Core, and seed at the fence

Status: Accepted
Date: 2026-11-30

This ADR comes from Chart mc-5bg93.47 (withdraw, jira, contexts, robin, sanji
and the last tui and root bindings reach bd only through bd.Core, with a
module-wide bd var scan). Its grilling mc-5bg93.47.6 settled it. The five
packages take the rig of ADR 0441 (mugicrew-tui-tests-run-on-a-per-test-bdtest-fake…),
ADR 0461 (mugicrew-root-tests-run-on-a-sealed-floor-behind-a-shared-bd-fence)
and ADR 0465 (mugicrew-loop-chopper-brook-tests-run-on-the-floor…): each test
runs on a per-test fake over the sealed floor, behind the shared bd fence, with
the accepted-race pin, all installed in `TestMain`. The research doc
`docs/research/withdraw-jira-contexts-robin-sanji-tests-bd-stubs-and-bdtest-gaps.md`
left the open points below; its section numbers are cited.

## Decision

1. **Every package gets the floor and fence in `TestMain`.** None of the five
   re-execs the test binary (§5), so there is no branch to place it after.
2. **The stubs of the 13 bindings go.** Tests seed beads on the fake and take
   failures from `FailOn`. This covers withdraw's `graph` and `stubRelease`
   bd halves, jira's `intakeWorkspace` stubs, contexts' `ShowBead` and
   `addStamp`, and robin's and sanji's `showBead`. The six stub readers
   outside the five (tui 1, session 1, root 4) seed the bead, and root's
   `intakeWorkspace` files through `Core.Create` (§1). The claim and unclaim
   order is read from `Calls()`. What closed, and why, is read from
   `ClosedByRun()` and each bead's close reason (§6.3).
3. **One test-side wrapper Core carries the two close tests.** withdraw's tests
   define `closeCore`, which embeds `*bdtest.Fake`, overrides only `Close`,
   and takes a per-test `onClose` hook. It is installed with `bd.Use` and has
   the same shape as dispatch's `aliveCore`. In `TestFenceHoldsDuringClose`
   the hook checks that no member is acquirable. In
   `TestCloseFailureSparesClosedHITL` the hook `Mutate`s `s2` closed and
   returns the error, which the fake's all-or-none `Close` cannot express.
4. **`draftsOf` goes; `dropDrafts` stays.**
   - `draftsOf` only wrapped `bd.Drafts`. The call becomes inline and tests
     seed Drafts.
   - `dropDrafts = session.DropDraftsWith` crosses into session and eventlog.
     It stays a session seam, as loop's `claimBead` did in ADR 0465, and
     `TestFenceHeldDuringCleanup`'s liveness check still rides it.
   - The other non-bd seams stay: `acquire`, `takeInventory`, `readSessions`,
     `killTmux` and `dropTree`. So does `required`, the sanctioned binding.
5. **`TestRefusalUnderFence` seeds at the fence.** `run` reads, plans, calls
   `fence` (`acquire` on each bead, then `casClaim`), and only then re-reads
   (`withdraw/withdraw.go:351-386`). The test wraps `acquire` so that its
   first call `Seed`s `far` and then delegates to `liveness.Acquire`.
6. **withdraw's `TestMain` points `BEADS_DIR` at a package temp dir.** It does
   this after the floor and fence. The fence changes only `PATH`, and the
   liveness holds are real flocks under `$BEADS_DIR` (§4), so this stops a
   converted test from taking real holds in the live graph's directory. The
   per-test `t.Setenv("BEADS_DIR", t.TempDir())` stays in the setup helper
   that replaces `graph`.
7. **bdtest gains nothing**, and no rig prototype is raised. The largest rig,
   `graph`, reaches 67 tests, against `stubActions`' 420 (§1.1).
8. **One Checkpoint; withdraw does not split.** The estimate of about +0.8k to
   +2.4k / −0.6k to −1.8k is under phase 3's ceiling of about +4k / −3.3k in
   every case (§7). Splitting withdraw off would hold the module scan back
   until withdraw lands, against charting's ruling that the bindings and the
   scan land together.

## Considered options

- **A bdtest partial-close or on-call hook** for the two close tests: rejected.
  ADR 0463 and ADR 0465 already refused a bdtest surface that only one package
  needs.
- **Two one-off wrapper types, one per close test:** rejected, because one
  `onClose` hook covers both.
- **Dropping `dropDrafts` and moving the cleanup check onto the wrapper Core:**
  rejected. The seam also carries the eventlog records, and it is a session
  func, not a `bd.X` binding.
- **Seeding `far` from a wrapper Core that counts `List` calls:** rejected. It
  breaks if a read is added. The fence is the real step between the two
  reads.
- **Splitting withdraw off as an offshoot Signal for margin:** rejected (item
  8).
