# ADR 0447: A turn that ends with background work pending is not Waiting until a grace period runs out

Status: Accepted
Date: 2026-11-29

Amends ADR 0099 (`0099-mugicrew-waiting-on-human-sensed-by-harness-hooks.md`)
§4 and §6. Builds on ADR 0111 (`0111-mugicrew-hitl-auto-exit-countdown.md`) and
ADR 0112 (`0112-mugicrew-auto-exit-duration-is-a-layered-setting.md`). Decided
in grilling.

## Context

ADR 0099 §4 sets `@waiting=turn` on every `Stop`, "even when `background_tasks`
is not empty". A session whose agent backgrounded a build and ended its turn
therefore shows as "your turn" and is listed in Actionable, though nothing is
asked of the human: the finished work starts a turn by itself. The human wants
such a session to read as a working one.

Dropping the bit whenever work is pending has an unbounded miss. An agent that
leaves a dev server running, or a session with a recurring cron, always has
pending work, so a question it ends its turn on in prose would never show. A
task that ends without waking the agent has the same effect.

## Decision

1. **Pending work holds `turn` back.** A `Stop` whose `background_tasks` or
   `session_crons` is not empty (the pair Auto-exit reads, ADR 0111 §1) does
   not set `turn`. It unsets `@waiting`, whatever its value, so a stale `ask`
   left by a manual deny goes too. A `Stop` with both empty sets `turn` as
   before.
2. **For a grace period at most.** That `Stop` also records a deadline on the
   session, in a hidden session option beside `@autofinish`. When the deadline
   passes, `hitl-run` sets `@waiting=turn`, unless the bit is `ask` at that
   moment, in which case it leaves the `ask` showing. From then on the session
   is Waiting like any other; nothing marks that a period lapsed.
3. **The clock's edges.**
   - Every `Stop` with pending work restarts it with a full period.
   - `UserPromptSubmit` (any started turn, the human's or the agent's own)
     cancels it, and so does a `Stop` with nothing pending and a `StopFailure`.
   - `PermissionRequest`, the elicitation `Notification`s, `PostToolUse` and
     `PostToolUseFailure` leave it running. The ask rules of ADR 0099 §4 are
     unchanged, so an ask raised during the period shows at once, and after it
     is answered the period still bounds the wait.
   - A spawned or respawned pane starts with no deadline, as with `@waiting`
     (ADR 0099 §6).
4. **`StopFailure` always sets `turn`**, whatever work is pending. An error is
   something the human must see, and the pending work may never wake a session
   that is rate-limited.
5. **The period is a layered `background_grace` setting, default 5m, where zero
   is off.** It has the shape, layers and unusable-value fallback of
   `auto_exit` (ADR 0112 §1–3), and is read once, when the deadline is
   recorded (ADR 0112 §4). Zero restores ADR 0099 §4: every `Stop` sets `turn`.
   It is config-only, with no Settings row.
6. **Auto-exit is unchanged.** It arms only on a `Stop` with both lists empty,
   which still sets `turn`, so its firing check (ADR 0111 §4) holds.

## Considered Options

- **No bound, and tell agents to raise a question through the question tool
  when they leave work running:** rejected. It rests on every agent following
  a prompt rule, and a task that ends silently is still never seen.
- **Tell tasks apart by kind** (a subagent holds the bit back, a shell does
  not): rejected. A long test run is a shell too, and the rule would depend on
  payload detail the sensor does not otherwise read.
- **Read the last message for a question:** rejected as fragile.
- **One period per human reply** (later `Stop`s do not extend it): rejected.
  Each wake is real progress, and Auto-exit re-arms the same way.
- **Tool runs after `Stop` extend the period:** rejected. A long subagent would
  stay hidden with no bound.
- **An ask cancels the period:** rejected, for the same reason.
- **The TUI compares the deadline at render:** rejected. Every other reader of
  the bit would repeat the comparison, and `turn` would mean two things.
- **A distinct visible state for "waiting on background work":** out of scope.
  The human ruled the session reads as a working one.

## Consequences

- A session doing real background work for longer than the period shows as
  "your turn" early. This is the behaviour before this ADR, now delayed.
- A recurring cron whose interval is shorter than the period keeps the session
  from ever showing as "your turn". Accepted: such a session works by itself
  on purpose, and an ask still shows.
- A question asked in prose beside a long-lived task shows up to one period
  late.
