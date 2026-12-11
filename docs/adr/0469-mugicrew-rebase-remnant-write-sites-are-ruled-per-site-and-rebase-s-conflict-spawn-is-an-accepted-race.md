# ADR 0469: rebase and remnant write sites are ruled per site, and rebase's Conflict spawn is an accepted race

Status: Accepted
Date: 2026-12-04

Amends:
- ADR 0459 (mugicrew-root-read-then-write-sites-are-ruled-per-site…), whose
  §1 gives a session's claim only its own bead and its own Drafts; §4 below
  widens "its own Drafts" to the members of a Draft container of its own;
- ADR 0438 (mugicrew-tui-keypress-writes-are-ruled-per-site…), whose §2 does
  not list the TUI's New-menu `r` row (`requestRebase`) or the Remnant row's
  `X` drop (`runRemnantDrop`); both are ruled here, by the sites they reach.

Chart mc-5bg93.51 (rebase and remnant reach bd only through bd.Core, their
tests on the floor, and the bd var scan catches bd funcs inside package-level
literals), settled by its grilling mc-5bg93.51.5. The research doc
`docs/research/rebase-remnant-strand-write-sites-and-the-claim-or-lock-each-runs-under.md`
found 29 bd writes in `rebase.Request`, `remnant.Drop`, `remnant.Offshoot` and
`remnant.Respin`, and six in `strand.File` (S1-S6), of which only S1 had no
ruling. Row numbers below are that doc's.

## Decision

1. **One ruling per site, whoever runs it.** Every site lives in `rebase`,
   `remnant` or `bd`. The root verbs (`rebase_verb.go`, `remnant_verb.go`), the
   TUI's `r` and `X`, and a Remnant's HITL session all reach the same lines.
   Under ADR 0459 §2 each site takes one class, with no per-caller rows.
2. **The rows already ruled by class.** Each keeps the class its call has, and
   nothing is passed beyond what is listed:

   | Row | Site | Class |
   |---|---|---|
   | 2 | a chart-conflict spawn's `blocks` edge onto a set-aside sweep | commutative `dep add` |
   | 3, 4 | `edgeBehindMainline`'s edge, then `Unpause(behind-mainline)` on a paused Checkpoint member | commutative single calls decided by a read, edge before lift. The member may be held by a dispatcher at the moment; that is accepted, as both calls commute (ADR 0070 (mugicrew-one-bd-write-rule) §3). |
   | 5, 6 | `take`'s `Block(rem, child)` and `Block(rem, pivot)` | commutative `dep add` on the Remnant |
   | 7, 9 | `SweepUnstarted`'s and `recordStranded`'s `AppendLines` on the Remnant | the land lock, inside `bd.AppendLines` (ADR 0430 (mugicrew-jinbe-s-multi-writer-bodies-take-the-land-lock…) §1). Unchanged. |
   | 8 | `SweepUnstarted`'s `ForceCloseAll` of the landed container's unstarted children | idempotent forced close in one call, decided by the earlier `Running` read. A child claimed between that read and the close is force-closed anyway; that is accepted, as ADR 0464 (mugicrew-loop-chopper-brook-write-sites-are-ruled-per-site…) §2 row 12 accepts for a swept Checkpoint's children. |
   | 10 | `closeErrands`' close of each unclosed before-land Errand | commutative close decided by a read |
   | 11, 13 | Drop's and Offshoot's close of the Remnant | commutative close |
   | 15 | `Stamp`'s `chart:defogged` on the respin Chart | commutative label add |
   | 18, 23, 25 | respin's `Block` edges (a new member on its replay conflict; the respin Chart on a late blocker; the respin Checkpoint on an unclosed Errand) | commutative `dep add` |
   | 19 | `refile`'s `Supersede(old, new)` | idempotent supersede (ADR 0459 §4) |
   | 20, 21 | `adopt`'s and `chartAdoptLegs`' `AppendLines` on a new member | the land lock, inside `bd.AppendLines`. Unchanged. |
   | 24 | `CarryOrdering(landed, cp)` | commutative `dep add` on each unclosed dependent |
   | 27 | Checkpoint respin's `Publish` | atomic batch: the Remnant and its own Drafts |
   | 28 | Chart respin's `PublishAll`, closing the landed Chart and adding its supersedes edge | atomic batch, the landed Chart's close decided by a read |
   | 29 | the post-publish `drafted-by` label remove | commutative label remove, error dropped |

3. **The rows that change.**

   | Row | Site | Class |
   |---|---|---|
   | 1 | `rebase.Request`'s `SpawnChildIfAbsent` of the requested Conflict or chart-conflict | **accepted race**, `AcceptedRace("0469", "3: rebase conflict")`, replacing nil. See §5. |
   | 12 | Offshoot's `RemnantOffshootTitled` guard, then the Signal's create | **the land lock, inside `bd.NewRemnantOffshoot`**: the helper moves onto `Core.Create` (with a discovered-from Dep) and re-reads the title guard and creates under one `bd.WithLandLock` token, the shape of `NewLatch` (ADR 0459 §3 row 16). Its writers are a Remnant session under the Remnant's claim and a human under none, so ADR 0450 (mugicrew-the-foreign-land-hold-errand-guard…) §1 applies. `take`'s `AppendLines` has released the lock before, so it never nests. The helper takes no Serializer parameter. |
   | 14 | `SpawnRespin`: the respin container, a Draft of the Remnant | `UnderClaim(rem.ID)`, ADR 0459 §1's creator role |
   | 16, 17, 26 | `replayConflict`, `memberFor` and `fileSweep`: the respin container's members (not Drafts) | `UnderClaim(rem.ID)`, under §4 |
   | 22 | `copyNotes` onto a new member: the old child's notes read, then the write | `Core.SetField(id, Notes, …, UnderClaim(rem.ID))`, replacing the raw `bd update --notes`, under §4 |

   As with ADR 0459 §3 row 27, the helpers add no claim refusal: a hand-run
   respin passes the same token, and the fake proves the claim in tests.
4. **A session's own Drafts include its Draft container's members.** ADR 0459
   §1's creator role covers the creates (and the whole-field writes on them)
   of the members a Draft container of the session's own gets before it is
   published. Only the respin writes that container's child set: the loop
   never sees a Draft container, and no other writer files under it.
5. **Why row 1 is an accepted race and not the land lock.** The Conflict guard
   has two writers: jinbe's `spawnConflict` under the container's claim, and
   `rebase.Request` under none. ADR 0429 (mugicrew-a-guard-or-body-two-held-claims…)
   §1 and ADR 0450 §1 would put both under the land lock. This ADR does not,
   because:
   - a requested rebase is human-only (ADR 0262 (mugicrew-a-requested-rebase-is-a-human-filed-conflict-variant…)) and rare;
   - the loss is a duplicate, two open Conflict children: a requested one and
     a real one, both visible. jinbe's next `spawnConflict` closes an open
     requested Conflict superseded, and `mugicrew duplicate` fixes it
     otherwise;
   - the lock would change jinbe's `spawnConflict` and its supersede logic,
     outside this Chart's packages.
   No offshoot Signal is filed to apply ADR 0450's rule here.
6. **S1: strand's Remnant spawn keeps its caller's claim.** `strand.File`'s
   `SpawnRemnantIfAbsent` runs under the claim its caller passes: jinbe's
   Checkpoint claim on its landed-container leg, jinbe's Landing claim on a
   Workspace Chart's Landing leg, nami's Chart claim on `fileChartRemnant`.
   This is an exception to ADR 0429 §1, because the writers do not overlap: a
   Checkpoint has the one writer, and for a Workspace Chart jinbe files before
   it closes the Landing while nami's late re-run acts only when it finds no
   open Landing (`nami/nami.go:1454-1456`), and then finds the Remnant and
   writes nothing. No code changes in strand, jinbe or nami. S2-S6 stay ruled
   as they are (ADR 0070 §1, ADR 0430 §1).
7. **The pin.** `bd/accepted_race_test.go`'s `acceptingADRs` gains `"0469"`.
   Its site list gains one entry, `"rebase/rebase.go:0469 3: rebase conflict"`.
   No other row passes `AcceptedRace`. The caller passes the Serializer, so the
   class shows at the site.

## Considered options

- **Row 1 under the land lock in both writers** (ADR 0450's shape). Rejected
  in §5.
- **Row 1 under `UnderClaim(container)`.** rebase holds no claim, and jinbe
  may hold that one at the moment.
- **Row 12 under `UnderClaim(rem)`.** True for a session; a hand-run passes a
  claim it does not hold, and the guard's writers are claimed and unclaimed.
- **Rows 16, 17, 26 as Drafts of the Remnant** (`DraftedBy: rem.ID`), so ADR
  0459 §1 covers them unamended. It changes behaviour: `Publish` would open
  them.
- **S1 under the land lock inside `SpawnRemnantIfAbsent`.** It changes
  strand's call, which charting ruled out, for a race the Landing's close
  already orders.
- **S1 with an `AcceptedRace` passed by jinbe and nami.** It changes both
  callers to name a race that does not happen.
