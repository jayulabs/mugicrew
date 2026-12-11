<!-- Draft prose for the Going further page G1, approved at the grilling "Final prose of the going-further sections". The Spec's Build moves it into site/learn and turns the bracketed placeholders into snapshots, clips and session recordings. -->

# Retrospective and Discussions

Your to-do list landed and runs. Now look back at how it was made, and ask questions about the Workspace you built it in. Following along, you need the same Workspace from the tutorial. Just reading, the snapshots show what comes back.

You do both of these with Robin, the crewmate who explains your Workspace. Robin is read-only and never changes your code, your docs or your beads. Anything worth doing leaves the conversation as a [Signal](/learn/bead-glossary#signal), and you triage it like any other.

## Run a Retrospective on your to-do chain

A [Retrospective](/learn/bead-glossary#retrospective) is a session in which Robin reads every session a finished piece of work ran, and looks for friction that came up more than once.

**You:** go to the Graph tab (`4`) and put the cursor on the to-do Signal you filed in section 1. Press `n` to open the New menu. It now has a row `t` (New retrospective); that row shows only when the cursor is on a Signal, Chart, Spec, Checkpoint or Initiative. Press `t`, then confirm *Start a retrospective on …?*

[snapshot: the New menu on the to-do Signal, with the `t` row]

The Retrospective targets the Signal, so it covers the whole chain: triage, the defog sessions, the Builds, review and the land. A narrower target, such as the Checkpoint, covers only that part. If any bead of the chain is still open, the status line says `…'s spine still has open beads` and nothing starts.

**Robin, at once:** doesn't ask what to do. Robin reads each session and prints a header saying how many were read, then a coverage line naming any bead that couldn't be read (a session pruned, or a bead closed before the event log began).

Then comes a numbered list of patterns. A pattern makes the list only if it recurs in two or more sessions. Each one is tagged `[harness]`, `[process]` or `[code]` and cites the sessions it came from, with quoted lines. A pattern seen in just one session goes under *Seen once*; one already on the graph goes under *Already on the graph*.

[recording: Robin's Retrospective on the to-do Signal: coverage line, then the pattern list]

A chain as small as the to-do list may turn up nothing that recurs. That is a clean result, not a failure. Our run turned up the list above.

**You:** answer in your own words: `yes 1`, `all but 2`, `merge 1 3`. Robin reads back the Signals to be drafted before drafting any.

## Ask Robin a question

A [Discussion](/learn/bead-glossary#discussion) is the same session without a target: you lead, and Robin answers.

**You:** press `n`, then `d` (New Discussion). Give it a title or leave it blank; a blank title becomes the date and time, and Robin renames it by its topic when you finish. Then ask:

> Why does the to-do app save where it does?

**Robin:** reads the glossaries first, then the ADRs, then the bead graph, the code and git history, in that order, and finds the answer you gave in the Grilling in section 4, recorded as a doc when the Chart landed. Every claim Robin makes cites its source: a file path, an ADR, a bead title. Anything without a source is labelled as Robin's inference.

[recording: Robin answers the "why" question, citing the Grilling's ADR]

Now ask something that would change the app:

> What would it take to add due dates?

Robin explains what it touches, then offers a Signal with a title, what and why, and files nothing until you say yes.

**You:** say yes. Robin files the Signal as a Draft, which you'll pick up in [Initiatives](/learn/going-further/initiatives).

[recording: Robin proposes the due-dates Signal and files it on yes]

## Finish, and find what came out

**You:** tell Robin you're finished. Robin writes a summary into the Discussion's notes and closes it. Leaving early with `/exit` instead keeps the Discussion open. Press `D` to see your Discussions, newest first, each with its state; `enter` rejoins one and `x` drops it. Dropping deletes the Signals it drafted but hadn't published.

When the session ends cleanly, its Drafts are published. Your due-dates Signal now waits on the Ideate tab (`1`) like any Signal you filed yourself.

[snapshot: the Ideate tab with the due-dates Signal]

Robin can also tidy existing Signals on your yes: reject one, mark one a duplicate, edit one, or adopt one into an Initiative. Anything that would chart work goes to triage instead.

## Where next

A Discussion is the place for any question about your Workspace: why something is the way it is, what a change would touch, what a crewmate did. Due dates turn out to be the start of something larger; [Initiatives](/learn/going-further/initiatives) shows what mugicrew does with work too big for one Checkpoint.
