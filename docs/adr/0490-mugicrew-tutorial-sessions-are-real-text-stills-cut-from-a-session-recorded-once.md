# ADR 0490: The tutorial shows a Claude session as real text stills cut from a session recorded once, with no clip

Status: Accepted
Date: 2026-12-10
Amends: ADR 0365 (explainer-tui-recordings-are-hand-run-vhs-tapes…), the scripted stand-ins `stub-bin/claude` and `stub-triage/claude`, which the tutorial's session figures no longer use. Applies ADR 0489 (tutorial-snapshots-are-real-tui-renders…) to session screens.

Chart mc-catqp.2 (TUI tutorial replaces the mugicrew docs' narrative guides),
settled at its prototype mc-catqp.2.9 with the human. The prototype is on
refs/mugicrew/prototypes/mc-catqp.2. It showed a Grilling in tutorial section 4
three ways, and the human picked C.

## Decision

1. **A Claude session in the tutorial (a Grilling, triage, an approval) is shown
   as text stills, never as a clip.** Each still is a 120×30 screen drawn as text
   in the ADR 0489 snapshot block, and it is placed at a moment the prose needs.
   In the prototype these moments were the question, the answer as it is typed,
   and the recorded decision.
2. **The stills come from a real session.** The recording kit runs a signed-in
   Claude Code session once, in its fresh-install container. It captures the
   screen as text frames and commits that capture. On every run, the kit cuts the
   stills from the committed capture, and it re-records only when Claude Code's
   screen changes noticeably. A recording costs plan usage only when it is
   re-recorded.
3. **The capture is scrubbed before it is committed.** The plan name in the
   welcome header, host paths and any personal status line are replaced or
   removed. Every other character is what Claude Code drew.
4. **A session still's title bar names both versions**:
   `mugicrew <version> · Claude Code <version>`.

## Considered Options

- **A: the same real recording replayed as a looping clip, plus stills cut
  from it.** Not chosen: the human preferred stills alone.
- **B: a stand-in that copies Claude Code's screen by hand**, like today's
  `stub-bin/claude`. Rejected: within one prototype it already differed from the
  real screen (an older welcome box, the wrong input box and spacing). This is
  the drift that ADR 0489 rejected for TUI screens.

## Consequences

- The scripted stand-ins can go once the tutorial's figures replace the old
  tapes. ADR 0489 §6 already deletes those tapes.
- A real session opens with the crewmate's prompt, which is long. Stills are
  cut after it scrolls away, or the Spec says how it is folded.
- The Spec chooses how the kit captures (for example `tmux capture-pane -e`
  at a fixed interval, as the prototype did, or a recorded terminal stream) and
  how it drives the session's input.
