# ADR 0466: withdraw, jira and contexts write sites are ruled per site, and cancel's release and jira intake's carrier read are accepted races

Status: Accepted
Date: 2026-11-30

Amends:
- ADR 0438 (mugicrew-tui-keypress-writes-are-ruled-per-site…), whose
  Consequences leave "how the helpers take their Serializer" for withdraw's
  release to the Spec, and whose §4 pin test accepts this ADR's sites and
  literal beside its own;
- ADR 0459 (mugicrew-root-read-then-write-sites-are-ruled-per-site…), whose
  Consequences leave "withdraw's own release" to the Initiative's last phase.

Chart mc-5bg93.47 (withdraw, jira, contexts, robin, sanji and the last tui and
root bindings reach bd only through bd.Core, with a module-wide bd var scan),
settled by its grilling mc-5bg93.47.5. The research doc
`docs/research/withdraw-jira-contexts-write-sites-and-the-claim-or-lock-each-runs-under.md`
found 12 bd writes in withdraw, jira and contexts (robin and sanji make none),
three of them unruled. Row numbers below are that doc's.

## Decision

1. **withdraw's fence is not a Serializer.** Its liveness holds are the same
   flock as the dispatcher hold of ADR 0380 (mugicrew-the-bd-core-types-its-write-class…)
   §3, but here they only refuse a bead someone else holds. As with ADR 0464
   (mugicrew-loop-chopper-brook-write-sites-are-ruled-per-site…) §1's loop lock
   and its rows 9-11, each write takes the class its call has and no `UnderHold`
   is passed. Per ADR 0459 §2 the class is the same whether a shell or the TUI
   runs withdraw or cancel.
2. **The rulings.**

   | Row | Site | Class |
   |---|---|---|
   | 1 | `fence`'s `casClaim` on each open HITL bead of the set | CAS on `status = open`, after the liveness hold. A mismatch refuses the verb. |
   | 2 | `dropExcept`'s best-effort `unclaim` | CAS (`--if-assignee`). The dropped error stays: a bead that did not revert is a bd fault to surface by hand. |
   | 3 | `dropAfterClose`'s re-read, then `unclaim` on each CAS'd bead still unclosed | CAS; the read only picks which beads skip the unclaim. |
   | 4, 5, 6 | `run`'s force-closes of Errands, the rest of the set, and a cancel's Initiative | idempotent forced close in one call. Nothing is passed. |
   | 7 | contexts' `StampCut`: `ShowBead(target)` then `addStamp` | commutative label add decided by a read, ADR 0070 (mugicrew-one-bd-write-rule) §3's label shape. The src's claim is not cited as covering it (ADR 0459 §1). Racers share one src, so they add the same `repo:` label. Nothing is passed. |
   | 8 | cancel's `releaseChain` on each `--release` head | **accepted race**, `ReleaseChainUnder(h, bd.AcceptedRace("0466", "3: withdraw release"))`, replacing nil. The head is outside the fenced set, and its other writers (`initiative adopt`/`release`, the TUI's adopt/release) are accepted races already (ADR 0438 §2, ADR 0459 §3 row 24). |
   | 9 | withdraw cleanup's `dropDrafts` | accepted race, already ruled: ADR 0462 (mugicrew-session-write-sites-are-ruled-per-site…) §3. Unchanged. |
   | 10 | jira `Intake`: `CarrierOf(jira-<KEY>)` then the Signal's create | **accepted race** on the create. `NewSignalWithRef` gains a Serializer and moves onto `Core.Create` with `ExternalRef`; `Intake` passes `bd.AcceptedRace("0466", "3: jira intake carrier")`. The guard's other writers, luffy's `SeedInitiative` and the TUI's Initiative with an external ref, are accepted races (ADR 0423 (mugicrew-hand-run-verbs-and-the-initiative-ref-race…) §2, ADR 0438 §2). Two intakes of one key at once both survive; the duplicate is visible and `mugicrew duplicate` fixes it. |
   | 11 | jira `Retire` of the new Signal onto the carrier | commutative single calls (a forced close, `RemoveEdge`, `Supersede`) decided by a read, the shape of ADR 0459 §3 row 25's `duplicate`. Nothing is passed; the deciding read is row 10's. |
   | 12 | `run`'s re-plan under the fence | rows 4-6 read as a pair; no write. |

3. **The pin.** `bd/accepted_race_test.go`'s `acceptingADRs` gains `"0466"`.
   Its site list gains `"withdraw/withdraw.go:0466 3: withdraw release"` and
   `"jira/intake.go:0466 3: jira intake carrier"`. The caller, not the bd
   helper, passes the Serializer, so the class shows at the site.

## Considered options

- **The fence hold as a named Serializer** (`UnderHold` wherever a signature
  takes one). Rows 1-6 take none, and the one read-then-write (row 8) writes a
  bead the fence does not hold.
- **Fence the released heads too** and pass `UnderHold` for row 8. It changes
  the cancel's behaviour (a held head would refuse it) for a race its sibling
  release sites already accept.
- **The land lock for row 8 or row 10.** Neither guard's other writers take
  it, so it would serialize nothing at row 8 and only the intake-against-intake
  half at row 10, unlike `NewLatch`'s guard (ADR 0459 §3 row 16).
- **nil for row 10's create**, since its read decides only the Retire. The read
  decides whether the new Signal survives, and ADR 0438 §3 keeps nil meaning
  "no guard read".
