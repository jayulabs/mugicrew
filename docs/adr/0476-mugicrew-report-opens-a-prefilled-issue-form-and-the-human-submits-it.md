# ADR 0476: mugicrew report never posts to GitHub; it opens a prefilled issue form and the human submits it

Status: Accepted
Date: 2026-12-09

Chart mc-6tzk2 (a mugicrew user files a bug report or feature request to
mugicrew's public GitHub from a session). Decided with the human in the
charting Survey mc-6tzk2.1.

A user files a bug report or feature request to jayulabs/mugicrew from a
crewmate session through `mugicrew report file <draft.md>`. The verb holds no
GitHub credential and never calls a write API. It scans the draft for secrets,
builds a `github.com/jayulabs/mugicrew/issues/new?template=…` URL that prefills
the issue form's fields, and opens it in the browser, or prints it when no
browser can open. The human reads the filled form on GitHub and presses Submit.

Why: nothing may leave the user's machine until they have seen exactly what will
be posted, and a transcript has leaked secrets before (the closed Errand "Rotate
the Dolt remote password and the API token exposed in a session transcript").
GitHub's own form is that view by construction, with no terminal preview that
could differ from what is sent. The manual submit, the required form fields and
a dedup search (`mugicrew report search`) are also the maintainer's friction
against a flood of issues. It needs no `gh` install or login.

## Considered Options

- **`gh issue create` after a terminal confirm.** Rejected: it adds a tool and a
  login, the confirm screen is a second rendering that may differ from the posted
  issue, and an agent could run it unasked.
- **Both, with `gh` on request.** Rejected for now: it doubles the surface for
  little gain.

## Consequences

- A URL has a practical length cap, so a report carries short, mostly
  paraphrased excerpts, never a whole transcript. The verb refuses a URL over the
  cap and says how much to cut; it never truncates silently.
- mugicrew never learns the issue's number, so filing leaves no trace in the
  user's Bead Graph.
- An AFK session never drafts a report: nobody is there to review it or to press
  Submit.
