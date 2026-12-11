# ADR 0484: A lost refereed claim puts its row back as it was before the claim

Status: Accepted
Date: 2026-12-10

Chart mc-wuaek.20 (a claim refereed by the sync remote, with a synced liveness
fact, so two Devices can run the loop at once). Decided with the human in the
prototype session mc-wuaek.20.2, from runs on two scratch clones of a real-sized
graph (8,750 beads, bd 1.3.0, Dolt 2.3.4, relays as ADR 0471,
a-sync-dials-its-remote-through-a-sync-relay…, and a `file://` remote). The
harness, raw results and a click-through demo are on the local side ref
`refs/mugicrew/prototypes/mc-wuaek.20`, under `apps/mugicrew/prototype-claim-loss/`.

## Context

A refereed claim is pull, the status CAS of ADR 0052 (claim-is-status-cas), then
push, and a push rejected as behind retries up to 3 times. Once the CAS is
committed on main, a lost push leaves the claim in the local graph. The next pull
then meets the winner's claim on the same row: a both-edited conflict, which ADR
0445 (mugicrew-sync-runs-its-own-commit-pull-and-push…) §4 makes a sync hold. A
plain unclaim does not help, because it stamps `updated_at` again. Measured: with
the claim left on main, the retry's own pull is held, and so is every later sync.

A CAS that fails after a pull writes nothing, so it leaves no trace. A bd claim
writes one row of `issues` (status, assignee, started_at, updated_at, row_lock)
as one Dolt commit of its own.

## Decision

1. **The claim is bd's own CAS on main,** as ADR 0052 has it.
2. **A loss puts the claimed row back as it was before the claim.** Before the
   CAS the claim records main's commit. When its push is rejected as behind, it
   sets every column of that bead's `issues` row to its value `AS OF` that
   commit. The row then equals the merge base, so the next pull takes the other
   side's row with no conflict. The retry's pull, or the next sync's commit `-A`,
   commits it. This runs before every retry as well as after the last one.
3. **A row another session edited mid-claim gets only the claim's columns back.**
   If any column other than status, assignee, started_at, updated_at and
   row_lock differs from its pre-claim value, only status, assignee and
   started_at are put back. The other session's edit stays, and meets the
   both-edited hold of ADR 0445 §4 as any such edit would. It is never dropped
   silently.
4. **bd's CAS fails in two ways, and both are a lost CAS:** exit 13 (the status
   moved), and exit 1 with "cannot reassign … held by" (another actor holds the
   bead, which after a pull is the other Device's claim).

## Considered Options

- **(b) Hard-reset main to the pre-claim commit.** Rejected. A bead another session
  created between the claim and the loss was gone, and never reached the other
  Device. The relay's store and clone also still hold the discarded commit, so
  the server's next non-forced push of main is refused as behind until the store
  is force-pushed.
- **(c) `DOLT_REVERT` the claim's commit.** Rejected. bd's commit sweeps other
  sessions' uncommitted rows in with the claim, so the revert undoes them. Beside
  4 writers at about 95 writes a minute, 6 of 10 claims ended held, and 24 of 33
  writer beads never reached the other Device. `DOLT_REVERT` also refuses
  outright on a dirty working set.
- **(a) CAS on a side branch cut from merged main, which is pushed to the remote's
  main; main takes it only on a win.** Clean in every loss, and main never
  shows a lost claim. Rejected for two reasons. If another session on this
  Device edits the bead between the cut and the take, the remote holds this
  Device's claim but main cannot merge it, so this Device is held by its own
  win. And bd cannot write to a branch, so mugicrew would have to re-implement
  bd's claim write in SQL.

## Consequences

- For the few seconds a losing claim takes, other readers on this Device (the
  Graph, a preview) see the bead as claimed by this Device.
- Measured, with every later sync clean on both Devices in each case: a race on
  the same bead, a race with another session writing during the loss, a loss
  behind 3 times (no ghost claim surfaces later), a win, and a win with the
  bead edited mid-claim. 10 claims beside 4 writer sessions at 93 writes a
  minute (5 won, 5 lost races) were all clean, and all 66 writer beads reached
  the other Device with their notes.
- Wall time through the relay on localhost: an uncontended win takes 1.7 to
  2.0 s (inbound leg about 0.7 s, merge 0.2 s, CAS 0.25 s, push 0.5 s). A win
  beside writers takes a median of 4.0 s, worst 4.7 s. A lost race takes about
  5 s, and a loss behind 3 times 11 to 13 s. All fit the 15 s AFK tick and a
  HITL launch's 60 s wait. A real network link adds to each leg, and that was
  not measured.
- The claim's own commit is bd's, so a claim's commit can carry other sessions'
  rows (seen as harm only under revert). Putting back one row, not reverting a
  commit, is what keeps those rows safe.
