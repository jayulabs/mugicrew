# ADR 0464: loop, chopper and brook write sites are ruled per site, and recover's Draft delete is an accepted race

Status: Accepted
Date: 2026-11-30

Amends:
- ADR 0438 (mugicrew-tui-keypress-writes-are-ruled-per-site…) §4, ADR 0459
  (mugicrew-root-read-then-write-sites-are-ruled-per-site…) §5 and ADR 0462
  (mugicrew-session-write-sites-are-ruled-per-site…) §4: the accepted-race pin
  accepts this ADR's literal and its one site.

This ADR comes from Chart mc-5bg93.43 (loop, chopper and brook reach bd only
through bd.Core, their tests seeding a bdtest graph). Its grilling mc-5bg93.43.5
settled it. The research doc
`docs/research/loop-chopper-brook-write-sites-and-the-claim-or-lock-each-runs-under.md`
lists 25 bd writes in `loop`, `chopper` and `brook`. Row numbers below are
that doc's.

## Context

The loop lock (looplock, ADR 0053 §1) is held by the one running loop daemon
around every tick and every effort goroutine. It serializes one loop against
another loop only. The TUI's run-now, `mugicrew recover`, `checkup`, a
hand-run `reconcile` and a human's bd calls take no loop lock. `Dispatch`
releases the claim before the effort goroutine's post-run writes, so those
writes run under the effort's hold (ADR 0154) alone. `Core.AddLabels`,
`RemoveLabel` and `Close` take no Serializer, so a commutative ruling passes
nothing in code.

Recover's Draft delete passes `UnderClaim(creator)`. That claim is the dead
holder's, not recover's, and an open bead fenced `paused:abandoned` holds no
claim at all. The fake refuses `ClaimSer` unless the bead is `in_progress` and
assigned to the actor.

## Decision

1. **The loop lock is not a Serializer.** A tick write to a bead the loop does
   not hold takes the class its call has. The loop lock does not name a class.
2. **The rulings.**

   | Row | Site | Class |
   |---|---|---|
   | 1 | `l.dispatch`'s `claimBead` | CAS on `status = open`, after the liveness hold |
   | 3, 4 | `resume`, `resumeProfiles`: the `paused:foreign-hold` / `paused:profile` lift from a ready bead | commutative single call decided by a read. A racing re-pause leaves the label, a valid state (ADR 0070 (mugicrew-one-bd-write-rule) §3). Nothing is passed. |
   | 5, 6 | `pauseContexts`: `paused:context` pause or lift on a container, possibly one another dispatcher holds | commutative single call decided by a read. A pause does not stop a running effort, and the next tick corrects a stale lift. Nothing is passed. |
   | 7 | `dispatch.Admit`'s `paused:profile` before the claim | commutative single call |
   | 8 | `retireStragglers`' close of a pivot whose gate targets are all closed | commutative close decided by other beads' status, the shape of `ClearHolds` and of ADR 0459's `obsolete` row. A close by the sweep lead at the same moment is a double close. Nothing is passed. |
   | 12 | `retireStragglers`' forced close of a swept Checkpoint's children, Drafts included | idempotent forced close in one call, decided by the parent's close reason. A Draft under another effort's claim or hold is closed anyway, and Dispatch's `retire` refuses that effort's publish (ADR 0124 (mugicrew-swept-publish-guard…) §1). Nothing is passed. |
   | 9, 10, 11 | the effort goroutine's `paused:foreign-hold`, `paused:failing` and `auto-approve:failed` after `Dispatch` released the claim | commutative single calls on the dispatched bead, as ADR 0462's own-bead rows. The hold is live, but nothing is passed: no `UnderHold`. |
   | 2 | recover's `unclaim` | CAS (`--if-assignee` `Mine()`, the resolved actor). If recover runs under an actor other than the dead holder's, it fails at "unclaim". That is the intended outcome. |
   | 14, 15 | recover's fence (`paused:recovering`) and its lifts | commutative single calls on the fenced bead. The unlocked `paused:checkup` lift keeps ADR 0438's Consequences ruling: it may lift a fence that a concurrent `FileCheckup` just set. That race is accepted, and the lift does not move under the land lock. |
   | 24 | recover's `deleteDrafts` | **accepted race**, `AcceptedRace("0464", "3: recover drafts delete")`, replacing `UnderClaim(creator)`. The fence keeps the loop and run-now off the bead, and the re-check proves the holder dead, so no other writer of those Drafts remains. The worst case is a second recover deleting Drafts that are already gone, which is idempotent. |
   | 16, 17, 18, 19 | brook's `paused:unmet` pause and lift, the `unmet:*` label swap, the latch close | commutative single calls on the latch, nothing passed. Under loop dispatch they run under the latch's claim and hold. A hand-run `reconcile` runs them under nothing. Row 17's remove-then-add racing another check can leave two `unmet:*` labels until the next check rewrites them, which is ADR 0070 §3's label shape. Row 19's orphan close is a commutative close decided by an edge read, as row 8. |
   | 13 | `CloseCheckup`'s close of the Checkup | commutative single call |
   | 20, 21, 22, 23 | `HoldForeign`; `FileCheckup`'s find-or-file and fence; `CloseCheckup`'s check-and-lift | the land lock, already inside the helpers (ADR 0450 (mugicrew-the-foreign-land-hold-errand-guard…), ADR 0438 §2). They stay as they are. |

   Row 25 is rows 8 and 12 read as a pair. It adds no write.
3. **The pin.** `bd/accepted_race_test.go`'s `acceptingADRs` gains `"0464"`.
   Its site list gains one entry, `"chopper/recover.go:0464 3: recover drafts
   delete"`, for the call in recover's `deleteDrafts` closure. No other row
   passes `AcceptedRace`, so no other row gets a pin entry, and no test is
   added for the commutative rows. The existing pin fails any unlisted
   `AcceptedRace` added to these packages later, until an ADR and the list are
   amended.

## Considered options

- **The loop lock as a new Serializer kind.** It does not cover the writers
  that compete (run-now, recover, checkup, humans), and the calls it would
  cover take no Serializer.
- **An accepted race per tick row.** Core's signatures for these calls carry no
  Serializer, so the rulings would exist only on paper. Each worst case is
  already a valid state.
- **`UnderHold` on the post-run writes.** It is accurate, but `AddLabels` takes
  no Serializer.
- **Recover acquires the bead's liveness hold and passes `UnderHold`**, in
  place of its `HeldIn` probe. That would be a real serializer against a
  re-dispatch. It was rejected because it changes recover's behavior, while
  this Chart's scope is removing bindings, and because the fence and re-check
  already close the window that matters.
- **Amend ADR 0462.** That ADR rules session sites, and these are loop,
  chopper and brook sites.

## Consequences

- Recover's Draft delete passes the fake on an open bead fenced
  `paused:abandoned`, a case `UnderClaim` failed.
- No loop, chopper or brook write site needs a Serializer it lacks today,
  except row 24.
