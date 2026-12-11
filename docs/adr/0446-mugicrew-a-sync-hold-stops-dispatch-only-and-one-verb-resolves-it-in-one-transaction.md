# ADR 0446: A sync hold stops dispatch only, and one verb resolves it in one transaction

Status: Accepted
Date: 2026-11-29

Chart mc-wuaek.2 (a Bead Graph cloned and synced between Devices through a
named Dolt remote). Decided with the human in the grilling session
mc-wuaek.2.6, from the measurements in
`docs/research/two-clone-sync-beside-writers-and-conflict-states.md`.

## Context

ADR 0445 (mugicrew-sync-runs-its-own-commit-pull-and-push…) makes a merge
conflict roll back and hold dispatch. It left open what the human then sees and
does. Three measured facts bound the answer:

- A halted Device is clean. bd reads and writes keep working, and the Device
  drifts further from the remote with each write.
- Recovery by hand re-opens the merge with conflicts allowed. While the
  conflict is live, every `bd create` and `bd update` on the Device fails,
  including those of sessions still running.
- The repairs a sync runs after a pull (the foreign-key relink and
  `bd recompute-blocked`) do not run after a merge made by hand.

## Decision

1. **The state is named the sync hold.** A Device is under a sync hold while
   the latest `sync.*` event in its event log is `sync.failed` with class
   `conflict`. The hold is local to the Device and is never written to the
   graph.
2. **It stops dispatch only.** Efforts in flight finish and integrate. HITL
   launches stay allowed. By-hand bd writes are not blocked; install.md warns
   that each one may add a bead to the conflict. A dispatch refused under the
   hold gives the one-line why `sync hold: resolve with mugicrew sync --conflicts`.
   (Amended by ADR 0486: a claiming HITL launch refuses under the hold with the
   same one-line why; reattach and resume stay allowed.)
3. **The next sync whose pull completes without a conflict lifts it,** from any
   trigger. There is no separate step to lift it. The timer keeps trying while
   the hold stands.
4. **A verb resolves it, and the conflict is never live for other writers.**
   - `mugicrew sync --conflicts` lists the beads edited on both Devices, with
     each side's fields, so the human sees what the losing side would drop.
   - `mugicrew sync --ours <ids> --theirs <ids>` merges, resolves, commits,
     runs the repairs and pushes in one transaction. `--all-ours` and
     `--all-theirs` are the shortcuts.
   - Every conflicted bead must be named on one side. The verb refuses
     otherwise and prints the beads missing. Nothing is resolved by default.
   - It runs beside a live loop and sessions. A writer that lands mid-resolve
     fails the transaction; the verb reports that as transient and the human
     re-runs it. (Amended by ADR 0454: only a write to a row the
     transaction also writes fails it, and the verb retries.)
   - The same child id minted on both Devices is listed as its own kind. The
     verb refuses to resolve it and points to install.md's by-hand steps.
     (Amended by ADR 0451: `mugicrew sync --rename <id>` renames the local
     child instead.)
   - install.md documents the verb, with the raw SQL of the research doc's §7
     as the fallback.
5. **Resolution is a whole-row pick.** Labels merge; any other bead both
   Devices edited halts, and the human picks one Device's row. The losing
   side's values stay readable through `bd history <bead>`. Field-level merge
   is phase 4 of the Initiative.
6. **`sync.failed` has three classes.**

   | Class | When | Effect |
   |-------|------|--------|
   | `conflict` | the pull's merge conflicted | sync hold |
   | `repair` | the pull merged, but the foreign-key relink or `bd recompute-blocked` failed | bar mark; the push is withheld and the repair is retried on every sync; no hold |
   | `transient` | everything else, bad credentials included | bar mark; retried on the next tick; no hold |

   bd sync's exit 4 (a stuck working set) never occurs, because mugicrew sync
   does not wrap bd sync. The `repair` class is its analogue.
7. **One event per attempt,** as the backup push writes.
   - `sync.failed` carries `trigger` (`cli`, `loop-start`, `loop-stop`,
     `timer`), `class` and `err` (Dolt's error, scrubbed of credentials). For
     `conflict` it also carries `beads` (the ids edited on both sides since the
     merge base, computed by diff, because Dolt's rollback error names none),
     `ahead` and `behind`. (Amended by ADR 0454: computed by a rolled-back
     merge, because the diff over-reports.)
   - `sync.done` carries `trigger`, `pulled`, `pushed` and `duration_ms`.
8. **The wording.**
   - Tab bar, by class of the latest attempt:
     `sync held: 2 beads edited on two Devices · mugicrew sync --conflicts`,
     `sync repair failed (see Logs)`, `sync failed (see Logs)`.
   - Doctor has one Sync row on any graph with a sync remote:
     - held: `sync hold since 14:05: 2 beads edited on this Device and another (<ids>). Dispatch is held. List: mugicrew sync --conflicts. Resolve: mugicrew sync --ours <ids> --theirs <ids>.`
     - stale, a warning when the last clean sync is over 1 h old:
       `last clean sync 3 h ago (latest: <err>)`
     - repair: `merged but not repaired: <err>. Retried on every sync.`

## Considered Options

- **install.md only, by hand.** No new code. Rejected: the three SQL statements
  must share one connection, the live conflict breaks running sessions' writes,
  and the repairs are forgotten. A conflict is the one sync failure that always
  needs the human.
- **A verb that only opens the conflict and finishes after `bd conflicts
  resolve`.** Kept as the fallback if a prototype finds Dolt cannot resolve
  inside one transaction. It would open the conflict only when no effort is in
  flight.
- **The hold also refuses HITL launches.** Rejected: the human is at the
  keyboard and can judge a stale graph, and the hold for a mainline behind the
  graph stops dispatch only.
- **Auto-settle edits to different fields of one bead.** Fewer holds and
  nothing lost. Rejected for this phase: it is field-level merge code, which is
  phase 4's subject.
- **Write `sync.failed` only when the class or the bead set changes.** Quieter
  logs. Rejected: "latest event" would no longer mean "latest attempt", and
  doctor's stale warning would need its own timestamp.

## Consequences

- A sync hold repeats a `conflict` event every timer tick until it is resolved.
- Picking a row discards the other Device's edits to that bead, including edits
  to fields the winner never touched. The human re-applies them by hand.
- Whether Dolt can merge, resolve and commit inside one transaction was not
  measured when this was decided. ADR 0454
  (mugicrew-the-sync-resolve-verb-is-one-transaction…) measured it: it can, and
  the fallback is dropped.
- A graph that stays offline or misconfigured never holds dispatch; only
  doctor's stale warning shows it.
