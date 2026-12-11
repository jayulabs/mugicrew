# How refereed claims, release-triggered syncs and the sync timer share sync.lock

Status: Research (input to the Spec of the Chart "A claim refereed by the sync remote, with a synced liveness fact, so two Devices can run the loop at once", mc-wuaek.20)
Date: 2026-12-10
Bead: mc-wuaek.20.4

## Purpose

The Chart adds two new users of the sync remote: a refereed claim (pull, the
status CAS of ADR 0052 (claim-is-status-cas), push, up to 3 retries on behind,
a lost claim putting its row back as ADR 0484 (a-lost-refereed-claim-puts-its-row-back…)
has it), and a best-effort sync after every close or unclaim. Both join the
existing sync timer and the other sync triggers. The Survey settled how a claim
behaves when it finds `sync.lock` held (AFK skips to the next tick; a HITL launch
waits up to 60 s, then refuses) and that a release-triggered sync never blocks
the release. This doc answers the rest:

- whether a claim's pull and push count as a sync (for the timer, the event log,
  the sync hold and the per-Device liveness record);
- how a burst of closes collapses into fewer syncs;
- whether a claim can be starved behind release syncs or a long sync;
- what the remote then carries per day.

It recommends one lock-and-coalescing scheme (§7).

## 1. How sync.lock is taken today

- There is one lock per Device: `<git-common-dir>/mugicrew/sync.lock`, taken with
  a non-blocking exclusive flock (`graphsync/sync.go:161-168`;
  `backup/relayapi.go:66-81`). ADR 0471 (a-sync-dials-its-remote-through-a-sync-relay…)
  §5 decides it: "One lock per Device … a held lock does nothing and writes no event."
- A held lock returns `Held` with no event (`graphsync/sync.go:31,164-165`), and
  the caller drops it. No sync waits for the lock today. No sync records that it
  found the lock held, and nothing runs a sync again afterwards.
- The lock is held for the whole cycle: the relay's inbound leg, commit, fetch,
  merge, repairs, and the outbound leg. It is released by `defer s.lock.Close()`
  (`graphsync/sync.go:90`).
- The cycle has to be exclusive. Every cycle drives one relay directory, store
  and clone (`graphsync/sync.go:187`; ADR 0471 §1). It also writes one
  `sync-repair.json` marker beside the lock (`graphsync/sync.go:198-199`;
  ADR 0471 §6).
- The only other waiting flock in the code polls with a deadline: the land lock
  tries `LOCK_EX|LOCK_NB` every 50 ms until `landLockTimeout`
  (`git/git.go:218-230`). That is the model for any wait on `sync.lock`. It
  gives no FIFO order among waiters.

## 2. Who syncs today, and how often

The triggers form a closed set (`eventlog/eventlog.go:460-468`): `cli`,
`loop-start`, `loop-stop`, `timer`, `launch`, `publish`, `verb`.

| Trigger | Where | Bound |
|---|---|---|
| `loop-start`, `timer`, `loop-stop` | `loop/loop.go:199-220`. The loop runs `graphsync.Sync` directly on a `time.NewTicker(SyncInterval)`, with `SyncInterval = 5 * time.Minute` (`loop/loop.go:184-186`). | waits for the cycle |
| `timer` (TUI) | `tui/sync.go:10-12,31-50`. A 5 min timer, with `run(eventlog.SyncTimer, 0)`. | waits for the cycle |
| `launch` | `tui/sync.go:53-58`, before a HITL launch | 10 s (`tui/sync.go:16`) |
| `publish` | `session/hitlrun.go:59-61` and `main.go:84-89`, after a Drafts publish | 30 s |
| `verb` | `sync_verbs.go:59-63`, before every verb that files a bead (`filesBead`, `sync_verbs.go:28-56`, which includes `reconcile`) | 15 s (`sync_verbs.go:13`) |

`graphsync.Auto` runs the bounded triggers in a goroutine. A sync still running
at the timeout carries on, and `Drain` holds the process exit for up to 30 s
(`graphsync/sync.go:525-563`; `release_notice.go:21-30`).

**Both timers are fixed tickers, and nothing resets them.** Neither timer looks
at when the last sync ran. The comment "The sync lock deduplicates the two"
(`tui/sync.go:10-11`) holds only when the two runs overlap in time.

**Measured on the live graph.** Sync went live at 2026-12-09 20:35 (the first
`sync.*` event). Up to 2026-12-10 00:41, `events.jsonl` holds 156 `sync.done`
and 18 `sync.failed`. 17 of the failures were the Device-less actor refusal
(`graphsync/sync.go:179-180`). Analysed with `jq` and a Python pass over
`.git/mugicrew/events.jsonl`:

- **By proc and trigger:** `reconcile`/`verb` 53, `tui`/`timer` 38,
  `loop`/`timer` 26, `hitl-run`/`publish` 16, `tui`/`launch` 12, `signal`/`verb` 6,
  `loop`/`loop-start` 2, `sync`/`cli` 2, `loop`/`loop-stop` 1.
- **Duration** (`duration_ms`): min 2.1 s, p50 6.2 s, p90 10.0 s, max 21.1 s.
  - Timer: p50 6.1 s, max 14.5 s.
  - Verb: p50 6.3 s, max 21.1 s.
  - Launch: p50 3.5 s, max 12.0 s.

  These are about three times the 1.7–2.0 s of ADR 0484's localhost prototype.
  ADR 0484 (Consequences) notes that "A real network link adds to each leg, and
  that was not measured". This is that link.
- **No two cycles overlapped.** Each interval [end − duration, end] was compared
  with the next: 0 overlaps. The lock works.
- **The loop and TUI timers do not deduplicate.** The gap from each loop timer
  sync to the nearest TUI timer sync was min 16 s, median 140 s. While both
  processes are open, a Device makes two timer syncs per 5 minutes.
- **Lock duty cycle** (the share of each hour spent inside a cycle): 9.2 % and
  13.0 % in the two busiest hours (55 and 71 syncs). The busiest windows held
  5 syncs in 60 s and 12 in 300 s.
- **Push volume:** 463 commits pushed over 156 cycles, with 114 cycles pushing
  at least one. 2 commits pulled. Only this Device syncs so far.

## 3. Does a claim's pull/push count as a sync?

It has to be a sync cycle run under `sync.lock`. It cannot be a separate
pull-and-push beside one. Three facts make this so:

1. **It needs the same relay.** The pull goes through the relay's inbound leg
   and the push through its outbound leg (ADR 0471 §2–3;
   `graphsync/sync.go:187-197,244-249`). There is one relay per clone (ADR 0471
   §1), so two cycles at once would race on its clone and store. ADR 0484's
   measurements also ran "relays as ADR 0471" (ADR 0484, header).
2. **Its pull owes the repairs.** Any merge that moved `main`, a fast-forward
   included, must re-add the foreign keys the merge dropped and run
   `bd recompute-blocked`. Until both are done, the push is withheld (ADR 0471 §6;
   `graphsync/sync.go:216-231`). A claim that pulled without them would leave the
   graph in the broken state the repair exists to prevent.
3. **Its outcome is a sync outcome.**
   - A clean pull lifts a sync hold "from any trigger" (ADR 0446
     (a-sync-hold-stops-dispatch-only…) §3).
   - A conflicted pull is the hold (ADR 0445 (mugicrew-sync-runs-its-own-commit-pull-and-push…) §4).
   - A push rejected as behind is the transient failure of ADR 0445 §5.

   Recording these as anything other than `sync.done` or `sync.failed` would
   hide them from the hold and the tab bar, both of which key on the latest
   `sync.*` event (ADR 0446 §1, §7).

So a refereed claim is `graphsync`'s cycle with the CAS between merge and push,
under a new trigger (say `claim`). It does the following:

- writes one `sync.done` or `sync.failed`;
- upserts the per-Device liveness record in its pre-pull commit, as
  `apps/mugicrew/docs/research/per-device-liveness-record-store-in-the-bead-graph.md`
  §5 places that write (`graphsync/sync.go:333`). A claim changes the Device's
  claim set, so this is the write the record most needs;
- counts as "a sync ran" for the timer rule of §7.

ADR 0484 §2 ("The retry's pull, or the next sync's commit `-A`, commits it")
already assumes the retry is the same cycle. It runs all retries inside one lock
hold, so no other cycle can interleave between a lost push and its put-back.

**Resetting the timer.** Each timer is a process-local `time.Ticker`
(`loop/loop.go:207-209`; `tui/sync.go:31-33`). A claim made in a `mugicrew run`
or a TUI launch cannot reset the loop's ticker. A shared on-disk stamp (§7) gets
the same effect without cross-process timer state.

## 4. Does a burst of closes collapse?

**Close and release volume.** From the live graph:

- `bd sql "select date(closed_at), count(*) from issues where closed_at > now() - interval 14 day group by …"`
  gave up to 413 closes a day (2026-11-29) and 165 on 2026-12-10 (UTC).
- Over the last 7 days there were 414 closes (`closed_at`).
- `events.jsonl` (same window) has 478 `claim.taken` and 117 `claim.released`.
  The unclaims come from `dispatch/dispatch.go:424,456`, `run_verb.go:117`,
  `tui/actions_io.go:351` and `main.go:792`.

**Bursts are rare and short.** The 414 close times were clustered by the gap
between consecutive closes:

| Gap that joins two closes | Clusters | Clusters of more than one | Largest |
|---|---|---|---|
| ≤ 5 s | 397 | 17 | 2 |
| ≤ 15 s | 362 | 47 | 4 |
| ≤ 30 s | 309 | 83 | 6 |
| ≤ 60 s | 231 | 88 | 10 |

The busiest hour had 49 closes, and the busiest 5-minute window had 9. A
Checkpoint landing does not close its members in one instant on this graph: no
5-second cluster is larger than 2.

**What each scheme does.** I replayed the 7-day timeline of claims, releases
(closes plus unclaims) and one 5-minute timer over the 39 active hours. Each
cycle took the measured p50 of 6.2 s.

| Scheme | Claim syncs | Release syncs | Timer syncs | Total | Per active day (5) |
|---|---|---|---|---|---|
| One sync per release; timer as today | 478 | 531 | 448 | 1457 | 291 |
| Start-after coalescing (below); timer as today | 478 | 515 | 449 | 1442 | 288 |
| Start-after, and the timer skips if a cycle ran in the last 150 s | 478 | 515 | 279 | 1272 | 254 |
| The same, with a 15 s release debounce | 478 | 383 | 278 | 1139 | 228 |
| The same, with a 30 s release debounce | 478 | 311 | 277 | 1066 | 213 |

How the rules work:

- **Start-after coalescing.** A release notes its time T after its bd write has
  returned. It waits for the lock, then skips if a cycle that started at or after
  T has already ended `Synced`. That cycle's `commit -A` and push carried the
  release.
- **Release debounce.** The release waits D seconds before trying the lock.

Findings:

- Start-after coalescing removes only 16 of 531 release syncs, because releases
  rarely arrive while a cycle is running.
- The timer rule saves the most: 170 of 449 timer syncs. Today's two timers
  together run twice the modelled count (§2), so the saving there is larger.
- A debounce trims release syncs by a further 26 % (15 s) or 40 % (30 s), mostly
  because a claim or another release then covers them. The cost is that the
  release reaches the other Device up to D seconds later.

(Model limits: one timer, not today's loop-plus-TUI pair, and only in active
hours. The `verb`, `publish` and `launch` syncs of §2 are left out.)

## 5. Can a claim be starved?

- **AFK (skip when held, per the Survey).** The loop ticks every 15 s
  (`loop/loop.go:57`, `DefaultInterval`). On the live window, 72 of 962 15-second
  ticks (7.5 %) fell inside a cycle, and at most 3 in a row did (45 s).
  - In the busiest hour of claims plus releases (86, on 2026-12-04 20:00),
    adding one cycle each to the 71 measured syncs of the busiest sync hour gives
    about 157 × 6.2 s ≈ 27 % duty.
  - At 27 % duty, a tick misses with probability about 0.27, and 3 misses in a
    row with about 2 % (assuming independent ticks).
  - So there is delay, not starvation: no unbounded queue builds, because a held
    lock makes the AFK claim skip, and a skipped claim adds no load.
- **HITL (polls up to 60 s, per the Survey and ADR 0440
  (every-hitl-launch-holds-a-per-bead-launch-lock…) §4).** Lock waiters poll and
  get no FIFO order (§1), so a HITL claim can lose the lock to a release waiter.
  Under start-after coalescing, though, only the first release waiter after a
  cycle actually runs. Every later one sees the stamp and skips within
  milliseconds. The timer under the skip rule (§7) never waits.
  - The worst case is therefore one cycle in flight plus one trailing release
    cycle: 21.1 s + 21.1 s ≈ 42 s at the measured maximum (§2). That is under the
    60 s budget.
  - A claim lost and retried 3 times runs 11–13 s on localhost (ADR 0484,
    Consequences), about 3× that over the live link by §2's ratio. That is the
    claim's own time, not lock wait. Whether the 60 s budget covers the lock wait
    alone or the claim as well is the Spec's to fix.
- **What would starve claims:** release syncs that each ran a full cycle
  regardless of coverage, and that blocked without bound. The per-release naive
  scheme with unbounded waits is the one to rule out.

## 6. Remote load per day

- **One commit per cycle from the liveness write.** Today the pre-pull commit is
  `--skip-empty` (`graphsync/sync.go:333`), so most cycles make no commit of
  their own. The liveness record changes on every cycle, so every cycle commits
  once (liveness research §6). The remote's commits per day from that record are
  therefore its cycles per day.
- **Idle Device:** the timer alone.
  - Today: 288/day with one timer, up to 576 with the loop and TUI both open (§2).
  - Under the §7 timer rule: at most 288, since the two timers deduplicate
    through the stamp.
- **Active day (§4 replay):**
  - 291 cycles with naive release syncs, 254 under the recommended scheme
    (≈ 213 with a 30 s debounce).
  - On top of that come the `verb`/`publish`/`launch` syncs: 87 in the measured
    4 h, 53 of them `reconcile`.
  - Claims are the largest single term: 478 in 7 days, about 96 per active day.
    Refereeing makes each one a cycle.
- **Against the liveness research's figure:**
  - The 288 commits/day heartbeat stays the ceiling for an idle Device only if
    the timer deduplicates. Without the stamp it is 576.
  - On an active day, claims and releases displace timer cycles rather than add
    to them under the skip rule, so the total stays near 254, not 288 + 254.
  - ADR 0482's working estimate of about 600 commits a day (cited in the
    liveness research §6) is bd's own commits, which travel regardless. The
    463 commits pushed in 4 h (§2) were almost all those.

## 7. Recommendation

**One lock, one stamp, three rules.**

1. **Every use of the remote is a `graphsync` cycle under `sync.lock`.** This
   covers timer, verb, publish, launch, release (new trigger `release`) and
   claim (new trigger `claim`, with the CAS between merge and push and the
   retries of ADR 0484 inside one lock hold). Each cycle:
   - writes the liveness record in its pre-pull commit;
   - records one `sync.done` or `sync.failed`;
   - can set or lift the sync hold.
2. **A stamp beside the lock.** On every cycle that ends `Synced`, write the time
   the cycle started (before its pre-pull commit) to a file next to `sync.lock`,
   under the lock. The stamp is the single answer to "has a sync since T carried
   my writes".
3. **Claim:** never consults the stamp, because it needs its own pull, CAS and
   push.
   - AFK uses today's `FlockNB` and skips the tick when the lock is held (Survey).
   - HITL polls the lock every 50 ms, as the land lock does (`git/git.go:218-230`),
     for up to 60 s (Survey; ADR 0440 §4).
4. **Release:** after bd's close or unclaim returns, note T, then run it as
   `Auto` does: bounded, best-effort, never failing the release (Survey).
   - Poll the lock under that bound.
   - Once holding it, skip if the stamp is at or after T. Otherwise run the
     cycle.
   - No debounce. A debounce saves 26–40 % of release syncs (§4), but every
     short-lived process would then stay alive D seconds longer, inside
     `exitDrain`'s 30 s (`release_notice.go:21-23`). The Spec may add one later
     without changing anything else.
5. **Timer:** keep the non-blocking lock. Also skip when the stamp is within the
   last half-interval (150 s).
   - This deduplicates the loop and TUI timers.
   - It lets claims, releases and verbs stand in for the heartbeat.
   - The liveness record's age is bounded by interval + 150 s = 7.5 min while any
     timer runs.

Why this scheme:

- A claim never waits behind more than one cycle in flight and one trailing
  release cycle (§5).
- Bursts collapse at the first waiter (§4).
- An idle Device's remote load is capped at today's single-timer 288 commits/day
  instead of 576 (§6).
- The only new state is one stamp file under a lock the cycle already holds.

**Rejected:**

- **A pending flag that the lock holder drains with a trailing cycle.** The
  holder may be a short-lived verb or `hitl-run`, and the trailing cycle would
  extend its life beyond its own work.
- **Priority for claims (a claim-intent file that other cycles yield to).** It
  is not needed under the 42 s worst case (§5), and it adds a second protocol
  on the lock.
- **Resetting the in-process tickers.** No other process can reach them (§3).

## Open questions / gaps

- **The release seam is wide.** `bd.Close` (`bd/succession.go:1246`) and
  `bd.Unclaim` (`bd/succession.go:1616`) are the narrow points. Crewmate
  sessions also run raw `bd close`, which mugicrew never sees. Those releases
  reach the remote only through the `publish` sync at session exit
  (`session/hitlrun.go:59-61`) or the timer. Whether that is enough is the
  Spec's call.
- **The `launch` sync** (`tui/sync.go:53-58`) duplicates the refereed claim's
  pull on a claiming launch. Reattach and resume take no claim. Whether to keep
  it for them only was not examined.
- **The `verb` syncs** (53 of 156 came from `reconcile`) could also skip on a
  fresh stamp. Whether a sync seconds old is fresh enough for the next free
  child id (`sync_verbs.go:24-27`) was not examined.
- **Not measured:**
  - a claim cycle over the live link (the live figures are plain syncs);
  - the lock duty with two Devices' syncs, where pulls also merge;
  - the replay's fixed 6.2 s cycle time against the real duration spread.
- **The 60 s HITL budget:** whether it bounds the lock wait alone or the claim's
  own retries too (§5).
- **Liveness staleness threshold:** the stamp rule bounds the record's age by
  7.5 min only while a timer runs. Doctor's staleness warning threshold belongs
  to the Spec (Chart Notes).
