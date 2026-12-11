<!-- Draft prose for tutorial section 9, approved at the grilling "Final prose of the tutorial from the Spec through running the app". The land conflict once planned here moved to the Troubleshooting entry "A land conflict". The Spec's Build moves it into site/learn and turns the bracketed placeholders into an annotated snapshot, a step-run of stills (ADR 0491) and a History snapshot. -->

# 9. Track your Checkpoint to its land

You approved; the crew lands it. While it does, this section teaches you to read the Execute tab, so you can tell at a glance where any Checkpoint is and whether it needs you.

**The crew, AFK:** Jinbe starts a [Landing](/learn/bead-glossary#landing). It rebases the Checkpoint's branch onto main, squashes it into one commit, builds it once more, and moves main forward to that commit. Your row reads `landing` while it runs.

## The tab at a glance

**You:** press `3` for the Execute tab.

[snapshot, annotated: the Execute tab while the to-do Checkpoint is `landing`, with callouts on Actionable, Live, Checkpoints and Landed in last 24h]

From the top:

- **Actionable** holds the beads waiting on you, such as the Approval you answered in section 8. If it's empty, nothing needs you.
- **Live** holds the work running now. A green `●` means a session or effort is running; an amber `●` means it's your turn.
- **Checkpoints** holds each Checkpoint that hasn't landed, with one status word on its row.
- **Landed in last 24h** holds the Checkpoints that reached main today.

The tab's number badge says the same thing from any other tab: amber when sessions wait on you, otherwise how much is actionable or live.

## The status word

The word on a Checkpoint's row sums up all the beads under it. Your Checkpoint has shown one word after another since section 6. Step through them:

[step-run: the to-do Checkpoint's row, one still per word]

1. `cut`: Zoro made the branch; no Builds yet.
2. `in build`: Franky is working the Builds.
3. `review due`: every Build is in; Usopp is next.
4. `in review`: Usopp is reviewing.
5. `fixing`: a Critique is open. Your run may have skipped this.
6. `in review` · `round 2`: Usopp reviews the fixed branch.
7. `awaiting approval`: a clean pass; your turn.
8. `approved`: you approved; the Landing is next.
9. `landing`: Jinbe is landing it.
10. `landed`: it's on main, and the row moves into Landed in last 24h.

Only one of those words waited on you: `awaiting approval`. Everything else was the crew.

## Read one row more closely

**You:** put the cursor on your Checkpoint and press `d` to open its drawer.

[snapshot: the Checkpoint's detail drawer while `landing`]

- **status** and **why**: the word, and the bead that's causing it. If other words also apply, the drawer lists them under **also**.
- **members**: how many of each kind are closed, such as `build 3/3 · review 2/2`.
- **before land**: anything the land still waits on.
- **spec**: the Spec this Checkpoint builds.

Press `d` again to close it. To see the beads themselves, unfold the row: its open members first, then `▸ N closed` for the rest. On any of them, `t` opens the transcript of its latest session.

## It landed

When the row moves into **Landed in last 24h**, your to-do app is on main.

**You:** press `6` for the History tab. It lists main's commits, newest first. Yours is at the top: the Checkpoint's title and id, tagged as a Checkpoint land.

[snapshot: the History tab with the to-do land commit on top, the Chart's land below it]

That commit carries everything: the code from every Build as one change, the Decision Packet you approved as its message, and a `Checkpoint:` line that ties it back to the bead graph. Below it is your Chart's land from section 5, with the decisions it was built from.

If a row shows a word you didn't meet here, such as `conflict`, `blocked` or `land paused`, the land hit trouble. See [Troubleshooting](/learn/troubleshooting#a-land-conflict) for a land conflict, and [a paused bead](/learn/troubleshooting#a-paused-bead-or-latch) for a land that paused.
