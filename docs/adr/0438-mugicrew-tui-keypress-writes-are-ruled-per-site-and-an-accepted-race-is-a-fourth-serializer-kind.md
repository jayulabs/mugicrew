# ADR 0438: tui keypress writes are ruled per site, and an accepted race is a fourth Serializer kind

Status: Accepted
Date: 2026-11-29

Amends:
- ADR 0070 (mugicrew-one-bd-write-rule) §1, whose commutative list gains
  `dep remove`, and §2, whose "A human's TUI edit stays last-write-wins" no
  longer holds against land-locked writers;
- ADR 0380 (mugicrew-the-bd-core-types-its-write-class…) §3, which seals the
  Serializer to three kinds;
- ADR 0423 (mugicrew-hand-run-verbs-and-the-initiative-ref-race…) §2, which
  names only luffy's Initiative-ref site.

Chart mc-5bg93.26 (tui reaches bd only through bd.Core, each keypress write
naming its write class, its tests seeding a bdtest graph), settled by its
grilling mc-5bg93.26.6. The research doc
`docs/research/tui-write-sites-and-the-claim-or-lock-each-runs-under.md` found
eleven tui read-then-writes that run under no claim.

## Context

A TUI keypress is neither a shell verb (ADR 0423 §1) nor a Launch invoker
(§3). The human declined a standing rule for keypress writes, so each site is
ruled here.

A claim is rarely available to a keypress. The written bead is often closed,
claimed by someone else, or not yet born, and ADR 0423 already rejected a
writer that takes and releases a claim itself, because nothing settles the
claim after a crash. The land lock helps only where every writer of the guard
or body takes it, and a keypress under it can wait up to 60s behind a land.

## Decision

1. **A keypress write has no standing rule.** Each tui read-then-write is
   ruled in the table of §2. A new one is a defect until this list is amended.
2. **The rulings.**

   | Site | Class | Why |
   |---|---|---|
   | Edit form (title, priority, description) | the land lock, around its re-read, compare and write | Chart, Checkpoint and MR Watch bodies are written under the land lock by every other Go writer (ADR 0430 (mugicrew-jinbe-s-multi-writer-bodies-take-the-land-lock…) §1, "whoever writes it"). An unlocked edit can drop a `Close-outs due:` or `Rate limited:` line the loop acts on. |
   | Checkup find-or-file and fence (`chopper.FileCheckup`) | the land lock, inside the helper | Every writer of "at most one open Checkup per target" goes through this helper or the next, so the lock closes the race completely. The loop acts on the fence. |
   | Checkup close's check-and-lift (`chopper.CloseCheckup`) | the land lock, inside the helper, around each check and lift | The same guard. Unlocked, a lift can remove the fence a new Checkup just set. |
   | Priority bump | accepted race | Its other writers are another TUI and a triage agent. No Go code acts on a mid-write priority, and the human sees the result. |
   | Adopt and release a chain | accepted race | The same helpers back `mugicrew initiative adopt` and `release`, which are outside the contract already (ADR 0423 §1). The closers of a head or an Initiative take no land lock, so it would not protect the refusals. |
   | Rollback create | accepted race | Its only competing writer is another TUI inside one refresh, or the same create from `mugicrew history undo`, which shares this site's ruling. jinbe writes no second revert for a duplicate. The landed target has no claim to take. |
   | Initiative with an external ref | accepted race | The guard luffy's `refClash` reads, which ADR 0423 §2 accepts. §2 now names this site too. |
   | Surgery on a fresh Checkpoint | accepted race on "the Initiative is open"; its Drafts publish in one batch (ADR 0487 (mugicrew-a-surgery-is-filed-as-drafts…) §6) | git runs between its creates, and the land lock never wraps a git write (ADR 0429 (mugicrew-a-guard-or-body-two-held-claims-write-takes-the-land-lock) §1). The Initiative's closers take no lock, so the race stays accepted. |
   | Surgery joining a Checkpoint | accepted race on the whole `JoinVerdict` guard (kept by ADR 0487 §6) | Its Landing, Conflict, Critique and pivot halves are written under claims the TUI cannot take. A lock would close only the Surgery-against-Surgery half. |
   | Run-now's foreign hold | accepted race, until the guard is ruled for all its writers | The loop writes the same guard unlocked every tick, so a lock the TUI took alone would serialize nothing. A duplicate is one extra Errand. |

   The edit form stays last-write-wins against a claim-serialized body and
   against an agent session's own `bd update`. Priority rides under the lock
   in the edit form only because the description needs it.
3. **An accepted race is a fourth Serializer kind.** A constructor in `bd`
   takes the ADR and section that accept the race. The fake accepts it without
   a check, and the real cli ignores it as it does every Serializer. Every
   accepted site of §2 passes it, the creates included, so each names its
   class in code and a nil Serializer keeps meaning "a plain insert with no
   guard read". The foreign hold passes it to `HoldForeignUnder`.
4. **A test in `bd` pins the constructor's callers** to the sites of §2 by
   scanning non-test Go. A new use fails until this ADR and that list are
   amended.
5. **What the tests prove at a land-locked site.** The fake's token check
   proves the lock was held at the write. One test per site also proves the
   read was inside it: the edit form in the shape of jinbe's
   `TestEditSharedWritesUnderTheLandLockAndRereadsInsideIt`, and one chopper
   test each for find-or-file and check-and-lift, where a competing Checkup
   seeded before the helper runs is honoured. The Checkup's create carries the
   land token, so `CheckupFiling.New` gains a Serializer.
6. **The other tui writes need no ruling.** Four carry a small decision:
   - `dep remove` (remove blocker) is an idempotent single call in ADR 0070
     §1's commutative class, as `Core.RemoveEdge`'s signature already says;
   - the Signal form's priority rides `CreateSpec.Priority`, so the create is
     one insert;
   - `bdUpdate` is dead code and is deleted;
   - reject's check-then-close stays a commutative close, as `ClearHolds` is.

## Considered options

- **A standing rule: a keypress is a hand-run verb.** The human declined it.
  It would have put the edit form and the Checkup guard outside the contract,
  where the loop acts on what a race loses.
- **The land lock for every site.** It serializes nothing where the other
  writers hold claims or nothing, and a `+` keypress would wait behind a land.
- **nil for the accepted creates, the fourth kind only where the fake forces
  it.** A nil would then mean both "no guard read" and "a guard read we
  accept", and the Destination's "each write names its write class" would
  hold in comments only.
- **A Core method with no Serializer for the accepted whole-field writes.** It
  hides the class in the method name and adds a second way to write a field.
- **The TUI stops filing the foreign hold and leaves it to the loop.** It
  changes behaviour when no loop runs, or when the press was forced ahead of
  the frontier.

## Consequences

- chopper's two Checkup helpers and the `New` seam change in tui's Spec,
  ahead of chopper's own phase, because a lock only the TUI took would
  serialize nothing against `mugicrew checkup`. `checkup_verb.go` fills the
  same seam.
- `mugicrew recover` also lifts `paused:checkup`, with no guard read. It
  stays a plain commutative label remove.
- An edit pressed during a land waits up to the land lock's timeout and then
  reports the error in the form.
- The foreign-hold guard has five writers under three different claims or
  none. The offshoot Signal "The foreign-hold Errand guard is written under
  one serializer by all five of its writers" rules it for all of them; ADR
  0429 §1 points to the land lock.
- Sites accepted before this ADR (luffy's `refClash`, the hand-run verbs) keep
  their comments and are not moved onto the fourth kind here.
- `AdoptChain` and `ReleaseChain` are shared with the shell verbs and with
  `withdraw`, which releases under its own fence. How the helpers take their
  Serializer is the Spec's to shape.
