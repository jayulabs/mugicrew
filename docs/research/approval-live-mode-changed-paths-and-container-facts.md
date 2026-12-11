# How an Approval's changed-path set and container facts reach its live mode

Status: Research (input to the Spec for "Auto-approve mode chosen per Approval by predicate rules", mc-65wnf)
Date: 2026-12-04
Bead: mc-65wnf.2

## Purpose

The Survey of this Chart settled predicate rules that pick an Approval's mode from
its container's `context:` label, priority and kind (Chart or Checkpoint), and from
the files changed between the mainline merge base and the Approval's pinned commit
(Survey notes 1–7). Today an Approval's mode is decided by `registry.ModeOf`, which
sees only the kind, the bead's own labels and two process-wide flags. This doc
traces from the code how those extra facts can reach the mode decision, what each
call site already has in hand, and what it costs per tick. It ends with one
recommended mechanism for the Spec. Paths below are relative to `apps/mugicrew/`.

## 1. Today's mode decision and the ADRs it implements

- `registry.ModeOf(kind, labels)` returns AFK for an Approval when the auto-approve
  or gitlab flag is on and the labels lack `auto-approve:failed`. Otherwise it
  returns the registry row's static mode, which is HITL for Approval
  (`registry/registry.go:119-131`, row at `registry/registry.go:61`).
  `IsMode` wraps it and reports an unknown kind as being in no mode
  (`registry/registry.go:133-140`).
- Both flags are process-global `atomic.Bool`s and read off until something sets them
  (`registry/registry.go:100-117`). `loop.StampModeSnapshots()` sets them from
  `ReadAutoApprove()` (the layered setting) and `git.LandStrategyName()`
  (`loop/config.go:521-531`).
- ADR 0346 (mugicrew-an-approval-is-afk-while-workspace-auto-approve-is-on) §3:
  only the Approval has a live mode. It is derived from the kind, a per-tick
  snapshot of the setting and the `auto-approve:failed` marker. §4: no mode marker
  is stored at claim. "The mode is turned by bead, not at claim". The window in which
  a claimed Approval shows the wrong mode is an accepted risk, and its Considered
  Options rejected storing the mode on the bead "for its write and reconcile cost".
- ADR 0353 (mugicrew-auto-approve-is-a-layered-setting…) §1: every layer is "re-read
  on every call", and every reader goes through the one setting read, so the AFK
  snapshot follows the layered value. §2: an unusable layer falls through, but an
  unusable shared layer reads off.

What the snapshot model implies for rules: the rules are re-read once per stamp,
not once per bead. Anything a rule needs beyond `(kind, labels)` must reach
`ModeOf` by one of two routes: a wider argument, or a snapshot keyed by bead.

## 2. Every ModeOf/IsMode call site and what it holds

The function is called directly in only six places. Everything else goes through two
`isHITL` wrappers.

| Site | Call | Bead data in hand | Container list in hand |
|---|---|---|---|
| `loop/loop.go:1327` `IsAFKLeaf` | `ModeOf` | full `bd.Bead` (ID, Labels, Parent, Description, Priority) | the caller's tick lists (`loop/loop.go:697-713`: `ready`, `inProgress`, `paused`, `open`) |
| `loop/loop.go:1337` `IsActiveAFKEffort` | `IsMode` | full `bd.Bead` | callers pass single beads (also reached from the TUI and LiveAFK) |
| `loop/loop.go:1436` `countAFK` | `IsMode` | `inProgress` slice | in-progress only. A Checkpoint or Chart is in progress while its Approval runs, but that is not guaranteed for an open Approval |
| `chopper/recover.go:92` `afk` | `IsMode` | full `bd.Bead` | none (recover verb, stamped at `main.go:444`) |
| `withdraw/withdraw.go:609` `isHITL` | `IsMode` | full `bd.Bead`. Callers at `:375`, `:488`, `:556`, `withdraw/inventory.go:228` hold the withdrawn set `p.Set` | the set under one head (stamped at `main.go:2277`, `main.go:2429`) |
| `tui/graph.go:24` `isHITL` | `IsMode` | full `*bd.Bead` | the whole refreshed bead slice, indexed by ID (`tui/graph.go:121-123`, `tui/graph.go:386`) |

Callers of the TUI `isHITL` include `tui/rows.go:34`, `tui/graphview.go:706,734,906,1260`,
`tui/graphtab.go:66,84,96,134`, `tui/graphdraft.go:92`, `tui/focus.go:220,245`,
`tui/exectab.go:171,296`, `tui/defogtab.go:114,149,216,302`, `tui/defogdetail.go:165`,
`tui/chartword.go:49,54` and `tui/causehint.go:72`. Snapshots are stamped on every
refresh (`tui/live.go:276`) and before each key press (`tui/actions_io.go:133`).
The other stamp sites are `ps.go:42` and `run_verb.go:57`.

Finding: **every call site holds a whole `bd.Bead`, so it has the ID, Parent,
Description (with the `Commit:` pin) and Labels**. They pass only `b.Kind, b.Labels`
because that is the signature. `bd.Bead` carries `Parent` (the membership edge to
the container), `Priority` and `Description` (`bd/succession.go:51-79`). None of
the call sites has a git repo or a mainline in hand.

`jinbe/mrwatch.go` never calls `ModeOf`. Under gitlab it reads the land strategy
(`jinbe/mrwatch.go:74`) and the Approval History prefix `bd.AutoApprovedPrefix`
(`jinbe/mrwatch.go:177`). The gitlab draft-or-ready choice is made in Luffy's AFK
arm, not by `ModeOf` (§5).

## 3. Where the changed-path set can be computed

### 3.1 The pin exists on every Approval that can run

- Usopp's clean-Review Approval: its body carries `git.CommitPin(pin)` captured at
  Review start (`usopp/usopp.go:294-302`, pin from `usopp/usopp.go:117-125`).
  Usopp holds only the Checkpoint branch head, not mainline. Stale-pin Approvals
  are obsoleted before the spawn (`usopp/usopp.go:240-243`, `:272-285`).
- Nami's Chart Approval: `chartApprovalBody(head, patchID)` (`nami/nami.go:972-975`).
  `gateChart` already resolves `mainline` for the land strategy (fetch under
  gitlab/push, `ResolveProbeBase` under local, `nami/nami.go:982-998`), plus `head`
  and the repo, and computes a patch-id over `mainline..head`
  (`nami/nami.go:1043`).
- Carried Approvals, from Nami (`nami/nami.go:1061-1075`, spawn at `:1067`) and Jinbe
  (`jinbe/jinbe.go:2594-2604`), are **born and closed in the same step**
  (`bd.Close(newID, bd.ApprovedReason)`). A crash heal closes any left open
  (`nami/nami.go:1057-1059`, `jinbe/jinbe.go:2611-2625`). No human or AFK session ever
  runs for them, so **their mode never matters** and nothing needs to be computed.
- Respawns go through `bd.SpawnChildIfAbsent`. An open Approval already at the
  pin is reused with the body and edges it was born with (`usopp/usopp.go:290-292`).
  So anything stamped at spawn is never refreshed while the pin is unchanged, and
  Approvals that already exist when the feature ships carry no stamp.

### 3.2 Cost of the path set

The set is `git diff --name-only` (or `--name-status -M` for both sides of a rename)
between `merge-base(mainline, pin)` and `pin`. That is two local git calls. The code
base already makes the same calls elsewhere: `git/renumber.go:52-56` (merge-base
with mainline) and `git/replay.go:82` (`diff --name-status -M`). The container's
repo comes from `contexts.RepoOf(b)` (`contexts/contexts.go:44-47`). An Approval in
a repo context needs its child repo, and the local mainline tip is
`Repo.ResolveProbeBase()` (`git/git.go:3058`). Fetching mainline
(`git/git.go:1440`) is a network call under the land lock and must never happen per tick.

For a fixed pin, `merge-base(mainline, pin)` stays the same as mainline advances by
other lands. It changes only if pin's own commits reach mainline, and by then the
Approval is landed or obsolete. Rebasing the branch produces a new pin, and stale-pin
Approvals are closed (`usopp/usopp.go:272-285`, `nami/nami.go:1033-1041`).
**So the set is a pure function of (repo, pin)**, and a cache keyed by (repo, pin)
never goes stale while the Approval is open. Under gitlab/push the local mainline can
lag the remote. The merge base still holds as long as the pin was cut from a mainline
the local clone has seen.

### 3.3 Stamp vs. in-process cache

**Stamping the matched result or the deciding rule** (a label or body line) is ruled out:

- The rules are re-read on every call (ADR 0353 §1 as the Survey carries it). A
  stamped result goes stale when a rule is edited after spawn, and the Survey's
  `unusable → all HITL` (note 4) cannot hold if a stamp says AFK.
- ADR 0346 §4 and its Considered Options rejected storing the mode on the bead
  "for its write and reconcile cost". A stamped rule result is the same thing with
  more steps.

**Stamping the path set** (the input, not the result) does not go stale, but:

- The Approval session rewrites the body. `checkPacket` only requires the
  `Commit:` and `Patch-id:` lines to stay first (`luffy/luffy.go:478-500`).
  Any other line can be lost when the Decision Packet is written.
- Usopp does not hold mainline at spawn (§3.1), so it would need a new mainline read.
- Reused and pre-existing Approvals carry no stamp (§3.1), so a lazy compute path
  is needed anyway.
- Path lists can be long, and bodies are rendered in the drawer.

**An in-process cache keyed by (repo, pin), filled lazily**, costs one merge-base and
one diff per new pin per process. It needs no bead writes and works for every
Approval, old or new. Each process (loop, TUI, one-shot verbs) pays once per pin.

## 4. How the container's `context:` and priority reach an Approval

- The container is `b.Parent` (`bd/succession.go:58`). Usopp and Nami spawn the
  Approval as a membership child of the Checkpoint or Chart (`usopp/usopp.go:243`,
  `nami/nami.go:1078-1084`). Container kind is the parent's `Kind`.
- While an Approval is open, its container is open: an obsolete-closed container's
  children are force-closed by the straggler sweep before the tick dispatches
  (`loop/loop.go:714-720`, `retireStragglers` at `:752-761`).
- The loop tick already lists `open` (`loop/loop.go:710-713`), and so does the TUI
  refresh (`tui/live.go:280-284`). An ID map over that list gives a parent lookup in
  O(1), with no extra bd call.
- One-shot sites (recover, withdraw, initiative, ps, run) hold no open list. A
  per-bead `bd.Show(parent)` costs one bd call per Approval. The AFK arm already
  pays it: `bd.Show(a.Parent)` at `luffy/luffy.go:452` and `intentBehind` at
  `luffy/luffy.go:418`.
- Context and priority are mutable (a human can change either). They should be read
  live from the container at stamp time, never copied onto the Approval.

## 5. What the deciding rule must carry

The two readers named in the Survey (note 7):

- **Row qualifier:** the drawer builds `mode := "AFK"/"HITL"` from `isHITL`
  (`tui/graphview.go:705-710`) and adds a field for `auto-approve:failed`
  (`tui/graphview.go:713-715`). The Exec row does the same at `tui/exectab.go:1203-1205`.
  To render `HITL · rule 2 (**/*.rs)` they need the rule's 1-based position, its layer,
  and a short label for what matched (the matching glob, or the field that matched).
- **AFK Approval History line:** `afkHistoryLine` picks one of three fixed lines from
  `(On, Source)` (`luffy/luffy.go:262-264`, `:295-305`). `runApproval` calls it once at run
  start, so the prompt and the check share it (`luffy/luffy.go:426-431`), and
  `checkPacket` requires the body to end with exactly that line. Under gitlab,
  `waits := strategy == gitlab && !auto.On` chooses Draft MR vs ready MR
  (`luffy/luffy.go:428`, `:466-472`). Survey note 6 makes the rule's mode replace
  `auto.On` there.

So the decision value needs: `Mode`; `Reason` (one of rule, fallthrough to the
bool, unusable, failed marker); for a rule, `Index` (1-based position in the merged
list), `Layer` (`local` | `config.toml`) and `Label` (the match text to show). For
fallthrough it also needs the bool's `Source`, so today's local/Workspace wording
survives. Luffy must compute this **itself at run start**, from the same resolver.
It already holds the container and the pin there, and today it reads the setting
fresh rather than trusting a snapshot (`luffy/luffy.go:426`). The line then names
the rule in force when the run started, which matches ADR 0346 §4.

## 6. Recommended mechanism

1. **One resolver, `ResolveApprovalMode(approval, container, paths, rules) Decision`**,
   pure, in a package that may import cfglayer (loop or a new one; registry never
   imports cfglayer, `registry/registry.go:100-102`). Rules are read once per stamp
   through the layered read. An unusable layer makes every Decision HITL with Reason
   unusable (Survey 4). `auto-approve:failed` returns HITL before any rule (Survey 5).
2. **A per-stamp decision snapshot keyed by Approval ID.** `StampModeSnapshots` takes
   the bead list the stamping site already has: the loop's `open` (move the stamp
   after the `bd.OpenList()` at `loop/loop.go:710`), and the TUI's refreshed slice.
   It resolves every open Approval and stores `map[id]Decision` atomically in registry.
   `ModeOf` gains the bead ID and reads the map. That is a signature change at only six
   direct sites (§2). An Approval missing from the map reads HITL, the same as an
   unstamped process reads today (`registry/registry.go:100-103`). One-shot verbs
   stamp from `bd.OpenList()`, or from just the Approvals they touch plus their parents.
3. **The changed-path set comes from an in-process cache keyed by (repo, pin)**, filled
   on first sight: merge-base against the local mainline tip in the container's repo,
   then `diff --name-status -M` (adds, modifies, deletes, both rename sides). No fetch
   and no bead write. On a git error, that Approval's Decision is HITL with an
   unusable-style reason, so a failed read never approves anything.
4. **Luffy re-resolves at run start**, with the container it already reads, and uses
   the Decision for the History line and the gitlab `waits` choice.

**Cost per tick:** one layered rules read (two small TOML files, as the auto-approve
read costs now). One map pass over `open` for the parent lookup. An in-memory glob
match per open Approval over its cached paths. Git work only for a newly seen pin:
two local git calls, once per process lifetime. No added bd calls in the loop or the
TUI. One-shot verbs add one `bd.OpenList()`, or one `bd.Show` per Approval.

**Trade-offs accepted:** the same misreport window as ADR 0346 §4 (a rule edit, or a
container relabel, while an Approval is claimed). Under gitlab/push, paths come from
local refs and are not fetched. Each process pays its own cache-fill on first sight.
**Rejected:** stamping the result or the rule (stale after a rule edit, against ADR
0346 §4). Stamping the path set (lost when the session rewrites the body, missing on
reused or old Approvals, needs a mainline read Usopp does not have). Widening
`ModeOf` to take a repo and resolve paths inline (git calls inside a per-row
predicate that runs for every TUI row on every refresh).

## Open questions / gaps

- `doublestar` is not in `go.mod` (`grep doublestar go.mod` returns nothing). The Spec
  must add the dependency or name a matcher.
- Should rule numbering in the qualifier be positions in the merged list or positions
  within each layer? Survey note 7's examples (`rule 2`, `rule 3 local`) don't say.
- The paths when a git read fails (§6.3): this doc proposes HITL. The Survey settled
  only TOML or glob unusability, so the Spec should confirm this.
- `countAFK` (`loop/loop.go:1436`) sees only `inProgress`. If the snapshot is built from
  `open`, an in-progress Approval is covered because it is also open. The Spec should
  state that `open` ⊇ `inProgress` for the stamp source, or stamp from their union.
- Whether the local mainline lags enough under gitlab/push to shift a merge base was
  not measured. §3.2 argues it does not for a pin cut from a mainline the clone has seen.
