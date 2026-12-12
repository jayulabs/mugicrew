# ADR 0506: The landing page is a crew-drafted split hero with one Learn button and a strip of one-liners

Status: Accepted
Date: 2026-12-11
Supersedes: ADR 0422 (the-landing-page-is-the-human-s-own-copy…).
Amends: ADR 0404 (the-landing-page-is-a-split-hero…) §1 (the hero's left column) and §2 (the Learn band goes).

Chart mc-catqp.16 (the landing page is a short description of mugicrew that
leads to the docs). It records what the Chart's Survey settled and the layout
the human picked in prototype mc-catqp.16.2. The human compared three layouts
of `/` in the sea-chart style of ADR 0364 (explainer-wears-the-sea-chart-style…)
and picked variant A. The throwaway is on side ref
`refs/mugicrew/prototypes/mc-catqp.16`. `/` now hands the reader to the docs
(Learn, ADR 0488 learn-is-a-landing-page-with-two-doors…), not to an install line.

## Decision

1. **Who writes `/`.** The crew drafts the words on `/` and the human approves
   them, as for the docs (ADR 0493 learn-is-one-tui-only-tutorial…, §3). `/`
   carries no AI content disclosure line. This replaces ADR 0422, where the
   human wrote every word and the line promised it.
2. **Reader.** `/` is still written for the stranger deciding whether to try
   mugicrew. It hands them to Learn first.
3. **Layout, top to bottom (variant A):**
   - **Split hero**, kept from ADR 0404 §1 at its 5:6 proportions. On the left:
     the name (h1), the tagline, a short description of what mugicrew is, then
     one primary **Start learning** button to `/learn` (the accent-red,
     double-ruled button, the largest control on the page), with one quiet
     underlined text link beside it to `/try/install` (the full install guide).
     On the right: the existing hero-loop recording in its double-ruled frame
     with the sea-teal block shadow.
   - **A strip of three to five one-liners** on what you get, directly under the
     hero and full width between two double rules. Each item has a short bold
     heading and one muted sub-line, set off by a sea-teal rule on its left.
   - Nothing else. The page ends after the strip.
4. **What leaves `/`.** The `npm i` install line, the Beta/platform facts line,
   ADR 0404 §2's full-width Learn band (the button replaces it), ADR 0422's five
   verb sections, and the disclosure line. The Follow along and Just read doors
   stay on `/learn` only. The navbar is unchanged.
5. **Below about 900px**, the hero stacks into one column, with the words and
   button above the recording. The strip goes to two columns, and below about
   560px to one.

The words in the prototype are placeholders. The prose is drafted into this
layout and approved in this Chart before its Checkpoint.

## Considered Options

- **B, everything in one screen.** The one-liners went as a dotted list inside
  the hero's left column, beside a larger recording, with nothing below. It is
  compact, but the left column grows tall and the button sinks below the list.
- **C, recording-led with a legend.** A narrow text column beside a 7:4
  recording, then a framed "What you get" cartouche that ends in the button.
  The reader meets the button only after the list, so the hand-off to Learn is
  no longer in the hero.
- **A secondary link to `/try`.** The Survey settled one, but the human chose to
  remove `/try` (an offshoot Signal), so the quiet link goes to `/try/install`.

## Consequences

Re-recording the hero-loop (some TUI symbols render wrong in the current
recording) and removing `/try` are separate offshoot Signals. `/` keeps the
existing recording until the re-record lands.

## Amendment (2026-12-12): the approved prose

Grilling mc-catqp.16.3 drafted the words into variant A, and the human approved
every string below verbatim. The Spec quotes them exactly. Five one-liners fill
the strip, so on wide screens it has five columns. One line, "Free and
open-source forever.", is kept from the old hero and sits under the
description.

- **Page title:** `mugicrew`
- **h1:** `mugicrew`
- **Tagline, also the page's meta description:** `Build software with decisions instead of code.`
- **Short description:** `mugicrew helps you build in your repository with a well-defined process. File ideas as Signals, and mugicrew breaks each one into smaller pieces that can be worked across many sessions. Important decisions wait on your judgment, and you can delegate more of them to agents as you gain confidence.`
- **Line under the description:** `Free and open-source forever.`
- **Primary button (to `/learn`):** `Start learning →`
- **Quiet link (to `/try/install`):** `or install it now →`
- **One-liners, in order (bold heading / muted sub-line):**
  1. `Any idea is a Signal.` / `A passing thought, an error log or a full spec: file it now and triage it when you are ready.`
  2. `The fog clears before the build.` / `The crew interviews you until the goal is clear, then writes the plan down as a Spec.`
  3. `Agents build against your decisions.` / `They plan, build and review. Nothing lands until you approve it.`
  4. `Any repository, any language.` / `New or existing, one repo or nested repos.`
  5. `Runs on Claude Code.` / `The same claude harness you already use.`
- **Recording's accessible label (unchanged):** `Recording of the mugicrew TUI moving from the Inbox through a Chart and a Checkpoint to the Graph`

Rejected along the way: a sub-line saying the crew "takes it from there" (the
human triages each Signal, so the crew doesn't act on its own), and a note that
other harnesses are planned (a one-liner shouldn't make roadmap promises).
