# Robin fixes eligible Signals on the human's numbered-list yes

Status: Accepted
Date: 2026-11-26
Amends: ADR 0194 (a-robin-discussion-is-an-off-spine-discussion-bead) (Robin's writes were limited to her own Drafts; its §6 default priority for her Drafts stays); ADR 0381 (robin-may-draft-a-bodyless-initiative-on-the-human-s-explicit-yes) §4 (no adoption).

From the Chart "Robin operates on unclosed Signals on the human's yes in a Discussion", whose Spec is "Robin's discussion prompt lets her reject, duplicate, merge, adopt and edit unclosed Signals on the human's yes, with the ADR that widens her write boundary".

## Context

In a Discussion the human reads the backlog with Robin and finds Signals that are stale, already covered, the same idea as others, mis-titled or mis-prioritised. Robin could only draft and could write only to beads labelled `drafted-by:<Discussion>`, so each fix waited for a Luffy triage or a TUI key.

## Decision

1. **Eligible set.** A bead of `kind:signal`, status open, with no `drafted-by` label: backlog Signals, Initiative member Signals awaiting triage, and paused Signals. Not eligible: an `in_progress` Signal (a live triage has claimed it), a closed one (no reopening), another session's Draft, any other kind. Robin's own Drafts stay under her no-ask rule. She reads the bead before listing it.
2. **Operations.** Adopt (below), reject (`bd close <signal> --reason "rejected: <why>"`, sub-reasons in the detail, never a prefix), duplicate (only `mugicrew duplicate <dup> <original>`, never a raw `bd close`), merge, and edit (`bd update <signal> --title`, `--description`, `--priority`; no `--notes`, label, type, status or edge). Close-reason strings are triage's own. ACCEPT, FAST LANE, INITIATIVE and REROUTE stay with Luffy's triage.
3. **Yes protocol.** Before any write Robin shows a numbered list, one row per change (Signal title, action, detail). The yes covers exactly the rows shown; a subset yes runs only the rows named; a row she alters is re-shown and needs its own yes; a single change is a one-row list. Never her own judgement, an implied yes or an earlier list's yes. Side effects she can read go on their row: the beads a reject releases, an Initiative left drained.
4. **Merge is rewrite-then-duplicate.** The survivor is an eligible Signal, never her own Draft. She rewrites its title and description (what and why kept, plus `Merged from: <titles>`), then runs `mugicrew duplicate <other> <survivor>` for each of the rest. Folding her own Signal Draft into an existing Signal is the same rewrite, then her existing discard of the Draft. Merging her own Drafts with each other is unchanged.
5. **Trace.** Each applied change is reported in chat by Signal title. The Done notes list every change made in the Discussion, one line each (Signal title, action, detail), including changes made before a resume. No notes line on the changed Signal, no edge, no event. Changes apply at once and a drop does not undo them.
6. **Prompt-only enforcement.** The boundary is prompt text and its test, as ADR 0191 (robin-read-only-is-a-disallowed-tools-flag…) already accepts for her read-only rule. No Go code, verb, flag or config key.
7. **Retrospective inherits.** A Retrospective runs the same discussion prompt behind its framing section (ADR 0280 (a-retrospective-is-a-framing-section…)), so it gets these rules with no framing change.
8. **Adoption.** Robin adopts an eligible Signal into an Initiative, or moves it between Initiatives, with `mugicrew initiative adopt <signal> <initiative>`, the existing door, unchanged: one call does a first adoption and a move alike. It is one more row kind under the yes protocol. The row shows the Signal's title, the Initiative's title and the Initiative it moves from, if any, so a move is never mistaken for a first adoption. The target is a published open Initiative or an Initiative she drafted in this Discussion. She never adopts her own Signal Drafts as members, never uses a raw `--parent`, and never releases a Signal from an Initiative bare (the TUI and `mugicrew initiative release` keep that). She still files no member Signal into an Initiative, cuts no phases and writes no Initiative body. An adoption is traced like every other change.
9. **Draft target and the drop.** The research doc `docs/research/adopted-signal-when-its-draft-initiative-is-dropped.md` found that dropping a Discussion deletes only the Draft Initiative and leaves the adopted Signal open, intact and unparented, so adopting into her own Draft Initiative is safe. The cost is that the Signal ends in no Initiative, not back in the one it moved from. So an adopt row whose target is her own Draft Initiative says so, and her chat report of discarding her own Draft Initiative names the Signals it leaves without an Initiative. The move itself stays allowed.
10. **ADR 0128 §5 is not amended.** Adoption stays an explicit human act (ADR 0128 (initiative-container-membership-and-owner) §5): the human's yes to the adopt row is that act, and Robin never adopts on her own judgement.

## Considered Options

- **Adoption limited to published Initiatives.** Rejected after the research finding: a drop leaves the Signal intact, so a Draft target loses only the placement, which the row warns of.
- **A code guard or a new verb checking kind and status.** Rejected: prompt and ADR only, as for her read-only rule.
- **A notes line or event on each changed Signal.** Rejected: the Discussion's notes are the trace.
- **One yes per change.** Rejected: an audit of the backlog needs a batch.
