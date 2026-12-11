# ADR 0491: A run of tutorial stills that shows one thing changing steps through one frame

Status: Accepted
Date: 2026-12-10
Amends: ADR 0489 (tutorial-snapshots-are-real-tui-renders…) and ADR 0490 (tutorial-sessions-are-real-text-stills…): stills that show one state changing are grouped into a stepper instead of being stacked as separate figures.

Chart mc-catqp.2 (TUI tutorial replaces the mugicrew docs' narrative guides),
settled at its prototype mc-catqp.2.10 with the human. The prototype is on
refs/mugicrew/prototypes/mc-catqp.2. It showed two runs in tutorial section 4
four ways: the Grilling row (Actionable, your turn, closed) and the Grilling
session (question, answer, decision). The human picked A.

## Decision

1. **A run of stills is a stepper in one frame.** The frame is the ADR 0489
   snapshot block: 120×30 text, fixed size, with the version in the title bar.
   Under it are Prev and Next buttons, one labelled button for each step (for
   example Actionable, Your turn, Closed), the count ("Step 2 of 3") and one
   caption for each step, which changes with the step. Only the screen and the
   caption change. The frame, its title bar and the block's size stay put, so
   the reader sees what moved.
2. **When to use a stepper.** Use one when the stills show *one* thing changing
   (a row through its states, a session's question, answer and decision) and
   the prose explains that change as a whole. Keep separate figures beside the
   prose when each still needs its own paragraph, and keep a single snapshot
   on its own.
3. **Clicking the screen enlarges it, with the stepper's controls.** In the
   enlarged view, ← and → step through the run and Esc closes it. Once a
   stepper has focus, ← and → step it too.
4. **With no JavaScript, a stepper is stacked figures.** The page sends every
   step as its own figure, numbered ("1/3") with its caption, in order. Nothing
   is hidden from a reader without JavaScript.
5. **On narrow screens (under about 700px)**, the screen stops shrinking and
   scrolls sideways, as ADR 0489 §2 says. The step buttons wrap below it and stay
   outside the scrolling area.

## Considered Options

- **B: one large frame with a strip of real mini thumbnails under it.** Not
  chosen. In the prototype the thumbnails were too small to read at 120 columns, and they used
  space that a caption could use.
- **C: the stepper from A, with lines that changed since the previous step
  tinted.** Not chosen. In the prototype the tint drew attention to incidental changes (header
  counts, the closed count) as strongly as to the change the prose is about.
- **D: every still as its own stacked figure** (what ADR 0489 and ADR 0490 did).
  This remains the no-JavaScript fallback and the form for stills that each need
  their own prose.

## Consequences

- A HITL defog row in the real TUI does not move into Live. Its session starts
  while the row stays under Actionable, marked `your turn`, and the row leaves
  when the bead closes. Only an AFK row such as a Research shows under Live.
  Prose and step labels follow the real TUI.
- The recording kit stages each step of a run as its own Workspace state, as it
  already does for single snapshots (ADR 0489 §5).
