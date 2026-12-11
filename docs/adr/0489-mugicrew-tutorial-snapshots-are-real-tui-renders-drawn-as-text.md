# ADR 0489: The tutorial's snapshots are real TUI renders drawn as text, and its figures start from scratch

Status: Accepted
Date: 2026-12-10
Amends: ADR 0365 (explainer-tui-recordings-are-hand-run-vhs-tapes…) §5 (the fixture): the recording kit also seeds the tutorial's to-do Workspace, and it makes text snapshots as well as clips. ADR 0427 (the-lens-pages-are-retired…) §3 (diagrams move into Learn): no diagram carries over into the tutorial.

Chart mc-catqp.2 (TUI tutorial replaces the mugicrew docs' narrative guides),
settled at its prototype mc-catqp.2.4 with the human. The prototype is on
refs/mugicrew/prototypes/mc-catqp.2. It tried three variants on tutorial
sections 4 and 6, and the human picked A.

## Decision

1. **A snapshot is text that the real TUI rendered, not an image.** The TUI
   renders at a fixed terminal size, 120×30, to ANSI with colour, and the page
   draws that output as text: the real tab borders, header, rows and key-hint
   bar, which readers can select and which stay sharp at any zoom. The human
   asked that a snapshot match the TUI as closely as possible. A hand-typed
   screen dropped the tab borders, so snapshots are never typed by hand.
2. **A snapshot block has a fixed size.** It keeps the 120×30 shape, and its
   font is sized from the block's width so the screen always fills that width
   exactly. Clicking a snapshot enlarges it. On narrow screens (under about
   700px) the block scrolls sideways instead of shrinking further.
3. **Each snapshot and clip shows its version in a terminal frame**, in the
   title bar above the screen: `mugicrew <version>`.
4. **A clip is used only where motion is the point.** It plays muted and
   loops, inside the same frame as a snapshot.
5. **The recording kit seeds the to-do app's Workspace** at each stage the
   tutorial shows, and one hand-run command remakes every snapshot and clip.
   ADR 0365 still holds: the kit runs in the fresh-install container, by hand,
   and its outputs are committed. The prototype rendered its snapshots from the
   TUI's own `View()` in a test. The Spec chooses how the kit captures them.
6. **Nothing carries over.** None of the five existing diagrams
   (`src/components`) and none of the existing recordings are reused. The
   tutorial gets new diagrams and recordings made for the to-do example,
   wherever the outline calls for one. The old components and tapes are deleted
   along with the guides.
7. **An aside for a rare failure, such as a pivot, is a box** labelled "Aside ·
   rarely happens", placed in the flow where the failure would occur. The
   tutorial has no SurfaceTabs: it covers only the TUI.

## Considered Options

- **B: still images with the version in each caption, click-to-play clips,
  and folded asides.** Rejected: an image is fuzzy when zoomed, can't be
  selected, and is larger than text.
- **C: a sticky rail of figures beside the prose, one version line per page,
  and asides as margin notes.** Rejected: the rail leaves a 120-column screen
  too narrow to read.
- **Hand-typed screens.** Rejected after the first round of the prototype,
  because they drifted from the real TUI (for example, the tab borders were
  missing).
