# The seam for a HITL launch package shared by the TUI and `mugicrew session launch`

Status: Research (input to the Spec of the Chart "A CLI verb launches, reattaches to or resumes a bead's HITL session on mugicrew's tmux server, with or without attaching, with a clean environment for the crew session", mc-gufqi.2)
Date: 2026-11-29
Bead: mc-gufqi.2.3

## Purpose

The Chart settled one launch path: the launch gates and the launch proper leave
package `tui` for a package the TUI and `mugicrew session launch` both call, and
the y/n prompts stay in the TUI. This doc reads that code and its tests and
answers five things: what moves unchanged and what each gate needs from a fresh
read; the shared package's interface; the kind exceptions it carries; whether
`mugicrew checkup` is forced onto it; and where the tests' seams end up.

Paths are relative to `apps/mugicrew/`. Sections 1, 3, 4 and 6 are findings from
the code. Sections 2, 5 and 7 contain a **proposal**; each proposed item is
marked, and the facts it rests on are cited.

**Answer in short.** Package `launch` (`apps/mugicrew/launch`), with a pure gate
(`Check`), a fresh reader for the CLI (`Read`), and the launch proper (`Start`,
`Resume`), all taking their I/O as a struct of funcs. A blocked or paused bead
comes back from `Check` before anything runs; an orphaned worktree comes back
from `Start` as a typed outcome after git refuses. `mugicrew checkup`: **no**,
the lift does not force it.

## 1. What the launch path is today

### 1.1 The call chain

- `actionKey` picks launch or run-now by `g.launches(&b)` and calls `launchAs`
  (`tui/actions.go:46-72`).
- `launchAs` (`tui/actions.go:104-166`) runs, in order: the `launchWhy` refusal
  (`:105-108`); the session branch, which resumes an exited session, refuses `b`
  on an alive one and attaches on enter (`:109-132`); the blocked and pause reads
  (`:133-134`); `launchNow` at once when neither holds (`:135-137`); else the y/n
  dialog, whose `y` re-resolves the pinned bead and re-runs `launchWhy` before
  `launchNow` (`:156-165`).
- `launchNow` (`tui/actions.go:171-221`) wraps one closure in `startLaunch`. The
  closure (`:174-219`) reads nothing from the Model except `m.ctx` and `m.crew`
  captured at `:172`.
- `startLaunch` (`tui/live.go:1196-1215`) sets the in-flight mark, takes the
  attach slot and runs the closure in a `tea.Cmd`.
- `launchDone` (`tui/actions.go:229-276`) clears the mark, records `launched`,
  attaches or names the session, and hands a busy start to `onBusy`.
- `onBusy` (`tui/actions.go:291-336`) classifies the holder and opens the orphan
  dialog; its `y` runs `dropOrphan` then `launchNow` again (`:325-333`).

Other callers of `launchAs` and `launchNow` inside package `tui`:
`tui/checkup.go:66`, `tui/discussion.go:85` and `:132`, `tui/graphforms.go:439`
(a new Surgery, with a synthesized `Status: "in_progress"` bead),
`tui/ideatab.go:942` (an Initiative head), `tui/sessions.go:110`,
`tui/surgeryform.go:239`. The queue tabs reach it through `queueRowKey`
(`tui/defogtab.go:789-808`), which applies `rowEnterWhy` or `rowBgWhy` first.

### 1.2 What is already pure of the Model

These read no `Model` and no `graphData` field, only their arguments and
package-level seams:

| Code | Where | Reads |
|---|---|---|
| `launchNow`'s closure body | `tui/actions.go:174-219` | `refuseLegacy`, `launchCtx`, `launchFor`, `hitlClaim`, `hitlUnclaim`, `route.Route`, `startSession`, `contexts.Owner`, `contexts.Busy`, `afkHolder` |
| the resume closure body | `tui/actions.go:115-122` | `refuseLegacy`, `resumeCtx`, `resumeSession` |
| `launchFor` | `tui/actions_io.go:41-52` | `launchOwner`, `remnantLaunchOwner`, the crew map |
| `remnantLaunchOwner` | `tui/actions_io.go:456-472` | `bd.RemnantLanded`, `bd.Show`, `registry.RemnantOwner` |
| `launchOwner` | `tui/graphview.go:909-918` | `registry.Lookup`, the crew map |
| `launchProfiled`, `launchCtx`, `resumeCtx`, `RefuseProfile` | `tui/actions_io.go:418-452` | the ctx, `agentprofile`, `eventlog` |
| `afkHolder`, `liveAFK` | `tui/actions_io.go:104-120` | `loop.LiveAFK` over the seams `listAll` and `probeLiveness`, `route.Route` |
| `strandable`, `restsClaimed` | `tui/graphtab.go:83-91` | the bead, `isHITL` |
| `isHITL` | `tui/graph.go:23-25` | `registry.IsMode` |
| `launchFailed` | `tui/actions_io.go:94-99` | the bead's kind |

The file header of `tui/actions_io.go:3-5` states the intent: "pure of the Model,
each runs inside a tea.Cmd".

### 1.3 What reads the snapshot

`launchWhy`, `launches`, `busyWhy`, `blocked`, `heldBy`, `openBlockers`,
`pauseLine`, `inheritedPause`, `closing`, `draftWhy`, `rowEnterWhy`, `rowBgWhy`
and `leafState` are methods on `graphData` (`tui/graph.go:384-411`), the copy of
the Model's live data `gateData` builds (`tui/shell.go:151-156`).

Fields each one reads:

| Gate | Where | `graphData` fields read |
|---|---|---|
| `busyWhy` | `tui/graphtab.go:41-51` | `pending`, `launching`, `sessions` (through `closing`) |
| `launchWhy` | `tui/graphtab.go:56-70` | `busyWhy`'s, `sessions`; the bead's `Status`, `Container`, `Kind`, `Labels`, `Assignee` |
| `launches` | `tui/graphtab.go:95-97` | `sessions`; the bead's `Container`, `Kind`, `Labels` |
| `closing` | `tui/graphview.go:246-249` | `sessions` (`State`, `Closing`) |
| `blocked` | `tui/graphview.go:124-126` | the bead's `Status`; `heldBy` |
| `heldBy`, `openBlockers` | `tui/graphview.go:132-163` | `beads` and `idx`: the bead's `BlockedBy`, each blocker's status, each ancestor up `Parent` and that ancestor's blockers and kinds |
| `inheritedPause` | `tui/graphview.go:861-864` | `beads` and `ancestors`, through `bd.PausedAncestor` |
| `pauseLine` | `tui/graphview.go:846-857` | the bead's `Labels`; `inheritedPause`; lipgloss styles |
| `draftWhy`, `creatorStateOf` | `tui/graphdraft.go:74-118`, `:152-185` | `beads`, `launched`, `sessions`, `sessErr`, `live` and `orphans` (through `liveOf`), `xLabel` |
| `leafState` | `tui/defogtab.go:141-168` | `sessions`, `launching`, `launched`, `blocked`, `inheritedPause` |
| `rowEnterWhy`, `rowBgWhy` | `tui/graphview.go:1204-1250` | `leafState`, `heldBy`, `launchWhy`, `launches`, `runNowWhy` |

## 2. What each gate needs, and what a CLI supplies from a fresh read

`claimRunNow` is the precedent for replacing snapshot reads with press-time reads
in one call: it re-reads the frontier, open, in-progress and paused lists and
builds a view for the inherited-pause walk (`tui/actions_io.go:138-169`).

| Need | Snapshot source | Fresh source for a CLI | Notes |
|---|---|---|---|
| the bead | `m.beads` | `bd.ListWithAncestors(id)` (`bd/bd.go:490-494`), not `bd.Show` | A `bd.Show` bead has `Status`, `Labels`, `Kind`, `Parent`, `Assignee` and `Container` (`bd/succession.go:1122-1129`), but "its dependency rows parse with empty BlockedBy/Related/CausedBy" (`bd/bd.go:492-493`): a show row names an edge's type `dependency_type` (pinned in §8) where `parseBeads` reads `type` (`bd/succession.go:1109-1113`). List rows carry the edges; `runCheckupClose` reads its bead through `ListByID` for the same reason (`checkup_verb.go:68`, `:99`). `ListWithAncestors` returns the bead and its ancestors in list shape. |
| sessions | `m.sessions` | `session.Sessions` (`session/tmux.go:1186-1192`) | No tmux or no server is an empty table, any other failure an error (`session/tmux.go:1181-1185`). The TUI keeps a failed read as an empty table plus `sessErr` (`tui/live.go:308`); `launchCheckup` returns the error (`checkup_verb.go:144-147`). |
| closing mark | `sessions[id].Closing` | the same `session.Sessions` read | `Info.Closing` (`session/tmux.go:1145`). |
| write in flight (`pending`) | `m.pending` | none | Process-local Model state (`tui/graph.go:403`); it guards the TUI's own second press (`tui/live.go:1186-1192`). No other process can read it. |
| launch in flight (`launching`), held launch (`launched`) | `m.launching`, `m.launched` | none | Process-local (`tui/graph.go:401-402`). Across processes only `bd.Claim`'s compare-and-swap and tmux's duplicate-name refusal exist; what a race leaves is the Chart's other research bead, "What two launchers racing for one bead leave behind, per kind". |
| closed | the bead's `Status` | the bead read | |
| stranded claim | `Status`, `isHITL`, `Kind`, `Assignee` | the bead read, plus the mode stamp below | `claimLine` reads `bd.ClaimedElsewhere(b.Assignee)` (`tui/graphtab.go:74-79`, `bd/succession.go:1550`). |
| HITL or AFK | `isHITL` over stamped snapshots | `loop.StampModeSnapshots()` once, then `registry.IsMode` | The TUI stamps on every refresh (`tui/live.go:294`). `registry.ModeOf` reads two process-global atomics that are off until set (`registry/registry.go:100-122`). CLI precedents that stamp first: `ps.go:45`, `run_verb.go:60`. See §4.5. |
| own open blockers | `openBlockers` over `m.beads` | `bd.ListByID(b.BlockedBy)` (`bd/bd.go:453-458`, always `--all`), on a bead read in list shape | The blocker ids come from the list-shape read above; their statuses need this second read. A blocker missing from the read counts as closed in the TUI (`tui/graphview.go:151-153`); `ListByID` omits an id bd lacks (`bd/bd.go:450-452`), which gives the same reading. |
| a freezing ancestor's blockers | `heldBy`'s walk up `Parent` | the ancestors from `bd.ListWithAncestors`, then `bd.ListByID` on each unclosed ancestor's `BlockedBy` | The rule is `heldBy`'s: a Chart with any open blocker, or a Checkpoint with one whose kind does not admit a land-only hold (`tui/graphview.go:132-149`). The walk is pure once it has a lookup. |
| own pause | the bead's `Labels` | the bead read | `bd.PausedCauses` reads labels only (`bd/bd.go:797-813`). |
| inherited pause | `bd.PausedAncestor` with a snapshot lookup | `bd.PausedAncestor` with a lookup over the `ListWithAncestors` rows | The function takes the lookup as a parameter and reads only `Labels` and `Parent` (`bd/bd.go:828-843`); the TUI passes `g.beadByID` (`tui/graphview.go:862`). |
| Draft | `b.Draft()` and the creator's state | `b.Draft()` (`bd/succession.go:277`) | See §2.1. |

### 2.1 The Draft gap

`launchWhy` has no Draft arm (`tui/graphtab.go:56-70`). A Draft HITL leaf has
status `deferred`, so it is not closed, not `strandable` (which needs
`in_progress`, `tui/graphtab.go:84`) and not a refused container: `launchWhy`
returns "". The TUI refuses a Draft earlier, in two places outside `launchAs`:
the Graph tab's key guard (`tui/shell.go:508-513`, only when `m.focus.id == ""`
and `m.tab == tabGraph`) and `enterVerb` (`tui/graphtab.go:102-104`).

A CLI that called the lifted `launchWhy` alone would pass a Draft through to
`bd.Claim`, which moves only an open bead (`bd/succession.go:1437-1443`) and
whose refusal classifier recognizes only the held-by and the
`in_progress`-expected-`open` texts (`bd/succession.go:1464-1476`); the launch
would end as the generic `claim: …` error (`tui/actions.go:207`).

So the shared gate needs an explicit Draft refusal on `b.Draft()`. The wording
by creator state (`tui/graphdraft.go:152-185`) reads `launched`, `sessErr`,
`liveOf` and `xLabel` and names the keys `enter` and `x`; it stays in the TUI.

### 2.2 What moves unchanged, what moves reshaped, what stays

Moves unchanged (function bodies as they are, exported or kept package-private
in the new package):

- `launchFor`, `remnantLaunchOwner`, `launchOwner`.
- `launchProfiled`, `launchCtx`, `resumeCtx`, `RefuseProfile`.
- `afkHolder`, `liveAFK` (their two list and probe seams come with them, §6).
- `strandable`, `restsClaimed`, `isHITL`.
- `heldBy` and `openBlockers`' rule, as a function over a lookup instead of
  `graphData` (the same step `bd.PausedAncestor` already took).

Moves reshaped:

- `launchNow`'s closure body (`tui/actions.go:174-219`): the logic is unchanged,
  the return type is not. `launchDoneMsg` (`tui/live.go:186-197`) is a
  `tea.Msg` carrying the TUI's `bg` flag; the shared call returns its own
  outcome type with the same facts (`refused`, `reload`, `context`, `branch`,
  `err`, `afk`, `afkErr`).
- The resume closure body (`tui/actions.go:115-122`).
- `launchWhy`'s session, closed, stranded and HITL-leaf arms
  (`tui/graphtab.go:60-68`), as a gate over fresh or snapshot facts that returns
  a typed reason. The `busyWhy` arm splits: `closing` moves (a session fact),
  `pending` and `launching` stay (Model state).
- `launches` (`tui/graphtab.go:95-97`).
- `onBusy`'s holder classification (`tui/actions.go:297-313`): the AFK holder,
  the session holder (`session.HolderBead`) and the orphan test
  (`session.Orphan`). The in-flight-launch arm (`:304-310`) reads `m.launching`
  and stays in the TUI, between the shared classification and the dialog.

Stays in package `tui`:

- `launchAs`'s dialog and its re-gate on `y` (`tui/actions.go:138-165`).
- `startLaunch`, the attach slot, `launchDone`'s status lines and `attach`
  (`tui/live.go:1196-1215`, `tui/actions.go:229-285`).
- `onBusy`'s dialog and its "never stack on a dialog" rule
  (`tui/actions.go:314-335`).
- `draftWhy`, `creatorStateOf`, `leafState`, `rowEnterWhy`, `rowBgWhy`,
  `rowBgShown`, `enterVerb`, `launchPreview`, `pauseLine` (styled).
- The wording that names keys. `claimLine` ends "x recovers it if it's stranded"
  (`tui/graphtab.go:78`); `launchWhy`'s last arm reads "b is HITL-only — enter
  runs it" (`tui/graphtab.go:68`); the resume failure appends "— x drops it"
  (`tui/actions.go:266`); `launchFailed` appends "l retries"
  (`tui/actions_io.go:96`). Tests pin them (`tui/graphtab_claim_test.go:42`,
  `TestClaimLineByHolder`).

The two claim refusals name no key and ADR 0240 (mugicrew-a-claim-held-elsewhere…)
§1 fixes their text; `startCheckup` already repeats the held one
(`checkup_verb.go:191`). They can move as text.

## 3. The two awaited answers, as the code has them

### 3.1 A blocked or paused bead is known before anything runs

`launchAs` computes `blocked` and `pause` from the snapshot and either calls
`launchNow` or opens the dialog (`tui/actions.go:133-165`); no claim, profile
read or tmux call has happened yet. After `y` the TUI re-resolves the pinned
bead and re-runs `launchWhy` on the then-current snapshot, and cancels if it now
refuses (`tui/actions.go:159-162`). The session branch above it skips the
confirm entirely: "nothing new is launched" (`tui/actions.go:110-111`, citing
ADR 0038 (mugicrew-detached-session-tui-surface) §3).

The queue tabs refuse the same state outright with their own lines, naming the
first blocker or the first `paused:` label (`tui/graphview.go:1217-1228`); ADR
0165 (mugicrew-tui-v2-b-is-enters…) §2 fixes that split between queue tabs and
working tabs.

The dialog's facts are: the blockers from `heldBy` (`tui/actions.go:145`), the
case of a bead marked `blocked` with no open dependency
(`confirmBlockedPrompt`, `tui/actions.go:708-711`), and the pause line.

### 3.2 An orphaned worktree is known only after git refuses the start

ADR 0041 (mugicrew-gone-session…) §2: the orphan "is found lazily: when `l`'s
fresh launch hits busy (`git.IsBusy`) and the holder is an orphan". In the code:

1. `launchNow` claims the bead, calls `startSession`, and on error releases the
   claim (`tui/actions.go:198-214`).
2. Still inside the closure, `contexts.Busy` tests the error, and on busy
   `afkHolder` reads a fresh bead list (`tui/actions.go:215-218`).
3. `launchDone` re-tests `contexts.Busy` and calls `onBusy` with the holder's
   path (`tui/actions.go:271-273`).
4. `onBusy` reads sessions afresh and answers in this order: a live AFK effort;
   a session holding the tree; an in-flight launch on the same branch; any read
   error or a non-orphan holder as "another session"; then the orphan dialog
   (`tui/actions.go:297-318`).
5. `y` runs `dropOrphan(wt)` and, on success, `launchNow` again
   (`tui/actions.go:325-333`). ADR 0041 §4: "Only a human's y on the orphan
   confirm calls it" (repeated on `session.DropOrphan`,
   `session/tmux.go:786-795`).

So when the orphan is reported the first attempt has already claimed and
unclaimed the bead, and nothing is left running. The retry is a whole new
launch.

## 4. The kind exceptions the shared path carries

### 4.1 Surgery never claims

`claim := b.Kind != contract.KindSurgery && !resume` (`tui/actions.go:197`); the
filing already claimed it (`:193-195`). An idle `in_progress` Surgery passes the
gate because `restsClaimed` takes it out of `strandable`
(`tui/graphtab.go:83-91`). A new Surgery is launched from a synthesized bead
with `Status: "in_progress"` (`tui/graphforms.go:439`). Its failed launch has
its own line (`tui/actions_io.go:94-99`).

### 4.2 An in_progress Errand, Discussion or Checkup relaunches without a claim

`resume := (Errand || Discussion || Checkup) && b.Status == "in_progress"`
(`tui/actions.go:196`). The same three kinds, plus Surgery, are `restsClaimed`
(`tui/graphtab.go:89-91`), so `launchWhy`'s stranded arm does not refuse them.
`startCheckup` holds the Checkup-only form of the rule:
`claim := b.Status != "in_progress"` (`checkup_verb.go:186`).

### 4.3 An Initiative head

It is the one container the gate lets through: `launchWhy` refuses
`b.Container && b.Kind != contract.KindInitiative` (`tui/graphtab.go:67`) and
`launches` admits `!b.Container || b.Kind == contract.KindInitiative`
(`tui/graphtab.go:96`). It claims like any leaf: `launchNow` has no Initiative
arm, and `TestEnterOnInitiativeHeadClaimsIt`, `TestPausedInitiativeClaimsAfterY`
and `TestFailedInitiativeStartUnclaims` pin claim, claim-after-`y` and unclaim
(`tui/actions_test.go:522`, `:532`, `:552`). An `in_progress` Initiative with no
session is `strandable` (it is not `restsClaimed`), so it gets `claimLine`.

### 4.4 A Remnant's owner

`launchFor` replaces the registry owner for `KindRemnant`
(`tui/actions_io.go:46-50`): `remnantLaunchOwner` reads `bd.RemnantLanded` and
`bd.Show` on the landed container and asks `registry.RemnantOwner`, which
returns the Chart's owner for a landed Chart and the Remnant row's otherwise
(`tui/actions_io.go:456-472`, `registry/registry.go:89-94`). These are already
fresh reads, not snapshot reads, so the code moves as it is.

### 4.5 An Approval that is HITL by marker

No launch function names Approval. The exception is carried entirely by
`isHITL` → `registry.IsMode` → `registry.ModeOf`: an Approval is AFK while the
auto-approve or gitlab snapshot is on and its labels lack `auto-approve:failed`,
else its static mode, HITL (`registry/registry.go:61`, `:98`, `:122-131`). Both
snapshots are process-global and off until stamped (`registry/registry.go:100-117`).

The consequence for a CLI: without `loop.StampModeSnapshots()`
(`loop/config.go:486-490`) before the gate, every Approval reads HITL, and the
verb would launch a HITL session on an Approval the Workspace resolves AFK. The
shared package cannot stamp by importing `loop` implicitly at init; the verb
stamps as `ps.go:45` and `run_verb.go:60` do, or the package's fresh reader does
it (§5).

### 4.6 Exceptions the bead did not list

- **A session wins whatever the bead.** `launchWhy` returns "" when
  `g.sessions[b.ID].Has()`, before the closed, stranded and HITL tests
  (`tui/graphtab.go:60-61`), and `launches` is true (`tui/graphtab.go:96`). A
  closed bead's or an AFK bead's session attaches or resumes, with no blocked
  confirm (`tui/actions.go:109-111`). The Chart's "resuming an exited session
  whatever the bead's mode" is this arm.
- **A resume runs on the session's recorded profile, not the kind's.**
  `resumeCtx(ctx, b, s.Profile)` (`tui/actions.go:118`, `tui/actions_io.go:434-442`);
  a fresh launch uses `ForKind` (`tui/actions_io.go:425-432`).
- **The legacy guard.** `refuseLegacy` runs before a launch and before a resume,
  ahead of the claim (`tui/actions.go:115`, `:174`; `tui/live.go:103-105`);
  `TestLegacyTaskRefusesHITLLaunch` pins that it acts on nothing
  (`tui/legacytask_test.go:30-50`). `startCheckup` and `launchCheckup` do not
  call it (`checkup_verb.go:139-203`).
- **A Signal** launches through its registry owner like every HITL kind
  (`tui/actions_io.go:35-40`); `mugicrew signal triage` is a separate
  foreground path (`main.go:597-636`).

## 5. Proposed package and interface

Everything in this section is a proposal.

### 5.1 Name and placement

Package `launch`, at `apps/mugicrew/launch`. No directory of that name exists
(`ls -d */` in §8).

It cannot be folded into package `session`: `afkHolder` needs `loop.LiveAFK`
(`tui/actions_io.go:120`), and `loop` imports `session` (import lists in §8), so
`session` → `loop` would be a cycle. None of the packages the moved code imports
(`bd`, `contract`, `contexts`, `route`, `registry`, `session`, `loop`,
`dispatch`, `eventlog`, `agentprofile`) imports `tui`, and only package `main`
imports `tui` (`main.go:67`, `ps.go:14`, `checkup_verb.go:13`), so `tui` →
`launch` and `main` → `launch` add no cycle.

### 5.2 Shape: a gate before, an outcome after

The two awaited answers arrive at different times (§3): blocked or paused is
known before anything runs, the orphan only after a claim, a failed start and an
unclaim. One call with two "allow" flags cannot serve the TUI, which must show
the facts, wait, and re-gate against a newer snapshot before going on
(`tui/actions.go:159-162`). So the proposal is two steps, each returning data,
with the caller deciding:

```go
package launch

// Facts is what the gate reads about one bead: from the TUI's snapshot, or Read.
type Facts struct {
    Bead     bd.Bead
    Session  session.Info // zero when none; Closing rides here
    Blockers []bd.Bead    // heldBy's set: own open blockers, then a freezing ancestor's
    PausedBy string       // nearest paused:manual or paused:context ancestor, "" for none
}

// Read builds Facts from fresh reads (bd.ListWithAncestors, bd.ListByID,
// session.Sessions, bd.PausedAncestor) after stamping the mode snapshots. Never
// bd.Show: its bead has no BlockedBy (§2). The verb's entry.
func Read(io IO, id string) (Facts, error)

// Check is the pure gate: launchWhy's session, closed, Draft, stranded and
// HITL-leaf arms, then the blocked and pause reads.
func Check(f Facts) Verdict

type Verdict struct {
    Do      Action   // Start, Resume or Reattach; meaningful when Refusal is nil
    Refusal *Refusal // nothing may run
    Hold    *Hold    // Start only: blocked and/or paused, awaiting a yes
}

type Refusal struct {
    Why    Why    // Closing, Closed, Draft, ClaimedElsewhere, StrandedClaim, NotHITL
    Holder string // the assignee, for ClaimedElsewhere
}

type Hold struct {
    Blocked  bool      // status=blocked, or Blockers non-empty
    Blockers []bd.Bead // empty with Blocked set: marked blocked by hand
    Causes   []string  // bd.PausedCauses
    Via      string    // the inherited pause's ancestor
}

// Start is launchNow's closure: legacy guard, profile, owner routing, claim by
// kind, session start, unclaim on failure, busy classification.
func Start(io IO, ctx contract.Ctx, crew map[string]contract.Crewmate, b bd.Bead) Outcome

// Resume is the resume closure: legacy guard, the recorded profile, session resume.
func Resume(io IO, ctx contract.Ctx, b bd.Bead, s session.Info) Outcome

type Outcome struct {
    Err     error
    Refused bool   // nothing ran: legacy guard, unrunnable profile, a held claim
    Stale   bool   // the claim refusals: the caller's read was stale (today's reload)
    Busy    *Busy  // git refused the branch as held
}

type Busy struct {
    Path   string // the holding worktree
    Branch string
    Holder string // a bead id when an AFK effort or a session holds it
    By     HeldBy // AFKEffort, Session, Orphan, Unknown
}
```

How each caller uses it:

| | TUI | `mugicrew session launch` |
|---|---|---|
| `Refusal` | words it with its keys (`claimLine`, "b is HITL-only…"), after its own `pending`, `launching` and Draft-creator gates | exit 1 with its own line |
| `Hold` | Graph and Idea open the dialog from `Hold`'s fields and re-run `Check` on `y`; queue tabs refuse naming the blocker or pause (ADR 0165 §2) | exit 1 naming the blocker or pause; with `--allow-blocked` call `Start` |
| `Do == Reattach` | `b` refuses "already running"; enter attaches | attach; with `--detach` exit 0 "already running" |
| `Busy.By == Orphan` | vetoes it if one of its in-flight launches is on `Busy.Branch` (`tui/actions.go:304-310`), else opens the dialog; `y` calls `session.DropOrphan` then `Start` | exit 1 naming `Busy.Path`; with `--drop-orphan` call `session.DropOrphan` then `Start` once more |
| any other `Busy` | the busy status naming the holder | exit 1 naming the holder |

`Busy.By == Unknown` is today's "another session" arm: a failed AFK or session
read, or a holder that is not a `mugicrew-wt-*` tree (`tui/actions.go:311-313`).
The rule "never a dialog on a guess" (`tui/actions.go:289-290`) becomes "never
`Orphan` on a failed read", which also keeps `--drop-orphan` from discarding a
live tree.

Attaching stays with the caller: the TUI's `switchSession` and attach slot
(`tui/actions.go:280-285`), and for the verb the `session.Inside` test choosing
`session.SwitchTo` or `session.Attach`, as `launchCheckup` does
(`checkup_verb.go:164-167`).

### 5.3 Inputs

- `ctx contract.Ctx`: the TUI passes `m.ctx`; the verb passes `newCtx()`, whose
  `appCtx` already implements `ForKind` and `ForProfile` (`main.go:499-533`).
- `crew`: the TUI passes `m.crew`; the verb passes `crew()` (`main.go:538-551`).
- `IO`: the seams, as a struct of funcs (§6).
- The bead and, for `Resume`, the session row.

## 6. The tests' seams

### 6.1 Where they are and how tests use them

The seams are package-level vars in `tui/live.go:44-105`: `readSessions` (`:53`),
`switchSession` (`:64`), `startSession` (`:71`), `resumeSession` (`:72`),
`dropOrphan` (`:76`), `hitlClaim` (`:78`), `hitlUnclaim` (`:79`), `refuseLegacy`
(`:105`), and `listAll` and `probeLiveness` behind `liveAFK` (`:46`, `:57`).
`TestMain` stubs the reads for every test (`tui/live_test.go:29-69`), and
`stubActions` replaces `startSession`, `hitlClaim`, `hitlUnclaim`,
`switchSession`, `dropSession` and `dropOrphan` with recorders
(`tui/actions_test.go:34-53`).

The tests drive the Model with keys and assert on the recorded calls and the
status line: `TestLaunchClaimRefusals` swaps `hitlClaim` and checks the status
and that `startSession` and `hitlUnclaim` were not called
(`tui/actions_test.go:820-866`); `TestOrphanDialogAsksFirst` calls `m.onBusy`
and checks `dropOrphan` runs only after `y` (`tui/actions_test.go:489-520`).

Uses in `tui/*_test.go` (the `grep` counts in §8): `startSession` 33 uses in 11
files, `hitlClaim` 23 in 6, `switchSession` 20 in 10, `readSessions` 16 in 8,
`listAll` 16 in 7, `hitlUnclaim` 13 in 5, `dropOrphan` 11 in 3, `resumeSession`
6 in 5, `refuseLegacy` 4 in 2.

Several of these seams have callers that do not move: `readSessions` feeds the
refresh, `dropRun`, `dropKeptTree` and the withdraw dialogs (`tui/live.go:308`,
`tui/actions_io.go:56`, `:248`, `tui/xdialog.go:96`, `:106`); `dropOrphan` and
`hitlUnclaim` serve run-now (`tui/actions_io.go:270`, `:346`); `refuseLegacy`
guards run-now, the loop start and two filings (`tui/actions.go:576`,
`tui/loop.go:272`, `tui/discussion.go:116`, `tui/graphforms.go:412`).

### 6.2 Proposal: the seam vars stay in `tui`; `launch` takes them as a struct

A test in package `tui` cannot assign an unexported var of package `launch`, so
moving the vars would mean exporting them and rewriting every stub above. The
codebase already has the other pattern: `chopper.FileCheckup` takes
`chopper.CheckupFiling`, a struct of funcs, "so each caller's tests script
them" (`chopper/checkup.go:89-100`), and `checkup_verb.go:18-34` fills it from
a package var its tests replace (`checkup_verb_test.go:25-51`).

Proposed:

```go
// IO is launch's reads and writes, so each caller's tests script them.
type IO struct {
    RefuseLegacy func() error
    Claim        func(id string) error
    Unclaim      func(id string) error
    Start        func(b bd.Bead, ac contract.AgentCommand) error
    Resume       func(b bd.Bead, s session.Info, h contract.Harness) error
    Sessions     func() (map[string]session.Info, error)
    LiveAFK      func() ([]bd.Bead, error)
    WithAncestors func(id string) ([]bd.Bead, error)    // Read: the bead and its ancestors, list shape
    ListByID      func(ids []string) ([]bd.Bead, error) // Read: blocker statuses
    StampModes   func()
}

// Live is the real wiring: bd, session and loop.
func Live() IO
```

- The TUI builds `launch.IO{Claim: hitlClaim, Start: startSession, …}` from its
  existing vars at each call, so `stubActions`, `TestMain` and every test that
  swaps a seam keep working unchanged, and still exercise the shared code
  through the Model.
- The verb in package `main` holds `launch.Live()` in a var its tests replace,
  as `checkupSeams` does.
- Package `launch`'s own tests script `IO` directly; the per-kind claim table
  (§4.1–4.3) and the busy classification can then be tested without a Model.

`switchSession`, `dropSession` and `dropOrphan` are not in `IO`: attach and the
orphan drop are the caller's step (§5.2), so those seams stay where they are.

## 7. Does the lift force `mugicrew checkup` onto the shared path? No.

`launchCheckup` and `startCheckup` (`checkup_verb.go:139-203`) import `bd`,
`chopper`, `contract`, `session` and `tui` (`checkup_verb.go:9-14`), and use
`tui` for one symbol: `tui.RefuseProfile` (`checkup_verb.go:153`, `:174`). They
call none of `launchAs`, `launchNow`, `launchFor` or the gates. Their tests
stub the whole launch behind `checkupSeams.Launch`
(`checkup_verb_test.go:50`); no root test names `launchCheckup` or
`startCheckup` (the `grep` in §8).

If `RefuseProfile` moves to `launch`, `checkup_verb.go` and the signal triage
verb (`main.go:616`) each change one import and one qualifier. That is the whole
forced change, and no behaviour moves.

The Chart's environment scrub does not need the move either: both checkup
launches go through `session.Start` and `session.Resume`
(`checkup_verb.go:156`, `:196`), which are the callers of `writeEnvFile`
(`session/tmux.go:540`, `:633`).

For the record, where the checkup copy differs from the TUI path today, so a
later decision to merge them knows what would change:

| | TUI path | `mugicrew checkup` |
|---|---|---|
| legacy guard | `refuseLegacy` first (`tui/actions.go:115`, `:174`) | none |
| owner | registry owner through the crew map (`tui/actions_io.go:41-52`) | `chopper.Chopper{}` directly (`checkup_verb.go:177`) |
| claim rule | by kind and status (`tui/actions.go:196-197`) | `b.Status != "in_progress"` (`checkup_verb.go:186`) |
| claimed since the last read | its own line, `refused` (`tui/actions.go:204-205`) | falls to `claim: …` (`checkup_verb.go:193`) |
| busy branch, orphan | classified, dialog (`tui/actions.go:215-218`, `:291-336`) | the raw start error (`checkup_verb.go:196-201`) |
| session read fails | empty table, `sessErr` (`tui/live.go:308`) | the error, nothing launched (`checkup_verb.go:144-147`) |
| blocked or paused | confirm or refuse (§3.1) | not tested |
| closing, stranded, Draft gates | `launchWhy`, key guard | not tested |

The TUI's own `c` key is already on the TUI path: `checkupFiled` calls
`launchAs` (`tui/checkup.go:58-67`).

## 8. Pinned command output

Run in `apps/mugicrew` on branch `effort/mc-gufqi.2.3` at `4d78c7f6`.

`ls -d */` lists no `launch/`:

```
agentprofile/ backup/ bd/ brook/ cfglayer/ chopper/ claudecode/ contexts/ contract/ crewdocs/ dispatch/ docs/ eventlog/ forge/ franky/ git/ internal/ jinbe/ jira/ liveness/ locate/ loop/ looplock/ luffy/ mdrender/ nami/ npm/ promptguard/ rebase/ registry/ release/ remnant/ robin/ route/ sanji/ selfexe/ session/ site/ stats/ strand/ transcript/ tui/ usopp/ withdraw/ zoro/
```

`CGO_ENABLED=0 go list -f '{{join .Imports " "}}' ./<pkg>`, filtered to this
module:

```
session: bd cfglayer contexts contract eventlog git luffy nami registry remnant route selfexe
loop: backup bd brook cfglayer contexts contract dispatch eventlog git liveness looplock registry release route selfexe session
dispatch: agentprofile bd contexts contract eventlog git liveness route selfexe session
contexts: bd cfglayer contract git
route: bd contract git nami
registry: contract
chopper: bd cfglayer contexts contract dispatch eventlog git liveness looplock registry route session
eventlog: bd git registry
agentprofile:
liveness:
```

`grep -rn 'mugicrew/tui"' . --include='*.go' | grep -v '^./tui/'`:

```
./ps.go:14:	"jayulabs.org/mugicrew/tui"
./main.go:67:	"jayulabs.org/mugicrew/tui"
./checkup_verb.go:13:	"jayulabs.org/mugicrew/tui"
```

`grep -n "launchCheckup\|startCheckup\|checkupSeams" *_test.go`:

```
checkup_verb_test.go:26:	orig := checkupSeams
checkup_verb_test.go:27:	t.Cleanup(func() { checkupSeams = orig })
checkup_verb_test.go:28:	checkupSeams = checkupIO{
```

Seam uses, `grep -l` and `grep -c "\b<seam>\b" tui/*_test.go` summed:

```
hitlClaim 6 files 23 uses
hitlUnclaim 5 files 13 uses
startSession 11 files 33 uses
resumeSession 5 files 6 uses
readSessions 8 files 16 uses
switchSession 10 files 20 uses
dropOrphan 3 files 11 uses
refuseLegacy 2 files 4 uses
listAll 7 files 16 uses
probeLiveness 1 files 3 uses
stampModes 1 files 1 uses
```

`bd show mc-gufqi.2.3 --json`, one dependency entry, trimmed to the fields that
matter (the edge's type is `dependency_type`, not the `type` key `parseBeads`
reads; `parent` is a top-level key of the row):

```
"dependencies": [
  {
    "id": "mc-gufqi.2",
    "status": "open",
    "issue_type": "epic",
    "labels": ["context:mugicrew", "kind:chart"],
    "dependency_type": "parent-child"
  },
```

## Open questions / gaps

- **No code was built or run for the proposal.** §5 and §6.2 are a design read
  off the existing code; the import-cycle claim rests on the `go list` output in
  §8, not on a compiled `launch` package.
- **A `blocks` entry in `bd show --json` was not pinned.** The sample in §8
  shows `parent-child` and `discovered-from` entries only; that a show bead has
  no `BlockedBy` rests on the comment at `bd/bd.go:492-493` and the key mismatch
  in §2, not on a run against a blocked bead.
- **The cost of the fresh reads.** `Read` makes one `bd.ListWithAncestors`, one
  `session.Sessions`, and one `bd.ListByID` for the bead's blockers plus one per
  unclosed ancestor that has blockers. Not measured.
- **Whether the verb should fail or go on when `session.Sessions` errors.** The
  TUI goes on with an empty table and `mugicrew checkup` fails
  (`tui/live.go:308`, `checkup_verb.go:144-147`). No ADR read here settles it
  for a CLI; failing is the reading that cannot start a duplicate.
- **Whether the queue tabs' refusal wording and the verb's should be one text.**
  `rowEnterWhy`'s lines end "— not launching" and name no key
  (`tui/graphview.go:1217-1228`); the Chart says only that the verb names the
  blocker or the pause.
- **In-flight marks across processes.** `pending`, `launching` and `launched`
  have no fresh source (§2); what a second launcher sees while the first is
  between its claim and its tmux start is the other research bead's question.
- **Whether to merge `mugicrew checkup` later.** §7's table lists six behaviours
  the verb lacks (legacy guard first among them). Not forced by this lift; left
  to the Spec or a Signal.
