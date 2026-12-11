# ADR 0494: mugicrew's gated polling reads read the Bead Graph through direct SQL, not bd

Status: Accepted
Date: 2026-12-10
Amends: ADR 0153 (mugicrew-bd-runs-in-dolt-server-mode…) decision 1: server mode alone is no longer the whole fix for the polling reads. Writes stay on bd under ADR 0070 (mugicrew-one-bd-write-rule) and ADR 0153's retries.

Chart mc-84ply (mugicrew's polling reads stop keeping the Bead Graph's dolt
server busy). The human settled it at prototype mc-84ply.4, which is on
refs/mugicrew/prototypes/mc-84ply. A four-table change probe gates the TUI's
and the loop's polling reads, and the done gate is a dolt sql-server CPU of
≤ 1 s/min for one TUI plus the loop. The question was whether those reads
could stay `bd list` / `bd ready` behind the gate.

## Decision

1. **Every gated polling read goes direct.** OpenSet, OpenList, InProgress,
   PausedList and Ready run as the two-step literal-id SQL of
   `docs/research/direct-sql-reproducing-bd-ready-and-polled-bd-list-reads.md`.
   They use the process's one read-only connection, the same one the probe
   uses. They do not run as bd processes.
2. **The 30 s floor's reads go direct too.** A forced read is the same direct
   read as a change-driven one. No bd ready is kept on the floor.
3. **Defer wake is not solved by an unconditional bd ready.** bd ready's write sweep wakes
   expired dated defers, and a direct Ready does not run it. The Spec has to
   cover defer wake some other way: see the Amendment below, a loop-only,
   conditional bd ready.

## Evidence

The prototype replayed one TUI (a probe every 3 s, then OpenSet + Ready) and
the loop (a probe every 15 s, then its four reads) against a scratch copy of
the graph. The copy had 9,160 beads and about 51k commits, on its own dolt
server. dolt CPU came from /proc. "Under load" replayed the change times
measured on the live graph: a crew of 1 HITL and 4–5 AFK made 2.6 changes a
minute. The figures for load are net of the writes' own cost (0.37 s/min).

| read path | idle | under load |
|---|---|---|
| ungated bd (today) | 25.75 s/min | 23.6 s/min |
| gated bd | 4.66 s/min | 5.96 s/min |
| gated direct | **0.63 s/min** | **0.80 s/min** |
| gated direct, floor Ready via bd | 1.88 s/min | 1.33 s/min |

One bd read costs the server about 0.46 s of CPU, and a direct read about
0.06 s. A probe costs about 1 ms. Even on an idle graph the floor forces about
ten reads a minute, so gated bd cannot meet the gate. Only gated direct passes
in both cases. The probe fired on the replayed bd commits over a long-lived Go
connection in autocommit (`go-sql-driver/mysql`, `CGO_ENABLED=0`), with no new
transaction per call.

## Considered Options

- **Gated bd list / bd ready.** Rejected. It fails the gate even with no
  writes, because of the floor.
- **Direct reads, with the floor's Ready kept on bd so bd's defer wake still
  runs.** Rejected. One bd ready per floor per process is over the gate on its
  own.

## Consequences

- With several TUIs, each one pays its own probe fires. The model puts 3 TUIs
  with a crew writing 8 times a minute at about 3.3 s/min, even on the direct
  path. How the gate should scale with open TUIs is a separate defog bead on
  this Chart.

## Amendment: the loop wakes expired dated defers (mc-84ply.5)

Date: 2026-12-11. Settles decision 3. The human chose this at the grilling
"How a direct Ready still wakes expired dated defers".

1. **Only the loop wakes.** At each 30 s floor the loop runs one direct
   check: `SELECT 1 FROM issues WHERE status='deferred' AND defer_until IS NOT
   NULL AND defer_until <= UTC_TIMESTAMP() LIMIT 1`. Only when it finds a row
   does the loop run a real `bd ready`, whose sweep wakes the bead through bd
   (ADR 0070 (mugicrew-one-bd-write-rule)). bd's commit moves the change probe,
   so the next gated read sees the bead as open.
2. **TUIs never wake.** With no loop running, nothing wakes an expired dated
   defer; a human can still run `bd ready` by hand. Without a loop no crew
   dispatches from Ready, so the lag harms nothing.
3. **A failed wake retries itself.** A failed `bd ready` gets ADR 0153's
   retries. If it still fails, the next floor's check finds the same row and
   tries again. There is no extra failure state.
4. **The contract test pins it.** It seeds an expired dated defer and asserts
   three things: the direct Ready leaves it out, the check finds it, and after
   `bd ready` the bead is `open` and in the direct Ready.

Considered and rejected:

- **Report expired defers as open in the direct Ready, with no write.** OpenSet
  would still show the bead as `deferred` (a Draft to mugicrew) while Ready
  showed it as open.
- **Assert that mugicrew writes only dateless defers and accept the lag.** That
  silently breaks `bd defer --until` for humans.
- **Schedule the wake from `MIN(defer_until)`.** It is exact, but it adds
  timer state that every change must refresh. The floor check costs about 1 ms,
  and a lag of 30 s or less is fine for defers measured in hours or days.

Out of scope: mugicrew shows any `deferred` bead, a human's dated defer
included, as a Draft until it wakes (`bd/succession.go`, `Draft()`). The live
graph has no dated defers.
