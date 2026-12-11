<!-- Draft prose for tutorial section 3, from the grilling "Final prose of the tutorial from Before you start through landing the Chart". The Spec's Build moves it into site/learn, points its /learn/tutorial/* links at the sections' real paths, and fills the bracketed placeholders. -->

# 3. Survey the fog

Your Signal is now a Chart. In this section you and Nami look at what the Chart still has to work out, and turn each unknown into a question someone can answer.

## What a Chart is

A **Chart** is a plan that isn't finished yet. It ends in one **Spec**, the finished plan the crew builds from, which you'll meet in section 6. Until then, the Chart holds what's been decided so far and what hasn't.

The undecided parts are its **fog**. Your Signal had three patches of it: how to save the to-dos, whether Bubble Tea's list fits, and how the screen should look. The crew won't write the app's code until the fog is cleared.

## Look at the Chart

**You:** press `2` for the Defog tab. Your Chart is listed under *Charts*. Under *Actionable* is a row for its **Survey**, the session that maps the fog. Its right edge reads `your turn`.

Move to the Chart's row and press `d` to open its detail drawer.

[snapshot: the Defog tab with the detail drawer open on the to-do Chart]

The drawer shows the Chart's body, which has five sections:

- **Destination:** what the finished plan will cover, as Luffy wrote it at triage.
- **Notes:** background a crewmate will need, such as the stack you chose.
- **Decisions so far:** one line for each question already answered. Empty for now.
- **Not yet specified:** fog that's been spotted but not yet turned into a question.
- **Out of scope:** what this Chart deliberately leaves out.

The `counts:` line above them says how much fog the Chart has. It's zero until the Survey runs. Press `d` again to close the drawer.

## Run the Survey with Nami

**You:** move to the Survey row under *Actionable* and press `enter`. Nami, who owns Charts, opens a session.

**Nami:** reads the Chart and your Signal, then asks what you already know and what you don't. Out of that comes a list of **defog beads**, one for each question the Chart needs answered. There are three kinds, and the kind decides how the question gets answered:

- **Grilling:** Nami interviews you. Use it for decisions that are yours to make. Here: how and where the to-dos are saved.
- **Research:** a crewmate reads documentation and sources on its own and writes up what it found. Use it for facts. Here: whether Bubble Tea's list component fits.
- **Prototype:** Sanji builds a throwaway version for you to try. Use it when you need to see it before you can decide. Here: the screen layout.

Nami reads the list back to you before filing any of it. Your run may split the fog a little differently from ours: two Grillings instead of one, say. That's fine, as long as storage is a Grilling, the list component is Research and the layout is a Prototype. If one of those is missing, ask Nami for it.

[session stepper: Nami's Survey of the to-do Chart. 1 Nami's question · 2 your answer · 3 the three defog beads, read back]

**You:** agree. Once Nami says the fog is filed, type `/exit`. The Survey closes as the session ends, and the beads Nami filed appear in the TUI at that moment, not before.

## What the Survey left

Back on the Defog tab, the Survey has gone and its defog beads have taken its place. The Grilling and the Prototype are under *Actionable*: both need you. The Research isn't there, because nobody needs to sit with it. It's under the Chart, waiting for the crew to pick it up. Press `d` on the Chart again: the `counts:` line now counts them: [counts line from the kit's run, e.g. `fog N · HITL N · AFK N`].

[snapshot: the Defog tab after the Survey: Grilling and Prototype under Actionable, Research under the Chart]

[diagram: the to-do Chart's fog. The Chart, with its three defog beads beside it, each labelled with its kind and who answers it]

As each defog bead is answered, its decision is added to the Chart under *Decisions so far*, and the fog shrinks. Answering one can also turn up new fog: Nami adds a new defog bead for it, and it's worked like the others. A Chart is finished when it has no fog left.

## Next

[Start the loop and clear the fog](/learn/tutorial/start-the-loop): the crew starts working on its own, and you answer what's yours.
