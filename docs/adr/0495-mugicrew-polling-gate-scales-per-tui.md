# ADR 0495: the dolt CPU gate is stated per extra TUI, and a TUI reads Ready from its OpenSet

Status: Accepted
Date: 2026-12-11
Amends: ADR 0494 (mugicrew-gated-polling-reads-go-direct), its Consequences line on several TUIs.

Chart mc-84ply (mugicrew's polling reads stop keeping the Bead Graph's dolt
server busy). The human settled this at grilling mc-84ply.6. Each TUI runs its
own probe and its own gated reads, so dolt CPU grows with every TUI left open.
The prototype's model (refs/mugicrew/prototypes/mc-84ply) puts each extra idle
TUI at about 0.26 s/min with two direct reads per fire. That is mostly the
30 s floor: two forced fires a minute. With one read per fire it is about
0.14 s/min.

## Decision

1. **The gate is stated as a base plus a margin.** dolt sql-server CPU is
   ≤ 1 s/min for the loop plus one idle TUI, and **each further idle TUI adds
   ≤ 0.3 s/min**. Both are measured idle. Figures under the reference crew's
   load are reported, not gated. The gate lives in `docs/tui-refresh-gates.md`.
2. **The TUI does not read Ready on its own.** On a fire, whether from a change
   or the floor, the TUI reads OpenSet directly and works out Ready from it in
   memory. OpenSet holds every non-closed bead, so it holds every row that
   Ready returns. The in-memory filter must match the direct Ready SQL of
   `docs/research/direct-sql-reproducing-bd-ready-and-polled-bd-list-reads.md`
   row for row and in order (priority, then created_at ascending), with the
   same exclusions and the stored `is_blocked` trusted. A contract test checks
   this against the direct query. Whatever the Spec decides counts as Ready for
   an expired dated defer also applies to this filter.
3. **The loop keeps its four direct reads.** Its Ready drives dispatch, so it
   stays the exact query.

## Considered Options

- **A total for a named number of TUIs** (e.g. the loop plus 3 idle TUIs ≤ 1 s/min).
  Rejected. It can only just be reached even with one read per fire (0.91
  s/min modelled), and it leaves the cost of a fourth TUI unstated.
- **Keeping the 1-TUI gate and leaving several TUIs outside it.** Rejected.
  The Chart exists because the load grows with every TUI left open, so that
  growth needs a bound.
- **Comparing the probe's per-table hashes to skip reads.** Rejected. OpenSet
  and Ready both depend on all four probed tables, so almost every write
  touches something they read.

## Consequences

- Many TUIs are still bounded only linearly. One shared poller stays with the
  separate Signal "Refactor idea: separate process/goroutines that do the
  polling".
