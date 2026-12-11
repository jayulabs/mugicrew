# Refereed claims, releases, handovers and liveness under a refused sync push

Status: Research (input to the Spec of 'A copied Bead Graph refuses every outbound Dolt push to remotes it does not own', mc-5cepf)
Date: 2026-12-10
Bead: mc-5cepf.3

## Purpose

The Chart settled that a graph whose location record does not match refuses the
sync cycle's push, and that the refusal skips and reports (`sync.refused`, a doctor
row) and is not a Sync hold, so a scratch loop keeps running locally. Refereed
claims (ADR 0484 (mugicrew-a-lost-refereed-claim-puts-its-row-back…), ADR 0486
(mugicrew-a-claim-is-one-sync-cycle-won-by-its-push…)), releases and handovers
(ADR 0492 (mugicrew-another-device-s-claim-on-a-bead-with-no-branch…)) are won only
by a sync push. This doc records, per path (claim, release, handover, liveness),
what the code does today when that push fails or is skipped, and the smallest rule
that lets a refused graph keep dispatching locally without ever pushing.

All paths are relative to `apps/mugicrew/`.

## 1. Where the sync cycle actually reaches the sync remote

- Every refereed verb and every plain sync open the same cycle through
  `openGated` (`graphsync/sync.go:191-261`). Its first step reads whether a Dolt
  remote named `sync` exists (`graphsync/sync.go:200`, via `backup.RemoteByName`,
  `backup/backup.go:39-45`, a `select url from dolt_remotes`). No remote returns
  `NoRemote, ErrNoRemote` with no lock taken and no event written
  (`graphsync/sync.go:207-208`).
- Then, in order: `sync.lock` (`:215-221`), the actor check (`:230-238`), creds
  (`:239`), the relay remote (`:245`), `Seed` (`:248`), a server push into the
  relay's local store (`:252`, `pushCall` = `CALL DOLT_PUSH('sync_relay','main')`,
  `:406-408`), and the relay's `Inbound` leg (`:255`).
- Of these, only the reads touch the sync remote: `Seed` clones it
  (`backup/relay.go:227-252`), `Inbound` fetches it
  (`backup/relayapi.go:40-53`). The `:252` push goes to the relay's bare store
  under the git common dir (`backup/relayapi.go:9-27`), not to the remote.
- The **one** outbound push to the sync remote is `rl.Outbound` in `afterMerge`
  (`graphsync/sync.go:328`), which calls `pushDestination`
  (`backup/relayapi.go:57-62`, `backup/relay.go:163-173`). It runs only when
  `pushed > 0` (`graphsync/sync.go:316-331`). A repo-wide search for
  `.Outbound(` / `pushDestination(` finds only that site and the backup verb
  (`backup/sync.go:137`). The resolve path also ends in `afterMerge`
  (`graphsync/resolve.go:590`), so it shares the same push.

So "the sync push" is one call site, and every graph-sync verb reaches it through
`afterMerge`.

## 2. How a failed push is classed today

`afterMerge`'s `pushFailed` (`graphsync/sync.go:304-315`) handles every push-side
error the same way:

- With no claim in the cycle (timer, release sync, publish): `failed(...)` records
  `sync.failed` class transient with `reached_merge=true`
  (`graphsync/sync.go:355-369`, `eventlog/eventlog.go:504-505`).
- With a won CAS: `putBack` restores the row (`graphsync/claim.go:88-127`). If
  the error reads as behind (`isBehind`, `graphsync/claim.go:130-138`) and tries
  remain, the cycle re-runs (`errRetry`). Otherwise `exhausted = isBehind(err)`
  and the error is recorded as `sync.failed`.
- `refereed` (`graphsync/claim.go:157-199`) maps that error to an outcome:
  `ClaimLost` only for a lost CAS or an exhausted behind push (`:190-193`), and
  `ClaimFailed` for any other push error (`:194-195`).

The Sync hold is only `Held()` = the latest attempt that reached the merge failed
with class **conflict or skew** (`eventlog/syncstatus.go:31-36`). A transient push
failure is not a hold, but it does set the tab bar's mark to "sync failed (see
Logs)" (`eventlog/syncstatus.go:147-163`).

**Consequence:** a refused push implemented as an error at or inside `Outbound`
is not behind, so it reads as **`ClaimFailed`**, not as no remote and not as lost.
The row is put back, and every claim fails closed.

## 3. Claim (dispatch and HITL launch)

- Loop / TUI run-now: `dispatch.Claim` (`dispatch/dispatch.go:628-646`) calls
  `graphsync.Claim(BEADS_DIR, id, false)` (`:598-600`).
  - `ClaimHeld`/`ClaimFailed` releases the per-effort hold and returns
    `ErrClaimSkipped` with no claim event (`:635-637`). The doc comment says
    "nothing falls back to a local claim" (`:624-627`).
  - **Only `ClaimNoRemote` falls back to `bd.Claim`, the local CAS**
    (`:638-639`).
- HITL launch (TUI enter/b, triage, checkup): `hitlclaim.Take`
  (`hitlclaim/hitlclaim.go:44-67`).
  - `ClaimNoRemote` → `local(id)` = `bd.Claim` (`:50-51`).
  - `ClaimFailed` → a Refusal "the sync remote could not referee the claim"
    (`:66`).
  - It also refuses first under a Sync hold (`:45-47`).
- ADR 0486 §3 states the rule: "Fail closed … A graph with no sync remote keeps
  bd's local CAS, unchanged."

**Today, on a refused push:**
- If the refusal is an Outbound error, the result is `ClaimFailed` (§2). The row
  is put back, the AFK tick is skipped (and so is every later tick), and a HITL
  launch is refused. A scratch loop would never dispatch.
- If the refusal is answered as `NoRemote` from `openGated`, dispatch and launch
  take the local `bd.Claim` and the loop runs. That is the only existing outcome
  that falls back to a local claim.

## 4. Release (refereed release of another Device's claim, and the release sync)

There are two kinds of release.

**Refereed release (ADR 0492).** `graphsync.ReleaseWith`
(`graphsync/release.go:73-106`) runs the same `refereed` cycle with a guard and
`bd.UnclaimFrom` as its CAS (`:76-96`), mapped by `verbOutcome`
(`graphsync/verbguard.go:61-73`).
- `ReleaseNoRemote` means "no release is offered" (`graphsync/release.go:19`).
- Callers:
  - The loop's `releaseStranded` (`loop/loop.go:1102-1126`) is gated on
    `bd.SyncRemote()` and `!syncHeld()` (`:1109`), and acts only on
    `ReleaseWon` (`:1122-1125`). Any other outcome writes nothing and the next
    tick retries.
  - `chopper.releaseClaim` logs `claim.release_failed` for Lost/Failed
    (`chopper/release.go:74-75`).
  - `AssessRelease` offers x/recover only when `bd.SyncRemote()` is true
    (`chopper/release.go:123-126`).
  - `ReleaseAssessed` maps NoRemote to the Refused line "no sync remote; nothing
    releases it" (`chopper/release.go:181-182`).
- `bd.SyncRemote` is `probeSyncRemote` (`main.go:104`, `main.go:428-438`): the
  same `dolt_remotes` read, cached for a minute. A refused graph still has its
  `sync` remote, so `bd.SyncRemote()` stays **true**. Releases stay offered and
  attempted, and they fail at the push (`ReleaseFailed`, logged as
  `claim.release_failed`). If `refereed` answered NoRemote instead, the
  outcome would be NoRemote. The loop then does nothing, and x/recover say "no
  sync remote; nothing releases it".

**Release sync (ADR 0486 §6).** `bd.AfterRelease` runs `graphsync.AutoRelease`
after `bd.Close`/`bd.Unclaim` (`main.go:103`, `graphsync/sync.go:734-764`).
- The local write has already happened, the cycle's outcome is dropped (`:753`),
  and a NoRemote end writes no event (`:207-208`).
- A refused push here only loses propagation, which a refused graph wants. With
  an Outbound-error refusal, each close/unclaim records one `sync.failed`
  transient, which is noise but harmless.

## 5. Handover

`graphsync.Handover` (`graphsync/handover.go:45-68`) shares `refereed` and the
post-merge guard (`graphsync/verbguard.go:26-45`). Its CAS is `bd.HandOver` plus a
`started_at` reset (`graphsync/handover.go:32-36`, `:47-61`).

`HandoverRefusal` words each outcome (`graphsync/handover.go:73-85`):
- NoRemote → "is claimed by X — there is no sync remote to hand it over through".
- Failed → "the sync remote could not referee the handover".

Callers: `chopper.HandoverClaim` (`chopper/handover.go:15-24`), the checkup CLI
(`checkup_verb.go:241-259`, which checks the hold first at `:251-253`) and the
TUI (`tui/actions.go:310-325`). None of them fall back to a local reassign on
any outcome. A refused push today ends `HandoverFailed`, with the row put back
by `pushFailed`. If answered as NoRemote, the result is the no-sync-remote
refusal. Either way nothing is taken locally.

## 6. Liveness record publish

- ADR 0486 §7-8: every sync cycle upserts this Device's `mugicrew_liveness` row
  in its pre-pull commit, so the row rides that cycle's push.
- In code, `livenessSQL` (`graphsync/sync.go:450-474`) is prefixed to the merge
  batch (`mergeRemote`, `:152`, `:519-527`). It reaches the remote only through
  the same `Outbound` (`:328`).
- There is no separate liveness publish. The loop's `runSyncs`
  (`loop/loop.go:241-280`), the timer, the hitl-run/publish `Auto` calls
  (`main.go:93-95`, `session/hitlrun.go:60`) and the release sync are all
  ordinary cycles.

**Today, on a refused push:**
- If the refusal is an Outbound error, the row is written and committed locally
  every cycle, and never leaves the Device. Each cycle records `sync.failed`
  transient with `reached_merge=true`, so the mark reads "sync failed".
- If answered as NoRemote at `openGated`, no cycle runs. The local row is not
  refreshed, and no event is written.
- Nothing on the refused graph needs its own row fresh. Peer readings are of
  *other* Devices' rows (`graphsync/verbguard.go:39-41`), and those rows are
  frozen in the copy, so they age into "no session". That is one more reason the
  refused graph must not release or hand over locally (§4, §5).

## 7. Smallest rule

What the code supports with the fewest moving parts: **answer the refusal in
`openGated` right after the remote read, before the lock, as a distinct outcome
that every refereed verb maps to its NoRemote arm.**

- **Where.** At `graphsync/sync.go:207-208`, beside `!ok`: when the location
  record does not match, return a new `Refused` outcome (no lock, no creds, no
  relay, no `Inbound`). Doing it there means no relay leg runs and no
  `sync.failed` is written, so neither the hold (`eventlog/syncstatus.go:31-36`)
  nor the "sync failed" mark moves.
- **Claim.** `refereed` maps `Refused` to `ClaimNoRemote`
  (`graphsync/claim.go:164-172`). `dispatch.Claim` (`dispatch/dispatch.go:638-639`)
  and `hitlclaim.Take` (`hitlclaim/hitlclaim.go:50-51`) then take the local
  `bd.Claim` unchanged, and the loop keeps dispatching locally. No caller
  change is needed. Mapping it to `ClaimFailed` would stall dispatch (§3).
- **Release / handover.** The same mapping yields `ReleaseNoRemote` /
  `HandoverNoRemote`. These are never a local fallback, which is correct for a
  copy whose peer records are frozen.
  - To keep the surfaces honest, the gates that read `bd.SyncRemote()`
    (`loop/loop.go:1109`, `chopper/release.go:124`, `bd/branchdevice.go:12-15`
    for Device-branch refusals) should treat a refused graph as having no sync
    remote, i.e. `probeSyncRemote` (`main.go:428-438`) answers false when the
    record mismatches.
  - Otherwise x/recover offer a release that then says "no sync remote"
    (`chopper/release.go:181-182`).
- **Release sync and timer.** `Sync`/`AutoRelease` return `Refused` without
  `sync.done`/`sync.failed`. They write `sync.refused` (the settled event) and
  no stamp (`writeStamp` runs only on Synced, `graphsync/sync.go:332-333`).
- **Liveness.** No cycle runs, so no row is published, and nothing on the
  refused graph needs one (§6).
- **Event volume.** Held and NoRemote write no event today
  (`graphsync/claim.go:147-149`). If `sync.refused` is written by every refused
  claim/release cycle as well as the timer, a busy scratch loop writes one per
  claim. Recording it only from the timer/CLI triggers, as `openGated` already
  does for a failed remote read (`graphsync/sync.go:201-206`), keeps it to one
  per interval.

## Open questions / gaps

- Whether a refused graph should still *pull* (run `Inbound` and the merge without
  the push). The settled decision refuses pushes only. Refusing at `openGated`
  also stops the pull. A pull-only cycle would need `afterMerge` to skip
  `Outbound` with `pushed > 0`, a new path no code has today.
- Which triggers record `sync.refused` (every cycle vs. timer/CLI only) is a Spec
  choice. No ADR covers it.
- `bd.SyncRemote()` also gates `eventlog.CurrentSyncStatus`
  (`eventlog/syncstatus.go:227-232`). If the probe answers false on a refused
  graph, the tab bar's sync mark disappears, so the doctor row becomes the only
  standing signal. Whether that is wanted is undecided.
- A scratch copy on the same machine shares the bd actor `user@device`
  (`graphsync/sync.go:230-238` reads it from bd config). Its local claims
  therefore look like the live Device's own, which is out of this bead's scope
  but worth a note in the Spec.
