# ADR 0487: mugicrew a Surgery is filed as Drafts published in one batch, a fresh one may name a context, and its Critique hold stays a per-tick scan

Status: Accepted
Date: 2026-12-10

Chart mc-3cnhf.89, settled in its Survey mc-3cnhf.89.1. Amends ADR 0160
(mugicrew-an-open-surgery-holds…) §2 (how the hold is kept), ADR 0438
(mugicrew-tui-keypress-writes-are-ruled-per-site…) §2's two Surgery rows and
ADR 0459 (mugicrew-root-read-then-write-sites…) rows 17 and 18. Answers
`docs/bead-lifecycle.md` Gaps entries 12 and 27.

## Context

A fresh Surgery was filed in four writes (Checkpoint create, branch cut,
Surgery create, claim), and a join Surgery in two (create, claim), so a tick
could see a Checkpoint with no Surgery, or an open, unclaimed Surgery. The
fresh surgery Checkpoint had no source bead, so it was born without the
`context:` and `repo:` stamps every other Checkpoint door copies, and a Surgery
meant for a `repo =` context cut its branch in the root repo. The Surgery's
hold on its Checkpoint's Critiques (ADR 0160 §2) is the loop's per-tick scan
(`loop/verdict.go` `leafArm`, cause `surgery-hold`), not a graph edge.

## Decision

1. **Filing is Drafts, then one publish batch.** Both doors create their beads
   as Drafts: the fresh door creates the Checkpoint and the Surgery, then cuts
   `checkpoint/<id>`; the join door creates the Surgery. One `bd batch` then
   opens every Draft and claims the Surgery (`status=in_progress`,
   `assignee=<actor>`). The loop never sees a Draft, so no tick sees a
   half-filed Surgery. The claim stays outside the refereed claim, as ADR 0486
   (a-claim-is-one-sync-cycle…) §5 already rules for a Surgery's filing claim.
2. **The publish covers only the ids the door created.** Each Draft is
   labelled `drafted-by:<its Checkpoint>` for traceability; the door publishes
   by explicit id list, never by creator label, so a join cannot sweep in the
   Checkpoint's other Drafts. The labels go after the publish, best-effort.
3. **A failed step undoes the door's own work.** On a failed create, cut or
   batch the door deletes the Drafts it created and, on the fresh door, the
   branch it cut, then reports the error. If that cleanup fails, it names the
   leftover ids, as `NewSurgery` did. No doctor row is added: a leftover Draft
   is invisible to the loop.
4. **A fresh Surgery may name a context.** `mugicrew surgery new --context
   <name>` (fresh form only; refused with `--checkpoint`; an unknown name is
   refused before any write), and a context row on the TUI New Surgery form
   (ADR 0234 (mugicrew-tui-the-new-surgery-form…)) for fresh targets, shown only
   when the Workspace declares contexts, defaulting to none. A named context
   puts `context:` and, for a `repo =` context, `repo:` on the Checkpoint's
   Draft create, and the cut runs in that repo. With none the Checkpoint is
   context-less, as before. A join inherits its Checkpoint's labels.
5. **The Critique hold stays the per-tick scan, by design.** No `blocks` edge
   is laid between a Surgery and its Checkpoint's Critiques.
6. **The accepted-race rows are revised.** ADR 0438 §2's fresh row loses its
   "open and unclaimed for one call" window; its guard race on "the Initiative
   is open" stays accepted. The join row's `JoinVerdict` race stays accepted.
   ADR 0459 rows 17 and 18 follow.

## Considered Options

- **Context-less by design** (Gaps 12 closed as by design). Rejected: it would
  freeze a Surgery for a `repo =` context cutting in the wrong repo.
- **A context from the named Initiative.** Not available: Initiatives carry no
  `context:` label.
- **Make the half-filed states inert with loop guards** instead of atomic
  filing. Rejected: one guard per in-between state, each a new place to miss.
- **Self-labelled Drafts published by creator.** Rejected for (2): the id list
  is narrower and cannot reach another effort's Drafts.
- **The hold as an edge.** Rejected for (5): the Surgery's filing would add
  `blocks` edges to every open Critique on its Checkpoint, and every one of the
  nine Critique doors, four of them raw `bd create`s in crewmate prompts, would
  have to read for an open Surgery and add a blocked-by edge, each read racing
  the Surgery's filing. ADR 0160 already rejected a filing link. The scan is
  one children read per Critique per tick and correct by construction.
