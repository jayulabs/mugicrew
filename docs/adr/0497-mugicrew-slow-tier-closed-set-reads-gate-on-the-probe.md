# ADR 0497: the TUI's slow tier reads its closed set direct, gated on the probe and spaced 60 s, with no 30 s floor

Status: Accepted
Date: 2026-12-11
Amends: ADR 0197 (mugicrew-tui-v2-refresh-reads-the-open-set-fast-and-closed-lineage-slow), its 30 s slow cadence; ADR 0232 (mugicrew-tui-on-demand-closed-beads-stay-loaded…), the two bd processes of a slow read.

Chart mc-84ply (mugicrew's polling reads stop keeping the Bead Graph's dolt
server busy). The human settled this at prototype mc-84ply.7, which is on
refs/mugicrew/prototypes/mc-84ply (`apps/mugicrew/prototypes/pollgate/`,
`slow.html`). ADR 0494 (mugicrew-gated-polling-reads-go-direct) gates the hot
reads and makes them direct. ADR 0495 (mugicrew-polling-gate-scales-per-tui)
sets the gate. The slow tier was left out of both: every 30 s it reads the
skeleton (`bd sql`), works out DefaultIDs in Go, and reads those beads
(`bd list --all --id`).

## Decision

1. **The slow read goes direct.** The skeleton is one direct select on the
   TUI's single read-only connection. DefaultIDs stays the pure Go walk over
   it. The beads come from the hot reads' literal-id hydrate over those ids.
   No bd process is involved.
2. **It is gated on the TUI's own probe, with no 30 s floor.** A slow read
   runs only after a probe change since the last slow read, and at most once
   per 60 s. A change inside the spacing marks the read pending, and it runs
   once the spacing is up, so no change is dropped.
3. **The clock never forces a read.** DefaultIDs' 24 h windows only shrink as
   time passes: nothing enters the set without a write, and every write moves
   the probe. The TUI keeps its last skeleton and re-runs DefaultIDs over it in
   memory on its own clock, dropping beads that have aged out, with no read.
4. **Local triggers read only what they need.** A claimed bead (from sessions
   or recents) that the TUI does not hold, or an open bead that dropped out of
   OpenSet, is read at once by its id alone, through the direct hydrate. It
   does not wait for a full slow read.
5. **On-demand reads stay forced.** F5, entering Graph, a settings save and
   `s any` / `s closed` still start a slow read at once, whatever the spacing
   (ADR 0232).

## Evidence

The scratch copy of the live graph had 9,195 beads, 707 of them in the default
set, on its own dolt server. CPU came from /proc. Every run had the loop and one
TUI, with the hot reads gated and direct. Idle runs lasted 5 min. Load runs
lasted 10 min and replayed the live change trace (2.6 changes/min). Load
figures are net of the writer's 0.30 s/min.

| slow tier | idle | under load |
|---|---|---|
| none (hot reads only) | 0.52 s/min | 0.76 s/min |
| bd at the 30 s floor (today) | 2.46 s/min | – |
| direct at the 30 s floor | 2.22 s/min | – |
| direct, gated, no spacing | 0.70 s/min | 2.70 s/min |
| **direct, gated, 60 s spacing** | **0.70 s/min** | **1.52 s/min** |

A slow read costs about 0.89 s of dolt CPU through bd and 0.85 s direct. The
cost is the read's size (the whole skeleton plus 707 hydrated beads), not bd's
process. That is why going direct alone does not pass the gate at the floor.

## Considered Options

- **Keep the 30 s floor, on bd or direct.** Rejected. It fails the ≤ 1 s/min
  idle gate either way.
- **Gate with no spacing.** Rejected. Every change re-reads the whole set,
  which costs about 1.9 s/min at the live change rate.
- **A timer at the next age-out.** Not needed. Age-out only removes beads, and
  that can be done in memory.

## Consequences

- A change to a closed bead that no drop-out, claim or on-demand read covers
  can show up to about 60 s late in the closed part of the Graph. Open beads
  still refresh on the hot tier.
- Under load the slow read is still the largest share of dolt CPU left.
  Making it incremental (re-hydrating only the changed beads) is possible
  later work. It is not part of this Spec.
