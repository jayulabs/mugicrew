# ADR 0434: A Chart Remnant is a child of its landed Chart, and its respin is a respin Chart that supersedes it

Status: Accepted
Date: 2026-11-25

Chart "A Forge merge that strands in-flight Chart work files a Remnant that asks the human how to recover it". Under gitlab a Forge merge can land a Workspace Chart at an earlier approved pin. Until now only a Checkpoint got a Remnant for that (ADR 0402 (mugicrew-a-remnant-s-respin-carries-builds-and-critiques…), ADR 0407 (mugicrew-a-respin-checkpoint-is-caused-by-its-remnant…), ADR 0408 (mugicrew-a-respin-waits-for-the-same-land-s-renumber…), ADR 0409 (mugicrew-a-remnant-row-waits-in-its-initiative…)); a Chart got a stale-pin Signal and one Signal per stranded child. This ADR gives a Chart the same Remnant and fixes where it differs from the Checkpoint's. A landed Checkpoint is closed and its Spec exists. A landed Chart is still open and has yet to write its one Spec, and that difference drives every point below.

The research behind it is in `docs/research/`: `chart-remnant-hold-and-survey-less-respin-chart.md`, `respin-chart-defog-refile-adoption-and-replay-chart-conflict.md` and `speccing-session-under-a-chart-remnant-exit-and-a-respin-chart.md`. The Checkpoint Remnant is unchanged. Nested-repo Charts are out of scope, as nested Checkpoints are.

## Decision

1. **One remnant kind, two structures.** A Chart's Remnant is a **child of the landed Chart**. A Checkpoint's stays unparented and `related` to its Checkpoint. Every reader that finds a Remnant's container, or a container's Remnant, branches on the container's kind.
   - An open child already keeps a Chart from speccing in every drain reader (loop candidacy, Nami's reconcile, the TUI), so the open Remnant **holds the landed Chart unspecced** with no new gate.
   - A running stranded child holds the Remnant by a `blocks` edge between siblings, as ADR 0409 point 4 has it.
   - The Remnant never counts among its own Chart's stranded children.
2. **The owner follows the container.** The kind stays `remnant`. A Remnant whose parent is a Chart is Nami's HITL session; any other is Zoro's. Nami's session shows the same dry-run and recommended exit, and drop still goes only through X (ADR 0409 point 6).
3. **Jinbe's Landing files it when the merge is seen.**
   - For a Workspace Chart under gitlab, the Landing that sees the merge mints the Renumber Checkpoint first, then files the Remnant, in place of the stale-pin Signal. A Chart's Renumber mint therefore moves from Nami's reconcile to Jinbe's Landing, so the Renumber exists before the Remnant can be taken (ADR 0408 point 1).
   - Unstarted children are force-closed onto the Remnant, and running ones hold it and join it when refused at integrate, as for a Checkpoint. The filing also sweeps an open Approval, Forge Review or chart-conflict of the landed Chart onto it.
   - Nami's reconcile calls the same filer as an idempotent re-run. It only does work when a merge is seen with no open Landing. In that case the stranded children have already filed their own Signals, and the late Remnant collects what is left. The stale-pin Signal is never filed for a Chart that has a Remnant.
   - A child refused at integrate waits for the Remnant only while the Chart has an open Landing. With none open (none filed, or every one closed `landed:` or `obsolete:`), no Remnant can come from a Landing, and the child files its own Signal; Nami's late Remnant collects what is left.
   - A research bead refused at integrate is carried like a grilling or prototype: an integrate refusal for a landed container is a clean, unclosed finish, not a failed effort.
4. **Drop and offshoot release the landed Chart to spec.** Offshoot files one Signal and keeps every ref. Drop deletes `chart/<landed>` and the kept `effort/*` refs, and leaves the prototype side ref alone.
   - **The speccing tree of a landed Chart is cut at the landed sha**, never at the Chart branch's head, so a dropped or offshoot file is absent from what the session reads.
   - At the exit, Go reads the stranded range once and writes onto the Remnant one line per stranded bead (one whose work integrated after the pin) and one per stranded path. A branch rewritten after its pin has no range: its stranded commits are those on the head that are on neither the landed `Tip` nor mainline as the exit reads it, and that carry no `<Kind>: <id>` trailer the `Tip`'s history carries; its stranded beads are those commits' trailers and its stranded paths the paths they touch, so a rebase onto newer mainline does not name mainline's own beads and paths. When the `Tip` commit is gone, the Remnant records the list as unknown.
   - The speccing prompt renders the Remnant's exit, the range and those lists, together with the carried children. Their notes and any Decisions-so-far line citing them are not decisions for this Spec, and the paths are not on mainline. With the list unknown, every decision closed after the last Approval is treated as absent.
   - The exit edits nothing on the Chart body.
5. **A Chart's open blockers are not stranded work.** Any open blocker of a Chart freezes the whole Chart, its Spec draft included (ADR 0268 (mugicrew-a-chart-level-prerequisite-gates-the-whole-chart…)), so it still has a job after an early land.
   - A blocker alone files no Remnant and gets no `Errand:` line.
   - Drop and offshoot leave every blocker open. Respin copies each open blocker's edge onto the respin Chart.
   - A frozen Chart freezes its children, so the Remnant is not takeable until the blocker clears.
6. **Respin cuts a respin Chart.** It is a new Chart, `caused-by` the Remnant, in the landed Chart's Initiative while that is unclosed, cut from fresh mainline with the replay seed of ADR 0407 point 4. It gets its own Approval, lands, and writes the one Spec.
   - **Title:** the landed Chart's title, unchanged, because it flows on into the Spec, its Checkpoint and their land commits.
   - **Body:** the landed Chart's body, read after any Renumber sweep, without its `Anchor:` line and any `Rate limited:` marker, and without a Decisions-so-far line that cites a re-filed bead. It gains one Notes line: `Respin of <landed Chart title>, which a Forge merge landed at <sha>; Remnant <id>; Landed-tip <Tip>; Stranded <Tip>..<head>`.
   - **No Survey.** It is stamped `chart:defogged` at birth when it re-files no open defog bead; otherwise the promote-or-stamp judge decides.
   - The prototype side ref of the landed Chart is copied to the respin Chart's id.
   - Its speccing reads the landed Chart's closed defog beads and Survey as its own, reached through the Remnant.
7. **The landed Chart closes `respun: <respin Chart id>` and `supersedes` the respin Chart.**
   - Its ordering is carried to the respin Chart, and it closes in the same publish as the Remnant, so a crash cannot leave it drained and unheld.
   - ADR 0407 point 1 refuses `supersedes` for a landed Checkpoint because it is history. A Chart closed unspecced is the pivot-escalation case instead: its one Spec is still to come, from the respin Chart. The edge keeps a walk from the original Signal alive and keeps the landed Chart's Signal and defog cost on the respin Chart's lineage.
   - A walk from a respin Chart to its Signal goes through the Remnant and the landed Chart.
8. **What a respin Chart re-files.** Each re-filed bead is a new open member that `supersedes` its closed original and is blocked by a replay chart-conflict when there is one.
   - An unstarted grilling, research or prototype: title and body.
   - A finished one refused at integrate: it adopts its kept branch (ADR 0402 point 1), carries an `Adopted: effort/<old>` line, and has the old bead's notes copied. A research session integrates and closes it. A grilling or prototype waits for a human launch whose session integrates, appends its Decisions-so-far line and closes, with no new interview.
   - A grilling filed from a Merge Request thread is re-filed as a plain grilling, with the thread quoted and its `Source:` key line removed.
   - A chart-conflict, its escalation grilling, an Approval, a Forge Review, the Survey and Drafts stay closed.
9. **The chart-conflict gains two variants.**
   - **`replay`**, for a conflicting replay. It is pinned at the mainline the respin Chart was cut at. Nami's leaf runs the three-way merge, not a rebase, and commits one seed commit. Go requires the seed's `Remnant:` trailer before integrating, and its stray-path check is anchored on the stranded range.
   - **`sweep`**, the Chart form of ADR 0408 point 4's sweep Build. It is filed only when the Renumber Checkpoint landed its moves, scoped to the respin Chart's branch, body and defog beads, and blocked by every other member.
   - At most one **unblocked** chart-conflict is open per Chart.
   - ADR 0408 points 1, 2, 3 and 5 hold for a Chart unchanged, with Nami as the session owner in point 3.
10. **The respin Chart's Approval carries a respin Chart Packet.** Added to the Chart Packet's six headings:
    - **Background:** the Signal and Destination, reached through the Remnant and the landed Chart, and one line: "Respin of <landed Chart title>, which a Forge merge landed at <sha>. Its artifacts up to `Landed-tip` are already on mainline and are not in this diff."
    - **Summary:** each row is tagged **replayed** (from the seed commit, never approved) or **respin** (integrated by a member). The Decisions-so-far index marks each decision **landed**, **replayed** or **respin**.
    - **Chart-conflicts and narrowings:** the replay's outcome, any sweep, and the re-filed members by title.
    - **Approval History:** after its own Approvals, one line for the landed Chart's last approved pin, saying that nothing after it was approved.
11. **Rows.**
    - The Remnant's row sits under its Chart's row on the Defog tab, and in Actionable while takeable. It has no row in the Execute tab's Initiatives tree, because its Chart is open and has its own place.
    - Its summary counts as a Checkpoint's does: `3 commits · 2 kept · 5 children`. Its hint names the holds and the `respin waits on Renumber <title>` suffix, with no `stranded from →`.
    - Its detail pane lists the range, each kept ref and each child with its close, and after an exit the stranded beads and paths.
    - X lists `chart/<landed>` and each kept effort ref, and says the landed Chart then specs without the stranded work.
    - While its Remnant is open, the landed Chart's status word is **`remnant`**, ranked above `landed`. A Chart closed by a respin reads the outcome **`respun`**, with its landed sha.

## Considered Options

- **Hold the landed Chart by a `blocks` edge from an unparented Remnant.** Rejected: bd refuses the running-child hold as a cycle once that edge exists, and it freezes every member of the Chart.
- **No edge, each drain reader asks for an open Remnant.** Rejected: the most new gating, and the shape ADR 0201 (mugicrew-a-landed-container-s-child-closes-obsolete…) already refused.
- **Nami's reconcile files the Remnant with children still open.** Rejected: it needs a landed read ahead of the drain check on every verdict.
- **Drop keeps `chart/<landed>` so the speccing tree can still be cut at its head.** Rejected: the tree would hold the stranded files and only the prompt would disclaim them.
- **Tell speccing through git at session time, a line on the Chart body, or by re-closing the stranded beads `obsolete:`.** Rejected: the range is unreferenced after drop; the Chart body would need a second writer; and the beads did settle a decision, which respin must read as one again.
- **The respin command integrates each adopted branch itself.** Rejected: it cannot while a replay chart-conflict blocks the members, and Go has no session to resolve a rebase conflict.
- **Leave a Merge Request thread's grilling closed.** Rejected: it drops a reviewer's open question, where ADR 0402 re-files every Critique so a known finding is kept.
- **File the sweep when the last other member closes, or leave it to the replay leg.** Rejected: the first adds a new trigger, and a clean replay never reaches the second.
- **No `supersedes` edge, with a Remnant hop in each walk.** Rejected: one edge repairs the walks that a hop would have to be added to one by one.
- **Close a blocking Errand on drop or offshoot, as for a Checkpoint.** Rejected: it would drop a gate the human set on the Spec because the docs landed early.
- **Title the respin Chart `Respin of <title>`, or keep `landed` with a qualifier.** Rejected: the Spec would inherit the first, and the second calls a Chart on its way to a Spec while its Remnant can still close it unspecced.

## Consequences

- The Remnant lookups, the respin's successor kind and branch name, the member kinds, the conflict kind and the TUI's Remnant rows each gain a Chart arm.
- Pivot escalation and the Jira key walk need the hop from a respin Chart through its Remnant to the landed Chart's Signal.
- The Remnant's session launch, the X dialog and the respin Packet gate resolve the landed container by kind.
- The Renumber Checkpoint's glossary entry changes: Jinbe mints it for a Chart too.
