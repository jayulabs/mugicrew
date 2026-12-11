# ADR 0459: root read-then-write sites are ruled per site, and a session's claim covers only its own bead and Drafts

Status: Accepted
Date: 2026-11-29

Amends:
- ADR 0070 (mugicrew-one-bd-write-rule) §1, whose commutative list gains
  `bd supersede` (`Core.Supersede`);
- ADR 0423 (mugicrew-hand-run-verbs-and-the-initiative-ref-race…) §1, whose
  sentence "serialized by that session's claim" is narrowed by §1 below;
- ADR 0438 (mugicrew-tui-keypress-writes-are-ruled-per-site…) §4, whose pin
  test accepts this ADR's sites and literal beside its own.

Chart mc-5bg93.35 (the root main package reaches bd only through bd.Core, its
tests seeding a bdtest graph), settled by its grilling mc-5bg93.35.5. The
research doc
`docs/research/root-write-sites-and-the-claim-or-lock-each-runs-under.md` found
ten root read-then-writes that name no serializer (its rows 14-18, 23-27), and
asked whether a session's claim on its own bead serializes a write to another
bead. Row numbers below are that doc's.

## Decision

1. **A session's claim serializes only what its holder alone writes**: its own
   bead, and the creates, deletes and publishes of its own Drafts (ADR 0070
   §1's creator role). A verb run in a claimed session that writes a Chart, a
   sibling, or a guard on beads other writers touch is not serialized by that
   claim; each such site is ruled in §3. ADR 0423 §1's "inside the contract,
   serialized by that session's claim" holds only in this narrow sense.
2. **A hand-run site takes one class, whoever runs it.** The root cannot tell
   a human from a session at these verbs, and the fake refuses a nil
   `SetField`. ADR 0423 §1 still says who may run a verb outside the
   contract; the class written in code is the one in §3, the same for a
   human and a session.
3. **The rulings.**

   | Row | Site | Class |
   |---|---|---|
   | 14 | `signal offshoot`: its placement read ("the Initiative is open", "the container is not closed") then the create | accepted race, `AcceptedRace("0459", "3: signal offshoot placement")` on the create. The guards' writers (an Initiative's close, a container's land or withdraw) take no lock, as with ADR 0438 §2's Surgery-on-a-fresh-Checkpoint. |
   | 15 | `errand new`: its placement read then the create | accepted race, `"3: errand new placement"`, for the same reason |
   | 16 | `latch jira\|mr`: "one Latch per ref", then the create | **the land lock, inside `bd.NewLatch`**: the decisive `LatchOf` re-read and the create run under `bd.WithLandLock`, and the create carries the token. Its writers are sessions under different Signals' claims and humans under none, so ADR 0450 (mugicrew-the-foreign-land-hold-errand-guard…) §1 applies. The Jira and Forge reads run before the lock, never inside it. Only the root calls the helper and no root caller holds the lock, so it never nests. |
   | 17 | `surgery new --initiative` | accepted race, `"3: surgery fresh checkpoint"`, as ADR 0438 §2's row: git runs between its creates. The race is the "Initiative is open" guard only; the Surgery is no longer open and unclaimed between writes, as its Drafts publish in one batch (ADR 0487 (mugicrew-a-surgery-is-filed-as-drafts…) §6). |
   | 18 | `surgery new --checkpoint` | accepted race on the whole `JoinVerdict` guard, `"3: surgery joins checkpoint"`, as ADR 0438 §2; the `JoinVerdict` race stays accepted (ADR 0487 §6) |
   | 23 | `initiative adopt` (a human, or a triage or Discussion session) | accepted race, `"3: initiative adopt"`, as ADR 0438 §2's adopt |
   | 24 | `initiative release` | accepted race, `"3: initiative release"` |
   | 9, 26 | `obsolete`, `supersede`: refusal reads then a forced close and, for supersede, the supersedes edge | commutative single calls decided by a read, the shape of `ClearHolds` (ADR 0430 (mugicrew-jinbe-s-multi-writer-bodies-take-the-land-lock…) Consequences). Nothing is passed in code. |
   | 25 | `duplicate`: `LiveHead`, then `Carry`, `Retire` | commutative single calls (`AddEdge`, a forced close, `RemoveEdge`, `Supersede`). A stale `LiveHead` carries the dependents onto a head that closed meanwhile, releasing them early; that is accepted as visible and re-runnable. Nothing is passed in code. |
   | 27 | `approval rework` | `UnderClaim(<approval>)` for the Draft `Delete` and each `SpawnChild` create: every Draft it touches is the Approval's. The `chart:defogged` remove stays a commutative label call and `Publish` an atomic batch. The helper adds no claim refusal; the fake proves the claim in tests. |
   | 19, 20 | `chart append\|drop`, `chart finish` | the land lock stays inside `EditChartBody` and `FinishChart`, now through `bd.WithLandLock`, so each write is a core call carrying the token. No caller wraps them: the lock is not reentrant. |

4. **`bd supersede` is commutative.** `Core.Supersede` adds one idempotent
   supersedes edge, so it joins ADR 0070 §1's list beside `dep add`, as its
   signature (no Serializer) already says.
5. **The accepted-race pin widens.** The test in `bd` that pins
   `AcceptedRace`'s callers accepts the ADR literal `"0459"` as well as
   `"0438"`, and its list gains this ADR's six `main.go`, `offshoot.go` and
   `errandnew.go` sites. A new use still fails until an ADR and that list are
   amended.

## Considered options

- **A claimed session's verb passes `UnderClaim(<own bead>)` for every write.**
  Two defog sessions of one Chart hold two claims over one body: the case ADR
  0429 (mugicrew-a-guard-or-body-two-held-claims-write-takes-the-land-lock) §1
  says neither claim serializes.
- **Branch on `session.CalledByAgent`**: a claim for a session, an accepted race
  for a human. Two classes per site, and the claim does not cover these beads
  anyway (§1).
- **A fifth Serializer kind for hand-run writes.** ADR 0438 already rejected a
  second way of naming "unserialized".
- **The latch guard as an accepted race**, like luffy's `refClash` (ADR 0423
  §2). That was accepted before ADR 0429 and 0450; every writer of this guard
  goes through one helper, so the lock closes it completely at the cost of a
  wait behind a land.
- **Amend ADR 0438's list instead of a new ADR.** Cheaper for the pin test, but
  ADR 0438 rules TUI keypresses and these are root verbs.

## Consequences

- `initiative adopt` and `release` stop passing nil to `AdoptChainUnder` and
  `ReleaseChainUnder`; `withdraw`'s own release is the Initiative's last
  phase's to rule.
- `NewLatch`, `NewOffshoot` and `NewErrand` reach the create through the core
  with a Serializer, not the raw CLI.
- A `latch` filed during a land waits up to the land lock's timeout and
  reports a timeout as an ordinary filing error.
