<!-- Draft prose for tutorial section 1, from the grilling "Final prose of the tutorial from Before you start through landing the Chart". The Spec's Build moves it into site/learn, points its /learn/tutorial/* links at the sections' real paths, and fills the bracketed placeholders. -->

# 1. Meet the TUI and file the Signal

In this section you open mugicrew for the first time and ask the crew to build the to-do app. If you're only reading, the snapshots show each screen as it looked in our run.

## Open the TUI

**You:** in the `todo` folder, run:

```bash
mugicrew
```

The TUI opens on the Ideate tab. Along the top is a row of tabs, each labelled with the key that jumps to it:

- `1 Ideate`: requests waiting to be looked at.
- `2 Defog`: work being planned.
- `3 Execute`: work being built, reviewed and landed.
- `4 Graph`: everything, as one tree.
- `5 Initiatives`, `# Stats`, `$ Logs` and `* Settings`: you won't need these until later, or at all.
- `6 History`: the commits on `main`.

`tab` and `shift+tab` (or `→` and `←`) step through the tabs too. `?` lists every key that works where you are, and `q` quits.

At the top right, the header reads `0 HITL · 0 AFK · loop off`. Section 4 explains what those mean.

[snapshot: the empty Ideate tab, header reading loop off]

## How mugicrew keeps track of work

Every piece of work mugicrew tracks is a **bead**: one record with a title, a description and a state. Beads link to each other: one waits on another, one was born from another, one belongs inside another. Together they make the **bead graph**, the store `mugicrew init` made in section 0.

Each bead has a **kind** that says what sort of work it is, and the kind never changes. Each kind belongs to one **crewmate**, a Claude agent with a name and a job, so a bead's kind decides who works it. Crewmates never message each other. They only read and write the bead graph, and that's how the work moves from one to the next.

You'll meet them as the tutorial goes: Luffy in section 2, then Nami, Sanji, Zoro, Franky, Usopp and Jinbe. Every kind is listed in the [Bead glossary](/learn/bead-glossary).

## The Signal

Work starts as a **Signal**: anything that could lead to a change in the Workspace, such as an idea, a bug report or an error log. A Signal only says what you want and why. It doesn't plan anything.

From there, each stage of the work is a new bead born from the one before:

[diagram: the spine. Signal → Chart → Spec → Checkpoint → Build, each stage labelled with the tutorial section where you meet it]

This chain is the **spine**. You don't need to remember it now: the to-do app walks it from end to end, one section at a time.

## File the Signal

**You:** press `n` to open the New menu.

[snapshot: the New menu, with rows s New Signal, i New Initiative and d New Discussion]

Press `s` for a New Signal. The form has three fields: `title`, `priority` and `description`. `tab` moves to the next field. Leave the priority at P2.

Type this title and description, word for word:

> **Title:** A terminal to-do list that keeps my to-dos between runs
>
> **Description:** I want a small terminal app, written in Go with Bubble Tea, for keeping a to-do list. I can add a to-do, tick it done, and delete it, and the list is still there the next time I start the app. I haven't decided how the to-dos should be saved or where the file should live. I don't know whether Bubble Tea's ready-made list component fits this or whether I should draw the list myself. And I'm unsure how the screen should be laid out: where the input goes, and how done items look. The repo is empty apart from go.mod.

[snapshot: the New Signal form, filled in]

The description is vague on purpose. It names three things you haven't decided yet, and the next sections turn each one into a question for the crew. If you wrote a different Signal, the crew would still work it, but the rest of the tutorial wouldn't match what you see.

Press `ctrl+s` to save. The status line says `filing new Signal…`, then `filed Signal todo-…`, and your Signal appears on the Ideate tab under *No Initiative*. (Initiatives group large pieces of work; [Going further](/learn/going-further/initiatives) covers them.)

[snapshot: the Ideate tab with the to-do Signal under No Initiative]

Nothing else happens yet. A Signal waits until you decide what to do with it, which is the next section.

## Next

[Triage](/learn/tutorial/triage): you and Luffy decide what the Signal becomes.
