<!-- Draft prose for tutorial section 4, from the grilling "Final prose of the tutorial from Before you start through landing the Chart". The Spec's Build moves it into site/learn, points its /learn/tutorial/* links at the sections' real paths, and fills the bracketed placeholders. -->

# 4. Start the loop and clear the fog

So far, nothing has happened unless you started it. In this section you start the **loop**, which lets the crew work on its own. While the Research runs in the background, you answer the Grilling and try out the Prototype.

## HITL and AFK

Every bead is worked in one of two ways:

- **HITL** (*human in the loop*): you work it together with a crewmate, in a session you start. Triage, the Survey, the Grilling and the Prototype are all HITL.
- **AFK** (*away from keyboard*): the crew works it without you. The Research is AFK.

That's what the header's `0 HITL · 0 AFK` counts: the sessions of each kind running right now.

AFK work needs something to pick it up. That's the loop: a process in the background that watches the bead graph and starts each AFK bead as soon as it's ready. Your HITL sessions don't depend on it, which is why you could triage without it.

## Start the loop

**You:** press `o`. The Loop window shows the loop's status, `off` for now, and the keys you can use.

[snapshot: the Loop window with the loop off and s start]

Press `s` to start it. The header changes to `loop starting…`, then to `loop on`. The loop keeps running when you quit the TUI, and you can stop it with `o` again.

## Watch the Research run

**The crew, AFK:** within a moment the loop picks up the Research. Its row moves under *Live* on the Defog tab with a `●`, which means a crewmate is working on it right now, and the header counts `1 AFK`.

[snapshot: the Defog tab with the Research under Live]

**You:** to see what it's doing, move to the Research row and press `t`. Its **transcript**, everything the crewmate has read, run and written so far, opens in a read-only pane on the right and follows along as it works. You don't have to watch: the transcript is kept, and `t` opens it at any time, even after the bead has closed.

When the Research finishes, it writes what it found to a file under `docs/research/` and closes. You'll read it when the Chart lands in section 5.

## Answer the Grilling

You don't need to wait for the Research.

**You:** move to the Grilling row under *Actionable* and press `enter`. Nami opens a session about storage.

**Nami:** asks how the to-dos should be saved, and where. In our run Nami asked about the file format first, then about where the file should live. Each question comes with a recommended answer and the reasons for it.

**You:** answer:

- one JSON file named `todos.json`;
- in your user data directory (on Linux, `~/.local/share/todo/`), created the first time the app saves.

If Nami asks something else, such as what happens when the file is damaged, answer as you see fit. The rest of the tutorial only needs the two answers above.

[session stepper: the storage Grilling. 1 Nami's question · 2 your answer · 3 the decision, written down]

Nami writes the decision down as a document, so later work can read why it was made. It's saved on the Chart's own branch, alongside the Research's findings, not on `main`. Then Nami closes the Grilling and adds a line to the Chart's *Decisions so far*. When the bar at the bottom reads `closed`, type `/exit`.

Back in the TUI, the Grilling's row stayed under *Actionable* the whole time, marked `your turn` while the session waited on you. A HITL row never moves under *Live*. It goes when its bead closes.

[stepper: the Grilling row. 1 Actionable · 2 your turn · 3 closed]

## Try the Prototype

**You:** move to the Prototype row and press `enter`. Sanji, who builds prototypes, opens a session.

**Sanji:** builds two or three quick versions of the to-do screen, each with a different layout, and tells you how to run each one. They're throwaway code: good enough to look at and press keys in, and nothing more.

**You:** run them, and say which you prefer and what you'd change. There's no right answer here: the layout you pick is the one the crew builds. Sanji records your choice as the Prototype's verdict and closes it.

[session stepper: the layout Prototype. 1 Sanji's two layouts · 2 your pick · 3 the verdict]

The throwaway code is kept for the record, but it never reaches `main`, and nothing is built on top of it. The crew builds the real screen later from the decision, not from the prototype. Type `/exit`.

If a session asks you something that turns up new fog, a new row appears under *Actionable*, or under the Chart if it's Research. Work it the same way.

:::tip
If a row says `exited` or `session gone`, or nothing has moved for a long time, see [Troubleshooting: a stranded bead](/learn/troubleshooting#a-stranded-bead).
:::

## Next

[Approve and land the Chart](/learn/tutorial/approve-and-land-the-chart): once the fog is gone, you approve the plan and it reaches `main`.
