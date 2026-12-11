<!-- Draft prose for tutorial section 7, approved at the grilling "Final prose of the tutorial from the Spec through running the app". The Spec's Build moves it into site/learn and turns the bracketed placeholders into snapshots; the recording kit's run supplies the Critique and its one-line finding. -->

# 7. Review and Critiques

Every Build has integrated, so your Checkpoint holds the whole to-do app. Before it can reach you for approval, a second crewmate reads all of it.

## Usopp's pass

**The crew, AFK:** once the last Build closes, the Checkpoint's row reads `review due`, and Usopp starts a [Review](/learn/bead-glossary#review). He reviews the Checkpoint at one exact commit, and writes that commit on the Review, so you always know which code he read. The row now reads `in review`.

He checks the code against the Spec and against your Workspace's own standards. Each problem he finds becomes a [Critique](/learn/bead-glossary#critique), one bead per finding, filed under the Checkpoint.

## A Critique

Here is the one our run filed:

[snapshot: the Execute tab with the to-do Checkpoint unfolded, reading `fixing`, a Critique row under it]

> [finding: the one-line text of the Critique from the recording kit's run]

**The crew, AFK:** a Critique is Franky's to fix, like a small Build. While it's open the Checkpoint reads `fixing`. Franky fixes the code on the Checkpoint's branch and closes the Critique. Because the branch changed, the old Review no longer covers it, so Usopp reviews again from the new commit. The row shows `round 2`.

A Critique isn't a failure. It's the crew catching something before you have to. If your run filed none, you skipped this detour; a run that does would look like the snapshot above.

**You:** nothing, unless you're curious. Press `d` on the Critique row to read the finding, and `t` to read Franky's session fixing it.

## A clean pass

A Review that ends with no open Critiques is **clean**. A clean pass spawns the Checkpoint's Approval, and the row reads `awaiting approval`. That's your turn, in the next section.

If a Review or a Critique stays put for a long time, see [Troubleshooting](/learn/troubleshooting#a-stranded-bead).
