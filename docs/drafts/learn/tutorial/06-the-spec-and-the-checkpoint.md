<!-- Draft prose for tutorial section 6, approved at the grilling "Final prose of the tutorial from the Spec through running the app". The Spec's Build moves it into site/learn, points the TUTORIAL-* links at the sections' real paths, and turns the bracketed placeholders into snapshots, diagrams and clips. -->

# 6. The Spec and the Checkpoint

Your Chart landed: the decisions you made while clearing the fog are on main as docs. From here the crew turns those decisions into code. This section is almost all waiting, so it's a good time to learn what you're waiting for.

## The Spec

**The crew, AFK:** as soon as the Chart lands, Nami starts a speccing session on her own. She reads the Chart and every defog bead under it, and writes the [Spec](/learn/bead-glossary#spec): the plan for your to-do list, split into numbered requirements and sliced into Builds.

**You:** press `4` for the Graph tab, move the cursor to the Spec, and press `d` to read it.

A Spec is a closed record. Once written, its body is never edited. If the plan has to change later, the change is appended to it as an [Amendment](/learn/bead-glossary#amendment) that overrides one requirement, so you can always see what was planned and what changed.

## The Checkpoint and its Builds

**The crew, AFK:** Zoro takes the Spec and sets up the work:

1. He makes a [Checkpoint](/learn/bead-glossary#checkpoint), the candidate for what main will become when this work lands.
2. He cuts a branch for it, `checkpoint/<id>`, from main as your Chart left it.
3. He slices the Spec into two or three [Builds](/learn/bead-glossary#build), each a piece of the app that can be built and checked on its own.

Then Franky works the Builds, one session each. Every Build gets its own effort branch, `effort/<build-id>`, cut from the Checkpoint's branch. When a Build is done, Franky **integrates** it: its work moves onto the Checkpoint's branch as one commit, and the Build closes.

Integrate is not land. Integrating moves a Build onto its Checkpoint; **landing** moves the whole Checkpoint onto main, and only after you approve it. Until then, nothing the Builds wrote is on main.

[diagram: CheckpointLifecycle for the to-do Checkpoint: Spec → Checkpoint cut → Builds integrate → Review → Approval → Landing → main]

## Watch it on the Execute tab

**You:** press `3` for the Execute tab. Your Checkpoint has a row of its own. Unfold it and its Builds are listed under it. A green `●` on a row means a session is running on it now; press `t` on that row to read the session's transcript as it happens.

[snapshot: the Execute tab with the to-do Checkpoint unfolded, its Builds under it, one with a green ●]

The word on the Checkpoint's row is its status. Right now it reads `in build`. You'll see it change in the next two sections, and section 9 shows you how to read it in full.

Builds take a while. You don't need to watch them: the crew carries on whether the TUI is open or not, as long as the loop runs.

> **Aside · rarely happens: a Pivot**
>
> Sometimes a Build shows that the plan itself is wrong, not just the code: say a requirement asks for something Bubble Tea can't do. Franky, or Usopp in review, then raises a [Pivot](/learn/bead-glossary#pivot). A Pivot stops the whole Checkpoint until you decide it, so it appears under **Actionable** on the Execute tab. Press `enter` on it, and Zoro recommends one of four outcomes in a session; you pick:
>
> - **dismiss** it: the Spec was fine, and the Builds resume.
> - **amend** the Spec: the requirement's intent holds, so an Amendment changes how it's met.
> - **confirm** it: the Spec was sliced wrong, so it's corrected.
> - **escalate** it: an assumption from the Chart was wrong, so the work goes back to a fresh Chart with new fog to clear.

If nothing has moved for a long time, see [Troubleshooting](/learn/troubleshooting#a-stranded-bead).
