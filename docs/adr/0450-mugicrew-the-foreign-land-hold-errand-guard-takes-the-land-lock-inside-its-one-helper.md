# ADR 0450: the foreign-land hold Errand guard takes the land lock inside its one helper

Status: Accepted
Date: 2026-11-29

Amends:
- ADR 0429 (mugicrew-a-guard-or-body-two-held-claims-write-takes-the-land-lock)
  §1, whose rule widens from "two different held claims" to "different claims
  or none", and whose list gains this guard;
- ADR 0438 (mugicrew-tui-keypress-writes-are-ruled-per-site…) §2, whose
  run-now row becomes a land-locked site; §3, whose last sentence no longer
  holds; and §4, whose pinned list loses the run-now entry.

Chart mc-5bg93.31 (the foreign-hold Errand guard is read and written under the
land lock by all five of its writers), settled by its Survey mc-5bg93.31.1. The
research doc
`docs/research/tui-write-sites-and-the-claim-or-lock-each-runs-under.md` row 28
found the guard written under three different claims and, twice, under none.

## Context

The guard is "at most one open foreign-land hold Errand per container and
foreign sha" (the `Foreign: <sha>` key line). It has five writers: the loop
tick (no claim), nami's Chart land path (the Chart's claim), jinbe's Checkpoint
pass (the Checkpoint's claim), jinbe's Landing (the Landing's claim, two
sites) and the TUI's run-now (no claim). No one claim covers them, so naming
any claim serializes nothing. ADR 0438 §2 accepted run-now's race only until
the guard was ruled for all its writers. All five already reach one private
helper, `bd.holdForeign`.

This ADR says "foreign-land hold Errand", as the glossary's Hold Errand entry
asks: "foreign hold" names a checked-out effort branch.

## Decision

1. **ADR 0429 §1's rule covers writers under no claim.** A guard or body
   written under different held claims, or under a claim by some writers and
   none by others, is written under the land lock by every writer. ADR 0438
   §2's Checkup guard already has this shape.
2. **The foreign-land hold Errand guard joins ADR 0429 §1's list**, and the
   lock is taken inside `bd.holdForeign`, not at its callers and not in
   `SpawnBlockingErrandUnder`. The create carries the land token.
   `HoldForeign` and `HoldForeignUnder` become one function with no Serializer
   parameter, so no caller can name another serializer.
3. **The helper reads the guard twice.** It first reads it unlocked and
   returns when the hold exists. Only when none is found does it take the
   lock, read again and create. The read inside the lock is the one that
   decides. A held Checkpoint, whose guard the loop re-runs every tick, so
   takes no lock in the steady state.
4. **A lock wait that times out is an ordinary filing error** at all five
   writers: it fails the loop's tick, fails nami's or jinbe's pass, and shows
   in the TUI. There is no skip path.
5. **Run-now's site is no longer an accepted race.** ADR 0438 §2's row reads
   "the land lock, inside the helper"; its `AcceptedRace` call and its entry in
   the pinned list of §4 are removed.
6. **The other hold Errand keys are untouched.** Closed MR, failed pipeline,
   trailerless merge and Rollback pipeline holds keep their claims through
   `SpawnBlockingErrandUnder`.
7. **Tests.** The `bd.SpawnBlockingErrand` var stays the seam for the loop's
   tests and gains the Serializer argument; those tests enter a scratch repo,
   because the stub now runs under the real lock. `bd`'s own tests on the fake
   prove the token is live at the create and, through a seam between the two
   reads, that a hold filed after the unlocked read is honoured.

## Considered options

- **The lock in `SpawnBlockingErrandUnder`.** Every other hold key would ride
  along, unruled, and their callers would have to be checked for nesting. The
  human kept this ruling to the foreign-land hold.
- **The lock at each caller.** Five places to forget it, where one helper is
  already the only home of the policy.
- **Always lock, with no unlocked read.** Simpler to test, but the loop would
  then queue behind every land on every tick for as long as a Checkpoint is
  held.
- **A non-blocking try in the loop alone.** A second behaviour for one writer.
- **The loop logs a lock timeout and skips the container.** A lock held past
  its timeout means a land is hung, and the loop's own lands fail then too.
- **Moving the loop's two tests onto the bdtest fake now.** That is the loop's
  own migration, the Initiative's last phase.

## Consequences

- The lock is taken after every git read at each site and wraps no git
  operation, so it does not nest (ADR 0429 §1). jinbe's Landing sites file the
  hold after `fetchForge` has returned.
- A caller that held a claim no longer names it on this create. The claim
  still serializes that handler's other writes.
- A run-now pressed during a land can wait up to the land lock's timeout on
  the one press that files the hold.
