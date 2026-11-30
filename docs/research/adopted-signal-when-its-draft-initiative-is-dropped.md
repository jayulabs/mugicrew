# What happens to a Signal adopted into a Draft Initiative when its Discussion is dropped

Status: Research (input to the Spec of the Chart "Robin operates on unclosed Signals on the human's yes in a Discussion", mc-d3pq6)
Date: 2026-11-25
Bead: mc-d3pq6.2

## Purpose

Robin may come to adopt an existing published Signal into an Initiative she
drafted in the same Discussion. The Chart's Survey settled the decision rule:
if dropping the Discussion leaves that Signal **intact and unparented**, the
Spec lets her adopt into her own Draft Initiative and amends ADR 0381
(…robin-may-draft-a-bodyless-initiative…) §4; otherwise adoption is limited to
published Initiatives. This doc establishes which branch holds, from the code
at commit `ccf30253`, bd 1.3.0, and a run against a scratch Bead Graph.

**Finding: the first branch holds.** A drop deletes only the Draft Initiative.
The adopted Signal survives, open, with every field and label unchanged and
its parent cleared (not dangling). The delete does not refuse. Three side
effects are worth carrying into the Spec (§5): a Signal *moved* from another
Initiative does not go back to it, the drop bypasses the Require Initiatives
release guard, and bd rewrites the deleted Initiative's id in the Signal's
text fields.

## 1. Adopting into a Draft Initiative is allowed today

- `bd.AdoptChain` refuses a closed head, an Initiative head, a head inside a
  non-Initiative container, and a target that "is not an open Initiative". The
  target test is `ini.Kind != contract.KindInitiative || ini.Status == "closed"`
  (`apps/mugicrew/bd/initiative.go:56`), so a `deferred` Draft Initiative
  passes. The write is one `bd update <head> --parent <initiative>`
  (`apps/mugicrew/bd/initiative.go:59`), which replaces any prior parent
  (`apps/mugicrew/bd/initiative.go:32-34`).
- Scratch run (ids: Discussion `sc-qmp`, published Signal `sc-96k`, Draft
  Initiative `sc-b9v` created with the exact form in
  `apps/mugicrew/robin/prompts/discussion.md:79`, Draft Signal `sc-6jl`):

  ```
  $ mugicrew initiative adopt sc-96k sc-b9v
  adopt exit=0
  $ bd show sc-96k --json | jq -c '.[0] | {id,status,parent,labels}'
  {"id":"sc-96k","status":"open","parent":"sc-b9v","labels":["kind:signal"]}
  ```

- Only the prompt forbids it today: "No adoption: never --parent a Signal to
  it (an existing one or your own Draft)"
  (`apps/mugicrew/robin/prompts/discussion.md:84-85`), restating ADR 0381 §4
  (`apps/mugicrew/docs/adr/0381-mugicrew-robin-may-draft-a-bodyless-initiative-on-the-human-s-explicit-yes.md:30-33`).

## 2. The drop path deletes Drafts only, by label and status

Every drop of a Discussion ends in the same call.

- **`x` on a Discussion with a session.** `discussionDrop` hands a bead with a
  session to `dropKey` (`apps/mugicrew/tui/discussion.go:128-132`); its "drop"
  case opens the y/n dialog and runs `m.drop`
  (`apps/mugicrew/tui/actions.go:349-360`), which runs `dropRun`
  (`apps/mugicrew/tui/actions.go:387-393`). `dropRun` calls `dropSession`
  (`apps/mugicrew/tui/actions_io.go:62`), which is `session.Drop`
  (`apps/mugicrew/tui/live.go:73`), then closes the Discussion as `dropped`
  (`apps/mugicrew/tui/actions_io.go:71-74`). `session.Drop` kills the tmux
  session, then calls `DropDrafts(b)` (`apps/mugicrew/session/tmux.go:719-722`).
- **`x` on a Discussion with no session** (tmux died before publish).
  `discussionDrop` calls `dropDrafts(b)` and then closes the bead `dropped`
  (`apps/mugicrew/tui/discussion.go:137-147`); `dropDrafts` is
  `session.DropDrafts` (`apps/mugicrew/tui/live.go:74`).
- **A fresh launch of the bead.** `session.Start` calls `DropDrafts(b)` before
  the pane starts, treating any Drafts as a dead session's
  (`apps/mugicrew/session/tmux.go:554-557`).
- `DropDrafts` → `DropDraftsWith` → `deleteDrafts(b.ID)` →
  `bd.DeleteDrafts(creator, …)` (`apps/mugicrew/session/tmux.go:652-654`,
  `661-667`).
- `bd.DeleteDrafts` deletes exactly `Drafts(creator)`
  (`apps/mugicrew/bd/draft.go:131-141`), and `Drafts` is the list query
  `Label: drafted-by:<creator>, Status: deferred`
  (`apps/mugicrew/bd/draft.go:64-66`). The adopted Signal is `open` and carries
  no `drafted-by` label, so it is never in the delete set. Scratch:

  ```
  $ bd list --label drafted-by:sc-qmp --status deferred --json | jq -c '.[]|{id,status}'
  {"id":"sc-6jl","status":"deferred"}
  {"id":"sc-b9v","status":"deferred"}
  ```

- The delete is `bd delete <ids…> --force`, never `--cascade`
  (`apps/mugicrew/bd/core.go:415-418`).
- ADR 0194 (a-robin-discussion-is-an-off-spine-discussion-bead) §4 states the
  rule this implements: "`x`, behind the y/n dialog, deletes her Drafts and
  closes the bead as `dropped`"
  (`apps/mugicrew/docs/adr/0194-mugicrew-a-robin-discussion-is-an-off-spine-discussion-bead.md:34-36`);
  ADR 0381 §2 extends it to the Draft Initiative
  (`apps/mugicrew/docs/adr/0381-mugicrew-robin-may-draft-a-bodyless-initiative-on-the-human-s-explicit-yes.md:23-24`).

## 3. What `bd delete --force` does to the child of a deleted parent

- `bd delete --help` (bd 1.3.0) names three modes: "Default: Fails if any
  issue has dependents not in deletion set"; "Cascade: Recursively delete all
  dependents"; "Force: Delete and orphan dependents". It also says the command
  will "Remove all dependency links (any type, both directions) involving the
  issues" and "Update text references to "[deleted:ID]" in directly connected
  issues", and that dependency handling is "the same on a local database and
  against a team server".
- Scratch, without `--force` (a preview; this is the only form that refuses,
  and mugicrew never runs it):

  ```
  $ bd delete sc-b9v sc-6jl
  issue sc-b9v has dependents not in deletion set; use --cascade to delete them or --force to orphan them
  exit=1
  ```

- Scratch, the drop's own call:

  ```
  $ bd delete sc-b9v sc-6jl --force
  ✓ Deleted 2 issue(s)
    Removed 3 dependency link(s)
    Removed 4 label(s)
    Removed 6 event(s)
    Updated text references in 0 issue(s)
    ⚠ Orphaned 1 issue(s): sc-96k
  exit=0
  $ bd show sc-96k --json | jq -c '.[0] | {id,status,parent,labels,dependencies,description,notes}'
  {"id":"sc-96k","status":"open","parent":null,"labels":["kind:signal"],"dependencies":null,"description":"what and why","notes":null}
  $ bd show sc-b9v
  Issue sc-b9v not found
  $ bd ready --json | jq -c '.[] | {id,title}'
  {"id":"sc-96k","title":"Existing published Signal"}
  $ bd orphans
  ✓ No orphaned issues found
  ```

  The three removed links are the two `discovered-from` edges and the Signal's
  `parent-child` edge. The Signal's parent reads `null`, not the deleted id:
  it is unparented, not left with a dangling parent.

## 4. The answer to the bead's question

| Possibility | Holds? | Evidence |
|---|---|---|
| Signal deleted with its parent | No | Not in the delete set (§2); survives the run (§3) |
| Left with a dangling parent | No | `parent: null`, `dependencies: null` after the delete (§3) |
| Left intact and unparented | **Yes** | status `open`, labels and description unchanged, parent cleared (§3) |
| The delete refuses | No | `--force` exits 0 and orphans; only the flagless preview refuses, and `core.Delete` always passes `--force` (`apps/mugicrew/bd/core.go:416`) |

By the Survey's rule, the Spec may let Robin adopt a published Signal into an
Initiative she drafted in the same Discussion, amending ADR 0381 §4.

## 5. Side effects of the drop the Spec should know

- **A moved Signal loses its former Initiative.** Adoption replaces the prior
  parent in one call (`apps/mugicrew/bd/initiative.go:32-34`, `59`), and the
  drop only clears the new one (§3). A Signal moved from published Initiative
  A into Robin's Draft Initiative B ends a drop with no parent; nothing
  restores A. The only record of A is the `initiative.adopt` log event's
  `from` attr (`apps/mugicrew/bd/initiative.go:62`).
- **That bypasses the Require Initiatives release guard.** `ReleaseChain`
  refuses to unparent a member while Require Initiatives is on: "a chain may
  move between Initiatives but never drop out of one"
  (`apps/mugicrew/bd/initiative.go:100-101`, `117-125`). An adopt into a Draft
  followed by a drop unparents the Signal with no such check.
- **Text references are rewritten.** With the Signal's notes set to
  `adopted into sc-b9v` before the same delete, the scratch run printed
  `Updated text references in 1 issue(s)` and the Signal read
  `"notes":"adopted into [deleted:sc-b9v]"`. The Chart settles that Robin
  writes no notes line on the Signal, so this only bites if a Signal's text
  already names the Initiative's id.
- **The drop records nothing about the Signal.** `core.Delete` discards bd's
  output (`apps/mugicrew/bd/core.go:416-417`), and `draft.deleted` carries only
  the deleted Draft ids (`apps/mugicrew/session/tmux.go:667-671`), so the
  "Orphaned 1 issue(s)" line reaches no log.
- **Robin's own discard does the same.** Her prompt lets her run
  `bd delete <id> --force` on her Drafts, the Draft Initiative included
  (`apps/mugicrew/robin/prompts/discussion.md:48-49`, `67-69`, `87-88`), with
  the same orphaning result as §3.

## 6. Clean exit: the Draft Initiative publishes with the Signal already its child

- On a clean exit that was not a hangup, `HitlRun` calls `PublishDrafts`
  (`apps/mugicrew/session/hitlrun.go:336-349`). For a Discussion, `sessionPlan`
  matches no kind case and returns an empty plan
  (`apps/mugicrew/session/hitlrun.go:131-148`), so `bd.Publish` runs with no
  edges and no close. Its batch is one `update <id> status=open` per Draft
  (`apps/mugicrew/bd/draft.go:96-107`, `apps/mugicrew/bd/core.go:441-446`), then
  a best-effort removal of the `drafted-by` labels
  (`apps/mugicrew/bd/draft.go:87-89`). Nothing touches the adopted Signal or
  its parent edge.
- Scratch, replaying that batch on a copy of the pre-drop graph:

  ```
  $ printf 'update sc-6jl status=open\nupdate sc-b9v status=open\n' | bd batch
  batch: 2 operations committed
  $ bd label remove sc-6jl sc-b9v drafted-by:sc-qmp
  $ bd list --all --json | jq -c '.[] | {id,status,parent,labels}'
  {"id":"sc-6jl","status":"open","parent":null,"labels":["kind:signal"]}
  {"id":"sc-96k","status":"open","parent":"sc-b9v","labels":["kind:signal"]}
  {"id":"sc-b9v","status":"open","parent":null,"labels":["kind:initiative"]}
  {"id":"sc-qmp","status":"in_progress","parent":null,"labels":["kind:discussion"]}
  ```

  The Initiative becomes a normal open Initiative with the Signal as its
  member.
- A hangup (a drop's kill-session) skips the publish even when the agent exits
  0 (`apps/mugicrew/session/hitlrun.go:336-338`, `344-346`).

## 7. Crash: both stay as they are for a resume

- A non-zero exit or a signal skips publish and settle: the block runs only
  when `err == nil` (`apps/mugicrew/session/hitlrun.go:338`), and "A non-zero
  exit or a signal keeps everything" (`apps/mugicrew/session/hitlrun.go:250-252`).
  ADR 0194 §4 says the same: "A non-zero exit leaves the bead open and claimed,
  and the modal resumes it"; ADR 0059 §6 keeps the Drafts
  (`apps/mugicrew/docs/adr/0059-mugicrew-drafts-initialization-safe-graph-mutations.md:53-54`).
- The adoption was already written by `bd update --parent` at the moment Robin
  ran it (§1), so through the crash the Signal stays `open` with a `deferred`
  Draft Initiative as its parent. That state lasts until a resumed session
  exits cleanly (§6), or a drop or a fresh launch deletes the Drafts (§2, §3).
- Even an early clean `/exit` leaves a Discussion in_progress and claimed
  (`apps/mugicrew/session/hitlrun.go:218-221`), though that exit still
  publishes the Drafts first (`apps/mugicrew/session/hitlrun.go:347-348`).

## 8. Is the Signal hidden from the intake backlog while its parent is a Draft?

No. It stays listed and triageable; what changes is the header it sits under.

- **bd level.** With the parent still `deferred`, `bd ready` lists the Signal
  (scratch, before the drop):

  ```
  $ bd ready --json | jq -c '.[] | {id,title}'
  {"id":"sc-96k","title":"Existing published Signal"}
  ```

- **Ideate tab.** `ideaListed` keeps a Signal by its own kind and status, with
  no test on its parent (`apps/mugicrew/tui/ideatab.go:367-369`). `groupKey`
  files it under `i:<parent>` whenever the parent is an Initiative, with no
  Draft test (`apps/mugicrew/tui/ideatab.go:350-361`), and the `inits` map that
  supplies headers takes every Initiative in the snapshot
  (`apps/mugicrew/tui/ideatab.go:388-393`). The snapshot includes `deferred`
  beads (`apps/mugicrew/bd/bd.go:527-532`). A throwaway test (not committed)
  over a deferred Draft Initiative `ini`, its open member Signal `sig` and the
  Discussion, group unfolded, printed:

  ```
  row key="" head="" bead="" n=0
  row key="i:ini" head="Goal" bead="" n=1
  row key="sig" head="" bead="sig" n=0
  IsChainHead(sig): true
  initsTab rows: 0
  ```

  The first row is the create row. So the Signal is listed under a group
  headed by the unpublished Draft Initiative's title.
- **The Draft Initiative leaks into Ideate as a header.** The Initiatives tab
  skips a `deferred` Initiative (`apps/mugicrew/tui/initstab.go:232`,
  `initsTab rows: 0` above), but Ideate's header has no such filter. While the
  Discussion is open or crashed, the human sees the Draft's title on Ideate
  and nowhere on the Initiatives tab.
- **Chain head.** `IsChainHead` excludes a bead that is itself a Draft, not
  one whose parent is (`apps/mugicrew/bd/chainhead.go:29-37`); the Signal still
  counts as a chain head (`IsChainHead(sig): true`).
- **Triage.** `mugicrew signal triage` checks only that the bead is a Signal
  before launching (`apps/mugicrew/main.go:601-604`); nothing reads the
  parent's Draft status.

## Open questions / gaps

- The scratch runs used bd's embedded mode; the Workspace's graph runs in
  server mode (`.beads/metadata.json`: `"dolt_mode":"server"`). `bd delete
  --help` says dependency handling is "the same on a local database and against
  a team server"; that was not re-run against a server.
- The Ideate evidence in §8 covers `ideaList` only. How the Actionable and
  Live sections (`ideaBands`, `apps/mugicrew/tui/ideatab.go:610`) and the row
  renderer treat a member of a Draft Initiative, and what a keypress on a
  Draft Initiative's header does (cut, cancel), was not traced.
- What Luffy's triage of a Signal does when its parent Initiative is a Draft
  (crash window, §7) was not traced beyond the launch check.
- Whether the Spec should handle the moved-Signal case (§5: a drop does not
  restore the former Initiative, and bypasses the Require Initiatives release
  guard) is a design question for the Spec, for example limiting adoption into
  her own Draft to unparented Signals, or naming the loss in the row she shows
  before the yes.
- Whether the Draft Initiative showing as an Ideate header (§8) is acceptable
  is likewise for the Spec; it does not exist today because nothing can be a
  member of a Robin Draft Initiative.
