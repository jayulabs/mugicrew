<!-- hand-kept · Spec mc-jcn7g: how a HITL crewmate reports a mugicrew bug or feature upstream; mugicrew never posts (ADR 0476, mugicrew-report-opens-a-prefilled-issue-form…) -->

# Report filing

How to tell the mugicrew maintainer about a bug or a feature, through
`mugicrew report`. The verb never posts: it opens GitHub's issue form on
jayulabs/mugicrew prefilled with your draft, and the human reads it and presses
Submit. Filing writes nothing to the Bead Graph.

## When

- HITL session only. An AFK session never drafts a report: nobody is there to
  review or submit it.
- You may suggest filing when you hit an apparent mugicrew bug, or the human
  wants a feature. Suggest, then wait for the human's yes before running any
  `mugicrew report` command.

## Search first

    mugicrew report search <terms>

Lists matching jayulabs/mugicrew issues, open and closed, each with state and
URL. It needs no login. On a match, offer the human that issue's URL for a
thumbs-up or a comment instead of filing. If the search errors (rate limit,
network), say dedup did not run; do not read it as "no matches".

## Draft

Write the draft in session scratch, never in the repo, so it is never
committed. The verb only reads it:

    kind: bug
    title: <one line>

    ## what-happened
    <text>

    ## expected
    <text>

    ## steps
    <text>

    ## versions
    <one line, e.g. "facts below"; the verb appends its own facts after it>

- `kind:` is `bug` or `feature`; `title:` is required.
- A bug has sections `what-happened`, `expected`, `steps` and `versions`, all
  required: `versions` needs a non-empty line from you, and the verb appends the
  facts after it. A feature has `problem` and `proposal`, both required.
- A line starting `## ` always opens a new section, so inside a section body use
  `###` or lower for markdown headings; a `## ` heading there is refused as an
  unknown section.
- An unknown kind, a missing title, an unknown or repeated section or a missing
  required field is refused by name.

## What goes in

- Default context is the verb's own facts: mugicrew, bd and Claude Code
  versions, OS/arch, install method and failing doctor rows. Do not retype them.
- Bead content or transcript excerpts only as short excerpts you paraphrase
  where you can, that you showed the human and they approved.
- Never a bead ID. The scan treats one as a hit.

## File

    mugicrew report file <draft.md> [--allow <rule>]...

- The scan covers every prefilled value, facts included. On a hit it prints the
  rule, field and line, and builds no URL. Show the hit to the human and edit the
  draft. Pass `--allow <rule>` only on the human's word that this hit is fine; it
  clears that rule only, and there is no flag to skip the scan.
- Over the URL length cap the verb refuses and says how many characters to cut.
  Cut excerpts rather than splitting the issue into several.
- With no usable browser the verb prints the URL: give it to the human to open.
- Then tell the human to read the form and press Submit themselves.
