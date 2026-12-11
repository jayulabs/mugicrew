# ADR 0485: A claim's liveness on another Device is read from its holder's record, and only a fresh record that omits it reads "no session"

Status: Accepted
Date: 2026-12-10

Chart mc-wuaek.20 (a claim refereed by the sync remote, with a synced liveness
fact, so two Devices can run the loop at once). Decided with the human in the
grilling mc-wuaek.20.5. Amends ADR 0240
(a-claim-held-elsewhere-refuses-launch…) §2; its §4 is unchanged.

## Context

A Device cannot see another Device's sessions. Each Device therefore publishes a
**liveness record**: a timestamp plus the claims it holds that read live
locally. Only that Device writes the record, it is upserted in every sync
cycle's pre-pull commit, and it lives in a mugicrew-owned table
(`docs/research/per-device-liveness-record-store-in-the-bead-graph.md`). Because
the record is written *before* a refereed claim's CAS, the push that wins a
claim carries a record that predates that claim. Locally, a HITL session is live
when mugicrew's tmux server lists it, either `Alive` or `Exited` with its dead
pane kept (`session.Info.Has`). An AFK claim is live unless ADR 0391
(an-afk-claim-no-live-host-reads-is-an-orphan…) reads it as an orphan. The
sibling Signal "A claim another Device holds on a bead with no branch expires
after a set time without a session" reads this decision. The risk it names is
an idle, open HITL session that reads as dead on the other Device.

## Decision

1. **What a Device lists as live.** These are the claims of its own Bead actor
   that are:
   - a HITL claim whose session is listed on mugicrew's tmux server, `Alive` or
     `Exited` (the same test as the local `Has()`, so a detached or idle session
     and a kept dead pane both count);
   - a HITL claim whose per-bead launch lock (ADR 0440,
     every-hitl-launch-holds-a-per-bead-launch-lock…) is held, so a launch in
     flight is never reported as "no session". The Spec builds that lock if it
     is still missing;
   - an AFK claim that ADR 0391's orphan reading does not call an orphan, the
     same reading `CountInflight`, `ps` and Judge use. A repo-root orphan is
     left out. ADR 0391's `--force` caution stays in recover, not in liveness.
2. **How another Device reads a claim by the holder's Bead actor.** It reads the
   holder Device's record:
   - **live on <Device>**: the record is fresh and lists the claim;
   - **no session on <Device>**: the record is fresh, does not list the claim,
     and is newer than the claim's `started_at`. Both timestamps come from the
     holder's clock;
   - **liveness unknown**: the record is stale, or absent (for example a
     pre-upgrade binary), or older than the claim's `started_at` (the claim
     was won after the holder's last record: the claim's own cycle, a cycle
     that failed after the CAS, a skipped release sync).

   Each reading is shown with the record's age. A claim still `in_progress`
   never reads "released": a release is a status change on the bead row, and
   it syncs by itself.
3. **Only "no session" may be acted on.** An expiry, such as the sibling
   Signal's, may treat only *no session on <Device>* as a claim without a
   session. *Liveness unknown* is never read as dead. A holder Device that is
   asleep or offline lets its record go stale, so its claims read unknown and
   are not expired.
4. **ADR 0240 §2 amended.** The refusal and preview for another actor's claim
   carry the reading and its age, for example
   `<id> is claimed by <A> (no session on <device>, record 3m old) — …`.
   §4 is unchanged: `x` and `recover` never pass `--force`, and releasing another
   actor's claim stays the human's call.

## Considered Options

- **A fresh record that omits a claim reads "dead".** Rejected: the claim's own
  cycle writes the record before the CAS, so every fresh claim would read dead
  until the next cycle. The `started_at` comparison handles this case.
- **Rewrite the record after the CAS, in the claim's push commit.** Rejected: it
  adds a second write per claim, couples the CAS to the record, and still misses
  a cycle that fails after the CAS. Judging by time covers every case.
- **A stale record reads "dead" after a threshold.** Rejected: an idle Device
  with a session open would lose its claim to the other Device, and two
  sessions would work one bead.
- **Leave out `Exited` sessions, or a held launch lock.** Rejected: the record
  would say less than the holder's own TUI. A kept dead pane is the human's
  resumable work, and a launch in flight is seconds away from a session.
- **Always list repo-root AFK claims, or add an "orphan" state.** Rejected: the
  record would say more than the holder's own pool believes. ADR 0240 §4 already
  stops the other Device from releasing the claim.

(Amended by ADR 0492 (mugicrew-another-device-s-claim-on-a-bead-with-no-branch…): §2's record gains *dead since*, and §4's "releasing another actor's claim stays the human's call" is narrowed to a release or handover on a fresh *no session* reading.)
