# Two launchers racing for one bead: who wins, what the loser reports and leaves

Status: Research (input to the Spec of the Chart "A CLI verb launches, reattaches to or resumes a bead's HITL session on mugicrew's tmux server, with or without attaching, with a clean environment for the crew session", mc-gufqi.2)
Date: 2026-11-29
Bead: mc-gufqi.2.4

## Purpose

`mugicrew session launch` adds a second process that can launch a bead while a
TUI, or another call of the verb, does. This doc reads the launch path and races
its three guards (bd's claim, git's one-checkout-per-branch, tmux's
duplicate-name refusal) to say, per case, which launcher wins, what the loser
reports and what it leaves behind, and where a case is not safe, the smallest
guard that closes it.

Paths are relative to `apps/mugicrew/`. Experiments ran in a scratch repo and
Bead Graph (`BEADS_DIR` pointed at the scratch `.beads`, `bd config get
issue_prefix` = `rc`) and a scratch tmux socket, with `tmux 3.7c`,
`bd version 1.3.0 (dev)`, `git version 2.55.0`. They race the three primitives
with the argv shapes the code uses; `session.Start` itself was not run twice
(see Open questions).

## 1. The launch sequence and its guards, in order

A fresh launch, in the TUI (`tui/actions.go:171-221`) and in `mugicrew checkup`
(`checkup_verb.go:172-203`), runs:

1. Gates and the session read, on the caller's own snapshot: `launchAs` reads
   `m.sessions[b.ID]` (`tui/actions.go:109`); `launchCheckup` reads
   `session.Sessions()` once (`checkup_verb.go:144-149`).
2. The claim, unless the kind launches without one: `claim := b.Kind !=
   KindSurgery && !resume`, where `resume` is an `in_progress` Errand,
   Discussion or Checkup (`tui/actions.go:196-209`; `checkup_verb.go:186-195`).
3. `session.Start` (`session/tmux.go:531-573`), in this order:
   - write the env and argv handoff files (`:540-548`);
   - `placeTree` (`:549-553`): a worktree for a Worktree or Detached route, the
     repo root otherwise (`session/session.go:42-54`);
   - `DropDrafts(b)` (`:557-561`), which deletes every Draft whose creator is
     the bead and clears its raise-merges metadata (`session/tmux.go:665-674`,
     `bd/draft.go:151-157`);
   - one tmux command: preamble, `new-session -d -s <name>`, the `@` tags, the
     unmark (`:567`, `launchArgs` `:349-352`).
4. On a `Start` error, the caller releases the claim it took itself:
   `if err != nil && claim { hitlUnclaim }` (`tui/actions.go:211-214`;
   `checkup_verb.go:196-200`).

Every `Start` failure path removes the caller's own handoff files and runs its
own placement teardown (`session/tmux.go:546, 551, 558-559, 568-569`). The
winner's files are removed by its pane's hitl-run when it applies them
(`session/hitlrun.go:549-554, 580`).

Which guard a kind meets first follows from its route (`route/route.go:78-137`):

| Kind at launch | Claims | Placement | First cross-process guard |
|---|---|---|---|
| Open HITL leaf or Initiative head (Signal, Survey, Grilling, Prototype, Spec, …) | yes | any | bd claim CAS |
| Surgery | no | Worktree, `effort/<id>` (`route.go:104-113`) | git checkout refusal, then tmux |
| `in_progress` Errand, Discussion, Checkup | no | RepoRoot (`route.go:133-136`) | tmux only |
| Resume of an exited session | no | the kept tree | tmux `respawn-pane` without `-k` |

## 2. The three guards under a race (pinned output)

### 2.1 bd claim

`bd.Claim` is `bd update <id> --if-status open --status in_progress --assignee
<actor>` (`bd/core.go:391-394`, `bd/succession.go:1443`). Two at once, same
actor, three rounds; each round exactly one won:

```
Error updating rc-cal: status mismatch: rc-cal has status "in_progress", expected "open"
A exit 13
✓ Updated issue: rc-cal — claim race 1
B exit 0
```

Different actors: the loser exits 1 with `cannot reassign rc-jbp: held by
"me@box" (in_progress); …`. `classifyClaim` maps the two to `ErrClaimedSince`
and `*HeldError` (`bd/succession.go:1464-1476`).

`bd.Unclaim` is `bd unclaim <id> --if-assignee <this actor>`
(`bd/core.go:396-399`, `bd/succession.go:1560`). The guard is the actor, and two
launchers on one host share it, so it cannot tell one launcher's claim from
another's: `bd unclaim rc-jbp --if-assignee me@box` on the other process's claim
printed `✓ Unclaimed rc-jbp`, exit 0, status back to `open`.

### 2.2 tmux

Two concurrent `start-server ; … ; new-session -d -s rc_1 … ; set-option -t
=rc_1: @session sess-<X> ; set-option … @worktree /wt-<X> ; set-option -u …`:

```
A exit 0
duplicate session: rc_1
B exit 1
rc_1 @session=sess-A @worktree=/wt-A dead=0
```

A third, late launch gave the same refusal and left the tags at `sess-A`,
`/wt-A`. So the loser's chain stops at `new-session` and never writes the
winner's `@` tags, as the comment at `session/tmux.go:563-566` assumes.

`respawn-pane` without `-k` (`respawnArgs`, `session/tmux.go:580-583`) on a live
pane: `respawn pane failed: pane rc_1:0.0 still active`, exit 1, and the chained
`set-option` did not run. Two concurrent respawns of one dead pane: one exit 0,
the other the same refusal; the pane ran the winner's command and carried only
the winner's chained option (`@who=B`).

### 2.3 git

A sequential second checkout of a checked-out branch is exit 128 (`fatal:
'effort/s' is already used by worktree at '…/ws1'`), which `git.Busy` reads as
busy when the holder is listed (`git/git.go:521-528`).

Two concurrent `git worktree add -b effort/c<i> <path> chart/x` (the fresh cut,
`git/git.go:360`), five rounds: one exit 0, the other

```
fatal: a branch named 'effort/c1' already exists
B exit 255
```

Exit 255 is not 128, so `Busy` is false and the caller shows git's own error.
The loser's directory was not left behind in any round.

Two concurrent `git worktree add <path> effort/e<i>` on an existing branch (the
reuse path, `git/git.go:352-354`), 30 rounds: 26 rounds `0/128`, and **4 rounds
both exit 0**, two worktrees listed on the one branch:

```
0/0 worktree /tmp/race-P35bYd/xa9
worktree /tmp/race-P35bYd/xb9
both succeeded: 4 of 30
```

git's one-checkout-per-branch check is not atomic across processes. The "IS the
contention interlock" comment at `git/git.go:496-502` holds only for a second
checkout that starts after the first is recorded.

## 3. Fresh launch of a claiming kind: safe as is

- **Winner:** whichever `bd update --if-status open` lands first (§2.1).
- **Loser reports:** the TUI shows `<id> was claimed since the last refresh —
  not launched` (same actor) or `<id> is claimed by <holder> — not launched`,
  marked refused with a reload (`tui/actions.go:199-208`). `startCheckup` maps
  only `HeldError`; a same-actor loss surfaces as `claim: …status mismatch…`
  (`checkup_verb.go:188-194`).
- **Loser leaves:** nothing. It returns before `Start`, so it wrote no handoff
  file, cut no tree and deleted no Draft; it releases no claim, since the
  unclaim is reached only after its own claim succeeded and its own `Start`
  failed (`tui/actions.go:211-214`).

One wrinkle, no residue: a launcher that reads the bead after the winner's claim
and before the winner's `new-session` sees `in_progress` with no session, which
`launchWhy` refuses as a possibly stranded claim (`<id>'s claim has no session
here — x recovers it if it's stranded`, `tui/graphtab.go:64-65, 74-79`). The
verb's settled "already running, exit 0" does not hold in that window; it would
report a refusal instead.

## 4. Fresh launch of a non-claiming kind: not safe

### 4.1 `in_progress` Errand, Discussion, Checkup (repo root)

Nothing stands between the loser's stale session read and its `DropDrafts`:
`placeTree` returns the repo root with a no-op teardown
(`session/session.go:52-53`), so the loser runs `DropDrafts(b)`
(`session/tmux.go:557`) and only then meets tmux's `duplicate session`.

- **Winner:** the first `new-session` (§2.2).
- **Loser reports:** `launch: tmux: exit status 1: duplicate session: <name>`
  (`runTmux`, `session/tmux.go:813-818`; `launchFailed`,
  `tui/actions_io.go:94-99`).
- **Loser leaves:** no file, tree, claim or tag. But its `DropDrafts` has
  already run against the winner's bead: any Draft the winner's session filed
  between its start and the loser's `DropDrafts` is deleted, and the bead's
  raise-merges metadata cleared (`session/tmux.go:665-674`). The same holds when
  the session the loser failed to see is an exited one whose Drafts a resume
  would publish. The window is the age of the loser's session read: a TUI's
  snapshot, or the verb's one `Sessions()` call.

### 4.2 Surgery (effort worktree)

- **Tight race, fresh branch:** the loser's `worktree add -b` exits 255 (§2.3),
  so it reports git's raw `fatal: a branch named 'effort/<id>' already exists`
  as a plain launch failure; `newTree` removes its temp parent
  (`git/git.go:467-470`) and `Start` its handoff files. Nothing left.
- **Tight race, existing branch** (a Surgery relaunched after a drop kept
  `effort/<id>`): both checkouts can succeed (§2.3). Both run `DropDrafts`; tmux
  picks the winner; the loser's teardown force-removes its own tree
  (`session/tmux.go:568-569`). Nothing left, and no Draft lost, since no session
  ran before either `DropDrafts`.
- **Loser arrives after the winner's tree is recorded but before the winner's
  session is listed:** exit 128, `Busy` true. `onBusy` then looks for a holder:
  no session carries the tree yet, and the in-flight-launch exemption reads only
  this TUI's own `m.launching` (`tui/actions.go:301-310`; ADR 0107
  (mugicrew-tui-in-flight-bead-actions…) §5), so `session.Orphan` is true
  (`session/tmux.go:780-782`) and the TUI opens "Drop orphaned worktree?". Its
  `y` runs `dropOrphan(wt)` with no fresh session read (`tui/actions.go:318-334`),
  however much later the human answers. A `y`, or the verb's settled
  `--drop-orphan` flag given up front, force-removes the winner's tree, by then
  possibly under a live session. This is the cross-process form of the misread
  ADR 0107 §5 closed inside one TUI.
- **Loser arrives after the winner's session is listed:** `HolderBead` names it
  and the status is `… branch busy — held by <id>'s session, retry`
  (`tui/actions.go:301-303`). Nothing left.

### 4.3 The smallest guard

One per-bead launch lock, taken in the shared launch path the Spec lifts out of
package `tui`, held across the whole decision: take the lock, re-read the bead
and `session.Sessions()`, decide reattach, resume or launch, claim, run `Start`
or `Resume`, release. The loser then waits (or is refused) until the winner's
session is listed, re-reads, and reattaches or reports already running; it never
reaches `DropDrafts`, never cuts a second tree, and never reads the winner's
half-built tree as an orphan. An orphan drop asked for by flag must run under
the same lock, after the same fresh session read.

This is a recommendation, not a finding. A precedent for the mechanism is the
per-effort flock (`liveness.Acquire`, `liveness/liveness.go:183-214`), but that
lock means "an AFK effort is live" to its readers (`liveness/liveness.go:256-267`),
so a launch lock needs its own file, for instance beside the socket under
`<git-common-dir>/mugicrew/` (`session/tmux.go:55-61`).

A narrower fix closes §4.1 alone: have `Start` refuse when `=<name>` already
exists before it calls `DropDrafts`. It shrinks the window to the gap between
that check and `new-session` and leaves §4.2's orphan misread open.

## 5. Resume of an exited session: safe as is

`Resume` claims nothing and cuts nothing: it writes its two handoff files and
runs `respawn-pane` without `-k` in the kept tree (`session/tmux.go:609-648`).

- **Winner:** the first `respawn-pane` (§2.2).
- **Loser reports:** `resume: tmux: exit status 1: respawn pane failed: pane
  <name>:0.0 still active` (`tui/actions.go:263-269`); `mugicrew checkup`
  returns the same error (`checkup_verb.go:156-158`).
- **Loser leaves:** nothing. It removes its own handoff files
  (`session/tmux.go:643-646`); its chained bar and unmark options do not run
  (§2.2), so the winner's pane and tags are untouched; no claim is released on
  a resume error.

For the verb's idempotence the raw tmux text is the wrong report: after a
`Resume` error it should re-read the session and, finding it alive, report
reattached or already running. The lock of §4.3 gives that for free.

## 6. Summary

| Case | Winner | Loser reports | Loser leaves | Verdict |
|---|---|---|---|---|
| Fresh, claiming kind | first claim CAS | claimed since the last refresh / claimed by holder | nothing | safe |
| Fresh, `in_progress` Errand, Discussion, Checkup | first `new-session` | `duplicate session` | nothing of its own; may have deleted the winner's Drafts and raise-merges metadata | not safe: launch lock |
| Fresh, Surgery | first checkout, else first `new-session` | git's raw error, or busy, or an orphan prompt on the winner's tree | nothing of its own; an answered orphan prompt removes the winner's tree | not safe: launch lock |
| Resume | first `respawn-pane` | `pane … still active` | nothing | safe |

No case leaves a stray handoff file, branch, claim or released claim.

## Open questions / gaps

- `session.Start` and `session.Resume` were not themselves run twice at once:
  no CLI path launches an arbitrary bead yet, and the sections above combine
  the code's order with races of each primitive. An integration test that
  starts two real launches belongs with the Spec's lock.
- How often a HITL Errand, Discussion or Checkup session files Drafts early
  enough to be hit by §4.1 was not measured; the loss is real by the code's
  order, its frequency unknown.
- The both-succeed rate of concurrent checkouts (4 of 30) is one host's, one
  git version's; no git documentation was consulted on whether a lock is
  intended there.
- A three-party interleaving stays open under the actor-keyed unclaim (§2.1):
  A claims and its `Start` fails slowly, a human recovers the claim elsewhere,
  C claims, then A's unclaim releases C's claim. It needs a human-confirmed
  recover in the window and was not reproduced.
- Whether the lock should block or refuse when held, and whether `mugicrew
  checkup` (out of scope for the shared path) takes it too, is the Spec's call.
- The TUI's orphan confirm acting on a stale read (`tui/actions.go:318-334`)
  exists today between two TUIs; whether it is fixed with this Spec or filed as
  its own Signal is undecided.
