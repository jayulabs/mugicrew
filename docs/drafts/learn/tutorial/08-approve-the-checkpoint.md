<!-- Draft prose for tutorial section 8, approved at the grilling "Final prose of the tutorial from the Spec through running the app". The Spec's Build moves it into site/learn and turns the bracketed placeholders into snapshots and session stills. -->

# 8. Approve the Checkpoint

The crew has built your to-do app and reviewed it. Nothing lands on main until you say so. This is the one gate every change passes through, and it's yours.

## Open the Approval

**You:** press `3` for the Execute tab. Your Checkpoint's [Approval](/learn/bead-glossary#approval) waits at the top, under **Actionable**: the beads waiting on you. Its `●` is amber, meaning it's your turn.

[snapshot: the Execute tab with the Approval under Actionable, amber ●, and the Checkpoint below reading `awaiting approval`]

Press `enter` on the Approval. Luffy's session opens in a pane.

## Read the Decision Packet

**Luffy, at once:** he writes the [Decision Packet](/learn/bead-glossary#decision-packet), the case for landing this Checkpoint, and shows it to you in the session and in a pane beside it. It has the same six headings as the Chart Packet you approved in section 5, read now for code:

- **Background**: the Spec's intent and the approach the crew took.
- **Summary**: a table of the changes: what, where, and why.
- **Evidence**: the clean Review and the commit it covered, with test or run results where there are any.
- **Merge Danger**: whether the change is easy to undo, and how much of the app it touches.
- **Execution Notes**: the problems met on the way, such as the Critique Franky fixed, or "none".
- **Approval History**: every earlier Approval on this Checkpoint, or one line saying this is the first.

The Packet is written for the exact commit Usopp's clean Review covered. It isn't thrown away when you approve: it becomes the body of the commit that lands on main.

[session stills: Luffy presents the Packet; you ask a question about it; he answers and offers the approve action]

**You:** read it, and ask Luffy anything you like: what a Build did, why a Critique was fixed the way it was. If something in the Packet itself is unclear, ask him to revise it.

## Approve

**You:** when you're satisfied, tell Luffy you approve. He closes the Approval as approved, and the Checkpoint's row reads `approved`. Leave the session; the rest is the crew's.

If you'd rather the work changed first, say what you want changed instead. Luffy turns each request into a Critique on the Checkpoint, after you agree to the list. The Checkpoint goes back to `fixing`, then a fresh Review, then a fresh Approval: what you approve is always the exact code that will land. Leaving without approving or asking for changes lands nothing; the Approval waits under Actionable until you come back.

> **Aside: approvals the crew makes itself**
>
> Once you trust the crew with some kinds of work, you can let it approve them without you. Press `*` for the Settings tab and set **Auto-approve** to on. An Approval is then made AFK: Luffy still writes the Packet, and its Approval History records that it was auto-approved, but nobody waits for you. Rules in your config can choose which Approvals this applies to; see [Customization](/learn/customization).

Next, in section 9, you follow the Checkpoint to main.
