# ADR 0492: Another Device's claim on a bead with no branch is released or handed over only on a fresh "no session" reading

Status: Accepted
Date: 2026-12-10

Chart "Releasing another Device's claim on a bead with no branch after its holder reads no session for a set time" (Checkpoint mc-wuaek.30), Spec mc-wuaek.26 (D1-D8). Amends ADR 0240
(a-claim-held-elsewhere-refuses-launch…) §4, ADR 0485
(a-claim-s-liveness-on-another-device-is-read-from-its-holder-s-record…) §2 (and
narrows its §4 "releasing another actor's claim stays the human's call") and ADR
0391 (an-afk-claim-no-live-host-reads-is-an-orphan…). Cites ADR 0440
(every-hitl-launch-holds-a-per-bead-launch-lock…) and ADR 0486
(a-claim-is-one-sync-cycle-won-by-its-push…); the put-back of a lost write is ADR
0484.

## Context

With two Devices sharing one Bead Graph, ADR 0485 gives each claim a reading:
*live on*, *no session on* or *liveness unknown*. Nothing acted on it. The kinds
the Device stamp exempts (Signal, Initiative, Errand, Latch, Discussion,
Checkup) have no branch, so a claim stranded on an awake Device could only be
freed by `bd unclaim <id> --force`, which is not refereed, drops no Drafts,
lifts no pauses and cannot tell a dead session from a live one. Two *no
session* readings are not dead sessions: a live CLI triage (`runInteractive`
drops the launch lock before it execs the agent) and the normal idle state of an
Errand, Discussion or Checkup.

## Decision

1. **Dead since and T.** The holder's Liveness record carries, per in_progress
   claim that does not read live locally, a *dead since* on the holder's clock:
   carried forward from its own previous row while the claim keeps reading not
   live and not before the claim's `started_at`, else this cycle's time. It is
   cleared when the claim reads live or leaves in_progress. A missing entry (an
   older binary, a first not-live cycle) reads "not yet". A claim is **due**
   when the record reads *no session* and `WrittenAt - dead since >= T`, with
   `T = peerliveness.ReleaseAfter = 15 min`. Both operands are the holder's
   clock; the reader's clock only judges freshness. T is a constant, not a knob.
2. **Release** applies to Signal, Initiative and Latch only, on a graph with a
   sync remote and a claim whose assignee is another Bead actor, and only on a
   fresh *no session* reading. *Liveness unknown* is never acted on (ADR 0485
   §3), and a bead with a branch is never offered one. It is **refereed** like a
   claim (ADR 0486): pull, re-read the bead and the holder's record, CAS on
   assignee = holder and status in_progress, push. A refused CAS, a reading that
   changed, or a push behind after its tries is *lost*: one line, the row put
   back (ADR 0484), nothing changed here. No path passes `--force`.
3. **After the win.** The releasing Device deletes the bead's Drafts, clears its
   `raise_merges` and lifts the liftable pauses, as recover does. Drafts go only
   after the push wins, the reverse of a same-Device recover (Drafts before the
   unclaim), so a lost release never destroys the holder's session state. A
   failure in this follow-up is reported, the claim stays released, and a re-run
   of recover on the now-open bead rolls it forward. Every release kind routes to
   the repo root, so there is no tree, rebase or effort flock to consult, and ADR
   0391's `--force` caution does not apply.
4. **Who triggers it.** A **Latch** is released automatically by another
   Device's loop in tick housekeeping, once due (T), skipping on a sync hold,
   a held `sync.lock` or an unreachable remote; the holder's own orphan Latch
   stays as ADR 0391 says, so only the other Device's loop repairs, on synced
   evidence. This amends ADR 0391's "the loop doesn't repair orphans". A
   **Signal or Initiative** is released only after the human's y/N, with no wait
   beyond a fresh *no session* reading, through `x` on the Graph row and
   `mugicrew recover <id>`. Before the y/N the confirmation names the reading and
   its age, `chart/<id>` on the holder Device for a Draft Chart stamped with it
   (a zero-commit branch at a mainline tip: debris, not lost work), and each
   published bead parented to one of the Drafts as "will lose its Initiative".
   **A release never refuses over a half-done bead.**
5. **Handover** applies to Errand, Discussion and Checkup, which rest claimed and
   get no release offer. Resuming one that another actor holds (TUI enter,
   `mugicrew checkup`) first asks a y/N "take over from <Device>" on a fresh
   *no session* reading, then takes the claim by a refereed write: CAS on
   assignee = holder and status in_progress, assignee set to the taker,
   `started_at` set to now, push. The bead stays in_progress and no Drafts drop;
   Start's usual leftover drop applies. Without it the session would run under
   the other actor's claim and neither record would list it. A *live* or
   *liveness unknown* reading refuses in one line.
6. **Session lock.** A CLI triage holds a per-bead **session lock**, a flock
   separate from ADR 0440's launch lock, from exec until its session exits; the
   kernel frees it on death. The liveness reader counts a held session lock as
   live, so a running triage never reads *no session*. It is separate so the
   launch lock's 60 s wait never stretches across a session's life.
7. **Refusals.** ADR 0240 §2's refusal for another actor's Signal or Initiative
   claim reading *no session* names the doors (`x` releases it from <dev>, or
   `mugicrew recover <id>`) in place of `bd unclaim --force`. On *live* and
   *liveness unknown* it keeps its wording, naming `bd unclaim <id> --force` only
   for a Device gone for good. A Latch row shows the reading and the time until
   the loop releases it.
8. **ADR 0240 §4 and ADR 0485 §4 amended.** The cross-actor guard stays: nothing
   passes `--force`. It now admits exactly these refereed, reading-gated
   releases and handovers, and nothing else.
9. **Events.** `claim.released` or `claim.release_failed` (holder, device,
   reading age, dead_for for an automatic release, by loop or human, drafts and
   lifted counts) and `claim.handed_over` or `claim.handover_failed`, each beside
   the cycle's one `sync.done` or `sync.failed` under trigger `release`; the
   automatic release also writes one TUI loop-log line. Both names are shared:
   `sync.done trigger=release` is also the after-release sync (ADR 0486) and
   `claim.released` is also the local effort unclaim. The cross-Device ones are told
   apart by their attrs: `holder` and `by` are present only on the cross-Device
   `claim.released`, and its sync cycle's `sync.done` follows it in the same run.

## Residue a release shares with a same-Device recover and relaunch

Known and not a bug: reroute carry edges that now point onto a host; Initiative
Phases lines naming a deleted Draft; Errand comments naming deleted ids;
`[deleted:<id>]` text. Published heads parented to a deleted Draft lose their
Initiative; their prior parent is not in the graph.

## The race

The holder's Liveness record rides the same push as its graph writes (ADR 0486
§8), so a holder that resumed a session wrote a record listing the claim before
any other Device can read the push that follows. A release that raced a live
holder loses its CAS or its guard. A true collision of the two writes is a
classified sync-conflict hold, not a silent overwrite.

## Considered Options

- **Auto-release for the HITL kinds.** Rejected: a present human can be asked, a
  Signal's leftovers are worth naming, and a CLI triage or idle session can
  read *no session*.
- **One rule for all six kinds.** Rejected: an Errand, Discussion or Checkup
  rests claimed, so release would strand a resumable session; they get handover.
- **Refusing a release over a half-done bead.** Rejected: a stranded triage must
  always be freeable and relaunchable; the confirmation names the leftovers.
- **Refusing release on any Signal that may be a CLI triage.** Rejected for the
  session lock, which makes the reading true.
- **A config knob for T.** Rejected: one figure to reason about.
- **The releasing Device's clock for T.** Rejected: the holder's own clock
  measures its own gap, so a skewed peer never releases early or late.
