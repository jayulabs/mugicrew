# ADR 0481: Doctor reports the History window and Bounding warn-only, and never runs Bounding itself

Status: Accepted
Date: 2026-12-10

Chart mc-cnt48 (The Bead Graph's Dolt history stays bounded on each Device, in
the backup relay and on the backup remote, without losing the Work log's tamper
evidence). Decided with the human in the grilling session mc-cnt48.9. Fills in
the doctor side that ADR 0482
(mugicrew-a-device-s-copies-keep-a-30-day-history-window…) left open: the loop
runs Bounding only when idle and due, so an overdue copy or a failed Bounding
is doctor's to report. It follows the backup rows' pattern from ADR 0455
(mugicrew-a-backup-push-reads-backup-env-itself…): warn only, with a manual fix.

## Decision

1. **A "history window" row.** One row covers every Device-side copy: the live
   store, the backup relay, and the sync relay when a sync remote is
   configured. Its detail gives the window and, for each copy, its oldest
   commit's age and size on disk, e.g. `30 d window · live 34 d 0.8 GB ·
   backup relay 31 d 0.7 GB · sync relay 33 d 0.7 GB`.
2. **Due is shown, overdue warns.** A copy whose oldest commit is older than
   twice the window is *due*. The row stays ok and marks that copy `(due)`. A
   copy still due 7 days later (oldest commit older than 2× window + 7 days) is
   *overdue*. The row then **warns** and names the copy. It never fails: a late
   Bounding costs a few hundred MB.
3. **A "history bounding" row for the last run.** It is ok and shows the time
   of the last successful Bounding. It **warns** when the last run failed,
   showing when it failed, which step failed and the first line of the error.
   The next successful Bounding overwrites the record, so nothing is cleared by
   hand. It is **FAIL** only when the rollback itself failed and left the old
   live store set aside, because the live store may then be missing. Its manual
   fix names the set-aside path and how to put it back.
4. **`doctor fix` never runs `mugicrew history bound`.** The verb is only ever a
   manual fix. A safe fix runs without asking and changes only this machine.
   Bounding pushes to the off-machine backup remote and stops the server under
   any live session.
5. **Both rows skip when Bounding can't run.** That happens when there is no
   backup remote or the bd store is not a server. The skip gives the reason,
   e.g. "needs the backup remote". The off-machine backup row already warns
   about the missing remote.

## Considered Options

- **Warn as soon as a copy is due (past 2×).** Rejected: too noisy, because a
  busy loop is often due for a while before it gets an idle tick.
- **Warn only past 3× the window.** Rejected: a whole month with no idle hour
  would pass before doctor said anything.
- **One row per copy.** Rejected for one line that shows all copies side by
  side.
- **Bounding as a safe fix.** Rejected for the reasons in decision 4.
